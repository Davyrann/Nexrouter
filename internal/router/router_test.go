package router

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"nexroute/internal/auth"
	"nexroute/internal/config"
	"nexroute/internal/storage"
	"nexroute/internal/telemetry"
	"nexroute/internal/translator"
)

func setupRouterEnv(t *testing.T) (*Engine, *storage.DB, *config.Config) {
	t.Helper()
	tmp := t.TempDir()
	t.Setenv("DATA_DIR", filepath.Join(tmp, "data"))
	cfg, err := config.LoadFromDir(tmp)
	if err != nil {
		t.Fatalf("LoadFromDir: %v", err)
	}
	db, err := storage.Open(cfg.DBPath)
	if err != nil {
		t.Fatalf("Open db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	keyMgr := auth.NewKeyManager(cfg, db)
	hub := telemetry.NewUsageHub(db)
	logBuf := telemetry.NewLogBuffer(100)
	eng := NewEngine(cfg, db, keyMgr, hub, logBuf)
	return eng, db, cfg
}

func TestEndToEndOpenAIToClaudeJSONAndSSEAndCache(t *testing.T) {
	eng, db, _ := setupRouterEnv(t)

	var upstreamCalls atomic.Int32
	mockAnthropic := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamCalls.Add(1)
		if r.URL.Path != "/messages" {
			http.Error(w, "bad path "+r.URL.Path, 404)
			return
		}
		if r.Header.Get("x-api-key") != "sk-ant-test-key" || r.Header.Get("anthropic-version") == "" {
			http.Error(w, "missing claude auth headers", 401)
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if stream, _ := body["stream"].(bool); stream {
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_s1\",\"usage\":{\"input_tokens\":10,\"output_tokens\":0}}}\n\n")
			fmt.Fprint(w, "event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"Hello streamed!\"}}\n\n")
			fmt.Fprint(w, "event: message_delta\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"},\"usage\":{\"output_tokens\":4}}\n\n")
			fmt.Fprint(w, "event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id":          "msg_1",
			"type":        "message",
			"model":       "claude-sonnet-4-6",
			"stop_reason": "end_turn",
			"content":     []any{map[string]any{"type": "text", "text": "Hello from Claude!"}},
			"usage":       map[string]any{"input_tokens": 12, "output_tokens": 6},
		})
	}))
	defer mockAnthropic.Close()

	_, err := db.CreateProviderConnection(storage.ProviderConnection{
		Provider: "anthropic",
		AuthType: "apikey",
		Name:     "Mock Claude",
		APIKey:   "sk-ant-test-key",
		BaseURL:  mockAnthropic.URL,
		Priority: 1,
		IsActive: true,
	})
	if err != nil {
		t.Fatalf("CreateProviderConnection: %v", err)
	}

	// Enable semantic cache.
	_, _ = db.PatchSettings(map[string]any{"semanticCacheEnabled": true}, "admin", "test")

	// 1. Non-streaming OpenAI request -> Claude upstream (also tests [1m] marker stripping).
	rec := httptest.NewRecorder()
	err = eng.HandleChat(context.Background(), ChatRequest{
		Endpoint: "/v1/chat/completions",
		Body: map[string]any{
			"model":    "anthropic/claude-sonnet-4-6[1m]",
			"stream":   false,
			"messages": []any{map[string]any{"role": "user", "content": "Say hello"}},
		},
	}, rec)
	if err != nil || rec.Code != 200 {
		t.Fatalf("HandleChat failed: code=%d body=%s err=%v", rec.Code, rec.Body.String(), err)
	}
	var oaiOut map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &oaiOut)
	if got := translator.ExtractTextFromResponse(translator.FormatOpenAI, oaiOut); got != "Hello from Claude!" {
		t.Fatalf("expected translated OpenAI text, got %q", got)
	}

	// 2. Identical streaming request hits Semantic Cache at 0 upstream calls!
	recCache := httptest.NewRecorder()
	_ = eng.HandleChat(context.Background(), ChatRequest{
		Endpoint: "/v1/chat/completions",
		Body: map[string]any{
			"model":    "anthropic/claude-sonnet-4-6",
			"stream":   true,
			"messages": []any{map[string]any{"role": "user", "content": "Say hello"}},
		},
	}, recCache)
	if recCache.Header().Get("X-Nexroute-Cache") != "HIT" || upstreamCalls.Load() != 1 {
		t.Fatalf("expected semantic cache HIT with 1 total upstream call, got hdr=%q calls=%d", recCache.Header().Get("X-Nexroute-Cache"), upstreamCalls.Load())
	}
	if !strings.Contains(recCache.Body.String(), "Hello from Claude!") {
		t.Fatalf("expected SSE replay of cached answer, got: %s", recCache.Body.String())
	}

	// 3. Fresh streaming request translates Claude SSE -> OpenAI SSE.
	recStream := httptest.NewRecorder()
	_ = eng.HandleChat(context.Background(), ChatRequest{
		Endpoint: "/v1/chat/completions",
		Body: map[string]any{
			"model":    "anthropic/claude-sonnet-4-6",
			"stream":   true,
			"messages": []any{map[string]any{"role": "user", "content": "Stream something different"}},
		},
	}, recStream)
	if recStream.Code != 200 || !strings.Contains(recStream.Body.String(), "Hello streamed!") || !strings.Contains(recStream.Body.String(), "data: [DONE]") {
		t.Fatalf("unexpected streaming response: code=%d body=%s", recStream.Code, recStream.Body.String())
	}

	// Verify usage & requestDetails persisted.
	stats, _ := db.GetUsageStats("24h", "")
	if stats.Totals.Requests != 2 || stats.Totals.TotalTokens != 32 {
		t.Fatalf("expected 2 persisted usage rows totaling 32 tokens, got %+v", stats.Totals)
	}
	details, total, _ := db.ListRequestDetails(storage.RequestDetailFilter{Limit: 10})
	if total != 2 || len(details) != 2 {
		t.Fatalf("expected 2 requestDetails, got total=%d", total)
	}
}

