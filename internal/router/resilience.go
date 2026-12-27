package router

import (
	"math"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	backoffBase       = 2 * time.Second
	backoffMax        = 5 * time.Minute
	backoffMaxLevel   = 15
	transientCooldown = 30 * time.Second
	authCooldown      = 2 * time.Minute
	billingCooldown   = 24 * time.Hour
	maxRetryAfterCap  = 30 * time.Minute

	circuitBaseCooldown     = 45 * time.Second
	circuitExhaustedFails   = 5
	circuitCanaryProbeDelay = 10 * time.Minute
)

// ErrorDecision summarizes how the router should react to an upstream error.
type ErrorDecision struct {
	ShouldFallback  bool
	Cooldown        time.Duration
	ShouldLock      bool
	AccountWide     bool
	PermanentDead   bool
	NewBackoffLevel int
}

// ClassifyError implements xrouter's ERROR_RULES priority matrix:
// text heuristics first, then HTTP status codes.
func ClassifyError(status int, errText string, backoffLevel int, retryAfterHeader string) ErrorDecision {
	return ClassifyProviderError("", status, errText, backoffLevel, retryAfterHeader)
}

// ClassifyProviderError extends ClassifyError with provider-specific ERROR_RULES.
func ClassifyProviderError(provider string, status int, errText string, backoffLevel int, retryAfterHeader string) ErrorDecision {
	lower := strings.ToLower(errText)
	prov := strings.ToLower(strings.TrimSpace(provider))

	if prov == "freepi" {
		if strings.Contains(lower, "intrusion_blocked") ||
			strings.Contains(lower, "one request at a time") ||
			strings.Contains(lower, `"code":"concurrent"`) ||
			strings.Contains(lower, `"code": "concurrent"`) {
			return ErrorDecision{
				ShouldFallback:  true,
				Cooldown:        0,
				ShouldLock:      false,
				AccountWide:     false,
				PermanentDead:   false,
				NewBackoffLevel: backoffLevel,
			}
		}
	}

	// Parse Retry-After header (seconds or HTTP-date) if present.
	var retryAfterDur time.Duration
	if ra := strings.TrimSpace(retryAfterHeader); ra != "" {
		if sec, err := strconv.Atoi(ra); err == nil && sec > 0 {
			retryAfterDur = time.Duration(sec) * time.Second
		} else if ts, err := time.Parse(time.RFC1123, ra); err == nil && ts.After(time.Now()) {
			retryAfterDur = time.Until(ts)
		}
		if retryAfterDur > maxRetryAfterCap {
			retryAfterDur = maxRetryAfterCap
		}
	}

	isPermanentDead := status == 401 || status == 402 || status == 403 ||
		strings.Contains(lower, "invalid_api_key") ||
		strings.Contains(lower, "insufficient_quota") ||
		strings.Contains(lower, "out of credits") ||
		strings.Contains(lower, "balance is insufficient") ||
		strings.Contains(lower, "token quota exhausted")

	// Text-based rate-limit / capacity rules take precedence.
	rateLimitMatch := status == 429 ||
		strings.Contains(lower, "rate limit") ||
		strings.Contains(lower, "too many requests") ||
		strings.Contains(lower, "quota exceeded") ||
		strings.Contains(lower, "insufficient credit") ||
		strings.Contains(lower, "credit balance is too low") ||
		strings.Contains(lower, "capacity") ||
		strings.Contains(lower, "overloaded")

	if status == 402 {
		return ErrorDecision{
			ShouldFallback:  true,
			Cooldown:        billingCooldown,
			ShouldLock:      true,
			AccountWide:     true,
			PermanentDead:   true,
			NewBackoffLevel: backoffLevel,
		}
	}

	if rateLimitMatch {
		nextLevel := backoffLevel + 1
		if nextLevel > backoffMaxLevel {
			nextLevel = backoffMaxLevel
		}
		cd := retryAfterDur
		if cd <= 0 {
			cd = exponentialBackoff(nextLevel)
		}
		return ErrorDecision{
			ShouldFallback:  true,
			Cooldown:        cd,
			ShouldLock:      true,
			AccountWide:     false,
			PermanentDead:   isPermanentDead && status != 429,
			NewBackoffLevel: nextLevel,
		}
	}

	switch status {
	case 401, 403:
		return ErrorDecision{
			ShouldFallback:  true,
			Cooldown:        authCooldown,
			ShouldLock:      true,
			AccountWide:     true,
			PermanentDead:   true,
			NewBackoffLevel: backoffLevel,
		}
	case 404:
		return ErrorDecision{
			ShouldFallback:  true,
			Cooldown:        authCooldown,
			ShouldLock:      true,
			AccountWide:     false,
			PermanentDead:   false,
			NewBackoffLevel: backoffLevel,
		}
	case 400, 406, 422:
		// Client-side payload error: never penalize/lock a healthy account,
		// but allow combo fallback to try another model.
		return ErrorDecision{
			ShouldFallback:  false,
			Cooldown:        0,
			ShouldLock:      false,
			AccountWide:     false,
			PermanentDead:   false,
			NewBackoffLevel: backoffLevel,
		}
	}

	// 5xx or network failure (status == 0 or >= 500): transient cooldown.
	if status == 0 || status >= 500 {
		return ErrorDecision{
			ShouldFallback:  true,
			Cooldown:        transientCooldown,
			ShouldLock:      true,
			AccountWide:     false,
			PermanentDead:   false,
			NewBackoffLevel: backoffLevel,
		}
	}

	return ErrorDecision{
		ShouldFallback:  false,
		Cooldown:        0,
		ShouldLock:      false,
		NewBackoffLevel: backoffLevel,
	}
}

