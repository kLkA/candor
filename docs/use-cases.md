# What people build with candor

`candor` is for somebody who writes a program that works with a remote service. Each use case here is such a program. The
commands use `notes`, the example client of an invented service. Tests run every command and all Go code on this page.

## A command for a service with unclear errors

**Who:** a developer whose team uses a service with an HTTP API.

The service answers `404` for a missing object and also for an object of another person. The team has a small script for
it, and every week somebody asks what "404" means this time. The developer writes a client, and puts the meaning of each
error into one table.

<!-- run: notes --demo get 7 -->
```console
$ notes --demo get 7
refused: not_visible_or_not_found
  tried:   read the note 7
  cause:   the note does not exist, or it belongs to another person; the service does not say which
  next:    check the id, or ask the owner
  retry:   only after the step above; the same call fails again now
$ echo $?
16
```

**Without it:** the script prints the status, and each reader guesses. A program that reads the output must compare texts.

**Limit:** you write the table. `candor` has the codes and the form, and it does not know your service.

## A tool that an AI agent can use for writes

**Who:** somebody who gives a coding agent access to a service, and wants to see each write first.

The agent makes a plan. The person reads the old and the new value. Then the plan runs once:

<!-- run: notes --demo plan set 1 "buy bread and milk" -->
```console
$ notes --demo plan set 1 "buy bread and milk"
plan: notes set_note (nothing is written yet)
  as:          Demo full (full) at http://localhost
  target:      note 1
  change:      text: "buy milk" -> "buy bread and milk"
  valid until: 2030-01-02T13:00:00Z
  hash:        c95a7d8fbf399fd763b926ac80a7a9a01516d3b2053f1ec8b3966718b1a4b045
```

<!-- run: notes --demo apply $PLAN -->
```console
$ notes --demo apply c95a7d8fbf399fd763b926ac80a7a9a01516d3b2053f1ec8b3966718b1a4b045
note 1, revision 2: buy bread and milk
```

The agent loses its context and tries the same step again:

<!-- run: notes --demo apply $PLAN -->
```console
$ notes --demo apply c95a7d8fbf399fd763b926ac80a7a9a01516d3b2053f1ec8b3966718b1a4b045
refused: already_applied
  tried:   apply the plan c95a7d8fbf39 (write)
  cause:   this plan was applied before, and a plan runs once
  next:    make a new plan if you want the same write again
  retry:   no, the same call gives the same answer
$ echo $?
24
```

**Without it:** the agent writes at once, and the person finds out later. A second try writes a second time.

