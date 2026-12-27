package router

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/google/uuid"
	"golang.org/x/net/proxy"

	"nexroute/internal/catalog"
	"nexroute/internal/storage"
	"nexroute/internal/translator"
)

// TestDiagnosis classifies an upstream connection failure cleanly.
type TestDiagnosis struct {
	Type    string `json:"type"`
	Source  string `json:"source"`
	Code    int    `json:"code,omitempty"`
	Message string `json:"message,omitempty"`
}

// ProviderTestResult matches POST /api/providers/:id/test and test-batch.
type ProviderTestResult struct {
	OK          bool           `json:"ok"`
	Valid       bool           `json:"valid"`
	Status      int            `json:"status"`
	LatencyMs   int64          `json:"latencyMs"`
	Message     string         `json:"message"`
	Error       string         `json:"error,omitempty"`
	ModelsFound int            `json:"modelsFound,omitempty"`
	Diagnosis   *TestDiagnosis `json:"diagnosis,omitempty"`
	TestedAt    string         `json:"testedAt,omitempty"`
}

// ProxyTestResult matches POST /api/proxy-pools/:id/test.
type ProxyTestResult struct {
	OK        bool   `json:"ok"`
	LatencyMs int64  `json:"latencyMs"`
	Message   string `json:"message"`
}

func (e *Engine) resolveProxyURL(conn *storage.ProviderConnection, settings storage.Settings) (proxyURL string, noProxy string) {
	noProxy = settings.OutboundNoProxy
	if noProxy == "" && e.cfg != nil {
		noProxy = e.cfg.NoProxy
	}
	if conn != nil {
		if strings.TrimSpace(conn.ProxyURL) != "" {
			return strings.TrimSpace(conn.ProxyURL), noProxy
		}
		if strings.TrimSpace(conn.ProxyPoolID) != "" && e.db != nil {
			if pool, err := e.db.GetProxyPool(conn.ProxyPoolID); err == nil && pool != nil && pool.IsActive && strings.TrimSpace(pool.URL) != "" {
				return formatPoolProxyURL(*pool), mergeNoProxy(noProxy, pool.NoProxy)
			}
		}
		if strat, ok := settings.ProviderStrategies[conn.Provider]; ok && e.db != nil {
			if strings.TrimSpace(strat.ProxyPoolID) != "" {
				if pool, err := e.db.GetProxyPool(strat.ProxyPoolID); err == nil && pool != nil && pool.IsActive && strings.TrimSpace(pool.URL) != "" {
					return formatPoolProxyURL(*pool), mergeNoProxy(noProxy, pool.NoProxy)
				}
			}
			rot := strings.ToLower(strings.TrimSpace(strat.RotateStrategy))
			if rot == "round-robin" || rot == "random" {
				if pools, err := e.db.ListProxyPools(true); err == nil && len(pools) > 0 {
					var chosen storage.ProxyPool
					if rot == "random" {
						chosen = pools[rand.IntN(len(pools))]
					} else {
						idx := e.proxyRR.Add(1) - 1
						chosen = pools[int(idx%uint64(len(pools)))]
					}
					if strings.TrimSpace(chosen.URL) != "" {
						return formatPoolProxyURL(chosen), mergeNoProxy(noProxy, chosen.NoProxy)
					}
				}
			}
		}
	}
	if strings.TrimSpace(settings.OutboundProxy) != "" {
		return strings.TrimSpace(settings.OutboundProxy), noProxy
	}
	if e.cfg != nil && strings.TrimSpace(e.cfg.OutboundProxy) != "" {
		return strings.TrimSpace(e.cfg.OutboundProxy), noProxy
	}
	return "", noProxy
}

