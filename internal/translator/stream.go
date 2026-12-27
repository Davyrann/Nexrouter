package translator

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Usage holds normalized token counts for a single LLM request.
type Usage struct {
	PromptTokens     int64 `json:"prompt_tokens"`
	CompletionTokens int64 `json:"completion_tokens"`
	CachedTokens     int64 `json:"cached_tokens,omitempty"`
}

// StreamHooks allows callers (guardrails, telemetry) to intercept outbound stream chunks.
type StreamHooks struct {
	MaskText     func(string) string
	OnFirstToken func(time.Time)
}

// StreamResult summarizes the completed SSE stream for usage & request-detail recording.
type StreamResult struct {
	Usage        Usage
	Content      string
	Thinking     string
	HasToolCalls bool
	TTFTMs       int64
	TotalMs      int64
	Chunks       int
}

type streamDelta struct {
	Text         string
	Thinking     string
	ToolCalls    []map[string]any
	FinishReason string
	Usage        *Usage
	Error        any
	Done         bool
}

// TranslateSSEStream reads an upstream SSE (or Ollama NDJSON) stream in upstreamFormat,
// translates each chunk in real time into clientFormat, writes & flushes to w, and returns
// aggregated metrics and usage.
func TranslateSSEStream(
	ctx context.Context,
	clientFormat, upstreamFormat, model string,
	upstream io.Reader,
	w http.ResponseWriter,
	hooks StreamHooks,
) (StreamResult, error) {
	start := time.Now()
	var res StreamResult

	flusher, _ := w.(http.Flusher)
	if clientFormat == FormatOllama {
		w.Header().Set("Content-Type", "application/x-ndjson; charset=utf-8")
	} else {
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	}
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	if flusher != nil {
		flusher.Flush()
	}

	writeFrame := func(frame string) error {
		if frame == "" {
			return nil
		}
		if _, err := io.WriteString(w, frame); err != nil {
			return err
		}
		if flusher != nil {
			flusher.Flush()
		}
		return nil
	}

	var contentBuf strings.Builder
	var thinkingBuf strings.Builder
	streamID := fmt.Sprintf("chatcmpl-%d", time.Now().UnixNano())
	started := false
	claudeStarted := false
	responsesStarted := false
	firstTokenRecorded := false
	streamToolCallIDs := map[int]string{}
	var upstreamErrMsg string

	emitDelta := func(d streamDelta) error {
		if d.Error != nil {
			if upstreamErrMsg == "" {
				switch ev := d.Error.(type) {
				case string:
					upstreamErrMsg = ev
				case map[string]any:
					upstreamErrMsg = asString(ev["message"])
					if upstreamErrMsg == "" {
						upstreamErrMsg = asString(ev["code"])
					}
				}
				if upstreamErrMsg == "" {
					b, _ := json.Marshal(d.Error)
					upstreamErrMsg = string(b)
				}
			}
			b, _ := json.Marshal(map[string]any{"error": d.Error})
			if err := writeFrame("data: " + string(b) + "\n\n"); err != nil {
				return err
			}
		}
		if hooks.MaskText != nil {
			if d.Text != "" {
				d.Text = hooks.MaskText(d.Text)
			}
			if d.Thinking != "" {
				d.Thinking = hooks.MaskText(d.Thinking)
			}
		}
		if d.Text != "" {
			contentBuf.WriteString(d.Text)
		}
		if d.Thinking != "" {
			thinkingBuf.WriteString(d.Thinking)
		}
		if len(d.ToolCalls) > 0 {
			res.HasToolCalls = true
			for idx, tc := range d.ToolCalls {
				tcIdx := idx
				if v, ok := tc["index"]; ok {
					tcIdx = int(asInt64(v))
				}
				idStr, hasIDStr := tc["id"].(string)
				fn, _ := tc["function"].(map[string]any)
				fnName, hasFnName := "", false
				if fn != nil {
					fnName, hasFnName = fn["name"].(string)
				}
				if hasIDStr && idStr != "" {
					streamToolCallIDs[tcIdx] = idStr
				} else if (hasFnName && fnName != "") || (streamToolCallIDs[tcIdx] == "" && asString(tc["type"]) == "function") {
					synthID := fmt.Sprintf("call_%x_%d", time.Now().UnixMilli(), tcIdx)
					tc["id"] = synthID
					streamToolCallIDs[tcIdx] = synthID
				} else if streamToolCallIDs[tcIdx] != "" {
					if idVal, exists := tc["id"]; exists && idVal == nil {
						delete(tc, "id")
					}
					if fn != nil {
						if nVal, exists := fn["name"]; exists && nVal == nil {
							delete(fn, "name")
						}
					}
				}
			}
		}
		if d.Usage != nil {
			if d.Usage.PromptTokens > 0 {
				res.Usage.PromptTokens = d.Usage.PromptTokens
			}
			if d.Usage.CompletionTokens > 0 {
				res.Usage.CompletionTokens = d.Usage.CompletionTokens
			}
			if d.Usage.CachedTokens > 0 {
				res.Usage.CachedTokens = d.Usage.CachedTokens
			}
		}
		if !firstTokenRecorded && (d.Text != "" || d.Thinking != "" || len(d.ToolCalls) > 0) {
			firstTokenRecorded = true
			now := time.Now()
			res.TTFTMs = now.Sub(start).Milliseconds()
			if hooks.OnFirstToken != nil {
				hooks.OnFirstToken(now)
			}
		}
		if d.Text == "" && d.Thinking == "" && len(d.ToolCalls) == 0 && d.FinishReason == "" && d.Usage == nil {
			return nil
		}

		res.Chunks++
		switch clientFormat {
		case FormatClaude:
			if !claudeStarted {
				claudeStarted = true
				msgStart, _ := json.Marshal(map[string]any{
					"type": "message_start",
					"message": map[string]any{
						"id":      streamID,
						"type":    "message",
						"role":    "assistant",
						"model":   model,
						"content": []any{},
						"usage":   map[string]any{"input_tokens": res.Usage.PromptTokens, "output_tokens": 0},
					},
				})
				if err := writeFrame("event: message_start\ndata: " + string(msgStart) + "\n\n"); err != nil {
					return err
				}
				blkStart, _ := json.Marshal(map[string]any{
					"type":          "content_block_start",
					"index":         0,
					"content_block": map[string]any{"type": "text", "text": ""},
				})
				if err := writeFrame("event: content_block_start\ndata: " + string(blkStart) + "\n\n"); err != nil {
					return err
				}
			}
			if d.Thinking != "" {
				b, _ := json.Marshal(map[string]any{
					"type":  "content_block_delta",
					"index": 0,
					"delta": map[string]any{"type": "thinking_delta", "thinking": d.Thinking},
				})
				if err := writeFrame("event: content_block_delta\ndata: " + string(b) + "\n\n"); err != nil {
					return err
				}
			}
			if d.Text != "" {
				b, _ := json.Marshal(map[string]any{
					"type":  "content_block_delta",
					"index": 0,
					"delta": map[string]any{"type": "text_delta", "text": d.Text},
				})
				if err := writeFrame("event: content_block_delta\ndata: " + string(b) + "\n\n"); err != nil {
					return err
				}
			}
		case FormatGemini:
			if d.Text != "" || d.Thinking != "" {
				var parts []any
				if d.Thinking != "" {
					parts = append(parts, map[string]any{"text": d.Thinking, "thought": true})
				}
				if d.Text != "" {
					parts = append(parts, map[string]any{"text": d.Text})
				}
				chunk, _ := json.Marshal(map[string]any{
					"candidates": []any{
						map[string]any{
							"index":   0,
							"content": map[string]any{"role": "model", "parts": parts},
						},
					},
				})
				if err := writeFrame("data: " + string(chunk) + "\n\n"); err != nil {
					return err
				}
			}
		case FormatOpenAIResponses:
			if !responsesStarted {
				responsesStarted = true
				ev, _ := json.Marshal(map[string]any{
					"type":     "response.created",
					"response": map[string]any{"id": streamID, "object": "response", "status": "in_progress", "model": model},
				})
				if err := writeFrame("event: response.created\ndata: " + string(ev) + "\n\n"); err != nil {
					return err
				}
			}
			if d.Text != "" {
				ev, _ := json.Marshal(map[string]any{
					"type":  "response.output_text.delta",
					"delta": d.Text,
				})
				if err := writeFrame("event: response.output_text.delta\ndata: " + string(ev) + "\n\n"); err != nil {
					return err
				}
			}
		case FormatOllama:
			if d.Text != "" {
				ev, _ := json.Marshal(map[string]any{
					"model":      model,
					"created_at": time.Now().UTC().Format(time.RFC3339Nano),
					"message":    map[string]any{"role": "assistant", "content": d.Text},
					"done":       false,
				})
				if err := writeFrame(string(ev) + "\n"); err != nil {
					return err
				}
			}
		default: // FormatOpenAI
			deltaObj := map[string]any{}
			if !started {
				started = true
				deltaObj["role"] = "assistant"
			}
			if d.Text != "" {
				deltaObj["content"] = d.Text
			}
			if d.Thinking != "" {
				deltaObj["reasoning_content"] = d.Thinking
			}
			if len(d.ToolCalls) > 0 {
				deltaObj["tool_calls"] = d.ToolCalls
			}
			var fr any = nil
			if d.FinishReason != "" {
				fr = d.FinishReason
			}
			chunk := map[string]any{
				"id":      streamID,
				"object":  "chat.completion.chunk",
				"created": start.Unix(),
				"model":   model,
				"choices": []any{
					map[string]any{"index": 0, "delta": deltaObj, "finish_reason": fr},
				},
			}
			if d.Usage != nil && (d.Usage.PromptTokens > 0 || d.Usage.CompletionTokens > 0) {
				chunk["usage"] = usageToOpenAI(*d.Usage)
			}
			b, _ := json.Marshal(chunk)
			if err := writeFrame("data: " + string(b) + "\n\n"); err != nil {
				return err
			}
		}
		return nil
	}

	scanner := bufio.NewScanner(upstream)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)

	for scanner.Scan() {
		select {
		case <-ctx.Done():
			res.Content = contentBuf.String()
			res.Thinking = thinkingBuf.String()
			res.TotalMs = time.Since(start).Milliseconds()
			return res, ctx.Err()
		default:
		}

		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, ":") || strings.HasPrefix(line, "event:") {
			continue
		}

		dataStr := line
		if strings.HasPrefix(line, "data:") {
			dataStr = strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		} else if upstreamFormat != FormatOllama {
			continue
		}

		if dataStr == "[DONE]" {
			break
		}

		delta, ok := parseUpstreamStreamChunk(upstreamFormat, dataStr)
		if !ok {
			continue
		}
		if err := emitDelta(delta); err != nil {
			res.Content = contentBuf.String()
			res.Thinking = thinkingBuf.String()
			res.TotalMs = time.Since(start).Milliseconds()
			return res, err
		}
		if delta.Done {
			break
		}
	}

	res.Content = contentBuf.String()
	res.Thinking = thinkingBuf.String()
	res.TotalMs = time.Since(start).Milliseconds()

	if upstreamErrMsg != "" {
		return res, fmt.Errorf("stream error: %s", upstreamErrMsg)
	}

	// Empty stream guard: emit a format-specific in-band error frame so clients never hang or accept empty silent output.
	if res.Content == "" && res.Thinking == "" && !res.HasToolCalls && res.Usage.CompletionTokens == 0 {
		_ = writeFrame(buildEmptyStreamErrorFrame(clientFormat))
		return res, nil
	}

	// Emit clean terminal frame for client format.
	switch clientFormat {
	case FormatClaude:
		if claudeStarted {
			_ = writeFrame("event: content_block_stop\ndata: {\"type\":\"content_block_stop\",\"index\":0}\n\n")
			md, _ := json.Marshal(map[string]any{
				"type":  "message_delta",
				"delta": map[string]any{"stop_reason": "end_turn"},
				"usage": map[string]any{"output_tokens": res.Usage.CompletionTokens},
			})
			_ = writeFrame("event: message_delta\ndata: " + string(md) + "\n\n")
			_ = writeFrame("event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n")
		}
	case FormatOpenAIResponses:
		if responsesStarted {
			comp, _ := json.Marshal(map[string]any{
				"type": "response.completed",
				"response": map[string]any{
					"id":          streamID,
					"object":      "response",
					"status":      "completed",
					"model":       model,
					"output_text": res.Content,
					"usage": map[string]any{
						"input_tokens":  res.Usage.PromptTokens,
						"output_tokens": res.Usage.CompletionTokens,
						"total_tokens":  res.Usage.PromptTokens + res.Usage.CompletionTokens,
					},
				},
			})
			_ = writeFrame("event: response.completed\ndata: " + string(comp) + "\n\n")
		}
	case FormatOllama:
		ev, _ := json.Marshal(map[string]any{
			"model":             model,
			"created_at":        time.Now().UTC().Format(time.RFC3339Nano),
			"message":           map[string]any{"role": "assistant", "content": ""},
			"done":              true,
			"prompt_eval_count": res.Usage.PromptTokens,
			"eval_count":        res.Usage.CompletionTokens,
		})
		_ = writeFrame(string(ev) + "\n")
	case FormatGemini:
		// Gemini SSE ends cleanly on EOF.
	default:
		_ = writeFrame("data: [DONE]\n\n")
	}

	if scanner.Err() != nil {
		return res, scanner.Err()
	}
	if upstreamErrMsg != "" {
		return res, fmt.Errorf("stream error: %s", upstreamErrMsg)
	}
	return res, nil
}

