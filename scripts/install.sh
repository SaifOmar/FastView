#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
BIN_DIR="${XDG_BIN_HOME:-$HOME/.local/bin}"
DATA_DIR="${XDG_DATA_HOME:-$HOME/.local/share}"
APP_DIR="$DATA_DIR/applications"
ICON_DIR="$DATA_DIR/icons/hicolor/256x256/apps"

cd "$ROOT_DIR"

mkdir -p "$BIN_DIR" "$APP_DIR" "$ICON_DIR" bin

CGO_ENABLED=0 go build -o bin/fastview .
install -m 755 bin/fastview "$BIN_DIR/fastview"

if [[ -f build/appicon.png ]]; then
  install -m 644 build/appicon.png "$ICON_DIR/fastview.png"
fi

cat > "$APP_DIR/fastview.desktop" <<EOF
[Desktop Entry]
Type=Application
Name=FastView
Comment=Fast native database viewer for SQLite and PostgreSQL
Exec=$BIN_DIR/fastview --foreground %f
Icon=fastview
Terminal=false
Categories=Development;Database;
MimeType=application/vnd.sqlite3;application/x-sqlite3;
StartupWMClass=fastview
EOF

chmod 644 "$APP_DIR/fastview.desktop"

if command -v update-desktop-database >/dev/null 2>&1; then
  update-desktop-database "$APP_DIR" >/dev/null 2>&1 || true
fi

if command -v gtk-update-icon-cache >/dev/null 2>&1; then
  gtk-update-icon-cache -f -t "$DATA_DIR/icons/hicolor" >/dev/null 2>&1 || true
fi

echo "Installed FastView:"
echo "  Binary:  $BIN_DIR/fastview"
echo "  Desktop: $APP_DIR/fastview.desktop"
echo "  Icon:    $ICON_DIR/fastview.png"
