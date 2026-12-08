package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"path"
	"regexp"
	"strings"
	"sync"
	"time"

	"nexroute/internal/config"
	"nexroute/internal/storage"
)

const (
	StandardKeyLength = 35
	MaxKeySlugLength  = 19
)

// Validation reason codes matching xrouter's keyGate.js.
const (
	CodeOK                 = "OK"
	CodeInvalidKey         = "INVALID_KEY"
	CodeIPBanned           = "IP_BANNED"
	CodeKeyDisabled        = "KEY_DISABLED"
	CodeKeyExpired         = "KEY_EXPIRED"
	CodeIPNotAllowed       = "IP_NOT_ALLOWED"
	CodeModelNotAllowed    = "MODEL_NOT_ALLOWED"
	CodeModelDenied        = "MODEL_DENIED"
	CodeProviderNotAllowed = "PROVIDER_NOT_ALLOWED"
	CodeQuotaExceeded      = "QUOTA_EXCEEDED"
	CodeRPMExceeded        = "RPM_EXCEEDED"
	CodeTPMExceeded        = "TPM_EXCEEDED"
)

// ValidationResult is returned by KeyManager.ValidateAPIKey.
type ValidationResult struct {
	Valid      bool
	Code       string
	HTTPStatus int
	Message    string
	Key        *storage.ApiKey
	Team       *storage.Team
}

type windowSample struct {
	ts     time.Time
	tokens int64
}

// KeyManager handles virtual API key minting, CRC verification, quota/ACL enforcement,
// team spend limits, and 60s sliding-window RPM/TPM rate limiting.
type KeyManager struct {
	cfg *config.Config
	db  *storage.DB

	mu      sync.Mutex
	windows map[string][]windowSample
}

func NewKeyManager(cfg *config.Config, db *storage.DB) *KeyManager {
	return &KeyManager{
		cfg:     cfg,
		db:      db,
		windows: make(map[string][]windowSample),
	}
}

var (
	slugCleanRe = regexp.MustCompile(`[^a-zA-Z0-9-]+`)
	multiDashRe = regexp.MustCompile(`-+`)
)

// GenerateKey mints a standard 35-char virtual API key: sk-{machineId:16}-{keyId:6}-{crc8}.
func (km *KeyManager) GenerateKey() string {
	mid := km.cfg.MachineID
	if len(mid) > 16 {
		mid = mid[:16]
	}
	keyID := randomAlphaNum(6)
	crc := km.computeCRC(mid, keyID)
	return "sk-" + mid + "-" + keyID + "-" + crc
}

// GenerateCustomKey mints a custom-slug virtual key (with optional padded CRC suffix to 35 chars).
func (km *KeyManager) GenerateCustomKey(rawSlug string, appendSecret bool) (string, error) {
	maxLen := StandardKeyLength
	if appendSecret {
		maxLen = MaxKeySlugLength
	}
	slug := SanitizeSlug(rawSlug, maxLen)
	if slug == "" {
		return "", errors.New("custom key slug must contain at least one alphanumeric character")
	}
	if !appendSecret {
		return slug, nil
	}
	keyIDLen := StandardKeyLength - len(slug) - 10
	if keyIDLen < 6 {
		keyIDLen = 6
	}
	keyID := randomAlphaNum(keyIDLen)
	crc := km.computeCRC(slug, keyID)
	return slug + "-" + keyID + "-" + crc, nil
}

// SanitizeSlug normalizes a user-chosen key slug.
func SanitizeSlug(raw string, maxLen int) string {
	s := strings.TrimSpace(raw)
	s = slugCleanRe.ReplaceAllString(s, "-")
	s = multiDashRe.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if maxLen > 0 && len(s) > maxLen {
		s = strings.TrimRight(s[:maxLen], "-")
	}
	return s
}

// VerifyKeyCRC verifies the 8-char HMAC CRC of a standard sk-{machineId}-{keyId}-{crc8} key.
func (km *KeyManager) VerifyKeyCRC(rawKey string) bool {
	if !strings.HasPrefix(rawKey, "sk-") {
		return false
	}
	parts := strings.Split(rawKey, "-")
	if len(parts) != 4 {
		return false
	}
	expected := km.computeCRC(parts[1], parts[2])
	return hmac.Equal([]byte(parts[3]), []byte(expected))
}

