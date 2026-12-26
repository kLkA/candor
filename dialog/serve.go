package dialog

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/klka/candor"
	"github.com/klka/candor/describe"
)

const (
	// maxMessage is the largest line and the largest secret in bytes.
	maxMessage = 64 << 10
	idle       = 10 * time.Minute
	keep       = 7 * 24 * time.Hour
)

// Host says how to talk with a host program.
type Host struct {
	In  io.Reader
	Out io.Writer
	// Dir is the folder for the answers of a dialog that is not finished. They never hold a secret.
	Dir string
	// Resume is the id of such a dialog, or empty for a new one.
	Resume string
	// Idle is the time without a message after which the dialog pauses. Zero is ten minutes.
	Idle time.Duration
	// Limit is the time for one check. Zero is two minutes.
	Limit time.Duration
	Now   func() time.Time
}

// message is one line of the host. Unknown fields are ignored, so that a newer host works too.
type message struct {
	Type     string                `json:"type"`
	Contract string                `json:"contract"`
	Profile  string                `json:"profile"`
	Suggest  map[string]Suggestion `json:"suggest"`
	Step     string                `json:"step"`
	Values   map[string]string     `json:"values"`
	Question string                `json:"question"`
	Bytes    int                   `json:"bytes"`

	secret []byte
	err    error // the input ended, or it does not follow the contract
}

type fault struct {
	Code candor.Code `json:"code"`
	Text string      `json:"text"`
}

type stepMessage struct {
	Type      string           `json:"type"`
	Dialog    string           `json:"dialog"`
	Step      string           `json:"step"`
	Number    int              `json:"number"`
	Of        int              `json:"of"`
	Back      bool             `json:"back"`
	Title     string           `json:"title,omitempty"`
	About     string           `json:"about,omitempty"`
	Questions []Question       `json:"questions"`
	Errors    map[string]fault `json:"errors,omitempty"`
	Report    *Report          `json:"report,omitempty"`
}

type endMessage struct {
	Type    string `json:"type"`
	Result  string `json:"result"`
	Profile string `json:"profile,omitempty"`
	Dialog  string `json:"dialog,omitempty"`
	Error   *fault `json:"error,omitempty"`
}

// saved is the file of a dialog that is not finished.
type saved struct {
	Contract string            `json:"contract"`
	Dialog   string            `json:"dialog"`
	Profile  string            `json:"profile,omitempty"`
	Step     string            `json:"step"`
	Values   map[string]string `json:"values"`
	Until    time.Time         `json:"until"`
}

var savedForm = regexp.MustCompile(`^[a-z0-9]{4,40}$`)

// session is one run with a host.
type session struct {
	*run
	h       Host
	d       Definition
	id      string
	in      chan message
	suggest map[string]Suggestion
	file    bool // there are saved answers
}

var (
	errClosed = errors.New("the host closed the input")
	errPause  = errors.New("the dialog pauses")
	errCancel = errors.New("the person cancelled")
	errBack   = errors.New("the person went back")
)

// Serve runs one dialog with a host. The last message says how it ended. The error is not nil only when the result is "failed".
func Serve(ctx context.Context, d Definition, h Host) error {
	if h.Now == nil {
		h.Now = time.Now
	}
	h.Idle = cmp.Or(h.Idle, idle)
	s := &session{h: h, d: d, id: strings.ToLower(rand.Text()[:12]), in: make(chan message)}
	done := make(chan struct{})
	defer close(done)
	go read(bufio.NewReaderSize(h.In, maxMessage), s.in, done)
	err := s.serve(ctx)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, errCancel):
		_ = s.write(endMessage{Type: "end", Result: "cancelled"})
		return nil
	case errors.Is(err, errPause):
		_ = s.write(endMessage{Type: "end", Result: "paused", Dialog: s.id})
		return nil
	}
	f := s.fault(err)
	_ = s.write(endMessage{Type: "end", Result: "failed", Error: &f})
	if r, ok := candor.AsRefusal(err); ok && s.run != nil {
		r.Cause, r.Next = s.a.scrub(r.Cause), s.a.scrub(r.Next)
	}
	return err
}

