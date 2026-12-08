package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadFromDirDefaultsAndSecretPersistence(t *testing.T) {
	tmp := t.TempDir()
	dataDir := filepath.Join(tmp, "data")

	// Clear relevant env vars for isolation.
	for _, k := range []string{
		"PORT", "HOST", "HOSTNAME", "DATA_DIR", "INITIAL_PASSWORD",
		"JWT_SECRET", "API_KEY_SECRET", "REQUIRE_API_KEY",
		"OUTBOUND_PROXY", "HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY",
		"ENABLE_REQUEST_LOGS", "ALLOW_REMOTE_DEFAULT_LOGIN",
	} {
		t.Setenv(k, "")
	}
	t.Setenv("DATA_DIR", dataDir)

	cfg1, err := LoadFromDir(tmp)
	if err != nil {
		t.Fatalf("LoadFromDir failed: %v", err)
	}
	if cfg1.Port != DefaultPort {
		t.Fatalf("expected default port %s, got %s", DefaultPort, cfg1.Port)
	}
	if cfg1.Host != DefaultHost {
		t.Fatalf("expected default host %s, got %s", DefaultHost, cfg1.Host)
	}
	if cfg1.InitialPassword != DefaultInitialPassword || cfg1.InitialPasswordFromEnv {
		t.Fatalf("unexpected initial password state: %q fromEnv=%v", cfg1.InitialPassword, cfg1.InitialPasswordFromEnv)
	}
	if len(cfg1.JWTSecret) != 64 {
		t.Fatalf("expected 64-char hex jwt secret, got len=%d", len(cfg1.JWTSecret))
	}
	if len(cfg1.APIKeySecret) != 64 {
		t.Fatalf("expected 64-char hex api-key secret, got len=%d", len(cfg1.APIKeySecret))
	}
	if len(cfg1.MachineID) != 16 {
		t.Fatalf("expected 16-char machine id, got len=%d", len(cfg1.MachineID))
	}

	// Reloading must reuse persisted secrets.
	cfg2, err := LoadFromDir(tmp)
	if err != nil {
		t.Fatalf("second LoadFromDir failed: %v", err)
	}
	if cfg2.JWTSecret != cfg1.JWTSecret || cfg2.APIKeySecret != cfg1.APIKeySecret || cfg2.MachineID != cfg1.MachineID {
		t.Fatalf("persisted secrets changed across reload")
	}
}

func TestLoadFromDirDotEnvAndEnvPrecedence(t *testing.T) {
	tmp := t.TempDir()
	dataDir := filepath.Join(tmp, "data")

	envContent := "PORT=9999\nHOST=127.0.0.1\nINITIAL_PASSWORD=\"from-dotenv\"\nREQUIRE_API_KEY=true\nOUTBOUND_PROXY=http://127.0.0.1:7890\nENABLE_REQUEST_LOGS=true\n"
	if err := os.WriteFile(filepath.Join(tmp, ".env"), []byte(envContent), 0o600); err != nil {
		t.Fatal(err)
	}

	t.Setenv("DATA_DIR", dataDir)
	t.Setenv("PORT", "21000") // OS env must override .env
	t.Setenv("HOST", "")
	t.Setenv("INITIAL_PASSWORD", "")
	t.Setenv("REQUIRE_API_KEY", "")
	t.Setenv("OUTBOUND_PROXY", "")
	t.Setenv("ENABLE_REQUEST_LOGS", "")

	cfg, err := LoadFromDir(tmp)
	if err != nil {
		t.Fatalf("LoadFromDir failed: %v", err)
	}
	if cfg.Port != "21000" {
		t.Fatalf("OS PORT should override .env: got %s", cfg.Port)
	}
	if cfg.Host != "127.0.0.1" {
		t.Fatalf("expected .env HOST=127.0.0.1, got %s", cfg.Host)
	}
	if cfg.InitialPassword != "from-dotenv" || !cfg.InitialPasswordFromEnv {
		t.Fatalf("expected .env password, got %q fromEnv=%v", cfg.InitialPassword, cfg.InitialPasswordFromEnv)
	}
	if !cfg.RequireAPIKey || !cfg.RequireAPIKeySet {
		t.Fatalf("expected RequireAPIKey=true")
	}
	if cfg.OutboundProxy != "http://127.0.0.1:7890" {
		t.Fatalf("unexpected outbound proxy: %s", cfg.OutboundProxy)
	}
	if !cfg.EnableRequestLogs {
		t.Fatalf("expected EnableRequestLogs=true")
	}
}
