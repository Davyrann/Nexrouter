package oauth

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"html"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"nexroute/internal/storage"
)

// CallbackSession stores one active OAuth loopback session awaiting completion.
type CallbackSession struct {
	State               string
	Nonce               string
	Provider            string
	CodeVerifier        string
	CodeChallenge       string
	RedirectURI         string
	AuthURL             string
	AuthorizeURL        string
	SystemID            string
	ReconnectConnID     string
	XiaomiPrivKey       []byte
	AWSClientID         string
	AWSClientSecret     string
	AWSDiscovery        awsQuickDiscovery
	AWSStage            string
	Status              string // "pending" | "authorizing" | "done" | "error"
	Error               string
	SavedConnectionID   string
	SavedConnectionEmail string
	SavedDisplayName    string
	CreatedAt           time.Time
}

// ProxyManager coordinates ephemeral localhost loopback listeners for native/fixed-port OAuth flows.
type ProxyManager struct {
	mu       sync.Mutex
	db       *storage.DB
	servers  map[string]*proxyServer
	sessions map[string]*CallbackSession
}

type proxyServer struct {
	provider string
	port     int
	listener net.Listener
	srv      *http.Server
}

func NewProxyManager(db *storage.DB) *ProxyManager {
	return &ProxyManager{
		db:       db,
		servers:  make(map[string]*proxyServer),
		sessions: make(map[string]*CallbackSession),
	}
}

func (pm *ProxyManager) StartProxy(ctx context.Context, provider string, meta map[string]string) (int, map[string]any, error) {
	provider = NormalizeProviderName(provider)
	spec, ok := GetProviderSpec(provider)
	if !ok {
		return 0, nil, fmt.Errorf("unknown OAuth provider: %s", provider)
	}

	pm.mu.Lock()
	existing := pm.servers[provider]
	if existing != nil {
		port := existing.port
		pm.mu.Unlock()
		if provider == "aws-quick" {
			return pm.prepareAWSQuickStartPayload(port, meta)
		}
		if provider == "xiaomi-mimo" {
			return pm.prepareXiaomiStartPayload(port)
		}
		return port, map[string]any{"port": port}, nil
	}
	pm.mu.Unlock()

	desiredPort := spec.FixedPort
	if provider == "zed" && desiredPort == 0 {
		desiredPort = 58443
	}
	listenAddr := fmt.Sprintf("127.0.0.1:%d", desiredPort)
	ln, err := net.Listen("tcp", listenAddr)
	if err != nil {
		// Zed / dynamic port providers fall back to an OS-assigned ephemeral port.
		if provider == "zed" || desiredPort == 0 {
			ln, err = net.Listen("tcp", "127.0.0.1:0")
		}
		if err != nil {
			return 0, nil, fmt.Errorf("failed to bind loopback port %d for %s: %w", desiredPort, provider, err)
		}
	}

	actualPort := ln.Addr().(*net.TCPAddr).Port
	mux := http.NewServeMux()
	mux.HandleFunc("/", pm.makeCallbackHandler(provider))

	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}

	pm.mu.Lock()
	pm.servers[provider] = &proxyServer{
		provider: provider,
		port:     actualPort,
		listener: ln,
		srv:      srv,
	}
	pm.mu.Unlock()

	go func() {
		_ = srv.Serve(ln)
	}()

	// Auto-expire idle listeners after 12 minutes so ports are never leaked.
	go func(p string, target *http.Server) {
		select {
		case <-time.After(12 * time.Minute):
			pm.StopProxy(p)
		case <-ctx.Done():
		}
	}(provider, srv)

	if provider == "aws-quick" {
		return pm.prepareAWSQuickStartPayload(actualPort, meta)
	}
	if provider == "xiaomi-mimo" {
		return pm.prepareXiaomiStartPayload(actualPort)
	}
	return actualPort, map[string]any{"port": actualPort}, nil
}

