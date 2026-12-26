package httpapi

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/klka/candor"
)

// Trace describes one request that was sent, or that could not be sent. It never holds the token, a
// header, a body or the value of a query. The path can hold an id, such as the key of an object.
type Trace struct {
	Method string
	// Path is the path of the request without the base address.
	Path string
	// Query holds the names of the parameters without their values.
	Query []string
	// Status is zero when no whole answer came. Code says why.
	Status int
	Code   candor.Code
	Took   time.Duration
	// Retry says if the same request makes sense again, as far as the status alone tells it. It is empty
	// for a success. This package never sends a request a second time by itself.
	Retry candor.Retry
	// RetryAfterSeconds is the wait that the service gave.
	RetryAfterSeconds int
}

// String returns the trace in one line.
func (t Trace) String() string {
	s := t.Method + " " + t.Path
	if len(t.Query) > 0 {
		s += "?" + strings.Join(t.Query, ",")
	}
	if t.Status > 0 {
		s += fmt.Sprintf(" %d", t.Status)
	} else {
		s += fmt.Sprintf(" no answer (%s)", t.Code)
	}
	s += " " + t.Took.Truncate(time.Millisecond).String()
	if t.Retry != "" {
		s += " retry=" + string(t.Retry)
	}
	if t.RetryAfterSeconds > 0 {
		s += fmt.Sprintf(" wait=%ds", t.RetryAfterSeconds)
	}
	return candor.Line(s)
}

// MarshalJSON gives the time in milliseconds.
func (t Trace) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Method            string       `json:"method"`
		Path              string       `json:"path"`
		Query             []string     `json:"query,omitempty"`
		Status            int          `json:"status,omitempty"`
		Code              candor.Code  `json:"code,omitempty"`
		Took              int64        `json:"took_ms"`
		Retry             candor.Retry `json:"retry,omitempty"`
		RetryAfterSeconds int          `json:"retry_after_seconds,omitempty"`
	}{t.Method, t.Path, t.Query, t.Status, t.Code, t.Took.Milliseconds(), t.Retry, t.RetryAfterSeconds})
}

// report calls Config.Trace for one request.
func (c *Client) report(r Request, secrets []candor.Secret, start time.Time, resp *Response, err error) {
	if c.trace == nil {
		return
	}
	t := Trace{Method: r.Method, Path: scrub(r.Path, secrets), Query: slices.Sorted(maps.Keys(r.Query)), Took: time.Since(start)}
	if ref, ok := candor.AsRefusal(err); ok {
		t.Code, t.Retry = ref.Code, ref.Retry
	}
	if resp != nil {
		t.Status = resp.Status
		switch s := resp.Status; {
		case s >= 500 && r.Write:
			t.Retry = candor.RetryCheckFirst
		case s >= 500 || s == http.StatusTooManyRequests:
			t.Retry, t.RetryAfterSeconds = candor.RetryAfterWait, resp.RetryAfter()
		case s >= 400:
			t.Retry = candor.RetryAfterChange
		}
	}
	c.trace(t)
}
