package report

import (
	"archive/tar"
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/dundee/gdu/v6/internal/config"
	"github.com/dundee/gdu/v6/internal/testdir"
	"github.com/dundee/gdu/v6/pkg/analyze"
	"github.com/dundee/gdu/v6/pkg/fs"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAnalyzePathWithTop(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	output := bytes.NewBuffer(make([]byte, 10))
	reportOutput := bytes.NewBuffer(make([]byte, 10))

	ui := CreateExportUI(output, reportOutput, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{Top: 2}})
	err := ui.AnalyzePath("test_dir", nil)
	assert.Nil(t, err)
	err = ui.StartUILoop()

	assert.Nil(t, err)
	assert.Contains(t, reportOutput.String(), `"name":"file"`)
	assert.Contains(t, reportOutput.String(), `"name":"file2"`)
	assert.Contains(t, reportOutput.String(), `"name":"nested"`)
	assert.Contains(t, reportOutput.String(), `"name":"subnested"`)
}

func TestAnalyzePathWithTopAndTypeFilter(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	output := bytes.NewBuffer(make([]byte, 10))
	reportOutput := bytes.NewBuffer(make([]byte, 10))

	ui := CreateExportUI(output, reportOutput, analyze.CreateAnalyzer(),
		&config.Settings{Display: config.Display{Top: 10}, Scan: config.Scan{IncludeTypes: []string{"none"}}})
	err := ui.AnalyzePath("test_dir", nil)
	assert.Nil(t, err)
	err = ui.StartUILoop()

	assert.Nil(t, err)
	assert.NotContains(t, reportOutput.String(), `"name":"file"`)
	assert.NotContains(t, reportOutput.String(), `"name":"file2"`)
}

// createTestArchive writes archive.tar with a single file inside.txt into dir.
func createTestArchive(t *testing.T, dir string) {
	t.Helper()

	archive, err := os.Create(filepath.Join(dir, "archive.tar"))
	assert.Nil(t, err)
	tw := tar.NewWriter(archive)
	assert.Nil(t, tw.WriteHeader(&tar.Header{
		Typeflag: tar.TypeReg, Name: "inside.txt", Size: 11, Mode: 0o644,
	}))
	_, err = tw.Write([]byte("hello world"))
	assert.Nil(t, err)
	assert.Nil(t, tw.Close())
	assert.Nil(t, archive.Close())
}

func TestAnalyzePathWithTopAndArchiveBrowsing(t *testing.T) {
	dir := t.TempDir()
	createTestArchive(t, dir)

	var output, reportOutput bytes.Buffer

	ui := CreateExportUI(&output, &reportOutput, analyze.CreateAnalyzer(),
		&config.Settings{Display: config.Display{Top: 5}, Scan: config.Scan{ArchiveBrowsing: true}})

	// Files inside an archive are not *analyze.File, so collecting the top
	// items used to panic instead of exporting them.
	var err error
	assert.NotPanics(t, func() {
		err = ui.AnalyzePath(dir, nil)
	})
	assert.Nil(t, err)
	assert.Contains(t, reportOutput.String(), `"name":"inside.txt"`)
}

func TestAnalyzePathWithDepthAndArchiveBrowsing(t *testing.T) {
	dir := t.TempDir()
	createTestArchive(t, dir)

	var output, reportOutput bytes.Buffer

	ui := CreateExportUI(&output, &reportOutput, analyze.CreateAnalyzer(),
		&config.Settings{Display: config.Display{Depth: 2}, Scan: config.Scan{ArchiveBrowsing: true}})

	var err error
	assert.NotPanics(t, func() {
		err = ui.AnalyzePath(dir, nil)
	})
	assert.Nil(t, err)
	assert.Contains(t, reportOutput.String(), `"name":"archive.tar"`)
	assert.Contains(t, reportOutput.String(), `"name":"inside.txt"`)
}

func TestAnalyzePathWithDepthCutsInsideArchive(t *testing.T) {
	dir := t.TempDir()
	createTestArchive(t, dir)

	var output, reportOutput bytes.Buffer

	ui := CreateExportUI(&output, &reportOutput, analyze.CreateAnalyzer(),
		&config.Settings{Display: config.Display{Depth: 1}, Scan: config.Scan{ArchiveBrowsing: true}})
	assert.Nil(t, ui.AnalyzePath(dir, nil))

	assert.Contains(t, reportOutput.String(), `"name":"archive.tar"`)
	assert.NotContains(t, reportOutput.String(), `"name":"inside.txt"`)
}

func TestAnalyzePathWithDepth(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	var output bytes.Buffer
	var reportOutput bytes.Buffer

	ui := CreateExportUI(&output, &reportOutput, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{Depth: 2}})
	err := ui.AnalyzePath("test_dir", nil)
	assert.Nil(t, err)
	err = ui.StartUILoop()

	assert.Nil(t, err)
	assert.Contains(t, reportOutput.String(), `"name":"nested"`)
	assert.Contains(t, reportOutput.String(), `"name":"file2"`)
	assert.Contains(t, reportOutput.String(), `"name":"subnested"`)
}

