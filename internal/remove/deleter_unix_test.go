//go:build !windows && !plan9

package remove

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dundee/gdu/v6/pkg/fs"
)

// Opening a FIFO for writing blocks until a reader shows up, so emptying one
// must be refused before it is opened.
func TestDeleterEmptyRefusesFIFO(t *testing.T) {
	root := makeScanRoot(t)
	require.NoError(t, syscall.Mkfifo(filepath.Join(root, "fifo"), 0o600))
	tree := scanTree(t, root, false)

	err := NewDeleter([]string{root}).Delete(tree, child(t, tree, "fifo"), ModeEmpty)

	assert.ErrorIs(t, err, ErrNotRegular)
}

// lockDir makes path unreadable until the test ends.
func lockDir(t *testing.T, path string) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("permissions do not apply to root")
	}
	require.NoError(t, os.Chmod(path, 0))
	t.Cleanup(func() { assert.NoError(t, os.Chmod(path, 0o755)) })
}

// A removal the filesystem refuses is reported as it is, and the item stays
// in the tree.
func TestDeleterReportsPermissionErrors(t *testing.T) {
	for _, locked := range []string{"dir", filepath.Join("dir", "b")} {
		for _, parallel := range []bool{false, true} {
			root := makeScanRoot(t)
			tree := scanTree(t, root, false)
			lockDir(t, filepath.Join(root, locked))
			var opts []Option
			if parallel {
				opts = append(opts, WithParallel())
			}

			err := NewDeleter([]string{root}, opts...).Delete(tree, child(t, tree, "dir"), ModeRemove)

			assert.ErrorIs(t, err, os.ErrPermission, "locked %s, parallel %v", locked, parallel)
			assert.False(t, errors.Is(err, ErrRefused))
			assert.True(t, hasChild(tree, "dir"))
		}
	}
}

// Emptying a file through one of its hard links empties it through all of
// them, so the totals must be those a new scan finds, whichever link was
// picked: the one counted in the totals or another.
func TestDeleterEmptiesHardLinkedFile(t *testing.T) {
	for _, picked := range []string{"dir", "other"} {
		t.Run("memory/"+picked, func(t *testing.T) {
			root := makeLinkedScanRoot(t)
			tree := scanTree(t, root, false)
			dir := child(t, tree, picked)

			require.NoError(t, NewDeleter([]string{root}).Delete(dir, child(t, dir, "linked"), ModeEmpty))

			assertLikeNewScan(t, root, tree)
		})
		t.Run("badger/"+picked, func(t *testing.T) {
			root := makeLinkedScanRoot(t)
			tree, db := scanBadger(t, root, false)
			dir := listed(t, tree, picked)

			require.NoError(t, NewDeleter([]string{root}).Delete(dir, listed(t, dir, "linked"), ModeEmpty))

			assertLikeNewScan(t, root, tree)
			assertLikeNewScan(t, root, loadBadger(t, db, root))
		})
	}
}

// Once a file was emptied through one of its hard links, emptying or removing
// the others, as when several of them are marked, frees nothing more.
func TestDeleterChangesEveryLinkOfHardLinkedFile(t *testing.T) {
	for _, mode := range []Mode{ModeEmpty, ModeRemove} {
		root := makeLinkedScanRoot(t)
		tree := scanTree(t, root, false)
		dir, other := child(t, tree, "dir"), child(t, tree, "other")
		first, second := child(t, dir, "linked"), child(t, other, "linked")
		deleter := NewDeleter([]string{root})

		require.NoError(t, deleter.Delete(dir, first, ModeEmpty))
		require.NoError(t, deleter.Delete(other, second, mode))

		assertLikeNewScan(t, root, tree)
	}
}

// makeLinkedScanRoot adds a file with two hard links, root/dir/linked and
// root/other/linked, to makeScanRoot.
func makeLinkedScanRoot(t *testing.T) string {
	t.Helper()
	root := makeScanRoot(t)
	require.NoError(t, os.Mkdir(filepath.Join(root, "other"), 0o755))
	writeFile(t, filepath.Join(root, "other", "kept"), "kept")
	linked := filepath.Join(root, "dir", "linked")
	writeFile(t, linked, strings.Repeat("x", 100_000))
	require.NoError(t, os.Link(linked, filepath.Join(root, "other", "linked")))
	return root
}

// assertLikeNewScan checks that tree, a changed scan of root, holds the same
// items with the same sizes as a new scan.
func assertLikeNewScan(t *testing.T, root string, tree fs.Item) {
	t.Helper()
	assert.Equal(t, itemSizes(scanTree(t, root, false)), itemSizes(tree))
}

// itemSizes returns the item count, apparent size and disk usage of item and
// of everything below it, by path.
func itemSizes(item fs.Item) map[string][3]int64 {
	sizes := map[string][3]int64{item.GetPath(): {item.GetItemCount(), item.GetSize(), item.GetUsage()}}
	if item.IsDir() {
		for entry := range item.GetFiles(fs.SortByName, fs.SortAsc) {
			maps.Copy(sizes, itemSizes(entry))
		}
	}
	return sizes
}
