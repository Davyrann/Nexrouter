package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"nexroute/internal/oauth"
	"nexroute/internal/storage"
)

func (s *Server) handleOAuthGetAction(w http.ResponseWriter, r *http.Request) {
	provider := chi.URLParam(r, "provider")
	action := chi.URLParam(r, "action")

	switch action {
	case "authorize":
		redirectURI := strings.TrimSpace(r.URL.Query().Get("redirect_uri"))
		if redirectURI == "" {
			redirectURI = "http://localhost:8080/callback"
		}
		meta := map[string]string{
			"clientId": r.URL.Query().Get("clientId"),
			"baseUrl":  r.URL.Query().Get("baseUrl"),
			"systemId": r.URL.Query().Get("systemId"),
		}
		if oauth.NormalizeProviderName(provider) == "zed" && meta["systemId"] == "" {
			meta["systemId"] = oauth.ReadZedSystemID()
		}
		data, err := oauth.GenerateAuthData(r.Context(), provider, redirectURI, meta)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, data)
	case "poll-proxy":
		state := strings.TrimSpace(r.URL.Query().Get("state"))
		if state == "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "Missing state parameter"})
			return
		}
		writeJSON(w, http.StatusOK, s.oauthProxy.PollStatus(state))
	default:
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "Unknown OAuth GET action"})
	}
}

