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

// readFileEntry reads a directory holding one file of size bytes, and
// returns the directory, its reader, left open until the test ends, and the
// entry of the file.
func readFileEntry(t testing.TB, size int) (dirPath string, r *dirReader, d *dirEntry) {
	t.Helper()
	dirPath = t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dirPath, "file.txt"), make([]byte, size), 0o600))
	reader, entries, _, err := readDirectory(dirPath)
	require.NoError(t, err)
	require.Len(t, entries, 1)
	t.Cleanup(reader.close)
	return dirPath, &reader, &entries[0]
}

func TestResolveFileFilters(t *testing.T) {
	dirPath, r, d := readFileEntry(t, 10)
	info, err := os.Lstat(filepath.Join(dirPath, "file.txt"))
	require.NoError(t, err)
	future := info.ModTime().Add(time.Hour)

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

			entry, ok, err := s.resolveFile(r, dirPath, d, resolveOptions{})
			require.NoError(t, err)
			assert.Equal(t, tc.included, ok)
			if tc.included {
				assert.Equal(t, "file.txt", entry.name)
				assert.Equal(t, int64(10), entry.size)
			}
		})
	}
}

func BenchmarkResolveFile(b *testing.B) {
	dirPath, r, d := readFileEntry(b, 10)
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
				if _, ok, err := s.resolveFile(r, dirPath, d, resolveOptions{}); !ok || err != nil {
					b.Fatal("file not resolved")
				}
			}
		})
	}
}
