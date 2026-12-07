package webui

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dundee/gdu/v6/internal/config"
	"github.com/dundee/gdu/v6/internal/session"
	"github.com/dundee/gdu/v6/internal/testdev"
	"github.com/dundee/gdu/v6/internal/testdir"
	"github.com/dundee/gdu/v6/pkg/analyze"
	"github.com/dundee/gdu/v6/pkg/analyze/badger"
	"github.com/dundee/gdu/v6/pkg/device"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// getAPI requests url of the API with the token of ui, as the page does.
func getAPI(ui *UI, url string) (*http.Response, error) {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set(actionHeader, ui.actionToken)
	return http.DefaultClient.Do(req)
}

func newTestUI() *UI {
	return newTestUIWith(&config.Settings{})
}

// newTestUIWith returns a web UI for the settings s, listening on a free
// port of the loopback unless s says otherwise.
func newTestUIWith(s *config.Settings) *UI {
	if s.Web.Listen == "" {
		s.Web.Listen = "127.0.0.1:0"
	}
	ui, err := CreateUI(io.Discard, analyze.CreateAnalyzer(), s)
	if err != nil {
		panic(err)
	}
	return ui
}

// makeTree creates a temporary directory tree and returns its root path.
func makeTree(t *testing.T) string {
	t.Helper()
	root := t.TempDir()

	require.NoError(t, os.WriteFile(filepath.Join(root, "big.bin"), make([]byte, 4096), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(root, "small.txt"), make([]byte, 16), 0o600))
	sub := filepath.Join(root, "sub")
	require.NoError(t, os.Mkdir(sub, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(sub, "nested.dat"), make([]byte, 1024), 0o600))
	return root
}

// scan analyzes path and waits until the scan and the classification of its
// cleanup candidates are done.
func scan(t *testing.T, ui *UI, path string) {
	t.Helper()
	require.NoError(t, ui.AnalyzePath(path, nil))
	waitClassified(t, ui)
}

func waitClassified(t *testing.T, ui *UI) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if ui.buildStatus().State == "done" && ui.cleanupResult() != nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("scan did not complete in time")
}

func TestStatusEndpoint(t *testing.T) {
	ui := newTestUI()
	root := makeTree(t)
	scan(t, ui, root)

	srv := httptest.NewServer(ui.routes())
	defer srv.Close()

	resp, err := getAPI(ui, srv.URL+"/api/v1/status")
	require.NoError(t, err)
	defer resp.Body.Close()

	var status statusResponse
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&status))
	assert.Equal(t, "done", status.State)
	assert.Equal(t, root, status.RootPath)
	assert.True(t, status.DeleteAllowed, "delete should be allowed for an unfiltered local scan")
}

func TestBrowserCommand(t *testing.T) {
	cases := []struct {
		goos, cmd string
		wantName  string
		wantArgs  []string
	}{
		{"darwin", "", "open", []string{"http://x"}},
		{"windows", "", "rundll32", []string{"url.dll,FileProtocolHandler", "http://x"}},
		{"linux", "", "xdg-open", []string{"http://x"}},
		{"linux", "firefox", "firefox", []string{"http://x"}},
		{"linux", "flatpak run org.mozilla.firefox", "flatpak", []string{"run", "org.mozilla.firefox", "http://x"}},
	}
	for _, c := range cases {
		name, args, err := browserCommand(c.goos, "http://x", c.cmd)
		require.NoError(t, err)
		assert.Equal(t, c.wantName, name)
		assert.Equal(t, c.wantArgs, args)
	}
}

func TestCreateUIDefaultListenAddr(t *testing.T) {
	ui, err := CreateUI(io.Discard, analyze.CreateAnalyzer(), &config.Settings{
		Display: config.Display{Colors: true, ApparentSize: true, RelativeSize: true, SIPrefix: true},
	})
	require.NoError(t, err)
	assert.Equal(t, "localhost:0", ui.listenAddr)
	assert.True(t, ui.UseColors && ui.ShowApparentSize && ui.ShowRelativeSize && ui.UseSIPrefix,
		"display options not propagated to embedded common.UI")
}

func TestListDevicesAndHandleDevices(t *testing.T) {
	ui := newTestUI()

	devices := device.Devices{
		&device.Device{
			Name:       "/dev/sda1",
			MountPoint: "/",
			Fstype:     "ext4",
			Size:       1000,
			Free:       400,
		},
	}
	getter := testdev.DevicesInfoGetterMock{Devices: devices}

	require.NoError(t, ui.ListDevices(getter))

	srv := httptest.NewServer(ui.routes())
	defer srv.Close()

	resp, err := getAPI(ui, srv.URL+"/api/v1/devices")
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)

	var out []deviceJSON
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&out))
	require.Len(t, out, 1)
	d := out[0]
	assert.Equal(t, "/dev/sda1", d.Name)
	assert.Equal(t, "/", d.MountPoint)
	assert.Equal(t, "ext4", d.Fstype)
	assert.EqualValues(t, 1000, d.Size)
	assert.EqualValues(t, 400, d.Free)
}

