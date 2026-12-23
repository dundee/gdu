package webui

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"

	"github.com/dundee/gdu/v6/internal/remove"
	"github.com/dundee/gdu/v6/pkg/analyze"
	"github.com/dundee/gdu/v6/pkg/fs"
)

// statusResponse describes the current scan state and display preferences.
type statusResponse struct {
	State            string       `json:"state"` // "scanning" | "done" | "error"
	Error            string       `json:"error,omitempty"`
	RootPath         string       `json:"rootPath"`
	Progress         progressJSON `json:"progress"`
	ShowApparentSize bool         `json:"showApparentSize"`
	ShowRelativeSize bool         `json:"showRelativeSize"`
	UseSIPrefix      bool         `json:"useSIPrefix"`
	DeleteAllowed    bool         `json:"deleteAllowed"`
	// Classifying is set while cleanup candidates are being classified, which
	// starts once a scan is done.
	Classifying bool `json:"classifying"`
}

type progressJSON struct {
	CurrentItem string `json:"currentItem"`
	ItemCount   int64  `json:"itemCount"`
	TotalUsage  int64  `json:"totalUsage"`
}

type deviceJSON struct {
	Name       string `json:"name"`
	MountPoint string `json:"mountPoint"`
	Fstype     string `json:"fstype"`
	Size       int64  `json:"size"`
	Free       int64  `json:"free"`
}

const (
	scanStateDone     = "done"
	scanStateScanning = "scanning"
	scanStateError    = "error"
)

// deleteModeTrash is the ?mode= value for DELETE /api/v1/nodes that moves the
// item to the trash instead of deleting it permanently.
const deleteModeTrash = "trash"

// maxRevealBodyBytes limits reveal requests to 1 MiB.
const maxRevealBodyBytes = 1 << 20

func (ui *UI) buildStatus() statusResponse {
	ui.mu.RLock()
	defer ui.mu.RUnlock()

	state := scanStateDone
	switch {
	case ui.scanErr != nil:
		state = scanStateError
	case ui.scanning:
		state = scanStateScanning
	case ui.session.Root() == nil:
		state = scanStateScanning
	}

	resp := statusResponse{
		State:    state,
		RootPath: ui.topDirPath,
		Progress: progressJSON{
			CurrentItem: ui.progress.CurrentItemName,
			ItemCount:   ui.progress.ItemCount,
			TotalUsage:  ui.progress.TotalUsage,
		},
		ShowApparentSize: ui.ShowApparentSize,
		ShowRelativeSize: ui.ShowRelativeSize,
		UseSIPrefix:      ui.UseSIPrefix,
		Classifying:      ui.classifying.Load(),
	}
	reason, _ := ui.deleteDisabledReason(ui.noDelete, ui.scanning)
	resp.DeleteAllowed = reason == ""
	if ui.scanErr != nil {
		resp.Error = ui.scanErr.Error()
	}
	return resp
}

func (ui *UI) handleStatus(w http.ResponseWriter, r *http.Request) {
	resp := ui.buildStatus()
	if !isLocalRequest(r) {
		resp.DeleteAllowed = false
	}
	writeJSON(w, http.StatusOK, resp)
}

func (ui *UI) handleNodes(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Query().Get("path")
	if err := ui.openSnapshot(r.Context(), path); err != nil {
		writeNodeError(w, err)
		return
	}
	defer ui.readTree()()

	node, err := ui.findNode(path)
	if err != nil {
		writeNodeError(w, err)
		return
	}

	sortBy, order := parseSort(r.URL.Query().Get("sort"), r.URL.Query().Get("order"))
	writeJSON(w, http.StatusOK, buildNodeResponse(node, sortBy, order, ui.cleanupResult()))
}

func (ui *UI) handleTree(w http.ResponseWriter, r *http.Request) {
	if err := ui.openSnapshot(r.Context(), r.URL.Query().Get("path")); err != nil {
		writeNodeError(w, err)
		return
	}
	defer ui.readTree()()
	node, err := ui.findNode(r.URL.Query().Get("path"))
	if err != nil {
		writeNodeError(w, err)
		return
	}
	if r.URL.Query().Get("projection") == "category" {
		res := ui.requireCleanupResult(w)
		if res == nil {
			return
		}
		writeJSON(w, http.StatusOK, buildCategoryTree(node, res))
		return
	}
	writeJSON(w, http.StatusOK, buildTree(node, ui.cleanupResult()))
}

// deleteDisabledReason reports why deletion is currently refused given the
// scan state, or "" (with an unused status) when it is allowed. Shared by
// buildStatus, which only needs the boolean, and handleDeleteNode, which also
// needs the message and HTTP status to report.
func (ui *UI) deleteDisabledReason(noDelete, scanning bool) (reason string, status int) {
	switch {
	case noDelete:
		return "deletion is disabled", http.StatusForbidden
	case ui.IsFilteringFiles() && os.Getenv("GDU_ALLOW_DELETE_WITH_FILTER") != "1":
		return "deletion is disabled while filters are active", http.StatusForbidden
	case scanning:
		return "deletion is unavailable while scanning", http.StatusConflict
	default:
		return "", 0
	}
}

