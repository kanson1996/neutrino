SHELL := /bin/sh
BIN := bin/neu
GOFLAGS := -trimpath
# Release metadata: tag builds get the tag (e.g. v0.2.0), plain builds "dev".
VERSION ?= $(shell git describe --tags --exact-match 2>/dev/null || echo dev)
COMMIT ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo unknown)
LDFLAGS := -s -w -X github.com/kanson1996/neutrino/internal/protocol.Version=$(VERSION) -X github.com/kanson1996/neutrino/internal/protocol.Commit=$(COMMIT)

.PHONY: all web build linux linux-amd64 linux-arm64 dist test test-race vet smoke clean

all: build

web:
	@if [ -f package-lock.json ]; then npm ci; else npm install; fi
	npm run build

# Host build -> bin/neu. This binary only runs on the machine that built it
# (e.g. darwin/arm64 on an Apple Silicon Mac). For a server use `make linux-amd64`
# / `make linux-arm64` / `make dist`, or pass a target explicitly:
#   make build GOOS=linux GOARCH=amd64
build: web
	@echo "go build $$(go env GOOS)/$$(go env GOARCH) $(VERSION) -> $(BIN)"
	CGO_ENABLED=0 go build $(GOFLAGS) -ldflags "$(LDFLAGS)" -o $(BIN) ./cmd/neu

# Server builds. Use these when the binary will run on another machine;
# `bin/neu` from a Mac cannot run on Linux ("Exec format error").
linux: linux-amd64

linux-amd64: web
	@echo "go build linux/amd64 $(VERSION) -> bin/neu-linux-amd64"
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build $(GOFLAGS) -ldflags "$(LDFLAGS)" -o bin/neu-linux-amd64 ./cmd/neu

linux-arm64: web
	@echo "go build linux/arm64 $(VERSION) -> bin/neu-linux-arm64"
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build $(GOFLAGS) -ldflags "$(LDFLAGS)" -o bin/neu-linux-arm64 ./cmd/neu

test:
	go test ./...

test-race:
	go test -race ./...

vet:
	go vet ./...

smoke: build
	./scripts/smoke.sh

dist: web
	mkdir -p dist
	CGO_ENABLED=0 GOOS=linux  GOARCH=amd64 go build $(GOFLAGS) -ldflags "$(LDFLAGS)" -o dist/neu-linux-amd64 ./cmd/neu
	CGO_ENABLED=0 GOOS=linux  GOARCH=arm64 go build $(GOFLAGS) -ldflags "$(LDFLAGS)" -o dist/neu-linux-arm64 ./cmd/neu
	CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build $(GOFLAGS) -ldflags "$(LDFLAGS)" -o dist/neu-darwin-arm64 ./cmd/neu
	CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 go build $(GOFLAGS) -ldflags "$(LDFLAGS)" -o dist/neu-darwin-amd64 ./cmd/neu
	@echo "binaries in ./dist"
	@echo "to let the hub serve them: copy dist/ next to the neu binary or into its data dir,"
	@echo "or start the hub with NEUTRINO_DIST_DIR=$(CURDIR)/dist"

clean:
	rm -rf bin dist
