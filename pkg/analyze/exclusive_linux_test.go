//go:build linux

package analyze

import (
	"context"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/dundee/gdu/v6/pkg/fs"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"
)

// exclusiveTestDir creates a scratch directory next to the sources, so that
// the tests run on the filesystem of the checkout rather than on a tmpfs
// /tmp, which has neither FIEMAP nor reflinks. A read-only checkout falls back
// to the temporary directory.
func exclusiveTestDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp(".", "exclusive_test_")
	if err != nil {
		return t.TempDir()
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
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
	info, err := os.Stat(path)
	require.NoError(t, err)
	return info.Sys().(*syscall.Stat_t).Blocks * 512
}

// exclusiveUsage returns the bytes MeasureSharedUsage counts as the file's
// own: its st_blocks usage where the filesystem cannot report extents.
func exclusiveUsage(t *testing.T, path string) int64 {
	t.Helper()
	info, err := os.Stat(path)
	require.NoError(t, err)
	n, _ := MeasureSharedUsage(path, info, allocated(t, path))
	return n
}

// makeClone creates src with data and dst as a reflink of it. It skips the
// test when the filesystem cannot clone.
func makeClone(t *testing.T, dir string, size int) (src, dst string) {
	t.Helper()
	src = filepath.Join(dir, "src")
	dst = filepath.Join(dir, "dst")
	data := make([]byte, size)
	for i := range data {
		data[i] = byte(i%251) + 1
	}
	writeSynced(t, src, data)

	s, err := os.Open(src)
	require.NoError(t, err)
	defer s.Close()
	d, err := os.Create(dst)
	require.NoError(t, err)
	defer d.Close()

	if err = unix.IoctlFileClone(int(d.Fd()), int(s.Fd())); err != nil {
		t.Skipf("FICLONE is not supported on this filesystem: %v", err)
	}
	require.NoError(t, d.Sync())
	return src, dst
}

func TestAnalyzersRecordSharedUsage(t *testing.T) {
	dir := exclusiveTestDir(t)
	const size = 1 << 20
	makeClone(t, dir, size)
	if exclusiveUsage(t, filepath.Join(dir, "src")) != 0 {
		t.Skip("filesystem does not report shared extents")
	}
	ignoreDir := func(_, _ string) bool { return false }
	ignoreFile := func(_ string) bool { return false }

	scanners := map[string]func(exclusive bool) Node{
		"sequential": func(exclusive bool) Node {
			a := CreateSeqAnalyzer()
			r := a.AnalyzeDir(context.Background(), dir, Options{
				IgnoreDir:     ignoreDir,
				IgnoreFile:    ignoreFile,
				ExclusiveSize: exclusive,
			})
			return r
		},
		"parallel": func(exclusive bool) Node {
			a := CreateAnalyzer()
			r := a.AnalyzeDir(context.Background(), dir, Options{
				IgnoreDir:     ignoreDir,
				IgnoreFile:    ignoreFile,
				ExclusiveSize: exclusive,
			})
			return r
		},
	}
	for name, scan := range scanners {
		t.Run(name, func(t *testing.T) {
			for _, exclusive := range []bool{false, true} {
				root := scan(exclusive)
				for f := range root.GetFiles(fs.SortByName, fs.SortAsc) {
					file, ok := f.(*File)
					require.True(t, ok)
					if exclusive {
						assert.Equal(t, int64(size), file.GetSharedUsage(), f.GetName())
					} else {
						assert.Equal(t, int64(0), file.GetSharedUsage(), "only measured with exclusive size")
					}
				}
			}
		})
	}
}

func TestHardLinksCountedOnce(t *testing.T) {
	dir := exclusiveTestDir(t)
	a := filepath.Join(dir, "a")
	writeSynced(t, a, make([]byte, 1<<20))
	require.NoError(t, os.Link(a, filepath.Join(dir, "b")))

	analyzer := CreateSeqAnalyzer()
	root := analyzer.AnalyzeDir(context.Background(), dir, Options{
		IgnoreFile:    func(_ string) bool { return false },
		ExclusiveSize: true,
	})
	root.UpdateStats(false)

	// same figure as the plain analyzer, which counts a hard link once
	plain := CreateSeqAnalyzer()
	plainRoot := plain.AnalyzeDir(context.Background(), dir, Options{IgnoreFile: func(_ string) bool { return false }})
	plainRoot.UpdateStats(false)

	assert.Equal(t, plainRoot.GetUsage(), root.GetUsage())
	assert.Equal(t, allocated(t, a)+dirOwnUsage(dir), root.GetUsage())
}

