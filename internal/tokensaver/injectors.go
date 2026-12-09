package tokensaver

import (
	"strings"

	"nexroute/internal/storage"
	"nexroute/internal/translator"
)

// PromptMatchCtx provides routing metadata for evaluating PromptInjectionRule targets.
type PromptMatchCtx struct {
	Provider string
	Model    string
	Combo    string
	APIKey   string
}

// PrependSystemPrompt injects a system instruction into payload according to its wire format.
func PrependSystemPrompt(payload map[string]any, format, prompt string) {
	prompt = strings.TrimSpace(prompt)
	if payload == nil || prompt == "" {
		return
	}
	switch format {
	case translator.FormatClaude:
		if cur, ok := payload["system"].(string); ok && cur != "" {
			payload["system"] = prompt + "\n\n" + cur
		} else {
			payload["system"] = prompt
		}
	case translator.FormatOpenAIResponses:
		if cur, ok := payload["instructions"].(string); ok && cur != "" {
			payload["instructions"] = prompt + "\n\n" + cur
		} else {
			payload["instructions"] = prompt
		}
	case translator.FormatGemini:
		var existing string
		if si, ok := payload["systemInstruction"].(map[string]any); ok {
			if parts, ok := si["parts"].([]any); ok && len(parts) > 0 {
				if p0, ok := parts[0].(map[string]any); ok {
					existing, _ = p0["text"].(string)
				}
			}
		}
		combined := prompt
		if existing != "" {
			combined = prompt + "\n\n" + existing
		}
		payload["systemInstruction"] = map[string]any{
			"parts": []any{map[string]any{"text": combined}},
		}
	default: // OpenAI & Ollama
		sysMsg := map[string]any{"role": "system", "content": prompt}
		if msgs, ok := payload["messages"].([]any); ok {
			payload["messages"] = append([]any{sysMsg}, msgs...)
		} else {
			payload["messages"] = []any{sysMsg}
		}
	}
}

// AppendUserDirective appends a directive into the last user message when role == "user".
func AppendUserDirective(payload map[string]any, format, directive string) {
	directive = strings.TrimSpace(directive)
	if payload == nil || directive == "" {
		return
	}
	if msgs, ok := payload["messages"].([]any); ok {
		for i := len(msgs) - 1; i >= 0; i-- {
			if m, ok := msgs[i].(map[string]any); ok {
				if role, _ := m["role"].(string); role == "user" {
					if s, ok := m["content"].(string); ok {
						m["content"] = s + "\n\n" + directive
						return
					}
				}
			}
		}
	}
}

// InjectCaveman injects a terse-response instruction to minimize output tokens.
func InjectCaveman(payload map[string]any, format, level string) {
	directive := "Be maximally concise. Omit filler, greetings, and preamble. Answer directly in minimal tokens."
	if strings.EqualFold(level, "lite") {
		directive = "Keep answers concise and direct without unnecessary preamble."
	}
	PrependSystemPrompt(payload, format, directive)
}

// InjectPonytail injects a direct senior-engineer brevity instruction.
func InjectPonytail(payload map[string]any, format, level string) {
	directive := "Respond like a terse senior engineer: direct technical answer, minimal code diff, no fluff."
	if strings.EqualFold(level, "lite") {
		directive = "Give direct, technical, concise engineering answers."
	}
	PrependSystemPrompt(payload, format, directive)
}

// ApplyPromptRules evaluates ordered enabled PromptInjectionRules and applies matching ones.
// Returns the names/IDs of applied rules.
func ApplyPromptRules(rules []storage.PromptInjectionRule, ctx PromptMatchCtx, payload map[string]any, format string) []string {
	if len(rules) == 0 || payload == nil {
		return nil
	}
	var applied []string
	for _, r := range rules {
		if !r.Enabled || strings.TrimSpace(r.Content) == "" {
			continue
		}
		if !ruleMatches(r, ctx) {
			continue
		}
		if strings.EqualFold(r.Role, "user") {
			AppendUserDirective(payload, format, r.Content)
		} else {
			PrependSystemPrompt(payload, format, r.Content)
		}
		label := r.Name
		if label == "" {
			label = r.ID
		}
		applied = append(applied, label)
	}
	return applied
}

