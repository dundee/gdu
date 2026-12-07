//go:build !linux && !darwin

package extent

import "os"

// Meter is only implemented on Linux (FIEMAP) and macOS (getattrlist);
// elsewhere the st_blocks based usage is kept and nothing is reported as
// shared.
type Meter struct{}

func (*Meter) Measure(_ string, _ os.FileInfo, usage int64) (exclusive, shared int64) {
	return usage, 0
}
