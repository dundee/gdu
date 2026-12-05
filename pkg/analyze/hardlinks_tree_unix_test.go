//go:build !windows && !plan9

package analyze

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// scanLinkedTree scans root/{a/f, b/g, c/plain}, f and g being two links to
// one file, and computes its totals.
func scanLinkedTree(t *testing.T) (root *Dir, fileUsage int64) {
	t.Helper()
	path := t.TempDir()
	writeSized(t, filepath.Join(path, "a", "f"), 40000, zeroTime)
	writeSized(t, filepath.Join(path, "c", "plain"), 1000, zeroTime)
	require.NoError(t, os.MkdirAll(filepath.Join(path, "b"), 0o755))
	require.NoError(t, os.Link(filepath.Join(path, "a", "f"), filepath.Join(path, "b", "g")))

	root = CreateAnalyzer().AnalyzeDir(context.Background(), path, Options{}).(*Dir)
	updateTotals(root)
	return root, usageOf(t, filepath.Join(path, "a", "f"))
}

func childDir(t *testing.T, dir *Dir, name string) *Dir {
	t.Helper()
	for _, item := range dir.Files {
		if item.GetName() == name {
			return item.(*Dir)
		}
	}
	t.Fatalf("no %s in %s", name, dir.GetPath())
	return nil
}

// countedLink returns the directory whose link to the shared file is counted
// in the totals, and the other one.
func countedLink(t *testing.T, root *Dir, fileUsage int64) (counted, other *Dir) {
	t.Helper()
	a, b := childDir(t, root, "a"), childDir(t, root, "b")
	if a.GetUsage() >= fileUsage {
		return a, b
	}
	require.GreaterOrEqual(t, b.GetUsage(), fileUsage, "one link is counted")
	return b, a
}

// Removing a link that was not counted removes an item, not disk usage: the
// file is still there through the other link.
func TestRemovingUncountedHardLinkKeepsUsage(t *testing.T) {
	root, fileUsage := scanLinkedTree(t)
	_, other := countedLink(t, root, fileUsage)
	usage, otherUsage, count := root.GetUsage(), other.GetUsage(), root.GetItemCount()

	other.RemoveFile(other.Files[0])

	assert.Equal(t, usage, root.GetUsage())
	assert.Equal(t, otherUsage, other.GetUsage())
	assert.Equal(t, count-1, root.GetItemCount())
}

// Removing the link that was counted moves the count to the remaining link.
func TestRemovingCountedHardLinkMovesItsUsage(t *testing.T) {
	root, fileUsage := scanLinkedTree(t)
	counted, other := countedLink(t, root, fileUsage)
	usage, count := root.GetUsage(), root.GetItemCount()
	countedUsage, otherUsage := counted.GetUsage(), other.GetUsage()

	counted.RemoveFile(counted.Files[0])

	assert.Equal(t, usage, root.GetUsage())
	assert.Equal(t, count-1, root.GetItemCount())
	assert.Equal(t, countedUsage-fileUsage, counted.GetUsage())
	assert.Equal(t, otherUsage+fileUsage, other.GetUsage())
}

// Removing every link removes the file's usage once.
func TestRemovingEveryHardLinkRemovesUsageOnce(t *testing.T) {
	root, fileUsage := scanLinkedTree(t)
	usage := root.GetUsage()
	a, b := childDir(t, root, "a"), childDir(t, root, "b")

	a.RemoveFile(a.Files[0])
	b.RemoveFile(b.Files[0])

	assert.Equal(t, usage-fileUsage, root.GetUsage())
	assert.Equal(t, a.OwnUsage, a.GetUsage())
	assert.Equal(t, b.OwnUsage, b.GetUsage())
}

// "one" sorts before "two" and is given enough files to finish walking last.
// The hard link is still charged to it. The pad files alone already exceed
// the shared file, so the assertion has to include that file exactly.
func TestParallelScanCountsHardLinkOnTheEarliestName(t *testing.T) {
	root := t.TempDir()
	slow := filepath.Join(root, "one")
	fast := filepath.Join(root, "two")
	require.NoError(t, os.Mkdir(slow, 0o755))
	require.NoError(t, os.Mkdir(fast, 0o755))
	data := filepath.Join(slow, "data")
	writeSized(t, data, 100_000, zeroTime)
	for i := range 200 {
		require.NoError(t, os.WriteFile(filepath.Join(slow, "f"+strconv.Itoa(i)), []byte("x"), 0o600))
	}
	require.NoError(t, os.Link(data, filepath.Join(fast, "data")))

	var pads int64
	for i := range 200 {
		pads += usageOf(t, filepath.Join(slow, "f"+strconv.Itoa(i)))
	}
	fileUsage := usageOf(t, data)
	scanned := CreateAnalyzer().AnalyzeDir(context.Background(), root, Options{}).(*Dir)
	scanned.UpdateStats(false)

	assert.Equal(t, usageOf(t, slow)+pads+fileUsage, childDir(t, scanned, "one").GetUsage())
	assert.Equal(t, usageOf(t, fast), childDir(t, scanned, "two").GetUsage())
}

var zeroTime time.Time

// updateTotals computes the totals of the tree topped by root.
func updateTotals(root Node) {
	root.UpdateStats(false)
}
