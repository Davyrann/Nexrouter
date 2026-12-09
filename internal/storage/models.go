package storage

import (
	"encoding/json"
	"strings"
)

// KV scope constants matching xrouter's persistence layout.
const (
	ScopeModelAliases         = "modelAliases"
	ScopeCustomModels         = "customModels"
	ScopeDisabledModels       = "disabledModels"
	ScopeModelOverrides       = "modelOverrides"
	ScopeStudioModels         = "studioModels"
	ScopePricing              = "pricing"
	ScopePromptInjections     = "promptInjections"
	ScopeConversationAffinity = "conversationAffinity"
	ScopeGuardrails           = "guardrails"
	ScopeModelBypass          = "modelBypass"
	ScopeTokenSaverStats      = "tokenSaverStats"
)

// MaskSecret redacts an API key or bearer token while keeping prefix/suffix identifiable.
func MaskSecret(secret string) string {
	s := strings.TrimSpace(secret)
	if s == "" {
		return ""
	}
	if len(s) <= 8 {
		return s[:1] + "***"
	}
	if len(s) <= 14 {
		return s[:4] + "***" + s[len(s)-2:]
	}
	return s[:8] + "***" + s[len(s)-4:]
}

// KeyPrefix returns a short non-sensitive prefix for display.
func KeyPrefix(secret string) string {
	s := strings.TrimSpace(secret)
	if len(s) <= 10 {
		return MaskSecret(s)
	}
	return s[:10]
}

// Settings is the global singleton gateway configuration stored in the `settings` table.
type Settings struct {
	RequireLogin               bool                           `json:"requireLogin"`
	RequireAPIKey              bool                           `json:"requireApiKey"`
	AccountStrategy            string                         `json:"accountStrategy"`
	StickyRoundRobinLimit      int                            `json:"stickyRoundRobinLimit"`
	ComboStrategy              string                         `json:"comboStrategy"`
	ComboStickyRoundRobinLimit int                            `json:"comboStickyRoundRobinLimit"`
	AutoPruneDeadConnections   bool                           `json:"autoPruneDeadConnections"`
	AutoPruneExpiredKeys       bool                           `json:"autoPruneExpiredKeys"`
	CacheAffinityEnabled       bool                           `json:"cacheAffinityEnabled"`
	RTKEnabled                 bool                           `json:"rtkEnabled"`
	ContextPruningEnabled      bool                           `json:"contextPruningEnabled"`
	MaxMessagesLimit           int                            `json:"maxMessagesLimit"`
	ContextPruningLevel        string                         `json:"contextPruningLevel"`
	SemanticCacheEnabled       bool                           `json:"semanticCacheEnabled"`
	SemanticCacheTTLSec        int                            `json:"semanticCacheTtlSec"`
	SemanticCacheMaxEntries    int                            `json:"semanticCacheMaxEntries"`
	CavemanEnabled             bool                           `json:"cavemanEnabled"`
	CavemanLevel               string                         `json:"cavemanLevel"`
	PonytailEnabled            bool                           `json:"ponytailEnabled"`
	PonytailLevel              string                         `json:"ponytailLevel"`
	GuardrailsEnabled          bool                           `json:"guardrailsEnabled"`
	ToolCallFallback           bool                           `json:"toolCallFallback"`
	OutboundProxy              string                         `json:"outboundProxy"`
	OutboundNoProxy            string                         `json:"outboundNoProxy"`
	EnableObservability        bool                           `json:"enableObservability"`
	ObservabilityMaxRecords    int                            `json:"observabilityMaxRecords"`
	ProviderStrategies         map[string]ProviderStrategyCfg `json:"providerStrategies,omitempty"`
	ProviderOverrides          map[string]ProviderOverrideCfg `json:"providerOverrides,omitempty"`
	CustomPlugins              map[string]CustomPluginConfig  `json:"customPlugins,omitempty"`
	// PasswordHash is persisted in DB under key "password" for xrouter compatibility,
	// and omitted from public API JSON via RedactedCopy().
	PasswordHash string `json:"password,omitempty"`
}

