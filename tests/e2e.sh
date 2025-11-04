#!/bin/bash

# E2E Test Runner for Tetragon MCP Server
# This script sets up the environment and runs end-to-end tests

set -e

# Colors for output
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
NC='\033[0m' # No Color

# Configuration
MCP_SERVER_URL=${MCP_SERVER_URL:-"http://localhost:8080"}
TIMEOUT=${TIMEOUT:-30}

echo -e "${YELLOW}Starting Tetragon MCP Server E2E Tests...${NC}"

# Function to check if server is running
check_server() {
    echo "Checking if MCP server is running at $MCP_SERVER_URL..."
    
    for i in $(seq 1 $TIMEOUT); do
        if curl -s -f "$MCP_SERVER_URL/health" > /dev/null 2>&1; then
            echo -e "${GREEN}✓ Server is running${NC}"
            return 0
        fi
        echo "Waiting for server... ($i/$TIMEOUT)"
        sleep 1
    done
    
    echo -e "${RED}✗ Server is not responding after ${TIMEOUT}s${NC}"
    return 1
}

# Function to test health endpoint
test_health() {
    echo "Testing health endpoint..."
    
    response=$(curl -s "$MCP_SERVER_URL/health")
    if echo "$response" | jq -e '.status == "healthy"' > /dev/null 2>&1; then
        echo -e "${GREEN}✓ Health check passed${NC}"
        return 0
    else
        echo -e "${RED}✗ Health check failed${NC}"
        echo "Response: $response"
        return 1
    fi
}

# Function to test MCP initialization
test_mcp_initialize() {
    echo "Testing MCP initialization..."
    
    response=$(curl -s -X POST "$MCP_SERVER_URL/mcp/v1/initialize" \
        -H "Content-Type: application/json" \
        -d '{}')
    
    if echo "$response" | jq -e '.protocolVersion == "2024-11-05"' > /dev/null 2>&1; then
        echo -e "${GREEN}✓ MCP initialization passed${NC}"
        return 0
    else
        echo -e "${RED}✗ MCP initialization failed${NC}"
        echo "Response: $response"
        return 1
    fi
}

# Function to test resource listing
test_list_resources() {
    echo "Testing resource listing..."
    
    response=$(curl -s -X POST "$MCP_SERVER_URL/mcp/v1/resources/list" \
        -H "Content-Type: application/json" \
        -d '{}')
    
    resource_count=$(echo "$response" | jq -r '.resources | length')
    if [ "$resource_count" = "4" ]; then
        echo -e "${GREEN}✓ Resource listing passed (found $resource_count resources)${NC}"
        return 0
    else
        echo -e "${RED}✗ Resource listing failed (expected 4 resources, got $resource_count)${NC}"
        echo "Response: $response"
        return 1
    fi
}

# Function to test resource reading
test_read_resource() {
    echo "Testing resource reading..."
    
    response=$(curl -s -X POST "$MCP_SERVER_URL/mcp/v1/resources/read" \
        -H "Content-Type: application/json" \
        -d '{"uri": "tetragon://events"}')
    
    if echo "$response" | jq -e '.contents' > /dev/null 2>&1; then
        echo -e "${GREEN}✓ Resource reading passed${NC}"
        return 0
    else
        echo -e "${RED}✗ Resource reading failed${NC}"
        echo "Response: $response"
        return 1
    fi
}

# Function to test error handling
test_error_handling() {
    echo "Testing error handling..."
    
    # Test invalid resource URI
    status_code=$(curl -s -o /dev/null -w "%{http_code}" -X POST "$MCP_SERVER_URL/mcp/v1/resources/read" \
        -H "Content-Type: application/json" \
        -d '{"uri": "invalid://resource"}')
    
    if [ "$status_code" = "400" ]; then
        echo -e "${GREEN}✓ Error handling passed (got expected 400 status)${NC}"
        return 0
    else
        echo -e "${RED}✗ Error handling failed (expected 400, got $status_code)${NC}"
        return 1
    fi
}

# Function to test method validation
test_method_validation() {
    echo "Testing HTTP method validation..."
    
    # Test GET on POST-only endpoint
    status_code=$(curl -s -o /dev/null -w "%{http_code}" "$MCP_SERVER_URL/mcp/v1/initialize")
    
    if [ "$status_code" = "405" ]; then
        echo -e "${GREEN}✓ Method validation passed (got expected 405 status)${NC}"
        return 0
    else
        echo -e "${RED}✗ Method validation failed (expected 405, got $status_code)${NC}"
        return 1
    fi
}

# Function to run performance test
test_performance() {
    echo "Testing basic performance..."
    
    start_time=$(date +%s%N)
    
    for i in {1..10}; do
        curl -s "$MCP_SERVER_URL/health" > /dev/null
    done
    
    end_time=$(date +%s%N)
    duration=$(((end_time - start_time) / 1000000)) # Convert to milliseconds
    
    if [ $duration -lt 5000 ]; then # Less than 5 seconds for 10 requests
        echo -e "${GREEN}✓ Performance test passed (${duration}ms for 10 requests)${NC}"
        return 0
    else
        echo -e "${YELLOW}⚠ Performance test warning (${duration}ms for 10 requests)${NC}"
        return 0 # Don't fail on performance, just warn
    fi
}

# Main test execution
main() {
    echo -e "${YELLOW}Tetragon MCP Server E2E Test Suite${NC}"
    echo "Server URL: $MCP_SERVER_URL"
    echo "Timeout: ${TIMEOUT}s"
    echo ""
    
    # Check dependencies
    if ! command -v curl &> /dev/null; then
        echo -e "${RED}✗ curl is required but not installed${NC}"
        exit 1
    fi
    
    if ! command -v jq &> /dev/null; then
        echo -e "${RED}✗ jq is required but not installed${NC}"
        exit 1
    fi
    
    # Initialize test results
    total_tests=0
    passed_tests=0
    
    # Array of test functions
    tests=(
        "check_server"
        "test_health"
        "test_mcp_initialize"
        "test_list_resources"
        "test_read_resource"
        "test_error_handling"
        "test_method_validation"
        "test_performance"
    )
    
    # Run all tests
    for test in "${tests[@]}"; do
        total_tests=$((total_tests + 1))
        if $test; then
            passed_tests=$((passed_tests + 1))
        fi
        echo ""
    done
    
    # Summary
    echo -e "${YELLOW}=== Test Summary ===${NC}"
    echo "Total tests: $total_tests"
    echo "Passed: $passed_tests"
    echo "Failed: $((total_tests - passed_tests))"
    
    if [ $passed_tests -eq $total_tests ]; then
        echo -e "${GREEN}🎉 All tests passed!${NC}"
        exit 0
    else
        echo -e "${RED}❌ Some tests failed${NC}"
        exit 1
    fi
}

# Run main function
main "$@"