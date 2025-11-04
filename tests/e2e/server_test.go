package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"

	mcpapi "github.com/tetragon-mcp/server/api/v1/mcp"
	"github.com/tetragon-mcp/server/pkg/mcp"
	"github.com/tetragon-mcp/server/pkg/tetragon"
)

// E2ETestSuite defines the end-to-end test suite
type E2ETestSuite struct {
	suite.Suite
	server     *mcp.Server
	baseURL    string
	httpClient *http.Client
	cancel     context.CancelFunc
}

// SetupSuite runs before all tests in the suite
func (suite *E2ETestSuite) SetupSuite() {
	// Create a mock event store with some test data
	eventStore := tetragon.NewEventStore(1000, 3600)

	// Find an available port
	listener, err := net.Listen("tcp", ":0")
	require.NoError(suite.T(), err)
	port := listener.Addr().(*net.TCPAddr).Port
	listener.Close()

	// Create MCP server with the available port
	serverAddr := fmt.Sprintf(":%d", port)
	suite.server, err = mcp.NewServer(serverAddr, eventStore, nil)
	require.NoError(suite.T(), err)

	// Start server in background
	ctx, cancel := context.WithCancel(context.Background())
	suite.cancel = cancel
	suite.T().Cleanup(func() {
		cancel()
		time.Sleep(100 * time.Millisecond) // Give server time to shutdown
	})

	go func() {
		if err := suite.server.Start(ctx); err != nil && err != http.ErrServerClosed {
			suite.T().Logf("Server error: %v", err)
		}
	}()

	// Wait for server to start and test connectivity
	suite.baseURL = fmt.Sprintf("http://localhost:%d", port)
	suite.httpClient = &http.Client{
		Timeout: 10 * time.Second,
	}

	// Wait for server to be ready
	for i := 0; i < 50; i++ {
		resp, err := suite.httpClient.Get(suite.baseURL + "/health")
		if err == nil && resp.StatusCode == http.StatusOK {
			resp.Body.Close()
			break
		}
		if resp != nil {
			resp.Body.Close()
		}
		time.Sleep(20 * time.Millisecond)
		if i == 49 {
			suite.T().Fatal("Server failed to start within timeout")
		}
	}
}

func (suite *E2ETestSuite) TestHealthEndpoint() {
	resp, err := suite.httpClient.Get(suite.baseURL + "/health")
	require.NoError(suite.T(), err)
	defer resp.Body.Close()

	assert.Equal(suite.T(), http.StatusOK, resp.StatusCode)
	assert.Equal(suite.T(), "application/json", resp.Header.Get("Content-Type"))

	var health map[string]any
	err = json.NewDecoder(resp.Body).Decode(&health)
	require.NoError(suite.T(), err)

	assert.Equal(suite.T(), "healthy", health["status"])
	assert.Contains(suite.T(), health, "time")
}

func (suite *E2ETestSuite) TestMCPInitialize() {
	reqBody := bytes.NewBuffer([]byte(`{}`))
	resp, err := suite.httpClient.Post(suite.baseURL+"/mcp/v1/initialize", "application/json", reqBody)
	require.NoError(suite.T(), err)
	defer resp.Body.Close()

	assert.Equal(suite.T(), http.StatusOK, resp.StatusCode)

	var initResp mcpapi.MCPInitializeResponse
	err = json.NewDecoder(resp.Body).Decode(&initResp)
	require.NoError(suite.T(), err)

	assert.Equal(suite.T(), mcpapi.MCPVersion, initResp.ProtocolVersion)
	assert.Equal(suite.T(), "tetragon-mcp", initResp.ServerInfo.Name)
	assert.Equal(suite.T(), "1.0.0", initResp.ServerInfo.Version)
	assert.NotNil(suite.T(), initResp.Capabilities.Resources)
	assert.False(suite.T(), initResp.Capabilities.Resources.Subscribe)
}

func (suite *E2ETestSuite) TestMCPListResources() {
	reqBody := bytes.NewBuffer([]byte(`{}`))
	resp, err := suite.httpClient.Post(suite.baseURL+"/mcp/v1/resources/list", "application/json", reqBody)
	require.NoError(suite.T(), err)
	defer resp.Body.Close()

	assert.Equal(suite.T(), http.StatusOK, resp.StatusCode)

	var listResp mcpapi.MCPListResourcesResponse
	err = json.NewDecoder(resp.Body).Decode(&listResp)
	require.NoError(suite.T(), err)

	assert.GreaterOrEqual(suite.T(), len(listResp.Resources), 5, "Should have at least the core 5 resources plus new bucket and time-based resources")

	// Verify resource URIs
	resourceURIs := make([]string, len(listResp.Resources))
	for i, resource := range listResp.Resources {
		resourceURIs[i] = resource.URI
	}

	// Verify core resource URIs are present
	assert.Contains(suite.T(), resourceURIs, mcpapi.ResourceAllEvents)
	assert.Contains(suite.T(), resourceURIs, mcpapi.ResourceProcessExecEvents)
	assert.Contains(suite.T(), resourceURIs, mcpapi.ResourceProcessExitEvents)
	assert.Contains(suite.T(), resourceURIs, mcpapi.ResourceKprobeEvents)
	assert.Contains(suite.T(), resourceURIs, mcpapi.ResourceEventsSummary)

	// Verify new bucket navigation resources are present
	assert.Contains(suite.T(), resourceURIs, mcpapi.ResourceBucketsDaily)
	assert.Contains(suite.T(), resourceURIs, mcpapi.ResourceBucketsHourly)
	assert.Contains(suite.T(), resourceURIs, mcpapi.ResourceRecent)

	// Verify each resource has required fields
	for _, resource := range listResp.Resources {
		assert.NotEmpty(suite.T(), resource.URI)
		assert.NotEmpty(suite.T(), resource.Name)
		assert.NotEmpty(suite.T(), resource.Description)
		assert.Equal(suite.T(), "application/json", resource.MimeType)
	}
}

