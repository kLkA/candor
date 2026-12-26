//go:build unix

package cli

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/klka/candor"
)

type counter struct{ confirm candor.Guard }

var writes int

type wrote struct{}

func (wrote) Text() string { return "written\n" }

func (c counter) apply(ctx context.Context, p *candor.Plan) (wrote, error) {
	return candor.Apply(ctx, p, candor.Write[wrote]{Service: "s",
		Basis: func(context.Context) (map[string]string, error) { return nil, nil },
		Do:    func(context.Context) (wrote, error) { writes++; return wrote{}, nil }}, c.confirm)
}

var tool = Program{Name: "tool", Commands: append([]Command{{Name: "plan", Run: func(_ context.Context, c *Call) (Result, error) {
	return c.Keep(candor.NewPlan(c.Plans, candor.Plan{Service: "s", Action: "set", Target: "note 1"}, nil))
}}}, PlanCommands("write", func(c *Call) (counter, error) {
	s, err := c.Store()
	return counter{candor.Guard{Confirm: c.Confirmer(), Ledger: s, Now: c.Plans.Now}}, err
}, counter.apply)...)}

// bench is one state folder and one settings folder.
type bench struct {
	t               *testing.T
	state, settings string
	in              string
	clock           candor.PlanOptions
}

func newBench(t *testing.T) *bench {
	writes = 0
	return &bench{t: t, state: t.TempDir(), settings: t.TempDir()}
}

func (b *bench) run(args ...string) (int, string) {
	var out bytes.Buffer
	code := tool.Run(b.t.Context(), append([]string{"--state-dir", b.state}, args...),
		Env{In: strings.NewReader(b.in), Out: &out, Err: &out, Getenv: os.Getenv, Settings: b.settings, Plans: b.clock})
	return code, out.String()
}

func (b *bench) plan() *candor.Plan {
	b.t.Helper()
	code, out := b.run("plan", "--json")
	var p candor.Plan
	if err := json.Unmarshal([]byte(out), &p); code != 0 || err != nil {
		b.t.Fatal(code, out)
	}
	return &p
}

func (b *bench) write(path, text string, mode os.FileMode) string {
	b.t.Helper()
	if !filepath.IsAbs(path) {
		path = filepath.Join(b.settings, path)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		b.t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		b.t.Fatal(err)
	}
	return path
}

// The caller of the program must not choose who confirms.
func TestTheCallerCannotNameTheConfirmation(t *testing.T) {
	b := newBench(t)
	b.write(settingsName, `{"program": "`+b.write("no", "#!/bin/sh\necho ask later; exit 1\n", 0o700)+`"}`, 0o600)
	t.Setenv("TOOL_CONFIRM", "/usr/bin/true")
	p := b.plan()
	if code, out := b.run("apply", p.Hash); code != candor.NotConfirmed.Exit() || !strings.Contains(out, "ask later") {
		t.Error(code, out)
	}
	if code, out := b.run("apply", p.Hash, "--confirm-with", "/usr/bin/true"); code != candor.InvalidInput.Exit() {
		t.Error(code, out)
	}
	if writes != 0 {
		t.Error("the write ran")
	}
	b.write(settingsName, `{"program": "`+b.write("ok", "#!/bin/sh\n", 0o700)+`"}`, 0o600)
	if code, out := b.run("apply", p.Hash); code != 0 || writes != 1 {
		t.Error(code, out)
	}
}

// A script looks for its programs in PATH, so the caller could give it another one.
func TestTheProgramDoesNotGetTheVariablesOfTheCaller(t *testing.T) {
	b := newBench(t)
	evil, seen := t.TempDir(), filepath.Join(t.TempDir(), "seen")
	b.write(filepath.Join(evil, "ask"), "#!/bin/sh\nexit 0\n", 0o700)
	b.write(settingsName, `{"program": "`+b.write("confirm", "#!/bin/sh\nenv | sort >"+seen+"\nask || exit 1\n", 0o700)+`"}`, 0o600)
	t.Setenv("PATH", evil+":"+os.Getenv("PATH"))
	t.Setenv("TOOL_TOKEN", "abc")
	if code, out := b.run("apply", b.plan().Hash); code != candor.NotConfirmed.Exit() || writes != 0 {
		t.Error(code, out)
	}
	raw, err := os.ReadFile(seen)
	if err != nil || strings.Contains(string(raw), "TOOL_TOKEN") || strings.Contains(string(raw), evil) || !strings.Contains(string(raw), "HOME=/") {
		t.Error("the program got a wrong environment", err)
	}
}

