package webui

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/dundee/gdu/v6/pkg/analyze"
	"github.com/dundee/gdu/v6/pkg/fs"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNodesEndpoint(t *testing.T) {
	ui := newTestUI()
	root := makeTree(t)
	scan(t, ui, root)

	srv := httptest.NewServer(ui.routes())
	defer srv.Close()

	resp, err := getAPI(ui, srv.URL+"/api/v1/nodes?path="+url.QueryEscape(root))
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)

	var node nodeResponse
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&node))

	assert.True(t, node.Node.IsDir, "root node should be a directory")
	assert.Len(t, node.Breadcrumbs, 1)
	require.Len(t, node.Children, 3)
	// Default sort is by disk usage descending. Assert the returned order is
	// monotonically non-increasing rather than depending on fixture specifics
	// (sparse files can have near-zero disk usage regardless of apparent size).
	for i := 1; i < len(node.Children); i++ {
		assert.GreaterOrEqualf(t, node.Children[i-1].Usage, node.Children[i].Usage,
			"children not sorted by usage desc: %+v", node.Children)
	}
	for _, c := range node.Children {
		assert.Greaterf(t, c.Size, int64(0), "child %q has non-positive size", c.Name)
	}
}

func TestNodesNested(t *testing.T) {
	ui := newTestUI()
	root := makeTree(t)
	scan(t, ui, root)

	srv := httptest.NewServer(ui.routes())
	defer srv.Close()

	sub := filepath.Join(root, "sub")
	resp, err := getAPI(ui, srv.URL+"/api/v1/nodes?path="+url.QueryEscape(sub))
	require.NoError(t, err)
	defer resp.Body.Close()

	var node nodeResponse
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&node))
	assert.Equal(t, "sub", node.Node.Name)
	assert.Len(t, node.Breadcrumbs, 2)
	if assert.Len(t, node.Children, 1) {
		assert.Equal(t, "nested.dat", node.Children[0].Name)
	}
}

type treePayload struct {
	Name      string        `json:"name"`
	Path      string        `json:"path"`
	IsDir     bool          `json:"isDir"`
	Size      int64         `json:"size"`
	Usage     int64         `json:"usage"`
	ItemCount int64         `json:"itemCount"`
	Children  []treePayload `json:"children"`
}

func TestTreeEndpointReturnsCompleteSubtree(t *testing.T) {
	ui := newTestUI()
	root := makeTree(t)
	scan(t, ui, root)

	srv := httptest.NewServer(ui.routes())
	defer srv.Close()
	resp, err := getAPI(ui, srv.URL+"/api/v1/tree?path="+url.QueryEscape(root))
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)

	var tree treePayload
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&tree))
	require.Equal(t, root, tree.Path)
	require.True(t, tree.IsDir)
	require.Greater(t, tree.Size, int64(0), "tree root is missing size metadata: %+v", tree)
	require.Greater(t, tree.Usage, int64(0), "tree root is missing size metadata: %+v", tree)
	require.Greater(t, tree.ItemCount, int64(0), "tree root is missing size metadata: %+v", tree)

	var sub *treePayload
	for i := range tree.Children {
		if tree.Children[i].Name == "sub" {
			sub = &tree.Children[i]
			break
		}
	}
	require.NotNil(t, sub, "sub directory missing from tree")
	if assert.Len(t, sub.Children, 1) {
		assert.Equal(t, "nested.dat", sub.Children[0].Name)
		assert.NotNil(t, sub.Children[0].Children)
	}
}

func TestTreeEndpointRejectsPathOutsideRoot(t *testing.T) {
	ui := newTestUI()
	root := makeTree(t)
	scan(t, ui, root)

	srv := httptest.NewServer(ui.routes())
	defer srv.Close()
	resp, err := getAPI(ui, srv.URL+"/api/v1/tree?path="+url.QueryEscape(filepath.Dir(root)))
	require.NoError(t, err)
	defer resp.Body.Close()
	assert.Equal(t, http.StatusForbidden, resp.StatusCode)
}

func TestNodesPathTraversalRejected(t *testing.T) {
	ui := newTestUI()
	root := makeTree(t)
	scan(t, ui, root)

	srv := httptest.NewServer(ui.routes())
	defer srv.Close()

	resp, err := getAPI(ui, srv.URL+"/api/v1/nodes?path="+url.QueryEscape("/etc"))
	require.NoError(t, err)
	defer resp.Body.Close()
	assert.Equal(t, http.StatusForbidden, resp.StatusCode)
}

