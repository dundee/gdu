package webui

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dundee/gdu/v6/internal/config"
	"github.com/dundee/gdu/v6/pkg/analyze"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestActionEndpointsRequireLocalActionHeader(t *testing.T) {
	ui := newTestUI()
	root := makeTree(t)
	scan(t, ui, root)

	srv := httptest.NewServer(ui.routes())
	defer srv.Close()
	path := filepath.Join(root, "big.bin")
	req, err := http.NewRequest(http.MethodDelete, srv.URL+"/api/v1/nodes?path="+url.QueryEscape(path), nil)
	require.NoError(t, err)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()

	assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)
	_, err = os.Stat(path)
	assert.NoError(t, err, "file should remain after rejected delete")
}

func TestActionEndpointsRejectWrongToken(t *testing.T) {
	ui := newTestUI()
	root := makeTree(t)
	scan(t, ui, root)

	srv := httptest.NewServer(ui.routes())
	defer srv.Close()
	path := filepath.Join(root, "big.bin")
	req, err := http.NewRequest(http.MethodDelete, srv.URL+"/api/v1/nodes?path="+url.QueryEscape(path), nil)
	require.NoError(t, err)
	req.Header.Set("X-GDU-Action", "not-the-real-token")
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()

	assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)
	_, err = os.Stat(path)
	assert.NoError(t, err, "file should remain after rejected delete")
}

// Any local user can find the port, so reading the tree needs the token as
// much as changing it: gdu often runs as root, and the tree names files other
// users cannot list.
func TestReadEndpointsRequireTheToken(t *testing.T) {
	ui := newTestUI()
	root := makeTree(t)
	scan(t, ui, root)
	srv := httptest.NewServer(ui.routes())
	defer srv.Close()
	query := "?path=" + url.QueryEscape(root)

	for _, endpoint := range []string{
		"/api/v1/status", "/api/v1/nodes" + query, "/api/v1/tree" + query,
		"/api/v1/categories" + query, "/api/v1/devices", "/api/v1/events", "/api/v1/unknown",
	} {
		for _, token := range []string{"", "not-the-real-token", ui.actionToken + "x"} {
			req, err := http.NewRequest(http.MethodGet, srv.URL+endpoint, nil)
			require.NoError(t, err)
			if token != "" {
				req.Header.Set(actionHeader, token)
			}
			resp, err := http.DefaultClient.Do(req)
			require.NoError(t, err)
			body, err := io.ReadAll(resp.Body)
			require.NoError(t, err)
			resp.Body.Close()

			assert.Equal(t, http.StatusUnauthorized, resp.StatusCode, "%s with %q", endpoint, token)
			assert.NotContains(t, string(body), "big.bin", endpoint)
			assert.Contains(t, string(body), "open the URL gdu printed", endpoint)
		}
	}

	resp, err := getAPI(ui, srv.URL+"/api/v1/nodes"+query)
	require.NoError(t, err)
	defer resp.Body.Close()
	assert.Equal(t, http.StatusOK, resp.StatusCode)
}

// EventSource cannot send headers, so the events take the token as a query
// parameter; no other route does, so the token stays out of other URLs.
func TestOnlyEventsTakeTheTokenAsQueryParameter(t *testing.T) {
	ui := newTestUI()
	root := makeTree(t)
	scan(t, ui, root)
	srv := httptest.NewServer(ui.routes())
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/api/v1/nodes?path=" + url.QueryEscape(root) + "&token=" + ui.actionToken)
	require.NoError(t, err)
	resp.Body.Close()
	assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)

	resp, err = http.Get(srv.URL + "/api/v1/events?token=" + ui.actionToken)
	require.NoError(t, err)
	defer resp.Body.Close()
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Equal(t, "text/event-stream", resp.Header.Get("Content-Type"))
}

// The page holds no data and is what receives the token, so it needs none.
func TestPageNeedsNoToken(t *testing.T) {
	ui := newTestUI()
	srv := httptest.NewServer(ui.routes())
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/")
	require.NoError(t, err)
	defer resp.Body.Close()
	assert.Equal(t, http.StatusOK, resp.StatusCode)
}

