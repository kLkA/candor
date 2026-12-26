// Package cli turns a client library into a command line program. A command calls the library and
// returns its result; this package reads the flags, prints the result as text or JSON, prints a
// refusal, and picks the exit status.
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/klka/candor"
	"github.com/klka/candor/httpapi"
	"github.com/klka/candor/internal/cmdline"
	"github.com/klka/candor/internal/completion"
	"github.com/klka/candor/internal/version"
)

// Result is what a command returns. The JSON output is the value itself.
type Result interface{ Text() string }

// Return turns the two results of a library call into the results of a command.
func Return[R Result](r R, err error) (Result, error) {
	if err != nil {
		return nil, err
	}
	return r, nil
}

// Command is one command of a program. Its name can have two words, such as "plan send".
type Command struct {
	Name string
	// Args describes the positional arguments, such as "<channel> <ts>".
	Args string
	Help string
	// Example holds the arguments of an example, and each line is one example. The help writes the program and the
	// command before it. A command that needs no argument is its own example.
	Example string
	// MinArgs and MaxArgs limit the number of positional arguments.
	MinArgs, MaxArgs int
	Flags            func(*flag.FlagSet)
	// Waits says that the command waits for a person. Then --timeout does not end the command, and it is the limit of each check of a
	// dialog instead.
	Waits bool
	Run   func(ctx context.Context, c *Call) (Result, error)
}

// Program is a set of commands. Each program also has the flag --version and the commands version and
// completion. A command of the program with one of these names wins.
type Program struct {
	Name  string
	About string
	// Version is the release that the source belongs to, such as "0.0.1". Empty takes the version of the module from the
	// build, and a build from a checkout has none.
	Version  string
	Commands []Command
	// Variables names the variables that the commands read, for the help. Every program also has _TOKEN,
	// _TOKEN_COMMAND, _STATE_DIR and _PLAN_LIFE after its own name.
	Variables []Variable
	// Demos names the accounts of the built-in fake service. The first one is the default.
	Demos []string
}

// Variable is a variable of the environment.
type Variable struct{ Name, Help string }

func (p Program) commands() []Command {
	out := slices.Clone(p.Commands)
	for _, own := range []Command{
		{Name: "version", Help: "print the version, the commit and the system",
			Run: func(context.Context, *Call) (Result, error) { return version.Read(p.Name, p.Version), nil }},
		{Name: "completion", Args: strings.Join(completion.Shells, " | "), Help: "print the script that completes commands and flags in a shell; its first lines say how to load it",
			Example: "bash", MinArgs: 1, MaxArgs: 1, Run: p.completion},
	} {
		if !slices.ContainsFunc(p.Commands, func(c Command) bool { return c.Name == own.Name }) {
			out = append(out, own)
		}
	}
	return out
}

func (p Program) completion(_ context.Context, c *Call) (Result, error) {
	g := &globals{demo: demoFlag{known: p.Demos}}
	root := flagSet(p.Name, g)
	root.Bool("version", false, "print the version")
	var commands []completion.Command
	for _, cmd := range p.commands() {
		fs := flagSet(cmd.Name, g)
		if cmd.Flags != nil {
			cmd.Flags(fs)
		}
		x := completion.Command{Name: cmd.Name, Help: cmd.Help, Flags: completion.Flags(fs, nil), File: strings.Contains(cmd.Args, "<file>")}
		if cmd.Name == "completion" {
			x.Words = completion.Shells
		}
		commands = append(commands, x)
	}
	script, err := completion.Script(c.Args[0], p.Name, completion.Flags(root, nil), commands)
	if err != nil {
		return nil, candor.Refuse(candor.InvalidInput, "read the command line", err.Error(), "see "+p.Name+" completion --help")
	}
	return plainText(script), nil
}

// variables returns every variable of the program.
func (p Program) variables() []Variable {
	return append(slices.Clone(p.Variables),
		Variable{variable(p.Name, "TOKEN_COMMAND"), "command that prints the token, for example of a keychain"},
		Variable{variable(p.Name, "TOKEN"), "the token itself"},
		Variable{variable(p.Name, "STATE_DIR"), "the same as --state-dir"},
		Variable{variable(p.Name, "PLAN_LIFE"), "the same as --plan-life"})
}

// Env is what a program takes from outside.
type Env struct {
	In       io.Reader
	Out, Err io.Writer
	Getenv   func(string) string
	// Confirm replaces the settings file and the question in the terminal.
	Confirm candor.Confirmer
	// Settings is the folder of settings.json. Empty is /etc/<program> when the file is there, else
	// ~/.config/<program>. Only the code of a program can set it, so that a caller cannot choose who
	// confirms.
	Settings string
	Plans    candor.PlanOptions
}

// OSEnv is the environment of the process.
func OSEnv() Env {
	return Env{In: os.Stdin, Out: os.Stdout, Err: os.Stderr, Getenv: os.Getenv}
}

