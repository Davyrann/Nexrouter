package auth

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"nexroute/internal/storage"
)

const (
	jailThreshold        = 5
	jailBaseDuration     = 5 * time.Minute
	challengeTTL         = 5 * time.Minute
	maxVoucherClaims24h  = 3
)

// JailedIP represents an in-memory progressively jailed client address.
type JailedIP struct {
	IP           string `json:"ip"`
	Reason       string `json:"reason"`
	Failures     int    `json:"failures"`
	JailedAt     string `json:"jailedAt"`
	ExpiresAt    string `json:"expiresAt"`
	RemainingSec int64  `json:"remainingSec"`
}

// Challenge is a single-use Bansos math Proof-of-Work challenge.
type Challenge struct {
	ChallengeID string `json:"challengeId"`
	Question    string `json:"question"`
	Difficulty  int    `json:"difficulty"`
	ExpiresAt   string `json:"expiresAt"`
}

type storedChallenge struct {
	answer    int
	clientIP  string
	expiresAt time.Time
}

type jailEntry struct {
	ip        string
	reason    string
	failures  int
	jailedAt  time.Time
	expiresAt time.Time
}

// SecurityGate provides loopback-only trusted-proxy IP extraction, probe path blocking,
// progressive in-memory IP jailing, and Bansos voucher anti-abuse challenges & mutexes.
type SecurityGate struct {
	db *storage.DB

	mu          sync.Mutex
	jail        map[string]*jailEntry
	challenges  map[string]storedChallenge
	claimLocks  map[string]bool
}

func NewSecurityGate(db *storage.DB) *SecurityGate {
	return &SecurityGate{
		db:         db,
		jail:       make(map[string]*jailEntry),
		challenges: make(map[string]storedChallenge),
		claimLocks: make(map[string]bool),
	}
}

// RealClientIP derives the client IP from r.RemoteAddr. Forwarding headers
// (CF-Connecting-IP, X-Real-IP, X-Forwarded-For) are honored ONLY when the TCP peer
// is a loopback reverse proxy (127.0.0.1 / ::1), preventing client IP spoofing.
func RealClientIP(r *http.Request) string {
	socketIP := extractHost(r.RemoteAddr)
	if IsLoopbackIP(socketIP) {
		if cf := normalizeIP(r.Header.Get("CF-Connecting-IP")); cf != "" {
			return cf
		}
		if xri := normalizeIP(r.Header.Get("X-Real-IP")); xri != "" {
			return xri
		}
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			first := strings.Split(xff, ",")[0]
			if parsed := normalizeIP(first); parsed != "" {
				return parsed
			}
		}
	}
	return normalizeIP(socketIP)
}

func extractHost(addr string) string {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return ""
	}
	if h, _, err := net.SplitHostPort(addr); err == nil {
		return h
	}
	return addr
}

func normalizeIP(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "[")
	s = strings.TrimSuffix(s, "]")
	s = strings.TrimPrefix(s, "::ffff:")
	if ip := net.ParseIP(s); ip != nil {
		return ip.String()
	}
	return s
}

// IsLoopbackIP reports whether ip is localhost / 127.0.0.0/8 / ::1.
func IsLoopbackIP(ipStr string) bool {
	s := normalizeIP(ipStr)
	if s == "" {
		return false
	}
	if strings.EqualFold(s, "localhost") {
		return true
	}
	ip := net.ParseIP(s)
	return ip != nil && ip.IsLoopback()
}

// IsPrivateOrLoopbackIP reports whether ip is loopback or RFC1918/RFC4193 private LAN.
func IsPrivateOrLoopbackIP(ipStr string) bool {
	s := normalizeIP(ipStr)
	if IsLoopbackIP(s) {
		return true
	}
	ip := net.ParseIP(s)
	if ip == nil {
		return false
	}
	return ip.IsPrivate() || ip.IsLinkLocalUnicast()
}

var probePathRe = regexp.MustCompile(`(?i)(/\.(env|git|sqlite|bak|key|conf|sh|sql|jsonl)|wp-admin|phpmyadmin)`)

// IsProbePath returns true for path traversal or common credential/scanner probe paths.
func IsProbePath(p string) bool {
	if strings.Contains(p, "..") {
		return true
	}
	return probePathRe.MatchString(p)
}

// RecordLoginFailure increments failure count for ip and progressively jails it once
// threshold is reached. Returns (jailedNow, remainingBeforeJail, retryAfterSec).
func (g *SecurityGate) RecordLoginFailure(ip, reason string) (bool, int, int64) {
	ip = normalizeIP(ip)
	if ip == "" || IsLoopbackIP(ip) {
		return false, jailThreshold, 0
	}
	g.mu.Lock()
	defer g.mu.Unlock()

	now := time.Now().UTC()
	entry := g.jail[ip]
	if entry == nil {
		entry = &jailEntry{ip: ip}
		g.jail[ip] = entry
	}
	entry.failures++
	entry.reason = reason
	if entry.failures >= jailThreshold {
		mult := entry.failures - jailThreshold + 1
		if mult > 24 {
			mult = 24
		}
		dur := jailBaseDuration * time.Duration(mult)
		entry.jailedAt = now
		entry.expiresAt = now.Add(dur)
		return true, 0, int64(dur.Seconds())
	}
	return false, jailThreshold - entry.failures, 0
}

// ClearLoginFailures resets failure counter and releases any in-memory jail for ip.
func (g *SecurityGate) ClearLoginFailures(ip string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.jail, normalizeIP(ip))
}

