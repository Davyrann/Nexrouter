package httpapi

import (
	"math"
	"net/http"
	"runtime"
	"strconv"
	"strings"
	"time"

	"nexroute/internal/auth"
	"nexroute/internal/storage"
)

func (s *Server) buildHealthPayload() map[string]any {
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	memMb := math.Round((float64(mem.Alloc)/(1024*1024))*100) / 100

	portNum, _ := strconv.Atoi(s.cfg.Port)
	_, providersTotal, _ := s.db.CountProviderConnections()
	activeKeys, _ := s.db.CountActiveApiKeys()

	return map[string]any{
		"ok":              true,
		"engine":          "nexroute-go",
		"version":         s.cfg.Version,
		"port":            portNum,
		"uptimeSec":       int64(time.Since(s.startedAt).Seconds()),
		"memoryMb":        memMb,
		"activeRequests":  s.usageHub.ActiveCount(),
		"providersCount":  providersTotal,
		"activeKeysCount": activeKeys,
	}
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.buildHealthPayload())
}

func (s *Server) handleAuthStatus(w http.ResponseWriter, r *http.Request) {
	settings, _ := s.db.GetSettings()
	session := s.sessionMgr.SessionFromRequest(r)

	if session != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"authenticated":        true,
			"role":                 session.Role,
			"requireLogin":         settings.RequireLogin,
			"requireApiKey":        settings.RequireAPIKey,
			"defaultPasswordInUse": s.sessionMgr.DefaultPasswordInUse(),
			"permissions":          session.Permissions.ToMap(),
		})
		return
	}

	if !settings.RequireLogin {
		writeJSON(w, http.StatusOK, map[string]any{
			"authenticated":        true,
			"role":                 "admin",
			"requireLogin":         false,
			"requireApiKey":        settings.RequireAPIKey,
			"defaultPasswordInUse": s.sessionMgr.DefaultPasswordInUse(),
			"permissions":          storage.FullPermissions().ToMap(),
		})
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"authenticated":        false,
		"role":                 "anonymous",
		"requireLogin":         true,
		"requireApiKey":        settings.RequireAPIKey,
		"defaultPasswordInUse": s.sessionMgr.DefaultPasswordInUse(),
		"permissions":          map[string]bool{},
	})
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	ip := clientIPFromCtx(r)
	if jailed, retrySec := s.secGate.IsJailed(ip); jailed {
		w.Header().Set("Retry-After", strconv.FormatInt(retrySec, 10))
		writeError(w, http.StatusTooManyRequests, "Too many failed login attempts; IP temporarily locked", "login_locked")
		return
	}

	var body struct {
		Password string `json:"password"`
		APIKey   string `json:"apiKey"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload", "bad_request")
		return
	}

	// API-key dashboard login.
	if strings.TrimSpace(body.APIKey) != "" {
		rawKey := strings.TrimSpace(body.APIKey)
		vr := s.keyMgr.ValidateAPIKey(rawKey, "", "", ip)
		if !vr.Valid || vr.Key == nil {
			s.secGate.RecordLoginFailure(ip, "Failed API key dashboard login")
			_ = s.db.RecordSecurityEvent(storage.SecurityEvent{
				Type: "login.apikey.fail", Severity: "warning", IP: ip,
				Method: r.Method, Path: r.URL.Path, Status: vr.HTTPStatus, Detail: vr.Message, UserAgent: r.UserAgent(),
			})
			writeError(w, http.StatusUnauthorized, vr.Message, vr.Code)
			return
		}
		tok, err := s.sessionMgr.MintToken(auth.SessionClaims{
			Role:          "apikey",
			KeyID:         vr.Key.ID,
			KeyName:       vr.Key.Name,
			APIKey:        vr.Key.Key,
			Permissions:   vr.Key.Permissions,
			AllowedModels: vr.Key.AllowedModels,
			TokenLimit:    vr.Key.TokenLimit,
		})
		if err != nil {
			writeError(w, http.StatusInternalServerError, "Failed to create session", "internal_error")
			return
		}
		s.secGate.ClearLoginFailures(ip)
		s.sessionMgr.SetAuthCookie(w, r, tok)
		_ = s.db.RecordSecurityEvent(storage.SecurityEvent{
			Type: "login.ok", Severity: "info", IP: ip, Actor: "key:" + vr.Key.Name,
			Method: r.Method, Path: r.URL.Path, Status: http.StatusOK, UserAgent: r.UserAgent(),
		})
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":          true,
			"role":        "apikey",
			"permissions": vr.Key.Permissions.ToMap(),
		})
		return
	}

	// Admin password login.
	ok, usingDefault, err := s.sessionMgr.VerifyAdminPassword(body.Password)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to verify password", "internal_error")
		return
	}
	if !ok {
		jailed, remaining, retrySec := s.secGate.RecordLoginFailure(ip, "Invalid admin password")
		_ = s.db.RecordSecurityEvent(storage.SecurityEvent{
			Type: "login.fail", Severity: "warning", IP: ip, Actor: "admin",
			Method: r.Method, Path: r.URL.Path, Status: http.StatusUnauthorized, Detail: "Invalid password", UserAgent: r.UserAgent(),
		})
		if jailed {
			w.Header().Set("Retry-After", strconv.FormatInt(retrySec, 10))
			writeError(w, http.StatusTooManyRequests, "Too many failed attempts; IP temporarily locked", "login_locked")
			return
		}
		writeError(w, http.StatusUnauthorized, "Invalid password ("+strconv.Itoa(remaining)+" attempts left before lockout)", "invalid_password")
		return
	}

	if s.sessionMgr.IsRemoteDefaultPasswordBlocked(ip, usingDefault) {
		_ = s.db.RecordSecurityEvent(storage.SecurityEvent{
			Type: "login.default_password_remote", Severity: "warning", IP: ip, Actor: "admin",
			Method: r.Method, Path: r.URL.Path, Status: http.StatusForbidden,
			Detail: "Remote login with compiled default password blocked", UserAgent: r.UserAgent(),
		})
		writeError(w, http.StatusForbidden, "Default password is only allowed from localhost/LAN. Change password locally or set INITIAL_PASSWORD.", "default_password_remote")
		return
	}

	tok, err := s.sessionMgr.MintToken(auth.SessionClaims{Role: "admin"})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to create session", "internal_error")
		return
	}
	s.secGate.ClearLoginFailures(ip)
	s.sessionMgr.SetAuthCookie(w, r, tok)
	_ = s.db.RecordSecurityEvent(storage.SecurityEvent{
		Type: "login.ok", Severity: "info", IP: ip, Actor: "admin",
		Method: r.Method, Path: r.URL.Path, Status: http.StatusOK, UserAgent: r.UserAgent(),
	})

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":          true,
		"role":        "admin",
		"permissions": storage.FullPermissions().ToMap(),
	})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if sess := s.sessionMgr.SessionFromRequest(r); sess != nil {
		_ = s.sessionMgr.RevokeToken(sess)
	}
	s.sessionMgr.ClearAuthCookie(w)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleResetPassword(w http.ResponseWriter, r *http.Request) {
	var body struct {
		CurrentPassword string `json:"currentPassword"`
		NewPassword     string `json:"newPassword"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload", "bad_request")
		return
	}
	if len(body.NewPassword) < 6 {
		writeError(w, http.StatusBadRequest, "New password must be at least 6 characters", "weak_password")
		return
	}

	ok, _, err := s.sessionMgr.VerifyAdminPassword(body.CurrentPassword)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Password check failed", "internal_error")
		return
	}
	if !ok {
		writeError(w, http.StatusUnauthorized, "Current password is incorrect", "invalid_password")
		return
	}

	hash, err := auth.HashPassword(body.NewPassword)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to hash password", "internal_error")
		return
	}
	if err := s.db.SetAdminPasswordHash(hash); err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to persist password", "internal_error")
		return
	}

	// Rotate session version & re-issue a fresh admin cookie so current session stays signed in.
	s.sessionMgr.BumpSessionVersion("admin")
	if tok, err := s.sessionMgr.MintToken(auth.SessionClaims{Role: "admin"}); err == nil {
		s.sessionMgr.SetAuthCookie(w, r, tok)
	}
	_ = s.db.RecordSecurityEvent(storage.SecurityEvent{
		Type: "auth.password_changed", Severity: "info", IP: clientIPFromCtx(r), Actor: "admin",
		Method: r.Method, Path: r.URL.Path, Status: http.StatusOK, UserAgent: r.UserAgent(),
	})

	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
