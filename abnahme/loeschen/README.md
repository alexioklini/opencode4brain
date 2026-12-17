# Abnahme `loeschen` – was von Hand geprüft wird

Die automatischen Fälle stehen in `faelle.json` und `abnahme/README.md` (Abschnitt »Bereich
`loeschen`«). Drei Teile des Löschplans prüft der Hauptagent von Hand, weil sie die Router-Seite,
den Auftragskanal und beide VMs zugleich brauchen:

| Teil | Wie | Erwartet |
|---|---|---|
| Datenschutz-Suche | Router (M4): `dsgvo.create` mit einer erfundenen Person, nur die Geräte mac-test (14426) und win-test (14539); auf jeder VM vorher ein Chat, ein Ergebnis und ein Papierkorb-Eintrag mit ihr | je Gerät alle Fundstellen (Chat, Ergebnis, Papierkorb, Wissen als »nicht löschbar«), im Router nur Fundstellen bzw. abgedeckte Ausschnitte, keine Suchbegriffe in Logs und Dateien |
| Datenschutz-Löschung | `delete_funde({'alle': True})`, danach `report` | »gelöscht und geprüft« je Fund; eine eigene Notiz außerhalb der Brain-Ablagen bleibt; ein laufender Chat wartet |
| Abschluss | `close` | Fundliste `~/.brain-setup/dsgvo/<anfrage>.json` weg, Begriffe aus der Router-DB weg, eine Zeile im Log |
| Person löschen | Router-Seite »Nutzer« mit Häkchen »auch auf den Geräten« für eine Wegwerf-Person `abnahme-loesch-<vm>` | PII-Dienst meldet »gelöscht«; das Gerät beantwortet `nutzer-loeschen`: keine Chats, kein Papierkorb, kein `nutzer.key` mehr |

Nie mit den Testnutzern `abnahme-mac` / `abnahme-win` selbst: »Person löschen« nimmt dem Gerät den
Schlüssel. Stand 17.12.2026: Suche, Löschung und Abschluss auf beiden VMs bestanden; »Person löschen«
auf einem echten Gerät noch offen.
