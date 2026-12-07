//go:build darwin || (freebsd && (386 || amd64 || arm || arm64)) || (linux && (386 || amd64 || arm || arm64 || loong64 || ppc64le || riscv64 || s390x)) || (netbsd && amd64) || (openbsd && (amd64 || arm64)) || (windows && (386 || amd64 || arm64))

package analyze

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewSqliteStorage(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test.db")
	storage, err := openSqliteStorage(dbPath)
	assert.NoError(t, err)
	assert.NotNil(t, storage)
	defer storage.Close()

	// Test that the database is created
	_, err = os.Stat(dbPath)
	assert.NoError(t, err)
}

// The index on parent_id alone, which older versions created, is dropped from
// a database opened again: the index on (parent_id, name) serves its lookups.
func TestSqliteStorageDropsRedundantParentIndex(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test.db")
	storage, err := openSqliteStorage(dbPath)
	require.NoError(t, err)
	_, err = storage.db.Exec(`CREATE INDEX idx_items_parent_id ON items(parent_id)`)
	require.NoError(t, err)
	require.NoError(t, storage.Close())

	storage, err = openSqliteStorage(dbPath)
	require.NoError(t, err)
	defer storage.Close()

	rows, err := storage.db.Query(`SELECT name FROM sqlite_master WHERE type = 'index' AND tbl_name = 'items'`)
	require.NoError(t, err)
	defer rows.Close()
	var indexes []string
	for rows.Next() {
		var name string
		require.NoError(t, rows.Scan(&name))
		indexes = append(indexes, name)
	}
	require.NoError(t, rows.Err())
	assert.Equal(t, []string{"idx_items_parent_name"}, indexes)
}

func TestSqliteStorageClose(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test.db")
	storage, err := openSqliteStorage(dbPath)
	assert.NoError(t, err)

	err = storage.Close()
	assert.NoError(t, err)

	// Closing again should not error
	err = storage.Close()
	assert.NoError(t, err)
}

func TestSqliteStorageHasData(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test.db")
	storage, err := openSqliteStorage(dbPath)
	assert.NoError(t, err)
	defer storage.Close()

	// Initially no data
	assert.False(t, storage.HasData())

	// Insert an item
	_, err = storage.InsertItem(nil, "root", true, 100, 100, time.Now(), 1, 0, ' ')
	assert.NoError(t, err)

	// Now has data
	assert.True(t, storage.HasData())
}

func TestSqliteStorageClearItems(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test.db")
	storage, err := openSqliteStorage(dbPath)
	assert.NoError(t, err)
	defer storage.Close()

	// Insert an item
	_, err = storage.InsertItem(nil, "root", true, 100, 100, time.Now(), 1, 0, ' ')
	assert.NoError(t, err)
	assert.True(t, storage.HasData())

	// Clear items
	err = storage.ClearItems()
	assert.NoError(t, err)
	assert.False(t, storage.HasData())
}

func TestSqliteStorageMetadata(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test.db")
	storage, err := openSqliteStorage(dbPath)
	assert.NoError(t, err)
	defer storage.Close()

	// Set metadata
	err = storage.SetMetadata("key1", "value1")
	assert.NoError(t, err)

	// Get metadata
	value, err := storage.GetMetadata("key1")
	assert.NoError(t, err)
	assert.Equal(t, "value1", value)

	// Update metadata
	err = storage.SetMetadata("key1", "value2")
	assert.NoError(t, err)

	value, err = storage.GetMetadata("key1")
	assert.NoError(t, err)
	assert.Equal(t, "value2", value)

	// Get non-existent metadata
	_, err = storage.GetMetadata("nonexistent")
	assert.Error(t, err)
}

func TestSqliteStorageInsertAndGetItem(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test.db")
	storage, err := openSqliteStorage(dbPath)
	assert.NoError(t, err)
	defer storage.Close()

	mtime := time.Now().Truncate(time.Second)

	// Insert root directory
	rootID, err := storage.InsertItem(nil, "root", true, 1000, 2000, mtime, 5, 0, ' ')
	assert.NoError(t, err)
	assert.Greater(t, rootID, int64(0))

	// Get root item
	root, err := storage.GetRootItem()
	assert.NoError(t, err)
	assert.Equal(t, "root", root.GetName())
	assert.True(t, root.IsDir())
	assert.Equal(t, int64(1000), root.GetSize())
	assert.Equal(t, int64(2000), root.GetUsage())
	assert.Equal(t, int64(5), root.GetItemCount())
	assert.Equal(t, ' ', root.GetFlag())
	assert.Equal(t, mtime, root.GetMtime())
}

