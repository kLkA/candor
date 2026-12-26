package candor_test

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/klka/candor"
)

func TestLimitIsAContext(t *testing.T) {
	type key struct{}
	synctest.Test(t, func(t *testing.T) {
		parent, stop := context.WithCancel(context.WithValue(t.Context(), key{}, "v"))
		a, cancelA := candor.WithLimit(parent, time.Minute)
		b, cancelB := candor.WithLimit(parent, time.Hour)
		c, cancelC := candor.WithLimit(parent, time.Hour)
		defer cancelA()
		defer cancelC()
		child, cancel := context.WithCancel(a)
		defer cancel()
		if a.Err() != nil || a.Value(key{}) != "v" {
			t.Error(a.Err(), a.Value(key{}))
		}
		cancelB()
		cancelB()
		if !errors.Is(b.Err(), context.Canceled) {
			t.Error("cancel:", b.Err())
		}
		time.Sleep(time.Minute)
		synctest.Wait()
		if !errors.Is(a.Err(), context.DeadlineExceeded) || !errors.Is(child.Err(), context.DeadlineExceeded) || !errors.Is(context.Cause(child), context.DeadlineExceeded) {
			t.Error("the end of the time:", a.Err(), child.Err())
		}
		stop()
		synctest.Wait()
		if !errors.Is(c.Err(), context.Canceled) {
			t.Error("the end of the parent:", c.Err())
		}
	})
}

// Two questions at the same time, and a limit inside a limit.
func TestTheLimitWaitsForEveryQuestion(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		outer, cancel := candor.WithLimit(t.Context(), time.Minute)
		defer cancel()
		inner, cancel := candor.WithLimit(outer, time.Minute)
		defer cancel()
		ended := make(chan error)
		for _, d := range []time.Duration{10 * time.Minute, 20 * time.Minute} {
			go func() {
				p, err := candor.NewPlan(candor.PlanOptions{}, candor.Plan{Service: "s", Account: alice, Action: "set", Basis: map[string]string{"rev": "1"}}, nil)
				if err == nil {
					slow := candor.ConfirmFunc(func(ctx context.Context, _ *candor.Plan) (candor.Answer, error) {
						time.Sleep(d)
						return candor.Answer{Yes: true}, ctx.Err()
					})
					_, err = candor.Apply(inner, p, (&target{rev: "1"}).write(), candor.Guard{Confirm: slow, Ledger: &candor.MemoryLedger{}})
				}
				ended <- err
			}()
		}
		if err := errors.Join(<-ended, <-ended, inner.Err()); err != nil {
			t.Error(err)
		}
		start := time.Now()
		<-inner.Done()
		<-outer.Done()
		if d := time.Since(start); d != time.Minute {
			t.Errorf("%s were left after the questions", d)
		}
	})
}
