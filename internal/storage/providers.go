package storage

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

var (
	ErrNotFound = errors.New("not found")
	ErrConflict = errors.New("conflict")
)

type connectionDataBlob struct {
	APIKey               string            `json:"apiKey,omitempty"`
	AccessToken          string            `json:"accessToken,omitempty"`
	RefreshToken         string            `json:"refreshToken,omitempty"`
	IDToken              string            `json:"idToken,omitempty"`
	ExpiresAt            string            `json:"expiresAt,omitempty"`
	BaseURL              string            `json:"baseUrl,omitempty"`
	ProxyURL             string            `json:"proxyUrl,omitempty"`
	ProxyPoolID          string            `json:"proxyPoolId,omitempty"`
	TestStatus           string            `json:"testStatus,omitempty"`
	LastError            string            `json:"lastError,omitempty"`
	ErrorCode            int               `json:"errorCode,omitempty"`
	LastErrorAt          string            `json:"lastErrorAt,omitempty"`
	BackoffLevel         int               `json:"backoffLevel,omitempty"`
	LastUsedAt           string            `json:"lastUsedAt,omitempty"`
	ConsecutiveUseCount  int               `json:"consecutiveUseCount,omitempty"`
	ModelLocks           map[string]string `json:"modelLocks,omitempty"`
	ProviderSpecificData map[string]any    `json:"providerSpecificData,omitempty"`
}

func encodeConnData(c ProviderConnection) (string, error) {
	blob := connectionDataBlob{
		APIKey:               c.APIKey,
		AccessToken:          c.AccessToken,
		RefreshToken:         c.RefreshToken,
		IDToken:              c.IDToken,
		ExpiresAt:            c.ExpiresAt,
		BaseURL:              c.BaseURL,
		ProxyURL:             c.ProxyURL,
		ProxyPoolID:          c.ProxyPoolID,
		TestStatus:           c.TestStatus,
		LastError:            c.LastError,
		ErrorCode:            c.ErrorCode,
		LastErrorAt:          c.LastErrorAt,
		BackoffLevel:         c.BackoffLevel,
		LastUsedAt:           c.LastUsedAt,
		ConsecutiveUseCount:  c.ConsecutiveUseCount,
		ModelLocks:           c.ModelLocks,
		ProviderSpecificData: c.ProviderSpecificData,
	}
	b, err := json.Marshal(blob)
	return string(b), err
}

func scanProviderConnection(scanner interface{ Scan(...any) error }) (ProviderConnection, error) {
	var c ProviderConnection
	var isActive int
	var dataStr string
	if err := scanner.Scan(
		&c.ID, &c.Provider, &c.AuthType, &c.Name, &c.Email,
		&c.Priority, &isActive, &dataStr, &c.CreatedAt, &c.UpdatedAt,
	); err != nil {
		return ProviderConnection{}, err
	}
	c.IsActive = isActive == 1
	var blob connectionDataBlob
	if err := json.Unmarshal([]byte(dataStr), &blob); err == nil {
		c.APIKey = blob.APIKey
		c.AccessToken = blob.AccessToken
		c.RefreshToken = blob.RefreshToken
		c.IDToken = blob.IDToken
		c.ExpiresAt = blob.ExpiresAt
		c.BaseURL = blob.BaseURL
		c.ProxyURL = blob.ProxyURL
		c.ProxyPoolID = blob.ProxyPoolID
		c.TestStatus = blob.TestStatus
		c.LastError = blob.LastError
		c.ErrorCode = blob.ErrorCode
		c.LastErrorAt = blob.LastErrorAt
		c.BackoffLevel = blob.BackoffLevel
		c.LastUsedAt = blob.LastUsedAt
		c.ConsecutiveUseCount = blob.ConsecutiveUseCount
		c.ModelLocks = blob.ModelLocks
		c.ProviderSpecificData = blob.ProviderSpecificData
	}
	if c.TestStatus == "" {
		c.TestStatus = "unknown"
	}
	return c, nil
}

