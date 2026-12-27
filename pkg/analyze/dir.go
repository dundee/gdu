package analyze

import (
	"iter"
	"path/filepath"
	"slices"
	"sort"
	"time"

	"github.com/dundee/gdu/v6/pkg/fs"
)

// dirType is what GetType returns for a directory.
const dirType = "Directory"

// EmptyDirSize is the apparent size gdu assigns to a directory that has no
// counted children. It is a fixed sentinel (not the real filesystem block
// size) written by updateStats, SimpleDir.UpdateStats and the parallel top-dir
// analyzer, and recognised again on import. Keep every producer and consumer
// of this value referencing this constant so they can never drift apart. It is
// an apparent size only; it never affects disk usage.
const EmptyDirSize int64 = 512

// dirTotals is the aggregate of a directory's counted children, before gdu's
// empty-directory rule is applied.
//
// itemCount includes the directory itself, so it starts at 1. entries is the
// number of children that were counted, and hasFiles records whether any of
// them was not itself a directory. ownUsage is the disk usage of the directory
// itself (see Dir.OwnUsage), which is read from the filesystem, never assumed:
// a small directory on XFS, for example, occupies no block of its own.
type dirTotals struct {
	size      int64
	usage     int64
	itemCount int64
	ownUsage  int64
	entries   int
	hasFiles  bool
}

// resolveDirStats applies gdu's empty-directory rule to a directory's
// aggregated child totals.
//
// A directory that counted no children — or, when file filtering is active,
// one whose entries are all themselves empty directories — reports EmptyDirSize
// as its apparent size and collapses to a single item. Its disk usage is never
// collapsed: every directory is charged the blocks it really occupies, as du
// does, so a tree of empty directories costs what those directories allocate.
//
// This is the single definition of that rule. Every analyzer must route through
// it, otherwise the numbers gdu reports depend on which analyzer produced them.
func resolveDirStats(totals dirTotals, filteringFiles bool) (itemCount, size, usage int64) {
	onlyEmptyDirs := !totals.hasFiles && filteringFiles &&
		totals.itemCount == int64(totals.entries+1)

	usage = totals.usage + totals.ownUsage
	if totals.entries == 0 || onlyEmptyDirs {
		return 1, totals.size + EmptyDirSize, usage
	}
	return totals.itemCount, totals.size, usage
}

// aggregateDirEntries folds the stats of entries into the totals their parent
// directory should report, and returns the parent's mtime and flag updated from
// its children. mtime and flag are seeded with the parent's current values.
//
// A file with several hard links is counted by the first of its links added
// to links; its entries lie on the device dev.
func aggregateDirEntries(
	entries fs.Files,
	mtime time.Time,
	flag rune,
	dev uint64,
	links *fs.HardLinks,
	filteringFiles bool,
) (totals dirTotals, newMtime time.Time, newFlag rune) {
	totals = dirTotals{itemCount: 1, entries: len(entries)}
	// compared with the mtimes of files as they are kept, so that no
	// time.Time is made for a file that is not the newest
	latest := mtimeKeyOf(mtime)

	for _, entry := range entries {
		if f, ok := entry.(*File); ok {
			size, usage := f.Size, f.Usage
			if f.Mli != 0 && !links.Add(fs.InodeKey{Dev: f.deviceIn(dev), Ino: f.Mli}, f) {
				size, usage = 0, 0
			}
			totals.size += size
			totals.usage += usage
			totals.itemCount++
			totals.hasFiles = true
			if key := f.mtimeKey(); key.after(latest) {
				latest, mtime = key, f.GetMtime()
			}
			if (f.Flag == '!' || f.Flag == '.') && flag != '!' {
				flag = '.'
			}
			continue
		}

		count, size, usage := totalsOf(entry, links, filteringFiles)
		if ino := entry.GetMultiLinkedInode(); ino != 0 && !entry.IsDir() &&
			!links.Add(fs.InodeKey{Dev: dev, Ino: ino}, entry) {
			size, usage = 0, 0
		}
		totals.size += size
		totals.usage += usage
		totals.itemCount += count

		if entryMtime := entry.GetMtime(); entryMtime.After(mtime) {
			latest, mtime = mtimeKeyOf(entryMtime), entryMtime
		}

		if !entry.IsDir() {
			totals.hasFiles = true
		}

		switch entry.GetFlag() {
		case '!', '.':
			if flag != '!' {
				flag = '.'
			}
		}
	}

	return totals, mtime, flag
}

