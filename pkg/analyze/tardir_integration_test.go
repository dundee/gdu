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

// ---------------------------------------------------------------------------
// Integration: SequentialAnalyzer with tar files
// ---------------------------------------------------------------------------

func TestSequentialAnalyzerWithTarFile(t *testing.T) {
	tmpDir := t.TempDir()
	createTestTarFile(t, filepath.Join(tmpDir, "test.tar"))

	a := CreateSeqAnalyzer()

	result := a.AnalyzeDir(context.Background(), tmpDir, Options{
		IgnoreFile:      func(string) bool { return false },
		ArchiveBrowsing: true,
	})

	require.NotNil(t, result)

	var tarItem fs.Item
	for f := range result.GetFiles(fs.SortByName, fs.SortAsc) {
		if f.GetName() == "test.tar" {
			tarItem = f
			break
		}
	}
	require.NotNil(t, tarItem, "should find test.tar as a browsable directory")
	assert.True(t, tarItem.IsDir())
	assert.Equal(t, "TarDirectory", tarItem.GetType())

	count := 0
	for range tarItem.GetFiles(fs.SortByName, fs.SortAsc) {
		count++
	}
	assert.Greater(t, count, 0, "tar archive should contain browsable content")
}

func TestSequentialAnalyzerWithTarGzFile(t *testing.T) {
	tmpDir := t.TempDir()
	createTestTarGzFile(t, filepath.Join(tmpDir, "test.tar.gz"))

	a := CreateSeqAnalyzer()

	result := a.AnalyzeDir(context.Background(), tmpDir, Options{
		IgnoreFile:      func(string) bool { return false },
		ArchiveBrowsing: true,
	})

	require.NotNil(t, result)

	var tarItem fs.Item
	for f := range result.GetFiles(fs.SortByName, fs.SortAsc) {
		if f.GetName() == "test.tar.gz" {
			tarItem = f
			break
		}
	}
	require.NotNil(t, tarItem, "should find test.tar.gz as a browsable directory")
	assert.True(t, tarItem.IsDir())
}

// ---------------------------------------------------------------------------
// Integration: ParallelAnalyzer with tar files
// ---------------------------------------------------------------------------

func TestParallelAnalyzerWithTarFile(t *testing.T) {
	tmpDir := t.TempDir()
	createTestTarFile(t, filepath.Join(tmpDir, "archive.tar"))

	a := CreateAnalyzer()

	result := a.AnalyzeDir(context.Background(), tmpDir, Options{
		IgnoreFile:      func(string) bool { return false },
		ArchiveBrowsing: true,
	})

	require.NotNil(t, result)

	var tarItem fs.Item
	for f := range result.GetFiles(fs.SortByName, fs.SortAsc) {
		if f.GetName() == "archive.tar" {
			tarItem = f
			break
		}
	}
	require.NotNil(t, tarItem, "should find archive.tar")
	assert.True(t, tarItem.IsDir())
	assert.Equal(t, "TarDirectory", tarItem.GetType())
}

func TestParallelAnalyzerWithTarXzFile(t *testing.T) {
	tmpDir := t.TempDir()
	createTestTarXzFile(t, filepath.Join(tmpDir, "archive.tar.xz"))

	a := CreateAnalyzer()

	result := a.AnalyzeDir(context.Background(), tmpDir, Options{
		IgnoreFile:      func(string) bool { return false },
		ArchiveBrowsing: true,
	})

	require.NotNil(t, result)

	var tarItem fs.Item
	for f := range result.GetFiles(fs.SortByName, fs.SortAsc) {
		if f.GetName() == "archive.tar.xz" {
			tarItem = f
			break
		}
	}
	require.NotNil(t, tarItem, "should find archive.tar.xz")
	assert.True(t, tarItem.IsDir())
}

// ---------------------------------------------------------------------------
// Error handling: non-existent / corrupt archive
// ---------------------------------------------------------------------------

func TestProcessTarFileNotFound(t *testing.T) {
	_, err := processTarFile("/no/such/file.tar", nil)
	assert.Error(t, err)
}

func TestProcessTarFileCorrupt(t *testing.T) {
	tmpDir := t.TempDir()
	p := filepath.Join(tmpDir, "bad.tar")
	require.NoError(t, os.WriteFile(p, []byte("not a tar file at all"), 0o600))

	info, err := os.Stat(p)
	require.NoError(t, err)

	// A corrupt plain-tar should still open (it's a file), but Next() will fail.
	// processTarFile should propagate the error.
	_, err = processTarFile(p, info)
	assert.Error(t, err)
}

func TestProcessTarGzFileCorrupt(t *testing.T) {
	tmpDir := t.TempDir()
	p := filepath.Join(tmpDir, "bad.tar.gz")
	require.NoError(t, os.WriteFile(p, []byte("not gzip"), 0o600))

	info, err := os.Stat(p)
	require.NoError(t, err)

	_, err = processTarFile(p, info)
	assert.Error(t, err)
}

func TestProcessTarXzFileCorrupt(t *testing.T) {
	tmpDir := t.TempDir()
	p := filepath.Join(tmpDir, "bad.tar.xz")
	require.NoError(t, os.WriteFile(p, []byte("not xz"), 0o600))

	info, err := os.Stat(p)
	require.NoError(t, err)

	_, err = processTarFile(p, info)
	assert.Error(t, err)
}

// ---------------------------------------------------------------------------
// Archive browsing disabled – tar file treated as regular file
// ---------------------------------------------------------------------------

func TestAnalyzerTarBrowsingDisabled(t *testing.T) {
	tmpDir := t.TempDir()
	createTestTarFile(t, filepath.Join(tmpDir, "archive.tar"))

	a := CreateSeqAnalyzer()
	// archiveBrowsing is false by default

	result := a.AnalyzeDir(context.Background(), tmpDir, Options{IgnoreFile: func(string) bool { return false }})

	require.NotNil(t, result)

	var tarItem fs.Item
	for f := range result.GetFiles(fs.SortByName, fs.SortAsc) {
		if f.GetName() == "archive.tar" {
			tarItem = f
			break
		}
	}
	require.NotNil(t, tarItem)
	assert.False(t, tarItem.IsDir(), "when browsing disabled, tar is a plain file")
}
