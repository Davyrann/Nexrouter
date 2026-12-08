package tokensaver

import (
	"crypto/sha256"
	"encoding/hex"
	"math"
	"strings"
	"sync"
	"time"
	"unicode"

	"nexroute/internal/translator"
)

const (
	DefaultCacheTTL        = 5 * time.Minute
	DefaultCacheMaxEntries = 500
	DefaultSimilarity      = 0.92
)

var cacheStopwords = map[string]bool{
	"a": true, "an": true, "the": true, "and": true, "or": true, "in": true, "on": true,
	"at": true, "to": true, "for": true, "of": true, "with": true, "is": true, "are": true,
	"was": true, "were": true, "be": true, "been": true, "being": true,
	"please": true, "can": true, "could": true, "would": true, "you": true, "tell": true, "me": true, "show": true,
	"tolong": true, "mohon": true, "bisa": true, "dong": true, "ya": true,
}

// CacheStats mirrors /api/token-saver/cache-stats.
type CacheStats struct {
	Enabled            bool  `json:"enabled"`
	Entries            int   `json:"entries"`
	MaxEntries         int   `json:"maxEntries"`
	TTLSec             int   `json:"ttlSec"`
	Hits               int64 `json:"hits"`
	ExactHits          int64 `json:"exactHits"`
	SemanticHits       int64 `json:"semanticHits"`
	Misses             int64 `json:"misses"`
	SavedPromptTokens  int64 `json:"savedPromptTokens"`
	RTKSavedTokens     int64 `json:"rtkSavedTokens"`
	PruningSavedTokens int64 `json:"pruningSavedTokens"`
}

type cacheEntry struct {
	exactHash  string
	model      string
	normSystem string
	normUser   string
	tokens     []string
	ngrams     map[string]struct{}
	response   map[string]any
	expiresAt  time.Time
	lastUsed   time.Time
}

// SemanticCache implements a dual-stage thread-safe LRU RAM prompt cache:
// Tier 1: Exact SHA-256 hash on (model, normalizedSystem, normalizedUser)
// Tier 2: Lexical-semantic similarity (0.6*tokenCosine + 0.4*char3gramJaccard >= 0.92)
// with system prompt and user prompt matched separately to prevent false positives.
type SemanticCache struct {
	mu                  sync.RWMutex
	entries             map[string]*cacheEntry
	ttl                 time.Duration
	maxEntries          int
	similarityThreshold float64

	hits         int64
	exactHits    int64
	semanticHits int64
	misses       int64
	savedTokens  int64
}

func NewSemanticCache(ttl time.Duration, maxEntries int) *SemanticCache {
	if ttl <= 0 {
		ttl = DefaultCacheTTL
	}
	if maxEntries <= 0 {
		maxEntries = DefaultCacheMaxEntries
	}
	return &SemanticCache{
		entries:             make(map[string]*cacheEntry),
		ttl:                 ttl,
		maxEntries:          maxEntries,
		similarityThreshold: DefaultSimilarity,
	}
}

func (c *SemanticCache) Configure(ttl time.Duration, maxEntries int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if ttl > 0 {
		c.ttl = ttl
	}
	if maxEntries >= 10 {
		c.maxEntries = maxEntries
	}
}

