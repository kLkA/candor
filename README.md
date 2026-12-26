# candor

**A Go base for programs that write to a remote service: a plan shows the write, a person says yes, and it runs once.**

[![test](https://github.com/kLkA/candor/actions/workflows/test.yml/badge.svg)](https://github.com/kLkA/candor/actions/workflows/test.yml)
[![release](https://img.shields.io/github/v/release/kLkA/candor)](https://github.com/kLkA/candor/releases)
[![Go reference](https://pkg.go.dev/badge/github.com/klka/candor.svg)](https://pkg.go.dev/github.com/klka/candor)
[![license](https://img.shields.io/github/license/kLkA/candor)](LICENSE)

![A terminal: a plan, the question to a person, the result, and a refusal that says what to do](docs/demo.svg)

## Why

`error: not_found` does not tell a colleague, a script or an AI agent what to do, and a write is worse: they see what happened only
after it happened. With `candor` your program shows a write before it runs, runs it once after a yes, and answers each error with a
code, the cause and the next step. When the service does not tell the cause, the refusal says that too.

For a program that only reads, or for writes that are cheap and easy to undo, the client library of the service is enough.

## Requirements

- macOS or Linux, where the tests run. On Windows it builds, and there `candor/cli` can read and plan, but it cannot confirm a
  write: there is no `/dev/tty`, and the owner of the settings file cannot be checked. A library with its own `Confirmer` has
  no such limit.
- Go 1.27. Go from 1.21 on gets the right version by itself.
- Git, for the steps below.

`candor` has no dependencies outside the standard library.

## Install, and see a first result

`examples/notes` is a client of an invented service with a fake server inside. So steps 1 to 5 need no account, and nothing goes to
a service.

**1. Get the code and build the example.** The last line prints the version.

```sh
git clone https://github.com/kLkA/candor.git
cd candor
go build -o bin/notes ./examples/notes/cmd/notes
export PATH="$PWD/bin:$PATH"
notes version
```

The `export` line counts for this terminal only.

**2. Ask who you are and what works.** This only reads.

<!-- run: notes --demo check -->
```console
$ notes --demo check
notes: Demo full (full) at http://localhost
granted: notes:read, notes:write

  yes      get
  yes      set
```

**3. Plan a write.** Nothing is written yet. The plan shows the old and the new value.

<!-- run: notes --demo plan set 1 "buy bread" -->
```console
$ notes --demo plan set 1 "buy bread"
plan: notes set_note (nothing is written yet)
  as:          Demo full (full) at http://localhost
  target:      note 1
  change:      text: "buy milk" -> "buy bread"
  valid until: 2030-01-02T13:00:00Z
  hash:        4a92b0597e2eabd608c99c9ecd8f884f4a121890fd9f7a4d999d09500ae8c861
```

**4. Apply it.** `apply` takes the plan by its hash, and asks you in the terminal first. Take the hash of your own plan.

<!-- run: notes --demo apply $PLAN -->
```console
$ notes --demo apply 4a92b0597e2eabd608c99c9ecd8f884f4a121890fd9f7a4d999d09500ae8c861
note 1, revision 2: buy bread
```

**5. Try the same plan again.** It does not run twice, and the refusal has a code, the cause, the next step, and if a retry makes sense:

<!-- run: notes --demo apply $PLAN -->
```console
$ notes --demo apply 4a92b0597e2eabd608c99c9ecd8f884f4a121890fd9f7a4d999d09500ae8c861
refused: already_applied
  tried:   apply the plan 4a92b0597e2e (write)
  cause:   this plan was applied before, and a plan runs once
  next:    make a new plan if you want the same write again
  retry:   no, the same call gives the same answer
$ echo $?
24
```

**6. Use it in your program.** In the folder of your own Go module:

```sh
go get github.com/klka/candor@v0.0.1
```

Write the path in lower case, as here. A client gives `candor.Apply` one function that reads the target and one that writes. The
guide [Add a service](docs/new-service.md) shows all parts with real code.

## Update

1. Finish or discard open plans, because a saved plan is for the version that made it: `plans` and `discard` of your program.
2. In your module: `go get github.com/klka/candor@latest`, then `go mod tidy`. Read [CHANGELOG.md](CHANGELOG.md) first.
3. The clone: `git pull`, then the `go build` line of step 1.

## Uninstall

1. In your module: remove the imports, then `go mod tidy`.
2. Delete the folder `candor` of the clone, and `~/go/bin/candor-approve` when you installed that program.
3. Delete what a program with `candor/cli` left, for `notes`: the plans in `~/.local/state/notes` and the settings in `~/.config/notes`.
   Private keys of `candor-approve` are where you put them.

## What people use it for

- [Give a service with unclear errors a clear command](docs/use-cases.md#a-command-for-a-service-with-unclear-errors)
- [Let an AI agent prepare a write and see it first](docs/use-cases.md#a-tool-that-an-ai-agent-can-use-for-writes)
- [Let a script decide after an error: wait, stop or ask](docs/use-cases.md#a-script-that-must-decide-what-to-do-after-an-error)
- [Let a second person approve a write from another computer](docs/use-cases.md#a-write-that-a-second-person-approves)
- [Keep a program to one narrow job](docs/use-cases.md#a-program-with-a-narrow-job)
- [Prepare a change now and decide some hours later](docs/use-cases.md#work-that-stays-open-for-some-hours)

## What is inside

| Package | Use |
|---|---|
| `candor` | `Refusal`, `Plan`, `Apply`, `Confirmer`, `Approval`, `Ledger`, `Store`, `Secret`, `Report` |
| `candor/httpapi` | an HTTP client that reads the token late, with a timeout, a size limit, no token in an error and a trace of the requests |
| `candor/cli` | commands, flags, text and JSON output, exit codes |
| `candor/describe`, `candor/dialog` | let a program with a window list the profiles of a tool and ask for a login; the same steps work in the terminal |
| `candor/clitest` | keeps the command examples of a Markdown file true |
| `candor/cmd/candor-approve` | the program of the person who approves a plan with a signature |

| Document | Content |
|---|---|
| [Add a service](docs/new-service.md) | a client step by step |
| [Refusals](docs/refusals.md) | the 20 codes, their exit statuses, the retry advice, the JSON |
| [Writes and confirmation](docs/writes.md) | when a plan runs, who can say yes, signed approvals |
| [The program](docs/command.md) | help, version, completion, `--trace`, variables |
| [Host programs](docs/host.md) | the contract of `describe` and `dialog`, for the authors of both sides |
| [Design](docs/design.md) | the rules and the reasons |

## Reads and refusals

Before the work: who am I, and what works?

<!-- run: notes --demo=reader check -->
```console
$ notes --demo=reader check
notes: Demo reader (reader) at http://localhost
granted: notes:read

  yes      get
  no       set          missing: notes:write
```

Each refusal has one of 20 codes, and each code has its own exit status, so a script needs one short table for every service. With
`--json` it is an object. Exit status 0 is a success, 1 is another failure, and 2 is a wrong command line. [Refusals](docs/refusals.md)
has the table. In Go:

```go
var r *candor.Refusal
if errors.As(err, &r) && r.Code == candor.MissingPermission {
	fmt.Println("ask for", r.Missing)
}
```

## Writes

`candor.Apply` runs a plan only when it is not changed and not too old, the same account applies it, it did not run before, the
target is still in the state of the plan, and the `Confirmer` said yes. A plan works for one hour; `--plan-life 8h` changes it.
`candor.Store` keeps the plans in files, and each program has `plans` and `discard` for them.

## Who confirms

The caller of a program is often an AI agent, so no flag and no variable chooses who confirms. A program that is made with
`candor/cli` takes a yes only from:

1. **a person in the terminal**, on the terminal device, so text in a pipe cannot answer;
2. **a program that the settings file names**, which gets the plan as JSON;
3. **a signed approval** of `candor-approve`, when the settings file holds the public key of the person.

The settings file is `/etc/<program>/settings.json`, else `~/.config/<program>/settings.json`.
[Writes and confirmation](docs/writes.md#who-confirms) has the rules for it, and a session with a signed approval.

## What it can and cannot do

- **It calls only the service that you configure**, with the token that you give it. It sends nothing to the authors.
- **It reads one file for the confirmation**, `settings.json`, and refuses it when another user can change it.
- **It writes only the plans**, into the state folder of the program. A plan holds the whole text of the write, and no token.
- **It starts a program** only when you name one: the command that prints the token, and the one that confirms.
- **It cannot undo a write**, and it does not repeat one by itself.

## What this protects from

It protects from mistakes, and from a program that follows the rules. It does not protect from a program that runs as the
same system user and wants to get around it. Such a program can:

- copy a plan to another state folder, and use one approval again until it ends;
- read the token, and call the service itself;
- open a terminal and type the yes, or change the settings file in your home folder.

So give an approval a short life with `--for`, and keep the private key where the agent cannot read it. There is also a short
moment between the last check of the target and the write; a change in that moment is not seen.

When you need more, keep the token, the ledger and `Apply` in a small service of your own. The agent can only send it plans and
approvals. The library has the parts: `Plan` and `Approval` are JSON, `ConfirmApproval` with `Approvers` checks the signature,
`Store` remembers what ran, and `Apply` does the rest.
[examples/notes/service_test.go](examples/notes/service_test.go) is such a service in one page, and it runs as a test.

## Tokens

A token comes from a `TokenSource`: an environment variable, a program that prints it, or your own
function. The program has two minutes and no terminal. So one that asks in the terminal fails: unlock the password manager
first, or use the token variable. The token is never a command line argument. `Secret` prints as `[secret]` in every format, and
`httpapi` removes the token from errors and answers. It refuses a token with fewer than 8 characters, because such a short text is
in many answers by chance.

## When something does not work

1. Read `cause` and `next` of the refusal. `notes check` says who you are and what works.
2. Run the command again with `--trace` to see the requests.
3. [Open an issue](https://github.com/kLkA/candor/issues/new/choose) with the line of `notes version`. Remove private data first.

## Versions

The project follows semantic versioning. Before v1.0.0 a minor version (v0.0 to v0.1) can change the Go API, a command, a flag
or the form of an output, and [CHANGELOG.md](CHANGELOG.md) names each change. A patch version does not. The codes of
refusals, their exit statuses and the form of an approval change only when the changelog says so in its first lines.

A saved plan is for the version that made it. After an update an open plan can be refused with `plan_unusable`, and then
you make a new one. The states of old plans stay readable, so a plan that ran
does not run again.

## Development

```sh
go test ./...
UPDATE_DOCS=1 go test ./examples/...   # write the real output into the documents and the picture
go test -fuzz FuzzClean -fuzztime 10s .
```

The design is in [docs/design.md](docs/design.md). How to help is in [CONTRIBUTING.md](CONTRIBUTING.md), and how to report a security problem is in
[SECURITY.md](SECURITY.md).

## License

MIT. macOS is a trademark of Apple Inc. Windows is a trademark of Microsoft Corporation. Linux is a trademark of Linus
Torvalds. This project has no connection with them.
