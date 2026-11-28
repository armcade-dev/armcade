VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X github.com/armcade-dev/armcade/internal/cli.version=$(VERSION)
# Release architectures (Go names); aarch64 handhelds first, x86_64 next.
ARCHS := arm64 amd64

.PHONY: build release $(ARCHS:%=build-%) test lint

build:
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o dist/armcade ./cmd/armcade

release: $(ARCHS:%=build-%)

# Static binaries, no libc dependency.
$(ARCHS:%=build-%): build-%:
	CGO_ENABLED=0 GOOS=linux GOARCH=$* go build -trimpath -ldflags "$(LDFLAGS)" -o dist/armcade-linux-$* ./cmd/armcade

test:
	go test -race ./...

lint:
	golangci-lint run
