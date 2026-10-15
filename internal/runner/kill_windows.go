//go:build windows

package runner

import "os/exec"

// setPgid is a no-op on windows: there are no process groups in the posix
// sense; cancellation kills the process directly.
func setPgid(cmd *exec.Cmd) {}

// killProcessGroup kills the command's process on windows (there is no
// process group to kill). Must be called after cmd.Start; safe to call again.
func killProcessGroup(cmd *exec.Cmd) {
	if cmd.Process == nil {
		return
	}
	_ = cmd.Process.Kill()
}
