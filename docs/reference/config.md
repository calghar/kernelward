# Configuration reference

kernelward reads one YAML file, named by `--config` or `KERNELWARD_CONFIG`. Every key is optional, and a missing key keeps its default. An unknown key fails the load, so a typo stops startup instead of being ignored. A file with more than one YAML document also fails. [`deploy/config.example.yaml`](../../deploy/config.example.yaml) lists every key with its default.

Durations use Go syntax: `90s`, `15m`, `1h`.

## Full schema with defaults

```yaml
cluster: default
tetragon:
  targets: ["unix:///var/run/tetragon/tetragon.sock"]
  resolve_interval: 30s
  allow_insecure: false
  tls: {ca_file: "", cert_file: "", key_file: "", server_name: ""}
  allow: []
  deny: []
store:
  capacity: 20000
  retention: 1h
server:
  transport: stdio
  listen: 127.0.0.1:8080
  allowed_origins: []
  auth: {tokens_file: "", disabled: false}
context:
  profile: local
  max_response_tokens: 0
  max_tokens: 0
  limit: 0
  max_limit: 0
  since: 0s
  max_arg_chars: 0
  toolsets: []
log: {level: info, format: text}
```

## `cluster`

A label for the events this server holds. An event that carries a Tetragon cluster name keeps that name. `tetragon_overview` prints the label.

## `tetragon`

| Key | Default | Meaning |
|---|---|---|
| `targets` | `["unix:///var/run/tetragon/tetragon.sock"]` | Tetragon gRPC endpoints. At least one is required. |
| `resolve_interval` | `30s` | How often each `dns:///` target is resolved again. Must be positive. |
| `allow_insecure` | `false` | Allows plaintext gRPC to a TCP target that is not loopback. |
| `tls.ca_file` | `""` | CA bundle that verifies the agent certificate. Setting it turns TLS on for every TCP target. |
| `tls.cert_file`, `tls.key_file` | `""` | Client certificate and key for mTLS. Both or neither, and both need `ca_file`. |
| `tls.server_name` | `""` | Name checked against the agent certificate. |
| `allow`, `deny` | `[]` | Tetragon `Filter` objects sent with every `GetEvents` request. |

### Target forms

| Form | Example | Behaviour |
|---|---|---|
| `unix:///path` | `unix:///var/run/tetragon/tetragon.sock` | One stream over the local socket. Always plaintext, since Tetragon serves TLS on TCP only. |
| `host:port` | `10.0.0.5:54321` | One stream to one agent. |
| `dns:///name:port` | `dns:///kernelward-tetragon.kube-system.svc.cluster.local:54321` | One stream per A or AAAA record. A transient lookup failure keeps the current streams. A not-found answer removes them. |

Any other scheme fails at startup with the accepted forms in the message.

### Transport security rules

- Without `tls.ca_file`, plaintext is used for unix sockets and loopback addresses. Any other target needs `allow_insecure: true`, or startup fails with an error that names the target and `tetragon.tls`.
- With `tls.ca_file`, TCP targets use TLS 1.2 or later and verify the agent certificate against that CA only. A `unix://` target together with `tls.ca_file` fails at startup, since TLS does not apply to the socket.
- With `tls.server_name` empty, a `dns:///` target is verified against its DNS name, and a `host:port` target against its host.
- The certificate that the Tetragon Helm chart issues covers only `*.tetragon-grpc.cilium.io`. With that certificate, `server_name` must name a host under that domain, for example `kernelward.tetragon-grpc.cilium.io`. The [mTLS guide](../how-to/mtls-to-tetragon.md) shows the full setup.

### Request filters

`allow` and `deny` hold Tetragon `Filter` objects with protojson field names. kernelward passes them through unchanged as `GetEventsRequest.allow_list` and `deny_list`, so every field of the Tetragon filter works. Events removed this way never reach the buffer.

```yaml
tetragon:
  allow:
    - namespace: [prod]
  deny:
    - namespace: [kube-system]
```

