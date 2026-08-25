APP_ID := dev.fastview.FastView

.PHONY: all fmt vet test build-linux build-windows clean
all: vet test build-linux

fmt:
	gofmt -l -w .

vet:
	go vet ./cmd/... ./internal/app/...

test:
	go test ./internal/app/...

build-linux:
	go build -trimpath -ldflags "-X 'gioui.org/app.ID=$(APP_ID)'" -o bin/fastview ./cmd/fastview

# Windows binaries are fully static (pure-Go deps, D3D11 backend via syscalls).
build-windows:
	GOOS=windows GOARCH=amd64 CGO_ENABLED=0 \
	go build -trimpath -ldflags "-H windowsgui -X 'gioui.org/app.ID=$(APP_ID)'" \
	-o bin/FastView.exe ./cmd/fastview

clean:
	rm -rf bin
