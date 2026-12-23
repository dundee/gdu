//go:build !windows && !plan9

package session

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dundee/gdu/v6/pkg/analyze"
	"github.com/dundee/gdu/v6/pkg/fs"
)

// Every computation of the totals starts with a fresh hard-link index: one
// reused from an earlier one would find every hard link counted already and
// count none of them.
func TestHardLinksAreCountedOnceAcrossRescans(t *testing.T) {
	path := makeTree(t, "scan")
	require.NoError(t, os.Link(filepath.Join(path, "file"), filepath.Join(path, "dir", "link")))
	s := newSession(analyze.CreateAnalyzer())
	root := s.Scan(t.Context(), []string{path}, nil)
	usage := root.GetUsage()
	file := child(t, root, "file")
	require.NotZero(t, file.GetMultiLinkedInode())

	assert.Len(t, s.HardLinks(file), 2)

	s.Rescan(t.Context(), child(t, root, "dir"), nil)

	assert.Equal(t, usage, root.GetUsage())
	assert.Len(t, s.HardLinks(file), 2)

	s.Rescan(t.Context(), root, nil)
	assert.Equal(t, usage, s.Root().GetUsage())
	assert.Equal(t, fs.DisplayedItemCount(root), fs.DisplayedItemCount(s.Root()))
}

// Rescanning the directory that holds the counted link must not hand that
// link to a sibling. The rescanned directory used to be appended, so it
// became the last entry and the sibling, now first, took the usage.
func TestRescanKeepsHardLinkOnTheDirectoryThatHadIt(t *testing.T) {
	path := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(path, "a"), 0o755))
	require.NoError(t, os.Mkdir(filepath.Join(path, "b"), 0o755))
	data := filepath.Join(path, "a", "data")
	writeFile(t, data, strings.Repeat("x", 100_000))
	require.NoError(t, os.Link(data, filepath.Join(path, "b", "data")))

	s := newSession(analyze.CreateAnalyzer())
	root := s.Scan(t.Context(), []string{path}, nil)
	owner, other := child(t, root, "a"), child(t, root, "b")
	if owner.GetUsage() < other.GetUsage() {
		owner, other = other, owner
	}
	ownerUsage, otherUsage := owner.GetUsage(), other.GetUsage()
	ownerName, otherName := owner.GetName(), other.GetName()
	total := root.GetUsage()
	require.Greater(t, ownerUsage, otherUsage)

	s.Rescan(t.Context(), owner, nil)

	assert.Equal(t, ownerUsage, child(t, s.Root(), ownerName).GetUsage())
	assert.Equal(t, otherUsage, child(t, s.Root(), otherName).GetUsage())
	assert.Equal(t, total, s.Root().GetUsage())
}

// A file given as a root lies on a device of its own, not on that of the
// virtual top level dir, so its other links are found in the other roots.
func TestHardLinkedFileGivenAsRootIsCountedOnce(t *testing.T) {
	dir := makeTree(t, "dir")
	link := filepath.Join(t.TempDir(), "link")
	require.NoError(t, os.Link(filepath.Join(dir, "file"), link))
	s := newSession(analyze.CreateAnalyzer())
	alone := s.Scan(t.Context(), []string{dir}, nil).GetUsage()

	root := s.Scan(t.Context(), []string{dir, link}, nil)

	assert.Equal(t, alone, root.GetUsage())
	assert.Len(t, s.HardLinks(child(t, root, "link")), 2)

	// the link left is counted once the counted one is gone
	scanned := child(t, root, "dir")
	require.NoError(t, analyze.RemoveEntry(scanned, child(t, scanned, "file")))
	assert.Equal(t, alone, root.GetUsage())
}
