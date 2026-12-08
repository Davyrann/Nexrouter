package httpapi

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"nexroute/internal/catalog"
	"nexroute/internal/storage"
)

type catalogProviderDTO struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	DefaultBaseURL string   `json:"defaultBaseUrl"`
	BaseURL        string   `json:"baseUrl"`
	WireFormat     string   `json:"wireFormat"`
	AuthType       string   `json:"authType"`
	RequiresKey    bool     `json:"requiresKey"`
	Models         []string `json:"models"`
	Description    string   `json:"description"`
}

func catalogToDTO(p catalog.CatalogProvider) catalogProviderDTO {
	models := make([]string, 0, len(p.DefaultModels))
	for _, m := range p.DefaultModels {
		models = append(models, m.ID)
	}
	return catalogProviderDTO{
		ID:             p.ID,
		Name:           p.Name,
		DefaultBaseURL: p.BaseURL,
		BaseURL:        p.BaseURL,
		WireFormat:     p.WireFormat,
		AuthType:       p.AuthType,
		RequiresKey:    !p.NoAuth,
		Models:         models,
		Description:    p.Description,
	}
}

func connectionToDTO(c storage.ProviderConnection) map[string]any {
	v := c.Redacted()
	var cooldownUntil any = nil
	for _, exp := range v.ModelLocks {
		if exp != "" {
			cooldownUntil = exp
			break
		}
	}
	return map[string]any{
		"id":                   v.ID,
		"provider":             v.Provider,
		"authType":             v.AuthType,
		"name":                 v.Name,
		"email":                v.Email,
		"priority":             v.Priority,
		"isActive":             v.IsActive,
		"hasApiKey":            v.HasAPIKey,
		"apiKeyMasked":         v.APIKeyMasked,
		"baseUrl":              v.BaseURL,
		"proxyUrl":             v.ProxyURL,
		"proxyPoolId":          v.ProxyPoolID,
		"testStatus":           v.TestStatus,
		"lastError":            v.LastError,
		"expiresAt":            c.ExpiresAt,
		"cooldownUntil":        cooldownUntil,
		"providerSpecificData": v.ProviderSpecificData,
		"createdAt":            v.CreatedAt,
		"updatedAt":            v.UpdatedAt,
	}
}

func (s *Server) handleListProviders(w http.ResponseWriter, r *http.Request) {
	conns, err := s.db.ListProviderConnections("", false)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}
	connDTOs := make([]map[string]any, 0, len(conns))
	for _, c := range conns {
		connDTOs = append(connDTOs, connectionToDTO(c))
	}

	rawCat := catalog.ListProviders()
	catDTOs := make([]catalogProviderDTO, 0, len(rawCat))
	for _, p := range rawCat {
		catDTOs = append(catDTOs, catalogToDTO(p))
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"connections": connDTOs,
		"catalog":     catDTOs,
	})
}

