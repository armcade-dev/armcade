VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X github.com/armcade-dev/armcade/internal/cli.version=$(VERSION)
# Release architectures (Go names); aarch64 handhelds first, x86_64 next.
ARCHS := arm64 amd64
# libchdr (package chd) is C, built with cgo: zig cross-compiles it against musl for each architecture, so a release
# binary stays static, with no libc dependency.
ZIG_TARGET_arm64 := aarch64-linux-musl
ZIG_TARGET_amd64 := x86_64-linux-musl
STATIC := -linkmode external -extldflags '-static -s'

.PHONY: build release $(ARCHS:%=build-%) test lint

build:
	go build -trimpath -ldflags "$(LDFLAGS)" -o dist/armcade ./cmd/armcade

release: $(ARCHS:%=build-%)

$(ARCHS:%=build-%): build-%:
	CGO_ENABLED=1 CC="zig cc -target $(ZIG_TARGET_$*)" GOOS=linux GOARCH=$* \
		go build -trimpath -ldflags "$(LDFLAGS) $(STATIC)" -o dist/armcade-linux-$* ./cmd/armcade

test:
	go test -race ./...

lint:
	golangci-lint run
