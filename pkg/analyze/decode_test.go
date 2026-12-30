package analyze

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"slices"
	"testing"
	"testing/iotest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dundee/gdu/v6/pkg/fs"
)

func init() {
	slog.SetLogLoggerLevel(slog.LevelWarn)
}

func TestReadAnalysis(t *testing.T) {
	buff := bytes.NewBuffer([]byte(`
		[1,2,{"progname":"gdu","progver":"development","timestamp":1626806293},
		[{"name":"/home/xxx","asize":47000000,"dsize":64000000,"items":6,"mtime":1629333600},
		{"name":"gdu.json","asize":33805233,"dsize":33808384},
		{"name":"sock","notreg":true},
		[{"name":"app","asize":10022,"dsize":20480,"items":4},
		{"name":"app.go","asize":4638,"dsize":8192},
		{"name":"app_linux_test.go","asize":1410,"dsize":4096},
		{"name":"app_linux_test2.go","ino":1234,"hlnkc":true,"asize":1410,"dsize":4096},
		{"name":"app_test.go","asize":4974,"dsize":8192}],
		{"name":"main.go","asize":3205,"dsize":4096,"mtime":1629333600}]]
	`))

	dir, err := ReadAnalysis(buff)

	assert.Nil(t, err)
	assert.Equal(t, "xxx", dir.GetName())
	assert.Equal(t, "/home/xxx", dir.GetPath())
	assert.Equal(t, int64(47000000), dir.GetSize())
	assert.Equal(t, int64(64000000), dir.GetUsage())
	assert.Equal(t, int64(6), dir.GetItemCount())
	assert.Equal(t, int64(10022), dir.Files[2].GetSize())
	assert.Equal(t, int64(20480), dir.Files[2].GetUsage())
	assert.Equal(t, int64(4), dir.Files[2].GetItemCount())
	alt2 := dir.Files[2].(*Dir).Files[2].(*File)
	assert.Equal(t, "app_linux_test2.go", alt2.Name)
	assert.Equal(t, uint64(1234), alt2.Mli)
	assert.Equal(t, 'H', alt2.Flag)
}

func TestReadAnalysisKeepsNameOfRootDirectory(t *testing.T) {
	dir, err := ReadAnalysis(bytes.NewBufferString(
		`[1,2,{"progname":"gdu"},[{"name":"/"},[{"name":"etc"},{"name":"hosts","asize":5,"dsize":4096}]]]`,
	))

	require.NoError(t, err)
	assert.Equal(t, "/", dir.GetName())
	assert.Equal(t, "/", dir.GetPath())
	assert.Equal(t, "/etc", dir.Files[0].GetPath())
	assert.Equal(t, "/etc/hosts", dir.Files[0].(*Dir).Files[0].GetPath())
}

func TestReadAnalysisPreservesTruncatedDirectoryStats(t *testing.T) {
	input := bytes.NewBufferString(`
		[1,2,{"progname":"gdu","progver":"development","timestamp":0},
		[{"name":"/root","asize":4096,"dsize":4096,"items":3},
		[{"name":"summary","asize":4096,"dsize":4096,"items":2}]]]
	`)

	dir, err := ReadAnalysis(input)
	assert.NoError(t, err)
	dir.UpdateStats(false)

	assert.Equal(t, int64(4096), dir.GetSize())
	assert.Equal(t, int64(4096), dir.GetUsage())
	assert.Equal(t, int64(3), dir.GetItemCount())
	summary := dir.Files[0].(*Dir)
	assert.Equal(t, int64(4096), summary.GetSize())
	assert.Equal(t, int64(4096), summary.GetUsage())
	assert.Equal(t, int64(2), summary.GetItemCount())
	dir.UpdateStats(true)
	assert.Equal(t, int64(4096), dir.GetSize())
	assert.Equal(t, int64(4096), dir.GetUsage())
	assert.Equal(t, int64(3), dir.GetItemCount())
}

