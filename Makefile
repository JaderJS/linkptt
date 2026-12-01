.PHONY: help fmt test test-race vet check build build-server build-terminal clean

help: ## Show available commands
	@grep -E '^[a-zA-Z0-9_-]+:.*?## .*$$' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "} {printf "%-18s %s\n", $$1, $$2}'

fmt: ## Format Go source files
	gofmt -w $$(find cmd internal pkg -type f -name '*.go')

test: ## Run Go tests
	go test ./...

test-race: ## Run Go tests with the race detector
	go test -race ./...

vet: ## Run go vet
	go vet ./...

check: fmt vet test ## Run baseline Go quality checks

build: build-server build-terminal ## Build both Go applications

build-server: ## Build the PTT server
	mkdir -p bin
	go build -o bin/ptt-server ./cmd/ptt-server

build-terminal: ## Build the PTT terminal
	mkdir -p bin
	go build -o bin/ptt-terminal ./cmd/ptt-terminal

clean: ## Remove generated binaries and coverage files
	rm -rf bin dist build coverage.out coverage.html
