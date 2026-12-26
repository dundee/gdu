package tui

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/dundee/gdu/v6/internal/config"
	"github.com/dundee/gdu/v6/internal/testanalyze"
	"github.com/dundee/gdu/v6/internal/testapp"
	"github.com/dundee/gdu/v6/pkg/analyze"
	"github.com/dundee/gdu/v6/pkg/fs"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
	"github.com/stretchr/testify/assert"
)

type errorExportItem struct {
	*analyze.Dir
	err error
}

func (item errorExportItem) EncodeJSON(io.Writer, bool, fs.JSONAttributes) error {
	return item.err
}

func TestConfirmExport(t *testing.T) {
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(true)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{ApparentSize: true}})
	ui.done = make(chan struct{})
	ui.Analyzer = &testanalyze.MockedAnalyzer{}

	ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'E', 0))

	assert.True(t, ui.pages.HasPage("export"))

	ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'n', 0))
	ui.keyPressed(tcell.NewEventKey(tcell.KeyEnter, 0, 0))

	assert.True(t, ui.pages.HasPage("export"))
}

func TestExportAnalysis(t *testing.T) {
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

	ui.exportAnalysis()

	assert.True(t, ui.pages.HasPage("exporting"))

	<-ui.done

	assert.FileExists(t, "export.json")
	err := os.Remove("export.json")
	assert.NoError(t, err)

	for _, f := range ui.app.(*testapp.MockedApp).GetUpdateDraws() {
		f()
	}
}

func TestExportAnalysisKeepsExistingFileOnEncodeError(t *testing.T) {
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()
	app := testapp.CreateMockedApp(true)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{ApparentSize: true}})
	ui.done = make(chan struct{})
	ui.exportName = filepath.Join(t.TempDir(), "export.json")
	const previous = `[1,2,{"progname":"gdu"},[{"name":"previous"}]]`
	if !assert.NoError(t, os.WriteFile(ui.exportName, []byte(previous), 0o600)) {
		return
	}
	ui.session.SetRoot(errorExportItem{err: errors.New("encode failed")})

	ui.exportAnalysis()
	<-ui.done

	for _, draw := range app.GetUpdateDraws() {
		draw()
	}
	assert.True(t, ui.pages.HasPage("error"))
	got, err := os.ReadFile(ui.exportName)
	assert.NoError(t, err)
	assert.Equal(t, previous, string(got))
}

func TestExportAnalysisEsc(t *testing.T) {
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

	form := ui.confirmExport()
	formInputFn := form.GetInputCapture()

	assert.True(t, ui.pages.HasPage("export"))

	formInputFn(tcell.NewEventKey(tcell.KeyEsc, 0, 0))

	assert.False(t, ui.pages.HasPage("export"))
}

func TestExportAnalysisWithName(t *testing.T) {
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

	form := ui.confirmExport()
	// formInputFn := form.GetInputCapture()
	item := form.GetFormItemByLabel("File name")
	inputFn := item.(*tview.InputField).InputHandler()

	// send 'n' to input
	inputFn(tcell.NewEventKey(tcell.KeyRune, 'n', 0), nil)
	assert.Equal(t, "export.jsonn", ui.exportName)

	assert.True(t, ui.pages.HasPage("export"))

	form.GetButton(0).InputHandler()(tcell.NewEventKey(tcell.KeyEnter, 0, 0), nil)

	assert.True(t, ui.pages.HasPage("exporting"))

	<-ui.done

	assert.FileExists(t, "export.jsonn")
	err := os.Remove("export.jsonn")
	assert.NoError(t, err)

	for _, f := range ui.app.(*testapp.MockedApp).GetUpdateDraws() {
		f()
	}
}

func TestExportAnalysisWithoutRights(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can write to a file without write permission")
	}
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

	dir := t.TempDir()
	exportPath := filepath.Join(dir, "export.json")

	_, err := os.Create(exportPath)
	assert.NoError(t, err)
	err = os.Chmod(exportPath, 0)
	assert.NoError(t, err)
	err = os.Chmod(dir, 0o555)
	assert.NoError(t, err)
	defer func() {
		err = os.Chmod(dir, 0o755)
		assert.NoError(t, err)
	}()

	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(true)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{ApparentSize: true}})
	ui.done = make(chan struct{})
	ui.exportName = exportPath
	ui.Analyzer = &testanalyze.MockedAnalyzer{}
	ui.currentDir = currentDir
	ui.session.SetRoot(parentDir)

	ui.exportAnalysis()

	<-ui.done

	for _, f := range ui.app.(*testapp.MockedApp).GetUpdateDraws() {
		f()
	}

	assert.True(t, ui.pages.HasPage("error"))
}