//go:build darwin || netbsd || freebsd || linux || openbsd

package analyze

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/sys/unix"
)

// dirReader reads a directory through one descriptor, see readDirectory.
type dirReader struct {
	path string
	fd   int
	// file owns fd when the entries were listed through os
	file *os.File
}

// readDirectory reads the directory at path, see dirReader.
func readDirectory(path string) (r dirReader, entries []dirEntry, stat dirStat, err error) {
	r = dirReader{path: path, fd: -1}
	var fd int
	err = ignoringEINTR(func() (err error) {
		fd, err = unix.Open(path, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
		return err
	})
	if err != nil {
		// a directory that cannot be read may still be described
		return r, nil, dirStats(path), &os.PathError{Op: "open", Path: path, Err: err}
	}
	r.fd = fd

	var st unix.Stat_t
	if ignoringEINTR(func() error { return unix.Fstat(fd, &st) }) == nil {
		stat = dirStatOf(&st)
	}
	entries, err = r.list()
	slices.SortFunc(entries, func(a, b dirEntry) int { return strings.Compare(a.name, b.name) })
	return r, entries, stat, err
}

// fstatEntry describes the entry e, which is not a directory, with fstatat.
func (r *dirReader) fstatEntry(e *dirEntry) (entryInfo, error) {
	var st unix.Stat_t
	if err := r.lstat(e.name, &st); err != nil {
		return entryInfo{}, &os.PathError{Op: "lstat", Path: filepath.Join(r.path, e.name), Err: err}
	}
	return entryInfoOf(&st), nil
}

// lstat describes the entry named name, not following a symlink.
func (r *dirReader) lstat(name string, st *unix.Stat_t) error {
	for {
		err := unix.Fstatat(r.fd, name, st, unix.AT_SYMLINK_NOFOLLOW)
		if err != unix.EINTR { //nolint:errorlint // unix.Fstatat returns a bare Errno
			return err
		}
	}
}

// typeOf returns the type bits of the entry named name, for a filesystem
// that does not tell them when listing, as os.ReadDir asks the entry. It
// reports false for an entry removed meanwhile, which is left out, and
// returns no type bits for one it cannot describe.
func (r *dirReader) typeOf(name string) (os.FileMode, bool) { //nolint:unused // the BSDs list through os, which asks itself
	var st unix.Stat_t
	if err := r.lstat(name, &st); err != nil {
		return 0, err != unix.ENOENT //nolint:errorlint // a bare Errno
	}
	return modeOf(uint32(st.Mode)).Type(), true
}

// close closes the directory.
func (r *dirReader) close() {
	switch {
	case r.file != nil:
		_ = r.file.Close()
	case r.fd >= 0:
		_ = unix.Close(r.fd)
	}
	r.fd, r.file = -1, nil
}
