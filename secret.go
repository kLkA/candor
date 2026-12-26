package candor

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
)

// Secret is a token. It prints as "[secret]" in every format, also in JSON.
type Secret struct{ value string }

// NewSecret wraps a token.
func NewSecret(value string) Secret { return Secret{value} }

// Reveal returns the token itself, for the header of a request.
func (s Secret) Reveal() string { return s.value }

// Empty reports that there is no token.
func (s Secret) Empty() bool { return s.value == "" }

func (Secret) String() string               { return "[secret]" }
func (Secret) GoString() string             { return "[secret]" }
func (Secret) MarshalText() ([]byte, error) { return []byte("[secret]"), nil }

// Format covers every verb of the fmt package.
func (Secret) Format(f fmt.State, _ rune) { fmt.Fprint(f, "[secret]") }

// Scrub replaces the token in text.
func (s Secret) Scrub(text string) string {
	if s.value == "" {
		return text
	}
	return strings.ReplaceAll(text, s.value, "[secret]")
}

// TokenSource gives a token when the first call needs it.
type TokenSource func(ctx context.Context) (Secret, error)

// StaticToken returns a token that the caller already holds.
func StaticToken(value string) TokenSource {
	return func(context.Context) (Secret, error) { return checkedToken(value, "the caller") }
}

// EnvToken reads the token from an environment variable.
func EnvToken(name string) TokenSource {
	return func(context.Context) (Secret, error) {
		return checkedToken(os.Getenv(name), "the variable "+name)
	}
}

// tokenTime is long enough for a person who unlocks a keychain.
const tokenTime = 2 * time.Minute

// CommandToken runs a program and takes its standard output as the token. A keychain or a password
// manager usually has such a program. An error never carries the output of the program.
//
// The program gets the whole environment of this process. It has no terminal, so it must ask in a window
// when it needs a password. After two minutes, or at the end of the context, it is stopped together with
// the processes that it started.
func CommandToken(name string, args ...string) TokenSource {
	return commandToken(tokenTime, name, args...)
}

func commandToken(limit time.Duration, name string, args ...string) TokenSource {
	return func(ctx context.Context) (Secret, error) {
		ctx, cancel := context.WithTimeout(ctx, limit)
		defer cancel()
		out, err := runProgram(ctx, name, args, nil, nil)
		if err != nil {
			cause := "failed; its output is not shown, because it can hold a secret"
			switch {
			case errors.Is(err, errTooMuch):
				cause = fmt.Sprintf("printed too much; a token has less than %d kB", maxOutput>>10)
			case errors.Is(ctx.Err(), context.DeadlineExceeded):
				cause = fmt.Sprintf("did not end in time; the limit is %s, or the one of the command", limit)
			}
			return Secret{}, Refuse(TokenMissing, "get the token from a program", "the program "+name+" "+cause,
				"run the program by hand and correct it").Because(ctx.Err())
		}
		return checkedToken(string(out), "the program "+name)
	}
}

func checkedToken(value, from string) (Secret, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return Secret{}, Refuse(TokenMissing, "get the token", from+" gave no token", "set the token there, then run the check command")
	}
	if strings.ContainsFunc(value, func(r rune) bool { return r <= ' ' || r > '~' }) {
		return Secret{}, Refuse(InvalidInput, "get the token", from+" gave text with spaces, new lines or special characters, so it is not one token", "make it give only the token")
	}
	return Secret{value}, nil
}
