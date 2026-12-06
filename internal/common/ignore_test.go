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

func TestShouldFileBeIgnoredByType(t *testing.T) {
	tests := []struct {
		name            string
		ignoreTypes     []string
		filename        string
		expectedIgnored bool
	}{
		{
			name:            "no ignore types",
			ignoreTypes:     []string{},
			filename:        "test.yaml",
			expectedIgnored: false,
		},
		{
			name:            "ignore yaml",
			ignoreTypes:     []string{"yaml"},
			filename:        "test.yaml",
			expectedIgnored: true,
		},
		{
			name:            "ignore json",
			ignoreTypes:     []string{"json"},
			filename:        "test.json",
			expectedIgnored: true,
		},
		{
			name:            "ignore multiple types",
			ignoreTypes:     []string{"yaml", "json"},
			filename:        "test.yaml",
			expectedIgnored: true,
		},
		{
			name:            "ignore multiple types - not matched",
			ignoreTypes:     []string{"yaml", "json"},
			filename:        "test.txt",
			expectedIgnored: false,
		},

		{
			name:            "ignore with uppercase",
			ignoreTypes:     []string{"YAML"},
			filename:        "test.yaml",
			expectedIgnored: true,
		},
		{
			name:            "ignore file without extension",
			ignoreTypes:     []string{"yaml"},
			filename:        "test",
			expectedIgnored: false,
		},
		{
			name:            "ignore with dot in extension",
			ignoreTypes:     []string{".yaml"},
			filename:        "test.yaml",
			expectedIgnored: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ui := newTestUI()
			ui.SetIgnoreTypes(tt.ignoreTypes)
			if len(tt.ignoreTypes) > 0 {
				assert.True(t, ui.IsFilteringFiles())
			} else {
				assert.False(t, ui.IsFilteringFiles())
			}

			actual := ui.ShouldFileBeIgnoredByType(tt.filename)
			assert.Equal(t, tt.expectedIgnored, actual)
		})
	}
}

func TestShouldFileBeIncludedByType(t *testing.T) {
	tests := []struct {
		name             string
		includeTypes     []string
		filename         string
		expectedIncluded bool
	}{
		{
			name:             "no include types",
			includeTypes:     []string{},
			filename:         "test.yaml",
			expectedIncluded: true,
		},
		{
			name:             "include yaml",
			includeTypes:     []string{"yaml"},
			filename:         "test.yaml",
			expectedIncluded: true,
		},
		{
			name:             "include json",
			includeTypes:     []string{"json"},
			filename:         "test.json",
			expectedIncluded: true,
		},
		{
			name:             "include multiple types",
			includeTypes:     []string{"yaml", "json"},
			filename:         "test.yaml",
			expectedIncluded: true,
		},
		{
			name:             "include multiple types - not matched",
			includeTypes:     []string{"yaml", "json"},
			filename:         "test.txt",
			expectedIncluded: false,
		},

		{
			name:             "include with uppercase",
			includeTypes:     []string{"YAML"},
			filename:         "test.yaml",
			expectedIncluded: true,
		},
		{
			name:             "include file without extension",
			includeTypes:     []string{"yaml"},
			filename:         "test",
			expectedIncluded: false,
		},
		{
			name:             "include with dot in extension",
			includeTypes:     []string{".yaml"},
			filename:         "test.yaml",
			expectedIncluded: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ui := newTestUI()
			ui.SetIncludeTypes(tt.includeTypes)
			if len(tt.includeTypes) > 0 {
				assert.True(t, ui.IsFilteringFiles())
			} else {
				assert.False(t, ui.IsFilteringFiles())
			}

			actual := ui.ShouldFileBeIncludedByType(tt.filename)
			assert.Equal(t, tt.expectedIncluded, actual)
		})
	}
}

