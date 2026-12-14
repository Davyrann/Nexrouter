package oauth

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

func requestGitHubDeviceCode(ctx context.Context, spec ProviderSpec) (*DeviceCodeData, error) {
	form := url.Values{}
	form.Set("client_id", spec.ClientID)
	form.Set("scope", spec.Scope)
	status, data, raw, err := doFormPost(ctx, spec.DeviceCodeURL, nil, form, 15*time.Second)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 || strVal(data["device_code"]) == "" {
		return nil, fmt.Errorf("github device code request failed (%d): %s", status, raw)
	}
	return &DeviceCodeData{
		DeviceCode:              strVal(data["device_code"]),
		UserCode:                strVal(data["user_code"]),
		VerificationURI:         strVal(data["verification_uri"]),
		VerificationURIComplete: strVal(data["verification_uri_complete"]),
		ExpiresIn:               firstPositive(intVal(data["expires_in"]), 900),
		Interval:                firstPositive(intVal(data["interval"]), 5),
	}, nil
}

func pollGitHubToken(ctx context.Context, spec ProviderSpec, deviceCode string) (*PollResult, error) {
	form := url.Values{}
	form.Set("client_id", spec.ClientID)
	form.Set("device_code", deviceCode)
	form.Set("grant_type", "urn:ietf:params:oauth:grant-type:device_code")
	status, data, raw, err := doFormPost(ctx, spec.TokenURL, nil, form, 15*time.Second)
	if err != nil {
		return nil, err
	}
	if data == nil {
		return &PollResult{Success: false, Error: "invalid_response", ErrorDescription: raw}, nil
	}
	if errCode := strVal(data["error"]); errCode != "" {
		return &PollResult{
			Success:          false,
			Pending:          errCode == "authorization_pending" || errCode == "slow_down",
			Error:            errCode,
			ErrorDescription: strVal(data["error_description"]),
		}, nil
	}
	accessToken := strVal(data["access_token"])
	if status < 200 || status >= 300 || accessToken == "" {
		return &PollResult{Success: false, Error: "no_access_token"}, nil
	}
	var copilotTok map[string]any
	if st, cp, _, err := doJSONRequest(ctx, http.MethodGet, "https://api.github.com/copilot_internal/v2/token", map[string]string{
		"Authorization":        "Bearer " + accessToken,
		"X-GitHub-Api-Version": "2022-11-28",
		"User-Agent":           "GitHubCopilotChat/0.26.7",
	}, nil, 10*time.Second); err == nil && st >= 200 && st < 300 {
		copilotTok = cp
	}
	var userInfo map[string]any
	if st, ui, _, err := doJSONRequest(ctx, http.MethodGet, spec.UserInfoURL, map[string]string{
		"Authorization":        "Bearer " + accessToken,
		"X-GitHub-Api-Version": "2022-11-28",
		"User-Agent":           "GitHubCopilotChat/0.26.7",
	}, nil, 10*time.Second); err == nil && st >= 200 && st < 300 {
		userInfo = ui
	}
	login := strVal(userInfo["login"])
	name := strVal(userInfo["name"])
	email := strVal(userInfo["email"])
	return &PollResult{
		Success: true,
		Tokens: &TokenResult{
			AccessToken:  accessToken,
			RefreshToken: strVal(data["refresh_token"]),
			ExpiresIn:    intVal(data["expires_in"]),
			Name:         firstNonEmpty(login, name),
			DisplayName:  firstNonEmpty(name, login),
			Email:        email,
			ProviderSpecificData: map[string]any{
				"copilotToken":          strVal(copilotTok["token"]),
				"copilotTokenExpiresAt": copilotTok["expires_at"],
				"githubUserId":          userInfo["id"],
				"githubLogin":           login,
				"githubName":            name,
				"githubEmail":           email,
			},
		},
	}, nil
}

func requestFreePIDeviceCode(ctx context.Context, spec ProviderSpec) (*DeviceCodeData, error) {
	status, data, raw, err := doJSONRequest(ctx, http.MethodPost, spec.DeviceCodeURL, nil, map[string]any{}, 10*time.Second)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 || strVal(data["session_id"]) == "" {
		return nil, fmt.Errorf("FreePI device code request failed (%d): %s", status, raw)
	}
	sessionID := strVal(data["session_id"])
	// Consent is mandatory upstream before polling /auth/token.
	var consentErr error
	for attempt := 0; attempt < 2; attempt++ {
		cst, _, craw, err := doJSONRequest(ctx, http.MethodPost, "https://api.freepi.ai/auth/consent", nil, map[string]any{
			"session_id":      sessionID,
			"consent_version": "4",
		}, 6*time.Second)
		if err == nil && cst >= 200 && cst < 300 {
			consentErr = nil
			break
		}
		if err != nil {
			consentErr = err
		} else {
			consentErr = fmt.Errorf("FreePI consent not recorded (%d): %s", cst, craw)
			if cst < 500 {
				break
			}
		}
		time.Sleep(300 * time.Millisecond)
	}
	if consentErr != nil {
		return nil, consentErr
	}
	return &DeviceCodeData{
		DeviceCode:              sessionID,
		UserCode:                strVal(data["user_code"]),
		VerificationURI:         strVal(data["verification_uri"]),
		VerificationURIComplete: strVal(data["verification_uri_complete"]),
		ExpiresIn:               firstPositive(intVal(data["expires_in"]), 899),
		Interval:                firstPositive(intVal(data["interval"]), 5),
	}, nil
}

