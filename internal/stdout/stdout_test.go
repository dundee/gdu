package stdout

import (
	"bytes"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"testing"
	"time"

	"github.com/dundee/gdu/v6/internal/config"
	"github.com/dundee/gdu/v6/internal/testanalyze"
	"github.com/dundee/gdu/v6/internal/testdev"
	"github.com/dundee/gdu/v6/internal/testdir"
	"github.com/dundee/gdu/v6/internal/timefilter"
	"github.com/dundee/gdu/v6/pkg/analyze"
	"github.com/dundee/gdu/v6/pkg/device"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func init() {
	slog.SetLogLoggerLevel(slog.LevelWarn)
}

func TestMain(m *testing.M) {
	os.Unsetenv("BLOCK_SIZE")
	os.Unsetenv("BLOCKSIZE")
	os.Exit(m.Run())
}

func TestAnalyzePath(t *testing.T) {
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

func TestShowItemCountInNonInteractiveMode(t *testing.T) {
	tmpDir := t.TempDir()

	for dirName, fileCount := range map[string]int{"a": 5, "b": 10, "c": 15} {
		dirPath := filepath.Join(tmpDir, dirName)
		err := os.Mkdir(dirPath, 0o755)
		assert.Nil(t, err)

		for i := range fileCount {
			filePath := filepath.Join(dirPath, "f"+string(rune('a'+i)))
			err = os.WriteFile(filePath, []byte("x"), 0o644)
			assert.Nil(t, err)
		}
	}

	output := bytes.NewBuffer(make([]byte, 10))
	ui := CreateStdoutUI(output, io.Discard, analyze.CreateTopDirAnalyzer(), &config.Settings{})
	ui.showItemCnt = true

	err := ui.AnalyzePath(tmpDir, nil)
	assert.Nil(t, err)

	out := output.String()
	assert.Regexp(t, regexp.MustCompile(`(?m)\s+5\s+/a$`), out)
	assert.Regexp(t, regexp.MustCompile(`(?m)\s+10\s+/b$`), out)
	assert.Regexp(t, regexp.MustCompile(`(?m)\s+15\s+/c$`), out)
}

func TestShowItemCountIsTheSameForEveryAnalyzer(t *testing.T) {
	tmpDir := t.TempDir()
	assert.Nil(t, os.MkdirAll(filepath.Join(tmpDir, "a", "sub"), 0o755))
	assert.Nil(t, os.WriteFile(filepath.Join(tmpDir, "a", "f"), []byte("x"), 0o644))
	assert.Nil(t, os.WriteFile(filepath.Join(tmpDir, "a", "sub", "f"), []byte("x"), 0o644))
	assert.Nil(t, os.Mkdir(filepath.Join(tmpDir, "empty"), 0o755))

	analyzers := map[string]func() analyze.Analyzer{
		"top dir":    func() analyze.Analyzer { return analyze.CreateTopDirAnalyzer() },
		"parallel":   func() analyze.Analyzer { return analyze.CreateAnalyzer() },
		"sequential": func() analyze.Analyzer { return analyze.CreateSeqAnalyzer() },
	}
	for name, createAnalyzer := range analyzers {
		t.Run(name, func(t *testing.T) {
			output := bytes.NewBuffer(make([]byte, 10))
			ui := CreateStdoutUI(output, io.Discard, analyze.CreateTopDirAnalyzer(), &config.Settings{})
			ui.Analyzer = (createAnalyzer())
			ui.showItemCnt = true

			err := ui.AnalyzePath(tmpDir, nil)
			assert.Nil(t, err)

			out := output.String()
			assert.Regexp(t, regexp.MustCompile(`(?m)\s+3\s+/a$`), out)
			assert.Regexp(t, regexp.MustCompile(`(?m)\s+0\s+/empty$`), out)
		})
	}
}

func TestShowItemCountInNonInteractiveModeWithColorsAndFile(t *testing.T) {
	tmpDir := t.TempDir()
	filePath := filepath.Join(tmpDir, "single")
	err := os.WriteFile(filePath, []byte("x"), 0o644)
	assert.Nil(t, err)

	output := bytes.NewBuffer(make([]byte, 10))
	ui := CreateStdoutUI(output, io.Discard, analyze.CreateTopDirAnalyzer(), &config.Settings{Display: config.Display{Colors: true}})
	ui.showItemCnt = true

	err = ui.AnalyzePath(tmpDir, nil)
	assert.Nil(t, err)

	out := output.String()
	assert.Regexp(t, regexp.MustCompile(`(?m)\s+1\s+single$`), out)
}

func TestShowSummaryApparentSizeForFilePath(t *testing.T) {
	tmpDir := t.TempDir()
	filePath := filepath.Join(tmpDir, "small.txt")
	err := os.WriteFile(filePath, []byte("hello"), 0o644)
	assert.Nil(t, err)

	output := bytes.NewBuffer(make([]byte, 10))

	// showApparentSize=true, summarize=true
	ui := CreateStdoutUI(output, io.Discard, analyze.CreateTopDirAnalyzer(), &config.Settings{Display: config.Display{ApparentSize: true, Summarize: true}})
	err = ui.AnalyzePath(filePath, nil)
	assert.Nil(t, err)

	out := output.String()
	// With apparent size, a 5-byte file should show "5 B", not "4.0 KiB"
	assert.Contains(t, out, "5 B")
	assert.Contains(t, out, "small.txt")
}

func TestAnalyzeDirectFileWithTimeFilter(t *testing.T) {
	cutoff := time.Date(2025, time.January, 1, 0, 0, 0, 0, time.UTC)
	filter, err := timefilter.NewTimeFilter("2025-01-01", "", "", "", cutoff, time.UTC)
	require.NoError(t, err)
	settings := &config.Settings{Scan: config.Scan{TimeFilter: filter, TimeLocation: time.UTC}}

	for _, tc := range []struct {
		name     string
		mtime    time.Time
		included bool
	}{
		{name: "excluded", mtime: cutoff.AddDate(-1, 0, 0)},
		{name: "included", mtime: cutoff.AddDate(1, 0, 0), included: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "small.txt")
			require.NoError(t, os.WriteFile(path, []byte("hello"), 0o644))
			require.NoError(t, os.Chtimes(path, tc.mtime, tc.mtime))

			var output bytes.Buffer
			ui := CreateStdoutUI(&output, io.Discard, analyze.CreateTopDirAnalyzer(), settings)
			require.NoError(t, ui.AnalyzePath(path, nil))
			require.NoError(t, ui.StartUILoop())

			if tc.included {
				assert.Contains(t, output.String(), "small.txt")
			} else {
				assert.Empty(t, output.String())
			}
		})
	}
}

