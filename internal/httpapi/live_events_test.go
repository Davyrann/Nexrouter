package httpapi

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"nexroute/internal/storage"
)

func TestLiveEventsStreamBroadcastsMutations(t *testing.T) {
	srv := newOAuthTestServer(t)

	ts := httptest.NewServer(srv)
	defer ts.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/events/stream", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on /api/events/stream, got %d", resp.StatusCode)
	}

	lineCh := make(chan string, 32)
	go func() {
		scanner := bufio.NewScanner(resp.Body)
		for scanner.Scan() {
			lineCh <- scanner.Text()
		}
		close(lineCh)
	}()

	// Trigger a storage mutation and confirm an SSE change event arrives without polling.
	if _, err := srv.db.CreateProviderConnection(storage.ProviderConnection{
		Provider: "openai",
		AuthType: "apikey",
		Name:     "live-test-key",
		APIKey:   "sk-live-test",
		IsActive: true,
	}); err != nil {
		t.Fatalf("CreateProviderConnection: %v", err)
	}

	sawHealth := false
	sawProvidersChange := false
	deadline := time.After(2 * time.Second)
	for !(sawHealth && sawProvidersChange) {
		select {
		case line, ok := <-lineCh:
			if !ok {
				t.Fatalf("SSE stream closed before expected events (health=%v providers=%v)", sawHealth, sawProvidersChange)
			}
			if strings.Contains(line, `"engine":"nexroute-go"`) {
				sawHealth = true
			}
			if strings.Contains(line, `"topic":"providers"`) {
				sawProvidersChange = true
			}
		case <-deadline:
			t.Fatalf("timed out waiting for live SSE events (health=%v providers=%v)", sawHealth, sawProvidersChange)
		}
	}
}
