package httpapi

import (
	"archive/zip"
	"bytes"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"regexp"
	"strings"
	"time"

	"nexroute/internal/router"
	"nexroute/internal/storage"
)

const cloudflareRelayWorkerCode = `
export default {
  async fetch(request, env, ctx) {
    const target = request.headers.get("x-relay-target");
    const relayPath = request.headers.get("x-relay-path") || "/";
    if (!target) {
      return new Response(JSON.stringify({ error: "Missing x-relay-target header" }), {
        status: 400,
        headers: { "content-type": "application/json" },
      });
    }
    const targetUrl = target.replace(/\/$/, "") + relayPath;
    const newRequestInit = {
      method: request.method,
      headers: new Headers(request.headers),
    };
    if (request.method !== "GET" && request.method !== "HEAD") {
      newRequestInit.body = request.body;
      newRequestInit.duplex = "half";
    }
    newRequestInit.headers.delete("x-relay-target");
    newRequestInit.headers.delete("x-relay-path");
    newRequestInit.headers.delete("host");
    try {
      const response = await fetch(targetUrl, newRequestInit);
      return new Response(response.body, {
        status: response.status,
        headers: response.headers,
      });
    } catch (error) {
      return new Response(JSON.stringify({ error: error.message }), {
        status: 502,
        headers: { "content-type": "application/json" },
      });
    }
  },
};
`

const vercelRelayFunctionCode = `
export const config = { runtime: "edge" };

export default async function handler(req) {
  const target = req.headers.get("x-relay-target");
  const relayPath = req.headers.get("x-relay-path") || "/";
  if (!target) {
    return new Response(JSON.stringify({ error: "Missing x-relay-target header" }), {
      status: 400,
      headers: { "content-type": "application/json" },
    });
  }
  const targetUrl = target.replace(/\/$/, "") + relayPath;
  const rawHeaders = {};
  for (const [k, v] of req.headers.entries()) rawHeaders[k] = v;
  delete rawHeaders["x-relay-target"];
  delete rawHeaders["x-relay-path"];
  delete rawHeaders["host"];

  const response = await fetch(targetUrl, {
    method: req.method,
    headers: rawHeaders,
    body: req.method !== "GET" && req.method !== "HEAD" ? req.body : undefined,
    duplex: "half",
  });
  return new Response(response.body, {
    status: response.status,
    headers: response.headers,
  });
}
`

const denoRelayCode = `Deno.serve(async (request) => {
  const target = request.headers.get("x-relay-target");
  const relayPath = request.headers.get("x-relay-path") || "/";
  if (!target) {
    return new Response(JSON.stringify({ error: "Missing x-relay-target header" }), {
      status: 400,
      headers: { "content-type": "application/json" },
    });
  }
  const targetUrl = target.replace(/\/$/, "") + relayPath;
  const newHeaders = new Headers(request.headers);
  newHeaders.delete("x-relay-target");
  newHeaders.delete("x-relay-path");
  newHeaders.delete("host");
  const init = { method: request.method, headers: newHeaders };
  if (request.method !== "GET" && request.method !== "HEAD") {
    init.body = request.body;
    init.duplex = "half";
  }
  try {
    const response = await fetch(targetUrl, init);
    return new Response(response.body, {
      status: response.status,
      headers: response.headers,
    });
  } catch (error) {
    return new Response(JSON.stringify({ error: error.message }), {
      status: 502,
      headers: { "content-type": "application/json" },
    });
  }
});`

