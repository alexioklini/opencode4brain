#!/usr/bin/env bash
# Installs opencode-wiki from this folder (release zip or checkout):
# markitdown through uv, then the plugin folder under ~/.config/opencode/plugins/.
# opencode loads a folder there on its own; `opencode plugin add` takes no local path.
set -euo pipefail
DIR="$(cd "$(dirname "$0")" && pwd)"
CONFIG="${XDG_CONFIG_HOME:-$HOME/.config}/opencode"
TARGET="$CONFIG/plugins/opencode-wiki"

if command -v uv >/dev/null 2>&1; then
  uv tool install "markitdown[all]" --with "lxml<6" || echo "markitdown konnte nicht installiert werden; PDF/Office-Import fehlt bis dahin."
else
  echo "uv fehlt: https://docs.astral.sh/uv/getting-started/installation/ (nötig für PDF/Office-Import)"
fi

if [ "$DIR" != "$TARGET" ]; then
  mkdir -p "$CONFIG/plugins"
  rm -rf "$TARGET"
  mkdir "$TARGET"
  cp -R "$DIR/server.js" "$DIR/gui-experimental.cjs" "$DIR/package.json" "$DIR/README.md" \
        "$DIR/skills" "$DIR/commands" "$DIR/install.sh" "$DIR/install.ps1" "$TARGET/"
  echo "Plugin kopiert nach $TARGET"
fi

PY=""
for candidate in python3 python; do
  if command -v "$candidate" >/dev/null 2>&1 && "$candidate" -c 'import sys; raise SystemExit(0 if sys.version_info >= (3, 10) else 1)' 2>/dev/null; then
    PY="$candidate"; break
  fi
done
if [ -z "$PY" ]; then
  echo "Python 3.10+ fehlt. Danach opencode neu starten; Skill und /wiki richtet das Plugin selbst ein."
else
  echo "Python: $PY"
fi

echo "Fertig. opencode neu starten (CLI: opencode service restart; Desktop: Fenster neu laden), dann '+ -> Wiki'."
echo "Persönliches Wiki anlegen:  ${PY:-python3} $CONFIG/skills/llm-wiki/scripts/wiki.py init --global"
