package router

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"golang.org/x/crypto/sha3"

	"nexroute/internal/catalog"
	"nexroute/internal/storage"
	"nexroute/internal/translator"
)

// ==================== DeepSeek Web (DeepSeekHashV1 23-round Keccak PoW + JSON-Patch SSE) ====================

const (
	dsWebBase     = "https://chat.deepseek.com"
	dsAPIBase     = dsWebBase + "/api"
	dsAppVersion  = "2.4.0"
	dsRateBytes   = 136
	dsDomainByte  = 0x06
	dsMaxDiff     = 250000
	dsPowRounds   = 23
)

var dsRotOffsets = [25]uint{
	0, 1, 62, 28, 27, 36, 44, 6, 55, 20, 3, 10, 43, 25, 39, 41, 45, 15, 21, 8, 18, 2, 61, 56, 14,
}

var dsRoundConstants = [24]uint64{
	0x0000000000000001, 0x0000000000008082, 0x800000000000808a, 0x8000000080008000,
	0x000000000000808b, 0x0000000080000001, 0x8000000080008081, 0x8000000000008009,
	0x000000000000008a, 0x0000000000000088, 0x0000000080008009, 0x000000008000000a,
	0x000000008000808b, 0x800000000000008b, 0x8000000000008089, 0x8000000000008003,
	0x8000000000008002, 0x8000000000000080, 0x000000000000800a, 0x800000008000000a,
	0x8000000080008081, 0x8000000000008080, 0x0000000080000001, 0x8000000080008008,
}

func rotl64(v uint64, n uint) uint64 {
	if n == 0 {
		return v
	}
	return (v << n) | (v >> (64 - n))
}

func keccakP1600Rounds(state *[25]uint64, roundCount int) {
	var c, d, b [25]uint64
	firstRound := len(dsRoundConstants) - roundCount
	for round := firstRound; round < len(dsRoundConstants); round++ {
		for x := 0; x < 5; x++ {
			c[x] = state[x] ^ state[x+5] ^ state[x+10] ^ state[x+15] ^ state[x+20]
		}
		for x := 0; x < 5; x++ {
			d[x] = c[(x+4)%5] ^ rotl64(c[(x+1)%5], 1)
		}
		for y := 0; y < 5; y++ {
			for x := 0; x < 5; x++ {
				state[x+5*y] ^= d[x]
			}
		}
		for y := 0; y < 5; y++ {
			for x := 0; x < 5; x++ {
				dx := y
				dy := (2*x + 3*y) % 5
				lane := x + 5*y
				b[dx+5*dy] = rotl64(state[lane], dsRotOffsets[lane])
			}
		}
		for y := 0; y < 5; y++ {
			row := 5 * y
			for x := 0; x < 5; x++ {
				state[x+row] = b[x+row] ^ ((^b[((x+1)%5)+row]) & b[((x+2)%5)+row])
			}
		}
		state[0] ^= dsRoundConstants[round]
	}
}

func dsAbsorbBlock(state *[25]uint64, block []byte, roundCount int) {
	for i := 0; i < 17; i++ {
		state[i] ^= binary.LittleEndian.Uint64(block[i*8 : (i+1)*8])
	}
	keccakP1600Rounds(state, roundCount)
}

// DeepSeekHashV1 computes the 23-round Keccak-p[1600,23] SHA3-256 hash used by DeepSeek Web PoW.
func DeepSeekHashV1(input string) string {
	data := []byte(input)
	var state [25]uint64
	offset := 0
	for offset+dsRateBytes <= len(data) {
		dsAbsorbBlock(&state, data[offset:offset+dsRateBytes], dsPowRounds)
		offset += dsRateBytes
	}
	var finalBlock [dsRateBytes]byte
	copy(finalBlock[:], data[offset:])
	finalBlock[len(data)-offset] ^= dsDomainByte
	finalBlock[dsRateBytes-1] ^= 0x80
	dsAbsorbBlock(&state, finalBlock[:], dsPowRounds)

	var out [32]byte
	for i := 0; i < 4; i++ {
		binary.LittleEndian.PutUint64(out[i*8:(i+1)*8], state[i])
	}
	return hex.EncodeToString(out[:])
}

// FindDeepSeekPowNonce searches nonces 0..difficulty-1 for DeepSeekHashV1(prefix + nonce) == challengeHex.
func FindDeepSeekPowNonce(prefix, challengeHex string, difficulty int) int {
	if difficulty < 1 || difficulty > dsMaxDiff {
		return -1
	}
	targetBytes, err := hex.DecodeString(strings.ToLower(strings.TrimSpace(challengeHex)))
	if err != nil || len(targetBytes) != 32 {
		return -1
	}
	var target [4]uint64
	for i := 0; i < 4; i++ {
		target[i] = binary.LittleEndian.Uint64(targetBytes[i*8 : (i+1)*8])
	}

	prefixBytes := []byte(prefix)
	var baseState [25]uint64
	offset := 0
	for offset+dsRateBytes <= len(prefixBytes) {
		dsAbsorbBlock(&baseState, prefixBytes[offset:offset+dsRateBytes], dsPowRounds)
		offset += dsRateBytes
	}
	tail := prefixBytes[offset:]
	var tailState [25]uint64
	for i, b := range tail {
		tailState[i/8] ^= uint64(b) << (uint(i%8) * 8)
	}

	var buf [32]byte
	for nonce := 0; nonce < difficulty; nonce++ {
		state := baseState
		for i := 0; i < 17; i++ {
			state[i] ^= tailState[i]
		}
		pos := len(tail)
		ns := fmt.Appendf(buf[:0], "%d", nonce)
		for _, ch := range ns {
			state[pos/8] ^= uint64(ch) << (uint(pos%8) * 8)
			pos++
			if pos == dsRateBytes {
				keccakP1600Rounds(&state, dsPowRounds)
				pos = 0
			}
		}
		state[pos/8] ^= uint64(dsDomainByte) << (uint(pos%8) * 8)
		state[(dsRateBytes-1)/8] ^= uint64(0x80) << 56
		keccakP1600Rounds(&state, dsPowRounds)
		if state[0] == target[0] && state[1] == target[1] && state[2] == target[2] && state[3] == target[3] {
			return nonce
		}
	}
	return -1
}

