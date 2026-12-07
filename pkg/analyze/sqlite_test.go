//go:build darwin || (freebsd && (386 || amd64 || arm || arm64)) || (linux && (386 || amd64 || arm || arm64 || loong64 || ppc64le || riscv64 || s390x)) || (netbsd && amd64) || (openbsd && (amd64 || arm64)) || (windows && (386 || amd64 || arm64))

package analyze

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/dundee/gdu/v6/internal/testdir"
	"github.com/dundee/gdu/v6/pkg/fs"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCreateSqliteAnalyzer(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test.db")
	analyzer, err := createSqliteAnalyzer(dbPath)
	assert.NoError(t, err)
	assert.NotNil(t, analyzer)
	defer analyzer.storage.Close()
}

func TestSqliteAnalyzerGetProgress(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test.db")
	analyzer, err := createSqliteAnalyzer(dbPath)
	assert.NoError(t, err)
	defer analyzer.storage.Close()

	progress := analyzer.GetProgress()
	assert.Equal(t, int64(0), progress.ItemCount)
}

func TestSqliteAnalyzerArchiveBrowsing(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	// Create a zip file
	err := runInBash("zip -r test_dir/test.zip test_dir/nested")
	if err != nil {
		t.Skip("zip command not available")
	}

	dbPath := filepath.Join(t.TempDir(), "test.db")
	analyzer, err := createSqliteAnalyzer(dbPath)
	assert.NoError(t, err)
	defer analyzer.storage.Close()

	dir := analyzer.AnalyzeDir(context.Background(), "test_dir", Options{
		IgnoreFile:      func(_ string) bool { return false },
		ArchiveBrowsing: true,
	}).(*SqliteItem)

	// Find the zip file in the results
	files := slices.Collect(dir.GetFiles(fs.SortByName, fs.SortAsc))
	var zipItem *SqliteItem
	for _, f := range files {
		if f.GetName() == "test.zip" {
			zipItem = f.(*SqliteItem)
			break
		}
	}

	assert.NotNil(t, zipItem)
	assert.True(t, zipItem.IsDir()) // It should be treated as a directory

	// Check zip contents
	zipFiles := slices.Collect(zipItem.GetFiles(fs.SortByName, fs.SortAsc))
	assert.NotEmpty(t, zipFiles)
}

func runInBash(cmd string) error {
	const shell = "/bin/bash"
	return exec.Command(shell, "-c", cmd).Run()
}

func TestSqliteAnalyzerAnalyzeDir(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	dbPath := filepath.Join(t.TempDir(), "test.db")
	analyzer, err := createSqliteAnalyzer(dbPath)
	assert.NoError(t, err)
	defer analyzer.storage.Close()

	dir := analyzer.AnalyzeDir(context.Background(), "test_dir", Options{
		IgnoreFile: func(_ string) bool { return false },
	}).(*SqliteItem)

	// Test dir info
	assert.Equal(t, "test_dir", dir.GetName())
	assert.True(t, dir.IsDir())
	assert.Equal(t, int64(5), dir.GetItemCount())
	// Size is the sum of the file sizes; gdu does not charge a directory for
	// its own block. Must match the parallel analyzer (see dir_test.go).
	assert.Equal(t, int64(7), dir.GetSize())

	// Test dir tree
	files := slices.Collect(dir.GetFiles(fs.SortByName, fs.SortAsc))
	assert.Equal(t, 1, len(files))
	assert.Equal(t, "nested", files[0].GetName())

	nested := files[0].(*SqliteItem)
	nestedFiles := slices.Collect(nested.GetFiles(fs.SortByName, fs.SortAsc))
	assert.Equal(t, 2, len(nestedFiles))
	assert.Equal(t, "file2", nestedFiles[0].GetName())
	assert.Equal(t, "subnested", nestedFiles[1].GetName())

	// Test file
	assert.Equal(t, int64(2), nestedFiles[0].GetSize())

	subnested := nestedFiles[1].(*SqliteItem)
	subnestedFiles := slices.Collect(subnested.GetFiles(fs.SortByName, fs.SortAsc))
	assert.Equal(t, "file", subnestedFiles[0].GetName())
	assert.Equal(t, int64(5), subnestedFiles[0].GetSize())
}

