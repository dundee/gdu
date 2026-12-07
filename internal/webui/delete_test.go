package webui

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/dundee/gdu/v6/internal/config"
	"github.com/dundee/gdu/v6/pkg/fs"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDeleteNodeEndpointRemovesFileAndUpdatesTree(t *testing.T) {
	ui := newTestUI()
	root := makeTree(t)
	scan(t, ui, root)

	srv := httptest.NewServer(ui.routes())
	defer srv.Close()

	path := filepath.Join(root, "big.bin")
	req, err := http.NewRequest(http.MethodDelete, srv.URL+"/api/v1/nodes?path="+url.QueryEscape(path), nil)
	require.NoError(t, err)
	req.Header.Set("X-GDU-Action", ui.actionToken)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()

	require.Equal(t, http.StatusNoContent, resp.StatusCode)
	_, err = os.Stat(path)
	assert.True(t, os.IsNotExist(err), "deleted file still exists: %v", err)

	_, err = ui.findNode(path)
	assert.ErrorIs(t, err, errNotFound)
}

func TestDeleteNodeEndpointTrashModeUsesTrasher(t *testing.T) {
	ui := newTestUI()
	root := makeTree(t)
	scan(t, ui, root)

	var trashedPath string
	ui.trasher = func(item fs.Item) (bool, error) {
		trashedPath = item.GetPath()
		return true, nil
	}

	srv := httptest.NewServer(ui.routes())
	defer srv.Close()

	path := filepath.Join(root, "big.bin")
	req, err := http.NewRequest(
		http.MethodDelete, srv.URL+"/api/v1/nodes?path="+url.QueryEscape(path)+"&mode=trash", nil,
	)
	require.NoError(t, err)
	req.Header.Set("X-GDU-Action", ui.actionToken)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()

	require.Equal(t, http.StatusNoContent, resp.StatusCode)
	assert.Equal(t, path, trashedPath)
	// The trasher stub above does not touch the filesystem, unlike a
	// permanent delete: the file being untouched on disk confirms the
	// permanent-delete codepath was not used instead.
	_, err = os.Stat(path)
	assert.NoError(t, err, "trash mode must not permanently delete the file")

	_, err = ui.findNode(path)
	assert.ErrorIs(t, err, errNotFound)
}

func TestDeleteNodeEndpointReturnsErrorWhenRemoveFuncFails(t *testing.T) {
	ui := newTestUI()
	root := makeTree(t)
	scan(t, ui, root)

	ui.trasher = func(fs.Item) (bool, error) {
		return false, errors.New("trash command failed")
	}

	srv := httptest.NewServer(ui.routes())
	defer srv.Close()

	path := filepath.Join(root, "big.bin")
	req, err := http.NewRequest(
		http.MethodDelete, srv.URL+"/api/v1/nodes?path="+url.QueryEscape(path)+"&mode=trash", nil,
	)
	require.NoError(t, err)
	req.Header.Set("X-GDU-Action", ui.actionToken)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()

	assert.Equal(t, http.StatusInternalServerError, resp.StatusCode)
	_, err = os.Stat(path)
	assert.NoError(t, err, "file must still exist after a failed delete")
}

func TestDeleteNodeEndpointReportsItemLeftInPlaceByTrash(t *testing.T) {
	ui := newTestUI()
	root := makeTree(t)
	scan(t, ui, root)

	// like a trash command that exits 0 without moving the item
	ui.trasher = func(fs.Item) (bool, error) { return false, nil }

	srv := httptest.NewServer(ui.routes())
	defer srv.Close()

	path := filepath.Join(root, "big.bin")
	req, err := http.NewRequest(
		http.MethodDelete, srv.URL+"/api/v1/nodes?path="+url.QueryEscape(path)+"&mode=trash", nil,
	)
	require.NoError(t, err)
	req.Header.Set("X-GDU-Action", ui.actionToken)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()

	assert.Equal(t, http.StatusInternalServerError, resp.StatusCode)
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	assert.Contains(t, string(body), "still there")
	_, err = ui.findNode(path)
	assert.NoError(t, err, "the item stays in the tree")
}

func TestDeleteEndpointRejectsChangedParent(t *testing.T) {
	ui := newTestUI()
	root := makeTree(t)
	scan(t, ui, root)

	outside := t.TempDir()
	victim := filepath.Join(outside, "nested.dat")
	require.NoError(t, os.WriteFile(victim, []byte("keep"), 0o600))
	sub := filepath.Join(root, "sub")
	require.NoError(t, os.RemoveAll(sub))
	if err := os.Symlink(outside, sub); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}

	srv := httptest.NewServer(ui.routes())
	defer srv.Close()
	req, err := http.NewRequest(
		http.MethodDelete,
		srv.URL+"/api/v1/nodes?path="+url.QueryEscape(filepath.Join(sub, "nested.dat")),
		nil,
	)
	require.NoError(t, err)
	req.Header.Set("X-GDU-Action", ui.actionToken)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()

	assert.Equal(t, http.StatusConflict, resp.StatusCode)
	_, err = os.Stat(victim)
	assert.NoError(t, err, "file outside the scanned tree should remain")
}

