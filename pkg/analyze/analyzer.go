package analyze

import (
	"context"
	"log/slog"
	"os"
	"sync"
	"sync/atomic"

	"github.com/dundee/gdu/v6/pkg/analyze/internal/extent"
)

// BaseAnalyzer provides what all analyzers have in common: the progress of
// the running scan, and the tree it has built so far.
type BaseAnalyzer struct {
	progressItemCount       atomic.Int64
	progressTotalUsage      atomic.Int64
	progressCurrentItemName atomic.Value
	preview                 atomic.Pointer[preview]
}

// preview is the tree an in-memory scan is building, readable while it is
// built. mu guards what the walk changes in it concurrently: the root, and
// the attaching of a complete directory to its parent. Any other directory is
// changed only by the goroutine walking it, before it is attached, and no
// more once it is.
type preview struct {
	mu   sync.Mutex
	root *Dir
}

// Init initializes the BaseAnalyzer
func (a *BaseAnalyzer) Init() {
	a.progressCurrentItemName.Store("")
}

// sharedUsageMeter splits the disk usage of a file into the bytes it alone
// owns and those it shares with other files, see extent.Meter.
type sharedUsageMeter interface {
	Measure(path string, info os.FileInfo, usage int64) (exclusive, shared int64)
}

// newSharedUsageMeter returns the meter of a scan with exclusive size on. It
// is a variable so that tests can measure files the way a filesystem with
// shared extents would.
var newSharedUsageMeter = func() sharedUsageMeter { return &extent.Meter{} }

// scan is one run of an analyzer: its options, and what it keeps while it
// runs.
type scan struct {
	// ctx stops the scan when cancelled
	ctx  context.Context
	opts Options
	// filtering is opts.FilteringFiles(), which resolveFile checks for every
	// file before trying each filter
	filtering bool
	// extents is nil unless exclusive size is on
	extents sharedUsageMeter
	// links counts hard-linked files once, for the analyzers that total as
	// they scan
	links linkTracker
	// root is the absolute path of the scanned directory, with the symlinks of
	// its own path resolved, so that a symlink met in the scan can be told
	// whether it points into the tree being scanned. It is empty unless
	// symlinks are followed.
	root string
}

// begin starts a scan with opts, which cancelling ctx stops, and resets the
// progress.
func (a *BaseAnalyzer) begin(ctx context.Context, opts Options) *scan {
	a.progressItemCount.Store(0)
	a.progressTotalUsage.Store(0)
	a.progressCurrentItemName.Store("")
	a.preview.Store(nil)

	s := &scan{ctx: ctx, opts: opts, filtering: opts.FilteringFiles()}
	if s.opts.IgnoreDir == nil {
		s.opts.IgnoreDir = func(string, string) bool { return false }
	}
	if opts.ExclusiveSize {
		s.extents = newSharedUsageMeter()
	}
	return s
}

// readError logs e and tells it to the scan's OnReadError.
func (s *scan) readError(e ReadError) {
	slog.Warn("reading", "path", e.Path, "err", e.Err)
	if s.opts.OnReadError != nil {
		s.opts.OnReadError(e)
	}
}

// isCancelled reports whether the scan has been cancelled. The walk then
// stops starting work; what it found so far is kept.
func (s *scan) isCancelled() bool {
	return s.ctx.Err() != nil
}

func (s *scan) shouldSkipDir(name, path string) bool {
	return s.opts.IgnoreDir(name, path) || s.isCancelled()
}

// filteringFiles reports whether the scan leaves out files, which analyzers
// that total as they scan need for the empty-directory rule (see
// resolveDirStats). A nil filter means no filtering.
func (s *scan) filteringFiles() bool {
	return s.filtering
}

// measureSharedUsage returns the disk usage to record for a file and the
// bytes it shares with other files. With exclusive size off, or when the file
// cannot be measured, that is the given st_blocks based usage with nothing
// shared.
func (s *scan) measureSharedUsage(path string, info os.FileInfo, usage int64) (exclusive, shared int64) {
	if s.extents == nil {
		return usage, 0
	}
	return s.extents.Measure(path, info, usage)
}

// MeasureSharedUsage returns the bytes of the file at path not shared with
// other files, and the bytes it shares (Linux and macOS only, measured with
// FIEMAP and getattrlist respectively). usage is its st_blocks based usage,
// which is returned, with nothing shared, when the file cannot be measured.
func MeasureSharedUsage(path string, info os.FileInfo, usage int64) (exclusive, shared int64) {
	return (&extent.Meter{}).Measure(path, info, usage)
}

// setCurrentDir makes p the tree being built, so it can be previewed while
// the scan is still running.
func (a *BaseAnalyzer) setCurrentDir(p *preview) {
	a.preview.Store(p)
}

// GetCurrentDir returns an independent snapshot of the directory tree built so
// far, or nil if no analysis has started yet. Callers may aggregate or navigate
// the snapshot without mutating the live scan state. Once the scan is over, the
// tree is its caller's, who must keep it from changing meanwhile, as the
// session does with its tree lock.
func (a *BaseAnalyzer) GetCurrentDir() Node {
	p := a.preview.Load()
	if p == nil {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return snapshotDir(p.root, nil)
}

// GetProgress returns the progress of the running scan, or of the last one.
func (a *BaseAnalyzer) GetProgress() Progress {
	name, _ := a.progressCurrentItemName.Load().(string)
	return Progress{
		CurrentItemName: name,
		ItemCount:       a.progressItemCount.Load(),
		TotalUsage:      a.progressTotalUsage.Load(),
	}
}
