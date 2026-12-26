// Package clitest keeps the examples of a Markdown file true.
//
// A line such as
//
//	<!-- run: notes --demo check -->
//
// stands before a fenced block. Doc runs the command and compares the block with the real output.
// $PLAN in a command is the hash of the last plan. With UPDATE_DOCS=1 it writes the output into the
// file.
//
// A command in a block with the language sh does not run. Doc checks only that the program knows the
// command and its flags. Go code is checked by [Code].
package clitest

import (
	"bytes"
	"context"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/klka/candor"
	"github.com/klka/candor/cli"
)

var (
	block    = regexp.MustCompile("(?s)<!-- run: ([^\n]*?) -->\n```[a-z]*\n(.*?)```")
	goBlock  = regexp.MustCompile("(?s)```go\n(.*?)```")
	shell    = regexp.MustCompile("(?s)```sh\n(.*?)```")
	planHash = regexp.MustCompile(`"?hash"?: +"?([0-9a-f]{64})`)
)

// session runs commands with one state folder, like a person in one terminal.
type session struct {
	program cli.Program
	env     cli.Env
	state   string
	plan    string // the hash of the last plan
}

// run returns the command as it is shown, with its output and an exit status that is not 0.
func (s *session) run(line string) (string, error) {
	words, err := split(line)
	if err != nil || len(words) == 0 || words[0] != s.program.Name {
		return "", fmt.Errorf("a command must start with %s: %s", s.program.Name, line)
	}
	if s.plan == "" && strings.Contains(line, "$PLAN") {
		return "", fmt.Errorf("there is no plan before this command: %s", line)
	}
	for i := range words {
		words[i] = strings.ReplaceAll(words[i], "$PLAN", s.plan)
	}
	var b bytes.Buffer
	e := s.env
	e.Out, e.Err = &b, &b
	if e.Confirm == nil {
		e.Confirm = candor.ConfirmTerminal{Open: func() (io.ReadWriteCloser, error) { return &person{&b, strings.NewReader("yes\n")}, nil }}
	}
	shown := strings.ReplaceAll(line, "$PLAN", s.plan)
	code := s.program.Run(context.Background(), append([]string{"--state-dir", s.state}, words[1:]...), e)
	if h := planHash.FindStringSubmatch(b.String()); h != nil {
		s.plan = h[1]
	}
	text := fmt.Sprintf("$ %s\n%s", shown, b.String())
	if code != 0 {
		text += fmt.Sprintf("$ echo $?\n%d\n", code)
	}
	return text, nil
}

// person answers at a terminal, which shows the letters.
type person struct {
	screen *bytes.Buffer
	keys   *strings.Reader
}

func (p *person) Write(b []byte) (int, error) { return p.screen.Write(b) }

func (p *person) Read(b []byte) (int, error) {
	n, err := p.keys.Read(b)
	p.screen.Write(b[:n])
	return n, err
}

func (p *person) Close() error { return nil }

// Doc checks every marked block and every sh block of the file at path. Each file starts with an empty state
// folder. Without env.Confirm a person at a terminal types yes, and the block shows the question.
func Doc(t *testing.T, path string, p cli.Program, env cli.Env) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	s, count := session{program: p, env: env, state: t.TempDir()}, 0
	out := block.ReplaceAllStringFunc(string(raw), func(m string) string {
		count++
		line := block.FindStringSubmatch(m)[1]
		text, err := s.run(line)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		return fmt.Sprintf("<!-- run: %s -->\n```console\n%s```", line, text)
	})
	for _, bad := range wrongForms(string(raw), p, env) {
		t.Errorf("%s: %s", path, bad)
	}
	if count == 0 {
		t.Fatalf("%s has no marked command", path)
	}
	same(t, path, string(raw), out)
}

