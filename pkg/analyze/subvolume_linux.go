//go:build linux

package analyze

import (
	"os"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/unix"
)

// btrfsSubvolumeInode is the inode number of every btrfs subvolume root
const btrfsSubvolumeInode = 256

// nestedBtrfsSubvolume reports whether the directory at path, with the inode
// number ino, is the root of a btrfs subvolume that is not a mount point,
// which is what snapshots (snapper, timeshift, ...) look like. They share
// extents with the original, so counting them inflates usage far beyond the
// disk size. Mounted subvolumes (like a separate /home) are real data and are
// not matched. The filesystem is only asked for subvolume roots.
func nestedBtrfsSubvolume(path string, ino uint64, mountPoints map[string]struct{}) bool {
	if ino != btrfsSubvolumeInode {
		return false
	}
	var fsInfo unix.Statfs_t
	if unix.Statfs(path, &fsInfo) != nil || fsInfo.Type != unix.BTRFS_SUPER_MAGIC {
		return false
	}
	absPath, err := filepath.Abs(path)
	if err != nil {
		return false
	}
	_, mounted := mountPoints[absPath]
	return !mounted
}

// inodeOf returns the inode number of the file described by info
func inodeOf(info os.FileInfo) uint64 {
	if stat, ok := info.Sys().(*syscall.Stat_t); ok {
		return stat.Ino
	}
	return 0
}
