package router

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"nexroute/internal/storage"
)

var ipv4PortPattern = regexp.MustCompile(`^\d{1,3}\.\d{1,3}\.\d{1,3}\.\d{1,3}:\d{2,5}$`)

var harvestTextFeeds = []string{
	// Tier 1 — high yield HTTP feeds (from xrouter)
	"https://raw.githubusercontent.com/ErcinDedeoglu/proxies/main/proxies/http.txt",
	"https://raw.githubusercontent.com/SevenworksDev/proxy-list/main/proxies/http.txt",
	"https://raw.githubusercontent.com/databay-labs/free-proxy-list/master/http.txt",
	"https://raw.githubusercontent.com/Anonym0usWork1221/Free-Proxies/main/proxy_files/http_proxies.txt",
	"https://raw.githubusercontent.com/komutan234/Proxy-List-Free/main/proxies/http.txt",
	"https://raw.githubusercontent.com/TheSpeedX/SOCKS-List/master/http.txt",
	"https://raw.githubusercontent.com/jetkai/proxy-list/main/online-proxies/txt/proxies-http.txt",
	"https://raw.githubusercontent.com/casals-ar/proxy-list/main/http",
	// Tier 2 — curated feeds
	"https://raw.githubusercontent.com/monosans/proxy-list/main/proxies/http.txt",
	"https://raw.githubusercontent.com/proxylist-to/proxy-list/main/http.txt",
	"https://raw.githubusercontent.com/clarketm/proxy-list/master/proxy-list-raw.txt",
	"https://raw.githubusercontent.com/proxmint/free-proxy-list/main/proxies/http.txt",
	"https://raw.githubusercontent.com/sunny9577/proxy-scraper/master/generated/http_proxies.txt",
	"https://raw.githubusercontent.com/roosterkid/openproxylist/main/HTTPS_RAW.txt",
	"https://raw.githubusercontent.com/Skillter/ProxyGather/master/proxies/working-proxies-http.txt",
	"https://raw.githubusercontent.com/prxchk/proxy-list/main/http.txt",
	"https://raw.githubusercontent.com/Zaeem20/FREE_PROXIES_LIST/master/http.txt",
}

const harvestJSONFeed = "https://proxylist.geonode.com/api/proxy-list?limit=300&page=1&sort_by=lastChecked&sort_type=desc&protocols=http%2Chttps"

// IsRelayProtocol returns true for serverless HTTP relay pool protocols.
func IsRelayProtocol(protocol string) bool {
	switch strings.ToLower(strings.TrimSpace(protocol)) {
	case "cloudflare", "vercel", "deno", "netlify":
		return true
	default:
		return false
	}
}

func parseTraceMetadata(body string) (egressIP, loc string) {
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "ip=") {
			egressIP = strings.TrimSpace(strings.TrimPrefix(line, "ip="))
		} else if strings.HasPrefix(line, "loc=") {
			loc = strings.TrimSpace(strings.TrimPrefix(line, "loc="))
		}
	}
	return egressIP, loc
}

