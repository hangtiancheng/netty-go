.DEFAULT_GOAL := help
GO ?= go
GOFMT ?= gofmt
PNPM ?= pnpm
PKGS ?= ./...
TEST_FLAGS ?= -timeout=90s
FIND_GO = find . -type d \( -name .git -o -name node_modules -o -name vendor \) -prune -o -type f -name '*.go'

.PHONY: help build b test t race test-race bench coverage cover fmt format fmt-check format-check vet lint tidy verify check ci clean
.PHONY: chat dev tcp files https redis ws-server ws-client ws-echo ws-http autobahn-server autobahn-client

help: ## List developer commands
	@awk 'BEGIN {FS = ":.*## "} /^[a-z-]+:.*## / {printf "  %-18s %s\n", $$1, $$2}' $(MAKEFILE_LIST)

build: ## Compile all packages (b)
	$(GO) build $(PKGS)
b: build

test: ## Run the Go tests (t)
	$(GO) test $(TEST_FLAGS) $(PKGS)
t: test

race: ## Run with the race detector (test-race)
	$(GO) test -race $(TEST_FLAGS) $(PKGS)
test-race: race

bench: ## Run benchmarks with allocation statistics
	$(GO) test -run '^$$' -bench . -benchmem $(PKGS)

coverage: ## Generate coverage.out and list function coverage (cover)
	$(GO) test $(TEST_FLAGS) -coverprofile=coverage.out $(PKGS)
	$(GO) tool cover -func=coverage.out
cover: coverage

fmt: ## Format Go files (format)
	$(FIND_GO) -exec $(GOFMT) -w {} +
format: fmt

format-check: fmt-check
fmt-check: ## Fail on unformatted Go files (format-check)
	@files="$$($(FIND_GO) -exec $(GOFMT) -l {} +)" || exit 1; test -z "$$files" || { echo "$$files"; exit 1; }

vet: ## Run Go static checks
	$(GO) vet $(PKGS)
lint: fmt-check vet ## Check formatting and run vet

tidy: ## Update module metadata
	$(GO) mod tidy

verify: ## Verify cached modules and check module metadata
	$(GO) mod verify
	$(GO) mod tidy -diff

check: verify lint build test ## Run the Go quality checks
ci: check race ## Include race detection

clean: ## Remove generated coverage, keeping reports
	rm -f coverage.out

chat: ## Start the chat demo (dev)
	$(GO) run ./examples/chat_server
dev: chat

tcp: ## Start the TCP demo
	$(GO) run ./examples/tcp_server
files: ## Serve the examples directory
	$(GO) run ./examples/file_server
https: ## Start the HTTPS demo
	$(GO) run ./examples/https_server
redis: ## Connect to local Redis
	$(GO) run ./examples/redis_cli
ws-server: ## Start the WebSocket server
	$(GO) run ./examples/websocket/server
ws-client: ## Start the WebSocket client
	$(GO) run ./examples/websocket/client
ws-echo: ## Start the echo server
	$(GO) run ./examples/websocket/echo
ws-http: ## Demonstrate HTTP upgrade
	$(GO) run ./examples/websocket/http_server

autobahn-server: ## Test the Go server with Docker
	$(PNPM) autobahn:server
autobahn-client: ## Test the Go client with Docker
	$(PNPM) autobahn:client
