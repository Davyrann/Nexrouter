package router

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strings"
	"sync"
	"time"

	"nexroute/internal/catalog"
	"nexroute/internal/storage"
)

const (
	defaultAffinityTTL = 5 * time.Minute
	maxAffinityEntries = 5000
)

var providerCacheTTL = map[string]time.Duration{
	"anthropic":   5 * time.Minute,
	"openai":      5 * time.Minute,
	"codex":       5 * time.Minute,
	"azure":       5 * time.Minute,
	"kimi":        5 * time.Minute,
	"qwen":        5 * time.Minute,
	"gemini":      60 * time.Minute,
	"vertex":      60 * time.Minute,
	"antigravity": 60 * time.Minute,
	"deepseek":    60 * time.Minute,
	"glm":         60 * time.Minute,
}

type affinityRecord struct {
	connectionID string
	expiresAt    time.Time
	lastUsedAt   time.Time
	ttl          time.Duration
}

// AffinityStore preserves upstream prompt KV-cache hits by pinning multi-turn conversations
// to their warm provider connection, backed by SQLite kv (scope: conversationAffinity).
type AffinityStore struct {
	db      *storage.DB
	maxSize int

	mu    sync.RWMutex
	items map[string]*affinityRecord
}

func NewAffinityStore(db *storage.DB) *AffinityStore {
	s := &AffinityStore{
		db:      db,
		maxSize: maxAffinityEntries,
		items:   make(map[string]*affinityRecord),
	}
	s.hydrate()
	return s
}

func (s *AffinityStore) hydrate() {
	if s.db == nil {
		return
	}
	entries, err := s.db.ListAffinityEntries()
	if err != nil {
		return
	}
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, e := range entries {
		exp := time.UnixMilli(e.ExpiresAtMs)
		if !exp.After(now) {
			_ = s.db.DeleteAffinityEntry(k)
			continue
		}
		if len(s.items) >= s.maxSize {
			break
		}
		ttl := time.Duration(e.TTLMs) * time.Millisecond
		if ttl <= 0 {
			ttl = defaultAffinityTTL
		}
		s.items[k] = &affinityRecord{
			connectionID: e.ConnectionID,
			expiresAt:    exp,
			lastUsedAt:   now,
			ttl:          ttl,
		}
	}
}

func canonicalAffinityProvider(provider string) string {
	if resolved := catalog.ResolveProviderID(provider); resolved != "" {
		return resolved
	}
	return strings.ToLower(strings.TrimSpace(provider))
}

func ttlForProvider(provider string) time.Duration {
	if d, ok := providerCacheTTL[canonicalAffinityProvider(provider)]; ok {
		return d
	}
	return defaultAffinityTTL
}

