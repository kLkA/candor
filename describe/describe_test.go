package describe_test

import (
	"strings"
	"testing"

	"github.com/klka/candor"
	"github.com/klka/candor/describe"
)

const good = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" role="img"><title>notes</title><g><path d="M3 2h10"/></g></svg>`

func TestIcon(t *testing.T) {
	for _, ok := range []string{good, strings.Replace(good, "16 16", "24 24", 1)} {
		if err := describe.SVG(ok).Check(); err != nil {
			t.Error(err)
		}
	}
	for name, change := range map[string][2]string{
		"script":        {"<g>", "<script>alert(1)</script><g>"},
		"other element": {"<g>", `<image x="1"/><g>`},
		"use":           {"<g>", `<use x="1"/><g>`},
		"foreign":       {"<g>", "<foreignObject/><g>"},
		"animation":     {"<g>", "<animate/><g>"},
		"style":         {"<g>", "<style>a{}</style><g>"},
		"event":         {"<g>", `<g onclick="x">`},
		"style rule":    {"<g>", `<g style="fill:red">`},
		"link":          {"<g>", `<g href="x">`},
		"other space":   {"<g>", `<g xmlns:x="http://a.example" x:href="y">`},
		"address":       {`d="M3 2h10"`, `d="url(#a)"`},
		"colour":        {"currentColor", "#ff0000"},
		"colour url":    {`fill="none"`, `fill="url(#a)"`},
		"box":           {"0 0 16 16", "0 0 32 32"},
		"no box":        {`viewBox="0 0 16 16"`, ""},
		"no space":      {`xmlns="http://www.w3.org/2000/svg"`, ""},
		"html space":    {"http://www.w3.org/2000/svg", "http://www.w3.org/1999/xhtml"},
		"comment":       {"<g>", "<!-- x --><g>"},
		"instruction":   {"<svg", "<?xml-stylesheet href='x'?><svg"},
		"document type": {"<svg", "<!DOCTYPE svg><svg"},
		"text":          {"<g>", "hello<g>"},
		"two roots":     {"</svg>", "</svg>" + good},
		"not closed":    {"</svg>", ""},
		"too large":     {"M3 2h10", strings.Repeat("M3 2h10", 700)},
	} {
		bad := strings.Replace(good, change[0], change[1], 1)
		if bad == good {
			t.Fatal(name, "changes nothing")
		}
		if err := describe.SVG(bad).Check(); err == nil {
			t.Errorf("%s: %s", name, bad)
		}
	}
	if (&describe.Icon{MimeType: "image/png", Text: good}).Check() == nil {
		t.Error("another type")
	}
}

func tool() *describe.Tool {
	return &describe.Tool{Contract: "1.7", Name: "notes", Title: "Notes", Version: "1.0.0", Summary: "Keeps notes.", Icon: describe.SVG(good),
		Kinds: []describe.Kind{{ID: "cloud", Title: "Cloud"}}, Abilities: []describe.Ability{{ID: "read", Title: "Read notes"}},
		Dialogs:  []describe.Dialog{{ID: "login", Title: "Add profile"}, {ID: "login-again", Title: "Reconnect", Needs: describe.NeedsProfile}},
		Profiles: []describe.Profile{{Name: "home", Kind: "cloud", Address: "https://a.example", State: describe.Connected, Default: true}}}
}

func TestCheck(t *testing.T) {
	if err := tool().Check(); err != nil {
		t.Fatal(err)
	}
	for want, change := range map[string]func(*describe.Tool){
		"contract":            func(x *describe.Tool) { x.Contract = "2.0" },
		"name":                func(x *describe.Tool) { x.Name = "My notes" },
		"title":               func(x *describe.Tool) { x.Title = "a\nb" },
		"summary":             func(x *describe.Tool) { x.Summary = "" },
		"icon":                func(x *describe.Tool) { x.Icon.Text = "x" },
		"kinds[1].id":         func(x *describe.Tool) { x.Kinds = append(x.Kinds, x.Kinds[0]) },
		"dialogs[0].needs":    func(x *describe.Tool) { x.Dialogs[0].Needs = "x" },
		"profiles[0].name":    func(x *describe.Tool) { x.Profiles[0].Name = strings.Repeat("a", 32) },
		"profiles[0].kind":    func(x *describe.Tool) { x.Profiles[0].Kind = "x" },
		"profiles[0].source":  func(x *describe.Tool) { x.Profiles[0].Source = "x" },
		"profiles[0].state":   func(x *describe.Tool) { x.Profiles[0].State = "" },
		"profiles[0].address": func(x *describe.Tool) { x.Profiles[0].Address = "https://me:pw@a.example" },
	} {
		x := tool()
		change(x)
		if err := x.Check(); err == nil || !strings.Contains(err.Error(), want+":") {
			t.Errorf("%s: %v", want, err)
		}
	}
}

func TestStateOf(t *testing.T) {
	for code, want := range map[candor.Code]describe.State{candor.TokenRejected: describe.Rejected, candor.TokenMissing: describe.Rejected,
		candor.Network: describe.Unreachable, candor.ServiceUnavailable: describe.Unreachable, candor.NoAccess: describe.Unknown} {
		if got := describe.StateOf(candor.Refuse(code, "x", "y", "z")); got != want {
			t.Errorf("%s: %s", code, got)
		}
	}
	if describe.StateOf(nil) != describe.Connected {
		t.Error("no error")
	}
}