func TestActionEndpointsRejectCrossSiteFetch(t *testing.T) {
	ui := newTestUI()
	root := makeTree(t)
	scan(t, ui, root)

	srv := httptest.NewServer(ui.routes())
	defer srv.Close()
	path := filepath.Join(root, "big.bin")
	req, err := http.NewRequest(http.MethodDelete, srv.URL+"/api/v1/nodes?path="+url.QueryEscape(path), nil)
	require.NoError(t, err)
	req.Header.Set("X-GDU-Action", ui.actionToken)
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()

	assert.Equal(t, http.StatusForbidden, resp.StatusCode)
	_, err = os.Stat(path)
	assert.NoError(t, err, "file should remain after rejected delete")
}

func TestActionEndpointsAllowSameOriginFetchMetadata(t *testing.T) {
	ui := newTestUI()
	root := makeTree(t)
	scan(t, ui, root)

	srv := httptest.NewServer(ui.routes())
	defer srv.Close()
	path := filepath.Join(root, "big.bin")
	req, err := http.NewRequest(http.MethodDelete, srv.URL+"/api/v1/nodes?path="+url.QueryEscape(path), nil)
	require.NoError(t, err)
	req.Header.Set("X-GDU-Action", ui.actionToken)
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()

	assert.Equal(t, http.StatusNoContent, resp.StatusCode)
}

func TestActionEndpointsRejectMismatchedOrigin(t *testing.T) {
	ui := newTestUI()
	root := makeTree(t)
	scan(t, ui, root)

	srv := httptest.NewServer(ui.routes())
	defer srv.Close()
	path := filepath.Join(root, "big.bin")
	req, err := http.NewRequest(http.MethodDelete, srv.URL+"/api/v1/nodes?path="+url.QueryEscape(path), nil)
	require.NoError(t, err)
	req.Header.Set("X-GDU-Action", ui.actionToken)
	req.Header.Set("Origin", "http://attacker.example")
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()

	assert.Equal(t, http.StatusForbidden, resp.StatusCode)
	_, err = os.Stat(path)
	assert.NoError(t, err, "file should remain after rejected delete")
}

func TestActionEndpointsAllowMatchingOrigin(t *testing.T) {
	ui := newTestUI()
	root := makeTree(t)
	scan(t, ui, root)

	srv := httptest.NewServer(ui.routes())
	defer srv.Close()
	path := filepath.Join(root, "big.bin")
	req, err := http.NewRequest(http.MethodDelete, srv.URL+"/api/v1/nodes?path="+url.QueryEscape(path), nil)
	require.NoError(t, err)
	req.Header.Set("X-GDU-Action", ui.actionToken)
	req.Header.Set("Origin", "http://"+req.URL.Host)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()

	assert.Equal(t, http.StatusNoContent, resp.StatusCode)
}

func TestWarnIfRemote(t *testing.T) {
	cases := []struct {
		name     string
		addr     net.Addr
		wantWarn bool
	}{
		{
			name:     "loopback ipv4",
			addr:     &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 8080},
			wantWarn: false,
		},
		{
			name:     "loopback ipv6",
			addr:     &net.TCPAddr{IP: net.ParseIP("::1"), Port: 8080},
			wantWarn: false,
		},
		{
			name:     "remote",
			addr:     &net.TCPAddr{IP: net.ParseIP("0.0.0.0"), Port: 8080},
			wantWarn: true,
		},
		{
			name:     "lan",
			addr:     &net.TCPAddr{IP: net.ParseIP("192.168.1.10"), Port: 8080},
			wantWarn: true,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var buf bytes.Buffer
			warnIfRemote(&buf, c.addr)
			warned := strings.Contains(buf.String(), "WARNING")
			assert.Equalf(t, c.wantWarn, warned, "output: %q", buf.String())
		})
	}
}

func TestIsLoopbackHost(t *testing.T) {
	cases := []struct {
		name     string
		host     string
		wantLoop bool
	}{
		{"loopback with port", "127.0.0.1:8080", true},
		{"loopback v6 with port", "[::1]:8080", true},
		{"remote with port", "example.com:80", false},
		{"bare localhost name", "localhost", true},
		{"bare non-loopback host", "example.com", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			assert.Equal(t, c.wantLoop, isLoopbackHost(c.host))
		})
	}
}

