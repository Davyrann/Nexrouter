package oauth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

func exchangeClaude(ctx context.Context, spec ProviderSpec, code, redirectURI, codeVerifier, state string) (*TokenResult, error) {
	authCode := code
	codeState := ""
	if idx := strings.Index(code, "#"); idx >= 0 {
		authCode = code[:idx]
		codeState = code[idx+1:]
	}
	resolvedState := firstNonEmpty(codeState, state)
	status, data, raw, err := doJSONRequest(ctx, http.MethodPost, spec.TokenURL, nil, map[string]any{
		"code":          authCode,
		"state":         resolvedState,
		"grant_type":    "authorization_code",
		"client_id":     spec.ClientID,
		"redirect_uri":  redirectURI,
		"code_verifier": codeVerifier,
	}, 20*time.Second)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 || strVal(data["access_token"]) == "" {
		return nil, fmt.Errorf("claude token exchange failed (%d): %s", status, raw)
	}
	return &TokenResult{
		AccessToken:  strVal(data["access_token"]),
		RefreshToken: strVal(data["refresh_token"]),
		ExpiresIn:    intVal(data["expires_in"]),
		Scope:        strVal(data["scope"]),
	}, nil
}

func exchangeCodex(ctx context.Context, spec ProviderSpec, code, redirectURI, codeVerifier string) (*TokenResult, error) {
	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("client_id", spec.ClientID)
	form.Set("code", code)
	form.Set("redirect_uri", redirectURI)
	form.Set("code_verifier", codeVerifier)
	status, data, raw, err := doFormPost(ctx, spec.TokenURL, nil, form, 20*time.Second)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 || strVal(data["access_token"]) == "" {
		return nil, fmt.Errorf("codex token exchange failed (%d): %s", status, raw)
	}
	idToken := strVal(data["id_token"])
	accessToken := strVal(data["access_token"])
	email, acctID, planType := ExtractCodexAccountInfo(idToken)
	if email == "" {
		email = ExtractEmailFromJWT(accessToken)
	}
	psd := map[string]any{}
	if acctID != "" {
		psd["chatgptAccountId"] = acctID
	}
	if planType != "" {
		psd["chatgptPlanType"] = planType
	}
	return &TokenResult{
		AccessToken:          accessToken,
		RefreshToken:         strVal(data["refresh_token"]),
		IDToken:              idToken,
		ExpiresIn:            intVal(data["expires_in"]),
		Email:                email,
		ProviderSpecificData: psd,
	}, nil
}

func googlePlatformEnum() int {
	switch runtime.GOOS {
	case "darwin":
		if runtime.GOARCH == "arm64" {
			return 2
		}
		return 1
	case "linux":
		if runtime.GOARCH == "arm64" {
			return 4
		}
		return 3
	case "windows":
		return 5
	default:
		return 0
	}
}

func exchangeAntigravity(ctx context.Context, spec ProviderSpec, code, redirectURI, codeVerifier string) (*TokenResult, error) {
	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("client_id", spec.ClientID)
	form.Set("client_secret", spec.ClientSecret)
	form.Set("code", code)
	form.Set("redirect_uri", redirectURI)
	if strings.TrimSpace(codeVerifier) != "" {
		form.Set("code_verifier", codeVerifier)
	}
	status, data, raw, err := doFormPost(ctx, spec.TokenURL, nil, form, 20*time.Second)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 || strVal(data["access_token"]) == "" {
		return nil, fmt.Errorf("antigravity token exchange failed (%d): %s", status, raw)
	}
	accessToken := strVal(data["access_token"])
	email := ""
	if st, ui, _, err := doJSONRequest(ctx, http.MethodGet, spec.UserInfoURL+"?alt=json", map[string]string{
		"Authorization":    "Bearer " + accessToken,
		"x-request-source": "local",
	}, nil, 15*time.Second); err == nil && st >= 200 && st < 300 {
		email = strVal(ui["email"])
	}

	meta := map[string]any{"ideType": 9, "platform": googlePlatformEnum(), "pluginType": 2}
	loadHeaders := map[string]string{
		"Authorization":    "Bearer " + accessToken,
		"Content-Type":     "application/json",
		"Accept":           "*/*",
		"User-Agent":       "antigravity/hub/2.34.0 darwin/arm64",
		"Client-Metadata":  `{"ideType":"ANTIGRAVITY","platform":"PLATFORM_UNSPECIFIED","pluginType":"GEMINI"}`,
		"x-request-source": "local",
	}
	projectID := ""
	tierID := ""
	if st, ld, _, err := doJSONRequest(ctx, http.MethodPost, "https://cloudcode-pa.googleapis.com/v1internal:loadCodeAssist", loadHeaders, map[string]any{"metadata": meta}, 15*time.Second); err == nil && st >= 200 && st < 300 {
		projectID = extractProjectID(ld["cloudaicompanionProject"])
		if tiers, ok := ld["allowedTiers"].([]any); ok {
			for _, t := range tiers {
				if tm, ok := t.(map[string]any); ok {
					if isDef, _ := tm["isDefault"].(bool); isDef {
						tierID = strVal(tm["id"])
						break
					}
				}
			}
		}
	}
	if tierID == "" {
		tierID = "free-tier"
	}
	if projectID == "" {
		onboardPayload := map[string]any{
			"tierId": tierID,
			"metadata": map[string]any{
				"ideType":    "ANTIGRAVITY",
				"ideName":    "antigravity",
				"ideVersion": "2.34.0",
				"platform":   googlePlatformEnum(),
				"pluginType": 2,
			},
		}
		for i := 0; i < 4; i++ {
			st, res, _, err := doJSONRequest(ctx, http.MethodPost, "https://cloudcode-pa.googleapis.com/v1internal:onboardUser", loadHeaders, onboardPayload, 15*time.Second)
			if err == nil && st >= 200 && st < 300 {
				if pid := extractProjectID(res["cloudaicompanionProject"]); pid != "" {
					projectID = pid
					break
				}
				if inner, ok := res["response"].(map[string]any); ok {
					if pid := extractProjectID(inner["cloudaicompanionProject"]); pid != "" {
						projectID = pid
						break
					}
				}
				if done, _ := res["done"].(bool); done {
					break
				}
			}
			time.Sleep(1500 * time.Millisecond)
		}
	}

	psd := map[string]any{"tierId": tierID}
	if projectID != "" {
		psd["projectId"] = projectID
	}
	return &TokenResult{
		AccessToken:          accessToken,
		RefreshToken:         strVal(data["refresh_token"]),
		ExpiresIn:            intVal(data["expires_in"]),
		Scope:                strVal(data["scope"]),
		Email:                email,
		ProjectID:            projectID,
		ProviderSpecificData: psd,
	}, nil
}

