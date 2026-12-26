package candor_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
	"unicode/utf8"

	"github.com/klka/candor"
)

var (
	yes   = candor.ConfirmFunc(func(context.Context, *candor.Plan) (candor.Answer, error) { return candor.Answer{Yes: true}, nil })
	alice = candor.Account{ID: "u1", Name: "Alice", Site: "https://example.com"}
	noon  = time.Date(2030, 1, 2, 12, 0, 0, 0, time.UTC)
)

func clock(at time.Time) candor.PlanOptions {
	return candor.PlanOptions{Now: func() time.Time { return at }}
}

func plan(t testing.TB) *candor.Plan {
	t.Helper()
	p, err := candor.NewPlan(clock(noon), candor.Plan{Service: "s", Account: alice, Action: "set", Target: "x", Changes: []candor.Change{{Field: "f", From: "a", To: "b"}},
		Basis: map[string]string{"rev": "1"}}, map[string]string{"text": "a < b & c"})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

type target struct {
	rev    string
	writes int
	err    error
}

func (x *target) write() candor.Write[string] {
	return candor.Write[string]{Service: "s", Account: alice,
		Basis: func(context.Context) (map[string]string, error) { return map[string]string{"rev": x.rev}, nil },
		Do:    func(context.Context) (string, error) { x.writes++; return "ok", x.err }}
}

func want(t *testing.T, err error, code candor.Code) *candor.Refusal {
	t.Helper()
	r, ok := candor.AsRefusal(err)
	if !ok || r.Code != code {
		t.Fatalf("got %v, want %s", err, code)
	}
	if r.Tried == "" || r.Cause == "" || r.Next == "" || r.Retry == "" {
		t.Errorf("a refusal has an empty part: %+v", r)
	}
	return r
}

func TestApplyRunsOnce(t *testing.T) {
	x := &target{rev: "1"}
	g := candor.Guard{Confirm: yes, Ledger: &candor.MemoryLedger{}, Now: clock(noon).Now}
	p := plan(t)
	if res, err := candor.Apply(t.Context(), p, x.write(), g); err != nil || res != "ok" {
		t.Fatal(res, err)
	}
	_, err := candor.Apply(t.Context(), p, x.write(), g)
	want(t, err, candor.AlreadyApplied)
	if x.writes != 1 {
		t.Errorf("%d writes", x.writes)
	}
}

func TestApplyRefusesBeforeTheWrite(t *testing.T) {
	no := candor.ConfirmFunc(func(context.Context, *candor.Plan) (candor.Answer, error) {
		return candor.Answer{Reason: "wrong text"}, nil
	})
	broken := candor.ConfirmFunc(func(context.Context, *candor.Plan) (candor.Answer, error) {
		return candor.Answer{Yes: true}, errors.New("broken")
	})
	for name, c := range map[string]struct {
		code    candor.Code
		confirm candor.Confirmer
		at      time.Time
		change  func(*candor.Plan, *target, *candor.Write[string])
	}{
		"changed text":     {code: candor.PlanUnusable, confirm: yes, change: func(p *candor.Plan, _ *target, _ *candor.Write[string]) { p.Changes[0].To = "c" }},
		"changed payload":  {code: candor.PlanUnusable, confirm: yes, change: func(p *candor.Plan, _ *target, _ *candor.Write[string]) { p.Payload = json.RawMessage(`{}`) }},
		"too old":          {code: candor.PlanUnusable, confirm: yes, at: noon.Add(2 * time.Hour)},
		"other account":    {code: candor.PlanUnusable, confirm: yes, change: func(_ *candor.Plan, _ *target, w *candor.Write[string]) { w.Account.ID = "u2" }},
		"other site":       {code: candor.PlanUnusable, confirm: yes, change: func(_ *candor.Plan, _ *target, w *candor.Write[string]) { w.Account.Site = "https://other.example" }},
		"target changed":   {code: candor.TargetChanged, confirm: yes, change: func(_ *candor.Plan, x *target, _ *candor.Write[string]) { x.rev = "2" }},
		"answer no":        {code: candor.NotConfirmed, confirm: no},
		"broken confirmer": {code: candor.NotConfirmed, confirm: broken},
		"no confirmer":     {code: candor.NotConfirmed},
	} {
		t.Run(name, func(t *testing.T) {
			p, x := plan(t), &target{rev: "1"}
			w := x.write()
			if c.change != nil {
				c.change(p, x, &w)
			}
			if c.at.IsZero() {
				c.at = noon
			}
			_, err := candor.Apply(t.Context(), p, w, candor.Guard{Confirm: c.confirm, Ledger: &candor.MemoryLedger{}, Now: clock(c.at).Now})
			want(t, err, c.code)
			if x.writes != 0 {
				t.Error("the write ran")
			}
		})
	}
}

func TestTargetThatChangesDuringTheQuestion(t *testing.T) {
	x := &target{rev: "1"}
	slow := candor.ConfirmFunc(func(context.Context, *candor.Plan) (candor.Answer, error) {
		x.rev = "2"
		return candor.Answer{Yes: true}, nil
	})
	_, err := candor.Apply(t.Context(), plan(t), x.write(), candor.Guard{Confirm: slow, Ledger: &candor.MemoryLedger{}, Now: clock(noon).Now})
	if r := want(t, err, candor.TargetChanged); !strings.Contains(r.Cause, `rev was "1" and is "2"`) {
		t.Error(r.Cause)
	}
	if x.writes != 0 {
		t.Error("the write ran")
	}
}

// The answer can come after hours, so the age counts again after it.
func TestPlanThatEndsDuringTheQuestion(t *testing.T) {
	for name, answer := range map[string]candor.Answer{"yes": {Yes: true}, "no": {}} {
		t.Run(name, func(t *testing.T) {
			x, now := &target{rev: "1"}, noon
			late := candor.ConfirmFunc(func(context.Context, *candor.Plan) (candor.Answer, error) {
				now = now.Add(26 * time.Hour)
				return answer, nil
			})
			_, err := candor.Apply(t.Context(), plan(t), x.write(), candor.Guard{Confirm: late, Ledger: &candor.MemoryLedger{}, Now: func() time.Time { return now }})
			code := candor.NotConfirmed
			if answer.Yes {
				code = candor.PlanUnusable
			}
			want(t, err, code)
			if x.writes != 0 {
				t.Error("the write ran")
			}
		})
	}
}

// An answer after the end of the plan is of no use, so nobody waits for it.
func TestTheQuestionEndsWithThePlan(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, err := candor.NewPlan(candor.PlanOptions{}, candor.Plan{Service: "s", Account: alice, Action: "set", Basis: map[string]string{"rev": "1"}}, nil)
		if err != nil {
			t.Fatal(err)
		}
		x := &target{rev: "1"}
		never := candor.ConfirmFunc(func(ctx context.Context, _ *candor.Plan) (candor.Answer, error) {
			select {
			case <-ctx.Done():
				return candor.Answer{}, ctx.Err()
			case <-time.After(48 * time.Hour):
				return candor.Answer{Yes: true}, nil
			}
		})
		start := time.Now()
		_, err = candor.Apply(t.Context(), p, x.write(), candor.Guard{Confirm: never, Ledger: &candor.MemoryLedger{}})
		want(t, err, candor.PlanUnusable)
		if d := time.Since(start); d > candor.PlanLife+time.Second || x.writes != 0 {
			t.Error(d, x.writes)
		}
	})
}

