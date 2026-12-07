//go:build linux

package analyze

import (
	"encoding/binary"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"golang.org/x/sys/unix"
)

// dirent builds a struct linux_dirent64 as getdents64 returns it.
func dirent(ino uint64, typ byte, name string) []byte {
	reclen := (direntName + len(name) + 1 + 7) &^ 7
	rec := make([]byte, reclen)
	binary.NativeEndian.PutUint64(rec, ino)
	binary.NativeEndian.PutUint16(rec[direntReclen:], uint16(reclen))
	rec[direntType] = typ
	copy(rec[direntName:], name)
	return rec
}

// Entries without an inode are kept, as os.ReadDir keeps them on Linux, and
// . and .. are left out.
func TestParseDirentsKeepsEntriesWithoutInode(t *testing.T) {
	r := &dirReader{path: t.TempDir(), fd: -1}
	var buf []byte
	buf = append(buf, dirent(1, unix.DT_DIR, ".")...)
	buf = append(buf, dirent(2, unix.DT_DIR, "..")...)
	buf = append(buf, dirent(0, unix.DT_REG, "fuse-file")...)
	buf = append(buf, dirent(5, unix.DT_DIR, "sub")...)

	entries := r.parseDirents(buf, nil)

	assert.Equal(t, []dirEntry{
		{name: "fuse-file"},
		{name: "sub", typ: os.ModeDir},
	}, entries)
}
