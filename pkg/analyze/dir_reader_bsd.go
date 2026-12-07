//go:build netbsd || freebsd || openbsd

package analyze

// dirEntrySys is nothing: the entry is described by its name.
type dirEntrySys struct{} //nolint:unused // see dirEntry.sys

// list lists the entries of the directory.
func (r *dirReader) list() ([]dirEntry, error) {
	return r.listThroughOS()
}

// statEntry describes the entry e, which is not a directory.
func (r *dirReader) statEntry(e *dirEntry) (entryInfo, error) {
	return r.fstatEntry(e)
}