// Dir is a directory of an analyzed tree. Like File, it is kept small: what
// few directories have is kept apart.
type Dir struct {
	*File
	BasePath  string
	Files     fs.Files
	ItemCount int64
	// OwnUsage is the disk usage of the blocks allocated to the directory
	// itself, excluding its entries.
	OwnUsage int64
	// Dev is the device the directory and its files lie on, which tells
	// hard-linked files on different filesystems apart.
	Dev   uint64
	extra *dirExtra
}

// dirExtra holds what only some directories have.
type dirExtra struct {
	// links is the index of the hard-linked files of the tree, kept by the
	// directory topping the tree when its totals are computed
	links *fs.HardLinks
	// statsFromJSON is set for a directory read from an export, whose totals
	// are the exported ones
	statsFromJSON bool
}

func (f *Dir) extraFields() *dirExtra {
	if f.extra == nil {
		f.extra = &dirExtra{}
	}
	return f.extra
}

// snapshotDir returns a copy of the tree topped by source, which no one may
// change meanwhile.
func snapshotDir(source *Dir, parent fs.Item) *Dir {
	snapshot := &Dir{
		File:      snapshotFile(source.File, parent),
		BasePath:  source.BasePath,
		Files:     make(fs.Files, 0, len(source.Files)),
		ItemCount: source.ItemCount,
		OwnUsage:  source.OwnUsage,
		Dev:       source.Dev,
	}
	for _, child := range source.Files {
		snapshot.Files = append(snapshot.Files, snapshotItem(child, snapshot))
	}
	return snapshot
}

func snapshotItem(source, parent fs.Item) fs.Item {
	switch item := source.(type) {
	case *ZipDir:
		snapshot := &ZipDir{Dir: snapshotDir(item.Dir, parent), zipPath: item.zipPath}
		reparentSnapshotChildren(snapshot.Dir, snapshot)
		return snapshot
	case *TarDir:
		snapshot := &TarDir{Dir: snapshotDir(item.Dir, parent), tarPath: item.tarPath}
		reparentSnapshotChildren(snapshot.Dir, snapshot)
		return snapshot
	case *ZipFile:
		return &ZipFile{
			File:      snapshotFile(item.File, parent),
			zipPath:   item.zipPath,
			inZipPath: item.inZipPath,
		}
	case *TarFile:
		return &TarFile{
			File:      snapshotFile(item.File, parent),
			tarPath:   item.tarPath,
			inTarPath: item.inTarPath,
		}
	case *Dir:
		return snapshotDir(item, parent)
	case *File:
		return snapshotFile(item, parent)
	}

	if source.IsDir() {
		snapshot := &Dir{
			File:      snapshotFile(source, parent),
			Files:     make(fs.Files, 0),
			ItemCount: source.GetItemCount(),
		}
		for child := range source.GetFiles(fs.SortByName, fs.SortAsc) {
			snapshot.Files = append(snapshot.Files, snapshotItem(child, snapshot))
		}
		return snapshot
	}
	return snapshotFile(source, parent)
}

func reparentSnapshotChildren(dir *Dir, parent fs.Item) {
	for _, child := range dir.Files {
		setParent(child, parent)
	}
}

func snapshotFile(source, parent fs.Item) *File {
	if file, ok := source.(*File); ok {
		snapshot := *file
		snapshot.Parent = parent
		if file.extra != nil {
			extra := *file.extra
			snapshot.extra = &extra
		}
		return &snapshot
	}
	snapshot := &File{
		Parent: parent,
		Name:   source.GetName(),
		Size:   source.GetSize(),
		Usage:  source.GetUsage(),
		Mli:    source.GetMultiLinkedInode(),
		Flag:   source.GetFlag(),
	}
	snapshot.SetMtime(source.GetMtime())
	return snapshot
}

// AddFile add item to files
func (f *Dir) AddFile(item fs.Item) {
	f.Files = append(f.Files, item)
}

// SetFlag updates the directory flag while preserving snapshot consistency.
func (f *Dir) SetFlag(flag rune) {
	f.Flag = flag
}

// SetStatsFromJSON marks directory statistics decoded from an export as authoritative.
func (f *Dir) SetStatsFromJSON() {
	f.extraFields().statsFromJSON = true
}

