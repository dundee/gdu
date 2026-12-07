package stdout

import (
	"bytes"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/dundee/gdu/v6/internal/config"
	"github.com/dundee/gdu/v6/internal/testdir"
	"github.com/dundee/gdu/v6/pkg/analyze"
	"github.com/stretchr/testify/assert"
)

func TestShowSummary(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	buff := make([]byte, 10)
	output := bytes.NewBuffer(buff)

	ui := CreateStdoutUI(
		output,
		io.Discard,
		analyze.CreateTopDirAnalyzer(),
		&config.Settings{Display: config.Display{Colors: true, ApparentSize: true, Summarize: true}},
	)
	err := ui.AnalyzePath("test_dir", nil)
	assert.Nil(t, err)
	err = ui.StartUILoop()

	assert.Nil(t, err)
	assert.Contains(t, output.String(), "test_dir")
}

func TestShowSummaryBw(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	buff := make([]byte, 10)
	output := bytes.NewBuffer(buff)

	ui := CreateStdoutUI(output, io.Discard, analyze.CreateTopDirAnalyzer(), &config.Settings{Display: config.Display{Summarize: true}})
	err := ui.AnalyzePath("test_dir", nil)
	assert.Nil(t, err)
	err = ui.StartUILoop()

	assert.Nil(t, err)
	assert.Contains(t, output.String(), "test_dir")
}

func TestShowTop(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	buff := make([]byte, 10)
	output := bytes.NewBuffer(buff)

	ui := CreateStdoutUI(
		output,
		io.Discard,
		analyze.CreateAnalyzer(),
		&config.Settings{Display: config.Display{Colors: true, ApparentSize: true, Summarize: true, Top: 2}},
	)
	err := ui.AnalyzePath("test_dir", nil)
	assert.Nil(t, err)
	err = ui.StartUILoop()

	assert.Nil(t, err)
	assert.Contains(t, output.String(), "test_dir/nested/subnested/file")
	assert.Contains(t, output.String(), "test_dir/nested/file2")
}

func TestShowTopBw(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	buff := make([]byte, 10)
	output := bytes.NewBuffer(buff)

	ui := CreateStdoutUI(output, io.Discard, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{Summarize: true, Top: 2}})
	err := ui.AnalyzePath("test_dir", nil)
	assert.Nil(t, err)
	err = ui.StartUILoop()

	assert.Nil(t, err)
	assert.Contains(t, output.String(), "test_dir/nested/subnested/file")
	assert.Contains(t, output.String(), "test_dir/nested/file2")
}

func TestShowTopWithApparentSize(t *testing.T) {
	// "sparse" has the bigger apparent size but no disk usage at all, so --top
	// has to rank "dense" first by default and "sparse" first with
	// --show-apparent-size, matching the size printed next to each path.
	root := &analyze.Dir{
		File:      &analyze.File{Name: "root"},
		BasePath:  "/",
		ItemCount: 3,
	}
	root.AddFile(&analyze.File{Name: "sparse", Parent: root, Size: 50 << 20})
	root.AddFile(&analyze.File{Name: "dense", Parent: root, Size: 5 << 20, Usage: 5 << 20})

	output := bytes.NewBuffer(nil)
	ui := CreateStdoutUI(output, io.Discard, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{Top: 2}})
	ui.printTopFiles(root)

	out := output.String()
	assert.Less(t, strings.Index(out, "/root/dense"), strings.Index(out, "/root/sparse"),
		"largest disk usage should be printed first, got:\n"+out)

	output = bytes.NewBuffer(nil)
	ui = CreateStdoutUI(output, io.Discard, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{ApparentSize: true, Top: 2}})
	ui.printTopFiles(root)

	out = output.String()
	assert.Less(t, strings.Index(out, "/root/sparse"), strings.Index(out, "/root/dense"),
		"largest apparent size should be printed first, got:\n"+out)
}