func extractProjectID(raw any) string {
	switch v := raw.(type) {
	case string:
		return strings.TrimSpace(v)
	case map[string]any:
		return strVal(v["id"])
	}
	return ""
}

// ---------- Google AI Plan (PKCE + DPoP-bound tokens) ----------

const googleAIPlanQuotaScope = "https://www.googleapis.com/auth/generative-language.peruserquota"

var (
	gaipClockMu      sync.Mutex
	gaipClockOffsetS int64
)

func gaipNowS() int64 {
	gaipClockMu.Lock()
	off := gaipClockOffsetS
	gaipClockMu.Unlock()
	return time.Now().Unix() + off
}

func gaipNonceFromChallenge(codeChallenge string) string {
	sum := sha256.Sum256([]byte("nonce:" + codeChallenge))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func doDPoPTokenPost(ctx context.Context, tokenURL, clientID, clientSecret string, form url.Values, proof string) (int, map[string]any, string, string, int64, error) {
	if clientID != "" {
		form.Set("client_id", clientID)
	}
	if clientSecret != "" {
		form.Set("client_secret", clientSecret)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return 0, nil, "", "", 0, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("DPoP", proof)

	resp, err := httpClient(30*time.Second).Do(req)
	if err != nil {
		return 0, nil, "", "", 0, err
	}
	defer resp.Body.Close()

	rawBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 1024*1024))
	rawText := string(rawBytes)
	var parsed map[string]any
	_ = json.Unmarshal(rawBytes, &parsed)

	dpopNonce := strings.TrimSpace(resp.Header.Get("dpop-nonce"))
	var serverTimeS int64
	if dh := strings.TrimSpace(resp.Header.Get("date")); dh != "" {
		if t, err := http.ParseTime(dh); err == nil {
			serverTimeS = t.Unix()
		}
	}
	return resp.StatusCode, parsed, rawText, dpopNonce, serverTimeS, nil
}

var (
	gaipNonceMu    sync.Mutex
	gaipNonceStore = map[string]struct {
		Nonce     string
		CreatedAt time.Time
	}{}
	gaipReconsentMu sync.Mutex
	gaipReconsent   struct {
		Required bool
		Email    string
	}
)

func rememberGAIPNonce(state, nonce string) {
	if state == "" || nonce == "" {
		return
	}
	now := time.Now()
	gaipNonceMu.Lock()
	defer gaipNonceMu.Unlock()
	for k, ent := range gaipNonceStore {
		if now.Sub(ent.CreatedAt) > 10*time.Minute {
			delete(gaipNonceStore, k)
		}
	}
	for len(gaipNonceStore) >= 256 {
		for k := range gaipNonceStore {
			delete(gaipNonceStore, k)
			break
		}
	}
	gaipNonceStore[state] = struct {
		Nonce     string
		CreatedAt time.Time
	}{Nonce: nonce, CreatedAt: now}
}

func takeGAIPNonce(state string) string {
	if state == "" {
		return ""
	}
	gaipNonceMu.Lock()
	defer gaipNonceMu.Unlock()
	ent, ok := gaipNonceStore[state]
	if ok {
		delete(gaipNonceStore, state)
		return ent.Nonce
	}
	return ""
}

func buildGoogleAIPlanAuthURL(spec ProviderSpec, redirectURI, state, codeChallenge string, meta map[string]string) string {
	buf := make([]byte, 32)
	_, _ = rand.Read(buf)
	nonce := base64.RawURLEncoding.EncodeToString(buf)
	rememberGAIPNonce(state, nonce)

	gaipReconsentMu.Lock()
	reqConsent := gaipReconsent.Required
	hintEmail := gaipReconsent.Email
	gaipReconsentMu.Unlock()

	forceConsent := reqConsent || meta["forceConsent"] == "1" || meta["forceConsent"] == "true" || meta["force_consent"] == "1"
	q := url.Values{}
	q.Set("client_id", spec.ClientID)
	q.Set("redirect_uri", redirectURI)
	q.Set("response_type", "code")
	q.Set("scope", spec.Scope)
	q.Set("access_type", "offline")
	q.Set("code_challenge", codeChallenge)
	q.Set("code_challenge_method", "S256")
	q.Set("state", state)
	q.Set("nonce", nonce)
	if forceConsent {
		q.Set("prompt", "consent")
		if hintEmail != "" {
			q.Set("login_hint", hintEmail)
		}
	}
	return spec.AuthorizeURL + "?" + q.Encode()
}

