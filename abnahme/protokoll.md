# Abnahme-Protokoll

Eine Zeile je Lauf eines Bereichs auf einer Test-VM (neueste unten). „Ergebnis“ ist „n/m ok“ aus
`abnahme.py` (bestanden nur bei n = m); „Beta“ ist der Stand von `setup/channels/beta.json`, der
geprüft wurde. `node setup/build.mjs --promote stable` gibt einen Stand erst frei, wenn für genau
diesen Stand jeder betroffene Bereich auf `mac-test` und `win-test` bestanden ist
(`abnahme/gate.mjs`). Mit `--ohne-abnahme "<Begründung>"` schreibt es die Begründung hier hinein.

| Datum | Beta | VM | Bereich | Ergebnis | InfraScout-Sitzung | Hinweis |
|---|---|---|---|---|---|---|