// CustomPluginConfig persists per-plugin enablement, model target list, and optional intensity level.
type CustomPluginConfig struct {
	Enabled bool     `json:"enabled"`
	Models  []string `json:"models"`
	Level   string   `json:"level,omitempty"`
}

type ProviderStrategyCfg struct {
	FallbackStrategy      string `json:"fallbackStrategy,omitempty"`
	StickyRoundRobinLimit int    `json:"stickyRoundRobinLimit,omitempty"`
	ProxyPoolID           string `json:"proxyPoolId,omitempty"`
	RotateStrategy        string `json:"rotateStrategy,omitempty"`
}

type ProviderOverrideCfg struct {
	Headers          map[string]string `json:"headers,omitempty"`
	ConnectTimeoutMs int               `json:"connectTimeoutMs,omitempty"`
	BaseURL          string            `json:"baseUrl,omitempty"`
}

// DefaultSettings returns the canonical default Nexroute settings.
func DefaultSettings() Settings {
	return Settings{
		RequireLogin:               false,
		RequireAPIKey:              false,
		AccountStrategy:            "fill-first",
		StickyRoundRobinLimit:      3,
		ComboStrategy:              "fallback",
		ComboStickyRoundRobinLimit: 1,
		AutoPruneDeadConnections:   false,
		AutoPruneExpiredKeys:       false,
		CacheAffinityEnabled:       true,
		RTKEnabled:                 true,
		ContextPruningEnabled:      false,
		MaxMessagesLimit:           40,
		ContextPruningLevel:        "full",
		SemanticCacheEnabled:       false,
		SemanticCacheTTLSec:        300,
		SemanticCacheMaxEntries:    500,
		CavemanEnabled:             false,
		CavemanLevel:               "full",
		PonytailEnabled:            false,
		PonytailLevel:              "full",
		GuardrailsEnabled:          false,
		ToolCallFallback:           true,
		OutboundProxy:              "",
		OutboundNoProxy:            "",
		EnableObservability:        true,
		ObservabilityMaxRecords:    1000,
		ProviderStrategies:         map[string]ProviderStrategyCfg{},
		ProviderOverrides:          map[string]ProviderOverrideCfg{},
	}
}

// Redacted returns a copy safe for API responses and settingsHistory snapshots.
func (s Settings) Redacted() Settings {
	cp := s
	cp.PasswordHash = ""
	return cp
}

// ProviderConnection represents an upstream provider credential/account.
type ProviderConnection struct {
	ID                   string            `json:"id"`
	Provider             string            `json:"provider"`
	AuthType             string            `json:"authType"`
	Name                 string            `json:"name"`
	Email                string            `json:"email,omitempty"`
	Priority             int               `json:"priority"`
	IsActive             bool              `json:"isActive"`
	APIKey               string            `json:"apiKey,omitempty"`
	AccessToken          string            `json:"accessToken,omitempty"`
	RefreshToken         string            `json:"refreshToken,omitempty"`
	IDToken              string            `json:"idToken,omitempty"`
	ExpiresAt            string            `json:"expiresAt,omitempty"`
	BaseURL              string            `json:"baseUrl,omitempty"`
	ProxyURL             string            `json:"proxyUrl,omitempty"`
	ProxyPoolID          string            `json:"proxyPoolId,omitempty"`
	TestStatus           string            `json:"testStatus"`
	LastError            string            `json:"lastError,omitempty"`
	ErrorCode            int               `json:"errorCode,omitempty"`
	LastErrorAt          string            `json:"lastErrorAt,omitempty"`
	BackoffLevel         int               `json:"backoffLevel,omitempty"`
	LastUsedAt           string            `json:"lastUsedAt,omitempty"`
	ConsecutiveUseCount  int               `json:"consecutiveUseCount,omitempty"`
	ModelLocks           map[string]string `json:"modelLocks,omitempty"`
	ProviderSpecificData map[string]any    `json:"providerSpecificData,omitempty"`
	CreatedAt            string            `json:"createdAt"`
	UpdatedAt            string            `json:"updatedAt"`
}