func exchangeGoogleAIPlan(ctx context.Context, spec ProviderSpec, code, redirectURI, codeVerifier, state string) (*TokenResult, error) {
	key, err := GenerateDPoPKey()
	if err != nil {
		return nil, err
	}
	proof, err := SignDPoPProof(key, spec.TokenURL, SHA256Base64URL(code), gaipNowS(), "")
	if err != nil {
		return nil, err
	}

	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("code", code)
	form.Set("code_verifier", codeVerifier)
	form.Set("redirect_uri", redirectURI)

	status, data, raw, _, _, err := doDPoPTokenPost(ctx, spec.TokenURL, spec.ClientID, spec.ClientSecret, form, proof)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 || strVal(data["access_token"]) == "" {
		errDesc := firstNonEmpty(strVal(data["error_description"]), strVal(data["error"]), raw)
		return nil, fmt.Errorf("google sign-in failed (%d): %s", status, errDesc)
	}

	idToken := strVal(data["id_token"])
	if idToken == "" {
		return nil, fmt.Errorf("google didn't return an id_token. Sign in again")
	}

	sum := sha256.Sum256([]byte(codeVerifier))
	expectedNonce := firstNonEmpty(takeGAIPNonce(state), gaipNonceFromChallenge(base64.RawURLEncoding.EncodeToString(sum[:])))
	claims := DecodeJWTPayload(idToken)
	if claims == nil {
		return nil, fmt.Errorf("google returned an invalid identity token")
	}
	iss := strVal(claims["iss"])
	aud := strVal(claims["aud"])
	sub := strVal(claims["sub"])
	nonce := strVal(claims["nonce"])
	exp := int64(intVal(claims["exp"]))
	email := strVal(claims["email"])
	if (iss != "https://accounts.google.com" && iss != "accounts.google.com") ||
		aud != spec.ClientID || sub == "" || nonce != expectedNonce || exp+60 < time.Now().Unix() {
		return nil, fmt.Errorf("google returned an unexpected identity. Sign in again")
	}

	refreshTok := strVal(data["refresh_token"])
	if refreshTok == "" {
		gaipReconsentMu.Lock()
		gaipReconsent.Required = true
		gaipReconsent.Email = email
		gaipReconsentMu.Unlock()
		return nil, fmt.Errorf("google didn't return a refresh token. Sign in again and approve access")
	}
	scopeStr := strVal(data["scope"])
	hasQuotaScope := false
	for _, s := range strings.Fields(scopeStr) {
		if s == googleAIPlanQuotaScope {
			hasQuotaScope = true
			break
		}
	}
	if !hasQuotaScope {
		gaipReconsentMu.Lock()
		gaipReconsent.Required = true
		gaipReconsent.Email = email
		gaipReconsentMu.Unlock()
		return nil, fmt.Errorf("google didn't grant access to your Google AI plan. Sign in again and approve access")
	}
	gaipReconsentMu.Lock()
	gaipReconsent.Required = false
	gaipReconsent.Email = ""
	gaipReconsentMu.Unlock()

	// Verify immediate DPoP refresh works (mirrors xrouter google-ai-plan.js).
	refreshed, rErr := RefreshGoogleAIPlanToken(ctx, spec, refreshTok, map[string]any{"dpopJwk": key.ToMap()})
	if rErr != nil || refreshed.AccessToken == "" {
		return nil, fmt.Errorf("google sign-in check failed (token refresh): %v", rErr)
	}

	psd := map[string]any{
		"sub":     sub,
		"dpopJwk": key.ToMap(),
	}
	if n, ok := refreshed.ProviderSpecificData["dpopNonce"].(string); ok && n != "" {
		psd["dpopNonce"] = n
	}
	if rtExp := intVal(data["refresh_token_expires_in"]); rtExp > 0 {
		psd["refreshExpiresAt"] = time.Now().Add(time.Duration(rtExp) * time.Second).UTC().Format(time.RFC3339)
	}

	return &TokenResult{
		AccessToken:          refreshed.AccessToken,
		RefreshToken:         firstNonEmpty(refreshed.RefreshToken, refreshTok),
		ExpiresIn:            refreshed.ExpiresIn,
		Scope:                scopeStr,
		Email:                email,
		DisplayName:          email,
		ProviderSpecificData: psd,
	}, nil
}

// RefreshGoogleAIPlanToken refreshes a DPoP-bound Google AI Ultra plan token.
func RefreshGoogleAIPlanToken(ctx context.Context, spec ProviderSpec, refreshToken string, psd map[string]any) (*TokenResult, error) {
	if strings.TrimSpace(refreshToken) == "" {
		return nil, fmt.Errorf("missing refresh token")
	}
	if psd == nil {
		return nil, fmt.Errorf("google-ai-plan: connection has no DPoP key, sign in again")
	}
	key, ok := IsDPoPPrivateJWK(psd["dpopJwk"])
	if !ok {
		return nil, fmt.Errorf("google-ai-plan: connection has no valid DPoP key, sign in again")
	}

	nonce := strVal(psd["dpopNonce"])
	nonceRetried := false
	clockRetried := false

	for {
		proof, err := SignDPoPProof(key, spec.RefreshURL, RandomJTI(), gaipNowS(), nonce)
		if err != nil {
			return nil, err
		}
		form := url.Values{}
		form.Set("grant_type", "refresh_token")
		form.Set("refresh_token", refreshToken)

		status, data, raw, nextNonce, serverTimeS, err := doDPoPTokenPost(ctx, spec.RefreshURL, spec.ClientID, spec.ClientSecret, form, proof)
		if err != nil {
			return nil, err
		}
		if nextNonce == "" {
			nextNonce = nonce
		}
		if status >= 200 && status < 300 && strVal(data["access_token"]) != "" {
			outPSD := map[string]any{}
			if nextNonce != "" {
				outPSD["dpopNonce"] = nextNonce
			}
			if s := strVal(data["scope"]); s != "" {
				outPSD["scope"] = s
			}
			return &TokenResult{
				AccessToken:          strVal(data["access_token"]),
				RefreshToken:         firstNonEmpty(strVal(data["refresh_token"]), refreshToken),
				ExpiresIn:            firstPositive(intVal(data["expires_in"]), 3600),
				Scope:                strVal(data["scope"]),
				ProviderSpecificData: outPSD,
			}, nil
		}

		errCode := strVal(data["error"])
		if status == 400 && errCode == "use_dpop_nonce" && nextNonce != "" && nextNonce != nonce && !nonceRetried {
			nonceRetried = true
			nonce = nextNonce
			continue
		}
		if status == 400 && errCode == "invalid_dpop_proof" && serverTimeS > 0 && !clockRetried {
			clockRetried = true
			gaipClockMu.Lock()
			gaipClockOffsetS = serverTimeS - time.Now().Unix()
			gaipClockMu.Unlock()
			continue
		}
		if errCode == "invalid_grant" || errCode == "unauthorized_client" {
			return nil, fmt.Errorf("invalid_grant: google-ai-plan grant ended (%s); sign in again", errCode)
		}
		return nil, fmt.Errorf("google-ai-plan refresh failed (%d): %s", status, raw)
	}
}