// same compares a file with what it must be, or writes it with UPDATE_DOCS=1.
func same(t *testing.T, path, have, want string) {
	t.Helper()
	if have == want {
		return
	}
	if os.Getenv("UPDATE_DOCS") == "1" {
		if err := os.WriteFile(path, []byte(want), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	t.Errorf("%s does not show the real output; run the tests with UPDATE_DOCS=1 and read the difference", path)
}

// Code checks that each go block of the file doc is a part of one of the files, which the compiler and the
// tests read. Spaces and new lines do not count.
func Code(t *testing.T, doc string, files ...string) {
	t.Helper()
	flat := func(s string) string { return strings.Join(strings.Fields(s), " ") }
	raw, err := os.ReadFile(doc)
	if err != nil {
		t.Fatal(err)
	}
	var code []string
	for _, f := range files {
		text, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		code = append(code, flat(string(text)))
	}
	blocks := goBlock.FindAllStringSubmatch(string(raw), -1)
	if len(blocks) == 0 {
		t.Fatalf("%s has no Go code", doc)
	}
	for _, b := range blocks {
		if !slices.ContainsFunc(code, func(c string) bool { return strings.Contains(c, flat(b[1])) }) {
			t.Errorf("%s: this code is in none of the files:\n%s", doc, b[1])
		}
	}
}

// Help checks the help of every command: it exits with 0, writes nothing to the error output and explains each
// flag, and its examples are commands that the program takes. No command runs.
func Help(t *testing.T, p cli.Program) {
	t.Helper()
	for _, bad := range wrongHelp(p) {
		t.Error(bad)
	}
}

func wrongHelp(p cli.Program) []string {
	var bad []string
	p.Commands = slices.Clone(p.Commands)
	for i := range p.Commands {
		p.Commands[i].Run = func(context.Context, *cli.Call) (cli.Result, error) { return nothing{}, nil }
	}
	run := func(args ...string) (int, string, string) {
		var out, errOut bytes.Buffer
		code := p.Run(context.Background(), args, cli.Env{Out: &out, Err: &errOut, Getenv: func(string) string { return "" }})
		return code, out.String(), errOut.String()
	}
	for _, c := range p.Commands {
		words := strings.Fields(c.Name)
		code, help, errOut := run(append(slices.Clone(words), "--help")...)
		if code != 0 || errOut != "" {
			bad = append(bad, fmt.Sprintf("%s --help: exit %d: %s", c.Name, code, errOut))
		}
		if c.Flags != nil {
			fs := flag.NewFlagSet(c.Name, flag.ContinueOnError)
			c.Flags(fs)
			fs.VisitAll(func(f *flag.Flag) {
				if f.Usage == "" || !strings.Contains(help, "\n  --"+f.Name+" ") {
					bad = append(bad, fmt.Sprintf("%s --help does not explain --%s", c.Name, f.Name))
				}
			})
		}
		if c.Example == "" && c.MinArgs > 0 {
			bad = append(bad, c.Name+" has no example")
			continue
		}
		for line := range strings.SplitSeq(c.Example, "\n") {
			args, err := split(line)
			if err != nil {
				bad = append(bad, fmt.Sprintf("the example %s %s: %v", c.Name, line, err))
			} else if code, _, errOut := run(append(slices.Clone(words), args...)...); code != 0 {
				bad = append(bad, fmt.Sprintf("the example %s %s: %s", c.Name, line, errOut))
			}
		}
	}
	return bad
}

type nothing struct{}

func (nothing) Text() string { return "" }

// Variables checks that the file doc and the help of the program name every variable of the
// environment that the code under the folder root reads. It looks for a literal name in a call of Getenv,
// LookupEnv or EnvToken, and for every other text that starts with the name of the program. It leaves out
// the tests.
func Variables(t *testing.T, root, doc string, p cli.Program) {
	t.Helper()
	text, err := os.ReadFile(doc)
	if err != nil {
		t.Fatal(err)
	}
	var help bytes.Buffer
	p.Run(context.Background(), []string{"--help"}, cli.Env{Out: &help, Err: &help, Getenv: func(string) string { return "" }})
	names, err := variables(root, p.Name)
	if err != nil || len(names) == 0 {
		t.Fatalf("no variable was found: %v", err)
	}
	prefix := variablePrefix(p.Name)
	for _, n := range regexp.MustCompile(`\b`+prefix+`[A-Z0-9_]+\b`).FindAllString(help.String(), -1) {
		names[n] = "the help"
	}
	for _, n := range slices.Sorted(maps.Keys(names)) {
		whole := regexp.MustCompile(`\b` + n + `\b`)
		if !whole.Match(text) {
			t.Errorf("%s does not name the variable %s of %s", doc, n, names[n])
		}
		if strings.HasPrefix(n, prefix) && !whole.Match(help.Bytes()) {
			t.Errorf("the help does not name the variable %s of %s", n, names[n])
		}
	}
}

func variablePrefix(program string) string {
	return strings.ToUpper(strings.ReplaceAll(program, "-", "_")) + "_"
}

// variables returns the names in the code, with the file of each one.
func variables(root, program string) (map[string]string, error) {
	own := regexp.MustCompile(`^` + variablePrefix(program) + `[A-Z0-9_]+$`)
	out := map[string]string{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			return err
		}
		literal := func(e ast.Expr) string {
			l, ok := e.(*ast.BasicLit)
			if !ok || l.Kind != token.STRING {
				return ""
			}
			s, _ := strconv.Unquote(l.Value)
			return s
		}
		ast.Inspect(file, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.BasicLit:
				if s := literal(n); own.MatchString(s) {
					out[s] = path
				}
			case *ast.CallExpr:
				f, ok := n.Fun.(*ast.SelectorExpr)
				if ok && len(n.Args) == 1 && slices.Contains([]string{"Getenv", "LookupEnv", "EnvToken"}, f.Sel.Name) && literal(n.Args[0]) != "" {
					out[literal(n.Args[0])] = path
				}
			}
			return true
		})
		return nil
	})
	return out, err
}

// wrongForms returns the commands of the sh blocks that the program does not know.
func wrongForms(text string, p cli.Program, env cli.Env) []string {
	var bad []string
	for _, b := range shell.FindAllStringSubmatch(text, -1) {
		for line := range strings.Lines(b[1]) {
			if line = strings.TrimSpace(line); !strings.HasPrefix(line, p.Name+" ") {
				continue
			}
			words, err := split(line)
			if err != nil {
				bad = append(bad, line+": "+err.Error())
				continue
			}
			if n := slices.IndexFunc(words, func(w string) bool { return w == "#" || w == ">" || w == "|" }); n >= 0 {
				words = words[:n]
			}
			var out bytes.Buffer
			e := env
			e.Out, e.Err = &out, &out
			// With --help the flags are read and nothing runs.
			if p.Run(context.Background(), append(words[1:], "--help"), e) != 0 {
				bad = append(bad, line+": "+out.String())
			}
		}
	}
	return bad
}

// split cuts a command line at spaces and keeps text in single or double quotes together.
func split(s string) ([]string, error) {
	var out []string
	var cur strings.Builder
	open, in := rune(0), false
	for _, r := range s {
		switch {
		case open != 0 && r == open:
			open = 0
		case open == 0 && (r == '\'' || r == '"'):
			open, in = r, true
		case open == 0 && r == ' ':
			if in {
				out = append(out, cur.String())
				cur.Reset()
				in = false
			}
		default:
			cur.WriteRune(r)
			in = true
		}
	}
	if open != 0 {
		return nil, fmt.Errorf("a quote is not closed")
	}
	if in {
		out = append(out, cur.String())
	}
	return out, nil
}