var (
	dsTokenMu    sync.Mutex
	dsTokenCache = map[string]struct {
		Token     string
		ExpiresAt time.Time
	}{}
)

func buildDeepSeekWebHeaders(token string) map[string]string {
	h := map[string]string{
		"accept":            "*/*",
		"content-type":      "application/json",
		"origin":            dsWebBase,
		"referer":           dsWebBase + "/a/chat/",
		"x-client-platform": "web",
		"x-client-version":  dsAppVersion,
		"x-client-bundle-id": "com.deepseek.chat",
		"x-client-locale":   "en_US",
	}
	if token != "" {
		h["authorization"] = "Bearer " + token
	}
	return h
}

func acquireDeepSeekAccessToken(ctx context.Context, client *http.Client, rawSecret string) (string, error) {
	userTok := normalizeCookieSecret(rawSecret)
	if userTok == "" {
		return "", fmt.Errorf("DeepSeek Web userToken missing")
	}
	sum := sha256.Sum256([]byte(userTok))
	fp := hex.EncodeToString(sum[:8])

	dsTokenMu.Lock()
	if ent, ok := dsTokenCache[fp]; ok && time.Now().Before(ent.ExpiresAt) {
		dsTokenMu.Unlock()
		return ent.Token, nil
	}
	dsTokenMu.Unlock()

	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, dsAPIBase+"/v0/users/current", nil)
	for k, v := range buildDeepSeekWebHeaders(userTok) {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	_ = resp.Body.Close()
	if resp.StatusCode == 401 || resp.StatusCode == 403 {
		return "", fmt.Errorf("DeepSeek Web token invalid or expired")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("DeepSeek Web /users/current HTTP %d: %s", resp.StatusCode, string(raw))
	}
	var parsed map[string]any
	_ = json.Unmarshal(raw, &parsed)
	tok := userTok
	if d, ok := parsed["data"].(map[string]any); ok {
		if bd, ok := d["biz_data"].(map[string]any); ok && strAny(bd["token"]) != "" {
			tok = strAny(bd["token"])
		} else if strAny(d["token"]) != "" {
			tok = strAny(d["token"])
		}
	}
	dsTokenMu.Lock()
	dsTokenCache[fp] = struct {
		Token     string
		ExpiresAt time.Time
	}{Token: tok, ExpiresAt: time.Now().Add(time.Hour)}
	dsTokenMu.Unlock()
	return tok, nil
}

