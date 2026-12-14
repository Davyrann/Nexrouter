package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"nexroute/internal/auth"
	"nexroute/internal/config"
	"nexroute/internal/oauth"
	"nexroute/internal/router"
	"nexroute/internal/storage"
	"nexroute/internal/telemetry"
)

type ctxSessionKey struct{}
type ctxClientIPKey struct{}

// Server implements the complete Nexroute HTTP API and embedded SPA host.
type Server struct {
	cfg        *config.Config
	db         *storage.DB
	sessionMgr *auth.SessionManager
	keyMgr     *auth.KeyManager
	secGate    *auth.SecurityGate
	engine     *router.Engine
	usageHub   *telemetry.UsageHub
	logBuf     *telemetry.LogBuffer
	liveEvents *LiveHub
	oauthProxy *oauth.ProxyManager
	webFS      fs.FS
	startedAt  time.Time
	mux        *chi.Mux
}

func NewServer(
	cfg *config.Config,
	db *storage.DB,
	sessionMgr *auth.SessionManager,
	keyMgr *auth.KeyManager,
	secGate *auth.SecurityGate,
	engine *router.Engine,
	usageHub *telemetry.UsageHub,
	logBuf *telemetry.LogBuffer,
	webFS fs.FS,
) *Server {
	s := &Server{
		cfg:        cfg,
		db:         db,
		sessionMgr: sessionMgr,
		keyMgr:     keyMgr,
		secGate:    secGate,
		engine:     engine,
		usageHub:   usageHub,
		logBuf:     logBuf,
		liveEvents: NewLiveHub(),
		oauthProxy: oauth.NewProxyManager(db),
		webFS:      webFS,
		startedAt:  time.Now(),
		mux:        chi.NewRouter(),
	}
	if db != nil {
		db.SetOnChange(func(topic string) {
			s.liveEvents.Publish(topic)
		})
	}
	s.registerRoutes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mux.ServeHTTP(w, r)
}

