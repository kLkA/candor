package candor_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/klka/candor"
)

func savedAgo(t *testing.T, s candor.Store, age time.Duration) *candor.Plan {
	t.Helper()
	p, err := candor.NewPlan(candor.PlanOptions{Now: func() time.Time { return time.Now().Add(-age) }}, candor.Plan{Service: "s", Action: "set", Target: "x"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Save(p); err != nil {
		t.Fatal(err)
	}
	return p
}

func exists(s candor.Store, p *candor.Plan, end string) bool {
	_, err := os.Stat(filepath.Join(s.Dir, p.Hash+end))
	return err == nil
}

// A plan that ended cannot run, so the note that it ran is of no use. A result that nobody knows
// stays, with its text.
func TestSaveRemovesOnlyWhatIsFinished(t *testing.T) {
	s := candor.Store{Dir: t.TempDir()}
	plans := map[string]*candor.Plan{}
	for name, c := range map[string]struct {
		age   time.Duration
		state candor.State
	}{"old done": {10 * time.Hour, candor.StateDone}, "old discarded": {10 * time.Hour, candor.StateDiscarded}, "new done": {0, candor.StateDone}, "just ended": {90 * time.Minute, candor.StateDone},
		"old uncertain": {10 * time.Hour, candor.StateUncertain}, "old started": {10 * time.Hour, candor.StateStarted}, "new uncertain": {0, candor.StateUncertain}} {
		p := savedAgo(t, s, 0)
		if c.age > 0 {
			p = savedAgo(t, s, c.age)
		}
		if err := s.Begin(p.Hash, p.Expires); err != nil {
			t.Fatal(err)
		}
		if c.state != candor.StateStarted {
			if err := s.Settle(p.Hash, c.state); err != nil {
				t.Fatal(err)
			}
		}
		plans[name] = p
	}
	savedAgo(t, s, 0)
	for name, w := range map[string][2]bool{ // the file of the plan, and the state
		"old done": {false, false}, "old discarded": {false, false}, "new done": {false, true}, "just ended": {false, true},
		"old uncertain": {true, true}, "old started": {true, true}, "new uncertain": {true, true},
	} {
		if got := [2]bool{exists(s, plans[name], ".plan.json"), exists(s, plans[name], ".state")}; got != w {
			t.Errorf("%s: plan and state are there: %v, want %v", name, got, w)
		}
	}
}

func TestList(t *testing.T) {
	s := candor.Store{Dir: filepath.Join(t.TempDir(), "none")}
	if list, err := s.List(); err != nil || len(list) != 0 {
		t.Error(list, err)
	}
	old, ready, done, lost := savedAgo(t, s, 30*time.Minute), savedAgo(t, s, 0), savedAgo(t, s, 0), savedAgo(t, s, 10*time.Minute)
	if err := errors.Join(s.Begin(done.Hash, done.Expires), s.Settle(done.Hash, candor.StateDone), s.Begin(lost.Hash, lost.Expires), s.Settle(lost.Hash, candor.StateUncertain)); err != nil {
		t.Fatal(err)
	}
	// Only the state is left of this one, and the file of the next one is damaged.
	if err := s.Begin("aaaaaaaaaaaa", time.Time{}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.Dir, "bbbbbbbbbbbb.plan.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	list, err := s.List()
	if err != nil || len(list) != 5 {
		t.Fatal(list, err)
	}
	for i, w := range []struct {
		hash  string
		state candor.State
		text  bool
	}{{"aaaaaaaaaaaa", candor.StateStarted, false}, {"bbbbbbbbbbbb", candor.StateFree, false}, {old.Hash, candor.StateFree, true}, {lost.Hash, candor.StateUncertain, true}, {ready.Hash, candor.StateFree, true}} {
		if got := list[i]; got.Hash != w.hash || got.State != w.state || (got.Plan != nil) != w.text {
			t.Errorf("%d: %+v, want %+v", i, got, w)
		}
	}
}

func TestDiscard(t *testing.T) {
	s := candor.Store{Dir: t.TempDir()}
	free := savedAgo(t, s, 0)
	if _, err := s.Discard(free.Hash[:12]); err != nil {
		t.Fatal(err)
	}
	if exists(s, free, ".plan.json") {
		t.Error("the text is still there")
	}
	// Somebody kept a copy of the plan, for example with an approval.
	x := &target{rev: "1"}
	w := x.write()
	w.Account = free.Account
	w.Basis = nil
	_, err := candor.Apply(t.Context(), free, w, candor.Guard{Confirm: yes, Ledger: s})
	want(t, err, candor.PlanUnusable)
	_, err = s.Load(free.Hash)
	want(t, err, candor.PlanUnusable)

	for _, state := range []candor.State{candor.StateStarted, candor.StateUncertain} {
		p := savedAgo(t, s, 0)
		if err := s.Begin(p.Hash, p.Expires); err != nil {
			t.Fatal(err)
		}
		if state == candor.StateUncertain {
			if err := s.Settle(p.Hash, state); err != nil {
				t.Fatal(err)
			}
		}
		_, err := s.Discard(p.Hash)
		want(t, err, candor.OutcomeUnknown)
		if !exists(s, p, ".plan.json") {
			t.Error("the plan is gone without the word of a person")
		}
		if _, err := s.DiscardChecked(p.Hash); err != nil || exists(s, p, ".plan.json") {
			t.Error(err)
		}
		if err := s.Begin(p.Hash, p.Expires); !errors.Is(err, candor.ErrStarted) {
			t.Error("a discarded plan can run:", err)
		}
	}
	done := savedAgo(t, s, 0)
	if err := errors.Join(s.Begin(done.Hash, done.Expires), s.Settle(done.Hash, candor.StateDone)); err != nil {
		t.Fatal(err)
	}
	_, err = s.DiscardChecked(done.Hash)
	want(t, err, candor.AlreadyApplied)
	_, err = s.DiscardChecked("000000000000")
	want(t, err, candor.PlanUnusable)
}

// A crash between two steps would leave a plan that never ran as started. So a reader must never see
// that state.
func TestDiscardIsOneStep(t *testing.T) {
	s := candor.Store{Dir: t.TempDir()}
	for range 200 {
		p := savedAgo(t, s, 0)
		stop, seen := make(chan struct{}), make(chan candor.State, 1)
		go func() {
			defer close(seen)
			for {
				if st, _ := s.State(p.Hash); st != candor.StateFree && st != candor.StateDiscarded {
					seen <- st
					return
				}
				select {
				case <-stop:
					return
				default:
				}
			}
		}()
		if _, err := s.Discard(p.Hash); err != nil {
			t.Fatal(err)
		}
		close(stop)
		if st, ok := <-seen; ok {
			t.Fatalf("the state was %q for a moment", st)
		}
	}
}

// A crash can also leave the text of a plan that is closed already.
func TestDiscardAgain(t *testing.T) {
	s := candor.Store{Dir: t.TempDir()}
	p := savedAgo(t, s, 0)
	if err := os.WriteFile(filepath.Join(s.Dir, p.Hash+".state"), []byte("discarded"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Discard(p.Hash); err != nil || exists(s, p, ".plan.json") {
		t.Error("the text is still there:", err)
	}
	if list, _ := filepath.Glob(filepath.Join(s.Dir, "tmp-*")); len(list) != 0 {
		t.Error("a file is left behind:", list)
	}
}