func (e *Engine) executeDeepSeekWeb(
	ctx context.Context,
	conn *storage.ProviderConnection,
	openaiBody map[string]any,
	model string,
	settings storage.Settings,
) (*http.Response, string, string, error) {
	rawCred := firstNonEmptyStr(conn.APIKey, conn.AccessToken)
	if rawCred == "" {
		return newJSONErrorResponse(http.StatusUnauthorized, "DeepSeek Web userToken missing", "authentication_error"), translator.FormatOpenAI, dsWebBase, nil
	}
	proxyURL, noProxy := e.resolveProxyURL(conn, settings)
	client, err := buildHTTPClient(proxyURL, noProxy, 0)
	if err != nil {
		return nil, translator.FormatOpenAI, dsWebBase, err
	}
	accessTok, err := acquireDeepSeekAccessToken(ctx, client, rawCred)
	if err != nil {
		return newJSONErrorResponse(http.StatusUnauthorized, err.Error(), "authentication_error"), translator.FormatOpenAI, dsWebBase, nil
	}

	// 1. Create chat session.
	sessReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, dsAPIBase+"/v0/chat_session/create", strings.NewReader("{}"))
	for k, v := range buildDeepSeekWebHeaders(accessTok) {
		sessReq.Header.Set(k, v)
	}
	sessResp, err := client.Do(sessReq)
	if err != nil {
		return nil, translator.FormatOpenAI, dsAPIBase + "/v0/chat_session/create", err
	}
	sessRaw, _ := io.ReadAll(io.LimitReader(sessResp.Body, 256*1024))
	_ = sessResp.Body.Close()
	var sessObj map[string]any
	_ = json.Unmarshal(sessRaw, &sessObj)
	sessionID := ""
	if d, ok := sessObj["data"].(map[string]any); ok {
		if bd, ok := d["biz_data"].(map[string]any); ok {
			if cs, ok := bd["chat_session"].(map[string]any); ok {
				sessionID = strAny(cs["id"])
			}
			if sessionID == "" {
				sessionID = strAny(bd["id"])
			}
		}
	}
	if sessionID == "" {
		return newJSONErrorResponse(http.StatusBadGateway, "DeepSeek chat_session/create failed: "+string(sessRaw), "api_error"), translator.FormatOpenAI, dsAPIBase, nil
	}

	// 2. Solve PoW challenge.
	powReqBody, _ := json.Marshal(map[string]any{"target_path": "/api/v0/chat/completion"})
	powReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, dsAPIBase+"/v0/chat/create_pow_challenge", bytes.NewReader(powReqBody))
	for k, v := range buildDeepSeekWebHeaders(accessTok) {
		powReq.Header.Set(k, v)
	}
	powResp, err := client.Do(powReq)
	if err != nil {
		return nil, translator.FormatOpenAI, dsAPIBase + "/v0/chat/create_pow_challenge", err
	}
	powRaw, _ := io.ReadAll(io.LimitReader(powResp.Body, 256*1024))
	_ = powResp.Body.Close()
	var powObj map[string]any
	_ = json.Unmarshal(powRaw, &powObj)
	var chal map[string]any
	if d, ok := powObj["data"].(map[string]any); ok {
		if bd, ok := d["biz_data"].(map[string]any); ok {
			chal, _ = bd["challenge"].(map[string]any)
		}
	}
	if chal == nil {
		return newJSONErrorResponse(http.StatusBadGateway, "DeepSeek PoW challenge missing: "+string(powRaw), "api_error"), translator.FormatOpenAI, dsAPIBase, nil
	}

	algo := strAny(chal["algorithm"])
	if algo != "DeepSeekHashV1" {
		return newJSONErrorResponse(http.StatusBadGateway, "Unsupported DeepSeek PoW algorithm: "+algo, "api_error"), translator.FormatOpenAI, dsAPIBase, nil
	}
	chalStr := strAny(chal["challenge"])
	salt := strAny(chal["salt"])
	diff := int(numAny(chal["difficulty"]))
	expAt := int64(numAny(chal["expire_at"]))
	sig := strAny(chal["signature"])
	tPath := firstNonEmptyStr(strAny(chal["target_path"]), "/api/v0/chat/completion")

	prefix := fmt.Sprintf("%s_%d_", salt, expAt)
	answer := FindDeepSeekPowNonce(prefix, chalStr, diff)
	if answer < 0 {
		return newJSONErrorResponse(http.StatusBadGateway, "DeepSeek PoW solver failed", "api_error"), translator.FormatOpenAI, dsAPIBase, nil
	}
	powHeaderBytes, _ := json.Marshal(map[string]any{
		"algorithm":   algo,
		"challenge":   chalStr,
		"salt":        salt,
		"answer":      answer,
		"signature":   sig,
		"target_path": tPath,
	})
	powHeader := base64.StdEncoding.EncodeToString(powHeaderBytes)

	// 3. Build prompt & call /api/v0/chat/completion.
	msgs, _ := openaiBody["messages"].([]any)
	var promptParts []string
	for _, raw := range msgs {
		m, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		txt := extractAnyContentText(m["content"])
		if txt == "" {
			continue
		}
		switch strings.ToLower(strAny(m["role"])) {
		case "system", "developer":
			promptParts = append(promptParts, txt)
		case "assistant":
			promptParts = append(promptParts, "Assistant: "+txt)
		case "tool":
			promptParts = append(promptParts, fmt.Sprintf("[Tool Result (%s)]:\n%s", firstNonEmptyStr(strAny(m["name"]), "tool"), txt))
		default:
			if len(msgs) > 1 {
				promptParts = append(promptParts, "User: "+txt)
			} else {
				promptParts = append(promptParts, txt)
			}
		}
	}

	lowM := strings.ToLower(model)
	thinkingEnabled := strings.Contains(lowM, "think") || strings.Contains(lowM, "r1") || strings.Contains(lowM, "reason")
	searchEnabled := strings.Contains(lowM, "search") || strings.Contains(lowM, "fold")

	compBody, _ := json.Marshal(map[string]any{
		"chat_session_id":  sessionID,
		"parent_message_id": nil,
		"prompt":           strings.Join(promptParts, "\n\n"),
		"ref_file_ids":     []any{},
		"thinking_enabled": thinkingEnabled,
		"search_enabled":   searchEnabled,
	})
	compURL := dsWebBase + "/api/v0/chat/completion"
	compReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, compURL, bytes.NewReader(compBody))
	for k, v := range buildDeepSeekWebHeaders(accessTok) {
		compReq.Header.Set(k, v)
	}
	compReq.Header.Set("x-ds-pow-response", powHeader)
	compResp, err := client.Do(compReq)
	if err != nil {
		return nil, translator.FormatOpenAI, compURL, err
	}
	if compResp.StatusCode < 200 || compResp.StatusCode >= 300 {
		return compResp, translator.FormatOpenAI, compURL, nil
	}

	sseResp := newSSEPipeResponse(func(emit func(string) error) {
		defer compResp.Body.Close()
		defer func() {
			// Best-effort cleanup of ephemeral DeepSeek session.
			delBody, _ := json.Marshal(map[string]any{"chat_session_id": sessionID})
			dReq, _ := http.NewRequest(http.MethodPost, dsAPIBase+"/v0/chat_session/delete", bytes.NewReader(delBody))
			for k, v := range buildDeepSeekWebHeaders(accessTok) {
				dReq.Header.Set(k, v)
			}
			if dResp, dErr := (&http.Client{Timeout: 5 * time.Second}).Do(dReq); dErr == nil {
				_ = dResp.Body.Close()
			}
		}()

		chunkID := "chatcmpl-dsw-" + uuid.NewString()[:8]
		created := time.Now().Unix()
		sentRole := false
		lastKind := "RESPONSE"
		emitRole := func() {
			if !sentRole {
				sentRole = true
				_ = emit(formatOpenAISSEChunk(chunkID, created, model, map[string]any{"role": "assistant", "content": ""}, nil, nil))
			}
		}
		emitKind := func(kind, txt string) {
			txt = dsmlTagRe.ReplaceAllString(txt, "")
			if txt == "" {
				return
			}
			emitRole()
			if strings.EqualFold(kind, "THINK") {
				_ = emit(formatOpenAISSEChunk(chunkID, created, model, map[string]any{"reasoning_content": txt}, nil, nil))
			} else {
				_ = emit(formatOpenAISSEChunk(chunkID, created, model, map[string]any{"content": txt}, nil, nil))
			}
		}

		sc := bufio.NewScanner(compResp.Body)
		sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
		for sc.Scan() {
			line := strings.TrimRight(sc.Text(), "\r")
			if !strings.HasPrefix(line, "data:") {
				continue
			}
			raw := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
			if raw == "" || raw == "[DONE]" {
				continue
			}
			var frame map[string]any
			if json.Unmarshal([]byte(raw), &frame) != nil {
				continue
			}
			p := strAny(frame["p"])
			if p != "" {
				if strings.HasSuffix(p, "/type") {
					if s, ok := frame["v"].(string); ok && s != "" {
						lastKind = s
					}
					continue
				}
				if strings.HasSuffix(p, "/content") {
					if s, ok := frame["v"].(string); ok {
						emitKind(lastKind, s)
					}
					continue
				}
				if p == "response/fragments" {
					if frags, ok := frame["v"].([]any); ok {
						for _, rf := range frags {
							if fm, ok := rf.(map[string]any); ok {
								if tp := strAny(fm["type"]); tp != "" {
									lastKind = tp
								}
								if c, ok := fm["content"].(string); ok {
									emitKind(lastKind, c)
								}
							}
						}
					}
					continue
				}
				continue
			}
			if s, ok := frame["v"].(string); ok {
				emitKind(lastKind, s)
			} else if vObj, ok := frame["v"].(map[string]any); ok {
				respObj, _ := vObj["response"].(map[string]any)
				if respObj == nil {
					if innerV, ok := vObj["v"].(map[string]any); ok {
						respObj, _ = innerV["response"].(map[string]any)
					}
				}
				if respObj != nil {
					if frags, ok := respObj["fragments"].([]any); ok {
						for _, rf := range frags {
							if fm, ok := rf.(map[string]any); ok {
								if tp := strAny(fm["type"]); tp != "" {
									lastKind = tp
								}
								if c, ok := fm["content"].(string); ok {
									emitKind(lastKind, c)
								}
							}
						}
					}
				}
			}
		}
		emitRole()
		_ = emit(formatOpenAISSEChunk(chunkID, created, model, map[string]any{}, "stop", nil))
		_ = emit("data: [DONE]\n\n")
	})
	return sseResp, translator.FormatOpenAI, compURL, nil
}

