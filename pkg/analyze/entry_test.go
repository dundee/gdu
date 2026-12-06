package analyze

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// infoDirEntry is a directory entry whose Info is known, so a test or
// benchmark resolves it without reading the directory.
type infoDirEntry struct{ info os.FileInfo }

func (e infoDirEntry) Name() string               { return e.info.Name() }
func (e infoDirEntry) IsDir() bool                { return e.info.IsDir() }
func (e infoDirEntry) Type() fs.FileMode          { return e.info.Mode().Type() }
func (e infoDirEntry) Info() (os.FileInfo, error) { return e.info, nil }

func newInfoDirEntry(t testing.TB, size int) (dirPath string, d infoDirEntry) {
	t.Helper()
	dirPath = t.TempDir()
	path := filepath.Join(dirPath, "file.txt")
	require.NoError(t, os.WriteFile(path, make([]byte, size), 0o600))
	info, err := os.Lstat(path)
	require.NoError(t, err)
	return dirPath, infoDirEntry{info: info}
}

func TestResolveFileFilters(t *testing.T) {
	dirPath, d := newInfoDirEntry(t, 10)
	future := d.info.ModTime().Add(time.Hour)

	for _, tc := range []struct {
		name     string
		opts     Options
		included bool
	}{
		{"no filter", Options{}, true},
		{"name kept", Options{IgnoreFile: func(string) bool { return false }}, true},
		{"name ignored", Options{IgnoreFile: func(name string) bool { return name == "file.txt" }}, false},
		{"mtime kept", Options{TimeFilter: func(time.Time) bool { return true }}, true},
		{"mtime excluded", Options{TimeFilter: func(m time.Time) bool { return m.After(future) }}, false},
		{"size kept", Options{MinSize: 10}, true},
		{"size excluded", Options{MinSize: 11}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var a BaseAnalyzer
			s := a.begin(context.Background(), tc.opts)

			entry, ok, err := s.resolveFile(dirPath, d, resolveOptions{})
			require.NoError(t, err)
			assert.Equal(t, tc.included, ok)
			if tc.included {
				assert.Equal(t, "file.txt", entry.name)
				assert.Equal(t, int64(10), entry.info.Size())
			}
		})
	}
}

func BenchmarkResolveFile(b *testing.B) {
	dirPath, d := newInfoDirEntry(b, 10)
	for _, bc := range []struct {
		name string
		opts Options
	}{
		{"NoFilter", Options{}},
		{"IgnoreFile", Options{IgnoreFile: func(string) bool { return false }}},
	} {
		b.Run(bc.name, func(b *testing.B) {
			var a BaseAnalyzer
			s := a.begin(context.Background(), bc.opts)
			b.ReportAllocs()
			for b.Loop() {
				if _, ok, err := s.resolveFile(dirPath, d, resolveOptions{}); !ok || err != nil {
					b.Fatal("file not resolved")
				}
			}
		})
	}
}
