package httpapi

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"nexroute/internal/auth"
	"nexroute/internal/storage"
)

func apiKeyToDTO(k storage.ApiKey, acl *storage.ApiKeyACL, shares []storage.ShareToken) map[string]any {
	if shares == nil {
		shares = []storage.ShareToken{}
	}
	allowed := splitCSV(k.AllowedModels)
	if len(allowed) == 0 {
		allowed = []string{"*"}
	}
	var exp any = nil
	if k.ExpiresAt != "" {
		exp = k.ExpiresAt
	}
	return map[string]any{
		"id":            k.ID,
		"name":          k.Name,
		"keyMasked":     storage.MaskSecret(k.Key),
		"keyPrefix":     storage.KeyPrefix(k.Key),
		"isActive":      k.IsActive,
		"tokenLimit":    k.TokenLimit,
		"usedTokens":    k.UsedTokens,
		"resetInterval": k.ResetInterval,
		"allowedModels": allowed,
		"rpmLimit":      k.RPMLimit,
		"tpmLimit":      k.TPMLimit,
		"ipWhitelist":   splitCSV(k.IPWhitelist),
		"expiresAt":     exp,
		"systemPrompt":  k.SystemPrompt,
		"permissions":   k.Permissions.ToMap(),
		"acl":           acl,
		"shareTokens":   shares,
		"createdAt":     k.CreatedAt,
	}
}

func (s *Server) teamToDTO(t storage.Team) map[string]any {
	now := time.Now().UTC()
	dayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	daySpent, _ := s.db.GetSpendSinceUSD(t.APIKey, dayStart)
	monthSpent, _ := s.db.GetSpendSinceUSD(t.APIKey, monthStart)

	return map[string]any{
		"id":                   t.ID,
		"name":                 t.Name,
		"keyMasked":            storage.MaskSecret(t.APIKey),
		"apiKeyMasked":         storage.MaskSecret(t.APIKey),
		"dailyBudgetUsd":       t.DailySpendLimitUSD,
		"monthlyBudgetUsd":     t.MonthlySpendLimitUSD,
		"dailySpendLimitUsd":   t.DailySpendLimitUSD,
		"monthlySpendLimitUsd": t.MonthlySpendLimitUSD,
		"dailyLimit":           t.DailyLimit,
		"monthlyLimit":         t.MonthlyLimit,
		"dailySpentUsd":        daySpent,
		"monthlySpentUsd":      monthSpent,
		"rpmLimit":             t.RPMLimit,
		"allowedModels":        splitCSV(t.AllowedModels),
		"allowedProviders":     splitCSV(t.AllowedProviders),
		"isActive":             t.Enabled,
		"enabled":              t.Enabled,
		"description":          t.Description,
		"createdAt":            t.CreatedAt,
	}
}

func voucherToDTO(v storage.Voucher) map[string]any {
	rem := 0
	if v.MaxUses > 0 {
		rem = v.MaxUses - v.UsedCount
		if rem < 0 {
			rem = 0
		}
	} else {
		rem = 999999
	}
	return map[string]any{
		"id":            v.ID,
		"code":          v.Code,
		"name":          v.Name,
		"description":   v.Description,
		"tokenLimit":    v.TokenLimit,
		"maxClaims":     v.MaxUses,
		"maxUses":       v.MaxUses,
		"claimedCount":  v.UsedCount,
		"usedCount":     v.UsedCount,
		"remaining":     rem,
		"expiresInDays": v.ExpiresInDays,
		"isBansos":      v.IsBansos,
		"isActive":      v.IsActive,
		"allowedModels": splitCSV(v.AllowedModels),
		"createdAt":     v.CreatedAt,
	}
}

func voucherClaimToDTO(c storage.VoucherClaim) map[string]any {
	return map[string]any{
		"id":           c.ID,
		"voucherId":    c.VoucherID,
		"code":         c.VoucherCode,
		"voucherCode":  c.VoucherCode,
		"apiKeyId":     c.APIKeyID,
		"keyName":      c.APIKeyMasked,
		"apiKeyMasked": c.APIKeyMasked,
		"clientIp":     c.ClientIP,
		"claimedAt":    c.ClaimedAt,
	}
}

// --- Virtual API Keys ---