// IsJailed returns (true, retryAfterSec) if ip is currently held in the in-memory IP jail.
func (g *SecurityGate) IsJailed(ip string) (bool, int64) {
	ip = normalizeIP(ip)
	if ip == "" || IsLoopbackIP(ip) {
		return false, 0
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	entry := g.jail[ip]
	if entry == nil || entry.expiresAt.IsZero() {
		return false, 0
	}
	now := time.Now().UTC()
	if !entry.expiresAt.After(now) {
		delete(g.jail, ip)
		return false, 0
	}
	return true, int64(entry.expiresAt.Sub(now).Seconds()) + 1
}

// ListJailed returns all currently active in-memory jailed IPs.
func (g *SecurityGate) ListJailed() []JailedIP {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := time.Now().UTC()
	out := make([]JailedIP, 0)
	for ip, e := range g.jail {
		if e.expiresAt.IsZero() {
			continue
		}
		if !e.expiresAt.After(now) {
			delete(g.jail, ip)
			continue
		}
		out = append(out, JailedIP{
			IP:           e.ip,
			Reason:       e.reason,
			Failures:     e.failures,
			JailedAt:     e.jailedAt.Format(time.RFC3339),
			ExpiresAt:    e.expiresAt.Format(time.RFC3339),
			RemainingSec: int64(e.expiresAt.Sub(now).Seconds()),
		})
	}
	return out
}

// Unjail removes an IP from the in-memory jail.
func (g *SecurityGate) Unjail(ip string) {
	g.ClearLoginFailures(ip)
}

// IsBlocked checks both in-memory IP jail and persistent SQLite ipBans.
func (g *SecurityGate) IsBlocked(ip string) (bool, string) {
	if jailed, _ := g.IsJailed(ip); jailed {
		return true, "IP temporarily jailed due to repeated security violations"
	}
	if g.db != nil && ip != "" {
		if banned, err := g.db.IsIPBanned(ip); err == nil && banned {
			return true, "Client IP is banned"
		}
	}
	return false, ""
}

// --- Bansos Voucher Anti-Abuse & Math PoW Engine ---

// MintChallenge creates a single-use math Proof-of-Work challenge bound to clientIP.
func (g *SecurityGate) MintChallenge(clientIP string) Challenge {
	a := randRange(7, 29)
	b := randRange(3, 14)
	c := randRange(11, 97)
	ans := a*b + c

	buf := make([]byte, 12)
	_, _ = rand.Read(buf)
	id := "chl_" + hex.EncodeToString(buf)
	exp := time.Now().UTC().Add(challengeTTL)

	g.mu.Lock()
	// Opportunistically prune expired challenges.
	now := time.Now().UTC()
	for k, v := range g.challenges {
		if !v.expiresAt.After(now) {
			delete(g.challenges, k)
		}
	}
	g.challenges[id] = storedChallenge{
		answer:    ans,
		clientIP:  normalizeIP(clientIP),
		expiresAt: exp,
	}
	g.mu.Unlock()

	return Challenge{
		ChallengeID: id,
		Question:    fmt.Sprintf("(%d * %d) + %d", a, b, c),
		Difficulty:  1,
		ExpiresAt:   exp.Format(time.RFC3339),
	}
}

// VerifyChallenge validates and consumes a single-use challenge answer.
func (g *SecurityGate) VerifyChallenge(challengeID, answer, clientIP string) error {
	g.mu.Lock()
	ch, ok := g.challenges[strings.TrimSpace(challengeID)]
	if ok {
		delete(g.challenges, strings.TrimSpace(challengeID))
	}
	g.mu.Unlock()

	if !ok {
		return errors.New("invalid or expired challenge")
	}
	if time.Now().UTC().After(ch.expiresAt) {
		return errors.New("challenge expired")
	}
	if ch.clientIP != "" && normalizeIP(clientIP) != ch.clientIP {
		return errors.New("challenge IP mismatch")
	}
	parsed, err := strconv.Atoi(strings.TrimSpace(answer))
	if err != nil || parsed != ch.answer {
		return errors.New("incorrect challenge answer")
	}
	return nil
}

// AcquireClaimLock ensures only one voucher claim executes concurrently per client IP.
func (g *SecurityGate) AcquireClaimLock(clientIP string) (func(), bool) {
	key := normalizeIP(clientIP)
	if key == "" {
		key = "anon"
	}
	g.mu.Lock()
	if g.claimLocks[key] {
		g.mu.Unlock()
		return nil, false
	}
	g.claimLocks[key] = true
	g.mu.Unlock()

	return func() {
		g.mu.Lock()
		delete(g.claimLocks, key)
		g.mu.Unlock()
	}, true
}

// CheckVoucherClaimLimits enforces duplicate-claim prevention and 24-hour global claim caps.
func (g *SecurityGate) CheckVoucherClaimLimits(voucherID, clientIP, deviceFp string) error {
	if g.db == nil {
		return nil
	}
	normIP := normalizeIP(clientIP)
	claimed, err := g.db.HasClaimedVoucher(voucherID, normIP, deviceFp)
	if err != nil {
		return err
	}
	if claimed {
		return storage.ErrAlreadyClaimed
	}
	recent, err := g.db.CountRecentVoucherClaims(normIP, deviceFp, 24*time.Hour)
	if err != nil {
		return err
	}
	if recent >= maxVoucherClaims24h {
		return errors.New("24-hour claim limit reached for this network or device")
	}
	return nil
}

func randRange(minVal, maxVal int) int {
	span := maxVal - minVal + 1
	n, err := rand.Int(rand.Reader, big.NewInt(int64(span)))
	if err != nil {
		return minVal
	}
	return minVal + int(n.Int64())
}
