BIN := bin/pgterm
# The version is the git tag (or commit) the binary is built from.
VERSION := $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
# -trimpath: no build paths in the binary; -s -w: no symbol or debug tables.
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: build run test test-matrix lint clean

build:
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o $(BIN) ./cmd/pgterm/

# make run opens default_connection from ~/.config/pgterm/config.toml;
# make run CONN=<name|url> opens another.
run: build
	./$(BIN) $(CONN)

test:
	set -a && . ./.env && go test -v ./...

# Every supported PostgreSQL major version, each in a throwaway container.
test-matrix:
	scripts/test-matrix.sh

lint:
	gofmt -l . | tee /dev/stderr | (! read)
	go vet ./...
	golangci-lint run ./...

clean:
	rm -rf bin