// A file given as the path is measured as a scan measures files, so
// --exclusive-size applies to it too.
func TestFilePathIsMeasuredWithExclusiveSize(t *testing.T) {
	filePath := filepath.Join(t.TempDir(), "small.txt")
	assert.Nil(t, os.WriteFile(filePath, []byte("hello"), 0o644))
	measure := measureSharedUsage
	t.Cleanup(func() { measureSharedUsage = measure })
	measureSharedUsage = func(string, os.FileInfo, int64) (exclusive, shared int64) { return 12345, 0 }

	for _, exclusive := range []bool{false, true} {
		output := bytes.NewBuffer(make([]byte, 10))
		// summarize=true, noPrefix=true
		ui := CreateStdoutUI(output, io.Discard, analyze.CreateTopDirAnalyzer(),
			&config.Settings{Display: config.Display{Summarize: true, NoPrefix: true}, Scan: config.Scan{ExclusiveSize: exclusive}})
		assert.Nil(t, ui.AnalyzePath(filePath, nil))

		if exclusive {
			assert.Contains(t, output.String(), "12345")
		} else {
			assert.NotContains(t, output.String(), "12345")
		}
	}
}

func TestShowSummaryDiskUsageForFilePath(t *testing.T) {
	tmpDir := t.TempDir()
	filePath := filepath.Join(tmpDir, "small.txt")
	err := os.WriteFile(filePath, []byte("hello"), 0o644)
	assert.Nil(t, err)

	output := bytes.NewBuffer(make([]byte, 10))

	// showApparentSize=false, summarize=true
	ui := CreateStdoutUI(output, io.Discard, analyze.CreateTopDirAnalyzer(), &config.Settings{Display: config.Display{Summarize: true}})
	err = ui.AnalyzePath(filePath, nil)
	assert.Nil(t, err)

	out := output.String()
	// Without apparent size, should show disk usage (>= 5 bytes, typically 4 KiB)
	assert.Contains(t, out, "small.txt")
	assert.NotContains(t, out, "5 B")
}

