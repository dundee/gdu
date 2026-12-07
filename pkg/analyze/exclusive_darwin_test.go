//go:build darwin

package analyze

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/dundee/gdu/v6/pkg/fs"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"
)

// exclusiveTestDir is the test's temporary directory, which is on the system
// volume's APFS on any current Mac; the tests that need clones skip elsewhere.
func exclusiveTestDir(t *testing.T) string {
	t.Helper()
	return t.TempDir()
}

func writeSynced(t *testing.T, path string, data []byte) {
	t.Helper()
	f, err := os.Create(path)
	require.NoError(t, err)
	_, err = f.Write(data)
	require.NoError(t, err)
	require.NoError(t, f.Sync())
	require.NoError(t, f.Close())
}

func allocated(t *testing.T, path string) int64 {
	t.Helper()
	info, err := os.Lstat(path)
	require.NoError(t, err)
	return info.Sys().(*syscall.Stat_t).Blocks * 512
}

// requireSharedUsage skips the test unless the file at path is measured to
// share some of its blocks, which a filesystem that does not report private
// size never does.
func requireSharedUsage(t *testing.T, path string) {
	t.Helper()
	info, err := os.Lstat(path)
	require.NoError(t, err)
	if _, shared := MeasureSharedUsage(path, info, allocated(t, path)); shared == 0 {
		t.Skip("the filesystem does not report private size")
	}
}

// makeClone writes src and clones it to dst with clonefile(2), skipping the
// test where the filesystem cannot clone.
func makeClone(t *testing.T, dir string, size int) (src, dst string) {
	t.Helper()
	src = filepath.Join(dir, "src")
	dst = filepath.Join(dir, "dst")
	data := make([]byte, size)
	for i := range data {
		data[i] = byte(i%251) + 1
	}
	writeSynced(t, src, data)
	err := unix.Clonefile(src, dst, 0)
	if errors.Is(err, unix.ENOTSUP) {
		t.Skipf("clonefile is not supported here: %v", err)
	}
	require.NoError(t, err)
	return src, dst
}
func TestEveryAnalyzerReportsExclusiveSizeOfClones(t *testing.T) {
	analyzers := append(parityAnalyzers(),
		parityAnalyzer{name: "parallel", analyzer: func(*testing.T) Analyzer { return CreateAnalyzer() }},
		parityAnalyzer{name: "top-dir", analyzer: func(*testing.T) Analyzer { return CreateTopDirAnalyzer() }},
	)
	const size = 1 << 20
	for _, tc := range analyzers {
		t.Run(tc.name, func(t *testing.T) {
			dir := exclusiveTestDir(t)
			src, _ := makeClone(t, dir, size)
			requireSharedUsage(t, src)

			scan := func(exclusive bool) fs.Item {
				a := tc.analyzer(t)
				root := a.AnalyzeDir(context.Background(), dir, Options{ExclusiveSize: exclusive})
				root.UpdateStats(false)
				return root
			}
			normal := scan(false).GetUsage() - dirOwnUsage(dir)
			root := scan(true)
			exclusive := root.GetUsage() - dirOwnUsage(dir)

			assert.GreaterOrEqual(t, normal, int64(2*size), "block usage counts the clone per file")
			assert.Equal(t, int64(0), exclusive, "everything is shared")
			if tc.name == "top-dir" {
				return // keeps no shared bytes, it is never exported
			}
			for child := range root.GetFiles(fs.SortByName, fs.SortAsc) {
				if file, ok := child.(*File); ok {
					assert.GreaterOrEqual(t, file.GetSharedUsage(), int64(size), "shared bytes of %s", child.GetName())
				}
			}
		})
	}
}
