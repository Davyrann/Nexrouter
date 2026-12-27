package router

import (
	"context"
	"crypto/md5"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"nexroute/internal/catalog"
	"nexroute/internal/storage"
)

// QuotaWindow represents a single normalized quota bucket for an account.
type QuotaWindow struct {
	ID               string  `json:"id"`
	Label            string  `json:"label"`
	Used             float64 `json:"used"`
	Limit            float64 `json:"limit"`
	Remaining        float64 `json:"remaining"`
	RemainingPercent float64 `json:"remainingPercent"`
	Unlimited        bool    `json:"unlimited,omitempty"`
	Unit             string  `json:"unit,omitempty"`
	ResetAt          string  `json:"resetAt,omitempty"`
}

// ProviderQuotaDTO represents one quota-capable upstream provider account and its live limits.
type ProviderQuotaDTO struct {
	ConnectionID string        `json:"connectionId"`
	Provider     string        `json:"provider"`
	ProviderName string        `json:"providerName"`
	Name         string        `json:"name"`
	Email        string        `json:"email,omitempty"`
	AuthType     string        `json:"authType"`
	IsActive     bool          `json:"isActive"`
	TestStatus   string        `json:"testStatus"`
	Plan         string        `json:"plan,omitempty"`
	FetchedAt    string        `json:"fetchedAt"`
	Cached       bool          `json:"cached,omitempty"`
	Error        string        `json:"error,omitempty"`
	Quotas       []QuotaWindow `json:"quotas"`
}

const (
	defaultQuotaCacheTTL = 55 * time.Second
	quotaErrorCacheTTL   = 20 * time.Second
)

type quotaCacheEntry struct {
	dto         ProviderQuotaDTO
	fingerprint string
	expiresAt   time.Time
}

type quotaFlight struct {
	done chan struct{}
	dto  ProviderQuotaDTO
}

type quotaCacheStore struct {
	mu      sync.Mutex
	entries map[string]quotaCacheEntry
	flights map[string]*quotaFlight
}

func newQuotaCacheStore() *quotaCacheStore {
	return &quotaCacheStore{
		entries: make(map[string]quotaCacheEntry),
		flights: make(map[string]*quotaFlight),
	}
}

func cloneQuotaDTO(src ProviderQuotaDTO) ProviderQuotaDTO {
	cp := src
	if src.Quotas != nil {
		cp.Quotas = make([]QuotaWindow, len(src.Quotas))
		copy(cp.Quotas, src.Quotas)
	} else {
		cp.Quotas = []QuotaWindow{}
	}
	return cp
}

func overlayQuotaConnMetadata(dto ProviderQuotaDTO, conn storage.ProviderConnection) ProviderQuotaDTO {
	dto.Provider = strings.ToLower(strings.TrimSpace(conn.Provider))
	dto.ProviderName = quotaProviderDisplayName(dto.Provider)
	dto.Name = conn.Name
	dto.Email = conn.Email
	dto.AuthType = conn.AuthType
	dto.IsActive = conn.IsActive
	dto.TestStatus = conn.TestStatus
	return dto
}

func quotaCacheFingerprint(conn storage.ProviderConnection, settings storage.Settings) string {
	h := sha256.New()
	parts := []string{
		strings.ToLower(strings.TrimSpace(conn.Provider)),
		strings.TrimSpace(conn.AuthType),
		strings.TrimSpace(conn.APIKey),
		strings.TrimSpace(conn.AccessToken),
		strings.TrimSpace(conn.RefreshToken),
		strings.TrimSpace(conn.IDToken),
		strings.TrimSpace(conn.BaseURL),
		strings.TrimSpace(conn.ProxyURL),
		strings.TrimSpace(conn.ProxyPoolID),
		strings.TrimSpace(settings.OutboundProxy),
		strings.TrimSpace(settings.OutboundNoProxy),
	}
	for _, p := range parts {
		_, _ = io.WriteString(h, p)
		_, _ = h.Write([]byte{0})
	}
	if len(conn.ProviderSpecificData) > 0 {
		if raw, err := json.Marshal(conn.ProviderSpecificData); err == nil {
			_, _ = h.Write(raw)
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

func (s *quotaCacheStore) get(conn storage.ProviderConnection, fp string, now time.Time) (ProviderQuotaDTO, bool) {
	if s == nil {
		return ProviderQuotaDTO{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, ok := s.entries[conn.ID]
	if !ok {
		return ProviderQuotaDTO{}, false
	}
	if entry.fingerprint != fp || !now.Before(entry.expiresAt) {
		if !now.Before(entry.expiresAt) {
			delete(s.entries, conn.ID)
		}
		return ProviderQuotaDTO{}, false
	}
	dto := overlayQuotaConnMetadata(cloneQuotaDTO(entry.dto), conn)
	dto.Cached = true
	return dto, true
}

func (s *quotaCacheStore) set(connID, fp string, dto ProviderQuotaDTO, now time.Time) {
	if s == nil || connID == "" {
		return
	}
	ttl := defaultQuotaCacheTTL
	if dto.Error != "" {
		ttl = quotaErrorCacheTTL
	}
	stored := cloneQuotaDTO(dto)
	stored.Cached = false
	s.mu.Lock()
	s.entries[connID] = quotaCacheEntry{
		dto:         stored,
		fingerprint: fp,
		expiresAt:   now.Add(ttl),
	}
	s.mu.Unlock()
}

func (s *quotaCacheStore) pruneExcept(keep map[string]struct{}) {
	if s == nil {
		return
	}
	s.mu.Lock()
	for id := range s.entries {
		if _, ok := keep[id]; !ok {
			delete(s.entries, id)
		}
	}
	s.mu.Unlock()
}

func (s *quotaCacheStore) invalidate(connID string) {
	if s == nil {
		return
	}
	s.mu.Lock()
	if connID == "" {
		clear(s.entries)
	} else {
		delete(s.entries, connID)
	}
	s.mu.Unlock()
}

// quotaSupportedProviders lists ONLY providers whose upstream APIs expose quota/credit checking.
var quotaSupportedProviders = map[string]string{
	"antigravity":         "Antigravity",
	"aws-quick":           "Amazon Quick",
	"claude":              "Claude Code",
	"codebuddy-cn":        "CodeBuddy CN / WorkBuddy",
	"codebuddy-intl":      "CodeBuddy / WorkBuddy AI",
	"codex":               "OpenAI Codex",
	"commandcode":         "Command Code",
	"cursor":              "Cursor IDE",
	"freepi":              "FreePI",
	"gemini-cli":          "Gemini CLI",
	"github":              "GitHub Copilot",
	"glm":                 "Zai GLM Coding",
	"glm-cn":              "Zai GLM CN",
	"grok-cli":            "Grok CLI",
	"jetbrains":           "JetBrains AI",
	"kilocode":            "Kilo Code",
	"kimi":                "Kimi",
	"kiro":                "Kiro AI",
	"minimax-code":        "MiniMax Code",
	"minimax-code-global": "MiniMax Code Global",
	"nous":                "Nous Research",
	"ollama":              "Ollama Cloud",
	"opencode-go":         "OpenCode Go",
	"opencode-zen":        "OpenCode Zen",
	"openrouter":          "OpenRouter",
	"qoder":               "Qoder",
	"qoder-cn":            "Qoder CN",
	"vercel-ai-gateway":   "Vercel AI Gateway",
	"adcode":              "ADCode",
	"xiaomi-mimo":         "Xiaomi MiMo",
	"zcode":               "ZCode",
	"zed":                 "Zed",
}

// IsQuotaSupportedProvider reports whether provider supports upstream quota checking.
func IsQuotaSupportedProvider(provider string) bool {
	_, ok := quotaSupportedProviders[strings.ToLower(strings.TrimSpace(provider))]
	return ok
}

// SupportedQuotaProviders returns the sorted list of quota-capable provider descriptors.
func SupportedQuotaProviders() []map[string]string {
	keys := make([]string, 0, len(quotaSupportedProviders))
	for k := range quotaSupportedProviders {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]map[string]string, 0, len(keys))
	for _, k := range keys {
		out = append(out, map[string]string{"id": k, "name": quotaSupportedProviders[k]})
	}
	return out
}

func quotaProviderDisplayName(provider string) string {
	low := strings.ToLower(strings.TrimSpace(provider))
	if cp, ok := catalog.GetProvider(low); ok && cp.Name != "" {
		return cp.Name
	}
	if name, ok := quotaSupportedProviders[low]; ok {
		return name
	}
	return provider
}

// InvalidateQuotaCache drops cached quota snapshots for one connection (or all when id is empty).
func (e *Engine) InvalidateQuotaCache(id string) {
	if e != nil && e.quotaCache != nil {
		e.quotaCache.invalidate(id)
	}
}

// FetchAllProviderQuotas returns cached or live quota info for all quota-supported connections.
func (e *Engine) FetchAllProviderQuotas(ctx context.Context) ([]ProviderQuotaDTO, error) {
	return e.FetchAllProviderQuotasWithRefresh(ctx, false)
}

// FetchAllProviderQuotasWithRefresh fetches quota info concurrently for all quota-supported connections,
// reusing fresh cached results unless forceRefresh is true and coalescing duplicate in-flight fetches.
func (e *Engine) FetchAllProviderQuotasWithRefresh(ctx context.Context, forceRefresh bool) ([]ProviderQuotaDTO, error) {
	if e.db == nil {
		return []ProviderQuotaDTO{}, nil
	}
	conns, err := e.db.ListProviderConnections("", false)
	if err != nil {
		return nil, err
	}
	settings, _ := e.db.GetSettings()

	var eligible []storage.ProviderConnection
	keepIDs := make(map[string]struct{}, len(conns))
	for _, c := range conns {
		if IsQuotaSupportedProvider(c.Provider) {
			eligible = append(eligible, c)
			keepIDs[c.ID] = struct{}{}
		}
	}
	e.quotaCache.pruneExcept(keepIDs)

	results := make([]ProviderQuotaDTO, len(eligible))
	type fetchJob struct {
		idx  int
		conn storage.ProviderConnection
		fp   string
	}
	var jobs []fetchJob
	now := time.Now()

	for i, c := range eligible {
		fp := quotaCacheFingerprint(c, settings)
		if !forceRefresh {
			if cachedDTO, ok := e.quotaCache.get(c, fp, now); ok {
				results[i] = cachedDTO
				continue
			}
		}
		jobs = append(jobs, fetchJob{idx: i, conn: c, fp: fp})
	}

	if len(jobs) == 0 {
		return results, nil
	}

	sem := make(chan struct{}, 6)
	var wg sync.WaitGroup
	for _, j := range jobs {
		wg.Add(1)
		go func(job fetchJob) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				results[job.idx] = overlayQuotaConnMetadata(ProviderQuotaDTO{
					ConnectionID: job.conn.ID,
					FetchedAt:    time.Now().UTC().Format(time.RFC3339),
					Error:        ctx.Err().Error(),
					Quotas:       []QuotaWindow{},
				}, job.conn)
				return
			}
			results[job.idx] = e.getOrFetchQuotaCoalesced(ctx, job.conn, settings, job.fp, forceRefresh)
		}(j)
	}
	wg.Wait()
	return results, nil
}

// FetchConnectionQuotaByID forces a live quota refresh for a single connection ID and updates the cache.
func (e *Engine) FetchConnectionQuotaByID(ctx context.Context, id string) (*ProviderQuotaDTO, error) {
	if e.db == nil {
		return nil, fmt.Errorf("database unavailable")
	}
	conn, err := e.db.GetProviderConnection(id)
	if err != nil {
		return nil, err
	}
	if !IsQuotaSupportedProvider(conn.Provider) {
		return nil, fmt.Errorf("provider %q does not support quota checking", conn.Provider)
	}
	settings, _ := e.db.GetSettings()
	fp := quotaCacheFingerprint(*conn, settings)
	dto := e.getOrFetchQuotaCoalesced(ctx, *conn, settings, fp, true)
	return &dto, nil
}

func (e *Engine) getOrFetchQuotaCoalesced(
	ctx context.Context,
	conn storage.ProviderConnection,
	settings storage.Settings,
	fp string,
	forceRefresh bool,
) ProviderQuotaDTO {
	if e.quotaCache == nil {
		dto, _ := e.fetchConnectionQuota(ctx, conn, settings)
		return dto
	}

	if !forceRefresh {
		if cachedDTO, ok := e.quotaCache.get(conn, fp, time.Now()); ok {
			return cachedDTO
		}
	}

	e.quotaCache.mu.Lock()
	if f, inFlight := e.quotaCache.flights[conn.ID]; inFlight {
		e.quotaCache.mu.Unlock()
		select {
		case <-f.done:
			dto := overlayQuotaConnMetadata(cloneQuotaDTO(f.dto), conn)
			dto.Cached = true
			return dto
		case <-ctx.Done():
			return overlayQuotaConnMetadata(ProviderQuotaDTO{
				ConnectionID: conn.ID,
				FetchedAt:    time.Now().UTC().Format(time.RFC3339),
				Error:        ctx.Err().Error(),
				Quotas:       []QuotaWindow{},
			}, conn)
		}
	}

	f := &quotaFlight{done: make(chan struct{})}
	e.quotaCache.flights[conn.ID] = f
	e.quotaCache.mu.Unlock()

	dto, refreshedConn := e.fetchConnectionQuota(context.Background(), conn, settings)
	fpAfter := quotaCacheFingerprint(refreshedConn, settings)
	e.quotaCache.set(conn.ID, fpAfter, dto, time.Now())

	e.quotaCache.mu.Lock()
	f.dto = cloneQuotaDTO(dto)
	delete(e.quotaCache.flights, conn.ID)
	close(f.done)
	e.quotaCache.mu.Unlock()

	return cloneQuotaDTO(dto)
}

func (e *Engine) fetchConnectionQuota(ctx context.Context, conn storage.ProviderConnection, settings storage.Settings) (ProviderQuotaDTO, storage.ProviderConnection) {
	provID := strings.ToLower(strings.TrimSpace(conn.Provider))
	dto := ProviderQuotaDTO{
		ConnectionID: conn.ID,
		Provider:     provID,
		ProviderName: quotaProviderDisplayName(provID),
		Name:         conn.Name,
		Email:        conn.Email,
		AuthType:     conn.AuthType,
		IsActive:     conn.IsActive,
		TestStatus:   conn.TestStatus,
		FetchedAt:    time.Now().UTC().Format(time.RFC3339),
		Quotas:       []QuotaWindow{},
	}

	e.ensureFreshOAuthToken(ctx, &conn)
	secret := strings.TrimSpace(conn.AccessToken)
	if secret == "" || (!strings.EqualFold(conn.AuthType, "oauth") && strings.TrimSpace(conn.APIKey) != "") {
		if strings.TrimSpace(conn.APIKey) != "" {
			secret = strings.TrimSpace(conn.APIKey)
		}
	}
	if secret == "" && provID == "zcode" && conn.ProviderSpecificData != nil {
		secret = strAny(conn.ProviderSpecificData["zcodeJwtToken"])
	}
	if secret == "" {
		dto.Error = fmt.Sprintf("%s authentication missing. Re-authenticate connection.", dto.ProviderName)
		return dto, conn
	}

	proxyURL, noProxy := e.resolveProxyURL(&conn, settings)
	client, err := buildHTTPClient(proxyURL, noProxy, 10*time.Second)
	if err != nil {
		dto.Error = err.Error()
		return dto, conn
	}

	reqCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()

	var quotas []QuotaWindow
	var plan string
	var fetchErr error

	switch provID {
	case "antigravity":
		quotas, plan, fetchErr = fetchAntigravityQuota(reqCtx, client, conn, secret)
	case "google-ai-plan":
		quotas, plan, fetchErr = fetchGoogleAIPlanQuota(reqCtx, client, secret)
	case "aws-quick":
		quotas, plan, fetchErr = fetchAWSQuickQuota(reqCtx, client, conn, secret)
	case "gemini-cli":
		quotas, plan, fetchErr = fetchGeminiCLIQuota(reqCtx, client, conn, secret)
	case "claude":
		quotas, plan, fetchErr = fetchClaudeQuota(reqCtx, client, secret)
	case "codex":
		quotas, plan, fetchErr = fetchCodexQuota(reqCtx, client, conn, secret)
	case "github":
		quotas, plan, fetchErr = fetchGitHubCopilotQuota(reqCtx, client, secret)
	case "codebuddy-intl", "codebuddy-cn":
		domain := "www.codebuddy.ai"
		if provID == "codebuddy-cn" {
			domain = "copilot.tencent.com"
		}
		quotas, plan, fetchErr = fetchCodeBuddyQuota(reqCtx, client, domain, secret)
	case "freepi":
		if isFreePiAPIKeyConnection(&conn) {
			plan = "FreePI Inference API"
			fetchErr = fmt.Errorf("Connected via https://inference.freepi.ai/v1 (API key mode; no quota endpoint exposed).")
		} else {
			quotas, plan, fetchErr = fetchFreePIQuota(reqCtx, client, secret)
		}
	case "nous":
		quotas, plan, fetchErr = fetchNousQuota(reqCtx, client, secret)
	case "openrouter":
		quotas, plan, fetchErr = fetchOpenRouterQuota(reqCtx, client, secret)
	case "vercel-ai-gateway":
		quotas, plan, fetchErr = fetchVercelGatewayQuota(reqCtx, client, secret)
	case "kilocode":
		quotas, plan, fetchErr = fetchKiloCodeQuota(reqCtx, client, secret)
	case "kimi":
		quotas, plan, fetchErr = fetchKimiQuota(reqCtx, client, conn, secret)
	case "glm", "glm-cn":
		quotas, plan, fetchErr = fetchGLMQuota(reqCtx, client, provID == "glm-cn", conn, secret)
	case "zcode":
		quotas, plan, fetchErr = fetchZCodeQuota(reqCtx, client, conn, secret)
	case "minimax-code", "minimax-code-global":
		quotas, plan, fetchErr = fetchMiniMaxCodeQuota(reqCtx, client, provID == "minimax-code-global", conn, secret)
	case "cursor":
		quotas, plan, fetchErr = fetchCursorQuota(reqCtx, client, secret)
	case "qoder", "qoder-cn":
		host := "openapi.qoder.sh"
		if provID == "qoder-cn" {
			host = "openapi.qoder.cn"
		}
		quotas, plan, fetchErr = fetchQoderQuota(reqCtx, client, host, secret)
	case "kiro":
		quotas, plan, fetchErr = fetchKiroQuota(reqCtx, client, conn, secret)
	case "zed":
		quotas, plan, fetchErr = fetchZedQuota(reqCtx, client, conn, secret)
	case "grok-cli":
		quotas, plan, fetchErr = fetchGrokCLIQuota(reqCtx, client, conn, secret)
	case "opencode-go":
		quotas, plan, fetchErr = fetchOpenCodeGoQuota(reqCtx, client, secret)
	case "opencode-zen":
		quotas, plan, fetchErr = fetchOpenCodeZenQuota(reqCtx, client, secret)
	case "commandcode":
		quotas, plan, fetchErr = fetchCommandCodeQuota(reqCtx, client, secret)
	case "adcode":
		quotas, plan, fetchErr = fetchAdcodeQuota(reqCtx, client, conn, secret)
	case "jetbrains":
		quotas, plan, fetchErr = fetchJetBrainsQuota(reqCtx, client, conn, secret)
	case "ollama":
		quotas, plan, fetchErr = fetchOllamaQuota(reqCtx, client, secret)
	case "xiaomi-mimo":
		quotas, plan, fetchErr = fetchXiaomiMimoQuota(reqCtx, client, conn, secret)
	default:
		fetchErr = fmt.Errorf("quota checking not implemented for %s", provID)
	}

	if plan != "" {
		dto.Plan = plan
	}
	if fetchErr != nil {
		dto.Error = fetchErr.Error()
		return dto, conn
	}
	if quotas != nil {
		dto.Quotas = quotas
	}
	return dto, conn
}

func doQuotaJSON(
	ctx context.Context,
	client *http.Client,
	method, targetURL string,
	headers map[string]string,
	body any,
) (int, map[string]any, string, error) {
	var bodyReader io.Reader
	if body != nil {
		switch v := body.(type) {
		case string:
			bodyReader = strings.NewReader(v)
		default:
			rawBytes, err := json.Marshal(v)
			if err != nil {
				return 0, nil, "", err
			}
			bodyReader = strings.NewReader(string(rawBytes))
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, targetURL, bodyReader)
	if err != nil {
		return 0, nil, "", err
	}
	if body != nil && headers["Content-Type"] == "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if headers["Accept"] == "" {
		req.Header.Set("Accept", "application/json")
	}
	for k, v := range headers {
		if strings.TrimSpace(v) != "" {
			req.Header.Set(k, v)
		}
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, "", err
	}
	defer resp.Body.Close()

	rawBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	rawText := strings.TrimSpace(string(rawBytes))
	var parsed map[string]any
	if len(rawBytes) > 0 {
		_ = json.Unmarshal(rawBytes, &parsed)
	}
	return resp.StatusCode, parsed, rawText, nil
}

func makePercentWindow(id, label string, used, limit float64, unit, resetAt string) QuotaWindow {
	rem := math.Max(0, limit-used)
	pct := 0.0
	if limit > 0 {
		pct = math.Round(math.Max(0, math.Min(100, (rem/limit)*100))*10) / 10
	}
	return QuotaWindow{
		ID:               id,
		Label:            label,
		Used:             used,
		Limit:            limit,
		Remaining:        rem,
		RemainingPercent: pct,
		Unit:             unit,
		ResetAt:          resetAt,
	}
}

func numVal(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return 0, false
		}
		return x, true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return 0, false
		}
		return f, true
	}
	return 0, false
}

