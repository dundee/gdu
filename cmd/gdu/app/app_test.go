package app

import (
	"bytes"
	"io"
	"log/slog"
	"net"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/dundee/gdu/v6/internal/cleanup"
	"github.com/dundee/gdu/v6/internal/testapp"
	"github.com/dundee/gdu/v6/internal/testdev"
	"github.com/dundee/gdu/v6/internal/testdir"
	"github.com/dundee/gdu/v6/pkg/device"
	"github.com/gdamore/tcell/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

func init() {
	slog.SetLogLoggerLevel(slog.LevelWarn)
}

func TestVersion(t *testing.T) {
	out, err := runApp(
		&Flags{ShowVersion: true},
		[]string{},
		false,
		testdev.DevicesInfoGetterMock{},
	)

	assert.Contains(t, out, "Version:\t development")
	assert.Nil(t, err)
}

func TestShouldRunInNonInteractiveModeInteractiveOverridesNoTTY(t *testing.T) {
	flags := &Flags{Interactive: true}

	assert.False(t, flags.ShouldRunInNonInteractiveMode(false))
}

func TestShouldRunInNonInteractiveMode(t *testing.T) {
	flags := &Flags{NonInteractive: true}

	assert.True(t, flags.ShouldRunInNonInteractiveMode(false))
}

func TestShouldRunInNonInteractiveModeInteractiveKeepsNonInteractiveOnlyFlags(t *testing.T) {
	flags := &Flags{Interactive: true, Summarize: true}

	assert.True(t, flags.ShouldRunInNonInteractiveMode(false))
}

func TestInteractiveAndNonInteractiveConflict(t *testing.T) {
	out, err := runApp(
		&Flags{Interactive: true, NonInteractive: true},
		[]string{"."},
		true,
		testdev.DevicesInfoGetterMock{},
	)

	assert.Empty(t, out)
	assert.ErrorContains(t, err, "--interactive and --non-interactive cannot be used at once")
}

func TestAnalyzePath(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	out, err := runApp(
		&Flags{LogFile: "/dev/null"},
		[]string{"test_dir"},
		false,
		testdev.DevicesInfoGetterMock{},
	)

	assert.Contains(t, out, "nested")
	assert.Nil(t, err)
}

func TestAnalyzePathWithShowItemCountNonInteractive(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	out, err := runApp(
		&Flags{LogFile: "/dev/null", ShowItemCount: true},
		[]string{"test_dir"},
		false,
		testdev.DevicesInfoGetterMock{},
	)

	assert.Nil(t, err)
	assert.Regexp(t, regexp.MustCompile(`(?m)\s+\d+\s+/nested$`), out)
}

func TestSequentialScanning(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	out, err := runApp(
		&Flags{LogFile: "/dev/null", SequentialScanning: true},
		[]string{"test_dir"},
		false,
		testdev.DevicesInfoGetterMock{},
	)

	assert.Contains(t, out, "nested")
	assert.Nil(t, err)
}

func TestFollowSymlinks(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	out, err := runApp(
		&Flags{LogFile: "/dev/null", FollowSymlinks: true},
		[]string{"test_dir"},
		false,
		testdev.DevicesInfoGetterMock{},
	)

	assert.Contains(t, out, "nested")
	assert.Nil(t, err)
}

func TestShowAnnexedSize(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	out, err := runApp(
		&Flags{LogFile: "/dev/null", ShowAnnexedSize: true},
		[]string{"test_dir"},
		false,
		testdev.DevicesInfoGetterMock{},
	)

	assert.Contains(t, out, "nested")
	assert.Nil(t, err)
}

func TestExclusiveSize(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	out, err := runApp(
		&Flags{LogFile: "/dev/null", ExclusiveSize: true},
		[]string{"test_dir"},
		false,
		testdev.DevicesInfoGetterMock{},
	)

	assert.Contains(t, out, "nested")
	assert.Nil(t, err)
}

func TestAnalyzePathProfiling(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	out, err := runApp(
		&Flags{LogFile: "/dev/null", Profiling: true},
		[]string{"test_dir"},
		false,
		testdev.DevicesInfoGetterMock{},
	)

	assert.Contains(t, out, "nested")
	assert.Nil(t, err)
}

func TestAnalyzePathWithDefaultSorting(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	out, err := runApp(
		&Flags{
			LogFile: "/dev/null",
			Sorting: Sorting{
				By:    "name",
				Order: "asc",
			},
		},
		[]string{"test_dir"},
		true,
		testdev.DevicesInfoGetterMock{},
	)

	assert.Empty(t, out)
	assert.Nil(t, err)
}

func TestAnalyzePathWithStyle(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	out, err := runApp(
		&Flags{
			LogFile: "/dev/null",
			Style: Style{
				SelectedRow: ColorStyle{
					TextColor:       "black",
					BackgroundColor: "red",
				},
				Marked: ColorStyle{
					TextColor:       "white",
					BackgroundColor: "blue",
				},
				ProgressModal: ProgressModalOpts{
					CurrentItemNameMaxLen: 10,
				},
				Footer: FooterColorStyle{
					TextColor:       "black",
					BackgroundColor: "red",
					NumberColor:     "white",
				},
				Header: HeaderColorStyle{
					TextColor:       "black",
					BackgroundColor: "red",
					Hidden:          true,
				},
				ResultRow: ResultRowColorStyle{
					NumberColor:    "orange",
					DirectoryColor: "blue",
				},
				UseOldSizeBar:     true,
				ShowBarPercentage: true,
				ShowItemCountBar:  true,
			},
		},
		[]string{"test_dir"},
		true,
		testdev.DevicesInfoGetterMock{},
	)

	assert.Empty(t, out)
	assert.Nil(t, err)
}

func TestAnalyzePathNoUnicode(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	out, err := runApp(
		&Flags{
			LogFile:   "/dev/null",
			NoUnicode: true,
		},
		[]string{"test_dir"},
		false,
		testdev.DevicesInfoGetterMock{},
	)

	assert.Contains(t, out, "nested")
	assert.Nil(t, err)
}

func TestAnalyzePathWithChdir(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	out, err := runApp(
		&Flags{
			LogFile:   "/dev/null",
			ChangeCwd: true,
		},
		[]string{"test_dir"},
		true,
		testdev.DevicesInfoGetterMock{},
	)

	assert.Empty(t, out)
	assert.Nil(t, err)
}

func TestReadAnalysisFromFile(t *testing.T) {
	out, err := runApp(
		&Flags{LogFile: "/dev/null", InputFile: "../../../internal/testdata/test.json"},
		[]string{"test_dir"},
		false,
		testdev.DevicesInfoGetterMock{},
	)

	assert.NotEmpty(t, out)
	assert.Contains(t, out, "main.go")
	assert.Nil(t, err)
}

func TestReadAnalysisFromFileInTerminal(t *testing.T) {
	terminal, screen := testapp.CreateTestAppWithSimScreen(80, 25)
	defer terminal.Stop()
	drawn := make(chan struct{}, 1)
	terminal.SetAfterDrawFunc(func(frame tcell.Screen) {
		width, height := frame.Size()
		for y := range height {
			var row strings.Builder
			for x := range width {
				cell, _, _ := frame.Get(x, y)
				row.WriteString(cell)
			}
			if strings.Contains(row.String(), "main.go") {
				select {
				case drawn <- struct{}{}:
				default:
				}
				return
			}
		}
	})

	app := App{
		Flags:   &Flags{InputFile: "../../../internal/testdata/test.json"},
		Istty:   true,
		TermApp: terminal,
		Screen:  screen,
		Writer:  io.Discard,
	}
	done := make(chan error, 1)
	go func() { done <- app.Run() }()
	select {
	case err := <-done:
		t.Fatalf("gdu exited before displaying the imported report: %v", err)
	case <-drawn:
		require.NoError(t, screen.PostEvent(tcell.NewEventKey(tcell.KeyCtrlC, 0, tcell.ModNone)))
	case <-time.After(2 * time.Second):
		t.Fatal("gdu did not display main.go from the imported report")
	}
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(2 * time.Second):
		t.Fatal("gdu did not exit after Ctrl+C")
	}
}

