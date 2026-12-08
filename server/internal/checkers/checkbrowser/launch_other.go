//go:build !linux

package checkbrowser

import "os/exec"

// platformCmdOptions mirrors chromedp's allocateCmdOptions off Linux: nothing.
func platformCmdOptions(*exec.Cmd) {}