const netlifyRelayFunctionCode = `exports.handler = async (event) => {
  const headers = {};
  for (const [k, v] of Object.entries(event.headers || {})) {
    headers[k.toLowerCase()] = v;
  }
  const target = headers["x-relay-target"];
  const relayPath = headers["x-relay-path"] || "/";
  if (!target) {
    return {
      statusCode: 400,
      headers: { "content-type": "application/json" },
      body: JSON.stringify({ error: "Missing x-relay-target header" }),
    };
  }
  const targetUrl = target.replace(/\/$/, "") + relayPath;
  const forwardHeaders = { ...event.headers };
  for (const k of Object.keys(forwardHeaders)) {
    const lower = k.toLowerCase();
    if (lower === "x-relay-target" || lower === "x-relay-path" || lower === "host") {
      delete forwardHeaders[k];
    }
  }
  try {
    const upstream = await fetch(targetUrl, {
      method: event.httpMethod,
      headers: forwardHeaders,
      body: event.httpMethod !== "GET" && event.httpMethod !== "HEAD" && event.body
        ? (event.isBase64Encoded ? Buffer.from(event.body, "base64") : event.body)
        : undefined,
    });
    const responseHeaders = {};
    upstream.headers.forEach((value, key) => { responseHeaders[key] = value; });
    const contentType = upstream.headers.get("content-type") || "";
    const isText = /^(text\/|[^;]*json|[^;]*event-stream|[^;]*javascript|[^;]*xml|[^;]*urlencoded)/i.test(contentType);
    const rawBody = await upstream.arrayBuffer();
    const responseBody = isText ? Buffer.from(rawBody).toString("utf8") : Buffer.from(rawBody).toString("base64");
    return {
      statusCode: upstream.status,
      headers: responseHeaders,
      body: responseBody,
      isBase64Encoded: !isText,
    };
  } catch (error) {
    return {
      statusCode: 502,
      headers: { "content-type": "application/json" },
      body: JSON.stringify({ error: error.message || "Relay fetch failed" }),
    };
  }
};`

func (s *Server) handleHarvestProxies(w http.ResponseWriter, r *http.Request) {
	if s.engine == nil {
		writeError(w, http.StatusServiceUnavailable, "engine unavailable", "unavailable")
		return
	}
	if r.Method == http.MethodGet {
		writeJSON(w, http.StatusOK, s.engine.GetHarvestStatus())
		return
	}
	var body struct {
		Action              string `json:"action"`
		TargetCount         int    `json:"targetCount"`
		LoopIntervalMinutes int    `json:"loopIntervalMinutes"`
	}
	_ = decodeJSON(r, &body)
	if strings.EqualFold(strings.TrimSpace(body.Action), "stop") {
		st := s.engine.StopHarvest()
		writeJSON(w, http.StatusOK, st)
		return
	}
	st := s.engine.StartHarvest(body.TargetCount, body.LoopIntervalMinutes)
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleAutoScanProxies(w http.ResponseWriter, r *http.Request) {
	if s.engine == nil {
		writeError(w, http.StatusServiceUnavailable, "engine unavailable", "unavailable")
		return
	}
	if r.Method == http.MethodGet {
		writeJSON(w, http.StatusOK, s.engine.GetAutoScanStatus())
		return
	}
	var body struct {
		Action   string `json:"action"`
		Interval int    `json:"interval"`
	}
	_ = decodeJSON(r, &body)
	if strings.EqualFold(strings.TrimSpace(body.Action), "stop") {
		st := s.engine.StopAutoScan()
		writeJSON(w, http.StatusOK, st)
		return
	}
	st := s.engine.StartAutoScan(body.Interval)
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handlePruneDeadProxies(w http.ResponseWriter, r *http.Request) {
	if s.engine == nil {
		writeError(w, http.StatusServiceUnavailable, "engine unavailable", "unavailable")
		return
	}
	deleted, err := s.engine.PruneDeadProxies()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success":      true,
		"deletedCount": deleted,
		"message":      fmt.Sprintf("Pruned %d dead proxy pool(s)", deleted),
	})
}