func TestReadAnalysisRecomputesEmptyDirStats(t *testing.T) {
	input := bytes.NewBufferString(`
		[1,2,{"progname":"gdu","progver":"development","timestamp":0},
		[{"name":"/empty","asize":512,"dsize":0,"items":1}]]
	`)

	dir, err := ReadAnalysis(input)
	assert.NoError(t, err)
	dir.UpdateStats(false)

	assert.Equal(t, int64(512), dir.GetSize())
	assert.Equal(t, int64(0), dir.GetUsage())
	assert.Equal(t, int64(1), dir.GetItemCount())
}

// A directory's exported dsize includes the blocks of the directory itself,
// which must survive recomputing the stats after import.
func TestReadAnalysisKeepsDirOwnUsage(t *testing.T) {
	input := bytes.NewBufferString(`
		[1,2,{"progname":"gdu","progver":"development","timestamp":0},
		[{"name":"/root","asize":1536,"dsize":20480,"items":5},
		{"name":"a","asize":1,"dsize":4096},
		[{"name":"sub","asize":1,"dsize":8192,"items":2},
		{"name":"b","asize":1,"dsize":4096}],
		[{"name":"empty","asize":512,"dsize":4096,"items":1}]]]
	`)

	dir, err := ReadAnalysis(input)
	assert.NoError(t, err)
	dir.UpdateStats(false)

	assert.Equal(t, int64(20480), dir.GetUsage())
	assert.Equal(t, int64(5), dir.GetItemCount())
	sub := dir.Files[1].(*Dir)
	assert.Equal(t, int64(8192), sub.GetUsage())
	empty := dir.Files[2].(*Dir)
	assert.Equal(t, int64(4096), empty.GetUsage())
	assert.Equal(t, int64(512), empty.GetSize())
	assert.Equal(t, int64(1), empty.GetItemCount())
}

// A depth-truncated directory that held real content exports with items >= 2,
// so even when its apparent size coincides with the empty-dir placeholder its
// stats must be preserved (not recomputed to zero). This pins the items == 1
// discriminator in HasEmptyDirPlaceholderStats as intentional.
func TestReadAnalysisPreservesTruncatedDirWithPlaceholderSize(t *testing.T) {
	input := bytes.NewBufferString(`
		[1,2,{"progname":"gdu","progver":"development","timestamp":0},
		[{"name":"/root","asize":1024,"dsize":0,"items":3},
		[{"name":"truncated","asize":512,"dsize":0,"items":2}]]]
	`)

	dir, err := ReadAnalysis(input)
	assert.NoError(t, err)
	dir.UpdateStats(false)

	truncated := dir.Files[0].(*Dir)
	assert.Equal(t, int64(512), truncated.GetSize())
	assert.Equal(t, int64(0), truncated.GetUsage())
	assert.Equal(t, int64(2), truncated.GetItemCount())
}

func TestReadAnalysisWithEmptyInput(t *testing.T) {
	buff := bytes.NewBuffer([]byte(``))

	_, err := ReadAnalysis(buff)

	assert.Equal(t, "unexpected end of JSON input", err.Error())
}

func TestReadAnalysisWithEmptyDict(t *testing.T) {
	buff := bytes.NewBuffer([]byte(`{}`))

	_, err := ReadAnalysis(buff)

	assert.Equal(t, "JSON file does not contain top level array", err.Error())
}

func TestReadFromBrokenInput(t *testing.T) {
	_, err := ReadAnalysis(&BrokenInput{})

	assert.Equal(t, "IO error", err.Error())
}

func TestReadAnalysisWithEmptyArray(t *testing.T) {
	buff := bytes.NewBuffer([]byte(`[]`))

	_, err := ReadAnalysis(buff)

	assert.Equal(t, "top level array must have at least 4 items", err.Error())
}

func TestReadAnalysisWithWrongContent(t *testing.T) {
	buff := bytes.NewBuffer([]byte(`[1,2,3,4]`))

	_, err := ReadAnalysis(buff)

	assert.Equal(t, "array of maps not found in the top level array on 4th position", err.Error())
}

