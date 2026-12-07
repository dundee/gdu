package tui

import (
	"bytes"
	"context"
	"syscall"
	"testing"
	"time"

	"github.com/dundee/gdu/v6/internal/config"
	"github.com/dundee/gdu/v6/internal/testanalyze"
	"github.com/dundee/gdu/v6/internal/testapp"
	"github.com/dundee/gdu/v6/internal/testdir"
	"github.com/dundee/gdu/v6/pkg/analyze"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
	"github.com/stretchr/testify/assert"
)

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

// fakeRunningScan makes ui behave as if a scan were running, and returns the
// context cancelled when the scan is stopped.
func fakeRunningScan(ui *UI) context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	ui.scanning = true
	ui.stopScan = cancel
	return ctx
}