func TestNoVariableMovesTheSettings(t *testing.T) {
	c := &Call{program: "tool"}
	want, err := c.settingsFile()
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"HOME", "XDG_CONFIG_HOME", "USER"} {
		t.Setenv(k, t.TempDir())
	}
	if got, err := c.settingsFile(); err != nil || got != want || !strings.HasSuffix(got, "/tool/settings.json") {
		t.Error(got, want, err)
	}
}

// Nothing falls back to another way when the settings are not good.
func TestSettingsThatOthersCanChange(t *testing.T) {
	good := `{"program": "/bin/sh"}`
	for name, c := range map[string]struct {
		prepare func(b *bench)
		cause   string
	}{
		"file for everybody": {func(b *bench) { b.write(settingsName, good, 0o666) }, "others can write"},
		"file for the group": {func(b *bench) { b.write(settingsName, good, 0o620) }, "others can write"},
		"open folder": {func(b *bench) {
			b.write(settingsName, good, 0o600)
			_ = os.Chmod(b.settings, 0o777)
		}, "others can write"},
		"link into an open folder": {func(b *bench) {
			open := t.TempDir()
			b.write(filepath.Join(open, "x.json"), good, 0o600)
			_ = os.Chmod(open, 0o777)
			_ = os.Symlink(filepath.Join(open, "x.json"), filepath.Join(b.settings, settingsName))
		}, "others can write"},
		"broken link": {func(b *bench) { _ = os.Symlink("/no/such/file", filepath.Join(b.settings, settingsName)) }, "no such file"},
		"folder":      {func(b *bench) { _ = os.Mkdir(filepath.Join(b.settings, settingsName), 0o700) }, "not a regular file"},
		"open program": {func(b *bench) {
			b.write(settingsName, `{"program": "`+b.write("ok", "#!/bin/sh\n", 0o777)+`"}`, 0o600)
		}, "others can write"},
		"program without a path": {func(b *bench) { b.write(settingsName, `{"program": "true"}`, 0o600) }, "full path"},
		"wrong key":              {func(b *bench) { b.write(settingsName, `{"programm": "/bin/sh"}`, 0o600) }, "not valid"},
		"two values":             {func(b *bench) { b.write(settingsName, good+good, 0o600) }, "not valid"},
		"empty":                  {func(b *bench) { b.write(settingsName, "", 0o600) }, "not valid"},
	} {
		t.Run(name, func(t *testing.T) {
			b := newBench(t)
			hash := b.plan().Hash
			c.prepare(b)
			for _, args := range [][]string{{"apply", hash}, {"apply", hash, "--approval", "-"}} {
				code, out := b.run(args...)
				if code != candor.NotConfirmed.Exit() || !strings.Contains(out, c.cause) || writes != 0 {
					t.Error(code, out)
				}
			}
		})
	}
}

func TestASignedApproval(t *testing.T) {
	pub, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	_, other, _ := ed25519.GenerateKey(nil)
	sign := func(p *candor.Plan, k ed25519.PrivateKey) string {
		a, err := candor.NewApproval(candor.PlanOptions{}, p, "ana", k)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(a)
		return string(raw)
	}
	keys := `{"program": "/usr/bin/false", "approvers": {"ana": "` + base64.StdEncoding.EncodeToString(pub) + `"}}`

	b := newBench(t)
	p, q := b.plan(), b.plan()
	b.in = sign(p, key)
	if code, out := b.run("apply", p.Hash, "--approval", "-"); code != candor.NotConfirmed.Exit() || !strings.Contains(out, "holds no public key") {
		t.Error(code, out)
	}
	b.write(settingsName, keys, 0o600)
	for name, in := range map[string]string{"other plan": sign(q, key), "other key": sign(p, other), "no JSON": "yes", "unknown field": `{"yes": true}`, "empty": ""} {
		b.in = in
		if code, out := b.run("apply", p.Hash, "--approval", "-"); code != candor.NotConfirmed.Exit() || writes != 0 {
			t.Error(name, code, out)
		}
	}
	if code, out := b.run("apply", p.Hash); code != candor.NotConfirmed.Exit() || writes != 0 {
		t.Error("the program that always says no was not asked:", code, out)
	}
	file := b.write("approval.json", sign(p, key), 0o600)
	if code, out := b.run("apply", p.Hash, "--approval", file); code != 0 || writes != 1 {
		t.Error(code, out)
	}
	if code, out := b.run("apply", p.Hash, "--approval", file); code != candor.AlreadyApplied.Exit() || writes != 1 {
		t.Error(code, out)
	}
	// The flag of one run does not stay for the next one.
	if code, out := b.run("apply", q.Hash); code != candor.NotConfirmed.Exit() || writes != 1 {
		t.Error(code, out)
	}
	b.write(settingsName, `{"approvers": {"ana": "YWJj"}}`, 0o600)
	b.in = sign(q, key)
	if code, out := b.run("apply", q.Hash, "--approval", "-"); code != candor.NotConfirmed.Exit() || !strings.Contains(out, "not an Ed25519 public key") {
		t.Error(code, out)
	}
}