// read turns the input into messages. The bytes of a secret follow its line, so only this function knows where the next line starts.
func read(in *bufio.Reader, out chan<- message, done <-chan struct{}) {
	send := func(m message) bool {
		select {
		case out <- m:
			return m.err == nil
		case <-done:
			clear(m.secret)
			return false
		}
	}
	bad := func(cause string) {
		send(message{err: candor.Refuse(candor.InvalidInput, "read a message of the host", cause, "correct the host program")})
	}
	for {
		line, err := in.ReadSlice('\n')
		switch {
		case errors.Is(err, bufio.ErrBufferFull):
			bad(fmt.Sprintf("a line has more than %d bytes", maxMessage))
			return
		case err != nil:
			send(message{err: errClosed})
			return
		case len(bytes.TrimSpace(line)) == 0:
			continue
		}
		var m message
		if json.Unmarshal(line, &m) != nil {
			// The line is not in the error, because a wrong host may have put the secret there.
			bad("a line is not a JSON object with the fields of the contract")
			return
		}
		if m.Type == "secret" {
			if m.Bytes < 0 || m.Bytes > maxMessage {
				bad(fmt.Sprintf("a secret has more than %d bytes", maxMessage))
				return
			}
			m.secret = make([]byte, m.Bytes)
			if _, err := io.ReadFull(in, m.secret); err != nil {
				clear(m.secret)
				send(message{err: errClosed})
				return
			}
		}
		if !send(m) {
			return
		}
	}
}

func (s *session) next(ctx context.Context) (message, error) {
	t := time.NewTimer(s.h.Idle)
	defer t.Stop()
	select {
	case m := <-s.in:
		return m, m.err
	case <-t.C:
		return message{}, errPause
	case <-ctx.Done():
		return message{}, errPause
	}
}

func (s *session) write(v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if s.run != nil {
		for _, x := range s.a.used {
			// The last guard. A short secret could be a part of a usual word.
			if len(x.Reveal()) >= 8 {
				raw = []byte(x.Scrub(string(raw)))
			}
		}
	}
	_, err = s.h.Out.Write(append(raw, '\n'))
	return err
}

func (s *session) fault(err error) fault {
	f := fault{Code: "internal", Text: err.Error()}
	if r, ok := candor.AsRefusal(err); ok {
		f = fault{Code: r.Code, Text: r.Cause}
	}
	if s.run != nil {
		f.Text = s.a.scrub(f.Text)
	}
	f.Text = candor.Line(f.Text)
	return f
}

func (s *session) refuse(cause, next string) error {
	return candor.Refuse(candor.InvalidInput, "start the dialog "+s.d.ID, cause, next)
}

// start reads the first message and makes the run.
func (s *session) start(ctx context.Context) error {
	m, err := s.next(ctx)
	if errors.Is(err, errClosed) || errors.Is(err, errPause) {
		if savedForm.MatchString(s.h.Resume) {
			s.id = s.h.Resume // the file stays as it is
			return errPause
		}
		// Nothing was asked, so there is nothing to save.
		return errCancel
	}
	if err != nil {
		return err
	}
	if m.Type != "start" {
		clear(m.secret)
		return s.refuse("the first message is not start", "correct the host program")
	}
	if !describe.Known(m.Contract) {
		return s.refuse(fmt.Sprintf("the host uses the contract %q, and this tool knows %s", m.Contract, describe.Contract), "update the older one of the two programs")
	}
	profile, old := m.Profile, (*saved)(nil)
	if s.h.Resume != "" {
		if old, err = s.load(); err != nil {
			return err
		}
		profile = old.Profile
	}
	if (s.d.Needs == describe.NeedsProfile) != (profile != "") {
		if profile == "" {
			return s.refuse("the dialog needs a profile", "name it in the first message")
		}
		return s.refuse("the dialog takes no profile", "leave it out of the first message")
	}
	d, err := s.d.New(profile)
	if err != nil {
		return err
	}
	if s.run, err = newRun(d, profile); err != nil {
		return err
	}
	s.limit = cmp.Or(s.h.Limit, checkTime)
	s.suggest = m.Suggest
	if old != nil {
		s.a.values = old.Values
		s.at = max(0, slices.IndexFunc(d.Steps, func(x Step) bool { return x.ID == old.Step }))
	}
	return nil
}

