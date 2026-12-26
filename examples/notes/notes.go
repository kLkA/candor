// Package notes is a client of a small invented service. It shows everything that a new service
// needs: a client, a table of errors, a report, and one write with a plan.
//
// The service names a missing scope in the body of a 403, and it answers 404 both for a note that
// does not exist and for a note of another person.
package notes

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/klka/candor"
	"github.com/klka/candor/httpapi"
)

const service = "notes"

// refuse names the service in each refusal.
func refuse(code candor.Code, tried, cause, next string) *candor.Refusal {
	r := candor.Refuse(code, tried, cause, next)
	r.Service = service
	return r
}

// Client calls the service.
type Client struct {
	base  string
	api   *httpapi.Client
	guard candor.Guard
	plans candor.PlanOptions
}

// Config describes a client.
type Config struct {
	URL   string
	Token candor.TokenSource
	HTTP  *http.Client
	// Trace is called after each request. Nil means no trace.
	Trace func(httpapi.Trace)
	// Confirm is asked before every write. Nil refuses every write.
	Confirm candor.Confirmer
	// Ledger remembers which plans ran. Nil keeps them in memory, for the life of the client.
	Ledger candor.Ledger
	Plans  candor.PlanOptions
}

// New returns a client.
func New(cfg Config) (*Client, error) {
	api, err := httpapi.New(httpapi.Config{Service: service, BaseURL: cfg.URL, HTTP: cfg.HTTP, Token: cfg.Token, Trace: cfg.Trace})
	if err != nil {
		return nil, err
	}
	// The clock of the guard and the one of the plans must be the same.
	guard := candor.Guard{Confirm: cfg.Confirm, Ledger: cfg.Ledger, Now: cfg.Plans.Now}
	if guard.Ledger == nil {
		guard.Ledger = &candor.MemoryLedger{}
	}
	return &Client{base: cfg.URL, api: api, guard: guard, plans: cfg.Plans}, nil
}

// Note is one note.
type Note struct {
	ID   string `json:"id"`
	Body string `json:"text"`
	Rev  int    `json:"rev"`
}

// Text returns the note for a person.
func (n *Note) Text() string {
	return fmt.Sprintf("note %s, revision %d: %s\n", n.ID, n.Rev, candor.Clean(n.Body))
}

func (c *Client) call(ctx context.Context, r httpapi.Request, into any) error {
	resp, err := c.api.Do(ctx, r)
	if err != nil {
		return err
	}
	if resp.Status >= 300 {
		return refusal(r, resp)
	}
	return json.Unmarshal(resp.Body, into)
}

// refusal is the table from the answers of the service to the fixed causes.
func refusal(r httpapi.Request, resp *httpapi.Response) error {
	var body struct{ Error, Scope string }
	_ = json.Unmarshal(resp.Body, &body)
	ref := refuse(candor.ServiceRefused, r.Tried, "the service answered "+body.Error, "read the documentation of the service")
	switch {
	case resp.Status == http.StatusUnauthorized && body.Error == "expired":
		ref = refuse(candor.TokenExpired, r.Tried, "the token expired", "make a new token")
	case resp.Status == http.StatusUnauthorized:
		ref = refuse(candor.TokenRejected, r.Tried, "the service does not know the token", "check the token")
	case body.Error == "insufficient_scope":
		ref = refuse(candor.MissingPermission, r.Tried, "the token has no scope "+body.Scope, "make a token with this scope")
		ref.Missing = strings.Fields(body.Scope)
	case resp.Status == http.StatusNotFound:
		ref = refuse(candor.NotVisibleOrNotFound, r.Tried, "the note does not exist, or it belongs to another person; the service does not say which", "check the id, or ask the owner")
	case resp.Status == http.StatusTooManyRequests:
		ref = refuse(candor.RateLimited, r.Tried, "too many calls", "wait")
		ref.RetryAfterSeconds = resp.RetryAfter()
	case resp.Status >= 500 && r.Write:
		ref = refuse(candor.OutcomeUnknown, r.Tried, "the service failed during the write", "read the note first")
	case resp.Status >= 500:
		ref = refuse(candor.ServiceUnavailable, r.Tried, "the service failed", "try later")
	}
	ref.ServiceCode, ref.HTTPStatus = body.Error, resp.Status
	return ref
}

type me struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Scopes []string `json:"scopes"`
}

func (c *Client) me(ctx context.Context) (me, error) {
	var m me
	err := c.call(ctx, httpapi.Request{Tried: "read the account of the token", Method: http.MethodGet, Path: "/me"}, &m)
	return m, err
}

func (c *Client) account(m me) candor.Account {
	return candor.Account{ID: m.ID, Name: m.Name, Site: c.base}
}

