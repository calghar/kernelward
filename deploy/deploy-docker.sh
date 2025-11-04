#!/bin/bash

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PROJECT_ROOT="$(dirname "$SCRIPT_DIR")"

# Configuration
IMAGE_TAG="${IMAGE_TAG:-latest}"
DEPLOYMENT_TYPE="${DEPLOYMENT_TYPE:-local}"
CONFIG_FILE="${CONFIG_FILE:-}"

usage() {
    echo "Usage: $0 [OPTIONS]"
    echo ""
    echo "Deploy Tetragon MCP Server with Docker"
    echo ""
    echo "Options:"
    echo "  -t, --type TYPE        Deployment type: local, production, dev (default: local)"
    echo "  -c, --config FILE      Configuration file path"
    echo "  -i, --image TAG        Docker image tag (default: latest)"
    echo "  -h, --help            Show this help message"
    echo ""
    echo "Examples:"
    echo "  $0 --type local"
    echo "  $0 --type production --config /opt/tetragon-mcp/config.yaml"
    echo "  $0 --type dev --image dev-v1.0.0"
}

while [[ $# -gt 0 ]]; do
    case $1 in
        -t|--type)
            DEPLOYMENT_TYPE="$2"
            shift 2
            ;;
        -c|--config)
            CONFIG_FILE="$2"
            shift 2
            ;;
        -i|--image)
            IMAGE_TAG="$2"
            shift 2
            ;;
        -h|--help)
            usage
            exit 0
            ;;
        *)
            echo "Unknown option: $1"
            usage
            exit 1
            ;;
    esac
done

validate_deployment_type() {
    case "$DEPLOYMENT_TYPE" in
        local|production|dev)
            ;;
        *)
            echo "Error: Invalid deployment type '$DEPLOYMENT_TYPE'"
            echo "Valid types: local, production, dev"
            exit 1
            ;;
    esac
}

build_image() {
    echo "Building Docker image: tetragon-mcp:$IMAGE_TAG"
    cd "$PROJECT_ROOT"
    docker build -t "tetragon-mcp:$IMAGE_TAG" .
}

deploy_local() {
    echo "Deploying for local development..."
    
    CONFIG_FILE="${CONFIG_FILE:-$PROJECT_ROOT/examples/dev-config.yaml}"
    
    if [[ ! -f "$CONFIG_FILE" ]]; then
        echo "Error: Configuration file not found: $CONFIG_FILE"
        exit 1
    fi
    
    docker run -d \
        --name tetragon-mcp-local \
        -p 8080:8080 \
        -v "$CONFIG_FILE:/etc/tetragon-mcp/config.yaml:ro" \
        --restart unless-stopped \
        "tetragon-mcp:$IMAGE_TAG"
    
    echo "Local deployment completed"
    echo "MCP server available at: http://localhost:8080"
}

deploy_production() {
    echo "Deploying for production..."
    
    CONFIG_FILE="${CONFIG_FILE:-$PROJECT_ROOT/examples/docker-production-config.yaml}"
    CERTS_DIR="${CERTS_DIR:-/opt/tetragon-mcp/certs}"
    
    if [[ ! -f "$CONFIG_FILE" ]]; then
        echo "Error: Configuration file not found: $CONFIG_FILE"
        exit 1
    fi
    
    if [[ ! -d "$CERTS_DIR" ]]; then
        echo "Warning: Certificates directory not found: $CERTS_DIR"
        echo "Make sure to mount certificates if using TLS authentication"
    fi
    
    docker run -d \
        --name tetragon-mcp-production \
        -p 8080:8080 \
        -v "$CONFIG_FILE:/etc/tetragon-mcp/config.yaml:ro" \
        -v "$CERTS_DIR:/etc/certs:ro" \
        --restart unless-stopped \
        --log-driver json-file \
        --log-opt max-size=100m \
        --log-opt max-file=3 \
        "tetragon-mcp:$IMAGE_TAG"
    
    echo "Production deployment completed"
    echo "MCP server running with configuration: $CONFIG_FILE"
}

deploy_dev() {
    echo "Deploying for development with debug logging..."
    
    CONFIG_FILE="${CONFIG_FILE:-$PROJECT_ROOT/examples/dev-config.yaml}"
    
    docker run -d \
        --name tetragon-mcp-dev \
        -p 8081:8080 \
        -v "$CONFIG_FILE:/etc/tetragon-mcp/config.yaml:ro" \
        -e TETRAGON_MCP_LOG_LEVEL=debug \
        --restart "no" \
        "tetragon-mcp:$IMAGE_TAG"
    
    echo "Development deployment completed"
    echo "MCP server available at: http://localhost:8081"
    echo "Debug logging enabled"
}

cleanup_existing() {
    local container_name="$1"
    if docker ps -a --format '{{.Names}}' | grep -q "^${container_name}$"; then
        echo "Removing existing container: $container_name"
        docker stop "$container_name" >/dev/null 2>&1 || true
        docker rm "$container_name" >/dev/null 2>&1 || true
    fi
}

main() {
    validate_deployment_type
    
    echo "Starting deployment with type: $DEPLOYMENT_TYPE"
    
    build_image
    
    case "$DEPLOYMENT_TYPE" in
        local)
            cleanup_existing "tetragon-mcp-local"
            deploy_local
            ;;
        production)
            cleanup_existing "tetragon-mcp-production"
            deploy_production
            ;;
        dev)
            cleanup_existing "tetragon-mcp-dev"
            deploy_dev
            ;;
    esac
    
    echo ""
    echo "Deployment completed successfully!"
    echo "Check logs with: docker logs tetragon-mcp-$DEPLOYMENT_TYPE"
    echo "Check health: curl http://localhost:8080/health"
}

main