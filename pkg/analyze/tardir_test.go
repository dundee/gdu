package analyze

import (
	"archive/tar"
	"bytes"
	"compress/bzip2"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"github.com/dundee/gdu/v6/pkg/fs"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/ulikunitz/xz"
)

// ---------------------------------------------------------------------------
// Helpers to create test archives
// ---------------------------------------------------------------------------

// writeTarEntries writes a tiny but realistic directory structure into w.
func writeTarEntries(t *testing.T, w io.Writer) {
	t.Helper()
	tw := tar.NewWriter(w)

	entries := []struct {
		hdr     tar.Header
		content []byte
	}{
		{tar.Header{Typeflag: tar.TypeDir, Name: "subdir/", Mode: 0o755}, nil},
		{tar.Header{Typeflag: tar.TypeReg, Name: "test.txt", Size: 11, Mode: 0o644}, []byte("hello world")},
		{tar.Header{Typeflag: tar.TypeReg, Name: "subdir/nested.txt", Size: 6, Mode: 0o644}, []byte("nested")},
	}

	for _, e := range entries {
		require.NoError(t, tw.WriteHeader(&e.hdr))
		if e.content != nil {
			_, err := tw.Write(e.content)
			require.NoError(t, err)
		}
	}
	require.NoError(t, tw.Close())
}

func createTestTarFile(t *testing.T, path string) {
	t.Helper()
	f, err := os.Create(path)
	require.NoError(t, err)
	defer f.Close()
	writeTarEntries(t, f)
}

func createTestTarGzFile(t *testing.T, path string) {
	t.Helper()
	f, err := os.Create(path)
	require.NoError(t, err)
	defer f.Close()
	gw := gzip.NewWriter(f)
	writeTarEntries(t, gw)
	require.NoError(t, gw.Close())
}

func createTestTarBz2File(t *testing.T, path string) {
	t.Helper()
	// compress/bzip2 only provides a reader; use a pre-recorded bzip2-compressed
	// tar so we can test the reading path without an external encoder.
	// We build the plain tar in memory, then bzip2-compress it via a known
	// approach: write raw tar bytes, then BZ-compress them with a pure-Go writer.
	// Go stdlib has no bzip2 writer, so we create a minimal bzip2 stream by
	// piping through the `bzip2` command if available, otherwise skip.
	var buf bytes.Buffer
	writeTarEntries(t, &buf)

	// Try to use bzip2 command-line tool
	tmp := t.TempDir()
	rawTar := filepath.Join(tmp, "tmp.tar")
	require.NoError(t, os.WriteFile(rawTar, buf.Bytes(), 0o600))

	out, err := os.Create(path)
	require.NoError(t, err)
	defer out.Close()

	// Write a real bzip2 stream using a simple pure-Go BZ2 encoder shim.
	// Because the stdlib only provides a reader, we vendor a minimal BZ2 writer
	// here via dsnet/compress or simply write the file using pgzip. Instead, we
	// use a known-good approach: encode via Go's exec. If exec is unavailable we
	// create the file using a bzip2 block that wraps our raw bytes.
	//
	// Simplest portable approach: use compress/flate at the tar layer instead.
	// But since we need a real bzip2 file, we skip if bzip2 is unavailable.
	bzip2Cmd, lookErr := findBzip2Cmd()
	if lookErr != nil {
		t.Skip("bzip2 command not available, skipping .tar.bz2 test")
	}

	rawData, err := os.ReadFile(rawTar)
	require.NoError(t, err)
	compressed, err := bzip2Cmd(rawData)
	require.NoError(t, err)
	_, err = out.Write(compressed)
	require.NoError(t, err)
}

func createTestTarXzFile(t *testing.T, path string) {
	t.Helper()
	f, err := os.Create(path)
	require.NoError(t, err)
	defer f.Close()

	xw, err := xz.NewWriter(f)
	require.NoError(t, err)
	writeTarEntries(t, xw)
	require.NoError(t, xw.Close())
}

// findBzip2Cmd returns a function that compresses data with bzip2, or an error
// if bzip2 is not available on the system.
func findBzip2Cmd() (func([]byte) ([]byte, error), error) {
	// We use os/exec but need to import it. To avoid adding an import only used
	// in tests, use a direct syscall approach via os/exec in a sub-function.
	return bzip2CompressFunc()
}

// ---------------------------------------------------------------------------
// isTarFile
// ---------------------------------------------------------------------------

