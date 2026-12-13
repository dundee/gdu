package tui

import (
	"bytes"
	"testing"
	"testing/synctest"
	"time"

	"github.com/dundee/gdu/v6/internal/config"
	"github.com/dundee/gdu/v6/internal/testanalyze"
	"github.com/dundee/gdu/v6/internal/testapp"
	"github.com/dundee/gdu/v6/internal/testdir"
	"github.com/dundee/gdu/v6/pkg/analyze"
	"github.com/dundee/gdu/v6/pkg/fs"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func doubleClick(ui *UI) {
	ui.table.SetRect(0, 0, 80, 24)
	x, y, _, _ := ui.table.GetInnerRect()
	row, _ := ui.table.GetSelection()
	offset, _ := ui.table.GetOffset()
	ui.onMouse(tcell.NewEventMouse(x, y+row-offset, 0, 0), tview.MouseLeftClick)
	ui.onMouse(tcell.NewEventMouse(x, y+row-offset, 0, 0), tview.MouseLeftDoubleClick)
}

func TestDoubleClick(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(false)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{Colors: true, ApparentSize: true}})
	ui.done = make(chan struct{})
	err := ui.AnalyzePath("test_dir", nil)
	assert.Nil(t, err)

	<-ui.done // wait for analyzer

	for _, f := range ui.app.(*testapp.MockedApp).GetUpdateDraws() {
		f()
	}

	ui.table.Select(0, 0)
	assert.Equal(t, "test_dir", ui.currentDir.GetName())

	doubleClick(ui)
	assert.Equal(t, "nested", ui.currentDir.GetName())

	doubleClick(ui)
	assert.Equal(t, "test_dir", ui.currentDir.GetName())

	// show file content
	ui.keyPressed(tcell.NewEventKey(tcell.KeyRight, 'l', 0))
	ui.table.Select(2, 0)
	selectedFile := ui.table.GetCell(2, 0).GetReference().(fs.Item)
	assert.Equal(t, selectedFile.GetName(), "file2")
	doubleClick(ui)
	assert.True(t, ui.pages.HasPage("file"))
}

func TestRapidClickOnDifferentRowsDoesNotOpenPreviousRow(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()
	screen := testapp.CreateSimScreen()
	require.NoError(t, screen.Init())
	defer screen.Fini()
	screen.SetSize(80, 24)
	app := testapp.CreateMockedApp(false)
	ui := CreateUI(app, screen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{})
	ui.done = make(chan struct{})
	require.NoError(t, ui.AnalyzePath("test_dir/nested", nil))
	<-ui.done
	for _, f := range app.GetUpdateDraws() {
		f()
	}
	ui.table.SetRect(0, 0, 80, 24)
	ui.table.Draw(screen)

	itemRow := func(name string) int {
		for row := range ui.table.GetRowCount() {
			if item, ok := ui.table.GetCell(row, 0).GetReference().(fs.Item); ok && item.GetName() == name {
				return row
			}
		}
		t.Fatalf("item %q not found", name)
		return 0
	}
	directoryRow, fileRow := itemRow("subnested"), itemRow("file2")
	// Use the actual table handler to apply undiscarded clicks.
	click := func(row int, action tview.MouseAction) {
		x, y, _ := ui.table.GetCell(row, 0).GetLastPosition()
		event, action := ui.onMouse(tcell.NewEventMouse(x, y, 0, 0), action)
		if event != nil {
			ui.table.MouseHandler()(action, event, func(tview.Primitive) {})
		}
	}

	click(directoryRow, tview.MouseLeftClick)
	row, _ := ui.table.GetSelection()
	require.Equal(t, directoryRow, row)

	// tview classifies this as a double-click based on timing alone. It
	// should select the file instead of opening the previous directory.
	click(fileRow, tview.MouseLeftDoubleClick)
	require.Equal(t, "nested", ui.currentDir.GetName())
	row, _ = ui.table.GetSelection()
	require.Equal(t, fileRow, row)
	require.False(t, ui.pages.HasPage("file"))

	// tview reset its timer after the double-click, so the third event
	// arrives as a single click. The same-position pair opens the file.
	click(fileRow, tview.MouseLeftClick)
	require.True(t, ui.pages.HasPage("file"))
}

func TestDoubleClickDoesNotReuseStaleListingCell(t *testing.T) {
	screen := testapp.CreateSimScreen()
	defer screen.Fini()
	app := testapp.CreateMockedApp(false)
	ui := CreateUI(app, screen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{})
	ui.table.SetRect(0, 0, 80, 24)
	ui.table.SetCell(0, 0, tview.NewTableCell("old"))
	ui.table.Select(0, 0)
	x, y, _, _ := ui.table.GetInnerRect()
	ui.onMouse(tcell.NewEventMouse(x, y, 0, 0), tview.MouseLeftClick)
	ui.table.SetCell(0, 0, tview.NewTableCell("new"))
	event := tcell.NewEventMouse(x, y, 0, 0)
	got, action := ui.onMouse(event, tview.MouseLeftDoubleClick)
	require.Same(t, event, got)
	require.Equal(t, tview.MouseLeftClick, action)
}

