package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/dundee/gdu/v6/internal/testdev"
	"github.com/dundee/gdu/v6/pkg/analyze"
	"github.com/dundee/gdu/v6/pkg/device"
	"github.com/gdamore/tcell/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Flags which contradict each other are refused before anything is set up,
// rather than one of them being silently ignored.
func TestConflictingFlagsAreRefused(t *testing.T) {
	for _, tc := range []struct {
		flags Flags
		want  string
	}{
		{Flags{NoPrefix: true, UseSIPrefix: true}, "--no-prefix and --si"},
		{Flags{BlockSize: "1K", UseSIPrefix: true}, "--block-size and --si"},
		{Flags{BlockSize: "1K", ShowInKiB: true}, "--block-size and --show-in-kib"},
		{Flags{BlockSize: "1K", NoPrefix: true}, "--block-size and --no-prefix"},
		{Flags{Interactive: true, NonInteractive: true}, "--interactive and --non-interactive"},
		{Flags{SequentialScanning: true, DbPath: "x.badger"}, "--sequential and --db"},
		{Flags{Web: true, OutputFile: "out.json"}, "--web and --output-file"},
		{Flags{Web: true, ShowDisks: true}, "--web and --show-disks"},
		{Flags{InputFile: "in.json", ReadFromStorage: true, DbPath: "x.badger"}, "--input-file and --read-from-storage"},
		{Flags{ShowDisks: true, InputFile: "in.json"}, "--show-disks and --input-file"},
		{Flags{ShowDisks: true, ReadFromStorage: true, DbPath: "x.badger"}, "--show-disks and --read-from-storage"},
		{Flags{OutputFile: "out.json", ShowDisks: true}, "--output-file and --show-disks"},
		{Flags{OutputFile: "out.json", InputFile: "in.json"}, "--output-file and --input-file"},
	} {
		tc.flags.LogFile = "/dev/null"
		_, err := runApp(&tc.flags, []string{"test_dir"}, false, testdev.DevicesInfoGetterMock{})

		assert.EqualError(t, err, tc.want+" cannot be used at once")
	}
}

// Resolving the settings leaves the flags as they were: they are the
// configuration the user gave, which --write-config saves.
func TestSettingsLeaveTheFlagsAlone(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	mount := filepath.Join(root, "mnt")
	flags := &Flags{NoCross: true, IgnoreDirs: []string{"/x"}}
	a := &App{Flags: flags, Getter: mountsGetter{mount}}

	s, err := a.settings([]string{root})

	require.NoError(t, err)
	assert.Equal(t, []string{"/x", mount}, s.Scan.IgnoreDirs)
	assert.Equal(t, []string{"/x"}, flags.IgnoreDirs)
}

// The terminal and web UIs use colours on their own screen; stdout and the
// export only when writing to a terminal.
func TestSettingsDisplayFollowsTheFrontend(t *testing.T) {
	for _, tc := range []struct {
		flags          Flags
		istty          bool
		colors, progrs bool
	}{
		{Flags{}, true, true, false},
		{Flags{NoColor: true}, true, false, false},
		{Flags{Web: true}, false, true, false},
		{Flags{NonInteractive: true}, true, true, true},
		{Flags{NonInteractive: true}, false, false, false},
		{Flags{NonInteractive: true, NoProgress: true, NoColor: true}, true, false, false},
		{Flags{OutputFile: "out.json"}, true, true, true},
		{Flags{OutputFile: "out.json"}, false, false, false},
	} {
		a := &App{Flags: &tc.flags, Istty: tc.istty}

		s, err := a.settings(nil)

		require.NoError(t, err)
		assert.Equal(t, tc.colors, s.Display.Colors, "%+v tty=%v", tc.flags, tc.istty)
		assert.Equal(t, tc.progrs, s.Display.Progress, "%+v tty=%v", tc.flags, tc.istty)
	}
}

