package oauth

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"nexroute/internal/storage"
)

func TestProviderRegistryCoverage(t *testing.T) {
	required := []string{
		"claude", "codex", "antigravity", "gemini-cli", "cline", "clinepass",
		"gitlab", "iflow", "jetbrains", "kimchi", "xai", "trae", "windsurf",
		"zed", "aws-quick", "xiaomi-mimo", "github", "freepi", "kimi",
		"kilocode", "codebuddy-cn", "codebuddy-intl", "qoder", "qoder-cn",
		"grok-cli", "muse", "nous", "glm", "zcode", "minimax-code",
		"minimax-code-global", "kiro", "cursor",
	}
	for _, p := range required {
		if _, ok := GetProviderSpec(p); !ok {
			t.Fatalf("missing provider spec for %q", p)
		}
	}
	if got := NormalizeProviderName("kimi-coding"); got != "kimi" {
		t.Fatalf("expected kimi-coding -> kimi, got %q", got)
	}
}

func TestGenerateAuthDataFlows(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		provider    string
		redirectURI string
		wantHost    string
	}{
		{"claude", "http://localhost:8080/callback", "claude.ai"},
		{"codex", "http://localhost:1455/auth/callback", "auth.openai.com"},
		{"gitlab", "http://localhost:8080/callback", "gitlab.com"},
		{"zed", "http://127.0.0.1:58443", "zed.dev"},
	}
	for _, tc := range cases {
		data, err := GenerateAuthData(ctx, tc.provider, tc.redirectURI, map[string]string{"clientId": "test-cid"})
		if err != nil {
			t.Fatalf("GenerateAuthData(%s) failed: %v", tc.provider, err)
		}
		if !strings.Contains(data.AuthURL, tc.wantHost) {
			t.Fatalf("GenerateAuthData(%s) url = %q, expected host %q", tc.provider, data.AuthURL, tc.wantHost)
		}
	}
}