func TestAnalyzeSubdir(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	buff := make([]byte, 10)
	output := bytes.NewBuffer(buff)

	ui := CreateStdoutUI(output, io.Discard, analyze.CreateTopDirAnalyzer(), &config.Settings{})
	err := ui.AnalyzePath("test_dir/nested", nil)
	assert.Nil(t, err)
	err = ui.StartUILoop()

	assert.Nil(t, err)
	assert.Contains(t, output.String(), "file2")
}

func TestAnalyzePathWithTypeFiltering(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	buff := make([]byte, 10)
	output := bytes.NewBuffer(buff)

	ui := CreateStdoutUI(output, io.Discard, analyze.CreateTopDirAnalyzer(), &config.Settings{Scan: config.Scan{IncludeTypes: []string{"go"}}})
	err := ui.AnalyzePath("test_dir", nil)
	assert.Nil(t, err)
	err = ui.StartUILoop()

	assert.Nil(t, err)
	assert.Contains(t, output.String(), "nested")
}

func TestAnalyzePathWithColors(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	buff := make([]byte, 10)
	output := bytes.NewBuffer(buff)

	ui := CreateStdoutUI(output, io.Discard, analyze.CreateTopDirAnalyzer(),
		&config.Settings{Display: config.Display{Colors: true, ApparentSize: true}, Scan: config.Scan{ExcludeTypes: []string{"go"}}})
	err := ui.AnalyzePath("test_dir/nested", nil)

	assert.Nil(t, err)
	assert.Contains(t, output.String(), "subnested")
}

func TestAnalyzePathWoUnicode(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	buff := make([]byte, 10)
	output := bytes.NewBuffer(buff)

	ui := CreateStdoutUI(
		output,
		io.Discard,
		analyze.CreateTopDirAnalyzer(),
		&config.Settings{Display: config.Display{Progress: true, ApparentSize: true, NoUnicode: true}},
	)
	err := ui.AnalyzePath("test_dir/nested", nil)

	assert.Nil(t, err)
	assert.Contains(t, output.String(), "subnested")
}

func TestItemRows(t *testing.T) {
	output := bytes.NewBuffer(make([]byte, 10))

	ui := CreateStdoutUI(output, io.Discard, analyze.CreateTopDirAnalyzer(), &config.Settings{Display: config.Display{Progress: true}})
	ui.Analyzer = &testanalyze.MockedAnalyzer{}
	err := ui.AnalyzePath("test_dir", nil)

	assert.Nil(t, err)
	assert.Contains(t, output.String(), "B")
}

func TestAnalyzePathWithProgress(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	output := bytes.NewBuffer(make([]byte, 10))

	ui := CreateStdoutUI(output, io.Discard, analyze.CreateTopDirAnalyzer(), &config.Settings{Display: config.Display{Progress: true, ApparentSize: true}})
	err := ui.AnalyzePath("test_dir", nil)

	assert.Nil(t, err)
	assert.Contains(t, output.String(), "nested")
}

