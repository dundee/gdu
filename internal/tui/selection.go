package tui

import (
	"log/slog"

	"github.com/dundee/gdu/v6/pkg/device"
	"github.com/dundee/gdu/v6/pkg/fs"
)

func (ui *UI) fileItemSelected(row, column int) {
	if ui.currentDir == nil {
		return // Add this check to handle nil case
	}

	selectedDirCell := ui.table.GetCell(row, column)

	// Check if the selectedDirCell is nil before using it
	if selectedDirCell == nil || selectedDirCell.GetReference() == nil {
		return
	}

	selectedDir := selectedDirCell.GetReference().(fs.Item)
	if selectedDir == nil || !selectedDir.IsDir() {
		return
	}

	origDir := ui.currentDir
	ui.currentDir = selectedDir
	ui.hideFilterInput()
	ui.hideTypeFilterInput()
	ui.markedItems = make(map[fs.Item]struct{})
	ui.ignoredPaths = make(map[string]struct{})
	ui.showDir()

	// while previewing a mid-scan snapshot there is no stable top dir to anchor
	// the "select last visited" logic to, so just render the navigated dir
	if ui.previewing {
		return
	}

	if row != 0 || origDir.GetPath() == ui.topDirPath {
		return
	}

	// we are going up in the directory tree, select the last visited directory
	if origDir.GetParent() != nil {
		nestedDir := origDir
		for nestedDir.GetParent() != nil {
			if selectedDir.GetName() == nestedDir.GetParent().GetName() {
				index := ui.indexOf(nestedDir)
				if index >= 0 {
					if ui.currentDir.GetPath() != ui.topDirPath {
						index++
					}
					ui.table.Select(index, 0)
				}
				break
			}
			nestedDir = nestedDir.GetParent()
		}
	}
}

// indexOf returns the position of dir among the entries of the current
// directory, as listed, or -1. Scanned roots can share a name, so the paths are
// compared too.
func (ui *UI) indexOf(dir fs.Item) int {
	defer ui.readTree()()
	sortBy, sortOrder := ui.getSortParams()
	i := 0
	for item := range ui.currentDir.GetFiles(sortBy, sortOrder) {
		if item.GetName() == dir.GetName() && item.GetPath() == dir.GetPath() {
			return i
		}
		i++
	}
	return -1
}

func (ui *UI) deviceItemSelected(row, column int) {
	var err error
	selectedDevice, ok := ui.table.GetCell(row, column).GetReference().(*device.Device)
	if !ok {
		return
	}

	// every mount, not only the devices listed: tmpfs, overlay, network
	// and FUSE filesystems below the device are not part of it either
	mounts, err := ui.getter.GetMounts()
	if err != nil {
		slog.Warn("listing mounts", "err", err)
		mounts = ui.devices
	}
	ui.IgnoreOtherDevices(device.GetNestedMountpointsPaths(selectedDevice.MountPoint, mounts))

	ui.resetSorting()

	ui.currentDeviceSize = selectedDevice.Size
	err = ui.AnalyzePath(selectedDevice.MountPoint, nil)
	if err != nil {
		ui.showErr("Error analyzing device", err)
	}
}
