//go:build unix

package runner

import (
	"os"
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
// and every child process it spawned (compiles, test binaries).
func killProcessGroup(r *Runner, cmd *exec.Cmd) {
	killOnce(r, cmd, func(p *os.Process) {
		// Negative pid targets the process group with pgid == pid, which
		// setPgid arranged to be the command's own pid.
		_ = syscall.Kill(-p.Pid, syscall.SIGKILL)
	})
}
