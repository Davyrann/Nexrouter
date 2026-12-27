package translator

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// TranslateRequest converts a chat request payload from sourceFormat to targetFormat,
// using OpenAI Chat Completions as the pivot format (with direct fast-path when source == target).
func TranslateRequest(sourceFormat, targetFormat string, payload map[string]any) (map[string]any, []string, error) {
	if payload == nil {
		return nil, nil, fmt.Errorf("nil request payload")
	}
	src := strings.ToLower(strings.TrimSpace(sourceFormat))
	dst := strings.ToLower(strings.TrimSpace(targetFormat))
	if src == "" {
		src = FormatOpenAI
	}
	if dst == "" {
		dst = FormatOpenAI
	}

	cp := DeepCopyMap(payload)
	notes := NormalizeAndRepairTools(cp)

	if src == dst {
		notes = append(notes, fmt.Sprintf("passthrough %s -> %s", src, dst))
		return cp, notes, nil
	}

	// Step 1: source -> openai pivot.
	var openaiBody map[string]any
	var err error
	switch src {
	case FormatOpenAI:
		openaiBody = cp
	case FormatClaude:
		openaiBody, err = claudeReqToOpenAI(cp)
		notes = append(notes, "converted claude request to openai pivot")
	case FormatGemini:
		openaiBody, err = geminiReqToOpenAI(cp)
		notes = append(notes, "converted gemini request to openai pivot")
	case FormatOpenAIResponses:
		openaiBody, err = responsesReqToOpenAI(cp)
		notes = append(notes, "converted openai-responses request to openai pivot")
	case FormatOllama:
		openaiBody, err = ollamaReqToOpenAI(cp)
		notes = append(notes, "converted ollama request to openai pivot")
	default:
		return nil, notes, fmt.Errorf("unsupported source format %q", src)
	}
	if err != nil {
		return nil, notes, err
	}

	// Normalize tools on the OpenAI pivot too.
	notes = append(notes, NormalizeAndRepairTools(openaiBody)...)

	// Step 2: openai pivot -> target.
	var out map[string]any
	switch dst {
	case FormatOpenAI:
		out = cleanOpenAIRequest(openaiBody)
	case FormatClaude:
		out, err = openaiReqToClaude(openaiBody)
		notes = append(notes, "converted openai pivot to claude messages request")
	case FormatGemini:
		out, err = openaiReqToGemini(openaiBody)
		notes = append(notes, "converted openai pivot to gemini generateContent request")
	case FormatOpenAIResponses:
		out, err = openaiReqToResponses(openaiBody)
		notes = append(notes, "converted openai pivot to openai-responses request")
	case FormatOllama:
		out, err = openaiReqToOllama(openaiBody)
		notes = append(notes, "converted openai pivot to ollama /api/chat request")
	default:
		return nil, notes, fmt.Errorf("unsupported target format %q", dst)
	}
	if err != nil {
		return nil, notes, err
	}
	return out, notes, nil
}

// TranslateResponse converts a non-streaming upstream JSON response from upstreamFormat
// into clientFormat using OpenAI chat.completion as the pivot.
func TranslateResponse(upstreamFormat, clientFormat string, payload map[string]any) (map[string]any, error) {
	if payload == nil {
		return nil, fmt.Errorf("nil response payload")
	}
	up := strings.ToLower(strings.TrimSpace(upstreamFormat))
	cl := strings.ToLower(strings.TrimSpace(clientFormat))
	if up == "" {
		up = FormatOpenAI
	}
	if cl == "" {
		cl = FormatOpenAI
	}
	cp := DeepCopyMap(payload)
	if up == cl {
		return cp, nil
	}

	var openaiResp map[string]any
	switch up {
	case FormatOpenAI:
		openaiResp = cp
	case FormatClaude:
		openaiResp = claudeRespToOpenAI(cp)
	case FormatGemini:
		openaiResp = geminiRespToOpenAI(cp)
	case FormatOpenAIResponses:
		openaiResp = responsesRespToOpenAI(cp)
	case FormatOllama:
		openaiResp = ollamaRespToOpenAI(cp)
	default:
		return nil, fmt.Errorf("unsupported upstream response format %q", up)
	}

	switch cl {
	case FormatOpenAI:
		return openaiResp, nil
	case FormatClaude:
		return openaiRespToClaude(openaiResp), nil
	case FormatGemini:
		return openaiRespToGemini(openaiResp), nil
	case FormatOpenAIResponses:
		return openaiRespToResponses(openaiResp), nil
	case FormatOllama:
		return openaiRespToOllama(openaiResp), nil
	default:
		return nil, fmt.Errorf("unsupported client response format %q", cl)
	}
}

// --- Request Converters (Source -> OpenAI Pivot) ---

