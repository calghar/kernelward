# Production Configuration Examples

This directory contains example configurations for deploying the Tetragon MCP Server in different environments using Helm.

## Configuration Files

### `production-values.yaml`

**Standard production deployment** with:

- 3 replicas for high availability
- Resource limits appropriate for medium-scale deployments
- Security hardening (network policies, RBAC)
- Monitoring and alerting
- TLS/HTTPS configuration
- Auto-scaling enabled

**Usage:**

```bash
helm install tetragon-mcp install/helm/tetragon-mcp \
  --namespace tetragon-mcp \
  --create-namespace \
  --values install/helm/examples/production-values.yaml
```

### `staging-values.yaml`

**Staging environment** with:

- Single replica to save resources
- Reduced resource requests/limits
- Debug logging enabled
- Simplified networking (no TLS required)
- No auto-scaling
- Minimal monitoring

**Usage:**

```bash
helm install tetragon-mcp-staging install/helm/tetragon-mcp \
  --namespace tetragon-mcp-staging \
  --create-namespace \
  --values install/helm/examples/staging-values.yaml
```

### `high-throughput-values.yaml`

**High-volume production environments** with:

- 5+ replicas with aggressive scaling (up to 25)
- Higher resource allocation (up to 4GB RAM, 2 CPU cores)
- Optimized for high event throughput (100k+ events/sec)
- Performance tuning (faster GC, larger buffers)
- Enhanced monitoring with lower alert thresholds
- Node affinity for high-performance nodes

**Usage:**

```bash
helm install tetragon-mcp install/helm/tetragon-mcp \
  --namespace tetragon-mcp \
  --create-namespace \
  --values install/helm/examples/high-throughput-values.yaml
```

## Environment-Specific Customizations

### Development/Testing

```yaml
replicaCount: 1
resources:
  requests:
    memory: "64Mi"
    cpu: "25m"
  limits:
    memory: "128Mi"
    cpu: "100m"
config:
  log:
    level: "debug"
  events:
    bufferSize: 100
    retentionSeconds: 300
```

### Small Production

```yaml
replicaCount: 2
resources:
  requests:
    memory: "256Mi"
    cpu: "100m"
  limits:
    memory: "512Mi"
    cpu: "250m"
autoscaling:
  enabled: true
  minReplicas: 2
  maxReplicas: 5
```

### Enterprise/Multi-Cluster

```yaml
replicaCount: 10
resources:
  requests:
    memory: "2Gi"
    cpu: "1000m"
  limits:
    memory: "8Gi"
    cpu: "4000m"
config:
  events:
    bufferSize: 500000
    retentionSeconds: 28800  # 8 hours
```

## Common Customizations

### Registry Configuration

Update the image repository in all configurations:

```yaml
image:
  repository: your-registry.com/tetragon-mcp
  tag: "v1.0.0"

imagePullSecrets:
  - name: your-registry-secret
```

### Tetragon Connection

Update the Tetragon service address:

```yaml
config:
  tetragon:
    address: "tetragon.your-namespace.svc.cluster.local:54321"
```

### Domain Configuration

Update ingress hosts for your domain:

```yaml
ingress:
  hosts:
    - host: tetragon-mcp.your-domain.com
      paths:
        - path: /
          pathType: Prefix
  tls:
    - secretName: tetragon-mcp-tls
      hosts:
        - tetragon-mcp.your-domain.com
```

### CORS Configuration

Restrict CORS origins for security:

```yaml
config:
  mcp:
    cors:
      enabled: true
      allowedOrigins:
        - "https://claude.ai"
        - "https://app.openai.com"
        - "https://your-llm-platform.com"
```

### Monitoring Integration

Enable monitoring if Prometheus Operator is available:

```yaml
monitoring:
  serviceMonitor:
    enabled: true
    labels:
      release: prometheus  # Match your Prometheus instance
  
  prometheusRule:
    enabled: true
    labels:
      release: prometheus
```

## Deployment Commands

### Production Deployment

```bash
# Using production values
helm install tetragon-mcp install/helm/tetragon-mcp \
  --namespace tetragon-mcp \
  --create-namespace \
  --values install/helm/examples/production-values.yaml \
  --set image.repository=your-registry.com/tetragon-mcp \
  --set image.tag=v1.0.0

# Verify deployment
kubectl get pods -n tetragon-mcp
kubectl get svc -n tetragon-mcp
```

### Upgrade Deployment

```bash
# Upgrade with new values
helm upgrade tetragon-mcp install/helm/tetragon-mcp \
  --namespace tetragon-mcp \
  --values install/helm/examples/production-values.yaml \
  --set image.tag=v1.1.0

# Check rollout status
kubectl rollout status deployment/tetragon-mcp -n tetragon-mcp
```

### Environment-Specific Override

```bash
# Override specific values for your environment
helm install tetragon-mcp install/helm/tetragon-mcp \
  --namespace tetragon-mcp \
  --create-namespace \
  --values install/helm/examples/production-values.yaml \
  --set replicaCount=5 \
  --set resources.limits.memory=3Gi \
  --set config.events.bufferSize=75000
```

## Security Considerations

### Image Scanning

Ensure container images are scanned for vulnerabilities:

```bash
# Example with Trivy
trivy image your-registry.com/tetragon-mcp:v1.0.0
```

### Network Policies

Enable network policies in production:

```yaml
networkPolicy:
  enabled: true
  ingress:
    # Only allow necessary ingress traffic
  egress:
    # Only allow necessary egress traffic
```

### Service Account

Use dedicated service accounts with minimal permissions:

```yaml
serviceAccount:
  create: true
  annotations:
    # Add cloud provider specific annotations
    eks.amazonaws.com/role-arn: arn:aws:iam::123456789012:role/TetragonMCPRole
```

## Monitoring and Alerting

### Key Metrics to Monitor

- `tetragon_mcp_events_processed_total` - Event processing rate
- `tetragon_mcp_http_requests_total` - HTTP request metrics
- `tetragon_mcp_grpc_connections_active` - gRPC connection health
- Standard Kubernetes metrics (CPU, memory, network)

### Alert Examples

```yaml
monitoring:
  prometheusRule:
    enabled: true
    rules:
      - alert: TetragonMCPDown
        expr: up{job="tetragon-mcp"} == 0
        for: 5m
        labels:
          severity: critical
        
      - alert: TetragonMCPHighLatency
        expr: histogram_quantile(0.95, rate(tetragon_mcp_http_request_duration_seconds_bucket[5m])) > 1
        for: 10m
        labels:
          severity: warning
```

## Performance Tuning

### High Throughput Environments

- Increase `config.events.bufferSize` for larger event buffers
- Adjust `resources.limits` based on actual usage
- Enable horizontal pod autoscaling
- Use node affinity for high-performance nodes

### Memory Optimization

- Reduce `config.events.retentionSeconds` if short-term analysis is sufficient
- Monitor memory usage and adjust limits accordingly
- Consider using vertical pod autoscaling

### Network Optimization

- Use dedicated load balancers for high traffic
- Enable connection pooling in ingress configuration
- Consider using service mesh for advanced traffic management

This configuration framework provides a solid foundation for deploying the Tetragon MCP Server across different environments while maintaining security, performance, and operational best practices.
