#!/bin/sh
# lesestelle.sh <mac|win> <rad|bildauf> [Thema]: does the reader's place stay when he scrolls up while an
# answer is being written (Beta 298: mac-test threw him back to the end in 4 of 5, win-test in none).
#
# Runs on the iMac host of the VM (osmates, no Python, no Git); Brain Agent is open there, the display must be
# awake (caffeinate -d), and no other chat may be at work or wait for an answer. It asks one long question (invented sentences, no tools) in a new chat, waits until the
# thinking is over and the answer itself runs, then five times: up, four looks at the screen, back to the end.
# A look: the number of the first and of the last sentence on the screen. The first look falls into the movement
# up, the numbers may still get smaller. »ZURÜCKGEWORFEN« = a later look begins more than one sentence further
# down than an earlier one, else »hält«. An attempt after the answer has ended says nothing and is marked so. Exit 0: every attempt that counts holds, 1: not, 2: nothing measured.
V=$1; ART=${2:-rad}; TH=${3:-Musik}; VM=$V-test; O=/Applications/OSMates.app/Contents/Helpers/osmates; T=/tmp/lesestelle-$V.txt; ERR=/tmp/lesestelle-$V.err; : > $ERR
case $V in
 mac) MX=1880; MY=760; L=800; OB=205; UN=1290; H=14; RAD="60 20 200 60 60"; KX=1376; KY=1460 ;;   # places in pixels of a screen 3200 wide
 win) MX=1090; MY=400; L=560; OB=115; UN=735; H=8; RAD="8 1 30 8 8"; KX=842; KY=801 ;;           # 1920 wide; a notch moves further than on the Mac
 *) echo "lesestelle.sh <mac|win> <rad|bildauf> [Thema]"; exit 2 ;;
esac
case $ART in rad) MASS=$RAD ;; bildauf) MASS="1 1 3 1 2" ;; *) echo "rad oder bildauf"; exit 2 ;; esac
t0=$(date +%s)
text() { $O vm text $VM > $T 2>>$ERR; }
klick() { Z=$(grep -F -- "$1" $T | $2 -1); [ -z "$Z" ] && { echo "nicht gefunden: $1"; exit 2; }; $O vm click $VM $(echo "$Z" | awk -v h=$H '{split($1,a,","); split($2,b,"x"); print int(a[1]+b[1]/2), int(a[2]+b[2]/2)}') >/dev/null 2>>$ERR; sleep 1; }
blick() { text; awk -v l=$L -v o=$OB -v u=$UN '{split($1,a,","); if (a[1]>l && a[2]>o && a[2]<u && $3 ~ /^[0-9]+\.$/) print a[2], $3+0}' $T | sort -n | awk 'NR==1{e=$2} {z=$2} END{if (NR) print e "-" z; else print "?"}'; }
laeuft() { grep -q "arbeitet" $T; }   # in the list on the left, also when the end is out of sight
text; klick "Neuer Chat" head; sleep 4; text
MODELL=${MODELL:-Canto}   # chosen at the model button under the input (KX,KY); a new chat has the app's default
if [ "$MODELL" != Rhapsody ]; then $O vm click $VM $KX $KY >/dev/null 2>>$ERR; sleep 2; text; klick "$MODELL" tail; sleep 1; text; fi
klick "Beliebige Frage" tail
$O vm type $VM "Schreib direkt in die Antwort, ohne Werkzeuge und ohne Datei, 900 kurze Sätze zum Thema $TH, jeden als eigenen Absatz mit seiner Nummer davor." >/dev/null 2>>$ERR; sleep 0.5; $O vm key $VM return >/dev/null 2>>$ERR
i=0; while [ $i -lt 40 ]; do text; grep -q "Denkt nach" $T && break; i=$((i+1)); done
i=0; while [ $i -lt 240 ]; do text; grep -q "Denkt nach" $T || break; i=$((i+1)); done
da=0; i=0; while [ $i -lt 40 ]; do B=$(blick); [ "$B" != "?" ] && [ "${B#*-}" -ge 22 ] && laeuft && { da=1; break; }; i=$((i+1)); done
[ $da = 1 ] || { echo "die laufende Antwort nicht getroffen (zuletzt $B): noch einmal"; exit 2; }
echo "Antwort läuft bei $B nach $(($(date +%s)-t0)) s"
gut=0; schlecht=0; n=0
for m in $MASS; do n=$((n+1))
 if [ $ART = rad ]; then $O vm scroll $VM $MX $MY --dy -$m >/dev/null 2>>$ERR
 else $O vm click $VM $MX $MY >/dev/null 2>>$ERR; k=0; while [ $k -lt $m ]; do $O vm key $VM pageup >/dev/null 2>>$ERR; k=$((k+1)); done; fi
 A=$(blick); laeuft && vorher=1 || vorher=0; S="$A"; ok=1; e=${A%-*}
 for i in 2 3 4; do B=$(blick); S="$S | $B"; f=${B%-*}; case "$e$f" in *\?*) ok=0 ;; *) [ $((f-e)) -le 1 ] || ok=0; [ $f -lt $e ] && e=$f ;; esac; done
 if [ $vorher = 0 ]; then U="zählt nicht: Antwort schon zu Ende"; elif [ "${S#*\?}" != "$S" ]; then U="zählt nicht: nicht lesbar"; elif [ $ok = 1 ]; then U="hält"; gut=$((gut+1)); else U="ZURÜCKGEWORFEN"; schlecht=$((schlecht+1)); fi
 echo "$n. $ART $m hoch: $S  $U"
 if [ $ART = rad ]; then $O vm scroll $VM $MX $MY --dy 900 >/dev/null 2>>$ERR; else $O vm key $VM end >/dev/null 2>>$ERR; fi; sleep 1
done
echo "ERGEBNIS $VM $ART: hält $gut, zurückgeworfen $schlecht, Lesefehler $(grep -c . $ERR)"
[ $((gut+schlecht)) -gt 0 ] || exit 2; [ $schlecht = 0 ]
