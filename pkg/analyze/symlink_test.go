package analyze

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/dundee/gdu/v6/internal/testdir"
	"github.com/dundee/gdu/v6/pkg/fs"
	"github.com/stretchr/testify/assert"
)

func TestReadSymlinkTarget(t *testing.T) {
	dir := t.TempDir()
	linkPath := filepath.Join(dir, "link")
	err := os.Symlink("target/path", linkPath)
	assert.Nil(t, err)

	info, err := os.Lstat(linkPath)
	assert.Nil(t, err)

	assert.Equal(t, "target/path", readSymlinkTarget(info.Mode(), linkPath))
}

func TestReadSymlinkTargetNonSymlink(t *testing.T) {
	dir := t.TempDir()
	filePath := filepath.Join(dir, "file")
	err := os.WriteFile(filePath, []byte("hi"), 0o600)
	assert.Nil(t, err)

	info, err := os.Lstat(filePath)
	assert.Nil(t, err)

	assert.Equal(t, "", readSymlinkTarget(info.Mode(), filePath))
}

func TestReadSymlinkTargetUnreadable(t *testing.T) {
	// A path flagged as a symlink but with no readable link returns empty.
	assert.Equal(t, "", readSymlinkTarget(os.ModeSymlink, "nonexistent/link"))
}

// findSymlink locates a file item named "link" anywhere in the analyzed tree.
func findSymlink(item fs.Item) fs.Item {
	if !item.IsDir() && item.GetName() == "link" {
		return item
	}
	for child := range item.GetFiles(fs.SortByName, fs.SortAsc) {
		if found := findSymlink(child); found != nil {
			return found
		}
	}
	return nil
}

// analyzerFactory builds a fresh analyzer that returns the full tree.
type analyzerFactory struct {
	name    string
	analyze func(path string) fs.Item
}

func symlinkTreeAnalyzers() []analyzerFactory {
	ignoreDir := func(_, _ string) bool { return false }
	ignoreType := func(_ string) bool { return false }
	return []analyzerFactory{
		{"parallel", func(path string) fs.Item {
			a := CreateAnalyzer()
			item := a.AnalyzeDir(context.Background(), path, Options{IgnoreDir: ignoreDir, IgnoreFile: ignoreType})
			return item
		}},
		{"sequential", func(path string) fs.Item {
			a := CreateSeqAnalyzer()
			item := a.AnalyzeDir(context.Background(), path, Options{IgnoreDir: ignoreDir, IgnoreFile: ignoreType})
			return item
		}},
	}
}

// TestAnalyzersPopulateSymlinkTarget guards against the shotgun-surgery hazard:
// every tree-returning analyzer must set the symlink target on File items.
func TestAnalyzersPopulateSymlinkTarget(t *testing.T) {
	for _, tc := range symlinkTreeAnalyzers() {
		t.Run(tc.name, func(t *testing.T) {
			fin := testdir.CreateTestDir()
			defer fin()

			err := os.Symlink("nested/file2", "test_dir/link")
			assert.Nil(t, err)

			tree := tc.analyze("test_dir")
			link := findSymlink(tree)
			assert.NotNil(t, link, "symlink item should be present in the tree")

			si, ok := link.(fs.SymlinkItem)
			assert.True(t, ok, "File must implement fs.SymlinkItem")
			assert.Equal(t, "nested/file2", si.GetSymlinkTarget())
			assert.Equal(t, "Symlink", link.GetType())
		})
	}
}

// TestTopDirAnalyzerPopulatesSymlinkTarget covers the non-interactive top-dir
// analyzer, which returns SimpleDir items reconstructed on GetFiles.
func TestTopDirAnalyzerPopulatesSymlinkTarget(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	err := os.Symlink("nested/file2", "test_dir/link")
	assert.Nil(t, err)

	analyzer := CreateTopDirAnalyzer()
	dir := analyzer.AnalyzeDir(context.Background(), "test_dir", Options{
		IgnoreFile: func(_ string) bool { return false },
	}).(*SimpleDir)

	link := findSymlink(dir)
	assert.NotNil(t, link, "symlink item should be present in the tree")
	si, ok := link.(fs.SymlinkItem)
	assert.True(t, ok, "File must implement fs.SymlinkItem")
	assert.Equal(t, "nested/file2", si.GetSymlinkTarget())
}

// TestStoredAnalyzerPopulatesSymlinkTarget covers the stored analyzer, whose
// items are scanned into the top-level dir before being persisted.
func TestStoredAnalyzerPopulatesSymlinkTarget(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	err := os.Symlink("nested/file2", "test_dir/link")
	assert.Nil(t, err)

	a := createStoredAnalyzer("/tmp/badger")
	dir := a.AnalyzeDir(context.Background(), "test_dir", Options{IgnoreFile: func(_ string) bool { return false }}).(*StoredDir)

	idx := slices.IndexFunc(dir.Files, func(item fs.Item) bool { return item.GetName() == "link" })
	ok := idx >= 0
	assert.True(t, ok, "symlink item should be present in the tree")
	si, ok := dir.Files[idx].(fs.SymlinkItem)
	assert.True(t, ok, "File must implement fs.SymlinkItem")
	assert.Equal(t, "nested/file2", si.GetSymlinkTarget())
}

