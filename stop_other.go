//go:build !unix

package candor

import "os/exec"

// stopWhole does nothing here: the end of the context stops only the program itself.
func stopWhole(*exec.Cmd) {}
