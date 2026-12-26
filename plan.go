package candor

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// PlanLife is the age at which a plan stops working when [PlanOptions] sets no other.
const PlanLife = time.Hour

// Change is one value that a write sets.
type Change struct {
	Field string `json:"field"`
	From  string `json:"from"`
	To    string `json:"to"`
}

// Plan is a write that did not run yet. The hash covers every other field, so a plan that was
// changed after it was shown does not run.
type Plan struct {
	Service string `json:"service"`
	// Account is the identity that made the plan. Only this account can apply it.
	Account Account `json:"account"`
	Action  string  `json:"action"`
	// Target names the object for a person.
	Target   string   `json:"target"`
	Changes  []Change `json:"changes"`
	Warnings []string `json:"warnings,omitempty"`
	// Basis is the state of the target that the plan was made for.
	Basis map[string]string `json:"basis"`
	// Payload is the input of the write, for the client that made the plan.
	Payload json.RawMessage `json:"payload"`
	Created time.Time       `json:"created"`
	Expires time.Time       `json:"expires"`
	// Nonce makes two plans of the same write different, so each can run once.
	Nonce string `json:"nonce"`
	Hash  string `json:"hash"`
}

// PlanOptions says how to make a plan. The zero value uses the real time, a random nonce and the usual
// life. Now and Nonce are for tests.
type PlanOptions struct {
	Now   func() time.Time
	Nonce func() string
	// Life is how long a new plan works. Zero is PlanLife. The end is part of the hash, so the life
	// of a plan that exists does not change.
	Life time.Duration
}

func (c PlanOptions) now() time.Time {
	return nowOf(c.Now)
}

func nowOf(now func() time.Time) time.Time {
	if now != nil {
		return now()
	}
	return time.Now()
}

func (c PlanOptions) nonce() string {
	if c.Nonce != nil {
		return c.Nonce()
	}
	return rand.Text()
}

func (c PlanOptions) life() (time.Duration, error) {
	if c.Life == 0 {
		return PlanLife, nil
	}
	if c.Life < time.Second {
		return 0, Refuse(InvalidInput, "set the life of a plan", "a plan cannot live for "+c.Life.String()+"; the shortest life is one second", "give a time such as 30m or 8h")
	}
	return c.Life, nil
}

// NewPlan returns the draft p with its times, its nonce, its payload and its hash. It refuses text that is not
// valid UTF-8, because JSON replaces the wrong bytes: the text that is written would not be the text
// that was given, and the hash of a saved plan would not fit. It cannot see such bytes in the
// payload, so Changes must hold every text that the write sends.
func NewPlan(c PlanOptions, p Plan, payload any) (*Plan, error) {
	if where := p.notUTF8(); where != "" {
		r := Refuse(InvalidInput, "make a plan ("+p.Action+")", "the text of "+where+" is not valid UTF-8", "convert the text to UTF-8")
		r.Service = p.Service
		return nil, r
	}
	life, err := c.life()
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("encode the payload of a plan: %w", err)
	}
	p.Payload = raw
	p.Created = c.now().UTC().Truncate(time.Second)
	p.Expires = p.Created.Add(life).Truncate(time.Second)
	p.Nonce = c.nonce()
	if p.Hash, err = p.sum(); err != nil {
		return nil, err
	}
	return &p, nil
}

// notUTF8 names the first part of a plan whose text is not valid UTF-8.
func (p *Plan) notUTF8() string {
	bad := func(texts ...string) bool {
		return slices.ContainsFunc(texts, func(s string) bool { return !utf8.ValidString(s) })
	}
	switch {
	case bad(p.Service, p.Action):
		return "the action"
	case bad(p.Account.ID, p.Account.Name, p.Account.Kind, p.Account.Site):
		return "the account"
	case bad(p.Target):
		return "the target"
	case bad(p.Warnings...):
		return "a warning"
	}
	for _, c := range p.Changes {
		if bad(c.Field, c.From, c.To) {
			return "the field " + strings.ToValidUTF8(c.Field, "?")
		}
	}
	for k, v := range p.Basis {
		if bad(k, v) {
			return "the basis"
		}
	}
	return ""
}

func (p Plan) sum() (string, error) {
	p.Hash = ""
	raw, err := json.Marshal(p)
	if err != nil {
		return "", fmt.Errorf("encode a plan: %w", err)
	}
	h := sha256.Sum256(raw)
	return hex.EncodeToString(h[:]), nil
}

func (p *Plan) tried() string { return fmt.Sprintf("apply the plan %s (%s)", short(p.Hash), p.Action) }

func short(hash string) string { return hash[:min(12, len(hash))] }

// Verify checks the hash and the age of a plan.
func (p *Plan) Verify(now time.Time) error {
	sum, err := p.sum()
	if err != nil || sum != p.Hash {
		return Refuse(PlanUnusable, p.tried(), "the content of the plan does not match its hash, so it is not the plan that was shown", "make a new plan")
	}
	if now.After(p.Expires) {
		return Refuse(PlanUnusable, p.tried(), "the plan is too old; it was valid until "+p.Expires.Format(time.RFC3339), "make a new plan")
	}
	return nil
}

// Text returns the plan for a person, with the whole text of every change. Every value goes through
// [Line], and each line that belongs to a value starts with a sign, so a value cannot look like a line
// of the plan itself.
func (p *Plan) Text() string {
	var b strings.Builder
	line := func(name, value string) { fmt.Fprintf(&b, "  %-12s %s\n", name+":", value) }
	fmt.Fprintf(&b, "plan: %s %s (nothing is written yet)\n", Line(p.Service), Line(p.Action))
	line("as", Line(p.Account.String()))
	line("target", Line(p.Target))
	for _, c := range p.Changes {
		if strings.Contains(c.From+c.To, "\n") || len(c.From)+len(c.To) > 80 {
			line("change", Line(c.Field))
			block(&b, "-", c.From)
			block(&b, "+", c.To)
			continue
		}
		line("change", Line(c.Field)+": "+quoted(c.From)+" -> "+quoted(c.To))
	}
	for _, w := range p.Warnings {
		line("warning", Line(w))
	}
	line("valid until", p.Expires.UTC().Format(time.RFC3339))
	line("hash", Line(p.Hash))
	return b.String()
}

func block(b *strings.Builder, sign, text string) {
	if text == "" {
		return
	}
	for line := range strings.SplitSeq(text, "\n") {
		fmt.Fprintf(b, "    %s %s\n", sign, Line(line))
	}
}

func quoted(s string) string {
	if s == "" {
		return "(empty)"
	}
	return `"` + strings.ReplaceAll(Line(s), `"`, `\"`) + `"`
}

// difference names the keys whose values differ, with both values.
func difference(seen, now map[string]string) string {
	keys := map[string]bool{}
	for k := range seen {
		keys[k] = true
	}
	for k := range now {
		keys[k] = true
	}
	var out []string
	for _, k := range slices.Sorted(maps.Keys(keys)) {
		if seen[k] != now[k] {
			out = append(out, fmt.Sprintf("%s was %s and is %s", k, quoted(seen[k]), quoted(now[k])))
		}
	}
	return strings.Join(out, "; ")
}
