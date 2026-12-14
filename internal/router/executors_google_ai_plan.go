package router

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"nexroute/internal/catalog"
	"nexroute/internal/storage"
	"nexroute/internal/translator"
)

const (
	gaipEndpoint           = "https://generativelanguage.googleapis.com/v1beta/interactions:createPerUserQuota"
	gaipUserAgent          = "opencode/2.5.1"
	gaipSkipThoughtSig     = "skip_thought_signature_validator"
	gaipPackedSigPrefix    = "gaip1:"
)

var gaipPlaceholderSigs = map[string]bool{
	"skip_thought_signature_validator": true,
}

func gaipIsRealSig(sig string) bool {
	return sig != "" && !gaipPlaceholderSigs[sig] && !strings.HasPrefix(sig, gaipPackedSigPrefix)
}

func gaipPackSignature(thoughts []string, own string) string {
	if len(thoughts) == 0 && own == "" {
		return gaipSkipThoughtSig
	}
	return gaipPackedSigPrefix + strings.Join(thoughts, ",") + ":" + own
}

func gaipUnpackSignature(sig string) (thoughts []string, own string) {
	if !strings.HasPrefix(sig, gaipPackedSigPrefix) {
		if gaipIsRealSig(sig) {
			return nil, sig
		}
		return nil, ""
	}
	rest := strings.TrimPrefix(sig, gaipPackedSigPrefix)
	parts := strings.SplitN(rest, ":", 2)
	for _, t := range strings.Split(parts[0], ",") {
		if gaipIsRealSig(t) {
			thoughts = append(thoughts, t)
		}
	}
	if len(parts) > 1 && gaipIsRealSig(parts[1]) {
		own = parts[1]
	}
	return thoughts, own
}

func gaipMediaContent(mime string, sourceKey, sourceVal string) map[string]any {
	if mime == "" {
		mime = "application/octet-stream"
	}
	kind := strings.SplitN(mime, "/", 2)[0]
	tp := "document"
	if kind == "image" || kind == "audio" || kind == "video" {
		tp = kind
	}
	return map[string]any{
		"type":      tp,
		"mime_type": mime,
		sourceKey:   sourceVal,
	}
}

func gaipFunctionResultValue(resp any) string {
	cur := resp
	for {
		m, ok := cur.(map[string]any)
		if !ok || len(m) != 1 {
			break
		}
		inner, exists := m["result"]
		if !exists {
			break
		}
		cur = inner
	}
	if s, ok := cur.(string); ok {
		return s
	}
	b, _ := json.Marshal(cur)
	if len(b) == 0 || string(b) == "null" {
		return `""`
	}
	return string(b)
}

