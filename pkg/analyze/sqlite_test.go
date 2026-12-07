//go:build darwin || (freebsd && (386 || amd64 || arm || arm64)) || (linux && (386 || amd64 || arm || arm64 || loong64 || ppc64le || riscv64 || s390x)) || (netbsd && amd64) || (openbsd && (amd64 || arm64)) || (windows && (386 || amd64 || arm64))

package analyze

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dundee/gdu/v6/internal/testdir"
	"github.com/dundee/gdu/v6/pkg/fs"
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

func TestSqliteItemGetPath(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test.db")
	storage, err := openSqliteStorage(dbPath)
	assert.NoError(t, err)
	defer storage.Close()

	// Set up metadata for path resolution
	err = storage.SetMetadata("top_dir_path", "/home/user/testdir")
	assert.NoError(t, err)

	// Insert root
	rootID, err := storage.InsertItem(nil, "testdir", true, 0, 0, time.Now(), 1, 0, ' ')
	assert.NoError(t, err)

	// Insert child
	childID, err := storage.InsertItem(&rootID, "file.txt", false, 100, 4096, time.Now(), 1, 0, ' ')
	assert.NoError(t, err)

	// Get root item
	root, err := storage.GetItemByID(rootID)
	assert.NoError(t, err)
	assert.Equal(t, "/home/user/testdir", root.GetPath())

	// Get child and set parent
	child, err := storage.GetItemByID(childID)
	assert.NoError(t, err)
	child.SetParent(root)
	assert.Equal(t, "/home/user/testdir/file.txt", child.GetPath())
}

func TestSqliteItemGetPathLazy(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test.db")
	storage, err := openSqliteStorage(dbPath)
	assert.NoError(t, err)
	defer storage.Close()

	// Set up metadata for path resolution
	err = storage.SetMetadata("top_dir_path", "/home/user/testdir")
	assert.NoError(t, err)

	// Insert root
	rootID, err := storage.InsertItem(nil, "testdir", true, 0, 0, time.Now(), 1, 0, ' ')
	assert.NoError(t, err)

	// Insert child
	childID, err := storage.InsertItem(&rootID, "file.txt", false, 100, 4096, time.Now(), 1, 0, ' ')
	assert.NoError(t, err)

	// Get child without explicitly loading parent
	child, err := storage.GetItemByID(childID)
	assert.NoError(t, err)

	// GetPath should lazy load parent and reconstruct correct path
	assert.Equal(t, "/home/user/testdir/file.txt", child.GetPath())
}

func TestSqliteItemGetType(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test.db")
	storage, err := openSqliteStorage(dbPath)
	assert.NoError(t, err)
	defer storage.Close()

	// Directory
	dirID, err := storage.InsertItem(nil, "dir", true, 0, 0, time.Now(), 1, 0, ' ')
	assert.NoError(t, err)
	dir, _ := storage.GetItemByID(dirID)
	assert.Equal(t, "Directory", dir.GetType())

	// File
	fileID, err := storage.InsertItem(nil, "file", false, 100, 4096, time.Now(), 1, 0, ' ')
	assert.NoError(t, err)
	file, _ := storage.GetItemByID(fileID)
	assert.Equal(t, "File", file.GetType())

	// Other (symlink flag)
	otherID, err := storage.InsertItem(nil, "symlink", false, 100, 4096, time.Now(), 1, 0, '@')
	assert.NoError(t, err)
	other, _ := storage.GetItemByID(otherID)
	assert.Equal(t, "Other", other.GetType())
}

func TestSqliteItemGetParent(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test.db")
	storage, err := openSqliteStorage(dbPath)
	assert.NoError(t, err)
	defer storage.Close()

	// Insert root and child
	rootID, err := storage.InsertItem(nil, "root", true, 0, 0, time.Now(), 1, 0, ' ')
	assert.NoError(t, err)
	childID, err := storage.InsertItem(&rootID, "child", false, 100, 4096, time.Now(), 1, 0, ' ')
	assert.NoError(t, err)

	// Get child
	child, err := storage.GetItemByID(childID)
	assert.NoError(t, err)

	// Get parent (lazy loaded)
	parent := child.GetParent()
	assert.NotNil(t, parent)
	assert.Equal(t, "root", parent.GetName())

	// Second call should use cached parent
	parent2 := child.GetParent()
	assert.Equal(t, parent, parent2)

	// Root item has no parent
	root, err := storage.GetItemByID(rootID)
	assert.NoError(t, err)
	assert.Nil(t, root.GetParent())
}

func TestSqliteItemGetMultiLinkedInode(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test.db")
	storage, err := openSqliteStorage(dbPath)
	assert.NoError(t, err)
	defer storage.Close()

	// Insert item with inode
	id, err := storage.InsertItem(nil, "file", false, 100, 4096, time.Now(), 1, 12345, 'H')
	assert.NoError(t, err)

	item, err := storage.GetItemByID(id)
	assert.NoError(t, err)
	assert.Equal(t, uint64(12345), item.GetMultiLinkedInode())
}

