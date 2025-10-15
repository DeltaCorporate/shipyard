.PHONY: help test test-cli test-database test-manifests test-all build build-all clean install lint lint-fix fmt coverage dev-setup watch-tests ci
.PHONY: api-build api-start api-stop api-logs api-restart web-install web-dev web-build web-start dev dev-stop

# Variables
CLI_DIR := cli
API_DIR := api
WEB_DIR := webapp
TESTS_DIR := tests
BINARY_NAME := shipyard
API_BINARY := shipyard-api
GO := go
GOFLAGS := -v
COVERAGE_DIR := coverage

# Default target
help:
	@echo "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"
	@echo "Shipyard - Makefile Commands"
	@echo "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"
	@echo ""
	@echo "🚀 Development:"
	@echo "  make dev            - Start API + Web (development mode)"
	@echo "  make dev-stop       - Stop all development servers"
	@echo ""
	@echo "🔧 API Commands:"
	@echo "  make api-build      - Build API binary"
	@echo "  make api-start      - Start API server"
	@echo "  make api-stop       - Stop API server"
	@echo "  make api-logs       - View API logs (real-time)"
	@echo "  make api-restart    - Restart API server"
	@echo ""
	@echo "🌐 Web App Commands:"
	@echo "  make web-install    - Install web dependencies"
	@echo "  make web-dev        - Start web dev server"
	@echo "  make web-build      - Build web for production"
	@echo "  make web-start      - Start web production server"
	@echo ""
	@echo "🧪 Testing:"
	@echo "  make test           - Run all tests (CLI + Database)"
	@echo "  make test-cli       - Run CLI unit tests"
	@echo "  make test-database  - Run database layer tests"
	@echo "  make coverage       - Generate coverage reports"
	@echo ""
	@echo "🔨 Building:"
	@echo "  make build          - Build CLI binary"
	@echo "  make build-all      - Build for all platforms"
	@echo "  make install        - Install CLI to /usr/local/bin"
	@echo ""
	@echo "📝 Code Quality:"
	@echo "  make lint           - Run golangci-lint"
	@echo "  make fmt            - Format code with gofmt"
	@echo ""
	@echo "🧹 Cleanup:"
	@echo "  make clean          - Remove build artifacts"
	@echo ""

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
	@rm -rf $(API_DIR)/$(API_BINARY)
	@rm -rf $(API_DIR)/*.log
	@rm -rf $(API_DIR)/*.pid
	@rm -rf $(WEB_DIR)/.next
	@rm -rf $(WEB_DIR)/out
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

# ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━
# API Commands
# ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━

api-build:
	@echo "🔨 Building API..."
	@cd $(API_DIR) && $(GO) build -ldflags="-s -w" -o $(API_BINARY) .
	@echo "✅ API binary: $(API_DIR)/$(API_BINARY)"

api-start: api-build
	@echo "🚀 Starting API server..."
	@if lsof -Pi :8080 -sTCP:LISTEN -t >/dev/null 2>&1; then \
		echo "⚠️  API is already running on port 8080"; \
		echo "   Use 'make api-stop' to stop it first"; \
		exit 1; \
	fi
	@cd $(API_DIR) && ./$(API_BINARY) > api.log 2>&1 & echo $$! > api.pid
	@sleep 1
	@if lsof -Pi :8080 -sTCP:LISTEN -t >/dev/null 2>&1; then \
		echo "✅ API started on http://localhost:8080"; \
		echo "📋 Logs: $(API_DIR)/api.log"; \
		echo "   View logs: make api-logs"; \
		echo "   Stop API: make api-stop"; \
	else \
		echo "❌ API failed to start. Check logs: cat $(API_DIR)/api.log"; \
		exit 1; \
	fi

api-stop:
	@echo "🛑 Stopping API server..."
	@if [ -f $(API_DIR)/api.pid ]; then \
		kill $$(cat $(API_DIR)/api.pid) 2>/dev/null && rm $(API_DIR)/api.pid && echo "✅ API stopped"; \
	elif pkill -9 $(API_BINARY) 2>/dev/null; then \
		echo "✅ API stopped"; \
	else \
		echo "ℹ️  No API running"; \
	fi

api-logs:
	@if [ -f $(API_DIR)/api.log ]; then \
		echo "📋 API Logs (Ctrl+C to quit)"; \
		echo "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"; \
		tail -f $(API_DIR)/api.log; \
	else \
		echo "⚠️  No log file found"; \
		echo "   Start API: make api-start"; \
	fi

api-restart: api-stop api-start

# ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━
# Web App Commands
# ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━

web-install:
	@echo "📦 Installing web dependencies..."
	@cd $(WEB_DIR) && npm install
	@echo "✅ Dependencies installed"

web-dev:
	@echo "🌐 Starting web development server..."
	@echo "   URL: http://localhost:3000"
	@echo "   API: http://localhost:8080"
	@echo ""
	@cd $(WEB_DIR) && npm run dev

web-build:
	@echo "🔨 Building web app for production..."
	@cd $(WEB_DIR) && npm run build
	@echo "✅ Build complete"

web-start: web-build
	@echo "🚀 Starting production web server..."
	@cd $(WEB_DIR) && npm run start

# ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━
# Development Environment
# ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━

dev: api-start
	@echo ""
	@echo "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"
	@echo "🚀 Starting Shipyard Development Environment"
	@echo "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"
	@echo ""
	@echo "✅ API Server:  http://localhost:8080"
	@echo "✅ Web App:     http://localhost:3000"
	@echo ""
	@echo "📋 View API logs:  make api-logs  (in another terminal)"
	@echo "🛑 Stop all:       make dev-stop"
	@echo ""
	@echo "Starting web server..."
	@echo ""
	@cd $(WEB_DIR) && npm run dev

dev-stop: api-stop
	@echo "🛑 Stopping development environment..."
	@pkill -f "next dev" 2>/dev/null || true
	@echo "✅ Development servers stopped"