func pollFreePIToken(ctx context.Context, spec ProviderSpec, deviceCode string) (*PollResult, error) {
	status, data, raw, err := doJSONRequest(ctx, http.MethodPost, spec.TokenURL, nil, map[string]any{
		"session_id": deviceCode,
		"timezone":   "UTC",
		"locale":     "en-US",
	}, 12*time.Second)
	if err != nil {
		return nil, err
	}
	if data == nil {
		return &PollResult{Success: false, Error: "invalid_response", ErrorDescription: raw}, nil
	}
	if strVal(data["status"]) == "pending" || strVal(data["error"]) == "authorization_pending" {
		return &PollResult{
			Success:          false,
			Pending:          true,
			RetryAfter:       intVal(data["retry_after"]),
			Error:            "authorization_pending",
			ErrorDescription: strVal(data["message"]),
		}, nil
	}
	accessTok := firstNonEmpty(strVal(data["token"]), strVal(data["access_token"]), strVal(data["accessToken"]))
	if status >= 200 && status < 300 && accessTok != "" {
		handle := strVal(data["handle"])
		tier := strVal(data["tier"])
		if handle == "" {
			if st, idData, _, err := doJSONRequest(ctx, http.MethodGet, spec.UserInfoURL, map[string]string{
				"Authorization": "Bearer " + accessTok,
			}, nil, 4*time.Second); err == nil && st >= 200 && st < 300 {
				handle = strVal(idData["handle"])
				if tier == "" {
					tier = strVal(idData["tier"])
				}
			}
		}
		email := ""
		display := "FreePI User"
		if handle != "" {
			email = handle + "@github"
			display = "@" + handle
		}
		return &PollResult{
			Success: true,
			Tokens: &TokenResult{
				AccessToken: accessTok,
				Email:       email,
				DisplayName: display,
				ProviderSpecificData: map[string]any{
					"handle": handle,
					"tier":   tier,
				},
			},
		}, nil
	}
	return &PollResult{
		Success:          false,
		Error:            firstNonEmpty(strVal(data["error"]), strVal(data["code"]), fmt.Sprintf("http_%d", status)),
		ErrorDescription: firstNonEmpty(strVal(data["error_description"]), strVal(data["message"])),
	}, nil
}

func requestKimiDeviceCode(ctx context.Context, spec ProviderSpec) (*DeviceCodeData, error) {
	deviceID := RandomUUID()
	form := url.Values{}
	form.Set("client_id", spec.ClientID)
	status, data, raw, err := doFormPost(ctx, spec.DeviceCodeURL, buildKimiHeaders(deviceID), form, 15*time.Second)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 || strVal(data["device_code"]) == "" {
		return nil, fmt.Errorf("kimi device code request failed (%d): %s", status, raw)
	}
	userCode := strVal(data["user_code"])
	vURI := firstNonEmpty(strVal(data["verification_uri"]), spec.AuthorizeURL)
	vComplete := firstNonEmpty(strVal(data["verification_uri_complete"]), spec.AuthorizeURL+"?user_code="+url.QueryEscape(userCode))
	return &DeviceCodeData{
		DeviceCode:              strVal(data["device_code"]),
		UserCode:                userCode,
		VerificationURI:         vURI,
		VerificationURIComplete: vComplete,
		ExpiresIn:               firstPositive(intVal(data["expires_in"]), 300),
		Interval:                firstPositive(intVal(data["interval"]), 5),
		ExtraData:               map[string]any{"_kimiDeviceId": deviceID},
	}, nil
}

func pollKimiToken(ctx context.Context, spec ProviderSpec, deviceCode string, extra map[string]any) (*PollResult, error) {
	deviceID := strVal(extra["_kimiDeviceId"])
	form := url.Values{}
	form.Set("grant_type", "urn:ietf:params:oauth:grant-type:device_code")
	form.Set("client_id", spec.ClientID)
	form.Set("device_code", deviceCode)
	status, data, _, err := doFormPost(ctx, spec.TokenURL, buildKimiHeaders(deviceID), form, 15*time.Second)
	if err != nil {
		return nil, err
	}
	errCode := strVal(data["error"])
	if errCode == "authorization_pending" || errCode == "slow_down" {
		return &PollResult{Success: false, Pending: true, Error: errCode, ErrorDescription: strVal(data["error_description"])}, nil
	}
	accessTok := strVal(data["access_token"])
	if (status >= 200 && status < 300) && accessTok != "" {
		psd := map[string]any{"authMethod": "device_code"}
		if deviceID != "" {
			psd["deviceId"] = deviceID
		}
		return &PollResult{
			Success: true,
			Tokens: &TokenResult{
				AccessToken:          accessTok,
				RefreshToken:         strVal(data["refresh_token"]),
				ExpiresIn:            intVal(data["expires_in"]),
				ProviderSpecificData: psd,
			},
		}, nil
	}
	return &PollResult{
		Success:          false,
		Error:            firstNonEmpty(errCode, "no_access_token"),
		ErrorDescription: strVal(data["error_description"]),
	}, nil
}

func requestKiloDeviceCode(ctx context.Context, spec ProviderSpec) (*DeviceCodeData, error) {
	status, data, raw, err := doJSONRequest(ctx, http.MethodPost, spec.DeviceCodeURL, nil, map[string]any{}, 15*time.Second)
	if err != nil {
		return nil, err
	}
	if status == 429 {
		return nil, fmt.Errorf("too many pending authorization requests, please try again later")
	}
	if status < 200 || status >= 300 || strVal(data["code"]) == "" {
		return nil, fmt.Errorf("kilocode device auth initiation failed (%d): %s", status, raw)
	}
	c := strVal(data["code"])
	vURL := strVal(data["verificationUrl"])
	return &DeviceCodeData{
		DeviceCode:              c,
		UserCode:                c,
		VerificationURI:         vURL,
		VerificationURIComplete: vURL,
		ExpiresIn:               firstPositive(intVal(data["expiresIn"]), 300),
		Interval:                3,
	}, nil
}

