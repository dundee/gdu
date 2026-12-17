package common_test

import (
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/dundee/gdu/v6/internal/common"
	"github.com/dundee/gdu/v6/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func init() {
	slog.SetLogLoggerLevel(slog.LevelWarn)
}

func TestIgnorePattern(t *testing.T) {
	re, err := common.IgnorePattern([]string{"[abc]+"}, "", "", nil)

	assert.Nil(t, err)
	assert.True(t, re.MatchString("aa"))
}

func TestIgnorePatternAnchoredSingleRelative(t *testing.T) {
	re, err := common.IgnorePattern([]string{"test_dir/abc"}, "", "", nil)

	assert.Nil(t, err)
	assert.True(t, re.MatchString("test_dir/abc"))
	assert.False(t, re.MatchString("test_dir/abcdef"))
}

func TestIgnorePatternAnchoredMiddleAlternative(t *testing.T) {
	re, err := common.IgnorePattern([]string{"aaa", `foo\.bak`, "ccc"}, "", "", nil)

	assert.Nil(t, err)
	assert.True(t, re.MatchString("foo.bak"))
	assert.False(t, re.MatchString("xfoo.baky"))
}

func TestIgnorePatternWithErr(t *testing.T) {
	re, err := common.IgnorePattern([]string{"[[["}, "", "", nil)

	assert.NotNil(t, err)
	assert.Nil(t, re)
}

func TestEmptyIgnore(t *testing.T) {
	ui := newTestUI()
	shouldBeIgnored := ui.CreateIgnoreFunc()

	assert.False(t, shouldBeIgnored("abc", "/abc"))
	assert.False(t, shouldBeIgnored("xxx", "/xxx"))
}

func TestIgnoreByAbsPath(t *testing.T) {
	ui := newTestUI()
	ui.SetIgnoreDirPaths([]string{"/abc"})
	shouldBeIgnored := ui.CreateIgnoreFunc()

	assert.True(t, shouldBeIgnored("abc", "/abc"))
	assert.False(t, shouldBeIgnored("xxx", "/xxx"))
}

// A directory given with a trailing separator is the same directory.
func TestIgnoreByAbsPathWithTrailingSeparator(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "abc")
	ui := newTestUI()
	ui.SetIgnoreDirPaths([]string{dir + string(filepath.Separator)})
	shouldBeIgnored := ui.CreateIgnoreFunc()

	assert.True(t, shouldBeIgnored("abc", dir))
	assert.False(t, shouldBeIgnored("abcd", dir+"d"))
}

func TestIgnoreByPattern(t *testing.T) {
	ui := newTestUI()
	err := ui.SetIgnoreDirPatterns([]string{"/[abc]+"})
	assert.Nil(t, err)
	shouldBeIgnored := ui.CreateIgnoreFunc()

	assert.True(t, shouldBeIgnored("aaa", "/aaa"))
	assert.True(t, shouldBeIgnored("aaa", "/aaabc"))
	assert.False(t, shouldBeIgnored("xxx", "/xxx"))
}

func TestIgnoreFromFile(t *testing.T) {
	ignoreFile := filepath.Join(t.TempDir(), "ignore")
	require.NoError(t, os.WriteFile(ignoreFile, []byte("/aaa\n/aaabc\n/[abd]+\n"), 0o600))

	ui := newTestUI()
	err := ui.SetIgnoreFromFile(ignoreFile)
	assert.Nil(t, err)
	shouldBeIgnored := ui.CreateIgnoreFunc()

	assert.True(t, shouldBeIgnored("aaa", "/aaa"))
	assert.True(t, shouldBeIgnored("aaabc", "/aaabc"))
	assert.True(t, shouldBeIgnored("aaabd", "/aaabd"))
	assert.False(t, shouldBeIgnored("xxx", "/xxx"))
}

func TestIgnoreFromNotExistingFile(t *testing.T) {
	ui := newTestUI()
	err := ui.SetIgnoreFromFile("xxx")
	assert.NotNil(t, err)
}

func TestIgnoreFromFileSkipsBlankLinesAndComments(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "ignore")
	content := "# a comment\n\n   \n/aaa\n  /bbb  \n"
	err := os.WriteFile(path, []byte(content), 0o600)
	assert.Nil(t, err)

	ui := newTestUI()
	err = ui.SetIgnoreFromFile(path)
	assert.Nil(t, err)
	shouldBeIgnored := ui.CreateIgnoreFunc()

	assert.True(t, shouldBeIgnored("aaa", "/aaa"))
	assert.True(t, shouldBeIgnored("bbb", "/bbb"))
	assert.False(t, shouldBeIgnored("xxx", "/xxx"))
}

