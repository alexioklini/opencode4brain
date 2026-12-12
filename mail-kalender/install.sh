#!/usr/bin/env bash
# Installs opencode-mail-kalender from this folder (release zip or checkout) as a plugin folder under
# ~/.config/opencode/plugins/. opencode loads a folder there on its own; `opencode plugin add`
# takes no local path. Skill and program are put in place by the plugin at the next start.
set -euo pipefail
DIR="$(cd "$(dirname "$0")" && pwd)"
CONFIG="${XDG_CONFIG_HOME:-$HOME/.config}/opencode"
TARGET="$CONFIG/plugins/opencode-mail-kalender"

if [ "$DIR" != "$TARGET" ]; then
  mkdir -p "$CONFIG/plugins"
  rm -rf "$TARGET"
  mkdir "$TARGET"
  cp -R "$DIR/server.js" "$DIR/programm.js" "$DIR/packages.json" "$DIR/package.json" "$DIR/README.md" "$DIR/skills" \
    "$DIR/install.sh" "$DIR/install.ps1" "$TARGET/"
  echo "Plugin kopiert nach $TARGET"
fi

echo "Fertig. opencode neu starten (CLI: opencode service restart; Desktop: Fenster neu laden)."
echo "Prüfen:  $CONFIG/mail-kalender/bin/brain-mail pruefen"
