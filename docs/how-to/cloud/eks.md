# Deploy on Amazon EKS

This guide adds the EKS-specific parts to the [Helm guide](../deploy/helm.md). The maintainers have not yet run kernelward on EKS, so the steps below come from the AWS and Tetragon documentation and need a check on a real cluster.

## Nodes

Tetragon runs as a privileged DaemonSet, so it needs EC2 node groups. Fargate pods cannot run it. The node kernel needs BTF. Amazon Linux 2023 and Bottlerocket ship with BTF enabled. The [Tetragon FAQ](https://tetragon.io/docs/installation/faq/) lists the kernel requirements.

## Tetragon and kernelward

1. Install Tetragon with TCP gRPC and mTLS, as in the [mTLS guide](../mtls-to-tetragon.md).
2. Create the tokens Secret and install the chart, as in the [Helm guide](../deploy/helm.md).
3. Set `networkPolicy.tetragonCIDRs` to the VPC CIDR of the nodes. EKS enforces NetworkPolicy when the VPC CNI network policy agent is on, as the [EKS network policy guide](https://docs.aws.amazon.com/eks/latest/userguide/network-policy-eks.html) explains.
4. Allow TCP 54321 between nodes in the node security group.

## Expose /mcp

The AWS Load Balancer Controller provisions an Application Load Balancer from an Ingress. Use an internal scheme unless clients connect from the internet:

```yaml
ingress:
  enabled: true
  className: alb
  host: kernelward.example.com
  annotations:
    alb.ingress.kubernetes.io/scheme: internal
    alb.ingress.kubernetes.io/target-type: ip
    alb.ingress.kubernetes.io/listen-ports: '[{"HTTPS":443}]'
    alb.ingress.kubernetes.io/certificate-arn: arn:aws:acm:<region>:<account>:certificate/<id>
    alb.ingress.kubernetes.io/healthcheck-path: /readyz
networkPolicy:
  ingressFrom: []   # ALB targets the pod IPs from inside the VPC
```

The ALB terminates TLS with the ACM certificate and forwards the `Authorization` header to kernelward, which checks the bearer token.

## Gateway authentication instead of tokens

An ALB listener rule can validate JWTs from an identity provider before it forwards the request, as the [ALB JWT verification guide](https://docs.aws.amazon.com/elasticloadbalancing/latest/application/listener-verify-jwt.html) describes. With that rule in front, set `auth.disabled: true` and leave `auth.existingSecret` empty. The ALB is then the only check on who reads the events, so no other path to the Service may exist. The browser-redirect actions `authenticate-oidc` and `authenticate-cognito` do not fit MCP clients, which send API requests without a browser.

## Images from ECR

To serve the image from a private registry, copy it and set `image.registry` and `image.repository`. Pin `image.digest` to the copied digest.
