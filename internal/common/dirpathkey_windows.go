//go:build windows

package common

import (
	"path/filepath"
	"strings"
)

// dirPathKey returns the key under which a directory path is looked up in the
// sets of directories to leave out. Windows paths are case-insensitive and
// accept both separators, so C:\Users\Me\OneDrive, c:\users\me\onedrive and
// C:/Users/Me/OneDrive name the same directory.
func dirPathKey(path string) string {
	return strings.ToLower(filepath.FromSlash(path))
}
