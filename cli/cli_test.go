package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/klka/candor"
	"github.com/klka/candor/cli"
	"github.com/klka/candor/httpapi"
	"github.com/klka/candor/internal/completion/completiontest"
)

func TestPlanLife(t *testing.T) {
	p := cli.Program{Name: "tool", Commands: []cli.Command{{Name: "plan", Run: func(_ context.Context, c *cli.Call) (cli.Result, error) {
		return cli.Return(candor.NewPlan(c.Plans, candor.Plan{Action: "set"}, nil))
	}}}}
	for name, c := range map[string]struct {
		args []string
		env  string
		life time.Duration
		exit int
	}{
		"default":         {life: time.Hour},
		"flag":            {args: []string{"--plan-life", "8h"}, life: 8 * time.Hour},
		"variable":        {env: "30m", life: 30 * time.Minute},
		"flag wins":       {args: []string{"--plan-life", "2h"}, env: "30m", life: 2 * time.Hour},
		"negative":        {args: []string{"--plan-life", "-1h"}, exit: 2},
		"not a time":      {args: []string{"--plan-life", "soon"}, exit: 2},
		"wrong variable":  {env: "soon", exit: 2},
		"without a unit":  {env: "30", exit: 2},
		"shorter than 1s": {env: "1ms", exit: 2},
	} {
		t.Run(name, func(t *testing.T) {
			var out, errOut bytes.Buffer
			getenv := func(k string) string { return map[string]string{"TOOL_PLAN_LIFE": c.env}[k] }
			code := p.Run(t.Context(), append([]string{"plan", "--json"}, c.args...), cli.Env{Out: &out, Err: &errOut, Getenv: getenv})
			if code != c.exit {
				t.Fatalf("exit %d, want %d: %s", code, c.exit, errOut.String())
			}
			if code != 0 {
				return
			}
			var got candor.Plan
			if err := json.Unmarshal(out.Bytes(), &got); err != nil || got.Expires.Sub(got.Created) != c.life {
				t.Errorf("life %s, want %s (%v)", got.Expires.Sub(got.Created), c.life, err)
			}
		})
	}
}

type done struct{}

func (done) Text() string { return "done\n" }

// The limit is for the calls to the service. A person can take longer.
func TestTimeoutDoesNotCountTheQuestion(t *testing.T) {
	wait := func(ctx context.Context, d time.Duration) error {
		select {
		case <-ctx.Done():
			return candor.Refuse(candor.Network, "call", ctx.Err().Error(), "wait").Because(ctx.Err())
		case <-time.After(d):
			return nil
		}
	}
	for name, c := range map[string]struct {
		before, answer, after time.Duration // the read before the question takes this time, and so on
		exit                  int
	}{
		"slow answer":       {time.Second, 50 * time.Minute, time.Second, 0},
		"slow read":         {3 * time.Minute, 0, 0, candor.Network.Exit()},
		"slow write":        {0, 10 * time.Minute, 3 * time.Minute, candor.Network.Exit()},
		"both parts count":  {90 * time.Second, 10 * time.Minute, 90 * time.Second, candor.Network.Exit()},
		"answer after 1h":   {0, 2 * time.Hour, 0, candor.PlanUnusable.Exit()},
		"just in the limit": {50 * time.Second, 10 * time.Minute, 50 * time.Second, 0},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				p := cli.Program{Name: "tool", Commands: []cli.Command{{Name: "apply", Run: func(ctx context.Context, call *cli.Call) (cli.Result, error) {
					plan, err := candor.NewPlan(call.Plans, candor.Plan{Action: "set"}, nil)
					if err != nil {
						return nil, err
					}
					if err := wait(ctx, c.before); err != nil {
						return nil, err
					}
					// A library can put its own context around the one of the command.
					ctx, cancel := context.WithCancel(ctx)
					defer cancel()
					return cli.Return(candor.Apply(ctx, plan, candor.Write[done]{
						Basis: func(context.Context) (map[string]string, error) { return nil, nil },
						Do:    func(ctx context.Context) (done, error) { return done{}, wait(ctx, c.after) },
					}, candor.Guard{Confirm: call.Confirmer(), Ledger: &candor.MemoryLedger{}}))
				}}}}
				var out, errOut bytes.Buffer
				ask := candor.ConfirmFunc(func(ctx context.Context, _ *candor.Plan) (candor.Answer, error) {
					return candor.Answer{Yes: true}, wait(ctx, c.answer)
				})
				if code := p.Run(t.Context(), []string{"apply"}, cli.Env{Out: &out, Err: &errOut, Getenv: func(string) string { return "" }, Confirm: ask}); code != c.exit {
					t.Errorf("exit %d, want %d: %s", code, c.exit, errOut.String())
				}
			})
		})
	}
}