func (s *Server) handleListKeys(w http.ResponseWriter, r *http.Request) {
	keys, err := s.db.ListApiKeys()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}
	out := make([]map[string]any, 0, len(keys))
	for _, k := range keys {
		acl, _ := s.db.GetApiKeyACL(k.ID)
		shares, _ := s.db.ListShareTokensForKey(k.ID)
		out = append(out, apiKeyToDTO(k, acl, shares))
	}
	writeJSON(w, http.StatusOK, map[string]any{"keys": out})
}

func (s *Server) handleCreateKey(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name          string               `json:"name"`
		CustomSlug    string               `json:"customSlug"`
		CustomKey     string               `json:"customKey"`
		AppendSecret  *bool                `json:"appendSecret"`
		TokenLimit    int64                `json:"tokenLimit"`
		ResetInterval string               `json:"resetInterval"`
		AllowedModels any                  `json:"allowedModels"`
		RPMLimit      int                  `json:"rpmLimit"`
		TPMLimit      int                  `json:"tpmLimit"`
		IPWhitelist   any                  `json:"ipWhitelist"`
		ExpiresAt     string               `json:"expiresAt"`
		SystemPrompt  string               `json:"systemPrompt"`
		Permissions   *storage.Permissions `json:"permissions"`
	}
	if err := decodeJSON(r, &body); err != nil || strings.TrimSpace(body.Name) == "" {
		writeError(w, http.StatusBadRequest, "Key name is required", "bad_request")
		return
	}

	slug := strings.TrimSpace(body.CustomSlug)
	if slug == "" {
		slug = strings.TrimSpace(body.CustomKey)
	}

	var rawKey string
	if slug != "" {
		appendSec := true
		if body.AppendSecret != nil {
			appendSec = *body.AppendSecret
		}
		var err error
		rawKey, err = s.keyMgr.GenerateCustomKey(slug, appendSec)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error(), "bad_request")
			return
		}
	} else {
		rawKey = s.keyMgr.GenerateKey()
	}

	granterRole := "admin"
	createdBy := "admin"
	if sess := sessionFromCtx(r); sess != nil {
		granterRole = sess.Role
		if sess.Role == "apikey" {
			createdBy = sess.KeyID
		}
	}
	perms := storage.DefaultPermissions()
	if body.Permissions != nil {
		perms = auth.ClampSubKeyPermissions(granterRole, *body.Permissions)
	}

	allowed := joinCSVOrStar(stringListFromAny(body.AllowedModels))
	ipWL := strings.Join(stringListFromAny(body.IPWhitelist), ",")

	created, err := s.db.CreateApiKey(storage.ApiKey{
		Key:           rawKey,
		Name:          strings.TrimSpace(body.Name),
		MachineID:     s.cfg.MachineID,
		IsActive:      true,
		TokenLimit:    body.TokenLimit,
		ResetInterval: body.ResetInterval,
		AllowedModels: allowed,
		RPMLimit:      body.RPMLimit,
		TPMLimit:      body.TPMLimit,
		IPWhitelist:   ipWL,
		ExpiresAt:     strings.TrimSpace(body.ExpiresAt),
		SystemPrompt:  body.SystemPrompt,
		Permissions:   perms,
		CreatedBy:     createdBy,
	})
	if errors.Is(err, storage.ErrConflict) {
		writeError(w, http.StatusConflict, "API key already exists", "conflict")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}

	acl, _ := s.db.GetApiKeyACL(created.ID)
	writeJSON(w, http.StatusCreated, map[string]any{
		"key":    apiKeyToDTO(created, acl, nil),
		"rawKey": rawKey,
	})
}