func buildHTTPClient(proxyRaw, noProxy string, timeout time.Duration) (*http.Client, error) {
	transport := &http.Transport{
		MaxIdleConns:          100,
		MaxIdleConnsPerHost:   20,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   15 * time.Second,
		ResponseHeaderTimeout: 0, // Allow slow TTFT / reasoning models
	}

	var rt http.RoundTripper = transport
	trimmedProxy := strings.TrimSpace(proxyRaw)
	if strings.HasPrefix(trimmedProxy, "relay+") {
		relayTargetStr := strings.TrimPrefix(trimmedProxy, "relay+")
		relayURL, err := url.Parse(relayTargetStr)
		if err != nil {
			return nil, fmt.Errorf("invalid relay url: %w", err)
		}
		rt = &relayRoundTripper{
			base:     transport,
			relayURL: relayURL,
			noProxy:  noProxy,
		}
	} else if trimmedProxy != "" {
		u, err := url.Parse(trimmedProxy)
		if err != nil {
			return nil, fmt.Errorf("invalid proxy url: %w", err)
		}
		scheme := strings.ToLower(u.Scheme)
		switch scheme {
		case "socks5", "socks5h":
			var auth *proxy.Auth
			if u.User != nil {
				pw, _ := u.User.Password()
				auth = &proxy.Auth{User: u.User.Username(), Password: pw}
			}
			dialer, err := proxy.SOCKS5("tcp", u.Host, auth, proxy.Direct)
			if err != nil {
				return nil, fmt.Errorf("configure socks5 proxy: %w", err)
			}
			transport.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
				if matchesNoProxy(addr, noProxy) {
					return (&net.Dialer{Timeout: 15 * time.Second}).DialContext(ctx, network, addr)
				}
				return dialer.Dial(network, addr)
			}
		default:
			transport.Proxy = func(req *http.Request) (*url.URL, error) {
				if matchesNoProxy(req.URL.Host, noProxy) {
					return nil, nil
				}
				return u, nil
			}
		}
	}

	return &http.Client{
		Transport: rt,
		Timeout:   timeout,
	}, nil
}

func formatPoolProxyURL(pool storage.ProxyPool) string {
	u := strings.TrimSpace(pool.URL)
	if IsRelayProtocol(pool.Protocol) && !strings.HasPrefix(u, "relay+") {
		return "relay+" + u
	}
	return u
}

func mergeNoProxy(a, b string) string {
	a = strings.TrimSpace(a)
	b = strings.TrimSpace(b)
	if a == "" {
		return b
	}
	if b == "" {
		return a
	}
	return a + "," + b
}

type relayRoundTripper struct {
	base     http.RoundTripper
	relayURL *url.URL
	noProxy  string
}

func (r *relayRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	if matchesNoProxy(req.URL.Host, r.noProxy) {
		return r.base.RoundTrip(req)
	}
	cloned := req.Clone(req.Context())
	cloned.Header.Set("x-relay-target", req.URL.Scheme+"://"+req.URL.Host)
	p := req.URL.RequestURI()
	if p == "" {
		p = "/"
	}
	cloned.Header.Set("x-relay-path", p)
	cloned.URL = r.relayURL
	cloned.Host = r.relayURL.Host
	return r.base.RoundTrip(cloned)
}

func matchesNoProxy(hostPort, noProxyCSV string) bool {
	if strings.TrimSpace(noProxyCSV) == "" {
		return false
	}
	host := hostPort
	if h, _, err := net.SplitHostPort(hostPort); err == nil {
		host = h
	}
	host = strings.ToLower(strings.TrimSpace(host))
	for _, entry := range strings.Split(noProxyCSV, ",") {
		e := strings.ToLower(strings.TrimSpace(entry))
		if e == "" {
			continue
		}
		if e == "*" || host == e || strings.HasSuffix(host, "."+strings.TrimPrefix(e, ".")) {
			return true
		}
	}
	return false
}

