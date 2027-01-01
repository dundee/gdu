package stdout

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/dundee/gdu/v6/internal/common"
	"github.com/dundee/gdu/v6/pkg/analyze"
	"github.com/dundee/gdu/v6/pkg/fs"
)

func (ui *UI) printAnalyzedDir(dir fs.Item) {
	switch {
	case ui.top > 0:
		ui.printTopFiles(dir)
	case ui.depth > 0:
		ui.printDirWithDepth(dir, 0)
	case ui.summarize:
		ui.printTotalItem(dir)
	default:
		ui.showDir(dir)
	}
}

// sortSettings honors the config, the displayed size metric and --reverse-sort.
func (ui *UI) sortSettings() (fs.SortBy, fs.SortOrder) {
	sortOrder := fs.ParseSortOrder(ui.configuredOrder)
	if ui.reverseSort {
		if sortOrder == fs.SortAsc {
			sortOrder = fs.SortDesc
		} else {
			sortOrder = fs.SortAsc
		}
	}

	sortBy := fs.ParseSortBy(ui.configuredSortBy)
	if sortBy == fs.SortBySize && ui.ShowApparentSize {
		sortBy = fs.SortByApparentSize
	}

	return sortBy, sortOrder
}

func (ui *UI) showDir(dir fs.Item) {
	sort, sortOrder := ui.sortSettings()

	for file := range dir.GetFiles(sort, sortOrder) {
		ui.printItem(dir, file)
	}
}

// printTopFiles ranks by the displayed size metric regardless of the
// configured sorting, because --top selects the largest files.
func (ui *UI) printTopFiles(file fs.Item) {
	sortBy := fs.SortBySize
	if ui.ShowApparentSize {
		sortBy = fs.SortByApparentSize
	}
	collected := analyze.CollectTopFiles(file, ui.top, sortBy)
	for _, file := range collected {
		ui.printItemPath(file)
	}
}

func (ui *UI) printTotalItem(file fs.Item) {
	var lineFormat string
	if ui.UseColors {
		lineFormat = "%20s %s\n"
	} else {
		lineFormat = "%9s %s\n"
	}

	var size int64
	if ui.ShowApparentSize {
		size = file.GetSize()
	} else {
		size = file.GetUsage()
	}

	fmt.Fprintf(
		ui.output,
		lineFormat,
		ui.formatSize(size),
		file.GetName(),
	)
}

// printItem prints one row of a directory listing. parent is the directory
// being listed, which decides how the item is labelled; it may be nil.
func (ui *UI) printItem(parent, file fs.Item) {
	var lineFormat string
	if ui.showItemCnt {
		if ui.UseColors {
			lineFormat = "%s %23s %25s %s\n"
		} else {
			lineFormat = "%s %9s %11s %s\n"
		}
	} else {
		if ui.UseColors {
			lineFormat = "%s %23s %s\n"
		} else {
			lineFormat = "%s %9s %s\n"
		}
	}

	var size int64
	if ui.ShowApparentSize {
		size = file.GetSize()
	} else {
		size = file.GetUsage()
	}

	name := analyze.ItemDisplayName(parent, file)
	if file.IsDir() {
		// a scanned root is labelled with its absolute path, which already
		// reads as a path and must not gain another leading separator
		if !analyze.IsVirtualRootDir(parent) {
			name = "/" + name
		}
		name = ui.blue.Sprint(name)
	}

	// Append symlink target with cyan name (like ls --color)
	if ui.showSymlinkTarget {
		if si, ok := file.(fs.SymlinkItem); ok {
			if target := si.GetSymlinkTarget(); target != "" {
				name = ui.cyan.Sprint(file.GetName()) + " -> " + target
			}
		}
	}

	if ui.showItemCnt {
		fmt.Fprintf(
			ui.output,
			lineFormat,
			string(file.GetFlag()),
			ui.formatSize(size),
			ui.formatCount(fs.DisplayedItemCount(file)),
			name,
		)
		return
	}

	fmt.Fprintf(
		ui.output,
		lineFormat,
		string(file.GetFlag()),
		ui.formatSize(size),
		name,
	)
}

func (ui *UI) printItemPath(file fs.Item) {
	var lineFormat string
	if ui.UseColors {
		lineFormat = "%20s %s\n"
	} else {
		lineFormat = "%9s %s\n"
	}

	var size int64
	if ui.ShowApparentSize {
		size = file.GetSize()
	} else {
		size = file.GetUsage()
	}

	if file.IsDir() {
		fmt.Fprintf(ui.output,
			lineFormat,
			ui.formatSize(size),
			ui.blue.Sprint(file.GetPath()))
	} else {
		fmt.Fprintf(ui.output,
			lineFormat,
			ui.formatSize(size),
			file.GetPath())
	}
}

func (ui *UI) printDirWithDepth(dir fs.Item, currentDepth int) {
	// Print current directory
	ui.printItemPath(dir)

	// If we haven't reached the max depth, print contents
	if currentDepth < ui.depth && dir.IsDir() {
		files := dir.GetFiles(ui.sortSettings())

		// Print all files at this depth level
		for file := range files {
			if file.IsDir() {
				// Recurse into subdirectories
				ui.printDirWithDepth(file, currentDepth+1)
			} else {
				// Print regular files
				ui.printItemPath(file)
			}
		}
	}
}

// emptyRow returns a carriage return followed by width spaces, which blanks
// a progress line.
func emptyRow(width int) string {
	return "\r" + strings.Repeat(" ", width)
}

func (ui *UI) formatCount(count int64) string {
	val, unit := common.SplitCount(count)
	return ui.red.Sprint(val) + unit
}

func (ui *UI) formatSize(size int64) string {
	val, unit := ui.sizeParts(size)
	return ui.orange.Sprint(val) + unit
}

// sizeParts keeps the colour codes out of the width of a size.
func (ui *UI) sizeParts(size int64) (value, unit string) {
	if ui.noPrefix {
		return strconv.FormatInt(size, 10), ""
	}
	if formatted, ok := ui.FormatBlockSize(size); ok {
		return formatted, ""
	}
	if ui.fixedBase > 0 {
		val := float64(size) / ui.fixedBase
		return strconv.FormatFloat(val, 'f', 1, 64), ui.fixedSuffix
	}
	return common.SplitSize(size, ui.UseSIPrefix)
}
