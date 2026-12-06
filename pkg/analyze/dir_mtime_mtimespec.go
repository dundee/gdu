//go:build darwin || freebsd || netbsd

package analyze

import (
	"syscall"
	"time"
)

func statMtime(stat *syscall.Stat_t) time.Time {
	return time.Unix(int64(stat.Mtimespec.Sec), int64(stat.Mtimespec.Nsec))
}
