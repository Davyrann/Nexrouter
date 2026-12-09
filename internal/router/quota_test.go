package router

import (
	"context"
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