// Lookup checks Tier 1 (exact hash) then Tier 2 (lexical-semantic similarity).
// Requests with tools are never cached.
func (c *SemanticCache) Lookup(model string, payload map[string]any) (resp map[string]any, hitType string, ok bool) {
	if payload == nil || hasTools(payload) {
		return nil, "", false
	}
	sysText, userText := extractSeparatedPrompt(payload)
	if strings.TrimSpace(userText) == "" {
		return nil, "", false
	}
	normSys := normalizePrompt(sysText)
	normUser := normalizePrompt(userText)
	if normUser == "" {
		return nil, "", false
	}
	hash := computeExactHash(model, normSys, normUser)

	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()

	// Tier 1: Exact hash match.
	if e, found := c.entries[hash]; found {
		if now.Before(e.expiresAt) {
			e.lastUsed = now
			c.hits++
			c.exactHits++
			u := translator.ExtractUsage(translator.FormatOpenAI, e.response)
			c.savedTokens += u.PromptTokens + u.CompletionTokens
			return translator.DeepCopyMap(e.response), "exact", true
		}
		delete(c.entries, hash)
	}

	// Tier 2: Semantic similarity within same model & matching normalized system prompt.
	toks := tokenize(normUser)
	ngrams := charNgrams(normUser, 3)
	var best *cacheEntry
	bestSim := 0.0
	for k, e := range c.entries {
		if !now.Before(e.expiresAt) {
			delete(c.entries, k)
			continue
		}
		if e.model != model || e.normSystem != normSys {
			continue
		}
		sim := computeSimilarity(normUser, toks, ngrams, e)
		if sim >= c.similarityThreshold && sim > bestSim {
			bestSim = sim
			best = e
		}
	}

	if best != nil {
		best.lastUsed = now
		c.hits++
		c.semanticHits++
		u := translator.ExtractUsage(translator.FormatOpenAI, best.response)
		c.savedTokens += u.PromptTokens + u.CompletionTokens
		return translator.DeepCopyMap(best.response), "semantic", true
	}

	c.misses++
	return nil, "", false
}

// Store saves an OpenAI-shaped completion response into the semantic cache.
func (c *SemanticCache) Store(model string, payload, response map[string]any) {
	if payload == nil || response == nil || hasTools(payload) {
		return
	}
	sysText, userText := extractSeparatedPrompt(payload)
	normSys := normalizePrompt(sysText)
	normUser := normalizePrompt(userText)
	if normUser == "" {
		return
	}
	hash := computeExactHash(model, normSys, normUser)
	now := time.Now()

	c.mu.Lock()
	defer c.mu.Unlock()

	if len(c.entries) >= c.maxEntries {
		c.evictOldestLocked()
	}

	c.entries[hash] = &cacheEntry{
		exactHash:  hash,
		model:      model,
		normSystem: normSys,
		normUser:   normUser,
		tokens:     tokenize(normUser),
		ngrams:     charNgrams(normUser, 3),
		response:   translator.DeepCopyMap(response),
		expiresAt:  now.Add(c.ttl),
		lastUsed:   now,
	}
}

func (c *SemanticCache) evictOldestLocked() {
	var oldestKey string
	var oldestTime time.Time
	for k, e := range c.entries {
		if oldestKey == "" || e.lastUsed.Before(oldestTime) {
			oldestKey = k
			oldestTime = e.lastUsed
		}
	}
	if oldestKey != "" {
		delete(c.entries, oldestKey)
	}
}

func (c *SemanticCache) Stats(enabled bool) CacheStats {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return CacheStats{
		Enabled:           enabled,
		Entries:           len(c.entries),
		MaxEntries:        c.maxEntries,
		TTLSec:            int(c.ttl.Seconds()),
		Hits:              c.hits,
		ExactHits:         c.exactHits,
		SemanticHits:      c.semanticHits,
		Misses:            c.misses,
		SavedPromptTokens: c.savedTokens,
	}
}

func (c *SemanticCache) Clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries = make(map[string]*cacheEntry)
	c.hits = 0
	c.exactHits = 0
	c.semanticHits = 0
	c.misses = 0
	c.savedTokens = 0
}

func hasTools(payload map[string]any) bool {
	if tools, ok := payload["tools"].([]any); ok && len(tools) > 0 {
		return true
	}
	if reqObj, ok := payload["request"].(map[string]any); ok {
		if tools, ok := reqObj["tools"].([]any); ok && len(tools) > 0 {
			return true
		}
	}
	return false
}