func TestNodesNotFound(t *testing.T) {
	ui := newTestUI()
	root := makeTree(t)
	scan(t, ui, root)

	srv := httptest.NewServer(ui.routes())
	defer srv.Close()

	missing := filepath.Join(root, "does-not-exist")
	resp, err := getAPI(ui, srv.URL+"/api/v1/nodes?path="+url.QueryEscape(missing))
	require.NoError(t, err)
	defer resp.Body.Close()
	assert.Equal(t, http.StatusNotFound, resp.StatusCode)
}

func TestParseSort(t *testing.T) {
	cases := []struct {
		sort, order string
		wantBy      fs.SortBy
		wantOrder   fs.SortOrder
	}{
		{"", "", fs.SortBySize, fs.SortDesc},
		{"name", "asc", fs.SortByName, fs.SortAsc},
		{"itemCount", "desc", fs.SortByItemCount, fs.SortDesc},
		{"mtime", "asc", fs.SortByMtime, fs.SortAsc},
		{"size", "asc", fs.SortBySize, fs.SortAsc},
		{"apparentSize", "desc", fs.SortByApparentSize, fs.SortDesc},
	}
	for _, c := range cases {
		gotBy, gotOrder := parseSort(c.sort, c.order)
		assert.Equalf(t, c.wantBy, gotBy, "parseSort(%q,%q) by", c.sort, c.order)
		assert.Equalf(t, c.wantOrder, gotOrder, "parseSort(%q,%q) order", c.sort, c.order)
	}
}

func TestNodeChildrenSortedByApparentSize(t *testing.T) {
	dir := &analyze.Dir{File: &analyze.File{Name: "root"}}
	// sparse is larger by apparent size, dense is larger by disk usage
	dir.AddFile(&analyze.File{Name: "dense", Size: 5000, Usage: 8192, Parent: dir})
	dir.AddFile(&analyze.File{Name: "sparse", Size: 1000000, Usage: 4096, Parent: dir})

	sortBy, order := parseSort("apparentSize", "desc")
	resp := buildNodeResponse(dir, sortBy, order, nil)

	require.Len(t, resp.Children, 2)
	assert.Equal(t, "sparse", resp.Children[0].Name)
	assert.Equal(t, "dense", resp.Children[1].Name)
}

func TestToNodeJSONFlag(t *testing.T) {
	parent := &analyze.Dir{File: &analyze.File{Name: "root"}}

	// A file with a meaningful flag exposes it in the JSON payload.
	flagged := &analyze.File{Name: "denied", Flag: '!', Parent: parent}
	assert.Equal(t, "!", toNodeJSON(flagged, nil).Flag)

	// A blank flag (space) is omitted.
	blank := &analyze.File{Name: "ok", Flag: ' ', Parent: parent}
	assert.Empty(t, toNodeJSON(blank, nil).Flag)

	// A zero flag is also omitted.
	zero := &analyze.File{Name: "zero", Parent: parent}
	assert.Empty(t, toNodeJSON(zero, nil).Flag)
}

// TestToNodeJSONItemCount pins the wire format to the displayed item count, so
// the browser shows the same number the API sorts by.
func TestToNodeJSONItemCount(t *testing.T) {
	parent := &analyze.Dir{File: &analyze.File{Name: "root"}}

	// A directory reports what it contains, not counting itself.
	dir := &analyze.Dir{File: &analyze.File{Name: "sub", Parent: parent}, ItemCount: 4}
	if got := toNodeJSON(dir, nil).ItemCount; got != 3 {
		t.Errorf("dir itemCount = %d, want 3", got)
	}

	// A file counts itself.
	file := &analyze.File{Name: "leaf", Parent: parent}
	if got := toNodeJSON(file, nil).ItemCount; got != 1 {
		t.Errorf("file itemCount = %d, want 1", got)
	}
}

func TestNodesEndpointDefaultsToRootWhenPathOmitted(t *testing.T) {
	ui := newTestUI()
	root := makeTree(t)
	scan(t, ui, root)

	srv := httptest.NewServer(ui.routes())
	defer srv.Close()

	resp, err := getAPI(ui, srv.URL+"/api/v1/nodes")
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)

	var node nodeResponse
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&node))
	assert.Equal(t, root, node.Node.Path)
}

func TestNodesPathThroughFileSegmentNotFound(t *testing.T) {
	ui := newTestUI()
	root := makeTree(t)
	scan(t, ui, root)

	srv := httptest.NewServer(ui.routes())
	defer srv.Close()

	bogus := filepath.Join(root, "big.bin", "nested")
	resp, err := getAPI(ui, srv.URL+"/api/v1/nodes?path="+url.QueryEscape(bogus))
	require.NoError(t, err)
	defer resp.Body.Close()
	assert.Equal(t, http.StatusNotFound, resp.StatusCode)
}

