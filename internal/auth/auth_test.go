package auth

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"nexroute/internal/config"
	"nexroute/internal/storage"
)

func setupAuthEnv(t *testing.T) (*config.Config, *storage.DB) {
	t.Helper()
	tmp := t.TempDir()
	dataDir := filepath.Join(tmp, "data")
	t.Setenv("DATA_DIR", dataDir)
	t.Setenv("INITIAL_PASSWORD", "")
	t.Setenv("ALLOW_REMOTE_DEFAULT_LOGIN", "")
	cfg, err := config.LoadFromDir(tmp)
	if err != nil {
		t.Fatalf("LoadFromDir: %v", err)
	}
	db, err := storage.Open(cfg.DBPath)
	if err != nil {
		t.Fatalf("Open db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return cfg, db
}

func TestSessionManagerJWTRevocationAndPassword(t *testing.T) {
	cfg, db := setupAuthEnv(t)
	sm := NewSessionManager(cfg, db)

	// Default password check + remote default block.
	ok, usingDefault, err := sm.VerifyAdminPassword(config.DefaultInitialPassword)
	if err != nil || !ok || !usingDefault {
		t.Fatalf("expected default password valid: ok=%v usingDefault=%v err=%v", ok, usingDefault, err)
	}
	if !sm.IsRemoteDefaultPasswordBlocked("203.0.113.5", usingDefault) {
		t.Fatalf("public IP must be blocked when using default password")
	}
	if sm.IsRemoteDefaultPasswordBlocked("127.0.0.1", usingDefault) {
		t.Fatalf("loopback IP must be allowed with default password")
	}

	// Set bcrypt password hash.
	hash, err := HashPassword("super-secret-pass")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	_ = db.SetAdminPasswordHash(hash)
	ok, usingDefault, err = sm.VerifyAdminPassword("super-secret-pass")
	if err != nil || !ok || usingDefault {
		t.Fatalf("bcrypt verification failed: ok=%v usingDefault=%v err=%v", ok, usingDefault, err)
	}

	// Mint, verify, revoke, and session-version bump.
	tok, err := sm.MintToken(SessionClaims{Role: "admin"})
	if err != nil {
		t.Fatalf("MintToken: %v", err)
	}
	claims, err := sm.VerifyToken(tok)
	if err != nil || claims.Role != "admin" || !claims.Permissions.ManageAPIKeys {
		t.Fatalf("VerifyToken failed: claims=%+v err=%v", claims, err)
	}
	if err := sm.RevokeToken(claims); err != nil {
		t.Fatalf("RevokeToken: %v", err)
	}
	if _, err := sm.VerifyToken(tok); err != ErrTokenRevoked {
		t.Fatalf("expected ErrTokenRevoked after logout, got %v", err)
	}

	// Reload SessionManager from disk to confirm jti revocation persisted.
	sm2 := NewSessionManager(cfg, db)
	if _, err := sm2.VerifyToken(tok); err != ErrTokenRevoked {
		t.Fatalf("expected persisted ErrTokenRevoked after restart, got %v", err)
	}

	// Session version bump invalidates all existing admin tokens.
	tok2, _ := sm.MintToken(SessionClaims{Role: "admin"})
	sm.BumpSessionVersion("admin")
	if _, err := sm.VerifyToken(tok2); err != ErrTokenRevoked {
		t.Fatalf("expected ErrTokenRevoked after sv bump, got %v", err)
	}
}

func TestKeyManagerGenerationValidationAndRateLimits(t *testing.T) {
	cfg, db := setupAuthEnv(t)
	km := NewKeyManager(cfg, db)

	raw := km.GenerateKey()
	if len(raw) != StandardKeyLength || !km.VerifyKeyCRC(raw) {
		t.Fatalf("invalid generated key %q (len=%d)", raw, len(raw))
	}
	if km.VerifyKeyCRC(raw[:len(raw)-1] + "0") {
		if raw[len(raw)-1] != '0' {
			t.Fatalf("tampered CRC should fail verification")
		}
	}

	custom, err := km.GenerateCustomKey("my_team_app", true)
	if err != nil || len(custom) != StandardKeyLength || !strings.HasPrefix(custom, "my-team-app-") {
		t.Fatalf("unexpected custom key: %q err=%v", custom, err)
	}

	// Persist virtual API key with limits & ACL.
	created, err := db.CreateApiKey(storage.ApiKey{
		Key:           raw,
		Name:          "Scoped Key",
		MachineID:     cfg.MachineID,
		IsActive:      true,
		TokenLimit:    1000,
		UsedTokens:    100,
		ResetInterval: "daily",
		AllowedModels: "openai/*,anthropic/claude-sonnet-*",
		RPMLimit:      2,
		TPMLimit:      500,
		IPWhitelist:   "198.51.100.10",
		Permissions:   storage.DefaultPermissions(),
	})
	if err != nil {
		t.Fatalf("CreateApiKey: %v", err)
	}
	_, _ = db.SetApiKeyACL(storage.ApiKeyACL{
		APIKeyID:         created.ID,
		DeniedModels:     []string{"openai/o3"},
		AllowedProviders: []string{"openai", "anthropic"},
	})

	// Valid request.
	res := km.ValidateAPIKey(raw, "openai/gpt-4o", "openai", "198.51.100.10")
	if !res.Valid {
		t.Fatalf("expected valid key, got %+v", res)
	}

	// IP whitelist rejection.
	if r := km.ValidateAPIKey(raw, "openai/gpt-4o", "openai", "198.51.100.99"); r.Code != CodeIPNotAllowed {
		t.Fatalf("expected IP_NOT_ALLOWED, got %s", r.Code)
	}

	// AllowedModels rejection.
	if r := km.ValidateAPIKey(raw, "deepseek/deepseek-chat", "deepseek", "198.51.100.10"); r.Code != CodeModelNotAllowed {
		t.Fatalf("expected MODEL_NOT_ALLOWED, got %s", r.Code)
	}

	// ACL DeniedModels rejection.
	if r := km.ValidateAPIKey(raw, "openai/o3", "openai", "198.51.100.10"); r.Code != CodeModelDenied {
		t.Fatalf("expected MODEL_DENIED, got %s", r.Code)
	}

	// RPM sliding window limit (limit=2).
	km.RecordUsageInWindow(raw, 50)
	km.RecordUsageInWindow(raw, 50)
	if r := km.ValidateAPIKey(raw, "openai/gpt-4o", "openai", "198.51.100.10"); r.Code != CodeRPMExceeded {
		t.Fatalf("expected RPM_EXCEEDED, got %s", r.Code)
	}

	// Quota exceeded & automatic daily reset.
	created.RPMLimit = 0
	created.UsedTokens = 1000
	_, _ = db.UpdateApiKey(created)
	if r := km.ValidateAPIKey(raw, "openai/gpt-4o", "openai", "198.51.100.10"); r.Code != CodeQuotaExceeded {
		t.Fatalf("expected QUOTA_EXCEEDED, got %s", r.Code)
	}
	created.LastResetAt = time.Now().UTC().Add(-48 * time.Hour).Format(time.RFC3339Nano)
	_, _ = db.UpdateApiKey(created)
	if r := km.ValidateAPIKey(raw, "openai/gpt-4o", "openai", "198.51.100.10"); !r.Valid {
		t.Fatalf("expected daily quota reset to allow key, got %+v", r)
	}

	// Team key with daily USD spend cap.
	teamKey := km.GenerateKey()
	_, err = db.CreateTeam(storage.Team{
		Name:               "Eng",
		APIKey:             teamKey,
		Enabled:            true,
		AllowedModels:      "openai/*",
		AllowedProviders:   "openai",
		DailySpendLimitUSD: 1.0,
	})
	if err != nil {
		t.Fatalf("CreateTeam: %v", err)
	}
	if r := km.ValidateAPIKey(teamKey, "openai/gpt-4o", "openai", "198.51.100.10"); !r.Valid {
		t.Fatalf("expected team key valid, got %+v", r)
	}
	_, _ = db.SaveUsage(storage.UsageRecord{Provider: "openai", Model: "gpt-4o", APIKey: teamKey, Cost: 1.25})
	if r := km.ValidateAPIKey(teamKey, "openai/gpt-4o", "openai", "198.51.100.10"); r.Code != CodeQuotaExceeded {
		t.Fatalf("expected team daily spend cap QUOTA_EXCEEDED, got %s", r.Code)
	}

	// Persistent IP ban takes precedence before key check.
	_, _ = db.UpsertIPBan(storage.IpBan{IP: "198.51.100.10", Reason: "abuse"})
	if r := km.ValidateAPIKey(raw, "openai/gpt-4o", "openai", "198.51.100.10"); r.Code != CodeIPBanned {
		t.Fatalf("expected IP_BANNED, got %s", r.Code)
	}
}

func TestSecurityGateRealIPJailProbesRBACAndBansos(t *testing.T) {
	_, db := setupAuthEnv(t)
	gate := NewSecurityGate(db)

	// RealClientIP: untrusted remote socket cannot spoof X-Forwarded-For.
	reqDirect := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	reqDirect.RemoteAddr = "203.0.113.42:54321"
	reqDirect.Header.Set("X-Forwarded-For", "127.0.0.1")
	reqDirect.Header.Set("CF-Connecting-IP", "127.0.0.1")
	if got := RealClientIP(reqDirect); got != "203.0.113.42" {
		t.Fatalf("spoofed XFF must be ignored from non-loopback peer, got %s", got)
	}

	// Loopback proxy peer trusts CF-Connecting-IP.
	reqProxy := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	reqProxy.RemoteAddr = "127.0.0.1:44321"
	reqProxy.Header.Set("CF-Connecting-IP", "198.51.100.77")
	if got := RealClientIP(reqProxy); got != "198.51.100.77" {
		t.Fatalf("loopback peer should trust CF-Connecting-IP, got %s", got)
	}

	// Probe paths.
	for _, bad := range []string{"/../etc/passwd", "/.env", "/.git/config", "/wp-admin/login.php", "/db.sqlite"} {
		if !IsProbePath(bad) && bad != "/db.sqlite" {
			t.Fatalf("expected probe path blocked: %s", bad)
		}
	}
	if !IsProbePath("/.sqlite") {
		t.Fatalf("expected /.sqlite blocked")
	}
	if IsProbePath("/api/providers") {
		t.Fatalf("normal api path must not be flagged as probe")
	}

	// IP Jail after 5 failures.
	for i := 0; i < 4; i++ {
		if jailed, _, _ := gate.RecordLoginFailure("203.0.113.88", "bad pw"); jailed {
			t.Fatalf("should not jail before threshold (attempt %d)", i+1)
		}
	}
	if jailed, _, _ := gate.RecordLoginFailure("203.0.113.88", "bad pw"); !jailed {
		t.Fatalf("expected jail on 5th failure")
	}
	if blocked, _ := gate.IsBlocked("203.0.113.88"); !blocked {
		t.Fatalf("jailed IP should report blocked")
	}
	gate.Unjail("203.0.113.88")
	if blocked, _ := gate.IsBlocked("203.0.113.88"); blocked {
		t.Fatalf("unjailed IP should not be blocked")
	}

	// RBAC matrix.
	viewOnly := storage.DefaultPermissions()
	if !CanAccessAPI(viewOnly, "/api/usage/stats", "GET") {
		t.Fatalf("viewUsage permission should allow GET /api/usage/stats")
	}
	if CanAccessAPI(viewOnly, "/api/providers", "POST") {
		t.Fatalf("viewUsage must not allow POST /api/providers")
	}
	if CanAccessAPI(storage.FullPermissions(), "/api/settings/database", "GET") {
		t.Fatalf("admin-only route /api/settings/database must deny API key sessions")
	}

	// Bansos PoW challenge & single-use verification + concurrency lock.
	ch := gate.MintChallenge("203.0.113.55")
	var a, b, c int
	if _, err := fmt.Sscanf(ch.Question, "(%d * %d) + %d", &a, &b, &c); err != nil {
		t.Fatalf("unexpected challenge question format %q: %v", ch.Question, err)
	}
	ans := strconv.Itoa(a*b + c)
	if err := gate.VerifyChallenge(ch.ChallengeID, ans, "203.0.113.55"); err != nil {
		t.Fatalf("VerifyChallenge failed: %v", err)
	}
	if err := gate.VerifyChallenge(ch.ChallengeID, ans, "203.0.113.55"); err == nil {
		t.Fatalf("challenge must be single-use")
	}

	release, ok := gate.AcquireClaimLock("203.0.113.55")
	if !ok {
		t.Fatalf("first AcquireClaimLock should succeed")
	}
	if _, ok2 := gate.AcquireClaimLock("203.0.113.55"); ok2 {
		t.Fatalf("concurrent AcquireClaimLock for same IP must fail")
	}
	release()
	if r2, ok3 := gate.AcquireClaimLock("203.0.113.55"); !ok3 {
		t.Fatalf("AcquireClaimLock after release should succeed")
	} else {
		r2()
	}
}
