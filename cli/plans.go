package cli

import (
	"context"
	"flag"
	"fmt"
	"strings"
	"time"

	"github.com/klka/candor"
)

// With gives a command the client of the service that open makes.
func With[C any](open func(*Call) (C, error), run func(context.Context, *Call, C) (Result, error)) func(context.Context, *Call) (Result, error) {
	return func(ctx context.Context, c *Call) (Result, error) {
		client, err := open(c)
		if err != nil {
			return nil, err
		}
		return run(ctx, c, client)
	}
}

const exampleHash = "4a92b0597e2eabd608c99c9ecd8f884f4a121890fd9f7a4d999d09500ae8c861"

// PlanCommands returns the commands that a program with saved plans needs: apply, plans and discard.
// apply is mostly the method Apply of the client, and help says what it does.
func PlanCommands[C any, R Result](help string, open func(*Call) (C, error), apply func(C, context.Context, *candor.Plan) (R, error)) []Command {
	return []Command{
		{Name: "apply", Args: "<hash>", Help: help, Example: exampleHash, MinArgs: 1, MaxArgs: 1,
			Flags: func(fs *flag.FlagSet) {
				fs.String("approval", "", "file with the signed approval of a person, - for standard input")
			},
			Run: func(ctx context.Context, c *Call) (Result, error) {
				c.approval = c.flag("approval")
				client, err := open(c)
				if err != nil {
					return nil, err
				}
				s, err := c.Store()
				if err != nil {
					return nil, err
				}
				p, err := s.Load(c.Args[0])
				if err != nil {
					return nil, err
				}
				return Return(apply(client, ctx, p))
			}},
		{Name: "plans", Help: "list the saved plans that did not run, or whose result is not known",
			Run: func(_ context.Context, c *Call) (Result, error) { return Return(c.plans()) }},
		{Name: "discard", Args: "<hash>", Help: "delete a saved plan, so that it does not run", Example: exampleHash, MinArgs: 1, MaxArgs: 1,
			Flags: func(fs *flag.FlagSet) {
				fs.Bool("checked", false, "a person looked at the target; needed when the plan was started or its result is not known")
			},
			Run: func(_ context.Context, c *Call) (Result, error) {
				s, err := c.Store()
				if err != nil {
					return nil, err
				}
				discard := s.Discard
				if c.flag("checked") == "true" {
					discard = s.DiscardChecked
				}
				hash, err := discard(c.Args[0])
				return Return(&Discarded{hash}, err)
			}},
	}
}

// flag returns a flag of this run, so two runs of one program at the same time do not share it.
func (c *Call) flag(name string) string { return c.flags.Lookup(name).Value.String() }

// Plans is the result of the command plans.
type Plans struct {
	Plans []PlanLine `json:"plans"`
}

// PlanLine is one saved plan, without the text of its write.
type PlanLine struct {
	Hash string `json:"hash"`
	// State is ready, too_old, started, uncertain or damaged.
	State string `json:"state"`
	// AgeSeconds and the values after it are left out when the file of the plan cannot be read.
	AgeSeconds int64     `json:"age_seconds,omitempty"`
	Expires    time.Time `json:"expires,omitzero"`
	Action     string    `json:"action,omitempty"`
	Target     string    `json:"target,omitempty"`
}

func (c *Call) plans() (*Plans, error) {
	s, err := c.Store()
	if err != nil {
		return nil, err
	}
	list, err := s.List()
	if err != nil {
		return nil, err
	}
	now := time.Now()
	if c.Plans.Now != nil {
		now = c.Plans.Now()
	}
	out := &Plans{Plans: []PlanLine{}}
	for _, x := range list {
		l := PlanLine{Hash: x.Hash, State: string(x.State)}
		if x.State == candor.StateFree {
			l.State = "ready"
		}
		if p := x.Plan; p != nil {
			l.AgeSeconds, l.Expires, l.Action, l.Target = int64(now.Sub(p.Created)/time.Second), p.Expires, p.Action, p.Target
			if x.State == candor.StateFree && now.After(p.Expires) {
				l.State = "too_old"
			}
		} else if x.State == candor.StateFree {
			l.State = "damaged"
		}
		out.Plans = append(out.Plans, l)
	}
	return out, nil
}

// Text returns the plans for a person.
func (p *Plans) Text() string {
	var b strings.Builder
	for _, l := range p.Plans {
		if l.Expires.IsZero() {
			fmt.Fprintf(&b, "%.12s  %-9s  the file of the plan cannot be read\n", l.Hash, l.State)
			continue
		}
		fmt.Fprintf(&b, "%.12s  %-9s  made %s ago  %s: %s\n", l.Hash, l.State, time.Duration(l.AgeSeconds)*time.Second, candor.Line(l.Action), candor.Line(l.Target))
	}
	if len(p.Plans) == 0 {
		b.WriteString("no plans\n")
	}
	return b.String()
}

// Discarded is the result of the command discard.
type Discarded struct {
	Hash string `json:"hash"`
}

// Text returns the result for a person.
func (d *Discarded) Text() string { return "discarded: " + d.Hash + "\n" }
