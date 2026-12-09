package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"nexroute/internal/catalog"
	"nexroute/internal/storage"
)

func usageRecordToDTO(rec storage.UsageRecord, keyName string) map[string]any {
	statusCode := http.StatusOK
	low := strings.ToLower(strings.TrimSpace(rec.Status))
	if low != "" && low != "ok" && low != "success" {
		if code, err := strconv.Atoi(low); err == nil && code >= 100 && code <= 599 {
			statusCode = code
		} else {
			statusCode = http.StatusInternalServerError
		}
	}
	name := keyName
	if name == "" {
		if rec.APIKeyMasked != "" {
			name = rec.APIKeyMasked
		} else if rec.APIKey != "" {
			name = storage.MaskSecret(rec.APIKey)
		} else {
			name = "local"
		}
	}
	return map[string]any{
		"id":               strconv.FormatInt(rec.ID, 10),
		"timestamp":        rec.Timestamp,
		"provider":         rec.Provider,
		"model":            rec.Model,
		"apiKeyName":       name,
		"status":           statusCode,
		"promptTokens":     rec.PromptTokens,
		"completionTokens": rec.CompletionTokens,
		"cachedTokens":     rec.CachedTokens,
		"totalTokens":      rec.PromptTokens + rec.CompletionTokens,
		"cost":             rec.Cost,
		"latencyMs":        rec.LatencyMs,
	}
}

func activeRequestsToDTO(list []storage.ActiveRequest) []map[string]any {
	now := time.Now().UTC().Format(time.RFC3339)
	out := make([]map[string]any, 0, len(list))
	for i, a := range list {
		out = append(out, map[string]any{
			"id":        fmt.Sprintf("%s:%s:%d", a.Provider, a.Model, i),
			"model":     a.Model,
			"provider":  a.Provider,
			"account":   a.Account,
			"count":     a.Count,
			"startedAt": now,
			"status":    "running",
		})
	}
	return out
}

func (s *Server) scopedAPIKeyForSession(r *http.Request) string {
	sess := sessionFromCtx(r)
	if sess == nil || sess.Role != "apikey" || sess.KeyID == "" {
		return ""
	}
	if k, err := s.db.GetApiKeyByID(sess.KeyID); err == nil && k != nil {
		return k.Key
	}
	return ""
}

func (s *Server) buildUsageStatsPayload(period, filterAPIKey string) (map[string]any, error) {
	if period == "" {
		period = "24h"
	}
	stats, err := s.db.GetUsageStats(period, filterAPIKey)
	if err != nil {
		return nil, err
	}

	keyNames := map[string]string{}
	if keys, err := s.db.ListApiKeys(); err == nil {
		for _, k := range keys {
			keyNames[k.Key] = k.Name
		}
	}

	recent := make([]map[string]any, 0, len(stats.RecentRequests))
	for _, rec := range stats.RecentRequests {
		recent = append(recent, usageRecordToDTO(rec, keyNames[rec.APIKey]))
	}

	var active []storage.ActiveRequest
	if s.usageHub != nil {
		active = s.usageHub.ActiveRequests()
	}

	var tokenSavings any = stats.TokenSavings
	if s.engine != nil {
		tokenSavings = s.engine.CacheStats()
	}

	return map[string]any{
		"period":         stats.Period,
		"totals":         stats.Totals,
		"byProvider":     stats.ByProvider,
		"byModel":        stats.ByModel,
		"byApiKey":       stats.ByAPIKey,
		"byDay":          stats.ByDay,
		"activeRequests": activeRequestsToDTO(active),
		"recentRequests": recent,
		"tokenSavings":   tokenSavings,
	}, nil
}

func (s *Server) handleUsageStats(w http.ResponseWriter, r *http.Request) {
	period := strings.TrimSpace(r.URL.Query().Get("period"))
	if period == "" {
		period = "24h"
	}
	filterKey := s.scopedAPIKeyForSession(r)
	payload, err := s.buildUsageStatsPayload(period, filterKey)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}
	writeJSON(w, http.StatusOK, payload)
}

func (s *Server) handleUsageStream(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "Streaming unsupported", "stream_unsupported")
		return
	}
	period := strings.TrimSpace(r.URL.Query().Get("period"))
	if period == "" {
		period = "24h"
	}
	filterKey := s.scopedAPIKeyForSession(r)

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	sendFull := func() {
		payload, err := s.buildUsageStatsPayload(period, filterKey)
		if err != nil {
			return
		}
		payload["_type"] = "full"
		if b, err := json.Marshal(payload); err == nil {
			_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
			flusher.Flush()
		}
	}

	sendFull()

	ch, unsub := s.usageHub.Subscribe()
	defer unsub()

	ticker := time.NewTicker(25 * time.Second)
	defer ticker.Stop()

	ctx := r.Context()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			_, _ = fmt.Fprint(w, ": ping\n\n")
			flusher.Flush()
		case ev, open := <-ch:
			if !open {
				return
			}
			if ev.Type == "pending" {
				msg := map[string]any{
					"_type":          "pending",
					"activeRequests": activeRequestsToDTO(ev.Active),
				}
				if b, err := json.Marshal(msg); err == nil {
					_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
					flusher.Flush()
				}
			} else {
				sendFull()
			}
		}
	}
}

