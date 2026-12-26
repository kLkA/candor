package candor

import (
	"context"
	"errors"
	"sync"
	"time"
)

// Write is the part of a plan that only the client of the service knows.
type Write[R any] struct {
	Service string
	Account Account
	// Basis reads the state of the target again, with the same keys as Plan.Basis.
	Basis func(ctx context.Context) (map[string]string, error)
	// Do sends the write. It returns a refusal with OutcomeUnknown when the write may have landed.
	Do func(ctx context.Context) (R, error)
}

// Guard holds what decides if a write may run.
type Guard struct {
	// Confirm is asked once for each plan. Its context ends with the plan. Nil means no.
	Confirm Confirmer
	// Ledger remembers which plans ran. It must not be nil.
	Ledger Ledger
	// Now replaces the time in tests.
	Now func() time.Time
}

// Apply runs a plan at most once. It refuses a plan that was changed, is too old, ran before, was
// made by another account, was not confirmed, or whose target changed.
func Apply[R any](ctx context.Context, p *Plan, w Write[R], g Guard) (R, error) {
	var zero R
	if p == nil || g.Ledger == nil {
		return zero, errors.New("candor: Apply needs a plan and a ledger")
	}
	refuse := func(err error) (R, error) {
		if r, ok := AsRefusal(err); ok && r.Service == "" {
			r.Service = w.Service
		}
		return zero, err
	}
	if err := p.Verify(nowOf(g.Now)); err != nil {
		return refuse(err)
	}
	if p.Service != w.Service || p.Account.ID != w.Account.ID || p.Account.Site != w.Account.Site {
		return refuse(Refuse(PlanUnusable, p.tried(), "the plan was made for "+p.Service+" as "+p.Account.String()+", and this is "+w.Service+" as "+w.Account.String(), "use the account of the plan, or make a new plan"))
	}
	if err := ranBefore(g.Ledger, p); err != nil {
		return refuse(err)
	}
	same := func() error {
		now, err := w.Basis(ctx)
		if err != nil {
			return err
		}
		if d := difference(p.Basis, now); d != "" {
			return Refuse(TargetChanged, p.tried(), "the target changed after the plan was made: "+d, "read the target, then make a new plan")
		}
		return nil
	}
	if err := same(); err != nil {
		return refuse(err)
	}
	if g.Confirm == nil {
		return refuse(Refuse(NotConfirmed, p.tried(), "no confirmation is set up, and no answer is a no", "give a confirmer"))
	}
	answer, err := ask(ctx, p, g)
	if err != nil {
		// The question ends with the plan, and then that is the cause.
		if err := p.Verify(nowOf(g.Now)); err != nil {
			return refuse(err)
		}
		return refuse(Refuse(NotConfirmed, p.tried(), "the confirmation did not give an answer: "+err.Error(), "correct the confirmation, then apply the same plan again").Because(err))
	}
	if !answer.Yes {
		cause := "the answer was no"
		if answer.Reason != "" {
			cause += ": " + answer.Reason
		}
		return refuse(Refuse(NotConfirmed, p.tried(), cause, "ask what must change, then make a new plan"))
	}
	// The answer can come after hours.
	if err := p.Verify(nowOf(g.Now)); err != nil {
		return refuse(err)
	}
	if err := same(); err != nil {
		return refuse(err)
	}
	if err := g.Ledger.Begin(p.Hash, p.Expires); err != nil {
		if errors.Is(err, ErrStarted) {
			if err := ranBefore(g.Ledger, p); err != nil {
				return refuse(err)
			}
		}
		return refuse(err)
	}
	res, err := w.Do(ctx)
	if err != nil {
		// Only a clear refusal of the service proves that nothing was written.
		if r, ok := AsRefusal(err); ok && r.Code != OutcomeUnknown {
			return zero, errors.Join(err, g.Ledger.Settle(p.Hash, StateFree))
		}
		_ = g.Ledger.Settle(p.Hash, StateUncertain)
		return zero, err
	}
	// When this fails, the plan stays started, and it still cannot run again.
	_ = g.Ledger.Settle(p.Hash, StateDone)
	return res, nil
}

// ask waits for the answer until the plan ends. This time does not count for a limit of [WithLimit].
func ask(ctx context.Context, p *Plan, g Guard) (Answer, error) {
	defer pauseLimit(ctx)()
	// One second more, so that the plan is surely too old when the wait ends.
	ctx, cancel := context.WithTimeout(ctx, p.Expires.Sub(nowOf(g.Now))+time.Second)
	defer cancel()
	return g.Confirm.Confirm(ctx, p)
}

func ranBefore(l Ledger, p *Plan) error {
	s, err := l.State(p.Hash)
	switch {
	case err != nil:
		return err
	case s == StateDone:
		return Refuse(AlreadyApplied, p.tried(), "this plan was applied before, and a plan runs once", "make a new plan if you want the same write again")
	case s == StateDiscarded:
		return Refuse(PlanUnusable, p.tried(), "a person discarded this plan", "make a new plan")
	case s == StateStarted || s == StateUncertain:
		return Refuse(OutcomeUnknown, p.tried(), "this plan was started before, and its result is not known", "read the target; make a new plan only if the write is not there")
	}
	return nil
}

// State is what a ledger knows about a plan.
type State string

const (
	StateFree      State = ""
	StateStarted   State = "started"
	StateDone      State = "done"
	StateUncertain State = "uncertain"
	StateDiscarded State = "discarded" // a person closed the plan, and it does not run
)

// ErrStarted is the answer of [Ledger.Begin] for a plan that is not free.
var ErrStarted = errors.New("the plan was started before")

// Ledger remembers which plans ran. It may forget a plan that is done after the end of the plan. A
// plan that is started or uncertain must stay until a person closes it.
type Ledger interface {
	State(hash string) (State, error)
	// Begin marks a free plan as started. end is when the plan stops working. Two calls at the same
	// time must not both pass.
	Begin(hash string, end time.Time) error
	Settle(hash string, s State) error
}

// MemoryLedger is a ledger for one process.
type MemoryLedger struct {
	mu     sync.Mutex
	states map[string]State
}

func (l *MemoryLedger) State(hash string) (State, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.states[hash], nil
}

func (l *MemoryLedger) Begin(hash string, _ time.Time) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.states[hash] != StateFree {
		return ErrStarted
	}
	if l.states == nil {
		l.states = map[string]State{}
	}
	l.states[hash] = StateStarted
	return nil
}

func (l *MemoryLedger) Settle(hash string, s State) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.states == nil {
		l.states = map[string]State{}
	}
	l.states[hash] = s
	return nil
}
