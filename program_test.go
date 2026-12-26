//go:build unix

package candor

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// soon fails the test when f takes longer than a program with an end needs.
func soon(t *testing.T, name string, f func()) {
	t.Helper()
	done := make(chan struct{})
	go func() { defer close(done); f() }()
	select {
	case <-done:
	case <-time.After(6 * time.Second):
		t.Fatalf("%s: it still runs", name)
	}
}

// A helper can start a process that stays and keeps the output open, for example an agent for keys.
func TestTokenOfAProgramThatLeavesAChild(t *testing.T) {
	soon(t, "child", func() {
		if s, err := CommandToken("sh", "-c", "echo abc; sleep 20 & exit 0")(t.Context()); err != nil || s.Reveal() != "abc" {
			t.Error(err)
		}
	})
}

func TestProgramWithoutAnEndOfItsOutput(t *testing.T) {
	for name, script := range map[string]string{"no line": "while :; do printf hunter2hunter2; done", "without the signal of a closed pipe": "trap '' PIPE; while :; do echo hunter2 2>/dev/null; done"} {
		soon(t, name, func() {
			_, err := CommandToken("sh", "-c", script)(t.Context())
			if r, ok := AsRefusal(err); !ok || r.Code != TokenMissing || !strings.Contains(r.Cause, "too much") || strings.Contains(r.Text(), "hunter2") {
				t.Errorf("%s: %.200v", name, err)
			}
		})
		soon(t, name, func() {
			if a, err := (ConfirmProgram{Path: "sh", Args: []string{"-c", script}}).Confirm(t.Context(), &Plan{Payload: []byte("{}")}); err == nil || a.Yes {
				t.Errorf("%s: %v %v", name, a, err)
			}
		})
	}
}

// The end of the time also stops what the helper started.
func TestTokenProgramHasALimitOfItsOwn(t *testing.T) {
	mark := filepath.Join(t.TempDir(), "mark")
	start := time.Now()
	soon(t, "limit", func() {
		_, err := commandToken(200*time.Millisecond, "sh", "-c", `(sleep 1; echo x >"$0") & wait`, mark)(t.Context())
		if r, ok := AsRefusal(err); !ok || r.Code != TokenMissing || !strings.Contains(r.Cause, "200ms") {
			t.Error(err)
		}
	})
	time.Sleep(time.Until(start.Add(1500 * time.Millisecond)))
	if _, err := os.Stat(mark); err == nil {
		t.Error("the child of the program still runs")
	}
}