// Call is one run of a command.
type Call struct {
	Env
	Args []string
	// Demo is the account of the fake service, or "" for the real one.
	Demo string

	program  string
	stateDir string
	approval string
	timeout  time.Duration
	flags    *flag.FlagSet
	trace    func(httpapi.Trace)
}

type globals struct {
	json, help bool
	trace      bool
	demo       demoFlag
	timeout    time.Duration
	stateDir   string
	planLife   time.Duration
}

func (g *globals) bind(fs *flag.FlagSet) {
	fs.BoolVar(&g.json, "json", g.json, "print JSON")
	fs.BoolVar(&g.trace, "trace", g.trace, "print each request to the service")
	fs.BoolVar(&g.help, "help", g.help, "print the help")
	fs.BoolVar(&g.help, "h", g.help, "print the help")
	fs.Var(&g.demo, "demo", "use the built-in fake service")
	fs.DurationVar(&g.timeout, "timeout", g.timeout, "limit for the calls to the service")
	fs.StringVar(&g.stateDir, "state-dir", g.stateDir, "folder for the plans")
	fs.DurationVar(&g.planLife, "plan-life", g.planLife, "how long a new plan works")
}

type demoFlag struct {
	known []string
	value string
}

func (d *demoFlag) String() string   { return d.value }
func (d *demoFlag) IsBoolFlag() bool { return true }
func (d *demoFlag) Set(v string) error {
	if v == "true" && len(d.known) > 0 {
		v = d.known[0]
	}
	for _, k := range d.known {
		if k == v {
			d.value = v
			return nil
		}
	}
	return fmt.Errorf("the demo accounts are: %s", strings.Join(d.known, ", "))
}

// internal is the code in the JSON of an error that is not a refusal. Its exit status is 1.
const internal candor.Code = "internal"

// Run runs one command and returns the exit status.
func (p Program) Run(ctx context.Context, args []string, env Env) int {
	g := globals{timeout: 2 * time.Minute, demo: demoFlag{known: p.Demos}}
	res, err := p.run(ctx, args, env, &g)
	if err == nil {
		if _, plain := res.(plainText); g.json && !plain {
			err = writeJSON(env.Out, res)
		} else {
			if text := res.Text(); text != "" {
				_, err = io.WriteString(env.Out, text)
			}
		}
		if err == nil {
			return 0
		}
	}
	r, ok := candor.AsRefusal(err)
	if !ok {
		if g.json {
			_ = writeJSON(env.Err, candor.Refuse(internal, "run "+p.Name, err.Error(), "read the cause; the error is on this computer or in the program, and it is not an answer of the service"))
		} else {
			fmt.Fprintf(env.Err, "%s: %s\n", p.Name, candor.Clean(err.Error()))
		}
		return 1
	}
	if g.json {
		_ = writeJSON(env.Err, r)
	} else {
		fmt.Fprint(env.Err, r.Text())
	}
	return r.Code.Exit()
}

func (p Program) run(ctx context.Context, args []string, env Env, g *globals) (Result, error) {
	about := p.Name // the program or the command whose help explains a wrong command line
	usage := func(cause string) error {
		return candor.Refuse(candor.InvalidInput, "read the command line", cause, "see "+about+" --help")
	}
	fs := flagSet(p.Name, g)
	showVersion := fs.Bool("version", false, "print the version")
	if err := fs.Parse(args); err != nil {
		return nil, usage(err.Error())
	}
	if *showVersion {
		return version.Read(p.Name, p.Version), nil
	}
	rest := fs.Args()
	if len(rest) > 0 && rest[0] == "help" {
		g.help = true
		var err error
		if rest, err = cmdline.Parse(flagSet("help", g), rest[1:]); err != nil {
			return nil, usage(err.Error())
		}
	}
	if len(rest) == 0 {
		return p.help(), nil
	}
	name := rest[0]
	cmd, ok := p.find(name)
	rest = rest[1:]
	if group := p.group(name); !ok && len(group) > 0 {
		about = p.Name + " " + name
		fs := flagSet(name, g)
		if err := fs.Parse(rest); err != nil {
			return nil, usage(err.Error())
		}
		if rest = fs.Args(); len(rest) == 0 {
			return p.groupHelp(name, group), nil
		}
		name += " " + rest[0]
		cmd, ok = p.find(name)
		rest = rest[1:]
	}
	if !ok {
		return nil, usage(fmt.Sprintf("there is no command %q", name))
	}
	about = p.Name + " " + name
	fs = flagSet(name, g)
	if cmd.Flags != nil {
		cmd.Flags(fs)
	}
	pos, err := cmdline.Parse(fs, rest)
	if err != nil {
		return nil, usage(err.Error())
	}
	if g.help {
		return p.commandHelp(cmd), nil
	}
	if len(pos) < cmd.MinArgs || len(pos) > cmd.MaxArgs {
		return nil, usage(strings.TrimSpace(fmt.Sprintf("the form of the command is: %s %s %s", p.Name, cmd.Name, cmd.Args)))
	}
	if v := env.Getenv(variable(p.Name, "PLAN_LIFE")); g.planLife == 0 && v != "" {
		if g.planLife, err = time.ParseDuration(v); err != nil {
			return nil, usage(variable(p.Name, "PLAN_LIFE") + " is not a time such as 30m or 8h")
		}
	}
	if g.planLife != 0 {
		env.Plans.Life = g.planLife
	}
	if !cmd.Waits {
		var cancel context.CancelFunc
		ctx, cancel = candor.WithLimit(ctx, g.timeout)
		defer cancel()
	}
	return cmd.Run(ctx, &Call{Env: env, Args: pos, Demo: g.demo.value, program: p.Name, stateDir: g.stateDir, timeout: g.timeout, flags: fs, trace: g.tracer(env.Err)})
}

