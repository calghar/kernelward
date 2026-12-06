# kernelward

Go application, not a library. An MCP server that gives LLM clients read-only access to Cilium Tetragon runtime-security events, process ancestry and tracing policies. Module `github.com/calghar/kernelward`, license Apache-2.0, maintainer `calghar`.

## Layout

```
cmd/kernelward/      subcommands (serve, healthcheck, version), flags, wiring, signals
internal/config/     Config struct, defaults, profiles, Load, Validate
internal/tetragon/   dialer (TLS rules), target parsing, DNS resolver loop, stream per agent, agent RPCs
internal/store/      Event, ring buffer, retention, Query, derived-field extraction
internal/tools/      one file per MCP tool, budget and render, cursor, toolsets, Register
internal/server/     MCP server construction, stdio run, HTTP handler (auth, origin, livez, readyz)
internal/testutil/   fake Tetragon gRPC server and event builders, test-only
deploy/              Helm chart, compose, systemd, kind, Tetragon values
```

Seven tools: `tetragon_overview`, `search_events`, `get_event`, `process_tree`, `summarize_activity`, `notable_activity`, `list_tracing_policies`.

## Commands

- `make test`
- `make lint`
- `go test ./... -race -count=1`
- `pre-commit run --all-files`

Go 1.27 is the floor, set by `cilium/tetragon/api` v1.8.0.

## Conventions

- Log with `log/slog` and an injected `*slog.Logger`, written to stderr.
- Errors wrap with `fmt.Errorf("verb noun: %w", err)`.
- The server never calls a Tetragon write RPC: no `AddTracingPolicy`, `DeleteTracingPolicy`, `Enable/Disable/ConfigureTracingPolicy`, `SetDebug`, `RuntimeHook` or sensor mutation.
- Tool names, arguments, config keys, CLI flags, Helm values and the image name are stable within a 0.x minor version. A change to one needs an issue first (`GOVERNANCE.md`).
- Config loads with `KnownFields(true)`, so an unknown key fails.
- Tool output is one text block. Tools register an input schema only.
- Ponytail applies to code: the smallest change that solves the task, no speculative abstraction. It never applies to tests, error paths or an approved requirement.
- Comments are one line, two at most, and state the non-obvious reason.
- Every commit has a `Signed-off-by` line (`git commit -s`) and a Conventional Commits subject.
- `CHANGELOG.md` gets one line under Unreleased in the same commit as a user-visible change.

## Specs and local files

`openspec/` holds the change specs and is gitignored through the `op*` pattern. It is never committed. `tmp/` is also local scratch.

Spec-first applies to a change that touches more than two files. Read `openspec/changes/<slug>/design.md` before editing the area it covers.

## Do not edit

`LICENSE` and the `v0.1.0-beta` tag.
