package candor_test

import (
	"crypto/ed25519"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/klka/candor"
)

func key(seed byte) ed25519.PrivateKey {
	return ed25519.NewKeyFromSeed([]byte(strings.Repeat(string(rune(seed)), ed25519.SeedSize)))
}

func approvers() candor.Approvers {
	return candor.Approvers{"ana": key('a').Public().(ed25519.PublicKey), "ben": key('b').Public().(ed25519.PublicKey), "bad": {1}}
}

func approve(t *testing.T, p *candor.Plan, at time.Time, life time.Duration) *candor.Approval {
	t.Helper()
	c := clock(at)
	c.Life = life
	a, err := candor.NewApproval(c, p, "ana", key('a'))
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestAnApprovalRunsOnePlanOnce(t *testing.T) {
	x, p := &target{rev: "1"}, plan(t)
	raw, err := json.Marshal(approve(t, p, noon, 0))
	if err != nil {
		t.Fatal(err)
	}
	var a candor.Approval
	if err := json.Unmarshal(raw, &a); err != nil {
		t.Fatal(err)
	}
	g := candor.Guard{Confirm: candor.ConfirmApproval{Approval: &a, Verifier: approvers(), Now: clock(noon).Now}, Ledger: candor.Store{Dir: t.TempDir()}, Now: clock(noon).Now}
	if _, err := candor.Apply(t.Context(), p, x.write(), g); err != nil {
		t.Fatal(err)
	}
	_, err = candor.Apply(t.Context(), p, x.write(), g)
	want(t, err, candor.AlreadyApplied)
	if x.writes != 1 {
		t.Errorf("%d writes", x.writes)
	}
}

func TestAnApprovalThatDoesNotCount(t *testing.T) {
	for name, c := range map[string]struct {
		change func(*candor.Approval)
		at     time.Time
		cause  string
	}{
		"other plan":       {change: func(a *candor.Approval) { a.Plan = strings.Repeat("0", 64) }, cause: "for the plan 000000000000"},
		"short hash":       {change: func(a *candor.Approval) { a.Plan = a.Plan[:12] }, cause: "whole hash"},
		"longer life":      {change: func(a *candor.Approval) { a.Expires = a.Expires.Add(time.Hour) }, cause: "signature"},
		"other time":       {change: func(a *candor.Approval) { a.At = a.At.Add(-time.Second) }, cause: "signature"},
		"part of a second": {change: func(a *candor.Approval) { a.Expires = a.Expires.Add(1) }, cause: "whole second"},
		"name of another":  {change: func(a *candor.Approval) { a.By = "ben" }, cause: "signature"},
		"unknown name":     {change: func(a *candor.Approval) { a.By = "zoe" }, cause: "no public key"},
		"broken key":       {change: func(a *candor.Approval) { a.By = "bad" }, cause: "no public key"},
		"name with a line": {change: func(a *candor.Approval) { a.By = "ana\nx" }, cause: "name"},
		"no signature":     {change: func(a *candor.Approval) { a.Signature = nil }, cause: "signature"},
		"other signature":  {change: func(a *candor.Approval) { a.Signature = ed25519.Sign(key('b'), a.Message()) }, cause: "signature"},
		"signature elsewhere": {change: func(a *candor.Approval) {
			a.Signature = ed25519.Sign(key('a'), []byte(strings.TrimPrefix(string(a.Message()), "candor approval v1\n")))
		}, cause: "signature"},
		"too old":     {at: noon.Add(11 * time.Minute), cause: "ended at"},
		"from later":  {at: noon.Add(-6 * time.Minute), cause: "future"},
		"last second": {at: noon.Add(10 * time.Minute)},
		"clock ahead": {at: noon.Add(-4 * time.Minute)},
	} {
		t.Run(name, func(t *testing.T) {
			x, p := &target{rev: "1"}, plan(t)
			a := approve(t, p, noon, 10*time.Minute)
			if c.change != nil {
				c.change(a)
			}
			if c.at.IsZero() {
				c.at = noon
			}
			_, err := candor.Apply(t.Context(), p, x.write(), candor.Guard{Confirm: candor.ConfirmApproval{Approval: a, Verifier: approvers(), Now: clock(c.at).Now}, Ledger: &candor.MemoryLedger{}, Now: clock(c.at).Now})
			if c.cause == "" {
				if err != nil {
					t.Error(err)
				}
				return
			}
			if r := want(t, err, candor.NotConfirmed); !strings.Contains(r.Cause, c.cause) {
				t.Error(r.Cause)
			}
			if x.writes != 0 {
				t.Error("the write ran")
			}
		})
	}
}

func TestAnApprovalEndsWithThePlan(t *testing.T) {
	p := plan(t)
	if a := approve(t, p, noon.Add(50*time.Minute), time.Hour); !a.Expires.Equal(p.Expires) {
		t.Error(a.Expires)
	}
	if a := approve(t, p, noon, time.Minute); !a.Expires.Equal(noon.Add(time.Minute)) {
		t.Error(a.Expires)
	}
}

func TestApproveRefuses(t *testing.T) {
	p := plan(t)
	changed := *p
	changed.Target = "another"
	for name, c := range map[string]struct {
		plan *candor.Plan
		at   time.Time
		by   string
		key  ed25519.PrivateKey
		code candor.Code
	}{
		"changed plan": {&changed, noon, "ana", key('a'), candor.PlanUnusable},
		"old plan":     {p, noon.Add(2 * time.Hour), "ana", key('a'), candor.PlanUnusable},
		"no name":      {p, noon, "", key('a'), candor.InvalidInput},
		"no key":       {p, noon, "ana", nil, candor.InvalidInput},
	} {
		_, err := candor.NewApproval(clock(c.at), c.plan, c.by, c.key)
		if candor.CodeOf(err) != c.code {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := (candor.ConfirmApproval{}).Confirm(t.Context(), p); err == nil {
		t.Error("nothing gave a yes")
	}
}
