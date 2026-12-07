#!/bin/sh
# Sets opencode up on a Mac (asks for addresses and keys, installs CLI and desktop app):
#   curl -fsSL https://raw.githubusercontent.com/alexioklini/opencode4brain/main/setup/install.sh | sh
# Arguments go on to "brain-setup install", for example a local update server and the channel:
#   curl -fsSL …/install.sh | sh -s -- --source http://updates.example/brain --channel beta
# BRAIN_SETUP_FROM names another place to load the program from (a local update server's files/ folder).
set -eu

VERSION=0.19.0
SHA_ARM64=1dddab5138f913210ab480fbad05709f9fdb550b59656f5d5a18822470c6c5a9
SHA_X64=726cb8811762699e597adb60256a90a7bc7b6e97e50b982f3a64c3dec3f8554b

case "$(uname -s)-$(uname -m)" in
  Darwin-arm64) platform=darwin-arm64; sum=$SHA_ARM64 ;;
  Darwin-x86_64) platform=darwin-x64; sum=$SHA_X64 ;;
  *) echo "brain-setup gibt es für macOS und Windows, nicht für $(uname -s) $(uname -m)." >&2; exit 1 ;;
esac

if [ -n "${BRAIN_SETUP_FROM:-}" ]; then
  url="${BRAIN_SETUP_FROM%/}/brain-setup-$VERSION-$platform"
else
  url="https://github.com/alexioklini/opencode4brain/releases/download/setup-v$VERSION/brain-setup-$platform"
fi

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
echo "lade brain-setup $VERSION ($platform) …"
curl -fsSL -o "$tmp/brain-setup" "$url"
if [ "$(shasum -a 256 "$tmp/brain-setup" | cut -d' ' -f1)" != "$sum" ]; then
  echo "Die geladene Datei stimmt nicht mit der Prüfsumme überein – abgebrochen." >&2
  exit 1
fi
chmod 755 "$tmp/brain-setup"
# The script itself may come through a pipe: the questions are asked at the terminal.
if [ -r /dev/tty ]; then
  "$tmp/brain-setup" install "$@" </dev/tty
else
  "$tmp/brain-setup" install "$@"
fi
