# Security model

kernelward gives an LLM client read access to the runtime events of a cluster. Those events include process arguments, file paths, container ids and user ids, so the server's main duty is to keep that data away from anyone without a token. This page states what kernelward protects, what it trusts, and where its protection stops. Vulnerability reports follow [`SECURITY.md`](../../SECURITY.md).

## Assets

- The event buffer: up to `store.capacity` events from every connected agent, held in memory for `store.retention`.
- The Tetragon gRPC API, which also accepts write calls such as `AddTracingPolicy`.
- The bearer tokens in `server.auth.tokens_file`.
- The client certificate and key for mTLS to Tetragon.

## Read-only against Tetragon

kernelward calls `GetEvents`, `GetHealth`, `GetVersion` and `ListTracingPolicies`, and no other RPC. No code path calls an RPC that changes agent state, such as adding, deleting, enabling or disabling a tracing policy. A test runs every tool against a fake Tetragon server that records each RPC name, and it fails on any name outside the read-only list.

Tetragon verifies the client certificate, and its documentation describes no check on which RPC the holder may call. A certificate that Tetragon accepts can therefore call the write RPCs from any other program. The certificate and key need the same care as a cluster admin credential.

## Client authentication

On the HTTP transport, `/mcp` requires `Authorization: Bearer <token>` when `server.auth.tokens_file` is set. kernelward compares the token against every entry in constant time. A missing or wrong token gets `401`.

The server refuses to start on a non-loopback address without a tokens file. `server.auth.disabled: true` lifts that refusal for a deployment where a gateway authenticates every request, such as oauth2-proxy, an AWS ALB JWT rule or agentgateway. With that setting, the gateway is the only control in front of the events.

Every valid token grants every enabled tool. There are no scopes and no per-tool permissions. Toolsets narrow what all clients see.

Tokens never expire on their own. The file is read once at startup, so revoking a token means editing the file or Secret and restarting the server. One token per client makes a single revocation possible without touching the others.

The stdio transport has no authentication. The client that starts the process owns it, and the process reaches Tetragon with the permissions of that user.

## Transport security

The HTTP listener speaks plain HTTP. A bearer token over plain HTTP is readable on the network, so any non-loopback deployment puts TLS in front: an Ingress, a Gateway or a reverse proxy.

Toward Tetragon, plaintext gRPC is allowed only to a unix socket or a loopback address. Any other target needs TLS through `tetragon.tls.ca_file`, or the explicit opt-out `tetragon.allow_insecure: true`. The kind setup uses that opt-out, and it suits nothing else. Tetragon's own guidance warns that gRPC on TCP without client certificate verification exposes it to anyone on the node network. The [mTLS guide](../how-to/mtls-to-tetragon.md) sets up client certificates.

## Browser requests

`/mcp` runs behind the Go standard library's cross-origin protection. A browser `POST` whose `Sec-Fetch-Site` or `Origin` header marks it as cross-origin is rejected with `403`, unless its origin is in `server.allowed_origins`. Requests without those headers, such as those from MCP clients, pass. This stops a web page in the user's browser from posting to a kernelward on loopback.

DNS rebinding makes a request look same-origin, so the origin check alone does not stop it. On a loopback listener, the MCP Go SDK rejects any `/mcp` request whose `Host` header is not a loopback address or `localhost`, with `403`. A rebound page sends its own domain as `Host`, so a direct loopback bind is protected with or without a tokens file. A non-loopback bind, or a gateway in front, gets no `Host` check, and there the tokens and the origin check are the controls. A reverse proxy on the same host must forward a loopback `Host` header such as `127.0.0.1:8080`, or the SDK rejects its requests with the same `403`.

## Health endpoints

`/livez` and `/readyz` need no token, so probes work without a credential. They return only `OK` or `Service Unavailable`, and no event data.

## Event content is untrusted input

Process arguments, file paths and binary names come from the monitored workloads. An attacker who runs a process in the cluster controls that text and can write instructions aimed at the LLM. kernelward returns event fields as data and does not filter them. The MCP client and the person using it must treat tool output as untrusted. Argument truncation (`max_arg_chars`) limits how much attacker text one row carries, but it is a size control and does not sanitise anything. Compact text lines escape line breaks and control characters, so attacker text cannot forge an extra row or a fake `truncated:` line.

## Data minimisation

`tetragon.allow` and `tetragon.deny` filter events at the agent, so excluded namespaces never reach the server. `store.retention` and `store.capacity` bound how much is held. Nothing is written to disk. kernelward logs each tool call with its name, duration and error state, and without its arguments.

## Process hardening

The container image is distroless and runs as uid 65532. The Helm chart sets `runAsNonRoot`, a read-only root filesystem, no privilege escalation, all capabilities dropped and the `RuntimeDefault` seccomp profile. It mounts no service account token, since the server calls no Kubernetes API. The systemd unit runs with `DynamicUser=yes`, no capabilities and a restrictive system call filter. The release checksums file, the images and the chart carry keyless cosign signatures, and the [install guide](../how-to/install.md#verify-a-release) shows how to check them.

## Out of scope

- Denial of service by a client with a valid token. kernelward applies no rate limit, so a gateway in front applies one where needed.
- Vulnerabilities in Tetragon, the MCP client or the gateway.
- Integrity of events. kernelward reports what Tetragon sends, and a compromised agent can send false events.
