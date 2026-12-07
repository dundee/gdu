package analyze

import (
	"path/filepath"
	"sync/atomic"

	"github.com/dundee/gdu/v6/pkg/fs"
)

// sqliteDir is a directory of a scan into SQLite.
type sqliteDir struct {
	id int64
	// parentID is 0 for the scanned root
	parentID int64
	name     string
	totals   *runningTotals
	// rows are the rows of the files of the directory, stored at once when
	// they are all known
	rows []sqliteRow
	// item is the directory as stored, once it is closed
	item *SqliteItem
}

// row returns the row of the directory, once it is closed.
func (d *sqliteDir) row() sqliteRow {
	return sqliteRow{
		id:        d.id,
		parentID:  d.parentID,
		name:      d.name,
		isDir:     true,
		size:      d.item.size,
		usage:     d.item.usage,
		mtime:     d.item.mtime,
		itemCount: d.item.itemCount,
		flag:      d.item.flag,
	}
}

// sqliteSink inserts every directory and file of a scan into SQLite, totaling
// the directories as it goes. The scan numbers the rows itself, so that the
// files of a directory can be inserted before the directory: its row is
// inserted only once its totals are known, when it is added to its parent.
// A directory the scan leaves out is then never inserted.
type sqliteSink struct {
	a      *SqliteAnalyzer
	scan   *scan
	writer *sqliteWriter
	// lastID is the id of the row numbered last; ids start at 1
	lastID atomic.Int64
}

func (s *sqliteSink) nextID() int64 {
	return s.lastID.Add(1)
}

func (s *sqliteSink) openDir(parent *sqliteDir, path string, root bool) (*sqliteDir, bool) {
	dir := &sqliteDir{id: s.nextID(), name: filepath.Base(path)}
	if !root {
		dir.parentID = parent.id
	}
	mtime, ownUsage, _ := dirStats(path)
	dir.totals = newRunningTotals(mtime, ownUsage)
	return dir, true
}

func (*sqliteSink) readDir(dir *sqliteDir, _ string, err error, entries int) {
	dir.totals.setFlag(getDirFlag(err, entries))
}

func (s *sqliteSink) resolveOptions(*sqliteDir) resolveOptions {
	return resolveOptions{browseArchives: true, links: &s.scan.links}
}

func (s *sqliteSink) addFile(dir *sqliteDir, entry *fileEntry) int64 {
	mtime := entry.info.ModTime()
	if archive := entry.archive; archive != nil {
		id := s.nextID()
		dir.rows = append(dir.rows, sqliteRow{
			id:        id,
			parentID:  dir.id,
			name:      entry.name,
			isDir:     true,
			size:      archive.GetSize(),
			usage:     archive.GetUsage(),
			mtime:     mtime,
			itemCount: archive.GetItemCount(),
			flag:      archive.GetFlag(),
		})
		dir.rows = s.archiveRows(dir.rows, archive, id)
		dir.totals.addEntry(archive.GetItemCount(), archive.GetSize(), archive.GetUsage(), mtime, archive.GetFlag(), true)
		return archive.GetUsage()
	}

	// a file met through another hard link before is counted there
	size, usage := entry.info.Size(), entry.usage
	if entry.duplicate {
		size, usage = 0, 0
	}
	dir.rows = append(dir.rows, sqliteRow{
		id:        s.nextID(),
		parentID:  dir.id,
		name:      entry.name,
		size:      size,
		usage:     usage,
		mtime:     mtime,
		itemCount: 1,
		mli:       entry.link.ino,
		flag:      entry.flag,
	})
	dir.totals.addEntry(1, size, usage, mtime, entry.flag, false)
	return usage
}

func (*sqliteSink) fileError(dir *sqliteDir) {
	dir.totals.setFlag('!')
}

func (s *sqliteSink) entriesDone(dir *sqliteDir) {
	s.writer.write(dir.rows)
	dir.rows = nil
}

func (s *sqliteSink) closeDir(dir *sqliteDir) {
	itemCount, size, usage, mtime, flag := dir.totals.result(s.scan.filteringFiles())
	dir.item = &SqliteItem{
		storage:   s.a.storage,
		id:        dir.id,
		name:      dir.name,
		isDir:     true,
		size:      size,
		usage:     usage,
		mtime:     mtime,
		itemCount: itemCount,
		flag:      flag,
	}
	if dir.parentID != 0 {
		parentID := dir.parentID
		dir.item.parentID = &parentID
	}
}

func (s *sqliteSink) addDir(parent, child *sqliteDir) {
	item := child.item
	parent.totals.addEntry(item.itemCount, item.size, item.usage, item.mtime, item.flag, true)
	s.writer.write([]sqliteRow{child.row()})
}

// discardDir leaves out child, which holds no file the scan counts nor an
// entry it could not read, at any depth: no file of it was inserted, and no
// directory either, as each was left out in turn.
func (*sqliteSink) discardDir(_, _ *sqliteDir) {}

// archiveRows appends to rows the rows of the entries of a browsed archive,
// or of a directory in one, whose own row has the id parentID.
func (s *sqliteSink) archiveRows(rows []sqliteRow, archive fs.Item, parentID int64) []sqliteRow {
	archiveDir := archiveDirOf(archive)
	if archiveDir == nil {
		return rows
	}
	for _, f := range archiveDir.Files {
		if s.scan.isCancelled() {
			return rows
		}
		row := sqliteRow{
			id:        s.nextID(),
			parentID:  parentID,
			name:      f.GetName(),
			isDir:     f.IsDir(),
			size:      f.GetSize(),
			usage:     f.GetUsage(),
			mtime:     f.GetMtime(),
			itemCount: f.GetItemCount(),
			flag:      f.GetFlag(),
		}
		if !row.isDir {
			row.itemCount = 1
			row.mli = f.GetMultiLinkedInode()
		}
		rows = append(rows, row)
		if row.isDir {
			rows = s.archiveRows(rows, f, row.id)
		}
	}
	return rows
}
