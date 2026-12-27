package router

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"runtime"
	"strings"
	"time"

	"github.com/google/uuid"

	"nexroute/internal/storage"
	"nexroute/internal/translator"
)

// ==================== Kiro (AWS CodeWhisperer EventStream) ====================

func normalizeKiroUpstreamModel(model string) string {
	id := strings.ToLower(strings.TrimSpace(model))
	id = strings.TrimSuffix(id, "-agentic")
	id = strings.TrimSuffix(id, "-thinking")
	if len(id) > 9 && id[len(id)-9] == '-' {
		tail := id[len(id)-8:]
		allDigits := true
		for _, ch := range tail {
			if ch < '0' || ch > '9' {
				allDigits = false
				break
			}
		}
		if allDigits {
			id = id[:len(id)-9]
		}
	}
	switch {
	case strings.Contains(id, "sonnet"):
		switch {
		case strings.Contains(id, "5.5") || strings.Contains(id, "5-5"):
			return "claude-sonnet-5.5"
		case strings.Contains(id, "4.6") || strings.Contains(id, "4-6"):
			return "claude-sonnet-4.6"
		case strings.Contains(id, "sonnet-5") || strings.Contains(id, "sonnet.5"):
			return "claude-sonnet-5"
		case strings.Contains(id, "4.5") || strings.Contains(id, "4-5"):
			return "claude-sonnet-4.5"
		default:
			return "claude-sonnet-4.5"
		}
	case strings.Contains(id, "fable"):
		return "claude-fable-5"
	case strings.Contains(id, "opus"):
		switch {
		case strings.Contains(id, "5.5") || strings.Contains(id, "5-5"):
			return "claude-opus-5.5"
		case strings.Contains(id, "opus-5") || strings.Contains(id, "opus.5"):
			return "claude-opus-5"
		case strings.Contains(id, "4.8") || strings.Contains(id, "4-8"):
			return "claude-opus-4.8"
		case strings.Contains(id, "4.7") || strings.Contains(id, "4-7"):
			return "claude-opus-4.7"
		case strings.Contains(id, "4.5") || strings.Contains(id, "4-5"):
			return "claude-opus-4.5"
		default:
			return "claude-opus-4.5"
		}
	case strings.Contains(id, "haiku"):
		return "claude-haiku-4.5"
	default:
		return id
	}
}

func buildKiroIdentityHeaders(conn *storage.ProviderConnection) map[string]string {
	seed := "kiro-anonymous"
	if conn != nil {
		if cid := strAny(conn.ProviderSpecificData["clientId"]); cid != "" {
			seed = cid
		} else if conn.RefreshToken != "" {
			seed = conn.RefreshToken
		} else if parn := strAny(conn.ProviderSpecificData["profileArn"]); parn != "" {
			seed = parn
		} else if conn.APIKey != "" {
			seed = conn.APIKey
		} else if conn.AccessToken != "" {
			seed = conn.AccessToken
		}
	}
	sum := sha256.Sum256([]byte(seed))
	machineID := hex.EncodeToString(sum[:])
	ident := "KiroIDE-0.7.45-" + machineID
	return map[string]string{
		"User-Agent":       "aws-sdk-js/1.0.27 ua/2.1 os/windows#10.0 lang/js md/nodejs#20.18.0 api/codewhispererstreaming#1.0.27 m/E " + ident,
		"x-amz-user-agent": "aws-sdk-js/1.0.27 " + ident,
	}
}

