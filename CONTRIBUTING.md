# Contributing

Open an issue before a large change. A small correction can come as a pull request at once.

## Before a pull request

You need Rust 1.86 or newer with `rustfmt` and `clippy`, a C compiler for the crate `ring`, and Python 3.9 or newer.

```sh
cargo fmt --all --check
cargo clippy --workspace --all-targets --all-features --locked -- -D warnings
cargo test --workspace --all-features --locked
python3 tests/install.py
cargo build --locked && python3 tests/documents.py
shellcheck install.sh tests/with-docket.sh
```

- Write the test first, and see it fail.
- The tests of the completion ask bash, zsh and fish, and skip a shell that is not installed. `REQUIRE_SHELLS=1` makes that a
  failure, as in CI.
- The examples in the documents are real output. `tests/documents.py` runs them and names each difference. It also checks the links, the
  version, the commands and the Rust code in the documents.
- [tests/with-docket.sh](tests/with-docket.sh) runs the steps of the guide with docket and its invented tracker. It writes settings into the
  home folder, so it runs only in a container or on another computer for tests. candor does not depend on docket, and nothing else needs it.
- The version stands in `Cargo.toml`, once for all crates. `tests/documents.py` names the other files that must follow.
- After a change of the dependencies run `cargo fetch --locked` and `python3 tests/licenses.py --write`.
- Add a line to [CHANGELOG.md](CHANGELOG.md) when a user can see the change.
- The list of refusal codes is closed. A new code needs a cause that several services have.
- The form of a plan and of an approval is used by other programs, so it does not change.
- Do not put a real token, key, name or address into a test. Use invented data.

Your contribution is under the MIT license of this project.
