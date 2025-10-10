.PHONY: help test test-cli test-database test-manifests test-all build build-all clean install lint lint-fix fmt coverage dev-setup watch-tests ci

# Variables
CLI_DIR := cli
TESTS_DIR := tests
BINARY_NAME := shipyard
GO := go
GOFLAGS := -v
COVERAGE_DIR := coverage

# Default target
help:
	@echo "Shipyard - Makefile Commands"
	@echo ""
	@echo "Testing:"
	@echo "  make test           - Run all tests (CLI + Database)"
	@echo "  make test-cli       - Run CLI unit tests"
	@echo "  make test-database  - Run database layer tests"
	@echo "  make coverage       - Generate coverage reports"
	@echo ""
	@echo "Building:"
	@echo "  make build          - Build CLI binary"
	@echo "  make build-all      - Build for all platforms"
	@echo "  make install        - Install CLI to /usr/local/bin"
	@echo ""
	@echo "Code Quality:"
	@echo "  make lint           - Run golangci-lint"
	@echo "  make fmt            - Format code with gofmt"
	@echo ""
	@echo "Cleanup:"
	@echo "  make clean          - Remove build artifacts"

# Test commands
test: test-cli test-database
	@echo "✅ All tests passed!"

test-cli:
	@echo "🧪 Running CLI tests..."
	@cd $(CLI_DIR) && $(GO) test $(GOFLAGS) -race -count=1 ./...

test-database:
	@echo "🧪 Running database tests..."
	@cd $(TESTS_DIR) && $(GO) test $(GOFLAGS) -race -count=1 ./cli/pkg/database/...

test-manifests:
	@echo "🧪 Running manifests tests..."
	@cd $(TESTS_DIR) && $(GO) test $(GOFLAGS) -race -count=1 ./cli/pkg/manifests/...

test-all: test-cli test-database test-manifests
	@echo "✅ All tests completed!"

# Coverage
coverage:
	@echo "📊 Generating coverage reports..."
	@mkdir -p $(COVERAGE_DIR)
	@cd $(CLI_DIR) && $(GO) test -coverprofile=../$(COVERAGE_DIR)/coverage-cli.out -covermode=atomic ./...
	@cd $(TESTS_DIR) && $(GO) test -coverprofile=../$(COVERAGE_DIR)/coverage-tests.out -covermode=atomic ./...
	@echo ""
	@echo "CLI Coverage:"
	@$(GO) tool cover -func=$(COVERAGE_DIR)/coverage-cli.out | tail -1
	@echo ""
	@echo "Tests Coverage:"
	@$(GO) tool cover -func=$(COVERAGE_DIR)/coverage-tests.out | tail -1
	@echo ""
	@echo "📄 HTML reports:"
	@$(GO) tool cover -html=$(COVERAGE_DIR)/coverage-cli.out -o $(COVERAGE_DIR)/coverage-cli.html
	@$(GO) tool cover -html=$(COVERAGE_DIR)/coverage-tests.out -o $(COVERAGE_DIR)/coverage-tests.html
	@echo "  - $(COVERAGE_DIR)/coverage-cli.html"
	@echo "  - $(COVERAGE_DIR)/coverage-tests.html"

# Build commands
build:
	@echo "🔨 Building CLI..."
	@cd $(CLI_DIR) && $(GO) build -ldflags="-s -w -X main.version=dev" -o $(BINARY_NAME) .
	@echo "✅ Binary: $(CLI_DIR)/$(BINARY_NAME)"

build-all:
	@echo "🔨 Building for all platforms..."
	@mkdir -p dist
	@echo "  • Linux amd64..."
	@cd $(CLI_DIR) && GOOS=linux GOARCH=amd64 CGO_ENABLED=0 $(GO) build -ldflags="-s -w" -o ../dist/$(BINARY_NAME)-linux-amd64 .
	@echo "  • Linux arm64..."
	@cd $(CLI_DIR) && GOOS=linux GOARCH=arm64 CGO_ENABLED=0 $(GO) build -ldflags="-s -w" -o ../dist/$(BINARY_NAME)-linux-arm64 .
	@echo "  • macOS amd64..."
	@cd $(CLI_DIR) && GOOS=darwin GOARCH=amd64 CGO_ENABLED=0 $(GO) build -ldflags="-s -w" -o ../dist/$(BINARY_NAME)-darwin-amd64 .
	@echo "  • macOS arm64..."
	@cd $(CLI_DIR) && GOOS=darwin GOARCH=arm64 CGO_ENABLED=0 $(GO) build -ldflags="-s -w" -o ../dist/$(BINARY_NAME)-darwin-arm64 .
	@echo "  • Windows amd64..."
	@cd $(CLI_DIR) && GOOS=windows GOARCH=amd64 CGO_ENABLED=0 $(GO) build -ldflags="-s -w" -o ../dist/$(BINARY_NAME)-windows-amd64.exe .
	@echo "✅ Built binaries in dist/"

install: build
	@echo "📦 Installing $(BINARY_NAME)..."
	@cp $(CLI_DIR)/$(BINARY_NAME) /usr/local/bin/$(BINARY_NAME)
	@chmod +x /usr/local/bin/$(BINARY_NAME)
	@echo "✅ Installed to /usr/local/bin/$(BINARY_NAME)"

# Code quality
lint:
	@echo "🔍 Running linter..."
	@cd $(CLI_DIR) && golangci-lint run --config ../.golangci.yml --timeout=5m ./...

lint-fix:
	@echo "🔧 Running linter with auto-fix..."
	@cd $(CLI_DIR) && golangci-lint run --config ../.golangci.yml --fix --timeout=5m ./...

fmt:
	@echo "🎨 Formatting code..."
	@cd $(CLI_DIR) && $(GO) fmt ./...
	@cd $(TESTS_DIR) && $(GO) fmt ./...
	@echo "✅ Code formatted"

# Cleanup
clean:
	@echo "🧹 Cleaning build artifacts..."
	@rm -rf $(CLI_DIR)/$(BINARY_NAME)
	@rm -rf dist/
	@rm -rf $(COVERAGE_DIR)/
	@rm -rf $(CLI_DIR)/coverage*.out
	@rm -rf $(TESTS_DIR)/coverage*.out
	@echo "✅ Cleaned"

# Development helpers
dev-setup:
	@echo "🔧 Setting up development environment..."
	@cd $(CLI_DIR) && $(GO) mod download
	@cd $(TESTS_DIR) && $(GO) mod download
	@echo "✅ Dependencies downloaded"

watch-tests:
	@echo "👀 Watching tests (requires entr)..."
	@find $(CLI_DIR) $(TESTS_DIR) -name "*.go" | entr -c make test

# CI simulation
ci: lint test build
	@echo "✅ CI checks passed!"
