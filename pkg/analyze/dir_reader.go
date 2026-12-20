package analyze

import (
	"os"
	"time"
)

// A scan reads each directory with a dirReader, which the platform provides:
//
//	r, entries, stat, err := readDirectory(path)
//
// lists the entries of the directory at path, sorted by name as os.ReadDir
// sorts them, and describes the directory itself. On error, the entries read
// before the error are returned; a directory that could not be opened has
// none. r describes the files among the entries with r.statEntry, and is
// closed with r.close once they are all resolved, which is harmless for a
// directory that could not be opened.
//
// On Unix the directory is opened once: it is read, described and its files
// described through the same descriptor, so no path is walked again per file.

// dirStat describes a directory: its mtime, the disk usage of the blocks
// allocated to the directory itself, and its device.
type dirStat struct {
	mtime    time.Time
	ownUsage int64
	dev      uint64
	// ino is the inode number of the directory, where the platform tells it
	ino uint64
	// snapshot is set by the walk for a nested btrfs subvolume it does not
	// enter, see Options.SkipSubvolumes
	snapshot bool
}

// flag returns the flag of the directory read with err, which listed entries
// entries.
func (s dirStat) flag(err error, entries int) rune {
	if s.snapshot {
		return snapshotFlag
	}
	return getDirFlag(err, entries)
}

// dirEntry is an entry of a directory, as a dirReader lists it.
type dirEntry struct {
	name string
	// typ holds the type bits of the entry's mode
	typ os.FileMode
	// sys is what the platform reader keeps of the entry
	sys dirEntrySys //nolint:unused // set by the readers of some platforms only
}

func (e *dirEntry) isDir() bool {
	return e.typ.IsDir()
}

// entryInfo describes a file, or what a symlink followed points to.
type entryInfo struct {
	mode  os.FileMode
	size  int64
	mtime time.Time
	// usage is the disk usage of the file
	usage int64
	// link identifies a file with several hard links, and is zero otherwise
	link inodeKey
	// fi is the os.FileInfo the file was described from, nil when the
	// platform reader described it without one
	fi os.FileInfo
}

// infoOf describes the file at path from fi.
func infoOf(fi os.FileInfo, path string) entryInfo {
	var statsPath string
	if fileStatsNeedsPath(fi) {
		statsPath = path
	}
	usage, link := fileStats(fi, statsPath)
	return entryInfo{mode: fi.Mode(), size: fi.Size(), mtime: fi.ModTime(), usage: usage, link: link, fi: fi}
}

// fileInfo returns the file, at path, as an os.FileInfo, which only opening
// an archive and measuring shared usage need: it is read when the platform
// reader described the file without one.
func (i *entryInfo) fileInfo(path string) (os.FileInfo, error) {
	if i.fi != nil {
		return i.fi, nil
	}
	return os.Lstat(path)
}

// flag returns the flag of the file.
func (i *entryInfo) flag() rune {
	return flagOfMode(i.mode)
}
