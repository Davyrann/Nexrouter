package translator

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDetectFormatAndToolRepair(t *testing.T) {
	if got := DetectFormat("/v1/messages", nil); got != FormatClaude {
		t.Fatalf("expected claude, got %s", got)
	}
	if got := DetectFormat("/v1/responses", nil); got != FormatOpenAIResponses {
		t.Fatalf("expected openai-responses, got %s", got)
	}
	if got := DetectFormat("/v1beta/models/gemini-2.5-flash:generateContent", nil); got != FormatGemini {
		t.Fatalf("expected gemini, got %s", got)
	}
	if got := DetectFormat("/v1/api/chat", nil); got != FormatOllama {
		t.Fatalf("expected ollama, got %s", got)
	}

	payload := map[string]any{
		"messages": []any{
			map[string]any{"role": "user", "content": "run tool"},
			map[string]any{
				"role": "assistant",
				"tool_calls": []any{
					map[string]any{"type": "function", "function": map[string]any{"name": "ls", "arguments": ""}},
				},
			},
			map[string]any{"role": "user", "content": "continue"},
		},
	}
	notes := NormalizeAndRepairTools(payload)
	if len(notes) < 2 {
		t.Fatalf("expected missing id + missing tool_result repair notes, got %v", notes)
	}
	msgs := payload["messages"].([]any)
	if len(msgs) != 4 {
		t.Fatalf("expected synthesized tool_result message (len 4), got %d", len(msgs))
	}
	if msgs[2].(map[string]any)["role"] != "tool" {
		t.Fatalf("expected index 2 to be synthesized tool message, got %+v", msgs[2])
	}
}

func TestRequestAndResponseTranslationAllFormats(t *testing.T) {
	// OpenAI -> Claude request with system prompt, thinking, and tools.
	oaiReq := map[string]any{
		"model":            "claude-sonnet-4-6",
		"reasoning_effort": "high",
		"messages": []any{
			map[string]any{"role": "system", "content": "You are terse."},
			map[string]any{"role": "user", "content": "Check weather in Tokyo"},
		},
		"tools": []any{
			map[string]any{
				"type": "function",
				"function": map[string]any{
					"name":        "get_weather",
					"description": "Weather lookup",
					"parameters":  map[string]any{"type": "object", "properties": map[string]any{"city": map[string]any{"type": "string"}}},
				},
			},
		},
	}

	claudeReq, _, err := TranslateRequest(FormatOpenAI, FormatClaude, oaiReq)
	if err != nil {
		t.Fatalf("openai->claude req failed: %v", err)
	}
	if claudeReq["system"] != "You are terse." {
		t.Fatalf("expected system extracted, got %v", claudeReq["system"])
	}
	if th, ok := claudeReq["thinking"].(map[string]any); !ok || asInt64(th["budget_tokens"]) != 16000 {
		t.Fatalf("expected thinking budget 16000, got %+v", claudeReq["thinking"])
	}
	if tools, ok := claudeReq["tools"].([]any); !ok || len(tools) != 1 {
		t.Fatalf("expected 1 claude tool, got %+v", claudeReq["tools"])
	}

	// Claude -> Gemini (via OpenAI pivot).
	gemReq, _, err := TranslateRequest(FormatClaude, FormatGemini, claudeReq)
	if err != nil {
		t.Fatalf("claude->gemini req failed: %v", err)
	}
	if _, ok := gemReq["systemInstruction"]; !ok {
		t.Fatalf("expected gemini systemInstruction")
	}
	if contents, ok := gemReq["contents"].([]any); !ok || len(contents) != 1 {
		t.Fatalf("expected 1 gemini content turn, got %+v", gemReq["contents"])
	}

	// OpenAI -> Responses -> OpenAI round trip.
	respReq, _, err := TranslateRequest(FormatOpenAI, FormatOpenAIResponses, oaiReq)
	if err != nil {
		t.Fatalf("openai->responses failed: %v", err)
	}
	if respReq["instructions"] != "You are terse." {
		t.Fatalf("expected responses instructions, got %v", respReq["instructions"])
	}
	backOAI, _, err := TranslateRequest(FormatOpenAIResponses, FormatOpenAI, respReq)
	if err != nil || len(backOAI["messages"].([]any)) != 2 {
		t.Fatalf("responses->openai roundtrip failed: %+v err=%v", backOAI, err)
	}

	// Response translations: Claude -> OpenAI -> Gemini -> Responses -> Ollama.
	claudeResp := map[string]any{
		"id":          "msg_123",
		"model":       "claude-sonnet-4-6",
		"stop_reason": "end_turn",
		"content": []any{
			map[string]any{"type": "thinking", "thinking": "Step 1"},
			map[string]any{"type": "text", "text": "Sunny 24C in Tokyo."},
		},
		"usage": map[string]any{"input_tokens": 20, "output_tokens": 10, "cache_read_input_tokens": 5},
	}
	oaiResp, err := TranslateResponse(FormatClaude, FormatOpenAI, claudeResp)
	if err != nil {
		t.Fatalf("claude->openai resp failed: %v", err)
	}
	if got := ExtractTextFromResponse(FormatOpenAI, oaiResp); got != "Sunny 24C in Tokyo." {
		t.Fatalf("unexpected openai text: %q", got)
	}
	u := ExtractUsage(FormatOpenAI, oaiResp)
	if u.PromptTokens != 20 || u.CompletionTokens != 10 || u.CachedTokens != 5 {
		t.Fatalf("unexpected usage: %+v", u)
	}

	gemResp, err := TranslateResponse(FormatOpenAI, FormatGemini, oaiResp)
	if err != nil || ExtractTextFromResponse(FormatGemini, gemResp) != "Sunny 24C in Tokyo." {
		t.Fatalf("openai->gemini resp failed: %+v err=%v", gemResp, err)
	}
	rResp, err := TranslateResponse(FormatOpenAI, FormatOpenAIResponses, oaiResp)
	if err != nil || ExtractTextFromResponse(FormatOpenAIResponses, rResp) != "Sunny 24C in Tokyo." {
		t.Fatalf("openai->responses resp failed: %+v err=%v", rResp, err)
	}
	olResp, err := TranslateResponse(FormatOpenAI, FormatOllama, oaiResp)
	if err != nil || ExtractTextFromResponse(FormatOllama, olResp) != "Sunny 24C in Tokyo." {
		t.Fatalf("openai->ollama resp failed: %+v err=%v", olResp, err)
	}
}