func (pm *ProxyManager) prepareAWSQuickStartPayload(port int, meta map[string]string) (int, map[string]any, error) {
	verifier, challenge, state, err := GeneratePKCE(32)
	if err != nil {
		return 0, nil, err
	}
	nonce := RandomHex(16)
	redirectURI := fmt.Sprintf("http://127.0.0.1:%d", port)
	surface := url.QueryEscape(fmt.Sprintf("desktop:%s:%d:1.2.4660", nonce, port))
	authURL := "https://quick.aws.com/sn?qwSurface=" + surface

	pm.mu.Lock()
	pm.pruneExpiredLocked()
	pm.sessions[state] = &CallbackSession{
		State:           state,
		Nonce:           nonce,
		Provider:        "aws-quick",
		CodeVerifier:    verifier,
		CodeChallenge:   challenge,
		RedirectURI:     redirectURI,
		AuthURL:         authURL,
		AuthorizeURL:    authURL,
		ReconnectConnID: meta["reconnectConnectionId"],
		Status:          "pending",
		CreatedAt:       time.Now(),
	}
	pm.mu.Unlock()

	return port, map[string]any{
		"port":         port,
		"state":        state,
		"nonce":        nonce,
		"redirectUri":  redirectURI,
		"authUrl":      authURL,
		"authorizeUrl": authURL,
	}, nil
}

func (pm *ProxyManager) prepareXiaomiStartPayload(port int) (int, map[string]any, error) {
	kp, err := GenerateXiaomiMimoKeyPair()
	if err != nil {
		return 0, nil, err
	}
	redirectURI := fmt.Sprintf("http://localhost:%d/", port)
	authURL := BuildXiaomiMimoAuthURL(kp.PublicKeySPKIB64, redirectURI)
	state := RandomHex(16)

	pm.mu.Lock()
	pm.pruneExpiredLocked()
	pm.sessions[state] = &CallbackSession{
		State:         state,
		Provider:      "xiaomi-mimo",
		RedirectURI:   redirectURI,
		AuthURL:       authURL,
		AuthorizeURL:  authURL,
		XiaomiPrivKey: kp.PrivateKeyBytes,
		Status:        "pending",
		CreatedAt:     time.Now(),
	}
	pm.mu.Unlock()

	return port, map[string]any{
		"port":         port,
		"state":        state,
		"redirectUri":  redirectURI,
		"authUrl":      authURL,
		"authorizeUrl": authURL,
	}, nil
}

func (pm *ProxyManager) RegisterSession(provider, state, codeVerifier, redirectURI, systemID, reconnectConnID string) {
	pm.mu.Lock()
	defer pm.mu.Unlock()
	pm.pruneExpiredLocked()
	if existing, ok := pm.sessions[state]; ok {
		existing.CodeVerifier = codeVerifier
		existing.RedirectURI = redirectURI
		if systemID != "" {
			existing.SystemID = systemID
		}
		if reconnectConnID != "" {
			existing.ReconnectConnID = reconnectConnID
		}
		return
	}
	pm.sessions[state] = &CallbackSession{
		State:           state,
		Provider:        NormalizeProviderName(provider),
		CodeVerifier:    codeVerifier,
		RedirectURI:     redirectURI,
		SystemID:        systemID,
		ReconnectConnID: reconnectConnID,
		Status:          "pending",
		CreatedAt:       time.Now(),
	}
}

func (pm *ProxyManager) PollStatus(state string) map[string]any {
	pm.mu.Lock()
	sess, ok := pm.sessions[state]
	pm.mu.Unlock()
	if !ok {
		return map[string]any{"status": "not_found", "completed": false}
	}
	out := map[string]any{
		"status":    sess.Status,
		"completed": sess.Status == "done" || sess.Status == "error",
	}
	if sess.Status == "done" {
		out["success"] = true
		out["connection"] = map[string]any{
			"id":          sess.SavedConnectionID,
			"provider":    sess.Provider,
			"email":       sess.SavedConnectionEmail,
			"displayName": sess.SavedDisplayName,
		}
	}
	if sess.Status == "error" {
		out["success"] = false
		out["error"] = sess.Error
	}
	return out
}

func (pm *ProxyManager) StopProxy(provider string) {
	provider = NormalizeProviderName(provider)
	pm.mu.Lock()
	ps := pm.servers[provider]
	delete(pm.servers, provider)
	pm.mu.Unlock()
	if ps != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = ps.srv.Shutdown(ctx)
	}
}

