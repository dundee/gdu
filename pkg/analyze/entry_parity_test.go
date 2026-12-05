package analyze

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dundee/gdu/v6/pkg/fs"
)

// entryStats is the reported accounting for one item of a scanned tree.
type entryStats struct {
	dir                bool
	size, usage, count int64
	flag               rune
	// mtime in whole seconds, the precision SQLite keeps
	mtime int64
}

// collectEntries walks a scanned tree and records the stats of every item,
// keyed by path relative to the scan root.
func collectEntries(root fs.Item) map[string]entryStats {
	stats := make(map[string]entryStats)
	base := root.GetPath()

	var walk func(item fs.Item)
	walk = func(item fs.Item) {
		key, err := filepath.Rel(base, item.GetPath())
		if err != nil {
			key = item.GetPath()
		}
		stats[key] = entryStats{
			item.IsDir(), item.GetSize(), item.GetUsage(), item.GetItemCount(), item.GetFlag(), item.GetMtime().Unix(),
		}
		if item.IsDir() {
			for child := range item.GetFiles(fs.SortByName, fs.SortAsc) {
				walk(child)
			}
		}
	}
	walk(root)
	return stats
}

// entryParityAnalyzers returns every analyzer that builds a full tree, the
// in-memory one first.
func entryParityAnalyzers() []parityAnalyzer {
	return append([]parityAnalyzer{{
		name:     "parallel",
		analyzer: func(*testing.T) Analyzer { return CreateAnalyzer() },
	}}, parityAnalyzers()...)
}

// scanConfigured scans root with an analyzer set up by configure and computes
// its totals the way the session does.
func scanConfigured(
	t *testing.T, analyzer Analyzer, root string, configure func(*Options),
) fs.Item {
	t.Helper()
	return scanFiltered(t, analyzer, root, configure, nil)
}

// scanFiltered is scanConfigured with a file type filter.
func scanFiltered(
	t *testing.T, analyzer Analyzer, root string, configure func(*Options),
	fileFilter ShouldFileBeIgnored,
) fs.Item {
	t.Helper()
	opts := Options{IgnoreFile: fileFilter}
	if configure != nil {
		configure(&opts)
	}
	done := make(chan Node, 1)
	go func() {
		done <- analyzer.AnalyzeDir(context.Background(), root, opts)
	}()
	var dir Node
	select {
	case dir = <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("the scan did not finish")
	}
	// as the session does, by whether the scan filtered files
	if opts.FilteringFiles() {
		dir.UpdateStats(true)
	} else {
		dir.UpdateStats(false)
	}
	return dir
}

// assertEntryParity scans root with every analyzer configured alike and
// checks each reports the tree the in-memory analyzer reports.
func assertEntryParity(t *testing.T, root string, configure func(*Options)) map[string]entryStats {
	t.Helper()
	return assertFilteredParity(t, root, configure, nil)
}

// assertFilteredParity is assertEntryParity with a file type filter.
func assertFilteredParity(
	t *testing.T, root string, configure func(*Options), fileFilter ShouldFileBeIgnored,
) map[string]entryStats {
	t.Helper()
	analyzers := entryParityAnalyzers()
	want := collectEntries(scanFiltered(t, analyzers[0].analyzer(t), root, configure, fileFilter))
	for _, tc := range analyzers[1:] {
		t.Run(tc.name, func(t *testing.T) {
			got := collectEntries(scanFiltered(t, tc.analyzer(t), root, configure, fileFilter))
			assert.Equal(t, want, got)
		})
	}
	t.Run("top-dir", func(t *testing.T) {
		got := scanFiltered(t, CreateTopDirAnalyzer(), root, configure, fileFilter)
		assert.Equal(t, want["."].size, got.GetSize(), "size at the root")
		assert.Equal(t, want["."].usage, got.GetUsage(), "usage at the root")
		for child := range got.GetFiles(fs.SortByName, fs.SortAsc) {
			w := want[child.GetName()]
			assert.Equal(t, w.size, child.GetSize(), "size of %s", child.GetName())
			assert.Equal(t, w.usage, child.GetUsage(), "usage of %s", child.GetName())
			assert.Equal(t, w.count, child.GetItemCount(), "item count of %s", child.GetName())
			assert.Equal(t, w.flag, child.GetFlag(), "flag of %s", child.GetName())
			assert.Equal(t, w.mtime, child.GetMtime().Unix(), "mtime of %s", child.GetName())
		}
	})
	return want
}