func (suite *E2ETestSuite) TestMCPReadResourceAllEvents() {
	reqBody := fmt.Sprintf(`{"uri": "%s"}`, mcpapi.ResourceAllEvents)
	resp, err := suite.httpClient.Post(suite.baseURL+"/mcp/v1/resources/read", "application/json", bytes.NewBuffer([]byte(reqBody)))
	require.NoError(suite.T(), err)
	defer resp.Body.Close()

	assert.Equal(suite.T(), http.StatusOK, resp.StatusCode)

	var readResp mcpapi.MCPReadResourceResponse
	err = json.NewDecoder(resp.Body).Decode(&readResp)
	require.NoError(suite.T(), err)

	// Should return empty contents since no events are in the mock store
	assert.NotNil(suite.T(), readResp.Contents)
	assert.IsType(suite.T(), []mcpapi.MCPResourceContent{}, readResp.Contents)
}

func (suite *E2ETestSuite) TestMCPReadResourceWithFilters() {
	reqBody := fmt.Sprintf(`{
		"uri": "%s",
		"filters": {
			"limit": 5,
			"start_time": "2025-01-01T00:00:00Z",
			"end_time": "2025-12-31T23:59:59Z"
		}
	}`, mcpapi.ResourceProcessExecEvents)

	resp, err := suite.httpClient.Post(suite.baseURL+"/mcp/v1/resources/read", "application/json", bytes.NewBuffer([]byte(reqBody)))
	require.NoError(suite.T(), err)
	defer resp.Body.Close()

	assert.Equal(suite.T(), http.StatusOK, resp.StatusCode)

	var readResp mcpapi.MCPReadResourceResponse
	err = json.NewDecoder(resp.Body).Decode(&readResp)
	require.NoError(suite.T(), err)

	assert.NotNil(suite.T(), readResp.Contents)
}

func (suite *E2ETestSuite) TestMCPInvalidResource() {
	reqBody := `{"uri": "invalid://resource"}`
	resp, err := suite.httpClient.Post(suite.baseURL+"/mcp/v1/resources/read", "application/json", bytes.NewBuffer([]byte(reqBody)))
	require.NoError(suite.T(), err)
	defer resp.Body.Close()

	assert.Equal(suite.T(), http.StatusBadRequest, resp.StatusCode)
}

func (suite *E2ETestSuite) TestMCPMalformedRequest() {
	reqBody := `{"invalid": json}`
	resp, err := suite.httpClient.Post(suite.baseURL+"/mcp/v1/resources/read", "application/json", bytes.NewBuffer([]byte(reqBody)))
	require.NoError(suite.T(), err)
	defer resp.Body.Close()

	assert.Equal(suite.T(), http.StatusBadRequest, resp.StatusCode)
}

func (suite *E2ETestSuite) TestMCPMissingURI() {
	reqBody := `{"filters": {"limit": 10}}`
	resp, err := suite.httpClient.Post(suite.baseURL+"/mcp/v1/resources/read", "application/json", bytes.NewBuffer([]byte(reqBody)))
	require.NoError(suite.T(), err)
	defer resp.Body.Close()

	assert.Equal(suite.T(), http.StatusBadRequest, resp.StatusCode)
}

func (suite *E2ETestSuite) TestHTTPMethods() {
	endpoints := []string{
		"/mcp/v1/initialize",
		"/mcp/v1/resources/list",
		"/mcp/v1/resources/read",
	}

	for _, endpoint := range endpoints {
		// Test GET (should fail)
		resp, err := suite.httpClient.Get(suite.baseURL + endpoint)
		require.NoError(suite.T(), err)
		resp.Body.Close()
		assert.Equal(suite.T(), http.StatusMethodNotAllowed, resp.StatusCode)

		// Test PUT (should fail)
		req, _ := http.NewRequest("PUT", suite.baseURL+endpoint, nil)
		resp, err = suite.httpClient.Do(req)
		require.NoError(suite.T(), err)
		resp.Body.Close()
		assert.Equal(suite.T(), http.StatusMethodNotAllowed, resp.StatusCode)
	}
}

func (suite *E2ETestSuite) TestCORSHeaders() {
	resp, err := suite.httpClient.Get(suite.baseURL + "/health")
	require.NoError(suite.T(), err)
	defer resp.Body.Close()

	// Check cache control header is set
	assert.Equal(suite.T(), "no-cache", resp.Header.Get("Cache-Control"))
}

func (suite *E2ETestSuite) TestConcurrentRequests() {
	const numRequests = 10
	results := make(chan error, numRequests)

	for i := 0; i < numRequests; i++ {
		go func() {
			resp, err := suite.httpClient.Get(suite.baseURL + "/health")
			if err != nil {
				results <- err
				return
			}
			resp.Body.Close()

			if resp.StatusCode != http.StatusOK {
				results <- fmt.Errorf("expected status 200, got %d", resp.StatusCode)
				return
			}

			results <- nil
		}()
	}

	// Wait for all requests to complete
	for i := 0; i < numRequests; i++ {
		err := <-results
		assert.NoError(suite.T(), err, "Concurrent request %d failed", i)
	}
}

func TestE2ETestSuite(t *testing.T) {
	suite.Run(t, new(E2ETestSuite))
}
