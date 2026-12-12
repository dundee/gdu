package tui

import (
	"github.com/dundee/gdu/v6/internal/rtl"
	"github.com/rivo/tview"
)

// displayName prepares a file name for a tview cell: in display order,
// unless the terminal reorders right-to-left text itself, and escaped.
func (ui *UI) displayName(name string) string {
	if !ui.noBidi {
		name = rtl.VisualOrder(name)
	}
	return tview.Escape(name)
}

// displayPath is displayName for a path, whose segments are ordered each on
// its own.
func (ui *UI) displayPath(path string) string {
	if !ui.noBidi {
		path = rtl.VisualOrderPath(path)
	}
	return tview.Escape(path)
}
