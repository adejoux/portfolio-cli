.PHONY: build test run tidy fmt lint vuln web-install web-build build-all

build:
	go build -o bin/portfolio ./cmd/portfolio

test:
	go test -race ./...

run:
	go run ./cmd/portfolio

tidy:
	go mod tidy

fmt:
	gofmt -w .

lint:
	@test -z "$$(gofmt -l .)" || { echo "gofmt needed:"; gofmt -l .; exit 1; }
	go vet ./...
	go run honnef.co/go/tools/cmd/staticcheck@v0.8.2 ./...

vuln:
	go run golang.org/x/vuln/cmd/govulncheck@v1.9.0 ./...

web-install:
	cd web && npm install

web-build:
	cd web && npm run build

build-all: web-build build