type fullDisk struct{}

func (fullDisk) Write([]byte) (int, error) { return 0, errors.New("no space left") }

func TestAnErrorWithoutACodeIsJSONToo(t *testing.T) {
	p := cli.Program{Name: "tool", Commands: []cli.Command{
		{Name: "fail", Run: func(context.Context, *cli.Call) (cli.Result, error) { return nil, errors.New("no space left") }},
		{Name: "work", Run: func(context.Context, *cli.Call) (cli.Result, error) { return done{}, nil }},
	}}
	for _, name := range []string{"fail", "work"} {
		var errOut bytes.Buffer
		env := cli.Env{Out: fullDisk{}, Err: &errOut, Getenv: func(string) string { return "" }}
		if code := p.Run(t.Context(), []string{name}, env); code != 1 || errOut.String() != "tool: no space left\n" {
			t.Errorf("%s: exit %d: %s", name, code, &errOut)
		}
		errOut.Reset()
		code := p.Run(t.Context(), []string{name, "--json"}, env)
		var r candor.Refusal
		if err := json.Unmarshal(errOut.Bytes(), &r); err != nil || code != 1 || r.Code != "internal" || r.Cause != "no space left" || r.Tried == "" || r.Next == "" || r.Retry == "" {
			t.Errorf("%s: exit %d, %v: %s", name, code, err, &errOut)
		}
	}
}