func exchangeGeminiCLI(ctx context.Context, spec ProviderSpec, code, redirectURI string) (*TokenResult, error) {
	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("client_id", spec.ClientID)
	form.Set("client_secret", spec.ClientSecret)
	form.Set("code", code)
	form.Set("redirect_uri", redirectURI)
	status, data, raw, err := doFormPost(ctx, spec.TokenURL, nil, form, 20*time.Second)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 || strVal(data["access_token"]) == "" {
		return nil, fmt.Errorf("gemini-cli token exchange failed (%d): %s", status, raw)
	}
	accessToken := strVal(data["access_token"])
	email := ""
	if st, ui, _, err := doJSONRequest(ctx, http.MethodGet, spec.UserInfoURL+"?alt=json", map[string]string{
		"Authorization": "Bearer " + accessToken,
	}, nil, 15*time.Second); err == nil && st >= 200 && st < 300 {
		email = strVal(ui["email"])
	}
	projectID := ""
	meta := map[string]any{"ideType": 9, "platform": googlePlatformEnum(), "pluginType": 2}
	if st, ld, _, err := doJSONRequest(ctx, http.MethodPost, "https://cloudcode-pa.googleapis.com/v1internal:loadCodeAssist", map[string]string{
		"Authorization": "Bearer " + accessToken,
	}, map[string]any{"metadata": meta, "mode": 1}, 15*time.Second); err == nil && st >= 200 && st < 300 {
		projectID = extractProjectID(ld["cloudaicompanionProject"])
	}
	psd := map[string]any{}
	if projectID != "" {
		psd["projectId"] = projectID
	}
	return &TokenResult{
		AccessToken:          accessToken,
		RefreshToken:         strVal(data["refresh_token"]),
		ExpiresIn:            intVal(data["expires_in"]),
		Scope:                strVal(data["scope"]),
		Email:                email,
		ProjectID:            projectID,
		ProviderSpecificData: psd,
	}, nil
}

func exchangeCline(ctx context.Context, spec ProviderSpec, code, redirectURI string) (*TokenResult, error) {
	// Cline often encodes token JSON in base64 inside the code query parameter.
	padded := code
	if m := len(padded) % 4; m != 0 {
		padded += strings.Repeat("=", 4-m)
	}
	if rawBytes, err := base64.StdEncoding.DecodeString(padded); err == nil {
		s := string(rawBytes)
		if idx := strings.LastIndex(s, "}"); idx >= 0 {
			var tok struct {
				AccessToken  string `json:"accessToken"`
				RefreshToken string `json:"refreshToken"`
				Email        string `json:"email"`
				FirstName    string `json:"firstName"`
				LastName     string `json:"lastName"`
				ExpiresAt    string `json:"expiresAt"`
			}
			if err := json.Unmarshal([]byte(s[:idx+1]), &tok); err == nil && tok.AccessToken != "" {
				expIn := 3600
				if t, err := time.Parse(time.RFC3339, tok.ExpiresAt); err == nil {
					if d := int(time.Until(t).Seconds()); d > 0 {
						expIn = d
					}
				}
				return &TokenResult{
					AccessToken:  tok.AccessToken,
					RefreshToken: tok.RefreshToken,
					ExpiresIn:    expIn,
					Email:        tok.Email,
					ProviderSpecificData: map[string]any{
						"firstName": tok.FirstName,
						"lastName":  tok.LastName,
					},
				}, nil
			}
		}
	}
	status, data, raw, err := doJSONRequest(ctx, http.MethodPost, spec.TokenURL, nil, map[string]any{
		"grant_type":   "authorization_code",
		"code":         code,
		"client_type":  "extension",
		"redirect_uri": redirectURI,
	}, 20*time.Second)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, fmt.Errorf("cline token exchange failed (%d): %s", status, raw)
	}
	inner := data
	if d, ok := data["data"].(map[string]any); ok {
		inner = d
	}
	accessToken := strVal(inner["accessToken"])
	if accessToken == "" {
		return nil, fmt.Errorf("cline token exchange returned no accessToken")
	}
	email := ""
	if ui, ok := inner["userInfo"].(map[string]any); ok {
		email = strVal(ui["email"])
	}
	return &TokenResult{
		AccessToken:  accessToken,
		RefreshToken: strVal(inner["refreshToken"]),
		ExpiresIn:    3600,
		Email:        email,
	}, nil
}

func exchangeGitLab(ctx context.Context, spec ProviderSpec, code, redirectURI, codeVerifier string, meta map[string]string) (*TokenResult, error) {
	baseURL := strings.TrimRight(firstNonEmpty(meta["baseUrl"], spec.AuthorizeURL), "/")
	clientID := strings.TrimSpace(meta["clientId"])
	clientSecret := strings.TrimSpace(meta["clientSecret"])
	form := url.Values{}
	form.Set("client_id", clientID)
	form.Set("grant_type", "authorization_code")
	form.Set("code", code)
	form.Set("redirect_uri", redirectURI)
	form.Set("code_verifier", codeVerifier)
	if clientSecret != "" {
		form.Set("client_secret", clientSecret)
	}
	status, data, raw, err := doFormPost(ctx, baseURL+"/oauth/token", nil, form, 20*time.Second)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 || strVal(data["access_token"]) == "" {
		return nil, fmt.Errorf("gitlab token exchange failed (%d): %s", status, raw)
	}
	accessToken := strVal(data["access_token"])
	var user map[string]any
	if st, u, _, err := doJSONRequest(ctx, http.MethodGet, baseURL+"/api/v4/user", map[string]string{
		"Authorization": "Bearer " + accessToken,
	}, nil, 15*time.Second); err == nil && st >= 200 && st < 300 {
		user = u
	}
	email := firstNonEmpty(strVal(user["email"]), strVal(user["public_email"]))
	return &TokenResult{
		AccessToken:  accessToken,
		RefreshToken: strVal(data["refresh_token"]),
		ExpiresIn:    intVal(data["expires_in"]),
		Scope:        strVal(data["scope"]),
		Email:        email,
		DisplayName:  firstNonEmpty(strVal(user["name"]), strVal(user["username"]), email),
		ProviderSpecificData: map[string]any{
			"username": strVal(user["username"]),
			"email":    email,
			"name":     strVal(user["name"]),
			"baseUrl":  baseURL,
			"clientId": clientID,
			"authKind": "oauth",
		},
	}, nil
}

