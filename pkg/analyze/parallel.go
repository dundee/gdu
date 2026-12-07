package analyze

import (
	"cmp"
	"context"
	"os"
	"path/filepath"
	"slices"
	"sync"

	"github.com/dundee/gdu/v6/pkg/fs"
)

var _ Analyzer = (*ParallelAnalyzer)(nil)

// ParallelAnalyzer implements Analyzer
type ParallelAnalyzer struct {
	BaseAnalyzer
}

// CreateAnalyzer returns Analyzer
func CreateAnalyzer() *ParallelAnalyzer {
	a := &ParallelAnalyzer{}
	a.Init()
	return a
}

// AnalyzeDir analyzes given path
func (a *ParallelAnalyzer) AnalyzeDir(ctx context.Context, path string, opts Options) Node {
	return a.analyzeTree(ctx, path, opts, true)
}

// analyzeTree scans path into an in-memory tree, in parallel or in sequence.
func (a *BaseAnalyzer) analyzeTree(ctx context.Context, path string, opts Options, parallel bool) Node {
	s := a.begin(ctx, opts)
	return walkTree[*Dir](a, s, newTreeSink(a), path, parallel)
}

// treeSink builds the in-memory tree of a scan. A directory is added to its
// parent once it is complete; the root can be previewed during the scan.
type treeSink struct {
	a       *BaseAnalyzer
	preview *preview
}

func newTreeSink(a *BaseAnalyzer) *treeSink {
	return &treeSink{a: a, preview: &preview{}}
}

// shared returns the lock to hold while changing dir: the preview's for the
// root, which the preview reads, and none for any other directory, which is
// changed only by the goroutine walking it until it is complete.
func (s *treeSink) shared(dir *Dir) sync.Locker {
	if dir == s.preview.root {
		return &s.preview.mu
	}
	return noLock{}
}

func (s *treeSink) openDir(parent *Dir, path string, root bool) (*Dir, bool) {
	dir := &Dir{
		File:      &File{Name: filepath.Base(path)},
		ItemCount: 1,
	}
	if root {
		dir.BasePath = filepath.Dir(path)
		s.preview.root = dir
		s.a.setCurrentDir(s.preview)
	} else {
		dir.Parent = parent
	}
	return dir, true
}

func (s *treeSink) readDir(dir *Dir, stat dirStat, err error, entries int) {
	lock := s.shared(dir)
	lock.Lock()
	defer lock.Unlock()
	dir.Flag = getDirFlag(err, entries)
	dir.Files = make(fs.Files, 0, entries)
	dir.OwnUsage, dir.Dev = stat.ownUsage, stat.dev
	dir.SetMtime(stat.mtime)
}

func (*treeSink) resolveOptions(*Dir) resolveOptions {
	return resolveOptions{browseArchives: true}
}

func (s *treeSink) addFile(dir *Dir, entry *fileEntry) int64 {
	item := entry.item(dir)
	lock := s.shared(dir)
	lock.Lock()
	defer lock.Unlock()
	dir.AddFile(item)
	return item.GetUsage()
}

func (s *treeSink) fileError(dir *Dir) {
	lock := s.shared(dir)
	lock.Lock()
	defer lock.Unlock()
	dir.SetFlag('!')
}

func (*treeSink) entriesDone(*Dir) {}

// closeDir sorts dir's subdirectories by name. addDir appends each one as its
// walk finishes, and the totals charge a hard-linked file to the first of its
// links in that list. os.ReadDir already returns entries in name order, so
// this is the order a sequential walk would have attached them.
func (s *treeSink) closeDir(dir *Dir) {
	// The root is already visible to a preview, which reads its entries.
	// A directory below it is not attached yet, so only its own walk touches it.
	if dir == s.preview.root {
		s.preview.mu.Lock()
		defer s.preview.mu.Unlock()
	}

	start := len(dir.Files)
	for start > 0 {
		if _, ok := dir.Files[start-1].(*Dir); !ok {
			break
		}
		start--
	}
	subs := dir.Files[start:]
	slices.SortFunc(subs, func(a, b fs.Item) int {
		return cmp.Compare(a.GetName(), b.GetName())
	})
}

// addDir attaches child to its parent, which the goroutines closing its
// subdirectories may do at once. closeDir sorts them by name once they all
// have been attached.
func (s *treeSink) addDir(parent, child *Dir) {
	s.preview.mu.Lock()
	defer s.preview.mu.Unlock()
	parent.AddFile(child)
}

func (*treeSink) discardDir(*Dir, *Dir) {}

// noLock is the lock of what no one shares.
type noLock struct{}

func (noLock) Lock()   {}
func (noLock) Unlock() {}

func getDirFlag(err error, items int) rune {
	switch {
	case err != nil:
		return '!'
	case items == 0:
		return 'e'
	default:
		return ' '
	}
}

func getFlag(f os.FileInfo) rune {
	return flagOfMode(f.Mode())
}

// flagOfMode returns the flag of a file of the given mode.
func flagOfMode(mode os.FileMode) rune {
	if mode&os.ModeSymlink != 0 || mode&os.ModeSocket != 0 {
		return '@'
	}
	return ' '
}
