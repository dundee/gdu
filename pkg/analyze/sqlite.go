package analyze

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"iter"
	"log/slog"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/dundee/gdu/v6/pkg/fs"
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

// GetRootItem returns the root item (item with no parent)
func (s *SqliteStorage) GetRootItem() (*SqliteItem, error) {
	s.m.RLock()
	defer s.m.RUnlock()

	item := &SqliteItem{storage: s}
	var parentID sql.NullInt64
	var isDirInt int
	var mtimeUnix int64
	var flag string

	err := s.db.QueryRow(
		`SELECT id, parent_id, name, is_dir, size, usage, mtime, item_count, mli, flag
		 FROM items WHERE parent_id IS NULL LIMIT 1`,
	).Scan(
		&item.id, &parentID, &item.name, &isDirInt,
		&item.size, &item.usage, &mtimeUnix, &item.itemCount,
		&item.mli, &flag,
	)
	if err != nil {
		return nil, err
	}

	item.isDir = isDirInt == 1
	item.mtime = time.Unix(mtimeUnix, 0)
	if flag != "" {
		item.flag = rune(flag[0])
	} else {
		item.flag = ' '
	}

	return item, nil
}

// execer runs statements in the bulk insert transaction when one is open,
// and on the database otherwise.
type execer interface {
	Exec(query string, args ...any) (sql.Result, error)
}

// InsertItem inserts a file/directory item into the database
func (s *SqliteStorage) InsertItem(
	parentID *int64, name string, isDir bool, size, usage int64, mtime time.Time, itemCount int64, mli uint64, flag rune,
) (int64, error) {
	s.m.Lock()
	defer s.m.Unlock()
	result, err := s.execer().Exec(
		`INSERT INTO items (parent_id, name, is_dir, size, usage, mtime, item_count, mli, flag)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		parentID, name, boolInt(isDir), size, usage, mtime.Unix(), itemCount, mli, string(flag),
	)
	if err != nil {
		return 0, err
	}
	return result.LastInsertId()
}

// UpdateItem updates an existing item's stats
func (s *SqliteStorage) UpdateItem(id, size, usage, itemCount int64, mtime time.Time, flag rune) error {
	s.m.Lock()
	defer s.m.Unlock()
	_, err := s.execer().Exec(
		`UPDATE items SET size = ?, usage = ?, item_count = ?, mtime = ?, flag = ? WHERE id = ?`,
		size, usage, itemCount, mtime.Unix(), string(flag), id,
	)
	return err
}

// execer returns the bulk insert transaction when one is open, and the
// database otherwise. The caller holds s.m.
func (s *SqliteStorage) execer() execer {
	if s.tx != nil {
		return s.tx
	}
	return s.db
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// sqliteRow is a row of the items table written by a scan, which gives every
// row its id.
type sqliteRow struct {
	id int64
	// parentID is 0 for the scanned root, which has no parent
	parentID  int64
	name      string
	isDir     bool
	size      int64
	usage     int64
	mtime     time.Time
	itemCount int64
	mli       uint64
	flag      rune
}

// sqliteRowColumns is the number of columns a sqliteRow fills.
const sqliteRowColumns = 10

// sqliteBatchRows is the number of rows a scan inserts in one statement. Its
// parameters stay far below SQLite's limit of 32766 per statement.
const sqliteBatchRows = 128

// insertRowsQuery returns the statement inserting n rows.
func insertRowsQuery(n int) string {
	var b strings.Builder
	b.WriteString(`INSERT INTO items (id, parent_id, name, is_dir, size, usage, mtime, item_count, mli, flag) VALUES `)
	for i := range n {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(`(?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	}
	return b.String()
}

// appendArgs appends the values of the columns of the row to args.
func (r *sqliteRow) appendArgs(args []any) []any {
	var parentID any
	if r.parentID != 0 {
		parentID = r.parentID
	}
	return append(args,
		r.id, parentID, r.name, boolInt(r.isDir), r.size, r.usage, r.mtime.Unix(), r.itemCount, r.mli, string(r.flag),
	)
}

// insertRows inserts the rows of a scan, sqliteBatchRows in a statement, in
// the bulk insert transaction when one is open.
func (s *SqliteStorage) insertRows(rows []sqliteRow) error {
	s.m.Lock()
	defer s.m.Unlock()
	args := make([]any, 0, sqliteRowColumns*min(len(rows), sqliteBatchRows))
	for len(rows) > 0 {
		n := min(len(rows), sqliteBatchRows)
		args = args[:0]
		for i := range rows[:n] {
			args = rows[i].appendArgs(args)
		}
		var err error
		if n == sqliteBatchRows && s.batchStmt != nil {
			_, err = s.batchStmt.Exec(args...)
		} else {
			_, err = s.execer().Exec(insertRowsQuery(n), args...)
		}
		if err != nil {
			return err
		}
		rows = rows[n:]
	}
	return nil
}

// deleteItemTree removes an item and all its descendants from the database within the given transaction.
func (s *SqliteStorage) deleteItemTree(tx *sql.Tx, id int64) error {
	query := `
	WITH RECURSIVE to_delete(id) AS (
		SELECT ?
		UNION ALL
		SELECT items.id FROM items JOIN to_delete ON items.parent_id = to_delete.id
	)
	DELETE FROM items WHERE id IN (SELECT id FROM to_delete)
	`
	_, err := tx.Exec(query, id)
	return err
}

func (s *SqliteStorage) withTx(fn func(*sql.Tx) error) error {
	s.m.Lock()
	defer s.m.Unlock()

	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		if rollbackErr := tx.Rollback(); rollbackErr != nil {
			slog.Error("rolling back transaction", "err", rollbackErr)
		}
		return err
	}
	return tx.Commit()
}

