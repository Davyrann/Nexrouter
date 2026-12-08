package httpapi

import (
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"nexroute/internal/auth"
	"nexroute/internal/catalog"
	"nexroute/internal/router"
	"nexroute/internal/storage"
	"nexroute/internal/translator"
)

func (s *Server) gateV1Request(w http.ResponseWriter, r *http.Request, requestedModel string) (string, bool) {
	settings, err := s.db.GetSettings()
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "Gateway settings unavailable", "unavailable")
		return "", false
	}

	rawKey := auth.ExtractAPIKey(r)
	if rawKey == "" && !settings.RequireAPIKey {
		return "", true
	}

	resolvedProvider := ""
	if requestedModel != "" {
		if res, err := catalog.NewResolver(s.db).Resolve(requestedModel); err == nil && res != nil && !res.IsCombo {
			resolvedProvider = res.Provider
		}
	}

	vr := s.keyMgr.ValidateAPIKey(rawKey, requestedModel, resolvedProvider, clientIPFromCtx(r))
	if !vr.Valid {
		status := vr.HTTPStatus
		if status == 0 {
			status = http.StatusUnauthorized
		}
		writeError(w, status, vr.Message, vr.Code)
		return "", false
	}
	return rawKey, true
}

func (s *Server) dispatchChat(w http.ResponseWriter, r *http.Request, sourceFormat string, isDashboard bool) {
	var body map[string]any
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON body", "bad_request")
		return
	}

	modelStr, _ := body["model"].(string)
	rawKey := ""
	if !isDashboard {
		var ok bool
		rawKey, ok = s.gateV1Request(w, r, modelStr)
		if !ok {
			return
		}
	}

	_ = s.engine.HandleChat(r.Context(), router.ChatRequest{
		Endpoint:     r.URL.Path,
		SourceFormat: sourceFormat,
		Headers:      r.Header,
		Body:         body,
		APIKey:       rawKey,
		ClientIP:     clientIPFromCtx(r),
		IsDashboard:  isDashboard,
	}, w)
}

func (s *Server) handleV1ChatCompletions(w http.ResponseWriter, r *http.Request) {
	s.dispatchChat(w, r, translator.FormatOpenAI, false)
}

func (s *Server) handleV1Messages(w http.ResponseWriter, r *http.Request) {
	s.dispatchChat(w, r, translator.FormatClaude, false)
}

func (s *Server) handleV1Responses(w http.ResponseWriter, r *http.Request) {
	s.dispatchChat(w, r, translator.FormatOpenAIResponses, false)
}

func (s *Server) handleV1OllamaChat(w http.ResponseWriter, r *http.Request) {
	s.dispatchChat(w, r, translator.FormatOllama, false)
}

func (s *Server) handleDashboardChat(w http.ResponseWriter, r *http.Request) {
	s.dispatchChat(w, r, translator.FormatOpenAI, true)
}

func (s *Server) handleV1CountTokens(w http.ResponseWriter, r *http.Request) {
	var body map[string]any
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON body", "bad_request")
		return
	}
	modelStr, _ := body["model"].(string)
	if _, ok := s.gateV1Request(w, r, modelStr); !ok {
		return
	}
	n := s.engine.CountTokens(body)
	writeJSON(w, http.StatusOK, map[string]any{
		"input_tokens": n,
	})
}

func (s *Server) handleV1Embeddings(w http.ResponseWriter, r *http.Request) {
	var body map[string]any
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON body", "bad_request")
		return
	}
	modelStr, _ := body["model"].(string)
	rawKey, ok := s.gateV1Request(w, r, modelStr)
	if !ok {
		return
	}
	_ = s.engine.HandleEmbeddings(r.Context(), router.ChatRequest{
		Endpoint: r.URL.Path,
		Headers:  r.Header,
		Body:     body,
		APIKey:   rawKey,
		ClientIP: clientIPFromCtx(r),
	}, w)
}

type modelEntry struct {
	ID       string
	OwnedBy  string
	Provider string
}