// ProviderConnectionView is the redacted form returned by management HTTP APIs.
type ProviderConnectionView struct {
	ID                   string            `json:"id"`
	Provider             string            `json:"provider"`
	AuthType             string            `json:"authType"`
	Name                 string            `json:"name"`
	Email                string            `json:"email,omitempty"`
	Priority             int               `json:"priority"`
	IsActive             bool              `json:"isActive"`
	HasAPIKey            bool              `json:"hasApiKey"`
	APIKeyMasked         string            `json:"apiKeyMasked"`
	BaseURL              string            `json:"baseUrl,omitempty"`
	ProxyURL             string            `json:"proxyUrl,omitempty"`
	ProxyPoolID          string            `json:"proxyPoolId,omitempty"`
	TestStatus           string            `json:"testStatus"`
	LastError            string            `json:"lastError,omitempty"`
	ErrorCode            int               `json:"errorCode,omitempty"`
	LastErrorAt          string            `json:"lastErrorAt,omitempty"`
	BackoffLevel         int               `json:"backoffLevel,omitempty"`
	LastUsedAt           string            `json:"lastUsedAt,omitempty"`
	ModelLocks           map[string]string `json:"modelLocks,omitempty"`
	ProviderSpecificData map[string]any    `json:"providerSpecificData,omitempty"`
	CreatedAt            string            `json:"createdAt"`
	UpdatedAt            string            `json:"updatedAt"`
}

// Redacted returns a ProviderConnectionView with all raw secrets removed.
func (c ProviderConnection) Redacted() ProviderConnectionView {
	secret := c.APIKey
	if secret == "" {
		secret = c.AccessToken
	}
	return ProviderConnectionView{
		ID:                   c.ID,
		Provider:             c.Provider,
		AuthType:             c.AuthType,
		Name:                 c.Name,
		Email:                c.Email,
		Priority:             c.Priority,
		IsActive:             c.IsActive,
		HasAPIKey:            secret != "",
		APIKeyMasked:         MaskSecret(secret),
		BaseURL:              c.BaseURL,
		ProxyURL:             c.ProxyURL,
		ProxyPoolID:          c.ProxyPoolID,
		TestStatus:           c.TestStatus,
		LastError:            c.LastError,
		ErrorCode:            c.ErrorCode,
		LastErrorAt:          c.LastErrorAt,
		BackoffLevel:         c.BackoffLevel,
		LastUsedAt:           c.LastUsedAt,
		ModelLocks:           c.ModelLocks,
		ProviderSpecificData: sanitizeSpecificData(c.ProviderSpecificData),
		CreatedAt:            c.CreatedAt,
		UpdatedAt:            c.UpdatedAt,
	}
}

func sanitizeSpecificData(in map[string]any) map[string]any {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]any, len(in))
	for k, v := range in {
		lk := strings.ToLower(k)
		if strings.Contains(lk, "secret") || strings.Contains(lk, "token") || strings.Contains(lk, "password") || strings.Contains(lk, "cookie") {
			continue
		}
		out[k] = v
	}
	return out
}

// ProviderNode is a user-defined OpenAI-compatible, Anthropic-compatible, or custom-embedding node.
type ProviderNode struct {
	ID        string   `json:"id"`
	Type      string   `json:"type"`
	Name      string   `json:"name"`
	Prefix    string   `json:"prefix"`
	BaseURL   string   `json:"baseUrl"`
	APIType   string   `json:"apiType,omitempty"`
	Models    []string `json:"models"`
	CreatedAt string   `json:"createdAt"`
	UpdatedAt string   `json:"updatedAt"`
}

