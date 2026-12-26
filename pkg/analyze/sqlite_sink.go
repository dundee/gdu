package analyze

import (
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/dundee/gdu/v6/pkg/fs"
)

// sqliteDir is a directory of a scan into SQLite.
type sqliteDir struct {
	id int64
	// parentID is 0 for the scanned root
	parentID int64
	// parent is nil for the scanned root
	parent *sqliteDir
	name   string
	totals *runningTotals
	// links are the hard-linked files of the directory
	links []sqliteLink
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

	linksMu sync.Mutex
	// links are the files with several hard links, whose rows are inserted
	// without sizes. Which of its links the scan meets first is a matter of
	// timing, so countLinks counts each file once the scan is done.
	links map[inodeKey]sqliteLink
}

// sqliteLink is a file with several hard links met by a scan.
type sqliteLink struct {
	key inodeKey
	// id, name and dir are those of the link first in tree order, and path
	// the names leading from the scanned root to dir
	id   int64
	name string
	dir  *sqliteDir
	path []string
	// size and usage are zero, unless one of the links claimed the file, the
	// only one measured
	size, usage int64
}

// before reports whether l comes before other in tree order, as
// compareTreePositions orders them.
func (l *sqliteLink) before(other *sqliteLink) bool {
	c := slices.Compare(l.path, other.path)
	return c < 0 || c == 0 && l.name < other.name
}

func (s *sqliteSink) nextID() int64 {
	return s.lastID.Add(1)
}

func (s *sqliteSink) openDir(parent *sqliteDir, path string, root bool) (*sqliteDir, bool) {
	dir := &sqliteDir{id: s.nextID(), name: filepath.Base(path)}
	if !root {
		dir.parent, dir.parentID = parent, parent.id
	}
	return dir, true
}

func (*sqliteSink) readDir(dir *sqliteDir, stat dirStat, err error, entries int) {
	dir.totals = newRunningTotals(stat.mtime, stat.ownUsage)
	dir.totals.setFlag(getDirFlag(err, entries))
}

func (s *sqliteSink) resolveOptions(*sqliteDir) resolveOptions {
	return resolveOptions{browseArchives: true, links: &s.scan.links}
}

func (s *sqliteSink) addFile(dir *sqliteDir, entry *fileEntry) int64 {
	mtime := entry.mtime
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
	size, usage := entry.size, entry.usage
	if entry.duplicate {
		size, usage = 0, 0
	}
	row := sqliteRow{
		id:        s.nextID(),
		parentID:  dir.id,
		name:      entry.name,
		size:      size,
		usage:     usage,
		mtime:     mtime,
		itemCount: 1,
		mli:       entry.link.ino,
		flag:      entry.flag,
	}
	if entry.link != (inodeKey{}) {
		// counted by countLinks
		dir.links = append(dir.links, sqliteLink{
			key: entry.link, id: row.id, name: row.name, dir: dir, size: size, usage: usage,
		})
		row.size, row.usage = 0, 0
	}
	dir.rows = append(dir.rows, row)
	dir.totals.addEntry(1, row.size, row.usage, mtime, entry.flag, false)
	return usage
}

func (*sqliteSink) fileError(dir *sqliteDir) {
	dir.totals.setFlag('!')
}

func (s *sqliteSink) entriesDone(dir *sqliteDir) {
	s.writer.write(dir.rows)
	dir.rows = nil
	s.addLinks(dir)
}

// addLinks records the hard-linked files of dir, keeping of each the link
// first in tree order.
func (s *sqliteSink) addLinks(dir *sqliteDir) {
	if len(dir.links) == 0 {
		return
	}
	var path []string
	for d := dir; d.parent != nil; d = d.parent {
		path = append(path, d.name)
	}
	slices.Reverse(path)

	s.linksMu.Lock()
	defer s.linksMu.Unlock()
	for _, link := range dir.links {
		link.path = path
		if seen, ok := s.links[link.key]; ok {
			size, usage := link.size+seen.size, link.usage+seen.usage
			if seen.before(&link) {
				link = seen
			}
			link.size, link.usage = size, usage
		}
		s.links[link.key] = link
	}
	dir.links = nil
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

// countLinks counts each hard-linked file through the first of its links in
// tree order, as an in-memory scan does: in the row of that link and in the
// directories above it. It is called once the rows of the scan are inserted.
func (s *sqliteSink) countLinks() error {
	deltas := make(map[int64]linkDelta)
	for _, link := range s.links {
		deltas[link.id] = linkDelta{size: link.size, usage: link.usage}
		for dir := link.dir; dir != nil; dir = dir.parent {
			delta := deltas[dir.id]
			delta.size += link.size
			delta.usage += link.usage
			deltas[dir.id] = delta
			if dir.parent == nil {
				dir.item.size += link.size
				dir.item.usage += link.usage
			}
		}
	}
	return s.a.storage.addSizes(deltas)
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
