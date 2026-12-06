//go:build darwin || netbsd || freebsd || linux || openbsd

package analyze

import (
	"os"
	"syscall"
	"time"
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
	var stat syscall.Stat_t
	if err := ignoringEINTR(func() error { return syscall.Stat(path, &stat) }); err != nil {
		return 0
	}
	return stat.Blocks * devBSize
}

// dirStats returns the mtime of the directory at path, the disk usage of the
// blocks allocated to the directory itself, and its device.
func dirStats(path string) (mtime time.Time, ownUsage int64, dev uint64) {
	var stat syscall.Stat_t
	if err := ignoringEINTR(func() error { return syscall.Stat(path, &stat) }); err != nil {
		return mtime, 0, 0
	}
	// Dev is int32 on some platforms
	return statMtime(&stat), stat.Blocks * devBSize, uint64(stat.Dev)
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