func strAny(v any) string {
	s, _ := v.(string)
	return strings.TrimSpace(s)
}

func normalizeResetISO(v any) string {
	switch x := v.(type) {
	case string:
		s := strings.TrimSpace(x)
		if s == "" {
			return ""
		}
		if n, err := strconv.ParseInt(s, 10, 64); err == nil {
			return epochToRFC3339(n)
		}
		return s
	case float64:
		if x > 0 {
			return epochToRFC3339(int64(x))
		}
	case int64:
		if x > 0 {
			return epochToRFC3339(x)
		}
	}
	return ""
}

func epochToRFC3339(n int64) string {
	if n <= 0 {
		return ""
	}
	if n > 1_000_000_000_000 {
		return time.UnixMilli(n).UTC().Format(time.RFC3339)
	}
	return time.Unix(n, 0).UTC().Format(time.RFC3339)
}

// --- Antigravity (xrouter google.js + antigravity-weekly.js) ---

func fetchAntigravityQuota(ctx context.Context, client *http.Client, conn storage.ProviderConnection, token string) ([]QuotaWindow, string, error) {
	const agUA = "antigravity/hub/2.34.0 darwin/arm64"
	const agVer = "2.34.0"

	projectID := ""
	if conn.ProviderSpecificData != nil {
		projectID = strAny(conn.ProviderSpecificData["projectId"])
	}
	plan := ""
	isFreeTier := false

	// Fetch subscription info (loadCodeAssist) for projectId + tier detection
	loadHeaders := map[string]string{
		"Authorization": "Bearer " + token,
		"User-Agent":    agUA,
	}
	if st, ld, _, err := doQuotaJSON(ctx, client, http.MethodPost, "https://cloudcode-pa.googleapis.com/v1internal:loadCodeAssist", loadHeaders, map[string]any{
		"metadata": map[string]any{"ideType": "ANTIGRAVITY", "platform": "PLATFORM_UNSPECIFIED", "pluginType": "GEMINI"},
		"mode":     1,
	}); err == nil && st >= 200 && st < 300 && ld != nil {
		if pid := strAny(ld["cloudaicompanionProject"]); pid != "" {
			projectID = pid
		} else if pm, ok := ld["cloudaicompanionProject"].(map[string]any); ok {
			if pid := strAny(pm["id"]); pid != "" {
				projectID = pid
			}
		}
		if ct, ok := ld["currentTier"].(map[string]any); ok {
			plan = strAny(ct["name"])
		}
		paidTierID := ""
		if pt, ok := ld["paidTier"].(map[string]any); ok {
			paidTierID = strAny(pt["id"])
		}
		isFreeTier = paidTierID == "" || paidTierID == "free-tier"
	}

	agHeaders := map[string]string{
		"Authorization":    "Bearer " + token,
		"User-Agent":       agUA,
		"X-Client-Name":    "antigravity",
		"X-Client-Version": agVer,
	}
	payload := map[string]any{}
	if projectID != "" {
		payload["project"] = projectID
	}

	status, data, raw, err := doQuotaJSON(ctx, client, http.MethodPost, "https://cloudcode-pa.googleapis.com/v1internal:fetchAvailableModels", agHeaders, payload)
	if err != nil {
		return nil, plan, err
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return nil, plan, fmt.Errorf("Antigravity authentication failed. Re-authenticate connection.")
	}
	if status < 200 || status >= 300 {
		return nil, plan, fmt.Errorf("HTTP %d: %s", status, truncateErr(raw))
	}

	var out []QuotaWindow
	// Paid tier accounts report reliable per-model quotaInfo on fetchAvailableModels
	if !isFreeTier && data != nil {
		models, _ := data["models"].(map[string]any)
		type bucket struct {
			label   string
			minFrac float64
			resetAt string
		}
		buckets := map[string]*bucket{}
		for modelID, rawInfo := range models {
			im, ok := rawInfo.(map[string]any)
			if !ok {
				continue
			}
			if internal, _ := im["isInternal"].(bool); internal {
				continue
			}
			qi, ok := im["quotaInfo"].(map[string]any)
			if !ok {
				continue
			}
			frac, hasFrac := numVal(qi["remainingFraction"])
			if !hasFrac {
				continue
			}
			resetAt := normalizeResetISO(qi["resetTime"])
			low := strings.ToLower(modelID)
			groupKey := ""
			groupLabel := ""
			switch {
			case strings.Contains(low, "claude") || strings.Contains(low, "sonnet") || strings.Contains(low, "opus") || strings.Contains(low, "gpt"):
				groupKey = "claude"
				groupLabel = "Claude (Sonnet / Opus)"
			case strings.Contains(low, "gemini") && !strings.Contains(low, "image"):
				groupKey = "gemini"
				groupLabel = "Gemini (Flash / Pro)"
			default:
				continue
			}
			b, exists := buckets[groupKey]
			if !exists {
				buckets[groupKey] = &bucket{label: groupLabel, minFrac: frac, resetAt: resetAt}
			} else {
				if frac < b.minFrac {
					b.minFrac = frac
				}
				if b.resetAt == "" && resetAt != "" {
					b.resetAt = resetAt
				}
			}
		}
		for _, k := range []string{"gemini", "claude"} {
			if b, ok := buckets[k]; ok {
				pct := math.Round(math.Max(0, math.Min(100, b.minFrac*100))*10) / 10
				out = append(out, makePercentWindow(k, b.label, math.Round((100-pct)*10)/10, 100, "%", b.resetAt))
			}
		}
	}

	// Best-effort weekly + 5h summary from retrieveUserQuotaSummary (essential for Free Tier too!)
	if st, sumData, _, err := doQuotaJSON(ctx, client, http.MethodPost, "https://cloudcode-pa.googleapis.com/v1internal:retrieveUserQuotaSummary", agHeaders, payload); err == nil && st >= 200 && st < 300 && sumData != nil {
		weekly := parseAntigravitySummary(sumData)
		out = append(out, weekly...)
	}

	return out, plan, nil
}

