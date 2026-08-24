.PHONY: build test run tidy web-install web-build build-all

build:
	go build -o bin/portfolio ./cmd/portfolio

test:
	go test ./...

run:
	go run ./cmd/portfolio

tidy:
	go mod tidy

web-install:
	cd web && npm install

web-build:
	cd web && npm run build

build-all: web-build build
