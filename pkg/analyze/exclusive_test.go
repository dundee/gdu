package analyze

import (
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/dundee/gdu/v6/pkg/fs"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeMeter measures every regular file with allocated blocks as owning
// exclusive bytes and sharing shared bytes, as a filesystem with shared
// extents would.
type fakeMeter struct {
	exclusive, shared int64
	calls             atomic.Int32
}

func (m *fakeMeter) Measure(_ string, info os.FileInfo, usage int64) (exclusive, shared int64) {
	if !info.Mode().IsRegular() || usage == 0 {
		return usage, 0
	}
	m.calls.Add(1)
	return m.exclusive, m.shared
}

// fakeSharedUsage makes the scans with exclusive size on measure files with a
// fakeMeter, which it returns.
func fakeSharedUsage(t *testing.T, exclusive, shared int64) *fakeMeter {
	t.Helper()
	m := &fakeMeter{exclusive: exclusive, shared: shared}
	orig := newSharedUsageMeter
	t.Cleanup(func() { newSharedUsageMeter = orig })
	newSharedUsageMeter = func() sharedUsageMeter { return m }
	return m
}

// TestEveryAnalyzerUsesExclusiveSize runs on any filesystem, so that the
// wiring of every analyzer is exercised where no file shares its blocks.
func TestEveryAnalyzerUsesExclusiveSize(t *testing.T) {
	analyzers := append(parityAnalyzers(),
		parityAnalyzer{name: "parallel", analyzer: func(*testing.T) Analyzer { return CreateAnalyzer() }},
		parityAnalyzer{name: "top-dir", analyzer: func(*testing.T) Analyzer { return CreateTopDirAnalyzer() }},
	)
	for _, tc := range analyzers {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			sub := filepath.Join(dir, "sub")
			require.NoError(t, os.Mkdir(sub, 0o755))
			require.NoError(t, os.WriteFile(filepath.Join(dir, "a"), make([]byte, 8192), 0o644))
			require.NoError(t, os.WriteFile(filepath.Join(sub, "b"), make([]byte, 8192), 0o644))
			meter := fakeSharedUsage(t, 4096, 12288)

			a := tc.analyzer(t)
			root := a.AnalyzeDir(context.Background(), dir, Options{ExclusiveSize: true})
			root.UpdateStats(false)

			assert.Equal(t, int32(2), meter.calls.Load(), "each file is measured once")
			assert.Equal(t, 2*4096+dirOwnUsage(dir)+dirOwnUsage(sub), root.GetUsage())
			if tc.name == "top-dir" {
				return // keeps no shared bytes, it is never exported
			}
			for child := range root.GetFiles(fs.SortByName, fs.SortAsc) {
				if file, ok := child.(*File); ok {
					assert.Equal(t, int64(12288), file.GetSharedUsage(), "shared bytes of %s", child.GetName())
				}
			}
		})
	}
}

func TestScanMeasuresSharedUsageOnlyWithExclusiveSize(t *testing.T) {
	path := filepath.Join(t.TempDir(), "f")
	require.NoError(t, os.WriteFile(path, make([]byte, 8192), 0o644))
	info, err := os.Stat(path)
	require.NoError(t, err)
	fakeSharedUsage(t, 4096, 12288)

	off := (&BaseAnalyzer{}).begin(context.Background(), Options{})
	usage, shared := off.measureSharedUsage(path, info, 8192)
	assert.Equal(t, int64(8192), usage, "disabled keeps st_blocks")
	assert.Equal(t, int64(0), shared)

	on := (&BaseAnalyzer{}).begin(context.Background(), Options{ExclusiveSize: true})
	usage, shared = on.measureSharedUsage(path, info, 8192)
	assert.Equal(t, int64(4096), usage)
	assert.Equal(t, int64(12288), shared)
}
