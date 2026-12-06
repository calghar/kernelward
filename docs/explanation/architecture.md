# Architecture

kernelward sits between Tetragon agents and an MCP client. It holds one gRPC event stream per agent, keeps recent events in a bounded in-memory buffer, and answers tool calls from that buffer and from read-only agent RPCs.

```mermaid
flowchart LR
  subgraph cluster[Cluster or host]
    A1[Tetragon agent<br/>node 1] -- GetEvents --> I
    A2[Tetragon agent<br/>node 2] -- GetEvents --> I
    An[Tetragon agent<br/>node N] -- GetEvents --> I
    subgraph kw[kernelward]
      I[Ingest<br/>one stream per agent] --> S[(Ring buffer<br/>capacity, retention)]
      S --> T[Tools<br/>budget, dedup, cursors]
      I -. version, health, policies .-> T
    end
  end
  T -- stdio or Streamable HTTP --> C[MCP client<br/>and LLM]
```

## Ingest

Tetragon runs as a DaemonSet in Kubernetes, and each agent emits the events of its own node only. A server that reads one agent sees one node. kernelward therefore opens one `GetEvents` stream per agent and merges them into one buffer.

`tetragon.targets` names the agents in three forms:

- A `unix:///` socket reaches an agent on the same host.
- A `host:port` target reaches one agent over TCP.
- A `dns:///` target resolves to every address behind a name. In Kubernetes, the Helm chart creates a headless Service that selects the Tetragon pods, so the name resolves to every node. Tetragon pods use the host network, so each address is a node IP.

kernelward resolves `dns:///` targets again every `resolve_interval` (default 30 seconds). It opens streams to new addresses and closes streams to addresses that left. A failed lookup keeps the current streams. Membership follows DNS only, so the server needs no Kubernetes API access and no RBAC.

Each address has one stream at a time. After a stream error, kernelward reconnects with exponential backoff from 1 second up to 30 seconds. `GetEventsRequest` carries no start time, so events that an agent emits while its stream is down are lost.

The `tetragon.allow` and `tetragon.deny` filters travel inside every `GetEventsRequest`, so the agent drops filtered events before they cross the network.

## Buffer

The buffer is a ring of at most `store.capacity` events (default 20000). The oldest event leaves first when the ring is full. A sweep every 30 seconds drops events older than `store.retention` (default 1 hour). An event that arrives already older than retention is rejected, and expired events leave before a live one is evicted. Each event gets a sequence number that only grows, and cursors refer to that number.

At insert, kernelward extracts the fields that tools filter on: namespace, pod, workload, container id (from the pod, else from `process.docker`), binary, arguments, exec id, parent exec id, the real uid and the effective uid from `process_credentials`, and policy. It also assigns the event a 10-character ref, built from the server instance's generation and the event's sequence number, so no two buffered events share a ref. Queries scan the buffer linearly. A test guards that a scan over 20000 events stays under 20 ms.

All state is in memory. A restart starts with an empty buffer, and history older than the retention window is not available. Longer history belongs in a log backend fed by Tetragon's own JSON export.

## Tools

Tool handlers read a snapshot of the buffer, filter it, and render compact text inside a token budget. The agent RPCs `GetVersion`, `GetHealth` and `ListTracingPolicies` run against every connected agent with a 5 second timeout per call. The [context budget explanation](context-budget.md) describes the output rules, and the [tool reference](../reference/tools.md) lists every tool.

## Client transports

The stdio transport serves one client that starts kernelward as a subprocess. It suits a workstation that runs Tetragon or reaches one agent through a port-forward. Every start begins with an empty buffer and opens its own agent streams.

The HTTP transport serves stateless MCP Streamable HTTP at `/mcp`, so no session affinity is needed. Any replica can answer a request without a cursor, but a page request with a cursor succeeds only on the replica that issued the cursor, as [Replicas](#replicas) explains. This is the transport for a shared, long-running server in a cluster.

## Topologies

| Setup | Tetragon side | kernelward | Client |
|---|---|---|---|
| One Linux host | Package install, unix socket | Binary, compose or systemd on the same host | stdio, or HTTP on loopback behind a TLS proxy |
| One Kubernetes cluster | Upstream chart with gRPC on TCP and mTLS | Helm chart, a Deployment with a `dns:///` target | HTTP through an Ingress or Gateway |
| Several clusters | As above, per cluster | One deployment per cluster | One MCP server entry per cluster, or an MCP gateway |

One server never spans clusters. It would need network reach to every node of every cluster and every cluster's CA.

## Replicas

The Helm chart runs one replica by default, and one replica gives exact paging. Each replica opens its own stream to every agent and keeps its own buffer, so agent load grows with the replica count. Two replicas hold nearly the same events, but their sequence numbers differ.

Every cursor carries the generation of the server instance that issued it, and a restart starts a new generation. A cursor from another replica, or from before a restart, fails with `isError: true` and this text:

```text
cursor: issued by another kernelward instance or before a restart; repeat the call without cursor
```

More replicas trade exact paging for availability. A page request that lands on another replica returns that error instead of a silently wrong page, and the client repeats the call without the cursor.
