# Development commands for this repository.
# Tool versions are pinned here and in .github/workflows/ci.yml.

GO ?= go
DPRINT ?= dprint
GOLANGCI_LINT ?= golangci-lint
GOFUMPT ?= gofumpt

GO_VERSION := 1.27.5
DPRINT_VERSION := 0.67.2
GOLANGCI_LINT_VERSION := 2.16.0
GOFUMPT_VERSION := 0.12.0

BIN := dist/fedor
COVERPROFILE := coverage.out
BASELINE := coverage.baseline
E2E_PKG := ./e2e/

.PHONY: help fmt fmt-check lint test build cover cover-check e2e ci hooks check-tools

help:
	@echo "Targets:"
	@echo "  make fmt         Format Go, JSON, Markdown, and YAML"
	@echo "  make fmt-check   Fail if any of those files are unformatted"
	@echo "  make lint        Run the linter"
	@echo "  make test        Run unit tests"
	@echo "  make build       Build $(BIN)"
	@echo "  make cover       Measure statement coverage"
	@echo "  make cover-check Fail if statement coverage is below $(BASELINE)"
	@echo "  make e2e         Build, then run end-to-end tests against $(BIN)"
	@echo "  make ci          Format check, lint, build, unit tests, e2e, coverage"
	@echo "  make hooks       Use the tracked pre-commit hook in this checkout"
	@echo ""
	@echo "Pinned tools: Go $(GO_VERSION), dprint $(DPRINT_VERSION), golangci-lint $(GOLANGCI_LINT_VERSION), gofumpt $(GOFUMPT_VERSION)"

check-tools:
	@command -v $(GO) >/dev/null || { echo "missing $(GO) $(GO_VERSION)"; exit 1; }
	@command -v $(DPRINT) >/dev/null || { echo "missing $(DPRINT) $(DPRINT_VERSION)"; exit 1; }
	@command -v $(GOLANGCI_LINT) >/dev/null || { echo "missing $(GOLANGCI_LINT) $(GOLANGCI_LINT_VERSION)"; exit 1; }
	@command -v $(GOFUMPT) >/dev/null || { echo "missing $(GOFUMPT) $(GOFUMPT_VERSION); dprint uses it to format Go"; exit 1; }

fmt: check-tools
	$(DPRINT) fmt

fmt-check: check-tools
	$(DPRINT) check

lint: check-tools
	$(GOLANGCI_LINT) run ./...

test: check-tools
	$(GO) test ./...

build: check-tools
	mkdir -p dist
	CGO_ENABLED=0 $(GO) build -o $(BIN) ./cmd/fedor

cover: check-tools
	$(GO) test ./... -covermode=atomic -coverprofile=$(COVERPROFILE)
	$(GO) tool cover -func=$(COVERPROFILE)

cover-check: cover
	@total="$$($(GO) tool cover -func=$(COVERPROFILE) | awk '/^total:/ { gsub(/%/, "", $$3); print $$3 }')"; \
	baseline="$$(tr -d '[:space:]' < $(BASELINE))"; \
	awk -v total="$$total" -v baseline="$$baseline" 'BEGIN { \
		if (total + 0 < baseline + 0) { \
			printf "statement coverage %s%% is below baseline %s%%\n", total, baseline; \
			exit 1; \
		} \
		printf "statement coverage %s%% meets baseline %s%%\n", total, baseline; \
	}'

e2e: build
	FEDOR_BIN="$(CURDIR)/$(BIN)" $(GO) test -tags=e2e $(E2E_PKG)

ci: fmt-check lint build test e2e cover-check

hooks:
	git config core.hooksPath .githooks
	@echo "pre-commit hook installed from .githooks"