func pollKiloToken(ctx context.Context, spec ProviderSpec, deviceCode string) (*PollResult, error) {
	status, data, _, err := doJSONRequest(ctx, http.MethodGet, spec.TokenURL+"/"+url.PathEscape(deviceCode), nil, nil, 15*time.Second)
	if err != nil {
		return nil, err
	}
	if status == 202 {
		return &PollResult{Success: false, Pending: true, Error: "authorization_pending"}, nil
	}
	if status == 403 {
		return &PollResult{Success: false, Error: "access_denied", ErrorDescription: "Authorization denied by user"}, nil
	}
	if status == 410 {
		return &PollResult{Success: false, Error: "expired_token", ErrorDescription: "Authorization code expired"}, nil
	}
	if status < 200 || status >= 300 {
		return &PollResult{Success: false, Error: "poll_failed", ErrorDescription: fmt.Sprintf("Poll failed (%d)", status)}, nil
	}
	if strVal(data["status"]) == "approved" && strVal(data["token"]) != "" {
		tok := strVal(data["token"])
		orgID := ""
		if st, prof, _, err := doJSONRequest(ctx, http.MethodGet, spec.UserInfoURL, map[string]string{
			"Authorization": "Bearer " + tok,
		}, nil, 8*time.Second); err == nil && st >= 200 && st < 300 {
			if orgs, ok := prof["organizations"].([]any); ok && len(orgs) > 0 {
				if first, ok := orgs[0].(map[string]any); ok {
					orgID = strVal(first["id"])
				}
			}
		}
		psd := map[string]any{}
		if orgID != "" {
			psd["orgId"] = orgID
		}
		return &PollResult{
			Success: true,
			Tokens: &TokenResult{
				AccessToken:          tok,
				Email:                strVal(data["userEmail"]),
				ProviderSpecificData: psd,
			},
		}, nil
	}
	return &PollResult{Success: false, Pending: true, Error: "authorization_pending"}, nil
}

func requestCodeBuddyDeviceCode(ctx context.Context, spec ProviderSpec, platformLabel, domain string) (*DeviceCodeData, error) {
	ua := "CLI/2.63.2 CodeBuddy/2.63.2"
	if platformLabel == "ide" {
		ua = "IDE/2.63.2 CodeBuddy/2.63.2"
	}
	status, body, raw, err := doJSONRequest(ctx, http.MethodPost, spec.DeviceCodeURL+"?platform="+url.QueryEscape(platformLabel), map[string]string{
		"User-Agent":         ua,
		"X-Requested-With":   "XMLHttpRequest",
		"X-Domain":           domain,
		"X-No-Authorization": "true",
		"X-No-User-Id":       "true",
		"X-Product":          "SaaS",
	}, map[string]any{}, 15*time.Second)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 || intVal(body["code"]) != 0 {
		return nil, fmt.Errorf("codebuddy state request failed (%d): %s", status, raw)
	}
	inner, _ := body["data"].(map[string]any)
	st := strVal(inner["state"])
	authURL := strVal(inner["authUrl"])
	if st == "" || authURL == "" {
		return nil, fmt.Errorf("codebuddy state error: missing state/authUrl")
	}
	return &DeviceCodeData{
		DeviceCode:      st,
		UserCode:        "",
		VerificationURI: authURL,
		ExpiresIn:       300,
		Interval:        5,
	}, nil
}

func pollCodeBuddyToken(ctx context.Context, spec ProviderSpec, deviceCode, platformLabel, domain string) (*PollResult, error) {
	ua := "CLI/2.63.2 CodeBuddy/2.63.2"
	if platformLabel == "ide" {
		ua = "IDE/2.63.2 CodeBuddy/2.63.2"
	}
	status, body, _, err := doJSONRequest(ctx, http.MethodGet, spec.TokenURL+"?state="+url.QueryEscape(deviceCode), map[string]string{
		"User-Agent":            ua,
		"X-Requested-With":      "XMLHttpRequest",
		"X-Domain":              domain,
		"X-No-Authorization":    "true",
		"X-No-User-Id":          "true",
		"X-No-Enterprise-Id":    "true",
		"X-No-Department-Info":  "true",
		"X-Product":             "SaaS",
	}, nil, 15*time.Second)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 || body == nil {
		return &PollResult{Success: false, Error: "request_failed"}, nil
	}
	codeNum := intVal(body["code"])
	if codeNum == 11217 {
		return &PollResult{Success: false, Pending: true, Error: "authorization_pending"}, nil
	}
	inner, _ := body["data"].(map[string]any)
	if codeNum == 0 && strVal(inner["accessToken"]) != "" {
		return &PollResult{
			Success: true,
			Tokens: &TokenResult{
				AccessToken:  strVal(inner["accessToken"]),
				RefreshToken: strVal(inner["refreshToken"]),
				ExpiresIn:    firstPositive(intVal(inner["expiresIn"]), 86400),
			},
		}, nil
	}
	return &PollResult{Success: false, Error: firstNonEmpty(strVal(body["msg"]), "unknown_error")}, nil
}

func requestQoderDeviceCode(ctx context.Context, spec ProviderSpec) (*DeviceCodeData, error) {
	verifier, challenge, _, err := GeneratePKCE(32)
	if err != nil {
		return nil, err
	}
	nonce := RandomUUID()
	machineID := RandomUUID()
	q := url.Values{}
	q.Set("challenge", challenge)
	q.Set("challenge_method", "S256")
	q.Set("machine_id", machineID)
	q.Set("nonce", nonce)
	return &DeviceCodeData{
		DeviceCode:              nonce,
		UserCode:                strings.ToUpper(nonce[:8]),
		VerificationURI:         spec.AuthorizeURL,
		VerificationURIComplete: spec.AuthorizeURL + "?" + q.Encode(),
		ExpiresIn:               300,
		Interval:                2,
		CodeVerifier:            verifier,
		ExtraData: map[string]any{
			"_qoderNonce":     nonce,
			"_qoderMachineId": machineID,
			"_qoderVerifier":  verifier,
		},
	}, nil
}