func TestFailedWrite(t *testing.T) {
	for _, c := range []struct {
		err   error
		again candor.Code
	}{
		{candor.Refuse(candor.NoAccess, "t", "c", "n"), ""},
		{candor.Refuse(candor.OutcomeUnknown, "t", "c", "n"), candor.OutcomeUnknown},
		{errors.New("other"), candor.OutcomeUnknown},
	} {
		for _, l := range []candor.Ledger{&candor.MemoryLedger{}, candor.Store{Dir: t.TempDir()}} {
			x, p := &target{rev: "1", err: c.err}, plan(t)
			g := candor.Guard{Confirm: yes, Ledger: l, Now: clock(noon).Now}
			if _, err := candor.Apply(t.Context(), p, x.write(), g); err == nil {
				t.Fatal("no error")
			}
			x.err = nil
			_, err := candor.Apply(t.Context(), p, x.write(), g)
			if candor.CodeOf(err) != c.again {
				t.Errorf("after %v: got %v, want %q", c.err, err, c.again)
			}
		}
	}
}

func TestTwoAppliesAtTheSameTime(t *testing.T) {
	l, p := candor.Store{Dir: t.TempDir()}, plan(t)
	var wg sync.WaitGroup
	var mu sync.Mutex
	writes := 0
	for range 8 {
		wg.Go(func() {
			w := (&target{rev: "1"}).write()
			w.Do = func(context.Context) (string, error) { mu.Lock(); writes++; mu.Unlock(); return "", nil }
			_, _ = candor.Apply(context.Background(), p, w, candor.Guard{Confirm: yes, Ledger: l, Now: clock(noon).Now})
		})
	}
	wg.Wait()
	if writes != 1 {
		t.Errorf("%d writes", writes)
	}
}

