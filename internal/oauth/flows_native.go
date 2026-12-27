package oauth

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

var awsRegionRe = regexp.MustCompile(`^[a-z]{2}-[a-z]+-\d{1,2}$`)

func ValidateAWSRegion(region string) (string, error) {
	r := strings.TrimSpace(region)
	if r == "" {
		r = "us-east-1"
	}
	if !awsRegionRe.MatchString(r) {
		return "", fmt.Errorf("invalid AWS region: %q", region)
	}
	return r, nil
}

// ---------- Zed (RSA-2048 native app flow) ----------

type zedNativeAuth struct {
	AuthURL            string
	PrivateKeyVerifier string
	NativeAppPort      int
	SystemID           string
}

const zedPrivateKeyPrefix = "zed-rsa-pkcs1:"

func createZedNativeAuthData(nativeAppPort int, systemID string) (*zedNativeAuth, error) {
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, err
	}
	pubDER := x509.MarshalPKCS1PublicKey(&priv.PublicKey)
	pubStr := base64.URLEncoding.EncodeToString(pubDER) // padded base64url expected by zed.dev

	privDER := x509.MarshalPKCS1PrivateKey(priv)
	privPEM := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: privDER})
	verifier := zedPrivateKeyPrefix + base64.RawURLEncoding.EncodeToString(privPEM)

	if nativeAppPort <= 0 {
		nativeAppPort = 58443
	}
	if strings.TrimSpace(systemID) == "" {
		systemID = RandomUUID()
	}

	u, _ := url.Parse("https://zed.dev/native_app_signin")
	q := u.Query()
	q.Set("native_app_port", fmt.Sprintf("%d", nativeAppPort))
	q.Set("native_app_public_key", pubStr)
	q.Set("system_id", systemID)
	u.RawQuery = q.Encode()

	return &zedNativeAuth{
		AuthURL:            u.String(),
		PrivateKeyVerifier: verifier,
		NativeAppPort:      nativeAppPort,
		SystemID:           systemID,
	}, nil
}

func ParseZedCallbackPayload(raw string) (userID, encryptedToken string, err error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", "", errors.New("missing Zed callback URL")
	}
	var obj map[string]any
	if json.Unmarshal([]byte(trimmed), &obj) == nil && obj != nil {
		userID = firstNonEmpty(strVal(obj["user_id"]), strVal(obj["userId"]))
		encryptedToken = firstNonEmpty(strVal(obj["access_token"]), strVal(obj["accessToken"]), strVal(obj["token"]))
	} else {
		var u *url.URL
		if parsed, pErr := url.Parse(trimmed); pErr == nil && (parsed.RawQuery != "" || parsed.Scheme != "") {
			u = parsed
		} else {
			query := strings.TrimPrefix(trimmed, "?")
			if idx := strings.Index(query, "?"); idx >= 0 {
				query = query[idx+1:]
			}
			u, _ = url.Parse("http://127.0.0.1/?" + query)
		}
		if u != nil {
			q := u.Query()
			userID = firstNonEmpty(q.Get("user_id"), q.Get("userId"))
			encryptedToken = firstNonEmpty(q.Get("access_token"), q.Get("accessToken"), q.Get("token"))
		}
	}
	if userID == "" || encryptedToken == "" {
		return "", "", errors.New("Zed callback must include user_id and access_token")
	}
	return userID, encryptedToken, nil
}

func DecryptZedAccessToken(encryptedB64URL, verifier string) (string, error) {
	if !strings.HasPrefix(verifier, zedPrivateKeyPrefix) {
		return "", errors.New("missing Zed private key verifier; restart the login flow")
	}
	pemBytes, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(strings.TrimPrefix(verifier, zedPrivateKeyPrefix), "="))
	if err != nil {
		return "", fmt.Errorf("invalid Zed private key verifier: %w", err)
	}
	block, _ := pem.Decode(pemBytes)
	if block == nil {
		return "", errors.New("invalid Zed PEM private key")
	}
	priv, err := x509.ParsePKCS1PrivateKey(block.Bytes)
	if err != nil {
		return "", err
	}
	cipherBytes, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(strings.TrimSpace(encryptedB64URL), "="))
	if err != nil {
		return "", fmt.Errorf("invalid encrypted Zed token: %w", err)
	}

	plain, oaepErr := rsa.DecryptOAEP(sha256.New(), rand.Reader, priv, cipherBytes, nil)
	if oaepErr == nil {
		return string(plain), nil
	}
	plainPKCS1, pkcsErr := rsa.DecryptPKCS1v15(rand.Reader, priv, cipherBytes)
	if pkcsErr != nil {
		return "", fmt.Errorf("failed to decrypt Zed access token: %v", oaepErr)
	}
	txt := string(plainPKCS1)
	if len(txt) < 16 || !isPrintableASCII(txt) {
		return "", fmt.Errorf("failed to decrypt Zed access token: %v", oaepErr)
	}
	return txt, nil
}

func isPrintableASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c != '\r' && c != '\n' && c != '\t' && (c < 0x20 || c > 0x7e) {
			return false
		}
	}
	return true
}

func exchangeZed(ctx context.Context, rawCallback, verifier, systemID string) (*TokenResult, error) {
	userID, encToken, err := ParseZedCallbackPayload(rawCallback)
	if err != nil {
		return nil, err
	}
	accessToken, err := DecryptZedAccessToken(encToken, verifier)
	if err != nil {
		return nil, err
	}
	return buildZedTokenResult(ctx, userID, accessToken, systemID), nil
}

func buildZedTokenResult(ctx context.Context, userID, accessToken, systemID string) *TokenResult {
	userInfo := FetchZedUser(ctx, userID, accessToken, systemID)
	email := strVal(userInfo["email"])
	name := firstNonEmpty(strVal(userInfo["name"]), strVal(userInfo["display_name"]), userID)
	orgID := extractZedOrgID(userInfo)
	return &TokenResult{
		AccessToken: accessToken,
		Email:       email,
		DisplayName: name,
		ProviderSpecificData: map[string]any{
			"authMethod":     "oauth",
			"userId":         userID,
			"systemId":       systemID,
			"organizationId": orgID,
		},
	}
}

func FetchZedUser(ctx context.Context, userID, accessToken, systemID string) map[string]any {
	headers := map[string]string{
		"Authorization": strings.TrimSpace(userID) + " " + strings.TrimSpace(accessToken),
	}
	if strings.TrimSpace(systemID) != "" {
		headers["x-zed-system-id"] = strings.TrimSpace(systemID)
	}
	status, data, _, err := doJSONRequest(ctx, http.MethodGet, "https://cloud.zed.dev/client/users/me", headers, nil, 15*time.Second)
	if err != nil || status < 200 || status >= 300 || data == nil {
		return nil
	}
	return data
}

func extractZedOrgID(userInfo map[string]any) string {
	if userInfo == nil {
		return ""
	}
	for _, k := range []string{"default_organization_id", "defaultOrganizationId"} {
		if s := strVal(userInfo[k]); s != "" {
			return s
		}
	}
	if orgs, ok := userInfo["organizations"].([]any); ok && len(orgs) > 0 {
		for _, item := range orgs {
			if m, ok := item.(map[string]any); ok {
				if p, _ := m["is_personal"].(bool); p && strVal(m["id"]) != "" {
					return strVal(m["id"])
				}
			}
		}
		if m, ok := orgs[0].(map[string]any); ok {
			return strVal(m["id"])
		}
	}
	return ""
}

// ImportZedCredentials normalizes a manual or local Zed import and fetches user metadata.
func ImportZedCredentials(ctx context.Context, userID, accessToken, systemID string) (*TokenResult, error) {
	userID = strings.TrimSpace(userID)
	accessToken = strings.TrimSpace(accessToken)
	if userID == "" || accessToken == "" {
		return nil, errors.New("userId and accessToken are required")
	}
	res := buildZedTokenResult(ctx, userID, accessToken, strings.TrimSpace(systemID))
	res.ProviderSpecificData["authMethod"] = "imported"
	return res, nil
}

