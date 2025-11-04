# Tests

This directory contains the test suite for the Tetragon MCP Server.

## Test Structure

### Integration Tests (`integration_test.go`)

- Tests core functionality without external dependencies
- Validates API types, configuration, and basic server operations
- Fast-running tests suitable for development and CI

### E2E Tests (`e2e/`)

- Full end-to-end tests with actual server instances
- Tests HTTP endpoints, MCP protocol compliance
- More comprehensive but slower-running tests

### E2E Script (`e2e.sh`)

- Bash script for testing against a running server
- Uses curl and jq to validate API responses
- Can be run against development or production deployments

## Running Tests

### All Tests

```bash
make test-all
```

### Unit Tests Only

```bash
make test
```

### Integration Tests

```bash
make test-integration
```

### E2E Tests

```bash
# Automatically sets up and tears down environment
make test-e2e

# Or run against existing server
MCP_SERVER_URL=http://localhost:8080 ./tests/e2e.sh
```

### With Coverage

```bash
make test-coverage
```

## Test Requirements

### Dependencies

- Go 1.22+
- [testify](https://github.com/stretchr/testify) testing framework
- curl (for E2E script)
- jq (for E2E script)

### For E2E Tests

- Docker (for containerized tests)
- kind (for Kubernetes tests)
- kubectl (for Kubernetes tests)

## Writing Tests

**Integration Tests**:

```go
func TestYourFeature(t *testing.T) {
    // Test setup
    assert := assert.New(t)
    
    // Test logic
    result := YourFunction()
    
    // Assertions
    assert.Equal(expected, result)
}
```

**E2E Tests**:

```go
func (suite *E2ETestSuite) TestYourEndpoint() {
    resp, err := suite.httpClient.Get(suite.baseURL + "/your-endpoint")
    require.NoError(suite.T(), err)
    defer resp.Body.Close()
    
    assert.Equal(suite.T(), http.StatusOK, resp.StatusCode)
}
```

## CI Integration

The tests are automatically run in GitHub Actions:

- **Unit tests**: Run on every PR and push
- **Integration tests**: Run on every PR and push  
- **E2E tests**: Run on main branch pushes
- **Coverage**: Uploaded to Codecov

## Test Data

Tests use mock data and do not require external Tetragon instances. The E2E tests can optionally connect to real Tetragon deployments by setting:

```bash
export TETRAGON_ADDRESS=your-tetragon-server:54321
```

## Debugging

### Verbose Output

```bash
go test -v ./tests/
```

### Specific Test

```bash
go test -v ./tests/ -run TestSpecificFunction
```

### E2E Debug

```bash
export MCP_SERVER_URL=http://localhost:8080
export TIMEOUT=60
./tests/e2e.sh
```