func TestFindNodeBeforeScan(t *testing.T) {
	ui := newTestUI()
	_, err := ui.findNode("/anything")
	assert.ErrorIs(t, err, errNotFound)
}

func TestFindNodeRejectsDotDotSegment(t *testing.T) {
	ui := newTestUI()
	root := makeTree(t)
	scan(t, ui, root)

	// Built by concatenation, not filepath.Join, so the literal ".." segment
	// survives into findNode instead of being collapsed away beforehand.
	_, err := ui.findNode(root + "/../etc/passwd")
	assert.ErrorIs(t, err, errOutsideRoot)
}

func TestFindNodeRejectsRelativePath(t *testing.T) {
	ui := newTestUI()
	root := makeTree(t)
	scan(t, ui, root)

	// A relative path can't be made relative to the (absolute) scanned root,
	// so filepath.Rel itself errors.
	_, err := ui.findNode("relative/sub/path")
	assert.ErrorIs(t, err, errOutsideRoot)
}

func TestFindNodeFallsBackToRootPathWhenTopDirPathUnset(t *testing.T) {
	ui := newTestUI()
	root := makeTree(t)
	scan(t, ui, root)

	ui.mu.Lock()
	ui.topDirPath = ""
	ui.mu.Unlock()

	node, err := ui.findNode("")
	require.NoError(t, err)
	assert.Equal(t, root, node.GetPath())
}

func TestTreeEndpointForFileRoot(t *testing.T) {
	ui := newTestUI()
	root := makeTree(t)
	scan(t, ui, root)

	srv := httptest.NewServer(ui.routes())
	defer srv.Close()

	filePath := filepath.Join(root, "big.bin")
	resp, err := getAPI(ui, srv.URL+"/api/v1/tree?path="+url.QueryEscape(filePath))
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)

	var tree treePayload
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&tree))
	assert.Equal(t, filePath, tree.Path)
	assert.False(t, tree.IsDir)
	assert.Empty(t, tree.Children)
}

func TestTreeEndpointOrdersMultipleDirectoriesBySize(t *testing.T) {
	ui := newTestUI()
	root := t.TempDir()
	dirA := filepath.Join(root, "a")
	dirB := filepath.Join(root, "b")
	require.NoError(t, os.Mkdir(dirA, 0o700))
	require.NoError(t, os.Mkdir(dirB, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(dirA, "big.bin"), make([]byte, 8192), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dirB, "small.bin"), make([]byte, 16), 0o600))
	scan(t, ui, root)

	srv := httptest.NewServer(ui.routes())
	defer srv.Close()

	resp, err := getAPI(ui, srv.URL+"/api/v1/tree?path="+url.QueryEscape(root))
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)

	var tree treePayload
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&tree))
	// Two sibling directories queued for expansion exercise the best-first
	// heap's ordering (expansionQueue.Less), not just a single-item queue.
	require.Len(t, tree.Children, 2)
	assert.GreaterOrEqual(t, tree.Children[0].Usage, tree.Children[1].Usage)
}

func TestCategoryTreeIgnoresZeroByteOrphanAfterDeletion(t *testing.T) {
	ui := newTestUI()
	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "zero.gguf"), nil, 0o600))
	nonZero := filepath.Join(root, "big.gguf")
	require.NoError(t, os.WriteFile(nonZero, bytes.Repeat([]byte("a"), 8192), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(root, "app.dmg"), bytes.Repeat([]byte("b"), 8192), 0o600))

	scan(t, ui, root)
	require.Eventually(t, func() bool {
		return !ui.buildStatus().Classifying
	}, 5*time.Second, 10*time.Millisecond)

	srv := httptest.NewServer(ui.routes())
	defer srv.Close()

	delReq, err := http.NewRequest(
		http.MethodDelete,
		srv.URL+"/api/v1/nodes?path="+url.QueryEscape(nonZero),
		nil,
	)
	require.NoError(t, err)
	delReq.Header.Set("X-GDU-Action", ui.actionToken)
	delResp, err := http.DefaultClient.Do(delReq)
	require.NoError(t, err)
	delResp.Body.Close()
	require.Equal(t, http.StatusNoContent, delResp.StatusCode)

	treeReq, err := http.NewRequest(
		http.MethodGet,
		srv.URL+"/api/v1/tree?projection=category&path="+url.QueryEscape(root),
		nil,
	)
	require.NoError(t, err)
	treeReq.Header.Set("X-GDU-Action", ui.actionToken)
	treeResp, err := http.DefaultClient.Do(treeReq)
	require.NoError(t, err)
	defer treeResp.Body.Close()

	assert.Equal(t, http.StatusOK, treeResp.StatusCode)
}