func (km *KeyManager) computeCRC(prefix, keyID string) string {
	mac := hmac.New(sha256.New, []byte(km.cfg.APIKeySecret))
	mac.Write([]byte(prefix + keyID))
	return hex.EncodeToString(mac.Sum(nil))[:8]
}

func randomAlphaNum(n int) string {
	const alphabet = "abcdefghijklmnopqrstuvwxyz0123456789"
	buf := make([]byte, n)
	_, _ = rand.Read(buf)
	out := make([]byte, n)
	for i := 0; i < n; i++ {
		out[i] = alphabet[int(buf[i])%len(alphabet)]
	}
	return string(out)
}

// ExtractAPIKey extracts a client API key from standard OpenAI, Anthropic, Gemini headers or ?key=.
func ExtractAPIKey(r *http.Request) string {
	if authz := r.Header.Get("Authorization"); strings.HasPrefix(authz, "Bearer ") {
		return strings.TrimSpace(strings.TrimPrefix(authz, "Bearer "))
	}
	if k := strings.TrimSpace(r.Header.Get("x-api-key")); k != "" {
		return k
	}
	if k := strings.TrimSpace(r.Header.Get("x-goog-api-key")); k != "" {
		return k
	}
	if q := strings.TrimSpace(r.URL.Query().Get("key")); q != "" {
		return q
	}
	return ""
}

// ValidateAPIKey performs full gateway validation for a virtual API key or Team key:
// IP ban -> key/team lookup -> active -> expiry -> IP whitelist -> team spend caps ->
// quota reset & token limit -> RPM/TPM sliding window -> allowedModels & ACL deniedModels/allowedProviders.
func (km *KeyManager) ValidateAPIKey(rawKey, requestedModel, resolvedProvider, clientIP string) ValidationResult {
	if clientIP != "" && km.db != nil {
		if banned, err := km.db.IsIPBanned(clientIP); err == nil && banned {
			return ValidationResult{Code: CodeIPBanned, HTTPStatus: http.StatusForbidden, Message: "This client IP is banned"}
		}
	}

	rawKey = strings.TrimSpace(rawKey)
	if rawKey == "" {
		return ValidationResult{Code: CodeInvalidKey, HTTPStatus: http.StatusUnauthorized, Message: "Missing API key"}
	}

	if km.db == nil {
		return ValidationResult{Code: CodeInvalidKey, HTTPStatus: http.StatusUnauthorized, Message: "API key store unavailable"}
	}

	// 1. Lookup in apiKeys first.
	keyObj, err := km.db.GetApiKeyByRawKey(rawKey)
	if err == nil && keyObj != nil {
		return km.validateStandardKey(keyObj, requestedModel, resolvedProvider, clientIP)
	}

	// 2. Fallback to teams virtual key.
	teamObj, err := km.db.GetTeamByAPIKey(rawKey)
	if err == nil && teamObj != nil {
		return km.validateTeamKey(teamObj, requestedModel, resolvedProvider)
	}

	return ValidationResult{Code: CodeInvalidKey, HTTPStatus: http.StatusUnauthorized, Message: "Invalid API key"}
}

