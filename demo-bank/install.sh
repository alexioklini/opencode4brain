#!/usr/bin/env bash
# Installs or updates the Demo-Bank on this Mac and starts it with launchd.
#   ./install.sh [--host 127.0.0.1] [--port 8770] [--router http://127.0.0.1:8424] [--per-minute 3] [--python python3.12]
# Run it from the folder that holds demo_bank/. Safe to run again: the live data is kept
# (new base data, after an update that changes it, replaces it).
set -euo pipefail
HOST=127.0.0.1; PORT=8770; ROUTER=http://127.0.0.1:8424; RATE=3; PYTHON=python3.12
while [ $# -gt 0 ]; do
  case "$1" in
    --host) HOST="$2"; shift 2;; --port) PORT="$2"; shift 2;;
    --router) ROUTER="$2"; shift 2;; --per-minute) RATE="$2"; shift 2;; --python) PYTHON="$2"; shift 2;;
    *) echo "unknown option: $1" >&2; exit 2;;
  esac
done
DIR="$(cd "$(dirname "$0")" && pwd)"
DATA="$HOME/.demo-bank"
mkdir -p "$DATA" && chmod 700 "$DATA"

[ -x "$DIR/.venv/bin/python" ] || "$PYTHON" -m venv "$DIR/.venv"
"$DIR/.venv/bin/python" -m pip install --quiet --upgrade pip
"$DIR/.venv/bin/python" -m pip install --quiet -r "$DIR/requirements.txt"

AGENTS="$HOME/Library/LaunchAgents"
NAME=dev.demobank.server
mkdir -p "$AGENTS"
sed -e "s|__DIR__|$DIR|g" -e "s|__HOME__|$HOME|g" -e "s|__HOST__|$HOST|g" -e "s|__PORT__|$PORT|g" \
    -e "s|__ROUTER__|$ROUTER|g" -e "s|__RATE__|$RATE|g" "$DIR/launchd/$NAME.plist" > "$AGENTS/$NAME.plist"
launchctl bootout "gui/$(id -u)/$NAME" 2>/dev/null || true
launchctl bootstrap "gui/$(id -u)" "$AGENTS/$NAME.plist"

for _ in $(seq 1 60); do
  if curl -fsS "http://127.0.0.1:$PORT/health" >/dev/null 2>&1; then
    echo "Demo-Bank runs on $HOST:$PORT"; exit 0
  fi
  sleep 1
done
echo "The service did not answer; see $DATA/server.error.log" >&2
exit 1
