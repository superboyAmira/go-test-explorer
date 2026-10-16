//go:build unix

package runner

import (
	"os/exec"
	"syscall"
)

// setPgid puts cmd into its own process group (pgid == the command's pid).
// It must be called before cmd.Start; the prerequisite for killing the whole
// group on cancellation.
func setPgid(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setpgid = true
}

// killProcessGroup SIGKILLs the command's process group, killing the go tool
// and every child process it spawned (compiles, test binaries). Must be
// called after cmd.Start. It kills at most once per Runner: a second call
// (e.g. the cancellation watcher racing cmd.Wait's reaping) is a no-op, so a
// stale or reused pgid is never signaled (after cmd.Wait reaps the process,
// cmd.Process is still non-nil and its pid may have been reused). The guard
// is the Runner's killKilled field (see runner.go) rather than a
// package-global map, so it is dropped with the Runner instead of
// accumulating forever; it is written by the cancellation watcher and read
// here on the same goroutine, so no synchronization is needed. Tolerated
// errors: ESRCH (the group is already gone) and EPERM (the process is no
// longer in the group); both mean the group is effectively dead.
func killProcessGroup(r *Runner, cmd *exec.Cmd) {
	if cmd.Process == nil {
		return
	}
	if r.killKilled.Load() != 0 {
		return
	}
	r.killKilled.Store(1)

	// Negative pid targets the process group with pgid == pid, which setPgid
	// arranged to be the command's own pid.
	_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
}