func pollQoderToken(ctx context.Context, spec ProviderSpec, deviceCode, codeVerifier string, extra map[string]any) (*PollResult, error) {
	nonce := firstNonEmpty(deviceCode, strVal(extra["_qoderNonce"]))
	verifier := firstNonEmpty(codeVerifier, strVal(extra["_qoderVerifier"]))
	if nonce == "" || verifier == "" {
		return &PollResult{Success: false, Error: "invalid_request", ErrorDescription: "Missing nonce/verifier"}, nil
	}
	pollURL := fmt.Sprintf("%s?nonce=%s&verifier=%s&challenge_method=S256", spec.DeviceCodeURL, url.QueryEscape(nonce), url.QueryEscape(verifier))
	status, body, raw, err := doJSONRequest(ctx, http.MethodGet, pollURL, map[string]string{
		"User-Agent": "Go-http-client/2.0",
	}, nil, 15*time.Second)
	if err != nil {
		return nil, err
	}
	if status == 202 || status == 404 {
		return &PollResult{Success: false, Pending: true, Error: "authorization_pending"}, nil
	}
	if status < 200 || status >= 300 || strVal(body["token"]) == "" {
		return &PollResult{Success: false, Error: "poll_failed", ErrorDescription: firstNonEmpty(strVal(body["message"]), raw)}, nil
	}
	tok := strVal(body["token"])
	userID := strVal(body["user_id"])
	var name, email, orgID string
	if ust, ui, _, err := doJSONRequest(ctx, http.MethodGet, spec.UserInfoURL, map[string]string{
		"Authorization": "Bearer " + tok,
		"User-Agent":    "Go-http-client/2.0",
	}, nil, 10*time.Second); err == nil && ust >= 200 && ust < 300 {
		name = firstNonEmpty(strVal(ui["name"]), strVal(ui["username"]))
		email = strVal(ui["email"])
		orgID = strVal(ui["organization_id"])
	}
	if email == "" && userID != "" {
		email = "qoder-user-" + userID
	}
	expIn := firstPositive(intVal(body["expires_in"]), 30*24*3600)
	return &PollResult{
		Success: true,
		Tokens: &TokenResult{
			AccessToken:  tok,
			RefreshToken: strVal(body["refresh_token"]),
			ExpiresIn:    expIn,
			Email:        email,
			DisplayName:  firstNonEmpty(name, email),
			ProviderSpecificData: map[string]any{
				"authMethod":     "device",
				"userId":         userID,
				"machineId":      strVal(extra["_qoderMachineId"]),
				"organizationId": orgID,
			},
		},
	}, nil
}

func requestGrokCLIDeviceCode(ctx context.Context, spec ProviderSpec) (*DeviceCodeData, error) {
	form := url.Values{}
	form.Set("client_id", spec.ClientID)
	form.Set("scope", spec.Scope)
	form.Set("referrer", "grok-build")
	status, data, raw, err := doFormPost(ctx, spec.DeviceCodeURL, map[string]string{
		"User-Agent": "grok-pager/0.2.93 grok-shell/0.2.93 (linux; x86_64)",
	}, form, 15*time.Second)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 || strVal(data["device_code"]) == "" {
		return nil, fmt.Errorf("grok-cli device code failed (%d): %s", status, raw)
	}
	return &DeviceCodeData{
		DeviceCode:              strVal(data["device_code"]),
		UserCode:                strVal(data["user_code"]),
		VerificationURI:         strVal(data["verification_uri"]),
		VerificationURIComplete: strVal(data["verification_uri_complete"]),
		ExpiresIn:               firstPositive(intVal(data["expires_in"]), 300),
		Interval:                firstPositive(intVal(data["interval"]), 5),
	}, nil
}

func pollGrokCLIToken(ctx context.Context, spec ProviderSpec, deviceCode string) (*PollResult, error) {
	form := url.Values{}
	form.Set("grant_type", "urn:ietf:params:oauth:grant-type:device_code")
	form.Set("device_code", deviceCode)
	form.Set("client_id", spec.ClientID)
	status, data, _, err := doFormPost(ctx, spec.TokenURL, map[string]string{
		"User-Agent": "grok-pager/0.2.93 grok-shell/0.2.93 (linux; x86_64)",
	}, form, 15*time.Second)
	if err != nil {
		return nil, err
	}
	errCode := strVal(data["error"])
	if errCode == "authorization_pending" || errCode == "slow_down" {
		return &PollResult{Success: false, Pending: true, Error: errCode, ErrorDescription: strVal(data["error_description"])}, nil
	}
	accessTok := strVal(data["access_token"])
	if status < 200 || status >= 300 || accessTok == "" {
		return &PollResult{Success: false, Error: firstNonEmpty(errCode, "no_access_token"), ErrorDescription: strVal(data["error_description"])}, nil
	}
	idTok := strVal(data["id_token"])
	var user map[string]any
	if ust, u, _, err := doJSONRequest(ctx, http.MethodGet, "https://cli-chat-proxy.grok.com/v1/user", map[string]string{
		"Authorization":        "Bearer " + accessTok,
		"User-Agent":           "grok-pager/0.2.93 grok-shell/0.2.93 (linux; x86_64)",
		"x-xai-token-auth":     "xai-grok-cli",
		"x-grok-client-version": "0.2.93",
	}, nil, 8*time.Second); err == nil && ust >= 200 && ust < 300 {
		user = u
	}
	email := firstNonEmpty(ExtractEmailFromJWT(idTok), ExtractEmailFromJWT(accessTok), strVal(user["email"]))
	userID := firstNonEmpty(strVal(user["userId"]), strVal(user["principalId"]))
	displayName := strings.TrimSpace(strVal(user["firstName"]) + " " + strVal(user["lastName"]))
	return &PollResult{
		Success: true,
		Tokens: &TokenResult{
			AccessToken:  accessTok,
			RefreshToken: strVal(data["refresh_token"]),
			IDToken:      idTok,
			ExpiresIn:    intVal(data["expires_in"]),
			Scope:        strVal(data["scope"]),
			Email:        email,
			DisplayName:  firstNonEmpty(displayName, email),
			ProviderSpecificData: map[string]any{
				"authMethod": "device_code",
				"email":      email,
				"userId":     userID,
			},
		},
	}, nil
}

