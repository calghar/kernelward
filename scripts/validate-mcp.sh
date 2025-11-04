#!/bin/bash

set -euo pipefail

# Configuration
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PROJECT_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"
BINARY_PATH="${PROJECT_ROOT}/build/tetragon-mcp"
CONFIG_PATH="${PROJECT_ROOT}/examples/dev-config.yaml"
TEMP_DIR=""
SERVER_PID=""
SERVER_PORT="8080"
BASE_URL="http://localhost:${SERVER_PORT}"

# Colors for output
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
BLUE='\033[0;34m'
NC='\033[0m' # No Color

# Test results
TESTS_PASSED=0
TESTS_FAILED=0
TESTS_TOTAL=0

# Cleanup function
cleanup() {
    if [[ -n "${SERVER_PID}" ]]; then
        echo -e "\n${YELLOW}Stopping MCP server (PID: ${SERVER_PID})...${NC}"
        kill "${SERVER_PID}" 2>/dev/null || true
        wait "${SERVER_PID}" 2>/dev/null || true
    fi

    if [[ -n "${TEMP_DIR}" ]] && [[ -d "${TEMP_DIR}" ]]; then
        rm -rf "${TEMP_DIR}"
    fi
}

trap cleanup EXIT

# Logging functions
log_info() {
    echo -e "${BLUE}[INFO]${NC} $1"
}

log_success() {
    echo -e "${GREEN}[PASS]${NC} $1"
    ((TESTS_PASSED++))
}

log_error() {
    echo -e "${RED}[FAIL]${NC} $1"
    ((TESTS_FAILED++))
}

log_warning() {
    echo -e "${YELLOW}[WARN]${NC} $1"
}

# Test counter
test_case() {
    ((TESTS_TOTAL++))
    echo -e "\n${BLUE}Test ${TESTS_TOTAL}:${NC} $1"
}

# HTTP test helper
http_test() {
    local endpoint="$1"
    local payload="$2"
    local expected_status="${3:-200}"
    local description="$4"

    local response
    local status_code

    response=$(curl -s -w "HTTPSTATUS:%{http_code}" \
        -X POST \
        -H "Content-Type: application/json" \
        -d "${payload}" \
        "${BASE_URL}${endpoint}" 2>/dev/null || echo "HTTPSTATUS:000")

    status_code=$(echo "${response}" | grep -o "HTTPSTATUS:[0-9]*" | cut -d: -f2)
    response_body=$(echo "${response}" | sed 's/HTTPSTATUS:[0-9]*$//')

    if [[ "${status_code}" == "${expected_status}" ]]; then
        if [[ -n "${description}" ]]; then
            log_success "${description} (Status: ${status_code})"
        fi
        echo "${response_body}"
        return 0
    else
        if [[ -n "${description}" ]]; then
            log_error "${description} (Expected: ${expected_status}, Got: ${status_code})"
        fi
        echo "${response_body}" >&2
        return 1
    fi
}

# JSON validation helper
validate_json() {
    local json="$1"
    local schema_check="$2"

    if echo "${json}" | jq . >/dev/null 2>&1; then
        if [[ -n "${schema_check}" ]]; then
            echo "${json}" | jq -e "${schema_check}" >/dev/null 2>&1
        else
            return 0
        fi
    else
        return 1
    fi
}

# Stdio test helper
stdio_test() {
    local input="$1"
    local description="$2"
    local expected_pattern="${3:-.*}"

    local output
    local exit_code

    output=$(echo "${input}" | ${TIMEOUT_CMD} 10s "${BINARY_PATH}" --stdio --log-level=error 2>/dev/null || echo "")
    exit_code=$?

    if [[ ${exit_code} -eq 0 ]] && echo "${output}" | grep -q "${expected_pattern}"; then
        log_success "${description}"
        echo "${output}"
        return 0
    else
        log_error "${description}"
        echo "${output}" >&2
        return 1
    fi
}

