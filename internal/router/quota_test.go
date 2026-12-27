package router

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"nexroute/internal/storage"
)

func TestQuotaCacheHitMetadataOverlayAndInvalidation(t *testing.T) {
	eng, db, _ := setupRouterEnv(t)

	conn, err := db.CreateProviderConnection(storage.ProviderConnection{
		Provider: "freepi",
		AuthType: "oauth",
		Name:     "Account One",
		Email:    "one@example.com",
		IsActive: true,
		APIKey:   "token-v1",
	})
	if err != nil {
		t.Fatalf("CreateProviderConnection: %v", err)
	}

	settings, _ := db.GetSettings()
	fp := quotaCacheFingerprint(conn, settings)
	now := time.Now()
	eng.quotaCache.set(conn.ID, fp, ProviderQuotaDTO{
		ConnectionID: conn.ID,
		Provider:     "freepi",
		ProviderName: "FreePI",
		Name:         conn.Name,
		Email:        conn.Email,
		IsActive:     true,
		Plan:         "pro",
		FetchedAt:    now.UTC().Format(time.RFC3339),
		Quotas: []QuotaWindow{
			{ID: "daily-credits", Label: "Daily Credits", Used: 100, Limit: 1000, Remaining: 900, RemainingPercent: 90, Unit: "credits"},
		},
	}, now)

	// Toggle isActive and rename in SQLite; cached quotas must still hit and reflect updated DB metadata.
	conn.IsActive = false
	conn.Name = "Renamed Account"
	if _, err := db.UpdateProviderConnection(conn); err != nil {
		t.Fatalf("UpdateProviderConnection: %v", err)
	}

	list, err := eng.FetchAllProviderQuotasWithRefresh(context.Background(), false)
	if err != nil {
		t.Fatalf("FetchAllProviderQuotasWithRefresh: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("expected 1 quota account, got %d", len(list))
	}
	got := list[0]
	if !got.Cached {
		t.Fatalf("expected cached=true on hit after metadata-only change")
	}
	if got.IsActive {
		t.Fatalf("expected updated IsActive=false to overlay cached entry")
	}
	if got.Name != "Renamed Account" {
		t.Fatalf("expected updated Name='Renamed Account', got %q", got.Name)
	}
	if len(got.Quotas) != 1 || got.Quotas[0].Remaining != 900 {
		t.Fatalf("unexpected cached quotas: %+v", got.Quotas)
	}

	// Mutating credentials must invalidate fingerprint match automatically.
	conn.APIKey = "token-v2"
	newFP := quotaCacheFingerprint(conn, settings)
	if newFP == fp {
		t.Fatalf("expected fingerprint to change after APIKey update")
	}
	if _, ok := eng.quotaCache.get(conn, newFP, now); ok {
		t.Fatalf("expected cache miss when credential fingerprint changed")
	}

	// Deleting connection must prune stale cache entries on next list.
	if err := db.DeleteProviderConnection(conn.ID); err != nil {
		t.Fatalf("DeleteProviderConnection: %v", err)
	}
	list, err = eng.FetchAllProviderQuotasWithRefresh(context.Background(), false)
	if err != nil {
		t.Fatalf("FetchAllProviderQuotasWithRefresh after delete: %v", err)
	}
	if len(list) != 0 {
		t.Fatalf("expected 0 quota accounts after delete, got %d", len(list))
	}
	if _, ok := eng.quotaCache.get(conn, fp, now); ok {
		t.Fatalf("expected deleted connection to be pruned from quota cache")
	}
}

type quotaMockRT func(*http.Request) (*http.Response, error)

func (f quotaMockRT) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestAdcodeAndOpenRouterQuotaParsers(t *testing.T) {
	// ADCode Tagflow quota schema
	adClient := &http.Client{Transport: quotaMockRT(func(r *http.Request) (*http.Response, error) {
		body := `{"credits":{"session":{"limit":100,"used":25,"remaining":75,"resetsAt":"2026-12-28T00:00:00Z"},"weekly":{"limit":500,"used":100,"remaining":400}},"tokens":{"free":{"limit":1000,"used":200,"remaining":800}},"wallet":{"promo":{"name":"Launch"}}}`
		return &http.Response{
			StatusCode: 200,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(strings.NewReader(body)),
		}, nil
	})}
	adWindows, adPlan, err := fetchAdcodeQuota(context.Background(), adClient, storage.ProviderConnection{
		Provider:    "adcode",
		AccessToken: "eyJfake.jwt.tok",
	}, "eyJfake.jwt.tok")
	if err != nil {
		t.Fatalf("fetchAdcodeQuota: %v", err)
	}
	if adPlan != "ADCode Free (Launch promo)" || len(adWindows) != 3 {
		t.Fatalf("unexpected adcode quota: plan=%q windows=%+v", adPlan, adWindows)
	}

	// OpenRouter paid key (/api/v1/key + /api/v1/credits + effective_budget + free_model_daily_requests)
	orClient := &http.Client{Transport: quotaMockRT(func(r *http.Request) (*http.Response, error) {
		var body string
		if strings.HasSuffix(r.URL.Path, "/key") {
			body = `{"data":{"is_free_tier":false,"effective_budget":{"limit_usd":20,"spend_usd":4.5,"resets_at":"2026-12-31T00:00:00Z"},"free_model_daily_requests":{"used":3,"limit":50}}}`
		} else {
			body = `{"data":{"total_credits":50,"total_usage":12.25}}`
		}
		return &http.Response{
			StatusCode: 200,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(strings.NewReader(body)),
		}, nil
	})}
	orWindows, orPlan, err := fetchOpenRouterQuota(context.Background(), orClient, "sk-or-test")
	if err != nil {
		t.Fatalf("fetchOpenRouterQuota: %v", err)
	}
	if orPlan != "OpenRouter" || len(orWindows) != 3 {
		t.Fatalf("unexpected openrouter quota: plan=%q windows=%+v", orPlan, orWindows)
	}
}
