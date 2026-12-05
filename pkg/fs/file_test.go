package fs_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/dundee/gdu/v6/pkg/analyze"
	"github.com/dundee/gdu/v6/pkg/fs"
)

func TestFilesRemoveReleasesRemovedEntry(t *testing.T) {
	kept := &analyze.File{Name: "entry"}
	removed := &analyze.File{Name: "entry"}
	files := fs.Files{kept, removed}

	remaining := files.Remove(removed)
	require.Len(t, remaining, 1)
	require.Same(t, kept, remaining[0])
	require.Nil(t, files[1], "the backing slice must not retain the removed file")
}