func TestSqliteAnalyzerPropagatesChildPermissionError(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("chmod does not make directories unreadable on Windows")
	}

	rootPath := t.TempDir()
	outerPath := filepath.Join(rootPath, "outer")
	restrictedPath := filepath.Join(outerPath, "data")

	err := os.MkdirAll(restrictedPath, 0o755)
	assert.NoError(t, err)
	err = os.WriteFile(filepath.Join(restrictedPath, "file.txt"), []byte("x"), 0o600)
	assert.NoError(t, err)

	err = os.Chmod(restrictedPath, 0)
	assert.NoError(t, err)
	defer os.Chmod(restrictedPath, 0o700)

	if _, err := os.ReadDir(restrictedPath); err == nil {
		t.Skip("test user can still read chmod 000 directory")
	}

	dbPath := filepath.Join(t.TempDir(), "test.db")
	analyzer, err := createSqliteAnalyzer(dbPath)
	assert.NoError(t, err)
	defer analyzer.storage.Close()

	dir := analyzer.AnalyzeDir(context.Background(), rootPath, Options{
		IgnoreFile: func(_ string) bool { return false },
	}).(*SqliteItem)

	files := slices.Collect(dir.GetFiles(fs.SortByName, fs.SortAsc))
	assert.Len(t, files, 1)
	outer := files[0].(*SqliteItem)
	assert.Equal(t, "outer", outer.GetName())
	assert.Equal(t, '.', outer.GetFlag())

	children := slices.Collect(outer.GetFiles(fs.SortByName, fs.SortAsc))
	assert.Len(t, children, 1)
	assert.Equal(t, "data", children[0].GetName())
	assert.Equal(t, '!', children[0].GetFlag())
}

func TestSqliteAnalyzerIgnoreDir(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	dbPath := filepath.Join(t.TempDir(), "test.db")
	analyzer, err := createSqliteAnalyzer(dbPath)
	assert.NoError(t, err)
	defer analyzer.storage.Close()

	dir := analyzer.AnalyzeDir(context.Background(), "test_dir", Options{
		IgnoreDir:  func(_, _ string) bool { return true },
		IgnoreFile: func(_ string) bool { return false },
	}).(*SqliteItem)

	assert.Equal(t, "test_dir", dir.GetName())
	assert.Equal(t, int64(1), dir.GetItemCount())
}

func TestSqliteAnalyzerIgnoreFileType(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	dbPath := filepath.Join(t.TempDir(), "test.db")
	analyzer, err := createSqliteAnalyzer(dbPath)
	assert.NoError(t, err)
	defer analyzer.storage.Close()

	// Ignore all files
	dir := analyzer.AnalyzeDir(context.Background(), "test_dir", Options{
		IgnoreFile: func(_ string) bool { return true },
	}).(*SqliteItem)

	// Every file was filtered out, so the whole tree is nothing but empty
	// directories and collapses to a single item, exactly as
	// Dir.UpdateStatsWithFileFiltering does (see resolveDirStats). The
	// directories still cost the blocks they occupy.
	assert.Equal(t, "test_dir", dir.GetName())
	assert.Equal(t, int64(1), dir.GetItemCount())
	assert.Equal(t, testDirDirsUsage(t), dir.GetUsage())
}

// testDirDirsUsage returns the disk usage of the directories created by
// testdir.CreateTestDir, excluding the files in them.
func testDirDirsUsage(t *testing.T) int64 {
	t.Helper()
	return usageOf(t, "test_dir") + usageOf(t, "test_dir/nested") +
		usageOf(t, "test_dir/nested/subnested")
}

