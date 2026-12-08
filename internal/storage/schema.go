package storage

import (
	"database/sql"
	"fmt"
	"strings"
)

const SchemaVersion = 16

const pragmaSQL = `
PRAGMA journal_mode = WAL;
PRAGMA synchronous = NORMAL;
PRAGMA temp_store = MEMORY;
PRAGMA cache_size = -1000;
PRAGMA mmap_size = 0;
PRAGMA foreign_keys = ON;
PRAGMA busy_timeout = 10000;
`

const schemaSQL = `
CREATE TABLE IF NOT EXISTS _meta (
	key TEXT PRIMARY KEY,
	value TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS settings (
	id INTEGER PRIMARY KEY CHECK (id = 1),
	data TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS providerConnections (
	id TEXT PRIMARY KEY,
	provider TEXT NOT NULL,
	authType TEXT NOT NULL,
	name TEXT,
	email TEXT,
	priority INTEGER DEFAULT 1,
	isActive INTEGER DEFAULT 1,
	data TEXT NOT NULL,
	createdAt TEXT NOT NULL,
	updatedAt TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_pc_provider ON providerConnections(provider);
CREATE INDEX IF NOT EXISTS idx_pc_provider_active ON providerConnections(provider, isActive);
CREATE INDEX IF NOT EXISTS idx_pc_priority ON providerConnections(provider, priority);

CREATE TABLE IF NOT EXISTS providerNodes (
	id TEXT PRIMARY KEY,
	type TEXT,
	name TEXT,
	data TEXT NOT NULL,
	createdAt TEXT NOT NULL,
	updatedAt TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_pn_type ON providerNodes(type);

CREATE TABLE IF NOT EXISTS proxyPools (
	id TEXT PRIMARY KEY,
	isActive INTEGER DEFAULT 1,
	testStatus TEXT,
	data TEXT NOT NULL,
	createdAt TEXT NOT NULL,
	updatedAt TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_pp_active ON proxyPools(isActive);
CREATE INDEX IF NOT EXISTS idx_pp_status ON proxyPools(testStatus);

CREATE TABLE IF NOT EXISTS apiKeys (
	id TEXT PRIMARY KEY,
	key TEXT UNIQUE NOT NULL,
	name TEXT,
	machineId TEXT,
	isActive INTEGER DEFAULT 1,
	createdAt TEXT NOT NULL,
	tokenLimit INTEGER DEFAULT 0,
	usedTokens INTEGER DEFAULT 0,
	resetInterval TEXT DEFAULT 'never',
	lastResetAt TEXT,
	allowedModels TEXT DEFAULT '*',
	rpmLimit INTEGER DEFAULT 0,
	tpmLimit INTEGER DEFAULT 0,
	ipWhitelist TEXT DEFAULT '',
	expiresAt TEXT,
	systemPrompt TEXT DEFAULT '',
	permissions TEXT DEFAULT '',
	createdBy TEXT DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_ak_key ON apiKeys(key);

CREATE TABLE IF NOT EXISTS teams (
	id TEXT PRIMARY KEY,
	name TEXT UNIQUE NOT NULL,
	apiKey TEXT,
	enabled INTEGER DEFAULT 1,
	description TEXT DEFAULT '',
	allowedModels TEXT DEFAULT '*',
	allowedProviders TEXT DEFAULT '*',
	rpmLimit INTEGER DEFAULT 0,
	dailyLimit INTEGER DEFAULT 0,
	monthlyLimit INTEGER DEFAULT 0,
	dailySpendLimitUsd REAL DEFAULT 0,
	monthlySpendLimitUsd REAL DEFAULT 0,
	createdAt TEXT NOT NULL,
	updatedAt TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_team_name ON teams(name);
CREATE INDEX IF NOT EXISTS idx_team_apikey ON teams(apiKey);

CREATE TABLE IF NOT EXISTS combos (
	id TEXT PRIMARY KEY,
	name TEXT UNIQUE NOT NULL,
	kind TEXT DEFAULT 'llm',
	models TEXT NOT NULL,
	contextWindow INTEGER DEFAULT 0,
	strategy TEXT DEFAULT 'fallback',
	judgeModel TEXT DEFAULT '',
	stickyLimit INTEGER DEFAULT 1,
	capabilityAutoSwitch INTEGER DEFAULT 1,
	createdAt TEXT NOT NULL,
	updatedAt TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_combo_name ON combos(name);

CREATE TABLE IF NOT EXISTS kv (
	scope TEXT NOT NULL,
	key TEXT NOT NULL,
	value TEXT NOT NULL,
	PRIMARY KEY (scope, key)
);
CREATE INDEX IF NOT EXISTS idx_kv_scope ON kv(scope);

CREATE TABLE IF NOT EXISTS usageHistory (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	timestamp TEXT NOT NULL,
	provider TEXT,
	model TEXT,
	connectionId TEXT,
	apiKey TEXT,
	endpoint TEXT,
	promptTokens INTEGER DEFAULT 0,
	completionTokens INTEGER DEFAULT 0,
	cost REAL DEFAULT 0,
	status TEXT,
	tokens TEXT,
	meta TEXT
);
CREATE INDEX IF NOT EXISTS idx_uh_ts ON usageHistory(timestamp DESC);
CREATE INDEX IF NOT EXISTS idx_uh_provider ON usageHistory(provider);
CREATE INDEX IF NOT EXISTS idx_uh_model ON usageHistory(model);
CREATE INDEX IF NOT EXISTS idx_uh_conn ON usageHistory(connectionId);
CREATE INDEX IF NOT EXISTS idx_uh_apikey ON usageHistory(apiKey);

CREATE TABLE IF NOT EXISTS usageDaily (
	dateKey TEXT PRIMARY KEY,
	data TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS requestDetails (
	id TEXT PRIMARY KEY,
	timestamp TEXT NOT NULL,
	provider TEXT,
	model TEXT,
	connectionId TEXT,
	status TEXT,
	data TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_rd_ts ON requestDetails(timestamp DESC);
CREATE INDEX IF NOT EXISTS idx_rd_provider ON requestDetails(provider);
CREATE INDEX IF NOT EXISTS idx_rd_model ON requestDetails(model);
CREATE INDEX IF NOT EXISTS idx_rd_conn ON requestDetails(connectionId);

CREATE TABLE IF NOT EXISTS vouchers (
	id TEXT PRIMARY KEY,
	code TEXT UNIQUE NOT NULL,
	name TEXT,
	description TEXT DEFAULT '',
	tokenLimit INTEGER DEFAULT 100000,
	allowedModels TEXT DEFAULT '*',
	rpmLimit INTEGER DEFAULT 0,
	tpmLimit INTEGER DEFAULT 0,
	expiresInDays INTEGER DEFAULT 30,
	maxUses INTEGER DEFAULT 1,
	usedCount INTEGER DEFAULT 0,
	isBansos INTEGER DEFAULT 0,
	isActive INTEGER DEFAULT 1,
	createdAt TEXT NOT NULL,
	updatedAt TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_voucher_code ON vouchers(code);
CREATE INDEX IF NOT EXISTS idx_voucher_active ON vouchers(isActive);
CREATE INDEX IF NOT EXISTS idx_voucher_bansos ON vouchers(isBansos);

CREATE TABLE IF NOT EXISTS voucherClaims (
	id TEXT PRIMARY KEY,
	voucherId TEXT NOT NULL,
	voucherCode TEXT NOT NULL,
	apiKeyId TEXT NOT NULL,
	apiKey TEXT NOT NULL,
	clientIp TEXT,
	deviceFp TEXT DEFAULT '',
	hardwareFp TEXT DEFAULT '',
	claimedAt TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_vc_voucher ON voucherClaims(voucherId);
CREATE INDEX IF NOT EXISTS idx_vc_key ON voucherClaims(apiKeyId);
CREATE INDEX IF NOT EXISTS idx_vc_ip ON voucherClaims(clientIp);
CREATE INDEX IF NOT EXISTS idx_vc_fp ON voucherClaims(deviceFp);
CREATE INDEX IF NOT EXISTS idx_vc_hw ON voucherClaims(hardwareFp);

CREATE TABLE IF NOT EXISTS securityEvents (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	at TEXT NOT NULL,
	type TEXT NOT NULL,
	severity TEXT NOT NULL,
	ip TEXT NOT NULL,
	actor TEXT,
	method TEXT,
	path TEXT,
	status INTEGER DEFAULT 0,
	detail TEXT,
	userAgent TEXT
);
CREATE INDEX IF NOT EXISTS idx_se_at ON securityEvents(at DESC);
CREATE INDEX IF NOT EXISTS idx_se_severity ON securityEvents(severity);
CREATE INDEX IF NOT EXISTS idx_se_type ON securityEvents(type);

CREATE TABLE IF NOT EXISTS accessEvents (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	at TEXT NOT NULL,
	method TEXT,
	path TEXT,
	status INTEGER DEFAULT 0,
	ms INTEGER DEFAULT 0,
	ip TEXT,
	role TEXT
);
CREATE INDEX IF NOT EXISTS idx_ae_at ON accessEvents(at DESC);

CREATE TABLE IF NOT EXISTS settingsHistory (
	id TEXT PRIMARY KEY,
	at TEXT NOT NULL,
	actor TEXT,
	reason TEXT,
	snapshot TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_sh_at ON settingsHistory(at DESC);

CREATE TABLE IF NOT EXISTS notifications (
	id TEXT PRIMARY KEY,
	kind TEXT NOT NULL,
	severity TEXT,
	title TEXT NOT NULL,
	body TEXT,
	link TEXT,
	dedupeKey TEXT,
	createdAt TEXT NOT NULL,
	readAt TEXT,
	clearedAt TEXT
);
CREATE INDEX IF NOT EXISTS idx_notif_created ON notifications(createdAt DESC);
CREATE UNIQUE INDEX IF NOT EXISTS idx_notif_dedupe ON notifications(dedupeKey) WHERE dedupeKey IS NOT NULL;

CREATE TABLE IF NOT EXISTS ipBans (
	ip TEXT PRIMARY KEY,
	reason TEXT NOT NULL DEFAULT 'manual',
	failedAttempts INTEGER NOT NULL DEFAULT 1,
	banStartedAt TEXT NOT NULL,
	banExpiresAt TEXT,
	notes TEXT DEFAULT '',
	createdAt TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_ipb_expires ON ipBans(banExpiresAt);
CREATE INDEX IF NOT EXISTS idx_ipb_started ON ipBans(banStartedAt DESC);

CREATE TABLE IF NOT EXISTS apiKeyAcls (
	apiKeyId TEXT PRIMARY KEY,
	deniedModels TEXT DEFAULT '',
	allowedProviders TEXT DEFAULT '',
	notes TEXT DEFAULT '',
	updatedAt TEXT
);

CREATE TABLE IF NOT EXISTS shareTokens (
	token TEXT PRIMARY KEY,
	apiKeyId TEXT NOT NULL,
	label TEXT DEFAULT '',
	expiresAt TEXT,
	viewCount INTEGER NOT NULL DEFAULT 0,
	lastViewedAt TEXT,
	createdAt TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_sharetok_key ON shareTokens(apiKeyId);
CREATE INDEX IF NOT EXISTS idx_sharetok_expires ON shareTokens(expiresAt);
`

