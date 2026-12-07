package tui

import (
	"bytes"
	"strings"
	"testing"

	"github.com/dundee/gdu/v6/internal/config"
	"github.com/dundee/gdu/v6/internal/testapp"
	"github.com/dundee/gdu/v6/pkg/analyze"
)

func newSymlinkTestFile() *analyze.File {
	dir := &analyze.Dir{
		File: &analyze.File{
			Name:  "test_dir",
			Usage: 100,
		},
	}
	file := &analyze.File{
		Name:   "bin",
		Parent: dir,
		Usage:  4,
		Size:   7,
		Flag:   '@',
	}
	file.SetSymlinkTarget("usr/bin")
	return file
}

func TestFormatSymlinkRow(t *testing.T) {
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(true)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{Colors: true}})
	ui.showSymlinkTarget = true

	symlinkRow := ui.formatFileRow(newSymlinkTestFile(), rowMaxima{usage: 100, size: 100}, false, false)

	if !strings.Contains(symlinkRow, "[aqua::b]") {
		t.Error("symlink row should contain [aqua::b]")
	}
	if !strings.Contains(symlinkRow, "-> usr/bin") {
		t.Error("symlink row should contain '-> usr/bin'")
	}
}

func TestFormatSymlinkRowDisabledByDefault(t *testing.T) {
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(true)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{Colors: true}})

	symlinkRow := ui.formatFileRow(newSymlinkTestFile(), rowMaxima{usage: 100, size: 100}, false, false)

	if strings.Contains(symlinkRow, "-> usr/bin") {
		t.Error("symlink target should not be shown when the option is disabled")
	}
	if !strings.Contains(symlinkRow, "bin") {
		t.Error("symlink row should still show the name")
	}
}

func TestSymlinkTargetInfoLine(t *testing.T) {
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(true)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{Colors: true}})
	ui.showSymlinkTarget = true

	line := ui.symlinkTargetInfoLine(newSymlinkTestFile())
	if !strings.Contains(line, "Target:") {
		t.Errorf("info line should contain 'Target:', got %q", line)
	}
	if !strings.Contains(line, "usr/bin") {
		t.Errorf("info line should contain 'usr/bin', got %q", line)
	}
}

func TestSymlinkTargetInfoLineDisabledByDefault(t *testing.T) {
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(true)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{Colors: true}})

	if line := ui.symlinkTargetInfoLine(newSymlinkTestFile()); line != "" {
		t.Errorf("info line should be empty when the option is disabled, got %q", line)
	}
}

func TestSymlinkTargetInfoLineForNonSymlink(t *testing.T) {
	simScreen := testapp.CreateSimScreen()
	defer simScreen.Fini()

	app := testapp.CreateMockedApp(true)
	ui := CreateUI(app, simScreen, &bytes.Buffer{}, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{Colors: true}})
	ui.showSymlinkTarget = true

	regular := &analyze.File{Name: "file", Size: 5}
	if line := ui.symlinkTargetInfoLine(regular); line != "" {
		t.Errorf("non-symlink should produce empty info line, got %q", line)
	}
}
