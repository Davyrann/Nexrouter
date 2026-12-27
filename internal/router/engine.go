package router

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"nexroute/internal/auth"
	"nexroute/internal/catalog"
	"nexroute/internal/config"
	"nexroute/internal/storage"
	"nexroute/internal/telemetry"
	"nexroute/internal/tokensaver"
	"nexroute/internal/translator"
)

const TokenSaverOptOutHeader = "X-Nexroute-Token-Saver"

// ChatRequest encapsulates an incoming LLM chat request across any wire format.
type ChatRequest struct {
	Endpoint       string
	SourceFormat   string
	Headers        http.Header
	Body           map[string]any
	APIKey         string
	ClientIP       string
	IsDashboard    bool
	SkipTokenSaver bool
	ComboName      string
}

// Engine is the core Nexroute gateway orchestrator.
type Engine struct {
	cfg        *config.Config
	db         *storage.DB
	resolver   *catalog.Resolver
	keyMgr     *auth.KeyManager
	cache      *tokensaver.SemanticCache
	affinity   *AffinityStore
	cooldown   *CooldownRegistry
	breaker    *CircuitBreaker
	selector   *Selector
	combos     *ComboCoordinator
	usageHub   *telemetry.UsageHub
	logBuf     *telemetry.LogBuffer
	httpClient     *http.Client
	quotaCache     *quotaCacheStore
	proxyHarvester *proxyHarvesterEngine
	proxyScanner   *proxyAutoScanner
	oauthRefresher *oauthRefresher
	proxyRR        atomic.Uint64
}

func NewEngine(
	cfg *config.Config,
	db *storage.DB,
	keyMgr *auth.KeyManager,
	usageHub *telemetry.UsageHub,
	logBuf *telemetry.LogBuffer,
) *Engine {
	affinity := NewAffinityStore(db)
	cooldown := NewCooldownRegistry()
	breaker := NewCircuitBreaker()
	selector := NewSelector(db, affinity, cooldown, breaker, usageHub)
	httpClient, _ := buildHTTPClient("", "", 0)

	return &Engine{
		cfg:        cfg,
		db:         db,
		resolver:   catalog.NewResolver(db),
		keyMgr:     keyMgr,
		cache:      tokensaver.NewSemanticCache(tokensaver.DefaultCacheTTL, tokensaver.DefaultCacheMaxEntries),
		affinity:   affinity,
		cooldown:   cooldown,
		breaker:    breaker,
		selector:   selector,
		combos:     NewComboCoordinator(),
		usageHub:   usageHub,
		logBuf:     logBuf,
		httpClient:     httpClient,
		quotaCache:     newQuotaCacheStore(),
		proxyHarvester: newProxyHarvesterEngine(),
		proxyScanner:   newProxyAutoScanner(),
		oauthRefresher: newOAuthRefresher(),
	}
}

func (e *Engine) Cache() *tokensaver.SemanticCache { return e.cache }
func (e *Engine) UsageHub() *telemetry.UsageHub    { return e.usageHub }
func (e *Engine) LogBuffer() *telemetry.LogBuffer  { return e.logBuf }
func (e *Engine) Breaker() *CircuitBreaker         { return e.breaker }
func (e *Engine) Cooldown() *CooldownRegistry      { return e.cooldown }
func (e *Engine) Affinity() *AffinityStore         { return e.affinity }

// CacheStats returns merged semantic cache + persisted token saver statistics.
func (e *Engine) CacheStats() tokensaver.CacheStats {
	settings, _ := e.db.GetSettings()
	st := e.cache.Stats(settings.SemanticCacheEnabled)
	if persisted, err := e.db.GetTokenSaverStats(); err == nil {
		st.RTKSavedTokens = persisted.RTKSavedTokens
		st.PruningSavedTokens = persisted.PruningSavedTokens
		if persisted.SavedPromptTokens > st.SavedPromptTokens {
			st.SavedPromptTokens = persisted.SavedPromptTokens
		}
	}
	return st
}

// ClearCache clears the in-memory semantic cache.
func (e *Engine) ClearCache() {
	e.cache.Clear()
}