// TestDeleteEndpointRejectsSwappedAncestor is the same attack one level
// deeper: the symlink replaces a *grandparent* of the target rather than its
// immediate parent. os.Lstat only declines to follow the final component of a
// path, so a check on the parent alone resolves straight through the swapped
// ancestor, sees a real directory, and lets os.RemoveAll delete outside the
// scanned tree. The attacker needs nothing more than for the tested case:
// write access to the scanned root.
func TestDeleteEndpointRejectsSwappedAncestor(t *testing.T) {
	ui := newTestUI()
	root := t.TempDir()

	// root/a/b/victim.txt, scanned while every component is real.
	realA := filepath.Join(root, "a")
	realB := filepath.Join(realA, "b")
	require.NoError(t, os.MkdirAll(realB, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(realB, "victim.txt"), []byte("x"), 0o600))
	scan(t, ui, root)

	// An identically shaped tree outside the scanned root.
	outside := t.TempDir()
	outsideB := filepath.Join(outside, "b")
	require.NoError(t, os.Mkdir(outsideB, 0o700))
	precious := filepath.Join(outsideB, "victim.txt")
	require.NoError(t, os.WriteFile(precious, []byte("precious"), 0o600))

	// Swap the grandparent, not the parent.
	require.NoError(t, os.RemoveAll(realA))
	if err := os.Symlink(outside, realA); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}

	srv := httptest.NewServer(ui.routes())
	defer srv.Close()
	req, err := http.NewRequest(
		http.MethodDelete,
		srv.URL+"/api/v1/nodes?path="+url.QueryEscape(filepath.Join(realB, "victim.txt")),
		nil,
	)
	require.NoError(t, err)
	req.Header.Set("X-GDU-Action", ui.actionToken)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()

	assert.Equal(t, http.StatusConflict, resp.StatusCode)
	_, err = os.Stat(precious)
	assert.NoError(t, err, "file outside the scanned tree should remain")
}

// TestDeleteEndpointStaysIdempotentWhenItemAlreadyGone guards the other side
// of the containment check: os.RemoveAll is a no-op on a path that no longer
// resolves, so an item removed in another window between the scan and the
// delete must not turn into an error.
func TestDeleteEndpointStaysIdempotentWhenItemAlreadyGone(t *testing.T) {
	ui := newTestUI()
	root := makeTree(t)
	scan(t, ui, root)

	target := filepath.Join(root, "big.bin")
	require.NoError(t, os.Remove(target))

	srv := httptest.NewServer(ui.routes())
	defer srv.Close()
	req, err := http.NewRequest(
		http.MethodDelete,
		srv.URL+"/api/v1/nodes?path="+url.QueryEscape(target),
		nil,
	)
	require.NoError(t, err)
	req.Header.Set("X-GDU-Action", ui.actionToken)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()

	assert.Equal(t, http.StatusNoContent, resp.StatusCode)
}

func TestTrashCommandReplacesDefaultTrasher(t *testing.T) {
	before := reflect.ValueOf(newTestUI().trasher).Pointer()

	ui := newTestUIWith(&config.Settings{Delete: config.Delete{TrashCommand: "true"}})

	after := reflect.ValueOf(ui.trasher).Pointer()
	assert.NotEqual(t, before, after, "a trash command should replace the default trasher")
}

func TestDeleteEndpointHonorsNoDelete(t *testing.T) {
	ui := newTestUIWith(&config.Settings{Delete: config.Delete{Disabled: true}})
	root := makeTree(t)
	scan(t, ui, root)

	srv := httptest.NewServer(ui.routes())
	defer srv.Close()
	path := filepath.Join(root, "big.bin")
	req, err := http.NewRequest(http.MethodDelete, srv.URL+"/api/v1/nodes?path="+url.QueryEscape(path), nil)
	require.NoError(t, err)
	req.Header.Set("X-GDU-Action", ui.actionToken)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()

	assert.Equal(t, http.StatusForbidden, resp.StatusCode)
	_, err = os.Stat(path)
	assert.NoError(t, err, "file should remain after rejected delete")
}

