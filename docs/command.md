# The program

What every program has that is made with `candor/cli`. `notes` is the example client in `examples/notes`.

## Help, version and completion

`notes --help` lists the commands. `notes get --help` and `notes help get` explain one command with an example, and `notes plan`
lists the plan commands. Help always ends with 0 and runs nothing.

Each program has `--version` and `version`. They print one line such as `notes v0.0.1, commit 9d17213, go1.27, darwin/arm64`, and
with `--json` an object. They need no token and no service. Put that line into a report of an error.

`eval "$(notes completion bash)"`, or `source <(notes completion zsh)`, completes commands, flags and file names with the Tab key.
`notes completion fish` is there too. The script holds the list of the commands, so Tab starts no program and calls no service.

## See the requests

`--trace` prints each request to the service on the error output: the method, the path, the names of the parameters, the status,
the time, and if the same request makes sense again.

```text
trace: GET /rest/items/7?fields 200 84ms
trace: GET /rest/items/8?fields 429 31ms retry=after_wait wait=12s
trace: POST /rest/items 503 2.041s retry=check_first
```

It never holds the token, a header, a body or the value of a parameter. A path can hold an id. The base sends no request a
second time by itself, so `retry` is an advice for the caller. With `--json` each line is a JSON object with the key `trace`,
and a refusal comes after them. In Go it is the field `Trace` of `httpapi.Config`.

## Variables

Every program that is made with `candor/cli` reads these variables. `notes` is the example; a hyphen in the name of a program
becomes an underscore.

| Variable | Meaning |
|---|---|
| `NOTES_TOKEN_COMMAND` | command that prints the token, for example of a keychain |
| `NOTES_TOKEN` | the token itself |
| `NOTES_STATE_DIR` | folder for the plans, the same as `--state-dir` |
| `NOTES_PLAN_LIFE` | how long a new plan works, the same as `--plan-life` |
| `XDG_STATE_HOME`, `HOME` | where the folder for the plans is without the ones above: `$XDG_STATE_HOME/notes`, else `~/.local/state/notes` |

A program names its own variables in `cli.Program.Variables`, and they are in its help. `notes` has `NOTES_URL`, the address
of the service. `clitest.Variables` is a test that finds a variable that nobody documented.

The tests of the documents read one more: with `UPDATE_DOCS=1` they write the real output into the files.