func (s *Server) registerRoutes() {
	r := s.mux
	r.Use(middleware.Recoverer)
	r.Use(s.securityHeadersMiddleware)
	r.Use(s.corsMiddleware)
	r.Use(s.clientIPAndSecurityMiddleware)

	// --- Public & Auth Routes ---
	r.Get("/api/health", s.handleHealth)
	r.Get("/api/auth/status", s.handleAuthStatus)
	r.Post("/api/auth/login", s.handleLogin)
	r.Post("/api/auth/logout", s.handleLogout)
	r.With(s.requireAdminAuth).Post("/api/auth/reset-password", s.handleResetPassword)

	// Public Bansos voucher claim & public read-only key share.
	r.Get("/api/vouchers/claim", s.handlePublicVoucherChallenge)
	r.Post("/api/vouchers/claim", s.handlePublicVoucherClaim)
	r.Get("/api/share/{token}", s.handlePublicShare)

	// --- LLM Wire Endpoints (API-key gated per settings.requireApiKey) ---
	r.Post("/v1/chat/completions", s.handleV1ChatCompletions)
	r.Post("/api/v1/chat/completions", s.handleV1ChatCompletions)
	r.Post("/v1/v1/chat/completions", s.handleV1ChatCompletions)

	r.Post("/v1/messages", s.handleV1Messages)
	r.Post("/api/v1/messages", s.handleV1Messages)
	r.Post("/v1/messages/count_tokens", s.handleV1CountTokens)
	r.Post("/api/v1/messages/count_tokens", s.handleV1CountTokens)

	r.Post("/v1/responses", s.handleV1Responses)
	r.Post("/api/v1/responses", s.handleV1Responses)
	r.Post("/responses", s.handleV1Responses)

	r.Get("/v1/models", s.handleV1Models)
	r.Get("/api/v1/models", s.handleV1Models)
	r.Get("/models", s.handleV1Models)

	r.Get("/v1beta/models", s.handleV1BetaModels)
	r.Post("/v1beta/models/*", s.handleV1BetaGenerate)
	r.Get("/api/v1beta/models", s.handleV1BetaModels)
	r.Post("/api/v1beta/models/*", s.handleV1BetaGenerate)

	r.Post("/v1/api/chat", s.handleV1OllamaChat)
	r.Post("/api/v1/api/chat", s.handleV1OllamaChat)

	r.Post("/v1/embeddings", s.handleV1Embeddings)
	r.Post("/api/v1/embeddings", s.handleV1Embeddings)

	// --- Protected Management APIs ---
	r.Group(func(mr chi.Router) {
		mr.Use(s.requireDashboardAuth)

		// Dashboard playground streaming chat.
		mr.Post("/api/dashboard/chat/completions", s.handleDashboardChat)

		// Providers, custom nodes, models, aliases, studio, combos.
		mr.Get("/api/providers", s.handleListProviders)
		mr.Post("/api/providers", s.handleCreateProvider)
		mr.Post("/api/providers/prune-dead", s.handlePruneDeadProviders)
		mr.Post("/api/providers/test-batch", s.handleTestBatchProviders)
		mr.Post("/api/providers/apply-proxy", s.handleApplyProxyProviders)
		mr.Get("/api/providers/{id}", s.handleGetProvider)
		mr.Put("/api/providers/{id}", s.handleUpdateProvider)
		mr.Delete("/api/providers/{id}", s.handleDeleteProvider)
		mr.Post("/api/providers/{id}/test", s.handleTestProvider)
		mr.Post("/api/providers/{id}/fetch-models", s.handleFetchProviderModels)
		mr.Post("/api/providers/validate", s.handleValidateProvider)

		// Upstream provider quota tracker (only quota-capable providers).
		mr.Get("/api/quota", s.handleListQuotas)
		mr.Post("/api/quota/{id}/refresh", s.handleRefreshQuota)

		// Provider-specific OAuth, import, and bulk flows.
		mr.Post("/api/oauth/adcode", s.handleAdcodeAuth)
		mr.Post("/api/oauth/gitlab/pat", s.handleGitLabPAT)
		mr.Post("/api/oauth/iflow/cookie", s.handleIFlowCookie)
		mr.Get("/api/oauth/cursor/auto-import", s.handleCursorAutoImport)
		mr.Post("/api/oauth/cursor/import", s.handleCursorImport)
		mr.Get("/api/oauth/zed/auto-import", s.handleZedAutoImport)
		mr.Post("/api/oauth/zed/import", s.handleZedImport)
		mr.Get("/api/oauth/kiro/auto-import", s.handleKiroAutoImport)
		mr.Post("/api/oauth/kiro/import", s.handleKiroImport)
		mr.Post("/api/oauth/kiro/import-cli-proxy", s.handleKiroImportCLIProxy)
		mr.Post("/api/oauth/kiro/api-key", s.handleKiroAPIKey)
		mr.Post("/api/oauth/kiro/social-start", s.handleKiroSocialStart)
		mr.Post("/api/oauth/kiro/social-exchange", s.handleKiroSocialExchange)
		mr.Get("/api/oauth/xiaomi-mimo/auto-import", s.handleXiaomiMimoAutoImport)
		mr.Post("/api/oauth/xiaomi-mimo/api-key", s.handleXiaomiMimoAPIKey)
		mr.Post("/api/oauth/codex/bulk-import", s.handleCodexBulkImport)
		mr.Post("/api/oauth/grok-cli/bulk-import", s.handleGrokCLIBulkImport)
		mr.Get("/api/oauth/{provider}/{action}", s.handleOAuthGetAction)
		mr.Post("/api/oauth/{provider}/{action}", s.handleOAuthPostAction)

		mr.Get("/api/provider-nodes", s.handleListProviderNodes)
		mr.Post("/api/provider-nodes", s.handleCreateProviderNode)
		mr.Put("/api/provider-nodes/{id}", s.handleUpdateProviderNode)
		mr.Delete("/api/provider-nodes/{id}", s.handleDeleteProviderNode)
		mr.Post("/api/provider-nodes/{id}/import-models", s.handleImportProviderNodeModels)

		mr.Get("/api/models", s.handleListModels)
		mr.Put("/api/models/alias", s.handlePutModelAlias)
		mr.Delete("/api/models/alias", s.handleDeleteModelAlias)
		mr.Post("/api/models/disabled", s.handleSetModelDisabled)
		mr.Get("/api/model-editor", s.handleGetModelEditor)
		mr.Post("/api/model-editor", s.handleUpsertStudioModel)
		mr.Delete("/api/model-editor", s.handleDeleteStudioModel)

		mr.Get("/api/combos", s.handleListCombos)
		mr.Post("/api/combos", s.handleCreateCombo)
		mr.Put("/api/combos/{id}", s.handleUpdateCombo)
		mr.Delete("/api/combos/{id}", s.handleDeleteCombo)

		// Virtual API keys, ACLs, share tokens, teams, vouchers.
		mr.Get("/api/keys", s.handleListKeys)
		mr.Post("/api/keys", s.handleCreateKey)
		mr.Put("/api/keys/{id}", s.handleUpdateKey)
		mr.Delete("/api/keys/{id}", s.handleDeleteKey)
		mr.Post("/api/keys/{id}/rotate", s.handleRotateKey)
		mr.Get("/api/keys/{id}/acl", s.handleGetKeyACL)
		mr.Post("/api/keys/{id}/acl", s.handleSetKeyACL)
		mr.Get("/api/keys/{id}/share", s.handleListKeyShares)
		mr.Post("/api/keys/{id}/share", s.handleCreateKeyShare)
		mr.Delete("/api/keys/{id}/share", s.handleDeleteKeyShare)

		mr.Get("/api/teams", s.handleListTeams)
		mr.Post("/api/teams", s.handleCreateTeam)
		mr.Patch("/api/teams/{id}", s.handleUpdateTeam)
		mr.Delete("/api/teams/{id}", s.handleDeleteTeam)

		// Usage, request details, pricing, SSE streams.
		mr.Get("/api/events/stream", s.handleEventsStream)
		mr.Get("/api/usage/stats", s.handleUsageStats)
		mr.Get("/api/usage/stream", s.handleUsageStream)
		mr.Get("/api/usage/request-details", s.handleListRequestDetails)
		mr.Get("/api/usage/request-details/{id}", s.handleGetRequestDetail)
		mr.Get("/api/pricing", s.handleGetPricing)
		mr.Patch("/api/pricing", s.handlePatchPricing)
		mr.Delete("/api/pricing", s.handleDeletePricing)

		// Console logs, wire translator, token savers, guardrails, prompt injection.
		mr.Get("/api/translator/console-logs", s.handleGetConsoleLogs)
		mr.Delete("/api/translator/console-logs", s.handleClearConsoleLogs)
		mr.Get("/api/translator/console-logs/stream", s.handleConsoleLogsStream)
		mr.Post("/api/translator/translate", s.handleTranslateWire)

		mr.Get("/api/token-saver/cache-stats", s.handleGetCacheStats)
		mr.Post("/api/token-saver/cache-stats", s.handlePostCacheStats)

		mr.Get("/api/guardrails", s.handleListGuardrails)
		mr.Post("/api/guardrails", s.handleUpsertGuardrail)
		mr.Delete("/api/guardrails", s.handleDeleteGuardrail)

		mr.Get("/api/prompt-injection", s.handleListPromptInjections)
		mr.Post("/api/prompt-injection", s.handleUpsertPromptInjection)
		mr.Put("/api/prompt-injection", s.handleUpsertPromptInjection)
		mr.Delete("/api/prompt-injection", s.handleDeletePromptInjection)

		mr.Get("/api/model-bypass", s.handleListModelBypass)
		mr.Post("/api/model-bypass", s.handleUpsertModelBypass)
		mr.Put("/api/model-bypass", s.handleUpsertModelBypass)
		mr.Delete("/api/model-bypass", s.handleDeleteModelBypass)

		mr.Get("/api/plugins", s.handleGetPlugins)
		mr.Put("/api/plugins", s.handlePutPlugins)

		// Settings & Proxy Pools.
		mr.Get("/api/settings", s.handleGetSettings)
		mr.Patch("/api/settings", s.handlePatchSettings)

		mr.Get("/api/proxy-pools", s.handleListProxyPools)
		mr.Post("/api/proxy-pools", s.handleCreateProxyPool)
		mr.Post("/api/proxy-pools/batch-import", s.handleBatchImportProxyPools)
		mr.Patch("/api/proxy-pools/bulk", s.handleBulkProxyPools)
		mr.Delete("/api/proxy-pools/bulk", s.handleBulkProxyPools)
		mr.Delete("/api/proxy-pools/prune-dead", s.handlePruneDeadProxies)
		mr.Get("/api/proxy-pools/harvest", s.handleHarvestProxies)
		mr.Post("/api/proxy-pools/harvest", s.handleHarvestProxies)
		mr.Get("/api/proxy-pools/auto-scan", s.handleAutoScanProxies)
		mr.Post("/api/proxy-pools/auto-scan", s.handleAutoScanProxies)
		mr.Post("/api/proxy-pools/cloudflare-deploy", s.handleDeployCloudflareRelay)
		mr.Post("/api/proxy-pools/vercel-deploy", s.handleDeployVercelRelay)
		mr.Post("/api/proxy-pools/deno-deploy", s.handleDeployDenoRelay)
		mr.Post("/api/proxy-pools/netlify-deploy", s.handleDeployNetlifyRelay)
		mr.Put("/api/proxy-pools/{id}", s.handleUpdateProxyPool)
		mr.Delete("/api/proxy-pools/{id}", s.handleDeleteProxyPool)
		mr.Post("/api/proxy-pools/{id}/test", s.handleTestProxyPool)
	})

	// --- Strictly Admin-Only Management Routes (never accessible to API-key sessions) ---
	r.Group(func(ar chi.Router) {
		ar.Use(s.requireAdminAuth)

		ar.Get("/api/vouchers", s.handleListVouchers)
		ar.Post("/api/vouchers", s.handleCreateVoucher)
		ar.Put("/api/vouchers/{id}", s.handleUpdateVoucher)
		ar.Delete("/api/vouchers/{id}", s.handleDeleteVoucher)

		ar.Get("/api/settings/history", s.handleSettingsHistory)
		ar.Post("/api/settings/rollback", s.handleSettingsRollback)
		ar.Get("/api/settings/database", s.handleDatabaseBackup)

		ar.Get("/api/security/bans", s.handleListSecurityBans)
		ar.Post("/api/security/bans", s.handleCreateIPBan)
		ar.Delete("/api/security/bans", s.handleDeleteIPBan)
		ar.Delete("/api/security/jail", s.handleUnjailIP)
		ar.Get("/api/security/events", s.handleListSecurityEvents)
	})

	// --- Embedded SPA Static Asset & Index Fallback ---
	r.NotFound(s.handleSPAFallback)
}

