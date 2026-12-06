BIN := bin/pgterm

.PHONY: build run test test-matrix lint clean

build:
	CGO_ENABLED=0 go build -o $(BIN) ./cmd/pgterm/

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
