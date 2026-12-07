//go:build darwin

package analyze

import (
	"encoding/binary"
	"errors"
	"os"
	"sync"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
	"golang.org/x/sys/unix"
)

// On macOS a directory is listed with getattrlistbulk(2), which returns the
// name, type and stats of many entries per call: a file needs no lstat of
// its own. An entry the call does not describe in full is described with
// fstatat, and a directory the call fails to start listing is listed
// through os.

// dirEntrySys is the entry as getattrlistbulk describes it.
type dirEntrySys struct {
	size  int64
	alloc int64
	sec   int64
	nsec  int64
	ino   uint64
	mode  uint32
	nlink uint32
	dev   int32
	// complete tells that the fields describe the entry in full; an entry
	// described in part is described with fstatat instead
	complete bool
}

// bulkAttrs are the attributes asked of getattrlistbulk, which packs them
// in the order bulkEntry reads them.
var bulkAttrs = unix.Attrlist{
	Bitmapcount: unix.ATTR_BIT_MAP_COUNT,
	Commonattr: unix.ATTR_CMN_RETURNED_ATTRS | unix.ATTR_CMN_ERROR | unix.ATTR_CMN_NAME |
		unix.ATTR_CMN_DEVID | unix.ATTR_CMN_OBJTYPE | unix.ATTR_CMN_MODTIME |
		unix.ATTR_CMN_ACCESSMASK | unix.ATTR_CMN_FILEID,
	Fileattr: unix.ATTR_FILE_LINKCOUNT | unix.ATTR_FILE_ALLOCSIZE | unix.ATTR_FILE_DATALENGTH,
}

// completeCommonAttrs and completeFileAttrs are the attributes describing a
// file in full.
const (
	completeCommonAttrs = unix.ATTR_CMN_DEVID | unix.ATTR_CMN_OBJTYPE | unix.ATTR_CMN_MODTIME |
		unix.ATTR_CMN_ACCESSMASK | unix.ATTR_CMN_FILEID
	completeFileAttrs = unix.ATTR_FILE_LINKCOUNT | unix.ATTR_FILE_ALLOCSIZE | unix.ATTR_FILE_DATALENGTH
)

// The values of fsobj_type_t, see sys/vnode.h.
const (
	vREG  = 1
	vDIR  = 2
	vBLK  = 3
	vCHR  = 4
	vLNK  = 5
	vSOCK = 6
	vFIFO = 7
)

// bulkBufSize is the size of the buffer getattrlistbulk fills, about a
// thousand entries.
const bulkBufSize = 128 << 10

var bulkBufs = sync.Pool{New: func() any {
	buf := make([]byte, bulkBufSize)
	return &buf
}}

// getattrlistbulk is the address of getattrlistbulk in libSystem, the only
// ABI Apple guarantees, or 0 when it cannot be found.
var getattrlistbulk = sync.OnceValue(func() uintptr {
	lib, err := purego.Dlopen("/usr/lib/libSystem.B.dylib", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return 0
	}
	sym, err := purego.Dlsym(lib, "getattrlistbulk")
	if err != nil {
		return 0
	}
	return sym
})

// errBulkUnsupported tells that getattrlistbulk did not list a directory.
var errBulkUnsupported = errors.New("getattrlistbulk unsupported")

// list lists the entries of the directory.
func (r *dirReader) list() ([]dirEntry, error) {
	entries, err := r.listBulk()
	if errors.Is(err, errBulkUnsupported) {
		return r.listThroughOS()
	}
	return entries, err
}

// listBulk lists the entries of the directory with getattrlistbulk.
func (r *dirReader) listBulk() ([]dirEntry, error) {
	fn := getattrlistbulk()
	if fn == 0 {
		return nil, errBulkUnsupported
	}
	bufp := bulkBufs.Get().(*[]byte)
	defer bulkBufs.Put(bufp)
	buf := *bufp

	var entries []dirEntry
	first := true
	for {
		n, _, errno := purego.SyscallN(fn,
			uintptr(r.fd),
			uintptr(unsafe.Pointer(&bulkAttrs)),
			uintptr(unsafe.Pointer(unsafe.SliceData(buf))),
			uintptr(len(buf)),
			0)
		// an int: the upper half of the register is not the call's
		count := int32(n)
		if count < 0 {
			// errno is an int too
			err := unix.Errno(uint32(errno))
			switch {
			case err == unix.EINTR:
				continue
			case first:
				// a directory listed but not searched, a filesystem
				// without the call: os lists it as before, and fails as
				// before when it cannot
				return nil, errBulkUnsupported
			}
			// named as os.ReadDir names a failed read on macOS
			return entries, &os.PathError{Op: "readdir", Path: r.path, Err: err}
		}
		first = false
		if count == 0 {
			return entries, nil
		}
		entries = r.parseBulk(buf, int(count), entries)
	}
}

// parseBulk appends the count entries held in buf to entries.
func (r *dirReader) parseBulk(buf []byte, count int, entries []dirEntry) []dirEntry {
	for range count {
		if len(buf) < 4 {
			break
		}
		length := int(binary.LittleEndian.Uint32(buf))
		if length < 4 || length > len(buf) {
			break
		}
		if e, ok := r.bulkEntry(buf[:length]); ok {
			entries = append(entries, e)
		}
		buf = buf[length:]
	}
	return entries
}

