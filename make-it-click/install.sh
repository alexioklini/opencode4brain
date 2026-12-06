#!/usr/bin/env bash
# Installs opencode-make-it-click from this folder (release zip or checkout) as a plugin folder
# under ~/.config/opencode/plugins/. opencode loads a folder there on its own; `opencode plugin add`
# takes no local path. Skill and video environment are set up by the plugin when opencode starts.
set -euo pipefail
DIR="$(cd "$(dirname "$0")" && pwd)"
CONFIG="${XDG_CONFIG_HOME:-$HOME/.config}/opencode"
TARGET="$CONFIG/plugins/opencode-make-it-click"

if [ "$DIR" != "$TARGET" ]; then
  mkdir -p "$CONFIG/plugins"
  rm -rf "$TARGET"
  mkdir -p "$TARGET/video"
  cp -R "$DIR/server.js" "$DIR/package.json" "$DIR/README.md" "$DIR/skills" "$DIR/install.sh" "$DIR/install.ps1" "$TARGET/"
  cp "$DIR/video/packages.json" "$TARGET/video/"
  echo "Plugin kopiert nach $TARGET"
fi

ENV_DIR="${OPENCODE_PYTHON_ENV:-$CONFIG/python-env}"
if [ ! -x "$ENV_DIR/python/bin/python3" ]; then
  echo "Hinweis: Die Python-Umgebung von opencode4brain ($ENV_DIR) fehlt noch."
  echo "Erklärvideos brauchen sie; sie kommt mit dem Plugin opencode4brain (ab 0.8.0)."
fi

echo "Fertig. opencode neu starten (CLI: opencode service restart; Desktop: Fenster neu laden)."
