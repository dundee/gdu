package webui

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHandleEventsSSE(t *testing.T) {
	ui := newTestUI()
	ui.mu.Lock()
	ui.topDirPath = "/tmp/root"
	ui.mu.Unlock()

	srv := httptest.NewServer(ui.routes())
	defer srv.Close()

	resp, err := getAPI(ui, srv.URL+"/api/v1/events")
	require.NoError(t, err)
	defer resp.Body.Close()

	assert.Equal(t, "text/event-stream", resp.Header.Get("Content-Type"))

	// The initial state is pushed immediately on connect.
	reader := bufio.NewReader(resp.Body)
	line, err := readSSEData(t, reader)
	require.NoError(t, err, "reading initial SSE frame")
	var status statusResponse
	require.NoErrorf(t, json.Unmarshal([]byte(line), &status), "initial SSE frame not valid JSON (%q)", line)
	assert.Equal(t, "/tmp/root", status.RootPath)

	// A subsequent publish is delivered to the connected subscriber.
	ui.hub.publish(`{"state":"custom"}`)
	line, err = readSSEData(t, reader)
	require.NoError(t, err, "reading published SSE frame")
	assert.Equal(t, `{"state":"custom"}`, line)
}

// readSSEData reads lines until it finds a `data: ` frame and returns its payload.
func readSSEData(t *testing.T, r *bufio.Reader) (string, error) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		line, err := r.ReadString('\n')
		if err != nil {
			return "", err
		}
		line = strings.TrimRight(line, "\r\n")
		if payload, ok := strings.CutPrefix(line, "data: "); ok {
			return payload, nil
		}
	}
	return "", io.EOF
}

func TestHub(t *testing.T) {
	h := newHub()

	ch, last := h.subscribe()
	assert.Empty(t, last, "last should be empty before any publish")

	h.publish("hello")
	select {
	case msg := <-ch:
		assert.Equal(t, "hello", msg)
	case <-time.After(time.Second):
		t.Fatal("did not receive published message")
	}

	// A late subscriber gets the most recent message via `last`.
	ch2, last2 := h.subscribe()
	assert.Equal(t, "hello", last2)

	h.unsubscribe(ch)
	// unsubscribe closes the channel.
	_, open := <-ch
	assert.False(t, open, "channel should be closed after unsubscribe")

	// Unsubscribing twice is a no-op and must not panic.
	h.unsubscribe(ch)

	h.unsubscribe(ch2)
}

func TestHubPublishDoesNotBlockOnFullSubscriber(t *testing.T) {
	h := newHub()
	ch, _ := h.subscribe()
	defer h.unsubscribe(ch)

	// The subscriber channel is buffered to 8; publishing more than the buffer
	// must not block because publish drops on a full channel.
	for range 100 {
		h.publish("msg")
	}
}

// noFlushRecorder is an http.ResponseWriter that deliberately does not
// implement http.Flusher, unlike httptest.ResponseRecorder.
type noFlushRecorder struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func newNoFlushRecorder() *noFlushRecorder             { return &noFlushRecorder{header: make(http.Header)} }
func (w *noFlushRecorder) Header() http.Header         { return w.header }
func (w *noFlushRecorder) Write(b []byte) (int, error) { return w.body.Write(b) }
func (w *noFlushRecorder) WriteHeader(status int)      { w.status = status }

func TestHandleEventsFlusherUnsupported(t *testing.T) {
	ui := newTestUI()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/events", nil)
	w := newNoFlushRecorder()
	ui.handleEvents(w, req)
	assert.Equal(t, http.StatusInternalServerError, w.status)
}

func TestHubSubscribeAfterCloseAllReturnsClosedChannel(t *testing.T) {
	h := newHub()
	h.publish("final-state")
	h.closeAll()

	ch, last := h.subscribe()
	assert.Equal(t, "final-state", last)
	_, open := <-ch
	assert.False(t, open)
}

type failingFlusher struct {
	header   http.Header
	failOn   int
	writes   int
	onSecond chan struct{}
}

func (f *failingFlusher) Header() http.Header { return f.header }
func (f *failingFlusher) WriteHeader(int)     {}
func (f *failingFlusher) Flush()              {}
func (f *failingFlusher) Write(p []byte) (int, error) {
	f.writes++
	if f.writes == f.failOn {
		return 0, errors.New("write failed")
	}
	if f.writes == 1 && f.onSecond != nil {
		close(f.onSecond)
	}
	return len(p), nil
}

func TestHandleEventsExitsOnWriteError(t *testing.T) {
	t.Run("initial_write", func(t *testing.T) {
		ui := newTestUI()
		w := &failingFlusher{header: make(http.Header), failOn: 1}
		req := httptest.NewRequest(http.MethodGet, "/api/v1/events", nil)
		req.RemoteAddr = "127.0.0.1:1234"
		req.Host = "127.0.0.1:8080"

		ui.handleEvents(w, req)
		assert.Equal(t, 1, w.writes)
	})

	t.Run("broadcast_write", func(t *testing.T) {
		ui := newTestUI()
		ready := make(chan struct{})
		w := &failingFlusher{header: make(http.Header), failOn: 2, onSecond: ready}
		req := httptest.NewRequest(http.MethodGet, "/api/v1/events", nil)
		req.RemoteAddr = "127.0.0.1:1234"
		req.Host = "127.0.0.1:8080"

		done := make(chan struct{})
		go func() {
			defer close(done)
			ui.handleEvents(w, req)
		}()

		<-ready
		ui.hub.publish(`{"scanning":false}`)

		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatal("handleEvents did not exit after broadcast write error")
		}
		assert.Equal(t, 2, w.writes)
	})
}
