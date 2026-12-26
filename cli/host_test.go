package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/klka/candor"
	"github.com/klka/candor/cli"
	"github.com/klka/candor/describe"
	"github.com/klka/candor/dialog"
	"github.com/klka/candor/dialog/dialogtest"
)

func hosted(checked *[]string) cli.Program {
	return cli.Program{Name: "notes", Version: "1.0.0", Commands: []cli.Command{
		cli.DescribeCommand(func(_ context.Context, _ *cli.Call, check bool, profile string) (*describe.Tool, error) {
			if check {
				*checked = append(*checked, profile)
			}
			return &describe.Tool{Name: "notes", Title: "Notes", Version: "1.0.0", Summary: "Keeps notes."}, nil
		}),
		cli.DialogCommand(func(*cli.Call) []dialog.Definition {
			return []dialog.Definition{{Dialog: describe.Dialog{ID: "login", Title: "Add profile"}, New: func(string) (*dialog.Dialog, error) {
				return &dialog.Dialog{Steps: []dialog.Step{{ID: "name", Questions: func(*dialog.Answers) []dialog.Question {
					return []dialog.Question{{ID: "name", Kind: dialog.Text, Title: "Name"}}
				}}}, End: func(ctx context.Context, a *dialog.Answers) (string, error) { return a.Get("name"), ctx.Err() }}, nil
			}}}
		}),
	}}
}

func TestDescribe(t *testing.T) {
	var checked []string
	run := func(args ...string) (int, string) {
		var out, errOut bytes.Buffer
		code := hosted(&checked).Run(t.Context(), args, cli.Env{Out: &out, Err: &errOut, Getenv: func(string) string { return "" }})
		return code, out.String() + errOut.String()
	}
	code, out := run("describe", "--json")
	var got describe.Tool
	if err := json.Unmarshal([]byte(out), &got); code != 0 || err != nil || got.Contract != describe.Contract || len(checked) != 0 {
		t.Error(code, out, err, checked)
	}
	if code, out = run("describe", "--json", "--check", "--profile", "home"); code != 0 || strings.Join(checked, ",") != "home" {
		t.Error(code, out, checked)
	}
	if code, _ = run("describe", "--profile", "home"); code != candor.InvalidInput.Exit() {
		t.Error(code)
	}
}

// The person can need more time than the limit of a command.
func TestDialogWaitsForThePerson(t *testing.T) {
	h := dialogtest.Start(t, func(in io.Reader, out io.Writer) error {
		var errOut bytes.Buffer
		code := hosted(nil).Run(t.Context(), []string{"--timeout", "100ms", "--state-dir", t.TempDir(), "--json", "dialog", "login"}, cli.Env{In: in, Out: out, Err: &errOut, Getenv: func(string) string { return "" }})
		if code != 0 {
			t.Error(code, errOut.String())
		}
		return nil
	})
	h.Open("", nil)
	time.Sleep(200 * time.Millisecond)
	if m := h.Answer("name", map[string]string{"name": "home"}); m.Result != "done" || m.Profile != "home" {
		t.Errorf("%+v", m)
	}
	if h.Wait() != nil || !strings.HasSuffix(string(h.All), "\"profile\":\"home\"}\n") {
		t.Errorf("%s", h.All)
	}
}
