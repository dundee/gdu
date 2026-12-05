package tui

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dundee/gdu/v6/internal/config"
	"github.com/dundee/gdu/v6/internal/testanalyze"
	"github.com/dundee/gdu/v6/internal/testapp"
	"github.com/dundee/gdu/v6/internal/testdir"
	"github.com/dundee/gdu/v6/pkg/analyze"
	"github.com/dundee/gdu/v6/pkg/fs"
	"github.com/gdamore/tcell/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestShowDevices(t *testing.T) {
	app, simScreen := testapp.CreateTestAppWithSimScreen(50, 50)
	defer simScreen.Fini()

	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{Colors: true, ApparentSize: true}})
	err := ui.ListDevices(getDevicesInfoMock())

	assert.Nil(t, err)

	ui.table.Draw(simScreen)
	simScreen.Show()

	b, _, _ := simScreen.GetContents()

	text := []byte("Device name")
	for i, r := range b[0:11] {
		assert.Equal(t, text[i], r.Bytes[0])
	}
}

func TestShowDevicesBW(t *testing.T) {
	app, simScreen := testapp.CreateTestAppWithSimScreen(50, 50)
	defer simScreen.Fini()

	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{})
	err := ui.ListDevices(getDevicesInfoMock())

	assert.Nil(t, err)

	ui.table.Draw(simScreen)
	simScreen.Show()

	b, _, _ := simScreen.GetContents()

	text := []byte("Device name")
	for i, r := range b[0:11] {
		assert.Equal(t, text[i], r.Bytes[0])
	}
}

func TestDeviceSelected(t *testing.T) {
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(false)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(),
		&config.Settings{Display: config.Display{Colors: true, ApparentSize: true, RelativeSize: true}})
	ui.Analyzer = &testanalyze.MockedAnalyzer{}
	ui.done = make(chan struct{})
	ui.useOldSizeBar = true
	err := ui.ListDevices(getDevicesInfoMock())

	assert.Nil(t, err)
	assert.Equal(t, 3, ui.table.GetRowCount())

	ui.deviceItemSelected(1, 0)

	<-ui.done // wait for analyzer

	for _, f := range ui.app.(*testapp.MockedApp).GetUpdateDraws() {
		f()
	}

	assert.Equal(t, "test_dir", ui.currentDir.GetName())

	assert.Equal(t, 4, ui.table.GetRowCount())
	assert.Contains(t, ui.table.GetCell(0, 0).Text, "ddd")
	assert.Contains(t, ui.table.GetCell(1, 0).Text, "ccc")
}

func TestNilDeviceSelected(t *testing.T) {
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(false)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(),
		&config.Settings{Display: config.Display{Colors: true, ApparentSize: true, RelativeSize: true}})
	ui.Analyzer = &testanalyze.MockedAnalyzer{}
	ui.done = make(chan struct{})
	ui.useOldSizeBar = true

	ui.deviceItemSelected(1, 0)

	assert.Equal(t, 0, ui.table.GetRowCount())
}

func TestAnalyzePath(t *testing.T) {
	ui := getAnalyzedPathMockedApp(t, true, true, true)

	assert.Equal(t, 4, ui.table.GetRowCount())
	assert.Contains(t, ui.table.GetCell(0, 0).Text, "ddd")
}

func TestAnalyzePathBW(t *testing.T) {
	ui := getAnalyzedPathMockedApp(t, false, true, true)

	assert.Equal(t, 4, ui.table.GetRowCount())
	assert.Contains(t, ui.table.GetCell(0, 0).Text, "ddd")
}

func TestCtrlCDuringScanShowsPartialResults(t *testing.T) {
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(false)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{Colors: true, ApparentSize: true}})
	analyzer := &blockingAnalyzer{started: make(chan struct{})}
	ui.Analyzer = analyzer
	ui.done = make(chan struct{})

	assert.NoError(t, ui.AnalyzePath("test_dir", nil))

	key := ui.keyPressed(tcell.NewEventKey(tcell.KeyCtrlC, 0, 0))
	assert.Nil(t, key)
	assert.True(t, ui.scanCancelled)
	<-ui.done
	for _, draw := range app.GetUpdateDraws() {
		draw()
	}

	assert.False(t, ui.scanCancelled)
	assert.False(t, ui.pages.HasPage("progress"))
	assert.Equal(t, "test_dir", ui.currentDir.GetName())
	assert.Equal(t, 4, ui.table.GetRowCount())
}

