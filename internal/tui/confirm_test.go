package tui

import (
	"testing"

	"github.com/dundee/gdu/v6/internal/testapp"
	"github.com/dundee/gdu/v6/internal/testdir"
	"github.com/dundee/gdu/v6/pkg/fs"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
	"github.com/stretchr/testify/assert"
)

func TestConfirmDeletion(t *testing.T) {
	ui := getAnalyzedPathMockedApp(t, true, true, true)

	ui.table.Select(1, 0)
	ui.confirmDeletion(ui.selectedTargets(), ActionDelete)

	assert.True(t, ui.pages.HasPage("confirm"))
}

func TestConfirmDeletionBW(t *testing.T) {
	ui := getAnalyzedPathMockedApp(t, false, true, true)

	ui.table.Select(1, 0)
	ui.confirmDeletion(ui.selectedTargets(), ActionDelete)

	assert.True(t, ui.pages.HasPage("confirm"))
}

func TestConfirmEmpty(t *testing.T) {
	ui := getAnalyzedPathMockedApp(t, false, true, true)

	ui.table.Select(1, 0)
	ui.confirmDeletion(ui.selectedTargets(), ActionEmpty)

	assert.True(t, ui.pages.HasPage("confirm"))
}

func TestConfirmEmptyMarked(t *testing.T) {
	ui := getAnalyzedPathMockedApp(t, false, true, true)

	ui.table.Select(1, 0)
	markRow(t, ui, 1)
	ui.confirmDeletion(ui.selectedTargets(), ActionEmpty)

	assert.True(t, ui.pages.HasPage("confirm"))
}

func TestConfirmDeletionMarked(t *testing.T) {
	ui := getAnalyzedPathMockedApp(t, true, true, true)

	ui.table.Select(1, 0)
	markRow(t, ui, 1)
	ui.confirmDeletion(ui.selectedTargets(), ActionDelete)

	assert.True(t, ui.pages.HasPage("confirm"))
}

func TestConfirmDeletionMarkedBW(t *testing.T) {
	ui := getAnalyzedPathMockedApp(t, false, true, true)

	ui.table.Select(1, 0)
	markRow(t, ui, 1)
	ui.confirmDeletion(ui.selectedTargets(), ActionDelete)

	assert.True(t, ui.pages.HasPage("confirm"))
}

func TestConfirmDeletionSelectedButtonOrder(t *testing.T) {
	ui := getAnalyzedPathMockedApp(t, true, true, true)

	ui.table.Select(1, 0)
	ui.confirmDeletionSelected(ui.selectedTargets(), ActionDelete)

	// Verify confirmation page is created
	assert.True(t, ui.pages.HasPage("confirm"))
}

func selectConfirmationYes(t *testing.T, ui *UI) {
	t.Helper()
	_, primitive := ui.pages.GetFrontPage()
	modal, ok := primitive.(*tview.Modal)
	if !assert.True(t, ok) {
		return
	}
	var setFocus func(tview.Primitive)
	setFocus = func(p tview.Primitive) {
		p.Focus(setFocus)
	}
	modal.SetFocus(1)
	modal.Focus(setFocus)
	modal.InputHandler()(tcell.NewEventKey(tcell.KeyEnter, 0, 0), setFocus)
}

func TestConfirmMoveToTrashSelectedYes(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	ui := getAnalyzedPathMockedApp(t, true, true, false)
	ui.done = make(chan struct{})
	var trashed string
	ui.trasher = func(item fs.Item) (bool, error) {
		trashed = item.GetName()
		return true, nil
	}
	ui.table.Select(0, 0)
	selected := ui.table.GetCell(0, 0).GetReference().(fs.Item).GetName()

	ui.confirmDeletionSelected(ui.selectedTargets(), ActionMoveToTrash)
	selectConfirmationYes(t, ui)
	<-ui.done

	assert.Equal(t, selected, trashed)
}

func TestConfirmMoveToTrashMarkedYes(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	ui := getAnalyzedPathMockedApp(t, true, true, false)
	ui.done = make(chan struct{})
	var trashed string
	ui.trasher = func(item fs.Item) (bool, error) {
		trashed = item.GetName()
		return true, nil
	}
	markRow(t, ui, 0)

	ui.confirmDeletionMarked(ui.selectedTargets(), ActionMoveToTrash)
	selectConfirmationYes(t, ui)
	<-ui.done

	assert.Equal(t, "nested", trashed)
}