// ReadZedSystemID reads Zed's local system_id from its kv_store SQLite database.
func ReadZedSystemID() string {
	home, _ := os.UserHomeDir()
	channels := []string{"0-global", "0-stable", "0-preview"}
	var base string
	switch runtime.GOOS {
	case "darwin":
		base = filepath.Join(home, "Library", "Application Support", "Zed", "db")
	case "windows":
		local := os.Getenv("LOCALAPPDATA")
		if local == "" {
			local = filepath.Join(home, "AppData", "Local")
		}
		base = filepath.Join(local, "Zed", "db")
	default:
		xdg := os.Getenv("XDG_DATA_HOME")
		if xdg == "" {
			xdg = filepath.Join(home, ".local", "share")
		}
		base = filepath.Join(xdg, "zed", "db")
	}
	for _, ch := range channels {
		p := filepath.Join(base, ch, "db.sqlite")
		if _, err := os.Stat(p); err != nil {
			continue
		}
		db, err := sql.Open("sqlite", p+"?mode=ro")
		if err != nil {
			continue
		}
		var val string
		err = db.QueryRow("SELECT value FROM kv_store WHERE key = 'system_id' LIMIT 1").Scan(&val)
		_ = db.Close()
		if err == nil && strings.TrimSpace(val) != "" {
			return strings.TrimSpace(val)
		}
	}
	return ""
}

// AutoImportZed attempts to read Zed credentials from the local OS credential store.
func AutoImportZed(ctx context.Context) (*TokenResult, error) {
	sysID := ReadZedSystemID()
	target := "https://zed.dev"

	home, _ := os.UserHomeDir()
	var settingsPath string
	switch runtime.GOOS {
	case "darwin":
		settingsPath = filepath.Join(home, "Library", "Application Support", "Zed", "settings.json")
	case "windows":
		local := os.Getenv("LOCALAPPDATA")
		if local == "" {
			local = filepath.Join(home, "AppData", "Local")
		}
		settingsPath = filepath.Join(local, "Zed", "settings.json")
	default:
		xdg := os.Getenv("XDG_CONFIG_HOME")
		if xdg == "" {
			xdg = filepath.Join(home, ".config")
		}
		settingsPath = filepath.Join(xdg, "zed", "settings.json")
	}
	if raw, err := os.ReadFile(settingsPath); err == nil {
		var s map[string]any
		if json.Unmarshal(raw, &s) == nil {
			if u := firstNonEmpty(strVal(s["credentials_url"]), strVal(s["server_url"])); u != "" {
				target = strings.TrimRight(u, "/")
			}
		}
	}

	var userID, accessToken string
	switch runtime.GOOS {
	case "windows":
		// Read Generic Credential via Win32 CredReadW through PowerShell without exposing secrets on disk.
		psScript := fmt.Sprintf(`
Add-Type -TypeDefinition @"
using System;
using System.Runtime.InteropServices;
public class Cred {
  [StructLayout(LayoutKind.Sequential, CharSet = CharSet.Unicode)]
  public struct CREDENTIAL {
    public int Flags; public int Type; public string TargetName; public string Comment;
    public long LastWritten; public int CredentialBlobSize; public IntPtr CredentialBlob;
    public int Persist; public int AttributeCount; public IntPtr Attributes;
    public string TargetAlias; public string UserName;
  }
  [DllImport("advapi32.dll", SetLastError = true, CharSet = CharSet.Unicode)]
  public static extern bool CredRead(string target, int type, int reservedFlag, out IntPtr credentialPtr);
  [DllImport("advapi32.dll", SetLastError = true)]
  public static extern bool CredFree(IntPtr cred);
  public static string Read(string target) {
    IntPtr ptr;
    if (!CredRead(target, 1, 0, out ptr)) return "";
    try {
      var c = Marshal.PtrToStructure<CREDENTIAL>(ptr);
      var bytes = new byte[c.CredentialBlobSize];
      Marshal.Copy(c.CredentialBlob, bytes, 0, c.CredentialBlobSize);
      var pass = System.Text.Encoding.Unicode.GetString(bytes);
      return c.UserName + "\n" + pass;
    } finally { CredFree(ptr); }
  }
}
"@
[Cred]::Read("%s")`, target)
		if out, err := exec.CommandContext(ctx, "powershell", "-NoProfile", "-Command", psScript).Output(); err == nil {
			parts := strings.SplitN(strings.TrimSpace(string(out)), "\n", 2)
			if len(parts) == 2 {
				userID = strings.TrimSpace(parts[0])
				accessToken = strings.TrimSpace(parts[1])
			}
		}
	case "darwin":
		out, err := exec.CommandContext(ctx, "security", "find-generic-password", "-s", target, "-w").Output()
		if err == nil {
			accessToken = strings.TrimSpace(string(out))
		}
		metaOut, err := exec.CommandContext(ctx, "security", "find-generic-password", "-s", target).Output()
		if err == nil {
			for _, line := range strings.Split(string(metaOut), "\n") {
				if strings.Contains(line, `"acct"`) {
					if idx := strings.Index(line, `="`); idx >= 0 {
						rest := line[idx+2:]
						if end := strings.Index(rest, `"`); end >= 0 {
							userID = rest[:end]
						}
					}
				}
			}
		}
	default:
		out, err := exec.CommandContext(ctx, "secret-tool", "lookup", "url", target, "label", "zed-github-account").Output()
		if err == nil {
			accessToken = strings.TrimSpace(string(out))
		}
	}

	if userID == "" || accessToken == "" {
		return nil, errors.New("Zed local credentials were not found; sign in via Browser Login or paste User ID + Access Token manually")
	}
	res := buildZedTokenResult(ctx, userID, accessToken, sysID)
	res.ProviderSpecificData["authMethod"] = "auto-import"
	return res, nil
}

// ---------- Kiro (AWS SSO OIDC / Social / API Key / CLIProxyAPI) ----------

var kiroConfig = struct {
	ClientName string
	ClientType string
	Scopes     []string
	GrantTypes []string
	IssuerURL  string
	StartURL   string
	AuthSvc    string
}{
	ClientName: "Kiro IDE",
	ClientType: "public",
	Scopes: []string{
		"codewhisperer:completions",
		"codewhisperer:analysis",
		"codewhisperer:conversations",
		"codewhisperer:transformations",
		"codewhisperer:taskassist",
	},
	GrantTypes: []string{"authorization_code", "refresh_token", "urn:ietf:params:oauth:grant-type:device_code"},
	IssuerURL:  "https://identitycenter.amazonaws.com/ssoins-722374e8c3c8e6c6",
	StartURL:   "https://view.awsapps.com/start",
	AuthSvc:    "https://prod.us-east-1.auth.desktop.kiro.dev",
}

func requestKiroDeviceCode(ctx context.Context, opts map[string]string) (*DeviceCodeData, error) {
	region, err := ValidateAWSRegion(opts["region"])
	if err != nil {
		return nil, err
	}
	startURL := firstNonEmpty(opts["startUrl"], kiroConfig.StartURL)
	authMethod := "builder-id"
	if opts["authMethod"] == "idc" {
		authMethod = "idc"
	}

	regStatus, regData, regRaw, err := doJSONRequest(ctx, http.MethodPost, fmt.Sprintf("https://oidc.%s.amazonaws.com/client/register", region), nil, map[string]any{
		"clientName": kiroConfig.ClientName,
		"clientType": kiroConfig.ClientType,
		"scopes":     kiroConfig.Scopes,
		"grantTypes": kiroConfig.GrantTypes,
		"issuerUrl":  kiroConfig.IssuerURL,
	}, 20*time.Second)
	if err != nil {
		return nil, err
	}
	if regStatus < 200 || regStatus >= 300 || strVal(regData["clientId"]) == "" {
		return nil, fmt.Errorf("Kiro OIDC registration failed (%d): %s", regStatus, regRaw)
	}
	clientID := strVal(regData["clientId"])
	clientSecret := strVal(regData["clientSecret"])

	devStatus, devData, devRaw, err := doJSONRequest(ctx, http.MethodPost, fmt.Sprintf("https://oidc.%s.amazonaws.com/device_authorization", region), nil, map[string]any{
		"clientId":     clientID,
		"clientSecret": clientSecret,
		"startUrl":     startURL,
	}, 20*time.Second)
	if err != nil {
		return nil, err
	}
	if devStatus < 200 || devStatus >= 300 || strVal(devData["deviceCode"]) == "" {
		return nil, fmt.Errorf("Kiro device authorization failed (%d): %s", devStatus, devRaw)
	}

	return &DeviceCodeData{
		DeviceCode:              strVal(devData["deviceCode"]),
		UserCode:                strVal(devData["userCode"]),
		VerificationURI:         strVal(devData["verificationUri"]),
		VerificationURIComplete: strVal(devData["verificationUriComplete"]),
		ExpiresIn:               firstPositive(intVal(devData["expiresIn"]), 600),
		Interval:                firstPositive(intVal(devData["interval"]), 5),
		ExtraData: map[string]any{
			"_clientId":     clientID,
			"_clientSecret": clientSecret,
			"_region":       region,
			"_authMethod":   authMethod,
			"_startUrl":     startURL,
		},
	}, nil
}

