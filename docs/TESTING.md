# Testing Guide

Guide for testing the Tetragon MCP Server.

## Quick Testing

### Development Environment

```bash
# Complete setup and test
make dev-setup
make dev-test

# Access
curl http://localhost:30080/health
```

### Local Testing

```bash
# Build and run
make build
./build/tetragon-mcp --config examples/dev-config.yaml

# Or Docker
make docker-run
```

## API Testing

### Health Check

```bash
curl http://localhost:30080/health
```

### List Resources

```bash
curl -X POST http://localhost:30080/mcp/v1/resources/list \
  -H "Content-Type: application/json" -d '{}'
```

### Query Events

```bash
# All events
curl -X POST http://localhost:30080/mcp/v1/resources/read \
  -H "Content-Type: application/json" \
  -d '{"uri": "tetragon://events", "filters": {"limit": 10}}'

# Process execution events
curl -X POST http://localhost:30080/mcp/v1/resources/read \
  -H "Content-Type: application/json" \
  -d '{"uri": "tetragon://events/process-exec", "filters": {"limit": 5}}'
```

## Automated Testing

### Unit Tests

```bash
make test
make test-coverage
```

### Integration Tests

```bash
make test-integration
```

### All Tests

```bash
make test-all
```

## Stdio Mode Testing

```bash
# Test manually
echo '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}' | \
  ./build/tetragon-mcp --stdio

# Test resource listing
echo '{"jsonrpc":"2.0","id":2,"method":"resources/list","params":{}}' | \
  ./build/tetragon-mcp --stdio

# With config
echo '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}' | \
  ./build/tetragon-mcp --stdio --config examples/dev-config.yaml
```

## Troubleshooting

### No Events

```bash
# Check workloads
kubectl get pods -n tetragon-mcp -l app=workload-generator
kubectl logs -n tetragon-mcp deployment/workload-generator

# Check Tetragon
kubectl logs -n tetragon-mcp daemonset/tetragon

# Check MCP server
kubectl logs -n tetragon-mcp deployment/tetragon-mcp
```

### Connection Issues

```bash
# Test health
curl -v http://localhost:30080/health

# Check service
kubectl get endpoints -n tetragon-mcp tetragon-mcp

# Port forward if needed
kubectl port-forward -n tetragon-mcp svc/tetragon-mcp 8080:8080
```

### Cluster Issues

```bash
# Recreate cluster
make dev-clean
make dev-setup

# Rebuild images
make dev-image
kind load docker-image tetragon-mcp:latest --name tetragon-mcp

# Check pods
kubectl get pods -n tetragon-mcp -o wide
```

### Stdio Mode Issues

```bash
# Check stderr
./tetragon-mcp --stdio 2>error.log

# Test JSON formatting
echo '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}' | \
  jq . | ./tetragon-mcp --stdio

# Verify binary permissions
chmod +x ./tetragon-mcp
```

## Performance Testing

### Load Testing

```bash
# Multiple concurrent requests
for i in {1..50}; do
  curl -X POST http://localhost:30080/mcp/v1/resources/read \
    -H "Content-Type: application/json" \
    -d '{"uri": "tetragon://events", "filters": {"limit": 100}}' &
done
wait
```

### Resource Monitoring

```bash
# Docker stats
docker stats tetragon-mcp

# Kubernetes
kubectl top pods -n tetragon-mcp
```