func TestReadAnalysisWithEmptyContent(t *testing.T) {
	buff := bytes.NewBuffer([]byte(`[1,2,3,[]]`))

	_, err := ReadAnalysis(buff)

	assert.Equal(t, "directory array is empty", err.Error())
}

func TestReadAnalysisWithEmptyDirContent(t *testing.T) {
	buff := bytes.NewBuffer([]byte(`[1,2,3,[{}]]`))

	_, err := ReadAnalysis(buff)

	assert.Equal(t, "directory name is not a string", err.Error())
}

func TestReadAnalysisWithWrongDirItem(t *testing.T) {
	buff := bytes.NewBuffer([]byte(`[1,2,3,[1, 2, 3]]`))

	_, err := ReadAnalysis(buff)

	assert.Equal(t, "directory item is not a map", err.Error())
}

func TestReadAnalysisWithWrongName(t *testing.T) {
	buff := bytes.NewBuffer([]byte(`[1,2,3,[{"name":"/"},{"name":42}]]`))

	_, err := ReadAnalysis(buff)

	assert.Equal(t, "file name is not a string", err.Error())
}

func TestReadAnalysisWithWrongSubdirItem(t *testing.T) {
	buff := bytes.NewBuffer([]byte(`[1,2,3,[{"name":"xxx"}, [1,2,3]]]`))

	_, err := ReadAnalysis(buff)

	assert.Equal(t, "xxx: directory item is not a map", err.Error())
}

// An export may come from anywhere: a name that is no single name would give
// its item the path of another, which deleting it would remove.
func TestReadAnalysisRefusesNamesThatAreNoSingleName(t *testing.T) {
	for _, name := range []string{"..", ".", "", "../../etc/passwd", "a/b", "/etc"} {
		quoted, err := json.Marshal(name)
		require.NoError(t, err)

		for _, doc := range []string{
			`[1,2,3,[{"name":"/home/user"},[{"name":"sub"},{"name":` + string(quoted) + `}]]]`,
			`[1,2,3,[{"name":"/home/user"},[{"name":"sub"},[{"name":` + string(quoted) + `}]]]]`,
		} {
			_, err := ReadAnalysis(bytes.NewBufferString(doc))

			require.Error(t, err, doc)
			assert.Contains(t, err.Error(), "/home/user/sub: invalid", doc)
		}
	}
}

// The top directory is named by its path, as gdu and ncdu export it.
func TestReadAnalysisNamesTheTopDirectoryByItsPath(t *testing.T) {
	dir, err := ReadAnalysis(bytes.NewBufferString(`[1,2,3,[{"name":"/home/user"},[{"name":"sub"},{"name":"f"}]]]`))

	require.NoError(t, err)
	assert.Equal(t, "/home/user", dir.GetPath())
	sub := dir.Files[0]
	assert.Equal(t, "/home/user/sub", sub.GetPath())
	assert.Equal(t, "/home/user/sub/f", slices.Collect(sub.GetFiles(fs.SortByName, fs.SortAsc))[0].GetPath())
}

type BrokenInput struct{}

func (i *BrokenInput) Read(p []byte) (n int, err error) {
	return 0, errors.New("IO error")
}

func TestReadAnalysisReadError(t *testing.T) {
	buff := bytes.NewBuffer([]byte(`
		[1,2,{"progname":"gdu","progver":"development","timestamp":1626806293},
		[{"name":"/home/xxx"},
		[{"name":"locked","read_error":true}],
		[{"name":"fine"}]]]
	`))

	dir, err := ReadAnalysis(buff)

	assert.Nil(t, err)
	assert.Equal(t, '!', dir.Files[0].GetFlag())
	assert.Equal(t, ' ', dir.Files[1].GetFlag())
}