func pollKiroToken(ctx context.Context, deviceCode string, extra map[string]any) (*PollResult, error) {
	region, err := ValidateAWSRegion(strVal(extra["_region"]))
	if err != nil {
		return nil, err
	}
	status, data, raw, err := doJSONRequest(ctx, http.MethodPost, fmt.Sprintf("https://oidc.%s.amazonaws.com/token", region), nil, map[string]any{
		"clientId":     strVal(extra["_clientId"]),
		"clientSecret": strVal(extra["_clientSecret"]),
		"deviceCode":   deviceCode,
		"grantType":    "urn:ietf:params:oauth:grant-type:device_code",
	}, 20*time.Second)
	if err != nil {
		return nil, err
	}
	if accessTok := strVal(data["accessToken"]); status >= 200 && status < 300 && accessTok != "" {
		profileArn := FetchKiroProfileArn(ctx, accessTok, region)
		email := ExtractEmailFromJWT(accessTok)
		return &PollResult{
			Success: true,
			Tokens: &TokenResult{
				AccessToken:  accessTok,
				RefreshToken: strVal(data["refreshToken"]),
				ExpiresIn:    firstPositive(intVal(data["expiresIn"]), 3600),
				Email:        email,
				ProviderSpecificData: map[string]any{
					"profileArn":   profileArn,
					"clientId":     strVal(extra["_clientId"]),
					"clientSecret": strVal(extra["_clientSecret"]),
					"region":       region,
					"authMethod":   firstNonEmpty(strVal(extra["_authMethod"]), "builder-id"),
					"startUrl":     firstNonEmpty(strVal(extra["_startUrl"]), kiroConfig.StartURL),
				},
			},
		}, nil
	}

	errCode := strVal(data["error"])
	if errCode == "authorization_pending" || errCode == "slow_down" {
		return &PollResult{Success: false, Pending: true, Error: errCode, ErrorDescription: strVal(data["error_description"])}, nil
	}
	if errCode == "" {
		errCode = raw
	}
	return &PollResult{Success: false, Pending: false, Error: errCode, ErrorDescription: firstNonEmpty(strVal(data["error_description"]), strVal(data["message"]))}, nil
}

func BuildKiroSocialLoginURL(idp, codeChallenge, state string) string {
	provider := "Github"
	if strings.EqualFold(idp, "google") {
		provider = "Google"
	}
	redirectURI := "kiro://kiro.kiroAgent/authenticate-success"
	return fmt.Sprintf("%s/login?idp=%s&redirect_uri=%s&code_challenge=%s&code_challenge_method=S256&state=%s&prompt=select_account",
		kiroConfig.AuthSvc, provider, url.QueryEscape(redirectURI), url.QueryEscape(codeChallenge), url.QueryEscape(state))
}

func ExchangeKiroSocialCode(ctx context.Context, code, codeVerifier string) (*TokenResult, error) {
	redirectURI := "kiro://kiro.kiroAgent/authenticate-success"
	status, data, raw, err := doJSONRequest(ctx, http.MethodPost, kiroConfig.AuthSvc+"/oauth/token", nil, map[string]any{
		"code":          strings.TrimSpace(code),
		"code_verifier": strings.TrimSpace(codeVerifier),
		"redirect_uri":  redirectURI,
	}, 20*time.Second)
	if err != nil {
		return nil, err
	}
	tok := strVal(data["accessToken"])
	if status < 200 || status >= 300 || tok == "" {
		return nil, fmt.Errorf("Kiro social token exchange failed (%d): %s", status, raw)
	}
	profileArn := strVal(data["profileArn"])
	if profileArn == "" {
		profileArn = FetchKiroProfileArn(ctx, tok, "us-east-1")
	}
	return &TokenResult{
		AccessToken:  tok,
		RefreshToken: strVal(data["refreshToken"]),
		ExpiresIn:    firstPositive(intVal(data["expiresIn"]), 3600),
		Email:        ExtractEmailFromJWT(tok),
		ProviderSpecificData: map[string]any{
			"profileArn": profileArn,
			"authMethod": "social",
			"region":     "us-east-1",
		},
	}, nil
}

func refreshKiroToken(ctx context.Context, refreshToken string, psd map[string]any) (*TokenResult, error) {
	if psd != nil {
		if strVal(psd["authMethod"]) == "external_idp" && strVal(psd["tokenEndpoint"]) != "" {
			tokURL, err := validateMicrosoftTokenEndpoint(strVal(psd["tokenEndpoint"]))
			if err != nil {
				return nil, err
			}
			form := url.Values{}
			form.Set("grant_type", "refresh_token")
			form.Set("refresh_token", refreshToken)
			form.Set("client_id", strVal(psd["clientId"]))
			if sc := strVal(psd["scopes"]); sc != "" {
				form.Set("scope", sc)
			}
			status, data, raw, err := doFormPost(ctx, tokURL, nil, form, 20*time.Second)
			if err != nil {
				return nil, err
			}
			tok := strVal(data["access_token"])
			if status < 200 || status >= 300 || tok == "" {
				return nil, fmt.Errorf("Kiro external_idp refresh failed (%d): %s", status, raw)
			}
			return &TokenResult{
				AccessToken:  tok,
				RefreshToken: firstNonEmpty(strVal(data["refresh_token"]), refreshToken),
				ExpiresIn:    firstPositive(intVal(data["expires_in"]), 3600),
				Email:        ExtractEmailFromJWT(tok),
			}, nil
		}

		clientID := strVal(psd["clientId"])
		clientSecret := strVal(psd["clientSecret"])
		if clientID != "" && clientSecret != "" {
			region, err := ValidateAWSRegion(strVal(psd["region"]))
			if err != nil {
				return nil, err
			}
			status, data, raw, err := doJSONRequest(ctx, http.MethodPost, fmt.Sprintf("https://oidc.%s.amazonaws.com/token", region), nil, map[string]any{
				"clientId":     clientID,
				"clientSecret": clientSecret,
				"refreshToken": refreshToken,
				"grantType":    "refresh_token",
			}, 20*time.Second)
			if err != nil {
				return nil, err
			}
			tok := strVal(data["accessToken"])
			if status < 200 || status >= 300 || tok == "" {
				return nil, fmt.Errorf("Kiro OIDC refresh failed (%d): %s", status, raw)
			}
			return &TokenResult{
				AccessToken:  tok,
				RefreshToken: firstNonEmpty(strVal(data["refreshToken"]), refreshToken),
				ExpiresIn:    firstPositive(intVal(data["expiresIn"]), 3600),
			}, nil
		}
	}

	status, data, raw, err := doJSONRequest(ctx, http.MethodPost, kiroConfig.AuthSvc+"/refreshToken", nil, map[string]any{
		"refreshToken": refreshToken,
	}, 20*time.Second)
	if err != nil {
		return nil, err
	}
	tok := strVal(data["accessToken"])
	if status < 200 || status >= 300 || tok == "" {
		return nil, fmt.Errorf("Kiro refresh failed (%d): %s", status, raw)
	}
	return &TokenResult{
		AccessToken:  tok,
		RefreshToken: firstNonEmpty(strVal(data["refreshToken"]), refreshToken),
		ExpiresIn:    firstPositive(intVal(data["expiresIn"]), 3600),
		ProviderSpecificData: map[string]any{
			"profileArn": strVal(data["profileArn"]),
		},
	}, nil
}

func FetchKiroProfileArn(ctx context.Context, accessToken, region string) string {
	safeRegion, err := ValidateAWSRegion(region)
	if err != nil {
		safeRegion = "us-east-1"
	}
	headers := map[string]string{
		"Content-Type":  "application/x-amz-json-1.0",
		"x-amz-target":  "AmazonCodeWhispererService.ListAvailableProfiles",
		"Authorization": "Bearer " + strings.TrimSpace(accessToken),
		"User-Agent":    "aws-sdk-js/1.0.27 KiroIDE-0.7.45",
	}
	status, data, _, err := doJSONRequest(ctx, http.MethodPost, fmt.Sprintf("https://codewhisperer.%s.amazonaws.com", safeRegion), headers, map[string]any{"maxResults": 10}, 15*time.Second)
	if err != nil || status < 200 || status >= 300 || data == nil {
		return ""
	}
	profiles, _ := data["profiles"].([]any)
	var firstArn string
	for _, item := range profiles {
		p, ok := item.(map[string]any)
		if !ok {
			continue
		}
		arn := firstNonEmpty(strVal(p["arn"]), strVal(p["profileArn"]))
		if arn == "" {
			continue
		}
		if firstArn == "" {
			firstArn = arn
		}
		parts := strings.Split(arn, ":")
		if len(parts) > 3 && parts[3] == safeRegion {
			return arn
		}
	}
	return firstArn
}

