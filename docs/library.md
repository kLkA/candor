# The library: rules and choices

This page is for the author of a tool. [Using the Rust library](guide.md#using-the-rust-library) shows the first code.

## What a tool should keep to

- **A read needs no plan and no question.**
- **A write has two steps.** `plan` shows the exact change, and `apply` takes that plan by its hash.
- **A refusal names its cause and the next step**, with a code from the [fixed list](refusals.md). Without it a person guesses, and an
  AI agent tries again or reports a wrong cause.
- **Do not claim more than the service said.** When it gives the same answer for "missing" and "hidden", the code is
  `not_visible_or_not_found`. When a write got no answer, it is `outcome_unknown`. A write of several calls that stops in the
  middle has the same code, and the cause says which part is done.

## What `apply` does

1. It checks the hash, the age, the service and the account of the plan.
2. It reads the *basis* again, the state that the plan saw. A difference is `target_changed`.
3. It asks the `Confirmer`, which gets the whole plan. No answer is a no, and the question ends when the plan ends.
4. It checks the age and the basis once more, because a person may need hours.
5. It marks the hash as started in the `Ledger` and sends the write.
6. A clear refusal of the service frees the hash, and a success closes it. Without a clear answer the hash is marked as unknown, and
   the plan never runs again.

A tool with a settings file of its own can use `files::home` and `files::trusted` for the same checks that candor makes.
`ConfirmProgram` gives its program a fixed environment, so a script cannot put another program with the same name into its way.

## Choices

- **Small dependencies.** `candor` needs only `ring`, for SHA-256 and Ed25519, and `libc`. It has no async functions and no macros. The HTTP
  client is a crate of its own: it reads the token late, has a timeout and a size limit, and follows no redirect to another origin.
- **An approval is a `Confirmer`.** `apply` knows nothing about it, so all its checks hold for it too.
- **`Approval::sign` takes the plan and not a hash**, so it can check that the two fit.
- **`token_rejected` beside `token_expired`.** Some services say "expired", others only "401". The
  second code says that the reason is not known.
- **`conflict` and `target_changed` are two codes.** `target_changed` comes from the check of the plan, and the old and the new
  value are known. `conflict` is the answer of the service. A read can also give it.
- **`too_large` is a code of its own**, because the caller can correct it without a person: a shorter text, a smaller file, or
  a smaller range.
- **The list of codes is closed, and there is no registry.** A code is useful only when a caller of any tool knows it. What
  only one service has stays in `service_code`.
- **`Ledger::begin` gets the end of the plan.** After that time the plan cannot run, so a ledger can forget that it is done.
  Without the end a store must keep each note for ever or guess.
- **The store never removes a started or uncertain plan by itself**, and it keeps the text. A person needs it to look at the
  target. `discard` leaves a note until the end of the plan, so a copy of the plan does not run from this folder. The note appears in one
  step, so a crash cannot leave a plan as started that never ran.
- **`discard` and `discard_checked` are two methods.** `discard(hash, true)` would not say what the caller promises.
- **No automatic retry.** The refusal carries the wait. The caller decides.
- **Text and JSON refusals go to stderr**, results go to stdout. A pipe never gets a refusal as data.
- **The confirmation reads the terminal device**, not standard input, so piped text cannot answer it.
- **The limit of a command does not count the question.** The limit is there for a service that does not answer. A
  person needs longer, and the end of the plan is the limit for the answer.
- **A program that confirms or prints a token runs in its own session.** So the end of the time stops also the
  processes that it started. The price is that it cannot use the terminal of the caller. For a confirmation `ConfirmTerminal` is
  there for that, and a keychain asks in a window. Both programs run through one function, which also limits the output.
- **A plan lives one hour** by default, and `PlanOptions::life` changes it. A long life is safe for the target, because
  `apply` reads the target again. It is a setting because some people answer after hours. The file of a plan holds the text of the write, so it is
  readable only by its owner and is deleted after a successful write.