// ==================== ChatGPT Web (Sentinel SHA3-512 PoW + delta_encoding v1 SSE) ====================

const (
	cgwOrigin          = "https://chatgpt.com"
	cgwSessionURL      = cgwOrigin + "/api/auth/session"
	cgwSentinelURL     = cgwOrigin + "/backend-api/sentinel/chat-requirements"
	cgwConversationURL = cgwOrigin + "/backend-api/f/conversation"
	cgwUserAgent       = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/133.0.0.0 Safari/537.36"
)

func deterministicUUIDFromSeed(seed string) string {
	sum := sha256.Sum256([]byte(seed))
	b := sum[:16]
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// NormalizeChatGPTCredential parses cookie string, bare session token, JSON object/array, or Bearer JWT.
func NormalizeChatGPTCredential(rawInput string) (cookieStr, accessToken, oaiDeviceID string) {
	trimmed := strings.TrimSpace(rawInput)
	if trimmed == "" || strings.ContainsAny(trimmed, "\r\n\x00") {
		return "", "", ""
	}
	if strings.HasPrefix(trimmed, "{") && strings.HasSuffix(trimmed, "}") {
		var obj map[string]any
		if json.Unmarshal([]byte(trimmed), &obj) == nil && obj != nil {
			if at := strAny(obj["accessToken"]); at != "" {
				accessToken = strings.TrimPrefix(at, "Bearer ")
			}
			if ck := strAny(obj["cookie"]); ck != "" {
				cookieStr = ck
			} else if st := strAny(obj["sessionToken"]); st != "" {
				cookieStr = "__Secure-next-auth.session-token=" + st
			}
		}
	} else if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
		var arr []map[string]any
		if json.Unmarshal([]byte(trimmed), &arr) == nil {
			var pairs []string
			for _, item := range arr {
				n := strAny(item["name"])
				v := strAny(item["value"])
				if n != "" && v != "" {
					pairs = append(pairs, n+"="+v)
				}
			}
			cookieStr = strings.Join(pairs, "; ")
		}
	} else {
		raw := trimmed
		if strings.HasPrefix(strings.ToLower(raw), "cookie:") {
			raw = strings.TrimSpace(raw[7:])
		}
		if strings.HasPrefix(strings.ToLower(raw), "bearer ") {
			accessToken = strings.TrimSpace(raw[7:])
		} else if !strings.Contains(raw, "=") {
			if strings.HasPrefix(raw, "eyJ") && len(strings.Split(raw, ".")) == 3 {
				accessToken = raw
			} else {
				cookieStr = "__Secure-next-auth.session-token=" + raw
			}
		} else {
			cookieStr = raw
		}
	}
	seed := cookieStr
	if seed == "" {
		seed = accessToken
	}
	oaiDeviceID = deterministicUUIDFromSeed("chatgpt-web-did:" + seed)
	return cookieStr, accessToken, oaiDeviceID
}

