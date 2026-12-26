package dialog

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/klka/candor"
)

// Terminal says how to ask a person in the terminal.
type Terminal struct {
	In  *bufio.Reader
	Out io.Writer
	// Secret reads a text without showing it. ok is false when there is no terminal.
	Secret func(ctx context.Context, prompt string) (text string, ok bool, err error)
	// Answers are known already, for example from flags. Their questions are not asked, and a wrong one ends the dialog.
	Answers map[string]string
	// Secrets are the same for questions for a secret.
	Secrets map[string]candor.Secret
	// Silent asks nothing. A question without an answer takes its default or ends the dialog.
	Silent bool
}

// tries is how often a person can answer a question.
const tries = 3

// Ask runs a dialog in the terminal and returns the name of the profile.
func Ask(ctx context.Context, d *Dialog, profile string, t Terminal) (string, error) {
	r, err := newRun(d, profile)
	if err != nil {
		return "", err
	}
	for ; r.at < len(d.Steps); r.at++ {
		if err := t.step(ctx, r); err != nil {
			return "", err
		}
	}
	return r.end(ctx)
}

func (t *Terminal) step(ctx context.Context, r *run) error {
	qs := r.questions(r.at)
	open := map[string]bool{} // the questions that the person answers now
	for _, q := range qs {
		_, known := t.Answers[q.ID]
		_, secret := t.Secrets[q.ID]
		open[q.ID] = !known && !secret
	}
	values := map[string]string{}
	asked := false
	for n := 1; ; n++ {
		for _, q := range qs {
			var err error
			switch {
			case q.Kind == Secret && open[q.ID]:
				asked = true
				if err = t.secret(ctx, r, q); err != nil {
					return err
				}
			case q.Kind == Secret:
				if s, ok := t.Secrets[q.ID]; ok {
					r.a.setSecret(q.ID, s)
				}
			case !open[q.ID]:
				if v, ok := t.Answers[q.ID]; ok {
					values[q.ID] = v
				}
			case t.Silent:
				if q.Required && q.Default == "" {
					return candor.Refuse(candor.InvalidInput, "answer the question "+q.ID, "there is no answer, and nobody can be asked", "give --"+q.ID)
				}
			default:
				asked = true
				if values[q.ID], err = t.ask(q); err != nil {
					return err
				}
			}
			open[q.ID] = false
		}
		usual := slices.DeleteFunc(slices.Clone(qs), func(q Question) bool { return q.Kind == Secret })
		errs := r.accept(usual, values)
		if len(errs) == 0 {
			if err := r.check(ctx); err != nil {
				errs = []error{err}
			}
		}
		if len(errs) == 0 {
			return nil
		}
		err := errs[0]
		again := t.again(qs, err)
		if !asked || n == tries || len(again) == 0 {
			return t.last(r, err)
		}
		fmt.Fprintf(t.Out, "%s. Try again.\n", candor.Line(r.a.scrub(cause(err))))
		for _, id := range again {
			open[id] = true
		}
	}
}

// last returns an error to the caller, without the place and without a secret.
func (t *Terminal) last(r *run, err error) error {
	var x *Error
	if errors.As(err, &x) {
		err = x.Err
	}
	if ref, ok := candor.AsRefusal(err); ok {
		ref.Cause, ref.Next = r.a.scrub(ref.Cause), r.a.scrub(ref.Next)
	}
	return err
}

func cause(err error) string {
	if r, ok := candor.AsRefusal(err); ok {
		return r.Cause
	}
	return err.Error()
}

// again names the questions that a new answer can help with. An answer that the caller gave is not asked for.
func (t *Terminal) again(qs []Question, err error) []string {
	switch candor.CodeOf(err) {
	case candor.InvalidInput, candor.TokenMissing, candor.TokenRejected, candor.TokenExpired, candor.NotFound, candor.Conflict:
	default:
		return nil
	}
	var out []string
	var x *Error
	at := errors.As(err, &x) && x.Question != ""
	for _, q := range qs {
		_, known := t.Answers[q.ID]
		_, secret := t.Secrets[q.ID]
		if known || secret || t.Silent {
			if at && x.Question == q.ID {
				return nil
			}
			continue
		}
		if !at || x.Question == q.ID {
			out = append(out, q.ID)
		}
	}
	return out
}

func (t *Terminal) ask(q Question) (string, error) {
	var more []string
	for _, v := range []string{q.choices(), q.Description, q.Placeholder} {
		if v != "" {
			more = append(more, v)
		}
	}
	switch {
	case q.Kind == Confirm:
		more = append(more, "true or false")
	case q.Default != "":
		more = append(more, "Enter for "+q.Default)
	}
	help := ""
	if len(more) > 0 {
		help = " (" + strings.Join(more, "; ") + ")"
	}
	fmt.Fprintf(t.Out, "%s%s: ", q.Title, help)
	line, err := t.In.ReadString('\n')
	if err != nil && line == "" {
		fmt.Fprintln(t.Out)
		return "", candor.Refuse(candor.InvalidInput, "answer the question "+q.ID, "the input ended before there was an answer", "answer it, or give --"+q.ID)
	}
	return line, nil
}

func (t *Terminal) secret(ctx context.Context, r *run, q Question) error {
	missing := candor.Refuse(candor.InvalidInput, "answer the question "+q.ID, "there is no terminal to ask for a secret", "see the help of the command for another way")
	if t.Silent || t.Secret == nil {
		return missing
	}
	var more []string
	if q.Description != "" {
		more = append(more, q.Description)
	}
	if q.Link != nil {
		more = append(more, q.Link.URL)
	}
	help := ""
	if len(more) > 0 {
		help = " (" + strings.Join(more, "; ") + ")"
	}
	if err := q.wrongTo(); err != nil {
		return err
	}
	to := ""
	if q.To != "" {
		to = " for " + q.To
	}
	v, ok, err := t.Secret(ctx, q.Title+to+help+": ")
	if err != nil {
		return err
	}
	if !ok {
		return missing
	}
	r.a.setSecret(q.ID, candor.NewSecret(tidy(v)))
	return nil
}
