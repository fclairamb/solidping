package checkbrowser

import (
	"bytes"
	"context"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// emptyStartFailure is what chromedp reports when Chrome died before printing
// its DevTools URL AND the output was lost. chromedp reads Chrome's output
// from a StdoutPipe while another goroutine calls cmd.Wait, which closes that
// pipe as soon as the process exits: a Chrome that dies at once can have its
// output discarded before it is read, leaving this empty message and hiding
// the reason (for instance "No usable sandbox!").
const emptyStartFailure = "chrome failed to start:\n"

// diagnoseTimeout bounds the diagnostic re-run of a Chrome that failed to start.
const diagnoseTimeout = 5 * time.Second

// launchRecorder remembers the command line chromedp built for Chrome, so a
// start failure with lost output can be explained by running it once more.
type launchRecorder struct {
	mu   sync.Mutex
	path string
	args []string
}

func (l *launchRecorder) record(cmd *exec.Cmd) {
	platformCmdOptions(cmd)

	l.mu.Lock()
	defer l.mu.Unlock()

	l.path = cmd.Path
	l.args = append([]string{}, cmd.Args[1:]...)
}

// diagnose re-runs the recorded Chrome command, capturing its output the
// reliable way (exec.Cmd.CombinedOutput), and returns that output. It returns
// "" when nothing was recorded.
func (l *launchRecorder) diagnose(ctx context.Context) string {
	l.mu.Lock()
	path, args := l.path, l.args
	l.mu.Unlock()

	if path == "" {
		return ""
	}

	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), diagnoseTimeout)
	defer cancel()

	var out bytes.Buffer

	cmd := exec.CommandContext(ctx, path, args...)
	platformCmdOptions(cmd)
	cmd.Stdout = &out
	cmd.Stderr = &out
	_ = cmd.Run()

	return strings.TrimSpace(out.String())
}
