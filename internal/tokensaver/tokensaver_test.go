package tokensaver

import (
	"strings"
	"testing"
	"time"

	"nexroute/internal/storage"
	"nexroute/internal/translator"
)

func TestRTKAndContextPruning(t *testing.T) {
	big := strings.Repeat("line output data 1234567890\n", 200)
	payload := map[string]any{
		"messages": []any{
			map[string]any{"role": "system", "content": "sys"},
			map[string]any{"role": "tool", "tool_call_id": "c1", "content": big},
			map[string]any{"role": "tool", "tool_call_id": "c2", "is_error": true, "content": big},
		},
	}

	saved, hits := CompressToolResults(payload, 500)
	if hits != 1 || saved <= 0 {
		t.Fatalf("expected 1 RTK hit with >0 saved tokens, got hits=%d saved=%d", hits, saved)
	}
	msgs := payload["messages"].([]any)
	c1 := msgs[1].(map[string]any)["content"].(string)
	c2 := msgs[2].(map[string]any)["content"].(string)
	if !strings.Contains(c1, "rtk compressed") {
		t.Fatalf("expected compressed marker in non-error tool output")
	}
	if len(c2) != len(big) {
		t.Fatalf("is_error tool output must never be compressed")
	}

	// Context pruning retains system prompt + last 2 non-system messages.
	prunePayload := map[string]any{
		"messages": []any{
			map[string]any{"role": "system", "content": "keep me"},
			map[string]any{"role": "user", "content": "m1"},
			map[string]any{"role": "assistant", "content": "m2"},
			map[string]any{"role": "user", "content": "m3"},
			map[string]any{"role": "assistant", "content": "m4"},
		},
	}
	pSaved, dropped := PruneContext(prunePayload, 2)
	if dropped != 2 || pSaved <= 0 {
		t.Fatalf("expected 2 messages dropped, got dropped=%d saved=%d", dropped, pSaved)
	}
	kept := prunePayload["messages"].([]any)
	if len(kept) != 3 || kept[0].(map[string]any)["role"] != "system" || kept[1].(map[string]any)["content"] != "m3" {
		t.Fatalf("unexpected pruned messages: %+v", kept)
	}
}

func TestSemanticCacheExactFuzzyAndIsolation(t *testing.T) {
	c := NewSemanticCache(time.Minute, 100)
	req1 := map[string]any{
		"messages": []any{
			map[string]any{"role": "system", "content": "You are a Go expert."},
			map[string]any{"role": "user", "content": "Explain Go channels and goroutines concurrency model"},
		},
	}
	resp1 := map[string]any{
		"id":      "chatcmpl-1",
		"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": "Goroutines communicate via channels."}}},
		"usage":   map[string]any{"prompt_tokens": 50, "completion_tokens": 20},
	}
	c.Store("openai/gpt-4o", req1, resp1)

	// Tier 1 exact hit.
	hit, tier, ok := c.Lookup("openai/gpt-4o", req1)
	if !ok || tier != "exact" || hit["id"] != "chatcmpl-1" {
		t.Fatalf("expected exact cache hit, got ok=%v tier=%s", ok, tier)
	}

	// Tier 2 fuzzy hit (polite stopword + punctuation variation).
	reqFuzzy := map[string]any{
		"messages": []any{
			map[string]any{"role": "system", "content": "You are a Go expert."},
			map[string]any{"role": "user", "content": "Please explain Go channels and goroutines concurrency model!"},
		},
	}
	_, tier2, ok2 := c.Lookup("openai/gpt-4o", reqFuzzy)
	if !ok2 || tier2 != "semantic" {
		t.Fatalf("expected semantic cache hit, got ok=%v tier=%s", ok2, tier2)
	}

	// Different system prompt must NOT falsely hit.
	reqDiffSys := map[string]any{
		"messages": []any{
			map[string]any{"role": "system", "content": "You are a Rust expert."},
			map[string]any{"role": "user", "content": "Explain Go channels and goroutines concurrency model"},
		},
	}
	if _, _, ok3 := c.Lookup("openai/gpt-4o", reqDiffSys); ok3 {
		t.Fatalf("different system prompt should not hit cache")
	}

	// Requests with tools must bypass cache.
	reqTools := map[string]any{
		"messages": req1["messages"],
		"tools":    []any{map[string]any{"type": "function"}},
	}
	if _, _, ok4 := c.Lookup("openai/gpt-4o", reqTools); ok4 {
		t.Fatalf("tool requests must not hit semantic cache")
	}
}

func TestGuardrailsAndPromptInjectors(t *testing.T) {
	policies := []storage.GuardrailPolicy{
		{ID: "p1", Name: "Block OpenAI Keys", Action: "block", Detector: "openai_key", Enabled: true},
		{ID: "p2", Name: "Mask Email", Action: "mask", Detector: "email", Enabled: true},
		{ID: "p3", Name: "Custom Token", Action: "mask", Detector: "custom", Pattern: `SECRET-\d{4}`, Label: "SECRET_CODE", Enabled: true},
	}

	// Mask email + custom regex.
	maskPayload := map[string]any{
		"messages": []any{
			map[string]any{"role": "user", "content": "Email bob@acme.io with SECRET-9876"},
		},
	}
	res := EvaluateInbound(policies, maskPayload)
	if res.Blocked || res.MaskedCount != 2 || !res.NeedsOutboundMask {
		t.Fatalf("unexpected mask result: %+v", res)
	}
	content := maskPayload["messages"].([]any)[0].(map[string]any)["content"].(string)
	if !strings.Contains(content, "[REDACTED EMAIL]") || !strings.Contains(content, "[REDACTED SECRET_CODE]") {
		t.Fatalf("expected masked content, got %q", content)
	}

	// Block leaked OpenAI key with HTTP 451.
	blockPayload := map[string]any{
		"messages": []any{
			map[string]any{"role": "user", "content": "Here is sk-proj-abcdefghijklmnopqrstuvwxyz123456"},
		},
	}
	resBlock := EvaluateInbound(policies, blockPayload)
	if !resBlock.Blocked || resBlock.HTTPStatus != 451 {
		t.Fatalf("expected HTTP 451 block on OpenAI key, got %+v", resBlock)
	}

	// Prompt injection rules + Caveman injector.
	rules := []storage.PromptInjectionRule{
		{ID: "r1", Name: "Strict JSON", Role: "system", Content: "Always output JSON.", Provider: "openai", Enabled: true},
		{ID: "r2", Name: "Other", Role: "system", Content: "Ignore", Provider: "anthropic", Enabled: true},
	}
	pBody := map[string]any{"messages": []any{map[string]any{"role": "user", "content": "hi"}}}
	applied := ApplyPromptRules(rules, PromptMatchCtx{Provider: "openai", Model: "gpt-4o"}, pBody, translator.FormatOpenAI)
	if len(applied) != 1 || applied[0] != "Strict JSON" {
		t.Fatalf("unexpected applied prompt rules: %v", applied)
	}
	InjectCaveman(pBody, translator.FormatOpenAI, "full")
	if len(pBody["messages"].([]any)) != 3 {
		t.Fatalf("expected 2 prepended system messages + 1 user message, got %d", len(pBody["messages"].([]any)))
	}
}
