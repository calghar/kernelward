# First run on a local kind cluster

In this tutorial you build kernelward, run it next to Tetragon in a local kind cluster, generate some activity, and ask an MCP client what happened. It takes about 15 minutes. At the end you remove the cluster again.

The setup uses plaintext gRPC and no client authentication. It is for a laptop or a lab machine, and the [Helm guide](../how-to/deploy/helm.md) covers a real cluster.

## What you need

- A Linux machine, amd64 or arm64, whose kernel exposes BTF. Check with `ls /sys/kernel/btf/vmlinux`. Docker Desktop on macOS or Windows does not work, because its VM kernel cannot run Tetragon.
- [Docker](https://docs.docker.com/engine/install/), [kind](https://kind.sigs.k8s.io/docs/user/quick-start/#installation), [kubectl](https://kubernetes.io/docs/tasks/tools/), [Helm](https://helm.sh/docs/intro/install/) and `make`. The image builds inside Docker, so no local Go is needed.
- An MCP client. This tutorial uses [Claude Code](../how-to/clients/claude-code.md), and any client from the [client guides](../how-to/clients/README.md) works.

## 1. Start the cluster

Clone the repository:

```bash
git clone https://github.com/calghar/kernelward
cd kernelward
```

The three commands below create the cluster, install Tetragon and kernelward, and check that kernelward receives events.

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

`make kind-up` does five things:

1. Builds the image `kernelward:dev`.
2. Creates a kind cluster named `kernelward`.
3. Installs Tetragon 1.8.0 in `kube-system` with gRPC on TCP port 54321, from `deploy/tetragon-values/kind.yaml`.
4. Loads the image into the cluster.
5. Installs the chart with `deploy/helm/kernelward/ci/kind-values.yaml`, which turns off authentication and allows plaintext gRPC.

Helm waits until the kernelward pod is ready, and the pod is ready only once a Tetragon stream is open and the agent has answered. That is why `readyz` answers `OK`. If `make kind-up` stops with a timeout instead, see [troubleshooting](../how-to/troubleshooting.md#no-agent-connects).

## 2. Generate activity

```bash
kubectl apply -f deploy/kind/test-workloads.yaml
kubectl -n kernelward-demo get pods
```

The namespace `kernelward-demo` gets a `web` pod that runs nginx and a `client` pod with a shell loop. Every five seconds the loop fetches a page from `web` and reads a file. Wait until both pods show `Running`.

## 3. Connect a client

The port-forward from step 1 is still running. Add kernelward to Claude Code:

```bash
claude mcp add --transport http kernelward http://127.0.0.1:8080/mcp
claude mcp get kernelward
```

The kind values turn authentication off, so no token is needed.

## 4. Ask questions

Start `claude` in any folder and ask:

> Call tetragon_overview.

The answer comes from a response like this one, with your own counts:

```text
cluster=default buffer=1843/20000 evicted=0 coverage=2026-12-05T14:02:11Z/2026-12-05T14:09:40Z
types: exec=912 exit=905 ...
top_namespaces: kube-system=... kernelward-demo=...
policies: loaded=0 errored=0
agent 172.18.0.2:54321 version=v1.8.0 health=...
```

There is one `agent` line because the kind cluster has one node. Next, ask:

> Search events in the namespace kernelward-demo from the last 5 minutes.

The model calls `search_events` with `namespace` and `since`. The response opens with a header line such as `matched=... shown=... window=... buffer=...`. Repeated process starts from the client loop collapse into one line that ends with a count such as `x60`. Each line starts with a 10-character ref, which other tools accept.

Try a few more questions:

- "Which binaries ran in kernelward-demo, grouped by workload?"
- "Show the process tree for ref `<a ref from the previous answer>`."
- "Is there a shell running inside a container?"

The [tool reference](../reference/tools.md) lists what each tool returns, and the [context budget page](../explanation/context-budget.md) explains the header and the `truncated:` line.

## 5. Clean up

Stop the port-forward and delete the cluster:

```bash
kill %1
claude mcp remove kernelward
make kind-down
```

## Next steps

- Run kernelward against a real cluster with mTLS: [Helm guide](../how-to/deploy/helm.md) and [mTLS guide](../how-to/mtls-to-tetragon.md).
- Connect another client: [client guides](../how-to/clients/README.md).
- Learn how ingest and the buffer work: [architecture](../explanation/architecture.md).