func (p Program) find(name string) (Command, bool) {
	for _, c := range p.commands() {
		if c.Name == name {
			return c, true
		}
	}
	return Command{}, false
}

func flagSet(name string, g *globals) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	g.bind(fs)
	return fs
}

func writeJSON(w io.Writer, v any) error {
	e := json.NewEncoder(w)
	e.SetEscapeHTML(false)
	e.SetIndent("", "  ")
	return e.Encode(v)
}

// variable returns the name of a variable of a program: my-tool reads MY_TOOL_TOKEN.
func variable(program, name string) string {
	return strings.ToUpper(strings.ReplaceAll(program, "-", "_")) + "_" + name
}

// tracer returns the function that prints a trace, or nil without --trace.
func (g *globals) tracer(w io.Writer) func(httpapi.Trace) {
	if !g.trace {
		return nil
	}
	var mu sync.Mutex
	return func(t httpapi.Trace) {
		mu.Lock()
		defer mu.Unlock()
		if g.json {
			_ = json.NewEncoder(w).Encode(map[string]httpapi.Trace{"trace": t})
			return
		}
		fmt.Fprintf(w, "trace: %s\n", t)
	}
}

// Trace returns the function for the field Trace of [httpapi.Config]: it prints each request on the error
// output. It is nil when the flag --trace is not there.
func (c *Call) Trace() func(httpapi.Trace) { return c.trace }

func (c *Call) env(name string) string { return c.Getenv(variable(c.program, name)) }

// Token returns the source of the token: the variable <PROGRAM>_TOKEN, or the shell command in
// <PROGRAM>_TOKEN_COMMAND. A hyphen in the name of the program is an underscore in the variable.
func (c *Call) Token() candor.TokenSource {
	name := variable(c.program, "TOKEN")
	if v := c.env("TOKEN"); v != "" {
		return candor.StaticToken(v)
	}
	if v := c.env("TOKEN_COMMAND"); v != "" {
		return candor.CommandToken("sh", "-c", v)
	}
	return func(context.Context) (candor.Secret, error) {
		return candor.Secret{}, candor.Refuse(candor.TokenMissing, "get the token", "neither "+name+" nor "+name+"_COMMAND is set",
			"set "+name+"_COMMAND to a command that prints the token, or set "+name)
	}
}

// Store returns the folder of the plans: --state-dir, <PROGRAM>_STATE_DIR, or a folder for this
// program under the state folder of the user, which is XDG_STATE_HOME or ~/.local/state. There a demo
// has its own folder.
func (c *Call) Store() (candor.Store, error) {
	dir := c.stateDir
	if dir == "" {
		dir = c.env("STATE_DIR")
	}
	if dir == "" {
		root := c.Getenv("XDG_STATE_HOME")
		if root == "" {
			home := c.Getenv("HOME")
			if home == "" {
				return candor.Store{}, errors.New("no folder for the plans: set --state-dir")
			}
			root = filepath.Join(home, ".local", "state")
		}
		dir = filepath.Join(root, c.program)
		if c.Demo != "" {
			dir = filepath.Join(dir, "demo")
		}
	}
	return candor.Store{Dir: dir}, nil
}

// Keep saves a plan for a later apply.
func (c *Call) Keep(p *candor.Plan, err error) (Result, error) {
	if err != nil {
		return nil, err
	}
	s, err := c.Store()
	if err != nil {
		return nil, err
	}
	if err := s.Save(p); err != nil {
		return nil, err
	}
	return p, nil
}

// ReadText returns text, or the content of file when file is set. The file "-" is standard input.
func (c *Call) ReadText(text, file string) (string, error) {
	if file == "" {
		return text, nil
	}
	if text != "" {
		return "", candor.Refuse(candor.InvalidInput, "read the text", "both a text and a file were given", "give one of them")
	}
	var raw []byte
	var err error
	if file == "-" {
		raw, err = io.ReadAll(c.In)
	} else {
		raw, err = os.ReadFile(file)
	}
	if err != nil {
		return "", candor.Refuse(candor.InvalidInput, "read the text from "+file, "the file cannot be read", "check the path").Because(err)
	}
	return strings.TrimRight(string(raw), "\n"), nil
}