func (s *Server) handleOAuthPostAction(w http.ResponseWriter, r *http.Request) {
	provider := chi.URLParam(r, "provider")
	action := chi.URLParam(r, "action")
	norm := oauth.NormalizeProviderName(provider)

	var body map[string]any
	if err := decodeJSON(r, &body); err != nil {
		body = map[string]any{}
	}

	switch action {
	case "device-code":
		codeChallenge := strFromMap(body, "codeChallenge")
		opts := map[string]string{
			"region":     strFromMap(body, "region"),
			"startUrl":   strFromMap(body, "startUrl"),
			"authMethod": strFromMap(body, "authMethod"),
		}
		dc, err := oauth.RequestDeviceCode(r.Context(), provider, codeChallenge, opts)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, dc)

	case "poll":
		deviceCode := strFromMap(body, "deviceCode")
		if deviceCode == "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "Missing deviceCode"})
			return
		}
		codeVerifier := strFromMap(body, "codeVerifier")
		reconnectID := strFromMap(body, "reconnectConnectionId")
		extraData, _ := body["extraData"].(map[string]any)

		res, err := oauth.PollForToken(r.Context(), provider, deviceCode, codeVerifier, extraData)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		if res.Success && res.Tokens != nil {
			conn, err := oauth.SaveOAuthConnection(s.db, norm, res.Tokens, reconnectID)
			if err != nil {
				status := http.StatusInternalServerError
				if strings.Contains(err.Error(), "not found") {
					status = http.StatusNotFound
				}
				writeJSON(w, status, map[string]any{"error": err.Error()})
				return
			}
			s.logBuf.Infof("OAUTH", "connected %s (%s)", conn.Name, conn.Provider)
			writeJSON(w, http.StatusOK, map[string]any{
				"success": true,
				"connection": map[string]any{
					"id":          conn.ID,
					"provider":    conn.Provider,
					"email":       conn.Email,
					"displayName": conn.Name,
				},
			})
			return
		}
		writeJSON(w, http.StatusOK, res)

	case "exchange":
		code := strFromMap(body, "code")
		redirectURI := strFromMap(body, "redirectUri")
		codeVerifier := strFromMap(body, "codeVerifier")
		state := strFromMap(body, "state")
		systemID := strFromMap(body, "systemId")
		reconnectID := strFromMap(body, "reconnectConnectionId")
		metaMap := map[string]string{}
		if m, ok := body["meta"].(map[string]any); ok {
			for k, v := range m {
				if sv, ok := v.(string); ok {
					metaMap[k] = sv
				}
			}
		}
		if systemID != "" {
			metaMap["systemId"] = systemID
		}

		// Codex raw JWT token paste fallback (access token starting with eyJ).
		if strings.HasPrefix(code, "eyJ") && strings.Contains(code, ".") && norm == "codex" {
			email, acctID, planType := oauth.ExtractCodexAccountInfo(code)
			psd := map[string]any{"authMethod": "access_token"}
			if acctID != "" {
				psd["chatgptAccountId"] = acctID
			}
			if planType != "" {
				psd["chatgptPlanType"] = planType
			}
			tokRes := &oauth.TokenResult{
				AccessToken:          code,
				AuthType:             "access_token",
				Email:                email,
				DisplayName:          email,
				ProviderSpecificData: psd,
			}
			conn, err := oauth.SaveOAuthConnection(s.db, norm, tokRes, reconnectID)
			if err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"success": true,
				"connection": map[string]any{
					"id":          conn.ID,
					"provider":    conn.Provider,
					"email":       conn.Email,
					"displayName": conn.Name,
				},
			})
			return
		}

		if code == "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "Missing authorization code"})
			return
		}

		tokRes, err := oauth.ExchangeTokens(r.Context(), provider, code, redirectURI, codeVerifier, state, metaMap)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		conn, err := oauth.SaveOAuthConnection(s.db, norm, tokRes, reconnectID)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		s.logBuf.Infof("OAUTH", "connected %s (%s)", conn.Name, conn.Provider)
		writeJSON(w, http.StatusOK, map[string]any{
			"success": true,
			"connection": map[string]any{
				"id":          conn.ID,
				"provider":    conn.Provider,
				"email":       conn.Email,
				"displayName": conn.Name,
			},
		})

	case "start-proxy":
		meta := map[string]string{
			"reconnectConnectionId": strFromMap(body, "reconnectConnectionId"),
		}
		port, payload, err := s.oauthProxy.StartProxy(context.Background(), provider, meta)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		payload["port"] = port
		writeJSON(w, http.StatusOK, payload)

	case "register-session":
		state := strFromMap(body, "state")
		codeVerifier := strFromMap(body, "codeVerifier")
		redirectURI := strFromMap(body, "redirectUri")
		systemID := strFromMap(body, "systemId")
		reconnectID := strFromMap(body, "reconnectConnectionId")
		if state == "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "Missing state"})
			return
		}
		s.oauthProxy.RegisterSession(provider, state, codeVerifier, redirectURI, systemID, reconnectID)
		writeJSON(w, http.StatusOK, map[string]any{"success": true})

	case "stop-proxy":
		s.oauthProxy.StopProxy(provider)
		writeJSON(w, http.StatusOK, map[string]any{"success": true})

	case "paste-callback":
		state := strFromMap(body, "state")
		pasted := firstStr(strFromMap(body, "url"), strFromMap(body, "pasted"), strFromMap(body, "code"))
		if state == "" || pasted == "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "state and callback URL are required"})
			return
		}
		sess, err := s.oauthProxy.PasteCallback(r.Context(), provider, state, pasted)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		resp := map[string]any{
			"success": true,
			"status":  sess.Status,
		}
		if sess.Status == "authorizing" && sess.AuthorizeURL != "" {
			resp["authorizeUrl"] = sess.AuthorizeURL
		}
		if sess.Status == "done" {
			resp["connection"] = map[string]any{
				"id":          sess.SavedConnectionID,
				"provider":    sess.Provider,
				"email":       sess.SavedConnectionEmail,
				"displayName": sess.SavedDisplayName,
			}
		}
		writeJSON(w, http.StatusOK, resp)

	case "manual-code":
		code := strFromMap(body, "code")
		state := strFromMap(body, "state")
		if code == "" || state == "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "code and state are required"})
			return
		}
		raw := code
		if !strings.Contains(raw, "code=") {
			raw = fmt.Sprintf("http://127.0.0.1/?code=%s&state=%s", url.QueryEscape(code), url.QueryEscape(state))
		}
		sess, err := s.oauthProxy.PasteCallback(r.Context(), provider, state, raw)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"success": true,
			"connection": map[string]any{
				"id":          sess.SavedConnectionID,
				"provider":    sess.Provider,
				"email":       sess.SavedConnectionEmail,
				"displayName": sess.SavedDisplayName,
			},
		})

	case "detect-ide":
		ide := firstStr(strFromMap(body, "ide"), provider)
		installed, idePath := oauth.DetectLocalIDE(ide)
		writeJSON(w, http.StatusOK, map[string]any{"installed": installed, "found": installed, "path": idePath})

	default:
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "Unknown OAuth action"})
	}
}

