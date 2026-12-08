package catalog

import (
	"fmt"
	"sort"
	"strings"

	"nexroute/internal/storage"
)

const maxStudioHops = 3

// Resolution describes the resolved routing target for an incoming model string.
type Resolution struct {
	RequestedModel string
	IsCombo        bool
	Combo          *storage.Combo
	Provider       string
	Model          string
	WireFormat     string
	BaseURL        string
	IsCustomNode   bool
	Node           *storage.ProviderNode
	SystemPrompt   string
	StudioName     string
}

// Resolver resolves incoming model identifiers against SQLite aliases, custom nodes,
// built-in providers, combos, Model Studio entries, and per-model overrides.
type Resolver struct {
	db *storage.DB
}

func NewResolver(db *storage.DB) *Resolver {
	return &Resolver{db: db}
}

// Resolve executes xrouter's exact resolution precedence:
// 1. modelAliases (exact match on requested model string)
// 2. Explicit "prefix/model": custom providerNodes prefix (with dead-route guard for reserved prefixes) -> built-in provider/model
// 3. Named combos
// 4. studioModels (max 3 hops cycle guard; supports studio -> combo or studio -> provider/model + systemPrompt)
// 5. Bare model inference (e.g. gpt-4o -> openai/gpt-4o, claude-* -> anthropic/*)
// 6. modelOverrides ("provider|model") for target redirection and systemPrompt prepending
func (r *Resolver) Resolve(modelStr string) (*Resolution, error) {
	return r.resolveInternal(strings.TrimSpace(modelStr), 0, map[string]bool{})
}

func (r *Resolver) resolveInternal(modelStr string, hops int, seen map[string]bool) (*Resolution, error) {
	if modelStr == "" {
		return nil, fmt.Errorf("empty model name")
	}

	// 1. Exact modelAliases lookup.
	if r.db != nil {
		if aliases, err := r.db.GetModelAliases(); err == nil {
			if target, ok := aliases[modelStr]; ok && strings.TrimSpace(target) != "" && !seen["alias:"+modelStr] {
				seen["alias:"+modelStr] = true
				res, err := r.resolveInternal(strings.TrimSpace(target), hops, seen)
				if err != nil {
					return nil, err
				}
				res.RequestedModel = modelStr
				return res, nil
			}
		}
	}

	// 2. Explicit "prefix/model" resolution.
	if slash := strings.IndexByte(modelStr, '/'); slash > 0 {
		prefix := strings.TrimSpace(modelStr[:slash])
		modelID := strings.TrimSpace(modelStr[slash+1:])
		if modelID == "" {
			return nil, fmt.Errorf("invalid model format %q", modelStr)
		}

		// 2a. Check custom providerNodes matching prefix.
		if r.db != nil {
			if nodes, err := r.db.ListProviderNodes(""); err == nil {
				for i := range nodes {
					node := nodes[i]
					if !strings.EqualFold(node.Prefix, prefix) {
						continue
					}
					// Dead-route guard: a custom node shadowing a reserved built-in prefix
					// only wins if it has at least one active connection.
					if IsReservedPrefix(prefix) && !r.nodeHasActiveConnection(node.ID) {
						continue
					}
					wf := FormatOpenAI
					if node.Type == "anthropic-compatible" {
						wf = FormatClaude
					}
					res := &Resolution{
						RequestedModel: modelStr,
						Provider:       node.ID,
						Model:          modelID,
						WireFormat:     wf,
						BaseURL:        node.BaseURL,
						IsCustomNode:   true,
						Node:           &node,
					}
					return r.applyModelOverride(res)
				}
			}
		}

		// 2b. Built-in provider ID or alias.
		if p, ok := GetProvider(prefix); ok {
			res := &Resolution{
				RequestedModel: modelStr,
				Provider:       p.ID,
				Model:          modelID,
				WireFormat:     p.WireFormat,
				BaseURL:        p.BaseURL,
			}
			return r.applyModelOverride(res)
		}

		// Unknown prefix: treat prefix as provider ID (OpenAI-compat fallback).
		res := &Resolution{
			RequestedModel: modelStr,
			Provider:       strings.ToLower(prefix),
			Model:          modelID,
			WireFormat:     FormatOpenAI,
		}
		return r.applyModelOverride(res)
	}

	// 3. Named combos lookup.
	if r.db != nil {
		if combo, err := r.db.GetComboByName(modelStr); err == nil && combo != nil {
			return &Resolution{
				RequestedModel: modelStr,
				IsCombo:        true,
				Combo:          combo,
				Model:          combo.Name,
			}, nil
		}
	}

	// 4. Model Studio lookup with cycle guard (max 3 hops).
	if r.db != nil && hops < maxStudioHops {
		if studio, err := r.db.GetStudioModelByName(modelStr); err == nil && studio != nil {
			if seen["studio:"+studio.Name] {
				return nil, fmt.Errorf("studio model cycle detected at %q", studio.Name)
			}
			seen["studio:"+studio.Name] = true
			target := strings.TrimSpace(studio.Target)
			if target == "" {
				return nil, fmt.Errorf("studio model %q has empty target", studio.Name)
			}
			res, err := r.resolveInternal(target, hops+1, seen)
			if err != nil {
				return nil, err
			}
			res.RequestedModel = modelStr
			res.StudioName = studio.Name
			if studio.SystemPrompt != "" {
				res.SystemPrompt = prependPrompt(studio.SystemPrompt, res.SystemPrompt)
			}
			return res, nil
		}
	}

	// 5. Bare model prefix heuristic for standard SDK callers (e.g. "gpt-4o", "claude-sonnet-4-6").
	if inferred := inferProviderFromModel(modelStr); inferred != "" {
		if p, ok := GetProvider(inferred); ok {
			res := &Resolution{
				RequestedModel: modelStr,
				Provider:       p.ID,
				Model:          modelStr,
				WireFormat:     p.WireFormat,
				BaseURL:        p.BaseURL,
			}
			return r.applyModelOverride(res)
		}
	}

	return nil, fmt.Errorf("unable to resolve model %q", modelStr)
}

