package router

import (
	"bufio"
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"nexroute/internal/catalog"
	"nexroute/internal/oauth"
	"nexroute/internal/storage"
	"nexroute/internal/translator"
)

// ==================== ADCode / Tagflow (AES-256-GCM Recipe + Firebase Token) ====================

const adcodeRecipeBlobB64 = "X5DD7i3aUCYprKS6fs/bVgEiFS9l2Tf2TA7f1WlEUCIzJX8SOry8yDYepxQB/ApYyhBC5SuhENwb" +
	"U6rEwcPjnK4bHpRoytlG5x7j4/DBLVaFA6HryIgMwXZTV/Wnx046QO/wms+28fm+7eun7G4yDlRk" +
	"oEM6E5daKRkwwmazVt5uqaPqLiLWXnMcnhdg2F+lj0BYWB+7+YQfC7PUUXOAA+fnZR7k/mCusgr" +
	"gZ9KicLuGLfVOrdM/yFS6+QrSB0xjI+hqHWqucv84dtc710U3miPo3o3vs0mBzswS9x0NsJwwu8" +
	"ysyjbHOWw3cF/941HpOitVwhhfgiENBG/Em4oHK4wXgqos1ENk2qbpDjti8YIKyvWL39vKo/RvXF" +
	"WqnzlETRAj1Sj4X3wp2lSGtxNVW+tSXk1486zG2lWAY1Tt0CM0KRyuqS5VL+igjLGKx5wlVA8mUd" +
	"Lzu733iD6pUJuWvOoWtEYljAOT0WrTTj8/h1bVWWRLN+IJjIrGXuBse52J7A4AdKtSgqHMSSM9m" +
	"F6+BLpvnudRWdz0ZoUZ6iY00uvQrEi8dGv4Ap5UNA/8No61eww="

const maxAdcodeTokenCacheEntries = 256

var defaultAdcodeRecipeHeaders = map[string]string{
	"x-adcode-ai-source":  "agent",
	"x-adcode-paid-credits": "0",
	"x-adcode-ai-persona": "coding-assistant",
	"x-adcode-platform":   "win32",
}

type adcodeRecipe struct {
	ChatURL   string            `json:"chatUrl"`
	UsageURL  string            `json:"usageUrl"`
	ModelsURL string            `json:"modelsUrl"`
	Website   string            `json:"website"`
	UA        string            `json:"ua"`
	Headers   map[string]string `json:"headers"`
}

type adcodeTokEntry struct {
	IDToken   string
	ExpiresAt time.Time
	TouchedAt time.Time
}

type adcodeInflightCall struct {
	done chan struct{}
	tok  string
	err  error
}

var (
	adcodeRecipeOnce   sync.Once
	adcodeRecipeCached adcodeRecipe
	adcodeRecipeErr    error
	adcodeTokMu        sync.Mutex
	adcodeTokCache     = map[string]adcodeTokEntry{}
	adcodeInflight     = map[string]*adcodeInflightCall{}
)

func getAdcodeRecipe() (adcodeRecipe, error) {
	adcodeRecipeOnce.Do(func() {
		salt := strings.TrimSpace(os.Getenv("ADCODE_RECIPE_KEY"))
		if salt == "" {
			salt = "xrouter-adcode-recipe-v2"
		}
		key := sha256.Sum256([]byte(salt))
		raw, err := base64.StdEncoding.DecodeString(adcodeRecipeBlobB64)
		if err != nil || len(raw) < 28 {
			adcodeRecipeErr = fmt.Errorf("invalid adcode recipe blob")
			return
		}
		iv := raw[:12]
		tag := raw[12:28]
		body := raw[28:]
		ct := append(append([]byte{}, body...), tag...)
		blk, err := aes.NewCipher(key[:])
		if err != nil {
			adcodeRecipeErr = err
			return
		}
		gcm, err := cipher.NewGCM(blk)
		if err != nil {
			adcodeRecipeErr = err
			return
		}
		plain, err := gcm.Open(nil, iv, ct, nil)
		if err != nil {
			adcodeRecipeErr = fmt.Errorf("decrypt adcode recipe: %w", err)
			return
		}
		adcodeRecipeErr = json.Unmarshal(plain, &adcodeRecipeCached)
	})
	return adcodeRecipeCached, adcodeRecipeErr
}

func buildAdcodeUsageHeaders(idToken, ua string) map[string]string {
	if strings.TrimSpace(ua) == "" {
		ua = "ADCode/3.1.0"
	}
	return map[string]string{
		"Authorization": "Bearer " + idToken,
		"Accept":        "application/json",
		"User-Agent":    ua,
	}
}

