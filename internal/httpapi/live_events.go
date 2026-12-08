package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"
)

// LiveEvent describes a backend state mutation pushed to connected browser tabs over SSE.
type LiveEvent struct {
	Topic string `json:"topic"`
	TS    string `json:"ts"`
}

// LiveHub broadcasts state-change events to active /api/events/stream subscribers.
type LiveHub struct {
	mu   sync.RWMutex
	subs map[chan LiveEvent]struct{}
}

func NewLiveHub() *LiveHub {
	return &LiveHub{
		subs: make(map[chan LiveEvent]struct{}),
	}
}

func (h *LiveHub) Subscribe() (<-chan LiveEvent, func()) {
	ch := make(chan LiveEvent, 32)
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

func (h *LiveHub) Publish(topic string) {
	if h == nil || topic == "" {
		return
	}
	ev := LiveEvent{
		Topic: topic,
		TS:    time.Now().UTC().Format(time.RFC3339Nano),
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	for ch := range h.subs {
		select {
		case ch <- ev:
		default:
			// Drop if a client buffer is full rather than blocking database writes.
		}
	}
}

func (s *Server) handleEventsStream(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "Streaming unsupported", "stream_unsupported")
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	_, _ = fmt.Fprint(w, "retry: 2000\n\n")

	sendHealth := func() {
		if b, err := json.Marshal(s.buildHealthPayload()); err == nil {
			_, _ = fmt.Fprintf(w, "event: health\ndata: %s\n\n", b)
			flusher.Flush()
		}
	}

	sendHealth()

	ch, unsub := s.liveEvents.Subscribe()
	defer unsub()

	ticker := time.NewTicker(8 * time.Second)
	defer ticker.Stop()

	ctx := r.Context()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			sendHealth()
		case ev, open := <-ch:
			if !open {
				return
			}
			if b, err := json.Marshal(ev); err == nil {
				_, _ = fmt.Fprintf(w, "event: change\ndata: %s\n\n", b)
				flusher.Flush()
			}
			// Also emit updated provider/key counts on relevant mutations.
			if ev.Topic == "providers" || ev.Topic == "keys" {
				sendHealth()
			}
		}
	}
}