// CollectSSEToJSON consumes an upstream SSE (or Ollama NDJSON) stream and builds
// a complete OpenAI chat.completion JSON object + Usage (for forced-streaming providers
// serving a non-streaming client).
func CollectSSEToJSON(ctx context.Context, upstreamFormat, model string, upstream io.Reader) (map[string]any, Usage, error) {
	scanner := bufio.NewScanner(upstream)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)

	var contentBuf strings.Builder
	var thinkingBuf strings.Builder
	var toolCalls []any
	var usage Usage
	finishReason := "stop"

	for scanner.Scan() {
		select {
		case <-ctx.Done():
			return nil, usage, ctx.Err()
		default:
		}
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, ":") || strings.HasPrefix(line, "event:") {
			continue
		}
		dataStr := line
		if strings.HasPrefix(line, "data:") {
			dataStr = strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		} else if upstreamFormat != FormatOllama {
			continue
		}
		if dataStr == "[DONE]" {
			break
		}
		d, ok := parseUpstreamStreamChunk(upstreamFormat, dataStr)
		if !ok {
			continue
		}
		contentBuf.WriteString(d.Text)
		thinkingBuf.WriteString(d.Thinking)
		for _, tc := range d.ToolCalls {
			toolCalls = append(toolCalls, tc)
		}
		if d.FinishReason != "" {
			finishReason = d.FinishReason
		}
		if d.Usage != nil {
			if d.Usage.PromptTokens > 0 {
				usage.PromptTokens = d.Usage.PromptTokens
			}
			if d.Usage.CompletionTokens > 0 {
				usage.CompletionTokens = d.Usage.CompletionTokens
			}
			if d.Usage.CachedTokens > 0 {
				usage.CachedTokens = d.Usage.CachedTokens
			}
		}
		if d.Done {
			break
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, usage, err
	}

	msg := map[string]any{"role": "assistant", "content": contentBuf.String()}
	if thinkingBuf.Len() > 0 {
		msg["reasoning_content"] = thinkingBuf.String()
	}
	if len(toolCalls) > 0 {
		msg["tool_calls"] = toolCalls
		finishReason = "tool_calls"
	}

	resp := map[string]any{
		"id":      fmt.Sprintf("chatcmpl-%d", time.Now().UnixNano()),
		"object":  "chat.completion",
		"created": time.Now().Unix(),
		"model":   model,
		"choices": []any{
			map[string]any{"index": 0, "message": msg, "finish_reason": finishReason},
		},
		"usage": usageToOpenAI(usage),
	}
	return resp, usage, nil
}