func TestReadWrongAnalysisFromFile(t *testing.T) {
	out, err := runApp(
		&Flags{LogFile: "/dev/null", InputFile: "../../../internal/testdata/wrong.json"},
		[]string{"test_dir"},
		false,
		testdev.DevicesInfoGetterMock{},
	)

	assert.Empty(t, out)
	assert.Contains(t, err.Error(), "array of maps not found")
}

func TestWrongCombinationOfPrefixes(t *testing.T) {
	out, err := runApp(
		&Flags{NoPrefix: true, UseSIPrefix: true},
		[]string{"test_dir"},
		false,
		testdev.DevicesInfoGetterMock{},
	)

	assert.Empty(t, out)
	assert.Contains(t, err.Error(), "cannot be used at once")
}

func TestReadWrongAnalysisFromNotExistingFile(t *testing.T) {
	out, err := runApp(
		&Flags{LogFile: "/dev/null", InputFile: "xxx.json"},
		[]string{"test_dir"},
		false,
		testdev.DevicesInfoGetterMock{},
	)

	assert.Empty(t, out)
	assert.Contains(t, err.Error(), "no such file or directory")
}

func TestAnalyzePathWithErr(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	buff := bytes.NewBufferString("")

	app := App{
		Flags:       &Flags{LogFile: "/dev/null"},
		Args:        []string{"xxx"},
		Istty:       false,
		Writer:      buff,
		ErrWriter:   io.Discard,
		TermApp:     testapp.CreateMockedApp(false),
		Getter:      testdev.DevicesInfoGetterMock{},
		PathChecker: os.Stat,
	}
	err := app.Run()

	assert.Equal(t, "", strings.TrimSpace(buff.String()))
	assert.Contains(t, err.Error(), "no such file or directory")
}

