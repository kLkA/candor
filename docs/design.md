# Design

## The problem

A command line tool that talks to a remote service often fails with `error: not_found` or `HTTP 403`.
A person guesses what to do. An AI agent guesses too, and then it retries, or it reports a wrong cause.
Writes are worse: the caller sees what happened only after it happened.

## The rules

1. **A read is easy.** No confirmation and no plan.
2. **A write is never a surprise.** It has two steps. `plan` reads the target and shows the exact change.
   `apply` takes that plan by its hash, asks for a confirmation, and refuses when the target changed.
3. **A refusal explains itself.** It has one stable code from a fixed list, and it says what was tried,
   the cause, the next step, and if a retry makes sense.
4. **Do not claim more than the service said.** When a service gives the same answer for "missing" and
   "hidden", the code is `not_visible_or_not_found`. When a write got no answer, the code is
   `outcome_unknown`, because the write may have landed. A write of several calls that stops in the middle has the
   same code, and the cause says which part is done.

## The parts

| Part | Content |
|---|---|
| `candor` | `Refusal`, `Plan`, `Apply`, `Confirmer`, `Approval`, `Ledger`, `Store`, `Secret`, `Report` |
| `candor/httpapi` | an HTTP client: late read of the token, timeout, size limit, no redirect to another origin, no token in an error |
| `candor/cli` | commands, flags, text and JSON output, exit codes, the settings file for confirmations, the commands for saved plans |
| `candor/cmd/candor-approve` | makes a key, shows a plan and signs an approval |
| `candor/clitest` | runs the commands that stand in a Markdown file and compares the output |
| `examples/notes` | a complete third service in one small package; it proves that the base needs no change |

A tool is a Go library first. Its CLI calls only the exported API, and `--json` prints the types that
the API returns.

## One repository per tool

The base and each tool live in their own repositories. A part goes into the base only when at least two clients need it in
the same form. A consumer that needs one service downloads
one client and the base, and each tool has its own releases. The cost is one more step when the base changes:
release the base first, then raise its version in the tools. If the base starts to change with every
tool change, one repository is the better choice.

## Releases

The clients name a released version of the base in `go.mod`. A `replace` to a folder beside the repository would work only for
its author. To change the base and a client together, use a workspace file outside both repositories (`go work init ./candor
./client`).

## The write, step by step

1. `Plan`: read the target, check the rights, compute the change, save the state that was seen (the
   *basis*), and compute a SHA-256 hash over all of it.
2. `Apply`: check the hash, the age, the service and the account of the plan.
3. Read the basis again. A difference is `target_changed`.
4. Ask the `Confirmer`. It gets the whole plan. No answer is a no. The question ends when the plan ends.
5. Check the age and read the basis once more, because a person may need hours to answer.
6. Mark the hash as started in the `Ledger`, then send the write.
7. A clear refusal of the service frees the hash. A success closes it. No clear answer marks it
   as unknown, and the same plan never runs again.

There is a short gap between step 5 and step 6. The services have no "write only if unchanged" call
for these actions, so a change in that gap is not seen.

## Who may confirm

A flag or a variable that names the confirming program would be simple. But the caller sets both, so an AI agent could name
`/usr/bin/true` and confirm its own write.

- **The settings file is the only place.** `cli` looks for `/etc/<program>/settings.json`, then for
  `~/.config/<program>/settings.json`. The home folder comes from the user database, because the caller also sets `HOME` and
  `XDG_CONFIG_HOME`. Root can own the file in `/etc`, and it wins, so a file in the home folder cannot weaken it.
- **The owner and the mode of each folder above the file count too.** Who can write to a folder can replace a file in it.
- **A bad file stops every write.** To go on with the terminal would hide the error, and it would be weaker than what the
  person wrote.
- **The folder is a field of `cli.Env`, and not a flag.** The author of a program sets it in code, for a test or for a product
  with its own place.
- **The confirming program gets a fixed environment.** With the `PATH` of the caller a script could start another program with
  the same name, and that one could say yes.
- **There is one file for the program and the keys.** Two files would need the same check twice, and they answer the same
  question.

It protects from a mistake and from a program that follows the rules. It does not separate two programs of the same system
user. That needs a process of its own with the token and the ledger, and rules of the operating system that this library cannot
check. So the library gives the parts for such a service, and it does not try to be one.