func TestSqliteItemGetFiles(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test.db")
	storage, err := openSqliteStorage(dbPath)
	assert.NoError(t, err)
	defer storage.Close()

	// Insert root and children with different usages (SortBySize sorts by usage)
	rootID, err := storage.InsertItem(nil, "root", true, 0, 0, time.Now(), 1, 0, ' ')
	assert.NoError(t, err)
	_, err = storage.InsertItem(&rootID, "small.txt", false, 100, 1000, time.Now(), 1, 0, ' ')
	assert.NoError(t, err)
	_, err = storage.InsertItem(&rootID, "large.txt", false, 1000, 9000, time.Now(), 1, 0, ' ')
	assert.NoError(t, err)
	_, err = storage.InsertItem(&rootID, "medium.txt", false, 500, 5000, time.Now(), 1, 0, ' ')
	assert.NoError(t, err)

	root, err := storage.GetItemByID(rootID)
	assert.NoError(t, err)

	// Sort by name ascending (alphabetical)
	files := slices.Collect(root.GetFiles(fs.SortByName, fs.SortAsc))
	assert.Len(t, files, 3)
	assert.Equal(t, "large.txt", files[0].GetName())
	assert.Equal(t, "medium.txt", files[1].GetName())
	assert.Equal(t, "small.txt", files[2].GetName())

	// Sort by size descending (largest usage first)
	files = slices.Collect(root.GetFiles(fs.SortBySize, fs.SortDesc))
	assert.Len(t, files, 3)
	assert.Equal(t, "large.txt", files[0].GetName())
	assert.Equal(t, "medium.txt", files[1].GetName())
	assert.Equal(t, "small.txt", files[2].GetName())
}

func TestSnapshotSqliteItemTree(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test.db")
	storage, err := openSqliteStorage(dbPath)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, storage.Close()) })

	rootID, err := storage.InsertItem(nil, "root", true, 100, 200, time.Now(), 2, 0, ' ')
	require.NoError(t, err)
	_, err = storage.InsertItem(&rootID, "file.txt", false, 10, 20, time.Now(), 1, 0, ' ')
	require.NoError(t, err)
	root, err := storage.GetItemByID(rootID)
	require.NoError(t, err)

	snapshot, ok := snapshotItem(root, nil).(*Dir)
	require.True(t, ok)
	require.Len(t, snapshot.Files, 1)
	assert.Equal(t, "root", snapshot.GetName())
	assert.Equal(t, "file.txt", snapshot.Files[0].GetName())
	assert.Same(t, snapshot, snapshot.Files[0].GetParent())
}

func TestSqliteAnalyzerCancellationStopsArchivePersistence(t *testing.T) {
	analyzer, err := createSqliteAnalyzer(filepath.Join(t.TempDir(), "test.db"))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, analyzer.storage.Close()) })

	archive := &Dir{
		File:  &File{Name: "archive.zip"},
		Files: fs.Files{&File{Name: "must-not-be-persisted"}},
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	sink := &sqliteSink{a: analyzer, scan: &scan{ctx: ctx}}

	assert.Empty(t, sink.archiveRows(nil, archive, 1))
}

func TestSqliteItemGetItemStats(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test.db")
	storage, err := openSqliteStorage(dbPath)
	assert.NoError(t, err)
	defer storage.Close()

	id, err := storage.InsertItem(nil, "dir", true, 1000, 2000, time.Now(), 5, 0, ' ')
	assert.NoError(t, err)

	item, err := storage.GetItemByID(id)
	assert.NoError(t, err)

	count, size, usage := item.itemStats(fs.NewHardLinks(), false)
	assert.Equal(t, int64(5), count)
	assert.Equal(t, int64(1000), size)
	assert.Equal(t, int64(2000), usage)
}

func TestSqliteItemUpdateStats(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test.db")
	storage, err := openSqliteStorage(dbPath)
	assert.NoError(t, err)
	defer storage.Close()

	id, err := storage.InsertItem(nil, "dir", true, 1000, 2000, time.Now(), 5, 0, ' ')
	assert.NoError(t, err)

	item, err := storage.GetItemByID(id)
	assert.NoError(t, err)

	// UpdateStats is a no-op for SqliteItem
	item.UpdateStats(false)
	// Just verify it doesn't panic
}

func TestSqliteItemAddFile(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test.db")
	storage, err := openSqliteStorage(dbPath)
	assert.NoError(t, err)
	defer storage.Close()

	id, err := storage.InsertItem(nil, "dir", true, 0, 0, time.Now(), 1, 0, ' ')
	assert.NoError(t, err)

	item, err := storage.GetItemByID(id)
	assert.NoError(t, err)

	// AddFile is a no-op for SqliteItem
	item.AddFile(nil)
	// Just verify it doesn't panic
}

