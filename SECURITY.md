# Security policy

## Supported versions

Security fixes land in the latest 0.x minor release.

| Version | Supported |
| --- | --- |
| 0.2.x | Yes |
| 0.1.0-beta | No |

## Reporting

Reports use GitHub private vulnerability reporting:

<https://github.com/calghar/kernelward/security/advisories/new>

A public issue is not the channel for a vulnerability. A useful report names the affected version, the deployment (stdio, HTTP, Helm, compose), the steps to reproduce and the impact.

## Response targets

These are targets, not guarantees.

- Acknowledgement within 5 working days.
- Assessment within 14 days.
- Coordinated disclosure within 90 days of acknowledgement, or sooner when a fix ships. The reporter and the maintainer can agree on another window.

The advisory credits the reporter unless the reporter asks for anonymity.

## Scope

kernelward is read-only against Tetragon. It reads events, process ancestry and tracing policies, and it calls no Tetragon RPC that changes state. Authentication is a static bearer token list checked in constant time. OAuth and JWT validation belong to a gateway in front of the server.

In scope:

- The `kernelward` binary and the code under `cmd/` and `internal/`.
- Bypass of bearer-token authentication or origin checks on the HTTP transport.
- A path that makes kernelward call a write RPC on Tetragon.
- Disclosure of data beyond what the configured `tetragon.allow` and `tetragon.deny` filters permit.
- The container image, the Helm chart under `deploy/helm/kernelward` and the release pipeline in `.github/workflows/`.

Out of scope:

- A vulnerability in Tetragon, Cilium, an MCP client or a gateway. Those go to their own projects.
- Content of a Tetragon event. Process arguments and file paths come from the monitored workloads and can be hostile text, so an MCP client must treat tool output as untrusted data.
- Denial of service by a client that holds a valid token.
- A deployment that disables authentication on a non-loopback bind through `server.auth.disabled`, which is a documented opt-out.

## Hardening

- The HTTP transport binds to `127.0.0.1` by default. A non-loopback bind needs a tokens file in `server.auth.tokens_file`, or a gateway with `server.auth.disabled` set.
- Tokens come from a mounted Secret, one per client, so a single token can be rotated.
- `server.allowed_origins` lists the browser origins that cross-origin protection treats as trusted. Any other origin is subject to the standard library check.
- The connection to Tetragon uses mTLS through `tetragon.tls`. `tetragon.allow_insecure` stays `false` outside a local socket.
- `tetragon.allow` and `tetragon.deny` push filters into the Tetragon request, which limits what the server ever holds. The store is in memory and keeps events for the `store.retention` window.
- The container runs as uid 65532 and the Helm chart sets a restrictive security context.
- A release carries a keyless cosign signature, an SBOM and build provenance. The documentation shows the verification commands.
