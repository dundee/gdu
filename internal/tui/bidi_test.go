package tui

import (
	"bytes"
	"strings"
	"testing"

	"github.com/dundee/gdu/v6/internal/config"
	"github.com/dundee/gdu/v6/internal/testapp"
	"github.com/dundee/gdu/v6/pkg/analyze"
	"github.com/stretchr/testify/assert"
)

// Hebrew words, spelled with escapes so that editors which reorder
// right-to-left text cannot hide what the test checks. The ordering itself
// is tested in internal/rtl.
const (
	shalom = "\u05e9\u05dc\u05d5\u05dd" // "peace", stored first letter first
	olam   = "\u05e2\u05d5\u05dc\u05dd" // "world"
	molahs = "\u05dd\u05d5\u05dc\u05e9" // shalom as a terminal must draw it
	malo   = "\u05dd\u05dc\u05d5\u05e2" // olam as a terminal must draw it
)

// Terminals draw cells left to right in the order they are written, so a
// right-to-left name must reach them already in display order. The expected
// values are what GNU FriBidi 1.0.16 gives for a left-to-right paragraph.
func TestRightToLeftNameIsDrawnInDisplayOrder(t *testing.T) {
	ui, parent := createBidiTestUI(t, &config.Settings{})
	file := &analyze.File{Name: shalom + " 001.jpg", Parent: parent, Usage: 10}

	row := ui.formatFileRow(file, rowMaxima{usage: 10}, false, false)
	want := "001 " + molahs + ".jpg"
	assert.Truef(t, strings.HasSuffix(row, want), "row %q should end with %q", row, want)
}

func TestRightToLeftDirectoryNameIsDrawnInDisplayOrder(t *testing.T) {
	ui, parent := createBidiTestUI(t, &config.Settings{})
	dir := &analyze.Dir{File: &analyze.File{Name: shalom, Parent: parent, Usage: 10}}

	row := ui.formatFileRow(dir, rowMaxima{usage: 10}, false, false)
	assert.Truef(t, strings.HasSuffix(row, "/"+molahs), "row %q should end with %q", row, "/"+molahs)
}

// A path must keep reading from the root on the left; only the letters of
// each right-to-left directory name are reordered.
func TestRightToLeftPathKeepsDirectoryOrder(t *testing.T) {
	ui, _ := createBidiTestUI(t, &config.Settings{})

	assert.Equal(t, "/home/"+molahs+"/"+malo+"/a.txt",
		ui.displayPath("/home/"+shalom+"/"+olam+"/a.txt"))
}

func TestBidiIsOffInATerminalThatReordersItself(t *testing.T) {
	clearTerminalEnv(t)
	t.Setenv("VTE_VERSION", "7600")
	simScreen := testapp.CreateSimScreen()
	t.Cleanup(simScreen.Fini)
	ui := CreateUI(testapp.CreateMockedApp(true), simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{})

	assert.Equal(t, shalom, ui.displayName(shalom))
}

func TestRightToLeftSymlinkAndTargetAreDrawnInDisplayOrder(t *testing.T) {
	ui, parent := createBidiTestUI(t, &config.Settings{})
	ui.UseColors = false
	ui.showSymlinkTarget = true
	link := &analyze.File{Name: shalom, Parent: parent, Usage: 4, Flag: '@'}
	link.SetSymlinkTarget(olam + "/" + shalom)

	row := ui.formatFileRow(link, rowMaxima{usage: 10}, false, false)
	want := molahs + "[-::] -> " + malo + "/" + molahs
	assert.Truef(t, strings.HasSuffix(row, want), "row %q should end with %q", row, want)
}

func createBidiTestUI(t *testing.T, settings *config.Settings) (*UI, *analyze.Dir) {
	t.Helper()
	clearTerminalEnv(t)
	simScreen := testapp.CreateSimScreen()
	t.Cleanup(simScreen.Fini)

	ui := CreateUI(testapp.CreateMockedApp(true), simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), settings)
	return ui, &analyze.Dir{File: &analyze.File{Usage: 10}}
}

// Terminals such as GNOME Terminal and Konsole reorder right-to-left text
// themselves, so gdu must be able to leave it alone for them.
func TestNoBidiLeavesNamesInStoredOrder(t *testing.T) {
	ui, parent := createBidiTestUI(t, &config.Settings{Display: config.Display{NoBidi: true}})
	file := &analyze.File{Name: shalom + ".txt", Parent: parent, Usage: 10}

	row := ui.formatFileRow(file, rowMaxima{usage: 10}, false, false)
	assert.Truef(t, strings.HasSuffix(row, shalom+".txt"), "row %q should end with %q", row, shalom+".txt")
}

// clearTerminalEnv hides the terminal gdu's tests run in, which may reorder
// right-to-left text itself.
func clearTerminalEnv(t *testing.T) {
	t.Helper()
	for _, k := range []string{"VTE_VERSION", "KONSOLE_VERSION", "MLTERM"} {
		t.Setenv(k, "")
	}
}
