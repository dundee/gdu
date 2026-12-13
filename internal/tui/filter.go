package tui

import (
	"path/filepath"
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/dundee/gdu/v6/pkg/fs"
)

func (ui *UI) rebuildFooter() {
	ui.footer.Clear()
	if ui.filteringInput != nil {
		ui.footer.AddItem(ui.filteringInput, 0, 1, ui.filtering)
	}
	if ui.typeFilteringInput != nil {
		ui.footer.AddItem(ui.typeFilteringInput, 0, 1, ui.typeFiltering)
	}
	ui.footer.AddItem(ui.footerLabel, 0, 5, false)
}

func (ui *UI) hideFilter(input **tview.InputField, value *string, active *bool) {
	*value = ""
	ui.markedItems = make(map[fs.Item]struct{})
	*input = nil
	*active = false
	ui.rebuildFooter()
	ui.app.SetFocus(ui.table)
}

func (ui *UI) showFilter(label string, input **tview.InputField, value *string, active *bool, hide func()) {
	if ui.currentDir == nil {
		return
	}

	if *input == nil {
		ui.markedItems = make(map[fs.Item]struct{})

		field := tview.NewInputField()
		field.SetLabel(label)
		if !ui.UseColors {
			field.SetFieldBackgroundColor(tcell.NewRGBColor(100, 100, 100))
			field.SetFieldTextColor(tcell.NewRGBColor(255, 255, 255))
		}
		field.SetChangedFunc(func(text string) {
			*value = text
			ui.markedItems = make(map[fs.Item]struct{})
			ui.showDir()
		})
		field.SetDoneFunc(func(key tcell.Key) {
			if key == tcell.KeyESC {
				hide()
				ui.showDir()
			} else {
				ui.app.SetFocus(ui.table)
				*active = false
			}
		})

		*input = field
		ui.rebuildFooter()
	}
	ui.app.SetFocus(*input)
	*active = true
}

func (ui *UI) hideFilterInput() {
	ui.hideFilter(&ui.filteringInput, &ui.filterValue, &ui.filtering)
}

func (ui *UI) showFilterInput() {
	ui.showFilter("Name: ", &ui.filteringInput, &ui.filterValue, &ui.filtering, ui.hideFilterInput)
}

func (ui *UI) hideTypeFilterInput() {
	ui.hideFilter(&ui.typeFilteringInput, &ui.typeFilterValue, &ui.typeFiltering)
}

func (ui *UI) showTypeFilterInput() {
	ui.showFilter("Type: ", &ui.typeFilteringInput, &ui.typeFilterValue, &ui.typeFiltering, ui.hideTypeFilterInput)
}

// matchesTypeFilter returns true if the file name matches the type filter.
// Directories always match. Files are matched by extension against the
// comma-separated list in typeFilterValue.
func (ui *UI) matchesTypeFilter(name string, isDir bool) bool {
	if ui.typeFilterValue == "" {
		return true
	}
	if isDir {
		return true
	}

	ext := strings.ToLower(filepath.Ext(name))
	if ext == "" {
		return false
	}
	ext = strings.TrimPrefix(ext, ".")

	for t := range strings.SplitSeq(ui.typeFilterValue, ",") {
		t = strings.TrimPrefix(strings.TrimSpace(strings.ToLower(t)), ".")
		if t != "" && t == ext {
			return true
		}
	}
	return false
}
