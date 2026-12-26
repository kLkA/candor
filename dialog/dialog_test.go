package dialog_test

import (
	"bufio"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/klka/candor"
	"github.com/klka/candor/describe"
	"github.com/klka/candor/dialog"
	"github.com/klka/candor/dialog/dialogtest"
)

const canary = "canary-secret-0123456789"

// notes is an invented tool. Its login has all kinds of steps.
type notes struct {
	saved  []string // the profiles
	secret string   // what was stored
	slow   chan struct{}
	stop   chan struct{} // closed when a check was stopped
	broken bool          // the end fails
	to     string        // the address that gets the secret
}

func (n *notes) login() dialog.Definition {
	return dialog.Definition{Dialog: describe.Dialog{ID: "login", Title: "Add profile"}, New: func(string) (*dialog.Dialog, error) {
		return &dialog.Dialog{
			Title: func(a *dialog.Answers) string { return "Connect " + a.Get("kind") },
			About: func(a *dialog.Answers) string { return a.Get("address") },
			Steps: []dialog.Step{
				{ID: "kind", Questions: func(*dialog.Answers) []dialog.Question {
					return []dialog.Question{{ID: "kind", Kind: dialog.Choice, Title: "Kind", Required: true, Options: []dialog.Option{{Const: "cloud", Title: "Cloud"}, {Const: "own", Title: "Own server"}}}}
				}},
				{ID: "address", Working: "Checking the address", Questions: func(a *dialog.Answers) []dialog.Question {
					q := []dialog.Question{{ID: "address", Kind: dialog.Text, Title: "Address", Format: dialog.URI, Required: true, Max: 40}}
					if a.Get("kind") == "own" {
						q = append(q, dialog.Question{ID: "account", Kind: dialog.Text, Title: "Account", Required: true})
					}
					return q
				}, Check: func(ctx context.Context, a *dialog.Answers) error {
					if n.slow != nil {
						select {
						case <-n.slow:
						case <-ctx.Done():
							close(n.stop)
							return ctx.Err()
						}
					}
					a.Set("address", strings.TrimRight(a.Get("address"), "/"))
					if a.Get("address") == "https://no.example" {
						return dialog.At("address", candor.Refuse(candor.NotFound, "read the address", "there are no notes", "correct it"))
					}
					return nil
				}},
				{ID: "token", Questions: func(*dialog.Answers) []dialog.Question {
					return []dialog.Question{{ID: "token", Kind: dialog.Secret, Title: "Token", To: n.to, Link: &dialog.Link{Title: "Create one", URL: "https://a.example/tokens"}}}
				}, Check: func(_ context.Context, a *dialog.Answers) error {
					if v := a.Secret("token").Reveal(); v != canary {
						return dialog.At("token", candor.Refuse(candor.TokenRejected, "read the account", "the server did not take "+v, "make another"))
					}
					return nil
				}},
				{ID: "name", Report: func(*dialog.Answers) *dialog.Report {
					return &dialog.Report{Account: "ana", Can: []dialog.Can{{Title: "Read notes", Answer: "Yes"}}}
				}, Questions: func(a *dialog.Answers) []dialog.Question {
					return []dialog.Question{{ID: "name", Kind: dialog.Text, Title: "Name", Default: a.Get("kind")}}
				}},
			},
			End: func(_ context.Context, a *dialog.Answers) (string, error) {
				if n.broken {
					return "", errors.New("the keychain does not work with " + a.Secret("token").Reveal())
				}
				n.saved, n.secret = append(n.saved, a.Get("name")), a.Secret("token").Reveal()
				return a.Get("name"), nil
			},
		}, nil
	}}
}

func serve(t *testing.T, d dialog.Definition, h dialog.Host) *dialogtest.Host {
	t.Helper()
	return dialogtest.Start(t, func(in io.Reader, out io.Writer) error {
		h.In, h.Out = in, out
		return dialog.Serve(t.Context(), d, h)
	})
}