func TestAnalyzersMeasureHardLinkedFileOnce(t *testing.T) {
	ignoreDir := func(_, _ string) bool { return false }
	ignoreFile := func(_ string) bool { return false }

	scanners := map[string]func(dir string) Node{
		"top-dir": func(dir string) Node {
			a := CreateTopDirAnalyzer()
			r := a.AnalyzeDir(context.Background(), dir, Options{
				IgnoreDir:     ignoreDir,
				IgnoreFile:    ignoreFile,
				ExclusiveSize: true,
			})
			return r
		},
		"sqlite": func(dir string) Node {
			a, err := createSqliteAnalyzer(filepath.Join(t.TempDir(), "test.db"))
			require.NoError(t, err)
			t.Cleanup(func() { _ = a.storage.Close() })
			r := a.AnalyzeDir(context.Background(), dir, Options{
				IgnoreDir:     ignoreDir,
				IgnoreFile:    ignoreFile,
				ExclusiveSize: true,
			})
			return r
		},
	}
	for name, scan := range scanners {
		t.Run(name, func(t *testing.T) {
			dir := exclusiveTestDir(t)
			// below the top level, where the top-dir analyzer skips links
			sub := filepath.Join(dir, "sub")
			require.NoError(t, os.Mkdir(sub, 0o755))
			writeSynced(t, filepath.Join(sub, "a"), make([]byte, 8192))
			require.NoError(t, os.Link(filepath.Join(sub, "a"), filepath.Join(sub, "b")))
			meter := fakeSharedUsage(t, 4096, 0)

			root := scan(dir)
			root.UpdateStats(false)

			assert.Equal(t, int32(1), meter.calls.Load(), "the second link is not measured")
			assert.Equal(t, int64(4096), root.GetUsage()-dirOwnUsage(dir)-dirOwnUsage(sub))
		})
	}
}

func TestAnalyzersReportExclusiveSize(t *testing.T) {
	dir := exclusiveTestDir(t)
	const size = 1 << 20
	makeClone(t, dir, size)
	if exclusiveUsage(t, filepath.Join(dir, "src")) != 0 {
		t.Skip("filesystem does not report shared extents")
	}

	ignoreDir := func(_, _ string) bool { return false }
	ignoreFile := func(_ string) bool { return false }

	run := func(name string, exclusive bool, scan func() Node) int64 {
		t.Helper()
		root := scan()
		root.UpdateStats(false)
		var usage int64
		for f := range root.GetFiles(fs.SortByName, fs.SortAsc) {
			usage += f.GetUsage()
		}
		t.Logf("%s exclusive=%v usage=%d", name, exclusive, usage)
		return usage
	}

	scanners := map[string]func(exclusive bool) Node{
		"sequential": func(exclusive bool) Node {
			a := CreateSeqAnalyzer()
			r := a.AnalyzeDir(context.Background(), dir, Options{
				IgnoreDir:     ignoreDir,
				IgnoreFile:    ignoreFile,
				ExclusiveSize: exclusive,
			})
			return r
		},
		"parallel": func(exclusive bool) Node {
			a := CreateAnalyzer()
			r := a.AnalyzeDir(context.Background(), dir, Options{
				IgnoreDir:     ignoreDir,
				IgnoreFile:    ignoreFile,
				ExclusiveSize: exclusive,
			})
			return r
		},
		"top-dir": func(exclusive bool) Node {
			a := CreateTopDirAnalyzer()
			r := a.AnalyzeDir(context.Background(), dir, Options{
				IgnoreDir:     ignoreDir,
				IgnoreFile:    ignoreFile,
				ExclusiveSize: exclusive,
			})
			return r
		},
		"sqlite": func(exclusive bool) Node {
			a, err := createSqliteAnalyzer(filepath.Join(t.TempDir(), "test.db"))
			require.NoError(t, err)
			t.Cleanup(func() { _ = a.storage.Close() })
			r := a.AnalyzeDir(context.Background(), dir, Options{
				IgnoreDir:     ignoreDir,
				IgnoreFile:    ignoreFile,
				ExclusiveSize: exclusive,
			})
			return r
		},
	}
	for name, scan := range scanners {
		t.Run(name, func(t *testing.T) {
			normal := run(name, false, func() Node { return scan(false) })
			exclusive := run(name, true, func() Node { return scan(true) })
			assert.GreaterOrEqual(t, normal, int64(2*size), "block usage counts shared data per file")
			assert.Equal(t, int64(0), exclusive, "everything is shared")
		})
	}
}
