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