**Limit:** an agent that runs as the same system user can get around it. The README says
[what this protects from](../README.md#what-this-protects-from).

## A script that must decide what to do after an error

**Who:** an operations person with a job that runs every night.

The job must wait when there are too many calls, stop when the token expired, and tell a person when a right is missing.
It reads the exit status, or the field `retry`:

<!-- run: notes --demo=busy get 1 --json -->
```console
$ notes --demo=busy get 1 --json
{
  "code": "rate_limited",
  "service": "notes",
  "tried": "read the note 1",
  "cause": "too many calls",
  "next": "wait",
  "retry": "after_wait",
  "retry_after_seconds": 30,
  "service_code": "slow_down",
  "http_status": 429
}
$ echo $?
17
```

<!-- run: notes --demo=expired check -->
```console
$ notes --demo=expired check
refused: token_expired
  tried:   read the account of the token
  cause:   the token expired
  next:    make a new token
  retry:   only after the step above; the same call fails again now
$ echo $?
11
```

**Without it:** the job repeats every error in the same way, also those that never get better.

**Limit:** `candor` never repeats a call. The script decides.

## A write that a second person approves

**Who:** a team lead who is not at the computer where the program runs.

A small service of the team holds the token. An agent or a colleague sends it a plan, and the team lead signs an approval on
another computer. This is the part that applies it:

```go
	mux.HandleFunc("POST /apply", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Plan     *candor.Plan
			Approval *candor.Approval
		}
		if json.NewDecoder(r.Body).Decode(&in) != nil || in.Plan == nil {
			http.Error(w, "send a plan and an approval", http.StatusBadRequest)
			return
		}
		mine := cfg
		mine.Confirm = candor.ConfirmApproval{Approval: in.Approval, Verifier: people}
		client, err := notes.New(mine)
		if err != nil {
			answer(w, nil, err)
			return
		}
		n, err := client.Apply(r.Context(), in.Plan)
		answer(w, n, err)
	})
```

A plan without an approval does not run, and an approved plan runs once:

```go
	var plan candor.Plan // the agent asks for a plan
	_ = json.Unmarshal(post("/plan", map[string]string{"ID": "1", "Text": "buy bread"}), &plan)
	approval, _ := candor.NewApproval(candor.PlanOptions{}, &plan, "ana", private) // the person signs it elsewhere

	for _, a := range []*candor.Approval{nil, approval, approval} {
		var got struct{ Code, Text string }
		_ = json.Unmarshal(post("/apply", map[string]any{"Plan": plan, "Approval": a}), &got)
		fmt.Println(strings.TrimSpace(got.Code + " " + got.Text))
	}
	// Output:
	// not_confirmed
	// buy bread
	// already_applied
```

The whole service is in [examples/notes/service_test.go](../examples/notes/service_test.go).

**Without it:** the approval is a message such as "ok, do it". Nobody can prove which text it was for.

**Limit:** `candor` has no window and no message for the person. It has the signature, its check, and the program
`candor-approve` for a terminal.

## A program with a narrow job

**Who:** a hobby user whose home automation writes the shopping list, and must write nothing else.

Here a function gives the yes, and no person is asked:

```go
	shopping := candor.ConfirmFunc(func(_ context.Context, p *candor.Plan) (candor.Answer, error) {
		for _, c := range p.Changes {
			if !strings.HasPrefix(c.To, "buy ") {
				return candor.Answer{Reason: "this program writes only the shopping list"}, nil
			}
		}
		return candor.Answer{Yes: true}, nil
	})
```

```go
	for _, text := range []string{"buy bread", "call the bank"} {
		plan, err := client.PlanSet(ctx, "1", text)
		if err != nil {
			fmt.Println(err)
			return
		}
		note, err := client.Apply(ctx, plan)
		if r, ok := candor.AsRefusal(err); ok {
			fmt.Println(r.Code, "-", r.Cause)
			continue
		}
		fmt.Println(note.Body)
	}
	// Output:
	// buy bread
	// not_confirmed - the answer was no: this program writes only the shopping list
```

**Without it:** the rule is spread over the program, and a new command can forget it. Here each write goes through one
function.

**Limit:** the function sees the plan and nothing else. A rule about the right of the account belongs to the service.

## Work that stays open for some hours

**Who:** a person who prepares a change before lunch and decides after it.

The saved plans show what is open. A plan that is not wanted is closed:

<!-- run: notes --demo --plan-life 8h plan set 1 "buy bread for the weekend" -->
```console
$ notes --demo --plan-life 8h plan set 1 "buy bread for the weekend"
plan: notes set_note (nothing is written yet)
  as:          Demo full (full) at http://localhost
  target:      note 1
  change:      text: "buy milk" -> "buy bread for the weekend"
  valid until: 2030-01-02T20:00:00Z
  hash:        cafae5bcdefc0a4f1ec5361625eb67f25b2a10ab743679d7e7fc99b9f2bf112c
```

<!-- run: notes --demo plans -->
```console
$ notes --demo plans
cafae5bcdefc  ready      made 0s ago  set_note: note 1
```

<!-- run: notes --demo discard $PLAN -->
```console
$ notes --demo discard cafae5bcdefc0a4f1ec5361625eb67f25b2a10ab743679d7e7fc99b9f2bf112c
discarded: cafae5bcdefc0a4f1ec5361625eb67f25b2a10ab743679d7e7fc99b9f2bf112c
```

**Without it:** the prepared command stands in the history of a shell, and nobody knows if it ran, or if the note
changed since then.

**Limit:** plans are files on one computer. For several computers, give `candor.Guard` a `Ledger` of your own.
