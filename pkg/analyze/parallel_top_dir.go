package analyze

import (
	"context"
	"path/filepath"
	"sync"
)

var _ Analyzer = (*TopDirAnalyzer)(nil)

// TopDirAnalyzer implements Analyzer
// It doesn't return the full directory structure, only the top level directory,
// thus is suitable only for non-interactive mode.
// It keeps only the totals of the directories below the top level.
type TopDirAnalyzer struct {
	BaseAnalyzer
	progress topDirProgress
}

// The walk adds all files of the root before starting its subdirectories.
// From then on, Files[firstDir:] holds directories in completion order.
type topDirProgress struct {
	mu       sync.Mutex
	root     *SimpleDir
	firstDir int
}

// CompletedDirs returns the number of top-level directories kept so far and
// a copy of the last one, or zero values outside a scan. Sizes are provisional:
// hard-linked files below the root are counted only after the walk.
func (a *TopDirAnalyzer) CompletedDirs() (int, SimpleFile) {
	p := &a.progress
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.root == nil || len(p.root.Files) == p.firstDir {
		return 0, SimpleFile{}
	}
	dirs := p.root.Files[p.firstDir:]
	return len(dirs), dirs[len(dirs)-1]
}

// CreateTopDirAnalyzer returns Analyzer
func CreateTopDirAnalyzer() *TopDirAnalyzer {
	a := &TopDirAnalyzer{}
	a.Init()
	return a
}

// AnalyzeDir analyzes given path
func (a *TopDirAnalyzer) AnalyzeDir(ctx context.Context, path string, opts Options) Node {
	s := a.begin(ctx, opts)
	sink := &topDirSink{topDirProgress: &a.progress, scan: s, links: map[inodeKey]topDirLink{}}
	root := walkTree[*topDirNode](&a.BaseAnalyzer, s, sink, path, true).dir
	// Stop exposing the entries before countLinks changes them in place.
	sink.mu.Lock()
	sink.root = nil
	sink.mu.Unlock()
	sink.countLinks(root)
	return root
}

// topDirNode is a directory of a top-dir scan: the scanned root, listing its
// entries, or a directory below it, keeping only its totals.
type topDirNode struct {
	// dir is set for the root, and totals for the others
	dir    *SimpleDir
	totals *runningTotals
	name   string
	// top is the direct child of the root which is, or holds, this directory.
	// Its slot in the root's entries is set when that subtree completes.
	top  *topDirNode
	slot int
	// links are the hard-linked files of the directory, unless it is the root
	links []topDirLink
}

// topDirLink is a hard-linked file met below the scanned root.
type topDirLink struct {
	key inodeKey
	// top is the first, by name, of the entries of the root holding a link,
	// where an in-memory scan counts the file
	top *topDirNode
	// size and usage are what the file adds to top: zero, unless one of the
	// links below the root claimed the file
	size, usage int64
}

// topDirSink lists the entries of the scanned root, with the totals of each
// of its subdirectories.
type topDirSink struct {
	scan *scan
	// The progress lock guards the entries of the root, to which its
	// subdirectories are added by the goroutines walking them, and links.
	*topDirProgress
	// links are the hard-linked files met below the root. Which of its links
	// the walk meets first is a matter of timing, so countLinks adds each
	// file to the totals once the walk is done.
	links map[inodeKey]topDirLink
}

func (s *topDirSink) openDir(parent *topDirNode, path string, root bool) (*topDirNode, bool) {
	if !root {
		child := &topDirNode{name: filepath.Base(path), top: parent.top}
		if parent.dir != nil {
			child.top = child
		}
		return child, true
	}
	return &topDirNode{dir: &SimpleDir{
		SimpleFile: SimpleFile{Name: filepath.Base(path), IsDir: true, ItemCount: 1},
		BasePath:   filepath.Dir(path),
	}}, true
}

