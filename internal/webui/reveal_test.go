package webui

import (
	"archive/zip"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dundee/gdu/v6/internal/config"
	"github.com/dundee/gdu/v6/pkg/analyze"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Revealing selects the item in its directory where the file manager can,
// and never opens it: opening an .app bundle on macOS launches it.
func TestRevealCommand(t *testing.T) {
	cases := []struct {
		goos     string
		isDir    bool
		wantName string
		wantArgs []string
	}{
		{"darwin", true, "open", []string{"-R", "/tmp/Foo.app"}},
		{"darwin", false, "open", []string{"-R", "/tmp/Foo.app"}},
		{"windows", false, "explorer", []string{"/select,", "/tmp/Foo.app"}},
		{"linux", true, "xdg-open", []string{"/tmp/Foo.app"}},
		{"linux", false, "xdg-open", []string{"/tmp"}},
	}
	for _, c := range cases {
		name, args := revealCommand(c.goos, "/tmp/Foo.app", c.isDir)
		assert.Equal(t, c.wantName, name, c.goos)
		assert.Equal(t, c.wantArgs, args, c.goos)
	}
}

func TestRevealInFileManagerRejectsRelativePath(t *testing.T) {
	assert.EqualError(
		t,
		revealInFileManager("--new-window"),
		`refusing to reveal non-absolute path "--new-window"`,
	)
	assert.EqualError(
		t,
		revealInFileManager("relative/path"),
		`refusing to reveal non-absolute path "relative/path"`,
	)
}

func TestRevealEndpointShowsTheFile(t *testing.T) {
	ui := newTestUI()
	root := makeTree(t)
	scan(t, ui, root)

	var revealed string
	ui.revealPath = func(path string) error {
		revealed = path
		return nil
	}
	srv := httptest.NewServer(ui.routes())
	defer srv.Close()

	body := strings.NewReader(fmt.Sprintf(`{"path":%q}`, filepath.Join(root, "big.bin")))
	req, err := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/reveal", body)
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-GDU-Action", ui.actionToken)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()

	require.Equal(t, http.StatusNoContent, resp.StatusCode)
	assert.Equal(t, filepath.Join(root, "big.bin"), revealed)
}

// makeZip creates a zip archive at path containing a single file entry
// "inner.txt" and returns the temp directory it lives in.
func makeZip(t *testing.T, path string) {
	t.Helper()
	f, err := os.Create(path)
	require.NoError(t, err)
	defer f.Close()

	zw := zip.NewWriter(f)
	w, err := zw.Create("inner.txt")
	require.NoError(t, err)
	_, err = w.Write([]byte("hello"))
	require.NoError(t, err)
	require.NoError(t, zw.Close())
}

// makeNestedZip creates a zip archive at path containing a single file entry
// two levels deep ("subdir/deep.txt") and returns the temp directory it
// lives in.
func makeNestedZip(t *testing.T, path string) {
	t.Helper()
	f, err := os.Create(path)
	require.NoError(t, err)
	defer f.Close()

	zw := zip.NewWriter(f)
	w, err := zw.Create("subdir/deep.txt")
	require.NoError(t, err)
	_, err = w.Write([]byte("hello"))
	require.NoError(t, err)
	require.NoError(t, zw.Close())
}

func TestRevealEndpointShowsTheArchiveOfADeeplyNestedEntry(t *testing.T) {
	ui := newTestUIWith(&config.Settings{Scan: config.Scan{ArchiveBrowsing: true}})
	root := t.TempDir()
	zipPath := filepath.Join(root, "archive.zip")
	makeNestedZip(t, zipPath)
	scan(t, ui, root)

	var revealed string
	ui.revealPath = func(path string) error {
		revealed = path
		return nil
	}
	srv := httptest.NewServer(ui.routes())
	defer srv.Close()

	// deep.txt's parent (subdir) is itself nested inside the archive root,
	// so realPathAncestor must walk up two levels before reaching the
	// archive's own top-level node.
	body := strings.NewReader(fmt.Sprintf(`{"path":%q}`, filepath.Join(zipPath, "subdir", "deep.txt")))
	req, err := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/reveal", body)
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-GDU-Action", ui.actionToken)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()

	require.Equal(t, http.StatusNoContent, resp.StatusCode)
	assert.Equal(t, zipPath, revealed)
}

func TestRevealEndpointShowsTheArchiveOfAnEntry(t *testing.T) {
	ui := newTestUIWith(&config.Settings{Scan: config.Scan{ArchiveBrowsing: true}})
	root := t.TempDir()
	zipPath := filepath.Join(root, "archive.zip")
	makeZip(t, zipPath)
	scan(t, ui, root)

	var revealed string
	ui.revealPath = func(path string) error {
		revealed = path
		return nil
	}
	srv := httptest.NewServer(ui.routes())
	defer srv.Close()

	body := strings.NewReader(fmt.Sprintf(`{"path":%q}`, filepath.Join(zipPath, "inner.txt")))
	req, err := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/reveal", body)
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-GDU-Action", ui.actionToken)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()

	require.Equal(t, http.StatusNoContent, resp.StatusCode)
	assert.Equal(t, zipPath, revealed, "an entry of an archive has no path of its own")
}

func TestRevealEndpointInvalidBody(t *testing.T) {
	ui := newTestUI()
	root := makeTree(t)
	scan(t, ui, root)

	srv := httptest.NewServer(ui.routes())
	defer srv.Close()

	req, err := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/reveal", strings.NewReader("not json"))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-GDU-Action", ui.actionToken)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
}

func TestRevealEndpointRejectsOversizedBody(t *testing.T) {
	ui := newTestUI()
	srv := httptest.NewServer(ui.routes())
	defer srv.Close()

	body := strings.NewReader(`{"path":"` + strings.Repeat("x", maxRevealBodyBytes+1) + `"}`)
	req, err := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/reveal", body)
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-GDU-Action", ui.actionToken)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()

	assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
}

func TestRevealEndpointNotFound(t *testing.T) {
	ui := newTestUI()
	root := makeTree(t)
	scan(t, ui, root)

	srv := httptest.NewServer(ui.routes())
	defer srv.Close()

	body := strings.NewReader(fmt.Sprintf(`{"path":%q}`, filepath.Join(root, "does-not-exist")))
	req, err := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/reveal", body)
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-GDU-Action", ui.actionToken)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	assert.Equal(t, http.StatusNotFound, resp.StatusCode)
}

func TestRevealEndpointNoDirectoryToReveal(t *testing.T) {
	ui := newTestUI()
	// A root that is itself a file has no directory holding it, which
	// gdu knows of
	ui.mu.Lock()
	ui.session.SetRoot(&analyze.File{Name: "onlyfile"})
	ui.topDirPath = "onlyfile"
	ui.mu.Unlock()

	srv := httptest.NewServer(ui.routes())
	defer srv.Close()

	req, err := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/reveal", strings.NewReader(`{"path":"onlyfile"}`))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-GDU-Action", ui.actionToken)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
}

func TestRevealEndpointPropagatesRevealError(t *testing.T) {
	ui := newTestUI()
	root := makeTree(t)
	scan(t, ui, root)
	ui.revealPath = func(string) error { return errors.New("boom") }

	srv := httptest.NewServer(ui.routes())
	defer srv.Close()

	body := strings.NewReader(fmt.Sprintf(`{"path":%q}`, filepath.Join(root, "big.bin")))
	req, err := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/reveal", body)
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-GDU-Action", ui.actionToken)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	assert.Equal(t, http.StatusInternalServerError, resp.StatusCode)
}
