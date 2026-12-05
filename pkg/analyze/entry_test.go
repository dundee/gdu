package analyze

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type stubDirEntry struct {
	name     string
	info     os.FileInfo
	err      error
	infoHits int
}

func (e *stubDirEntry) Name() string { return e.name }
func (e *stubDirEntry) IsDir() bool  { return false }
func (e *stubDirEntry) Type() fs.FileMode {
	if e.info != nil {
		return e.info.Mode().Type()
	}
	return 0
}

func (e *stubDirEntry) Info() (os.FileInfo, error) {
	e.infoHits++
	return e.info, e.err
}

func TestBeginCachesFilteringFiles(t *testing.T) {
	var a BaseAnalyzer
	a.Init()

	plain := a.begin(context.Background(), Options{})
	assert.False(t, plain.filteringFiles())

	for _, tc := range []struct {
		name string
		opts Options
	}{
		{"ignore file", Options{IgnoreFile: func(string) bool { return false }}},
		{"time filter", Options{TimeFilter: func(time.Time) bool { return true }}},
		{"min size", Options{MinSize: 1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := a.begin(context.Background(), tc.opts)
			assert.True(t, s.filteringFiles())
			// Mutating opts afterwards does not change the cached scan flag.
			s.opts = Options{}
			assert.True(t, s.filteringFiles())
		})
	}
}

func TestResolveFileFastPathAndFilters(t *testing.T) {
	root := t.TempDir()
	filePath := filepath.Join(root, "sample.txt")
	require.NoError(t, os.WriteFile(filePath, []byte("hello"), 0o600))
	info, err := os.Stat(filePath)
	require.NoError(t, err)

	var a BaseAnalyzer
	a.Init()

	t.Run("no filters includes entry and propagates stat errors", func(t *testing.T) {
		s := a.begin(context.Background(), Options{})

		entry, ok, err := s.resolveFile(root, &stubDirEntry{name: "sample.txt", info: info}, resolveOptions{})
		require.NoError(t, err)
		assert.True(t, ok)
		assert.Equal(t, "sample.txt", entry.name)

		statErr := errors.New("stat failed")
		_, ok, err = s.resolveFile(root, &stubDirEntry{name: "broken", err: statErr}, resolveOptions{})
		require.ErrorIs(t, err, statErr)
		assert.False(t, ok)
	})

	t.Run("ignore file skips Info lookup", func(t *testing.T) {
		s := a.begin(context.Background(), Options{
			IgnoreFile: func(name string) bool { return name == "ignored.txt" },
		})
		d := &stubDirEntry{name: "ignored.txt", err: errors.New("should not stat")}

		_, ok, err := s.resolveFile(root, d, resolveOptions{})
		require.NoError(t, err)
		assert.False(t, ok)
		assert.Equal(t, 0, d.infoHits)
	})

	t.Run("time and min size filters exclude non-matching entries", func(t *testing.T) {
		s := a.begin(context.Background(), Options{
			TimeFilter: func(mtime time.Time) bool { return mtime.After(info.ModTime()) },
		})
		_, ok, err := s.resolveFile(root, &stubDirEntry{name: "sample.txt", info: info}, resolveOptions{})
		require.NoError(t, err)
		assert.False(t, ok)

		s = a.begin(context.Background(), Options{MinSize: info.Size() + 1})
		_, ok, err = s.resolveFile(root, &stubDirEntry{name: "sample.txt", info: info}, resolveOptions{})
		require.NoError(t, err)
		assert.False(t, ok)
	})
}
