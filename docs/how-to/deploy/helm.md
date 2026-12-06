# Deploy with Helm

This guide installs kernelward as a Deployment that reads every Tetragon agent in the cluster. The chart lives at [`deploy/helm/kernelward`](../../../deploy/helm/kernelward) and is published as `oci://ghcr.io/calghar/charts/kernelward`.

## Before you start

- Tetragon from the upstream `cilium/tetragon` chart, version 1.8.0 or later, in `kube-system`.
- Tetragon gRPC on TCP port 54321. The upstream chart serves gRPC on a unix socket by default, and kernelward in a separate pod cannot reach that socket.
- For production, mTLS between kernelward and Tetragon. The [mTLS guide](../mtls-to-tetragon.md) sets it up.

## Required values

The chart renders with its defaults, but the pod exits at startup until two values are set:

| Value | Why | Test-cluster alternative |
|---|---|---|
| `auth.existingSecret` | The chart binds `:8080`, which is not loopback, and kernelward refuses that bind without tokens | `auth.disabled: true`, only behind a gateway that authenticates every request |
| `tetragon.tls.existingSecret` | The default `dns:///` target is a remote address, and kernelward refuses plaintext gRPC to it | `tetragon.allowInsecure: true` |

With the certificate from the Tetragon chart, also set `tetragon.tls.serverName`. When a value is missing, `helm install` prints it under `ACTION REQUIRED`. CI starts the binary on the config rendered from [`ci/kind-values.yaml`](../../../deploy/helm/kernelward/ci/kind-values.yaml) (test cluster) and [`ci/prod-values.yaml`](../../../deploy/helm/kernelward/ci/prod-values.yaml) (production), and both files show a working set.

## 1. Expose Tetragon gRPC on TCP

For production, follow the [mTLS guide](../mtls-to-tetragon.md) and skip this step. For a test cluster, the repository ships plaintext values:

```bash
helm repo add cilium https://helm.cilium.io
helm upgrade --install tetragon cilium/tetragon --version 1.8.0 -n kube-system \
  -f deploy/tetragon-values/kind.yaml
```

## 2. Create the token Secret

Create one token per client, one per line. The file lives outside the repository and only your user can read it:

```bash
(umask 077 && mkdir -p ~/.config/kernelward && openssl rand -hex 32 > ~/.config/kernelward/tokens)
kubectl create namespace kernelward
kubectl -n kernelward create secret generic kernelward-tokens --from-file=tokens="$HOME/.config/kernelward/tokens"
```

## 3. Install the chart

Write a values file. This one uses mTLS and the tokens Secret:

```yaml
# values.yaml
cluster: prod-eu
tetragon:
  tls:
    existingSecret: kernelward-tetragon-client
    serverName: kernelward.tetragon-grpc.cilium.io
auth:
  existingSecret: kernelward-tokens
networkPolicy:
  tetragonCIDRs: ["10.0.0.0/16"]   # your node CIDR
```

```bash
helm install kernelward oci://ghcr.io/calghar/charts/kernelward --version 1.0.0 \
  -n kernelward -f values.yaml
```

For the plaintext test setup from step 1, replace the `tetragon.tls` block with `tetragon.allowInsecure: true`.

## 4. Check it

```bash
kubectl -n kernelward rollout status deploy/kernelward
kubectl -n kernelward port-forward svc/kernelward 8080:8080
```

In a second terminal:

```bash
curl -s http://127.0.0.1:8080/readyz
```

The answer is `OK` once at least one Tetragon stream is open. `Service Unavailable` means no agent is connected yet, and [troubleshooting](../troubleshooting.md) lists the causes.

## How discovery works

With `tetragon.targets` empty, the chart creates a headless Service named `<release>-tetragon` in `tetragon.discovery.namespace` (default `kube-system`). It selects the Tetragon agent pods by `app.kubernetes.io/name: tetragon` and `app.kubernetes.io/component: agent`. kernelward then dials `dns:///<release>-tetragon.kube-system.svc.cluster.local:54321` and opens one stream per node. For the release name `kernelward`, the Service is `kernelward-tetragon`.

To list the agents yourself, set `tetragon.discovery.enabled: false` and give `tetragon.targets`.

## Values

These values configure kernelward itself. `values.schema.json` rejects unknown keys and bad enums at `helm install` time.