func TestIgnoreFromFileInvalidPatternError(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "ignore")
	content := "/aaa\n*.class\n"
	err := os.WriteFile(path, []byte(content), 0o600)
	assert.Nil(t, err)

	ui := newTestUI()
	err = ui.SetIgnoreFromFile(path)
	assert.NotNil(t, err)
	assert.Contains(t, err.Error(), "line 2")
	assert.Contains(t, err.Error(), "*.class")
	assert.Contains(t, err.Error(), path)
}

func TestIgnoreHidden(t *testing.T) {
	ui := newTestUI()
	ui.SetIgnoreHidden(true)
	shouldBeIgnored := ui.CreateIgnoreFunc()

	assert.True(t, shouldBeIgnored(".git", "/aaa/.git"))
	assert.True(t, shouldBeIgnored(".bbb", "/aaa/.bbb"))
	assert.False(t, shouldBeIgnored("xxx", "/xxx"))
}

func TestIgnoreByAbsPathAndHidden(t *testing.T) {
	ui := newTestUI()
	ui.SetIgnoreDirPaths([]string{"/abc"})
	ui.SetIgnoreHidden(true)
	shouldBeIgnored := ui.CreateIgnoreFunc()

	assert.True(t, shouldBeIgnored("abc", "/abc"))
	assert.True(t, shouldBeIgnored(".git", "/aaa/.git"))
	assert.True(t, shouldBeIgnored(".bbb", "/aaa/.bbb"))
	assert.False(t, shouldBeIgnored("xxx", "/xxx"))
}

func TestIgnoreByAbsPathAndPattern(t *testing.T) {
	ui := newTestUI()
	ui.SetIgnoreDirPaths([]string{"/abc"})
	err := ui.SetIgnoreDirPatterns([]string{"/[abc]+"})
	assert.Nil(t, err)
	shouldBeIgnored := ui.CreateIgnoreFunc()

	assert.True(t, shouldBeIgnored("abc", "/abc"))
	assert.True(t, shouldBeIgnored("aabc", "/aabc"))
	assert.True(t, shouldBeIgnored("ccc", "/ccc"))
	assert.False(t, shouldBeIgnored("xxx", "/xxx"))
}

func TestIgnoreByPatternAndHidden(t *testing.T) {
	ui := newTestUI()
	err := ui.SetIgnoreDirPatterns([]string{"/[abc]+"})
	assert.Nil(t, err)
	ui.SetIgnoreHidden(true)
	shouldBeIgnored := ui.CreateIgnoreFunc()

	assert.True(t, shouldBeIgnored("abbc", "/abbc"))
	assert.True(t, shouldBeIgnored(".git", "/aaa/.git"))
	assert.True(t, shouldBeIgnored(".bbb", "/aaa/.bbb"))
	assert.False(t, shouldBeIgnored("xxx", "/xxx"))
}

func TestIgnoreByAll(t *testing.T) {
	ui := newTestUI()
	ui.SetIgnoreDirPaths([]string{"/abc"})
	err := ui.SetIgnoreDirPatterns([]string{"/[abc]+"})
	assert.Nil(t, err)
	ui.SetIgnoreHidden(true)
	shouldBeIgnored := ui.CreateIgnoreFunc()

	assert.True(t, shouldBeIgnored("abc", "/abc"))
	assert.True(t, shouldBeIgnored("aabc", "/aabc"))
	assert.True(t, shouldBeIgnored(".git", "/aaa/.git"))
	assert.True(t, shouldBeIgnored(".bbb", "/aaa/.bbb"))
	assert.False(t, shouldBeIgnored("xxx", "/xxx"))
}

func TestIgnoreByRelativePath(t *testing.T) {
	ui := newTestUI()
	ui.SetIgnoreDirPaths([]string{"test_dir/abc"})
	shouldBeIgnored := ui.CreateIgnoreFunc()

	assert.True(t, shouldBeIgnored("abc", "test_dir/abc"))
	absPath, err := filepath.Abs("test_dir/abc")
	assert.Nil(t, err)
	assert.True(t, shouldBeIgnored("abc", absPath))
	assert.False(t, shouldBeIgnored("xxx", "test_dir/xxx"))
}

