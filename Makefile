# Makefile for developing the Graylog Terraform provider
#
# Main commands:
#   make build    - Build the provider
#   make install  - Install the provider locally for testing
#   make test     - Run unit tests
#   make testacc  - Run acceptance tests (requires Graylog)

# No C compiler on this dev workspace, and a static binary is what we want
# for a provider anyway — every target below needs this, not just build.
export CGO_ENABLED=0

# Variables
BINARY_NAME=terraform-provider-graylog
# git describe without the "v": "0.1.7" on the tag itself,
# "0.1.7-12-gf1e3c65" (a semver pre-release) on later commits, with
# "-dirty" for uncommitted changes. "dev" outside a tagged checkout.
# Override with `make build VERSION=x.y.z`.
VERSION ?= $(shell git describe --tags --dirty 2>/dev/null | sed 's/^v//' || true)
ifeq ($(VERSION),)
VERSION = dev
endif
OS_ARCH=$(shell go env GOOS)_$(shell go env GOARCH)

# Local install directory for Terraform/OpenTofu's implicit filesystem
# mirror (~/.terraform.d/plugins/). Installed under the "local/graylog"
# address on purpose, so it never shadows the registry's didaurel/graylog:
# use `source = "local/graylog"` and `version = "<VERSION>"` to pick it up.
# To test the working copy as didaurel/graylog instead, use `make build`
# plus a dev_overrides block pointing at this directory (no `init` needed).
INSTALL_DIR=~/.terraform.d/plugins/registry.terraform.io/local/graylog/$(VERSION)/$(OS_ARCH)

.PHONY: build install clean test testacc fmt lint deps docs help

# Build the provider
build:
	go build -ldflags "-X main.version=$(VERSION)" -o $(BINARY_NAME)

# Install the provider locally for manual testing
install: build
	mkdir -p $(INSTALL_DIR)
	cp $(BINARY_NAME) $(INSTALL_DIR)/

# Clean up compiled files
clean:
	rm -f $(BINARY_NAME)
	rm -rf ~/.terraform.d/plugins/registry.terraform.io/local/graylog/

# Run unit tests
test:
	go test -v ./...

# Run acceptance tests (requires a real Graylog instance)
# Required environment variables:
#   GRAYLOG_ENDPOINT - Graylog API URL (e.g. https://graylog.example.com/api)
#   GRAYLOG_TOKEN    - API token (used via token auth, see client.NewGraylogClientWithToken)
testacc:
	TF_ACC=1 go test -v ./... -timeout 120m

# Format the Go code
fmt:
	go fmt ./...

# Check the code with golangci-lint
lint:
	golangci-lint run

# Download dependencies
deps:
	go mod tidy
	go mod download

# Generate documentation (requires terraform-plugin-docs)
docs:
	go generate ./...

# Show help
help:
	@echo "Available commands:"
	@echo "  make build    - Build the provider"
	@echo "  make install  - Install the provider locally"
	@echo "  make test     - Run unit tests"
	@echo "  make testacc  - Run acceptance tests"
	@echo "  make clean    - Clean up files"
	@echo "  make deps     - Download dependencies"
	@echo "  make fmt      - Format the code"
	@echo "  make lint     - Run golangci-lint (config: .golangci.yml)"
	@echo "  make docs     - Regenerate docs/"
