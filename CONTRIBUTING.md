# Contributing to kernelward

Some changes need an issue and the maintainer's agreement first, as [GOVERNANCE.md](GOVERNANCE.md) lists. The [code of conduct](CODE_OF_CONDUCT.md) covers every participant.

## Setup

kernelward is a Go application, built with Go 1.27 or later. Tetragon API v1.8.0 sets that floor. Development also uses `make` and [`pre-commit`](https://pre-commit.com).

```bash
git clone https://github.com/calghar/kernelward
cd kernelward
pre-commit install
make test
```

`make test` runs the unit tests. A passing run needs no Tetragon agent, because the tests use a fake Tetragon gRPC server from `internal/testutil/`.

## Checks

```bash
make test
make lint
go test ./... -race -count=1
```

`make lint` runs `golangci-lint` v2. CI runs the same checks plus `govulncheck`, `helm lint` and the race detector, and a pull request needs a green run.

## Code conventions

- Logging uses `log/slog` with an injected `*slog.Logger`. No package-level logger.
- Errors wrap with `fmt.Errorf("verb noun: %w", err)`.
- kernelward is read-only against Tetragon. A change that calls a Tetragon write RPC is declined.
- A new tool, argument or config key follows the existing layout in `internal/tools/` and `internal/config/`, and ships with a test that names the behaviour it covers.
- Comments state the non-obvious reason in one or two lines and nothing more.

## Sign-off

Every commit carries a Developer Certificate of Origin sign-off, which states that the contributor has the right to submit the change under the project license. Git adds the line with `-s`:

```bash
git commit -s -m "fix: stop repeating page one on a cursor request"
```

The commit then ends with `Signed-off-by: Name <email>`. A pull request with an unsigned commit is not merged.

## Commit messages

Commits follow [Conventional Commits](https://www.conventionalcommits.org): `feat:`, `fix:`, `docs:`, `test:`, `refactor:`, `chore:`. The first line stays under 72 characters. A breaking change adds `!` after the type and explains the break in the body.

## Pull requests

- One change per pull request.
- Tests cover the new behaviour or the fixed defect.
- `CHANGELOG.md` has one line for the change under `Unreleased`, in Keep a Changelog form.
- Docs that describe the changed behaviour are updated in the same pull request.
- The diff holds no secrets, tokens or real cluster event data.

The [pull request template](.github/pull_request_template.md) repeats this list.

## Where to talk

- Bugs and feature requests: [GitHub issues](https://github.com/calghar/kernelward/issues).
- Questions and design discussion: [GitHub discussions](https://github.com/calghar/kernelward/discussions).
- Vulnerabilities: private reporting as described in [`SECURITY.md`](SECURITY.md), never an issue.
