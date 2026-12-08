package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"

	"nexroute/internal/config"
	"nexroute/internal/storage"
)

const (
	AuthCookieName = "auth_token"
	SessionMaxAge  = 24 * time.Hour
)

var (
	ErrInvalidToken = errors.New("invalid token")
	ErrTokenExpired = errors.New("token expired")
	ErrTokenRevoked = errors.New("token revoked")
)

// SessionClaims represents the signed JWT payload for dashboard sessions.
type SessionClaims struct {
	Authenticated bool                `json:"authenticated"`
	Role          string              `json:"role"` // "admin" | "apikey"
	KeyID         string              `json:"keyId,omitempty"`
	KeyName       string              `json:"keyName,omitempty"`
	APIKey        string              `json:"apiKey,omitempty"`
	Permissions   storage.Permissions `json:"permissions"`
	AllowedModels string              `json:"allowedModels,omitempty"`
	TokenLimit    int64               `json:"tokenLimit,omitempty"`
	JTI           string              `json:"jti"`
	SV            int                 `json:"sv"`
	IAT           int64               `json:"iat"`
	EXP           int64               `json:"exp"`
}

func (c SessionClaims) subject() string {
	if c.Role == "apikey" && c.KeyID != "" {
		return "key:" + c.KeyID
	}
	return "admin"
}

// SessionManager handles HS256 JWT minting/verification, revocation, session versions,
// and admin password hashing/checking.
type SessionManager struct {
	cfg         *config.Config
	db          *storage.DB
	secret      []byte
	revokedPath string

	mu       sync.RWMutex
	revoked  map[string]int64
	versions map[string]int
}

func NewSessionManager(cfg *config.Config, db *storage.DB) *SessionManager {
	sm := &SessionManager{
		cfg:         cfg,
		db:          db,
		secret:      []byte(cfg.JWTSecret),
		revokedPath: cfg.RevokedSessionsPath,
		revoked:     map[string]int64{},
		versions:    map[string]int{},
	}
	sm.loadRevoked()
	return sm
}

func (s *SessionManager) loadRevoked() {
	if s.revokedPath == "" {
		return
	}
	raw, err := os.ReadFile(s.revokedPath)
	if err != nil {
		return
	}
	var m map[string]int64
	if err := json.Unmarshal(raw, &m); err == nil && m != nil {
		s.revoked = m
	}
}

func (s *SessionManager) persistRevokedLocked() error {
	if s.revokedPath == "" {
		return nil
	}
	now := time.Now().Unix()
	for k, exp := range s.revoked {
		if exp <= now {
			delete(s.revoked, k)
		}
	}
	if err := os.MkdirAll(filepath.Dir(s.revokedPath), 0o700); err != nil {
		return err
	}
	b, err := json.Marshal(s.revoked)
	if err != nil {
		return err
	}
	return os.WriteFile(s.revokedPath, b, 0o600)
}

// MintToken signs an HS256 JWT with a unique jti, current session version sv, and 24h expiry.
func (s *SessionManager) MintToken(claims SessionClaims) (string, error) {
	now := time.Now().UTC()
	claims.Authenticated = true
	if claims.Role == "" {
		claims.Role = "admin"
	}
	if claims.Role == "admin" {
		claims.Permissions = storage.FullPermissions()
	}
	if claims.JTI == "" {
		claims.JTI = uuid.NewString()
	}
	claims.IAT = now.Unix()
	claims.EXP = now.Add(SessionMaxAge).Unix()

	s.mu.RLock()
	claims.SV = s.versions[claims.subject()]
	s.mu.RUnlock()

	headerJSON := `{"alg":"HS256","typ":"JWT"}`
	payloadBytes, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}

	h64 := base64.RawURLEncoding.EncodeToString([]byte(headerJSON))
	p64 := base64.RawURLEncoding.EncodeToString(payloadBytes)
	signingInput := h64 + "." + p64
	sig := s.signHS256(signingInput)
	return signingInput + "." + base64.RawURLEncoding.EncodeToString(sig), nil
}

