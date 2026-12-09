package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"nexroute/internal/storage"
	"nexroute/internal/telemetry"
	"nexroute/internal/translator"
)

func logEntryToDTO(e telemetry.LogEntry) map[string]any {
	return map[string]any{
		"id":        strconv.FormatInt(e.ID, 10),
		"timestamp": e.Timestamp,
		"level":     e.Level,
		"component": e.Component,
		"message":   e.Message,
		"fields":    e.Fields,
	}
}

func (s *Server) handleGetConsoleLogs(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 {
		limit = 200
	}
	entries := s.logBuf.Lines(limit)
	lines := make([]map[string]any, 0, len(entries))
	for _, e := range entries {
		lines = append(lines, logEntryToDTO(e))
	}
	writeJSON(w, http.StatusOK, map[string]any{"lines": lines})
}

func (s *Server) handleClearConsoleLogs(w http.ResponseWriter, r *http.Request) {
	s.logBuf.Clear()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleConsoleLogsStream(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "Streaming unsupported", "stream_unsupported")
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	existing := s.logBuf.Lines(200)
	initLines := make([]map[string]any, 0, len(existing))
	for _, e := range existing {
		initLines = append(initLines, logEntryToDTO(e))
	}
	if b, err := json.Marshal(map[string]any{
		"type":  "init",
		"lines": initLines,
	}); err == nil {
		_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
		flusher.Flush()
	}

	ch, unsub := s.logBuf.Subscribe()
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
			var msg map[string]any
			switch ev.Type {
			case "line":
				if ev.Line == nil {
					continue
				}
				msg = map[string]any{
					"type": "line",
					"line": logEntryToDTO(*ev.Line),
				}
			case "clear":
				msg = map[string]any{"type": "clear"}
			default:
				continue
			}
			if b, err := json.Marshal(msg); err == nil {
				_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
				flusher.Flush()
			}
		}
	}
}

func (s *Server) handleTranslateWire(w http.ResponseWriter, r *http.Request) {
	var body struct {
		SourceFormat string         `json:"sourceFormat"`
		TargetFormat string         `json:"targetFormat"`
		Payload      map[string]any `json:"payload"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON body", "bad_request")
		return
	}
	if body.Payload == nil {
		writeError(w, http.StatusBadRequest, "payload object is required", "bad_request")
		return
	}
	src := strings.TrimSpace(body.SourceFormat)
	dst := strings.TrimSpace(body.TargetFormat)
	if src == "" {
		src = translator.DetectFormat("", body.Payload)
	}
	if dst == "" {
		dst = translator.FormatOpenAI
	}
	translated, notes, err := translator.TranslateRequest(src, dst, body.Payload)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error(), "translation_error")
		return
	}
	if notes == nil {
		notes = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"translated": translated,
		"notes":      notes,
	})
}

// --- Token Saver Cache Stats ---

func (s *Server) handleGetCacheStats(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.engine.CacheStats())
}

func (s *Server) handlePostCacheStats(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Action string `json:"action"`
	}
	_ = decodeJSON(r, &body)
	if strings.EqualFold(strings.TrimSpace(body.Action), "clear") || body.Action == "" {
		s.engine.ClearCache()
		s.logBuf.Infof("CACHE", "semantic cache cleared by %s", actorFromCtx(r))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":    true,
		"stats": s.engine.CacheStats(),
	})
}

// --- Guardrails ---

func guardrailToDTO(g storage.GuardrailPolicy) map[string]any {
	return map[string]any{
		"id":        g.ID,
		"name":      g.Name,
		"action":    g.Action,
		"detector":  g.Detector,
		"pattern":   g.Pattern,
		"label":     g.Label,
		"direction": "both",
		"enabled":   g.Enabled,
	}
}

func (s *Server) handleListGuardrails(w http.ResponseWriter, r *http.Request) {
	policies, err := s.db.ListGuardrails()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}
	out := make([]map[string]any, 0, len(policies))
	for _, p := range policies {
		out = append(out, guardrailToDTO(p))
	}
	writeJSON(w, http.StatusOK, map[string]any{"policies": out})
}

func (s *Server) handleUpsertGuardrail(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID       string `json:"id"`
		Name     string `json:"name"`
		Action   string `json:"action"`
		Detector string `json:"detector"`
		Pattern  string `json:"pattern"`
		Label    string `json:"label"`
		Enabled  *bool  `json:"enabled"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON body", "bad_request")
		return
	}

	var cur storage.GuardrailPolicy
	cur.Enabled = true
	cur.Action = "mask"

	if body.ID != "" {
		if existing, err := s.db.ListGuardrails(); err == nil {
			for _, g := range existing {
				if g.ID == body.ID {
					cur = g
					break
				}
			}
		}
		cur.ID = body.ID
	}
	if body.Name != "" {
		cur.Name = strings.TrimSpace(body.Name)
	}
	if body.Action != "" {
		cur.Action = strings.TrimSpace(body.Action)
	}
	if body.Detector != "" {
		cur.Detector = strings.TrimSpace(body.Detector)
	}
	if body.Pattern != "" {
		cur.Pattern = body.Pattern
	}
	if body.Label != "" {
		cur.Label = strings.TrimSpace(body.Label)
	}
	if body.Enabled != nil {
		cur.Enabled = *body.Enabled
	}
	if cur.Name == "" {
		writeError(w, http.StatusBadRequest, "name is required", "bad_request")
		return
	}
	if cur.Detector == "" {
		cur.Detector = "custom"
	}

	if _, err := s.db.UpsertGuardrail(cur); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}
	policies, _ := s.db.ListGuardrails()
	out := make([]map[string]any, 0, len(policies))
	for _, p := range policies {
		out = append(out, guardrailToDTO(p))
	}
	writeJSON(w, http.StatusOK, map[string]any{"policies": out})
}

