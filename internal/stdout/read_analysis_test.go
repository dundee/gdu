package stdout

import (
	"bytes"
	"io"
	"os"
	"testing"

	"github.com/dundee/gdu/v6/internal/config"
	"github.com/dundee/gdu/v6/pkg/analyze"
	"github.com/stretchr/testify/assert"
)

func TestReadAnalysisWithColor(t *testing.T) {
	input, err := os.OpenFile("../testdata/test.json", os.O_RDONLY, 0o644)
	assert.Nil(t, err)

	output := bytes.NewBuffer(make([]byte, 10))

	ui := CreateStdoutUI(
		output,
		io.Discard,
		analyze.CreateTopDirAnalyzer(),
		&config.Settings{Display: config.Display{Colors: true, Progress: true, ApparentSize: true}},
	)
	err = ui.ReadAnalysis(input)

	assert.Nil(t, err)
	assert.Contains(t, output.String(), "main.go")
}

func TestReadAnalysisBw(t *testing.T) {
	input, err := os.OpenFile("../testdata/test.json", os.O_RDONLY, 0o644)
	assert.Nil(t, err)

	output := bytes.NewBuffer(make([]byte, 10))

	ui := CreateStdoutUI(output, io.Discard, analyze.CreateTopDirAnalyzer(), &config.Settings{})
	err = ui.ReadAnalysis(input)

	assert.Nil(t, err)
	assert.Contains(t, output.String(), "main.go")
}

func TestReadAnalysisWithWrongFile(t *testing.T) {
	input, err := os.OpenFile("../testdata/wrong.json", os.O_RDONLY, 0o644)
	assert.Nil(t, err)

	output := bytes.NewBuffer(make([]byte, 10))

	ui := CreateStdoutUI(
		output,
		io.Discard,
		analyze.CreateTopDirAnalyzer(),
		&config.Settings{Display: config.Display{Colors: true, Progress: true, ApparentSize: true}},
	)
	err = ui.ReadAnalysis(input)

	assert.NotNil(t, err)
}

func TestReadAnalysisWithSummarize(t *testing.T) {
	input, err := os.OpenFile("../testdata/test.json", os.O_RDONLY, 0o644)
	assert.Nil(t, err)

	output := bytes.NewBuffer(make([]byte, 10))

	ui := CreateStdoutUI(output, io.Discard, analyze.CreateTopDirAnalyzer(), &config.Settings{Display: config.Display{Summarize: true}})
	err = ui.ReadAnalysis(input)

	assert.Nil(t, err)
	assert.Contains(t, output.String(), " gdu\n")
}

func TestReadAnalysisWithSummarizeOfRootDirectory(t *testing.T) {
	input := bytes.NewBufferString(`[1,2,{"progname":"gdu"},[{"name":"/"},{"name":"file","asize":5,"dsize":4096}]]`)
	output := &bytes.Buffer{}

	ui := CreateStdoutUI(output, io.Discard, analyze.CreateTopDirAnalyzer(), &config.Settings{Display: config.Display{Summarize: true}})
	err := ui.ReadAnalysis(input)

	assert.Nil(t, err)
	assert.Contains(t, output.String(), " /\n")
}

func TestReadAnalysisWithSummarizeAndTop(t *testing.T) {
	input, err := os.OpenFile("../testdata/test.json", os.O_RDONLY, 0o644)
	assert.Nil(t, err)

	output := bytes.NewBuffer(make([]byte, 10))

	ui := CreateStdoutUI(output, io.Discard, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{Summarize: true, Top: 2}})
	err = ui.ReadAnalysis(input)

	assert.Nil(t, err)

	out := output.String()
	// --top wins over --summarize, the same way it does for a scan
	assert.Contains(t, out, "/home/gdu/app/app_test.go")
	assert.NotContains(t, out, " gdu\n")
}

func TestReadAnalysisWithTop(t *testing.T) {
	input, err := os.OpenFile("../testdata/test.json", os.O_RDONLY, 0o644)
	assert.Nil(t, err)

	output := bytes.NewBuffer(make([]byte, 10))

	ui := CreateStdoutUI(output, io.Discard, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{Top: 2}})
	err = ui.ReadAnalysis(input)

	assert.Nil(t, err)

	out := output.String()
	// the two largest files of the imported analysis, printed by their path
	// instead of the plain listing of the root
	assert.Contains(t, out, "/home/gdu/app/app_test.go")
	assert.Contains(t, out, "/home/gdu/app/app.go")
	assert.NotContains(t, out, "/home/gdu/main.go")
	assert.NotContains(t, out, "app_linux_test.go")
}

func TestReadAnalysisWithDepth(t *testing.T) {
	input, err := os.OpenFile("../testdata/test.json", os.O_RDONLY, 0o644)
	assert.Nil(t, err)

	output := bytes.NewBuffer(make([]byte, 10))

	ui := CreateStdoutUI(output, io.Discard, analyze.CreateAnalyzer(), &config.Settings{Display: config.Display{Depth: 1}})
	err = ui.ReadAnalysis(input)

	assert.Nil(t, err)

	out := output.String()
	assert.Contains(t, out, "/home/gdu\n")
	assert.Contains(t, out, "/home/gdu/app\n")
	assert.Contains(t, out, "/home/gdu/main.go\n")
	// depth 1 stops at the direct children of the root
	assert.NotContains(t, out, "/home/gdu/app/app.go")
}
