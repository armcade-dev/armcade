VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X github.com/armcade-dev/armcade/internal/cli.version=$(VERSION)
# Release architectures, named as uname -m names them (Go calls them arm64 and amd64); aarch64 handhelds first.
ARCHS := aarch64 x86_64
GOARCH_aarch64 := arm64
GOARCH_x86_64 := amd64
# libchdr (package chd) and rcheevos (package rahash) are C, built with cgo: zig cross-compiles them against musl for
# each architecture, so a release binary stays static, with no libc dependency.
ZIG_TARGET_aarch64 := aarch64-linux-musl
ZIG_TARGET_x86_64 := x86_64-linux-musl
STATIC := -linkmode external -extldflags '-static -s'

.PHONY: build release $(ARCHS:%=build-%) test lint

build:
	go build -trimpath -ldflags "$(LDFLAGS)" -o dist/armcade ./cmd/armcade

release: $(ARCHS:%=build-%)

$(ARCHS:%=build-%): build-%:
	CGO_ENABLED=1 CC="zig cc -target $(ZIG_TARGET_$*)" GOOS=linux GOARCH=$(GOARCH_$*) \
		go build -trimpath -ldflags "$(LDFLAGS) $(STATIC)" -o dist/armcade-linux-$* ./cmd/armcade

test:
	go test -race ./...

lint:
	golangci-lint run
