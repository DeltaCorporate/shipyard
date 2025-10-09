.PHONY: test test-verbose test-coverage test-database test-manifests test-monitoring test-k8s bench clean help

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