func (s *Server) securityHeadersMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			w.Header().Set("Cache-Control", "no-store, private")
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin != "" {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Credentials", "true")
		} else {
			w.Header().Set("Access-Control-Allow-Origin", "*")
		}
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, X-API-Key, X-Goog-API-Key, Anthropic-Version, X-Session-Id, X-Conversation-Id, X-Nexroute-Token-Saver")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) clientIPAndSecurityMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip := auth.RealClientIP(r)
		if auth.IsProbePath(r.URL.Path) {
			_ = s.db.RecordSecurityEvent(storage.SecurityEvent{
				Type:      "probe.blocked",
				Severity:  "warning",
				IP:        ip,
				Method:    r.Method,
				Path:      r.URL.Path,
				Status:    http.StatusForbidden,
				Detail:    "Blocked scanner/probe path",
				UserAgent: r.UserAgent(),
			})
			writeError(w, http.StatusForbidden, "Access denied", "probe_blocked")
			return
		}

		// Allow unbanning/health checks from loopback, otherwise enforce IP jail & bans.
		if !auth.IsLoopbackIP(ip) && r.URL.Path != "/api/health" {
			if blocked, reason := s.secGate.IsBlocked(ip); blocked {
				writeError(w, http.StatusForbidden, reason, "ip_blocked")
				return
			}
		}

		ctx := context.WithValue(r.Context(), ctxClientIPKey{}, ip)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (s *Server) requireDashboardAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		session := s.sessionMgr.SessionFromRequest(r)
		if session != nil {
			if session.Role == "apikey" && !auth.CanAccessAPI(session.Permissions, r.URL.Path, r.Method) {
				writeError(w, http.StatusForbidden, "API key session lacks permission for this endpoint", "forbidden")
				return
			}
			ctx := context.WithValue(r.Context(), ctxSessionKey{}, session)
			next.ServeHTTP(w, r.WithContext(ctx))
			return
		}

		settings, err := s.db.GetSettings()
		if err != nil {
			// Fail closed if settings store cannot be read.
			writeError(w, http.StatusServiceUnavailable, "Auth store unavailable", "auth_unavailable")
			return
		}
		if !settings.RequireLogin {
			next.ServeHTTP(w, r)
			return
		}
		writeError(w, http.StatusUnauthorized, "Authentication required", "unauthorized")
	})
}

