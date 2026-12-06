BINARY := kernelward
MODULE := github.com/calghar/kernelward
VERSION := $(or $(shell git describe --tags --always --dirty 2>/dev/null | sed 's/^v//'),dev)
IMAGE ?= $(BINARY):dev
CHART := deploy/helm/$(BINARY)

# Tool versions. Keep in step with .pre-commit-config.yaml and .github/workflows.
GOLANGCI_LINT_VERSION := v2.15.0
GOVULNCHECK_VERSION := v1.10.0
GORELEASER_VERSION := v2.20.4
TETRAGON_CHART_VERSION := 1.8.0

# The module needs Go 1.27 and goreleaser needs 1.27.4; an older system Go downloads this toolchain.
export GOTOOLCHAIN ?= go1.27.4

# Docs site tools; .github/workflows/docs.yml pins and verifies both.
HUGO ?= hugo
LYCHEE ?= lychee
SITE := website
SITE_BASE_PATH := $(shell sed -n 's,^baseURL: https://[^/]*,,p' $(SITE)/hugo.yaml)

.DEFAULT_GOAL := help
.PHONY: help build test lint fmt vuln tidy-check image helm-lint chart-config-check kind-up kind-down release-check docs docs-check clean

help: ## List targets
	@awk -F':.*## ' '/^[a-z-]+:.*## /{printf "  %-19s %s\n", $$1, $$2}' $(MAKEFILE_LIST)

build: ## Build bin/kernelward
	CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=$(VERSION)" -o bin/$(BINARY) $(MODULE)/cmd/$(BINARY)

test: ## Run tests with the race detector
	go test ./... -race -count=1

lint: ## Run golangci-lint
	go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION) run ./...

fmt: ## Format with golangci-lint (gofmt, goimports)
	go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION) fmt ./...

vuln: ## Run govulncheck
	go run golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION) ./...

tidy-check: ## Fail if go mod tidy would change go.mod or go.sum
	go mod tidy -diff

image: ## Build the container image (IMAGE=kernelward:dev)
	docker build --build-arg VERSION=$(VERSION) -t $(IMAGE) .

helm-lint: ## Lint and render the Helm chart
	helm lint $(CHART)
	helm template $(BINARY) $(CHART) > /dev/null

# Secret mounts under /etc/kernelward/ are replaced by throwaway files: a token and a self-signed cert used as CA.
chart-config-check: build ## Start bin/kernelward on the config rendered from each ci/*-values.yaml (needs yq, port 8080)
	@set -eu; root=$$(mktemp -d); pid=; \
	trap '[ -z "$$pid" ] || kill $$pid 2>/dev/null; rm -rf "$$root"' EXIT; \
	for values in $(CHART)/ci/*-values.yaml; do \
	  d="$$root/$$(basename "$$values" .yaml)"; mkdir -p "$$d/auth" "$$d/tls"; \
	  helm template $(BINARY) $(CHART) -f "$$values" --show-only templates/configmap.yaml \
	    | yq '.data."config.yaml"' | sed "s#/etc/kernelward/#$$d/#g" > "$$d/config.yaml"; \
	  openssl rand -hex 32 > "$$d/auth/tokens"; \
	  openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -days 1 -subj /CN=kernelward-ci \
	    -keyout "$$d/tls/tls.key" -out "$$d/tls/tls.crt" 2>/dev/null; \
	  cp "$$d/tls/tls.crt" "$$d/tls/ca.crt"; \
	  bin/$(BINARY) serve --config "$$d/config.yaml" 2> "$$d/stderr" & pid=$$!; \
	  for _ in $$(seq 50); do \
	    kill -0 $$pid 2>/dev/null || break; \
	    curl -fsS -o /dev/null http://127.0.0.1:8080/livez 2>/dev/null && break; \
	    sleep 0.2; \
	  done; \
	  if ! kill -0 $$pid 2>/dev/null || ! curl -fsS -o /dev/null http://127.0.0.1:8080/livez; then \
	    echo "$$values: kernelward did not start"; cat "$$d/stderr"; exit 1; \
	  fi; \
	  kill -TERM $$pid; wait $$pid; pid=; \
	  echo "$$values: rendered config loads, validates and serves /livez"; \
	done

kind-up: image ## Create a kind cluster with Tetragon and kernelward (needs a Linux host with BTF)
	kind create cluster --config deploy/kind/kind-config.yaml
	helm repo add cilium https://helm.cilium.io
	helm upgrade --install tetragon cilium/tetragon --version $(TETRAGON_CHART_VERSION) -n kube-system \
		-f deploy/tetragon-values/kind.yaml --wait
	kind load docker-image $(IMAGE) --name $(BINARY)
	helm upgrade --install $(BINARY) $(CHART) -f $(CHART)/ci/kind-values.yaml --wait

kind-down: ## Delete the kind cluster
	kind delete cluster --name $(BINARY)

release-check: ## Validate .goreleaser.yaml
	go run github.com/goreleaser/goreleaser/v2@$(GORELEASER_VERSION) check

docs: ## Build the docs site into website/public (needs Hugo, Go and `npm ci` in website/)
	cd $(SITE) && PATH="$$(echo "$(CURDIR)/$(SITE)"/node_modules/sass-embedded-*/dart-sass):$$PATH" \
	  $(HUGO) --minify --cleanDestinationDir --printPathWarnings --panicOnWarning

# The site serves under $(SITE_BASE_PATH), so lychee maps that prefix back onto website/public.
docs-check: docs ## Build the docs site, then check its links, one page per docs/ file and the search index
	$(LYCHEE) --offline --no-progress --no-ignore --include-fragments --index-files index.html \
	  --root-dir "$(CURDIR)/$(SITE)/public" \
	  --remap '^(file://.*/$(SITE)/public)$(patsubst %/,%,$(SITE_BASE_PATH))(/|$$) $$1/' $(SITE)/public
	@set -eu; pub=$(SITE)/public; fail=0; n=0; \
	index=$$(ls $$pub/offline-search-index.*.json 2>/dev/null) || { echo "$$pub: no search index"; exit 1; }; \
	for f in $$(cd docs && find . -name '*.md' | sed 's#^\./##'); do \
	  n=$$((n + 1)); p=$${f%.md}; p=$${p%README}; p=$${p%/}; \
	  h=$$(head -1 "docs/$$f" | sed -n 's/^# //p'); \
	  grep -qF "<title>$$h" "$$pub/$$p/index.html" 2>/dev/null || { echo "docs/$$f: no page $$pub/$$p/ titled \"$$h\""; fail=1; }; \
	  grep -qF "\"ref\":\"$(SITE_BASE_PATH)$$p/\"" "$$index" || { echo "docs/$$f: missing from $$index"; fail=1; }; \
	done; \
	built=$$(grep -rlE '<body class="?[^>]*kw-doc' $$pub --include=index.html | wc -l | tr -d ' '); \
	[ "$$built" -eq "$$n" ] || { echo "$$built docs pages built for $$n files in docs/"; fail=1; }; \
	[ "$$fail" -eq 0 ] && echo "docs-check: $$n pages, titles, search index and links OK"

clean: ## Remove build output
	rm -rf bin dist coverage.out $(SITE)/public $(SITE)/resources
