package router

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"nexroute/internal/storage"
	"nexroute/internal/translator"
)

const (
	awsQuickSurface          = "QUICK_WORK_DESKTOP_WINDOWS"
	awsQuickAppVersion       = "1.2.4660"
	awsQuickUpstreamLimit    = 60 * 1024
	awsQuickSystemCap        = 32 * 1024
	awsQuickUserTurnCap      = 24 * 1024
	awsQuickToolResultCap    = 12 * 1024
	awsQuickStaleToolCap     = 1024
	awsQuickTurnIdleTimeout  = 180 * time.Second
	awsQuickSessionAckWait   = 8 * time.Second
	awsQuickThreadCacheTTL   = 45 * time.Minute
	awsQuickThreadCacheLimit = 256
)

type awsQuickThreadEntry struct {
	ThreadID string
	LastUsed time.Time
}

var (
	awsQuickMutexMu    sync.Mutex
	awsQuickConnLocks  = map[string]*sync.Mutex{}
	awsQuickThreadsMu  sync.Mutex
	awsQuickThreadPool = map[string]awsQuickThreadEntry{}
)

func lockAWSQuickConn(connID string) func() {
	if connID == "" {
		connID = "anon"
	}
	awsQuickMutexMu.Lock()
	mu, ok := awsQuickConnLocks[connID]
	if !ok {
		mu = &sync.Mutex{}
		awsQuickConnLocks[connID] = mu
	}
	awsQuickMutexMu.Unlock()
	mu.Lock()
	return mu.Unlock
}

func awsQuickThreadLookup(scopeKey string) (string, bool) {
	awsQuickThreadsMu.Lock()
	defer awsQuickThreadsMu.Unlock()
	now := time.Now()
	for k, v := range awsQuickThreadPool {
		if now.Sub(v.LastUsed) > awsQuickThreadCacheTTL {
			delete(awsQuickThreadPool, k)
		}
	}
	if ent, ok := awsQuickThreadPool[scopeKey]; ok {
		delete(awsQuickThreadPool, scopeKey)
		return ent.ThreadID, true
	}
	return "", false
}

func awsQuickThreadStore(scopeKey, threadID string) {
	if scopeKey == "" || threadID == "" {
		return
	}
	awsQuickThreadsMu.Lock()
	defer awsQuickThreadsMu.Unlock()
	if len(awsQuickThreadPool) >= awsQuickThreadCacheLimit {
		var oldestK string
		var oldestT time.Time
		for k, v := range awsQuickThreadPool {
			if oldestK == "" || v.LastUsed.Before(oldestT) {
				oldestK = k
				oldestT = v.LastUsed
			}
		}
		if oldestK != "" {
			delete(awsQuickThreadPool, oldestK)
		}
	}
	awsQuickThreadPool[scopeKey] = awsQuickThreadEntry{ThreadID: threadID, LastUsed: time.Now()}
}