func files(t *testing.T, dir string) (names []string, text string) {
	t.Helper()
	all, err := filepath.Glob(filepath.Join(dir, "*"))
	if err != nil {
		t.Fatal(err)
	}
	hidden, _ := filepath.Glob(filepath.Join(dir, ".*"))
	for _, f := range append(all, hidden...) {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		names, text = append(names, f), text+string(raw)
	}
	return names, text
}

func TestAWholeDialog(t *testing.T) {
	n, dir := &notes{}, t.TempDir()
	h := serve(t, n.login(), dialog.Host{Dir: dir})
	m := h.Open("", map[string]dialog.Suggestion{"address": {Value: "https://a.example", Origin: "a file"}})
	if m.Step != "kind" || m.Number != 1 || m.Of != 4 || m.Back || len(m.Questions[0].Options) != 2 || m.Dialog == "" {
		t.Fatalf("%+v", m)
	}
	if m = h.Answer("kind", map[string]string{"kind": "x"}); m.Step != "kind" || m.Errors["kind"].Code != "invalid_input" || m.Questions[0].Value != "x" {
		t.Fatalf("%+v", m)
	}
	m = h.Answer("kind", map[string]string{"kind": "own"})
	if q := m.Questions; m.Step != "address" || !m.Back || m.Title != "Connect own" || len(q) != 2 || q[0].Suggested == nil || q[0].Suggested.Origin != "a file" || q[0].Value != "" {
		t.Fatalf("%+v", m)
	}
	// Two errors at once, and the answers stay.
	m = h.Answer("address", map[string]string{"address": "no address", "account": " "})
	if len(m.Errors) != 2 || m.Questions[0].Value != "no address" {
		t.Fatalf("%+v", m)
	}
	h.Send(map[string]any{"type": "answer", "step": "address", "values": map[string]string{"address": "https://no.example", "account": "ana"}})
	if m = h.Read(); m.Type != "working" || m.Text != "Checking the address" {
		t.Fatalf("%+v", m)
	}
	if m = h.Read(); m.Errors["address"] != (dialogtest.Fault{Code: "not_found", Text: "there are no notes"}) || m.Dialog == "" {
		t.Fatalf("%+v", m)
	}
	if m = h.Answer("address", map[string]string{"address": "https://a.example/", "account": "ana"}); m.Step != "token" || m.About != "https://a.example" || m.Questions[0].Link.URL == "" {
		t.Fatalf("%+v", m)
	}
	if m = h.Back(); m.Step != "address" || m.Questions[1].Value != "ana" || m.Questions[0].Value != "https://a.example" {
		t.Fatalf("%+v", m)
	}
	m = h.Answer("address", map[string]string{"address": "https://a.example", "account": "ana"})
	if m = h.Secret("token", "token", "wrong-secret-9876"); m.Step != "token" || m.Errors["token"].Text != "the server did not take [secret]" {
		t.Fatalf("%+v", m)
	}
	if m = h.Secret("token", "token", "\x1b[200~"+canary+"\x1b[201~\n"); m.Step != "name" || m.Report == nil || m.Report.Account != "ana" || m.Questions[0].Default != "own" {
		t.Fatalf("%+v", m)
	}
	if len(n.saved) != 0 {
		t.Error("something was stored before the last step")
	}
	if m = h.Answer("name", nil); m.Type != "end" || m.Result != "done" || m.Profile != "own" {
		t.Fatalf("%+v", m)
	}
	if err := h.Wait(); err != nil || n.secret != canary {
		t.Error(err)
	}
	names, text := files(t, dir)
	if len(names) != 0 || strings.Contains(string(h.All)+text, canary) || strings.Contains(string(h.All), "wrong-secret") {
		t.Errorf("%v\n%s", names, h.All)
	}
}

// toName goes to the last step.
func toName(t *testing.T, h *dialogtest.Host) dialogtest.Message {
	t.Helper()
	h.Open("", nil)
	h.Answer("kind", map[string]string{"kind": "cloud"})
	h.Answer("address", map[string]string{"address": "https://a.example"})
	return h.Secret("token", "token", canary)
}

