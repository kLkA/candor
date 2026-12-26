//go:build unix

package candor

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

// stopWhole makes the end of the context stop the program and every process that it started. The
// program gets a session of its own, which is also a process group. A session without a terminal
// makes a read from /dev/tty fail at once. In a plain group of the background it would hang.
func stopWhole(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Cancel = func() error {
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	}
}
