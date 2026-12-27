package oauth

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
)

const (
	ChatGPTIssuer       = "https://auth.openai.com"
	ChatGPTTokenURL     = ChatGPTIssuer + "/api/accounts/oauth/token"
	ChatGPTAuthorizeURL = ChatGPTIssuer + "/api/accounts/authorize"
	ChatGPTJWKSURL      = ChatGPTIssuer + "/.well-known/jwks.json"
	ChatGPTResource     = "https://api.openai.com/v1"
	ChatGPTPlanScope    = "chatgpt.tokens.use.direct"
	ChatGPTScopes       = "openid profile email offline_access resource.invoke " + ChatGPTPlanScope
	ChatGPTClientID     = "dynamic_agent_client"
	ChatGPTAgentName    = "ChatGPT"
	ChatGPTFixedPort    = 1456
)

var (
	chatgptIssuedClientRe = regexp.MustCompile(`^oaiapp_[A-Za-z0-9_-]+$`)

	chatgptNonceMu    sync.Mutex
	chatgptNonceStore = map[string]struct {
		Nonce     string
		CreatedAt time.Time
	}{}

	chatgptJWKSMu    sync.Mutex
	chatgptJWKSKeys  = map[string]*rsa.PublicKey{}
	chatgptJWKSCache time.Time
)

func rememberChatGPTNonce(state, nonce string) {
	if state == "" || nonce == "" {
		return
	}
	now := time.Now()
	chatgptNonceMu.Lock()
	defer chatgptNonceMu.Unlock()
	for k, ent := range chatgptNonceStore {
		if now.Sub(ent.CreatedAt) > 10*time.Minute {
			delete(chatgptNonceStore, k)
		}
	}
	if len(chatgptNonceStore) >= 256 {
		for k := range chatgptNonceStore {
			delete(chatgptNonceStore, k)
			if len(chatgptNonceStore) < 256 {
				break
			}
		}
	}
	chatgptNonceStore[state] = struct {
		Nonce     string
		CreatedAt time.Time
	}{Nonce: nonce, CreatedAt: now}
}

func takeChatGPTNonce(state string) string {
	if state == "" {
		return ""
	}
	chatgptNonceMu.Lock()
	defer chatgptNonceMu.Unlock()
	ent, ok := chatgptNonceStore[state]
	if ok {
		delete(chatgptNonceStore, state)
		return ent.Nonce
	}
	return ""
}

func buildChatGPTAuthURL(spec ProviderSpec, redirectURI, state, codeChallenge string, meta map[string]string) string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	nonce := base64.RawURLEncoding.EncodeToString(b)
	rememberChatGPTNonce(state, nonce)

	issued := strings.TrimSpace(meta["clientId"])
	if !chatgptIssuedClientRe.MatchString(issued) {
		issued = ""
	}
	clientID := spec.ClientID
	if issued != "" {
		clientID = issued
	}

	q := url.Values{}
	q.Set("client_id", clientID)
	if issued == "" {
		q.Set("agent_name_hint", ChatGPTAgentName)
	}
	q.Set("response_type", "code")
	q.Set("redirect_uri", redirectURI)
	q.Set("scope", spec.Scope)
	q.Set("resource", ChatGPTResource)
	q.Set("state", state)
	q.Set("nonce", nonce)
	q.Set("code_challenge_method", "S256")
	q.Set("code_challenge", codeChallenge)
	return spec.AuthorizeURL + "?" + q.Encode()
}

