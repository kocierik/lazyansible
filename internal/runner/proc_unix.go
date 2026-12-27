//go:build !windows

package runner

import (
	"os/exec"
	"syscall"
)

// isolate runs cmd in its own session: ssh cannot prompt on the TUI's terminal,
// and stopping the run reaches every child process, like ctrl+c in a shell.
func isolate(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGINT) }
}

// killGroup kills whatever is left of the run after the grace period.
func killGroup(cmd *exec.Cmd) { _ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
