package oauth

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"runtime"
	"strings"
	"time"

	"nexroute/internal/storage"
)

type ProviderSpec struct {
	ID              string
	FlowType        string
	FixedPort       int
	CallbackPath    string
	PKCEBytes       int
	UsePKCEOnDevice bool
	ClientID        string
	ClientSecret    string
	AuthorizeURL    string
	DeviceCodeURL   string
	TokenURL        string
	RefreshURL      string
	UserInfoURL     string
	Scope           string
	Audience        string
}

func envOrDefault(envKey, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(envKey)); v != "" {
		return v
	}
	return fallback
}

func NormalizeProviderName(name string) string {
	n := strings.ToLower(strings.TrimSpace(name))
	if n == "kimi-coding" {
		return "kimi"
	}
	return n
}

func GetProviderSpec(name string) (ProviderSpec, bool) {
	id := NormalizeProviderName(name)
	spec, ok := providerSpecs[id]
	return spec, ok
}

func SupportedProviders() []string {
	out := make([]string, 0, len(providerSpecs))
	for k := range providerSpecs {
		out = append(out, k)
	}
	return out
}

var providerSpecs = map[string]ProviderSpec{
	"claude": {
		ID:           "claude",
		FlowType:     FlowAuthorizationCodePKCE,
		CallbackPath: "/callback",
		ClientID:     "9d1c250a-e61b-44d9-88ed-5944d1962f5e",
		AuthorizeURL: "https://claude.ai/oauth/authorize",
		TokenURL:     "https://api.anthropic.com/v1/oauth/token",
		RefreshURL:   "https://api.anthropic.com/v1/oauth/token",
		Scope:        "org:create_api_key user:profile user:inference",
	},
	"codex": {
		ID:           "codex",
		FlowType:     FlowAuthorizationCodePKCE,
		FixedPort:    1455,
		CallbackPath: "/auth/callback",
		ClientID:     "app_EMoamEEZ73f0CkXaXp7hrann",
		AuthorizeURL: "https://auth.openai.com/oauth/authorize",
		TokenURL:     "https://auth.openai.com/oauth/token",
		RefreshURL:   "https://auth.openai.com/oauth/token",
		Scope:        "openid profile email offline_access",
	},
	"antigravity": {
		ID:           "antigravity",
		FlowType:     FlowAuthorizationCode,
		CallbackPath: "/callback",
		ClientID:     envOrDefault("ANTIGRAVITY_OAUTH_CLIENT_ID", ""),
		ClientSecret: envOrDefault("ANTIGRAVITY_OAUTH_CLIENT_SECRET", ""),
		AuthorizeURL: "https://accounts.google.com/o/oauth2/v2/auth",
		TokenURL:     "https://oauth2.googleapis.com/token",
		RefreshURL:   "https://oauth2.googleapis.com/token",
		UserInfoURL:  "https://www.googleapis.com/oauth2/v1/userinfo",
		Scope:        "https://www.googleapis.com/auth/cloud-platform https://www.googleapis.com/auth/userinfo.email https://www.googleapis.com/auth/userinfo.profile https://www.googleapis.com/auth/cclog https://www.googleapis.com/auth/experimentsandconfigs",
	},
	"gemini-cli": {
		ID:           "gemini-cli",
		FlowType:     FlowAuthorizationCode,
		CallbackPath: "/callback",
		ClientID:     envOrDefault("GOOGLE_OAUTH_CLIENT_ID", ""),
		ClientSecret: envOrDefault("GOOGLE_OAUTH_CLIENT_SECRET", ""),
		AuthorizeURL: "https://accounts.google.com/o/oauth2/v2/auth",
		TokenURL:     "https://oauth2.googleapis.com/token",
		RefreshURL:   "https://oauth2.googleapis.com/token",
		UserInfoURL:  "https://www.googleapis.com/oauth2/v1/userinfo",
		Scope:        "https://www.googleapis.com/auth/cloud-platform https://www.googleapis.com/auth/userinfo.email https://www.googleapis.com/auth/userinfo.profile",
	},
	"cline": {
		ID:           "cline",
		FlowType:     FlowAuthorizationCode,
		CallbackPath: "/callback",
		AuthorizeURL: "https://api.cline.bot/api/v1/auth/authorize",
		TokenURL:     "https://api.cline.bot/api/v1/auth/token",
		RefreshURL:   "https://api.cline.bot/api/v1/auth/refresh",
	},
	"clinepass": {
		ID:           "clinepass",
		FlowType:     FlowAuthorizationCode,
		CallbackPath: "/callback",
		AuthorizeURL: "https://api.cline.bot/api/v1/auth/authorize",
		TokenURL:     "https://api.cline.bot/api/v1/auth/token",
		RefreshURL:   "https://api.cline.bot/api/v1/auth/refresh",
	},
	"gitlab": {
		ID:           "gitlab",
		FlowType:     FlowAuthorizationCodePKCE,
		CallbackPath: "/callback",
		AuthorizeURL: "https://gitlab.com",
		Scope:        "api read_user",
	},
	"iflow": {
		ID:           "iflow",
		FlowType:     FlowAuthorizationCode,
		CallbackPath: "/callback",
		ClientID:     "10009311001",
		ClientSecret: "4Z3YjXycVsQvyGF1etiNlIBB4RsqSDtW",
		AuthorizeURL: "https://iflow.cn/oauth",
		TokenURL:     "https://iflow.cn/oauth/token",
		RefreshURL:   "https://iflow.cn/oauth/token",
		UserInfoURL:  "https://iflow.cn/api/oauth/getUserInfo",
	},
	"jetbrains": {
		ID:           "jetbrains",
		FlowType:     FlowAuthorizationCodePKCE,
		FixedPort:    62345,
		CallbackPath: "/",
		ClientID:     "junie-cli",
		AuthorizeURL: "https://junie.jetbrains.com/cli-auth",
		TokenURL:     "https://oauth.account.jetbrains.com/oauth2/token",
		RefreshURL:   "https://oauth.account.jetbrains.com/oauth2/token",
		Scope:        "offline_access openid jb-authn-service",
	},
	"kimchi": {
		ID:           "kimchi",
		FlowType:     FlowBrowserToken,
		CallbackPath: "/callback",
		AuthorizeURL: "https://app.kimchi.dev",
		UserInfoURL:  "https://app.kimchi.dev/api/v1/me",
	},
	"xai": {
		ID:           "xai",
		FlowType:     FlowAuthorizationCodePKCE,
		FixedPort:    56121,
		CallbackPath: "/callback",
		PKCEBytes:    96,
		ClientID:     "b1a00492-073a-47ea-816f-4c329264a828",
		AuthorizeURL: "https://auth.x.ai/oauth2/authorize",
		TokenURL:     "https://auth.x.ai/oauth2/token",
		RefreshURL:   "https://auth.x.ai/oauth2/token",
		Scope:        "openid profile email offline_access grok-cli:access api:access",
	},
	"trae": {
		ID:           "trae",
		FlowType:     FlowAuthorizationCode,
		CallbackPath: "/callback",
		ClientID:     "ono9krqynydwx5",
		ClientSecret: "-",
	},
	"windsurf": {
		ID:           "windsurf",
		FlowType:     FlowAuthorizationCode,
		CallbackPath: "/windsurf-auth-callback",
		ClientID:     "3GUryQ7ldAeKEuD2obYnppsnmj58eP5u",
		AuthorizeURL: "https://www.windsurf.com/windsurf/signin",
	},
	"zed": {
		ID:           "zed",
		FlowType:     FlowAuthorizationCode,
		CallbackPath: "/",
		AuthorizeURL: "https://zed.dev/native_app_signin",
	},
	"aws-quick": {
		ID:           "aws-quick",
		FlowType:     FlowAuthorizationCode,
		CallbackPath: "/",
		AuthorizeURL: "https://quick.aws.com/sn",
	},
	"xiaomi-mimo": {
		ID:           "xiaomi-mimo",
		FlowType:     FlowAuthorizationCode,
		CallbackPath: "/",
		AuthorizeURL: "https://platform.xiaomimimo.com/authorize",
	},
	"github": {
		ID:            "github",
		FlowType:      FlowDeviceCode,
		ClientID:      "Iv1.b507a08c87ecfe98",
		DeviceCodeURL: "https://github.com/login/device/code",
		TokenURL:      "https://github.com/login/oauth/access_token",
		RefreshURL:    "https://github.com/login/oauth/access_token",
		UserInfoURL:   "https://api.github.com/user",
		Scope:         "read:user",
	},
	"freepi": {
		ID:            "freepi",
		FlowType:      FlowDeviceCode,
		DeviceCodeURL: "https://api.freepi.ai/auth/github/device",
		TokenURL:      "https://api.freepi.ai/auth/token",
		UserInfoURL:   "https://api.freepi.ai/me/stats",
	},
	"kimi": {
		ID:            "kimi",
		FlowType:      FlowDeviceCode,
		ClientID:      envOrDefault("KIMI_OAUTH_CLIENT_ID", "17e5f671-d194-4dfb-9706-5516cb48c098"),
		DeviceCodeURL: "https://auth.kimi.com/api/oauth/device_authorization",
		TokenURL:      "https://auth.kimi.com/api/oauth/token",
		RefreshURL:    "https://auth.kimi.com/api/oauth/token",
		AuthorizeURL:  "https://www.kimi.com/code/authorize_device",
	},
	"kilocode": {
		ID:            "kilocode",
		FlowType:      FlowDeviceCode,
		DeviceCodeURL: "https://api.kilo.ai/api/device-auth/codes",
		TokenURL:      "https://api.kilo.ai/api/device-auth/codes",
		UserInfoURL:   "https://api.kilo.ai/api/profile",
	},
	"codebuddy-cn": {
		ID:            "codebuddy-cn",
		FlowType:      FlowDeviceCode,
		DeviceCodeURL: "https://copilot.tencent.com/v2/plugin/auth/state",
		TokenURL:      "https://copilot.tencent.com/v2/plugin/auth/token",
		RefreshURL:    "https://copilot.tencent.com/v2/plugin/auth/token/refresh",
	},
	"codebuddy-intl": {
		ID:            "codebuddy-intl",
		FlowType:      FlowDeviceCode,
		DeviceCodeURL: "https://www.codebuddy.ai/v2/plugin/auth/state",
		TokenURL:      "https://www.codebuddy.ai/v2/plugin/auth/token",
		RefreshURL:    "https://www.codebuddy.ai/v2/plugin/auth/token/refresh",
	},
	"qoder": {
		ID:              "qoder",
		FlowType:        FlowDeviceCode,
		UsePKCEOnDevice: true,
		AuthorizeURL:    "https://qoder.com/device/selectAccounts",
		DeviceCodeURL:   "https://openapi.qoder.sh/api/v1/deviceToken/poll",
		UserInfoURL:     "https://openapi.qoder.sh/api/v1/userinfo",
	},
	"qoder-cn": {
		ID:              "qoder-cn",
		FlowType:        FlowDeviceCode,
		UsePKCEOnDevice: true,
		AuthorizeURL:    "https://qoder.com.cn/device/selectAccounts",
		DeviceCodeURL:   "https://openapi.qoder.com.cn/api/v1/deviceToken/poll",
		UserInfoURL:     "https://openapi.qoder.com.cn/api/v1/userinfo",
	},
	"grok-cli": {
		ID:            "grok-cli",
		FlowType:      FlowDeviceCode,
		ClientID:      "b1a00492-073a-47ea-816f-4c329264a828",
		DeviceCodeURL: "https://auth.x.ai/oauth2/device/code",
		TokenURL:      "https://auth.x.ai/oauth2/token",
		RefreshURL:    "https://auth.x.ai/oauth2/token",
		Scope:         "openid profile email offline_access grok-cli:access api:access conversations:read conversations:write",
	},
	"muse": {
		ID:            "muse",
		FlowType:      FlowDeviceCode,
		ClientID:      "1031625952748946",
		DeviceCodeURL: "https://auth.meta.com/oidc/device/authorization/",
		TokenURL:      "https://auth.meta.com/oidc/device/token/",
	},
	"nous": {
		ID:            "nous",
		FlowType:      FlowDeviceCode,
		ClientID:      "hermes-cli",
		DeviceCodeURL: "https://portal.nousresearch.com/api/oauth/device/code",
		TokenURL:      "https://portal.nousresearch.com/api/oauth/token",
		RefreshURL:    "https://portal.nousresearch.com/api/oauth/token",
		Scope:         "inference:invoke inference:mint_agent_key",
	},
	"glm": {
		ID:            "glm",
		FlowType:      FlowDeviceCode,
		DeviceCodeURL: "https://zcode.z.ai/api/v1/oauth/cli/init",
		TokenURL:      "https://zcode.z.ai/api/v1/oauth/cli/poll",
	},
	"zcode": {
		ID:            "zcode",
		FlowType:      FlowDeviceCode,
		DeviceCodeURL: "https://zcode.z.ai/api/v1/oauth/cli/init",
		TokenURL:      "https://zcode.z.ai/api/v1/oauth/cli/poll",
	},
	"minimax-code": {
		ID:              "minimax-code",
		FlowType:        FlowDeviceCode,
		UsePKCEOnDevice: true,
		ClientID:        "mcode-public",
		DeviceCodeURL:   "https://account.minimax.cn/oauth2/device/code",
		TokenURL:        "https://account.minimax.cn/oauth2/token",
		RefreshURL:      "https://account.minimax.cn/oauth2/token",
		Scope:           "agent.default",
		Audience:        "agent-backend",
	},
	"minimax-code-global": {
		ID:              "minimax-code-global",
		FlowType:        FlowDeviceCode,
		UsePKCEOnDevice: true,
		ClientID:        "mcode-public",
		DeviceCodeURL:   "https://account.minimax.io/oauth2/device/code",
		TokenURL:        "https://account.minimax.io/oauth2/token",
		RefreshURL:      "https://account.minimax.io/oauth2/token",
		Scope:           "agent.default",
		Audience:        "agent-backend",
	},
	"kiro": {
		ID:       "kiro",
		FlowType: FlowDeviceCode,
	},
	"cursor": {
		ID:       "cursor",
		FlowType: FlowImportToken,
	},
}