func requestDetailSummaryToDTO(d storage.RequestDetailSummary) map[string]any {
	statusCode := d.HTTPStatus
	if statusCode <= 0 {
		low := strings.ToLower(d.Status)
		if low == "ok" || low == "success" || low == "" {
			statusCode = http.StatusOK
		} else {
			statusCode = http.StatusInternalServerError
		}
	}
	return map[string]any{
		"id":               d.ID,
		"timestamp":        d.Timestamp,
		"status":           statusCode,
		"method":           "POST",
		"provider":         d.Provider,
		"model":            d.Model,
		"requestedModel":   d.RequestedModel,
		"connectionId":     d.ConnectionID,
		"latencyMs":        d.TotalMs,
		"ttftMs":           d.TTFTMs,
		"promptTokens":     d.PromptTokens,
		"completionTokens": d.CompletionTokens,
		"totalTokens":      d.PromptTokens + d.CompletionTokens,
		"cost":             d.Cost,
		"error":            d.Error,
	}
}

func decodeRawJSONOrString(raw json.RawMessage) any {
	if len(raw) == 0 {
		return nil
	}
	var out any
	if err := json.Unmarshal(raw, &out); err == nil {
		return out
	}
	return string(raw)
}

func (s *Server) handleListRequestDetails(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit <= 0 {
		limit = 50
	}
	statusFilter := strings.TrimSpace(q.Get("status"))
	if statusFilter == "200" || statusFilter == "ok" {
		statusFilter = "success"
	} else if statusFilter == "500" || statusFilter == "fail" {
		statusFilter = "error"
	}

	items, total, err := s.db.ListRequestDetails(storage.RequestDetailFilter{
		Limit:    limit,
		Status:   statusFilter,
		Provider: strings.TrimSpace(q.Get("provider")),
		Model:    strings.TrimSpace(q.Get("model")),
		Query:    strings.TrimSpace(q.Get("q")),
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}

	dtos := make([]map[string]any, 0, len(items))
	for _, it := range items {
		dtos = append(dtos, requestDetailSummaryToDTO(it))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items": dtos,
		"total": total,
	})
}

func (s *Server) handleGetRequestDetail(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	detail, err := s.db.GetRequestDetail(id)
	if errors.Is(err, storage.ErrNotFound) {
		writeError(w, http.StatusNotFound, "Request detail not found", "not_found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}

	dto := requestDetailSummaryToDTO(detail.RequestDetailSummary)
	dto["path"] = detail.Endpoint
	dto["apiKeyName"] = detail.APIKeyMasked
	dto["stream"] = detail.Stream
	dto["sourceFormat"] = detail.SourceFormat
	dto["targetFormat"] = detail.TargetFormat
	dto["routeTrace"] = detail.RouteTrace
	dto["requestBody"] = decodeRawJSONOrString(detail.RequestBody)
	if len(detail.ProviderResponse) > 0 {
		dto["responseBody"] = decodeRawJSONOrString(detail.ProviderResponse)
	} else if detail.ResponseText != "" {
		dto["responseBody"] = map[string]any{
			"text":     detail.ResponseText,
			"thinking": detail.Thinking,
		}
	}
	dto["providerRequest"] = decodeRawJSONOrString(detail.ProviderRequest)
	dto["responseText"] = detail.ResponseText
	dto["thinking"] = detail.Thinking

	writeJSON(w, http.StatusOK, map[string]any{"detail": dto})
}

// --- Pricing ---

func (s *Server) handleGetPricing(w http.ResponseWriter, r *http.Request) {
	pricing, err := s.db.GetPricingOverrides()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"pricing":  pricing,
		"defaults": catalog.DefaultPricingMap(),
	})
}

func (s *Server) handlePatchPricing(w http.ResponseWriter, r *http.Request) {
	var body map[string]any
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON body", "bad_request")
		return
	}

	parseEntry := func(m map[string]any) storage.PriceEntry {
		var e storage.PriceEntry
		if v, ok := m["inputPer1M"].(float64); ok {
			e.InputPer1M = v
		}
		if v, ok := m["outputPer1M"].(float64); ok {
			e.OutputPer1M = v
		}
		if v, ok := m["cachedPer1M"].(float64); ok {
			e.CachedPer1M = v
		}
		return e
	}

	if k, ok := body["key"].(string); ok && strings.TrimSpace(k) != "" {
		if err := s.db.SetPricingOverride(strings.TrimSpace(k), parseEntry(body)); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
			return
		}
	} else if nested, ok := body["pricing"].(map[string]any); ok {
		for k, raw := range nested {
			if m, ok := raw.(map[string]any); ok {
				if err := s.db.SetPricingOverride(strings.TrimSpace(k), parseEntry(m)); err != nil {
					writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
					return
				}
			}
		}
	} else {
		for k, raw := range body {
			if m, ok := raw.(map[string]any); ok {
				if err := s.db.SetPricingOverride(strings.TrimSpace(k), parseEntry(m)); err != nil {
					writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
					return
				}
			}
		}
	}

	pricing, _ := s.db.GetPricingOverrides()
	writeJSON(w, http.StatusOK, map[string]any{
		"pricing":  pricing,
		"defaults": catalog.DefaultPricingMap(),
	})
}

func (s *Server) handleDeletePricing(w http.ResponseWriter, r *http.Request) {
	key := strings.TrimSpace(r.URL.Query().Get("key"))
	if key == "" {
		var body struct {
			Key string `json:"key"`
		}
		_ = decodeJSON(r, &body)
		key = strings.TrimSpace(body.Key)
	}
	if key == "" {
		writeError(w, http.StatusBadRequest, "key is required", "bad_request")
		return
	}
	if err := s.db.DeletePricingOverride(key); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}
	pricing, _ := s.db.GetPricingOverrides()
	writeJSON(w, http.StatusOK, map[string]any{
		"pricing":  pricing,
		"defaults": catalog.DefaultPricingMap(),
	})
}