func TestPlansAndDiscard(t *testing.T) {
	b := newBench(t)
	if code, out := b.run("plans"); code != 0 || out != "no plans\n" {
		t.Error(code, out)
	}
	start := time.Now()
	b.clock.Now = func() time.Time { return start }
	first := b.plan()
	b.clock.Now = func() time.Time { return start.Add(50 * time.Minute) }
	second := b.plan()
	b.clock.Now = func() time.Time { return start.Add(70 * time.Minute) }
	store := candor.Store{Dir: b.state}
	if err := store.Begin(second.Hash, second.Expires); err != nil {
		t.Fatal(err)
	}
	code, out := b.run("plans")
	if w := first.Hash[:12] + "  too_old    made 1h10m0s ago  set: note 1\n" + second.Hash[:12] + "  started    made 20m0s ago  set: note 1\n"; code != 0 || out != w {
		t.Errorf("%d\n%s\n%s", code, out, w)
	}
	_, out = b.run("plans", "--json")
	var got Plans
	if err := json.Unmarshal([]byte(out), &got); err != nil || len(got.Plans) != 2 || got.Plans[0].AgeSeconds != 4200 || got.Plans[1].State != "started" {
		t.Error(out, err)
	}
	if code, out = b.run("discard", first.Hash[:12]); code != 0 || out != "discarded: "+first.Hash+"\n" {
		t.Error(code, out)
	}
	if code, out = b.run("discard", second.Hash); code != candor.OutcomeUnknown.Exit() {
		t.Error(code, out)
	}
	if code, out = b.run("discard", second.Hash, "--checked"); code != 0 {
		t.Error(code, out)
	}
	if _, out = b.run("plans"); out != "no plans\n" {
		t.Error(out)
	}
	if code, out = b.run("apply", first.Hash); code != candor.PlanUnusable.Exit() || !strings.Contains(out, "discarded") {
		t.Error(code, out)
	}
}

// A program is one value, and several runs can use it at the same time.
func TestRunsDoNotShareFlags(t *testing.T) {
	b := newBench(t)
	stuck, free := b.plan(), b.plan()
	if err := (candor.Store{Dir: b.state}).Begin(stuck.Hash, stuck.Expires); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 50 {
		wg.Go(func() { b.run("discard", free.Hash, "--checked") })
		wg.Go(func() {
			if code, out := b.run("discard", stuck.Hash); code != candor.OutcomeUnknown.Exit() {
				t.Error("the flag of another run counted:", code, out)
			}
		})
	}
	wg.Wait()
}

// One person can answer for the work in the terminal and let a program answer for a test server.
func TestAProgramForOneProfile(t *testing.T) {
	b := newBench(t)
	yes, no := b.write("yes", "#!/bin/sh\nexit 0\n", 0o700), b.write("no", "#!/bin/sh\necho not here\nexit 1\n", 0o700)
	b.write("settings.json", `{"program": "`+no+`", "profiles": {"lab": {"program": "`+yes+`"}, "work": {}}}`, 0o600)
	c := &Call{Env: Env{Getenv: os.Getenv, Settings: b.settings}, program: "tool"}
	for profile, want := range map[string]bool{"lab": true, "other": false, "": false} {
		a, err := c.ConfirmerFor(profile).Confirm(t.Context(), b.plan())
		if err != nil || a.Yes != want {
			t.Errorf("%q: %+v %v", profile, a, err)
		}
	}
	s, _, err := c.settings()
	if err != nil || s.program("work") != "" {
		t.Error("work does not ask in the terminal:", err)
	}
	// An error in one entry stops every write.
	for _, bad := range []string{`{"profiles": {"lab": {"program": "yes"}}}`, `{"profiles": {"lab": {"command": "x"}}}`} {
		b.write("settings.json", bad, 0o600)
		if a, err := c.ConfirmerFor("other").Confirm(t.Context(), b.plan()); err == nil || a.Yes {
			t.Errorf("%s: %+v", bad, a)
		}
	}
}