func TestSqliteItemRemoveFile(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test.db")
	storage, err := openSqliteStorage(dbPath)
	assert.NoError(t, err)
	defer storage.Close()

	// root -> subdir -> file
	rootID, _ := storage.InsertItem(nil, "root", true, 5000, 10000, time.Now(), 3, 0, ' ')
	subdirID, _ := storage.InsertItem(&rootID, "subdir", true, 2000, 5000, time.Now(), 2, 0, ' ')
	fileID, _ := storage.InsertItem(&subdirID, "file.txt", false, 1000, 4000, time.Now(), 1, 0, ' ')

	root, _ := storage.GetItemByID(rootID)
	subdir, _ := storage.GetItemByID(subdirID)
	file, _ := storage.GetItemByID(fileID)
	subdir.SetParent(root)
	file.SetParent(subdir)

	// Remove file from subdir
	subdir.RemoveFile(file)

	// Check local stats for subdir
	assert.Equal(t, int64(1000), subdir.GetSize())
	assert.Equal(t, int64(1000), subdir.GetUsage())
	assert.Equal(t, int64(1), subdir.GetItemCount())

	// Check memory-state propagation for root
	assert.Equal(t, int64(4000), root.GetSize())
	assert.Equal(t, int64(6000), root.GetUsage())
	assert.Equal(t, int64(2), root.GetItemCount())

	// Check database stats for root
	rootFromDB, _ := storage.GetItemByID(rootID)
	assert.Equal(t, int64(4000), rootFromDB.GetSize())
	assert.Equal(t, int64(6000), rootFromDB.GetUsage())
	assert.Equal(t, int64(2), rootFromDB.GetItemCount())

	// Check that file is gone from DB
	_, err = storage.GetItemByID(fileID)
	assert.Error(t, err)
}

func TestSqliteItemEncodeJSON(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test.db")
	storage, err := openSqliteStorage(dbPath)
	assert.NoError(t, err)
	defer storage.Close()

	mtime := time.Unix(1600000000, 0)
	rootID, _ := storage.InsertItem(nil, "root", true, 100, 200, mtime, 2, 0, ' ')
	storage.InsertItem(&rootID, "file.txt", false, 10, 20, mtime, 1, 0, ' ')

	root, _ := storage.GetItemByID(rootID)

	var buf bytes.Buffer
	err = root.EncodeJSON(&buf, false, nil)
	assert.NoError(t, err)

	expected := `[{"name":"root","dsize":180,"gdu_asize":100,"gdu_dsize":200,"items":2,"mtime":1600000000},
{"name":"file.txt","asize":10,"dsize":20,"mtime":1600000000}]`
	assert.Equal(t, expected, buf.String())
}

func TestSqliteItemEncodeEmptyDirJSON(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test.db")
	storage, err := openSqliteStorage(dbPath)
	assert.NoError(t, err)
	defer storage.Close()

	rootID, _ := storage.InsertItem(nil, "empty", true, 0, 0, time.Time{}, 0, 0, ' ')
	root, _ := storage.GetItemByID(rootID)

	var buf bytes.Buffer
	err = root.EncodeJSON(&buf, false, nil)
	assert.NoError(t, err)
	assert.Equal(t, "[{\"name\":\"empty\",\"gdu_asize\":0,\"gdu_dsize\":0,\"items\":0}\n]", buf.String())
}

func TestSqliteItemEncodeJSONWithSelectedAttributes(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test.db")
	storage, err := openSqliteStorage(dbPath)
	assert.NoError(t, err)
	defer storage.Close()

	mtime := time.Unix(1600000000, 0)
	rootID, _ := storage.InsertItem(nil, "root", true, 100, 200, mtime, 2, 0, ' ')
	storage.InsertItem(&rootID, "file.txt", false, 10, 20, mtime, 1, 0, ' ')

	root, _ := storage.GetItemByID(rootID)
	var buf bytes.Buffer
	err = root.EncodeJSON(&buf, false, fs.JSONAttributes{"asize": {}, "dsize": {}})

	assert.NoError(t, err)
	assert.Equal(t, `[{"name":"root","dsize":180,"gdu_asize":100,"gdu_dsize":200},
{"name":"file.txt","asize":10,"dsize":20}]`, buf.String())
}

func TestSqliteItemEncodeJSONWithSpecialAttributes(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test.db")
	storage, err := openSqliteStorage(dbPath)
	assert.NoError(t, err)
	defer storage.Close()

	mtime := time.Unix(1600000000, 0)
	rootID, _ := storage.InsertItem(nil, "root", true, 0, 0, mtime, 3, 0, ' ')
	storage.InsertItem(&rootID, "other", false, 0, 0, mtime, 1, 0, '@')
	storage.InsertItem(&rootID, "link", false, 0, 0, mtime, 1, 123, 'H')

	root, _ := storage.GetItemByID(rootID)
	var buf bytes.Buffer
	err = root.EncodeJSON(&buf, false, nil)
	assert.NoError(t, err)
	assert.Contains(t, buf.String(), `"notreg":true`)
	assert.Contains(t, buf.String(), `"ino":123,"hlnkc":true`)

	buf.Reset()
	err = root.EncodeJSON(&buf, false, fs.JSONAttributes{"notreg": {}})
	assert.NoError(t, err)
	assert.Contains(t, buf.String(), `"notreg":true`)
	assert.NotContains(t, buf.String(), `"ino"`)
	assert.NotContains(t, buf.String(), `"mtime"`)

	buf.Reset()
	err = root.EncodeJSON(&buf, false, fs.JSONAttributes{"ino": {}})
	assert.NoError(t, err)
	assert.Contains(t, buf.String(), `"ino":123,"hlnkc":true`)
	assert.NotContains(t, buf.String(), `"notreg"`)
	assert.NotContains(t, buf.String(), `"mtime"`)
}

