package analyze

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"path/filepath"
	"sync"
)

// SqliteStorage represents SQLite database storage
type SqliteStorage struct {
	db *sql.DB
	m  sync.RWMutex
	// conn is the connection of the bulk insert, which tx runs on
	conn *sql.Conn
	tx   *sql.Tx
	// batchStmt inserts sqliteBatchRows rows of a scan in tx
	batchStmt *sql.Stmt
}

// newSqliteStorage returns the storage in the SQLite database db, creating
// its tables when missing. It closes db when that fails.
func newSqliteStorage(db *sql.DB) (*SqliteStorage, error) {
	storage := &SqliteStorage{db: db}
	if err := storage.createTables(); err != nil {
		db.Close()
		return nil, err
	}
	return storage, nil
}

// sqlitePragmas tune a connection for insertion speed. They hold only for the
// connection they are run on, so they are run again on the connection of each
// bulk insert: the pool may open new connections at any time.
const sqlitePragmas = `
	PRAGMA synchronous = OFF;
	PRAGMA journal_mode = MEMORY;
	PRAGMA cache_size = -64000;
	PRAGMA temp_store = MEMORY;
	`

// createTables creates the database schema if it doesn't exist
func (s *SqliteStorage) createTables() error {
	if _, err := s.db.Exec(sqlitePragmas); err != nil {
		return err
	}

	schema := `
	CREATE TABLE IF NOT EXISTS items (
		id          INTEGER PRIMARY KEY,
		parent_id   INTEGER REFERENCES items(id),
		name        TEXT NOT NULL,
		is_dir      INTEGER NOT NULL,
		size        INTEGER NOT NULL,
		usage       INTEGER NOT NULL,
		mtime       INTEGER NOT NULL,
		item_count  INTEGER NOT NULL DEFAULT 1,
		mli         INTEGER NOT NULL DEFAULT 0,
		flag        TEXT NOT NULL DEFAULT ' '
	);

	-- serves the lookups by parent_id alone too; a separate index on
	-- parent_id, which older versions created, only slowed down inserts
	DROP INDEX IF EXISTS idx_items_parent_id;
	CREATE INDEX IF NOT EXISTS idx_items_parent_name ON items(parent_id, name);

	CREATE TABLE IF NOT EXISTS metadata (
		key   TEXT PRIMARY KEY,
		value TEXT
	);
	`

	_, err := s.db.Exec(schema)
	return err
}

// Close closes the database connection
func (s *SqliteStorage) Close() error {
	s.m.Lock()
	defer s.m.Unlock()
	if s.db != nil {
		return s.db.Close()
	}
	return nil
}

// ClearItems removes all items from the database
func (s *SqliteStorage) ClearItems() error {
	_, err := s.db.Exec("DELETE FROM items")
	return err
}

// BeginBulkInsert starts a transaction and prepares statements for bulk
// insertion, on a connection of its own tuned by sqlitePragmas.
func (s *SqliteStorage) BeginBulkInsert() error {
	s.m.Lock()
	defer s.m.Unlock()

	ctx := context.Background()
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return err
	}
	if _, err := conn.ExecContext(ctx, sqlitePragmas); err != nil {
		closeBulkConn(conn)
		return err
	}
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		closeBulkConn(conn)
		return err
	}
	batchStmt, err := tx.Prepare(insertRowsQuery(sqliteBatchRows))
	if err != nil {
		rollbackBulkInsert(conn, tx)
		return err
	}

	s.conn = conn
	s.tx = tx
	s.batchStmt = batchStmt
	return nil
}

// rollbackBulkInsert rolls back the bulk insert transaction tx and returns
// its connection to the pool.
func rollbackBulkInsert(conn *sql.Conn, tx *sql.Tx) {
	if err := tx.Rollback(); err != nil {
		slog.Error("rolling back transaction", "err", err)
	}
	closeBulkConn(conn)
}

func closeBulkConn(conn *sql.Conn) {
	if err := conn.Close(); err != nil {
		slog.Error("closing bulk insert connection", "err", err)
	}
}

// EndBulkInsert commits the transaction and closes prepared statements
func (s *SqliteStorage) EndBulkInsert() error {
	s.m.Lock()
	defer s.m.Unlock()

	if s.batchStmt != nil {
		s.batchStmt.Close()
		s.batchStmt = nil
	}
	var err error
	if s.tx != nil {
		err = s.tx.Commit()
		s.tx = nil
	}
	if s.conn != nil {
		closeBulkConn(s.conn)
		s.conn = nil
	}
	return err
}

// HasData returns true if the database contains analysis data
func (s *SqliteStorage) HasData() bool {
	s.m.RLock()
	defer s.m.RUnlock()

	var rowid int
	err := s.db.QueryRow("SELECT MAX(rowid) FROM items").Scan(&rowid)
	if err != nil {
		return false
	}
	return rowid > 0
}

// SetMetadata stores a metadata key-value pair
func (s *SqliteStorage) SetMetadata(key, value string) error {
	s.m.Lock()
	defer s.m.Unlock()

	_, err := s.db.Exec(
		`INSERT OR REPLACE INTO metadata (key, value) VALUES (?, ?)`,
		key, value,
	)
	return err
}

// GetMetadata retrieves a metadata value by key
func (s *SqliteStorage) GetMetadata(key string) (string, error) {
	s.m.RLock()
	defer s.m.RUnlock()

	var value string
	err := s.db.QueryRow(`SELECT value FROM metadata WHERE key = ?`, key).Scan(&value)
	return value, err
}

// sqliteFormat is the version of the layout of the database. A database of
// another version has to be scanned again.
const sqliteFormat = 1

// sqliteInfoKey is the metadata key of the record of the analysis the database
// holds.
const sqliteInfoKey = "analysis"

func (s *SqliteStorage) writeInfo(info analysisInfo) error {
	value, err := info.marshal()
	if err != nil {
		return err
	}
	return s.SetMetadata(sqliteInfoKey, string(value))
}

func (s *SqliteStorage) holdsUnrecorded(path string) (bool, error) {
	root, err := s.GetMetadata("top_dir_path")
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return filepath.Clean(root) == filepath.Clean(path) && s.HasData(), nil
}

func (s *SqliteStorage) readInfo() (info analysisInfo, ok bool, err error) {
	value, err := s.GetMetadata(sqliteInfoKey)
	if errors.Is(err, sql.ErrNoRows) {
		return info, false, nil
	}
	if err != nil {
		return info, false, err
	}
	info, err = unmarshalInfo([]byte(value))
	return info, err == nil, err
}
