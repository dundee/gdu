//go:build linux

package device

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"
)

func TestNoCrossUsesMountInfoFilesystem(t *testing.T) {
	root := t.TempDir()
	var stat unix.Stat_t
	require.NoError(t, unix.Stat(root, &stat))
	id := fmt.Sprintf("%d:%d", unix.Major(uint64(stat.Dev)), unix.Minor(uint64(stat.Dev)))
	otherID := fmt.Sprintf("%d:%d", unix.Major(uint64(stat.Dev)), unix.Minor(uint64(stat.Dev))^1)
	rootField := strings.ReplaceAll(root, " ", `\040`)
	input := fmt.Sprintf(`20 1 %s / %s rw shared:1 - ext4 /dev/example rw
21 20 %s /store %s/same ro - ext4 /dev/example rw
22 20 %s / %s/foreign rw - tmpfs tmpfs rw
`, id, rootField, id, rootField, otherID, rootField)

	mounts, err := readMountsFile(strings.NewReader(input))
	require.NoError(t, err)
	require.Len(t, mounts, 3)
	assert.Equal(t, "/dev/example", mounts[0].Name)
	assert.Equal(t, root, mounts[0].MountPoint)
	assert.Equal(t, "ext4", mounts[0].Fstype)
	require.NotNil(t, mounts[0].FilesystemID)
	assert.Equal(t, uint64(stat.Dev), *mounts[0].FilesystemID)
	assert.Equal(t, []string{filepath.Join(root, "foreign")}, GetNestedMountpointsPaths(root, mounts))
}

func TestMountInfoEscapedMountpoint(t *testing.T) {
	mounts, err := readMountsFile(strings.NewReader(
		`42 20 0:44 /with\040space /mnt/with\040space ro shared:2 master:1 - nfs server:/export rw`))

	require.NoError(t, err)
	require.Len(t, mounts, 1)
	assert.Equal(t, "server:/export", mounts[0].Name)
	assert.Equal(t, "/mnt/with space", mounts[0].MountPoint)
	assert.Equal(t, "nfs", mounts[0].Fstype)
}

func TestMountInfoOctalEscapes(t *testing.T) {
	// The kernel writes a space, tab, newline or backslash as \ooo.
	mounts, err := readMountsFile(strings.NewReader(
		`42 20 8:1 / /mnt/back\134slash\011tab rw shared:2 - ext4 /dev/disk/by-label/data\040disk rw
43 20 8:2 / /mnt/new\012line rw - ext4 /dev/sdb1 rw`))

	require.NoError(t, err)
	require.Len(t, mounts, 2)
	assert.Equal(t, "/mnt/back\\slash\ttab", mounts[0].MountPoint)
	assert.Equal(t, "/dev/disk/by-label/data disk", mounts[0].Name)
	assert.Equal(t, "/mnt/new\nline", mounts[1].MountPoint)

	mounts, err = readMountsFile(strings.NewReader(`/dev/sdc1 /mnt/legacy\134mount ext4 rw 0 0`))

	require.NoError(t, err)
	require.Len(t, mounts, 1)
	assert.Equal(t, "/mnt/legacy\\mount", mounts[0].MountPoint)
}

func TestMalformedMountInfoLinesAreSkipped(t *testing.T) {
	mounts, err := readMountsFile(strings.NewReader(`
20 1 0:11
21 1 0:12 / /missing-separator rw
22 1 0:13 / /missing-source rw - ext4
23 1 0:14 / /valid rw - ext4 /dev/example rw
`))

	require.NoError(t, err)
	require.Len(t, mounts, 1)
	assert.Equal(t, "/valid", mounts[0].MountPoint)
}

func TestLegacyMountTableRetainsMountpointExclusion(t *testing.T) {
	root := t.TempDir()
	point := filepath.Join(root, "nested")
	field := strings.ReplaceAll(point, " ", `\040`)
	mounts, err := readMountsFile(strings.NewReader("/dev/example " + field + " ext4 ro 0 0\n"))

	require.NoError(t, err)
	assert.Equal(t, []string{point}, GetNestedMountpointsPaths(root, mounts))
}