func (s *session) serve(ctx context.Context) error {
	if err := s.start(ctx); err != nil {
		return err
	}
	var errs []error
	if len(s.questions(s.at)) == 0 {
		if err := s.forward(ctx, false); err != nil {
			return s.stop(err)
		}
	}
	for {
		if err := s.show(errs); err != nil {
			return s.stop(err)
		}
		errs = nil
		m, err := s.next(ctx)
		if err != nil {
			return s.stop(err)
		}
		qs := s.questions(s.at)
		switch {
		case m.Type == "cancel":
			return s.stop(errCancel)
		case m.Type == "back":
			s.back()
			continue
		case (m.Type == "answer" || m.Type == "secret") && m.Step != s.step().ID:
			clear(m.secret) // an answer that came twice
			continue
		case m.Type == "answer":
			errs = s.accept(qs, m.Values)
		case m.Type == "secret":
			errs = s.take(qs, m)
		case m.Type == "start":
			return s.stop(s.refuse("the message start came a second time", "correct the host program"))
		default:
			continue
		}
		if len(errs) > 0 {
			continue
		}
		profile, err := s.answered(ctx)
		var step *failed
		switch {
		case errors.Is(err, errBack):
			s.back()
		case errors.As(err, &step):
			errs = []error{step.err}
			s.dropSecret()
		case err != nil:
			return s.stop(err)
		case s.at == len(s.dialogSteps()):
			s.remove()
			return s.write(endMessage{Type: "end", Result: "done", Profile: profile})
		}
	}
}

func (s *session) dialogSteps() []Step { return s.run.d.Steps }

// failed is an error that the person sees at the step.
type failed struct{ err error }

func (f *failed) Error() string { return f.err.Error() }

// answered checks the present step and goes on to the next one with a question, or to the end.
func (s *session) answered(ctx context.Context) (profile string, err error) {
	if err := s.busy(ctx, s.step().Working, s.check); err != nil {
		return "", err
	}
	from := s.at
	if err := s.forward(ctx, true); err != nil {
		s.at = from
		return "", err
	}
	if s.at < len(s.dialogSteps()) {
		return "", nil
	}
	s.at = from
	// The end is not stopped by the host: a profile without its secret would be worse than one that nobody waits for.
	if profile, err = s.end(ctx); err != nil {
		return "", &failed{err}
	}
	s.at = len(s.dialogSteps())
	return profile, nil
}

// forward goes to the next step with a question. The ones without are only checked.
func (s *session) forward(ctx context.Context, leave bool) error {
	if leave {
		s.at++
	}
	for ; s.at < len(s.dialogSteps()) && len(s.questions(s.at)) == 0; s.at++ {
		if err := s.busy(ctx, s.step().Working, s.check); err != nil {
			return err
		}
	}
	return nil
}