func (km *KeyManager) validateStandardKey(k *storage.ApiKey, requestedModel, resolvedProvider, clientIP string) ValidationResult {
	if !k.IsActive {
		return ValidationResult{Code: CodeKeyDisabled, HTTPStatus: http.StatusForbidden, Message: "API key is disabled", Key: k}
	}

	now := time.Now().UTC()
	if k.ExpiresAt != "" {
		if exp, err := parseFlexibleTime(k.ExpiresAt); err == nil && now.After(exp) {
			return ValidationResult{Code: CodeKeyExpired, HTTPStatus: http.StatusForbidden, Message: "API key has expired", Key: k}
		}
	}

	if strings.TrimSpace(k.IPWhitelist) != "" && clientIP != "" {
		if !ipInCSV(clientIP, k.IPWhitelist) {
			return ValidationResult{Code: CodeIPNotAllowed, HTTPStatus: http.StatusForbidden, Message: "Client IP is not authorized to use this API key", Key: k}
		}
	}

	// Automatic quota reset if resetInterval elapsed.
	if k.TokenLimit > 0 && shouldResetQuota(k.ResetInterval, k.LastResetAt, now) {
		if err := km.db.ResetApiKeyQuota(k.ID, now); err == nil {
			k.UsedTokens = 0
			k.LastResetAt = now.Format(time.RFC3339Nano)
		}
	}

	if k.TokenLimit > 0 && k.UsedTokens >= k.TokenLimit {
		return ValidationResult{Code: CodeQuotaExceeded, HTTPStatus: http.StatusTooManyRequests, Message: "API key token limit exceeded", Key: k}
	}

	if code := km.checkSlidingWindow(k.Key, k.RPMLimit, k.TPMLimit); code != CodeOK {
		msg := "API key rate limit exceeded (RPM limit reached)"
		if code == CodeTPMExceeded {
			msg = "API key rate limit exceeded (TPM limit reached)"
		}
		return ValidationResult{Code: code, HTTPStatus: http.StatusTooManyRequests, Message: msg, Key: k}
	}

	if requestedModel != "" {
		if !MatchAllowedModels(k.AllowedModels, requestedModel) {
			return ValidationResult{Code: CodeModelNotAllowed, HTTPStatus: http.StatusForbidden, Message: "Model is not allowed for this API key", Key: k}
		}
		if acl, err := km.db.GetApiKeyACL(k.ID); err == nil && acl != nil {
			if len(acl.DeniedModels) > 0 && MatchAllowedModels(strings.Join(acl.DeniedModels, ","), requestedModel) {
				return ValidationResult{Code: CodeModelDenied, HTTPStatus: http.StatusForbidden, Message: "Model is denied for this API key", Key: k}
			}
			if resolvedProvider != "" && len(acl.AllowedProviders) > 0 && !MatchAllowedModels(strings.Join(acl.AllowedProviders, ","), resolvedProvider) {
				return ValidationResult{Code: CodeProviderNotAllowed, HTTPStatus: http.StatusForbidden, Message: "Provider is not allowed for this API key", Key: k}
			}
		}
	} else if resolvedProvider != "" {
		if acl, err := km.db.GetApiKeyACL(k.ID); err == nil && acl != nil && len(acl.AllowedProviders) > 0 {
			if !MatchAllowedModels(strings.Join(acl.AllowedProviders, ","), resolvedProvider) {
				return ValidationResult{Code: CodeProviderNotAllowed, HTTPStatus: http.StatusForbidden, Message: "Provider is not allowed for this API key", Key: k}
			}
		}
	}

	return ValidationResult{Valid: true, Code: CodeOK, HTTPStatus: http.StatusOK, Key: k}
}

func (km *KeyManager) validateTeamKey(t *storage.Team, requestedModel, resolvedProvider string) ValidationResult {
	if !t.Enabled {
		return ValidationResult{Code: CodeKeyDisabled, HTTPStatus: http.StatusForbidden, Message: "Team API key is disabled", Team: t}
	}

	now := time.Now().UTC()
	if t.DailySpendLimitUSD > 0 {
		startOfDay := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
		if spent, err := km.db.GetSpendSinceUSD(t.APIKey, startOfDay); err == nil && spent >= t.DailySpendLimitUSD {
			return ValidationResult{Code: CodeQuotaExceeded, HTTPStatus: http.StatusTooManyRequests, Message: "Team daily USD spend limit exceeded", Team: t}
		}
	}
	if t.MonthlySpendLimitUSD > 0 {
		startOfMonth := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
		if spent, err := km.db.GetSpendSinceUSD(t.APIKey, startOfMonth); err == nil && spent >= t.MonthlySpendLimitUSD {
			return ValidationResult{Code: CodeQuotaExceeded, HTTPStatus: http.StatusTooManyRequests, Message: "Team monthly USD spend limit exceeded", Team: t}
		}
	}

	if code := km.checkSlidingWindow(t.APIKey, t.RPMLimit, 0); code != CodeOK {
		return ValidationResult{Code: code, HTTPStatus: http.StatusTooManyRequests, Message: "Team rate limit exceeded (RPM limit reached)", Team: t}
	}

	if requestedModel != "" && !MatchAllowedModels(t.AllowedModels, requestedModel) {
		return ValidationResult{Code: CodeModelNotAllowed, HTTPStatus: http.StatusForbidden, Message: "Model is not allowed for this team", Team: t}
	}
	if resolvedProvider != "" && !MatchAllowedModels(t.AllowedProviders, resolvedProvider) {
		return ValidationResult{Code: CodeProviderNotAllowed, HTTPStatus: http.StatusForbidden, Message: "Provider is not allowed for this team", Team: t}
	}

	return ValidationResult{Valid: true, Code: CodeOK, HTTPStatus: http.StatusOK, Team: t}
}