func (s *Server) handleGitLabPAT(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Token   string `json:"token"`
		BaseURL string `json:"baseUrl"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "Invalid request body"})
		return
	}
	token := strings.TrimSpace(body.Token)
	if token == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "Personal Access Token is required"})
		return
	}
	base := strings.TrimRight(strings.TrimSpace(body.BaseURL), "/")
	if base == "" {
		base = "https://gitlab.com"
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, base+"/api/v4/user", nil)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	req.Header.Set("Private-Token", token)
	req.Header.Set("Accept", "application/json")
	resp, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error()})
		return
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1024*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "GitLab token verification failed: " + string(raw)})
		return
	}
	var user map[string]any
	_ = json.Unmarshal(raw, &user)
	email := firstStr(strFromMap(user, "email"), strFromMap(user, "public_email"))
	displayName := firstStr(strFromMap(user, "name"), strFromMap(user, "username"), email, "GitLab Duo")
	conn, err := oauth.SaveOAuthConnection(s.db, "gitlab", &oauth.TokenResult{
		AccessToken: token,
		AuthType:    "oauth",
		Email:       email,
		DisplayName: displayName,
		ProviderSpecificData: map[string]any{
			"username": strFromMap(user, "username"),
			"email":    email,
			"name":     strFromMap(user, "name"),
			"baseUrl":  base,
			"authKind": "personal_access_token",
		},
	}, "")
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "connection": connectionToDTO(conn)})
}

func (s *Server) handleIFlowCookie(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Cookie string `json:"cookie"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "Invalid request body"})
		return
	}
	cookie := strings.TrimSpace(body.Cookie)
	if cookie == "" || !strings.Contains(cookie, "BXAuth=") {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "Cookie must contain BXAuth=..."})
		return
	}
	if !strings.HasSuffix(cookie, ";") {
		cookie += ";"
	}
	client := &http.Client{Timeout: 15 * time.Second}
	getReq, _ := http.NewRequestWithContext(r.Context(), http.MethodGet, "https://platform.iflow.cn/api/openapi/apikey", nil)
	getReq.Header.Set("Cookie", cookie)
	getReq.Header.Set("Accept", "application/json, text/plain, */*")
	getReq.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")
	getResp, err := client.Do(getReq)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error()})
		return
	}
	defer getResp.Body.Close()
	getRaw, _ := io.ReadAll(io.LimitReader(getResp.Body, 1024*1024))
	if getResp.StatusCode < 200 || getResp.StatusCode >= 300 {
		writeJSON(w, getResp.StatusCode, map[string]any{"error": "Failed to fetch iFlow API key info: " + string(getRaw)})
		return
	}
	var getRes struct {
		Success bool   `json:"success"`
		Message string `json:"message"`
		Data    struct {
			Name string `json:"name"`
		} `json:"data"`
	}
	if err := json.Unmarshal(getRaw, &getRes); err != nil || !getRes.Success || getRes.Data.Name == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": firstStr(getRes.Message, "Missing name in iFlow API key info")})
		return
	}

	postPayload, _ := json.Marshal(map[string]string{"name": getRes.Data.Name})
	postReq, _ := http.NewRequestWithContext(r.Context(), http.MethodPost, "https://platform.iflow.cn/api/openapi/apikey", strings.NewReader(string(postPayload)))
	postReq.Header.Set("Cookie", cookie)
	postReq.Header.Set("Content-Type", "application/json")
	postReq.Header.Set("Origin", "https://platform.iflow.cn")
	postReq.Header.Set("Referer", "https://platform.iflow.cn/")
	postResp, err := client.Do(postReq)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error()})
		return
	}
	defer postResp.Body.Close()
	postRaw, _ := io.ReadAll(io.LimitReader(postResp.Body, 1024*1024))
	if postResp.StatusCode < 200 || postResp.StatusCode >= 300 {
		writeJSON(w, postResp.StatusCode, map[string]any{"error": "Failed to refresh iFlow API key: " + string(postRaw)})
		return
	}
	var postRes struct {
		Success bool   `json:"success"`
		Message string `json:"message"`
		Data    struct {
			Name       string `json:"name"`
			APIKey     string `json:"apiKey"`
			ExpireTime string `json:"expireTime"`
		} `json:"data"`
	}
	if err := json.Unmarshal(postRaw, &postRes); err != nil || !postRes.Success || postRes.Data.APIKey == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": firstStr(postRes.Message, "Missing API key in iFlow response")})
		return
	}

	bxVal := ""
	for _, part := range strings.Split(cookie, ";") {
		p := strings.TrimSpace(part)
		if strings.HasPrefix(p, "BXAuth=") {
			bxVal = p + ";"
			break
		}
	}
	if bxVal == "" {
		bxVal = cookie
	}
	connName := firstStr(postRes.Data.Name, getRes.Data.Name, "iFlow Cookie")
	conn, err := oauth.SaveOAuthConnection(s.db, "iflow", &oauth.TokenResult{
		APIKey:      postRes.Data.APIKey,
		AuthType:    "cookie",
		Name:        connName,
		DisplayName: connName,
		Email:       connName,
		ProviderSpecificData: map[string]any{
			"cookie":     bxVal,
			"expireTime": postRes.Data.ExpireTime,
		},
	}, "")
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "connection": connectionToDTO(conn)})
}

