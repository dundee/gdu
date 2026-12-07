package tui

import (
	"bytes"
	"path/filepath"
	"testing"
	"time"

	"github.com/dundee/gdu/v6/internal/config"
	"github.com/dundee/gdu/v6/internal/testapp"
	"github.com/dundee/gdu/v6/internal/testdir"
	"github.com/dundee/gdu/v6/pkg/analyze"
	"github.com/dundee/gdu/v6/pkg/analyze/badger"
	"github.com/dundee/gdu/v6/pkg/analyze/sqlite"
	"github.com/gdamore/tcell/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStop(t *testing.T) {
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(false)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{Colors: true, ApparentSize: true}})

	key := ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'q', 0))
	assert.Nil(t, key)
}

func TestStopWithPrintingPath(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(false)
	buff := &bytes.Buffer{}
	ui := CreateUI(app, simScreen, buff, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{Colors: true, ApparentSize: true}})

	ui.done = make(chan struct{})
	err := ui.AnalyzePath("test_dir", nil)
	assert.Nil(t, err)

	<-ui.done // wait for analyzer

	for _, f := range ui.app.(*testapp.MockedApp).GetUpdateDraws() {
		f()
	}

	key := ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'Q', 0))
	assert.Nil(t, key)

	assert.Equal(t, "test_dir\n", buff.String())
}

func TestQuitConfirmsAfterLongScan(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	ui := analyzedUI(t, &bytes.Buffer{})
	ui.scanDuration = 10 * time.Second // simulate a long scan

	key := ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'q', 0))
	assert.Nil(t, key)
	assert.True(t, ui.pages.HasPage("confirm"))
}

func TestQuitImmediateAfterShortScan(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	ui := analyzedUI(t, &bytes.Buffer{})
	ui.scanDuration = time.Second // below the confirmation threshold

	key := ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'q', 0))
	assert.Nil(t, key)
	assert.False(t, ui.pages.HasPage("confirm"))
}

func TestQuitImmediateWhenConfirmDisabled(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	ui := analyzedUI(t, &bytes.Buffer{})
	ui.confirmQuit = false
	ui.scanDuration = 10 * time.Second

	key := ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'q', 0))
	assert.Nil(t, key)
	assert.False(t, ui.pages.HasPage("confirm"))
}

func TestQuitNotRetriggeredWhileConfirmOpen(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	ui := analyzedUI(t, &bytes.Buffer{})
	ui.scanDuration = 10 * time.Second

	assert.Nil(t, ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'q', 0)))
	assert.True(t, ui.pages.HasPage("confirm"))

	// pressing q again must not stack dialogs nor quit; the key passes through
	key := ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'q', 0))
	assert.NotNil(t, key)
	assert.True(t, ui.pages.HasPage("confirm"))
}

func TestQuitConfirmsDuringLongRunningScan(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	ui := analyzedUI(t, &bytes.Buffer{})
	// simulate a scan that is still running and started long ago
	ui.scanning = true
	ui.scanStart = time.Now().Add(-10 * time.Second)

	key := ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'q', 0))
	assert.Nil(t, key)
	assert.True(t, ui.pages.HasPage("confirm"))
}

func TestQuitImmediateDuringShortRunningScan(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	ui := analyzedUI(t, &bytes.Buffer{})
	// a scan that just started should not block quitting
	ui.scanning = true
	ui.scanStart = time.Now()

	key := ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'q', 0))
	assert.Nil(t, key)
	assert.False(t, ui.pages.HasPage("confirm"))
}

func TestDoQuitPrintsCurrentDirPath(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	buff := &bytes.Buffer{}
	ui := analyzedUI(t, buff)

	ui.doQuit(true)
	assert.Equal(t, "test_dir\n", buff.String())
}

// Quitting with deletions left asks first; quitting when they are done waits
// for the last of them.
func TestQuitWithDeletionsPending(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()
	var out bytes.Buffer
	ui := analyzedUI(t, &out)
	ui.scanDuration = time.Second
	ui.addPendingDeletions(2)

	assert.Nil(t, ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'Q', 0)))
	assert.True(t, ui.pages.HasPage("confirm"), "it asks")
	assert.Empty(t, out.String(), "and does not quit")

	ui.pages.RemovePage("confirm")
	ui.quitAfterDeleting(func() { ui.doQuit(true) })
	ui.deletionsDone(1)
	assert.Empty(t, out.String(), "one deletion is left")
	ui.deletionsDone(1)
	for _, f := range ui.app.(*testapp.MockedApp).GetUpdateDraws() {
		f()
	}
	assert.Contains(t, out.String(), "test_dir", "it quits after the last one")
}

func TestQuitAfterDeletingQuitsAtOnceWithoutDeletions(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()
	ui := analyzedUI(t, &bytes.Buffer{})
	quit := false

	ui.quitAfterDeleting(func() { quit = true })

	assert.True(t, quit)
}

// A database keeps the results of a scan once it has ended, so quitting
// after a long one does not ask; a scan still running would be lost, so
// quitting it still does.
func TestQuitDoesNotConfirmWithADatabase(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()
	for name, create := range map[string]func(t *testing.T) analyze.Analyzer{
		"badger": func(t *testing.T) analyze.Analyzer {
			return badger.CreateAnalyzer(filepath.Join(t.TempDir(), "gdu.badger"))
		},
		"sqlite": func(t *testing.T) analyze.Analyzer {
			a, err := sqlite.CreateAnalyzer(filepath.Join(t.TempDir(), "gdu.sqlite"))
			require.NoError(t, err)
			return a
		},
	} {
		t.Run(name, func(t *testing.T) {
			simScreen := testapp.CreateSimScreen()
			defer simScreen.Fini()
			ui := CreateUI(testapp.CreateMockedApp(false), simScreen, &bytes.Buffer{}, create(t), &config.Settings{})
			ui.done = make(chan struct{})
			require.NoError(t, ui.AnalyzePath("test_dir", nil))
			<-ui.done
			for _, f := range ui.app.(*testapp.MockedApp).GetUpdateDraws() {
				f()
			}
			ui.scanDuration = 10 * time.Second

			assert.Nil(t, ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'q', 0)))
			assert.False(t, ui.pages.HasPage("confirm"), "the results are saved")

			ui.scanning = true
			ui.scanStart = time.Now().Add(-10 * time.Second)
			assert.True(t, ui.shouldConfirmQuit(), "a running scan is not saved yet")
		})
	}
}
