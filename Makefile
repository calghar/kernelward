# Tetragon MCP Server Makefile

# Variables
BINARY_NAME := tetragon-mcp
BUILD_DIR := build
GO := go
GOFLAGS := -v
LDFLAGS := -s -w

# Version information
VERSION := $(shell git describe --tags --always --dirty 2>/dev/null || echo "dev")
BUILD_TIME := $(shell date -u '+%Y-%m-%d_%H:%M:%S')
GIT_COMMIT := $(shell git rev-parse --short HEAD 2>/dev/null || echo "unknown")

# Build flags
BUILD_FLAGS := -ldflags "$(LDFLAGS) \
	-X main.Version=$(VERSION) \
	-X main.BuildTime=$(BUILD_TIME) \
	-X main.GitCommit=$(GIT_COMMIT)"

# Kubernetes deployment variables
NAMESPACE ?= tetragon-mcp
REGISTRY ?= 
IMAGE_TAG ?= latest
HELM_RELEASE ?= tetragon-mcp
VALUES_FILE ?= install/helm/tetragon-mcp/values.yaml

.PHONY: all build clean test lint fmt vet run install help
.PHONY: image dev-image dev-setup dev-deploy dev-undeploy dev-logs dev-test dev-clean
.PHONY: deploy helm-install helm-upgrade helm-uninstall status logs validate help-deploy
.PHONY: docker-run docker-stop docker-logs docker-dev docker-prod

# =============================================================================
# APPLICATION BUILD TARGETS
# =============================================================================

# Default target
all: build

# Build the binary
build:
	@echo "Building $(BINARY_NAME)..."
	@mkdir -p $(BUILD_DIR)
	$(GO) build $(GOFLAGS) $(BUILD_FLAGS) -o $(BUILD_DIR)/$(BINARY_NAME) ./cmd/tetragon-mcp

# Clean build artifacts
clean:
	@echo "Cleaning..."
	@rm -rf $(BUILD_DIR)
	@$(GO) clean
	@docker rmi tetragon-mcp:latest workload-generator:latest 2>/dev/null || true

# Run tests
test:
	@echo "Running tests..."
	$(GO) test $(GOFLAGS) ./...

# Run tests with coverage
test-coverage:
	@echo "Running tests with coverage..."
	$(GO) test $(GOFLAGS) -coverprofile=coverage.out ./...
	$(GO) tool cover -html=coverage.out -o coverage.html

# Run integration tests
test-integration:
	@echo "Running integration tests..."
	$(GO) test $(GOFLAGS) ./tests/

# Run E2E tests (requires running server)
test-e2e:
	@echo "Running E2E tests..."
	@if [ -z "$$SKIP_E2E_SETUP" ]; then \
		echo "Starting development environment for E2E tests..."; \
		$(MAKE) dev-setup; \
	fi
	./tests/e2e.sh
	@if [ -z "$$SKIP_E2E_CLEANUP" ]; then \
		echo "Cleaning up development environment..."; \
		$(MAKE) dev-clean; \
	fi

# Run stdio mode tests
test-stdio:
	@echo "Running stdio mode tests..."
	@echo "Building binary for stdio tests..."
	@$(MAKE) build
	@echo "Running stdio integration tests..."
	$(GO) test $(GOFLAGS) ./tests/e2e -run TestStdioTestSuite -v

# Run all tests including stdio
test-all: test test-integration test-stdio test-coverage
	@echo "All tests completed!"

# Validate MCP compliance
validate-mcp:
	@echo "Running MCP compliance validation..."
	@./scripts/validate-mcp.sh

# Run linter
lint:
	@echo "Running linter..."
	@which golangci-lint > /dev/null || (echo "golangci-lint not installed. Run: go install github.com/golangci/golangci-lint/cmd/golangci-lint@latest" && exit 1)
	golangci-lint run ./...

# Format code
fmt:
	@echo "Formatting code..."
	$(GO) fmt ./...

# Run go vet
vet:
	@echo "Running go vet..."
	$(GO) vet ./...

# Run the server
run: build
	@echo "Running $(BINARY_NAME)..."
	./$(BUILD_DIR)/$(BINARY_NAME)

# Install the binary
install: build
	@echo "Installing $(BINARY_NAME)..."
	$(GO) install