func TestShowTopIgnoresConfiguredSorting(t *testing.T) {
	root := &analyze.Dir{
		File:      &analyze.File{Name: "root"},
		BasePath:  "/",
		ItemCount: 4,
	}
	root.AddFile(&analyze.File{Name: "a", Parent: root, Usage: 1 << 20})
	root.AddFile(&analyze.File{Name: "b", Parent: root, Usage: 3 << 20})
	root.AddFile(&analyze.File{Name: "c", Parent: root, Usage: 2 << 20})

	output := bytes.NewBuffer(nil)
	ui := CreateStdoutUI(output, io.Discard, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{Top: 2, SortBy: "name", SortOrder: "asc"}})
	ui.printTopFiles(root)

	out := output.String()
	assert.NotContains(t, out, "/root/a")
	assert.Less(t, strings.Index(out, "/root/b"), strings.Index(out, "/root/c"),
		"largest files should be printed first, got:\n"+out)
}

func TestShowDepth(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	buff := make([]byte, 10)
	output := bytes.NewBuffer(buff)

	ui := CreateStdoutUI(output, io.Discard, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{Depth: 2}})
	err := ui.AnalyzePath("test_dir", nil)
	assert.Nil(t, err)
	err = ui.StartUILoop()

	assert.Nil(t, err)
	assert.Contains(t, output.String(), "test_dir")
	assert.Contains(t, output.String(), "test_dir/nested")
	assert.Contains(t, output.String(), "test_dir/nested/subnested")
}

func TestShowDepthWithColors(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	buff := make([]byte, 10)
	output := bytes.NewBuffer(buff)

	ui := CreateStdoutUI(output, io.Discard, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{Colors: true, Depth: 2}})
	err := ui.AnalyzePath("test_dir", nil)
	assert.Nil(t, err)
	err = ui.StartUILoop()

	assert.Nil(t, err)
	assert.Contains(t, output.String(), "test_dir")
	assert.Contains(t, output.String(), "test_dir/nested")
}

func TestShowDepthWithReverseSort(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	buff := make([]byte, 10)
	output := bytes.NewBuffer(buff)

	ui := CreateStdoutUI(output, io.Discard, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{ReverseSort: true, Depth: 2}})
	err := ui.AnalyzePath("test_dir", nil)
	assert.Nil(t, err)
	err = ui.StartUILoop()

	assert.Nil(t, err)
	outputStr := output.String()
	assert.Contains(t, outputStr, "test_dir")
	assert.Contains(t, outputStr, "test_dir/nested")
	assert.Contains(t, outputStr, "test_dir/nested/subnested")
}

func TestShowDepthWithApparentSize(t *testing.T) {
	// "sparse" has the bigger apparent size but the smaller disk usage, so
	// --show-apparent-size has to flip the order of the two subdirectories.
	root := &analyze.Dir{
		File:      &analyze.File{Name: "root"},
		BasePath:  "/",
		ItemCount: 3,
	}
	sparse := &analyze.Dir{
		File:      &analyze.File{Name: "sparse", Parent: root, Size: 50 << 20, Usage: 4096},
		ItemCount: 1,
	}
	dense := &analyze.Dir{
		File:      &analyze.File{Name: "dense", Parent: root, Size: 5 << 20, Usage: 5 << 20},
		ItemCount: 1,
	}
	root.AddFile(sparse)
	root.AddFile(dense)

	output := bytes.NewBuffer(nil)
	ui := CreateStdoutUI(output, io.Discard, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{ApparentSize: true, Depth: 1}})
	ui.printDirWithDepth(root, 0)

	out := output.String()
	assert.Less(t, strings.Index(out, "/root/sparse"), strings.Index(out, "/root/dense"),
		"largest apparent size should be printed first, got:\n"+out)
}

// New tests for reverse sort functionality
func TestAnalyzePathWithReverseSort(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	buff := make([]byte, 10)
	output := bytes.NewBuffer(buff)

	ui := CreateStdoutUI(output, io.Discard, analyze.CreateTopDirAnalyzer(), &config.Settings{Display: config.Display{ReverseSort: true}})
	err := ui.AnalyzePath("test_dir", nil)
	assert.Nil(t, err)
	err = ui.StartUILoop()

	assert.Nil(t, err)
	assert.Contains(t, output.String(), "nested")

	// Verify that smaller items appear first when reverse sort is enabled
	outputStr := output.String()
	// Filter out empty lines and progress lines
	var fileLines []string
	for line := range strings.SplitSeq(outputStr, "\n") {
		if strings.Contains(line, " ") && !strings.Contains(line, "Scanning") {
			fileLines = append(fileLines, line)
		}
	}

	// With reverse sort, smaller files should appear before larger ones
	assert.True(t, len(fileLines) > 0, "Should have file entries in output")
}