func TestSqliteStorageInsertAndGetChildren(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test.db")
	storage, err := openSqliteStorage(dbPath)
	assert.NoError(t, err)
	defer storage.Close()

	mtime := time.Now().Truncate(time.Second)

	// Insert root
	rootID, err := storage.InsertItem(nil, "root", true, 0, 0, mtime, 1, 0, ' ')
	assert.NoError(t, err)

	// Insert children
	_, err = storage.InsertItem(&rootID, "file1.txt", false, 100, 4096, mtime, 1, 0, ' ')
	assert.NoError(t, err)
	_, err = storage.InsertItem(&rootID, "file2.txt", false, 200, 4096, mtime, 1, 12345, 'H')
	assert.NoError(t, err)
	_, err = storage.InsertItem(&rootID, "subdir", true, 500, 8192, mtime, 3, 0, ' ')
	assert.NoError(t, err)

	// Get children
	children, err := storage.GetChildren(rootID)
	assert.NoError(t, err)
	assert.Len(t, children, 3)

	// Verify children names
	names := make([]string, len(children))
	for i, child := range children {
		names[i] = child.GetName()
	}
	assert.Contains(t, names, "file1.txt")
	assert.Contains(t, names, "file2.txt")
	assert.Contains(t, names, "subdir")
}

func TestSqliteStorageUpdateItem(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test.db")
	storage, err := openSqliteStorage(dbPath)
	assert.NoError(t, err)
	defer storage.Close()

	// Insert item
	id, err := storage.InsertItem(nil, "dir", true, 100, 200, time.Now(), 1, 0, ' ')
	assert.NoError(t, err)

	// Update item
	err = storage.UpdateItem(id, 500, 1000, 10, time.Now(), ' ')
	assert.NoError(t, err)

	// Verify update
	item, err := storage.GetItemByID(id)
	assert.NoError(t, err)
	assert.Equal(t, int64(500), item.GetSize())
	assert.Equal(t, int64(1000), item.GetUsage())
	assert.Equal(t, int64(10), item.GetItemCount())
}

func TestSqliteStorageBulkInsert(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test.db")
	storage, err := openSqliteStorage(dbPath)
	assert.NoError(t, err)
	defer storage.Close()

	// Begin bulk insert
	err = storage.BeginBulkInsert()
	assert.NoError(t, err)

	// Insert many items
	rootID, err := storage.InsertItem(nil, "root", true, 0, 0, time.Now(), 1, 0, ' ')
	assert.NoError(t, err)

	for range 100 {
		_, err = storage.InsertItem(&rootID, "file", false, 100, 4096, time.Now(), 1, 0, ' ')
		assert.NoError(t, err)
	}

	// Update during bulk mode
	err = storage.UpdateItem(rootID, 10000, 20000, 101, time.Now(), ' ')
	assert.NoError(t, err)

	// End bulk insert
	err = storage.EndBulkInsert()
	assert.NoError(t, err)

	// Verify
	children, err := storage.GetChildren(rootID)
	assert.NoError(t, err)
	assert.Len(t, children, 100)
}

func TestSqliteBeginBulkInsertCleansUpOnPrepareError(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test.db")
	storage, err := openSqliteStorage(dbPath)
	require.NoError(t, err)
	defer storage.Close()

	storage.db.SetMaxOpenConns(1)
	_, err = storage.db.Exec(`ALTER TABLE items RENAME COLUMN id TO old_id`)
	require.NoError(t, err)

	require.ErrorContains(t, storage.BeginBulkInsert(), "no column named id")

	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	_, err = storage.db.ExecContext(ctx, `ALTER TABLE items RENAME COLUMN old_id TO id`)
	require.NoError(t, err, "failed bulk insert must release the only connection")

	require.NoError(t, storage.BeginBulkInsert())
	_, err = storage.InsertItem(nil, "root", true, 100, 100, time.Unix(0, 0), 1, 0, ' ')
	require.NoError(t, err)
	require.NoError(t, storage.EndBulkInsert())
	root, err := storage.GetRootItem()
	require.NoError(t, err)
	assert.Equal(t, "root", root.GetName())
}

// The pragmas tuning the database for insertion are per connection: they are
// set on the connection of the bulk insert, whichever one the pool gives it.
func TestSqliteBulkInsertConnectionHasPragmas(t *testing.T) {
	storage, err := openSqliteStorage(filepath.Join(t.TempDir(), "test.db"))
	require.NoError(t, err)
	defer storage.Close()

	// keep the connection the pragmas were set on busy, so the bulk insert
	// gets a new one
	busy, err := storage.db.Conn(t.Context())
	require.NoError(t, err)
	defer busy.Close()

	require.NoError(t, storage.BeginBulkInsert())
	defer func() { require.NoError(t, storage.EndBulkInsert()) }()

	var synchronous int
	require.NoError(t, storage.tx.QueryRow(`PRAGMA synchronous`).Scan(&synchronous))
	assert.Equal(t, 0, synchronous, "synchronous = OFF")
	var journalMode string
	require.NoError(t, storage.tx.QueryRow(`PRAGMA journal_mode`).Scan(&journalMode))
	assert.Equal(t, "memory", journalMode)
}