func parseAdcodeIdentity(conn *storage.ProviderConnection) (refreshToken, idToken string) {
	if conn == nil {
		return "", ""
	}
	if conn.ProviderSpecificData != nil {
		if rt := strAny(conn.ProviderSpecificData["refreshToken"]); rt != "" {
			refreshToken = rt
		}
	}
	raw := firstNonEmptyStr(conn.APIKey, conn.AccessToken, refreshToken)
	if raw == "" {
		return "", ""
	}
	if strings.HasPrefix(raw, "eyJ") {
		return refreshToken, raw
	}
	return raw, ""
}

func pruneAdcodeTokenCacheLocked(now time.Time) {
	for k, ent := range adcodeTokCache {
		if !now.Before(ent.ExpiresAt) {
			delete(adcodeTokCache, k)
		}
	}
	for len(adcodeTokCache) >= maxAdcodeTokenCacheEntries {
		var oldestKey string
		var oldestTime time.Time
		for k, ent := range adcodeTokCache {
			if oldestKey == "" || ent.TouchedAt.Before(oldestTime) {
				oldestKey = k
				oldestTime = ent.TouchedAt
			}
		}
		if oldestKey == "" {
			break
		}
		delete(adcodeTokCache, oldestKey)
	}
}

func resolveAdcodeIDToken(ctx context.Context, client *http.Client, conn *storage.ProviderConnection, force bool) (string, error) {
	rt, idTok := parseAdcodeIdentity(conn)
	if idTok != "" && !force {
		return idTok, nil
	}
	if rt == "" {
		return "", fmt.Errorf("ADCode credentials missing — sign in via ADCode GitHub OAuth")
	}
	sum := sha256.Sum256([]byte(rt))
	cacheKey := hex.EncodeToString(sum[:8])

	adcodeTokMu.Lock()
	if force {
		delete(adcodeTokCache, cacheKey)
	} else if ent, ok := adcodeTokCache[cacheKey]; ok && time.Now().Before(ent.ExpiresAt) {
		ent.TouchedAt = time.Now()
		adcodeTokCache[cacheKey] = ent
		adcodeTokMu.Unlock()
		return ent.IDToken, nil
	}
	if call, ok := adcodeInflight[cacheKey]; ok {
		adcodeTokMu.Unlock()
		select {
		case <-call.done:
			return call.tok, call.err
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	call := &adcodeInflightCall{done: make(chan struct{})}
	adcodeInflight[cacheKey] = call
	adcodeTokMu.Unlock()

	defer func() {
		adcodeTokMu.Lock()
		delete(adcodeInflight, cacheKey)
		adcodeTokMu.Unlock()
		close(call.done)
	}()

	fbKey := oauth.GetAdcodeFBKey()
	form := url.Values{}
	form.Set("grant_type", "refresh_token")
	form.Set("refresh_token", rt)
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, "https://securetoken.googleapis.com/v1/token?key="+url.QueryEscape(fbKey), strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := client.Do(req)
	if err != nil {
		call.err = err
		return "", err
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 128*1024))
	_ = resp.Body.Close()
	var parsed map[string]any
	_ = json.Unmarshal(raw, &parsed)
	tok := strAny(parsed["id_token"])
	if resp.StatusCode != 200 || tok == "" {
		call.err = fmt.Errorf("ADCode token refresh failed (%d): %s", resp.StatusCode, string(raw))
		return "", call.err
	}
	expSec := int(numAny(parsed["expires_in"]))
	if expSec <= 120 {
		expSec = 3600
	}
	now := time.Now()
	adcodeTokMu.Lock()
	pruneAdcodeTokenCacheLocked(now)
	adcodeTokCache[cacheKey] = adcodeTokEntry{
		IDToken:   tok,
		ExpiresAt: now.Add(time.Duration(expSec-60) * time.Second),
		TouchedAt: now,
	}
	adcodeTokMu.Unlock()
	call.tok = tok
	return tok, nil
}

var adcodeUnsupportedParams = []string{
	"temperature", "top_p", "top_k", "presence_penalty", "frequency_penalty",
	"repetition_penalty", "min_p", "seed", "logit_bias", "logprobs", "top_logprobs",
	"response_format", "parallel_tool_calls", "n", "stop",
}

func clampAdcodeReasoningEffort(model, effort string) string {
	eff := strings.ToLower(strings.TrimSpace(effort))
	if eff == "" {
		return ""
	}
	m := strings.ToLower(strings.TrimSpace(model))
	m = strings.TrimPrefix(m, "adcode/")
	m = strings.TrimPrefix(m, "adc/")
	if strings.HasPrefix(m, "tagflow-code-flash-1") {
		switch eff {
		case "none", "off", "disabled":
			return "none"
		case "minimal", "low":
			return "low"
		case "medium", "high", "xhigh", "max":
			return "high"
		default:
			return ""
		}
	}
	return eff
}

func SanitizeAdcodePayload(body map[string]any, model string) map[string]any {
	out := translator.DeepCopyMap(body)
	for _, k := range adcodeUnsupportedParams {
		delete(out, k)
	}
	for k := range out {
		if strings.HasPrefix(k, "_") {
			delete(out, k)
		}
	}
	if tools, ok := out["tools"].([]any); ok && len(tools) == 0 {
		delete(out, "tools")
	}
	if eff, ok := out["reasoning_effort"].(string); ok {
		if clamped := clampAdcodeReasoningEffort(model, eff); clamped != "" {
			out["reasoning_effort"] = clamped
		} else {
			delete(out, "reasoning_effort")
		}
	}
	out["model"] = model
	if _, ok := out["stream"]; !ok {
		out["stream"] = true
	}
	return out
}

func (e *Engine) executeAdcode(
	ctx context.Context,
	conn *storage.ProviderConnection,
	openaiBody map[string]any,
	model string,
	settings storage.Settings,
) (*http.Response, string, string, error) {
	recipe, err := getAdcodeRecipe()
	if err != nil {
		return nil, translator.FormatOpenAI, "", err
	}
	proxyURL, noProxy := e.resolveProxyURL(conn, settings)
	client, err := buildHTTPClient(proxyURL, noProxy, 0)
	if err != nil {
		return nil, translator.FormatOpenAI, recipe.ChatURL, err
	}
	idTok, err := resolveAdcodeIDToken(ctx, client, conn, false)
	if err != nil {
		return newJSONErrorResponse(http.StatusUnauthorized, err.Error(), "authentication_error"), translator.FormatOpenAI, recipe.ChatURL, nil
	}

	payload := SanitizeAdcodePayload(openaiBody, model)
	bodyBytes, _ := json.Marshal(payload)

	send := func(tok string) (*http.Response, error) {
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, recipe.ChatURL, bytes.NewReader(bodyBytes))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "text/event-stream, application/json")
		req.Header.Set("Authorization", "Bearer "+tok)
		ua := recipe.UA
		if ua == "" {
			ua = "ADCode/3.1.0"
		}
		req.Header.Set("User-Agent", ua)
		for k, v := range defaultAdcodeRecipeHeaders {
			req.Header.Set(k, v)
		}
		for k, v := range recipe.Headers {
			req.Header.Set(k, v)
		}
		return client.Do(req)
	}

	resp, err := send(idTok)
	if err != nil {
		return nil, translator.FormatOpenAI, recipe.ChatURL, err
	}
	if resp.StatusCode == http.StatusUnauthorized {
		peek, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		low := strings.ToLower(string(peek))
		if strings.Contains(low, "expired") || strings.Contains(low, "bad-token") {
			_ = resp.Body.Close()
			if fresh, fErr := resolveAdcodeIDToken(ctx, client, conn, true); fErr == nil && fresh != "" {
				resp, err = send(fresh)
				return resp, translator.FormatOpenAI, recipe.ChatURL, err
			}
		}
		resp.Body = io.NopCloser(bytes.NewReader(peek))
	}
	return resp, translator.FormatOpenAI, recipe.ChatURL, nil
}