// executeAWSQuick runs a chat completion over Amazon Quick's bidirectional WebSocket
// using AWS EventStream framing and emits standard OpenAI SSE chunks.
func (e *Engine) executeAWSQuick(
	ctx context.Context,
	conn *storage.ProviderConnection,
	openaiBody map[string]any,
	model string,
	settings storage.Settings,
) (*http.Response, string, string, error) {
	e.ensureFreshOAuthToken(ctx, conn)
	psd := map[string]any{}
	if conn != nil && conn.ProviderSpecificData != nil {
		psd = conn.ProviderSpecificData
	}

	wsHost := strAny(psd["wsHost"])
	if wsHost == "" {
		if tenant := strAny(psd["tenantUrl"]); tenant != "" {
			if u, err := url.Parse(tenant); err == nil {
				wsHost = u.Host
			}
		}
	}
	if wsHost == "" {
		return newJSONErrorResponse(http.StatusUnauthorized, "Amazon Quick connection is missing wsHost — reconnect the provider", "authentication_error"), translator.FormatOpenAI, "wss://aws-quick", nil
	}

	idToken := strings.TrimSpace(conn.AccessToken)
	if idToken == "" {
		idToken = strings.TrimSpace(conn.IDToken)
	}
	if idToken == "" {
		return newJSONErrorResponse(http.StatusUnauthorized, "Amazon Quick connection has no access token — reconnect the provider", "authentication_error"), translator.FormatOpenAI, "wss://aws-quick", nil
	}

	msgs, _ := openaiBody["messages"].([]any)
	if len(msgs) == 0 {
		return newJSONErrorResponse(http.StatusBadRequest, "messages is required", "invalid_request_error"), translator.FormatOpenAI, "wss://aws-quick", nil
	}

	stage := strAny(psd["stage"])
	if stage == "" {
		stage = "prod"
	}
	appVer := strAny(psd["appVersion"])
	if appVer == "" {
		appVer = awsQuickAppVersion
	}
	actorARN := strAny(psd["actorArn"])
	outpostID := strAny(psd["outpostId"])

	wsBase := strings.TrimRight(wsHost, "/")
	if !strings.HasPrefix(wsBase, "ws://") && !strings.HasPrefix(wsBase, "wss://") {
		wsBase = "wss://" + wsBase
	}
	q := url.Values{}
	q.Set("surfaceType", awsQuickSurface)
	q.Set("token", idToken)
	if outpostID != "" {
		q.Set("outpostId", outpostID)
	}
	q.Set("workingSessionId", uuid.NewString())
	q.Set("channel", stage)
	wsURL := wsBase + "/streaming/quickwork-chat-bidirectional-stream?" + q.Encode()

	proxyURL, noProxy := e.resolveProxyURL(conn, settings)

	mode, effort := awsQuickModeAndEffort(model, openaiBody)
	systemText, convo := awsQuickSplitMessages(msgs)
	tools := awsQuickExtractTools(openaiBody)
	toolChoice := openaiBody["tool_choice"]

	if tcStr, ok := toolChoice.(string); ok && tcStr == "none" {
		tools = nil
	} else if tcMap, ok := toolChoice.(map[string]any); ok && strAny(tcMap["type"]) == "none" {
		tools = nil
	}

	systemPrompt := capMiddleString(systemText, awsQuickSystemCap)
	plainMarkdownNote := "Reply in plain Markdown only. Do not emit <decision>, <option>, <artifact> or <sources> blocks; present choices as a Markdown bullet list instead."
	if systemPrompt != "" {
		systemPrompt += "\n\n" + plainMarkdownNote
	}
	customPrompt := "Calling context: this chat is driven by an external application and has no connected device. Built-in tools that need the user's device (local files, apps) cannot run in this session — say so plainly rather than attempting them."
	if len(tools) > 0 {
		customPrompt = "Calling context: this chat is driven by an external application. The client tools listed in the message are executed by that application on the user's machine; this session has no connected device, so built-in device tools (local files, apps) cannot run here. For questions about the user's project, files or code, call the client tools to read current contents — earlier tool results may be partial, and a fresh read beats guessing."
	}

	textCap := awsQuickUpstreamLimit - len(systemPrompt) - len(customPrompt) - 1024
	if textCap < 8192 {
		textCap = 8192
	}

	scopeHash := awsQuickPrefixHash(conn.ID, mode, effort, systemText, tools, convo)
	threadID, reused := awsQuickThreadLookup(scopeHash)
	if !reused {
		threadID = uuid.NewString()
	}

	preamble := ""
	if len(tools) > 0 {
		if reused {
			preamble = awsQuickBuildToolPreamble(tools, toolChoice, true)
		} else {
			preamble = awsQuickFitToolPreamble(tools, toolChoice, textCap)
		}
	}
	textBudget := textCap - len(preamble)
	if textBudget < 4096 {
		textBudget = 4096
	}

	var transcript string
	if reused && len(convo) > 0 {
		transcript = awsQuickRenderMessages(convo[len(convo)-1:], textBudget)
	} else {
		transcript = awsQuickRenderMessages(convo, textBudget)
	}
	upstreamText := transcript
	if preamble != "" {
		upstreamText = preamble + "\n\n" + transcript
	}
	if len(upstreamText) > textCap {
		upstreamText = capHeadString(transcript, textCap)
	}
	if strings.TrimSpace(upstreamText) == "" {
		upstreamText = "(empty)"
	}

	payload := map[string]any{
		"thread_id":     threadID,
		"text":          upstreamText,
		"message_id":    uuid.NewString(),
		"agent_mode":    mode,
		"user_timezone": "UTC",
		"user_locale":   "en-US",
	}
	if effort != "" {
		payload["thinking_effort"] = effort
	}
	if systemPrompt != "" {
		payload["system_prompt"] = systemPrompt
	}
	if customPrompt != "" {
		payload["custom_prompt"] = customPrompt
	}
	if len(tools) > 0 {
		payload["web_search_enabled"] = false
	}

	unlock := lockAWSQuickConn(conn.ID)
	ws, err := dialWebSocket(ctx, wsURL, nil, proxyURL, noProxy)
	if err != nil {
		unlock()
		return newJSONErrorResponse(http.StatusBadGateway, fmt.Sprintf("AWS Quick WebSocket connect failed: %v", err), "api_error"), translator.FormatOpenAI, wsURL, nil
	}

	// Send session_connect and await session_established/connected ack.
	connectFrame := awsQuickWrapEvent(map[string]any{
		"type": "session_connect",
		"payload": map[string]any{
			"actor_id":    actorARN,
			"surfaceType": awsQuickSurface,
			"outpostId":   outpostID,
			"appVersion":  appVer,
		},
	})
	if err := ws.WriteFrame(wsOpBinary, connectFrame); err != nil {
		_ = ws.Close()
		unlock()
		return newJSONErrorResponse(http.StatusBadGateway, fmt.Sprintf("AWS Quick handshake write failed: %v", err), "api_error"), translator.FormatOpenAI, wsURL, nil
	}

	var esBuf []byte
	ackDeadline := time.Now().Add(awsQuickSessionAckWait)
	for time.Now().Before(ackDeadline) {
		op, frame, rErr := ws.ReadMessage(time.Until(ackDeadline))
		if rErr != nil {
			break
		}
		if op != wsOpBinary && op != wsOpText {
			continue
		}
		esBuf = append(esBuf, frame...)
		msgs, consumed, _ := drainAWSEventStream(esBuf)
		esBuf = append([]byte(nil), esBuf[consumed:]...)
		acked := false
		for _, m := range msgs {
			if evt := decodeAWSQuickOutputEvent(m); evt != nil {
				t := strAny(evt["type"])
				if t == "session_established" || t == "connected" {
					acked = true
				} else if t == "error" {
					msg := firstNonEmptyStr(strAny(evt["message"]), strAny(evt["code"]), "session error")
					_ = ws.Close()
					unlock()
					status := http.StatusBadGateway
					if strings.Contains(strings.ToLower(msg), "limitexceeded") || strings.Contains(strings.ToLower(msg), "throttl") {
						status = http.StatusTooManyRequests
					} else if strings.Contains(strings.ToLower(msg), "unauthoriz") || strings.Contains(strings.ToLower(msg), "token") {
						status = http.StatusUnauthorized
					}
					return newJSONErrorResponse(status, msg, "api_error"), translator.FormatOpenAI, wsURL, nil
				}
			}
		}
		if acked {
			break
		}
	}

	// Send user_message frame.
	userFrame := awsQuickWrapEvent(map[string]any{
		"type":    "user_message",
		"payload": payload,
	})
	if err := ws.WriteFrame(wsOpBinary, userFrame); err != nil {
		_ = ws.Close()
		unlock()
		return newJSONErrorResponse(http.StatusBadGateway, fmt.Sprintf("AWS Quick send message failed: %v", err), "api_error"), translator.FormatOpenAI, wsURL, nil
	}

	reqModel := model
	if strings.TrimSpace(reqModel) == "" {
		reqModel = "smart"
	}

	resp := newSSEPipeResponse(func(emit func(string) error) {
		defer unlock()
		defer ws.Close()

		chunkID := "chatcmpl-quick-" + threadID[:8]
		created := time.Now().Unix()
		sentRole := false
		fedText := false
		toolIdx := 0
		var fullText strings.Builder
		var finalUsage map[string]any
		var markup awsQuickMarkupFilter
		var parser awsQuickToolParser
		hasToolParsers := len(tools) > 0

		emitRole := func() error {
			if sentRole {
				return nil
			}
			sentRole = true
			return emit(formatOpenAISSEChunk(chunkID, created, reqModel, map[string]any{"role": "assistant", "content": ""}, nil, nil))
		}

		emitTextAndTools := func(txt string) error {
			if txt == "" {
				return nil
			}
			if !hasToolParsers {
				fullText.WriteString(txt)
				if err := emitRole(); err != nil {
					return err
				}
				return emit(formatOpenAISSEChunk(chunkID, created, reqModel, map[string]any{"content": txt}, nil, nil))
			}
			vis, calls := parser.Push(txt)
			if vis != "" {
				fullText.WriteString(vis)
				if err := emitRole(); err != nil {
					return err
				}
				if err := emit(formatOpenAISSEChunk(chunkID, created, reqModel, map[string]any{"content": vis}, nil, nil)); err != nil {
					return err
				}
			}
			for _, c := range calls {
				if err := emitRole(); err != nil {
					return err
				}
				callID := "call_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:24]
				if err := emit(formatOpenAISSEChunk(chunkID, created, reqModel, map[string]any{
					"tool_calls": []any{
						map[string]any{
							"index": toolIdx,
							"id":    callID,
							"type":  "function",
							"function": map[string]any{
								"name":      c.Name,
								"arguments": c.Arguments,
							},
						},
					},
				}, nil, nil)); err != nil {
					return err
				}
				toolIdx++
			}
			return nil
		}

	readLoop:
		for {
			if ctx.Err() != nil {
				break
			}
			op, frame, rErr := ws.ReadMessage(awsQuickTurnIdleTimeout)
			if rErr != nil {
				break
			}
			if op != wsOpBinary && op != wsOpText {
				continue
			}
			esBuf = append(esBuf, frame...)
			msgs, consumed, desync := drainAWSEventStream(esBuf)
			esBuf = append([]byte(nil), esBuf[consumed:]...)
			for _, m := range msgs {
				evt := decodeAWSQuickOutputEvent(m)
				if evt == nil {
					continue
				}
				et := strAny(evt["type"])
				p, _ := evt["payload"].(map[string]any)
				switch et {
				case "text_delta":
					if d, ok := p["delta"].(string); ok && d != "" {
						fedText = true
						clean := markup.Push(d)
						if err := emitTextAndTools(clean); err != nil {
							break readLoop
						}
					}
				case "thinking_delta":
					if d, ok := p["delta"].(string); ok && d != "" {
						_ = emitRole()
						if err := emit(formatOpenAISSEChunk(chunkID, created, reqModel, map[string]any{"reasoning_content": d}, nil, nil)); err != nil {
							break readLoop
						}
					}
				case "turn_usage":
					if u := awsQuickUsageFromPayload(p); u != nil {
						finalUsage = u
					}
				case "message_complete":
					if !fedText {
						if txt, ok := p["text"].(string); ok && txt != "" {
							clean := markup.Push(txt)
							if err := emitTextAndTools(clean); err != nil {
								break readLoop
							}
						}
					}
					if cont, _ := p["continuation_expected"].(bool); !cont {
						break readLoop
					}
				case "stream_ended", "turn_aborted":
					break readLoop
				case "error", "guardrail_blocked", "stream_truncated":
					errMsg := firstNonEmptyStr(strAny(p["message"]), strAny(p["reason"]), strAny(p["error"]), strAny(evt["message"]), et)
					_ = emitRole()
					_ = emit(formatOpenAISSEChunk(chunkID, created, reqModel, map[string]any{"content": "\n\n[Amazon Quick error: " + errMsg + "]"}, "stop", finalUsage))
					_ = emit("data: [DONE]\n\n")
					return
				}
			}
			if desync {
				break
			}
		}

		if rem := markup.End(); rem != "" {
			_ = emitTextAndTools(rem)
		}
		if hasToolParsers {
			vis, calls := parser.End()
			if vis != "" {
				fullText.WriteString(vis)
				_ = emitRole()
				_ = emit(formatOpenAISSEChunk(chunkID, created, reqModel, map[string]any{"content": vis}, nil, nil))
			}
			for _, c := range calls {
				_ = emitRole()
				callID := "call_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:24]
				_ = emit(formatOpenAISSEChunk(chunkID, created, reqModel, map[string]any{
					"tool_calls": []any{
						map[string]any{
							"index": toolIdx,
							"id":    callID,
							"type":  "function",
							"function": map[string]any{
								"name":      c.Name,
								"arguments": c.Arguments,
							},
						},
					},
				}, nil, nil))
				toolIdx++
			}
		}

		if fullText.Len() > 0 || toolIdx > 0 {
			nextHash := awsQuickExtendHash(scopeHash, fullText.String())
			awsQuickThreadStore(nextHash, threadID)
		}
		_ = emitRole()
		finishReason := "stop"
		if toolIdx > 0 {
			finishReason = "tool_calls"
		}
		_ = emit(formatOpenAISSEChunk(chunkID, created, reqModel, map[string]any{}, finishReason, finalUsage))
		_ = emit("data: [DONE]\n\n")
	})

	return resp, translator.FormatOpenAI, wsURL, nil
}