func TestSSEStreamTranslationMaskingEmptyAndCollect(t *testing.T) {
	// Claude upstream SSE -> OpenAI client SSE with outbound mask hook.
	claudeSSE := strings.Join([]string{
		`event: message_start`,
		`data: {"type":"message_start","message":{"id":"msg_1","usage":{"input_tokens":15,"output_tokens":0}}}`,
		``,
		`event: content_block_delta`,
		`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Contact alice@example.com"}}`,
		``,
		`event: message_delta`,
		`data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":8}}`,
		``,
		`event: message_stop`,
		`data: {"type":"message_stop"}`,
		``,
	}, "\n")

	rec := httptest.NewRecorder()
	res, err := TranslateSSEStream(context.Background(), FormatOpenAI, FormatClaude, "claude-sonnet-4-6", strings.NewReader(claudeSSE), rec, StreamHooks{
		MaskText: func(s string) string {
			return strings.ReplaceAll(s, "alice@example.com", "[REDACTED EMAIL]")
		},
	})
	if err != nil {
		t.Fatalf("TranslateSSEStream failed: %v", err)
	}
	if res.Content != "Contact [REDACTED EMAIL]" {
		t.Fatalf("expected masked content, got %q", res.Content)
	}
	if res.Usage.PromptTokens != 15 || res.Usage.CompletionTokens != 8 {
		t.Fatalf("unexpected stream usage: %+v", res.Usage)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "[REDACTED EMAIL]") || !strings.Contains(body, "data: [DONE]") {
		t.Fatalf("unexpected OpenAI SSE output: %s", body)
	}

	// Empty stream emits format-specific error frame for Claude.
	emptyRec := httptest.NewRecorder()
	_, _ = TranslateSSEStream(context.Background(), FormatClaude, FormatOpenAI, "gpt-4o", strings.NewReader("data: [DONE]\n\n"), emptyRec, StreamHooks{})
	if !strings.Contains(emptyRec.Body.String(), "event: error") {
		t.Fatalf("expected claude event: error on empty stream, got: %s", emptyRec.Body.String())
	}

	// CollectSSEToJSON + WriteJSONAsSSE round-trip.
	collected, u, err := CollectSSEToJSON(context.Background(), FormatClaude, "claude-sonnet-4-6", strings.NewReader(claudeSSE))
	if err != nil || ExtractTextFromResponse(FormatOpenAI, collected) != "Contact alice@example.com" || u.CompletionTokens != 8 {
		t.Fatalf("CollectSSEToJSON mismatch: resp=%+v u=%+v err=%v", collected, u, err)
	}

	sseRec := httptest.NewRecorder()
	if err := WriteJSONAsSSE(sseRec, FormatClaude, "claude-sonnet-4-6", collected); err != nil {
		t.Fatalf("WriteJSONAsSSE failed: %v", err)
	}
	if !strings.Contains(sseRec.Body.String(), "event: message_stop") {
		t.Fatalf("expected claude SSE replay, got: %s", sseRec.Body.String())
	}
}