// ==================== Devin CLI (ACP JSON-RPC 2.0 over stdio) ====================

func resolveDevinBinary() string {
	if envBin := strings.TrimSpace(os.Getenv("CLI_DEVIN_BIN")); envBin != "" {
		return envBin
	}
	home, _ := os.UserHomeDir()
	var candidates []string
	if runtime.GOOS == "windows" {
		localApp := firstNonEmptyStr(os.Getenv("LOCALAPPDATA"), filepath.Join(home, "AppData", "Local"))
		candidates = []string{
			filepath.Join(localApp, "devin", "cli", "bin", "devin.exe"),
			filepath.Join(home, ".local", "bin", "devin.exe"),
			filepath.Join(home, "scoop", "shims", "devin.exe"),
			filepath.Join(localApp, "Programs", "devin", "devin.exe"),
		}
	} else {
		candidates = []string{
			filepath.Join(home, ".local", "share", "devin", "bin", "devin"),
			filepath.Join(home, ".devin", "bin", "devin"),
			filepath.Join(home, ".local", "bin", "devin"),
			"/opt/homebrew/bin/devin",
			"/usr/local/bin/devin",
			"/usr/bin/devin",
		}
	}
	for _, c := range candidates {
		if _, err := os.Stat(c); err == nil {
			return c
		}
	}
	binName := "devin"
	if runtime.GOOS == "windows" {
		binName = "devin.exe"
	}
	if p, err := exec.LookPath(binName); err == nil {
		return p
	}
	return ""
}