func awsQuickWrapEvent(obj map[string]any) []byte {
	inner, _ := json.Marshal(obj)
	outer, _ := json.Marshal(map[string]any{
		"eventType": "rawInputEvent",
		"payload": map[string]any{
			"payload": base64.StdEncoding.EncodeToString(inner),
		},
	})
	return outer
}

func decodeAWSQuickOutputEvent(m awsEventStreamMsg) map[string]any {
	mt := m.HeaderString(":message-type")
	if mt == "error" || mt == "exception" {
		code := firstNonEmptyStr(m.HeaderString(":error-code"), m.HeaderString(":exception-type"), "error")
		msg := firstNonEmptyStr(m.HeaderString(":error-message"), string(m.Payload))
		return map[string]any{"type": "error", "code": code, "message": msg}
	}
	if m.HeaderString(":event-type") != "rawOutputEvent" || len(m.Payload) == 0 {
		return nil
	}
	var outer map[string]any
	if err := json.Unmarshal(m.Payload, &outer); err != nil {
		return nil
	}
	b64, _ := outer["payload"].(string)
	if b64 == "" {
		return nil
	}
	rawInner, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return nil
	}
	var evt map[string]any
	if err := json.Unmarshal(rawInner, &evt); err != nil {
		return nil
	}
	return evt
}