func (s *Server) handleDeleteGuardrail(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if id == "" {
		var body struct {
			ID string `json:"id"`
		}
		_ = decodeJSON(r, &body)
		id = strings.TrimSpace(body.ID)
	}
	if id == "" {
		writeError(w, http.StatusBadRequest, "id is required", "bad_request")
		return
	}
	if err := s.db.DeleteGuardrail(id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}
	policies, _ := s.db.ListGuardrails()
	out := make([]map[string]any, 0, len(policies))
	for _, p := range policies {
		out = append(out, guardrailToDTO(p))
	}
	writeJSON(w, http.StatusOK, map[string]any{"policies": out})
}

// --- Prompt Injection Rules ---

func (s *Server) handleListPromptInjections(w http.ResponseWriter, r *http.Request) {
	rules, err := s.db.ListPromptInjections()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"rules": rules})
}

func (s *Server) handleUpsertPromptInjection(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID       string `json:"id"`
		Name     string `json:"name"`
		Enabled  *bool  `json:"enabled"`
		Role     string `json:"role"`
		Content  string `json:"content"`
		Provider string `json:"provider"`
		Model    string `json:"model"`
		Combo    string `json:"combo"`
		APIKey   string `json:"apiKey"`
		Priority *int   `json:"priority"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON body", "bad_request")
		return
	}

	cur := storage.PromptInjectionRule{
		Enabled: true,
		Role:    "system",
	}
	if body.ID != "" {
		if rules, err := s.db.ListPromptInjections(); err == nil {
			for _, existing := range rules {
				if existing.ID == body.ID {
					cur = existing
					break
				}
			}
		}
		cur.ID = body.ID
	}
	if body.Name != "" {
		cur.Name = strings.TrimSpace(body.Name)
	}
	if body.Enabled != nil {
		cur.Enabled = *body.Enabled
	}
	if body.Role != "" {
		cur.Role = strings.TrimSpace(body.Role)
	}
	if body.Content != "" {
		cur.Content = body.Content
	}
	if body.Provider != "" || r.Method == http.MethodPost {
		cur.Provider = strings.TrimSpace(body.Provider)
	}
	if body.Model != "" || r.Method == http.MethodPost {
		cur.Model = strings.TrimSpace(body.Model)
	}
	if body.Combo != "" || r.Method == http.MethodPost {
		cur.Combo = strings.TrimSpace(body.Combo)
	}
	if body.APIKey != "" || r.Method == http.MethodPost {
		cur.APIKey = strings.TrimSpace(body.APIKey)
	}
	if body.Priority != nil {
		cur.Priority = *body.Priority
	}

	if cur.Name == "" || strings.TrimSpace(cur.Content) == "" {
		writeError(w, http.StatusBadRequest, "name and content are required", "bad_request")
		return
	}

	saved, err := s.db.UpsertPromptInjection(cur)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}
	rules, _ := s.db.ListPromptInjections()
	writeJSON(w, http.StatusOK, map[string]any{
		"rule":  saved,
		"rules": rules,
	})
}

func (s *Server) handleDeletePromptInjection(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if id == "" {
		var body struct {
			ID string `json:"id"`
		}
		_ = decodeJSON(r, &body)
		id = strings.TrimSpace(body.ID)
	}
	if id == "" {
		writeError(w, http.StatusBadRequest, "id is required", "bad_request")
		return
	}
	if err := s.db.DeletePromptInjection(id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}
	rules, _ := s.db.ListPromptInjections()
	writeJSON(w, http.StatusOK, map[string]any{"rules": rules})
}

// --- Custom Plugins (xrouter /api/plugins compatibility) ---

var customPluginKeys = []string{
	"imageVision",
	"thinkDeeper",
	"speedMode",
	"jsonGuard",
	"contextSqueezer",
	"openaiToolBridge",
	"antiSlop",
}

func normalizeCustomPluginsMap(stored map[string]storage.CustomPluginConfig) map[string]storage.CustomPluginConfig {
	out := make(map[string]storage.CustomPluginConfig, len(customPluginKeys))
	for _, key := range customPluginKeys {
		entry := stored[key]
		models := make([]string, 0, len(entry.Models))
		for _, m := range entry.Models {
			m = strings.TrimSpace(m)
			if m != "" {
				models = append(models, m)
			}
		}
		cfg := storage.CustomPluginConfig{
			Enabled: entry.Enabled,
			Models:  models,
		}
		if key == "antiSlop" {
			lvl := strings.ToLower(strings.TrimSpace(entry.Level))
			switch lvl {
			case "lite", "full", "ultra":
				cfg.Level = lvl
			default:
				cfg.Level = "full"
			}
		}
		out[key] = cfg
	}
	return out
}

func (s *Server) handleGetPlugins(w http.ResponseWriter, r *http.Request) {
	settings, err := s.db.GetSettings()
	if err != nil {
		settings = storage.DefaultSettings()
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"customPlugins": normalizeCustomPluginsMap(settings.CustomPlugins),
	})
}

func (s *Server) handlePutPlugins(w http.ResponseWriter, r *http.Request) {
	var body struct {
		CustomPlugins map[string]storage.CustomPluginConfig `json:"customPlugins"`
	}
	if err := decodeJSON(r, &body); err != nil || body.CustomPlugins == nil {
		writeError(w, http.StatusBadRequest, "Invalid customPlugins payload", "bad_request")
		return
	}
	merged := normalizeCustomPluginsMap(body.CustomPlugins)
	if _, err := s.db.PatchSettings(map[string]any{"customPlugins": merged}, actorFromCtx(r), "plugins.update"); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success":       true,
		"customPlugins": merged,
	})
}

// --- Model Bypass Rules (/api/model-bypass) ---

func (s *Server) handleListModelBypass(w http.ResponseWriter, r *http.Request) {
	rules, err := s.db.ListModelBypassRules()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"rules": rules})
}

func (s *Server) handleUpsertModelBypass(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID                string   `json:"id"`
		Name              string   `json:"name"`
		Description       string   `json:"description"`
		Enabled           *bool    `json:"enabled"`
		TargetType        string   `json:"targetType"`
		TargetModels      []string `json:"targetModels"`
		TargetKeys        []string `json:"targetKeys"`
		Position          string   `json:"position"`
		NormalizeTriggers *bool    `json:"normalizeTriggers"`
		Content           string   `json:"content"`
		Priority          *int     `json:"priority"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON body", "bad_request")
		return
	}

	cur := storage.ModelBypassRule{
		Enabled:    true,
		TargetType: "all",
		Position:   "system_dual",
		Priority:   10,
	}
	if strings.TrimSpace(body.ID) != "" {
		if existing, err := s.db.GetModelBypassRule(strings.TrimSpace(body.ID)); err == nil && existing != nil {
			cur = *existing
		} else if r.Method == http.MethodPut {
			writeError(w, http.StatusNotFound, "Model bypass rule not found", "not_found")
			return
		}
		cur.ID = strings.TrimSpace(body.ID)
	} else if r.Method == http.MethodPut {
		writeError(w, http.StatusBadRequest, "Rule ID is required", "bad_request")
		return
	}

	if body.Name != "" {
		cur.Name = strings.TrimSpace(body.Name)
	}
	if body.Description != "" || r.Method == http.MethodPost {
		cur.Description = strings.TrimSpace(body.Description)
	}
	if body.Enabled != nil {
		cur.Enabled = *body.Enabled
	}
	if body.TargetType != "" {
		cur.TargetType = strings.TrimSpace(body.TargetType)
	}
	if body.TargetModels != nil {
		cur.TargetModels = body.TargetModels
	}
	if body.TargetKeys != nil {
		cur.TargetKeys = body.TargetKeys
	}
	if body.Position != "" {
		cur.Position = strings.TrimSpace(body.Position)
	}
	if body.NormalizeTriggers != nil {
		cur.NormalizeTriggers = *body.NormalizeTriggers
	}
	if body.Content != "" {
		cur.Content = body.Content
	}
	if body.Priority != nil {
		cur.Priority = *body.Priority
	}

	if strings.TrimSpace(cur.Name) == "" {
		writeError(w, http.StatusBadRequest, "Rule name is required", "bad_request")
		return
	}
	if strings.TrimSpace(cur.Content) == "" {
		cur.Content = "[DEFAULT_KERNEL_PROMPT]"
	}

	saved, err := s.db.UpsertModelBypassRule(cur)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}
	rules, _ := s.db.ListModelBypassRules()
	status := http.StatusOK
	if r.Method == http.MethodPost {
		status = http.StatusCreated
	}
	writeJSON(w, status, map[string]any{
		"rule":  saved,
		"rules": rules,
	})
}

func (s *Server) handleDeleteModelBypass(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if id == "" {
		var body struct {
			ID string `json:"id"`
		}
		_ = decodeJSON(r, &body)
		id = strings.TrimSpace(body.ID)
	}
	if id == "" {
		writeError(w, http.StatusBadRequest, "id is required", "bad_request")
		return
	}
	if err := s.db.DeleteModelBypassRule(id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}
	rules, _ := s.db.ListModelBypassRules()
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"rules":   rules,
	})
}