func (s *Server) collectVisibleModels(rawKey string) []modelEntry {
	disabledMap, _ := s.db.GetDisabledModels()
	isDisabled := func(provider, model string) bool {
		for _, m := range disabledMap[provider] {
			if strings.EqualFold(m, model) {
				return true
			}
		}
		return false
	}

	seen := map[string]bool{}
	entries := make([]modelEntry, 0, 128)
	add := func(id, owner, provider string) {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			return
		}
		seen[id] = true
		entries = append(entries, modelEntry{ID: id, OwnedBy: owner, Provider: provider})
	}

	// 1. Built-in catalog models.
	for _, m := range catalog.AllDefaultModels(disabledMap) {
		if m.Disabled {
			continue
		}
		add(m.ID, m.Provider, m.Provider)
	}

	// 2. Custom models per provider.
	if customMap, err := s.db.GetCustomModels(); err == nil {
		for prov, models := range customMap {
			for _, m := range models {
				if isDisabled(prov, m) {
					continue
				}
				add(prov+"/"+m, prov, prov)
			}
		}
	}

	// 3. Custom OpenAI/Anthropic-compatible provider nodes.
	if nodes, err := s.db.ListProviderNodes(""); err == nil {
		for _, n := range nodes {
			for _, m := range n.Models {
				if isDisabled(n.ID, m) {
					continue
				}
				add(n.ID+"/"+m, n.ID, n.ID)
			}
		}
	}

	// 4. Combos.
	if combos, err := s.db.ListCombos(); err == nil {
		for _, c := range combos {
			add(c.Name, "nexroute-combo", "combo")
		}
	}

	// 5. Aliases.
	if aliases, err := s.db.GetModelAliases(); err == nil {
		for alias := range aliases {
			add(alias, "nexroute-alias", "alias")
		}
	}

	// 6. Active studio models.
	if studios, err := s.db.ListStudioModels(); err == nil {
		for _, sm := range studios {
			if sm.IsActive {
				add(sm.Name, "nexroute-studio", "studio")
			}
		}
	}

	// Optional API key model/provider ACL filter.
	if rawKey != "" {
		if keyObj, err := s.db.GetApiKeyByRawKey(rawKey); err == nil && keyObj != nil {
			var acl *storage.ApiKeyACL
			if a, err := s.db.GetApiKeyACL(keyObj.ID); err == nil {
				acl = a
			}
			filtered := make([]modelEntry, 0, len(entries))
			for _, e := range entries {
				if !auth.MatchAllowedModels(keyObj.AllowedModels, e.ID) {
					continue
				}
				if acl != nil {
					if len(acl.DeniedModels) > 0 && auth.MatchAllowedModels(strings.Join(acl.DeniedModels, ","), e.ID) {
						continue
					}
					if len(acl.AllowedProviders) > 0 && e.Provider != "combo" && e.Provider != "alias" && e.Provider != "studio" {
						if !auth.MatchAllowedModels(strings.Join(acl.AllowedProviders, ","), e.Provider) {
							continue
						}
					}
				}
				filtered = append(filtered, e)
			}
			entries = filtered
		}
	}

	sort.Slice(entries, func(i, j int) bool { return entries[i].ID < entries[j].ID })
	return entries
}

func (s *Server) handleV1Models(w http.ResponseWriter, r *http.Request) {
	rawKey, ok := s.gateV1Request(w, r, "")
	if !ok {
		return
	}
	entries := s.collectVisibleModels(rawKey)
	created := time.Now().Unix()
	data := make([]map[string]any, 0, len(entries))
	for _, e := range entries {
		data = append(data, map[string]any{
			"id":       e.ID,
			"object":   "model",
			"created":  created,
			"owned_by": e.OwnedBy,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"object": "list",
		"data":   data,
	})
}

func (s *Server) handleV1BetaModels(w http.ResponseWriter, r *http.Request) {
	rawKey, ok := s.gateV1Request(w, r, "")
	if !ok {
		return
	}
	entries := s.collectVisibleModels(rawKey)
	models := make([]map[string]any, 0, len(entries))
	for _, e := range entries {
		models = append(models, map[string]any{
			"name":                       "models/" + e.ID,
			"displayName":                e.ID,
			"supportedGenerationMethods": []string{"generateContent", "streamGenerateContent"},
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"models": models})
}

func (s *Server) handleV1BetaGenerate(w http.ResponseWriter, r *http.Request) {
	// URL pattern: /v1beta/models/{model}:generateContent or :streamGenerateContent
	wildcard := strings.TrimPrefix(chi.URLParam(r, "*"), "/")
	modelName := wildcard
	isStream := false
	if idx := strings.LastIndex(wildcard, ":"); idx >= 0 {
		modelName = wildcard[:idx]
		action := strings.ToLower(wildcard[idx+1:])
		if strings.Contains(action, "stream") {
			isStream = true
		}
	}
	modelName = strings.TrimSpace(modelName)
	if modelName == "" {
		writeError(w, http.StatusBadRequest, "Missing Gemini model name in path", "bad_request")
		return
	}

	var body map[string]any
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON body", "bad_request")
		return
	}
	if _, exists := body["model"]; !exists || body["model"] == "" {
		body["model"] = modelName
	}
	if isStream || strings.EqualFold(r.URL.Query().Get("alt"), "sse") {
		body["stream"] = true
	}

	rawKey, ok := s.gateV1Request(w, r, modelName)
	if !ok {
		return
	}

	_ = s.engine.HandleChat(r.Context(), router.ChatRequest{
		Endpoint:     r.URL.Path,
		SourceFormat: translator.FormatGemini,
		Headers:      r.Header,
		Body:         body,
		APIKey:       rawKey,
		ClientIP:     clientIPFromCtx(r),
	}, w)
}
