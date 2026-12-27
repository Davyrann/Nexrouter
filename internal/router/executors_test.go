package router

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"hash/crc32"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"nexroute/internal/storage"
)

func buildTestAWSEventStreamFrame(eventType string, payload []byte) []byte {
	var hdrs []byte
	addStrHdr := func(k, v string) {
		hdrs = append(hdrs, byte(len(k)))
		hdrs = append(hdrs, []byte(k)...)
		hdrs = append(hdrs, 7) // STRING
		var l2 [2]byte
		binary.BigEndian.PutUint16(l2[:], uint16(len(v)))
		hdrs = append(hdrs, l2[:]...)
		hdrs = append(hdrs, []byte(v)...)
	}
	addStrHdr(":message-type", "event")
	addStrHdr(":event-type", eventType)

	totalLen := 12 + len(hdrs) + len(payload) + 4
	buf := make([]byte, totalLen)
	binary.BigEndian.PutUint32(buf[0:4], uint32(totalLen))
	binary.BigEndian.PutUint32(buf[4:8], uint32(len(hdrs)))
	binary.BigEndian.PutUint32(buf[8:12], crc32.ChecksumIEEE(buf[0:8]))
	copy(buf[12:12+len(hdrs)], hdrs)
	copy(buf[12+len(hdrs):12+len(hdrs)+len(payload)], payload)
	binary.BigEndian.PutUint32(buf[totalLen-4:totalLen], crc32.ChecksumIEEE(buf[:totalLen-4]))
	return buf
}

func TestAWSEventStreamAndQuickOutputDecode(t *testing.T) {
	inner, _ := json.Marshal(map[string]any{
		"type":      "text_delta",
		"thread_id": "t-1",
		"payload":   map[string]any{"delta": "Hello Quick!"},
	})
	outer, _ := json.Marshal(map[string]any{
		"payload": base64.StdEncoding.EncodeToString(inner),
	})
	frame := buildTestAWSEventStreamFrame("rawOutputEvent", outer)
	msgs, consumed, desync := drainAWSEventStream(frame)
	if desync || consumed != len(frame) || len(msgs) != 1 {
		t.Fatalf("drainAWSEventStream failed: msgs=%d consumed=%d/%d desync=%v", len(msgs), consumed, len(frame), desync)
	}
	evt := decodeAWSQuickOutputEvent(msgs[0])
	if evt == nil || strAny(evt["type"]) != "text_delta" {
		t.Fatalf("unexpected decoded event: %+v", evt)
	}
	p, _ := evt["payload"].(map[string]any)
	if strAny(p["delta"]) != "Hello Quick!" {
		t.Fatalf("unexpected delta: %+v", p)
	}
}

func TestAWSQuickToolParserAndMarkupFilter(t *testing.T) {
	var mf awsQuickMarkupFilter
	cleaned := mf.Push("Hi <decision>ignore</decision> world!")
	cleaned += mf.End()
	if strings.TrimSpace(cleaned) != "Hi  world!" {
		t.Fatalf("unexpected markup filter output: %q", cleaned)
	}

	var tp awsQuickToolParser
	vis1, calls1 := tp.Push("Sure, checking.\n<tool_call>\n{\"name\":\"read_file\",\"arguments\":{\"path\":\"a.go\"}}")
	vis2, calls2 := tp.Push("\n</tool_call>\nDone.")
	vis3, _ := tp.End()
	vis := vis1 + vis2 + vis3
	calls := append(calls1, calls2...)
	if len(calls) != 1 || calls[0].Name != "read_file" || !strings.Contains(calls[0].Arguments, `"a.go"`) {
		t.Fatalf("unexpected parsed tool calls: %+v", calls)
	}
	if !strings.Contains(vis, "Sure, checking.") || !strings.Contains(vis, "Done.") {
		t.Fatalf("unexpected visible text: %q", vis)
	}
}