func TestCreateSqliteAnalyzer(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test.db")
	analyzer, err := createSqliteAnalyzer(dbPath)
	assert.NoError(t, err)
	assert.NotNil(t, analyzer)
	defer analyzer.storage.Close()
}

func TestSqliteAnalyzerGetProgress(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test.db")
	analyzer, err := createSqliteAnalyzer(dbPath)
	assert.NoError(t, err)
	defer analyzer.storage.Close()

	progress := analyzer.GetProgress()
	assert.Equal(t, int64(0), progress.ItemCount)
}

func TestSqliteAnalyzerArchiveBrowsing(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	// Create a zip file
	err := runInBash("zip -r test_dir/test.zip test_dir/nested")
	if err != nil {
		t.Skip("zip command not available")
	}

	dbPath := filepath.Join(t.TempDir(), "test.db")
	analyzer, err := createSqliteAnalyzer(dbPath)
	assert.NoError(t, err)
	defer analyzer.storage.Close()

	dir := analyzer.AnalyzeDir(context.Background(), "test_dir", Options{
		IgnoreFile:      func(_ string) bool { return false },
		ArchiveBrowsing: true,
	}).(*SqliteItem)

	// Find the zip file in the results
	files := slices.Collect(dir.GetFiles(fs.SortByName, fs.SortAsc))
	var zipItem *SqliteItem
	for _, f := range files {
		if f.GetName() == "test.zip" {
			zipItem = f.(*SqliteItem)
			break
		}
	}

	assert.NotNil(t, zipItem)
	assert.True(t, zipItem.IsDir()) // It should be treated as a directory

	// Check zip contents
	zipFiles := slices.Collect(zipItem.GetFiles(fs.SortByName, fs.SortAsc))
	assert.NotEmpty(t, zipFiles)
}

func runInBash(cmd string) error {
	const shell = "/bin/bash"
	return exec.Command(shell, "-c", cmd).Run()
}

func TestSqliteAnalyzerAnalyzeDir(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	dbPath := filepath.Join(t.TempDir(), "test.db")
	analyzer, err := createSqliteAnalyzer(dbPath)
	assert.NoError(t, err)
	defer analyzer.storage.Close()

	dir := analyzer.AnalyzeDir(context.Background(), "test_dir", Options{
		IgnoreFile: func(_ string) bool { return false },
	}).(*SqliteItem)

	// Test dir info
	assert.Equal(t, "test_dir", dir.GetName())
	assert.True(t, dir.IsDir())
	assert.Equal(t, int64(5), dir.GetItemCount())
	// Size is the sum of the file sizes; gdu does not charge a directory for
	// its own block. Must match the parallel analyzer (see dir_test.go).
	assert.Equal(t, int64(7), dir.GetSize())

	// Test dir tree
	files := slices.Collect(dir.GetFiles(fs.SortByName, fs.SortAsc))
	assert.Equal(t, 1, len(files))
	assert.Equal(t, "nested", files[0].GetName())

	nested := files[0].(*SqliteItem)
	nestedFiles := slices.Collect(nested.GetFiles(fs.SortByName, fs.SortAsc))
	assert.Equal(t, 2, len(nestedFiles))
	assert.Equal(t, "file2", nestedFiles[0].GetName())
	assert.Equal(t, "subnested", nestedFiles[1].GetName())

	// Test file
	assert.Equal(t, int64(2), nestedFiles[0].GetSize())

	subnested := nestedFiles[1].(*SqliteItem)
	subnestedFiles := slices.Collect(subnested.GetFiles(fs.SortByName, fs.SortAsc))
	assert.Equal(t, "file", subnestedFiles[0].GetName())
	assert.Equal(t, int64(5), subnestedFiles[0].GetSize())
}

func TestSqliteAnalyzerPropagatesChildPermissionError(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("chmod does not make directories unreadable on Windows")
	}

	rootPath := t.TempDir()
	outerPath := filepath.Join(rootPath, "outer")
	restrictedPath := filepath.Join(outerPath, "data")

	err := os.MkdirAll(restrictedPath, 0o755)
	assert.NoError(t, err)
	err = os.WriteFile(filepath.Join(restrictedPath, "file.txt"), []byte("x"), 0o600)
	assert.NoError(t, err)

	err = os.Chmod(restrictedPath, 0)
	assert.NoError(t, err)
	defer os.Chmod(restrictedPath, 0o700)

	if _, err := os.ReadDir(restrictedPath); err == nil {
		t.Skip("test user can still read chmod 000 directory")
	}

	dbPath := filepath.Join(t.TempDir(), "test.db")
	analyzer, err := createSqliteAnalyzer(dbPath)
	assert.NoError(t, err)
	defer analyzer.storage.Close()

	dir := analyzer.AnalyzeDir(context.Background(), rootPath, Options{
		IgnoreFile: func(_ string) bool { return false },
	}).(*SqliteItem)

	files := slices.Collect(dir.GetFiles(fs.SortByName, fs.SortAsc))
	assert.Len(t, files, 1)
	outer := files[0].(*SqliteItem)
	assert.Equal(t, "outer", outer.GetName())
	assert.Equal(t, '.', outer.GetFlag())

	children := slices.Collect(outer.GetFiles(fs.SortByName, fs.SortAsc))
	assert.Len(t, children, 1)
	assert.Equal(t, "data", children[0].GetName())
	assert.Equal(t, '!', children[0].GetFlag())
}

