package checkbrowser

import (
	"os"
	"os/exec"
	"syscall"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPlatformCmdOptions(t *testing.T) {
	t.Run("Chrome dies with the server", func(t *testing.T) {
		t.Setenv("LAMBDA_TASK_ROOT", "")
		require.NoError(t, os.Unsetenv("LAMBDA_TASK_ROOT"))

		cmd := exec.CommandContext(t.Context(), "/some/chrome")
		platformCmdOptions(cmd)

		require.NotNil(t, cmd.SysProcAttr)
		require.Equal(t, syscall.SIGKILL, cmd.SysProcAttr.Pdeathsig)
	})

	t.Run("existing attributes are kept", func(t *testing.T) {
		t.Setenv("LAMBDA_TASK_ROOT", "")
		require.NoError(t, os.Unsetenv("LAMBDA_TASK_ROOT"))

		cmd := exec.CommandContext(t.Context(), "/some/chrome")
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		platformCmdOptions(cmd)

		require.True(t, cmd.SysProcAttr.Setpgid)
		require.Equal(t, syscall.SIGKILL, cmd.SysProcAttr.Pdeathsig)
	})

	t.Run("Lambda leaves the command alone", func(t *testing.T) {
		t.Setenv("LAMBDA_TASK_ROOT", "/var/task")

		cmd := exec.CommandContext(t.Context(), "/some/chrome")
		platformCmdOptions(cmd)

		require.Nil(t, cmd.SysProcAttr)
	})
}