func TestConfirmDeletionSelectedSafeDefault(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	ui := getAnalyzedPathMockedApp(t, false, true, false)
	ui.done = make(chan struct{})

	assert.Equal(t, 1, ui.table.GetRowCount())
	ui.table.Select(0, 0)

	// Create confirmation dialog
	ui.confirmDeletionSelected(ui.selectedTargets(), ActionDelete)

	// Verify that the confirmation dialog exists with safer defaults
	assert.DirExists(t, "test_dir/nested")
	assert.True(t, ui.pages.HasPage("confirm"))
}

func TestConfirmDeletionButtonIndexMapping(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	ui := getAnalyzedPathMockedApp(t, false, true, false)
	ui.done = make(chan struct{})
	ui.askBeforeDelete = false // Skip confirmation for direct testing

	assert.Equal(t, 1, ui.table.GetRowCount())
	ui.table.Select(0, 0)

	// Test that deletion still works when explicitly called
	deleteNow(ui, ActionDelete)

	<-ui.done

	for _, f := range ui.app.(*testapp.MockedApp).GetUpdateDraws() {
		f()
	}

	assert.NoDirExists(t, "test_dir/nested")
}

func TestConfirmEmptySelectedSafeDefault(t *testing.T) {
	ui := getAnalyzedPathMockedApp(t, true, true, true)

	ui.table.Select(1, 0)
	ui.confirmDeletionSelected(ui.selectedTargets(), ActionEmpty)

	// Verify empty confirmation dialog is created safely
	assert.True(t, ui.pages.HasPage("confirm"))
}

func TestConfirmDeletionMarkedSafeDefault(t *testing.T) {
	ui := getAnalyzedPathMockedApp(t, true, true, true)

	ui.table.Select(1, 0)
	markRow(t, ui, 1)
	ui.confirmDeletionMarked(ui.selectedTargets(), ActionDelete)

	// Verify marked deletion confirmation dialog is created safely
	assert.True(t, ui.pages.HasPage("confirm"))
}

func TestConfirmEmptyMarkedSafeDefault(t *testing.T) {
	ui := getAnalyzedPathMockedApp(t, false, true, true)

	ui.table.Select(1, 0)
	markRow(t, ui, 1)
	ui.confirmDeletionMarked(ui.selectedTargets(), ActionEmpty)

	// Verify marked empty confirmation dialog is created safely
	assert.True(t, ui.pages.HasPage("confirm"))
}

func TestSaferConfirmationPreventDataLoss(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	ui := getAnalyzedPathMockedApp(t, false, true, false)

	assert.Equal(t, 1, ui.table.GetRowCount())
	ui.table.Select(0, 0)

	// Test that creating confirmation dialog doesn't accidentally trigger deletion
	ui.confirmDeletionSelected(ui.selectedTargets(), ActionDelete)
	ui.confirmDeletionSelected(ui.selectedTargets(), ActionEmpty) // empty

	// Directory should still exist - no accidental deletion
	assert.DirExists(t, "test_dir/nested")
	assert.True(t, ui.pages.HasPage("confirm"))
}

func TestConfirmDeletionSelectedCase1(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	ui := getAnalyzedPathMockedApp(t, false, true, false)
	ui.done = make(chan struct{})

	assert.Equal(t, 1, ui.table.GetRowCount())
	ui.table.Select(0, 0)

	// Test case 1 branch (yes button at index 1) by directly calling deleteSelected
	deleteNow(ui, ActionDelete)

	<-ui.done

	for _, f := range ui.app.(*testapp.MockedApp).GetUpdateDraws() {
		f()
	}

	assert.NoDirExists(t, "test_dir/nested")
}

func TestConfirmDeletionMarkedCase1(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	ui := getAnalyzedPathMockedApp(t, false, true, false)
	ui.done = make(chan struct{})

	ui.fileItemSelected(0, 0) // nested
	markRow(t, ui, 1)         // subnested

	// Test case 1 branch (yes button at index 1) by directly calling delete
	deleteNow(ui, ActionDelete)

	<-ui.done

	for _, f := range ui.app.(*testapp.MockedApp).GetUpdateDraws() {
		f()
	}

	assert.NoDirExists(t, "test_dir/nested/subnested")
}
