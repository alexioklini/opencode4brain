---
description: Kritische PII-Prüfung dieses Chats – nicht Gedecktes, nicht Rückübersetztes, verwirrtes Modell, Schleifen – mit Bericht
---
Prüfe diesen Chat kritisch auf PII-Probleme. Lade dazu den Skill `pii-check` und folge ihm genau:

1. Führe das Belegskript aus: `python3 ~/.config/opencode/skills/pii-check/scripts/pii_check.py $ARGUMENTS`
   (Windows: `python` oder `py -3`). Ohne Angabe prüft es diesen Chat; `--session <id>` prüft einen anderen.
2. Übernimm die automatischen Befunde unverändert als Tatsachen und suche selbst nach allem, was der Skill unter „What to look for“ nennt.
3. Schreibe den Bericht in der Form des Skills, beginne mit dem Urteil, und trage ihn in die Berichtsdatei ein.

Nenne Deckwerte nur mit ihrer Nummer (E1, E2 …). Ändere nichts außer der Berichtsdatei.