func (r *Resolver) nodeHasActiveConnection(nodeID string) bool {
	if r.db == nil {
		return false
	}
	conns, err := r.db.ListProviderConnections(nodeID, true)
	return err == nil && len(conns) > 0
}

func (r *Resolver) applyModelOverride(res *Resolution) (*Resolution, error) {
	if r.db == nil || res == nil || res.IsCombo {
		return res, nil
	}
	overrides, err := r.db.GetModelOverrides()
	if err != nil || len(overrides) == 0 {
		return res, nil
	}
	ov, ok := overrides[res.Provider+"|"+res.Model]
	if !ok {
		return res, nil
	}
	if strings.TrimSpace(ov.TargetModel) != "" {
		target := strings.TrimSpace(ov.TargetModel)
		if strings.Contains(target, "/") {
			if redirected, err := r.resolveInternal(target, maxStudioHops, map[string]bool{}); err == nil && !redirected.IsCombo {
				res.Provider = redirected.Provider
				res.Model = redirected.Model
				res.WireFormat = redirected.WireFormat
				res.BaseURL = redirected.BaseURL
				res.IsCustomNode = redirected.IsCustomNode
				res.Node = redirected.Node
			} else {
				res.Model = target
			}
		} else {
			res.Model = target
		}
	}
	if ov.SystemPrompt != "" {
		res.SystemPrompt = prependPrompt(res.SystemPrompt, ov.SystemPrompt)
	}
	return res, nil
}

func prependPrompt(first, second string) string {
	first = strings.TrimSpace(first)
	second = strings.TrimSpace(second)
	if first == "" {
		return second
	}
	if second == "" {
		return first
	}
	return first + "\n\n" + second
}

func inferProviderFromModel(model string) string {
	lm := strings.ToLower(strings.TrimSpace(model))
	switch {
	case strings.HasPrefix(lm, "gpt-"), strings.HasPrefix(lm, "o1"), strings.HasPrefix(lm, "o3"), strings.HasPrefix(lm, "o4"), strings.HasPrefix(lm, "text-embedding-"):
		return "openai"
	case strings.HasPrefix(lm, "claude-"):
		return "anthropic"
	case strings.HasPrefix(lm, "gemini-"):
		return "gemini"
	case strings.HasPrefix(lm, "deepseek-"):
		return "deepseek"
	case strings.HasPrefix(lm, "grok-"):
		return "xai"
	case strings.HasPrefix(lm, "mistral-"), strings.HasPrefix(lm, "codestral"), strings.HasPrefix(lm, "pixtral"):
		return "mistral"
	case strings.HasPrefix(lm, "sonar"):
		return "perplexity"
	case strings.HasPrefix(lm, "glm-"):
		return "glm"
	case strings.HasPrefix(lm, "kimi-"):
		return "kimi"
	case strings.HasPrefix(lm, "qwen"):
		return "qwen"
	case strings.HasPrefix(lm, "minimax-"):
		return "minimax"
	case strings.HasPrefix(lm, "command-"):
		return "cohere"
	default:
		return ""
	}
}

