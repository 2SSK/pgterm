BIN := bin/pgterm

.PHONY: build run test lint clean

build:
	CGO_ENABLED=0 go build -o $(BIN) ./cmd/pgterm/

# make run opens default_connection from ~/.config/pgterm/config.toml;
# make run CONN=<name|url> opens another.
run: build
	./$(BIN) $(CONN)

test:
	set -a && . ./.env && go test -v ./...

lint:
	gofmt -l . | tee /dev/stderr | (! read)
	go vet ./...
	golangci-lint run ./...

clean:
	rm -rf bin
