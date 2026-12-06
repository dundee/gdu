//go:build windows || plan9

package analyze

import (
	"os"
	"time"
)

// dirStats returns the mtime of the directory at path, the disk usage of the
// blocks allocated to the directory itself, and its device.
func dirStats(path string) (mtime time.Time, ownUsage int64, dev uint64) {
	info, err := os.Stat(path)
	if err != nil {
		return mtime, 0, 0
	}
	return info.ModTime(), 0, 0
}
