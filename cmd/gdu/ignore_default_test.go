package main

import (
	"slices"
	"testing"
)

func TestDefaultIgnoreDirsLeaveWindowsFoldersAlone(t *testing.T) {
	if dirs := defaultIgnoreDirs(osWindows); len(dirs) != 0 {
		t.Errorf("Windows leaves out %v by default, which would drop C:\\dev and the like", dirs)
	}
	if dirs := defaultIgnoreDirs("linux"); !slices.Contains(dirs, "/proc") {
		t.Errorf("Linux defaults %v, want the virtual filesystems", dirs)
	}
}
