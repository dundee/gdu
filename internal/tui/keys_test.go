package tui

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/dundee/gdu/v6/internal/config"
	"github.com/dundee/gdu/v6/internal/testanalyze"
	"github.com/dundee/gdu/v6/internal/testapp"
	"github.com/dundee/gdu/v6/internal/testdir"
	"github.com/dundee/gdu/v6/pkg/analyze"
	"github.com/dundee/gdu/v6/pkg/analyze/badger"
	"github.com/dundee/gdu/v6/pkg/analyze/sqlite"
	"github.com/dundee/gdu/v6/pkg/device"
	"github.com/dundee/gdu/v6/pkg/fs"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type devicesInfoGetterErrMock struct{}

func (m devicesInfoGetterErrMock) GetDevicesInfo() (device.Devices, error) {
	return nil, fmt.Errorf("failed getting devices")
}

func (m devicesInfoGetterErrMock) GetMounts() (device.Devices, error) {
	return nil, fmt.Errorf("failed getting mounts")
}

func TestShowHelp(t *testing.T) {
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(false)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{Colors: true, ApparentSize: true}})

	ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, '?', 0))

	assert.True(t, ui.pages.HasPage("help"))
}

func TestCloseHelp(t *testing.T) {
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(false)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{Colors: true, ApparentSize: true}})
	ui.showHelp()

	assert.True(t, ui.pages.HasPage("help"))

	ui.keyPressed(tcell.NewEventKey(tcell.KeyEsc, 'q', 0))

	assert.False(t, ui.pages.HasPage("help"))
}

func TestCloseHelpWithQuestionMark(t *testing.T) {
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(false)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{Colors: true, ApparentSize: true}})
	ui.showHelp()

	assert.True(t, ui.pages.HasPage("help"))

	ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, '?', 0))

	assert.False(t, ui.pages.HasPage("help"))
}

func TestKeyWhileDeleting(t *testing.T) {
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(false)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{Colors: true, ApparentSize: true}})

	modal := tview.NewModal().SetText("Deleting...")
	ui.pages.AddPage("deleting", modal, true, true)

	key := ui.keyPressed(tcell.NewEventKey(tcell.KeyEnter, ' ', 0))
	assert.Equal(t, tcell.KeyEnter, key.Key())
}

func TestLeftRightKeyWhileConfirm(t *testing.T) {
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(false)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{Colors: true, ApparentSize: true}})

	modal := tview.NewModal().SetText("Really?")
	ui.pages.AddPage("confirm", modal, true, true)

	key := ui.keyPressed(tcell.NewEventKey(tcell.KeyLeft, 0, 0))
	assert.Equal(t, tcell.KeyLeft, key.Key())
	key = ui.keyPressed(tcell.NewEventKey(tcell.KeyRight, 0, 0))
	assert.Equal(t, tcell.KeyRight, key.Key())
	key = ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'h', 0))
	assert.Equal(t, tcell.KeyLeft, key.Key())
	key = ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'l', 0))
	assert.Equal(t, tcell.KeyRight, key.Key())
}

func TestMoveLeftRight(t *testing.T) {
	origWD, err := os.Getwd()
	assert.Nil(t, err)

	err = os.Chdir(t.TempDir())
	assert.Nil(t, err)
	defer func() {
		err := os.Chdir(origWD)
		assert.Nil(t, err)
	}()

	fin := testdir.CreateTestDir()
	defer fin()
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(false)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{Colors: true, ApparentSize: true}})
	ui.done = make(chan struct{})
	ui.browseParentDirs = true
	err = ui.AnalyzePath("test_dir", nil)
	assert.Nil(t, err)

	<-ui.done // wait for analyzer

	for _, f := range ui.app.(*testapp.MockedApp).GetUpdateDraws() {
		f()
	}

	ui.table.Select(0, 0)
	ui.keyPressed(tcell.NewEventKey(tcell.KeyRight, 'l', 0))

	assert.Equal(t, "nested", ui.currentDir.GetName())

	ui.keyPressed(tcell.NewEventKey(tcell.KeyRight, 'l', 0)) // try /.. first

	assert.Equal(t, "nested", ui.currentDir.GetName())

	ui.table.Select(1, 0)

	ui.keyPressed(tcell.NewEventKey(tcell.KeyRight, 'l', 0))

	assert.Equal(t, "subnested", ui.currentDir.GetName())

	ui.keyPressed(tcell.NewEventKey(tcell.KeyLeft, 'h', 0))

	assert.Equal(t, "nested", ui.currentDir.GetName())

	ui.keyPressed(tcell.NewEventKey(tcell.KeyLeft, 'h', 0))

	assert.Equal(t, "test_dir", ui.currentDir.GetName())

	ui.keyPressed(tcell.NewEventKey(tcell.KeyLeft, 'h', 0))
	<-ui.done

	for _, f := range ui.app.(*testapp.MockedApp).GetUpdateDraws() {
		f()
	}

	assert.Equal(t, filepath.Dir("test_dir"), ui.currentDirPath)
}

func TestMoveRightOnDevice(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(false)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(),
		&config.Settings{Display: config.Display{Colors: true, ApparentSize: true}, Scan: config.Scan{IgnoreDirs: []string{}}})
	ui.Analyzer = &testanalyze.MockedAnalyzer{}
	ui.done = make(chan struct{})
	err := ui.ListDevices(getDevicesInfoMock())
	assert.Nil(t, err)

	ui.table.Select(1, 0)

	ui.keyPressed(tcell.NewEventKey(tcell.KeyRight, 'l', 0))

	<-ui.done // wait for analyzer

	for _, f := range ui.app.(*testapp.MockedApp).GetUpdateDraws() {
		f()
	}

	assert.Equal(t, "test_dir", ui.currentDir.GetName())

	// go back to list of devices
	ui.keyPressed(tcell.NewEventKey(tcell.KeyLeft, 'h', 0))

	assert.Nil(t, ui.currentDir)
	assert.Equal(t, "/dev/root", ui.table.GetCell(1, 0).GetReference().(*device.Device).Name)
}

func TestHandleLeftShowsErrorWhenListDevicesFails(t *testing.T) {
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(false)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{Colors: true, ApparentSize: true}})
	ui.currentDirPath = "test_dir"
	ui.topDirPath = "test_dir"
	ui.devices = device.Devices{&device.Device{Name: "x"}}
	ui.getter = devicesInfoGetterErrMock{}

	ui.handleLeft()

	assert.True(t, ui.pages.HasPage("error"))
}

func TestHandleLeftAtTopDirDoesNothingWhenBrowseParentDirsDisabled(t *testing.T) {
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(false)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{Colors: true, ApparentSize: true}})
	ui.currentDirPath = "test_dir"
	ui.topDirPath = "test_dir"
	ui.currentDir = &analyze.Dir{
		File:     &analyze.File{Name: "test_dir"},
		BasePath: ".",
	}

	ui.handleLeft()

	assert.False(t, ui.pages.HasPage("error"))
	assert.Equal(t, "test_dir", ui.currentDirPath)
}