// ProxyPool represents an outbound HTTP/SOCKS5 or serverless relay proxy entry.
type ProxyPool struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	URL          string `json:"url"`
	Protocol     string `json:"protocol,omitempty"`
	Source       string `json:"source,omitempty"` // manual | harvested | relay
	NoProxy      string `json:"noProxy,omitempty"`
	StrictProxy  bool   `json:"strictProxy,omitempty"`
	EgressIP     string `json:"egressIp,omitempty"`
	Location     string `json:"loc,omitempty"`
	IsActive     bool   `json:"isActive"`
	TestStatus   string `json:"testStatus"`
	LatencyMs    int64  `json:"latencyMs"`
	LastError    string `json:"lastError,omitempty"`
	LastTestedAt string `json:"lastTestedAt,omitempty"`
	CreatedAt    string `json:"createdAt"`
	UpdatedAt    string `json:"updatedAt"`
}

// Permissions holds the 8-flag RBAC permission set for API-key dashboard sessions.
type Permissions struct {
	ManageAPIKeys        bool `json:"manageApiKeys"`
	ManageModels         bool `json:"manageModels"`
	ManageProviders      bool `json:"manageProviders"`
	ManageTools          bool `json:"manageTools"`
	ManageAdvanced       bool `json:"manageAdvanced"`
	ManagePlugins        bool `json:"managePlugins"`
	ManageMediaProviders bool `json:"manageMediaProviders"`
	ViewUsage            bool `json:"viewUsage"`
}

// DefaultPermissions returns minimal read-only usage permissions for sub-keys.
func DefaultPermissions() Permissions {
	return Permissions{ViewUsage: true}
}

// FullPermissions returns full admin permissions.
func FullPermissions() Permissions {
	return Permissions{
		ManageAPIKeys:        true,
		ManageModels:         true,
		ManageProviders:      true,
		ManageTools:          true,
		ManageAdvanced:       true,
		ManagePlugins:        true,
		ManageMediaProviders: true,
		ViewUsage:            true,
	}
}

// ToMap converts Permissions into a JSON-friendly map[string]bool.
func (p Permissions) ToMap() map[string]bool {
	return map[string]bool{
		"manageApiKeys":        p.ManageAPIKeys,
		"manageModels":         p.ManageModels,
		"manageProviders":      p.ManageProviders,
		"manageTools":          p.ManageTools,
		"manageAdvanced":       p.ManageAdvanced,
		"managePlugins":        p.ManagePlugins,
		"manageMediaProviders": p.ManageMediaProviders,
		"viewUsage":            p.ViewUsage,
	}
}

// ApiKey represents a virtual client API key in SQLite.
type ApiKey struct {
	ID            string      `json:"id"`
	Key           string      `json:"-"`
	Name          string      `json:"name"`
	MachineID     string      `json:"machineId"`
	IsActive      bool        `json:"isActive"`
	CreatedAt     string      `json:"createdAt"`
	TokenLimit    int64       `json:"tokenLimit"`
	UsedTokens    int64       `json:"usedTokens"`
	ResetInterval string      `json:"resetInterval"`
	LastResetAt   string      `json:"lastResetAt,omitempty"`
	AllowedModels string      `json:"allowedModels"`
	RPMLimit      int         `json:"rpmLimit"`
	TPMLimit      int         `json:"tpmLimit"`
	IPWhitelist   string      `json:"ipWhitelist"`
	ExpiresAt     string      `json:"expiresAt,omitempty"`
	SystemPrompt  string      `json:"systemPrompt,omitempty"`
	Permissions   Permissions `json:"permissions"`
	CreatedBy     string      `json:"createdBy,omitempty"`
}

