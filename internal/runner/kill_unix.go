//go:build unix

package runner

import (
	"os/exec"
	"sync"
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

// killedPGIDs guards against killing the same process group twice: after
// cmd.Wait reaps the process, cmd.Process is still non-nil and its pid may
// have been reused, so a second SIGKILL could hit an unrelated process. The
// map is bounded in practice (one entry per killed run; the TUI is a
// short-lived process).
var (
	killedMu    sync.Mutex
	killedPGIDs = map[int]bool{}
)

// killProcessGroup SIGKILLs the command's process group, killing the go tool
// and every child process it spawned (compiles, test binaries). Must be
// called after cmd.Start. It kills at most once per pid: a second call
// (e.g. the cancellation watcher racing cmd.Wait's reaping) is a no-op, so a
// stale or reused pgid is never signaled. Tolerated errors: ESRCH (the group
// is already gone) and EPERM (the process is no longer in the group); both
// mean the group is effectively dead.
func killProcessGroup(cmd *exec.Cmd) {
	if cmd.Process == nil {
		return
	}
	pid := cmd.Process.Pid
	killedMu.Lock()
	if killedPGIDs[pid] {
		killedMu.Unlock()
		return
	}
	killedPGIDs[pid] = true
	killedMu.Unlock()

	// Negative pid targets the process group with pgid == pid, which setPgid
	// arranged to be the command's own pid.
	_ = syscall.Kill(-pid, syscall.SIGKILL)
}
