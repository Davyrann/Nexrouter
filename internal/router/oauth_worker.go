package router

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"nexroute/internal/oauth"
	"nexroute/internal/storage"
)

const (
	defaultOAuthRefreshInterval = 2 * time.Minute
	defaultOAuthRefreshLead     = 10 * time.Minute
	onDemandOAuthRefreshLead    = 5 * time.Minute
	oauthRefreshStartupDelay    = 15 * time.Second
	oauthRefreshCallTimeout     = 25 * time.Second
	oauthRefreshConcurrency     = 4
	oauthMaxFailureBackoff      = 1 * time.Hour
)

type oauthFailureState struct {
	count       int
	nextRetryAt time.Time
	updatedAt   string
}

type oauthRefreshFn func(ctx context.Context, conn storage.ProviderConnection) (*oauth.TokenResult, error)

type oauthRefresher struct {
	mu          sync.Mutex
	started     bool
	stopFn      context.CancelFunc
	doneCh      chan struct{}
	locks       sync.Map // conn.ID -> *sync.Mutex
	failures    map[string]oauthFailureState
	interval    time.Duration
	leadWindow  time.Duration
	startupWait time.Duration
	refreshFn   oauthRefreshFn
}

func newOAuthRefresher() *oauthRefresher {
	return &oauthRefresher{
		failures:    make(map[string]oauthFailureState),
		interval:    defaultOAuthRefreshInterval,
		leadWindow:  defaultOAuthRefreshLead,
		startupWait: oauthRefreshStartupDelay,
		refreshFn:   oauth.RefreshConnectionToken,
	}
}

func (r *oauthRefresher) lockFor(connID string) *sync.Mutex {
	if strings.TrimSpace(connID) == "" {
		return &sync.Mutex{}
	}
	v, ok := r.locks.Load(connID)
	if ok {
		return v.(*sync.Mutex)
	}
	m := &sync.Mutex{}
	actual, _ := r.locks.LoadOrStore(connID, m)
	return actual.(*sync.Mutex)
}

