package storage

import (
	"database/sql"
	"encoding/json"
	"strings"
	"time"

	"github.com/google/uuid"
)

// --- IP Bans (ipBans table) ---

func (d *DB) ListIPBans() ([]IpBan, error) {
	rows, err := d.sqlDB.Query(
		`SELECT ip, reason, failedAttempts, banStartedAt, COALESCE(banExpiresAt,''), COALESCE(notes,''), createdAt FROM ipBans ORDER BY banStartedAt DESC`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]IpBan, 0)
	for rows.Next() {
		var b IpBan
		if err := rows.Scan(&b.IP, &b.Reason, &b.FailedAttempts, &b.BanStartedAt, &b.BanExpiresAt, &b.Notes, &b.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// IsIPBanned checks whether ip currently has an active ban (auto-pruning expired bans).
func (d *DB) IsIPBanned(ip string) (bool, error) {
	ip = strings.TrimSpace(ip)
	if ip == "" {
		return false, nil
	}
	var expiresAt sql.NullString
	err := d.sqlDB.QueryRow(`SELECT banExpiresAt FROM ipBans WHERE ip = ?`, ip).Scan(&expiresAt)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if expiresAt.Valid && strings.TrimSpace(expiresAt.String) != "" {
		if ts, err := time.Parse(time.RFC3339Nano, expiresAt.String); err == nil && !ts.After(time.Now().UTC()) {
			_, _ = d.sqlDB.Exec(`DELETE FROM ipBans WHERE ip = ?`, ip)
			return false, nil
		}
	}
	return true, nil
}

func (d *DB) UpsertIPBan(b IpBan) (IpBan, error) {
	now := nowISO()
	b.IP = strings.TrimSpace(b.IP)
	if b.Reason == "" {
		b.Reason = "manual"
	}
	if b.FailedAttempts <= 0 {
		b.FailedAttempts = 1
	}
	if b.BanStartedAt == "" {
		b.BanStartedAt = now
	}
	if b.CreatedAt == "" {
		b.CreatedAt = now
	}
	_, err := d.sqlDB.Exec(
		`INSERT INTO ipBans(ip, reason, failedAttempts, banStartedAt, banExpiresAt, notes, createdAt) VALUES(?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(ip) DO UPDATE SET reason=excluded.reason, failedAttempts=excluded.failedAttempts, banStartedAt=excluded.banStartedAt, banExpiresAt=excluded.banExpiresAt, notes=excluded.notes`,
		b.IP, b.Reason, b.FailedAttempts, b.BanStartedAt, nullStr(b.BanExpiresAt), b.Notes, b.CreatedAt,
	)
	return b, err
}

func (d *DB) DeleteIPBan(ip string) error {
	res, err := d.sqlDB.Exec(`DELETE FROM ipBans WHERE ip = ?`, strings.TrimSpace(ip))
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// --- Security Events & Access Events ---

func (d *DB) RecordSecurityEvent(ev SecurityEvent) error {
	if ev.At == "" {
		ev.At = nowISO()
	}
	if ev.Severity == "" {
		ev.Severity = "info"
	}
	if ev.IP == "" {
		ev.IP = "unknown"
	}
	_, err := d.sqlDB.Exec(
		`INSERT INTO securityEvents(at, type, severity, ip, actor, method, path, status, detail, userAgent) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		ev.At, ev.Type, ev.Severity, ev.IP, ev.Actor, ev.Method, ev.Path, ev.Status, ev.Detail, ev.UserAgent,
	)
	return err
}

func (d *DB) ListSecurityEvents(limit int) ([]SecurityEvent, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := d.sqlDB.Query(
		`SELECT id, at, type, severity, ip, COALESCE(actor,''), COALESCE(method,''), COALESCE(path,''), status, COALESCE(detail,''), COALESCE(userAgent,'') FROM securityEvents ORDER BY id DESC LIMIT ?`,
		limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]SecurityEvent, 0)
	for rows.Next() {
		var e SecurityEvent
		if err := rows.Scan(&e.ID, &e.At, &e.Type, &e.Severity, &e.IP, &e.Actor, &e.Method, &e.Path, &e.Status, &e.Detail, &e.UserAgent); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (d *DB) RecordAccessEvent(ev AccessEvent) error {
	if ev.At == "" {
		ev.At = nowISO()
	}
	_, err := d.sqlDB.Exec(
		`INSERT INTO accessEvents(at, method, path, status, ms, ip, role) VALUES(?, ?, ?, ?, ?, ?, ?)`,
		ev.At, ev.Method, ev.Path, ev.Status, ev.Ms, ev.IP, ev.Role,
	)
	return err
}

// --- Notifications ---

func (d *DB) CreateNotification(n Notification) (Notification, error) {
	if n.ID == "" {
		n.ID = uuid.NewString()
	}
	if n.CreatedAt == "" {
		n.CreatedAt = nowISO()
	}
	if n.Severity == "" {
		n.Severity = "info"
	}
	_, err := d.sqlDB.Exec(
		`INSERT OR IGNORE INTO notifications(id, kind, severity, title, body, link, dedupeKey, createdAt) VALUES(?, ?, ?, ?, ?, ?, ?, ?)`,
		n.ID, n.Kind, n.Severity, n.Title, n.Body, n.Link, nullStr(n.DedupeKey), n.CreatedAt,
	)
	return n, err
}

func (d *DB) ListNotifications(limit int) ([]Notification, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := d.sqlDB.Query(
		`SELECT id, kind, COALESCE(severity,'info'), title, COALESCE(body,''), COALESCE(link,''), COALESCE(dedupeKey,''), createdAt, COALESCE(readAt,''), COALESCE(clearedAt,'') FROM notifications WHERE clearedAt IS NULL ORDER BY createdAt DESC LIMIT ?`,
		limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Notification, 0)
	for rows.Next() {
		var n Notification
		if err := rows.Scan(&n.ID, &n.Kind, &n.Severity, &n.Title, &n.Body, &n.Link, &n.DedupeKey, &n.CreatedAt, &n.ReadAt, &n.ClearedAt); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// --- Proxy Pools (proxyPools table) ---

type proxyPoolBlob struct {
	Name         string `json:"name"`
	URL          string `json:"url"`
	Protocol     string `json:"protocol,omitempty"`
	Source       string `json:"source,omitempty"`
	NoProxy      string `json:"noProxy,omitempty"`
	StrictProxy  bool   `json:"strictProxy,omitempty"`
	EgressIP     string `json:"egressIp,omitempty"`
	Location     string `json:"loc,omitempty"`
	LatencyMs    int64  `json:"latencyMs"`
	LastError    string `json:"lastError,omitempty"`
	LastTestedAt string `json:"lastTestedAt,omitempty"`
}

func inferProxySource(source, protocol, name string) string {
	s := strings.ToLower(strings.TrimSpace(source))
	if s == "manual" || s == "harvested" || s == "relay" {
		return s
	}
	switch strings.ToLower(strings.TrimSpace(protocol)) {
	case "cloudflare", "vercel", "deno", "netlify":
		return "relay"
	}
	lowName := strings.ToLower(strings.TrimSpace(name))
	if strings.HasPrefix(lowName, "nexrouter-proxy-") || strings.HasPrefix(lowName, "xrouter-proxy-") {
		return "harvested"
	}
	return "manual"
}

func scanProxyPool(scanner interface{ Scan(...any) error }) (ProxyPool, error) {
	var p ProxyPool
	var isActive int
	var dataStr string
	if err := scanner.Scan(&p.ID, &isActive, &p.TestStatus, &dataStr, &p.CreatedAt, &p.UpdatedAt); err != nil {
		return ProxyPool{}, err
	}
	p.IsActive = isActive == 1
	var blob proxyPoolBlob
	if err := json.Unmarshal([]byte(dataStr), &blob); err == nil {
		p.Name = blob.Name
		p.URL = blob.URL
		p.Protocol = blob.Protocol
		p.Source = inferProxySource(blob.Source, blob.Protocol, blob.Name)
		p.NoProxy = blob.NoProxy
		p.StrictProxy = blob.StrictProxy
		p.EgressIP = blob.EgressIP
		p.Location = blob.Location
		p.LatencyMs = blob.LatencyMs
		p.LastError = blob.LastError
		p.LastTestedAt = blob.LastTestedAt
	} else {
		p.Source = "manual"
	}
	if p.TestStatus == "" {
		p.TestStatus = "unknown"
	}
	return p, nil
}

func (d *DB) ListProxyPools(activeOnly bool) ([]ProxyPool, error) {
	q := `SELECT id, isActive, COALESCE(testStatus,'unknown'), data, createdAt, updatedAt FROM proxyPools`
	if activeOnly {
		q += ` WHERE isActive = 1`
	}
	q += ` ORDER BY createdAt ASC`
	rows, err := d.sqlDB.Query(q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]ProxyPool, 0)
	for rows.Next() {
		p, err := scanProxyPool(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (d *DB) GetProxyPool(id string) (*ProxyPool, error) {
	row := d.sqlDB.QueryRow(`SELECT id, isActive, COALESCE(testStatus,'unknown'), data, createdAt, updatedAt FROM proxyPools WHERE id = ?`, id)
	p, err := scanProxyPool(row)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}

func (d *DB) CreateProxyPool(p ProxyPool) (ProxyPool, error) {
	now := nowISO()
	if p.ID == "" {
		p.ID = uuid.NewString()
	}
	if p.TestStatus == "" {
		p.TestStatus = "unknown"
	}
	if p.Protocol == "" {
		if strings.HasPrefix(strings.ToLower(p.URL), "socks5") {
			p.Protocol = "socks5"
		} else {
			p.Protocol = "http"
		}
	}
	p.Source = inferProxySource(p.Source, p.Protocol, p.Name)
	p.CreatedAt = now
	p.UpdatedAt = now
	b, _ := json.Marshal(proxyPoolBlob{
		Name:         p.Name,
		URL:          strings.TrimSpace(p.URL),
		Protocol:     p.Protocol,
		Source:       p.Source,
		NoProxy:      strings.TrimSpace(p.NoProxy),
		StrictProxy:  p.StrictProxy,
		EgressIP:     strings.TrimSpace(p.EgressIP),
		Location:     strings.TrimSpace(p.Location),
		LatencyMs:    p.LatencyMs,
		LastError:    p.LastError,
		LastTestedAt: p.LastTestedAt,
	})
	_, err := d.sqlDB.Exec(
		`INSERT INTO proxyPools(id, isActive, testStatus, data, createdAt, updatedAt) VALUES(?, ?, ?, ?, ?, ?)`,
		p.ID, boolToInt(p.IsActive), p.TestStatus, string(b), p.CreatedAt, p.UpdatedAt,
	)
	if err == nil {
		d.NotifyChange("proxies")
	}
	return p, err
}

func (d *DB) UpdateProxyPool(p ProxyPool) (ProxyPool, error) {
	p.UpdatedAt = nowISO()
	p.Source = inferProxySource(p.Source, p.Protocol, p.Name)
	b, _ := json.Marshal(proxyPoolBlob{
		Name:         p.Name,
		URL:          strings.TrimSpace(p.URL),
		Protocol:     p.Protocol,
		Source:       p.Source,
		NoProxy:      strings.TrimSpace(p.NoProxy),
		StrictProxy:  p.StrictProxy,
		EgressIP:     strings.TrimSpace(p.EgressIP),
		Location:     strings.TrimSpace(p.Location),
		LatencyMs:    p.LatencyMs,
		LastError:    p.LastError,
		LastTestedAt: p.LastTestedAt,
	})
	res, err := d.sqlDB.Exec(
		`UPDATE proxyPools SET isActive = ?, testStatus = ?, data = ?, updatedAt = ? WHERE id = ?`,
		boolToInt(p.IsActive), p.TestStatus, string(b), p.UpdatedAt, p.ID,
	)
	if err != nil {
		return ProxyPool{}, err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ProxyPool{}, ErrNotFound
	}
	d.NotifyChange("proxies")
	return p, nil
}

func (d *DB) DeleteProxyPool(id string) error {
	res, err := d.sqlDB.Exec(`DELETE FROM proxyPools WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	d.NotifyChange("proxies")
	return nil
}
