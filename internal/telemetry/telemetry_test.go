package telemetry

import (
	"path/filepath"
	"testing"
	"time"

	"nexroute/internal/storage"
)

func TestLogBufferAndUsageHub(t *testing.T) {
	buf := NewLogBuffer(3)
	ch, unsub := buf.Subscribe()
	defer unsub()

	buf.Infof("ROUTER", "line %d", 1)
	buf.Warnf("ROUTER", "line %d", 2)
	buf.Errorf("ROUTER", "line %d", 3)
	buf.Infof("ROUTER", "line %d", 4) // evicts line 1

	lines := buf.Lines(10)
	if len(lines) != 3 || lines[0].Message != "line 2" || lines[2].Message != "line 4" {
		t.Fatalf("unexpected ring buffer lines: %+v", lines)
	}

	select {
	case ev := <-ch:
		if ev.Type != "line" || ev.Line == nil {
			t.Fatalf("unexpected log event: %+v", ev)
		}
	case <-time.After(time.Second):
		t.Fatalf("expected log SSE event")
	}

	buf.Clear()
	if len(buf.Lines(10)) != 0 {
		t.Fatalf("expected empty buffer after Clear")
	}

	// UsageHub active tracking & pricing override cost calculation.
	db, err := storage.Open(filepath.Join(t.TempDir(), "data.sqlite"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()

	hub := NewUsageHub(db)
	uch, uUnsub := hub.Subscribe()
	defer uUnsub()

	hub.StartRequest("c1", "Primary", "openai", "gpt-4o")
	if hub.ActiveCount() != 1 || hub.ActiveCountForConnection("c1") != 1 {
		t.Fatalf("expected active count 1")
	}
	select {
	case ev := <-uch:
		if ev.Type != "pending" || len(ev.Active) != 1 {
			t.Fatalf("unexpected usage event: %+v", ev)
		}
	case <-time.After(time.Second):
		t.Fatalf("expected pending broadcast")
	}
	hub.FinishRequest("c1", "Primary", "openai", "gpt-4o")
	if hub.ActiveCount() != 0 {
		t.Fatalf("expected active count 0 after FinishRequest")
	}

	// Built-in pricing vs DB override.
	defaultCost := hub.CalculateCost("openai", "gpt-4o", 1_000_000, 0, 0)
	if defaultCost <= 0 {
		t.Fatalf("expected positive default cost for openai/gpt-4o, got %f", defaultCost)
	}
	_ = db.SetPricingOverride("openai/gpt-4o", storage.PriceEntry{InputPer1M: 10.0, OutputPer1M: 20.0})
	overrideCost := hub.CalculateCost("openai", "gpt-4o", 500_000, 500_000, 0)
	if overrideCost != 15.0 {
		t.Fatalf("expected override cost 15.0, got %f", overrideCost)
	}
}