// ApiKeyView is the redacted view returned by /api/keys.
type ApiKeyView struct {
	ID            string       `json:"id"`
	Name          string       `json:"name"`
	KeyMasked     string       `json:"keyMasked"`
	KeyPrefix     string       `json:"keyPrefix"`
	MachineID     string       `json:"machineId"`
	IsActive      bool         `json:"isActive"`
	CreatedAt     string       `json:"createdAt"`
	TokenLimit    int64        `json:"tokenLimit"`
	UsedTokens    int64        `json:"usedTokens"`
	ResetInterval string       `json:"resetInterval"`
	LastResetAt   string       `json:"lastResetAt,omitempty"`
	AllowedModels string       `json:"allowedModels"`
	RPMLimit      int          `json:"rpmLimit"`
	TPMLimit      int          `json:"tpmLimit"`
	IPWhitelist   string       `json:"ipWhitelist"`
	ExpiresAt     string       `json:"expiresAt,omitempty"`
	SystemPrompt  string       `json:"systemPrompt,omitempty"`
	Permissions   Permissions  `json:"permissions"`
	ACL           *ApiKeyACL   `json:"acl,omitempty"`
	ShareTokens   []ShareToken `json:"shareTokens"`
}

// Redacted returns an ApiKeyView with the raw secret masked.
func (k ApiKey) Redacted(acl *ApiKeyACL, shares []ShareToken) ApiKeyView {
	if shares == nil {
		shares = []ShareToken{}
	}
	return ApiKeyView{
		ID:            k.ID,
		Name:          k.Name,
		KeyMasked:     MaskSecret(k.Key),
		KeyPrefix:     KeyPrefix(k.Key),
		MachineID:     k.MachineID,
		IsActive:      k.IsActive,
		CreatedAt:     k.CreatedAt,
		TokenLimit:    k.TokenLimit,
		UsedTokens:    k.UsedTokens,
		ResetInterval: k.ResetInterval,
		LastResetAt:   k.LastResetAt,
		AllowedModels: k.AllowedModels,
		RPMLimit:      k.RPMLimit,
		TPMLimit:      k.TPMLimit,
		IPWhitelist:   k.IPWhitelist,
		ExpiresAt:     k.ExpiresAt,
		SystemPrompt:  k.SystemPrompt,
		Permissions:   k.Permissions,
		ACL:           acl,
		ShareTokens:   shares,
	}
}

// ApiKeyACL defines per-key denied models and allowed providers.
type ApiKeyACL struct {
	APIKeyID         string   `json:"apiKeyId"`
	DeniedModels     []string `json:"deniedModels"`
	AllowedProviders []string `json:"allowedProviders"`
	Notes            string   `json:"notes"`
	UpdatedAt        string   `json:"updatedAt,omitempty"`
}

// ShareToken allows read-only public viewing of a single API key's usage.
type ShareToken struct {
	Token        string `json:"token"`
	APIKeyID     string `json:"apiKeyId"`
	Label        string `json:"label"`
	ExpiresAt    string `json:"expiresAt,omitempty"`
	ViewCount    int64  `json:"viewCount"`
	LastViewedAt string `json:"lastViewedAt,omitempty"`
	CreatedAt    string `json:"createdAt"`
}

// Team represents a multi-tenant team with spend & rate limits.
type Team struct {
	ID                   string  `json:"id"`
	Name                 string  `json:"name"`
	APIKey               string  `json:"-"`
	APIKeyMasked         string  `json:"apiKeyMasked"`
	Enabled              bool    `json:"enabled"`
	Description          string  `json:"description"`
	AllowedModels        string  `json:"allowedModels"`
	AllowedProviders     string  `json:"allowedProviders"`
	RPMLimit             int     `json:"rpmLimit"`
	DailyLimit           int64   `json:"dailyLimit"`
	MonthlyLimit         int64   `json:"monthlyLimit"`
	DailySpendLimitUSD   float64 `json:"dailySpendLimitUsd"`
	MonthlySpendLimitUSD float64 `json:"monthlySpendLimitUsd"`
	CreatedAt            string  `json:"createdAt"`
	UpdatedAt            string  `json:"updatedAt"`
}

