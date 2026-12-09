package router

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"golang.org/x/net/proxy"

	"nexroute/internal/catalog"
	"nexroute/internal/oauth"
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
	if conn == nil || strings.TrimSpace(conn.RefreshToken) == "" {
		return
	}
	if !strings.EqualFold(conn.AuthType, "oauth") && conn.AuthType != "" {
		return
	}
	needsRefresh := false
	if strings.TrimSpace(conn.AccessToken) == "" {
		needsRefresh = true
	} else if conn.ExpiresAt != "" {
		if exp, err := time.Parse(time.RFC3339, conn.ExpiresAt); err == nil {
			if time.Until(exp) <= 5*time.Minute {
				needsRefresh = true
			}
		}
	}
	if !needsRefresh {
		return
	}
	res, err := oauth.RefreshConnectionToken(ctx, *conn)
	if err != nil || res == nil || strings.TrimSpace(res.AccessToken) == "" {
		return
	}
	conn.AccessToken = res.AccessToken
	if res.RefreshToken != "" {
		conn.RefreshToken = res.RefreshToken
	}
	if res.IDToken != "" {
		conn.IDToken = res.IDToken
	}
	if res.ExpiresIn > 0 {
		conn.ExpiresAt = time.Now().UTC().Add(time.Duration(res.ExpiresIn) * time.Second).Format(time.RFC3339)
	}
	if e.db != nil {
		_, _ = e.db.UpdateProviderConnection(*conn)
	}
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

	lowProv := strings.ToLower(strings.TrimSpace(provider))
	if isOAuth && (lowProv == "claude" || lowProv == "anthropic") && secret != "" {
		req.Header.Set("Authorization", "Bearer "+secret)
		req.Header.Set("anthropic-version", "2023-06-01")
		req.Header.Set("anthropic-beta", "oauth-2025-04-20")
		req.Header.Set("anthropic-dangerous-direct-browser-access", "true")
	} else if isOAuth && (lowProv == "antigravity" || lowProv == "gemini-cli" || lowProv == "gemini") && secret != "" {
		req.Header.Set("Authorization", "Bearer "+secret)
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
		if cp, ok := catalog.GetProvider(provider); ok {
			if cp.AuthHeader != "" {
				authHeader = cp.AuthHeader
				authPrefix = cp.AuthPrefix
			}
		} else if wireFormat == translator.FormatClaude {
			authHeader = "x-api-key"
			authPrefix = ""
		} else if wireFormat == translator.FormatGemini {
			authHeader = "x-goog-api-key"
			authPrefix = ""
		}

		if secret != "" {
			req.Header.Set(authHeader, authPrefix+secret)
		}
		if wireFormat == translator.FormatClaude {
			req.Header.Set("anthropic-version", "2023-06-01")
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

func (e *Engine) doUpstreamRequest(
	ctx context.Context,
	res *catalog.Resolution,
	conn *storage.ProviderConnection,
	body map[string]any,
	stream bool,
	settings storage.Settings,
) (*http.Response, string, error) {
	e.ensureFreshOAuthToken(ctx, conn)
	baseURL := resolveEffectiveBaseURL(res.Provider, res.BaseURL, res.Model, conn)
	if conn != nil && strings.TrimSpace(conn.BaseURL) != "" {
		baseURL = resolveEffectiveBaseURL(res.Provider, strings.TrimSpace(conn.BaseURL), res.Model, conn)
	}
	var provOverride *storage.ProviderOverrideCfg
	if ov, ok := settings.ProviderOverrides[res.Provider]; ok {
		provOverride = &ov
		if strings.TrimSpace(ov.BaseURL) != "" {
			baseURL = strings.TrimSpace(ov.BaseURL)
		}
	}
	if baseURL == "" {
		return nil, "", fmt.Errorf("no base URL configured for provider %q", res.Provider)
	}

	targetURL := buildUpstreamChatURL(baseURL, res.WireFormat, res.Model, stream)
	payloadBytes, err := json.Marshal(body)
	if err != nil {
		return nil, targetURL, fmt.Errorf("marshal upstream body: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, bytes.NewReader(payloadBytes))
	if err != nil {
		return nil, targetURL, err
	}
	applyUpstreamAuthHeaders(req, res.Provider, res.WireFormat, conn, provOverride)

	proxyURL, noProxy := e.resolveProxyURL(conn, settings)
	client := e.httpClient
	if proxyURL != "" {
		c, err := buildHTTPClient(proxyURL, noProxy, 0)
		if err != nil {
			return nil, targetURL, err
		}
		client = c
	}

	resp, err := client.Do(req)
	return resp, targetURL, err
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

// TestProviderConnection executes a live upstream connectivity check for POST /api/providers/:id/test.
func (e *Engine) TestProviderConnection(ctx context.Context, conn storage.ProviderConnection) ProviderTestResult {
	e.ensureFreshOAuthToken(ctx, &conn)
	settings, _ := e.db.GetSettings()
	baseURL := resolveEffectiveBaseURL(conn.Provider, strings.TrimSpace(conn.BaseURL), "", &conn)
	wireFormat := translator.FormatOpenAI

	if cp, ok := catalog.GetProvider(conn.Provider); ok {
		if baseURL == "" {
			baseURL = cp.BaseURL
		}
		wireFormat = cp.WireFormat
	} else if node, err := e.db.GetProviderNode(conn.Provider); err == nil && node != nil {
		if baseURL == "" {
			baseURL = node.BaseURL
		}
		if node.Type == "anthropic-compatible" {
			wireFormat = translator.FormatClaude
		}
	}
	if ov, ok := settings.ProviderOverrides[conn.Provider]; ok && strings.TrimSpace(ov.BaseURL) != "" && strings.TrimSpace(conn.BaseURL) == "" {
		baseURL = strings.TrimSpace(ov.BaseURL)
	}

	nowStr := time.Now().UTC().Format(time.RFC3339)
	if baseURL == "" {
		return ProviderTestResult{
			OK:        false,
			Valid:     false,
			Status:    400,
			Message:   "No base URL configured for provider",
			Error:     "No base URL configured for provider",
			Diagnosis: &TestDiagnosis{Type: "config_error", Source: "local", Code: 400, Message: "No base URL configured"},
			TestedAt:  nowStr,
		}
	}

	probeURL := buildUpstreamModelsURL(baseURL, wireFormat)

	proxyURL, noProxy := e.resolveProxyURL(&conn, settings)
	client, err := buildHTTPClient(proxyURL, noProxy, 12*time.Second)
	if err != nil {
		return ProviderTestResult{
			OK:        false,
			Valid:     false,
			Status:    400,
			Message:   err.Error(),
			Error:     err.Error(),
			Diagnosis: &TestDiagnosis{Type: "proxy_error", Source: "local", Code: 400, Message: err.Error()},
			TestedAt:  nowStr,
		}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, probeURL, nil)
	if err != nil {
		return ProviderTestResult{
			OK:       false,
			Valid:    false,
			Status:   500,
			Message:  err.Error(),
			Error:    err.Error(),
			TestedAt: nowStr,
		}
	}
	applyUpstreamAuthHeaders(req, conn.Provider, wireFormat, &conn, nil)

	start := time.Now()
	resp, err := client.Do(req)
	latency := time.Since(start).Milliseconds()
	if err != nil {
		conn.TestStatus = "error"
		conn.LastError = err.Error()
		_, _ = e.db.UpdateProviderConnection(conn)
		return ProviderTestResult{
			OK:        false,
			Valid:     false,
			Status:    502,
			LatencyMs: latency,
			Message:   err.Error(),
			Error:     err.Error(),
			Diagnosis: &TestDiagnosis{Type: "network_error", Source: "local", Code: 502, Message: err.Error()},
			TestedAt:  nowStr,
		}
	}
	defer resp.Body.Close()

	bodyBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	ok := resp.StatusCode >= 200 && resp.StatusCode < 300
	modelsFound := 0
	var diag *TestDiagnosis
	if ok {
		modelsFound = len(extractModelIDsFromPayload(bodyBytes))
		conn.TestStatus = "active"
		conn.LastError = ""
		conn.ErrorCode = 0
	} else {
		conn.TestStatus = "error"
		conn.ErrorCode = resp.StatusCode
		conn.LastError = strings.TrimSpace(string(bodyBytes))
		if len(conn.LastError) > 200 {
			conn.LastError = conn.LastError[:200]
		}
		dtype := "upstream_error"
		switch {
		case resp.StatusCode == 401 || resp.StatusCode == 403:
			dtype = "upstream_auth_error"
		case resp.StatusCode == 429:
			dtype = "upstream_rate_limited"
		case resp.StatusCode >= 500:
			dtype = "upstream_unavailable"
		}
		diag = &TestDiagnosis{Type: dtype, Source: "upstream", Code: resp.StatusCode, Message: conn.LastError}
	}
	_, _ = e.db.UpdateProviderConnection(conn)

	msg := fmt.Sprintf("HTTP %d", resp.StatusCode)
	if ok && modelsFound > 0 {
		msg = fmt.Sprintf("Connected (%d models discovered)", modelsFound)
	} else if !ok && conn.LastError != "" {
		msg = fmt.Sprintf("HTTP %d: %s", resp.StatusCode, conn.LastError)
	}
	errMsg := ""
	if !ok {
		errMsg = msg
	}
	return ProviderTestResult{
		OK:          ok,
		Valid:       ok,
		Status:      resp.StatusCode,
		LatencyMs:   latency,
		Message:     msg,
		Error:       errMsg,
		ModelsFound: modelsFound,
		Diagnosis:   diag,
		TestedAt:    nowStr,
	}
}

// TestProxyPool moved to proxy_tools.go to support both HTTP/SOCKS5 tunnels and serverless relays.