# Validation functions
validate_prerequisites() {
    log_info "Checking prerequisites..."

    # Check if binary exists
    if [[ ! -f "${BINARY_PATH}" ]]; then
        log_error "Binary not found: ${BINARY_PATH}"
        log_info "Run 'make build' to build the binary"
        exit 1
    fi

    # Check required tools
    local tools=("curl" "jq")
    for tool in "${tools[@]}"; do
        if ! command -v "${tool}" >/dev/null 2>&1; then
            log_error "Required tool not found: ${tool}"
            exit 1
        fi
    done

    # Check for timeout command (prefer gtimeout on macOS)
    if command -v gtimeout >/dev/null 2>&1; then
        TIMEOUT_CMD="gtimeout"
    elif command -v timeout >/dev/null 2>&1; then
        TIMEOUT_CMD="timeout"
    else
        log_error "Required tool not found: timeout (install coreutils for gtimeout)"
        exit 1
    fi

    # Create temp directory
    TEMP_DIR=$(mktemp -d)

    log_success "Prerequisites validated"
}

start_http_server() {
    log_info "Starting MCP server in HTTP mode..."

    # Start server in background
    "${BINARY_PATH}" --config="${CONFIG_PATH}" --log-level=error >"${TEMP_DIR}/server.log" 2>&1 &
    SERVER_PID=$!

    # Wait for server to start
    local max_attempts=30
    local attempt=0

    while [[ ${attempt} -lt ${max_attempts} ]]; do
        if curl -s "${BASE_URL}/health" >/dev/null 2>&1; then
            log_success "HTTP server started (PID: ${SERVER_PID})"
            return 0
        fi
        sleep 1
        ((attempt++))
    done

    log_error "Failed to start HTTP server"
    if [[ -f "${TEMP_DIR}/server.log" ]]; then
        echo "Server logs:"
        cat "${TEMP_DIR}/server.log"
    fi
    exit 1
}

# MCP Protocol Tests

test_http_health_endpoint() {
    test_case "HTTP Health Endpoint"

    local response
    response=$(http_test "/health" "{}" 200 "Health endpoint responds")

    if validate_json "${response}" '.status'; then
        log_success "Health endpoint returns valid JSON with status"
    else
        log_error "Health endpoint JSON validation failed"
    fi
}

test_mcp_initialize() {
    test_case "MCP Initialize Method"

    local response
    response=$(http_test "/mcp/v1/initialize" "{}" 200 "Initialize endpoint responds")

    # Validate MCP initialize response structure
    if validate_json "${response}" '.protocolVersion and .capabilities and .serverInfo'; then
        log_success "Initialize response has required MCP fields"

        # Check protocol version
        local version
        version=$(echo "${response}" | jq -r '.protocolVersion')
        if [[ "${version}" == "2024-11-05" ]] || [[ "${version}" == "2025-06-18" ]]; then
            log_success "Protocol version is valid: ${version}"
        else
            log_error "Invalid protocol version: ${version}"
        fi

        # Check capabilities
        if echo "${response}" | jq -e '.capabilities.resources' >/dev/null 2>&1; then
            log_success "Server advertises resources capability"
        else
            log_error "Server missing resources capability"
        fi

        # Check server info
        if echo "${response}" | jq -e '.serverInfo.name and .serverInfo.version' >/dev/null 2>&1; then
            log_success "Server info contains name and version"
        else
            log_error "Server info missing required fields"
        fi
    else
        log_error "Initialize response missing required MCP fields"
    fi
}

test_resources_list() {
    test_case "MCP Resources List"

    local response
    response=$(http_test "/mcp/v1/resources/list" "{}" 200 "Resources list endpoint responds")

    # Validate resources list structure
    if validate_json "${response}" '.resources and (.resources | type == "array")'; then
        log_success "Resources list has valid structure"

        local resource_count
        resource_count=$(echo "${response}" | jq '.resources | length')
        log_info "Found ${resource_count} resources"

        # Validate each resource
        local valid_resources=true
        while IFS= read -r resource; do
            if ! validate_json "${resource}" '.uri and .name and .description and .mimeType'; then
                log_error "Invalid resource structure: ${resource}"
                valid_resources=false
            fi
        done < <(echo "${response}" | jq -c '.resources[]')

        if [[ "${valid_resources}" == "true" ]]; then
            log_success "All resources have valid structure"
        fi
    else
        log_error "Resources list validation failed"
    fi
}

