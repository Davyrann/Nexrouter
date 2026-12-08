package translator

import (
	"encoding/json"
	"strings"

	"nexroute/internal/catalog"
)

const (
	FormatOpenAI          = catalog.FormatOpenAI
	FormatOpenAIResponses = catalog.FormatOpenAIResponses
	FormatClaude          = catalog.FormatClaude
	FormatGemini          = catalog.FormatGemini
	FormatOllama          = catalog.FormatOllama
)

// DetectFormat identifies the incoming wire format from the HTTP endpoint path
// and/or payload shape.
func DetectFormat(endpointPath string, payload map[string]any) string {
	p := strings.ToLower(strings.TrimSpace(endpointPath))
	switch {
	case strings.Contains(p, "/v1/messages"):
		return FormatClaude
	case strings.Contains(p, "/v1/responses") || p == "/responses" || strings.HasPrefix(p, "/codex"):
		return FormatOpenAIResponses
	case strings.Contains(p, "/v1beta/models"):
		return FormatGemini
	case strings.Contains(p, "/api/chat"):
		return FormatOllama
	case strings.Contains(p, "/v1/chat/completions"):
		return FormatOpenAI
	}

	if payload != nil {
		if _, ok := payload["contents"]; ok {
			return FormatGemini
		}
		if _, ok := payload["request"]; ok {
			if reqObj, ok2 := payload["request"].(map[string]any); ok2 {
				if _, hasContents := reqObj["contents"]; hasContents {
					return FormatGemini
				}
			}
		}
		if _, ok := payload["input"]; ok {
			if _, hasMsgs := payload["messages"]; !hasMsgs {
				return FormatOpenAIResponses
			}
		}
		if _, ok := payload["anthropic_version"]; ok {
			return FormatClaude
		}
		if _, ok := payload["system"]; ok {
			if _, hasMax := payload["max_tokens"]; hasMax {
				return FormatClaude
			}
		}
	}
	return FormatOpenAI
}

// DeepCopyMap creates a deep JSON-safe copy of a map so parallel branches
// (combo fallback, fusion panel) never share mutable slices or nested maps.
func DeepCopyMap(src map[string]any) map[string]any {
	if src == nil {
		return nil
	}
	b, err := json.Marshal(src)
	if err != nil {
		cp := make(map[string]any, len(src))
		for k, v := range src {
			cp[k] = v
		}
		return cp
	}
	var out map[string]any
	if err := json.Unmarshal(b, &out); err != nil {
		return nil
	}
	return out
}

func asString(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func asInt64(v any) int64 {
	switch n := v.(type) {
	case int:
		return int64(n)
	case int64:
		return n
	case float64:
		return int64(n)
	case json.Number:
		i, _ := n.Int64()
		return i
	default:
		return 0
	}
}

func asBool(v any) bool {
	if b, ok := v.(bool); ok {
		return b
	}
	return false
}
