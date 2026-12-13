package tui

import (
	"bytes"
	"runtime"
	"strings"
	"testing"

	"github.com/dundee/gdu/v6/internal/config"
	"github.com/dundee/gdu/v6/internal/testapp"
	"github.com/dundee/gdu/v6/pkg/analyze"
	"github.com/stretchr/testify/assert"
)

// Hebrew letters, spelled with escapes so that editors which reorder
// right-to-left text cannot hide what the test checks.
const (
	alef   = "\u05d0"
	bet    = "\u05d1"
	gimel  = "\u05d2"
	shin   = "\u05e9"
	lamed  = "\u05dc"
	vav    = "\u05d5"
	finMem = "\u05dd"
	ayin   = "\u05e2"
	qamats = "\u05b8" // vowel mark, combines with the letter before it

	shalom = shin + lamed + vav + finMem // "peace", stored first letter first
	olam   = ayin + vav + lamed + finMem // "world"
	molahs = finMem + vav + lamed + shin // shalom as a terminal must draw it
	malo   = finMem + lamed + vav + ayin // olam as a terminal must draw it

	marhaba = "\u0645\u0631\u062d\u0628\u0627" // Arabic "hello"
	abhram  = "\u0627\u0628\u062d\u0631\u0645" // marhaba as a terminal must draw it
)