// HandleChat executes the complete Nexroute chat pipeline:
// context marker strip -> semantic cache -> capability detection -> resolution ->
// guardrails -> prompt injection -> combo or single target -> multi-account failover ->
// token savers -> translation -> streaming/JSON -> telemetry.
func (e *Engine) HandleChat(ctx context.Context, req ChatRequest, w http.ResponseWriter) error {
	if req.Body == nil {
		writeJSONError(w, http.StatusBadRequest, "Invalid JSON body", "bad_request")
		return nil
	}
	if req.SourceFormat == "" {
		req.SourceFormat = translator.DetectFormat(req.Endpoint, req.Body)
	}
	if req.Headers != nil && strings.EqualFold(strings.TrimSpace(req.Headers.Get(TokenSaverOptOutHeader)), "off") {
		req.SkipTokenSaver = true
	}

	rawModel, _ := req.Body["model"].(string)
	modelStr := stripContextMarker(strings.TrimSpace(rawModel))
	if modelStr == "" {
		writeJSONError(w, http.StatusBadRequest, "Missing model", "bad_request")
		return nil
	}
	req.Body["model"] = modelStr

	settings, err := e.db.GetSettings()
	if err != nil {
		settings = storage.DefaultSettings()
	}

	// Sync semantic cache tuning from live settings.
	e.cache.Configure(time.Duration(settings.SemanticCacheTTLSec)*time.Second, settings.SemanticCacheMaxEntries)

	// 1. Early Dual-Stage Semantic Cache check (returns at 0 upstream tokens).
	if settings.SemanticCacheEnabled && !req.SkipTokenSaver {
		if cached, hitType, ok := e.cache.Lookup(modelStr, req.Body); ok {
			e.logBuf.Infof("CACHE", "%s cache hit for %s", hitType, modelStr)
			u := translator.ExtractUsage(translator.FormatOpenAI, cached)
			_ = e.db.AddTokenSaverStats(storage.TokenSaverStats{
				SavedPromptTokens: u.PromptTokens + u.CompletionTokens,
				CacheHits:         1,
			})
			w.Header().Set("X-Nexroute-Cache", "HIT")
			w.Header().Set("X-Nexroute-Cache-Tier", hitType)
			if isStreamingRequest(req.Body, req.SourceFormat) {
				return translator.WriteJSONAsSSE(w, req.SourceFormat, modelStr, cached)
			}
			translated, tErr := translator.TranslateResponse(translator.FormatOpenAI, req.SourceFormat, cached)
			if tErr != nil {
				translated = cached
			}
			writeJSON(w, http.StatusOK, translated)
			return nil
		}
		_ = e.db.AddTokenSaverStats(storage.TokenSaverStats{CacheMisses: 1})
	}

	// 2. Capability detection.
	requiredCaps := catalog.DetectRequiredCapabilities(req.Body)

	// 3. Model / Alias / Node / Combo / Studio resolution.
	res, err := e.resolver.Resolve(modelStr)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error(), "model_not_found")
		return nil
	}

	// 4. Inbound Guardrails evaluation (block -> HTTP 451, mask -> redact in-place).
	var activeGuardrails []storage.GuardrailPolicy
	if settings.GuardrailsEnabled {
		if policies, gErr := e.db.ListGuardrails(); gErr == nil && len(policies) > 0 {
			activeGuardrails = policies
			gRes := tokensaver.EvaluateInbound(policies, req.Body)
			if gRes.Blocked {
				e.logBuf.Warnf("GUARDRAIL", "blocked request on %s: %s", modelStr, gRes.Reason)
				writeJSONError(w, gRes.HTTPStatus, gRes.Reason, "guardrail_blocked")
				return nil
			}
			if gRes.MaskedCount > 0 {
				e.logBuf.Infof("GUARDRAIL", "masked %d inbound match(es) on %s", gRes.MaskedCount, modelStr)
			}
		}
	}

	// 5. Prompt Injection & Model Bypass rules.
	matchCtx := tokensaver.PromptMatchCtx{
		Provider: res.Provider,
		Model:    res.Model,
		Combo:    "",
		APIKey:   req.APIKey,
	}
	if res.IsCombo && res.Combo != nil {
		matchCtx.Combo = res.Combo.Name
	}
	if rules, rErr := e.db.ListPromptInjections(); rErr == nil && len(rules) > 0 {
		if applied := tokensaver.ApplyPromptRules(rules, matchCtx, req.Body, req.SourceFormat); len(applied) > 0 {
			e.logBuf.Infof("PROMPT", "applied %d injection rule(s) %v", len(applied), applied)
		}
	}
	if bypassRules, bErr := e.db.ListModelBypassRules(); bErr == nil && len(bypassRules) > 0 {
		if applied := tokensaver.ApplyModelBypassRules(bypassRules, matchCtx, req.Body, req.SourceFormat); len(applied) > 0 {
			e.logBuf.Infof("BYPASS", "applied %d model bypass rule(s) %v", len(applied), applied)
		}
	}
	if len(settings.CustomPlugins) > 0 {
		if applied := tokensaver.ApplyCustomPlugins(settings.CustomPlugins, modelStr, res.Provider, res.Model, req.Body, req.SourceFormat); len(applied) > 0 {
			e.logBuf.Infof("PLUGINS", "applied %v on %s", applied, modelStr)
		}
	}

	// 6. Combo vs single target dispatch.
	if res.IsCombo && res.Combo != nil {
		return e.handleComboChat(ctx, res.Combo, req, requiredCaps, settings, w)
	}

	// Store guardrails into context for outbound masking inside executeSingleTarget.
	if len(activeGuardrails) > 0 {
		ctx = context.WithValue(ctx, ctxGuardrailsKey{}, activeGuardrails)
	}

	att := e.executeSingleTarget(ctx, res, req, settings, w, false)
	if !att.Succeeded {
		status := att.Status
		if status == 0 {
			status = http.StatusServiceUnavailable
		}
		writeJSONError(w, status, att.ErrorMsg, "upstream_error")
	}
	return nil
}

