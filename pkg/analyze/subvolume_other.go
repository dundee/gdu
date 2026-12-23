//go:build !linux

package analyze

import "os"

// nestedBtrfsSubvolume is only implemented on Linux
func nestedBtrfsSubvolume(_ string, _ uint64, _ map[string]struct{}) bool {
	return false
}

// inodeOf is only implemented on Linux
func inodeOf(_ os.FileInfo) uint64 {
	return 0
}