func (s *Server) handleCursorAutoImport(w http.ResponseWriter, r *http.Request) {
	res, err := oauth.AutoImportCursor()
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"found": false, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"found":       true,
		"accessToken": res.AccessToken,
		"machineId":   strFromMap(res.ProviderSpecificData, "machineId"),
		"email":       res.Email,
	})
}

func (s *Server) handleCursorImport(w http.ResponseWriter, r *http.Request) {
	var body struct {
		AccessToken string `json:"accessToken"`
		MachineID   string `json:"machineId"`
		GhostMode   *bool  `json:"ghostMode"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "Invalid JSON body"})
		return
	}
	ghost := true
	if body.GhostMode != nil {
		ghost = *body.GhostMode
	}
	res, err := oauth.ValidateCursorImport(body.AccessToken, body.MachineID, "", "", ghost)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	conn, err := oauth.SaveOAuthConnection(s.db, "cursor", res, "")
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "connection": connectionToDTO(conn)})
}

func (s *Server) handleZedAutoImport(w http.ResponseWriter, r *http.Request) {
	res, err := oauth.AutoImportZed(r.Context())
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"found": false, "error": err.Error()})
		return
	}
	conn, err := oauth.SaveOAuthConnection(s.db, "zed", res, "")
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"found": true, "success": true, "connection": connectionToDTO(conn)})
}

func (s *Server) handleZedImport(w http.ResponseWriter, r *http.Request) {
	var body struct {
		UserID      string `json:"userId"`
		AccessToken string `json:"accessToken"`
		SystemID    string `json:"systemId"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "Invalid JSON body"})
		return
	}
	sysID := strings.TrimSpace(body.SystemID)
	if sysID == "" {
		sysID = oauth.ReadZedSystemID()
	}
	res, err := oauth.ImportZedCredentials(r.Context(), body.UserID, body.AccessToken, sysID)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	conn, err := oauth.SaveOAuthConnection(s.db, "zed", res, "")
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "connection": connectionToDTO(conn)})
}

func (s *Server) handleKiroAutoImport(w http.ResponseWriter, r *http.Request) {
	res, err := oauth.AutoImportKiro(r.Context())
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"found": false, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"found":        true,
		"refreshToken": res.RefreshToken,
		"email":        res.Email,
	})
}

