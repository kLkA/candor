package candor

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Clean makes text from a service safe for a terminal. A control character can move the cursor or
// write to the clipboard, and a character that nobody can see can hide a part of a text from the
// person who confirms it. So each one is written as \x1b or \u202e. New lines and tabs stay; see [Line].
//
// The joiner and the picture sign of an emoji stay only inside an emoji.
func Clean(s string) string {
	var b strings.Builder
	var last rune
	for i, r := range s {
		_, n := utf8.DecodeRuneInString(s[i:])
		before := last
		last = 0 // after a character that is written as a code there is no emoji
		switch {
		case r == '\n' || r == '\t':
			b.WriteRune(r)
		case r == utf8.RuneError && n == 1:
			fmt.Fprintf(&b, `\x%02x`, s[i])
		case r < 0x20 || r == 0x7f:
			fmt.Fprintf(&b, `\x%02x`, r)
		case hides(r) && !inEmoji(before, r, s[i+n:]):
			if r > 0xffff {
				fmt.Fprintf(&b, `\U%08x`, r)
			} else {
				fmt.Fprintf(&b, `\u%04x`, r)
			}
		default:
			b.WriteRune(r)
			last = r
		}
	}
	return b.String()
}

// Line is [Clean] for a value that has one line: a new line and a tab become \n and \t, so the value
// cannot add a line to the text around it.
func Line(s string) string {
	return strings.NewReplacer("\n", `\n`, "\t", `\t`).Replace(Clean(s))
}

const (
	joiner  = 0x200d
	picture = 0xfe0f
)

// hides reports the controls and the characters that have no width or change the direction of text.
func hides(r rune) bool {
	return unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp, unicode.Variation_Selector, unicode.Other_Default_Ignorable_Code_Point)
}

// inEmoji says if a joiner or a picture sign after last is a part of an emoji.
func inEmoji(last, r rune, rest string) bool {
	// A byte that is not UTF-8 is read as RuneError, and that one is a symbol too.
	symbol := func(r rune) bool { return r != utf8.RuneError && unicode.In(r, unicode.So, unicode.Sk) }
	switch r {
	case picture:
		return symbol(last) || unicode.In(last, unicode.Sm, unicode.Po, unicode.Nd)
	case joiner:
		next, _ := utf8.DecodeRuneInString(rest)
		return (symbol(last) || last == picture) && symbol(next)
	}
	return false
}