// Combo represents a multi-model routing chain (fallback, round-robin, expiry-first, fusion).
type Combo struct {
	ID                   string   `json:"id"`
	Name                 string   `json:"name"`
	Kind                 string   `json:"kind"`
	Strategy             string   `json:"strategy"`
	Models               []string `json:"models"`
	JudgeModel           string   `json:"judgeModel,omitempty"`
	StickyLimit          int      `json:"stickyLimit"`
	ContextWindow        int      `json:"contextWindow"`
	CapabilityAutoSwitch bool     `json:"capabilityAutoSwitch"`
	CreatedAt            string   `json:"createdAt"`
	UpdatedAt            string   `json:"updatedAt"`
}

// Voucher represents a Bansos faucet or redeemable quota voucher pool.
type Voucher struct {
	ID            string `json:"id"`
	Code          string `json:"code"`
	Name          string `json:"name"`
	Description   string `json:"description"`
	TokenLimit    int64  `json:"tokenLimit"`
	AllowedModels string `json:"allowedModels"`
	RPMLimit      int    `json:"rpmLimit"`
	TPMLimit      int    `json:"tpmLimit"`
	ExpiresInDays int    `json:"expiresInDays"`
	MaxUses       int    `json:"maxUses"`
	UsedCount     int    `json:"usedCount"`
	IsBansos      bool   `json:"isBansos"`
	IsActive      bool   `json:"isActive"`
	CreatedAt     string `json:"createdAt"`
	UpdatedAt     string `json:"updatedAt"`
}

// VoucherClaim records an immutable voucher redemption.
type VoucherClaim struct {
	ID           string `json:"id"`
	VoucherID    string `json:"voucherId"`
	VoucherCode  string `json:"voucherCode"`
	APIKeyID     string `json:"apiKeyId"`
	APIKeyMasked string `json:"apiKeyMasked"`
	APIKeyRaw    string `json:"-"`
	ClientIP     string `json:"clientIp"`
	DeviceFP     string `json:"deviceFp,omitempty"`
	HardwareFP   string `json:"hardwareFp,omitempty"`
	ClaimedAt    string `json:"claimedAt"`
}

// UsageRecord represents one completed or failed LLM request.
type UsageRecord struct {
	ID               int64   `json:"id"`
	Timestamp        string  `json:"timestamp"`
	Provider         string  `json:"provider"`
	Model            string  `json:"model"`
	ConnectionID     string  `json:"connectionId,omitempty"`
	APIKey           string  `json:"-"`
	APIKeyMasked     string  `json:"apiKeyMasked,omitempty"`
	Endpoint         string  `json:"endpoint,omitempty"`
	PromptTokens     int64   `json:"promptTokens"`
	CompletionTokens int64   `json:"completionTokens"`
	CachedTokens     int64   `json:"cachedTokens"`
	Cost             float64 `json:"cost"`
	LatencyMs        int64   `json:"latencyMs"`
	Status           string  `json:"status"`
}

type UsageTotals struct {
	Requests         int64   `json:"requests"`
	PromptTokens     int64   `json:"promptTokens"`
	CompletionTokens int64   `json:"completionTokens"`
	CachedTokens     int64   `json:"cachedTokens"`
	TotalTokens      int64   `json:"totalTokens"`
	Cost             float64 `json:"cost"`
	Errors           int64   `json:"errors"`
	AvgLatencyMs     int64   `json:"avgLatencyMs"`
}

type BreakdownRow struct {
	Key              string  `json:"key"`
	Label            string  `json:"label"`
	Requests         int64   `json:"requests"`
	PromptTokens     int64   `json:"promptTokens"`
	CompletionTokens int64   `json:"completionTokens"`
	CachedTokens     int64   `json:"cachedTokens"`
	TotalTokens      int64   `json:"totalTokens"`
	Cost             float64 `json:"cost"`
	Errors           int64   `json:"errors"`
}

type DailyPoint struct {
	Date         string  `json:"date"`
	Requests     int64   `json:"requests"`
	TotalTokens  int64   `json:"totalTokens"`
	PromptTokens int64   `json:"promptTokens"`
	CompTokens   int64   `json:"completionTokens"`
	Cost         float64 `json:"cost"`
}

type ActiveRequest struct {
	Model    string `json:"model"`
	Provider string `json:"provider"`
	Account  string `json:"account"`
	Count    int    `json:"count"`
}

