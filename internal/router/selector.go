package router

import (
	"sort"
	"sync"
	"time"

	"nexroute/internal/catalog"
	"nexroute/internal/storage"
	"nexroute/internal/telemetry"
)

// Selector performs mutex-guarded multi-account selection across a provider's active
// connections, honoring Conversation Affinity, model locks, cooldowns, circuit breakers,
// and fill-first / round-robin / least-loaded strategies.
type Selector struct {
	db       *storage.DB
	affinity *AffinityStore
	cooldown *CooldownRegistry
	breaker  *CircuitBreaker
	hub      *telemetry.UsageHub

	mu sync.Mutex
}

func NewSelector(db *storage.DB, affinity *AffinityStore, cooldown *CooldownRegistry, breaker *CircuitBreaker, hub *telemetry.UsageHub) *Selector {
	return &Selector{
		db:       db,
		affinity: affinity,
		cooldown: cooldown,
		breaker:  breaker,
		hub:      hub,
	}
}

// SelectionResult contains the chosen connection or rate-limit retry info.
type SelectionResult struct {
	Connection     *storage.ProviderConnection
	AllRateLimited bool
	RetryAfter     time.Time
	AffinityHit    bool
}

// Select chooses the best available active connection for provider+model.
func (s *Selector) Select(provider, model, convKey string, excludeIDs map[string]bool, settings storage.Settings) (SelectionResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	conns, err := s.db.ListProviderConnections(provider, true)
	if err != nil {
		return SelectionResult{}, err
	}

	// Synthesize a virtual direct connection for NoAuth providers (e.g., Ollama, OpenCode)
	// when no explicit connection is stored.
	if len(conns) == 0 {
		if cp, ok := catalog.GetProvider(provider); ok && cp.NoAuth {
			if excludeIDs["noauth-direct"] {
				return SelectionResult{}, nil
			}
			return SelectionResult{
				Connection: &storage.ProviderConnection{
					ID:         "noauth-direct",
					Provider:   cp.ID,
					AuthType:   "none",
					Name:       cp.Name + " (Direct)",
					IsActive:   true,
					BaseURL:    cp.BaseURL,
					TestStatus: "active",
				},
			}, nil
		}
		return SelectionResult{}, nil
	}

	now := time.Now().UTC()
	available := make([]storage.ProviderConnection, 0, len(conns))
	var earliestLock time.Time

	for _, c := range conns {
		if excludeIDs[c.ID] {
			continue
		}
		if locked, until := isConnectionModelLocked(c, model, now); locked {
			if earliestLock.IsZero() || until.Before(earliestLock) {
				earliestLock = until
			}
			continue
		}
		if s.breaker != nil && s.breaker.IsOpen(c.ID) {
			continue
		}
		if s.cooldown != nil {
			if s.cooldown.IsCooling(c.ID) || (model != "" && s.cooldown.IsCooling(c.ID+"|"+model)) {
				if u, ok := s.cooldown.EarliestExpiry([]string{c.ID, c.ID + "|" + model}); ok {
					if earliestLock.IsZero() || u.Before(earliestLock) {
						earliestLock = u
					}
				}
				continue
			}
		}
		available = append(available, c)
	}

	if len(available) == 0 {
		if !earliestLock.IsZero() {
			return SelectionResult{AllRateLimited: true, RetryAfter: earliestLock}, nil
		}
		return SelectionResult{}, nil
	}

	// Determine effective strategy (per-provider override -> global).
	strategy := settings.AccountStrategy
	if strategy == "" {
		strategy = "fill-first"
	}
	stickyLimit := settings.StickyRoundRobinLimit
	if stickyLimit <= 0 {
		stickyLimit = 3
	}
	if ov, ok := settings.ProviderStrategies[provider]; ok {
		if ov.FallbackStrategy != "" {
			strategy = ov.FallbackStrategy
		}
		if ov.StickyRoundRobinLimit > 0 {
			stickyLimit = ov.StickyRoundRobinLimit
		}
	}

	// 1. Cache-Aware Conversation Affinity lookup.
	if settings.CacheAffinityEnabled && convKey != "" && s.affinity != nil {
		if pinnedID := s.affinity.Get(provider, convKey); pinnedID != "" {
			for i := range available {
				if available[i].ID == pinnedID {
					chosen := available[i]
					s.affinity.Set(provider, convKey, chosen.ID)
					return SelectionResult{Connection: &chosen, AffinityHit: true}, nil
				}
			}
			// Pinned connection is unavailable: clear stale pin so failover chooses a fresh account.
			s.affinity.Clear(provider, convKey)
		}
	}

	var chosen storage.ProviderConnection
	switch strategy {
	case "round-robin":
		chosen = s.pickRoundRobin(available, stickyLimit)
	case "least-loaded":
		chosen = s.pickLeastLoaded(available)
	default: // fill-first (connections are already ordered by priority ASC)
		chosen = available[0]
		_ = s.db.TouchConnectionUsage(chosen.ID, -1)
	}

	if settings.CacheAffinityEnabled && convKey != "" && s.affinity != nil {
		s.affinity.Set(provider, convKey, chosen.ID)
	}

	return SelectionResult{Connection: &chosen}, nil
}

