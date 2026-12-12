.PHONY: bin/chip8 test vet

bin/chip8:
	go build -o $@ ./cmd/chip8

test:
	go test ./...

vet:
	go vet ./...