// HasEmptyDirPlaceholderStats reports whether this directory's stats are
// indistinguishable from the placeholder updateStats produces for a directory
// with no counted children (see EmptyDirSize). Such stats carry no information
// worth pinning from an import: recomputation reproduces exactly the same
// values, so callers should let updateStats run rather than preserving them.
//
// The items == 1 check is load-bearing: a depth-truncated directory that held
// real content always exports with ItemCount >= 2, so it can never be mistaken
// for a placeholder and its stats are always preserved.
func (f *Dir) HasEmptyDirPlaceholderStats() bool {
	return f.Size == EmptyDirSize && f.Usage == f.OwnUsage && f.ItemCount == 1
}

// GetFiles returns all files in directory as a sorted iterator
func (f *Dir) GetFiles(sortBy fs.SortBy, order fs.SortOrder) iter.Seq[fs.Item] {
	return func(yield func(fs.Item) bool) {
		sorted := slices.Clone(f.Files)
		sortFiles(sorted, sortBy, order)

		for _, item := range sorted {
			if !yield(item) {
				return
			}
		}
	}
}

// GetType returns name type of item
func (f *Dir) GetType() string {
	return dirType
}

// GetItemCount returns number of files in dir
func (f *Dir) GetItemCount() int64 {
	return f.ItemCount
}

// IsDir returns true for dir
func (f *Dir) IsDir() bool {
	return true
}

// GetPath returns absolute path of the file
func (f *Dir) GetPath() string {
	if f.BasePath != "" {
		return filepath.Join(f.BasePath, f.Name)
	}
	if f.Parent != nil {
		return filepath.Join(f.Parent.GetPath(), f.Name)
	}
	return f.Name
}

// itemStats returns item count, apparent usage and real usage of this dir
func (f *Dir) itemStats(links *fs.HardLinks, filteringFiles bool) (itemCount, size, usage int64) {
	// a skipped subvolume is its own scope, whatever was scanned inside never
	// counts for the parent
	if f.Flag == snapshotFlag {
		return 1, 0, 0
	}
	f.updateStats(links, filteringFiles)
	return f.GetItemCount(), f.GetSize(), f.GetUsage()
}

// UpdateStats computes the totals of the tree topped by the directory, which
// keeps the index of its hard-linked files, and returns the index.
func (f *Dir) UpdateStats(filteringFiles bool) *fs.HardLinks {
	links := fs.NewHardLinks()
	f.updateStats(links, filteringFiles)
	f.extraFields().links = links
	return links
}

// updateStats recursively updates size and item count
func (f *Dir) updateStats(links *fs.HardLinks, filteringFiles bool) {
	if f.extra != nil && f.extra.statsFromJSON {
		return
	}
	// a skipped subvolume stays a zero sized placeholder, not an empty dir
	if f.Flag == snapshotFlag {
		return
	}

	totals, mtime, flag := aggregateDirEntries(f.Files, f.GetMtime(), f.Flag, f.Dev, links, filteringFiles)

	f.SetMtime(mtime)
	f.Flag = flag
	totals.ownUsage = f.OwnUsage
	f.ItemCount, f.Size, f.Usage = resolveDirStats(totals, filteringFiles)
}

// RemoveFile removes item from dir, updates size and item count
func (f *Dir) RemoveFile(item fs.Item) {
	f.Files = f.Files.Remove(item)

	removeFromTotals(f, item)
}

// adjustStats adds the deltas to the totals of the directory alone. It is
// updated under its own lock, so readers calling GetSize, GetUsage or
// GetItemCount see consistent totals.
func (f *Dir) adjustStats(itemCount, size, usage int64) {
	f.ItemCount += itemCount
	f.Size += size
	f.Usage += usage
}

// hardLinks returns the index of the hard-linked files kept by the directory,
// if it topped a tree whose totals were computed.
func (f *Dir) hardLinks() *fs.HardLinks {
	if f.extra == nil {
		return nil
	}
	return f.extra.links
}

// device returns the device the directory lies on.
func (f *Dir) device() uint64 {
	return f.Dev
}

// sortFiles sorts files in place according to sortBy and order
func sortFiles(files fs.Files, sortBy fs.SortBy, order fs.SortOrder) {
	var sorter sort.Interface
	switch sortBy {
	case fs.SortByName:
		sorter = fs.ByName(files)
	case fs.SortByItemCount:
		sorter = fs.ByItemCount(files)
	case fs.SortByMtime:
		sorter = fs.ByMtime(files)
	case fs.SortByApparentSize:
		sorter = fs.ByApparentSize(files)
	case fs.SortBySize:
		sorter = files
	}

	if order == fs.SortDesc {
		sort.Sort(sort.Reverse(sorter))
	} else {
		sort.Sort(sorter)
	}
}
