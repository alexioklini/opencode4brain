#!/bin/sh
# Builds tambas-konnektor.exe for the bank's Windows server (x64; the ODBC package has no arm64 – Windows on ARM runs it emulated) into dist/.
set -e
cd "$(dirname "$0")"
# the bank's knowledge (not in the public repository): from $TAMBAS_WISSEN into wissen/
w="${TAMBAS_WISSEN:-$HOME/Documents/dev/tambas-wissen-privat}"
for f in guide.md sections.md instructions.txt; do
  if [ -f "$w/$f" ]; then cp "$w/$f" "wissen/$f"; else echo "Hinweis: $w/$f fehlt – der Konnektor läuft ohne dieses Wissen." >&2; fi
done
go test ./...
mkdir -p dist
for arch in amd64; do
  GOOS=windows GOARCH=$arch CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o "dist/tambas-konnektor.exe" .
done
cp konnektor.example.json dist/
(cd dist && shasum -a 256 *.exe > SHA256SUMS)
# The same files once more as a ZIP: some networks (the bank's) refuse to download a bare .exe.
v=$(cat VERSION)
z="tambas-konnektor-$v-windows-x64"
rm -rf "dist/$z" "dist/$z.zip"
mkdir "dist/$z"
cp dist/tambas-konnektor.exe dist/konnektor.example.json dist/SHA256SUMS "dist/$z/"
(cd dist && zip -qrX "$z.zip" "$z" && rm -rf "$z" && shasum -a 256 "$z.zip" >> SHA256SUMS)
ls -l dist
