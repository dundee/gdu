package tui

import (
	"bytes"
	"testing"

	"github.com/dundee/gdu/v6/internal/config"
	"github.com/dundee/gdu/v6/internal/testapp"
	"github.com/dundee/gdu/v6/pkg/analyze"
	"github.com/dundee/gdu/v6/pkg/fs"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestIgnoredEntryStaysIgnoredWhenSortingAndFiltering(t *testing.T) {
	screen := testapp.CreateSimScreen()
	defer screen.Fini()
	ui := CreateUI(testapp.CreateMockedApp(false), screen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{})
	root := &analyze.Dir{File: &analyze.File{Name: "root"}}
	a := &analyze.File{Parent: root, Name: "a.txt", Size: 100, Usage: 100}
	b := &analyze.File{Parent: root, Name: "b.log", Size: 500, Usage: 500}
	root.Files = []fs.Item{a, b}
	ui.currentDir, ui.topDirPath = root, root.GetPath()
	ui.sortBy, ui.sortOrder = nameSortKey, ascOrder
	ui.showDir()

	ignored := func(row int) bool {
		color, _, _ := ui.table.GetCell(row, 0).Style.Decompose()
		return color == tview.Styles.SecondaryTextColor
	}

	ui.table.Select(0, 0)
	ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'I', 0))
	require.Same(t, a, ui.table.GetCell(0, 0).GetReference())
	require.True(t, ignored(0))

	ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'n', 0)) // reverse the name order
	require.Same(t, b, ui.table.GetCell(0, 0).GetReference())
	assert.False(t, ignored(0))
	assert.True(t, ignored(1))
	assert.Contains(t, ui.footerLabel.GetText(true), "500 B")

	ui.typeFilterValue = "log"
	ui.showDir()
	require.Equal(t, 1, ui.table.GetRowCount())
	assert.False(t, ignored(0))

	ui.typeFilterValue = "txt"
	ui.showDir()
	require.Same(t, a, ui.table.GetCell(0, 0).GetReference())
	assert.True(t, ignored(0))
	ui.table.Select(0, 0)
	ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'I', 0))
	assert.False(t, ignored(0))
}

func TestIgnoreCollapsedEntryUsesTheDisplayedBranch(t *testing.T) {
	screen := testapp.CreateSimScreen()
	defer screen.Fini()
	ui := CreateUI(testapp.CreateMockedApp(false), screen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{})
	root := &analyze.Dir{File: &analyze.File{Name: "root"}}
	outer := &analyze.Dir{File: &analyze.File{Parent: root, Name: "outer"}}
	inner := &analyze.Dir{File: &analyze.File{Parent: outer, Name: "inner"}}
	outer.Files = []fs.Item{inner}
	root.Files = []fs.Item{outer}
	ui.currentDir, ui.topDirPath = root, root.GetPath()
	ui.collapsePath = true
	ui.showDir()

	require.Same(t, inner, ui.table.GetCell(0, 0).GetReference())
	ui.table.Select(0, 0)
	ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'I', 0))
	color, _, _ := ui.table.GetCell(0, 0).Style.Decompose()
	assert.Equal(t, tview.Styles.SecondaryTextColor, color)
}
