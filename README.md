# <picture><source media="(prefers-color-scheme: dark)" srcset="assets/logo-dark.svg"><img src="assets/logo.svg" alt="kernelward logo" width="64" align="absmiddle"></picture> kernelward

Read-only MCP server that gives LLM clients the runtime-security events of Cilium Tetragon.

[![CI](https://github.com/calghar/kernelward/actions/workflows/ci.yml/badge.svg)](https://github.com/calghar/kernelward/actions/workflows/ci.yml)
[![License](https://img.shields.io/badge/license-Apache--2.0-blue.svg)](LICENSE)
[![Release](https://img.shields.io/github/v/release/calghar/kernelward)](https://github.com/calghar/kernelward/releases)
[![OpenSSF Scorecard](https://api.scorecard.dev/projects/github.com/calghar/kernelward/badge)](https://scorecard.dev/viewer/?uri=github.com/calghar/kernelward)

kernelward is a community project. The Cilium and Tetragon projects neither maintain nor endorse it. Up to v0.1.0-beta it was called tetragon-mcp, and the [migration table](docs/reference/config.md#migrate-from-v010-beta) maps the old configuration.

AI coding assistants built on large language models helped write the code.

## What it does

kernelward connects to every Tetragon agent in a cluster over gRPC, keeps recent events in a bounded in-memory buffer, and answers questions about them through the Model Context Protocol. Every response fits a token budget sized for local or hosted models.

- Seven read-only tools: overview, event search, single-event detail, process trees, activity summaries, triage hints and tracing policy status.
- Fan-in from every node through a headless Service, a static address list or a local unix socket, with mTLS to Tetragon.
- Two client transports: stdio when the client starts the server, and stateless Streamable HTTP with bearer tokens when many clients share it.
- `local` and `cloud` profiles that cap responses at 2000 or 8000 tokens and state every truncation in the response.

kernelward never writes to Tetragon, keeps no history beyond its buffer (default 1 hour, 20000 events), and spans one cluster per deployment.

```mermaid
flowchart LR
  A[Tetragon agents<br/>one per node] -- gRPC GetEvents --> K[kernelward<br/>ring buffer and tools]
  K -- MCP over stdio or HTTP --> C[MCP client and LLM]
```

The [architecture page](docs/explanation/architecture.md) explains each part.

## Install

| Form | Command |
|---|---|
| Binary | `curl -LO https://github.com/calghar/kernelward/releases/download/v0.2.0/kernelward_0.2.0_linux_amd64.tar.gz` |
| Go | `go install github.com/calghar/kernelward/cmd/kernelward@v0.2.0` |
| Image | `docker pull ghcr.io/calghar/kernelward:v0.2.0` |
| Helm | `helm install kernelward oci://ghcr.io/calghar/charts/kernelward --version 0.2.0` |

The [install guide](docs/how-to/install.md) covers every platform and the signature checks.

The Helm chart starts only once two values are set: `auth.existingSecret`, a Secret with the bearer tokens, and `tetragon.tls.existingSecret`, the client certificate for mTLS to Tetragon. On a test cluster reached only through `kubectl port-forward`, `auth.disabled=true` and `tetragon.allowInsecure=true` replace them. The [Helm guide](docs/how-to/deploy/helm.md#required-values) explains both. The quickstart below sets them through `deploy/helm/kernelward/ci/kind-values.yaml`.

## Quickstart

On a Linux machine with Docker, kind, kubectl and Helm, the three commands below run Tetragon and kernelward in a local kind cluster and check that events arrive. They run from a clone of this repository.

<!--quick-start-begin-->

```bash
make kind-up
kubectl port-forward svc/kernelward 8080:8080 &
curl -s http://127.0.0.1:8080/readyz
```

The last command prints:

```text
OK
```

<!--quick-start-end-->

The [kind tutorial](docs/tutorials/first-run-on-kind.md) continues from here and connects an MCP client.

## Extend

A new tool is one file under `internal/tools` and one catalog line. The [tool guide](docs/how-to/add-a-tool.md) has the steps and the review checklist.

## Documentation

The [documentation site](https://calghar.github.io/kernelward/) publishes these pages with navigation and search.

- [Tutorial](docs/tutorials/first-run-on-kind.md), for a first run: kernelward and Tetragon on a local kind cluster.
- [How-to guides](docs/how-to/install.md), for operators: [clients](docs/how-to/clients/README.md), [Helm](docs/how-to/deploy/helm.md), [compose](docs/how-to/deploy/compose.md), [systemd](docs/how-to/deploy/systemd.md), [EKS](docs/how-to/cloud/eks.md), [GKE](docs/how-to/cloud/gke.md), [AKS](docs/how-to/cloud/aks.md), [mTLS to Tetragon](docs/how-to/mtls-to-tetragon.md) and [troubleshooting](docs/how-to/troubleshooting.md).
- [Reference](docs/reference/tools.md), for lookups while configuring: [tools](docs/reference/tools.md), [configuration](docs/reference/config.md) and [CLI](docs/reference/cli.md).
- [Explanation](docs/explanation/architecture.md), for design questions: [architecture](docs/explanation/architecture.md), [context budget](docs/explanation/context-budget.md) and [security model](docs/explanation/security-model.md).

## Contributing

[CONTRIBUTING.md](CONTRIBUTING.md) covers setup, checks and pull requests. Every commit carries a Developer Certificate of Origin sign-off (`git commit -s`). Participation follows the [code of conduct](CODE_OF_CONDUCT.md), and [GOVERNANCE.md](GOVERNANCE.md) describes how decisions are made.

## Security

[SECURITY.md](SECURITY.md) describes private vulnerability reporting. The [security model](docs/explanation/security-model.md) states what kernelward protects and where its protection ends.

## License

Apache-2.0 (SPDX `Apache-2.0`). Copyright belongs to the project contributors, and the full text is in [LICENSE](LICENSE).