// DetectRequiredCapabilities inspects a request payload (OpenAI, Claude, Responses, or Gemini)
// and returns the sorted list of required capability keys: "vision", "pdf", "audioInput", "videoInput", "tools".
func DetectRequiredCapabilities(payload map[string]any) []string {
	if payload == nil {
		return nil
	}
	req := map[string]bool{}

	addByMime := func(mime string) {
		lm := strings.ToLower(strings.TrimSpace(mime))
		switch {
		case strings.HasPrefix(lm, "image/"):
			req["vision"] = true
		case lm == "application/pdf":
			req["pdf"] = true
		case strings.HasPrefix(lm, "audio/"):
			req["audioInput"] = true
		case strings.HasPrefix(lm, "video/"):
			req["videoInput"] = true
		}
	}

	scanBlock := func(block map[string]any) {
		t, _ := block["type"].(string)
		switch t {
		case "image_url", "image", "input_image":
			req["vision"] = true
		case "input_audio", "audio_url", "audio":
			req["audioInput"] = true
		case "input_video", "video_url", "video":
			req["videoInput"] = true
		case "file", "document", "input_file":
			if src, ok := block["source"].(map[string]any); ok {
				if mt, _ := src["media_type"].(string); mt != "" {
					addByMime(mt)
					return
				}
			}
			if f, ok := block["file"].(map[string]any); ok {
				if fd, _ := f["file_data"].(string); strings.HasPrefix(fd, "data:") {
					if semi := strings.IndexAny(fd, ";,"); semi > 5 {
						addByMime(fd[5:semi])
						return
					}
				}
			}
			req["pdf"] = true
		}
		if inline, ok := block["inlineData"].(map[string]any); ok {
			if mt, _ := inline["mimeType"].(string); mt != "" {
				addByMime(mt)
			}
		}
		if fd, ok := block["fileData"].(map[string]any); ok {
			if mt, _ := fd["mimeType"].(string); mt != "" {
				addByMime(mt)
			}
		}
	}

	scanContent := func(content any) {
		switch v := content.(type) {
		case string:
			if strings.Contains(v, "data:image/") {
				req["vision"] = true
			}
			if strings.Contains(v, "data:audio/") {
				req["audioInput"] = true
			}
			if strings.Contains(v, "data:application/pdf") {
				req["pdf"] = true
			}
		case []any:
			for _, item := range v {
				if m, ok := item.(map[string]any); ok {
					scanBlock(m)
				}
			}
		}
	}

	trailingUsers := func(items []any) []map[string]any {
		i := len(items) - 1
		for i >= 0 {
			m, ok := items[i].(map[string]any)
			if !ok {
				i--
				continue
			}
			role, _ := m["role"].(string)
			if role == "assistant" || role == "model" {
				break
			}
			i--
		}
		var out []map[string]any
		for j := i + 1; j < len(items); j++ {
			if m, ok := items[j].(map[string]any); ok {
				out = append(out, m)
			}
		}
		return out
	}

	if msgs, ok := payload["messages"].([]any); ok {
		for _, m := range trailingUsers(msgs) {
			if imgs, ok := m["images"].([]any); ok && len(imgs) > 0 {
				req["vision"] = true
			}
			scanContent(m["content"])
		}
	}
	if inputs, ok := payload["input"].([]any); ok {
		for _, m := range trailingUsers(inputs) {
			scanContent(m["content"])
		}
	}
	if contents, ok := payload["contents"].([]any); ok {
		for _, c := range trailingUsers(contents) {
			scanContent(c["parts"])
		}
	}
	if reqObj, ok := payload["request"].(map[string]any); ok {
		if contents, ok := reqObj["contents"].([]any); ok {
			for _, c := range trailingUsers(contents) {
				scanContent(c["parts"])
			}
		}
	}

	if tools, ok := payload["tools"].([]any); ok && len(tools) > 0 {
		req["tools"] = true
	} else if tc, exists := payload["tool_choice"]; exists && tc != nil {
		req["tools"] = true
	}

	if len(req) == 0 {
		return nil
	}
	out := make([]string, 0, len(req))
	for k := range req {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// CapabilityAutoSwitch stably ranks combo candidate models so models satisfying
// all required capabilities float to the front while preserving fallback order.
func CapabilityAutoSwitch(models []string, required []string) []string {
	if len(models) <= 1 || len(required) == 0 {
		return append([]string(nil), models...)
	}

	hasCap := func(caps Capabilities, name string) bool {
		switch name {
		case "vision":
			return caps.Vision
		case "pdf":
			return caps.PDF
		case "audioInput":
			return caps.AudioInput
		case "videoInput":
			return caps.VideoInput
		case "tools":
			return caps.Tools
		case "reasoning":
			return caps.Reasoning
		default:
			return true
		}
	}

	tierOf := func(modelStr string) int {
		prov, mod := "", modelStr
		if slash := strings.IndexByte(modelStr, '/'); slash > 0 {
			prov = modelStr[:slash]
			mod = modelStr[slash+1:]
		}
		caps := GetModelCapabilities(prov, mod)
		matched := 0
		for _, r := range required {
			if hasCap(caps, r) {
				matched++
			}
		}
		if matched == len(required) {
			return 0
		}
		if matched > 0 {
			return 1
		}
		return 2
	}

	type scored struct {
		model string
		tier  int
		idx   int
	}
	list := make([]scored, len(models))
	for i, m := range models {
		list[i] = scored{model: m, tier: tierOf(m), idx: i}
	}
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].tier != list[j].tier {
			return list[i].tier < list[j].tier
		}
		return list[i].idx < list[j].idx
	})
	out := make([]string, len(list))
	for i, s := range list {
		out[i] = s.model
	}
	return out
}
