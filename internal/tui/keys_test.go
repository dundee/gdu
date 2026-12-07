package tui

import (
	"bytes"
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
	"github.com/stretchr/testify/require"
)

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
