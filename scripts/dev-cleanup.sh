#!/bin/bash
# dev-cleanup.sh - Automated cleanup script for Tetragon MCP development environment

set -e

# Colors for output
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
BLUE='\033[0;34m'
NC='\033[0m' # No Color

# Configuration
CLUSTER_NAME="tetragon-mcp"
NAMESPACE="tetragon-mcp"
DOCKER_IMAGES=("tetragon-mcp:latest" "workload-generator:latest")
DOCKER_CONTAINERS=("tetragon-mcp-local" "tetragon-mcp-production" "tetragon-mcp-dev")

# Logging functions
log_info() {
    echo -e "${BLUE}[INFO]${NC} $1"
}

log_success() {
    echo -e "${GREEN}[SUCCESS]${NC} $1"
}

log_warning() {
    echo -e "${YELLOW}[WARNING]${NC} $1"
}

log_error() {
    echo -e "${RED}[ERROR]${NC} $1"
}

# Function to check if command exists
command_exists() {
    command -v "$1" >/dev/null 2>&1
}

# Function to clean up kind cluster
cleanup_kind_cluster() {
    log_info "Cleaning up kind cluster: $CLUSTER_NAME"

    if ! command_exists kind; then
        log_warning "kind not found, skipping cluster cleanup"
        return 0
    fi

    if kind get clusters 2>/dev/null | grep -q "^$CLUSTER_NAME$"; then
        log_info "Deleting kind cluster: $CLUSTER_NAME"
        if kind delete cluster --name "$CLUSTER_NAME"; then
            log_success "Kind cluster '$CLUSTER_NAME' deleted successfully"
        else
            log_error "Failed to delete kind cluster '$CLUSTER_NAME'"
            return 1
        fi
    else
        log_info "Kind cluster '$CLUSTER_NAME' not found, skipping"
    fi
}

# Function to clean up Docker containers
cleanup_docker_containers() {
    log_info "Cleaning up Docker containers"

    if ! command_exists docker; then
        log_warning "Docker not found, skipping container cleanup"
        return 0
    fi

    for container in "${DOCKER_CONTAINERS[@]}"; do
        if docker ps -a --format '{{.Names}}' | grep -q "^$container$"; then
            log_info "Stopping and removing container: $container"
            docker stop "$container" 2>/dev/null || true
            docker rm "$container" 2>/dev/null || true
            log_success "Container '$container' cleaned up"
        fi
    done

    # Clean up any other tetragon-mcp related containers
    local other_containers
    other_containers=$(docker ps -a --filter "name=tetragon-mcp" --format '{{.Names}}' 2>/dev/null || true)
    if [ -n "$other_containers" ]; then
        log_info "Found additional tetragon-mcp containers, cleaning up..."
        echo "$other_containers" | while read -r container; do
            if [ -n "$container" ]; then
                docker stop "$container" 2>/dev/null || true
                docker rm "$container" 2>/dev/null || true
                log_success "Additional container '$container' cleaned up"
            fi
        done
    fi
}

# Function to clean up Docker images
cleanup_docker_images() {
    log_info "Cleaning up Docker images"

    if ! command_exists docker; then
        log_warning "Docker not found, skipping image cleanup"
        return 0
    fi

    for image in "${DOCKER_IMAGES[@]}"; do
        if docker images --format '{{.Repository}}:{{.Tag}}' | grep -q "^$image$"; then
            log_info "Removing Docker image: $image"
            if docker rmi "$image" 2>/dev/null; then
                log_success "Docker image '$image' removed"
            else
                log_warning "Failed to remove Docker image '$image' (may be in use)"
            fi
        fi
    done

    # Clean up dangling images related to tetragon-mcp
    local dangling_images
    dangling_images=$(docker images -f "dangling=true" -f "label=project=tetragon-mcp" -q 2>/dev/null || true)
    if [ -n "$dangling_images" ]; then
        log_info "Removing dangling tetragon-mcp images"
        echo "$dangling_images" | xargs docker rmi 2>/dev/null || true
        log_success "Dangling images cleaned up"
    fi
}

# Function to clean up port forwards
cleanup_port_forwards() {
    log_info "Cleaning up kubectl port-forwards"

    if ! command_exists kubectl; then
        log_warning "kubectl not found, skipping port-forward cleanup"
        return 0
    fi

    # Kill any kubectl port-forward processes for tetragon-mcp
    local pf_pids
    pf_pids=$(pgrep -f "kubectl.*port-forward.*tetragon-mcp" 2>/dev/null || true)
    if [ -n "$pf_pids" ]; then
        log_info "Killing kubectl port-forward processes"
        echo "$pf_pids" | xargs kill 2>/dev/null || true
        log_success "Port-forward processes cleaned up"
    fi
}

# Function to clean up build artifacts
cleanup_build_artifacts() {
    log_info "Cleaning up build artifacts"

    local build_dirs=("build" "bin" "dist")
    local temp_files=("coverage.out" "coverage.html" "*.log" "*.tmp")

    for dir in "${build_dirs[@]}"; do
        if [ -d "$dir" ]; then
            log_info "Removing build directory: $dir"
            rm -rf "$dir"
            log_success "Build directory '$dir' removed"
        fi
    done

    for pattern in "${temp_files[@]}"; do
        if ls $pattern 1> /dev/null 2>&1; then
            log_info "Removing temporary files: $pattern"
            rm -f $pattern
            log_success "Temporary files '$pattern' removed"
        fi
    done
}

