// Package dialogtest is a host program for the tests of a dialog. A test plays the person.
package dialogtest

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"testing"
	"time"

	"github.com/klka/candor/describe"
	"github.com/klka/candor/dialog"
)

// Message is a line of the tool.
type Message struct {
	Type      string            `json:"type"`
	Dialog    string            `json:"dialog"`
	Step      string            `json:"step"`
	Number    int               `json:"number"`
	Of        int               `json:"of"`
	Back      bool              `json:"back"`
	Title     string            `json:"title"`
	About     string            `json:"about"`
	Text      string            `json:"text"`
	Questions []dialog.Question `json:"questions"`
	Errors    map[string]Fault  `json:"errors"`
	Report    *dialog.Report    `json:"report"`
	Result    string            `json:"result"`
	Profile   string            `json:"profile"`
	Error     *Fault            `json:"error"`
}

// Fault is an error in a message.
type Fault struct {
	Code string `json:"code"`
	Text string `json:"text"`
}

// Host is the other side of a dialog.
type Host struct {
	t   testing.TB
	in  *io.PipeWriter
	out *bufio.Reader
	// All is everything that the tool wrote, for a search for a secret.
	All  []byte
	done chan error
}

// limit is far more than a step of a test needs.
const limit = 30 * time.Second

// Start runs a tool, for example its command dialog or [dialog.Serve], in the background. It sends nothing.
func Start(t testing.TB, tool func(in io.Reader, out io.Writer) error) *Host {
	t.Helper()
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	h := &Host{t: t, in: inW, out: bufio.NewReader(outR), done: make(chan error, 1)}
	go func() {
		err := tool(inR, outW)
		_ = inR.Close()
		_ = outW.Close()
		h.done <- err
		close(h.done)
	}()
	t.Cleanup(func() {
		_ = inW.Close()
		_ = outR.Close()
		_ = h.Wait() // it can still write into a folder of the test
	})
	return h
}

// Send writes one message.
func (h *Host) Send(v any) {
	h.t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		h.t.Fatal(err)
	}
	h.Raw(string(raw) + "\n")
}

// Raw writes a text as it is.
func (h *Host) Raw(text string) {
	h.t.Helper()
	sent := make(chan error, 1)
	go func() { _, err := io.WriteString(h.in, text); sent <- err }()
	select {
	case err := <-sent:
		if err != nil {
			h.t.Fatal("the tool does not read any more:", err)
		}
	case <-time.After(limit):
		h.t.Fatal("the tool does not read")
	}
}

// Open sends the first message and returns the first step. profile and suggest can be empty.
func (h *Host) Open(profile string, suggest map[string]dialog.Suggestion) Message {
	h.t.Helper()
	m := map[string]any{"type": "start", "contract": describe.Contract}
	if profile != "" {
		m["profile"] = profile
	}
	if suggest != nil {
		m["suggest"] = suggest
	}
	h.Send(m)
	return h.Next()
}

// Next returns the next message that is not "working".
func (h *Host) Next() Message {
	h.t.Helper()
	for {
		if m := h.Read(); m.Type != "working" {
			return m
		}
	}
}

// Read returns the next message.
func (h *Host) Read() Message {
	h.t.Helper()
	type line struct {
		raw []byte
		err error
	}
	got := make(chan line, 1)
	go func() { raw, err := h.out.ReadBytes('\n'); got <- line{raw, err} }()
	select {
	case l := <-got:
		h.All = append(h.All, l.raw...)
		var m Message
		if l.err != nil {
			h.t.Fatal("the tool ended without a message: ", l.err)
		}
		if err := json.Unmarshal(l.raw, &m); err != nil {
			h.t.Fatalf("%v in %s", err, l.raw)
		}
		return m
	case <-time.After(limit):
		h.t.Fatal("the tool does not answer")
	}
	return Message{}
}

// Answer answers a step and returns the next message.
func (h *Host) Answer(step string, values map[string]string) Message {
	h.t.Helper()
	h.Send(map[string]any{"type": "answer", "step": step, "values": values})
	return h.Next()
}

// Secret sends a secret and returns the next message.
func (h *Host) Secret(step, question, value string) Message {
	h.t.Helper()
	h.Raw(fmt.Sprintf("{\"type\":\"secret\",\"step\":%q,\"question\":%q,\"bytes\":%d}\n%s", step, question, len(value), value))
	return h.Next()
}

// Back goes one step back and returns the message.
func (h *Host) Back() Message {
	h.t.Helper()
	h.Send(map[string]string{"type": "back"})
	return h.Next()
}

// Cancel ends the dialog and returns the last message.
func (h *Host) Cancel() Message {
	h.t.Helper()
	h.Send(map[string]string{"type": "cancel"})
	return h.Next()
}

// Close closes the input of the tool, as a host does that goes away.
func (h *Host) Close() { _ = h.in.Close() }

// Wait waits for the end of the tool and returns its error.
func (h *Host) Wait() error {
	h.t.Helper()
	select {
	case err := <-h.done:
		return err
	case <-time.After(limit):
		h.t.Fatal("the tool does not end")
	}
	return nil
}
