# Abnahme-Protokoll

Eine Zeile je Lauf eines Bereichs auf einer Test-VM (neueste unten). „Ergebnis“ ist „n/m ok“ aus
`abnahme.py` (bestanden nur bei n = m); „Beta“ ist der Stand von `setup/channels/beta.json`, der
geprüft wurde. `node setup/build.mjs --promote stable` gibt einen Stand erst frei, wenn für genau
diesen Stand jeder betroffene Bereich auf `mac-test` und `win-test` bestanden ist
(`abnahme/gate.mjs`). Mit `--ohne-abnahme "<Begründung>"` schreibt es die Begründung hier hinein.

| Datum | Beta | VM | Bereich | Ergebnis | InfraScout-Sitzung | Hinweis |
|---|---|---|---|---|---|---|
| 2026-12-08 | 69 | mac-test | uebersetzungen | nicht bestanden | 419a54ca-b795-4dfc-9274-dc90d752caf5 | Fälle 1–53; Apple-Dokumente (Spracherkennung „cs“ → 500), Cloud-Fenster ohne PII-Prüfung, Audio ohne Sprachmodell, Treiberlücken (Cloud-Bestätigung, Modellwahl, Aufräumen) |
| 2026-12-08 | 69 | win-test | uebersetzungen | nicht bestanden | 9697748a-c171-43e2-87e2-18414243cf25 | Fälle 1–53; Apple-Dokumente (500), Router-Sperre nach Inhaltsfehler, Werte unmaskiert in der Cloud, PII-Dialog bleibt offen, Treiberlücken |
