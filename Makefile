.PHONY: all fmt vet test build build-windows build-darwin dev run run-windows install clean

VERSION ?= 0.5.0
LDFLAGS := -s -w -X main.version=$(VERSION)

all: vet test build

fmt:
	gofmt -l -w .

vet:
	go vet ./...

test:
	go test ./...

build:
	mkdir -p bin
	CGO_ENABLED=0 go build -ldflags "$(LDFLAGS)" -o bin/fastview .

build-windows:
	mkdir -p bin
	GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -ldflags "$(LDFLAGS)" -o bin/fastview.exe .

build-darwin:
	mkdir -p bin
	GOOS=darwin GOARCH=arm64 CGO_ENABLED=0 go build -ldflags "$(LDFLAGS)" -o bin/fastview-darwin-arm64 .

dev:
	go run . --foreground

run: build
	./bin/fastview --foreground

run-windows: build-windows

install:
	./scripts/install.sh

clean:
	rm -rf bin
