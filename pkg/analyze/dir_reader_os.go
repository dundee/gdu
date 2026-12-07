//go:build darwin || netbsd || freebsd || openbsd

package analyze

import (
	"os"
)

// listThroughOS lists the entries of the directory through os, which then
// owns the descriptor.
func (r *dirReader) listThroughOS() ([]dirEntry, error) {
	r.file = os.NewFile(uintptr(r.fd), r.path)
	read, err := r.file.ReadDir(-1)
	entries := make([]dirEntry, len(read))
	for i, d := range read {
		entries[i] = dirEntry{name: d.Name(), typ: d.Type()}
	}
	return entries, err
}
