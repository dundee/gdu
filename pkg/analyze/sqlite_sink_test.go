//go:build darwin || (freebsd && (386 || amd64 || arm || arm64)) || (linux && (386 || amd64 || arm || arm64 || loong64 || ppc64le || riscv64 || s390x)) || (netbsd && amd64) || (openbsd && (amd64 || arm64)) || (windows && (386 || amd64 || arm64))

package analyze

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/dundee/gdu/v6/pkg/fs"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSqliteAnalyzerCancellationStopsArchivePersistence(t *testing.T) {
	analyzer, err := createSqliteAnalyzer(filepath.Join(t.TempDir(), "test.db"))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, analyzer.storage.Close()) })

	archive := &Dir{
		File:  &File{Name: "archive.zip"},
		Files: fs.Files{&File{Name: "must-not-be-persisted"}},
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	sink := &sqliteSink{a: analyzer, scan: &scan{ctx: ctx}}

	assert.Empty(t, sink.archiveRows(nil, archive, 1))
}

// A directory a scan leaves out, as --min-size leaves out every file below
// it, is not stored: the database holds only what the tree shows.
func TestSqliteAnalyzerStoresNoRowOfDirectoryLeftOut(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "kept"), 0o755))
	require.NoError(t, os.MkdirAll(filepath.Join(root, "small", "deeper"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "kept", "big"), make([]byte, 100), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(root, "small", "tiny"), []byte("x"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(root, "small", "deeper", "tiny"), []byte("x"), 0o644))

	analyzer, err := createSqliteAnalyzer(filepath.Join(t.TempDir(), "test.db"))
	require.NoError(t, err)
	defer analyzer.storage.Close()

	dir := analyzer.AnalyzeDir(t.Context(), root, Options{MinSize: 10})

	var names []string
	for item := range dir.GetFiles(fs.SortByName, fs.SortAsc) {
		names = append(names, item.GetName())
	}
	assert.Equal(t, []string{"kept"}, names)
	assert.Equal(t, int64(100), dir.GetSize())

	var rows int
	require.NoError(t, analyzer.storage.db.QueryRow(`SELECT COUNT(*) FROM items`).Scan(&rows))
	assert.Equal(t, 3, rows, "root, kept and kept/big")
}