func buildKiroConversationPayload(model string, body map[string]any, conn *storage.ProviderConnection) map[string]any {
	upstreamModel := normalizeKiroUpstreamModel(model)
	msgs, _ := body["messages"].([]any)

	var history []map[string]any
	var currentMsg map[string]any
	var pendingUser []string
	var pendingTools []map[string]any

	flushUser := func() {
		if len(pendingUser) == 0 && len(pendingTools) == 0 {
			return
		}
		txt := strings.TrimSpace(strings.Join(pendingUser, "\n\n"))
		if txt == "" {
			if len(pendingTools) > 0 {
				txt = "Tool results attached."
			} else {
				txt = "Continue."
			}
		}
		uMsg := map[string]any{
			"content": txt,
			"modelId": upstreamModel,
			"origin":  "AI_EDITOR",
		}
		if len(pendingTools) > 0 {
			uMsg["userInputMessageContext"] = map[string]any{
				"toolResults": pendingTools,
			}
		}
		history = append(history, map[string]any{"userInputMessage": uMsg})
		pendingUser = nil
		pendingTools = nil
	}

	for _, raw := range msgs {
		m, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		role := strings.ToLower(strings.TrimSpace(strAny(m["role"])))
		switch role {
		case "system", "developer":
			if txt := extractAnyContentText(m["content"]); txt != "" {
				pendingUser = append(pendingUser, "<instructions>\n"+txt+"\n</instructions>")
			}
		case "tool":
			pendingTools = append(pendingTools, map[string]any{
				"toolUseId": firstNonEmptyStr(strAny(m["tool_call_id"]), uuid.NewString()),
				"status":    "success",
				"content":   []any{map[string]any{"text": extractAnyContentText(m["content"])}},
			})
		case "user":
			if txt := extractAnyContentText(m["content"]); txt != "" {
				pendingUser = append(pendingUser, txt)
			}
		case "assistant":
			flushUser()
			aMsg := map[string]any{
				"content": firstNonEmptyStr(extractAnyContentText(m["content"]), "..."),
			}
			if tcs, ok := m["tool_calls"].([]any); ok && len(tcs) > 0 {
				var uses []map[string]any
				for _, tcRaw := range tcs {
					if tc, ok := tcRaw.(map[string]any); ok {
						fn, _ := tc["function"].(map[string]any)
						var inp any = map[string]any{}
						if args := strAny(fn["arguments"]); args != "" {
							_ = json.Unmarshal([]byte(args), &inp)
						}
						uses = append(uses, map[string]any{
							"toolUseId": firstNonEmptyStr(strAny(tc["id"]), uuid.NewString()),
							"name":      strAny(fn["name"]),
							"input":     inp,
						})
					}
				}
				if len(uses) > 0 {
					aMsg["toolUses"] = uses
				}
			}
			history = append(history, map[string]any{"assistantResponseMessage": aMsg})
		}
	}
	flushUser()

	for i := len(history) - 1; i >= 0; i-- {
		if _, isUser := history[i]["userInputMessage"]; isUser {
			currentMsg = history[i]
			history = append(history[:i], history[i+1:]...)
			break
		}
	}
	if currentMsg == nil {
		currentMsg = map[string]any{
			"userInputMessage": map[string]any{
				"content": "Continue.",
				"modelId": upstreamModel,
				"origin":  "AI_EDITOR",
			},
		}
	}

	if rawTools, ok := body["tools"].([]any); ok && len(rawTools) > 0 {
		var specs []map[string]any
		for _, rt := range rawTools {
			tm, ok := rt.(map[string]any)
			if !ok {
				continue
			}
			fn, _ := tm["function"].(map[string]any)
			if fn == nil {
				fn = tm
			}
			name := strAny(fn["name"])
			if name == "" {
				continue
			}
			desc := capHeadString(firstNonEmptyStr(strAny(fn["description"]), name), 10200)
			params := fn["parameters"]
			if params == nil {
				params = map[string]any{"type": "object", "properties": map[string]any{}}
			}
			specs = append(specs, map[string]any{
				"toolSpecification": map[string]any{
					"name":        name,
					"description": desc,
					"inputSchema": map[string]any{"json": params},
				},
			})
		}
		if len(specs) > 0 {
			uim, _ := currentMsg["userInputMessage"].(map[string]any)
			uctx, _ := uim["userInputMessageContext"].(map[string]any)
			if uctx == nil {
				uctx = map[string]any{}
			}
			uctx["tools"] = specs
			uim["userInputMessageContext"] = uctx
		}
	}

	payload := map[string]any{
		"conversationState": map[string]any{
			"chatTriggerType": "MANUAL",
			"conversationId":  uuid.NewString(),
			"currentMessage":  currentMsg,
			"history":         history,
		},
	}

	authMethod := strAny(conn.ProviderSpecificData["authMethod"])
	profileArn := strAny(conn.ProviderSpecificData["profileArn"])
	if profileArn == "" && authMethod != "api_key" && authMethod != "idc" && authMethod != "external_idp" {
		if authMethod == "google" || authMethod == "github" {
			profileArn = "arn:aws:codewhisperer:us-east-1:699475941385:profile/EHGA3GRVQMUK"
		} else {
			profileArn = "arn:aws:codewhisperer:us-east-1:638616132270:profile/AAAACCCCXXXX"
		}
	}
	if profileArn != "" {
		payload["profileArn"] = profileArn
	}
	payload["inferenceConfig"] = map[string]any{"maxTokens": kiroThinkingBudgetMax}
	return payload
}

const (
	kiroThinkingBudgetDefault = 16000
	kiroThinkingBudgetMax     = 32000
)

func ClampKiroThinkingBudget(budget int) int {
	if budget <= 0 {
		budget = kiroThinkingBudgetDefault
	}
	if budget < 1 {
		return 1
	}
	if budget > kiroThinkingBudgetMax {
		return kiroThinkingBudgetMax
	}
	return budget
}

func BuildKiroAdditionalModelRequestFields(body map[string]any, effortPath string) map[string]any {
	if effortPath == "reasoning" {
		if r, ok := body["reasoning"].(map[string]any); ok && strAny(r["effort"]) != "" {
			return map[string]any{"reasoning": map[string]any{"effort": strAny(r["effort"])}}
		}
	}
	if oc, ok := body["output_config"].(map[string]any); ok && oc["effort"] != nil {
		return map[string]any{
			"thinking":      map[string]any{"type": "adaptive", "display": "summarized"},
			"output_config": map[string]any{"effort": oc["effort"]},
		}
	}
	budget := kiroThinkingBudgetDefault
	if th, ok := body["thinking"].(map[string]any); ok {
		if bt := int(numAny(th["budget_tokens"])); bt > 0 {
			budget = bt
		}
	}
	return map[string]any{
		"thinking": map[string]any{
			"type":          "enabled",
			"budget_tokens": ClampKiroThinkingBudget(budget),
		},
	}
}