func (s *Server) handleCreateProvider(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Provider             string         `json:"provider"`
		AuthType             string         `json:"authType"`
		Name                 string         `json:"name"`
		Email                string         `json:"email"`
		Priority             int            `json:"priority"`
		IsActive             *bool          `json:"isActive"`
		APIKey               string         `json:"apiKey"`
		AccessToken          string         `json:"accessToken"`
		RefreshToken         string         `json:"refreshToken"`
		IDToken              string         `json:"idToken"`
		ExpiresAt            string         `json:"expiresAt"`
		TestStatus           string         `json:"testStatus"`
		BaseURL              string         `json:"baseUrl"`
		ProxyURL             string         `json:"proxyUrl"`
		ProxyPoolID          string         `json:"proxyPoolId"`
		ProviderSpecificData map[string]any `json:"providerSpecificData"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload", "bad_request")
		return
	}

	provider := strings.TrimSpace(body.Provider)
	if provider == "" {
		writeError(w, http.StatusBadRequest, "provider is required", "bad_request")
		return
	}
	if canonical := catalog.ResolveProviderID(provider); canonical != "" {
		provider = canonical
	}
	name := strings.TrimSpace(body.Name)
	if name == "" {
		if cp, ok := catalog.GetProvider(provider); ok {
			name = cp.Name
		} else {
			name = provider
		}
	}
	isActive := true
	if body.IsActive != nil {
		isActive = *body.IsActive
	}
	priority := body.Priority
	if priority <= 0 {
		priority = 1
	}

	testStatus := strings.TrimSpace(body.TestStatus)
	if testStatus == "" {
		testStatus = "unknown"
	}

	created, err := s.db.CreateProviderConnection(storage.ProviderConnection{
		Provider:             provider,
		AuthType:             body.AuthType,
		Name:                 name,
		Email:                strings.TrimSpace(body.Email),
		Priority:             priority,
		IsActive:             isActive,
		APIKey:               strings.TrimSpace(body.APIKey),
		AccessToken:          strings.TrimSpace(body.AccessToken),
		RefreshToken:         strings.TrimSpace(body.RefreshToken),
		IDToken:              strings.TrimSpace(body.IDToken),
		ExpiresAt:            strings.TrimSpace(body.ExpiresAt),
		BaseURL:              strings.TrimRight(strings.TrimSpace(body.BaseURL), "/"),
		ProxyURL:             strings.TrimSpace(body.ProxyURL),
		ProxyPoolID:          strings.TrimSpace(body.ProxyPoolID),
		ProviderSpecificData: body.ProviderSpecificData,
		TestStatus:           testStatus,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}
	s.logBuf.Infof("PROVIDERS", "added connection %s (%s)", created.Name, created.Provider)
	writeJSON(w, http.StatusCreated, map[string]any{"connection": connectionToDTO(created)})
}

func (s *Server) handleGetProvider(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	c, err := s.db.GetProviderConnection(id)
	if errors.Is(err, storage.ErrNotFound) {
		writeError(w, http.StatusNotFound, "Provider connection not found", "not_found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"connection": connectionToDTO(*c)})
}

func (s *Server) handleUpdateProvider(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	existing, err := s.db.GetProviderConnection(id)
	if errors.Is(err, storage.ErrNotFound) {
		writeError(w, http.StatusNotFound, "Provider connection not found", "not_found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}

	var patch struct {
		Provider             *string        `json:"provider"`
		AuthType             *string        `json:"authType"`
		Name                 *string        `json:"name"`
		Email                *string        `json:"email"`
		Priority             *int           `json:"priority"`
		IsActive             *bool          `json:"isActive"`
		APIKey               *string        `json:"apiKey"`
		TestStatus           *string        `json:"testStatus"`
		BaseURL              *string        `json:"baseUrl"`
		ProxyURL             *string        `json:"proxyUrl"`
		ProxyPoolID          *string        `json:"proxyPoolId"`
		ProviderSpecificData map[string]any `json:"providerSpecificData"`
	}
	if err := decodeJSON(r, &patch); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload", "bad_request")
		return
	}

	if patch.Provider != nil && strings.TrimSpace(*patch.Provider) != "" {
		p := strings.TrimSpace(*patch.Provider)
		if canonical := catalog.ResolveProviderID(p); canonical != "" {
			p = canonical
		}
		existing.Provider = p
	}
	if patch.AuthType != nil {
		existing.AuthType = strings.TrimSpace(*patch.AuthType)
	}
	if patch.Name != nil {
		existing.Name = strings.TrimSpace(*patch.Name)
	}
	if patch.Email != nil {
		existing.Email = strings.TrimSpace(*patch.Email)
	}
	if patch.Priority != nil && *patch.Priority > 0 {
		existing.Priority = *patch.Priority
	}
	if patch.IsActive != nil {
		existing.IsActive = *patch.IsActive
	}
	if patch.APIKey != nil && strings.TrimSpace(*patch.APIKey) != "" {
		existing.APIKey = strings.TrimSpace(*patch.APIKey)
	}
	if patch.TestStatus != nil && strings.TrimSpace(*patch.TestStatus) != "" {
		existing.TestStatus = strings.TrimSpace(*patch.TestStatus)
	}
	if patch.BaseURL != nil {
		existing.BaseURL = strings.TrimRight(strings.TrimSpace(*patch.BaseURL), "/")
	}
	if patch.ProxyURL != nil {
		existing.ProxyURL = strings.TrimSpace(*patch.ProxyURL)
	}
	if patch.ProxyPoolID != nil {
		existing.ProxyPoolID = strings.TrimSpace(*patch.ProxyPoolID)
	}
	if patch.ProviderSpecificData != nil {
		existing.ProviderSpecificData = patch.ProviderSpecificData
	}

	updated, err := s.db.UpdateProviderConnection(*existing)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"connection": connectionToDTO(updated)})
}

func (s *Server) handleDeleteProvider(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := s.db.DeleteProviderConnection(id); errors.Is(err, storage.ErrNotFound) {
		writeError(w, http.StatusNotFound, "Provider connection not found", "not_found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleTestProvider(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	conn, err := s.db.GetProviderConnection(id)
	if errors.Is(err, storage.ErrNotFound) {
		writeError(w, http.StatusNotFound, "Provider connection not found", "not_found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}
	res := s.engine.TestProviderConnection(r.Context(), *conn)
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handlePruneDeadProviders(w http.ResponseWriter, r *http.Request) {
	ids, err := s.db.PruneDeadConnections()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"pruned": len(ids),
		"ids":    ids,
	})
}

func (s *Server) handleTestBatchProviders(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Mode       string `json:"mode"`
		ProviderID string `json:"providerId"`
	}
	if err := decodeJSON(r, &body); err != nil || strings.TrimSpace(body.Mode) == "" {
		writeError(w, http.StatusBadRequest, "mode is required", "bad_request")
		return
	}

	mode := strings.ToLower(strings.TrimSpace(body.Mode))
	providerID := strings.TrimSpace(body.ProviderID)

	allActive, err := s.db.ListProviderConnections("", true)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}

	targets := make([]storage.ProviderConnection, 0, len(allActive))
	for _, conn := range allActive {
		switch mode {
		case "provider":
			if providerID != "" && conn.Provider == providerID {
				targets = append(targets, conn)
			}
		case "oauth":
			if cp, ok := catalog.GetProvider(conn.Provider); ok && cp.Category == "oauth" || conn.AuthType == "oauth" {
				targets = append(targets, conn)
			}
		case "free":
			if cp, ok := catalog.GetProvider(conn.Provider); ok && (cp.Category == "free" || cp.Category == "freeTier" || cp.NoAuth) {
				targets = append(targets, conn)
			}
		case "apikey":
			if cp, ok := catalog.GetProvider(conn.Provider); ok && cp.Category == "apikey" {
				targets = append(targets, conn)
			}
		case "compatible":
			if _, err := s.db.GetProviderNode(conn.Provider); err == nil {
				targets = append(targets, conn)
			}
		case "all":
			targets = append(targets, conn)
		default:
			writeError(w, http.StatusBadRequest, "invalid mode; use provider, oauth, free, apikey, compatible, or all", "bad_request")
			return
		}
	}

	results := make([]map[string]any, 0, len(targets))
	passed := 0
	for _, conn := range targets {
		res := s.engine.TestProviderConnection(r.Context(), conn)
		if res.Valid {
			passed++
		}
		results = append(results, map[string]any{
			"provider":       conn.Provider,
			"connectionId":   conn.ID,
			"connectionName": conn.Name,
			"authType":       conn.AuthType,
			"valid":          res.Valid,
			"ok":             res.OK,
			"latencyMs":      res.LatencyMs,
			"statusCode":     res.Status,
			"error":          res.Error,
			"message":        res.Message,
			"diagnosis":      res.Diagnosis,
			"testedAt":       res.TestedAt,
		})
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"mode":       mode,
		"providerId": providerID,
		"results":    results,
		"testedAt":   time.Now().UTC().Format(time.RFC3339),
		"summary": map[string]any{
			"total":  len(results),
			"passed": passed,
			"failed": len(results) - passed,
		},
	})
}

func (s *Server) handleApplyProxyProviders(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ProviderID    string   `json:"providerId"`
		ConnectionIDs []string `json:"connectionIds"`
		ProxyPoolID   string   `json:"proxyPoolId"`
		ProxyURL      string   `json:"proxyUrl"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload", "bad_request")
		return
	}

	var targets []storage.ProviderConnection
	if len(body.ConnectionIDs) > 0 {
		for _, id := range body.ConnectionIDs {
			c, err := s.db.GetProviderConnection(strings.TrimSpace(id))
			if err == nil && c != nil {
				targets = append(targets, *c)
			}
		}
	} else if strings.TrimSpace(body.ProviderID) != "" {
		list, err := s.db.ListProviderConnections(strings.TrimSpace(body.ProviderID), false)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
			return
		}
		targets = list
	} else {
		writeError(w, http.StatusBadRequest, "providerId or connectionIds is required", "bad_request")
		return
	}

	updated := make([]map[string]any, 0, len(targets))
	for _, conn := range targets {
		conn.ProxyPoolID = strings.TrimSpace(body.ProxyPoolID)
		conn.ProxyURL = strings.TrimSpace(body.ProxyURL)
		saved, err := s.db.UpdateProviderConnection(conn)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
			return
		}
		updated = append(updated, connectionToDTO(saved))
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"updated":     len(updated),
		"connections": updated,
	})
}

