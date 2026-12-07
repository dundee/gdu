package stdout

import (
	"bytes"
	"io"
	"testing"

	"github.com/dundee/gdu/v6/internal/config"
	"github.com/dundee/gdu/v6/pkg/analyze"
	"github.com/stretchr/testify/assert"
)

func TestFormatSize(t *testing.T) {
	output := bytes.NewBuffer(make([]byte, 10))

	ui := CreateStdoutUI(
		output,
		io.Discard,
		analyze.CreateTopDirAnalyzer(),
		&config.Settings{Display: config.Display{Colors: true, Progress: true, ApparentSize: true}},
	)

	assert.Contains(t, ui.formatSize(1), "B")
	assert.Contains(t, ui.formatSize(1<<10+1), "KiB")
	assert.Contains(t, ui.formatSize(1<<20+1), "MiB")
	assert.Contains(t, ui.formatSize(1<<30+1), "GiB")
	assert.Contains(t, ui.formatSize(1<<40+1), "TiB")
	assert.Contains(t, ui.formatSize(1<<50+1), "PiB")
	assert.Contains(t, ui.formatSize(1<<60+1), "EiB")
}

func TestFormatSizeDec(t *testing.T) {
	output := bytes.NewBuffer(make([]byte, 10))

	ui := CreateStdoutUI(output, io.Discard, analyze.CreateTopDirAnalyzer(),
		&config.Settings{Display: config.Display{Colors: true, Progress: true, ApparentSize: true, SIPrefix: true}})

	assert.Contains(t, ui.formatSize(1), "B")
	assert.Contains(t, ui.formatSize(1<<10+1), "kB")
	assert.Contains(t, ui.formatSize(1<<20+1), "MB")
	assert.Contains(t, ui.formatSize(1<<30+1), "GB")
	assert.Contains(t, ui.formatSize(1<<40+1), "TB")
	assert.Contains(t, ui.formatSize(1<<50+1), "PB")
	assert.Contains(t, ui.formatSize(1<<60+1), "EB")
}

func TestFormatCount(t *testing.T) {
	output := bytes.NewBuffer(make([]byte, 10))
	ui := CreateStdoutUI(output, io.Discard, analyze.CreateTopDirAnalyzer(),
		&config.Settings{Display: config.Display{Colors: true, Progress: true, ApparentSize: true, SIPrefix: true}})

	assert.Equal(t, "42", ui.formatCount(42))
	assert.Equal(t, "1.5k", ui.formatCount(1500))
	assert.Equal(t, "2.5M", ui.formatCount(2500000))
	assert.Equal(t, "3.5G", ui.formatCount(3500000000))
}

func TestFormatSizeRaw(t *testing.T) {
	output := bytes.NewBuffer(make([]byte, 10))

	ui := CreateStdoutUI(output, io.Discard, analyze.CreateTopDirAnalyzer(),
		&config.Settings{Display: config.Display{Colors: true, Progress: true, ApparentSize: true, SIPrefix: true, NoPrefix: true}})

	assert.Equal(t, ui.formatSize(1), "1")
	assert.Equal(t, ui.formatSize(1<<10+1), "1025")
	assert.Equal(t, ui.formatSize(1<<20+1), "1048577")
	assert.Equal(t, ui.formatSize(1<<30+1), "1073741825")
	assert.Equal(t, ui.formatSize(1<<40+1), "1099511627777")
	assert.Equal(t, ui.formatSize(1<<50+1), "1125899906842625")
	assert.Equal(t, ui.formatSize(1<<60+1), "1152921504606846977")
}
func TestFormatSizeFixedUnitBinary(t *testing.T) {
	output := bytes.NewBuffer(make([]byte, 10))

	ui := CreateStdoutUI(output, io.Discard, analyze.CreateTopDirAnalyzer(), &config.Settings{Display: config.Display{FixedUnit: "k"}})
	assert.Equal(t, "0.1 KiB", ui.formatSize(100))
	assert.Equal(t, "1500.0 KiB", ui.formatSize(1536000))

	ui = CreateStdoutUI(output, io.Discard, analyze.CreateTopDirAnalyzer(), &config.Settings{Display: config.Display{FixedUnit: "m"}})
	assert.Equal(t, "0.1 MiB", ui.formatSize(100*1024))
	assert.Equal(t, "1500.0 MiB", ui.formatSize(1536000*1024))

	ui = CreateStdoutUI(output, io.Discard, analyze.CreateTopDirAnalyzer(), &config.Settings{Display: config.Display{FixedUnit: "g"}})
	assert.Equal(t, "0.1 GiB", ui.formatSize(100*1024*1024))
	assert.Equal(t, "1500.0 GiB", ui.formatSize(1536000*1024*1024))
}
func TestFormatSizeFixedUnitSI(t *testing.T) {
	output := bytes.NewBuffer(make([]byte, 10))

	// -k --si
	ui := CreateStdoutUI(output, io.Discard, analyze.CreateTopDirAnalyzer(), &config.Settings{Display: config.Display{SIPrefix: true, FixedUnit: "k"}})
	assert.Equal(t, "0.1 kB", ui.formatSize(100))
	assert.Equal(t, "1500.0 kB", ui.formatSize(15e+5))

	ui = CreateStdoutUI(output, io.Discard, analyze.CreateTopDirAnalyzer(), &config.Settings{Display: config.Display{SIPrefix: true, FixedUnit: "m"}})
	assert.Equal(t, "0.1 MB", ui.formatSize(1e+5))
	assert.Equal(t, "1500.0 MB", ui.formatSize(1.5e+9))

	ui = CreateStdoutUI(output, io.Discard, analyze.CreateTopDirAnalyzer(), &config.Settings{Display: config.Display{SIPrefix: true, FixedUnit: "g"}})
	assert.Equal(t, "0.1 GB", ui.formatSize(1e+8))
	assert.Equal(t, "1500.0 GB", ui.formatSize(1.5e+12))
}

