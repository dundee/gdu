package stdout

import (
	"bytes"
	"io"
	"path/filepath"
	"testing"

	"github.com/dundee/gdu/v6/internal/config"
	"github.com/dundee/gdu/v6/pkg/analyze"
	"github.com/stretchr/testify/assert"
)

// Hebrew words, spelled with escapes so that editors which reorder
// right-to-left text cannot hide what the test checks.
const (
	shalom = "\u05e9\u05dc\u05d5\u05dd" // "peace", stored first letter first
	olam   = "\u05e2\u05d5\u05dc\u05dd" // "world"
	molahs = "\u05dd\u05d5\u05dc\u05e9" // shalom as a terminal must draw it
	malo   = "\u05dd\u05dc\u05d5\u05e2" // olam as a terminal must draw it
)

// Terminals draw characters left to right in the order they are written, so
// a right-to-left name printed to one must already be in display order.
func TestRightToLeftNamesArePrintedInDisplayOrder(t *testing.T) {
	ui, output, dir := createBidiTestUI(t, config.Display{})
	file := &analyze.File{Name: shalom + ".txt", Parent: dir, Usage: 10}
	sub := &analyze.Dir{File: &analyze.File{Name: olam, Parent: dir, Usage: 10}}

	ui.printItem(dir, file)
	ui.printItem(dir, sub)

	assert.Contains(t, output.String(), " "+molahs+".txt\n")
	assert.Contains(t, output.String(), " /"+malo+"\n")
}

func TestRightToLeftPathIsPrintedInDisplayOrder(t *testing.T) {
	ui, output, dir := createBidiTestUI(t, config.Display{})
	file := &analyze.File{Name: shalom, Parent: dir, Usage: 10}

	ui.printItemPath(file)

	want := filepath.Join(string(filepath.Separator)+malo, molahs)
	assert.Contains(t, output.String(), " "+want+"\n")
}

func TestRightToLeftSummaryIsPrintedInDisplayOrder(t *testing.T) {
	ui, output, dir := createBidiTestUI(t, config.Display{})

	ui.printTotalItem(dir)

	assert.Contains(t, output.String(), " "+malo+"\n")
}

func TestRightToLeftSymlinkTargetIsPrintedInDisplayOrder(t *testing.T) {
	ui, output, dir := createBidiTestUI(t, config.Display{SymlinkTarget: true})
	link := &analyze.File{Name: shalom, Parent: dir, Usage: 4, Flag: '@'}
	link.SetSymlinkTarget(olam)

	ui.printItem(dir, link)

	assert.Contains(t, output.String(), " "+molahs+" -> "+malo+"\n")
}

// Output that is no terminal is data for other programs, and terminals such
// as GNOME Terminal reorder right-to-left text themselves.
func TestNoBidiPrintsNamesInStoredOrder(t *testing.T) {
	ui, output, dir := createBidiTestUI(t, config.Display{NoBidi: true})
	file := &analyze.File{Name: shalom + ".txt", Parent: dir, Usage: 10}

	ui.printItem(dir, file)

	assert.Contains(t, output.String(), " "+shalom+".txt\n")
}

func TestBidiIsOffInATerminalThatReordersItself(t *testing.T) {
	clearTerminalEnv(t)
	t.Setenv("KONSOLE_VERSION", "250401")
	output := &bytes.Buffer{}
	ui := CreateStdoutUI(output, io.Discard, analyze.CreateAnalyzer(), &config.Settings{})
	dir := &analyze.Dir{File: &analyze.File{Name: olam, Usage: 10}, BasePath: string(filepath.Separator)}

	ui.printItem(dir, &analyze.File{Name: shalom, Parent: dir, Usage: 10})

	assert.Contains(t, output.String(), " "+shalom+"\n")
}

// createBidiTestUI returns a UI without colours printing to the returned
// buffer, and a directory named olam at the root to put items in.
func createBidiTestUI(t *testing.T, display config.Display) (*UI, *bytes.Buffer, *analyze.Dir) {
	t.Helper()
	clearTerminalEnv(t)
	output := &bytes.Buffer{}
	ui := CreateStdoutUI(output, io.Discard, analyze.CreateAnalyzer(), &config.Settings{Display: display})
	dir := &analyze.Dir{File: &analyze.File{Name: olam, Usage: 10}, BasePath: string(filepath.Separator)}
	return ui, output, dir
}

// clearTerminalEnv hides the terminal gdu's tests run in, which may reorder
// right-to-left text itself.
func clearTerminalEnv(t *testing.T) {
	t.Helper()
	for _, k := range []string{"VTE_VERSION", "KONSOLE_VERSION", "MLTERM"} {
		t.Setenv(k, "")
	}
}
