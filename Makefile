BIN := bin/pgterm

.PHONY: build run test clean

build:
	CGO_ENABLED=0 go build -o $(BIN) ./cmd/pgterm/main.go

run: build
	 set -a && . ./.env && set +a && ./$(BIN)

test:
	set -a && . ./.env && go test -v ./...

clean:
	rm -rf bin