func exchangeIFlow(ctx context.Context, spec ProviderSpec, code, redirectURI string) (*TokenResult, error) {
	basic := base64.StdEncoding.EncodeToString([]byte(spec.ClientID + ":" + spec.ClientSecret))
	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("code", code)
	form.Set("redirect_uri", redirectURI)
	form.Set("client_id", spec.ClientID)
	form.Set("client_secret", spec.ClientSecret)
	status, data, raw, err := doFormPost(ctx, spec.TokenURL, map[string]string{
		"Authorization": "Basic " + basic,
	}, form, 20*time.Second)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 || strVal(data["access_token"]) == "" {
		return nil, fmt.Errorf("iflow token exchange failed (%d): %s", status, raw)
	}
	accessToken := strVal(data["access_token"])
	st, uiWrap, uiRaw, err := doJSONRequest(ctx, http.MethodGet, spec.UserInfoURL+"?accessToken="+url.QueryEscape(accessToken), nil, nil, 15*time.Second)
	if err != nil || st < 200 || st >= 300 {
		return nil, fmt.Errorf("failed to fetch iFlow user info (%d): %s", st, uiRaw)
	}
	if okVal, _ := uiWrap["success"].(bool); !okVal {
		return nil, fmt.Errorf("iFlow user info failed: %s", strVal(uiWrap["message"]))
	}
	ui, _ := uiWrap["data"].(map[string]any)
	apiKey := strVal(ui["apiKey"])
	if apiKey == "" {
		return nil, fmt.Errorf("empty API key returned from iFlow")
	}
	email := firstNonEmpty(strVal(ui["email"]), strVal(ui["phone"]))
	return &TokenResult{
		AccessToken:  accessToken,
		RefreshToken: strVal(data["refresh_token"]),
		ExpiresIn:    intVal(data["expires_in"]),
		APIKey:       apiKey,
		Email:        email,
		DisplayName:  firstNonEmpty(strVal(ui["nickname"]), strVal(ui["name"]), email),
	}, nil
}

func exchangeJetBrains(ctx context.Context, spec ProviderSpec, code, redirectURI, codeVerifier string) (*TokenResult, error) {
	cleanCode := strings.TrimSpace(code)
	if strings.Contains(cleanCode, "://") || strings.Contains(cleanCode, "code=") || strings.HasPrefix(cleanCode, "/") {
		rawURL := cleanCode
		if !strings.HasPrefix(rawURL, "http") {
			if !strings.HasPrefix(rawURL, "/") {
				rawURL = "/" + rawURL
			}
			rawURL = "http://localhost" + rawURL
		}
		if u, err := url.Parse(rawURL); err == nil {
			if c := u.Query().Get("code"); c != "" {
				cleanCode = c
			}
		}
	}
	validRedirect := redirectURI
	if !strings.Contains(validRedirect, "localhost:62345") {
		validRedirect = "http://localhost:62345"
	}
	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("client_id", spec.ClientID)
	form.Set("code", cleanCode)
	form.Set("redirect_uri", validRedirect)
	form.Set("code_verifier", codeVerifier)
	status, data, raw, err := doFormPost(ctx, spec.TokenURL, nil, form, 15*time.Second)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 || strVal(data["access_token"]) == "" {
		return nil, fmt.Errorf("jetbrains token exchange failed (%d): %s", status, raw)
	}
	idToken := strVal(data["id_token"])
	var licenseID, grazieJWT string
	if idToken != "" {
		st, lite, _, err := doJSONRequest(ctx, http.MethodPost, "https://api.jetbrains.ai/auth/jetbrains-jwt/license/obtain/grazie-lite", map[string]string{
			"Authorization": "Bearer " + idToken,
		}, map[string]any{}, 15*time.Second)
		if err == nil && st >= 200 && st < 300 {
			if lic, ok := lite["license"].(map[string]any); ok {
				licenseID = strVal(lic["licenseId"])
			}
			grazieJWT = strVal(lite["token"])
			if grazieJWT == "" && licenseID != "" {
				if pst, pd, _, err := doJSONRequest(ctx, http.MethodPost, "https://api.jetbrains.ai/auth/jetbrains-jwt/provide-access/license/v2", map[string]string{
					"Authorization": "Bearer " + idToken,
				}, map[string]any{"licenseId": licenseID}, 15*time.Second); err == nil && pst >= 200 && pst < 300 {
					grazieJWT = strVal(pd["token"])
				}
			}
		}
	}
	idPayload := DecodeJWTPayload(idToken)
	grPayload := DecodeJWTPayload(grazieJWT)
	email := firstNonEmpty(strVal(idPayload["email"]), strVal(grPayload["ownerEmail"]), strVal(idPayload["jbaLogin"]), "jetbrains-user")
	name := strVal(idPayload["name"])
	if name == "" && strings.Contains(email, "@") {
		name = strings.SplitN(email, "@", 2)[0]
	}
	if name == "" {
		name = "JetBrains AI"
	}
	if licenseID == "" {
		licenseID = "GZL"
	}
	return &TokenResult{
		AccessToken:  strVal(data["access_token"]),
		RefreshToken: strVal(data["refresh_token"]),
		IDToken:      idToken,
		ExpiresIn:    intVal(data["expires_in"]),
		Email:        email,
		DisplayName:  name + " (Grazie Lite)",
		ProviderSpecificData: map[string]any{
			"licenseId": licenseID,
			"grazieJwt": grazieJWT,
			"sub":       strVal(idPayload["sub"]),
		},
	}, nil
}

