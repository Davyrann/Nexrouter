package httpapi_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"nexroute/internal/auth"
	"nexroute/internal/config"
	"nexroute/internal/httpapi"
	"nexroute/internal/router"
	"nexroute/internal/storage"
	"nexroute/internal/telemetry"
	"nexroute/internal/web"
)

type testEnv struct {
	srv        *httpapi.Server
	db         *storage.DB
	cfg        *config.Config
	sessionMgr *auth.SessionManager
	keyMgr     *auth.KeyManager
	secGate    *auth.SecurityGate
	engine     *router.Engine
	usageHub   *telemetry.UsageHub
	logBuf     *telemetry.LogBuffer
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	dir := t.TempDir()
	cfg := &config.Config{
		Version:                 "0.1.0-test",
		Host:                    "127.0.0.1",
		Port:                    "20128",
		DataDir:                 dir,
		DBPath:                  filepath.Join(dir, "test.sqlite"),
		RevokedSessionsPath:     filepath.Join(dir, "revoked.json"),
		InitialPassword:         "nexroute123",
		AllowRemoteDefaultLogin: true,
		JWTSecret:               "0123456789abcdef0123456789abcdef",
		APIKeySecret:            "fedcba9876543210fedcba9876543210",
		MachineID:               "0123456789abcdef",
	}
	db, err := storage.Open(cfg.DBPath)
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	sessionMgr := auth.NewSessionManager(cfg, db)
	keyMgr := auth.NewKeyManager(cfg, db)
	secGate := auth.NewSecurityGate(db)
	logBuf := telemetry.NewLogBuffer(100)
	usageHub := telemetry.NewUsageHub(db)
	engine := router.NewEngine(cfg, db, keyMgr, usageHub, logBuf)
	webFS, err := web.FS()
	if err != nil {
		t.Fatalf("web.FS: %v", err)
	}
	srv := httpapi.NewServer(cfg, db, sessionMgr, keyMgr, secGate, engine, usageHub, logBuf, webFS)
	return &testEnv{
		srv:        srv,
		db:         db,
		cfg:        cfg,
		sessionMgr: sessionMgr,
		keyMgr:     keyMgr,
		secGate:    secGate,
		engine:     engine,
		usageHub:   usageHub,
		logBuf:     logBuf,
	}
}

func (e *testEnv) do(method, path string, body any, cookies []*http.Cookie, headers map[string]string) *httptest.ResponseRecorder {
	var rBody io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rBody = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, path, rBody)
	req.RemoteAddr = "127.0.0.1:54321"
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	e.srv.ServeHTTP(rec, req)
	return rec
}

func (e *testEnv) loginAdmin(t *testing.T, password string) []*http.Cookie {
	t.Helper()
	rec := e.do(http.MethodPost, "/api/auth/login", map[string]any{"password": password}, nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("admin login failed: status=%d body=%s", rec.Code, rec.Body.String())
	}
	cookies := rec.Result().Cookies()
	if len(cookies) == 0 {
		t.Fatalf("expected session cookie on admin login")
	}
	return cookies
}

