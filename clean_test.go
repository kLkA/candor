package candor_test

import (
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/klka/candor"
)

// Everything that can control a terminal, hide, change the direction, or add a line.
const nasty = "\x1b]52;c;AAAA\x07 \x1b[2K\r\b\t\n  hash:        000\n\x7f\u0085\u009b31m\u00ad\u061c\u200b\u200c\u200d\u200e\u202e\u2028\u2029\u2066\u2060\ufeff\ufe0f\u3164\U000e0041"

// fill puts the text into every string of a value.
func fill(v reflect.Value, text string) {
	switch v.Kind() {
	case reflect.String:
		v.SetString(text)
	case reflect.Struct:
		for i := range v.NumField() {
			if v.Field(i).CanSet() && v.Type() != reflect.TypeFor[time.Time]() {
				fill(v.Field(i), text)
			}
		}
	case reflect.Slice:
		if v.Type().Elem().Kind() != reflect.Uint8 {
			v.Set(reflect.MakeSlice(v.Type(), 1, 1))
			fill(v.Index(0), text)
		}
	}
}

func checkText(t *testing.T, name, text string) {
	t.Helper()
	for _, r := range text {
		if r != '\n' && (unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp, unicode.Variation_Selector) || r == 0x3164) {
			t.Errorf("%s: %U is in the text:\n%q", name, r, text)
			return
		}
	}
}

// A new field of a plan is in this test without a change here.
func TestNoValueOfAPlanReachesTheTerminalAsItIs(t *testing.T) {
	var p candor.Plan
	fill(reflect.ValueOf(&p).Elem(), nasty)
	p.Changes = append(p.Changes, candor.Change{Field: "short\nhash: 1", From: "\x1b[1m\"", To: "\u202e"})
	checkText(t, "plan", p.Text())
	for line := range strings.Lines(p.Text()) {
		if !strings.HasPrefix(line, "plan: ") && !strings.HasPrefix(line, "    - ") && !strings.HasPrefix(line, "    + ") &&
			!strings.HasPrefix(line, "  as: ") && !strings.HasPrefix(line, "  target: ") && !strings.HasPrefix(line, "  change: ") &&
			!strings.HasPrefix(line, "  warning: ") && !strings.HasPrefix(line, "  valid until: 0001") && !strings.HasPrefix(line, `  hash:        \x1b`) {
			t.Errorf("a value made its own line: %q", line)
		}
	}
	if n := strings.Count(p.Text(), "\n  hash: "); n != 1 {
		t.Errorf("%d lines look like the hash:\n%s", n, p.Text())
	}
}

func TestAQuoteInAValueIsVisible(t *testing.T) {
	p := candor.Plan{Changes: []candor.Change{{Field: "text", From: "a", To: `b" -> "c`}}}
	if !strings.Contains(p.Text(), `text: "a" -> "b\" -> \"c"`) {
		t.Error(p.Text())
	}
}

func TestReportAndRefusalAreClean(t *testing.T) {
	var r candor.Report
	fill(reflect.ValueOf(&r).Elem(), nasty)
	checkText(t, "report", r.Text())
	var x candor.Refusal
	fill(reflect.ValueOf(&x).Elem(), strings.ReplaceAll(nasty, "\t", ""))
	checkText(t, "refusal", x.Text())
	checkText(t, "error", x.Error())
	if strings.Contains(x.Error(), "\n") {
		t.Errorf("%q", x.Error())
	}
}

func TestCleanKeepsWhatPeopleWrite(t *testing.T) {
	for in, w := range map[string]string{
		"Grüße, 日本語, привет": "Grüße, 日本語, привет",
		"👩‍💻 ❤️ 👍🏽 1️⃣ 🏳️‍🌈": "👩‍💻 ❤️ 👍🏽 1️⃣ 🏳️‍🌈",
		"a\tb\nc":        "a\tb\nc",
		"a\u200db":       `a\u200db`,
		"👍\u200da":       `👍\u200da`,
		"a\ufe0f":        `a\ufe0f`,
		"👍\ufe0f\ufe0f":  "👍\ufe0f" + `\ufe0f`,
		"a\ufe0f\u200d👍": `a\ufe0f\u200d👍`,
		"👍\u200d\xff":    `👍\u200d\xff`,
		"\U000e0041":     `\U000e0041`,
		"\xff":           `\xff`,
	} {
		if got := candor.Clean(in); got != w {
			t.Errorf("%q: %q, want %q", in, got, w)
		}
	}
	if got := candor.Line("a\tb\nc"); got != `a\tb\nc` {
		t.Error(got)
	}
}
