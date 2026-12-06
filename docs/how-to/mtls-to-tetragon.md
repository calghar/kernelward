# Connect to Tetragon with mTLS

This guide turns on gRPC over TCP with mutual TLS on every Tetragon agent and gives kernelward a client certificate. Use it for any cluster that is not a throwaway test. It needs Tetragon 1.8.0 or later, since earlier agents have no server-side TLS.

## Before you start

- [cert-manager](https://cert-manager.io/docs/installation/) in the cluster.
- A cert-manager `ClusterIssuer` named `ca-issuer` that signs with a CA, as in the [cert-manager CA issuer guide](https://cert-manager.io/docs/configuration/ca/). Tetragon and kernelward both get their certificates from it.

## 1. Turn on TLS in Tetragon

[`deploy/tetragon-values/mtls.yaml`](../../deploy/tetragon-values/mtls.yaml) sets gRPC on `0.0.0.0:54321`, TLS on, client certificates required, and certificates from cert-manager:

```bash
helm repo add cilium https://helm.cilium.io
helm upgrade --install tetragon cilium/tetragon --version 1.8.0 -n kube-system \
  -f deploy/tetragon-values/mtls.yaml
```

If your issuer has another name, edit `certManagerIssuerRef` in that file first.

## 2. Issue the kernelward client certificate

Create the certificate in the namespace where kernelward runs:

```yaml
# kernelward-client-cert.yaml
apiVersion: cert-manager.io/v1
kind: Certificate
metadata:
  name: kernelward-tetragon-client
  namespace: kernelward
spec:
  secretName: kernelward-tetragon-client
  commonName: kernelward
  usages: [client auth]
  issuerRef:
    group: cert-manager.io
    kind: ClusterIssuer
    name: ca-issuer
```

```bash
kubectl apply -f kernelward-client-cert.yaml
kubectl -n kernelward get secret kernelward-tetragon-client
```

The Secret holds `tls.crt`, `tls.key` and `ca.crt`, which are the three keys the chart mounts.

## 3. Set the server name

The Tetragon chart issues one wildcard certificate for every agent, valid for `*.tetragon-grpc.cilium.io`. kernelward reaches the agents by node IP through the discovery Service. Without an explicit server name, it checks the certificate against the discovery DNS name, such as `kernelward-tetragon.kube-system.svc.cluster.local`. That name is not under the wildcard, so every handshake fails.

Set the name to any host under the wildcard:

- Helm chart: `tetragon.tls.serverName: kernelward.tetragon-grpc.cilium.io`
- Config file: `tetragon.tls.server_name: kernelward.tetragon-grpc.cilium.io`

## 4. Install or upgrade kernelward

```yaml
# values.yaml
tetragon:
  tls:
    existingSecret: kernelward-tetragon-client
    serverName: kernelward.tetragon-grpc.cilium.io
auth:
  existingSecret: kernelward-tokens
```

```bash
helm upgrade --install kernelward oci://ghcr.io/calghar/charts/kernelward --version 0.2.0 \
  -n kernelward -f values.yaml
```

The chart writes `tetragon.tls.ca_file`, `cert_file` and `key_file` into the config, pointing at `/etc/kernelward/tls`.

## 5. Check the streams

```bash
kubectl -n kernelward logs deploy/kernelward | grep -E 'tetragon (agent added|stream ended)'
```

One `tetragon agent added` line per node and no repeating `tetragon stream ended` line means every stream is up. A `stream ended` error that mentions `certificate is valid for *.tetragon-grpc.cilium.io` means the server name is missing.

## Outside Kubernetes

The same keys work in a config file for a binary that dials agents by address:

```yaml
tetragon:
  targets: ["10.0.1.10:54321", "10.0.1.11:54321"]
  tls:
    ca_file: /etc/kernelward/tls/ca.crt
    cert_file: /etc/kernelward/tls/tls.crt
    key_file: /etc/kernelward/tls/tls.key
    server_name: kernelward.tetragon-grpc.cilium.io
```

Without `cert_file` and `key_file`, kernelward uses server-side TLS only, which works when the agent does not require a client certificate.

## Restrict the network path

Agents listen on the node IP, since Tetragon uses the host network. Kubernetes NetworkPolicy matches host-network pods unreliably, so the chart's egress rule uses node CIDRs in `networkPolicy.tetragonCIDRs`. Restrict port 54321 at the cloud firewall or security group as well, to the node and pod ranges that need it.