// Check reports what the token can do.
func (c *Client) Check(ctx context.Context) (*candor.Report, error) {
	m, err := c.me(ctx)
	if err != nil {
		return nil, err
	}
	r := &candor.Report{Service: service, Account: c.account(m), Granted: m.Scopes}
	for _, a := range [][2]string{{"get", "notes:read"}, {"set", "notes:write"}} {
		ability := candor.Ability{Name: a[0], Can: candor.CanYes}
		if !slices.Contains(m.Scopes, a[1]) {
			ability.Can, ability.Missing = candor.CanNo, []string{a[1]}
		}
		r.Abilities = append(r.Abilities, ability)
	}
	return r, nil
}

// Get reads a note.
func (c *Client) Get(ctx context.Context, id string) (*Note, error) {
	var n Note
	err := c.call(ctx, httpapi.Request{Tried: "read the note " + id, Method: http.MethodGet, Path: "/notes/" + url.PathEscape(id)}, &n)
	if err != nil {
		return nil, err
	}
	return &n, nil
}

type setNote struct{ ID, Text string }

// draft is what a plan shows, and the state that it depends on. The plan and the check before the write
// both use it, so they cannot differ.
func draft(n *Note, in setNote) candor.Plan {
	return candor.Plan{Service: service, Action: "set_note", Target: "note " + in.ID,
		Changes: []candor.Change{{Field: "text", From: n.Body, To: in.Text}},
		Basis:   map[string]string{"revision": fmt.Sprint(n.Rev)}}
}

// PlanSet plans a new text for a note.
func (c *Client) PlanSet(ctx context.Context, id, text string) (*candor.Plan, error) {
	m, err := c.me(ctx)
	if err != nil {
		return nil, err
	}
	n, err := c.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	in := setNote{id, text}
	p := draft(n, in)
	p.Account = c.account(m)
	return candor.NewPlan(c.plans, p, in)
}

// Apply runs a plan of PlanSet.
func (c *Client) Apply(ctx context.Context, p *candor.Plan) (*Note, error) {
	m, err := c.me(ctx)
	if err != nil {
		return nil, err
	}
	var in setNote
	if json.Unmarshal(p.Payload, &in) != nil || p.Action != "set_note" {
		return nil, refuse(candor.PlanUnusable, "apply a plan", "this is not the plan of a note", "make the plan with this tool")
	}
	return candor.Apply(ctx, p, candor.Write[*Note]{Service: service, Account: c.account(m),
		Basis: func(ctx context.Context) (map[string]string, error) {
			n, err := c.Get(ctx, in.ID)
			if err != nil {
				return nil, err
			}
			// The hash does not prove who made the plan. A person confirms what the plan shows, so it must be
			// what the payload does. When the state changed, the difference in the basis is the better answer.
			now := draft(n, in)
			if maps.Equal(now.Basis, p.Basis) && (now.Target != p.Target || !slices.Equal(now.Changes, p.Changes) || !slices.Equal(now.Warnings, p.Warnings)) {
				return nil, refuse(candor.PlanUnusable, "apply a plan", "the plan does not show what it would write", "make the plan with this tool")
			}
			return now.Basis, nil
		},
		Do: func(ctx context.Context) (*Note, error) {
			var n Note
			err := c.call(ctx, httpapi.Request{Tried: "write the note " + in.ID, Method: http.MethodPut, Path: "/notes/" + url.PathEscape(in.ID),
				JSON: map[string]string{"text": in.Text}, Write: true}, &n)
			return &n, err
		}}, c.guard)
}

// Fake is the service in memory. The token is demo-token- and an account: full, reader, expired, busy.
func Fake() http.Handler {
	notes := map[string]*Note{"1": {ID: "1", Body: "buy milk", Rev: 1}}
	reply := func(w http.ResponseWriter, status int, v any) {
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(v)
	}
	scopes := map[string][]string{"full": {"notes:read", "notes:write"}, "reader": {"notes:read"}, "expired": nil, "busy": nil}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		who := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer demo-token-")
		have, known := scopes[who]
		id := strings.TrimPrefix(r.URL.Path, "/notes/")
		need := cmp.Or(map[string]string{http.MethodPut: "notes:write"}[r.Method], "notes:read")
		switch {
		case !known:
			reply(w, 401, map[string]string{"error": "unknown_token"})
		case who == "expired":
			reply(w, 401, map[string]string{"error": "expired"})
		case who == "busy":
			w.Header().Set("Retry-After", "30")
			reply(w, 429, map[string]string{"error": "slow_down"})
		case r.URL.Path == "/me":
			reply(w, 200, me{ID: who, Name: "Demo " + who, Scopes: have})
		case !slices.Contains(have, need):
			reply(w, 403, map[string]string{"error": "insufficient_scope", "scope": need})
		case notes[id] == nil:
			reply(w, 404, map[string]string{"error": "not_found"})
		default:
			if r.Method == http.MethodPut {
				var in struct{ Text string }
				_ = json.NewDecoder(r.Body).Decode(&in)
				notes[id].Body = in.Text
				notes[id].Rev++
			}
			reply(w, 200, notes[id])
		}
	})
}