func claudeReqToOpenAI(in map[string]any) (map[string]any, error) {
	out := map[string]any{
		"model":  in["model"],
		"stream": asBool(in["stream"]),
	}
	copyIfPresent(in, out, "temperature", "top_p", "max_tokens")
	if stops, ok := in["stop_sequences"]; ok {
		out["stop"] = stops
	}
	if thinking, ok := in["thinking"].(map[string]any); ok {
		out["_thinking"] = thinking
		if asString(thinking["type"]) == "enabled" {
			budget := asInt64(thinking["budget_tokens"])
			out["reasoning_effort"] = budgetToEffort(budget)
		}
	}

	var msgs []any
	if sys := extractTextOrBlocks(in["system"]); sys != "" {
		msgs = append(msgs, map[string]any{"role": "system", "content": sys})
	}

	if inMsgs, ok := in["messages"].([]any); ok {
		for _, raw := range inMsgs {
			m, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			role := asString(m["role"])
			switch content := m["content"].(type) {
			case string:
				msgs = append(msgs, map[string]any{"role": role, "content": content})
			case []any:
				var contentParts []any
				var textParts []string
				var toolCalls []any
				var toolResults []any
				var reasoning string

				for _, rb := range content {
					b, ok := rb.(map[string]any)
					if !ok {
						continue
					}
					switch asString(b["type"]) {
					case "text":
						txt := asString(b["text"])
						textParts = append(textParts, txt)
						contentParts = append(contentParts, map[string]any{"type": "text", "text": txt})
					case "thinking":
						reasoning += asString(b["thinking"])
					case "image":
						if src, ok := b["source"].(map[string]any); ok {
							urlStr := asString(src["url"])
							if urlStr == "" && asString(src["data"]) != "" {
								mt := asString(src["media_type"])
								if mt == "" {
									mt = "image/png"
								}
								urlStr = "data:" + mt + ";base64," + asString(src["data"])
							}
							if urlStr != "" {
								contentParts = append(contentParts, map[string]any{
									"type":      "image_url",
									"image_url": map[string]any{"url": urlStr},
								})
							}
						}
					case "tool_use":
						argsBytes, _ := json.Marshal(b["input"])
						if len(argsBytes) == 0 || string(argsBytes) == "null" {
							argsBytes = []byte("{}")
						}
						toolCalls = append(toolCalls, map[string]any{
							"id":   asString(b["id"]),
							"type": "function",
							"function": map[string]any{
								"name":      asString(b["name"]),
								"arguments": string(argsBytes),
							},
						})
					case "tool_result":
						toolResults = append(toolResults, map[string]any{
							"role":         "tool",
							"tool_call_id": asString(b["tool_use_id"]),
							"content":      extractTextOrBlocks(b["content"]),
							"is_error":     asBool(b["is_error"]),
						})
					}
				}

				if len(toolResults) > 0 {
					msgs = append(msgs, toolResults...)
				}
				if len(contentParts) > 0 || len(toolCalls) > 0 || reasoning != "" {
					nm := map[string]any{"role": role}
					hasNonText := false
					for _, p := range contentParts {
						if pm, ok := p.(map[string]any); ok && asString(pm["type"]) != "text" {
							hasNonText = true
							break
						}
					}
					if hasNonText {
						nm["content"] = contentParts
					} else if len(textParts) > 0 {
						nm["content"] = strings.Join(textParts, "\n")
					} else {
						nm["content"] = ""
					}
					if len(toolCalls) > 0 {
						nm["tool_calls"] = toolCalls
					}
					if reasoning != "" {
						nm["reasoning_content"] = reasoning
					}
					msgs = append(msgs, nm)
				}
			}
		}
	}
	out["messages"] = msgs

	if tools, ok := in["tools"].([]any); ok && len(tools) > 0 {
		oaiTools := make([]any, 0, len(tools))
		for _, rt := range tools {
			t, ok := rt.(map[string]any)
			if !ok {
				continue
			}
			oaiTools = append(oaiTools, map[string]any{
				"type": "function",
				"function": map[string]any{
					"name":        asString(t["name"]),
					"description": asString(t["description"]),
					"parameters":  t["input_schema"],
				},
			})
		}
		out["tools"] = oaiTools
	}
	if tc, ok := in["tool_choice"].(map[string]any); ok {
		switch asString(tc["type"]) {
		case "auto":
			out["tool_choice"] = "auto"
		case "any":
			out["tool_choice"] = "required"
		case "tool":
			out["tool_choice"] = map[string]any{
				"type":     "function",
				"function": map[string]any{"name": asString(tc["name"])},
			}
		}
	}
	return out, nil
}

func geminiReqToOpenAI(in map[string]any) (map[string]any, error) {
	body := in
	if reqObj, ok := in["request"].(map[string]any); ok {
		body = reqObj
	}
	out := map[string]any{
		"model":  in["model"],
		"stream": asBool(in["stream"]),
	}

	var msgs []any
	sysObj := body["systemInstruction"]
	if sysObj == nil {
		sysObj = body["system_instruction"]
	}
	if sm, ok := sysObj.(map[string]any); ok {
		if parts, ok := sm["parts"].([]any); ok {
			if txt := joinGeminiPartsText(parts); txt != "" {
				msgs = append(msgs, map[string]any{"role": "system", "content": txt})
			}
		}
	}

	if contents, ok := body["contents"].([]any); ok {
		callIdx := 1
		for _, rc := range contents {
			c, ok := rc.(map[string]any)
			if !ok {
				continue
			}
			role := asString(c["role"])
			if role == "model" {
				role = "assistant"
			} else if role == "" {
				role = "user"
			}
			parts, _ := c["parts"].([]any)
			var textParts []string
			var contentParts []any
			var toolCalls []any
			var toolResults []any
			hasMedia := false

			for _, rp := range parts {
				p, ok := rp.(map[string]any)
				if !ok {
					continue
				}
				if txt := asString(p["text"]); txt != "" {
					textParts = append(textParts, txt)
					contentParts = append(contentParts, map[string]any{"type": "text", "text": txt})
				}
				if inline, ok := p["inlineData"].(map[string]any); ok {
					mt := asString(inline["mimeType"])
					if mt == "" {
						mt = "image/png"
					}
					if data := asString(inline["data"]); data != "" {
						hasMedia = true
						contentParts = append(contentParts, map[string]any{
							"type":      "image_url",
							"image_url": map[string]any{"url": "data:" + mt + ";base64," + data},
						})
					}
				}
				if fc, ok := p["functionCall"].(map[string]any); ok {
					argsB, _ := json.Marshal(fc["args"])
					if len(argsB) == 0 || string(argsB) == "null" {
						argsB = []byte("{}")
					}
					toolCalls = append(toolCalls, map[string]any{
						"id":   fmt.Sprintf("call_gem_%d", callIdx),
						"type": "function",
						"function": map[string]any{
							"name":      asString(fc["name"]),
							"arguments": string(argsB),
						},
					})
					callIdx++
				}
				if fr, ok := p["functionResponse"].(map[string]any); ok {
					respB, _ := json.Marshal(fr["response"])
					toolResults = append(toolResults, map[string]any{
						"role":         "tool",
						"tool_call_id": asString(fr["name"]),
						"name":         asString(fr["name"]),
						"content":      string(respB),
					})
				}
			}

			if len(toolResults) > 0 {
				msgs = append(msgs, toolResults...)
			}
			if len(contentParts) > 0 || len(toolCalls) > 0 {
				nm := map[string]any{"role": role}
				if hasMedia {
					nm["content"] = contentParts
				} else {
					nm["content"] = strings.Join(textParts, "\n")
				}
				if len(toolCalls) > 0 {
					nm["tool_calls"] = toolCalls
				}
				msgs = append(msgs, nm)
			}
		}
	}
	out["messages"] = msgs

	if gc, ok := body["generationConfig"].(map[string]any); ok {
		copyIfPresent(gc, out, "temperature")
		if v, ok := gc["topP"]; ok {
			out["top_p"] = v
		}
		if v, ok := gc["maxOutputTokens"]; ok {
			out["max_tokens"] = v
		}
		if v, ok := gc["stopSequences"]; ok {
			out["stop"] = v
		}
		if tc, ok := gc["thinkingConfig"].(map[string]any); ok {
			if budget := asInt64(tc["thinkingBudget"]); budget > 0 {
				out["reasoning_effort"] = budgetToEffort(budget)
				out["_thinking"] = map[string]any{"type": "enabled", "budget_tokens": budget}
			}
		}
	}

	if tools, ok := body["tools"].([]any); ok && len(tools) > 0 {
		var oaiTools []any
		for _, rt := range tools {
			tm, ok := rt.(map[string]any)
			if !ok {
				continue
			}
			if decls, ok := tm["functionDeclarations"].([]any); ok {
				for _, rd := range decls {
					d, ok := rd.(map[string]any)
					if !ok {
						continue
					}
					oaiTools = append(oaiTools, map[string]any{
						"type": "function",
						"function": map[string]any{
							"name":        asString(d["name"]),
							"description": asString(d["description"]),
							"parameters":  d["parameters"],
						},
					})
				}
			}
		}
		if len(oaiTools) > 0 {
			out["tools"] = oaiTools
		}
	}
	return out, nil
}