func ValidateKiroAPIKey(ctx context.Context, apiKey, region string) (*TokenResult, error) {
	trimmed := strings.TrimSpace(apiKey)
	if trimmed == "" {
		return nil, errors.New("API key is required")
	}
	safeRegion, err := ValidateAWSRegion(region)
	if err != nil {
		return nil, err
	}
	headers := map[string]string{
		"Authorization": "Bearer " + trimmed,
		"TokenType":     "API_KEY",
	}
	endpoint := fmt.Sprintf("https://q.%s.amazonaws.com/ListAvailableModels?origin=AI_EDITOR", safeRegion)
	status, data, raw, err := doJSONRequest(ctx, http.MethodGet, endpoint, headers, nil, 15*time.Second)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, fmt.Errorf("Kiro API key rejected (%d): %s", status, raw)
	}
	models, _ := data["models"].([]any)
	if len(models) == 0 {
		return nil, errors.New("Kiro API key returned no available models")
	}
	return &TokenResult{
		AccessToken: trimmed,
		AuthType:    "api_key",
		ExpiresAt:   time.Now().UTC().Add(365 * 24 * time.Hour).Format(time.RFC3339),
		Email:       ExtractEmailFromJWT(trimmed),
		ProviderSpecificData: map[string]any{
			"region":     safeRegion,
			"authMethod": "api_key",
			"provider":   "API Key",
		},
	}, nil
}

func ImportKiroRefreshToken(ctx context.Context, refreshToken string) (*TokenResult, error) {
	trimmed := strings.TrimSpace(refreshToken)
	if !strings.HasPrefix(trimmed, "aorAAAAAG") {
		return nil, errors.New("invalid token format; Kiro refresh tokens start with aorAAAAAG")
	}
	res, err := refreshKiroToken(ctx, trimmed, nil)
	if err != nil {
		return nil, err
	}
	profileArn := strVal(res.ProviderSpecificData["profileArn"])
	if profileArn == "" {
		profileArn = FetchKiroProfileArn(ctx, res.AccessToken, "us-east-1")
	}
	res.Email = ExtractEmailFromJWT(res.AccessToken)
	res.ProviderSpecificData = map[string]any{
		"profileArn": profileArn,
		"authMethod": "imported",
		"region":     "us-east-1",
	}
	return res, nil
}

// AutoImportKiro reads Kiro refresh token + client registration from ~/.aws/sso/cache.
func AutoImportKiro(ctx context.Context) (*TokenResult, error) {
	home, _ := os.UserHomeDir()
	cacheDir := filepath.Join(home, ".aws", "sso", "cache")
	authPath := filepath.Join(cacheDir, "kiro-auth-token.json")
	raw, err := os.ReadFile(authPath)
	if err != nil {
		return nil, fmt.Errorf("Kiro token not found in %s", authPath)
	}
	var authJSON map[string]any
	if err := json.Unmarshal(raw, &authJSON); err != nil {
		return nil, fmt.Errorf("invalid Kiro cache JSON: %w", err)
	}
	refreshTok := firstNonEmpty(strVal(authJSON["refreshToken"]), strVal(authJSON["refresh_token"]))
	if refreshTok == "" {
		return nil, errors.New("kiro-auth-token.json has no refreshToken")
	}
	clientIDHash := strVal(authJSON["clientIdHash"])
	psd := map[string]any{
		"region":     firstNonEmpty(strVal(authJSON["region"]), "us-east-1"),
		"authMethod": firstNonEmpty(strVal(authJSON["authMethod"]), "builder-id"),
	}
	if clientIDHash != "" {
		if clientRaw, err := os.ReadFile(filepath.Join(cacheDir, clientIDHash+".json")); err == nil {
			var c map[string]any
			if json.Unmarshal(clientRaw, &c) == nil {
				psd["clientId"] = strVal(c["clientId"])
				psd["clientSecret"] = strVal(c["clientSecret"])
			}
		}
	}
	res, err := refreshKiroToken(ctx, refreshTok, psd)
	if err != nil {
		return nil, err
	}
	region := firstNonEmpty(strVal(psd["region"]), "us-east-1")
	profileArn := strVal(res.ProviderSpecificData["profileArn"])
	if profileArn == "" {
		profileArn = firstNonEmpty(strVal(authJSON["profileArn"]), FetchKiroProfileArn(ctx, res.AccessToken, region))
	}
	res.Email = ExtractEmailFromJWT(res.AccessToken)
	res.ProviderSpecificData = map[string]any{
		"profileArn":   profileArn,
		"clientId":     strVal(psd["clientId"]),
		"clientSecret": strVal(psd["clientSecret"]),
		"region":       region,
		"authMethod":   "imported",
	}
	return res, nil
}

func validateMicrosoftTokenEndpoint(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" {
		return "", errors.New("token_endpoint must be a valid https URL")
	}
	host := strings.ToLower(u.Hostname())
	switch host {
	case "login.microsoftonline.com", "login.microsoft.com", "login.windows.net":
		return u.String(), nil
	default:
		return "", errors.New("token_endpoint must be a Microsoft login endpoint")
	}
}

func NormalizeKiroExternalIdp(rawJSON string) (*TokenResult, error) {
	var in map[string]any
	if err := json.Unmarshal([]byte(rawJSON), &in); err != nil {
		return nil, errors.New("CLIProxyAPI auth JSON is invalid")
	}
	authMethod := firstNonEmpty(strVal(in["auth_method"]), strVal(in["authMethod"]))
	if authMethod != "" && authMethod != "external_idp" {
		return nil, errors.New("only external_idp Kiro auth is supported by this importer")
	}
	accessTok := firstNonEmpty(strVal(in["access_token"]), strVal(in["accessToken"]))
	refreshTok := firstNonEmpty(strVal(in["refresh_token"]), strVal(in["refreshToken"]))
	clientID := firstNonEmpty(strVal(in["client_id"]), strVal(in["clientId"]))
	profileArn := firstNonEmpty(strVal(in["profile_arn"]), strVal(in["profileArn"]))
	if accessTok == "" || refreshTok == "" || clientID == "" || profileArn == "" {
		return nil, errors.New("CLIProxyAPI JSON requires access_token, refresh_token, client_id, and profile_arn")
	}
	tokenEndpoint, err := validateMicrosoftTokenEndpoint(firstNonEmpty(strVal(in["token_endpoint"]), strVal(in["tokenEndpoint"])))
	if err != nil {
		return nil, err
	}
	var scopes string
	switch s := in["scopes"].(type) {
	case string:
		scopes = strings.TrimSpace(s)
	case []any:
		var parts []string
		for _, v := range s {
			if strVal(v) != "" {
				parts = append(parts, strVal(v))
			}
		}
		scopes = strings.Join(parts, " ")
	}
	return &TokenResult{
		AccessToken:  accessTok,
		RefreshToken: refreshTok,
		ExpiresIn:    firstPositive(intVal(in["expires_in"]), intVal(in["expiresIn"]), 3600),
		Email:        firstNonEmpty(strVal(in["email"]), ExtractEmailFromJWT(accessTok)),
		ProviderSpecificData: map[string]any{
			"authMethod":    "external_idp",
			"provider":      "CLIProxyAPI",
			"clientId":      clientID,
			"tokenEndpoint": tokenEndpoint,
			"profileArn":    profileArn,
			"scopes":        scopes,
			"region":        "us-east-1",
		},
	}, nil
}

// ---------- Cursor IDE (SQLite state.vscdb) ----------

func CursorDefaultDBPaths() []string {
	home, _ := os.UserHomeDir()
	switch runtime.GOOS {
	case "windows":
		appData := os.Getenv("APPDATA")
		if appData == "" {
			appData = filepath.Join(home, "AppData", "Roaming")
		}
		return []string{filepath.Join(appData, "Cursor", "User", "globalStorage", "state.vscdb")}
	case "darwin":
		return []string{filepath.Join(home, "Library", "Application Support", "Cursor", "User", "globalStorage", "state.vscdb")}
	default:
		return []string{filepath.Join(home, ".config", "Cursor", "User", "globalStorage", "state.vscdb")}
	}
}