func TestClickOnNonSelectableRowBreaksPendingPair(t *testing.T) {
	screen := testapp.CreateSimScreen()
	defer screen.Fini()
	app := testapp.CreateMockedApp(false)
	ui := CreateUI(app, screen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{})
	ui.table.SetRect(0, 0, 80, 24)
	ui.table.SetCell(0, 0, tview.NewTableCell("item"))
	ui.table.SetCell(1, 0, tview.NewTableCell("divider").SetSelectable(false))
	ui.table.Select(0, 0)
	x, y, _, _ := ui.table.GetInnerRect()

	item := tcell.NewEventMouse(x, y, 0, 0)
	_, action := ui.onMouse(item, tview.MouseLeftClick)
	require.Equal(t, tview.MouseLeftClick, action)
	divider := tcell.NewEventMouse(x, y+1, 0, 0)
	event, action := ui.onMouse(divider, tview.MouseLeftDoubleClick)
	require.Same(t, divider, event)
	require.Equal(t, tview.MouseLeftClick, action)

	// Reuse the event's timestamp to hold elapsed time at zero. The
	// divider is what must break the pair, not a delay or selection change.
	event, action = ui.onMouse(item, tview.MouseLeftDoubleClick)
	require.Same(t, item, event)
	require.Equal(t, tview.MouseLeftClick, action)
}

func TestDoubleClickNoViewFile(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(false)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{Colors: true, ApparentSize: true}})
	ui.done = make(chan struct{})
	err := ui.AnalyzePath("test_dir", nil)
	assert.Nil(t, err)

	<-ui.done // wait for analyzer

	for _, f := range ui.app.(*testapp.MockedApp).GetUpdateDraws() {
		f()
	}

	ui.keyPressed(tcell.NewEventKey(tcell.KeyRight, 'l', 0))
	ui.table.Select(2, 0)
	ui.noViewFile = true
	previousHeaderText := ui.header.GetText(false)

	synctest.Test(t, func(t *testing.T) {
		queued := len(app.GetUpdateDraws())
		doubleClick(ui)
		assert.False(t, ui.pages.HasPage("file"))
		assert.Equal(t, " Viewing files is disabled!", ui.header.GetText(false))

		// Advance the fake clock and wait for showMessage to queue its redraw.
		time.Sleep(messageTimeout)
		synctest.Wait()
		for _, f := range app.GetUpdateDraws()[queued:] {
			f()
		}

		assert.Equal(t, previousHeaderText, ui.header.GetText(false))
	})
}

func TestScroll(t *testing.T) {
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

	ui.onMouse(tcell.NewEventMouse(0, 0, 0, 0), tview.MouseScrollDown)
	row, _ := ui.table.GetSelection()
	assert.Equal(t, row, 1)

	ui.onMouse(tcell.NewEventMouse(0, 0, 0, 0), tview.MouseScrollUp)
	row, _ = ui.table.GetSelection()
	assert.Equal(t, row, 0)
}

func TestScrollWhenPageOpened(t *testing.T) {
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

	// open confirm dialog
	ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'd', 0))

	ui.onMouse(tcell.NewEventMouse(0, 0, 0, 0), tview.MouseScrollDown)
	row, _ := ui.table.GetSelection()
	// scrolling does nothing
	assert.Equal(t, 0, row)
}

func TestEmptyEvent(t *testing.T) {
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(true)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{Colors: true, ApparentSize: true}})

	event, action := ui.onMouse(nil, tview.MouseMove)
	assert.True(t, event == nil)
	assert.Equal(t, action, tview.MouseMove)
}

func TestMouseMove(t *testing.T) {
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(true)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{Colors: true, ApparentSize: true}})

	event, action := ui.onMouse(tcell.NewEventMouse(0, 0, 0, 0), tview.MouseMove)
	assert.True(t, event != nil)
	assert.Equal(t, action, tview.MouseMove)
}

// A double-click in the list of devices chooses the device; it used to panic.
func TestDoubleClickChoosesDevice(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()
	app := testapp.CreateMockedApp(false)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{})
	ui.Analyzer = &testanalyze.MockedAnalyzer{}
	ui.done = make(chan struct{})
	assert.NoError(t, ui.ListDevices(getDevicesInfoMock()))
	ui.table.Select(1, 0)

	doubleClick(ui)

	<-ui.done
	for _, f := range ui.app.(*testapp.MockedApp).GetUpdateDraws() {
		f()
	}
	assert.Equal(t, "test_dir", ui.currentDir.GetName())
}

// A double-click in an empty directory does nothing; it used to panic.
func TestDoubleClickInEmptyDirectory(t *testing.T) {
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()
	app := testapp.CreateMockedApp(false)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{})
	ui.done = make(chan struct{})
	assert.NoError(t, ui.AnalyzePath(t.TempDir(), nil))
	<-ui.done
	for _, f := range ui.app.(*testapp.MockedApp).GetUpdateDraws() {
		f()
	}

	assert.NotPanics(t, func() {
		doubleClick(ui)
	})
}

// While the file viewer is open, the mouse does not reach the listing behind
// it, which used to open another viewer.
func TestMouseIgnoredUnderFileViewer(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()
	app := testapp.CreateMockedApp(false)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{})
	ui.done = make(chan struct{})
	assert.NoError(t, ui.AnalyzePath("test_dir/nested", nil))
	<-ui.done
	for _, f := range ui.app.(*testapp.MockedApp).GetUpdateDraws() {
		f()
	}
	for row := range ui.table.GetRowCount() {
		if item, ok := ui.table.GetCell(row, 0).GetReference().(fs.Item); ok && item.GetName() == "file2" {
			ui.table.Select(row, 0)
		}
	}
	doubleClick(ui)
	assert.True(t, ui.pages.HasPage("file"))
	row, _ := ui.table.GetSelection()

	ui.onMouse(tcell.NewEventMouse(0, 0, 0, 0), tview.MouseScrollUp)
	doubleClick(ui)

	after, _ := ui.table.GetSelection()
	assert.Equal(t, row, after)
}