func updateAncestors(tx *sql.Tx, id, sizeDelta, usageDelta, itemCountDelta int64) error {
	const query = `
	WITH RECURSIVE ancestors(id, parent_id) AS (
		SELECT parent_id, NULL FROM items WHERE id = ?
		UNION ALL
		SELECT i.parent_id, NULL FROM items i JOIN ancestors a ON i.id = a.id WHERE i.parent_id IS NOT NULL
	)
	UPDATE items
	SET size = size - ?, usage = usage - ?, item_count = item_count - ?
	WHERE id IN (SELECT id FROM ancestors)
	`
	_, err := tx.Exec(query, id, sizeDelta, usageDelta, itemCountDelta)
	return err
}

// RemoveItemAndUpdateStats removes an item and updates all its ancestors' stats in the database
func (s *SqliteStorage) RemoveItemAndUpdateStats(id, size, usage, itemCount int64) error {
	return s.withTx(func(tx *sql.Tx) error {
		if err := updateAncestors(tx, id, size, usage, itemCount); err != nil {
			return err
		}
		return s.deleteItemTree(tx, id)
	})
}

// replaceItemAndUpdateStats updates one item row and subtracts the given
// deltas from all of its ancestors in a single transaction.
func (s *SqliteStorage) replaceItemAndUpdateStats(
	id int64,
	name string,
	size, usage, itemCount int64,
	mtime time.Time,
	flag rune,
	sizeDelta, usageDelta, itemCountDelta int64,
) error {
	return s.withTx(func(tx *sql.Tx) error {
		if err := updateAncestors(tx, id, sizeDelta, usageDelta, itemCountDelta); err != nil {
			return err
		}
		_, err := tx.Exec(
			`UPDATE items SET name = ?, size = ?, usage = ?, item_count = ?, mtime = ?, flag = ? WHERE id = ?`,
			name, size, usage, itemCount, mtime.Unix(), string(flag), id,
		)
		return err
	})
}