func exponentialBackoff(level int) time.Duration {
	if level < 1 {
		level = 1
	}
	mult := math.Pow(2, float64(level-1))
	d := time.Duration(float64(backoffBase) * mult)
	if d > backoffMax {
		return backoffMax
	}
	return d
}

// CooldownRegistry tracks short-lived in-memory cooldowns keyed by connectionID or connectionID|model.
type CooldownRegistry struct {
	mu      sync.RWMutex
	entries map[string]time.Time
}

func NewCooldownRegistry() *CooldownRegistry {
	return &CooldownRegistry{entries: make(map[string]time.Time)}
}

func (r *CooldownRegistry) Mark(key string, d time.Duration) {
	if key == "" || d <= 0 {
		return
	}
	r.mu.Lock()
	r.entries[key] = time.Now().Add(d)
	r.mu.Unlock()
}

func (r *CooldownRegistry) IsCooling(key string) bool {
	if key == "" {
		return false
	}
	r.mu.RLock()
	until, ok := r.entries[key]
	r.mu.RUnlock()
	if !ok {
		return false
	}
	if time.Now().Before(until) {
		return true
	}
	r.mu.Lock()
	if u, ok := r.entries[key]; ok && !time.Now().Before(u) {
		delete(r.entries, key)
	}
	r.mu.Unlock()
	return false
}

func (r *CooldownRegistry) Clear(key string) {
	if key == "" {
		return
	}
	r.mu.Lock()
	delete(r.entries, key)
	r.mu.Unlock()
}

func (r *CooldownRegistry) EarliestExpiry(keys []string) (time.Time, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	now := time.Now()
	var earliest time.Time
	found := false
	for _, k := range keys {
		if u, ok := r.entries[k]; ok && u.After(now) {
			if !found || u.Before(earliest) {
				earliest = u
				found = true
			}
		}
	}
	return earliest, found
}

// CircuitState represents a connection's circuit breaker state.
type CircuitState string

const (
	CircuitHealthy   CircuitState = "healthy"
	CircuitCooldown  CircuitState = "cooldown"
	CircuitExhausted CircuitState = "exhausted"
)

type circuitEntry struct {
	state         CircuitState
	failures      int
	cooldownUntil time.Time
	lastError     string
}

// CircuitBreaker tracks per-connection failure streaks:
// healthy -> cooldown (45s * min(failures,4)) -> exhausted (after 5 failures, 10m canary probe).
type CircuitBreaker struct {
	mu      sync.RWMutex
	entries map[string]*circuitEntry
}

func NewCircuitBreaker() *CircuitBreaker {
	return &CircuitBreaker{entries: make(map[string]*circuitEntry)}
}

func (cb *CircuitBreaker) Trip(connID, errMsg string) CircuitState {
	if connID == "" || strings.HasPrefix(connID, "noauth") {
		return CircuitHealthy
	}
	cb.mu.Lock()
	defer cb.mu.Unlock()

	e := cb.entries[connID]
	if e == nil {
		e = &circuitEntry{state: CircuitHealthy}
		cb.entries[connID] = e
	}
	e.failures++
	factor := e.failures
	if factor > 4 {
		factor = 4
	}
	e.cooldownUntil = time.Now().Add(circuitBaseCooldown * time.Duration(factor))
	e.lastError = errMsg
	if e.failures >= circuitExhaustedFails {
		e.state = CircuitExhausted
	} else {
		e.state = CircuitCooldown
	}
	return e.state
}

func (cb *CircuitBreaker) IsOpen(connID string) bool {
	if connID == "" {
		return false
	}
	cb.mu.RLock()
	e := cb.entries[connID]
	cb.mu.RUnlock()
	if e == nil || e.state == CircuitHealthy {
		return false
	}
	now := time.Now()
	if e.state == CircuitExhausted {
		// Allow a canary probe after 10 minutes past cooldownUntil.
		return now.Before(e.cooldownUntil.Add(circuitCanaryProbeDelay))
	}
	if e.state == CircuitCooldown {
		return now.Before(e.cooldownUntil)
	}
	return false
}

func (cb *CircuitBreaker) RecordSuccess(connID string) {
	if connID == "" {
		return
	}
	cb.mu.Lock()
	cb.entries[connID] = &circuitEntry{state: CircuitHealthy}
	cb.mu.Unlock()
}

func (cb *CircuitBreaker) State(connID string) CircuitState {
	cb.mu.RLock()
	defer cb.mu.RUnlock()
	if e := cb.entries[connID]; e != nil {
		return e.state
	}
	return CircuitHealthy
}
