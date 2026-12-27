package runner

import (
	"os/exec"
	"strconv"
)

// isolate makes stopping the run end its child processes too: Windows only
// kills the process it is given.
// shortcut: Cygwin/MSYS children leave the process tree and survive, use a job
// object if ansible has to be supported there.
func isolate(cmd *exec.Cmd) {
	cmd.Cancel = func() error {
		if exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid)).Run() == nil {
			return nil
		}
		return cmd.Process.Kill()
	}
}

func killGroup(*exec.Cmd) {}