func TestNoCross(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	out, err := runApp(
		&Flags{LogFile: "/dev/null", NoCross: true},
		[]string{"test_dir"},
		false,
		testdev.DevicesInfoGetterMock{},
	)

	assert.Contains(t, out, "nested")
	assert.Nil(t, err)
}

func TestWebFlagCreatesWebUIAndHonorsNoDelete(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	// Pre-bind the address so StartUILoop fails fast on net.Listen instead of
	// actually serving; this only needs to exercise createUI's webUI
	// construction and NoDelete wiring, not a live server.
	blocker, err := net.Listen("tcp", "127.0.0.1:0")
	assert.Nil(t, err)
	defer blocker.Close()

	_, err = runApp(
		&Flags{
			LogFile:      "/dev/null",
			Web:          true,
			NoDelete:     true,
			TrashCommand: "trash-put",
			WebConfig:    WebConfig{Listen: blocker.Addr().String()},
		},
		[]string{"test_dir"},
		false,
		testdev.DevicesInfoGetterMock{},
	)

	assert.ErrorContains(t, err, "binding")
}

func TestWebFlagRejectsInvalidCleanupRule(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()

	_, err := runApp(
		&Flags{
			LogFile: "/dev/null",
			Web:     true,
			Cleanup: CleanupConfig{Rules: []CleanupRule{{Category: "junk", Dir: "x"}}},
		},
		[]string{"test_dir"},
		false,
		testdev.DevicesInfoGetterMock{},
	)

	assert.ErrorContains(t, err, `cleanup config: cleanup rule 1: unknown category "junk"`)
}

func TestShellConfigFromYAML(t *testing.T) {
	var f Flags
	err := yaml.Unmarshal([]byte(`
shell: /usr/bin/fish
`), &f)
	assert.NoError(t, err)
	assert.Equal(t, "/usr/bin/fish", f.Shell)
}

func TestCleanupConfigFromYAML(t *testing.T) {
	var f Flags
	err := yaml.Unmarshal([]byte(`
cleanup:
  exclude: [~/work]
  rules:
    - category: build-artifact
      confidence: safe
      dir: .gradle
      markers: [build.gradle]
`), &f)
	assert.NoError(t, err)
	assert.Equal(t, cleanup.Config{
		Exclude: []string{"~/work"},
		Rules: []cleanup.Rule{{
			Category: cleanup.BuildArtifact, Confidence: cleanup.Safe,
			Dir: ".gradle", Markers: []string{"build.gradle"},
		}},
	}, f.Cleanup.config())
}

// nolint: unparam // Why: it's used in linux tests
func runApp(flags *Flags, args []string, istty bool, getter device.DevicesInfoGetter) (output string, err error) {
	buff := bytes.NewBufferString("")

	app := App{
		Flags:       flags,
		Args:        args,
		Istty:       istty,
		Writer:      buff,
		TermApp:     testapp.CreateMockedApp(false),
		Getter:      getter,
		PathChecker: testdir.MockedPathChecker,
	}
	err = app.Run()

	return strings.TrimSpace(buff.String()), err
}