func TestCombosFallbackRoundRobinAndFusion(t *testing.T) {
	eng, db, _ := setupRouterEnv(t)

	var m1Calls, m2Calls, judgeCalls atomic.Int32
	mockUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		model, _ := body["model"].(string)
		switch model {
		case "fail-model":
			http.Error(w, `{"error":{"message":"upstream exploded"}}`, 500)
			return
		case "panel-a":
			m1Calls.Add(1)
			_ = json.NewEncoder(w).Encode(openAIMockResp("panel-a", "Answer from Panel A"))
		case "panel-b":
			m2Calls.Add(1)
			_ = json.NewEncoder(w).Encode(openAIMockResp("panel-b", "Answer from Panel B"))
		case "judge-model":
			judgeCalls.Add(1)
			// Verify anonymized panel sources reached judge.
			rawBytes, _ := json.Marshal(body)
			if !strings.Contains(string(rawBytes), "[Source 1]") || !strings.Contains(string(rawBytes), "[Source 2]") {
				http.Error(w, "missing panel sources", 400)
				return
			}
			_ = json.NewEncoder(w).Encode(openAIMockResp("judge-model", "Synthesized Judge Answer"))
		default:
			_ = json.NewEncoder(w).Encode(openAIMockResp(model, "ok-"+model))
		}
	}))
	defer mockUpstream.Close()

	_, _ = db.CreateProviderConnection(storage.ProviderConnection{
		Provider: "openai",
		AuthType: "apikey",
		Name:     "Mock OpenAI",
		APIKey:   "sk-test",
		BaseURL:  mockUpstream.URL,
		Priority: 1,
		IsActive: true,
	})

	// 1. Fallback combo: fail-model (500) -> panel-a (200).
	_, _ = db.CreateCombo(storage.Combo{
		Name:     "ha-fallback",
		Strategy: "fallback",
		Models:   []string{"openai/fail-model", "openai/panel-a"},
	})
	recFB := httptest.NewRecorder()
	_ = eng.HandleChat(context.Background(), ChatRequest{
		Endpoint: "/v1/chat/completions",
		Body:     map[string]any{"model": "ha-fallback", "stream": false, "messages": []any{map[string]any{"role": "user", "content": "hi"}}},
	}, recFB)
	if recFB.Code != 200 || !strings.Contains(recFB.Body.String(), "Answer from Panel A") {
		t.Fatalf("fallback combo failed: code=%d body=%s", recFB.Code, recFB.Body.String())
	}

	// 2. Round-robin combo rotates between panel-a and panel-b.
	_, _ = db.CreateCombo(storage.Combo{
		Name:        "rr-combo",
		Strategy:    "round-robin",
		StickyLimit: 1,
		Models:      []string{"openai/panel-a", "openai/panel-b"},
	})
	r1 := httptest.NewRecorder()
	_ = eng.HandleChat(context.Background(), ChatRequest{Endpoint: "/v1/chat/completions", Body: map[string]any{"model": "rr-combo", "messages": []any{map[string]any{"role": "user", "content": "1"}}}}, r1)
	r2 := httptest.NewRecorder()
	_ = eng.HandleChat(context.Background(), ChatRequest{Endpoint: "/v1/chat/completions", Body: map[string]any{"model": "rr-combo", "messages": []any{map[string]any{"role": "user", "content": "2"}}}}, r2)
	if !strings.Contains(r1.Body.String(), "Panel A") || !strings.Contains(r2.Body.String(), "Panel B") {
		t.Fatalf("round-robin did not alternate: r1=%s r2=%s", r1.Body.String(), r2.Body.String())
	}

	// 3. Fusion combo fans out to panel-a + panel-b in parallel and synthesizes via judge-model.
	_, _ = db.CreateCombo(storage.Combo{
		Name:       "fusion-combo",
		Strategy:   "fusion",
		Models:     []string{"openai/panel-a", "openai/panel-b"},
		JudgeModel: "openai/judge-model",
	})
	rFusion := httptest.NewRecorder()
	_ = eng.HandleChat(context.Background(), ChatRequest{
		Endpoint: "/v1/chat/completions",
		Body:     map[string]any{"model": "fusion-combo", "stream": false, "messages": []any{map[string]any{"role": "user", "content": "Design a router"}}},
	}, rFusion)
	if rFusion.Code != 200 || !strings.Contains(rFusion.Body.String(), "Synthesized Judge Answer") || judgeCalls.Load() != 1 {
		t.Fatalf("fusion combo failed: code=%d judgeCalls=%d body=%s", rFusion.Code, judgeCalls.Load(), rFusion.Body.String())
	}
}