func awsQuickUsageFromPayload(p map[string]any) map[string]any {
	if p == nil {
		return nil
	}
	input := int(firstPositiveFloat(numAny(p["input_tokens"]), numAny(p["inputTokens"])))
	cached := int(firstPositiveFloat(numAny(p["cache_read_tokens"]), numAny(p["cached_input_tokens"]), numAny(p["cachedInputTokens"])))
	written := int(firstPositiveFloat(numAny(p["cache_write_tokens"]), numAny(p["cacheWriteTokens"])))
	output := int(firstPositiveFloat(numAny(p["output_tokens"]), numAny(p["outputTokens"])))
	prompt := input + cached + written
	total := int(firstPositiveFloat(numAny(p["total_tokens"]), numAny(p["totalTokens"])))
	if total == 0 {
		total = prompt + output
	}
	u := map[string]any{
		"prompt_tokens":     prompt,
		"completion_tokens": output,
		"total_tokens":      total,
	}
	if cached > 0 {
		u["prompt_tokens_details"] = map[string]any{"cached_tokens": cached}
	}
	return u
}

func awsQuickModeAndEffort(model string, body map[string]any) (string, string) {
	low := strings.ToLower(strings.TrimSpace(model))
	mode := "smart"
	switch {
	case strings.Contains(low, "fast"):
		mode = "fast"
	case strings.Contains(low, "balanced"):
		mode = "balanced"
	case strings.Contains(low, "advanced"):
		mode = "advanced"
	case strings.Contains(low, "smart"):
		mode = "smart"
	}
	effort := strings.ToLower(strings.TrimSpace(strAny(body["reasoning_effort"])))
	if effort == "none" || effort == "off" {
		effort = ""
	}
	return mode, effort
}