func (s *Server) requireAdminAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		session := s.sessionMgr.SessionFromRequest(r)
		if session != nil {
			if session.Role != "admin" {
				writeError(w, http.StatusForbidden, "Admin session required", "admin_only")
				return
			}
			ctx := context.WithValue(r.Context(), ctxSessionKey{}, session)
			next.ServeHTTP(w, r.WithContext(ctx))
			return
		}

		settings, err := s.db.GetSettings()
		if err != nil {
			writeError(w, http.StatusServiceUnavailable, "Auth store unavailable", "auth_unavailable")
			return
		}
		if !settings.RequireLogin {
			next.ServeHTTP(w, r)
			return
		}
		writeError(w, http.StatusUnauthorized, "Admin authentication required", "unauthorized")
	})
}

func (s *Server) handleSPAFallback(w http.ResponseWriter, r *http.Request) {
	// Never serve HTML for unknown API or /v1 routes.
	if strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/v1/") || strings.HasPrefix(r.URL.Path, "/v1beta/") {
		writeError(w, http.StatusNotFound, "Endpoint not found", "not_found")
		return
	}
	if s.webFS == nil {
		writeError(w, http.StatusNotFound, "Frontend assets not embedded", "no_frontend")
		return
	}

	cleanPath := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if cleanPath != "" {
		if info, err := fs.Stat(s.webFS, cleanPath); err == nil && !info.IsDir() {
			http.FileServer(http.FS(s.webFS)).ServeHTTP(w, r)
			return
		}
	}

	// SPA client-side routing fallback -> serve index.html.
	indexBytes, err := fs.ReadFile(s.webFS, "index.html")
	if err != nil {
		writeError(w, http.StatusNotFound, "index.html not found", "no_index")
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(indexBytes)
}