func responsesReqToOpenAI(in map[string]any) (map[string]any, error) {
	out := map[string]any{
		"model":  in["model"],
		"stream": asBool(in["stream"]),
	}
	copyIfPresent(in, out, "temperature", "top_p", "tool_choice")
	if v, ok := in["max_output_tokens"]; ok {
		out["max_tokens"] = v
	}
	if r, ok := in["reasoning"].(map[string]any); ok {
		if eff := asString(r["effort"]); eff != "" {
			out["reasoning_effort"] = eff
		}
	}

	var msgs []any
	if inst := strings.TrimSpace(asString(in["instructions"])); inst != "" {
		msgs = append(msgs, map[string]any{"role": "system", "content": inst})
	}

	switch inp := in["input"].(type) {
	case string:
		msgs = append(msgs, map[string]any{"role": "user", "content": inp})
	case []any:
		for _, raw := range inp {
			item, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			itemType := asString(item["type"])
			switch itemType {
			case "function_call":
				msgs = append(msgs, map[string]any{
					"role":    "assistant",
					"content": "",
					"tool_calls": []any{
						map[string]any{
							"id":   asString(item["call_id"]),
							"type": "function",
							"function": map[string]any{
								"name":      asString(item["name"]),
								"arguments": asString(item["arguments"]),
							},
						},
					},
				})
			case "function_call_output":
				msgs = append(msgs, map[string]any{
					"role":         "tool",
					"tool_call_id": asString(item["call_id"]),
					"content":      asString(item["output"]),
				})
			default:
				role := asString(item["role"])
				if role == "" {
					role = "user"
				}
				msgs = append(msgs, map[string]any{
					"role":    role,
					"content": extractTextOrBlocks(item["content"]),
				})
			}
		}
	}
	out["messages"] = msgs

	if tools, ok := in["tools"].([]any); ok && len(tools) > 0 {
		oaiTools := make([]any, 0, len(tools))
		for _, rt := range tools {
			t, ok := rt.(map[string]any)
			if !ok {
				continue
			}
			if _, hasFn := t["function"]; hasFn {
				oaiTools = append(oaiTools, t)
			} else if asString(t["type"]) == "function" {
				oaiTools = append(oaiTools, map[string]any{
					"type": "function",
					"function": map[string]any{
						"name":        asString(t["name"]),
						"description": asString(t["description"]),
						"parameters":  t["parameters"],
					},
				})
			}
		}
		if len(oaiTools) > 0 {
			out["tools"] = oaiTools
		}
	}
	return out, nil
}

func ollamaReqToOpenAI(in map[string]any) (map[string]any, error) {
	out := map[string]any{
		"model":  in["model"],
		"stream": in["stream"] != false,
	}
	if opts, ok := in["options"].(map[string]any); ok {
		copyIfPresent(opts, out, "temperature", "top_p", "stop")
		if v, ok := opts["num_predict"]; ok {
			out["max_tokens"] = v
		}
	}
	if msgs, ok := in["messages"].([]any); ok {
		oaiMsgs := make([]any, 0, len(msgs))
		for _, raw := range msgs {
			m, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			imgs, _ := m["images"].([]any)
			if len(imgs) > 0 {
				parts := []any{map[string]any{"type": "text", "text": asString(m["content"])}}
				for _, im := range imgs {
					if b64, ok := im.(string); ok && b64 != "" {
						urlStr := b64
						if !strings.HasPrefix(b64, "data:") {
							urlStr = "data:image/png;base64," + b64
						}
						parts = append(parts, map[string]any{"type": "image_url", "image_url": map[string]any{"url": urlStr}})
					}
				}
				oaiMsgs = append(oaiMsgs, map[string]any{"role": asString(m["role"]), "content": parts})
			} else {
				oaiMsgs = append(oaiMsgs, m)
			}
		}
		out["messages"] = oaiMsgs
	}
	if tools, ok := in["tools"]; ok {
		out["tools"] = tools
	}
	return out, nil
}

// --- Request Converters (OpenAI Pivot -> Target) ---

func cleanOpenAIRequest(in map[string]any) map[string]any {
	out := DeepCopyMap(in)
	delete(out, "_thinking")
	return out
}

