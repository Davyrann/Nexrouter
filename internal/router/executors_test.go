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
	sanitized := SanitizeAdcodePayload(map[string]any{
		"model":       "adcode/heabsy-3-5-sonnet",
		"temperature": 0.5,
		"messages":    []any{map[string]any{"role": "user", "content": "hi"}},
	}, "heabsy-3-5-sonnet")
	if sanitized["model"] != "heabsy-3-5-sonnet" {
		t.Fatalf("unexpected sanitized model: %v", sanitized["model"])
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
