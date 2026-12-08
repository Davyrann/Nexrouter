package oauth

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	FlowAuthorizationCode     = "authorization_code"
	FlowAuthorizationCodePKCE = "authorization_code_pkce"
	FlowDeviceCode            = "device_code"
	FlowBrowserToken          = "browser_token"
	FlowImportToken           = "import_token"
)

type AuthData struct {
	AuthURL       string `json:"authUrl"`
	AuthorizeURL  string `json:"authorizeUrl,omitempty"`
	State         string `json:"state"`
	CodeVerifier  string `json:"codeVerifier"`
	CodeChallenge string `json:"codeChallenge"`
	RedirectURI   string `json:"redirectUri"`
	FlowType      string `json:"flowType"`
	FixedPort     int    `json:"fixedPort,omitempty"`
	CallbackPath  string `json:"callbackPath"`
	SystemID      string `json:"systemId,omitempty"`
}

type DeviceCodeData struct {
	DeviceCode              string         `json:"device_code"`
	UserCode                string         `json:"user_code"`
	VerificationURI         string         `json:"verification_uri"`
	VerificationURIComplete string         `json:"verification_uri_complete,omitempty"`
	ExpiresIn               int            `json:"expires_in"`
	Interval                int            `json:"interval"`
	CodeVerifier            string         `json:"codeVerifier,omitempty"`
	ExtraData               map[string]any `json:"extraData,omitempty"`
}

type TokenResult struct {
	AccessToken          string         `json:"accessToken"`
	RefreshToken         string         `json:"refreshToken,omitempty"`
	IDToken              string         `json:"idToken,omitempty"`
	APIKey               string         `json:"apiKey,omitempty"`
	ExpiresIn            int            `json:"expiresIn,omitempty"`
	ExpiresAt            string         `json:"expiresAt,omitempty"`
	Scope                string         `json:"scope,omitempty"`
	Email                string         `json:"email,omitempty"`
	Name                 string         `json:"name,omitempty"`
	DisplayName          string         `json:"displayName,omitempty"`
	ProjectID            string         `json:"projectId,omitempty"`
	AuthType             string         `json:"authType,omitempty"`
	ProviderSpecificData map[string]any `json:"providerSpecificData,omitempty"`
}

type PollResult struct {
	Success          bool         `json:"success"`
	Pending          bool         `json:"pending,omitempty"`
	RetryAfter       int          `json:"retryAfter,omitempty"`
	Fatal            bool         `json:"fatal,omitempty"`
	Error            string       `json:"error,omitempty"`
	ErrorDescription string       `json:"errorDescription,omitempty"`
	Tokens           *TokenResult `json:"tokens,omitempty"`
}

func GeneratePKCE(verifierBytes int) (codeVerifier, codeChallenge, state string, err error) {
	if verifierBytes <= 0 {
		verifierBytes = 32
	}
	vBuf := make([]byte, verifierBytes)
	if _, err = rand.Read(vBuf); err != nil {
		return "", "", "", err
	}
	sBuf := make([]byte, 16)
	if _, err = rand.Read(sBuf); err != nil {
		return "", "", "", err
	}
	codeVerifier = base64.RawURLEncoding.EncodeToString(vBuf)
	sum := sha256.Sum256([]byte(codeVerifier))
	codeChallenge = base64.RawURLEncoding.EncodeToString(sum[:])
	state = base64.RawURLEncoding.EncodeToString(sBuf)
	return codeVerifier, codeChallenge, state, nil
}

func RandomHex(nBytes int) string {
	buf := make([]byte, nBytes)
	_, _ = rand.Read(buf)
	const hexdigits = "0123456789abcdef"
	out := make([]byte, nBytes*2)
	for i, b := range buf {
		out[i*2] = hexdigits[b>>4]
		out[i*2+1] = hexdigits[b&0x0f]
	}
	return string(out)
}

func RandomUUID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func DecodeJWTPayload(jwt string) map[string]any {
	jwt = strings.TrimSpace(jwt)
	if jwt == "" {
		return nil
	}
	parts := strings.Split(jwt, ".")
	if len(parts) < 2 {
		return nil
	}
	b, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	if err != nil {
		return nil
	}
	var out map[string]any
	if err := json.Unmarshal(b, &out); err != nil {
		return nil
	}
	return out
}

func ExtractCodexAccountInfo(token string) (email, chatgptAccountID, chatgptPlanType string) {
	payload := DecodeJWTPayload(token)
	if payload == nil {
		return "", "", ""
	}
	email = strVal(payload["email"])
	if auth, ok := payload["https://api.openai.com/auth"].(map[string]any); ok {
		chatgptAccountID = strVal(auth["chatgpt_account_id"])
		chatgptPlanType = strVal(auth["chatgpt_plan_type"])
	}
	if chatgptAccountID == "" {
		chatgptAccountID = strVal(payload["account_id"])
	}
	if chatgptPlanType == "" {
		chatgptPlanType = strVal(payload["plan_type"])
	}
	return email, chatgptAccountID, chatgptPlanType
}

func ExtractEmailFromJWT(token string) string {
	payload := DecodeJWTPayload(token)
	if payload == nil {
		return ""
	}
	for _, k := range []string{"email", "preferred_username", "upn", "sub"} {
		if s := strVal(payload[k]); s != "" {
			return s
		}
	}
	return ""
}

func strVal(v any) string {
	if s, ok := v.(string); ok {
		return strings.TrimSpace(s)
	}
	return ""
}

func intVal(v any) int {
	switch x := v.(type) {
	case float64:
		return int(x)
	case int:
		return x
	case int64:
		return int(x)
	case json.Number:
		n, _ := x.Int64()
		return int(n)
	}
	return 0
}

func httpClient(timeout time.Duration) *http.Client {
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	return &http.Client{Timeout: timeout}
}

func doJSONRequest(ctx context.Context, method, rawURL string, headers map[string]string, body any, timeout time.Duration) (int, map[string]any, string, error) {
	var bodyReader io.Reader
	if body != nil {
		switch b := body.(type) {
		case string:
			bodyReader = strings.NewReader(b)
		case []byte:
			bodyReader = bytes.NewReader(b)
		default:
			raw, err := json.Marshal(body)
			if err != nil {
				return 0, nil, "", err
			}
			bodyReader = bytes.NewReader(raw)
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, rawURL, bodyReader)
	if err != nil {
		return 0, nil, "", err
	}
	if body != nil && headers["Content-Type"] == "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if headers["Accept"] == "" {
		req.Header.Set("Accept", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := httpClient(timeout).Do(req)
	if err != nil {
		return 0, nil, "", err
	}
	defer resp.Body.Close()
	rawBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
	rawText := string(rawBytes)
	var parsed map[string]any
	_ = json.Unmarshal(rawBytes, &parsed)
	return resp.StatusCode, parsed, rawText, nil
}

func doFormPost(ctx context.Context, rawURL string, headers map[string]string, form url.Values, timeout time.Duration) (int, map[string]any, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, rawURL, strings.NewReader(form.Encode()))
	if err != nil {
		return 0, nil, "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := httpClient(timeout).Do(req)
	if err != nil {
		return 0, nil, "", err
	}
	defer resp.Body.Close()
	rawBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
	rawText := string(rawBytes)
	var parsed map[string]any
	_ = json.Unmarshal(rawBytes, &parsed)
	return resp.StatusCode, parsed, rawText, nil
}