func TestReadAnalysisSharedUsage(t *testing.T) {
	buff := bytes.NewBuffer([]byte(`
		[1,2,{"progname":"gdu","progver":"development","timestamp":1626806293},
		[{"name":"/home/xxx","asize":8192,"dsize":4096,"items":2},
		{"name":"clone","asize":8192,"dsize":4096,"shsize":4096}]]
	`))

	dir, err := ReadAnalysis(buff)

	assert.Nil(t, err)
	clone := dir.Files[0].(*File)
	assert.Equal(t, int64(4096), clone.Usage)
	assert.Equal(t, int64(4096), clone.GetSharedUsage())
}

func TestReadAnalysisBooleanFileFlags(t *testing.T) {
	for _, tc := range []struct {
		name   string
		fields string
		flag   rune
		kind   string
	}{
		{"absent", "", ' ', "File"},
		{"notreg-false", `,"notreg":false`, ' ', "File"},
		{"notreg-true", `,"notreg":true`, '@', "Other"},
		{"hlnkc-false", `,"hlnkc":false`, ' ', "File"},
		{"hlnkc-true", `,"hlnkc":true`, 'H', "File"},
		{"both-false", `,"notreg":false,"hlnkc":false`, ' ', "File"},
		{"notreg-true-hlnkc-false", `,"notreg":true,"hlnkc":false`, '@', "Other"},
		{"notreg-false-hlnkc-true", `,"notreg":false,"hlnkc":true`, 'H', "File"},
		{"both-true", `,"notreg":true,"hlnkc":true`, 'H', "File"},
		{"null", `,"notreg":null,"hlnkc":null`, ' ', "File"},
		{"strings", `,"notreg":"true","hlnkc":"true"`, ' ', "File"},
		{"numbers", `,"notreg":1,"hlnkc":1`, ' ', "File"},
		{"objects", `,"notreg":{},"hlnkc":{}`, ' ', "File"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			document := `[1,2,{"progname":"ncdu"},[{"name":"/root"},{"name":"entry","ino":1234,"asize":7,"dsize":4096` + tc.fields + `}]]`
			dir, err := ReadAnalysis(bytes.NewBufferString(document))
			require.NoError(t, err)
			require.Len(t, dir.Files, 1)
			file := dir.Files[0]
			assert.Equal(t, tc.flag, file.GetFlag())
			assert.Equal(t, tc.kind, file.GetType())
			assert.Equal(t, int64(7), file.GetSize())
			assert.Equal(t, int64(4096), file.GetUsage())

			var output bytes.Buffer
			require.NoError(t, dir.EncodeJSON(&output, true, nil))
			var exported []any
			require.NoError(t, json.Unmarshal(output.Bytes(), &exported))
			require.Len(t, exported, 2)
			attributes, ok := exported[1].(map[string]any)
			require.True(t, ok)
			if tc.flag == '@' {
				assert.Equal(t, true, attributes["notreg"])
			} else {
				assert.NotContains(t, attributes, "notreg")
			}
			if tc.flag == 'H' {
				assert.Equal(t, true, attributes["hlnkc"])
				assert.Equal(t, float64(1234), attributes["ino"])
			} else {
				assert.NotContains(t, attributes, "hlnkc")
				assert.NotContains(t, attributes, "ino")
			}

			reimported, err := ReadAnalysis(bytes.NewBufferString(fmt.Sprintf(`[1,2,{"progname":"gdu"},%s]`, output.String())))
			require.NoError(t, err)
			require.Len(t, reimported.Files, 1)
			assert.Equal(t, tc.flag, reimported.Files[0].GetFlag())
			assert.Equal(t, tc.kind, reimported.Files[0].GetType())
		})
	}
}

func TestReadAnalysisFalseBooleanFlagsIgnored(t *testing.T) {
	buff := bytes.NewBufferString(`
		[1,2,{"progname":"gdu","progver":"development","timestamp":1626806293},
		[{"name":"/home/xxx"},
		{"name":"regular","asize":10,"notreg":false,"hlnkc":false},
		{"name":"link","asize":10,"notreg":true},
		{"name":"hardlink","asize":10,"ino":42,"hlnkc":true}]]
	`)

	dir, err := ReadAnalysis(buff)
	require.NoError(t, err)
	require.Len(t, dir.Files, 3)
	assert.Equal(t, ' ', dir.Files[0].GetFlag())
	assert.Equal(t, '@', dir.Files[1].GetFlag())
	assert.Equal(t, 'H', dir.Files[2].GetFlag())
}