func awsQuickSplitMessages(msgs []any) (string, []map[string]any) {
	var sysParts []string
	var convo []map[string]any
	for _, raw := range msgs {
		m, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		role := strings.ToLower(strings.TrimSpace(strAny(m["role"])))
		if role == "system" || role == "developer" {
			if txt := extractAnyContentText(m["content"]); txt != "" {
				sysParts = append(sysParts, txt)
			}
			continue
		}
		convo = append(convo, m)
	}
	return strings.Join(sysParts, "\n\n"), convo
}

func awsQuickRenderMessages(convo []map[string]any, maxBytes int) string {
	var blocks []string
	for i, m := range convo {
		role := strings.ToLower(strings.TrimSpace(strAny(m["role"])))
		txt := extractAnyContentText(m["content"])
		switch role {
		case "tool", "function":
			capLen := awsQuickToolResultCap
			if i < len(convo)-2 {
				capLen = awsQuickStaleToolCap
			}
			txt = capHeadString(txt, capLen)
			id := strAny(m["tool_call_id"])
			if id != "" {
				blocks = append(blocks, fmt.Sprintf("[tool_result id=%s]\n%s", id, txt))
			} else {
				blocks = append(blocks, "[tool_result]\n"+txt)
			}
		case "assistant":
			if tcs, ok := m["tool_calls"].([]any); ok && len(tcs) > 0 {
				var callLines []string
				for _, tcRaw := range tcs {
					if tc, ok := tcRaw.(map[string]any); ok {
						fn, _ := tc["function"].(map[string]any)
						callLines = append(callLines, fmt.Sprintf("<tool_call>\n{\"name\":%q,\"arguments\":%s}\n</tool_call>", strAny(fn["name"]), firstNonEmptyStr(strAny(fn["arguments"]), "{}")))
					}
				}
				if txt != "" {
					txt += "\n" + strings.Join(callLines, "\n")
				} else {
					txt = strings.Join(callLines, "\n")
				}
			}
			blocks = append(blocks, "assistant: "+txt)
		default:
			if i == len(convo)-1 {
				blocks = append(blocks, capHeadString(txt, awsQuickUserTurnCap))
			} else {
				blocks = append(blocks, "user: "+capHeadString(txt, awsQuickUserTurnCap))
			}
		}
	}
	joined := strings.Join(blocks, "\n\n")
	if len(joined) <= maxBytes {
		return joined
	}
	for len(blocks) > 1 && len(joined) > maxBytes {
		blocks = blocks[1:]
		joined = "[earlier messages omitted to fit frame]\n\n" + strings.Join(blocks, "\n\n")
	}
	if len(joined) > maxBytes {
		return capHeadString(joined, maxBytes)
	}
	return joined
}