func fetchChatGPTJWKS(ctx context.Context) (map[string]*rsa.PublicKey, error) {
	chatgptJWKSMu.Lock()
	if len(chatgptJWKSKeys) > 0 && time.Since(chatgptJWKSCache) < 15*time.Minute {
		out := make(map[string]*rsa.PublicKey, len(chatgptJWKSKeys))
		for k, v := range chatgptJWKSKeys {
			out[k] = v
		}
		chatgptJWKSMu.Unlock()
		return out, nil
	}
	chatgptJWKSMu.Unlock()

	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, ChatGPTJWKSURL, nil)
	resp, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("chatgpt jwks fetch failed (%d)", resp.StatusCode)
	}
	var payload struct {
		Keys []struct {
			Kty string `json:"kty"`
			Kid string `json:"kid"`
			N   string `json:"n"`
			E   string `json:"e"`
		} `json:"keys"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, err
	}
	keys := map[string]*rsa.PublicKey{}
	for _, k := range payload.Keys {
		if k.Kty != "RSA" || k.N == "" || k.E == "" {
			continue
		}
		nb, err := base64.RawURLEncoding.DecodeString(k.N)
		if err != nil {
			continue
		}
		eb, err := base64.RawURLEncoding.DecodeString(k.E)
		if err != nil {
			continue
		}
		var eInt int
		for _, b := range eb {
			eInt = eInt<<8 + int(b)
		}
		if eInt <= 0 {
			continue
		}
		pub := &rsa.PublicKey{
			N: new(big.Int).SetBytes(nb),
			E: eInt,
		}
		keys[k.Kid] = pub
	}
	if len(keys) == 0 {
		return nil, errors.New("chatgpt jwks contained no RSA keys")
	}
	chatgptJWKSMu.Lock()
	chatgptJWKSKeys = keys
	chatgptJWKSCache = time.Now()
	chatgptJWKSMu.Unlock()
	return keys, nil
}

func verifyChatGPTIDToken(ctx context.Context, idToken, clientID, expectedNonce string) (sub, email string, err error) {
	if strings.TrimSpace(idToken) == "" {
		return "", "", errors.New("ChatGPT sign-in returned no identity token")
	}
	parts := strings.Split(idToken, ".")
	if len(parts) != 3 {
		return "", "", errors.New("ChatGPT identity token is malformed")
	}
	hdrBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return "", "", errors.New("ChatGPT identity token header invalid")
	}
	var hdr struct {
		Alg string `json:"alg"`
		Kid string `json:"kid"`
	}
	if err := json.Unmarshal(hdrBytes, &hdr); err != nil || hdr.Alg != "RS256" {
		return "", "", errors.New("ChatGPT identity token algorithm unsupported")
	}
	keys, err := fetchChatGPTJWKS(ctx)
	if err != nil {
		return "", "", err
	}
	pub := keys[hdr.Kid]
	if pub == nil && len(keys) == 1 {
		for _, k := range keys {
			pub = k
			break
		}
	}
	if pub == nil {
		return "", "", errors.New("ChatGPT identity token signing key not found")
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return "", "", errors.New("ChatGPT identity token signature invalid")
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(pub, crypto.SHA256, digest[:], sig); err != nil {
		return "", "", errors.New("ChatGPT identity token signature verification failed")
	}
	claimBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return "", "", errors.New("ChatGPT identity token claims invalid")
	}
	var claims map[string]any
	if err := json.Unmarshal(claimBytes, &claims); err != nil {
		return "", "", err
	}
	if strVal(claims["iss"]) != ChatGPTIssuer {
		return "", "", errors.New("ChatGPT identity token issuer mismatch")
	}
	audMatched := false
	switch aud := claims["aud"].(type) {
	case string:
		audMatched = aud == clientID
	case []any:
		for _, a := range aud {
			if s, ok := a.(string); ok && s == clientID {
				audMatched = true
				break
			}
		}
	}
	if !audMatched {
		return "", "", errors.New("ChatGPT identity token audience mismatch")
	}
	now := time.Now().Unix()
	exp := int64(intVal(claims["exp"]))
	if exp <= 0 || now >= exp+60 {
		return "", "", errors.New("ChatGPT identity token expired")
	}
	if expectedNonce != "" && strVal(claims["nonce"]) != expectedNonce {
		return "", "", errors.New("ChatGPT identity validation failed; start sign-in again")
	}
	sub = strVal(claims["sub"])
	if sub == "" {
		return "", "", errors.New("ChatGPT identity token missing subject")
	}
	email = strVal(claims["email"])
	return sub, email, nil
}

func exchangeChatGPT(ctx context.Context, spec ProviderSpec, code, redirectURI, codeVerifier, state string, meta map[string]string) (*TokenResult, error) {
	clientID := strings.TrimSpace(meta["clientId"])
	if !chatgptIssuedClientRe.MatchString(clientID) {
		return nil, errors.New("ChatGPT did not return an issued client id; start sign-in again")
	}

	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("client_id", clientID)
	form.Set("code", code)
	form.Set("code_verifier", codeVerifier)
	form.Set("redirect_uri", redirectURI)
	form.Set("resource", ChatGPTResource)

	status, data, raw, err := doFormPost(ctx, spec.TokenURL, nil, form, 30*time.Second)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		errCode := strVal(data["error"])
		hint := " Start sign-in again."
		if errCode == "invalid_grant" {
			hint = " The code was already used or came from an older sign-in. Start again in a new tab."
		}
		return nil, fmt.Errorf("ChatGPT token exchange failed (HTTP %d): %s.%s", status, raw, hint)
	}
	accessTok := strVal(data["access_token"])
	if accessTok == "" {
		return nil, errors.New("ChatGPT sign-in returned no access token")
	}
	nonce := firstNonEmpty(takeChatGPTNonce(state), strings.TrimSpace(meta["nonce"]))
	sub, email, err := verifyChatGPTIDToken(ctx, strVal(data["id_token"]), clientID, nonce)
	if err != nil {
		return nil, err
	}

	scopes := strings.Fields(strVal(data["scope"]))
	permitted := false
	for _, s := range scopes {
		if s == ChatGPTPlanScope {
			permitted = true
			break
		}
	}
	psd := map[string]any{
		"issuer":            ChatGPTIssuer,
		"subject":           sub,
		"clientId":          clientID,
		"scopes":            scopes,
		"earliestRefreshAt": data["earliest_refresh_at"],
	}
	res := &TokenResult{
		AccessToken:          accessTok,
		RefreshToken:         strVal(data["refresh_token"]),
		IDToken:              strVal(data["id_token"]),
		ExpiresIn:            intVal(data["expires_in"]),
		Email:                email,
		ProviderSpecificData: psd,
	}
	if !permitted {
		return nil, errors.New("ChatGPT plan usage was not authorized. Sign in again to enable it")
	}
	return res, nil
}

func refreshChatGPTToken(ctx context.Context, accessToken, refreshToken, expiresAt string, psd map[string]any) (*TokenResult, error) {
	clientID := strVal(psd["clientId"])
	if !chatgptIssuedClientRe.MatchString(clientID) || strings.TrimSpace(refreshToken) == "" {
		return nil, errors.New("invalid_client: ChatGPT refresh needs the issued client id; re-login required")
	}

	// Respect earliest_refresh_at if present.
	if earliestRaw, ok := psd["earliestRefreshAt"]; ok && earliestRaw != nil {
		var earliest time.Time
		switch v := earliestRaw.(type) {
		case float64:
			if v > 0 {
				earliest = time.Unix(int64(v), 0)
			}
		case int64:
			if v > 0 {
				earliest = time.Unix(v, 0)
			}
		case string:
			if ts, err := time.Parse(time.RFC3339, v); err == nil {
				earliest = ts
			}
		}
		if !earliest.IsZero() && time.Now().Before(earliest) {
			if expTS, err := time.Parse(time.RFC3339, expiresAt); err == nil && accessToken != "" && time.Now().Before(expTS) {
				return &TokenResult{
					AccessToken:          accessToken,
					RefreshToken:         refreshToken,
					ProviderSpecificData: psd,
				}, nil
			}
			return nil, errors.New("refresh_not_ready: ChatGPT token refresh not yet allowed")
		}
	}

	form := url.Values{}
	form.Set("grant_type", "refresh_token")
	form.Set("client_id", clientID)
	form.Set("refresh_token", refreshToken)
	form.Set("resource", ChatGPTResource)

	status, data, raw, err := doFormPost(ctx, ChatGPTTokenURL, nil, form, 30*time.Second)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		errCode := strVal(data["error"])
		if errMap, ok := data["error"].(map[string]any); ok {
			errCode = strVal(errMap["code"])
		}
		switch errCode {
		case "invalid_grant", "invalid_refresh_token", "token_expired", "refresh_token_expired", "refresh_token_invalidated", "refresh_token_reused", "invalid_client":
			return nil, fmt.Errorf("%s: ChatGPT refresh failed (%d): %s", errCode, status, raw)
		}
		return nil, fmt.Errorf("ChatGPT refresh failed (%d): %s", status, raw)
	}
	newAccess := strVal(data["access_token"])
	expIn := intVal(data["expires_in"])
	if newAccess == "" || expIn <= 0 {
		return nil, errors.New("ChatGPT refresh returned incomplete tokens")
	}
	newPSD := map[string]any{}
	for k, v := range psd {
		newPSD[k] = v
	}
	newPSD["earliestRefreshAt"] = data["earliest_refresh_at"]
	if scopeStr := strVal(data["scope"]); scopeStr != "" {
		newPSD["scopes"] = strings.Fields(scopeStr)
	}
	return &TokenResult{
		AccessToken:          newAccess,
		RefreshToken:         firstNonEmpty(strVal(data["refresh_token"]), refreshToken),
		IDToken:              strVal(data["id_token"]),
		ExpiresIn:            expIn,
		ProviderSpecificData: newPSD,
	}, nil
}