func (s *Server) handleKiroImport(w http.ResponseWriter, r *http.Request) {
	var body struct {
		RefreshToken string `json:"refreshToken"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "Invalid JSON body"})
		return
	}
	res, err := oauth.ImportKiroRefreshToken(r.Context(), body.RefreshToken)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	conn, err := oauth.SaveOAuthConnection(s.db, "kiro", res, "")
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "connection": connectionToDTO(conn)})
}

func (s *Server) handleKiroImportCLIProxy(w http.ResponseWriter, r *http.Request) {
	rawBytes, err := io.ReadAll(io.LimitReader(r.Body, 1024*1024))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "Failed to read request body"})
		return
	}
	var wrapper struct {
		AuthJSON string `json:"authJson"`
	}
	rawStr := string(rawBytes)
	if json.Unmarshal(rawBytes, &wrapper) == nil && strings.TrimSpace(wrapper.AuthJSON) != "" {
		rawStr = wrapper.AuthJSON
	}
	res, err := oauth.NormalizeKiroExternalIdp(rawStr)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	conn, err := oauth.SaveOAuthConnection(s.db, "kiro", res, "")
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "connection": connectionToDTO(conn)})
}

func (s *Server) handleKiroAPIKey(w http.ResponseWriter, r *http.Request) {
	var body struct {
		APIKey string `json:"apiKey"`
		Region string `json:"region"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "Invalid JSON body"})
		return
	}
	res, err := oauth.ValidateKiroAPIKey(r.Context(), body.APIKey, body.Region)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	conn, err := oauth.SaveOAuthConnection(s.db, "kiro", res, "")
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "connection": connectionToDTO(conn)})
}

func (s *Server) handleKiroSocialStart(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Provider string `json:"provider"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "Invalid JSON body"})
		return
	}
	verifier, challenge, state, err := oauth.GeneratePKCE(32)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	authURL := oauth.BuildKiroSocialLoginURL(body.Provider, challenge, state)
	writeJSON(w, http.StatusOK, map[string]any{
		"authUrl":      authURL,
		"codeVerifier": verifier,
		"state":        state,
	})
}

func (s *Server) handleKiroSocialExchange(w http.ResponseWriter, r *http.Request) {
	var body struct {
		CallbackURL  string `json:"callbackUrl"`
		Code         string `json:"code"`
		CodeVerifier string `json:"codeVerifier"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "Invalid JSON body"})
		return
	}
	code := strings.TrimSpace(body.Code)
	if code == "" && body.CallbackURL != "" {
		if vals, ok := oauth.ParseQueryFromPastedURL(body.CallbackURL); ok {
			code = vals.Get("code")
		}
	}
	if code == "" || strings.TrimSpace(body.CodeVerifier) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "code (or callbackUrl) and codeVerifier are required"})
		return
	}
	res, err := oauth.ExchangeKiroSocialCode(r.Context(), code, body.CodeVerifier)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	conn, err := oauth.SaveOAuthConnection(s.db, "kiro", res, "")
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "connection": connectionToDTO(conn)})
}

func (s *Server) handleXiaomiMimoAutoImport(w http.ResponseWriter, r *http.Request) {
	res, err := oauth.AutoImportXiaomiMimo()
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"found": false, "error": err.Error()})
		return
	}
	conn, err := oauth.SaveOAuthConnection(s.db, "xiaomi-mimo", res, "")
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"found": true, "success": true, "connection": connectionToDTO(conn)})
}