func gaipContentsToSteps(contents []any) []map[string]any {
	steps := make([]map[string]any, 0)
	callSeq := 0
	unansweredByName := map[string][]string{}

	for _, rawC := range contents {
		c, ok := rawC.(map[string]any)
		if !ok {
			continue
		}
		parts, _ := c["parts"].([]any)
		role := strAny(c["role"])
		if role == "model" {
			var thoughts []map[string]any
			type restItem struct {
				hasText bool
				text    string
				call    map[string]any
				own     string
			}
			var rest []restItem

			for _, rawP := range parts {
				p, ok := rawP.(map[string]any)
				if !ok {
					continue
				}
				sig := firstNonEmptyStr(strAny(p["thoughtSignature"]), strAny(p["thought_signature"]))
				if fc, ok := p["functionCall"].(map[string]any); ok {
					packed, own := gaipUnpackSignature(sig)
					for _, t := range packed {
						thoughts = append(thoughts, map[string]any{"type": "thought", "signature": t})
					}
					rest = append(rest, restItem{call: fc, own: own})
					continue
				}
				isThought, _ := p["thought"].(bool)
				txt, hasTxt := p["text"].(string)
				if isThought || (!hasTxt && sig != "") {
					if !gaipIsRealSig(sig) {
						continue
					}
					step := map[string]any{"type": "thought", "signature": sig}
					if isThought && txt != "" {
						step["summary"] = []map[string]any{{"type": "text", "text": txt}}
					}
					thoughts = append(thoughts, step)
					continue
				}
				if hasTxt && strings.TrimSpace(txt) != "" {
					rest = append(rest, restItem{hasText: true, text: txt})
				}
			}

			steps = append(steps, thoughts...)
			signed := len(thoughts) > 0
			for _, item := range rest {
				if item.hasText {
					if len(steps) > 0 && steps[len(steps)-1]["type"] == "model_output" {
						if arr, ok := steps[len(steps)-1]["content"].([]map[string]any); ok {
							steps[len(steps)-1]["content"] = append(arr, map[string]any{"type": "text", "text": item.text})
							continue
						}
					}
					steps = append(steps, map[string]any{
						"type":    "model_output",
						"content": []map[string]any{{"type": "text", "text": item.text}},
					})
					continue
				}
				fc := item.call
				id := strAny(fc["id"])
				if id == "" {
					callSeq++
					id = fmt.Sprintf("call_%d", callSeq)
					name := strAny(fc["name"])
					unansweredByName[name] = append(unansweredByName[name], id)
				}
				sig := item.own
				if sig == "" && !signed {
					sig = gaipSkipThoughtSig
				}
				if item.own != "" {
					signed = true
				}
				args := fc["args"]
				if args == nil {
					args = map[string]any{}
				}
				step := map[string]any{
					"type":      "function_call",
					"id":        id,
					"name":      strAny(fc["name"]),
					"arguments": args,
				}
				if sig != "" {
					step["signature"] = sig
				}
				steps = append(steps, step)
			}
			continue
		}

		userContent := make([]map[string]any, 0)
		flushUser := func() {
			if len(userContent) > 0 {
				steps = append(steps, map[string]any{
					"type":    "user_input",
					"content": userContent,
				})
				userContent = make([]map[string]any, 0)
			}
		}

		for _, rawP := range parts {
			p, ok := rawP.(map[string]any)
			if !ok {
				continue
			}
			if fr, ok := p["functionResponse"].(map[string]any); ok {
				flushUser()
				name := strAny(fr["name"])
				callID := strAny(fr["id"])
				if callID == "" {
					if q := unansweredByName[name]; len(q) > 0 {
						callID = q[0]
						unansweredByName[name] = q[1:]
					} else {
						callSeq++
						callID = fmt.Sprintf("call_%d", callSeq)
					}
				}
				steps = append(steps, map[string]any{
					"type":     "function_result",
					"call_id":  callID,
					"name":     name,
					"result":   gaipFunctionResultValue(fr["response"]),
					"is_error": false,
				})
				continue
			}
			inline, _ := p["inlineData"].(map[string]any)
			if inline == nil {
				inline, _ = p["inline_data"].(map[string]any)
			}
			if inline != nil && strAny(inline["data"]) != "" {
				mime := firstNonEmptyStr(strAny(inline["mimeType"]), strAny(inline["mime_type"]))
				userContent = append(userContent, gaipMediaContent(mime, "data", strAny(inline["data"])))
				continue
			}
			file, _ := p["fileData"].(map[string]any)
			if file == nil {
				file, _ = p["file_data"].(map[string]any)
			}
			if file != nil {
				uri := firstNonEmptyStr(strAny(file["fileUri"]), strAny(file["file_uri"]))
				if uri != "" {
					mime := firstNonEmptyStr(strAny(file["mimeType"]), strAny(file["mime_type"]))
					userContent = append(userContent, gaipMediaContent(mime, "uri", uri))
					continue
				}
			}
			if txt, ok := p["text"].(string); ok && strings.TrimSpace(txt) != "" {
				userContent = append(userContent, map[string]any{"type": "text", "text": txt})
			}
		}
		flushUser()
	}
	return steps
}

