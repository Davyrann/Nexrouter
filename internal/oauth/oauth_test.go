package oauth

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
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

func mustB64(t *testing.T, s string) []byte {
	t.Helper()
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
