package storage

import (
	"database/sql"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

// DB wraps the pure-Go SQLite database handle with WAL concurrency settings.
type DB struct {
	sqlDB    *sql.DB
	path     string
	mu       sync.RWMutex
	hookMu   sync.RWMutex
	onChange func(topic string)
}

// SetOnChange registers a callback invoked after committed state mutations.
func (d *DB) SetOnChange(fn func(topic string)) {
	d.hookMu.Lock()
	d.onChange = fn
	d.hookMu.Unlock()
}

// NotifyChange fires the registered state-change hook if configured.
func (d *DB) NotifyChange(topic string) {
	if d == nil {
		return
	}
	d.hookMu.RLock()
	fn := d.onChange
	d.hookMu.RUnlock()
	if fn != nil {
		fn(topic)
	}
}

// Open opens (or creates) the SQLite database at dbPath, configures WAL pragmas,
// applies Schema v16, and performs additive column migrations.
func Open(dbPath string) (*DB, error) {
	if dbPath != ":memory:" {
		if err := os.MkdirAll(filepath.Dir(dbPath), 0o700); err != nil {
			return nil, fmt.Errorf("create db directory: %w", err)
		}
	}

	dsn := dbPath
	if dbPath != ":memory:" {
		dsn = fmt.Sprintf("%s?_pragma=busy_timeout(10000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=foreign_keys(ON)&_pragma=temp_store(MEMORY)&_pragma=cache_size(-1000)&_pragma=mmap_size(0)", dbPath)
	}

	sqlDB, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}

	// SQLite WAL works best with bounded connections and serialized writes via busy_timeout.
	if dbPath == ":memory:" {
		sqlDB.SetMaxOpenConns(1)
	} else {
		sqlDB.SetMaxOpenConns(8)
		sqlDB.SetMaxIdleConns(4)
		sqlDB.SetConnMaxLifetime(time.Hour)
	}

	if _, err := sqlDB.Exec(pragmaSQL); err != nil {
		sqlDB.Close()
		return nil, fmt.Errorf("apply pragmas: %w", err)
	}
	if _, err := sqlDB.Exec(schemaSQL); err != nil {
		sqlDB.Close()
		return nil, fmt.Errorf("init schema: %w", err)
	}
	if err := ensureAdditiveColumns(sqlDB); err != nil {
		sqlDB.Close()
		return nil, fmt.Errorf("additive migrations: %w", err)
	}
	if _, err := sqlDB.Exec(`INSERT INTO _meta(key, value) VALUES('schemaVersion', ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, strconv.Itoa(SchemaVersion)); err != nil {
		sqlDB.Close()
		return nil, fmt.Errorf("record schema version: %w", err)
	}

	return &DB{sqlDB: sqlDB, path: dbPath}, nil
}

// Close closes the underlying SQLite connection pool.
func (d *DB) Close() error {
	if d == nil || d.sqlDB == nil {
		return nil
	}
	return d.sqlDB.Close()
}

// SQL returns the raw *sql.DB for advanced queries or testing.
func (d *DB) SQL() *sql.DB {
	return d.sqlDB
}

// Path returns the configured SQLite database file path.
func (d *DB) Path() string {
	return d.path
}

// BackupTo creates a consistent standalone SQLite snapshot using VACUUM INTO
// and streams it to w.
func (d *DB) BackupTo(w io.Writer) error {
	tmpDir, err := os.MkdirTemp("", "nexroute-backup-*")
	if err != nil {
		return fmt.Errorf("create temp backup dir: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	dstPath := filepath.Join(tmpDir, "nexroute-backup.sqlite")
	escaped := strings.ReplaceAll(dstPath, "'", "''")

	d.mu.RLock()
	_, err = d.sqlDB.Exec(fmt.Sprintf("VACUUM INTO '%s'", escaped))
	d.mu.RUnlock()
	if err != nil {
		return fmt.Errorf("vacuum into backup: %w", err)
	}

	f, err := os.Open(dstPath)
	if err != nil {
		return fmt.Errorf("open backup snapshot: %w", err)
	}
	defer f.Close()

	if _, err := io.Copy(w, f); err != nil {
		return fmt.Errorf("stream backup: %w", err)
	}
	return nil
}

func nowISO() string {
	return time.Now().UTC().Format(time.RFC3339Nano)
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
