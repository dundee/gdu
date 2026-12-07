package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/dundee/gdu/v6/internal/testdev"
	"github.com/dundee/gdu/v6/internal/testdir"
	"github.com/stretchr/testify/assert"
)

func TestAnalyzePathWithExport(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()
	outFile := filepath.Join(t.TempDir(), "output.json")

	out, err := runApp(
		&Flags{LogFile: "/dev/null", OutputFile: outFile},
		[]string{"test_dir"},
		true,
		testdev.DevicesInfoGetterMock{},
	)

	assert.NotEmpty(t, out)
	assert.Nil(t, err)
}

func TestAnalyzePathWithCustomizedExport(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()
	outFile := filepath.Join(t.TempDir(), "output.json")

	out, err := runApp(
		&Flags{
			LogFile:     "/dev/null",
			OutputFile:  outFile,
			OutputAttrs: "asize,dsize",
		},
		[]string{"test_dir"},
		false,
		testdev.DevicesInfoGetterMock{},
	)

	assert.Empty(t, out)
	assert.NoError(t, err)

	content, err := os.ReadFile(outFile)
	assert.NoError(t, err)

	var report []any
	assert.NoError(t, json.Unmarshal(content, &report))
	assertOutputAttributes(t, report[3])
}

func assertOutputAttributes(t *testing.T, value any) {
	t.Helper()

	switch value := value.(type) {
	case []any:
		for _, child := range value {
			assertOutputAttributes(t, child)
		}
	case map[string]any:
		assert.Contains(t, value, "name")
		for attribute := range value {
			// a directory's totals go under gdu_asize and gdu_dsize
			assert.Contains(t, []string{"name", "asize", "dsize", "gdu_asize", "gdu_dsize"}, attribute)
		}
	default:
		t.Fatalf("unexpected JSON value %T", value)
	}
}

func TestOutputAttributesRequireExport(t *testing.T) {
	out, err := runApp(
		&Flags{LogFile: "/dev/null", OutputAttrs: "asize"},
		nil,
		false,
		testdev.DevicesInfoGetterMock{},
	)

	assert.Empty(t, out)
	assert.EqualError(t, err, "--output-attrs requires --output-file")
}

func TestOutputAttributesRejectUnknownAttribute(t *testing.T) {
	out, err := runApp(
		&Flags{LogFile: "/dev/null", OutputFile: "output.json", OutputAttrs: "size"},
		nil,
		false,
		testdev.DevicesInfoGetterMock{},
	)

	assert.Empty(t, out)
	assert.EqualError(t, err, `unknown JSON output attribute "size"`)
}

func TestAnalyzePathWithExportAndTop(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()
	outFile := filepath.Join(t.TempDir(), "output.json")

	out, err := runApp(
		&Flags{LogFile: "/dev/null", OutputFile: outFile, Top: 2},
		[]string{"test_dir"},
		false,
		testdev.DevicesInfoGetterMock{},
	)

	assert.Empty(t, out)
	assert.Nil(t, err)

	content, err := os.ReadFile(outFile)
	assert.Nil(t, err)
	assert.Contains(t, string(content), `"name":"file"`)
	assert.Contains(t, string(content), `"name":"file2"`)
	assert.Contains(t, string(content), `"name":"nested"`)
}

func TestAnalyzePathWithExportAndDepth(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()
	outFile := filepath.Join(t.TempDir(), "output.json")

	out, err := runApp(
		&Flags{LogFile: "/dev/null", OutputFile: outFile, Depth: 1},
		[]string{"test_dir"},
		false,
		testdev.DevicesInfoGetterMock{},
	)

	assert.Empty(t, out)
	assert.Nil(t, err)

	content, err := os.ReadFile(outFile)
	assert.Nil(t, err)
	assert.Contains(t, string(content), `"name":"nested"`)
	assert.NotContains(t, string(content), `"name":"subnested"`)
	assert.Regexp(t, `"name":"nested",("dsize":\d+,)?"gdu_asize":`, string(content))
	assert.Contains(t, string(content), `"items":`)
}

func TestAnalyzePathWithExportAndSummarize(t *testing.T) {
	fin := testdir.CreateTestDir()
	defer fin()
	outFile := filepath.Join(t.TempDir(), "output.json")

	out, err := runApp(
		&Flags{LogFile: "/dev/null", OutputFile: outFile, Summarize: true},
		[]string{"test_dir"},
		false,
		testdev.DevicesInfoGetterMock{},
	)

	assert.Empty(t, out)
	assert.Nil(t, err)

	content, err := os.ReadFile(outFile)
	assert.Nil(t, err)
	assert.Contains(t, string(content), "test_dir")
	assert.NotContains(t, string(content), `"name":"nested"`)
}
