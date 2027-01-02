#-----------------------------------------------------------------------------------------------------------------------
# Variables
#-----------------------------------------------------------------------------------------------------------------------
BINARIES_DIR = $(CURDIR)/bin
BINARY_NAME  = ofga
MAIN         = ./cmd/ofga
GOLANGCI_LINT_VERSION = v2.16.0
GOVULNCHECK_VERSION   = v1.11.0

# Build metadata baked into the binary via -ldflags so local builds report
# something useful from `ofga version` (goreleaser overrides these in CI).
VERSION_PKG := github.com/sergiught/openfga-cli/internal/version
VERSION     ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT      ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
BUILD_DATE  ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
LDFLAGS     := -s -w \
               -X $(VERSION_PKG).Version=$(VERSION) \
               -X $(VERSION_PKG).Commit=$(COMMIT) \
               -X $(VERSION_PKG).Date=$(BUILD_DATE)

.DEFAULT_GOAL := help

#-----------------------------------------------------------------------------------------------------------------------
# Help
#-----------------------------------------------------------------------------------------------------------------------
.PHONY: help
help: ## Show this help message and exit
	@awk 'BEGIN {FS = ":.*?## "; printf "Usage: make <target>\n\nTargets:\n"} /^[a-zA-Z_-]+:.*?## / { printf "  \033[36m%-18s\033[0m %s\n", $$1, $$2 }' $(MAKEFILE_LIST)

#-----------------------------------------------------------------------------------------------------------------------
# Tooling (installed into ./bin on first use)
#-----------------------------------------------------------------------------------------------------------------------
$(BINARIES_DIR)/golangci-lint:
	@echo "==> Installing golangci-lint into $(BINARIES_DIR)"
	@GOBIN=$(BINARIES_DIR) go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION)

$(BINARIES_DIR)/govulncheck:
	@echo "==> Installing govulncheck into $(BINARIES_DIR)"
	@GOBIN=$(BINARIES_DIR) go install golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION)

$(BINARIES_DIR)/commitlint:
	@echo "==> Installing commitlint into $(BINARIES_DIR)"
	@GOBIN=$(BINARIES_DIR) go install github.com/conventionalcommit/commitlint@e1869236bb49235b010d827b22d740dc6e044ff6 # v0.13.0

#-----------------------------------------------------------------------------------------------------------------------
# Build & run
#-----------------------------------------------------------------------------------------------------------------------
.PHONY: build
build: ## Build the ofga binary into bin/
	@echo "==> Building $(BINARY_NAME) $(VERSION) into $(BINARIES_DIR)"
	@go build -ldflags="$(LDFLAGS)" -o "$(BINARIES_DIR)/$(BINARY_NAME)" "$(MAIN)"

.PHONY: install
install: ## Install ofga into GOBIN
	@go install -ldflags="$(LDFLAGS)" "$(MAIN)"

.PHONY: run
run: ## Run the TUI (bare ofga)
	@go run "$(MAIN)"

#-----------------------------------------------------------------------------------------------------------------------
# Test
#-----------------------------------------------------------------------------------------------------------------------
.PHONY: test
test: ## Run tests with the race detector, and without it
	@go test -race -timeout 30m -count=1 ./...
	@go test -count=1 ./... # some are skipped under -race

.PHONY: cover
cover: ## Run tests and open an HTML coverage report
	@go test -coverprofile=coverage.out ./...
	@go tool cover -html=coverage.out

#-----------------------------------------------------------------------------------------------------------------------
# Format, vet, lint, security
#-----------------------------------------------------------------------------------------------------------------------
.PHONY: fmt
fmt: ## Format all Go files
	@gofmt -w $(shell git ls-files '*.go' | grep -v '^vendor/')

.PHONY: vet
vet: ## Run go vet
	@go vet ./...

.PHONY: tidy
tidy: ## Tidy go.mod/go.sum
	@go mod tidy

.PHONY: lint
lint: $(BINARIES_DIR)/golangci-lint ## Run golangci-lint
	@$(BINARIES_DIR)/golangci-lint run ./...

.PHONY: vuln
vuln: $(BINARIES_DIR)/govulncheck ## Scan for known Go vulnerabilities
	@$(BINARIES_DIR)/govulncheck ./...

.PHONY: lint-commits
lint-commits: $(BINARIES_DIR)/commitlint ## Lint the current commit message against commitlint.yaml
	@$(BINARIES_DIR)/commitlint lint

.PHONY: check
check: fmt vet lint test docs-check schemas-check license-check ## Run fmt, vet, lint, test and the docs/schema/license freshness checks

.PHONY: docs-check
docs-check: ## Fail if the generated command reference is out of date (CI checks this too)
	@set -e; tmp=$$(mktemp -d); trap 'rm -rf $$tmp' EXIT; \
		go run ./tools/docgen -out $$tmp; \
		if ! diff -qr $$tmp docs/site/src/content/docs/reference; then \
			echo "command reference is stale — run 'make docs-reference' and commit"; \
			exit 1; \
		fi