func TestAnalyzePathWithDepthOne(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	var output bytes.Buffer
	var reportOutput bytes.Buffer

	ui := CreateExportUI(&output, &reportOutput, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{Depth: 1}})
	err := ui.AnalyzePath("test_dir", nil)
	assert.Nil(t, err)
	err = ui.StartUILoop()

	assert.Nil(t, err)
	assert.Contains(t, reportOutput.String(), `"name":"nested"`)
	assert.NotContains(t, reportOutput.String(), `"name":"file2"`)
	assert.NotContains(t, reportOutput.String(), `"name":"subnested"`)
	assert.NotContains(t, reportOutput.String(), `"name":"file"`)

	readDir, err := analyze.ReadAnalysis(bytes.NewReader(reportOutput.Bytes()))
	assert.Nil(t, err)
	assert.Equal(t, "test_dir", readDir.GetName())

	var nested fs.Item
	for f := range readDir.GetFiles(fs.SortByName, fs.SortAsc) {
		if f.GetName() == "nested" {
			nested = f
		}
	}
	assert.NotNil(t, nested)
	assert.True(t, nested.IsDir())
}

func TestAnalyzePathWithSummarize(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	var output bytes.Buffer
	var reportOutput bytes.Buffer

	ui := CreateExportUI(&output, &reportOutput, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{Summarize: true}})
	err := ui.AnalyzePath("test_dir", nil)
	assert.Nil(t, err)
	err = ui.StartUILoop()

	assert.Nil(t, err)
	assert.Contains(t, reportOutput.String(), `"name":"test_dir"`)
	assert.NotContains(t, reportOutput.String(), `"name":"nested"`)
	assert.NotContains(t, reportOutput.String(), `"name":"file"`)
}

func TestAnalyzePathWithTopRoundTrip(t *testing.T) {
	root := t.TempDir()
	for path, size := range map[string]int{
		filepath.Join("nested", "a", "same"):  8 * 1024,
		filepath.Join("nested", "b", "same"):  9 * 1024,
		filepath.Join("nested", "b", "small"): 1,
		filepath.Join("omitted", "small"):     2,
	} {
		path = filepath.Join(root, path)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, make([]byte, size), 0o600))
	}

	var output, reportOutput bytes.Buffer
	ui := CreateExportUI(&output, &reportOutput, analyze.CreateAnalyzer(),
		&config.Settings{Display: config.Display{Top: 2}})
	require.NoError(t, ui.AnalyzePath(root, nil))
	assert.NotContains(t, reportOutput.String(), `"name":"omitted"`)

	readDir, err := analyze.ReadAnalysis(&reportOutput)
	require.NoError(t, err)
	assert.Equal(t, root, readDir.GetPath())
	assert.EqualValues(t, 17*1024, readDir.GetSize())

	files := analyze.CollectTopFiles(readDir, 10, fs.SortByApparentSize)
	require.Len(t, files, 2)
	assert.Equal(t, filepath.Join(root, "nested", "b", "same"), files[0].GetPath())
	assert.Equal(t, filepath.Join(root, "nested", "a", "same"), files[1].GetPath())
}

func TestAnalyzePathWithTopLargerThanFileCount(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	var output bytes.Buffer
	var reportOutput bytes.Buffer

	ui := CreateExportUI(&output, &reportOutput, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{Top: 100}})
	err := ui.AnalyzePath("test_dir", nil)
	assert.Nil(t, err)
	err = ui.StartUILoop()

	assert.Nil(t, err)
	assert.Contains(t, reportOutput.String(), `"name":"file"`)
	assert.Contains(t, reportOutput.String(), `"name":"file2"`)
}

func TestAnalyzePathWithDepthLargerThanTreeDepth(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	var output bytes.Buffer
	var reportOutput bytes.Buffer

	ui := CreateExportUI(&output, &reportOutput, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{Depth: 100}})
	err := ui.AnalyzePath("test_dir", nil)
	assert.Nil(t, err)
	err = ui.StartUILoop()

	assert.Nil(t, err)
	assert.Contains(t, reportOutput.String(), `"name":"nested"`)
	assert.Contains(t, reportOutput.String(), `"name":"subnested"`)
	assert.Contains(t, reportOutput.String(), `"name":"file"`)
}

func TestAnalyzePathWithSummarizeAndTop(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	var output bytes.Buffer
	var reportOutput bytes.Buffer

	ui := CreateExportUI(&output, &reportOutput, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{Top: 2, Summarize: true}})
	err := ui.AnalyzePath("test_dir", nil)
	assert.Nil(t, err)
	err = ui.StartUILoop()

	assert.Nil(t, err)
	assert.Contains(t, reportOutput.String(), `"name":"test_dir"`)
	assert.NotContains(t, reportOutput.String(), `"name":"file"`)
	assert.NotContains(t, reportOutput.String(), `"name":"nested"`)
}

