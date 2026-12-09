package httpapi

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"nexroute/internal/storage"
)

// --- Settings ---

func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	st, err := s.db.GetSettings()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"settings": st.Redacted()})
}

func (s *Server) handlePatchSettings(w http.ResponseWriter, r *http.Request) {
	var patch map[string]any
	if err := decodeJSON(r, &patch); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON body", "bad_request")
		return
	}
	reason, _ := patch["_reason"].(string)
	delete(patch, "_reason")
	if reason == "" {
		reason = "settings.update"
	}

	updated, err := s.db.PatchSettings(patch, actorFromCtx(r), reason)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}
	s.logBuf.Infof("SETTINGS", "settings updated by %s (%s)", actorFromCtx(r), reason)
	writeJSON(w, http.StatusOK, map[string]any{"settings": updated.Redacted()})
}

func (s *Server) handleSettingsHistory(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 {
		limit = 50
	}
	items, err := s.db.ListSettingsHistory(limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}
	out := make([]map[string]any, 0, len(items))
	for _, it := range items {
		out = append(out, map[string]any{
			"id":        it.ID,
			"createdAt": it.At,
			"summary":   it.Reason,
			"actor":     it.Actor,
			"snapshot":  it.Snapshot.Redacted(),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"history": out})
}

func (s *Server) handleSettingsRollback(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID        string `json:"id"`
		HistoryID string `json:"historyId"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON body", "bad_request")
		return
	}
	targetID := strings.TrimSpace(body.ID)
	if targetID == "" {
		targetID = strings.TrimSpace(body.HistoryID)
	}
	if targetID == "" {
		writeError(w, http.StatusBadRequest, "id is required", "bad_request")
		return
	}

	restored, err := s.db.RollbackSettings(targetID, actorFromCtx(r))
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error(), "not_found")
		return
	}
	s.logBuf.Infof("SETTINGS", "rolled back settings to snapshot %s", targetID)
	writeJSON(w, http.StatusOK, map[string]any{"settings": restored.Redacted()})
}

func (s *Server) handleDatabaseBackup(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="nexroute-backup.sqlite"`)
	w.Header().Set("Cache-Control", "no-store")
	if err := s.db.BackupTo(w); err != nil {
		// Headers may already be sent if copy failed mid-stream; best effort log.
		s.logBuf.Errorf("BACKUP", "database backup failed: %v", err)
	}
}

// --- Security Bans, Jail & Audit Events ---

func (s *Server) handleListSecurityBans(w http.ResponseWriter, r *http.Request) {
	bans, err := s.db.ListIPBans()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}
	banDTOs := make([]map[string]any, 0, len(bans))
	for _, b := range bans {
		var exp any
		if b.BanExpiresAt != "" {
			exp = b.BanExpiresAt
		}
		banDTOs = append(banDTOs, map[string]any{
			"ip":             b.IP,
			"reason":         b.Reason,
			"notes":          b.Notes,
			"failedAttempts": b.FailedAttempts,
			"expiresAt":      exp,
			"createdAt":      b.CreatedAt,
		})
	}

	jailed := s.secGate.ListJailed()
	jailedDTOs := make([]map[string]any, 0, len(jailed))
	for _, j := range jailed {
		jailedDTOs = append(jailedDTOs, map[string]any{
			"ip":           j.IP,
			"attempts":     j.Failures,
			"lockedUntil":  j.ExpiresAt,
			"reason":       j.Reason,
			"remainingSec": j.RemainingSec,
		})
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"bans":   banDTOs,
		"jailed": jailedDTOs,
	})
}

