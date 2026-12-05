BIN := bin/pgterm

.PHONY: build run test lint clean

build:
	CGO_ENABLED=0 go build -o $(BIN) ./cmd/pgterm/

run: build
	 set -a && . ./.env && set +a && ./$(BIN) "$$PGTERM_DSN"

test:
	set -a && . ./.env && go test -v ./...

lint:
	gofmt -l . | tee /dev/stderr | (! read)
	go vet ./...
	golangci-lint run ./...

clean:
	rm -rf bin
