package catalog

import (
	"path/filepath"
	"reflect"
	"testing"

	"nexroute/internal/storage"
)

func openCatalogTestDB(t *testing.T) *storage.DB {
	t.Helper()
	db, err := storage.Open(filepath.Join(t.TempDir(), "data.sqlite"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestProviderRegistryAndAliases(t *testing.T) {
	if len(ListProviders()) < 25 {
		t.Fatalf("expected >= 25 built-in providers, got %d", len(ListProviders()))
	}
	if id := ResolveProviderID("cc"); id != "anthropic" {
		t.Fatalf("expected cc -> anthropic, got %q", id)
	}
	if id := ResolveProviderID("oc"); id != "opencode" {
		t.Fatalf("expected oc -> opencode, got %q", id)
	}
	p, ok := GetProvider("gem")
	if !ok || p.ID != "gemini" || p.WireFormat != FormatGemini {
		t.Fatalf("unexpected gemini provider: %+v ok=%v", p, ok)
	}
	if price, ok := GetDefaultPricing("openai", "gpt-4o"); !ok || price.InputPer1M <= 0 {
		t.Fatalf("expected default pricing for openai/gpt-4o")
	}
}

func TestResolverPrecedenceAndCycleGuard(t *testing.T) {
	db := openCatalogTestDB(t)
	res := NewResolver(db)

	// 1. Alias resolution.
	_ = db.SetModelAlias("smart", "cc/claude-sonnet-4-6")
	r1, err := res.Resolve("smart")
	if err != nil || r1.Provider != "anthropic" || r1.Model != "claude-sonnet-4-6" || r1.WireFormat != FormatClaude {
		t.Fatalf("alias resolution failed: %+v err=%v", r1, err)
	}

	// 2. Custom node prefix + dead-route guard for reserved prefix.
	node, _ := db.CreateProviderNode(storage.ProviderNode{
		Type:    "openai-compatible",
		Name:    "My Local Node",
		Prefix:  "localnode",
		BaseURL: "http://127.0.0.1:9000/v1",
	})
	r2, err := res.Resolve("localnode/qwen3")
	if err != nil || !r2.IsCustomNode || r2.Provider != node.ID || r2.Model != "qwen3" {
		t.Fatalf("custom node resolution failed: %+v err=%v", r2, err)
	}

	// Reserved prefix node without active connection must NOT shadow built-in openai.
	_, _ = db.CreateProviderNode(storage.ProviderNode{
		Type:    "openai-compatible",
		Name:    "Shadow OpenAI",
		Prefix:  "openai",
		BaseURL: "http://dead-node.local/v1",
	})
	rShadow, err := res.Resolve("openai/gpt-4o")
	if err != nil || rShadow.IsCustomNode || rShadow.Provider != "openai" {
		t.Fatalf("dead-route guard failed: reserved prefix was shadowed: %+v", rShadow)
	}

	// 3. Combo resolution.
	_, _ = db.CreateCombo(storage.Combo{
		Name:     "ha-coding",
		Strategy: "fallback",
		Models:   []string{"anthropic/claude-sonnet-4-6", "openai/gpt-4.1"},
	})
	r3, err := res.Resolve("ha-coding")
	if err != nil || !r3.IsCombo || r3.Combo == nil || r3.Combo.Name != "ha-coding" {
		t.Fatalf("combo resolution failed: %+v err=%v", r3, err)
	}

	// 4. Studio model -> provider/model + systemPrompt.
	_, _ = db.UpsertStudioModel(storage.StudioModel{
		Name:         "architect",
		Target:       "openai/gpt-4.1",
		SystemPrompt: "Be concise and rigorous.",
		IsActive:     true,
	})
	r4, err := res.Resolve("architect")
	if err != nil || r4.Provider != "openai" || r4.Model != "gpt-4.1" || r4.SystemPrompt != "Be concise and rigorous." {
		t.Fatalf("studio resolution failed: %+v err=%v", r4, err)
	}

	// 5. Studio cycle guard.
	_, _ = db.UpsertStudioModel(storage.StudioModel{Name: "loopA", Target: "loopB", IsActive: true})
	_, _ = db.UpsertStudioModel(storage.StudioModel{Name: "loopB", Target: "loopA", IsActive: true})
	if _, err := res.Resolve("loopA"); err == nil {
		t.Fatalf("expected studio cycle error, got nil")
	}

	// 6. Model override redirect + systemPrompt prepend.
	_ = db.SetModelOverride("deepseek|deepseek-chat", storage.ModelOverride{
		TargetModel:  "openrouter/deepseek/deepseek-chat",
		SystemPrompt: "Override prompt",
	})
	r6, err := res.Resolve("deepseek/deepseek-chat")
	if err != nil || r6.Provider != "openrouter" || r6.Model != "deepseek/deepseek-chat" || r6.SystemPrompt != "Override prompt" {
		t.Fatalf("model override failed: %+v err=%v", r6, err)
	}
}

func TestCapabilitiesDetectionAndAutoSwitch(t *testing.T) {
	payload := map[string]any{
		"messages": []any{
			map[string]any{"role": "assistant", "content": "hi"},
			map[string]any{
				"role": "user",
				"content": []any{
					map[string]any{"type": "text", "text": "describe this"},
					map[string]any{"type": "image_url", "image_url": map[string]any{"url": "https://example.com/a.png"}},
				},
			},
		},
		"tools": []any{
			map[string]any{"type": "function", "function": map[string]any{"name": "get_weather"}},
		},
	}

	req := DetectRequiredCapabilities(payload)
	want := []string{"tools", "vision"}
	if !reflect.DeepEqual(req, want) {
		t.Fatalf("DetectRequiredCapabilities = %v, want %v", req, want)
	}

	candidates := []string{"deepseek/deepseek-chat", "openai/gpt-4o", "anthropic/claude-sonnet-4-6"}
	reordered := CapabilityAutoSwitch(candidates, req)
	// deepseek-chat lacks vision; gpt-4o and claude-sonnet-4-6 satisfy both tools+vision and keep relative order.
	wantOrder := []string{"openai/gpt-4o", "anthropic/claude-sonnet-4-6", "deepseek/deepseek-chat"}
	if !reflect.DeepEqual(reordered, wantOrder) {
		t.Fatalf("CapabilityAutoSwitch = %v, want %v", reordered, wantOrder)
	}
}

func TestXRouterParityCatalogAndAliases(t *testing.T) {
	all := ListProviders()
	if len(all) < 154 {
		t.Fatalf("expected at least 154 providers in catalog, got %d", len(all))
	}

	aliasCases := map[string]string{
		"gaip":         "google-ai-plan",
		"adc":          "adcode",
		"cgt":          "chatgpt",
		"chatgpt-plan": "chatgpt",
		"siwc":         "chatgpt",
		"ocg":          "opencode-go",
		"ocz":          "opencode-zen",
		"kf":           "kilo-free",
		"dsw":          "deepseek-web",
		"cgw":          "chatgpt-web",
		"desearch":     "desearch",
	}
	for alias, want := range aliasCases {
		if got := ResolveProviderID(alias); got != want {
			t.Fatalf("ResolveProviderID(%q) = %q, want %q", alias, got, want)
		}
	}

	for _, id := range []string{"chatgpt", "google-ai-plan", "adcode", "desearch", "opencode-go", "opencode-zen"} {
		if _, ok := GetProvider(id); !ok {
			t.Fatalf("expected provider %q in GetProvider", id)
		}
	}

	if ag, ok := GetProvider("antigravity"); !ok || ag.BaseURL != "https://daily-cloudcode-pa.googleapis.com" {
		t.Fatalf("expected antigravity provider with daily-cloudcode BaseURL, got ok=%v url=%q", ok, ag.BaseURL)
	}
}
