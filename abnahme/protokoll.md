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
| 2026-12-08 | 71 | mac-test | uebersetzungen | nicht bestanden (38/53 ok, 2 ungültig) | je Fall eine Sitzung, zuletzt 077fb68f-a001-4f1e-a614-88a413602c29 | Canto 4 lässt Laufmarken „[n]…[/n]“ in Word; Apple lässt Word-/Excel-Zellen still unübersetzt; Apple-Excel fachlich falsch; Cloud-PDF: PII-Erkennung nimmt Grußformel/Adresse als einen Wert; Canto-4-Scans mit deutschen Resten; Verbessern ändert den Sinn; Mikrofon-Abfrage schon bei Dateiwahl; ungültig: gui-cloud-klartext (Bankname kein Fund), gui-laeuft (Lauf zu kurz) |
| 2026-12-08 | 71 | win-test | uebersetzungen | nicht bestanden (36/53 ok, 1 ungültig) | je Fall eine Sitzung, zuletzt 05d07ae5-55ee-4d0f-a6ec-fd64ac4f025e | wie mac (Laufmarken, stille Reste, Excel, Cloud-PDF); OCR über den Router liefert falschen Text („on, Date“); Audio-Übersetzung falsch; Tippfehler „Nochmalmals“; Canto 4 „Sie“ statt „du“; ungültig: gui-cloud-klartext |
| 2026-12-09 | 73 | mac-test | uebersetzungen | nicht bestanden (44/53 ok, 1 ungültig) | je Fall eine Sitzung, zuletzt 2f9bef11-2455-4db3-9cb3-a1569ee85b65 | Apple verliert Werte hinter Platzhaltern (ohne-glossar/kyc, Fenster Apple); Canto 4 „Sie“ statt „du“; Excel „Dispositionskredit“/„Girokonto“ unübersetzt; Canto-4-Scans: Feldzeilen mit Namen unübersetzt; Mikrofon-Abfrage im Audio-Fall (von Hand nicht nachstellbar, vermutlich Tastendruck des Treibers ins Fenster); ungültig: gui-cloud-klartext (Treiber wählte die Zeile nicht an); gui-modelle/-text-canto4/-verbessern-sie und gui-cloud-schuetzen erst in Wiederholung ok (eingefrorenes VM-Bild, Rest im Textfeld) |
| 2026-12-09 | 73 | win-test | uebersetzungen | nicht bestanden (47/53 ok, 1 ungültig) | je Fall eine Sitzung, zuletzt 2b4fd4f1-18cb-4a6b-b505-aa6b63daebe7 | Apple verliert Werte (ohne-glossar, kyc); Canto 4 „Sie“ statt „du“; Excel Apple: Zellen unübersetzt und einmal der Zusammenhang statt der Zelle übersetzt; ungültig: gui-cloud-klartext (wie mac); Qualität: einzelne „])“, „Dear Musterfrau“, Audio-Satz mit vertauschtem Datum |
