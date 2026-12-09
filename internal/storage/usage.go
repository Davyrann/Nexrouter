package storage

import (
	"database/sql"
	"encoding/json"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

type usageTokensBlob struct {
	PromptTokens     int64 `json:"prompt_tokens"`
	CompletionTokens int64 `json:"completion_tokens"`
	CachedTokens     int64 `json:"cached_tokens,omitempty"`
}

type usageMetaBlob struct {
	LatencyMs int64 `json:"latencyMs,omitempty"`
}

// SaveUsage persists a usage record to usageHistory, updates usageDaily rollups,
// and increments the corresponding API key's usedTokens counter.
func (d *DB) SaveUsage(rec UsageRecord) (UsageRecord, error) {
	if rec.Timestamp == "" {
		rec.Timestamp = nowISO()
	}
	if rec.Status == "" {
		rec.Status = "ok"
	}
	tokensJSON, _ := json.Marshal(usageTokensBlob{
		PromptTokens:     rec.PromptTokens,
		CompletionTokens: rec.CompletionTokens,
		CachedTokens:     rec.CachedTokens,
	})
	metaJSON, _ := json.Marshal(usageMetaBlob{
		LatencyMs: rec.LatencyMs,
	})

	res, err := d.sqlDB.Exec(
		`INSERT INTO usageHistory(timestamp, provider, model, connectionId, apiKey, endpoint, promptTokens, completionTokens, cost, status, tokens, meta) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		rec.Timestamp, rec.Provider, rec.Model, rec.ConnectionID, rec.APIKey, rec.Endpoint,
		rec.PromptTokens, rec.CompletionTokens, rec.Cost, rec.Status, string(tokensJSON), string(metaJSON),
	)
	if err != nil {
		return UsageRecord{}, err
	}
	id, _ := res.LastInsertId()
	rec.ID = id
	rec.APIKeyMasked = MaskSecret(rec.APIKey)

	// Update daily rollup best-effort.
	dateKey := rec.Timestamp
	if len(dateKey) >= 10 {
		dateKey = dateKey[:10]
	}
	_ = d.upsertUsageDaily(dateKey, rec)

	// Increment virtual API key total tokens if applicable.
	if rec.APIKey != "" && (rec.PromptTokens+rec.CompletionTokens) > 0 {
		_ = d.AddApiKeyUsedTokens(rec.APIKey, rec.PromptTokens+rec.CompletionTokens)
	}
	return rec, nil
}

func (d *DB) upsertUsageDaily(dateKey string, rec UsageRecord) error {
	d.mu.Lock()
	defer d.mu.Unlock()

	var cur DailyPoint
	cur.Date = dateKey
	var raw string
	err := d.sqlDB.QueryRow(`SELECT data FROM usageDaily WHERE dateKey = ?`, dateKey).Scan(&raw)
	if err == nil && raw != "" {
		_ = json.Unmarshal([]byte(raw), &cur)
		cur.Date = dateKey
	}
	cur.Requests++
	cur.PromptTokens += rec.PromptTokens
	cur.CompTokens += rec.CompletionTokens
	cur.TotalTokens += rec.PromptTokens + rec.CompletionTokens
	cur.Cost += rec.Cost

	b, _ := json.Marshal(cur)
	_, err = d.sqlDB.Exec(
		`INSERT INTO usageDaily(dateKey, data) VALUES(?, ?) ON CONFLICT(dateKey) DO UPDATE SET data = excluded.data`,
		dateKey, string(b),
	)
	return err
}

func periodCutoff(period string) (string, bool) {
	now := time.Now().UTC()
	switch strings.ToLower(strings.TrimSpace(period)) {
	case "today":
		start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
		return start.Format(time.RFC3339Nano), true
	case "24h":
		return now.Add(-24 * time.Hour).Format(time.RFC3339Nano), true
	case "7d":
		return now.Add(-7 * 24 * time.Hour).Format(time.RFC3339Nano), true
	case "30d":
		return now.Add(-30 * 24 * time.Hour).Format(time.RFC3339Nano), true
	case "60d":
		return now.Add(-60 * 24 * time.Hour).Format(time.RFC3339Nano), true
	case "all", "":
		return "", false
	default:
		return now.Add(-24 * time.Hour).Format(time.RFC3339Nano), true
	}
}

// GetUsageStats computes aggregated totals, breakdowns, daily trend, and recent requests
// for a given period ("today", "24h", "7d", "30d", "all"), optionally scoped to filterAPIKey.
func (d *DB) GetUsageStats(period, filterAPIKey string) (UsageStats, error) {
	if period == "" {
		period = "24h"
	}
	cutoff, hasCutoff := periodCutoff(period)

	query := `SELECT id, timestamp, COALESCE(provider,''), COALESCE(model,''), COALESCE(connectionId,''), COALESCE(apiKey,''), COALESCE(endpoint,''), COALESCE(promptTokens,0), COALESCE(completionTokens,0), COALESCE(cost,0), COALESCE(status,'ok'), COALESCE(tokens,''), COALESCE(meta,'') FROM usageHistory`
	var clauses []string
	var args []any
	if hasCutoff {
		clauses = append(clauses, "timestamp >= ?")
		args = append(args, cutoff)
	}
	if filterAPIKey != "" {
		clauses = append(clauses, "apiKey = ?")
		args = append(args, filterAPIKey)
	}
	if len(clauses) > 0 {
		query += " WHERE " + strings.Join(clauses, " AND ")
	}
	query += " ORDER BY id DESC"

	rows, err := d.sqlDB.Query(query, args...)
	if err != nil {
		return UsageStats{}, err
	}
	defer rows.Close()

	stats := UsageStats{
		Period:         period,
		ByProvider:     []BreakdownRow{},
		ByModel:        []BreakdownRow{},
		ByAPIKey:       []BreakdownRow{},
		ByDay:          []DailyPoint{},
		ActiveRequests: []ActiveRequest{},
		RecentRequests: []UsageRecord{},
	}

	provMap := map[string]*BreakdownRow{}
	modelMap := map[string]*BreakdownRow{}
	keyMap := map[string]*BreakdownRow{}
	dayMap := map[string]*DailyPoint{}

	// Map raw API key -> friendly name for labels.
	keyNames := map[string]string{}
	if keys, err := d.ListApiKeys(); err == nil {
		for _, k := range keys {
			keyNames[k.Key] = k.Name
		}
	}

	var latencySum int64
	var latencyCount int64

	for rows.Next() {
		var r UsageRecord
		var tokensStr, metaStr string
		if err := rows.Scan(
			&r.ID, &r.Timestamp, &r.Provider, &r.Model, &r.ConnectionID, &r.APIKey,
			&r.Endpoint, &r.PromptTokens, &r.CompletionTokens, &r.Cost, &r.Status, &tokensStr, &metaStr,
		); err != nil {
			return UsageStats{}, err
		}
		if tokensStr != "" {
			var tb usageTokensBlob
			if json.Unmarshal([]byte(tokensStr), &tb) == nil {
				r.CachedTokens = tb.CachedTokens
			}
		}
		if metaStr != "" {
			var mb usageMetaBlob
			if json.Unmarshal([]byte(metaStr), &mb) == nil {
				r.LatencyMs = mb.LatencyMs
			}
		}
		r.APIKeyMasked = MaskSecret(r.APIKey)

		lowStatus := strings.ToLower(strings.TrimSpace(r.Status))
		isErr := lowStatus == "error" || strings.HasPrefix(lowStatus, "fail")
		if !isErr && lowStatus != "" && lowStatus != "ok" && lowStatus != "success" {
			if code, err := strconv.Atoi(lowStatus); err == nil && code >= 400 {
				isErr = true
			}
		}
		totalTok := r.PromptTokens + r.CompletionTokens

		stats.Totals.Requests++
		stats.Totals.PromptTokens += r.PromptTokens
		stats.Totals.CompletionTokens += r.CompletionTokens
		stats.Totals.CachedTokens += r.CachedTokens
		stats.Totals.TotalTokens += totalTok
		stats.Totals.Cost += r.Cost
		if isErr {
			stats.Totals.Errors++
		}
		if r.LatencyMs > 0 {
			latencySum += r.LatencyMs
			latencyCount++
		}

		addBreakdown(provMap, r.Provider, r.Provider, r, isErr)
		modelKey := r.Model
		if r.Provider != "" && !strings.Contains(r.Model, "/") {
			modelKey = r.Provider + "/" + r.Model
		}
		addBreakdown(modelMap, modelKey, modelKey, r, isErr)

		kBucket := r.APIKeyMasked
		kLabel := "local"
		if r.APIKey != "" {
			if name := keyNames[r.APIKey]; name != "" {
				kLabel = name
			} else {
				kLabel = r.APIKeyMasked
			}
		} else {
			kBucket = "local"
		}
		addBreakdown(keyMap, kBucket, kLabel, r, isErr)

		day := r.Timestamp
		if len(day) >= 10 {
			day = day[:10]
		}
		dp := dayMap[day]
		if dp == nil {
			dp = &DailyPoint{Date: day}
			dayMap[day] = dp
		}
		dp.Requests++
		dp.PromptTokens += r.PromptTokens
		dp.CompTokens += r.CompletionTokens
		dp.TotalTokens += totalTok
		dp.Cost += r.Cost

		if len(stats.RecentRequests) < 30 {
			stats.RecentRequests = append(stats.RecentRequests, r)
		}
	}
	if err := rows.Err(); err != nil {
		return UsageStats{}, err
	}

	if latencyCount > 0 {
		stats.Totals.AvgLatencyMs = latencySum / latencyCount
	}

	stats.ByProvider = sortBreakdown(provMap)
	stats.ByModel = sortBreakdown(modelMap)
	stats.ByAPIKey = sortBreakdown(keyMap)

	days := make([]DailyPoint, 0, len(dayMap))
	for _, dp := range dayMap {
		days = append(days, *dp)
	}
	sort.Slice(days, func(i, j int) bool { return days[i].Date < days[j].Date })
	stats.ByDay = days

	if ts, err := d.GetTokenSaverStats(); err == nil {
		stats.TokenSavings = ts
	}

	return stats, nil
}

func addBreakdown(m map[string]*BreakdownRow, key, label string, r UsageRecord, isErr bool) {
	if key == "" {
		key = "unknown"
	}
	if label == "" {
		label = key
	}
	row := m[key]
	if row == nil {
		row = &BreakdownRow{Key: key, Label: label}
		m[key] = row
	}
	row.Requests++
	row.PromptTokens += r.PromptTokens
	row.CompletionTokens += r.CompletionTokens
	row.CachedTokens += r.CachedTokens
	row.TotalTokens += r.PromptTokens + r.CompletionTokens
	row.Cost += r.Cost
	if isErr {
		row.Errors++
	}
}

func sortBreakdown(m map[string]*BreakdownRow) []BreakdownRow {
	out := make([]BreakdownRow, 0, len(m))
	for _, v := range m {
		out = append(out, *v)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].TotalTokens != out[j].TotalTokens {
			return out[i].TotalTokens > out[j].TotalTokens
		}
		return out[i].Requests > out[j].Requests
	})
	return out
}

// --- Request Details (requestDetails table) ---

func (d *DB) SaveRequestDetail(detail RequestDetailFull, maxRecords int) (RequestDetailFull, error) {
	if detail.ID == "" {
		detail.ID = uuid.NewString()
	}
	if detail.Timestamp == "" {
		detail.Timestamp = nowISO()
	}
	if detail.Status == "" {
		detail.Status = "success"
	}
	b, err := json.Marshal(detail)
	if err != nil {
		return RequestDetailFull{}, err
	}
	_, err = d.sqlDB.Exec(
		`INSERT INTO requestDetails(id, timestamp, provider, model, connectionId, status, data) VALUES(?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(id) DO UPDATE SET status=excluded.status, data=excluded.data`,
		detail.ID, detail.Timestamp, detail.Provider, detail.Model, detail.ConnectionID, detail.Status, string(b),
	)
	if err != nil {
		return RequestDetailFull{}, err
	}
	if maxRecords > 0 {
		_, _ = d.sqlDB.Exec(
			`DELETE FROM requestDetails WHERE id NOT IN (SELECT id FROM requestDetails ORDER BY timestamp DESC LIMIT ?)`,
			maxRecords,
		)
	}
	return detail, nil
}

// RequestDetailFilter scopes GET /api/usage/request-details.
type RequestDetailFilter struct {
	Limit    int
	Status   string
	Provider string
	Model    string
	Query    string
}

func (d *DB) ListRequestDetails(f RequestDetailFilter) ([]RequestDetailSummary, int, error) {
	if f.Limit <= 0 || f.Limit > 500 {
		f.Limit = 50
	}
	var clauses []string
	var args []any
	if f.Status != "" {
		clauses = append(clauses, "status = ?")
		args = append(args, f.Status)
	}
	if f.Provider != "" {
		clauses = append(clauses, "provider = ?")
		args = append(args, f.Provider)
	}
	if f.Model != "" {
		clauses = append(clauses, "model LIKE ?")
		args = append(args, "%"+f.Model+"%")
	}
	if f.Query != "" {
		clauses = append(clauses, "(model LIKE ? OR provider LIKE ? OR data LIKE ?)")
		q := "%" + f.Query + "%"
		args = append(args, q, q, q)
	}

	where := ""
	if len(clauses) > 0 {
		where = " WHERE " + strings.Join(clauses, " AND ")
	}

	var total int
	if err := d.sqlDB.QueryRow(`SELECT COUNT(*) FROM requestDetails`+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	queryArgs := append(append([]any{}, args...), f.Limit)
	rows, err := d.sqlDB.Query(
		`SELECT id, timestamp, COALESCE(provider,''), COALESCE(model,''), COALESCE(connectionId,''), COALESCE(status,''), data FROM requestDetails`+where+` ORDER BY timestamp DESC LIMIT ?`,
		queryArgs...,
	)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	items := make([]RequestDetailSummary, 0)
	for rows.Next() {
		var id, ts, prov, model, connID, status, dataStr string
		if err := rows.Scan(&id, &ts, &prov, &model, &connID, &status, &dataStr); err != nil {
			return nil, 0, err
		}
		var full RequestDetailFull
		_ = json.Unmarshal([]byte(dataStr), &full)
		full.ID = id
		full.Timestamp = ts
		full.Provider = prov
		full.Model = model
		full.ConnectionID = connID
		full.Status = status
		items = append(items, full.RequestDetailSummary)
	}
	return items, total, rows.Err()
}

func (d *DB) GetRequestDetail(id string) (*RequestDetailFull, error) {
	var dataStr string
	err := d.sqlDB.QueryRow(`SELECT data FROM requestDetails WHERE id = ?`, id).Scan(&dataStr)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	var full RequestDetailFull
	if err := json.Unmarshal([]byte(dataStr), &full); err != nil {
		return nil, err
	}
	return &full, nil
}