type ctxGuardrailsKey struct{}

type targetAttempt struct {
	Succeeded bool
	Status    int
	ErrorMsg  string
}

func (e *Engine) executeSingleTarget(
	ctx context.Context,
	res *catalog.Resolution,
	req ChatRequest,
	settings storage.Settings,
	w http.ResponseWriter,
	allowEmptyFallback bool,
) targetAttempt {
	start := time.Now()
	routeTrace := []string{fmt.Sprintf("resolve:%s->%s/%s", res.RequestedModel, res.Provider, res.Model)}

	// Apply studio / model override system prompt.
	workBody := translator.DeepCopyMap(req.Body)
	if res.SystemPrompt != "" {
		tokensaver.PrependSystemPrompt(workBody, req.SourceFormat, res.SystemPrompt)
		routeTrace = append(routeTrace, "studio:system_prompt")
	}

	// Check disabled models list.
	if disabledMap, err := e.db.GetDisabledModels(); err == nil {
		for _, dm := range disabledMap[res.Provider] {
			if strings.EqualFold(dm, res.Model) {
				return targetAttempt{Status: http.StatusForbidden, ErrorMsg: fmt.Sprintf("Model %s/%s is disabled", res.Provider, res.Model)}
			}
		}
	}

	// Pre-dispatch Token Savers (all fail-open).
	if !req.SkipTokenSaver {
		var savedDelta storage.TokenSaverStats
		if settings.RTKEnabled {
			if tok, hits := tokensaver.CompressToolResults(workBody, tokensaver.DefaultRTKMaxChars); hits > 0 {
				savedDelta.RTKSavedTokens += tok
				routeTrace = append(routeTrace, fmt.Sprintf("rtk:%d", hits))
			}
		}
		if settings.ContextPruningEnabled && settings.MaxMessagesLimit > 0 {
			if tok, dropped := tokensaver.PruneContext(workBody, settings.MaxMessagesLimit); dropped > 0 {
				savedDelta.PruningSavedTokens += tok
				routeTrace = append(routeTrace, fmt.Sprintf("prune:%d", dropped))
			}
		}
		if settings.CavemanEnabled {
			tokensaver.InjectCaveman(workBody, req.SourceFormat, settings.CavemanLevel)
			routeTrace = append(routeTrace, "caveman")
		}
		if settings.PonytailEnabled {
			tokensaver.InjectPonytail(workBody, req.SourceFormat, settings.PonytailLevel)
			routeTrace = append(routeTrace, "ponytail")
		}
		if savedDelta.RTKSavedTokens > 0 || savedDelta.PruningSavedTokens > 0 {
			_ = e.db.AddTokenSaverStats(savedDelta)
		}
	}

	clientWantsStream := isStreamingRequest(workBody, req.SourceFormat)
	upstreamStream := clientWantsStream
	if cp, ok := catalog.GetProvider(res.Provider); ok && cp.ForceStream {
		upstreamStream = true
	}

	// Translate request into target wire format.
	workBody["model"] = res.Model
	workBody["stream"] = upstreamStream
	translatedReq, notes, err := translator.TranslateRequest(req.SourceFormat, res.WireFormat, workBody)
	if err != nil {
		return targetAttempt{Status: http.StatusBadRequest, ErrorMsg: fmt.Sprintf("request translation failed: %v", err)}
	}
	if len(notes) > 0 {
		routeTrace = append(routeTrace, fmt.Sprintf("translate:%s->%s", req.SourceFormat, res.WireFormat))
	}

	convKey := DeriveConversationKey(req.Headers, req.Body, req.APIKey, req.ClientIP)
	excludeIDs := map[string]bool{}
	var lastStatus int
	var lastErr string

	var guardrails []storage.GuardrailPolicy
	if g, ok := ctx.Value(ctxGuardrailsKey{}).([]storage.GuardrailPolicy); ok {
		guardrails = g
	} else if settings.GuardrailsEnabled {
		guardrails, _ = e.db.ListGuardrails()
	}

	for {
		sel, err := e.selector.Select(res.Provider, res.Model, convKey, excludeIDs, settings)
		if err != nil {
			return targetAttempt{Status: http.StatusInternalServerError, ErrorMsg: err.Error()}
		}
		if sel.Connection == nil {
			if sel.AllRateLimited {
				return targetAttempt{
					Status:   http.StatusServiceUnavailable,
					ErrorMsg: fmt.Sprintf("All accounts for %s/%s are rate limited (retry after %s)", res.Provider, res.Model, sel.RetryAfter.Format(time.RFC3339)),
				}
			}
			if len(excludeIDs) == 0 {
				return targetAttempt{
					Status:   http.StatusNotFound,
					ErrorMsg: fmt.Sprintf("No active provider credentials configured for %s", res.Provider),
				}
			}
			if lastStatus == 0 {
				lastStatus = http.StatusServiceUnavailable
			}
			if lastErr == "" {
				lastErr = "All provider accounts unavailable"
			}
			return targetAttempt{Status: lastStatus, ErrorMsg: lastErr}
		}

		conn := sel.Connection
		if sel.AffinityHit {
			routeTrace = append(routeTrace, "affinity:"+conn.ID)
		}
		routeTrace = append(routeTrace, "account:"+conn.Name)

		e.usageHub.StartRequest(conn.ID, conn.Name, res.Provider, res.Model)
		e.logBuf.Infof("ROUTER", "POST %s -> %s/%s fmt=%s->%s stream=%v acc=%s",
			res.RequestedModel, res.Provider, res.Model, req.SourceFormat, res.WireFormat, clientWantsStream, conn.Name)

		resp, effectiveFmt, _, callErr := e.doUpstreamRequest(ctx, req.SourceFormat, res, conn, workBody, translatedReq, upstreamStream, settings)
		if callErr != nil {
			e.usageHub.FinishRequest(conn.ID, conn.Name, res.Provider, res.Model)
			if ctx.Err() != nil {
				return targetAttempt{Status: 499, ErrorMsg: "Request cancelled by client"}
			}
			lastStatus = http.StatusBadGateway
			lastErr = callErr.Error()
			decision := ClassifyProviderError(res.Provider, 0, lastErr, conn.BackoffLevel, "")
			e.handleUpstreamFailure(conn, res.Provider, res.Model, convKey, 502, lastErr, decision, settings)
			excludeIDs[conn.ID] = true
			continue
		}

		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			errBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
			resp.Body.Close()
			e.usageHub.FinishRequest(conn.ID, conn.Name, res.Provider, res.Model)

			errText := extractUpstreamErrorMessage(errBytes, resp.StatusCode)
			lastStatus = resp.StatusCode
			lastErr = errText

			decision := ClassifyProviderError(res.Provider, resp.StatusCode, errText, conn.BackoffLevel, resp.Header.Get("Retry-After"))
			e.handleUpstreamFailure(conn, res.Provider, res.Model, convKey, resp.StatusCode, errText, decision, settings)

			e.recordRequestOutcome(req, res, conn, start, 0, resp.StatusCode, "error", errText, translator.Usage{}, "", "", translatedReq, nil, routeTrace, settings)

			if decision.ShouldFallback {
				excludeIDs[conn.ID] = true
				continue
			}
			return targetAttempt{Status: resp.StatusCode, ErrorMsg: errText}
		}

		// Success 2xx: heal circuit breaker, cooldowns, and connection error state.
		e.markAccountSuccess(conn, res.Model)

		// Streaming response path.
		if clientWantsStream {
			var hooks translator.StreamHooks
			if len(guardrails) > 0 {
				hooks.MaskText = func(s string) string {
					masked, _ := tokensaver.MaskString(guardrails, s)
					return masked
				}
			}
			streamRes, sErr := translator.TranslateSSEStream(ctx, req.SourceFormat, effectiveFmt, res.RequestedModel, resp.Body, w, hooks)
			resp.Body.Close()
			e.usageHub.FinishRequest(conn.ID, conn.Name, res.Provider, res.Model)

			statusStr := "success"
			errStr := ""
			if sErr != nil {
				statusStr = "error"
				errStr = sErr.Error()
			}
			e.recordRequestOutcome(req, res, conn, start, streamRes.TTFTMs, http.StatusOK, statusStr, errStr, streamRes.Usage, streamRes.Content, streamRes.Thinking, translatedReq, nil, routeTrace, settings)
			return targetAttempt{Succeeded: true, Status: http.StatusOK}
		}

		// Non-streaming path (including forced-stream SSE -> JSON collection).
		var openaiResp map[string]any
		var usage translator.Usage
		var rawRespBytes []byte
		isSSE := strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "text/event-stream")
		if isSSE {
			collected, u, cErr := translator.CollectSSEToJSON(ctx, effectiveFmt, res.RequestedModel, resp.Body)
			resp.Body.Close()
			e.usageHub.FinishRequest(conn.ID, conn.Name, res.Provider, res.Model)
			if cErr != nil {
				return targetAttempt{Status: http.StatusBadGateway, ErrorMsg: cErr.Error()}
			}
			openaiResp = collected
			usage = u
		} else {
			rawRespBytes, _ = io.ReadAll(io.LimitReader(resp.Body, 16*1024*1024))
			resp.Body.Close()
			e.usageHub.FinishRequest(conn.ID, conn.Name, res.Provider, res.Model)

			var upJSON map[string]any
			if err := json.Unmarshal(rawRespBytes, &upJSON); err != nil {
				return targetAttempt{Status: http.StatusBadGateway, ErrorMsg: fmt.Sprintf("invalid upstream JSON: %v", err)}
			}
			usage = translator.ExtractUsage(effectiveFmt, upJSON)
			oai, err := translator.TranslateResponse(effectiveFmt, translator.FormatOpenAI, upJSON)
			if err != nil {
				openaiResp = upJSON
			} else {
				openaiResp = oai
			}
		}

		if allowEmptyFallback && translator.IsEmptyResponse(translator.FormatOpenAI, openaiResp) {
			lastStatus = http.StatusBadGateway
			lastErr = "Upstream returned empty content"
			return targetAttempt{Status: lastStatus, ErrorMsg: lastErr}
		}

		// Apply outbound guardrail masking on non-streaming response text.
		if len(guardrails) > 0 {
			maskResponseJSON(guardrails, openaiResp)
		}

		// Store OpenAI response in semantic cache when eligible.
		if settings.SemanticCacheEnabled && !req.SkipTokenSaver {
			e.cache.Store(res.RequestedModel, req.Body, openaiResp)
		}

		// Translate from OpenAI pivot into client format.
		clientResp, err := translator.TranslateResponse(translator.FormatOpenAI, req.SourceFormat, openaiResp)
		if err != nil {
			clientResp = openaiResp
		}

		respText := translator.ExtractTextFromResponse(translator.FormatOpenAI, openaiResp)
		e.recordRequestOutcome(req, res, conn, start, time.Since(start).Milliseconds(), http.StatusOK, "success", "", usage, respText, "", translatedReq, clientResp, routeTrace, settings)

		writeJSON(w, http.StatusOK, clientResp)
		return targetAttempt{Succeeded: true, Status: http.StatusOK}
	}
}

