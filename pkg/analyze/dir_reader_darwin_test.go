//go:build darwin

package analyze

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"
)

// bulkRecord builds an entry of getattrlistbulk's buffer, packing the
// attributes as the call does.
type bulkRecord struct {
	common, file uint32
	errno        uint32
	name         string
	dev, objType uint32
	sec, nsec    int64
	access       uint32
	ino          uint64
	nlink        uint32
	alloc, size  int64
}

func (b bulkRecord) bytes() []byte {
	le := binary.LittleEndian
	buf := le.AppendUint32(nil, 0) // the length, set below
	buf = le.AppendUint32(buf, b.common)
	buf = le.AppendUint32(buf, 0)
	buf = le.AppendUint32(buf, 0)
	buf = le.AppendUint32(buf, b.file)
	buf = le.AppendUint32(buf, 0)
	if b.common&unix.ATTR_CMN_ERROR != 0 {
		buf = le.AppendUint32(buf, b.errno)
	}
	var nameRef int
	if b.common&unix.ATTR_CMN_NAME != 0 {
		nameRef = len(buf)
		buf = le.AppendUint64(buf, 0) // the reference, set below
	}
	if b.common&unix.ATTR_CMN_DEVID != 0 {
		buf = le.AppendUint32(buf, b.dev)
	}
	if b.common&unix.ATTR_CMN_OBJTYPE != 0 {
		buf = le.AppendUint32(buf, b.objType)
	}
	if b.common&unix.ATTR_CMN_MODTIME != 0 {
		buf = le.AppendUint64(buf, uint64(b.sec))
		buf = le.AppendUint64(buf, uint64(b.nsec))
	}
	if b.common&unix.ATTR_CMN_ACCESSMASK != 0 {
		buf = le.AppendUint32(buf, b.access)
	}
	if b.common&unix.ATTR_CMN_FILEID != 0 {
		buf = le.AppendUint64(buf, b.ino)
	}
	if b.file&unix.ATTR_FILE_LINKCOUNT != 0 {
		buf = le.AppendUint32(buf, b.nlink)
	}
	if b.file&unix.ATTR_FILE_ALLOCSIZE != 0 {
		buf = le.AppendUint64(buf, uint64(b.alloc))
	}
	if b.file&unix.ATTR_FILE_DATALENGTH != 0 {
		buf = le.AppendUint64(buf, uint64(b.size))
	}
	if b.common&unix.ATTR_CMN_NAME != 0 {
		le.PutUint32(buf[nameRef:], uint32(len(buf)-nameRef))
		le.PutUint32(buf[nameRef+4:], uint32(len(b.name)+1))
		buf = append(buf, b.name...)
		buf = append(buf, 0)
	}
	for len(buf)%4 != 0 {
		buf = append(buf, 0)
	}
	le.PutUint32(buf, uint32(len(buf)))
	return buf
}

// fullRecord is a regular file described in full.
func fullRecord(name string) bulkRecord {
	return bulkRecord{
		common: bulkAttrs.Commonattr &^ unix.ATTR_CMN_RETURNED_ATTRS,
		file:   bulkAttrs.Fileattr,
		name:   name, dev: 7, objType: vREG, sec: 1700000000, nsec: 5,
		access: 0o644, ino: 42, nlink: 2, alloc: 4000, size: 3000,
	}
}

func parseRecords(t *testing.T, r *dirReader, records ...bulkRecord) []dirEntry {
	t.Helper()
	var buf []byte
	for _, rec := range records {
		buf = append(buf, rec.bytes()...)
	}
	return r.parseBulk(buf, len(records), nil)
}

