// Command candor-approve is the side of the person who approves a plan of another computer or of
// another program. It makes a key, and it shows a plan and signs a yes for it.
//
// Keep the private key where the program that applies the plan cannot read it.
package main

import (
	"context"
	"crypto/ed25519"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/klka/candor"
	"github.com/klka/candor/internal/cmdline"
	"github.com/klka/candor/internal/version"
)

const usage = `candor-approve: approve a plan with a signature

  candor-approve new <key file> [--json]
      make a private key, and print its public key
  candor-approve sign <plan file, or -> --key <key file> --as <name> [--for 10m]
      show the plan, ask in the terminal, and print the signed approval
  candor-approve version [--json]
      print the version, the commit and the system

candor-approve <command> --help shows one command with an example. Exit status: 0 success, 1 failure or no approval,
2 wrong command line.
`

// command is one command. The text and the flags of run are the source of its help.
type command struct {
	args, text, example string
	min, max            int
	flags               func(*flag.FlagSet, *options)
	run                 func(streams, []string, *options) error
}

type options struct {
	key, name string
	life      time.Duration
	json      bool
}

type streams struct {
	in  io.Reader
	out io.Writer
	ask candor.Confirmer
}

var commands = map[string]command{
	"new": {args: "<key file>", min: 1, max: 1, example: "ana.key",
		text: "Make a private key in a new file, and print its public key. The public key goes into the settings file of the\nprogram that applies the plan.",
		flags: func(fs *flag.FlagSet, o *options) {
			fs.BoolVar(&o.json, "json", false, "print the public key as JSON")
		},
		run: func(s streams, args []string, o *options) error { return newKey(args[0], s.out, o.json) }},
	"sign": {args: "<plan file, or -> --key <key file> --as <name>", min: 1, max: 1, example: "plan.json --key ana.key --as ana --for 10m",
		text: "Show the plan, ask in the terminal, and print the signed approval. The plan is the output of a plan command with\n--json. The approval ends with the plan, or after the time of --for.",
		flags: func(fs *flag.FlagSet, o *options) {
			fs.StringVar(&o.key, "key", "", "`file` with the private key")
			fs.StringVar(&o.name, "as", "", "`name` of the person, as in the settings file")
			fs.DurationVar(&o.life, "for", 0, "how long the approval works; without it, until the plan ends")
			fs.Bool("json", true, "print JSON; an approval has no other form")
		},
		run: func(s streams, args []string, o *options) error { return sign(args[0], *o, s) }},
	"version": {text: "Print the version, the commit and the system.",
		flags: func(fs *flag.FlagSet, o *options) { fs.BoolVar(&o.json, "json", false, "print JSON") },
		run:   func(s streams, _ []string, o *options) error { return printVersion(s.out, o.json) }},
}

func main() {
	os.Exit(execute(os.Args[1:], os.Stdin, os.Stdout, os.Stderr, candor.ConfirmTerminal{}))
}

func execute(args []string, in io.Reader, out, errOut io.Writer, ask candor.Confirmer) int {
	err := run(args, in, out, ask)
	if err == nil {
		return 0
	}
	fmt.Fprintln(errOut, "candor-approve:", candor.Clean(err.Error()))
	var wrong usageError
	if errors.As(err, &wrong) {
		return 2
	}
	return 1
}

// usageError is a wrong command line. The help of the command says the right form.
type usageError struct{ cause, command string }

func (e usageError) Error() string { return e.cause + "; see " + e.command + " --help" }