func (e *Engine) executeKiro(
	ctx context.Context,
	conn *storage.ProviderConnection,
	openaiBody map[string]any,
	model string,
	settings storage.Settings,
) (*http.Response, string, string, error) {
	e.ensureFreshOAuthToken(ctx, conn)
	secret := firstNonEmptyStr(conn.AccessToken, conn.APIKey)
	if secret == "" {
		return newJSONErrorResponse(http.StatusUnauthorized, "Kiro credentials missing", "authentication_error"), translator.FormatOpenAI, "", nil
	}

	region := firstNonEmptyStr(strAny(conn.ProviderSpecificData["region"]), "us-east-1")
	if region != "us-east-1" && region != "eu-central-1" {
		region = "us-east-1"
	}
	endpoints := []string{
		fmt.Sprintf("https://q.%s.amazonaws.com/generateAssistantResponse", region),
		"https://codewhisperer.us-east-1.amazonaws.com/generateAssistantResponse",
		"https://runtime.us-east-1.kiro.dev/generateAssistantResponse",
	}
	if strings.TrimSpace(conn.BaseURL) != "" {
		endpoints = append([]string{strings.TrimSpace(conn.BaseURL)}, endpoints...)
	}

	payload := buildKiroConversationPayload(model, openaiBody, conn)
	payloadBytes, _ := json.Marshal(payload)

	proxyURL, noProxy := e.resolveProxyURL(conn, settings)
	client, err := buildHTTPClient(proxyURL, noProxy, 0)
	if err != nil {
		return nil, translator.FormatOpenAI, endpoints[0], err
	}

	authMethod := strAny(conn.ProviderSpecificData["authMethod"])
	identHeaders := buildKiroIdentityHeaders(conn)
	profileArn := strAny(payload["profileArn"])

	var upstreamResp *http.Response
	var usedURL string
	for _, ep := range endpoints {
		usedURL = ep
		req, rErr := http.NewRequestWithContext(ctx, http.MethodPost, ep, bytes.NewReader(payloadBytes))
		if rErr != nil {
			continue
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/vnd.amazon.eventstream")
		for k, v := range identHeaders {
			req.Header.Set(k, v)
		}
		req.Header.Set("Amz-Sdk-Request", "attempt=1; max=3")
		req.Header.Set("Amz-Sdk-Invocation-Id", uuid.NewString())
		req.Header.Set("Authorization", "Bearer "+secret)
		req.Header.Set("x-amz-sso-bearer", secret)
		req.Header.Set("x-amzn-kiro-agent-mode", "spec")
		req.Header.Set("x-amzn-codewhisperer-machine-id", "kiro-desktop")
		if profileArn != "" {
			req.Header.Set("x-amzn-codewhisperer-profile-arn", profileArn)
		}
		if strings.Contains(ep, "://codewhisperer.") {
			req.Header.Set("X-Amz-Target", "AmazonCodeWhispererStreamingService.GenerateAssistantResponse")
		}
		switch authMethod {
		case "api_key":
			req.Header.Set("TokenType", "API_KEY")
		case "external_idp":
			req.Header.Set("TokenType", "EXTERNAL_IDP")
		}

		resp, doErr := client.Do(req)
		if doErr != nil {
			continue
		}
		if resp.StatusCode == 401 || resp.StatusCode == 403 || resp.StatusCode == 404 {
			if ep != endpoints[len(endpoints)-1] {
				_ = resp.Body.Close()
				continue
			}
		}
		upstreamResp = resp
		break
	}
	if upstreamResp == nil {
		return nil, translator.FormatOpenAI, usedURL, fmt.Errorf("all Kiro endpoints failed")
	}
	if upstreamResp.StatusCode < 200 || upstreamResp.StatusCode >= 300 {
		return upstreamResp, translator.FormatOpenAI, usedURL, nil
	}

	sseResp := newSSEPipeResponse(func(emit func(string) error) {
		defer upstreamResp.Body.Close()
		chunkID := "chatcmpl-kiro-" + uuid.NewString()[:8]
		created := time.Now().Unix()
		sentRole := false
		toolIdx := -1
		curToolID := ""
		curToolName := ""
		var buf []byte
		tmp := make([]byte, 32*1024)

		emitRole := func() {
			if !sentRole {
				sentRole = true
				_ = emit(formatOpenAISSEChunk(chunkID, created, model, map[string]any{"role": "assistant", "content": ""}, nil, nil))
			}
		}

		for {
			n, rErr := upstreamResp.Body.Read(tmp)
			if n > 0 {
				buf = append(buf, tmp[:n]...)
				msgs, consumed, desync := drainAWSEventStream(buf)
				buf = append([]byte(nil), buf[consumed:]...)
				for _, m := range msgs {
					et := m.HeaderString(":event-type")
					var obj map[string]any
					if len(m.Payload) > 0 {
						_ = json.Unmarshal(m.Payload, &obj)
					}
					switch et {
					case "assistantResponseEvent":
						if c, ok := obj["content"].(string); ok && c != "" {
							emitRole()
							_ = emit(formatOpenAISSEChunk(chunkID, created, model, map[string]any{"content": c}, nil, nil))
						}
					case "reasoningContentEvent":
						inner, _ := obj["reasoningContentEvent"].(map[string]any)
						if inner == nil {
							inner = obj
						}
						if t, ok := inner["text"].(string); ok && t != "" {
							emitRole()
							_ = emit(formatOpenAISSEChunk(chunkID, created, model, map[string]any{"reasoning_content": t}, nil, nil))
						}
					case "toolUseEvent":
						inner, _ := obj["toolUseEvent"].(map[string]any)
						if inner == nil {
							inner = obj
						}
						tid := strAny(inner["toolUseId"])
						tname := strAny(inner["name"])
						if tid != "" && tid != curToolID {
							toolIdx++
							curToolID = tid
							curToolName = tname
							emitRole()
							_ = emit(formatOpenAISSEChunk(chunkID, created, model, map[string]any{
								"tool_calls": []any{map[string]any{
									"index": toolIdx, "id": curToolID, "type": "function",
									"function": map[string]any{"name": curToolName, "arguments": ""},
								}},
							}, nil, nil))
						}
						if inp, ok := inner["input"].(string); ok && inp != "" {
							emitRole()
							_ = emit(formatOpenAISSEChunk(chunkID, created, model, map[string]any{
								"tool_calls": []any{map[string]any{
									"index": toolIdx,
									"function": map[string]any{"arguments": inp},
								}},
							}, nil, nil))
						} else if inpMap, ok := inner["input"].(map[string]any); ok {
							b, _ := json.Marshal(inpMap)
							emitRole()
							_ = emit(formatOpenAISSEChunk(chunkID, created, model, map[string]any{
								"tool_calls": []any{map[string]any{
									"index": toolIdx,
									"function": map[string]any{"arguments": string(b)},
								}},
							}, nil, nil))
						}
					}
				}
				if desync {
					break
				}
			}
			if rErr != nil {
				break
			}
		}
		emitRole()
		fr := "stop"
		if toolIdx >= 0 {
			fr = "tool_calls"
		}
		_ = emit(formatOpenAISSEChunk(chunkID, created, model, map[string]any{}, fr, nil))
		_ = emit("data: [DONE]\n\n")
	})

	return sseResp, translator.FormatOpenAI, usedURL, nil
}

// ==================== Protobuf & 5-byte Frame Helpers (Cursor + Windsurf) ====================

func pbEncodeVarint(v uint64) []byte {
	var out []byte
	for v >= 0x80 {
		out = append(out, byte((v&0x7f)|0x80))
		v >>= 7
	}
	out = append(out, byte(v&0x7f))
	return out
}

func pbEncodeBytes(fieldNum int, data []byte) []byte {
	tag := pbEncodeVarint(uint64((fieldNum << 3) | 2))
	ln := pbEncodeVarint(uint64(len(data)))
	out := make([]byte, 0, len(tag)+len(ln)+len(data))
	out = append(out, tag...)
	out = append(out, ln...)
	out = append(out, data...)
	return out
}

func pbEncodeString(fieldNum int, s string) []byte {
	return pbEncodeBytes(fieldNum, []byte(s))
}

func pbEncodeVarintField(fieldNum int, v uint64) []byte {
	tag := pbEncodeVarint(uint64((fieldNum << 3) | 0))
	val := pbEncodeVarint(v)
	return append(tag, val...)
}

func pbReadVarint(buf []byte, off int) (uint64, int, bool) {
	var res uint64
	var shift uint
	for off < len(buf) {
		b := buf[off]
		off++
		res |= uint64(b&0x7f) << shift
		if (b & 0x80) == 0 {
			return res, off, true
		}
		shift += 7
		if shift > 63 {
			return 0, off, false
		}
	}
	return 0, off, false
}

func pbSkipField(buf []byte, off int, wireType uint64) (int, bool) {
	switch wireType {
	case 0:
		_, next, ok := pbReadVarint(buf, off)
		return next, ok
	case 1:
		if off+8 > len(buf) {
			return off, false
		}
		return off + 8, true
	case 2:
		ln, next, ok := pbReadVarint(buf, off)
		if !ok || next+int(ln) > len(buf) {
			return off, false
		}
		return next + int(ln), true
	case 5:
		if off+4 > len(buf) {
			return off, false
		}
		return off + 4, true
	default:
		return off, false
	}
}

func wrapFiveByteFrame(flag byte, payload []byte) []byte {
	out := make([]byte, 5+len(payload))
	out[0] = flag
	binary.BigEndian.PutUint32(out[1:5], uint32(len(payload)))
	copy(out[5:], payload)
	return out
}

// ==================== Cursor (ConnectRPC + Protobuf) ====================

func generateCursorChecksum(machineID string) string {
	ts := time.Now().UnixMilli() / 1_000_000
	b := []byte{
		byte((ts >> 40) & 0xff),
		byte((ts >> 32) & 0xff),
		byte((ts >> 24) & 0xff),
		byte((ts >> 16) & 0xff),
		byte((ts >> 8) & 0xff),
		byte(ts & 0xff),
	}
	t := byte(165)
	for i := range b {
		b[i] = ((b[i] ^ t) + byte(i)) & 0xff
		t = b[i]
	}
	const alpha = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_"
	var sb strings.Builder
	for i := 0; i < len(b); i += 3 {
		x := b[i]
		var y, z byte
		if i+1 < len(b) {
			y = b[i+1]
		}
		if i+2 < len(b) {
			z = b[i+2]
		}
		sb.WriteByte(alpha[x>>2])
		sb.WriteByte(alpha[((x&3)<<4)|(y>>4)])
		if i+1 < len(b) {
			sb.WriteByte(alpha[((y&15)<<2)|(z>>6)])
		}
		if i+2 < len(b) {
			sb.WriteByte(alpha[z&63])
		}
	}
	return sb.String() + machineID
}

func buildCursorRequestBody(model string, body map[string]any) []byte {
	msgs, _ := body["messages"].([]any)
	var sysParts []string
	var chatMsgs []map[string]any
	for _, raw := range msgs {
		m, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		role := strings.ToLower(strings.TrimSpace(strAny(m["role"])))
		if role == "system" || role == "developer" {
			if t := extractAnyContentText(m["content"]); t != "" {
				sysParts = append(sysParts, t)
			}
			continue
		}
		chatMsgs = append(chatMsgs, m)
	}
	if len(chatMsgs) == 0 {
		chatMsgs = append(chatMsgs, map[string]any{"role": "user", "content": ""})
	}

	rawTools, _ := body["tools"].([]any)
	hasTools := len(rawTools) > 0

	var reqParts []byte
	var msgIDParts []byte
	for i, m := range chatMsgs {
		roleVal := uint64(1)
		if strings.ToLower(strAny(m["role"])) == "assistant" {
			roleVal = 2
		}
		txt := extractAnyContentText(m["content"])
		msgID := uuid.NewString()
		isLast := i == len(chatMsgs)-1

		var cm []byte
		cm = append(cm, pbEncodeString(1, txt)...)
		cm = append(cm, pbEncodeVarintField(2, roleVal)...)
		cm = append(cm, pbEncodeString(13, msgID)...)
		if hasTools {
			cm = append(cm, pbEncodeVarintField(29, 1)...)
			cm = append(cm, pbEncodeVarintField(47, 2)...)
		} else {
			cm = append(cm, pbEncodeVarintField(29, 0)...)
			cm = append(cm, pbEncodeVarintField(47, 1)...)
		}
		if isLast && hasTools {
			cm = append(cm, pbEncodeBytes(51, pbEncodeVarint(1))...)
		}
		reqParts = append(reqParts, pbEncodeBytes(1, cm)...)

		var mid []byte
		mid = append(mid, pbEncodeString(1, msgID)...)
		mid = append(mid, pbEncodeVarintField(3, roleVal)...)
		msgIDParts = append(msgIDParts, pbEncodeBytes(30, mid)...)
	}

	reqParts = append(reqParts, pbEncodeVarintField(2, 1)...)
	if sys := strings.Join(sysParts, "\n\n"); sys != "" {
		reqParts = append(reqParts, pbEncodeBytes(3, pbEncodeString(1, sys))...)
	} else {
		reqParts = append(reqParts, pbEncodeBytes(3, nil)...)
	}
	reqParts = append(reqParts, pbEncodeVarintField(4, 1)...)
	modelMsg := append(pbEncodeString(1, model), pbEncodeBytes(4, nil)...)
	reqParts = append(reqParts, pbEncodeBytes(5, modelMsg)...)
	reqParts = append(reqParts, pbEncodeString(8, "")...)
	reqParts = append(reqParts, pbEncodeVarintField(13, 1)...)
	setting := append(pbEncodeString(1, `cursor\aisettings`), pbEncodeBytes(3, nil)...)
	setting = append(setting, pbEncodeBytes(6, append(pbEncodeBytes(1, nil), pbEncodeBytes(2, nil)...))...)
	reqParts = append(reqParts, pbEncodeBytes(15, setting)...)
	reqParts = append(reqParts, pbEncodeVarintField(19, 1)...)
	reqParts = append(reqParts, pbEncodeString(23, uuid.NewString())...)
	meta := append(pbEncodeString(1, runtime.GOOS), pbEncodeString(2, runtime.GOARCH)...)
	meta = append(meta, pbEncodeString(3, "3.12.17")...)
	meta = append(meta, pbEncodeString(5, time.Now().UTC().Format(time.RFC3339))...)
	reqParts = append(reqParts, pbEncodeBytes(26, meta)...)
	if hasTools {
		reqParts = append(reqParts, pbEncodeVarintField(27, 1)...)
		reqParts = append(reqParts, pbEncodeBytes(29, pbEncodeVarint(1))...)
	}
	reqParts = append(reqParts, msgIDParts...)
	for _, rt := range rawTools {
		tm, ok := rt.(map[string]any)
		if !ok {
			continue
		}
		fn, _ := tm["function"].(map[string]any)
		if fn == nil {
			fn = tm
		}
		name := strAny(fn["name"])
		if name == "" {
			continue
		}
		if !strings.HasPrefix(name, "mcp_") {
			name = "mcp_custom_" + name
		}
		var mcpTool []byte
		mcpTool = append(mcpTool, pbEncodeString(1, name)...)
		mcpTool = append(mcpTool, pbEncodeString(2, strAny(fn["description"]))...)
		if params := fn["parameters"]; params != nil {
			pb, _ := json.Marshal(params)
			mcpTool = append(mcpTool, pbEncodeString(3, string(pb))...)
		}
		mcpTool = append(mcpTool, pbEncodeString(4, "custom")...)
		reqParts = append(reqParts, pbEncodeBytes(34, mcpTool)...)
	}
	modeVal := uint64(1)
	modeName := "Ask"
	if hasTools {
		modeVal = 2
		modeName = "Agent"
	}
	reqParts = append(reqParts, pbEncodeVarintField(46, modeVal)...)
	reqParts = append(reqParts, pbEncodeVarintField(48, 0)...)
	reqParts = append(reqParts, pbEncodeString(54, modeName)...)

	top := pbEncodeBytes(1, reqParts)
	return wrapFiveByteFrame(0x00, top)
}

func decodeCursorProtoResponse(payload []byte) (text string, thinking string, toolCall *struct {
	ID   string
	Name string
	Args string
}) {
	off := 0
	for off < len(payload) {
		tag, next, ok := pbReadVarint(payload, off)
		if !ok {
			break
		}
		off = next
		fn := int(tag >> 3)
		wt := tag & 0x07
		if wt != 2 {
			off, ok = pbSkipField(payload, off, wt)
			if !ok {
				break
			}
			continue
		}
		ln, next2, ok := pbReadVarint(payload, off)
		if !ok || next2+int(ln) > len(payload) {
			break
		}
		sub := payload[next2 : next2+int(ln)]
		off = next2 + int(ln)

		switch fn {
		case 1: // ClientSideToolV2Call
			var id, name, args string
			so := 0
			for so < len(sub) {
				st, sn, sok := pbReadVarint(sub, so)
				if !sok {
					break
				}
				so = sn
				sfn := int(st >> 3)
				swt := st & 0x07
				if swt == 2 {
					sln, sn2, sok2 := pbReadVarint(sub, so)
					if !sok2 || sn2+int(sln) > len(sub) {
						break
					}
					val := sub[sn2 : sn2+int(sln)]
					so = sn2 + int(sln)
					switch sfn {
					case 3:
						id = string(val)
					case 9:
						name = string(val)
					case 10:
						args = string(val)
					}
				} else {
					so, sok = pbSkipField(sub, so, swt)
					if !sok {
						break
					}
				}
			}
			if name != "" {
				if strings.HasPrefix(name, "mcp_custom_") {
					name = strings.TrimPrefix(name, "mcp_custom_")
				}
				toolCall = &struct {
					ID   string
					Name string
					Args string
				}{ID: firstNonEmptyStr(id, uuid.NewString()), Name: name, Args: firstNonEmptyStr(args, "{}")}
			}
		case 2: // StreamUnifiedChatResponse
			so := 0
			for so < len(sub) {
				st, sn, sok := pbReadVarint(sub, so)
				if !sok {
					break
				}
				so = sn
				sfn := int(st >> 3)
				swt := st & 0x07
				if swt == 2 {
					sln, sn2, sok2 := pbReadVarint(sub, so)
					if !sok2 || sn2+int(sln) > len(sub) {
						break
					}
					val := sub[sn2 : sn2+int(sln)]
					so = sn2 + int(sln)
					switch sfn {
					case 1:
						text += string(val)
					case 25:
						// Thinking submessage field 1
						to := 0
						for to < len(val) {
							tt, tn, tok := pbReadVarint(val, to)
							if !tok {
								break
							}
							to = tn
							if int(tt>>3) == 1 && (tt&0x07) == 2 {
								tln, tn2, tok2 := pbReadVarint(val, to)
								if tok2 && tn2+int(tln) <= len(val) {
									thinking += string(val[tn2 : tn2+int(tln)])
									to = tn2 + int(tln)
									continue
								}
							}
							to, tok = pbSkipField(val, to, tt&0x07)
							if !tok {
								break
							}
						}
					}
				} else {
					so, sok = pbSkipField(sub, so, swt)
					if !sok {
						break
					}
				}
			}
		}
	}
	return text, thinking, toolCall
}

func (e *Engine) executeCursor(
	ctx context.Context,
	conn *storage.ProviderConnection,
	openaiBody map[string]any,
	model string,
	settings storage.Settings,
) (*http.Response, string, string, error) {
	e.ensureFreshOAuthToken(ctx, conn)
	token := firstNonEmptyStr(conn.AccessToken, conn.APIKey)
	if strings.Contains(token, "::") {
		parts := strings.SplitN(token, "::", 2)
		token = parts[1]
	}
	if token == "" {
		return newJSONErrorResponse(http.StatusUnauthorized, "Cursor access token missing", "authentication_error"), translator.FormatOpenAI, "", nil
	}
	if strings.HasPrefix(token, "cursor-safe-storage:") {
		return newJSONErrorResponse(http.StatusUnauthorized, "Cursor token is encrypted with Safe Storage; decrypt or re-import the session token.", "authentication_error"), translator.FormatOpenAI, "", nil
	}

	machineID := strAny(conn.ProviderSpecificData["machineId"])
	if machineID == "" {
		sum := sha256.Sum256([]byte(token + "machineId"))
		machineID = hex.EncodeToString(sum[:])
	}
	clientKeySum := sha256.Sum256([]byte(token))
	clientKey := hex.EncodeToString(clientKeySum[:])
	sessionID := uuid.NewSHA1(uuid.NameSpaceDNS, []byte(token)).String()

	targetURL := "https://api2.cursor.sh/aiserver.v1.ChatService/StreamUnifiedChatWithTools"
	if strings.TrimSpace(conn.BaseURL) != "" && strings.Contains(conn.BaseURL, "StreamUnifiedChat") {
		targetURL = strings.TrimSpace(conn.BaseURL)
	}

	framed := buildCursorRequestBody(model, openaiBody)
	proxyURL, noProxy := e.resolveProxyURL(conn, settings)
	client, err := buildHTTPClient(proxyURL, noProxy, 0)
	if err != nil {
		return nil, translator.FormatOpenAI, targetURL, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, bytes.NewReader(framed))
	if err != nil {
		return nil, translator.FormatOpenAI, targetURL, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/connect+proto")
	req.Header.Set("connect-protocol-version", "1")
	req.Header.Set("connect-accept-encoding", "gzip")
	req.Header.Set("User-Agent", "connect-es/1.6.1")
	req.Header.Set("x-amzn-trace-id", "Root="+uuid.NewString())
	req.Header.Set("x-client-key", clientKey)
	req.Header.Set("x-cursor-checksum", generateCursorChecksum(machineID))
	req.Header.Set("x-cursor-client-version", "3.12.17")
	req.Header.Set("x-cursor-client-type", "ide")
	req.Header.Set("x-cursor-client-os", runtime.GOOS)
	req.Header.Set("x-cursor-client-arch", runtime.GOARCH)
	req.Header.Set("x-cursor-client-device-type", "desktop")
	req.Header.Set("x-cursor-config-version", uuid.NewString())
	req.Header.Set("x-cursor-timezone", "UTC")
	req.Header.Set("x-ghost-mode", "true")
	req.Header.Set("x-request-id", uuid.NewString())
	req.Header.Set("x-session-id", sessionID)

	resp, err := client.Do(req)
	if err != nil {
		return nil, translator.FormatOpenAI, targetURL, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return resp, translator.FormatOpenAI, targetURL, nil
	}

	sseResp := newSSEPipeResponse(func(emit func(string) error) {
		defer resp.Body.Close()
		chunkID := "chatcmpl-cursor-" + uuid.NewString()[:8]
		created := time.Now().Unix()
		sentRole := false
		toolIdx := 0
		var pending []byte
		tmp := make([]byte, 32*1024)

		emitRole := func() {
			if !sentRole {
				sentRole = true
				_ = emit(formatOpenAISSEChunk(chunkID, created, model, map[string]any{"role": "assistant", "content": ""}, nil, nil))
			}
		}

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

					if flag == 0x01 || flag == 0x03 {
						if gr, gErr := gzip.NewReader(bytes.NewReader(frame)); gErr == nil {
							if dec, dErr := io.ReadAll(io.LimitReader(gr, 4*1024*1024)); dErr == nil {
								frame = dec
							}
							_ = gr.Close()
						}
					}
					if flag == 0x02 || flag == 0x03 {
						continue // Connect end-of-stream JSON
					}
					txt, thk, tc := decodeCursorProtoResponse(frame)
					if thk != "" {
						emitRole()
						_ = emit(formatOpenAISSEChunk(chunkID, created, model, map[string]any{"reasoning_content": thk}, nil, nil))
					}
					if txt != "" {
						emitRole()
						_ = emit(formatOpenAISSEChunk(chunkID, created, model, map[string]any{"content": txt}, nil, nil))
					}
					if tc != nil {
						emitRole()
						_ = emit(formatOpenAISSEChunk(chunkID, created, model, map[string]any{
							"tool_calls": []any{map[string]any{
								"index": toolIdx, "id": tc.ID, "type": "function",
								"function": map[string]any{"name": tc.Name, "arguments": tc.Args},
							}},
						}, nil, nil))
						toolIdx++
					}
				}
				pending = append([]byte(nil), pending[off:]...)
			}
			if rErr != nil {
				break
			}
		}
		emitRole()
		fr := "stop"
		if toolIdx > 0 {
			fr = "tool_calls"
		}
		_ = emit(formatOpenAISSEChunk(chunkID, created, model, map[string]any{}, fr, nil))
		_ = emit("data: [DONE]\n\n")
	})

	return sseResp, translator.FormatOpenAI, targetURL, nil
}