func (s *Server) handleUpdateKey(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	existing, err := s.db.GetApiKeyByID(id)
	if errors.Is(err, storage.ErrNotFound) {
		writeError(w, http.StatusNotFound, "API key not found", "not_found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}

	var patch struct {
		Name          *string              `json:"name"`
		IsActive      *bool                `json:"isActive"`
		TokenLimit    *int64               `json:"tokenLimit"`
		ResetInterval *string              `json:"resetInterval"`
		AllowedModels any                  `json:"allowedModels"`
		RPMLimit      *int                 `json:"rpmLimit"`
		TPMLimit      *int                 `json:"tpmLimit"`
		IPWhitelist   any                  `json:"ipWhitelist"`
		ExpiresAt     *string              `json:"expiresAt"`
		SystemPrompt  *string              `json:"systemPrompt"`
		Permissions   *storage.Permissions `json:"permissions"`
	}
	if err := decodeJSON(r, &patch); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload", "bad_request")
		return
	}
	if patch.Name != nil {
		existing.Name = strings.TrimSpace(*patch.Name)
	}
	if patch.IsActive != nil {
		existing.IsActive = *patch.IsActive
	}
	if patch.TokenLimit != nil {
		existing.TokenLimit = *patch.TokenLimit
	}
	if patch.ResetInterval != nil {
		existing.ResetInterval = strings.TrimSpace(*patch.ResetInterval)
	}
	if patch.AllowedModels != nil {
		existing.AllowedModels = joinCSVOrStar(stringListFromAny(patch.AllowedModels))
	}
	if patch.RPMLimit != nil {
		existing.RPMLimit = *patch.RPMLimit
	}
	if patch.TPMLimit != nil {
		existing.TPMLimit = *patch.TPMLimit
	}
	if patch.IPWhitelist != nil {
		existing.IPWhitelist = strings.Join(stringListFromAny(patch.IPWhitelist), ",")
	}
	if patch.ExpiresAt != nil {
		existing.ExpiresAt = strings.TrimSpace(*patch.ExpiresAt)
	}
	if patch.SystemPrompt != nil {
		existing.SystemPrompt = *patch.SystemPrompt
	}
	if patch.Permissions != nil {
		granterRole := "admin"
		if sess := sessionFromCtx(r); sess != nil {
			granterRole = sess.Role
		}
		existing.Permissions = auth.ClampSubKeyPermissions(granterRole, *patch.Permissions)
	}

	updated, err := s.db.UpdateApiKey(*existing)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}
	acl, _ := s.db.GetApiKeyACL(updated.ID)
	shares, _ := s.db.ListShareTokensForKey(updated.ID)
	writeJSON(w, http.StatusOK, map[string]any{"key": apiKeyToDTO(updated, acl, shares)})
}

