.PHONY: check test test-integration lint fmt fmt-check build tidy

BIN := bin/faultline
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)

check: fmt-check lint test build

test:
	go test -race ./...

test-integration:
	go test -race -tags integration ./...

lint:
	golangci-lint run

fmt:
	gofumpt -l -w .
	gci write --skip-generated -s standard -s default -s 'prefix(github.com/aditiakansha/faultline)' .

fmt-check:
	@out="$$(gofumpt -l .)"; if [ -n "$$out" ]; then echo "gofumpt needed:"; echo "$$out"; exit 1; fi
	@out="$$(gci list --skip-generated -s standard -s default -s 'prefix(github.com/aditiakansha/faultline)' .)"; if [ -n "$$out" ]; then echo "gci needed:"; echo "$$out"; exit 1; fi

build:
	go build -ldflags "-X main.version=$(VERSION)" -o $(BIN) ./cmd/faultline

tidy:
	go mod tidy
	go mod verify
