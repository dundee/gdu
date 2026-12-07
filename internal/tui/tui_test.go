package tui

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/dundee/gdu/v6/internal/config"
	"github.com/dundee/gdu/v6/internal/session"
	"github.com/dundee/gdu/v6/internal/testanalyze"
	"github.com/dundee/gdu/v6/internal/testapp"
	"github.com/dundee/gdu/v6/internal/testdev"
	"github.com/dundee/gdu/v6/internal/timefilter"
	"github.com/dundee/gdu/v6/pkg/analyze"
	"github.com/dundee/gdu/v6/pkg/device"
	"github.com/dundee/gdu/v6/pkg/fs"
	"github.com/gdamore/tcell/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func init() {
	slog.SetLogLoggerLevel(slog.LevelWarn)
}

func TestFooter(t *testing.T) {
	app, simScreen := testapp.CreateTestAppWithSimScreen(15, 15)
	defer simScreen.Fini()

	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{ApparentSize: true}})

	dir := &analyze.Dir{
		File: &analyze.File{
			Name:  "xxx",
			Size:  5,
			Usage: 4096,
		},
		BasePath:  ".",
		ItemCount: 2,
	}

	file := &analyze.File{
		Name:   "yyy",
		Size:   2,
		Usage:  4096,
		Parent: dir,
	}
	dir.Files = fs.Files{file}

	ui.currentDir = dir
	ui.showDir()
	ui.pages.HidePage("progress")

	ui.footerLabel.Draw(simScreen)
	simScreen.Show()

	b, _, _ := simScreen.GetContents()

	// printScreen(simScreen)

	text := []byte(" Total disk    usage: 4.0 KiB Apparent size: 2 B Items: 1")
	for i, r := range b {
		if i >= len(text) {
			break
		}
		assert.Equal(t, string(text[i]), string(r.Bytes[0]), fmt.Sprintf("Index: %d", i))
	}
}

func TestProgressObserverShowsCancellationHint(t *testing.T) {
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(false)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{})
	ui.progress = ui.header

	ui.progressObserver(0, false)(session.Progress{Root: 1, Roots: 1})

	draws := app.GetUpdateDraws()
	require.Len(t, draws, 1)
	draws[0]()
	assert.Contains(t, ui.progress.GetText(false), "Press Esc or Ctrl+C to stop scanning and keep results")
}

func TestStopScanHint(t *testing.T) {
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(false)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{})

	assert.Equal(t, "Press Esc or Ctrl+C to stop scanning and keep results", ui.stopScanHint())

	// Ctrl+C quits, so it must not be advertised as the way to keep results
	ui.ctrlCQuits = true
	assert.Equal(t, "Press Esc to stop scanning and keep results", ui.stopScanHint())
}

func TestDeviceSelectedSetsCurrentDeviceSize(t *testing.T) {
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(false)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(),
		&config.Settings{Display: config.Display{Colors: true, ApparentSize: true, RelativeSize: true}})
	ui.Analyzer = &testanalyze.MockedAnalyzer{}
	ui.done = make(chan struct{})
	err := ui.ListDevices(getDevicesInfoMock())
	assert.Nil(t, err)

	ui.deviceItemSelected(1, 0)

	// currentDeviceSize must be set to the selected device's Size before analysis starts.
	assert.Equal(t, int64(1e12), ui.currentDeviceSize)

	<-ui.done
	for _, f := range ui.app.(*testapp.MockedApp).GetUpdateDraws() {
		f()
	}
}

func TestHelp(t *testing.T) {
	app, simScreen := testapp.CreateTestAppWithSimScreen(50, 50)
	defer simScreen.Fini()

	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{Colors: true, ApparentSize: true}})
	ui.showHelp()

	assert.True(t, ui.pages.HasPage("help"))

	ui.help.Draw(simScreen)
	simScreen.Show()

	assert.Contains(t, screenText(simScreen), "directory")
}

func TestHelpBw(t *testing.T) {
	app, simScreen := testapp.CreateTestAppWithSimScreen(50, 50)
	defer simScreen.Fini()

	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{ApparentSize: true}})
	ui.showHelp()
	ui.help.Draw(simScreen)
	simScreen.Show()

	assert.Contains(t, screenText(simScreen), "directory")
}

func TestHelpShowsScanKeys(t *testing.T) {
	app, simScreen := testapp.CreateTestAppWithSimScreen(50, 50)
	defer simScreen.Fini()

	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{ApparentSize: true}})

	text := ui.formatHelpTextFor()
	assert.Contains(t, text, "Preview results found so far")
	assert.Contains(t, text, "Stop scanning and keep results")
}