func (s *Server) handleFetchProviderModels(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	models, err := s.engine.FetchUpstreamModels(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error(), "upstream_error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"provider": id,
		"models":   models,
		"count":    len(models),
	})
}

// --- Custom Provider Nodes ---

func (s *Server) handleListProviderNodes(w http.ResponseWriter, r *http.Request) {
	nodes, err := s.db.ListProviderNodes("")
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"nodes": nodes})
}

func (s *Server) handleCreateProviderNode(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Type    string `json:"type"`
		Name    string `json:"name"`
		Prefix  string `json:"prefix"`
		BaseURL string `json:"baseUrl"`
		APIType string `json:"apiType"`
		Models  any    `json:"models"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload", "bad_request")
		return
	}
	if strings.TrimSpace(body.Name) == "" || strings.TrimSpace(body.Prefix) == "" || strings.TrimSpace(body.BaseURL) == "" {
		writeError(w, http.StatusBadRequest, "name, prefix, and baseUrl are required", "bad_request")
		return
	}
	created, err := s.db.CreateProviderNode(storage.ProviderNode{
		Type:    strings.TrimSpace(body.Type),
		Name:    strings.TrimSpace(body.Name),
		Prefix:  strings.TrimSpace(body.Prefix),
		BaseURL: strings.TrimSpace(body.BaseURL),
		APIType: strings.TrimSpace(body.APIType),
		Models:  stringListFromAny(body.Models),
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"node": created})
}

func (s *Server) handleUpdateProviderNode(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	existing, err := s.db.GetProviderNode(id)
	if errors.Is(err, storage.ErrNotFound) {
		writeError(w, http.StatusNotFound, "Provider node not found", "not_found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}
	var patch struct {
		Type    *string `json:"type"`
		Name    *string `json:"name"`
		Prefix  *string `json:"prefix"`
		BaseURL *string `json:"baseUrl"`
		APIType *string `json:"apiType"`
		Models  any     `json:"models"`
	}
	if err := decodeJSON(r, &patch); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload", "bad_request")
		return
	}
	if patch.Type != nil {
		existing.Type = strings.TrimSpace(*patch.Type)
	}
	if patch.Name != nil {
		existing.Name = strings.TrimSpace(*patch.Name)
	}
	if patch.Prefix != nil {
		existing.Prefix = strings.TrimSpace(*patch.Prefix)
	}
	if patch.BaseURL != nil {
		existing.BaseURL = strings.TrimSpace(*patch.BaseURL)
	}
	if patch.APIType != nil {
		existing.APIType = strings.TrimSpace(*patch.APIType)
	}
	if patch.Models != nil {
		existing.Models = stringListFromAny(patch.Models)
	}

	updated, err := s.db.UpdateProviderNode(*existing)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"node": updated})
}

func (s *Server) handleDeleteProviderNode(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := s.db.DeleteProviderNode(id); errors.Is(err, storage.ErrNotFound) {
		writeError(w, http.StatusNotFound, "Provider node not found", "not_found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleImportProviderNodeModels(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	node, err := s.db.GetProviderNode(id)
	if errors.Is(err, storage.ErrNotFound) {
		writeError(w, http.StatusNotFound, "Provider node not found", "not_found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}

	discovered, err := s.engine.FetchUpstreamModels(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error(), "upstream_error")
		return
	}

	seen := make(map[string]struct{}, len(node.Models)+len(discovered))
	merged := make([]string, 0, len(node.Models)+len(discovered))
	for _, m := range node.Models {
		if _, ok := seen[m]; !ok && strings.TrimSpace(m) != "" {
			seen[m] = struct{}{}
			merged = append(merged, m)
		}
	}
	importedCount := 0
	for _, m := range discovered {
		if _, ok := seen[m]; !ok && strings.TrimSpace(m) != "" {
			seen[m] = struct{}{}
			merged = append(merged, m)
			importedCount++
		}
	}

	node.Models = merged
	updated, err := s.db.UpdateProviderNode(*node)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"node":       updated,
		"discovered": len(discovered),
		"imported":   importedCount,
		"models":     updated.Models,
	})
}

// --- Models, Aliases, Disabled, Studio ---

func (s *Server) handleListModels(w http.ResponseWriter, r *http.Request) {
	disabled, _ := s.db.GetDisabledModels()
	aliases, _ := s.db.GetModelAliases()
	studio, _ := s.db.ListStudioModels()
	overrides, _ := s.db.GetModelOverrides()

	models := catalog.AllDefaultModels(disabled)
	// Also append custom node declared models.
	if nodes, err := s.db.ListProviderNodes(""); err == nil {
		for _, n := range nodes {
			wf := catalog.FormatOpenAI
			if n.Type == "anthropic-compatible" {
				wf = catalog.FormatClaude
			}
			for _, m := range n.Models {
				models = append(models, catalog.ModelEntry{
					ID:         n.Prefix + "/" + m,
					Provider:   n.Prefix,
					Model:      m,
					Name:       m + " (" + n.Name + ")",
					WireFormat: wf,
					Kind:       "llm",
				})
			}
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"models":    models,
		"aliases":   aliases,
		"disabled":  disabled,
		"studio":    studio,
		"overrides": overrides,
	})
}

func (s *Server) handlePutModelAlias(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Alias  string `json:"alias"`
		Target string `json:"target"`
	}
	if err := decodeJSON(r, &body); err != nil || strings.TrimSpace(body.Alias) == "" || strings.TrimSpace(body.Target) == "" {
		writeError(w, http.StatusBadRequest, "alias and target are required", "bad_request")
		return
	}
	if err := s.db.SetModelAlias(body.Alias, body.Target); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}
	aliases, _ := s.db.GetModelAliases()
	writeJSON(w, http.StatusOK, map[string]any{"aliases": aliases})
}

func (s *Server) handleDeleteModelAlias(w http.ResponseWriter, r *http.Request) {
	alias := strings.TrimSpace(r.URL.Query().Get("alias"))
	if alias == "" {
		var body struct {
			Alias string `json:"alias"`
		}
		_ = decodeJSON(r, &body)
		alias = strings.TrimSpace(body.Alias)
	}
	if alias == "" {
		writeError(w, http.StatusBadRequest, "alias is required", "bad_request")
		return
	}
	if err := s.db.DeleteModelAlias(alias); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}
	aliases, _ := s.db.GetModelAliases()
	writeJSON(w, http.StatusOK, map[string]any{"aliases": aliases})
}

func (s *Server) handleSetModelDisabled(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Provider string `json:"provider"`
		Model    string `json:"model"`
		Disabled bool   `json:"disabled"`
	}
	if err := decodeJSON(r, &body); err != nil || strings.TrimSpace(body.Provider) == "" || strings.TrimSpace(body.Model) == "" {
		writeError(w, http.StatusBadRequest, "provider and model are required", "bad_request")
		return
	}
	model := strings.TrimSpace(body.Model)
	if idx := strings.IndexByte(model, '/'); idx > 0 && strings.EqualFold(model[:idx], body.Provider) {
		model = model[idx+1:]
	}
	updated, err := s.db.SetModelDisabled(strings.TrimSpace(body.Provider), model, body.Disabled)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"disabled": updated})
}

func (s *Server) handleGetModelEditor(w http.ResponseWriter, r *http.Request) {
	studio, _ := s.db.ListStudioModels()
	overrides, _ := s.db.GetModelOverrides()
	writeJSON(w, http.StatusOK, map[string]any{
		"studio":    studio,
		"overrides": overrides,
	})
}

func (s *Server) handleUpsertStudioModel(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID           string `json:"id"`
		Name         string `json:"name"`
		Target       string `json:"target"`
		SystemPrompt string `json:"systemPrompt"`
		Description  string `json:"description"`
		IsActive     *bool  `json:"isActive"`
	}
	if err := decodeJSON(r, &body); err != nil || strings.TrimSpace(body.Name) == "" || strings.TrimSpace(body.Target) == "" {
		writeError(w, http.StatusBadRequest, "name and target are required", "bad_request")
		return
	}
	active := true
	if body.IsActive != nil {
		active = *body.IsActive
	}
	saved, err := s.db.UpsertStudioModel(storage.StudioModel{
		ID:           strings.TrimSpace(body.ID),
		Name:         strings.TrimSpace(body.Name),
		Target:       strings.TrimSpace(body.Target),
		SystemPrompt: body.SystemPrompt,
		Description:  body.Description,
		IsActive:     active,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}
	studio, _ := s.db.ListStudioModels()
	writeJSON(w, http.StatusOK, map[string]any{"model": saved, "studio": studio})
}

func (s *Server) handleDeleteStudioModel(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if id == "" {
		var body struct {
			ID string `json:"id"`
		}
		_ = decodeJSON(r, &body)
		id = strings.TrimSpace(body.ID)
	}
	if id == "" {
		writeError(w, http.StatusBadRequest, "id is required", "bad_request")
		return
	}
	if err := s.db.DeleteStudioModel(id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// --- Combos ---

func (s *Server) handleListCombos(w http.ResponseWriter, r *http.Request) {
	combos, err := s.db.ListCombos()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"combos": combos})
}

func (s *Server) handleCreateCombo(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name                 string   `json:"name"`
		Kind                 string   `json:"kind"`
		Strategy             string   `json:"strategy"`
		Models               []string `json:"models"`
		JudgeModel           string   `json:"judgeModel"`
		StickyLimit          int      `json:"stickyLimit"`
		ContextWindow        int      `json:"contextWindow"`
		CapabilityAutoSwitch *bool    `json:"capabilityAutoSwitch"`
	}
	if err := decodeJSON(r, &body); err != nil || strings.TrimSpace(body.Name) == "" {
		writeError(w, http.StatusBadRequest, "Combo name is required", "bad_request")
		return
	}
	capSwitch := true
	if body.CapabilityAutoSwitch != nil {
		capSwitch = *body.CapabilityAutoSwitch
	}
	created, err := s.db.CreateCombo(storage.Combo{
		Name:                 strings.TrimSpace(body.Name),
		Kind:                 body.Kind,
		Strategy:             body.Strategy,
		Models:               body.Models,
		JudgeModel:           strings.TrimSpace(body.JudgeModel),
		StickyLimit:          body.StickyLimit,
		ContextWindow:        body.ContextWindow,
		CapabilityAutoSwitch: capSwitch,
	})
	if errors.Is(err, storage.ErrConflict) {
		writeError(w, http.StatusConflict, "A combo with this name already exists", "conflict")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"combo": created})
}

func (s *Server) handleUpdateCombo(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	existing, err := s.db.GetComboByID(id)
	if errors.Is(err, storage.ErrNotFound) {
		writeError(w, http.StatusNotFound, "Combo not found", "not_found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}
	var patch struct {
		Name                 *string  `json:"name"`
		Kind                 *string  `json:"kind"`
		Strategy             *string  `json:"strategy"`
		Models               []string `json:"models"`
		JudgeModel           *string  `json:"judgeModel"`
		StickyLimit          *int     `json:"stickyLimit"`
		ContextWindow        *int     `json:"contextWindow"`
		CapabilityAutoSwitch *bool    `json:"capabilityAutoSwitch"`
	}
	if err := decodeJSON(r, &patch); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload", "bad_request")
		return
	}
	if patch.Name != nil && strings.TrimSpace(*patch.Name) != "" {
		existing.Name = strings.TrimSpace(*patch.Name)
	}
	if patch.Kind != nil {
		existing.Kind = strings.TrimSpace(*patch.Kind)
	}
	if patch.Strategy != nil {
		existing.Strategy = strings.TrimSpace(*patch.Strategy)
	}
	if patch.Models != nil {
		existing.Models = patch.Models
	}
	if patch.JudgeModel != nil {
		existing.JudgeModel = strings.TrimSpace(*patch.JudgeModel)
	}
	if patch.StickyLimit != nil {
		existing.StickyLimit = *patch.StickyLimit
	}
	if patch.ContextWindow != nil {
		existing.ContextWindow = *patch.ContextWindow
	}
	if patch.CapabilityAutoSwitch != nil {
		existing.CapabilityAutoSwitch = *patch.CapabilityAutoSwitch
	}

	updated, err := s.db.UpdateCombo(*existing)
	if errors.Is(err, storage.ErrConflict) {
		writeError(w, http.StatusConflict, "Combo name already exists", "conflict")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"combo": updated})
}

func (s *Server) handleDeleteCombo(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := s.db.DeleteCombo(id); errors.Is(err, storage.ErrNotFound) {
		writeError(w, http.StatusNotFound, "Combo not found", "not_found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
