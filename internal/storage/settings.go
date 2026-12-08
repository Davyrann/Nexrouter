package storage

import (
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"
)

const maxSettingsHistory = 50

// GetSettings loads the singleton settings row merged with DefaultSettings().
func (d *DB) GetSettings() (Settings, error) {
	merged := DefaultSettings()
	var raw string
	err := d.sqlDB.QueryRow(`SELECT data FROM settings WHERE id = 1`).Scan(&raw)
	if err == sql.ErrNoRows {
		return merged, nil
	}
	if err != nil {
		return merged, err
	}
	if err := json.Unmarshal([]byte(raw), &merged); err != nil {
		return DefaultSettings(), nil
	}
	// Backfill zero values for required positive numeric defaults if missing.
	if merged.AccountStrategy == "" {
		merged.AccountStrategy = "fill-first"
	}
	if merged.StickyRoundRobinLimit <= 0 {
		merged.StickyRoundRobinLimit = 3
	}
	if merged.ComboStrategy == "" {
		merged.ComboStrategy = "fallback"
	}
	if merged.ComboStickyRoundRobinLimit <= 0 {
		merged.ComboStickyRoundRobinLimit = 1
	}
	if merged.MaxMessagesLimit <= 0 {
		merged.MaxMessagesLimit = 40
	}
	if merged.SemanticCacheTTLSec <= 0 {
		merged.SemanticCacheTTLSec = 300
	}
	if merged.SemanticCacheMaxEntries <= 0 {
		merged.SemanticCacheMaxEntries = 500
	}
	if merged.ObservabilityMaxRecords <= 0 {
		merged.ObservabilityMaxRecords = 1000
	}
	if merged.ProviderStrategies == nil {
		merged.ProviderStrategies = map[string]ProviderStrategyCfg{}
	}
	if merged.ProviderOverrides == nil {
		merged.ProviderOverrides = map[string]ProviderOverrideCfg{}
	}
	return merged, nil
}

// PatchSettings atomically merges partial JSON updates into settings,
// records a redacted before-image snapshot in settingsHistory, and returns the updated settings.
func (d *DB) PatchSettings(patch map[string]any, actor, reason string) (Settings, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	before, err := d.GetSettings()
	if err != nil {
		return Settings{}, err
	}

	// Never let raw patch overwrite password hash through generic settings patch unless explicitly set via SetAdminPasswordHash.
	cleanPatch := make(map[string]any, len(patch))
	for k, v := range patch {
		if k == "password" || k == "passwordHash" {
			continue
		}
		cleanPatch[k] = v
	}

	// Convert current settings into a generic map, apply patch keys, and unmarshal back into Settings.
	curBytes, err := json.Marshal(before)
	if err != nil {
		return Settings{}, err
	}
	var mergedMap map[string]any
	if err := json.Unmarshal(curBytes, &mergedMap); err != nil {
		return Settings{}, err
	}
	for k, v := range cleanPatch {
		mergedMap[k] = v
	}

	nextBytes, err := json.Marshal(mergedMap)
	if err != nil {
		return Settings{}, err
	}
	next := DefaultSettings()
	if err := json.Unmarshal(nextBytes, &next); err != nil {
		return Settings{}, err
	}
	// Preserve existing password hash verbatim.
	next.PasswordHash = before.PasswordHash

	tx, err := d.sqlDB.Begin()
	if err != nil {
		return Settings{}, err
	}
	defer tx.Rollback()

	if err := insertSettingsHistoryTx(tx, before.Redacted(), actor, reason); err != nil {
		return Settings{}, err
	}

	saveBytes, err := json.Marshal(next)
	if err != nil {
		return Settings{}, err
	}
	if _, err := tx.Exec(
		`INSERT INTO settings(id, data) VALUES(1, ?) ON CONFLICT(id) DO UPDATE SET data = excluded.data`,
		string(saveBytes),
	); err != nil {
		return Settings{}, err
	}

	if err := tx.Commit(); err != nil {
		return Settings{}, err
	}
	d.NotifyChange("settings")
	return next, nil
}

