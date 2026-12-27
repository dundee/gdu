package tui

import (
	"context"
	"log/slog"

	"github.com/dundee/gdu/v6/internal/session"
	"github.com/dundee/gdu/v6/pkg/analyze"
	"github.com/dundee/gdu/v6/pkg/fs"
)

const snapshotReadOnlyMessage = " Snapshots are read-only, use btrfs subvolume delete"

// scanSnapshot scans a skipped subvolume as its own scope, swaps the result
// into the tree in place of the placeholder and shows it.
func (ui *UI) scanSnapshot(placeholder fs.Item) {
	if ui.scanning {
		return
	}
	if !analyze.CanScanSnapshot(placeholder) {
		slog.Warn("cannot scan snapshot, its parent is not held in memory", "path", placeholder.GetPath())
		ui.showMessage(" Scanning snapshots is not supported with --db")
		return
	}

	back := ui.currentDir
	ui.startScan(" Scanning snapshot... ", func(ctx context.Context, observe session.Observer) fs.Item {
		scope, err := ui.session.ScanSnapshot(ctx, placeholder, observe)
		if err != nil {
			return back
		}
		return scope
	})
}