func TestAWSQuickConnectionTestAndQuota(t *testing.T) {
	eng, db, _ := setupRouterEnv(t)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/integration/quick-work/qbs-event" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Authorization") != "Bearer id-tok-123" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"eventResponse": {
				"getAvailableEntitlementUnitsResponse": {
					"entitlements": [
						{"unitType": "AUTOMATION_AGENT_HOUR_UNIT", "numMinsProvisioned": 600, "numMinsAvailable": 450}
					],
					"subscriptionMetadata": {"subscriptionType": "QUICK_PRO"}
				}
			}
		}`))
	}))
	defer srv.Close()

	conn, err := db.CreateProviderConnection(storage.ProviderConnection{
		Provider:    "aws-quick",
		AuthType:    "oauth",
		Name:        "Quick Test",
		IsActive:    true,
		AccessToken: "id-tok-123",
		ProviderSpecificData: map[string]any{
			"tenantUrl":    srv.URL,
			"awsAccountId": "111222333444",
		},
	})
	if err != nil {
		t.Fatalf("CreateProviderConnection: %v", err)
	}

	res := eng.TestProviderConnection(context.Background(), conn)
	if !res.OK || !res.Valid {
		t.Fatalf("expected aws-quick TestProviderConnection OK, got %+v", res)
	}

	qdto, err := eng.FetchConnectionQuotaByID(context.Background(), conn.ID)
	if err != nil {
		t.Fatalf("FetchConnectionQuotaByID: %v", err)
	}
	if qdto.Error != "" || len(qdto.Quotas) != 1 || qdto.Quotas[0].Remaining != 7.5 || qdto.Quotas[0].Limit != 10 {
		t.Fatalf("unexpected aws-quick quota DTO: %+v", qdto)
	}
}

func TestBinaryAndCryptoProviderHelpers(t *testing.T) {
	// Kiro normalization + conversation build
	if got := normalizeKiroUpstreamModel("claude-sonnet-4-5-20250929-agentic"); got != "claude-sonnet-4.5" {
		t.Fatalf("normalizeKiroUpstreamModel = %q", got)
	}
	kiroPayload := buildKiroConversationPayload("claude-sonnet-4.5", map[string]any{
		"messages": []any{
			map[string]any{"role": "system", "content": "Be brief"},
			map[string]any{"role": "user", "content": "Hello"},
		},
	}, &storage.ProviderConnection{})
	if _, ok := kiroPayload["conversationState"].(map[string]any); !ok {
		t.Fatalf("expected conversationState in Kiro payload")
	}

	// Cursor protobuf + checksum
	cs := generateCursorChecksum("machine123")
	if !strings.HasSuffix(cs, "machine123") || len(cs) <= len("machine123") {
		t.Fatalf("unexpected cursor checksum: %q", cs)
	}
	cReq := buildCursorRequestBody("claude-4-sonnet", map[string]any{
		"messages": []any{map[string]any{"role": "user", "content": "hi"}},
	})
	if len(cReq) < 10 || cReq[0] != 0x00 {
		t.Fatalf("unexpected cursor ConnectRPC frame")
	}
	cInner := append(pbEncodeString(1, "hello "), pbEncodeBytes(25, pbEncodeString(1, "think"))...)
	cResp := pbEncodeBytes(2, cInner)
	txt, thk, _ := decodeCursorProtoResponse(cResp)
	if txt != "hello " || thk != "think" {
		t.Fatalf("decodeCursorProtoResponse got txt=%q thk=%q", txt, thk)
	}

	// Windsurf gRPC-web protobuf
	wReq := buildWindsurfRequest("sk-ws-1", "gpt-5.4", map[string]any{
		"messages": []any{map[string]any{"role": "user", "content": "ping"}},
	})
	if len(wReq) < 10 || wReq[0] != 0x00 {
		t.Fatalf("unexpected windsurf frame")
	}
	kind, wtxt, _, _, _ := decodeWindsurfChunk(pbEncodeBytes(1, pbEncodeString(1, "pong")))
	if kind != "content" || wtxt != "pong" {
		t.Fatalf("decodeWindsurfChunk got kind=%q txt=%q", kind, wtxt)
	}

	// Qoder WAF encoding + COSY headers
	enc := qoderEncodeBody([]byte(`{"hello":"world"}`))
	if enc == "" || enc == `{"hello":"world"}` {
		t.Fatalf("expected encoded qoder body")
	}
	hdrs, err := buildQoderCosyHeaders([]byte(enc), "https://api3.qoder.sh/algo/api/v2/service/pro/sse/agent_chat_generation?Encode=1", &storage.ProviderConnection{
		ProviderSpecificData: map[string]any{"userId": "u1"},
	}, "dt-123")
	if err != nil || !strings.HasPrefix(hdrs["Authorization"], "Bearer COSY.") || hdrs["Cosy-Sigpath"] != "/api/v2/service/pro/sse/agent_chat_generation" {
		t.Fatalf("unexpected COSY headers: %+v err=%v", hdrs, err)
	}
}

func TestEmptyBaseURLAndBinaryProvidersPassConfigTest(t *testing.T) {
	eng, _, _ := setupRouterEnv(t)

	for _, tc := range []storage.ProviderConnection{
		{Provider: "claude", AuthType: "oauth", AccessToken: "oauth-tok"},
		{Provider: "cursor", AuthType: "oauth", AccessToken: "cur-tok"},
		{Provider: "windsurf", AuthType: "oauth", AccessToken: "sk-ws-tok"},
		{Provider: "trae", AuthType: "oauth", AccessToken: "trae-jwt"},
		{Provider: "tavily", AuthType: "apikey", APIKey: "tvly-key"},
		{Provider: "searxng", AuthType: "none"},
		{Provider: "kimi-web", AuthType: "cookie", APIKey: "tok-1"},
	} {
		res := eng.TestProviderConnection(context.Background(), tc)
		if !res.OK {
			t.Fatalf("expected TestProviderConnection OK for %s, got %+v", tc.Provider, res)
		}
	}

	if !IsQuotaSupportedProvider("aws-quick") || !IsQuotaSupportedProvider("jetbrains") || !IsQuotaSupportedProvider("commandcode") || !IsQuotaSupportedProvider("opencode-zen") {
		t.Fatalf("expected newly added providers to report IsQuotaSupportedProvider=true")
	}
}

func TestDeepSeekHashV1AndPow(t *testing.T) {
	got := DeepSeekHashV1("test-vector")
	want := "1ae2d398ed7a06d75003192a551a3ba41fcaafdaccdab3ea9a2c5f9ec6627f54"
	if got != want {
		t.Fatalf("DeepSeekHashV1(\"test-vector\") = %q, want %q", got, want)
	}
	challengeHex := DeepSeekHashV1("ds-prefix-3")
	nonce := FindDeepSeekPowNonce("ds-prefix-", challengeHex, 10)
	if nonce != 3 {
		t.Fatalf("expected PoW nonce 3, got %d", nonce)
	}
}

func TestGoogleAIPlanTranslations(t *testing.T) {
	req := GeminiToInteractionsBody("gemini-2.5-pro", map[string]any{
		"systemInstruction": map[string]any{
			"parts": []any{map[string]any{"text": "Be concise"}},
		},
		"contents": []any{
			map[string]any{
				"role":  "user",
				"parts": []any{map[string]any{"text": "Hello"}},
			},
		},
	})
	if req["model"] != "gemini-2.5-pro" || req["system_instruction"] != "Be concise" {
		t.Fatalf("unexpected Interactions body: %+v", req)
	}

	folder := NewInteractionsToGeminiFolder("gemini-2.5-pro")
	events := folder.Push(map[string]any{
		"event_type": "step.start",
		"index":      float64(0),
		"step": map[string]any{
			"type":    "model_output",
			"content": []any{map[string]any{"text": "Hi there"}},
		},
	})
	if len(events) == 0 {
		t.Fatalf("expected folded Gemini SSE event, got %+v", events)
	}
	b, _ := json.Marshal(events[0])
	if !strings.Contains(string(b), "Hi there") {
		t.Fatalf("expected Hi there in folded Gemini SSE event, got %s", string(b))
	}
}

func TestChatGPTWebHelpers(t *testing.T) {
	cookieStr, accessTok, devID := NormalizeChatGPTCredential("oai-did=did-123; __Secure-next-auth.session-token=sess-abc")
	if !strings.Contains(cookieStr, "__Secure-next-auth.session-token=sess-abc") || devID == "" || accessTok != "" {
		t.Fatalf("unexpected NormalizeChatGPTCredential result: cookie=%q tok=%q dev=%q", cookieStr, accessTok, devID)
	}
	tok, err := SolveChatGPTPow("0.12345", "0fffff", "did-123")
	if err != nil || !strings.HasPrefix(tok, "gAAAAAB") {
		t.Fatalf("SolveChatGPTPow failed: tok=%q err=%v", tok, err)
	}
}

func TestAdcodeRecipeAndSanitize(t *testing.T) {
	recipe, err := getAdcodeRecipe()
	if err != nil {
		t.Fatalf("getAdcodeRecipe: %v", err)
	}
	if recipe.ChatURL != "https://adcode.bluethenics.com/v1/ai/tagflow/chat/completions" {
		t.Fatalf("unexpected adcode ChatURL: %q", recipe.ChatURL)
	}
	if recipe.UA != "ADCode/3.1.0" {
		t.Fatalf("expected ADCode/3.1.0 UA, got %q", recipe.UA)
	}
	usageHdrs := buildAdcodeUsageHeaders("tok-123", recipe.UA)
	if usageHdrs["Authorization"] != "Bearer tok-123" || usageHdrs["User-Agent"] != "ADCode/3.1.0" {
		t.Fatalf("unexpected usage headers: %+v", usageHdrs)
	}

	sanitized := SanitizeAdcodePayload(map[string]any{
		"model":            "adcode/tagflow-code-flash-1",
		"temperature":      0.5,
		"reasoning_effort": "medium",
		"messages":         []any{map[string]any{"role": "user", "content": "hi"}},
	}, "tagflow-code-flash-1")
	if sanitized["model"] != "tagflow-code-flash-1" {
		t.Fatalf("unexpected sanitized model: %v", sanitized["model"])
	}
	if sanitized["reasoning_effort"] != "high" {
		t.Fatalf("expected flash medium -> high, got %v", sanitized["reasoning_effort"])
	}

	flashMin := SanitizeAdcodePayload(map[string]any{"reasoning_effort": "minimal"}, "tagflow-code-flash-1")
	if flashMin["reasoning_effort"] != "low" {
		t.Fatalf("expected flash minimal -> low, got %v", flashMin["reasoning_effort"])
	}

	proMed := SanitizeAdcodePayload(map[string]any{"reasoning_effort": "medium"}, "tagflow-code-27b")
	if proMed["reasoning_effort"] != "medium" {
		t.Fatalf("expected tagflow-code-27b medium preserved, got %v", proMed["reasoning_effort"])
	}
}

func TestUpstreamAuthHeadersAndCline(t *testing.T) {
	if got := formatClineBearerToken("eyJhbGciOiJub25lIn0.eyJzdWIiOiIxIn0.sig"); got != "workos:eyJhbGciOiJub25lIn0.eyJzdWIiOiIxIn0.sig" {
		t.Fatalf("formatClineBearerToken(jwt) = %q", got)
	}
	if got := formatClineBearerToken("workos:eyJhbGciOiJub25lIn0.eyJzdWIiOiIxIn0.sig"); got != "workos:eyJhbGciOiJub25lIn0.eyJzdWIiOiIxIn0.sig" {
		t.Fatalf("formatClineBearerToken(workos:jwt) = %q", got)
	}

	req := httptest.NewRequest(http.MethodPost, "https://api.anthropic.com/v1/messages", nil)
	applyUpstreamAuthHeaders(req, "claude", "claude", &storage.ProviderConnection{
		Provider:    "claude",
		AuthType:    "oauth",
		AccessToken: "claude-oauth-tok",
	}, nil)
	if req.Header.Get("Authorization") != "Bearer claude-oauth-tok" || req.Header.Get("anthropic-version") == "" {
		t.Fatalf("missing claude OAuth headers: %+v", req.Header)
	}

	kimiReq := httptest.NewRequest(http.MethodPost, "https://api.kimi.com/coding/v1/messages", nil)
	applyUpstreamAuthHeaders(kimiReq, "kimi", "claude", &storage.ProviderConnection{
		Provider:    "kimi",
		AccessToken: "kimi-tok",
	}, nil)
	if kimiReq.Header.Get("X-Msh-Platform") == "" {
		t.Fatalf("expected X-Msh-Platform header on kimi")
	}

	kimiPlatformReq := httptest.NewRequest(http.MethodPost, "https://api.moonshot.ai/v1/chat/completions", nil)
	applyUpstreamAuthHeaders(kimiPlatformReq, "kimi", "openai", &storage.ProviderConnection{
		Provider: "kimi",
		AuthType: "apikey",
		APIKey:   "sk-moonshot-regular",
	}, nil)
	if kimiPlatformReq.Header.Get("X-Msh-Platform") != "" {
		t.Fatalf("expected no X-Msh-Platform header on Moonshot platform key")
	}

	kiloReq := httptest.NewRequest(http.MethodPost, "https://api.kilocode.ai/api/openrouter/chat/completions", nil)
	applyUpstreamAuthHeaders(kiloReq, "kilocode", "openai", &storage.ProviderConnection{
		Provider:             "kilocode",
		AccessToken:          "kilo-tok",
		ProviderSpecificData: map[string]any{"orgId": "org-99"},
	}, nil)
	if kiloReq.Header.Get("X-Kilocode-OrganizationID") != "org-99" {
		t.Fatalf("expected X-Kilocode-OrganizationID header, got %q", kiloReq.Header.Get("X-Kilocode-OrganizationID"))
	}
}

func TestChatGPTPlanPrepareAndScope(t *testing.T) {
	if HasChatGPTPlanScope(map[string]any{"scopes": []any{"openid", "profile"}}) {
		t.Fatalf("expected HasChatGPTPlanScope=false without chatgpt.tokens.use.direct")
	}
	if !HasChatGPTPlanScope(map[string]any{"scopes": []any{"openid", "chatgpt.tokens.use.direct"}}) {
		t.Fatalf("expected HasChatGPTPlanScope=true with chatgpt.tokens.use.direct")
	}

	prepared, err := PrepareChatGPTRequest("gpt-6.3-astra", map[string]any{
		"temperature": 0.7,
		"_internal":   true,
		"input": []any{
			map[string]any{"role": "system", "content": "Be brief"},
			map[string]any{"role": "user", "content": "Hi"},
		},
		"tools": []any{
			map[string]any{"type": "web_search"},
			map[string]any{
				"type": "namespace",
				"name": "ns",
				"tools": []any{
					map[string]any{"type": "function", "name": "lookup"},
				},
			},
		},
	})
	if err != nil {
		t.Fatalf("PrepareChatGPTRequest: %v", err)
	}
	if _, hasTemp := prepared["temperature"]; hasTemp {
		t.Fatalf("expected temperature stripped")
	}
	if _, hasInt := prepared["_internal"]; hasInt {
		t.Fatalf("expected _internal stripped")
	}
	if prepared["store"] != false || prepared["stream"] != true {
		t.Fatalf("expected store=false, stream=true")
	}
	inp := prepared["input"].([]any)
	first := inp[0].(map[string]any)
	if first["type"] != "additional_tools" || first["role"] != "developer" {
		t.Fatalf("expected client tools moved to additional_tools, got %+v", first)
	}
	second := inp[1].(map[string]any)
	if second["role"] != "developer" {
		t.Fatalf("expected system role converted to developer, got %v", second["role"])
	}
}

func TestFreePIDualUpstreamAndErrorRules(t *testing.T) {
	if !isFreePiAPIKeyConnection(&storage.ProviderConnection{Provider: "freepi", AuthType: "apikey", APIKey: "fp_key"}) {
		t.Fatalf("expected apikey connection to be detected as FreePI API key")
	}
	if isFreePiAPIKeyConnection(&storage.ProviderConnection{Provider: "freepi", AuthType: "oauth", AccessToken: "tok"}) {
		t.Fatalf("expected oauth connection not to be detected as FreePI API key")
	}

	d := ClassifyProviderError("freepi", 403, `{"error":{"code":"intrusion_blocked"}}`, 2, "")
	if !d.ShouldFallback || d.ShouldLock || d.Cooldown != 0 || d.PermanentDead {
		t.Fatalf("expected freepi intrusion_blocked to rotate without locking, got %+v", d)
	}
	d2 := ClassifyProviderError("freepi", 429, `{"code":"concurrent","message":"one request at a time"}`, 1, "")
	if !d2.ShouldFallback || d2.ShouldLock || d2.Cooldown != 0 {
		t.Fatalf("expected freepi concurrent to rotate without locking, got %+v", d2)
	}
}

func TestKimiPlatformKeyAndKiroBudget(t *testing.T) {
	if isKimiPlatformAPIKey("sk-kimi-12345") {
		t.Fatalf("expected sk-kimi- key not to be treated as Moonshot platform key")
	}
	if !isKimiPlatformAPIKey("sk-regular-moonshot") {
		t.Fatalf("expected regular key to be treated as Moonshot platform key")
	}
	if got := ClampKiroThinkingBudget(99999); got != kiroThinkingBudgetMax {
		t.Fatalf("expected Kiro budget clamped to %d, got %d", kiroThinkingBudgetMax, got)
	}
	fields := BuildKiroAdditionalModelRequestFields(map[string]any{
		"thinking": map[string]any{"budget_tokens": 50000},
	}, "output_config")
	th := fields["thinking"].(map[string]any)
	if th["type"] != "enabled" || th["budget_tokens"] != 32000 {
		t.Fatalf("unexpected Kiro thinking fields: %+v", fields)
	}
}
