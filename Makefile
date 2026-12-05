BIN := bin/pgterm

.PHONY: build run test clean

build:
	CGO_ENABLED=0 go build -o $(BIN) ./cmd/pgterm/

run: build
	 set -a && . ./.env && set +a && ./$(BIN) $(ARGS)

test:
	set -a && . ./.env && go test -v ./...

clean:
	rm -rf bin
