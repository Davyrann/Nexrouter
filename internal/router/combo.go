package router

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"nexroute/internal/catalog"
	"nexroute/internal/storage"
	"nexroute/internal/translator"
)

const (
	fusionDefaultMinPanel = 2
	fusionGraceWindow     = 3 * time.Second
	fusionHardTimeout     = 45 * time.Second
)

type comboRotationState struct {
	index               int
	consecutiveUseCount int
}

// ComboCoordinator manages stateful round-robin rotation across combos.
type ComboCoordinator struct {
	mu    sync.Mutex
	state map[string]*comboRotationState
}

func NewComboCoordinator() *ComboCoordinator {
	return &ComboCoordinator{state: make(map[string]*comboRotationState)}
}

func (c *ComboCoordinator) RotateRoundRobin(comboName string, models []string, stickyLimit int) []string {
	if len(models) <= 1 {
		return append([]string(nil), models...)
	}
	if stickyLimit <= 0 {
		stickyLimit = 1
	}

	c.mu.Lock()
	st := c.state[comboName]
	if st == nil {
		st = &comboRotationState{}
		c.state[comboName] = st
	}
	idx := st.index % len(models)
	rotated := make([]string, len(models))
	for i := range models {
		rotated[i] = models[(idx+i)%len(models)]
	}
	st.consecutiveUseCount++
	if st.consecutiveUseCount >= stickyLimit {
		st.index = (idx + 1) % len(models)
		st.consecutiveUseCount = 0
	}
	c.mu.Unlock()
	return rotated
}

func (e *Engine) handleComboChat(
	ctx context.Context,
	combo *storage.Combo,
	req ChatRequest,
	requiredCaps []string,
	settings storage.Settings,
	w http.ResponseWriter,
) error {
	if combo == nil || len(combo.Models) == 0 {
		writeJSONError(w, http.StatusBadRequest, "Combo has no configured models", "invalid_combo")
		return nil
	}

	strategy := strings.ToLower(strings.TrimSpace(combo.Strategy))
	if strategy == "" {
		strategy = strings.ToLower(strings.TrimSpace(settings.ComboStrategy))
	}
	if strategy == "" {
		strategy = "fallback"
	}

	if strategy == "fusion" {
		return e.handleFusionCombo(ctx, combo, req, settings, w)
	}

	candidates := append([]string(nil), combo.Models...)
	switch strategy {
	case "round-robin":
		sticky := combo.StickyLimit
		if sticky <= 0 {
			sticky = settings.ComboStickyRoundRobinLimit
		}
		candidates = e.combos.RotateRoundRobin(combo.Name, candidates, sticky)
	case "expiry-first":
		candidates = e.orderByExpiryHealth(candidates)
	}

	if combo.CapabilityAutoSwitch && len(requiredCaps) > 0 {
		candidates = catalog.CapabilityAutoSwitch(candidates, requiredCaps)
	}

	e.logBuf.Infof("COMBO", "combo=%s strategy=%s candidates=%v", combo.Name, strategy, candidates)

	var lastErrStatus int
	var lastErrMsg string

	for i, modelStr := range candidates {
		isLast := i == len(candidates)-1
		branchReq := req
		branchReq.Body = translator.DeepCopyMap(req.Body)
		branchReq.Body["model"] = modelStr
		branchReq.ComboName = combo.Name

		// For non-last streaming or JSON requests, execute and check whether upstream
		// succeeded before committing headers to w.
		res, err := e.resolver.Resolve(modelStr)
		if err != nil || res.IsCombo {
			lastErrStatus = http.StatusBadRequest
			lastErrMsg = fmt.Sprintf("invalid combo member %q", modelStr)
			continue
		}

		// Execute against the member model; only write to w on success or if final candidate.
		attempt := e.executeSingleTarget(ctx, res, branchReq, settings, w, !isLast)
		if attempt.Succeeded {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}

		lastErrStatus = attempt.Status
		lastErrMsg = attempt.ErrorMsg

		// Brief pause on transient 502/503/504 before advancing.
		if !isLast && (attempt.Status == 502 || attempt.Status == 503 || attempt.Status == 504) {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(150 * time.Millisecond):
			}
		}
	}

	if lastErrStatus == 0 {
		lastErrStatus = http.StatusServiceUnavailable
	}
	if lastErrMsg == "" {
		lastErrMsg = "All combo models unavailable"
	}
	writeJSONError(w, lastErrStatus, lastErrMsg, "combo_unavailable")
	return nil
}