func TestPauseAndResume(t *testing.T) {
	for _, how := range []string{"close", "idle"} {
		n, dir := &notes{}, t.TempDir()
		host := dialog.Host{Dir: dir}
		if how == "idle" {
			host.Idle = 300 * time.Millisecond
		}
		h := serve(t, n.login(), host)
		m := toName(t, h)
		if m.Step != "name" {
			t.Fatalf("%+v", m)
		}
		if how == "close" {
			h.Close()
		}
		end := h.Next()
		if end.Result != "paused" || end.Dialog != m.Dialog || h.Wait() != nil {
			t.Fatalf("%s: %+v", how, end)
		}
		names, text := files(t, dir)
		if len(names) != 1 || strings.Contains(text, canary) || !strings.Contains(text, "https://a.example") {
			t.Fatal(names, text)
		}
		if fi, _ := os.Stat(names[0]); fi.Mode().Perm() != 0o600 {
			t.Error(fi.Mode())
		}
		// The token was not saved, so the dialog goes on there.
		h = serve(t, n.login(), dialog.Host{Dir: dir, Resume: end.Dialog})
		if m = h.Open("", nil); m.Step != "token" || m.Dialog != end.Dialog {
			t.Fatalf("%+v", m)
		}
		if m = h.Back(); m.Questions[0].Value != "https://a.example" {
			t.Fatalf("%+v", m)
		}
		if m = h.Cancel(); m.Result != "cancelled" || h.Wait() != nil {
			t.Fatalf("%+v", m)
		}
		if names, _ = files(t, dir); len(names) != 0 || len(n.saved) != 0 {
			t.Error(names, n.saved)
		}
	}
}

func TestResumeOfNothing(t *testing.T) {
	n, dir := &notes{}, t.TempDir()
	h := serve(t, n.login(), dialog.Host{Dir: dir})
	h.Open("", nil)
	h.Close()
	id := h.Next().Dialog
	later := func() time.Time { return time.Now().Add(8 * 24 * time.Hour) }
	for _, host := range []dialog.Host{{Resume: "abcd"}, {Resume: "../../x"}, {Resume: id, Now: later}} {
		host.Dir = dir
		h := serve(t, n.login(), host)
		if m := h.Open("", nil); m.Result != "failed" || m.Error.Code != "not_found" || h.Wait() == nil {
			t.Errorf("%+v", m)
		}
	}
	dialog.Sweep(dir, time.Now())
	if names, _ := files(t, dir); len(names) != 1 {
		t.Error("a new file was removed")
	}
	dialog.Sweep(dir, later())
	if names, _ := files(t, dir); len(names) != 0 {
		t.Error("an old file is there")
	}
}

// A check runs while the host closes, cancels or goes back. The tool must not wait for the check.
func TestTheHostStopsACheck(t *testing.T) {
	for _, how := range []string{"close", "cancel", "back"} {
		n := &notes{slow: make(chan struct{}), stop: make(chan struct{})}
		h := serve(t, n.login(), dialog.Host{Dir: t.TempDir()})
		h.Open("", nil)
		h.Answer("kind", map[string]string{"kind": "cloud"})
		h.Send(map[string]any{"type": "answer", "step": "address", "values": map[string]string{"address": "https://a.example"}})
		h.Read() // working
		want := map[string]string{"close": "paused", "cancel": "cancelled"}[how]
		if how == "close" {
			h.Close()
		} else {
			h.Send(map[string]string{"type": how})
		}
		m := h.Next()
		if m.Result != want || how == "back" && m.Step != "kind" {
			t.Errorf("%s: %+v", how, m)
		}
		<-n.stop
	}
}

func TestACheckHasALimit(t *testing.T) {
	n := &notes{slow: make(chan struct{}), stop: make(chan struct{})}
	h := serve(t, n.login(), dialog.Host{Dir: t.TempDir(), Limit: 50 * time.Millisecond})
	h.Open("", nil)
	h.Answer("kind", map[string]string{"kind": "cloud"})
	if m := h.Answer("address", map[string]string{"address": "https://a.example"}); m.Errors[""].Code != "network" {
		t.Errorf("%+v", m)
	}
}

