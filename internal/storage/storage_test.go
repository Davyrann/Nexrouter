package storage

import (
	"bytes"
	"path/filepath"
	"testing"
	"time"
)

func openTestDB(t *testing.T) *DB {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "db", "data.sqlite")
	db, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestSchemaAndSettingsHistoryRollback(t *testing.T) {
	db := openTestDB(t)

	// Verify all 21 tables exist.
	expectedTables := []string{
		"_meta", "settings", "providerConnections", "providerNodes", "proxyPools",
		"apiKeys", "teams", "combos", "kv", "usageHistory", "usageDaily",
		"requestDetails", "vouchers", "voucherClaims", "securityEvents",
		"accessEvents", "settingsHistory", "notifications", "ipBans",
		"apiKeyAcls", "shareTokens",
	}
	for _, tbl := range expectedTables {
		var name string
		if err := db.SQL().QueryRow(`SELECT name FROM sqlite_master WHERE type='table' AND name=?`, tbl).Scan(&name); err != nil {
			t.Fatalf("expected table %s to exist: %v", tbl, err)
		}
	}

	// Default settings.
	st, err := db.GetSettings()
	if err != nil {
		t.Fatalf("GetSettings: %v", err)
	}
	if st.AccountStrategy != "fill-first" || st.StickyRoundRobinLimit != 3 || st.MaxMessagesLimit != 40 {
		t.Fatalf("unexpected defaults: %+v", st)
	}

	// Set admin password hash and verify it is never overwritten by PatchSettings or leaked in history.
	if err := db.SetAdminPasswordHash("$2a$10$secret-hash"); err != nil {
		t.Fatalf("SetAdminPasswordHash: %v", err)
	}

	updated, err := db.PatchSettings(map[string]any{
		"requireApiKey":        true,
		"semanticCacheEnabled": true,
		"password":             "attacker-override-attempt",
	}, "admin", "enable-cache")
	if err != nil {
		t.Fatalf("PatchSettings: %v", err)
	}
	if !updated.RequireAPIKey || !updated.SemanticCacheEnabled {
		t.Fatalf("expected patched flags true: %+v", updated)
	}
	if updated.PasswordHash != "$2a$10$secret-hash" {
		t.Fatalf("PatchSettings must preserve password hash, got %q", updated.PasswordHash)
	}

	history, err := db.ListSettingsHistory(10)
	if err != nil || len(history) != 1 {
		t.Fatalf("expected 1 settingsHistory snapshot, got %d (err=%v)", len(history), err)
	}
	if history[0].Snapshot.PasswordHash != "" {
		t.Fatalf("settingsHistory snapshot must redact PasswordHash")
	}

	rolled, err := db.RollbackSettings(history[0].ID, "admin")
	if err != nil {
		t.Fatalf("RollbackSettings: %v", err)
	}
	if rolled.RequireAPIKey || rolled.SemanticCacheEnabled {
		t.Fatalf("expected rollback to restore false flags: %+v", rolled)
	}
	if rolled.PasswordHash != "$2a$10$secret-hash" {
		t.Fatalf("rollback must preserve current password hash")
	}
}

func TestProvidersRedactionAndPruneDead(t *testing.T) {
	db := openTestDB(t)

	good, err := db.CreateProviderConnection(ProviderConnection{
		Provider: "openai",
		AuthType: "apikey",
		Name:     "Primary OpenAI",
		APIKey:   "sk-proj-1234567890abcdef",
		Priority: 1,
		IsActive: true,
		TestStatus: "active",
	})
	if err != nil {
		t.Fatalf("CreateProviderConnection: %v", err)
	}

	view := good.Redacted()
	if !view.HasAPIKey || view.APIKeyMasked == good.APIKey || view.APIKeyMasked == "" {
		t.Fatalf("unexpected redacted view: %+v", view)
	}

	dead, err := db.CreateProviderConnection(ProviderConnection{
		Provider:   "openai",
		AuthType:   "apikey",
		Name:       "Dead Key",
		APIKey:     "sk-dead-1234567890",
		Priority:   2,
		IsActive:   true,
		TestStatus: "error",
		ErrorCode:  401,
	})
	if err != nil {
		t.Fatalf("create dead conn: %v", err)
	}

	// Test model lock and clear.
	if err := db.MarkConnectionModelLock(good.ID, "gpt-4o", time.Now().Add(time.Minute), 429, "rate limited", 1, false); err != nil {
		t.Fatalf("MarkConnectionModelLock: %v", err)
	}
	fetched, _ := db.GetProviderConnection(good.ID)
	if fetched.ModelLocks["gpt-4o"] == "" || fetched.TestStatus != "active" {
		t.Fatalf("model-scoped lock should keep active status: %+v", fetched)
	}
	if err := db.ClearConnectionError(good.ID, "gpt-4o"); err != nil {
		t.Fatalf("ClearConnectionError: %v", err)
	}

	pruned, err := db.PruneDeadConnections()
	if err != nil || len(pruned) != 1 || pruned[0] != dead.ID {
		t.Fatalf("expected dead connection pruned, got %v (err=%v)", pruned, err)
	}

	// Custom provider node CRUD.
	node, err := db.CreateProviderNode(ProviderNode{
		Type:    "openai-compatible",
		Name:    "Local vLLM",
		Prefix:  "vllm",
		BaseURL: "http://127.0.0.1:8000/v1/",
		Models:  []string{"qwen3-32b"},
	})
	if err != nil {
		t.Fatalf("CreateProviderNode: %v", err)
	}
	if node.BaseURL != "http://127.0.0.1:8000/v1" {
		t.Fatalf("expected trimmed trailing slash, got %s", node.BaseURL)
	}
}