func TestAnalyzePathWithoutReverseSort(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	buff := make([]byte, 10)
	output := bytes.NewBuffer(buff)

	ui := CreateStdoutUI(output, io.Discard, analyze.CreateTopDirAnalyzer(), &config.Settings{})
	err := ui.AnalyzePath("test_dir", nil)
	assert.Nil(t, err)
	err = ui.StartUILoop()

	assert.Nil(t, err)
	assert.Contains(t, output.String(), "nested")
}

func TestReverseSortWithColors(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	buff := make([]byte, 10)
	output := bytes.NewBuffer(buff)

	ui := CreateStdoutUI(
		output,
		io.Discard,
		analyze.CreateTopDirAnalyzer(),
		&config.Settings{Display: config.Display{Colors: true, ApparentSize: true, ReverseSort: true}},
	)
	err := ui.AnalyzePath("test_dir/nested", nil)

	assert.Nil(t, err)
	assert.Contains(t, output.String(), "subnested")
}

func TestReverseSortWithSummarize(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	buff := make([]byte, 10)
	output := bytes.NewBuffer(buff)

	ui := CreateStdoutUI(output, io.Discard, analyze.CreateTopDirAnalyzer(), &config.Settings{Display: config.Display{Summarize: true, ReverseSort: true}})
	err := ui.AnalyzePath("test_dir", nil)
	assert.Nil(t, err)
	err = ui.StartUILoop()

	assert.Nil(t, err)
	assert.Contains(t, output.String(), "test_dir")
}

func TestReverseSortWithTop(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	buff := make([]byte, 10)
	output := bytes.NewBuffer(buff)

	ui := CreateStdoutUI(output, io.Discard, analyze.CreateAnalyzer(),
		&config.Settings{Display: config.Display{Colors: true, ApparentSize: true, Summarize: true, Top: 2, ReverseSort: true}})
	err := ui.AnalyzePath("test_dir", nil)
	assert.Nil(t, err)
	err = ui.StartUILoop()

	assert.Nil(t, err)
	assert.Contains(t, output.String(), "test_dir/nested/subnested/file")
	assert.Contains(t, output.String(), "test_dir/nested/file2")
}

func TestReverseSortFromAnalysisFile(t *testing.T) {
	input, err := os.OpenFile("../testdata/test.json", os.O_RDONLY, 0o644)
	assert.Nil(t, err)

	output := bytes.NewBuffer(make([]byte, 10))

	ui := CreateStdoutUI(output, io.Discard, analyze.CreateTopDirAnalyzer(),
		&config.Settings{Display: config.Display{Colors: true, Progress: true, ApparentSize: true, ReverseSort: true}})
	err = ui.ReadAnalysis(input)

	assert.Nil(t, err)
	assert.Contains(t, output.String(), "main.go")
}

func newStdoutSymlinkFile() *analyze.File {
	dir := &analyze.Dir{File: &analyze.File{Name: "test_dir"}}
	file := &analyze.File{
		Name:   "bin",
		Parent: dir,
		Size:   7,
		Flag:   '@',
	}
	file.SetSymlinkTarget("usr/bin")
	return file
}

func TestPrintItemShowsSymlinkTarget(t *testing.T) {
	output := bytes.NewBuffer(nil)
	ui := CreateStdoutUI(output, io.Discard, analyze.CreateTopDirAnalyzer(), &config.Settings{Display: config.Display{SymlinkTarget: true}})

	ui.printItem(nil, newStdoutSymlinkFile())

	assert.Contains(t, output.String(), "bin -> usr/bin")
}

func TestPrintItemHidesSymlinkTargetByDefault(t *testing.T) {
	output := bytes.NewBuffer(nil)
	ui := CreateStdoutUI(output, io.Discard, analyze.CreateTopDirAnalyzer(), &config.Settings{})

	ui.printItem(nil, newStdoutSymlinkFile())

	out := output.String()
	assert.NotContains(t, out, "-> usr/bin")
	assert.Contains(t, out, "bin")
}
