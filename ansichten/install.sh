#!/usr/bin/env bash
# Installs opencode-ansichten from this folder (release zip or checkout) as a plugin folder under
# ~/.config/opencode/plugins/. opencode loads a folder there on its own; `opencode plugin add`
# takes no local path. The skill brain-ansichten is copied by the plugin at the next start.
set -euo pipefail
DIR="$(cd "$(dirname "$0")" && pwd)"
CONFIG="${XDG_CONFIG_HOME:-$HOME/.config}/opencode"
TARGET="$CONFIG/plugins/opencode-ansichten"

if [ "$DIR" != "$TARGET" ]; then
  mkdir -p "$CONFIG/plugins"
  rm -rf "$TARGET"
  mkdir "$TARGET"
  cp -R "$DIR/server.js" "$DIR/package.json" "$DIR/README.md" "$DIR/skills" "$DIR/install.sh" "$DIR/install.ps1" "$TARGET/"
  echo "Plugin kopiert nach $TARGET"
fi

PY=""
for candidate in "$CONFIG/python-env/venv/bin/python" python3 python; do
  if command -v "$candidate" >/dev/null 2>&1 && "$candidate" -c 'import sys; raise SystemExit(0 if sys.version_info >= (3, 10) else 1)' 2>/dev/null; then
    PY="$candidate"; break
  fi
done
if [ -z "$PY" ]; then
  echo "Python 3.10+ fehlt. Danach opencode neu starten; den Skill richtet das Plugin selbst ein."
else
  echo "Python: $PY"
fi

echo "Fertig. opencode neu starten (CLI: opencode service restart; Desktop: Fenster neu laden)."
echo "Prüfen:  ${PY:-python3} $CONFIG/skills/brain-ansichten/scripts/ansichten.py schema"
