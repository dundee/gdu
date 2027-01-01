package stdout

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/dundee/gdu/v6/internal/config"
	"github.com/dundee/gdu/v6/internal/session"
	"github.com/dundee/gdu/v6/internal/testdir"
	"github.com/dundee/gdu/v6/pkg/analyze"
	"github.com/dundee/gdu/v6/pkg/analyze/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestScanObserverPrintsTheProgress(t *testing.T) {
	output := bytes.Buffer{}
	ui := CreateStdoutUI(&output, io.Discard, analyze.CreateTopDirAnalyzer(), &config.Settings{Display: config.Display{Progress: true}})
	observe := ui.scanObserver()

	observe(session.Progress{Progress: analyze.Progress{ItemCount: 1234, TotalUsage: 2048}})
	assert.Contains(t, output.String(), "Scanning... Total items: 1,234 size: 2.0 KiB")

	observe(session.Progress{Phase: session.Finalizing})
	assert.Contains(t, output.String(), "Calculating disk usage...")

	output.Reset()
	ui.clearProgress()
	assert.NotContains(t, output.String(), "Scanning")
}

func TestScanProgressShowsCompletedDirectory(t *testing.T) {
	root := t.TempDir()
	for _, file := range []string{"root", "batch1/nested/data", "batch2/wait", "batch3/next"} {
		path := filepath.Join(root, file)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte("example"), 0o644))
	}

	// Finish batch1, then batch3, while batch2 keeps the scan open.
	a := analyze.CreateTopDirAnalyzer()
	next, resume, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	release := sync.OnceFunc(func() { close(next) })
	go func() {
		defer close(done)
		a.AnalyzeDir(t.Context(), root, analyze.Options{MinSize: 2, IgnoreFile: func(name string) bool {
			switch name {
			case "wait":
				<-resume
			case "next":
				<-next
			}
			return false
		}})
	}()
	finish := sync.OnceFunc(func() {
		release()
		close(resume)
		<-done
	})
	defer finish()

	var out bytes.Buffer
	ui := CreateStdoutUI(&out, io.Discard, a, &config.Settings{Display: config.Display{
		Progress: true, NoPrefix: true, ApparentSize: true,
	}})
	observe := ui.scanObserver()
	check := func(want string) {
		t.Helper()
		require.EventuallyWithT(t, func(c *assert.CollectT) {
			out.Reset()
			observe(session.Progress{Progress: a.GetProgress()})
			assert.Contains(c, out.String(), want)
			assert.NotContains(c, out.String(), "\n")
		}, 3*time.Second, time.Millisecond)
	}
	check("1 done, last ~7 /batch1")
	assert.Equal(t, " | 1 done", ui.completedDir(14))
	assert.Empty(t, ui.completedDir(5))
	release()
	check("2 done, last ~7 /batch3")

	finish()
	assert.Empty(t, ui.completedDir(100))
}

func TestScanLineOnANarrowTerminal(t *testing.T) {
	ui := CreateStdoutUI(io.Discard, io.Discard, analyze.CreateAnalyzer(), &config.Settings{})
	p := session.Progress{Progress: analyze.Progress{ItemCount: 1234, TotalUsage: 2048}}
	assert.Equal(t, "1,234 items 2.0 KiB", ui.scanLine(p, 19))
	assert.Equal(t, "1,234 items", ui.scanLine(p, 18))
	assert.Equal(t, "1,234", ui.scanLine(p, 5))
}

func TestFitProgress(t *testing.T) {
	assert.Equal(t, "a???", fitProgress("a\r\n\x1b\u754c", 5))
	assert.Equal(t, "\u754ce\u0301", fitProgress("\u754ce\u0301x", 3))
	assert.Empty(t, fitProgress("\u754c", 1))
}

func TestScanObserverIsNilWithoutProgress(t *testing.T) {
	ui := CreateStdoutUI(&bytes.Buffer{}, io.Discard, analyze.CreateTopDirAnalyzer(), &config.Settings{})

	assert.Nil(t, ui.scanObserver())
}

// --read-from-storage prints the stored analysis, not the current state of
// the disk.
func TestReadFromStoragePrintsTheStoredAnalysis(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()
	db := filepath.Join(t.TempDir(), "gdu.sqlite")

	scanned := bytes.Buffer{}
	ui := CreateStdoutUI(&scanned, io.Discard, analyze.CreateTopDirAnalyzer(), &config.Settings{})
	analyzer, err := sqlite.CreateAnalyzer(db)
	require.NoError(t, err)
	ui.Analyzer = (analyzer)
	require.NoError(t, ui.AnalyzePath("test_dir", nil))

	require.NoError(t, os.WriteFile("test_dir/nested/added", make([]byte, 100000), 0o600))

	stored := bytes.Buffer{}
	ui = CreateStdoutUI(&stored, io.Discard, analyze.CreateTopDirAnalyzer(), &config.Settings{})
	analyzer, err = sqlite.CreateAnalyzer(db)
	require.NoError(t, err)
	ui.Analyzer = (analyzer)
	require.NoError(t, ui.ReadFromStorage("test_dir"))
	assert.Equal(t, scanned.String(), stored.String())

	assert.Error(t, ui.ReadFromStorage("test_dir/nested"))
}

func TestReadFromStorageNeedsDatabase(t *testing.T) {
	ui := CreateStdoutUI(&bytes.Buffer{}, io.Discard, analyze.CreateTopDirAnalyzer(), &config.Settings{})

	assert.ErrorIs(t, ui.ReadFromStorage("test_dir"), session.ErrNoDatabase)
}
