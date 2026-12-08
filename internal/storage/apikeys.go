package storage

import (
	"database/sql"
	"encoding/json"
	"strings"
	"time"

	"github.com/google/uuid"
)

func parsePermissionsJSON(raw string) Permissions {
	if strings.TrimSpace(raw) == "" {
		return DefaultPermissions()
	}
	var p Permissions
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		return DefaultPermissions()
	}
	return p
}

func scanApiKey(scanner interface{ Scan(...any) error }) (ApiKey, error) {
	var k ApiKey
	var isActive int
	var permStr string
	var lastReset, expiresAt sql.NullString
	if err := scanner.Scan(
		&k.ID, &k.Key, &k.Name, &k.MachineID, &isActive, &k.CreatedAt,
		&k.TokenLimit, &k.UsedTokens, &k.ResetInterval, &lastReset,
		&k.AllowedModels, &k.RPMLimit, &k.TPMLimit, &k.IPWhitelist,
		&expiresAt, &k.SystemPrompt, &permStr, &k.CreatedBy,
	); err != nil {
		return ApiKey{}, err
	}
	k.IsActive = isActive == 1
	k.LastResetAt = lastReset.String
	k.ExpiresAt = expiresAt.String
	if k.ResetInterval == "" {
		k.ResetInterval = "never"
	}
	if k.AllowedModels == "" {
		k.AllowedModels = "*"
	}
	k.Permissions = parsePermissionsJSON(permStr)
	return k, nil
}

const apiKeyColumns = `id, key, COALESCE(name,''), COALESCE(machineId,''), isActive, createdAt, COALESCE(tokenLimit,0), COALESCE(usedTokens,0), COALESCE(resetInterval,'never'), lastResetAt, COALESCE(allowedModels,'*'), COALESCE(rpmLimit,0), COALESCE(tpmLimit,0), COALESCE(ipWhitelist,''), expiresAt, COALESCE(systemPrompt,''), COALESCE(permissions,''), COALESCE(createdBy,'')`

func (d *DB) ListApiKeys() ([]ApiKey, error) {
	rows, err := d.sqlDB.Query(`SELECT ` + apiKeyColumns + ` FROM apiKeys ORDER BY createdAt ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]ApiKey, 0)
	for rows.Next() {
		k, err := scanApiKey(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

func (d *DB) GetApiKeyByID(id string) (*ApiKey, error) {
	row := d.sqlDB.QueryRow(`SELECT `+apiKeyColumns+` FROM apiKeys WHERE id = ?`, id)
	k, err := scanApiKey(row)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &k, nil
}

func (d *DB) GetApiKeyByRawKey(rawKey string) (*ApiKey, error) {
	row := d.sqlDB.QueryRow(`SELECT `+apiKeyColumns+` FROM apiKeys WHERE key = ?`, rawKey)
	k, err := scanApiKey(row)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &k, nil
}

func (d *DB) CreateApiKey(k ApiKey) (ApiKey, error) {
	now := nowISO()
	if k.ID == "" {
		k.ID = uuid.NewString()
	}
	if k.ResetInterval == "" {
		k.ResetInterval = "never"
	}
	if k.AllowedModels == "" {
		k.AllowedModels = "*"
	}
	if k.CreatedAt == "" {
		k.CreatedAt = now
	}
	if k.LastResetAt == "" {
		k.LastResetAt = now
	}
	permBytes, _ := json.Marshal(k.Permissions)
	_, err := d.sqlDB.Exec(
		`INSERT INTO apiKeys(id, key, name, machineId, isActive, createdAt, tokenLimit, usedTokens, resetInterval, lastResetAt, allowedModels, rpmLimit, tpmLimit, ipWhitelist, expiresAt, systemPrompt, permissions, createdBy) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		k.ID, k.Key, k.Name, k.MachineID, boolToInt(k.IsActive), k.CreatedAt,
		k.TokenLimit, k.UsedTokens, k.ResetInterval, k.LastResetAt,
		k.AllowedModels, k.RPMLimit, k.TPMLimit, k.IPWhitelist,
		nullStr(k.ExpiresAt), k.SystemPrompt, string(permBytes), k.CreatedBy,
	)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return ApiKey{}, ErrConflict
		}
		return ApiKey{}, err
	}
	d.NotifyChange("keys")
	return k, nil
}