func TestIgnoreByRelativePattern(t *testing.T) {
	ui := newTestUI()
	err := ui.SetIgnoreDirPatterns([]string{"test_dir/[abc]+"})
	assert.Nil(t, err)
	shouldBeIgnored := ui.CreateIgnoreFunc()

	assert.True(t, shouldBeIgnored("abc", "test_dir/abc"))
	absPath, err := filepath.Abs("test_dir/abc")
	assert.Nil(t, err)
	assert.True(t, shouldBeIgnored("abc", absPath))
	assert.False(t, shouldBeIgnored("xxx", "test_dir/xxx"))
}

// The working directory is a literal part of the absolute twin of a relative
// pattern, so regexp metacharacters in its name neither break the pattern nor
// change what it matches.
func TestIgnoreByRelativePatternInDirWithRegexpChars(t *testing.T) {
	for _, dirName := range []string{"my(proj", "c++", "Program Files (x86)", "a.b[1]"} {
		t.Run(dirName, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), dirName)
			require.NoError(t, os.Mkdir(dir, 0o755))
			t.Chdir(dir)
			cwd, err := os.Getwd()
			require.NoError(t, err)

			ui := newTestUI()
			require.NoError(t, ui.SetIgnoreDirPatterns([]string{"node_[a-z]+"}))
			shouldBeIgnored := ui.CreateIgnoreFunc()

			assert.True(t, shouldBeIgnored("node_modules", "node_modules"))
			assert.True(t, shouldBeIgnored("node_modules", filepath.Join(cwd, "node_modules")))
			assert.False(t, shouldBeIgnored("other", filepath.Join(cwd, "other")))
		})
	}
}

func TestIgnoreByRelativePatternWithParentDirInDirWithRegexpChars(t *testing.T) {
	parent := filepath.Join(t.TempDir(), "c++")
	dir := filepath.Join(parent, "sub")
	require.NoError(t, os.MkdirAll(dir, 0o755))
	t.Chdir(dir)
	cwd, err := os.Getwd()
	require.NoError(t, err)

	ui := newTestUI()
	require.NoError(t, ui.SetIgnoreDirPatterns([]string{"../cache"}))
	shouldBeIgnored := ui.CreateIgnoreFunc()

	assert.True(t, shouldBeIgnored("cache", filepath.Join(filepath.Dir(cwd), "cache")))
	assert.False(t, shouldBeIgnored("cache", filepath.Join(cwd, "cache")))
}

func TestIgnoreFromFileWithRelativePaths(t *testing.T) {
	ignoreFile := filepath.Join(t.TempDir(), "ignore")
	require.NoError(t, os.WriteFile(ignoreFile, []byte("test_dir/aaa\nnode_modules/[^/]+\n"), 0o600))

	ui := newTestUI()
	err := ui.SetIgnoreFromFile(ignoreFile)
	assert.Nil(t, err)
	shouldBeIgnored := ui.CreateIgnoreFunc()

	assert.True(t, shouldBeIgnored("aaa", "test_dir/aaa"))
	absPath, err := filepath.Abs("test_dir/aaa")
	assert.Nil(t, err)
	assert.True(t, shouldBeIgnored("aaa", absPath))
	assert.False(t, shouldBeIgnored("xxx", "test_dir/xxx"))
}

// The mount points of other devices are left out as exact paths, next to
// what the user left out, and a later device replaces them.
func TestIgnoreOtherDevices(t *testing.T) {
	ui := common.NewUI(nil, &config.Settings{Scan: config.Scan{IgnoreDirs: []string{"/user"}}})

	ui.IgnoreOtherDevices([]string{"/mnt/c++", "/mnt/a.b"})
	ignored := ui.CreateIgnoreFunc()

	assert.True(t, ignored("c++", "/mnt/c++"))
	assert.True(t, ignored("a.b", "/mnt/a.b"))
	assert.False(t, ignored("axb", "/mnt/axb"))
	assert.True(t, ignored("user", "/user"))

	ui.IgnoreOtherDevices([]string{"/other"})
	ignored = ui.CreateIgnoreFunc()

	assert.False(t, ignored("c++", "/mnt/c++"))
	assert.True(t, ignored("other", "/other"))
	assert.True(t, ignored("user", "/user"))
}