// charsetScreen is a screen writing in charset.
type charsetScreen struct {
	tcell.Screen
	charset string
}

func (s charsetScreen) CharacterSet() string { return s.charset }

// A terminal whose charset cannot show the size bars, as with a locale that
// is not UTF-8, is drawn without Unicode, as --no-unicode draws it.
func TestSettingsDrawWithoutUnicodeOnATerminalThatCannotShowIt(t *testing.T) {
	for _, tc := range []struct {
		charset   string
		flags     Flags
		noUnicode bool
	}{
		{"UTF-8", Flags{}, false},
		{"utf8", Flags{}, false},
		{"UTF-16LE", Flags{}, false},
		{"UTF-8", Flags{NoUnicode: true}, true},
		{"US-ASCII", Flags{}, true},
		{"ISO-8859-1", Flags{}, true},
	} {
		a := &App{Flags: &tc.flags, Screen: charsetScreen{charset: tc.charset}}

		s, err := a.settings(nil)

		require.NoError(t, err)
		assert.Equal(t, tc.noUnicode, s.Display.NoUnicode, "%s %+v", tc.charset, tc.flags)
		assert.Equal(t, tc.noUnicode, s.TUI.Style.OldSizeBar, "%s %+v", tc.charset, tc.flags)
	}
}

// The analyzer is chosen in one place.
func TestAnalyzerChoice(t *testing.T) {
	for _, tc := range []struct {
		flags Flags
		want  any
	}{
		{Flags{}, &analyze.ParallelAnalyzer{}},
		{Flags{SequentialScanning: true}, &analyze.SequentialAnalyzer{}},
		{Flags{NonInteractive: true}, &analyze.TopDirAnalyzer{}},
		{Flags{NonInteractive: true, Top: 3}, &analyze.ParallelAnalyzer{}},
		{Flags{NonInteractive: true, Depth: 1}, &analyze.ParallelAnalyzer{}},
		{Flags{NonInteractive: true, SequentialScanning: true}, &analyze.SequentialAnalyzer{}},
		{Flags{DbPath: filepath.Join(t.TempDir(), "a.badger")}, &analyze.StoredAnalyzer{}},
		{Flags{NonInteractive: true, DbPath: filepath.Join(t.TempDir(), "a.sqlite")}, &analyze.SqliteAnalyzer{}},
	} {
		a := &App{Flags: &tc.flags, Istty: true}
		s, err := a.settings(nil)
		require.NoError(t, err)

		analyzer, err := a.analyzer(a.frontend(), &s)

		require.NoError(t, err)
		assert.IsType(t, tc.want, analyzer, "%+v", tc.flags)
	}
}

// mountsGetter reports one mount point.
type mountsGetter struct{ mount string }

func (m mountsGetter) GetDevicesInfo() (device.Devices, error) { return nil, nil }

func (m mountsGetter) GetMounts() (device.Devices, error) {
	return device.Devices{{Name: "/dev/x", MountPoint: m.mount}}, nil
}

func TestSettingsRejectInvalidTimeFilter(t *testing.T) {
	a := &App{Flags: &Flags{Since: "not-a-date"}}

	_, err := a.settings(nil)

	assert.ErrorContains(t, err, "invalid time filter")
}

func TestSettingsResolveTimeFilter(t *testing.T) {
	futureDate := time.Now().Add(48 * time.Hour).Format("2006-01-02")
	a := &App{Flags: &Flags{Since: futureDate}}

	s, err := a.settings(nil)

	require.NoError(t, err)
	if assert.NotNil(t, s.Scan.TimeFilter) {
		assert.False(t, s.Scan.TimeFilter.IncludeByTimeFilter(time.Now(), s.Scan.TimeLocation))
		assert.True(t, s.Scan.TimeFilter.IncludeByTimeFilter(time.Now().Add(72*time.Hour), s.Scan.TimeLocation))
	}
}