func (d *DB) UpdateApiKey(k ApiKey) (ApiKey, error) {
	permBytes, _ := json.Marshal(k.Permissions)
	res, err := d.sqlDB.Exec(
		`UPDATE apiKeys SET key = ?, name = ?, machineId = ?, isActive = ?, tokenLimit = ?, usedTokens = ?, resetInterval = ?, lastResetAt = ?, allowedModels = ?, rpmLimit = ?, tpmLimit = ?, ipWhitelist = ?, expiresAt = ?, systemPrompt = ?, permissions = ?, createdBy = ? WHERE id = ?`,
		k.Key, k.Name, k.MachineID, boolToInt(k.IsActive), k.TokenLimit, k.UsedTokens,
		k.ResetInterval, nullStr(k.LastResetAt), k.AllowedModels, k.RPMLimit, k.TPMLimit,
		k.IPWhitelist, nullStr(k.ExpiresAt), k.SystemPrompt, string(permBytes), k.CreatedBy, k.ID,
	)
	if err != nil {
		return ApiKey{}, err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ApiKey{}, ErrNotFound
	}
	d.NotifyChange("keys")
	return k, nil
}

func (d *DB) DeleteApiKey(id string) error {
	_, _ = d.sqlDB.Exec(`DELETE FROM apiKeyAcls WHERE apiKeyId = ?`, id)
	_, _ = d.sqlDB.Exec(`DELETE FROM shareTokens WHERE apiKeyId = ?`, id)
	res, err := d.sqlDB.Exec(`DELETE FROM apiKeys WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	d.NotifyChange("keys")
	return nil
}

// AddApiKeyUsedTokens increments usedTokens for a key.
func (d *DB) AddApiKeyUsedTokens(rawKey string, delta int64) error {
	if rawKey == "" || delta <= 0 {
		return nil
	}
	_, err := d.sqlDB.Exec(`UPDATE apiKeys SET usedTokens = COALESCE(usedTokens, 0) + ? WHERE key = ?`, delta, rawKey)
	return err
}

// ResetApiKeyQuota resets usedTokens to 0 and records lastResetAt.
func (d *DB) ResetApiKeyQuota(id string, at time.Time) error {
	_, err := d.sqlDB.Exec(`UPDATE apiKeys SET usedTokens = 0, lastResetAt = ? WHERE id = ?`, at.UTC().Format(time.RFC3339Nano), id)
	return err
}

func (d *DB) CountActiveApiKeys() (int, error) {
	var n int
	err := d.sqlDB.QueryRow(`SELECT COUNT(*) FROM apiKeys WHERE isActive = 1`).Scan(&n)
	return n, err
}

// --- API Key ACLs (apiKeyAcls table) ---

func parseStringList(raw string) []string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return []string{}
	}
	if strings.HasPrefix(s, "[") {
		var list []string
		if err := json.Unmarshal([]byte(s), &list); err == nil {
			return list
		}
	}
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return out
}

func (d *DB) GetApiKeyACL(apiKeyID string) (*ApiKeyACL, error) {
	var deniedStr, allowedProvStr, notes, updatedAt string
	err := d.sqlDB.QueryRow(
		`SELECT COALESCE(deniedModels,''), COALESCE(allowedProviders,''), COALESCE(notes,''), COALESCE(updatedAt,'') FROM apiKeyAcls WHERE apiKeyId = ?`,
		apiKeyID,
	).Scan(&deniedStr, &allowedProvStr, &notes, &updatedAt)
	if err == sql.ErrNoRows {
		return &ApiKeyACL{
			APIKeyID:         apiKeyID,
			DeniedModels:     []string{},
			AllowedProviders: []string{},
		}, nil
	}
	if err != nil {
		return nil, err
	}
	return &ApiKeyACL{
		APIKeyID:         apiKeyID,
		DeniedModels:     parseStringList(deniedStr),
		AllowedProviders: parseStringList(allowedProvStr),
		Notes:            notes,
		UpdatedAt:        updatedAt,
	}, nil
}

func (d *DB) SetApiKeyACL(acl ApiKeyACL) (ApiKeyACL, error) {
	if acl.DeniedModels == nil {
		acl.DeniedModels = []string{}
	}
	if acl.AllowedProviders == nil {
		acl.AllowedProviders = []string{}
	}
	acl.UpdatedAt = nowISO()
	deniedJSON, _ := json.Marshal(acl.DeniedModels)
	provJSON, _ := json.Marshal(acl.AllowedProviders)
	_, err := d.sqlDB.Exec(
		`INSERT INTO apiKeyAcls(apiKeyId, deniedModels, allowedProviders, notes, updatedAt) VALUES(?, ?, ?, ?, ?)
		 ON CONFLICT(apiKeyId) DO UPDATE SET deniedModels=excluded.deniedModels, allowedProviders=excluded.allowedProviders, notes=excluded.notes, updatedAt=excluded.updatedAt`,
		acl.APIKeyID, string(deniedJSON), string(provJSON), acl.Notes, acl.UpdatedAt,
	)
	return acl, err
}

func (d *DB) DeleteApiKeyACL(apiKeyID string) error {
	_, err := d.sqlDB.Exec(`DELETE FROM apiKeyAcls WHERE apiKeyId = ?`, apiKeyID)
	return err
}

// --- Share Tokens (shareTokens table) ---

func (d *DB) ListShareTokensForKey(apiKeyID string) ([]ShareToken, error) {
	rows, err := d.sqlDB.Query(
		`SELECT token, apiKeyId, COALESCE(label,''), COALESCE(expiresAt,''), viewCount, COALESCE(lastViewedAt,''), createdAt FROM shareTokens WHERE apiKeyId = ? ORDER BY createdAt DESC`,
		apiKeyID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]ShareToken, 0)
	for rows.Next() {
		var st ShareToken
		if err := rows.Scan(&st.Token, &st.APIKeyID, &st.Label, &st.ExpiresAt, &st.ViewCount, &st.LastViewedAt, &st.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, st)
	}
	return out, rows.Err()
}

func (d *DB) CreateShareToken(st ShareToken) (ShareToken, error) {
	if st.Token == "" {
		st.Token = strings.ReplaceAll(uuid.NewString(), "-", "")
	}
	if st.CreatedAt == "" {
		st.CreatedAt = nowISO()
	}
	_, err := d.sqlDB.Exec(
		`INSERT INTO shareTokens(token, apiKeyId, label, expiresAt, viewCount, lastViewedAt, createdAt) VALUES(?, ?, ?, ?, 0, NULL, ?)`,
		st.Token, st.APIKeyID, st.Label, nullStr(st.ExpiresAt), st.CreatedAt,
	)
	return st, err
}

func (d *DB) GetShareToken(token string) (*ShareToken, error) {
	var st ShareToken
	err := d.sqlDB.QueryRow(
		`SELECT token, apiKeyId, COALESCE(label,''), COALESCE(expiresAt,''), viewCount, COALESCE(lastViewedAt,''), createdAt FROM shareTokens WHERE token = ?`,
		token,
	).Scan(&st.Token, &st.APIKeyID, &st.Label, &st.ExpiresAt, &st.ViewCount, &st.LastViewedAt, &st.CreatedAt)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &st, nil
}

func (d *DB) TouchShareToken(token string) error {
	_, err := d.sqlDB.Exec(`UPDATE shareTokens SET viewCount = viewCount + 1, lastViewedAt = ? WHERE token = ?`, nowISO(), token)
	return err
}

func (d *DB) DeleteShareToken(token string) error {
	res, err := d.sqlDB.Exec(`DELETE FROM shareTokens WHERE token = ?`, token)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// --- Teams (teams table) ---

const teamColumns = `id, name, COALESCE(apiKey,''), enabled, COALESCE(description,''), COALESCE(allowedModels,'*'), COALESCE(allowedProviders,'*'), COALESCE(rpmLimit,0), COALESCE(dailyLimit,0), COALESCE(monthlyLimit,0), COALESCE(dailySpendLimitUsd,0), COALESCE(monthlySpendLimitUsd,0), createdAt, updatedAt`

func scanTeam(scanner interface{ Scan(...any) error }) (Team, error) {
	var t Team
	var enabled int
	if err := scanner.Scan(
		&t.ID, &t.Name, &t.APIKey, &enabled, &t.Description, &t.AllowedModels, &t.AllowedProviders,
		&t.RPMLimit, &t.DailyLimit, &t.MonthlyLimit, &t.DailySpendLimitUSD, &t.MonthlySpendLimitUSD,
		&t.CreatedAt, &t.UpdatedAt,
	); err != nil {
		return Team{}, err
	}
	t.Enabled = enabled == 1
	t.APIKeyMasked = MaskSecret(t.APIKey)
	return t, nil
}

func (d *DB) ListTeams() ([]Team, error) {
	rows, err := d.sqlDB.Query(`SELECT ` + teamColumns + ` FROM teams ORDER BY createdAt ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Team, 0)
	for rows.Next() {
		t, err := scanTeam(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (d *DB) GetTeamByID(id string) (*Team, error) {
	row := d.sqlDB.QueryRow(`SELECT `+teamColumns+` FROM teams WHERE id = ?`, id)
	t, err := scanTeam(row)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &t, nil
}

func (d *DB) GetTeamByAPIKey(apiKey string) (*Team, error) {
	row := d.sqlDB.QueryRow(`SELECT `+teamColumns+` FROM teams WHERE apiKey = ?`, apiKey)
	t, err := scanTeam(row)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &t, nil
}

func (d *DB) CreateTeam(t Team) (Team, error) {
	now := nowISO()
	if t.ID == "" {
		t.ID = uuid.NewString()
	}
	if t.AllowedModels == "" {
		t.AllowedModels = "*"
	}
	if t.AllowedProviders == "" {
		t.AllowedProviders = "*"
	}
	t.CreatedAt = now
	t.UpdatedAt = now
	t.APIKeyMasked = MaskSecret(t.APIKey)
	_, err := d.sqlDB.Exec(
		`INSERT INTO teams(id, name, apiKey, enabled, description, allowedModels, allowedProviders, rpmLimit, dailyLimit, monthlyLimit, dailySpendLimitUsd, monthlySpendLimitUsd, createdAt, updatedAt) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		t.ID, t.Name, t.APIKey, boolToInt(t.Enabled), t.Description, t.AllowedModels, t.AllowedProviders,
		t.RPMLimit, t.DailyLimit, t.MonthlyLimit, t.DailySpendLimitUSD, t.MonthlySpendLimitUSD,
		t.CreatedAt, t.UpdatedAt,
	)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return Team{}, ErrConflict
		}
		return Team{}, err
	}
	return t, nil
}

func (d *DB) UpdateTeam(t Team) (Team, error) {
	t.UpdatedAt = nowISO()
	t.APIKeyMasked = MaskSecret(t.APIKey)
	res, err := d.sqlDB.Exec(
		`UPDATE teams SET name = ?, enabled = ?, description = ?, allowedModels = ?, allowedProviders = ?, rpmLimit = ?, dailyLimit = ?, monthlyLimit = ?, dailySpendLimitUsd = ?, monthlySpendLimitUsd = ?, updatedAt = ? WHERE id = ?`,
		t.Name, boolToInt(t.Enabled), t.Description, t.AllowedModels, t.AllowedProviders,
		t.RPMLimit, t.DailyLimit, t.MonthlyLimit, t.DailySpendLimitUSD, t.MonthlySpendLimitUSD,
		t.UpdatedAt, t.ID,
	)
	if err != nil {
		return Team{}, err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return Team{}, ErrNotFound
	}
	return t, nil
}

func (d *DB) DeleteTeam(id string) error {
	res, err := d.sqlDB.Exec(`DELETE FROM teams WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// GetSpendSinceUSD returns total cost in USD recorded in usageHistory for an API key since a UTC timestamp.
func (d *DB) GetSpendSinceUSD(apiKey string, since time.Time) (float64, error) {
	var total float64
	err := d.sqlDB.QueryRow(
		`SELECT COALESCE(SUM(cost), 0) FROM usageHistory WHERE apiKey = ? AND timestamp >= ?`,
		apiKey, since.UTC().Format(time.RFC3339Nano),
	).Scan(&total)
	return total, err
}

func nullStr(s string) any {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return s
}