func GenerateAuthData(ctx context.Context, providerName, redirectURI string, meta map[string]string) (*AuthData, error) {
	spec, ok := GetProviderSpec(providerName)
	if !ok {
		return nil, fmt.Errorf("provider %q does not support OAuth authentication", providerName)
	}
	codeVerifier, codeChallenge, state, err := GeneratePKCE(spec.PKCEBytes)
	if err != nil {
		return nil, err
	}
	out := &AuthData{
		State:         state,
		CodeVerifier:  codeVerifier,
		CodeChallenge: codeChallenge,
		RedirectURI:   redirectURI,
		FlowType:      spec.FlowType,
		FixedPort:     spec.FixedPort,
		CallbackPath:  spec.CallbackPath,
	}
	if spec.FlowType == FlowDeviceCode {
		return out, nil
	}

	switch spec.ID {
	case "claude":
		q := url.Values{}
		q.Set("code", "true")
		q.Set("client_id", spec.ClientID)
		q.Set("response_type", "code")
		q.Set("redirect_uri", redirectURI)
		q.Set("scope", spec.Scope)
		q.Set("code_challenge", codeChallenge)
		q.Set("code_challenge_method", "S256")
		q.Set("state", state)
		out.AuthURL = spec.AuthorizeURL + "?" + q.Encode()
	case "codex":
		q := url.Values{}
		q.Set("response_type", "code")
		q.Set("client_id", spec.ClientID)
		q.Set("redirect_uri", redirectURI)
		q.Set("scope", spec.Scope)
		q.Set("code_challenge", codeChallenge)
		q.Set("code_challenge_method", "S256")
		q.Set("id_token_add_organizations", "true")
		q.Set("codex_cli_simplified_flow", "true")
		q.Set("originator", "codex_cli_rs")
		q.Set("state", state)
		out.AuthURL = spec.AuthorizeURL + "?" + q.Encode()
	case "antigravity", "gemini-cli":
		q := url.Values{}
		q.Set("client_id", spec.ClientID)
		q.Set("response_type", "code")
		q.Set("redirect_uri", redirectURI)
		q.Set("scope", spec.Scope)
		q.Set("state", state)
		q.Set("access_type", "offline")
		q.Set("prompt", "consent")
		out.AuthURL = spec.AuthorizeURL + "?" + q.Encode()
	case "cline", "clinepass":
		q := url.Values{}
		q.Set("client_type", "extension")
		q.Set("callback_url", redirectURI)
		q.Set("redirect_uri", redirectURI)
		out.AuthURL = spec.AuthorizeURL + "?" + q.Encode()
	case "gitlab":
		baseURL := strings.TrimRight(strings.TrimSpace(meta["baseUrl"]), "/")
		if baseURL == "" {
			baseURL = spec.AuthorizeURL
		}
		q := url.Values{}
		q.Set("client_id", strings.TrimSpace(meta["clientId"]))
		q.Set("redirect_uri", redirectURI)
		q.Set("response_type", "code")
		q.Set("state", state)
		q.Set("scope", spec.Scope)
		q.Set("code_challenge", codeChallenge)
		q.Set("code_challenge_method", "S256")
		out.AuthURL = baseURL + "/oauth/authorize?" + q.Encode()
	case "iflow":
		q := url.Values{}
		q.Set("loginMethod", "phone")
		q.Set("type", "phone")
		q.Set("redirect", redirectURI)
		q.Set("state", state)
		q.Set("client_id", spec.ClientID)
		out.AuthURL = spec.AuthorizeURL + "?" + q.Encode()
	case "jetbrains":
		validRedirect := redirectURI
		if !strings.Contains(validRedirect, "localhost:62345") {
			validRedirect = "http://localhost:62345"
		}
		q := url.Values{}
		q.Set("response_type", "code")
		q.Set("client_id", spec.ClientID)
		q.Set("redirect_uri", validRedirect)
		q.Set("scope", spec.Scope)
		q.Set("code_challenge", codeChallenge)
		q.Set("code_challenge_method", "S256")
		q.Set("state", state)
		out.RedirectURI = validRedirect
		out.AuthURL = spec.AuthorizeURL + "?" + q.Encode()
	case "kimchi":
		q := url.Values{}
		q.Set("callback", redirectURI)
		q.Set("state", state)
		out.AuthURL = spec.AuthorizeURL + "/cli-auth?" + q.Encode()
	case "xai":
		authURL, _ := discoverXaiAuthorizeURL(ctx, spec.AuthorizeURL)
		nonce := RandomHex(16)
		q := url.Values{}
		q.Set("response_type", "code")
		q.Set("client_id", spec.ClientID)
		q.Set("redirect_uri", redirectURI)
		q.Set("scope", spec.Scope)
		q.Set("code_challenge", codeChallenge)
		q.Set("code_challenge_method", "S256")
		q.Set("state", state)
		q.Set("nonce", nonce)
		q.Set("plan", "generic")
		q.Set("referrer", "cli-proxy-api")
		out.AuthURL = authURL + "?" + q.Encode()
	case "trae":
		traceID := RandomUUID()
		loginHost, err := fetchTraeLoginGuidance(ctx, traceID)
		if err != nil {
			return nil, err
		}
		out.State = traceID
		out.AuthURL = buildTraeVerificationURL(loginHost, traceID, redirectURI)
	case "windsurf":
		q := url.Values{}
		q.Set("response_type", "token")
		q.Set("client_id", spec.ClientID)
		q.Set("redirect_uri", redirectURI)
		q.Set("state", state)
		q.Set("prompt", "login")
		q.Set("redirect_parameters_type", "query")
		q.Set("workflow", "onboarding")
		out.AuthURL = spec.AuthorizeURL + "?" + q.Encode()
	case "zed":
		port := 58443
		if u, err := url.Parse(redirectURI); err == nil && u.Port() != "" {
			_, _ = fmt.Sscanf(u.Port(), "%d", &port)
		}
		zedData, err := createZedNativeAuthData(port, meta["systemId"])
		if err != nil {
			return nil, err
		}
		out.AuthURL = zedData.AuthURL
		out.CodeVerifier = zedData.PrivateKeyVerifier
		out.SystemID = zedData.SystemID
	}

	out.AuthorizeURL = out.AuthURL
	return out, nil
}