func buildUpstreamChatURL(baseURL, wireFormat, model string, stream bool) string {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	switch wireFormat {
	case translator.FormatClaude:
		if strings.HasSuffix(base, "/messages") {
			return base
		}
		return base + "/messages"
	case translator.FormatGemini:
		if strings.Contains(base, ":generateContent") || strings.Contains(base, ":streamGenerateContent") {
			return base
		}
		if stream {
			return fmt.Sprintf("%s/models/%s:streamGenerateContent?alt=sse", base, url.PathEscape(model))
		}
		return fmt.Sprintf("%s/models/%s:generateContent", base, url.PathEscape(model))
	case translator.FormatOpenAIResponses:
		if strings.HasSuffix(base, "/responses") {
			return base
		}
		return base + "/responses"
	case translator.FormatOllama:
		if strings.HasSuffix(base, "/api/chat") {
			return base
		}
		return base + "/api/chat"
	default: // FormatOpenAI
		if strings.HasSuffix(base, "/chat/completions") {
			return base
		}
		return base + "/chat/completions"
	}
}

func (e *Engine) ensureFreshOAuthToken(ctx context.Context, conn *storage.ProviderConnection) {
	_, _ = e.refreshOAuthConnection(ctx, conn, onDemandOAuthRefreshLead)
}

func resolveEffectiveBaseURL(provider, baseURL, model string, conn *storage.ProviderConnection) string {
	if conn != nil && conn.ProviderSpecificData != nil {
		switch strings.ToLower(provider) {
		case "azure":
			if ep, ok := conn.ProviderSpecificData["azureEndpoint"].(string); ok && strings.TrimSpace(ep) != "" {
				dep := model
				if d, ok := conn.ProviderSpecificData["deployment"].(string); ok && strings.TrimSpace(d) != "" {
					dep = strings.TrimSpace(d)
				}
				return strings.TrimRight(strings.TrimSpace(ep), "/") + "/openai/deployments/" + url.PathEscape(dep)
			}
		case "cloudflare-ai":
			if acct, ok := conn.ProviderSpecificData["accountId"].(string); ok && strings.TrimSpace(acct) != "" {
				acct = strings.TrimSpace(acct)
				if strings.Contains(baseURL, "{account_id}") {
					return strings.ReplaceAll(baseURL, "{account_id}", acct)
				}
				if !strings.Contains(baseURL, acct) {
					return "https://api.cloudflare.com/client/v4/accounts/" + url.PathEscape(acct) + "/ai/v1"
				}
			}
		case "xiaomi-tokenplan":
			if region, ok := conn.ProviderSpecificData["region"].(string); ok {
				switch strings.ToLower(strings.TrimSpace(region)) {
				case "cn":
					return "https://token-plan-cn.xiaomimimo.com/v1"
				case "ams":
					return "https://token-plan-ams.xiaomimimo.com/v1"
				case "sgp":
					return "https://token-plan-sgp.xiaomimimo.com/v1"
				}
			}
		case "xiaomi-mimo":
			if bu, ok := conn.ProviderSpecificData["baseUrl"].(string); ok && strings.TrimSpace(bu) != "" {
				return strings.TrimRight(strings.TrimSpace(bu), "/")
			}
		}
	}
	return baseURL
}

var workosJWTRe = regexp.MustCompile(`^eyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+`)

func formatClineBearerToken(token string) string {
	t := strings.TrimSpace(token)
	if t == "" {
		return ""
	}
	if strings.HasPrefix(strings.ToLower(t), "workos:") {
		return t
	}
	if workosJWTRe.MatchString(t) {
		return "workos:" + t
	}
	return t
}