// executeSingleTargetBuffered runs a non-streaming request and returns the response JSON
// directly (used by Fusion combo panel goroutines).
func (e *Engine) executeSingleTargetBuffered(
	ctx context.Context,
	res *catalog.Resolution,
	req ChatRequest,
	settings storage.Settings,
) (map[string]any, error) {
	rec := newBufferedResponseWriter()
	att := e.executeSingleTarget(ctx, res, req, settings, rec, false)
	if !att.Succeeded {
		return nil, fmt.Errorf("status %d: %s", att.Status, att.ErrorMsg)
	}
	var out map[string]any
	if err := json.Unmarshal(rec.buf.Bytes(), &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (e *Engine) handleUpstreamFailure(
	conn *storage.ProviderConnection,
	provider, model, convKey string,
	status int,
	errText string,
	decision ErrorDecision,
	settings storage.Settings,
) {
	if convKey != "" {
		e.affinity.Clear(provider, convKey)
	}
	if conn == nil || strings.HasPrefix(conn.ID, "noauth") {
		return
	}

	// Auto-prune dead connections on permanent auth/billing failures when enabled.
	if settings.AutoPruneDeadConnections && decision.PermanentDead {
		if err := e.db.DeleteProviderConnection(conn.ID); err == nil {
			e.logBuf.Warnf("PRUNE", "auto-pruned dead connection %s (%s) after HTTP %d", conn.Name, provider, status)
			return
		}
	}

	if !decision.ShouldLock {
		return
	}

	if decision.AccountWide {
		e.cooldown.Mark(conn.ID, decision.Cooldown)
		st := e.breaker.Trip(conn.ID, errText)
		e.logBuf.Warnf("CIRCUIT", "connection=%s state=%s status=%d cooldown=%s", conn.Name, st, status, decision.Cooldown)
	} else {
		e.cooldown.Mark(conn.ID+"|"+model, decision.Cooldown)
		e.logBuf.Warnf("COOLDOWN", "connection=%s model=%s status=%d cooldown=%s", conn.Name, model, status, decision.Cooldown)
	}

	_ = e.db.MarkConnectionModelLock(conn.ID, model, time.Now().Add(decision.Cooldown), status, errText, decision.NewBackoffLevel, decision.AccountWide)
}

func (e *Engine) markAccountSuccess(conn *storage.ProviderConnection, model string) {
	if conn == nil || strings.HasPrefix(conn.ID, "noauth") {
		return
	}
	e.breaker.RecordSuccess(conn.ID)
	e.cooldown.Clear(conn.ID)
	if model != "" {
		e.cooldown.Clear(conn.ID + "|" + model)
	}
	if conn.TestStatus != "active" || conn.LastError != "" || len(conn.ModelLocks) > 0 {
		_ = e.db.ClearConnectionError(conn.ID, model)
	}
}

func (e *Engine) recordRequestOutcome(
	req ChatRequest,
	res *catalog.Resolution,
	conn *storage.ProviderConnection,
	start time.Time,
	ttftMs int64,
	httpStatus int,
	status string,
	errMsg string,
	usage translator.Usage,
	respText string,
	thinking string,
	providerReq map[string]any,
	providerResp map[string]any,
	routeTrace []string,
	settings storage.Settings,
) {
	totalMs := time.Since(start).Milliseconds()
	cost := e.usageHub.CalculateCost(res.Provider, res.Model, usage.PromptTokens, usage.CompletionTokens, usage.CachedTokens)

	// Record sliding-window rate-limit tokens for the virtual API key.
	if req.APIKey != "" && e.keyMgr != nil {
		e.keyMgr.RecordUsageInWindow(req.APIKey, usage.PromptTokens+usage.CompletionTokens)
	}

	usageStatus := "ok"
	if status != "success" {
		usageStatus = "error"
	}
	_, _ = e.db.SaveUsage(storage.UsageRecord{
		Provider:         res.Provider,
		Model:            res.Model,
		ConnectionID:     conn.ID,
		APIKey:           req.APIKey,
		Endpoint:         req.Endpoint,
		PromptTokens:     usage.PromptTokens,
		CompletionTokens: usage.CompletionTokens,
		CachedTokens:     usage.CachedTokens,
		Cost:             cost,
		LatencyMs:        totalMs,
		Status:           usageStatus,
	})

	if settings.EnableObservability {
		reqRaw, _ := json.Marshal(req.Body)
		provReqRaw, _ := json.Marshal(providerReq)
		var provRespRaw []byte
		if providerResp != nil {
			provRespRaw, _ = json.Marshal(providerResp)
		}
		_, _ = e.db.SaveRequestDetail(storage.RequestDetailFull{
			RequestDetailSummary: storage.RequestDetailSummary{
				Provider:         res.Provider,
				Model:            res.Model,
				RequestedModel:   res.RequestedModel,
				ConnectionID:     conn.ID,
				Status:           status,
				HTTPStatus:       httpStatus,
				TTFTMs:           ttftMs,
				TotalMs:          totalMs,
				PromptTokens:     usage.PromptTokens,
				CompletionTokens: usage.CompletionTokens,
				Cost:             cost,
				Error:            errMsg,
			},
			APIKeyMasked:     storage.MaskSecret(req.APIKey),
			Endpoint:         req.Endpoint,
			Stream:           isStreamingRequest(req.Body, req.SourceFormat),
			SourceFormat:     req.SourceFormat,
			TargetFormat:     res.WireFormat,
			RouteTrace:       routeTrace,
			RequestBody:      reqRaw,
			ProviderRequest:  provReqRaw,
			ProviderResponse: provRespRaw,
			ResponseText:     respText,
			Thinking:         thinking,
		}, settings.ObservabilityMaxRecords)
	}

	e.usageHub.BroadcastFull()
}

// HandleEmbeddings proxies POST /v1/embeddings through model resolution & multi-account failover.
func (e *Engine) HandleEmbeddings(ctx context.Context, req ChatRequest, w http.ResponseWriter) error {
	modelStr, _ := req.Body["model"].(string)
	if strings.TrimSpace(modelStr) == "" {
		writeJSONError(w, http.StatusBadRequest, "Missing model", "bad_request")
		return nil
	}
	res, err := e.resolver.Resolve(modelStr)
	if err != nil || res.IsCombo {
		writeJSONError(w, http.StatusBadRequest, "Unable to resolve embedding model", "model_not_found")
		return nil
	}

	settings, _ := e.db.GetSettings()
	excludeIDs := map[string]bool{}
	var lastStatus int
	var lastErr string

	for {
		sel, err := e.selector.Select(res.Provider, res.Model, "", excludeIDs, settings)
		if err != nil || sel.Connection == nil {
			if lastStatus == 0 {
				lastStatus = http.StatusNotFound
				lastErr = fmt.Sprintf("No active credentials for %s", res.Provider)
			}
			writeJSONError(w, lastStatus, lastErr, "upstream_error")
			return nil
		}
		conn := sel.Connection
		baseURL := res.BaseURL
		if strings.TrimSpace(conn.BaseURL) != "" {
			baseURL = strings.TrimSpace(conn.BaseURL)
		}
		targetURL := strings.TrimRight(baseURL, "/") + "/embeddings"

		bodyCopy := translator.DeepCopyMap(req.Body)
		bodyCopy["model"] = res.Model
		b, _ := json.Marshal(bodyCopy)

		httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, bytes.NewReader(b))
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, err.Error(), "internal_error")
			return nil
		}
		applyUpstreamAuthHeaders(httpReq, res.Provider, translator.FormatOpenAI, conn, nil)

		proxyURL, noProxy := e.resolveProxyURL(conn, settings)
		client := e.httpClient
		if proxyURL != "" {
			if c, err := buildHTTPClient(proxyURL, noProxy, 30*time.Second); err == nil {
				client = c
			}
		}

		start := time.Now()
		resp, callErr := client.Do(httpReq)
		if callErr != nil {
			lastStatus = http.StatusBadGateway
			lastErr = callErr.Error()
			excludeIDs[conn.ID] = true
			continue
		}
		respBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 16*1024*1024))
		resp.Body.Close()

		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			lastStatus = resp.StatusCode
			lastErr = extractUpstreamErrorMessage(respBytes, resp.StatusCode)
			decision := ClassifyProviderError(res.Provider, resp.StatusCode, lastErr, conn.BackoffLevel, resp.Header.Get("Retry-After"))
			e.handleUpstreamFailure(conn, res.Provider, res.Model, "", resp.StatusCode, lastErr, decision, settings)
			if decision.ShouldFallback {
				excludeIDs[conn.ID] = true
				continue
			}
			writeJSONError(w, resp.StatusCode, lastErr, "upstream_error")
			return nil
		}

		e.markAccountSuccess(conn, res.Model)
		var parsed map[string]any
		_ = json.Unmarshal(respBytes, &parsed)
		u := translator.ExtractUsage(translator.FormatOpenAI, parsed)
		cost := e.usageHub.CalculateCost(res.Provider, res.Model, u.PromptTokens, u.CompletionTokens, 0)
		_, _ = e.db.SaveUsage(storage.UsageRecord{
			Provider:     res.Provider,
			Model:        res.Model,
			ConnectionID: conn.ID,
			APIKey:       req.APIKey,
			Endpoint:     "/v1/embeddings",
			PromptTokens: u.PromptTokens,
			Cost:         cost,
			LatencyMs:    time.Since(start).Milliseconds(),
			Status:       "ok",
		})
		e.usageHub.BroadcastFull()

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(respBytes)
		return nil
	}
}