func requestMuseDeviceCode(ctx context.Context, spec ProviderSpec) (*DeviceCodeData, error) {
	form := url.Values{}
	form.Set("client_id", spec.ClientID)
	status, data, raw, err := doFormPost(ctx, spec.DeviceCodeURL, map[string]string{
		"x-api-version": "1.0.0",
	}, form, 15*time.Second)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 || strVal(data["device_code"]) == "" {
		return nil, fmt.Errorf("muse device code failed (%d): %s", status, raw)
	}
	return &DeviceCodeData{
		DeviceCode:              strVal(data["device_code"]),
		UserCode:                strVal(data["user_code"]),
		VerificationURI:         strVal(data["verification_uri"]),
		VerificationURIComplete: strVal(data["verification_uri_complete"]),
		ExpiresIn:               firstPositive(intVal(data["expires_in"]), 300),
		Interval:                firstPositive(intVal(data["interval"]), 5),
	}, nil
}

func pollMuseToken(ctx context.Context, spec ProviderSpec, deviceCode string) (*PollResult, error) {
	form := url.Values{}
	form.Set("grant_type", "urn:ietf:params:oauth:grant-type:device_code")
	form.Set("device_code", deviceCode)
	form.Set("client_id", spec.ClientID)
	status, data, _, err := doFormPost(ctx, spec.TokenURL, map[string]string{
		"x-api-version": "1.0.0",
	}, form, 15*time.Second)
	if err != nil {
		return nil, err
	}
	errCode := strVal(data["error"])
	if errCode == "authorization_pending" || errCode == "slow_down" {
		return &PollResult{Success: false, Pending: true, Error: errCode, ErrorDescription: strVal(data["error_description"])}, nil
	}
	oauthAccess := strVal(data["access_token"])
	if status < 200 || status >= 300 || oauthAccess == "" {
		return &PollResult{Success: false, Error: firstNonEmpty(errCode, "no_access_token"), ErrorDescription: strVal(data["error_description"])}, nil
	}
	// Mint subscription Model API key (one-shot device code, retry transient 429/5xx).
	var kst int
	var kdata map[string]any
	var kraw string
	for attempt := 0; attempt < 3; attempt++ {
		kst, kdata, kraw, err = doJSONRequest(ctx, http.MethodPost, "https://api.meta.ai/muse-code/key", map[string]string{
			"Authorization": "Bearer " + oauthAccess,
			"x-api-version": "1.0.0",
		}, map[string]any{"onboard": true}, 15*time.Second)
		if err == nil && kst != 429 && kst < 500 {
			break
		}
		time.Sleep(time.Duration(attempt+1) * 3 * time.Second)
	}
	if err != nil {
		return &PollResult{Success: false, Fatal: true, Error: "exchange_failed", ErrorDescription: err.Error()}, nil
	}
	if kst < 200 || kst >= 300 || strVal(kdata["api_key"]) == "" {
		msg := firstNonEmpty(strVal(kdata["detail"]), strVal(kdata["title"]), kraw)
		return &PollResult{Success: false, Fatal: true, Error: "exchange_failed", ErrorDescription: "Muse Code key mint failed: " + msg}, nil
	}
	email := strings.ToLower(strVal(kdata["user_email"]))
	return &PollResult{
		Success: true,
		Tokens: &TokenResult{
			AccessToken: strVal(kdata["api_key"]),
			Email:       email,
			ProviderSpecificData: map[string]any{
				"authMethod":       "device_code",
				"subscriptionTier": strVal(kdata["subs_tier_name"]),
			},
		},
	}, nil
}

func requestNousDeviceCode(ctx context.Context, spec ProviderSpec) (*DeviceCodeData, error) {
	form := url.Values{}
	form.Set("client_id", spec.ClientID)
	form.Set("scope", spec.Scope)
	status, data, raw, err := doFormPost(ctx, spec.DeviceCodeURL, nil, form, 15*time.Second)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 || strVal(data["device_code"]) == "" {
		return nil, fmt.Errorf("nous device code failed (%d): %s", status, raw)
	}
	return &DeviceCodeData{
		DeviceCode:              strVal(data["device_code"]),
		UserCode:                strVal(data["user_code"]),
		VerificationURI:         strVal(data["verification_uri"]),
		VerificationURIComplete: strVal(data["verification_uri_complete"]),
		ExpiresIn:               firstPositive(intVal(data["expires_in"]), 300),
		Interval:                firstPositive(intVal(data["interval"]), 5),
	}, nil
}

