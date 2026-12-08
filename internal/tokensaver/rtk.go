package tokensaver

import (
	"fmt"
	"strings"
)

const DefaultRTKMaxChars = 2000

// CompressToolResults compresses bulky tool / tool_result content (> maxChars) in-place
// across OpenAI and Claude message formats while preserving error traces (is_error / status:"error").
// Fail-open: never returns an error; returns estimated tokens saved and number of compressed blocks.
func CompressToolResults(payload map[string]any, maxChars int) (tokensSaved int64, hits int) {
	if payload == nil {
		return 0, 0
	}
	if maxChars <= 0 {
		maxChars = DefaultRTKMaxChars
	}
	msgs, ok := payload["messages"].([]any)
	if !ok || len(msgs) == 0 {
		return 0, 0
	}

	var savedChars int64
	for _, raw := range msgs {
		m, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		role, _ := m["role"].(string)

		// OpenAI role: "tool"
		if role == "tool" {
			if isErr, _ := m["is_error"].(bool); isErr {
				continue
			}
			if status, _ := m["status"].(string); strings.EqualFold(status, "error") {
				continue
			}
			if s, ok := m["content"].(string); ok && len(s) > maxChars {
				comp := compressText(s, maxChars)
				if len(comp) < len(s) {
					savedChars += int64(len(s) - len(comp))
					m["content"] = comp
					hits++
				}
			}
			continue
		}

		// Claude content blocks containing tool_result
		if blocks, ok := m["content"].([]any); ok {
			for _, rb := range blocks {
				b, ok := rb.(map[string]any)
				if !ok {
					continue
				}
				t, _ := b["type"].(string)
				if t != "tool_result" {
					continue
				}
				if isErr, _ := b["is_error"].(bool); isErr {
					continue
				}
				if status, _ := b["status"].(string); strings.EqualFold(status, "error") {
					continue
				}
				if s, ok := b["content"].(string); ok && len(s) > maxChars {
					comp := compressText(s, maxChars)
					if len(comp) < len(s) {
						savedChars += int64(len(s) - len(comp))
						b["content"] = comp
						hits++
					}
				}
			}
		}
	}

	if savedChars > 0 {
		tokensSaved = savedChars / 4
		if tokensSaved == 0 {
			tokensSaved = 1
		}
	}
	return tokensSaved, hits
}

func compressText(s string, maxChars int) string {
	// Collapse consecutive blank lines and long whitespace runs first.
	lines := strings.Split(s, "\n")
	cleaned := make([]string, 0, len(lines))
	prevEmpty := false
	for _, line := range lines {
		trimmed := strings.TrimRight(line, " \t\r")
		if trimmed == "" {
			if prevEmpty {
				continue
			}
			prevEmpty = true
		} else {
			prevEmpty = false
		}
		cleaned = append(cleaned, trimmed)
	}
	joined := strings.Join(cleaned, "\n")
	if len(joined) <= maxChars {
		return joined
	}

	headLen := int(float64(maxChars) * 0.6)
	tailLen := int(float64(maxChars) * 0.3)
	if headLen+tailLen >= len(joined) {
		return joined
	}
	omitted := len(joined) - headLen - tailLen
	return joined[:headLen] + fmt.Sprintf("\n... [rtk compressed %d chars] ...\n", omitted) + joined[len(joined)-tailLen:]
}