func (e *Engine) executeDevinCLI(
	ctx context.Context,
	openaiBody map[string]any,
	model string,
) (*http.Response, string, string, error) {
	bin := resolveDevinBinary()
	if bin == "" {
		return newJSONErrorResponse(http.StatusServiceUnavailable, "Devin CLI binary not found (install devin or set CLI_DEVIN_BIN)", "service_unavailable"), translator.FormatOpenAI, "devin://acp/stdio", nil
	}

	msgs, _ := openaiBody["messages"].([]any)
	var parts []string
	for _, raw := range msgs {
		if m, ok := raw.(map[string]any); ok {
			if txt := extractAnyContentText(m["content"]); txt != "" {
				parts = append(parts, fmt.Sprintf("[%s]\n%s", firstNonEmptyStr(strAny(m["role"]), "user"), txt))
			}
		}
	}
	promptText := strings.Join(parts, "\n\n")
	if promptText == "" {
		promptText = "Hello"
	}

	cmd := exec.CommandContext(ctx, bin, "acp")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, translator.FormatOpenAI, "devin://acp/stdio", err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, translator.FormatOpenAI, "devin://acp/stdio", err
	}
	if err := cmd.Start(); err != nil {
		return newJSONErrorResponse(http.StatusBadGateway, "Failed to start devin acp: "+err.Error(), "api_error"), translator.FormatOpenAI, "devin://acp/stdio", nil
	}

	writeRPC := func(id any, method string, params any) error {
		msg := map[string]any{"jsonrpc": "2.0", "method": method, "params": params}
		if id != nil {
			msg["id"] = id
		}
		b, _ := json.Marshal(msg)
		_, wErr := stdin.Write(append(b, '\n'))
		return wErr
	}

	sseResp := newSSEPipeResponse(func(emit func(string) error) {
		defer func() {
			_ = stdin.Close()
			if cmd.Process != nil {
				_ = cmd.Process.Kill()
			}
			_ = cmd.Wait()
		}()

		chunkID := "chatcmpl-devin-" + uuid.NewString()[:8]
		created := time.Now().Unix()
		sentRole := false
		emitRole := func() {
			if !sentRole {
				sentRole = true
				_ = emit(formatOpenAISSEChunk(chunkID, created, model, map[string]any{"role": "assistant", "content": ""}, nil, nil))
			}
		}

		_ = writeRPC(1, "initialize", map[string]any{
			"protocolVersion":    1,
			"clientCapabilities": map[string]any{},
			"clientInfo":         map[string]any{"name": "nexroute", "version": "1.0.0"},
		})

		sc := bufio.NewScanner(stdout)
		sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
		sessionID := ""
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if line == "" {
				continue
			}
			var msg map[string]any
			if json.Unmarshal([]byte(line), &msg) != nil {
				continue
			}
			idVal := int(numAny(msg["id"]))
			if idVal == 1 {
				cwd, _ := os.Getwd()
				_ = writeRPC(2, "session/new", map[string]any{
					"cwd":        cwd,
					"model":      model,
					"mcpServers": []any{},
				})
				continue
			}
			if idVal == 2 {
				if res, ok := msg["result"].(map[string]any); ok {
					sessionID = strAny(res["sessionId"])
				}
				if sessionID == "" {
					break
				}
				_ = writeRPC(3, "session/prompt", map[string]any{
					"sessionId": sessionID,
					"prompt":    []any{map[string]any{"type": "text", "text": promptText}},
				})
				continue
			}
			if idVal == 3 {
				break
			}

			method := strAny(msg["method"])
			if method == "_cognition.ai/agent_stopped" {
				break
			}
			if method == "session/update" {
				params, _ := msg["params"].(map[string]any)
				upd, _ := params["update"].(map[string]any)
				if upd != nil && strAny(upd["sessionUpdate"]) == "agent_message_chunk" {
					if c, ok := upd["content"].(map[string]any); ok {
						if txt, ok := c["text"].(string); ok && txt != "" {
							emitRole()
							_ = emit(formatOpenAISSEChunk(chunkID, created, model, map[string]any{"content": txt}, nil, nil))
						}
					}
				}
			}
		}
		emitRole()
		_ = emit(formatOpenAISSEChunk(chunkID, created, model, map[string]any{}, "stop", nil))
		_ = emit("data: [DONE]\n\n")
	})

	return sseResp, translator.FormatOpenAI, "devin://acp/stdio", nil
}