func TestSqliteAnalyzerIgnoreDir(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	dbPath := filepath.Join(t.TempDir(), "test.db")
	analyzer, err := createSqliteAnalyzer(dbPath)
	assert.NoError(t, err)
	defer analyzer.storage.Close()

	dir := analyzer.AnalyzeDir(context.Background(), "test_dir", Options{
		IgnoreDir:  func(_, _ string) bool { return true },
		IgnoreFile: func(_ string) bool { return false },
	}).(*SqliteItem)

	assert.Equal(t, "test_dir", dir.GetName())
	assert.Equal(t, int64(1), dir.GetItemCount())
}

func TestSqliteAnalyzerIgnoreFileType(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	dbPath := filepath.Join(t.TempDir(), "test.db")
	analyzer, err := createSqliteAnalyzer(dbPath)
	assert.NoError(t, err)
	defer analyzer.storage.Close()

	// Ignore all files
	dir := analyzer.AnalyzeDir(context.Background(), "test_dir", Options{
		IgnoreFile: func(_ string) bool { return true },
	}).(*SqliteItem)

	// Every file was filtered out, so the whole tree is nothing but empty
	// directories and collapses to a single item, exactly as
	// Dir.UpdateStatsWithFileFiltering does (see resolveDirStats). The
	// directories still cost the blocks they occupy.
	assert.Equal(t, "test_dir", dir.GetName())
	assert.Equal(t, int64(1), dir.GetItemCount())
	assert.Equal(t, testDirDirsUsage(t), dir.GetUsage())
}

// testDirDirsUsage returns the disk usage of the directories created by
// testdir.CreateTestDir, excluding the files in them.
func testDirDirsUsage(t *testing.T) int64 {
	t.Helper()
	return usageOf(t, "test_dir") + usageOf(t, "test_dir/nested") +
		usageOf(t, "test_dir/nested/subnested")
}

func TestSqliteAnalyzerHardlinks(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	// Create hard link
	err := os.Link("test_dir/nested/file2", "test_dir/nested/file3")
	assert.NoError(t, err)

	dbPath := filepath.Join(t.TempDir(), "test.db")
	analyzer, err := createSqliteAnalyzer(dbPath)
	assert.NoError(t, err)
	defer analyzer.storage.Close()

	dir := analyzer.AnalyzeDir(context.Background(), "test_dir", Options{
		IgnoreFile: func(_ string) bool { return false },
	}).(*SqliteItem)

	// file2 and file3 are counted just once for size but twice for item count
	assert.Equal(t, int64(7), dir.GetSize())
	assert.Equal(t, int64(6), dir.GetItemCount())

	// Check hard link flag
	nested := slices.Collect(dir.GetFiles(fs.SortByName, fs.SortAsc))[0].(*SqliteItem)
	nestedFiles := slices.Collect(nested.GetFiles(fs.SortByName, fs.SortAsc))

	var file3 *SqliteItem
	for _, f := range nestedFiles {
		if f.GetName() == "file3" {
			file3 = f.(*SqliteItem)
			break
		}
	}
	assert.NotNil(t, file3)
	assert.Equal(t, 'H', file3.GetFlag())
}

func TestSqliteAnalyzerSymlink(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	// Create symlink
	err := os.Symlink("test_dir/nested/file2", "test_dir/nested/file3")
	assert.NoError(t, err)

	dbPath := filepath.Join(t.TempDir(), "test.db")
	analyzer, err := createSqliteAnalyzer(dbPath)
	assert.NoError(t, err)
	defer analyzer.storage.Close()

	dir := analyzer.AnalyzeDir(context.Background(), "test_dir", Options{
		IgnoreFile: func(_ string) bool { return false },
	}).(*SqliteItem)

	// Check symlink flag
	nested := slices.Collect(dir.GetFiles(fs.SortByName, fs.SortAsc))[0].(*SqliteItem)
	nestedFiles := slices.Collect(nested.GetFiles(fs.SortByName, fs.SortAsc))

	var file3 *SqliteItem
	for _, f := range nestedFiles {
		if f.GetName() == "file3" {
			file3 = f.(*SqliteItem)
			break
		}
	}
	assert.NotNil(t, file3)
	assert.Equal(t, '@', file3.GetFlag())
}

