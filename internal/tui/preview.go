package tui

import (
	"github.com/dundee/gdu/v6/pkg/fs"
	"github.com/gdamore/tcell/v2"
)

// enterPreview switches from the scanning progress modal to a read-only,
// point-in-time view of the directory tree discovered so far. The view does not
// auto-refresh: pressing Tab again returns to the progress modal, and entering
// the preview once more takes a fresh snapshot.
func (ui *UI) enterPreview() {
	root := ui.session.Snapshot()
	if root == nil {
		return // nothing scanned yet
	}

	// compute the totals of the partial tree, a copy, so the running scan is
	// left untouched
	root.UpdateStats(false)

	ui.previewing = true
	ui.previewSavedDir = ui.currentDir
	ui.currentDir = root
	ui.markedItems = make(map[fs.Item]struct{})
	ui.ignoredPaths = make(map[string]struct{})
	ui.pages.RemovePage("progress")
	ui.showDir()
	ui.table.Select(0, 0)
	ui.app.SetFocus(ui.table)
}

// exitPreview leaves the mid-scan preview and restores the scanning progress modal.
func (ui *UI) exitPreview() {
	ui.previewing = false
	ui.currentDir = ui.previewSavedDir
	ui.previewSavedDir = nil
	if ui.progressFlex != nil {
		ui.pages.AddPage("progress", ui.progressFlex, true, true)
	}
	ui.app.SetFocus(ui.table)
}

// handlePreviewKeys handles input while a mid-scan preview is shown. Navigation
// and sorting are allowed; destructive or external actions are intentionally
// ignored because the tree is still being built.
func (ui *UI) handlePreviewKeys(key *tcell.EventKey) *tcell.EventKey {
	if ui.pages.HasPage("help") {
		return key
	}

	if key.Key() == tcell.KeyTab || key.Key() == tcell.KeyEsc {
		ui.exitPreview()
		return nil
	}
	if key.Key() == tcell.KeyLeft {
		ui.previewLeft()
		return nil
	}
	if key.Key() == tcell.KeyRight {
		ui.handleRight()
		return nil
	}

	switch typedRune(key) {
	case '?':
		ui.showHelp()
		return nil
	case 'h':
		ui.previewLeft()
		return nil
	case 'l':
		ui.handleRight()
		return nil
	case 's', 'C', 'n', 'M':
		ui.handleSorting(key)
		return nil
	case 'a', 'B', 'c', 'm':
		ui.handleToggles(key)
		return nil
	}

	// up/down/pgup/pgdn and Enter are handled by the table itself
	return key
}

// previewLeft navigates to the parent dir within the preview, or leaves the
// preview when already at its root.
func (ui *UI) previewLeft() {
	if ui.currentDir == nil || ui.currentDir.GetParent() == nil {
		ui.exitPreview()
		return
	}
	ui.fileItemSelected(0, 0)
}
