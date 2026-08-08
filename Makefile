BINARY := $(CURDIR)/equipr
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -X main.version=$(VERSION)
GO := go

.PHONY: build test vet clean tidy release-check release-snapshot

build:
	$(GO) build -ldflags "$(LDFLAGS)" -o $(BINARY) ./cmd/equipr

test:
	$(GO) test ./... -race -count=1

vet:
	$(GO) vet ./...

clean:
	rm -rf bin/ dist/ equipr
	$(GO) clean

tidy:
	$(GO) mod tidy

# Validate .goreleaser.yaml.
release-check:
	goreleaser check

# Dry-run the full release pipeline locally (no publish); artifacts land in dist/.
release-snapshot:
	goreleaser release --snapshot --clean
