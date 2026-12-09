package httpapi

import (
	"errors"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"nexroute/internal/router"
	"nexroute/internal/storage"
)

func isTruthyQueryParam(val string) bool {
	switch strings.ToLower(strings.TrimSpace(val)) {
	case "1", "true", "yes":
		return true
	default:
		return false
	}
}

func (s *Server) handleListQuotas(w http.ResponseWriter, r *http.Request) {
	if s.engine == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"accounts":           []router.ProviderQuotaDTO{},
			"supportedProviders": router.SupportedQuotaProviders(),
		})
		return
	}
	forceRefresh := isTruthyQueryParam(r.URL.Query().Get("refresh")) || isTruthyQueryParam(r.URL.Query().Get("force"))
	accounts, err := s.engine.FetchAllProviderQuotasWithRefresh(r.Context(), forceRefresh)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "quota_fetch_error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"accounts":           accounts,
		"supportedProviders": router.SupportedQuotaProviders(),
	})
}

func (s *Server) handleRefreshQuota(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if s.engine == nil || id == "" {
		writeError(w, http.StatusBadRequest, "connection id is required", "bad_request")
		return
	}
	account, err := s.engine.FetchConnectionQuotaByID(r.Context(), id)
	if errors.Is(err, storage.ErrNotFound) {
		writeError(w, http.StatusNotFound, "provider connection not found", "not_found")
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error(), "quota_refresh_error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"account": account,
	})
}