func TestBlockSizeEnvironment(t *testing.T) {
	t.Setenv("BLOCK_SIZE", "1K")
	t.Setenv("BLOCKSIZE", "1MB")
	ui := CreateStdoutUI(bytes.NewBuffer(nil), io.Discard, analyze.CreateTopDirAnalyzer(), &config.Settings{})
	assert.Equal(t, "2", ui.formatSize(1025))
}

func TestBlockSizeEnvironmentFormats(t *testing.T) {
	tests := []struct {
		name      string
		blockSize string
		size      int64
		expected  string
	}{
		{name: "decimal suffix", blockSize: "kB", size: 1025, expected: "2kB"},
		{name: "numeric suffix", blockSize: "2kB", size: 1025, expected: "1"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv("BLOCK_SIZE", test.blockSize)
			t.Setenv("BLOCKSIZE", "")
			ui := CreateStdoutUI(bytes.NewBuffer(nil), io.Discard, analyze.CreateTopDirAnalyzer(), &config.Settings{})
			assert.Equal(t, test.expected, ui.formatSize(test.size))
		})
	}
}

func TestBlockSizeEnvironmentHumanReadableModes(t *testing.T) {
	t.Run("binary", func(t *testing.T) {
		t.Setenv("BLOCK_SIZE", "human-readable")
		ui := CreateStdoutUI(bytes.NewBuffer(nil), io.Discard, analyze.CreateTopDirAnalyzer(), &config.Settings{})
		assert.Equal(t, "1.0 KiB", ui.formatSize(1025))
	})
	t.Run("si", func(t *testing.T) {
		t.Setenv("BLOCK_SIZE", "si")
		ui := CreateStdoutUI(bytes.NewBuffer(nil), io.Discard, analyze.CreateTopDirAnalyzer(), &config.Settings{})
		assert.Equal(t, "1.0 kB", ui.formatSize(1025))
	})
}

func TestBlockSizeEnvironmentIsOverriddenByFlags(t *testing.T) {
	t.Setenv("BLOCK_SIZE", "1K")
	ui := CreateStdoutUI(bytes.NewBuffer(nil), io.Discard, analyze.CreateTopDirAnalyzer(), &config.Settings{Display: config.Display{NoPrefix: true}})
	assert.Equal(t, "1025", ui.formatSize(1025))
}

func TestBlockSizeEnvironmentSIFlagOverridesEnvironment(t *testing.T) {
	t.Setenv("BLOCK_SIZE", "1K")
	ui := CreateStdoutUI(bytes.NewBuffer(nil), io.Discard, analyze.CreateTopDirAnalyzer(), &config.Settings{Display: config.Display{SIPrefix: true}})
	assert.Equal(t, "1.0 kB", ui.formatSize(1025))
}
