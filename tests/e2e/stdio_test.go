package e2e

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"

	mcpapi "github.com/tetragon-mcp/server/api/v1/mcp"
)

type StdioTestSuite struct {
	suite.Suite
	binaryPath string
}

// SetupSuite runs before all tests in the suite
func (suite *StdioTestSuite) SetupSuite() {
	// Build the binary for testing
	suite.binaryPath = "../../build/tetragon-mcp"

	// Ensure binary exists or build it
	if err := suite.buildBinary(); err != nil {
		suite.T().Skipf("Failed to build binary for stdio testing: %v", err)
	}
}

// buildBinary builds the tetragon-mcp binary if it doesn't exist
func (suite *StdioTestSuite) buildBinary() error {
	cmd := exec.Command("make", "build")
	cmd.Dir = "../.."
	return cmd.Run()
}

// sendJSONRPCMessage sends a JSON-RPC message to stdio and returns the response
func (suite *StdioTestSuite) sendJSONRPCMessage(input string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, suite.binaryPath, "--stdio", "--log-level=error")

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}

	if err := cmd.Start(); err != nil {
		return nil, err
	}

	// Send input
	_, err = stdin.Write([]byte(input + "\n"))
	if err != nil {
		return nil, err
	}
	stdin.Close()

	// Wait for completion
	if err := cmd.Wait(); err != nil {
		suite.T().Logf("stderr: %s", stderr.String())
		return stdout.Bytes(), err
	}

	return stdout.Bytes(), nil
}

// parseJSONRPCResponse parses multiple JSON-RPC responses from output
func (suite *StdioTestSuite) parseJSONRPCResponse(output []byte) []map[string]interface{} {
	var responses []map[string]interface{}

	scanner := bufio.NewScanner(bytes.NewReader(output))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}

		var response map[string]interface{}
		if err := json.Unmarshal([]byte(line), &response); err != nil {
			suite.T().Logf("Failed to parse JSON line: %s, error: %v", line, err)
			continue
		}
		responses = append(responses, response)
	}

	return responses
}