func buildChatGPTAPIHeaders(cookieStr, accessToken, deviceID string) map[string]string {
	h := map[string]string{
		"accept":        "*/*",
		"content-type":  "application/json",
		"origin":        cgwOrigin,
		"referer":       cgwOrigin + "/",
		"user-agent":    cgwUserAgent,
		"oai-device-id": deviceID,
		"oai-language":  "en-US",
	}
	if cookieStr != "" {
		h["cookie"] = cookieStr
	}
	if accessToken != "" {
		h["authorization"] = "Bearer " + accessToken
	}
	return h
}

// SolveChatGPTPow solves the ChatGPT Sentinel SHA3-512 prefix Proof-of-Work challenge.
func SolveChatGPTPow(seed, difficulty, oaiDeviceID string) (string, error) {
	if seed == "" || difficulty == "" {
		return "", fmt.Errorf("invalid sentinel PoW parameters")
	}
	if oaiDeviceID == "" {
		oaiDeviceID = deterministicUUIDFromSeed("sentinel-fallback")
	}
	start := time.Now()
	cfg := []any{
		3840,
		start.UTC().Format(http.TimeFormat),
		int64(4294705152),
		0,
		cgwUserAgent,
		"",
		"",
		"en-US",
		"en-US,en",
		0,
		"hardwareConcurrency",
		"document",
		"onLine",
		float64(start.UnixMilli()) / 1000.0,
		oaiDeviceID,
	}
	diffLower := strings.ToLower(difficulty)
	prefixLen := len(diffLower)

	for nonce := 0; nonce < 500000; nonce++ {
		cfg[3] = nonce
		elapsed := time.Since(start).Milliseconds()
		if elapsed < 1 {
			elapsed = 1
		}
		cfg[9] = elapsed
		jb, _ := json.Marshal(cfg)
		jsonB64 := base64.StdEncoding.EncodeToString(jb)
		sum := sha3.Sum512([]byte(seed + jsonB64))
		hashHex := hex.EncodeToString(sum[:])
		if len(hashHex) >= prefixLen && hashHex[:prefixLen] <= diffLower {
			return "gAAAAAB" + jsonB64, nil
		}
	}
	return "", fmt.Errorf("ChatGPT Sentinel PoW exceeded max iterations")
}

