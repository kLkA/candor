package candor

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
)

// Answer is the decision about one plan.
type Answer struct {
	Yes bool
	// Reason explains a no.
	Reason string
}

// Confirmer decides about a plan. An error counts as a no.
type Confirmer interface {
	Confirm(ctx context.Context, p *Plan) (Answer, error)
}

// ConfirmFunc makes a function a [Confirmer].
type ConfirmFunc func(ctx context.Context, p *Plan) (Answer, error)

func (f ConfirmFunc) Confirm(ctx context.Context, p *Plan) (Answer, error) { return f(ctx, p) }

// ConfirmTerminal shows the plan and asks a person. Only the full word "yes" is a yes.
type ConfirmTerminal struct {
	// Open gives the terminal. Nil opens /dev/tty, so text in a pipe cannot answer the question.
	Open func() (io.ReadWriteCloser, error)
}

func (t ConfirmTerminal) Confirm(ctx context.Context, p *Plan) (Answer, error) {
	open := t.Open
	if open == nil {
		open = func() (io.ReadWriteCloser, error) { return os.OpenFile("/dev/tty", os.O_RDWR, 0) }
	}
	tty, err := open()
	if err != nil {
		return Answer{}, errors.New("there is no terminal to ask in; a person must apply the plan in a terminal, or sign an approval")
	}
	defer tty.Close()
	fmt.Fprintf(tty, "%s\nApply this plan? Type yes: ", p.Text())
	type line struct {
		text string
		err  error
	}
	got := make(chan line, 1)
	go func() {
		text, err := bufio.NewReader(tty).ReadString('\n')
		got <- line{text, err}
	}()
	select {
	case <-ctx.Done():
		return Answer{}, ctx.Err()
	case l := <-got:
		if l.err != nil && l.text == "" {
			return Answer{}, errors.New("the terminal closed before an answer")
		}
		if text := strings.TrimSpace(l.text); text != "yes" {
			return Answer{Reason: "the person did not type yes"}, nil
		}
		return Answer{Yes: true}, nil
	}
}

// ConfirmProgram asks an external program. It gets the plan as JSON on standard input. Exit status 0 is a
// yes, and 1 is a no with the first line of its output as the reason. Everything else is an error,
// so it is a no too. The JSON holds also Plan.Payload, the raw input of the write.
//
// The end of the context stops the program and the processes that it started. The program has no
// terminal, so it cannot ask in the one of its caller; [ConfirmTerminal] does that.
type ConfirmProgram struct {
	Path string
	Args []string
	// Env is the environment of the program. Nil gives the environment of this process without the
	// variables in Hide.
	Env []string
	// Hide names variables that the program must not see, for example the one with the token.
	Hide []string
}

func (c ConfirmProgram) Confirm(ctx context.Context, p *Plan) (Answer, error) {
	raw, err := json.Marshal(p)
	if err != nil {
		return Answer{}, err
	}
	env := c.Env
	if env == nil {
		env = []string{}
		for _, kv := range os.Environ() {
			name, _, _ := strings.Cut(kv, "=")
			if !slices.Contains(c.Hide, name) {
				env = append(env, kv)
			}
		}
	}
	out, err := runProgram(ctx, c.Path, c.Args, env, bytes.NewReader(raw))
	var exit *exec.ExitError
	switch {
	case err == nil:
		return Answer{Yes: true}, nil
	case errors.As(err, &exit) && exit.ExitCode() == 1:
		reason, _, _ := strings.Cut(strings.TrimSpace(string(out)), "\n")
		return Answer{Reason: reason}, nil
	}
	return Answer{}, fmt.Errorf("the confirmation program: %w", err)
}