func (pm *ProxyManager) PasteCallback(ctx context.Context, provider, state, pastedText string) (*CallbackSession, error) {
	provider = NormalizeProviderName(provider)
	vals, ok := ParseQueryFromPastedURL(pastedText)
	if !ok {
		return nil, fmt.Errorf("could not parse query parameters from pasted text")
	}
	pm.mu.Lock()
	sess := pm.sessions[state]
	pm.mu.Unlock()
	if sess == nil {
		return nil, fmt.Errorf("OAuth session expired or not found")
	}

	if provider == "aws-quick" {
		if nonce := vals.Get("nonce"); nonce != "" && (vals.Get("issuerUrl") != "" || vals.Get("issuer_url") != "") {
			if sess.Nonce != nonce {
				return nil, fmt.Errorf("Amazon Quick nonce mismatch")
			}
			disc := parseAWSQuickDiscovery(vals)
			cid, sec, reg, authURL, err := registerAndAuthorizeAWSQuick(ctx, disc, sess.RedirectURI, sess.State, sess.CodeChallenge)
			if err != nil {
				return nil, err
			}
			pm.mu.Lock()
			sess.AWSDiscovery = disc
			sess.AWSDiscovery.IDCRegion = reg
			sess.AWSClientID = cid
			sess.AWSClientSecret = sec
			sess.Status = "authorizing"
			sess.AuthorizeURL = authURL
			pm.mu.Unlock()
			return sess, nil
		}
		if code := vals.Get("code"); code != "" {
			st := vals.Get("state")
			if st != "" && st != sess.State {
				return nil, fmt.Errorf("OAuth state mismatch")
			}
			res, err := exchangeAWSQuickCode(ctx, code, sess.AWSClientID, sess.AWSClientSecret, sess.CodeVerifier, sess.RedirectURI, sess.AWSDiscovery)
			if err != nil {
				return nil, err
			}
			if err := pm.persistSessionResult(ctx, sess, res); err != nil {
				return nil, err
			}
			return sess, nil
		}
		return nil, fmt.Errorf("pasted URL does not contain nonce+issuerUrl or code")
	}

	code := vals.Get("code")
	if provider == "trae" {
		code = vals.Get("refreshToken")
	} else if provider == "windsurf" {
		code = vals.Get("access_token")
	} else if provider == "zed" {
		code = pastedText
	} else if provider == "xiaomi-mimo" {
		uEnc := vals.Get("u")
		if uEnc == "" {
			return nil, fmt.Errorf("pasted Xiaomi MiMo URL is missing u parameter")
		}
		uid, sk, baseURL, err := DecryptXiaomiMimoCallback(sess.XiaomiPrivKey, uEnc)
		if err != nil {
			return nil, err
		}
		name := "MiMo " + uid
		if uid == "" {
			name = "MiMo OAuth"
		}
		res := &TokenResult{
			APIKey:      sk,
			AuthType:    "apikey",
			Name:        name,
			DisplayName: name,
			ProviderSpecificData: map[string]any{
				"baseUrl":    baseURL,
				"uid":        uid,
				"authMethod": "oauth",
			},
		}
		if err := pm.persistSessionResult(ctx, sess, res); err != nil {
			return nil, err
		}
		return sess, nil
	}
	if code == "" {
		return nil, fmt.Errorf("missing authorization code/token in pasted callback")
	}
	res, err := ExchangeTokens(ctx, provider, code, sess.RedirectURI, sess.CodeVerifier, sess.State, map[string]string{
		"systemId": sess.SystemID,
	})
	if err != nil {
		return nil, err
	}
	if err := pm.persistSessionResult(ctx, sess, res); err != nil {
		return nil, err
	}
	return sess, nil
}

