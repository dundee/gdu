//go:build windows

package common_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

// On Windows the directories to leave out match however the path is spelled:
// with forward slashes, a trailing separator or another letter case.
func TestIgnoreByAbsPathSpelledDifferentlyOnWindows(t *testing.T) {
	const dir = `C:\Users\Me\OneDrive`

	for _, given := range []string{
		`C:/Users/Me/OneDrive`,
		`C:\Users\Me\OneDrive\`,
		`c:\users\me\onedrive`,
		`C:/USERS/ME/ONEDRIVE/`,
	} {
		ui := newTestUI()
		ui.SetIgnoreDirPaths([]string{given})
		shouldBeIgnored := ui.CreateIgnoreFunc()

		assert.True(t, shouldBeIgnored("OneDrive", dir), given)
		assert.True(t, shouldBeIgnored("onedrive", strings.ToLower(dir)), given)
		assert.False(t, shouldBeIgnored("Other", `C:\Users\Me\Other`), given)
	}
}

func TestIgnoreOtherDevicesLetterCaseOnWindows(t *testing.T) {
	ui := newTestUI()
	ui.IgnoreOtherDevices([]string{`D:\Mnt`})
	shouldBeIgnored := ui.CreateIgnoreFunc()

	assert.True(t, shouldBeIgnored("mnt", `d:\mnt`))
}
