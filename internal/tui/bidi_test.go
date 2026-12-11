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

// Hebrew letters, spelled with escapes so that editors which reorder
// right-to-left text cannot hide what the test checks.
const (
	alef   = "\u05d0"
	bet    = "\u05d1"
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
)

// Terminals draw cells left to right in the order they are written, so a
// right-to-left name must reach them already in display order.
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

func createBidiTestUI(t *testing.T, settings *config.Settings) (*UI, *analyze.Dir) {
	t.Helper()
	simScreen := testapp.CreateSimScreen()
	t.Cleanup(simScreen.Fini)

	ui := CreateUI(testapp.CreateMockedApp(true), simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), settings)
	return ui, &analyze.Dir{File: &analyze.File{Usage: 10}}
}
