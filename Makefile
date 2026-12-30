.PHONY: build ci clean cover cover-check doctor fmt fmt-check gate help install lint run screenshots test test-all test-fast test-integration tests-touched uninstall

# The race detector needs cgo; some machines default it off.
RACE_ENV := CGO_ENABLED=1

# Where make install/uninstall place the binary: ~/bin by default (on PATH).
# DESTDIR stages the whole tree elsewhere (packaging); the binary never sees it.
BINDIR ?= $(HOME)/bin

# The default target: list the targets with their one-line descriptions
# (the `## ` comment after each target name).
.DEFAULT_GOAL := help

build: ## Build bin/lazybrew
	go build -o bin/lazybrew ./cmd/lazybrew

# The gate: fmt-check (verifies, never writes), vet, the touched-tests guard
# and the race tests. No build: it must pass on a fresh clone and emit no
# artifacts.
ci: fmt-check lint tests-touched test ## fmt-check, vet, tests touched, race tests (no build)

clean: ## Remove bin/
	rm -rf bin/

cover: ## Open the HTML coverage report
	go test ./... -coverprofile=coverage.out -count=1
	go tool cover -html=coverage.out

cover-check: ## Check the per-package coverage floors
	@./scripts/check-coverage.sh

doctor: ## read-only dependency check: build and runtime needs, grouped, met/unmet
	./scripts/doctor.sh

fmt: ## Format the code with gofmt
	gofmt -s -w .

fmt-check: ## Fail if any file needs gofmt
	@files="$$(gofmt -l .)"; if [ -n "$$files" ]; then echo "Files needing gofmt:"; echo "$$files"; exit 1; fi

# The pre-tag gate: the ci gate, every tier (integration needs real Homebrew)
# and a build.
gate: ci test-all build ## ci + test-all + build (pre-tag)

help: ## Show this list of targets
	@awk 'BEGIN {FS = ":.*## "} /^[a-zA-Z_-]+:.*## / {printf "  \033[36m%-17s\033[0m %s\n", $$1, $$2}' $(MAKEFILE_LIST)

install: build ## Build, then install the binary into ~/bin
	mkdir -p -- "$(DESTDIR)$(BINDIR)"
	install -m 0755 bin/lazybrew "$(DESTDIR)$(BINDIR)/lazybrew"

lint: ## Run go vet
	go vet ./...

run: build ## Build, then launch the TUI
	./bin/lazybrew

# Records over a fake brew, never the real one.
screenshots: ## Record docs/screenshot-*.png (needs vhs)
	./scripts/screenshots/run.sh

# The release/lane gate's test step.
test: ## Run the unit tests with the race detector
	$(RACE_ENV) go test ./... -race -count=1

# The pre-merge gate: the race tests plus the integration tier.
test-all: test test-integration ## test + every test-* tier

# Quick per-commit check: no race detector. Pass PKG to narrow it,
# e.g. `make test-fast PKG=./internal/gui/...`.
PKG ?= ./...
test-fast: ## Run the unit tests without -race (PKG=./internal/gui/... narrows it)
	go test $(PKG) -count=1

test-integration: ## Run the integration tests (needs real Homebrew)
	$(RACE_ENV) go test ./... -v -race -count=1 -tags=integration

# BASE=<rev> sets the range start (default: merge-base with origin).
tests-touched: ## Fail if production Go changed with no *_test.go (No-Test: trailer skips)
	@./scripts/check-tests-touched.sh

uninstall: ## Remove the installed binary from ~/bin
	rm -f -- "$(DESTDIR)$(BINDIR)/lazybrew"
