//go:build !windows && !plan9

package analyze

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/dundee/gdu/v6/pkg/fs"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// makeLateLinkTree links one/sub/data, the first link in tree order, to
// two/data, which a parallel scan usually meets first: "one" holds enough
// files to get to its subdirectory later. one/sub/data2 is a later name of the
// same file in the same directory.
func makeLateLinkTree(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for i := range 200 {
		writeSized(t, filepath.Join(root, "one", "f"+strconv.Itoa(i)), 1, zeroTime)
	}
	data := filepath.Join(root, "one", "sub", "data")
	writeSized(t, data, 100_000, zeroTime)
	require.NoError(t, os.Mkdir(filepath.Join(root, "two"), 0o755))
	require.NoError(t, os.Link(data, filepath.Join(root, "one", "sub", "data2")))
	require.NoError(t, os.Link(data, filepath.Join(root, "two", "data")))
	return root
}

var linkTrees = map[string]func(*testing.T) string{
	"late first link":         makeLateLinkTree,
	"links at several depths": makeHardLinkFixture,
}

func TestTopDirScanCountsHardLinksInTreeOrder(t *testing.T) {
	for name, makeTree := range linkTrees {
		t.Run(name, func(t *testing.T) {
			root := makeTree(t)
			want := scanWith(t, CreateAnalyzer(), root)

			dir := CreateTopDirAnalyzer().AnalyzeDir(context.Background(), root, Options{})
			dir.UpdateStats(false)

			assert.Equal(t, want["."].size, dir.GetSize())
			assert.Equal(t, want["."].usage, dir.GetUsage())
			for child := range dir.GetFiles(fs.SortByName, fs.SortAsc) {
				if child.IsDir() {
					assert.Equal(t, want[child.GetName()].size, child.GetSize(), child.GetName())
					assert.Equal(t, want[child.GetName()].usage, child.GetUsage(), child.GetName())
				}
			}
		})
	}
}

func TestSqliteScanCountsHardLinksInTreeOrder(t *testing.T) {
	for name, makeTree := range linkTrees {
		t.Run(name, func(t *testing.T) {
			root := makeTree(t)
			want := scanWith(t, CreateAnalyzer(), root)

			analyzer, err := createSqliteAnalyzer(filepath.Join(t.TempDir(), "gdu.db"))
			require.NoError(t, err)
			defer analyzer.Close()

			assert.Equal(t, want, scanWith(t, analyzer, root))

			stored, err := analyzer.LoadAnalysis(root)
			require.NoError(t, err)
			assert.Equal(t, want, collectStats(stored))
		})
	}
}

// The file's own row holds its size on the first link in tree order only.
func TestSqliteScanStoresHardLinkSizeOnFirstLink(t *testing.T) {
	root := makeLateLinkTree(t)
	analyzer, err := createSqliteAnalyzer(filepath.Join(t.TempDir(), "gdu.db"))
	require.NoError(t, err)
	defer analyzer.Close()

	dir := analyzer.AnalyzeDir(context.Background(), root, Options{})

	first := entry(t, entry(t, entry(t, dir, "one"), "sub"), "data")
	other := entry(t, entry(t, dir, "two"), "data")
	assert.Equal(t, int64(100_000), first.GetSize())
	assert.Equal(t, usageOf(t, filepath.Join(root, "two", "data")), first.GetUsage())
	assert.Zero(t, other.GetSize())
	assert.Zero(t, other.GetUsage())
	assert.Zero(t, entry(t, entry(t, entry(t, dir, "one"), "sub"), "data2").GetSize())
}