func sessionFromCtx(r *http.Request) *auth.SessionClaims {
	if v, ok := r.Context().Value(ctxSessionKey{}).(*auth.SessionClaims); ok {
		return v
	}
	return nil
}

func clientIPFromCtx(r *http.Request) string {
	if v, ok := r.Context().Value(ctxClientIPKey{}).(string); ok && v != "" {
		return v
	}
	return auth.RealClientIP(r)
}

func actorFromCtx(r *http.Request) string {
	if sess := sessionFromCtx(r); sess != nil {
		if sess.Role == "apikey" && sess.KeyName != "" {
			return "key:" + sess.KeyName
		}
		return sess.Role
	}
	return "admin"
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, message, code string) {
	if code == "" {
		code = "error"
	}
	writeJSON(w, status, map[string]any{
		"error": map[string]any{
			"message": message,
			"code":    code,
		},
	})
}

func decodeJSON(r *http.Request, dst any) error {
	if r.Body == nil {
		return errors.New("empty request body")
	}
	dec := json.NewDecoder(io.LimitReader(r.Body, 32*1024*1024))
	if err := dec.Decode(dst); err != nil {
		return err
	}
	return nil
}

// stringListFromAny accepts either a JSON []string or a comma-separated string.
func stringListFromAny(v any) []string {
	switch x := v.(type) {
	case []any:
		out := make([]string, 0, len(x))
		for _, item := range x {
			if s, ok := item.(string); ok {
				if t := strings.TrimSpace(s); t != "" {
					out = append(out, t)
				}
			}
		}
		return out
	case []string:
		return x
	case string:
		return splitCSV(x)
	default:
		return nil
	}
}

func splitCSV(csv string) []string {
	s := strings.TrimSpace(csv)
	if s == "" {
		return []string{}
	}
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return out
}

func joinCSVOrStar(list []string) string {
	if len(list) == 0 {
		return "*"
	}
	return strings.Join(list, ",")
}
