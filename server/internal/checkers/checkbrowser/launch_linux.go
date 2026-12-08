package checkbrowser

import (
	"os"
	"os/exec"
	"syscall"
)

// platformCmdOptions repeats chromedp's own allocateCmdOptions, which our
// ModifyCmdFunc replaces: Chrome dies with the server.
func platformCmdOptions(cmd *exec.Cmd) {
	if _, ok := os.LookupEnv("LAMBDA_TASK_ROOT"); ok {
		return
	}

	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = new(syscall.SysProcAttr)
	}

	cmd.SysProcAttr.Pdeathsig = syscall.SIGKILL
}