func TestAnalyzeParentOfTopDirNilCurrentDir(t *testing.T) {
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(false)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{Colors: true, ApparentSize: true}})
	ui.currentDir = nil

	ui.analyzeParentOfTopDir()

	assert.False(t, ui.pages.HasPage("error"))
}

func TestAnalyzeParentOfTopDirInArchive(t *testing.T) {
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(false)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{Colors: true, ApparentSize: true}})
	ui.currentDir = &analyze.ZipDir{Dir: &analyze.Dir{}}

	ui.analyzeParentOfTopDir()

	assert.False(t, ui.pages.HasPage("error"))
}

func TestAnalyzeParentOfTopDirAtFilesystemRoot(t *testing.T) {
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(false)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{Colors: true, ApparentSize: true}})
	ui.currentDir = &analyze.Dir{File: &analyze.File{Name: "/"}}

	ui.analyzeParentOfTopDir()

	assert.False(t, ui.pages.HasPage("error"))
}

func TestAnalyzeParentOfTopDirShowsErrorWhenAnalyzeFails(t *testing.T) {
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(false)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{Colors: true, ApparentSize: true}})
	ui.currentDir = &analyze.Dir{
		File:     &analyze.File{Name: "test_dir"},
		BasePath: ".",
	}
	origAnalyzeParentPath := analyzeParentPath
	t.Cleanup(func() {
		analyzeParentPath = origAnalyzeParentPath
	})
	analyzeParentPath = func(ui *UI, path string, parentDir fs.Item) error {
		return errors.New("boom")
	}

	ui.analyzeParentOfTopDir()

	assert.True(t, ui.pages.HasPage("error"))
}

func TestStop(t *testing.T) {
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(false)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{Colors: true, ApparentSize: true}})

	key := ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'q', 0))
	assert.Nil(t, key)
}

func TestStopWithPrintingPath(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(false)
	buff := &bytes.Buffer{}
	ui := CreateUI(app, simScreen, buff, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{Colors: true, ApparentSize: true}})

	ui.done = make(chan struct{})
	err := ui.AnalyzePath("test_dir", nil)
	assert.Nil(t, err)

	<-ui.done // wait for analyzer

	for _, f := range ui.app.(*testapp.MockedApp).GetUpdateDraws() {
		f()
	}

	key := ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'Q', 0))
	assert.Nil(t, key)

	assert.Equal(t, "test_dir\n", buff.String())
}

// analyzedUI returns a UI with a finished scan, ready for preview tests.
func analyzedUI(t *testing.T, buff *bytes.Buffer) *UI {
	t.Helper()
	simScreen := testapp.CreateSimScreen()
	t.Cleanup(simScreen.Fini)

	app := testapp.CreateMockedApp(false)
	ui := CreateUI(app, simScreen, buff, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{Colors: true, ApparentSize: true}})

	ui.done = make(chan struct{})
	assert.Nil(t, ui.AnalyzePath("test_dir", nil))
	<-ui.done // wait for analyzer
	for _, f := range ui.app.(*testapp.MockedApp).GetUpdateDraws() {
		f()
	}
	return ui
}

func TestQuitConfirmsAfterLongScan(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	ui := analyzedUI(t, &bytes.Buffer{})
	ui.scanDuration = 10 * time.Second // simulate a long scan

	key := ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'q', 0))
	assert.Nil(t, key)
	assert.True(t, ui.pages.HasPage("confirm"))
}

func TestQuitImmediateAfterShortScan(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	ui := analyzedUI(t, &bytes.Buffer{})
	ui.scanDuration = time.Second // below the confirmation threshold

	key := ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'q', 0))
	assert.Nil(t, key)
	assert.False(t, ui.pages.HasPage("confirm"))
}

func TestQuitImmediateWhenConfirmDisabled(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	ui := analyzedUI(t, &bytes.Buffer{})
	ui.confirmQuit = false
	ui.scanDuration = 10 * time.Second

	key := ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'q', 0))
	assert.Nil(t, key)
	assert.False(t, ui.pages.HasPage("confirm"))
}

func TestQuitNotRetriggeredWhileConfirmOpen(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	ui := analyzedUI(t, &bytes.Buffer{})
	ui.scanDuration = 10 * time.Second

	assert.Nil(t, ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'q', 0)))
	assert.True(t, ui.pages.HasPage("confirm"))

	// pressing q again must not stack dialogs nor quit; the key passes through
	key := ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'q', 0))
	assert.NotNil(t, key)
	assert.True(t, ui.pages.HasPage("confirm"))
}

func TestQuitConfirmsDuringLongRunningScan(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	ui := analyzedUI(t, &bytes.Buffer{})
	// simulate a scan that is still running and started long ago
	ui.scanning = true
	ui.scanStart = time.Now().Add(-10 * time.Second)

	key := ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'q', 0))
	assert.Nil(t, key)
	assert.True(t, ui.pages.HasPage("confirm"))
}

func TestQuitImmediateDuringShortRunningScan(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	ui := analyzedUI(t, &bytes.Buffer{})
	// a scan that just started should not block quitting
	ui.scanning = true
	ui.scanStart = time.Now()

	key := ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'q', 0))
	assert.Nil(t, key)
	assert.False(t, ui.pages.HasPage("confirm"))
}

func TestDoQuitPrintsCurrentDirPath(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	buff := &bytes.Buffer{}
	ui := analyzedUI(t, buff)

	ui.doQuit(true)
	assert.Equal(t, "test_dir\n", buff.String())
}

func TestEnterAndExitPreview(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	ui := analyzedUI(t, &bytes.Buffer{})

	ui.enterPreview()
	assert.True(t, ui.previewing)
	assert.NotNil(t, ui.currentDir)
	assert.False(t, ui.pages.HasPage("progress"))

	// Tab leaves the preview and restores the scanning progress modal
	key := ui.keyPressed(tcell.NewEventKey(tcell.KeyTab, 0, 0))
	assert.Nil(t, key)
	assert.False(t, ui.previewing)
	assert.True(t, ui.pages.HasPage("progress"))
}

func TestTabDuringScanEntersPreview(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	ui := analyzedUI(t, &bytes.Buffer{})
	// simulate a scan still in progress: the progress modal is shown
	ui.pages.AddPage("progress", ui.progressFlex, true, true)

	key := ui.keyPressed(tcell.NewEventKey(tcell.KeyTab, 0, 0))
	assert.Nil(t, key)
	assert.True(t, ui.previewing)
	assert.False(t, ui.pages.HasPage("progress"))
}

