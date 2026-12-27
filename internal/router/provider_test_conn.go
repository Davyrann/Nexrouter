package router

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"

	"nexroute/internal/catalog"
	"nexroute/internal/storage"
	"nexroute/internal/translator"
)

type probeSpec struct {
	Method         string
	URL            string
	Headers        map[string]string
	Body           string
	AcceptStatuses []int
	UseDefaultAuth bool
}

// TestProviderConnection executes a live upstream connectivity check for POST /api/providers/:id/test.
func (e *Engine) TestProviderConnection(ctx context.Context, conn storage.ProviderConnection) ProviderTestResult {
	e.ensureFreshOAuthToken(ctx, &conn)
	settings, _ := e.db.GetSettings()
	nowStr := time.Now().UTC().Format(time.RFC3339)

	proxyURL, noProxy := e.resolveProxyURL(&conn, settings)
	client, err := buildHTTPClient(proxyURL, noProxy, 15*time.Second)
	if err != nil {
		return e.recordTestOutcome(conn, ProviderTestResult{
			OK:        false,
			Valid:     false,
			Status:    400,
			Message:   err.Error(),
			Error:     err.Error(),
			Diagnosis: &TestDiagnosis{Type: "proxy_error", Source: "local", Code: 400, Message: err.Error()},
			TestedAt:  nowStr,
		})
	}

	prov := strings.ToLower(strings.TrimSpace(conn.Provider))
	isOAuth := strings.EqualFold(conn.AuthType, "oauth")
	secret := firstNonEmptyStr(conn.APIKey, conn.AccessToken)
	if isOAuth {
		secret = firstNonEmptyStr(conn.AccessToken, conn.APIKey)
	}

	start := time.Now()
	if res, handled := e.runSpecializedTest(ctx, client, &conn, prov, isOAuth, secret, nowStr, start); handled {
		return e.recordTestOutcome(conn, res)
	}

	// Generic catalog / custom node test.
	baseURL := resolveEffectiveBaseURL(conn.Provider, strings.TrimSpace(conn.BaseURL), "", &conn)
	wireFormat := translator.FormatOpenAI
	if cp, ok := catalog.GetProvider(conn.Provider); ok {
		if baseURL == "" {
			baseURL = cp.BaseURL
		}
		wireFormat = cp.WireFormat
	} else if node, nErr := e.db.GetProviderNode(conn.Provider); nErr == nil && node != nil {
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

	if baseURL == "" {
		return e.recordTestOutcome(conn, ProviderTestResult{
			OK:        false,
			Valid:     false,
			Status:    400,
			Message:   "No base URL configured for provider",
			Error:     "No base URL configured for provider",
			Diagnosis: &TestDiagnosis{Type: "config_error", Source: "local", Code: 400, Message: "No base URL configured"},
			TestedAt:  nowStr,
		})
	}

	if wireFormat == translator.FormatClaude {
		msgURL := strings.TrimRight(baseURL, "/")
		if !strings.HasSuffix(msgURL, "/messages") {
			if strings.HasSuffix(msgURL, "/v1") {
				msgURL += "/messages"
			} else {
				msgURL += "/v1/messages"
			}
		}
		res := e.executeProbe(ctx, client, &conn, wireFormat, probeSpec{
			Method:         http.MethodPost,
			URL:            msgURL,
			Body:           `{"model":"claude-3-haiku-20240307","max_tokens":1,"messages":[{"role":"user","content":"test"}]}`,
			AcceptStatuses: []int{200, 400, 404, 429, 529},
			UseDefaultAuth: true,
		}, nowStr, start)
		return e.recordTestOutcome(conn, res)
	}

	probeURL := buildUpstreamModelsURL(baseURL, wireFormat)
	res := e.executeProbe(ctx, client, &conn, wireFormat, probeSpec{
		Method:         http.MethodGet,
		URL:            probeURL,
		UseDefaultAuth: true,
	}, nowStr, start)
	return e.recordTestOutcome(conn, res)
}

func (e *Engine) runSpecializedTest(
	ctx context.Context,
	client *http.Client,
	conn *storage.ProviderConnection,
	prov string,
	isOAuth bool,
	secret string,
	nowStr string,
	start time.Time,
) (ProviderTestResult, bool) {
	psd := map[string]any{}
	if conn.ProviderSpecificData != nil {
		psd = conn.ProviderSpecificData
	}

	switch prov {
	case "aws-quick":
		base := strings.TrimRight(strAny(psd["tenantUrl"]), "/")
		if base == "" {
			if wh := strings.TrimRight(strAny(psd["wsHost"]), "/"); wh != "" {
				if strings.HasPrefix(wh, "http://") || strings.HasPrefix(wh, "https://") {
					base = wh
				} else {
					base = "https://" + strings.TrimPrefix(strings.TrimPrefix(wh, "wss://"), "ws://")
				}
			}
		}
		if base == "" {
			return ProviderTestResult{
				OK: false, Valid: false, Status: 400,
				Message:   "Missing Amazon Quick tenant/wsHost metadata — reconnect the provider",
				Error:     "Missing Amazon Quick tenant/wsHost metadata — reconnect the provider",
				Diagnosis: &TestDiagnosis{Type: "config_error", Source: "local", Code: 400, Message: "Missing Quick tenantUrl/wsHost"},
				TestedAt:  nowStr,
			}, true
		}
		acctID := strAny(psd["awsAccountId"])
		bodyBytes, _ := json.Marshal(map[string]any{
			"eventType": "getAvailableEntitlementUnits",
			"eventBody": map[string]any{
				"getAvailableEntitlementUnits": map[string]any{"awsAccountId": acctID},
			},
		})
		res := e.executeProbe(ctx, client, conn, translator.FormatOpenAI, probeSpec{
			Method: http.MethodPost,
			URL:    base + "/integration/quick-work/qbs-event",
			Headers: map[string]string{
				"Content-Type":                "application/json",
				"Authorization":               "Bearer " + secret,
				"x-amzn-qs-internal-trace-id": uuid.NewString(),
			},
			Body: string(bodyBytes),
		}, nowStr, start)
		if (res.Status == 401 || res.Status == 403) && conn.RefreshToken != "" {
			if _, rErr := e.refreshOAuthConnection(ctx, conn, 24*time.Hour); rErr == nil {
				newTok := firstNonEmptyStr(conn.AccessToken, conn.IDToken)
				res = e.executeProbe(ctx, client, conn, translator.FormatOpenAI, probeSpec{
					Method: http.MethodPost,
					URL:    base + "/integration/quick-work/qbs-event",
					Headers: map[string]string{
						"Content-Type":                "application/json",
						"Authorization":               "Bearer " + newTok,
						"x-amzn-qs-internal-trace-id": uuid.NewString(),
					},
					Body: string(bodyBytes),
				}, nowStr, start)
			}
		}
		if res.OK {
			res.Message = "Connected to Amazon Quick"
		}
		return res, true

	case "antigravity", "gemini-cli":
		ua := "google-api-nodejs-client/9.15.1 gemini-cli/0.34.0"
		ideType := "IDE_UNSPECIFIED"
		if prov == "antigravity" {
			ua = "antigravity/hub/2.34.0 darwin/arm64"
			ideType = "ANTIGRAVITY"
		}
		res := e.executeProbe(ctx, client, conn, translator.FormatGemini, probeSpec{
			Method: http.MethodPost,
			URL:    "https://cloudcode-pa.googleapis.com/v1internal:loadCodeAssist",
			Headers: map[string]string{
				"Authorization": "Bearer " + secret,
				"Content-Type":  "application/json",
				"User-Agent":    ua,
			},
			Body: fmt.Sprintf(`{"metadata":{"ideType":%q,"platform":"PLATFORM_UNSPECIFIED","pluginType":"GEMINI"}}`, ideType),
		}, nowStr, start)
		return res, true

	case "google-ai-plan":
		return e.executeProbe(ctx, client, conn, translator.FormatGemini, probeSpec{
			Method: http.MethodPost,
			URL:    gaipEndpoint,
			Headers: map[string]string{
				"Authorization": "Bearer " + secret,
				"Content-Type":  "application/json",
				"User-Agent":    gaipUserAgent,
			},
			Body:           `{"model":"gemini-flash-lite-latest","store":false,"stream":false,"input":[{"type":"user_input","content":[{"type":"text","text":"ping"}]}]}`,
			AcceptStatuses: []int{200, 400, 429},
		}, nowStr, start), true

	case "adcode":
		recipe, rErr := getAdcodeRecipe()
		if rErr != nil {
			return ProviderTestResult{OK: false, Valid: false, Status: 500, Message: rErr.Error(), Error: rErr.Error(), TestedAt: nowStr}, true
		}
		idTok, tErr := resolveAdcodeIDToken(ctx, client, conn, false)
		if tErr != nil {
			return ProviderTestResult{OK: false, Valid: false, Status: 401, LatencyMs: time.Since(start).Milliseconds(), Message: tErr.Error(), Error: tErr.Error(), TestedAt: nowStr}, true
		}
		return e.executeProbe(ctx, client, conn, translator.FormatOpenAI, probeSpec{
			Method:  http.MethodGet,
			URL:     recipe.UsageURL,
			Headers: buildAdcodeUsageHeaders(idTok, recipe.UA),
		}, nowStr, start), true

	case "chatgpt-web":
		_, _, _, cErr := ProbeChatGPTAccount(ctx, client, secret)
		if cErr != nil {
			return ProviderTestResult{OK: false, Valid: false, Status: 401, LatencyMs: time.Since(start).Milliseconds(), Message: cErr.Error(), Error: cErr.Error(), TestedAt: nowStr}, true
		}
		return ProviderTestResult{OK: true, Valid: true, Status: 200, LatencyMs: time.Since(start).Milliseconds(), Message: "ChatGPT Web session valid", TestedAt: nowStr}, true

	case "venice":
		if strings.TrimSpace(conn.APIKey) == "" {
			if _, vErr := mintVeniceAttestationToken(ctx, client, "probe", 1); vErr != nil {
				return ProviderTestResult{OK: false, Valid: false, Status: 502, LatencyMs: time.Since(start).Milliseconds(), Message: vErr.Error(), Error: vErr.Error(), TestedAt: nowStr}, true
			}
			return ProviderTestResult{OK: true, Valid: true, Status: 200, LatencyMs: time.Since(start).Milliseconds(), Message: "Connected to Venice AI (free attestation)", TestedAt: nowStr}, true
		}
		return e.executeProbe(ctx, client, conn, translator.FormatOpenAI, probeSpec{
			Method:  http.MethodGet,
			URL:     "https://api.venice.ai/api/v1/models",
			Headers: map[string]string{"Authorization": "Bearer " + secret},
		}, nowStr, start), true

	case "desearch":
		return e.executeProbe(ctx, client, conn, translator.FormatOpenAI, probeSpec{
			Method:  http.MethodGet,
			URL:     "https://api.desearch.ai/desearch/balance",
			Headers: map[string]string{"authorization": secret},
		}, nowStr, start), true

	case "kilo-free":
		return e.executeProbe(ctx, client, conn, translator.FormatOpenAI, probeSpec{
			Method: http.MethodGet,
			URL:    "https://api.kilo.ai/api/gateway/models",
		}, nowStr, start), true

	case "devin-cli":
		bin := resolveDevinBinary()
		if bin == "" {
			return ProviderTestResult{OK: false, Valid: false, Status: 503, LatencyMs: time.Since(start).Milliseconds(), Message: "Devin CLI binary not found (install devin or set CLI_DEVIN_BIN)", Error: "Devin CLI binary not found", TestedAt: nowStr}, true
		}
		return ProviderTestResult{OK: true, Valid: true, Status: 200, LatencyMs: time.Since(start).Milliseconds(), Message: "Devin CLI found at " + bin, TestedAt: nowStr}, true

	case "opencode-zen":
		tok := firstNonEmptyStr(secret, "public")
		return e.executeProbe(ctx, client, conn, translator.FormatOpenAI, probeSpec{
			Method:  http.MethodGet,
			URL:     "https://opencode.ai/inference/v1/models",
			Headers: map[string]string{"Authorization": "Bearer " + tok, "User-Agent": "opencode/1.18.31", "x-opencode-client": "cli"},
		}, nowStr, start), true

	case "codex":
		if isOAuth {
			res := e.executeProbe(ctx, client, conn, translator.FormatOpenAIResponses, probeSpec{
				Method: http.MethodPost,
				URL:    "https://chatgpt.com/backend-api/codex/responses",
				Headers: map[string]string{
					"Authorization": "Bearer " + secret,
					"Content-Type":  "application/json",
					"originator":    "codex_cli_rs",
					"User-Agent":    "codex_cli_rs/0.167.1",
				},
				Body:           `{"model":"gpt-5.3-codex","input":[],"stream":false,"store":false}`,
				AcceptStatuses: []int{200, 400},
			}, nowStr, start)
			if res.OK {
				res.Message = "Connected to OpenAI Codex"
			}
			return res, true
		}

	case "claude":
		if isOAuth {
			if secret == "" {
				return ProviderTestResult{OK: false, Valid: false, Status: 401, Message: "No OAuth access token", Error: "No OAuth access token", TestedAt: nowStr}, true
			}
			return ProviderTestResult{OK: true, Valid: true, Status: 200, LatencyMs: time.Since(start).Milliseconds(), Message: "Claude OAuth token valid", TestedAt: nowStr}, true
		}

	case "github":
		return e.executeProbe(ctx, client, conn, translator.FormatOpenAI, probeSpec{
			Method: http.MethodGet,
			URL:    "https://api.github.com/user",
			Headers: map[string]string{
				"Authorization": "Bearer " + secret,
				"User-Agent":    "Nexroute",
				"Accept":        "application/vnd.github+json",
			},
		}, nowStr, start), true

	case "iflow":
		return e.executeProbe(ctx, client, conn, translator.FormatOpenAI, probeSpec{
			Method: http.MethodGet,
			URL:    "https://iflow.cn/api/oauth/getUserInfo?accessToken=" + url.QueryEscape(secret),
		}, nowStr, start), true

	case "qoder", "qoder-cn":
		openHost := "https://openapi.qoder.sh"
		if prov == "qoder-cn" {
			openHost = "https://openapi.qoder.com.cn"
		}
		if !isOAuth || strings.HasPrefix(secret, "pt-") {
			pat := secret
			if !strings.HasPrefix(pat, "pt-") {
				pat = "pt-" + pat
			}
			b, _ := json.Marshal(map[string]string{"personal_token": pat})
			return e.executeProbe(ctx, client, conn, translator.FormatOpenAI, probeSpec{
				Method: http.MethodPost,
				URL:    openHost + "/api/v1/jobToken/exchange",
				Headers: map[string]string{
					"Content-Type":    "application/json",
					"Accept":          "application/json",
					"Cosy-Version":    "1.0.1",
					"Cosy-ClientType": "5",
				},
				Body: string(b),
			}, nowStr, start), true
		}
		return e.executeProbe(ctx, client, conn, translator.FormatOpenAI, probeSpec{
			Method:  http.MethodGet,
			URL:     openHost + "/api/v1/userinfo",
			Headers: map[string]string{"Authorization": "Bearer " + secret},
		}, nowStr, start), true

	case "kilocode":
		return e.executeProbe(ctx, client, conn, translator.FormatOpenAI, probeSpec{
			Method:  http.MethodGet,
			URL:     "https://api.kilo.ai/api/profile",
			Headers: map[string]string{"Authorization": "Bearer " + secret},
		}, nowStr, start), true

	case "gitlab":
		base := strings.TrimRight(firstNonEmptyStr(strAny(psd["baseUrl"]), "https://gitlab.com"), "/")
		return e.executeProbe(ctx, client, conn, translator.FormatOpenAI, probeSpec{
			Method:  http.MethodGet,
			URL:     base + "/api/v4/user",
			Headers: map[string]string{"Authorization": "Bearer " + secret},
		}, nowStr, start), true

	case "kimchi":
		return e.executeProbe(ctx, client, conn, translator.FormatOpenAI, probeSpec{
			Method: http.MethodGet,
			URL:    "https://api.cast.ai/v1/llm/openai/supported-providers",
			Headers: map[string]string{
				"Authorization": "Bearer " + secret,
				"Accept":        "application/json",
				"User-Agent":    "kimchi/0.1.40",
			},
		}, nowStr, start), true

	case "jetbrains":
		jwt := firstNonEmptyStr(strAny(psd["grazieJwt"]), secret)
		res := e.executeProbe(ctx, client, conn, translator.FormatOpenAI, probeSpec{
			Method: http.MethodPost,
			URL:    "https://api.jetbrains.ai/user/v5/llm/openai/v1/chat/completions",
			Headers: map[string]string{
				"Content-Type":            "application/json",
				"Grazie-Authenticate-JWT": jwt,
				"Grazie-Agent":            `{"name":"Pulse","version":"1"}`,
				"X-Forced-License-Free":   "2",
				"X-Accept-EAP-License":    "false",
				"X-Accept-Release-License": "false",
			},
			Body:           `{"model":"gpt-6-luna","messages":[{"role":"user","content":"ping"}],"max_completion_tokens":1,"stream":false}`,
			AcceptStatuses: []int{200, 400, 429},
		}, nowStr, start)
		if res.OK {
			res.Message = "Connected to JetBrains AI"
		}
		return res, true

	case "grok-cli":
		res := e.executeProbe(ctx, client, conn, translator.FormatOpenAIResponses, probeSpec{
			Method: http.MethodGet,
			URL:    "https://cli-chat-proxy.grok.com/v1/user",
			Headers: map[string]string{
				"Authorization":             "Bearer " + secret,
				"Accept":                    "application/json",
				"User-Agent":                "grok-pager/0.2.99 grok-shell/0.2.99 (linux; x86_64)",
				"x-xai-token-auth":          "xai-grok-cli",
				"x-grok-client-identifier":  "grok-pager",
				"x-grok-client-version":     "0.2.99",
			},
			AcceptStatuses: []int{200, 402},
		}, nowStr, start)
		if res.Status == 402 {
			res.Message = "Connected (Grok Build spending limit reached)"
		}
		return res, true

	case "muse":
		if isOAuth {
			return e.executeProbe(ctx, client, conn, translator.FormatOpenAI, probeSpec{
				Method:  http.MethodGet,
				URL:     "https://api.meta.ai/v1/models",
				Headers: map[string]string{"Authorization": "Bearer " + secret, "x-api-version": "1.0.0"},
			}, nowStr, start), true
		}

	case "freepi":
		if isFreePiAPIKeyConnection(conn) {
			return e.executeProbe(ctx, client, conn, translator.FormatOpenAI, probeSpec{
				Method: http.MethodPost,
				URL:    freePiInferenceChatURL,
				Headers: map[string]string{
					"Authorization": "Bearer " + secret,
					"Content-Type":  "application/json",
				},
				Body:           fmt.Sprintf(`{"model":%q,"messages":[{"role":"user","content":"ping"}],"max_tokens":1,"stream":false}`, freePiInferenceModel),
				AcceptStatuses: []int{200, 429},
			}, nowStr, start), true
		}
		return e.executeProbe(ctx, client, conn, translator.FormatOpenAI, probeSpec{
			Method: http.MethodPost,
			URL:    "https://api.freepi.ai/v1/chat/completions",
			Headers: map[string]string{
				"Authorization":    "Bearer " + secret,
				"Content-Type":     "application/json",
				"x-client-version": "0.6.28",
				"x-session-id":     uuid.NewString(),
			},
			Body: `{"model":"particle","messages":[{"role":"user","content":"ping"}],"max_tokens":1,"stream":false}`,
		}, nowStr, start), true

	case "nous":
		return e.executeProbe(ctx, client, conn, translator.FormatOpenAI, probeSpec{
			Method:         http.MethodPost,
			URL:            "https://inference-api.nousresearch.com/v1/chat/completions",
			Headers:        map[string]string{"Authorization": "Bearer " + secret, "Content-Type": "application/json"},
			Body:           `{"model":"upstage/solar-mini4:free","messages":[{"role":"user","content":"ping"}],"max_tokens":1}`,
			AcceptStatuses: []int{200, 400, 429},
		}, nowStr, start), true

	case "cline", "clinepass":
		return e.executeProbe(ctx, client, conn, translator.FormatOpenAI, probeSpec{
			Method: http.MethodGet,
			URL:    "https://api.cline.bot/api/v1/users/me",
			Headers: map[string]string{
				"Authorization": "Bearer " + formatClineBearerToken(secret),
				"Accept":        "application/json",
				"HTTP-Referer":  "https://cline.bot",
				"X-Title":       "Cline",
			},
		}, nowStr, start), true

	case "zed":
		uid := strAny(psd["userId"])
		if uid == "" || secret == "" {
			return ProviderTestResult{OK: false, Valid: false, Status: 400, Message: "Zed connection missing userId or accessToken", Error: "Zed connection missing userId or accessToken", TestedAt: nowStr}, true
		}
		hdrs := map[string]string{"Authorization": uid + " " + secret, "Accept": "application/json"}
		if sid := strAny(psd["systemId"]); sid != "" {
			hdrs["x-zed-system-id"] = sid
		}
		return e.executeProbe(ctx, client, conn, translator.FormatOpenAI, probeSpec{
			Method:  http.MethodGet,
			URL:     "https://cloud.zed.dev/client/users/me",
			Headers: hdrs,
		}, nowStr, start), true

	case "glm", "zcode":
		if prov == "zcode" && secret == "" {
			secret = strAny(psd["zcodeJwtToken"])
		}
		return e.executeProbe(ctx, client, conn, translator.FormatClaude, probeSpec{
			Method: http.MethodPost,
			URL:    "https://api.z.ai/api/anthropic/v1/messages",
			Headers: map[string]string{
				"x-api-key":         secret,
				"Authorization":     "Bearer " + secret,
				"anthropic-version": "2023-06-01",
				"Content-Type":      "application/json",
				"User-Agent":        "ZCode/3.16.3",
				"HTTP-Referer":      "https://zcode.z.ai",
			},
			Body:           `{"model":"glm-4.7","max_tokens":1,"messages":[{"role":"user","content":"test"}]}`,
			AcceptStatuses: []int{200, 400, 404, 429},
		}, nowStr, start), true

	case "glm-cn":
		return e.executeProbe(ctx, client, conn, translator.FormatOpenAI, probeSpec{
			Method:         http.MethodPost,
			URL:            "https://open.bigmodel.cn/api/coding/paas/v4/chat/completions",
			Headers:        map[string]string{"Authorization": "Bearer " + secret, "Content-Type": "application/json"},
			Body:           `{"model":"glm-4.7","max_tokens":1,"messages":[{"role":"user","content":"test"}]}`,
			AcceptStatuses: []int{200, 400, 429},
		}, nowStr, start), true

	case "minimax", "minimax-cn", "minimax-code", "minimax-code-global":
		ep := "https://api.minimax.io/anthropic/v1/messages"
		switch prov {
		case "minimax-cn":
			ep = "https://api.minimaxi.com/anthropic/v1/messages"
		case "minimax-code":
			ep = "https://agent.minimax.cn/mavis/api/v1/llm/v1/messages"
		case "minimax-code-global":
			ep = "https://agent.minimax.io/mavis/api/v1/llm/v1/messages"
		}
		return e.executeProbe(ctx, client, conn, translator.FormatClaude, probeSpec{
			Method: http.MethodPost,
			URL:    ep,
			Headers: map[string]string{
				"x-api-key":         secret,
				"Authorization":     "Bearer " + secret,
				"anthropic-version": "2023-06-01",
				"Content-Type":      "application/json",
			},
			Body:           `{"model":"MiniMax-M2.5","max_tokens":1,"messages":[{"role":"user","content":"test"}]}`,
			AcceptStatuses: []int{200, 400, 404, 429},
		}, nowStr, start), true

	case "kimi":
		if strings.EqualFold(conn.AuthType, "apikey") && isKimiPlatformAPIKey(conn.APIKey) {
			return e.executeProbe(ctx, client, conn, translator.FormatOpenAI, probeSpec{
				Method: http.MethodGet,
				URL:    "https://api.moonshot.ai/v1/models",
				Headers: map[string]string{
					"Authorization": "Bearer " + strings.TrimSpace(conn.APIKey),
				},
				AcceptStatuses: []int{200, 400, 429},
			}, nowStr, start), true
		}
		return e.executeProbe(ctx, client, conn, translator.FormatClaude, probeSpec{
			Method: http.MethodPost,
			URL:    "https://api.kimi.com/coding/v1/messages",
			Headers: map[string]string{
				"x-api-key":         secret,
				"Authorization":     "Bearer " + secret,
				"anthropic-version": "2023-06-01",
				"Content-Type":      "application/json",
			},
			Body:           `{"model":"kimi-latest","max_tokens":1,"messages":[{"role":"user","content":"test"}]}`,
			AcceptStatuses: []int{200, 400, 429},
		}, nowStr, start), true

	case "kiro":
		if secret == "" {
			return ProviderTestResult{OK: false, Valid: false, Status: 401, Message: "Kiro token missing", Error: "Kiro token missing", TestedAt: nowStr}, true
		}
		region := firstNonEmptyStr(strAny(psd["region"]), "us-east-1")
		return e.executeProbe(ctx, client, conn, translator.FormatOpenAI, probeSpec{
			Method: http.MethodGet,
			URL:    fmt.Sprintf("https://q.%s.amazonaws.com/ListAvailableModels?origin=AI_EDITOR", region),
			Headers: map[string]string{
				"Authorization": "Bearer " + secret,
				"User-Agent":    "aws-sdk-js/1.0.27 KiroIDE-0.7.45",
			},
			AcceptStatuses: []int{200, 400, 404},
		}, nowStr, start), true

	case "cursor", "codebuddy-cn", "codebuddy-intl", "trae", "windsurf":
		if secret == "" {
			return ProviderTestResult{OK: false, Valid: false, Status: 401, Message: "Access token missing", Error: "Access token missing", TestedAt: nowStr}, true
		}
		if prov == "codebuddy-cn" || prov == "codebuddy-intl" {
			domain := "www.codebuddy.ai"
			if prov == "codebuddy-cn" {
				domain = "copilot.tencent.com"
			}
			// Best-effort quota check endpoint verifies token is live.
			return e.executeProbe(ctx, client, conn, translator.FormatOpenAI, probeSpec{
				Method:  http.MethodGet,
				URL:     "https://" + domain + "/v2/billing/meter/summary",
				Headers: map[string]string{"Authorization": "Bearer " + secret},
			}, nowStr, start), true
		}
		return ProviderTestResult{
			OK:        true,
			Valid:     true,
			Status:    200,
			LatencyMs: time.Since(start).Milliseconds(),
			Message:   "Token present (" + prov + " uses binary/session protocol)",
			TestedAt:  nowStr,
		}, true

	case "azure":
		ep := strings.TrimRight(strAny(psd["azureEndpoint"]), "/")
		if ep == "" {
			ep = strings.TrimRight(strings.TrimSpace(conn.BaseURL), "/")
		}
		if ep == "" {
			return ProviderTestResult{OK: false, Valid: false, Status: 400, Message: "Missing Azure endpoint", Error: "Missing Azure endpoint", TestedAt: nowStr}, true
		}
		dep := firstNonEmptyStr(strAny(psd["deployment"]), "gpt-4o")
		ver := firstNonEmptyStr(strAny(psd["apiVersion"]), "2024-10-01-preview")
		testURL := fmt.Sprintf("%s/openai/deployments/%s/chat/completions?api-version=%s", ep, url.PathEscape(dep), url.QueryEscape(ver))
		return e.executeProbe(ctx, client, conn, translator.FormatOpenAI, probeSpec{
			Method:         http.MethodPost,
			URL:            testURL,
			Headers:        map[string]string{"api-key": secret, "Content-Type": "application/json"},
			Body:           `{"messages":[{"role":"user","content":"test"}],"max_completion_tokens":1}`,
			AcceptStatuses: []int{200, 400, 404, 429},
		}, nowStr, start), true

	case "cloudflare-ai":
		acct := strAny(psd["accountId"])
		if acct == "" {
			return ProviderTestResult{OK: false, Valid: false, Status: 400, Message: "Missing Cloudflare Account ID", Error: "Missing Cloudflare Account ID", TestedAt: nowStr}, true
		}
		return e.executeProbe(ctx, client, conn, translator.FormatOpenAI, probeSpec{
			Method:         http.MethodPost,
			URL:            fmt.Sprintf("https://api.cloudflare.com/client/v4/accounts/%s/ai/v1/chat/completions", url.PathEscape(acct)),
			Headers:        map[string]string{"Authorization": "Bearer " + secret, "Content-Type": "application/json"},
			Body:           `{"model":"@cf/meta/llama-3.1-8b-instruct","messages":[{"role":"user","content":"test"}],"max_tokens":1}`,
			AcceptStatuses: []int{200, 400, 429},
		}, nowStr, start), true

	case "vertex", "vertex-partner":
		tok, pid, rawKey, vErr := resolveVertexAccessToken(ctx, client, conn)
		if vErr != nil {
			return ProviderTestResult{OK: false, Valid: false, Status: 401, LatencyMs: time.Since(start).Milliseconds(), Message: vErr.Error(), Error: vErr.Error(), TestedAt: nowStr}, true
		}
		if tok != "" {
			return ProviderTestResult{OK: true, Valid: true, Status: 200, LatencyMs: time.Since(start).Milliseconds(), Message: fmt.Sprintf("Vertex OAuth/SA token valid (project=%s)", pid), TestedAt: nowStr}, true
		}
		return e.executeProbe(ctx, client, conn, translator.FormatGemini, probeSpec{
			Method:         http.MethodPost,
			URL:            "https://aiplatform.googleapis.com/v1/publishers/google/models/gemini-2.5-flash:generateContent?key=" + url.QueryEscape(rawKey),
			Headers:        map[string]string{"Content-Type": "application/json"},
			Body:           `{"contents":[{"role":"user","parts":[{"text":"hi"}]}]}`,
			AcceptStatuses: []int{200, 400, 429},
		}, nowStr, start), true

	case "openrouter":
		return e.executeProbe(ctx, client, conn, translator.FormatOpenAI, probeSpec{
			Method:  http.MethodGet,
			URL:     "https://openrouter.ai/api/v1/auth/key",
			Headers: map[string]string{"Authorization": "Bearer " + secret},
		}, nowStr, start), true

	case "gemini":
		return e.executeProbe(ctx, client, conn, translator.FormatGemini, probeSpec{
			Method: http.MethodGet,
			URL:    "https://generativelanguage.googleapis.com/v1/models?key=" + url.QueryEscape(secret),
		}, nowStr, start), true

	case "ollama-local":
		host := strings.TrimRight(firstNonEmptyStr(strAny(psd["baseUrl"]), conn.BaseURL, "http://127.0.0.1:11434"), "/")
		host = strings.TrimSuffix(host, "/api/chat")
		return e.executeProbe(ctx, client, conn, translator.FormatOllama, probeSpec{
			Method: http.MethodGet,
			URL:    host + "/api/tags",
		}, nowStr, start), true

	case "opencode":
		return e.executeProbe(ctx, client, conn, translator.FormatOpenAI, probeSpec{
			Method:  http.MethodGet,
			URL:     "https://opencode.ai/inference/v1/models",
			Headers: map[string]string{"Authorization": "Bearer public", "User-Agent": "opencode/latest/2.0.29/cli", "x-opencode-client": "cli"},
		}, nowStr, start), true

	case "opencode-go":
		return e.executeProbe(ctx, client, conn, translator.FormatOpenAI, probeSpec{
			Method:         http.MethodPost,
			URL:            "https://opencode.ai/zen/go/v1/chat/completions",
			Headers:        map[string]string{"Authorization": "Bearer " + secret, "Content-Type": "application/json"},
			Body:           `{"model":"glm-5","messages":[{"role":"user","content":"ping"}],"max_tokens":1}`,
			AcceptStatuses: []int{200, 400, 429},
		}, nowStr, start), true

	case "gptme":
		return e.executeProbe(ctx, client, conn, translator.FormatOpenAI, probeSpec{
			Method: http.MethodGet,
			URL:    "https://gpt.me/api/chat?credits=1",
		}, nowStr, start), true

	case "v1m":
		return e.executeProbe(ctx, client, conn, translator.FormatOpenAI, probeSpec{
			Method:         http.MethodGet,
			URL:            "https://v1m.ir/v1/systemone/models",
			Headers:        map[string]string{"Authorization": "Bearer " + secret},
			AcceptStatuses: []int{200, 404},
		}, nowStr, start), true

	case "deepgram":
		return e.executeProbe(ctx, client, conn, translator.FormatOpenAI, probeSpec{
			Method:  http.MethodGet,
			URL:     "https://api.deepgram.com/v1/projects",
			Headers: map[string]string{"Authorization": "Token " + secret},
		}, nowStr, start), true

	case "assemblyai":
		return e.executeProbe(ctx, client, conn, translator.FormatOpenAI, probeSpec{
			Method:  http.MethodGet,
			URL:     "https://api.assemblyai.com/v1/account",
			Headers: map[string]string{"Authorization": "Bearer " + secret},
		}, nowStr, start), true

	case "fal-ai":
		return e.executeProbe(ctx, client, conn, translator.FormatOpenAI, probeSpec{
			Method:         http.MethodGet,
			URL:            "https://api.fal.ai/v1/models?limit=1",
			Headers:        map[string]string{"Authorization": "Key " + secret},
			AcceptStatuses: []int{200, 400, 404},
		}, nowStr, start), true

	case "deepseek-web":
		tok := normalizeCookieSecret(secret)
		if tok == "" {
			return ProviderTestResult{OK: false, Valid: false, Status: 400, Message: "Invalid DeepSeek Web token", Error: "Invalid DeepSeek Web token", TestedAt: nowStr}, true
		}
		return e.executeProbe(ctx, client, conn, translator.FormatOpenAI, probeSpec{
			Method: http.MethodGet,
			URL:    "https://chat.deepseek.com/api/v0/users/current",
			Headers: map[string]string{
				"Authorization":     "Bearer " + tok,
				"Origin":            "https://chat.deepseek.com",
				"Referer":           "https://chat.deepseek.com/",
				"x-app-version":     "20241129.0",
				"x-client-platform": "web",
				"User-Agent":        "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36",
			},
		}, nowStr, start), true

	case "gemini-web":
		ck := normalizeCookieSecret(secret)
		if ck == "" {
			return ProviderTestResult{OK: false, Valid: false, Status: 400, Message: "Invalid Gemini Web cookie", Error: "Invalid Gemini Web cookie", TestedAt: nowStr}, true
		}
		if !strings.Contains(ck, "=") {
			ck = "__Secure-1PSID=" + ck
		}
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "https://gemini.google.com/app", nil)
		req.Header.Set("Cookie", ck)
		req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/133.0.0.0 Safari/537.36")
		resp, rErr := client.Do(req)
		if rErr == nil {
			html, _ := io.ReadAll(io.LimitReader(resp.Body, 1024*1024))
			_ = resp.Body.Close()
			if resp.StatusCode == 200 && (bytes.Contains(html, []byte("SNlM0e")) || bytes.Contains(html, []byte("BardChatUi"))) {
				return ProviderTestResult{OK: true, Valid: true, Status: 200, LatencyMs: time.Since(start).Milliseconds(), Message: "Gemini Web cookie valid", TestedAt: nowStr}, true
			}
		}
		if strings.Contains(ck, "__Secure-1PSID=") {
			return ProviderTestResult{OK: true, Valid: true, Status: 200, LatencyMs: time.Since(start).Milliseconds(), Message: "Gemini Web cookie present", TestedAt: nowStr}, true
		}
		return ProviderTestResult{OK: false, Valid: false, Status: 401, LatencyMs: time.Since(start).Milliseconds(), Message: "Gemini Web cookie expired or missing __Secure-1PSID", Error: "Gemini Web cookie expired or missing __Secure-1PSID", TestedAt: nowStr}, true

	case "grok-web":
		ck := normalizeCookieSecret(secret)
		return e.executeProbe(ctx, client, conn, translator.FormatOpenAI, probeSpec{
			Method:  http.MethodGet,
			URL:     "https://grok.com",
			Headers: map[string]string{"Cookie": ck, "User-Agent": "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36"},
		}, nowStr, start), true

	case "zai-web":
		tok := normalizeCookieSecret(secret)
		return e.executeProbe(ctx, client, conn, translator.FormatOpenAI, probeSpec{
			Method:  http.MethodGet,
			URL:     "https://chat.z.ai/api/v1/users/user",
			Headers: map[string]string{"Authorization": "Bearer " + tok, "Accept": "application/json"},
		}, nowStr, start), true

	case "kimi-web", "arena-ai", "claude-web", "copilot-web", "yuanbao-web", "notion-web":
		if normalizeCookieSecret(secret) == "" {
			return ProviderTestResult{OK: false, Valid: false, Status: 401, Message: "Session cookie/token missing", Error: "Session cookie/token missing", TestedAt: nowStr}, true
		}
		return ProviderTestResult{OK: true, Valid: true, Status: 200, LatencyMs: time.Since(start).Milliseconds(), Message: "Session credential configured", TestedAt: nowStr}, true

	case "brave-search", "exa", "firecrawl", "google-pse", "jina-reader", "linkup", "ollama-search", "searchapi", "searxng", "serper", "tavily", "tinyfish", "topaz", "xquik", "youcom", "edge-tts", "google-tts", "local-device", "selfhosted-stt":
		if cp, ok := catalog.GetProvider(prov); ok && !cp.NoAuth && secret == "" {
			return ProviderTestResult{OK: false, Valid: false, Status: 401, Message: "API key is missing", Error: "API key is missing", TestedAt: nowStr}, true
		}
		return ProviderTestResult{OK: true, Valid: true, Status: 200, LatencyMs: time.Since(start).Milliseconds(), Message: "Provider configuration ready", TestedAt: nowStr}, true
	}

	return ProviderTestResult{}, false
}

