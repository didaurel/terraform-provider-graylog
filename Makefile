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
VERSION=0.1.3
OS_ARCH=$(shell go env GOOS)_$(shell go env GOARCH)

# Local install directory for Terraform
# Terraform looks for providers under ~/.terraform.d/plugins/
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