func TestAppRun(t *testing.T) {
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(false)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{ApparentSize: true}})

	err := ui.StartUILoop()

	assert.Nil(t, err)
}

func TestUILoopReturnsWithPendingSignal(t *testing.T) {
	simScreen := testapp.CreateSimScreen()
	assert.NoError(t, simScreen.Init())
	defer simScreen.Fini()
	screen := &failOnceSignalScreen{
		Screen:    simScreen,
		attempted: make(chan struct{}),
		fail:      true,
	}
	app := &signalLifecycleApp{
		MockedApp:       testapp.CreateMockedApp(false),
		signalAttempted: screen.attempted,
	}
	ui := CreateUI(app, screen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{ApparentSize: true}})
	signals := make(chan os.Signal, 1)
	signals <- os.Interrupt

	result := make(chan error, 1)
	go func() {
		result <- ui.runUILoop(signals)
	}()

	select {
	case err := <-result:
		assert.NoError(t, err)
	case <-time.After(time.Second):
		t.Fatal("UI loop did not stop its signal listener")
	}
}

func TestAppRunWithErr(t *testing.T) {
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(true)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{ApparentSize: true}})

	err := ui.StartUILoop()

	assert.Equal(t, "Fail", err.Error())
}

func TestBeforeDraw(t *testing.T) {
	screen := tcell.NewSimulationScreen("UTF-8")
	err := screen.Init()

	assert.Nil(t, err)

	app := testapp.CreateMockedApp(true)
	ui := CreateUI(app, screen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{ApparentSize: true}})

	for _, f := range ui.app.(*testapp.MockedApp).BeforeDraws {
		assert.False(t, f(screen))
	}
}

func TestIgnorePaths(t *testing.T) {
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(true)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(),
		&config.Settings{Display: config.Display{ApparentSize: true}, Scan: config.Scan{IgnoreDirs: []string{"/aaa", "/bbb"}}})

	assert.True(t, ui.ShouldDirBeIgnored("aaa", "/aaa"))
	assert.True(t, ui.ShouldDirBeIgnored("bbb", "/bbb"))
	assert.False(t, ui.ShouldDirBeIgnored("ccc", "/ccc"))
}

func TestShowErr(t *testing.T) {
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(true)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{Colors: true, ApparentSize: true}})

	ui.showErr("Something went wrong", errors.New("error"))

	assert.True(t, ui.pages.HasPage("error"))
}

func TestShowErrBW(t *testing.T) {
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(true)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{ApparentSize: true}})

	ui.showErr("Something went wrong", errors.New("error"))

	assert.True(t, ui.pages.HasPage("error"))
}

func TestSetStyles(t *testing.T) {
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(true)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{
		Display: config.Display{ApparentSize: true},
		TUI: config.TUI{Style: config.Style{
			SelectedRowBackground: "red",
			SelectedRowText:       "red",
			MarkedText:            "red",
			MarkedBackground:      "red",
			FooterText:            "red",
			FooterBackground:      "red",
			FooterNumber:          "red",
			HeaderText:            "red",
			HeaderBackground:      "red",
			HeaderHidden:          true,
			ResultRowDirectory:    "red",
			ResultRowNumber:       "red",
			CurrentItemNameMaxLen: 5,
		}},
	})

	assert.Equal(t, tcell.ColorRed, ui.selectedBackgroundColor)
	assert.Equal(t, tcell.ColorRed, ui.selectedTextColor)
	assert.Equal(t, tcell.ColorRed, ui.markedTextColor)
	assert.Equal(t, tcell.ColorRed, ui.markedBackgroundColor)
	assert.Equal(t, "red", ui.footerTextColor)
	assert.Equal(t, "red", ui.footerBackgroundColor)
	assert.Equal(t, "red", ui.footerNumberColor)
	assert.Equal(t, "red", ui.headerTextColor)
	assert.Equal(t, "red", ui.headerBackgroundColor)
	assert.True(t, ui.headerHidden)
	assert.Equal(t, "red", ui.resultRow.DirectoryColor)
	assert.Equal(t, "red", ui.resultRow.NumberColor)
	assert.Equal(t, 5, ui.currentItemNameMaxLen)
}

// screenText returns the rendered contents of the simulated screen as a single
// string, with one line per screen row.
func screenText(simScreen tcell.SimulationScreen) string {
	b, width, _ := simScreen.GetContents()

	var sb strings.Builder
	for i, cell := range b {
		if i > 0 && i%width == 0 {
			sb.WriteByte('\n')
		}
		sb.Write(cell.Bytes)
	}
	return sb.String()
}