// orderByExpiryHealth ranks candidate models so healthy/non-cooling providers come first,
// followed by those with the earliest lock/cooldown expiry.
func (e *Engine) orderByExpiryHealth(models []string) []string {
	type scored struct {
		model  string
		health int   // 0 = healthy, 1 = cooling, 2 = unavailable
		expiry int64 // earliest unix ms if cooling
		idx    int
	}
	now := time.Now().UTC()
	items := make([]scored, len(models))
	for i, m := range models {
		sc := scored{model: m, health: 2, idx: i}
		res, err := e.resolver.Resolve(m)
		if err == nil && !res.IsCombo {
			conns, err := e.db.ListProviderConnections(res.Provider, true)
			if err == nil && len(conns) > 0 {
				var earliest time.Time
				for _, c := range conns {
					locked, until := isConnectionModelLocked(c, res.Model, now)
					cooling := e.cooldown.IsCooling(c.ID) || e.cooldown.IsCooling(c.ID+"|"+res.Model)
					if !locked && !cooling && !e.breaker.IsOpen(c.ID) {
						sc.health = 0
						break
					}
					if sc.health > 1 {
						sc.health = 1
					}
					if locked && (earliest.IsZero() || until.Before(earliest)) {
						earliest = until
					}
				}
				if !earliest.IsZero() {
					sc.expiry = earliest.UnixMilli()
				}
			}
		}
		items[i] = sc
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].health != items[j].health {
			return items[i].health < items[j].health
		}
		if items[i].expiry != items[j].expiry {
			return items[i].expiry < items[j].expiry
		}
		return items[i].idx < items[j].idx
	})
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = it.model
	}
	return out
}

type panelAnswer struct {
	model string
	text  string
}

// handleFusionCombo fans the prompt out in parallel to all panel models (non-streaming,
// tools stripped), collects answers using quorum-grace + hard timeout, and invokes judgeModel
// (preserving the client's original stream flag and tools) to synthesize one final answer.
func (e *Engine) handleFusionCombo(
	ctx context.Context,
	combo *storage.Combo,
	req ChatRequest,
	settings storage.Settings,
	w http.ResponseWriter,
) error {
	panel := combo.Models
	if len(panel) == 1 {
		res, err := e.resolver.Resolve(panel[0])
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error(), "invalid_model")
			return nil
		}
		req.ComboName = combo.Name
		att := e.executeSingleTarget(ctx, res, req, settings, w, false)
		if !att.Succeeded {
			writeJSONError(w, att.Status, att.ErrorMsg, "upstream_error")
		}
		return nil
	}

	judge := strings.TrimSpace(combo.JudgeModel)
	if judge == "" {
		judge = panel[0]
	}

	e.logBuf.Infof("FUSION", "combo=%s panel=%d judge=%s", combo.Name, len(panel), judge)

	// Build tool-stripped, non-streaming panel payload.
	panelBody := translator.DeepCopyMap(req.Body)
	panelBody["stream"] = false
	delete(panelBody, "tools")
	delete(panelBody, "tool_choice")
	delete(panelBody, "stream_options")

	minPanel := fusionDefaultMinPanel
	if len(panel) < minPanel {
		minPanel = len(panel)
	}

	panelCtx, cancel := context.WithTimeout(ctx, fusionHardTimeout)
	defer cancel()

	type panelResult struct {
		idx   int
		model string
		text  string
		ok    bool
	}
	ch := make(chan panelResult, len(panel))

	for i, m := range panel {
		go func(idx int, modelStr string) {
			res, err := e.resolver.Resolve(modelStr)
			if err != nil || res.IsCombo {
				ch <- panelResult{idx: idx, model: modelStr}
				return
			}
			pReq := req
			pReq.Body = translator.DeepCopyMap(panelBody)
			pReq.Body["model"] = modelStr
			pReq.ComboName = combo.Name

			jsonResp, err := e.executeSingleTargetBuffered(panelCtx, res, pReq, settings)
			if err != nil || jsonResp == nil {
				ch <- panelResult{idx: idx, model: modelStr}
				return
			}
			txt := strings.TrimSpace(translator.ExtractTextFromResponse(req.SourceFormat, jsonResp))
			if txt == "" {
				txt = strings.TrimSpace(translator.ExtractTextFromResponse(translator.FormatOpenAI, jsonResp))
			}
			ch <- panelResult{idx: idx, model: modelStr, text: txt, ok: txt != ""}
		}(i, m)
	}

	results := make([]*panelResult, len(panel))
	received := 0
	okCount := 0
	var graceTimer <-chan time.Time

