BINARY   := gmail-mark-read
CMD      := ./cmd/mark-read
VERSION  := 2.0.0
LDFLAGS  := -ldflags "-s -w -X main.version=$(VERSION)"

.PHONY: build run test lint vet clean tidy release help

## build: Compile the binary
build:
	go build $(LDFLAGS) -o $(BINARY) $(CMD)

## run: Run with example config (dry-run mode)
run: build
	./$(BINARY) --config config.yaml --dry-run --verbose

## test: Run unit tests
test:
	go test ./... -race -count=1

## vet: Run go vet
vet:
	go vet ./...

## lint: Run staticcheck (install: go install honnef.co/go/tools/cmd/staticcheck@latest)
lint:
	staticcheck ./...

## tidy: Tidy go.mod and go.sum
tidy:
	go mod tidy

## release: Build release binaries for Linux, macOS, Windows
release: tidy
	GOOS=linux   GOARCH=amd64  go build $(LDFLAGS) -o dist/$(BINARY)-linux-amd64   $(CMD)
	GOOS=linux   GOARCH=arm64  go build $(LDFLAGS) -o dist/$(BINARY)-linux-arm64   $(CMD)
	GOOS=darwin  GOARCH=amd64  go build $(LDFLAGS) -o dist/$(BINARY)-darwin-amd64  $(CMD)
	GOOS=darwin  GOARCH=arm64  go build $(LDFLAGS) -o dist/$(BINARY)-darwin-arm64  $(CMD)
	GOOS=windows GOARCH=amd64  go build $(LDFLAGS) -o dist/$(BINARY)-windows-amd64.exe $(CMD)

## clean: Remove build artifacts
clean:
	rm -f $(BINARY)
	rm -rf dist/

## help: Show this help
help:
	@grep -E '^## ' Makefile | sed 's/## /  /'