func TestHandleDevicesEmpty(t *testing.T) {
	ui := newTestUI()

	srv := httptest.NewServer(ui.routes())
	defer srv.Close()

	resp, err := getAPI(ui, srv.URL+"/api/v1/devices")
	require.NoError(t, err)
	defer resp.Body.Close()

	var out []deviceJSON
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&out))
	assert.Empty(t, out)
}

const sampleReport = `
	[1,2,{"progname":"gdu","progver":"development","timestamp":1626806293},
	[{"name":"/home/xxx","mtime":1629333600},
	{"name":"gdu.json","asize":33805233,"dsize":33808384},
	[{"name":"app"},
	{"name":"app.go","asize":4638,"dsize":8192},
	{"name":"app_test.go","asize":4974,"dsize":8192}],
	{"name":"main.go","asize":3205,"dsize":4096,"mtime":1629333600}]]
`

func TestReadAnalysis(t *testing.T) {
	ui := newTestUI()

	require.NoError(t, ui.ReadAnalysis(strings.NewReader(sampleReport)))

	status := ui.buildStatus()
	assert.Equal(t, "done", status.State)
	assert.Equal(t, "/home/xxx", status.RootPath)

	node, err := ui.findNode("/home/xxx")
	require.NoError(t, err)
	assert.Equal(t, "xxx", node.GetName())
	assert.True(t, node.IsDir(), "root should be a directory")
}

func TestReadAnalysisError(t *testing.T) {
	ui := newTestUI()

	err := ui.ReadAnalysis(strings.NewReader("not valid json"))
	require.Error(t, err, "expected error for invalid input")

	status := ui.buildStatus()
	assert.Equal(t, "error", status.State)
	assert.NotEmpty(t, status.Error, "expected non-empty error message in status")
	assert.False(t, ui.scanning, "scanning flag should be cleared after error")
}

func TestReadFromStorage(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	storagePath := t.TempDir() + "/badger"

	// Populate the storage with a stored analysis.
	a := badger.CreateAnalyzer(storagePath)
	dir := a.AnalyzeDir(t.Context(), "test_dir", analyze.Options{})
	dir.UpdateStats(false)
	require.NoError(t, a.Close())

	ui := newTestUI()
	stored := badger.CreateAnalyzer(storagePath)
	t.Cleanup(func() { _ = stored.Close() })
	ui.Analyzer = stored
	require.NoError(t, ui.ReadFromStorage("test_dir"))
	// the classification reads the stored tree in the background, so it has
	// to be over before the test removes the database
	waitClassified(t, ui)

	status := ui.buildStatus()
	assert.Equal(t, "done", status.State)

	node, err := ui.findNode("test_dir")
	require.NoError(t, err)
	assert.Equal(t, "test_dir", node.GetName())
	assert.EqualValues(t, 5, node.GetItemCount())
}

func TestReadFromStorageError(t *testing.T) {
	ui := newTestUI()
	storagePath := t.TempDir() + "/badger"
	ui.Analyzer = (badger.CreateAnalyzer(storagePath))
	// A non-existent path yields a badger read error.
	err := ui.ReadFromStorage("missing_dir")
	assert.ErrorContains(t, err, "holds no analysis of missing_dir")
}

func TestReadFromStorageNeedsDatabase(t *testing.T) {
	err := newTestUI().ReadFromStorage("test_dir")

	assert.ErrorIs(t, err, session.ErrNoDatabase)
}

func TestBuildStatusStates(t *testing.T) {
	// Fresh UI: no topDir yet, not scanning -> reported as scanning.
	ui := newTestUI()
	assert.Equal(t, "scanning", ui.buildStatus().State)

	// Explicit scanning flag.
	ui.mu.Lock()
	ui.scanning = true
	ui.mu.Unlock()
	assert.Equal(t, "scanning", ui.buildStatus().State)
}