func TestShowDevices(t *testing.T) {
	output := bytes.NewBuffer(make([]byte, 10))

	ui := CreateStdoutUI(output, io.Discard, analyze.CreateTopDirAnalyzer(), &config.Settings{Display: config.Display{Progress: true}})
	err := ui.ListDevices(getDevicesInfoMock())

	assert.Nil(t, err)
	assert.Contains(t, output.String(), "Device")
	assert.Contains(t, output.String(), "xxx")
}

func TestShowDevicesUsagePercent(t *testing.T) {
	var output bytes.Buffer
	getter := testdev.DevicesInfoGetterMock{
		Devices: []*device.Device{
			{Name: "/dev/zero", Size: 0, Free: 0, MountPoint: "/zero"},
			{Name: "/dev/disk1", Size: 4096, Free: 1024, MountPoint: "/mnt"},
		},
	}

	ui := CreateStdoutUI(&output, io.Discard, analyze.CreateTopDirAnalyzer(), &config.Settings{})
	assert.NoError(t, ui.ListDevices(getter))
	assert.Contains(t, output.String(), "0%")
	assert.Contains(t, output.String(), "75%")
}

func TestShowDevicesWithColor(t *testing.T) {
	output := bytes.NewBuffer(make([]byte, 10))

	ui := CreateStdoutUI(
		output,
		io.Discard,
		analyze.CreateTopDirAnalyzer(),
		&config.Settings{Display: config.Display{Colors: true, Progress: true, ApparentSize: true}},
	)
	err := ui.ListDevices(getDevicesInfoMock())

	assert.Nil(t, err)
	assert.Contains(t, output.String(), "Device")
	assert.Contains(t, output.String(), "xxx")
}

// func printBuffer(buff *bytes.Buffer) {
// 	for i, x := range buff.String() {
// 		println(i, string(x))
// 	}
// }

func getDevicesInfoMock() device.DevicesInfoGetter {
	item := &device.Device{
		Name: "xxx",
	}

	mock := testdev.DevicesInfoGetterMock{}
	mock.Devices = []*device.Device{item}
	return mock
}

func TestDefaultAnalyzerIsTopDir(t *testing.T) {
	output := bytes.NewBuffer(make([]byte, 10))
	ui := CreateStdoutUI(output, io.Discard, analyze.CreateTopDirAnalyzer(), &config.Settings{})

	_, ok := ui.Analyzer.(*analyze.TopDirAnalyzer)
	assert.True(t, ok, "default analyzer should be TopDirAnalyzer")
}

func TestAnalyzerWithTopIsParallel(t *testing.T) {
	output := bytes.NewBuffer(make([]byte, 10))
	ui := CreateStdoutUI(output, io.Discard, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{Top: 5}})

	_, ok := ui.Analyzer.(*analyze.ParallelAnalyzer)
	assert.True(t, ok, "analyzer with top > 0 should be ParallelAnalyzer")
}

func TestAnalyzerWithDepthIsParallel(t *testing.T) {
	output := bytes.NewBuffer(make([]byte, 10))
	ui := CreateStdoutUI(output, io.Discard, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{Depth: 3}})

	_, ok := ui.Analyzer.(*analyze.ParallelAnalyzer)
	assert.True(t, ok, "analyzer with depth > 0 should be ParallelAnalyzer")
}

func TestAnalyzePathWithTopDirAnalyzer(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	output := bytes.NewBuffer(make([]byte, 10))
	ui := CreateStdoutUI(output, io.Discard, analyze.CreateTopDirAnalyzer(), &config.Settings{})
	err := ui.AnalyzePath("test_dir", nil)
	assert.Nil(t, err)
	err = ui.StartUILoop()
	assert.Nil(t, err)
	assert.Contains(t, output.String(), "nested")
}