// Terminals draw cells left to right in the order they are written, so a
// right-to-left name must reach them already in display order. The expected
// values are what GNU FriBidi 1.0.16 gives for a left-to-right paragraph.
func TestRightToLeftNamesAreDrawnInDisplayOrder(t *testing.T) {
	tests := []struct {
		desc  string
		input string
		want  string
	}{
		{"plain", shalom, molahs},
		{"with extension", shalom + ".txt", molahs + ".txt"},
		{"number keeps its digit order", shalom + " 2024", "2024 " + molahs},
		{"latin then two hebrew words", "report " + shalom + " " + olam + ".pdf",
			"report " + malo + " " + molahs + ".pdf"},
		{"vowel mark stays after its letter", shin + qamats + lamed, lamed + shin + qamats},
		{"brackets are mirrored", alef + " (" + bet + ")", "(" + bet + ") " + alef},
		{"number then extension", shalom + " 001.jpg", "001 " + molahs + ".jpg"},
		{"number glued to the word", shalom + "2024.pdf", "2024" + molahs + ".pdf"},
		{"decimal number", shalom + " 1.5.txt", "1.5 " + molahs + ".txt"},
		{"percent after a number", shalom + " 50%.txt", "50% " + molahs + ".txt"},
		{"currency before a number", shalom + " $5.txt", "$5 " + molahs + ".txt"},
		{"plus between numbers", shalom + " 1+2.txt", "1+2 " + molahs + ".txt"},
		// FriBidi also gives the Arabic letters their joined forms, which is
		// the terminal's job; only the order is compared
		{"arabic digits with a separator", marhaba + " \u0661\u0662,\u0663\u0664.txt",
			"\u0661\u0662,\u0663\u0664 " + abhram + ".txt"},
		{"angle bracket is mirrored", alef + " <" + bet + ">", bet + "> " + alef + ">"},
		{"guillemets are mirrored", alef + " \u00ab" + bet + "\u00bb " + gimel,
			gimel + " \u00ab" + bet + "\u00bb " + alef},
		{"each line is ordered on its own", shalom + "\n" + olam, molahs + "\n" + malo},
		{"latin only is unchanged", "Aaa (bbb) 12.txt", "Aaa (bbb) 12.txt"},
	}

	for _, tt := range tests {
		t.Run(tt.desc, func(t *testing.T) {
			ui, parent := createBidiTestUI(t, &config.Settings{})
			file := &analyze.File{Name: tt.input, Parent: parent, Usage: 10}

			row := ui.formatFileRow(file, rowMaxima{usage: 10, size: 0}, false, false)
			assert.Truef(t, strings.HasSuffix(row, tt.want), "row %q should end with %q", row, tt.want)
		})
	}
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
	if runtime.GOOS == "windows" {
		assert.Equal(t, `C:\`+molahs+`\`+malo, ui.displayPath(`C:\`+shalom+`\`+olam))
	}
}

// Outside Windows a backslash is an ordinary character of a name, so the
// name is ordered as a whole.
func TestBackslashInNameIsNoSeparator(t *testing.T) {
	ui, _ := createBidiTestUI(t, &config.Settings{})

	assert.Equal(t, malo+`\`+molahs, ui.displayName(shalom+`\`+olam))
	if runtime.GOOS != "windows" {
		assert.Equal(t, "/"+malo+`\`+molahs, ui.displayPath("/"+shalom+`\`+olam))
	}
}

func TestOnlyRightToLeftTextNeedsReordering(t *testing.T) {
	assert.False(t, mayHaveRightToLeft("\u65e5\u672c\u8a9e \U0001f600 \u2014 \u00e9t\u00e9.txt"))
	assert.True(t, mayHaveRightToLeft("a"+shalom))
	assert.True(t, mayHaveRightToLeft("abc\u202e"))
}

func TestTerminalsThatReorderThemselvesAreDetected(t *testing.T) {
	env := func(kv ...string) func(string) string {
		return func(k string) string {
			for i := 0; i < len(kv); i += 2 {
				if kv[i] == k {
					return kv[i+1]
				}
			}
			return ""
		}
	}

	assert.True(t, terminalReordersBidi(env("VTE_VERSION", "7600")))
	assert.False(t, terminalReordersBidi(env("VTE_VERSION", "5202")), "VTE before 0.58 has no bidi")
	assert.True(t, terminalReordersBidi(env("KONSOLE_VERSION", "250401")))
	assert.True(t, terminalReordersBidi(env("MLTERM", "3.9.3")))
	assert.False(t, terminalReordersBidi(env("TERM", "xterm-256color")))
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
	ui, parent := createBidiTestUI(t, &config.Settings{TUI: config.TUI{NoBidi: true}})
	file := &analyze.File{Name: shalom + ".txt", Parent: parent, Usage: 10}

	row := ui.formatFileRow(file, rowMaxima{usage: 10}, false, false)
	assert.Truef(t, strings.HasSuffix(row, shalom+".txt"), "row %q should end with %q", row, shalom+".txt")
}

// Direction controls are dropped even where gdu leaves the ordering to the
// terminal, which would obey them: "invoice<RLO>fdp.exe" would show as a PDF.
func TestNoBidiStillDropsDirectionalControls(t *testing.T) {
	ui, _ := createBidiTestUI(t, &config.Settings{TUI: config.TUI{NoBidi: true}})

	assert.Equal(t, "invoicefdp.exe", ui.displayName("invoice\u202efdp.exe"))
	assert.Equal(t, "/tmp/invoicefdp.exe", ui.displayPath("/tmp/invoice\u202efdp.exe"))
	assert.Equal(t, shalom, ui.displayName("\u2067"+shalom+"\u2069"))
}

// Explicit direction controls are dropped rather than obeyed: a name such as
// "invoice<RLO>fdp.exe" must not pass for a PDF in a tool that deletes files.
func TestVisualOrderIgnoresDirectionalControls(t *testing.T) {
	// RIGHT-TO-LEFT OVERRIDE ... POP DIRECTIONAL FORMATTING
	assert.Equal(t, "x abc", visualOrder("x \u202eabc\u202c"))
	assert.Equal(t, "invoicefdp.exe", visualOrder("invoice\u202efdp.exe"))
}

// clearTerminalEnv hides the terminal gdu's tests run in, which may reorder
// right-to-left text itself.
func clearTerminalEnv(t *testing.T) {
	t.Helper()
	for _, k := range []string{"VTE_VERSION", "KONSOLE_VERSION", "MLTERM"} {
		t.Setenv(k, "")
	}
}