func (s *Server) handleBulkProxyPools(w http.ResponseWriter, r *http.Request) {
	var body struct {
		IDs      []string `json:"ids"`
		All      bool     `json:"all"`
		IsActive *bool    `json:"isActive"`
	}
	_ = decodeJSON(r, &body)

	if r.Method == http.MethodPatch {
		if body.IsActive == nil {
			writeError(w, http.StatusBadRequest, "isActive is required", "bad_request")
			return
		}
		updated := 0
		for _, id := range body.IDs {
			p, err := s.db.GetProxyPool(id)
			if err != nil || p == nil {
				continue
			}
			p.IsActive = *body.IsActive
			if _, err := s.db.UpdateProxyPool(*p); err == nil {
				updated++
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"count": updated})
		return
	}

	// DELETE
	ids := body.IDs
	if body.All {
		allPools, err := s.db.ListProxyPools(false)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
			return
		}
		ids = make([]string, 0, len(allPools))
		for _, p := range allPools {
			ids = append(ids, p.ID)
		}
	}
	bound := s.boundProxyCounts()
	blocked := 0
	for _, id := range ids {
		if bound[id] > 0 {
			blocked++
		}
	}
	if blocked > 0 {
		writeError(w, http.StatusConflict, fmt.Sprintf("%d proxy pool(s) still bound to connections", blocked), "in_use")
		return
	}
	deleted := 0
	for _, id := range ids {
		if err := s.db.DeleteProxyPool(id); err == nil {
			deleted++
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"deletedCount": deleted})
}

