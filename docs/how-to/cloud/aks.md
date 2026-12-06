# Deploy on Azure Kubernetes Service

This guide adds the AKS-specific parts to the [Helm guide](../deploy/helm.md). The maintainers have not yet run kernelward on AKS, so the steps below come from the Microsoft and Tetragon documentation and need a check on a real cluster.

## Nodes

Use Ubuntu or Azure Linux node pools. The node kernel needs BTF, and the [Tetragon FAQ](https://tetragon.io/docs/installation/faq/) lists the kernel requirements. Microsoft validates Isovalent Enterprise on Azure Linux, and open source Tetragon is not on that list.

Azure CNI Powered by Cilium adds Cilium networking and network policy. It does not include Tetragon, which stays a separate Helm install as in the [mTLS guide](../mtls-to-tetragon.md).

## Tetragon and kernelward

1. Install Tetragon with TCP gRPC and mTLS, as in the [mTLS guide](../mtls-to-tetragon.md).
2. Create the tokens Secret and install the chart, as in the [Helm guide](../deploy/helm.md).
3. Set `networkPolicy.tetragonCIDRs` to the node subnet. The chart's NetworkPolicy takes effect only with a network policy engine, such as Azure CNI Powered by Cilium.
4. Allow TCP 54321 between nodes in the network security group.

kernelward calls no Azure API, so it needs no workload identity.

## Expose /mcp

Application Gateway for Containers implements the Gateway API. Point the chart's HTTPRoute at its Gateway:

```yaml
httpRoute:
  enabled: true
  hostnames: [kernelward.example.com]
  parentRefs:
    - {name: agc-gateway, namespace: gateway-system}
```

The [Application Gateway for Containers overview](https://learn.microsoft.com/en-us/azure/application-gateway/for-containers/overview) covers its setup. An internal load balancer keeps a private cluster's endpoint inside the virtual network. The gateway terminates TLS and forwards the `Authorization` header, so kernelward checks the bearer token. Whether Application Gateway for Containers can validate Entra ID tokens for MCP clients is unverified.

## Images from ACR

To serve the image from a private registry, copy it and set `image.registry` and `image.repository`. Pin `image.digest` to the copied digest.