// GeminiToInteractionsBody converts a Gemini generateContent body to a Gemini Interactions API body.
func GeminiToInteractionsBody(model string, body map[string]any) map[string]any {
	req := body
	if inner, ok := body["request"].(map[string]any); ok && inner != nil {
		req = inner
	}
	var sysParts []string
	if si, ok := req["systemInstruction"].(map[string]any); ok {
		if parts, ok := si["parts"].([]any); ok {
			for _, rawP := range parts {
				if p, ok := rawP.(map[string]any); ok {
					if t, ok := p["text"].(string); ok && t != "" {
						sysParts = append(sysParts, t)
					}
				}
			}
		}
	}
	sysText := strings.Join(sysParts, "\n")

	var tools []map[string]any
	if rawTools, ok := req["tools"].([]any); ok {
		for _, rt := range rawTools {
			tm, ok := rt.(map[string]any)
			if !ok {
				continue
			}
			fdecls, _ := tm["functionDeclarations"].([]any)
			for _, rfd := range fdecls {
				fn, ok := rfd.(map[string]any)
				if !ok {
					continue
				}
				params := fn["parameters"]
				if params == nil {
					params = fn["parametersJsonSchema"]
				}
				if params == nil {
					params = map[string]any{"type": "object", "properties": map[string]any{}}
				}
				tools = append(tools, map[string]any{
					"type":        "function",
					"name":        strAny(fn["name"]),
					"description": strAny(fn["description"]),
					"parameters":  params,
				})
			}
		}
	}

	genCfg := map[string]any{}
	if gc, ok := req["generationConfig"].(map[string]any); ok {
		if tc, ok := gc["thinkingConfig"].(map[string]any); ok {
			if tl := strAny(tc["thinkingLevel"]); tl != "" {
				genCfg["thinking_level"] = strings.ToLower(tl)
				if inc, ok := tc["includeThoughts"].(bool); !ok || inc {
					genCfg["thinking_summaries"] = "auto"
				}
			}
		}
		if v := numAny(gc["maxOutputTokens"]); v > 0 {
			genCfg["max_output_tokens"] = int(v)
		}
		if _, ok := gc["temperature"]; ok {
			genCfg["temperature"] = numAny(gc["temperature"])
		}
		if _, ok := gc["topP"]; ok {
			genCfg["top_p"] = numAny(gc["topP"])
		}
		if ss, ok := gc["stopSequences"].([]any); ok && len(ss) > 0 {
			genCfg["stop_sequences"] = ss
		}
	}

	if len(tools) > 0 {
		if tc, ok := req["toolConfig"].(map[string]any); ok {
			if fcc, ok := tc["functionCallingConfig"].(map[string]any); ok {
				mode := strings.ToLower(strAny(fcc["mode"]))
				if mode == "any" {
					if allowed, ok := fcc["allowedFunctionNames"].([]any); ok && len(allowed) > 0 {
						genCfg["tool_choice"] = map[string]any{
							"allowed_tools": map[string]any{"mode": "any", "tools": allowed},
						}
					} else {
						genCfg["tool_choice"] = "any"
					}
				} else if mode == "none" {
					genCfg["tool_choice"] = "none"
				}
			}
		}
	}

	contents, _ := req["contents"].([]any)
	cleanModel := strings.TrimPrefix(firstNonEmptyStr(model, strAny(body["model"])), "models/")
	out := map[string]any{
		"model":             cleanModel,
		"store":             false,
		"stream":            true,
		"generation_config": genCfg,
		"input":             gaipContentsToSteps(contents),
	}
	if sysText != "" {
		out["system_instruction"] = sysText
	}
	if len(tools) > 0 {
		out["tools"] = tools
	}
	return out
}

type gaipOpenStep struct {
	kind      string // "thought" | "text" | "call"
	signature string
	id        string
	name      string
	args      string
}

// InteractionsToGeminiFolder folds Interactions SSE events into Gemini response chunks.
type InteractionsToGeminiFolder struct {
	Model           string
	ResponseID      string
	Open            map[int]*gaipOpenStep
	Completed       bool
	Err             map[string]any
	Parts           []map[string]any
	PendingThoughts []string
	FinishReason    string
	UsageMetadata   map[string]any
}

func NewInteractionsToGeminiFolder(model string) *InteractionsToGeminiFolder {
	return &InteractionsToGeminiFolder{
		Model:      model,
		ResponseID: fmt.Sprintf("gaip-%d", time.Now().UnixMilli()),
		Open:       map[int]*gaipOpenStep{},
	}
}

func (f *InteractionsToGeminiFolder) chunk(parts []map[string]any, finishReason string, usage map[string]any) map[string]any {
	cand := map[string]any{
		"content": map[string]any{"role": "model", "parts": parts},
		"index":   0,
	}
	if finishReason != "" {
		cand["finishReason"] = finishReason
	}
	out := map[string]any{
		"candidates":   []any{cand},
		"modelVersion": f.Model,
		"responseId":   f.ResponseID,
	}
	if usage != nil {
		out["usageMetadata"] = usage
	}
	return out
}

