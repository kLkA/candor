package cli

import (
	"context"
	"flag"
	"fmt"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/klka/candor"
	"github.com/klka/candor/describe"
	"github.com/klka/candor/dialog"
)

// DescribeCommand returns the command describe, with which a host program learns what the tool is. read gives the profiles and the rest;
// with check it asks the services first, for the profile with this name or for all when it is empty.
func DescribeCommand(read func(ctx context.Context, c *Call, check bool, profile string) (*describe.Tool, error)) Command {
	var check bool
	var profile string
	return Command{Name: "describe", Help: "print what this program is and which profiles it has, for a program that shows it to a person",
		Example: "--json\n--json --check",
		Flags: func(fs *flag.FlagSet) {
			fs.BoolVar(&check, "check", false, "ask the services first if the profiles work")
			fs.StringVar(&profile, "profile", "", "with --check: ask only for this profile")
		},
		Run: func(ctx context.Context, c *Call) (Result, error) {
			if profile != "" && !check {
				return nil, candor.Refuse(candor.InvalidInput, "read the command line", "--profile belongs to --check", "add --check")
			}
			t, err := read(ctx, c, check, profile)
			if err != nil {
				return nil, err
			}
			t.Contract = describe.Contract
			return t, t.Check()
		}}
}

// DialogCommand returns the command dialog, with which a host program asks a person the questions of a dialog. The messages go over the
// standard input and output. The answers of a dialog that is not finished are in the state folder of the program, without a secret.
func DialogCommand(list func(c *Call) []dialog.Definition) Command {
	var resume string
	return Command{Name: "dialog", Args: "<dialog>", Help: "run a dialog for a program that asks the person in its own window; it talks with JSON lines",
		Example: "login\nlogin --resume k3f9", MinArgs: 1, MaxArgs: 1, Waits: true,
		Flags: func(fs *flag.FlagSet) {
			fs.StringVar(&resume, "resume", "", "go on with the unfinished dialog with this id")
		},
		Run: func(ctx context.Context, c *Call) (Result, error) {
			var known []string
			for _, d := range list(c) {
				if d.ID != c.Args[0] {
					known = append(known, d.ID)
					continue
				}
				s, err := c.Store()
				if err != nil {
					return nil, err
				}
				// A host that is gone must not end this program before the answers are saved.
				signal.Ignore(syscall.SIGPIPE)
				dir := filepath.Join(s.Dir, "dialogs")
				dialog.Sweep(dir, time.Now())
				return plainText(""), dialog.Serve(ctx, d, dialog.Host{In: c.In, Out: c.Out, Dir: dir, Resume: resume, Limit: c.timeout})
			}
			return nil, candor.Refuse(candor.InvalidInput, "read the command line", fmt.Sprintf("there is no dialog %q", c.Args[0]), "use one of: "+strings.Join(known, ", "))
		}}
}