// GetChildByName returns a child item by its name and parent ID
func (s *SqliteStorage) GetChildByName(parentID int64, name string) (*SqliteItem, error) {
	s.m.RLock()
	defer s.m.RUnlock()

	item := &SqliteItem{storage: s}
	var pID sql.NullInt64
	var isDirInt int
	var mtimeUnix int64
	var flag string

	err := s.db.QueryRow(
		`SELECT id, parent_id, name, is_dir, size, usage, mtime, item_count, mli, flag
		 FROM items WHERE parent_id = ? AND name = ? LIMIT 1`,
		parentID, name,
	).Scan(
		&item.id, &pID, &item.name, &isDirInt,
		&item.size, &item.usage, &mtimeUnix, &item.itemCount,
		&item.mli, &flag,
	)
	if err != nil {
		return nil, err
	}

	if pID.Valid {
		item.parentID = &pID.Int64
	}
	item.isDir = isDirInt == 1
	item.mtime = time.Unix(mtimeUnix, 0)
	if flag != "" {
		item.flag = rune(flag[0])
	} else {
		item.flag = ' '
	}

	return item, nil
}

// GetChildren returns all children of a given parent ID
func (s *SqliteStorage) GetChildren(parentID int64) ([]*SqliteItem, error) {
	s.m.RLock()
	defer s.m.RUnlock()

	rows, err := s.db.Query(
		`SELECT id, parent_id, name, is_dir, size, usage, mtime, item_count, mli, flag
		 FROM items WHERE parent_id = ?`,
		parentID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var items []*SqliteItem
	for rows.Next() {
		item := &SqliteItem{storage: s}
		var parentID sql.NullInt64
		var isDirInt int
		var mtimeUnix int64
		var flag string

		err := rows.Scan(
			&item.id, &parentID, &item.name, &isDirInt,
			&item.size, &item.usage, &mtimeUnix, &item.itemCount,
			&item.mli, &flag,
		)
		if err != nil {
			return nil, err
		}

		if parentID.Valid {
			item.parentID = &parentID.Int64
		}
		item.isDir = isDirInt == 1
		item.mtime = time.Unix(mtimeUnix, 0)
		if flag != "" {
			item.flag = rune(flag[0])
		} else {
			item.flag = ' '
		}
		items = append(items, item)
	}

	return items, rows.Err()
}

// GetItemByID returns an item by its ID
func (s *SqliteStorage) GetItemByID(id int64) (*SqliteItem, error) {
	s.m.RLock()
	defer s.m.RUnlock()

	item := &SqliteItem{storage: s}
	var parentID sql.NullInt64
	var isDirInt int
	var mtimeUnix int64
	var flag string

	err := s.db.QueryRow(
		`SELECT id, parent_id, name, is_dir, size, usage, mtime, item_count, mli, flag
		 FROM items WHERE id = ?`,
		id,
	).Scan(
		&item.id, &parentID, &item.name, &isDirInt,
		&item.size, &item.usage, &mtimeUnix, &item.itemCount,
		&item.mli, &flag,
	)
	if err != nil {
		return nil, err
	}

	if parentID.Valid {
		item.parentID = &parentID.Int64
	}
	item.isDir = isDirInt == 1
	item.mtime = time.Unix(mtimeUnix, 0)
	if flag != "" {
		item.flag = rune(flag[0])
	} else {
		item.flag = ' '
	}

	return item, nil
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

// SqliteItem represents a file or directory stored in SQLite
type SqliteItem struct {
	storage   *SqliteStorage
	id        int64
	parentID  *int64
	name      string
	isDir     bool
	size      int64
	usage     int64
	mtime     time.Time
	itemCount int64
	mli       uint64
	flag      rune
	parent    fs.Item
	m         sync.RWMutex
}

// GetPath returns the full path of the item
func (i *SqliteItem) GetPath() string {
	parent := i.GetParent()
	if parent != nil {
		return filepath.Join(parent.GetPath(), i.name)
	}
	// For root item, get basePath from metadata
	basePath, err := i.storage.GetMetadata("top_dir_path")
	if err != nil {
		return i.name
	}
	return filepath.Join(filepath.Dir(basePath), i.name)
}

// GetName returns the name of the item
func (i *SqliteItem) GetName() string {
	return i.name
}

// GetFlag returns the flag of the item
func (i *SqliteItem) GetFlag() rune {
	return i.flag
}

// IsDir returns true if the item is a directory
func (i *SqliteItem) IsDir() bool {
	return i.isDir
}

// GetSize returns the apparent size
func (i *SqliteItem) GetSize() int64 {
	i.m.RLock()
	defer i.m.RUnlock()
	return i.size
}

// GetType returns the type of the item
func (i *SqliteItem) GetType() string {
	if i.isDir {
		return dirType
	}
	if i.flag == '@' {
		return "Other"
	}
	return "File"
}

// GetUsage returns the disk usage
func (i *SqliteItem) GetUsage() int64 {
	i.m.RLock()
	defer i.m.RUnlock()
	return i.usage
}

// GetMtime returns the modification time
func (i *SqliteItem) GetMtime() time.Time {
	i.m.RLock()
	defer i.m.RUnlock()
	return i.mtime
}

// GetItemCount returns the item count
func (i *SqliteItem) GetItemCount() int64 {
	i.m.RLock()
	defer i.m.RUnlock()
	return i.itemCount
}

// GetParent returns the parent item
func (i *SqliteItem) GetParent() fs.Item {
	i.m.RLock()
	if i.parent != nil {
		defer i.m.RUnlock()
		return i.parent
	}
	if i.parentID == nil {
		defer i.m.RUnlock()
		return nil
	}
	i.m.RUnlock()

	parent, err := i.storage.GetItemByID(*i.parentID)
	if err != nil {
		slog.Warn("loading parent", "id", *i.parentID, "err", err)
		return nil
	}

	i.m.Lock()
	defer i.m.Unlock()
	if i.parent == nil {
		i.parent = parent
	}
	return i.parent
}

// SetParent sets the parent item
func (i *SqliteItem) SetParent(parent fs.Item) {
	i.m.Lock()
	i.parent = parent
	i.m.Unlock()
}

// GetParentLocked returns the in-memory parent without hitting the database.
func (i *SqliteItem) GetParentLocked() *SqliteItem {
	i.m.RLock()
	parent, _ := i.parent.(*SqliteItem)
	i.m.RUnlock()
	return parent
}

// GetMultiLinkedInode returns the multi-linked inode number
func (i *SqliteItem) GetMultiLinkedInode() uint64 {
	return i.mli
}

// EncodeJSON encodes the item to JSON
func (i *SqliteItem) EncodeJSON(writer io.Writer, topLevel bool, attributes fs.JSONAttributes) error {
	if i.isDir {
		return i.encodeDirJSON(writer, topLevel, attributes)
	}
	return i.encodeFileJSON(writer, attributes)
}

func (i *SqliteItem) encodeDirJSON(writer io.Writer, topLevel bool, attributes fs.JSONAttributes) error {
	buff := make([]byte, 0, 128)
	buff = append(buff, `[{"name":`...)

	name := i.GetName()
	if topLevel {
		name = i.GetPath()
	}
	if err := addString(&buff, name); err != nil {
		return err
	}

	children, err := i.storage.GetChildren(i.id)
	if err != nil {
		return err
	}
	// the database keeps the totals only: the directory's own usage is
	// what its entries leave of its total, a hard-linked file being stored
	// with no usage where it is not counted
	ownUsage := i.GetUsage()
	for _, child := range children {
		ownUsage -= child.GetUsage()
	}
	buff = appendDirSizes(buff, attributes, max(ownUsage, 0), i.GetSize(), i.GetUsage(), i.GetItemCount())
	if attributes.Includes("mtime") && !i.GetMtime().IsZero() {
		buff = append(buff, `,"mtime":`...)
		buff = strconv.AppendInt(buff, i.GetMtime().Unix(), 10)
	}
	if i.flag == '!' {
		buff = append(buff, `,"read_error":true`...)
	}

	buff = append(buff, '}')

	if len(children) > 0 {
		buff = append(buff, ',')
	}
	buff = append(buff, '\n')

	if _, err := writer.Write(buff); err != nil {
		return err
	}

	for idx, child := range children {
		if idx > 0 {
			if _, err := writer.Write([]byte(",\n")); err != nil {
				return err
			}
		}
		child.parent = i
		if err := child.EncodeJSON(writer, false, attributes); err != nil {
			return err
		}
	}

	if _, err := writer.Write([]byte("]")); err != nil {
		return err
	}
	return nil
}

func (i *SqliteItem) encodeFileJSON(writer io.Writer, attributes fs.JSONAttributes) error {
	buff := make([]byte, 0, 128)
	buff = append(buff, `{"name":`...)
	if err := addString(&buff, i.GetName()); err != nil {
		return err
	}
	if attributes.Includes("asize") && i.GetSize() > 0 {
		buff = append(buff, `,"asize":`...)
		buff = strconv.AppendInt(buff, i.GetSize(), 10)
	}
	if attributes.Includes("dsize") && i.GetUsage() > 0 {
		buff = append(buff, `,"dsize":`...)
		buff = strconv.AppendInt(buff, i.GetUsage(), 10)
	}
	if attributes.Includes("mtime") && !i.GetMtime().IsZero() {
		buff = append(buff, `,"mtime":`...)
		buff = strconv.AppendInt(buff, i.GetMtime().Unix(), 10)
	}

	if attributes.Includes("notreg") && i.flag == '@' {
		buff = append(buff, `,"notreg":true`...)
	}
	if attributes.Includes("ino") && i.flag == 'H' {
		buff = append(buff, `,"ino":`...)
		buff = strconv.AppendUint(buff, i.mli, 10)
		buff = append(buff, `,"hlnkc":true`...)
	}

	buff = append(buff, '}')

	if _, err := writer.Write(buff); err != nil {
		return err
	}
	return nil
}

// itemStats returns item statistics - hard links already handled during scan
func (i *SqliteItem) itemStats(*fs.HardLinks, bool) (itemCount, size, usage int64) {
	return i.itemCount, i.size, i.usage
}

// UpdateStats does nothing for SqliteItem: the totals are computed, and hard
// links counted once, during the scan.
func (i *SqliteItem) UpdateStats(bool) *fs.HardLinks { return nil }

// AddFile adds a child file (no-op for SQLite items - children are in DB)
func (i *SqliteItem) AddFile(item fs.Item) {
	// Children are stored in database via parent_id relationship
}

// GetFiles returns children as a sorted iterator
func (i *SqliteItem) GetFiles(sortBy fs.SortBy, order fs.SortOrder) iter.Seq[fs.Item] {
	return func(yield func(fs.Item) bool) {
		children, err := i.storage.GetChildren(i.id)
		if err != nil {
			slog.Warn("loading entries", "id", i.id, "err", err)
			return
		}

		// Convert to fs.Files for sorting
		files := make(fs.Files, len(children))
		for idx, child := range children {
			child.parent = i
			files[idx] = child
		}

		sortFiles(files, sortBy, order)

		for _, item := range files {
			if !yield(item) {
				return
			}
		}
	}
}

// RemoveFile removes a child file, updating both in-memory stats and the database in one pass.
func (i *SqliteItem) RemoveFile(item fs.Item) {
	sqliteItem, ok := item.(*SqliteItem)
	if !ok {
		return
	}
	size := item.GetSize()
	usage := item.GetUsage()
	itemCount := item.GetItemCount()

	if err := i.storage.RemoveItemAndUpdateStats(sqliteItem.id, size, usage, itemCount); err != nil {
		slog.Error("removing item", "err", err)
		return
	}

	i.subtractAncestorStats(size, usage, itemCount)
}

func (i *SqliteItem) replaceFile(old, entry fs.Item) error {
	oldItem, ok := old.(*SqliteItem)
	if !ok || oldItem.isDir || entry.IsDir() {
		return fmt.Errorf("replacing %s: %w", old.GetPath(), ErrNotChangeable)
	}
	sizeDelta := oldItem.GetSize() - entry.GetSize()
	usageDelta := oldItem.GetUsage() - entry.GetUsage()
	itemCountDelta := oldItem.GetItemCount() - entry.GetItemCount()

	if err := i.storage.replaceItemAndUpdateStats(
		oldItem.id,
		entry.GetName(),
		entry.GetSize(),
		entry.GetUsage(),
		entry.GetItemCount(),
		entry.GetMtime(),
		entry.GetFlag(),
		sizeDelta,
		usageDelta,
		itemCountDelta,
	); err != nil {
		return err
	}

	oldItem.m.Lock()
	oldItem.name = entry.GetName()
	oldItem.size = entry.GetSize()
	oldItem.usage = entry.GetUsage()
	oldItem.itemCount = entry.GetItemCount()
	oldItem.mtime = entry.GetMtime()
	oldItem.flag = entry.GetFlag()
	oldItem.m.Unlock()

	i.subtractAncestorStats(sizeDelta, usageDelta, itemCountDelta)
	return nil
}

func (i *SqliteItem) subtractAncestorStats(size, usage, itemCount int64) {
	cur := i
	for {
		cur.m.Lock()
		cur.size -= size
		cur.usage -= usage
		cur.itemCount -= itemCount
		cur.m.Unlock()

		parent := cur.GetParentLocked()
		if parent == nil {
			break
		}
		cur = parent
	}
}

// SqliteAnalyzer implements Analyzer using SQLite storage
type SqliteAnalyzer struct {
	BaseAnalyzer
	storage *SqliteStorage
	// failed is set when a write of the scan fails
	failed atomic.Bool
}

// sqliteWriter inserts the rows of a scan from a goroutine of its own, many in
// a statement. The goroutines walking the scan hand it their rows and go on,
// rather than waiting for one another to insert theirs: the bulk insert
// transaction takes one statement at a time.
type sqliteWriter struct {
	storage *SqliteStorage
	// failed is set when inserting rows fails
	failed *atomic.Bool
	rows   chan []sqliteRow
	done   chan struct{}
}

// sqliteWriterQueue is the number of handed rows the writer may be behind
// with before the goroutines handing it more wait.
const sqliteWriterQueue = 256

func startSqliteWriter(storage *SqliteStorage, failed *atomic.Bool) *sqliteWriter {
	w := &sqliteWriter{
		storage: storage,
		failed:  failed,
		rows:    make(chan []sqliteRow, sqliteWriterQueue),
		done:    make(chan struct{}),
	}
	go w.run()
	return w
}

// write hands rows to the writer, which owns them from then on.
func (w *sqliteWriter) write(rows []sqliteRow) {
	if len(rows) > 0 {
		w.rows <- rows
	}
}

// close inserts the rows handed to the writer and not inserted yet, and
// stops it.
func (w *sqliteWriter) close() {
	close(w.rows)
	<-w.done
}

func (w *sqliteWriter) run() {
	defer close(w.done)
	pending := make([]sqliteRow, 0, 2*sqliteBatchRows)
	for rows := range w.rows {
		pending = append(pending, rows...)
		if len(pending) >= sqliteBatchRows {
			full := len(pending) / sqliteBatchRows * sqliteBatchRows
			w.insert(pending[:full])
			pending = append(pending[:0], pending[full:]...)
		}
	}
	w.insert(pending)
}

func (w *sqliteWriter) insert(rows []sqliteRow) {
	if len(rows) == 0 {
		return
	}
	if err := w.storage.insertRows(rows); err != nil {
		w.failed.Store(true)
		slog.Warn("storing items", "parent", rows[0].parentID, "err", err)
	}
}

// NewSqliteAnalyzer returns an analyzer storing its results in the SQLite
// database db, and creates its tables there when missing. The analyzer owns
// db: it closes it when creating the tables fails.
//
// Package github.com/dundee/gdu/v6/pkg/analyze/sqlite opens the database
// with an SQLite driver and creates the analyzer.
func NewSqliteAnalyzer(db *sql.DB) (*SqliteAnalyzer, error) {
	storage, err := newSqliteStorage(db)
	if err != nil {
		return nil, err
	}

	a := &SqliteAnalyzer{
		storage: storage,
	}
	a.Init()
	return a, nil
}

// Close closes the database, as Database says.
func (a *SqliteAnalyzer) Close() error {
	return a.storage.Close()
}

// LoadAnalysis returns the analysis of path stored in the database by an
// earlier scan, as Database says.
func (a *SqliteAnalyzer) LoadAnalysis(path string) (Node, error) {
	if err := checkAnalysis(a.storage, sqliteFormat, path); err != nil {
		return nil, err
	}
	root, err := a.storage.GetRootItem()
	if err != nil {
		return nil, err
	}
	return root, nil
}

// AnalyzeDir scans path into the database, replacing whatever it held, as
// Database says. The totals are stored as the scan goes.
func (a *SqliteAnalyzer) AnalyzeDir(ctx context.Context, path string, opts Options) Node {
	s := a.begin(ctx, opts)
	a.failed.Store(false)

	// recorded first, so that the database is never taken for holding a
	// complete analysis while it is being replaced
	if err := beginAnalysis(a.storage, sqliteFormat, path); err != nil {
		slog.Warn("recording the analysis", "path", path, "err", err)
		a.failed.Store(true)
	}
	if err := a.storage.ClearItems(); err != nil {
		slog.Warn("clearing items", "err", err)
		a.failed.Store(true)
	}
	if err := a.storage.SetMetadata("top_dir_path", path); err != nil {
		slog.Warn("storing metadata", "err", err)
		a.failed.Store(true)
	}

	// Start bulk insert transaction
	if err := a.storage.BeginBulkInsert(); err != nil {
		slog.Warn("starting bulk insert", "err", err)
		a.failed.Store(true)
	}

	writer := startSqliteWriter(a.storage, &a.failed)
	root := walkTree[*sqliteDir](&a.BaseAnalyzer, s, &sqliteSink{a: a, scan: s, writer: writer}, path, true)
	if root != nil {
		// a directory is stored when it is added to its parent, and the
		// scanned root has none
		writer.write([]sqliteRow{root.row()})
	}
	writer.close()

	// Commit bulk insert transaction
	if err := a.storage.EndBulkInsert(); err != nil {
		slog.Warn("committing bulk insert", "err", err)
		a.failed.Store(true)
	}

	if root == nil {
		return nil
	}
	if err := endAnalysis(a.storage, sqliteFormat, path, s.isCancelled(), a.failed.Load()); err != nil {
		slog.Warn("recording the analysis", "path", path, "err", err)
	}
	return root.item
}

// sqliteDir is a directory of a scan into SQLite.
type sqliteDir struct {
	id int64
	// parentID is 0 for the scanned root
	parentID int64
	name     string
	totals   *runningTotals
	// rows are the rows of the files of the directory, stored at once when
	// they are all known
	rows []sqliteRow
	// item is the directory as stored, once it is closed
	item *SqliteItem
}

// row returns the row of the directory, once it is closed.
func (d *sqliteDir) row() sqliteRow {
	return sqliteRow{
		id:        d.id,
		parentID:  d.parentID,
		name:      d.name,
		isDir:     true,
		size:      d.item.size,
		usage:     d.item.usage,
		mtime:     d.item.mtime,
		itemCount: d.item.itemCount,
		flag:      d.item.flag,
	}
}

// sqliteSink inserts every directory and file of a scan into SQLite, totaling
// the directories as it goes. The scan numbers the rows itself, so that the
// files of a directory can be inserted before the directory: its row is
// inserted only once its totals are known, when it is added to its parent.
// A directory the scan leaves out is then never inserted.
type sqliteSink struct {
	a      *SqliteAnalyzer
	scan   *scan
	writer *sqliteWriter
	// lastID is the id of the row numbered last; ids start at 1
	lastID atomic.Int64
}

func (s *sqliteSink) nextID() int64 {
	return s.lastID.Add(1)
}

func (s *sqliteSink) openDir(parent *sqliteDir, path string, root bool) (*sqliteDir, bool) {
	dir := &sqliteDir{id: s.nextID(), name: filepath.Base(path)}
	if !root {
		dir.parentID = parent.id
	}
	mtime, ownUsage, _ := dirStats(path)
	dir.totals = newRunningTotals(mtime, ownUsage)
	return dir, true
}

func (*sqliteSink) readDir(dir *sqliteDir, _ string, err error, entries int) {
	dir.totals.setFlag(getDirFlag(err, entries))
}

func (s *sqliteSink) resolveOptions(*sqliteDir) resolveOptions {
	return resolveOptions{browseArchives: true, links: &s.scan.links}
}

func (s *sqliteSink) addFile(dir *sqliteDir, entry *fileEntry) int64 {
	mtime := entry.info.ModTime()
	if archive := entry.archive; archive != nil {
		id := s.nextID()
		dir.rows = append(dir.rows, sqliteRow{
			id:        id,
			parentID:  dir.id,
			name:      entry.name,
			isDir:     true,
			size:      archive.GetSize(),
			usage:     archive.GetUsage(),
			mtime:     mtime,
			itemCount: archive.GetItemCount(),
			flag:      archive.GetFlag(),
		})
		dir.rows = s.archiveRows(dir.rows, archive, id)
		dir.totals.addEntry(archive.GetItemCount(), archive.GetSize(), archive.GetUsage(), mtime, archive.GetFlag(), true)
		return archive.GetUsage()
	}

	// a file met through another hard link before is counted there
	size, usage := entry.info.Size(), entry.usage
	if entry.duplicate {
		size, usage = 0, 0
	}
	dir.rows = append(dir.rows, sqliteRow{
		id:        s.nextID(),
		parentID:  dir.id,
		name:      entry.name,
		size:      size,
		usage:     usage,
		mtime:     mtime,
		itemCount: 1,
		mli:       entry.link.ino,
		flag:      entry.flag,
	})
	dir.totals.addEntry(1, size, usage, mtime, entry.flag, false)
	return usage
}

func (*sqliteSink) fileError(dir *sqliteDir) {
	dir.totals.setFlag('!')
}

func (s *sqliteSink) entriesDone(dir *sqliteDir) {
	s.writer.write(dir.rows)
	dir.rows = nil
}

func (s *sqliteSink) closeDir(dir *sqliteDir) {
	itemCount, size, usage, mtime, flag := dir.totals.result(s.scan.filteringFiles())
	dir.item = &SqliteItem{
		storage:   s.a.storage,
		id:        dir.id,
		name:      dir.name,
		isDir:     true,
		size:      size,
		usage:     usage,
		mtime:     mtime,
		itemCount: itemCount,
		flag:      flag,
	}
	if dir.parentID != 0 {
		parentID := dir.parentID
		dir.item.parentID = &parentID
	}
}

func (s *sqliteSink) addDir(parent, child *sqliteDir) {
	item := child.item
	parent.totals.addEntry(item.itemCount, item.size, item.usage, item.mtime, item.flag, true)
	s.writer.write([]sqliteRow{child.row()})
}

// discardDir leaves out child, which holds no file the scan counts nor an
// entry it could not read, at any depth: no file of it was inserted, and no
// directory either, as each was left out in turn.
func (*sqliteSink) discardDir(_, _ *sqliteDir) {}

// archiveRows appends to rows the rows of the entries of a browsed archive,
// or of a directory in one, whose own row has the id parentID.
func (s *sqliteSink) archiveRows(rows []sqliteRow, archive fs.Item, parentID int64) []sqliteRow {
	archiveDir := archiveDirOf(archive)
	if archiveDir == nil {
		return rows
	}
	for _, f := range archiveDir.Files {
		if s.scan.isCancelled() {
			return rows
		}
		row := sqliteRow{
			id:        s.nextID(),
			parentID:  parentID,
			name:      f.GetName(),
			isDir:     f.IsDir(),
			size:      f.GetSize(),
			usage:     f.GetUsage(),
			mtime:     f.GetMtime(),
			itemCount: f.GetItemCount(),
			flag:      f.GetFlag(),
		}
		if !row.isDir {
			row.itemCount = 1
			row.mli = f.GetMultiLinkedInode()
		}
		rows = append(rows, row)
		if row.isDir {
			rows = s.archiveRows(rows, f, row.id)
		}
	}
	return rows
}
