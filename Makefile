VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X github.com/armcade-dev/armcade/internal/cli.version=$(VERSION)

.PHONY: build build-arm64 test lint

build:
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o dist/armcade ./cmd/armcade

# Target devices are aarch64; static binary, no libc dependency.
build-arm64:
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags "$(LDFLAGS)" -o dist/armcade-linux-arm64 ./cmd/armcade

test:
	go test -race ./...

lint:
	golangci-lint run