func TestUnknownRootFilesystemRetainsMountpointExclusion(t *testing.T) {
	root := filepath.Join(t.TempDir(), "missing")
	point := filepath.Join(root, "nested")
	mounts := Devices{{MountPoint: point, FilesystemID: new(uint64(1))}}

	assert.Equal(t, []string{point}, GetNestedMountpointsPaths(root, mounts))
}

func TestParseFilesystemID(t *testing.T) {
	for _, value := range []string{"", "missing", "-1:2", "1:-2", "4294967296:1", "1:4294967296", "1:2:3"} {
		t.Run(value, func(t *testing.T) {
			assert.Nil(t, parseFilesystemID(value))
		})
	}
	id := parseFilesystemID("0:0")
	require.NotNil(t, id)
	assert.Zero(t, *id)
}

func TestNoCrossIgnoresHiddenMountInfoRecords(t *testing.T) {
	root := t.TempDir()
	var stat unix.Stat_t
	require.NoError(t, unix.Stat(root, &stat))
	id := fmt.Sprintf("%d:%d", unix.Major(uint64(stat.Dev)), unix.Minor(uint64(stat.Dev)))
	otherID := fmt.Sprintf("%d:%d", unix.Major(uint64(stat.Dev)), unix.Minor(uint64(stat.Dev))^1)
	rootField := strings.ReplaceAll(root, " ", `\040`)
	input := fmt.Sprintf(`1 1 %s / / rw - ext4 /dev/example rw
22 20 %s / %s/same/hidden rw - tmpfs tmpfs rw
21 20 %s /store %s/same ro - ext4 /dev/example rw
20 1 %s / %s/same rw - tmpfs tmpfs rw
23 21 %s / %s/same/visible rw - tmpfs tmpfs rw
`, id, otherID, rootField, id, rootField, otherID, rootField, otherID, rootField)

	mounts, err := readMountsFile(strings.NewReader(input))
	require.NoError(t, err)
	require.Len(t, mounts, 3)
	assert.Equal(t, []string{filepath.Join(root, "same", "visible")}, GetNestedMountpointsPaths(root, mounts))
}

func TestNoCrossComparesSubvolumesOfTheSameBtrfs(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(root, "bind"), 0o755))
	// btrfs: stat gives another device number than the mount table, 0:0 here
	table := Device{Fstype: "btrfs", FilesystemID: parseFilesystemID("0:0")}
	at := func(path string) *Device {
		mount := table
		mount.MountPoint = path
		return &mount
	}

	mounts := Devices{at("/"), at(filepath.Join(root, "bind")), at("/proc"), at(filepath.Join(root, "gone"))}
	assert.Equal(t, []string{filepath.Join(root, "gone")}, GetNestedMountpointsPaths(root, mounts))
	// /proc stands for a mounted subvolume: stat gives a third number
	assert.Contains(t, GetNestedMountpointsPaths("/", mounts), "/proc")
}

func TestDefaultMountTableHasFilesystemIDs(t *testing.T) {
	mounts, err := Getter.GetMounts()
	require.NoError(t, err)
	for _, mount := range mounts {
		if mount.MountPoint == "/" {
			id, known := GetFilesystemID("/")
			require.True(t, known)
			require.NotNil(t, mount.FilesystemID)
			if mount.Fstype == "btrfs" {
				return // stat gives the number of the subvolume
			}
			assert.Equal(t, id, *mount.FilesystemID)
			return
		}
	}
	t.Fatal("root mount is missing")
}

func TestMountInfoParentCyclesAreBounded(t *testing.T) {
	mounts, err := readMountsFile(strings.NewReader(`1 2 0:1 / /first rw - tmpfs tmpfs rw
2 1 0:2 / /second rw - tmpfs tmpfs rw
`))

	require.NoError(t, err)
	assert.Len(t, mounts, 2)
}