func writeSized(t *testing.T, path string, size int, mtime time.Time) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, bytes.Repeat([]byte("x"), size), 0o600))
	if !mtime.IsZero() {
		require.NoError(t, os.Chtimes(path, mtime, mtime))
	}
}

// With symlinks followed, the time filter applies to the file a link points
// to, as it does to the size counted for the link.
func TestFollowedSymlinkTimeFilterParity(t *testing.T) {
	tmp := t.TempDir()
	old := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
	target := filepath.Join(tmp, "outside", "old")
	writeSized(t, target, 10000, old)
	root := filepath.Join(tmp, "root")
	writeSized(t, filepath.Join(root, "sub", "new"), 300, time.Time{})
	require.NoError(t, os.Symlink(target, filepath.Join(root, "sub", "link")))

	want := assertEntryParity(t, root, func(o *Options) {
		o.FollowSymlinks = true
		o.TimeFilter = func(mtime time.Time) bool { return mtime.Before(old.Add(time.Hour)) }
	})

	assert.Equal(t, int64(10000), want["sub/link"].size)
	assert.NotContains(t, want, "sub/new")
}

func TestMinSizeFilterParity(t *testing.T) {
	root := filepath.Join(t.TempDir(), "root")
	writeSized(t, filepath.Join(root, "small"), 2, time.Time{})
	writeSized(t, filepath.Join(root, "boundary"), 3, time.Time{})
	writeSized(t, filepath.Join(root, "large"), 4, time.Time{})
	writeSized(t, filepath.Join(root, "empty", "nested", "small"), 1, time.Time{})
	writeSized(t, filepath.Join(root, "mixed", "nested", "small"), 1, time.Time{})
	writeSized(t, filepath.Join(root, "mixed", "nested", "qualifying"), 5, time.Time{})

	want := assertEntryParity(t, root, func(o *Options) { o.MinSize = 3 })

	assert.NotContains(t, want, "small")
	assert.NotContains(t, want, "empty")
	assert.NotContains(t, want, "empty/nested")
	assert.Contains(t, want, "mixed")
	assert.Contains(t, want, "mixed/nested")
	assert.Contains(t, want, "mixed/nested/qualifying")
	assert.Contains(t, want, "boundary", "files equal to the threshold are included")
	assert.Contains(t, want, "large")
	assert.Equal(t, int64(5), want["mixed"].size, "directory totals include qualifying nested files only")
	assert.Equal(t, int64(5), want["mixed/nested"].size)
	assert.Equal(t, int64(12), want["."].size, "root totals exclude filtered files and empty directories")
}

// A directory with an entry that cannot be read is kept by --min-size, as
// what the entry holds is not known, and its flag reaches its parents.
func TestMinSizeKeepsDirectoriesWithUnreadableEntriesParity(t *testing.T) {
	root := filepath.Join(t.TempDir(), "root")
	writeSized(t, filepath.Join(root, "outer", "sub", "small"), 1, time.Time{})
	require.NoError(t, os.Symlink(filepath.Join(root, "missing"), filepath.Join(root, "outer", "sub", "dangling")))
	writeSized(t, filepath.Join(root, "empty", "small"), 1, time.Time{})

	want := assertEntryParity(t, root, func(o *Options) {
		o.FollowSymlinks = true
		o.MinSize = 3
	})

	assert.Contains(t, want, "outer/sub")
	assert.Equal(t, '!', want["outer/sub"].flag)
	assert.Equal(t, '.', want["outer"].flag)
	assert.NotContains(t, want, "outer/sub/small")
	assert.NotContains(t, want, "empty")
}

// An entry that cannot be read marks its directory as read with errors.
func TestUnreadableEntryFlagParity(t *testing.T) {
	root := filepath.Join(t.TempDir(), "root")
	writeSized(t, filepath.Join(root, "sub", "file"), 300, time.Time{})
	require.NoError(t, os.Symlink(filepath.Join(root, "missing"), filepath.Join(root, "sub", "dangling")))

	want := assertEntryParity(t, root, func(o *Options) { o.FollowSymlinks = true })

	assert.Equal(t, '!', want["sub"].flag)
	assert.Equal(t, '.', want["."].flag)
}