// CountTokens estimates input token count (~4 chars/token) for POST /v1/messages/count_tokens.
func (e *Engine) CountTokens(payload map[string]any) int64 {
	if payload == nil {
		return 0
	}
	b, err := json.Marshal(payload)
	if err != nil {
		return 0
	}
	n := int64(len(b) / 4)
	if n == 0 && len(b) > 0 {
		n = 1
	}
	return n
}

func stripContextMarker(model string) string {
	if strings.HasSuffix(strings.ToLower(model), "[1m]") {
		return strings.TrimSpace(model[:len(model)-4])
	}
	return model
}

func isStreamingRequest(body map[string]any, sourceFormat string) bool {
	if b, ok := body["stream"].(bool); ok {
		return b
	}
	return false
}

func extractUpstreamErrorMessage(raw []byte, status int) string {
	var obj map[string]any
	if json.Unmarshal(raw, &obj) == nil {
		if eObj, ok := obj["error"].(map[string]any); ok {
			if msg, ok := eObj["message"].(string); ok && msg != "" {
				return msg
			}
		}
		if msg, ok := obj["error"].(string); ok && msg != "" {
			return msg
		}
		if msg, ok := obj["message"].(string); ok && msg != "" {
			return msg
		}
	}
	s := strings.TrimSpace(string(raw))
	if len(s) > 240 {
		s = s[:240]
	}
	if s == "" {
		return fmt.Sprintf("Upstream HTTP %d", status)
	}
	return s
}

