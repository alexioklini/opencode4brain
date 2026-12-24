#!/bin/sh
# einmal-hoch.sh <mac|win> <rad|bildauf> [Thema]: the counter-check to lesestelle.sh (beside it, whose start and
# whose looks it uses): ONE movement up in a running answer, no other input before or after it, ten looks. A chat
# that comes back does so by itself (Beta 299: one of three on each VM, on win-test after four quiet looks).
V=$1; ART=${2:-rad}; TH=${3:-Hafen}; HIER=$(cd "$(dirname "$0")" && pwd); F=/tmp/einmal-hoch-$V.sh
sed -e '/^gut=0/,$d' "$HIER/lesestelle.sh" > "$F"
cat >> "$F" <<'X'
[ $V = mac ] && m=60 || m=8
if [ $ART = rad ]; then $O vm scroll $VM $MX $MY --dy -$m >/dev/null 2>>$ERR
else $O vm click $VM $MX $MY >/dev/null 2>>$ERR; $O vm key $VM pageup >/dev/null 2>>$ERR; fi
S=""; ok=1; e=99999; for i in 1 2 3 4 5 6 7 8 9 10; do B=$(blick); S="$S | $B"; f=${B%-*}; [ "$f" = "?" ] && continue; [ $((f-e)) -gt 1 ] && ok=0; [ $f -lt $e ] && e=$f; done
laeuft && R="Antwort läuft noch" || R="Antwort inzwischen fertig"
[ $ok = 1 ] && echo "$ART:$S  hält ($R)" || { echo "$ART:$S  ZURÜCKGEWORFEN ($R)"; exit 1; }
X
sh "$F" "$V" "$ART" "$TH"