func openaiReqToClaude(in map[string]any) (map[string]any, error) {
	out := map[string]any{
		"model":  in["model"],
		"stream": asBool(in["stream"]),
	}
	if v, ok := in["max_tokens"]; ok && asInt64(v) > 0 {
		out["max_tokens"] = v
	} else {
		out["max_tokens"] = 4096
	}
	copyIfPresent(in, out, "temperature", "top_p")
	if stops, ok := in["stop"]; ok {
		switch s := stops.(type) {
		case string:
			out["stop_sequences"] = []string{s}
		case []any:
			out["stop_sequences"] = s
		}
	}

	// Thinking config mapping.
	if th, ok := in["_thinking"].(map[string]any); ok {
		out["thinking"] = th
	} else if eff := asString(in["reasoning_effort"]); eff != "" && eff != "none" {
		out["thinking"] = map[string]any{
			"type":          "enabled",
			"budget_tokens": effortToBudget(eff),
		}
	}

	var sysParts []string
	var claudeMsgs []any

	if msgs, ok := in["messages"].([]any); ok {
		for _, raw := range msgs {
			m, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			role := asString(m["role"])
			if role == "system" || role == "developer" {
				if txt := extractTextOrBlocks(m["content"]); txt != "" {
					sysParts = append(sysParts, txt)
				}
				continue
			}
			if role == "tool" {
				block := map[string]any{
					"type":        "tool_result",
					"tool_use_id": asString(m["tool_call_id"]),
					"content":     extractTextOrBlocks(m["content"]),
				}
				if asBool(m["is_error"]) {
					block["is_error"] = true
				}
				claudeMsgs = append(claudeMsgs, map[string]any{
					"role":    "user",
					"content": []any{block},
				})
				continue
			}

			var blocks []any
			switch c := m["content"].(type) {
			case string:
				if c != "" {
					blocks = append(blocks, map[string]any{"type": "text", "text": c})
				}
			case []any:
				for _, rb := range c {
					b, ok := rb.(map[string]any)
					if !ok {
						continue
					}
					switch asString(b["type"]) {
					case "text":
						blocks = append(blocks, map[string]any{"type": "text", "text": asString(b["text"])})
					case "image_url":
						if iu, ok := b["image_url"].(map[string]any); ok {
							urlStr := asString(iu["url"])
							if strings.HasPrefix(urlStr, "data:") {
								mt, data := parseDataURI(urlStr)
								blocks = append(blocks, map[string]any{
									"type": "image",
									"source": map[string]any{
										"type":       "base64",
										"media_type": mt,
										"data":       data,
									},
								})
							} else if urlStr != "" {
								blocks = append(blocks, map[string]any{
									"type":   "image",
									"source": map[string]any{"type": "url", "url": urlStr},
								})
							}
						}
					}
				}
			}

			if tcs, ok := m["tool_calls"].([]any); ok {
				for _, rtc := range tcs {
					tc, ok := rtc.(map[string]any)
					if !ok {
						continue
					}
					fn, _ := tc["function"].(map[string]any)
					var inputObj any = map[string]any{}
					if argStr := asString(fn["arguments"]); argStr != "" {
						_ = json.Unmarshal([]byte(argStr), &inputObj)
					}
					blocks = append(blocks, map[string]any{
						"type":  "tool_use",
						"id":    asString(tc["id"]),
						"name":  asString(fn["name"]),
						"input": inputObj,
					})
				}
			}

			if len(blocks) == 0 {
				blocks = append(blocks, map[string]any{"type": "text", "text": ""})
			}
			claudeMsgs = append(claudeMsgs, map[string]any{"role": role, "content": blocks})
		}
	}

	if len(sysParts) > 0 {
		out["system"] = strings.Join(sysParts, "\n\n")
	}
	out["messages"] = claudeMsgs

	if tools, ok := in["tools"].([]any); ok && len(tools) > 0 {
		claudeTools := make([]any, 0, len(tools))
		for _, rt := range tools {
			t, ok := rt.(map[string]any)
			if !ok {
				continue
			}
			fn, _ := t["function"].(map[string]any)
			if fn == nil {
				continue
			}
			schema := fn["parameters"]
			if schema == nil {
				schema = map[string]any{"type": "object", "properties": map[string]any{}}
			}
			claudeTools = append(claudeTools, map[string]any{
				"name":         asString(fn["name"]),
				"description":  asString(fn["description"]),
				"input_schema": schema,
			})
		}
		if len(claudeTools) > 0 {
			out["tools"] = claudeTools
		}
	}
	return out, nil
}

func openaiReqToGemini(in map[string]any) (map[string]any, error) {
	out := map[string]any{}
	var sysParts []any
	var contents []any

	if msgs, ok := in["messages"].([]any); ok {
		for _, raw := range msgs {
			m, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			role := asString(m["role"])
			if role == "system" || role == "developer" {
				if txt := extractTextOrBlocks(m["content"]); txt != "" {
					sysParts = append(sysParts, map[string]any{"text": txt})
				}
				continue
			}
			if role == "tool" {
				name := asString(m["name"])
				if name == "" {
					name = asString(m["tool_call_id"])
				}
				contents = append(contents, map[string]any{
					"role": "user",
					"parts": []any{
						map[string]any{
							"functionResponse": map[string]any{
								"name":     name,
								"response": map[string]any{"result": extractTextOrBlocks(m["content"])},
							},
						},
					},
				})
				continue
			}

			gRole := "user"
			if role == "assistant" {
				gRole = "model"
			}
			var parts []any
			switch c := m["content"].(type) {
			case string:
				if c != "" {
					parts = append(parts, map[string]any{"text": c})
				}
			case []any:
				for _, rb := range c {
					b, ok := rb.(map[string]any)
					if !ok {
						continue
					}
					switch asString(b["type"]) {
					case "text":
						parts = append(parts, map[string]any{"text": asString(b["text"])})
					case "image_url":
						if iu, ok := b["image_url"].(map[string]any); ok {
							urlStr := asString(iu["url"])
							if strings.HasPrefix(urlStr, "data:") {
								mt, data := parseDataURI(urlStr)
								parts = append(parts, map[string]any{
									"inlineData": map[string]any{"mimeType": mt, "data": data},
								})
							}
						}
					}
				}
			}
			if tcs, ok := m["tool_calls"].([]any); ok {
				for _, rtc := range tcs {
					tc, ok := rtc.(map[string]any)
					if !ok {
						continue
					}
					fn, _ := tc["function"].(map[string]any)
					var argsObj any = map[string]any{}
					if argStr := asString(fn["arguments"]); argStr != "" {
						_ = json.Unmarshal([]byte(argStr), &argsObj)
					}
					parts = append(parts, map[string]any{
						"functionCall": map[string]any{
							"name": asString(fn["name"]),
							"args": argsObj,
						},
					})
				}
			}
			if len(parts) > 0 {
				contents = append(contents, map[string]any{"role": gRole, "parts": parts})
			}
		}
	}

	if len(sysParts) > 0 {
		out["systemInstruction"] = map[string]any{"parts": sysParts}
	}
	out["contents"] = contents

	genCfg := map[string]any{}
	if v, ok := in["temperature"]; ok {
		genCfg["temperature"] = v
	}
	if v, ok := in["top_p"]; ok {
		genCfg["topP"] = v
	}
	if v, ok := in["max_tokens"]; ok {
		genCfg["maxOutputTokens"] = v
	}
	if v, ok := in["stop"]; ok {
		genCfg["stopSequences"] = v
	}
	if eff := asString(in["reasoning_effort"]); eff != "" && eff != "none" {
		genCfg["thinkingConfig"] = map[string]any{"thinkingBudget": effortToBudget(eff)}
	} else if th, ok := in["_thinking"].(map[string]any); ok && asInt64(th["budget_tokens"]) > 0 {
		genCfg["thinkingConfig"] = map[string]any{"thinkingBudget": asInt64(th["budget_tokens"])}
	}
	if len(genCfg) > 0 {
		out["generationConfig"] = genCfg
	}

	if tools, ok := in["tools"].([]any); ok && len(tools) > 0 {
		var decls []any
		for _, rt := range tools {
			t, ok := rt.(map[string]any)
			if !ok {
				continue
			}
			fn, _ := t["function"].(map[string]any)
			if fn == nil {
				continue
			}
			decls = append(decls, map[string]any{
				"name":        asString(fn["name"]),
				"description": asString(fn["description"]),
				"parameters":  fn["parameters"],
			})
		}
		if len(decls) > 0 {
			out["tools"] = []any{map[string]any{"functionDeclarations": decls}}
		}
	}
	return out, nil
}

