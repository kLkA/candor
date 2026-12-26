// Package cmdline reads the flags of a command and writes them for its help.
package cmdline

import (
	"flag"
	"fmt"
	"slices"
	"strings"
)

// Parse reads flags before, between and after the positional arguments, and returns the arguments. "--"
// ends the flags.
func Parse(fs *flag.FlagSet, args []string) ([]string, error) {
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		rest := fs.Args()
		if n := len(args) - len(rest); n > 0 && args[n-1] == "--" {
			return append(pos, rest...), nil
		}
		if len(rest) == 0 {
			return pos, nil
		}
		pos, args = append(pos, rest[0]), rest[1:]
	}
}

// Flags returns a line for each flag: its name, the kind of its value, its text and its default.
func Flags(fs *flag.FlagSet) string {
	var names, texts []string
	width := 0
	fs.VisitAll(func(f *flag.Flag) {
		kind, text := flag.UnquoteUsage(f)
		name := strings.TrimSpace("--" + f.Name + " " + kind)
		if !slices.Contains([]string{"", "0", "0s", "false"}, f.DefValue) {
			text += fmt.Sprintf(" (default %s)", f.DefValue)
		}
		names, texts, width = append(names, name), append(texts, text), max(width, len(name))
	})
	var b strings.Builder
	for i := range names {
		fmt.Fprintf(&b, "  %-*s  %s\n", width, names[i], texts[i])
	}
	return b.String()
}