// DeriveConversationKey builds a stable conversation fingerprint from explicit session headers,
// body session/prompt_cache_key fields, or a SHA-256 hash of (model, first user/system text, caller).
func DeriveConversationKey(headers http.Header, payload map[string]any, apiKey, clientIP string) string {
	if headers != nil {
		for _, h := range []string{"X-Session-Id", "X-Conversation-Id", "X-Claude-Session-Id", "Session-Id", "Conversation-Id"} {
			if v := strings.TrimSpace(headers.Get(h)); v != "" {
				return "hdr:" + v
			}
		}
	}
	if payload != nil {
		for _, field := range []string{"session_id", "conversation_id", "prompt_cache_key"} {
			if v, ok := payload[field].(string); ok && strings.TrimSpace(v) != "" {
				return "body:" + strings.TrimSpace(v)
			}
		}
		if meta, ok := payload["metadata"].(map[string]any); ok {
			for _, f := range []string{"user_id", "session_id"} {
				if v, ok := meta[f].(string); ok && strings.TrimSpace(v) != "" {
					return "meta:" + strings.TrimSpace(v)
				}
			}
		}

		// Stable conversation prefix hash.
		var sysText, firstUser string
		extractMsgs := func(list []any) {
			for _, raw := range list {
				m, ok := raw.(map[string]any)
				if !ok {
					continue
				}
				role, _ := m["role"].(string)
				txt := extractMsgText(m["content"])
				if txt == "" {
					txt = extractMsgText(m["parts"])
				}
				if txt == "" {
					continue
				}
				if len(txt) > 500 {
					txt = txt[:500]
				}
				if role == "system" && sysText == "" {
					sysText = txt
				} else if role == "user" && firstUser == "" {
					firstUser = txt
				}
				if sysText != "" && firstUser != "" {
					break
				}
			}
		}
		if msgs, ok := payload["messages"].([]any); ok {
			extractMsgs(msgs)
		} else if inputs, ok := payload["input"].([]any); ok {
			extractMsgs(inputs)
		} else if contents, ok := payload["contents"].([]any); ok {
			extractMsgs(contents)
		}

		model, _ := payload["model"].(string)
		anchor := firstUser
		if anchor == "" {
			anchor = sysText
		}
		if strings.TrimSpace(anchor) != "" {
			sum := sha256.Sum256([]byte(strings.TrimSpace(model) + "\x00" + anchor))
			caller := "ip:" + clientIP
			if apiKey != "" {
				ks := sha256.Sum256([]byte(apiKey))
				caller = "key:" + hex.EncodeToString(ks[:])[:10]
			}
			return "prefix:" + caller + ":" + hex.EncodeToString(sum[:])[:20]
		}
	}
	return ""
}

func extractMsgText(v any) string {
	switch c := v.(type) {
	case string:
		return c
	case []any:
		var parts []string
		for _, item := range c {
			if m, ok := item.(map[string]any); ok {
				if t, _ := m["text"].(string); t != "" {
					parts = append(parts, t)
				}
			}
		}
		return strings.Join(parts, " ")
	}
	return ""
}

func (s *AffinityStore) Get(provider, convKey string) string {
	if provider == "" || convKey == "" {
		return ""
	}
	storeKey := canonicalAffinityProvider(provider) + ":" + convKey
	s.mu.RLock()
	rec, ok := s.items[storeKey]
	s.mu.RUnlock()
	if !ok {
		return ""
	}
	if !rec.expiresAt.After(time.Now()) {
		s.Clear(provider, convKey)
		return ""
	}
	return rec.connectionID
}

func (s *AffinityStore) Set(provider, convKey, connID string) {
	if provider == "" || convKey == "" || connID == "" {
		return
	}
	pKey := canonicalAffinityProvider(provider)
	storeKey := pKey + ":" + convKey
	ttl := ttlForProvider(pKey)
	now := time.Now()
	exp := now.Add(ttl)

	s.mu.Lock()
	if len(s.items) >= s.maxSize {
		s.evictOldestLocked()
	}
	s.items[storeKey] = &affinityRecord{
		connectionID: connID,
		expiresAt:    exp,
		lastUsedAt:   now,
		ttl:          ttl,
	}
	s.mu.Unlock()

	if s.db != nil {
		_ = s.db.SetAffinityEntry(storeKey, storage.AffinityEntry{
			ConnectionID: connID,
			ExpiresAtMs:  exp.UnixMilli(),
			TTLMs:        ttl.Milliseconds(),
		})
	}
}

func (s *AffinityStore) Clear(provider, convKey string) {
	if provider == "" || convKey == "" {
		return
	}
	storeKey := canonicalAffinityProvider(provider) + ":" + convKey
	s.mu.Lock()
	delete(s.items, storeKey)
	s.mu.Unlock()
	if s.db != nil {
		_ = s.db.DeleteAffinityEntry(storeKey)
	}
}

func (s *AffinityStore) evictOldestLocked() {
	var oldestKey string
	var oldest time.Time
	for k, v := range s.items {
		if oldestKey == "" || v.lastUsedAt.Before(oldest) {
			oldestKey = k
			oldest = v.lastUsedAt
		}
	}
	if oldestKey != "" {
		delete(s.items, oldestKey)
		if s.db != nil {
			_ = s.db.DeleteAffinityEntry(oldestKey)
		}
	}
}