# Function to clean up Docker Compose resources
cleanup_docker_compose() {
    log_info "Cleaning up Docker Compose resources"

    if ! command_exists docker-compose; then
        log_warning "docker-compose not found, skipping compose cleanup"
        return 0
    fi

    local compose_files=("deploy/docker/docker-compose-production.yml" "deploy/docker/docker-compose.yml")

    for compose_file in "${compose_files[@]}"; do
        if [ -f "$compose_file" ]; then
            log_info "Stopping Docker Compose services from: $compose_file"
            (cd "$(dirname "$compose_file")" && docker-compose -f "$(basename "$compose_file")" down --remove-orphans 2>/dev/null) || true
            log_success "Docker Compose services from '$compose_file' stopped"
        fi
    done
}

# Function to clean up Kubernetes resources (if not using kind)
cleanup_kubernetes_resources() {
    log_info "Cleaning up Kubernetes resources"

    if ! command_exists kubectl; then
        log_warning "kubectl not found, skipping Kubernetes cleanup"
        return 0
    fi

    # Check if we're cleaning up a kind cluster (which will be deleted anyway)
    local current_context
    current_context=$(kubectl config current-context 2>/dev/null || true)
    if [[ "$current_context" == *"kind-$CLUSTER_NAME"* ]]; then
        log_info "Detected kind cluster context, skipping individual resource cleanup (cluster will be deleted)"
        return 0
    fi

    # Clean up namespace and resources
    if kubectl get namespace "$NAMESPACE" >/dev/null 2>&1; then
        log_info "Deleting Kubernetes namespace: $NAMESPACE"
        kubectl delete namespace "$NAMESPACE" --timeout=60s 2>/dev/null || true
        log_success "Namespace '$NAMESPACE' cleanup initiated"
    fi
}

# Function to show cleanup summary
show_cleanup_summary() {
    log_info "Cleanup Summary"
    echo "==================="

    # Check remaining resources
    local remaining_issues=0

    # Check kind clusters
    if command_exists kind && kind get clusters 2>/dev/null | grep -q "^$CLUSTER_NAME$"; then
        log_warning "Kind cluster '$CLUSTER_NAME' still exists"
        remaining_issues=$((remaining_issues + 1))
    fi

    # Check Docker containers
    if command_exists docker; then
        local remaining_containers
        remaining_containers=$(docker ps -a --filter "name=tetragon-mcp" --format '{{.Names}}' 2>/dev/null || true)
        if [ -n "$remaining_containers" ]; then
            log_warning "Remaining Docker containers: $remaining_containers"
            remaining_issues=$((remaining_issues + 1))
        fi
    fi

    # Check port forwards
    if command_exists kubectl; then
        local remaining_pf
        remaining_pf=$(pgrep -f "kubectl.*port-forward.*tetragon-mcp" 2>/dev/null || true)
        if [ -n "$remaining_pf" ]; then
            log_warning "Remaining port-forward processes: $remaining_pf"
            remaining_issues=$((remaining_issues + 1))
        fi
    fi

    if [ $remaining_issues -eq 0 ]; then
        log_success "All development resources cleaned up successfully!"
    else
        log_warning "Some resources may still remain. Check the warnings above."
    fi
}

# Main cleanup function
main() {
    local start_time
    start_time=$(date +%s)

    log_info "Starting Tetragon MCP development environment cleanup..."
    echo "========================================================"

    # Parse command line arguments
    local force=false
    local skip_confirm=false

    while [[ $# -gt 0 ]]; do
        case $1 in
            --force|-f)
                force=true
                shift
                ;;
            --yes|-y)
                skip_confirm=true
                shift
                ;;
            --help|-h)
                echo "Usage: $0 [OPTIONS]"
                echo "Options:"
                echo "  --force, -f    Force cleanup without safety checks"
                echo "  --yes, -y      Skip confirmation prompt"
                echo "  --help, -h     Show this help message"
                exit 0
                ;;
            *)
                log_error "Unknown option: $1"
                exit 1
                ;;
        esac
    done

    # Confirmation prompt (unless skipped)
    if [ "$skip_confirm" = false ]; then
        echo "This will clean up the following:"
        echo "  - Kind cluster: $CLUSTER_NAME"
        echo "  - Docker containers: ${DOCKER_CONTAINERS[*]}"
        echo "  - Docker images: ${DOCKER_IMAGES[*]}"
        echo "  - Port-forward processes"
        echo "  - Build artifacts"
        echo "  - Docker Compose resources"
        echo ""
        read -p "Are you sure you want to continue? (y/N): " -n 1 -r
        echo
        if [[ ! $REPLY =~ ^[Yy]$ ]]; then
            log_info "Cleanup cancelled"
            exit 0
        fi
    fi

    # Safety check: warn if this doesn't look like a development environment
    if [ "$force" = false ]; then
        local current_context
        current_context=$(kubectl config current-context 2>/dev/null || "none")
        if [[ "$current_context" != *"kind"* && "$current_context" != *"docker-desktop"* && "$current_context" != *"minikube"* ]]; then
            log_warning "Current kubectl context '$current_context' doesn't appear to be a local development cluster"
            read -p "Continue anyway? (y/N): " -n 1 -r
            echo
            if [[ ! $REPLY =~ ^[Yy]$ ]]; then
                log_info "Cleanup cancelled for safety"
                exit 0
            fi
        fi
    fi

    # Perform cleanup steps
    cleanup_port_forwards
    cleanup_docker_containers
    cleanup_docker_compose
    cleanup_kubernetes_resources
    cleanup_kind_cluster
    cleanup_docker_images
    cleanup_build_artifacts

    # Show summary
    show_cleanup_summary

    local end_time
    end_time=$(date +%s)
    local duration=$((end_time - start_time))

    log_success "Cleanup completed in ${duration} seconds!"
}

# Trap to ensure cleanup on script interruption
trap 'log_error "Cleanup interrupted! Some resources may remain."; exit 1' INT TERM

# Run main function with all arguments
main "$@"