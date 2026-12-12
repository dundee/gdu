package tui

import (
	"github.com/dundee/gdu/v6/pkg/fs"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

func (ui *UI) onMouse(event *tcell.EventMouse, action tview.MouseAction) (*tcell.EventMouse, tview.MouseAction) {
	if event == nil {
		return nil, action
	}

	// only the listing takes the mouse: not a dialog, the help or the file
	// viewer in front of it
	if front, _ := ui.pages.GetFrontPage(); front != "background" {
		ui.lastLeftClick, ui.lastLeftClickCell = nil, nil
		return nil, action
	}

	// tview's double-click classification only checks timing. Reclassify
	// both click events so a click on a new cell reaches the table, and a
	// subsequent click on that cell can still form a double-click.
	if action == tview.MouseLeftClick || action == tview.MouseLeftDoubleClick {
		action = ui.classifyLeftClick(event)
	}

	// nolint: exhaustive // Why: we don't need to handle all mouse events
	switch action {
	case tview.MouseLeftDoubleClick:
		row, column := ui.table.GetSelection()
		if ui.currentDir == nil {
			// the list of devices
			ui.deviceItemSelected(row, column)
			return nil, action
		}
		if ui.currentDirPath != ui.topDirPath && row == 0 {
			ui.handleLeft()
			return nil, action
		}
		cell := ui.table.GetCell(row, column)
		selectedFile, ok := cell.GetReference().(fs.Item)
		if !ok || selectedFile == nil {
			// an empty directory has no row to open
			return nil, action
		}
		if selectedFile.IsDir() {
			ui.handleRight()
		} else {
			if ui.noViewFile {
				ui.showMessage(" Viewing files is disabled!")
				return nil, action
			}
			ui.showFile()
		}
		return nil, action
	case tview.MouseScrollUp, tview.MouseScrollDown:
		ui.lastLeftClick, ui.lastLeftClickCell = nil, nil
		row, column := ui.table.GetSelection()
		if action == tview.MouseScrollUp && row > 0 {
			row--
		} else if action == tview.MouseScrollDown && row+1 < ui.table.GetRowCount() {
			row++
		}
		ui.table.Select(row, column)
		return nil, action
	}

	return event, action
}

// classifyLeftClick pairs consecutive clicks at the same screen position.
func (ui *UI) classifyLeftClick(event *tcell.EventMouse) tview.MouseAction {
	x, y := event.Position()
	row, _ := ui.table.CellAt(x, y)
	if !ui.table.InRect(x, y) || row < 0 || row >= ui.table.GetRowCount() {
		ui.lastLeftClick, ui.lastLeftClickCell = nil, nil
		return tview.MouseLeftClick
	}
	cell := ui.table.GetCell(row, 0)
	if cell.NotSelectable {
		ui.lastLeftClick, ui.lastLeftClickCell = nil, nil
		return tview.MouseLeftClick
	}
	if previous := ui.lastLeftClick; previous != nil && cell == ui.lastLeftClickCell {
		oldX, oldY := previous.Position()
		selectedRow, _ := ui.table.GetSelection()
		elapsed := event.When().Sub(previous.When())
		if oldX == x && oldY == y && row == selectedRow && elapsed >= 0 && elapsed < tview.DoubleClickInterval {
			ui.lastLeftClick, ui.lastLeftClickCell = nil, nil
			return tview.MouseLeftDoubleClick
		}
	}
	ui.lastLeftClick, ui.lastLeftClickCell = event, cell
	return tview.MouseLeftClick
}
