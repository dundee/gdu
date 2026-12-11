package analyze

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/dundee/gdu/v6/pkg/fs"
)

// fileEntry is a file, symlink or other non-directory entry of a scanned
// directory, as resolveFile resolves it.
type fileEntry struct {
	name string
	// size and mtime are the entry's, or those of the file it links to when
	// symlinks are followed
	size  int64
	mtime time.Time
	flag  rune
	usage int64
	// shared is the part of the disk usage shared with other files, measured
	// only with exclusive size on; usage then excludes it
	shared int64
	// link identifies a file with several hard links, and is zero otherwise
	link    inodeKey
	symlink string
	// archive is the browsed content of the entry, a *ZipDir or *TarDir, when
	// the entry is an archive
	archive fs.Item
	// duplicate is set for a file met before through another hard link, when
	// resolving with a link tracker; its usage is then not measured
	duplicate bool
}

// resolveOptions tell resolveFile what the analyzer does with the entries.
type resolveOptions struct {
	// browseArchives opens archives as directories, if archive browsing is on
	browseArchives bool
	// links counts each hard-linked file once, for an analyzer that totals as
	// it scans; analyzers building a tree count them when computing totals
	links *linkTracker
}

// resolveFile resolves the entry d of the directory at dirPath, read by r.
// It reports false when a filter excludes the entry, and returns an error when
// the entry cannot be read, which makes its directory one read with errors.
//
// Every analyzer resolves the entries it counts here, so that they all count
// the same: the filters, followed symlinks, archives, hard links and disk
// usage are decided in one place.
func (s *scan) resolveFile(r *dirReader, dirPath string, d *dirEntry, opts resolveOptions) (fileEntry, bool, error) {
	name := d.name
	if s.filtering && s.ignoresName(name) {
		return fileEntry{}, false, nil
	}

	info, err := r.statEntry(d)
	if err != nil {
		return fileEntry{}, false, err
	}
	var path string
	if s.opts.FollowSymlinks && info.mode&os.ModeSymlink != 0 {
		target, resolved, err := followSymlink(joinOnce(&path, dirPath, name), s.opts.AnnexedSize)
		if err != nil {
			return fileEntry{}, false, err
		}
		// A link to a file inside the scanned tree stays a link: that file is
		// counted at its own path, and following the link would count its
		// bytes a second time in the totals.
		if target != nil && !withinTree(s.root, resolved) {
			info = infoOf(target, path)
		}
	}

	// after following, so the filter judges the file whose size is counted
	if s.filtering && s.excludes(info.mtime, info.size) {
		return fileEntry{}, false, nil
	}

	var symlink string
	if d.typ&os.ModeSymlink != 0 {
		symlink = readSymlinkTarget(d.typ, joinOnce(&path, dirPath, name))
	}

	entry := fileEntry{
		name:    name,
		size:    info.size,
		mtime:   info.mtime,
		flag:    info.flag(),
		symlink: symlink,
	}

	// Only a regular file is opened as an archive: opening a FIFO would block
	// the scan, and a symlink to an archive would count the archive twice.
	if opts.browseArchives && s.opts.ArchiveBrowsing && info.mode.IsRegular() && (isZipFile(name) || isTarFile(name)) {
		if fi, err := info.fileInfo(joinOnce(&path, dirPath, name)); err == nil {
			if entry.archive = openArchive(s.ctx, path, name, fi); entry.archive != nil {
				return entry, true, nil
			}
		}
	}

	entry.usage, entry.link = info.usage, info.link
	if entry.link != (inodeKey{}) {
		entry.flag = 'H'
		if opts.links != nil && !opts.links.claim(entry.link) {
			entry.duplicate = true
			return entry, true, nil
		}
	}
	if s.extents != nil {
		if fi, err := info.fileInfo(joinOnce(&path, dirPath, name)); err == nil {
			entry.usage, entry.shared = s.measureSharedUsage(path, fi, entry.usage)
		}
	}
	return entry, true, nil
}

// joinOnce returns the path of the entry named name in dirPath, joining it
// into *path the first time, so that a file needing no path costs no join.
func joinOnce(path *string, dirPath, name string) string {
	if *path == "" {
		*path = filepath.Join(dirPath, name)
	}
	return *path
}

// ignoresName reports whether the IgnoreFile filter leaves out the file named
// name. It is checked only when the scan filters files (see scan.filtering).
func (s *scan) ignoresName(name string) bool {
	return s.opts.IgnoreFile != nil && s.opts.IgnoreFile(name)
}

// excludes reports whether the mtime or apparent size filter leaves out a
// file of the given mtime and size. It is checked only when the scan filters
// files (see scan.filtering).
func (s *scan) excludes(mtime time.Time, size int64) bool {
	if s.opts.TimeFilter != nil && !s.opts.TimeFilter(mtime) {
		return true
	}
	return s.opts.MinSize > 0 && size < s.opts.MinSize
}

// item returns the entry as an item of the in-memory tree, in parent.
func (e *fileEntry) item(parent fs.Item) fs.Item {
	if e.archive != nil {
		setParent(e.archive, parent)
		return e.archive
	}
	file := &File{
		Name:   e.name,
		Flag:   e.flag,
		Size:   e.size,
		Usage:  e.usage,
		Mli:    e.link.ino,
		Parent: parent,
	}
	file.SetMtime(e.mtime)
	file.SetSharedUsage(e.shared)
	file.SetSymlinkTarget(e.symlink)
	return file
}

// openArchive returns the browsed content of the archive at path, a *ZipDir
// or *TarDir, or nil when name is not an archive's or the archive cannot be
// read. Its totals are computed already, see finishArchive.
func openArchive(ctx context.Context, path, name string, info os.FileInfo) fs.Item {
	switch {
	case isZipFile(name):
		zipDir, err := processZipFile(path, info)
		if err != nil {
			slog.Warn("reading zip file", "path", path, "err", err)
			return nil
		}
		finishArchive(zipDir.Dir, path, info)
		return zipDir
	case isTarFile(name):
		tarDir, err := readTarFile(ctx, path, info)
		if err != nil {
			slog.Warn("reading tar file", "path", path, "err", err)
			return nil
		}
		finishArchive(tarDir.Dir, path, info)
		return tarDir
	}
	return nil
}

// finishArchive computes the totals of the browsed archive dir, at path, once:
// what it holds does not change. Its entries show their sizes inside the
// archive, uncompressed, but the archive itself counts as the file it is,
// with its size, disk usage and mtime, so that browsing it changes nothing
// in the totals of the directories holding it.
func finishArchive(dir *Dir, path string, info os.FileInfo) {
	archiveTotals(dir)
	usage, _ := fileStats(info, path)
	dir.Size, dir.Usage = info.Size(), usage
	dir.SetMtime(info.ModTime())
}

// archiveTotals computes the totals of dir, a directory of a browsed archive,
// and of the directories in it. Their itemStats return the totals computed,
// so the deepest ones come first.
func archiveTotals(dir *Dir) {
	for _, entry := range dir.Files {
		if sub := archiveDirOf(entry); sub != nil {
			archiveTotals(sub)
		}
	}
	dir.updateStats(fs.NewHardLinks(), false)
}

// archiveDirOf returns the directory of a browsed archive, or of a directory
// in one, and nil for any other item.
func archiveDirOf(item fs.Item) *Dir {
	switch dir := item.(type) {
	case *ZipDir:
		return dir.Dir
	case *TarDir:
		return dir.Dir
	}
	return nil
}
