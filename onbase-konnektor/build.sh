#!/bin/sh
# Builds onbase-konnektor.exe for the bank's Windows server (x64; the ODBC package has no arm64 – Windows on ARM runs it emulated) into dist/.
set -e
cd "$(dirname "$0")"
# the bank's knowledge (not in the public repository): from $ONBASE_WISSEN into wissen/
w="${ONBASE_WISSEN:-$HOME/Documents/dev/onbase-wissen-privat}"
for f in bank.md instructions.txt; do
  if [ -f "$w/$f" ]; then cp "$w/$f" "wissen/$f"; else echo "Hinweis: $w/$f fehlt – der Konnektor läuft ohne dieses Wissen." >&2; fi
done
go test ./...
mkdir -p dist
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o "dist/onbase-konnektor.exe" .
cp konnektor.example.json dist/
(cd dist && shasum -a 256 *.exe > SHA256SUMS)
# The same files once more as a ZIP: some networks (the bank's) refuse to download a bare .exe.
v=$(cat VERSION)
z="onbase-konnektor-$v-windows-x64"
rm -rf "dist/$z" "dist/$z.zip"
mkdir "dist/$z"
cp dist/onbase-konnektor.exe dist/konnektor.example.json dist/SHA256SUMS "dist/$z/"
# the bank's settings (no password in them), beside the knowledge: only into the ZIP
if [ -f "$w/konnektor.wpb.json" ]; then cp "$w/konnektor.wpb.json" "dist/$z/konnektor.json"; fi
(cd dist && zip -qrX "$z.zip" "$z" && rm -rf "$z" && shasum -a 256 "$z.zip" >> SHA256SUMS)
ls -l dist