func (s *Server) handleDeleteKey(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := s.db.DeleteApiKey(id); errors.Is(err, storage.ErrNotFound) {
		writeError(w, http.StatusNotFound, "API key not found", "not_found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}
	s.sessionMgr.BumpSessionVersion("key:" + id)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleRotateKey(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	existing, err := s.db.GetApiKeyByID(id)
	if errors.Is(err, storage.ErrNotFound) {
		writeError(w, http.StatusNotFound, "API key not found", "not_found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}
	newRaw := s.keyMgr.GenerateKey()
	existing.Key = newRaw
	existing.MachineID = s.cfg.MachineID
	updated, err := s.db.UpdateApiKey(*existing)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}
	s.sessionMgr.BumpSessionVersion("key:" + id)
	acl, _ := s.db.GetApiKeyACL(updated.ID)
	shares, _ := s.db.ListShareTokensForKey(updated.ID)
	writeJSON(w, http.StatusOK, map[string]any{
		"key":    apiKeyToDTO(updated, acl, shares),
		"rawKey": newRaw,
	})
}

func (s *Server) handleGetKeyACL(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	acl, err := s.db.GetApiKeyACL(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"acl": acl})
}

func (s *Server) handleSetKeyACL(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var body struct {
		DeniedModels     any    `json:"deniedModels"`
		AllowedProviders any    `json:"allowedProviders"`
		Notes            string `json:"notes"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload", "bad_request")
		return
	}
	saved, err := s.db.SetApiKeyACL(storage.ApiKeyACL{
		APIKeyID:         id,
		DeniedModels:     stringListFromAny(body.DeniedModels),
		AllowedProviders: stringListFromAny(body.AllowedProviders),
		Notes:            body.Notes,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"acl": saved})
}

func (s *Server) handleListKeyShares(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	tokens, err := s.db.ListShareTokensForKey(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tokens": tokens})
}

func (s *Server) handleCreateKeyShare(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if _, err := s.db.GetApiKeyByID(id); errors.Is(err, storage.ErrNotFound) {
		writeError(w, http.StatusNotFound, "API key not found", "not_found")
		return
	}
	var body struct {
		Label         string `json:"label"`
		ExpiresInDays int    `json:"expiresInDays"`
	}
	_ = decodeJSON(r, &body)
	exp := ""
	if body.ExpiresInDays > 0 {
		exp = time.Now().UTC().Add(time.Duration(body.ExpiresInDays) * 24 * time.Hour).Format(time.RFC3339)
	}
	created, err := s.db.CreateShareToken(storage.ShareToken{
		APIKeyID:  id,
		Label:     strings.TrimSpace(body.Label),
		ExpiresAt: exp,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"shareToken": created})
}

func (s *Server) handleDeleteKeyShare(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimSpace(r.URL.Query().Get("token"))
	if token == "" {
		writeError(w, http.StatusBadRequest, "token query param is required", "bad_request")
		return
	}
	if err := s.db.DeleteShareToken(token); errors.Is(err, storage.ErrNotFound) {
		writeError(w, http.StatusNotFound, "Share token not found", "not_found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handlePublicShare(w http.ResponseWriter, r *http.Request) {
	token := chi.URLParam(r, "token")
	st, err := s.db.GetShareToken(token)
	if errors.Is(err, storage.ErrNotFound) {
		writeError(w, http.StatusNotFound, "Share link not found", "not_found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}
	if st.ExpiresAt != "" {
		if ts, err := time.Parse(time.RFC3339, st.ExpiresAt); err == nil && time.Now().UTC().After(ts) {
			writeError(w, http.StatusGone, "Share link has expired", "share_expired")
			return
		}
	}
	key, err := s.db.GetApiKeyByID(st.APIKeyID)
	if err != nil {
		writeError(w, http.StatusNotFound, "Associated API key no longer exists", "not_found")
		return
	}
	_ = s.db.TouchShareToken(token)

	stats, _ := s.db.GetUsageStats("30d", key.Key)
	recent := make([]map[string]any, 0, len(stats.RecentRequests))
	for _, rec := range stats.RecentRequests {
		recent = append(recent, usageRecordToDTO(rec, key.Name))
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"label":          st.Label,
		"keyName":        key.Name,
		"usedTokens":     key.UsedTokens,
		"tokenLimit":     key.TokenLimit,
		"resetInterval":  key.ResetInterval,
		"totalRequests":  stats.Totals.Requests,
		"totalCost":      stats.Totals.Cost,
		"recentRequests": recent,
	})
}

// --- Teams ---

func (s *Server) handleListTeams(w http.ResponseWriter, r *http.Request) {
	teams, err := s.db.ListTeams()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}
	out := make([]map[string]any, 0, len(teams))
	for _, t := range teams {
		out = append(out, s.teamToDTO(t))
	}
	writeJSON(w, http.StatusOK, map[string]any{"teams": out})
}

func (s *Server) handleCreateTeam(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name                 string   `json:"name"`
		Description          string   `json:"description"`
		DailyBudgetUSD       *float64 `json:"dailyBudgetUsd"`
		MonthlyBudgetUSD     *float64 `json:"monthlyBudgetUsd"`
		DailySpendLimitUSD   *float64 `json:"dailySpendLimitUsd"`
		MonthlySpendLimitUSD *float64 `json:"monthlySpendLimitUsd"`
		DailyLimit           int64    `json:"dailyLimit"`
		MonthlyLimit         int64    `json:"monthlyLimit"`
		RPMLimit             int      `json:"rpmLimit"`
		AllowedModels        any      `json:"allowedModels"`
		AllowedProviders     any      `json:"allowedProviders"`
		IsActive             *bool    `json:"isActive"`
		Enabled              *bool    `json:"enabled"`
	}
	if err := decodeJSON(r, &body); err != nil || strings.TrimSpace(body.Name) == "" {
		writeError(w, http.StatusBadRequest, "Team name is required", "bad_request")
		return
	}
	enabled := true
	if body.IsActive != nil {
		enabled = *body.IsActive
	} else if body.Enabled != nil {
		enabled = *body.Enabled
	}
	var dailyCap, monthlyCap float64
	if body.DailyBudgetUSD != nil {
		dailyCap = *body.DailyBudgetUSD
	} else if body.DailySpendLimitUSD != nil {
		dailyCap = *body.DailySpendLimitUSD
	}
	if body.MonthlyBudgetUSD != nil {
		monthlyCap = *body.MonthlyBudgetUSD
	} else if body.MonthlySpendLimitUSD != nil {
		monthlyCap = *body.MonthlySpendLimitUSD
	}

	rawKey := s.keyMgr.GenerateKey()
	created, err := s.db.CreateTeam(storage.Team{
		Name:                 strings.TrimSpace(body.Name),
		APIKey:               rawKey,
		Enabled:              enabled,
		Description:          body.Description,
		AllowedModels:        joinCSVOrStar(stringListFromAny(body.AllowedModels)),
		AllowedProviders:     joinCSVOrStar(stringListFromAny(body.AllowedProviders)),
		RPMLimit:             body.RPMLimit,
		DailyLimit:           body.DailyLimit,
		MonthlyLimit:         body.MonthlyLimit,
		DailySpendLimitUSD:   dailyCap,
		MonthlySpendLimitUSD: monthlyCap,
	})
	if errors.Is(err, storage.ErrConflict) {
		writeError(w, http.StatusConflict, "Team name already exists", "conflict")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"team":      s.teamToDTO(created),
		"rawApiKey": rawKey,
	})
}

func (s *Server) handleUpdateTeam(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	existing, err := s.db.GetTeamByID(id)
	if errors.Is(err, storage.ErrNotFound) {
		writeError(w, http.StatusNotFound, "Team not found", "not_found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}
	var patch struct {
		Name                 *string  `json:"name"`
		Description          *string  `json:"description"`
		DailyBudgetUSD       *float64 `json:"dailyBudgetUsd"`
		MonthlyBudgetUSD     *float64 `json:"monthlyBudgetUsd"`
		DailySpendLimitUSD   *float64 `json:"dailySpendLimitUsd"`
		MonthlySpendLimitUSD *float64 `json:"monthlySpendLimitUsd"`
		DailyLimit           *int64   `json:"dailyLimit"`
		MonthlyLimit         *int64   `json:"monthlyLimit"`
		RPMLimit             *int     `json:"rpmLimit"`
		AllowedModels        any      `json:"allowedModels"`
		AllowedProviders     any      `json:"allowedProviders"`
		IsActive             *bool    `json:"isActive"`
		Enabled              *bool    `json:"enabled"`
	}
	if err := decodeJSON(r, &patch); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload", "bad_request")
		return
	}
	if patch.Name != nil && strings.TrimSpace(*patch.Name) != "" {
		existing.Name = strings.TrimSpace(*patch.Name)
	}
	if patch.Description != nil {
		existing.Description = *patch.Description
	}
	if patch.DailyBudgetUSD != nil {
		existing.DailySpendLimitUSD = *patch.DailyBudgetUSD
	} else if patch.DailySpendLimitUSD != nil {
		existing.DailySpendLimitUSD = *patch.DailySpendLimitUSD
	}
	if patch.MonthlyBudgetUSD != nil {
		existing.MonthlySpendLimitUSD = *patch.MonthlyBudgetUSD
	} else if patch.MonthlySpendLimitUSD != nil {
		existing.MonthlySpendLimitUSD = *patch.MonthlySpendLimitUSD
	}
	if patch.RPMLimit != nil {
		existing.RPMLimit = *patch.RPMLimit
	}
	if patch.DailyLimit != nil {
		existing.DailyLimit = *patch.DailyLimit
	}
	if patch.MonthlyLimit != nil {
		existing.MonthlyLimit = *patch.MonthlyLimit
	}
	if patch.AllowedModels != nil {
		existing.AllowedModels = joinCSVOrStar(stringListFromAny(patch.AllowedModels))
	}
	if patch.AllowedProviders != nil {
		existing.AllowedProviders = joinCSVOrStar(stringListFromAny(patch.AllowedProviders))
	}
	if patch.IsActive != nil {
		existing.Enabled = *patch.IsActive
	} else if patch.Enabled != nil {
		existing.Enabled = *patch.Enabled
	}

	updated, err := s.db.UpdateTeam(*existing)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"team": s.teamToDTO(updated)})
}

func (s *Server) handleDeleteTeam(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := s.db.DeleteTeam(id); errors.Is(err, storage.ErrNotFound) {
		writeError(w, http.StatusNotFound, "Team not found", "not_found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// --- Vouchers & Public Bansos Faucet ---

func (s *Server) handleListVouchers(w http.ResponseWriter, r *http.Request) {
	vouchers, err := s.db.ListVouchers()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}
	claims, _ := s.db.ListVoucherClaims("", 100)

	vOut := make([]map[string]any, 0, len(vouchers))
	for _, v := range vouchers {
		vOut = append(vOut, voucherToDTO(v))
	}
	cOut := make([]map[string]any, 0, len(claims))
	for _, c := range claims {
		cOut = append(cOut, voucherClaimToDTO(c))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"vouchers": vOut,
		"claims":   cOut,
	})
}

func (s *Server) handleCreateVoucher(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Code          string `json:"code"`
		Name          string `json:"name"`
		Description   string `json:"description"`
		TokenLimit    int64  `json:"tokenLimit"`
		MaxClaims     *int   `json:"maxClaims"`
		MaxUses       *int   `json:"maxUses"`
		ExpiresInDays int    `json:"expiresInDays"`
		RPMLimit      int    `json:"rpmLimit"`
		TPMLimit      int    `json:"tpmLimit"`
		AllowedModels any    `json:"allowedModels"`
		IsBansos      *bool  `json:"isBansos"`
		IsActive      *bool  `json:"isActive"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload", "bad_request")
		return
	}
	maxUses := 10
	if body.MaxClaims != nil {
		maxUses = *body.MaxClaims
	} else if body.MaxUses != nil {
		maxUses = *body.MaxUses
	}
	isActive := true
	if body.IsActive != nil {
		isActive = *body.IsActive
	}
	isBansos := true
	if body.IsBansos != nil {
		isBansos = *body.IsBansos
	}

	created, err := s.db.CreateVoucher(storage.Voucher{
		Code:          body.Code,
		Name:          body.Name,
		Description:   body.Description,
		TokenLimit:    body.TokenLimit,
		MaxUses:       maxUses,
		ExpiresInDays: body.ExpiresInDays,
		RPMLimit:      body.RPMLimit,
		TPMLimit:      body.TPMLimit,
		AllowedModels: joinCSVOrStar(stringListFromAny(body.AllowedModels)),
		IsBansos:      isBansos,
		IsActive:      isActive,
	})
	if errors.Is(err, storage.ErrConflict) {
		writeError(w, http.StatusConflict, "Voucher code already exists", "conflict")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"voucher": voucherToDTO(created)})
}

func (s *Server) handleUpdateVoucher(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	existing, err := s.db.GetVoucherByID(id)
	if errors.Is(err, storage.ErrNotFound) {
		writeError(w, http.StatusNotFound, "Voucher not found", "not_found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}
	var patch struct {
		Code          *string `json:"code"`
		Name          *string `json:"name"`
		Description   *string `json:"description"`
		TokenLimit    *int64  `json:"tokenLimit"`
		MaxClaims     *int    `json:"maxClaims"`
		MaxUses       *int    `json:"maxUses"`
		ExpiresInDays *int    `json:"expiresInDays"`
		AllowedModels any     `json:"allowedModels"`
		IsBansos      *bool   `json:"isBansos"`
		IsActive      *bool   `json:"isActive"`
	}
	if err := decodeJSON(r, &patch); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload", "bad_request")
		return
	}
	if patch.Code != nil && strings.TrimSpace(*patch.Code) != "" {
		existing.Code = strings.TrimSpace(*patch.Code)
	}
	if patch.Name != nil {
		existing.Name = strings.TrimSpace(*patch.Name)
	}
	if patch.Description != nil {
		existing.Description = *patch.Description
	}
	if patch.TokenLimit != nil {
		existing.TokenLimit = *patch.TokenLimit
	}
	if patch.MaxClaims != nil {
		existing.MaxUses = *patch.MaxClaims
	} else if patch.MaxUses != nil {
		existing.MaxUses = *patch.MaxUses
	}
	if patch.ExpiresInDays != nil {
		existing.ExpiresInDays = *patch.ExpiresInDays
	}
	if patch.AllowedModels != nil {
		existing.AllowedModels = joinCSVOrStar(stringListFromAny(patch.AllowedModels))
	}
	if patch.IsBansos != nil {
		existing.IsBansos = *patch.IsBansos
	}
	if patch.IsActive != nil {
		existing.IsActive = *patch.IsActive
	}
	updated, err := s.db.UpdateVoucher(*existing)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"voucher": voucherToDTO(updated)})
}

func (s *Server) handleDeleteVoucher(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := s.db.DeleteVoucher(id); errors.Is(err, storage.ErrNotFound) {
		writeError(w, http.StatusNotFound, "Voucher not found", "not_found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handlePublicVoucherChallenge(w http.ResponseWriter, r *http.Request) {
	ip := clientIPFromCtx(r)
	ch := s.secGate.MintChallenge(ip)
	vouchers, _ := s.db.ListActivePublicVouchers()

	activeList := make([]map[string]any, 0, len(vouchers))
	for _, v := range vouchers {
		rem := 999999
		if v.MaxUses > 0 {
			rem = v.MaxUses - v.UsedCount
			if rem < 0 {
				rem = 0
			}
		}
		activeList = append(activeList, map[string]any{
			"code":        v.Code,
			"name":        v.Name,
			"description": v.Description,
			"tokenLimit":  v.TokenLimit,
			"remaining":   rem,
		})
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"challengeId":    ch.ChallengeID,
		"question":       ch.Question,
		"difficulty":     ch.Difficulty,
		"bansosEnabled":  len(activeList) > 0,
		"activeVouchers": activeList,
	})
}

func (s *Server) handlePublicVoucherClaim(w http.ResponseWriter, r *http.Request) {
	ip := clientIPFromCtx(r)
	release, ok := s.secGate.AcquireClaimLock(ip)
	if !ok {
		writeError(w, http.StatusTooManyRequests, "Another claim from your network is in progress", "claim_in_progress")
		return
	}
	defer release()

	var body struct {
		Code              string `json:"code"`
		ChallengeID       string `json:"challengeId"`
		Answer            string `json:"answer"`
		ChallengeAnswer   string `json:"challengeAnswer"`
		DeviceFP          string `json:"deviceFp"`
		DeviceFingerprint string `json:"deviceFingerprint"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload", "bad_request")
		return
	}
	answer := strings.TrimSpace(body.Answer)
	if answer == "" {
		answer = strings.TrimSpace(body.ChallengeAnswer)
	}
	deviceFP := strings.TrimSpace(body.DeviceFP)
	if deviceFP == "" {
		deviceFP = strings.TrimSpace(body.DeviceFingerprint)
	}

	if err := s.secGate.VerifyChallenge(body.ChallengeID, answer, ip); err != nil {
		writeError(w, http.StatusBadRequest, err.Error(), "invalid_challenge")
		return
	}

	code := strings.ToUpper(strings.TrimSpace(body.Code))
	var voucher *storage.Voucher
	var err error
	if code == "" {
		list, _ := s.db.ListActivePublicVouchers()
		if len(list) == 0 {
			writeError(w, http.StatusNotFound, "No active community voucher available", "no_active_voucher")
			return
		}
		voucher = &list[0]
	} else {
		voucher, err = s.db.GetVoucherByCode(code)
		if err != nil {
			writeError(w, http.StatusNotFound, "Voucher code not found", "voucher_not_found")
			return
		}
	}

	if err := s.secGate.CheckVoucherClaimLimits(voucher.ID, ip, deviceFP); err != nil {
		status := http.StatusTooManyRequests
		if errors.Is(err, storage.ErrAlreadyClaimed) {
			status = http.StatusConflict
		}
		writeError(w, status, err.Error(), "claim_restricted")
		return
	}

	rawKey := s.keyMgr.GenerateKey()
	exp := ""
	if voucher.ExpiresInDays > 0 {
		exp = time.Now().UTC().Add(time.Duration(voucher.ExpiresInDays) * 24 * time.Hour).Format(time.RFC3339)
	}
	createdKey, err := s.db.CreateApiKey(storage.ApiKey{
		Key:           rawKey,
		Name:          "Voucher " + voucher.Code,
		MachineID:     s.cfg.MachineID,
		IsActive:      true,
		TokenLimit:    voucher.TokenLimit,
		ResetInterval: "never",
		AllowedModels: voucher.AllowedModels,
		RPMLimit:      voucher.RPMLimit,
		TPMLimit:      voucher.TPMLimit,
		ExpiresAt:     exp,
		Permissions:   storage.DefaultPermissions(),
		CreatedBy:     "voucher:" + voucher.ID,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to mint API key", "internal_error")
		return
	}

	if _, err := s.db.RecordVoucherClaim(voucher.ID, storage.VoucherClaim{
		APIKeyID:  createdKey.ID,
		APIKeyRaw: rawKey,
		ClientIP:  ip,
		DeviceFP:  deviceFP,
	}); err != nil {
		_ = s.db.DeleteApiKey(createdKey.ID)
		status := http.StatusBadRequest
		if errors.Is(err, storage.ErrVoucherExhausted) {
			status = http.StatusConflict
		}
		writeError(w, status, err.Error(), "voucher_claim_failed")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"apiKey":     rawKey,
		"key":        apiKeyToDTO(createdKey, nil, nil),
		"name":       createdKey.Name,
		"tokenLimit": createdKey.TokenLimit,
		"expiresAt":  createdKey.ExpiresAt,
	})
}