The [Tetragon events documentation](https://tetragon.io/docs/concepts/events/) lists the filter fields.

## `store`

| Key | Default | Meaning |
|---|---|---|
| `capacity` | `20000` | Most events held. The oldest event is evicted first. Must be positive. |
| `retention` | `1h` | Events older than this are dropped by a sweep that runs every 30 seconds. Must be positive. |

The buffer lives in memory only. A restart starts empty.

## `server`

| Key | Default | Meaning |
|---|---|---|
| `transport` | `stdio` | `stdio` or `http` |
| `listen` | `127.0.0.1:8080` | HTTP listen address. Ignored on stdio. |
| `allowed_origins` | `[]` | Browser origins trusted for cross-origin requests, such as `https://app.example.com` |
| `auth.tokens_file` | `""` | File with one bearer token per line. Blank lines are ignored. An empty file fails startup. |
| `auth.disabled` | `false` | Allows a non-loopback `listen` without a tokens file, for a gateway that authenticates every request |

With `transport: http`, a `listen` address that binds beyond loopback needs `auth.tokens_file` or `auth.disabled: true`. An empty host such as `:8080` binds every interface, and a hostname other than `localhost` counts as non-loopback.

A tokens file always enforces authentication, also when `auth.disabled` is `true`. The file is read once at startup, so a changed token takes effect after a restart.

## `context`

| Key | Default | Meaning |
|---|---|---|
| `profile` | `local` | `local` or `cloud`. Sets the response budgets and the default toolsets. |
| `max_response_tokens` | `0` | Server ceiling for one response. Profile value: 2000 (`local`), 8000 (`cloud`). |
| `max_tokens` | `0` | Default per-call `max_tokens`. Profile value: 1200, 3000. Must not exceed the effective `max_response_tokens`. |
| `limit` | `0` | Default per-call row limit. Profile value: 10, 25. Must not exceed the effective `max_limit`. |
| `max_limit` | `0` | Largest `limit` a call may request. Profile value: 25, 200. |
| `since` | `0s` | Default look-back window, as a duration such as `30m`. Profile value: `15m`, `1h`. |
| `max_arg_chars` | `0` | Length at which process arguments are cut. Profile value: 120, 300. |
| `toolsets` | `[]` | Subset of `core`, `investigate` and `policy`. An empty list keeps the profile default. |

A zero value keeps the profile value, and a negative value fails validation. A set `max_response_tokens` or `max_tokens` must be at least 179, the smallest budget that holds a full header and `truncated:` line. The [context budget explanation](../explanation/context-budget.md) describes how a budget cuts a response.

## `log`

| Key | Default | Accepted values |
|---|---|---|
| `level` | `info` | `debug`, `info`, `warn`, `error` |
| `format` | `text` | `text`, `json` |

At `debug`, the server logs every tool call with its name, duration and error state, and every stream it opens.

## Migrate from v0.1.0-beta

The v0.1.0-beta configuration does not load in v1.0.0. Its keys map as follows.

| v0.1.0-beta key | v1.0.0 |
|---|---|
| `clusters[].address` | One entry in `tetragon.targets`. Use a `dns:///` target to reach every agent of a cluster. |
| `clusters[].name` | `cluster`. One server serves one cluster. |
| `clusters[].auth.type` | Removed. TLS is on when `tetragon.tls.ca_file` is set. |
| `clusters[].auth.tls.*` | `tetragon.tls.*`, same key names |
| `clusters[].auth.token`, `insecure_skip_verify` | Removed. Tetragon has no token auth. Plaintext to a remote agent needs `tetragon.allow_insecure`. |
| `clusters[].labels`, `timeout`, `priority` | Removed |
| `mcp.address` | `server.listen`, with `server.transport: http` |
| `mcp.security.allowed_origins` | `server.allowed_origins` |
| `mcp.security.enable_cors`, `trusted_proxies`, `rate_limit_rps`, `max_request_size_mb` | Removed |
| `events.buffer_size` | `store.capacity` |
| `events.retention_seconds` | `store.retention`, now a duration such as `1h` |
| `log.level` | `log.level` |

The `--stdio` flag of v0.1.0-beta became `--transport stdio`, which is also the default. The `/mcp/v1/*` REST paths and the `tetragon://` resources are gone. Clients call the [tools](tools.md) over stdio or at `/mcp`.
