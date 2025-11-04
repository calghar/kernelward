# Deployment Guide

This guide covers deploying the Tetragon MCP Server.

## Transport Modes

The server supports two modes:

### Stdio Mode

For LLM applications (OpenAI, Claude etc.)

- Launched as subprocess by LLM application
- JSON-RPC 2.0 over stdin/stdout
- Process isolation, no network exposure

### HTTP Mode

For REST API access

- HTTP server
- JSON over HTTP POST
- CORS and rate limiting available

## Development Deployment

### Kind + Kubernetes (Recommended)

Complete environment with Tetragon and test workloads:

```bash
make dev-setup
curl http://localhost:30080/health
```

### Docker

```bash
make docker-run
curl http://localhost:8080/health
```

## Production Deployment

### Helm (Recommended)

```bash
helm install tetragon-mcp install/helm/tetragon-mcp/ \
  --namespace tetragon-mcp \
  --create-namespace \
  --values production-values.yaml
```

Example production values:

```yaml
replicaCount: 2

config:
  clusters:
    - name: "production"
      address: "tetragon.tetragon-system.svc.cluster.local:54321"
      auth:
        type: "tls"
        tls:
          cert_file: "/etc/certs/client.crt"
          key_file: "/etc/certs/client.key"
          ca_file: "/etc/certs/ca.crt"

  mcp:
    address: ":8080"

  events:
    buffer_size: 50000
    retention_seconds: 7200

  log:
    level: "info"

resources:
  limits:
    memory: "2Gi"
    cpu: "1000m"
```

### Kubernetes Manifests

```bash
kubectl apply -f deploy/kubernetes/multi-cluster-deployment.yaml
```

## Multi-Cluster Setup

Create a config file:

```yaml
clusters:
  - name: "prod"
    address: "prod-tetragon.example.com:54321"
    auth:
      type: "tls"
      tls:
        cert_file: "/etc/certs/prod.crt"
        key_file: "/etc/certs/prod.key"
        ca_file: "/etc/certs/ca.crt"
    labels:
      environment: "production"

  - name: "staging"
    address: "staging-tetragon.example.com:54321"
    auth:
      type: "tls"
      tls:
        cert_file: "/etc/certs/staging.crt"
        key_file: "/etc/certs/staging.key"
        ca_file: "/etc/certs/ca.crt"
    labels:
      environment: "staging"

mcp:
  address: ":8080"

events:
  buffer_size: 50000
  retention_seconds: 7200
```

### Certificate Setup

```bash
# Create secret with certificates
kubectl create secret generic tetragon-mcp-certs \
  --from-file=prod.crt \
  --from-file=prod.key \
  --from-file=ca.crt \
  -n tetragon-mcp
```

### Generic Usage

```bash
# Basic
./tetragon-mcp --stdio --config /path/to/config.yaml

# Test manually
echo '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}' | \
  ./tetragon-mcp --stdio
```

## Security Configuration

### HTTP

```yaml
mcp:
  address: ":8080"
  security:
    allowed_origins:
      - "https://app.example.com"
    enable_cors: true
    rate_limit_rps: 100
    max_request_size_mb: 2
    trusted_proxies:
      - "10.0.0.0/8"
```

### TLS/mTLS

```yaml
clusters:
  - name: "secure-cluster"
    auth:
      type: "tls"  # or "mtls"
      tls:
        cert_file: "/etc/certs/client.crt"
        key_file: "/etc/certs/client.key"
        ca_file: "/etc/certs/ca.crt"
        server_name: "tetragon.cluster.local"
      insecure_skip_verify: false
```

## Health Checks

```yaml
livenessProbe:
  httpGet:
    path: /health
    port: 8080
  initialDelaySeconds: 30

readinessProbe:
  httpGet:
    path: /health
    port: 8080
  initialDelaySeconds: 5
```

## Troubleshooting

### Connection Issues

```bash
# Check Tetragon service
kubectl get svc -n tetragon-system

# Test connectivity
kubectl exec -n tetragon-mcp deployment/tetragon-mcp -- \
  nc -zv tetragon.tetragon-system.svc.cluster.local 54321
```

### No Events

```bash
# Check Tetragon
kubectl exec -n tetragon-system daemonset/tetragon -- \
  tetra getevents -o compact --timeout 10s

# Check MCP logs
kubectl logs -n tetragon-mcp deployment/tetragon-mcp
```

### Stdio Mode Issues

```bash
# Check stderr for errors
./tetragon-mcp --stdio 2>error.log

# Test JSON formatting
echo '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}' | \
  jq . | ./tetragon-mcp --stdio
```

## Updates

```bash
# Helm upgrade
helm upgrade tetragon-mcp install/helm/tetragon-mcp/ \
  --values production-values.yaml

# Rolling restart
kubectl rollout restart deployment/tetragon-mcp -n tetragon-mcp
```
