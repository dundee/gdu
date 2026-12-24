package analyze

import (
	"slices"
	"testing"
	"time"

	"github.com/dundee/gdu/v6/pkg/fs"
	"github.com/stretchr/testify/assert"
)

func TestIsDir(t *testing.T) {
	dir := Dir{
		File: &File{
			Name: "xxx",
			Size: 5,
		},
		ItemCount: 2,
	}
	file := &File{
		Name:   "yyy",
		Size:   2,
		Parent: &dir,
	}
	dir.Files = fs.Files{file}

	assert.True(t, dir.IsDir())
	assert.False(t, file.IsDir())
}

func TestGetType(t *testing.T) {
	dir := Dir{
		File: &File{
			Name: "xxx",
			Size: 5,
		},
		ItemCount: 2,
	}
	file := &File{
		Name:   "yyy",
		Size:   2,
		Parent: &dir,
		Flag:   ' ',
	}
	file2 := &File{
		Name:   "yyy",
		Size:   2,
		Parent: &dir,
		Flag:   '@',
	}
	dir.Files = fs.Files{file, file2}

	assert.Equal(t, "Directory", dir.GetType())
	assert.Equal(t, "File", file.GetType())
	assert.Equal(t, "Other", file2.GetType())
}

func TestFind(t *testing.T) {
	dir := Dir{
		File: &File{
			Name: "xxx",
			Size: 5,
		},
		ItemCount: 2,
	}

	file := &File{
		Name:   "yyy",
		Size:   2,
		Parent: &dir,
	}
	file2 := &File{
		Name:   "zzz",
		Size:   3,
		Parent: &dir,
	}
	dir.Files = fs.Files{file, file2}

	i, _ := dir.Files.IndexOf(file)
	assert.Equal(t, 0, i)
	i, _ = dir.Files.IndexOf(file2)
	assert.Equal(t, 1, i)
}

func TestRemove(t *testing.T) {
	dir := Dir{
		File: &File{
			Name: "xxx",
			Size: 5,
		},
		ItemCount: 2,
	}

	file := &File{
		Name:   "yyy",
		Size:   2,
		Parent: &dir,
	}
	file2 := &File{
		Name:   "zzz",
		Size:   3,
		Parent: &dir,
	}
	dir.Files = fs.Files{file, file2}

	dir.Files = dir.Files.Remove(file)

	assert.Equal(t, 1, len(dir.Files))
	assert.Equal(t, file2, dir.Files[0])
}

func TestRemoveNotInDir(t *testing.T) {
	dir := Dir{
		File: &File{
			Name:  "xxx",
			Size:  5,
			Usage: 8,
		},
		ItemCount: 2,
	}

	file := &File{
		Name:   "yyy",
		Size:   2,
		Usage:  4,
		Parent: &dir,
	}
	file2 := &File{
		Name:  "zzz",
		Size:  3,
		Usage: 4,
	}
	dir.Files = fs.Files{file}

	_, ok := dir.Files.IndexOf(file2)
	assert.Equal(t, false, ok)

	dir.Files = dir.Files.Remove(file2)

	assert.Equal(t, 1, len(dir.Files))
}

func TestUpdateStats(t *testing.T) {
	dir := Dir{
		File: withMtime(&File{
			Name: "xxx",
			Size: 1,
		}, time.Date(2021, 8, 19, 0, 40, 0, 0, time.UTC)),
		ItemCount: 1,
	}

	file := withMtime(&File{
		Name:   "yyy",
		Size:   2,
		Parent: &dir,
	}, time.Date(2021, 8, 19, 0, 41, 0, 0, time.UTC))
	file2 := withMtime(&File{
		Name:   "zzz",
		Size:   3,
		Parent: &dir,
	}, time.Date(2021, 8, 19, 0, 42, 0, 0, time.UTC))
	dir.Files = fs.Files{file, file2}

	dir.UpdateStats(false)

	assert.Equal(t, int64(5), dir.Size)
	assert.Equal(t, 42, dir.GetMtime().UTC().Minute())
}