func TestHealthAuthAndRBAC(t *testing.T) {
	env := newTestEnv(t)

	// 1. Public health check.
	rec := env.do(http.MethodGet, "/api/health", nil, nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/health = %d, want 200", rec.Code)
	}
	if rec.Header().Get("X-Frame-Options") != "DENY" {
		t.Fatalf("missing security header X-Frame-Options")
	}

	// 2. Enable requireLogin -> unauthenticated protected route fails closed with 401.
	if _, err := env.db.PatchSettings(map[string]any{"requireLogin": true}, "test", "enable_login"); err != nil {
		t.Fatalf("enable requireLogin: %v", err)
	}
	rec = env.do(http.MethodGet, "/api/providers", nil, nil, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated GET /api/providers = %d, want 401", rec.Code)
	}

	// 3. Probe blocker returns 403.
	rec = env.do(http.MethodGet, "/.env", nil, nil, nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("GET /.env = %d, want 403", rec.Code)
	}

	// 4. Admin login & status check.
	adminCookies := env.loginAdmin(t, "nexroute123")
	rec = env.do(http.MethodGet, "/api/auth/status", nil, adminCookies, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/auth/status = %d", rec.Code)
	}
	var st map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &st)
	if st["authenticated"] != true || st["role"] != "admin" {
		t.Fatalf("unexpected auth status: %v", st)
	}

	// 5. Create a virtual API key and log in with it -> blocked from admin-only /api/settings/database.
	rec = env.do(http.MethodPost, "/api/keys", map[string]any{
		"name":        "dev-key",
		"permissions": map[string]bool{"viewUsage": true},
	}, adminCookies, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /api/keys = %d body=%s", rec.Code, rec.Body.String())
	}
	var keyResp struct {
		RawKey string `json:"rawKey"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &keyResp)
	if !strings.HasPrefix(keyResp.RawKey, "sk-") {
		t.Fatalf("expected sk- key, got %q (body=%s)", keyResp.RawKey, rec.Body.String())
	}

	rec = env.do(http.MethodPost, "/api/auth/login", map[string]any{"apiKey": keyResp.RawKey}, nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("API key login = %d body=%s", rec.Code, rec.Body.String())
	}
	keyCookies := rec.Result().Cookies()

	// API key session can access /api/usage/stats but NOT /api/settings/database or /api/providers.
	if r := env.do(http.MethodGet, "/api/usage/stats", nil, keyCookies, nil); r.Code != http.StatusOK {
		t.Fatalf("API key GET /api/usage/stats = %d, want 200", r.Code)
	}
	if r := env.do(http.MethodGet, "/api/settings/database", nil, keyCookies, nil); r.Code != http.StatusForbidden {
		t.Fatalf("API key GET /api/settings/database = %d, want 403", r.Code)
	}
	if r := env.do(http.MethodGet, "/api/providers", nil, keyCookies, nil); r.Code != http.StatusForbidden {
		t.Fatalf("API key GET /api/providers = %d, want 403", r.Code)
	}

	// 6. Admin reset password + logout revocation.
	rec = env.do(http.MethodPost, "/api/auth/reset-password", map[string]any{
		"currentPassword": "nexroute123",
		"newPassword":     "supersecure99",
	}, adminCookies, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("reset-password = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = env.do(http.MethodPost, "/api/auth/logout", nil, adminCookies, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("logout = %d", rec.Code)
	}
	// Old cookie is now revoked.
	if r := env.do(http.MethodGet, "/api/providers", nil, adminCookies, nil); r.Code != http.StatusUnauthorized {
		t.Fatalf("revoked cookie should return 401, got %d", r.Code)
	}
	// New password logs in cleanly.
	env.loginAdmin(t, "supersecure99")
}

func TestManagementCRUDSettingsAndBackup(t *testing.T) {
	env := newTestEnv(t)
	cookies := env.loginAdmin(t, "nexroute123")

	// Providers CRUD + secret redaction.
	rec := env.do(http.MethodPost, "/api/providers", map[string]any{
		"provider": "openai",
		"name":     "primary-openai",
		"apiKey":   "sk-super-secret-upstream-key-123456",
		"priority": 1,
	}, cookies, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /api/providers = %d body=%s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "sk-super-secret-upstream-key-123456") {
		t.Fatalf("raw upstream API key leaked in response!")
	}

	// Combos CRUD.
	rec = env.do(http.MethodPost, "/api/combos", map[string]any{
		"name":     "fast-combo",
		"strategy": "fallback",
		"models":   []string{"openai/gpt-4o-mini"},
	}, cookies, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /api/combos = %d body=%s", rec.Code, rec.Body.String())
	}

	// Teams CRUD.
	rec = env.do(http.MethodPost, "/api/teams", map[string]any{
		"name":           "platform-team",
		"dailyBudgetUsd": 25.0,
		"rpmLimit":       60,
	}, cookies, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /api/teams = %d body=%s", rec.Code, rec.Body.String())
	}

	// Guardrails & Prompt Injection CRUD.
	rec = env.do(http.MethodPost, "/api/guardrails", map[string]any{
		"name":     "mask-ssn",
		"action":   "mask",
		"detector": "pii_ssn",
		"enabled":  true,
	}, cookies, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/guardrails = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = env.do(http.MethodPost, "/api/prompt-injection", map[string]any{
		"name":    "concise",
		"role":    "system",
		"content": "Be concise.",
		"enabled": true,
	}, cookies, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/prompt-injection = %d body=%s", rec.Code, rec.Body.String())
	}

	// Wire Translator Studio endpoint.
	rec = env.do(http.MethodPost, "/api/translator/translate", map[string]any{
		"sourceFormat": "openai",
		"targetFormat": "claude",
		"payload": map[string]any{
			"model": "claude-sonnet-4-5",
			"messages": []map[string]any{
				{"role": "system", "content": "Be helpful."},
				{"role": "user", "content": "Hello"},
			},
		},
	}, cookies, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/translator/translate = %d body=%s", rec.Code, rec.Body.String())
	}

	// Settings patch -> history -> rollback + SQLite backup download.
	rec = env.do(http.MethodPatch, "/api/settings", map[string]any{
		"rtkEnabled":    false,
		"bansosEnabled": true,
	}, cookies, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("PATCH /api/settings = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = env.do(http.MethodGet, "/api/settings/history", nil, cookies, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/settings/history = %d", rec.Code)
	}
	var histResp struct {
		History []struct {
			ID string `json:"id"`
		} `json:"history"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &histResp)
	if len(histResp.History) == 0 {
		t.Fatalf("expected settings history snapshot")
	}
	rec = env.do(http.MethodPost, "/api/settings/rollback", map[string]any{"id": histResp.History[0].ID}, cookies, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/settings/rollback = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = env.do(http.MethodGet, "/api/settings/database", nil, cookies, nil)
	if rec.Code != http.StatusOK || !bytes.HasPrefix(rec.Body.Bytes(), []byte("SQLite format 3")) {
		t.Fatalf("GET /api/settings/database failed: status=%d len=%d", rec.Code, rec.Body.Len())
	}

	// Proxy Pools CRUD (must return both "proxies" and "pools" keys).
	rec = env.do(http.MethodPost, "/api/proxy-pools", map[string]any{
		"name": "eu-proxy",
		"url":  "http://127.0.0.1:8888",
	}, cookies, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /api/proxy-pools = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = env.do(http.MethodGet, "/api/proxy-pools", nil, cookies, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/proxy-pools = %d", rec.Code)
	}
	var pxResp struct {
		Proxies []map[string]any `json:"proxies"`
		Pools   []map[string]any `json:"pools"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &pxResp)
	if len(pxResp.Proxies) != 1 || len(pxResp.Pools) != 1 {
		t.Fatalf("expected 1 proxy in both proxies & pools, got proxies=%d pools=%d", len(pxResp.Proxies), len(pxResp.Pools))
	}
}

func TestVouchersPublicClaimAndKeyShare(t *testing.T) {
	env := newTestEnv(t)
	cookies := env.loginAdmin(t, "nexroute123")

	// Enable Bansos & create a voucher.
	env.do(http.MethodPatch, "/api/settings", map[string]any{"bansosEnabled": true}, cookies, nil)
	rec := env.do(http.MethodPost, "/api/vouchers", map[string]any{
		"code":       "FREE2026",
		"name":       "Community Credits",
		"tokenLimit": 50000,
		"maxClaims":  5,
	}, cookies, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /api/vouchers = %d body=%s", rec.Code, rec.Body.String())
	}

	// Fetch public PoW challenge & solve "(a * b) + c".
	rec = env.do(http.MethodGet, "/api/vouchers/claim", nil, nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/vouchers/claim = %d", rec.Code)
	}
	var ch struct {
		ChallengeID string `json:"challengeId"`
		Question    string `json:"question"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &ch)
	var a, b, c int
	if _, err := fmt.Sscanf(ch.Question, "(%d * %d) + %d", &a, &b, &c); err != nil {
		t.Fatalf("unexpected challenge question %q: %v", ch.Question, err)
	}
	ans := strconv.Itoa(a*b + c)

	rec = env.do(http.MethodPost, "/api/vouchers/claim", map[string]any{
		"code":              "FREE2026",
		"challengeId":       ch.ChallengeID,
		"challengeAnswer":   ans,
		"deviceFingerprint": "dev-fp-1",
	}, nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/vouchers/claim = %d body=%s", rec.Code, rec.Body.String())
	}
	var claimResp struct {
		APIKey string `json:"apiKey"`
		Key    struct {
			ID string `json:"id"`
		} `json:"key"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &claimResp)
	if !strings.HasPrefix(claimResp.APIKey, "sk-") || claimResp.Key.ID == "" {
		t.Fatalf("invalid voucher claim response: %s", rec.Body.String())
	}

	// Create a share token for that key and fetch public /api/share/{token}.
	rec = env.do(http.MethodPost, "/api/keys/"+claimResp.Key.ID+"/share", map[string]any{"label": "Public Demo"}, cookies, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /api/keys/{id}/share = %d body=%s", rec.Code, rec.Body.String())
	}
	var shareResp struct {
		ShareToken struct {
			Token string `json:"token"`
		} `json:"shareToken"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &shareResp)

	rec = env.do(http.MethodGet, "/api/share/"+shareResp.ShareToken.Token, nil, nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/share/{token} = %d body=%s", rec.Code, rec.Body.String())
	}
}

func TestV1GatewayAndSPAFallback(t *testing.T) {
	env := newTestEnv(t)
	cookies := env.loginAdmin(t, "nexroute123")

	// Mock OpenAI upstream.
	mockUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id":      "chatcmpl-test",
			"object":  "chat.completion",
			"model":   "gpt-4o-mini",
			"choices": []map[string]any{{"index": 0, "message": map[string]any{"role": "assistant", "content": "pong"}, "finish_reason": "stop"}},
			"usage":   map[string]any{"prompt_tokens": 10, "completion_tokens": 5, "total_tokens": 15},
		})
	}))
	defer mockUpstream.Close()

	// Register provider pointing to mock upstream.
	rec := env.do(http.MethodPost, "/api/providers", map[string]any{
		"provider": "openai",
		"name":     "mock-openai",
		"apiKey":   "sk-mock",
		"baseUrl":  mockUpstream.URL,
	}, cookies, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create mock provider = %d body=%s", rec.Code, rec.Body.String())
	}

	// GET /v1/models lists catalog models.
	rec = env.do(http.MethodGet, "/v1/models", nil, nil, nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"object":"list"`) {
		t.Fatalf("GET /v1/models = %d body=%s", rec.Code, rec.Body.String())
	}

	// POST /v1/chat/completions succeeds through full router & records usage.
	rec = env.do(http.MethodPost, "/v1/chat/completions", map[string]any{
		"model":    "openai/gpt-4o-mini",
		"messages": []map[string]any{{"role": "user", "content": "ping"}},
	}, nil, nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "pong") {
		t.Fatalf("POST /v1/chat/completions = %d body=%s", rec.Code, rec.Body.String())
	}

	// POST /v1/messages (Anthropic wire -> OpenAI upstream -> Anthropic response).
	rec = env.do(http.MethodPost, "/v1/messages", map[string]any{
		"model":      "openai/gpt-4o-mini",
		"max_tokens": 64,
		"messages":   []map[string]any{{"role": "user", "content": "ping via claude"}},
	}, nil, nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "pong") {
		t.Fatalf("POST /v1/messages = %d body=%s", rec.Code, rec.Body.String())
	}

	// SPA fallback serves index.html on client-side routes like /overview and /claim.
	for _, spaRoute := range []string{"/", "/overview", "/providers", "/claim"} {
		rec = env.do(http.MethodGet, spaRoute, nil, nil, nil)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "<html") {
			t.Fatalf("SPA route %s = %d, expected HTML index", spaRoute, rec.Code)
		}
	}
	// Unknown /api route still returns JSON 404 (not HTML).
	rec = env.do(http.MethodGet, "/api/does-not-exist", nil, cookies, nil)
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("unknown API route should return JSON 404, got %d %s", rec.Code, rec.Header().Get("Content-Type"))
	}
}