func TestCtrlCDuringScanCancelsAnalyzer(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	ui := analyzedUI(t, &bytes.Buffer{})
	ui.progress = tview.NewTextView()
	scan := fakeRunningScan(ui)
	ui.pages.AddPage("progress", ui.progress, true, true)

	key := ui.keyPressed(tcell.NewEventKey(tcell.KeyCtrlC, 0, 0))

	assert.Nil(t, key)
	assert.True(t, ui.scanCancelled)
	assert.Error(t, scan.Err(), "the scan was not cancelled")
	assert.Equal(t, " Stopping scan... ", ui.progress.GetTitle())
}

func TestSecondCtrlCWhileScanStoppingQuits(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	buff := &bytes.Buffer{}
	ui := analyzedUI(t, buff)
	ui.progress = tview.NewTextView()
	ui.scanning = true
	ui.scanStart = time.Now().Add(-10 * time.Second)
	ui.pages.AddPage("progress", ui.progress, true, true)
	ui.markedPaths = []string{"test_dir/nested"}

	// first Ctrl+C stops the scan and keeps the results
	assert.Nil(t, ui.keyPressed(tcell.NewEventKey(tcell.KeyCtrlC, 0, 0)))
	assert.True(t, ui.scanCancelled)
	assert.Contains(t, ui.progress.GetText(false), "Press Ctrl+C again to quit gdu")
	assert.Empty(t, buff.String())

	// second Ctrl+C, while the scan is still stopping, quits
	assert.Nil(t, ui.keyPressed(tcell.NewEventKey(tcell.KeyCtrlC, 0, 0)))
	assert.False(t, ui.pages.HasPage("confirm"))
	assert.Equal(t, "test_dir/nested\n", buff.String())
}

func TestSecondSignalWhileScanStoppingQuits(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	buff := &bytes.Buffer{}
	ui := analyzedUI(t, buff)
	ui.progress = tview.NewTextView()
	ui.scanning = true
	ui.pages.AddPage("progress", ui.progress, true, true)
	ui.markedPaths = []string{"test_dir/nested"}

	ui.handleSignalEvent(signalEvent(syscall.SIGINT))
	assert.True(t, ui.scanCancelled)
	assert.Empty(t, buff.String())

	ui.handleSignalEvent(signalEvent(syscall.SIGINT))
	assert.Equal(t, "test_dir/nested\n", buff.String())
}

func TestEscThenCtrlCWhileScanStoppingQuits(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	buff := &bytes.Buffer{}
	ui := analyzedUI(t, buff)
	ui.progress = tview.NewTextView()
	ui.scanning = true
	ui.pages.AddPage("progress", ui.progress, true, true)
	ui.markedPaths = []string{"test_dir/nested"}

	// Esc stops the scan, Ctrl+C then escalates to quitting
	assert.Nil(t, ui.keyPressed(tcell.NewEventKey(tcell.KeyEsc, 0, 0)))
	assert.True(t, ui.scanCancelled)

	assert.Nil(t, ui.keyPressed(tcell.NewEventKey(tcell.KeyCtrlC, 0, 0)))
	assert.Equal(t, "test_dir/nested\n", buff.String())
}

func TestEscWhileScanStoppingDoesNotQuit(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	buff := &bytes.Buffer{}
	ui := analyzedUI(t, buff)
	ui.progress = tview.NewTextView()
	ui.scanning = true
	ui.pages.AddPage("progress", ui.progress, true, true)
	ui.markedPaths = []string{"test_dir/nested"}

	assert.Nil(t, ui.keyPressed(tcell.NewEventKey(tcell.KeyEsc, 0, 0)))
	assert.True(t, ui.scanCancelled)

	// only Ctrl+C escalates; Esc stays idempotent
	ui.keyPressed(tcell.NewEventKey(tcell.KeyEsc, 0, 0))
	assert.Empty(t, buff.String())
}

func TestEscDuringScanCancelsAnalyzer(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	ui := analyzedUI(t, &bytes.Buffer{})
	ui.progress = tview.NewTextView()
	scan := fakeRunningScan(ui)
	ui.pages.AddPage("progress", ui.progress, true, true)

	key := ui.keyPressed(tcell.NewEventKey(tcell.KeyEsc, 0, 0))

	assert.Nil(t, key)
	assert.True(t, ui.scanCancelled)
	assert.Error(t, scan.Err(), "the scan was not cancelled")
	assert.Equal(t, " Stopping scan... ", ui.progress.GetTitle())
}

func TestEscStopsScanEvenWhenCtrlCQuits(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	ui := analyzedUI(t, &bytes.Buffer{})
	ui.ctrlCQuits = true
	ui.progress = tview.NewTextView()
	scan := fakeRunningScan(ui)
	ui.pages.AddPage("progress", ui.progress, true, true)

	key := ui.keyPressed(tcell.NewEventKey(tcell.KeyEsc, 0, 0))

	assert.Nil(t, key)
	assert.True(t, ui.scanCancelled)
	assert.Error(t, scan.Err(), "the scan was not cancelled")
}

func TestCtrlCQuitsDuringScanWhenConfigured(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	buff := &bytes.Buffer{}
	ui := analyzedUI(t, buff)
	ui.ctrlCQuits = true
	ui.progress = tview.NewTextView()
	scan := fakeRunningScan(ui)
	ui.scanStart = time.Now().Add(-10 * time.Second)
	ui.pages.AddPage("progress", ui.progress, true, true)
	ui.markedPaths = []string{"test_dir/nested"}

	key := ui.keyPressed(tcell.NewEventKey(tcell.KeyCtrlC, 0, 0))

	assert.Nil(t, key)
	// the scan must not be stopped-and-kept, gdu just quits
	assert.False(t, ui.scanCancelled)
	assert.NoError(t, scan.Err(), "the scan was cancelled")
	// quitting is immediate and unconditional, even after a long scan
	assert.False(t, ui.pages.HasPage("confirm"))
	// the regular quit teardown still runs, so marked paths are printed
	assert.Equal(t, "test_dir/nested\n", buff.String())
}

func TestSignalCtrlCQuitsDuringScanWhenConfigured(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	ui := analyzedUI(t, &bytes.Buffer{})
	ui.ctrlCQuits = true
	ui.progress = tview.NewTextView()
	scan := fakeRunningScan(ui)
	ui.pages.AddPage("progress", ui.progress, true, true)

	ui.handleSignalEvent(signalEvent(syscall.SIGINT))

	assert.False(t, ui.scanCancelled)
	assert.NoError(t, scan.Err(), "the scan was cancelled")
}

func TestCtrlCDuringScanPreviewCancelsAnalyzer(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	ui := analyzedUI(t, &bytes.Buffer{})
	ui.progress = tview.NewTextView()
	scan := fakeRunningScan(ui)
	ui.pages.AddPage("progress", ui.progress, true, true)
	ui.enterPreview()

	key := ui.keyPressed(tcell.NewEventKey(tcell.KeyCtrlC, 0, 0))

	assert.Nil(t, key)
	assert.True(t, ui.scanCancelled)
	assert.Error(t, scan.Err(), "the scan was not cancelled")
}