// nolint: unused // Why: for debugging
func printScreen(simScreen tcell.SimulationScreen) {
	b, _, _ := simScreen.GetContents()

	for i, r := range b {
		if string(r.Bytes) != " " {
			println(i, string(r.Bytes))
		}
	}
}

func getDevicesInfoMock() device.DevicesInfoGetter {
	item := &device.Device{
		Name:       "/dev/root",
		MountPoint: "test_dir",
		Size:       1e12,
		Free:       1e6,
	}
	item2 := &device.Device{
		Name:       "/dev/boot",
		MountPoint: "/boot",
		Size:       1e6,
		Free:       1e3,
	}

	mock := testdev.DevicesInfoGetterMock{}
	mock.Devices = []*device.Device{item, item2}
	return mock
}

func getAnalyzedPathMockedApp(t *testing.T, useColors, apparentSize, mockedAnalyzer bool) *UI {
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(true)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(),
		&config.Settings{Display: config.Display{Colors: useColors, ApparentSize: apparentSize}})

	if mockedAnalyzer {
		ui.Analyzer = &testanalyze.MockedAnalyzer{}
	}
	ui.done = make(chan struct{})
	err := ui.AnalyzePath("test_dir", nil)
	assert.Nil(t, err)

	<-ui.done // wait for analyzer

	for _, f := range ui.app.(*testapp.MockedApp).GetUpdateDraws() {
		f()
	}

	assert.Equal(t, "test_dir", ui.currentDir.GetName())

	return ui
}

// The UI is configured from its settings when it is created.
func TestCreateUIAppliesSettings(t *testing.T) {
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	tf, err := timefilter.NewTimeFilter("", "", "1h", "", time.Now(), time.UTC)
	require.NoError(t, err)

	ui := CreateUI(testapp.CreateMockedApp(true), simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{
		Scan:    config.Scan{TimeFilter: tf},
		Display: config.Display{ItemCount: true, MTime: true, SymlinkTarget: true, CollapsePath: true, SortBy: "name", SortOrder: "asc"},
		Delete:  config.Delete{Disabled: true, InParallel: true},
		TUI: config.TUI{
			Shell: "/bin/zsh", ChangeCwd: true, NoViewFile: true, NoSpawnShell: true, NoConfirmQuit: true, CtrlCQuits: true, BrowseParentDirs: true,
			Style: config.Style{
				SelectedRowText: "red", FooterText: "blue", HeaderHidden: true, ResultRowNumber: "green",
				CurrentItemNameMaxLen: 30, OldSizeBar: true, ShowBarPercentage: true, ShowItemCountBar: true, ShowDiskProgressBar: true,
			},
		},
	})

	assert.True(t, ui.showItemCount && ui.showMtime && ui.showSymlinkTarget && ui.collapsePath)
	assert.Equal(t, "name", ui.sortBy)
	assert.Equal(t, "asc", ui.sortOrder)
	assert.True(t, ui.noDelete && ui.deleteInParallel)
	assert.Equal(t, "/bin/zsh", ui.shellBin)
	assert.True(t, ui.noViewFile && ui.noSpawnShell && ui.ctrlCQuits && ui.browseParentDirs)
	assert.NotNil(t, ui.changeCwdFn)
	assert.True(t, ui.noDeleteWithFilter)
	assert.False(t, ui.confirmQuit)
	assert.Equal(t, tcell.GetColor("red"), ui.selectedTextColor)
	assert.Equal(t, "blue", ui.footerTextColor)
	assert.True(t, ui.headerHidden)
	assert.Equal(t, "green", ui.resultRow.NumberColor)
	assert.Equal(t, 30, ui.currentItemNameMaxLen)
	assert.True(t, ui.useOldSizeBar && ui.showBarPercentage && ui.showItemCountBar && ui.showDiskProgressBar)
}

func TestShowInfoOnEmptyDirDoesNotPanic(t *testing.T) {
	emptyDir := t.TempDir()
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	ui := CreateUI(testapp.CreateMockedApp(true), simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{})
	ui.done = make(chan struct{})
	err := ui.AnalyzePath(emptyDir, nil)
	require.NoError(t, err)
	<-ui.done
	for _, f := range ui.app.(*testapp.MockedApp).GetUpdateDraws() {
		f()
	}

	assert.NotPanics(t, func() {
		ui.showInfo()
	})
	assert.False(t, ui.pages.HasPage("info"))
	ui.table.Clear()
	assert.NotPanics(t, func() {
		ui.showInfo()
	})
	assert.False(t, ui.pages.HasPage("info"))
}