func TestSqliteAnalyzerFollowSymlink(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	// Create symlink to file2
	err := os.Symlink("./file2", "test_dir/nested/file3")
	assert.NoError(t, err)

	dbPath := filepath.Join(t.TempDir(), "test.db")
	analyzer, err := createSqliteAnalyzer(dbPath)
	assert.NoError(t, err)
	defer analyzer.storage.Close()

	dir := analyzer.AnalyzeDir(context.Background(), "test_dir", Options{
		IgnoreFile:     func(_ string) bool { return false },
		FollowSymlinks: true,
	}).(*SqliteItem)

	// With followSymlinks, file3 should have same size as file2
	nested := slices.Collect(dir.GetFiles(fs.SortByName, fs.SortAsc))[0].(*SqliteItem)
	nestedFiles := slices.Collect(nested.GetFiles(fs.SortByName, fs.SortAsc))

	var file3 *SqliteItem
	for _, f := range nestedFiles {
		if f.GetName() == "file3" {
			file3 = f.(*SqliteItem)
			break
		}
	}
	assert.NotNil(t, file3)
	assert.Equal(t, int64(2), file3.GetSize())
	assert.Equal(t, ' ', file3.GetFlag()) // Not a symlink flag when followed
}

func TestSqliteAnalyzerTimeFilter(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	dbPath := filepath.Join(t.TempDir(), "test.db")
	analyzer, err := createSqliteAnalyzer(dbPath)
	assert.NoError(t, err)
	defer analyzer.storage.Close()

	// Filter out all files (mtime filter that always returns false)

	dir := analyzer.AnalyzeDir(context.Background(), "test_dir", Options{
		IgnoreFile: func(_ string) bool { return false },
		TimeFilter: func(mtime time.Time) bool { return false },
	}).(*SqliteItem)

	// As above: nothing survives the filter, so the tree collapses to one item.
	assert.Equal(t, int64(1), dir.GetItemCount())
	assert.Equal(t, testDirDirsUsage(t), dir.GetUsage())
}

func TestSqliteAnalyzerLoadFromExisting(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	dbPath := filepath.Join(t.TempDir(), "test.db")

	// First analysis
	analyzer1, err := createSqliteAnalyzer(dbPath)
	assert.NoError(t, err)

	dir1 := analyzer1.AnalyzeDir(context.Background(), "test_dir", Options{
		IgnoreFile: func(_ string) bool { return false },
	}).(*SqliteItem)

	assert.Equal(t, "test_dir", dir1.GetName())
	assert.Equal(t, int64(5), dir1.GetItemCount())

	analyzer1.storage.Close()

	// changes made since the scan are not in the stored analysis
	require.NoError(t, os.WriteFile("test_dir/nested/added", []byte("new"), 0o600))

	analyzer2, err := createSqliteAnalyzer(dbPath)
	assert.NoError(t, err)
	defer analyzer2.storage.Close()

	dir2, err := analyzer2.LoadAnalysis("test_dir")
	require.NoError(t, err)
	assert.Equal(t, "test_dir", dir2.GetName())
	assert.Equal(t, int64(5), dir2.GetItemCount())

	_, err = analyzer2.LoadAnalysis("test_dir/nested")
	assert.ErrorContains(t, err, "holds the analysis of test_dir")
}

func TestSqliteAnalyzerLoadAnalysisFromEmptyDatabase(t *testing.T) {
	analyzer, err := createSqliteAnalyzer(filepath.Join(t.TempDir(), "test.db"))
	require.NoError(t, err)
	defer analyzer.storage.Close()

	_, err = analyzer.LoadAnalysis("test_dir")

	assert.ErrorContains(t, err, "holds no analysis")
}

// A scan always walks the filesystem, even when the database already holds an
// analysis, of the same path or of another one.
func TestSqliteAnalyzerScansEvenWithStoredAnalysis(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()
	noIgnore := func(_, _ string) bool { return false }

	analyzer, err := createSqliteAnalyzer(filepath.Join(t.TempDir(), "test.db"))
	require.NoError(t, err)
	defer analyzer.storage.Close()

	analyzer.AnalyzeDir(context.Background(), "test_dir", Options{IgnoreDir: noIgnore})
	require.NoError(t, os.WriteFile("test_dir/nested/added", []byte("new"), 0o600))

	rescanned := analyzer.AnalyzeDir(context.Background(), "test_dir", Options{IgnoreDir: noIgnore})
	rescanned.UpdateStats(false)
	assert.Equal(t, int64(6), rescanned.GetItemCount())

	nested := analyzer.AnalyzeDir(context.Background(), "test_dir/nested", Options{IgnoreDir: noIgnore})
	assert.Equal(t, "nested", nested.GetName())
	assert.Equal(t, "test_dir/nested", nested.GetPath())
}

