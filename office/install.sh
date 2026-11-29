#!/usr/bin/env bash
# Sets up the Python environment of the office-files skill by hand (macOS arm64), from the two
# packages of a release, without the plugin fetching anything:
#
#   office-install.sh [folder]     folder holds office-python-<v>-macos_arm64.zip and
#                                  office-libs-<v>-macos_arm64.zip (default: the folder of this script)
#
# Result: ~/.config/opencode/python-env with python/ (a standalone Python), venv/ (the libraries)
# and versions.json. The plugin finds it there and fetches nothing that is already set up.
set -euo pipefail
FROM="$(cd "${1:-$(dirname "$0")}" && pwd)"
ENV_DIR="${OPENCODE_PYTHON_ENV:-${XDG_CONFIG_HOME:-$HOME/.config}/opencode/python-env}"
PLATFORM="macos_arm64"

if [ "$(uname -s)" != "Darwin" ] || [ "$(uname -m)" != "arm64" ]; then
  echo "Dieses Skript ist für macOS auf Apple Silicon. Windows: office-install.ps1" >&2; exit 1
fi

newest() { ls "$FROM"/office-"$1"-*-"$PLATFORM".zip 2>/dev/null | sort -t- -k3 -V | tail -1; }
PYTHON_ZIP="$(newest python)"; LIBS_ZIP="$(newest libs)"
if [ -z "$PYTHON_ZIP" ] || [ -z "$LIBS_ZIP" ]; then
  echo "In $FROM fehlen office-python-<Version>-$PLATFORM.zip und office-libs-<Version>-$PLATFORM.zip." >&2; exit 1
fi
version() { basename "$1" | sed -E "s/^office-(python|libs)-(.*)-$PLATFORM\.zip$/\2/"; }

if [ -f "$FROM/SHA256SUMS" ]; then
  for file in "$PYTHON_ZIP" "$LIBS_ZIP"; do
    want="$(awk -v name="$(basename "$file")" '$2 == name { print $1 }' "$FROM/SHA256SUMS")"
    have="$(shasum -a 256 "$file" | awk '{ print $1 }')"
    if [ -z "$want" ] || [ "$want" != "$have" ]; then echo "Prüfsumme stimmt nicht: $(basename "$file")" >&2; exit 1; fi
  done
  echo "Prüfsummen stimmen."
else
  echo "Keine SHA256SUMS neben den Paketen: Prüfsummen nicht geprüft."
fi

mkdir -p "$ENV_DIR"
rm -rf "$ENV_DIR/python" "$ENV_DIR/venv" "$ENV_DIR/libs.new" "$ENV_DIR/versions.json"
mkdir "$ENV_DIR/python" "$ENV_DIR/libs.new"
echo "Python $(version "$PYTHON_ZIP") …"
tar -xf "$PYTHON_ZIP" -C "$ENV_DIR/python"
# A package from the browser carries the quarantine mark; what was unpacked from it must run.
xattr -dr com.apple.quarantine "$ENV_DIR/python" 2>/dev/null || true
echo "Bibliotheken $(version "$LIBS_ZIP") …"
tar -xf "$LIBS_ZIP" -C "$ENV_DIR/libs.new"
"$ENV_DIR/python/bin/python3" -m venv "$ENV_DIR/venv"
"$ENV_DIR/venv/bin/python" -m pip install --quiet --disable-pip-version-check --no-index \
  --find-links "$ENV_DIR/libs.new/wheels" -r "$ENV_DIR/libs.new/requirements.txt"
xattr -dr com.apple.quarantine "$ENV_DIR/venv" 2>/dev/null || true
"$ENV_DIR/venv/bin/python" -c "import markitdown, docx, openpyxl, xlsxwriter, pptx, pypdf, pdfplumber, reportlab, extract_msg, striprtf"
rm -rf "$ENV_DIR/libs.new"
printf '{"python": "%s", "libs": "%s"}\n' "$(version "$PYTHON_ZIP")" "$(version "$LIBS_ZIP")" > "$ENV_DIR/versions.json"
rm -f "$ENV_DIR/status.json"
echo "Fertig: $ENV_DIR/venv/bin/python"
