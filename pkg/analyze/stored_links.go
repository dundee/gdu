package analyze

import (
	"log/slog"
	"slices"
	"strings"

	"github.com/dundee/gdu/v6/pkg/fs"
)

// scannedTotals tells what the totals a scan stored leave for UpdateStats to
// count. They hold for the filtering of files they were computed with.
type scannedTotals struct {
	filteringFiles bool
	// links are the files with several hard links the scan met, left out
	// of the totals
	links []scannedLink
}

// scannedLink is a file with several hard links met by a scan. Its parent is
// the directory walked, whose parents are the directories walked in turn, up
// to the scanned root.
type scannedLink struct {
	key  fs.InodeKey
	file *File
}

// linkDelta is what counting hard-linked files adds to the totals of a
// directory.
type linkDelta struct {
	size, usage int64
}

// countScannedLinks counts in the totals of the tree topped by f, just
// scanned, the hard-linked files the scan left out of them. Each file is
// counted through the first of its links in tree order, the order in which
// updateStats meets them, unless links holds one of them already. Only the
// directories whose totals change are stored again.
func (f *StoredDir) countScannedLinks(scanned []scannedLink, links *fs.HardLinks) {
	positions := make([][]string, len(scanned))
	order := make([]int, len(scanned))
	for i := range scanned {
		positions[i] = treePosition(scanned[i].file, f)
		order[i] = i
	}
	slices.SortFunc(order, func(a, b int) int {
		return compareTreePositions(positions[a], positions[b])
	})

	deltas := make(map[*StoredDir]*linkDelta)
	for _, i := range order {
		link := scanned[i]
		if !links.Add(link.key, link.file) {
			continue
		}
		for dir := link.file.Parent.(*StoredDir); ; dir = dir.Parent.(*StoredDir) {
			delta := deltas[dir]
			if delta == nil {
				delta = &linkDelta{}
				deltas[dir] = delta
			}
			delta.size += link.file.Size
			delta.usage += link.file.Usage
			if dir == f {
				break
			}
		}
	}

	entries := make(map[string]*StoredDir)
	for _, file := range f.Files {
		if dir, ok := file.(*StoredDir); ok {
			entries[dir.GetName()] = dir
		}
	}
	for dir, delta := range deltas {
		if dir == f {
			f.Size += delta.size
			f.Usage += delta.usage
			f.store()
			continue
		}
		if dir.Parent == f {
			if entry := entries[dir.GetName()]; entry != nil {
				entry.Size += delta.size
				entry.Usage += delta.usage
			}
		}
		f.addToRecord(dir.GetPath(), delta)
	}
}

// addToRecord adds delta to the totals of the stored directory at path.
func (f *StoredDir) addToRecord(path string, delta *linkDelta) {
	record, err := f.storage.loadRecord(path)
	if err != nil {
		slog.Warn("loading directory to count hard links", "path", path, "err", err)
		f.storage.failed.Store(true)
		return
	}
	record.Size += delta.size
	record.Usage += delta.usage
	if err := f.storage.storeRecord(path, record); err != nil {
		slog.Warn("storing directory", "path", path, "err", err)
	}
}

// treePosition returns the names leading from root, the scanned root, to the
// walked file, the file's own last.
func treePosition(file *File, root *StoredDir) []string {
	var names []string
	for item := fs.Item(file); item != fs.Item(root); item = item.GetParent() {
		names = append(names, item.GetName())
	}
	slices.Reverse(names)
	return names
}

// compareTreePositions orders files as updateStats meets them: the files of
// a directory, in name order, before its subdirectories, in name order.
func compareTreePositions(a, b []string) int {
	for i := 0; ; i++ {
		aFile, bFile := i == len(a)-1, i == len(b)-1
		if aFile != bFile {
			if aFile {
				return -1
			}
			return 1
		}
		if c := strings.Compare(a[i], b[i]); c != 0 || aFile {
			return c
		}
	}
}
