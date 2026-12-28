package analyze

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dundee/gdu/v6/internal/testdir"
)

// ncduTotals adds up an export the way ncdu reads it: every item, directories
// included, counts its own asize and dsize, which default to 0.
func ncduTotals(t *testing.T, node any) (asize, dsize int64) {
	t.Helper()
	switch node := node.(type) {
	case []any:
		for _, child := range node {
			a, d := ncduTotals(t, child)
			asize, dsize = asize+a, dsize+d
		}
	case map[string]any:
		if v, ok := node["asize"].(float64); ok {
			asize = int64(v)
		}
		if v, ok := node["dsize"].(float64); ok {
			dsize = int64(v)
		}
	default:
		t.Fatalf("unexpected JSON value %T", node)
	}
	return asize, dsize
}

// exportOf scans test_dir with the analyzer a, as gdu does, and returns the
// tree and its export with the header gdu writes.
func exportOf(t *testing.T, a Analyzer) (Node, []byte) {
	t.Helper()
	root := a.AnalyzeDir(context.Background(), "test_dir", Options{})
	root.UpdateStats(false)
	var out bytes.Buffer
	out.WriteString(`[1,2,{"progname":"gdu","progver":"test","timestamp":0},` + "\n")
	require.NoError(t, root.EncodeJSON(&out, true, nil))
	out.WriteString("]")
	return root, out.Bytes()
}

func exportingAnalyzers(t *testing.T) map[string]Analyzer {
	sqlite, err := createSqliteAnalyzer(filepath.Join(t.TempDir(), "gdu.sqlite"))
	require.NoError(t, err)
	t.Cleanup(func() { sqlite.storage.Close() })
	return map[string]Analyzer{
		"memory": CreateAnalyzer(),
		"badger": func() Analyzer {
			a := createStoredAnalyzer(filepath.Join(t.TempDir(), "gdu.badger"))
			t.Cleanup(func() { _ = a.Close() })
			return a
		}(),
		"sqlite": sqlite,
	}
}

// ncdu adds up the sizes of every item of an export; directories gave their
// totals, which ncdu counted again at every level above them.
func TestExportAddsUpAsNcduReadsIt(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	for name, a := range exportingAnalyzers(t) {
		t.Run(name, func(t *testing.T) {
			root, data := exportOf(t, a)
			var doc []any
			require.NoError(t, json.Unmarshal(data, &doc))

			asize, dsize := ncduTotals(t, doc[3])

			assert.Equal(t, root.GetSize(), asize)
			assert.Equal(t, root.GetUsage(), dsize)
		})
	}
}

// gdu reads its export back with the totals it wrote, also of directories it
// exported without their entries.
func TestExportReadsBackWithItsTotals(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	for name, a := range exportingAnalyzers(t) {
		t.Run(name, func(t *testing.T) {
			root, data := exportOf(t, a)

			read, err := ReadAnalysis(bytes.NewReader(data))
			require.NoError(t, err)
			read.UpdateStats(false)

			assert.Equal(t, root.GetSize(), read.GetSize())
			assert.Equal(t, root.GetUsage(), read.GetUsage())
			assert.Equal(t, root.GetItemCount(), read.GetItemCount())
		})
	}
}

// An export of a scan that browsed archives reads back with the totals of the
// scan: an archive counts as the file it is, not as what it holds.
func TestExportReadsBackBrowsedArchivesWithTheirTotals(t *testing.T) {
	root := makeArchiveTree(t)

	for name, a := range exportingAnalyzers(t) {
		t.Run(name, func(t *testing.T) {
			scanned := scanArchives(t, a, root, true).(Node)

			// the second round is an export of an imported export
			tree := scanned
			for range 2 {
				var out bytes.Buffer
				out.WriteString(`[1,2,{"progname":"gdu"},`)
				require.NoError(t, tree.EncodeJSON(&out, true, nil))
				out.WriteString("]")

				read, err := ReadAnalysis(&out)
				require.NoError(t, err)
				read.UpdateStats(false)
				tree = read

				assert.Equal(t, scanned.GetSize(), tree.GetSize())
				assert.Equal(t, scanned.GetUsage(), tree.GetUsage())
				for _, archiveName := range []string{"data.tar.gz", "data.zip"} {
					want := childNamed(t, childNamed(t, scanned, "sub"), archiveName)
					got := childNamed(t, childNamed(t, tree, "sub"), archiveName)
					assert.Equal(t, want.GetSize(), got.GetSize(), archiveName)
					assert.Equal(t, want.GetUsage(), got.GetUsage(), archiveName)
					assert.Equal(t, want.GetItemCount(), got.GetItemCount(), archiveName)
					assert.Equal(t, want.GetFlag(), got.GetFlag(), archiveName)
					assert.Equal(t, int64(2<<20+1000), childNamed(t, got, "inner").GetSize(), archiveName)
				}
			}
		})
	}
}