func ExchangeTokens(ctx context.Context, providerName, code, redirectURI, codeVerifier, state string, meta map[string]string) (*TokenResult, error) {
	spec, ok := GetProviderSpec(providerName)
	if !ok {
		return nil, fmt.Errorf("unknown OAuth provider: %s", providerName)
	}
	switch spec.ID {
	case "claude":
		return exchangeClaude(ctx, spec, code, redirectURI, codeVerifier, state)
	case "codex":
		return exchangeCodex(ctx, spec, code, redirectURI, codeVerifier)
	case "antigravity":
		return exchangeAntigravity(ctx, spec, code, redirectURI)
	case "gemini-cli":
		return exchangeGeminiCLI(ctx, spec, code, redirectURI)
	case "cline", "clinepass":
		return exchangeCline(ctx, spec, code, redirectURI)
	case "gitlab":
		return exchangeGitLab(ctx, spec, code, redirectURI, codeVerifier, meta)
	case "iflow":
		return exchangeIFlow(ctx, spec, code, redirectURI)
	case "jetbrains":
		return exchangeJetBrains(ctx, spec, code, redirectURI, codeVerifier)
	case "kimchi":
		return exchangeKimchi(ctx, spec, code)
	case "xai":
		return exchangeXAI(ctx, spec, code, redirectURI, codeVerifier)
	case "trae":
		return exchangeTrae(ctx, code)
	case "windsurf":
		return exchangeWindsurf(ctx, code, state)
	case "zed":
		return exchangeZed(ctx, code, codeVerifier, meta["systemId"])
	default:
		return nil, fmt.Errorf("provider %q does not support code exchange", spec.ID)
	}
}