func TestStatusJSON(t *testing.T) {
	ui := newTestUI()
	ui.mu.Lock()
	ui.topDirPath = "/tmp/root"
	ui.progress = analyze.Progress{
		CurrentItemName: "current",
		ItemCount:       3,
		TotalUsage:      100,
	}
	ui.mu.Unlock()

	raw := ui.statusJSON()

	var status statusResponse
	require.NoError(t, json.Unmarshal([]byte(raw), &status), "statusJSON produced invalid JSON")
	assert.Equal(t, "/tmp/root", status.RootPath)
	assert.EqualValues(t, 3, status.Progress.ItemCount)
	assert.EqualValues(t, 100, status.Progress.TotalUsage)
	assert.Equal(t, "current", status.Progress.CurrentItem)
}

func TestAnalyzePathWithParent(t *testing.T) {
	ui := newTestUI()
	root := makeTree(t)

	// First scan the root so we have a parent dir in the tree.
	scan(t, ui, root)

	parent, err := ui.findNode(root)
	require.NoError(t, err)

	// Re-scan the "sub" directory into the existing parent. This exercises the
	// parentDir != nil branch: SetParent / RemoveFileByName / AddFile. The
	// re-scanned dir replaces the old child in the parent and keeps the same
	// top-level tree root.
	sub := filepath.Join(root, "sub")
	require.NoError(t, ui.AnalyzePath(sub, parent))
	waitDone(t, ui)

	// The refreshed "sub" child is present in the parent and points back to it.
	child, found := childByName(parent, "sub")
	require.True(t, found, "re-scanned sub not found under parent")
	assert.Equal(t, "sub", child.GetName())
	assert.Equal(t, parent, child.GetParent(), "re-scanned sub should have its parent set to the original root")
	assert.GreaterOrEqual(t, child.GetItemCount(), int64(1), "re-scanned sub should have counted its files")
}

func waitDone(t *testing.T, ui *UI) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if ui.buildStatus().State == "done" {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("scan did not complete in time")
}

func TestHandleStatusHidesDeleteAllowedForRemoteRequest(t *testing.T) {
	ui := newTestUI()
	root := makeTree(t)
	scan(t, ui, root)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/status", nil)
	req.RemoteAddr = "203.0.113.5:12345"
	req.Host = "example.com"
	w := httptest.NewRecorder()
	ui.handleStatus(w, req)

	var status statusResponse
	require.NoError(t, json.NewDecoder(w.Body).Decode(&status))
	assert.False(t, status.DeleteAllowed, "remote requests must never see delete as allowed")
}

func TestWriteNodeErrorDefaultCase(t *testing.T) {
	w := httptest.NewRecorder()
	writeNodeError(w, errors.New("some other failure"))
	assert.Equal(t, http.StatusInternalServerError, w.Code)
}

func TestStatusJSONForClientHidesDeleteForRemote(t *testing.T) {
	msg := `{"state":"done","deleteAllowed":true}`

	out := statusJSONForClient(msg, false)
	var resp statusResponse
	require.NoError(t, json.Unmarshal([]byte(out), &resp))
	assert.False(t, resp.DeleteAllowed)

	assert.Equal(t, msg, statusJSONForClient(msg, true), "local clients see the message unchanged")
	assert.Equal(t, "not json", statusJSONForClient("not json", false), "unparseable payloads pass through unchanged")
}

// errWriter is an http.ResponseWriter whose Write always fails, used to
// exercise writeJSON's encode-error logging path.
type errWriter struct{ header http.Header }

func newErrWriter() *errWriter                 { return &errWriter{header: make(http.Header)} }
func (w *errWriter) Header() http.Header       { return w.header }
func (w *errWriter) Write([]byte) (int, error) { return 0, errors.New("write failed") }
func (w *errWriter) WriteHeader(int)           {}

func TestWriteJSONEncodeError(t *testing.T) {
	assert.NotPanics(t, func() {
		writeJSON(newErrWriter(), http.StatusOK, map[string]string{"a": "b"})
	})
}

func TestScanProgressIsReportedInStatus(t *testing.T) {
	ui := newTestUI()

	ui.observeProgress(session.Progress{Progress: analyze.Progress{
		CurrentItemName: "/scanned/dir", ItemCount: 42, TotalUsage: 4096,
	}})

	progress := ui.buildStatus().Progress
	assert.Equal(t, "/scanned/dir", progress.CurrentItem)
	assert.EqualValues(t, 42, progress.ItemCount)
	assert.EqualValues(t, 4096, progress.TotalUsage)
}

func TestAnalyzePathsEmptyIsNoOp(t *testing.T) {
	ui := newTestUI()
	root := t.TempDir()
	scan(t, ui, root)

	require.NoError(t, ui.AnalyzePaths(nil))
	status := ui.buildStatus()
	assert.Equal(t, scanStateDone, status.State)
	assert.Equal(t, root, status.RootPath)
}
