.PHONY: build test run tidy

build:
	go build -o bin/portfolio ./cmd/portfolio

test:
	go test ./...

run:
	go run ./cmd/portfolio

tidy:
	go mod tidy