func AutoImportCursor() (*TokenResult, error) {
	for _, dbPath := range CursorDefaultDBPaths() {
		if _, err := os.Stat(dbPath); err != nil {
			continue
		}
		db, err := sql.Open("sqlite", dbPath+"?mode=ro")
		if err != nil {
			continue
		}
		readKey := func(k string) string {
			var v string
			_ = db.QueryRow("SELECT value FROM ItemTable WHERE key = ? LIMIT 1", k).Scan(&v)
			return strings.TrimSpace(v)
		}
		accessTok := readKey("cursorAuth/accessToken")
		machineID := readKey("storage.serviceMachineId")
		email := readKey("cursorAuth/cachedEmail")
		membership := readKey("cursorAuth/stripeMembershipType")
		_ = db.Close()

		if accessTok != "" && machineID != "" {
			return ValidateCursorImport(accessTok, machineID, email, membership, true)
		}
	}
	return nil, errors.New("Cursor state.vscdb credentials not found; paste accessToken and machineId manually")
}

func ValidateCursorImport(accessToken, machineID, email, membership string, ghostMode bool) (*TokenResult, error) {
	accessToken = strings.TrimSpace(accessToken)
	machineID = strings.TrimSpace(machineID)
	if accessToken == "" {
		return nil, errors.New("access token is required")
	}
	if machineID == "" {
		return nil, errors.New("machine ID is required")
	}
	if len(accessToken) < 20 {
		return nil, errors.New("access token appears too short")
	}
	return &TokenResult{
		AccessToken: accessToken,
		Email:       firstNonEmpty(email, ExtractEmailFromJWT(accessToken)),
		ProviderSpecificData: map[string]any{
			"machineId":      machineID,
			"ghostMode":      ghostMode,
			"membershipType": membership,
			"authMethod":     "imported",
		},
	}, nil
}

// ---------- Xiaomi MiMo (X25519 + AES-256-GCM + auto-import) ----------

type XiaomiMimoKeyPair struct {
	PublicKeySPKIB64 string
	PrivateKeyBytes  []byte
}

func GenerateXiaomiMimoKeyPair() (*XiaomiMimoKeyPair, error) {
	curve := ecdh.X25519()
	priv, err := curve.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	pubSPKI, err := x509.MarshalPKIXPublicKey(priv.PublicKey())
	if err != nil {
		return nil, err
	}
	return &XiaomiMimoKeyPair{
		PublicKeySPKIB64: base64.StdEncoding.EncodeToString(pubSPKI),
		PrivateKeyBytes:  priv.Bytes(),
	}, nil
}

func BuildXiaomiMimoAuthURL(pubKeySPKIB64, redirectURI string) string {
	host, _ := os.Hostname()
	sum := sha256.Sum256([]byte(runtime.GOOS + "-" + host))
	keyName := "nexroute-xmd-" + hex.EncodeToString(sum[:4])
	u, _ := url.Parse("https://platform.xiaomimimo.com/authorize")
	q := u.Query()
	q.Set("pk", pubKeySPKIB64)
	q.Set("redirect_uri", redirectURI)
	q.Set("kn", "mimocode")
	q.Set("key_name", keyName)
	u.RawQuery = q.Encode()
	return u.String()
}

func DecryptXiaomiMimoCallback(privKeyBytes []byte, encryptedB64 string) (uid, sk, baseURL string, err error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(encryptedB64))
	if err != nil {
		raw, err = base64.URLEncoding.DecodeString(strings.TrimSpace(encryptedB64))
		if err != nil {
			return "", "", "", fmt.Errorf("invalid Xiaomi MiMo payload encoding: %w", err)
		}
	}
	if len(raw) < 12+32+16+1 {
		return "", "", "", fmt.Errorf("encrypted Xiaomi MiMo payload too short: %d bytes", len(raw))
	}
	nonce := raw[:12]
	ephPubRaw := raw[12:44]
	ciphertextAndTag := raw[44:]

	curve := ecdh.X25519()
	priv, err := curve.NewPrivateKey(privKeyBytes)
	if err != nil {
		return "", "", "", err
	}
	ephPub, err := curve.NewPublicKey(ephPubRaw)
	if err != nil {
		return "", "", "", err
	}
	shared, err := priv.ECDH(ephPub)
	if err != nil {
		return "", "", "", err
	}
	derived := sha256.Sum256(shared)
	block, err := aes.NewCipher(derived[:])
	if err != nil {
		return "", "", "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", "", "", err
	}
	plain, err := gcm.Open(nil, nonce, ciphertextAndTag, nil)
	if err != nil {
		return "", "", "", fmt.Errorf("Xiaomi MiMo decrypt failed: %w", err)
	}
	var payload map[string]any
	if err := json.Unmarshal(plain, &payload); err != nil {
		return "", "", "", err
	}
	uid = strVal(payload["uid"])
	sk = strVal(payload["sk"])
	baseURL = firstNonEmpty(strVal(payload["url"]), "https://api.xiaomimimo.com/v1")
	if sk == "" {
		return "", "", "", errors.New("Xiaomi MiMo callback returned empty sk")
	}
	return uid, sk, baseURL, nil
}

func AutoImportXiaomiMimo() (*TokenResult, error) {
	home, _ := os.UserHomeDir()
	candidates := []string{
		filepath.Join(home, ".local", "share", "mimocode", "auth.json"),
		filepath.Join(home, ".mimocode", "auth.json"),
	}
	if appData := os.Getenv("APPDATA"); appData != "" {
		candidates = append(candidates,
			filepath.Join(appData, "Xiaomi MiMo", "auth.json"),
			filepath.Join(appData, "mimocode", "auth.json"),
		)
	}
	if local := os.Getenv("LOCALAPPDATA"); local != "" {
		candidates = append(candidates, filepath.Join(local, "mimocode", "auth.json"))
	}
	for _, p := range candidates {
		raw, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var data map[string]any
		if json.Unmarshal(raw, &data) != nil {
			continue
		}
		apiKey := firstNonEmpty(strVal(data["apiKey"]), strVal(data["sk"]), strVal(data["api_key"]), strVal(data["token"]))
		if apiKey == "" {
			continue
		}
		baseURL := firstNonEmpty(strVal(data["baseUrl"]), strVal(data["url"]), "https://api.xiaomimimo.com/v1")
		uid := strVal(data["uid"])
		name := "MiMo Auto Import"
		if uid != "" {
			name = "MiMo " + uid
		}
		return &TokenResult{
			APIKey:      apiKey,
			AuthType:    "apikey",
			DisplayName: name,
			Name:        name,
			ProviderSpecificData: map[string]any{
				"baseUrl":    baseURL,
				"uid":        uid,
				"authMethod": "auto-import",
			},
		}, nil
	}
	return nil, errors.New("Xiaomi MiMo local auth.json not found; import API key or complete Browser OAuth")
}

func ValidateXiaomiMimoKey(ctx context.Context, apiKey, baseURL string) (bool, string) {
	key := strings.TrimSpace(apiKey)
	if key == "" {
		return false, "API key is required"
	}
	target := strings.TrimRight(firstNonEmpty(baseURL, "https://api.xiaomimimo.com/v1"), "/") + "/models"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return false, err.Error()
	}
	req.Header.Set("Authorization", "Bearer "+key)
	resp, err := httpClient(10 * time.Second).Do(req)
	if err != nil {
		return false, err.Error()
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized {
		return false, "Invalid Xiaomi MiMo API key"
	}
	return resp.StatusCode >= 200 && resp.StatusCode < 300, ""
}

// ---------- AWS Quick (two-hop OIDC client register + token + user-info) ----------

type awsQuickDiscovery struct {
	IssuerURL string
	TenantURL string
	Account   string
	IDCID     string
	IDCRegion string
}

func parseAWSQuickDiscovery(q url.Values) awsQuickDiscovery {
	return awsQuickDiscovery{
		IssuerURL: firstNonEmpty(q.Get("issuerUrl"), q.Get("issuer_url"), q.Get("issuer")),
		TenantURL: firstNonEmpty(q.Get("tenantUrl"), q.Get("tenant_url")),
		Account:   q.Get("account"),
		IDCID:     firstNonEmpty(q.Get("idcInstanceId"), q.Get("idc_instance_id")),
		IDCRegion: firstNonEmpty(q.Get("idcRegion"), q.Get("idc_region"), "us-east-1"),
	}
}