func parseAntigravitySummary(data map[string]any) []QuotaWindow {
	var groups []any
	if g, ok := data["groups"].([]any); ok {
		groups = g
	} else if qs, ok := data["quotaSummary"].(map[string]any); ok {
		groups, _ = qs["groups"].([]any)
	} else if resp, ok := data["response"].(map[string]any); ok {
		groups, _ = resp["groups"].([]any)
	}
	if len(groups) == 0 {
		return nil
	}

	type cfg struct {
		match       func(string) bool
		weeklyID    string
		weeklyLabel string
		sessID      string
		sessLabel   string
	}
	configs := []cfg{
		{
			match:       func(s string) bool { return strings.Contains(s, "argon") },
			weeklyID:    "gemini_argon_weekly",
			weeklyLabel: "Gemini 4 Argon (Weekly)",
			sessID:      "gemini_argon_session",
			sessLabel:   "Gemini 4 Argon (5h)",
		},
		{
			match:       func(s string) bool { return strings.Contains(s, "gemini") },
			weeklyID:    "gemini_weekly",
			weeklyLabel: "Gemini (Weekly)",
			sessID:      "gemini_session",
			sessLabel:   "Gemini (5h)",
		},
		{
			match:       func(s string) bool { return strings.Contains(s, "claude") || strings.Contains(s, "gpt") },
			weeklyID:    "claude_gpt_weekly",
			weeklyLabel: "Claude & GPT (Weekly)",
			sessID:      "claude_gpt_session",
			sessLabel:   "Claude & GPT (5h)",
		},
	}

	seen := map[string]bool{}
	var out []QuotaWindow
	for _, rawGrp := range groups {
		gm, ok := rawGrp.(map[string]any)
		if !ok {
			continue
		}
		disp := strings.ToLower(strAny(gm["displayName"]))
		buckets, _ := gm["buckets"].([]any)
		for _, rawB := range buckets {
			bm, ok := rawB.(map[string]any)
			if !ok {
				continue
			}
			winType := strings.ToLower(strAny(bm["window"]))
			bText := strings.ToLower(strAny(bm["bucketId"]) + " " + strAny(bm["displayName"]))
			isWeekly := winType == "weekly" || strings.Contains(bText, "weekly")
			isSession := winType == "5h" || winType == "daily" || strings.Contains(bText, "five hour") || strings.Contains(bText, "5h") || strings.Contains(bText, "daily")
			if !isWeekly && !isSession {
				continue
			}
			disabled, _ := bm["disabled"].(bool)
			if disabled && isWeekly {
				continue
			}
			frac, ok := numVal(bm["remainingFraction"])
			if !ok {
				if disabled {
					frac = 0
				} else {
					continue
				}
			}
			if disabled {
				frac = 0
			}
			for _, c := range configs {
				if !c.match(disp) {
					continue
				}
				id := c.sessID
				label := c.sessLabel
				if isWeekly {
					id = c.weeklyID
					label = c.weeklyLabel
				}
				if seen[id] {
					break
				}
				seen[id] = true
				pct := math.Round(math.Max(0, math.Min(100, frac*100))*10) / 10
				out = append(out, makePercentWindow(id, label, math.Round((100-pct)*10)/10, 100, "%", normalizeResetISO(bm["resetTime"])))
				break
			}
		}
	}
	return out
}

// --- Gemini CLI (xrouter google.js) ---

func fetchGeminiCLIQuota(ctx context.Context, client *http.Client, conn storage.ProviderConnection, token string) ([]QuotaWindow, string, error) {
	projectID := ""
	if conn.ProviderSpecificData != nil {
		projectID = strAny(conn.ProviderSpecificData["projectId"])
	}
	plan := "Free"
	headers := map[string]string{"Authorization": "Bearer " + token}

	if projectID == "" {
		if st, ld, _, err := doQuotaJSON(ctx, client, http.MethodPost, "https://cloudcode-pa.googleapis.com/v1internal:loadCodeAssist", headers, map[string]any{
			"metadata": map[string]any{"ideType": 9, "platform": 0, "pluginType": 2},
		}); err == nil && st >= 200 && st < 300 && ld != nil {
			projectID = strAny(ld["cloudaicompanionProject"])
			if projectID == "" {
				if pm, ok := ld["cloudaicompanionProject"].(map[string]any); ok {
					projectID = strAny(pm["id"])
				}
			}
			if ct, ok := ld["currentTier"].(map[string]any); ok && strAny(ct["name"]) != "" {
				plan = strAny(ct["name"])
			}
		}
	}
	if projectID == "" {
		return nil, plan, fmt.Errorf("Gemini CLI project ID not available. Reconnect Gemini CLI.")
	}

	st, data, raw, err := doQuotaJSON(ctx, client, http.MethodPost, "https://cloudcode-pa.googleapis.com/v1internal:retrieveUserQuota", headers, map[string]any{
		"project": projectID,
	})
	if err != nil {
		return nil, plan, err
	}
	if st == http.StatusUnauthorized || st == http.StatusForbidden {
		return nil, plan, fmt.Errorf("Gemini CLI authentication failed. Re-authenticate connection.")
	}
	if st < 200 || st >= 300 || data == nil {
		return nil, plan, fmt.Errorf("HTTP %d: %s", st, truncateErr(raw))
	}

	var out []QuotaWindow
	if buckets, ok := data["buckets"].([]any); ok {
		for _, rb := range buckets {
			bm, ok := rb.(map[string]any)
			if !ok {
				continue
			}
			modelID := strAny(bm["modelId"])
			frac, hasFrac := numVal(bm["remainingFraction"])
			if modelID == "" || !hasFrac {
				continue
			}
			pct := math.Round(math.Max(0, math.Min(100, frac*100))*10) / 10
			out = append(out, makePercentWindow(modelID, modelID, math.Round((100-pct)*10)/10, 100, "%", normalizeResetISO(bm["resetTime"])))
		}
	}
	return out, plan, nil
}

// --- Google AI Plan (xrouter google-ai-plan.js) ---

func fetchGoogleAIPlanQuota(ctx context.Context, client *http.Client, token string) ([]QuotaWindow, string, error) {
	const plan = "Google AI Ultra"
	const quotaBase = "https://generativelanguage.googleapis.com/v1alpha/models"
	const maxModels = 16
	if strings.TrimSpace(token) == "" {
		return nil, plan, fmt.Errorf("Google AI Ultra access token not available.")
	}
	prov, ok := catalog.GetProvider("google-ai-plan")
	if !ok || len(prov.DefaultModels) == 0 {
		return nil, plan, fmt.Errorf("Google AI Ultra quota models not configured.")
	}
	models := prov.DefaultModels
	if len(models) > maxModels {
		models = models[:maxModels]
	}

	type modelRes struct {
		status int
		rows   []QuotaWindow
	}
	results := make([]modelRes, len(models))
	var wg sync.WaitGroup
	for i, m := range models {
		wg.Add(1)
		go func(idx int, mod catalog.ModelSpec) {
			defer wg.Done()
			target := fmt.Sprintf("%s/%s:getUsagePerUserQuota", quotaBase, url.PathEscape(mod.ID))
			status, body, _, err := doQuotaJSON(ctx, client, http.MethodGet, target, map[string]string{
				"Authorization": "Bearer " + token,
				"Accept":        "application/json",
				"User-Agent":    "opencode/2.5.1",
			}, nil)
			if err != nil {
				return
			}
			if status < 200 || status >= 300 || body == nil {
				results[idx] = modelRes{status: status}
				return
			}
			items, _ := body["quotaItems"].([]any)
			var rows []QuotaWindow
			for _, rawItem := range items {
				it, ok := rawItem.(map[string]any)
				if !ok || it == nil {
					continue
				}
				remPct, _ := numVal(it["remainingPercentage"])
				if remPct < 0 {
					remPct = 0
				}
				if remPct > 100 {
					remPct = 100
				}
				tp := strings.ToLower(strings.TrimSpace(strAny(it["type"])))
				named := tp != "" && tp != "tokens"
				id := mod.ID
				label := mod.Name
				if label == "" {
					label = mod.ID
				}
				if named {
					id = mod.ID + ":" + tp
					label = fmt.Sprintf("%s (%s)", label, tp)
				}
				rows = append(rows, QuotaWindow{
					ID:               id,
					Label:            label,
					Used:             100 - remPct,
					Limit:            100,
					Remaining:        remPct,
					RemainingPercent: remPct,
					ResetAt:          normalizeResetISO(it["resetTime"]),
					Unit:             "%",
				})
			}
			results[idx] = modelRes{rows: rows}
		}(i, m)
	}
	wg.Wait()

	var out []QuotaWindow
	var firstErrStatus int
	has401 := false
	for _, r := range results {
		if len(r.rows) > 0 {
			out = append(out, r.rows...)
		}
		if r.status == http.StatusUnauthorized {
			has401 = true
		}
		if r.status != 0 && firstErrStatus == 0 {
			firstErrStatus = r.status
		}
	}
	if len(out) > 0 {
		return out, plan, nil
	}
	if has401 {
		return nil, plan, fmt.Errorf("Google AI Ultra authentication failed. Reconnect the account.")
	}
	if firstErrStatus == http.StatusForbidden {
		return nil, plan, fmt.Errorf("This Google account doesn't have an eligible Google AI Ultra plan.")
	}
	if firstErrStatus != 0 {
		return nil, plan, fmt.Errorf("Google AI Ultra quota error (%d).", firstErrStatus)
	}
	return nil, plan, fmt.Errorf("Google AI Ultra returned no quota data.")
}

// --- Claude Code (xrouter claude.js) ---

func fetchClaudeQuota(ctx context.Context, client *http.Client, token string) ([]QuotaWindow, string, error) {
	status, data, raw, err := doQuotaJSON(ctx, client, http.MethodGet, "https://api.anthropic.com/api/oauth/usage?cedar_ember=1", map[string]string{
		"Authorization":     "Bearer " + token,
		"anthropic-version": "2023-06-01",
		"anthropic-beta":    "oauth-2025-04-20",
		"User-Agent":        "claude-cli/2.1.337 (external, cli)",
	}, nil)
	if err != nil {
		return nil, "Claude Code", err
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return nil, "Claude Code", fmt.Errorf("Claude Code authentication failed. Re-authenticate connection.")
	}
	if status < 200 || status >= 300 || data == nil {
		return nil, "Claude Code", fmt.Errorf("HTTP %d: %s", status, truncateErr(raw))
	}

	var out []QuotaWindow
	entries := []struct {
		key   string
		label string
	}{
		{"five_hour", "Session (5h)"},
		{"seven_day", "Weekly (7d)"},
		{"seven_day_sonnet", "Weekly Sonnet (7d)"},
		{"seven_day_opus", "Weekly Opus (7d)"},
	}
	for _, item := range entries {
		m, ok := data[item.key].(map[string]any)
		if !ok || m == nil {
			continue
		}
		usedPct, ok := numVal(m["utilization"])
		if !ok {
			continue
		}
		if usedPct > 0 && usedPct <= 1 {
			usedPct = usedPct * 100
		}
		usedPct = math.Round(math.Max(0, math.Min(100, usedPct))*10) / 10
		out = append(out, makePercentWindow(item.key, item.label, usedPct, 100, "%", normalizeResetISO(m["resets_at"])))
	}
	if limits, ok := data["limits"].([]any); ok {
		for _, rl := range limits {
			lm, ok := rl.(map[string]any)
			if !ok || strAny(lm["kind"]) != "weekly_scoped" {
				continue
			}
			pct, hasPct := numVal(lm["percent"])
			if !hasPct {
				continue
			}
			scope, _ := lm["scope"].(map[string]any)
			model, _ := scope["model"].(map[string]any)
			name := strAny(model["display_name"])
			if name == "" {
				continue
			}
			pct = math.Round(math.Max(0, math.Min(100, pct))*10) / 10
			out = append(out, makePercentWindow("weekly-"+strings.ToLower(name), "Weekly "+name+" (7d)", pct, 100, "%", normalizeResetISO(lm["resets_at"])))
		}
	}
	return out, "Claude Code", nil
}

// --- OpenAI Codex (xrouter codex.js) ---