func TestXiaomiMimoECDHDecryptRoundtrip(t *testing.T) {
	kp, err := GenerateXiaomiMimoKeyPair()
	if err != nil {
		t.Fatalf("GenerateXiaomiMimoKeyPair: %v", err)
	}
	pubAny, err := x509.ParsePKIXPublicKey(mustB64(t, kp.PublicKeySPKIB64))
	if err != nil {
		t.Fatalf("ParsePKIXPublicKey: %v", err)
	}
	clientPub, ok := pubAny.(*ecdh.PublicKey)
	if !ok {
		t.Fatalf("expected *ecdh.PublicKey, got %T", pubAny)
	}

	ephPriv, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	shared, err := ephPriv.ECDH(clientPub)
	if err != nil {
		t.Fatal(err)
	}
	key := sha256.Sum256(shared)
	block, err := aes.NewCipher(key[:])
	if err != nil {
		t.Fatal(err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}
	nonce := make([]byte, 12)
	_, _ = rand.Read(nonce)
	plain, _ := json.Marshal(map[string]string{
		"uid": "u12345",
		"sk":  "sk-mimo-secret-value",
		"url": "https://api.xiaomimimo.com/v1",
	})
	ct := gcm.Seal(nil, nonce, plain, nil)

	wire := make([]byte, 0, 12+32+len(ct))
	wire = append(wire, nonce...)
	wire = append(wire, ephPriv.PublicKey().Bytes()...)
	wire = append(wire, ct...)

	uid, sk, baseURL, err := DecryptXiaomiMimoCallback(kp.PrivateKeyBytes, base64.StdEncoding.EncodeToString(wire))
	if err != nil {
		t.Fatalf("DecryptXiaomiMimoCallback: %v", err)
	}
	if uid != "u12345" || sk != "sk-mimo-secret-value" || baseURL != "https://api.xiaomimimo.com/v1" {
		t.Fatalf("unexpected decrypted payload: uid=%q sk=%q url=%q", uid, sk, baseURL)
	}
}

func TestZedNativeAuthDecryptRoundtrip(t *testing.T) {
	auth, err := createZedNativeAuthData(58443, "sys-abc")
	if err != nil {
		t.Fatalf("createZedNativeAuthData: %v", err)
	}
	// Extract public key from authUrl and encrypt a synthetic access token with RSA-OAEP SHA256.
	if !strings.Contains(auth.AuthURL, "native_app_public_key=") {
		t.Fatalf("unexpected authUrl: %s", auth.AuthURL)
	}
	rawPubPart := strings.Split(strings.Split(auth.AuthURL, "native_app_public_key=")[1], "&")[0]
	rawPubPart = strings.ReplaceAll(rawPubPart, "%3D", "=")
	pubBytes, err := base64.URLEncoding.DecodeString(rawPubPart)
	if err != nil {
		t.Fatalf("decode zed public key: %v", err)
	}
	pubKey, err := x509.ParsePKCS1PublicKey(pubBytes)
	if err != nil {
		t.Fatalf("ParsePKCS1PublicKey: %v", err)
	}
	secret := "zed-token-0123456789abcdef"
	enc, err := rsa.EncryptOAEP(sha256.New(), rand.Reader, pubKey, []byte(secret), nil)
	if err != nil {
		t.Fatalf("EncryptOAEP: %v", err)
	}
	encB64 := base64.RawURLEncoding.EncodeToString(enc)
	uid, parsedEnc, err := ParseZedCallbackPayload("http://127.0.0.1:58443/?user_id=usr_9&access_token=" + encB64)
	if err != nil {
		t.Fatalf("ParseZedCallbackPayload: %v", err)
	}
	if uid != "usr_9" {
		t.Fatalf("expected user_id usr_9, got %q", uid)
	}
	gotSecret, err := DecryptZedAccessToken(parsedEnc, auth.PrivateKeyVerifier)
	if err != nil {
		t.Fatalf("DecryptZedAccessToken: %v", err)
	}
	if gotSecret != secret {
		t.Fatalf("expected %q, got %q", secret, gotSecret)
	}
}

func TestNormalizeKiroExternalIdpValidation(t *testing.T) {
	valid := `{"auth_method":"external_idp","access_token":"at_1","refresh_token":"rt_1","client_id":"cid_1","token_endpoint":"https://login.microsoftonline.com/common/oauth2/v2.0/token","profile_arn":"arn:aws:codewhisperer:us-east-1:123:profile/abc","scopes":"openid profile"}`
	res, err := NormalizeKiroExternalIdp(valid)
	if err != nil {
		t.Fatalf("valid JSON rejected: %v", err)
	}
	if res.AccessToken != "at_1" || res.ProviderSpecificData["authMethod"] != "external_idp" {
		t.Fatalf("unexpected token result: %+v", res)
	}

	invalidHost := `{"auth_method":"external_idp","access_token":"at_1","refresh_token":"rt_1","client_id":"cid_1","token_endpoint":"https://evil.example.com/token","profile_arn":"arn:aws:codewhisperer:us-east-1:123:profile/abc"}`
	if _, err := NormalizeKiroExternalIdp(invalidHost); err == nil {
		t.Fatal("expected non-Microsoft token_endpoint to be rejected")
	}
}

type rewriteTransport struct {
	base http.RoundTripper
	fn   func(*http.Request) (*http.Response, error)
}

func (rt rewriteTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return rt.fn(r)
}

func TestDPoPKeyAndSignProofVerify(t *testing.T) {
	key, err := GenerateDPoPKey()
	if err != nil {
		t.Fatalf("GenerateDPoPKey: %v", err)
	}
	if _, ok := IsDPoPPrivateJWK(key); !ok {
		t.Fatal("expected IsDPoPPrivateJWK=true")
	}
	target := "https://oauth2.googleapis.com/token"
	proof, err := SignDPoPProof(key, target, "jti-123", 1700000000, "nonce-abc")
	if err != nil {
		t.Fatalf("SignDPoPProof: %v", err)
	}
	parts := strings.Split(proof, ".")
	if len(parts) != 3 {
		t.Fatalf("expected 3 JWT parts, got %d", len(parts))
	}
	hdrRaw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		t.Fatal(err)
	}
	var hdr map[string]any
	if err := json.Unmarshal(hdrRaw, &hdr); err != nil {
		t.Fatal(err)
	}
	if hdr["typ"] != "dpop+jwt" || hdr["alg"] != "ES256" {
		t.Fatalf("unexpected DPoP header: %+v", hdr)
	}
	payRaw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		t.Fatal(err)
	}
	var pay map[string]any
	if err := json.Unmarshal(payRaw, &pay); err != nil {
		t.Fatal(err)
	}
	if pay["htu"] != target || pay["htm"] != "POST" || pay["nonce"] != "nonce-abc" {
		t.Fatalf("unexpected DPoP payload: %+v", pay)
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || len(sig) != 64 {
		t.Fatalf("expected 64-byte raw ES256 signature, got len=%d err=%v", len(sig), err)
	}
	xb, _ := base64.RawURLEncoding.DecodeString(key.X)
	yb, _ := base64.RawURLEncoding.DecodeString(key.Y)
	pub := &ecdsa.PublicKey{
		Curve: elliptic.P256(),
		X:     new(big.Int).SetBytes(xb),
		Y:     new(big.Int).SetBytes(yb),
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	r := new(big.Int).SetBytes(sig[:32])
	s := new(big.Int).SetBytes(sig[32:])
	if !ecdsa.Verify(pub, digest[:], r, s) {
		t.Fatal("ECDSA signature verification failed")
	}
}

func TestGoogleAIPlanAuthDataAndDPoPRefresh(t *testing.T) {
	ad, err := GenerateAuthData(context.Background(), "google-ai-plan", "http://localhost:8080/callback", nil)
	if err != nil {
		t.Fatalf("GenerateAuthData(google-ai-plan): %v", err)
	}
	if !strings.Contains(ad.AuthURL, "accounts.google.com/o/oauth2/v2/auth") || !strings.Contains(ad.AuthURL, "code_challenge=") {
		t.Fatalf("unexpected google-ai-plan authUrl: %s", ad.AuthURL)
	}

	key, err := GenerateDPoPKey()
	if err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		if r.Header.Get("DPoP") == "" {
			t.Error("expected DPoP header on token refresh")
		}
		if n == 1 {
			w.Header().Set("DPoP-Nonce", "fresh-nonce-1")
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"use_dpop_nonce"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"access_token":"gaip-new-at","refresh_token":"gaip-new-rt","expires_in":3600}`))
	}))
	defer srv.Close()

	origTransport := http.DefaultTransport
	http.DefaultTransport = rewriteTransport{
		base: origTransport,
		fn: func(req *http.Request) (*http.Response, error) {
			clone := req.Clone(req.Context())
			clone.URL.Scheme = "http"
			clone.URL.Host = strings.TrimPrefix(srv.URL, "http://")
			return origTransport.RoundTrip(clone)
		},
	}
	t.Cleanup(func() { http.DefaultTransport = origTransport })

	spec, _ := GetProviderSpec("google-ai-plan")
	res, err := RefreshGoogleAIPlanToken(context.Background(), spec, "rt-init", map[string]any{
		"dpopJwk": key,
	})
	if err != nil {
		t.Fatalf("RefreshGoogleAIPlanToken: %v", err)
	}
	if res.AccessToken != "gaip-new-at" || calls.Load() != 2 {
		t.Fatalf("unexpected refresh result=%+v calls=%d", res, calls.Load())
	}
}

func TestRefreshDedupAndProviderRefreshers(t *testing.T) {
	var hits atomic.Int32
	origTransport := http.DefaultTransport
	http.DefaultTransport = rewriteTransport{
		base: origTransport,
		fn: func(req *http.Request) (*http.Response, error) {
			hits.Add(1)
			body := `{"access_token":"refreshed-at","refresh_token":"refreshed-rt","expires_in":3600}`
			if strings.Contains(req.URL.Host, "copilot.tencent.com") || strings.Contains(req.URL.Host, "codebuddy") {
				body = `{"code":0,"data":{"accessToken":"cb-at","refreshToken":"cb-rt","expiresIn":3600}}`
			}
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(strings.NewReader(body)),
				Request:    req,
			}, nil
		},
	}
	t.Cleanup(func() { http.DefaultTransport = origTransport })

	conn := storage.ProviderConnection{
		ID:           "conn-dedup-" + time.Now().Format("150405.000"),
		Provider:     "codex",
		RefreshToken: "rt-codex",
	}
	res1, err := RefreshConnectionToken(context.Background(), conn)
	if err != nil || res1.AccessToken != "refreshed-at" {
		t.Fatalf("codex refresh failed: res=%+v err=%v", res1, err)
	}
	// Second call within 30s should hit dedup cache without another HTTP request.
	res2, err := RefreshConnectionToken(context.Background(), conn)
	if err != nil || res2.AccessToken != "refreshed-at" {
		t.Fatalf("dedup refresh failed: res=%+v err=%v", res2, err)
	}
	if hits.Load() != 1 {
		t.Fatalf("expected dedupRefresh to make 1 HTTP call, got %d", hits.Load())
	}

	cbConn := storage.ProviderConnection{
		ID:           "conn-cb-" + time.Now().Format("150405.000"),
		Provider:     "codebuddy-cn",
		RefreshToken: "rt-cb",
	}
	cbRes, err := RefreshConnectionToken(context.Background(), cbConn)
	if err != nil || cbRes.AccessToken != "cb-at" {
		t.Fatalf("codebuddy-cn refresh failed: res=%+v err=%v", cbRes, err)
	}

	ocConn := storage.ProviderConnection{
		ID:           "conn-oc-" + time.Now().Format("150405.000"),
		Provider:     "opencode-go",
		RefreshToken: "rt-oc",
	}
	ocRes, err := RefreshConnectionToken(context.Background(), ocConn)
	if err != nil || ocRes.AccessToken != "refreshed-at" {
		t.Fatalf("opencode-go refresh failed: res=%+v err=%v", ocRes, err)
	}
}

func mustB64(t *testing.T, s string) []byte {
	t.Helper()
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestChatGPTAndAntigravityOAuthSpec(t *testing.T) {
	if got := NormalizeProviderName("cgt"); got != "chatgpt" {
		t.Fatalf("expected cgt -> chatgpt, got %q", got)
	}
	spec, ok := GetProviderSpec("chatgpt")
	if !ok || spec.FixedPort != 1456 || spec.CallbackPath != "/auth/callback" {
		t.Fatalf("unexpected chatgpt spec: ok=%v %+v", ok, spec)
	}
	ag, ok := GetProviderSpec("antigravity")
	if !ok || !strings.Contains(ag.Scope, "https://www.googleapis.com/auth/aicode") {
		t.Fatalf("expected antigravity aicode scope, got ok=%v scope=%q", ok, ag.Scope)
	}
}
