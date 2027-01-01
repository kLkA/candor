# Changelog

The form follows [Keep a Changelog](https://keepachangelog.com), and the versions follow semantic versioning. Before 0.1.0 every version
can change a command or the library, and this file names each change.

## Unreleased

- `candor-approve completion bash`, `zsh` or `fish` prints a script that completes commands, flags and file names with the Tab key.
- `candor-confirm version --json` prints the version as an object, as `candor-approve version --json` does.
- `candor-confirm help version` and `candor-confirm version --help` print the help. They ended with exit status 2 before.
- [Refusals](docs/refusals.md#exit-status) names every exit status, also the ones that a program can use for itself. No number changed.

## 0.0.2 - 2026-12-27

The first public version. candor moved from Go to Rust.

- `candor-confirm` is new. A tool that asks a program before a write, such as docket, can name it in its settings.
- `candor-approve wait` is new. It shows the plans that tools give to `candor-confirm`, and sends the signed answer.
- `candor-approve new`, `sign` and `version` work as before. Plans, keys, approvals and saved plans of 0.0.1 work too.
- `candor-approve` refuses a key file that is a link, that others can open, or that belongs to another user.
- `candor-approve version --json` has the key `rust` in place of `go`.
- The question shows the service, the account and the target again right above the answer, and says when a plan holds data that is not shown.
- A yes that was typed before the question does not count.
- The sign that makes a picture (U+FE0F) is shown as a code when it does not follow a picture or belong to a key such as 1️⃣.
- An installer for macOS and Linux, and a release with checksums and an attestation for four kinds of computer.
- The library is in the crates `candor`, `candor-http` and `candor-host`. `candor-host` describes a tool and its dialogs to a program that
  shows several tools. [docs/host.md](docs/host.md) has the messages.
- `ConfirmProgram` always gets the whole environment for its program from the caller, so it passes on no variable by accident.
- Not in this version: the frame for the commands of a program (`cli`), the tests for documents (`clitest`) and the example `notes`.

## 0.0.1 - 2026-12-26

The first version, in Go. It was not public.

- Refusals with a closed list of 20 codes, their exit statuses and a retry advice.
- Plans with a hash, an end and a basis, and `Apply`, which runs a plan once.
- Confirmation in a terminal, by a program that the settings file names, or by a signed approval. The program
  `candor-approve` signs one.
- A plan for a person shows every control, every character that cannot be seen and every new line of a value.
- `Store`: plans in files, with a list and a safe way to discard one.
- `httpapi`: an HTTP client that keeps the token out of errors and answers.
- `--trace` and `httpapi.Config.Trace`: each request with its status, its time and a retry advice, without texts and token.
- `cli`: commands, flags, text and JSON output, and the commands `apply`, `plans` and `discard`. A settings file says who
  confirms.
- `--version` and `version` of each program and of `candor-approve`: version, commit, Go version and system, also as JSON.
  `cli.Program.Version` names the release, so a build from a checkout has it too.
- `<program> <command> --help` and `help <command>` show one command with its flags and an example (`Command.Example`), and
  `clitest.Help` tests it.
- `<program> completion bash`, `zsh` or `fish`: a script that completes commands, flags and file names.
- One meaning of the exit status: 0 success, 1 failure, 2 wrong command line, also in `candor-approve`.
- `clitest`: tests that keep the commands of a Markdown file true and find a variable that no
  document names, draw a picture of a terminal, and check that the Go code of a document is code that compiles.