func fetchCodexQuota(ctx context.Context, client *http.Client, conn storage.ProviderConnection, token string) ([]QuotaWindow, string, error) {
	headers := map[string]string{
		"Authorization": "Bearer " + token,
		"User-Agent":    "codex_cli_rs/0.1.0",
	}
	if conn.ProviderSpecificData != nil {
		if acct := firstNonEmptyStr(strAny(conn.ProviderSpecificData["chatgptAccountId"]), strAny(conn.ProviderSpecificData["accountId"]), strAny(conn.ProviderSpecificData["workspaceId"])); acct != "" {
			headers["ChatGPT-Account-Id"] = acct
		}
	}
	status, data, raw, err := doQuotaJSON(ctx, client, http.MethodGet, "https://chatgpt.com/backend-api/wham/usage", headers, nil)
	if err != nil {
		return nil, "", err
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return nil, "", fmt.Errorf("Codex authentication failed. Re-authenticate connection.")
	}
	if status < 200 || status >= 300 || data == nil {
		return nil, "", fmt.Errorf("HTTP %d: %s", status, truncateErr(raw))
	}

	plan := strAny(data["plan_type"])
	var out []QuotaWindow
	if rl, ok := data["rate_limit"].(map[string]any); ok {
		for _, w := range []struct {
			key   string
			label string
		}{
			{"primary_window", "5-Hour Window"},
			{"secondary_window", "Weekly Window"},
		} {
			wm, ok := rl[w.key].(map[string]any)
			if !ok || wm == nil {
				continue
			}
			usedPct, ok := numVal(wm["used_percent"])
			if !ok {
				continue
			}
			resetAt := normalizeResetISO(wm["reset_at"])
			if resetAt == "" {
				if after, ok := numVal(wm["reset_after_seconds"]); ok && after > 0 {
					resetAt = time.Now().UTC().Add(time.Duration(after) * time.Second).Format(time.RFC3339)
				}
			}
			out = append(out, makePercentWindow(w.key, w.label, usedPct, 100, "%", resetAt))
		}
	}
	if cr, ok := data["credits"].(map[string]any); ok {
		if unlim, _ := cr["unlimited"].(bool); unlim {
			out = append(out, QuotaWindow{
				ID:               "credits",
				Label:            "Credits",
				RemainingPercent: 100,
				Unlimited:        true,
			})
		} else if bal, ok := numVal(cr["balance"]); ok && bal > 0 {
			out = append(out, QuotaWindow{
				ID:               "credits",
				Label:            "Credits",
				Remaining:        bal,
				Limit:            bal,
				RemainingPercent: 100,
				Unit:             "credits",
			})
		}
	}
	return out, plan, nil
}

// --- GitHub Copilot (xrouter github.js) ---

func fetchGitHubCopilotQuota(ctx context.Context, client *http.Client, token string) ([]QuotaWindow, string, error) {
	status, data, raw, err := doQuotaJSON(ctx, client, http.MethodGet, "https://api.github.com/copilot_internal/user", map[string]string{
		"Authorization":         "token " + token,
		"X-GitHub-Api-Version":  "2022-11-28",
		"User-Agent":            "GitHubCopilotChat/0.26.7",
		"Editor-Version":        "vscode/1.100.0",
		"Editor-Plugin-Version": "copilot-chat/0.26.7",
	}, nil)
	if err != nil {
		return nil, "", err
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return nil, "", fmt.Errorf("GitHub Copilot authentication failed. Re-authenticate connection.")
	}
	if status < 200 || status >= 300 || data == nil {
		return nil, "", fmt.Errorf("HTTP %d: %s", status, truncateErr(raw))
	}

	plan := firstNonEmptyStr(strAny(data["copilot_plan"]), strAny(data["access_type_sku"]))
	var out []QuotaWindow
	if snaps, ok := data["quota_snapshots"].(map[string]any); ok && snaps != nil {
		resetAt := normalizeResetISO(data["quota_reset_date"])
		for _, spec := range []struct {
			key   string
			label string
		}{
			{"premium_interactions", "Premium Requests"},
			{"chat", "Chat"},
			{"completions", "Completions"},
		} {
			sm, ok := snaps[spec.key].(map[string]any)
			if !ok || sm == nil {
				continue
			}
			if unlim, _ := sm["unlimited"].(bool); unlim {
				out = append(out, QuotaWindow{
					ID:               spec.key,
					Label:            spec.label,
					RemainingPercent: 100,
					Unlimited:        true,
					ResetAt:          resetAt,
				})
				continue
			}
			entitlement, _ := numVal(sm["entitlement"])
			remaining, hasRem := numVal(sm["remaining"])
			pctRem, hasPct := numVal(sm["percent_remaining"])
			if !hasRem && !hasPct {
				continue
			}
			if !hasPct && entitlement > 0 {
				pctRem = (remaining / entitlement) * 100
			}
			used := math.Max(0, entitlement-remaining)
			out = append(out, QuotaWindow{
				ID:               spec.key,
				Label:            spec.label,
				Used:             used,
				Limit:            entitlement,
				Remaining:        remaining,
				RemainingPercent: math.Round(math.Max(0, math.Min(100, pctRem))*10) / 10,
				ResetAt:          resetAt,
			})
		}
		return out, plan, nil
	}

	// Free / limited plan format
	monthly, _ := data["monthly_quotas"].(map[string]any)
	usedMap, _ := data["limited_user_quotas"].(map[string]any)
	if monthly != nil || usedMap != nil {
		resetAt := normalizeResetISO(data["limited_user_reset_date"])
		for _, spec := range []struct {
			key   string
			label string
		}{
			{"chat", "Chat"},
			{"completions", "Completions"},
		} {
			lim, _ := numVal(monthly[spec.key])
			used, _ := numVal(usedMap[spec.key])
			if lim > 0 {
				out = append(out, makePercentWindow(spec.key, spec.label, used, lim, "", resetAt))
			}
		}
	}
	return out, plan, nil
}

// --- CodeBuddy CN / Intl (xrouter codebuddy-cn.js + registry) ---

func fetchCodeBuddyQuota(ctx context.Context, client *http.Client, domain, token string) ([]QuotaWindow, string, error) {
	target := "https://" + domain + "/v2/billing/meter/get-user-resource"
	headers := map[string]string{
		"Authorization":       "Bearer " + token,
		"User-Agent":          "CLI/2.108.1 CodeBuddy/2.108.1",
		"X-Product":           "SaaS",
		"X-IDE-Type":          "CLI",
		"X-IDE-Name":          "CLI",
		"x-requested-with":    "XMLHttpRequest",
		"x-codebuddy-request": "1",
		"Content-Type":        "application/json",
	}
	status, body, raw, err := doQuotaJSON(ctx, client, http.MethodPost, target, headers, "{}")
	if err != nil {
		return nil, "", err
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return nil, "", fmt.Errorf("CodeBuddy authentication failed. Re-authenticate connection.")
	}
	if status < 200 || status >= 300 || body == nil {
		return nil, "", fmt.Errorf("HTTP %d: %s", status, truncateErr(raw))
	}
	if codeVal, ok := numVal(body["code"]); ok && codeVal != 0 {
		return nil, "", fmt.Errorf("CodeBuddy quota error: %s", firstNonEmptyStr(strAny(body["msg"]), "unknown"))
	}

	dataObj, _ := body["data"].(map[string]any)
	respObj, _ := dataObj["Response"].(map[string]any)
	innerData, _ := respObj["Data"].(map[string]any)
	rawAccounts, _ := innerData["Accounts"].([]any)
	if len(rawAccounts) == 0 {
		return []QuotaWindow{}, "CodeBuddy", nil
	}

	type pkg struct {
		raw      map[string]any
		cycleEnd int64
		dedEnd   int64
		isRefill bool
	}
	const refillGapMs = int64(2 * 24 * 60 * 60 * 1000)

	var refills []pkg
	var bonuses []pkg
	for _, ra := range rawAccounts {
		m, ok := ra.(map[string]any)
		if !ok {
			continue
		}
		ceISO := normalizeResetISO(m["CycleEndTime"])
		var ceMs int64
		if t, err := time.Parse(time.RFC3339, ceISO); err == nil {
			ceMs = t.UnixMilli()
		}
		deNum, _ := numVal(m["DeductionEndTime"])
		deMs := int64(deNum)
		if deMs > 0 && deMs < 1_000_000_000_000 {
			deMs *= 1000
		}
		isRefill := ceMs > 0 && deMs > 0 && (deMs-ceMs) > refillGapMs
		item := pkg{raw: m, cycleEnd: ceMs, dedEnd: deMs, isRefill: isRefill}
		if isRefill {
			refills = append(refills, item)
		} else {
			bonuses = append(bonuses, item)
		}
	}

	sort.Slice(refills, func(i, j int) bool { return refills[i].cycleEnd < refills[j].cycleEnd })
	sort.Slice(bonuses, func(i, j int) bool { return bonuses[i].cycleEnd < bonuses[j].cycleEnd })

	var out []QuotaWindow
	seenCadence := map[string]int{}
	for idx, item := range refills {
		m := item.raw
		cadence := "Monthly"
		stISO := normalizeResetISO(m["CycleStartTime"])
		enISO := normalizeResetISO(m["CycleEndTime"])
		if t0, err0 := time.Parse(time.RFC3339, stISO); err0 == nil {
			if t1, err1 := time.Parse(time.RFC3339, enISO); err1 == nil {
				days := t1.Sub(t0).Hours() / 24
				if days <= 1.5 {
					cadence = "Daily"
				} else if days <= 10 {
					cadence = "Weekly"
				}
			}
		}
		seenCadence[cadence]++
		label := cadence
		if seenCadence[cadence] > 1 {
			label = fmt.Sprintf("%s %d", cadence, seenCadence[cadence])
		}
		used, _ := firstNum(m, "CycleCapacityUsedPrecise", "CycleCapacityUsed")
		total, _ := firstNum(m, "CycleCapacitySizePrecise", "CycleCapacitySize")
		out = append(out, makePercentWindow(fmt.Sprintf("refill-%d", idx), label, used, total, "", enISO))
	}
	for idx, item := range bonuses {
		m := item.raw
		used, _ := firstNum(m, "CapacityUsedPrecise", "CapacityUsed")
		total, _ := firstNum(m, "CapacitySizePrecise", "CapacitySize")
		out = append(out, makePercentWindow(fmt.Sprintf("bonus-%d", idx), fmt.Sprintf("Bonus Pack %d", idx+1), used, total, "", normalizeResetISO(m["CycleEndTime"])))
	}

	plan := "CodeBuddy"
	firstPkg, _ := rawAccounts[0].(map[string]any)
	if len(refills) > 0 {
		firstPkg = refills[0].raw
	}
	if firstPkg != nil {
		if pn := firstNonEmptyStr(strAny(firstPkg["PackageName"]), strAny(firstPkg["SubProductName"])); pn != "" {
			plan = pn
		}
	}
	return out, plan, nil
}

// --- FreePI (xrouter freepi.js) ---

func fetchFreePIQuota(ctx context.Context, client *http.Client, token string) ([]QuotaWindow, string, error) {
	status, stats, raw, err := doQuotaJSON(ctx, client, http.MethodGet, "https://api.freepi.ai/me/stats", map[string]string{
		"Authorization": "Bearer " + token,
	}, nil)
	if err != nil {
		return nil, "FreePI", err
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return nil, "FreePI", fmt.Errorf("FreePI does not expose quota to CLI tokens (/me/stats returns %d).", status)
	}
	if status < 200 || status >= 300 || stats == nil {
		return nil, "FreePI", fmt.Errorf("HTTP %d: %s", status, truncateErr(raw))
	}

	allowance, _ := numVal(stats["allowance_credits"])
	remaining, hasRem := numVal(stats["remaining_credits_today"])
	if !hasRem {
		remaining = allowance
	}
	usedCredits := math.Max(0, allowance-remaining)
	resetAt := normalizeResetISO(stats["refill_at"])

	out := []QuotaWindow{
		makePercentWindow("daily-credits", "Daily Credits", usedCredits, allowance, "credits", resetAt),
	}

	promptTok, _ := numVal(stats["prompt_tokens_today"])
	compTok, _ := numVal(stats["completion_tokens_today"])
	totalTokensToday := promptTok + compTok
	requestsToday, _ := numVal(stats["request_count_today"])
	if requestsToday > 0 || totalTokensToday > 0 {
		out = append(out,
			QuotaWindow{
				ID:               "tokens-today",
				Label:            "Tokens Today",
				Used:             totalTokensToday,
				RemainingPercent: 100,
				Unlimited:        true,
				Unit:             "tokens",
				ResetAt:          resetAt,
			},
			QuotaWindow{
				ID:               "requests-today",
				Label:            "Requests Today",
				Used:             requestsToday,
				RemainingPercent: 100,
				Unlimited:        true,
				Unit:             "requests",
				ResetAt:          resetAt,
			},
		)
	}

	wallet, _ := numVal(stats["credit_credits"])
	bonus, _ := numVal(stats["bonus_wallet_credits"])
	if wallet+bonus > 0 {
		out = append(out, QuotaWindow{
			ID:               "credits-wallet",
			Label:            "Credits Wallet",
			Used:             0,
			Limit:            wallet + bonus,
			Remaining:        wallet + bonus,
			RemainingPercent: 100,
			Unit:             "credits",
		})
	}

	plan := "FreePI"
	if tier := strAny(stats["tier"]); tier != "" {
		plan = fmt.Sprintf("FreePI (%s)", tier)
	}
	return out, plan, nil
}

// --- Nous Research (xrouter nous.js) ---

