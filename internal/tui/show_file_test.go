package tui

import (
	"bytes"
	"compress/gzip"
	"testing"

	"github.com/dundee/gdu/v6/internal/config"
	"github.com/dundee/gdu/v6/internal/testanalyze"
	"github.com/dundee/gdu/v6/internal/testapp"
	"github.com/dundee/gdu/v6/internal/testdir"
	"github.com/dundee/gdu/v6/pkg/analyze"
	"github.com/dundee/gdu/v6/pkg/fs"
	"github.com/gdamore/tcell/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/ulikunitz/xz"
)

// An empty file is viewed, empty; it used to fail with EOF.
func TestGetScannerForEmptyString(t *testing.T) {
	r := bytes.NewReader([]byte{})
	s, err := getScanner(r)
	assert.NoError(t, err)
	assert.False(t, s.Scan())
	assert.NoError(t, s.Err())
}

// A line longer than a bufio.Scanner takes is cut instead of ending the view.
func TestGetScannerCutsLongLines(t *testing.T) {
	long := bytes.Repeat([]byte("x"), 100_000)
	r := bytes.NewReader(append(append(long, '\n'), []byte("next")...))
	s, err := getScanner(r)
	require.NoError(t, err)

	var lines []string
	for s.Scan() {
		lines = append(lines, s.Text())
	}
	require.NoError(t, s.Err())
	require.Len(t, lines, 26)
	assert.Len(t, lines[0], maxViewedLine)
	assert.Equal(t, "next", lines[25])
}

// A small file is shown, though shorter than the header gdu reads.
func TestGetScannerForShortFile(t *testing.T) {
	s, err := getScanner(bytes.NewReader([]byte("hi\n")))
	require.NoError(t, err)
	require.True(t, s.Scan())
	assert.Equal(t, "hi", s.Text())
}

func TestGetScannerForPlainString(t *testing.T) {
	r := bytes.NewReader([]byte("hello"))
	s, err := getScanner(r)
	assert.Nil(t, err)

	assert.Equal(t, true, s.Scan())
	assert.Equal(t, "hello", s.Text())
	assert.Equal(t, nil, s.Err())
}

func TestGetScannerForGzipped(t *testing.T) {
	b := bytes.NewBuffer([]byte{})
	w := gzip.NewWriter(b)

	_, err := w.Write([]byte("hello world"))
	assert.Nil(t, err)

	err = w.Close()
	assert.Nil(t, err)

	r := bytes.NewReader(b.Bytes())
	s, err := getScanner(r)
	assert.Nil(t, err)

	assert.Equal(t, true, s.Scan())
	assert.Equal(t, "hello world", s.Text())
	assert.Equal(t, nil, s.Err())
}

func TestGetScannerForBzipped(t *testing.T) {
	r := bytes.NewReader([]byte{
		// bzip2 header
		0x42, 0x5A, 0x68, 0x39,
		// bzip2 compressed data: "hello"
		0x31, 0x41, 0x59, 0x26,
		0x53, 0x59, 0xC1, 0xC0,
		0x80, 0xE2, 0x00, 0x00,
		0x01, 0x41, 0x00, 0x00,
		0x10, 0x02, 0x44, 0xA0,
		0x00, 0x30, 0xCD, 0x00,
		0xC3, 0x46, 0x29, 0x97,
		0x17, 0x72, 0x45, 0x38,
		0x50, 0x90, 0xC1, 0xC0,
		0x80, 0xE2,
	})
	s, err := getScanner(r)
	assert.Nil(t, err)

	assert.Equal(t, true, s.Scan())
	assert.Equal(t, "hello", s.Text())
	assert.Equal(t, nil, s.Err())
}

func TestGetScannerForXzipped(t *testing.T) {
	b := bytes.NewBuffer([]byte{})
	w, err := xz.NewWriter(b)
	assert.Nil(t, err)

	_, err = w.Write([]byte("hello world"))
	assert.Nil(t, err)

	err = w.Close()
	assert.Nil(t, err)

	r := bytes.NewReader(b.Bytes())
	s, err := getScanner(r)
	assert.Nil(t, err)

	assert.Equal(t, true, s.Scan())
	assert.Equal(t, "hello world", s.Text())
	assert.Equal(t, nil, s.Err())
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