// WriteJSONAsSSE replays a complete OpenAI chat.completion response as synthetic SSE frames
// in clientFormat (used for semantic cache hits on streaming requests).
func WriteJSONAsSSE(w http.ResponseWriter, clientFormat, model string, openaiResp map[string]any) error {
	text := ExtractTextFromResponse(FormatOpenAI, openaiResp)
	u := ExtractUsage(FormatOpenAI, openaiResp)
	id := fallbackID(asString(openaiResp["id"]), "chatcmpl")

	flusher, _ := w.(http.Flusher)
	if clientFormat == FormatOllama {
		w.Header().Set("Content-Type", "application/x-ndjson; charset=utf-8")
	} else {
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	}
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	write := func(s string) error {
		if _, err := io.WriteString(w, s); err != nil {
			return err
		}
		if flusher != nil {
			flusher.Flush()
		}
		return nil
	}

	switch clientFormat {
	case FormatClaude:
		ms, _ := json.Marshal(map[string]any{
			"type": "message_start",
			"message": map[string]any{
				"id": id, "type": "message", "role": "assistant", "model": model,
				"content": []any{}, "usage": map[string]any{"input_tokens": u.PromptTokens, "output_tokens": 0},
			},
		})
		_ = write("event: message_start\ndata: " + string(ms) + "\n\n")
		_ = write("event: content_block_start\ndata: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"text\",\"text\":\"\"}}\n\n")
		cd, _ := json.Marshal(map[string]any{"type": "content_block_delta", "index": 0, "delta": map[string]any{"type": "text_delta", "text": text}})
		_ = write("event: content_block_delta\ndata: " + string(cd) + "\n\n")
		_ = write("event: content_block_stop\ndata: {\"type\":\"content_block_stop\",\"index\":0}\n\n")
		md, _ := json.Marshal(map[string]any{"type": "message_delta", "delta": map[string]any{"stop_reason": "end_turn"}, "usage": map[string]any{"output_tokens": u.CompletionTokens}})
		_ = write("event: message_delta\ndata: " + string(md) + "\n\n")
		return write("event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n")

	case FormatOpenAIResponses:
		c1, _ := json.Marshal(map[string]any{"type": "response.created", "response": map[string]any{"id": id, "object": "response", "status": "in_progress", "model": model}})
		_ = write("event: response.created\ndata: " + string(c1) + "\n\n")
		c2, _ := json.Marshal(map[string]any{"type": "response.output_text.delta", "delta": text})
		_ = write("event: response.output_text.delta\ndata: " + string(c2) + "\n\n")
		c3, _ := json.Marshal(map[string]any{"type": "response.completed", "response": map[string]any{"id": id, "object": "response", "status": "completed", "model": model, "output_text": text}})
		return write("event: response.completed\ndata: " + string(c3) + "\n\n")

	case FormatGemini:
		chunk, _ := json.Marshal(openaiRespToGemini(openaiResp))
		return write("data: " + string(chunk) + "\n\n")

	case FormatOllama:
		ev, _ := json.Marshal(openaiRespToOllama(openaiResp))
		return write(string(ev) + "\n")

	default:
		chunk1, _ := json.Marshal(map[string]any{
			"id":      id,
			"object":  "chat.completion.chunk",
			"created": time.Now().Unix(),
			"model":   model,
			"choices": []any{
				map[string]any{
					"index":         0,
					"delta":         map[string]any{"role": "assistant", "content": text},
					"finish_reason": "stop",
				},
			},
			"usage": usageToOpenAI(u),
		})
		if err := write("data: " + string(chunk1) + "\n\n"); err != nil {
			return err
		}
		return write("data: [DONE]\n\n")
	}
}