// ProbeProxyURL verifies reachability of a classic proxy or serverless relay and captures trace metadata.
func ProbeProxyURL(ctx context.Context, proxyURL, protocol, targetURL string, timeout time.Duration) (ok bool, latency int64, egressIP, loc, msg string) {
	if timeout <= 0 {
		timeout = 6 * time.Second
	}
	traceTarget := strings.TrimSpace(targetURL)
	if traceTarget == "" {
		traceTarget = "https://1.1.1.1/cdn-cgi/trace"
	}

	if IsRelayProtocol(protocol) {
		parsedTarget, err := url.Parse(traceTarget)
		if err != nil {
			return false, 0, "", "", err.Error()
		}
		client := &http.Client{Timeout: timeout}
		relayOrigin := fmt.Sprintf("%s://%s", parsedTarget.Scheme, parsedTarget.Host)
		relayPath := parsedTarget.RequestURI()
		if relayPath == "" {
			relayPath = "/"
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSpace(proxyURL), nil)
		if err != nil {
			return false, 0, "", "", err.Error()
		}
		req.Header.Set("x-relay-target", relayOrigin)
		req.Header.Set("x-relay-path", relayPath)
		req.Header.Set("User-Agent", "Mozilla/5.0")

		start := time.Now()
		resp, err := client.Do(req)
		latency = time.Since(start).Milliseconds()
		if err != nil {
			return false, latency, "", "", err.Error()
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
		bodyStr := string(raw)
		if resp.StatusCode >= 200 && resp.StatusCode < 400 {
			egressIP, loc = parseTraceMetadata(bodyStr)
			return true, latency, egressIP, loc, fmt.Sprintf("Relay reachable (HTTP %d)", resp.StatusCode)
		}
		return false, latency, "", "", fmt.Sprintf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(bodyStr))
	}

	client, err := buildHTTPClient(proxyURL, "", timeout)
	if err != nil {
		return false, 0, "", "", err.Error()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, traceTarget, nil)
	if err != nil {
		return false, 0, "", "", err.Error()
	}
	req.Header.Set("User-Agent", "Mozilla/5.0")

	start := time.Now()
	resp, err := client.Do(req)
	latency = time.Since(start).Milliseconds()
	if err != nil {
		return false, latency, "", "", err.Error()
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))

	if resp.StatusCode == http.StatusProxyAuthRequired {
		return false, latency, "", "", "HTTP 407 Proxy Authentication Required"
	}
	ok = resp.StatusCode > 0 && resp.StatusCode < 500
	if ok {
		egressIP, loc = parseTraceMetadata(string(raw))
		return true, latency, egressIP, loc, fmt.Sprintf("Tunnel reachable (HTTP %d)", resp.StatusCode)
	}
	return false, latency, "", "", fmt.Sprintf("HTTP %d", resp.StatusCode)
}

// TestProxyPool verifies a proxy pool entry and updates its persisted telemetry.
func (e *Engine) TestProxyPool(ctx context.Context, pool storage.ProxyPool, targetURL string) ProxyTestResult {
	ok, latency, egressIP, loc, msg := ProbeProxyURL(ctx, pool.URL, pool.Protocol, targetURL, 8*time.Second)
	now := time.Now().UTC().Format(time.RFC3339Nano)
	pool.LatencyMs = latency
	pool.LastTestedAt = now
	if ok {
		pool.TestStatus = "active"
		pool.LastError = ""
		if egressIP != "" {
			pool.EgressIP = egressIP
		}
		if loc != "" {
			pool.Location = loc
		}
	} else {
		pool.TestStatus = "error"
		pool.LastError = msg
	}
	_, _ = e.db.UpdateProxyPool(pool)

	return ProxyTestResult{
		OK:        ok,
		LatencyMs: latency,
		Message:   msg,
	}
}

// --- Background Proxy Harvester Engine (ported from xrouter) ---

type HarvestStatus struct {
	Running             bool   `json:"running"`
	LoopIntervalMinutes int    `json:"loopIntervalMinutes"`
	TargetCount         int    `json:"targetCount"`
	LastRunAt           string `json:"lastRunAt,omitempty"`
	LastAdded           int    `json:"lastAdded"`
	LastTested          int    `json:"lastTested"`
	LastMessage         string `json:"lastMessage"`
}

type proxyHarvesterEngine struct {
	mu      sync.Mutex
	running bool
	inCycle bool
	loopMin int
	target  int
	cancel  context.CancelFunc
	timer   *time.Timer
	status  HarvestStatus
}

func newProxyHarvesterEngine() *proxyHarvesterEngine {
	return &proxyHarvesterEngine{
		target: 5,
		status: HarvestStatus{
			TargetCount: 5,
			LastMessage: "Idle",
		},
	}
}

