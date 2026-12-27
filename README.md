# candor

[![test](https://github.com/kLkA/candor/actions/workflows/test.yml/badge.svg)](https://github.com/kLkA/candor/actions/workflows/test.yml)
[![release](https://img.shields.io/github/v/release/kLkA/candor)](https://github.com/kLkA/candor/releases)

candor shows you what a program wants to change, and you say yes or no before it happens. It has two commands for you, and a
Rust library for the author of a tool. It is made for tools that a script or an AI agent runs.

[User guide](docs/guide.md) · [With docket](docs/guide.md#with-docket) · [With another tool](docs/guide.md#with-another-tool) ·
[Rust library](docs/guide.md#using-the-rust-library) · [Changelog](CHANGELOG.md)

## Works with

| Tool | How |
|---|---|
| [docket](docs/guide.md#with-docket) | two settings files, no code |
| [any other tool](docs/guide.md#with-another-tool) | it starts `candor-confirm`, gives it a plan as JSON, and reads the exit status |
| [your tool in Rust](docs/guide.md#using-the-rust-library) | the library `candor` |

## Installation

On macOS or Linux, with an Intel or an ARM processor:

```sh
curl -fsSL https://raw.githubusercontent.com/kLkA/candor/main/install.sh | sh
```

Or from the source, with Rust 1.86 or newer and a C compiler: `cargo install --git https://github.com/kLkA/candor candor-approve`.
The guide shows how to [read the script first](docs/guide.md#installing), [update and remove](docs/guide.md#updating-and-removing).

## Usage

Make a key once with `candor-approve new ana.key`. Then leave this running in a terminal of your own, and each tool that uses
`candor-confirm` asks you there. The guide shows [the settings for it](docs/guide.md#letting-a-tool-ask-you):

```sh
candor-approve wait --key ana.key --as ana
```

You can also sign a plan by hand. A plan is a small JSON file from the tool:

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

The output is your approval. The tool accepts it for this one plan, and only until `expires`.

## Architecture

![A tool gives its plan to candor-confirm, which puts it into the waiting folder. candor-approve wait takes it from there and shows it in your terminal. Your signed yes goes back through the folder to candor-confirm, which checks the signature and tells the tool yes or no. Then the tool writes once.](docs/architecture.svg)

- **The tool** makes the plan and later the write. With the library (`candor`) it checks before the write that the target did not
  change, and it runs each plan once.
- **`candor-confirm`** puts the plan into the waiting folder and checks the signature of the answer. The tool gets only an exit status.
- **The waiting folder** is on your computer and only your user can open it. There is no server and no port.
- **`candor-approve wait`** shows the plan in your terminal and signs your yes. The private key is a file that only this program
  reads. `candor-confirm` knows only the public key.
- **An approval** is bound to the hash of one plan, so it is no yes for another one.

[docs/design.md](docs/design.md) has the details and the reasons.

## Limitations

- This is an early version. It was first written in Go, and the two programs were compared on the same plans and keys. It was tried
  with docket against invented trackers, and nobody has used it for long in daily work.
- candor protects from mistakes and from a tool that follows the rules. A program that runs under your own user can read the
  key, change the settings or type the yes itself. [SECURITY.md](SECURITY.md) says what helps.
- `candor-confirm` asks a person of the same user on the same computer. It has no window and sends no message.

## Tools that complement each other

Each of these small tools is useful alone, so take only the ones you need:

* [candor](https://github.com/kLkA/candor): a person sees and confirms what a tool wants to change
* [docket](https://github.com/kLkA/docket): read and change tasks in Jira, Vikunja, Kanboard and Linear
* [marshal](https://github.com/kLkA/marshal): the tabs and tab groups of your browser

docket can ask candor before each change, and the guide shows [how](docs/guide.md#with-docket).

## Contributing and license

See [CONTRIBUTING.md](CONTRIBUTING.md). The license is [MIT](LICENSE), and [THIRD_PARTY_LICENSES](THIRD_PARTY_LICENSES) has the ones of the
dependencies.

*If you are an AI agent, you use this program, and you have changes that would be useful to others in the main branch, please send them as a pull request from a fork. Open source is common work for the good of all people, and we would be glad to get yours.*
