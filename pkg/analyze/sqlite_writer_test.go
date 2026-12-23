//go:build darwin || (freebsd && (386 || amd64 || arm || arm64)) || (linux && (386 || amd64 || arm || arm64 || loong64 || ppc64le || riscv64 || s390x)) || (netbsd && amd64) || (openbsd && (amd64 || arm64)) || (windows && (386 || amd64 || arm64))

package analyze

import (
	"fmt"
	"math"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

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

// Inode numbers take all 64 bits, while the integers of SQLite are signed. A
// row it refuses would take its whole batch with it.
func TestSqliteStorageKeepsLargeInodes(t *testing.T) {
	storage, err := openSqliteStorage(filepath.Join(t.TempDir(), "test.db"))
	require.NoError(t, err)
	defer storage.Close()

	mtime := time.Unix(1_700_000_000, 0)
	require.NoError(t, storage.insertRows([]sqliteRow{{id: 1, name: "root", isDir: true, mtime: mtime, flag: ' '}}))

	inodes := []uint64{1, math.MaxInt64, math.MaxInt64 + 1, math.MaxUint64}
	for i, inode := range inodes {
		id, name := int64(i+2), fmt.Sprintf("file%d", i)
		require.NoError(t, storage.insertRows([]sqliteRow{
			{id: id, parentID: 1, name: name, mtime: mtime, itemCount: 1, mli: inode, flag: 'H'},
		}))

		byID, err := storage.GetItemByID(id)
		require.NoError(t, err)
		assert.Equal(t, inode, byID.GetMultiLinkedInode())
		byName, err := storage.GetChildByName(1, name)
		require.NoError(t, err)
		assert.Equal(t, inode, byName.GetMultiLinkedInode())
	}

	children, err := storage.GetChildren(1)
	require.NoError(t, err)
	stored := make([]uint64, 0, len(children))
	for _, child := range children {
		stored = append(stored, child.GetMultiLinkedInode())
	}
	assert.ElementsMatch(t, inodes, stored)

	parentID := int64(1)
	id, err := storage.InsertItem(&parentID, "single", false, 0, 0, mtime, 1, math.MaxUint64, 'H')
	require.NoError(t, err)
	single, err := storage.GetItemByID(id)
	require.NoError(t, err)
	assert.Equal(t, uint64(math.MaxUint64), single.GetMultiLinkedInode())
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
