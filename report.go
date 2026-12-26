package candor

import (
	"fmt"
	"slices"
	"strings"
)

// Can says if an account can do something.
type Can string

const (
	CanYes     Can = "yes"
	CanPartly  Can = "partly"  // for some objects; Note says which
	CanNo      Can = "no"      // Missing names what is missing
	CanUnknown Can = "unknown" // the service does not tell; Note says why
)

// Account is the identity behind a token.
type Account struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Kind is for example "user" or "bot".
	Kind string `json:"kind,omitempty"`
	// Site is the workspace or the site.
	Site string `json:"site"`
}

func (a Account) String() string {
	s := fmt.Sprintf("%s (%s)", a.Name, a.ID)
	if a.Kind != "" {
		s = fmt.Sprintf("%s (%s %s)", a.Name, a.Kind, a.ID)
	}
	return s + " at " + a.Site
}

// Ability is one thing a tool does, and if the account can do it.
type Ability struct {
	Name    string   `json:"name"`
	Can     Can      `json:"can"`
	Missing []string `json:"missing,omitempty"`
	Note    string   `json:"note,omitempty"`
}

// Report answers "who am I and what works" before the work starts.
type Report struct {
	Service string  `json:"service"`
	Account Account `json:"account"`
	// Granted names the rights that the service told.
	Granted   []string  `json:"granted"`
	Abilities []Ability `json:"abilities"`
}

// Require returns a refusal when one of the named abilities is missing. An unknown or a partial
// ability passes, because only the real call can answer it.
func (r *Report) Require(names ...string) error {
	for _, name := range names {
		i := slices.IndexFunc(r.Abilities, func(a Ability) bool { return a.Name == name })
		if i < 0 {
			var known []string
			for _, a := range r.Abilities {
				known = append(known, a.Name)
			}
			return Refuse(InvalidInput, "check the ability "+name, "this tool has no such ability", "use one of: "+strings.Join(known, ", "))
		}
		if a := r.Abilities[i]; a.Can == CanNo {
			ref := Refuse(MissingPermission, "check the ability "+name, "the account "+r.Account.String()+" cannot do it", "ask for the missing right, then run the check again")
			ref.Service, ref.Missing, ref.Granted = r.Service, a.Missing, r.Granted
			return ref
		}
	}
	return nil
}

// Text returns the report for a person.
func (r *Report) Text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s: %s\n", Line(r.Service), Line(r.Account.String()))
	granted := strings.Join(r.Granted, ", ")
	if granted == "" {
		granted = "(the service named none)"
	}
	fmt.Fprintf(&b, "granted: %s\n\n", Line(granted))
	for _, a := range r.Abilities {
		line := fmt.Sprintf("  %-8s %-12s", a.Can, a.Name)
		if len(a.Missing) > 0 {
			line += " missing: " + strings.Join(a.Missing, ", ")
		}
		if a.Note != "" {
			line += " " + a.Note
		}
		b.WriteString(strings.TrimRight(Line(line), " ") + "\n")
	}
	return b.String()
}
