# Was beim Löschen eines Chats sonst noch weggeht

- **Befehlsausgaben** (ab setup 0.42.5, `setup/chat_ausgaben.go`): opencode schreibt je Befehl eine Datei `shell/<…>/sh_….out` und lässt sie liegen.
  Sie gehen mit dem Chat, alles nicht mehr Beschriebene nach 7 Tagen.
- **Datenbank** (ab setup 0.42.6, `setup/chat_db.go`): opencode löscht die Zeilen, ihr Text blieb in freien Seiten von `opencode.db` und im
  Schreibprotokoll (gemessen: 354 Stellen eines erfundenen Textes). `VACUUM` und `wal_checkpoint(TRUNCATE)` mit dem Python des Geräts entfernen
  sie, auch bei laufendem Dienst. Einmal nach dem ersten Start, dann nach Löschungen (stündlicher Versuch, solange etwas offen ist), gleich nach einer
  Datenschutz-Löschung. Nie, während ein Chat arbeitet; nur mit genug freiem Platz (doppelte Größe + 200 MB).
- **Nicht erfasst:** Sicherungen des Geräts (Time Machine u. a.), die Protokolldatei `opencode.log` (enthält Befehlszeilen von `opencode run`, nicht
  die Chats aus Brain Agent).
