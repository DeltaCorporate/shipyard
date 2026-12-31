.PHONY: e2e-up e2e e2e-upgrade test test-verbose test-coverage test-database test-manifests test-monitoring test-k8s bench clean help

# Default target
help:
	@echo "Shipyard Tests - Available Commands:"
	@echo ""
	@echo "  make test             Run all tests"
	@echo "  make test-verbose     Run tests with verbose output"
	@echo "  make test-coverage    Run tests with coverage report"
	@echo "  make test-database    Run database tests only"
	@echo "  make test-manifests   Run manifests tests only"
	@echo "  make test-monitoring  Run monitoring tests only"
	@echo "  make test-k8s         Run k8s tests only"
	@echo "  make e2e-up           Start a throwaway k3s in Docker"
	@echo "  make e2e              Run end-to-end tests on it (needs kubectl)"
	@echo "  make e2e-upgrade      Upgrade apps of v0.0.57, on another k3s (needs kubectl)"
	@echo "  make bench            Run benchmarks"
	@echo "  make clean            Clean test artifacts"
	@echo ""

# Run all tests
test:
	@echo "🧪 Running all tests..."
	@go test -count=1 ./...

# Run tests with verbose output
test-verbose:
	@echo "🧪 Running tests (verbose)..."
	@go test -v -count=1 ./...

# Run tests with coverage
test-coverage:
	@echo "📊 Running tests with coverage..."
	@go test -cover -count=1 ./...
	@echo ""
	@echo "For detailed coverage report:"
	@echo "  go test -coverprofile=coverage.out -count=1 ./..."
	@echo "  go tool cover -html=coverage.out"

# Run database tests
test-database:
	@echo "🗄️  Running database tests..."
	@go test -v -count=1 ./cli/pkg/database/...

# Run manifests tests
test-manifests:
	@echo "📄 Running manifests tests..."
	@go test -v -count=1 ./cli/pkg/manifests/...

# Run monitoring tests
test-monitoring:
	@echo "📊 Running monitoring tests..."
	@go test -v ./cli/pkg/monitoring/...

# Run k8s tests
test-k8s:
	@echo "☸️  Running k8s tests..."
	@go test -v ./cli/pkg/k8s/...

# End-to-end tests on a throwaway k3s cluster (Docker container "shipyard-e2e")
e2e-up:
	@./e2e/k3s.sh up

e2e:
	@vars="$$(./e2e/k3s.sh env)" && eval "$$vars" && go test -tags e2e -count=1 -v -timeout 15m ./e2e

# Deploy apps with the published v0.0.57, then with this version. It has its own cluster, the
# container "shipyard-upgrade", because the old version needs an option of Traefik.
OLD_SHIPYARD = $${TMPDIR:-/tmp}/shipyard-v0.0.57
e2e-upgrade:
	@[ -x "$(OLD_SHIPYARD)" ] || { curl -fsSL -o "$(OLD_SHIPYARD).part" \
		"https://github.com/DeltaCorporate/shipyard/releases/download/v0.0.57/shipyard-$$(go env GOOS)-$$(go env GOARCH)" && \
		chmod +x "$(OLD_SHIPYARD).part" && mv "$(OLD_SHIPYARD).part" "$(OLD_SHIPYARD)"; }
	@export E2E_CLUSTER_NAME=shipyard-upgrade; \
		docker inspect shipyard-upgrade >/dev/null 2>&1 && cmd=env || cmd=up; \
		vars="$$(./e2e/k3s.sh $$cmd)" && eval "$$vars" && \
		E2E_OLD_SHIPYARD="$(OLD_SHIPYARD)" go test -tags e2e -count=1 -v -timeout 10m -run TestUpgradeFromOldVersion ./e2e

# Run benchmarks
bench:
	@echo "⚡ Running benchmarks..."
	@go test -bench=. -benchmem ./...

# Watch tests (requires entr)
watch:
	@echo "👀 Watching for changes..."
	@find . -name "*.go" | entr -c make test

# Clean test artifacts
clean:
	@echo "🧹 Cleaning test artifacts..."
	@rm -f coverage.out
	@rm -f *.test
	@echo "Done!"

# Update dependencies
deps:
	@echo "📦 Updating dependencies..."
	@go mod tidy
	@echo "Done!"