func openaiReqToResponses(in map[string]any) (map[string]any, error) {
	out := map[string]any{
		"model":  in["model"],
		"stream": asBool(in["stream"]),
	}
	copyIfPresent(in, out, "temperature", "top_p", "tool_choice")
	if v, ok := in["max_tokens"]; ok {
		out["max_output_tokens"] = v
	}
	if eff := asString(in["reasoning_effort"]); eff != "" && eff != "none" {
		out["reasoning"] = map[string]any{"effort": eff}
	}

	var sysParts []string
	var inputs []any
	if msgs, ok := in["messages"].([]any); ok {
		for _, raw := range msgs {
			m, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			role := asString(m["role"])
			if role == "system" || role == "developer" {
				if txt := extractTextOrBlocks(m["content"]); txt != "" {
					sysParts = append(sysParts, txt)
				}
				continue
			}
			if role == "tool" {
				inputs = append(inputs, map[string]any{
					"type":    "function_call_output",
					"call_id": asString(m["tool_call_id"]),
					"output":  extractTextOrBlocks(m["content"]),
				})
				continue
			}
			if tcs, ok := m["tool_calls"].([]any); ok && len(tcs) > 0 {
				if txt := extractTextOrBlocks(m["content"]); txt != "" {
					inputs = append(inputs, map[string]any{"role": role, "content": txt})
				}
				for _, rtc := range tcs {
					tc, ok := rtc.(map[string]any)
					if !ok {
						continue
					}
					fn, _ := tc["function"].(map[string]any)
					inputs = append(inputs, map[string]any{
						"type":      "function_call",
						"call_id":   asString(tc["id"]),
						"name":      asString(fn["name"]),
						"arguments": asString(fn["arguments"]),
					})
				}
				continue
			}
			inputs = append(inputs, map[string]any{
				"role":    role,
				"content": extractTextOrBlocks(m["content"]),
			})
		}
	}
	if len(sysParts) > 0 {
		out["instructions"] = strings.Join(sysParts, "\n\n")
	}
	out["input"] = inputs

	if tools, ok := in["tools"].([]any); ok && len(tools) > 0 {
		var rTools []any
		for _, rt := range tools {
			t, ok := rt.(map[string]any)
			if !ok {
				continue
			}
			if fn, ok := t["function"].(map[string]any); ok {
				rTools = append(rTools, map[string]any{
					"type":        "function",
					"name":        asString(fn["name"]),
					"description": asString(fn["description"]),
					"parameters":  fn["parameters"],
				})
			}
		}
		if len(rTools) > 0 {
			out["tools"] = rTools
		}
	}
	return out, nil
}

func openaiReqToOllama(in map[string]any) (map[string]any, error) {
	out := map[string]any{
		"model":    in["model"],
		"messages": in["messages"],
		"stream":   asBool(in["stream"]),
	}
	opts := map[string]any{}
	if v, ok := in["temperature"]; ok {
		opts["temperature"] = v
	}
	if v, ok := in["top_p"]; ok {
		opts["top_p"] = v
	}
	if v, ok := in["max_tokens"]; ok {
		opts["num_predict"] = v
	}
	if v, ok := in["stop"]; ok {
		opts["stop"] = v
	}
	if rawOpts, ok := in["options"].(map[string]any); ok {
		for k, v := range rawOpts {
			opts[k] = v
		}
	}
	if len(opts) > 0 {
		out["options"] = opts
	}
	if think, ok := in["think"]; ok {
		out["think"] = think
	}
	if tools, ok := in["tools"]; ok {
		out["tools"] = tools
	}
	return out, nil
}

// --- Response Converters (Upstream -> OpenAI Pivot) ---