func (ui *UI) handleDeleteNode(w http.ResponseWriter, r *http.Request) {
	ui.actionMu.Lock()
	defer ui.actionMu.Unlock()

	ui.mu.RLock()
	noDelete := ui.noDelete
	scanning := ui.scanning
	ui.mu.RUnlock()
	if reason, status := ui.deleteDisabledReason(noDelete, scanning); reason != "" {
		writeError(w, status, reason)
		return
	}

	unlock := ui.readTree()
	node, err := ui.findNode(r.URL.Query().Get("path"))
	unlock()
	if err != nil {
		writeNodeError(w, err)
		return
	}
	if analyze.InSnapshotScope(node) {
		writeError(w, http.StatusForbidden, errSnapshotReadOnly.Error())
		return
	}
	mode := remove.ModeRemove
	if r.URL.Query().Get("mode") == deleteModeTrash {
		mode = remove.ModeTrash
	}
	deleter := remove.NewDeleter(ui.scannedRoots(),
		remove.WithTrash(ui.trasher), remove.WithTreeLock(ui.session.TreeLock()))
	parent := node.GetParent()
	if err := deleter.Check(parent, node, mode); err != nil {
		writeRemoveError(w, err)
		return
	}

	removed, err := ui.removeNode(func(dir, item fs.Item) error {
		return deleter.Delete(dir, item, mode)
	}, parent, node)
	if err != nil {
		writeRemoveError(w, err)
		return
	}
	if !removed {
		// a trash command may succeed and leave the item in place
		writeError(w, http.StatusInternalServerError, "the item is still there after moving it to the trash")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (ui *UI) handleReveal(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxRevealBodyBytes)
	var body struct {
		Path string `json:"path"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	unlock := ui.readTree()
	node, err := ui.findNode(body.Path)
	unlock()
	if err != nil {
		writeNodeError(w, err)
		return
	}
	// an entry of a browsed archive has no path of its own: show the
	// archive file
	target := realPathAncestor(node)
	if !target.IsDir() && target.GetParent() == nil {
		writeError(w, http.StatusBadRequest, "path has no directory to reveal")
		return
	}
	if err := ui.revealPath(target.GetPath()); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// writeRemoveError reports a failed or refused deletion.
func writeRemoveError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, remove.ErrRelocated):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, remove.ErrRefused):
		writeError(w, http.StatusBadRequest, err.Error())
	default:
		writeError(w, http.StatusInternalServerError, err.Error())
	}
}

func writeNodeError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errOutsideRoot):
		writeError(w, http.StatusForbidden, err.Error())
	case errors.Is(err, errSnapshotUnsupported):
		writeError(w, http.StatusNotImplemented, err.Error())
	case errors.Is(err, errNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	default:
		writeError(w, http.StatusInternalServerError, err.Error())
	}
}

func (ui *UI) handleDevices(w http.ResponseWriter, _ *http.Request) {
	ui.mu.RLock()
	devices := ui.devices
	ui.mu.RUnlock()

	out := make([]deviceJSON, 0, len(devices))
	for _, d := range devices {
		out = append(out, deviceJSON{
			Name:       d.Name,
			MountPoint: d.MountPoint,
			Fstype:     d.Fstype,
			Size:       d.Size,
			Free:       d.Free,
		})
	}
	writeJSON(w, http.StatusOK, out)
}

// handleEvents streams scan status updates using Server-Sent Events.
func (ui *UI) handleEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	local := isLocalRequest(r)

	ch, last := ui.hub.subscribe()
	defer ui.hub.unsubscribe(ch)

	// send current state immediately on connect
	if last == "" {
		last = ui.statusJSON()
	}
	if _, err := fmt.Fprintf(w, "data: %s\n\n", statusJSONForClient(last, local)); err != nil {
		return
	}
	flusher.Flush()

	for {
		select {
		case <-r.Context().Done():
			return
		case msg, open := <-ch:
			if !open {
				return
			}
			if _, err := fmt.Fprintf(w, "data: %s\n\n", statusJSONForClient(msg, local)); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

// statusJSONForClient adjusts a broadcast status payload for one SSE
// subscriber: the hub broadcasts a single shared message to every client, but
// deleteAllowed must read false for remote clients since requireLocalAction
// rejects their action requests regardless of what this message reports.
func statusJSONForClient(msg string, local bool) string {
	if local {
		return msg
	}
	var resp statusResponse
	if err := json.Unmarshal([]byte(msg), &resp); err != nil {
		return msg
	}
	resp.DeleteAllowed = false
	data, err := json.Marshal(resp)
	if err != nil {
		return msg
	}
	return string(data)
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		slog.Warn("webui: encoding response", "err", err)
	}
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}