func fetchNousQuota(ctx context.Context, client *http.Client, token string) ([]QuotaWindow, string, error) {
	headers := map[string]string{"Authorization": "Bearer " + token}

	var (
		stateStatus, subStatus int
		billingData, subData   map[string]any
		wg                     sync.WaitGroup
	)
	wg.Add(2)
	go func() {
		defer wg.Done()
		stateStatus, billingData, _, _ = doQuotaJSON(ctx, client, http.MethodGet, "https://portal.nousresearch.com/api/billing/state", headers, nil)
	}()
	go func() {
		defer wg.Done()
		subStatus, subData, _, _ = doQuotaJSON(ctx, client, http.MethodGet, "https://portal.nousresearch.com/api/billing/subscription", headers, nil)
	}()
	wg.Wait()

	if stateStatus == http.StatusUnauthorized || stateStatus == http.StatusForbidden || subStatus == http.StatusUnauthorized || subStatus == http.StatusForbidden {
		return nil, "Nous Research", fmt.Errorf("Nous authentication failed. Re-authenticate connection.")
	}
	if (stateStatus < 200 || stateStatus >= 300) && (subStatus < 200 || subStatus >= 300) {
		code := stateStatus
		if code == 0 {
			code = subStatus
		}
		if code == 0 {
			return nil, "Nous Research", fmt.Errorf("Nous billing endpoint unreachable")
		}
		return nil, "Nous Research", fmt.Errorf("Nous billing API error (%d)", code)
	}

	tierName := "Free"
	if cur, ok := subData["current"].(map[string]any); ok && cur != nil {
		tierName = firstNonEmptyStr(strAny(cur["name"]), "Plus")
	}
	plan := fmt.Sprintf("Nous Research (%s)", tierName)
	isFreeTier := tierName == "Free"

	var out []QuotaWindow
	if isFreeTier {
		out = append(out, QuotaWindow{
			ID:               "free-models",
			Label:            "Free Models",
			RemainingPercent: 100,
			Unlimited:        true,
		})
	}
	balance, _ := numVal(billingData["balanceUsd"])
	out = append(out, QuotaWindow{
		ID:               "balance-usd",
		Label:            "Balance (USD)",
		Used:             0,
		Limit:            balance,
		Remaining:        balance,
		RemainingPercent: 100,
		Unit:             "$",
	})
	if capMap, ok := billingData["monthlyCap"].(map[string]any); ok && capMap != nil {
		spent, _ := numVal(capMap["spentThisMonthUsd"])
		limit, _ := numVal(capMap["limitUsd"])
		if limit > 0 && (!isFreeTier || spent > 0 || balance > 0) {
			out = append(out, makePercentWindow("monthly-cap", "Monthly Cap", spent, limit, "$", ""))
		}
	}
	if winMap, ok := subData["usageWindow"].(map[string]any); ok {
		keys := make([]string, 0, len(winMap))
		for k := range winMap {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			wm, ok := winMap[k].(map[string]any)
			if !ok || wm == nil {
				continue
			}
			wUsed, _ := firstNum(wm, "used", "spent")
			wLimit, _ := firstNum(wm, "limit", "cap", "total")
			wReset := firstReset(wm, "resetsAt", "resetAt", "resets_at")
			label := strings.ToUpper(k[:1]) + k[1:] + " Window"
			if wLimit <= 0 {
				out = append(out, QuotaWindow{
					ID:               "win-" + k,
					Label:            label,
					Used:             wUsed,
					RemainingPercent: 100,
					Unlimited:        true,
					ResetAt:          wReset,
				})
			} else {
				out = append(out, makePercentWindow("win-"+k, label, wUsed, wLimit, "", wReset))
			}
		}
	}
	return out, plan, nil
}

// --- OpenRouter & Vercel AI Gateway ---

func fetchOpenRouterQuota(ctx context.Context, client *http.Client, apiKey string) ([]QuotaWindow, string, error) {
	headers := map[string]string{
		"Authorization": "Bearer " + strings.TrimSpace(apiKey),
		"Accept":        "application/json",
	}
	status, keyBody, raw, err := doQuotaJSON(ctx, client, http.MethodGet, "https://openrouter.ai/api/v1/key", headers, nil)
	if err != nil {
		return nil, "OpenRouter", err
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return nil, "OpenRouter", fmt.Errorf("OpenRouter authentication failed. Check API key.")
	}
	if status < 200 || status >= 300 || keyBody == nil {
		return nil, "OpenRouter", fmt.Errorf("HTTP %d: %s", status, truncateErr(raw))
	}
	keyData, _ := keyBody["data"].(map[string]any)
	if keyData == nil {
		return nil, "OpenRouter", fmt.Errorf("OpenRouter usage response was missing data.")
	}

	out := []QuotaWindow{}
	isFreeTier, _ := keyData["is_free_tier"].(bool)
	if !isFreeTier {
		cStatus, cData, _, cErr := doQuotaJSON(ctx, client, http.MethodGet, "https://openrouter.ai/api/v1/credits", headers, nil)
		if cErr == nil && cStatus >= 200 && cStatus < 300 && cData != nil {
			inner, _ := cData["data"].(map[string]any)
			if inner == nil {
				inner = cData
			}
			total, hasTotal := firstNum(inner, "total_credits", "balance", "credit_balance", "limit")
			usage, _ := firstNum(inner, "total_usage", "used", "spent", "usage")
			if hasTotal {
				out = append(out, makePercentWindow("credits", "Credits", math.Round(usage*10000)/10000, math.Round(total*10000)/10000, "$", ""))
			}
		}
		if budget, ok := keyData["effective_budget"].(map[string]any); ok && budget != nil {
			limitUSD, hasLimit := numVal(budget["limit_usd"])
			spendUSD, _ := numVal(budget["spend_usd"])
			if hasLimit && limitUSD > 0 {
				out = append(out, makePercentWindow("budget", "Budget", math.Round(spendUSD*10000)/10000, math.Round(limitUSD*10000)/10000, "$", normalizeResetISO(budget["resets_at"])))
			}
		}
	}

	if fr, ok := keyData["free_model_daily_requests"].(map[string]any); ok && fr != nil {
		limit, _ := numVal(fr["limit"])
		used, _ := numVal(fr["used"])
		now := time.Now().UTC()
		nextMidnight := time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, time.UTC).Format(time.RFC3339)
		out = append(out, makePercentWindow("free_requests", "Free requests", used, limit, "requests", nextMidnight))
	}

	return out, "OpenRouter", nil
}

func fetchVercelGatewayQuota(ctx context.Context, client *http.Client, apiKey string) ([]QuotaWindow, string, error) {
	status, data, raw, err := doQuotaJSON(ctx, client, http.MethodGet, "https://ai-gateway.vercel.sh/v1/credits", map[string]string{
		"Authorization": "Bearer " + apiKey,
	}, nil)
	if err != nil {
		return nil, "", err
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return nil, "", fmt.Errorf("Vercel AI Gateway API key invalid or expired.")
	}
	if status < 200 || status >= 300 || data == nil {
		return nil, "", fmt.Errorf("HTTP %d: %s", status, truncateErr(raw))
	}
	bal, _ := numVal(data["balance"])
	used, _ := numVal(data["total_used"])
	total := bal + used
	if total <= 0 {
		return []QuotaWindow{}, "Pay-as-you-go", nil
	}
	return []QuotaWindow{
		makePercentWindow("balance", "Balance ($)", math.Round(used*100)/100, math.Round(total*100)/100, "$", ""),
	}, "Pay-as-you-go", nil
}

// --- Kilo Code ---

func fetchKiloCodeQuota(ctx context.Context, client *http.Client, token string) ([]QuotaWindow, string, error) {
	status, data, raw, err := doQuotaJSON(ctx, client, http.MethodGet, "https://api.kilo.ai/api/profile", map[string]string{
		"Authorization": "Bearer " + token,
	}, nil)
	if err != nil {
		return nil, "", err
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return nil, "", fmt.Errorf("Kilo Code authentication failed. Re-authenticate connection.")
	}
	if status < 200 || status >= 300 || data == nil {
		return nil, "", fmt.Errorf("HTTP %d: %s", status, truncateErr(raw))
	}
	used, _ := firstNum(data, "usedCredits", "used")
	limit, hasLim := firstNum(data, "totalCredits", "limit")
	bal, hasBal := firstNum(data, "balance", "credits")
	if !hasLim && hasBal {
		limit = used + bal
		hasLim = true
	}
	if !hasLim {
		return []QuotaWindow{}, "", nil
	}
	return []QuotaWindow{makePercentWindow("credits", "Credits", used, limit, "credits", "")}, "", nil
}

// --- Kimi Coding (xrouter kimi.js) ---

func fetchKimiQuota(ctx context.Context, client *http.Client, conn storage.ProviderConnection, secret string) ([]QuotaWindow, string, error) {
	headers := map[string]string{"Content-Type": "application/json"}
	if strings.EqualFold(conn.AuthType, "oauth") && strings.TrimSpace(conn.APIKey) == "" {
		headers["Authorization"] = "Bearer " + secret
		if conn.ProviderSpecificData != nil {
			if did := strAny(conn.ProviderSpecificData["deviceId"]); did != "" {
				headers["X-Msh-Device-Id"] = did
			}
		}
		headers["X-Msh-Platform"] = "kimi_cli"
		headers["X-Msh-Version"] = "1.3.0"
	} else {
		headers["x-api-key"] = secret
	}

	status, data, raw, err := doQuotaJSON(ctx, client, http.MethodGet, "https://api.kimi.com/coding/v1/usages", headers, nil)
	if err != nil {
		return nil, "Kimi Coding", err
	}
	if status == http.StatusUnauthorized {
		return nil, "Kimi Coding", fmt.Errorf("Kimi authentication expired. Please re-authorize.")
	}
	if status < 200 || status >= 300 || data == nil {
		return nil, "Kimi Coding", fmt.Errorf("HTTP %d: %s", status, truncateErr(raw))
	}

	var out []QuotaWindow
	if uObj, ok := data["usage"].(map[string]any); ok {
		lim, _ := firstNum(uObj, "limit", "Limit")
		used, _ := firstNum(uObj, "used", "Used")
		rem, hasRem := firstNum(uObj, "remaining", "Remaining")
		if lim > 0 {
			if hasRem {
				used = math.Max(0, lim-rem)
			}
			out = append(out, makePercentWindow("weekly", "Weekly", used, lim, "", firstReset(uObj, "resetTime", "ResetTime", "reset_at", "resetAt")))
		}
	}
	if limits, ok := data["limits"].([]any); ok {
		for idx, item := range limits {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			detail, _ := m["detail"].(map[string]any)
			if detail == nil {
				detail = m
			}
			lim, _ := firstNum(detail, "limit", "Limit", "total")
			rem, hasRem := firstNum(detail, "remaining", "Remaining", "remain")
			used, hasUsed := firstNum(detail, "used", "Used")
			if !hasUsed && hasRem && lim > 0 {
				used = math.Max(0, lim-rem)
			}
			if lim > 0 {
				label := firstNonEmptyStr(strAny(m["window"]), "Ratelimit")
				out = append(out, makePercentWindow(fmt.Sprintf("kimi-%d", idx), label, used, lim, "", firstReset(detail, "resetTime", "reset_at", "resetAt")))
			}
		}
	}

	plan := "Kimi Coding"
	if userObj, ok := data["user"].(map[string]any); ok {
		if mem, ok := userObj["membership"].(map[string]any); ok {
			switch strAny(mem["level"]) {
			case "LEVEL_BASIC":
				plan = "Moderato"
			case "LEVEL_INTERMEDIATE":
				plan = "Allegretto"
			case "LEVEL_ADVANCED":
				plan = "Allegro"
			case "LEVEL_STANDARD":
				plan = "Vivace"
			}
		}
	}
	return out, plan, nil
}

// --- Zai GLM & ZCode (xrouter glm.js + zcode.js) ---

func fetchGLMQuota(ctx context.Context, client *http.Client, isCN bool, conn storage.ProviderConnection, token string) ([]QuotaWindow, string, error) {
	if conn.ProviderSpecificData != nil && strAny(conn.ProviderSpecificData["zcodeJwtToken"]) != "" {
		if zQuotas, zPlan, err := fetchZCodeQuota(ctx, client, conn, strAny(conn.ProviderSpecificData["zcodeJwtToken"])); err == nil && len(zQuotas) > 0 {
			return zQuotas, zPlan, nil
		}
	}
	target := "https://api.z.ai/api/monitor/usage/quota/limit"
	if isCN {
		target = "https://open.bigmodel.cn/api/monitor/usage/quota/limit"
	}
	status, data, raw, err := doQuotaJSON(ctx, client, http.MethodGet, target, map[string]string{
		"Authorization": "Bearer " + token,
	}, nil)
	if err != nil {
		return nil, "", err
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return nil, "", fmt.Errorf("Zai GLM authentication failed. Re-authenticate connection.")
	}
	if status < 200 || status >= 300 || data == nil {
		return nil, "", fmt.Errorf("HTTP %d: %s", status, truncateErr(raw))
	}
	if okFlag, exists := data["success"].(bool); exists && !okFlag {
		return []QuotaWindow{}, "None", fmt.Errorf("%s", firstNonEmptyStr(strAny(data["msg"]), strAny(data["message"]), "No coding plan active"))
	}

	inner, _ := data["data"].(map[string]any)
	if inner == nil {
		inner = data
	}
	limits, _ := inner["limits"].([]any)
	var out []QuotaWindow
	for idx, item := range limits {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		typ := strAny(m["type"])
		if typ != "TOKENS_LIMIT" && typ != "CREDIT_LIMIT" {
			continue
		}
		unitNum, _ := numVal(m["unit"])
		numAmt, _ := numVal(m["number"])
		label := "Tokens"
		if unitNum == 3 {
			label = fmt.Sprintf("Session (%gh)", numAmt)
		} else if unitNum == 6 {
			label = "Weekly (7d)"
		} else if typ != "TOKENS_LIMIT" {
			label = fmt.Sprintf("Limit (%g)", numAmt)
		}
		pctUsed, _ := numVal(m["percentage"])
		out = append(out, makePercentWindow(fmt.Sprintf("glm-%d", idx), label, pctUsed, 100, "%", normalizeResetISO(m["nextResetTime"])))
	}
	return out, strAny(inner["level"]), nil
}