// bulkEntry returns the entry held in rec, one entry of getattrlistbulk's
// buffer, and false when it holds no name, names . or .., or names an entry
// removed.
func (r *dirReader) bulkEntry(rec []byte) (dirEntry, bool) {
	c := bulkCursor{rec: rec, at: 4}
	common := c.uint32()
	c.skip(8) // the volume attributes and directory attributes returned
	fileAttrs := c.uint32()
	c.skip(4) // the fork attributes returned

	var errno uint32
	if common&unix.ATTR_CMN_ERROR != 0 {
		errno = c.uint32()
	}
	if common&unix.ATTR_CMN_NAME == 0 {
		return dirEntry{}, false
	}
	name, ok := c.name()
	// XNU leaves . and .. out, but a filesystem of its own might not: walked
	// as subdirectories, they would never end
	if !ok || name == "." || name == ".." {
		return dirEntry{}, false
	}

	var sys dirEntrySys
	var objType uint32
	if common&unix.ATTR_CMN_DEVID != 0 {
		sys.dev = int32(c.uint32())
	}
	if common&unix.ATTR_CMN_OBJTYPE != 0 {
		objType = c.uint32()
	}
	if common&unix.ATTR_CMN_MODTIME != 0 {
		sys.sec, sys.nsec = c.int64(), c.int64()
	}
	if common&unix.ATTR_CMN_ACCESSMASK != 0 {
		sys.mode = c.uint32() &^ unix.S_IFMT
	}
	if common&unix.ATTR_CMN_FILEID != 0 {
		sys.ino = c.uint64()
	}
	if fileAttrs&unix.ATTR_FILE_LINKCOUNT != 0 {
		sys.nlink = c.uint32()
	}
	if fileAttrs&unix.ATTR_FILE_ALLOCSIZE != 0 {
		sys.alloc = c.int64()
	}
	if fileAttrs&unix.ATTR_FILE_DATALENGTH != 0 {
		sys.size = c.int64()
	}

	e := dirEntry{name: name}
	ifmt, known := objTypeMode(objType)
	if common&unix.ATTR_CMN_OBJTYPE == 0 || !known {
		typ, exists := r.typeOf(name)
		e.typ = typ
		return e, exists
	}
	sys.mode |= ifmt
	e.typ = modeOf(sys.mode).Type()
	sys.complete = !c.short && errno == 0 &&
		common&completeCommonAttrs == completeCommonAttrs && fileAttrs&completeFileAttrs == completeFileAttrs
	e.sys = sys
	return e, true
}

// objTypeMode returns the S_IFMT bits of the fsobj_type_t typ, and false for
// a type with none.
func objTypeMode(typ uint32) (uint32, bool) {
	switch typ {
	case vREG:
		return unix.S_IFREG, true
	case vDIR:
		return unix.S_IFDIR, true
	case vLNK:
		return unix.S_IFLNK, true
	case vBLK:
		return unix.S_IFBLK, true
	case vCHR:
		return unix.S_IFCHR, true
	case vSOCK:
		return unix.S_IFSOCK, true
	case vFIFO:
		return unix.S_IFIFO, true
	}
	return 0, false
}

// statEntry describes the entry e, which is not a directory.
func (r *dirReader) statEntry(e *dirEntry) (entryInfo, error) {
	sys := &e.sys
	if !sys.complete {
		return r.fstatEntry(e)
	}
	info := entryInfo{
		mode:  modeOf(sys.mode),
		size:  sys.size,
		mtime: time.Unix(sys.sec, sys.nsec),
		// as stat(2) counts st_blocks from the same allocation
		usage: (sys.alloc + devBSize - 1) / devBSize * devBSize,
	}
	if sys.nlink > 1 {
		// as fileStats converts the int32 st_dev
		info.link = inodeKey{dev: uint64(sys.dev), ino: sys.ino}
	}
	return info, nil
}

// bulkCursor reads the attributes of an entry of getattrlistbulk's buffer,
// which are little-endian and 4-byte aligned. Reading past the entry reads
// zeros and sets short.
type bulkCursor struct {
	rec   []byte
	at    int
	short bool
}

func (c *bulkCursor) next(n int) []byte {
	if c.at+n > len(c.rec) {
		c.short = true
		c.at = len(c.rec)
		return nil
	}
	b := c.rec[c.at : c.at+n]
	c.at += n
	return b
}

func (c *bulkCursor) skip(n int) {
	c.next(n)
}

func (c *bulkCursor) uint32() uint32 {
	if b := c.next(4); b != nil {
		return binary.LittleEndian.Uint32(b)
	}
	return 0
}

func (c *bulkCursor) uint64() uint64 {
	if b := c.next(8); b != nil {
		return binary.LittleEndian.Uint64(b)
	}
	return 0
}

func (c *bulkCursor) int64() int64 {
	return int64(c.uint64())
}

// name reads an attrreference_t to the NUL-terminated name, which lies at
// an offset from the reference itself.
func (c *bulkCursor) name() (string, bool) {
	ref := c.at
	offset := int(int32(c.uint32()))
	length := int(c.uint32())
	start, end := ref+offset, ref+offset+length
	if c.short || length < 1 || start < 0 || end > len(c.rec) {
		return "", false
	}
	name := c.rec[start : end-1] // without the NUL
	if len(name) == 0 {
		return "", false
	}
	return string(name), true
}
