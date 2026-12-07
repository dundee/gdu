package tui

import (
	"bytes"
	"errors"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/dundee/gdu/v6/internal/config"
	"github.com/dundee/gdu/v6/internal/testanalyze"
	"github.com/dundee/gdu/v6/internal/testapp"
	"github.com/dundee/gdu/v6/internal/testdir"
	"github.com/dundee/gdu/v6/pkg/analyze"
	"github.com/dundee/gdu/v6/pkg/device"
	"github.com/dundee/gdu/v6/pkg/fs"
	"github.com/gdamore/tcell/v2"
	"github.com/stretchr/testify/assert"
)

type devicesInfoGetterErrMock struct{}

func (m devicesInfoGetterErrMock) GetDevicesInfo() (device.Devices, error) {
	return nil, fmt.Errorf("failed getting devices")
}

func (m devicesInfoGetterErrMock) GetMounts() (device.Devices, error) {
	return nil, fmt.Errorf("failed getting mounts")
}

func TestMoveLeftRight(t *testing.T) {
	t.Chdir(t.TempDir())

	fin := testdir.CreateTestDir()
	defer fin()
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(false)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{Colors: true, ApparentSize: true}})
	ui.done = make(chan struct{})
	ui.browseParentDirs = true
	err := ui.AnalyzePath("test_dir", nil)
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