func TestPreviewIgnoresDestructiveKeys(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	ui := analyzedUI(t, &bytes.Buffer{})
	ui.enterPreview()

	// delete must not open a confirmation dialog while previewing
	ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'd', 0))
	assert.False(t, ui.pages.HasPage("confirm"))
	assert.True(t, ui.previewing)
}

func TestPreviewNavigation(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	ui := analyzedUI(t, &bytes.Buffer{})
	ui.enterPreview()
	root := ui.currentDir
	rootPath := ui.currentDirPath

	// drill into the first subdirectory
	ui.table.Select(0, 0)
	ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'l', 0))
	assert.NotEqual(t, rootPath, ui.currentDirPath)
	assert.True(t, ui.previewing)

	// go back up to the root
	ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'h', 0))
	assert.Equal(t, root, ui.currentDir)

	// at the root, going up again leaves the preview
	ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'h', 0))
	assert.False(t, ui.previewing)
}

func TestEnterPreviewNoopWithoutScan(t *testing.T) {
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(false)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{Colors: true, ApparentSize: true}})

	// nothing has been scanned yet -> no tree to preview
	ui.enterPreview()
	assert.False(t, ui.previewing)
}

func TestEnterPreviewNoopWithUnsupportedAnalyzer(t *testing.T) {
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(false)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{Colors: true, ApparentSize: true}})
	ui.Analyzer = &testanalyze.MockedAnalyzer{} // does not expose GetCurrentDir

	ui.enterPreview()
	assert.False(t, ui.previewing)
}

func TestSpawnShell(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(false)
	buff := &bytes.Buffer{}
	ui := CreateUI(app, simScreen, buff, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{Colors: true, ApparentSize: true}})
	called := false
	ui.exec = func(argv0 string, argv, envv []string) error {
		called = true
		return nil
	}

	ui.done = make(chan struct{})
	err := ui.AnalyzePath("test_dir", nil)
	assert.Nil(t, err)

	<-ui.done // wait for analyzer

	for _, f := range ui.app.(*testapp.MockedApp).GetUpdateDraws() {
		f()
	}

	key := ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'b', 0))
	assert.Nil(t, key)
	assert.True(t, called)
}

func TestSpawnShellWithConfiguredShell(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(false)
	buff := &bytes.Buffer{}
	ui := CreateUI(app, simScreen, buff, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{Colors: true, ApparentSize: true}})
	executed := ""
	ui.exec = func(argv0 string, argv, envv []string) error {
		executed = argv0
		return nil
	}
	ui.shellBin = "/custom/shell"

	ui.done = make(chan struct{})
	err := ui.AnalyzePath("test_dir", nil)
	assert.Nil(t, err)

	<-ui.done // wait for analyzer

	for _, f := range ui.app.(*testapp.MockedApp).GetUpdateDraws() {
		f()
	}

	key := ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'b', 0))
	assert.Nil(t, key)
	assert.Equal(t, "/custom/shell", executed)
}

func TestSpawnShellWithoutDir(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(false)
	buff := &bytes.Buffer{}
	ui := CreateUI(app, simScreen, buff, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{Colors: true, ApparentSize: true}})
	called := false
	ui.exec = func(argv0 string, argv, envv []string) error {
		called = true
		return nil
	}

	ui.done = make(chan struct{})

	key := ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'b', 0))
	assert.Nil(t, key)
	assert.False(t, called)
}

func TestSpawnShellWithWrongDir(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(false)
	buff := &bytes.Buffer{}
	ui := CreateUI(app, simScreen, buff, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{Colors: true, ApparentSize: true}})
	called := false
	ui.exec = func(argv0 string, argv, envv []string) error {
		called = true
		return nil
	}

	ui.done = make(chan struct{})
	ui.currentDir = &analyze.Dir{}
	ui.currentDirPath = "/xxxxx"

	key := ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'b', 0))
	assert.Nil(t, key)
	assert.False(t, called)
	assert.True(t, ui.pages.HasPage("error"))
}

func TestSpawnShellWithError(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(false)
	buff := &bytes.Buffer{}
	ui := CreateUI(app, simScreen, buff, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{Colors: true, ApparentSize: true}})
	called := false
	ui.exec = func(argv0 string, argv, envv []string) error {
		called = true
		return errors.New("wrong shell")
	}

	ui.done = make(chan struct{})
	ui.currentDir = &analyze.Dir{}
	ui.currentDirPath = "."

	key := ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'b', 0))
	assert.Nil(t, key)
	assert.True(t, called)
	assert.True(t, ui.pages.HasPage("error"))
}

func TestSpawnShellWithNoSpawnShell(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(false)
	buff := &bytes.Buffer{}
	ui := CreateUI(app, simScreen, buff, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{Colors: true, ApparentSize: true}})
	called := false
	ui.exec = func(argv0 string, argv, envv []string) error {
		called = true
		return nil
	}

	ui.done = make(chan struct{})
	err := ui.AnalyzePath("test_dir", nil)
	assert.Nil(t, err)

	<-ui.done // wait for analyzer

	for _, f := range ui.app.(*testapp.MockedApp).GetUpdateDraws() {
		f()
	}

	ui.noSpawnShell = true
	key := ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'b', 0))
	assert.Nil(t, key)
	assert.False(t, called)
}

func TestOpenItemWithNoSpawnShell(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(false)
	buff := &bytes.Buffer{}
	ui := CreateUI(app, simScreen, buff, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{Colors: true, ApparentSize: true}})

	ui.done = make(chan struct{})
	err := ui.AnalyzePath("test_dir", nil)
	assert.Nil(t, err)

	<-ui.done // wait for analyzer

	for _, f := range ui.app.(*testapp.MockedApp).GetUpdateDraws() {
		f()
	}

	ui.noSpawnShell = true
	key := ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'o', 0))
	assert.Nil(t, key)
}

func TestShowConfirm(t *testing.T) {
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(true)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{Colors: true, ApparentSize: true}})
	ui.Analyzer = &testanalyze.MockedAnalyzer{}
	ui.done = make(chan struct{})
	err := ui.AnalyzePath("test_dir", nil)
	assert.Nil(t, err)

	<-ui.done // wait for analyzer

	for _, f := range ui.app.(*testapp.MockedApp).GetUpdateDraws() {
		f()
	}

	assert.Equal(t, "test_dir", ui.currentDir.GetName())

	ui.table.Select(1, 0)

	ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'd', 0))

	assert.True(t, ui.pages.HasPage("confirm"))

	ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, '?', 0))

	assert.False(t, ui.pages.HasPage("help"))
}

func TestDeleteEmpty(t *testing.T) {
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(true)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{ApparentSize: true}})
	ui.done = make(chan struct{})

	key := ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'd', 0))
	assert.NotNil(t, key)
}

func TestMarkEmpty(t *testing.T) {
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(true)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{ApparentSize: true}})
	ui.done = make(chan struct{})

	key := ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, ' ', 0))
	assert.NotNil(t, key)
}