func parseUpstreamStreamChunk(format, dataStr string) (streamDelta, bool) {
	var obj map[string]any
	if err := json.Unmarshal([]byte(dataStr), &obj); err != nil {
		return streamDelta{}, false
	}

	var d streamDelta
	switch format {
	case FormatClaude:
		switch asString(obj["type"]) {
		case "message_start":
			if m, ok := obj["message"].(map[string]any); ok {
				u := ExtractUsage(FormatClaude, m)
				d.Usage = &u
			}
		case "content_block_delta":
			if delta, ok := obj["delta"].(map[string]any); ok {
				switch asString(delta["type"]) {
				case "text_delta":
					d.Text = asString(delta["text"])
				case "thinking_delta":
					d.Thinking = asString(delta["thinking"])
				}
			}
		case "message_delta":
			if delta, ok := obj["delta"].(map[string]any); ok {
				if sr := asString(delta["stop_reason"]); sr != "" {
					d.FinishReason = mapClaudeStopReason(sr)
				}
			}
			u := ExtractUsage(FormatClaude, obj)
			if u.CompletionTokens > 0 || u.PromptTokens > 0 {
				d.Usage = &u
			}
		case "message_stop":
			d.Done = true
		}
		return d, true

	case FormatGemini:
		if cands, ok := obj["candidates"].([]any); ok && len(cands) > 0 {
			if c0, ok := cands[0].(map[string]any); ok {
				if fr := asString(c0["finishReason"]); fr != "" {
					d.FinishReason = mapGeminiFinishReason(fr)
				}
				if c, ok := c0["content"].(map[string]any); ok {
					if parts, ok := c["parts"].([]any); ok {
						for _, rp := range parts {
							if p, ok := rp.(map[string]any); ok {
								if asBool(p["thought"]) {
									d.Thinking += asString(p["text"])
								} else {
									d.Text += asString(p["text"])
								}
							}
						}
					}
				}
			}
		}
		if _, hasUM := obj["usageMetadata"]; hasUM {
			u := ExtractUsage(FormatGemini, obj)
			d.Usage = &u
		}
		return d, true

	case FormatOpenAIResponses:
		switch asString(obj["type"]) {
		case "response.output_text.delta":
			d.Text = asString(obj["delta"])
		case "response.reasoning_summary_text.delta":
			d.Thinking = asString(obj["delta"])
		case "response.completed":
			if r, ok := obj["response"].(map[string]any); ok {
				u := ExtractUsage(FormatOpenAIResponses, r)
				d.Usage = &u
			}
			d.FinishReason = "stop"
			d.Done = true
		}
		return d, true

	case FormatOllama:
		if msg, ok := obj["message"].(map[string]any); ok {
			d.Text = asString(msg["content"])
		}
		if asBool(obj["done"]) {
			u := ExtractUsage(FormatOllama, obj)
			d.Usage = &u
			d.FinishReason = "stop"
			d.Done = true
		}
		return d, true

	default: // FormatOpenAI
		if errObj, hasErr := obj["error"]; hasErr && errObj != nil {
			d.Error = errObj
		}
		if choices, ok := obj["choices"].([]any); ok && len(choices) > 0 {
			if c0, ok := choices[0].(map[string]any); ok {
				if fr := asString(c0["finish_reason"]); fr != "" {
					d.FinishReason = fr
				}
				if delta, ok := c0["delta"].(map[string]any); ok {
					d.Text = asString(delta["content"])
					d.Thinking = asString(delta["reasoning_content"])
					if tcs, ok := delta["tool_calls"].([]any); ok {
						for _, rtc := range tcs {
							if tc, ok := rtc.(map[string]any); ok {
								d.ToolCalls = append(d.ToolCalls, tc)
							}
						}
					}
				}
			}
		}
		if _, hasU := obj["usage"]; hasU {
			u := ExtractUsage(FormatOpenAI, obj)
			if u.PromptTokens > 0 || u.CompletionTokens > 0 || u.CachedTokens > 0 {
				d.Usage = &u
			}
		}
		return d, true
	}
}

func buildEmptyStreamErrorFrame(clientFormat string) string {
	msg := "Upstream returned an empty stream with no content."
	switch clientFormat {
	case FormatClaude:
		b, _ := json.Marshal(map[string]any{"type": "error", "error": map[string]any{"type": "api_error", "message": msg}})
		return "event: error\ndata: " + string(b) + "\n\n"
	case FormatOpenAIResponses:
		b, _ := json.Marshal(map[string]any{"type": "response.failed", "response": map[string]any{"status": "failed", "error": map[string]any{"code": "empty_stream", "message": msg}}})
		return "event: response.failed\ndata: " + string(b) + "\n\n"
	default:
		b, _ := json.Marshal(map[string]any{"error": map[string]any{"type": "upstream_empty_response", "code": "empty_stream", "message": msg}})
		return "data: " + string(b) + "\n\ndata: [DONE]\n\n"
	}
}