| Value | Default | Meaning |
|---|---|---|
| `image.registry`, `image.repository` | `ghcr.io`, `calghar/kernelward` | Image location |
| `image.tag` | `""` | Defaults to `v<appVersion>` |
| `image.digest` | `""` | `sha256:...`. Takes precedence over the tag. |
| `replicaCount` | `1` | One replica pages exactly. More replicas add availability, but each streams from every agent and keeps its own buffer, so a cursor works only on the replica that issued it. See [Replicas](../../explanation/architecture.md#replicas). |
| `cluster` | `default` | Config key `cluster` |
| `tetragon.targets` | `[]` | Explicit targets. Empty means the discovery Service. |
| `tetragon.grpcPort` | `54321` | Port of the discovery Service and of the NetworkPolicy egress rule |
| `tetragon.resolveInterval` | `30s` | Config key `tetragon.resolve_interval` |
| `tetragon.allowInsecure` | `false` | Plaintext gRPC. Test clusters only. |
| `tetragon.tls.existingSecret` | `""` | Secret with `tls.crt`, `tls.key` and `ca.crt`, mounted at `/etc/kernelward/tls` |
| `tetragon.tls.serverName` | `""` | Config key `tetragon.tls.server_name`. Required with the Tetragon chart certificate. |
| `tetragon.allow`, `tetragon.deny` | `[]` | Tetragon filters, as in the [config reference](../../reference/config.md#request-filters) |
| `tetragon.discovery.enabled` | `true` | Creates the headless Service |
| `tetragon.discovery.namespace` | `kube-system` | Namespace where Tetragon runs |
| `tetragon.discovery.selector` | Tetragon agent labels | Pod selector of the Service |
| `store.capacity`, `store.retention` | `20000`, `1h` | Buffer size and age |
| `server.allowedOrigins` | `[]` | Config key `server.allowed_origins` |
| `auth.existingSecret` | `""` | Secret with the tokens file, mounted at `/etc/kernelward/auth/<key>` |
| `auth.key` | `tokens` | Key of the tokens file in that Secret |
| `auth.disabled` | `false` | Only behind a gateway that authenticates every request |
| `context.profile` | `cloud` | The binary defaults to `local` |
| `context.maxResponseTokens`, `context.maxTokens`, `context.limit`, `context.maxLimit`, `context.since`, `context.maxArgChars`, `context.toolsets` | `0`, `0`, `0`, `0`, `0s`, `0`, `[]` | Profile overrides; zero keeps the profile value |
| `log.level`, `log.format` | `info`, `json` | Logger settings |

Kubernetes-side values:

| Value | Default | Meaning |
|---|---|---|
| `service.type`, `service.port` | `ClusterIP`, `8080` | Service for `/mcp` |
| `resources` | 100m CPU and 256Mi requested, 512Mi limit | Container resources |
| `pdb.enabled`, `pdb.maxUnavailable` | `true`, `1` | PodDisruptionBudget. With one replica it allows the pod to be evicted, so node drains do not block. |
| `networkPolicy.enabled` | `true` | Allows ingress on 8080, egress to DNS and to the Tetragon port |
| `networkPolicy.ingressFrom` | `[]` | Ingress peers. Empty allows any source. |
| `networkPolicy.tetragonCIDRs` | `["0.0.0.0/0"]` | Egress CIDRs for Tetragon. Set the node CIDR. |
| `ingress.enabled`, `className`, `host`, `tlsSecretName`, `annotations` | off | Ingress for `/` to the Service |
| `httpRoute.enabled`, `parentRefs`, `hostnames` | off | Gateway API HTTPRoute |
| `podSecurityContext`, `securityContext` | non-root uid 65532, read-only root, no capabilities | Pod and container security |
| `nodeSelector`, `tolerations`, `affinity`, `topologySpreadConstraints`, `podAnnotations`, `imagePullSecrets`, `serviceAccount.annotations` | empty | Passed through |

The chart always sets `server.transport: http` and `server.listen: :8080`. [Required values](#required-values) lists what the pod needs before it starts.

## Expose it

Clients outside the cluster reach `/mcp` through an Ingress or a Gateway API route with TLS. Example with an existing Gateway:

```yaml
httpRoute:
  enabled: true
  hostnames: [kernelward.example.com]
  parentRefs:
    - {name: public-gateway, namespace: gateway-system}
networkPolicy:
  ingressFrom:
    - namespaceSelector:
        matchLabels:
          kubernetes.io/metadata.name: gateway-system
```

Clients then use `https://kernelward.example.com/mcp`. The [cloud guides](../cloud/eks.md) cover the load balancer for each provider.

## Upgrade

```bash
helm upgrade kernelward oci://ghcr.io/calghar/charts/kernelward --version <new> -n kernelward -f values.yaml
```

A changed token Secret needs a restart, since kernelward reads the tokens at startup:

```bash
kubectl -n kernelward rollout restart deploy/kernelward
```