// ProbeChatGPTAccount checks /api/auth/session for a ChatGPT Web cookie/token.
func ProbeChatGPTAccount(ctx context.Context, client *http.Client, rawCred string) (accessToken, cookieStr, deviceID string, err error) {
	cookieStr, accessToken, deviceID = NormalizeChatGPTCredential(rawCred)
	if cookieStr == "" && accessToken == "" {
		return "", "", "", fmt.Errorf("ChatGPT Web credential missing")
	}
	if accessToken != "" {
		return accessToken, cookieStr, deviceID, nil
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, cgwSessionURL, nil)
	for k, v := range buildChatGPTAPIHeaders(cookieStr, "", deviceID) {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", cookieStr, deviceID, err
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	_ = resp.Body.Close()
	if resp.StatusCode == 401 || resp.StatusCode == 403 {
		return "", cookieStr, deviceID, fmt.Errorf("ChatGPT Web session cookie invalid or expired (HTTP %d)", resp.StatusCode)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", cookieStr, deviceID, fmt.Errorf("ChatGPT session endpoint failed (HTTP %d)", resp.StatusCode)
	}
	var obj map[string]any
	if json.Unmarshal(raw, &obj) != nil || strAny(obj["accessToken"]) == "" {
		return "", cookieStr, deviceID, fmt.Errorf("ChatGPT session not signed in (missing accessToken)")
	}
	return strAny(obj["accessToken"]), cookieStr, deviceID, nil
}

func (e *Engine) executeChatGPTWeb(
	ctx context.Context,
	conn *storage.ProviderConnection,
	openaiBody map[string]any,
	model string,
	settings storage.Settings,
) (*http.Response, string, string, error) {
	rawCred := firstNonEmptyStr(conn.APIKey, conn.AccessToken)
	proxyURL, noProxy := e.resolveProxyURL(conn, settings)
	client, err := buildHTTPClient(proxyURL, noProxy, 0)
	if err != nil {
		return nil, translator.FormatOpenAI, cgwConversationURL, err
	}
	accessTok, cookieStr, deviceID, err := ProbeChatGPTAccount(ctx, client, rawCred)
	if err != nil {
		return newJSONErrorResponse(http.StatusUnauthorized, err.Error(), "authentication_error"), translator.FormatOpenAI, cgwConversationURL, nil
	}

	// 1. Sentinel chat-requirements + optional SHA3-512 PoW.
	initCfg, _ := json.Marshal([]any{3840, time.Now().UTC().Format(http.TimeFormat), int64(4294705152), 0, cgwUserAgent, "", "", "en-US", "en-US,en", 0, "hardwareConcurrency", "document", "onLine", float64(time.Now().UnixMilli()) / 1000.0, deviceID})
	sentReqBody, _ := json.Marshal(map[string]any{"p": "gAAAAAC" + base64.StdEncoding.EncodeToString(initCfg)})
	sentReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, cgwSentinelURL, bytes.NewReader(sentReqBody))
	for k, v := range buildChatGPTAPIHeaders(cookieStr, accessTok, deviceID) {
		sentReq.Header.Set(k, v)
	}
	sentResp, err := client.Do(sentReq)
	if err != nil {
		return nil, translator.FormatOpenAI, cgwSentinelURL, err
	}
	sentRaw, _ := io.ReadAll(io.LimitReader(sentResp.Body, 256*1024))
	_ = sentResp.Body.Close()
	if sentResp.StatusCode < 200 || sentResp.StatusCode >= 300 {
		return newJSONErrorResponse(sentResp.StatusCode, "ChatGPT sentinel failed: "+string(sentRaw), "api_error"), translator.FormatOpenAI, cgwSentinelURL, nil
	}
	var sentObj map[string]any
	_ = json.Unmarshal(sentRaw, &sentObj)
	sentinelTok := strAny(sentObj["token"])
	powTok := ""
	if pow, ok := sentObj["proofofwork"].(map[string]any); ok {
		if reqd, _ := pow["required"].(bool); reqd {
			powTok, _ = SolveChatGPTPow(strAny(pow["seed"]), strAny(pow["difficulty"]), deviceID)
		}
	}

	// 2. Build conversation payload.
	msgs, _ := openaiBody["messages"].([]any)
	var parts []string
	for _, raw := range msgs {
		m, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		txt := extractAnyContentText(m["content"])
		if txt == "" {
			continue
		}
		switch strings.ToLower(strAny(m["role"])) {
		case "system", "developer":
			parts = append(parts, "System:\n"+txt)
		case "assistant":
			parts = append(parts, "Assistant: "+txt)
		default:
			parts = append(parts, txt)
		}
	}
	prompt := strings.Join(parts, "\n\n")
	if prompt == "" {
		prompt = "Hello"
	}

	convBody, _ := json.Marshal(map[string]any{
		"action": "next",
		"messages": []any{
			map[string]any{
				"id":          uuid.NewString(),
				"author":      map[string]any{"role": "user"},
				"create_time": time.Now().Unix(),
				"content":     map[string]any{"content_type": "text", "parts": []string{prompt}},
				"metadata":    map[string]any{},
			},
		},
		"parent_message_id":              uuid.NewString(),
		"model":                          firstNonEmptyStr(model, "gpt-4o"),
		"timezone_offset_min":            -420,
		"suggestions":                    []any{},
		"history_and_training_disabled":  true,
		"conversation_mode":              map[string]any{"kind": "primary_assistant"},
		"force_paragen":                  false,
		"force_rate_limit":               false,
		"reset_rate_limits":              false,
		"websocket_request_id":           uuid.NewString(),
	})

	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, cgwConversationURL, bytes.NewReader(convBody))
	for k, v := range buildChatGPTAPIHeaders(cookieStr, accessTok, deviceID) {
		req.Header.Set(k, v)
	}
	req.Header.Set("accept", "text/event-stream")
	if sentinelTok != "" {
		req.Header.Set("openai-sentinel-chat-requirements-token", sentinelTok)
	}
	if powTok != "" {
		req.Header.Set("openai-sentinel-proof-token", powTok)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, translator.FormatOpenAI, cgwConversationURL, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return resp, translator.FormatOpenAI, cgwConversationURL, nil
	}

	sseResp := newSSEPipeResponse(func(emit func(string) error) {
		defer resp.Body.Close()
		chunkID := "chatcmpl-cgw-" + uuid.NewString()[:8]
		created := time.Now().Unix()
		sentRole := false
		legacyTextLen := 0
		curOp := "add"
		curPath := ""

		emitRole := func() {
			if !sentRole {
				sentRole = true
				_ = emit(formatOpenAISSEChunk(chunkID, created, model, map[string]any{"role": "assistant", "content": ""}, nil, nil))
			}
		}

		sc := bufio.NewScanner(resp.Body)
		sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
		curEvent := ""
		for sc.Scan() {
			line := strings.TrimRight(sc.Text(), "\r")
			if strings.HasPrefix(line, "event:") {
				curEvent = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
				continue
			}
			if line == "" {
				curEvent = ""
				continue
			}
			if !strings.HasPrefix(line, "data:") {
				continue
			}
			raw := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
			if raw == "" || raw == "[DONE]" {
				continue
			}
			if curEvent == "delta_encoding" {
				continue
			}
			var obj map[string]any
			if json.Unmarshal([]byte(raw), &obj) != nil {
				continue
			}
			if curEvent == "delta" || strAny(obj["o"]) != "" || strAny(obj["p"]) != "" {
				if o := strAny(obj["o"]); o != "" {
					curOp = o
				}
				if p := strAny(obj["p"]); p != "" {
					curPath = p
				}
				applyPatch := func(op, path string, val any) {
					if path == "/message/content/parts/0" || path == "" {
						if s, ok := val.(string); ok && s != "" {
							emitRole()
							_ = emit(formatOpenAISSEChunk(chunkID, created, model, map[string]any{"content": s}, nil, nil))
						}
					}
					_ = op
				}
				if curOp == "patch" {
					if arr, ok := obj["v"].([]any); ok {
						for _, item := range arr {
							if pm, ok := item.(map[string]any); ok {
								applyPatch(strAny(pm["o"]), strAny(pm["p"]), pm["v"])
							}
						}
					}
				} else {
					applyPatch(curOp, curPath, obj["v"])
				}
				continue
			}
			if msgObj, ok := obj["message"].(map[string]any); ok {
				if author, ok := msgObj["author"].(map[string]any); ok && strAny(author["role"]) == "assistant" {
					if content, ok := msgObj["content"].(map[string]any); ok {
						if parts, ok := content["parts"].([]any); ok && len(parts) > 0 {
							if full, ok := parts[0].(string); ok && len(full) > legacyTextLen {
								delta := full[legacyTextLen:]
								legacyTextLen = len(full)
								emitRole()
								_ = emit(formatOpenAISSEChunk(chunkID, created, model, map[string]any{"content": delta}, nil, nil))
							}
						}
					}
				}
			}
		}
		emitRole()
		_ = emit(formatOpenAISSEChunk(chunkID, created, model, map[string]any{}, "stop", nil))
		_ = emit("data: [DONE]\n\n")
	})
	return sseResp, translator.FormatOpenAI, cgwConversationURL, nil
}

