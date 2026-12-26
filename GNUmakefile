# If you update this file, please follow:
# https://suva.sh/posts/well-documented-makefiles/

.DEFAULT_GOAL:=help

# Go variables
GOOS ?= $(shell go env GOOS)
GOARCH ?= $(shell go env GOARCH)
MODULE_GO_VERSION ?= $(shell go list -m -f '{{.GoVersion}}')

# Output
TIME   = `date +%H:%M:%S`
GREEN  := $(shell printf "\033[32m")
RED    := $(shell printf "\033[31m")
CNone  := $(shell printf "\033[0m")
OK   = echo ${TIME} ${GREEN}[ OK ]${CNone}
ERR  = echo ${TIME} ${RED}[ ERR ]${CNone} "error:"

##@ Help Targets
help:  ## Display this help
	@awk 'BEGIN {FS = ":.*##"; printf "\nUsage:\n  make \033[36m<target>\033[0m\n"} /^[a-zA-Z_-]+:.*?##/ { printf "  \033[36m%-15s\033[0m %s\n", $$1, $$2 } /^##@/ { printf "\n\033[0m%s\033[0m\n", substr($$0, 5) } ' $(MAKEFILE_LIST)

##@ Static Analysis Targets

check-diff: reviewable ## Execute branch is clean
	git --no-pager diff
	git diff --quiet || ($(ERR) please run 'make reviewable' to include all changes && false)
	@$(OK) branch is clean

# Keep module graph readonly during generate so local GOFLAGS=-mod=mod
# (or tfplugindocs) cannot leave go.mod/go.sum dirty before tidy.
GO_MOD_READONLY ?= GOFLAGS=-mod=readonly

reviewable: fmt vet lint generate docs-score-check ## Ensure code is ready for review
	git submodule update --remote
	$(GO_MOD_READONLY) go mod tidy

fmt: ## Run go fmt against code
	go fmt ./...

vet: ## Run go vet against code
	go vet ./...

lint: golangci-lint ## Run golangci-lint against code
	$(GOLANGCI_LINT) run --allow-parallel-runners

generate:
	$(GO_MOD_READONLY) go generate ./...

docs-score-check: ## Fail when docs score has unresolved defects
	python3 tools/docs_score/score.py --json-only
	@python3 -c 'import json,sys; d=json.load(open("tools/docs_score/score.json")); ts=d.get("total_score",0); pf=d.get("pages_failing",0); print(f"docs score check: total_score={ts}, pages_failing={pf}"); sys.exit(1 if (ts > 0 and pf > 0) else 0)'

##@ Schema Guard Targets
# The schema snapshot guards the SDK v2 -> Plugin Framework migration: moving a
# resource or data source must not change the provider schema Terraform sees.
# See tools/schemadiff/README.md.
.PHONY: schema-check schema-snapshot
schema-check: ## Fail when the provider schema differs from tools/schemadiff/schema_snapshot.txt
	go run ./tools/schemadiff

schema-snapshot: ## Regenerate tools/schemadiff/schema_snapshot.txt after an intended schema change
	go run ./tools/schemadiff -write

##@ Test Targets
# Note: despite the historical `testacc` name, nothing in this repo uses the
# Terraform acceptance-test framework (no resource.TestCase blocks gated on
# TF_ACC). Everything under spectrocloud/*_test.go is a plain Go unit test
# that talks to an in-process mock Palette API server started by TestMain —
# see tests/mockApiServer/mockserver. The canonical target is `make test`;
# `testacc` is retained as an alias so existing CI pipelines keep working.
#
# Presence check: `go tool -n covdata` prints the tool's cached path and
# exits 0 iff the tool is installed (Go 1.20+). Every other approach we
# tried (`go tool covdata`, `... help`, `... percent -h`) exits non-zero
# even when the tool is present, so the coverage branch was silently
# never taken — leaving profile.cov unwritten and CI's coverage summary
# blank. Don't "simplify" this back.
.PHONY: test testacc
test: ## Run unit tests with coverage
	@if go tool -n covdata >/dev/null 2>&1; then \
		go test -v $(TESTARGS) -covermode=atomic -coverpkg=./... -coverprofile=profile.cov ./spectrocloud/... -timeout 120m; \
	else \
		echo "go tool covdata not available; running tests without coverage flags"; \
		go test -v $(TESTARGS) ./spectrocloud/... -timeout 120m; \
	fi

testacc: test ## Deprecated alias for `test`; retained for CI compatibility

##@ Development Targets
DEV_PROVIDER_VERSION=100.100.100
dev-provider:  ## Generate dev provider
	bash generate_dev_provider.sh $(DEV_PROVIDER_VERSION)

.PHONY: test-with-coverage
test-with-coverage: test ## Alias for `test` that prints total coverage after running
	@echo "Total coverage:"
	@go tool cover -func=profile.cov | grep total


.PHONY: coverage
coverage: ## Show coverage from existing profile.cov
	@go tool cover -func=profile.cov | grep total

# Tools Section

BIN_DIR ?= ./bin
bin-dir:
	test -d $(BIN_DIR) || mkdir $(BIN_DIR)

GOLANGCI_VERSION ?= 2.15.0
GOLANGCI_LINT=$(BIN_DIR)/golangci-lint
golangci-lint: bin-dir
	GOTOOLCHAIN=go$(MODULE_GO_VERSION) GOBIN=$(abspath $(BIN_DIR)) go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v$(GOLANGCI_VERSION)