// ==================== Windsurf (Codeium gRPC-web + Protobuf) ====================

var windsurfModelAliases = map[string]string{
	"swe-1.6-fast": "swe-1-6-fast",
	"swe-1.6":      "swe-1-6",
	"swe-1.5-fast": "swe-1-5-fast",
	"swe-1.5":      "swe-1-5",
	"gpt-5.5":      "gpt-5-5-medium",
	"gpt-5.4":      "gpt-5-4-medium",
	"gpt-5.3-codex": "gpt-5-3-codex-medium",
	"gpt-4.1":      "MODEL_CHAT_GPT_4_1_2025_04_14",
	"gpt-4o":       "MODEL_CHAT_GPT_4O_2024_08_06",
	"gemini-2.5-pro": "MODEL_GOOGLE_GEMINI_2_5_PRO",
	"deepseek-v4":  "deepseek-v4",
}

func buildWindsurfRequest(apiKey, model string, body map[string]any) []byte {
	if mapped, ok := windsurfModelAliases[model]; ok {
		model = mapped
	}
	var meta []byte
	meta = append(meta, pbEncodeString(1, apiKey)...)
	meta = append(meta, pbEncodeString(2, "windsurf")...)
	meta = append(meta, pbEncodeString(3, "3.14.0")...)
	meta = append(meta, pbEncodeString(4, "3.14.0")...)
	meta = append(meta, pbEncodeString(5, uuid.NewString())...)
	meta = append(meta, pbEncodeString(6, "en-US")...)

	var parts []byte
	parts = append(parts, pbEncodeBytes(1, meta)...)
	parts = append(parts, pbEncodeString(2, uuid.NewString())...)
	parts = append(parts, pbEncodeBytes(3, pbEncodeString(1, model))...)

	msgs, _ := body["messages"].([]any)
	if len(msgs) == 0 {
		msgs = []any{map[string]any{"role": "user", "content": ""}}
	}
	for _, raw := range msgs {
		m, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		var cm []byte
		cm = append(cm, pbEncodeString(1, firstNonEmptyStr(strAny(m["role"]), "user"))...)
		cm = append(cm, pbEncodeString(2, extractAnyContentText(m["content"]))...)
		if tcid := strAny(m["tool_call_id"]); tcid != "" {
			cm = append(cm, pbEncodeString(3, tcid)...)
		}
		parts = append(parts, pbEncodeBytes(4, cm)...)
	}
	return wrapFiveByteFrame(0x00, parts)
}