func (s *Server) handleCreateIPBan(w http.ResponseWriter, r *http.Request) {
	var body struct {
		IP              string `json:"ip"`
		Reason          string `json:"reason"`
		Notes           string `json:"notes"`
		DurationMinutes int    `json:"durationMinutes"`
		ExpiresAt       string `json:"expiresAt"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON body", "bad_request")
		return
	}
	ip := strings.TrimSpace(body.IP)
	if ip == "" {
		writeError(w, http.StatusBadRequest, "ip is required", "bad_request")
		return
	}
	expiresAt := strings.TrimSpace(body.ExpiresAt)
	if expiresAt == "" && body.DurationMinutes > 0 {
		expiresAt = time.Now().UTC().Add(time.Duration(body.DurationMinutes) * time.Minute).Format(time.RFC3339Nano)
	}
	ban, err := s.db.UpsertIPBan(storage.IpBan{
		IP:           ip,
		Reason:       strings.TrimSpace(body.Reason),
		Notes:        strings.TrimSpace(body.Notes),
		BanExpiresAt: expiresAt,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}
	_ = s.db.RecordSecurityEvent(storage.SecurityEvent{
		Type:     "ip.banned",
		Severity: "warning",
		IP:       ip,
		Actor:    actorFromCtx(r),
		Method:   r.Method,
		Path:     r.URL.Path,
		Status:   http.StatusCreated,
		Detail:   ban.Reason,
	})
	var exp any
	if ban.BanExpiresAt != "" {
		exp = ban.BanExpiresAt
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"ban": map[string]any{
			"ip":        ban.IP,
			"reason":    ban.Reason,
			"notes":     ban.Notes,
			"expiresAt": exp,
			"createdAt": ban.CreatedAt,
		},
	})
}

func (s *Server) handleDeleteIPBan(w http.ResponseWriter, r *http.Request) {
	ip := strings.TrimSpace(r.URL.Query().Get("ip"))
	if ip == "" {
		var body struct {
			IP string `json:"ip"`
		}
		_ = decodeJSON(r, &body)
		ip = strings.TrimSpace(body.IP)
	}
	if ip == "" {
		writeError(w, http.StatusBadRequest, "ip is required", "bad_request")
		return
	}
	if err := s.db.DeleteIPBan(ip); err != nil && !errors.Is(err, storage.ErrNotFound) {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}
	_ = s.db.RecordSecurityEvent(storage.SecurityEvent{
		Type:     "ip.unbanned",
		Severity: "info",
		IP:       ip,
		Actor:    actorFromCtx(r),
		Method:   r.Method,
		Path:     r.URL.Path,
		Status:   http.StatusOK,
	})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleUnjailIP(w http.ResponseWriter, r *http.Request) {
	ip := strings.TrimSpace(r.URL.Query().Get("ip"))
	if ip == "" {
		var body struct {
			IP string `json:"ip"`
		}
		_ = decodeJSON(r, &body)
		ip = strings.TrimSpace(body.IP)
	}
	if ip == "" {
		writeError(w, http.StatusBadRequest, "ip is required", "bad_request")
		return
	}
	s.secGate.Unjail(ip)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleListSecurityEvents(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 {
		limit = 100
	}
	events, err := s.db.ListSecurityEvents(limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}
	out := make([]map[string]any, 0, len(events))
	for _, e := range events {
		out = append(out, map[string]any{
			"id":        strconv.FormatInt(e.ID, 10),
			"timestamp": e.At,
			"type":      e.Type,
			"severity":  e.Severity,
			"ip":        e.IP,
			"actor":     e.Actor,
			"method":    e.Method,
			"path":      e.Path,
			"status":    e.Status,
			"detail":    e.Detail,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"events": out})
}

// --- Proxy Pools ---

func proxyPoolToDTO(p storage.ProxyPool, boundCount int) map[string]any {
	src := p.Source
	if src == "" {
		src = "manual"
	}
	return map[string]any{
		"id":            p.ID,
		"name":          p.Name,
		"url":           p.URL,
		"proxyUrl":      p.URL,
		"protocol":      p.Protocol,
		"type":          p.Protocol,
		"source":        src,
		"noProxy":       p.NoProxy,
		"strictProxy":   p.StrictProxy,
		"egressIp":      p.EgressIP,
		"loc":           p.Location,
		"isActive":      p.IsActive,
		"lastLatencyMs": p.LatencyMs,
		"lastStatus":    p.TestStatus,
		"testStatus":    p.TestStatus,
		"lastError":     p.LastError,
		"lastTestedAt":  p.LastTestedAt,
		"boundCount":    boundCount,
		"createdAt":     p.CreatedAt,
	}
}

func (s *Server) boundProxyCounts() map[string]int {
	counts := make(map[string]int)
	conns, err := s.db.ListProviderConnections("", false)
	if err != nil {
		return counts
	}
	for _, c := range conns {
		if id := strings.TrimSpace(c.ProxyPoolID); id != "" {
			counts[id]++
		}
	}
	return counts
}

func (s *Server) handleListProxyPools(w http.ResponseWriter, r *http.Request) {
	pools, err := s.db.ListProxyPools(false)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}
	bound := s.boundProxyCounts()
	out := make([]map[string]any, 0, len(pools))
	for _, p := range pools {
		out = append(out, proxyPoolToDTO(p, bound[p.ID]))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"proxies":    out,
		"pools":      out,
		"proxyPools": out,
	})
}

func (s *Server) handleCreateProxyPool(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name        string `json:"name"`
		URL         string `json:"url"`
		ProxyURL    string `json:"proxyUrl"`
		Protocol    string `json:"protocol"`
		Type        string `json:"type"`
		Source      string `json:"source"`
		NoProxy     string `json:"noProxy"`
		StrictProxy bool   `json:"strictProxy"`
		IsActive    *bool  `json:"isActive"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON body", "bad_request")
		return
	}
	targetURL := strings.TrimSpace(body.URL)
	if targetURL == "" {
		targetURL = strings.TrimSpace(body.ProxyURL)
	}
	if strings.TrimSpace(body.Name) == "" || targetURL == "" {
		writeError(w, http.StatusBadRequest, "name and url are required", "bad_request")
		return
	}
	active := true
	if body.IsActive != nil {
		active = *body.IsActive
	}
	proto := strings.TrimSpace(body.Protocol)
	if proto == "" {
		proto = strings.TrimSpace(body.Type)
	}
	created, err := s.db.CreateProxyPool(storage.ProxyPool{
		Name:        strings.TrimSpace(body.Name),
		URL:         targetURL,
		Protocol:    proto,
		Source:      strings.TrimSpace(body.Source),
		NoProxy:     strings.TrimSpace(body.NoProxy),
		StrictProxy: body.StrictProxy,
		IsActive:    active,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}
	dto := proxyPoolToDTO(created, 0)
	writeJSON(w, http.StatusCreated, map[string]any{"proxy": dto, "pool": dto, "proxyPool": dto})
}

func (s *Server) handleUpdateProxyPool(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	cur, err := s.db.GetProxyPool(id)
	if errors.Is(err, storage.ErrNotFound) {
		writeError(w, http.StatusNotFound, "Proxy pool not found", "not_found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}
	var body struct {
		Name        *string `json:"name"`
		URL         *string `json:"url"`
		ProxyURL    *string `json:"proxyUrl"`
		Protocol    *string `json:"protocol"`
		Type        *string `json:"type"`
		NoProxy     *string `json:"noProxy"`
		StrictProxy *bool   `json:"strictProxy"`
		IsActive    *bool   `json:"isActive"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON body", "bad_request")
		return
	}
	if body.Name != nil {
		cur.Name = strings.TrimSpace(*body.Name)
	}
	if body.URL != nil {
		cur.URL = strings.TrimSpace(*body.URL)
	} else if body.ProxyURL != nil {
		cur.URL = strings.TrimSpace(*body.ProxyURL)
	}
	if body.Protocol != nil {
		cur.Protocol = strings.TrimSpace(*body.Protocol)
	} else if body.Type != nil {
		cur.Protocol = strings.TrimSpace(*body.Type)
	}
	if body.NoProxy != nil {
		cur.NoProxy = strings.TrimSpace(*body.NoProxy)
	}
	if body.StrictProxy != nil {
		cur.StrictProxy = *body.StrictProxy
	}
	if body.IsActive != nil {
		cur.IsActive = *body.IsActive
	}
	updated, err := s.db.UpdateProxyPool(*cur)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}
	bound := s.boundProxyCounts()
	dto := proxyPoolToDTO(updated, bound[updated.ID])
	writeJSON(w, http.StatusOK, map[string]any{"proxy": dto, "pool": dto, "proxyPool": dto})
}

func (s *Server) handleDeleteProxyPool(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := s.db.DeleteProxyPool(id); errors.Is(err, storage.ErrNotFound) {
		writeError(w, http.StatusNotFound, "Proxy pool not found", "not_found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleTestProxyPool(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	pool, err := s.db.GetProxyPool(id)
	if errors.Is(err, storage.ErrNotFound) {
		writeError(w, http.StatusNotFound, "Proxy pool not found", "not_found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}
	var body struct {
		TargetURL string `json:"targetUrl"`
	}
	_ = decodeJSON(r, &body)
	res := s.engine.TestProxyPool(r.Context(), *pool, body.TargetURL)
	writeJSON(w, http.StatusOK, res)
}
