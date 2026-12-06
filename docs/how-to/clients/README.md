# Connect an MCP client

Every MCP client reaches kernelward in one of two ways. Pick one, then follow the page for your client.

| Mode | The client | kernelward runs | Use it when |
|---|---|---|---|
| stdio | Starts `kernelward serve` as a subprocess | On your machine, for one client session | Tetragon runs on your machine, or you can port-forward to one agent |
| HTTP | Sends requests to `https://<host>/mcp` with a bearer token | As a shared service: [Helm](../deploy/helm.md), [compose](../deploy/compose.md) or [systemd](../deploy/systemd.md) | You want every node of a cluster and a buffer that outlives the session |

Client guides: [Claude Code](claude-code.md), [Claude Desktop](claude-desktop.md), [Cursor](cursor.md), [VS Code](vscode.md), [LM Studio](lm-studio.md).

## Give stdio a Tetragon target

A stdio server needs a Tetragon agent that it can reach from your machine.

On a Linux host with the Tetragon package, the default target `unix:///var/run/tetragon/tetragon.sock` works when your user can open the socket.

For a cluster, port-forward one agent. This reaches one node only:

```bash
POD=$(kubectl -n kube-system get pod -l app.kubernetes.io/name=tetragon -o name | head -n 1)
kubectl -n kube-system port-forward "$POD" 54321:54321
```

Then start kernelward with `--tetragon 127.0.0.1:54321`. This needs Tetragon gRPC on TCP, as `deploy/tetragon-values/kind.yaml` sets. Plaintext to `127.0.0.1` is allowed, so no TLS flag is needed.

## Get a URL and a token for HTTP

- In a cluster: the Ingress or Gateway host, such as `https://kernelward.example.com/mcp`. For a quick test, `kubectl -n kernelward port-forward svc/kernelward 8080:8080` gives `http://127.0.0.1:8080/mcp`.
- The token: one line from the tokens file or Secret. Give each client its own token.

Keep the token in an environment variable, here `KERNELWARD_TOKEN`, and reference the variable from the client configuration where the client supports it.

## Pick a profile

The `local` profile keeps every response under 2000 tokens and suits small local models. The `cloud` profile allows 8000 tokens and adds `list_tracing_policies`. For stdio, pass `--profile cloud` to change it. For HTTP, the server setting applies. The [context budget page](../../explanation/context-budget.md) has the details.
