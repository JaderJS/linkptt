
.PHONY: help fmt test test-race vet check build build-server build-terminal bun-install clean

GO_FILES := $(shell find . \
	-type d \( \
		-path './.git' -o \
		-path './.data' -o \
		-path './node_modules' -o \
		-path './vendor' \
	\) -prune -o \
	-type f -name '*.go' -print)

help: ## Show available commands
	@grep -E '^[a-zA-Z0-9_-]+:.*?## .*$$' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "} {printf "%-18s %s\n", $$1, $$2}'

fmt: ## Format Go source files
	@if [ -n "$(GO_FILES)" ]; then gofmt -w $(GO_FILES); fi

test: ## Run Go tests
	go test ./...

test-race: ## Run Go tests with race detector
	go test -race ./...

vet: ## Run go vet
	go vet ./...

check: fmt vet test ## Run baseline Go quality checks

build: build-server build-terminal ## Build both Go applications

build-server: ## Build the PTT server
	mkdir -p bin
	go build -o bin/ptt-server ./cmd/server

build-terminal: ## Build the PTT terminal
	mkdir -p bin
	go build -o bin/ptt-terminal ./cmd/terminal

bun-install: ## Install JavaScript dependencies
	bun install

clean: ## Remove generated artifacts
	rm -rf bin dist build coverage.out coverage.html

load-env:
	set -a
	source .env
	set +a

git-pull:
	git add .
	git commit -m "test/auth with identity"
	git push -u origin feat/identity-authentication