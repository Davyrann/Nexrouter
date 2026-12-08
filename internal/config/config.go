package config

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	Version                = "0.1.0"
	DefaultPort            = "20128"
	DefaultHost            = "0.0.0.0"
	DefaultInitialPassword = "nexroute123"
)

// Config holds the runtime configuration for the Nexroute gateway.
type Config struct {
	Version                 string
	Host                    string
	Port                    string
	DataDir                 string
	DBPath                  string
	BackupsDir              string
	RevokedSessionsPath     string
	InitialPassword         string
	InitialPasswordFromEnv  bool
	AllowRemoteDefaultLogin bool
	JWTSecret               string
	APIKeySecret            string
	MachineID               string
	RequireAPIKey           bool
	RequireAPIKeySet        bool
	AuthCookieSecure        bool
	OutboundProxy           string
	HTTPProxy               string
	HTTPSProxy              string
	NoProxy                 string
	EnableRequestLogs       bool
	PublicBaseURL           string
}

// Load reads .env / .env.local from the current working directory (without overriding
// already-set OS environment variables), resolves defaults, and ensures persistent secrets
// exist in DataDir.
func Load() (*Config, error) {
	wd, err := os.Getwd()
	if err != nil {
		wd = "."
	}
	return LoadFromDir(wd)
}

// LoadFromDir loads configuration using .env files located in workDir.
func LoadFromDir(workDir string) (*Config, error) {
	fileEnv := map[string]string{}
	// Load .env first, then .env.local overrides .env
	for _, name := range []string{".env", ".env.local"} {
		parsed, err := parseDotEnv(filepath.Join(workDir, name))
		if err != nil {
			continue
		}
		for k, v := range parsed {
			fileEnv[k] = v
		}
	}

	get := func(key string) (string, bool) {
		if v, ok := os.LookupEnv(key); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v), true
		}
		if v, ok := fileEnv[key]; ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v), true
		}
		return "", false
	}

	getAny := func(keys ...string) string {
		for _, k := range keys {
			if v, ok := get(k); ok {
				return v
			}
		}
		return ""
	}

	port := DefaultPort
	if v, ok := get("PORT"); ok {
		port = v
	}

	host := DefaultHost
	if v, ok := get("HOST"); ok {
		host = v
	} else if v, ok := get("HOSTNAME"); ok {
		host = v
	}

	dataDir, ok := get("DATA_DIR")
	if !ok {
		home, err := os.UserHomeDir()
		if err != nil || home == "" {
			home = workDir
		}
		dataDir = filepath.Join(home, ".nexroute")
	} else if strings.HasPrefix(dataDir, "~/") || dataDir == "~" {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			dataDir = filepath.Join(home, strings.TrimPrefix(dataDir, "~"))
		}
	}

	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, fmt.Errorf("create data dir %q: %w", dataDir, err)
	}

	initPass, initPassFromEnv := get("INITIAL_PASSWORD")
	if !initPassFromEnv {
		initPass = DefaultInitialPassword
	}

	jwtSecret, ok := get("JWT_SECRET")
	if !ok {
		var err error
		jwtSecret, err = loadOrCreateSecret(filepath.Join(dataDir, "jwt-secret"), 32)
		if err != nil {
			return nil, fmt.Errorf("load jwt-secret: %w", err)
		}
	}

	apiKeySecret, ok := get("API_KEY_SECRET")
	if !ok {
		var err error
		apiKeySecret, err = loadOrCreateSecret(filepath.Join(dataDir, "api-key-secret"), 32)
		if err != nil {
			return nil, fmt.Errorf("load api-key-secret: %w", err)
		}
	}

	machineID, ok := get("MACHINE_ID")
	if !ok || len(machineID) < 16 {
		var err error
		machineID, err = loadOrCreateSecret(filepath.Join(dataDir, "machine-id"), 8)
		if err != nil {
			return nil, fmt.Errorf("load machine-id: %w", err)
		}
	}
	if len(machineID) > 16 {
		machineID = machineID[:16]
	}

	reqKeyRaw, reqKeySet := get("REQUIRE_API_KEY")
	requireAPIKey := parseBool(reqKeyRaw)

	outboundProxy := getAny("OUTBOUND_PROXY", "ALL_PROXY", "all_proxy")
	httpProxy := getAny("HTTP_PROXY", "http_proxy")
	httpsProxy := getAny("HTTPS_PROXY", "https_proxy")
	noProxy := getAny("NO_PROXY", "no_proxy")
	if outboundProxy == "" {
		if httpsProxy != "" {
			outboundProxy = httpsProxy
		} else if httpProxy != "" {
			outboundProxy = httpProxy
		}
	}

	cfg := &Config{
		Version:                 Version,
		Host:                    host,
		Port:                    port,
		DataDir:                 dataDir,
		DBPath:                  filepath.Join(dataDir, "db", "data.sqlite"),
		BackupsDir:              filepath.Join(dataDir, "db", "backups"),
		RevokedSessionsPath:     filepath.Join(dataDir, "revoked-sessions.json"),
		InitialPassword:         initPass,
		InitialPasswordFromEnv:  initPassFromEnv,
		AllowRemoteDefaultLogin: parseBool(getAny("ALLOW_REMOTE_DEFAULT_LOGIN")),
		JWTSecret:               jwtSecret,
		APIKeySecret:            apiKeySecret,
		MachineID:               machineID,
		RequireAPIKey:           requireAPIKey,
		RequireAPIKeySet:        reqKeySet,
		AuthCookieSecure:        parseBool(getAny("AUTH_COOKIE_SECURE")),
		OutboundProxy:           outboundProxy,
		HTTPProxy:               httpProxy,
		HTTPSProxy:              httpsProxy,
		NoProxy:                 noProxy,
		EnableRequestLogs:       parseBool(getAny("ENABLE_REQUEST_LOGS")),
		PublicBaseURL:           getAny("PUBLIC_BASE_URL", "BASE_URL", "NEXT_PUBLIC_BASE_URL"),
	}

	return cfg, nil
}

// ListenAddr returns host:port suitable for http.Server.Addr.
func (c *Config) ListenAddr() string {
	return c.Host + ":" + c.Port
}

func loadOrCreateSecret(path string, numBytes int) (string, error) {
	if raw, err := os.ReadFile(path); err == nil {
		if s := strings.TrimSpace(string(raw)); s != "" {
			return s, nil
		}
	}
	buf := make([]byte, numBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	secret := hex.EncodeToString(buf)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", err
	}
	if err := os.WriteFile(path, []byte(secret+"\n"), 0o600); err != nil {
		return "", err
	}
	return secret, nil
}

func parseDotEnv(path string) (map[string]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	out := make(map[string]string)
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "export ") {
			line = strings.TrimSpace(strings.TrimPrefix(line, "export "))
		}
		idx := strings.IndexByte(line, '=')
		if idx <= 0 {
			continue
		}
		key := strings.TrimSpace(line[:idx])
		val := strings.TrimSpace(line[idx+1:])
		if len(val) >= 2 {
			if (val[0] == '"' && val[len(val)-1] == '"') || (val[0] == '\'' && val[len(val)-1] == '\'') {
				val = val[1 : len(val)-1]
			}
		}
		if key != "" {
			out[key] = val
		}
	}
	return out, scanner.Err()
}

func parseBool(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}
