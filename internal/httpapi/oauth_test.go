package httpapi

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"nexroute/internal/auth"
	"nexroute/internal/config"
	"nexroute/internal/router"
	"nexroute/internal/storage"
	"nexroute/internal/telemetry"
)

func newOAuthTestServer(t *testing.T) *Server {
	t.Helper()
	tmp := t.TempDir()
	dbPath := filepath.Join(tmp, "test.sqlite")
	db, err := storage.Open(dbPath)
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	cfg := &config.Config{
		Version:      "0.1.0",
		DataDir:      tmp,
		DBPath:       dbPath,
		JWTSecret:    "test-secret-0123456789abcdef",
		APIKeySecret: "test-api-secret-0123456789",
	}
	sessMgr := auth.NewSessionManager(cfg, db)
	keyMgr := auth.NewKeyManager(cfg, db)
	secGate := auth.NewSecurityGate(db)
	usageHub := telemetry.NewUsageHub(db)
	logBuf := telemetry.NewLogBuffer(100)
	engine := router.NewEngine(cfg, db, keyMgr, usageHub, logBuf)

	return NewServer(cfg, db, sessMgr, keyMgr, secGate, engine, usageHub, logBuf, nil)
}

func TestOAuthAuthorizeAndImports(t *testing.T) {
	srv := newOAuthTestServer(t)

	// 1. Authorize data for claude
	req := httptest.NewRequest(http.MethodGet, "/api/oauth/claude/authorize?redirect_uri=http://localhost:8080/callback", nil)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/oauth/claude/authorize status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var authResp map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &authResp); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(authResp["authUrl"].(string), "claude.ai/oauth/authorize") {
		t.Fatalf("unexpected claude authUrl: %v", authResp["authUrl"])
	}

	// 2. CLIProxyAPI external_idp Kiro import
	cliproxyBody := `{"auth_method":"external_idp","access_token":"kiro_at","refresh_token":"kiro_rt","client_id":"cid","token_endpoint":"https://login.microsoftonline.com/common/oauth2/v2.0/token","profile_arn":"arn:aws:codewhisperer:us-east-1:123:profile/abc","email":"dev@example.com"}`
	req2 := httptest.NewRequest(http.MethodPost, "/api/oauth/kiro/import-cli-proxy", strings.NewReader(cliproxyBody))
	rec2 := httptest.NewRecorder()
	srv.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("POST /api/oauth/kiro/import-cli-proxy status = %d, body = %s", rec2.Code, rec2.Body.String())
	}

	// 3. Codex bulk import with embedded JWT email extraction
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none"}`))
	claims := base64.RawURLEncoding.EncodeToString([]byte(`{"email":"codex-user@example.com","https://api.openai.com/auth":{"chatgpt_account_id":"acct_42","chatgpt_plan_type":"plus"}}`))
	jwtTok := header + "." + claims + ".sig"
	bulkBody, _ := json.Marshal([]map[string]any{
		{"accessToken": jwtTok, "refreshToken": "rt_bulk_1"},
	})
	req3 := httptest.NewRequest(http.MethodPost, "/api/oauth/codex/bulk-import", bytes.NewReader(bulkBody))
	rec3 := httptest.NewRecorder()
	srv.ServeHTTP(rec3, req3)
	if rec3.Code != http.StatusOK {
		t.Fatalf("POST /api/oauth/codex/bulk-import status = %d, body = %s", rec3.Code, rec3.Body.String())
	}
	var bulkRes map[string]any
	_ = json.Unmarshal(rec3.Body.Bytes(), &bulkRes)
	if bulkRes["success"] != float64(1) {
		t.Fatalf("expected 1 bulk import success, got %v", bulkRes)
	}

	// 4. Validate Azure SSRF domain guard rejects non-azure domains cleanly
	valBody := `{"provider":"azure","apiKey":"test-key","providerSpecificData":{"azureEndpoint":"https://169.254.169.254"}}`
	req4 := httptest.NewRequest(http.MethodPost, "/api/providers/validate", strings.NewReader(valBody))
	rec4 := httptest.NewRecorder()
	srv.ServeHTTP(rec4, req4)
	if rec4.Code != http.StatusBadRequest {
		t.Fatalf("expected invalid azure host 400, got %d (%s)", rec4.Code, rec4.Body.String())
	}
}

func TestAdcodeAuthValidation(t *testing.T) {
	srv := newOAuthTestServer(t)

	for _, tc := range []struct {
		name string
		body string
	}{
		{"invalid-json", "{bad"},
		{"login-missing-fields", `{"action":"login","email":"a@b.com"}`},
		{"import-missing-token", `{"action":"import"}`},
		{"unknown-action", `{"action":"bogus"}`},
	} {
		req := httptest.NewRequest(http.MethodPost, "/api/oauth/adcode", strings.NewReader(tc.body))
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%s: expected 400, got %d (%s)", tc.name, rec.Code, rec.Body.String())
		}
	}
}