func TestEscDuringScanShowsPartialResults(t *testing.T) {
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(false)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{Colors: true, ApparentSize: true}})
	// Ctrl+C is configured to quit, so Esc is the only way to keep results
	ui.ctrlCQuits = true
	analyzer := &blockingAnalyzer{started: make(chan struct{})}
	ui.Analyzer = analyzer
	ui.done = make(chan struct{})

	assert.NoError(t, ui.AnalyzePath("test_dir", nil))

	key := ui.keyPressed(tcell.NewEventKey(tcell.KeyEsc, 0, 0))
	assert.Nil(t, key)
	assert.True(t, ui.scanCancelled)
	<-ui.done
	for _, draw := range app.GetUpdateDraws() {
		draw()
	}

	assert.False(t, ui.scanCancelled)
	assert.False(t, ui.pages.HasPage("progress"))
	assert.Equal(t, "test_dir", ui.currentDir.GetName())
	assert.Equal(t, 4, ui.table.GetRowCount())
}

// blockingAnalyzer scans until its scan is cancelled.
type blockingAnalyzer struct {
	testanalyze.MockedAnalyzer
	started chan struct{}
}

func (a *blockingAnalyzer) AnalyzeDir(ctx context.Context, path string, opts analyze.Options) analyze.Node {
	close(a.started)
	<-ctx.Done()
	return a.MockedAnalyzer.AnalyzeDir(ctx, path, opts)
}

// Rescanning a subdirectory puts the new scan in its place, keeping the rest of
// the tree, and shows it.
func TestRescanSubdirectory(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	ui := enterNested(t)
	top := ui.session.Root()
	old := ui.currentDir
	rows, items := ui.table.GetRowCount(), fs.DisplayedItemCount(top)
	require.NoError(t, os.WriteFile("test_dir/nested/added", []byte("added"), 0o600))

	n := drawsQueued(ui)
	ui.rescanDir()
	waitDone(t, ui)
	runDrawsSince(ui, n)

	assert.Same(t, top, ui.session.Root())
	assert.NotSame(t, old, ui.currentDir)
	assert.Equal(t, "nested", ui.currentDir.GetName())
	assert.Same(t, top, ui.currentDir.GetParent())
	assert.Equal(t, "test_dir", ui.topDirPath)
	assert.Equal(t, rows+1, ui.table.GetRowCount())
	assert.Equal(t, items+1, fs.DisplayedItemCount(top))
}

func TestReadAnalysis(t *testing.T) {
	ui := loadOwnedAnalysis(t, "../testdata/test.json",
		config.Display{Colors: true, ApparentSize: true, RelativeSize: true})

	require.NotNil(t, ui.currentDir)
	assert.Equal(t, "gdu", ui.currentDir.GetName())
}

func TestReadAnalysisWithWrongFile(t *testing.T) {
	ui := loadOwnedAnalysis(t, "../testdata/wrong.json", config.Display{Colors: true, ApparentSize: true})

	assert.True(t, ui.pages.HasPage("error"))
}

func loadOwnedAnalysis(t *testing.T, path string, display config.Display) *UI {
	t.Helper()
	app, simScreen := testapp.CreateTestAppWithSimScreen(80, 25)
	defer simScreen.Fini()
	input, err := os.Open(path)
	require.NoError(t, err)
	t.Cleanup(func() {
		if t.Failed() {
			_ = input.Close()
		}
	})

	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: display})
	ui.done = make(chan struct{}, 1)
	ui.ReadAnalysisFile(input)
	waitForOwnedImport(t, ui, input)

	require.True(t, simScreen.HasPendingEvent(), "import did not post a completion event")
	event, ok := simScreen.PollEvent().(*tcell.EventKey)
	require.True(t, ok, "import completion was not a key event")
	capture := app.GetInputCapture()
	require.NotNil(t, capture)
	capture(event)
	assert.False(t, ui.pages.HasPage("progress"))
	return ui
}

func TestReadAnalysisFileClosesOnQuit(t *testing.T) {
	input, writer, err := os.Pipe()
	require.NoError(t, err)
	defer writer.Close()
	t.Cleanup(func() {
		if t.Failed() {
			_ = input.Close()
		}
	})

	app, simScreen := testapp.CreateTestAppWithSimScreen(80, 25)
	defer app.Stop()
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{})
	ui.done = make(chan struct{}, 1)
	ui.ReadAnalysisFile(input)

	quitImportUI(t, ui)
	waitForOwnedImport(t, ui, input)
	assert.False(t, ui.pages.HasPage("error"), "quitting should not show an import error")
}