func registerAndAuthorizeAWSQuick(ctx context.Context, d awsQuickDiscovery, bareRedirectURI, state, codeChallenge string) (clientID, clientSecret, region, authorizeURL string, err error) {
	region, err = ValidateAWSRegion(d.IDCRegion)
	if err != nil {
		return "", "", "", "", err
	}
	status, regData, regRaw, err := doJSONRequest(ctx, http.MethodPost, fmt.Sprintf("https://oidc.%s.amazonaws.com/client/register", region), nil, map[string]any{
		"clientName":   "AmazonQuick-Desktop",
		"clientType":   "public",
		"scopes":       []string{"quicksight:read_write"},
		"grantTypes":   []string{"authorization_code", "refresh_token"},
		"redirectUris": []string{strings.TrimRight(bareRedirectURI, "/")},
		"issuerUrl":    d.IssuerURL,
	}, 20*time.Second)
	if err != nil {
		return "", "", "", "", err
	}
	clientID = firstNonEmpty(strVal(regData["clientId"]), strVal(regData["client_id"]))
	clientSecret = firstNonEmpty(strVal(regData["clientSecret"]), strVal(regData["client_secret"]))
	if status < 200 || status >= 300 || clientID == "" {
		return "", "", "", "", fmt.Errorf("AWS Quick OIDC client registration failed (%d): %s", status, regRaw)
	}

	u, _ := url.Parse(fmt.Sprintf("https://oidc.%s.amazonaws.com/authorize", region))
	q := u.Query()
	q.Set("response_type", "code")
	q.Set("client_id", clientID)
	q.Set("redirect_uri", strings.TrimRight(bareRedirectURI, "/"))
	q.Set("scope", "quicksight:read_write")
	q.Set("state", state)
	q.Set("code_challenge", codeChallenge)
	q.Set("code_challenge_method", "S256")
	u.RawQuery = q.Encode()
	return clientID, clientSecret, region, u.String(), nil
}

func exchangeAWSQuickCode(ctx context.Context, code, clientID, clientSecret, codeVerifier, redirectURI string, d awsQuickDiscovery) (*TokenResult, error) {
	region, err := ValidateAWSRegion(d.IDCRegion)
	if err != nil {
		return nil, err
	}
	status, tokData, tokRaw, err := doJSONRequest(ctx, http.MethodPost, fmt.Sprintf("https://oidc.%s.amazonaws.com/token", region), nil, map[string]any{
		"clientId":     clientID,
		"clientSecret": clientSecret,
		"grantType":    "authorization_code",
		"code":         code,
		"redirectUri":  strings.TrimRight(redirectURI, "/"),
		"codeVerifier": codeVerifier,
	}, 20*time.Second)
	if err != nil {
		return nil, err
	}
	accessTok := firstNonEmpty(strVal(tokData["accessToken"]), strVal(tokData["access_token"]))
	idTok := firstNonEmpty(strVal(tokData["idToken"]), strVal(tokData["id_token"]))
	refreshTok := firstNonEmpty(strVal(tokData["refreshToken"]), strVal(tokData["refresh_token"]))
	expiresIn := firstPositive(intVal(tokData["expiresIn"]), intVal(tokData["expires_in"]), 3600)
	if status < 200 || status >= 300 || (idTok == "" && accessTok == "") {
		return nil, fmt.Errorf("AWS Quick token exchange failed (%d): %s", status, tokRaw)
	}

	// Best-effort user-info lookup.
	infoBase := "https://cell001.dp.appintegrations.us-east-1.prod.plato.ai.aws.dev"
	if strings.Contains(d.TenantURL, "dp.appintegrations") {
		infoBase = strings.TrimRight(d.TenantURL, "/")
	}
	_, uData, _, _ := doJSONRequest(ctx, http.MethodPost, infoBase+"/integration/quick-work/user-info", map[string]string{
		"Authorization": "Bearer " + firstNonEmpty(accessTok, idTok),
	}, map[string]any{}, 15*time.Second)
	if inner, ok := uData["userInfo"].(map[string]any); ok {
		uData = inner
	}
	email := firstNonEmpty(strVal(uData["email"]), strVal(uData["emailAddress"]), ExtractEmailFromJWT(firstNonEmpty(idTok, accessTok)))
	displayName := firstNonEmpty(strVal(uData["displayName"]), strVal(uData["display_name"]), email)
	var wsHost string
	if parsed, pErr := url.Parse(d.TenantURL); pErr == nil {
		wsHost = parsed.Host
	}

	return &TokenResult{
		AccessToken:  firstNonEmpty(idTok, accessTok),
		RefreshToken: refreshTok,
		IDToken:      idTok,
		ExpiresIn:    expiresIn,
		Email:        email,
		DisplayName:  displayName,
		ProviderSpecificData: map[string]any{
			"tenantUrl":    d.TenantURL,
			"wsHost":       wsHost,
			"actorArn":     firstNonEmpty(strVal(uData["userArn"]), strVal(uData["user_arn"])),
			"awsAccountId": firstNonEmpty(strVal(uData["awsAccountId"]), strVal(uData["aws_account_id"]), strVal(uData["accountId"])),
			"accountName":  firstNonEmpty(strVal(uData["accountName"]), strVal(uData["account_name"])),
			"region":       region,
			"issuerUrl":    d.IssuerURL,
			"clientId":     clientID,
			"clientSecret": clientSecret,
			"stage":        "prod",
			"appVersion":   "1.2.4660",
		},
	}, nil
}

func refreshAWSQuickToken(ctx context.Context, refreshToken string, psd map[string]any) (*TokenResult, error) {
	region, err := ValidateAWSRegion(strVal(psd["region"]))
	if err != nil {
		return nil, err
	}
	clientID := strVal(psd["clientId"])
	clientSecret := strVal(psd["clientSecret"])
	if clientID == "" {
		return nil, errors.New("AWS Quick connection is missing clientId")
	}
	status, tokData, raw, err := doJSONRequest(ctx, http.MethodPost, fmt.Sprintf("https://oidc.%s.amazonaws.com/token", region), nil, map[string]any{
		"clientId":     clientID,
		"clientSecret": clientSecret,
		"grantType":    "refresh_token",
		"refreshToken": refreshToken,
	}, 20*time.Second)
	if err != nil {
		return nil, err
	}
	idTok := firstNonEmpty(strVal(tokData["idToken"]), strVal(tokData["id_token"]))
	accessTok := firstNonEmpty(strVal(tokData["accessToken"]), strVal(tokData["access_token"]))
	if status < 200 || status >= 300 || (idTok == "" && accessTok == "") {
		return nil, fmt.Errorf("AWS Quick refresh failed (%d): %s", status, raw)
	}
	return &TokenResult{
		AccessToken:  firstNonEmpty(idTok, accessTok),
		RefreshToken: firstNonEmpty(strVal(tokData["refreshToken"]), strVal(tokData["refresh_token"]), refreshToken),
		IDToken:      idTok,
		ExpiresIn:    firstPositive(intVal(tokData["expiresIn"]), intVal(tokData["expires_in"]), 3600),
	}, nil
}

// ParseQueryFromPastedURL extracts query parameters from a full URL, scheme-less URL, or bare query string.
func ParseQueryFromPastedURL(pasted string) (url.Values, bool) {
	s := strings.TrimSpace(pasted)
	if s == "" {
		return nil, false
	}
	if i := strings.Index(s, "#"); i >= 0 {
		s = s[:i]
	}
	var rawQuery string
	if qi := strings.Index(s, "?"); qi >= 0 {
		rawQuery = s[qi+1:]
	} else if strings.Contains(s, "=") && !strings.ContainsAny(s, " \t/") {
		rawQuery = s
	} else {
		return nil, false
	}
	vals, err := url.ParseQuery(rawQuery)
	if err != nil {
		return nil, false
	}
	return vals, true
}

// ---------- ADCode (Firebase Auth) ----------

const defaultAdcodeFBKeyB64 = "QUl6YVN5QVRaelg1RncySGpSMzRWeEIzVVFXVG1sanByQTV1WHFF"

// GetAdcodeFBKey returns ADCODE_FB_KEY from env or the default Firebase web key.
func GetAdcodeFBKey() string {
	if v := strings.TrimSpace(os.Getenv("ADCODE_FB_KEY")); v != "" {
		return v
	}
	b, err := base64.StdEncoding.DecodeString(defaultAdcodeFBKeyB64)
	if err != nil {
		return ""
	}
	return string(b)
}

