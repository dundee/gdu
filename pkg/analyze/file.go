package analyze

import (
	"iter"
	"os"
	"path/filepath"
	"time"

	"github.com/dundee/gdu/v6/pkg/fs"
)

var _ fs.SymlinkItem = (*File)(nil)

// File is a file of an analyzed tree, or a directory as the File embedded in
// a Dir. A tree holds one for every file it counts, so it is kept small: the
// mtime takes 12 bytes rather than the 24 of a time.Time, and what few files
// have, a symlink target or shared usage, is kept apart.
type File struct {
	Parent fs.Item
	Name   string
	Size   int64
	Usage  int64
	Mli    uint64
	// mtimeSec and mtimeNsec are the mtime, in seconds since the zero time
	// and nanoseconds, so that a zero File has the zero time
	mtimeSec  int64
	mtimeNsec int32
	Flag      rune
	extra     *fileExtra
}

// fileExtra holds what only some files have.
type fileExtra struct {
	symlink string
	// sharedUsage is the bytes shared with other files, measured only with
	// --exclusive-size; Usage then excludes them.
	sharedUsage int64
	// basePath is the directory of a file scanned as a root, which has no
	// parent to take it from, and dev the device it lies on
	basePath string
	dev      uint64
}

// zeroTimeUnix is the Unix time of the zero time.Time.
const zeroTimeUnix = -62135596800

// GetName returns name of dir
func (f *File) GetName() string {
	return f.Name
}

// IsDir returns false for file
func (f *File) IsDir() bool {
	return false
}

// GetParent returns parent dir
func (f *File) GetParent() fs.Item {
	return f.Parent
}

// SetParent sets parent dir
func (f *File) SetParent(parent fs.Item) {
	f.Parent = parent
}

// GetPath returns absolute Get of the file
func (f *File) GetPath() string {
	if f.extra != nil && f.extra.basePath != "" {
		return filepath.Join(f.extra.basePath, f.Name)
	}
	return filepath.Join(f.Parent.GetPath(), f.Name)
}

// GetFlag returns flag of the file
func (f *File) GetFlag() rune {
	return f.Flag
}

// GetSize returns size of the file
func (f *File) GetSize() int64 {
	return f.Size
}

// GetUsage returns usage of the file
func (f *File) GetUsage() int64 {
	return f.Usage
}

// GetMtime returns mtime of the file, in the local time zone, or the zero
// time when it is not known
func (f *File) GetMtime() time.Time {
	if f.mtimeSec == 0 && f.mtimeNsec == 0 {
		return time.Time{}
	}
	return time.Unix(f.mtimeSec+zeroTimeUnix, int64(f.mtimeNsec))
}

// SetMtime sets mtime of the file. Its time zone and monotonic clock reading
// are not kept.
func (f *File) SetMtime(mtime time.Time) {
	key := mtimeKeyOf(mtime)
	f.mtimeSec, f.mtimeNsec = key.sec, key.nsec
}

// mtimeKey is an mtime as a File keeps it, in seconds since the zero time
// and nanoseconds, which order as the times do.
type mtimeKey struct {
	sec  int64
	nsec int32
}

func mtimeKeyOf(t time.Time) mtimeKey {
	if t.IsZero() {
		return mtimeKey{}
	}
	return mtimeKey{sec: t.Unix() - zeroTimeUnix, nsec: int32(t.Nanosecond())}
}

func (f *File) mtimeKey() mtimeKey {
	return mtimeKey{sec: f.mtimeSec, nsec: f.mtimeNsec}
}

// after reports whether k is later than other.
func (k mtimeKey) after(other mtimeKey) bool {
	return k.sec > other.sec || k.sec == other.sec && k.nsec > other.nsec
}

// GetSharedUsage returns the disk usage the file shares with other files,
// measured only with exclusive size on; GetUsage then excludes it.
func (f *File) GetSharedUsage() int64 {
	if f.extra == nil {
		return 0
	}
	return f.extra.sharedUsage
}

// SetSharedUsage sets the disk usage the file shares with other files.
func (f *File) SetSharedUsage(usage int64) {
	if usage == 0 && f.extra == nil {
		return
	}
	f.extraFields().sharedUsage = usage
}

// SetSymlinkTarget sets the target of a symlink.
func (f *File) SetSymlinkTarget(target string) {
	if target == "" && f.extra == nil {
		return
	}
	f.extraFields().symlink = target
}

// withMtime sets mtime of file, a literal, and returns it.
func withMtime(file *File, mtime time.Time) *File {
	file.SetMtime(mtime)
	return file
}

// withSymlink sets the symlink target of file, a literal, and returns it.
func withSymlink(file *File, target string) *File {
	file.SetSymlinkTarget(target)
	return file
}

func (f *File) extraFields() *fileExtra {
	if f.extra == nil {
		f.extra = &fileExtra{}
	}
	return f.extra
}

// GetType returns name type of item
func (f *File) GetType() string {
	if f.Flag == '@' {
		if f.GetSymlinkTarget() != "" {
			return "Symlink"
		}
		return "Other"
	}
	return "File"
}

// GetSymlinkTarget returns the target of a symlink, or empty string
func (f *File) GetSymlinkTarget() string {
	if f.extra == nil {
		return ""
	}
	return f.extra.symlink
}

// GetItemCount returns 1 for file
func (f *File) GetItemCount() int64 {
	return 1
}

// GetMultiLinkedInode returns inode number of multilinked file
func (f *File) GetMultiLinkedInode() uint64 {
	return f.Mli
}

// deviceIn returns the device the file lies on as an entry of a directory on
// the device dev.
func (f *File) deviceIn(dev uint64) uint64 {
	if f.extra != nil && f.extra.basePath != "" {
		return f.extra.dev
	}
	return dev
}

// CreateFileItem creates a File from an os.FileInfo with correct platform-specific attributes.
// It keeps the directory of path, as a scanned root is not listed by its parent.
func CreateFileItem(path string, info os.FileInfo) *File {
	usage, link := fileStats(info, path)
	file := &File{
		Name:  filepath.Base(path),
		Size:  info.Size(),
		Usage: usage,
		Mli:   link.ino,
		Flag:  getFlag(info),
	}
	file.SetMtime(info.ModTime())
	extra := file.extraFields()
	extra.basePath, extra.dev = filepath.Dir(path), link.dev
	return file
}

// itemStats returns 1 as count of items, apparent usage and real usage of
// this file. A file with several hard links is counted by its directory,
// which knows its device.
func (f *File) itemStats(*fs.HardLinks, bool) (itemCount, size, usage int64) {
	return 1, f.GetSize(), f.GetUsage()
}

// UpdateStats does nothing on file
func (f *File) UpdateStats(bool) *fs.HardLinks { return nil }

// GetFiles returns all files in directory
func (f *File) GetFiles(sortBy fs.SortBy, order fs.SortOrder) iter.Seq[fs.Item] {
	return func(yield func(fs.Item) bool) {}
}