func exchangeKimchi(ctx context.Context, spec ProviderSpec, token string) (*TokenResult, error) {
	accessToken := strings.TrimSpace(token)
	if accessToken == "" {
		return nil, fmt.Errorf("missing Kimchi token")
	}
	st, _, _, err := doJSONRequest(ctx, http.MethodGet, "https://api.cast.ai/v1/llm/openai/supported-providers", map[string]string{
		"Authorization": "Bearer " + accessToken,
	}, nil, 15*time.Second)
	if err != nil {
		return nil, err
	}
	if st < 200 || st >= 300 {
		return nil, fmt.Errorf("kimchi token validation failed: HTTP %d", st)
	}
	var user map[string]any
	if ust, u, _, err := doJSONRequest(ctx, http.MethodGet, spec.UserInfoURL, map[string]string{
		"Authorization": "Bearer " + accessToken,
	}, nil, 10*time.Second); err == nil && ust >= 200 && ust < 300 {
		user = u
	}
	userID := strVal(user["id"])
	username := strVal(user["username"])
	email := strVal(user["email"])
	if email == "" && userID != "" {
		email = "kimchi-user-" + userID
	}
	return &TokenResult{
		AccessToken: accessToken,
		Email:       email,
		DisplayName: firstNonEmpty(strVal(user["name"]), username, email),
		ProviderSpecificData: map[string]any{
			"authMethod": "browser_token",
			"userId":     userID,
			"username":   username,
		},
	}, nil
}

var (
	xaiDiscMu        sync.Mutex
	xaiDiscAuthorize string
	xaiDiscToken     string
)

func discoverXaiAuthorizeURL(ctx context.Context, fallback string) (string, string) {
	xaiDiscMu.Lock()
	if xaiDiscAuthorize != "" && xaiDiscToken != "" {
		a, t := xaiDiscAuthorize, xaiDiscToken
		xaiDiscMu.Unlock()
		return a, t
	}
	xaiDiscMu.Unlock()

	st, data, _, err := doJSONRequest(ctx, http.MethodGet, "https://auth.x.ai/.well-known/openid-configuration", nil, nil, 8*time.Second)
	if err == nil && st >= 200 && st < 300 {
		a := strVal(data["authorization_endpoint"])
		t := strVal(data["token_endpoint"])
		if isValidXaiEndpoint(a) && isValidXaiEndpoint(t) {
			xaiDiscMu.Lock()
			xaiDiscAuthorize = a
			xaiDiscToken = t
			xaiDiscMu.Unlock()
			return a, t
		}
	}
	return fallback, "https://auth.x.ai/oauth2/token"
}

func isValidXaiEndpoint(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" {
		return false
	}
	h := strings.ToLower(u.Hostname())
	return h == "x.ai" || strings.HasSuffix(h, ".x.ai")
}

func exchangeXAI(ctx context.Context, spec ProviderSpec, code, redirectURI, codeVerifier string) (*TokenResult, error) {
	_, tokenURL := discoverXaiAuthorizeURL(ctx, spec.AuthorizeURL)
	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("client_id", spec.ClientID)
	form.Set("code", code)
	form.Set("redirect_uri", redirectURI)
	form.Set("code_verifier", codeVerifier)
	status, data, raw, err := doFormPost(ctx, tokenURL, nil, form, 20*time.Second)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 || strVal(data["access_token"]) == "" {
		return nil, fmt.Errorf("xAI token exchange failed (%d): %s", status, raw)
	}
	idToken := strVal(data["id_token"])
	email := firstNonEmpty(ExtractEmailFromJWT(idToken), ExtractEmailFromJWT(strVal(data["access_token"])))
	psd := map[string]any{}
	if idToken != "" {
		psd["idToken"] = idToken
	}
	return &TokenResult{
		AccessToken:          strVal(data["access_token"]),
		RefreshToken:         strVal(data["refresh_token"]),
		IDToken:              idToken,
		ExpiresIn:            intVal(data["expires_in"]),
		Scope:                strVal(data["scope"]),
		Email:                email,
		ProviderSpecificData: psd,
	}, nil
}

// --- Trae & Windsurf ---

var traeLoginGuidanceURLs = []string{
	"https://api.marscode.com/cloudide/api/v3/trae/GetLoginGuidance",
	"https://api.trae.ai/cloudide/api/v3/trae/GetLoginGuidance",
	"https://www.trae.ai/cloudide/api/v3/trae/GetLoginGuidance",
}

var traeAPIOrigins = []string{
	"https://api.marscode.com",
	"https://api.trae.ai",
	"https://www.trae.ai",
	"https://www.marscode.com",
}

func fetchTraeLoginGuidance(ctx context.Context, traceID string) (string, error) {
	var lastErr string
	for _, u := range traeLoginGuidanceURLs {
		st, data, raw, err := doJSONRequest(ctx, http.MethodPost, u, map[string]string{
			"User-Agent": "Trae/1.0.0 antigravity-cockpit-tools",
		}, map[string]any{"loginTraceID": traceID, "login_trace_id": traceID}, 12*time.Second)
		if err != nil {
			lastErr = err.Error()
			continue
		}
		if st < 200 || st >= 300 {
			lastErr = fmt.Sprintf("HTTP %d: %s", st, raw)
			continue
		}
		if host := extractNestedString(data, [][]string{{"Result", "LoginHost"}, {"Result", "loginHost"}, {"Result", "LoginURL"}, {"result", "loginHost"}, {"data", "Result", "LoginHost"}, {"LoginHost"}, {"loginHost"}}); host != "" {
			return host, nil
		}
		lastErr = "missing LoginHost"
	}
	return "", fmt.Errorf("trae GetLoginGuidance failed: %s", lastErr)
}

func buildTraeVerificationURL(loginHost, traceID, callbackURL string) string {
	base := loginHost
	if !strings.HasPrefix(base, "http") {
		base = "https://" + strings.TrimLeft(base, "/")
	}
	u, err := url.Parse(base)
	if err != nil {
		u = &url.URL{Scheme: "https", Host: "www.trae.ai"}
	}
	u.Path = "/authorization"
	mid := RandomUUID()
	q := url.Values{}
	q.Set("login_version", "1")
	q.Set("auth_from", "trae")
	q.Set("login_channel", "native_ide")
	q.Set("plugin_version", "local")
	q.Set("auth_type", "local")
	q.Set("client_id", "ono9krqynydwx5")
	q.Set("redirect", "0")
	q.Set("login_trace_id", traceID)
	q.Set("auth_callback_url", callbackURL)
	q.Set("machine_id", mid)
	q.Set("device_id", "0")
	q.Set("x_device_id", "0")
	q.Set("x_machine_id", mid)
	q.Set("x_device_brand", "unknown")
	q.Set("x_device_type", "unknown")
	q.Set("x_os_version", "unknown")
	q.Set("x_env", "")
	q.Set("x_app_version", "3.5.54")
	q.Set("x_app_type", "stable")
	u.RawQuery = q.Encode()
	return u.String()
}