.PHONY: schemas-check
schemas-check: ## Fail if the generated output schemas are out of date (CI checks this too)
	@set -e; tmp=$$(mktemp -d); trap 'rm -rf $$tmp' EXIT; \
	go run ./tools/schemagen -out $$tmp; \
	if ! diff -qr $$tmp docs/site/public/schemas/output; then \
		echo "output schemas are stale - run 'make schemas' and commit"; \
		exit 1; \
	fi

.PHONY: licenses
licenses: ## Generate THIRD_PARTY_LICENSES from the modules linked into the binary (goreleaser does this at release)
	@go run ./tools/licensegen

.PHONY: license-check
license-check: ## Fail if a dependency license is not on the allowlist (CI checks this too)
	@set -e; tmp=$$(mktemp -d); trap 'rm -rf $$tmp' EXIT; \
		go run ./tools/licensegen -out $$tmp/THIRD_PARTY_LICENSES

#-----------------------------------------------------------------------------------------------------------------------
# Release
#-----------------------------------------------------------------------------------------------------------------------
.PHONY: release-snapshot
release-snapshot: ## Build a full release locally without publishing (needs goreleaser)
	@command -v goreleaser >/dev/null 2>&1 || { echo "goreleaser not installed: https://goreleaser.com/install"; exit 1; }
	@goreleaser release --snapshot --clean --skip=publish,sign

#-----------------------------------------------------------------------------------------------------------------------
# Demo stack (local OpenFGA + auth0-mock, seeded)
#-----------------------------------------------------------------------------------------------------------------------
.PHONY: demo
demo: ## Bootstrap a seeded OpenFGA + auth0-mock demo stack (see test/oauth)
	@$(MAKE) -C test/oauth demo

.PHONY: demo-down
demo-down: ## Tear down the demo stack
	@$(MAKE) -C test/oauth down

.PHONY: gifs
gifs: build ## Record example GIFs from examples/tapes/*.tape (run `make demo` first)
	@command -v vhs >/dev/null 2>&1 || { echo "vhs not found, install charmbracelet/vhs and ttyd"; exit 1; }
	@curl -sf http://localhost:8080/healthz >/dev/null 2>&1 || { echo "demo stack not reachable on :8080, run 'make demo' first"; exit 1; }
	@for tape in examples/tapes/*.tape; do \
		case "$$tape" in */_setup.tape) continue;; esac; \
		echo "▶ recording $$tape"; OPENFGA_AGENT_MODE=0 PATH="$(CURDIR)/bin:$$PATH" vhs "$$tape" || exit 1; \
	done
	@$(MAKE) --no-print-directory recording-stills
	@echo "✓ recorded: $$(ls examples/*.gif 2>/dev/null)"

.PHONY: recordings
recordings: build ## Record per-command site demos from examples/tapes/commands/*.tape (run `make demo` first)
	@command -v vhs >/dev/null 2>&1 || { echo "vhs not found, install charmbracelet/vhs and ttyd"; exit 1; }
	@curl -sf http://localhost:8080/healthz >/dev/null 2>&1 || { echo "demo stack not reachable on :8080, run 'make demo' first"; exit 1; }
	@for tape in examples/tapes/commands/*.tape; do \
		echo "▶ recording $$tape"; OPENFGA_AGENT_MODE=0 PATH="$(CURDIR)/bin:$$PATH" vhs "$$tape" || exit 1; \
	done
	@$(MAKE) --no-print-directory recording-stills
	@echo "✓ $$(ls docs/site/public/recordings/*.webm 2>/dev/null | wc -l) recordings in docs/site/public/recordings"

.PHONY: recording-stills
recording-stills: ## Save each site recording's last frame, which the docs show until it plays
	@for webm in docs/site/public/recordings/*.webm; do \
		ffmpeg -v error -y -sseof -0.3 -i "$$webm" -frames:v 1 -c:v libwebp -quality 82 "$${webm%.webm}.webp" || exit 1; \
	done

.PHONY: docs-site
docs-site: ## Build the docs site into docs/site/dist
	@cd docs/site && npm ci && npm run build

.PHONY: schemas
schemas: ## Regenerate the JSON Schemas for command output
	go run ./tools/schemagen -out docs/site/public/schemas/output

.PHONY: docs-reference
docs-reference: ## Regenerate per-command MDX reference pages from the cobra tree
	go run ./tools/docgen -out docs/site/src/content/docs/reference

#-----------------------------------------------------------------------------------------------------------------------
# Clean
#-----------------------------------------------------------------------------------------------------------------------
.PHONY: clean
clean: ## Remove build artifacts
	@rm -rf $(BINARIES_DIR) dist coverage.out
