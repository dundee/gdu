package main

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/dundee/gdu/v6/cmd/gdu/app"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHelpShowsShellCompletion(t *testing.T) {
	var output bytes.Buffer
	rootCmd.SetOut(&output)
	t.Cleanup(func() { rootCmd.SetOut(nil) })

	require.NoError(t, rootCmd.Help())
	assert.Contains(t, output.String(), "completion")
	for _, shell := range []string{"bash", "fish", "zsh"} {
		command, _, err := rootCmd.Find([]string{"completion", shell})
		require.NoError(t, err)
		assert.Equal(t, shell, command.Name())
	}
}

func TestNoViewFileFlagRegistered(t *testing.T) {
	flag := rootCmd.Flags().Lookup("no-view-file")
	if flag == nil {
		t.Fatal("expected no-view-file flag to be registered")
	}
}

func TestNoViewFileFlagCanBeSet(t *testing.T) {
	t.Cleanup(func() {
		_ = rootCmd.Flags().Set("no-view-file", "false")
	})

	err := rootCmd.Flags().Set("no-view-file", "true")
	if err != nil {
		t.Fatalf("expected setting no-view-file flag to succeed: %v", err)
	}

	if !af.NoViewFile {
		t.Fatal("expected NoViewFile to be true after setting flag")
	}
}

func TestShowSymlinkTargetFlagRegistered(t *testing.T) {
	flag := rootCmd.Flags().Lookup("show-symlink-target")
	if flag == nil {
		t.Fatal("expected show-symlink-target flag to be registered")
	}
	if flag.DefValue != "false" {
		t.Fatalf("expected show-symlink-target to default to false, got %q", flag.DefValue)
	}
}

func TestBlockSizeFlag(t *testing.T) {
	require.Empty(t, withConfig(t, nil, []byte("block-size: 1M\n")))
	require.Equal(t, "1M", af.BlockSize)
	flags := rootCmd.Flags()
	flag := flags.Lookup("block-size")
	require.NotNil(t, flag)

	for _, value := range []string{"", "0", "-1", "1Z", "8E"} {
		assert.ErrorContains(t, flag.Value.Set(value), "invalid block size")
	}
	require.NoError(t, flag.Value.Set("1K"))
	assert.Equal(t, "1K", af.BlockSize)
	assert.Equal(t, "show-relative-size", flags.ShorthandLookup("B").Name)
}

func TestMinSizeFlagRegistered(t *testing.T) {
	flag := rootCmd.Flags().Lookup("min-size")
	require.NotNil(t, flag)
	assert.Equal(t, "0", flag.DefValue)

	t.Cleanup(func() { _ = rootCmd.Flags().Set("min-size", "0") })
	require.NoError(t, rootCmd.Flags().Set("min-size", "1024"))
	assert.Equal(t, int64(1024), af.MinSize)
}

func TestShowSymlinkTargetFlagCanBeSet(t *testing.T) {
	t.Cleanup(func() {
		_ = rootCmd.Flags().Set("show-symlink-target", "false")
	})

	err := rootCmd.Flags().Set("show-symlink-target", "true")
	if err != nil {
		t.Fatalf("expected setting show-symlink-target flag to succeed: %v", err)
	}

	if !af.ShowSymlinkTarget {
		t.Fatal("expected ShowSymlinkTarget to be true after setting flag")
	}
}

func TestCtrlCQuitsFlagRegistered(t *testing.T) {
	flag := rootCmd.Flags().Lookup("ctrl-c-quits")
	if flag == nil {
		t.Fatal("expected ctrl-c-quits flag to be registered")
	}
	if flag.DefValue != "false" {
		t.Fatalf("expected ctrl-c-quits to default to false, got %q", flag.DefValue)
	}
}

func TestCtrlCQuitsFlagCanBeSet(t *testing.T) {
	t.Cleanup(func() {
		_ = rootCmd.Flags().Set("ctrl-c-quits", "false")
	})

	err := rootCmd.Flags().Set("ctrl-c-quits", "true")
	if err != nil {
		t.Fatalf("expected setting ctrl-c-quits flag to succeed: %v", err)
	}

	if !af.CtrlCQuits {
		t.Fatal("expected CtrlCQuits to be true after setting flag")
	}
}

func TestInteractiveFlagRegistered(t *testing.T) {
	flag := rootCmd.Flags().Lookup("interactive")
	if flag == nil {
		t.Fatal("expected interactive flag to be registered")
	}
}

func TestInteractiveFlagCanBeSet(t *testing.T) {
	t.Cleanup(func() {
		_ = rootCmd.Flags().Set("interactive", "false")
	})

	err := rootCmd.Flags().Set("interactive", "true")
	if err != nil {
		t.Fatalf("expected setting interactive flag to succeed: %v", err)
	}

	if !af.Interactive {
		t.Fatal("expected Interactive to be true after setting flag")
	}
}

func TestSetConfigFilePathWithSpaces(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "dir with spaces")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatalf("could not create temp dir: %v", err)
	}
	path := filepath.Join(dir, "my config.yaml")

	origArgs := os.Args
	origErr := configErr
	origAf := af
	t.Cleanup(func() {
		os.Args = origArgs
		configErr = origErr
		af = origAf
	})

	for _, args := range [][]string{
		{"gdu", "--config-file=" + path},
		{"gdu", "--config-file", path},
	} {
		af = &app.Flags{}
		configErr = nil
		os.Args = args

		setConfigFilePath()

		if af.CfgFile != path {
			t.Errorf("expected config file path %q for args %v, got %q", path, args, af.CfgFile)
		}
	}
}