func TestAHostThatBreaksTheContract(t *testing.T) {
	start := `{"type":"start","contract":"1.0"}` + "\n"
	for name, x := range map[string]struct{ in, code string }{
		"major version":   {`{"type":"start","contract":"2.0"}` + "\n", "invalid_input"},
		"no start":        {`{"type":"answer","step":"kind"}` + "\n", "invalid_input"},
		"a profile":       {`{"type":"start","contract":"1.0","profile":"x"}` + "\n", "invalid_input"},
		"no JSON":         {start + canary + "\n", "invalid_input"},
		"two starts":      {start + start, "invalid_input"},
		"a large secret":  {start + `{"type":"secret","step":"token","question":"token","bytes":65537}` + "\n", "invalid_input"},
		"a negative size": {start + `{"type":"secret","step":"token","question":"token","bytes":-1}` + "\n", "invalid_input"},
	} {
		h := serve(t, (&notes{}).login(), dialog.Host{Dir: t.TempDir()})
		h.Raw(x.in)
		m := h.Next()
		if m.Type == "step" {
			m = h.Next()
		}
		if m.Result != "failed" || m.Error.Code != x.code || strings.Contains(string(h.All), canary) {
			t.Errorf("%s: %+v", name, m)
		}
		if err := h.Wait(); err == nil || strings.Contains(err.Error(), canary) {
			t.Errorf("%s: %v", name, err)
		}
	}
	h := serve(t, (&notes{}).login(), dialog.Host{Dir: t.TempDir()})
	h.Open("", map[string]dialog.Suggestion{"token": {Value: canary}})
	h.Answer("kind", map[string]string{"kind": "cloud"})
	if m := h.Answer("address", map[string]string{"address": "https://a.example"}); m.Result != "failed" || strings.Contains(string(h.All), canary) {
		t.Errorf("a suggested secret: %+v", m)
	}
}

func TestMessagesThatChangeNothing(t *testing.T) {
	h := serve(t, (&notes{}).login(), dialog.Host{Dir: t.TempDir()})
	h.Open("", nil)
	h.Raw(`{"type":"later","new":1}` + "\n")
	if m := h.Next(); m.Step != "kind" {
		t.Errorf("%+v", m)
	}
	if m := h.Secret("kind", "kind", canary); m.Step != "kind" || m.Errors[""].Code == "" {
		t.Errorf("%+v", m)
	}
	h.Answer("kind", map[string]string{"kind": "cloud"})
	if m := h.Answer("kind", map[string]string{"kind": "own"}); m.Step != "address" || len(m.Questions) != 1 {
		t.Errorf("an answer for the step before: %+v", m)
	}
	h.Answer("address", map[string]string{"address": "https://a.example"})
	if m := h.Answer("token", map[string]string{"token": "x"}); m.Step != "token" || m.Errors["token"].Code == "" {
		t.Errorf("a secret as an answer: %+v", m)
	}
}

func TestTheEndFails(t *testing.T) {
	n := &notes{broken: true}
	h := serve(t, n.login(), dialog.Host{Dir: t.TempDir()})
	toName(t, h)
	m := h.Answer("name", nil)
	if m.Step != "name" || m.Errors[""].Text != "the keychain does not work with [secret]" {
		t.Fatalf("%+v", m)
	}
	n.broken = false
	if m = h.Answer("name", nil); m.Result != "done" {
		t.Errorf("%+v", m)
	}
}

func TestAnotherAnswerForgetsTheLaterOnes(t *testing.T) {
	h := serve(t, (&notes{}).login(), dialog.Host{Dir: t.TempDir()})
	toName(t, h)
	h.Back()
	h.Back()
	h.Back()
	if m := h.Answer("kind", map[string]string{"kind": "own"}); m.Questions[0].Value != "" {
		t.Errorf("%+v", m)
	}
}

