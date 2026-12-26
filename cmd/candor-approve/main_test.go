//go:build unix

package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/klka/candor"
	"github.com/klka/candor/cli"
	"github.com/klka/candor/examples/notes"
)

var (
	yes = candor.ConfirmFunc(func(context.Context, *candor.Plan) (candor.Answer, error) { return candor.Answer{Yes: true}, nil })
	no  = candor.ConfirmFunc(func(context.Context, *candor.Plan) (candor.Answer, error) {
		return candor.Answer{Reason: "wrong text"}, nil
	})
)

// The commands of docs/writes.md run here as they stand there, in a new folder.
func TestTheSessionOfTheDocument(t *testing.T) {
	readme, err := os.ReadFile("../../docs/writes.md")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile("(?s)<!-- session -->\n```sh\n(.*?)```\n.*?```json\n(.*?)```").FindSubmatch(readme)
	if m == nil {
		t.Fatal("docs/writes.md has no session")
	}
	t.Chdir(t.TempDir())
	settings, state, hash, ran := t.TempDir(), t.TempDir(), "", 0
	for line := range strings.Lines(string(m[1])) {
		line, _, _ = strings.Cut(line, " #")
		line, file, _ := strings.Cut(strings.TrimSpace(line), " > ")
		line, text, quoted := strings.Cut(line, ` "`)
		words := strings.Fields(strings.ReplaceAll(line, "<hash>", hash))
		if quoted {
			text, rest, _ := strings.Cut(text, `"`)
			words = append(append(words, text), strings.Fields(rest)...)
		}
		var out bytes.Buffer
		switch words[0] {
		case "candor-approve":
			err = run(words[1:], strings.NewReader(""), &out, yes)
		case "notes":
			if code := notes.Program.Run(t.Context(), append([]string{"--state-dir", state}, words[1:]...), cli.Env{Out: &out, Err: &out, Getenv: os.Getenv, Settings: settings}); code != 0 {
				t.Fatalf("%s: exit %d: %s", line, code, &out)
			}
		default:
			t.Fatal("unknown program", words)
		}
		if err != nil {
			t.Fatalf("%s: %v", line, err)
		}
		ran++
		if file != "" {
			if err := os.WriteFile(strings.TrimSpace(file), out.Bytes(), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if strings.HasPrefix(line, "candor-approve new") {
			text := regexp.MustCompile(`"ana": "[^"]*"`).ReplaceAllString(string(m[2]), `"ana": "`+strings.TrimSpace(out.String())+`"`)
			if err := os.WriteFile(filepath.Join(settings, "settings.json"), []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		var p candor.Plan
		if json.Unmarshal(out.Bytes(), &p) == nil && p.Hash != "" {
			hash = p.Hash
		}
		if ran == 4 && !strings.Contains(out.String(), "buy bread") {
			t.Error("the last command did not write:", out.String())
		}
	}
	if ran != 4 {
		t.Errorf("%d commands ran, want 4", ran)
	}
}

func TestSignRefuses(t *testing.T) {
	dir := t.TempDir()
	keyFile := filepath.Join(dir, "a.key")
	do := func(ask candor.Confirmer, in string, args ...string) (string, error) {
		var out bytes.Buffer
		err := run(args, strings.NewReader(in), &out, ask)
		return out.String(), err
	}
	if _, err := do(yes, "", "new", keyFile); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(keyFile); fi.Mode().Perm() != 0o600 {
		t.Error(fi.Mode())
	}
	if _, err := do(yes, "", "new", keyFile); err == nil {
		t.Error("a key was written over")
	}
	p, err := candor.NewPlan(candor.PlanOptions{}, candor.Plan{Service: "s", Action: "set"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(p)
	good := string(raw)
	if out, err := do(yes, good, "sign", "-", "--key", keyFile, "--as", "ana"); err != nil || !strings.Contains(out, p.Hash) {
		t.Error(out, err)
	}
	for name, c := range map[string]struct {
		ask  candor.Confirmer
		in   string
		args []string
	}{
		"the person says no": {no, good, []string{"--key", keyFile, "--as", "ana"}},
		"changed plan":       {yes, strings.Replace(good, `"set"`, `"other"`, 1), []string{"--key", keyFile, "--as", "ana"}},
		"no plan":            {yes, "x", []string{"--key", keyFile, "--as", "ana"}},
		"no key":             {yes, good, []string{"--key", keyFile + "x", "--as", "ana"}},
		"no name":            {yes, good, []string{"--key", keyFile}},
		"unknown flag":       {yes, good, []string{"--yes"}},
	} {
		if out, err := do(c.ask, c.in, append([]string{"sign", "-"}, c.args...)...); err == nil || out != "" {
			t.Errorf("%s: %q %v", name, out, err)
		}
	}
	if out, err := do(yes, "", "--help"); err != nil || out != usage {
		t.Error(out, err)
	}
}

func TestHelp(t *testing.T) {
	t.Chdir(t.TempDir())
	for args, want := range map[string][]string{
		"":               {"candor-approve new", "candor-approve sign", "candor-approve version"},
		"--help":         {"candor-approve new", "candor-approve sign", "candor-approve version"},
		"help":           {"candor-approve new", "candor-approve sign", "candor-approve version"},
		"new --help":     {"usage: candor-approve new", "example:"},
		"new a.key -h":   {"usage: candor-approve new"},
		"help sign":      {"usage: candor-approve sign", "--key", "--as", "--for", "example:"},
		"sign --help":    {"usage: candor-approve sign"},
		"version --help": {"usage: candor-approve version", "--json"},
	} {
		var out bytes.Buffer
		if err := run(strings.Fields(args), strings.NewReader(""), &out, no); err != nil {
			t.Errorf("%s: %v", args, err)
		}
		for _, w := range want {
			if !strings.Contains(out.String(), w) {
				t.Errorf("%s: %q is not in the help:\n%s", args, w, &out)
			}
		}
	}
	if files, _ := os.ReadDir("."); len(files) != 0 {
		t.Error("the help was a file name:", files)
	}
}

func TestVersion(t *testing.T) {
	for _, args := range [][]string{{"--version"}, {"version"}, {"version", "--json"}} {
		var out bytes.Buffer
		if err := run(args, strings.NewReader(""), &out, no); err != nil {
			t.Errorf("%v: %v", args, err)
		}
		var got struct{ Go string }
		if len(args) == 2 {
			if err := json.Unmarshal(out.Bytes(), &got); err != nil || got.Go != runtime.Version() {
				t.Errorf("%v: %q, %v", args, out.String(), err)
			}
		} else if !strings.HasPrefix(out.String(), "candor-approve v"+candor.Version+", ") || !strings.Contains(out.String(), ", "+runtime.Version()+", ") {
			t.Errorf("%v: %q", args, out.String())
		}
	}
}

func TestExitStatus(t *testing.T) {
	dir := t.TempDir()
	keyFile := filepath.Join(dir, "a.key")
	for _, c := range []struct {
		args string
		exit int
	}{
		{"new " + keyFile, 0},
		{"new " + keyFile, 1}, // the file exists
		{"sign " + dir + "/none.json --key " + keyFile + " --as ana", 1},
		{"help nothing", 2},
		{"nothing", 2},
		{"--nothing", 2},
		{"new", 2},
		{"new a b", 2},
		{"new a --fast", 2},
		{"sign plan.json", 2},
		{"sign plan.json --as ana", 2},
		{"sign plan.json --key " + keyFile, 2},
		{"version now", 2},
	} {
		var out, errOut bytes.Buffer
		code := execute(strings.Fields(c.args), strings.NewReader(""), &out, &errOut, no)
		if code != c.exit || (code == 0) != (errOut.Len() == 0) || (code != 0) != (out.Len() == 0) {
			t.Errorf("%s: exit %d, want %d: %q %q", c.args, code, c.exit, &out, &errOut)
		}
	}
}

func TestJSONOfAKey(t *testing.T) {
	var out bytes.Buffer
	var got struct {
		PublicKey []byte `json:"public_key"`
	}
	err := run([]string{"new", filepath.Join(t.TempDir(), "a.key"), "--json"}, nil, &out, no)
	if err := errors.Join(err, json.Unmarshal(out.Bytes(), &got)); err != nil || len(got.PublicKey) != ed25519.PublicKeySize {
		t.Errorf("%v: %s", err, &out)
	}
}