func (s *topDirSink) readDir(node *topDirNode, stat dirStat, err error, entries int) {
	mtime, ownUsage := stat.mtime, stat.ownUsage
	if node.dir == nil {
		node.totals = newRunningTotals(mtime, ownUsage)
		node.totals.setFlag(getDirFlag(err, entries))
		return
	}
	node.dir.Flag = getDirFlag(err, entries)
	node.dir.Mtime, node.dir.OwnUsage = mtime, ownUsage
	node.dir.Files = make([]SimpleFile, 0, entries)
}

func (s *topDirSink) resolveOptions(node *topDirNode) resolveOptions {
	if node.dir != nil {
		// Files of the root are listed one by one, so each is measured even
		// when another link to it is counted instead.
		return resolveOptions{}
	}
	return resolveOptions{links: &s.scan.links}
}

func (s *topDirSink) addFile(node *topDirNode, entry *fileEntry) int64 {
	if node.dir == nil {
		usage, size := entry.usage, entry.size
		if entry.duplicate {
			usage, size = 0, 0
		}
		counted := usage
		if entry.link != (inodeKey{}) {
			// added to the totals by countLinks
			node.links = append(node.links, topDirLink{key: entry.link, top: node.top, size: size, usage: usage})
			size, usage = 0, 0
		}
		node.totals.addEntry(1, size, usage, entry.mtime, entry.flag, false)
		return counted
	}

	file := SimpleFile{
		Name:      entry.name,
		Mtime:     entry.mtime,
		Flag:      entry.flag,
		Size:      entry.size,
		Usage:     entry.usage,
		Symlink:   entry.symlink,
		ItemCount: 1,
	}
	if entry.link != (inodeKey{}) {
		file.alreadyCounted = !s.scan.links.claim(entry.link)
	}
	// Until entriesDone publishes the root only its own walker can see it.
	node.dir.Files = append(node.dir.Files, file)
	if file.alreadyCounted {
		return 0
	}
	return file.Usage
}

func (s *topDirSink) fileError(node *topDirNode) {
	if node.dir == nil {
		node.totals.setFlag('!')
		return
	}
	node.dir.Flag = '!'
}

func (s *topDirSink) entriesDone(node *topDirNode) {
	if node.dir != nil {
		s.mu.Lock()
		s.root, s.firstDir = node.dir, len(node.dir.Files)
		s.mu.Unlock()
		return
	}
	if len(node.links) == 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, link := range node.links {
		if seen, ok := s.links[link.key]; ok {
			if seen.top.name < link.top.name {
				link.top = seen.top
			}
			link.size += seen.size
			link.usage += seen.usage
		}
		s.links[link.key] = link
	}
	node.links = nil
}

// countLinks adds each hard-linked file met below the root to the entry of the
// root holding the first of its links.
func (s *topDirSink) countLinks(root *SimpleDir) {
	for _, link := range s.links {
		if slot := link.top.slot; slot != 0 {
			dir := &root.Files[slot-1]
			dir.Size += link.size
			dir.Usage += link.usage
		}
	}
}

func (s *topDirSink) closeDir(*topDirNode) {}

func (s *topDirSink) addDir(parent, child *topDirNode) {
	itemCount, size, usage, mtime, flag := child.totals.result(s.scan.filteringFiles())
	if parent.dir == nil {
		parent.totals.addEntry(itemCount, size, usage, mtime, flag, true)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	parent.dir.Files = append(parent.dir.Files, SimpleFile{
		Name:      child.name,
		Mtime:     mtime,
		Flag:      flag,
		Size:      size,
		Usage:     usage,
		ItemCount: itemCount,
		IsDir:     true,
	})
	// A link can retain the child until countLinks. Keep its position,
	// not a pointer into a slice that is still growing. Zero means absent.
	child.slot = len(parent.dir.Files)
	child.totals = nil
}

func (*topDirSink) discardDir(*topDirNode, *topDirNode) {}
