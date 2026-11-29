#!/usr/bin/env bash
# Installs or updates the PII vault on this Mac and starts it with launchd.
#   ./install.sh [--host 0.0.0.0] [--port 8765] [--purge-days 30] [--python python3.12]
# Run it from the folder that holds pii_vault/. Safe to run again: it keeps data and token.
set -euo pipefail
HOST=0.0.0.0; PORT=8765; DAYS=30; PYTHON=python3.12
while [ $# -gt 0 ]; do
  case "$1" in
    --host) HOST="$2"; shift 2;; --port) PORT="$2"; shift 2;;
    --purge-days) DAYS="$2"; shift 2;; --python) PYTHON="$2"; shift 2;;
    *) echo "unknown option: $1" >&2; exit 2;;
  esac
done
DIR="$(cd "$(dirname "$0")" && pwd)"
DATA="$HOME/.pii-vault"
mkdir -p "$DATA" && chmod 700 "$DATA"

[ -x "$DIR/.venv/bin/python" ] || "$PYTHON" -m venv "$DIR/.venv"
"$DIR/.venv/bin/python" -m pip install --quiet --upgrade pip
"$DIR/.venv/bin/python" -m pip install --quiet -r "$DIR/requirements.txt"
for MODEL in de_core_news_md en_core_web_md; do
  "$DIR/.venv/bin/python" -c "import $MODEL" 2>/dev/null || "$DIR/.venv/bin/python" -m spacy download "$MODEL" --quiet
done

AGENTS="$HOME/Library/LaunchAgents"
mkdir -p "$AGENTS"
for NAME in dev.piivault.server dev.piivault.purge; do
  sed -e "s|__DIR__|$DIR|g" -e "s|__HOME__|$HOME|g" -e "s|__HOST__|$HOST|g" -e "s|__PORT__|$PORT|g" -e "s|__DAYS__|$DAYS|g" \
    "$DIR/launchd/$NAME.plist" > "$AGENTS/$NAME.plist"
  launchctl bootout "gui/$(id -u)/$NAME" 2>/dev/null || true
  launchctl bootstrap "gui/$(id -u)" "$AGENTS/$NAME.plist"
done

for _ in $(seq 1 120); do
  if curl -fsS "http://127.0.0.1:$PORT/health" >/dev/null 2>&1; then
    echo "PII vault runs on $HOST:$PORT"; exit 0
  fi
  sleep 1
done
echo "The service did not answer; see $DATA/server.error.log" >&2
exit 1
