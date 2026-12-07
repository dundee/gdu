package analyze

import (
	"log/slog"
	"path/filepath"
	"slices"
	"sync"

	"github.com/dundee/gdu/v6/pkg/fs"
)

// storedSink stores each directory of a scan as soon as its entries are
// known. The scanned root is returned with its entries; the directories
// below it are left to be loaded from the database when needed.
type storedSink struct {
	a       *StoredAnalyzer
	root    *StoredDir
	pruneMu sync.Mutex
}

func (s *storedSink) openDir(parent *StoredDir, path string, root bool) (*StoredDir, bool) {
	if !root {
		parent.Dir.AddFile(newStoredDir(s.a.storage, path, parent))
	}
	dir := newStoredDir(s.a.storage, path, nil)
	dir.loaded = true
	dir.ItemCount = 1
	if root {
		s.root = dir
	}
	return dir, true
}

func (*storedSink) readDir(dir *StoredDir, path string, err error, entries int) {
	dir.Flag = getDirFlag(err, entries)
	dir.Files = make(fs.Files, 0, entries)
	dir.Mtime, dir.OwnUsage, dir.Dev = dirStats(path)
}

func (*storedSink) resolveOptions(*StoredDir) resolveOptions {
	return resolveOptions{browseArchives: true}
}

func (s *storedSink) addFile(dir *StoredDir, entry *fileEntry) int64 {
	if entry.archive != nil {
		path := filepath.Join(dir.GetPath(), entry.name)
		s.a.storeArchive(entry.archive, path)
		dir.Dir.AddFile(newStoredDir(s.a.storage, path, dir))
		return entry.archive.GetUsage()
	}
	file := entry.item(dir)
	dir.Dir.AddFile(file)
	return file.GetUsage()
}

func (*storedSink) fileError(dir *StoredDir) {
	dir.SetFlag('!')
}

func (s *storedSink) entriesDone(dir *StoredDir) {
	if err := s.a.storage.storeRecord(dir.GetPath(), dir.record()); err != nil {
		slog.Warn("storing directory", "path", dir.GetPath(), "err", err)
	}
	if dir != s.root {
		// stored, and loaded again from the database when needed
		dir.Files = nil
	}
}

func (*storedSink) closeDir(*StoredDir) {}

func (*storedSink) addDir(_, _ *StoredDir) {}

func (s *storedSink) discardDir(parent, child *StoredDir) {
	s.pruneMu.Lock()
	defer s.pruneMu.Unlock()

	// The scanned root stays loaded and has an in-memory placeholder for each
	// child. Nested directories have already released their entries, so update
	// their persisted parent record as well.
	for _, entry := range parent.Files {
		if entry.IsDir() && entry.GetName() == child.GetName() {
			parent.Files = parent.Files.Remove(entry)
			break
		}
	}

	record, err := s.a.storage.loadRecord(parent.GetPath())
	if err != nil {
		slog.Warn("loading directory to remove filtered child", "path", parent.GetPath(), "err", err)
		s.a.storage.failed.Store(true)
		return
	}
	record.Entries = slices.DeleteFunc(record.Entries, func(entry storedEntry) bool {
		return entry.Dir && entry.Name == child.GetName()
	})
	if err := s.a.storage.storeRecord(parent.GetPath(), record); err != nil {
		slog.Warn("storing directory without filtered child", "path", parent.GetPath(), "err", err)
	}
}

// storeArchive stores the directories of a browsed archive lying at path, so
// that they load like any other stored directory.
func (a *StoredAnalyzer) storeArchive(dir fs.Item, path string) {
	record := &storedRecord{
		Type:      dir.GetType(),
		Flag:      dir.GetFlag(),
		Size:      dir.GetSize(),
		Usage:     dir.GetUsage(),
		ItemCount: dir.GetItemCount(),
		Mtime:     dir.GetMtime(),
	}
	for entry := range dir.GetFiles(fs.SortByName, fs.SortAsc) {
		name := entry.GetName()
		// names inside an archive are whatever its author chose; joined to the
		// archive path, "..", "/" or "a/b" would name another record
		if !isPathElement(name) {
			slog.Warn("skipping archive entry", "name", name, "archive", path)
			continue
		}
		if entry.IsDir() {
			record.Entries = append(record.Entries, storedEntry{Name: name, Dir: true})
			a.storeArchive(entry, filepath.Join(path, name))
			continue
		}
		record.Entries = append(record.Entries, entryOf(entry))
	}
	if err := a.storage.storeRecord(path, record); err != nil {
		slog.Warn("storing archive directory", "path", path, "err", err)
	}
}