// ListProviderConnections returns all connections (optionally filtered by provider and active status).
func (d *DB) ListProviderConnections(provider string, activeOnly bool) ([]ProviderConnection, error) {
	query := `SELECT id, provider, authType, COALESCE(name,''), COALESCE(email,''), COALESCE(priority,1), isActive, data, createdAt, updatedAt FROM providerConnections`
	var clauses []string
	var args []any
	if strings.TrimSpace(provider) != "" {
		clauses = append(clauses, "provider = ?")
		args = append(args, strings.TrimSpace(provider))
	}
	if activeOnly {
		clauses = append(clauses, "isActive = 1")
	}
	if len(clauses) > 0 {
		query += " WHERE " + strings.Join(clauses, " AND ")
	}
	query += " ORDER BY priority ASC, createdAt ASC"

	rows, err := d.sqlDB.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]ProviderConnection, 0)
	for rows.Next() {
		c, err := scanProviderConnection(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// GetProviderConnection retrieves one provider connection by ID.
func (d *DB) GetProviderConnection(id string) (*ProviderConnection, error) {
	row := d.sqlDB.QueryRow(
		`SELECT id, provider, authType, COALESCE(name,''), COALESCE(email,''), COALESCE(priority,1), isActive, data, createdAt, updatedAt FROM providerConnections WHERE id = ?`,
		id,
	)
	c, err := scanProviderConnection(row)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &c, nil
}

// CreateProviderConnection inserts a new upstream provider connection.
func (d *DB) CreateProviderConnection(c ProviderConnection) (ProviderConnection, error) {
	now := nowISO()
	if c.ID == "" {
		c.ID = uuid.NewString()
	}
	if c.AuthType == "" {
		c.AuthType = "apikey"
	}
	if c.Priority <= 0 {
		c.Priority = 1
	}
	if c.TestStatus == "" {
		c.TestStatus = "unknown"
	}
	c.CreatedAt = now
	c.UpdatedAt = now

	dataStr, err := encodeConnData(c)
	if err != nil {
		return ProviderConnection{}, err
	}
	_, err = d.sqlDB.Exec(
		`INSERT INTO providerConnections(id, provider, authType, name, email, priority, isActive, data, createdAt, updatedAt) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		c.ID, c.Provider, c.AuthType, c.Name, c.Email, c.Priority, boolToInt(c.IsActive), dataStr, c.CreatedAt, c.UpdatedAt,
	)
	if err != nil {
		return ProviderConnection{}, err
	}
	d.NotifyChange("providers")
	return c, nil
}

// UpdateProviderConnection saves updated fields for an existing connection.
func (d *DB) UpdateProviderConnection(c ProviderConnection) (ProviderConnection, error) {
	c.UpdatedAt = nowISO()
	dataStr, err := encodeConnData(c)
	if err != nil {
		return ProviderConnection{}, err
	}
	res, err := d.sqlDB.Exec(
		`UPDATE providerConnections SET provider = ?, authType = ?, name = ?, email = ?, priority = ?, isActive = ?, data = ?, updatedAt = ? WHERE id = ?`,
		c.Provider, c.AuthType, c.Name, c.Email, c.Priority, boolToInt(c.IsActive), dataStr, c.UpdatedAt, c.ID,
	)
	if err != nil {
		return ProviderConnection{}, err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ProviderConnection{}, ErrNotFound
	}
	d.NotifyChange("providers")
	return c, nil
}

// DeleteProviderConnection removes a provider connection by ID.
func (d *DB) DeleteProviderConnection(id string) error {
	res, err := d.sqlDB.Exec(`DELETE FROM providerConnections WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	d.NotifyChange("providers")
	return nil
}

// PruneDeadConnections deletes connections with permanent auth/billing errors
// (testStatus in error/unavailable/dead or errorCode 401/402/403).
func (d *DB) PruneDeadConnections() ([]string, error) {
	all, err := d.ListProviderConnections("", false)
	if err != nil {
		return nil, err
	}
	pruned := make([]string, 0)
	for _, c := range all {
		dead := c.ErrorCode == 401 || c.ErrorCode == 402 || c.ErrorCode == 403 ||
			c.TestStatus == "error" || c.TestStatus == "dead" || c.TestStatus == "expired"
		if !dead {
			continue
		}
		if err := d.DeleteProviderConnection(c.ID); err == nil {
			pruned = append(pruned, c.ID)
		}
	}
	return pruned, nil
}

// MarkConnectionModelLock sets a model-scoped or account-wide lock on a connection.
func (d *DB) MarkConnectionModelLock(id, model string, until time.Time, status int, errMsg string, backoffLevel int, accountWide bool) error {
	d.mu.Lock()
	defer d.mu.Unlock()

	c, err := d.GetProviderConnection(id)
	if err != nil {
		return err
	}
	if c.ModelLocks == nil {
		c.ModelLocks = make(map[string]string)
	}
	lockKey := "__all"
	if !accountWide && model != "" {
		lockKey = model
	}
	c.ModelLocks[lockKey] = until.UTC().Format(time.RFC3339Nano)
	c.LastError = errMsg
	c.ErrorCode = status
	c.LastErrorAt = nowISO()
	c.BackoffLevel = backoffLevel
	if accountWide {
		c.TestStatus = "unavailable"
	}
	_, err = d.UpdateProviderConnection(*c)
	return err
}

// ClearConnectionError clears locks for a succeeded model (plus expired locks) and heals status.
func (d *DB) ClearConnectionError(id, model string) error {
	d.mu.Lock()
	defer d.mu.Unlock()

	c, err := d.GetProviderConnection(id)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	if c.ModelLocks != nil {
		delete(c.ModelLocks, model)
		delete(c.ModelLocks, "__all")
		for k, v := range c.ModelLocks {
			if ts, err := time.Parse(time.RFC3339Nano, v); err == nil && !ts.After(now) {
				delete(c.ModelLocks, k)
			}
		}
	}
	if len(c.ModelLocks) == 0 {
		c.TestStatus = "active"
		c.LastError = ""
		c.ErrorCode = 0
		c.LastErrorAt = ""
		c.BackoffLevel = 0
	}
	_, err = d.UpdateProviderConnection(*c)
	return err
}

// TouchConnectionUsage updates lastUsedAt and consecutiveUseCount.
func (d *DB) TouchConnectionUsage(id string, consecutiveCount int) error {
	d.mu.Lock()
	defer d.mu.Unlock()

	c, err := d.GetProviderConnection(id)
	if err != nil {
		return err
	}
	c.LastUsedAt = nowISO()
	if consecutiveCount >= 0 {
		c.ConsecutiveUseCount = consecutiveCount
	}
	_, err = d.UpdateProviderConnection(*c)
	return err
}

// CountProviderConnections returns total and active counts.
func (d *DB) CountProviderConnections() (active int, total int, err error) {
	err = d.sqlDB.QueryRow(`SELECT COALESCE(SUM(CASE WHEN isActive = 1 THEN 1 ELSE 0 END), 0), COUNT(*) FROM providerConnections`).Scan(&active, &total)
	return active, total, err
}

// --- Custom Provider Nodes (providerNodes table) ---

type nodeDataBlob struct {
	Prefix  string   `json:"prefix"`
	BaseURL string   `json:"baseUrl"`
	APIType string   `json:"apiType,omitempty"`
	Models  []string `json:"models,omitempty"`
}

func scanProviderNode(scanner interface{ Scan(...any) error }) (ProviderNode, error) {
	var n ProviderNode
	var dataStr string
	if err := scanner.Scan(&n.ID, &n.Type, &n.Name, &dataStr, &n.CreatedAt, &n.UpdatedAt); err != nil {
		return ProviderNode{}, err
	}
	var blob nodeDataBlob
	if err := json.Unmarshal([]byte(dataStr), &blob); err == nil {
		n.Prefix = blob.Prefix
		n.BaseURL = blob.BaseURL
		n.APIType = blob.APIType
		n.Models = blob.Models
	}
	if n.Models == nil {
		n.Models = []string{}
	}
	return n, nil
}

func (d *DB) ListProviderNodes(nodeType string) ([]ProviderNode, error) {
	query := `SELECT id, COALESCE(type,''), COALESCE(name,''), data, createdAt, updatedAt FROM providerNodes`
	var args []any
	if nodeType != "" {
		query += ` WHERE type = ?`
		args = append(args, nodeType)
	}
	query += ` ORDER BY createdAt ASC`
	rows, err := d.sqlDB.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]ProviderNode, 0)
	for rows.Next() {
		n, err := scanProviderNode(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

func (d *DB) GetProviderNode(id string) (*ProviderNode, error) {
	row := d.sqlDB.QueryRow(`SELECT id, COALESCE(type,''), COALESCE(name,''), data, createdAt, updatedAt FROM providerNodes WHERE id = ?`, id)
	n, err := scanProviderNode(row)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &n, nil
}

func (d *DB) CreateProviderNode(n ProviderNode) (ProviderNode, error) {
	now := nowISO()
	if n.ID == "" {
		n.ID = fmt.Sprintf("%s-%s", n.Type, uuid.NewString()[:8])
	}
	if n.Type == "" {
		n.Type = "openai-compatible"
	}
	if n.Models == nil {
		n.Models = []string{}
	}
	n.Prefix = strings.TrimSpace(n.Prefix)
	n.BaseURL = strings.TrimRight(strings.TrimSpace(n.BaseURL), "/")
	n.CreatedAt = now
	n.UpdatedAt = now
	b, err := json.Marshal(nodeDataBlob{
		Prefix:  n.Prefix,
		BaseURL: n.BaseURL,
		APIType: n.APIType,
		Models:  n.Models,
	})
	if err != nil {
		return ProviderNode{}, err
	}
	_, err = d.sqlDB.Exec(
		`INSERT INTO providerNodes(id, type, name, data, createdAt, updatedAt) VALUES(?, ?, ?, ?, ?, ?)`,
		n.ID, n.Type, n.Name, string(b), n.CreatedAt, n.UpdatedAt,
	)
	if err != nil {
		return ProviderNode{}, err
	}
	d.NotifyChange("nodes")
	return n, nil
}

func (d *DB) UpdateProviderNode(n ProviderNode) (ProviderNode, error) {
	n.Prefix = strings.TrimSpace(n.Prefix)
	n.BaseURL = strings.TrimRight(strings.TrimSpace(n.BaseURL), "/")
	n.UpdatedAt = nowISO()
	if n.Models == nil {
		n.Models = []string{}
	}
	b, err := json.Marshal(nodeDataBlob{
		Prefix:  n.Prefix,
		BaseURL: n.BaseURL,
		APIType: n.APIType,
		Models:  n.Models,
	})
	if err != nil {
		return ProviderNode{}, err
	}
	res, err := d.sqlDB.Exec(
		`UPDATE providerNodes SET type = ?, name = ?, data = ?, updatedAt = ? WHERE id = ?`,
		n.Type, n.Name, string(b), n.UpdatedAt, n.ID,
	)
	if err != nil {
		return ProviderNode{}, err
	}
	rowsAffected, _ := res.RowsAffected()
	if rowsAffected == 0 {
		return ProviderNode{}, ErrNotFound
	}
	d.NotifyChange("nodes")
	return n, nil
}

func (d *DB) DeleteProviderNode(id string) error {
	res, err := d.sqlDB.Exec(`DELETE FROM providerNodes WHERE id = ?`, id)
	if err != nil {
		return err
	}
	rowsAffected, _ := res.RowsAffected()
	if rowsAffected == 0 {
		return ErrNotFound
	}
	d.NotifyChange("nodes")
	return nil
}