func TestDeleteEndpointHonorsActiveFilters(t *testing.T) {
	ui := newTestUI()
	root := makeTree(t)
	// set before scanning: the background goroutines a scan starts read it
	ui.FilteringFiles = true
	scan(t, ui, root)
	t.Setenv("GDU_ALLOW_DELETE_WITH_FILTER", "")

	srv := httptest.NewServer(ui.routes())
	defer srv.Close()
	path := filepath.Join(root, "big.bin")
	req, err := http.NewRequest(http.MethodDelete, srv.URL+"/api/v1/nodes?path="+url.QueryEscape(path), nil)
	require.NoError(t, err)
	req.Header.Set("X-GDU-Action", ui.actionToken)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()

	assert.Equal(t, http.StatusForbidden, resp.StatusCode)
	_, err = os.Stat(path)
	assert.NoError(t, err, "file should remain after rejected delete")
}

func TestDeleteEndpointRejectsAnalysisRoot(t *testing.T) {
	ui := newTestUI()
	root := makeTree(t)
	scan(t, ui, root)

	srv := httptest.NewServer(ui.routes())
	defer srv.Close()
	req, err := http.NewRequest(http.MethodDelete, srv.URL+"/api/v1/nodes?path="+url.QueryEscape(root), nil)
	require.NoError(t, err)
	req.Header.Set("X-GDU-Action", ui.actionToken)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()

	assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
	_, err = os.Stat(root)
	assert.NoError(t, err, "root should remain after rejected delete")
}

func TestDeleteEndpointRejectsRootUnderVirtualRoot(t *testing.T) {
	ui := newTestUI()
	rootA := makeTree(t)
	rootB := makeTree(t)
	require.NoError(t, ui.AnalyzePaths([]string{rootA, rootB}))
	waitDone(t, ui)

	srv := httptest.NewServer(ui.routes())
	defer srv.Close()
	req, err := http.NewRequest(http.MethodDelete, srv.URL+"/api/v1/nodes?path="+url.QueryEscape(rootA), nil)
	require.NoError(t, err)
	req.Header.Set("X-GDU-Action", ui.actionToken)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()

	assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
	_, err = os.Stat(rootA)
	assert.NoError(t, err, "scanned root should remain after rejected delete")
}

func TestDeleteNodeEndpointNotFound(t *testing.T) {
	ui := newTestUI()
	root := makeTree(t)
	scan(t, ui, root)

	srv := httptest.NewServer(ui.routes())
	defer srv.Close()

	missing := filepath.Join(root, "does-not-exist")
	req, err := http.NewRequest(http.MethodDelete, srv.URL+"/api/v1/nodes?path="+url.QueryEscape(missing), nil)
	require.NoError(t, err)
	req.Header.Set("X-GDU-Action", ui.actionToken)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	assert.Equal(t, http.StatusNotFound, resp.StatusCode)
}

func TestDeleteNodeEndpointRejectsArchiveDescendant(t *testing.T) {
	ui := newTestUIWith(&config.Settings{Scan: config.Scan{ArchiveBrowsing: true}})
	root := t.TempDir()
	zipPath := filepath.Join(root, "archive.zip")
	makeZip(t, zipPath)
	scan(t, ui, root)

	srv := httptest.NewServer(ui.routes())
	defer srv.Close()

	entryPath := filepath.Join(zipPath, "inner.txt")
	req, err := http.NewRequest(http.MethodDelete, srv.URL+"/api/v1/nodes?path="+url.QueryEscape(entryPath), nil)
	require.NoError(t, err)
	req.Header.Set("X-GDU-Action", ui.actionToken)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
}

// TestDeleteEndpointAllowsSymlinkPointingOutside guards against the
// containment check being stricter than os.RemoveAll. RemoveAll unlinks a
// final-component symlink rather than following it, so removing a link that
// happens to point outside the scanned tree only ever deletes the link
// itself, which lives inside the tree. Refusing it would make ordinary
// symlinks undeletable in the web UI.
func TestDeleteEndpointAllowsSymlinkPointingOutside(t *testing.T) {
	ui := newTestUI()
	root := makeTree(t)

	outside := t.TempDir()
	target := filepath.Join(outside, "target.txt")
	require.NoError(t, os.WriteFile(target, []byte("keep"), 0o600))

	link := filepath.Join(root, "link")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	scan(t, ui, root)

	srv := httptest.NewServer(ui.routes())
	defer srv.Close()
	req, err := http.NewRequest(
		http.MethodDelete,
		srv.URL+"/api/v1/nodes?path="+url.QueryEscape(link),
		nil,
	)
	require.NoError(t, err)
	req.Header.Set("X-GDU-Action", ui.actionToken)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()

	assert.Equal(t, http.StatusNoContent, resp.StatusCode)
	_, err = os.Lstat(link)
	assert.True(t, os.IsNotExist(err), "the symlink itself should be gone")
	_, err = os.Stat(target)
	assert.NoError(t, err, "its target outside the tree must be untouched")
}
