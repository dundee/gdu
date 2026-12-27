package webui

import (
	"context"
	"errors"
	"fmt"

	"github.com/dundee/gdu/v6/pkg/analyze"
)

// errSnapshotReadOnly is returned for mutating requests aimed at a snapshot.
var errSnapshotReadOnly = errors.New("snapshots are read-only")

// errSnapshotUnsupported is returned when the tree is not held in memory.
var errSnapshotUnsupported = errors.New("scanning snapshots is not supported with --db")

// openSnapshot scans the skipped btrfs subvolume at path as its own scope the
// first time it is opened, which puts the scanned directory in the tree in
// place of the placeholder. Any other path is left alone, and so is one that
// does not resolve: the caller reports that. The scan runs on the request,
// serialized with other actions by actionMu, and is cancelled when the client
// goes away. The caller does not hold the tree's lock.
func (ui *UI) openSnapshot(ctx context.Context, path string) error {
	if !ui.isUnscannedSnapshot(path) {
		return nil
	}

	ui.actionMu.Lock()
	defer ui.actionMu.Unlock()

	// another request may have scanned it while we waited for the lock
	node, ok := ui.unscannedSnapshot(path)
	if !ok {
		return nil
	}
	if !analyze.CanScanSnapshot(node) {
		return errSnapshotUnsupported
	}
	if _, err := ui.session.ScanSnapshot(ctx, node, nil); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("%w: %w", errSnapshotUnsupported, err)
	}
	ui.treeChanged()
	return nil
}

func (ui *UI) isUnscannedSnapshot(path string) bool {
	_, ok := ui.unscannedSnapshot(path)
	return ok
}

// unscannedSnapshot returns the placeholder at path, when there is one and
// the tree is complete: while it is still built, the placeholder is shown.
func (ui *UI) unscannedSnapshot(path string) (node analyze.Node, ok bool) {
	ui.mu.RLock()
	scanning := ui.scanning
	ui.mu.RUnlock()
	if scanning {
		return nil, false
	}
	defer ui.readTree()()
	item, err := ui.findNode(path)
	if err != nil || !analyze.IsUnscannedSnapshot(item) {
		return nil, false
	}
	node, ok = item.(analyze.Node)
	return node, ok
}
