// Package dialog asks a person for what a tool needs, step by step. One definition serves two runners: [Ask] asks in the terminal, and
// [Serve] talks with a host program over standard input and output. The document docs/host.md has the messages.
package dialog

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/klka/candor"
	"github.com/klka/candor/describe"
)

// Definition is a dialog of a tool. The description of the tool holds its first part.
type Definition struct {
	describe.Dialog
	// New makes the steps for one run. profile is empty when the dialog needs none.
	New func(profile string) (*Dialog, error)
}

// Dialog is one run.
type Dialog struct {
	// Title is the heading for the present answers, such as "Connect Example". It can be nil.
	Title func(a *Answers) string
	// About names a dialog that is not finished, in one short line. It can be nil.
	About func(a *Answers) string
	Steps []Step
	// End does what the dialog is for, such as to save a profile, and gives the name of the profile. Nothing may be stored before it.
	End func(ctx context.Context, a *Answers) (profile string, err error)
}

// Step is a part of a dialog that is answered at once.
type Step struct {
	ID string
	// Questions gives the questions, which can depend on earlier answers. Without a question the step is not shown, but it is checked.
	// A question for a secret stands alone.
	Questions func(a *Answers) []Question
	// Working is a short text that the person sees during Check, or empty when it is quick.
	Working string
	// Check looks at the answers of this step. It can change them with Set. An error for one question is an [*Error]. A dialog that goes on
	// after a pause does not run the checks of the earlier steps again, so a step takes what it needs from the answers.
	Check func(ctx context.Context, a *Answers) error
	// Report gives the result of an earlier check, to show beside the questions.
	Report func(a *Answers) *Report
}

// Report is what a check found out.
type Report struct {
	Account string `json:"account"`
	Can     []Can  `json:"can"`
}

// Can is one line of a report, such as "Read issues" and "Yes".
type Can struct {
	Title  string `json:"title"`
	Answer string `json:"answer"`
}

// Link is an https address with its name.
type Link struct {
	Title string `json:"title"`
	URL   string `json:"url"`
}

// The kinds of a question.
const (
	Choice  = "choice"
	Text    = "text"
	Secret  = "secret"
	Confirm = "confirm" // the answer is true or false
	File    = "file"    // a path on this computer
)

// URI is the format of a question for an address with http or https.
const URI = "uri"

// Question is one question.
type Question struct {
	ID    string `json:"id"`
	Kind  string `json:"kind"`
	Title string `json:"title"`
	// Description is one line of help, and Link the page where the person gets the value.
	Description string `json:"description,omitempty"`
	Link        *Link  `json:"link,omitempty"`
	// To is the full address that gets a secret, with its scheme and port, as the tool will use it. The person reads it before the secret
	// goes there. Take it from the client that sends the secret and not from the answer, because the two can differ.
	To string `json:"to,omitempty"`
	// Placeholder is an example of an answer.
	Placeholder string `json:"placeholder,omitempty"`
	// Default is used when the answer is empty.
	Default string `json:"default,omitempty"`
	// Suggested is a value from somebody else. The runner sets it from the first message of the host.
	Suggested *Suggestion `json:"suggested,omitempty"`
	// Value is what the person has answered before, after a step back, an error or a pause. The runner sets it. A secret has none.
	Value    string   `json:"value,omitempty"`
	Options  []Option `json:"options,omitempty"`
	Format   string   `json:"format,omitempty"`
	Required bool     `json:"required,omitempty"`
	// Max is the largest number of characters, or zero.
	Max int `json:"max,omitempty"`
}

// Suggestion is a value and where it comes from.
type Suggestion struct {
	Value  string `json:"value"`
	Origin string `json:"origin,omitempty"`
}

// Option is one answer of a choice.
type Option struct {
	Const string `json:"const"`
	Title string `json:"title"`
}

// Error is an error of one question.
type Error struct {
	Question string
	Err      error
}

func (e *Error) Error() string { return e.Err.Error() }
func (e *Error) Unwrap() error { return e.Err }

// At returns the error for a question, or nil when err is nil.
func At(question string, err error) error {
	if err == nil {
		return nil
	}
	return &Error{question, err}
}

func wrong(question, cause, next string) error {
	return At(question, candor.Refuse(candor.InvalidInput, "answer the question "+question, cause, next))
}

// Answers are the answers of one run.
type Answers struct {
	// Profile is the one that the dialog is about, or empty.
	Profile string

	values  map[string]string
	secrets map[string]candor.Secret
	// used holds every secret of the run, also a refused one, because an error about it is shown when it is gone from secrets.
	used []candor.Secret
}

func (a *Answers) setSecret(question string, s candor.Secret) {
	a.secrets[question] = s
	a.used = append(a.used, s)
}

// Get returns an answer that is no secret, or "".
func (a *Answers) Get(question string) string { return a.values[question] }

// Set changes an answer, for example to a shorter form.
func (a *Answers) Set(question, value string) { a.values[question] = value }

// Secret returns the answer of a question for a secret. It is never written anywhere by this package.
func (a *Answers) Secret(question string) candor.Secret { return a.secrets[question] }

// scrub takes the secrets out of a text.
func (a *Answers) scrub(text string) string {
	for _, s := range a.used {
		text = s.Scrub(text)
	}
	return text
}

// tidy takes away what a paste brings along: spaces and line ends around it, and the marks of a terminal.
func tidy(v string) string {
	return strings.TrimSpace(strings.NewReplacer("\x1b[200~", "", "\x1b[201~", "").Replace(v))
}

// checkTime is the limit for one Check or End.
const checkTime = 2 * time.Minute