func maskResponseJSON(policies []storage.GuardrailPolicy, resp map[string]any) {
	if choices, ok := resp["choices"].([]any); ok {
		for _, rc := range choices {
			c, ok := rc.(map[string]any)
			if !ok {
				continue
			}
			if msg, ok := c["message"].(map[string]any); ok {
				if txt, ok := msg["content"].(string); ok && txt != "" {
					masked, _ := tokensaver.MaskString(policies, txt)
					msg["content"] = masked
				}
			}
		}
	}
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

func writeJSONError(w http.ResponseWriter, status int, message, code string) {
	if status == 0 {
		status = http.StatusInternalServerError
	}
	writeJSON(w, status, map[string]any{
		"error": map[string]any{
			"message": message,
			"code":    code,
		},
	})
}

type bufferedResponseWriter struct {
	header http.Header
	status int
	buf    bytes.Buffer
}

func newBufferedResponseWriter() *bufferedResponseWriter {
	return &bufferedResponseWriter{header: make(http.Header)}
}

func (b *bufferedResponseWriter) Header() http.Header         { return b.header }
func (b *bufferedResponseWriter) WriteHeader(code int)        { b.status = code }
func (b *bufferedResponseWriter) Write(p []byte) (int, error) { return b.buf.Write(p) }
func (b *bufferedResponseWriter) Flush()                      {}