func run(args []string, in io.Reader, out io.Writer, ask candor.Confirmer) error {
	help := len(args) == 0
	for len(args) > 0 && (args[0] == "help" || args[0] == "-h" || args[0] == "--help") {
		help, args = true, args[1:]
	}
	if len(args) == 0 {
		_, err := io.WriteString(out, usage)
		return err
	}
	name := strings.TrimPrefix(args[0], "--")
	c, ok := commands[name]
	if !ok || name != args[0] && name != "version" {
		return usageError{"there is no command " + args[0], "candor-approve"}
	}
	fs, o := flag.NewFlagSet(name, flag.ContinueOnError), &options{}
	fs.SetOutput(io.Discard)
	if c.flags != nil {
		c.flags(fs, o)
	}
	flags := cmdline.Flags(fs)
	fs.BoolVar(&help, "help", help, "")
	fs.BoolVar(&help, "h", help, "")
	pos, err := cmdline.Parse(fs, args[1:])
	if err != nil {
		return usageError{err.Error(), "candor-approve " + name}
	}
	if help {
		return c.help(name, flags, out)
	}
	if len(pos) < c.min || len(pos) > c.max {
		return usageError{"the form of the command is: " + strings.TrimSpace("candor-approve "+name+" "+c.args), "candor-approve " + name}
	}
	return c.run(streams{in, out, ask}, pos, o)
}

func (c command) help(name, flags string, out io.Writer) error {
	program := "candor-approve " + name
	text := fmt.Sprintf("usage: %s\n\n%s\n", strings.TrimSpace(program+" "+c.args), c.text)
	if flags != "" {
		text += "\nflags:\n" + flags
	}
	_, err := fmt.Fprintf(out, "%s\nexample:\n  %s\n", text, strings.TrimSpace(program+" "+c.example))
	return err
}

func printVersion(out io.Writer, asJSON bool) error {
	v := version.Read("candor-approve", candor.Version)
	if asJSON {
		return printJSON(out, v)
	}
	_, err := io.WriteString(out, v.Text())
	return err
}

func printJSON(out io.Writer, v any) error {
	e := json.NewEncoder(out)
	e.SetIndent("", "  ")
	return e.Encode(v)
}

const keyBlock = "PRIVATE KEY" // PKCS 8, as openssl writes it

func newKey(file string, out io.Writer, asJSON bool) error {
	public, private, err := ed25519.GenerateKey(nil)
	if err != nil {
		return err
	}
	der, err := x509.MarshalPKCS8PrivateKey(private)
	if err != nil {
		return err
	}
	// O_EXCL never writes over a key that exists.
	f, err := os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if err := errors.Join(pem.Encode(f, &pem.Block{Type: keyBlock, Bytes: der}), f.Close()); err != nil {
		return err
	}
	if asJSON {
		return printJSON(out, map[string][]byte{"public_key": public})
	}
	_, err = fmt.Fprintln(out, base64.StdEncoding.EncodeToString(public))
	return err
}

func readKey(file string) (ed25519.PrivateKey, error) {
	raw, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	block, _ := pem.Decode(raw)
	if block == nil || block.Type != keyBlock {
		return nil, fmt.Errorf("%s holds no private key in the PEM form", file)
	}
	key, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if private, ok := key.(ed25519.PrivateKey); ok && err == nil {
		return private, nil
	}
	return nil, fmt.Errorf("%s holds no Ed25519 key", file)
}

func sign(file string, o options, s streams) error {
	if o.key == "" || o.name == "" {
		return usageError{"--key and --as are needed", "candor-approve sign"}
	}
	key, err := readKey(o.key)
	if err != nil {
		return err
	}
	var raw []byte
	if file == "-" {
		raw, err = io.ReadAll(s.in)
	} else {
		raw, err = os.ReadFile(file)
	}
	if err != nil {
		return err
	}
	var p candor.Plan
	if err := json.Unmarshal(raw, &p); err != nil {
		return fmt.Errorf("this is not a plan in JSON: %w", err)
	}
	// The hash is checked before the person reads the plan, and Approve checks it again.
	if err := p.Verify(time.Now()); err != nil {
		return err
	}
	answer, err := s.ask.Confirm(context.Background(), &p)
	if err != nil {
		return err
	}
	if !answer.Yes {
		return errors.New("not approved: " + answer.Reason)
	}
	a, err := candor.NewApproval(candor.PlanOptions{Life: o.life}, &p, o.name, key)
	if err != nil {
		return err
	}
	return printJSON(s.out, a)
}
