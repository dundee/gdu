//go:build windows || plan9

package analyze

import (
	"os"
	"path/filepath"
)

// dirReader reads a directory with os.ReadDir, see readDirectory.
type dirReader struct {
	path string
}

// dirEntrySys is the entry as os.ReadDir lists it, which describes it.
type dirEntrySys struct {
	d os.DirEntry
}

// readDirectory reads the directory at path, see dirReader.
func readDirectory(path string) (r dirReader, entries []dirEntry, stat dirStat, err error) {
	read, err := os.ReadDir(path)
	r = dirReader{path: path}
	entries = make([]dirEntry, len(read))
	for i, d := range read {
		entries[i] = dirEntry{name: d.Name(), typ: d.Type(), sys: dirEntrySys{d: d}}
	}
	return r, entries, dirStats(path), err
}

// statEntry describes the entry e, which is not a directory.
func (r *dirReader) statEntry(e *dirEntry) (entryInfo, error) {
	fi, err := e.sys.d.Info()
	if err != nil {
		return entryInfo{}, err
	}
	var path string
	if fileStatsNeedsPath(fi) {
		path = filepath.Join(r.path, e.name)
	}
	return infoOf(fi, path), nil
}

// close closes the directory.
func (*dirReader) close() {}