func TestReadAnalysisDiscardsLateResultOnQuit(t *testing.T) {
	input, writer := io.Pipe()
	defer input.Close()
	defer writer.Close()

	app, screen := testapp.CreateTestAppWithSimScreen(80, 25)
	defer app.Stop()
	ui := CreateUI(app, screen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{})
	ui.done = make(chan struct{}, 1)
	require.NoError(t, ui.ReadAnalysis(input))

	// A pipe write only completes after the loader reads it. Hold EOF until the UI exits.
	write := func(text string) {
		written := make(chan error, 1)
		go func() {
			_, err := io.WriteString(writer, text)
			written <- err
		}()
		select {
		case err := <-written:
			require.NoError(t, err)
		case <-time.After(time.Second):
			t.Fatal("import did not read from the pipe")
		}
	}

	write("{")
	quitImportUI(t, ui)
	write(" ")
	require.NoError(t, writer.Close())
	waitForImportWorker(t, ui)
	assert.False(t, ui.pages.HasPage("error"), "late completion should not show an import error")
}

func TestReadAnalysisDiscardsQueuedResultOnQuit(t *testing.T) {
	app, screen := testapp.CreateTestAppWithSimScreen(80, 25)
	defer app.Stop()
	ui := CreateUI(app, screen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{})
	ui.done = make(chan struct{}, 1)
	require.NoError(t, ui.ReadAnalysis(strings.NewReader("{")))
	waitForImportWorker(t, ui)
	require.True(t, screen.HasPendingEvent(), "import did not post a completion event")
	ready, ok := screen.PollEvent().(*tcell.EventKey)
	require.True(t, ok, "import completion was not a key event")
	app.QueueEvent(tcell.NewEventKey(tcell.KeyCtrlC, 0, tcell.ModNone))
	app.QueueEvent(ready)
	runImportUI(t, ui)
	assert.False(t, ui.pages.HasPage("error"), "queued completion should not show an import error after quit")
}

func quitImportUI(t *testing.T, ui *UI) {
	t.Helper()
	require.NoError(t, ui.screen.PostEvent(tcell.NewEventKey(tcell.KeyCtrlC, 0, tcell.ModNone)))
	runImportUI(t, ui)
}

func runImportUI(t *testing.T, ui *UI) {
	t.Helper()
	runDone := make(chan error, 1)
	go func() {
		runDone <- ui.runUILoop(nil)
	}()

	select {
	case err := <-runDone:
		require.NoError(t, err)
	case <-time.After(time.Second):
		t.Fatal("TUI did not quit on Ctrl+C during import")
	}
}

func waitForOwnedImport(t *testing.T, ui *UI, input *os.File) {
	t.Helper()
	waitForImportWorker(t, ui)
	_, err := input.Stat()
	require.ErrorIs(t, err, os.ErrClosed)
}

func waitForImportWorker(t *testing.T, ui *UI) {
	t.Helper()
	select {
	case <-ui.done:
	case <-time.After(time.Second):
		t.Fatal("import worker did not exit")
	}
}

func TestViewDirContents(t *testing.T) {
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

	res := ui.showFile() // selected item is dir, do nothing
	assert.Nil(t, res)
}

func TestViewFileWithoutCurrentDir(t *testing.T) {
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(true)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{ApparentSize: true}})
	ui.Analyzer = &testanalyze.MockedAnalyzer{}
	ui.done = make(chan struct{})

	res := ui.showFile() // no current directory
	assert.Nil(t, res)
}

func TestViewContentsOfNotExistingFile(t *testing.T) {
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

	ui.table.Select(3, 0)

	selectedFile := ui.table.GetCell(3, 0).GetReference().(fs.Item)
	assert.Equal(t, "aaa", selectedFile.GetName())

	res := ui.showFile()
	assert.Nil(t, res)
}

func TestViewFile(t *testing.T) {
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

	file := ui.showFile()
	assert.True(t, ui.pages.HasPage("file"))

	event := file.GetInputCapture()(tcell.NewEventKey(tcell.KeyRune, 'j', 0))
	assert.Equal(t, 'j', event.Rune())
}

func TestChangeCwd(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()
	cwd := ""

	opt := func(ui *UI) {
		ui.changeCwdFn = func(p string) error {
			cwd = p
			return nil
		}
	}
	app := testapp.CreateMockedApp(true)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{ApparentSize: true}})
	opt(ui)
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
	ui.table.Select(1, 0)
	ui.keyPressed(tcell.NewEventKey(tcell.KeyRight, 'l', 0))

	assert.Equal(t, cwd, "test_dir/nested/subnested")
}