func (f *InteractionsToGeminiFolder) emitPart(out *[]map[string]any, part map[string]any) {
	f.Parts = append(f.Parts, part)
	*out = append(*out, f.chunk([]map[string]any{part}, "", nil))
}

func (f *InteractionsToGeminiFolder) openStep(idx int, tp string, step map[string]any) *gaipOpenStep {
	var ent *gaipOpenStep
	switch tp {
	case "thought":
		ent = &gaipOpenStep{kind: "thought", signature: strAny(step["signature"])}
	case "model_output":
		ent = &gaipOpenStep{kind: "text"}
	case "function_call":
		argsStr := ""
		if a, ok := step["arguments"].(map[string]any); ok && len(a) > 0 {
			b, _ := json.Marshal(a)
			argsStr = string(b)
		}
		ent = &gaipOpenStep{
			kind:      "call",
			id:        strAny(step["id"]),
			name:      strAny(step["name"]),
			args:      argsStr,
			signature: strAny(step["signature"]),
		}
	}
	if ent != nil {
		f.Open[idx] = ent
	}
	return ent
}

func (f *InteractionsToGeminiFolder) closeStep(idx int, out *[]map[string]any) {
	ent, ok := f.Open[idx]
	if !ok {
		return
	}
	delete(f.Open, idx)
	if ent.kind == "thought" && ent.signature != "" {
		f.PendingThoughts = append(f.PendingThoughts, ent.signature)
	} else if ent.kind == "call" {
		argsObj := map[string]any{}
		if ent.args != "" {
			_ = json.Unmarshal([]byte(ent.args), &argsObj)
		}
		fc := map[string]any{"name": ent.name, "args": argsObj}
		if ent.id != "" {
			fc["id"] = ent.id
		}
		part := map[string]any{
			"functionCall":     fc,
			"thoughtSignature": gaipPackSignature(f.PendingThoughts, ent.signature),
		}
		f.PendingThoughts = nil
		f.emitPart(out, part)
	}
}