func TestRoutesRejectDNSHost(t *testing.T) {
	ui := newTestUI()
	req := httptest.NewRequest(http.MethodGet, "http://attacker.example/api/v1/status", nil)
	w := httptest.NewRecorder()

	ui.routes().ServeHTTP(w, req)

	assert.Equal(t, http.StatusForbidden, w.Code)
}

func TestRoutesAllowConfiguredDNSHost(t *testing.T) {
	ui := newTestUI()
	ui.listenAddr = "fileserver.example:8080"
	req := httptest.NewRequest(http.MethodGet, "http://fileserver.example:8080/api/v1/status", nil)
	req.Header.Set(actionHeader, ui.actionToken)
	w := httptest.NewRecorder()

	ui.routes().ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
}

func TestStartUILoopBindError(t *testing.T) {
	blocker, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer blocker.Close()

	ui := newTestUI()
	ui.listenAddr = blocker.Addr().String()
	err = ui.StartUILoop()
	assert.Error(t, err, "binding an already-used address must fail")
}

func TestStaticHandlerServesIndex(t *testing.T) {
	srv := httptest.NewServer(staticHandler())
	defer srv.Close()

	// Root path serves the SPA entry point.
	resp, err := http.Get(srv.URL + "/")
	require.NoError(t, err)
	defer resp.Body.Close()
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Equal(t, "no-referrer", resp.Header.Get("Referrer-Policy"),
		"the action token lives in this page's URL; it must never leak via Referer")
	indexBody, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	assert.Contains(t, string(indexBody), "sessionStorage.setItem('gdu.actionToken', token)")
	assert.Contains(t, string(indexBody), "history.replaceState(history.state, '', url)")

	// An unknown non-asset path falls back to index.html (client-side routing).
	resp2, err := http.Get(srv.URL + "/some/spa/route")
	require.NoError(t, err)
	defer resp2.Body.Close()
	assert.Equal(t, http.StatusOK, resp2.StatusCode)
	body, _ := io.ReadAll(resp2.Body)
	lower := strings.ToLower(string(body))
	assert.Truef(t, strings.Contains(lower, "<!doctype html") || strings.Contains(lower, "<html"),
		"fallback body does not look like the SPA index: %q", string(body[:min(80, len(body))]))
}

func TestServeShutdownClosesOpenSSEStreams(t *testing.T) {
	pr, pw := io.Pipe()
	defer pr.Close()

	ui, err := CreateUI(pw, analyze.CreateAnalyzer(), &config.Settings{
		Web: config.Web{Listen: "127.0.0.1:0"},
	})
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	serveErr := make(chan error, 1)
	go func() {
		err := ui.serve(ctx)
		_ = pw.Close()
		serveErr <- err
	}()

	reader := bufio.NewReader(pr)
	line, err := reader.ReadString('\n')
	require.NoError(t, err)
	go func() { _, _ = io.Copy(io.Discard, reader) }()

	rawURL := strings.TrimSpace(strings.TrimPrefix(line, "Gdu web UI running at "))
	parsed, err := url.Parse(rawURL)
	require.NoError(t, err)

	eventsURL := "http://" + parsed.Host + "/api/v1/events?token=" + url.QueryEscape(parsed.Query().Get("token"))
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, eventsURL, nil)
	require.NoError(t, err)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)

	sseReader := bufio.NewReader(resp.Body)
	firstEvent, err := sseReader.ReadString('\n')
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(firstEvent, "data: "))

	cancel()

	eofDone := make(chan error, 1)
	go func() {
		_, readErr := io.ReadAll(sseReader)
		eofDone <- readErr
	}()

	select {
	case readErr := <-eofDone:
		assert.NoError(t, readErr)
	case <-time.After(3 * time.Second):
		t.Fatal("SSE stream did not close on shutdown")
	}

	select {
	case err := <-serveErr:
		assert.NoError(t, err)
	case <-time.After(3 * time.Second):
		t.Fatal("server did not shut down cleanly")
	}
}