func TestChangeCwdWithErr(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()
	cwd := ""

	opt := func(ui *UI) {
		ui.changeCwdFn = func(p string) error {
			cwd = p
			return errors.New("failed")
		}
	}
	app := testapp.CreateMockedApp(true)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{ApparentSize: true}})
	opt(ui)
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
	ui.table.Select(1, 0)
	ui.keyPressed(tcell.NewEventKey(tcell.KeyRight, 'l', 0))

	assert.Equal(t, cwd, "test_dir/nested/subnested")
}

func TestShowInfo(t *testing.T) {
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

	ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'q', 0))

	assert.False(t, ui.pages.HasPage("info"))
}

func TestShowInfoBW(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(true)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{Colors: true}})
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

	ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'i', 0))

	assert.False(t, ui.pages.HasPage("info"))
}

func TestShowInfoWithHardlinks(t *testing.T) {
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

	files := slices.Collect(ui.currentDir.GetFiles(fs.SortByName, fs.SortAsc))
	nested := files[0].(*analyze.Dir)
	subnested := nested.Files[1].(*analyze.Dir)
	file := subnested.Files[0].(*analyze.File)
	file2 := nested.Files[0].(*analyze.File)
	file.Mli = 1
	file2.Mli = 1

	ui.currentDir.(analyze.Node).UpdateStats(false)

	assert.Equal(t, "test_dir", ui.currentDir.GetName())

	ui.keyPressed(tcell.NewEventKey(tcell.KeyRight, 'l', 0))
	ui.table.Select(1, 0)
	ui.keyPressed(tcell.NewEventKey(tcell.KeyRight, 'l', 0))
	ui.table.Select(1, 0)
	ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'i', 0))

	assert.True(t, ui.pages.HasPage("info"))

	ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'q', 0))

	assert.False(t, ui.pages.HasPage("info"))
}

func TestShowInfoWithoutCurrentDir(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(true)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{ApparentSize: true}})
	ui.done = make(chan struct{})

	// pressing `i` will do nothing
	ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'i', 0))
	assert.False(t, ui.pages.HasPage("info"))
}

func TestExitViewFile(t *testing.T) {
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

	file := ui.showFile()

	assert.True(t, ui.pages.HasPage("file"))

	file.GetInputCapture()(tcell.NewEventKey(tcell.KeyRune, 'q', 0))

	assert.False(t, ui.pages.HasPage("file"))
}

func TestAnalyzePathCreatesProgressBar(t *testing.T) {
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(true)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{Colors: true, ApparentSize: true}})
	ui.Analyzer = &testanalyze.MockedAnalyzer{}
	ui.done = make(chan struct{})
	ui.currentDeviceSize = 1e6
	ui.showDiskProgressBar = true

	err := ui.AnalyzePath("test_dir", nil)
	assert.Nil(t, err)
	assert.NotNil(t, ui.progressBar)

	<-ui.done
	for _, f := range ui.app.(*testapp.MockedApp).GetUpdateDraws() {
		f()
	}
}

func TestAnalyzePathNoProgressBarWhenDisabled(t *testing.T) {
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(true)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{Colors: true, ApparentSize: true}})
	ui.Analyzer = &testanalyze.MockedAnalyzer{}
	ui.done = make(chan struct{})
	ui.currentDeviceSize = 1e6
	ui.showDiskProgressBar = false

	err := ui.AnalyzePath("test_dir", nil)
	assert.Nil(t, err)
	assert.Nil(t, ui.progressBar)

	<-ui.done
	for _, f := range ui.app.(*testapp.MockedApp).GetUpdateDraws() {
		f()
	}
}

func TestAnalyzePathNoProgressBarWhenNoDeviceSize(t *testing.T) {
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(true)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{Colors: true, ApparentSize: true}})
	ui.Analyzer = &testanalyze.MockedAnalyzer{}
	ui.done = make(chan struct{})
	ui.currentDeviceSize = 0
	ui.showDiskProgressBar = true

	err := ui.AnalyzePath("test_dir", nil)
	assert.Nil(t, err)
	assert.Nil(t, ui.progressBar)

	<-ui.done
	for _, f := range ui.app.(*testapp.MockedApp).GetUpdateDraws() {
		f()
	}
}
