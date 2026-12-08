package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"nexroute/internal/catalog"
	"nexroute/internal/oauth"
)

var deepseekUserTokenRe = regexp.MustCompile(`userToken=([^;]+)`)

func (s *Server) handleValidateProvider(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Provider             string         `json:"provider"`
		APIKey               string         `json:"apiKey"`
		ProviderSpecificData map[string]any `json:"providerSpecificData"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"valid": false, "error": "Invalid JSON body"})
		return
	}

	provider := strings.ToLower(strings.TrimSpace(body.Provider))
	if provider == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"valid": false, "error": "Provider is required"})
		return
	}

	apiKey := strings.TrimSpace(body.APIKey)
	if apiKey == "" && provider != "ollama" && provider != "ollama-local" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"valid": false, "error": "API key is required"})
		return
	}

	psd := body.ProviderSpecificData
	if psd == nil {
		psd = map[string]any{}
	}

	ctx := r.Context()
	client := &http.Client{Timeout: 12 * time.Second}
	isValid := false
	errMsg := ""

	switch provider {
	case "azure":
		endpoint := strings.TrimRight(strFromMap(psd, "azureEndpoint"), "/")
		if endpoint == "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"valid": false, "error": "Azure endpoint is required"})
			return
		}
		parsed, err := url.Parse(endpoint)
		if err != nil || parsed.Scheme != "https" || !strings.HasSuffix(strings.ToLower(parsed.Hostname()), ".openai.azure.com") {
			writeJSON(w, http.StatusBadRequest, map[string]any{"valid": false, "error": "Azure endpoint must be an https://*.openai.azure.com URL"})
			return
		}
		apiVer := firstStr(strFromMap(psd, "apiVersion"), "2024-10-21")
		probeURL := fmt.Sprintf("%s/openai/models?api-version=%s", endpoint, url.QueryEscape(apiVer))
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, probeURL, nil)
		req.Header.Set("api-key", apiKey)
		resp, err := client.Do(req)
		if err != nil {
			errMsg = err.Error()
		} else {
			_ = resp.Body.Close()
			isValid = resp.StatusCode >= 200 && resp.StatusCode < 300
			if !isValid {
				errMsg = fmt.Sprintf("Azure rejected credentials (HTTP %d)", resp.StatusCode)
			}
		}

	case "cloudflare-ai":
		acctID := strFromMap(psd, "accountId")
		if acctID == "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"valid": false, "error": "Cloudflare Account ID is required"})
			return
		}
		probeURL := fmt.Sprintf("https://api.cloudflare.com/client/v4/accounts/%s/ai/models/search", url.PathEscape(acctID))
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, probeURL, nil)
		req.Header.Set("Authorization", "Bearer "+apiKey)
		resp, err := client.Do(req)
		if err != nil {
			errMsg = err.Error()
		} else {
			_ = resp.Body.Close()
			isValid = resp.StatusCode >= 200 && resp.StatusCode < 300
		}

	case "xiaomi-mimo":
		baseURL := strFromMap(psd, "baseUrl")
		isValid, errMsg = oauth.ValidateXiaomiMimoKey(ctx, apiKey, baseURL)

	case "xiaomi-tokenplan":
		region := strings.ToLower(strFromMap(psd, "region"))
		baseURL := "https://token-plan-sgp.xiaomimimo.com/v1"
		switch region {
		case "cn":
			baseURL = "https://token-plan-cn.xiaomimimo.com/v1"
		case "ams":
			baseURL = "https://token-plan-ams.xiaomimimo.com/v1"
		}
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/models", nil)
		req.Header.Set("Authorization", "Bearer "+apiKey)
		resp, err := client.Do(req)
		if err != nil {
			errMsg = err.Error()
		} else {
			_ = resp.Body.Close()
			isValid = resp.StatusCode != http.StatusUnauthorized
		}

	case "ollama", "ollama-local":
		host := firstStr(strings.TrimRight(strFromMap(psd, "baseUrl"), "/"), strings.TrimRight(strFromMap(psd, "host"), "/"), "http://localhost:11434")
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, host+"/api/tags", nil)
		if err != nil {
			errMsg = err.Error()
			break
		}
		if apiKey != "" {
			req.Header.Set("Authorization", "Bearer "+apiKey)
		}
		resp, err := client.Do(req)
		if err != nil {
			errMsg = err.Error()
		} else {
			_ = resp.Body.Close()
			isValid = resp.StatusCode >= 200 && resp.StatusCode < 300
		}

	case "openai":
		isValid, errMsg = probeGetModels(ctx, client, "https://api.openai.com/v1/models", "Bearer "+apiKey)
	case "vercel-ai-gateway":
		isValid, errMsg = probeGetModels(ctx, client, "https://ai-gateway.vercel.sh/v1/models", "Bearer "+apiKey)
	case "openrouter":
		isValid, errMsg = probeGetModels(ctx, client, "https://openrouter.ai/api/v1/auth/key", "Bearer "+apiKey)
	case "deepgram":
		isValid, errMsg = probeGetModels(ctx, client, "https://api.deepgram.com/v1/projects", "Token "+apiKey)
	case "gemini":
		isValid, errMsg = probeGetModels(ctx, client, "https://generativelanguage.googleapis.com/v1/models?key="+url.QueryEscape(apiKey), "")

	case "anthropic":
		reqBody, _ := json.Marshal(map[string]any{
			"model":      "claude-3-haiku-20240307",
			"max_tokens": 1,
			"messages":   []map[string]string{{"role": "user", "content": "test"}},
		})
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.anthropic.com/v1/messages", bytes.NewReader(reqBody))
		req.Header.Set("x-api-key", apiKey)
		req.Header.Set("anthropic-version", "2023-06-01")
		req.Header.Set("content-type", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			errMsg = err.Error()
		} else {
			_ = resp.Body.Close()
			isValid = resp.StatusCode != http.StatusUnauthorized && resp.StatusCode != http.StatusForbidden
		}

	case "vertex", "vertex-partner":
		var sa map[string]any
		if json.Unmarshal([]byte(apiKey), &sa) == nil && strFromMap(sa, "type") == "service_account" {
			isValid = strFromMap(sa, "client_email") != "" && strFromMap(sa, "private_key") != "" && strFromMap(sa, "project_id") != ""
			if !isValid {
				errMsg = "Service account JSON requires client_email, private_key, and project_id"
			}
		} else {
			probeURL := "https://aiplatform.googleapis.com/v1/publishers/google/models/__probe__:generateContent?key=" + url.QueryEscape(apiKey)
			req, _ := http.NewRequestWithContext(ctx, http.MethodPost, probeURL, strings.NewReader("{}"))
			req.Header.Set("Content-Type", "application/json")
			resp, err := client.Do(req)
			if err != nil {
				errMsg = err.Error()
			} else {
				_ = resp.Body.Close()
				isValid = resp.StatusCode != http.StatusUnauthorized && resp.StatusCode != http.StatusForbidden
			}
		}

	case "xai":
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.x.ai/v1/models", nil)
		req.Header.Set("Authorization", "Bearer "+apiKey)
		resp, err := client.Do(req)
		if err != nil {
			errMsg = err.Error()
		} else {
			_ = resp.Body.Close()
			isValid = resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusForbidden
		}

	case "deepseek-web":
		tok := normalizeDeepSeekToken(apiKey)
		if tok == "" {
			errMsg = "Invalid DeepSeek web token format"
			break
		}
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "https://chat.deepseek.com/api/v0/users/current", nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		req.Header.Set("Origin", "https://chat.deepseek.com")
		req.Header.Set("Referer", "https://chat.deepseek.com/")
		req.Header.Set("x-app-version", "20241129.0")
		req.Header.Set("x-client-platform", "web")
		resp, err := client.Do(req)
		if err != nil {
			errMsg = err.Error()
		} else {
			raw, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
			_ = resp.Body.Close()
			var d map[string]any
			if resp.StatusCode >= 200 && resp.StatusCode < 300 && json.Unmarshal(raw, &d) == nil {
				if code, ok := d["code"].(float64); ok && code == 0 {
					isValid = true
				}
			}
			if !isValid {
				errMsg = "Invalid token - copy userToken from chat.deepseek.com DevTools -> Application -> Local Storage"
			}
		}

	case "gemini-web":
		cookie := normalizeCookieString(apiKey, "__Secure-1PSID")
		if cookie == "" {
			errMsg = "Format cookie tidak valid."
			break
		}
		if strings.HasPrefix(cookie, "__Secure-1PSIDCC=") && !strings.Contains(cookie, "__Secure-1PSID=") {
			errMsg = "Salah ambil cookie: Anda memasukkan __Secure-1PSIDCC. Wajib mengambil __Secure-1PSID (tanpa akhiran CC)."
			break
		}
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "https://gemini.google.com/app", nil)
		req.Header.Set("Cookie", cookie)
		req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/133.0.0.0 Safari/537.36")
		resp, err := client.Do(req)
		if err == nil {
			raw, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
			_ = resp.Body.Close()
			htmlBody := string(raw)
			if resp.StatusCode >= 200 && resp.StatusCode < 300 && (strings.Contains(htmlBody, "SNlM0e") || strings.Contains(htmlBody, "BardChatUi")) {
				isValid = true
			}
		}
		if !isValid {
			// Fallback structural check when Google blocks datacenter IP directly.
			if strings.Contains(cookie, "__Secure-1PSID=") && len(cookie) > 25 {
				isValid = true
			} else {
				errMsg = "Google Gemini mewajibkan cookie __Secure-1PSID=...; __Secure-1PSIDTS=..."
			}
		}

	case "kimi-web":
		tok := normalizeKimiWebToken(apiKey)
		if tok == "" {
			errMsg = "Invalid Kimi web token format"
			break
		}
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, "https://www.kimi.ai/apiv2/kimi.gateway.user.v1.UserService/GetUserInfo", strings.NewReader("\x00\x00\x00\x00\x00"))
		req.Header.Set("Content-Type", "application/connect+json")
		req.Header.Set("Authorization", "Bearer "+tok)
		req.Header.Set("Origin", "https://www.kimi.ai")
		req.Header.Set("Referer", "https://www.kimi.ai/")
		req.Header.Set("connect-protocol-version", "1")
		resp, err := client.Do(req)
		if err != nil {
			errMsg = err.Error()
		} else {
			_ = resp.Body.Close()
			isValid = resp.StatusCode >= 200 && resp.StatusCode < 300
			if !isValid {
				errMsg = "Invalid token - copy access_token from www.kimi.ai DevTools -> Application -> Local Storage"
			}
		}

	default:
		cp, ok := catalog.GetProvider(provider)
		if !ok {
			if canonical := catalog.ResolveProviderID(provider); canonical != "" {
				cp, ok = catalog.GetProvider(canonical)
			}
		}
		if !ok || cp.BaseURL == "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"valid": false, "error": "Provider validation not supported"})
			return
		}
		if cp.NoAuth {
			isValid = true
			break
		}
		authHeaderKey := "Authorization"
		authValue := "Bearer " + apiKey
		if strings.EqualFold(cp.AuthHeader, "x-api-key") {
			authHeaderKey = "X-API-Key"
			authValue = apiKey
		}
		modelsURL := deriveModelsProbeURL(cp.BaseURL)
		if modelsURL != "" {
			req, _ := http.NewRequestWithContext(ctx, http.MethodGet, modelsURL, nil)
			req.Header.Set(authHeaderKey, authValue)
			if resp, err := client.Do(req); err == nil {
				_ = resp.Body.Close()
				if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
					isValid = false
					errMsg = fmt.Sprintf("HTTP %d from %s", resp.StatusCode, modelsURL)
					break
				}
				if resp.StatusCode >= 200 && resp.StatusCode < 300 {
					isValid = true
					break
				}
			}
		}
		// Fallback minimal completion probe.
		modelID := "test"
		if len(cp.DefaultModels) > 0 && cp.DefaultModels[0].ID != "" {
			modelID = cp.DefaultModels[0].ID
		}
		probePayload, _ := json.Marshal(map[string]any{
			"model":      modelID,
			"max_tokens": 1,
			"messages":   []map[string]string{{"role": "user", "content": "ping"}},
		})
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, cp.BaseURL, bytes.NewReader(probePayload))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set(authHeaderKey, authValue)
		resp, err := client.Do(req)
		if err != nil {
			errMsg = err.Error()
		} else {
			_ = resp.Body.Close()
			isValid = resp.StatusCode != http.StatusUnauthorized && resp.StatusCode != http.StatusForbidden
			if !isValid {
				errMsg = fmt.Sprintf("HTTP %d from upstream", resp.StatusCode)
			}
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"valid": isValid,
		"error": func() any {
			if isValid {
				return nil
			}
			if errMsg == "" {
				return "Invalid API key"
			}
			return errMsg
		}(),
	})
}

func probeGetModels(ctx context.Context, client *http.Client, targetURL, authHeader string) (bool, string) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return false, err.Error()
	}
	if authHeader != "" {
		req.Header.Set("Authorization", authHeader)
	}
	resp, err := client.Do(req)
	if err != nil {
		return false, err.Error()
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return true, ""
	}
	return false, fmt.Sprintf("HTTP %d", resp.StatusCode)
}

func deriveModelsProbeURL(baseURL string) string {
	b := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if b == "" {
		return ""
	}
	b = strings.TrimSuffix(b, "/chat/completions")
	b = strings.TrimSuffix(b, "/messages")
	b = strings.TrimSuffix(b, "/responses")
	b = strings.TrimSuffix(b, "/chatbot")
	return b + "/models"
}

func normalizeDeepSeekToken(raw string) string {
	tok := strings.TrimSpace(raw)
	if strings.HasPrefix(tok, "{") {
		var obj map[string]any
		if json.Unmarshal([]byte(tok), &obj) == nil {
			if v := strFromMap(obj, "value"); v != "" {
				tok = v
			}
		}
	}
	if m := deepseekUserTokenRe.FindStringSubmatch(tok); len(m) > 1 {
		tok = strings.TrimSpace(m[1])
	}
	tok = strings.TrimPrefix(tok, "Bearer ")
	return strings.Trim(strings.TrimSpace(tok), `"'`)
}