func (pm *ProxyManager) makeCallbackHandler(provider string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()

		// Hop 1 or Hop 2 of AWS Quick
		if provider == "aws-quick" {
			if nonce := q.Get("nonce"); nonce != "" && (q.Get("issuerUrl") != "" || q.Get("issuer_url") != "") {
				sess := pm.findSessionByNonce(nonce)
				if sess == nil {
					writeCallbackHTML(w, false, "Amazon Quick sign-in session expired or did not match.")
					return
				}
				disc := parseAWSQuickDiscovery(q)
				cid, sec, reg, authURL, err := registerAndAuthorizeAWSQuick(ctx, disc, sess.RedirectURI, sess.State, sess.CodeChallenge)
				if err != nil {
					writeCallbackHTML(w, false, "Client registration failed: "+err.Error())
					return
				}
				pm.mu.Lock()
				sess.AWSDiscovery = disc
				sess.AWSDiscovery.IDCRegion = reg
				sess.AWSClientID = cid
				sess.AWSClientSecret = sec
				sess.Status = "authorizing"
				sess.AuthorizeURL = authURL
				pm.mu.Unlock()
				http.Redirect(w, r, authURL, http.StatusFound)
				return
			}
			state := q.Get("state")
			sess := pm.findSession("aws-quick", state)
			if sess == nil {
				writeCallbackHTML(w, false, "Missing or expired OAuth state.")
				return
			}
			if q.Get("error") != "" {
				pm.markSessionError(sess, q.Get("error")+" "+q.Get("error_description"))
				writeCallbackHTML(w, false, sess.Error)
				return
			}
			if sess.Status == "done" {
				writeCallbackHTML(w, true, "Connected to Amazon Quick! You may close this tab.")
				return
			}
			code := q.Get("code")
			if code == "" {
				writeCallbackHTML(w, false, "Missing authorization code.")
				return
			}
			res, err := exchangeAWSQuickCode(ctx, code, sess.AWSClientID, sess.AWSClientSecret, sess.CodeVerifier, sess.RedirectURI, sess.AWSDiscovery)
			if err != nil {
				pm.markSessionError(sess, err.Error())
				writeCallbackHTML(w, false, err.Error())
				return
			}
			if err := pm.persistSessionResult(ctx, sess, res); err != nil {
				pm.markSessionError(sess, err.Error())
				writeCallbackHTML(w, false, err.Error())
				return
			}
			writeCallbackHTML(w, true, "Connected to Amazon Quick! You can return to Nexroute.")
			return
		}

		// Xiaomi MiMo ECDH encrypted callback
		if provider == "xiaomi-mimo" {
			uEnc := q.Get("u")
			if uEnc == "" {
				writeCallbackHTML(w, false, "Missing Xiaomi MiMo encrypted callback parameter.")
				return
			}
			sess := pm.findLatestPendingSession("xiaomi-mimo")
			if sess == nil {
				writeCallbackHTML(w, false, "No active Xiaomi MiMo session found.")
				return
			}
			uid, sk, baseURL, err := DecryptXiaomiMimoCallback(sess.XiaomiPrivKey, uEnc)
			if err != nil {
				pm.markSessionError(sess, err.Error())
				writeCallbackHTML(w, false, err.Error())
				return
			}
			name := "MiMo OAuth"
			if uid != "" {
				name = "MiMo " + uid
			}
			res := &TokenResult{
				APIKey:      sk,
				AuthType:    "apikey",
				Name:        name,
				DisplayName: name,
				ProviderSpecificData: map[string]any{
					"baseUrl":    baseURL,
					"uid":        uid,
					"authMethod": "oauth",
				},
			}
			if err := pm.persistSessionResult(ctx, sess, res); err != nil {
				pm.markSessionError(sess, err.Error())
				writeCallbackHTML(w, false, err.Error())
				return
			}
			writeCallbackHTML(w, true, "Connected Xiaomi MiMo! You can close this window.")
			return
		}

		// Zed native RSA callback
		if provider == "zed" {
			userID := q.Get("user_id")
			encTok := q.Get("access_token")
			if userID == "" || encTok == "" {
				writeCallbackHTML(w, false, "Missing user_id or access_token in Zed callback.")
				return
			}
			sess := pm.findLatestPendingSession("zed")
			if sess == nil {
				writeCallbackHTML(w, false, "No active Zed login session found.")
				return
			}
			res, err := exchangeZed(ctx, r.URL.String(), sess.CodeVerifier, sess.SystemID)
			if err != nil {
				pm.markSessionError(sess, err.Error())
				writeCallbackHTML(w, false, err.Error())
				return
			}
			if err := pm.persistSessionResult(ctx, sess, res); err != nil {
				pm.markSessionError(sess, err.Error())
				writeCallbackHTML(w, false, err.Error())
				return
			}
			writeCallbackHTML(w, true, "Connected to Zed! You can return to Nexroute.")
			return
		}

		// Standard OAuth loopback (codex, xai, jetbrains, trae, windsurf)
		state := q.Get("state")
		if provider == "trae" && state == "" {
			state = ""
		}
		sess := pm.findSession(provider, state)
		if sess == nil && (provider == "trae" || provider == "windsurf") {
			sess = pm.findLatestPendingSession(provider)
		}
		if sess == nil {
			writeCallbackHTML(w, false, "OAuth session not found or expired.")
			return
		}
		if q.Get("error") != "" {
			pm.markSessionError(sess, firstNonEmpty(q.Get("error_description"), q.Get("error")))
			writeCallbackHTML(w, false, sess.Error)
			return
		}

		var code string
		switch provider {
		case "trae":
			code = q.Get("refreshToken")
		case "windsurf":
			code = q.Get("access_token")
		default:
			code = q.Get("code")
		}
		if code == "" {
			writeCallbackHTML(w, false, "Authorization code was missing in callback.")
			return
		}
		res, err := ExchangeTokens(ctx, provider, code, sess.RedirectURI, sess.CodeVerifier, sess.State, map[string]string{
			"systemId": sess.SystemID,
		})
		if err != nil {
			pm.markSessionError(sess, err.Error())
			writeCallbackHTML(w, false, err.Error())
			return
		}
		if err := pm.persistSessionResult(ctx, sess, res); err != nil {
			pm.markSessionError(sess, err.Error())
			writeCallbackHTML(w, false, err.Error())
			return
		}
		writeCallbackHTML(w, true, "Authorization succeeded! You can return to Nexroute.")
	}
}