func TestSqliteAnalyzerProgress(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	dbPath := filepath.Join(t.TempDir(), "test.db")
	analyzer, err := createSqliteAnalyzer(dbPath)
	assert.NoError(t, err)
	defer analyzer.storage.Close()

	// Start analysis in goroutine
	done := make(chan struct{})
	go func() {
		defer close(done)
		analyzer.AnalyzeDir(context.Background(), "test_dir", Options{IgnoreFile: func(_ string) bool { return false }})
	}()

	// Wait for analysis to make some progress
	time.Sleep(200 * time.Millisecond)

	progress := analyzer.GetProgress()
	assert.GreaterOrEqual(t, progress.TotalUsage, int64(0))

	<-done
}

func TestSqliteReplaceEntryUpdatesFileAndAncestors(t *testing.T) {
	rootPath := t.TempDir()
	filePath := filepath.Join(rootPath, "data.bin")
	require.NoError(t, os.WriteFile(filePath, []byte("hello world"), 0o600))

	dbPath := filepath.Join(t.TempDir(), "test.db")
	analyzer, err := createSqliteAnalyzer(dbPath)
	require.NoError(t, err)
	defer analyzer.storage.Close()

	root := analyzer.AnalyzeDir(context.Background(), rootPath, Options{})
	origCount := root.GetItemCount()
	origSize := root.GetSize()
	origUsage := root.GetUsage()

	var target fs.Item
	for item := range root.GetFiles(fs.SortByName, fs.SortAsc) {
		if item.GetName() == "data.bin" {
			target = item
		}
	}
	require.NotNil(t, target)
	oldSize := target.GetSize()
	oldUsage := target.GetUsage()

	err = ReplaceEntry(root, target, &File{Name: target.GetName(), Flag: target.GetFlag()})
	require.NoError(t, err)

	assert.Equal(t, origCount, root.GetItemCount())
	assert.Equal(t, origSize-oldSize, root.GetSize())
	assert.Equal(t, origUsage-oldUsage, root.GetUsage())

	var after fs.Item
	for item := range root.GetFiles(fs.SortByName, fs.SortAsc) {
		if item.GetName() == "data.bin" {
			after = item
		}
	}
	require.NotNil(t, after, "replaced file must remain in SQLite")
	assert.Equal(t, int64(0), after.GetSize())
	assert.Equal(t, int64(0), after.GetUsage())
}

func TestSqliteRemoveFileIgnoresForeignItemAndPreservesStatsOnDBError(t *testing.T) {
	rootPath := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(rootPath, "data.bin"), []byte("hello world"), 0o600))

	dbPath := filepath.Join(t.TempDir(), "test.db")
	analyzer, err := createSqliteAnalyzer(dbPath)
	require.NoError(t, err)
	defer analyzer.storage.Close()

	root := analyzer.AnalyzeDir(context.Background(), rootPath, Options{}).(*SqliteItem)
	origCount := root.GetItemCount()
	origSize := root.GetSize()
	origUsage := root.GetUsage()

	root.RemoveFile(&File{Name: "foreign", Size: 100, Usage: 100})
	assert.Equal(t, origCount, root.GetItemCount())
	assert.Equal(t, origSize, root.GetSize())

	var target fs.Item
	for item := range root.GetFiles(fs.SortByName, fs.SortAsc) {
		if item.GetName() == "data.bin" {
			target = item
		}
	}
	require.NotNil(t, target)

	require.NoError(t, analyzer.storage.Close())
	root.RemoveFile(target)
	assert.Equal(t, origCount, root.GetItemCount())
	assert.Equal(t, origSize, root.GetSize())
	assert.Equal(t, origUsage, root.GetUsage())
}

func TestSqliteReplaceEntryValidationAndRollback(t *testing.T) {
	rootPath := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(rootPath, "sub"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(rootPath, "data.bin"), []byte("hello world"), 0o600))

	dbPath := filepath.Join(t.TempDir(), "test.db")
	analyzer, err := createSqliteAnalyzer(dbPath)
	require.NoError(t, err)
	defer analyzer.storage.Close()

	root := analyzer.AnalyzeDir(context.Background(), rootPath, Options{}).(*SqliteItem)
	var fileItem, dirItem fs.Item
	for item := range root.GetFiles(fs.SortByName, fs.SortAsc) {
		switch item.GetName() {
		case "data.bin":
			fileItem = item
		case "sub":
			dirItem = item
		}
	}
	require.NotNil(t, fileItem)
	require.NotNil(t, dirItem)

	assert.ErrorIs(t, ReplaceEntry(root, &File{Name: "foreign", Parent: root}, &File{Name: "foreign"}), ErrNotChangeable)
	assert.ErrorIs(t, ReplaceEntry(root, dirItem, &File{Name: "sub"}), ErrNotChangeable)
	assert.ErrorIs(t, ReplaceEntry(root, fileItem, &Dir{File: &File{Name: "data.bin"}}), ErrNotChangeable)

	origSize := root.GetSize()
	_, err = analyzer.storage.db.Exec("DROP TABLE items")
	require.NoError(t, err)

	assert.Error(t, ReplaceEntry(root, fileItem, &File{Name: "data.bin"}))
	assert.Equal(t, origSize, root.GetSize())
	assert.Error(t, analyzer.storage.RemoveItemAndUpdateStats(fileItem.(*SqliteItem).id, 1, 1, 1))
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

