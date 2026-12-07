//go:build !windows && !plan9

package analyze

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dundee/gdu/v6/internal/badgerstore"
	"github.com/dundee/gdu/v6/pkg/fs"
)

// Removing the links of a file from a stored tree keeps the file counted
// while a link is left, in the tree and in the database.
func TestStoredHardLinkRemoval(t *testing.T) {
	path := t.TempDir()
	writeSized(t, filepath.Join(path, "a", "f"), 40000, zeroTime)
	require.NoError(t, os.MkdirAll(filepath.Join(path, "b"), 0o755))
	require.NoError(t, os.Link(filepath.Join(path, "a", "f"), filepath.Join(path, "b", "g")))
	fileUsage := usageOf(t, filepath.Join(path, "a", "f"))
	db := filepath.Join(t.TempDir(), "gdu.badger")
	root := createStoredAnalyzer(db).AnalyzeDir(context.Background(), path, Options{})
	root.UpdateStats(false)
	usage, count := root.GetUsage(), root.GetItemCount()

	a := entry(t, root, "a")
	require.NoError(t, RemoveEntry(a, entry(t, a, "f")))

	assert.Equal(t, usage, root.GetUsage(), "g is still there")
	assert.Equal(t, count-1, root.GetItemCount())
	assert.GreaterOrEqual(t, entry(t, root, "b").GetUsage(), fileUsage, "g is counted now")

	loaded, err := createStoredAnalyzer(db).LoadAnalysis(path)
	require.NoError(t, err)
	assert.Equal(t, usage, loaded.GetUsage())
	assert.Equal(t, count-1, loaded.GetItemCount())

	b := entry(t, root, "b")
	require.NoError(t, RemoveEntry(b, entry(t, b, "g")))

	assert.Equal(t, usage-fileUsage, root.GetUsage())
}

// makeHardLinkFixture creates a tree whose hard-linked files have their
// first link in tree order in various places: a file of a directory comes
// before its subdirectories, whatever the names.
func makeHardLinkFixture(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "scan")
	link := func(from, to string) {
		require.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(path, to)), 0o755))
		require.NoError(t, os.Link(filepath.Join(path, from), filepath.Join(path, to)))
	}
	writeSized(t, filepath.Join(path, "a", "b", "g"), 40000, zeroTime)
	link("a/b/g", "z")
	link("a/b/g", "a/f")
	writeSized(t, filepath.Join(path, "b", "h"), 20000, zeroTime)
	link("b/h", "a/b/h2")
	writeSized(t, filepath.Join(path, "c", "d", "e", "k"), 10000, zeroTime)
	link("c/d/e/k", "c/k2")
	link("c/d/e/k", "c/d/e/k3")
	writeSized(t, filepath.Join(path, "c", "plain"), 5000, zeroTime)
	return path
}

func linkPaths(links *fs.HardLinks, item fs.Item) []string {
	key, ok := HardLinkKey(item)
	if !ok {
		return nil
	}
	var paths []string
	for _, link := range links.Links(key) {
		paths = append(paths, link.GetPath())
	}
	return paths
}

