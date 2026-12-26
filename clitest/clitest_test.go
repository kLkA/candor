package clitest

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"flag"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/klka/candor/cli"
	"github.com/klka/candor/examples/notes"
)

func TestTheFormOfACommand(t *testing.T) {
	env := cli.Env{Out: io.Discard, Err: io.Discard, Getenv: func(string) string { return "" }}
	for text, bad := range map[string]int{
		"```sh\nnotes get 1 --json   # a comment\nnotes plan set 1 'a # b' > plan.json\nother --what\n```": 0,
		"```sh\nnotes --confirm-with x apply 1\n```":                                                       1,
		"```sh\nnotes read 1\nnotes get 1 --fast\n```":                                                     2,
		"```console\n$ notes read 1\n```\nnotes read 1\n```go\nnotes read\n```":                            0,
		"```sh\nnotes get 'a\n```":                                                                         1,
	} {
		if got := wrongForms(text, notes.Program, env); len(got) != bad {
			t.Errorf("%q: %q", text, got)
		}
	}
}

func TestDocWritesTheRealOutput(t *testing.T) {
	file := filepath.Join(t.TempDir(), "a.md")
	if err := os.WriteFile(file, []byte("<!-- run: notes --demo get 1 -->\n```\nold\n```\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("UPDATE_DOCS", "1")
	Doc(t, file, notes.Program, cli.Env{Getenv: func(string) string { return "" }})
	raw, err := os.ReadFile(file)
	if w := "<!-- run: notes --demo get 1 -->\n```console\n$ notes --demo get 1\nnote 1, revision 1: buy milk\n```\n"; err != nil || string(raw) != w {
		t.Errorf("%s %v", raw, err)
	}
}

func TestVariablesOfTheCode(t *testing.T) {
	dir := t.TempDir()
	for name, text := range map[string]string{
		"a.go":      "package a\nvar _ = os.Getenv(\"PAGER\")\nvar _ = c.env(\"MY_TOOL_SITE\")\nvar _ = \"about MY_TOOL_TEXT and more\"",
		"a_test.go": "package a\nvar _ = os.Getenv(\"ONLY_A_TEST\")",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	got, err := variables(dir, "my-tool")
	if err != nil || len(got) != 2 || got["PAGER"] == "" || got["MY_TOOL_SITE"] == "" {
		t.Error(got, err)
	}
}

func TestHelpFindsAWrongExample(t *testing.T) {
	work := func(context.Context, *cli.Call) (cli.Result, error) { return nil, errors.New("this must not run") }
	flags := func(fs *flag.FlagSet) { fs.Bool("all", false, "everything") }
	for name, c := range map[string]struct {
		command cli.Command
		bad     int
	}{
		"good":               {cli.Command{Name: "get", MinArgs: 1, MaxArgs: 1, Example: "7\n'a b' --all", Flags: flags}, 0},
		"needs no example":   {cli.Command{Name: "check"}, 0},
		"no example":         {cli.Command{Name: "get", MinArgs: 1, MaxArgs: 1}, 1},
		"too many arguments": {cli.Command{Name: "get", MinArgs: 1, MaxArgs: 1, Example: "7 8"}, 1},
		"unknown flag":       {cli.Command{Name: "get", MinArgs: 1, MaxArgs: 1, Example: "7 --all"}, 1},
		"open quote":         {cli.Command{Name: "get", MinArgs: 1, MaxArgs: 1, Example: "'7"}, 1},
		"flag without text":  {cli.Command{Name: "get", Flags: func(fs *flag.FlagSet) { fs.Bool("all", false, "") }}, 1},
	} {
		c.command.Run = work
		if got := wrongHelp(cli.Program{Name: "tool", Commands: []cli.Command{c.command}}); len(got) != c.bad {
			t.Errorf("%s: %q", name, got)
		}
	}
}

func TestPicture(t *testing.T) {
	file := filepath.Join(t.TempDir(), "a.svg")
	t.Setenv("UPDATE_DOCS", "1")
	lines := []string{`notes --demo plan set 1 "a < b"`, "notes --demo apply $PLAN", "notes --demo get 7"}
	env := cli.Env{Getenv: func(string) string { return "" }}
	Picture(t, file, notes.Program, env, lines...)
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var texts []string
	d := xml.NewDecoder(bytes.NewReader(raw))
	for {
		token, err := d.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if e, ok := token.(xml.StartElement); ok && e.Name.Local == "text" {
			var text string
			if err := d.DecodeElement(&text, &e); err != nil {
				t.Fatal(err)
			}
			texts = append(texts, text)
		}
	}
	all := strings.Join(texts, "\n")
	for _, want := range []string{`$ notes --demo plan set 1 "a < b"`, `-> "a < b"`, "$ notes --demo apply ", "Apply this plan? Type yes: yes\n", "note 1, revision 2: a < b", "refused: not_visible_or_not_found"} {
		if !strings.Contains(all, want) {
			t.Errorf("no %q in\n%s", want, all)
		}
	}
	for _, l := range texts {
		if len([]rune(l)) > columns {
			t.Errorf("%d letters: %s", len([]rune(l)), l)
		}
	}
}

func TestWrap(t *testing.T) {
	word := strings.Repeat("x", columns+5)
	for text, want := range map[string][]string{
		"short":                       {"short"},
		"":                            {""},
		strings.Repeat("a ", columns): {strings.TrimSpace(strings.Repeat("a ", columns/2)), "    " + strings.TrimSpace(strings.Repeat("a ", (columns-4)/2)), "    a a"},
		word:                          {word[:columns], "    xxxxx"},
	} {
		if got := wrap(text); !slices.Equal(got, want) {
			t.Errorf("%q\ngot  %q\nwant %q", text, got, want)
		}
	}
}