func decodeWindsurfChunk(buf []byte) (kind, text, errMsg string, promptTok, compTok uint64) {
	off := 0
	for off < len(buf) {
		tag, next, ok := pbReadVarint(buf, off)
		if !ok {
			break
		}
		off = next
		fn := int(tag >> 3)
		wt := tag & 0x07
		if wt != 2 {
			off, ok = pbSkipField(buf, off, wt)
			if !ok {
				break
			}
			continue
		}
		ln, next2, ok := pbReadVarint(buf, off)
		if !ok || next2+int(ln) > len(buf) {
			break
		}
		sub := buf[next2 : next2+int(ln)]
		off = next2 + int(ln)
		switch fn {
		case 1:
			if s := pbDecodeFirstStringField(sub, 1); s != "" {
				return "content", s, "", 0, 0
			}
		case 3:
			var uBytes []byte
			so := 0
			for so < len(sub) {
				st, sn, sok := pbReadVarint(sub, so)
				if !sok {
					break
				}
				so = sn
				if int(st>>3) == 1 && (st&0x07) == 2 {
					sln, sn2, sok2 := pbReadVarint(sub, so)
					if sok2 && sn2+int(sln) <= len(sub) {
						uBytes = sub[sn2 : sn2+int(sln)]
					}
					break
				}
				so, sok = pbSkipField(sub, so, st&0x07)
				if !sok {
					break
				}
			}
			uo := 0
			for uo < len(uBytes) {
				ut, un, uok := pbReadVarint(uBytes, uo)
				if !uok {
					break
				}
				uo = un
				if (ut & 0x07) == 0 {
					v, un2, uok2 := pbReadVarint(uBytes, uo)
					if !uok2 {
						break
					}
					uo = un2
					if int(ut>>3) == 1 {
						promptTok = v
					} else if int(ut>>3) == 2 {
						compTok = v
					}
				} else {
					uo, uok = pbSkipField(uBytes, uo, ut&0x07)
					if !uok {
						break
					}
				}
			}
			return "done", "", "", promptTok, compTok
		case 4:
			return "error", "", firstNonEmptyStr(pbDecodeFirstStringField(sub, 1), "windsurf error"), 0, 0
		}
	}
	return "", "", "", 0, 0
}