func exchangeTrae(ctx context.Context, code string) (*TokenResult, error) {
	trimmed := strings.TrimSpace(code)
	looksCallback := (strings.Contains(trimmed, "?") || strings.Contains(trimmed, "=")) &&
		(strings.Contains(trimmed, "refreshToken") || strings.Contains(trimmed, "refresh_token"))
	if !looksCallback {
		clean := strings.TrimSpace(trimmed)
		for _, pfx := range []string{"Cloud-IDE-JWT ", "Bearer ", "cloud-ide-jwt ", "bearer "} {
			if strings.HasPrefix(clean, pfx) {
				clean = strings.TrimSpace(clean[len(pfx):])
				break
			}
		}
		if clean == "" {
			return nil, fmt.Errorf("missing Trae token")
		}
		res := buildTraeTokenResult(ctx, clean, "", 14*24*3600, "imported")
		return res, nil
	}

	qs := trimmed
	if idx := strings.Index(qs, "?"); idx >= 0 {
		qs = qs[idx+1:]
	}
	qs = strings.TrimPrefix(qs, "#")
	params, _ := url.ParseQuery(qs)
	if errParam := firstNonEmpty(params.Get("error"), params.Get("error_code"), params.Get("errorCode")); errParam != "" {
		return nil, fmt.Errorf("trae auth failed: %s", errParam)
	}
	refreshTok := firstNonEmpty(params.Get("refreshToken"), params.Get("refresh_token"), params.Get("RefreshToken"))
	if refreshTok == "" {
		return nil, fmt.Errorf("trae callback missing refreshToken")
	}
	cloudideTok := firstNonEmpty(params.Get("x-cloudide-token"), params.Get("xCloudideToken"), params.Get("accessToken"), params.Get("access_token"), params.Get("token"))
	return exchangeTraeRefreshWithHeader(ctx, refreshTok, cloudideTok)
}

func exchangeTraeRefresh(ctx context.Context, refreshToken string) (*TokenResult, error) {
	return exchangeTraeRefreshWithHeader(ctx, refreshToken, "")
}

func exchangeTraeRefreshWithHeader(ctx context.Context, refreshToken, cloudideTok string) (*TokenResult, error) {
	var lastErr string
	for _, origin := range traeAPIOrigins {
		headers := map[string]string{
			"User-Agent": "Trae/1.0.0 antigravity-cockpit-tools",
		}
		if cloudideTok != "" {
			headers["x-cloudide-token"] = cloudideTok
		}
		st, data, raw, err := doJSONRequest(ctx, http.MethodPost, origin+"/cloudide/api/v3/trae/oauth/ExchangeToken", headers, map[string]any{
			"ClientID":     "ono9krqynydwx5",
			"RefreshToken": refreshToken,
			"ClientSecret": "-",
			"UserID":       "",
		}, 15*time.Second)
		if err != nil {
			lastErr = err.Error()
			continue
		}
		if st < 200 || st >= 300 {
			lastErr = fmt.Sprintf("HTTP %d: %s", st, raw)
			continue
		}
		accessTok := extractNestedString(data, [][]string{{"Result", "AccessToken"}, {"Result", "accessToken"}, {"result", "access_token"}, {"accessToken"}})
		if accessTok == "" {
			lastErr = "missing AccessToken"
			continue
		}
		nextRefresh := firstNonEmpty(extractNestedString(data, [][]string{{"Result", "RefreshToken"}, {"result", "refresh_token"}, {"refreshToken"}}), refreshToken)
		return buildTraeTokenResult(ctx, accessTok, nextRefresh, 14*24*3600, "oauth"), nil
	}
	return nil, fmt.Errorf("trae ExchangeToken failed: %s", lastErr)
}

func buildTraeTokenResult(ctx context.Context, accessTok, refreshTok string, expiresIn int, authMethod string) *TokenResult {
	var email, name, aiRegion, region, tenant, userID string
	for _, origin := range traeAPIOrigins {
		st, data, _, err := doJSONRequest(ctx, http.MethodPost, origin+"/cloudide/api/v3/trae/GetUserInfo", map[string]string{
			"User-Agent":       "Trae/1.0.0 antigravity-cockpit-tools",
			"x-cloudide-token": accessTok,
		}, map[string]any{}, 10*time.Second)
		if err == nil && st >= 200 && st < 300 {
			email = extractNestedString(data, [][]string{{"Result", "NonPlainTextEmail"}, {"Result", "Email"}, {"Result", "email"}, {"email"}})
			name = extractNestedString(data, [][]string{{"Result", "ScreenName"}, {"Result", "Nickname"}, {"Result", "Name"}, {"nickname"}, {"name"}})
			aiRegion = extractNestedString(data, [][]string{{"Result", "AIRegion"}, {"Result", "aiRegion"}, {"aiRegion"}})
			region = extractNestedString(data, [][]string{{"Result", "Region"}, {"Result", "region"}, {"region"}})
			tenant = extractNestedString(data, [][]string{{"Result", "TenantID"}, {"Result", "tenantId"}, {"tenantId"}})
			userID = extractNestedString(data, [][]string{{"Result", "UserID"}, {"Result", "userId"}, {"userId"}})
			break
		}
	}
	if aiRegion == "" {
		aiRegion = "US-East"
	}
	scope := "marscode-us"
	lr := strings.ToLower(aiRegion)
	if lr == "sg" || strings.Contains(lr, "singapore") {
		scope = "marscode-sg"
	} else if lr == "cn" || strings.Contains(lr, "china") {
		scope = "marscode-cn"
	}
	if tenant == "" {
		tenant = "marscode"
	}
	return &TokenResult{
		AccessToken:  accessTok,
		RefreshToken: refreshTok,
		ExpiresIn:    expiresIn,
		Email:        email,
		DisplayName:  firstNonEmpty(name, email),
		ProviderSpecificData: map[string]any{
			"authMethod": authMethod,
			"aiRegion":   aiRegion,
			"region":     firstNonEmpty(region, aiRegion),
			"tenant":     tenant,
			"userId":     userID,
			"scope":      scope,
			"appVersion": "3.5.54",
		},
	}
}

