#!/bin/sh
# Builds tambas-konnektor.exe for the bank's Windows server (x64; the ODBC package has no arm64 – Windows on ARM runs it emulated) into dist/.
set -e
cd "$(dirname "$0")"
go test ./...
mkdir -p dist
for arch in amd64; do
  GOOS=windows GOARCH=$arch CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o "dist/tambas-konnektor.exe" .
done
cp konnektor.example.json dist/
(cd dist && shasum -a 256 *.exe > SHA256SUMS)
ls -l dist
