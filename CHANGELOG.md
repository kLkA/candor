# Changelog

The form follows [Keep a Changelog](https://keepachangelog.com), and the versions follow semantic versioning. What can
change before v1.0.0 is in the README under "Versions".

## Unreleased

- `describe` and `dialog`: a program that shows several tools to a person can list the profiles of a tool and ask for a login in its own window.
  `cli.DescribeCommand` and `cli.DialogCommand` add the two commands, `dialog.Ask` asks the same steps in the terminal, and `dialogtest` is a
  host for tests. [docs/host.md](docs/host.md) has the contract.
- The settings file can name another program that confirms for each profile, under `profiles`. `cli.Call.ConfirmerFor` uses it.
- `cli.Command.Waits`: `--timeout` does not end a command that waits for a person.

## 0.0.1 - 2026-12-26

The first version.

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