func pbDecodeFirstStringField(buf []byte, target int) string {
	off := 0
	for off < len(buf) {
		tag, next, ok := pbReadVarint(buf, off)
		if !ok {
			break
		}
		off = next
		if int(tag>>3) == target && (tag&0x07) == 2 {
			ln, next2, ok2 := pbReadVarint(buf, off)
			if ok2 && next2+int(ln) <= len(buf) {
				return string(buf[next2 : next2+int(ln)])
			}
			break
		}
		off, ok = pbSkipField(buf, off, tag&0x07)
		if !ok {
			break
		}
	}
	return ""
}

func (e *Engine) executeWindsurf(
	ctx context.Context,
	conn *storage.ProviderConnection,
	openaiBody map[string]any,
	model string,
	settings storage.Settings,
) (*http.Response, string, string, error) {
	token := firstNonEmptyStr(conn.AccessToken, conn.APIKey)
	if token == "" {
		return newJSONErrorResponse(http.StatusUnauthorized, "Windsurf token missing", "authentication_error"), translator.FormatOpenAI, "", nil
	}
	targetURL := "https://server.codeium.com/exa.language_server_pb.LanguageServerService/GetChatMessage"
	if strings.TrimSpace(conn.BaseURL) != "" {
		targetURL = strings.TrimSpace(conn.BaseURL)
	}
	framed := buildWindsurfRequest(token, model, openaiBody)
	proxyURL, noProxy := e.resolveProxyURL(conn, settings)
	client, err := buildHTTPClient(proxyURL, noProxy, 0)
	if err != nil {
		return nil, translator.FormatOpenAI, targetURL, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, bytes.NewReader(framed))
	if err != nil {
		return nil, translator.FormatOpenAI, targetURL, err
	}
	req.Header.Set("Content-Type", "application/grpc-web+proto")
	req.Header.Set("Accept", "application/grpc-web+proto")
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("User-Agent", "windsurf/3.14.0")
	req.Header.Set("X-Grpc-Web", "1")

	resp, err := client.Do(req)
	if err != nil {
		return nil, translator.FormatOpenAI, targetURL, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return resp, translator.FormatOpenAI, targetURL, nil
	}

	sseResp := newSSEPipeResponse(func(emit func(string) error) {
		defer resp.Body.Close()
		chunkID := "chatcmpl-ws-" + uuid.NewString()[:8]
		created := time.Now().Unix()
		sentRole := false
		var promptTok, compTok uint64
		var pending []byte
		tmp := make([]byte, 32*1024)

		emitRole := func() {
			if !sentRole {
				sentRole = true
				_ = emit(formatOpenAISSEChunk(chunkID, created, model, map[string]any{"role": "assistant", "content": ""}, nil, nil))
			}
		}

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
					if flag == 0x80 {
						continue
					}
					if flag != 0x00 {
						continue
					}
					kind, txt, _, p, c := decodeWindsurfChunk(frame)
					switch kind {
					case "content":
						emitRole()
						_ = emit(formatOpenAISSEChunk(chunkID, created, model, map[string]any{"content": txt}, nil, nil))
					case "done":
						promptTok, compTok = p, c
					}
				}
				pending = append([]byte(nil), pending[off:]...)
			}
			if rErr != nil {
				break
			}
		}
		emitRole()
		var usage map[string]any
		if promptTok > 0 || compTok > 0 {
			usage = map[string]any{
				"prompt_tokens":     promptTok,
				"completion_tokens": compTok,
				"total_tokens":      promptTok + compTok,
			}
		}
		_ = emit(formatOpenAISSEChunk(chunkID, created, model, map[string]any{}, "stop", usage))
		_ = emit("data: [DONE]\n\n")
	})

	return sseResp, translator.FormatOpenAI, targetURL, nil
}
