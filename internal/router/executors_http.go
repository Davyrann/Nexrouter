package router

import (
	"bufio"
	"bytes"
	"context"
	"crypto"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"nexroute/internal/catalog"
	"nexroute/internal/storage"
	"nexroute/internal/translator"
)

// ==================== Google Cloud Code Assist (Antigravity + Gemini-CLI) ====================

var (
	googleProjectMu    sync.Mutex
	googleProjectCache = map[string]string{}
)

func resolveCloudCodeProjectID(ctx context.Context, client *http.Client, conn *storage.ProviderConnection, token, ua string) string {
	if conn != nil && conn.ProviderSpecificData != nil {
		if pid := firstNonEmptyStr(strAny(conn.ProviderSpecificData["projectId"]), strAny(conn.ProviderSpecificData["project_id"])); pid != "" {
			return pid
		}
	}
	cacheKey := conn.ID
	if cacheKey == "" {
		cacheKey = token
	}
	googleProjectMu.Lock()
	if pid, ok := googleProjectCache[cacheKey]; ok && pid != "" {
		googleProjectMu.Unlock()
		return pid
	}
	googleProjectMu.Unlock()

	bodyBytes := []byte(`{"metadata":{"ideType":"IDE_UNSPECIFIED","platform":"PLATFORM_UNSPECIFIED","pluginType":"GEMINI"}}`)
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, "https://cloudcode-pa.googleapis.com/v1internal:loadCodeAssist", bytes.NewReader(bodyBytes))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", ua)
	resp, err := client.Do(req)
	if err != nil {
		return ""
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	_ = resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return ""
	}
	var parsed map[string]any
	if json.Unmarshal(raw, &parsed) == nil {
		pid := firstNonEmptyStr(strAny(parsed["cloudaicompanionProject"]), strAny(parsed["projectId"]))
		if pid != "" {
			googleProjectMu.Lock()
			googleProjectCache[cacheKey] = pid
			googleProjectMu.Unlock()
			return pid
		}
	}
	return ""
}

func (e *Engine) executeCloudCodeAssist(
	ctx context.Context,
	res *catalog.Resolution,
	conn *storage.ProviderConnection,
	translatedReq map[string]any,
	stream bool,
	settings storage.Settings,
) (*http.Response, string, string, error) {
	e.ensureFreshOAuthToken(ctx, conn)
	token := firstNonEmptyStr(conn.AccessToken, conn.APIKey)
	if token == "" {
		return newJSONErrorResponse(http.StatusUnauthorized, res.Provider+" access token missing", "authentication_error"), translator.FormatGemini, "", nil
	}

	isAG := strings.EqualFold(res.Provider, "antigravity")
	ua := "google-api-nodejs-client/9.15.1 gemini-cli/0.34.0"
	baseURL := "https://cloudcode-pa.googleapis.com/v1internal"
	if isAG {
		ua = "antigravity/hub/2.34.0 darwin/arm64"
		baseURL = "https://daily-cloudcode-pa.googleapis.com/v1internal"
	}
	if strings.TrimSpace(conn.BaseURL) != "" && !strings.Contains(conn.BaseURL, "example.com") {
		b := strings.TrimRight(strings.TrimSpace(conn.BaseURL), "/")
		if !strings.HasSuffix(b, "/v1internal") {
			b += "/v1internal"
		}
		baseURL = b
	}

	proxyURL, noProxy := e.resolveProxyURL(conn, settings)
	client, err := buildHTTPClient(proxyURL, noProxy, 0)
	if err != nil {
		return nil, translator.FormatGemini, baseURL, err
	}

	projectID := resolveCloudCodeProjectID(ctx, client, conn, token, ua)
	isLegacyFakePid := strings.HasPrefix(projectID, "cloudaicompanion-proj-") ||
		regexp.MustCompile(`^(useful|bright|swift|calm|bold)-(fuze|wave|spark|flow|core)-[a-f0-9]+$`).MatchString(strings.ToLower(projectID))
	if isAG && (projectID == "" || isLegacyFakePid) {
		projectID = "aicode-consumers"
	}

	innerReq := translator.DeepCopyMap(translatedReq)
	for _, k := range []string{"output_config", "thinking", "reasoning_effort", "reasoning", "enable_thinking", "thinking_budget", "thinkingConfig"} {
		delete(innerReq, k)
	}
	envelope := translator.DeepCopyMap(translatedReq)
	if _, hasReq := envelope["request"]; !hasReq || strAny(envelope["model"]) == "" {
		envelope = map[string]any{
			"model":   res.Model,
			"request": innerReq,
		}
		if projectID != "" {
			envelope["project"] = projectID
		}
	}
	if isAG {
		envelope["userAgent"] = "antigravity"
		envelope["requestId"] = "agent-" + uuid.NewString()[:8]
		delete(envelope, "requestType")
	}
	for _, k := range []string{"output_config", "thinking", "reasoning_effort", "reasoning", "enable_thinking", "thinking_budget", "thinkingConfig"} {
		delete(envelope, k)
	}

	action := "generateContent"
	if stream {
		action = "streamGenerateContent?alt=sse"
	}
	targetURL := baseURL + ":" + action
	b, _ := json.Marshal(envelope)

	buildReq := func(u string) *http.Request {
		r, _ := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(b))
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("User-Agent", ua)
		if isAG {
			r.Header.Set("Client-Metadata", `{"ideType":"ANTIGRAVITY","ideName":"antigravity","platform":"PLATFORM_UNSPECIFIED","pluginType":"GEMINI","ideVersion":"2.34.0"}`)
			r.Header.Set("x-request-source", "local")
			if projectID != "" && projectID != "aicode-consumers" {
				r.Header.Set("x-goog-user-project", projectID)
			}
		} else {
			r.Header.Set("X-Goog-Api-Client", "gl-node/20.18.0")
		}
		if stream {
			r.Header.Set("Accept", "text/event-stream")
		}
		return r
	}

	resp, err := client.Do(buildReq(targetURL))
	if err != nil {
		return nil, translator.FormatGemini, targetURL, err
	}
	if isAG && strings.TrimSpace(conn.BaseURL) == "" && (resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500) {
		fallbacks := []string{
			"https://cloudcode-pa.googleapis.com/v1internal:" + action,
			"https://daily-cloudcode-pa.sandbox.googleapis.com/v1internal:" + action,
		}
		for _, fbURL := range fallbacks {
			resp.Body.Close()
			fbResp, fbErr := client.Do(buildReq(fbURL))
			if fbErr != nil {
				continue
			}
			resp = fbResp
			targetURL = fbURL
			if resp.StatusCode != http.StatusNotFound && resp.StatusCode != http.StatusTooManyRequests && resp.StatusCode < 500 {
				break
			}
		}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return resp, translator.FormatGemini, targetURL, nil
	}

	// Unwrap {"response": <geminiBody>} in SSE or JSON.
	if stream || strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "text/event-stream") {
		unwrapped := newSSEPipeResponse(func(emit func(string) error) {
			defer resp.Body.Close()
			sc := bufio.NewScanner(resp.Body)
			sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
			for sc.Scan() {
				line := strings.TrimRight(sc.Text(), "\r")
				if !strings.HasPrefix(line, "data:") {
					continue
				}
				d := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
				if d == "" || d == "[DONE]" {
					continue
				}
				var obj map[string]any
				if json.Unmarshal([]byte(d), &obj) == nil {
					if inner, ok := obj["response"].(map[string]any); ok {
						ib, _ := json.Marshal(inner)
						_ = emit("data: " + string(ib) + "\n\n")
						continue
					}
				}
				_ = emit("data: " + d + "\n\n")
			}
			_ = emit("data: [DONE]\n\n")
		})
		return unwrapped, translator.FormatGemini, targetURL, nil
	}

	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8*1024*1024))
	_ = resp.Body.Close()
	var obj map[string]any
	if json.Unmarshal(raw, &obj) == nil {
		if inner, ok := obj["response"].(map[string]any); ok {
			raw, _ = json.Marshal(inner)
		}
	}
	resp.Body = io.NopCloser(bytes.NewReader(raw))
	return resp, translator.FormatGemini, targetURL, nil
}