func TestUpdateStatsWithFileFiltering(t *testing.T) {
	dir := Dir{
		File: withMtime(&File{
			Name: "xxx",
			Size: 1,
		}, time.Date(2021, 8, 19, 0, 40, 0, 0, time.UTC)),
		ItemCount: 1,
	}

	file := withMtime(&File{
		Name:   "yyy.go",
		Size:   2,
		Usage:  2048,
		Parent: &dir,
	}, time.Date(2021, 8, 19, 0, 41, 0, 0, time.UTC))
	file2 := withMtime(&File{
		Name:   "zzz.go",
		Size:   3,
		Usage:  1024,
		Parent: &dir,
	}, time.Date(2021, 8, 19, 0, 42, 0, 0, time.UTC))
	subdir := &Dir{
		File: withMtime(&File{
			Name:   "subdir",
			Size:   4,
			Parent: &dir,
		}, time.Date(2021, 8, 19, 0, 43, 0, 0, time.UTC)),
		ItemCount: 1,
	}
	subsubdir := &Dir{
		File: withMtime(&File{
			Name:   "subsubdir",
			Size:   4,
			Parent: subdir,
		}, time.Date(2021, 8, 19, 0, 43, 0, 0, time.UTC)),
		ItemCount: 1,
	}
	subdir.Files = fs.Files{subsubdir}
	dir.Files = fs.Files{file, file2, subdir}

	dir.UpdateStats(true)

	assert.Equal(t, int64(1024+5), dir.Size)
	assert.Equal(t, int64(4), dir.ItemCount)
	assert.Equal(t, int64(1024+2048), dir.Usage)
	assert.Equal(t, 43, dir.GetMtime().UTC().Minute())
}

func TestDirOwnUsageIsCounted(t *testing.T) {
	newTree := func() *Dir {
		root := &Dir{File: &File{Name: "root"}, ItemCount: 1, OwnUsage: 4096}
		sub := &Dir{File: &File{Name: "sub", Parent: root}, ItemCount: 1, OwnUsage: 4096}
		leaf := &Dir{File: &File{Name: "leaf", Parent: sub}, ItemCount: 1}
		sub.Files = fs.Files{leaf}
		root.Files = fs.Files{sub}
		return root
	}

	root := newTree()
	root.UpdateStats(false)
	assert.Equal(t, int64(2*4096), root.GetUsage())
	assert.Equal(t, int64(3), root.GetItemCount())

	// Filtering collapses a tree of empty dirs to one item, but the blocks the
	// directories occupy are still counted.
	root = newTree()
	root.UpdateStats(true)
	assert.Equal(t, int64(2*4096), root.GetUsage())
	assert.Equal(t, int64(1), root.GetItemCount())
}

func TestGetMultiLinkedInode(t *testing.T) {
	file := &File{
		Name: "xxx",
		Mli:  5,
	}

	assert.Equal(t, uint64(5), file.GetMultiLinkedInode())
}

func TestGetPathWithoutLeadingSlash(t *testing.T) {
	dir := &Dir{
		File: &File{
			Name:  "C:\\",
			Size:  5,
			Usage: 12,
		},
		ItemCount: 3,
		BasePath:  "",
	}

	assert.Equal(t, "C:\\", dir.GetPath())
}

func TestSetParent(t *testing.T) {
	dir := &Dir{
		File: &File{
			Name:  "root",
			Size:  5,
			Usage: 12,
		},
		ItemCount: 3,
		BasePath:  "/",
	}
	file := &File{
		Name: "xxx",
		Mli:  5,
	}
	file.SetParent(dir)

	assert.Equal(t, "root", file.GetParent().GetName())
}

func TestGetFiles(t *testing.T) {
	file := &File{
		Name: "xxx",
		Mli:  5,
	}
	dir := &Dir{
		File: &File{
			Name:  "root",
			Size:  5,
			Usage: 12,
		},
		ItemCount: 3,
		BasePath:  "/",
		Files:     fs.Files{file},
	}

	dirFiles := slices.Collect(dir.GetFiles(fs.SortByName, fs.SortAsc))
	assert.Equal(t, file.Name, dirFiles[0].GetName())
	fileFiles := slices.Collect(file.GetFiles(fs.SortByName, fs.SortAsc))
	assert.Equal(t, 0, len(fileFiles))
}

