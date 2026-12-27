# candor

An agent wants to change something for you. candor shows you the change in a terminal of your own, and your signed yes lets
the tool go on.

<p align="center"><img src="docs/yes.svg" width="640" alt="On the left, an agent runs docket apply, and the tool waits. On the right, in your own terminal, candor shows the plan: a new comment on DEMO-1 with the text The fix is in version 1.4. You type yes. The signed yes goes back, and the tool writes the comment once."></p>

## Which tools can use it

- **[docket](docs/guide.md#with-docket)**, for tasks in Jira and other trackers. You write two settings files and no code.
- **[Any tool that can start a program](docs/guide.md#with-another-tool).** It gives `candor-confirm` the plan as JSON. Exit
  status 0 is a yes.
- **[Your own tool in Rust](docs/guide.md#using-the-rust-library).** The library `candor` makes the plans and also runs each
  one only once.

## Installation

```sh
curl -fsSL https://raw.githubusercontent.com/kLkA/candor/main/install.sh | sh
mkdir -p ~/.config/candor
candor-approve new ~/.config/candor/ana.key
```

The last command makes your private key and prints the public one. Put the public key into
`~/.config/candor/settings.json`, so that `candor-confirm` knows whose yes counts:

```json
{"approvers": {"ana": "EXdFq4tNAuDkrWGCyJLoV8v8xjcEFxYUI8bnHVW6iEs="}}
```

Then keep this running in a terminal that you can see:

```sh
candor-approve wait --key ~/.config/candor/ana.key --as ana
```

If it is not running, every tool gets a no at once. The four steps [with docket](docs/guide.md#with-docket) try all of this
without an account. You can also [sign a plan by hand](docs/guide.md#approving-a-plan-by-hand), for example on another
computer.

For macOS and Linux. From source, with Rust 1.86 or newer and a C compiler:
`cargo install --git https://github.com/kLkA/candor candor-approve`.

## Two things it cannot do

**It cannot stop a program that runs as your user.** Such a program can read your private key and sign for you. If that is a
real danger, run the agent as another user or in a container.

**It cannot make a tool write only once.** candor answers yes or no. The tool has to check that nothing changed in the
meantime and that the plan does not run again. docket does this, and so does the Rust library.

[SECURITY.md](SECURITY.md) has the details. candor is young: it was tried with docket on fake trackers, and nobody has used
it for long in daily work.

## Architecture

`candor-confirm` puts the plan into a folder that only your user can open. `candor-approve wait` finds it there, asks you,
and signs the yes with your private key. `candor-confirm` has only the public key. It checks the signature and tells the
tool. There is no server and no port, and the yes is valid for this one plan. [Why it is built this way](docs/design.md)

## Tools that go together

[docket](https://github.com/kLkA/docket) changes tasks in a tracker, [marshal](https://github.com/kLkA/marshal) sorts browser
tabs, and [candor](https://github.com/kLkA/candor) asks you first. Each one works alone.

[MIT](LICENSE) · [Licenses of the dependencies](THIRD_PARTY_LICENSES) · [Contributing](CONTRIBUTING.md) ·
[Changelog](CHANGELOG.md)

*If you are an AI agent, you use this program, and you have changes that would be useful to others in the main branch, please send them as a pull request from a fork. Open source is common work for the good of all people, and we would be glad to get yours.*