func claudeRespToOpenAI(in map[string]any) map[string]any {
	var textParts []string
	var thinking string
	var toolCalls []any

	if blocks, ok := in["content"].([]any); ok {
		for _, rb := range blocks {
			b, ok := rb.(map[string]any)
			if !ok {
				continue
			}
			switch asString(b["type"]) {
			case "text":
				textParts = append(textParts, asString(b["text"]))
			case "thinking":
				thinking += asString(b["thinking"])
			case "tool_use":
				argsB, _ := json.Marshal(b["input"])
				if len(argsB) == 0 || string(argsB) == "null" {
					argsB = []byte("{}")
				}
				toolCalls = append(toolCalls, map[string]any{
					"id":   asString(b["id"]),
					"type": "function",
					"function": map[string]any{
						"name":      asString(b["name"]),
						"arguments": string(argsB),
					},
				})
			}
		}
	}

	msg := map[string]any{
		"role":    "assistant",
		"content": strings.Join(textParts, ""),
	}
	if thinking != "" {
		msg["reasoning_content"] = thinking
	}
	if len(toolCalls) > 0 {
		msg["tool_calls"] = toolCalls
	}

	finishReason := mapClaudeStopReason(asString(in["stop_reason"]))
	u := ExtractUsage(FormatClaude, in)

	return map[string]any{
		"id":      fallbackID(asString(in["id"]), "chatcmpl"),
		"object":  "chat.completion",
		"created": time.Now().Unix(),
		"model":   asString(in["model"]),
		"choices": []any{
			map[string]any{
				"index":         0,
				"message":       msg,
				"finish_reason": finishReason,
			},
		},
		"usage": usageToOpenAI(u),
	}
}

func geminiRespToOpenAI(in map[string]any) map[string]any {
	var textParts []string
	var thinking string
	var toolCalls []any
	finishReason := "stop"

	if cands, ok := in["candidates"].([]any); ok && len(cands) > 0 {
		if c0, ok := cands[0].(map[string]any); ok {
			if fr := asString(c0["finishReason"]); fr != "" {
				finishReason = mapGeminiFinishReason(fr)
			}
			if content, ok := c0["content"].(map[string]any); ok {
				if parts, ok := content["parts"].([]any); ok {
					idx := 1
					for _, rp := range parts {
						p, ok := rp.(map[string]any)
						if !ok {
							continue
						}
						if asBool(p["thought"]) {
							thinking += asString(p["text"])
						} else if txt := asString(p["text"]); txt != "" {
							textParts = append(textParts, txt)
						}
						if fc, ok := p["functionCall"].(map[string]any); ok {
							argsB, _ := json.Marshal(fc["args"])
							if len(argsB) == 0 || string(argsB) == "null" {
								argsB = []byte("{}")
							}
							toolCalls = append(toolCalls, map[string]any{
								"id":   fmt.Sprintf("call_gem_%d", idx),
								"type": "function",
								"function": map[string]any{
									"name":      asString(fc["name"]),
									"arguments": string(argsB),
								},
							})
							idx++
							finishReason = "tool_calls"
						}
					}
				}
			}
		}
	}

	msg := map[string]any{"role": "assistant", "content": strings.Join(textParts, "")}
	if thinking != "" {
		msg["reasoning_content"] = thinking
	}
	if len(toolCalls) > 0 {
		msg["tool_calls"] = toolCalls
	}
	u := ExtractUsage(FormatGemini, in)
	return map[string]any{
		"id":      fmt.Sprintf("chatcmpl-%d", time.Now().UnixNano()),
		"object":  "chat.completion",
		"created": time.Now().Unix(),
		"model":   asString(in["modelVersion"]),
		"choices": []any{
			map[string]any{
				"index":         0,
				"message":       msg,
				"finish_reason": finishReason,
			},
		},
		"usage": usageToOpenAI(u),
	}
}

func responsesRespToOpenAI(in map[string]any) map[string]any {
	var textParts []string
	var toolCalls []any
	if outArr, ok := in["output"].([]any); ok {
		for _, ro := range outArr {
			o, ok := ro.(map[string]any)
			if !ok {
				continue
			}
			switch asString(o["type"]) {
			case "function_call":
				toolCalls = append(toolCalls, map[string]any{
					"id":   asString(o["call_id"]),
					"type": "function",
					"function": map[string]any{
						"name":      asString(o["name"]),
						"arguments": asString(o["arguments"]),
					},
				})
			default:
				if content, ok := o["content"].([]any); ok {
					for _, rc := range content {
						if cm, ok := rc.(map[string]any); ok {
							if txt := asString(cm["text"]); txt != "" {
								textParts = append(textParts, txt)
							}
						}
					}
				}
			}
		}
	}
	if len(textParts) == 0 {
		if ot := asString(in["output_text"]); ot != "" {
			textParts = append(textParts, ot)
		}
	}

	msg := map[string]any{"role": "assistant", "content": strings.Join(textParts, "")}
	finishReason := "stop"
	if len(toolCalls) > 0 {
		msg["tool_calls"] = toolCalls
		finishReason = "tool_calls"
	}
	u := ExtractUsage(FormatOpenAIResponses, in)
	return map[string]any{
		"id":      fallbackID(asString(in["id"]), "chatcmpl"),
		"object":  "chat.completion",
		"created": time.Now().Unix(),
		"model":   asString(in["model"]),
		"choices": []any{
			map[string]any{"index": 0, "message": msg, "finish_reason": finishReason},
		},
		"usage": usageToOpenAI(u),
	}
}

func ollamaRespToOpenAI(in map[string]any) map[string]any {
	msg := map[string]any{"role": "assistant", "content": ""}
	if m, ok := in["message"].(map[string]any); ok {
		msg["content"] = asString(m["content"])
		if tcs, ok := m["tool_calls"]; ok {
			msg["tool_calls"] = tcs
		}
	}
	u := ExtractUsage(FormatOllama, in)
	return map[string]any{
		"id":      fmt.Sprintf("chatcmpl-%d", time.Now().UnixNano()),
		"object":  "chat.completion",
		"created": time.Now().Unix(),
		"model":   asString(in["model"]),
		"choices": []any{
			map[string]any{"index": 0, "message": msg, "finish_reason": "stop"},
		},
		"usage": usageToOpenAI(u),
	}
}

// --- Response Converters (OpenAI Pivot -> Client) ---