func formatAdcodeFirebaseError(msg string) string {
	up := strings.ToUpper(strings.TrimSpace(msg))
	switch {
	case up == "":
		return "ADCode authentication error."
	case strings.Contains(up, "API KEY NOT VALID") || strings.Contains(up, "API_KEY_INVALID"):
		return "Invalid Firebase Web Key configuration."
	case strings.Contains(up, "EMAIL_NOT_FOUND"):
		return "Email not found. Please register a new account."
	case strings.Contains(up, "INVALID_PASSWORD") || strings.Contains(up, "INVALID_LOGIN_CREDENTIALS"):
		return "Invalid email or password."
	case strings.Contains(up, "EMAIL_EXISTS"):
		return "Email is already registered. Please use Login."
	case strings.Contains(up, "OPERATION_NOT_ALLOWED"):
		return "Email/password sign-in is disabled for this Firebase project."
	case strings.Contains(up, "TOO_MANY_ATTEMPTS_TRY_LATER"):
		return "Too many failed attempts. Please try again later."
	case strings.Contains(up, "WEAK_PASSWORD"):
		return "Password must be at least 6 characters."
	case strings.Contains(up, "INVALID_EMAIL"):
		return "Invalid email format."
	case strings.Contains(up, "INVALID_REFRESH_TOKEN"):
		return "Invalid or expired refresh token."
	default:
		return msg
	}
}

func extractFirebaseErrMsg(data map[string]any, raw string) string {
	if data != nil {
		if e, ok := data["error"].(map[string]any); ok {
			if m := strVal(e["message"]); m != "" {
				return formatAdcodeFirebaseError(m)
			}
		} else if s := strVal(data["error"]); s != "" {
			return formatAdcodeFirebaseError(s)
		}
	}
	if strings.TrimSpace(raw) != "" {
		return formatAdcodeFirebaseError(raw)
	}
	return "ADCode authentication failed"
}

// AdcodeLogin signs in with email + password via Firebase Identity Toolkit.
func AdcodeLogin(ctx context.Context, email, password string) (*TokenResult, error) {
	email = strings.TrimSpace(email)
	password = strings.TrimSpace(password)
	if email == "" || password == "" {
		return nil, errors.New("email and password are required")
	}
	fbKey := GetAdcodeFBKey()
	endpoint := "https://identitytoolkit.googleapis.com/v1/accounts:signInWithPassword?key=" + url.QueryEscape(fbKey)
	status, data, raw, err := doJSONRequest(ctx, http.MethodPost, endpoint, nil, map[string]any{
		"email":             email,
		"password":          password,
		"returnSecureToken": true,
	}, 20*time.Second)
	if err != nil {
		return nil, err
	}
	rt := strVal(data["refreshToken"])
	if status < 200 || status >= 300 || rt == "" {
		return nil, errors.New(extractFirebaseErrMsg(data, raw))
	}
	resolvedEmail := firstNonEmpty(strVal(data["email"]), email)
	return &TokenResult{
		APIKey:      rt,
		AuthType:    "oauth",
		Name:        "ADCode (" + resolvedEmail + ")",
		DisplayName: "ADCode (" + resolvedEmail + ")",
		Email:       resolvedEmail,
		ProviderSpecificData: map[string]any{
			"refreshToken": rt,
			"idToken":      strVal(data["idToken"]),
			"localId":      strVal(data["localId"]),
			"email":        resolvedEmail,
			"method":       "password_login",
			"connectedAt":  time.Now().UTC().Format(time.RFC3339),
		},
	}, nil
}

// AdcodeRegister creates a new ADCode Firebase account and sends a verification email.
func AdcodeRegister(ctx context.Context, email, password string) (*TokenResult, bool, error) {
	email = strings.TrimSpace(email)
	password = strings.TrimSpace(password)
	if email == "" || password == "" {
		return nil, false, errors.New("email and password are required")
	}
	if len(password) < 6 {
		return nil, false, errors.New("password must be at least 6 characters")
	}
	fbKey := GetAdcodeFBKey()
	endpoint := "https://identitytoolkit.googleapis.com/v1/accounts:signUp?key=" + url.QueryEscape(fbKey)
	status, data, raw, err := doJSONRequest(ctx, http.MethodPost, endpoint, nil, map[string]any{
		"email":             email,
		"password":          password,
		"returnSecureToken": true,
	}, 20*time.Second)
	if err != nil {
		return nil, false, err
	}
	rt := strVal(data["refreshToken"])
	if status < 200 || status >= 300 || rt == "" {
		return nil, false, errors.New(extractFirebaseErrMsg(data, raw))
	}

	verificationSent := false
	if idTok := strVal(data["idToken"]); idTok != "" {
		oobURL := "https://identitytoolkit.googleapis.com/v1/accounts:sendOobCode?key=" + url.QueryEscape(fbKey)
		if st, _, _, oErr := doJSONRequest(ctx, http.MethodPost, oobURL, nil, map[string]any{
			"requestType": "VERIFY_EMAIL",
			"idToken":     idTok,
		}, 10*time.Second); oErr == nil && st >= 200 && st < 300 {
			verificationSent = true
		}
	}

	resolvedEmail := firstNonEmpty(strVal(data["email"]), email)
	return &TokenResult{
		APIKey:      rt,
		AuthType:    "oauth",
		Name:        "ADCode (" + resolvedEmail + ")",
		DisplayName: "ADCode (" + resolvedEmail + ")",
		Email:       resolvedEmail,
		ProviderSpecificData: map[string]any{
			"refreshToken":     rt,
			"idToken":          strVal(data["idToken"]),
			"localId":          strVal(data["localId"]),
			"email":            resolvedEmail,
			"method":           "password_register",
			"verificationSent": verificationSent,
			"connectedAt":      time.Now().UTC().Format(time.RFC3339),
		},
	}, verificationSent, nil
}

// AdcodeImportToken validates and imports an ADCode Firebase refreshToken or idToken.
func AdcodeImportToken(ctx context.Context, token string) (*TokenResult, error) {
	tok := strings.TrimSpace(token)
	if tok == "" {
		return nil, errors.New("token is required")
	}
	verifiedEmail := "Imported Token"
	if !strings.HasPrefix(tok, "eyJ") {
		fbKey := GetAdcodeFBKey()
		form := url.Values{}
		form.Set("grant_type", "refresh_token")
		form.Set("refresh_token", tok)
		status, data, raw, err := doFormPost(ctx, "https://securetoken.googleapis.com/v1/token?key="+url.QueryEscape(fbKey), nil, form, 20*time.Second)
		if err != nil {
			return nil, err
		}
		if status < 200 || status >= 300 || strVal(data["id_token"]) == "" {
			return nil, errors.New(extractFirebaseErrMsg(data, raw))
		}
		if uid := strVal(data["user_id"]); uid != "" {
			if len(uid) > 8 {
				uid = uid[:8]
			}
			verifiedEmail = "User " + uid
		}
	}
	return &TokenResult{
		APIKey:      tok,
		AuthType:    "oauth",
		Name:        "ADCode (" + verifiedEmail + ")",
		DisplayName: "ADCode (" + verifiedEmail + ")",
		Email:       verifiedEmail,
		ProviderSpecificData: map[string]any{
			"refreshToken": tok,
			"method":       "token_import",
			"connectedAt":  time.Now().UTC().Format(time.RFC3339),
		},
	}, nil
}

// ---------- ADCode GitHub Device Flow (xrouter 3.1.0) ----------

const (
	AdcodeGitHubClientID     = "Ov23lienZUTAiNKAM0UV"
	adcodeGitHubDeviceURL    = "https://github.com/login/device/code"
	adcodeGitHubTokenURL     = "https://github.com/login/oauth/access_token"
	adcodeUsageVerifyURL     = "https://adcode.bluethenics.com/v1/ai/tagflow/usage"
	adcodeGitHubMaxSessions  = 64
	adcodeGitHubSessionTTL   = 15 * time.Minute
)

type AdcodeGitHubSession struct {
	State                   string `json:"state"`
	Method                  string `json:"method"`
	UserCode                string `json:"userCode"`
	VerificationURI         string `json:"verificationUri"`
	VerificationURIComplete string `json:"verificationUriComplete"`
	ExpiresInMs             int64  `json:"expiresInMs"`
	IntervalSec             int    `json:"intervalSec"`
}

type adcodeGitHubEntry struct {
	deviceCode  string
	intervalSec int
	expiresAt   time.Time
}

var (
	adcodeGHMu       sync.Mutex
	adcodeGHSessions = map[string]adcodeGitHubEntry{}
)