func TestMultiAccountFailoverAutoPruneAffinityAndGuardrails(t *testing.T) {
	eng, db, _ := setupRouterEnv(t)

	var seenKeys []string
	mockServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authHdr := r.Header.Get("Authorization")
		if r.URL.Path == "/models" {
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{map[string]any{"id": "gpt-4o"}}})
			return
		}
		if r.URL.Path == "/embeddings" {
			_ = json.NewEncoder(w).Encode(map[string]any{"object": "list", "data": []any{map[string]any{"embedding": []float64{0.1, 0.2}}}, "usage": map[string]any{"prompt_tokens": 5}})
			return
		}
		seenKeys = append(seenKeys, authHdr)
		if authHdr == "Bearer sk-dead-key" {
			http.Error(w, `{"error":{"message":"invalid_api_key"}}`, 401)
			return
		}
		_ = json.NewEncoder(w).Encode(openAIMockResp("gpt-4o", "Served by "+authHdr))
	}))
	defer mockServer.Close()

	deadConn, _ := db.CreateProviderConnection(storage.ProviderConnection{
		Provider: "openai", AuthType: "apikey", Name: "Dead Acc", APIKey: "sk-dead-key", BaseURL: mockServer.URL, Priority: 1, IsActive: true,
	})
	goodConn, _ := db.CreateProviderConnection(storage.ProviderConnection{
		Provider: "openai", AuthType: "apikey", Name: "Good Acc", APIKey: "sk-good-key", BaseURL: mockServer.URL, Priority: 2, IsActive: true,
	})

	// Enable auto-prune dead connections & guardrails.
	_, _ = db.PatchSettings(map[string]any{
		"autoPruneDeadConnections": true,
		"guardrailsEnabled":        true,
	}, "admin", "test")
	_, _ = db.UpsertGuardrail(storage.GuardrailPolicy{
		Name: "Block AWS Key", Action: "block", Detector: "aws_key", Enabled: true,
	})

	// 1. Guardrail blocks AWS key with HTTP 451 before hitting upstream.
	recBlock := httptest.NewRecorder()
	_ = eng.HandleChat(context.Background(), ChatRequest{
		Endpoint: "/v1/chat/completions",
		Body:     map[string]any{"model": "openai/gpt-4o", "messages": []any{map[string]any{"role": "user", "content": "Key AKIAIOSFODNN7EXAMPLE"}}},
	}, recBlock)
	if recBlock.Code != 451 {
		t.Fatalf("expected HTTP 451 guardrail block, got %d", recBlock.Code)
	}

	// 2. Dead key 401 -> auto-pruned + immediate failover to Good Acc + pins conversation affinity.
	hdrs := http.Header{"X-Session-Id": []string{"sess-42"}}
	recFailover := httptest.NewRecorder()
	_ = eng.HandleChat(context.Background(), ChatRequest{
		Endpoint: "/v1/chat/completions",
		Headers:  hdrs,
		Body:     map[string]any{"model": "openai/gpt-4o", "messages": []any{map[string]any{"role": "user", "content": "Turn 1"}}},
	}, recFailover)
	if recFailover.Code != 200 || !strings.Contains(recFailover.Body.String(), "sk-good-key") {
		t.Fatalf("expected failover to good key, got code=%d body=%s", recFailover.Code, recFailover.Body.String())
	}
	if _, err := db.GetProviderConnection(deadConn.ID); err != storage.ErrNotFound {
		t.Fatalf("expected deadConn to be auto-pruned from DB, err=%v", err)
	}
	if pinned := eng.Affinity().Get("openai", "hdr:sess-42"); pinned != goodConn.ID {
		t.Fatalf("expected conversation affinity pinned to %s, got %q", goodConn.ID, pinned)
	}

	// 3. TestProviderConnection + HandleEmbeddings + CountTokens.
	testRes := eng.TestProviderConnection(context.Background(), goodConn)
	if !testRes.OK || testRes.ModelsFound != 1 {
		t.Fatalf("expected TestProviderConnection OK with 1 model, got %+v", testRes)
	}

	recEmb := httptest.NewRecorder()
	_ = eng.HandleEmbeddings(context.Background(), ChatRequest{
		Endpoint: "/v1/embeddings",
		Body:     map[string]any{"model": "openai/text-embedding-3-small", "input": "hello"},
	}, recEmb)
	if recEmb.Code != 200 || !strings.Contains(recEmb.Body.String(), `"embedding"`) {
		t.Fatalf("HandleEmbeddings failed: code=%d body=%s", recEmb.Code, recEmb.Body.String())
	}
	if cnt := eng.CountTokens(map[string]any{"messages": []any{map[string]any{"role": "user", "content": "hello world"}}}); cnt <= 0 {
		t.Fatalf("expected positive CountTokens, got %d", cnt)
	}
}