# Development mode - run with hot reload
dev:
	@which air > /dev/null || (echo "air not installed. Run: go install github.com/cosmtrek/air@latest" && exit 1)
	air

# Generate mocks for testing
mock:
	@echo "Generating mocks..."
	@which mockgen > /dev/null || (echo "mockgen not installed. Run: go install github.com/golang/mock/mockgen@latest" && exit 1)
	mockgen -source=pkg/tetragon/client.go -destination=pkg/tetragon/mock_client.go -package=tetragon

# Check dependencies
deps:
	@echo "Checking dependencies..."
	$(GO) mod download
	$(GO) mod verify
	$(GO) mod tidy

# =============================================================================
# CONTAINER BUILD TARGETS
# =============================================================================

# Build Docker image for production
image:
	@echo "Building production Docker image..."
	@if [ -n "$(REGISTRY)" ]; then \
		docker build -t $(REGISTRY)/tetragon-mcp:$(IMAGE_TAG) .; \
		docker push $(REGISTRY)/tetragon-mcp:$(IMAGE_TAG); \
		echo "Image pushed to $(REGISTRY)/tetragon-mcp:$(IMAGE_TAG)"; \
	else \
		docker build -t tetragon-mcp:$(IMAGE_TAG) .; \
		echo "Image built as tetragon-mcp:$(IMAGE_TAG)"; \
		echo "Set REGISTRY variable to push to remote registry"; \
	fi

# Build Docker images for development
dev-image:
	@echo "Building development Docker images..."
	docker build -t tetragon-mcp:latest .
	@if [ -f "examples/workload-generator/Dockerfile" ]; then \
		docker build -t workload-generator:latest examples/workload-generator/; \
	fi

# =============================================================================
# DOCKER DEPLOYMENT TARGETS
# =============================================================================

# Run with Docker (development)
docker-dev: image
	@echo "Running Tetragon MCP with Docker (development)..."
	@./scripts/deploy-docker.sh --type dev --image $(IMAGE_TAG)

# Run with Docker (production)
docker-prod: image
	@echo "Running Tetragon MCP with Docker (production)..."
	@./scripts/deploy-docker.sh --type production --image $(IMAGE_TAG)

# Run with Docker (local)
docker-run: image
	@echo "Running Tetragon MCP with Docker (local)..."
	@./scripts/deploy-docker.sh --type local --image $(IMAGE_TAG)

# Stop Docker containers
docker-stop:
	@echo "Stopping Docker containers..."
	@docker stop tetragon-mcp-local tetragon-mcp-production tetragon-mcp-dev 2>/dev/null || true
	@docker rm tetragon-mcp-local tetragon-mcp-production tetragon-mcp-dev 2>/dev/null || true

# View Docker container logs
docker-logs:
	@echo "Available containers:"
	@docker ps --filter "name=tetragon-mcp" --format "table {{.Names}}\t{{.Status}}\t{{.Ports}}"
	@echo ""
	@read -p "Enter container name to view logs: " container; \
	docker logs -f $$container 2>/dev/null || echo "Container not found or not running"

# Run with Docker Compose (production)
docker-compose-prod:
	@echo "Starting production deployment with Docker Compose..."
	@cd deploy/docker && docker-compose -f docker-compose-production.yml up -d
	@echo "Production deployment started. Services available:"
	@echo "  - MCP Server: http://localhost:8080"
	@echo "  - Prometheus: http://localhost:9090 (if monitoring profile enabled)"
	@echo "  - Grafana: http://localhost:3000 (if monitoring profile enabled)"

# Stop Docker Compose deployment
docker-compose-stop:
	@echo "Stopping Docker Compose deployment..."
	@cd deploy/docker && docker-compose -f docker-compose-production.yml down

# =============================================================================
# DEVELOPMENT DEPLOYMENT TARGETS (using kind)
# =============================================================================

# Create kind cluster and deploy for development
dev-setup:
	@echo "Setting up development environment..."
	@if kind get clusters | grep -q tetragon-mcp; then \
		echo "Cluster 'tetragon-mcp' already exists"; \
	else \
		kind create cluster --name tetragon-mcp --config install/kubernetes/kind-config.yaml; \
	fi
	@$(MAKE) dev-image
	@echo "Loading images into kind cluster..."
	kind load docker-image tetragon-mcp:latest --name tetragon-mcp
	kind load docker-image workload-generator:latest --name tetragon-mcp
	@$(MAKE) dev-deploy
	@echo "Development environment ready!"