collectLoop:
	for received < len(panel) {
		select {
		case r := <-ch:
			received++
			cp := r
			results[r.idx] = &cp
			if r.ok {
				okCount++
				if okCount >= minPanel && graceTimer == nil {
					graceTimer = time.After(fusionGraceWindow)
				}
			}
		case <-graceTimer:
			break collectLoop
		case <-panelCtx.Done():
			break collectLoop
		}
	}

	var answers []panelAnswer
	for _, r := range results {
		if r != nil && r.ok {
			answers = append(answers, panelAnswer{model: r.model, text: r.text})
		}
	}

	if len(answers) == 0 {
		writeJSONError(w, http.StatusServiceUnavailable, "All fusion panel models failed", "fusion_unavailable")
		return nil
	}

	// Degrade gracefully when only 1 panel model succeeded.
	if len(answers) == 1 {
		res, err := e.resolver.Resolve(answers[0].model)
		if err != nil {
			writeJSONError(w, http.StatusServiceUnavailable, err.Error(), "fusion_error")
			return nil
		}
		singleReq := req
		singleReq.Body = translator.DeepCopyMap(req.Body)
		singleReq.Body["model"] = answers[0].model
		singleReq.ComboName = combo.Name
		att := e.executeSingleTarget(ctx, res, singleReq, settings, w, false)
		if !att.Succeeded {
			writeJSONError(w, att.Status, att.ErrorMsg, "fusion_error")
		}
		return nil
	}

	// Build judge prompt with anonymized [Source N] sections and call judgeModel
	// keeping original client streaming and tools intact.
	judgePrompt := buildFusionJudgePrompt(answers)
	judgeBody := appendUserTurn(translator.DeepCopyMap(req.Body), judgePrompt)
	judgeBody["model"] = judge

	judgeRes, err := e.resolver.Resolve(judge)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("invalid fusion judge model %q", judge), "invalid_judge")
		return nil
	}
	judgeReq := req
	judgeReq.Body = judgeBody
	judgeReq.ComboName = combo.Name

	att := e.executeSingleTarget(ctx, judgeRes, judgeReq, settings, w, false)
	if !att.Succeeded {
		writeJSONError(w, att.Status, att.ErrorMsg, "fusion_judge_failed")
	}
	return nil
}

func buildFusionJudgePrompt(answers []panelAnswer) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "You are the JUDGE in a model-fusion panel. %d expert models independently answered the user's request. Their responses are anonymized below.\n\n", len(answers))
	sb.WriteString("Do NOT mention that multiple models were used or reference the sources. Analyze consensus, contradictions, unique insights, and blind spots, then produce ONE authoritative final answer.\n\n")
	sb.WriteString("=== PANEL RESPONSES ===\n")
	for i, a := range answers {
		fmt.Fprintf(&sb, "[Source %d]\n%s\n\n", i+1, a.text)
	}
	sb.WriteString("=== END PANEL RESPONSES ===\n\nWrite the final answer to the user's original request.")
	return sb.String()
}

func appendUserTurn(body map[string]any, text string) map[string]any {
	if msgs, ok := body["messages"].([]any); ok {
		body["messages"] = append(msgs, map[string]any{"role": "user", "content": text})
	} else if inp, ok := body["input"].([]any); ok {
		body["input"] = append(inp, map[string]any{"role": "user", "content": text})
	} else if contents, ok := body["contents"].([]any); ok {
		body["contents"] = append(contents, map[string]any{"role": "user", "parts": []any{map[string]any{"text": text}}})
	} else {
		body["messages"] = []any{map[string]any{"role": "user", "content": text}}
	}
	return body
}
