package telemetry

import (
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const DefaultLogBufferCap = 500

// LogEntry represents a structured line in the live gateway console log buffer.
type LogEntry struct {
	ID        int64          `json:"id"`
	Timestamp string         `json:"timestamp"`
	Level     string         `json:"level"` // info | warn | error | debug
	Component string         `json:"component"`
	Message   string         `json:"message"`
	Fields    map[string]any `json:"fields,omitempty"`
}

// LogEvent is pushed to SSE subscribers on /api/translator/console-logs/stream.
type LogEvent struct {
	Type  string     `json:"type"` // init | line | clear
	Line  *LogEntry  `json:"line,omitempty"`
	Lines []LogEntry `json:"lines,omitempty"`
}

// LogBuffer is a thread-safe circular buffer of recent gateway logs with SSE fan-out.
type LogBuffer struct {
	cap int
	seq atomic.Int64

	mu   sync.RWMutex
	ring []LogEntry
	subs map[chan LogEvent]struct{}
}

func NewLogBuffer(capacity int) *LogBuffer {
	if capacity <= 0 {
		capacity = DefaultLogBufferCap
	}
	return &LogBuffer{
		cap:  capacity,
		ring: make([]LogEntry, 0, capacity),
		subs: make(map[chan LogEvent]struct{}),
	}
}

// Log appends a log entry to the ring buffer and broadcasts it to all active SSE subscribers.
func (b *LogBuffer) Log(level, component, message string, fields map[string]any) LogEntry {
	entry := LogEntry{
		ID:        b.seq.Add(1),
		Timestamp: time.Now().UTC().Format(time.RFC3339Nano),
		Level:     strings.ToLower(strings.TrimSpace(level)),
		Component: strings.ToUpper(strings.TrimSpace(component)),
		Message:   message,
		Fields:    fields,
	}
	if entry.Level == "" {
		entry.Level = "info"
	}

	b.mu.Lock()
	if len(b.ring) >= b.cap {
		copy(b.ring, b.ring[1:])
		b.ring[len(b.ring)-1] = entry
	} else {
		b.ring = append(b.ring, entry)
	}
	subs := make([]chan LogEvent, 0, len(b.subs))
	for ch := range b.subs {
		subs = append(subs, ch)
	}
	b.mu.Unlock()

	ev := LogEvent{Type: "line", Line: &entry}
	for _, ch := range subs {
		select {
		case ch <- ev:
		default:
		}
	}
	return entry
}

func (b *LogBuffer) Infof(component, format string, args ...any) {
	b.Log("info", component, fmt.Sprintf(format, args...), nil)
}

func (b *LogBuffer) Warnf(component, format string, args ...any) {
	b.Log("warn", component, fmt.Sprintf(format, args...), nil)
}

func (b *LogBuffer) Errorf(component, format string, args ...any) {
	b.Log("error", component, fmt.Sprintf(format, args...), nil)
}

// Lines returns up to the most recent limit log entries (oldest first).
func (b *LogBuffer) Lines(limit int) []LogEntry {
	b.mu.RLock()
	defer b.mu.RUnlock()
	if limit <= 0 || limit >= len(b.ring) {
		out := make([]LogEntry, len(b.ring))
		copy(out, b.ring)
		return out
	}
	start := len(b.ring) - limit
	out := make([]LogEntry, limit)
	copy(out, b.ring[start:])
	return out
}

// Clear empties the circular buffer and notifies all SSE subscribers.
func (b *LogBuffer) Clear() {
	b.mu.Lock()
	b.ring = b.ring[:0]
	subs := make([]chan LogEvent, 0, len(b.subs))
	for ch := range b.subs {
		subs = append(subs, ch)
	}
	b.mu.Unlock()

	ev := LogEvent{Type: "clear"}
	for _, ch := range subs {
		select {
		case ch <- ev:
		default:
		}
	}
}

// Subscribe registers an SSE subscriber channel and returns an unsubscribe cleanup func.
func (b *LogBuffer) Subscribe() (chan LogEvent, func()) {
	ch := make(chan LogEvent, 64)
	b.mu.Lock()
	b.subs[ch] = struct{}{}
	b.mu.Unlock()

	return ch, func() {
		b.mu.Lock()
		if _, ok := b.subs[ch]; ok {
			delete(b.subs, ch)
			close(ch)
		}
		b.mu.Unlock()
	}
}