// busy runs a check and listens to the host at the same time, so that a person can cancel and a host can close.
func (s *session) busy(ctx context.Context, text string, f func(context.Context) error) error {
	if text != "" {
		if err := s.write(map[string]string{"type": "working", "text": text}); err != nil {
			return errClosed
		}
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	result := make(chan error, 1)
	go func() { result <- f(ctx) }()
	var why error
	for {
		select {
		case err := <-result:
			switch {
			case why != nil:
				return why
			case ctx.Err() != nil:
				return errPause
			case err != nil:
				return &failed{err}
			}
			return nil
		case m := <-s.in:
			clear(m.secret)
			switch {
			case why != nil:
			case m.err != nil:
				why = m.err
			case m.Type == "cancel":
				why = errCancel
			case m.Type == "back":
				why = errBack
			}
			if m.err != nil {
				s.in = nil // it was the last one
			}
			if why != nil {
				cancel()
			}
		}
	}
}

func (s *session) back() {
	for n := s.at - 1; n >= 0; n-- {
		if len(s.questions(n)) > 0 {
			s.at = n
			break
		}
	}
	s.dropSecret()
}

// dropSecret forgets the secret of the present step, because the step asks for it again.
func (s *session) dropSecret() {
	for _, q := range s.questions(s.at) {
		delete(s.a.secrets, q.ID)
	}
}

func (s *session) take(qs []Question, m message) []error {
	defer clear(m.secret)
	if len(qs) != 1 || qs[0].Kind != Secret || qs[0].ID != m.Question {
		return []error{At("", candor.Refuse(candor.InvalidInput, "answer the step "+m.Step, "a secret came, and the step does not ask for this one", "send a usual answer"))}
	}
	v := tidy(string(m.secret))
	if v == "" {
		return []error{wrong(m.Question, "there was no answer", "answer it")}
	}
	s.a.setSecret(m.Question, candor.NewSecret(v))
	return nil
}

// show sends the present step.
func (s *session) show(errs []error) error {
	m := stepMessage{Type: "step", Dialog: s.id, Step: s.step().ID, Questions: s.questions(s.at)}
	for n := range s.dialogSteps() {
		if len(s.questions(n)) == 0 {
			continue
		}
		m.Of++
		if n < s.at {
			m.Back = true
		}
		if n == s.at {
			m.Number = m.Of
		}
	}
	if secretIn(m.Questions) && len(m.Questions) > 1 {
		return fmt.Errorf("the step %s asks for a secret and for something else", m.Step)
	}
	for i := range m.Questions {
		q := &m.Questions[i]
		if err := q.wrongTo(); err != nil {
			return err
		}
		q.Value, q.Suggested = "", nil
		if q.Kind == Secret {
			if _, ok := s.suggest[q.ID]; ok {
				return s.refuse("the host suggests a secret", "correct the host program")
			}
			continue
		}
		q.Value = s.a.values[q.ID]
		if x, ok := s.suggest[q.ID]; ok && x.Value != "" {
			q.Suggested = &Suggestion{candor.Line(x.Value), candor.Line(x.Origin)}
		}
	}
	if len(errs) > 0 {
		m.Errors = map[string]fault{}
		for _, err := range errs {
			at := ""
			var x *Error
			if errors.As(err, &x) {
				at = x.Question
			}
			if _, ok := m.Errors[at]; !ok {
				m.Errors[at] = s.fault(err)
			}
		}
	}
	d := s.run.d
	if d.Title != nil {
		m.Title = candor.Line(d.Title(s.a))
	}
	if d.About != nil {
		m.About = candor.Line(d.About(s.a))
	}
	if f := s.step().Report; f != nil {
		m.Report = f(s.a)
	}
	if err := s.write(m); err != nil {
		return errClosed
	}
	return nil
}

// stop saves or removes the answers for the end that err names.
func (s *session) stop(err error) error {
	switch {
	case errors.Is(err, errClosed) || errors.Is(err, errPause):
		// The file is there before the message, because a host that is gone ends this program at the next write.
		if err := s.save(); err != nil {
			return err
		}
		return errPause
	default:
		s.remove()
	}
	return err
}

func (s *session) path(id string) string { return filepath.Join(s.h.Dir, id+".json") }

func (s *session) remove() {
	if s.file {
		_ = os.Remove(s.path(s.id))
	}
}

func (s *session) save() error {
	at := s.at
	for n := range at {
		if secretIn(s.questions(n)) { // it is not in the file, so the dialog has to ask for it again
			at = n
			break
		}
	}
	x := saved{Contract: describe.Contract, Dialog: s.d.ID, Profile: s.a.Profile, Step: s.dialogSteps()[at].ID, Values: s.a.values, Until: s.h.Now().Add(keep)}
	raw, err := json.Marshal(x)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.h.Dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(s.h.Dir, ".new-*") // it has the mode 0600
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(raw)
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), s.path(s.id))
}

// load reads the saved answers and removes the ones that are too old.
func (s *session) load() (*saved, error) {
	gone := candor.Refuse(candor.NotFound, "go on with a dialog", "there is no unfinished dialog with this id; it is kept for 7 days", "start the dialog again")
	if !savedForm.MatchString(s.h.Resume) {
		return nil, gone
	}
	raw, err := os.ReadFile(s.path(s.h.Resume))
	if errors.Is(err, os.ErrNotExist) {
		return nil, gone
	}
	if err != nil {
		return nil, err
	}
	var x saved
	if json.Unmarshal(raw, &x) != nil || x.Dialog != s.d.ID || x.Values == nil || s.h.Now().After(x.Until) {
		return nil, gone
	}
	s.id, s.file = s.h.Resume, true
	return &x, nil
}

// Sweep removes the saved answers that are too old.
func Sweep(dir string, now time.Time) {
	files, _ := filepath.Glob(filepath.Join(dir, "*.json"))
	for _, file := range files {
		raw, err := os.ReadFile(file)
		var x saved
		if err == nil && json.Unmarshal(raw, &x) == nil && !x.Until.IsZero() && now.After(x.Until) {
			_ = os.Remove(file)
		}
	}
}
