package analyze

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"

	"github.com/dundee/gdu/v6/pkg/device"
	"github.com/dundee/gdu/v6/pkg/fs"
	"github.com/maruel/natural"
)

// snapshotFlag marks a nested btrfs subvolume (snapshot) that is listed but
// not scanned
const snapshotFlag = 'S'

// isNestedBtrfsSubvolume is a variable so tests can fake a subvolume without btrfs
var isNestedBtrfsSubvolume = nestedBtrfsSubvolume

// isSnapshot reports whether the directory at path, described by stat, is a
// nested btrfs subvolume the scan leaves out.
func (s *scan) isSnapshot(path string, stat dirStat) bool {
	if s.opts.SkipSubvolumes == nil || !isNestedBtrfsSubvolume(path, stat.ino, s.opts.SkipSubvolumes) {
		return false
	}
	slog.Info("not scanning a nested btrfs subvolume (snapshot)", "path", path)
	return true
}

func naturalCompare(left, right string) int {
	switch {
	case natural.Less(left, right):
		return -1
	case natural.Less(right, left):
		return 1
	}
	return 0
}

// SubvolumeAnalyzer scans a directory as its own scope, counting every byte of
// disk data once. Snapshots share their data with each other, so the usage of
// a file is only the part of its extents not referenced by a file scanned
// earlier. Directories are scanned in natural name order, which is
// chronological for snapper (numbers) and timeshift (timestamps), so the
// oldest snapshot carries the full size and each later one only what changed
// since. It is sequential on purpose: the split between snapshots must be
// deterministic.
type SubvolumeAnalyzer struct {
	BaseAnalyzer
}

var _ Analyzer = (*SubvolumeAnalyzer)(nil)

// CreateSubvolumeAnalyzer returns an analyzer of snapshot scopes
func CreateSubvolumeAnalyzer() *SubvolumeAnalyzer {
	a := &SubvolumeAnalyzer{}
	a.Init()
	return a
}

// AnalyzeDir scans path as a scope, whatever it holds
func (a *SubvolumeAnalyzer) AnalyzeDir(ctx context.Context, path string, opts Options) Node {
	opts.SkipSubvolumes = nil
	s := a.begin(ctx, opts)
	s.naturalOrder = true
	sink := &scopeSink{treeSink: newTreeSink(&a.BaseAnalyzer), extents: device.NewExtentSet()}
	return walkTree[*Dir](&a.BaseAnalyzer, s, sink, path, false)
}

// scopeSink builds the tree of a scope, with the usage of each file reduced
// to the part of its data not seen yet.
type scopeSink struct {
	*treeSink
	extents *device.ExtentSet
}

func (*scopeSink) resolveOptions(*Dir) resolveOptions {
	return resolveOptions{}
}

func (s *scopeSink) addFile(dir *Dir, entry *fileEntry) int64 {
	path := filepath.Join(dir.GetPath(), entry.name)
	info, err := os.Lstat(path)
	switch {
	case err != nil:
		slog.Warn("reading", "path", path, "err", err)
		entry.flag = '!'
	case info.Mode().IsRegular():
		s.attributeUsage(entry, path, info)
	}
	return s.treeSink.addFile(dir, entry)
}

// attributeUsage reduces the usage of a regular file to the part of its data
// not seen yet. The share of new data is taken from the file extents and
// applied to the size the filesystem reports for the file, because the extent
// lengths are uncompressed and say nothing about disk usage.
func (s *scopeSink) attributeUsage(entry *fileEntry, path string, info os.FileInfo) {
	extents, err := device.ReadExtents(path)
	if err != nil {
		slog.Warn("cannot read extents, counting full usage", "path", path, "err", err)
		entry.flag = '!'
		return
	}

	key := device.InlineKey{MtimeNs: info.ModTime().UnixNano(), Size: info.Size(), Inode: inodeOf(info)}
	fresh, total := s.extents.Add(extents, key)
	if total == 0 {
		return
	}
	entry.usage = int64(float64(entry.usage) * float64(fresh) / float64(total))
}

// AttachSnapshotScope puts a scanned scope in place of the empty placeholder
// of a skipped subvolume in its parent directory. The scope keeps the flag
// 'S', so the parent never counts it: its row shows the size it takes on its
// own, the rest of the disk stays as it was. The caller holds the tree for
// writing.
func AttachSnapshotScope(placeholder, scanned fs.Item) error {
	parent, ok := placeholder.GetParent().(*Dir)
	if !ok {
		return fmt.Errorf("parent of %s does not hold the tree in memory", placeholder.GetPath())
	}
	scope, ok := scanned.(*Dir)
	if !ok {
		return fmt.Errorf("scanned %s is not a directory", scanned.GetPath())
	}
	if placeholder.GetFlag() != snapshotFlag {
		return fmt.Errorf("%s is not a skipped subvolume", placeholder.GetPath())
	}
	index := slices.Index(parent.Files, placeholder)
	if index < 0 {
		return fmt.Errorf("%s is no longer in its parent", placeholder.GetPath())
	}

	scope.UpdateStats(false)
	scope.SetFlag(snapshotFlag)
	scope.Parent = parent
	scope.BasePath = filepath.Dir(placeholder.GetPath())
	parent.Files[index] = scope
	return nil
}

// CanScanSnapshot reports whether the skipped subvolume placeholder can be
// replaced by a scanned scope, which needs the tree it lies in held in memory.
func CanScanSnapshot(placeholder fs.Item) bool {
	_, ok := placeholder.GetParent().(*Dir)
	return ok
}

// IsUnscannedSnapshot reports whether item is the empty placeholder of a
// skipped subvolume that was not scanned as its own scope yet.
func IsUnscannedSnapshot(item fs.Item) bool {
	if item.GetFlag() != snapshotFlag || !item.IsDir() {
		return false
	}
	return item.GetSize() == 0 && item.GetUsage() == 0
}

// InSnapshotScope reports whether item is a skipped subvolume or lives inside
// one. Snapshots are read-only and are not removed by deleting files, so
// callers should refuse to modify these.
func InSnapshotScope(item fs.Item) bool {
	for current := item; current != nil; current = current.GetParent() {
		if current.GetFlag() == snapshotFlag {
			return true
		}
	}
	return false
}
