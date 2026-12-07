//go:build windows || plan9

package analyze

import (
	"os"
)

// dirStats describes the directory at path.
func dirStats(path string) dirStat {
	info, err := os.Stat(path)
	if err != nil {
		return dirStat{}
	}
	return dirStat{mtime: info.ModTime()}
}