func TestOllamaThinkAndOptionsPassthrough(t *testing.T) {
	out, _, err := TranslateRequest(FormatOpenAI, FormatOllama, map[string]any{
		"model":    "glm-5.4",
		"stream":   false,
		"think":    true,
		"messages": []any{map[string]any{"role": "user", "content": "hi"}},
		"options":  map[string]any{"num_ctx": 8192, "keep_alive": "5m"},
	})
	if err != nil {
		t.Fatalf("TranslateRequest(openai->ollama): %v", err)
	}
	if out["think"] != true {
		t.Fatalf("expected think=true passthrough, got %v", out["think"])
	}
	opts, _ := out["options"].(map[string]any)
	if asInt64(opts["num_ctx"]) != 8192 || opts["keep_alive"] != "5m" {
		t.Fatalf("expected native ollama options merged, got %+v", opts)
	}
}

func TestSSEToolCallIDContinuityAndErrorFrame(t *testing.T) {
	// Continuation chunk with id: null and function.name: null must not mint a new ID.
	sse := strings.Join([]string{
		`data: {"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call_open_1","type":"function","function":{"name":"read_file","arguments":"{\"p\":"}}]}}]}`,
		``,
		`data: {"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":null,"type":"function","function":{"name":null,"arguments":"\"a.go\"}"}}]}}]}`,
		``,
		`data: [DONE]`,
		``,
	}, "\n")
	rec := httptest.NewRecorder()
	res, err := TranslateSSEStream(context.Background(), FormatOpenAI, FormatOpenAI, "tagflow-code-flash-1", strings.NewReader(sse), rec, StreamHooks{})
	if err != nil || !res.HasToolCalls {
		t.Fatalf("unexpected tool_call stream result: res=%+v err=%v", res, err)
	}
	body := rec.Body.String()
	if strings.Contains(body, `"id":null`) || strings.Count(body, `"id":"call_`) > 1 {
		t.Fatalf("expected single opening call_id without null/synthetic rotation, got: %s", body)
	}

	// In-band SSE error frame must be preserved and returned as stream error.
	errSSE := "data: {\"error\":{\"message\":\"stream-interrupted\",\"code\":\"server_error\"}}\n\ndata: [DONE]\n\n"
	errRec := httptest.NewRecorder()
	_, sErr := TranslateSSEStream(context.Background(), FormatOpenAI, FormatOpenAI, "tagflow-code-flash-1", strings.NewReader(errSSE), errRec, StreamHooks{})
	if sErr == nil || !strings.Contains(sErr.Error(), "stream-interrupted") {
		t.Fatalf("expected stream error with stream-interrupted, got %v", sErr)
	}
	if !strings.Contains(errRec.Body.String(), "stream-interrupted") {
		t.Fatalf("expected error frame forwarded to client, got %s", errRec.Body.String())
	}
}
