package tui

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/dundee/gdu/v6/internal/config"
	"github.com/dundee/gdu/v6/internal/testapp"
	"github.com/dundee/gdu/v6/pkg/analyze"
	"github.com/dundee/gdu/v6/pkg/fs"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// createSnapshotUI builds a tree by hand: a plain file plus an unscanned
// snapshot placeholder that points at a real directory holding one file.
func createSnapshotUI(t *testing.T) (*UI, *analyze.Dir, *analyze.Dir) {
	t.Helper()
	root := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(root, "snap"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "snap", "inside"), make([]byte, 8192), 0o644))

	top := &analyze.Dir{
		File:     &analyze.File{Name: filepath.Base(root)},
		BasePath: filepath.Dir(root),
		Files:    fs.Files{},
	}
	top.AddFile(&analyze.File{Name: "plain", Size: 4096, Usage: 4096, Parent: top})
	placeholder := &analyze.Dir{
		File:  &analyze.File{Name: "snap", Flag: 'S', Parent: top},
		Files: fs.Files{},
	}
	top.AddFile(placeholder)
	top.UpdateStats(false)

	simScreen := testapp.CreateSimScreen()
	t.Cleanup(simScreen.Fini)
	ui := CreateUI(testapp.CreateMockedApp(true), simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{})
	ui.done = make(chan struct{})
	ui.session.SetRoot(top)
	ui.topDirPath = top.GetPath()
	ui.currentDir = top
	ui.showDir()
	return ui, top, placeholder
}

func selectRowOf(t *testing.T, ui *UI, name string) {
	t.Helper()
	for row := range ui.table.GetRowCount() {
		if item, ok := ui.table.GetCell(row, 0).GetReference().(fs.Item); ok && item.GetName() == name {
			ui.table.Select(row, 0)
			return
		}
	}
	t.Fatalf("row %s not found", name)
}

func enterSnapshot(t *testing.T, ui *UI) {
	t.Helper()
	selectRowOf(t, ui, "snap")
	row, column := ui.table.GetSelection()
	ui.fileItemSelected(row, column)
	<-ui.done
	for _, draw := range ui.app.(*testapp.MockedApp).GetUpdateDraws() {
		draw()
	}
}

func TestEnterUnscannedSnapshotScansScope(t *testing.T) {
	ui, top, placeholder := createSnapshotUI(t)
	sizeBefore := top.GetUsage()
	require.True(t, analyze.IsUnscannedSnapshot(placeholder))

	enterSnapshot(t, ui)

	assert.Equal(t, "snap", ui.currentDir.GetName())
	assert.NotSame(t, placeholder, ui.currentDir)
	assert.Equal(t, rune('S'), ui.currentDir.GetFlag())
	assert.Greater(t, ui.currentDir.GetUsage(), int64(0))
	assert.False(t, analyze.IsUnscannedSnapshot(ui.currentDir))
	assert.Same(t, top, ui.currentDir.GetParent())
	assert.False(t, ui.pages.HasPage("progress"))

	// the parent total is unchanged and the scope is in the tree
	assert.Equal(t, sizeBefore, top.GetUsage())
	found := false
	for item := range top.GetFiles(fs.SortByName, fs.SortAsc) {
		found = found || item == ui.currentDir
	}
	assert.True(t, found)

	// going back up lands on the parent
	ui.handleLeft()
	assert.Same(t, top, ui.currentDir)
	assert.Equal(t, sizeBefore, ui.currentDir.GetUsage())
}

func TestDeleteRefusedInSnapshotScope(t *testing.T) {
	ui, _, _ := createSnapshotUI(t)
	enterSnapshot(t, ui)

	selectRowOf(t, ui, "inside")
	ui.askBeforeDelete = false
	ui.handleDelete(ActionDelete)

	assert.False(t, ui.pages.HasPage("deleting"))
	assert.FileExists(t, filepath.Join(ui.currentDir.GetPath(), "inside"))
}

func TestDeleteRefusedOnSnapshotRow(t *testing.T) {
	ui, _, _ := createSnapshotUI(t)
	selectRowOf(t, ui, "snap")
	ui.askBeforeDelete = true

	ui.handleDelete(ActionDelete)

	assert.False(t, ui.pages.HasPage("confirm"))
}
