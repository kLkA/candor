package clitest

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"testing"

	"github.com/klka/candor/cli"
)

// The size of the picture: letters in a line, and points for a letter and a line.
const (
	columns = 100
	letter  = 7.8
	height  = 19
	margin  = 20
)

// Picture checks that the SVG file at path shows a terminal with the real output of the commands, and writes
// it with UPDATE_DOCS=1. $PLAN is the hash of the last plan. Without env.Confirm a person types yes.
func Picture(t *testing.T, path string, p cli.Program, env cli.Env, commands ...string) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	s := session{program: p, env: env, state: t.TempDir()}
	var lines []string
	for _, c := range commands {
		text, err := s.run(c)
		if err != nil {
			t.Fatal(err)
		}
		text, _, _ = strings.Cut(text, "$ echo $?\n")
		for l := range strings.Lines(text) {
			lines = append(lines, wrap(strings.TrimSuffix(l, "\n"))...)
		}
	}
	same(t, path, string(raw), svg(p.Name, lines))
}

// wrap cuts a long line at a space when there is one.
func wrap(line string) []string {
	var out []string
	rest := []rune(line)
	for len(rest) > columns {
		cut, next := columns, columns
		for i := columns; i > columns/2; i-- {
			if rest[i] == ' ' {
				cut, next = i, i+1
				break
			}
		}
		out = append(out, strings.TrimRight(string(rest[:cut]), " "))
		rest = append([]rune("    "), rest[next:]...)
	}
	return append(out, strings.TrimRight(string(rest), " "))
}

func svg(program string, lines []string) string {
	widest := 0
	for _, l := range lines {
		widest = max(widest, len([]rune(l)))
	}
	w, h := int(float64(widest)*letter)+2*margin, len(lines)*height+2*margin
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" role="img" aria-label="%s in a terminal">
<style>text{font-family:Menlo,Consolas,"DejaVu Sans Mono",monospace;font-size:13px;fill:#d0d7de;white-space:pre}.c{fill:#7ee787;font-weight:600}.r{fill:#ff7b72;font-weight:600}.q{fill:#e3b341;font-weight:600}</style>
<rect width="%d" height="%d" rx="10" fill="#161b22"/>
`, w, h, program, w, h)
	for i, l := range lines {
		if l == "" {
			continue
		}
		class := ""
		switch {
		case strings.HasPrefix(l, "$ "):
			class = ` class="c"`
		case strings.HasPrefix(l, "refused: "):
			class = ` class="r"`
		case strings.HasPrefix(l, "Apply this plan?"):
			class = ` class="q"`
		}
		// textLength keeps the columns in line with any font.
		fmt.Fprintf(&b, `<text x="%d" y="%d" xml:space="preserve" textLength="%.1f"%s>`, margin, margin+i*height+14, float64(len([]rune(l)))*letter, class)
		_ = xml.EscapeText(&b, []byte(l))
		b.WriteString("</text>\n")
	}
	b.WriteString("</svg>\n")
	return b.String()
}