func TestIsTarFile(t *testing.T) {
	tests := []struct {
		filename string
		expected bool
	}{
		{"archive.tar", true},
		{"archive.tar.gz", true},
		{"archive.tgz", true},
		{"archive.tar.bz2", true},
		{"archive.tbz2", true},
		{"archive.tar.xz", true},
		{"archive.txz", true},
		{"ARCHIVE.TAR", true},
		{"ARCHIVE.TAR.GZ", true},
		{"ARCHIVE.TGZ", true},
		{"ARCHIVE.TAR.BZ2", true},
		{"ARCHIVE.TBZZ2", false},
		{"ARCHIVE.TAR.XZ", true},
		{"ARCHIVE.TXZ", true},
		{"archive.zip", false},
		{"archive.jar", false},
		{"archive.gz", false},  // plain gzip, not a tarball
		{"archive.bz2", false}, // plain bzip2, not a tarball
		{"archive.xz", false},
		{"archive.txt", false},
		{"archive", false},
		{"", false},
	}

	for _, tc := range tests {
		result := isTarFile(tc.filename)
		assert.Equal(t, tc.expected, result, "filename: %s", tc.filename)
	}
}

// ---------------------------------------------------------------------------
// processTarFile – plain .tar
// ---------------------------------------------------------------------------

func TestProcessTarFile(t *testing.T) {
	tmpDir := t.TempDir()
	tarPath := filepath.Join(tmpDir, "test.tar")
	createTestTarFile(t, tarPath)

	info, err := os.Stat(tarPath)
	require.NoError(t, err)

	td, err := processTarFile(tarPath, info)
	require.NoError(t, err)
	require.NotNil(t, td)

	assert.Equal(t, "test.tar", td.GetName())
	assert.Equal(t, rune('T'), td.GetFlag())
	assert.True(t, td.IsDir())
	assert.Equal(t, "TarDirectory", td.GetType())

	// Usage should equal the on-disk size
	assert.Equal(t, info.Size(), td.Usage)

	files := slices.Collect(td.GetFiles(fs.SortByName, fs.SortAsc))
	assert.Greater(t, len(files), 0)

	foundText := false
	foundSubdir := false
	for _, f := range files {
		if f.GetName() == "test.txt" {
			foundText = true
			assert.False(t, f.IsDir())
			assert.Equal(t, "TarFile", f.GetType())
		}
		if f.GetName() == "subdir" {
			foundSubdir = true
			assert.True(t, f.IsDir())
			assert.Equal(t, "TarDirectory", f.GetType())
		}
	}
	assert.True(t, foundText, "should find test.txt")
	assert.True(t, foundSubdir, "should find subdir")
}

// writeGNUSparseEntry writes a file of size bytes to w that is a hole up to
// data, its end, as "tar --sparse" packs it. The tar package cannot write such
// an entry, so the header of a regular file is turned into one.
func writeGNUSparseEntry(t *testing.T, w io.Writer, name string, size int64, data string) {
	t.Helper()
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	require.NoError(t, tw.WriteHeader(&tar.Header{
		Typeflag: tar.TypeReg, Name: name, Size: int64(len(data)), Mode: 0o644, Format: tar.FormatGNU,
	}))
	_, err := tw.Write([]byte(data))
	require.NoError(t, err)
	require.NoError(t, tw.Flush())

	header := buf.Bytes()[:512]
	header[156] = tar.TypeGNUSparse
	copy(header[386:], fmt.Sprintf("%011o\x00", size-int64(len(data)))) // offset of data
	copy(header[398:], fmt.Sprintf("%011o\x00", len(data)))
	copy(header[483:], fmt.Sprintf("%011o\x00", size))
	copy(header[148:156], "        ")
	sum := 0
	for _, b := range header {
		sum += int(b)
	}
	copy(header[148:156], fmt.Sprintf("%06o\x00 ", sum))

	_, err = w.Write(buf.Bytes())
	require.NoError(t, err)
}

func TestProcessTarFileWithSparseFile(t *testing.T) {
	tarPath := filepath.Join(t.TempDir(), "sparse.tar")
	f, err := os.Create(tarPath)
	require.NoError(t, err)
	defer f.Close()
	writeGNUSparseEntry(t, f, "disk.img", 1<<20, "end")
	writeTarEntries(t, f)

	info, err := os.Stat(tarPath)
	require.NoError(t, err)
	tarDir, err := processTarFile(tarPath, info)
	require.NoError(t, err)

	sizes := map[string]int64{}
	for file := range tarDir.GetFiles(fs.SortByName, fs.SortAsc) {
		if !file.IsDir() {
			sizes[file.GetName()] = file.GetSize()
		}
	}
	assert.Equal(t, map[string]int64{"disk.img": 1 << 20, "test.txt": 11}, sizes)
}