// A depth-limited export keeps the totals of the directories it cut.
func TestTruncatedExportKeepsItsTotals(t *testing.T) {
	input := `[1,2,{"progname":"gdu"},
		[{"name":"/root","dsize":4096,"gdu_asize":300,"gdu_dsize":16384,"items":4},
		[{"name":"cut","dsize":4096,"gdu_asize":300,"gdu_dsize":12288,"items":3}]]]`

	dir, err := ReadAnalysis(bytes.NewBufferString(input))
	require.NoError(t, err)
	dir.UpdateStats(false)

	assert.Equal(t, int64(300), dir.GetSize())
	assert.Equal(t, int64(16384), dir.GetUsage())
	assert.Equal(t, int64(4), dir.GetItemCount())
	assert.Equal(t, int64(4096), dir.OwnUsage)
}

// --output-attrs can leave out any of the three totals. Neither a cut
// directory nor a browsed archive can recover its sizes from its entries.
func TestReadAnalysisKeepsSelectedTotals(t *testing.T) {
	for _, tc := range []struct {
		name, node         string
		size, usage, items int64
	}{
		{"depth without items", `[{"name":"cut","dsize":4096,"gdu_asize":300,"gdu_dsize":12288}]`, 300, 12288, 1},
		{"summary with zero size", `[{"name":"cut","gdu_asize":0}]`, 0, 0, 1},
		{"usage only", `[{"name":"cut","dsize":4096,"gdu_dsize":8192}]`, EmptyDirSize, 8192, 1},
		{"items only", `[{"name":"cut","items":4}]`, EmptyDirSize, 0, 4},
		{"legacy without items", `[{"name":"cut","asize":300,"dsize":4096}]`, 300, 4096, 1},
		{"archive without items", `[{"name":"a.zip","gdu_archive":"zip","gdu_asize":90,"gdu_dsize":100},
			{"name":"data","asize":1000,"dsize":1000}]`, 90, 100, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := `[1,2,{"progname":"gdu"},[{"name":"/root"},` + tc.node + `]]`
			dir, err := ReadAnalysis(bytes.NewBufferString(input))
			require.NoError(t, err)
			dir.UpdateStats(false)

			assert.Equal(t, tc.size, dir.GetSize())
			assert.Equal(t, tc.usage, dir.GetUsage())
			assert.Equal(t, tc.items+1, dir.GetItemCount())
		})
	}
}

// In an export by ncdu, a directory's asize and dsize are its own.
func TestReadNcduExport(t *testing.T) {
	input := `[1,2,{"progname":"ncdu","progver":"2.4","timestamp":0},
		[{"name":"/root","asize":4096,"dsize":8192},
		{"name":"f","asize":100,"dsize":4096},
		[{"name":"sub","asize":4096,"dsize":4096},
		{"name":"g","asize":200,"dsize":4096}]]]`

	dir, err := ReadAnalysis(bytes.NewBufferString(input))
	require.NoError(t, err)
	dir.UpdateStats(false)

	assert.Equal(t, int64(8192+4096+4096+4096), dir.GetUsage(), "as ncdu shows it")
	assert.Equal(t, int64(300), dir.GetSize())
	assert.Equal(t, int64(4096+4096), dir.Files[1].GetUsage())
}
