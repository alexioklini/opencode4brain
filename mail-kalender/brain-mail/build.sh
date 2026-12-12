#!/bin/sh
# Builds brain-mail for the devices into dist/: Windows x64 and ARM64 (go-ole is pure Go, no cgo),
# macOS on Apple silicon (ad hoc signed by the Go linker). Release and download: see
# docs/plan-mail-kalender.md, section "Verteilung" – nothing is published from here.
set -e
cd "$(dirname "$0")"
go test ./...
mkdir -p dist
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o dist/brain-mail-windows-amd64.exe .
GOOS=windows GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o dist/brain-mail-windows-arm64.exe .
GOOS=darwin GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o dist/brain-mail-darwin-arm64 .
codesign --force --sign - --identifier dev.opencode4brain.brain-mail dist/brain-mail-darwin-arm64 2>/dev/null || true
(cd dist && shasum -a 256 brain-mail-* > SHA256SUMS)
ls -l dist