func TestFollowSymlinkErr(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	err := os.Mkdir("test_dir/empty", 0o644)
	assert.Nil(t, err)

	err = os.Symlink(
		".git/annex/objects/qx/qX/SHA256E-s967858083--"+
			"3e54803fded8dc3a9ea68b106f7b51e04e33c79b4a7b32a860f0b22d89af5c65.mp4/SHA256E-s967858083--"+
			"3e54803fded8dc3a9ea68b106f7b51e04e33c79b4a7b32a860f0b22d89af5c65.mp4",
		"test_dir/nested/file3")
	assert.Nil(t, err)

	err = os.Symlink(
		"test_dir/nested",
		"test_dir/some_dir")
	assert.Nil(t, err)

	_, _, err = followSymlink("xxx", false)
	assert.ErrorContains(t, err, "no such file or directory")

	_, _, err = followSymlink("test_dir/nested/file3", false)
	assert.ErrorContains(t, err, "no such file or directory")

	_, _, err = followSymlink("test_dir/nested/file3", true)
	assert.NoError(t, err)

	res, _, err := followSymlink("test_dir/some_dir", true)
	assert.Equal(t, nil, res)
	assert.NoError(t, err)
}

// optsAnalyzer builds a fresh analyzer that returns the full tree, with the
// given options.
type optsAnalyzer struct {
	name    string
	analyze func(path string, opts Options) fs.Item
}

func symlinkOptsAnalyzers() []optsAnalyzer {
	return []optsAnalyzer{
		{"parallel", func(path string, opts Options) fs.Item {
			return CreateAnalyzer().AnalyzeDir(context.Background(), path, opts)
		}},
		{"sequential", func(path string, opts Options) fs.Item {
			return CreateSeqAnalyzer().AnalyzeDir(context.Background(), path, opts)
		}},
		{"top dir", func(path string, opts Options) fs.Item {
			return CreateTopDirAnalyzer().AnalyzeDir(context.Background(), path, opts)
		}},
	}
}

// findItem locates the item named name anywhere in the analyzed tree.
func findItem(item fs.Item, name string) fs.Item {
	if item.GetName() == name {
		return item
	}
	for child := range item.GetFiles(fs.SortByName, fs.SortAsc) {
		if found := findItem(child, name); found != nil {
			return found
		}
	}
	return nil
}

// TestFollowSymlinkIntoTreeCountsOnce checks that a symlink to a file inside
// the scanned tree does not add that file's bytes to the totals a second time.
// du counts a file once with or without -L, and gdu's totals are disk usage, so
// the link stays a link and the file is counted at its own path.
func TestFollowSymlinkIntoTreeCountsOnce(t *testing.T) {
	opts := Options{
		IgnoreDir:      func(_, _ string) bool { return false },
		IgnoreFile:     func(_ string) bool { return false },
		FollowSymlinks: true,
	}
	for _, tc := range symlinkOptsAnalyzers() {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			target := filepath.Join(dir, "target.bin")
			err := os.WriteFile(target, make([]byte, 1<<20), 0o600)
			assert.Nil(t, err)
			linkPath := filepath.Join(dir, "link.bin")
			assert.Nil(t, os.Symlink("target.bin", linkPath))

			withLink := tc.analyze(dir, opts)
			link := findItem(withLink, "link.bin")
			assert.NotNil(t, link, "the link should still be in the tree")
			assert.Zero(t, link.GetUsage(), "the link should not count the bytes of the file")
			targetItem := findItem(withLink, "target.bin")
			assert.NotNil(t, targetItem)
			assert.NotZero(t, targetItem.GetUsage(), "the file should still be counted")

			assert.Nil(t, os.Remove(linkPath))
			withoutLink := tc.analyze(dir, opts)
			assert.Equal(t, withoutLink.GetUsage(), withLink.GetUsage(),
				"the link should not change the disk usage of the tree")
		})
	}
}

// TestFollowSymlinkOutsideTreeIsFollowed checks that a link to a file outside
// the scanned tree is still followed: nothing else counts that file.
func TestFollowSymlinkOutsideTreeIsFollowed(t *testing.T) {
	opts := Options{
		IgnoreDir:      func(_, _ string) bool { return false },
		IgnoreFile:     func(_ string) bool { return false },
		FollowSymlinks: true,
	}
	for _, tc := range symlinkOptsAnalyzers() {
		t.Run(tc.name, func(t *testing.T) {
			base := t.TempDir()
			outside := filepath.Join(base, "outside")
			assert.Nil(t, os.MkdirAll(outside, 0o755))
			assert.Nil(t, os.WriteFile(filepath.Join(outside, "big.bin"), make([]byte, 1<<20), 0o600))
			dir := filepath.Join(base, "tree")
			assert.Nil(t, os.MkdirAll(dir, 0o755))
			assert.Nil(t, os.Symlink(filepath.Join("..", "outside", "big.bin"), filepath.Join(dir, "link.bin")))

			tree := tc.analyze(dir, opts)
			link := findItem(tree, "link.bin")
			assert.NotNil(t, link)
			assert.NotZero(t, link.GetUsage(), "a link to a file outside the tree is followed")
		})
	}
}