// A stored scan counts each hard-linked file through the same link as the
// in-memory tree, in the tree and in the database, and indexes the links in
// the same order.
func TestStoredHardLinksCountLikeInMemory(t *testing.T) {
	path := makeHardLinkFixture(t)
	opts := Options{IgnoreDir: noIgnoredDirs}

	memory := CreateAnalyzer().AnalyzeDir(context.Background(), path, opts)
	memoryLinks := memory.UpdateStats(false)

	db := filepath.Join(t.TempDir(), "gdu.badger")
	stored := createStoredAnalyzer(db).AnalyzeDir(context.Background(), path, opts)
	storedLinks := stored.UpdateStats(false)

	want := flatten(memory)
	assert.Equal(t, want, flatten(stored))

	loaded, err := createStoredAnalyzer(db).LoadAnalysis(path)
	require.NoError(t, err)
	assert.Equal(t, want, flatten(loaded))

	for _, name := range [][]string{{"z"}, {"b", "h"}, {"c", "k2"}} {
		memoryItem, storedItem := memory, fs.Item(stored)
		for _, n := range name {
			memoryItem, storedItem = entry(t, memoryItem, n).(Node), entry(t, storedItem, n)
		}
		assert.Equal(t, linkPaths(memoryLinks, memoryItem), linkPaths(storedLinks, storedItem), name)
		assert.Len(t, linkPaths(storedLinks, storedItem), 3-boolToInt(name[0] == "b"), name)
	}
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// A file linked from two scanned roots is counted in the first of them only,
// as in the in-memory tree.
func TestStoredHardLinksAcrossRoots(t *testing.T) {
	path := makeHardLinkFixture(t)
	opts := Options{IgnoreDir: noIgnoredDirs}
	roots := []string{filepath.Join(path, "c"), filepath.Join(path, "a")}

	var memoryRoots, storedRoots []fs.Item
	for _, root := range roots {
		memoryRoots = append(memoryRoots, CreateAnalyzer().AnalyzeDir(context.Background(), root, opts))
		db := filepath.Join(t.TempDir(), "gdu.badger")
		storedRoots = append(storedRoots, createStoredAnalyzer(db).AnalyzeDir(context.Background(), root, opts))
	}
	memory := CreateVirtualRootDir(memoryRoots...)
	memory.UpdateStats(false)
	stored := CreateVirtualRootDir(storedRoots...)
	stored.UpdateStats(false)

	assert.Equal(t, flatten(memory), flatten(stored))
}

// When the totals are computed with another filtering of files than the scan
// used, they are computed again from the stored entries.
func TestStoredHardLinksWithOtherFiltering(t *testing.T) {
	path := makeHardLinkFixture(t)
	opts := Options{IgnoreDir: noIgnoredDirs}

	memory := CreateAnalyzer().AnalyzeDir(context.Background(), path, opts)
	memory.UpdateStats(true)
	stored := createStoredAnalyzer(filepath.Join(t.TempDir(), "gdu.badger")).AnalyzeDir(context.Background(), path, opts)
	stored.UpdateStats(true)

	assert.Equal(t, flatten(memory), flatten(stored))
}

// countingStore records the keys read and written in a RecordStore.
type countingStore struct {
	RecordStore
	mu   sync.Mutex
	gets []string
	puts []string
}

func (s *countingStore) Get(key []byte) ([]byte, bool, error) {
	s.mu.Lock()
	s.gets = append(s.gets, string(key))
	s.mu.Unlock()
	return s.RecordStore.Get(key)
}

func (s *countingStore) Put(key, value []byte) error {
	s.mu.Lock()
	s.puts = append(s.puts, string(key))
	s.mu.Unlock()
	return s.RecordStore.Put(key, value)
}

func (s *countingStore) reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.gets, s.puts = nil, nil
}

// A scan stores each directory once, and the totals then rewrite only the
// directories holding, at any depth, the counted link of a hard-linked file.
func TestStoredScanStoresEachDirectoryOnce(t *testing.T) {
	path := makeHardLinkFixture(t)
	store := &countingStore{RecordStore: badgerstore.New(filepath.Join(t.TempDir(), "gdu.badger"))}
	a := NewStoredAnalyzer(store)
	defer a.Close()

	root := a.AnalyzeDir(context.Background(), path, Options{IgnoreDir: noIgnoredDirs})
	var dirs []string
	for _, key := range store.puts {
		if !strings.HasPrefix(key, "\x00") {
			dirs = append(dirs, key)
		}
	}
	assert.ElementsMatch(t, []string{
		path,
		filepath.Join(path, "a"), filepath.Join(path, "a", "b"),
		filepath.Join(path, "b"),
		filepath.Join(path, "c"), filepath.Join(path, "c", "d"), filepath.Join(path, "c", "d", "e"),
	}, dirs)

	store.reset()
	root.UpdateStats(false)
	// z, a/b/h2 and c/k2 are counted: a/b/g, b/h and c/d/e/k3 are not
	changed := []string{path, filepath.Join(path, "a"), filepath.Join(path, "a", "b"), filepath.Join(path, "c")}
	assert.ElementsMatch(t, changed[1:], store.gets)
	assert.ElementsMatch(t, append(changed, string(infoKey)), store.puts)
}