func TestStatsFromJSONArePreserved(t *testing.T) {
	dir := &Dir{
		File: &File{
			Name:  "summary",
			Size:  4096,
			Usage: 2048,
		},
		ItemCount: 2,
	}
	dir.SetStatsFromJSON()

	dir.UpdateStats(false)
	assert.Equal(t, int64(4096), dir.GetSize())
	assert.Equal(t, int64(2048), dir.GetUsage())
	assert.Equal(t, int64(2), dir.GetItemCount())

	dir.UpdateStats(true)
	count, size, usage := dir.itemStats(fs.NewHardLinks(), true)
	assert.Equal(t, int64(2), count)
	assert.Equal(t, int64(4096), size)
	assert.Equal(t, int64(2048), usage)
}

func TestDisplayedItemCount(t *testing.T) {
	file := &File{Name: "file"}

	emptyDir := &Dir{
		File:      &File{Name: "empty"},
		ItemCount: 1,
	}

	dirWithThree := &Dir{
		File:      &File{Name: "three"},
		ItemCount: 4,
	}

	// a file counts itself
	assert.Equal(t, int64(1), fs.DisplayedItemCount(file))
	// a directory does not count itself
	assert.Equal(t, int64(0), fs.DisplayedItemCount(emptyDir))
	assert.Equal(t, int64(3), fs.DisplayedItemCount(dirWithThree))
}

func BenchmarkUpdateStats(b *testing.B) {
	const dirs = 100
	const filesPerDir = 100
	root := &Dir{File: &File{Name: "root"}, ItemCount: 1}
	now := time.Unix(1_700_000_000, 0)
	for range dirs {
		sub := &Dir{File: &File{Name: "sub", Parent: root}, ItemCount: 1, Files: make(fs.Files, 0, filesPerDir)}
		for j := range filesPerDir {
			sub.Files = append(sub.Files, withMtime(&File{
				Name:   "file",
				Size:   int64(j + 1),
				Usage:  4096,
				Flag:   ' ',
				Parent: sub,
			}, now))
		}
		root.Files = append(root.Files, sub)
	}

	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		root.UpdateStats(false)
	}
}

// withSharedUsage sets the shared usage of file, a literal, and returns it.
func withSharedUsage(file *File, usage int64) *File {
	file.SetSharedUsage(usage)
	return file
}

// A File keeps the instant of its mtime, and tells an unset mtime apart from
// any time, the Unix epoch included.
func TestFileMtimeRoundTrip(t *testing.T) {
	for _, mtime := range []time.Time{
		{},
		time.Unix(0, 0),
		time.Unix(-1, 999_999_999),
		time.Date(1, 1, 1, 0, 0, 0, 1, time.UTC),
		time.Date(1900, 2, 3, 4, 5, 6, 7, time.UTC),
		time.Date(2024, 5, 6, 7, 8, 9, 123456789, time.FixedZone("x", 3600)),
		time.Date(9999, 12, 31, 23, 59, 59, 999_999_999, time.UTC),
	} {
		f := &File{}
		f.SetMtime(mtime)
		got := f.GetMtime()
		assert.True(t, got.Equal(mtime), "%v != %v", got, mtime)
		assert.Equal(t, mtime.IsZero(), got.IsZero(), mtime)
	}
}

func TestMtimeKeyOrdersAsTimes(t *testing.T) {
	times := []time.Time{
		{},
		time.Date(1900, 1, 1, 0, 0, 0, 0, time.UTC),
		time.Unix(-1, 999_999_999),
		time.Unix(0, 0),
		time.Unix(0, 1),
		time.Unix(1, 0),
		time.Date(2024, 5, 6, 7, 8, 9, 123456789, time.UTC),
	}
	for _, a := range times {
		for _, b := range times {
			assert.Equal(t, a.After(b), mtimeKeyOf(a).after(mtimeKeyOf(b)), "%v after %v", a, b)
		}
	}
}
