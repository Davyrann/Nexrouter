package router

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"nexroute/internal/oauth"
	"nexroute/internal/storage"
)

func TestOAuthRefresherPassRefreshesExpiringAndSkipsFreshOrInactive(t *testing.T) {
	eng, db, _ := setupRouterEnv(t)

	now := time.Now().UTC()
	expiringSoon := now.Add(4 * time.Minute).Format(time.RFC3339)
	stillFresh := now.Add(45 * time.Minute).Format(time.RFC3339)

	cExpiring, err := db.CreateProviderConnection(storage.ProviderConnection{
		Provider:     "claude",
		AuthType:     "oauth",
		Name:         "expiring-claude",
		AccessToken:  "old-access-1",
		RefreshToken: "rt-1",
		ExpiresAt:    expiringSoon,
		IsActive:     true,
		TestStatus:   "expired",
		ErrorCode:    401,
		LastError:    "token expired",
	})
	if err != nil {
		t.Fatal(err)
	}

	cEmptyAccess, err := db.CreateProviderConnection(storage.ProviderConnection{
		Provider:     "codex",
		AuthType:     "oauth",
		Name:         "empty-access-codex",
		AccessToken:  "",
		RefreshToken: "rt-2",
		IsActive:     true,
	})
	if err != nil {
		t.Fatal(err)
	}

	cFresh, err := db.CreateProviderConnection(storage.ProviderConnection{
		Provider:     "gemini-cli",
		AuthType:     "oauth",
		Name:         "fresh-gemini",
		AccessToken:  "fresh-access-3",
		RefreshToken: "rt-3",
		ExpiresAt:    stillFresh,
		IsActive:     true,
	})
	if err != nil {
		t.Fatal(err)
	}

	_, err = db.CreateProviderConnection(storage.ProviderConnection{
		Provider:     "claude",
		AuthType:     "oauth",
		Name:         "inactive-claude",
		AccessToken:  "inactive-access",
		RefreshToken: "rt-4",
		ExpiresAt:    expiringSoon,
		IsActive:     false,
	})
	if err != nil {
		t.Fatal(err)
	}

	_, err = db.CreateProviderConnection(storage.ProviderConnection{
		Provider: "openai",
		AuthType: "apikey",
		Name:     "apikey-openai",
		APIKey:   "sk-test",
		IsActive: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	calledIDs := make(map[string]int)
	eng.oauthRefresher.refreshFn = func(_ context.Context, conn storage.ProviderConnection) (*oauth.TokenResult, error) {
		mu.Lock()
		calledIDs[conn.ID]++
		mu.Unlock()
		return &oauth.TokenResult{
			AccessToken:  "refreshed-" + conn.Name,
			RefreshToken: "next-" + conn.RefreshToken,
			ExpiresIn:    3600,
		}, nil
	}

	refreshed, failed := eng.RunOAuthRefreshPass(context.Background())
	if refreshed != 2 || failed != 0 {
		t.Fatalf("expected refreshed=2 failed=0, got refreshed=%d failed=%d", refreshed, failed)
	}

	got1, err := db.GetProviderConnection(cExpiring.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got1.AccessToken != "refreshed-expiring-claude" || got1.RefreshToken != "next-rt-1" {
		t.Fatalf("expected updated tokens for cExpiring, got access=%q refresh=%q", got1.AccessToken, got1.RefreshToken)
	}
	if got1.ErrorCode != 0 || got1.LastError != "" || got1.TestStatus != "active" {
		t.Fatalf("expected expired auth status cleared, got status=%q code=%d err=%q", got1.TestStatus, got1.ErrorCode, got1.LastError)
	}

	got2, err := db.GetProviderConnection(cEmptyAccess.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got2.AccessToken != "refreshed-empty-access-codex" {
		t.Fatalf("expected cEmptyAccess refreshed, got %q", got2.AccessToken)
	}

	got3, err := db.GetProviderConnection(cFresh.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got3.AccessToken != "fresh-access-3" {
		t.Fatalf("expected fresh connection untouched, got %q", got3.AccessToken)
	}
	if calledIDs[cFresh.ID] != 0 {
		t.Fatalf("expected fresh connection not called, called %d times", calledIDs[cFresh.ID])
	}
}

func TestOAuthRefresherConcurrencySingleRefreshPerConnection(t *testing.T) {
	eng, db, _ := setupRouterEnv(t)

	conn, err := db.CreateProviderConnection(storage.ProviderConnection{
		Provider:     "claude",
		AuthType:     "oauth",
		Name:         "concurrent-claude",
		AccessToken:  "stale-access",
		RefreshToken: "single-use-rt",
		ExpiresAt:    time.Now().UTC().Add(1 * time.Minute).Format(time.RFC3339),
		IsActive:     true,
	})
	if err != nil {
		t.Fatal(err)
	}

	var calls atomic.Int32
	eng.oauthRefresher.refreshFn = func(_ context.Context, c storage.ProviderConnection) (*oauth.TokenResult, error) {
		n := calls.Add(1)
		if n > 1 {
			return nil, errors.New("rotating refresh token reused")
		}
		time.Sleep(30 * time.Millisecond)
		return &oauth.TokenResult{
			AccessToken:  "fresh-single-access",
			RefreshToken: "rotated-rt-2",
			ExpiresIn:    3600,
		}, nil
	}

	const workers = 6
	var wg sync.WaitGroup
	wg.Add(workers)
	results := make([]storage.ProviderConnection, workers)
	for i := 0; i < workers; i++ {
		go func(idx int) {
			defer wg.Done()
			local := conn
			eng.ensureFreshOAuthToken(context.Background(), &local)
			results[idx] = local
		}(i)
	}
	wg.Wait()

	if calls.Load() != 1 {
		t.Fatalf("expected exactly 1 upstream refresh call, got %d", calls.Load())
	}
	for i, res := range results {
		if res.AccessToken != "fresh-single-access" {
			t.Fatalf("worker %d expected updated AccessToken, got %q", i, res.AccessToken)
		}
	}
}

func TestOAuthRefresherBackoffAndLifecycle(t *testing.T) {
	eng, db, _ := setupRouterEnv(t)

	conn, err := db.CreateProviderConnection(storage.ProviderConnection{
		Provider:     "kiro",
		AuthType:     "oauth",
		Name:         "flaky-kiro",
		AccessToken:  "expired-access",
		RefreshToken: "rt-flaky",
		ExpiresAt:    time.Now().UTC().Add(1 * time.Minute).Format(time.RFC3339),
		IsActive:     true,
	})
	if err != nil {
		t.Fatal(err)
	}

	var calls atomic.Int32
	shouldFail := atomic.Bool{}
	shouldFail.Store(true)

	eng.oauthRefresher.startupWait = 10 * time.Millisecond
	eng.oauthRefresher.interval = 25 * time.Millisecond
	eng.oauthRefresher.refreshFn = func(_ context.Context, c storage.ProviderConnection) (*oauth.TokenResult, error) {
		calls.Add(1)
		if shouldFail.Load() {
			return nil, errors.New("temporary 503")
		}
		return &oauth.TokenResult{
			AccessToken:  "recovered-access",
			RefreshToken: "rt-recovered",
			ExpiresIn:    3600,
		}, nil
	}

	// First pass fails and places connection in backoff.
	refreshed, failed := eng.RunOAuthRefreshPass(context.Background())
	if refreshed != 0 || failed != 1 || calls.Load() != 1 {
		t.Fatalf("unexpected first pass counts: refreshed=%d failed=%d calls=%d", refreshed, failed, calls.Load())
	}

	// Immediate second pass skips due to backoff.
	refreshed, failed = eng.RunOAuthRefreshPass(context.Background())
	if refreshed != 0 || failed != 0 || calls.Load() != 1 {
		t.Fatalf("expected backoff skip, got refreshed=%d failed=%d calls=%d", refreshed, failed, calls.Load())
	}

	// Updating the connection (e.g., user re-authenticates) resets backoff; start background loop.
	shouldFail.Store(false)
	conn.RefreshToken = "rt-reauth"
	time.Sleep(5 * time.Millisecond) // guarantee UpdatedAt timestamp differs
	if _, err := db.UpdateProviderConnection(conn); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	eng.StartOAuthRefresher(ctx)

	deadline := time.Now().Add(2 * time.Second)
	recovered := false
	for time.Now().Before(deadline) {
		latest, err := db.GetProviderConnection(conn.ID)
		if err == nil && latest.AccessToken == "recovered-access" {
			recovered = true
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	eng.StopOAuthRefresher()

	if !recovered {
		t.Fatalf("expected background worker loop to refresh connection after backoff reset")
	}
}