// VerifyToken verifies signature, expiry, revocation status, and session version.
func (s *SessionManager) VerifyToken(token string) (*SessionClaims, error) {
	parts := strings.Split(strings.TrimSpace(token), ".")
	if len(parts) != 3 {
		return nil, ErrInvalidToken
	}

	var hdr struct {
		Alg string `json:"alg"`
	}
	hdrBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil || json.Unmarshal(hdrBytes, &hdr) != nil || hdr.Alg != "HS256" {
		return nil, ErrInvalidToken
	}

	gotSig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return nil, ErrInvalidToken
	}
	expectedSig := s.signHS256(parts[0] + "." + parts[1])
	if !hmac.Equal(gotSig, expectedSig) {
		return nil, ErrInvalidToken
	}

	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, ErrInvalidToken
	}
	var claims SessionClaims
	if err := json.Unmarshal(payloadBytes, &claims); err != nil {
		return nil, ErrInvalidToken
	}
	if !claims.Authenticated || claims.EXP <= 0 {
		return nil, ErrInvalidToken
	}
	if time.Now().Unix() >= claims.EXP {
		return nil, ErrTokenExpired
	}

	s.mu.RLock()
	if exp, found := s.revoked[claims.JTI]; found && exp > time.Now().Unix() {
		s.mu.RUnlock()
		return nil, ErrTokenRevoked
	}
	curSV := s.versions[claims.subject()]
	s.mu.RUnlock()

	if claims.SV != curSV {
		return nil, ErrTokenRevoked
	}

	return &claims, nil
}

// RevokeToken records claims.JTI in the persistent revocation list.
func (s *SessionManager) RevokeToken(claims *SessionClaims) error {
	if claims == nil || claims.JTI == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	exp := claims.EXP
	if exp <= 0 {
		exp = time.Now().Add(SessionMaxAge).Unix()
	}
	s.revoked[claims.JTI] = exp
	return s.persistRevokedLocked()
}

// BumpSessionVersion increments the session version for a subject ("admin" or "key:<id>"),
// immediately invalidating all previously minted tokens for that subject.
func (s *SessionManager) BumpSessionVersion(subject string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.versions[subject]++
	return s.versions[subject]
}

// SessionFromRequest reads and validates the auth_token cookie from an HTTP request.
func (s *SessionManager) SessionFromRequest(r *http.Request) *SessionClaims {
	c, err := r.Cookie(AuthCookieName)
	if err != nil || strings.TrimSpace(c.Value) == "" {
		return nil
	}
	claims, err := s.VerifyToken(c.Value)
	if err != nil {
		return nil
	}
	return claims
}

// SetAuthCookie writes the HttpOnly SameSite=Lax session cookie.
func (s *SessionManager) SetAuthCookie(w http.ResponseWriter, r *http.Request, token string) {
	secure := s.cfg.AuthCookieSecure || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") || r.TLS != nil
	http.SetCookie(w, &http.Cookie{
		Name:     AuthCookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(SessionMaxAge.Seconds()),
	})
}

// ClearAuthCookie expires the auth_token cookie on the client.
func (s *SessionManager) ClearAuthCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     AuthCookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
}

// DefaultPasswordInUse reports whether the instance has not yet set a custom bcrypt password
// and is still relying on the compiled default password.
func (s *SessionManager) DefaultPasswordInUse() bool {
	if s.db != nil {
		if st, err := s.db.GetSettings(); err == nil && strings.TrimSpace(st.PasswordHash) != "" {
			return false
		}
	}
	return !s.cfg.InitialPasswordFromEnv && s.cfg.InitialPassword == config.DefaultInitialPassword
}

// VerifyAdminPassword checks password against the stored bcrypt hash or constant-time INITIAL_PASSWORD.
// Returns (valid, usingCompiledDefault, err).
func (s *SessionManager) VerifyAdminPassword(password string) (bool, bool, error) {
	if s.db != nil {
		st, err := s.db.GetSettings()
		if err != nil {
			return false, false, err
		}
		if strings.TrimSpace(st.PasswordHash) != "" {
			err := bcrypt.CompareHashAndPassword([]byte(st.PasswordHash), []byte(password))
			return err == nil, false, nil
		}
	}
	expected := s.cfg.InitialPassword
	ok := subtle.ConstantTimeCompare([]byte(password), []byte(expected)) == 1
	usingDefault := !s.cfg.InitialPasswordFromEnv && expected == config.DefaultInitialPassword
	return ok, usingDefault, nil
}

// IsRemoteDefaultPasswordBlocked enforces xrouter's security invariant: a fresh install
// still using the published default password cannot authenticate from public remote IPs
// unless ALLOW_REMOTE_DEFAULT_LOGIN=true.
func (s *SessionManager) IsRemoteDefaultPasswordBlocked(clientIP string, usingCompiledDefault bool) bool {
	if !usingCompiledDefault || s.cfg.AllowRemoteDefaultLogin {
		return false
	}
	return !IsPrivateOrLoopbackIP(clientIP)
}

// HashPassword hashes a plaintext password with bcrypt.
func HashPassword(password string) (string, error) {
	b, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func (s *SessionManager) signHS256(input string) []byte {
	mac := hmac.New(sha256.New, s.secret)
	mac.Write([]byte(input))
	return mac.Sum(nil)
}