func extractSeparatedPrompt(payload map[string]any) (systemText, userText string) {
	var sysParts []string
	var userParts []string

	if s, ok := payload["system"].(string); ok && s != "" {
		sysParts = append(sysParts, s)
	}
	if s, ok := payload["instructions"].(string); ok && s != "" {
		sysParts = append(sysParts, s)
	}

	extractMsgContent := func(v any) string {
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

	if msgs, ok := payload["messages"].([]any); ok {
		for _, raw := range msgs {
			m, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			role, _ := m["role"].(string)
			txt := extractMsgContent(m["content"])
			if txt == "" {
				continue
			}
			if role == "system" || role == "developer" {
				sysParts = append(sysParts, txt)
			} else {
				userParts = append(userParts, role+":"+txt)
			}
		}
	} else if inp, ok := payload["input"].(string); ok {
		userParts = append(userParts, inp)
	} else if inputs, ok := payload["input"].([]any); ok {
		for _, raw := range inputs {
			if m, ok := raw.(map[string]any); ok {
				role, _ := m["role"].(string)
				if txt := extractMsgContent(m["content"]); txt != "" {
					userParts = append(userParts, role+":"+txt)
				}
			}
		}
	} else if contents, ok := payload["contents"].([]any); ok {
		for _, raw := range contents {
			if m, ok := raw.(map[string]any); ok {
				role, _ := m["role"].(string)
				if txt := extractMsgContent(m["parts"]); txt != "" {
					userParts = append(userParts, role+":"+txt)
				}
			}
		}
	}

	return strings.Join(sysParts, "\n"), strings.Join(userParts, "\n")
}

func normalizePrompt(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	lastSpace := true
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			lastSpace = false
		} else if !lastSpace {
			b.WriteByte(' ')
			lastSpace = true
		}
	}
	return strings.TrimSpace(b.String())
}

func tokenize(norm string) []string {
	fields := strings.Fields(norm)
	out := make([]string, 0, len(fields))
	for _, w := range fields {
		if !cacheStopwords[w] {
			out = append(out, w)
		}
	}
	return out
}

func charNgrams(norm string, n int) map[string]struct{} {
	clean := strings.ReplaceAll(norm, " ", "")
	runes := []rune(clean)
	set := make(map[string]struct{})
	if len(runes) <= n {
		if len(runes) > 0 {
			set[string(runes)] = struct{}{}
		}
		return set
	}
	for i := 0; i <= len(runes)-n; i++ {
		set[string(runes[i:i+n])] = struct{}{}
	}
	return set
}

func computeSimilarity(normA string, tokensA []string, ngramsA map[string]struct{}, b *cacheEntry) float64 {
	if normA == b.normUser {
		return 1.0
	}
	wSim := tokenCosine(tokensA, b.tokens)
	cSim := jaccard(ngramsA, b.ngrams)
	return 0.6*wSim + 0.4*cSim
}

func tokenCosine(a, b []string) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	fa := make(map[string]float64, len(a))
	fb := make(map[string]float64, len(b))
	for _, t := range a {
		fa[t]++
	}
	for _, t := range b {
		fb[t]++
	}
	var dot, magA, magB float64
	for t, va := range fa {
		magA += va * va
		if vb, ok := fb[t]; ok {
			dot += va * vb
		}
	}
	for _, vb := range fb {
		magB += vb * vb
	}
	if magA == 0 || magB == 0 {
		return 0
	}
	return dot / (math.Sqrt(magA) * math.Sqrt(magB))
}

func jaccard(a, b map[string]struct{}) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	inter := 0
	for k := range a {
		if _, ok := b[k]; ok {
			inter++
		}
	}
	union := len(a) + len(b) - inter
	if union == 0 {
		return 0
	}
	return float64(inter) / float64(union)
}

func computeExactHash(model, normSys, normUser string) string {
	h := sha256.Sum256([]byte(model + "\x00" + normSys + "\x00" + normUser))
	return hex.EncodeToString(h[:])
}