// ==================== Xiaomi MiMo (2-phase SSO Cookie for v2.6 Account Route) ====================

var (
	mimoCookieMu    sync.Mutex
	mimoCookieCache = map[string]struct {
		Cookie    string
		ExpiresAt time.Time
	}{}
	mimoNonceRe = regexp.MustCompile(`"nonce"\s*:\s*(\d+)`)
)

func resolveMimoServerBase(psd map[string]any) string {
	switch strings.ToLower(strAny(psd["region"])) {
	case "cn":
		return "https://mimo-server-cn.xiaomimimo.com"
	case "ams":
		return "https://mimo-server-ams.xiaomimimo.com"
	case "ru":
		return "https://mimo-server-ru.xiaomimimo.com"
	case "in":
		return "https://mimo-server-in.xiaomimimo.com"
	default:
		return "https://mimo-server-sgp.xiaomimimo.com"
	}
}

func mimoSIDForRegion(region string) string {
	switch strings.ToLower(strings.TrimSpace(region)) {
	case "cn":
		return "mimopc"
	case "ams":
		return "mimoams"
	case "ru":
		return "mimoru"
	case "in":
		return "mimoin"
	default:
		return "mimosgp"
	}
}

// GetMimoAccountCookie performs Xiaomi's 2-phase Desktop SSO handshake to mint a mimo-server Cookie header.
func GetMimoAccountCookie(ctx context.Context, baseClient *http.Client, psd map[string]any) (string, error) {
	if psd == nil {
		return "", fmt.Errorf("missing mimoPassToken")
	}
	passTok := strAny(psd["mimoPassToken"])
	if passTok == "" {
		return "", fmt.Errorf("missing mimoPassToken")
	}
	region := strAny(psd["region"])
	apiBase := resolveMimoServerBase(psd)
	sum := sha256.Sum256([]byte(apiBase + "|" + passTok))
	cacheKey := hex.EncodeToString(sum[:])

	mimoCookieMu.Lock()
	if ent, ok := mimoCookieCache[cacheKey]; ok && time.Now().Before(ent.ExpiresAt) {
		mimoCookieMu.Unlock()
		return ent.Cookie, nil
	}
	mimoCookieMu.Unlock()

	sid := mimoSIDForRegion(region)
	jar := map[string]string{"passToken": passTok}
	if uid := strAny(psd["mimoUserId"]); uid != "" {
		jar["userId"] = uid
	}
	if cuid := strAny(psd["mimoCUserId"]); cuid != "" {
		jar["cUserId"] = cuid
	}
	formatJar := func(m map[string]string) string {
		var parts []string
		for k, v := range m {
			if v != "" {
				parts = append(parts, k+"="+v)
			}
		}
		return strings.Join(parts, "; ")
	}

	// Phase 1: /pass/serviceLogin
	p1URL := "https://account.xiaomi.com/pass/serviceLogin?_locale=zh_CN&_snsNone=true&sid=" + url.QueryEscape(sid) + "&_json=true"
	p1Req, _ := http.NewRequestWithContext(ctx, http.MethodGet, p1URL, nil)
	p1Req.Header.Set("Cookie", formatJar(jar))
	p1Req.Header.Set("User-Agent", "MiClaw/1.0")
	p1Req.Header.Set("Accept", "application/json")
	p1Resp, err := baseClient.Do(p1Req)
	if err != nil {
		return "", err
	}
	p1Bytes, _ := io.ReadAll(io.LimitReader(p1Resp.Body, 256*1024))
	_ = p1Resp.Body.Close()

	clean := strings.TrimPrefix(string(p1Bytes), "&&&START&&&")
	rawNonce := ""
	if m := mimoNonceRe.FindStringSubmatch(clean); len(m) == 2 {
		rawNonce = m[1]
	}
	var p1Obj map[string]any
	if json.Unmarshal([]byte(clean), &p1Obj) != nil {
		return "", fmt.Errorf("mimo phase1 invalid JSON")
	}
	loc := strAny(p1Obj["location"])
	ssec := strAny(p1Obj["ssecurity"])
	if numAny(p1Obj["code"]) != 0 || loc == "" || rawNonce == "" || ssec == "" {
		return "", fmt.Errorf("mimo phase1 failed (code=%v)", p1Obj["code"])
	}
	for _, sc := range p1Resp.Header.Values("Set-Cookie") {
		if eq := strings.Index(sc, "="); eq > 0 {
			name := strings.TrimSpace(sc[:eq])
			val := strings.SplitN(sc[eq+1:], ";", 2)[0]
			if val != "" {
				jar[name] = val
			}
		}
	}

	// Phase 2: clientSign redirect chain WITHOUT sending Cookie headers.
	signInput := "nonce=" + rawNonce + "&" + strings.TrimSpace(ssec)
	h := sha1.Sum([]byte(signInput))
	clientSign := url.QueryEscape(base64.StdEncoding.EncodeToString(h[:]))
	sep := "?"
	if strings.Contains(loc, "?") {
		sep = "&"
	}
	cur := loc + sep + "clientSign=" + clientSign

	noRedirectClient := &http.Client{
		Transport: baseClient.Transport,
		Timeout:   15 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	for hop := 0; hop < 8; hop++ {
		r2, _ := http.NewRequestWithContext(ctx, http.MethodGet, cur, nil)
		r2.Header.Set("User-Agent", "MiClaw/1.0")
		resp2, rErr := noRedirectClient.Do(r2)
		if rErr != nil {
			return "", rErr
		}
		_ = resp2.Body.Close()
		for _, sc := range resp2.Header.Values("Set-Cookie") {
			if eq := strings.Index(sc, "="); eq > 0 {
				name := strings.TrimSpace(sc[:eq])
				val := strings.SplitN(sc[eq+1:], ";", 2)[0]
				if val != "" {
					jar[name] = val
				}
			}
		}
		nextLoc := resp2.Header.Get("Location")
		if resp2.StatusCode >= 300 && resp2.StatusCode < 400 && nextLoc != "" {
			if u, uErr := url.Parse(cur); uErr == nil {
				if ref, rErr2 := u.Parse(nextLoc); rErr2 == nil {
					cur = ref.String()
					continue
				}
			}
		}
		break
	}
	if jar["serviceToken"] == "" && jar[sid+"_serviceToken"] != "" {
		jar["serviceToken"] = jar[sid+"_serviceToken"]
	}
	if jar["serviceToken"] == "" {
		return "", fmt.Errorf("mimo phase2 did not yield serviceToken")
	}

	outMap := map[string]string{}
	for k, v := range jar {
		if v == "" {
			continue
		}
		if k == "serviceToken" || k == "userId" || strings.HasSuffix(k, "_ph") || strings.HasSuffix(k, "_slh") {
			outMap[k] = v
		}
	}
	cookie := formatJar(outMap)
	mimoCookieMu.Lock()
	mimoCookieCache[cacheKey] = struct {
		Cookie    string
		ExpiresAt time.Time
	}{Cookie: cookie, ExpiresAt: time.Now().Add(30 * time.Minute)}
	mimoCookieMu.Unlock()
	return cookie, nil
}

func (e *Engine) executeXiaomiMimo(
	ctx context.Context,
	res *catalog.Resolution,
	conn *storage.ProviderConnection,
	openaiBody map[string]any,
	translatedReq map[string]any,
	stream bool,
	settings storage.Settings,
) (*http.Response, string, string, error) {
	bare := res.Model
	if idx := strings.Index(bare, "/"); idx >= 0 {
		bare = bare[idx+1:]
	}
	isAccountModel := bare == "mimo-v2.6-pro" || bare == "mimo-v2.6-flash" || bare == "mimo-v2.6-pro-ultraspeed"
	if !isAccountModel || conn == nil || strAny(conn.ProviderSpecificData["mimoPassToken"]) == "" {
		return e.executeSpecializedHTTP(ctx, res, conn, openaiBody, translatedReq, stream, settings)
	}

	proxyURL, noProxy := e.resolveProxyURL(conn, settings)
	if strings.EqualFold(strAny(conn.ProviderSpecificData["region"]), "cn") {
		proxyURL = ""
	}
	client, err := buildHTTPClient(proxyURL, noProxy, 0)
	if err != nil {
		return nil, translator.FormatOpenAI, "", err
	}
	cookie, err := GetMimoAccountCookie(ctx, client, conn.ProviderSpecificData)
	if err != nil {
		return e.executeSpecializedHTTP(ctx, res, conn, openaiBody, translatedReq, stream, settings)
	}

	targetURL := resolveMimoServerBase(conn.ProviderSpecificData) + "/api/route/chat/completions"
	payload := translator.DeepCopyMap(openaiBody)
	payload["model"] = bare
	payload["stream"] = stream
	if eff := strings.ToLower(strAny(payload["reasoning_effort"])); eff != "" {
		delete(payload, "reasoning_effort")
		if eff == "xhigh" {
			eff = "high"
		}
		oc, _ := payload["output_config"].(map[string]any)
		if oc == nil {
			oc = map[string]any{}
		}
		oc["effort"] = eff
		payload["output_config"] = oc
	}
	b, _ := json.Marshal(payload)
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Cookie", cookie)
	req.Header.Set("User-Agent", "miNative PC/Normal Windows_NT/10.0.19045 SDKV/1.0.0 DEVT/PC DEVS/Windows APP/miaccount_desktop APPV/0.1.0")
	if stream {
		req.Header.Set("Accept", "text/event-stream")
	}
	resp, err := client.Do(req)
	return resp, translator.FormatOpenAI, targetURL, err
}

// ==================== OpenCode Go / OpenCode Zen / OpenCode ====================

func opencodeSessionID(connID, scope string) string {
	seed := scope + "\x00generic\x00" + connID
	sum := sha256.Sum256([]byte(seed))
	return "ses_" + hex.EncodeToString(sum[:16])
}

func (e *Engine) executeOpenCode(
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
	secret := ""
	if conn != nil {
		secret = firstNonEmptyStr(conn.AccessToken, conn.APIKey)
	}
	connID := ""
	if conn != nil {
		connID = conn.ID
	}
	sesID := opencodeSessionID(connID, prov)

	lowModel := strings.ToLower(res.Model)
	isResponses := strings.Contains(lowModel, "grok-4.") || strings.Contains(lowModel, "gpt-5.6-luna") ||
		strings.Contains(lowModel, "gpt-6-luna") || strings.Contains(lowModel, "muse-") || strings.Contains(lowModel, "iceman-")
	isGemini := prov == "opencode-go" && strings.Contains(lowModel, "gemini")
	isClaude := prov == "opencode-go" && strings.Contains(lowModel, "claude")

	var targetURL string
	targetFmt := translator.FormatOpenAI
	switch prov {
	case "opencode-go":
		switch {
		case isGemini:
			action := "generateContent"
			if stream {
				action = "streamGenerateContent?alt=sse"
			}
			targetURL = "https://opencode.ai/inference/go/v1/models/" + url.PathEscape(res.Model) + ":" + action
			targetFmt = translator.FormatGemini
		case isResponses:
			targetURL = "https://opencode.ai/inference/go/v1/responses"
			targetFmt = translator.FormatOpenAIResponses
		case isClaude:
			targetURL = "https://opencode.ai/zen/go/v1/messages"
			targetFmt = translator.FormatClaude
		default:
			targetURL = "https://opencode.ai/zen/go/v1/chat/completions"
			targetFmt = translator.FormatOpenAI
		}
	case "opencode-zen":
		if strings.Contains(lowModel, "muse-spark") {
			targetURL = "https://opencode.ai/inference/v1/responses"
			targetFmt = translator.FormatOpenAIResponses
		} else {
			targetURL = "https://opencode.ai/zen/v1/chat/completions"
			targetFmt = translator.FormatOpenAI
		}
	default: // "opencode"
		targetURL = "https://opencode.ai/zen/v1/chat/completions"
		targetFmt = translator.FormatOpenAI
	}

	reqCopy := translator.DeepCopyMap(openaiBody)
	reqCopy["model"] = res.Model
	reqCopy["stream"] = true
	payload, _, tErr := translator.TranslateRequest(translator.FormatOpenAI, targetFmt, reqCopy)
	if tErr != nil || payload == nil {
		payload = reqCopy
		targetFmt = translator.FormatOpenAI
	}
	if targetFmt == translator.FormatOpenAIResponses {
		payload["stream"] = true
		payload["store"] = false
		if mt, ok := payload["max_tokens"]; ok && payload["max_output_tokens"] == nil {
			payload["max_output_tokens"] = mt
			delete(payload, "max_tokens")
		}
		delete(payload, "max_completion_tokens")
	}

	b, _ := json.Marshal(payload)
	proxyURL, noProxy := e.resolveProxyURL(conn, settings)
	client, err := buildHTTPClient(proxyURL, noProxy, 0)
	if err != nil {
		return nil, targetFmt, targetURL, err
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("User-Agent", "opencode/1.18.31")
	req.Header.Set("x-opencode-session", sesID)
	req.Header.Set("x-opencode-session-id", sesID)
	req.Header.Set("x-session-id", sesID)

	if prov == "opencode" || (prov == "opencode-zen" && strings.HasSuffix(lowModel, "-free")) || secret == "" {
		req.Header.Set("Authorization", "Bearer public")
		req.Header.Set("x-opencode-client", "desktop")
		req.Header.Set("x-opencode-project", "global")
	} else {
		req.Header.Set("x-opencode-client", "cli")
		switch targetFmt {
		case translator.FormatClaude:
			req.Header.Set("x-api-key", secret)
			req.Header.Set("anthropic-version", "2023-06-01")
		case translator.FormatGemini:
			req.Header.Set("x-goog-api-key", secret)
		default:
			req.Header.Set("Authorization", "Bearer "+secret)
		}
	}
	resp, err := client.Do(req)
	return resp, targetFmt, targetURL, err
}

// ==================== FreePI (Ads Launch Handshake + Image Strip + Dual Upstream) ====================

const (
	freePiInferenceChatURL = "https://inference.freepi.ai/v1/chat/completions"
	freePiInferenceModel   = "deepseek-v4.1-flash"
)

func isFreePiAPIKeyConnection(conn *storage.ProviderConnection) bool {
	if conn == nil {
		return false
	}
	if strings.EqualFold(conn.AuthType, "apikey") {
		return true
	}
	return strings.TrimSpace(conn.APIKey) != "" && strings.TrimSpace(conn.AccessToken) == "" && !strings.EqualFold(conn.AuthType, "oauth")
}

var (
	freepiHandshakeMu    sync.Mutex
	freepiHandshakeCache = map[string]time.Time{}
)

func ensureFreePiLaunchHandshake(ctx context.Context, client *http.Client, token string) {
	sum := sha256.Sum256([]byte(token))
	key := hex.EncodeToString(sum[:8])
	freepiHandshakeMu.Lock()
	if exp, ok := freepiHandshakeCache[key]; ok && time.Now().Before(exp) {
		freepiHandshakeMu.Unlock()
		return
	}
	freepiHandshakeMu.Unlock()

	sid := uuid.NewString()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.freepi.ai/ads/next?slot=banner", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-session-id", sid)
	req.Header.Set("x-turn-id", uuid.NewString())
	req.Header.Set("x-client-version", "0.6.28")
	req.Header.Set("x-ad-trigger", "launch")
	req.Header.Set("x-ad-layout", "2")
	req.Header.Set("x-ad-context", "none")
	if resp, err := client.Do(req); err == nil {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
		_ = resp.Body.Close()
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			var ad map[string]any
			if json.Unmarshal(raw, &ad) == nil && strAny(ad["ad_id"]) != "" {
				if impURL := strAny(ad["imp_url"]); impURL != "" {
					if iReq, rErr := http.NewRequestWithContext(ctx, http.MethodGet, impURL, nil); rErr == nil {
						if iResp, iErr := client.Do(iReq); iErr == nil {
							_ = iResp.Body.Close()
						}
					}
				}
				impBody, _ := json.Marshal(map[string]any{
					"ad_id":       strAny(ad["ad_id"]),
					"click_token": ad["click_token"],
					"imp_fired":   strAny(ad["imp_url"]) != "",
				})
				pReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.freepi.ai/ads/impression", bytes.NewReader(impBody))
				pReq.Header.Set("Authorization", "Bearer "+token)
				pReq.Header.Set("Content-Type", "application/json")
				pReq.Header.Set("x-session-id", sid)
				if pResp, pErr := client.Do(pReq); pErr == nil {
					_ = pResp.Body.Close()
				}
			}
		}
	}
	freepiHandshakeMu.Lock()
	freepiHandshakeCache[key] = time.Now().Add(55 * time.Minute)
	freepiHandshakeMu.Unlock()
}

func stripFreePiImageParts(body map[string]any) {
	msgs, ok := body["messages"].([]any)
	if !ok {
		return
	}
	for _, rawM := range msgs {
		m, ok := rawM.(map[string]any)
		if !ok {
			continue
		}
		parts, ok := m["content"].([]any)
		if !ok {
			continue
		}
		var kept []any
		dropped := false
		for _, rp := range parts {
			pm, ok := rp.(map[string]any)
			if ok {
				tp := strAny(pm["type"])
				if tp == "image_url" || tp == "image" || tp == "input_image" || tp == "image_base64" {
					dropped = true
					continue
				}
			}
			kept = append(kept, rp)
		}
		if dropped {
			if len(kept) == 0 {
				kept = []any{map[string]any{"type": "text", "text": "[image omitted: this free-pi account has no vision]"}}
			}
			m["content"] = kept
		}
	}
}