// RecordUsageInWindow records one request + token count in the 60-second sliding window.
func (km *KeyManager) RecordUsageInWindow(rawKey string, tokens int64) {
	if rawKey == "" {
		return
	}
	km.mu.Lock()
	defer km.mu.Unlock()
	now := time.Now()
	km.windows[rawKey] = append(pruneWindow(km.windows[rawKey], now), windowSample{ts: now, tokens: tokens})
}

func (km *KeyManager) checkSlidingWindow(rawKey string, rpmLimit, tpmLimit int) string {
	if rpmLimit <= 0 && tpmLimit <= 0 {
		return CodeOK
	}
	km.mu.Lock()
	defer km.mu.Unlock()
	now := time.Now()
	recent := pruneWindow(km.windows[rawKey], now)
	km.windows[rawKey] = recent

	if rpmLimit > 0 && len(recent) >= rpmLimit {
		return CodeRPMExceeded
	}
	if tpmLimit > 0 {
		var sum int64
		for _, s := range recent {
			sum += s.tokens
		}
		if sum >= int64(tpmLimit) {
			return CodeTPMExceeded
		}
	}
	return CodeOK
}

func pruneWindow(samples []windowSample, now time.Time) []windowSample {
	cutoff := now.Add(-time.Minute)
	out := samples[:0]
	for _, s := range samples {
		if s.ts.After(cutoff) {
			out = append(out, s)
		}
	}
	return out
}

// MatchAllowedModels checks whether target matches a comma-separated pattern list
// supporting "*", "provider/*", "prefix*", and exact case-insensitive matches.
func MatchAllowedModels(patternCSV, target string) bool {
	p := strings.TrimSpace(patternCSV)
	if p == "" || p == "*" {
		return true
	}
	lt := strings.ToLower(strings.TrimSpace(target))
	if lt == "" {
		return false
	}
	// Also test bare model part if target is "provider/model".
	bare := ""
	if idx := strings.IndexByte(lt, '/'); idx > 0 {
		bare = lt[idx+1:]
	}

	for _, raw := range strings.Split(p, ",") {
		pat := strings.ToLower(strings.TrimSpace(raw))
		if pat == "" {
			continue
		}
		if pat == "*" || pat == lt || (bare != "" && pat == bare) {
			return true
		}
		if strings.HasSuffix(pat, "/*") {
			prefix := strings.TrimSuffix(pat, "*")
			if strings.HasPrefix(lt, prefix) {
				return true
			}
		}
		if ok, _ := path.Match(pat, lt); ok {
			return true
		}
		if bare != "" {
			if ok, _ := path.Match(pat, bare); ok {
				return true
			}
		}
	}
	return false
}

func ipInCSV(clientIP, csv string) bool {
	normClient := normalizeIP(clientIP)
	for _, raw := range strings.Split(csv, ",") {
		if normalizeIP(raw) == normClient && normClient != "" {
			return true
		}
	}
	return false
}

func shouldResetQuota(interval, lastResetAt string, now time.Time) bool {
	iv := strings.ToLower(strings.TrimSpace(interval))
	if iv == "" || iv == "never" {
		return false
	}
	last, err := parseFlexibleTime(lastResetAt)
	if err != nil {
		return false
	}
	switch iv {
	case "daily":
		return now.UTC().Format("2006-01-02") != last.UTC().Format("2006-01-02")
	case "weekly":
		return now.Sub(last) >= 7*24*time.Hour
	case "monthly":
		return now.UTC().Format("2006-01") != last.UTC().Format("2006-01")
	default:
		return false
	}
}

func parseFlexibleTime(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t, nil
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, nil
	}
	return time.Parse("2006-01-02", s)
}
