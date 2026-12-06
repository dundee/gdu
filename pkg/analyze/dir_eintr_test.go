//go:build darwin || netbsd || freebsd || linux || openbsd

package analyze

import (
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestIgnoringEINTRRetriesInterruptedCalls(t *testing.T) {
	calls := 0
	err := ignoringEINTR(func() error {
		calls++
		if calls < 3 {
			return syscall.EINTR
		}
		return nil
	})
	assert.NoError(t, err)
	assert.Equal(t, 3, calls)
}

func TestIgnoringEINTRReturnsOtherErrors(t *testing.T) {
	calls := 0
	err := ignoringEINTR(func() error {
		calls++
		return syscall.ENOENT
	})
	assert.ErrorIs(t, err, syscall.ENOENT)
	assert.Equal(t, 1, calls)
}