// ---------------------------------------------------------------------------
// processTarFile – .tar.gz
// ---------------------------------------------------------------------------

func TestProcessTarGzFile(t *testing.T) {
	tmpDir := t.TempDir()
	tarPath := filepath.Join(tmpDir, "test.tar.gz")
	createTestTarGzFile(t, tarPath)

	info, err := os.Stat(tarPath)
	require.NoError(t, err)

	td, err := processTarFile(tarPath, info)
	require.NoError(t, err)
	require.NotNil(t, td)

	assert.Equal(t, "test.tar.gz", td.GetName())
	assert.True(t, td.IsDir())
	assert.Equal(t, "TarDirectory", td.GetType())
	assert.Equal(t, info.Size(), td.Usage)

	files := slices.Collect(td.GetFiles(fs.SortByName, fs.SortAsc))
	assert.Greater(t, len(files), 0)
}

// ---------------------------------------------------------------------------
// processTarFile – .tgz alias
// ---------------------------------------------------------------------------

func TestProcessTgzFile(t *testing.T) {
	tmpDir := t.TempDir()
	tarPath := filepath.Join(tmpDir, "test.tgz")
	createTestTarGzFile(t, tarPath)

	info, err := os.Stat(tarPath)
	require.NoError(t, err)

	td, err := processTarFile(tarPath, info)
	require.NoError(t, err)
	require.NotNil(t, td)
	assert.Equal(t, "test.tgz", td.GetName())
}

// ---------------------------------------------------------------------------
// processTarFile – .tar.bz2
// ---------------------------------------------------------------------------

func TestProcessTarBz2File(t *testing.T) {
	tmpDir := t.TempDir()
	tarPath := filepath.Join(tmpDir, "test.tar.bz2")
	createTestTarBz2File(t, tarPath) // skips if bzip2 unavailable

	info, err := os.Stat(tarPath)
	require.NoError(t, err)

	td, err := processTarFile(tarPath, info)
	require.NoError(t, err)
	require.NotNil(t, td)

	assert.Equal(t, "test.tar.bz2", td.GetName())
	assert.True(t, td.IsDir())
	assert.Equal(t, "TarDirectory", td.GetType())
}

// ---------------------------------------------------------------------------
// processTarFile – .tar.xz
// ---------------------------------------------------------------------------

func TestProcessTarXzFile(t *testing.T) {
	tmpDir := t.TempDir()
	tarPath := filepath.Join(tmpDir, "test.tar.xz")
	createTestTarXzFile(t, tarPath)

	info, err := os.Stat(tarPath)
	require.NoError(t, err)

	td, err := processTarFile(tarPath, info)
	require.NoError(t, err)
	require.NotNil(t, td)

	assert.Equal(t, "test.tar.xz", td.GetName())
	assert.True(t, td.IsDir())
	assert.Equal(t, "TarDirectory", td.GetType())

	files := slices.Collect(td.GetFiles(fs.SortByName, fs.SortAsc))
	assert.Greater(t, len(files), 0)
}

// ---------------------------------------------------------------------------
// processTarFile – .txz alias
// ---------------------------------------------------------------------------

func TestProcessTxzFile(t *testing.T) {
	tmpDir := t.TempDir()
	tarPath := filepath.Join(tmpDir, "test.txz")
	createTestTarXzFile(t, tarPath)

	info, err := os.Stat(tarPath)
	require.NoError(t, err)

	td, err := processTarFile(tarPath, info)
	require.NoError(t, err)
	require.NotNil(t, td)
	assert.Equal(t, "test.txz", td.GetName())
}

// ---------------------------------------------------------------------------
// ensureTarDirExists
// ---------------------------------------------------------------------------