func pollNousToken(ctx context.Context, spec ProviderSpec, deviceCode string) (*PollResult, error) {
	form := url.Values{}
	form.Set("grant_type", "urn:ietf:params:oauth:grant-type:device_code")
	form.Set("client_id", spec.ClientID)
	form.Set("device_code", deviceCode)
	status, data, _, err := doFormPost(ctx, spec.TokenURL, nil, form, 15*time.Second)
	if err != nil {
		return nil, err
	}
	errCode := strVal(data["error"])
	if errCode == "authorization_pending" || errCode == "slow_down" {
		return &PollResult{Success: false, Pending: true, Error: errCode, ErrorDescription: strVal(data["error_description"])}, nil
	}
	accessTok := strVal(data["access_token"])
	if status < 200 || status >= 300 || accessTok == "" {
		return &PollResult{Success: false, Error: firstNonEmpty(errCode, "no_access_token"), ErrorDescription: strVal(data["error_description"])}, nil
	}
	apiKey := accessTok
	psd := map[string]any{"inferenceBaseUrl": "https://inference-api.nousresearch.com/v1"}
	if kst, kd, _, err := doJSONRequest(ctx, http.MethodPost, "https://portal.nousresearch.com/api/oauth/agent-key", map[string]string{
		"Authorization": "Bearer " + accessTok,
	}, map[string]any{"min_ttl_seconds": 7200}, 10*time.Second); err == nil && kst >= 200 && kst < 300 {
		if ak := strVal(kd["api_key"]); ak != "" {
			apiKey = ak
			psd["agentKeyId"] = strVal(kd["key_id"])
			psd["agentKeyExpiresAt"] = strVal(kd["expires_at"])
		}
	}
	return &PollResult{
		Success: true,
		Tokens: &TokenResult{
			AccessToken:          accessTok,
			RefreshToken:         strVal(data["refresh_token"]),
			ExpiresIn:            intVal(data["expires_in"]),
			Scope:                strVal(data["scope"]),
			APIKey:               apiKey,
			ProviderSpecificData: psd,
		},
	}, nil
}

func requestZCodeDeviceCode(ctx context.Context, spec ProviderSpec, providerID string) (*DeviceCodeData, error) {
	pollToken := RandomHex(32)
	status, payload, raw, err := doJSONRequest(ctx, http.MethodPost, spec.DeviceCodeURL, map[string]string{
		"Authorization": "Bearer " + pollToken,
	}, map[string]any{"provider": "zai"}, 20*time.Second)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, fmt.Errorf("zcode init failed (%d): %s", status, raw)
	}
	inner, _ := payload["data"].(map[string]any)
	flowID := strVal(inner["flow_id"])
	authURL := strVal(inner["authorize_url"])
	if flowID == "" || authURL == "" {
		return nil, fmt.Errorf("zcode init missing flow_id/authorize_url: %s", strVal(payload["msg"]))
	}
	return &DeviceCodeData{
		DeviceCode:      flowID,
		UserCode:        "",
		VerificationURI: authURL,
		ExpiresIn:       300,
		Interval:        firstPositive(intVal(inner["poll_interval_sec"]), 3),
		ExtraData: map[string]any{
			"_zcodePollToken": pollToken,
			"_zcodeFamily":    "zai",
			"_providerId":     providerID,
		},
	}, nil
}

func pollZCodeToken(ctx context.Context, spec ProviderSpec, providerID, deviceCode string, extra map[string]any) (*PollResult, error) {
	pollToken := strVal(extra["_zcodePollToken"])
	if pollToken == "" {
		return &PollResult{Success: false, Error: "access_denied", ErrorDescription: "Missing ZCode poll token"}, nil
	}
	status, payload, _, err := doJSONRequest(ctx, http.MethodGet, spec.TokenURL+"/"+url.PathEscape(deviceCode), map[string]string{
		"Authorization": "Bearer " + pollToken,
	}, nil, 15*time.Second)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 || payload == nil {
		return &PollResult{Success: false, Error: "access_denied", ErrorDescription: fmt.Sprintf("ZCode poll failed (%d)", status)}, nil
	}
	inner, _ := payload["data"].(map[string]any)
	st := strVal(inner["status"])
	switch st {
	case "pending":
		return &PollResult{Success: false, Pending: true, Error: "authorization_pending"}, nil
	case "failed":
		return &PollResult{Success: false, Error: "access_denied", ErrorDescription: "ZCode authorization failed or cancelled"}, nil
	case "ready":
	default:
		return &PollResult{Success: false, Pending: true, Error: "authorization_pending"}, nil
	}

	userMap, _ := inner["user"].(map[string]any)
	zaiMap, _ := inner["zai"].(map[string]any)
	zaiAccess := firstNonEmpty(strVal(zaiMap["access_token"]), strVal(zaiMap["accessToken"]), strVal(inner["accessToken"]), strVal(inner["access_token"]))
	zcodeJWT := strVal(inner["token"])
	email := strVal(userMap["email"])
	name := strVal(userMap["name"])
	userID := strVal(userMap["user_id"])

	if providerID == "glm" && zaiAccess != "" {
		if planKey, err := resolveGLMPlanAPIKey(ctx, zaiAccess); err == nil && planKey != "" {
			return &PollResult{
				Success: true,
				Tokens: &TokenResult{
					AccessToken:  planKey,
					RefreshToken: firstNonEmpty(strVal(zaiMap["refresh_token"]), zaiAccess),
					ExpiresIn:    7200,
					Email:        email,
					DisplayName:  firstNonEmpty(name, email),
					ProviderSpecificData: map[string]any{
						"authMethod": "cli_poll",
						"family":     "zai",
						"username":   name,
						"userId":     userID,
					},
				},
			}, nil
		}
	}

	tok := firstNonEmpty(zcodeJWT, zaiAccess)
	if tok == "" {
		return &PollResult{Success: false, Error: "access_denied", ErrorDescription: "ZCode poll response missing token"}, nil
	}
	return &PollResult{
		Success: true,
		Tokens: &TokenResult{
			AccessToken:  tok,
			RefreshToken: strVal(zaiMap["refresh_token"]),
			ExpiresIn:    7200,
			Email:        email,
			DisplayName:  firstNonEmpty(name, email),
			ProviderSpecificData: map[string]any{
				"authMethod":  "cli_poll",
				"family":      "zai",
				"accountUUID": userID,
				"deviceId":    RandomUUID(),
			},
		},
	}, nil
}