func RequestDeviceCode(ctx context.Context, providerName, codeChallenge string, opts map[string]string) (*DeviceCodeData, error) {
	spec, ok := GetProviderSpec(providerName)
	if !ok || spec.FlowType != FlowDeviceCode {
		return nil, fmt.Errorf("provider %q does not support device code flow", providerName)
	}
	switch spec.ID {
	case "github":
		return requestGitHubDeviceCode(ctx, spec)
	case "freepi":
		return requestFreePIDeviceCode(ctx, spec)
	case "kimi":
		return requestKimiDeviceCode(ctx, spec)
	case "kilocode":
		return requestKiloDeviceCode(ctx, spec)
	case "codebuddy-cn":
		return requestCodeBuddyDeviceCode(ctx, spec, "CLI", "copilot.tencent.com")
	case "codebuddy-intl":
		return requestCodeBuddyDeviceCode(ctx, spec, "ide", "www.codebuddy.ai")
	case "qoder", "qoder-cn":
		return requestQoderDeviceCode(ctx, spec)
	case "grok-cli":
		return requestGrokCLIDeviceCode(ctx, spec)
	case "muse":
		return requestMuseDeviceCode(ctx, spec)
	case "nous":
		return requestNousDeviceCode(ctx, spec)
	case "glm", "zcode":
		return requestZCodeDeviceCode(ctx, spec, spec.ID)
	case "minimax-code", "minimax-code-global":
		return requestMiniMaxDeviceCode(ctx, spec, codeChallenge)
	case "kiro":
		return requestKiroDeviceCode(ctx, opts)
	default:
		return nil, fmt.Errorf("device code flow not implemented for %s", spec.ID)
	}
}

