package telemetry

import (
	"sort"
	"strings"
	"sync"

	"nexroute/internal/catalog"
	"nexroute/internal/storage"
)

// UsageEvent notifies /api/usage/stream subscribers of live pending or full stats updates.
type UsageEvent struct {
	Type   string                  `json:"_type"` // "pending" | "full"
	Active []storage.ActiveRequest `json:"activeRequests,omitempty"`
}

type activeKey struct {
	connID   string
	account  string
	provider string
	model    string
}

// UsageHub coordinates live in-flight request counters, USD cost calculations,
// and SSE subscriber fan-out for /api/usage/stream.
type UsageHub struct {
	db *storage.DB

	mu     sync.RWMutex
	active map[activeKey]int
	byConn map[string]int
	subs   map[chan UsageEvent]struct{}
}

func NewUsageHub(db *storage.DB) *UsageHub {
	return &UsageHub{
		db:     db,
		active: make(map[activeKey]int),
		byConn: make(map[string]int),
		subs:   make(map[chan UsageEvent]struct{}),
	}
}

// StartRequest increments active in-flight counters and broadcasts a "pending" event.
func (h *UsageHub) StartRequest(connID, account, provider, model string) {
	if account == "" {
		account = connID
	}
	k := activeKey{connID: connID, account: account, provider: provider, model: model}
	h.mu.Lock()
	h.active[k]++
	if connID != "" {
		h.byConn[connID]++
	}
	h.mu.Unlock()
	h.BroadcastPending()
}

// FinishRequest decrements active in-flight counters and broadcasts a "pending" event.
func (h *UsageHub) FinishRequest(connID, account, provider, model string) {
	if account == "" {
		account = connID
	}
	k := activeKey{connID: connID, account: account, provider: provider, model: model}
	h.mu.Lock()
	if h.active[k] <= 1 {
		delete(h.active, k)
	} else {
		h.active[k]--
	}
	if connID != "" {
		if h.byConn[connID] <= 1 {
			delete(h.byConn, connID)
		} else {
			h.byConn[connID]--
		}
	}
	h.mu.Unlock()
	h.BroadcastPending()
}

// ActiveRequests returns a snapshot of all currently in-flight requests.
func (h *UsageHub) ActiveRequests() []storage.ActiveRequest {
	h.mu.RLock()
	defer h.mu.RUnlock()
	out := make([]storage.ActiveRequest, 0, len(h.active))
	for k, cnt := range h.active {
		if cnt > 0 {
			out = append(out, storage.ActiveRequest{
				Model:    k.model,
				Provider: k.provider,
				Account:  k.account,
				Count:    cnt,
			})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Provider != out[j].Provider {
			return out[i].Provider < out[j].Provider
		}
		return out[i].Model < out[j].Model
	})
	return out
}

// ActiveCount returns the total number of in-flight requests across all providers.
func (h *UsageHub) ActiveCount() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	total := 0
	for _, c := range h.active {
		total += c
	}
	return total
}

// ActiveCountForConnection returns the live in-flight request count for one provider connection
// (used by the least-loaded account selection strategy).
func (h *UsageHub) ActiveCountForConnection(connID string) int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.byConn[connID]
}

// CalculateCost computes USD cost for a request using custom SQLite pricing overrides first,
// falling back to catalog built-in pricing.
func (h *UsageHub) CalculateCost(provider, model string, promptTokens, completionTokens, cachedTokens int64) float64 {
	var entry storage.PriceEntry
	found := false

	if h.db != nil {
		if overrides, err := h.db.GetPricingOverrides(); err == nil && len(overrides) > 0 {
			candidates := []string{
				provider + "/" + model,
				provider + "|" + model,
				model,
			}
			for _, c := range candidates {
				if p, ok := overrides[c]; ok {
					entry = p
					found = true
					break
				}
			}
			if !found {
				lowProvModel := strings.ToLower(provider + "/" + model)
				for k, p := range overrides {
					if strings.ToLower(k) == lowProvModel {
						entry = p
						found = true
						break
					}
				}
			}
		}
	}

	if !found {
		if p, ok := catalog.GetDefaultPricing(provider, model); ok {
			entry = p
			found = true
		}
	}
	if !found {
		return 0
	}

	billablePrompt := promptTokens - cachedTokens
	if billablePrompt < 0 {
		billablePrompt = 0
	}
	cachedRate := entry.CachedPer1M
	if cachedRate == 0 && cachedTokens > 0 {
		cachedRate = entry.InputPer1M * 0.5
	}
	cost := (float64(billablePrompt)/1_000_000.0)*entry.InputPer1M +
		(float64(cachedTokens)/1_000_000.0)*cachedRate +
		(float64(completionTokens)/1_000_000.0)*entry.OutputPer1M
	return cost
}

// Subscribe registers an SSE subscriber for /api/usage/stream and returns a cleanup func.
func (h *UsageHub) Subscribe() (chan UsageEvent, func()) {
	ch := make(chan UsageEvent, 32)
	h.mu.Lock()
	h.subs[ch] = struct{}{}
	h.mu.Unlock()

	return ch, func() {
		h.mu.Lock()
		if _, ok := h.subs[ch]; ok {
			delete(h.subs, ch)
			close(ch)
		}
		h.mu.Unlock()
	}
}

// BroadcastPending notifies subscribers that in-flight active requests changed.
func (h *UsageHub) BroadcastPending() {
	ev := UsageEvent{
		Type:   "pending",
		Active: h.ActiveRequests(),
	}
	h.broadcast(ev)
}

// BroadcastFull notifies subscribers that new completed usage data was committed.
func (h *UsageHub) BroadcastFull() {
	ev := UsageEvent{
		Type:   "full",
		Active: h.ActiveRequests(),
	}
	h.broadcast(ev)
}

func (h *UsageHub) broadcast(ev UsageEvent) {
	h.mu.RLock()
	subs := make([]chan UsageEvent, 0, len(h.subs))
	for ch := range h.subs {
		subs = append(subs, ch)
	}
	h.mu.RUnlock()

	for _, ch := range subs {
		select {
		case ch <- ev:
		default:
		}
	}
}