// SetAdminPasswordHash updates only the stored bcrypt password hash without exposing it in history.
func (d *DB) SetAdminPasswordHash(hash string) error {
	d.mu.Lock()
	defer d.mu.Unlock()

	cur, err := d.GetSettings()
	if err != nil {
		return err
	}
	cur.PasswordHash = hash
	b, err := json.Marshal(cur)
	if err != nil {
		return err
	}
	_, err = d.sqlDB.Exec(
		`INSERT INTO settings(id, data) VALUES(1, ?) ON CONFLICT(id) DO UPDATE SET data = excluded.data`,
		string(b),
	)
	return err
}

// ListSettingsHistory returns recent before-image snapshots newest-first.
func (d *DB) ListSettingsHistory(limit int) ([]SettingsHistoryItem, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := d.sqlDB.Query(`SELECT id, at, COALESCE(actor,''), COALESCE(reason,''), snapshot FROM settingsHistory ORDER BY at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]SettingsHistoryItem, 0)
	for rows.Next() {
		var item SettingsHistoryItem
		var snapStr string
		if err := rows.Scan(&item.ID, &item.At, &item.Actor, &item.Reason, &snapStr); err != nil {
			return nil, err
		}
		snap := DefaultSettings()
		_ = json.Unmarshal([]byte(snapStr), &snap)
		item.Snapshot = snap.Redacted()
		out = append(out, item)
	}
	return out, rows.Err()
}

// RollbackSettings restores settings from a settingsHistory snapshot ID while preserving
// the current password hash and snapshotting the pre-rollback state.
func (d *DB) RollbackSettings(historyID, actor string) (Settings, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	var snapStr string
	err := d.sqlDB.QueryRow(`SELECT snapshot FROM settingsHistory WHERE id = ?`, historyID).Scan(&snapStr)
	if err == sql.ErrNoRows {
		return Settings{}, fmt.Errorf("settings history snapshot %q not found", historyID)
	}
	if err != nil {
		return Settings{}, err
	}

	before, err := d.GetSettings()
	if err != nil {
		return Settings{}, err
	}

	target := DefaultSettings()
	if err := json.Unmarshal([]byte(snapStr), &target); err != nil {
		return Settings{}, fmt.Errorf("decode snapshot: %w", err)
	}
	target.PasswordHash = before.PasswordHash

	tx, err := d.sqlDB.Begin()
	if err != nil {
		return Settings{}, err
	}
	defer tx.Rollback()

	if err := insertSettingsHistoryTx(tx, before.Redacted(), actor, "rollback:"+historyID); err != nil {
		return Settings{}, err
	}

	b, err := json.Marshal(target)
	if err != nil {
		return Settings{}, err
	}
	if _, err := tx.Exec(
		`INSERT INTO settings(id, data) VALUES(1, ?) ON CONFLICT(id) DO UPDATE SET data = excluded.data`,
		string(b),
	); err != nil {
		return Settings{}, err
	}
	if err := tx.Commit(); err != nil {
		return Settings{}, err
	}
	return target, nil
}

func insertSettingsHistoryTx(tx *sql.Tx, snap Settings, actor, reason string) error {
	if actor == "" {
		actor = "admin"
	}
	if reason == "" {
		reason = "settings.update"
	}
	b, err := json.Marshal(snap.Redacted())
	if err != nil {
		return err
	}
	if _, err := tx.Exec(
		`INSERT INTO settingsHistory(id, at, actor, reason, snapshot) VALUES(?, ?, ?, ?, ?)`,
		uuid.NewString(), nowISO(), actor, reason, string(b),
	); err != nil {
		return err
	}
	// Trim oldest snapshots past retention limit.
	_, _ = tx.Exec(
		`DELETE FROM settingsHistory WHERE id NOT IN (SELECT id FROM settingsHistory ORDER BY at DESC LIMIT ?)`,
		maxSettingsHistory,
	)
	return nil
}