func PollForToken(ctx context.Context, providerName, deviceCode, codeVerifier string, extra map[string]any) (*PollResult, error) {
	spec, ok := GetProviderSpec(providerName)
	if !ok || spec.FlowType != FlowDeviceCode {
		return nil, fmt.Errorf("provider %q does not support device code polling", providerName)
	}
	switch spec.ID {
	case "github":
		return pollGitHubToken(ctx, spec, deviceCode)
	case "freepi":
		return pollFreePIToken(ctx, spec, deviceCode)
	case "kimi":
		return pollKimiToken(ctx, spec, deviceCode, extra)
	case "kilocode":
		return pollKiloToken(ctx, spec, deviceCode)
	case "codebuddy-cn":
		return pollCodeBuddyToken(ctx, spec, deviceCode, "CLI", "copilot.tencent.com")
	case "codebuddy-intl":
		return pollCodeBuddyToken(ctx, spec, deviceCode, "ide", "www.codebuddy.ai")
	case "qoder", "qoder-cn":
		return pollQoderToken(ctx, spec, deviceCode, codeVerifier, extra)
	case "grok-cli":
		return pollGrokCLIToken(ctx, spec, deviceCode)
	case "muse":
		return pollMuseToken(ctx, spec, deviceCode)
	case "nous":
		return pollNousToken(ctx, spec, deviceCode)
	case "glm", "zcode":
		return pollZCodeToken(ctx, spec, spec.ID, deviceCode, extra)
	case "minimax-code", "minimax-code-global":
		return pollMiniMaxToken(ctx, spec, deviceCode, codeVerifier, extra)
	case "kiro":
		return pollKiroToken(ctx, deviceCode, extra)
	default:
		return nil, fmt.Errorf("device code poll not implemented for %s", spec.ID)
	}
}

