.PHONY: bin/chip8 test

bin/chip8:
	go build -o $@ ./cmd/chip8

test:
	go test ./...
