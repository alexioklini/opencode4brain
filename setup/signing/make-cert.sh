#!/bin/bash
# Once per build machine: our own code-signing certificate for Brain Setup on macOS.
#
# macOS keeps the Calendar and Full Disk Access permissions of an app by its designated
# requirement. With an ad hoc signature that is the hash of the program, so every update asked
# again. Signed with this certificate, the requirement is the identifier plus the certificate,
# and it stays the same from version to version.
#
# Makes in ~/.config/opencode4brain/signing (folder 0700, files 0600):
#   brain-setup.keychain-db    keychain with key and certificate (build.mjs signs from it)
#   keychain-password          its password, generated here
#   brain-setup.p12            backup of key + certificate, encrypted with p12-password
#   p12-password               its password, generated here
# and in the repo (public only): setup/signing/brain-setup.cer and brain-setup.sha1.
#
# The private key is never written unencrypted outside a temporary 0700 folder that is removed
# at the end, and it is never printed. Run it again only to restore from the .p12 (--restore) –
# a new certificate means every Mac asks once more.
set -euo pipefail

name="opencode4brain Brain Setup"
dir="$HOME/.config/opencode4brain/signing"
repo="$(cd "$(dirname "$0")" && pwd)"
kc="$dir/brain-setup.keychain-db"
openssl=/usr/bin/openssl  # LibreSSL from macOS: its .p12 imports into a keychain as it is
umask 077
mkdir -p "$dir"
chmod 700 "$dir"

newpass() { head -c 24 /dev/urandom | base64 | tr -d '/+=' ; }

if [ "${1:-}" != "--restore" ]; then
  if [ -e "$dir/brain-setup.p12" ] || [ -e "$kc" ]; then
    echo "Es gibt schon ein Zertifikat in $dir – nichts geändert (Wiederherstellen: $0 --restore)." >&2
    exit 1
  fi
  tmp="$(mktemp -d)"
  trap 'rm -rf "$tmp"' EXIT
  cat > "$tmp/req.cnf" <<EOF
[req]
distinguished_name = dn
prompt = no
x509_extensions = ext
[dn]
CN = $name
O = opencode4brain
[ext]
basicConstraints = critical, CA:FALSE
keyUsage = critical, digitalSignature
extendedKeyUsage = critical, codeSigning
subjectKeyIdentifier = hash
EOF
  "$openssl" req -x509 -newkey rsa:3072 -sha256 -days 3650 -nodes \
    -config "$tmp/req.cnf" -keyout "$tmp/key.pem" -out "$tmp/cert.pem" 2>/dev/null
  newpass > "$dir/p12-password"
  "$openssl" pkcs12 -export -inkey "$tmp/key.pem" -in "$tmp/cert.pem" -name "$name" \
    -passout file:"$dir/p12-password" -out "$dir/brain-setup.p12"
  rm -f "$tmp/key.pem"
  "$openssl" x509 -in "$tmp/cert.pem" -outform der -out "$repo/brain-setup.cer"
fi

[ -e "$dir/brain-setup.p12" ] || { echo "$dir/brain-setup.p12 fehlt" >&2; exit 1; }
rm -f "$kc"
newpass > "$dir/keychain-password"
kcpass="$(cat "$dir/keychain-password")"
security create-keychain -p "$kcpass" "$kc"
security set-keychain-settings "$kc"   # no automatic locking
security unlock-keychain -p "$kcpass" "$kc"
security import "$dir/brain-setup.p12" -k "$kc" -f pkcs12 -P "$(cat "$dir/p12-password")" \
  -T /usr/bin/codesign >/dev/null
# codesign may use the key without a dialog.
security set-key-partition-list -S apple-tool:,apple:,codesign: -s -k "$kcpass" "$kc" >/dev/null
chmod 600 "$dir"/*

if [ "${1:-}" = "--restore" ] && [ ! -e "$repo/brain-setup.cer" ]; then
  security find-certificate -c "$name" -p "$kc" | "$openssl" x509 -outform der -out "$repo/brain-setup.cer"
fi
sha1="$("$openssl" x509 -inform der -in "$repo/brain-setup.cer" -noout -fingerprint -sha1 | sed 's/.*=//; s/://g')"
echo "$sha1" > "$repo/brain-setup.sha1"
chmod 644 "$repo/brain-setup.cer" "$repo/brain-setup.sha1"
echo "Zertifikat »${name}«, SHA-1 $sha1"
echo "Schlüsselbund: $kc"
