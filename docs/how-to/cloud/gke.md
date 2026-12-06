# Deploy on Google Kubernetes Engine

This guide adds the GKE-specific parts to the [Helm guide](../deploy/helm.md). The maintainers have not yet run kernelward on GKE, so the steps below come from the Google Cloud and Tetragon documentation and need a check on a real cluster.

## Cluster mode

Use a GKE Standard cluster. Autopilot rejects privileged pods unless an allowlist matches them, and the [Autopilot privileged workloads page](https://docs.cloud.google.com/kubernetes-engine/docs/concepts/about-autopilot-privileged-workloads) describes the request process. The kernelward pod itself is unprivileged and runs on either mode, but it needs Tetragon on the nodes.

## Nodes

Container-Optimized OS needs BTF for the kernel and its modules. Some COS 6.12 kernels failed module BTF parsing on older Tetragon releases, so use Tetragon 1.8.0 or later. The [Tetragon FAQ](https://tetragon.io/docs/installation/faq/) lists the kernel requirements.

## Network policy

GKE enforces NetworkPolicy through Dataplane V2, which is chosen when the cluster is created. Without Dataplane V2 or the legacy network policy add-on, the chart's NetworkPolicy has no effect. See the [Dataplane V2 guide](https://docs.cloud.google.com/kubernetes-engine/docs/how-to/dataplane-v2). Set `networkPolicy.tetragonCIDRs` to the node subnet range.

## Tetragon and kernelward

1. Install Tetragon with TCP gRPC and mTLS, as in the [mTLS guide](../mtls-to-tetragon.md).
2. Create the tokens Secret and install the chart, as in the [Helm guide](../deploy/helm.md).
3. Allow TCP 54321 between nodes in the VPC firewall rules.

## Expose /mcp

The GKE Gateway controller provisions a Google Cloud load balancer from a Gateway API `Gateway`. Point the chart's HTTPRoute at it:

```yaml
httpRoute:
  enabled: true
  hostnames: [kernelward.example.com]
  parentRefs:
    - {name: internal-gateway, namespace: gateway-system}
```

An internal Gateway class keeps the endpoint inside the VPC. The [GKE Gateway API page](https://cloud.google.com/kubernetes-engine/docs/concepts/gateway-api) lists the classes. The load balancer terminates TLS and forwards the `Authorization` header, so kernelward checks the bearer token.

Identity-Aware Proxy authenticates Google identities in a browser flow. Whether a generic MCP client can pass IAP is unverified, so the bearer token in kernelward stays the portable choice.

## Images from Artifact Registry

To serve the image from a private registry, copy it and set `image.registry` and `image.repository`. Pin `image.digest` to the copied digest.
