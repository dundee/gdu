//go:build darwin || netbsd || freebsd || linux || openbsd

package analyze

import (
	"os"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

const devBSize = 512

func fileStatsNeedsPath(os.FileInfo) bool {
	return false
}

// fileStats returns the disk usage of the file described by info and, when
// the file has several hard links, its identity.
func fileStats(info os.FileInfo, _ string) (usage int64, link inodeKey) {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, inodeKey{}
	}
	if stat.Nlink > 1 {
		// Dev is int32 on some platforms
		link = inodeKey{dev: uint64(stat.Dev), ino: stat.Ino}
	}
	return stat.Blocks * devBSize, link
}

// dirOwnUsage returns the disk usage of the blocks allocated to the directory
// itself.
func dirOwnUsage(path string) int64 {
	return dirStats(path).ownUsage
}

// dirStats describes the directory at path.
func dirStats(path string) dirStat {
	var stat unix.Stat_t
	if err := ignoringEINTR(func() error { return unix.Stat(path, &stat) }); err != nil {
		return dirStat{}
	}
	return dirStatOf(&stat)
}

// dirStatOf describes the directory stat is of.
func dirStatOf(stat *unix.Stat_t) dirStat {
	// Dev is int32 on some platforms
	return dirStat{mtime: statMtime(stat), ownUsage: int64(stat.Blocks) * devBSize, dev: uint64(stat.Dev), ino: uint64(stat.Ino)}
}

// infoOfStat describes the file stat is of, as infoOf does from its
// os.FileInfo.
func infoOfStat(stat *unix.Stat_t) entryInfo {
	info := entryInfo{
		mode:  modeOf(uint32(stat.Mode)),
		size:  stat.Size,
		mtime: statMtime(stat),
		usage: int64(stat.Blocks) * devBSize,
	}
	if stat.Nlink > 1 {
		// Dev is int32 on some platforms
		info.link = inodeKey{dev: uint64(stat.Dev), ino: uint64(stat.Ino)}
	}
	return info
}

func statMtime(stat *unix.Stat_t) time.Time {
	return time.Unix(int64(stat.Mtim.Sec), int64(stat.Mtim.Nsec))
}

// modeOf returns the os.FileMode of the st_mode mode, as os.Lstat does.
func modeOf(mode uint32) os.FileMode {
	m := os.FileMode(mode & 0o777)
	switch mode & unix.S_IFMT {
	case unix.S_IFBLK:
		m |= os.ModeDevice
	case unix.S_IFCHR:
		m |= os.ModeDevice | os.ModeCharDevice
	case unix.S_IFDIR:
		m |= os.ModeDir
	case unix.S_IFIFO:
		m |= os.ModeNamedPipe
	case unix.S_IFLNK:
		m |= os.ModeSymlink
	case unix.S_IFSOCK:
		m |= os.ModeSocket
	}
	if mode&unix.S_ISGID != 0 {
		m |= os.ModeSetgid
	}
	if mode&unix.S_ISUID != 0 {
		m |= os.ModeSetuid
	}
	if mode&unix.S_ISVTX != 0 {
		m |= os.ModeSticky
	}
	return m
}

// ignoringEINTR calls fn until it fails with something other than EINTR, as
// os.Stat does: a signal, such as the Go runtime's preemption, can interrupt
// a stat on network filesystems and FUSE, which then fails with nothing
// wrong with the file.
func ignoringEINTR(fn func() error) error {
	for {
		err := fn()
		if err != syscall.EINTR { //nolint:errorlint // syscall.Stat returns a bare Errno, never a wrapped one
			return err
		}
	}
}