func TestStore(t *testing.T) {
	s, p := candor.Store{Dir: filepath.Join(t.TempDir(), "plans")}, plan(t)
	if err := s.Save(p); err != nil {
		t.Fatal(err)
	}
	got, err := s.Load(p.Hash[:12])
	if err != nil {
		t.Fatal(err)
	}
	if err := got.Verify(noon); err != nil {
		t.Error("a saved plan does not verify:", err)
	}
	file := filepath.Join(s.Dir, p.Hash+".plan.json")
	if fi, _ := os.Stat(file); fi.Mode().Perm() != 0o600 {
		t.Error("mode", fi.Mode())
	}
	_, err = s.Load("../../../etc")
	want(t, err, candor.InvalidInput)
	_, err = s.Load(strings.Repeat("0", 64))
	want(t, err, candor.PlanUnusable)
	if err := errors.Join(s.Begin(p.Hash, p.Expires), s.Settle(p.Hash, candor.StateDone)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(file); err == nil {
		t.Error("the text of a finished plan stays on the disk")
	}
	_, err = s.Load(p.Hash)
	want(t, err, candor.AlreadyApplied)
}

func TestPlanLife(t *testing.T) {
	for life, works := range map[time.Duration]time.Duration{0: time.Hour, time.Second: time.Second, 90 * time.Minute: 90 * time.Minute, 48 * time.Hour: 48 * time.Hour} {
		c := clock(noon)
		c.Life = life
		p, err := candor.NewPlan(c, candor.Plan{Action: "set"}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if err := p.Verify(noon.Add(works)); err != nil {
			t.Errorf("life %s: %v", life, err)
		}
		want(t, p.Verify(noon.Add(works+time.Second)), candor.PlanUnusable)
		p.Expires = p.Expires.Add(time.Hour)
		if r := want(t, p.Verify(noon), candor.PlanUnusable); !strings.Contains(r.Cause, "hash") {
			t.Error("a plan was made to live longer:", r.Cause)
		}
	}
	for _, life := range []time.Duration{-time.Hour, time.Millisecond} {
		_, err := candor.NewPlan(candor.PlanOptions{Life: life}, candor.Plan{Action: "set"}, nil)
		want(t, err, candor.InvalidInput)
	}
}

func TestSaveKeepsThePlansThatStillWork(t *testing.T) {
	s := candor.Store{Dir: t.TempDir()}
	save := func(age, life time.Duration) *candor.Plan {
		t.Helper()
		p, err := candor.NewPlan(candor.PlanOptions{Now: func() time.Time { return time.Now().Add(-age) }, Life: life}, candor.Plan{Action: "set"}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.Save(p); err != nil {
			t.Fatal(err)
		}
		return p
	}
	long, ended, old := save(10*time.Hour, 12*time.Hour), save(90*time.Minute, time.Hour), save(10*time.Hour, time.Hour)
	save(0, 0)
	for name, c := range map[string]struct {
		p    *candor.Plan
		code candor.Code
	}{"long life": {long, ""}, "ended a short time ago": {ended, ""}, "old": {old, candor.PlanUnusable}} {
		if _, err := s.Load(c.p.Hash); candor.CodeOf(err) != c.code {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestSecretNeverPrints(t *testing.T) {
	const token = "tok-123456"
	s := candor.NewSecret(token)
	raw, _ := json.Marshal(map[string]any{"a": s, "b": &s})
	for _, text := range []string{fmt.Sprint(s), fmt.Sprintf("%v %+v %#v %q %x %d %s", s, s, s, s, s, s, &s), fmt.Sprintf("%+v", struct{ S candor.Secret }{s}), string(raw), s.Scrub("a " + token)} {
		if strings.Contains(text, token) || strings.Contains(text, "746f6b") {
			t.Error("the token is in", text)
		}
	}
}

func TestTokenSources(t *testing.T) {
	t.Setenv("CANDOR_TEST_TOKEN", "abc")
	for _, src := range []candor.TokenSource{candor.EnvToken("CANDOR_TEST_TOKEN"), candor.CommandToken("echo", "abc"), candor.StaticToken("abc\n")} {
		if s, err := src(t.Context()); err != nil || s.Reveal() != "abc" {
			t.Error(s.Reveal(), err)
		}
	}
	_, err := candor.EnvToken("CANDOR_TEST_NONE")(t.Context())
	want(t, err, candor.TokenMissing)
	_, err = candor.CommandToken("sh", "-c", "echo hunter2; echo hunter2 >&2; exit 3")(t.Context())
	if r := want(t, err, candor.TokenMissing); strings.Contains(r.Text()+fmt.Sprintf("%+v", r), "hunter2") {
		t.Error("the error shows the output of the program")
	}
	_, err = candor.StaticToken("two words")(t.Context())
	want(t, err, candor.InvalidInput)
}

func TestProgramConfirms(t *testing.T) {
	t.Setenv("CANDOR_TEST_SECRET", "x")
	sh := func(script string) candor.ConfirmProgram {
		return candor.ConfirmProgram{Path: "sh", Args: []string{"-c", script}, Hide: []string{"CANDOR_TEST_SECRET"}}
	}
	p := plan(t)
	if a, err := sh(`grep -q '"action":"set"' && test -z "$CANDOR_TEST_SECRET"`).Confirm(t.Context(), p); err != nil || !a.Yes {
		t.Error(a, err)
	}
	if a, err := sh("echo not today; exit 1").Confirm(t.Context(), p); err != nil || a.Yes || a.Reason != "not today" {
		t.Error(a, err)
	}
	for _, c := range []candor.ConfirmProgram{sh("exit 2"), sh("kill -9 $$"), {Path: "/no/such/program"}} {
		if a, err := c.Confirm(t.Context(), p); err == nil || a.Yes {
			t.Error(c.Args, a, err)
		}
	}
}

// The program starts a child that keeps its output open.
func TestTheEndOfTheTimeStopsTheWholeProgram(t *testing.T) {
	mark := filepath.Join(t.TempDir(), "mark")
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	a, err := candor.ConfirmProgram{Path: "sh", Args: []string{"-c", `(sleep 1; echo x >"$0"; sleep 8) & wait`, mark}}.Confirm(ctx, plan(t))
	if err == nil || a.Yes {
		t.Error(a, err)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("the answer came after %s", d)
	}
	time.Sleep(time.Until(start.Add(1500 * time.Millisecond)))
	if _, err := os.Stat(mark); err == nil {
		t.Error("the child of the program still runs")
	}
}

// The answer is the exit status. A child that stays does not change it.
func TestAProgramThatLeavesAChildBehind(t *testing.T) {
	for script, yes := range map[string]bool{"sleep 8 & exit 0": true, "echo no time; sleep 8 & exit 1": false} {
		start := time.Now()
		a, err := candor.ConfirmProgram{Path: "sh", Args: []string{"-c", script}}.Confirm(t.Context(), plan(t))
		if err != nil || a.Yes != yes || (!yes && a.Reason != "no time") {
			t.Error(script, a, err)
		}
		if d := time.Since(start); d > 5*time.Second {
			t.Errorf("%s: the answer came after %s", script, d)
		}
	}
}

type tty struct {
	io.Reader
	strings.Builder
}

func (*tty) Close() error { return nil }

func TestTerminalConfirms(t *testing.T) {
	for in, ok := range map[string]bool{"yes\n": true, "y\n": false, "\n": false, "no\n": false} {
		x := &tty{Reader: strings.NewReader(in)}
		a, err := candor.ConfirmTerminal{Open: func() (io.ReadWriteCloser, error) { return x, nil }}.Confirm(t.Context(), plan(t))
		if err != nil || a.Yes != ok {
			t.Errorf("%q: %v %v", in, a, err)
		}
		if !strings.Contains(x.String(), `"a" -> "b"`) {
			t.Error("the question does not show the change")
		}
	}
	_, err := candor.ConfirmTerminal{Open: func() (io.ReadWriteCloser, error) { return nil, os.ErrNotExist }}.Confirm(t.Context(), plan(t))
	if err == nil {
		t.Error("no terminal gave an answer")
	}
}

func TestPlanTextHidesNothing(t *testing.T) {
	p, err := candor.NewPlan(candor.PlanOptions{}, candor.Plan{Changes: []candor.Change{{Field: "text", To: "safe\x1b[2K\rother \u202egnp.exe\nline two"}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if text := p.Text(); strings.ContainsAny(text, "\x1b\r\u202e") || !strings.Contains(text, `\x1b[2K\x0dother \u202egnp`) || !strings.Contains(text, "+ line two") {
		t.Error(text)
	}
}

func TestSealRefusesTextThatIsNotUTF8(t *testing.T) {
	const bad = "a\xe2"
	for name, p := range map[string]candor.Plan{
		"service":      {Service: bad},
		"action":       {Action: bad},
		"account id":   {Account: candor.Account{ID: bad}},
		"account name": {Account: candor.Account{Name: bad}},
		"target":       {Target: bad},
		"warning":      {Warnings: []string{"a", bad}},
		"field":        {Changes: []candor.Change{{Field: bad}}},
		"old value":    {Changes: []candor.Change{{Field: "f", From: bad}}},
		"new value":    {Changes: []candor.Change{{Field: "f"}, {Field: "f", To: bad}}},
		"basis key":    {Basis: map[string]string{bad: "1"}},
		"basis value":  {Basis: map[string]string{"rev": bad}},
	} {
		if _, err := candor.NewPlan(candor.PlanOptions{}, p, nil); candor.CodeOf(err) != candor.InvalidInput {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestCodes(t *testing.T) {
	seen := map[int]bool{0: true, 1: true}
	readme, err := os.ReadFile("docs/refusals.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range candor.Codes() {
		if seen[c.Exit] {
			t.Errorf("the exit status %d is used twice", c.Exit)
		}
		seen[c.Exit] = true
		if row := fmt.Sprintf("| `%s` | %d | `%s` | %s |", c.Code, c.Exit, c.Retry, c.Meaning); !strings.Contains(string(readme), row) {
			t.Errorf("docs/refusals.md has no row: %s", row)
		}
	}
}

func FuzzClean(f *testing.F) {
	f.Add("a\x1b[31m\u202e\xff")
	f.Fuzz(func(t *testing.T, s string) {
		out := candor.Clean(s)
		if strings.ContainsAny(out, "\x1b\r\x00\x07\u202e\u2066\u200b\u200c\u2060\u3164") {
			t.Errorf("%q -> %q", s, out)
		}
		if candor.Clean(out) != out {
			t.Errorf("%q is cleaned twice to another text", s)
		}
	})
}

func FuzzPlanRoundTrip(f *testing.F) {
	f.Add("a", "b < c", "\u2028")
	f.Add("a", "\ufffd", "b")
	f.Add("0", "0", "\xe2")
	f.Fuzz(func(t *testing.T, a, b, c string) {
		p, err := candor.NewPlan(candor.PlanOptions{}, candor.Plan{Target: a, Changes: []candor.Change{{Field: a, From: b, To: c}}, Basis: map[string]string{a: b}}, map[string]string{b: c})
		if valid := utf8.ValidString(a) && utf8.ValidString(b) && utf8.ValidString(c); !valid {
			if candor.CodeOf(err) != candor.InvalidInput {
				t.Errorf("text that is not UTF-8 gives %v", err)
			}
			return
		}
		if err != nil {
			t.Fatal(err)
		}
		raw, err := json.MarshalIndent(p, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		var back candor.Plan
		if err := json.Unmarshal(raw, &back); err != nil {
			t.Fatal(err)
		}
		if err := back.Verify(p.Created); err != nil {
			t.Error(err)
		}
	})
}