func TestIgnoreEmpty(t *testing.T) {
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(true)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{ApparentSize: true}})
	ui.done = make(chan struct{})

	key := ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'I', 0))
	assert.NotNil(t, key)
}

func TestDelete(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(true)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{ApparentSize: true}})
	ui.done = make(chan struct{})
	ui.askBeforeDelete = false
	err := ui.AnalyzePath("test_dir", nil)
	assert.Nil(t, err)

	<-ui.done // wait for analyzer

	for _, f := range ui.app.(*testapp.MockedApp).GetUpdateDraws() {
		f()
	}

	assert.Equal(t, "test_dir", ui.currentDir.GetName())

	assert.Equal(t, 1, ui.table.GetRowCount())

	ui.table.Select(0, 0)

	ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'd', 0))

	<-ui.done

	for _, f := range ui.app.(*testapp.MockedApp).GetUpdateDraws() {
		f()
	}

	assert.NoDirExists(t, "test_dir/nested")
}

func TestMoveToTrash(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(true)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{ApparentSize: true}})
	ui.done = make(chan struct{})
	ui.askBeforeDelete = false
	var trashed fs.Item
	ui.trasher = func(item fs.Item) (bool, error) {
		trashed = item
		return true, nil
	}
	err := ui.AnalyzePath("test_dir", nil)
	assert.Nil(t, err)

	<-ui.done // wait for analyzer

	for _, f := range ui.app.(*testapp.MockedApp).GetUpdateDraws() {
		f()
	}

	assert.Equal(t, "test_dir", ui.currentDir.GetName())
	assert.Equal(t, 1, ui.table.GetRowCount())

	ui.table.Select(0, 0)

	ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'D', 0))

	<-ui.done

	for _, f := range ui.app.(*testapp.MockedApp).GetUpdateDraws() {
		f()
	}

	assert.NotNil(t, trashed)
	assert.Equal(t, "nested", trashed.GetName())
	assert.Equal(t, 0, ui.table.GetRowCount())
}

func TestMoveToTrashWithNoDelete(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(true)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{ApparentSize: true}})
	ui.done = make(chan struct{})
	var trashed fs.Item
	ui.trasher = func(item fs.Item) (bool, error) {
		trashed = item
		return false, nil
	}
	err := ui.AnalyzePath("test_dir", nil)
	assert.Nil(t, err)

	<-ui.done // wait for analyzer

	for _, f := range ui.app.(*testapp.MockedApp).GetUpdateDraws() {
		f()
	}

	assert.Equal(t, "test_dir", ui.currentDir.GetName())
	assert.Equal(t, 1, ui.table.GetRowCount())

	ui.table.Select(0, 0)

	ui.noDelete = true
	ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'D', 0))

	assert.Nil(t, trashed)
	assert.DirExists(t, "test_dir/nested")
}

func TestDeleteWithNoDelete(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(true)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{ApparentSize: true}})
	ui.done = make(chan struct{})
	err := ui.AnalyzePath("test_dir", nil)
	assert.Nil(t, err)

	<-ui.done // wait for analyzer

	for _, f := range ui.app.(*testapp.MockedApp).GetUpdateDraws() {
		f()
	}

	assert.Equal(t, "test_dir", ui.currentDir.GetName())

	assert.Equal(t, 1, ui.table.GetRowCount())

	ui.table.Select(0, 0)

	ui.noDelete = true
	ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'd', 0))

	assert.DirExists(t, "test_dir/nested")
}

func TestDeleteMarked(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(true)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{ApparentSize: true}})
	ui.done = make(chan struct{})
	ui.askBeforeDelete = false
	err := ui.AnalyzePath("test_dir", nil)
	assert.Nil(t, err)

	<-ui.done // wait for analyzer

	for _, f := range ui.app.(*testapp.MockedApp).GetUpdateDraws() {
		f()
	}

	assert.Equal(t, "test_dir", ui.currentDir.GetName())

	assert.Equal(t, 1, ui.table.GetRowCount())

	ui.table.Select(0, 0)

	ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, ' ', 0))

	ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'd', 0))

	<-ui.done

	for _, f := range ui.app.(*testapp.MockedApp).GetUpdateDraws() {
		f()
	}

	assert.NoDirExists(t, "test_dir/nested")
}

func TestMoveMarkedToTrash(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(true)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{ApparentSize: true}})
	ui.done = make(chan struct{})
	ui.askBeforeDelete = false
	var trashed []string
	ui.trasher = func(item fs.Item) (bool, error) {
		trashed = append(trashed, item.GetName())
		return true, nil
	}
	err := ui.AnalyzePath("test_dir", nil)
	assert.Nil(t, err)

	<-ui.done // wait for analyzer

	for _, f := range ui.app.(*testapp.MockedApp).GetUpdateDraws() {
		f()
	}

	ui.table.Select(0, 0)
	ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, ' ', 0))
	ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'D', 0))

	<-ui.done

	for _, f := range ui.app.(*testapp.MockedApp).GetUpdateDraws() {
		f()
	}

	assert.Equal(t, []string{"nested"}, trashed)
	assert.Equal(t, 0, ui.table.GetRowCount())
}

func TestDeleteParent(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(true)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{ApparentSize: true}})
	ui.done = make(chan struct{})
	ui.askBeforeDelete = false
	err := ui.AnalyzePath("test_dir", nil)
	assert.Nil(t, err)

	<-ui.done // wait for analyzer

	for _, f := range ui.app.(*testapp.MockedApp).GetUpdateDraws() {
		f()
	}

	assert.Equal(t, "test_dir", ui.currentDir.GetName())
	assert.Equal(t, 1, ui.table.GetRowCount())

	ui.table.Select(0, 0)

	ui.keyPressed(tcell.NewEventKey(tcell.KeyRight, 'l', 0))
	ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'd', 0))

	assert.DirExists(t, "test_dir/nested")
}

func TestMarkParent(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(true)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{ApparentSize: true}})
	ui.done = make(chan struct{})
	ui.askBeforeDelete = false
	err := ui.AnalyzePath("test_dir", nil)
	assert.Nil(t, err)

	<-ui.done // wait for analyzer

	for _, f := range ui.app.(*testapp.MockedApp).GetUpdateDraws() {
		f()
	}

	assert.Equal(t, "test_dir", ui.currentDir.GetName())
	assert.Equal(t, 1, ui.table.GetRowCount())

	ui.table.Select(0, 0)

	ui.keyPressed(tcell.NewEventKey(tcell.KeyRight, 'l', 0))
	ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, ' ', 0))

	assert.Equal(t, len(ui.markedItems), 0)
}

func TestIgnoreParent(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(true)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{ApparentSize: true}})
	ui.done = make(chan struct{})
	ui.askBeforeDelete = false
	err := ui.AnalyzePath("test_dir", nil)
	assert.Nil(t, err)

	<-ui.done // wait for analyzer

	for _, f := range ui.app.(*testapp.MockedApp).GetUpdateDraws() {
		f()
	}

	assert.Equal(t, "test_dir", ui.currentDir.GetName())
	assert.Equal(t, 1, ui.table.GetRowCount())

	ui.table.Select(0, 0)

	ui.keyPressed(tcell.NewEventKey(tcell.KeyRight, 'l', 0))
	ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'I', 0))

	assert.Equal(t, len(ui.ignoredRows), 0)
}