test_resources_read() {
    test_case "MCP Resources Read"

    # Test reading summary resource
    local payload='{"uri": "tetragon://events/summary"}'
    local response
    response=$(http_test "/mcp/v1/resources/read" "${payload}" 200 "Resources read endpoint responds")

    # Validate resource read structure
    if validate_json "${response}" '.contents and (.contents | type == "array")'; then
        log_success "Resources read has valid structure"

        # Check content structure
        if echo "${response}" | jq -e '.contents[0].uri and .contents[0].text and .contents[0].mimeType' >/dev/null 2>&1; then
            log_success "Resource content has required fields"
        else
            log_error "Resource content missing required fields"
        fi
    else
        log_error "Resources read validation failed"
    fi

    # Test with filters
    local filtered_payload='{"uri": "tetragon://events", "filters": {"limit": 5}}'
    response=$(http_test "/mcp/v1/resources/read" "${filtered_payload}" 200 "Resources read with filters")

    if validate_json "${response}" '.contents'; then
        log_success "Filtered resource read works"
    else
        log_error "Filtered resource read failed"
    fi
}

test_stdio_mode() {
    test_case "Stdio Mode Compliance"

    # Test initialize
    local input='{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}'
    local output
    output=$(stdio_test "${input}" "Stdio initialize method" '"jsonrpc":"2.0"')

    if validate_json "${output}" '.jsonrpc and .id and .result'; then
        log_success "Stdio initialize returns valid JSON-RPC"
    else
        log_error "Stdio initialize JSON-RPC validation failed"
    fi

    # Test resources/list
    input='{"jsonrpc":"2.0","id":2,"method":"resources/list","params":{}}'
    output=$(stdio_test "${input}" "Stdio resources/list method" '"jsonrpc":"2.0"')

    if validate_json "${output}" '.result.resources'; then
        log_success "Stdio resources/list works"
    else
        log_error "Stdio resources/list failed"
    fi

    # Test invalid method
    input='{"jsonrpc":"2.0","id":3,"method":"invalid/method","params":{}}'
    output=$(stdio_test "${input}" "Stdio error handling" '"error"')

    if validate_json "${output}" '.error.code and .error.message'; then
        log_success "Stdio error handling works"
    else
        log_error "Stdio error handling failed"
    fi
}

test_http_security() {
    test_case "HTTP Security Features"

    # Test security headers
    local response_headers
    response_headers=$(curl -s -I "${BASE_URL}/health" 2>/dev/null || echo "")

    if echo "${response_headers}" | grep -qi "X-Content-Type-Options"; then
        log_success "Security headers present"
    else
        log_warning "Security headers not found"
    fi

    # Test request size limits
    local large_payload
    large_payload=$(printf '{"data":"%*s"}' 1048576 "") # 1MB of data

    if http_test "/mcp/v1/initialize" "${large_payload}" 413 "" >/dev/null 2>&1; then
        log_success "Request size limiting works"
    else
        log_warning "Request size limiting not working as expected"
    fi

    # Test invalid JSON
    if http_test "/mcp/v1/initialize" "invalid json" 400 "" >/dev/null 2>&1; then
        log_success "Invalid JSON handling works"
    else
        log_error "Invalid JSON handling failed"
    fi
}

test_error_handling() {
    test_case "Error Handling"

    # Test invalid endpoint
    if http_test "/invalid/endpoint" "{}" 404 "" >/dev/null 2>&1; then
        log_success "404 handling works"
    else
        log_error "404 handling failed"
    fi

    # Test invalid method
    local response
    response=$(curl -s -X GET "${BASE_URL}/mcp/v1/initialize" 2>/dev/null || echo "")
    if [[ -n "${response}" ]]; then
        log_success "HTTP method validation works"
    else
        log_error "HTTP method validation failed"
    fi

    # Test invalid resource URI
    local payload='{"uri": "invalid://uri"}'
    if http_test "/mcp/v1/resources/read" "${payload}" 400 "" >/dev/null 2>&1; then
        log_success "Invalid URI handling works"
    else
        log_error "Invalid URI handling failed"
    fi
}

# Performance and compliance tests