func (f *InteractionsToGeminiFolder) Push(ev map[string]any) []map[string]any {
	var out []map[string]any
	if ev == nil {
		return out
	}
	evType := strAny(ev["event_type"])
	idx := -1
	if v, ok := ev["index"].(float64); ok {
		idx = int(v)
	}
	switch evType {
	case "step.start":
		if idx < 0 {
			break
		}
		if _, exists := f.Open[idx]; exists {
			break
		}
		step, _ := ev["step"].(map[string]any)
		if step == nil {
			break
		}
		ent := f.openStep(idx, strAny(step["type"]), step)
		if ent != nil && ent.kind == "thought" {
			if sumArr, ok := step["summary"].([]any); ok {
				for _, rs := range sumArr {
					if sm, ok := rs.(map[string]any); ok {
						if txt := strAny(sm["text"]); txt != "" {
							f.emitPart(&out, map[string]any{"thought": true, "text": txt})
						}
					}
				}
			}
		} else if ent != nil && ent.kind == "text" {
			if cArr, ok := step["content"].([]any); ok {
				for _, rc := range cArr {
					if cm, ok := rc.(map[string]any); ok {
						if txt := strAny(cm["text"]); txt != "" {
							f.emitPart(&out, map[string]any{"text": txt})
						}
					}
				}
			}
		}
	case "step.delta":
		delta, _ := ev["delta"].(map[string]any)
		if idx < 0 || delta == nil {
			break
		}
		dt := strAny(delta["type"])
		ent := f.Open[idx]
		if ent == nil {
			inferred := ""
			switch dt {
			case "text":
				inferred = "model_output"
			case "arguments_delta":
				inferred = "function_call"
			case "thought_summary", "thought_signature":
				inferred = "thought"
			}
			if inferred != "" {
				ent = f.openStep(idx, inferred, map[string]any{})
			}
			if ent == nil {
				break
			}
		}
		switch {
		case dt == "thought_summary" && ent.kind == "thought":
			if cm, ok := delta["content"].(map[string]any); ok {
				if txt, _ := cm["text"].(string); txt != "" {
					f.emitPart(&out, map[string]any{"thought": true, "text": txt})
				}
			}
		case dt == "thought_signature" && ent.kind != "text":
			if sig := strAny(delta["signature"]); sig != "" {
				ent.signature = sig
			}
		case dt == "text" && ent.kind == "text":
			if txt, _ := delta["text"].(string); txt != "" {
				f.emitPart(&out, map[string]any{"text": txt})
			}
		case dt == "arguments_delta" && ent.kind == "call":
			if args, _ := delta["arguments"].(string); args != "" {
				ent.args += args
			}
		}
	case "step.stop":
		if idx >= 0 {
			f.closeStep(idx, &out)
		}
	case "interaction.completed":
		for i := 0; len(f.Open) > 0 && i < 1024; i++ {
			if _, ok := f.Open[i]; ok {
				f.closeStep(i, &out)
			}
		}
		for k := range f.Open {
			f.closeStep(k, &out)
		}
		inter, _ := ev["interaction"].(map[string]any)
		status := strAny(inter["status"])
		fr := ""
		switch status {
		case "completed", "requires_action":
			fr = "STOP"
		case "incomplete":
			fr = "MAX_TOKENS"
		}
		if fr == "" {
			errMap, _ := inter["error"].(map[string]any)
			msg := ""
			if errMap != nil {
				msg = strAny(errMap["message"])
			}
			if msg == "" {
				msg = fmt.Sprintf("Google AI plan interaction ended with status %q", status)
			}
			f.Err = map[string]any{"code": 502, "message": msg}
			break
		}
		for _, sig := range f.PendingThoughts {
			f.emitPart(&out, map[string]any{"thoughtSignature": sig})
		}
		f.PendingThoughts = nil
		usage, _ := inter["usage"].(map[string]any)
		f.FinishReason = fr
		f.UsageMetadata = map[string]any{
			"promptTokenCount":        int(numAny(usage["total_input_tokens"])),
			"cachedContentTokenCount": int(numAny(usage["total_cached_tokens"])),
			"candidatesTokenCount":    int(numAny(usage["total_output_tokens"])),
			"thoughtsTokenCount":      int(numAny(usage["total_thought_tokens"])),
			"totalTokenCount":         int(numAny(usage["total_tokens"])),
		}
		out = append(out, f.chunk([]map[string]any{}, fr, f.UsageMetadata))
		f.Completed = true
	case "error":
		for k := range f.Open {
			f.closeStep(k, &out)
		}
		if em, ok := ev["error"].(map[string]any); ok {
			f.Err = em
		} else {
			f.Err = map[string]any{"code": 502, "message": "Google AI plan stream error"}
		}
	}
	return out
}

func (f *InteractionsToGeminiFolder) ToJSON() map[string]any {
	merged := make([]map[string]any, 0, len(f.Parts))
	for _, p := range f.Parts {
		txt, isTxt := p["text"].(string)
		_, hasFC := p["functionCall"]
		_, hasTS := p["thoughtSignature"]
		if isTxt && !hasFC && !hasTS && len(merged) > 0 {
			last := merged[len(merged)-1]
			_, lastTxt := last["text"].(string)
			_, lastFC := last["functionCall"]
			_, lastTS := last["thoughtSignature"]
			pTh, _ := p["thought"].(bool)
			lTh, _ := last["thought"].(bool)
			if lastTxt && !lastFC && !lastTS && pTh == lTh {
				last["text"] = strAny(last["text"]) + txt
				continue
			}
		}
		cp := make(map[string]any, len(p))
		for k, v := range p {
			cp[k] = v
		}
		merged = append(merged, cp)
	}
	fr := f.FinishReason
	if fr == "" {
		fr = "STOP"
	}
	return f.chunk(merged, fr, f.UsageMetadata)
}