func BenchmarkSqliteAnalyzeDir(b *testing.B) {
	fin := testdir.CreateTestDir()
	defer fin()

	for b.Loop() {
		dbPath := filepath.Join(b.TempDir(), "test.db")
		analyzer, _ := createSqliteAnalyzer(dbPath)
		analyzer.AnalyzeDir(b.Context(), "test_dir", Options{IgnoreFile: func(_ string) bool { return false }})
		analyzer.storage.Close()
	}
}

// A directory a scan leaves out, as --min-size leaves out every file below
// it, is not stored: the database holds only what the tree shows.
func TestSqliteAnalyzerStoresNoRowOfDirectoryLeftOut(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "kept"), 0o755))
	require.NoError(t, os.MkdirAll(filepath.Join(root, "small", "deeper"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "kept", "big"), make([]byte, 100), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(root, "small", "tiny"), []byte("x"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(root, "small", "deeper", "tiny"), []byte("x"), 0o644))

	analyzer, err := createSqliteAnalyzer(filepath.Join(t.TempDir(), "test.db"))
	require.NoError(t, err)
	defer analyzer.storage.Close()

	dir := analyzer.AnalyzeDir(t.Context(), root, Options{MinSize: 10})

	var names []string
	for item := range dir.GetFiles(fs.SortByName, fs.SortAsc) {
		names = append(names, item.GetName())
	}
	assert.Equal(t, []string{"kept"}, names)
	assert.Equal(t, int64(100), dir.GetSize())

	var rows int
	require.NoError(t, analyzer.storage.db.QueryRow(`SELECT COUNT(*) FROM items`).Scan(&rows))
	assert.Equal(t, 3, rows, "root, kept and kept/big")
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

// Rows are inserted many in a statement, the last ones in a shorter one,
// inside the bulk insert or without one.
func TestSqliteStorageInsertRows(t *testing.T) {
	for _, bulk := range []bool{true, false} {
		t.Run(fmt.Sprintf("bulk=%v", bulk), func(t *testing.T) {
			storage, err := openSqliteStorage(filepath.Join(t.TempDir(), "test.db"))
			require.NoError(t, err)
			defer storage.Close()

			mtime := time.Unix(1_700_000_000, 0)
			rows := []sqliteRow{{id: 1, name: "root", isDir: true, size: 7, itemCount: 2*sqliteBatchRows + 4, mtime: mtime, flag: ' '}}
			for i := range 2*sqliteBatchRows + 2 {
				rows = append(rows, sqliteRow{
					id: int64(i + 2), parentID: 1, name: fmt.Sprintf("file%d", i),
					size: int64(i), usage: 4096, mtime: mtime, itemCount: 1, mli: 7, flag: 'H',
				})
			}

			if bulk {
				require.NoError(t, storage.BeginBulkInsert())
			}
			require.NoError(t, storage.insertRows(rows))
			if bulk {
				require.NoError(t, storage.EndBulkInsert())
			}

			root, err := storage.GetRootItem()
			require.NoError(t, err)
			assert.Equal(t, int64(1), root.id)
			assert.Nil(t, root.parentID)
			assert.Equal(t, "root", root.GetName())
			assert.True(t, root.IsDir())
			children, err := storage.GetChildren(1)
			require.NoError(t, err)
			require.Len(t, children, 2*sqliteBatchRows+2)
			last, err := storage.GetChildByName(1, fmt.Sprintf("file%d", 2*sqliteBatchRows+1))
			require.NoError(t, err)
			assert.Equal(t, int64(2*sqliteBatchRows+3), last.id)
			assert.Equal(t, int64(2*sqliteBatchRows+1), last.GetSize())
			assert.Equal(t, int64(4096), last.GetUsage())
			assert.Equal(t, mtime, last.GetMtime())
			assert.Equal(t, uint64(7), last.GetMultiLinkedInode())
			assert.Equal(t, 'H', last.GetFlag())
		})
	}
}

// The writer inserts every row handed to it by the time it is closed, and
// tells a failure to insert them.
func TestSqliteWriter(t *testing.T) {
	storage, err := openSqliteStorage(filepath.Join(t.TempDir(), "test.db"))
	require.NoError(t, err)
	defer storage.Close()

	var failed atomic.Bool
	w := startSqliteWriter(storage, &failed)
	for i := range 3 * sqliteBatchRows {
		w.write([]sqliteRow{{id: int64(i + 1), name: fmt.Sprintf("f%d", i), flag: ' '}})
	}
	w.write(nil)
	w.close()

	assert.False(t, failed.Load())
	var count int
	require.NoError(t, storage.db.QueryRow(`SELECT COUNT(*) FROM items`).Scan(&count))
	assert.Equal(t, 3*sqliteBatchRows, count)

	_, err = storage.db.Exec(`DROP TABLE items`)
	require.NoError(t, err)
	w = startSqliteWriter(storage, &failed)
	w.write([]sqliteRow{{id: 1, name: "lost", flag: ' '}})
	w.close()
	assert.True(t, failed.Load())
}
