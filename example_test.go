package candor_test

import (
	"context"
	"errors"
	"fmt"

	"github.com/klka/candor"
)

// A caller reads the code and decides. It does not parse text.
func ExampleRefusal() {
	call := func() error {
		r := candor.Refuse(candor.MissingPermission, "read the note 1", "the token has no scope notes:read", "make a token with this scope")
		r.Missing = []string{"notes:read"}
		return fmt.Errorf("sync: %w", r)
	}
	var r *candor.Refusal
	if errors.As(call(), &r) {
		fmt.Println(r.Code, r.Code.Exit(), r.Retry, r.Missing)
	}
	// Output: missing_permission 13 after_change [notes:read]
}

// The caller gives the confirmation. This one allows only short texts.
func ExampleConfirmFunc() {
	short := candor.ConfirmFunc(func(_ context.Context, p *candor.Plan) (candor.Answer, error) {
		for _, c := range p.Changes {
			if len(c.To) > 10 {
				return candor.Answer{Reason: c.Field + " is too long"}, nil
			}
		}
		return candor.Answer{Yes: true}, nil
	})
	a, _ := short.Confirm(context.Background(), &candor.Plan{Changes: []candor.Change{{Field: "text", To: "a very long text"}}})
	fmt.Println(a.Yes, a.Reason)
	// Output: false text is too long
}

func ExampleReport_Require() {
	r := candor.Report{Service: "notes", Abilities: []candor.Ability{{Name: "set", Can: candor.CanNo, Missing: []string{"notes:write"}}}}
	refusal, _ := candor.AsRefusal(r.Require("set"))
	fmt.Println(refusal.Code, refusal.Missing)
	// Output: missing_permission [notes:write]
}