// RefreshConnectionToken refreshes an expiring OAuth connection using its refreshToken.
func RefreshConnectionToken(ctx context.Context, conn storage.ProviderConnection) (*TokenResult, error) {
	if strings.TrimSpace(conn.RefreshToken) == "" {
		return nil, fmt.Errorf("connection %s has no refresh token", conn.ID)
	}
	spec, ok := GetProviderSpec(conn.Provider)
	if !ok {
		return nil, fmt.Errorf("no OAuth refresh config for provider %s", conn.Provider)
	}
	switch spec.ID {
	case "claude":
		status, data, raw, err := doJSONRequest(ctx, http.MethodPost, spec.RefreshURL, nil, map[string]any{
			"grant_type":    "refresh_token",
			"refresh_token": conn.RefreshToken,
			"client_id":     spec.ClientID,
		}, 20*time.Second)
		if err != nil {
			return nil, err
		}
		if status < 200 || status >= 300 || strVal(data["access_token"]) == "" {
			return nil, fmt.Errorf("claude refresh failed (%d): %s", status, raw)
		}
		return &TokenResult{
			AccessToken:  strVal(data["access_token"]),
			RefreshToken: firstNonEmpty(strVal(data["refresh_token"]), conn.RefreshToken),
			ExpiresIn:    intVal(data["expires_in"]),
		}, nil
	case "cline", "clinepass":
		status, data, raw, err := doJSONRequest(ctx, http.MethodPost, spec.RefreshURL, nil, map[string]any{
			"refreshToken": conn.RefreshToken,
			"grantType":    "refresh_token",
			"clientType":   "extension",
		}, 20*time.Second)
		if err != nil {
			return nil, err
		}
		if status < 200 || status >= 300 {
			return nil, fmt.Errorf("cline refresh failed (%d): %s", status, raw)
		}
		inner := data
		if d, ok := data["data"].(map[string]any); ok {
			inner = d
		}
		tok := strVal(inner["accessToken"])
		if tok == "" {
			return nil, fmt.Errorf("cline refresh returned no accessToken")
		}
		return &TokenResult{
			AccessToken:  tok,
			RefreshToken: firstNonEmpty(strVal(inner["refreshToken"]), conn.RefreshToken),
			ExpiresIn:    firstPositive(intVal(inner["expiresIn"]), intVal(inner["expires_in"]), 3600),
		}, nil
	case "kiro":
		return refreshKiroToken(ctx, conn.RefreshToken, conn.ProviderSpecificData)
	case "trae":
		return exchangeTraeRefresh(ctx, conn.RefreshToken)
	case "iflow":
		basic := base64.StdEncoding.EncodeToString([]byte(spec.ClientID + ":" + spec.ClientSecret))
		return refreshStandardForm(ctx, spec.RefreshURL, spec.ClientID, spec.ClientSecret, conn.RefreshToken, map[string]string{
			"Authorization": "Basic " + basic,
		})
	case "kimi":
		deviceID := strVal(conn.ProviderSpecificData["deviceId"])
		return refreshStandardForm(ctx, spec.RefreshURL, spec.ClientID, "", conn.RefreshToken, buildKimiHeaders(deviceID))
	case "gitlab":
		baseURL := firstNonEmpty(strVal(conn.ProviderSpecificData["baseUrl"]), "https://gitlab.com")
		clientID := strVal(conn.ProviderSpecificData["clientId"])
		return refreshStandardForm(ctx, strings.TrimRight(baseURL, "/")+"/oauth/token", clientID, "", conn.RefreshToken, nil)
	case "aws-quick":
		return refreshAWSQuickToken(ctx, conn.RefreshToken, conn.ProviderSpecificData)
	case "antigravity", "gemini-cli", "codex", "github", "grok-cli", "xai", "jetbrains", "nous", "minimax-code", "minimax-code-global":
		if spec.RefreshURL == "" {
			return nil, fmt.Errorf("no refresh url for %s", spec.ID)
		}
		return refreshStandardForm(ctx, spec.RefreshURL, spec.ClientID, spec.ClientSecret, conn.RefreshToken, nil)
	default:
		return nil, fmt.Errorf("refresh not supported for provider %s", spec.ID)
	}
}