func TestReadAnalysisKeepsLargeInodeIDsDistinct(t *testing.T) {
	// 2^53+3 and 2^53+4 round to the same float64
	input := bytes.NewBufferString(`
		[1,2,{"progname":"gdu"},[
		{"name":"/example","dev":1},
		{"name":"a","asize":1,"dsize":4096,"ino":9007199254740995,"hlnkc":true},
		{"name":"b","asize":1,"dsize":4096,"ino":9007199254740996,"hlnkc":true},
		{"name":"c","asize":1,"dsize":4096,"ino":9007199254740996,"hlnkc":true}
		]]
	`)

	dir, err := ReadAnalysis(input)
	require.NoError(t, err)
	assert.Equal(t, uint64(9007199254740995), dir.Files[0].GetMultiLinkedInode())
	assert.Equal(t, uint64(9007199254740996), dir.Files[1].GetMultiLinkedInode())

	dir.UpdateStats(false)
	// a and b are different inodes; b and c are the same one, counted once
	assert.Equal(t, int64(8192), dir.GetUsage())
}

func TestReadAnalysisRejectsDataAfterTopLevelValue(t *testing.T) {
	_, err := ReadAnalysis(bytes.NewBufferString(`[1,2,{},[{"name":"/x"}]] x`))
	assert.EqualError(t, err, "unexpected data after top level JSON value")
}

func TestReadAnalysisReturnsReadErrorAfterTopLevelValue(t *testing.T) {
	readErr := errors.New("disk on fire")
	input := io.MultiReader(bytes.NewBufferString(`[1,2,{},[{"name":"/x"}]]`), iotest.ErrReader(readErr))

	_, err := ReadAnalysis(input)
	assert.ErrorIs(t, err, readErr)
}

func TestReadAnalysisKeepsLargeSizesExact(t *testing.T) {
	const aboveFloat53 = int64(1<<53 + 1) // 9007199254740993, rounds to 9007199254740992 in float64
	input := bytes.NewBufferString(fmt.Sprintf(`
		[1,2,{"progname":"gdu"},[
		{"name":"/example","dsize":4096,"gdu_asize":%d,"gdu_dsize":%d,"items":%d},
		{"name":"exact","asize":%d,"dsize":%d,"shsize":%d},
		{"name":"maxint64","asize":%d,"dsize":4096},
		{"name":"sci","asize":1e3,"dsize":2.0},
		{"name":"overflow","asize":1e30,"dsize":4096}
		]]
	`, math.MaxInt64, aboveFloat53, aboveFloat53, aboveFloat53, aboveFloat53, aboveFloat53, math.MaxInt64))

	dir, err := ReadAnalysis(input)
	require.NoError(t, err)
	assert.Equal(t, int64(math.MaxInt64), dir.GetSize())
	assert.Equal(t, aboveFloat53, dir.GetUsage())
	assert.Equal(t, aboveFloat53, dir.GetItemCount())

	require.Len(t, dir.Files, 4)
	exact := dir.Files[0].(*File)
	assert.Equal(t, aboveFloat53, exact.GetSize())
	assert.Equal(t, aboveFloat53, exact.GetUsage())
	assert.Equal(t, aboveFloat53, exact.GetSharedUsage())

	maxFile := dir.Files[1].(*File)
	assert.Equal(t, int64(math.MaxInt64), maxFile.GetSize())

	sciFile := dir.Files[2].(*File)
	assert.Equal(t, int64(1000), sciFile.GetSize())
	assert.Equal(t, int64(2), sciFile.GetUsage())

	overflowFile := dir.Files[3].(*File)
	assert.Equal(t, int64(math.MaxInt64), overflowFile.GetSize())
}