func normalizeCookieString(raw, fallbackName string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if strings.HasPrefix(s, "[") {
		var arr []map[string]any
		if json.Unmarshal([]byte(s), &arr) == nil {
			var parts []string
			for _, c := range arr {
				name := strFromMap(c, "name")
				val := strFromMap(c, "value")
				if name != "" && val != "" {
					parts = append(parts, name+"="+val)
				}
			}
			if len(parts) > 0 {
				return strings.Join(parts, "; ")
			}
		}
	} else if strings.HasPrefix(s, "{") {
		var obj map[string]any
		if json.Unmarshal([]byte(s), &obj) == nil {
			target := obj
			if nested, ok := obj["cookies"].(map[string]any); ok {
				target = nested
			}
			var parts []string
			for k, v := range target {
				if sv, ok := v.(string); ok && strings.TrimSpace(sv) != "" {
					parts = append(parts, k+"="+strings.TrimSpace(sv))
				}
			}
			if len(parts) > 0 {
				return strings.Join(parts, "; ")
			}
		}
	}
	if !strings.Contains(s, "=") {
		return fallbackName + "=" + s
	}
	return s
}

func normalizeKimiWebToken(raw string) string {
	tok := strings.TrimSpace(raw)
	if strings.HasPrefix(tok, "{") && strings.HasSuffix(tok, "}") {
		var obj map[string]any
		if json.Unmarshal([]byte(tok), &obj) == nil {
			tok = firstStr(strFromMap(obj, "access_token"), strFromMap(obj, "token"), tok)
		}
	}
	lower := strings.ToLower(tok)
	if strings.HasPrefix(lower, "authorization:") {
		tok = strings.TrimSpace(tok[len("authorization:"):])
	}
	if strings.HasPrefix(strings.ToLower(tok), "bearer ") {
		tok = strings.TrimSpace(tok[7:])
	}
	for _, key := range []string{"access_token=", "kimi-auth="} {
		if idx := strings.Index(tok, key); idx >= 0 {
			rest := tok[idx+len(key):]
			if end := strings.IndexAny(rest, "; \t"); end >= 0 {
				rest = rest[:end]
			}
			return strings.TrimSpace(rest)
		}
	}
	return tok
}