# Deploy to development cluster
dev-deploy:
	@echo "Deploying to development cluster..."
	@echo "Creating namespace..."
	kubectl apply -f install/kubernetes/namespace.yaml
	@echo "Deploying RBAC and Tetragon..."
	kubectl apply -f install/kubernetes/tetragon-rbac.yaml
	kubectl apply -f install/kubernetes/tetragon-daemonset.yaml
	@echo "Deploying test workloads..."
	kubectl apply -f install/kubernetes/test-workloads.yaml
	@echo "Deploying MCP server..."
	kubectl apply -f install/kubernetes/mcp-server-deployment.yaml
	@echo "Waiting for deployments to be ready..."
	kubectl wait --for=condition=available --timeout=300s deployment/tetragon-mcp -n tetragon-mcp
	kubectl wait --for=condition=available --timeout=300s deployment/workload-generator -n tetragon-mcp
	@echo "Development deployment complete!"

# Remove development deployment
dev-undeploy:
	@echo "Removing development deployment..."
	kubectl delete -f install/kubernetes/mcp-server-deployment.yaml --ignore-not-found=true
	kubectl delete -f install/kubernetes/test-workloads.yaml --ignore-not-found=true
	kubectl delete -f install/kubernetes/tetragon-daemonset.yaml --ignore-not-found=true
	kubectl delete -f install/kubernetes/tetragon-rbac.yaml --ignore-not-found=true
	kubectl delete -f install/kubernetes/namespace.yaml --ignore-not-found=true

# View development logs
dev-logs:
	@echo "Viewing development logs..."
	kubectl logs -f -n tetragon-mcp deployment/tetragon-mcp

# Test development deployment
dev-test:
	@echo "Testing development deployment..."
	kubectl port-forward -n tetragon-mcp svc/tetragon-mcp 8080:8080 &
	@sleep 5
	@echo "Testing health endpoint..."
	curl -f http://localhost:8080/health || echo "Health check failed"
	@echo "Testing MCP resources list..."
	curl -X POST http://localhost:8080/mcp/v1/resources/list -H "Content-Type: application/json" -d '{}' | jq . || echo "MCP test failed"
	@pkill -f "kubectl port-forward.*tetragon-mcp" || true

# Clean development environment
dev-clean: dev-undeploy
	@echo "Cleaning development environment..."
	kind delete cluster --name tetragon-mcp 2>/dev/null || true

# Full cleanup using automated script
dev-clean-full:
	@echo "Running full development environment cleanup..."
	@./scripts/dev-cleanup.sh --yes

# Alias for convenience
cleanup: dev-clean-full

# =============================================================================
# PRODUCTION DEPLOYMENT TARGETS
# =============================================================================

# Deploy using Helm (recommended for production)
deploy: helm-install

# Install using Helm chart
helm-install:
	@echo "Installing Tetragon MCP using Helm..."
	@echo "Release: $(HELM_RELEASE), Namespace: $(NAMESPACE)"
	helm install $(HELM_RELEASE) install/helm/tetragon-mcp \
		--namespace $(NAMESPACE) \
		--create-namespace \
		--values $(VALUES_FILE) \
		$(if $(REGISTRY),--set image.repository=$(REGISTRY)/tetragon-mcp) \
		--set image.tag=$(IMAGE_TAG) \
		--wait --timeout=10m
	@echo "Helm installation complete!"

# Upgrade using Helm chart
helm-upgrade:
	@echo "Upgrading Tetragon MCP using Helm..."
	helm upgrade $(HELM_RELEASE) install/helm/tetragon-mcp \
		--namespace $(NAMESPACE) \
		--values $(VALUES_FILE) \
		$(if $(REGISTRY),--set image.repository=$(REGISTRY)/tetragon-mcp) \
		--set image.tag=$(IMAGE_TAG) \
		--wait --timeout=10m
	@echo "Helm upgrade complete!"

