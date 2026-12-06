#!/usr/bin/env bash
# Installs opencode-konnektoren from this folder (release zip or checkout) as a plugin folder under
# ~/.config/opencode/plugins/. opencode loads a folder there on its own; `opencode plugin add`
# takes no local path.
set -euo pipefail
DIR="$(cd "$(dirname "$0")" && pwd)"
CONFIG="${XDG_CONFIG_HOME:-$HOME/.config}/opencode"
TARGET="$CONFIG/plugins/opencode-konnektoren"

if [ "$DIR" != "$TARGET" ]; then
  mkdir -p "$CONFIG/plugins"
  rm -rf "$TARGET"
  mkdir "$TARGET"
  cp -R "$DIR/server.js" "$DIR/tui.js" "$DIR/gui-experimental.cjs" "$DIR/package.json" "$DIR/README.md" "$DIR/install.sh" "$DIR/install.ps1" "$TARGET/"
  echo "Plugin kopiert nach $TARGET"
fi

echo "Fertig. opencode neu starten (CLI: opencode service restart; Desktop: Fenster neu laden)."
echo "Danach im Chat: /skills und /konnektoren"