func TestTheAddressThatGetsTheSecret(t *testing.T) {
	n := &notes{to: "https://a.example:8443/notes"}
	h := serve(t, n.login(), dialog.Host{Dir: t.TempDir()})
	h.Open("", nil)
	h.Answer("kind", map[string]string{"kind": "cloud"})
	if m := h.Answer("address", map[string]string{"address": "https://a.example"}); m.Questions[0].To != n.to {
		t.Fatalf("%+v", m)
	}
	if m := h.Secret("token", "token", "wrong-secret-9876"); len(m.Errors) != 1 || m.Questions[0].To != n.to {
		t.Fatalf("not after an error: %+v", m)
	}
	var prompt string
	d, _ := n.login().New("")
	_, _ = dialog.Ask(t.Context(), d, "", dialog.Terminal{In: bufio.NewReader(strings.NewReader("")), Out: io.Discard, Answers: map[string]string{"kind": "cloud", "address": "https://a.example"},
		Secret: func(_ context.Context, p string) (string, bool, error) { prompt = p; return "", false, nil }})
	if !strings.HasPrefix(prompt, "Token for "+n.to+" (") {
		t.Error(prompt)
	}
	for _, bad := range []string{"a.example", "ftp://a.example", "https://me:pw@a.example", "https://a.example/\u202e", "https://a.example/" + strings.Repeat("x", 300)} {
		n.to = bad
		h := serve(t, n.login(), dialog.Host{Dir: t.TempDir()})
		h.Open("", nil)
		h.Answer("kind", map[string]string{"kind": "cloud"})
		if m := h.Answer("address", map[string]string{"address": "https://a.example"}); m.Result != "failed" || h.Wait() == nil {
			t.Errorf("%s: %+v", bad, m)
		}
	}
}

func ask(t *testing.T, n *notes, in string, tokens []string, x dialog.Terminal) (string, string, error) {
	t.Helper()
	d, err := n.login().New("")
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	x.In, x.Out = bufio.NewReader(strings.NewReader(in)), &out
	x.Secret = func(context.Context, string) (string, bool, error) {
		if len(tokens) == 0 {
			return "", false, nil
		}
		v := tokens[0]
		tokens = tokens[1:]
		return v, true, nil
	}
	name, err := dialog.Ask(t.Context(), d, "", x)
	return name, out.String(), err
}

func TestAskInTheTerminal(t *testing.T) {
	n := &notes{}
	name, out, err := ask(t, n, "x\nown\nhttps://no.example\nana\nhttps://a.example/\n\n", []string{"bad", canary}, dialog.Terminal{})
	if err != nil || name != "own" || n.secret != canary || strings.Count(out, "Try again.") != 3 || strings.Count(out, "Account") != 1 || strings.Contains(out, "bad") {
		t.Errorf("%q %v\n%s", name, err, out)
	}
	if name, out, err = ask(t, n, "\n", []string{canary}, dialog.Terminal{Answers: map[string]string{"kind": "cloud", "address": "https://a.example"}}); err != nil || name != "cloud" || !strings.HasPrefix(out, "Name (Enter for cloud): ") {
		t.Errorf("%q %v\n%s", name, err, out)
	}
	full := map[string]string{"kind": "cloud", "address": "https://a.example"}
	if name, out, err = ask(t, n, "", nil, dialog.Terminal{Silent: true, Answers: full, Secrets: map[string]candor.Secret{"token": candor.NewSecret(canary)}}); err != nil || name != "cloud" || out != "" {
		t.Errorf("%q %v\n%s", name, err, out)
	}
	for _, x := range []struct {
		in     string
		tokens []string
		t      dialog.Terminal
		code   candor.Code
	}{
		{"", nil, dialog.Terminal{}, candor.InvalidInput},
		{"x\ny\nz\nown\n", nil, dialog.Terminal{}, candor.InvalidInput},
		{"cloud\nhttps://a.example\n", nil, dialog.Terminal{}, candor.InvalidInput}, // no terminal
		{"cloud\nhttps://a.example\n", []string{"a", "b", "c", canary}, dialog.Terminal{}, candor.TokenRejected},
		{"", []string{canary}, dialog.Terminal{Answers: map[string]string{"kind": "cloud", "address": "https://no.example"}}, candor.NotFound},
		{"", []string{canary}, dialog.Terminal{Silent: true}, candor.InvalidInput},
	} {
		before := len(n.saved)
		if _, _, err := ask(t, n, x.in, x.tokens, x.t); candor.CodeOf(err) != x.code || len(n.saved) != before {
			t.Errorf("%q: %v", x.in, err)
		}
	}
}