// additiveColumn ensures backward compatibility when opening an existing xrouter SQLite database.
func ensureAdditiveColumns(db *sql.DB) error {
	additions := []struct {
		table string
		col   string
		def   string
	}{
		{"combos", "strategy", "TEXT DEFAULT 'fallback'"},
		{"combos", "judgeModel", "TEXT DEFAULT ''"},
		{"combos", "stickyLimit", "INTEGER DEFAULT 1"},
		{"combos", "capabilityAutoSwitch", "INTEGER DEFAULT 1"},
	}

	for _, a := range additions {
		has, err := tableHasColumn(db, a.table, a.col)
		if err != nil {
			return err
		}
		if !has {
			stmt := fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s %s", a.table, a.col, a.def)
			if _, err := db.Exec(stmt); err != nil {
				return fmt.Errorf("add column %s.%s: %w", a.table, a.col, err)
			}
		}
	}
	return nil
}

func tableHasColumn(db *sql.DB, table, col string) (bool, error) {
	rows, err := db.Query(fmt.Sprintf("PRAGMA table_info(%s)", table))
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var cid int
		var name, ctype string
		var notnull int
		var dflt sql.NullString
		var pk int
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			return false, err
		}
		if strings.EqualFold(name, col) {
			return true, nil
		}
	}
	return false, rows.Err()
}
