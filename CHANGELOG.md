# Changelog

All notable changes to this project are documented in this file.

The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project adheres to
[Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [0.2.0-rc.2] - 2026-12-06

### Fixed

- Fixed the release chart job failing to sign the Helm chart with `UNAUTHORIZED`; the job now logs cosign in to `ghcr.io`

## [0.2.0-rc.1] - 2026-12-06

### Added

- Added a documentation site at https://calghar.github.io/kernelward/, built with Hugo and Docsy from `docs/`
- Added the kernelward logo in `assets/`, shown in the README, the docs site navbar and landing page, and as the site favicon
- Added CI checks that every action is pinned by commit SHA, the image runs as a non-zero uid with digest-pinned bases, and the chart renders `readOnlyRootFilesystem: true`

- Added seven read-only MCP tools: `tetragon_overview`, `search_events`, `get_event`, `process_tree`, `summarize_activity`, `notable_activity` and `list_tracing_policies`
- Added the official `modelcontextprotocol/go-sdk` v1.9.0 with MCP spec 2026-07-28 and negotiation down to 2024-11-05 clients
- Added a stateless Streamable HTTP transport at `/mcp` with `/livez` and `/readyz` endpoints
- Added bearer-token auth from `server.auth.tokens_file` with constant-time comparison, required on non-loopback binds
- Added cross-origin protection with `server.allowed_origins`
- Added `local` and `cloud` context profiles with per-call `max_tokens`, verbosity levels, deduplication, argument truncation, opaque cursors and toolset filtering
- Added `context.*` config keys that override every profile value: `max_response_tokens`, `max_tokens`, `limit`, `max_limit`, `since`, `max_arg_chars` and `toolsets`
- Added compact text tool output with `format: json` opt-in, with line breaks and control characters escaped
- Added 10-character refs unique to each buffered event; a full `exec_id` looks up the process, and `get_event` picks its event by `event_type`
- Added a minimum `max_tokens` of 179, so every response, header included, fits its budget
- Added cluster-wide event ingest from every Tetragon agent through static targets, a unix socket or a headless Service resolved as `dns:///`
- Added mTLS to Tetragon and server-side `tetragon.allow` and `tetragon.deny` filters
- Added the `kernelward version` and `kernelward healthcheck` subcommands
- Added a hardened Helm chart at `deploy/helm/kernelward` with a `values.schema.json`, one replica by default, optional NetworkPolicy, PodDisruptionBudget, Ingress and Gateway API `HTTPRoute`
- Added Helm install notes that list missing required values under `ACTION REQUIRED`
- Added `make chart-config-check`, which starts `kernelward` on the config rendered from each `ci/*-values.yaml`; CI runs it
- Added a distroless, non-root, digest-pinned container image at `ghcr.io/calghar/kernelward`, built from source in a multi-stage `Dockerfile`
- Added `deploy/compose`, `deploy/systemd`, `deploy/kind` and `deploy/tetragon-values` deployment files; Compose reads tokens from `/etc/kernelward/tokens`, overridable with `KERNELWARD_TOKENS_FILE`
- Added `.pre-commit-config.yaml`, `.golangci.yml` and a `Makefile` whose targets match the CI gates
- Added CI on every push and pull request with `golangci-lint` v2, `go test -race`, `govulncheck`, `helm lint`, a Docker build, a DCO check, CodeQL, Scorecard and Dependabot, with every action pinned by commit SHA
- Added a GoReleaser pipeline for linux and darwin on amd64 and arm64 with checksums, SBOMs, cosign keyless signatures, build provenance attestations and the Helm chart as an OCI artifact

### Changed

- Changed the project name from `tetragon-mcp` to `kernelward`, with module `github.com/calghar/kernelward`, binary `kernelward`, image `ghcr.io/calghar/kernelward` and chart `kernelward`
- Changed the Tetragon API dependency from v1.4.0 to v1.8.0, which raises the Go directive to 1.27.0
- Changed the config format to a YAML schema where unknown keys fail at load, and replaced `cobra`, `viper` and `logrus` with stdlib `flag` and `log/slog`
- Changed the event store to a bounded ring buffer with `store.retention` (default `1h`) and `store.capacity` (default `20000`), replacing the five-index store
- Changed the default transport to `stdio`, with HTTP binding to `127.0.0.1:8080`
- Changed the Tetragon event types handled to include `ProcessLsm` and `ProcessUsdt`

### Removed

- Removed the hand-rolled MCP layer, the `/mcp/v1/*` REST endpoints and every `tetragon://` resource
- Removed the multi-cluster single-address model; deploy one server per cluster
- Removed legacy SSE transport
- Removed the `install/` manifests, `deploy/kubernetes`, `deploy/docker`, `deploy/deploy-docker.sh`, the root `docker-compose.yml` and `scripts/`
- Removed the Windows build from releases

### Fixed

- Fixed pagination returning the oldest events with every next page identical; pages order by event time, and cursors carry the position, the first page's window, a filter hash and the server generation
- Fixed reconnects duplicating event streams and risking a send on a closed channel; each target now runs one stream with its own backoff
- Fixed event retention defaulting to 300 nanoseconds; `store.retention` takes a duration string and defaults to `1h`
- Fixed `tls` and `token` auth falling back to plaintext gRPC; TLS turns on with `tetragon.tls.ca_file`, trusts only that CA, and plaintext needs a unix or loopback target or explicit `allow_insecure`
- Fixed the HTTP endpoint accepting unauthenticated requests on all interfaces; the default bind is loopback and non-loopback binds require a token
- Fixed the Helm `tetragon:` values key being ignored by the config loader; unknown config keys now fail at startup

### Security

- Secured the HTTP transport with bearer-token auth, origin checks and a loopback default bind
- Secured the container image with a non-root uid `65532`, a read-only root filesystem and dropped capabilities in the chart
- Secured releases with cosign keyless signatures, SBOMs and build provenance attestations

## [0.1.0-beta] - 2025-11-04

### Added

- Added an MCP server for Cilium Tetragon over stdio and HTTP using MCP 2024-11-05 resources
- Added `tetragon://events/...` resources with time-bucket navigation by day, hour and event type
- Added filtering by time range, process, namespace, command and cluster
- Added multi-cluster ingest over gRPC with TLS, mTLS and token auth settings
- Added a Helm chart, Kubernetes manifests, Docker Compose files and kind manifests for local development
- Added CI and release workflows for Go 1.24 builds, including a Windows binary

[Unreleased]: https://github.com/calghar/kernelward/compare/v0.2.0-rc.2...HEAD
[0.2.0-rc.2]: https://github.com/calghar/kernelward/compare/v0.2.0-rc.1...v0.2.0-rc.2
[0.2.0-rc.1]: https://github.com/calghar/kernelward/compare/v0.1.0-beta...v0.2.0-rc.1
[0.1.0-beta]: https://github.com/calghar/kernelward/releases/tag/v0.1.0-beta