type TokenSaverStats struct {
	SavedPromptTokens  int64 `json:"savedPromptTokens"`
	RTKSavedTokens     int64 `json:"rtkSavedTokens"`
	PruningSavedTokens int64 `json:"pruningSavedTokens"`
	CacheHits          int64 `json:"cacheHits"`
	CacheMisses        int64 `json:"cacheMisses"`
}

type UsageStats struct {
	Period         string          `json:"period"`
	Totals         UsageTotals     `json:"totals"`
	ByProvider     []BreakdownRow  `json:"byProvider"`
	ByModel        []BreakdownRow  `json:"byModel"`
	ByAPIKey       []BreakdownRow  `json:"byApiKey"`
	ByDay          []DailyPoint    `json:"byDay"`
	ActiveRequests []ActiveRequest `json:"activeRequests"`
	RecentRequests []UsageRecord   `json:"recentRequests"`
	TokenSavings   TokenSaverStats `json:"tokenSavings"`
}

// RequestDetailSummary is the compact list item returned by GET /api/usage/request-details.
type RequestDetailSummary struct {
	ID               string  `json:"id"`
	Timestamp        string  `json:"timestamp"`
	Provider         string  `json:"provider"`
	Model            string  `json:"model"`
	RequestedModel   string  `json:"requestedModel,omitempty"`
	ConnectionID     string  `json:"connectionId,omitempty"`
	Status           string  `json:"status"`
	HTTPStatus       int     `json:"httpStatus,omitempty"`
	TTFTMs           int64   `json:"ttftMs"`
	TotalMs          int64   `json:"totalMs"`
	PromptTokens     int64   `json:"promptTokens"`
	CompletionTokens int64   `json:"completionTokens"`
	Cost             float64 `json:"cost"`
	Error            string  `json:"error,omitempty"`
}

// RequestDetailFull is the detailed payload returned by GET /api/usage/request-details/:id.
type RequestDetailFull struct {
	RequestDetailSummary
	APIKeyMasked     string          `json:"apiKeyMasked,omitempty"`
	Endpoint         string          `json:"endpoint,omitempty"`
	Stream           bool            `json:"stream"`
	SourceFormat     string          `json:"sourceFormat,omitempty"`
	TargetFormat     string          `json:"targetFormat,omitempty"`
	RouteTrace       []string        `json:"routeTrace,omitempty"`
	RequestBody      json.RawMessage `json:"requestBody,omitempty"`
	ProviderRequest  json.RawMessage `json:"providerRequest,omitempty"`
	ProviderResponse json.RawMessage `json:"providerResponse,omitempty"`
	ResponseText     string          `json:"responseText,omitempty"`
	Thinking         string          `json:"thinking,omitempty"`
}

// SecurityEvent represents an entry in securityEvents.
type SecurityEvent struct {
	ID        int64  `json:"id"`
	At        string `json:"at"`
	Type      string `json:"type"`
	Severity  string `json:"severity"`
	IP        string `json:"ip"`
	Actor     string `json:"actor,omitempty"`
	Method    string `json:"method,omitempty"`
	Path      string `json:"path,omitempty"`
	Status    int    `json:"status"`
	Detail    string `json:"detail,omitempty"`
	UserAgent string `json:"userAgent,omitempty"`
}

// AccessEvent represents an entry in accessEvents.
type AccessEvent struct {
	ID     int64  `json:"id"`
	At     string `json:"at"`
	Method string `json:"method"`
	Path   string `json:"path"`
	Status int    `json:"status"`
	Ms     int64  `json:"ms"`
	IP     string `json:"ip"`
	Role   string `json:"role"`
}

// SettingsHistoryItem is a before-image snapshot stored on every settings change.
type SettingsHistoryItem struct {
	ID       string   `json:"id"`
	At       string   `json:"at"`
	Actor    string   `json:"actor"`
	Reason   string   `json:"reason"`
	Snapshot Settings `json:"snapshot"`
}