func (suite *StdioTestSuite) TestStdioInitialize() {
	input := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`

	output, err := suite.sendJSONRPCMessage(input)
	require.NoError(suite.T(), err)

	responses := suite.parseJSONRPCResponse(output)
	require.Len(suite.T(), responses, 1, "Expected exactly one response")

	response := responses[0]
	assert.Equal(suite.T(), "2.0", response["jsonrpc"])
	assert.Equal(suite.T(), float64(1), response["id"])
	assert.Contains(suite.T(), response, "result")

	// Verify initialize response structure
	result := response["result"].(map[string]interface{})
	assert.Contains(suite.T(), result, "protocolVersion")
	assert.Contains(suite.T(), result, "capabilities")
	assert.Contains(suite.T(), result, "serverInfo")
}

func (suite *StdioTestSuite) TestStdioResourcesList() {
	input := `{"jsonrpc":"2.0","id":2,"method":"resources/list","params":{}}`

	output, err := suite.sendJSONRPCMessage(input)
	require.NoError(suite.T(), err)

	responses := suite.parseJSONRPCResponse(output)
	require.Len(suite.T(), responses, 1, "Expected exactly one response")

	response := responses[0]
	assert.Equal(suite.T(), "2.0", response["jsonrpc"])
	assert.Equal(suite.T(), float64(2), response["id"])
	assert.Contains(suite.T(), response, "result")

	// Verify resources list structure
	result := response["result"].(map[string]interface{})
	assert.Contains(suite.T(), result, "resources")

	resources := result["resources"].([]interface{})
	assert.GreaterOrEqual(suite.T(), len(resources), 5, "Should have at least the core 5 resources plus new bucket and time-based resources") // all events, process-exec, process-exit, kprobe, summary

	// Verify each resource has required fields
	for i, resourceInterface := range resources {
		resource := resourceInterface.(map[string]interface{})
		assert.Contains(suite.T(), resource, "uri", "Resource %d missing uri", i)
		assert.Contains(suite.T(), resource, "name", "Resource %d missing name", i)
		assert.Contains(suite.T(), resource, "description", "Resource %d missing description", i)
		assert.Contains(suite.T(), resource, "mimeType", "Resource %d missing mimeType", i)
	}
}

func (suite *StdioTestSuite) TestStdioResourcesRead() {
	input := `{"jsonrpc":"2.0","id":3,"method":"resources/read","params":{"uri":"tetragon://events/summary"}}`

	output, err := suite.sendJSONRPCMessage(input)
	require.NoError(suite.T(), err)

	responses := suite.parseJSONRPCResponse(output)
	require.Len(suite.T(), responses, 1, "Expected exactly one response")

	response := responses[0]
	assert.Equal(suite.T(), "2.0", response["jsonrpc"])
	assert.Equal(suite.T(), float64(3), response["id"])
	assert.Contains(suite.T(), response, "result")

	// Verify resource read response structure
	result := response["result"].(map[string]interface{})
	assert.Contains(suite.T(), result, "contents")

	contents := result["contents"].([]interface{})
	assert.Len(suite.T(), contents, 1, "Expected exactly one content item")

	content := contents[0].(map[string]interface{})
	assert.Equal(suite.T(), "tetragon://events/summary", content["uri"])
	assert.Contains(suite.T(), content, "text")
	assert.Equal(suite.T(), "application/json", content["mimeType"])
}

func (suite *StdioTestSuite) TestStdioInvalidMethod() {
	input := `{"jsonrpc":"2.0","id":4,"method":"invalid/method","params":{}}`

	output, err := suite.sendJSONRPCMessage(input)
	require.NoError(suite.T(), err)

	responses := suite.parseJSONRPCResponse(output)
	require.Len(suite.T(), responses, 1, "Expected exactly one response")

	response := responses[0]
	assert.Equal(suite.T(), "2.0", response["jsonrpc"])
	assert.Equal(suite.T(), float64(4), response["id"])
	assert.Contains(suite.T(), response, "error")

	// Verify error structure
	errorObj := response["error"].(map[string]interface{})
	assert.Equal(suite.T(), float64(mcpapi.JSONRPCErrorMethodNotFound), errorObj["code"])
	assert.Contains(suite.T(), errorObj["message"], "Method not found")
}

func (suite *StdioTestSuite) TestStdioInvalidJSON() {
	input := `{"invalid json"`

	output, err := suite.sendJSONRPCMessage(input)
	require.NoError(suite.T(), err)

	responses := suite.parseJSONRPCResponse(output)
	require.Len(suite.T(), responses, 1, "Expected exactly one response")

	response := responses[0]
	assert.Equal(suite.T(), "2.0", response["jsonrpc"])
	// ID could be nil or 0 for malformed requests where ID cannot be extracted
	id := response["id"]
	assert.True(suite.T(), id == nil || id == float64(0), "ID should be nil or 0 for malformed requests")
	assert.Contains(suite.T(), response, "error")

	// Verify error structure
	errorObj := response["error"].(map[string]interface{})
	assert.Equal(suite.T(), float64(mcpapi.JSONRPCErrorParse), errorObj["code"])
}

func (suite *StdioTestSuite) TestStdioMultipleMessages() {
	input := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}
{"jsonrpc":"2.0","id":2,"method":"resources/list","params":{}}`

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, suite.binaryPath, "--stdio", "--log-level=error")

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	stdin, err := cmd.StdinPipe()
	require.NoError(suite.T(), err)

	require.NoError(suite.T(), cmd.Start())

	// Send multiple messages
	_, err = stdin.Write([]byte(input))
	require.NoError(suite.T(), err)
	stdin.Close()

	// Wait for completion
	require.NoError(suite.T(), cmd.Wait())

	responses := suite.parseJSONRPCResponse(stdout.Bytes())
	assert.Len(suite.T(), responses, 2, "Expected two responses")

	// Verify first response (initialize)
	assert.Equal(suite.T(), float64(1), responses[0]["id"])
	assert.Contains(suite.T(), responses[0], "result")

	// Verify second response (resources/list)
	assert.Equal(suite.T(), float64(2), responses[1]["id"])
	assert.Contains(suite.T(), responses[1], "result")
}

func TestStdioTestSuite(t *testing.T) {
	suite.Run(t, new(StdioTestSuite))
}
