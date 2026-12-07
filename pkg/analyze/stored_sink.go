package analyze

import (
	"log/slog"
	"path/filepath"
	"sync"

	"github.com/dundee/gdu/v6/pkg/fs"
)

// storedScanDir is a directory of a scan into a RecordStore.
type storedScanDir struct {
	// dir is the directory walked, which holds its entries until it is
	// closed and stored. Its parent is the walked directory of its parent.
	dir *StoredDir
	// entry is the placeholder of the directory among the entries of its
	// parent, or nil for the scanned root
	entry  *StoredDir
	totals *runningTotals
}

// storedSink stores each directory of a scan once it is closed, with its
// totals added up as the scan goes. The scanned root is returned with its
// entries; the directories below it are left to be loaded from the database
// when needed.
//
// A file with several hard links is left out of the totals, as which of its
// links the scan meets first is a matter of timing: the sink collects the
// links, and UpdateStats counts each file through the first of its links in
// tree order, as it does for a tree it computes the totals of.
type storedSink struct {
	a       *StoredAnalyzer
	scan    *scan
	pruneMu sync.Mutex

	linksMu sync.Mutex
	links   []scannedLink
}

func (s *storedSink) openDir(parent *storedScanDir, path string, root bool) (*storedScanDir, bool) {
	d := &storedScanDir{dir: newStoredDir(s.a.storage, path, nil)}
	d.dir.loaded = true
	if !root {
		d.dir.Parent = parent.dir
		d.entry = newStoredDir(s.a.storage, path, parent.dir)
		parent.dir.Dir.AddFile(d.entry)
	}
	return d, true
}

func (*storedSink) readDir(d *storedScanDir, path string, err error, entries int) {
	dir := d.dir
	dir.Files = make(fs.Files, 0, entries)
	mtime, ownUsage, dev := dirStats(path)
	dir.OwnUsage, dir.Dev = ownUsage, dev
	dir.SetMtime(mtime)
	d.totals = newRunningTotals(mtime, ownUsage)
	d.totals.setFlag(getDirFlag(err, entries))
}

func (*storedSink) resolveOptions(*storedScanDir) resolveOptions {
	return resolveOptions{browseArchives: true}
}

func (s *storedSink) addFile(d *storedScanDir, entry *fileEntry) int64 {
	if archive := entry.archive; archive != nil {
		path := filepath.Join(d.dir.GetPath(), entry.name)
		s.a.storeArchive(archive, path)
		placeholder := newStoredDir(s.a.storage, path, d.dir)
		placeholder.ItemCount, placeholder.Size, placeholder.Usage = archive.GetItemCount(), archive.GetSize(), archive.GetUsage()
		placeholder.Flag = archive.GetFlag()
		placeholder.SetMtime(archive.GetMtime())
		d.dir.Dir.AddFile(placeholder)
		d.totals.addEntry(placeholder.ItemCount, placeholder.Size, placeholder.Usage, archive.GetMtime(), placeholder.Flag, true)
		return placeholder.Usage
	}

	file := entry.item(d.dir).(*File)
	d.dir.Dir.AddFile(file)
	if file.Mli != 0 {
		s.linksMu.Lock()
		s.links = append(s.links, scannedLink{key: fs.InodeKey{Dev: d.dir.Dev, Ino: file.Mli}, file: file})
		s.linksMu.Unlock()
		d.totals.addEntry(1, 0, 0, file.GetMtime(), file.Flag, false)
	} else {
		d.totals.addEntry(1, file.Size, file.Usage, file.GetMtime(), file.Flag, false)
	}
	return file.Usage
}

func (*storedSink) fileError(d *storedScanDir) {
	d.totals.setFlag('!')
}

func (*storedSink) entriesDone(*storedScanDir) {}

func (s *storedSink) closeDir(d *storedScanDir) {
	dir := d.dir
	itemCount, size, usage, mtime, flag := d.totals.result(s.scan.filteringFiles())
	dir.ItemCount, dir.Size, dir.Usage, dir.Flag = itemCount, size, usage, flag
	dir.SetMtime(mtime)
	dir.store()
	if d.entry == nil {
		return
	}

	entry := d.entry
	entry.ItemCount, entry.Size, entry.Usage, entry.OwnUsage = dir.ItemCount, dir.Size, dir.Usage, dir.OwnUsage
	entry.Flag, entry.Dev = dir.Flag, dir.Dev
	entry.SetMtime(mtime)
	// stored, and loaded again from the database when needed
	dir.Files = nil
}

func (*storedSink) addDir(parent, child *storedScanDir) {
	dir := child.dir
	parent.totals.addEntry(dir.ItemCount, dir.Size, dir.Usage, dir.GetMtime(), dir.Flag, true)
}

// discardDir removes child from the entries of parent, which is stored only
// once it is closed.
func (s *storedSink) discardDir(parent, child *storedScanDir) {
	s.pruneMu.Lock()
	defer s.pruneMu.Unlock()
	parent.dir.Files = parent.dir.Files.Remove(child.entry)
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