# Uninstall Helm release
helm-uninstall:
	@echo "Uninstalling Tetragon MCP Helm release..."
	helm uninstall $(HELM_RELEASE) -n $(NAMESPACE)
	@echo "Helm uninstallation complete"

# Get deployment status
status:
	@echo "Deployment Status (namespace: $(NAMESPACE))"
	@echo "========================================"
	@echo ""
	@echo "Pods:"
	kubectl get pods -n $(NAMESPACE) -l app.kubernetes.io/name=tetragon-mcp
	@echo ""
	@echo "Services:"
	kubectl get svc -n $(NAMESPACE) -l app.kubernetes.io/name=tetragon-mcp
	@echo ""
	@echo "Deployments:"
	kubectl get deploy -n $(NAMESPACE) -l app.kubernetes.io/name=tetragon-mcp

# View logs
logs:
	@echo "Viewing logs (namespace: $(NAMESPACE))..."
	kubectl logs -f -n $(NAMESPACE) -l app.kubernetes.io/name=tetragon-mcp

# Validate deployment configuration
validate:
	@echo "Validating deployment configuration..."
	@echo "Checking Helm chart..."
	helm lint install/helm/tetragon-mcp
	@echo "Chart is valid!"

# =============================================================================
# HELP TARGETS
# =============================================================================

# Help target
help:
	@echo "Tetragon MCP Server Makefile"
	@echo ""
	@echo "APPLICATION BUILD:"
	@echo "  make build           - Build the binary"
	@echo "  make test            - Run unit tests"
	@echo "  make test-integration - Run integration tests"
	@echo "  make test-stdio      - Run stdio mode tests"
	@echo "  make test-coverage   - Run tests with coverage"
	@echo "  make test-e2e        - Run end-to-end tests"
	@echo "  make test-all        - Run all tests"
	@echo "  make validate-mcp    - Validate MCP compliance"
	@echo "  make lint            - Run linter"
	@echo "  make fmt             - Format code"
	@echo "  make vet             - Run go vet"
	@echo "  make run             - Build and run server"
	@echo "  make dev             - Run with hot reload"
	@echo "  make clean           - Clean build artifacts"
	@echo ""
	@echo "CONTAINER BUILD:"
	@echo "  make image           - Build production image"
	@echo "  make dev-image       - Build development images"
	@echo ""
	@echo "DOCKER DEPLOYMENT:"
	@echo "  make docker-run      - Run with Docker (local)"
	@echo "  make docker-dev      - Run with Docker (development)"
	@echo "  make docker-prod     - Run with Docker (production)"
	@echo "  make docker-stop     - Stop Docker containers"
	@echo "  make docker-logs     - View Docker container logs"
	@echo "  make docker-compose-prod - Run with Docker Compose"
	@echo "  make docker-compose-stop - Stop Docker Compose"
	@echo ""
	@echo "DEVELOPMENT DEPLOYMENT:"
	@echo "  make dev-setup       - Setup development environment"
	@echo "  make dev-deploy      - Deploy to development cluster"
	@echo "  make dev-logs        - View development logs"
	@echo "  make dev-test        - Test development deployment"
	@echo "  make dev-clean       - Clean development environment"
	@echo "  make dev-clean-full  - Full cleanup with automated script"
	@echo "  make cleanup         - Alias for dev-clean-full"
	@echo ""
	@echo "PRODUCTION DEPLOYMENT:"
	@echo "  make deploy          - Deploy using Helm (recommended)"
	@echo "  make helm-install    - Install with Helm"
	@echo "  make helm-upgrade    - Upgrade with Helm"
	@echo "  make helm-uninstall  - Uninstall Helm release"
	@echo "  make status          - Check deployment status"
	@echo "  make logs            - View logs"
	@echo "  make validate        - Validate configuration"
	@echo ""
	@echo "VARIABLES:"
	@echo "  NAMESPACE=$(NAMESPACE)     - Target namespace"
	@echo "  REGISTRY=$(REGISTRY)       - Container registry"
	@echo "  IMAGE_TAG=$(IMAGE_TAG)     - Image tag"
	@echo "  HELM_RELEASE=$(HELM_RELEASE) - Helm release name"
	@echo "  VALUES_FILE=$(VALUES_FILE) - Helm values file"

help-deploy: help