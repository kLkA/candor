# Add a service

A new service is a new Go module that imports `candor`. The base needs no change. `examples/notes` holds all
the parts below in two small files, and the Go code on this page comes from there. A test checks that.

## 1. The client

Take the source of the token, the address, an `*http.Client`, a function for the trace, a `candor.Confirmer`, a `candor.Ledger` and
`candor.PlanOptions` in a `Config`. Then a caller can use the client with a fake server in a test. Connect the parts in `New`:

```go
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
```

- **The confirmer** says yes or no. Nil refuses every write, and that is a good default.
- **The ledger** remembers which plans ran. `MemoryLedger` forgets everything at the end of the process. When a plan is
  applied by a later process, both must use the same `candor.Store`.
- **The address must be https.** `httpapi.New` refuses plain http, because the token would travel open. Only `localhost`
  and the addresses of this computer, such as `127.0.0.1`, may use http.

`httpapi` reads the token before the first call and removes it from every error and answer. `Sign` is only for a service that
does not take a bearer token. Each refusal names the service, so wrap `candor.Refuse` once:

```go
func refuse(code candor.Code, tried, cause, next string) *candor.Refusal {
	r := candor.Refuse(code, tried, cause, next)
	r.Service = service
	return r
}
```

## 2. One call and the table of errors

`Do` gives an error only when no whole answer came. **An answer with the status 404 or 500 is a `Response` and no error**, so read
the status first:

```go
	resp, err := c.api.Do(ctx, r)
	if err != nil {
		return err
	}
	if resp.Status >= 300 {
		return refusal(r, resp)
	}
	return json.Unmarshal(resp.Body, into)
```

Set `Write: true` in the request for a call that changes something, so that a lost answer becomes `outcome_unknown`.

`refusal` is the function from an answer of the service to a `Refusal`. This is the most important part. For
each error of the service, find these things in its documentation:

- Does it name the missing scope? Copy the name into `Missing`. Some services put it into the JSON body of a
  403, others into a `WWW-Authenticate` header.
- Does it give the same answer for "missing" and "hidden"? Then use `not_visible_or_not_found`, and say so in
  the cause.
- Does an expired token have its own error? If not, use `token_rejected`.
- Can a write be done although the service answered with an error? Then use `outcome_unknown`.
- Does it say that the thing is there already, or that another change came at the same time? Then use `conflict`.
- Does it have a limit for a size or a number? Then use `too_large`, and name the limit.
- Can the service answer 200 although the login failed? Check it before you read the body.

Put the original code into `ServiceCode`. Send an error that you do not know to `service_refused`.
Do not guess. The list of codes is closed, so do not make a new one for your service: a caller can read `service_code`.

## 3. The report

`Check` returns a `candor.Report`. Read the identity and the rights, then list what the client can do. Use
`CanUnknown` when the service does not tell the rights.

## 4. A write

Write one function that returns what a plan shows and what it depends on:

```go
func draft(n *Note, in setNote) candor.Plan {
	return candor.Plan{Service: service, Action: "set_note", Target: "note " + in.ID,
		Changes: []candor.Change{{Field: "text", From: n.Body, To: in.Text}},
		Basis:   map[string]string{"revision": fmt.Sprint(n.Rev)}}
}
```

Choose the `Basis` with care: it holds the values that make the plan wrong when they change, for example a revision or the time
of the last update.

`PlanX` reads the target and returns the draft as a plan. The input of the write is the payload:

```go
	in := setNote{id, text}
	p := draft(n, in)
	p.Account = c.account(m)
	return candor.NewPlan(c.plans, p, in)
```

`Apply` reads the payload and calls `candor.Apply` with two functions. `Do` sends the write. `Basis` reads the target again. There
also compare what the plan shows with what the payload does:

```go
			now := draft(n, in)
			if maps.Equal(now.Basis, p.Basis) && (now.Target != p.Target || !slices.Equal(now.Changes, p.Changes) || !slices.Equal(now.Warnings, p.Warnings)) {
				return nil, refuse(candor.PlanUnusable, "apply a plan", "the plan does not show what it would write", "make the plan with this tool")
			}
			return now.Basis, nil
```

The person reads `Target`, `Changes` and `Warnings`, and the write sends the payload. Everybody can compute a valid hash, so without
this check a plan could show one text and send another one. The base cannot do it, because only your client knows what a
payload means. When a value in the target can change without harm, such as the title of an issue, compare only the part that
names the object.

A confirming program receives the whole plan, also the payload. Do not put a secret into it.

## 5. The program

A `cli.Program` is a list of commands. Each command calls one method of the client and returns the result.
A result has a `Text` method, and its JSON is the value itself. Put no logic into a command. `cli.With` gives a command its
client, and `cli.PlanCommands` returns `apply`, `plans` and `discard`. This function connects a run with the client:

```go
func client(c *cli.Call) (*Client, error) {
	s, err := c.Store()
	if err != nil {
		return nil, err
	}
	cfg := Config{URL: c.Getenv("NOTES_URL"), Token: c.Token(), Confirm: c.Confirmer(), Ledger: s, Plans: c.Plans, Trace: c.Trace()}
```

Read every variable with `c.Getenv`, and name it in `Program.Variables`. Then it is in the help, and
`clitest.Variables` can check the rest.

Give each command an `Example`: the arguments only, one example on each line. `notes get --help` then shows it as `notes get 1`.
`--help` never runs a command. `version` and `completion` are there without any work.

## 6. The fake and the tests

Write the fake server as an `http.Handler`. `httpapi.Handler` makes it a transport, so it needs no port. Give it one
account for each cause of a refusal, and use the same fake for `--demo`. `clitest.Doc` checks that the
examples in your README show the real output, and `clitest.Variables` that it names every variable.
`clitest.Picture` draws the output of commands as an SVG picture for the README, and checks that it is still true.
`clitest.Help` checks the help of each command, and that the program takes the examples in it.
