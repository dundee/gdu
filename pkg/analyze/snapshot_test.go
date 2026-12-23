package analyze

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/dundee/gdu/v6/pkg/fs"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeSubvolume makes every directory named "snaps" a nested btrfs subvolume.
func fakeSubvolume(t *testing.T) Options {
	t.Helper()
	isNestedBtrfsSubvolume = func(path string, _ uint64, _ map[string]struct{}) bool {
		return filepath.Base(path) == "snaps"
	}
	t.Cleanup(func() { isNestedBtrfsSubvolume = nestedBtrfsSubvolume })
	return Options{SkipSubvolumes: map[string]struct{}{}}
}

func createSnapshotTree(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "snaps", "1"), os.ModePerm))
	require.NoError(t, os.WriteFile(filepath.Join(root, "snaps", "1", "big"), make([]byte, 1<<20), 0o600))
	require.NoError(t, os.MkdirAll(filepath.Join(root, "normal"), os.ModePerm))
	require.NoError(t, os.WriteFile(filepath.Join(root, "normal", "f"), []byte("hello"), 0o600))
	return root
}

// every analyzer lists a nested btrfs subvolume as an empty zero sized entry
// flagged 'S' and never counts its content.
func TestSnapshotDirsAreListedButNotScanned(t *testing.T) {
	opts := fakeSubvolume(t)
	root := createSnapshotTree(t)

	analyzers := append(parityAnalyzers(),
		parityAnalyzer{"parallel", func(*testing.T) Analyzer { return CreateAnalyzer() }},
	)
	for _, tc := range analyzers {
		t.Run(tc.name, func(t *testing.T) {
			dir := tc.analyzer(t).AnalyzeDir(context.Background(), root, opts)
			dir.UpdateStats(false)
			got := collectStats(dir)

			assert.Equal(t, itemStats{size: 0, usage: 0, itemCount: 1, flag: snapshotFlag}, got["snaps"])
			assert.NotContains(t, got, filepath.Join("snaps", "1"))
			assert.Less(t, got["."].size, int64(1<<20), "snapshot content must not be counted")
		})
	}
}

// the summary analyzer lists the snapshot among the entries of the root.
func TestSnapshotDirsTopDirAnalyzer(t *testing.T) {
	opts := fakeSubvolume(t)
	root := createSnapshotTree(t)

	dir := CreateTopDirAnalyzer().AnalyzeDir(context.Background(), root, opts)

	var snapshot *SimpleFile
	for i, file := range dir.(*SimpleDir).Files {
		if file.Name == "snaps" {
			snapshot = &dir.(*SimpleDir).Files[i]
		}
	}
	require.NotNil(t, snapshot)
	assert.Equal(t, SimpleFile{Name: "snaps", Mtime: snapshot.Mtime, Flag: snapshotFlag, ItemCount: 1, IsDir: true}, *snapshot)
}

func TestSnapshotDirsAreScannedWithoutSkipOption(t *testing.T) {
	fakeSubvolume(t)
	root := createSnapshotTree(t)

	dir := CreateAnalyzer().AnalyzeDir(context.Background(), root, Options{})
	dir.UpdateStats(false)

	assert.GreaterOrEqual(t, dir.GetSize(), int64(1<<20))
}

func TestAttachSnapshotScopeStaysOutOfParentTotals(t *testing.T) {
	opts := fakeSubvolume(t)
	root := createSnapshotTree(t)
	require.NoError(t, os.WriteFile(filepath.Join(root, "plain"), []byte("hello"), 0o600))

	parent := CreateAnalyzer().AnalyzeDir(context.Background(), root, opts).(*Dir)
	parent.UpdateStats(false)
	usageBefore := parent.GetUsage()
	placeholder := parent.Files[slices.IndexFunc(parent.Files, func(item fs.Item) bool { return item.GetName() == "snaps" })]
	require.True(t, IsUnscannedSnapshot(placeholder))
	require.True(t, CanScanSnapshot(placeholder))

	scanned := CreateSubvolumeAnalyzer().AnalyzeDir(context.Background(), filepath.Join(root, "snaps"), opts)
	require.NoError(t, AttachSnapshotScope(placeholder, scanned))

	parent.UpdateStats(false)
	assert.Equal(t, usageBefore, parent.GetUsage(), "the scope must not count for the rest of the disk")
	assert.Equal(t, snapshotFlag, scanned.GetFlag())
	assert.Equal(t, filepath.Join(root, "snaps"), scanned.GetPath())
	assert.GreaterOrEqual(t, scanned.GetSize(), int64(1<<20), "the scope reports its own size")
	assert.False(t, IsUnscannedSnapshot(scanned))
	assert.True(t, InSnapshotScope(scanned))
	assert.Equal(t, "1", slices.Collect(scanned.GetFiles(fs.SortByName, fs.SortAsc))[0].GetName())
	assert.Error(t, AttachSnapshotScope(placeholder, scanned), "the placeholder is gone after attaching")
}

func TestSubvolumeAnalyzerWalksInNaturalOrder(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"10", "2", "1"} {
		require.NoError(t, os.Mkdir(filepath.Join(root, name), os.ModePerm))
	}
	var order []string
	opts := Options{IgnoreDir: func(name, _ string) bool {
		order = append(order, name)
		return false
	}}

	CreateSubvolumeAnalyzer().AnalyzeDir(context.Background(), root, opts)

	assert.Equal(t, []string{"1", "2", "10"}, order)
}