func TestSqliteAnalyzerHardlinks(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	// Create hard link
	err := os.Link("test_dir/nested/file2", "test_dir/nested/file3")
	assert.NoError(t, err)

	dbPath := filepath.Join(t.TempDir(), "test.db")
	analyzer, err := createSqliteAnalyzer(dbPath)
	assert.NoError(t, err)
	defer analyzer.storage.Close()

	dir := analyzer.AnalyzeDir(context.Background(), "test_dir", Options{
		IgnoreFile: func(_ string) bool { return false },
	}).(*SqliteItem)

	// file2 and file3 are counted just once for size but twice for item count
	assert.Equal(t, int64(7), dir.GetSize())
	assert.Equal(t, int64(6), dir.GetItemCount())

	// Check hard link flag
	nested := slices.Collect(dir.GetFiles(fs.SortByName, fs.SortAsc))[0].(*SqliteItem)
	nestedFiles := slices.Collect(nested.GetFiles(fs.SortByName, fs.SortAsc))

	var file3 *SqliteItem
	for _, f := range nestedFiles {
		if f.GetName() == "file3" {
			file3 = f.(*SqliteItem)
			break
		}
	}
	assert.NotNil(t, file3)
	assert.Equal(t, 'H', file3.GetFlag())
}

func TestSqliteAnalyzerSymlink(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	// Create symlink
	err := os.Symlink("test_dir/nested/file2", "test_dir/nested/file3")
	assert.NoError(t, err)

	dbPath := filepath.Join(t.TempDir(), "test.db")
	analyzer, err := createSqliteAnalyzer(dbPath)
	assert.NoError(t, err)
	defer analyzer.storage.Close()

	dir := analyzer.AnalyzeDir(context.Background(), "test_dir", Options{
		IgnoreFile: func(_ string) bool { return false },
	}).(*SqliteItem)

	// Check symlink flag
	nested := slices.Collect(dir.GetFiles(fs.SortByName, fs.SortAsc))[0].(*SqliteItem)
	nestedFiles := slices.Collect(nested.GetFiles(fs.SortByName, fs.SortAsc))

	var file3 *SqliteItem
	for _, f := range nestedFiles {
		if f.GetName() == "file3" {
			file3 = f.(*SqliteItem)
			break
		}
	}
	assert.NotNil(t, file3)
	assert.Equal(t, '@', file3.GetFlag())
}

func TestSqliteAnalyzerFollowSymlink(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	// Create symlink to file2
	err := os.Symlink("./file2", "test_dir/nested/file3")
	assert.NoError(t, err)

	dbPath := filepath.Join(t.TempDir(), "test.db")
	analyzer, err := createSqliteAnalyzer(dbPath)
	assert.NoError(t, err)
	defer analyzer.storage.Close()

	dir := analyzer.AnalyzeDir(context.Background(), "test_dir", Options{
		IgnoreFile:     func(_ string) bool { return false },
		FollowSymlinks: true,
	}).(*SqliteItem)

	// With followSymlinks, file3 should have same size as file2
	nested := slices.Collect(dir.GetFiles(fs.SortByName, fs.SortAsc))[0].(*SqliteItem)
	nestedFiles := slices.Collect(nested.GetFiles(fs.SortByName, fs.SortAsc))

	var file3 *SqliteItem
	for _, f := range nestedFiles {
		if f.GetName() == "file3" {
			file3 = f.(*SqliteItem)
			break
		}
	}
	assert.NotNil(t, file3)
	assert.Equal(t, int64(2), file3.GetSize())
	assert.Equal(t, ' ', file3.GetFlag()) // Not a symlink flag when followed
}

func TestSqliteAnalyzerTimeFilter(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	dbPath := filepath.Join(t.TempDir(), "test.db")
	analyzer, err := createSqliteAnalyzer(dbPath)
	assert.NoError(t, err)
	defer analyzer.storage.Close()

	// Filter out all files (mtime filter that always returns false)

	dir := analyzer.AnalyzeDir(context.Background(), "test_dir", Options{
		IgnoreFile: func(_ string) bool { return false },
		TimeFilter: func(mtime time.Time) bool { return false },
	}).(*SqliteItem)

	// As above: nothing survives the filter, so the tree collapses to one item.
	assert.Equal(t, int64(1), dir.GetItemCount())
	assert.Equal(t, testDirDirsUsage(t), dir.GetUsage())
}