func TestCombosKeysTeamsVouchersUsageAndBackup(t *testing.T) {
	db := openTestDB(t)

	// Combo CRUD.
	combo, err := db.CreateCombo(Combo{
		Name:                 "coding-fast",
		Strategy:             "fallback",
		Models:               []string{"anthropic/claude-sonnet-4-6", "openai/gpt-4.1"},
		StickyLimit:          2,
		CapabilityAutoSwitch: true,
	})
	if err != nil || combo.ID == "" {
		t.Fatalf("CreateCombo: %v", err)
	}
	gotCombo, err := db.GetComboByName("coding-fast")
	if err != nil || len(gotCombo.Models) != 2 || !gotCombo.CapabilityAutoSwitch {
		t.Fatalf("GetComboByName mismatch: %+v err=%v", gotCombo, err)
	}

	// API key + ACL + Share token.
	key, err := db.CreateApiKey(ApiKey{
		Key:           "sk-0123456789abcdef-abc123-deadbeef",
		Name:          "Dev Key",
		MachineID:     "0123456789abcdef",
		IsActive:      true,
		TokenLimit:    10000,
		AllowedModels: "openai/*,anthropic/*",
		Permissions:   DefaultPermissions(),
	})
	if err != nil {
		t.Fatalf("CreateApiKey: %v", err)
	}
	if _, err := db.SetApiKeyACL(ApiKeyACL{
		APIKeyID:         key.ID,
		DeniedModels:     []string{"openai/o3"},
		AllowedProviders: []string{"openai", "anthropic"},
	}); err != nil {
		t.Fatalf("SetApiKeyACL: %v", err)
	}
	st, err := db.CreateShareToken(ShareToken{APIKeyID: key.ID, Label: "Team Monitor"})
	if err != nil || st.Token == "" {
		t.Fatalf("CreateShareToken: %v", err)
	}
	if err := db.TouchShareToken(st.Token); err != nil {
		t.Fatalf("TouchShareToken: %v", err)
	}

	// Usage + daily rollup + request detail.
	_, err = db.SaveUsage(UsageRecord{
		Provider:         "openai",
		Model:            "gpt-4o",
		APIKey:           key.Key,
		Endpoint:         "/v1/chat/completions",
		PromptTokens:     1000,
		CompletionTokens: 500,
		CachedTokens:     200,
		Cost:             0.0075,
		LatencyMs:        420,
		Status:           "ok",
	})
	if err != nil {
		t.Fatalf("SaveUsage: %v", err)
	}
	stats, err := db.GetUsageStats("24h", "")
	if err != nil {
		t.Fatalf("GetUsageStats: %v", err)
	}
	if stats.Totals.Requests != 1 || stats.Totals.TotalTokens != 1500 || stats.Totals.AvgLatencyMs != 420 {
		t.Fatalf("unexpected usage stats: %+v", stats.Totals)
	}
	reloadedKey, _ := db.GetApiKeyByID(key.ID)
	if reloadedKey.UsedTokens != 1500 {
		t.Fatalf("expected key usedTokens=1500, got %d", reloadedKey.UsedTokens)
	}

	// Voucher atomic capacity claim.
	v, err := db.CreateVoucher(Voucher{
		Code:       "BANSOS1",
		Name:       "Community Pool",
		TokenLimit: 50000,
		MaxUses:    1,
		IsBansos:   true,
		IsActive:   true,
	})
	if err != nil {
		t.Fatalf("CreateVoucher: %v", err)
	}
	if _, err := db.RecordVoucherClaim(v.ID, VoucherClaim{
		APIKeyID:  key.ID,
		APIKeyRaw: key.Key,
		ClientIP:  "203.0.113.10",
		DeviceFP:  "fp-abc",
	}); err != nil {
		t.Fatalf("first RecordVoucherClaim failed: %v", err)
	}
	if _, err := db.RecordVoucherClaim(v.ID, VoucherClaim{
		APIKeyID:  key.ID,
		APIKeyRaw: key.Key,
		ClientIP:  "203.0.113.11",
		DeviceFP:  "fp-def",
	}); err != ErrVoucherExhausted {
		t.Fatalf("expected ErrVoucherExhausted on second claim, got %v", err)
	}

	// KV scopes.
	if err := db.SetModelAlias("fast", "openai/gpt-4o-mini"); err != nil {
		t.Fatalf("SetModelAlias: %v", err)
	}
	aliases, _ := db.GetModelAliases()
	if aliases["fast"] != "openai/gpt-4o-mini" {
		t.Fatalf("alias mismatch: %+v", aliases)
	}

	// SQLite VACUUM INTO backup stream.
	var buf bytes.Buffer
	if err := db.BackupTo(&buf); err != nil {
		t.Fatalf("BackupTo failed: %v", err)
	}
	if !bytes.HasPrefix(buf.Bytes(), []byte("SQLite format 3\x00")) {
		t.Fatalf("backup did not produce a valid SQLite header (len=%d)", buf.Len())
	}
}
