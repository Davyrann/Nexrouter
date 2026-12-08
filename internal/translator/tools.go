package translator

import (
	"fmt"
	"strings"
)

// NormalizeAndRepairTools ensures every tool_call / tool_use has a non-empty ID
// and repairs orphaned tool_calls missing a corresponding tool_result so strict
// upstream providers do not reject the turn with HTTP 400.
func NormalizeAndRepairTools(payload map[string]any) []string {
	if payload == nil {
		return nil
	}
	msgs, ok := payload["messages"].([]any)
	if !ok || len(msgs) == 0 {
		return nil
	}

	var notes []string
	nextID := 1
	repaired := make([]any, 0, len(msgs))

	for i := 0; i < len(msgs); i++ {
		msg, ok := msgs[i].(map[string]any)
		if !ok {
			repaired = append(repaired, msgs[i])
			continue
		}

		role := asString(msg["role"])

		// 1. Ensure OpenAI assistant tool_calls carry non-empty IDs & valid JSON arguments.
		if role == "assistant" {
			if tcs, ok := msg["tool_calls"].([]any); ok && len(tcs) > 0 {
				var expectedIDs []string
				for idx, rawTC := range tcs {
					tc, ok := rawTC.(map[string]any)
					if !ok {
						continue
					}
					id := strings.TrimSpace(asString(tc["id"]))
					if id == "" {
						id = fmt.Sprintf("call_nr_%d_%d", i, nextID)
						nextID++
						tc["id"] = id
						notes = append(notes, fmt.Sprintf("assigned missing tool_call id %s", id))
					}
					if asString(tc["type"]) == "" {
						tc["type"] = "function"
					}
					if fn, ok := tc["function"].(map[string]any); ok {
						if args := strings.TrimSpace(asString(fn["arguments"])); args == "" {
							fn["arguments"] = "{}"
						}
					}
					tcs[idx] = tc
					expectedIDs = append(expectedIDs, id)
				}
				msg["tool_calls"] = tcs
				repaired = append(repaired, msg)

				// Scan immediately following tool messages to see which IDs are answered.
				answered := map[string]bool{}
				j := i + 1
				for j < len(msgs) {
					nextMsg, ok := msgs[j].(map[string]any)
					if !ok || asString(nextMsg["role"]) != "tool" {
						break
					}
					if tid := strings.TrimSpace(asString(nextMsg["tool_call_id"])); tid != "" {
						answered[tid] = true
					}
					repaired = append(repaired, nextMsg)
					j++
				}
				for _, eid := range expectedIDs {
					if !answered[eid] {
						repaired = append(repaired, map[string]any{
							"role":         "tool",
							"tool_call_id": eid,
							"content":      "[tool result missing]",
						})
						notes = append(notes, fmt.Sprintf("synthesized missing tool_result for %s", eid))
					}
				}
				i = j - 1
				continue
			}

			// Claude-style content blocks with tool_use.
			if blocks, ok := msg["content"].([]any); ok {
				for idx, rawB := range blocks {
					b, ok := rawB.(map[string]any)
					if !ok || asString(b["type"]) != "tool_use" {
						continue
					}
					if strings.TrimSpace(asString(b["id"])) == "" {
						id := fmt.Sprintf("toolu_nr_%d_%d", i, nextID)
						nextID++
						b["id"] = id
						blocks[idx] = b
						notes = append(notes, fmt.Sprintf("assigned missing tool_use id %s", id))
					}
				}
			}
		}

		repaired = append(repaired, msg)
	}

	payload["messages"] = repaired
	return notes
}