func TestCircuitBreakerCooldownAndAffinityStickiness(t *testing.T) {
	eng, db, _ := setupRouterEnv(t)

	// 1. ClassifyError checks.
	d402 := ClassifyError(402, "out of credits", 0, "")
	if !d402.AccountWide || !d402.PermanentDead || d402.Cooldown != billingCooldown {
		t.Fatalf("unexpected 402 decision: %+v", d402)
	}
	d429 := ClassifyError(429, "rate limit", 2, "")
	if !d429.ShouldFallback || d429.AccountWide || d429.NewBackoffLevel != 3 || d429.Cooldown != 8*1e9 {
		t.Fatalf("unexpected 429 exponential backoff decision: %+v", d429)
	}
	d400 := ClassifyError(400, "invalid parameter", 0, "")
	if d400.ShouldLock || d400.ShouldFallback {
		t.Fatalf("400 client error must not lock account: %+v", d400)
	}

	// 2. CircuitBreaker state transitions: healthy -> cooldown -> exhausted (5 failures) -> healthy on success.
	cb := NewCircuitBreaker()
	for i := 1; i <= 4; i++ {
		if st := cb.Trip("conn-x", "500"); st != CircuitCooldown {
			t.Fatalf("expected cooldown on trip %d, got %s", i, st)
		}
	}
	if st := cb.Trip("conn-x", "500"); st != CircuitExhausted {
		t.Fatalf("expected exhausted on 5th trip, got %s", st)
	}
	if !cb.IsOpen("conn-x") {
		t.Fatalf("exhausted circuit must be open")
	}
	cb.RecordSuccess("conn-x")
	if cb.IsOpen("conn-x") || cb.State("conn-x") != CircuitHealthy {
		t.Fatalf("RecordSuccess must heal circuit")
	}

	// 3. Conversation affinity keeps multi-turn session glued to warm account even under round-robin sticky=1.
	mockServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(openAIMockResp("gpt-4o", "key="+r.Header.Get("Authorization")))
	}))
	defer mockServer.Close()

	_, _ = db.CreateProviderConnection(storage.ProviderConnection{
		Provider: "openai", AuthType: "apikey", Name: "Acc1", APIKey: "sk-acc-1", BaseURL: mockServer.URL, Priority: 1, IsActive: true,
	})
	_, _ = db.CreateProviderConnection(storage.ProviderConnection{
		Provider: "openai", AuthType: "apikey", Name: "Acc2", APIKey: "sk-acc-2", BaseURL: mockServer.URL, Priority: 2, IsActive: true,
	})
	_, _ = db.PatchSettings(map[string]any{
		"accountStrategy":       "round-robin",
		"stickyRoundRobinLimit": 1,
		"cacheAffinityEnabled":  true,
	}, "admin", "test")

	hdrs := http.Header{"X-Session-Id": []string{"warm-thread-1"}}
	r1 := httptest.NewRecorder()
	_ = eng.HandleChat(context.Background(), ChatRequest{Endpoint: "/v1/chat/completions", Headers: hdrs, Body: map[string]any{"model": "openai/gpt-4o", "messages": []any{map[string]any{"role": "user", "content": "t1"}}}}, r1)
	r2 := httptest.NewRecorder()
	_ = eng.HandleChat(context.Background(), ChatRequest{Endpoint: "/v1/chat/completions", Headers: hdrs, Body: map[string]any{"model": "openai/gpt-4o", "messages": []any{map[string]any{"role": "user", "content": "t2"}}}}, r2)

	if r1.Body.String() != r2.Body.String() {
		t.Fatalf("expected same warm account for both turns under affinity:\nturn1=%s\nturn2=%s", r1.Body.String(), r2.Body.String())
	}
}

func openAIMockResp(model, content string) map[string]any {
	return map[string]any{
		"id":      "chatcmpl-mock",
		"object":  "chat.completion",
		"created": 1700000000,
		"model":   model,
		"choices": []any{
			map[string]any{
				"index":         0,
				"message":       map[string]any{"role": "assistant", "content": content},
				"finish_reason": "stop",
			},
		},
		"usage": map[string]any{"prompt_tokens": 10, "completion_tokens": 5, "total_tokens": 15},
	}
}