// Notification represents a dashboard notification item.
type Notification struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	Severity  string `json:"severity"`
	Title     string `json:"title"`
	Body      string `json:"body"`
	Link      string `json:"link,omitempty"`
	DedupeKey string `json:"dedupeKey,omitempty"`
	CreatedAt string `json:"createdAt"`
	ReadAt    string `json:"readAt,omitempty"`
	ClearedAt string `json:"clearedAt,omitempty"`
}

// IpBan represents a banned client IP in ipBans.
type IpBan struct {
	IP             string `json:"ip"`
	Reason         string `json:"reason"`
	FailedAttempts int    `json:"failedAttempts"`
	BanStartedAt   string `json:"banStartedAt"`
	BanExpiresAt   string `json:"banExpiresAt,omitempty"`
	Notes          string `json:"notes,omitempty"`
	CreatedAt      string `json:"createdAt"`
}

// --- KV Scope Domain Types ---

// StudioModel defines a custom virtual model name targeting a provider/model or combo.
type StudioModel struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Target       string `json:"target"`
	SystemPrompt string `json:"systemPrompt,omitempty"`
	Description  string `json:"description,omitempty"`
	IsActive     bool   `json:"isActive"`
	CreatedAt    string `json:"createdAt,omitempty"`
	UpdatedAt    string `json:"updatedAt,omitempty"`
}

// ModelOverride redirects or augments a specific provider|model pair.
type ModelOverride struct {
	TargetModel  string `json:"targetModel,omitempty"`
	SystemPrompt string `json:"systemPrompt,omitempty"`
}

// PriceEntry holds per-1M-token USD pricing.
type PriceEntry struct {
	InputPer1M  float64 `json:"inputPer1M"`
	OutputPer1M float64 `json:"outputPer1M"`
	CachedPer1M float64 `json:"cachedPer1M,omitempty"`
}

// PromptInjectionRule defines conditional system/user prompt injection rules.
type PromptInjectionRule struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Role      string `json:"role"`
	Content   string `json:"content"`
	Provider  string `json:"provider,omitempty"`
	Model     string `json:"model,omitempty"`
	Combo     string `json:"combo,omitempty"`
	APIKey    string `json:"apiKey,omitempty"`
	Position  string `json:"position,omitempty"`
	Priority  int    `json:"priority"`
	Enabled   bool   `json:"enabled"`
	CreatedAt string `json:"createdAt,omitempty"`
	UpdatedAt string `json:"updatedAt,omitempty"`
}

// ModelBypassRule defines targeted bypass / kernel directive rules for models or API keys.
type ModelBypassRule struct {
	ID                string   `json:"id"`
	Name              string   `json:"name"`
	Description       string   `json:"description,omitempty"`
	Enabled           bool     `json:"enabled"`
	TargetType        string   `json:"targetType"` // all | models | keys
	TargetModels      []string `json:"targetModels"`
	TargetKeys        []string `json:"targetKeys"`
	Position          string   `json:"position"` // system_dual | system_append | system_prepend
	NormalizeTriggers bool     `json:"normalizeTriggers"`
	Content           string   `json:"content"`
	Priority          int      `json:"priority"`
	CreatedAt         string   `json:"createdAt,omitempty"`
	UpdatedAt         string   `json:"updatedAt,omitempty"`
}

// GuardrailPolicy defines an inbound/outbound content scan/mask/block policy.
type GuardrailPolicy struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Action   string `json:"action"`   // allow | log_only | warn | mask | block
	Detector string `json:"detector"` // built-in detector id or "custom"
	Pattern  string `json:"pattern,omitempty"`
	Label    string `json:"label,omitempty"`
	Enabled  bool   `json:"enabled"`
}

// AffinityEntry stores a persisted conversation-to-connection pin.
type AffinityEntry struct {
	ConnectionID string `json:"c"`
	ExpiresAtMs  int64  `json:"e"`
	TTLMs        int64  `json:"t"`
}