func refreshStandardForm(ctx context.Context, refreshURL, clientID, clientSecret, refreshToken string, extraHeaders map[string]string) (*TokenResult, error) {
	form := url.Values{}
	form.Set("grant_type", "refresh_token")
	form.Set("refresh_token", refreshToken)
	if clientID != "" {
		form.Set("client_id", clientID)
	}
	if clientSecret != "" {
		form.Set("client_secret", clientSecret)
	}
	status, data, raw, err := doFormPost(ctx, refreshURL, extraHeaders, form, 20*time.Second)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 || strVal(data["access_token"]) == "" {
		return nil, fmt.Errorf("refresh failed (%d): %s", status, raw)
	}
	return &TokenResult{
		AccessToken:  strVal(data["access_token"]),
		RefreshToken: firstNonEmpty(strVal(data["refresh_token"]), refreshToken),
		IDToken:      strVal(data["id_token"]),
		ExpiresIn:    firstPositive(intVal(data["expires_in"]), 3600),
	}, nil
}

func buildKimiHeaders(deviceID string) map[string]string {
	if strings.TrimSpace(deviceID) == "" {
		deviceID = fmt.Sprintf("kimi-%d", time.Now().UnixMilli())
	}
	osName := runtime.GOOS
	archName := runtime.GOARCH
	model := osName + " " + archName
	switch osName {
	case "darwin":
		model = "macOS " + archName
	case "windows":
		model = "Windows " + archName
	case "linux":
		model = "Linux " + archName
	}
	host, err := os.Hostname()
	if err != nil || strings.TrimSpace(host) == "" {
		host = "unknown"
	}
	return map[string]string{
		"X-Msh-Platform":     "nexroute",
		"X-Msh-Version":      "1.0.0",
		"X-Msh-Device-Name":  host,
		"X-Msh-Device-Model": model,
		"X-Msh-Device-Id":    strings.TrimSpace(deviceID),
	}
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func firstPositive(vals ...int) int {
	for _, v := range vals {
		if v > 0 {
			return v
		}
	}
	return 0
}