func (pm *ProxyManager) persistSessionResult(ctx context.Context, sess *CallbackSession, res *TokenResult) error {
	if pm.db == nil {
		return fmt.Errorf("storage not initialized")
	}
	conn, err := SaveOAuthConnection(pm.db, sess.Provider, res, sess.ReconnectConnID)
	if err != nil {
		return err
	}
	pm.mu.Lock()
	sess.Status = "done"
	sess.SavedConnectionID = conn.ID
	sess.SavedConnectionEmail = conn.Email
	sess.SavedDisplayName = conn.Name
	pm.mu.Unlock()
	return nil
}

// SaveOAuthConnection creates or reconnects a storage.ProviderConnection from TokenResult.
func SaveOAuthConnection(db *storage.DB, provider string, res *TokenResult, reconnectConnID string) (storage.ProviderConnection, error) {
	canonical := NormalizeProviderName(provider)
	authType := firstNonEmpty(res.AuthType, "oauth")
	expiresAt := res.ExpiresAt
	if expiresAt == "" && res.ExpiresIn > 0 {
		expiresAt = time.Now().UTC().Add(time.Duration(res.ExpiresIn) * time.Second).Format(time.RFC3339)
	}
	name := firstNonEmpty(res.Name, res.DisplayName, res.Email, canonical+"-oauth")

	if strings.TrimSpace(reconnectConnID) != "" {
		existing, err := db.GetProviderConnection(reconnectConnID)
		if err != nil {
			return storage.ProviderConnection{}, fmt.Errorf("reconnect target connection %q not found", reconnectConnID)
		}
		existing.AuthType = authType
		if res.AccessToken != "" {
			existing.AccessToken = res.AccessToken
		}
		if res.RefreshToken != "" {
			existing.RefreshToken = res.RefreshToken
		}
		if res.IDToken != "" {
			existing.IDToken = res.IDToken
		}
		if res.APIKey != "" {
			existing.APIKey = res.APIKey
		}
		if expiresAt != "" {
			existing.ExpiresAt = expiresAt
		}
		if res.Email != "" {
			existing.Email = res.Email
		}
		if res.DisplayName != "" {
			existing.Name = res.DisplayName
		} else if res.Name != "" {
			existing.Name = res.Name
		}
		if len(res.ProviderSpecificData) > 0 {
			if existing.ProviderSpecificData == nil {
				existing.ProviderSpecificData = map[string]any{}
			}
			for k, v := range res.ProviderSpecificData {
				existing.ProviderSpecificData[k] = v
			}
		}
		existing.IsActive = true
		existing.TestStatus = "active"
		existing.LastError = ""
		updated, err := db.UpdateProviderConnection(*existing)
		if err != nil {
			return storage.ProviderConnection{}, err
		}
		return updated, nil
	}

	conn := storage.ProviderConnection{
		ID:                   uuid.NewString(),
		Provider:             canonical,
		AuthType:             authType,
		Name:                 name,
		Email:                res.Email,
		APIKey:               res.APIKey,
		AccessToken:          res.AccessToken,
		RefreshToken:         res.RefreshToken,
		IDToken:              res.IDToken,
		ExpiresAt:            expiresAt,
		Priority:             1,
		IsActive:             true,
		TestStatus:           "active",
		ProviderSpecificData: res.ProviderSpecificData,
	}
	created, err := db.CreateProviderConnection(conn)
	if err != nil {
		return storage.ProviderConnection{}, err
	}
	return created, nil
}

