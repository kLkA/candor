# Writes and confirmation

A plan shows the write, a person says yes, and it runs once. The commands here are real: a test runs them.

## The rules of a write

`candor.Apply` runs a plan only when all of this is true:

- the hash fits the content, and the plan is not too old, checked before and after the question;
- the same account applies it;
- it did not run before;
- the target is in the state that the plan was made for, checked before and after the question;
- the `Confirmer` said yes.

A plan works for one hour. Set `PlanOptions.Life` for another time, or use `--plan-life 8h` or the variable
`<PROGRAM>_PLAN_LIFE` of a program. The end is part of the hash, so nobody can make an existing plan live longer:

```go
plan, err := candor.NewPlan(candor.PlanOptions{Life: 8 * time.Hour}, draft, payload)
```

The question can stay open until the plan ends. `--timeout` of a program (2 minutes by default) covers only the calls
to the service, and the wait for the answer does not count. In Go, `candor.WithLimit` gives such a context. The time of
an ordinary `context.WithTimeout` also runs during the question.

A `Confirmer` is an interface with one method. `candor.ConfirmTerminal` asks a person on the terminal device,
`candor.ConfirmProgram` runs a program, `candor.ConfirmApproval` checks a signed approval, and `candor.ConfirmFunc` takes a function.

`candor.Store` keeps the plans in files, and each program has the commands for them:

<!-- run: notes --demo plan set 1 "buy tea" -->
```console
$ notes --demo plan set 1 "buy tea"
plan: notes set_note (nothing is written yet)
  as:          Demo full (full) at http://localhost
  target:      note 1
  change:      text: "buy milk" -> "buy tea"
  valid until: 2030-01-02T13:00:00Z
  hash:        6e5a07897395aa82a6bd428bc5cc5a835adb81a24442eb807cdc1afc66621915
```

<!-- run: notes --demo plans -->
```console
$ notes --demo plans
6e5a07897395  ready      made 0s ago  set_note: note 1
```

<!-- run: notes --demo discard $PLAN -->
```console
$ notes --demo discard 6e5a07897395aa82a6bd428bc5cc5a835adb81a24442eb807cdc1afc66621915
discarded: 6e5a07897395aa82a6bd428bc5cc5a835adb81a24442eb807cdc1afc66621915
```

A plan that never ran is deleted an hour after its end. So is the note that a plan is done. A plan that was started, or whose
result is not known, stays until a person looks at the target and runs `discard <hash> --checked`. A discarded plan never
runs from this state folder.

## Who confirms

The caller of a program is often an AI agent, so no flag and no variable chooses who confirms. A program that is made with
`candor/cli` takes a yes only from one of these:

1. **A person in the terminal.** The question goes to the terminal device, so text in a pipe cannot answer. In
   the plan a character that controls the terminal, changes the direction of the text or cannot be seen is shown as `\x1b`,
   `\u202e` or `\n`, so a value cannot hide a part of the plan or add a line to it.
2. **A program that the settings file names.**
3. **A signed approval**, when the settings file holds the public key of the person.

The settings file is `/etc/<program>/settings.json` when it exists, else `~/.config/<program>/settings.json`. The home folder
comes from the user database of the system, not from `HOME`. The file, the program in it and every folder above them must
belong to you or to root, and nobody else may write there. When that is not so, or when the file has an error, no write
runs.

### A program

The program gets the plan as JSON on standard input. Exit status 0 is a yes. Exit status 1 is a no, and the
first line of its output is the reason. Everything else is a no too. When the time ends, the program is stopped
together with the processes that it started. The program has no terminal, so it needs another way to ask, for example a
window or a message.

It gets only the variables `PATH` (`/usr/local/bin` and the folders of the system), `HOME`, `USER` and `LOGNAME`. The caller sets
the other ones, and they could change the answer. They can also hold the token. A program that needs more, such as
`DISPLAY` for a window on Linux, sets it itself.

The JSON holds the whole plan. That includes `payload`, the raw input of the write, with the full text of a message for
example. A program that writes logs or sends the plan to another service also sends this text.

### A signed approval

A person can approve later, and on another computer. The approval is a small JSON object with the hash of the plan, the
name of the person, two times and an Ed25519 signature. It counts for one plan, the plan runs once, and the approval ends
with the plan or earlier.

```sh
go install github.com/klka/candor/cmd/candor-approve@latest
```

<!-- session -->
```sh
candor-approve new ana.key                              # once; it prints the public key
notes --demo plan set 1 "buy bread" --json > plan.json  # the agent makes a plan
candor-approve sign plan.json --key ana.key --as ana --for 10m > approval.json   # the person reads it and signs
notes --demo apply <hash> --approval approval.json      # the agent runs it, once
```

The public key goes into the settings file:

```json
{
  "program": "/usr/bin/false",
  "approvers": {"ana": "EXdFq4tNAuDkrWGCyJLoV8v8xjcEFxYUI8bnHVW6iEs="}
}
```

A tool with several logins can take another program for one of them. An entry without a program asks in the terminal:

```json
{"program": "/usr/bin/false", "profiles": {"lab": {"program": "/usr/local/bin/ask-me"}, "work": {}}}
```

`program` is optional. `/usr/bin/false` always says no, so with it the signature is the only way. (On some Linux systems the
path is `/bin/false`.)

`candor-approve` ends with 0 for a success, 1 for a failure or a no, and 2 for a wrong command line. `new --json` prints the public
key as JSON, and an approval is always JSON.

In Go, `candor.NewApproval(candor.PlanOptions{}, plan, "ana", key)` makes an approval, and `candor.ConfirmApproval` checks it.
A signer that holds its key elsewhere, such as a phone, signs the bytes of `Approval.Message`. `candor.Verifier` is the
interface for another kind of signature.