func TestAnalyzePathWithSummarizeAndDepth(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	var output bytes.Buffer
	var reportOutput bytes.Buffer

	ui := CreateExportUI(&output, &reportOutput, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{Depth: 1, Summarize: true}})
	err := ui.AnalyzePath("test_dir", nil)
	assert.Nil(t, err)
	err = ui.StartUILoop()

	assert.Nil(t, err)
	assert.Contains(t, reportOutput.String(), `"name":"test_dir"`)
	assert.NotContains(t, reportOutput.String(), `"name":"nested"`)
	assert.NotContains(t, reportOutput.String(), `"name":"file"`)
}

// The depth limit applies to directories; a file is exported as it is.
func TestExportWithDepthKeepsAFile(t *testing.T) {
	var output bytes.Buffer
	var reportOutput bytes.Buffer

	ui := CreateExportUI(&output, &reportOutput, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{Depth: 1}})
	err := ui.exportDir(&analyze.File{Name: "file", Size: 5})

	assert.NoError(t, err)
	assert.Contains(t, reportOutput.String(), `"name":"file","asize":5`)
}

func TestAnalyzePathWithDepthZeroIsIgnored(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	var output bytes.Buffer
	var reportOutput bytes.Buffer

	ui := CreateExportUI(&output, &reportOutput, analyze.CreateAnalyzer(), &config.Settings{})
	err := ui.AnalyzePath("test_dir", nil)
	assert.Nil(t, err)
	err = ui.StartUILoop()

	assert.Nil(t, err)
	assert.Contains(t, reportOutput.String(), `"name":"nested"`)
	assert.Contains(t, reportOutput.String(), `"name":"subnested"`)
	assert.Contains(t, reportOutput.String(), `"name":"file"`)
}

func TestFilteredExportPreservesDirOwnUsage(t *testing.T) {
	makeTree := func() *analyze.Dir {
		root := &analyze.Dir{
			File:      &analyze.File{Name: "root", Flag: ' '},
			BasePath:  "/tmp",
			ItemCount: 1,
			OwnUsage:  4096,
		}
		nested := &analyze.Dir{
			File:      &analyze.File{Name: "nested", Flag: ' ', Parent: root},
			ItemCount: 1,
			OwnUsage:  4096,
		}
		deep := &analyze.File{Name: "deep.bin", Flag: ' ', Size: 1000, Usage: 8192, Parent: nested}
		nested.AddFile(deep)
		topFile := &analyze.File{Name: "top.bin", Flag: ' ', Size: 500, Usage: 4096, Parent: root}
		root.AddFile(nested)
		root.AddFile(topFile)
		root.UpdateStats(false)
		return root
	}

	t.Run("depth", func(t *testing.T) {
		tree := makeTree()
		var output, reportOutput bytes.Buffer
		ui := CreateExportUI(&output, &reportOutput, analyze.CreateAnalyzer(),
			&config.Settings{Display: config.Display{Depth: 1}})
		require.NoError(t, ui.exportDir(tree))

		readDir, err := analyze.ReadAnalysis(bytes.NewReader(reportOutput.Bytes()))
		require.NoError(t, err)
		readDir.UpdateStats(false)
		assert.Equal(t, int64(4096), readDir.OwnUsage)
		assert.Equal(t, tree.GetUsage(), readDir.GetUsage())
	})

	t.Run("summarize", func(t *testing.T) {
		tree := makeTree()
		var output, reportOutput bytes.Buffer
		ui := CreateExportUI(&output, &reportOutput, analyze.CreateAnalyzer(),
			&config.Settings{Display: config.Display{Summarize: true}})
		require.NoError(t, ui.exportDir(tree))

		readDir, err := analyze.ReadAnalysis(bytes.NewReader(reportOutput.Bytes()))
		require.NoError(t, err)
		assert.Equal(t, int64(4096), readDir.OwnUsage)
		assert.Equal(t, tree.GetUsage(), readDir.GetUsage())
	})

	t.Run("top", func(t *testing.T) {
		tree := makeTree()
		var output, reportOutput bytes.Buffer
		ui := CreateExportUI(&output, &reportOutput, analyze.CreateAnalyzer(),
			&config.Settings{Display: config.Display{Top: 1}})
		require.NoError(t, ui.exportDir(tree))

		readDir, err := analyze.ReadAnalysis(bytes.NewReader(reportOutput.Bytes()))
		require.NoError(t, err)
		readDir.UpdateStats(false)
		assert.Equal(t, int64(4096), readDir.OwnUsage)
		// root (4096) + nested (4096) + deep.bin (8192)
		assert.Equal(t, int64(16384), readDir.GetUsage())
	})
}
