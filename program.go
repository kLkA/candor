package candor

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os/exec"
	"time"
)

// maxOutput is far more than a token or the reason of a no needs.
const maxOutput = 64 << 10

var errTooMuch = errors.New("it printed too much")

// runProgram runs a program and returns its standard output. The end of the context, or too much
// output, stops the program and the processes that it started. A nil env is the one of this process.
func runProgram(ctx context.Context, path string, args, env []string, in io.Reader) ([]byte, error) {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Env, cmd.Stdin = env, in
	out := &limited{full: func() { cancel(errTooMuch) }}
	cmd.Stdout = out
	stopWhole(cmd)
	// A process that the program left behind can keep the output open. Do not wait for it.
	cmd.WaitDelay = time.Second
	err := cmd.Run()
	switch {
	case context.Cause(ctx) == errTooMuch:
		return nil, errTooMuch
	case errors.Is(err, exec.ErrWaitDelay): // the program itself ended with exit status 0
		err = nil
	}
	return out.buf.Bytes(), err
}

// limited keeps the output of a program up to maxOutput.
type limited struct {
	buf  bytes.Buffer // not embedded, because io.Copy would then use its ReadFrom and pass by the limit
	full func()
}

func (l *limited) Write(p []byte) (int, error) {
	if l.buf.Len()+len(p) > maxOutput {
		l.full()
		return 0, errTooMuch
	}
	return l.buf.Write(p)
}
