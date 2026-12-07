.PHONY: all fmt vet test build build-windows dev run run-windows install clean

all: vet test build

fmt:
	gofmt -l -w .

vet:
	go vet ./...

test:
	go test ./...

build:
	mkdir -p bin
	CGO_ENABLED=0 go build -o bin/fastview .

build-windows:
	mkdir -p bin
	GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -o bin/fastview.exe .

dev:
	go run . --foreground

run: build
	./bin/fastview --foreground

install:
	./scripts/install.sh

run-windows: build-windows

clean:
	rm -rf bin