func TestBlockSizeOverridesEnvironment(t *testing.T) {
	t.Setenv("BLOCK_SIZE", "1M")
	t.Setenv("BLOCKSIZE", "1")
	path := filepath.Join(t.TempDir(), "sample")
	require.NoError(t, os.WriteFile(path, make([]byte, 1025), 0o600))

	for _, tc := range []struct{ value, want string }{
		{"", "1 sample"},
		{"1K", "2 sample"},
		{"1", "1025 sample"},
		{"kB", "2kB sample"},
		{"human-readable", "1.0 KiB sample"},
		{"si", "1.0 kB sample"},
	} {
		flags := &Flags{ShowApparentSize: true, Summarize: true, BlockSize: tc.value}
		out, err := runApp(flags, []string{path}, false, testdev.DevicesInfoGetterMock{})
		require.NoError(t, err)
		assert.Equal(t, tc.want, out, "block size %q", tc.value)
	}
}

func TestSettingsRejectInvalidBlockSize(t *testing.T) {
	a := &App{Flags: &Flags{BlockSize: "0"}}
	_, err := a.settings(nil)
	assert.ErrorContains(t, err, "--block-size")
}

func TestBlockSizeKeepsExportedBytes(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "sample"), make([]byte, 1025), 0o600))
	report := filepath.Join(t.TempDir(), "report.json")
	_, err := runApp(&Flags{BlockSize: "1K", OutputFile: report}, []string{dir}, false, testdev.DevicesInfoGetterMock{})
	require.NoError(t, err)
	content, err := os.ReadFile(report)
	require.NoError(t, err)
	assert.Contains(t, string(content), `"asize":1025`)
}

func TestSettingsResolveMinSize(t *testing.T) {
	a := &App{Flags: &Flags{MinSize: 1024}}

	s, err := a.settings(nil)

	require.NoError(t, err)
	assert.Equal(t, int64(1024), s.Scan.MinSize)
}

func TestSettingsResolveNoBidi(t *testing.T) {
	a := &App{Flags: &Flags{NoBidi: true}}

	s, err := a.settings(nil)

	require.NoError(t, err)
	assert.True(t, s.TUI.NoBidi)
}

func TestSettingsRejectNegativeMinSize(t *testing.T) {
	a := &App{Flags: &Flags{MinSize: -1}}

	err := a.validate(nil)

	assert.ErrorContains(t, err, "--min-size must be non-negative")
}

func TestMinSizeInNonInteractiveAndExportModes(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "scan")
	for path, size := range map[string]int{
		"below":          2,
		"boundary":       3,
		"sub/included":   4,
		"sub/also-below": 1,
		"zsh/only-below": 1,
	} {
		fullPath := filepath.Join(root, path)
		require.NoError(t, os.MkdirAll(filepath.Dir(fullPath), 0o755))
		require.NoError(t, os.WriteFile(fullPath, make([]byte, size), 0o600))
	}

	stdout, err := runApp(&Flags{LogFile: "/dev/null", MinSize: 3, ShowItemCount: true, Depth: 3},
		[]string{root}, false, testdev.DevicesInfoGetterMock{})
	require.NoError(t, err)
	assert.Contains(t, stdout, "boundary")
	assert.Contains(t, stdout, "included")
	assert.NotContains(t, stdout, "below")
	assert.NotContains(t, stdout, "zsh")

	report := filepath.Join(dir, "report.json")
	_, err = runApp(&Flags{LogFile: "/dev/null", MinSize: 3, OutputFile: report},
		[]string{root}, false, testdev.DevicesInfoGetterMock{})
	require.NoError(t, err)
	content, err := os.ReadFile(report)
	require.NoError(t, err)
	assert.Contains(t, string(content), `"name":"boundary"`)
	assert.Contains(t, string(content), `"name":"included"`)
	assert.NotContains(t, string(content), `"name":"below"`)
	assert.NotContains(t, string(content), `"name":"zsh"`)
}
