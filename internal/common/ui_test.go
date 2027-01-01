// Package common contains commong logic and interfaces used across Gdu
// nolint: revive //Why: this is common package
package common

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/dundee/gdu/v6/internal/config"
	"github.com/dundee/gdu/v6/internal/timefilter"
	"github.com/dundee/gdu/v6/pkg/analyze"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFormatNumber(t *testing.T) {
	res := FormatNumber(1234567890)
	assert.Equal(t, "1,234,567,890", res)
}

// The scan settings are kept by the UI and passed to each scan, whichever
// analyzer is set.
func TestScanSettingsAreScanOptions(t *testing.T) {
	filter, err := timefilter.NewTimeFilter("2000-01-01", "", "", "", time.Now())
	require.NoError(t, err)
	ui := NewUI(nil, &config.Settings{Scan: config.Scan{
		FollowSymlinks:  true,
		AnnexedSize:     true,
		ExclusiveSize:   true,
		ArchiveBrowsing: true,
		MinSize:         1024,
		TimeFilter:      filter,
		TimeLocation:    time.UTC,
	}})
	ui.Analyzer = &MockedAnalyzer{}

	opts := ui.ScanOptions()

	assert.True(t, opts.FollowSymlinks)
	assert.True(t, opts.AnnexedSize)
	assert.True(t, opts.ExclusiveSize)
	assert.True(t, opts.ArchiveBrowsing)
	assert.NotNil(t, opts.TimeFilter)
	assert.Equal(t, int64(1024), opts.MinSize)
	assert.NotNil(t, opts.IgnoreDir)
	assert.Nil(t, opts.IgnoreFile, "no file is filtered by its name")
	assert.True(t, opts.FilteringFiles())
	assert.True(t, ui.IsFilteringFiles())
}

func TestScanOptionsByDefault(t *testing.T) {
	opts := (&UI{}).ScanOptions()

	assert.False(t, opts.FollowSymlinks || opts.AnnexedSize || opts.ExclusiveSize || opts.ArchiveBrowsing)
	assert.False(t, opts.FilteringFiles())
}

func TestMinSizeMarksScanAsFilteringFiles(t *testing.T) {
	ui := NewUI(nil, &config.Settings{Scan: config.Scan{MinSize: 1}})

	assert.True(t, ui.ScanOptions().FilteringFiles())
	assert.True(t, ui.IsFilteringFiles())
}

func TestNewUI(t *testing.T) {
	a := &MockedAnalyzer{}
	ui := NewUI(a, &config.Settings{
		Scan: config.Scan{IgnoreDirs: []string{"/data/abc"}, IncludeTypes: []string{"go"}, ExcludeTypes: []string{"txt"}},
		Display: config.Display{
			Colors: true, Progress: true, ApparentSize: true, RelativeSize: true, SIPrefix: true,
		},
	})

	assert.Equal(t, a, ui.Analyzer)
	assert.True(t, ui.ShouldDirBeIgnored("abc", "/data/abc"))
	assert.Equal(t, []string{"go"}, ui.IncludeTypes)
	assert.Equal(t, []string{"txt"}, ui.IgnoreTypes)
	assert.True(t, ui.UseColors && ui.ShowProgress && ui.ShowApparentSize && ui.ShowRelativeSize && ui.UseSIPrefix)
	assert.True(t, ui.IsFilteringFiles())
}

type MockedAnalyzer struct{}

// AnalyzeDir returns nothing
func (a *MockedAnalyzer) AnalyzeDir(context.Context, string, analyze.Options) analyze.Node {
	return nil
}

// GetProgress returns empty progress
func (a *MockedAnalyzer) GetProgress() analyze.Progress {
	return analyze.Progress{}
}