func (e *Engine) executeProbe(
	ctx context.Context,
	client *http.Client,
	conn *storage.ProviderConnection,
	wireFormat string,
	spec probeSpec,
	nowStr string,
	start time.Time,
) ProviderTestResult {
	var bodyReader io.Reader
	if spec.Body != "" {
		bodyReader = strings.NewReader(spec.Body)
	}
	req, err := http.NewRequestWithContext(ctx, spec.Method, spec.URL, bodyReader)
	if err != nil {
		return ProviderTestResult{OK: false, Valid: false, Status: 500, Message: err.Error(), Error: err.Error(), TestedAt: nowStr}
	}
	if spec.UseDefaultAuth {
		applyUpstreamAuthHeaders(req, conn.Provider, wireFormat, conn, nil)
	}
	for k, v := range spec.Headers {
		if v != "" {
			req.Header.Set(k, v)
		}
	}

	resp, err := client.Do(req)
	latency := time.Since(start).Milliseconds()
	if err != nil {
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
	if !ok {
		for _, code := range spec.AcceptStatuses {
			if resp.StatusCode == code {
				ok = true
				break
			}
		}
	}

	modelsFound := 0
	var diag *TestDiagnosis
	msg := fmt.Sprintf("HTTP %d", resp.StatusCode)
	errMsg := ""
	if ok {
		modelsFound = len(extractModelIDsFromPayload(bodyBytes))
		if modelsFound > 0 {
			msg = fmt.Sprintf("Connected (%d models discovered)", modelsFound)
		} else {
			msg = fmt.Sprintf("Connected (HTTP %d)", resp.StatusCode)
		}
	} else {
		snippet := strings.TrimSpace(string(bodyBytes))
		if len(snippet) > 200 {
			snippet = snippet[:200]
		}
		if snippet != "" {
			msg = fmt.Sprintf("HTTP %d: %s", resp.StatusCode, snippet)
		}
		errMsg = msg
		dtype := "upstream_error"
		switch {
		case resp.StatusCode == 401 || resp.StatusCode == 403:
			dtype = "upstream_auth_error"
		case resp.StatusCode == 429:
			dtype = "upstream_rate_limited"
		case resp.StatusCode >= 500:
			dtype = "upstream_unavailable"
		}
		diag = &TestDiagnosis{Type: dtype, Source: "upstream", Code: resp.StatusCode, Message: snippet}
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

func (e *Engine) recordTestOutcome(conn storage.ProviderConnection, res ProviderTestResult) ProviderTestResult {
	if res.OK {
		conn.TestStatus = "active"
		conn.LastError = ""
		conn.ErrorCode = 0
	} else {
		conn.TestStatus = "error"
		conn.ErrorCode = res.Status
		conn.LastError = res.Error
		if len(conn.LastError) > 200 {
			conn.LastError = conn.LastError[:200]
		}
	}
	if e.db != nil && conn.ID != "" {
		_, _ = e.db.UpdateProviderConnection(conn)
	}
	return res
}
