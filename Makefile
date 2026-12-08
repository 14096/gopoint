.DEFAULT_GOAL := build

.PHONY: doc doc-local build fmt fmt-check vet test race cover tidy check clean

DOC_URL := https://pkg.go.dev/github.com/14096/gopoint
PKG ?= ./httpx

# Open the published API reference.
doc:
	@open $(DOC_URL) 2>/dev/null || xdg-open $(DOC_URL) 2>/dev/null || echo $(DOC_URL)

# Print the API reference of a local package: make doc-local PKG=./graph/sites
doc-local:
	go doc -all $(PKG)

build:
	go build ./...

fmt:
	gofmt -w .

fmt-check:
	@test -z "$$(gofmt -l .)" || (gofmt -l . && echo "run 'make fmt'" && exit 1)

vet:
	go vet ./...

test:
	go test ./...

race:
	go test -race ./...

cover:
	go test -coverprofile=coverage.out ./...
	go tool cover -func=coverage.out | tail -n 1

tidy:
	go mod tidy

check: fmt-check vet race

clean:
	rm -f coverage.out