func fetchZCodeQuota(ctx context.Context, client *http.Client, conn storage.ProviderConnection, jwtToken string) ([]QuotaWindow, string, error) {
	deviceMid := ""
	if conn.ProviderSpecificData != nil {
		deviceMid = firstNonEmptyStr(strAny(conn.ProviderSpecificData["deviceId"]), strAny(conn.ProviderSpecificData["deviceMid"]))
	}
	if deviceMid == "" {
		sum := sha256.Sum256([]byte(firstNonEmptyStr(conn.ID, "zcode")))
		h := hex.EncodeToString(sum[:16])
		deviceMid = fmt.Sprintf("%s-%s-%s-%s-%s", h[:8], h[8:12], h[12:16], h[16:20], h[20:32])
	}
	target := "https://zcode.z.ai/api/v1/zcode-plan/billing/balance?app_version=3.16.3"
	status, body, raw, err := doQuotaJSON(ctx, client, http.MethodGet, target, map[string]string{
		"Authorization":       "Bearer " + jwtToken,
		"User-Agent":          "ZCode/3.16.3",
		"X-ZCode-App-Version": "3.16.3",
		"X-Device-Mid":        deviceMid,
	}, nil)
	if err != nil {
		return nil, "ZCode", err
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return nil, "ZCode", fmt.Errorf("ZCode authentication failed. Re-authenticate connection.")
	}
	if status < 200 || status >= 300 || body == nil {
		return nil, "ZCode", fmt.Errorf("HTTP %d: %s", status, truncateErr(raw))
	}
	inner, _ := body["data"].(map[string]any)
	balances, _ := inner["balances"].([]any)
	var out []QuotaWindow
	for idx, rb := range balances {
		bm, ok := rb.(map[string]any)
		if !ok {
			continue
		}
		total, hasTotal := numVal(bm["total_units"])
		used, _ := numVal(bm["used_units"])
		if !hasTotal || total <= 0 {
			continue
		}
		label := firstNonEmptyStr(strAny(bm["show_name"]), strAny(bm["entitlement_id"]), fmt.Sprintf("Quota %d", idx+1))
		out = append(out, makePercentWindow(fmt.Sprintf("zcode-%d", idx), label, used, total, "tokens", normalizeResetISO(bm["expires_at"])))
	}
	return out, "Start Plan", nil
}

// --- MiniMax Code (xrouter minimaxCodeUsage.js) ---

func minimaxMD5(s string) string {
	sum := md5.Sum([]byte(s))
	return hex.EncodeToString(sum[:])
}

func fetchMiniMaxCodeQuota(ctx context.Context, client *http.Client, isGlobal bool, conn storage.ProviderConnection, access string) ([]QuotaWindow, string, error) {
	agentHost := "https://agent.minimaxi.com"
	platformHost := "https://www.minimaxi.com"
	lang := "zh"
	if isGlobal {
		agentHost = "https://agent.minimax.io"
		platformHost = "https://platform.minimax.io"
		lang = "en"
	}
	const signSecret = "I*7Cf%WZ#S&%1RlZJ&C2"

	signedReq := func(path, userID string, bodyObj any) (int, map[string]any, string, error) {
		nowMs := time.Now().UnixMilli()
		ts := nowMs / 1000
		_, offsetSec := time.Now().Zone()
		q := url.Values{}
		q.Set("device_platform", "mcode")
		q.Set("biz_id", "3")
		q.Set("app_id", "3001")
		q.Set("version_code", "22201")
		q.Set("unix", strconv.FormatInt(nowMs, 10))
		q.Set("timezone_offset", strconv.Itoa(offsetSec))
		q.Set("sys_language", lang)
		q.Set("lang", lang)
		q.Set("device_id", "0")
		q.Set("os_name", runtime.GOOS)
		q.Set("browser_name", "mcode")
		uid := strings.TrimSpace(userID)
		if uid == "" {
			uid = "0"
		}
		q.Set("user_id", uid)
		q.Set("client", "mcode")
		at := path + "?" + q.Encode()
		fullURL := agentHost + at

		method := http.MethodGet
		jsonBody := ""
		if bodyObj != nil {
			method = http.MethodPost
			rawBytes, _ := json.Marshal(bodyObj)
			jsonBody = string(rawBytes)
		}
		yyPayload := "{}"
		sigSuffix := ""
		if jsonBody != "" {
			yyPayload = jsonBody
			sigSuffix = jsonBody
		}
		headers := map[string]string{
			"Accept":        "application/json",
			"Content-Type":  "application/json",
			"User-Agent":    "MiniMaxCode",
			"Authorization": "Bearer " + access,
			"yy":            minimaxMD5(url.QueryEscape(at) + "_" + yyPayload + minimaxMD5(strconv.FormatInt(nowMs, 10)) + "ooui"),
			"x-timestamp":   strconv.FormatInt(ts, 10),
			"x-signature":   minimaxMD5(strconv.FormatInt(ts, 10) + signSecret + sigSuffix),
		}
		var reqBody any
		if jsonBody != "" {
			reqBody = jsonBody
		}
		return doQuotaJSON(ctx, client, method, fullURL, headers, reqBody)
	}

	userID := ""
	if conn.ProviderSpecificData != nil {
		userID = strAny(conn.ProviderSpecificData["realUserID"])
	}
	if userID == "" {
		st, env, _, err := signedReq("/v1/api/user/info", "", nil)
		if err != nil {
			return nil, "", err
		}
		if st == http.StatusUnauthorized || st == http.StatusForbidden {
			return nil, "", fmt.Errorf("MiniMax Code authentication failed. Re-authenticate connection.")
		}
		if d, ok := env["data"].(map[string]any); ok {
			if u, ok := d["userInfo"].(map[string]any); ok {
				userID = firstNonEmptyStr(strAny(u["realUserID"]), strAny(u["real_user_id"]))
			}
		}
	}

	opGroupID := ""
	tier := ""
	hasTokenPlan := false
	var balanceVal float64
	hasBalance := false

	stMem, memEnv, _, err := signedReq("/matrix/api/v1/commerce/get_membership_info", userID, map[string]any{})
	if err == nil && stMem >= 200 && stMem < 300 && memEnv != nil {
		d, _ := memEnv["data"].(map[string]any)
		if d == nil {
			d = memEnv
		}
		if ht, ok := d["has_token_plan"].(bool); ok {
			hasTokenPlan = ht
		}
		opGroupID = strAny(d["op_group_id"])
		tier = strAny(d["token_plan_tier"])
		if sum, ok := d["op_credit_summary"].(map[string]any); ok {
			if b, ok := numVal(sum["total_remaining_amount"]); ok {
				balanceVal = b
				hasBalance = true
			}
		}
		if !hasBalance {
			if b, ok := numVal(d["opcredit_balance"]); ok {
				balanceVal = b
				hasBalance = true
			}
		}
	}

	var out []QuotaWindow
	if hasBalance {
		out = append(out, QuotaWindow{
			ID:               "credits",
			Label:            "Credits",
			Used:             0,
			Limit:            balanceVal,
			Remaining:        balanceVal,
			RemainingPercent: 100,
			Unit:             "credits",
		})
	}
	if hasTokenPlan && opGroupID != "" {
		hdrs := map[string]string{
			"Authorization": "Bearer " + access,
			"X-Group-Id":    opGroupID,
		}
		if st, body, _, err := doQuotaJSON(ctx, client, http.MethodGet, platformHost+"/v1/api/openplatform/coding_plan/remains", hdrs, nil); err == nil && st >= 200 && st < 300 && body != nil {
			if arr, ok := body["model_remains"].([]any); ok {
				for idx, rk := range arr {
					km, ok := rk.(map[string]any)
					if !ok {
						continue
					}
					if leftPct, ok := numVal(km["current_interval_remaining_percent"]); ok {
						out = append(out, makePercentWindow(fmt.Sprintf("mplan-5h-%d", idx), "5 Hours", 100-leftPct, 100, "%", normalizeResetISO(km["end_time"])))
					}
					if wkLeft, ok := numVal(km["current_weekly_remaining_percent"]); ok {
						out = append(out, makePercentWindow(fmt.Sprintf("mplan-7d-%d", idx), "7 Days", 100-wkLeft, 100, "%", normalizeResetISO(km["weekly_end_time"])))
					}
				}
			}
		}
	}
	plan := "Free"
	if hasTokenPlan {
		plan = firstNonEmptyStr("M Plan "+tier, "M Plan")
	}
	return out, strings.TrimSpace(plan), nil
}

// --- Cursor IDE (xrouter cursor.js) ---

func fetchCursorQuota(ctx context.Context, client *http.Client, token string) ([]QuotaWindow, string, error) {
	status, data, raw, err := doQuotaJSON(ctx, client, http.MethodPost, "https://api2.cursor.sh/aiserver.v1.DashboardService/GetCurrentPeriodUsage", map[string]string{
		"Authorization": "Bearer " + token,
	}, "{}")
	if err != nil {
		return nil, "", err
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return nil, "", fmt.Errorf("Cursor authentication failed. Re-authenticate connection.")
	}
	if status < 200 || status >= 300 || data == nil {
		return nil, "", fmt.Errorf("HTTP %d: %s", status, truncateErr(raw))
	}
	resetAt := normalizeResetISO(data["billingCycleEnd"])
	var out []QuotaWindow
	if pu, ok := data["planUsage"].(map[string]any); ok {
		limitCents, _ := numVal(pu["limit"])
		usedCents, hasUsed := firstNum(pu, "includedSpend", "totalSpend")
		if limitCents > 0 && hasUsed {
			out = append(out, makePercentWindow("plan-usd", "Plan (USD)", math.Round(usedCents)/100, math.Round(limitCents)/100, "$", resetAt))
		} else if pctUsed, ok := numVal(pu["totalPercentUsed"]); ok {
			out = append(out, makePercentWindow("included", "Included usage", pctUsed, 100, "%", resetAt))
		}
		if autoPct, ok := numVal(pu["autoPercentUsed"]); ok {
			out = append(out, makePercentWindow("auto-pct", "Auto models (%)", autoPct, 100, "%", resetAt))
		}
		if apiPct, ok := numVal(pu["apiPercentUsed"]); ok {
			out = append(out, makePercentWindow("api-pct", "Named models (%)", apiPct, 100, "%", resetAt))
		}
	}
	return out, "", nil
}

// --- Qoder / Qoder CN (xrouter misc.js) ---

func fetchQoderQuota(ctx context.Context, client *http.Client, host, token string) ([]QuotaWindow, string, error) {
	status, body, raw, err := doQuotaJSON(ctx, client, http.MethodGet, "https://"+host+"/api/v2/quota/usage", map[string]string{
		"Authorization": "Bearer " + token,
	}, nil)
	if err != nil {
		return nil, "", err
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return nil, "", fmt.Errorf("Qoder authentication failed. Re-authenticate connection.")
	}
	if status < 200 || status >= 300 || body == nil {
		return nil, "", fmt.Errorf("HTTP %d: %s", status, truncateErr(raw))
	}
	const neverExpiresSentinel = int64(253402214400000)
	resetAt := ""
	if exp, ok := numVal(body["expiresAt"]); ok && int64(exp) > 0 && int64(exp) != neverExpiresSentinel {
		resetAt = normalizeResetISO(exp)
	}
	var out []QuotaWindow
	for _, item := range []struct {
		key   string
		label string
	}{
		{"userQuota", "User Quota"},
		{"orgResourcePackage", "Org Package"},
		{"addOnQuota", "Add-On Credits"},
	} {
		qm, ok := body[item.key].(map[string]any)
		if !ok || qm == nil {
			continue
		}
		total, _ := numVal(qm["total"])
		used, _ := numVal(qm["used"])
		if total > 0 {
			r := resetAt
			if item.key == "addOnQuota" {
				r = ""
			}
			out = append(out, makePercentWindow(item.key, item.label, used, total, strAny(qm["unit"]), r))
		}
	}
	return out, "", nil
}

// --- Kiro AI (xrouter kiro.js) ---

func fetchKiroQuota(ctx context.Context, client *http.Client, conn storage.ProviderConnection, token string) ([]QuotaWindow, string, error) {
	headers := map[string]string{"Authorization": "Bearer " + token}
	if conn.ProviderSpecificData != nil {
		switch strAny(conn.ProviderSpecificData["authMethod"]) {
		case "api_key":
			headers["tokentype"] = "API_KEY"
		case "external_idp":
			headers["TokenType"] = "EXTERNAL_IDP"
		}
	}
	target := "https://codewhisperer.us-east-1.amazonaws.com/getUsageLimits?isEmailRequired=true&origin=AI_EDITOR&resourceType=AGENTIC_REQUEST"
	status, data, raw, err := doQuotaJSON(ctx, client, http.MethodGet, target, headers, nil)
	if err != nil {
		return nil, "", err
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return nil, "", fmt.Errorf("Kiro authentication failed. Re-authenticate connection.")
	}
	if status < 200 || status >= 300 || data == nil {
		return nil, "", fmt.Errorf("HTTP %d: %s", status, truncateErr(raw))
	}
	resetAt := firstReset(data, "nextDateReset", "resetDate")
	var out []QuotaWindow
	if list, ok := data["usageBreakdownList"].([]any); ok {
		for idx, item := range list {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			used, _ := firstNum(m, "currentUsageWithPrecision", "currentUsage")
			limit, _ := firstNum(m, "usageLimitWithPrecision", "usageLimit")
			if limit > 0 {
				label := firstNonEmptyStr(strAny(m["displayName"]), strAny(m["resourceType"]), fmt.Sprintf("Quota %d", idx+1))
				out = append(out, makePercentWindow(fmt.Sprintf("kiro-%d", idx), label, used, limit, "", resetAt))
			}
		}
	}
	plan := "Kiro"
	if sub, ok := data["subscriptionInfo"].(map[string]any); ok {
		plan = firstNonEmptyStr(strAny(sub["subscriptionTitle"]), plan)
	}
	return out, plan, nil
}

