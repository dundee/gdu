package analyze

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dundee/gdu/v6/pkg/fs"
)

// devicesTree is /top on device 1 holding a/f and b/g on device 1, and m/h on
// device 2, all three with inode 42.
func devicesTree() *Dir {
	top := &Dir{File: &File{Name: "top", Flag: ' '}, BasePath: "/", Dev: 1}
	for _, d := range []struct {
		dir, file string
		dev       uint64
	}{{"a", "f", 1}, {"b", "g", 1}, {"m", "h", 2}} {
		dir := &Dir{File: &File{Name: d.dir, Flag: ' ', Parent: top}, Dev: d.dev}
		dir.Files = fs.Files{&File{Name: d.file, Flag: 'H', Size: 100, Usage: 4096, Mli: 42, Parent: dir}}
		top.Files = append(top.Files, dir)
	}
	return top
}

func entryNamed(t *testing.T, dir *Dir, name string) fs.Item {
	t.Helper()
	for _, entry := range dir.Files {
		if entry.GetName() == name {
			return entry
		}
	}
	t.Fatalf("no %s in %s", name, dir.GetPath())
	return nil
}

// Inode numbers repeat across filesystems: files on two devices sharing one
// are two files.
func TestHardLinksOnTwoDevicesAreTwoFiles(t *testing.T) {
	top := devicesTree()

	links := top.UpdateStats(false)

	assert.Equal(t, int64(2*4096), top.GetUsage())
	assert.Equal(t, int64(2*100), top.GetSize())
	assert.Equal(t, int64(7), top.GetItemCount())

	f := entryNamed(t, entryNamed(t, top, "a").(*Dir), "f")
	h := entryNamed(t, entryNamed(t, top, "m").(*Dir), "h")
	key, ok := HardLinkKey(f)
	require.True(t, ok)
	assert.Len(t, links.Links(key), 2, "f and g")
	key, ok = HardLinkKey(h)
	require.True(t, ok)
	assert.Len(t, links.Links(key), 1, "h alone")
}

// Each computation of the totals has an index of its own, so computing them
// again gives the same totals.
func TestTotalsComputedAgainAreTheSame(t *testing.T) {
	top := devicesTree()
	top.UpdateStats(false)
	usage, size := top.GetUsage(), top.GetSize()

	top.UpdateStats(false)

	assert.Equal(t, usage, top.GetUsage())
	assert.Equal(t, size, top.GetSize())
}

// Removing a directory holding the counted link of a file linked from
// elsewhere leaves the file counted through the other link.
func TestRemovingDirectoryWithCountedHardLink(t *testing.T) {
	top := devicesTree()
	top.UpdateStats(false)
	a, b := entryNamed(t, top, "a").(*Dir), entryNamed(t, top, "b").(*Dir)
	require.Equal(t, int64(4096), a.GetUsage(), "f is counted, as the first met")
	usage := top.GetUsage()

	top.RemoveFile(a)

	assert.Equal(t, usage, top.GetUsage())
	assert.Equal(t, int64(4096), b.GetUsage())
	assert.Equal(t, int64(5), top.GetItemCount())
}

// Emptying a file through one of its links empties the others with it, whether
// the link picked is the one counted or not. The file on the other device keeps
// its size.
func TestEmptyEntryEmptiesEveryHardLink(t *testing.T) {
	for _, picked := range []struct{ dir, file string }{{"a", "f"}, {"b", "g"}} {
		top := devicesTree()
		top.UpdateStats(false)
		dir := entryNamed(t, top, picked.dir).(*Dir)

		require.NoError(t, EmptyEntry(dir, entryNamed(t, dir, picked.file)))

		a, b := entryNamed(t, top, "a").(*Dir), entryNamed(t, top, "b").(*Dir)
		for _, item := range []fs.Item{a, entryNamed(t, a, "f"), b, entryNamed(t, b, "g")} {
			assert.Zero(t, item.GetSize(), "%s after emptying %s", item.GetPath(), picked.file)
			assert.Zero(t, item.GetUsage(), "%s after emptying %s", item.GetPath(), picked.file)
		}
		assert.Equal(t, int64(100), top.GetSize(), "h alone")
		assert.Equal(t, int64(4096), top.GetUsage(), "h alone")
		assert.Equal(t, int64(7), top.GetItemCount())
	}
}

// The device of a directory on another filesystem than its parent's is
// exported, so an imported analysis tells hard links on the two apart.
func TestDevicesSurviveExport(t *testing.T) {
	top := devicesTree()
	top.UpdateStats(false)
	var out bytes.Buffer
	require.NoError(t, top.EncodeJSON(&out, true, nil))
	assert.Contains(t, out.String(), `"name":"m","gdu_asize":100,"gdu_dsize":4096,"items":2,"dev":2`)
	assert.NotContains(t, out.String(), `"dev":1`, "the device is written only where it changes")

	imported, err := ReadAnalysis(bytes.NewBufferString(`[1,2,{"progname":"gdu"},` + out.String() + `]`))
	require.NoError(t, err)
	imported.UpdateStats(false)

	assert.Equal(t, uint64(0), imported.Dev)
	assert.Equal(t, uint64(0), entryNamed(t, imported, "a").(*Dir).Dev)
	assert.Equal(t, uint64(2), entryNamed(t, imported, "m").(*Dir).Dev)
	assert.Equal(t, int64(2*4096), imported.GetUsage())
}

// A parallel scan attaches each subdirectory when its walk finishes. Totals
// charge a hard-linked file to the first of its links in that list, so the
// list has to be sorted by name: os.ReadDir returns that order, and leaving
// the completion order in place moves the usage on refresh.
func TestHardLinkUsageFollowsNameOrderNotCompletionOrder(t *testing.T) {
	a := &BaseAnalyzer{}
	a.Init()
	sink := newTreeSink(a)

	root, ok := sink.openDir(nil, "/rsnapshot", true)
	require.True(t, ok)
	// A file is recorded before any subdirectory, as the walk does.
	root.AddFile(&File{Name: "readme", Size: 3, Usage: 3, Parent: root})

	first, ok := sink.openDir(root, "/rsnapshot/daily.0", false)
	require.True(t, ok)
	second, ok := sink.openDir(root, "/rsnapshot/daily.1", false)
	require.True(t, ok)
	third, ok := sink.openDir(root, "/rsnapshot/daily.2", false)
	require.True(t, ok)
	first.Dev, second.Dev, third.Dev = 1, 1, 1

	for _, dir := range []*Dir{first, second, third} {
		dir.AddFile(&File{
			Name: "data", Flag: 'H', Size: 100, Usage: 4096, Mli: 7, Parent: dir,
		})
	}

	// Finishing order is the reverse of name order.
	sink.addDir(root, third)
	sink.addDir(root, first)
	sink.addDir(root, second)
	sink.closeDir(root)
	root.UpdateStats(false)

	require.Len(t, root.Files, 4)
	assert.Equal(t, "readme", root.Files[0].GetName())
	assert.Equal(t, "daily.0", root.Files[1].GetName())
	assert.Equal(t, "daily.1", root.Files[2].GetName())
	assert.Equal(t, "daily.2", root.Files[3].GetName())
	assert.Equal(t, int64(4096), first.GetUsage(), "the earliest name keeps the file")
	assert.Equal(t, int64(0), second.GetUsage())
	assert.Equal(t, int64(0), third.GetUsage())
	assert.Equal(t, int64(3+4096), root.GetUsage(), "the file is counted once")
}