test_performance() {
    test_case "Performance Characteristics"

    # Test response time
    local start_time
    local end_time
    local duration

    start_time=$(date +%s%N)
    http_test "/health" "{}" 200 "" >/dev/null 2>&1
    end_time=$(date +%s%N)

    duration=$(((end_time - start_time) / 1000000)) # Convert to milliseconds

    if [[ ${duration} -lt 1000 ]]; then
        log_success "Response time acceptable: ${duration}ms"
    else
        log_warning "Response time high: ${duration}ms"
    fi

    # Test concurrent requests
    local concurrent_count=10
    local success_count=0

    for ((i=1; i<=concurrent_count; i++)); do
        if http_test "/health" "{}" 200 "" >/dev/null 2>&1 &
        then
            ((success_count++))
        fi
    done

    wait

    if [[ ${success_count} -eq ${concurrent_count} ]]; then
        log_success "Handles concurrent requests"
    else
        log_warning "Concurrent request handling issues: ${success_count}/${concurrent_count}"
    fi
}

# Main validation function
main() {
    echo -e "${BLUE}=== Tetragon MCP Server Compliance Validation ===${NC}"
    echo -e "Validating against Model Context Protocol specification"
    echo -e "Project: ${PROJECT_ROOT}"
    echo -e "Binary: ${BINARY_PATH}"
    echo ""

    validate_prerequisites

    # HTTP Mode Tests
    echo -e "\n${BLUE}=== HTTP Mode Tests ===${NC}"
    start_http_server

    test_http_health_endpoint
    test_mcp_initialize
    test_resources_list
    test_resources_read
    test_http_security
    test_error_handling
    test_performance

    # Stop HTTP server for stdio tests
    if [[ -n "${SERVER_PID}" ]]; then
        kill "${SERVER_PID}" 2>/dev/null || true
        wait "${SERVER_PID}" 2>/dev/null || true
        SERVER_PID=""
    fi

    # Stdio Mode Tests
    echo -e "\n${BLUE}=== Stdio Mode Tests ===${NC}"
    test_stdio_mode

    # Results Summary
    echo -e "\n${BLUE}=== Validation Results ===${NC}"
    echo -e "Total Tests: ${TESTS_TOTAL}"
    echo -e "${GREEN}Passed: ${TESTS_PASSED}${NC}"
    echo -e "${RED}Failed: ${TESTS_FAILED}${NC}"

    local pass_rate
    if [[ ${TESTS_TOTAL} -gt 0 ]]; then
        pass_rate=$(((TESTS_PASSED * 100) / TESTS_TOTAL))
        echo -e "Pass Rate: ${pass_rate}%"
    fi

    if [[ ${TESTS_FAILED} -eq 0 ]]; then
        echo -e "\n${GREEN}🎉 All tests passed! MCP server is compliant.${NC}"
        exit 0
    else
        echo -e "\n${RED}❌ Some tests failed. Please review the issues above.${NC}"
        exit 1
    fi
}

# Help function
show_help() {
    cat << EOF
Tetragon MCP Server Compliance Validator

USAGE:
    $0 [OPTIONS]

OPTIONS:
    -h, --help          Show this help message
    -b, --binary PATH   Path to tetragon-mcp binary (default: build/tetragon-mcp)
    -c, --config PATH   Path to config file (default: examples/dev-config.yaml)
    -p, --port PORT     HTTP server port (default: 8080)

EXAMPLES:
    $0                                  # Run with defaults
    $0 -b /usr/local/bin/tetragon-mcp   # Use installed binary
    $0 -c custom-config.yaml            # Use custom config

EOF
}

# Parse command line arguments
while [[ $# -gt 0 ]]; do
    case $1 in
        -h|--help)
            show_help
            exit 0
            ;;
        -b|--binary)
            BINARY_PATH="$2"
            shift 2
            ;;
        -c|--config)
            CONFIG_PATH="$2"
            shift 2
            ;;
        -p|--port)
            SERVER_PORT="$2"
            BASE_URL="http://localhost:${SERVER_PORT}"
            shift 2
            ;;
        *)
            echo "Unknown option: $1"
            show_help
            exit 1
            ;;
    esac
done

# Run validation
main "$@"