func TestCreateFileTypeFilter(t *testing.T) {
	tests := []struct {
		name             string
		includeTypes     []string
		ignoreTypes      []string
		filename         string
		expectedFiltered bool
	}{
		{
			name:             "no filters",
			includeTypes:     []string{},
			ignoreTypes:      []string{},
			filename:         "test.yaml",
			expectedFiltered: false,
		},
		{
			name:             "include filter - matched",
			includeTypes:     []string{"yaml"},
			ignoreTypes:      []string{},
			filename:         "test.yaml",
			expectedFiltered: false,
		},
		{
			name:             "include filter - not matched",
			includeTypes:     []string{"json"},
			ignoreTypes:      []string{},
			filename:         "test.yaml",
			expectedFiltered: true,
		},
		{
			name:             "ignore filter - matched",
			includeTypes:     []string{},
			ignoreTypes:      []string{"yaml"},
			filename:         "test.yaml",
			expectedFiltered: true,
		},
		{
			name:             "ignore filter - not matched",
			includeTypes:     []string{},
			ignoreTypes:      []string{"json"},
			filename:         "test.yaml",
			expectedFiltered: false,
		},
		{
			name:             "include filter takes precedence",
			includeTypes:     []string{"yaml"},
			ignoreTypes:      []string{"yaml"},
			filename:         "test.yaml",
			expectedFiltered: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ui := newTestUI()
			ui.SetIncludeTypes(tt.includeTypes)
			ui.SetIgnoreTypes(tt.ignoreTypes)

			filter := ui.CreateFileTypeFilter()
			var actual bool
			if filter == nil {
				// When filter is nil, no filtering is applied, so file should not be filtered
				actual = false
			} else {
				actual = filter(tt.filename)
			}
			assert.Equal(t, tt.expectedFiltered, actual)
		})
	}
}

func TestFileTypeFilterWithRealFiles(t *testing.T) {
	// Create a temporary directory with test files
	tmpDir := t.TempDir()

	// Create test files
	testFiles := []struct {
		name     string
		content  string
		expected bool // expected to be included
	}{
		{"test.yaml", "key: value", true},
		{"test.json", "{\"key\": \"value\"}", true},
		{"test.txt", "plain text", false},
		{"test.go", "package main", false},
		{"noextension", "no extension", false},
	}

	for _, tf := range testFiles {
		filePath := filepath.Join(tmpDir, tf.name)
		err := os.WriteFile(filePath, []byte(tf.content), 0644)
		assert.NoError(t, err)
	}

	// Test include filter
	ui := newTestUI()
	ui.SetIncludeTypes([]string{"yaml", "json"})
	filter := ui.CreateFileTypeFilter()

	for _, tf := range testFiles {
		actual := filter(tf.name)
		expected := !tf.expected // filter returns true if file should be filtered out
		assert.Equal(t, expected, actual, "Failed for file: %s", tf.name)
	}

	// Test ignore filter
	ui2 := newTestUI()
	ui2.SetIgnoreTypes([]string{"txt", "go"})
	filter2 := ui2.CreateFileTypeFilter()

	for _, tf := range testFiles {
		actual := filter2(tf.name)
		// For ignore filter, yaml and json should not be filtered, txt and go should be filtered
		expected := tf.name == "test.txt" || tf.name == "test.go"
		assert.Equal(t, expected, actual, "Failed for file: %s", tf.name)
	}
}

func TestCreateFileTypeFilterReturnsNilWhenNoFiltering(t *testing.T) {
	ui := newTestUI()
	// No include or ignore types set
	filter := ui.CreateFileTypeFilter()
	assert.Nil(t, filter, "CreateFileTypeFilter should return nil when no filtering is configured")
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

func BenchmarkCreateFileTypeFilter(b *testing.B) {
	ui := newTestUI()
	ui.SetIgnoreTypes([]string{".PNG", ".JPG", ".GIF", ".WEBP", ".MP4", ".MOV", ".ZIP", ".TAR", ".LOG", ".TMP"})
	filter := ui.CreateFileTypeFilter()
	names := []string{"main.go", "README.md", "config.yaml", "data.json", "archive.tar.gz"}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if filter(names[i%len(names)]) {
			b.Fatal("unexpected ignore")
		}
	}
}