// ==================== Vertex AI & Vertex Partner (SA JWT / ADC) ====================

var (
	vertexTokenMu    sync.Mutex
	vertexTokenCache = map[string]struct {
		Token     string
		ExpiresAt time.Time
	}{}
)

func resolveVertexAccessToken(ctx context.Context, client *http.Client, conn *storage.ProviderConnection) (token string, projectID string, rawKey string, err error) {
	if conn != nil && strings.TrimSpace(conn.AccessToken) != "" {
		return strings.TrimSpace(conn.AccessToken), strAny(conn.ProviderSpecificData["projectId"]), "", nil
	}
	apiKey := ""
	if conn != nil {
		apiKey = strings.TrimSpace(conn.APIKey)
	}
	if !strings.HasPrefix(apiKey, "{") {
		pid := ""
		if conn != nil && conn.ProviderSpecificData != nil {
			pid = strAny(conn.ProviderSpecificData["projectId"])
		}
		return "", pid, apiKey, nil
	}

	var parsed map[string]any
	if json.Unmarshal([]byte(apiKey), &parsed) != nil {
		return "", "", apiKey, nil
	}
	pid := firstNonEmptyStr(strAny(parsed["project_id"]), strAny(parsed["quota_project_id"]))
	if pid == "" && conn != nil && conn.ProviderSpecificData != nil {
		pid = strAny(conn.ProviderSpecificData["projectId"])
	}

	cacheKey := conn.ID + ":" + pid
	vertexTokenMu.Lock()
	if ent, ok := vertexTokenCache[cacheKey]; ok && time.Now().Before(ent.ExpiresAt) {
		vertexTokenMu.Unlock()
		return ent.Token, pid, "", nil
	}
	vertexTokenMu.Unlock()

	if strAny(parsed["type"]) == "authorized_user" && strAny(parsed["refresh_token"]) != "" {
		form := url.Values{}
		form.Set("client_id", strAny(parsed["client_id"]))
		form.Set("client_secret", strAny(parsed["client_secret"]))
		form.Set("refresh_token", strAny(parsed["refresh_token"]))
		form.Set("grant_type", "refresh_token")
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, "https://oauth2.googleapis.com/token", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		resp, rErr := client.Do(req)
		if rErr != nil {
			return "", pid, "", rErr
		}
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 128*1024))
		_ = resp.Body.Close()
		var tokObj map[string]any
		_ = json.Unmarshal(raw, &tokObj)
		tok := strAny(tokObj["access_token"])
		if tok == "" {
			return "", pid, "", fmt.Errorf("vertex ADC refresh failed: %s", string(raw))
		}
		vertexTokenMu.Lock()
		vertexTokenCache[cacheKey] = struct {
			Token     string
			ExpiresAt time.Time
		}{Token: tok, ExpiresAt: time.Now().Add(45 * time.Minute)}
		vertexTokenMu.Unlock()
		return tok, pid, "", nil
	}

	// Service Account JSON -> RS256 JWT assertion.
	clientEmail := strAny(parsed["client_email"])
	privPEM := strAny(parsed["private_key"])
	if clientEmail != "" && privPEM != "" {
		blk, _ := pem.Decode([]byte(privPEM))
		if blk == nil {
			return "", pid, "", fmt.Errorf("invalid vertex service account private_key PEM")
		}
		keyAny, pErr := x509.ParsePKCS8PrivateKey(blk.Bytes)
		if pErr != nil {
			return "", pid, "", fmt.Errorf("parse vertex private key: %w", pErr)
		}
		rsaKey, ok := keyAny.(*rsa.PrivateKey)
		if !ok {
			return "", pid, "", fmt.Errorf("vertex private key is not RSA")
		}
		now := time.Now().Unix()
		hdrB64 := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"RS256","typ":"JWT"}`))
		claimsBytes, _ := json.Marshal(map[string]any{
			"iss":   clientEmail,
			"scope": "https://www.googleapis.com/auth/cloud-platform",
			"aud":   "https://oauth2.googleapis.com/token",
			"iat":   now,
			"exp":   now + 3600,
		})
		claimsB64 := base64.RawURLEncoding.EncodeToString(claimsBytes)
		signingInput := hdrB64 + "." + claimsB64
		h := sha256.Sum256([]byte(signingInput))
		sig, sErr := rsa.SignPKCS1v15(rand.Reader, rsaKey, crypto.SHA256, h[:])
		if sErr != nil {
			return "", pid, "", sErr
		}
		assertion := signingInput + "." + base64.RawURLEncoding.EncodeToString(sig)

		form := url.Values{}
		form.Set("grant_type", "urn:ietf:params:oauth:grant-type:jwt-bearer")
		form.Set("assertion", assertion)
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, "https://oauth2.googleapis.com/token", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		resp, rErr := client.Do(req)
		if rErr != nil {
			return "", pid, "", rErr
		}
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 128*1024))
		_ = resp.Body.Close()
		var tokObj map[string]any
		_ = json.Unmarshal(raw, &tokObj)
		tok := strAny(tokObj["access_token"])
		if tok == "" {
			return "", pid, "", fmt.Errorf("vertex SA token exchange failed: %s", string(raw))
		}
		vertexTokenMu.Lock()
		vertexTokenCache[cacheKey] = struct {
			Token     string
			ExpiresAt time.Time
		}{Token: tok, ExpiresAt: time.Now().Add(45 * time.Minute)}
		vertexTokenMu.Unlock()
		return tok, pid, "", nil
	}
	return "", pid, apiKey, nil
}

func (e *Engine) executeVertex(
	ctx context.Context,
	res *catalog.Resolution,
	conn *storage.ProviderConnection,
	translatedReq map[string]any,
	stream bool,
	settings storage.Settings,
) (*http.Response, string, string, error) {
	proxyURL, noProxy := e.resolveProxyURL(conn, settings)
	client, err := buildHTTPClient(proxyURL, noProxy, 0)
	if err != nil {
		return nil, res.WireFormat, "", err
	}
	tok, projectID, rawKey, err := resolveVertexAccessToken(ctx, client, conn)
	if err != nil {
		return newJSONErrorResponse(http.StatusUnauthorized, err.Error(), "authentication_error"), res.WireFormat, "", nil
	}
	region := firstNonEmptyStr(strAny(conn.ProviderSpecificData["region"]), "us-central1")
	isPartner := strings.EqualFold(res.Provider, "vertex-partner")

	var targetURL string
	respFmt := res.WireFormat
	if isPartner {
		if projectID == "" {
			return newJSONErrorResponse(http.StatusBadRequest, "Vertex Partner requires project_id in SA JSON or providerSpecificData.projectId", "invalid_request_error"), translator.FormatOpenAI, "", nil
		}
		targetURL = fmt.Sprintf("https://aiplatform.googleapis.com/v1/projects/%s/locations/global/endpoints/openapi/chat/completions", url.PathEscape(projectID))
		respFmt = translator.FormatOpenAI
	} else {
		action := "generateContent"
		if stream {
			action = "streamGenerateContent?alt=sse"
		}
		if projectID != "" {
			loc := region
			host := loc + "-aiplatform.googleapis.com"
			if loc == "global" {
				host = "aiplatform.googleapis.com"
			}
			targetURL = fmt.Sprintf("https://%s/v1/projects/%s/locations/%s/publishers/google/models/%s:%s", host, url.PathEscape(projectID), url.PathEscape(loc), url.PathEscape(res.Model), action)
		} else {
			targetURL = fmt.Sprintf("https://aiplatform.googleapis.com/v1/publishers/google/models/%s:%s", url.PathEscape(res.Model), action)
		}
		respFmt = translator.FormatGemini
	}
	if rawKey != "" && tok == "" {
		sep := "?"
		if strings.Contains(targetURL, "?") {
			sep = "&"
		}
		targetURL += sep + "key=" + url.QueryEscape(rawKey)
	}

	b, _ := json.Marshal(translatedReq)
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	if tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	if stream {
		req.Header.Set("Accept", "text/event-stream")
	}
	resp, err := client.Do(req)
	return resp, respFmt, targetURL, err
}

// ==================== GitHub Copilot (Token Exchange + Model Split) ====================

var (
	githubCopilotMu    sync.Mutex
	githubCopilotCache = map[string]struct {
		Token     string
		ExpiresAt time.Time
	}{}
)

func exchangeGitHubCopilotToken(ctx context.Context, client *http.Client, conn *storage.ProviderConnection, oauthToken string) (string, error) {
	cacheKey := conn.ID + ":" + oauthToken
	githubCopilotMu.Lock()
	if ent, ok := githubCopilotCache[cacheKey]; ok && time.Now().Before(ent.ExpiresAt) {
		githubCopilotMu.Unlock()
		return ent.Token, nil
	}
	githubCopilotMu.Unlock()

	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.github.com/copilot_internal/v2/token", nil)
	req.Header.Set("Authorization", "token "+oauthToken)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "GithubCopilot/1.250.0")
	req.Header.Set("Editor-Version", "vscode/1.96.0")
	req.Header.Set("Editor-Plugin-Version", "copilot-chat/0.24.0")
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 128*1024))
	_ = resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("github copilot token exchange HTTP %d: %s", resp.StatusCode, string(raw))
	}
	var parsed map[string]any
	_ = json.Unmarshal(raw, &parsed)
	tok := strAny(parsed["token"])
	if tok == "" {
		return "", fmt.Errorf("github copilot token missing in response")
	}
	expAt := time.Now().Add(20 * time.Minute)
	if expUnix := int64(numAny(parsed["expires_at"])); expUnix > time.Now().Unix()+60 {
		expAt = time.Unix(expUnix-60, 0)
	}
	githubCopilotMu.Lock()
	githubCopilotCache[cacheKey] = struct {
		Token     string
		ExpiresAt time.Time
	}{Token: tok, ExpiresAt: expAt}
	githubCopilotMu.Unlock()
	return tok, nil
}

func (e *Engine) executeGitHubCopilot(
	ctx context.Context,
	res *catalog.Resolution,
	conn *storage.ProviderConnection,
	openaiBody map[string]any,
	stream bool,
	settings storage.Settings,
) (*http.Response, string, string, error) {
	oauthTok := firstNonEmptyStr(conn.AccessToken, conn.APIKey)
	if oauthTok == "" {
		return newJSONErrorResponse(http.StatusUnauthorized, "GitHub Copilot token missing", "authentication_error"), translator.FormatOpenAI, "", nil
	}
	proxyURL, noProxy := e.resolveProxyURL(conn, settings)
	client, err := buildHTTPClient(proxyURL, noProxy, 0)
	if err != nil {
		return nil, translator.FormatOpenAI, "", err
	}
	copilotTok, exErr := exchangeGitHubCopilotToken(ctx, client, conn, oauthTok)
	if exErr != nil {
		copilotTok = oauthTok // fallback if user already stored a copilot token
	}

	lowModel := strings.ToLower(res.Model)
	targetURL := "https://api.githubcopilot.com/chat/completions"
	targetFmt := translator.FormatOpenAI
	if strings.Contains(lowModel, "claude") {
		targetURL = "https://api.githubcopilot.com/v1/messages"
		targetFmt = translator.FormatClaude
	} else if strings.Contains(lowModel, "codex") {
		targetURL = "https://api.githubcopilot.com/responses"
		targetFmt = translator.FormatOpenAIResponses
	}

	reqCopy := translator.DeepCopyMap(openaiBody)
	reqCopy["model"] = res.Model
	reqCopy["stream"] = stream
	payloadMap, _, tErr := translator.TranslateRequest(translator.FormatOpenAI, targetFmt, reqCopy)
	if tErr != nil {
		payloadMap = reqCopy
		targetFmt = translator.FormatOpenAI
	}
	if targetFmt == translator.FormatOpenAI {
		if strings.Contains(lowModel, "gpt-5") || strings.Contains(lowModel, "gpt-6") || strings.HasPrefix(lowModel, "o1") || strings.HasPrefix(lowModel, "o3") || strings.HasPrefix(lowModel, "o4") {
			if mt, ok := payloadMap["max_tokens"]; ok {
				payloadMap["max_completion_tokens"] = mt
				delete(payloadMap, "max_tokens")
			}
		}
		if strAny(payloadMap["reasoning_effort"]) == "none" {
			delete(payloadMap, "reasoning_effort")
		}
	}

	b, _ := json.Marshal(payloadMap)
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, bytes.NewReader(b))
	req.Header.Set("Authorization", "Bearer "+copilotTok)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("copilot-integration-id", "vscode-chat")
	req.Header.Set("editor-version", "vscode/1.96.0")
	req.Header.Set("editor-plugin-version", "copilot-chat/0.24.0")
	req.Header.Set("user-agent", "GithubCopilot/1.250.0")
	req.Header.Set("openai-intent", "conversation-panel")
	req.Header.Set("x-github-api-version", "2025-04-01")
	req.Header.Set("x-request-id", uuid.NewString())
	req.Header.Set("anthropic-version", "2023-06-01")
	if stream {
		req.Header.Set("Accept", "text/event-stream")
	}
	resp, err := client.Do(req)
	return resp, targetFmt, targetURL, err
}

// ==================== Specialized HTTP Providers (Codex, Grok-CLI, iFlow, JetBrains, FreePI, Cline, CodeBuddy, MiniMax, GLM/ZCode, Kimchi, MiMo, Muse, Nous, OpenCode, Venice) ====================

var codexAllowlist = map[string]bool{
	"model": true, "input": true, "instructions": true, "tools": true, "tool_choice": true,
	"stream": true, "store": true, "reasoning": true, "service_tier": true, "include": true,
	"prompt_cache_key": true, "client_metadata": true, "text": true, "parallel_tool_calls": true,
}

var dsmlTagRe = regexp.MustCompile(`(?s)<[｜|]DSML[｜|][^>]*>.*?</[｜|]DSML[｜|][^>]*>`)

func (e *Engine) executeSpecializedHTTP(
	ctx context.Context,
	res *catalog.Resolution,
	conn *storage.ProviderConnection,
	openaiBody map[string]any,
	translatedReq map[string]any,
	stream bool,
	settings storage.Settings,
) (*http.Response, string, string, error) {
	prov := strings.ToLower(strings.TrimSpace(res.Provider))
	if conn != nil && strings.EqualFold(conn.AuthType, "oauth") {
		e.ensureFreshOAuthToken(ctx, conn)
	}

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

	respFmt := res.WireFormat
	payload := translator.DeepCopyMap(translatedReq)
	extraHeaders := map[string]string{}
	customTargetURL := ""

	secret := ""
	if conn != nil {
		if strings.EqualFold(conn.AuthType, "oauth") {
			secret = firstNonEmptyStr(conn.AccessToken, conn.APIKey)
		} else {
			secret = firstNonEmptyStr(conn.APIKey, conn.AccessToken)
		}
	}

	switch prov {
	case "codex":
		if conn != nil && strings.EqualFold(conn.AuthType, "oauth") && strings.TrimSpace(conn.BaseURL) == "" && (provOverride == nil || strings.TrimSpace(provOverride.BaseURL) == "") {
			customTargetURL = "https://chatgpt.com/backend-api/codex/responses"
		}
		if strAny(payload["instructions"]) == "" {
			payload["instructions"] = "You are a helpful coding assistant."
		}
		payload["store"] = false
		payload["stream"] = true
		if inp, ok := payload["input"].([]any); ok {
			for _, it := range inp {
				if m, ok := it.(map[string]any); ok && strings.EqualFold(strAny(m["role"]), "system") {
					m["role"] = "developer"
				}
			}
		}
		if rm, ok := payload["reasoning"].(map[string]any); ok {
			eff := strings.ToLower(strings.TrimSpace(strAny(rm["effort"])))
			if eff == "persistent" {
				rm["effort"] = "disabled"
			}
			if eff != "" && eff != "none" {
				inc, _ := payload["include"].([]any)
				hasEnc := false
				for _, item := range inc {
					if s, ok := item.(string); ok && s == "reasoning.encrypted_content" {
						hasEnc = true
						break
					}
				}
				if !hasEnc {
					payload["include"] = append(inc, "reasoning.encrypted_content")
				}
			}
		}
		for k := range payload {
			if !codexAllowlist[k] {
				delete(payload, k)
			}
		}
		extraHeaders["originator"] = "codex_cli_rs"
		extraHeaders["User-Agent"] = "codex_cli_rs/0.177.1"
		if conn != nil && conn.ProviderSpecificData != nil {
			if acct := firstNonEmptyStr(strAny(conn.ProviderSpecificData["chatgptAccountId"]), strAny(conn.ProviderSpecificData["accountId"])); acct != "" {
				extraHeaders["ChatGPT-Account-Id"] = acct
			}
		}
		respFmt = translator.FormatOpenAIResponses

	case "grok-cli":
		customTargetURL = "https://cli-chat-proxy.grok.com/v1/responses"
		if strings.TrimSpace(conn.BaseURL) != "" && !strings.Contains(conn.BaseURL, "example.com") {
			customTargetURL = strings.TrimRight(strings.TrimSpace(conn.BaseURL), "/")
			if !strings.HasSuffix(customTargetURL, "/responses") {
				customTargetURL += "/responses"
			}
		}
		payload["store"] = false
		extraHeaders["User-Agent"] = "grok-shell/0.2.99 (linux; x86_64)"
		extraHeaders["x-xai-token-auth"] = "xai-grok-cli"
		extraHeaders["x-grok-client-identifier"] = "grok-pager"
		extraHeaders["x-grok-client-version"] = "0.2.99"
		extraHeaders["x-grok-turn-idx"] = "1"
		respFmt = translator.FormatOpenAIResponses

	case "nous":
		customTargetURL = "https://inference-api.nousresearch.com/v1/chat/completions"
		if strings.TrimSpace(conn.BaseURL) != "" && !strings.Contains(conn.BaseURL, "example.com") {
			customTargetURL = strings.TrimSpace(conn.BaseURL)
		}

	case "iflow":
		sessID := "session-" + uuid.NewString()
		ts := strconv.FormatInt(time.Now().UnixMilli(), 10)
		ua := "iFlow-Cli"
		mac := hmac.New(sha256.New, []byte(secret))
		_, _ = mac.Write([]byte(ua + ":" + sessID + ":" + ts))
		extraHeaders["User-Agent"] = ua
		extraHeaders["session-id"] = sessID
		extraHeaders["x-iflow-timestamp"] = ts
		extraHeaders["x-iflow-signature"] = hex.EncodeToString(mac.Sum(nil))
		if stream && payload["stream_options"] == nil {
			payload["stream_options"] = map[string]any{"include_usage": true}
		}

	case "jetbrains":
		customTargetURL = "https://api.jetbrains.ai/user/v5/llm/openai/v1/chat/completions"
		jwt := secret
		if conn != nil && conn.ProviderSpecificData != nil {
			jwt = firstNonEmptyStr(strAny(conn.ProviderSpecificData["grazieJwt"]), jwt)
		}
		extraHeaders["Grazie-Authenticate-JWT"] = jwt
		extraHeaders["Grazie-Agent"] = `{"name":"Pulse","version":"1"}`
		extraHeaders["X-Forced-License-Free"] = "2"
		extraHeaders["X-Accept-EAP-License"] = "false"
		extraHeaders["X-Accept-Release-License"] = "false"
		extraHeaders["Authorization"] = ""
		payload["model"] = "gpt-6-luna"
		if mt, ok := payload["max_tokens"]; ok {
			payload["max_completion_tokens"] = mt
			delete(payload, "max_tokens")
		}
		if numAny(payload["max_completion_tokens"]) < 500 {
			payload["max_completion_tokens"] = 4096
		}
		if stream {
			payload["stream_options"] = map[string]any{"include_usage": true}
		}

	case "freepi":
		if isFreePiAPIKeyConnection(conn) {
			customTargetURL = freePiInferenceChatURL
		} else {
			extraHeaders["x-client-version"] = "0.6.28"
			extraHeaders["x-session-id"] = uuid.NewString()
			stripFreePiImageParts(payload)
			if mt := numAny(payload["max_tokens"]); mt > 0 && mt < 256 {
				payload["max_tokens"] = 256
			}
			if mct := numAny(payload["max_completion_tokens"]); mct > 0 && mct < 256 {
				payload["max_completion_tokens"] = 256
			}
		}

	case "mistral":
		delete(payload, "client_metadata")
		meta, _ := payload["metadata"].(map[string]any)
		if meta == nil {
			meta = map[string]any{}
		}
		if strAny(meta["call_source"]) == "" {
			meta["call_source"] = "vibe_code"
		}
		payload["metadata"] = meta

	case "cerebras":
		delete(payload, "client_metadata")
		if msgs, ok := payload["messages"].([]any); ok {
			for _, m := range msgs {
				mm, ok := m.(map[string]any)
				if !ok {
					continue
				}
				parts, ok := mm["content"].([]any)
				if !ok {
					continue
				}
				for i, p := range parts {
					pm, ok := p.(map[string]any)
					if !ok || strAny(pm["type"]) != "image_url" {
						continue
					}
					if imgObj, ok := pm["image_url"].(map[string]any); ok {
						if strings.HasPrefix(strings.ToLower(strAny(imgObj["url"])), "data:image/gif") {
							parts[i] = map[string]any{
								"type": "text",
								"text": "[image gif omitted: unsupported by Cerebras]",
							}
						}
					}
				}
			}
		}

	case "kilo-free":
		extraHeaders["X-KILOCODE-EDITORNAME"] = "XRouter"
		extraHeaders["Authorization"] = ""

	case "ovh":
		extraHeaders["Authorization"] = ""

	case "cline", "clinepass":
		extraHeaders["HTTP-Referer"] = "https://cline.bot"
		extraHeaders["X-Title"] = "Cline"

	case "codebuddy-cn", "codebuddy-intl":
		domain := "www.codebuddy.ai"
		if prov == "codebuddy-cn" {
			domain = "copilot.tencent.com"
		}
		payload["stream"] = true
		if eff := strings.ToLower(strAny(payload["reasoning_effort"])); eff == "none" || eff == "off" {
			delete(payload, "reasoning_effort")
		} else if eff != "" {
			payload["reasoning_summary"] = "auto"
		}
		extraHeaders["User-Agent"] = "CLI/2.108.1 CodeBuddy/2.108.1"
		extraHeaders["X-Product"] = "SaaS"
		extraHeaders["X-App"] = "cli"
		extraHeaders["X-IDE-Type"] = "CLI"
		extraHeaders["X-IDE-Name"] = "CLI"
		extraHeaders["X-IDE-Version"] = "2.108.1"
		extraHeaders["X-Private-Data"] = "false"
		extraHeaders["X-Requested-With"] = "XMLHttpRequest"
		extraHeaders["X-CodeBuddy-Request"] = "1"
		extraHeaders["X-Domain"] = domain
		extraHeaders["X-Request-ID"] = strings.ReplaceAll(uuid.NewString(), "-", "")
		extraHeaders["X-Conversation-ID"] = uuid.NewString()
		extraHeaders["X-Conversation-Request-ID"] = strings.ReplaceAll(uuid.NewString(), "-", "")
		extraHeaders["X-Conversation-Message-ID"] = strings.ReplaceAll(uuid.NewString(), "-", "")

	case "glm", "glm-cn", "zcode":
		if conn != nil && conn.ProviderSpecificData != nil {
			if prov == "zcode" && secret == "" {
				secret = strAny(conn.ProviderSpecificData["zcodeJwtToken"])
			}
			if strAny(conn.ProviderSpecificData["zcodePlan"]) == "start-plan" {
				if customBase := strings.TrimSpace(strAny(conn.ProviderSpecificData["zcodeBaseUrl"])); customBase != "" {
					baseURL = strings.TrimRight(customBase, "/") + "/chat/completions"
				}
			}
			if projTok := strings.TrimSpace(strAny(conn.ProviderSpecificData["zcodeProjectToken"])); projTok != "" {
				secret = projTok
			}
			if orgID := strings.TrimSpace(strAny(conn.ProviderSpecificData["zcodeOrganizationId"])); orgID != "" {
				extraHeaders["Bigmodel-Organization"] = orgID
			}
			if projID := strings.TrimSpace(strAny(conn.ProviderSpecificData["zcodeProjectId"])); projID != "" {
				extraHeaders["Bigmodel-Project"] = projID
			}
		}
		extraHeaders["User-Agent"] = "ZCode/3.16.3"
		extraHeaders["HTTP-Referer"] = "https://zcode.z.ai"
		extraHeaders["x-zcode-app-version"] = "3.16.3"
		extraHeaders["x-title"] = "Z Code@electron"
		if secret != "" {
			extraHeaders["Authorization"] = "Bearer " + secret
			if respFmt == translator.FormatClaude {
				extraHeaders["x-api-key"] = secret
			}
		}

	case "kimchi":
		extraHeaders["User-Agent"] = "kimchi/0.1.40"
		for _, k := range []string{"anthropic_version", "anthropic_beta", "client_metadata", "mcp_servers", "stop_sequences", "thinking", "top_k", "reasoning_content"} {
			delete(payload, k)
		}

	case "muse":
		extraHeaders["x-api-version"] = "1.0.0"

	case "azure":
		if mt, ok := payload["max_tokens"]; ok && payload["max_completion_tokens"] == nil {
			payload["max_completion_tokens"] = mt
			delete(payload, "max_tokens")
		}
		if baseURL != "" && !strings.Contains(baseURL, "api-version=") {
			apiVer := "2024-10-01-preview"
			if conn != nil && conn.ProviderSpecificData != nil && strAny(conn.ProviderSpecificData["apiVersion"]) != "" {
				apiVer = strAny(conn.ProviderSpecificData["apiVersion"])
			}
			customTargetURL = strings.TrimRight(baseURL, "/") + "/chat/completions?api-version=" + url.QueryEscape(apiVer)
		}

	case "xiaomi-tokenplan":
		if respFmt == translator.FormatClaude && baseURL != "" {
			customTargetURL = strings.TrimSuffix(strings.TrimRight(baseURL, "/"), "/v1") + "/anthropic/v1/messages"
		}

	case "kimi":
		if conn != nil && strings.EqualFold(conn.AuthType, "apikey") && isKimiPlatformAPIKey(conn.APIKey) {
			switch respFmt {
			case translator.FormatOpenAI:
				customTargetURL = "https://api.moonshot.ai/v1/chat/completions"
			case translator.FormatOpenAIResponses:
				customTargetURL = "https://api.moonshot.ai/v1/responses"
			default:
				customTargetURL = "https://api.moonshot.ai/anthropic/v1/messages"
			}
			extraHeaders["Authorization"] = "Bearer " + strings.TrimSpace(conn.APIKey)
		}

	case "nvidia":
		delete(payload, "client_metadata")
		targetModel := firstNonEmptyStr(strAny(payload["model"]), res.Model)
		if targetModel == "nvidia/nemotron-3.5-lightning-30b-a3b" {
			kwargs, ok := payload["chat_template_kwargs"].(map[string]any)
			if !ok || kwargs == nil {
				kwargs = map[string]any{}
			}
			kwargs["force_nonempty_content"] = true
			payload["chat_template_kwargs"] = kwargs
		}

	case "opencode":
		customTargetURL = "https://opencode.ai/zen/v1/chat/completions"
		extraHeaders["x-opencode-client"] = "desktop"
		extraHeaders["User-Agent"] = "opencode/latest/2.0.29/cli"
		payload["stream"] = true

	case "opencode-go", "opencode-zen":
		extraHeaders["x-opencode-client"] = "cli"
		extraHeaders["x-opencode-session"] = "ses_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:26]

	case "v1m":
		customTargetURL = "https://v1m.ir/v1/systemone/chat/completions"
		if strings.TrimSpace(conn.BaseURL) != "" {
			customTargetURL = strings.TrimSpace(conn.BaseURL)
		}

	case "venice":
		customTargetURL = "https://api.venice.ai/api/v1/chat/completions"
		if strings.TrimSpace(conn.BaseURL) != "" && !strings.Contains(conn.BaseURL, "outerface.venice.ai") {
			customTargetURL = strings.TrimSpace(conn.BaseURL)
		}

	case "ollama-local":
		host := "http://127.0.0.1:11434"
		if conn != nil && conn.ProviderSpecificData != nil && strAny(conn.ProviderSpecificData["baseUrl"]) != "" {
			host = strings.TrimRight(strAny(conn.ProviderSpecificData["baseUrl"]), "/")
		} else if conn != nil && strings.TrimSpace(conn.BaseURL) != "" {
			host = strings.TrimRight(strings.TrimSpace(conn.BaseURL), "/")
		}
		host = strings.TrimSuffix(host, "/api/chat")
		customTargetURL = host + "/api/chat"
		respFmt = translator.FormatOllama

	case "deepseek-web":
		if tok := normalizeCookieSecret(secret); tok != "" {
			extraHeaders["Authorization"] = "Bearer " + tok
		}
		extraHeaders["Origin"] = "https://chat.deepseek.com"
		extraHeaders["Referer"] = "https://chat.deepseek.com/"

	case "zai-web":
		if tok := normalizeCookieSecret(secret); tok != "" {
			extraHeaders["Authorization"] = "Bearer " + tok
		}

	case "chatgpt-web", "claude-web", "grok-web", "copilot-web", "yuanbao-web", "notion-web":
		if ck := normalizeCookieSecret(secret); ck != "" {
			extraHeaders["Cookie"] = ck
		}
	}

	targetURL := customTargetURL
	if targetURL == "" {
		if baseURL == "" {
			return nil, respFmt, "", fmt.Errorf("no base URL configured for provider %q", res.Provider)
		}
		targetURL = buildUpstreamChatURL(baseURL, respFmt, res.Model, stream)
	}
	if cp, ok := catalog.GetProvider(res.Provider); ok && cp.URLSuffix != "" && !strings.Contains(targetURL, cp.URLSuffix) {
		if strings.Contains(targetURL, "?") && strings.HasPrefix(cp.URLSuffix, "?") {
			targetURL += "&" + strings.TrimPrefix(cp.URLSuffix, "?")
		} else {
			targetURL += cp.URLSuffix
		}
	}

	payloadBytes, err := json.Marshal(payload)
	if err != nil {
		return nil, respFmt, targetURL, fmt.Errorf("marshal upstream body: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, bytes.NewReader(payloadBytes))
	if err != nil {
		return nil, respFmt, targetURL, err
	}
	applyUpstreamAuthHeaders(req, res.Provider, respFmt, conn, provOverride)
	for k, v := range extraHeaders {
		if v == "" {
			req.Header.Del(k)
		} else {
			req.Header.Set(k, v)
		}
	}

	proxyURL, noProxy := e.resolveProxyURL(conn, settings)
	client := e.httpClient
	if proxyURL != "" {
		c, cErr := buildHTTPClient(proxyURL, noProxy, 0)
		if cErr != nil {
			return nil, respFmt, targetURL, cErr
		}
		client = c
	}

	if prov == "freepi" && secret != "" && !isFreePiAPIKeyConnection(conn) {
		ensureFreePiLaunchHandshake(ctx, client, secret)
	}

	resp, err := client.Do(req)
	if err != nil {
		return nil, respFmt, targetURL, err
	}

	// Post-response normalizations.
	if (prov == "minimax-code" || prov == "minimax-code-global") && (resp.StatusCode == 402 || resp.StatusCode == 403) {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 128*1024))
		_ = resp.Body.Close()
		lowBody := strings.ToLower(string(raw))
		if strings.Contains(lowBody, "insufficient") || strings.Contains(lowBody, "balance") || strings.Contains(lowBody, "credit") ||
			strings.Contains(lowBody, "quota") || strings.Contains(lowBody, "exhaust") || strings.Contains(lowBody, "limit") ||
			strings.Contains(string(raw), "余额") || strings.Contains(string(raw), "额度") {
			return newJSONErrorResponse(http.StatusTooManyRequests, "usage limit reached: "+strings.TrimSpace(string(raw)), "rate_limit_error"), respFmt, targetURL, nil
		}
		resp.Body = io.NopCloser(bytes.NewReader(raw))
	}

	if (prov == "cline" || prov == "clinepass") && resp.StatusCode >= 200 && resp.StatusCode < 300 && !strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "text/event-stream") {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8*1024*1024))
		_ = resp.Body.Close()
		var env map[string]any
		if json.Unmarshal(raw, &env) == nil {
			if inner, ok := env["data"].(map[string]any); ok {
				raw, _ = json.Marshal(inner)
			}
		}
		resp.Body = io.NopCloser(bytes.NewReader(raw))
	}

	if prov == "freepi" && resp.StatusCode >= 200 && resp.StatusCode < 300 && !strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "text/event-stream") {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8*1024*1024))
		_ = resp.Body.Close()
		cleaned := dsmlTagRe.ReplaceAll(raw, nil)
		resp.Body = io.NopCloser(bytes.NewReader(cleaned))
	}

	return resp, respFmt, targetURL, nil
}