func awsQuickExtractTools(body map[string]any) []map[string]any {
	raw, _ := body["tools"].([]any)
	var out []map[string]any
	for _, item := range raw {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if fn, ok := m["function"].(map[string]any); ok {
			out = append(out, fn)
		} else if strAny(m["name"]) != "" {
			out = append(out, m)
		}
	}
	return out
}

func awsQuickFitToolPreamble(tools []map[string]any, choice any, textCap int) string {
	pre := awsQuickBuildToolPreamble(tools, choice, false)
	if len(pre) > textCap-8192 {
		// Compact version without parameter schemas
		var names []string
		for _, t := range tools {
			names = append(names, fmt.Sprintf("- %s: %s", strAny(t["name"]), capHeadString(strAny(t["description"]), 120)))
		}
		pre = "Available client tools (call by emitting <tool_call>{\"name\":\"...\",\"arguments\":{...}}</tool_call>):\n" + strings.Join(names, "\n")
	}
	return pre
}

func awsQuickBuildToolPreamble(tools []map[string]any, _ any, reminder bool) string {
	if len(tools) == 0 {
		return ""
	}
	if reminder {
		var names []string
		for _, t := range tools {
			names = append(names, strAny(t["name"]))
		}
		return "Client tools available (" + strings.Join(names, ", ") + "). Call via <tool_call>{\"name\":\"...\",\"arguments\":{...}}</tool_call>."
	}
	b, _ := json.Marshal(tools)
	return "You have access to the following client tools. To invoke a tool, output ONLY a block in this exact format:\n<tool_call>\n{\"name\":\"<tool_name>\",\"arguments\":<json_object>}\n</tool_call>\nTools:\n" + string(b)
}

func awsQuickPrefixHash(connID, mode, effort, sys string, tools []map[string]any, convo []map[string]any) string {
	h := sha256.New()
	h.Write([]byte(connID + "\x00" + mode + "\x00" + effort + "\x00" + sys + "\x00"))
	for _, t := range tools {
		h.Write([]byte(strAny(t["name"]) + ","))
	}
	// Hash all messages except the last user turn so continuation matches prior turn's end.
	limit := len(convo) - 1
	if limit < 0 {
		limit = 0
	}
	for i := 0; i < limit; i++ {
		b, _ := json.Marshal(convo[i])
		h.Write(b)
	}
	return hex.EncodeToString(h.Sum(nil))[:24]
}

func awsQuickExtendHash(prevHash, assistantReply string) string {
	h := sha256.New()
	h.Write([]byte(prevHash + "\x00" + assistantReply))
	return hex.EncodeToString(h.Sum(nil))[:24]
}

type awsQuickParsedCall struct {
	Name      string
	Arguments string
}