// ==================== Venice AI (Free Attestation Mint + NDJSON -> OpenAI SSE) ====================

const (
	veniceOuterfaceURL   = "https://outerface.venice.ai"
	veniceInferenceURL   = veniceOuterfaceURL + "/api/inference/chat"
	veniceMintURL        = veniceOuterfaceURL + "/api/app/user/client_attestation/mint"
	veniceMiddlefaceVer  = "0.1.1272"
)

var (
	veniceTokenMu    sync.Mutex
	veniceTokenCache = map[string]struct {
		Queue     []string
		ExpiresAt time.Time
	}{}
)

func veniceCommonHeaders() map[string]string {
	return map[string]string{
		"Content-Type":                  "application/json",
		"Accept":                        "text/event-stream, application/json, */*",
		"Origin":                        "https://venice.ai",
		"Referer":                       "https://venice.ai/chat/v2",
		"User-Agent":                    "venice-middleface/" + veniceMiddlefaceVer,
		"x-venice-middleface-version":   veniceMiddlefaceVer,
		"x-venice-request-timestamp-ms": fmt.Sprintf("%d", time.Now().UnixMilli()),
	}
}

func mintVeniceAttestationToken(ctx context.Context, client *http.Client, cacheKey string, count int) (string, error) {
	veniceTokenMu.Lock()
	if ent, ok := veniceTokenCache[cacheKey]; ok && len(ent.Queue) > 0 && time.Now().Before(ent.ExpiresAt) {
		tok := ent.Queue[0]
		ent.Queue = ent.Queue[1:]
		veniceTokenCache[cacheKey] = ent
		veniceTokenMu.Unlock()
		return tok, nil
	}
	veniceTokenMu.Unlock()

	if count <= 0 {
		count = 5
	}
	mintBody, _ := json.Marshal(map[string]any{
		"count": count,
		"env": map[string]any{
			"nativeIntegrityOk":      true,
			"webdriver":              false,
			"unexpectedGlobalsCount": 0,
		},
	})
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, veniceMintURL, bytes.NewReader(mintBody))
	for k, v := range veniceCommonHeaders() {
		req.Header.Set(k, v)
	}
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	_ = resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", fmt.Errorf("Venice attestation mint failed HTTP %d: %s", resp.StatusCode, string(raw))
	}
	var parsed map[string]any
	_ = json.Unmarshal(raw, &parsed)
	var toks []string
	if arr, ok := parsed["tokens"].([]any); ok {
		for _, item := range arr {
			switch v := item.(type) {
			case string:
				if v != "" {
					toks = append(toks, v)
				}
			case map[string]any:
				if t := strAny(v["token"]); t != "" {
					toks = append(toks, t)
				}
			}
		}
	} else if t := strAny(parsed["token"]); t != "" {
		toks = append(toks, t)
	}
	if len(toks) == 0 {
		return "", fmt.Errorf("Venice attestation mint returned no tokens")
	}
	expAt := time.Now().Add(4 * time.Minute)
	if ea := int64(numAny(parsed["expiresAt"])); ea > time.Now().Unix()+60 {
		expAt = time.Unix(ea-60, 0)
	}
	first := toks[0]
	veniceTokenMu.Lock()
	veniceTokenCache[cacheKey] = struct {
		Queue     []string
		ExpiresAt time.Time
	}{Queue: toks[1:], ExpiresAt: expAt}
	veniceTokenMu.Unlock()
	return first, nil
}