func (s *Server) handleBatchImportProxyPools(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Text     string `json:"text"`
		SkipTest bool   `json:"skipTest"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload", "bad_request")
		return
	}
	lines := strings.Split(body.Text, "\n")
	existingPools, _ := s.db.ListProxyPools(false)
	seenURLs := make(map[string]struct{}, len(existingPools))
	for _, p := range existingPools {
		seenURLs[strings.ToLower(strings.TrimSpace(p.URL))] = struct{}{}
	}

	added := 0
	skipped := 0
	for i, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		proxyURL := line
		name := fmt.Sprintf("Manual-Proxy-%d", i+1)
		if strings.Contains(line, "|") {
			parts := strings.SplitN(line, "|", 2)
			if strings.TrimSpace(parts[0]) != "" && strings.TrimSpace(parts[1]) != "" {
				name = strings.TrimSpace(parts[0])
				proxyURL = strings.TrimSpace(parts[1])
			}
		} else if !strings.Contains(proxyURL, "://") {
			proxyURL = "http://" + proxyURL
		}
		lowURL := strings.ToLower(strings.TrimSpace(proxyURL))
		if _, dup := seenURLs[lowURL]; dup {
			skipped++
			continue
		}
		seenURLs[lowURL] = struct{}{}

		status := "unknown"
		var latency int64
		var egressIP, loc, lastTested string
		if !body.SkipTest {
			ok, lat, ip, region, _ := router.ProbeProxyURL(r.Context(), proxyURL, "", "", 4*time.Second)
			if !ok {
				skipped++
				continue
			}
			status = "active"
			latency = lat
			egressIP = ip
			loc = region
			lastTested = time.Now().UTC().Format(time.RFC3339Nano)
		}
		_, err := s.db.CreateProxyPool(storage.ProxyPool{
			Name:         name,
			URL:          proxyURL,
			Source:       "manual",
			EgressIP:     egressIP,
			Location:     loc,
			IsActive:     true,
			TestStatus:   status,
			LatencyMs:    latency,
			LastTestedAt: lastTested,
		})
		if err == nil {
			added++
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"added":   added,
		"skipped": skipped,
	})
}

func (s *Server) handleDeployCloudflareRelay(w http.ResponseWriter, r *http.Request) {
	var body struct {
		AccountID   string `json:"accountId"`
		APIToken    string `json:"apiToken"`
		ProjectName string `json:"projectName"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload", "bad_request")
		return
	}
	accountID := strings.TrimSpace(body.AccountID)
	apiToken := strings.TrimSpace(body.APIToken)
	projectName := strings.TrimSpace(body.ProjectName)
	if accountID == "" || apiToken == "" {
		writeError(w, http.StatusBadRequest, "Cloudflare Account ID and API Token are required", "bad_request")
		return
	}
	if projectName == "" {
		projectName = fmt.Sprintf("relay-%x", time.Now().Unix())
	}

	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)

	idxHeader := make(textproto.MIMEHeader)
	idxHeader.Set("Content-Disposition", `form-data; name="index.js"; filename="index.js"`)
	idxHeader.Set("Content-Type", "application/javascript+module")
	p1, err := mw.CreatePart(idxHeader)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "multipart_error")
		return
	}
	_, _ = p1.Write([]byte(cloudflareRelayWorkerCode))

	metaHeader := make(textproto.MIMEHeader)
	metaHeader.Set("Content-Disposition", `form-data; name="metadata"; filename="metadata.json"`)
	metaHeader.Set("Content-Type", "application/json")
	p2, _ := mw.CreatePart(metaHeader)
	metaJSON, _ := json.Marshal(map[string]any{
		"main_module":        "index.js",
		"compatibility_date": "2024-03-20",
		"observability":      map[string]any{"enabled": true},
	})
	_, _ = p2.Write(metaJSON)
	_ = mw.Close()

	scriptURL := fmt.Sprintf("https://api.cloudflare.com/client/v4/accounts/%s/workers/scripts/%s", accountID, projectName)
	client := &http.Client{Timeout: 25 * time.Second}
	uploadReq, _ := http.NewRequestWithContext(r.Context(), http.MethodPut, scriptURL, &buf)
	uploadReq.Header.Set("Authorization", "Bearer "+apiToken)
	uploadReq.Header.Set("Content-Type", mw.FormDataContentType())
	uploadResp, err := client.Do(uploadReq)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error(), "cloudflare_error")
		return
	}
	uploadBody, _ := io.ReadAll(io.LimitReader(uploadResp.Body, 16384))
	uploadResp.Body.Close()
	if uploadResp.StatusCode < 200 || uploadResp.StatusCode >= 300 {
		writeError(w, uploadResp.StatusCode, "Cloudflare upload failed: "+string(uploadBody), "cloudflare_error")
		return
	}

	// Enable subdomain
	subReq, _ := http.NewRequestWithContext(r.Context(), http.MethodPost, scriptURL+"/subdomain", strings.NewReader(`{"enabled":true}`))
	subReq.Header.Set("Authorization", "Bearer "+apiToken)
	subReq.Header.Set("Content-Type", "application/json")
	if subResp, err := client.Do(subReq); err == nil {
		subResp.Body.Close()
	}

	// Fetch workers.dev subdomain
	getSubReq, _ := http.NewRequestWithContext(r.Context(), http.MethodGet, fmt.Sprintf("https://api.cloudflare.com/client/v4/accounts/%s/workers/subdomain", accountID), nil)
	getSubReq.Header.Set("Authorization", "Bearer "+apiToken)
	getSubResp, err := client.Do(getSubReq)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error(), "cloudflare_error")
		return
	}
	subBytes, _ := io.ReadAll(io.LimitReader(getSubResp.Body, 8192))
	getSubResp.Body.Close()
	var subParsed struct {
		Result struct {
			Subdomain string `json:"subdomain"`
		} `json:"result"`
	}
	_ = json.Unmarshal(subBytes, &subParsed)
	if subParsed.Result.Subdomain == "" {
		writeError(w, http.StatusBadRequest, "Worker uploaded but failed to retrieve workers.dev subdomain", "cloudflare_error")
		return
	}

	deployURL := fmt.Sprintf("https://%s.%s.workers.dev", projectName, subParsed.Result.Subdomain)
	pool, err := s.db.CreateProxyPool(storage.ProxyPool{
		Name:       projectName,
		URL:        deployURL,
		Protocol:   "cloudflare",
		Source:     "relay",
		IsActive:   true,
		TestStatus: "active",
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"proxyPool": proxyPoolToDTO(pool, 0),
		"deployUrl": deployURL,
	})
}