func TestSetBlockSizeFromEnvironment(t *testing.T) {
	t.Run("BLOCK_SIZE takes precedence", func(t *testing.T) {
		t.Setenv("BLOCK_SIZE", "1K")
		t.Setenv("BLOCKSIZE", "1MB")
		ui := &UI{}
		ui.SetBlockSizeFromEnvironment()

		formatted, ok := ui.FormatBlockSize(1025)
		assert.True(t, ok)
		assert.Equal(t, "2", formatted)
	})

	t.Run("BLOCKSIZE fallback", func(t *testing.T) {
		unsetBlockSizeEnvironment(t)
		t.Setenv("BLOCKSIZE", "2kB")
		ui := &UI{}
		ui.SetBlockSizeFromEnvironment()

		formatted, ok := ui.FormatBlockSize(2001)
		assert.True(t, ok)
		assert.Equal(t, "2", formatted)
	})

	t.Run("human readable", func(t *testing.T) {
		t.Setenv("BLOCK_SIZE", "human-readable")
		ui := &UI{}
		ui.SetBlockSizeFromEnvironment()

		_, ok := ui.FormatBlockSize(1)
		assert.False(t, ok)
		assert.False(t, ui.UseSIPrefix)
	})

	t.Run("si", func(t *testing.T) {
		t.Setenv("BLOCK_SIZE", "si")
		ui := &UI{}
		ui.SetBlockSizeFromEnvironment()

		assert.True(t, ui.UseSIPrefix)
	})

	t.Run("invalid value", func(t *testing.T) {
		t.Setenv("BLOCK_SIZE", "invalid")
		ui := &UI{}
		ui.SetBlockSizeFromEnvironment()

		_, ok := ui.FormatBlockSize(1)
		assert.False(t, ok)
	})

	t.Run("absent", func(t *testing.T) {
		unsetBlockSizeEnvironment(t)
		ui := &UI{}
		ui.SetBlockSizeFromEnvironment()

		_, ok := ui.FormatBlockSize(1)
		assert.False(t, ok)
	})
}

func TestFormatBlockSize(t *testing.T) {
	ui := &UI{blockSize: 1000, blockSuffix: "kB"}

	tests := []struct {
		size     int64
		expected string
	}{
		{size: -1, expected: "0kB"},
		{size: 0, expected: "0kB"},
		{size: 1000, expected: "1kB"},
		{size: 1001, expected: "2kB"},
	}

	for _, test := range tests {
		formatted, ok := ui.FormatBlockSize(test.size)
		assert.True(t, ok)
		assert.Equal(t, test.expected, formatted)
	}
}

func TestParseBlockSize(t *testing.T) {
	tests := []struct {
		value  string
		size   int64
		suffix string
		valid  bool
	}{
		{value: "1", size: 1, valid: true},
		{value: "k", size: 1 << 10, suffix: "k", valid: true},
		{value: "kB", size: 1e3, suffix: "kB", valid: true},
		{value: "1K", size: 1 << 10, valid: true},
		{value: "1M", size: 1 << 20, valid: true},
		{value: "1MB", size: 1e6, valid: true},
		{value: "1G", size: 1 << 30, valid: true},
		{value: "1GB", size: 1e9, valid: true},
		{value: "1T", size: 1 << 40, valid: true},
		{value: "1TB", size: 1e12, valid: true},
		{value: "1P", size: 1 << 50, valid: true},
		{value: "1PB", size: 1e15, valid: true},
		{value: "1E", size: 1 << 60, valid: true},
		{value: "1EB", size: 1e18, valid: true},
		{value: "", valid: false},
		{value: "0", valid: false},
		{value: "-1", valid: false},
		{value: "1Z", valid: false},
		{value: "8E", valid: false},
		{value: "999999999999999999999", valid: false},
		{value: "'1", valid: false},
	}

	for _, test := range tests {
		t.Run(test.value, func(t *testing.T) {
			size, suffix, ok := parseBlockSize(test.value)
			assert.Equal(t, test.valid, ok)
			if ok {
				assert.Equal(t, test.size, size)
				assert.Equal(t, test.suffix, suffix)
			}
		})
	}
}