func resolveGLMPlanAPIKey(ctx context.Context, zaiAccessToken string) (string, error) {
	st, bizLogin, _, err := doJSONRequest(ctx, http.MethodPost, "https://api.z.ai/api/auth/z/login", nil, map[string]any{"token": zaiAccessToken}, 10*time.Second)
	if err != nil || st < 200 || st >= 300 {
		return "", fmt.Errorf("z.ai business login failed")
	}
	bizInner, _ := bizLogin["data"].(map[string]any)
	if bizInner == nil {
		bizInner = bizLogin
	}
	bizTok := firstNonEmpty(strVal(bizInner["access_token"]), strVal(bizInner["accessToken"]))
	if bizTok == "" {
		return "", fmt.Errorf("missing business access_token")
	}
	authHdr := map[string]string{"Authorization": "Bearer " + bizTok}
	cst, custWrap, _, err := doJSONRequest(ctx, http.MethodGet, "https://api.z.ai/api/biz/customer/getCustomerInfo", authHdr, nil, 10*time.Second)
	if err != nil || cst < 200 || cst >= 300 {
		return "", fmt.Errorf("getCustomerInfo failed")
	}
	custData, _ := custWrap["data"].(map[string]any)
	orgs, _ := custData["organizations"].([]any)
	var orgID, projID string
	for _, o := range orgs {
		om, ok := o.(map[string]any)
		if !ok {
			continue
		}
		projs, _ := om["projects"].([]any)
		for _, p := range projs {
			pm, ok := p.(map[string]any)
			if !ok {
				continue
			}
			if strVal(pm["projectType"]) != "2" && strVal(om["organizationId"]) != "" && strVal(pm["projectId"]) != "" {
				orgID = strVal(om["organizationId"])
				projID = strVal(pm["projectId"])
				break
			}
		}
		if orgID != "" {
			break
		}
	}
	if orgID == "" || projID == "" {
		return "", fmt.Errorf("no default z.ai org/project found")
	}
	listURL := fmt.Sprintf("https://api.z.ai/api/biz/v1/organization/%s/projects/%s/api_keys", url.PathEscape(orgID), url.PathEscape(projID))
	_, keysWrap, _, err := doJSONRequest(ctx, http.MethodGet, listURL, authHdr, nil, 10*time.Second)
	if err != nil {
		return "", err
	}
	var apiKey string
	if items, ok := keysWrap["data"].([]any); ok {
		for _, it := range items {
			if m, ok := it.(map[string]any); ok && strVal(m["name"]) == "zcode-api-key" {
				apiKey = strVal(m["apiKey"])
				break
			}
		}
	}
	if apiKey == "" {
		_, crWrap, _, err := doJSONRequest(ctx, http.MethodPost, listURL, authHdr, map[string]any{"name": "zcode-api-key"}, 10*time.Second)
		if err == nil {
			if crData, ok := crWrap["data"].(map[string]any); ok {
				apiKey = strVal(crData["apiKey"])
			}
		}
	}
	if apiKey == "" {
		return "", fmt.Errorf("missing z.ai apiKey")
	}
	_, cpWrap, _, err := doJSONRequest(ctx, http.MethodGet, listURL+"/copy/"+url.PathEscape(apiKey), authHdr, nil, 10*time.Second)
	if err != nil {
		return "", err
	}
	cpData, _ := cpWrap["data"].(map[string]any)
	secret := strVal(cpData["secretKey"])
	if secret == "" {
		return "", fmt.Errorf("missing secretKey")
	}
	return apiKey + "." + secret, nil
}

func requestMiniMaxDeviceCode(ctx context.Context, spec ProviderSpec, codeChallenge string) (*DeviceCodeData, error) {
	if codeChallenge == "" {
		return nil, fmt.Errorf("MiniMax Code sign-in requires a PKCE code challenge")
	}
	form := url.Values{}
	form.Set("client_id", spec.ClientID)
	form.Set("scope", spec.Scope)
	form.Set("audience", spec.Audience)
	form.Set("code_challenge", codeChallenge)
	form.Set("code_challenge_method", "S256")
	status, body, raw, err := doFormPost(ctx, spec.DeviceCodeURL, nil, form, 25*time.Second)
	if err != nil {
		return nil, err
	}
	userCode := strVal(body["user_code"])
	deviceCode := strVal(body["device_code"])
	uri := firstNonEmpty(strVal(body["verification_uri_complete"]), strVal(body["verification_uri"]), strVal(body["verification_url"]))
	if userCode == "" || uri == "" {
		return nil, fmt.Errorf("MiniMax device code response unusable (HTTP %d): %s", status, raw)
	}
	pollByUser := deviceCode == ""
	if pollByUser {
		deviceCode = userCode
	}
	interval := firstPositive(intVal(body["interval"]), 5)
	if pollByUser && interval >= 60 {
		interval = interval / 1000
		if interval < 1 {
			interval = 5
		}
	}
	return &DeviceCodeData{
		DeviceCode:      deviceCode,
		UserCode:        userCode,
		VerificationURI: uri,
		ExpiresIn:       firstPositive(intVal(body["expires_in"]), 600),
		Interval:        interval,
		ExtraData:       map[string]any{"_minimaxPollByUser": pollByUser},
	}, nil
}