func (s *Server) handleDeployVercelRelay(w http.ResponseWriter, r *http.Request) {
	var body struct {
		VercelToken string `json:"vercelToken"`
		ProjectName string `json:"projectName"`
		Count       int    `json:"count"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload", "bad_request")
		return
	}
	token := strings.TrimSpace(body.VercelToken)
	if token == "" {
		writeError(w, http.StatusBadRequest, "Vercel API token is required", "bad_request")
		return
	}
	baseName := strings.TrimSpace(body.ProjectName)
	if baseName == "" {
		baseName = fmt.Sprintf("relay-%x", time.Now().Unix())
	}
	count := body.Count
	if count <= 0 {
		count = 1
	}
	if count > 10 {
		count = 10
	}

	client := &http.Client{Timeout: 25 * time.Second}
	var deployed []map[string]any
	for i := 0; i < count; i++ {
		projName := baseName
		if count > 1 {
			projName = fmt.Sprintf("%s-%d", baseName, i+1)
		}
		vercelCfg, _ := json.Marshal(map[string]any{
			"rewrites": []map[string]string{{"source": "/(.*)", "destination": "/api/relay"}},
		})
		pkgJSON, _ := json.Marshal(map[string]string{"name": projName, "version": "1.0.0"})
		reqBody, _ := json.Marshal(map[string]any{
			"name": projName,
			"files": []map[string]string{
				{"file": "api/relay.js", "data": vercelRelayFunctionCode},
				{"file": "package.json", "data": string(pkgJSON)},
				{"file": "vercel.json", "data": string(vercelCfg)},
			},
			"projectSettings": map[string]any{"framework": nil},
			"target":          "production",
		})
		req, _ := http.NewRequestWithContext(r.Context(), http.MethodPost, "https://api.vercel.com/v13/deployments", bytes.NewReader(reqBody))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			if len(deployed) == 0 {
				writeError(w, http.StatusBadGateway, err.Error(), "vercel_error")
				return
			}
			break
		}
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 16384))
		resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			if len(deployed) == 0 {
				writeError(w, resp.StatusCode, "Vercel deployment failed: "+string(raw), "vercel_error")
				return
			}
			break
		}
		var parsed struct {
			URL   string   `json:"url"`
			Alias []string `json:"alias"`
		}
		_ = json.Unmarshal(raw, &parsed)
		deployURL := parsed.URL
		if len(parsed.Alias) > 0 && parsed.Alias[0] != "" {
			deployURL = parsed.Alias[0]
		}
		if deployURL != "" && !strings.HasPrefix(deployURL, "http") {
			deployURL = "https://" + deployURL
		}
		if deployURL == "" {
			deployURL = fmt.Sprintf("https://%s.vercel.app", projName)
		}
		pool, err := s.db.CreateProxyPool(storage.ProxyPool{
			Name:       projName,
			URL:        deployURL,
			Protocol:   "vercel",
			Source:     "relay",
			IsActive:   true,
			TestStatus: "active",
		})
		if err == nil {
			deployed = append(deployed, proxyPoolToDTO(pool, 0))
		}
	}
	writeJSON(w, http.StatusCreated, map[string]any{"proxyPools": deployed, "count": len(deployed)})
}

func (s *Server) handleDeployDenoRelay(w http.ResponseWriter, r *http.Request) {
	var body struct {
		DenoToken   string `json:"denoToken"`
		OrgDomain   string `json:"orgDomain"`
		ProjectName string `json:"projectName"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload", "bad_request")
		return
	}
	token := strings.TrimSpace(body.DenoToken)
	orgDomain := strings.TrimSpace(body.OrgDomain)
	projName := strings.TrimSpace(body.ProjectName)
	if token == "" || orgDomain == "" {
		writeError(w, http.StatusBadRequest, "Deno token and organization domain are required", "bad_request")
		return
	}
	if projName == "" {
		projName = fmt.Sprintf("relay-%x", time.Now().Unix())
	}
	client := &http.Client{Timeout: 25 * time.Second}
	createPayload, _ := json.Marshal(map[string]any{
		"slug":   projName,
		"labels": map[string]string{"custom.kind": "nexrouter-relay"},
		"config": map[string]any{
			"install": "deno install",
			"runtime": map[string]string{"type": "dynamic", "entrypoint": "main.ts"},
		},
	})
	createReq, _ := http.NewRequestWithContext(r.Context(), http.MethodPost, "https://api.deno.com/v2/apps", bytes.NewReader(createPayload))
	createReq.Header.Set("Authorization", "Bearer "+token)
	createReq.Header.Set("Content-Type", "application/json")
	createResp, err := client.Do(createReq)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error(), "deno_error")
		return
	}
	createBytes, _ := io.ReadAll(io.LimitReader(createResp.Body, 16384))
	createResp.Body.Close()
	if createResp.StatusCode < 200 || createResp.StatusCode >= 300 {
		writeError(w, createResp.StatusCode, "Deno create app failed: "+string(createBytes), "deno_error")
		return
	}
	var appParsed struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(createBytes, &appParsed)

	deployPayload, _ := json.Marshal(map[string]any{
		"assets": map[string]any{
			"main.ts": map[string]string{"kind": "file", "content": denoRelayCode, "encoding": "utf-8"},
		},
	})
	depReq, _ := http.NewRequestWithContext(r.Context(), http.MethodPost, fmt.Sprintf("https://api.deno.com/v2/apps/%s/deploy", appParsed.ID), bytes.NewReader(deployPayload))
	depReq.Header.Set("Authorization", "Bearer "+token)
	depReq.Header.Set("Content-Type", "application/json")
	depResp, err := client.Do(depReq)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error(), "deno_error")
		return
	}
	depBytes, _ := io.ReadAll(io.LimitReader(depResp.Body, 16384))
	depResp.Body.Close()
	if depResp.StatusCode < 200 || depResp.StatusCode >= 300 {
		writeError(w, depResp.StatusCode, "Deno deploy failed: "+string(depBytes), "deno_error")
		return
	}

	deployURL := fmt.Sprintf("https://%s.%s.deno.net", projName, orgDomain)
	pool, err := s.db.CreateProxyPool(storage.ProxyPool{
		Name:       projName,
		URL:        deployURL,
		Protocol:   "deno",
		Source:     "relay",
		IsActive:   true,
		TestStatus: "active",
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"proxyPool": proxyPoolToDTO(pool, 0),
		"deployUrl": deployURL,
	})
}

