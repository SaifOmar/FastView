APP_ID := dev.fastview.FastView
VERSION ?= 0.1.0

.PHONY: all fmt vet test build-linux build-windows icon icon-windows install-desktop clean
all: vet test build-linux

fmt:
	gofmt -l -w .

vet:
	go vet ./cmd/... ./internal/app/...

test:
	go test ./internal/app/...

build-linux:
	go build -trimpath \
	-ldflags "-X 'gioui.org/app.ID=$(APP_ID)' -X 'main.version=$(VERSION)'" \
	-o bin/fastview ./cmd/fastview

# Windows binaries are fully static (pure-Go deps, D3D11 backend via syscalls).
build-windows: icon-windows
	GOOS=windows GOARCH=amd64 CGO_ENABLED=0 \
	go build -trimpath \
	-ldflags "-H windowsgui -X 'gioui.org/app.ID=$(APP_ID)' -X 'main.version=$(VERSION)'" \
	-o bin/FastView.exe ./cmd/fastview

# Gio has no window-icon API: on Windows the icon is read from the executable's
# resource table (app/os_windows.go:139 looks for IDI_APPLICATION then ID 1), so
# the icon has to be compiled into a .syso and linked in. The GOOS_GOARCH
# filename suffix keeps the COFF object out of native Linux builds
# (go/build/build.go:1467 runs the OS/arch filter over .syso too).
#
# Two steps, because llvm-rc emits a Windows .res resource file, not a COFF
# object: llvm-cvtres wraps it as one. Both ship with LLVM; no MinGW needed.
# The output is committed, so a plain `go build` also picks the icon up.
icon-windows: cmd/fastview/rsrc_windows_amd64.syso

cmd/fastview/rsrc_windows_amd64.syso: cmd/fastview/fastview.ico cmd/fastview/fastview.rc
	llvm-rc /I cmd/fastview /FO cmd/fastview/fastview.res cmd/fastview/fastview.rc
	llvm-cvtres /MACHINE:X64 /OUT:$@ cmd/fastview/fastview.res
	rm -f cmd/fastview/fastview.res

# Regenerate the icon artwork, then the resources that embed it. Deterministic:
# same source, same bytes.
icon:
	go run ./scripts/gen_icon -ico cmd/fastview/fastview.ico \
		-png dev.fastview.FastView=packaging/icons/dev.fastview.FastView.png
	$(MAKE) icon-windows

# Desktop integration for the current user. Icon= must be a theme name or an
# absolute path, never a bare relative filename.
#
# Note: Gio sets only the XDG toplevel app_id on Wayland and WM_CLASS on X11 —
# it never sets _NET_WM_ICON. Wayland compositors resolve app_id to this file
# cleanly; X11 desktops that prefer _NET_WM_ICON may still show no icon, which
# is a Gio limitation rather than a packaging mistake.
install-desktop:
	install -Dm644 packaging/dev.fastview.FastView.desktop \
		$(HOME)/.local/share/applications/dev.fastview.FastView.desktop
	install -Dm644 packaging/icons/dev.fastview.FastView.png \
		$(HOME)/.local/share/icons/hicolor/256x256/apps/dev.fastview.FastView.png

clean:
	rm -rf bin
