.PHONY: check lint test run build

check: lint test

lint:
	pipx run tools/structure-check.py
	test -z "$$(gofmt -l cmd internal)"
	go vet ./...
	go run honnef.co/go/tools/cmd/staticcheck@v0.8.2 ./...

test:
	go test -timeout 30m ./...

VERSION = $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)

# Settings in ./config/kontor.yaml (outside Git).
run:
	KONTOR_CONFIG=./config go run -ldflags="-X main.version=$(VERSION)" ./cmd/kontor serve

build:
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X main.version=$(VERSION)" -o bin/kontor ./cmd/kontor
