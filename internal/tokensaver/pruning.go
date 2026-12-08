package tokensaver

import "encoding/json"

// PruneContext retains system messages and the most recent maxMessages non-system messages
// across OpenAI/Claude messages[], Responses input[], and Gemini contents[].
// Fail-open: returns estimated tokens saved and number of dropped items.
func PruneContext(payload map[string]any, maxMessages int) (tokensSaved int64, dropped int) {
	if payload == nil || maxMessages <= 0 {
		return 0, 0
	}

	if msgs, ok := payload["messages"].([]any); ok && len(msgs) > maxMessages {
		var systems []any
		var nonSystems []any
		for _, item := range msgs {
			if m, ok := item.(map[string]any); ok {
				role, _ := m["role"].(string)
				if role == "system" || role == "developer" {
					systems = append(systems, item)
					continue
				}
			}
			nonSystems = append(nonSystems, item)
		}
		if len(nonSystems) > maxMessages {
			cut := len(nonSystems) - maxMessages
			droppedItems := nonSystems[:cut]
			kept := append(systems, nonSystems[cut:]...)
			payload["messages"] = kept
			return estimateSliceTokens(droppedItems), cut
		}
		return 0, 0
	}

	if inputs, ok := payload["input"].([]any); ok && len(inputs) > maxMessages {
		cut := len(inputs) - maxMessages
		droppedItems := inputs[:cut]
		payload["input"] = inputs[cut:]
		return estimateSliceTokens(droppedItems), cut
	}

	if contents, ok := payload["contents"].([]any); ok && len(contents) > maxMessages {
		cut := len(contents) - maxMessages
		droppedItems := contents[:cut]
		payload["contents"] = contents[cut:]
		return estimateSliceTokens(droppedItems), cut
	}

	return 0, 0
}

func estimateSliceTokens(items []any) int64 {
	if len(items) == 0 {
		return 0
	}
	b, err := json.Marshal(items)
	if err != nil || len(b) == 0 {
		return 0
	}
	tok := int64(len(b) / 4)
	if tok == 0 {
		tok = 1
	}
	return tok
}
