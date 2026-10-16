//go:build windows

package runner

import "os/exec"

// Windows is not in the MVP scope. Unlike unix (where setpgid + SIGKILL to
// the process group kills the go tool and all its compile/test children in
// one shot), Windows has no portable process-group mechanism. setPgid is a
// no-op and killProcessGroup kills only the direct `go` child process; any
// children it spawned (compiles, test binaries) are not killed and may
// outlive the cancellation. This is a known limitation, not a bug.

// setPgid is a no-op on windows: there are no process groups in the posix
// sense; cancellation kills the process directly.
func setPgid(cmd *exec.Cmd) {}

// killProcessGroup kills the command's process on windows (there is no
// process group to kill; see the file header for the limitation). Must be
// called after cmd.Start; safe to call again (kills at most once per
// Runner, see killKilled).
func killProcessGroup(r *Runner, cmd *exec.Cmd) {
	if cmd.Process == nil {
		return
	}
	if r.killKilled.Load() != 0 {
		return
	}
	r.killKilled.Store(1)
	_ = cmd.Process.Kill()
}