func TestEmptyDir(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(true)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{ApparentSize: true}})
	ui.done = make(chan struct{})
	ui.askBeforeDelete = false
	err := ui.AnalyzePath("test_dir", nil)
	assert.Nil(t, err)

	<-ui.done // wait for analyzer

	for _, f := range ui.app.(*testapp.MockedApp).GetUpdateDraws() {
		f()
	}

	assert.Equal(t, "test_dir", ui.currentDir.GetName())

	assert.Equal(t, 1, ui.table.GetRowCount())

	ui.table.Select(0, 0)

	ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'e', 0))

	<-ui.done

	for _, f := range ui.app.(*testapp.MockedApp).GetUpdateDraws() {
		f()
	}

	assert.DirExists(t, "test_dir/nested")
	assert.NoDirExists(t, "test_dir/nested/subnested")
}

func TestMarkedEmptyDir(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(true)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{ApparentSize: true}})
	ui.done = make(chan struct{})
	ui.askBeforeDelete = false
	err := ui.AnalyzePath("test_dir", nil)
	assert.Nil(t, err)

	<-ui.done // wait for analyzer

	for _, f := range ui.app.(*testapp.MockedApp).GetUpdateDraws() {
		f()
	}

	assert.Equal(t, "test_dir", ui.currentDir.GetName())

	assert.Equal(t, 1, ui.table.GetRowCount())

	ui.table.Select(0, 0)

	ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, ' ', 0))

	ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'e', 0))

	<-ui.done

	for _, f := range ui.app.(*testapp.MockedApp).GetUpdateDraws() {
		f()
	}

	assert.DirExists(t, "test_dir/nested")
	assert.NoDirExists(t, "test_dir/nested/subnested")
}

func TestIgnoreDir(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(true)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{ApparentSize: true}})
	ui.done = make(chan struct{})
	ui.askBeforeDelete = false
	err := ui.AnalyzePath("test_dir", nil)
	assert.Nil(t, err)

	<-ui.done // wait for analyzer

	for _, f := range ui.app.(*testapp.MockedApp).GetUpdateDraws() {
		f()
	}

	assert.Equal(t, "test_dir", ui.currentDir.GetName())

	assert.Equal(t, 1, ui.table.GetRowCount())

	ui.table.Select(0, 0)

	ui.keyPressed(tcell.NewEventKey(tcell.KeyRight, 'l', 0)) // into nested
	assert.Equal(t, 3, ui.table.GetRowCount())

	ui.table.Select(1, 0) // subnested

	ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'I', 0)) // ignore subnested

	row, _ := ui.table.GetSelection()
	assert.Equal(t, 2, row) // selection moves to next row

	ui.table.Select(1, 0)
	ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'I', 0)) // unignore subnested
}

func TestEmptyFile(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(true)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{ApparentSize: true}})
	ui.done = make(chan struct{})
	ui.askBeforeDelete = false
	err := ui.AnalyzePath("test_dir", nil)
	assert.Nil(t, err)

	<-ui.done // wait for analyzer

	for _, f := range ui.app.(*testapp.MockedApp).GetUpdateDraws() {
		f()
	}

	assert.Equal(t, "test_dir", ui.currentDir.GetName())

	assert.Equal(t, 1, ui.table.GetRowCount())

	ui.table.Select(0, 0)

	ui.keyPressed(tcell.NewEventKey(tcell.KeyRight, 'l', 0)) // into nested

	ui.table.Select(2, 0) // file2

	ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'e', 0))

	<-ui.done

	for _, f := range ui.app.(*testapp.MockedApp).GetUpdateDraws() {
		f()
	}

	assert.DirExists(t, "test_dir/nested")
	assert.DirExists(t, "test_dir/nested/subnested")
}

func TestMarkedEmptyFile(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(true)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{ApparentSize: true}})
	ui.done = make(chan struct{})
	ui.askBeforeDelete = false
	err := ui.AnalyzePath("test_dir", nil)
	assert.Nil(t, err)

	<-ui.done // wait for analyzer

	for _, f := range ui.app.(*testapp.MockedApp).GetUpdateDraws() {
		f()
	}

	assert.Equal(t, "test_dir", ui.currentDir.GetName())

	assert.Equal(t, 1, ui.table.GetRowCount())

	ui.table.Select(0, 0)

	ui.keyPressed(tcell.NewEventKey(tcell.KeyRight, 'l', 0)) // into nested

	ui.table.Select(2, 0) // file2

	ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, ' ', 0))

	ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'e', 0))

	<-ui.done

	for _, f := range ui.app.(*testapp.MockedApp).GetUpdateDraws() {
		f()
	}

	assert.DirExists(t, "test_dir/nested")
	assert.DirExists(t, "test_dir/nested/subnested")
}

func TestSortByApparentSize(t *testing.T) {
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(true)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{})
	ui.Analyzer = &testanalyze.MockedAnalyzer{}
	ui.done = make(chan struct{})
	err := ui.AnalyzePath("test_dir", nil)
	assert.Nil(t, err)

	<-ui.done // wait for analyzer

	for _, f := range ui.app.(*testapp.MockedApp).GetUpdateDraws() {
		f()
	}

	assert.Equal(t, "test_dir", ui.currentDir.GetName())

	ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'a', 0))

	assert.True(t, ui.ShowApparentSize)
}

func TestShowFileCount(t *testing.T) {
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(true)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{Colors: true}})
	ui.Analyzer = &testanalyze.MockedAnalyzer{}
	ui.done = make(chan struct{})
	err := ui.AnalyzePath("test_dir", nil)
	assert.Nil(t, err)

	<-ui.done // wait for analyzer

	for _, f := range ui.app.(*testapp.MockedApp).GetUpdateDraws() {
		f()
	}

	assert.Equal(t, "test_dir", ui.currentDir.GetName())

	ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'c', 0))

	assert.True(t, ui.showItemCount)
}

func TestShowFileCountBW(t *testing.T) {
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(true)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{})
	ui.Analyzer = &testanalyze.MockedAnalyzer{}
	ui.done = make(chan struct{})
	err := ui.AnalyzePath("test_dir", nil)
	assert.Nil(t, err)

	<-ui.done // wait for analyzer

	for _, f := range ui.app.(*testapp.MockedApp).GetUpdateDraws() {
		f()
	}

	assert.Equal(t, "test_dir", ui.currentDir.GetName())

	ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'c', 0))

	assert.True(t, ui.showItemCount)
}