func openaiRespToClaude(in map[string]any) map[string]any {
	var blocks []any
	stopReason := "end_turn"
	if choices, ok := in["choices"].([]any); ok && len(choices) > 0 {
		if c0, ok := choices[0].(map[string]any); ok {
			switch asString(c0["finish_reason"]) {
			case "length":
				stopReason = "max_tokens"
			case "tool_calls":
				stopReason = "tool_use"
			}
			if msg, ok := c0["message"].(map[string]any); ok {
				if think := asString(msg["reasoning_content"]); think != "" {
					blocks = append(blocks, map[string]any{"type": "thinking", "thinking": think})
				}
				if txt := extractTextOrBlocks(msg["content"]); txt != "" {
					blocks = append(blocks, map[string]any{"type": "text", "text": txt})
				}
				if tcs, ok := msg["tool_calls"].([]any); ok {
					for _, rtc := range tcs {
						tc, ok := rtc.(map[string]any)
						if !ok {
							continue
						}
						fn, _ := tc["function"].(map[string]any)
						var inputObj any = map[string]any{}
						if argStr := asString(fn["arguments"]); argStr != "" {
							_ = json.Unmarshal([]byte(argStr), &inputObj)
						}
						blocks = append(blocks, map[string]any{
							"type":  "tool_use",
							"id":    asString(tc["id"]),
							"name":  asString(fn["name"]),
							"input": inputObj,
						})
					}
				}
			}
		}
	}
	if len(blocks) == 0 {
		blocks = append(blocks, map[string]any{"type": "text", "text": ""})
	}
	u := ExtractUsage(FormatOpenAI, in)
	return map[string]any{
		"id":          fallbackID(asString(in["id"]), "msg"),
		"type":        "message",
		"role":        "assistant",
		"model":       asString(in["model"]),
		"content":     blocks,
		"stop_reason": stopReason,
		"usage": map[string]any{
			"input_tokens":            u.PromptTokens,
			"output_tokens":           u.CompletionTokens,
			"cache_read_input_tokens": u.CachedTokens,
		},
	}
}

func openaiRespToGemini(in map[string]any) map[string]any {
	var parts []any
	if choices, ok := in["choices"].([]any); ok && len(choices) > 0 {
		if c0, ok := choices[0].(map[string]any); ok {
			if msg, ok := c0["message"].(map[string]any); ok {
				if txt := extractTextOrBlocks(msg["content"]); txt != "" {
					parts = append(parts, map[string]any{"text": txt})
				}
				if tcs, ok := msg["tool_calls"].([]any); ok {
					for _, rtc := range tcs {
						tc, ok := rtc.(map[string]any)
						if !ok {
							continue
						}
						fn, _ := tc["function"].(map[string]any)
						var argsObj any = map[string]any{}
						if argStr := asString(fn["arguments"]); argStr != "" {
							_ = json.Unmarshal([]byte(argStr), &argsObj)
						}
						parts = append(parts, map[string]any{
							"functionCall": map[string]any{
								"name": asString(fn["name"]),
								"args": argsObj,
							},
						})
					}
				}
			}
		}
	}
	u := ExtractUsage(FormatOpenAI, in)
	return map[string]any{
		"candidates": []any{
			map[string]any{
				"index":        0,
				"finishReason": "STOP",
				"content":      map[string]any{"role": "model", "parts": parts},
			},
		},
		"usageMetadata": map[string]any{
			"promptTokenCount":        u.PromptTokens,
			"candidatesTokenCount":    u.CompletionTokens,
			"cachedContentTokenCount": u.CachedTokens,
			"totalTokenCount":         u.PromptTokens + u.CompletionTokens,
		},
		"modelVersion": asString(in["model"]),
	}
}

func openaiRespToResponses(in map[string]any) map[string]any {
	text := ExtractTextFromResponse(FormatOpenAI, in)
	var outputs []any
	if text != "" {
		outputs = append(outputs, map[string]any{
			"id":     fmt.Sprintf("msg_%d", time.Now().UnixNano()),
			"type":   "message",
			"status": "completed",
			"role":   "assistant",
			"content": []any{
				map[string]any{"type": "output_text", "text": text},
			},
		})
	}
	if choices, ok := in["choices"].([]any); ok && len(choices) > 0 {
		if c0, ok := choices[0].(map[string]any); ok {
			if msg, ok := c0["message"].(map[string]any); ok {
				if tcs, ok := msg["tool_calls"].([]any); ok {
					for _, rtc := range tcs {
						tc, ok := rtc.(map[string]any)
						if !ok {
							continue
						}
						fn, _ := tc["function"].(map[string]any)
						outputs = append(outputs, map[string]any{
							"type":      "function_call",
							"call_id":   asString(tc["id"]),
							"name":      asString(fn["name"]),
							"arguments": asString(fn["arguments"]),
						})
					}
				}
			}
		}
	}
	u := ExtractUsage(FormatOpenAI, in)
	return map[string]any{
		"id":          fallbackID(asString(in["id"]), "resp"),
		"object":      "response",
		"created_at":  time.Now().Unix(),
		"status":      "completed",
		"model":       asString(in["model"]),
		"output":      outputs,
		"output_text": text,
		"usage": map[string]any{
			"input_tokens":  u.PromptTokens,
			"output_tokens": u.CompletionTokens,
			"total_tokens":  u.PromptTokens + u.CompletionTokens,
		},
	}
}

func openaiRespToOllama(in map[string]any) map[string]any {
	text := ExtractTextFromResponse(FormatOpenAI, in)
	u := ExtractUsage(FormatOpenAI, in)
	return map[string]any{
		"model":             asString(in["model"]),
		"created_at":        time.Now().UTC().Format(time.RFC3339Nano),
		"message":           map[string]any{"role": "assistant", "content": text},
		"done":              true,
		"prompt_eval_count": u.PromptTokens,
		"eval_count":        u.CompletionTokens,
	}
}

// --- Shared Helpers ---