func pollMiniMaxToken(ctx context.Context, spec ProviderSpec, deviceCode, codeVerifier string, extra map[string]any) (*PollResult, error) {
	form := url.Values{}
	form.Set("grant_type", "urn:ietf:params:oauth:grant-type:device_code")
	if byUser, _ := extra["_minimaxPollByUser"].(bool); byUser {
		form.Set("user_code", deviceCode)
	} else {
		form.Set("device_code", deviceCode)
	}
	form.Set("client_id", spec.ClientID)
	form.Set("code_verifier", codeVerifier)
	_, body, _, err := doFormPost(ctx, spec.TokenURL, nil, form, 25*time.Second)
	if err != nil {
		return nil, err
	}
	st := strVal(body["status"])
	switch st {
	case "pending":
		return &PollResult{Success: false, Pending: true, Error: "authorization_pending"}, nil
	case "slow_down":
		return &PollResult{Success: false, Pending: true, Error: "slow_down"}, nil
	case "denied", "access_denied":
		return &PollResult{Success: false, Error: "access_denied"}, nil
	case "expired", "expired_token":
		return &PollResult{Success: false, Error: "expired_token"}, nil
	}
	if errCode := strVal(body["error"]); errCode != "" {
		return &PollResult{Success: false, Pending: errCode == "authorization_pending" || errCode == "slow_down", Error: errCode, ErrorDescription: strVal(body["error_description"])}, nil
	}
	accessTok := strVal(body["access_token"])
	if accessTok == "" {
		return &PollResult{Success: false, Pending: true, Error: "authorization_pending"}, nil
	}
	return &PollResult{
		Success: true,
		Tokens: &TokenResult{
			AccessToken:  accessTok,
			RefreshToken: strVal(body["refresh_token"]),
			ExpiresIn:    firstPositive(intVal(body["expires_in"]), 3600),
		},
	}, nil
}

// ---------- OpenCode Console (OpenCode Go / OpenCode Zen) ----------

const opencodeConsoleServer = "https://opencode.ai/console"
const opencodeConsoleUA = "opencode/1.18.31"

func opencodeAbsoluteURL(val, server string) string {
	v := strings.TrimSpace(val)
	if v == "" {
		return ""
	}
	if strings.HasPrefix(v, "http://") || strings.HasPrefix(v, "https://") {
		return v
	}
	return strings.TrimRight(server, "/") + "/" + strings.TrimLeft(v, "/")
}

func requestOpenCodeDeviceCode(ctx context.Context, spec ProviderSpec) (*DeviceCodeData, error) {
	status, data, raw, err := doJSONRequest(ctx, http.MethodPost, spec.DeviceCodeURL, map[string]string{
		"User-Agent": opencodeConsoleUA,
	}, map[string]any{
		"client_id":          spec.ClientID,
		"supports_org_scope": true,
	}, 20*time.Second)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 || strVal(data["device_code"]) == "" {
		return nil, fmt.Errorf("OpenCode device sign-in failed (HTTP %d): %s", status, raw)
	}
	vURI := opencodeAbsoluteURL(strVal(data["verification_uri"]), opencodeConsoleServer)
	vComplete := opencodeAbsoluteURL(firstNonEmpty(strVal(data["verification_uri_complete"]), vURI), opencodeConsoleServer)
	return &DeviceCodeData{
		DeviceCode:              strVal(data["device_code"]),
		UserCode:                strVal(data["user_code"]),
		VerificationURI:         vURI,
		VerificationURIComplete: vComplete,
		ExpiresIn:               firstPositive(intVal(data["expires_in"]), 600),
		Interval:                firstPositive(intVal(data["interval"]), 5),
	}, nil
}

func pollOpenCodeToken(ctx context.Context, spec ProviderSpec, deviceCode string) (*PollResult, error) {
	status, data, raw, err := doJSONRequest(ctx, http.MethodPost, spec.TokenURL, map[string]string{
		"User-Agent": opencodeConsoleUA,
	}, map[string]any{
		"grant_type":  "urn:ietf:params:oauth:grant-type:device_code",
		"device_code": deviceCode,
		"client_id":   spec.ClientID,
	}, 20*time.Second)
	if err != nil {
		return &PollResult{Success: false, Pending: true, Error: "poll_failed", ErrorDescription: err.Error()}, nil
	}
	if errCode := strVal(data["error"]); errCode != "" {
		return &PollResult{
			Success:          false,
			Pending:          errCode == "authorization_pending" || errCode == "slow_down",
			Error:            errCode,
			ErrorDescription: strVal(data["error_description"]),
		}, nil
	}
	if status < 200 || status >= 300 || strVal(data["access_token"]) == "" {
		return &PollResult{
			Success:          false,
			Error:            fmt.Sprintf("HTTP %d", status),
			ErrorDescription: raw,
		}, nil
	}

	accessTok := strVal(data["access_token"])
	hdrs := map[string]string{
		"Authorization": "Bearer " + accessTok,
		"User-Agent":    opencodeConsoleUA,
	}
	var userEmail, accountID, orgID, orgName string
	if st, user, _, uErr := doJSONRequest(ctx, http.MethodGet, opencodeConsoleServer+"/api/user", hdrs, nil, 10*time.Second); uErr == nil && st >= 200 && st < 300 {
		userEmail = strVal(user["email"])
		accountID = strVal(user["id"])
	}

	psd := map[string]any{
		"authMethod": "oauth",
		"server":     opencodeConsoleServer,
	}
	if accountID != "" {
		psd["accountId"] = accountID
	}
	if oid := strVal(data["org_id"]); oid != "" {
		orgID = oid
		psd["orgId"] = orgID
	}
	if orgName != "" {
		psd["orgName"] = orgName
	}

	return &PollResult{
		Success: true,
		Tokens: &TokenResult{
			AccessToken:          accessTok,
			RefreshToken:         strVal(data["refresh_token"]),
			ExpiresIn:            firstPositive(intVal(data["expires_in"]), 3600),
			Email:                userEmail,
			DisplayName:          userEmail,
			ProviderSpecificData: psd,
		},
	}, nil
}