func (r *oauthRefresher) inBackoff(connID, updatedAt string, now time.Time) bool {
	if r == nil || connID == "" {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	st, ok := r.failures[connID]
	if !ok {
		return false
	}
	// Reset backoff automatically if the connection was modified (e.g., user re-authenticated).
	if st.updatedAt != updatedAt {
		delete(r.failures, connID)
		return false
	}
	return now.Before(st.nextRetryAt)
}

func (r *oauthRefresher) recordFailure(connID, updatedAt string, now time.Time) time.Duration {
	if r == nil || connID == "" {
		return 0
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	st := r.failures[connID]
	if st.updatedAt != updatedAt {
		st.count = 0
	}
	st.count++
	backoff := 2 * time.Minute * time.Duration(1<<min(st.count-1, 5))
	if backoff > oauthMaxFailureBackoff {
		backoff = oauthMaxFailureBackoff
	}
	st.nextRetryAt = now.Add(backoff)
	st.updatedAt = updatedAt
	r.failures[connID] = st
	return backoff
}

func (r *oauthRefresher) clearFailure(connID string) {
	if r == nil || connID == "" {
		return
	}
	r.mu.Lock()
	delete(r.failures, connID)
	r.mu.Unlock()
}

func parseOAuthExpiry(raw string) (time.Time, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		return time.Time{}, false
	}
	return t.UTC(), true
}

func needsOAuthRefresh(conn *storage.ProviderConnection, lead time.Duration, now time.Time) bool {
	if conn == nil || strings.TrimSpace(conn.RefreshToken) == "" {
		return false
	}
	if !strings.EqualFold(conn.AuthType, "oauth") && conn.AuthType != "" {
		return false
	}
	if strings.TrimSpace(conn.AccessToken) == "" {
		return true
	}
	if exp, ok := parseOAuthExpiry(conn.ExpiresAt); ok {
		return exp.Sub(now) <= lead
	}
	return false
}

// refreshOAuthConnection safely refreshes a single OAuth connection under a per-connection mutex,
// preventing concurrent rotating refresh_token races between live traffic and the background worker.
func (e *Engine) refreshOAuthConnection(
	ctx context.Context,
	conn *storage.ProviderConnection,
	lead time.Duration,
) (bool, error) {
	if e == nil || conn == nil {
		return false, nil
	}
	now := time.Now().UTC()
	if !needsOAuthRefresh(conn, lead, now) {
		return false, nil
	}

	refresher := e.oauthRefresher
	if refresher == nil {
		refresher = newOAuthRefresher()
	}

	mu := refresher.lockFor(conn.ID)
	mu.Lock()
	defer mu.Unlock()

	// Re-read the latest DB record under the lock so a concurrent refresh isn't repeated.
	if e.db != nil && strings.TrimSpace(conn.ID) != "" {
		if latest, err := e.db.GetProviderConnection(conn.ID); err == nil && latest != nil {
			*conn = *latest
		}
	}

	now = time.Now().UTC()
	if !needsOAuthRefresh(conn, lead, now) {
		return false, nil
	}

	refreshFn := refresher.refreshFn
	if refreshFn == nil {
		refreshFn = oauth.RefreshConnectionToken
	}

	callCtx, cancel := context.WithTimeout(ctx, oauthRefreshCallTimeout)
	defer cancel()

	res, err := refreshFn(callCtx, *conn)
	if err != nil {
		refresher.recordFailure(conn.ID, conn.UpdatedAt, time.Now().UTC())
		return false, err
	}
	if res == nil || strings.TrimSpace(res.AccessToken) == "" {
		refresher.recordFailure(conn.ID, conn.UpdatedAt, time.Now().UTC())
		return false, fmt.Errorf("oauth refresh returned empty access token")
	}

	conn.AccessToken = res.AccessToken
	if res.RefreshToken != "" {
		conn.RefreshToken = res.RefreshToken
	}
	if res.IDToken != "" {
		conn.IDToken = res.IDToken
	}
	if res.ExpiresIn > 0 {
		conn.ExpiresAt = time.Now().UTC().Add(time.Duration(res.ExpiresIn) * time.Second).Format(time.RFC3339)
	}
	if conn.ErrorCode == 401 || strings.EqualFold(conn.TestStatus, "expired") {
		conn.ErrorCode = 0
		conn.LastError = ""
		conn.TestStatus = "active"
	}

	if e.db != nil {
		if updated, err := e.db.UpdateProviderConnection(*conn); err == nil {
			*conn = updated
		}
	}
	refresher.clearFailure(conn.ID)
	return true, nil
}

// StartOAuthRefresher launches the background OAuth token refresh worker on the Engine.
// Calling it multiple times while already running is a safe no-op.
func (e *Engine) StartOAuthRefresher(ctx context.Context) {
	if e == nil || e.oauthRefresher == nil || e.db == nil {
		return
	}
	r := e.oauthRefresher
	r.mu.Lock()
	if r.started {
		r.mu.Unlock()
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	workerCtx, cancel := context.WithCancel(ctx)
	doneCh := make(chan struct{})
	r.started = true
	r.stopFn = cancel
	r.doneCh = doneCh
	interval := r.interval
	startupWait := r.startupWait
	r.mu.Unlock()

	if interval <= 0 {
		interval = defaultOAuthRefreshInterval
	}

	go func() {
		defer func() {
			close(doneCh)
			r.mu.Lock()
			r.started = false
			r.stopFn = nil
			r.mu.Unlock()
		}()

		if startupWait > 0 {
			timer := time.NewTimer(startupWait)
			select {
			case <-workerCtx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
		}

		e.RunOAuthRefreshPass(workerCtx)

		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-workerCtx.Done():
				return
			case <-ticker.C:
				e.RunOAuthRefreshPass(workerCtx)
			}
		}
	}()

	if e.logBuf != nil {
		e.logBuf.Infof("OAUTH", "OAuth token refresher worker started (interval=%s, lead=%s)", interval, r.leadWindow)
	}
}

// StopOAuthRefresher cancels the background OAuth refresher worker and waits for exit.
func (e *Engine) StopOAuthRefresher() {
	if e == nil || e.oauthRefresher == nil {
		return
	}
	r := e.oauthRefresher
	r.mu.Lock()
	cancel := r.stopFn
	doneCh := r.doneCh
	r.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if doneCh != nil {
		<-doneCh
	}
}

// RunOAuthRefreshPass scans active OAuth connections and proactively refreshes expiring tokens.
func (e *Engine) RunOAuthRefreshPass(ctx context.Context) (refreshed int, failed int) {
	if e == nil || e.db == nil || e.oauthRefresher == nil {
		return 0, 0
	}
	if ctx == nil {
		ctx = context.Background()
	}

	conns, err := e.db.ListProviderConnections("", true)
	if err != nil {
		if e.logBuf != nil {
			e.logBuf.Warnf("OAUTH", "oauth refresher failed to list connections: %v", err)
		}
		return 0, 0
	}

	now := time.Now().UTC()
	lead := e.oauthRefresher.leadWindow
	if lead <= 0 {
		lead = defaultOAuthRefreshLead
	}

	candidates := make([]storage.ProviderConnection, 0)
	for _, conn := range conns {
		if !needsOAuthRefresh(&conn, lead, now) {
			continue
		}
		if e.oauthRefresher.inBackoff(conn.ID, conn.UpdatedAt, now) {
			continue
		}
		candidates = append(candidates, conn)
	}
	if len(candidates) == 0 {
		return 0, 0
	}

	var (
		mu sync.Mutex
		wg sync.WaitGroup
	)
	sem := make(chan struct{}, oauthRefreshConcurrency)

	for _, c := range candidates {
		if ctx.Err() != nil {
			break
		}
		wg.Add(1)
		go func(conn storage.ProviderConnection) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			didRefresh, refreshErr := e.refreshOAuthConnection(ctx, &conn, lead)
			if refreshErr != nil {
				mu.Lock()
				failed++
				mu.Unlock()
				if e.logBuf != nil && ctx.Err() == nil {
					e.logBuf.Warnf("OAUTH", "background refresh failed provider=%s connection=%s (%s): %v", conn.Provider, conn.Name, conn.ID, refreshErr)
				}
				return
			}
			if didRefresh {
				mu.Lock()
				refreshed++
				mu.Unlock()
				if e.logBuf != nil {
					e.logBuf.Infof("OAUTH", "proactively refreshed token provider=%s connection=%s expiresAt=%s", conn.Provider, conn.Name, conn.ExpiresAt)
				}
			}
		}(c)
	}
	wg.Wait()
	return refreshed, failed
}
