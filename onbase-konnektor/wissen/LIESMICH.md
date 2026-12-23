# Wissen des OnBase-Konnektors über die Bank

Was die Bank in OnBase hat – ihre Dokumenttypen, Stichwörter (welches die Kundennummer trägt),
Workflows und Warteschlangen mit ihrer fachlichen Bedeutung – ist internes Wissen der Bank und liegt
**nicht** in diesem öffentlichen Repository. `build.sh` kopiert vor dem Bauen `bank.md` (wird an den
Leitfaden `onbase_guide` angehängt) und optional `instructions.txt` (Server-Anweisung, ersetzt die
eingebaute) aus `$ONBASE_WISSEN` (Vorgabe `~/Documents/dev/onbase-wissen-privat`) hierher. Ohne sie
läuft der Konnektor mit dem allgemeinen Leitfaden (`../guide.md`) und den Werkzeugen zum Erkunden.