type awsQuickToolParser struct {
	buf strings.Builder
}

var awsQuickToolCallRe = regexp.MustCompile(`(?s)<tool_call>\s*(\{.*?\})\s*</tool_call>`)

func (p *awsQuickToolParser) Push(chunk string) (string, []awsQuickParsedCall) {
	p.buf.WriteString(chunk)
	s := p.buf.String()
	var vis strings.Builder
	var calls []awsQuickParsedCall
	last := 0
	for _, loc := range awsQuickToolCallRe.FindAllStringSubmatchIndex(s, -1) {
		vis.WriteString(s[last:loc[0]])
		jsonRaw := s[loc[2]:loc[3]]
		var parsed struct {
			Name      string `json:"name"`
			Arguments any    `json:"arguments"`
		}
		if err := json.Unmarshal([]byte(jsonRaw), &parsed); err == nil && parsed.Name != "" {
			argsBytes, _ := json.Marshal(parsed.Arguments)
			if len(argsBytes) == 0 || string(argsBytes) == "null" {
				argsBytes = []byte("{}")
			}
			calls = append(calls, awsQuickParsedCall{Name: parsed.Name, Arguments: string(argsBytes)})
		} else {
			vis.WriteString(s[loc[0]:loc[1]])
		}
		last = loc[1]
	}
	rest := s[last:]
	// Hold partial <tool_call prefix if present at tail.
	if idx := strings.LastIndex(rest, "<"); idx >= 0 {
		tail := rest[idx:]
		if strings.HasPrefix("<tool_call>", tail) || strings.HasPrefix(tail, "<tool_call>") {
			vis.WriteString(rest[:idx])
			p.buf.Reset()
			p.buf.WriteString(tail)
			return vis.String(), calls
		}
	}
	vis.WriteString(rest)
	p.buf.Reset()
	return vis.String(), calls
}

func (p *awsQuickToolParser) End() (string, []awsQuickParsedCall) {
	if p.buf.Len() == 0 {
		return "", nil
	}
	rest := p.buf.String()
	p.buf.Reset()
	return rest, nil
}

type awsQuickMarkupFilter struct {
	buf strings.Builder
}

var awsQuickWidgetRe = regexp.MustCompile(`(?s)<(?:decision|option|artifact|sources)(?:\s[^>]*)?>.*?</(?:decision|option|artifact|sources)>`)

func (f *awsQuickMarkupFilter) Push(chunk string) string {
	f.buf.WriteString(chunk)
	s := f.buf.String()
	s = awsQuickWidgetRe.ReplaceAllString(s, "")
	for _, tag := range []string{"<decision", "<option", "<artifact", "<sources"} {
		if idx := strings.LastIndex(s, tag); idx >= 0 {
			f.buf.Reset()
			f.buf.WriteString(s[idx:])
			return s[:idx]
		}
	}
	f.buf.Reset()
	return s
}

func (f *awsQuickMarkupFilter) End() string {
	s := f.buf.String()
	f.buf.Reset()
	return awsQuickWidgetRe.ReplaceAllString(s, "")
}

func capMiddleString(s string, maxBytes int) string {
	if len(s) <= maxBytes || maxBytes < 64 {
		return s
	}
	half := (maxBytes - 32) / 2
	return s[:half] + "\n...[truncated]...\n" + s[len(s)-half:]
}

func capHeadString(s string, maxBytes int) string {
	if len(s) <= maxBytes || maxBytes < 16 {
		return s
	}
	return s[:maxBytes-16] + "\n...[truncated]"
}

func extractAnyContentText(content any) string {
	switch v := content.(type) {
	case string:
		return v
	case []any:
		var parts []string
		for _, item := range v {
			if m, ok := item.(map[string]any); ok {
				if t := strAny(m["text"]); t != "" {
					parts = append(parts, t)
				} else if c := strAny(m["content"]); c != "" {
					parts = append(parts, c)
				}
			}
		}
		return strings.Join(parts, "\n")
	default:
		return ""
	}
}

func numAny(v any) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case int:
		return float64(n)
	case int64:
		return float64(n)
	case json.Number:
		f, _ := n.Float64()
		return f
	default:
		return 0
	}
}

func firstPositiveFloat(vals ...float64) float64 {
	for _, v := range vals {
		if v > 0 {
			return v
		}
	}
	return 0
}
