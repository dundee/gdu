package analyze

import (
	"bytes"
	"encoding/binary"
	"os"
	"sync"

	"golang.org/x/sys/unix"
)

// direntBufSize is the size of the buffer getdents fills: os reads a
// directory 8 KiB at a time, this reads it in a quarter of the calls.
const direntBufSize = 32 << 10

var direntBufs = sync.Pool{New: func() any {
	buf := make([]byte, direntBufSize)
	return &buf
}}

// The layout of struct linux_dirent64, see getdents64(2).
const (
	direntIno    = 0
	direntReclen = 16
	direntType   = 18
	direntName   = 19
)

// list lists the entries of the directory.
func (r *dirReader) list() ([]dirEntry, error) {
	bufp := direntBufs.Get().(*[]byte)
	defer direntBufs.Put(bufp)
	buf := *bufp

	var entries []dirEntry
	for {
		n, err := unix.Getdents(r.fd, buf)
		if err == unix.EINTR { //nolint:errorlint // unix.Getdents returns a bare Errno
			continue
		}
		if err != nil {
			return entries, &os.PathError{Op: "readdirent", Path: r.path, Err: err}
		}
		if n <= 0 {
			return entries, nil
		}
		entries = r.parseDirents(buf[:n], entries)
	}
}

// parseDirents appends the entries held in buf to entries.
func (r *dirReader) parseDirents(buf []byte, entries []dirEntry) []dirEntry {
	for len(buf) >= direntName {
		reclen := int(binary.NativeEndian.Uint16(buf[direntReclen:]))
		if reclen < direntName || reclen > len(buf) {
			break
		}
		rec := buf[:reclen]
		buf = buf[reclen:]
		// an entry without an inode has been removed, as os.ReadDir skips it
		if binary.NativeEndian.Uint64(rec[direntIno:]) == 0 {
			continue
		}
		name := rec[direntName:]
		if i := bytes.IndexByte(name, 0); i >= 0 {
			name = name[:i]
		}
		if string(name) == "." || string(name) == ".." {
			continue
		}
		e := dirEntry{name: string(name)}
		if typ, known := direntMode(rec[direntType]); known {
			e.typ = typ
		} else {
			// the filesystem does not tell types in directories: ask the
			// entry, as os.ReadDir does, and leave out one removed meanwhile
			var st unix.Stat_t
			if err := r.lstat(e.name, &st); err == nil {
				e.typ = modeOf(uint32(st.Mode)).Type()
			} else if err == unix.ENOENT { //nolint:errorlint // a bare Errno
				continue
			}
		}
		entries = append(entries, e)
	}
	return entries
}

// direntMode returns the type bits of the d_type typ, and false when the
// filesystem leaves the type unknown.
func direntMode(typ byte) (os.FileMode, bool) {
	switch typ {
	case unix.DT_REG:
		return 0, true
	case unix.DT_DIR:
		return os.ModeDir, true
	case unix.DT_LNK:
		return os.ModeSymlink, true
	case unix.DT_BLK:
		return os.ModeDevice, true
	case unix.DT_CHR:
		return os.ModeDevice | os.ModeCharDevice, true
	case unix.DT_FIFO:
		return os.ModeNamedPipe, true
	case unix.DT_SOCK:
		return os.ModeSocket, true
	}
	return 0, false
}
