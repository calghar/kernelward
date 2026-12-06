# CLI reference

This page describes the `kernelward` binary at v0.2.0. The [configuration reference](config.md) covers the YAML file that `--config` names.

## Synopsis

```text
kernelward [serve] [--config f] [--transport stdio|http] [--listen addr] [--tetragon target]...
                   [--profile local|cloud] [--log-level l] [--log-format text|json]
kernelward healthcheck [--url u]
kernelward version
```

`serve` runs when the first argument is absent or starts with `-`. Any other first word that is not a subcommand prints the usage and exits with status 2.

## `serve`

`serve` loads the configuration, connects to the Tetragon agents and serves MCP on the selected transport until it receives `SIGINT` or `SIGTERM`.

| Flag | Overrides | Accepted values |
|---|---|---|
| `--config` | | Path to a YAML file. Without it, `KERNELWARD_CONFIG` names the file. Without both, the built-in defaults apply. |
| `--transport` | `server.transport` | `stdio` or `http` |
| `--listen` | `server.listen` | A `host:port` address for the HTTP transport |
| `--tetragon` | `tetragon.targets` | One target per flag: `unix:///path`, `host:port` or `dns:///name:port`. Repeat the flag for several targets. The flags replace the whole list from the file. |
| `--profile` | `context.profile` | `local` or `cloud` |
| `--log-level` | `log.level` | `debug`, `info`, `warn` or `error` |
| `--log-format` | `log.format` | `text` or `json` |

Only flags given on the command line override the file. An unset flag leaves the file value or the default in place. Validation runs after the flags apply, so a flag can repair or break a file setting.

Logs always go to stderr. On the stdio transport, stdout carries only JSON-RPC messages.

A configuration error stops the process before any connection opens. Two examples from v0.2.0:

```text
$ kernelward serve --transport http --listen 0.0.0.0:8080
kernelward: invalid config: server.listen "0.0.0.0:8080" is not loopback: set server.auth.tokens_file, or server.auth.disabled: true when a gateway authenticates
```

```text
$ kernelward serve --tetragon 10.0.0.5:54321
time=... level=ERROR msg="kernelward stopped" err="tetragon target \"10.0.0.5:54321\" is not a unix socket or loopback address: set tetragon.tls.ca_file for TLS, or tetragon.allow_insecure: true to accept plaintext"
```

## `healthcheck`

`healthcheck` sends one `GET` request and exits 0 when the answer is HTTP 200. Any other status, a connection error or a 5 second timeout exits 1. The container image uses it as its `HEALTHCHECK`, since the distroless base has no shell or `curl`.

| Flag | Default |
|---|---|
| `--url` | `http://127.0.0.1:8080/livez` |

```text
$ kernelward healthcheck --url http://127.0.0.1:8080/readyz
kernelward healthcheck: get http://127.0.0.1:8080/readyz: status 503
```

## `version`

`version` prints the build version and exits 0. A release build prints the tag without the leading `v`, for example `0.2.0`. A build without `-ldflags "-X main.version=..."` prints `dev`.

## Environment

| Variable | Effect |
|---|---|
| `KERNELWARD_CONFIG` | Config file path when `--config` is absent |

No other environment variable changes the behaviour of `kernelward`.

## Exit status

| Status | Meaning |
|---|---|
| 0 | Clean shutdown, a successful `healthcheck`, `version`, or `--help` |
| 1 | Invalid configuration, a startup failure, a transport error or a failed `healthcheck` |
| 2 | Unknown subcommand or an unparseable flag |

## HTTP endpoints

With `--transport http` the server listens on `server.listen` and serves three paths.

| Path | Auth | Response |
|---|---|---|
| `/mcp` | Bearer token when `server.auth.tokens_file` is set | Stateless MCP Streamable HTTP |
| `GET /livez` | None | `200 OK` while the process runs |
| `GET /readyz` | None | `200 OK` when at least one Tetragon event stream is open and its agent answered `GetVersion` or sent an event, otherwise `503 Service Unavailable` |

A request to `/mcp` without a valid token gets `401` and a `WWW-Authenticate: Bearer realm="kernelward"` header. A cross-origin browser request from an origin outside `server.allowed_origins` gets `403`. The [security model](../explanation/security-model.md) describes both checks.

The listener speaks plain HTTP. TLS for clients terminates at a reverse proxy, an Ingress or a Gateway in front of the server.

## Make targets

The repository `Makefile` wraps the build and the checks. `make help` lists them.

| Target | Action |
|---|---|
| `build` | Builds `bin/kernelward` with the version from `git describe` |
| `test` | `go test ./... -race -count=1` |
| `lint` | `golangci-lint` v2.15.0 |
| `fmt` | Formats the code through `golangci-lint fmt` |
| `vuln` | `govulncheck` v1.10.0 |
| `tidy-check` | Fails when `go mod tidy` would change `go.mod` or `go.sum` |
| `image` | Builds the container image, tagged `kernelward:dev` unless `IMAGE` is set |
| `helm-lint` | `helm lint` and `helm template` on `deploy/helm/kernelward` |
| `chart-config-check` | Renders the chart with each `ci/*-values.yaml` and checks that `bin/kernelward` starts on the rendered config and answers `/livez`. Needs `yq`, `openssl` and a free port 8080. |
| `kind-up` | Creates a kind cluster with Tetragon 1.8.0 and kernelward, as the [kind tutorial](../tutorials/first-run-on-kind.md) describes |
| `kind-down` | Deletes the kind cluster |
| `release-check` | `goreleaser check` on `.goreleaser.yaml` |
| `clean` | Removes `bin`, `dist` and `coverage.out` |

The `Makefile` exports `GOTOOLCHAIN=go1.27.4`, so an older local Go downloads that toolchain on first use.
