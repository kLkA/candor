// Package describe has the types with which a tool describes itself to a host program. A host is a program that shows several tools to a
// person, such as an editor or a board. The document docs/host.md has the whole contract.
package describe

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/klka/candor"
)

// Contract is the version of the contract. A new minor version only adds fields. Whoever reads an unknown major version stops.
const Contract = "1.0"

// Known says if this package can work with a version.
func Known(contract string) bool {
	major, _, _ := strings.Cut(contract, ".")
	own, _, _ := strings.Cut(Contract, ".")
	return major == own
}

// Tool is what the command describe prints. Without --check it needs no request to a service and reads no secret.
type Tool struct {
	Contract string `json:"contract"`
	// Name is the name of the program, and Title the one for a person.
	Name    string `json:"name"`
	Title   string `json:"title"`
	Version string `json:"version"`
	Summary string `json:"summary"`
	Icon    *Icon  `json:"icon,omitempty"`
	// Kinds are the services that the tool works with.
	Kinds     []Kind    `json:"kinds"`
	Abilities []Ability `json:"abilities"`
	Dialogs   []Dialog  `json:"dialogs"`
	Profiles  []Profile `json:"profiles"`
}

// Kind is a service, or a kind of service, that a profile can belong to.
type Kind struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// Ability is something that the tool can do.
type Ability struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	// Writes says that it changes something in the service.
	Writes bool `json:"writes,omitempty"`
}

// NeedsProfile is the value of [Dialog].Needs for a dialog about one profile.
const NeedsProfile = "profile"

// Dialog is a dialog that the command dialog runs.
type Dialog struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	// Needs is empty or [NeedsProfile].
	Needs string `json:"needs,omitempty"`
}

// State is the result of the last check of a profile.
type State string

const (
	Connected   State = "connected"
	Rejected    State = "rejected"    // the service did not accept the secret
	Unreachable State = "unreachable" // there was no answer
	Unknown     State = "unknown"     // nobody has checked it yet, or the check failed in another way
)

// StateOf gives the state for the error of a check.
func StateOf(err error) State {
	if err == nil {
		return Connected
	}
	switch candor.CodeOf(err) {
	case candor.TokenMissing, candor.TokenExpired, candor.TokenRejected:
		return Rejected
	case candor.Network, candor.ServiceUnavailable:
		return Unreachable
	}
	return Unknown
}

// Source says where a profile comes from.
type Source string

const (
	// Saved is a profile that a dialog has made. A dialog can change it, and the command logout removes it.
	Saved Source = "saved"
	// Environment is a profile that comes from variables of the process. Only the person who sets them can change it.
	Environment Source = "environment"
)

// Profile is one login of the tool. It never holds the secret.
type Profile struct {
	Name string `json:"name"`
	Kind string `json:"kind,omitempty"`
	// Source is Saved when it is empty.
	Source  Source `json:"source,omitempty"`
	Address string `json:"address,omitempty"`
	Account string `json:"account,omitempty"`
	State   State  `json:"state"`
	// Problem is the cause when the state is not Connected.
	Problem string `json:"problem,omitempty"`
	// Checked is the time of the last check, or nil when there was none.
	Checked *time.Time `json:"checked,omitempty"`
	Default bool       `json:"default,omitempty"`
}

// Text returns the description for a person.
func (t *Tool) Text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s: %s\n", t.Title, t.Version, t.Summary)
	for _, d := range t.Dialogs {
		fmt.Fprintf(&b, "  dialog %s: %s\n", d.ID, d.Title)
	}
	for _, p := range t.Profiles {
		fmt.Fprintf(&b, "  profile %s: %s at %s, %s\n", p.Name, p.Kind, p.Address, p.State)
	}
	return candor.Clean(b.String())
}

var idForm = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

// ProfileName says if a text can be the name of a profile: small letters, digits, _ and -, and 31 characters at most.
func ProfileName(v string) bool { return len(v) <= 31 && idForm.MatchString(v) }

// maxLine is the largest number of characters of a title, and maxText the one of a longer text.
const (
	maxLine = 200
	maxText = 1000
)

// Check says what is wrong with a description. The test of a tool calls it, and so does a host.
func (t *Tool) Check() error {
	c := checker{}
	if !Known(t.Contract) {
		c.add("contract", "%q is not a version that this program knows", t.Contract)
	}
	c.id("name", t.Name)
	c.line("title", t.Title, maxLine)
	c.line("version", t.Version, maxLine)
	c.line("summary", t.Summary, maxText)
	if t.Icon != nil {
		if err := t.Icon.Check(); err != nil {
			c.add("icon", "%s", err)
		}
	}
	kinds := map[string]bool{}
	for i, k := range t.Kinds {
		at := fmt.Sprintf("kinds[%d]", i)
		c.id(at+".id", k.ID)
		c.line(at+".title", k.Title, maxLine)
		c.once(at+".id", kinds, k.ID)
	}
	seen := map[string]bool{}
	for i, a := range t.Abilities {
		at := fmt.Sprintf("abilities[%d]", i)
		c.id(at+".id", a.ID)
		c.line(at+".title", a.Title, maxLine)
		c.once(at+".id", seen, a.ID)
	}
	seen = map[string]bool{}
	for i, d := range t.Dialogs {
		at := fmt.Sprintf("dialogs[%d]", i)
		c.id(at+".id", d.ID)
		c.line(at+".title", d.Title, maxLine)
		c.once(at+".id", seen, d.ID)
		if d.Needs != "" && d.Needs != NeedsProfile {
			c.add(at+".needs", "%q is unknown", d.Needs)
		}
	}
	seen = map[string]bool{}
	standard := 0
	for i, p := range t.Profiles {
		at := fmt.Sprintf("profiles[%d]", i)
		if !ProfileName(p.Name) {
			c.add(at+".name", "%q must have small letters, digits, _ and -, and 31 characters at most", p.Name)
		}
		c.once(at+".name", seen, p.Name)
		if p.Kind != "" && !kinds[p.Kind] {
			c.add(at+".kind", "%q is not one of the kinds", p.Kind)
		}
		if p.Source != "" && p.Source != Saved && p.Source != Environment {
			c.add(at+".source", "%q is unknown", p.Source)
		}
		if u, err := url.Parse(p.Address); err != nil || u.User != nil || u.RawQuery != "" {
			c.add(at+".address", "it is no address, or it can hold a secret")
		}
		switch p.State {
		case Connected, Rejected, Unreachable, Unknown:
		default:
			c.add(at+".state", "%q is unknown", p.State)
		}
		if p.Default {
			standard++
		}
	}
	if standard > 1 {
		c.add("profiles", "%d of them are the default one", standard)
	}
	if len(c) > 0 {
		return candor.Refuse(candor.InvalidInput, "read the description of a tool", strings.Join(c, "; "), "correct the tool, or update it")
	}
	return nil
}

type checker []string

func (c *checker) add(at, format string, args ...any) {
	*c = append(*c, at+": "+fmt.Sprintf(format, args...))
}

func (c *checker) id(at, v string) {
	if !idForm.MatchString(v) {
		c.add(at, "%q must have small letters, digits, _ and -", v)
	}
}

func (c *checker) once(at string, seen map[string]bool, v string) {
	if seen[v] {
		c.add(at, "%q is there twice", v)
	}
	seen[v] = true
}

func (c *checker) line(at, v string, limit int) {
	switch {
	case v == "":
		c.add(at, "it is empty")
	case len([]rune(v)) > limit:
		c.add(at, "it has more than %d characters", limit)
	case candor.Line(v) != v:
		c.add(at, "it has a new line or a character that nobody can see")
	}
}
