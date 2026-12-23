package common_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
)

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
		{
			name:            "ignore with space after comma",
			ignoreTypes:     []string{"json", " yaml"},
			filename:        "test.yaml",
			expectedIgnored: true,
		},
		{
			name:            "ignore with space before dot",
			ignoreTypes:     []string{"json", " .yaml "},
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
			name:             "include with space after comma",
			includeTypes:     []string{"json", " yaml"},
			filename:         "test.yaml",
			expectedIncluded: true,
		},
		{
			name:             "include with space before dot",
			includeTypes:     []string{"json", " .yaml "},
			filename:         "test.yaml",
			expectedIncluded: true,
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
func BenchmarkCreateFileTypeFilter(b *testing.B) {
	ui := newTestUI()
	ui.SetIgnoreTypes([]string{".PNG", ".JPG", ".GIF", ".WEBP", ".MP4", ".MOV", ".ZIP", ".TAR", ".LOG", ".TMP"})
	filter := ui.CreateFileTypeFilter()
	names := []string{"main.go", "README.md", "config.yaml", "data.json", "archive.tar.gz"}

	b.ReportAllocs()
	i := 0
	for b.Loop() {
		if filter(names[i%len(names)]) {
			b.Fatal("unexpected ignore")
		}
		i++
	}
}