// A shell cannot set a variable with a hyphen in its name.
func TestVariablesOfANameWithAHyphen(t *testing.T) {
	settings := t.TempDir()
	seen := filepath.Join(t.TempDir(), "seen")
	script := filepath.Join(t.TempDir(), "confirm")
	if err := os.WriteFile(script, []byte("#!/bin/sh\necho \"[$MY_TOOL_TOKEN]\" >"+seen+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(settings, "settings.json"), []byte(`{"program": "`+script+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MY_TOOL_TOKEN", "abc")
	t.Setenv("MY_TOOL_PLAN_LIFE", "2h")
	t.Setenv("MY_TOOL_STATE_DIR", "/plans")
	p := cli.Program{Name: "my-tool", Commands: []cli.Command{{Name: "try", Run: func(ctx context.Context, c *cli.Call) (cli.Result, error) {
		if s, err := c.Token()(ctx); err != nil || s.Reveal() != "abc" {
			t.Error("the token:", err)
		}
		if s, err := c.Store(); err != nil || s.Dir != "/plans" {
			t.Error("the folder:", s.Dir, err)
		}
		if c.Plans.Life != 2*time.Hour {
			t.Error("the life of a plan:", c.Plans.Life)
		}
		if a, err := c.Confirmer().Confirm(ctx, &candor.Plan{Payload: json.RawMessage("{}")}); err != nil || !a.Yes {
			t.Error("the confirmation:", a, err)
		}
		return done{}, nil
	}}}}
	var errOut bytes.Buffer
	if code := p.Run(t.Context(), []string{"try"}, cli.Env{Out: &errOut, Err: &errOut, Getenv: os.Getenv, Settings: settings}); code != 0 {
		t.Error(code, errOut.String())
	}
	if raw, err := os.ReadFile(seen); err != nil || strings.TrimSpace(string(raw)) != "[]" {
		t.Errorf("the program saw the token: %q %v", raw, err)
	}
}

func TestTraceGoesToTheErrorOutput(t *testing.T) {
	p := cli.Program{Name: "tool", Commands: []cli.Command{{Name: "get", Run: func(_ context.Context, c *cli.Call) (cli.Result, error) {
		if trace := c.Trace(); trace != nil {
			trace(httpapi.Trace{Method: "GET", Path: "/a", Status: 429, Retry: candor.RetryAfterWait, RetryAfterSeconds: 3})
		}
		return done{}, nil
	}}}}
	for args, want := range map[string]string{
		"get":                "",
		"get --trace":        "trace: GET /a 429 0s retry=after_wait wait=3s\n",
		"get --trace --json": `{"trace":{"method":"GET","path":"/a","status":429,"took_ms":0,"retry":"after_wait","retry_after_seconds":3}}` + "\n",
	} {
		var out, errOut bytes.Buffer
		p.Run(t.Context(), strings.Fields(args), cli.Env{Out: &out, Err: &errOut, Getenv: func(string) string { return "" }})
		if errOut.String() != want || strings.Contains(out.String(), "trace") {
			t.Errorf("%s: %q, want %q", args, errOut.String(), want)
		}
	}
}

// run runs the program without a configuration, a token and a service.
func run(t *testing.T, p cli.Program, args ...string) (code int, out, errOut string) {
	t.Helper()
	var o, e bytes.Buffer
	code = p.Run(t.Context(), args, cli.Env{Out: &o, Err: &e, Getenv: func(string) string { return "" }})
	return code, o.String(), e.String()
}

func TestVersion(t *testing.T) {
	p := cli.Program{Name: "tool", Commands: []cli.Command{{Name: "get", Run: func(context.Context, *cli.Call) (cli.Result, error) { return done{}, nil }}}}
	for _, args := range [][]string{{"--version"}, {"version"}} {
		code, out, errOut := run(t, p, args...)
		if code != 0 || errOut != "" || !strings.HasPrefix(out, "tool ") || !strings.Contains(out, ", "+runtime.Version()+", ") || strings.Count(out, "\n") != 1 {
			t.Errorf("%v: exit %d, %q, %q", args, code, out, errOut)
		}
	}
	for _, args := range [][]string{{"version", "--json"}, {"--json", "--version"}} {
		var got map[string]any
		code, out, errOut := run(t, p, args...)
		if err := json.Unmarshal([]byte(out), &got); err != nil || code != 0 || errOut != "" || got["go"] != runtime.Version() || got["version"] == nil {
			t.Errorf("%v: exit %d, %q, %q, %v", args, code, out, errOut, err)
		}
	}
	p.Version = "1.2.3"
	for _, args := range [][]string{{"version"}, {"--version"}} {
		if _, out, _ := run(t, p, args...); !strings.HasPrefix(out, "tool v1.2.3, ") {
			t.Errorf("%v: %q", args, out)
		}
	}
	if code, out, _ := run(t, p, "version", "now"); code != 2 || out != "" {
		t.Errorf("version now: exit %d, %q", code, out)
	}
	p.Commands[0].Name = "version"
	if _, out, _ := run(t, p, "version"); out != "done\n" {
		t.Errorf("the command of the program does not win: %q", out)
	}
}

func helpProgram() cli.Program {
	work := func(context.Context, *cli.Call) (cli.Result, error) { return done{}, nil }
	return cli.Program{Name: "tool", About: "a test", Commands: []cli.Command{
		{Name: "get", Args: "<id>", Help: "read a thing", Example: "7\n7 --hours 48", MinArgs: 1, MaxArgs: 1, Run: work,
			Flags: func(fs *flag.FlagSet) {
				fs.Float64("hours", 24, "age of the thing")
				fs.Bool("all", false, "read everything")
			}},
		{Name: "check", Help: "what works", Run: work},
		{Name: "plan set", Args: "<id>", Help: "plan a set", MinArgs: 1, MaxArgs: 1, Run: work},
		{Name: "plan drop", Args: "<id>", Help: "plan a drop", MinArgs: 1, MaxArgs: 1, Run: work},
	}}
}

func TestHelpOfOneCommand(t *testing.T) {
	want := `usage: tool get <id> [flags]

read a thing

flags:
  --all          read everything
  --hours float  age of the thing (default 24)

examples:
  tool get 7
  tool get 7 --hours 48

tool --help names the flags of every command, such as --json.
`
	for _, args := range []string{"get --help", "get -h", "help get", "--help get", "get 1 2 3 --help", "help get --json"} {
		if code, out, errOut := run(t, helpProgram(), strings.Fields(args)...); code != 0 || out != want || errOut != "" {
			t.Errorf("%s: exit %d, %q\n%s", args, code, errOut, out)
		}
	}
	if _, out, _ := run(t, helpProgram(), "check", "--help"); !strings.Contains(out, "usage: tool check\n") || !strings.Contains(out, "example:\n  tool check\n") || strings.Contains(out, "\nflags:") {
		t.Error(out)
	}
}

func TestHelpOfAGroup(t *testing.T) {
	for _, args := range []string{"plan", "plan --help", "help plan", "plan --json"} {
		code, out, errOut := run(t, helpProgram(), strings.Fields(args)...)
		if code != 0 || errOut != "" || !strings.Contains(out, "plan set <id>") || !strings.Contains(out, "plan drop <id>") || strings.Contains(out, "get") {
			t.Errorf("%s: exit %d, %q\n%s", args, code, errOut, out)
		}
	}
	for _, args := range []string{"plan --help set", "help plan set", "plan set --help"} {
		if code, out, _ := run(t, helpProgram(), strings.Fields(args)...); code != 0 || !strings.HasPrefix(out, "usage: tool plan set <id>\n") {
			t.Errorf("%s: exit %d\n%s", args, code, out)
		}
	}
	if code, out, _ := run(t, helpProgram(), "plan", "--json", "set", "1"); code != 0 || out != "{}\n" {
		t.Errorf("a flag inside the name of a command: exit %d, %q", code, out)
	}
}

func TestHelpOfTheProgram(t *testing.T) {
	for _, args := range []string{"", "--help", "-h", "help", "help --help"} {
		code, out, errOut := run(t, helpProgram(), strings.Fields(args)...)
		if code != 0 || errOut != "" || !strings.HasPrefix(out, "tool: a test\n") || !strings.Contains(out, "tool <command> --help") {
			t.Errorf("%q: exit %d, %q\n%s", args, code, errOut, out)
		}
	}
}

func TestAWrongCommandNamesItsHelp(t *testing.T) {
	for args, next := range map[string]string{
		"nothing":        "see tool --help",
		"nothing --help": "see tool --help",
		"help nothing":   "see tool --help",
		"plan nothing":   "see tool plan --help",
		"get":            "see tool get --help",
		"get 1 --fast":   "see tool get --help",
	} {
		if code, out, errOut := run(t, helpProgram(), strings.Fields(args)...); code != 2 || out != "" || !strings.Contains(errOut, "next:    "+next+"\n") {
			t.Errorf("%s: exit %d, %q\n%s", args, code, out, errOut)
		}
	}
}

func TestCompletion(t *testing.T) {
	p := helpProgram()
	p.Demos = []string{"full"}
	p.Commands = append(p.Commands, cli.Command{Name: "attach", Args: "<id> <file>", Help: "attach a file"})
	for _, shell := range []string{"bash", "zsh", "fish"} {
		t.Run(shell, func(t *testing.T) {
			code, script, errOut := run(t, p, "completion", shell)
			if code != 0 || errOut != "" {
				t.Fatalf("exit %d: %s", code, errOut)
			}
			for line, want := range map[string]string{
				"tool ":               "attach check completion get help plan version",
				"tool pl":             "plan",
				"tool plan ":          "drop set",
				"tool get --":         "--all --demo --help --hours --json --plan-life --state-dir --timeout --trace",
				"tool --ver":          "--version",
				"tool --json get --a": "--all",
				"tool completion ":    "bash fish zsh",
			} {
				if got := completiontest.Words(t, shell, script, strings.Split(line, " ")...); strings.Join(got, " ") != want {
					t.Errorf("%q: %q, want %q", line, got, want)
				}
			}
		})
	}
	for args, code := range map[string]int{"completion": 2, "completion tcsh": 2, "completion bash zsh": 2, "completion --help": 0} {
		if got, _, errOut := run(t, p, strings.Fields(args)...); got != code || (code == 2) == (errOut == "") {
			t.Errorf("%s: exit %d, want %d: %s", args, got, code, errOut)
		}
	}
}
