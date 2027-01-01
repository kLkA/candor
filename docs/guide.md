# User guide

- [Installing](#installing)
- [Words](#words)
- [Your key](#your-key)
- [Approving a plan by hand](#approving-a-plan-by-hand)
- [Letting a tool ask you](#letting-a-tool-ask-you)
- [With docket](#with-docket)
- [With another tool](#with-another-tool)
- [Files on your computer](#files-on-your-computer)
- [When something does not work](#when-something-does-not-work)
- [Using the Rust library](#using-the-rust-library)
- [Completing with the Tab key](#completing-with-the-tab-key)
- [Updating and removing](#updating-and-removing)

## Installing

The installer puts the two programs of the newest release into `~/.local/bin` after a check of the SHA-256 checksum. If this folder
is not in your `PATH`, it prints the line to add. To read the script before you run it:

```sh
curl -fsSL https://raw.githubusercontent.com/kLkA/candor/main/install.sh -o install.sh
less install.sh
sh install.sh
```

## Words

A **plan** is a change that did not happen yet, as JSON: the service, the account, the target, the old and the new values, and a
time when it ends. Its **hash** is a number over all of it, so a plan that somebody changed no longer fits its hash.

An **approval** is your signed yes for one hash. It holds your name, the time and an end. It counts for no other plan, and it
ends with the plan or earlier. The tool that applies the plan remembers that it ran, so the same yes cannot start it twice.

## Your key

```sh
mkdir -p ~/.config/candor
candor-approve new ~/.config/candor/ana.key
```

This makes a private key in a new file that only you can read, and prints the public key. It never writes over a file. The
private key is what proves that a yes is yours: do not copy it into a repository, and do not send it to anybody. The programs
refuse a key file that others can open.

The key is an Ed25519 key in the PEM form, so `openssl genpkey -algorithm ed25519` makes one too.

A tool that accepts signed approvals needs your public key and a name for you. How you tell it is in the guide of the tool.
Use the same name with `--as`.

## Approving a plan by hand

```sh
candor-approve sign plan.json --key ~/.config/candor/ana.key --as ana --for 10m > approval.json
```

`sign` checks that the plan fits its hash and is not too old, shows it, and asks in the terminal. Only the word `yes` is a yes, and only when you type it after the question. Everything that you typed before it is dropped.
The question is asked on the terminal itself, so text in a pipe cannot answer it, and `candor-approve sign -` can read the plan
from the standard input.

Without `> approval.json` you see the approval itself:

<!-- run: plan.json -->
```console
$ candor-approve sign plan.json --key ana.key --as ana --for 10m
plan: jira add_comment (nothing is written yet)
  as:          Ana Demo (user acc-ana) at https://demo.example
  target:      DEMO-1: The export has no header row
  change:      new comment: (empty) -> "The fix is in version 1.4."
  valid until: 2030-01-02T13:00:00Z
  hash:        87d6606c9090104cc2bfd1c4f43d85e86593d4201f0e247ff3434a6960a43880

The plan also holds data for the tool, and it is not shown here.
  service: jira, add_comment
  as:      Ana Demo (user acc-ana) at https://demo.example
  target:  DEMO-1: The export has no header row
Apply this plan? Type yes: yes
{
  "plan": "87d6606c9090104cc2bfd1c4f43d85e86593d4201f0e247ff3434a6960a43880",
  "by": "ana",
  "at": "2030-01-02T12:00:00Z",
  "expires": "2030-01-02T12:10:00Z",
  "signature": "pRBCAdS4n9Yx3kHnA3nXvYkUHFl8gAhhM0hVQw0bGiHfUqvVNs0ZPBjH8vN0i4zq0m6mC2dT7cJkq6b8x1T1Ag=="
}
```

The tool accepts it for this one plan, and only until `expires`.

Read the lines `as`, `target` and `change`. They name the account, the thing that changes and the new value in full. Characters that
could hide something are shown as codes: a value with a colour code or a hidden character appears as `\x1b` or `\u202e`, and a
new line inside of a value never starts a line of the plan.

The service, the account and the target stand once more right above the question, because a long plan pushes its first lines off
the screen.

Most plans also hold data for the tool itself, the input of the write. It is not shown, and a line says that it is there. A tool such as
docket compares this data with the lines that you see, and refuses a plan that shows something else. candor cannot do that, because only the
tool understands the data. So sign plans only for tools that do it, and only when you know where the plan comes from.

Without `--for` the approval works until the plan ends. This way also works when the tool runs on another computer. If a program that runs under
your user is a real danger for you, keep the key on another computer or under another user, and send plans and approvals as files.

## Letting a tool ask you

For this you need two things. The first is a file `~/.config/candor/settings.json` with the public keys that count:

```json
{"approvers": {"ana": "EXdFq4tNAuDkrWGCyJLoV8v8xjcEFxYUI8bnHVW6iEs="}}
```

The second is a terminal in which you answer:

```sh
candor-approve wait --key ~/.config/candor/ana.key --as ana
```

It shows each plan that a tool gives to `candor-confirm`, one after the other, and asks you. Ctrl-C ends it. The tool itself can run without a terminal. `candor-confirm`
checks the signature of the answer against the public keys above, and tells the tool yes or no.

If nobody waits, `candor-confirm` says no at once, and the reason tells how to start. The plan stays open, so you
can start `candor-approve wait` and let the tool apply the same plan again.

## With docket

[docket](https://github.com/kLkA/docket) changes tasks in a task tracker, and it asks before each change. These steps need no account,
because `--demo` uses an invented tracker inside docket. Install both programs, then:

**1. Make the key,** and put the public key into the settings of candor:

```sh
mkdir -p ~/.config/candor ~/.config/docket
public=$(candor-approve new ~/.config/candor/ana.key)
echo "{\"approvers\": {\"ana\": \"$public\"}}" > ~/.config/candor/settings.json
```

**2. Tell docket to ask candor.** docket needs the full path of the program. This line writes a new file, so if you already have one,
change it by hand:

```sh
echo "{\"program\": \"$(command -v candor-confirm)\"}" > ~/.config/docket/settings.json
```

**3. Wait for plans** in a second terminal:

```sh
candor-approve wait --key ~/.config/candor/ana.key --as ana
```

**4. Change something** in the first one. The question appears in the second:

```sh
docket --demo plan comment DEMO-1 --text "The fix is in version 1.4."
docket --demo apply <hash>
```

docket can also take an approval that you signed by hand. For this it needs the public key itself, under `approvers` in
`~/.config/docket/settings.json`:

```json
{"program": "/home/ana/.local/bin/candor-confirm", "approvers": {"ana": "EXdFq4tNAuDkrWGCyJLoV8v8xjcEFxYUI8bnHVW6iEs="}}
```

```sh
docket --demo plan comment DEMO-1 --text "The fix is in version 1.4." --json > plan.json
candor-approve sign plan.json --key ~/.config/candor/ana.key --as ana --for 10m > approval.json
docket --demo apply <hash> --approval approval.json
```

## With another tool

Any tool can use `candor-confirm`. It starts the program without arguments and writes the plan as JSON to its standard input.
The exit status is the answer:

| Exit status | Meaning |
|---|---|
| 0 | yes |
| 1 | no. The first line of the output is the reason |
| 2 | the command line is wrong |

The tool must check itself that the plan was not changed after the yes, and that it runs once. A tool that uses the library gets
both from `apply`. A tool in another language makes a plan like this: all fields in the order below on one line without spaces,
`hash` empty, and `<`, `>`, `&`, U+2028 and U+2029 in texts as `\u003c`, `\u003e`, `\u0026`, `\u2028` and `\u2029`. The SHA-256 of
this text in hexadecimal digits is the hash.

```json
{
  "service": "notes",
  "account": {"id": "u1", "name": "Ana", "site": "https://notes.example"},
  "action": "set_note",
  "target": "note 1",
  "changes": [{"field": "text", "from": "buy milk", "to": "buy bread"}],
  "basis": {"revision": "1"},
  "payload": {"id": "1", "text": "buy bread"},
  "created": "2030-01-02T12:00:00Z",
  "expires": "2030-01-02T13:00:00Z",
  "nonce": "a text by chance",
  "hash": ""
}
```

`account` can have `kind` after `name`, and `warnings`, a list of texts, stands after `changes`. Both are left out when they are
empty. The names in `basis` are sorted. `payload` counts as it is written, so its text in the file and in the hash must be the same. It is for the tool alone, and the person does not see it. Everybody
can make a plan with a right hash, harmless `changes` and a harmful `payload`. So the tool must compare the two before it writes, and refuse a
plan whose `target`, `changes` or `warnings` do not show what the `payload` does.

## Files on your computer

| File | Content |
|---|---|
| the file of `candor-approve new` | your private key |
| `~/.config/candor/settings.json` | the public keys that `candor-confirm` accepts. If `/etc/candor/settings.json` exists, it is used instead |
| `~/.local/state/candor/waiting` | the plans that wait for an answer now, with their whole text. They are deleted after the answer |

The home folder comes from the user database of the system and not from the variable `HOME`, and no flag and no variable names another
place. So the script or the agent that starts a tool cannot choose who answers. The settings file and the folders above it must
belong to you or to root, and nobody else may be able to write there. The folder of the waiting plans must be yours alone.

## When something does not work

| Text | What to do |
|---|---|
| `nobody waits for plans` | start `candor-approve wait`, then apply the plan again |
| `there is no file ...settings.json with a public key` | make the settings of [candor](#letting-a-tool-ask-you) |
| `does not hold the public key of this private key` | the name of `--as` or the key is another one than in the settings |
| `can be opened by others` | the line names the `chmod` command that corrects it |
| `others can write to` | the same, for the settings or a folder above them |
| `the content of the plan does not match its hash` | the plan was changed after it was made. Make a new one |
| `there is no terminal to ask in` | run `candor-approve` in a terminal and not in a script |

`candor-approve` ends with 0 for a success, 1 for a failure or a no, and 2 for a wrong command line.

## Using the Rust library

| Crate | Content |
|---|---|
| `candor` | plans, confirmations, approvals, `apply`, saved plans, secrets, errors with a code |
| `candor-http` | HTTP calls that keep the token out of errors, with a trace and a fake server for tests |
| `candor-host` | the description of a tool and its dialogs, for a program that shows several tools. [docs/host.md](host.md) has the messages |

A tool makes a `Plan`, shows `plan.text()`, and gives the plan to `apply` with three things: a `Target` that reads the state again and
makes the write, a `Confirmer` that says yes or no, and a `Ledger` that remembers which plans ran. `apply` refuses a plan that was
changed, is too old, ran before, belongs to another account, or whose target changed, also when that happens while the person thinks.
`apply` does not look into the payload: the `Target` must refuse a plan that shows something else than its payload does.
[note.rs](../crates/candor/examples/note.rs) shows all of this in one file, and [library.md](library.md) has the rules and the reasons.

There are three confirmers: `ConfirmTerminal` asks in the terminal, `ConfirmProgram` asks a program such as `candor-confirm`, and
`ConfirmApproval` checks a signed approval. A function works too:

```rust
use candor::{Answer, Ctx, Plan, Result};

fn only_notes(_: &Ctx, plan: &Plan) -> Result<Answer> {
    Ok(if plan.action == "set_note" { Answer::yes() } else { Answer::no("only notes are allowed") })
}
```

An error is mostly a `Refusal`: a code from a [fixed list](refusals.md), what was tried, the cause, the next step, and if a retry
makes sense.

The crates come from the repository:

```sh
cargo add --git https://github.com/kLkA/candor candor
```

This function signs a plan for ten minutes:

```rust
use candor::{Approval, Plan, PlanOptions, PrivateKey, Result};

/// Signs a plan for ten minutes. Show it to the person first.
fn sign(plan: &Plan, key: &PrivateKey) -> Result<String> {
    println!("{}", plan.text());
    let options = PlanOptions { life: 10 * candor::text::MINUTE, ..PlanOptions::default() };
    Ok(Approval::sign(&options, plan, "ana", key)?.to_json().encode())
}
```

candor works on macOS and Linux, and not on Windows.

## Completing with the Tab key

`candor-approve` completes commands, flags and file names in bash, zsh and fish. Put this line into `~/.bashrc`; for zsh it is `source <(candor-approve completion zsh)`, after `compinit`:

```sh
eval "$(candor-approve completion bash)"
```

## Updating and removing

Run the installer again to update. It takes the newest version, `CANDOR_VERSION` names another one, and `CANDOR_INSTALL_DIR`
another folder:

```sh
curl -fsSL https://raw.githubusercontent.com/kLkA/candor/main/install.sh | CANDOR_VERSION=0.0.2 sh
```

A signed release can be checked with `gh attestation verify <archive> --repo kLkA/candor`.

To remove candor, first take `candor-confirm` out of the settings of each tool, because a tool whose program is missing makes no
change. Then delete the two programs with
`rm ~/.local/bin/candor-approve ~/.local/bin/candor-confirm`, and, if you do not need them any more, the [files](#files-on-your-computer).
