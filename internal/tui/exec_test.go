package tui

import (
	"bytes"
	"errors"
	"testing"

	"github.com/dundee/gdu/v6/internal/config"
	"github.com/dundee/gdu/v6/internal/testapp"
	"github.com/dundee/gdu/v6/internal/testdir"
	"github.com/dundee/gdu/v6/pkg/analyze"
	"github.com/gdamore/tcell/v2"
	"github.com/stretchr/testify/assert"
)

func TestExecute(t *testing.T) {
	err := Execute("true", []string{}, []string{})

	assert.Nil(t, err)
}

type goneTty struct{ tcell.Tty }

func (goneTty) WindowSize() (tcell.WindowSize, error) {
	return tcell.WindowSize{}, errors.New("input/output error")
}

type goneTtyScreen struct{ tcell.Screen }

func (goneTtyScreen) Tty() (tcell.Tty, bool) { return goneTty{}, true }

type stopCountingApp struct {
	*testapp.MockedApp
	stops int
}

func (app *stopCountingApp) Stop() { app.stops++ }

func TestSpawnShellStopsWhenTerminalIsGone(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := &stopCountingApp{MockedApp: testapp.CreateMockedApp(false)}
	ui := CreateUI(app, goneTtyScreen{simScreen}, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{})
	ui.exec = func(argv0 string, argv, envv []string) error { return nil }

	ui.done = make(chan struct{})
	err := ui.AnalyzePath("test_dir", nil)
	assert.Nil(t, err)

	<-ui.done // wait for analyzer

	for _, f := range app.GetUpdateDraws() {
		f()
	}

	ui.keyPressed(tcell.NewEventKey(tcell.KeyRune, 'b', 0))
	assert.Equal(t, 1, app.stops)
}