func (e *Engine) executeGoogleAIPlan(
	ctx context.Context,
	res *catalog.Resolution,
	conn *storage.ProviderConnection,
	translatedReq map[string]any,
	stream bool,
	settings storage.Settings,
) (*http.Response, string, string, error) {
	e.ensureFreshOAuthToken(ctx, conn)
	token := strings.TrimSpace(conn.AccessToken)
	if token == "" {
		return newJSONErrorResponse(http.StatusUnauthorized, "Google AI Ultra plan OAuth token missing", "authentication_error"), translator.FormatGemini, gaipEndpoint, nil
	}

	proxyURL, noProxy := e.resolveProxyURL(conn, settings)
	client, err := buildHTTPClient(proxyURL, noProxy, 0)
	if err != nil {
		return nil, translator.FormatGemini, gaipEndpoint, err
	}

	bodyMap := GeminiToInteractionsBody(res.Model, translatedReq)
	bodyBytes, _ := json.Marshal(bodyMap)

	doCall := func(tok string) (*http.Response, error) {
		req, rErr := http.NewRequestWithContext(ctx, http.MethodPost, gaipEndpoint, bytes.NewReader(bodyBytes))
		if rErr != nil {
			return nil, rErr
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "text/event-stream")
		req.Header.Set("User-Agent", gaipUserAgent)
		// Billing fence: plan bearer only.
		req.Header.Set("Authorization", "Bearer "+tok)
		return client.Do(req)
	}

	delays := []time.Duration{2 * time.Second, 4 * time.Second, 8 * time.Second, 15 * time.Second}
	var resp *http.Response
	for attempt := 0; attempt <= len(delays); attempt++ {
		resp, err = doCall(token)
		if err != nil {
			return nil, translator.FormatGemini, gaipEndpoint, err
		}
		if resp.StatusCode == http.StatusUnauthorized && attempt == 0 && conn.RefreshToken != "" {
			_ = resp.Body.Close()
			if _, rErr := e.refreshOAuthConnection(ctx, conn, 24*time.Hour); rErr == nil && strings.TrimSpace(conn.AccessToken) != "" {
				token = strings.TrimSpace(conn.AccessToken)
				continue
			}
			return newJSONErrorResponse(http.StatusUnauthorized, "Google AI Ultra plan token expired", "authentication_error"), translator.FormatGemini, gaipEndpoint, nil
		}
		if resp.StatusCode == http.StatusForbidden && attempt < len(delays) {
			peek, _ := io.ReadAll(io.LimitReader(resp.Body, 16*1024))
			if strings.Contains(strings.ToLower(string(peek)), "propagation of the new permission") {
				_ = resp.Body.Close()
				select {
				case <-time.After(delays[attempt]):
					continue
				case <-ctx.Done():
					return nil, translator.FormatGemini, gaipEndpoint, ctx.Err()
				}
			}
			resp.Body = io.NopCloser(bytes.NewReader(peek))
		}
		break
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return resp, translator.FormatGemini, gaipEndpoint, nil
	}

	if !stream {
		defer resp.Body.Close()
		folder := NewInteractionsToGeminiFolder(res.Model)
		sc := bufio.NewScanner(resp.Body)
		sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
		for sc.Scan() {
			line := strings.TrimSpace(strings.TrimRight(sc.Text(), "\r"))
			if !strings.HasPrefix(line, "data:") {
				continue
			}
			d := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
			if d == "" || d == "[DONE]" {
				continue
			}
			var ev map[string]any
			if json.Unmarshal([]byte(d), &ev) == nil {
				folder.Push(ev)
				if folder.Err != nil {
					return newJSONErrorResponse(http.StatusBadGateway, strAny(folder.Err["message"]), "api_error"), translator.FormatGemini, gaipEndpoint, nil
				}
			}
		}
		if !folder.Completed {
			return newJSONErrorResponse(http.StatusBadGateway, "Google AI plan stream ended before interaction completed", "api_error"), translator.FormatGemini, gaipEndpoint, nil
		}
		outBytes, _ := json.Marshal(folder.ToJSON())
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(bytes.NewReader(outBytes)),
		}, translator.FormatGemini, gaipEndpoint, nil
	}

	sseResp := newSSEPipeResponse(func(emit func(string) error) {
		defer resp.Body.Close()
		folder := NewInteractionsToGeminiFolder(res.Model)
		sc := bufio.NewScanner(resp.Body)
		sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
		for sc.Scan() {
			line := strings.TrimSpace(strings.TrimRight(sc.Text(), "\r"))
			if !strings.HasPrefix(line, "data:") {
				continue
			}
			d := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
			if d == "" || d == "[DONE]" {
				continue
			}
			var ev map[string]any
			if json.Unmarshal([]byte(d), &ev) != nil {
				continue
			}
			for _, chunk := range folder.Push(ev) {
				cb, _ := json.Marshal(chunk)
				_ = emit("data: " + string(cb) + "\n\n")
			}
			if folder.Err != nil || folder.Completed {
				break
			}
		}
	})
	return sseResp, translator.FormatGemini, gaipEndpoint, nil
}