func (pm *ProxyManager) findSession(provider, state string) *CallbackSession {
	pm.mu.Lock()
	defer pm.mu.Unlock()
	if state != "" {
		if s, ok := pm.sessions[state]; ok && (s.Provider == provider || provider == "") {
			return s
		}
	}
	return nil
}

func (pm *ProxyManager) findSessionByNonce(nonce string) *CallbackSession {
	pm.mu.Lock()
	defer pm.mu.Unlock()
	for _, s := range pm.sessions {
		if s.Nonce != "" && s.Nonce == nonce {
			return s
		}
	}
	return nil
}

func (pm *ProxyManager) findLatestPendingSession(provider string) *CallbackSession {
	pm.mu.Lock()
	defer pm.mu.Unlock()
	var latest *CallbackSession
	for _, s := range pm.sessions {
		if s.Provider == provider && s.Status == "pending" {
			if latest == nil || s.CreatedAt.After(latest.CreatedAt) {
				latest = s
			}
		}
	}
	return latest
}

func (pm *ProxyManager) markSessionError(sess *CallbackSession, errMsg string) {
	pm.mu.Lock()
	sess.Status = "error"
	sess.Error = strings.TrimSpace(errMsg)
	pm.mu.Unlock()
}

func (pm *ProxyManager) pruneExpiredLocked() {
	cutoff := time.Now().Add(-15 * time.Minute)
	for k, v := range pm.sessions {
		if v.CreatedAt.Before(cutoff) {
			delete(pm.sessions, k)
		}
	}
}

func writeCallbackHTML(w http.ResponseWriter, ok bool, message string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if !ok {
		w.WriteHeader(http.StatusBadRequest)
	}
	title := "Authorization Successful"
	accent := "#10B981"
	if !ok {
		title = "Authorization Failed"
		accent = "#EF4444"
	}
	_, _ = fmt.Fprintf(w, `<!DOCTYPE html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>%s</title><style>body{margin:0;background:#0B0E14;color:#F1F5F9;font-family:system-ui,-apple-system,sans-serif;display:flex;align-items:center;justify-content:center;min-height:100vh}main{max-width:440px;padding:32px;border-radius:14px;background:#141822;border:1px solid #1E293B;text-align:center}h1{margin:0 0 10px;font-size:20px;color:%s}p{margin:0;color:#CBD5E1;font-size:14px;line-height:1.5}</style></head><body><main><h1>%s</h1><p>%s</p></main></body></html>`,
		title, accent, title, html.EscapeString(message))
}

func randBytesB64(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

var _ = randBytesB64
