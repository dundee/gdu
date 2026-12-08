//go:build !windows

package common

// dirPathKey returns the key under which a directory path is looked up in the
// sets of directories to leave out: the path itself, as paths are
// case-sensitive here.
func dirPathKey(path string) string {
	return path
}