var netlifySiteCleanPattern = regexp.MustCompile(`[^a-z0-9-]+`)

func (s *Server) handleDeployNetlifyRelay(w http.ResponseWriter, r *http.Request) {
	var body struct {
		NetlifyToken string `json:"netlifyToken"`
		ProjectName  string `json:"projectName"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload", "bad_request")
		return
	}
	token := strings.TrimSpace(body.NetlifyToken)
	if token == "" {
		writeError(w, http.StatusBadRequest, "Netlify API token is required", "bad_request")
		return
	}
	siteName := strings.Trim(netlifySiteCleanPattern.ReplaceAllString(strings.ToLower(strings.TrimSpace(body.ProjectName)), "-"), "-")
	if siteName == "" {
		siteName = fmt.Sprintf("relay-%x", time.Now().Unix())
	}

	client := &http.Client{Timeout: 25 * time.Second}
	siteReqPayload, _ := json.Marshal(map[string]string{"name": siteName})
	siteReq, _ := http.NewRequestWithContext(r.Context(), http.MethodPost, "https://api.netlify.com/api/v1/sites", bytes.NewReader(siteReqPayload))
	siteReq.Header.Set("Authorization", "Bearer "+token)
	siteReq.Header.Set("Content-Type", "application/json")
	siteResp, err := client.Do(siteReq)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error(), "netlify_error")
		return
	}
	siteBytes, _ := io.ReadAll(io.LimitReader(siteResp.Body, 16384))
	siteResp.Body.Close()
	if siteResp.StatusCode < 200 || siteResp.StatusCode >= 300 {
		writeError(w, siteResp.StatusCode, "Netlify create site failed: "+string(siteBytes), "netlify_error")
		return
	}
	var siteParsed struct {
		ID     string `json:"id"`
		SSLURL string `json:"ssl_url"`
		URL    string `json:"url"`
	}
	_ = json.Unmarshal(siteBytes, &siteParsed)
	baseSiteURL := siteParsed.SSLURL
	if baseSiteURL == "" {
		baseSiteURL = siteParsed.URL
	}

	// Build minimal ZIP containing relay.js
	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)
	fw, _ := zw.Create("relay.js")
	_, _ = fw.Write([]byte(netlifyRelayFunctionCode))
	_ = zw.Close()
	zipBytes := zipBuf.Bytes()

	indexHTML := []byte("<!doctype html><html><head><meta charset=\"utf-8\"><title>Nexrouter Relay</title></head><body>OK</body></html>")
	sha1Sum := sha1.Sum(indexHTML)
	sha256Sum := sha256.Sum256(zipBytes)
	fileHex := hex.EncodeToString(sha1Sum[:])
	fnHex := hex.EncodeToString(sha256Sum[:])

	depPayload, _ := json.Marshal(map[string]any{
		"files":     map[string]string{"/index.html": fileHex},
		"functions": map[string]string{"relay": fnHex},
	})
	depReq, _ := http.NewRequestWithContext(r.Context(), http.MethodPost, fmt.Sprintf("https://api.netlify.com/api/v1/sites/%s/deploys", siteParsed.ID), bytes.NewReader(depPayload))
	depReq.Header.Set("Authorization", "Bearer "+token)
	depReq.Header.Set("Content-Type", "application/json")
	depResp, err := client.Do(depReq)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error(), "netlify_error")
		return
	}
	depBytes, _ := io.ReadAll(io.LimitReader(depResp.Body, 16384))
	depResp.Body.Close()
	if depResp.StatusCode < 200 || depResp.StatusCode >= 300 {
		writeError(w, depResp.StatusCode, "Netlify deploy failed: "+string(depBytes), "netlify_error")
		return
	}
	var depParsed struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(depBytes, &depParsed)

	// Upload index.html and function zip best-effort
	upFileReq, _ := http.NewRequestWithContext(r.Context(), http.MethodPut, fmt.Sprintf("https://api.netlify.com/api/v1/deploys/%s/files/index.html", depParsed.ID), bytes.NewReader(indexHTML))
	upFileReq.Header.Set("Authorization", "Bearer "+token)
	upFileReq.Header.Set("Content-Type", "application/octet-stream")
	if resp, err := client.Do(upFileReq); err == nil {
		resp.Body.Close()
	}

	upFnReq, _ := http.NewRequestWithContext(r.Context(), http.MethodPut, fmt.Sprintf("https://api.netlify.com/api/v1/deploys/%s/functions/relay?runtime=js", depParsed.ID), bytes.NewReader(zipBytes))
	upFnReq.Header.Set("Authorization", "Bearer "+token)
	upFnReq.Header.Set("Content-Type", "application/octet-stream")
	if resp, err := client.Do(upFnReq); err != nil || resp.StatusCode >= 400 {
		if resp != nil {
			resp.Body.Close()
		}
		writeError(w, http.StatusBadGateway, "Netlify function upload failed", "netlify_error")
		return
	} else {
		resp.Body.Close()
	}

	deployURL := strings.TrimRight(baseSiteURL, "/") + "/.netlify/functions/relay"
	pool, err := s.db.CreateProxyPool(storage.ProxyPool{
		Name:       siteName,
		URL:        deployURL,
		Protocol:   "netlify",
		Source:     "relay",
		IsActive:   true,
		TestStatus: "active",
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "db_error")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"proxyPool": proxyPoolToDTO(pool, 0),
		"deployUrl": deployURL,
	})
}
