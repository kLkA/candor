# Contributing

Open an issue before a large change. A small correction can come as a pull request at once.

## Before a pull request

You need Go 1.27. Go from 1.21 on gets the version of `go.mod` by itself.

```sh
gofmt -l .        # prints nothing
go vet ./...
go test -race ./...
golangci-lint run # version 2.14
```

CI also runs `govulncheck`, which looks for known weaknesses in Go and in the dependencies.

- Write the test first, and see it fail.
- The tests of the completion ask bash, zsh and fish, and skip a shell that is not installed. `REQUIRE_SHELLS=1` makes that a
  failure, as in CI.
- The examples in the documents and the picture `docs/demo.svg` are real output. After a change of an output run `UPDATE_DOCS=1 go test ./examples/...` and read
  the difference.
- The version stands in `version.go`. A test names the other files that must follow.
- Add a line to [CHANGELOG.md](CHANGELOG.md) when a user can see the change.
- The base has no dependency outside the standard library. This stays so.
- A part goes into the base only when two clients need it in the same form. Say in the pull request which ones.
- The list of refusal codes is closed. A new code needs a cause that several services have.
- Do not put a real token, name or address into a test. Use invented data.

Your contribution is under the MIT license of this project.
