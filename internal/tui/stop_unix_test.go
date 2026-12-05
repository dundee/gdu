//go:build darwin || linux

package tui

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"os"
	"os/exec"
	"syscall"
	"testing"
	"time"

	"github.com/dundee/gdu/v6/internal/testapp"
	"github.com/gdamore/tcell/v2"
	"github.com/stretchr/testify/require"
)

func TestCtrlZSuspendAndResume(t *testing.T) {
	const childEnv = "GDU_TEST_CTRL_Z_CHILD"
	if os.Getenv(childEnv) == "1" {
		app, screen := testapp.CreateTestAppWithSimScreen(40, 10)
		defer screen.Fini()
		ui := &UI{app: app}
		require.Nil(t, ui.keyPressed(tcell.NewEventKey(tcell.KeyCtrlZ, 0, tcell.ModNone)))
		return
	}

	exe, err := os.Executable()
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	args := []string{"-test.run=^TestCtrlZSuspendAndResume$"}
	if coverdir := flag.Lookup("test.gocoverdir"); coverdir != nil && coverdir.Value.String() != "" {
		args = append(args, "-test.gocoverdir="+coverdir.Value.String())
	}
	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.Env = append(cmd.Environ(), childEnv+"=1")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	var output bytes.Buffer
	cmd.Stdout, cmd.Stderr = &output, &output
	require.NoError(t, cmd.Start())

	var status syscall.WaitStatus
	for {
		_, err = syscall.Wait4(cmd.Process.Pid, &status, syscall.WUNTRACED, nil)
		if !errors.Is(err, syscall.EINTR) {
			break
		}
	}
	var resumeErr error
	if status.Stopped() {
		resumeErr = cmd.Process.Signal(syscall.SIGCONT)
	}
	waitErr := cmd.Wait()
	require.NoError(t, err, "waiting for Ctrl+Z: %s", output.String())
	require.Equal(t, syscall.SIGTSTP, status.StopSignal(), "waiting for Ctrl+Z: %s", output.String())
	require.NoError(t, resumeErr)
	require.NoError(t, waitErr, "resuming after Ctrl+Z: %s", output.String())
}