func TestShowMtime(t *testing.T) {
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(true)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{Colors: true}})
	ui.Analyzer = &testanalyze.MockedAnalyzer{}
	ui.done = make(chan struct{})
	err := ui.AnalyzePath("test_dir", nil)
	assert.Nil(t, err)

	<-ui.done // wait for analyzer

	for _, f := range ui.app.(*testapp.MockedApp).GetUpdateDraws() {
		f()
	}

	assert.Equal(t, "test_dir", ui.currentDir.GetName())

	ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'm', 0))

	assert.True(t, ui.showMtime)
}

func TestShowMtimeBW(t *testing.T) {
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(true)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{})
	ui.Analyzer = &testanalyze.MockedAnalyzer{}
	ui.done = make(chan struct{})
	err := ui.AnalyzePath("test_dir", nil)
	assert.Nil(t, err)

	<-ui.done // wait for analyzer

	for _, f := range ui.app.(*testapp.MockedApp).GetUpdateDraws() {
		f()
	}

	assert.Equal(t, "test_dir", ui.currentDir.GetName())

	ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'm', 0))

	assert.True(t, ui.showMtime)
}

func TestShowRelativeBar(t *testing.T) {
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(true)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{})
	ui.Analyzer = &testanalyze.MockedAnalyzer{}
	ui.done = make(chan struct{})
	err := ui.AnalyzePath("test_dir", nil)
	assert.Nil(t, err)

	<-ui.done // wait for analyzer

	for _, f := range ui.app.(*testapp.MockedApp).GetUpdateDraws() {
		f()
	}

	assert.Equal(t, "test_dir", ui.currentDir.GetName())
	assert.False(t, ui.ShowRelativeSize)

	ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'B', 0))

	assert.True(t, ui.ShowRelativeSize)
}

func TestRescan(t *testing.T) {
	parentDir := &analyze.Dir{
		File: &analyze.File{
			Name: "parent",
		},
		Files: make([]fs.Item, 0, 1),
	}
	currentDir := &analyze.Dir{
		File: &analyze.File{
			Name:   "sub",
			Parent: parentDir,
		},
	}

	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(true)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{ApparentSize: true}})
	ui.done = make(chan struct{})
	ui.Analyzer = &testanalyze.MockedAnalyzer{}
	ui.currentDir = currentDir
	ui.session.SetRoot(parentDir)

	ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'r', 0))

	<-ui.done // wait for analyzer

	for _, f := range ui.app.(*testapp.MockedApp).GetUpdateDraws() {
		f()
	}

	assert.Equal(t, "test_dir", ui.currentDir.GetName())
	assert.Equal(t, parentDir, ui.currentDir.GetParent())

	assert.Equal(t, 5, ui.table.GetRowCount())
	assert.Contains(t, ui.table.GetCell(0, 0).Text, "/..")
	assert.Contains(t, ui.table.GetCell(1, 0).Text, "ddd")
}

func TestSorting(t *testing.T) {
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(true)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{ApparentSize: true}})
	ui.Analyzer = &testanalyze.MockedAnalyzer{}
	ui.done = make(chan struct{})
	err := ui.AnalyzePath("test_dir", nil)
	assert.Nil(t, err)

	<-ui.done // wait for analyzer

	for _, f := range ui.app.(*testapp.MockedApp).GetUpdateDraws() {
		f()
	}

	assert.Equal(t, "test_dir", ui.currentDir.GetName())

	ui.table.Select(1, 0)
	// mark the item for deletion
	ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, ' ', 0))
	assert.Equal(t, 1, len(ui.markedItems))

	ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 's', 0))
	assert.Equal(t, "size", ui.sortBy)
	ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'C', 0))
	assert.Equal(t, "itemCount", ui.sortBy)
	ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'n', 0))
	assert.Equal(t, "name", ui.sortBy)
	ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'M', 0))
	assert.Equal(t, "mtime", ui.sortBy)

	// marking should be dropped after sorting
	assert.Equal(t, 0, len(ui.markedItems))
}

func TestShowFile(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(true)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{ApparentSize: true}})
	ui.done = make(chan struct{})
	err := ui.AnalyzePath("test_dir", nil)
	assert.Nil(t, err)

	<-ui.done // wait for analyzer

	for _, f := range ui.app.(*testapp.MockedApp).GetUpdateDraws() {
		f()
	}

	assert.Equal(t, "test_dir", ui.currentDir.GetName())

	ui.table.Select(0, 0)
	ui.keyPressed(tcell.NewEventKey(tcell.KeyRight, 'l', 0))
	ui.table.Select(2, 0)
	ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'v', 0))
	ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'q', 0))
}

func TestShowFileWithNoViewFile(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(true)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{ApparentSize: true}})
	ui.done = make(chan struct{})
	err := ui.AnalyzePath("test_dir", nil)
	assert.Nil(t, err)

	<-ui.done // wait for analyzer

	for _, f := range ui.app.(*testapp.MockedApp).GetUpdateDraws() {
		f()
	}

	ui.noViewFile = true
	ui.table.Select(0, 0)
	ui.keyPressed(tcell.NewEventKey(tcell.KeyRight, 'l', 0))
	ui.table.Select(2, 0)
	previousHeaderText := ui.header.GetText(false)

	ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'v', 0))

	assert.False(t, ui.pages.HasPage("file"))
	assert.Equal(t, " Viewing files is disabled!", ui.header.GetText(false))

	time.Sleep(2100 * time.Millisecond)
	for _, f := range ui.app.(*testapp.MockedApp).GetUpdateDraws() {
		f()
	}

	assert.Equal(t, previousHeaderText, ui.header.GetText(false))
}

func TestShowInfoAndMoveAround(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(true)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{ApparentSize: true}})
	ui.done = make(chan struct{})
	err := ui.AnalyzePath("test_dir", nil)
	assert.Nil(t, err)

	<-ui.done // wait for analyzer

	for _, f := range ui.app.(*testapp.MockedApp).GetUpdateDraws() {
		f()
	}

	assert.Equal(t, "test_dir", ui.currentDir.GetName())

	ui.keyPressed(tcell.NewEventKey(tcell.KeyRight, 'l', 0))
	ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'i', 0))

	assert.True(t, ui.pages.HasPage("info"))

	ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'k', 0)) // move up
	ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'j', 0)) // move down
	ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'k', 0)) // move up
	ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, '?', 0)) // does nothing

	assert.True(t, ui.pages.HasPage("info")) // we can still see info page

	ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'q', 0))

	assert.False(t, ui.pages.HasPage("info"))
}

func TestBlockedActionsInArchive(t *testing.T) {
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(true)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{Colors: true, ApparentSize: true}})

	// Simulate being in a zip dir
	zipDir := &analyze.ZipDir{
		Dir: &analyze.Dir{
			File: &analyze.File{
				Name: "test.zip",
				Flag: 'Z',
			},
		},
	}
	ui.currentDir = zipDir

	// Test 'd' (delete)
	ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'd', 0))
	assert.True(t, ui.pages.HasPage("error"))
	ui.pages.RemovePage("error")

	// Test 'e' (empty)
	ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'e', 0))
	assert.True(t, ui.pages.HasPage("error"))
	ui.pages.RemovePage("error")

	// Test 'D' (move to trash)
	ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'D', 0))
	assert.True(t, ui.pages.HasPage("error"))
	ui.pages.RemovePage("error")

	// Test 'v' (view)
	ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'v', 0))
	assert.True(t, ui.pages.HasPage("error"))
	ui.pages.RemovePage("error")

	// Test 'b' (shell)
	ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'b', 0))
	assert.True(t, ui.pages.HasPage("error"))
	ui.pages.RemovePage("error")
}

