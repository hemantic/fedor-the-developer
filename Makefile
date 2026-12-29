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
VERSION_VAR := github.com/hemantic/fedor-the-developer/internal/cli.Version

.PHONY: help fmt fmt-check lint test page build cover cover-check archives e2e ci dashboard dashboard-tools dashboard-check dashboard-browser model hooks check-tools

help:
	@echo "Targets:"
	@echo "  make fmt         Format every source and document"
	@echo "  make fmt-check   Fail if any of those files are unformatted"
	@echo "  make lint        Run the linter"
	@echo "  make test        Run unit tests"
	@echo "  make build       Build $(BIN)"
	@echo "  make cover       Measure statement coverage"
	@echo "  make cover-check Fail if statement coverage is below $(BASELINE)"
	@echo "  make archives    Build the archives of a release; needs VERSION"
	@echo "  make e2e         Build, then run end-to-end tests against $(BIN)"
	@echo "  make ci          Format check, lint, build, unit tests, e2e, coverage"
	@echo "  make dashboard   Every gate of the dashboard page; needs Node and a browser"
	@echo "  make model       Check the formal model; needs Node and Java 21, takes about half an hour"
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

lint: check-tools page
	$(GOLANGCI_LINT) run ./...

test: check-tools page
	$(GO) test ./...

# The job of the page builds without the formatter and the linter of Go.
CHECK_TOOLS := check-tools

# The page is TypeScript. The compiler is a tool of go.mod, so a build and a
# release need no Node. The program embeds what is written here.
PAGE := internal/dashboard/page

page:
	cp dashboard/index.html $(PAGE)/index.html
	$(GO) tool esbuild app=dashboard/src/main.ts app=dashboard/src/app.css --bundle --minify --target=es2023,safari18 --outdir=$(PAGE) --log-level=warning

build: $(CHECK_TOOLS) page
	mkdir -p dist
	CGO_ENABLED=0 $(GO) build -o $(BIN) ./cmd/fedor

cover: check-tools page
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

# The release workflow calls this with the number of the release.
archives: page
	@test -n "$(VERSION)" || { echo "make archives needs VERSION, such as 1.4.0"; exit 2; }
	rm -rf dist/release
	mkdir -p dist/release
	@set -e; for target in darwin/arm64 darwin/amd64 linux/arm64 linux/amd64; do \
		os=$${target%/*}; arch=$${target#*/}; name=$$arch; \
		if [ "$$arch" = amd64 ]; then name=x64; fi; \
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch $(GO) build -trimpath -ldflags "-s -w -X $(VERSION_VAR)=$(VERSION)" -o dist/release/fedor ./cmd/fedor; \
		tar -czf "dist/release/fedor_$${os}_$$name.tar.gz" -C dist/release fedor -C "$(CURDIR)" LICENSE; \
		rm dist/release/fedor; \
	done
	cp install.sh dist/release/install.sh

e2e: build
	FEDOR_BIN="$(CURDIR)/$(BIN)" $(GO) test -tags=e2e $(E2E_PKG)

ci: fmt-check lint build test e2e cover-check

# The gates of the page. They are apart from `ci`, because they need Node.
dashboard: dashboard-check dashboard-browser

dashboard-tools:
	cd dashboard && npm ci --no-fund --no-audit

dashboard-check: dashboard-tools page
	cd dashboard && npm run --silent typecheck && npm run --silent lint && npm run --silent test
	@size=$$(cat $(PAGE)/index.html $(PAGE)/app.js $(PAGE)/app.css | wc -c | tr -d ' '); \
	limit=$$(tr -d '[:space:]' < dashboard/size.limit); \
	if [ "$$size" -gt "$$limit" ]; then echo "the page has $$size bytes, over the limit of $$limit"; exit 1; fi; \
	echo "the page has $$size bytes, the limit is $$limit"

# Runs the built program, not the sources.
dashboard-browser: dashboard-tools build
	cd dashboard && npm run --silent browser

# Not part of `ci`: it checks the model, not the program.
model:
	bash spec/quint/check.sh

hooks:
	git config core.hooksPath .githooks
	@echo "pre-commit hook installed from .githooks"