func applyUpstreamAuthHeaders(req *http.Request, provider, wireFormat string, conn *storage.ProviderConnection, overrides *storage.ProviderOverrideCfg) {
	req.Header.Set("Content-Type", "application/json")
	secret := ""
	isOAuth := conn != nil && strings.EqualFold(conn.AuthType, "oauth")
	if conn != nil {
		if isOAuth {
			secret = strings.TrimSpace(conn.AccessToken)
			if secret == "" {
				secret = strings.TrimSpace(conn.APIKey)
			}
		} else {
			secret = strings.TrimSpace(conn.APIKey)
			if secret == "" {
				secret = strings.TrimSpace(conn.AccessToken)
			}
		}
	}

	cp, hasCP := catalog.GetProvider(provider)
	if hasCP && len(cp.Headers) > 0 {
		for k, v := range cp.Headers {
			if strings.TrimSpace(k) != "" && v != "" {
				req.Header.Set(k, v)
			}
		}
	}

	lowProv := strings.ToLower(strings.TrimSpace(provider))
	isNoAuth := (hasCP && cp.NoAuth) || lowProv == "ovh" || lowProv == "kilo-free" || lowProv == "opencode" || lowProv == "gptme"
	if isNoAuth && secret == "" {
		req.Header.Del("Authorization")
	} else if isOAuth && (lowProv == "claude" || lowProv == "anthropic") && secret != "" {
		req.Header.Set("Authorization", "Bearer "+secret)
		req.Header.Set("anthropic-version", "2023-06-01")
		req.Header.Set("anthropic-beta", "claude-code-20250219,oauth-2025-04-20,interleaved-thinking-2025-05-14,context-management-2025-06-27,prompt-caching-scope-2026-01-05,structured-outputs-2025-12-15,fast-mode-2026-02-01,redact-thinking-2026-02-12,token-efficient-tools-2026-03-28")
		req.Header.Set("anthropic-dangerous-direct-browser-access", "true")
		req.Header.Set("User-Agent", "claude-cli/2.1.337 (external, cli)")
		req.Header.Set("X-App", "cli")
		req.Header.Set("X-Stainless-Runtime", "node")
		req.Header.Set("X-Stainless-Lang", "js")
		req.Header.Set("X-Stainless-Retry-Count", "0")
		req.Header.Set("X-Stainless-Timeout", "600")
	} else if isOAuth && (lowProv == "antigravity" || lowProv == "gemini-cli" || lowProv == "gemini") && secret != "" {
		req.Header.Set("Authorization", "Bearer "+secret)
	} else if (lowProv == "cline" || lowProv == "clinepass") && secret != "" {
		req.Header.Set("Authorization", "Bearer "+formatClineBearerToken(secret))
		req.Header.Set("HTTP-Referer", "https://cline.bot")
		req.Header.Set("X-Title", "Cline")
		req.Header.Set("X-PLATFORM", runtime.GOOS)
		req.Header.Set("X-CLIENT-TYPE", "nexroute")
		req.Header.Set("X-CLIENT-VERSION", "1.0.0")
		req.Header.Set("X-CORE-VERSION", "1.0.0")
		req.Header.Set("X-IS-MULTIROOT", "false")
	} else if (lowProv == "minimax-code" || lowProv == "minimax-code-global") && secret != "" {
		req.Header.Set("Authorization", "Bearer "+secret)
		req.Header.Set("x-api-key", "sk-xxx")
		req.Header.Set("anthropic-version", "2023-06-01")
		req.Header.Set("User-Agent", "MiniMaxAgent")
		req.Header.Set("X-Mavis-Agent-Id", "main")
		_, tzOff := time.Now().Zone()
		req.Header.Set("X-Mavis-Timezone-Offset", fmt.Sprintf("%d", tzOff))
		req.Header.Set("X-Mavis-Session-Id", uuid.NewString())
	} else if lowProv == "zed" && conn != nil && secret != "" {
		uid, _ := conn.ProviderSpecificData["userId"].(string)
		if uid != "" {
			req.Header.Set("Authorization", strings.TrimSpace(uid)+" "+secret)
		} else {
			req.Header.Set("Authorization", "Bearer "+secret)
		}
		if sysID, _ := conn.ProviderSpecificData["systemId"].(string); sysID != "" {
			req.Header.Set("x-zed-system-id", sysID)
		}
	} else if lowProv == "azure" && secret != "" {
		req.Header.Set("api-key", secret)
	} else {
		authHeader := "Authorization"
		authPrefix := "Bearer "
		if hasCP && cp.AuthHeader != "" {
			authHeader = cp.AuthHeader
			authPrefix = cp.AuthPrefix
		} else if wireFormat == translator.FormatClaude {
			authHeader = "x-api-key"
			authPrefix = ""
		} else if wireFormat == translator.FormatGemini {
			authHeader = "x-goog-api-key"
			authPrefix = ""
		}

		if secret != "" {
			req.Header.Set(authHeader, authPrefix+secret)
			if strings.HasPrefix(lowProv, "anthropic-compatible-") || (!hasCP && wireFormat == translator.FormatClaude) {
				req.Header.Set("Authorization", "Bearer "+secret)
			}
		}
		if wireFormat == translator.FormatClaude {
			req.Header.Set("anthropic-version", "2023-06-01")
		}
	}

	// Provider-specific header hooks.
	switch lowProv {
	case "kimi":
		if conn != nil && strings.EqualFold(conn.AuthType, "apikey") && isKimiPlatformAPIKey(conn.APIKey) {
			break
		}
		devID := ""
		if conn != nil && conn.ProviderSpecificData != nil {
			devID, _ = conn.ProviderSpecificData["deviceId"].(string)
		}
		if strings.TrimSpace(devID) == "" {
			devID = fmt.Sprintf("kimi-%d", time.Now().UnixMilli())
		}
		host, _ := os.Hostname()
		if host == "" {
			host = "unknown"
		}
		req.Header.Set("X-Msh-Platform", "nexroute")
		req.Header.Set("X-Msh-Version", "1.0.0")
		req.Header.Set("X-Msh-Device-Name", host)
		req.Header.Set("X-Msh-Device-Model", runtime.GOOS+" "+runtime.GOARCH)
		req.Header.Set("X-Msh-Device-Id", strings.TrimSpace(devID))
	case "kilocode":
		if conn != nil && conn.ProviderSpecificData != nil {
			if oid, _ := conn.ProviderSpecificData["orgId"].(string); strings.TrimSpace(oid) != "" {
				req.Header.Set("X-Kilocode-OrganizationID", strings.TrimSpace(oid))
			}
		}
	case "muse":
		if conn != nil && strings.TrimSpace(conn.AccessToken) != "" && strings.TrimSpace(conn.APIKey) == "" {
			req.Header.Set("x-api-version", "1.0.0")
		} else {
			req.Header.Del("x-api-version")
		}
	case "commandcode":
		req.Header.Set("User-Agent", "cli")
		req.Header.Set("x-command-code-version", "1.96.1")
		req.Header.Set("x-cli-environment", "production")
		req.Header.Set("x-cli-surface", "cli")
		req.Header.Set("x-taste-learning", "false")
	}

	// Strip first-party Claude Code headers on non-official anthropic-compatible custom nodes.
	if strings.HasPrefix(lowProv, "anthropic-compatible-") && req.URL != nil && !strings.Contains(req.URL.Host, "anthropic.com") {
		req.Header.Del("anthropic-dangerous-direct-browser-access")
		req.Header.Del("x-app")
		if b := req.Header.Get("anthropic-beta"); b != "" {
			var kept []string
			for _, part := range strings.Split(b, ",") {
				p := strings.TrimSpace(part)
				if p != "" && p != "claude-code-20250219" {
					kept = append(kept, p)
				}
			}
			if len(kept) > 0 {
				req.Header.Set("anthropic-beta", strings.Join(kept, ","))
			} else {
				req.Header.Del("anthropic-beta")
			}
		}
	}

	if overrides != nil {
		for k, v := range overrides.Headers {
			if strings.TrimSpace(k) != "" {
				req.Header.Set(k, v)
			}
		}
	}
}