func (e *Engine) executeVenice(
	ctx context.Context,
	res *catalog.Resolution,
	conn *storage.ProviderConnection,
	openaiBody map[string]any,
	translatedReq map[string]any,
	stream bool,
	settings storage.Settings,
) (*http.Response, string, string, error) {
	// Paid API-key mode: route to standard OpenAI-compatible api.venice.ai.
	if conn != nil && (strings.TrimSpace(conn.APIKey) != "" || strings.Contains(conn.BaseURL, "api.venice.ai")) {
		return e.executeSpecializedHTTP(ctx, res, conn, openaiBody, translatedReq, stream, settings)
	}

	proxyURL, noProxy := e.resolveProxyURL(conn, settings)
	client, err := buildHTTPClient(proxyURL, noProxy, 45*time.Second)
	if err != nil {
		return nil, translator.FormatOpenAI, veniceInferenceURL, err
	}
	cacheKey := proxyURL
	if cacheKey == "" {
		cacheKey = "direct"
	}
	attTok, err := mintVeniceAttestationToken(ctx, client, cacheKey, 5)
	if err != nil {
		return newJSONErrorResponse(http.StatusBadGateway, err.Error(), "api_error"), translator.FormatOpenAI, veniceInferenceURL, nil
	}

	rawModel := strings.TrimPrefix(strings.TrimPrefix(strings.TrimPrefix(res.Model, "venice/"), "venice-ai/"), "veniceai/")
	if rawModel == "" {
		rawModel = "deepseek-v4-1-flash-uncensored"
	}
	msgs, _ := openaiBody["messages"].([]any)
	var sysParts []string
	var prompt []map[string]any
	for _, raw := range msgs {
		m, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		r := strings.ToLower(strAny(m["role"]))
		txt := extractAnyContentText(m["content"])
		switch r {
		case "system", "developer":
			if txt != "" {
				sysParts = append(sysParts, txt)
			}
		case "tool":
			prompt = append(prompt, map[string]any{"role": "user", "content": "[Tool Result]:\n" + txt})
		case "assistant":
			prompt = append(prompt, map[string]any{"role": "assistant", "content": txt})
		default:
			prompt = append(prompt, map[string]any{"role": "user", "content": txt})
		}
	}
	if len(prompt) == 0 {
		prompt = append(prompt, map[string]any{"role": "user", "content": "Hello"})
	}
	temp := 0.7
	if _, ok := openaiBody["temperature"]; ok {
		temp = numAny(openaiBody["temperature"])
	}
	topP := 0.9
	if _, ok := openaiBody["top_p"]; ok {
		topP = numAny(openaiBody["top_p"])
	}
	payloadMap := map[string]any{
		"requestId":   uuid.NewString(),
		"modelId":     rawModel,
		"prompt":      prompt,
		"temperature": temp,
		"topP":        topP,
		"simpleMode":  false,
	}
	if len(sysParts) > 0 {
		payloadMap["systemPrompt"] = strings.Join(sysParts, "\n\n")
	}
	payloadBytes, _ := json.Marshal(payloadMap)

	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, veniceInferenceURL, bytes.NewReader(payloadBytes))
	for k, v := range veniceCommonHeaders() {
		req.Header.Set(k, v)
	}
	req.Header.Set("x-venice-client-attestation", attTok)

	resp, err := client.Do(req)
	if err != nil {
		return nil, translator.FormatOpenAI, veniceInferenceURL, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return resp, translator.FormatOpenAI, veniceInferenceURL, nil
	}

	sseResp := newSSEPipeResponse(func(emit func(string) error) {
		defer resp.Body.Close()
		chunkID := "chatcmpl-vnc-" + uuid.NewString()[:8]
		created := time.Now().Unix()
		sentRole := false
		emitRole := func() {
			if !sentRole {
				sentRole = true
				_ = emit(formatOpenAISSEChunk(chunkID, created, rawModel, map[string]any{"role": "assistant", "content": ""}, nil, nil))
			}
		}
		sc := bufio.NewScanner(resp.Body)
		sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
		for sc.Scan() {
			line := strings.TrimSpace(strings.TrimRight(sc.Text(), "\r"))
			if line == "" {
				continue
			}
			var obj map[string]any
			if json.Unmarshal([]byte(line), &obj) != nil {
				continue
			}
			if strAny(obj["kind"]) == "content" {
				if c, ok := obj["content"].(string); ok && c != "" {
					emitRole()
					_ = emit(formatOpenAISSEChunk(chunkID, created, rawModel, map[string]any{"content": c}, nil, nil))
				}
			}
		}
		emitRole()
		_ = emit(formatOpenAISSEChunk(chunkID, created, rawModel, map[string]any{}, "stop", nil))
		_ = emit("data: [DONE]\n\n")
	})
	return sseResp, translator.FormatOpenAI, veniceInferenceURL, nil
}

// Keep unused url import satisfied if needed.
var _ = url.QueryEscape
