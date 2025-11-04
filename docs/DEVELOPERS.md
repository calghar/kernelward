# Developer Guide

Information for developers working on the Tetragon MCP Server.

## Prerequisites

- Go 1.22+
- Docker
- kind (for Kubernetes testing)
- kubectl
- Make

## Quick Start

```bash
git clone https://github.com/your-org/tetragon-mcp.git
cd tetragon-mcp
make dev-setup
make test
```

## Project Structure

```sh
tetragon-mcp/
├── cmd/tetragon-mcp/       # Main application
├── api/v1/mcp/             # MCP protocol types
├── pkg/
│   ├── config/             # Configuration
│   ├── mcp/                # MCP server implementation
│   └── tetragon/           # Tetragon client and event store
├── install/
│   ├── helm/               # Helm charts
│   └── kubernetes/         # K8s manifests
├── examples/               # Example configs
├── tests/                  # Tests
└── Makefile               # Build automation
```

## Development Workflow

### Kubernetes (Recommended)

```bash
# Setup with kind cluster
make dev-setup

# View logs
make dev-logs

# Run tests
make test

# Clean up
make dev-clean
```

### Local Development

```bash
# Build and run
make build
./build/tetragon-mcp --config examples/dev-config.yaml

# Or use Docker
make docker-run
```

## Testing

```bash
# Unit tests
make test

# Integration tests
make test-integration

# All tests
make test-all
```

## Coding Standards

### Go Style

- Follow [Effective Go](https://golang.org/doc/effective_go.html)
- Run `make fmt` before committing
- Use meaningful names
- Handle errors explicitly

### Error Handling

```go
// Good
if err := client.Connect(); err != nil {
    return fmt.Errorf("failed to connect: %w", err)
}

// Good
logger.WithError(err).Error("Connection failed")
```

### Logging

Use structured logging:

```go
logger.WithFields(logrus.Fields{
    "event_type": eventType,
    "process_id": pid,
}).Info("Event processed")
```

## Debugging

### Stdio Mode

```bash
# Test manually
echo '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}' | \
  ./build/tetragon-mcp --stdio --log-level=debug

# Debug with logs to stderr
./build/tetragon-mcp --stdio --log-level=debug 2>debug.log
```

### HTTP Mode

```bash
# Enable debug logging
./build/tetragon-mcp --log-level=debug

# Test endpoints
curl http://localhost:8080/health
```

## Common Issues

### Cannot connect to Tetragon

- Ensure cluster is running: `make dev-logs`
- Check service: `kubectl get svc -n tetragon-mcp`

### No events appearing

- Verify workloads: `kubectl get pods -n tetragon-mcp`
- Check logs: `kubectl logs -n tetragon-mcp deployment/tetragon-mcp`

### Build failures

- Clean and rebuild: `make dev-clean && make dev-setup`

## Resources

- [Tetragon Documentation](https://tetragon.cilium.io/)
- [Model Context Protocol](https://modelcontextprotocol.io/)
- [Go Documentation](https://golang.org/doc/)
