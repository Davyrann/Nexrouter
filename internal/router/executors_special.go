package router

import (
	"bufio"
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/md5"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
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

	"nexroute/internal/storage"
	"nexroute/internal/translator"
)

// ==================== Trae (SOLO 2-step chat_sessions + SSE) ====================

func (e *Engine) executeTrae(
	ctx context.Context,
	conn *storage.ProviderConnection,
	openaiBody map[string]any,
	model string,
	settings storage.Settings,
) (*http.Response, string, string, error) {
	e.ensureFreshOAuthToken(ctx, conn)
	token := firstNonEmptyStr(conn.AccessToken, conn.APIKey)
	if token == "" {
		return newJSONErrorResponse(http.StatusUnauthorized, "Trae Cloud-IDE-JWT token missing", "authentication_error"), translator.FormatOpenAI, "", nil
	}
	baseURL := strings.TrimRight(firstNonEmptyStr(conn.BaseURL, "https://core-normal.trae.ai/api/remote/v1"), "/")
	psd := conn.ProviderSpecificData
	if psd == nil {
		psd = map[string]any{}
	}

	msgs, _ := openaiBody["messages"].([]any)
	var parts []string
	for _, raw := range msgs {
		m, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		txt := extractAnyContentText(m["content"])
		switch strings.ToLower(strAny(m["role"])) {
		case "system", "developer":
			parts = append(parts, "[System]\n"+txt)
		case "assistant":
			parts = append(parts, "[Assistant]\n"+txt)
		default:
			parts = append(parts, txt)
		}
	}
	queryBytes, _ := json.Marshal([]map[string]any{
		{"type": "text", "data": map[string]any{"content": strings.Join(parts, "\n\n")}},
	})

	mode := "code"
	strategy := "manual"
	modelName := model
	lowM := strings.ToLower(strings.TrimSpace(model))
	switch lowM {
	case "work", "auto-work", "solo-work":
		mode = "work"
		strategy = "auto"
		modelName = ""
	case "", "auto":
		strategy = "auto"
		modelName = ""
	}

	cpBytes, _ := json.Marshal(map[string]any{
		"language":                "en-us",
		"app_language":            firstNonEmptyStr(strAny(psd["appLanguage"]), "en"),
		"quality":                 "stable",
		"app_version":             firstNonEmptyStr(strAny(psd["appVersion"]), "1.0.0.1229"),
		"web_id":                  strAny(psd["webId"]),
		"user_identity":           firstNonEmptyStr(strAny(psd["userIdentity"]), "Free"),
		"is_freshman":             "0",
		"biz_user_id":             strAny(psd["bizUserId"]),
		"user_unique_id":          strAny(psd["userUniqueId"]),
		"scope":                   firstNonEmptyStr(strAny(psd["scope"]), "marscode-us"),
		"tenant":                  firstNonEmptyStr(strAny(psd["tenant"]), "marscode"),
		"region":                  firstNonEmptyStr(strAny(psd["region"]), "US-East"),
		"aiRegion":                firstNonEmptyStr(strAny(psd["aiRegion"]), strAny(psd["region"]), "US-East"),
		"is_privacy_mode":         0,
		"privacy_mode":            "off",
		"solo_chat_mode":          mode,
	})

	createBody, _ := json.Marshal(map[string]any{
		"mode":           mode,
		"environment_id": "default",
		"initial_message": map[string]any{
			"chat_session_id":          "",
			"content":                  []any{},
			"query":                    string(queryBytes),
			"model_name":               modelName,
			"agent_type":               "solo_agent_remote",
			"model_selection_strategy": strategy,
			"common_params":            string(cpBytes),
		},
		"env":                 "remote",
		"auto_create_project": false,
		"origin":              "web",
	})

	proxyURL, noProxy := e.resolveProxyURL(conn, settings)
	client, err := buildHTTPClient(proxyURL, noProxy, 0)
	if err != nil {
		return nil, translator.FormatOpenAI, baseURL, err
	}

	setTraeHeaders := func(req *http.Request, accept string) {
		req.Header.Set("Authorization", "Cloud-IDE-JWT "+token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Trae-Client-Type", "web")
		req.Header.Set("X-Preferenced-Language", firstNonEmptyStr(strAny(psd["appLanguage"]), "en"))
		req.Header.Set("x-user-region", firstNonEmptyStr(strAny(psd["userRegion"]), "US"))
		req.Header.Set("Referer", "https://solo.trae.ai/")
		req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/149.0.0.0 Safari/537.36")
		req.Header.Set("Accept", accept)
	}

	createReq, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/chat_sessions", bytes.NewReader(createBody))
	if err != nil {
		return nil, translator.FormatOpenAI, baseURL, err
	}
	setTraeHeaders(createReq, "application/json")
	createResp, err := client.Do(createReq)
	if err != nil {
		return nil, translator.FormatOpenAI, baseURL, err
	}
	createBytes, _ := io.ReadAll(io.LimitReader(createResp.Body, 512*1024))
	_ = createResp.Body.Close()
	if createResp.StatusCode < 200 || createResp.StatusCode >= 300 {
		return newJSONErrorResponse(createResp.StatusCode, string(createBytes), "api_error"), translator.FormatOpenAI, baseURL, nil
	}
	var sessionParsed struct {
		Code int `json:"code"`
		Data struct {
			ChatSessionID string `json:"chat_session_id"`
			MessageID     string `json:"message_id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(createBytes, &sessionParsed); err != nil || sessionParsed.Code != 0 || sessionParsed.Data.ChatSessionID == "" {
		return newJSONErrorResponse(http.StatusBadGateway, "Trae create_session failed: "+string(createBytes), "api_error"), translator.FormatOpenAI, baseURL, nil
	}

	eventsURL := fmt.Sprintf("%s/chat_sessions/%s/events?reply_to_message_id=%s", baseURL, url.PathEscape(sessionParsed.Data.ChatSessionID), url.QueryEscape(sessionParsed.Data.MessageID))
	evReq, err := http.NewRequestWithContext(ctx, http.MethodGet, eventsURL, nil)
	if err != nil {
		return nil, translator.FormatOpenAI, eventsURL, err
	}
	setTraeHeaders(evReq, "text/event-stream")
	evResp, err := client.Do(evReq)
	if err != nil {
		return nil, translator.FormatOpenAI, eventsURL, err
	}
	if evResp.StatusCode < 200 || evResp.StatusCode >= 300 {
		return evResp, translator.FormatOpenAI, eventsURL, nil
	}

	sseResp := newSSEPipeResponse(func(emit func(string) error) {
		defer evResp.Body.Close()
		chunkID := "chatcmpl-trae-" + uuid.NewString()[:8]
		created := time.Now().Unix()
		_ = emit(formatOpenAISSEChunk(chunkID, created, model, map[string]any{"role": "assistant", "content": ""}, nil, nil))

		var order []string
		thoughts := map[string]string{}
		sentLen := 0
		var usage map[string]any

		sc := bufio.NewScanner(evResp.Body)
		sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
		curEvent := ""
		for sc.Scan() {
			line := strings.TrimRight(sc.Text(), "\r")
			if strings.HasPrefix(line, "event:") {
				curEvent = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
				continue
			}
			if strings.HasPrefix(line, "data:") {
				raw := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
				var obj map[string]any
				_ = json.Unmarshal([]byte(raw), &obj)
				switch curEvent {
				case "error":
					msg := firstNonEmptyStr(strAny(obj["message"]), strAny(obj["error"]), raw)
					_ = emit(formatOpenAISSEChunk(chunkID, created, model, map[string]any{"content": "\n[Trae error] " + msg}, "stop", usage))
					_ = emit("data: [DONE]\n\n")
					return
				case "token_usage":
					if obj != nil {
						usage = obj
					}
				case "plan_item":
					pid := strAny(obj["id"])
					th := strAny(obj["thought"])
					if pid != "" {
						if _, exists := thoughts[pid]; !exists {
							order = append(order, pid)
						}
						if len(th) >= len(thoughts[pid]) {
							thoughts[pid] = th
						}
						var full strings.Builder
						for _, id := range order {
							full.WriteString(thoughts[id])
						}
						s := full.String()
						if len(s) > sentLen {
							piece := s[sentLen:]
							sentLen = len(s)
							_ = emit(formatOpenAISSEChunk(chunkID, created, model, map[string]any{"content": piece}, nil, nil))
						}
					}
				case "done":
					_ = emit(formatOpenAISSEChunk(chunkID, created, model, map[string]any{}, "stop", usage))
					_ = emit("data: [DONE]\n\n")
					return
				}
			} else if line == "" {
				curEvent = ""
			}
		}
		_ = emit(formatOpenAISSEChunk(chunkID, created, model, map[string]any{}, "stop", usage))
		_ = emit("data: [DONE]\n\n")
	})

	return sseResp, translator.FormatOpenAI, eventsURL, nil
}

// ==================== Zed Hosted Aggregator (cloud.zed.dev/completions) ====================

var (
	zedLLMTokenMu    sync.Mutex
	zedLLMTokenCache = map[string]struct {
		Token     string
		ExpiresAt time.Time
	}{}
)

func fetchZedLLMToken(ctx context.Context, client *http.Client, conn *storage.ProviderConnection, force bool) (string, error) {
	psd := conn.ProviderSpecificData
	if psd == nil {
		psd = map[string]any{}
	}
	userID := strAny(psd["userId"])
	token := firstNonEmptyStr(conn.AccessToken, conn.APIKey)
	if userID == "" || token == "" {
		return "", fmt.Errorf("zed connection missing userId or accessToken")
	}
	authHeader := userID + " " + token
	sysID := strAny(psd["systemId"])
	orgID := firstNonEmptyStr(strAny(psd["organizationId"]), strAny(psd["defaultOrganizationId"]))

	cacheKey := userID + ":" + orgID
	if !force {
		zedLLMTokenMu.Lock()
		if ent, ok := zedLLMTokenCache[cacheKey]; ok && time.Now().Before(ent.ExpiresAt) {
			zedLLMTokenMu.Unlock()
			return ent.Token, nil
		}
		zedLLMTokenMu.Unlock()
	}

	if orgID == "" {
		meReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, "https://cloud.zed.dev/client/users/me", nil)
		meReq.Header.Set("Authorization", authHeader)
		meReq.Header.Set("Accept", "application/json")
		if sysID != "" {
			meReq.Header.Set("x-zed-system-id", sysID)
		}
		meResp, err := client.Do(meReq)
		if err != nil {
			return "", err
		}
		meBytes, _ := io.ReadAll(io.LimitReader(meResp.Body, 256*1024))
		_ = meResp.Body.Close()
		if meResp.StatusCode >= 200 && meResp.StatusCode < 300 {
			var meObj map[string]any
			_ = json.Unmarshal(meBytes, &meObj)
			orgID = firstNonEmptyStr(strAny(meObj["default_organization_id"]), strAny(meObj["defaultOrganizationId"]))
			if orgID == "" {
				if orgs, ok := meObj["organizations"].([]any); ok && len(orgs) > 0 {
					for _, o := range orgs {
						if om, ok := o.(map[string]any); ok {
							if p, _ := om["is_personal"].(bool); p && strAny(om["id"]) != "" {
								orgID = strAny(om["id"])
								break
							}
							if orgID == "" {
								orgID = strAny(om["id"])
							}
						}
					}
				}
			}
		}
	}
	if orgID == "" {
		return "", fmt.Errorf("zed organizationId unavailable")
	}

	bodyBytes, _ := json.Marshal(map[string]any{"organization_id": orgID})
	tokReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, "https://cloud.zed.dev/client/llm_tokens", bytes.NewReader(bodyBytes))
	tokReq.Header.Set("Authorization", authHeader)
	tokReq.Header.Set("Content-Type", "application/json")
	tokReq.Header.Set("Accept", "application/json")
	if sysID != "" {
		tokReq.Header.Set("x-zed-system-id", sysID)
	}
	tokResp, err := client.Do(tokReq)
	if err != nil {
		return "", err
	}
	tokBytes, _ := io.ReadAll(io.LimitReader(tokResp.Body, 256*1024))
	_ = tokResp.Body.Close()
	if tokResp.StatusCode < 200 || tokResp.StatusCode >= 300 {
		return "", fmt.Errorf("zed llm_tokens HTTP %d: %s", tokResp.StatusCode, string(tokBytes))
	}
	var parsed map[string]any
	_ = json.Unmarshal(tokBytes, &parsed)
	llmTok := strAny(parsed["token"])
	if llmTok == "" {
		if arr, ok := parsed["token"].([]any); ok && len(arr) > 0 {
			llmTok = strAny(arr[0])
		}
	}
	if llmTok == "" {
		return "", fmt.Errorf("zed did not return LLM token")
	}

	zedLLMTokenMu.Lock()
	zedLLMTokenCache[cacheKey] = struct {
		Token     string
		ExpiresAt time.Time
	}{Token: llmTok, ExpiresAt: time.Now().Add(45 * time.Minute)}
	zedLLMTokenMu.Unlock()
	return llmTok, nil
}

func (e *Engine) executeZed(
	ctx context.Context,
	conn *storage.ProviderConnection,
	openaiBody map[string]any,
	model string,
	settings storage.Settings,
) (*http.Response, string, string, error) {
	proxyURL, noProxy := e.resolveProxyURL(conn, settings)
	client, err := buildHTTPClient(proxyURL, noProxy, 0)
	if err != nil {
		return nil, translator.FormatOpenAI, "https://cloud.zed.dev/completions", err
	}
	llmTok, err := fetchZedLLMToken(ctx, client, conn, false)
	if err != nil {
		return newJSONErrorResponse(http.StatusUnauthorized, err.Error(), "authentication_error"), translator.FormatOpenAI, "https://cloud.zed.dev/completions", nil
	}

	low := strings.ToLower(model)
	zedProvider := "open_ai"
	upstreamFmt := translator.FormatOpenAIResponses
	switch {
	case strings.Contains(low, "claude"):
		zedProvider = "anthropic"
		upstreamFmt = translator.FormatClaude
	case strings.Contains(low, "gemini"):
		zedProvider = "google"
		upstreamFmt = translator.FormatGemini
	case strings.Contains(low, "grok") || strings.Contains(low, "xai"):
		zedProvider = "x_ai"
		upstreamFmt = translator.FormatOpenAI
	}

	reqCopy := translator.DeepCopyMap(openaiBody)
	reqCopy["model"] = model
	reqCopy["stream"] = true
	provReq, _, err := translator.TranslateRequest(translator.FormatOpenAI, upstreamFmt, reqCopy)
	if err != nil {
		provReq = reqCopy
		upstreamFmt = translator.FormatOpenAI
	}
	if zedProvider == "google" {
		delete(provReq, "safetySettings")
	}

	payloadBytes, _ := json.Marshal(map[string]any{
		"provider":         zedProvider,
		"model":            model,
		"provider_request": provReq,
	})

	doZed := func(tok string) (*http.Response, error) {
		r, _ := http.NewRequestWithContext(ctx, http.MethodPost, "https://cloud.zed.dev/completions", bytes.NewReader(payloadBytes))
		r.Header.Set("Authorization", "Bearer "+tok)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Accept", "application/x-ndjson, text/event-stream, */*")
		r.Header.Set("User-Agent", "nexroute/zed")
		r.Header.Set("x-zed-version", "0.200.0")
		r.Header.Set("x-zed-client-supports-status-messages", "true")
		r.Header.Set("x-zed-client-supports-stream-ended-request-completion-status", "true")
		if sid := strAny(conn.ProviderSpecificData["systemId"]); sid != "" {
			r.Header.Set("x-zed-system-id", sid)
		}
		return client.Do(r)
	}

	resp, err := doZed(llmTok)
	if err != nil {
		return nil, upstreamFmt, "https://cloud.zed.dev/completions", err
	}
	if resp.StatusCode == 401 || resp.Header.Get("x-zed-expired-token") != "" || resp.Header.Get("x-zed-outdated-token") != "" {
		_ = resp.Body.Close()
		if freshTok, fErr := fetchZedLLMToken(ctx, client, conn, true); fErr == nil {
			resp, err = doZed(freshTok)
			if err != nil {
				return nil, upstreamFmt, "https://cloud.zed.dev/completions", err
			}
		}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return resp, upstreamFmt, "https://cloud.zed.dev/completions", nil
	}

	// Unwrap {"event": <provider-shaped-chunk>} NDJSON lines into SSE in upstreamFmt.
	sseResp := newSSEPipeResponse(func(emit func(string) error) {
		defer resp.Body.Close()
		sc := bufio.NewScanner(resp.Body)
		sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
		for sc.Scan() {
			line := strings.TrimSpace(strings.TrimRight(sc.Text(), "\r"))
			if line == "" {
				continue
			}
			line = strings.TrimSpace(strings.TrimPrefix(line, "data:"))
			if line == "[DONE]" {
				break
			}
			var wrapper map[string]any
			if json.Unmarshal([]byte(line), &wrapper) != nil {
				continue
			}
			if st, hasStatus := wrapper["status"]; hasStatus {
				if sm, ok := st.(map[string]any); ok {
					if failed, ok := sm["failed"].(map[string]any); ok {
						msg := firstNonEmptyStr(strAny(failed["message"]), strAny(failed["error"]), "zed failed")
						_ = emit("data: " + fmt.Sprintf(`{"error":{"message":%q}}`, msg) + "\n\n")
						break
					}
					if _, ended := sm["stream_ended"]; ended {
						break
					}
				} else if ss, ok := st.(string); ok && ss == "stream_ended" {
					break
				}
				continue
			}
			ev := wrapper
			if inner, ok := wrapper["event"]; ok && inner != nil {
				if m, ok := inner.(map[string]any); ok {
					ev = m
				}
			}
			b, _ := json.Marshal(ev)
			if upstreamFmt == translator.FormatClaude {
				if et := strAny(ev["type"]); et != "" {
					_ = emit("event: " + et + "\n")
				}
			}
			_ = emit("data: " + string(b) + "\n\n")
		}
		_ = emit("data: [DONE]\n\n")
	})
	return sseResp, upstreamFmt, "https://cloud.zed.dev/completions", nil
}

// ==================== Qoder / Qoder-CN (COSY + WAF Encode) ====================

const qoderRSAPublicKeyPEM = `-----BEGIN PUBLIC KEY-----
MIGfMA0GCSqGSIb3DQEBAQUAA4GNADCBiQKBgQDA8iMH5c02LilrsERw9t6Pv5Nc
4k6Pz1EaDicBMpdpxKduSZu5OANqUq8er4GM95omAGIOPOh+Nx0spthYA2BqGz+l
6HRkPJ7S236FZz73In/KVuLnwI8JJ2CbuJap8kvheCCZpmAWpb/cPx/3Vr/J6I17
XcW+ML9FoCI6AOvOzwIDAQAB
-----END PUBLIC KEY-----`

var (
	qoderModelsMu    sync.Mutex
	qoderModelsCache = map[string]struct {
		Configs   map[string]map[string]any
		ExpiresAt time.Time
	}{}
)

func qoderEncodeBody(plaintext []byte) string {
	const stdAlpha = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"
	const cusAlpha = "_doRTgHZBKcGVjlvpC,@aFSx#DPuNJme&i*MzLOEn)sUrthbf%Y^w.(kIQyXqWA!"
	std := base64.StdEncoding.EncodeToString(plaintext)
	n := len(std)
	a := n / 3
	rearranged := std[n-a:] + std[a:n-a] + std[:a]
	out := make([]byte, n)
	for i := 0; i < n; i++ {
		c := rearranged[i]
		if c == '=' {
			out[i] = '$'
		} else if idx := strings.IndexByte(stdAlpha, c); idx >= 0 {
			out[i] = cusAlpha[idx]
		} else {
			out[i] = c
		}
	}
	return string(out)
}

func pkcs7Pad16(b []byte) []byte {
	pad := 16 - (len(b) % 16)
	out := make([]byte, len(b)+pad)
	copy(out, b)
	for i := len(b); i < len(out); i++ {
		out[i] = byte(pad)
	}
	return out
}

func buildQoderCosyHeaders(body []byte, requestURL string, conn *storage.ProviderConnection, token string) (map[string]string, error) {
	psd := conn.ProviderSpecificData
	if psd == nil {
		psd = map[string]any{}
	}
	userID := firstNonEmptyStr(strAny(psd["userId"]), strAny(psd["uid"]), conn.Email, "qoder-user")
	machineID := firstNonEmptyStr(strAny(psd["machineId"]), uuid.NewString())

	aesKey := uuid.NewString()[:16]
	userInfoBytes, _ := json.Marshal(map[string]any{
		"uid":                  userID,
		"security_oauth_token": token,
		"name":                 conn.Name,
		"aid":                  "",
		"email":                conn.Email,
	})
	block, err := aes.NewCipher([]byte(aesKey))
	if err != nil {
		return nil, err
	}
	padded := pkcs7Pad16(userInfoBytes)
	encInfo := make([]byte, len(padded))
	cipher.NewCBCEncrypter(block, []byte(aesKey)).CryptBlocks(encInfo, padded)
	infoB64 := base64.StdEncoding.EncodeToString(encInfo)

	blk, _ := pem.Decode([]byte(qoderRSAPublicKeyPEM))
	if blk == nil {
		return nil, fmt.Errorf("invalid Qoder RSA public key")
	}
	pubAny, err := x509.ParsePKIXPublicKey(blk.Bytes)
	if err != nil {
		return nil, err
	}
	pubRSA := pubAny.(*rsa.PublicKey)
	rsaEnc, err := rsa.EncryptPKCS1v15(rand.Reader, pubRSA, []byte(aesKey))
	if err != nil {
		return nil, err
	}
	cosyKeyB64 := base64.StdEncoding.EncodeToString(rsaEnc)

	ts := strconv.FormatInt(time.Now().Unix(), 10)
	payloadJSON, _ := json.Marshal(map[string]any{
		"version":     "v1",
		"requestId":   uuid.NewString(),
		"info":        infoB64,
		"cosyVersion": "1.0.0",
		"ideVersion":  "",
	})
	payloadB64 := base64.StdEncoding.EncodeToString(payloadJSON)

	sigPath := ""
	if u, err := url.Parse(requestURL); err == nil {
		sigPath = strings.TrimPrefix(u.Path, "/algo")
	}
	sigInput := payloadB64 + "\n" + cosyKeyB64 + "\n" + ts + "\n" + string(body) + "\n" + sigPath
	sigSum := md5.Sum([]byte(sigInput))
	sigHex := hex.EncodeToString(sigSum[:])
	bodySum := md5.Sum(body)

	return map[string]string{
		"Authorization":         fmt.Sprintf("Bearer COSY.%s.%s", payloadB64, sigHex),
		"Cosy-Key":              cosyKeyB64,
		"Cosy-User":             userID,
		"Cosy-Date":             ts,
		"Cosy-Version":          "1.0.0",
		"Cosy-Machineid":        machineID,
		"Cosy-Machinetoken":     machineID,
		"Cosy-Machinetype":      "5",
		"Cosy-Machineos":        "x86_64_windows",
		"Cosy-Clienttype":       "5",
		"Cosy-Clientip":         "127.0.0.1",
		"Cosy-Bodyhash":         hex.EncodeToString(bodySum[:]),
		"Cosy-Bodylength":       strconv.Itoa(len(body)),
		"Cosy-Sigpath":          sigPath,
		"Cosy-Data-Policy":      "disagree",
		"Cosy-Organization-Id":  "",
		"Cosy-Organization-Tags": "",
		"Login-Version":         "v2",
		"X-Request-Id":          uuid.NewString(),
	}, nil
}

func (e *Engine) executeQoder(
	ctx context.Context,
	conn *storage.ProviderConnection,
	openaiBody map[string]any,
	model string,
	settings storage.Settings,
) (*http.Response, string, string, error) {
	isCN := strings.EqualFold(conn.Provider, "qoder-cn")
	rawTok := firstNonEmptyStr(conn.AccessToken, conn.APIKey)
	if rawTok == "" {
		return newJSONErrorResponse(http.StatusUnauthorized, "Qoder token missing", "authentication_error"), translator.FormatOpenAI, "", nil
	}

	proxyURL, noProxy := e.resolveProxyURL(conn, settings)
	client, err := buildHTTPClient(proxyURL, noProxy, 0)
	if err != nil {
		return nil, translator.FormatOpenAI, "", err
	}

	openAPIBase := "https://openapi.qoder.sh"
	chatBase := "https://api3.qoder.sh"
	if isCN {
		openAPIBase = "https://openapi.qoder.com.cn"
		chatBase = "https://gateway.qoder.com.cn"
	}

	authTok := rawTok
	if strings.HasPrefix(rawTok, "pt-") {
		exBody, _ := json.Marshal(map[string]string{"personal_token": rawTok})
		exReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, openAPIBase+"/api/v1/jobToken/exchange", bytes.NewReader(exBody))
		exReq.Header.Set("Content-Type", "application/json")
		exReq.Header.Set("Accept", "application/json")
		exReq.Header.Set("Cosy-Version", "1.0.1")
		exReq.Header.Set("Cosy-ClientType", "5")
		if exResp, exErr := client.Do(exReq); exErr == nil {
			exBytes, _ := io.ReadAll(io.LimitReader(exResp.Body, 128*1024))
			_ = exResp.Body.Close()
			var exObj map[string]any
			_ = json.Unmarshal(exBytes, &exObj)
			if jt := firstNonEmptyStr(strAny(exObj["job_token"]), strAny(exObj["token"])); jt != "" {
				authTok = jt
			} else if d, ok := exObj["data"].(map[string]any); ok {
				if jt := firstNonEmptyStr(strAny(d["job_token"]), strAny(d["token"])); jt != "" {
					authTok = jt
				}
			}
		}
	}
	if !isCN && strings.HasPrefix(authTok, "jt-") {
		chatBase = "https://api2.qoder.sh"
	}

	qoderKey := strings.TrimPrefix(strings.TrimPrefix(model, "qoder/"), "qoder-cn/")
	modelCfg := qoderLookupModelConfig(ctx, client, chatBase, conn, authTok, qoderKey)
	if modelCfg == nil {
		modelCfg = map[string]any{"key": qoderKey, "is_reasoning": false, "max_output_tokens": 32768}
	}

	msgs, _ := openaiBody["messages"].([]any)
	var sysParts []string
	var cleanMsgs []map[string]any
	for _, raw := range msgs {
		m, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if strings.ToLower(strAny(m["role"])) == "system" {
			if t := extractAnyContentText(m["content"]); t != "" {
				sysParts = append(sysParts, t)
			}
			continue
		}
		cm := translator.DeepCopyMap(m)
		cm["content"] = extractAnyContentText(m["content"])
		cleanMsgs = append(cleanMsgs, cm)
	}
	lastUser := ""
	for i := len(cleanMsgs) - 1; i >= 0; i-- {
		if strings.ToLower(strAny(cleanMsgs[i]["role"])) == "user" {
			lastUser = strAny(cleanMsgs[i]["content"])
			break
		}
	}
	tools, _ := openaiBody["tools"].([]any)
	if tools == nil {
		tools = []any{}
	}
	payloadObj := map[string]any{
		"request_id":       uuid.NewString(),
		"request_set_id":   uuid.NewString()[:16],
		"chat_record_id":   uuid.NewString()[:16],
		"session_id":       uuid.NewString()[:16],
		"stream":           true,
		"chat_task":        "FREE_INPUT",
		"is_reply":         true,
		"is_retry":         false,
		"source":           1,
		"version":          "3",
		"session_type":     "qodercli",
		"agent_id":         "agent_common",
		"task_id":          "common",
		"code_language":    "",
		"chat_prompt":      "",
		"image_urls":       nil,
		"aliyun_user_type": "",
		"system":           strings.Join(sysParts, "\n\n"),
		"messages":         cleanMsgs,
		"tools":            tools,
		"parameters":       map[string]any{"max_tokens": 32768},
		"chat_context": map[string]any{
			"chatPrompt": "",
			"imageUrls":  nil,
			"extra": map[string]any{
				"context":         []any{},
				"modelConfig":     map[string]any{"key": qoderKey, "is_reasoning": modelCfg["is_reasoning"]},
				"originalContent": lastUser,
			},
			"features": []any{},
			"text":     lastUser,
		},
		"model_config": modelCfg,
		"business": map[string]any{
			"product":  "cli",
			"version":  "1.0.0",
			"type":     "agent",
			"stage":    "start",
			"id":       uuid.NewString(),
			"name":     capHeadString(lastUser, 30),
			"begin_at": time.Now().UnixMilli(),
		},
	}
	rawJSON, _ := json.Marshal(payloadObj)
	encodedBody := []byte(qoderEncodeBody(rawJSON))

	targetURL := chatBase + "/algo/api/v2/service/pro/sse/agent_chat_generation?FetchKeys=llm_model_result&AgentId=agent_common&Encode=1"
	cosyHdrs, err := buildQoderCosyHeaders(encodedBody, targetURL, conn, authTok)
	if err != nil {
		return nil, translator.FormatOpenAI, targetURL, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, bytes.NewReader(encodedBody))
	if err != nil {
		return nil, translator.FormatOpenAI, targetURL, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	for k, v := range cosyHdrs {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, translator.FormatOpenAI, targetURL, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return resp, translator.FormatOpenAI, targetURL, nil
	}

	// Unwrap Qoder's {statusCodeValue, body} SSE envelope.
	sseResp := newSSEPipeResponse(func(emit func(string) error) {
		defer resp.Body.Close()
		sc := bufio.NewScanner(resp.Body)
		sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
		for sc.Scan() {
			line := strings.TrimRight(sc.Text(), "\r")
			if !strings.HasPrefix(line, "data:") {
				continue
			}
			dataStr := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
			if dataStr == "" {
				continue
			}
			if dataStr == "[DONE]" {
				_ = emit("data: [DONE]\n\n")
				return
			}
			var env map[string]any
			if json.Unmarshal([]byte(dataStr), &env) == nil {
				if bodyVal, hasBody := env["body"]; hasBody {
					switch bv := bodyVal.(type) {
					case string:
						bv = strings.TrimSpace(bv)
						if bv == "[DONE]" {
							_ = emit("data: [DONE]\n\n")
							return
						}
						if bv != "" {
							_ = emit("data: " + bv + "\n\n")
						}
					case map[string]any:
						b, _ := json.Marshal(bv)
						_ = emit("data: " + string(b) + "\n\n")
					}
					continue
				}
			}
			_ = emit("data: " + dataStr + "\n\n")
		}
		_ = emit("data: [DONE]\n\n")
	})
	return sseResp, translator.FormatOpenAI, targetURL, nil
}

func qoderLookupModelConfig(ctx context.Context, client *http.Client, chatBase string, conn *storage.ProviderConnection, authTok, key string) map[string]any {
	cacheKey := chatBase + ":" + conn.ID
	qoderModelsMu.Lock()
	if ent, ok := qoderModelsCache[cacheKey]; ok && time.Now().Before(ent.ExpiresAt) {
		cfg := ent.Configs[key]
		qoderModelsMu.Unlock()
		return cfg
	}
	qoderModelsMu.Unlock()

	listURL := chatBase + "/algo/api/v2/model/list"
	hdrs, err := buildQoderCosyHeaders(nil, listURL, conn, authTok)
	if err != nil {
		return nil
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, listURL, nil)
	for k, v := range hdrs {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	_ = resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil
	}
	var parsed map[string]any
	if json.Unmarshal(raw, &parsed) != nil {
		return nil
	}
	cfgs := map[string]map[string]any{}
	var arr []any
	if d, ok := parsed["data"].([]any); ok {
		arr = d
	} else if d, ok := parsed["data"].(map[string]any); ok {
		if m, ok := d["models"].([]any); ok {
			arr = m
		}
	}
	for _, item := range arr {
		if m, ok := item.(map[string]any); ok {
			k := firstNonEmptyStr(strAny(m["key"]), strAny(m["model"]), strAny(m["id"]))
			if k != "" {
				cfgs[k] = m
			}
		}
	}
	qoderModelsMu.Lock()
	qoderModelsCache[cacheKey] = struct {
		Configs   map[string]map[string]any
		ExpiresAt time.Time
	}{Configs: cfgs, ExpiresAt: time.Now().Add(30 * time.Minute)}
	qoderModelsMu.Unlock()
	return cfgs[key]
}

// ==================== CommandCode (AI SDK v5 NDJSON -> OpenAI SSE) ====================

func (e *Engine) executeCommandCode(
	ctx context.Context,
	conn *storage.ProviderConnection,
	openaiBody map[string]any,
	model string,
	settings storage.Settings,
) (*http.Response, string, string, error) {
	token := firstNonEmptyStr(conn.APIKey, conn.AccessToken)
	targetURL := firstNonEmptyStr(conn.BaseURL, "https://api.commandcode.ai/alpha/generate")
	reqBody := translator.DeepCopyMap(openaiBody)
	reqBody["model"] = model
	reqBody["stream"] = true
	b, _ := json.Marshal(reqBody)

	proxyURL, noProxy := e.resolveProxyURL(conn, settings)
	client, err := buildHTTPClient(proxyURL, noProxy, 0)
	if err != nil {
		return nil, translator.FormatOpenAI, targetURL, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, bytes.NewReader(b))
	if err != nil {
		return nil, translator.FormatOpenAI, targetURL, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("User-Agent", "cli")
	req.Header.Set("x-command-code-version", "1.96.1")
	req.Header.Set("x-cli-environment", "production")
	req.Header.Set("x-cli-surface", "cli")
	req.Header.Set("x-taste-learning", "false")
	req.Header.Set("x-session-id", uuid.NewString())
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, translator.FormatOpenAI, targetURL, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return resp, translator.FormatOpenAI, targetURL, nil
	}

	sseResp := newSSEPipeResponse(func(emit func(string) error) {
		defer resp.Body.Close()
		chunkID := "chatcmpl-cc-" + uuid.NewString()[:8]
		created := time.Now().Unix()
		sentRole := false
		toolIdx := 0
		toolByID := map[string]int{}
		var finalUsage map[string]any
		finishReason := "stop"

		emitRole := func() {
			if !sentRole {
				sentRole = true
				_ = emit(formatOpenAISSEChunk(chunkID, created, model, map[string]any{"role": "assistant", "content": ""}, nil, nil))
			}
		}

		sc := bufio.NewScanner(resp.Body)
		sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
		for sc.Scan() {
			line := strings.TrimSpace(strings.TrimRight(sc.Text(), "\r"))
			if line == "" {
				continue
			}
			line = strings.TrimSpace(strings.TrimPrefix(line, "data:"))
			if line == "" || line == "[DONE]" {
				continue
			}
			var ev map[string]any
			if json.Unmarshal([]byte(line), &ev) != nil {
				continue
			}
			switch strAny(ev["type"]) {
			case "text-delta":
				if txt := firstNonEmptyStr(strAny(ev["text"]), strAny(ev["delta"])); txt != "" {
					emitRole()
					_ = emit(formatOpenAISSEChunk(chunkID, created, model, map[string]any{"content": txt}, nil, nil))
				}
			case "reasoning-delta":
				if txt := strAny(ev["text"]); txt != "" {
					emitRole()
					_ = emit(formatOpenAISSEChunk(chunkID, created, model, map[string]any{"reasoning_content": txt}, nil, nil))
				}
			case "tool-input-start":
				tid := firstNonEmptyStr(strAny(ev["id"]), strAny(ev["toolCallId"]), uuid.NewString())
				if _, exists := toolByID[tid]; !exists {
					toolByID[tid] = toolIdx
					toolIdx++
				}
				emitRole()
				_ = emit(formatOpenAISSEChunk(chunkID, created, model, map[string]any{
					"tool_calls": []any{map[string]any{
						"index": toolByID[tid], "id": tid, "type": "function",
						"function": map[string]any{"name": strAny(ev["toolName"]), "arguments": ""},
					}},
				}, nil, nil))
			case "tool-input-delta":
				tid := strAny(ev["id"])
				if idx, ok := toolByID[tid]; ok {
					emitRole()
					_ = emit(formatOpenAISSEChunk(chunkID, created, model, map[string]any{
						"tool_calls": []any{map[string]any{
							"index": idx, "function": map[string]any{"arguments": strAny(ev["delta"])},
						}},
					}, nil, nil))
				}
			case "tool-call":
				tid := firstNonEmptyStr(strAny(ev["toolCallId"]), uuid.NewString())
				idx, ok := toolByID[tid]
				if !ok {
					idx = toolIdx
					toolByID[tid] = idx
					toolIdx++
				}
				argsBytes, _ := json.Marshal(ev["input"])
				if len(argsBytes) == 0 || string(argsBytes) == "null" {
					argsBytes = []byte("{}")
				}
				emitRole()
				_ = emit(formatOpenAISSEChunk(chunkID, created, model, map[string]any{
					"tool_calls": []any{map[string]any{
						"index": idx, "id": tid, "type": "function",
						"function": map[string]any{"name": strAny(ev["toolName"]), "arguments": string(argsBytes)},
					}},
				}, nil, nil))
			case "finish-step", "finish":
				if u, ok := ev["usage"].(map[string]any); ok {
					pt := int(firstPositiveFloat(numAny(u["promptTokens"]), numAny(u["inputTokens"]), numAny(u["prompt_tokens"])))
					ct := int(firstPositiveFloat(numAny(u["completionTokens"]), numAny(u["outputTokens"]), numAny(u["completion_tokens"])))
					finalUsage = map[string]any{"prompt_tokens": pt, "completion_tokens": ct, "total_tokens": pt + ct}
				}
				if toolIdx > 0 {
					finishReason = "tool_calls"
				}
			case "error":
				msg := firstNonEmptyStr(strAny(ev["error"]), strAny(ev["message"]), "commandcode error")
				emitRole()
				_ = emit(formatOpenAISSEChunk(chunkID, created, model, map[string]any{"content": "\n[CommandCode error] " + msg}, "stop", finalUsage))
				_ = emit("data: [DONE]\n\n")
				return
			}
		}
		emitRole()
		_ = emit(formatOpenAISSEChunk(chunkID, created, model, map[string]any{}, finishReason, finalUsage))
		_ = emit("data: [DONE]\n\n")
	})
	return sseResp, translator.FormatOpenAI, targetURL, nil
}

// ==================== GPT.me / Arena AI / Kimi Web / Gemini Web ====================

func (e *Engine) executeGPTMe(
	ctx context.Context,
	conn *storage.ProviderConnection,
	openaiBody map[string]any,
	model string,
	settings storage.Settings,
) (*http.Response, string, string, error) {
	targetURL := "https://gpt.me/api/chat"
	msgs, _ := openaiBody["messages"].([]any)
	var roleTexts []string
	var cleanMsgs []map[string]any
	for _, raw := range msgs {
		m, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		r := strings.ToLower(strAny(m["role"]))
		txt := extractAnyContentText(m["content"])
		if r == "system" || r == "developer" {
			if txt != "" {
				roleTexts = append(roleTexts, txt)
			}
			continue
		}
		if r == "tool" {
			txt = "[tool_result] " + txt
			r = "user"
		} else if r != "assistant" {
			r = "user"
		}
		if len(cleanMsgs) > 0 && cleanMsgs[len(cleanMsgs)-1]["role"] == r {
			prev, _ := cleanMsgs[len(cleanMsgs)-1]["content"].(string)
			cleanMsgs[len(cleanMsgs)-1]["content"] = prev + "\n\n" + txt
		} else {
			cleanMsgs = append(cleanMsgs, map[string]any{"role": r, "content": txt})
		}
	}
	for len(cleanMsgs) > 0 && cleanMsgs[0]["role"] != "user" {
		cleanMsgs = cleanMsgs[1:]
	}
	resolvedModel := "gpt-6-luna"
	if strings.Contains(strings.ToLower(model), "terra") || strings.Contains(strings.ToLower(model), "6.1") {
		resolvedModel = "gpt-6-1-terra"
	}
	payload := map[string]any{
		"model":    resolvedModel,
		"role":     strings.Join(roleTexts, "\n\n"),
		"messages": cleanMsgs,
	}
	b, _ := json.Marshal(payload)
	proxyURL, noProxy := e.resolveProxyURL(conn, settings)
	client, err := buildHTTPClient(proxyURL, noProxy, 0)
	if err != nil {
		return nil, translator.FormatOpenAI, targetURL, err
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "https://gpt.me")
	req.Header.Set("Referer", "https://gpt.me/")
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36")
	resp, err := client.Do(req)
	return resp, translator.FormatOpenAI, targetURL, err
}

var arenaModelMap = map[string]string{
	"gpt-5.5-instant":        "019e71ea-1e1d-740f-9c2d-dab5869ff108",
	"gpt-5.5":                "019e71ea-1e1d-740f-9c2d-dab5869ff108",
	"gemini-3.1-pro-preview": "019c7820-5480-78b6-9fef-04c0d7004054",
	"gemini-3.1-pro":         "019c7820-5480-78b6-9fef-04c0d7004054",
	"gemini-3.6-flash":       "019f90b1-c0ac-71ce-b295-487f261bf0f4",
	"gemini-3-flash":         "019b47da-49b9-7295-906c-ce44ccd30d74",
}

func (e *Engine) executeArenaAI(
	ctx context.Context,
	conn *storage.ProviderConnection,
	openaiBody map[string]any,
	model string,
	settings storage.Settings,
) (*http.Response, string, string, error) {
	token := normalizeCookieSecret(firstNonEmptyStr(conn.APIKey, conn.AccessToken))
	targetURL := "https://arena.ai/nextjs-api/stream/create-evaluation"
	if token == "" {
		return newJSONErrorResponse(http.StatusUnauthorized, "Arena AI cookie/token missing", "authentication_error"), translator.FormatOpenAI, targetURL, nil
	}
	modelID := model
	if mapped, ok := arenaModelMap[strings.ToLower(model)]; ok {
		modelID = mapped
	}
	msgs, _ := openaiBody["messages"].([]any)
	var parts []string
	for _, raw := range msgs {
		if m, ok := raw.(map[string]any); ok {
			parts = append(parts, fmt.Sprintf("%s: %s", firstNonEmptyStr(strAny(m["role"]), "user"), extractAnyContentText(m["content"])))
		}
	}
	payloadBytes, _ := json.Marshal(map[string]any{
		"id":              uuid.NewString(),
		"mode":            "direct",
		"modelAId":        modelID,
		"userMessageId":   uuid.NewString(),
		"modelAMessageId": uuid.NewString(),
		"userMessage":     map[string]any{"content": strings.Join(parts, "\n\n"), "experimental_attachments": []any{}},
		"modality":        "text",
	})

	proxyURL, noProxy := e.resolveProxyURL(conn, settings)
	client, err := buildHTTPClient(proxyURL, noProxy, 0)
	if err != nil {
		return nil, translator.FormatOpenAI, targetURL, err
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, bytes.NewReader(payloadBytes))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream, application/json, text/plain, */*")
	req.Header.Set("Origin", "https://arena.ai")
	req.Header.Set("Referer", "https://arena.ai/")
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36")
	if strings.Contains(token, "=") {
		req.Header.Set("Cookie", token)
	} else {
		req.Header.Set("Cookie", "evaluation_session="+token+"; agentic_session="+token)
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, translator.FormatOpenAI, targetURL, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return resp, translator.FormatOpenAI, targetURL, nil
	}

	sseResp := newSSEPipeResponse(func(emit func(string) error) {
		defer resp.Body.Close()
		chunkID := "chatcmpl-arn-" + uuid.NewString()[:8]
		created := time.Now().Unix()
		_ = emit(formatOpenAISSEChunk(chunkID, created, model, map[string]any{"role": "assistant", "content": ""}, nil, nil))
		sc := bufio.NewScanner(resp.Body)
		sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
		for sc.Scan() {
			line := strings.TrimSpace(strings.TrimRight(sc.Text(), "\r"))
			if line == "" || strings.HasPrefix(line, ":") {
				continue
			}
			txt := line
			if strings.HasPrefix(line, "data:") {
				d := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
				if d == "[DONE]" {
					break
				}
				var obj map[string]any
				if json.Unmarshal([]byte(d), &obj) == nil {
					txt = firstNonEmptyStr(strAny(obj["text"]), strAny(obj["content"]), strAny(obj["delta"]))
				} else {
					txt = d
				}
			}
			if txt != "" {
				_ = emit(formatOpenAISSEChunk(chunkID, created, model, map[string]any{"content": txt}, nil, nil))
			}
		}
		_ = emit(formatOpenAISSEChunk(chunkID, created, model, map[string]any{}, "stop", nil))
		_ = emit("data: [DONE]\n\n")
	})
	return sseResp, translator.FormatOpenAI, targetURL, nil
}

func (e *Engine) executeKimiWeb(
	ctx context.Context,
	conn *storage.ProviderConnection,
	openaiBody map[string]any,
	model string,
	settings storage.Settings,
) (*http.Response, string, string, error) {
	token := strings.TrimPrefix(strings.TrimSpace(firstNonEmptyStr(conn.AccessToken, conn.APIKey)), "Bearer ")
	targetURL := "https://www.kimi.ai/apiv2/kimi.gateway.chat.v1.ChatService/Chat"
	if token == "" {
		return newJSONErrorResponse(http.StatusUnauthorized, "Kimi Web token missing", "authentication_error"), translator.FormatOpenAI, targetURL, nil
	}
	msgs, _ := openaiBody["messages"].([]any)
	var promptParts []string
	for _, raw := range msgs {
		if m, ok := raw.(map[string]any); ok {
			promptParts = append(promptParts, fmt.Sprintf("%s: %s", firstNonEmptyStr(strAny(m["role"]), "user"), extractAnyContentText(m["content"])))
		}
	}
	scenario := "SCENARIO_K2"
	if strings.Contains(strings.ToLower(model), "k1.5") {
		scenario = "SCENARIO_K1_5"
	} else if strings.Contains(strings.ToLower(model), "search") {
		scenario = "SCENARIO_SEARCH"
	}
	reqObj, _ := json.Marshal(map[string]any{
		"scenario": scenario,
		"message": map[string]any{
			"role":   "user",
			"blocks": []any{map[string]any{"message_id": "", "text": map[string]any{"content": strings.Join(promptParts, "\n\n")}}},
		},
		"options": map[string]any{"thinking": strings.Contains(strings.ToLower(model), "think")},
	})
	framed := wrapFiveByteFrame(0x00, reqObj)

	proxyURL, noProxy := e.resolveProxyURL(conn, settings)
	client, err := buildHTTPClient(proxyURL, noProxy, 0)
	if err != nil {
		return nil, translator.FormatOpenAI, targetURL, err
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, bytes.NewReader(framed))
	req.Header.Set("Content-Type", "application/connect+json")
	req.Header.Set("connect-protocol-version", "1")
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Origin", "https://www.kimi.ai")
	req.Header.Set("Referer", "https://www.kimi.ai/")
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/133.0.0.0 Safari/537.36")

	resp, err := client.Do(req)
	if err != nil {
		return nil, translator.FormatOpenAI, targetURL, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return resp, translator.FormatOpenAI, targetURL, nil
	}

	sseResp := newSSEPipeResponse(func(emit func(string) error) {
		defer resp.Body.Close()
		chunkID := "chatcmpl-kweb-" + uuid.NewString()[:8]
		created := time.Now().Unix()
		_ = emit(formatOpenAISSEChunk(chunkID, created, model, map[string]any{"role": "assistant", "content": ""}, nil, nil))
		var pending []byte
		tmp := make([]byte, 32*1024)
		for {
			n, rErr := resp.Body.Read(tmp)
			if n > 0 {
				pending = append(pending, tmp[:n]...)
				off := 0
				for off+5 <= len(pending) {
					flag := pending[off]
					ln := int(binary.BigEndian.Uint32(pending[off+1 : off+5]))
					if ln < 0 || off+5+ln > len(pending) {
						break
					}
					frame := pending[off+5 : off+5+ln]
					off += 5 + ln
					if flag&0x02 != 0 {
						continue
					}
					var msg map[string]any
					if json.Unmarshal(frame, &msg) != nil {
						continue
					}
					mask := strAny(msg["mask"])
					blk, _ := msg["block"].(map[string]any)
					if blk == nil {
						continue
					}
					if strings.HasPrefix(mask, "block.text") {
						if tm, ok := blk["text"].(map[string]any); ok {
							if c := strAny(tm["content"]); c != "" {
								_ = emit(formatOpenAISSEChunk(chunkID, created, model, map[string]any{"content": c}, nil, nil))
							}
						}
					} else if strings.HasPrefix(mask, "block.think") {
						if tm, ok := blk["think"].(map[string]any); ok {
							if c := strAny(tm["content"]); c != "" {
								_ = emit(formatOpenAISSEChunk(chunkID, created, model, map[string]any{"reasoning_content": c}, nil, nil))
							}
						}
					}
				}
				pending = append([]byte(nil), pending[off:]...)
			}
			if rErr != nil {
				break
			}
		}
		_ = emit(formatOpenAISSEChunk(chunkID, created, model, map[string]any{}, "stop", nil))
		_ = emit("data: [DONE]\n\n")
	})
	return sseResp, translator.FormatOpenAI, targetURL, nil
}

var geminiSnlmRe = regexp.MustCompile(`"SNlM0e":"([^"]+)"`)

func (e *Engine) executeGeminiWeb(
	ctx context.Context,
	conn *storage.ProviderConnection,
	openaiBody map[string]any,
	model string,
	settings storage.Settings,
) (*http.Response, string, string, error) {
	cookie := normalizeCookieSecret(firstNonEmptyStr(conn.APIKey, conn.AccessToken))
	if cookie == "" {
		return newJSONErrorResponse(http.StatusUnauthorized, "Gemini Web cookie missing", "authentication_error"), translator.FormatOpenAI, "https://gemini.google.com/app", nil
	}
	if !strings.Contains(cookie, "=") {
		cookie = "__Secure-1PSID=" + cookie
	}
	proxyURL, noProxy := e.resolveProxyURL(conn, settings)
	client, err := buildHTTPClient(proxyURL, noProxy, 0)
	if err != nil {
		return nil, translator.FormatOpenAI, "https://gemini.google.com/app", err
	}

	ua := "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/146.0.0.0 Safari/537.36"
	pageReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, "https://gemini.google.com/app", nil)
	pageReq.Header.Set("Cookie", cookie)
	pageReq.Header.Set("User-Agent", ua)
	pageResp, err := client.Do(pageReq)
	if err != nil {
		return nil, translator.FormatOpenAI, "https://gemini.google.com/app", err
	}
	htmlBytes, _ := io.ReadAll(io.LimitReader(pageResp.Body, 2*1024*1024))
	_ = pageResp.Body.Close()
	m := geminiSnlmRe.FindSubmatch(htmlBytes)
	if len(m) < 2 {
		return newJSONErrorResponse(http.StatusUnauthorized, "Gemini Web cookie expired (SNlM0e not found)", "authentication_error"), translator.FormatOpenAI, "https://gemini.google.com/app", nil
	}
	atToken := string(m[1])

	modelHex := "56fdd199312815e2" // flash
	lowM := strings.ToLower(model)
	switch {
	case strings.Contains(lowM, "pro"):
		modelHex = "e6fa609c3fa255c0"
	case strings.Contains(lowM, "lite"):
		modelHex = "8c46e95b1a07cecc"
	case strings.Contains(lowM, "argon"):
		modelHex = "95a4c0abcba24364"
	}

	msgs, _ := openaiBody["messages"].([]any)
	var parts []string
	for _, raw := range msgs {
		if mObj, ok := raw.(map[string]any); ok {
			parts = append(parts, fmt.Sprintf("%s: %s", firstNonEmptyStr(strAny(mObj["role"]), "user"), extractAnyContentText(mObj["content"])))
		}
	}
	innerArr := make([]any, 97)
	innerArr[0] = []any{strings.Join(parts, "\n\n"), 0, nil, nil, nil, nil, 0}
	innerArr[1] = []any{"en"}
	innerArr[2] = []any{"", "", "", nil, nil, nil, nil, nil, nil, ""}
	innerJSON, _ := json.Marshal(innerArr)
	freqBytes, _ := json.Marshal([]any{nil, string(innerJSON)})

	form := url.Values{}
	form.Set("f.req", string(freqBytes))
	form.Set("at", atToken)

	streamURL := "https://gemini.google.com/_/BardChatUi/data/assistant.lamda.BardFrontendService/StreamGenerate?rt=c"
	sReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, streamURL, strings.NewReader(form.Encode()))
	sReq.Header.Set("Content-Type", "application/x-www-form-urlencoded;charset=UTF-8")
	sReq.Header.Set("Cookie", cookie)
	sReq.Header.Set("User-Agent", ua)
	sReq.Header.Set("x-goog-ext-525001261-jspb", fmt.Sprintf(`[1,null,null,null,%q,null,null,0,[4],null,null,1]`, modelHex))

	sResp, err := client.Do(sReq)
	if err != nil {
		return nil, translator.FormatOpenAI, streamURL, err
	}
	if sResp.StatusCode < 200 || sResp.StatusCode >= 300 {
		return sResp, translator.FormatOpenAI, streamURL, nil
	}

	sseResp := newSSEPipeResponse(func(emit func(string) error) {
		defer sResp.Body.Close()
		chunkID := "chatcmpl-gweb-" + uuid.NewString()[:8]
		created := time.Now().Unix()
		_ = emit(formatOpenAISSEChunk(chunkID, created, model, map[string]any{"role": "assistant", "content": ""}, nil, nil))
		rawBody, _ := io.ReadAll(io.LimitReader(sResp.Body, 4*1024*1024))
		bestText := ""
		for _, line := range strings.Split(string(rawBody), "\n") {
			line = strings.TrimSpace(line)
			if !strings.HasPrefix(line, "[") {
				continue
			}
			var outer []any
			if json.Unmarshal([]byte(line), &outer) != nil {
				continue
			}
			for _, item := range outer {
				row, ok := item.([]any)
				if !ok || len(row) < 3 {
					continue
				}
				innerStr, _ := row[2].(string)
				var inner []any
				if innerStr == "" || json.Unmarshal([]byte(innerStr), &inner) != nil || len(inner) < 5 {
					continue
				}
				cands, _ := inner[4].([]any)
				if len(cands) > 0 {
					if c0, ok := cands[0].([]any); ok && len(c0) > 1 {
						if txtParts, ok := c0[1].([]any); ok && len(txtParts) > 0 {
							if txt, ok := txtParts[0].(string); ok && len(txt) > len(bestText) {
								bestText = txt
							}
						}
					}
				}
			}
		}
		if bestText != "" {
			_ = emit(formatOpenAISSEChunk(chunkID, created, model, map[string]any{"content": bestText}, nil, nil))
		}
		_ = emit(formatOpenAISSEChunk(chunkID, created, model, map[string]any{}, "stop", nil))
		_ = emit("data: [DONE]\n\n")
	})
	return sseResp, translator.FormatOpenAI, streamURL, nil
}

func normalizeCookieSecret(raw string) string {
	s := strings.TrimSpace(raw)
	if strings.HasPrefix(s, "{") {
		var parsed map[string]any
		if json.Unmarshal([]byte(s), &parsed) == nil {
			if cMap, ok := parsed["cookies"].(map[string]any); ok {
				parsed = cMap
			}
			if v := firstNonEmptyStr(strAny(parsed["token"]), strAny(parsed["value"]), strAny(parsed["apiKey"])); v != "" {
				return v
			}
			var pairs []string
			for k, v := range parsed {
				if sv, ok := v.(string); ok && strings.TrimSpace(sv) != "" {
					pairs = append(pairs, k+"="+strings.TrimSpace(sv))
				}
			}
			if len(pairs) > 0 {
				return strings.Join(pairs, "; ")
			}
		}
	}
	return strings.Trim(strings.TrimSpace(strings.TrimPrefix(s, "Bearer ")), `"'`)
}
