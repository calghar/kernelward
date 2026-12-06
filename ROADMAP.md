# Roadmap

The items below are plans without dates. None of them breaks the v1.0.0 tool contract.

## Now

- Publish kernelward to the MCP Registry as `io.github.calghar/kernelward`, with `server.json` and the container image label the registry checks.
- Ask the Cilium community where a link to kernelward belongs, starting with a discussion in `cilium/tetragon`, then a documentation pull request to its Resources page.
- Reach the passing level of the OpenSSF Best Practices badge at bestpractices.dev, and add the badge to the README.
- Register the Helm chart on Artifact Hub and submit the server to the Docker MCP Catalog.

## Next

- MCP prompts for guided triage, such as reviewing a pod's recent process activity.
- Prometheus metrics for the server itself: stream state per Tetragon agent, buffer size and tool call counts.
- Persistent history. The in-memory buffer keeps one hour by default. The plan is to read older events back from Tetragon JSON export in a log backend, so the server stays stateless.
- OAuth in the server. Bearer tokens from a file are the only built-in authentication in 1.0, and OAuth sits in a gateway. A built-in resource server that validates tokens issued by an external identity provider would remove that gateway for simple deployments.

## Later

- A CNCF Sandbox application. It waits on three conditions: a second maintainer from another organisation, one public adopter, and written non-objection from the Tetragon maintainers. [`GOVERNANCE.md`](GOVERNANCE.md) describes the model for several maintainers.
- A decision between the Cilium `Ecosystem` repository route and a standalone CNCF application. The two conflict, because the first donates the project name to the Cilium organisation.
- `ADOPTERS.md`, once a real adopter agrees to be named.
- A CNCF landscape entry, once the project has enough stars to fit the landscape criteria.

## Not planned

- Writes to Tetragon: applying or deleting tracing policies, toggling sensors. kernelward stays read-only.
- One server spanning several clusters. One deployment serves one cluster.
