//go:build darwin || (freebsd && (386 || amd64 || arm || arm64)) || (linux && (386 || amd64 || arm || arm64 || loong64 || ppc64le || riscv64 || s390x)) || (netbsd && amd64) || (openbsd && (amd64 || arm64)) || (windows && (386 || amd64 || arm64))

package analyze

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/dundee/gdu/v6/pkg/fs"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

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