// --- Zed (xrouter zed.js) ---

func fetchZedQuota(ctx context.Context, client *http.Client, conn storage.ProviderConnection, token string) ([]QuotaWindow, string, error) {
	uid := ""
	sysID := ""
	if conn.ProviderSpecificData != nil {
		uid = strAny(conn.ProviderSpecificData["userId"])
		sysID = strAny(conn.ProviderSpecificData["systemId"])
	}
	if uid == "" {
		return nil, "Zed", fmt.Errorf("Zed userId missing. Re-authenticate connection.")
	}
	headers := map[string]string{"Authorization": uid + " " + token}
	if sysID != "" {
		headers["x-zed-system-id"] = sysID
	}
	status, data, raw, err := doQuotaJSON(ctx, client, http.MethodGet, "https://cloud.zed.dev/client/users/me", headers, nil)
	if err != nil {
		return nil, "Zed", err
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return nil, "Zed", fmt.Errorf("Zed authentication failed. Re-authenticate connection.")
	}
	if status < 200 || status >= 300 || data == nil {
		return nil, "Zed", fmt.Errorf("HTTP %d: %s", status, truncateErr(raw))
	}
	planMap, _ := data["plan"].(map[string]any)
	planName := firstNonEmptyStr(strAny(planMap["plan_v3"]), strAny(planMap["plan_v2"]), strAny(planMap["plan"]), "Zed")
	subPeriod, _ := planMap["subscription_period"].(map[string]any)
	resetAt := normalizeResetISO(subPeriod["ended_at"])

	usageMap, _ := planMap["usage"].(map[string]any)
	var out []QuotaWindow
	for _, spec := range []struct {
		key   string
		label string
	}{
		{"edit_predictions", "Edit Predictions"},
		{"model_requests", "Hosted Model Requests"},
	} {
		bm, ok := usageMap[spec.key].(map[string]any)
		if !ok || bm == nil {
			continue
		}
		used, _ := numVal(bm["used"])
		if limStr, ok := bm["limit"].(string); ok && strings.EqualFold(limStr, "unlimited") {
			out = append(out, QuotaWindow{
				ID:               spec.key,
				Label:            spec.label,
				Used:             used,
				RemainingPercent: 100,
				Unlimited:        true,
				ResetAt:          resetAt,
			})
			continue
		}
		if limMap, ok := bm["limit"].(map[string]any); ok {
			if unlim, _ := limMap["unlimited"].(bool); unlim {
				out = append(out, QuotaWindow{
					ID:               spec.key,
					Label:            spec.label,
					Used:             used,
					RemainingPercent: 100,
					Unlimited:        true,
					ResetAt:          resetAt,
				})
				continue
			}
			if limVal, ok := firstNum(limMap, "limited", "Limited"); ok && limVal > 0 {
				out = append(out, makePercentWindow(spec.key, spec.label, used, limVal, "", resetAt))
			}
		} else if limVal, ok := numVal(bm["limit"]); ok && limVal > 0 {
			out = append(out, makePercentWindow(spec.key, spec.label, used, limVal, "", resetAt))
		}
	}
	return out, planName, nil
}

// --- Grok CLI (xrouter grok-cli.js) ---

func fetchGrokCLIQuota(ctx context.Context, client *http.Client, conn storage.ProviderConnection, token string) ([]QuotaWindow, string, error) {
	headers := map[string]string{
		"Authorization":           "Bearer " + token,
		"User-Agent":              "grok-pager/0.2.93 grok-shell/0.2.93 (linux; x86_64)",
		"x-xai-token-auth":        "xai-grok-cli",
		"x-grok-client-version":   "0.2.93",
		"x-grok-client-mode":      "headless",
	}
	status, data, raw, err := doQuotaJSON(ctx, client, http.MethodGet, "https://cli-chat-proxy.grok.com/v1/billing?format=credits", headers, nil)
	if err != nil {
		return nil, "Grok Build", err
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return nil, "Grok Build", fmt.Errorf("Grok CLI authentication failed. Re-authenticate connection.")
	}
	if status < 200 || status >= 300 || data == nil {
		return nil, "Grok Build", fmt.Errorf("HTTP %d: %s", status, truncateErr(raw))
	}
	cfgMap, _ := data["config"].(map[string]any)
	if cfgMap == nil {
		return []QuotaWindow{}, "Grok Build", nil
	}
	unwrap := func(v any) float64 {
		if m, ok := v.(map[string]any); ok {
			if n, ok := numVal(m["val"]); ok {
				return n
			}
		}
		n, _ := numVal(v)
		return n
	}
	capVal := unwrap(cfgMap["onDemandCap"])
	usedVal := unwrap(cfgMap["onDemandUsed"])
	prepaid := unwrap(cfgMap["prepaidBalance"])
	period, _ := cfgMap["currentPeriod"].(map[string]any)
	resetAt := firstReset(period, "end")
	if resetAt == "" {
		resetAt = firstReset(cfgMap, "billingPeriodEnd")
	}

	var out []QuotaWindow
	if capVal > 0 {
		out = append(out, makePercentWindow("ondemand", "On-Demand Cap", usedVal, capVal, "", resetAt))
	}
	if prepaid > 0 {
		out = append(out, QuotaWindow{
			ID:               "prepaid",
			Label:            "Prepaid Balance",
			Used:             0,
			Limit:            prepaid,
			Remaining:        prepaid,
			RemainingPercent: 100,
			Unit:             "credits",
		})
	}
	return out, "Grok Build", nil
}

// --- OpenCode Go (xrouter opencode-go.js) ---

func fetchOpenCodeGoQuota(ctx context.Context, client *http.Client, apiKey string) ([]QuotaWindow, string, error) {
	status, data, raw, err := doQuotaJSON(ctx, client, http.MethodGet, "https://opencode.ai/zen/go/v1/usage", map[string]string{
		"Authorization": "Bearer " + apiKey,
	}, nil)
	if err != nil {
		return nil, "OpenCode Go", err
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return nil, "OpenCode Go", fmt.Errorf("OpenCode Go authentication failed. Check API key.")
	}
	if status < 200 || status >= 300 || data == nil {
		return nil, "OpenCode Go", fmt.Errorf("HTTP %d: %s", status, truncateErr(raw))
	}
	usageMap, _ := data["usage"].(map[string]any)
	var out []QuotaWindow
	for _, spec := range []struct {
		key   string
		label string
	}{
		{"rolling", "Rolling"},
		{"weekly", "Weekly"},
		{"monthly", "Monthly"},
	} {
		qm, ok := usageMap[spec.key].(map[string]any)
		if !ok || qm == nil {
			continue
		}
		pct, ok := numVal(qm["percent"])
		if !ok {
			continue
		}
		out = append(out, makePercentWindow(spec.key, spec.label, math.Max(0, math.Min(100, pct)), 100, "%", normalizeResetISO(qm["resetsAt"])))
	}
	return out, "OpenCode Go", nil
}

// --- Ollama Cloud (xrouter misc.js) ---

func fetchOllamaQuota(ctx context.Context, client *http.Client, apiKey string) ([]QuotaWindow, string, error) {
	headers := map[string]string{"Authorization": "Bearer " + apiKey}
	status, data, raw, err := doQuotaJSON(ctx, client, http.MethodGet, "https://ollama.com/api/usage", headers, nil)
	if err != nil {
		return nil, "Ollama Cloud", err
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return nil, "Ollama Cloud", fmt.Errorf("Ollama Cloud API key invalid or expired.")
	}
	if status < 200 || status >= 300 {
		return nil, "Ollama Cloud", fmt.Errorf("HTTP %d: %s", status, truncateErr(raw))
	}
	var out []QuotaWindow
	if limits, ok := data["limits"].(map[string]any); ok {
		for _, spec := range []struct {
			key   string
			label string
		}{
			{"session", "Session (5h)"},
			{"weekly", "Weekly (7d)"},
			{"monthly", "Monthly"},
		} {
			lm, ok := limits[spec.key].(map[string]any)
			if !ok {
				continue
			}
			ratio, ok := numVal(lm["usage"])
			if !ok {
				continue
			}
			usedPct := math.Round(math.Max(0, math.Min(1, ratio)) * 100)
			out = append(out, makePercentWindow(spec.key, spec.label, usedPct, 100, "%", ""))
		}
	}
	if len(out) == 0 {
		if st, bal, _, err := doQuotaJSON(ctx, client, http.MethodGet, "https://ollama.com/api/balance", headers, nil); err == nil && st >= 200 && st < 300 && bal != nil {
			if inc, ok := bal["included"].(map[string]any); ok {
				for _, spec := range []struct {
					key   string
					label string
				}{
					{"session", "Session (5h)"},
					{"weekly", "Weekly (7d)"},
				} {
					sm, ok := inc[spec.key].(map[string]any)
					if !ok {
						continue
					}
					if remPct, ok := numVal(sm["remaining_percent"]); ok {
						remPct = math.Max(0, math.Min(100, remPct))
						out = append(out, makePercentWindow(spec.key, spec.label, math.Round((100-remPct)*100)/100, 100, "%", normalizeResetISO(sm["resets_at"])))
					}
				}
			}
		}
	}
	return out, "Ollama Cloud", nil
}

// --- ADCode (xrouter adcode.js) ---

func fetchAdcodeQuota(ctx context.Context, client *http.Client, conn storage.ProviderConnection, token string) ([]QuotaWindow, string, error) {
	recipe, err := getAdcodeRecipe()
	if err != nil {
		return nil, "ADCode Free", err
	}
	if recipe.UsageURL == "" {
		return nil, "ADCode Free", fmt.Errorf("ADCode usage endpoint unavailable")
	}
	idTok, tokErr := resolveAdcodeIDToken(ctx, client, &conn, false)
	if tokErr != nil {
		if token != "" && strings.HasPrefix(token, "eyJ") {
			idTok = token
		} else {
			return nil, "ADCode Free", tokErr
		}
	}

	status, body, raw, err := doQuotaJSON(ctx, client, http.MethodGet, recipe.UsageURL, buildAdcodeUsageHeaders(idTok, recipe.UA), nil)
	if err != nil {
		return nil, "ADCode Free", err
	}
	if status == http.StatusUnauthorized {
		if freshTok, fErr := resolveAdcodeIDToken(ctx, client, &conn, true); fErr == nil && freshTok != "" {
			status, body, raw, err = doQuotaJSON(ctx, client, http.MethodGet, recipe.UsageURL, buildAdcodeUsageHeaders(freshTok, recipe.UA), nil)
			if err != nil {
				return nil, "ADCode Free", err
			}
		}
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		if errObj, ok := body["error"].(map[string]any); ok {
			if strAny(errObj["code"]) == "verify-account" {
				return nil, "ADCode Free", fmt.Errorf("ADCode account requires email/Google verification.")
			}
			if msg := strAny(errObj["message"]); msg != "" {
				return nil, "ADCode Free", fmt.Errorf("%s", msg)
			}
		}
		return nil, "ADCode Free", fmt.Errorf("ADCode auth failed (%d)", status)
	}
	if status < 200 || status >= 300 || body == nil {
		return nil, "ADCode Free", fmt.Errorf("HTTP %d: %s", status, truncateErr(raw))
	}

	plan := "ADCode Free"
	if wallet, ok := body["wallet"].(map[string]any); ok {
		if promo, ok := wallet["promo"].(map[string]any); ok {
			if pname := strAny(promo["name"]); pname != "" {
				plan = fmt.Sprintf("ADCode Free (%s promo)", pname)
			}
		}
	}

	out := []QuotaWindow{}
	appendPool := func(id, label string, pool map[string]any) {
		if pool == nil {
			return
		}
		limit, _ := numVal(pool["limit"])
		if limit <= 0 {
			return
		}
		used, _ := numVal(pool["used"])
		rem, hasRem := numVal(pool["remaining"])
		if !hasRem {
			rem = math.Max(0, limit-used)
		}
		if used == 0 && rem < limit {
			used = math.Max(0, limit-rem)
		}
		resetAt := normalizeResetISO(pool["resetsAt"])
		out = append(out, makePercentWindow(id, label, used, limit, "", resetAt))
	}

	if credits, ok := body["credits"].(map[string]any); ok {
		if sess, ok := credits["session"].(map[string]any); ok {
			appendPool("session-5h", "Session (5h)", sess)
		}
		if weekly, ok := credits["weekly"].(map[string]any); ok {
			appendPool("weekly", "Weekly", weekly)
		}
	}
	if tokensMap, ok := body["tokens"].(map[string]any); ok {
		if freeTok, ok := tokensMap["free"].(map[string]any); ok {
			appendPool("free-tokens", "Free Tokens", freeTok)
		}
	}

	if blocked, ok := body["blocked"].(bool); ok && blocked {
		return out, plan, fmt.Errorf("Account is currently blocked by ADCode.")
	}
	return out, plan, nil
}