func (e *Engine) GetHarvestStatus() HarvestStatus {
	if e == nil || e.proxyHarvester == nil {
		return HarvestStatus{LastMessage: "Unavailable"}
	}
	h := e.proxyHarvester
	h.mu.Lock()
	defer h.mu.Unlock()
	st := h.status
	st.Running = h.running
	st.LoopIntervalMinutes = h.loopMin
	st.TargetCount = h.target
	return st
}

func (e *Engine) StopHarvest() HarvestStatus {
	if e == nil || e.proxyHarvester == nil {
		return HarvestStatus{LastMessage: "Unavailable"}
	}
	h := e.proxyHarvester
	h.mu.Lock()
	h.running = false
	h.loopMin = 0
	if h.timer != nil {
		h.timer.Stop()
		h.timer = nil
	}
	if h.cancel != nil {
		h.cancel()
		h.cancel = nil
	}
	h.status.Running = false
	h.status.LoopIntervalMinutes = 0
	h.status.LastMessage = "Stopped."
	st := h.status
	h.mu.Unlock()
	return st
}

func (e *Engine) StartHarvest(targetCount, loopIntervalMinutes int) HarvestStatus {
	if e == nil || e.proxyHarvester == nil {
		return HarvestStatus{LastMessage: "Unavailable"}
	}
	if targetCount <= 0 {
		targetCount = 5
	}
	if targetCount > 50 {
		targetCount = 50
	}
	if loopIntervalMinutes < 0 {
		loopIntervalMinutes = 0
	}

	h := e.proxyHarvester
	h.mu.Lock()
	if h.timer != nil {
		h.timer.Stop()
		h.timer = nil
	}
	if h.cancel != nil {
		h.cancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	h.cancel = cancel
	h.running = true
	h.target = targetCount
	h.loopMin = loopIntervalMinutes
	h.status.Running = true
	h.status.TargetCount = targetCount
	h.status.LoopIntervalMinutes = loopIntervalMinutes
	h.status.LastMessage = fmt.Sprintf("Starting harvest (target: %d)...", targetCount)
	st := h.status
	h.mu.Unlock()

	go e.runHarvestCycle(ctx, targetCount)
	return st
}

func (e *Engine) scheduleNextHarvestLocked() {
	h := e.proxyHarvester
	if !h.running || h.loopMin <= 0 {
		h.running = false
		h.status.Running = false
		return
	}
	delay := time.Duration(h.loopMin) * time.Minute
	target := h.target
	h.timer = time.AfterFunc(delay, func() {
		h.mu.Lock()
		if !h.running {
			h.mu.Unlock()
			return
		}
		ctx, cancel := context.WithCancel(context.Background())
		h.cancel = cancel
		h.mu.Unlock()
		e.runHarvestCycle(ctx, target)
	})
}

func (e *Engine) setHarvestMessage(msg string, added int, tested int) {
	h := e.proxyHarvester
	h.mu.Lock()
	h.status.LastMessage = msg
	if added >= 0 {
		h.status.LastAdded = added
	}
	if tested >= 0 {
		h.status.LastTested = tested
	}
	h.mu.Unlock()
}

func (e *Engine) runHarvestCycle(ctx context.Context, target int) {
	h := e.proxyHarvester
	h.mu.Lock()
	if h.inCycle {
		h.mu.Unlock()
		return
	}
	h.inCycle = true
	h.status.LastRunAt = time.Now().UTC().Format(time.RFC3339)
	h.status.LastAdded = 0
	h.status.LastTested = 0
	h.status.LastMessage = "Fetching fresh proxy candidate feeds..."
	h.mu.Unlock()

	defer func() {
		h.mu.Lock()
		h.inCycle = false
		e.scheduleNextHarvestLocked()
		h.mu.Unlock()
	}()

	existingPools, _ := e.db.ListProxyPools(false)
	existingURLs := make(map[string]struct{}, len(existingPools))
	existingEgress := make(map[string]struct{})
	for _, p := range existingPools {
		existingURLs[strings.ToLower(strings.TrimSpace(p.URL))] = struct{}{}
		if p.EgressIP != "" {
			existingEgress[strings.ToLower(strings.TrimSpace(p.EgressIP))] = struct{}{}
		}
	}

	candidates := fetchHarvestCandidates(ctx, target*60, existingURLs)
	e.setHarvestMessage(fmt.Sprintf("Scanning %d candidate proxies...", len(candidates)), 0, len(candidates))

	var (
		mu       sync.Mutex
		added    int
		scanned  int
		reserved int
	)

	probeSem := make(chan struct{}, 24)
	tcpSem := make(chan struct{}, 64)
	var wg sync.WaitGroup

	for _, hostPort := range candidates {
		if ctx.Err() != nil {
			break
		}
		mu.Lock()
		done := reserved >= target
		mu.Unlock()
		if done {
			break
		}

		wg.Add(1)
		go func(hp string) {
			defer wg.Done()
			select {
			case tcpSem <- struct{}{}:
			case <-ctx.Done():
				return
			}
			conn, err := (&net.Dialer{Timeout: 1000 * time.Millisecond}).DialContext(ctx, "tcp", hp)
			<-tcpSem
			if err != nil {
				mu.Lock()
				scanned++
				if scanned%25 == 0 {
					e.setHarvestMessage(fmt.Sprintf("Scanning: %d/%d tested (%d/%d added)...", scanned, len(candidates), added, target), added, len(candidates))
				}
				mu.Unlock()
				return
			}
			_ = conn.Close()

			mu.Lock()
			if reserved >= target {
				mu.Unlock()
				return
			}
			mu.Unlock()

			select {
			case probeSem <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-probeSem }()

			mu.Lock()
			if reserved >= target {
				mu.Unlock()
				return
			}
			mu.Unlock()

			proxyURL := "http://" + hp
			ok, latency, egressIP, loc, _ := ProbeProxyURL(ctx, proxyURL, "http", "https://1.1.1.1/cdn-cgi/trace", 3500*time.Millisecond)
			mu.Lock()
			scanned++
			if ok && reserved < target {
				lowIP := strings.ToLower(strings.TrimSpace(egressIP))
				if lowIP != "" {
					if _, dup := existingEgress[lowIP]; dup {
						mu.Unlock()
						return
					}
					existingEgress[lowIP] = struct{}{}
				}
				reserved++
				name := "Nexrouter-Proxy-" + strings.ReplaceAll(hp, ":", "_")
				if loc != "" {
					name += "-[" + loc + "]"
				}
				mu.Unlock()

				_, createErr := e.db.CreateProxyPool(storage.ProxyPool{
					Name:         name,
					URL:          proxyURL,
					Protocol:     "http",
					Source:       "harvested",
					EgressIP:     lowIP,
					Location:     loc,
					IsActive:     true,
					TestStatus:   "active",
					LatencyMs:    latency,
					LastTestedAt: time.Now().UTC().Format(time.RFC3339Nano),
				})
				mu.Lock()
				if createErr == nil {
					added++
				} else if reserved > added {
					reserved--
				}
			}
			if scanned%20 == 0 || ok {
				e.setHarvestMessage(fmt.Sprintf("Scanning: %d/%d tested (%d/%d live imported)...", scanned, len(candidates), added, target), added, len(candidates))
			}
			mu.Unlock()
		}(hostPort)
	}
	wg.Wait()

	if ctx.Err() != nil {
		e.setHarvestMessage(fmt.Sprintf("Stopped (%d added, %d tested).", added, scanned), added, scanned)
		return
	}
	e.setHarvestMessage(fmt.Sprintf("Finished: Added %d live proxies (tested %d candidates).", added, scanned), added, scanned)
}

func fetchHarvestCandidates(ctx context.Context, limit int, existing map[string]struct{}) []string {
	if limit < 300 {
		limit = 300
	}
	if limit > 1200 {
		limit = 1200
	}

	seen := make(map[string]struct{}, limit)
	var mu sync.Mutex
	var out []string
	var wg sync.WaitGroup
	client := &http.Client{Timeout: 5 * time.Second}

	addHP := func(hp string) {
		hp = strings.TrimSpace(hp)
		if !ipv4PortPattern.MatchString(hp) {
			return
		}
		if _, exists := existing["http://"+hp]; exists {
			return
		}
		if _, exists := existing["https://"+hp]; exists {
			return
		}
		mu.Lock()
		if _, dup := seen[hp]; !dup {
			seen[hp] = struct{}{}
			out = append(out, hp)
		}
		mu.Unlock()
	}

	// Tier 1 + Tier 2 text feeds
	for _, feedURL := range harvestTextFeeds {
		wg.Add(1)
		go func(u string) {
			defer wg.Done()
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
			if err != nil {
				return
			}
			req.Header.Set("User-Agent", "Mozilla/5.0")
			resp, err := client.Do(req)
			if err != nil || resp.StatusCode < 200 || resp.StatusCode >= 300 {
				if resp != nil {
					resp.Body.Close()
				}
				return
			}
			raw, _ := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
			resp.Body.Close()
			for _, line := range strings.Split(string(raw), "\n") {
				clean := strings.TrimSpace(line)
				if clean == "" || strings.HasPrefix(clean, "#") {
					continue
				}
				for _, prefix := range []string{"https://", "http://", "socks5://", "socks4://"} {
					if strings.HasPrefix(strings.ToLower(clean), prefix) {
						clean = clean[len(prefix):]
						break
					}
				}
				addHP(clean)
			}
		}(feedURL)
	}

	// Tier 3 JSON feed
	wg.Add(1)
	go func() {
		defer wg.Done()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, harvestJSONFeed, nil)
		if err != nil {
			return
		}
		req.Header.Set("User-Agent", "Mozilla/5.0")
		resp, err := client.Do(req)
		if err != nil || resp.StatusCode < 200 || resp.StatusCode >= 300 {
			if resp != nil {
				resp.Body.Close()
			}
			return
		}
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
		resp.Body.Close()
		var parsed struct {
			Data []struct {
				IP   string `json:"ip"`
				Port string `json:"port"`
			} `json:"data"`
		}
		if json.Unmarshal(raw, &parsed) == nil {
			for _, row := range parsed.Data {
				if row.IP != "" && row.Port != "" {
					addHP(row.IP + ":" + row.Port)
				}
			}
		}
	}()

	wg.Wait()
	rand.Shuffle(len(out), func(i, j int) { out[i], out[j] = out[j], out[i] })
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

// --- Auto Scan Dead Pruner (ported from xrouter) ---

type AutoScanStatus struct {
	Running         bool   `json:"running"`
	IntervalMinutes int    `json:"intervalMinutes"`
	LastRunAt       string `json:"lastRunAt,omitempty"`
	LastScanned     int    `json:"lastScanned"`
	LastPruned      int    `json:"lastPruned"`
	LastMessage     string `json:"lastMessage"`
}

type proxyAutoScanner struct {
	mu      sync.Mutex
	running bool
	inCycle bool
	interval int
	timer   *time.Timer
	status  AutoScanStatus
}

func newProxyAutoScanner() *proxyAutoScanner {
	return &proxyAutoScanner{
		interval: 1,
		status: AutoScanStatus{
			IntervalMinutes: 1,
			LastMessage:     "Idle",
		},
	}
}

func (e *Engine) GetAutoScanStatus() AutoScanStatus {
	if e == nil || e.proxyScanner == nil {
		return AutoScanStatus{LastMessage: "Unavailable"}
	}
	s := e.proxyScanner
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.status
	st.Running = s.running
	st.IntervalMinutes = s.interval
	return st
}

func (e *Engine) StopAutoScan() AutoScanStatus {
	if e == nil || e.proxyScanner == nil {
		return AutoScanStatus{LastMessage: "Unavailable"}
	}
	s := e.proxyScanner
	s.mu.Lock()
	s.running = false
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	s.status.Running = false
	s.status.LastMessage = "Auto-scanner paused."
	st := s.status
	s.mu.Unlock()
	return st
}

func (e *Engine) StartAutoScan(intervalMinutes int) AutoScanStatus {
	if e == nil || e.proxyScanner == nil {
		return AutoScanStatus{LastMessage: "Unavailable"}
	}
	if intervalMinutes <= 0 {
		intervalMinutes = 1
	}
	s := e.proxyScanner
	s.mu.Lock()
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	s.running = true
	s.interval = intervalMinutes
	s.status.Running = true
	s.status.IntervalMinutes = intervalMinutes
	s.status.LastMessage = fmt.Sprintf("Scanning every %dm...", intervalMinutes)
	st := s.status
	s.mu.Unlock()

	go e.runAutoScanCycle()
	return st
}

func (e *Engine) boundProxyPoolIDs() map[string]int {
	counts := make(map[string]int)
	if e.db == nil {
		return counts
	}
	conns, err := e.db.ListProviderConnections("", false)
	if err != nil {
		return counts
	}
	for _, c := range conns {
		if id := strings.TrimSpace(c.ProxyPoolID); id != "" {
			counts[id]++
		}
	}
	return counts
}

func (e *Engine) runAutoScanCycle() {
	s := e.proxyScanner
	s.mu.Lock()
	if s.inCycle {
		s.mu.Unlock()
		return
	}
	s.inCycle = true
	s.status.LastRunAt = time.Now().UTC().Format(time.RFC3339)
	s.status.LastMessage = "Scanning proxy pools health..."
	interval := s.interval
	s.mu.Unlock()

	defer func() {
		s.mu.Lock()
		s.inCycle = false
		if s.running && interval > 0 {
			s.timer = time.AfterFunc(time.Duration(interval)*time.Minute, func() {
				s.mu.Lock()
				stillRunning := s.running
				s.mu.Unlock()
				if stillRunning {
					e.runAutoScanCycle()
				}
			})
		}
		s.mu.Unlock()
	}()

	pools, err := e.db.ListProxyPools(false)
	if err != nil {
		s.mu.Lock()
		s.status.LastMessage = "Scan error: " + err.Error()
		s.mu.Unlock()
		return
	}
	bound := e.boundProxyPoolIDs()

	var (
		mu     sync.Mutex
		pruned int
	)
	sem := make(chan struct{}, 8)
	var wg sync.WaitGroup

	for _, pool := range pools {
		isBound := bound[pool.ID] > 0
		if !isBound && (!pool.IsActive || pool.TestStatus == "error" || pool.TestStatus == "dead") {
			if e.db.DeleteProxyPool(pool.ID) == nil {
				mu.Lock()
				pruned++
				mu.Unlock()
			}
			continue
		}

		wg.Add(1)
		go func(p storage.ProxyPool, boundFlag bool) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			res := e.TestProxyPool(context.Background(), p, "")
			if !res.OK && !boundFlag {
				if e.db.DeleteProxyPool(p.ID) == nil {
					mu.Lock()
					pruned++
					mu.Unlock()
				}
			}
		}(pool, isBound)
	}
	wg.Wait()

	s.mu.Lock()
	s.status.LastScanned = len(pools)
	s.status.LastPruned = pruned
	s.status.LastMessage = fmt.Sprintf("Scan complete: checked %d proxies, pruned %d dead.", len(pools), pruned)
	s.mu.Unlock()
}

// PruneDeadProxies deletes all unbound proxy pools that are inactive or errored/dead.
func (e *Engine) PruneDeadProxies() (int, error) {
	pools, err := e.db.ListProxyPools(false)
	if err != nil {
		return 0, err
	}
	bound := e.boundProxyPoolIDs()
	deleted := 0
	for _, p := range pools {
		if bound[p.ID] > 0 {
			continue
		}
		if !p.IsActive || p.TestStatus == "error" || p.TestStatus == "dead" {
			if err := e.db.DeleteProxyPool(p.ID); err == nil {
				deleted++
			}
		}
	}
	return deleted, nil
}
