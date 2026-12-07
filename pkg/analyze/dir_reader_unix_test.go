//go:build darwin || netbsd || freebsd || linux || openbsd

package analyze

import (
	"net"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// readerTestDir creates a directory holding an entry of every type the
// reader tells apart, and returns its path.
func readerTestDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	write := func(name string, size int) {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), make([]byte, size), 0o644))
	}
	write("b-file", 5000)
	write("a-empty", 0)
	write("c-linked", 100)
	require.NoError(t, os.Link(filepath.Join(dir, "c-linked"), filepath.Join(dir, "d-link")))
	require.NoError(t, os.Mkdir(filepath.Join(dir, "e-dir"), 0o755))
	require.NoError(t, os.Symlink("b-file", filepath.Join(dir, "f-symlink")))
	require.NoError(t, os.Symlink("missing", filepath.Join(dir, "g-dangling")))
	require.NoError(t, syscall.Mkfifo(filepath.Join(dir, "h-fifo"), 0o600))
	require.NoError(t, os.Chmod(filepath.Join(dir, "b-file"), 0o4755))

	// a socket path must be short
	sockDir, err := os.MkdirTemp("", "gdu")
	require.NoError(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(sockDir) })
	l, err := net.Listen("unix", filepath.Join(sockDir, "s"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = l.Close() })
	require.NoError(t, os.Link(filepath.Join(sockDir, "s"), filepath.Join(dir, "i-socket")))
	return dir
}

// The reader lists and describes a directory as os.ReadDir and os.Lstat do.
func TestReadDirectoryMatchesOS(t *testing.T) {
	dir := readerTestDir(t)

	want, err := os.ReadDir(dir)
	require.NoError(t, err)
	r, entries, stat, err := readDirectory(dir)
	require.NoError(t, err)
	defer r.close()

	require.Len(t, entries, len(want))
	for i, w := range want {
		e := &entries[i]
		assert.Equal(t, w.Name(), e.name)
		assert.Equal(t, w.Type(), e.typ, e.name)
		assert.Equal(t, w.IsDir(), e.isDir(), e.name)
		if e.isDir() {
			continue
		}

		fi, err := os.Lstat(filepath.Join(dir, e.name))
		require.NoError(t, err)
		expected := infoOf(fi, "")
		got, err := r.statEntry(e)
		require.NoError(t, err)
		assert.Equal(t, expected.mode, got.mode, e.name)
		assert.Equal(t, expected.size, got.size, e.name)
		assert.True(t, expected.mtime.Equal(got.mtime), e.name)
		assert.Equal(t, expected.usage, got.usage, e.name)
		assert.Equal(t, expected.link, got.link, e.name)
		assert.Equal(t, getFlag(fi), got.flag(), e.name)
	}

	expected := dirStats(dir)
	assert.True(t, expected.mtime.Equal(stat.mtime))
	assert.Equal(t, expected.ownUsage, stat.ownUsage)
	assert.Equal(t, expected.dev, stat.dev)
}

// Entries are sorted by name, as os.ReadDir sorts them, however many reads
// listing a directory takes.
func TestReadDirectorySortsManyEntries(t *testing.T) {
	dir := t.TempDir()
	for i := range 3000 {
		name := filepath.Join(dir, string(rune('a'+i%26))+"-"+string(rune('a'+i/26%26))+"-"+string(rune('a'+i/676)))
		require.NoError(t, os.WriteFile(name, nil, 0o644))
	}

	want, err := os.ReadDir(dir)
	require.NoError(t, err)
	r, entries, _, err := readDirectory(dir)
	require.NoError(t, err)
	r.close()

	require.Len(t, entries, len(want))
	for i, w := range want {
		assert.Equal(t, w.Name(), entries[i].name)
	}
}

// A directory that cannot be opened is still described, as before, and its
// error names the directory, as the one of os.ReadDir does.
func TestReadDirectoryUnreadable(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads any directory")
	}
	dir := filepath.Join(t.TempDir(), "locked")
	require.NoError(t, os.Mkdir(dir, 0o755))
	require.NoError(t, os.Chmod(dir, 0))
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })

	_, osErr := os.ReadDir(dir)
	r, entries, stat, err := readDirectory(dir)
	r.close()

	assert.Empty(t, entries)
	assert.Equal(t, osErr.Error(), err.Error())
	assert.ErrorIs(t, err, os.ErrPermission)
	assert.False(t, stat.mtime.IsZero())
	assert.NotZero(t, stat.dev)
}

// A file removed between listing its directory and describing it with
// fstatat fails to be described, with an error naming it, as DirEntry.Info
// does. (A reader describing the files as it lists them describes them as
// they were then.)
func TestFstatEntryOfRemovedFile(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "gone"), nil, 0o644))
	r, entries, _, err := readDirectory(dir)
	require.NoError(t, err)
	defer r.close()
	require.NoError(t, os.Remove(filepath.Join(dir, "gone")))

	_, err = r.fstatEntry(&entries[0])
	assert.ErrorIs(t, err, os.ErrNotExist)
	assert.Contains(t, err.Error(), filepath.Join(dir, "gone"))
}

// A directory that can be listed but not searched lists its entries, which
// cannot be described, as with os.ReadDir and os.Lstat.
func TestReadDirectoryListedButNotSearched(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root searches any directory")
	}
	dir := filepath.Join(t.TempDir(), "listed")
	require.NoError(t, os.Mkdir(dir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "file"), nil, 0o644))
	require.NoError(t, os.Chmod(dir, 0o644))
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })

	r, entries, _, err := readDirectory(dir)
	require.NoError(t, err)
	defer r.close()
	require.Len(t, entries, 1)
	assert.Equal(t, "file", entries[0].name)

	_, err = r.statEntry(&entries[0])
	_, osErr := os.Lstat(filepath.Join(dir, "file"))
	require.Error(t, osErr)
	assert.Equal(t, osErr.Error(), err.Error())
}