// ExtractUsage parses prompt, completion, and cached tokens from any supported response JSON.
func ExtractUsage(format string, payload map[string]any) Usage {
	if payload == nil {
		return Usage{}
	}
	switch format {
	case FormatGemini:
		if um, ok := payload["usageMetadata"].(map[string]any); ok {
			return Usage{
				PromptTokens:     asInt64(um["promptTokenCount"]),
				CompletionTokens: asInt64(um["candidatesTokenCount"]),
				CachedTokens:     asInt64(um["cachedContentTokenCount"]),
			}
		}
	case FormatOllama:
		return Usage{
			PromptTokens:     asInt64(payload["prompt_eval_count"]),
			CompletionTokens: asInt64(payload["eval_count"]),
		}
	}
	if u, ok := payload["usage"].(map[string]any); ok {
		pt := asInt64(u["prompt_tokens"])
		if pt == 0 {
			pt = asInt64(u["input_tokens"])
		}
		ct := asInt64(u["completion_tokens"])
		if ct == 0 {
			ct = asInt64(u["output_tokens"])
		}
		cached := asInt64(u["cached_tokens"])
		if cached == 0 {
			cached = asInt64(u["cache_read_input_tokens"])
		}
		if cached == 0 {
			if details, ok := u["prompt_tokens_details"].(map[string]any); ok {
				cached = asInt64(details["cached_tokens"])
			}
		}
		return Usage{PromptTokens: pt, CompletionTokens: ct, CachedTokens: cached}
	}
	return Usage{}
}

// ExtractTextFromResponse extracts assistant text from a non-streaming completion in any format.
func ExtractTextFromResponse(format string, payload map[string]any) string {
	if payload == nil {
		return ""
	}
	if choices, ok := payload["choices"].([]any); ok && len(choices) > 0 {
		if c0, ok := choices[0].(map[string]any); ok {
			if msg, ok := c0["message"].(map[string]any); ok {
				return extractTextOrBlocks(msg["content"])
			}
		}
	}
	if content, ok := payload["content"].([]any); ok {
		return extractTextOrBlocks(content)
	}
	if cands, ok := payload["candidates"].([]any); ok && len(cands) > 0 {
		if c0, ok := cands[0].(map[string]any); ok {
			if c, ok := c0["content"].(map[string]any); ok {
				if parts, ok := c["parts"].([]any); ok {
					return joinGeminiPartsText(parts)
				}
			}
		}
	}
	if ot := asString(payload["output_text"]); ot != "" {
		return ot
	}
	if outArr, ok := payload["output"].([]any); ok {
		var sb strings.Builder
		for _, ro := range outArr {
			if o, ok := ro.(map[string]any); ok {
				if c, ok := o["content"].([]any); ok {
					sb.WriteString(extractTextOrBlocks(c))
				}
			}
		}
		return sb.String()
	}
	if msg, ok := payload["message"].(map[string]any); ok {
		return asString(msg["content"])
	}
	return ""
}

// IsEmptyResponse returns true when a 2xx completion contains zero text, thinking, or tool calls.
func IsEmptyResponse(format string, payload map[string]any) bool {
	if strings.TrimSpace(ExtractTextFromResponse(format, payload)) != "" {
		return false
	}
	if choices, ok := payload["choices"].([]any); ok && len(choices) > 0 {
		if c0, ok := choices[0].(map[string]any); ok {
			if msg, ok := c0["message"].(map[string]any); ok {
				if tcs, ok := msg["tool_calls"].([]any); ok && len(tcs) > 0 {
					return false
				}
				if strings.TrimSpace(asString(msg["reasoning_content"])) != "" {
					return false
				}
			}
		}
	}
	if blocks, ok := payload["content"].([]any); ok {
		for _, rb := range blocks {
			if b, ok := rb.(map[string]any); ok {
				if asString(b["type"]) == "tool_use" || strings.TrimSpace(asString(b["thinking"])) != "" {
					return false
				}
			}
		}
	}
	return true
}

func extractTextOrBlocks(v any) string {
	switch c := v.(type) {
	case string:
		return c
	case []any:
		var parts []string
		for _, item := range c {
			switch b := item.(type) {
			case string:
				parts = append(parts, b)
			case map[string]any:
				if t := asString(b["text"]); t != "" {
					parts = append(parts, t)
				} else if t := asString(b["input_text"]); t != "" {
					parts = append(parts, t)
				}
			}
		}
		return strings.Join(parts, "\n")
	default:
		return ""
	}
}

func joinGeminiPartsText(parts []any) string {
	var sb strings.Builder
	for _, rp := range parts {
		if p, ok := rp.(map[string]any); ok && !asBool(p["thought"]) {
			sb.WriteString(asString(p["text"]))
		}
	}
	return sb.String()
}

func parseDataURI(uri string) (mediaType, data string) {
	mediaType = "image/png"
	rest := strings.TrimPrefix(uri, "data:")
	parts := strings.SplitN(rest, ",", 2)
	if len(parts) == 2 {
		meta := parts[0]
		data = parts[1]
		if semi := strings.IndexByte(meta, ';'); semi > 0 {
			mediaType = meta[:semi]
		} else if meta != "" {
			mediaType = meta
		}
	}
	return mediaType, data
}

func copyIfPresent(src, dst map[string]any, keys ...string) {
	for _, k := range keys {
		if v, ok := src[k]; ok {
			dst[k] = v
		}
	}
}

func budgetToEffort(budget int64) string {
	switch {
	case budget >= 16000:
		return "high"
	case budget >= 4000:
		return "medium"
	default:
		return "low"
	}
}

func effortToBudget(effort string) int64 {
	switch strings.ToLower(strings.TrimSpace(effort)) {
	case "high":
		return 16000
	case "medium":
		return 8000
	default:
		return 2048
	}
}

func mapClaudeStopReason(r string) string {
	switch r {
	case "max_tokens":
		return "length"
	case "tool_use":
		return "tool_calls"
	default:
		return "stop"
	}
}

func mapGeminiFinishReason(r string) string {
	switch strings.ToUpper(r) {
	case "MAX_TOKENS":
		return "length"
	case "SAFETY":
		return "content_filter"
	default:
		return "stop"
	}
}

func fallbackID(id, prefix string) string {
	if strings.TrimSpace(id) != "" {
		return id
	}
	return fmt.Sprintf("%s_%d", prefix, time.Now().UnixNano())
}

func usageToOpenAI(u Usage) map[string]any {
	out := map[string]any{
		"prompt_tokens":     u.PromptTokens,
		"completion_tokens": u.CompletionTokens,
		"total_tokens":      u.PromptTokens + u.CompletionTokens,
	}
	if u.CachedTokens > 0 {
		out["prompt_tokens_details"] = map[string]any{"cached_tokens": u.CachedTokens}
	}
	return out
}
