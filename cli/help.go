package cli

import (
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/klka/candor/internal/cmdline"
)

// plainText is the help or a script. It is text with --json too.
type plainText string

func (h plainText) Text() string { return string(h) }

// flagSet returns the flags of the command alone, without the ones of every command.
func (c Command) flagSet() *flag.FlagSet {
	fs := flag.NewFlagSet(c.Name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	if c.Flags != nil {
		c.Flags(fs)
	}
	return fs
}

// list returns the commands with their flags, as the help of the program and of a group shows them.
func list(b *strings.Builder, commands []Command) {
	for _, c := range commands {
		fmt.Fprintf(b, "  %s\n      %s\n", strings.TrimSpace(c.Name+" "+c.Args), c.Help)
		c.flagSet().VisitAll(func(f *flag.Flag) { fmt.Fprintf(b, "      --%s  %s\n", f.Name, f.Usage) })
	}
}

func (p Program) commandHelp(c Command) plainText {
	var b strings.Builder
	flags := cmdline.Flags(c.flagSet())
	usage := strings.TrimSpace(p.Name + " " + c.Name + " " + c.Args)
	if flags != "" {
		usage += " [flags]"
	}
	fmt.Fprintf(&b, "usage: %s\n\n%s\n", usage, c.Help)
	if flags != "" {
		b.WriteString("\nflags:\n" + flags)
	}
	if c.Example != "" || c.MinArgs == 0 {
		examples := strings.Split(c.Example, "\n")
		title := "example"
		if len(examples) > 1 {
			title = "examples"
		}
		fmt.Fprintf(&b, "\n%s:\n", title)
		for _, e := range examples {
			fmt.Fprintf(&b, "  %s\n", strings.TrimSpace(p.Name+" "+c.Name+" "+e))
		}
	}
	fmt.Fprintf(&b, "\n%s --help names the flags of every command, such as --json.\n", p.Name)
	return plainText(b.String())
}

// group returns the commands whose first word is name, such as "plan set" for "plan".
func (p Program) group(name string) []Command {
	var out []Command
	for _, c := range p.commands() {
		if strings.HasPrefix(c.Name, name+" ") {
			out = append(out, c)
		}
	}
	return out
}

func (p Program) groupHelp(name string, commands []Command) plainText {
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s: one of these commands\n\n", p.Name, name)
	list(&b, commands)
	fmt.Fprintf(&b, "\n%s <command> --help shows one command with an example.\n", p.Name)
	return plainText(b.String())
}

func (p Program) help() plainText {
	var b strings.Builder
	fmt.Fprintf(&b, "%s: %s\n\ncommands:\n", p.Name, p.About)
	list(&b, p.commands())
	fmt.Fprintf(&b, `
%s <command> --help shows one command with an example.

flags for every command:
  --json               print the result or the refusal as JSON
  --trace              print each request to the service on the error output, without values, texts and token
  --timeout D          limit for the calls to the service, without the wait for your answer (default 2m)
  --state-dir DIR      folder for the plans
  --plan-life D        how long a new plan works (default 1h)
`, p.Name)
	if len(p.Demos) > 0 {
		fmt.Fprintf(&b, "  --demo[=ACCOUNT]     use the built-in fake service, no account needed\n                       accounts: %s\n", strings.Join(p.Demos, ", "))
	}
	if _, ok := p.find("apply"); ok {
		fmt.Fprintf(&b, `
confirmation of a write:
  apply asks in the terminal. The file /etc/%[1]s/%[2]s, or else ~/.config/%[1]s/%[2]s, can
  name a program that answers, and the public keys for --approval. No flag and no variable changes that.
`, p.Name, settingsName)
	}
	b.WriteString("\nvariables:\n")
	for _, v := range p.variables() {
		fmt.Fprintf(&b, "  %-26s %s\n", v.Name, v.Help)
	}
	return plainText(b.String())
}