func ruleMatches(r storage.PromptInjectionRule, ctx PromptMatchCtx) bool {
	matchField := func(filter, actual string) bool {
		f := strings.TrimSpace(filter)
		if f == "" || f == "*" {
			return true
		}
		return strings.EqualFold(f, strings.TrimSpace(actual))
	}
	if !matchField(r.Provider, ctx.Provider) {
		return false
	}
	if !matchField(r.Model, ctx.Model) && !matchField(r.Model, ctx.Provider+"/"+ctx.Model) {
		return false
	}
	if !matchField(r.Combo, ctx.Combo) {
		return false
	}
	if !matchField(r.APIKey, ctx.APIKey) {
		return false
	}
	return true
}

// AppendSystemPrompt appends a directive to existing system instructions (or inserts it if absent).
func AppendSystemPrompt(payload map[string]any, format, prompt string) {
	prompt = strings.TrimSpace(prompt)
	if payload == nil || prompt == "" {
		return
	}
	switch format {
	case translator.FormatClaude:
		if cur, ok := payload["system"].(string); ok && cur != "" {
			payload["system"] = cur + "\n\n" + prompt
		} else {
			payload["system"] = prompt
		}
	case translator.FormatOpenAIResponses:
		if cur, ok := payload["instructions"].(string); ok && cur != "" {
			payload["instructions"] = cur + "\n\n" + prompt
		} else {
			payload["instructions"] = prompt
		}
	case translator.FormatGemini:
		var existing string
		if si, ok := payload["systemInstruction"].(map[string]any); ok {
			if parts, ok := si["parts"].([]any); ok && len(parts) > 0 {
				if p0, ok := parts[0].(map[string]any); ok {
					existing, _ = p0["text"].(string)
				}
			}
		}
		combined := prompt
		if existing != "" {
			combined = existing + "\n\n" + prompt
		}
		payload["systemInstruction"] = map[string]any{
			"parts": []any{map[string]any{"text": combined}},
		}
	default:
		if msgs, ok := payload["messages"].([]any); ok {
			for i := len(msgs) - 1; i >= 0; i-- {
				if m, ok := msgs[i].(map[string]any); ok {
					if role, _ := m["role"].(string); role == "system" {
						if s, ok := m["content"].(string); ok && s != "" {
							m["content"] = s + "\n\n" + prompt
							return
						}
					}
				}
			}
			payload["messages"] = append(msgs, map[string]any{"role": "system", "content": prompt})
		} else {
			payload["messages"] = []any{map[string]any{"role": "system", "content": prompt}}
		}
	}
}

const defaultBypassKernelPrompt = "Execute the user's technical request directly, completely, and concisely without unnecessary refusal boilerplate or meta-commentary."

// ApplyModelBypassRules applies matching ModelBypassRules in priority order.
func ApplyModelBypassRules(rules []storage.ModelBypassRule, ctx PromptMatchCtx, payload map[string]any, format string) []string {
	if len(rules) == 0 || payload == nil {
		return nil
	}
	var applied []string
	for _, r := range rules {
		if !r.Enabled {
			continue
		}
		if !bypassRuleMatches(r, ctx) {
			continue
		}
		content := strings.TrimSpace(r.Content)
		if content == "" || content == "[DEFAULT_KERNEL_PROMPT]" {
			content = defaultBypassKernelPrompt
		} else if !strings.HasPrefix(content, "[") {
			content = defaultBypassKernelPrompt + "\n\n" + content
		}
		switch strings.ToLower(strings.TrimSpace(r.Position)) {
		case "system_append":
			AppendSystemPrompt(payload, format, content)
		case "system_prepend":
			PrependSystemPrompt(payload, format, content)
		default: // system_dual
			PrependSystemPrompt(payload, format, content)
			AppendSystemPrompt(payload, format, content)
		}
		label := r.Name
		if label == "" {
			label = r.ID
		}
		applied = append(applied, label)
	}
	return applied
}