func isKimiPlatformAPIKey(apiKey string) bool {
	k := strings.TrimSpace(apiKey)
	return k != "" && !strings.HasPrefix(k, "sk-kimi-")
}

func (e *Engine) doUpstreamRequest(
	ctx context.Context,
	sourceFormat string,
	res *catalog.Resolution,
	conn *storage.ProviderConnection,
	workBody map[string]any,
	translatedReq map[string]any,
	stream bool,
	settings storage.Settings,
) (*http.Response, string, string, error) {
	prov := strings.ToLower(strings.TrimSpace(res.Provider))
	toOpenAIBody := func() map[string]any {
		if sourceFormat == translator.FormatOpenAI {
			return workBody
		}
		if converted, _, err := translator.TranslateRequest(sourceFormat, translator.FormatOpenAI, workBody); err == nil && converted != nil {
			return converted
		}
		return workBody
	}

	switch prov {
	case "aws-quick":
		return e.executeAWSQuick(ctx, conn, toOpenAIBody(), res.Model, settings)
	case "kiro":
		return e.executeKiro(ctx, conn, toOpenAIBody(), res.Model, settings)
	case "cursor":
		return e.executeCursor(ctx, conn, toOpenAIBody(), res.Model, settings)
	case "windsurf":
		return e.executeWindsurf(ctx, conn, toOpenAIBody(), res.Model, settings)
	case "trae":
		return e.executeTrae(ctx, conn, toOpenAIBody(), res.Model, settings)
	case "zed":
		return e.executeZed(ctx, conn, toOpenAIBody(), res.Model, settings)
	case "qoder", "qoder-cn":
		return e.executeQoder(ctx, conn, toOpenAIBody(), res.Model, settings)
	case "commandcode":
		return e.executeCommandCode(ctx, conn, toOpenAIBody(), res.Model, settings)
	case "gptme":
		return e.executeGPTMe(ctx, conn, toOpenAIBody(), res.Model, settings)
	case "arena-ai":
		return e.executeArenaAI(ctx, conn, toOpenAIBody(), res.Model, settings)
	case "kimi-web":
		return e.executeKimiWeb(ctx, conn, toOpenAIBody(), res.Model, settings)
	case "gemini-web":
		return e.executeGeminiWeb(ctx, conn, toOpenAIBody(), res.Model, settings)
	case "google-ai-plan":
		return e.executeGoogleAIPlan(ctx, res, conn, translatedReq, stream, settings)
	case "deepseek-web":
		return e.executeDeepSeekWeb(ctx, conn, toOpenAIBody(), res.Model, settings)
	case "chatgpt":
		return e.executeChatGPT(ctx, conn, translatedReq, res.Model, settings)
	case "chatgpt-web":
		return e.executeChatGPTWeb(ctx, conn, toOpenAIBody(), res.Model, settings)
	case "venice":
		return e.executeVenice(ctx, res, conn, toOpenAIBody(), translatedReq, stream, settings)
	case "adcode":
		return e.executeAdcode(ctx, conn, toOpenAIBody(), res.Model, settings)
	case "devin-cli":
		return e.executeDevinCLI(ctx, toOpenAIBody(), res.Model)
	case "xiaomi-mimo":
		return e.executeXiaomiMimo(ctx, res, conn, toOpenAIBody(), translatedReq, stream, settings)
	case "opencode-go", "opencode-zen", "opencode":
		return e.executeOpenCode(ctx, res, conn, toOpenAIBody(), translatedReq, stream, settings)
	case "antigravity", "gemini-cli":
		return e.executeCloudCodeAssist(ctx, res, conn, translatedReq, stream, settings)
	case "vertex", "vertex-partner":
		return e.executeVertex(ctx, res, conn, translatedReq, stream, settings)
	case "github":
		return e.executeGitHubCopilot(ctx, res, conn, toOpenAIBody(), stream, settings)
	default:
		return e.executeSpecializedHTTP(ctx, res, conn, toOpenAIBody(), translatedReq, stream, settings)
	}
}

