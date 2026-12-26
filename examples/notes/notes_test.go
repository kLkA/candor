package notes_test

import (
	"bytes"
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/klka/candor"
	"github.com/klka/candor/cli"
	"github.com/klka/candor/clitest"
	"github.com/klka/candor/examples/notes"
	"github.com/klka/candor/httpapi"
)

func env() cli.Env {
	return cli.Env{Getenv: func(k string) string { return map[string]string{"NOTES_URL": "https://example.com"}[k] },
		Plans:   candor.PlanOptions{Now: func() time.Time { return time.Date(2030, 1, 2, 12, 0, 0, 0, time.UTC) }, Nonce: func() string { return "demo" }},
		Confirm: candor.ConfirmFunc(func(context.Context, *candor.Plan) (candor.Answer, error) { return candor.Answer{Yes: true}, nil })}
}

func TestDocs(t *testing.T) {
	for _, f := range []string{"../../README.md", "../../docs/refusals.md", "../../docs/writes.md"} {
		clitest.Doc(t, f, notes.Program, env())
	}
}

func TestPicture(t *testing.T) {
	e := env()
	e.Confirm = nil // a person at a terminal
	clitest.Picture(t, "../../docs/demo.svg", notes.Program, e,
		`notes --demo plan set 1 "buy bread"`, "notes --demo apply $PLAN", "notes --demo get 7")
}

func TestCommandLine(t *testing.T) {
	for _, c := range []struct {
		args []string
		exit int
	}{
		{[]string{"--demo", "check"}, 0},
		{[]string{"get", "1", "--demo", "--json"}, 0},
		{[]string{"--demo", "get", "--", "-1"}, candor.NotVisibleOrNotFound.Exit()},
		{[]string{"--demo", "get"}, 2},
		{[]string{"--demo", "get", "1", "2"}, 2},
		{[]string{"--demo", "nothing"}, 2},
		{[]string{"--demo", "plan"}, 0},
		{[]string{"--demo=nobody", "check"}, 2},
		{[]string{"--bad", "check"}, 2},
		{[]string{"--demo=reader", "plan", "set", "1", "x"}, 0},
		{[]string{"--demo=expired", "check"}, candor.TokenExpired.Exit()},
		{[]string{"--demo=busy", "check"}, candor.RateLimited.Exit()},
		{[]string{"check"}, candor.TokenMissing.Exit()},
		{[]string{"--help"}, 0},
	} {
		var out, errOut bytes.Buffer
		e := env()
		e.Out, e.Err = &out, &errOut
		if got := notes.Program.Run(t.Context(), append([]string{"--state-dir", t.TempDir()}, c.args...), e); got != c.exit {
			t.Errorf("%v: exit %d, want %d\n%s%s", c.args, got, c.exit, &out, &errOut)
		}
		if (c.exit == 0) != (errOut.Len() == 0) || (c.exit != 0 && out.Len() != 0) {
			t.Errorf("%v: a refusal goes to stderr and a result to stdout", c.args)
		}
	}
}

// Everybody can compute a valid hash, so a plan can show one text and hold another one.
func TestAPlanThatShowsAnotherText(t *testing.T) {
	c, err := notes.New(notes.Config{URL: "http://localhost", Token: candor.StaticToken("demo-token-full"), HTTP: &http.Client{Transport: httpapi.Handler{Handler: notes.Fake()}}, Confirm: env().Confirm})
	if err != nil {
		t.Fatal(err)
	}
	p, err := c.PlanSet(t.Context(), "1", "buy bread")
	if err != nil {
		t.Fatal(err)
	}
	forged, err := candor.NewPlan(candor.PlanOptions{}, *p, map[string]string{"ID": "1", "Text": "sell everything"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Apply(t.Context(), forged); candor.CodeOf(err) != candor.PlanUnusable {
		t.Error(err)
	}
	if n, err := c.Apply(t.Context(), p); err != nil || n.Body != "buy bread" {
		t.Error(n, err)
	}
}

func TestHelp(t *testing.T) { clitest.Help(t, notes.Program) }

func TestVariables(t *testing.T) {
	clitest.Variables(t, "../..", "../../docs/command.md", notes.Program)
}

func TestUseCases(t *testing.T) { clitest.Doc(t, "../../docs/use-cases.md", notes.Program, env()) }

// The Go code of the documents is code that runs.
func TestCodeOfTheDocuments(t *testing.T) {
	clitest.Code(t, "../../docs/new-service.md", "notes.go", "program.go")
	clitest.Code(t, "../../docs/use-cases.md", "service_test.go", "policy_test.go")
}