func TestParseBulkDescribesFiles(t *testing.T) {
	r := &dirReader{path: t.TempDir(), fd: -1}
	dir := fullRecord("sub")
	dir.objType, dir.file = vDIR, 0
	link := fullRecord("link")
	link.objType, link.access = vLNK, 0o755

	entries := parseRecords(t, r, fullRecord("file"), dir, link)
	require.Len(t, entries, 3)

	assert.Equal(t, "file", entries[0].name)
	assert.False(t, entries[0].isDir())
	info, err := r.statEntry(&entries[0])
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o644), info.mode)
	assert.Equal(t, int64(3000), info.size)
	assert.Equal(t, int64(4096), info.usage, "rounded up to blocks, as st_blocks is")
	assert.Equal(t, int64(1700000000), info.mtime.Unix())
	assert.Equal(t, 5, info.mtime.Nanosecond())
	assert.Equal(t, inodeKey{dev: 7, ino: 42}, info.link)

	assert.True(t, entries[1].isDir())
	assert.Equal(t, os.ModeSymlink, entries[2].typ)
	info, err = r.statEntry(&entries[2])
	require.NoError(t, err)
	assert.Equal(t, '@', info.flag())
}

// An entry the call describes in part, or not at all, is described with
// fstatat when it is resolved.
func TestParseBulkLeavesPartialEntriesToFstatat(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"failed", "partial"} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), make([]byte, 10), 0o600))
	}
	r, _, _, err := readDirectory(dir)
	require.NoError(t, err)
	defer r.close()

	failed := fullRecord("failed")
	failed.common |= unix.ATTR_CMN_ERROR
	failed.errno = uint32(unix.EACCES)
	partial := fullRecord("partial")
	partial.file &^= unix.ATTR_FILE_ALLOCSIZE

	entries := parseRecords(t, &r, failed, partial)
	require.Len(t, entries, 2)
	for i := range entries {
		assert.False(t, entries[i].sys.complete, entries[i].name)
		info, err := r.statEntry(&entries[i])
		require.NoError(t, err)
		assert.Equal(t, int64(10), info.size, "from fstatat")
	}
}

// An entry without a type has it asked of the entry, as os.ReadDir does, and
// one removed meanwhile is left out.
func TestParseBulkAsksTypeWhenMissing(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(dir, "sub"), 0o755))
	r, _, _, err := readDirectory(dir)
	require.NoError(t, err)
	defer r.close()

	sub := fullRecord("sub")
	sub.common &^= unix.ATTR_CMN_OBJTYPE
	gone := fullRecord("gone")
	gone.objType = 99

	entries := parseRecords(t, &r, sub, gone)
	require.Len(t, entries, 1)
	assert.True(t, entries[0].isDir())
}

// Records that are cut short or name nothing are skipped, without reading
// past the buffer.
func TestParseBulkSkipsBrokenRecords(t *testing.T) {
	r := &dirReader{path: t.TempDir(), fd: -1}

	nameless := fullRecord("x")
	nameless.common &^= unix.ATTR_CMN_NAME
	assert.Empty(t, parseRecords(t, r, nameless))

	short := fullRecord("short").bytes()
	cut := short[:30]
	binary.LittleEndian.PutUint32(cut, uint32(len(cut)))
	assert.Empty(t, r.parseBulk(cut, 1, nil))

	tooLong := fullRecord("long").bytes()
	binary.LittleEndian.PutUint32(tooLong, uint32(len(tooLong)+100))
	assert.Empty(t, r.parseBulk(tooLong, 1, nil))

	assert.Empty(t, r.parseBulk(nil, 3, nil))
}

// . and .. are never listed, which would make the walk endless.
func TestParseBulkLeavesOutDotEntries(t *testing.T) {
	r := &dirReader{path: t.TempDir(), fd: -1}
	dot, dotdot := fullRecord("."), fullRecord("..")
	dot.objType, dot.file = vDIR, 0
	dotdot.objType, dotdot.file = vDIR, 0

	entries := parseRecords(t, r, dot, dotdot, fullRecord("file"))

	require.Len(t, entries, 1)
	assert.Equal(t, "file", entries[0].name)
}