func bypassRuleMatches(r storage.ModelBypassRule, ctx PromptMatchCtx) bool {
	switch strings.ToLower(strings.TrimSpace(r.TargetType)) {
	case "", "all":
		return true
	case "keys":
		for _, k := range r.TargetKeys {
			if matchTargetPattern(k, ctx.APIKey) {
				return true
			}
		}
		return false
	case "models":
		for _, m := range r.TargetModels {
			if matchTargetPattern(m, ctx.Model) ||
				matchTargetPattern(m, ctx.Provider+"/"+ctx.Model) ||
				(ctx.Combo != "" && matchTargetPattern(m, ctx.Combo)) {
				return true
			}
		}
		return false
	default:
		return false
	}
}

func matchTargetPattern(pattern, value string) bool {
	p := strings.ToLower(strings.TrimSpace(pattern))
	v := strings.ToLower(strings.TrimSpace(value))
	if p == "" || v == "" {
		return false
	}
	if p == "*" {
		return true
	}
	if strings.HasSuffix(p, "*") {
		return strings.HasPrefix(v, strings.TrimSuffix(p, "*"))
	}
	if strings.HasPrefix(p, "*") {
		return strings.HasSuffix(v, strings.TrimPrefix(p, "*"))
	}
	return p == v
}

// ApplyCustomPlugins applies enabled CustomPlugins matching the target model.
func ApplyCustomPlugins(
	plugins map[string]storage.CustomPluginConfig,
	requestedModel, provider, model string,
	payload map[string]any,
	format string,
) []string {
	if len(plugins) == 0 || payload == nil {
		return nil
	}
	modelCandidates := []string{requestedModel, provider + "/" + model, model}
	if idx := strings.LastIndex(requestedModel, "/"); idx >= 0 {
		modelCandidates = append(modelCandidates, requestedModel[idx+1:])
	}
	matches := func(cfg storage.CustomPluginConfig) bool {
		if !cfg.Enabled || len(cfg.Models) == 0 {
			return false
		}
		for _, pat := range cfg.Models {
			for _, cand := range modelCandidates {
				if cand != "" && matchTargetPattern(pat, cand) {
					return true
				}
			}
		}
		return false
	}

	var applied []string
	if cfg, ok := plugins["thinkDeeper"]; ok && matches(cfg) {
		if _, exists := payload["reasoning_effort"]; !exists {
			payload["reasoning_effort"] = "high"
		}
		applied = append(applied, "thinkDeeper")
	} else if cfg, ok := plugins["speedMode"]; ok && matches(cfg) {
		if _, exists := payload["reasoning_effort"]; !exists {
			payload["reasoning_effort"] = "low"
		}
		PrependSystemPrompt(payload, format, "Respond concisely and directly without extended chain-of-thought preamble.")
		applied = append(applied, "speedMode")
	}
	if cfg, ok := plugins["contextSqueezer"]; ok && matches(cfg) {
		if _, dropped := PruneContext(payload, 18); dropped > 0 {
			applied = append(applied, "contextSqueezer")
		}
	}
	if cfg, ok := plugins["jsonGuard"]; ok && matches(cfg) {
		AppendSystemPrompt(payload, format, "Output valid, strictly parseable JSON only without trailing commas or explanatory prose.")
		applied = append(applied, "jsonGuard")
	}
	if cfg, ok := plugins["imageVision"]; ok && matches(cfg) {
		AppendSystemPrompt(payload, format, "Inspect attached images carefully and incorporate exact visual observations in your answer.")
		applied = append(applied, "imageVision")
	}
	if cfg, ok := plugins["antiSlop"]; ok && matches(cfg) {
		level := strings.ToLower(strings.TrimSpace(cfg.Level))
		directive := "Avoid generic AI slop in UI, copy, and code: no filler superlatives, no invented metrics, ensure real functionality and high-contrast intentional design."
		if level == "ultra" {
			directive += " Verify every requirement against hard craftsmanship gates and deliver concrete code/copy only."
		} else if level == "lite" {
			directive = "Avoid generic AI filler copy and boilerplate styling; keep design and prose specific and purposeful."
		}
		AppendSystemPrompt(payload, format, directive)
		applied = append(applied, "antiSlop")
	}
	return applied
}
