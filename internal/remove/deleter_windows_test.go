//go:build windows

package remove

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dundee/gdu/v6/pkg/fs"
)

// verbatim returns path in the form Windows uses as it is, keeping the dots
// and spaces its names end with.
func verbatim(path string) string {
	return `\\?\` + path
}

// makeTrimmedScanRoot creates root/parent with the files notes, "notes." and
// "notes ", and the directories v1 and "v1.", and returns root.
func makeTrimmedScanRoot(t *testing.T) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "scan")
	parent := verbatim(filepath.Join(root, "parent"))
	t.Cleanup(func() { assert.NoError(t, os.RemoveAll(verbatim(root))) })
	require.NoError(t, os.MkdirAll(parent+`\v1`, 0o755))
	require.NoError(t, os.Mkdir(parent+`\v1.`, 0o755))
	writeFile(t, parent+`\notes`, "important")
	writeFile(t, parent+`\notes.`, "dot")
	writeFile(t, parent+`\notes `, "space")
	writeFile(t, parent+`\v1\keep`, "keep")
	writeFile(t, parent+`\v1.\old`, "old")
	return root
}

// assertTrimmedScanRootKept checks that all files made by makeTrimmedScanRoot
// are still there.
func assertTrimmedScanRootKept(t *testing.T, root string) {
	t.Helper()
	parent := verbatim(filepath.Join(root, "parent"))
	assertContent(t, parent+`\notes`, "important")
	assertContent(t, parent+`\notes.`, "dot")
	assertContent(t, parent+`\notes `, "space")
	assertContent(t, parent+`\v1\keep`, "keep")
	assertContent(t, parent+`\v1.\old`, "old")
}

func assertContent(t *testing.T, path, content string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if assert.NoError(t, err) {
		assert.Equal(t, content, string(got), "content of %q", path)
	}
}

// Windows resolves "notes." to notes, so changing the one would change the
// other.
func TestDeleterRefusesNamesWindowsTrims(t *testing.T) {
	for _, mode := range []Mode{ModeRemove, ModeEmpty, ModeTrash} {
		for _, name := range []string{"notes.", "notes ", "v1."} {
			root := makeTrimmedScanRoot(t)
			tree := scanTree(t, root, false)
			parent := child(t, tree, "parent")
			item := child(t, parent, name)
			deleter := NewDeleter([]string{root}, WithParallel(), WithTrash(func(item fs.Item) (bool, error) {
				return true, os.RemoveAll(item.GetPath())
			}))

			assert.ErrorIs(t, deleter.Check(parent, item, mode), ErrTrimmedName, "mode %d, name %q", mode, name)
			assert.ErrorIs(t, deleter.Delete(parent, item, mode), ErrTrimmedName, "mode %d, name %q", mode, name)

			assert.True(t, hasChild(parent, name))
			assertTrimmedScanRootKept(t, root)
		}
	}
}

// The entries listed under "v1." are those of v1.
func TestDeleterRefusesItemsBelowNamesWindowsTrims(t *testing.T) {
	root := makeTrimmedScanRoot(t)
	tree := scanTree(t, root, false)
	dir := child(t, child(t, tree, "parent"), "v1.")
	deleter := NewDeleter([]string{root})

	for entry := range dir.GetFiles(fs.SortByName, fs.SortAsc) {
		assert.ErrorIs(t, deleter.Delete(dir, entry, ModeRemove), ErrTrimmedName)
	}
	assertContent(t, filepath.Join(root, "parent", "v1", "keep"), "keep")
}

// Emptying removes the entries one by one, so it is refused before the first.
// It makes no difference whether the directory is a scanned root.
func TestDeleterRefusesEmptyingDirHoldingNamesWindowsTrims(t *testing.T) {
	root := makeTrimmedScanRoot(t)
	tree := scanTree(t, root, false)
	parent := child(t, tree, "parent")

	for _, scanned := range []string{root, filepath.Join(root, "parent")} {
		deleter := NewDeleter([]string{scanned})
		assert.ErrorIs(t, deleter.Check(tree, parent, ModeEmpty), ErrTrimmedName)
		assert.ErrorIs(t, deleter.Delete(tree, parent, ModeEmpty), ErrTrimmedName)
		assertTrimmedScanRootKept(t, root)
	}
}

// A directory is removed through its handle, which reaches such entries.
func TestDeleterRemovesDirHoldingNamesWindowsTrims(t *testing.T) {
	for _, opts := range [][]Option{nil, {WithParallel()}} {
		root := makeTrimmedScanRoot(t)
		tree := scanTree(t, root, false)

		require.NoError(t, NewDeleter([]string{root}, opts...).Delete(tree, child(t, tree, "parent"), ModeRemove))

		assert.NoDirExists(t, filepath.Join(root, "parent"))
		assert.False(t, hasChild(tree, "parent"))
	}
}