func TestInitConfigMalformedSystemConfig(t *testing.T) {
	// Write invalid YAML to a temp file and point systemConfigPath at it.
	tmp := filepath.Join(t.TempDir(), "gdu.yaml")
	if err := os.WriteFile(tmp, []byte(":\tinvalid: yaml: {"), 0o600); err != nil {
		t.Fatalf("could not write temp config: %v", err)
	}

	origPath := systemConfigPath
	origErr := configErr
	origAf := af
	t.Cleanup(func() {
		systemConfigPath = origPath
		configErr = origErr
		af = origAf
	})

	systemConfigPath = tmp
	af = &app.Flags{}
	configErr = nil

	initConfig()

	if configErr == nil {
		t.Fatal("expected configErr to be set for malformed system config, got nil")
	}
}

func TestInitConfigMalformedUserConfig(t *testing.T) {
	// Write invalid YAML to a temp file and pass it via --config-file.
	tmp := filepath.Join(t.TempDir(), "user.yaml")
	if err := os.WriteFile(tmp, []byte(":\tinvalid: yaml: {"), 0o600); err != nil {
		t.Fatalf("could not write temp config: %v", err)
	}

	origArgs := os.Args
	origPath := systemConfigPath
	origErr := configErr
	origAf := af
	t.Cleanup(func() {
		os.Args = origArgs
		systemConfigPath = origPath
		configErr = origErr
		af = origAf
	})

	// Point system config at a nonexistent path so it is skipped cleanly.
	systemConfigPath = filepath.Join(t.TempDir(), "nonexistent.yaml")
	os.Args = []string{"gdu", "--config-file=" + tmp}
	af = &app.Flags{}
	configErr = nil

	initConfig()

	if configErr == nil {
		t.Fatal("expected configErr to be set for malformed user config, got nil")
	}
}

// A config file that is just null, as an empty YAML document can be, sets
// nothing: it must neither crash gdu nor clear what the other file set.
func TestInitConfigNullConfigs(t *testing.T) {
	dir := t.TempDir()
	systemPath := filepath.Join(dir, "gdu.yaml")
	userPath := filepath.Join(dir, "user.yaml")

	origArgs := os.Args
	origPath := systemConfigPath
	origErr := configErr
	origAf := af
	t.Cleanup(func() {
		os.Args = origArgs
		systemConfigPath = origPath
		configErr = origErr
		af = origAf
	})

	for _, doc := range []string{"null\n", "---\n~\n", "~"} {
		for _, systemDoc := range []string{doc, "no-color: true\n"} {
			if err := os.WriteFile(systemPath, []byte(systemDoc), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(userPath, []byte(doc), 0o600); err != nil {
				t.Fatal(err)
			}
			systemConfigPath = systemPath
			os.Args = []string{"gdu", "--config-file=" + userPath}
			af = &app.Flags{ShowApparentSize: true}
			configErr = nil

			initConfig()
			setDefaults()

			if configErr != nil {
				t.Fatalf("%q: unexpected config error: %v", doc, configErr)
			}
			if !af.ShowApparentSize {
				t.Errorf("%q: the null config cleared a value set before it", doc)
			}
			if wantNoColor := systemDoc != doc; af.NoColor != wantNoColor {
				t.Errorf("%q: NoColor = %v, want %v", doc, af.NoColor, wantNoColor)
			}
		}
	}
}

// A config file that cannot be read is reported on stderr, naming the file,
// rather than only in the log, which is /dev/null by default.
func TestBrokenConfigIsReported(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "gdu.yaml")
	require.NoError(t, os.WriteFile(path, []byte(":\tinvalid: yaml: {"), 0o600))

	origArgs, origPath, origErr, origAf := os.Args, systemConfigPath, configErr, af
	t.Cleanup(func() {
		os.Args, systemConfigPath, configErr, af = origArgs, origPath, origErr, origAf
	})
	systemConfigPath = filepath.Join(dir, "missing.yaml")
	os.Args = []string{"gdu", "--config-file=" + path}
	af = &app.Flags{}
	configErr = nil

	initConfig()
	var stderr bytes.Buffer
	reportConfigError(&stderr)

	assert.Contains(t, stderr.String(), "gdu: ignoring the config file: "+path+":")
}

// --max-cores bounds the processors of the process, at most as many as the
// machine has; without it, the runtime's default stays.
func TestSetMaxProcs(t *testing.T) {
	orig := runtime.GOMAXPROCS(0)
	t.Cleanup(func() { runtime.GOMAXPROCS(orig) })

	setMaxProcs(1)
	assert.Equal(t, 1, runtime.GOMAXPROCS(0))

	for _, n := range []int{0, -100} {
		setMaxProcs(n)
		assert.Equal(t, 1, runtime.GOMAXPROCS(0), "%d leaves GOMAXPROCS alone", n)
	}

	setMaxProcs(runtime.NumCPU() + 1)
	assert.Equal(t, runtime.NumCPU(), runtime.GOMAXPROCS(0), "more than the machine has is bounded by it")
}

func TestMaxCoresDefaultsToTheRuntime(t *testing.T) {
	assert.Equal(t, "0", rootCmd.Flags().Lookup("max-cores").DefValue)
}