func pruneAdcodeGHSessionsLocked(now time.Time) {
	for k, ent := range adcodeGHSessions {
		if !now.Before(ent.expiresAt) {
			delete(adcodeGHSessions, k)
		}
	}
	for len(adcodeGHSessions) >= adcodeGitHubMaxSessions {
		var oldestKey string
		var oldestExp time.Time
		for k, ent := range adcodeGHSessions {
			if oldestKey == "" || ent.expiresAt.Before(oldestExp) {
				oldestKey = k
				oldestExp = ent.expiresAt
			}
		}
		if oldestKey == "" {
			break
		}
		delete(adcodeGHSessions, oldestKey)
	}
}

func StartAdcodeGitHubSession(ctx context.Context) (*AdcodeGitHubSession, error) {
	form := url.Values{}
	form.Set("client_id", AdcodeGitHubClientID)
	form.Set("scope", "read:user user:email")
	status, data, raw, err := doFormPost(ctx, adcodeGitHubDeviceURL, map[string]string{
		"Accept": "application/json",
	}, form, 15*time.Second)
	if err != nil {
		return nil, err
	}
	deviceCode := strVal(data["device_code"])
	userCode := strVal(data["user_code"])
	verifURI := strVal(data["verification_uri"])
	if status < 200 || status >= 300 || deviceCode == "" || userCode == "" || verifURI == "" {
		return nil, fmt.Errorf("failed to start ADCode GitHub Device Flow (%d): %s", status, firstNonEmpty(strVal(data["error_description"]), strVal(data["error"]), raw))
	}

	expSec := intVal(data["expires_in"])
	if expSec < 60 {
		expSec = 900
	}
	ttl := time.Duration(expSec) * time.Second
	if ttl > adcodeGitHubSessionTTL {
		ttl = adcodeGitHubSessionTTL
	}
	intervalSec := intVal(data["interval"])
	if intervalSec < 5 {
		intervalSec = 5
	}

	state := RandomHex(32)
	now := time.Now()
	adcodeGHMu.Lock()
	pruneAdcodeGHSessionsLocked(now)
	adcodeGHSessions[state] = adcodeGitHubEntry{
		deviceCode:  deviceCode,
		intervalSec: intervalSec,
		expiresAt:   now.Add(ttl),
	}
	adcodeGHMu.Unlock()

	verifComplete := strVal(data["verification_uri_complete"])
	if verifComplete == "" {
		sep := "?"
		if strings.Contains(verifURI, "?") {
			sep = "&"
		}
		verifComplete = verifURI + sep + "user_code=" + url.QueryEscape(userCode)
	}
	return &AdcodeGitHubSession{
		State:                   state,
		Method:                  "github",
		UserCode:                userCode,
		VerificationURI:         verifURI,
		VerificationURIComplete: verifComplete,
		ExpiresInMs:             ttl.Milliseconds(),
		IntervalSec:             intervalSec,
	}, nil
}

func PollAdcodeGitHubSession(ctx context.Context, state string) (*PollResult, error) {
	state = strings.TrimSpace(state)
	if state == "" {
		return &PollResult{Error: "Missing GitHub auth session state."}, nil
	}
	adcodeGHMu.Lock()
	ent, ok := adcodeGHSessions[state]
	if !ok {
		adcodeGHMu.Unlock()
		return &PollResult{Error: "GitHub auth session not found or expired."}, nil
	}
	if !time.Now().Before(ent.expiresAt) {
		delete(adcodeGHSessions, state)
		adcodeGHMu.Unlock()
		return &PollResult{Error: "GitHub device code expired. Please try again."}, nil
	}
	adcodeGHMu.Unlock()

	form := url.Values{}
	form.Set("client_id", AdcodeGitHubClientID)
	form.Set("device_code", ent.deviceCode)
	form.Set("grant_type", "urn:ietf:params:oauth:grant-type:device_code")
	status, data, raw, err := doFormPost(ctx, adcodeGitHubTokenURL, map[string]string{
		"Accept": "application/json",
	}, form, 15*time.Second)
	if err != nil {
		return &PollResult{Error: err.Error()}, nil
	}

	if errCode := strVal(data["error"]); errCode != "" {
		switch errCode {
		case "authorization_pending":
			return &PollResult{Pending: true, RetryAfter: ent.intervalSec}, nil
		case "slow_down":
			nextInterval := ent.intervalSec + 5
			if iv := intVal(data["interval"]); iv > nextInterval {
				nextInterval = iv
			}
			adcodeGHMu.Lock()
			if cur, exists := adcodeGHSessions[state]; exists {
				cur.intervalSec = nextInterval
				adcodeGHSessions[state] = cur
			}
			adcodeGHMu.Unlock()
			return &PollResult{Pending: true, RetryAfter: nextInterval}, nil
		case "expired_token", "access_denied":
			adcodeGHMu.Lock()
			delete(adcodeGHSessions, state)
			adcodeGHMu.Unlock()
			return &PollResult{Fatal: true, Error: firstNonEmpty(strVal(data["error_description"]), errCode)}, nil
		default:
			adcodeGHMu.Lock()
			delete(adcodeGHSessions, state)
			adcodeGHMu.Unlock()
			return &PollResult{Fatal: true, Error: firstNonEmpty(strVal(data["error_description"]), errCode)}, nil
		}
	}

	ghToken := strVal(data["access_token"])
	if status < 200 || status >= 300 || ghToken == "" {
		return &PollResult{Error: fmt.Sprintf("GitHub token poll failed (%d): %s", status, raw)}, nil
	}

	adcodeGHMu.Lock()
	delete(adcodeGHSessions, state)
	adcodeGHMu.Unlock()

	fbKey := GetAdcodeFBKey()
	fbStatus, fbData, fbRaw, fbErr := doJSONRequest(
		ctx,
		http.MethodPost,
		"https://identitytoolkit.googleapis.com/v1/accounts:signInWithIdp?key="+url.QueryEscape(fbKey),
		nil,
		map[string]any{
			"postBody":            "access_token=" + url.QueryEscape(ghToken) + "&providerId=github.com",
			"requestUri":          "http://localhost",
			"returnIdpCredential": true,
			"returnSecureToken":   true,
		},
		15*time.Second,
	)
	if fbErr != nil {
		return &PollResult{Fatal: true, Error: fbErr.Error()}, nil
	}
	idTok := strVal(fbData["idToken"])
	refTok := strVal(fbData["refreshToken"])
	if fbStatus < 200 || fbStatus >= 300 || idTok == "" || refTok == "" {
		return &PollResult{Fatal: true, Error: fmt.Sprintf("ADCode Firebase GitHub exchange failed: %s", extractFirebaseErrMsg(fbData, fbRaw))}, nil
	}

	// Verify account status against ADCode usage gateway.
	uStatus, uData, _, uErr := doJSONRequest(ctx, http.MethodGet, adcodeUsageVerifyURL, map[string]string{
		"Authorization": "Bearer " + idTok,
		"Accept":        "application/json",
		"User-Agent":    "ADCode/3.1.0",
	}, nil, 10*time.Second)
	if uErr == nil && (uStatus == http.StatusUnauthorized || uStatus == http.StatusForbidden) {
		msg := "ADCode token rejected by upstream."
		if errObj, ok := uData["error"].(map[string]any); ok {
			if strVal(errObj["code"]) == "verify-account" {
				msg = "ADCode account is not verified yet. Please verify your email first."
			} else if m := strVal(errObj["message"]); m != "" {
				msg = m
			}
		}
		return &PollResult{Fatal: true, Error: msg}, nil
	}

	localID := strVal(fbData["localId"])
	email := strVal(fbData["email"])
	if email == "" {
		short := localID
		if len(short) > 8 {
			short = short[:8]
		}
		email = "adcode-" + short
	}
	expIn := firstPositive(intVal(fbData["expiresIn"]), 3600)
	return &PollResult{
		Success: true,
		Tokens: &TokenResult{
			AccessToken:  idTok,
			RefreshToken: refTok,
			APIKey:       refTok,
			ExpiresIn:    expIn,
			AuthType:     "oauth",
			Email:        email,
			Name:         "ADCode (" + email + ")",
			DisplayName:  "ADCode (" + email + ")",
			ProviderSpecificData: map[string]any{
				"refreshToken": refTok,
				"idToken":      idTok,
				"localId":      localID,
				"email":        email,
				"method":       "github_device",
				"connectedAt":  time.Now().UTC().Format(time.RFC3339),
			},
		},
	}, nil
}

// Keep unused bytes import satisfied if build tags differ.
var _ = bytes.Compare