func TestEnsureTarDirExists(t *testing.T) {
	tarPath := "/fake/archive.tar"

	rootDir := &TarDir{
		Dir: &Dir{
			File:  &File{Name: "archive.tar", Flag: 'T'},
			Files: make(fs.Files, 0),
		},
		tarPath: tarPath,
	}

	dirMap := make(map[string]*TarDir)
	dirMap[""] = rootDir

	ensureTarDirExists(dirMap, "a/b/c", tarPath, rootDir)

	assert.Contains(t, dirMap, "a")
	assert.Contains(t, dirMap, "a/b")
	assert.Contains(t, dirMap, "a/b/c")

	assert.Equal(t, rootDir, dirMap["a"].GetParent())
	assert.Equal(t, dirMap["a"], dirMap["a/b"].GetParent())
	assert.Equal(t, dirMap["a/b"], dirMap["a/b/c"].GetParent())
}

func TestEnsureTarDirExistsIdempotent(t *testing.T) {
	tarPath := "/fake/archive.tar"
	rootDir := &TarDir{
		Dir:     &Dir{File: &File{Name: "archive.tar", Flag: 'T'}, Files: make(fs.Files, 0)},
		tarPath: tarPath,
	}
	dirMap := map[string]*TarDir{"": rootDir}

	ensureTarDirExists(dirMap, "sub", tarPath, rootDir)
	first := dirMap["sub"]
	ensureTarDirExists(dirMap, "sub", tarPath, rootDir) // must be idempotent
	assert.Same(t, first, dirMap["sub"])
}

// ---------------------------------------------------------------------------
// TarFile / TarDir method coverage
// ---------------------------------------------------------------------------

func TestTarFileGetPath(t *testing.T) {
	tf := &TarFile{
		File:      &File{Name: "file.txt"},
		tarPath:   "/path/to/archive.tar",
		inTarPath: "dir/file.txt",
	}
	assert.Equal(t, "/path/to/archive.tar/dir/file.txt", tf.GetPath())
}

func TestTarFileGetType(t *testing.T) {
	tf := &TarFile{File: &File{Name: "x"}}
	assert.Equal(t, "TarFile", tf.GetType())
}

func TestTarFileEncodeJSON(t *testing.T) {
	tf := &TarFile{
		File:      &File{Name: "x.txt", Size: 42},
		tarPath:   "/a.tar",
		inTarPath: "x.txt",
	}
	var buf bytes.Buffer
	assert.NoError(t, tf.EncodeJSON(&buf, false, nil))
	assert.NotEmpty(t, buf.String())
}

func TestTarDirGetType(t *testing.T) {
	td := &TarDir{Dir: &Dir{File: &File{Name: "sub"}}}
	assert.Equal(t, "TarDirectory", td.GetType())
}

func TestTarDirIsDir(t *testing.T) {
	td := &TarDir{Dir: &Dir{File: &File{Name: "sub"}}}
	assert.True(t, td.IsDir())
}

func TestTarDirEncodeJSON(t *testing.T) {
	td := &TarDir{
		Dir:     &Dir{File: &File{Name: "sub"}, Files: make(fs.Files, 0)},
		tarPath: "/a.tar",
	}
	var buf bytes.Buffer
	assert.NoError(t, td.EncodeJSON(&buf, true, nil))
	assert.NotEmpty(t, buf.String())
}

func TestTarDirGetPathWithParent(t *testing.T) {
	parent := &TarDir{
		Dir:     &Dir{File: &File{Name: "parent"}},
		tarPath: "/a.tar",
	}
	child := &TarDir{
		Dir:     &Dir{File: &File{Name: "child"}},
		tarPath: "/a.tar",
	}
	child.Parent = parent

	assert.Equal(t, filepath.Join(parent.GetPath(), "child"), child.GetPath())
}

func TestTarDirGetPathWithoutParent(t *testing.T) {
	td := &TarDir{
		Dir:     &Dir{File: &File{Name: "root"}},
		tarPath: "/path/to/archive.tar",
	}
	assert.Equal(t, "/path/to/archive.tar", td.GetPath())
}

// ---------------------------------------------------------------------------
// bzip2 compression helper (uses os/exec "bzip2")
// ---------------------------------------------------------------------------

func bzip2CompressFunc() (func([]byte) ([]byte, error), error) {
	return bzip2CompressWithCmd()
}

func bzip2CompressWithCmd() (func([]byte) ([]byte, error), error) {
	bzip2Path, err := exec.LookPath("bzip2")
	if err != nil {
		return nil, err
	}
	return func(data []byte) ([]byte, error) {
		cmd := exec.Command(bzip2Path, "--compress", "--stdout")
		cmd.Stdin = bytes.NewReader(data)
		return cmd.Output()
	}, nil
}

// Ensure compress/bzip2 package is used (for reading .tar.bz2)
var _ = bzip2.NewReader