func exchangeWindsurf(ctx context.Context, code, expectedState string) (*TokenResult, error) {
	trimmed := strings.TrimSpace(code)
	if trimmed == "" {
		return nil, fmt.Errorf("missing Windsurf token or callback")
	}
	looksCallback := strings.Contains(trimmed, "?") || strings.Contains(trimmed, "access_token=")
	firebaseJWT := ""
	authMethod := "oauth"
	if !looksCallback {
		authMethod = "imported"
		clean := strings.TrimSpace(trimmed)
		for _, pfx := range []string{"Bearer ", "bearer "} {
			if strings.HasPrefix(clean, pfx) {
				clean = strings.TrimSpace(clean[len(pfx):])
				break
			}
		}
		if strings.HasPrefix(clean, "sk-ws-") {
			return &TokenResult{
				AccessToken: clean,
				APIKey:      clean,
				AuthType:    "api_key",
				ProviderSpecificData: map[string]any{
					"authMethod":   "imported",
					"apiServerUrl": "https://server.codeium.com",
				},
			}, nil
		}
		firebaseJWT = clean
	} else {
		qs := trimmed
		if idx := strings.Index(qs, "?"); idx >= 0 {
			qs = qs[idx+1:]
		}
		qs = strings.TrimPrefix(qs, "#")
		params, _ := url.ParseQuery(qs)
		if errParam := params.Get("error"); errParam != "" {
			return nil, fmt.Errorf("windsurf auth failed: %s", errParam)
		}
		if st := params.Get("state"); expectedState != "" && st != "" && st != expectedState {
			return nil, fmt.Errorf("windsurf callback state mismatch")
		}
		firebaseJWT = firstNonEmpty(params.Get("access_token"), params.Get("token"))
		if firebaseJWT == "" {
			return nil, fmt.Errorf("windsurf callback missing access_token")
		}
	}

	st, regData, raw, err := doJSONRequest(ctx, http.MethodPost, "https://register.windsurf.com/exa.seat_management_pb.SeatManagementService/RegisterUser", map[string]string{
		"User-Agent": "antigravity-cockpit-tools",
	}, map[string]any{"firebase_id_token": firebaseJWT}, 15*time.Second)
	if err != nil {
		return nil, err
	}
	if st < 200 || st >= 300 {
		return nil, fmt.Errorf("windsurf RegisterUser HTTP %d: %s", st, raw)
	}
	apiKey := firstNonEmpty(strVal(regData["apiKey"]), strVal(regData["api_key"]))
	if apiKey == "" {
		return nil, fmt.Errorf("windsurf RegisterUser missing apiKey")
	}
	apiServerURL := firstNonEmpty(strVal(regData["apiServerUrl"]), strVal(regData["api_server_url"]), "https://server.codeium.com")

	var email, name string
	if ast, authRes, _, err := doJSONRequest(ctx, http.MethodPost, strings.TrimRight(apiServerURL, "/")+"/exa.seat_management_pb.SeatManagementService/GetOneTimeAuthToken", nil, map[string]any{"firebaseIdToken": firebaseJWT}, 10*time.Second); err == nil && ast >= 200 && ast < 300 {
		oneTime := firstNonEmpty(strVal(authRes["authToken"]), strVal(authRes["auth_token"]))
		if oneTime != "" {
			if ust, uRes, _, err := doJSONRequest(ctx, http.MethodPost, strings.TrimRight(apiServerURL, "/")+"/exa.seat_management_pb.SeatManagementService/GetCurrentUser", nil, map[string]any{"authToken": oneTime, "includeSubscription": true}, 10*time.Second); err == nil && ust >= 200 && ust < 300 {
				user := uRes
				if inner, ok := uRes["user"].(map[string]any); ok {
					user = inner
				}
				email = strVal(user["email"])
				name = strVal(user["name"])
			}
		}
	}
	return &TokenResult{
		AccessToken: apiKey,
		APIKey:      apiKey,
		AuthType:    "api_key",
		Email:       email,
		DisplayName: firstNonEmpty(name, email),
		ProviderSpecificData: map[string]any{
			"authMethod":   authMethod,
			"apiServerUrl": apiServerURL,
		},
	}, nil
}

func DetectLocalIDE(provider string) (bool, string) {
	home, _ := os.UserHomeDir()
	var paths []string
	var bin string
	switch provider {
	case "trae":
		bin = "trae"
		switch runtime.GOOS {
		case "darwin":
			paths = []string{"/Applications/Trae.app"}
		case "windows":
			paths = []string{
				filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "Trae", "Trae.exe"),
				filepath.Join(os.Getenv("ProgramFiles"), "Trae", "Trae.exe"),
			}
		default:
			paths = []string{"/usr/bin/trae", "/usr/local/bin/trae", "/opt/trae", "/opt/Trae"}
		}
	case "windsurf":
		bin = "windsurf"
		switch runtime.GOOS {
		case "darwin":
			paths = []string{"/Applications/Windsurf.app"}
		case "windows":
			paths = []string{
				filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "Windsurf", "Windsurf.exe"),
				filepath.Join(os.Getenv("ProgramFiles"), "Windsurf", "Windsurf.exe"),
			}
		default:
			paths = []string{"/usr/bin/windsurf", "/usr/local/bin/windsurf", "/opt/windsurf", "/opt/Windsurf"}
		}
	case "antigravity":
		// Check local install path if needed
		return false, ""
	default:
		return false, ""
	}
	for _, p := range paths {
		if p != "" {
			if _, err := os.Stat(p); err == nil {
				return true, p
			}
		}
	}
	if bin != "" {
		if p, err := exec.LookPath(bin); err == nil {
			return true, p
		}
	}
	_ = home
	return false, ""
}

func extractNestedString(root map[string]any, paths [][]string) string {
	for _, path := range paths {
		var cur any = root
		for _, key := range path {
			m, ok := cur.(map[string]any)
			if !ok {
				cur = nil
				break
			}
			cur = m[key]
		}
		if s, ok := cur.(string); ok && strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
		if n, ok := cur.(float64); ok {
			return fmt.Sprintf("%.0f", n)
		}
	}
	return ""
}