## A signed approval

The person can be away from the computer, and then a terminal and a window are of no use.

- **An approval is a `Confirmer`.** `Apply` did not change. The checks of the age, the account and the target before and
  after the answer hold for it too, and the ledger lets the plan run once.
- **It is bound to the hash of the plan.** The hash covers the service, the account, the change and a nonce, so the
  approval needs none of them. A list of used approvals is not needed, because the plan itself runs once.
- **The signature covers fixed lines and not JSON.** JSON has many forms for the same value. The lines are the domain
  `candor approval v1`, the hash, the name, and both times in UTC. The values cannot hold a new line. The domain keeps a
  signature that the key made for another purpose from being an approval.
- **`NewApproval` takes the plan and not a hash.** So the signer checks that the hash fits the content that the person read.
- **Ed25519 is in the standard library**, its keys are short enough for a line in the settings, and `openssl` can write the
  same key file. `Verifier` is the place for another kind.
- **A bad approval is an error and not a no.** The plan stays usable, and the person can sign again.

The hash proves that a plan was not changed by accident. It does not prove who made it, because everybody can compute it. So
each client compares what a plan shows with its payload before the write, and refuses a plan that shows something else.

## The text of a plan

A plan can come from another computer, and a person decides after reading it. So `Plan.Text` treats every value as foreign.

- **Every value goes through `Line`.** It shows controls, marks of direction and characters without a width as `\x1b`,
  `\u202e` or `\n`. A tab is shown too, because it can move text out of its place.
- **The joiner and the picture sign of an emoji stay inside an emoji.** Everywhere else they are shown, also in the few scripts
  that use a joiner. There the text is harder to read, but nothing is hidden.
- **A value of several lines has a sign before each line**, and each line of the plan itself has its own name. So a value cannot
  look like the line with the hash.
- **A quote inside a value is `\"`**, so it cannot look like the end of the value.

## Decisions

- **`token_rejected` beside `token_expired`.** Some services say "expired", others only "401". The
  second code says that the reason is not known.
- **`conflict` and `target_changed` are two codes.** `target_changed` comes from the check of the plan, and the old and the new
  value are known. `conflict` is the answer of the service. A read can also give it.
- **`too_large` is a code of its own**, because the caller can correct it without a person: a shorter text, a smaller file, or
  a smaller range.
- **There is one function for a refusal**, `Refuse`. A client wraps it in five lines to add the name of its service. A second
  function in the base for that would be one more way to do the same.
- **The list of codes is closed, and there is no registry.** A code is useful only when a caller of any tool knows it. What
  only one service has stays in `service_code`.
- **`Ledger.Begin` gets the end of the plan.** After that time the plan cannot run, so a ledger can forget that it is done.
  Without the end a store must keep each note for ever or guess.
- **The store never removes a started or uncertain plan by itself**, and it keeps the text. A person needs it to look at the
  target. `Discard` leaves a note until the end of the plan, so a copy of the plan does not run from this folder. The note appears in one
  step, so a crash cannot leave a plan as started that never ran.
- **`Discard` and `DiscardChecked` are two methods.** `Discard(hash, true)` would not say what the caller promises.
- **The confirmers have one start of the name**: `ConfirmTerminal`, `ConfirmProgram`, `ConfirmApproval`, `ConfirmFunc`. So
  `candor.ConfirmProgram` and `cli.Program` are easy to tell apart.
- **No automatic retry.** The refusal carries the wait. The caller decides.
- **Text and JSON refusals go to stderr**, results go to stdout. A pipe never gets a refusal as data.
- **The confirmation reads the terminal device**, not standard input, so piped text cannot answer it.
- **The limit of a command does not count the question.** The limit is there for a service that does not answer. A
  person needs longer, and the end of the plan is the limit for the answer.
- **A program that confirms or prints a token runs in its own session.** So the end of the time stops also the
  processes that it started. The price is that it cannot use the terminal of the caller. For a confirmation `ConfirmTerminal` is
  there for that, and a keychain asks in a window. Both programs run through one function, which also limits the output.
- **A plan lives one hour** by default, and `PlanOptions.Life` changes it. A long life is safe for the target, because
  `Apply` reads the target again. It is a setting because some people answer after hours. The file of a plan holds the text of the write, so it is
  readable only by its owner and is deleted after a successful write.