// run is the state of a dialog for both runners.
type run struct {
	d     *Dialog
	a     *Answers
	at    int
	limit time.Duration
}

func newRun(d *Dialog, profile string) (*run, error) {
	r := &run{d: d, a: &Answers{Profile: profile, values: map[string]string{}, secrets: map[string]candor.Secret{}}, limit: checkTime}
	if len(d.Steps) == 0 || d.End == nil {
		return nil, errors.New("the dialog has no step or no end")
	}
	return r, nil
}

func (r *run) step() *Step { return &r.d.Steps[r.at] }

func (r *run) questions(n int) []Question {
	if q := r.d.Steps[n].Questions; q != nil {
		return q(r.a)
	}
	return nil
}

func secretIn(qs []Question) bool {
	return slices.ContainsFunc(qs, func(q Question) bool { return q.Kind == Secret })
}

// accept takes the answers of the present step. It checks what a question says about its answer, because a host may not have done it.
func (r *run) accept(qs []Question, values map[string]string) []error {
	var errs []error
	known := map[string]bool{}
	changed := false
	for _, q := range qs {
		known[q.ID] = true
		if q.Kind == Secret {
			errs = append(errs, wrong(q.ID, "a secret came as a usual answer", "send it as a secret"))
			continue
		}
		v := tidy(values[q.ID])
		if v == "" {
			v = q.Default
		}
		if v != r.a.values[q.ID] {
			changed = true
		}
		// The answer stays also when it is wrong, so that the person can correct it.
		r.a.values[q.ID] = v
		if err := q.check(v); err != nil {
			errs = append(errs, err)
		}
	}
	for _, id := range slices.Sorted(maps.Keys(values)) {
		if !known[id] {
			errs = append(errs, At("", candor.Refuse(candor.InvalidInput, "answer the step "+r.step().ID, fmt.Sprintf("the step has no question %q", id), "answer only its questions")))
		}
	}
	if changed {
		r.forget(r.at + 1)
	}
	return errs
}

// forget drops the answers from a step on, because they can depend on an earlier one that is different now.
func (r *run) forget(from int) {
	keep := map[string]bool{}
	for n := range from {
		for _, q := range r.questions(n) {
			keep[q.ID] = true
		}
	}
	maps.DeleteFunc(r.a.values, func(id, _ string) bool { return !keep[id] })
	maps.DeleteFunc(r.a.secrets, func(id string, _ candor.Secret) bool { return !keep[id] })
}

// maxTo is the largest address of [Question].To in characters.
const maxTo = 300

// wrongTo says what is wrong with the address of a question for a secret. A person must be able to trust it.
func (q *Question) wrongTo() error {
	if q.To == "" {
		return nil
	}
	u, err := url.Parse(q.To)
	switch {
	case q.Kind != Secret:
		return fmt.Errorf("the question %s is not for a secret, and it names an address that gets one", q.ID)
	case err != nil || u.Scheme != "http" && u.Scheme != "https" || u.Host == "" || u.User != nil || candor.Line(q.To) != q.To:
		return fmt.Errorf("the question %s names something else than an address with http or https that gets the secret", q.ID)
	case utf8.RuneCountInString(q.To) > maxTo:
		return fmt.Errorf("the address that gets the secret of the question %s has more than %d characters", q.ID, maxTo)
	}
	return nil
}

func (q *Question) check(v string) error {
	if v == "" {
		if q.Required {
			return wrong(q.ID, "there was no answer", "answer it")
		}
		return nil
	}
	switch {
	case !utf8.ValidString(v) || strings.ContainsFunc(v, func(r rune) bool { return r < ' ' || r == 0x7f }):
		return wrong(q.ID, "the answer has a new line or a control character", "write it in one line")
	case q.Max > 0 && utf8.RuneCountInString(v) > q.Max:
		return wrong(q.ID, fmt.Sprintf("the answer has more than %d characters", q.Max), "write a shorter one")
	case q.Kind == Choice && !slices.ContainsFunc(q.Options, func(o Option) bool { return o.Const == v }):
		return wrong(q.ID, fmt.Sprintf("%q is not one of the answers", v), "use one of: "+q.choices())
	case q.Kind == Confirm && v != "true" && v != "false":
		return wrong(q.ID, "the answer is not true or false", "answer true or false")
	case q.Format == URI:
		if u, err := url.Parse(v); err != nil || u.Scheme != "http" && u.Scheme != "https" || u.Host == "" {
			return wrong(q.ID, "this is not an address", "write it with https:// at the start")
		}
	}
	return nil
}

func (q *Question) choices() string {
	var all []string
	for _, o := range q.Options {
		all = append(all, o.Const)
	}
	return strings.Join(all, ", ")
}

// check runs the check of the present step.
func (r *run) check(ctx context.Context) error {
	s := r.step()
	if s.Check == nil {
		return nil
	}
	return r.limited(ctx, func(ctx context.Context) error { return s.Check(ctx, r.a) })
}

func (r *run) limited(ctx context.Context, f func(context.Context) error) error {
	inner, cancel := context.WithTimeout(ctx, r.limit)
	defer cancel()
	err := f(inner)
	if err != nil && errors.Is(inner.Err(), context.DeadlineExceeded) && ctx.Err() == nil {
		return candor.Refuse(candor.Network, "check the answer", "there was no result in "+r.limit.String(), "try again later").Because(err)
	}
	return err
}

// end does what the dialog is for. It is not stopped in the middle, so that nothing is half done.
func (r *run) end(ctx context.Context) (profile string, err error) {
	err = r.limited(context.WithoutCancel(ctx), func(ctx context.Context) error {
		profile, err = r.d.End(ctx, r.a)
		return err
	})
	return profile, err
}