// --- Xiaomi MiMo (xrouter xiaomi-mimo.js) ---

func fetchXiaomiMimoQuota(ctx context.Context, client *http.Client, conn storage.ProviderConnection, token string) ([]QuotaWindow, string, error) {
	if conn.ProviderSpecificData != nil && strAny(conn.ProviderSpecificData["mimoPassToken"]) != "" {
		if cookieStr, err := GetMimoAccountCookie(ctx, client, conn.ProviderSpecificData); err == nil && cookieStr != "" {
			status, body, _, reqErr := doQuotaJSON(ctx, client, http.MethodGet, "https://aistudio.xiaomimimo.com/api/user/usage", map[string]string{
				"Cookie":  cookieStr,
				"Origin":  "https://aistudio.xiaomimimo.com",
				"Referer": "https://aistudio.xiaomimimo.com/",
			}, nil)
			if reqErr == nil && status >= 200 && status < 300 && body != nil {
				data, _ := body["data"].(map[string]any)
				if data == nil {
					data = body
				}
				if pctRem, ok := numVal(data["percent"]); ok {
					pctRem = math.Max(0, math.Min(100, math.Round(pctRem)))
					resetAt := normalizeResetISO(data["resetAt"])
					if resetAt == "" {
						if rd := strAny(data["resetDate"]); rd != "" {
							resetAt = rd + "T00:00:00Z"
						}
					}
					return []QuotaWindow{makePercentWindow("weekly", "Weekly", 100-pctRem, 100, "%", resetAt)}, "Xiaomi MiMo", nil
				}
			}
		}
	}
	status, body, raw, err := doQuotaJSON(ctx, client, http.MethodGet, "https://aistudio.xiaomimimo.com/open-apis/v1/user/usage", map[string]string{
		"Authorization": "Bearer " + token,
		"X-Mimo-Source": "mimocode-cli",
	}, nil)
	if err != nil {
		return nil, "Xiaomi MiMo", err
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return nil, "Xiaomi MiMo", fmt.Errorf("Weekly quota requires Xiaomi account session.")
	}
	if status < 200 || status >= 300 || body == nil {
		return nil, "Xiaomi MiMo", fmt.Errorf("HTTP %d: %s", status, truncateErr(raw))
	}
	data, _ := body["data"].(map[string]any)
	pctRem, ok := numVal(data["percent"])
	if !ok {
		return []QuotaWindow{}, "Xiaomi MiMo", nil
	}
	pctRem = math.Max(0, math.Min(100, math.Round(pctRem)))
	resetAt := normalizeResetISO(data["resetAt"])
	if resetAt == "" {
		if rd := strAny(data["resetDate"]); rd != "" {
			resetAt = rd + "T00:00:00Z"
		}
	}
	return []QuotaWindow{makePercentWindow("weekly", "Weekly", 100-pctRem, 100, "%", resetAt)}, "Xiaomi MiMo", nil
}

func firstNum(m map[string]any, keys ...string) (float64, bool) {
	for _, k := range keys {
		if v, ok := numVal(m[k]); ok {
			return v, true
		}
	}
	return 0, false
}

func firstReset(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if s := normalizeResetISO(m[k]); s != "" {
			return s
		}
	}
	return ""
}

func firstNonEmptyStr(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func truncateErr(s string) string {
	if len(s) > 180 {
		return s[:180]
	}
	return s
}

// --- Amazon Quick (xrouter usage/aws-quick.js) ---

func fetchAWSQuickQuota(ctx context.Context, client *http.Client, conn storage.ProviderConnection, token string) ([]QuotaWindow, string, error) {
	psd := conn.ProviderSpecificData
	if psd == nil {
		psd = map[string]any{}
	}
	base := strings.TrimRight(strAny(psd["tenantUrl"]), "/")
	if base == "" {
		if wh := strings.TrimRight(strAny(psd["wsHost"]), "/"); wh != "" {
			if strings.HasPrefix(wh, "http://") || strings.HasPrefix(wh, "https://") {
				base = wh
			} else {
				base = "https://" + strings.TrimPrefix(strings.TrimPrefix(wh, "wss://"), "ws://")
			}
		}
	}
	if base == "" {
		return nil, "Amazon Quick", fmt.Errorf("missing tenantUrl/wsHost metadata — reconnect Amazon Quick")
	}

	acctID := strAny(psd["awsAccountId"])
	payload := map[string]any{
		"eventType": "getAvailableEntitlementUnits",
		"eventBody": map[string]any{
			"getAvailableEntitlementUnits": map[string]any{"awsAccountId": acctID},
		},
	}
	status, body, raw, err := doQuotaJSON(ctx, client, http.MethodPost, base+"/integration/quick-work/qbs-event", map[string]string{
		"Authorization":               "Bearer " + token,
		"x-amzn-qs-internal-trace-id": uuid.NewString(),
	}, payload)
	if err != nil {
		return nil, "Amazon Quick", err
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return nil, "Amazon Quick", fmt.Errorf("Amazon Quick login expired — please reconnect")
	}
	if status < 200 || status >= 300 || body == nil {
		return nil, "Amazon Quick", fmt.Errorf("HTTP %d: %s", status, truncateErr(raw))
	}

	evResp, _ := body["eventResponse"].(map[string]any)
	resp, _ := evResp["getAvailableEntitlementUnitsResponse"].(map[string]any)
	if resp == nil {
		return []QuotaWindow{}, "Amazon Quick", nil
	}

	now := time.Now()
	nextMonth := time.Date(now.Year(), now.Month()+1, 1, 0, 0, 0, 0, now.Location()).UTC().Format(time.RFC3339)

	var out []QuotaWindow
	seen := map[string]bool{}
	if ents, ok := resp["entitlements"].([]any); ok {
		for _, item := range ents {
			em, ok := item.(map[string]any)
			if !ok {
				continue
			}
			totalMins, _ := numVal(em["numMinsProvisioned"])
			availMins, _ := numVal(em["numMinsAvailable"])
			key := fmt.Sprintf("%.2f|%.2f", totalMins, availMins)
			if seen[key] {
				continue
			}
			seen[key] = true
			unitType := strAny(em["unitType"])
			label := strings.ReplaceAll(strings.TrimSuffix(unitType, "_UNIT"), "_", " ")
			switch unitType {
			case "AUTOMATION_AGENT_HOUR_UNIT":
				label = "Agent hours"
			case "RESEARCH_AGENT_HOUR_UNIT":
				label = "Research hours"
			}
			if label == "" {
				label = "Usage"
			}
			usedHrs := math.Round(math.Max(0, totalMins-availMins)/60*100) / 100
			totalHrs := math.Round(totalMins/60*100) / 100
			w := makePercentWindow(strings.ToLower(unitType), label, usedHrs, totalHrs, "hrs", nextMonth)
			if totalMins <= 0 {
				w.Unlimited = true
				w.RemainingPercent = 100
			}
			out = append(out, w)
		}
	}
	plan := "Amazon Quick"
	if sub, ok := resp["subscriptionMetadata"].(map[string]any); ok {
		if st := strAny(sub["subscriptionType"]); st != "" {
			plan = strings.ReplaceAll(strings.ToLower(st), "_", " ")
		}
	}
	return out, plan, nil
}

// --- OpenCode Zen (xrouter usage/opencode-zen.js) ---

func fetchOpenCodeZenQuota(ctx context.Context, client *http.Client, token string) ([]QuotaWindow, string, error) {
	status, body, raw, err := doQuotaJSON(ctx, client, http.MethodGet, "https://opencode.ai/inference/v1/usage", map[string]string{
		"Authorization": "Bearer " + token,
	}, nil)
	if err != nil {
		return nil, "OpenCode Zen", err
	}
	if status < 200 || status >= 300 || body == nil {
		return nil, "OpenCode Zen", fmt.Errorf("HTTP %d: %s", status, truncateErr(raw))
	}
	usage, _ := body["usage"].(map[string]any)
	if usage == nil {
		return []QuotaWindow{}, "OpenCode Zen", nil
	}
	var out []QuotaWindow
	for _, spec := range []struct {
		key   string
		label string
	}{
		{"rolling", "Rolling"},
		{"weekly", "Weekly"},
		{"monthly", "Monthly"},
	} {
		qm, ok := usage[spec.key].(map[string]any)
		if !ok {
			continue
		}
		if pct, ok := numVal(qm["percent"]); ok {
			used := math.Max(0, math.Min(100, pct))
			out = append(out, makePercentWindow(spec.key, spec.label, used, 100, "%", normalizeResetISO(qm["resetsAt"])))
		}
	}
	return out, "OpenCode Zen", nil
}

// --- Command Code (xrouter usage/commandcode.js) ---

func fetchCommandCodeQuota(ctx context.Context, client *http.Client, token string) ([]QuotaWindow, string, error) {
	hdrs := map[string]string{"Authorization": "Bearer " + token}
	st, whoami, raw, err := doQuotaJSON(ctx, client, http.MethodGet, "https://api.commandcode.ai/alpha/whoami?limits=1", hdrs, nil)
	if err != nil {
		return nil, "Command Code", err
	}
	if st < 200 || st >= 300 || whoami == nil {
		return nil, "Command Code", fmt.Errorf("HTTP %d: %s", st, truncateErr(raw))
	}
	orgID := ""
	if org, ok := whoami["org"].(map[string]any); ok {
		orgID = strAny(org["id"])
	}
	q := ""
	if orgID != "" {
		q = "?orgId=" + url.QueryEscape(orgID)
	}
	stC, creditsBody, _, err := doQuotaJSON(ctx, client, http.MethodGet, "https://api.commandcode.ai/alpha/billing/credits"+q, hdrs, nil)
	if err != nil || stC < 200 || stC >= 300 {
		return nil, "Command Code", fmt.Errorf("credits API failed (HTTP %d)", stC)
	}
	_, subsBody, _, _ := doQuotaJSON(ctx, client, http.MethodGet, "https://api.commandcode.ai/alpha/billing/subscriptions"+q, hdrs, nil)

	plan := "Command Code"
	planCap := 0.0
	resetAt := ""
	if subsBody != nil {
		if d, ok := subsBody["data"].(map[string]any); ok {
			pid := strAny(d["planId"])
			resetAt = normalizeResetISO(d["currentPeriodEnd"])
			caps := map[string]float64{
				"individual-go": 10, "individual-goat": 70, "individual-pro": 30,
				"individual-pro-v1": 80, "individual-provider": 15, "individual-max": 150,
				"individual-ultra": 300, "teams-pro": 40,
			}
			if c, ok := caps[pid]; ok {
				planCap = c
			}
			if pid != "" {
				plan = pid
			}
		}
	}
	cMap, _ := creditsBody["credits"].(map[string]any)
	mCred, _ := numVal(cMap["monthlyCredits"])
	pCred, _ := numVal(cMap["purchasedCredits"])
	fCred, _ := numVal(cMap["freeCredits"])
	rem := mCred + pCred + fCred
	total := rem
	used := 0.0
	if planCap > 0 {
		total = planCap
		used = math.Max(0, planCap-rem)
	}
	w := makePercentWindow("credits", "Credits", used, total, "USD", resetAt)
	if planCap <= 0 {
		w.Unlimited = true
		w.RemainingPercent = 100
	}
	out := []QuotaWindow{w}
	if wl, ok := creditsBody["windowLimits"].(map[string]any); ok {
		for _, spec := range []struct {
			key   string
			label string
		}{
			{"fiveHour", "Session (5h)"},
			{"weekly", "Weekly"},
		} {
			if wm, ok := wl[spec.key].(map[string]any); ok {
				u, _ := numVal(wm["used"])
				c, _ := numVal(wm["cap"])
				if c > 0 || u > 0 {
					out = append(out, makePercentWindow(spec.key, spec.label, u, c, "", normalizeResetISO(wm["resetAt"])))
				}
			}
		}
	}
	return out, plan, nil
}

// --- JetBrains AI / Grazie (xrouter usage/jetbrains.js) ---

func fetchJetBrainsQuota(ctx context.Context, client *http.Client, conn storage.ProviderConnection, token string) ([]QuotaWindow, string, error) {
	jwt := token
	if conn.ProviderSpecificData != nil {
		jwt = firstNonEmptyStr(strAny(conn.ProviderSpecificData["grazieJwt"]), jwt)
	}
	status, _, raw, err := doQuotaJSON(ctx, client, http.MethodGet, "https://api.jetbrains.ai/user/v5/llm/openai/v1/models", map[string]string{
		"Grazie-Authenticate-JWT": jwt,
		"Grazie-Agent":            `{"name":"Pulse","version":"1"}`,
	}, nil)
	if err != nil {
		return nil, "JetBrains AI (Grazie Lite)", err
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return nil, "JetBrains AI (Grazie Lite)", fmt.Errorf("token expired or revoked (HTTP %d)", status)
	}
	if status < 200 || status >= 300 {
		return nil, "JetBrains AI (Grazie Lite)", fmt.Errorf("HTTP %d: %s", status, truncateErr(raw))
	}
	return []QuotaWindow{{
		ID:               "gpt-6-luna",
		Label:            "GPT-6 Luna (Unlimited)",
		Unlimited:        true,
		RemainingPercent: 100,
	}}, "JetBrains AI (Grazie Lite)", nil
}
