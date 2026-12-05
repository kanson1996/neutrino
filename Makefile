SHELL := /bin/sh
BIN := bin/neu
GOFLAGS := -trimpath
LDFLAGS := -s -w

.PHONY: all web build test test-race vet smoke dist clean

all: build

web:
	@if [ -f package-lock.json ]; then npm ci; else npm install; fi
	npm run build

build: web
	CGO_ENABLED=0 go build $(GOFLAGS) -ldflags "$(LDFLAGS)" -o $(BIN) ./cmd/neu

test:
	go test ./...

test-race:
	go test -race ./...

vet:
	go vet ./...

smoke: build
	./scripts/smoke.sh

dist: build
	mkdir -p dist
	CGO_ENABLED=0 GOOS=linux  GOARCH=amd64 go build $(GOFLAGS) -ldflags "$(LDFLAGS)" -o dist/neu-linux-amd64 ./cmd/neu
	CGO_ENABLED=0 GOOS=linux  GOARCH=arm64 go build $(GOFLAGS) -ldflags "$(LDFLAGS)" -o dist/neu-linux-arm64 ./cmd/neu
	CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build $(GOFLAGS) -ldflags "$(LDFLAGS)" -o dist/neu-darwin-arm64 ./cmd/neu
	CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 go build $(GOFLAGS) -ldflags "$(LDFLAGS)" -o dist/neu-darwin-amd64 ./cmd/neu
	@echo "binaries in ./dist"

clean:
	rm -rf bin dist
