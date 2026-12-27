package router

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"nexroute/internal/storage"
	"nexroute/internal/translator"
)

const (
	chatGPTPlanScope    = "chatgpt.tokens.use.direct"
	chatGPTResponsesURL = "https://api.openai.com/v1/responses"
)

var chatGPTOmitFields = []string{
	"background", "conversation", "max_output_tokens", "max_tokens", "max_completion_tokens",
	"max_tool_calls", "metadata", "moderation", "multi_agent", "prompt",
	"prompt_cache_retention", "safety_identifier", "temperature", "top_logprobs",
	"top_p", "truncation", "user", "previous_response_id",
}

func HasChatGPTPlanScope(psd map[string]any) bool {
	if psd == nil {
		return false
	}
	switch v := psd["scopes"].(type) {
	case []string:
		for _, s := range v {
			if s == chatGPTPlanScope {
				return true
			}
		}
	case []any:
		for _, item := range v {
			if s, ok := item.(string); ok && s == chatGPTPlanScope {
				return true
			}
		}
	case string:
		for _, s := range strings.Fields(v) {
			if s == chatGPTPlanScope {
				return true
			}
		}
	}
	return false
}

func sanitizeChatGPTTools(raw any, depth int) ([]map[string]any, error) {
	if depth > 5 {
		return nil, errors.New("invalid ChatGPT tools: nesting depth exceeded")
	}
	arr, ok := raw.([]any)
	if !ok {
		if typed, ok2 := raw.([]map[string]any); ok2 {
			arr = make([]any, len(typed))
			for i, t := range typed {
				arr[i] = t
			}
		} else {
			return nil, errors.New("invalid ChatGPT tools")
		}
	}
	out := make([]map[string]any, 0, len(arr))
	for _, item := range arr {
		m, ok := item.(map[string]any)
		if !ok || m == nil {
			return nil, errors.New("invalid ChatGPT tools")
		}
		tp := strAny(m["type"])
		if tp == "namespace" {
			nested, err := sanitizeChatGPTTools(m["tools"], depth+1)
			if err != nil {
				return nil, err
			}
			out = append(out, nested...)
			continue
		}
		switch tp {
		case "web_search", "web_search_preview", "function", "custom":
			out = append(out, translator.DeepCopyMap(m))
		}
	}
	return out, nil
}

// PrepareChatGPTRequest transforms a Responses API body for the ChatGPT plan endpoint.
func PrepareChatGPTRequest(model string, source map[string]any) (map[string]any, error) {
	body := translator.DeepCopyMap(source)
	if body == nil {
		body = map[string]any{}
	}
	body["model"] = model
	body["store"] = false
	body["stream"] = true

	for k := range body {
		if strings.HasPrefix(k, "_") {
			delete(body, k)
		}
	}
	for _, k := range chatGPTOmitFields {
		delete(body, k)
	}

	var inputItems []any
	switch v := body["input"].(type) {
	case string:
		inputItems = []any{map[string]any{"role": "user", "content": v}}
	case []any:
		inputItems = make([]any, 0, len(v))
		for _, rawItem := range v {
			m, ok := rawItem.(map[string]any)
			if !ok || m == nil {
				inputItems = append(inputItems, rawItem)
				continue
			}
			item := translator.DeepCopyMap(m)
			if strAny(item["type"]) == "additional_tools" && item["tools"] != nil {
				if sanitized, err := sanitizeChatGPTTools(item["tools"], 0); err == nil {
					item["tools"] = sanitized
				} else {
					return nil, err
				}
			}
			if strings.EqualFold(strAny(item["role"]), "system") {
				item["role"] = "developer"
			}
			inputItems = append(inputItems, item)
		}
	default:
		inputItems = []any{}
	}

	if rawTools, hasTools := body["tools"]; hasTools && rawTools != nil {
		supported, err := sanitizeChatGPTTools(rawTools, 0)
		if err != nil {
			return nil, err
		}
		hosted := make([]map[string]any, 0, len(supported))
		clientTools := make([]map[string]any, 0, len(supported))
		for _, t := range supported {
			tp := strAny(t["type"])
			if tp == "function" || tp == "custom" {
				clientTools = append(clientTools, t)
			} else {
				hosted = append(hosted, t)
			}
		}
		body["tools"] = hosted
		if len(clientTools) > 0 {
			addTools := map[string]any{
				"type":  "additional_tools",
				"role":  "developer",
				"tools": clientTools,
			}
			inputItems = append([]any{addTools}, inputItems...)
		}
	}

	body["input"] = inputItems
	return body, nil
}

func (e *Engine) executeChatGPT(
	ctx context.Context,
	conn *storage.ProviderConnection,
	responsesBody map[string]any,
	model string,
	settings storage.Settings,
) (*http.Response, string, string, error) {
	if conn == nil || !HasChatGPTPlanScope(conn.ProviderSpecificData) {
		return newJSONErrorResponse(
			http.StatusForbidden,
			"ChatGPT plan usage has not been authorized. Sign in again and allow plan usage.",
			"permission_error",
		), translator.FormatOpenAIResponses, chatGPTResponsesURL, nil
	}

	e.ensureFreshOAuthToken(ctx, conn)
	token := firstNonEmptyStr(conn.AccessToken, conn.APIKey)
	if token == "" {
		return newJSONErrorResponse(http.StatusUnauthorized, "ChatGPT access token missing", "authentication_error"), translator.FormatOpenAIResponses, chatGPTResponsesURL, nil
	}

	payload, err := PrepareChatGPTRequest(model, responsesBody)
	if err != nil {
		return newJSONErrorResponse(
			http.StatusBadRequest,
			"This request contains unsupported ChatGPT input or tools. Check the ChatGPT preview limitations.",
			"invalid_request_error",
		), translator.FormatOpenAIResponses, chatGPTResponsesURL, nil
	}

	targetURL := chatGPTResponsesURL
	if strings.TrimSpace(conn.BaseURL) != "" {
		targetURL = strings.TrimSpace(conn.BaseURL)
	}
	b, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, bytes.NewReader(b))
	if err != nil {
		return nil, translator.FormatOpenAIResponses, targetURL, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("User-Agent", "XRouter")

	proxyURL, noProxy := e.resolveProxyURL(conn, settings)
	client, err := buildHTTPClient(proxyURL, noProxy, 0)
	if err != nil {
		return nil, translator.FormatOpenAIResponses, targetURL, err
	}
	resp, err := client.Do(req)
	return resp, translator.FormatOpenAIResponses, targetURL, err
}
