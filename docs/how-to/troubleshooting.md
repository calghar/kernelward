# Troubleshoot kernelward

Each entry starts with what you see, then the cause and the fix. Run kernelward with `--log-level debug` to log every stream it opens and every tool call.

## Startup fails

### `field ... not found in type config...`

```text
kernelward: parse config bad.yaml: yaml: unmarshal errors:
  line 2: field target not found in type config.Tetragon
```

The config file has a key that does not exist. kernelward rejects unknown keys on purpose. Compare the key with the [configuration reference](../reference/config.md). Here, `target` should be `targets`.

### `server.listen ... is not loopback`

The HTTP transport is bound beyond loopback without a tokens file. Set `server.auth.tokens_file`, or `server.auth.disabled: true` when a gateway authenticates every request. In Helm, set `auth.existingSecret` or `auth.disabled`.

### `tetragon target ... is not a unix socket or loopback address`

kernelward refuses plaintext gRPC to a remote agent. Configure TLS as in the [mTLS guide](mtls-to-tetragon.md). On a test cluster, `tetragon.allow_insecure: true` (Helm: `tetragon.allowInsecure: true`) accepts plaintext.

### The systemd service exits right after start

Run `journalctl -u kernelward -n 20` and match the error with the sections above. The shipped unit passes `--transport http`. A unit edited to drop that flag, with no `server.transport: http` in the config, starts on stdio, reads end of input from systemd and stops. Restore the flag as the [systemd guide](deploy/systemd.md) shows.

## No agent connects

`/readyz` returns `Service Unavailable`, and `tetragon_overview` shows `error=` on agent lines or no agent lines at all.

- `connection refused`: Tetragon serves gRPC only on its unix socket. Set `tetragon.grpc.address` to `0.0.0.0:54321` in the Tetragon chart, as `deploy/tetragon-values/` does.
- No `tetragon agent added` line in the log: the discovery Service has no endpoints. Check it with `kubectl -n kube-system get endpoints kernelward-tetragon`. An empty list means the selector does not match the Tetragon pods, or Tetragon runs in another namespace than `tetragon.discovery.namespace`.
- `i/o timeout`: the NetworkPolicy or a cloud firewall blocks port 54321. Set `networkPolicy.tetragonCIDRs` to the node CIDR, and open 54321 between nodes.
- `certificate is valid for *.tetragon-grpc.cilium.io, not ...`: the server name is missing. Set `tetragon.tls.serverName` (config: `tetragon.tls.server_name`) to `kernelward.tetragon-grpc.cilium.io`.
- `certificate required` or `bad certificate`: Tetragon requires a client certificate and the one presented is missing or signed by another CA. Issue it from the same cert-manager issuer as Tetragon.

## The client cannot connect

- `401 Unauthorized`: the request has no token, or a token that is not in the file. The header must read `Authorization: Bearer <token>`. A token added to the file takes effect after a restart.
- `403` with `cross-origin request detected`: the request came from a browser page on another origin. Add that origin to `server.allowed_origins`.
- A stdio client shows the server as failed: read the client's log for kernelward's stderr. Claude Desktop writes it to `mcp-server-kernelward.log`. A startup error from the sections above appears there.

## A tool is missing

`list_tracing_policies` is in the `policy` toolset, which the `local` profile leaves out. Use `--profile cloud`, or set `context.toolsets: [core, investigate, policy]`. The startup log line lists the registered tools.

## Searches return nothing

1. Check that Tetragon sees events. Run `kubectl -n kube-system exec ds/tetragon -c tetragon -- tetra getevents -o compact` and stop it with Ctrl-C.
2. Check the window. The default `since` is 15 minutes (`local`) or 1 hour (`cloud`). The header field `buffer=` shows what the buffer holds, and `buffer=empty` means no event arrived.
3. Check `tetragon.allow` and `tetragon.deny`. Events they remove never reach kernelward.
4. Check retention. Events older than `store.retention` (default `1h`) are gone, and a restart empties the buffer.

## A page request fails with `cursor: issued by another kernelward instance`

```text
cursor: issued by another kernelward instance or before a restart; repeat the call without cursor
```

The cursor came from another replica, or from this server before it restarted. Repeat the call without `cursor`. With `replicaCount` above 1, a page request can land on any replica. The chart default `replicaCount: 1` gives exact paging, and the [architecture page](../explanation/architecture.md#replicas) explains the trade-off.

## Still stuck

Open an [issue](https://github.com/calghar/kernelward/issues) with the kernelward version, the transport, the deployment method and the log lines around the failure. Remove tokens and event data from the logs first.