func TestSplitSize(t *testing.T) {
	tests := []struct {
		name      string
		size      int64
		useSI     bool
		wantValue string
		wantUnit  string
	}{
		{name: "si_bytes", size: 512, useSI: true, wantValue: "512", wantUnit: " B"},
		{name: "si_kb", size: 1500, useSI: true, wantValue: "1.5", wantUnit: " kB"},
		{name: "si_mb", size: 2_500_000, useSI: true, wantValue: "2.5", wantUnit: " MB"},
		{name: "si_gb", size: 3_000_000_000, useSI: true, wantValue: "3.0", wantUnit: " GB"},
		{name: "si_tb", size: 4_000_000_000_000, useSI: true, wantValue: "4.0", wantUnit: " TB"},
		{name: "si_pb", size: 5_000_000_000_000_000, useSI: true, wantValue: "5.0", wantUnit: " PB"},
		{name: "si_eb", size: 6_000_000_000_000_000_000, useSI: true, wantValue: "6.0", wantUnit: " EB"},
		{name: "bin_bytes", size: 512, useSI: false, wantValue: "512", wantUnit: " B"},
		{name: "bin_kib", size: 1536, useSI: false, wantValue: "1.5", wantUnit: " KiB"},
		{name: "bin_mib", size: 2 * 1024 * 1024, useSI: false, wantValue: "2.0", wantUnit: " MiB"},
		{name: "bin_gib", size: 3 * 1024 * 1024 * 1024, useSI: false, wantValue: "3.0", wantUnit: " GiB"},
		{name: "bin_tib", size: 4 << 40, useSI: false, wantValue: "4.0", wantUnit: " TiB"},
		{name: "bin_pib", size: 5 << 50, useSI: false, wantValue: "5.0", wantUnit: " PiB"},
		{name: "bin_eib", size: 6 << 60, useSI: false, wantValue: "6.0", wantUnit: " EiB"},
		{name: "negative_bin", size: -2048, useSI: false, wantValue: "-2.0", wantUnit: " KiB"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotValue, gotUnit := SplitSize(tt.size, tt.useSI)
			assert.Equal(t, tt.wantValue, gotValue)
			assert.Equal(t, tt.wantUnit, gotUnit)
		})
	}
}

func TestSplitCount(t *testing.T) {
	tests := []struct {
		name      string
		count     int64
		wantValue string
		wantUnit  string
	}{
		{name: "plain", count: 42, wantValue: "42", wantUnit: ""},
		{name: "thousands", count: 1500, wantValue: "1.5", wantUnit: "k"},
		{name: "millions", count: 2_500_000, wantValue: "2.5", wantUnit: "M"},
		{name: "billions", count: 3_000_000_000, wantValue: "3.0", wantUnit: "G"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotValue, gotUnit := SplitCount(tt.count)
			assert.Equal(t, tt.wantValue, gotValue)
			assert.Equal(t, tt.wantUnit, gotUnit)
		})
	}
}

func unsetBlockSizeEnvironment(t *testing.T) {
	t.Helper()
	t.Setenv("BLOCK_SIZE", "")
	t.Setenv("BLOCKSIZE", "")
	os.Unsetenv("BLOCK_SIZE")
	os.Unsetenv("BLOCKSIZE")
}

func TestSplitSizeRoundsUpToNextUnit(t *testing.T) {
	tests := []struct {
		size  int64
		useSI bool
		want  string
	}{
		{1023, false, "1023 B"},
		{1 << 10, false, "1.0 KiB"},
		{1023 << 10, false, "1023.0 KiB"},
		{1<<20 - 100, false, "1023.9 KiB"},
		{1<<20 - 1, false, "1.0 MiB"},
		{1 << 20, false, "1.0 MiB"},
		{1<<30 - 1, false, "1.0 GiB"},
		{1<<40 - 1, false, "1.0 TiB"},
		{1<<50 - 1, false, "1.0 PiB"},
		{1<<60 - 1, false, "1.0 EiB"},
		{1 - 1<<20, false, "-1.0 MiB"},
		{999, true, "999 B"},
		{1e3, true, "1.0 kB"},
		{999_900, true, "999.9 kB"},
		{1e6 - 1, true, "1.0 MB"},
		{1e9 - 1, true, "1.0 GB"},
		{1e12 - 1, true, "1.0 TB"},
		{1e15 - 1, true, "1.0 PB"},
		{1e18 - 1, true, "1.0 EB"},
	}
	for _, tt := range tests {
		value, unit := SplitSize(tt.size, tt.useSI)
		assert.Equal(t, tt.want, value+unit, "size %d, SI %t", tt.size, tt.useSI)
	}
}

func TestSplitCountRoundsUpToNextUnit(t *testing.T) {
	tests := map[int64]string{
		999:     "999",
		1e3:     "1.0k",
		999_900: "999.9k",
		1e6 - 1: "1.0M",
		1e9 - 1: "1.0G",
	}
	for count, want := range tests {
		value, unit := SplitCount(count)
		assert.Equal(t, want, value+unit, "count %d", count)
	}
}
