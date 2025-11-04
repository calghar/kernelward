# Contributing to Tetragon MCP Server

Contributions are welcome! This guide covers the basics of contributing to this project.

## Prerequisites

- Go 1.23+
- Docker Desktop
- kubectl and kind (for Kubernetes testing)
- Git

## Getting Started

1. Fork and clone the repository:

   ```bash
   git clone https://github.com/your-username/tetragon-mcp.git
   cd tetragon-mcp
   ```

2. Set up development environment:

   ```bash
   make dev-setup
   ```

3. Verify setup:

   ```bash
   make test
   ```

## Making Changes

1. Create a feature branch:

   ```bash
   git checkout -b feature/your-feature-name
   ```

2. Make your changes following the coding standards below

3. Test your changes:

   ```bash
   make test
   make lint
   ```

4. Commit and push:

   ```bash
   git commit -m "feat: description of your change"
   git push origin feature/your-feature-name
   ```

5. Open a pull request

## Commit Message Format

Use conventional commit format:

type: description

Examples:
feat: add WebSocket support
fix: resolve memory leak in event store
docs: update installation instructions
test: add tests for event filtering

## Coding Standards

### Go Style

- Follow [Effective Go](https://golang.org/doc/effective_go.html) guidelines
- Run `make fmt` before committing
- Use meaningful names for functions and variables
- Handle errors explicitly

### Error Handling

```go
// Good: Wrap errors with context
if err := client.Connect(); err != nil {
    return fmt.Errorf("failed to connect: %w", err)
}

// Good: Structured logging
logger.WithError(err).WithField("address", addr).Error("Connection failed")
```

### Testing

- Write tests for new features
- Test error conditions, not just happy paths
- Run `make test` before submitting

## Pull Requests

Include in your PR:

- Clear description of the change
- Link to related issues if any
- Test results
- Any breaking changes noted

## Questions?

- Open a GitHub Issue for bugs or feature requests
- Start a Discussion for questions

Thanks for contributing!