func (s *Selector) pickRoundRobin(available []storage.ProviderConnection, stickyLimit int) storage.ProviderConnection {
	// Find the most recently used account.
	byRecency := append([]storage.ProviderConnection(nil), available...)
	sort.SliceStable(byRecency, func(i, j int) bool {
		if byRecency[i].LastUsedAt == "" && byRecency[j].LastUsedAt == "" {
			return byRecency[i].Priority < byRecency[j].Priority
		}
		if byRecency[i].LastUsedAt == "" {
			return false
		}
		if byRecency[j].LastUsedAt == "" {
			return true
		}
		return byRecency[i].LastUsedAt > byRecency[j].LastUsedAt
	})

	cur := byRecency[0]
	if cur.LastUsedAt != "" && cur.ConsecutiveUseCount < stickyLimit {
		_ = s.db.TouchConnectionUsage(cur.ID, cur.ConsecutiveUseCount+1)
		return cur
	}

	// Switch to least-recently-used connection.
	byOldest := append([]storage.ProviderConnection(nil), available...)
	sort.SliceStable(byOldest, func(i, j int) bool {
		if byOldest[i].LastUsedAt == "" && byOldest[j].LastUsedAt == "" {
			return byOldest[i].Priority < byOldest[j].Priority
		}
		if byOldest[i].LastUsedAt == "" {
			return true
		}
		if byOldest[j].LastUsedAt == "" {
			return false
		}
		return byOldest[i].LastUsedAt < byOldest[j].LastUsedAt
	})

	next := byOldest[0]
	_ = s.db.TouchConnectionUsage(next.ID, 1)
	return next
}

func (s *Selector) pickLeastLoaded(available []storage.ProviderConnection) storage.ProviderConnection {
	best := available[0]
	bestLoad := 1 << 30
	for _, c := range available {
		load := 0
		if s.hub != nil {
			load = s.hub.ActiveCountForConnection(c.ID)
		}
		if load < bestLoad {
			best = c
			bestLoad = load
		}
	}
	_ = s.db.TouchConnectionUsage(best.ID, -1)
	return best
}

func isConnectionModelLocked(c storage.ProviderConnection, model string, now time.Time) (bool, time.Time) {
	if len(c.ModelLocks) == 0 {
		return false, time.Time{}
	}
	for _, k := range []string{"__all", model} {
		if k == "" {
			continue
		}
		if expStr, ok := c.ModelLocks[k]; ok && expStr != "" {
			if ts, err := time.Parse(time.RFC3339Nano, expStr); err == nil && ts.After(now) {
				return true, ts
			}
		}
	}
	return false, time.Time{}
}
