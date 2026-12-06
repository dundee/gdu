//go:build linux || openbsd

package analyze

import (
	"syscall"
	"time"
)

func statMtime(stat *syscall.Stat_t) time.Time {
	return time.Unix(int64(stat.Mtim.Sec), int64(stat.Mtim.Nsec))
}