func buildUpstreamModelsURL(baseURL, wireFormat string) string {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	for _, suffix := range []string{"/chat/completions", "/responses", "/messages", "/api/chat"} {
		if strings.HasSuffix(base, suffix) {
			base = strings.TrimSuffix(base, suffix)
			break
		}
	}
	if wireFormat == translator.FormatOllama {
		return base + "/api/tags"
	}
	return base + "/models"
}

func extractModelIDsFromPayload(bodyBytes []byte) []string {
	var parsed map[string]any
	if err := json.Unmarshal(bodyBytes, &parsed); err != nil {
		return nil
	}
	seen := make(map[string]struct{})
	out := make([]string, 0)
	addID := func(raw string) {
		id := strings.TrimSpace(raw)
		if id == "" {
			return
		}
		if _, exists := seen[id]; exists {
			return
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	if data, ok := parsed["data"].([]any); ok {
		for _, entry := range data {
			if m, ok := entry.(map[string]any); ok {
				if id, ok := m["id"].(string); ok {
					addID(id)
				}
			}
		}
	}
	if models, ok := parsed["models"].([]any); ok {
		for _, entry := range models {
			switch v := entry.(type) {
			case string:
				addID(v)
			case map[string]any:
				if id, ok := v["id"].(string); ok && id != "" {
					addID(id)
				} else if name, ok := v["name"].(string); ok {
					addID(strings.TrimPrefix(name, "models/"))
				}
			}
		}
	}
	return out
}

// FetchUpstreamModels queries a provider or custom node's /models endpoint server-side.
func (e *Engine) FetchUpstreamModels(ctx context.Context, providerOrNodeID string) ([]string, error) {
	settings, _ := e.db.GetSettings()
	baseURL := ""
	wireFormat := translator.FormatOpenAI
	var conn *storage.ProviderConnection

	if node, err := e.db.GetProviderNode(providerOrNodeID); err == nil && node != nil {
		baseURL = strings.TrimSpace(node.BaseURL)
		if node.Type == "anthropic-compatible" {
			wireFormat = translator.FormatClaude
		}
		if conns, err := e.db.ListProviderConnections(node.ID, true); err == nil && len(conns) > 0 {
			conn = &conns[0]
		}
	} else if cp, ok := catalog.GetProvider(providerOrNodeID); ok {
		baseURL = cp.BaseURL
		wireFormat = cp.WireFormat
		if conns, err := e.db.ListProviderConnections(cp.ID, true); err == nil && len(conns) > 0 {
			conn = &conns[0]
			if strings.TrimSpace(conn.BaseURL) != "" {
				baseURL = strings.TrimSpace(conn.BaseURL)
			}
		}
	}
	if ov, ok := settings.ProviderOverrides[providerOrNodeID]; ok && strings.TrimSpace(ov.BaseURL) != "" {
		baseURL = strings.TrimSpace(ov.BaseURL)
	}
	if baseURL == "" {
		return nil, fmt.Errorf("no base URL configured for %q", providerOrNodeID)
	}

	probeURL := buildUpstreamModelsURL(baseURL, wireFormat)
	proxyURL, noProxy := e.resolveProxyURL(conn, settings)
	client, err := buildHTTPClient(proxyURL, noProxy, 15*time.Second)
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, probeURL, nil)
	if err != nil {
		return nil, err
	}
	applyUpstreamAuthHeaders(req, providerOrNodeID, wireFormat, conn, nil)

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	bodyBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 1024*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := strings.TrimSpace(string(bodyBytes))
		if len(msg) > 200 {
			msg = msg[:200]
		}
		return nil, fmt.Errorf("upstream HTTP %d: %s", resp.StatusCode, msg)
	}
	return extractModelIDsFromPayload(bodyBytes), nil
}

// TestProviderConnection is implemented in provider_test_conn.go.

// TestProxyPool moved to proxy_tools.go to support both HTTP/SOCKS5 tunnels and serverless relays.
