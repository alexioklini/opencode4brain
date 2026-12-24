# Was beim Löschen eines Chats sonst noch weggeht

- **Befehlsausgaben** (`setup/chat_ausgaben.go`, wirksam ab setup 0.42.6): opencode schreibt je Befehl eine Datei `shell/<…>/sh_….out` und lässt sie
  liegen. Nur Hintergrundbefehle nennen sie im Chat; die übrigen werden über die Zeit zugeordnet, in der der Befehl lief (am echten Dienst geprüft: 6 von
  6). In 0.42.5 griff nur das Aufräumen nach Tagen. Alles, was 48 Stunden nicht mehr beschrieben wurde, geht ohnehin.
- **Datenbank** (ab setup 0.42.6, `setup/chat_db.go`): opencode löscht die Zeilen, ihr Text blieb in freien Seiten von `opencode.db` und im
  Schreibprotokoll (gemessen: 354 Stellen eines erfundenen Textes). `VACUUM` und `wal_checkpoint(TRUNCATE)` mit dem Python des Geräts entfernen
  sie, auch bei laufendem Dienst. Einmal nach dem ersten Start, dann nach Löschungen (stündlicher Versuch, solange etwas offen ist), gleich nach einer
  Datenschutz-Löschung. Nie, während ein Chat arbeitet; nur mit genug freiem Platz (doppelte Größe + 200 MB).
- **Nicht erfasst:** Sicherungen des Geräts (Time Machine u. a.), die Protokolldatei `opencode.log` (enthält Befehlszeilen von `opencode run`, nicht
  die Chats aus Brain Agent).

**Temp-Ordner (ab 0.42.7):** siehe `docs/setup.md`, »Temporäre Dateien«. Bis dahin blieben die Ordner der Unter-Agenten und lose Dateien liegen (win-test: 144 Ordner).