func (s *Server) handleXiaomiMimoAPIKey(w http.ResponseWriter, r *http.Request) {
	var body struct {
		APIKey  string `json:"apiKey"`
		Name    string `json:"name"`
		BaseURL string `json:"baseUrl"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "Invalid JSON body"})
		return
	}
	valid, msg := oauth.ValidateXiaomiMimoKey(r.Context(), body.APIKey, body.BaseURL)
	if !valid {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": firstStr(msg, "Invalid Xiaomi MiMo API key")})
		return
	}
	baseURL := firstStr(strings.TrimRight(strings.TrimSpace(body.BaseURL), "/"), "https://api.xiaomimimo.com/v1")
	connName := firstStr(strings.TrimSpace(body.Name), "Xiaomi MiMo")
	conn, err := oauth.SaveOAuthConnection(s.db, "xiaomi-mimo", &oauth.TokenResult{
		APIKey:      strings.TrimSpace(body.APIKey),
		AuthType:    "apikey",
		Name:        connName,
		DisplayName: connName,
		ProviderSpecificData: map[string]any{
			"baseUrl": baseURL,
		},
	}, "")
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "connection": connectionToDTO(conn)})
}

func (s *Server) handleCodexBulkImport(w http.ResponseWriter, r *http.Request) {
	accounts, err := decodeBulkAccountsPayload(r)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	results := make([]map[string]any, 0, len(accounts))
	successCount := 0
	failedCount := 0

	for i, raw := range accounts {
		accessTok := firstStr(strFromMap(raw, "accessToken"), strFromMap(raw, "access_token"))
		refreshTok := firstStr(strFromMap(raw, "refreshToken"), strFromMap(raw, "refresh_token"))
		idTok := firstStr(strFromMap(raw, "idToken"), strFromMap(raw, "id_token"))
		if accessTok == "" {
			failedCount++
			results = append(results, map[string]any{"index": i, "ok": false, "error": "Missing accessToken"})
			continue
		}
		email := strFromMap(raw, "email")
		psd, _ := raw["providerSpecificData"].(map[string]any)
		if psd == nil {
			psd = map[string]any{}
		}
		jEmail, acctID, planType := oauth.ExtractCodexAccountInfo(firstStr(idTok, accessTok))
		if email == "" {
			email = jEmail
		}
		if acctID != "" && strFromMap(psd, "chatgptAccountId") == "" {
			psd["chatgptAccountId"] = acctID
		}
		if planType != "" && strFromMap(psd, "chatgptPlanType") == "" {
			psd["chatgptPlanType"] = planType
		}
		conn, err := s.db.CreateProviderConnection(storage.ProviderConnection{
			ID:                   uuid.NewString(),
			Provider:             "codex",
			AuthType:             "oauth",
			Name:                 firstStr(strFromMap(raw, "name"), email, fmt.Sprintf("Codex %d", i+1)),
			Email:                email,
			AccessToken:          accessTok,
			RefreshToken:         refreshTok,
			IDToken:              idTok,
			ExpiresAt:            strFromMap(raw, "expiresAt"),
			Priority:             1,
			IsActive:             true,
			TestStatus:           "active",
			ProviderSpecificData: psd,
		})
		if err != nil {
			failedCount++
			results = append(results, map[string]any{"index": i, "ok": false, "error": err.Error()})
			continue
		}
		successCount++
		results = append(results, map[string]any{"index": i, "ok": true, "id": conn.ID})
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": successCount, "failed": failedCount, "results": results})
}

func (s *Server) handleGrokCLIBulkImport(w http.ResponseWriter, r *http.Request) {
	accounts, err := decodeBulkAccountsPayload(r)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	results := make([]map[string]any, 0, len(accounts))
	successCount := 0
	failedCount := 0

	for i, raw := range accounts {
		accessTok := firstStr(strFromMap(raw, "access_token"), strFromMap(raw, "accessToken"))
		refreshTok := firstStr(strFromMap(raw, "refresh_token"), strFromMap(raw, "refreshToken"))
		idTok := firstStr(strFromMap(raw, "id_token"), strFromMap(raw, "idToken"))
		if accessTok == "" {
			failedCount++
			results = append(results, map[string]any{"index": i, "ok": false, "error": "Missing access_token / accessToken"})
			continue
		}
		email := firstStr(strFromMap(raw, "email"), oauth.ExtractEmailFromJWT(idTok), oauth.ExtractEmailFromJWT(accessTok))
		psd := map[string]any{"authMethod": "device_code"}
		if extra, ok := raw["providerSpecificData"].(map[string]any); ok {
			for k, v := range extra {
				psd[k] = v
			}
		}
		conn, err := s.db.CreateProviderConnection(storage.ProviderConnection{
			ID:                   uuid.NewString(),
			Provider:             "grok-cli",
			AuthType:             "oauth",
			Name:                 firstStr(strFromMap(raw, "displayName"), strFromMap(raw, "name"), email, fmt.Sprintf("Grok CLI %d", i+1)),
			Email:                email,
			AccessToken:          accessTok,
			RefreshToken:         refreshTok,
			IDToken:              idTok,
			ExpiresAt:            firstStr(strFromMap(raw, "expires_at"), strFromMap(raw, "expiresAt")),
			Priority:             1,
			IsActive:             true,
			TestStatus:           "active",
			ProviderSpecificData: psd,
		})
		if err != nil {
			failedCount++
			results = append(results, map[string]any{"index": i, "ok": false, "error": err.Error()})
			continue
		}
		successCount++
		results = append(results, map[string]any{"index": i, "ok": true, "id": conn.ID, "email": conn.Email})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"total":   len(accounts),
		"success": successCount,
		"failed":  failedCount,
		"results": results,
	})
}

func decodeBulkAccountsPayload(r *http.Request) ([]map[string]any, error) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, 8*1024*1024))
	if err != nil {
		return nil, err
	}
	var arr []map[string]any
	if json.Unmarshal(raw, &arr) == nil && len(arr) > 0 {
		return arr, nil
	}
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil {
		return nil, fmt.Errorf("invalid JSON body: %w", err)
	}
	if wrapped, ok := obj["accounts"].([]any); ok {
		out := make([]map[string]any, 0, len(wrapped))
		for _, item := range wrapped {
			if m, ok := item.(map[string]any); ok {
				out = append(out, m)
			}
		}
		if len(out) == 0 {
			return nil, fmt.Errorf("no accounts provided")
		}
		return out, nil
	}
	return []map[string]any{obj}, nil
}

func strFromMap(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	if s, ok := m[key].(string); ok {
		return strings.TrimSpace(s)
	}
	return ""
}

func (s *Server) handleAdcodeAuth(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Action   string `json:"action"`
		Email    string `json:"email"`
		Password string `json:"password"`
		Token    string `json:"token"`
		State    string `json:"state"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "Invalid JSON body"})
		return
	}
	action := strings.ToLower(strings.TrimSpace(body.Action))
	if action == "" {
		action = "login"
	}

	switch action {
	case "github-start", "start":
		sess, err := oauth.StartAdcodeGitHubSession(r.Context())
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, sess)

	case "github-poll", "poll":
		res, err := oauth.PollAdcodeGitHubSession(r.Context(), body.State)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		if res.Success && res.Tokens != nil {
			conn, err := oauth.SaveOAuthConnection(s.db, "adcode", res.Tokens, "")
			if err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"status":     "done",
				"success":    true,
				"connection": connectionToDTO(conn),
			})
			return
		}
		if res.Pending {
			writeJSON(w, http.StatusOK, map[string]any{
				"status":      "pending",
				"pending":     true,
				"intervalSec": res.RetryAfter,
			})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"status": "error",
			"error":  res.Error,
		})

	case "login":
		res, err := oauth.AdcodeLogin(r.Context(), body.Email, body.Password)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		conn, err := oauth.SaveOAuthConnection(s.db, "adcode", res, "")
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"success": true, "connection": connectionToDTO(conn)})

	case "register":
		res, verificationSent, err := oauth.AdcodeRegister(r.Context(), body.Email, body.Password)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		conn, err := oauth.SaveOAuthConnection(s.db, "adcode", res, "")
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		msg := "Account created and connected."
		if verificationSent {
			msg = "Account created! A verification link has been sent to your email. Click the link to activate model quota."
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"success":          true,
			"verificationSent": verificationSent,
			"message":          msg,
			"connection":       connectionToDTO(conn),
		})

	case "token":
		res, err := oauth.AdcodeImportToken(r.Context(), body.Token)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		conn, err := oauth.SaveOAuthConnection(s.db, "adcode", res, "")
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"success": true, "connection": connectionToDTO(conn)})

	default:
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "Unknown ADCode action"})
	}
}

func firstStr(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