func TestSqliteAnalyzerLoadFromExisting(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	dbPath := filepath.Join(t.TempDir(), "test.db")

	// First analysis
	analyzer1, err := createSqliteAnalyzer(dbPath)
	assert.NoError(t, err)

	dir1 := analyzer1.AnalyzeDir(context.Background(), "test_dir", Options{
		IgnoreFile: func(_ string) bool { return false },
	}).(*SqliteItem)

	assert.Equal(t, "test_dir", dir1.GetName())
	assert.Equal(t, int64(5), dir1.GetItemCount())

	analyzer1.storage.Close()

	// changes made since the scan are not in the stored analysis
	require.NoError(t, os.WriteFile("test_dir/nested/added", []byte("new"), 0o600))

	analyzer2, err := createSqliteAnalyzer(dbPath)
	assert.NoError(t, err)
	defer analyzer2.storage.Close()

	dir2, err := analyzer2.LoadAnalysis("test_dir")
	require.NoError(t, err)
	assert.Equal(t, "test_dir", dir2.GetName())
	assert.Equal(t, int64(5), dir2.GetItemCount())

	_, err = analyzer2.LoadAnalysis("test_dir/nested")
	assert.ErrorContains(t, err, "holds the analysis of test_dir")
}

func TestSqliteAnalyzerLoadAnalysisFromEmptyDatabase(t *testing.T) {
	analyzer, err := createSqliteAnalyzer(filepath.Join(t.TempDir(), "test.db"))
	require.NoError(t, err)
	defer analyzer.storage.Close()

	_, err = analyzer.LoadAnalysis("test_dir")

	assert.ErrorContains(t, err, "holds no analysis")
}

// A scan always walks the filesystem, even when the database already holds an
// analysis, of the same path or of another one.
func TestSqliteAnalyzerScansEvenWithStoredAnalysis(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()
	noIgnore := func(_, _ string) bool { return false }

	analyzer, err := createSqliteAnalyzer(filepath.Join(t.TempDir(), "test.db"))
	require.NoError(t, err)
	defer analyzer.storage.Close()

	analyzer.AnalyzeDir(context.Background(), "test_dir", Options{IgnoreDir: noIgnore})
	require.NoError(t, os.WriteFile("test_dir/nested/added", []byte("new"), 0o600))

	rescanned := analyzer.AnalyzeDir(context.Background(), "test_dir", Options{IgnoreDir: noIgnore})
	rescanned.UpdateStats(false)
	assert.Equal(t, int64(6), rescanned.GetItemCount())

	nested := analyzer.AnalyzeDir(context.Background(), "test_dir/nested", Options{IgnoreDir: noIgnore})
	assert.Equal(t, "nested", nested.GetName())
	assert.Equal(t, "test_dir/nested", nested.GetPath())
}

func TestSqliteAnalyzerProgress(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	dbPath := filepath.Join(t.TempDir(), "test.db")
	analyzer, err := createSqliteAnalyzer(dbPath)
	assert.NoError(t, err)
	defer analyzer.storage.Close()

	// Start analysis in goroutine
	done := make(chan struct{})
	go func() {
		defer close(done)
		analyzer.AnalyzeDir(context.Background(), "test_dir", Options{IgnoreFile: func(_ string) bool { return false }})
	}()

	// Wait for analysis to make some progress
	time.Sleep(200 * time.Millisecond)

	progress := analyzer.GetProgress()
	assert.GreaterOrEqual(t, progress.TotalUsage, int64(0))

	<-done
}

func BenchmarkSqliteAnalyzeDir(b *testing.B) {
	fin := testdir.CreateTestDir()
	defer fin()

	for b.Loop() {
		dbPath := filepath.Join(b.TempDir(), "test.db")
		analyzer, _ := createSqliteAnalyzer(dbPath)
		analyzer.AnalyzeDir(b.Context(), "test_dir", Options{IgnoreFile: func(_ string) bool { return false }})
		analyzer.storage.Close()
	}
}