func TestPrintMarkedEmpty(t *testing.T) {
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(true)
	buff := &bytes.Buffer{}
	ui := CreateUI(app, simScreen, buff, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{ApparentSize: true}})
	ui.done = make(chan struct{})

	key := ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'p', 0))
	assert.Nil(t, key)
	assert.Empty(t, ui.markedPaths)
}

func TestPrintMarked(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(true)
	buff := &bytes.Buffer{}
	ui := CreateUI(app, simScreen, buff, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{ApparentSize: true}})
	ui.Analyzer = &testanalyze.MockedAnalyzer{}
	ui.done = make(chan struct{})
	err := ui.AnalyzePath("test_dir", nil)
	assert.Nil(t, err)

	<-ui.done // wait for analyzer

	for _, f := range ui.app.(*testapp.MockedApp).GetUpdateDraws() {
		f()
	}

	assert.Equal(t, "test_dir", ui.currentDir.GetName())

	ui.table.Select(1, 0)
	ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, ' ', 0)) // mark item

	assert.Equal(t, 1, len(ui.markedItems))

	// pressing 'p' saves paths but does not quit
	key := ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'p', 0))
	assert.Nil(t, key)
	assert.Equal(t, 1, len(ui.markedPaths))
	assert.Empty(t, buff.String()) // nothing written yet

	// quitting with 'q' flushes the saved paths to output
	ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'q', 0))
	assert.NotEmpty(t, buff.String())
}

// fakeRunningScan makes ui behave as if a scan were running, and returns the
// context cancelled when the scan is stopped.
func fakeRunningScan(ui *UI) context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	ui.scanning = true
	ui.stopScan = cancel
	return ctx
}

// Ctrl+D is EOF in a terminal and Alt+D or Cmd+D are shortcuts elsewhere;
// they must not run the commands of the plain letters, such as deletion.
func TestModifiedLetterKeysRunNoCommand(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(true)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{ApparentSize: true}})
	ui.done = make(chan struct{})
	err := ui.AnalyzePath("test_dir", nil)
	require.NoError(t, err)
	<-ui.done
	for _, f := range ui.app.(*testapp.MockedApp).GetUpdateDraws() {
		f()
	}
	ui.table.Select(0, 0)
	apparentSize, itemCount := ui.ShowApparentSize, ui.showItemCount

	for _, letter := range []rune{'d', 'e', 'D', 'a', 'c', 's', 'l', 'q', 'E', 'b'} {
		for _, key := range []*tcell.EventKey{
			tcell.NewEventKey(tcell.KeyRune, letter&0x1f, tcell.ModNone), // as a terminal sends Ctrl+letter
			tcell.NewEventKey(tcell.KeyRune, letter, tcell.ModCtrl),
			tcell.NewEventKey(tcell.KeyRune, letter, tcell.ModAlt),
			tcell.NewEventKey(tcell.KeyRune, letter, tcell.ModMeta),
		} {
			if key.Key() == tcell.KeyCtrlC || key.Key() == tcell.KeyCtrlZ {
				continue
			}
			ui.keyPressed(key)

			assert.False(t, ui.pages.HasPage("confirm"), key.Name())
			assert.False(t, ui.pages.HasPage("export"), key.Name())
			assert.Equal(t, apparentSize, ui.ShowApparentSize, key.Name())
			assert.Equal(t, itemCount, ui.showItemCount, key.Name())
			assert.Equal(t, "test_dir", ui.currentDir.GetName(), key.Name())
		}
	}
	assert.DirExists(t, "test_dir/nested")

	// the plain letter still works
	ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'd', tcell.ModNone))
	assert.True(t, ui.pages.HasPage("confirm"))
}

// Quitting with deletions left asks first; quitting when they are done waits
// for the last of them.
func TestQuitWithDeletionsPending(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()
	var out bytes.Buffer
	ui := analyzedUI(t, &out)
	ui.scanDuration = time.Second
	ui.addPendingDeletions(2)

	assert.Nil(t, ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'Q', 0)))
	assert.True(t, ui.pages.HasPage("confirm"), "it asks")
	assert.Empty(t, out.String(), "and does not quit")

	ui.pages.RemovePage("confirm")
	ui.quitAfterDeleting(func() { ui.doQuit(true) })
	ui.deletionsDone(1)
	assert.Empty(t, out.String(), "one deletion is left")
	ui.deletionsDone(1)
	for _, f := range ui.app.(*testapp.MockedApp).GetUpdateDraws() {
		f()
	}
	assert.Contains(t, out.String(), "test_dir", "it quits after the last one")
}

func TestQuitAfterDeletingQuitsAtOnceWithoutDeletions(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()
	ui := analyzedUI(t, &bytes.Buffer{})
	quit := false

	ui.quitAfterDeleting(func() { quit = true })

	assert.True(t, quit)
}

// A database keeps the results of a scan once it has ended, so quitting
// after a long one does not ask; a scan still running would be lost, so
// quitting it still does.
func TestQuitDoesNotConfirmWithADatabase(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()
	for name, create := range map[string]func(t *testing.T) analyze.Analyzer{
		"badger": func(t *testing.T) analyze.Analyzer {
			return badger.CreateAnalyzer(filepath.Join(t.TempDir(), "gdu.badger"))
		},
		"sqlite": func(t *testing.T) analyze.Analyzer {
			a, err := sqlite.CreateAnalyzer(filepath.Join(t.TempDir(), "gdu.sqlite"))
			require.NoError(t, err)
			return a
		},
	} {
		t.Run(name, func(t *testing.T) {
			simScreen := testapp.CreateSimScreen()
			defer simScreen.Fini()
			ui := CreateUI(testapp.CreateMockedApp(false), simScreen, &bytes.Buffer{}, create(t), &config.Settings{})
			ui.done = make(chan struct{})
			require.NoError(t, ui.AnalyzePath("test_dir", nil))
			<-ui.done
			for _, f := range ui.app.(*testapp.MockedApp).GetUpdateDraws() {
				f()
			}
			ui.scanDuration = 10 * time.Second

			assert.Nil(t, ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'q', 0)))
			assert.False(t, ui.pages.HasPage("confirm"), "the results are saved")

			ui.scanning = true
			ui.scanStart = time.Now().Add(-10 * time.Second)
			assert.True(t, ui.shouldConfirmQuit(), "a running scan is not saved yet")
		})
	}
}
