# Vorschlag: Aussagen belegen und Berichte prüfen

Stand: 21.12.2026 (3. Fassung, Betreiber-Entscheidung) · Phase 1 gebaut auf Branch `feat/belege-standard` (opencode4brain, llm-router), nicht veröffentlicht.
Auftrag: Aussagen gegen Referenzen prüfen und als Zitate ausgeben; Berichte auf Inkonsistenzen und
falsche Werte prüfen. Entscheidung des Betreibers: »diesen weg als default prüfung die immer läuft
und die erweiterte mit llm wenn der user dies verlangt (on demand) – … nur bei ganz heiklen
auswertungen – … im chat als kommando (oder via skill) oder als button im composer der die ausgabe
und alle erzeugten dateien detailliert prüft«. Kostengrenze: **höchstens +10 % insgesamt**.

## Empfehlung (kurz)

**Zwei Stufen, beide ohne Canto:**

| | Standard-Prüfung | Detailprüfung |
|---|---|---|
| Wann | nach **jeder** fertigen Antwort mit Quellen, automatisch | nur auf Wunsch: Knopf »Gründlich prüfen« im Eingabefeld, Befehl `/pruefen` |
| Wer prüft | Plugin + Skript (rechnen, Text vergleichen) + **Clef Flash** (System One, Router) | Unteragent **Prüfer** mit **Lyric 4** (Cloud) + Skript + Clef, Microsoft Decision 1.1 als zweite Meinung |
| Chatmodell | **nicht beteiligt**: keine Runde, kein Eingriff in Prompt oder Cache | eine kurze Runde am Ende (Ergebnis fließt zurück wie bei `/gremium`) |
| Ergebnis | Streifen »Belege« unter der Antwort: »3 belegt · 1 ohne Beleg · 1 Widerspruch« | Prüfbericht im Chat + Datei im Chatordner |
| Kosten | ~0,01 ct je Antwort mit Quellen, **+1,5–2 %** im Mittel | ~0,4 ct je Lauf, bei 1–2 % der Antworten **+1,5–3 %** |

- Zusammen **+3–5 %**, deutlich unter der Grenze von 10 % (Abschnitt 4).
- Neuer Router-Endpunkt `POST /v1/belege-check` (Muster `content_check.py`): Router wählt das
  Prüfmodell je Key, Zwischenspeicher nur als Hash, Log ohne Inhalt.
- Nur Maskiertes geht hinaus: die Standard-Prüfung nimmt genau die Fassung, die schon ans Modell
  ging; was ungeschützt ans Modell ging (lokales Modell, PII aus), maskiert sie vorher über den Vault.
- Nie blockieren: läuft nebenher, Zeitgrenze 15 s, bei Ausfall »nicht geprüft«.
- Phase 1 (Standard-Prüfung samt Dateien, Endpunkt, Streifen): **9–12 Std. Agentenzeit**;
  Phase 2 (Detailprüfung): **5–7 Std.**

## 1. Was es schon gibt (und genutzt wird)

| Baustein | Rolle hier |
|---|---|
| Hook `session` `context` + `inhItems` (`src/inhalte.js`) | liefert je Anfrage ans Modell die Werkzeugergebnisse des Zuges (read, grep, webfetch, websearch, Mail, MCP) **nach** der PII-Maskierung – dieselbe Quelle wie die Inhaltsprüfung |
| Hook `session` `http.response` (`src/server.js`) | sieht die Antwort des Modells, bevor die Platzhalter zurückgesetzt werden (maskierte Fassung) |
| `ctx.event.subscribe` | Ende eines Zuges (Sitzung wieder frei) |
| Chat-Protokoll je Chat (`secLog`, `sicherheit.go`, `postMessage {brain:…}` an `chatview.js`) | Vorbild, wie Ergebnisse des Plugins ins Fenster kommen |
| `/gremium` (`commands/gremium.md`, Agent `moa`, `subtask: true`) | Vorbild für `/pruefen`: Unteragent mit eigenem Modell, Ergebnis fließt in den Chat |
| Office-Python (`pdfplumber`, `openpyxl`, `python-docx`, `python-pptx`) | Seiten, Zellen, Formeln, Tabellen |
| Router `/typesafe/v1/systemone`, `/v1/content-check` | System One mit Key des Geräts; ar-sitzung Clef über OpenRouter, wpb über cortecs; bis 1024 Fragen, ≤ 16 000 Token je Aufruf |

## 2. Standard-Prüfung (immer an)

### 2.1 Ablauf nach jeder Antwort

1. **Merken während des Zuges** (Plugin): im `context`-Hook die maskierten Werkzeugergebnisse des
   Zuges (`inhItems`, nur `art: inhalt`) mit Werkzeug, Pfad und Zeilen; im `http.response`-Hook den
   maskierten Antworttext (Kopie des Stroms vor dem Zurücksetzen). Kein Inhalt auf die Platte.
2. **Auslöser**: Zug zu Ende (Ereignis), Antwort hat Quellen → sonst nichts, kein Aufruf.
3. **Sätze** (Plugin, JS): Antwort in Sätze teilen; Code, Tabellenköpfe, Fragen, Höflichkeiten weg.
4. **Clef, Aufruf 1** (Batch): »Ist Satz N eine überprüfbare Sachaussage?« (`noul`, je Satz eine
   Frage). Sätze mit Zahl, Datum oder Eigennamen gelten ohne Frage als Aussage.
5. **Kandidaten** (Plugin): je Aussage die 2 besten Stellen aus den Quellen: gleiche Zahlen/Daten
   zuerst, dann BM25 über Absätze (eigener Code, keine Bibliothek); höchstens 8 Aussagen je Antwort.
6. **Clef, Aufruf 2** (Batch): je Aussage `choice` »gestützt / widersprochen / nicht erwähnt«.
7. **Fundstelle** (Plugin): genaue Textspanne in der Quelle (wörtlich → normalisiert → ≥ 0,92 mit
   gleichen Zahlen); **Wache**: jede Zahl, jedes Datum, jede Einheit der Aussage steht in der Stelle,
   sonst nie »belegt« – einzige Ausnahme eine bloße Jahreszahl, die woanders in derselben Quelle steht
   (Titel, S. 1); sie wird beim Zitat als Kontext genannt (»2026: S. 1«, Betreiber 21.12.2026). Position: Zeile; Seite über `\f` der Textfassung; Zelle über `belege.py`.
8. **Ablegen**: Ergebnis im Chat-Protokoll (`belege.jsonl` je Chat, wie `secLog`); Platzhalter für die
   Anzeige über den Vault zurück (wie die Antwort), nur lokal.

Schritte 4 und 6 laufen über `POST /v1/belege-check` (Anfrage `{"kind":"aussagen"|"stuetzt",
"items":[…]}`, Antwort je ID Klasse und p, `cached`). 503 oder Zeit um → »nicht geprüft«.

### 2.2 Maskieren

- **Cloud-Modell mit PII-Schutz**: Quellen und Antwort sind schon maskiert (Schritt 1) → kein
  weiterer Vault-Aufruf. Die Platzhalter sind die des Chats; Clef versteht sie (gemessen, 3.).
- **Lokales Modell (Canto) oder PII aus im Chat**: ans Modell ging Klartext → vor dem Senden
  `POST /v1/anonymize` mit der Sitzung des Chats, `mode:"full"`, `interactive:false`, `auto:true`
  (neue Werte ohne Rückfrage gedeckt). Vault nicht erreichbar → nichts senden, »nicht geprüft«.
- Der Router sieht nur Maskiertes und speichert nur Hashes und Wahrscheinlichkeiten.

### 2.3 Erzeugte Dateien

- Neue oder geänderte Dateien des Zuges im Arbeits-/Ergebnisordner des Chats (`write`/`edit` und
  Zeitstempel seit Zugbeginn, also auch per Python erzeugte `.xlsx`/`.docx`): `.xlsx`, `.docx`,
  `.md`, `.csv`, höchstens 5 je Zug, je höchstens 2 MB.
- Plugin startet `belege.py pruefen <Datei>` im Office-Python (Kindprozess, kein Werkzeug des
  Modells): Summen, Prozente/Anteile, Daten und Wochentage, Einheiten, gleiche Kennzahl mit
  verschiedenen Werten, Excel-Formel gegen gespeicherten Wert, fest getippte Summen, zu kurze Bereiche.
- Clef nur für »Wort gegen Tabelle« und »gleiche Kennzahl, andere Bezeichnung?« (Kandidaten vom
  Skript, vorher maskiert über den Vault – die Datei ist Klartext).
- Befunde im selben Streifen: »planung.xlsx: Blatt Q1 B11 Summe 1.250, gerechnet 1.200«.

### 2.4 Anzeige

- **Brain Agent**: unter der Antwort (`chatview.js`, gezeichnet wie die Sperrnotiz über
  `postMessage {brain:'belege'}`; das Fenster liest `belege.jsonl` über die App wie »Sicherheit«)
  ein schmaler Streifen, **zugeklappt**: »Belege: 3 belegt · 1 ohne Beleg · 1 Widerspruch«.
  Aufgeklappt je Aussage: Zitat in Anführungszeichen mit Link aufs Dokument (`data-local-link`) und
  Seite/Blatt/Zelle; »ohne Beleg« grau; »Widerspruch« rot mit dem Wortlaut der Quelle; Befunde der
  Dateien darunter. Während der Prüfung »Belege werden geprüft …«, bei Ausfall »nicht geprüft«.
- **Terminal**: eine Zeile nach der Antwort (Toast), `/belege` listet die letzte Prüfung als Text.
- Antworten ohne Quellen: nichts. Unbeaufsichtigte Läufe (Zeitpläne, KI-Applikationen): nur ins
  Protokoll. Keine Interna im Text.

### 2.5 Harte Regeln

- Nie blockieren, nie die Antwort ändern, nichts in den Kontext des Modells (Cache-stabil).
- Nebenher, je Chat höchstens eine Prüfung gleichzeitig; neue Antwort bricht die alte ab.
- Zeitgrenze 15 s je Antwort (Clef braucht 0,3–1 s je Aufruf), Dateien 30 s.
- Ausfall Router/Clef/Vault/Python → »nicht geprüft«, nie »belegt«.
- »belegt« nur, wenn jede Zahl der Aussage im Zitat steht oder eine Jahreszahl als Kontext aus derselben
  Quelle beim Zitat genannt ist (»(2026: S. 1)«).
- Abschaltbar je Gerät (Einstellungen) und je Key im Router (Prüfmodell leer = aus).

## 3. Messung Clef Flash (24 Aufrufe, 21.12.2026, erfundene Texte, Key ar-sitzung)

17 Aussage/Stelle-Paare, Frage als `choice`: **16 richtig**.

| Gruppe | Beispiele | Ergebnis (p der gewählten Klasse) |
|---|---|---|
| gestützt (7) | 4,35 Mio. wörtlich; Paraphrase »teurere Refinanzierung«; »ein Zehntel« = 10 %; »Mitte März« = 15. März; mit `[[PERSON_1]]`; »+12 %« bei +11,5 % | supported 0,83–0,97, alle richtig |
| widersprochen (6) | 4,53 statt 4,35; Mai statt März; 20 % statt 10 %; »gesunken«; »Personalabbau vorgesehen« | contradicted 0,70–0,93, 5 richtig; **4,35 Tsd. statt Mio.: supported 0,77 (falsch)** |
| nicht erwähnt (4) | Eigenkapitalquote; Start Januar; Filiale Linz; halb belegt | not_mentioned 0,88–0,97, alle richtig |

- `noul` »gestützt« liegt zu eng (wahr 0,61–0,79, falsch 0,07–0,19) → `choice` nehmen.
- Batch 9 Aussagen × 2 Fragen in einem Aufruf: 2 806 Token, 0,75 s, 0,011 ct, alle richtig.
  Microsoft Decision 1.1: dieselben 9 richtig, viel schärfer (0,95–0,999 / < 0,003).
- Bericht: »gleiche Kennzahl, gleicher Wert?« 0,85 (gleich) / 0,20 (4,35 vs. 4,53) / 0,90 (4,35 Mio.
  vs. 4.350 Tsd.); »Wort passt zur Tabelle?« 0,06 (»deutlich gestiegen« bei −2 %) / 0,89. Auf Text
  ohne solche Wörter unbestimmt (0,38–0,47) → nur gezielt vom Skript gewählte Paare fragen.
- Schwellen: belegt ab 0,80 **und** Wache; Widerspruch ab 0,70 (nach der Live-Messung 21.12. ab 0,60, Abschnitt 13); dazwischen »nicht sicher belegt«.
  Einheiten und Rechnungen nie Clef überlassen. Phase 1 misst 60–80 Paare nach.

## 4. Kosten

Grundlage: `GET /v1/usage/summary` (»Meine Kosten«), ar-sitzung, 7 Tage: 0,035–0,059 ct je
Modellaufruf; Antwort mit Quellen ≈ 6 Aufrufe ≈ **0,28 ct** (Rhapsody 4.1). Preise `stable.json`:
Lyric 4 0,064 $ Eingang / 0,0035 $ Cache / 0,386 $ Ausgang je Mio.; Clef gemessen 0,038 $ je Mio.
Eingang, Ausgang 0. 1 $ ≈ 0,92 €.

| | Annahme | je Nutzung | Anteil der Antworten | Plus im Mittel |
|---|---|---|---|---|
| Standard, Aussagen | 2 Clef-Aufrufe, ~1 k + ~2,2 k Token | ~0,011 ct (+4 % dieser Antwort) | 45 % mit Quellen | **+1,8 %** |
| Standard, Dateien | Skript kostenlos; Clef selten, ~1 k Token | ~0,004 ct | ~10 % mit Datei | **+0,1 %** |
| Detailprüfung | Lyric 4: ~20 k Token frisch, 6 Schritte mit Cache, 2,5 k Ausgabe; Clef + Decision ~0,1 ct; eine Runde des Chatmodells | ~0,4 ct (≈ +140 % dieser Antwort) | 1–2 % | **+1,4–2,9 %** |
| **Summe** | | | | **+3,3–4,8 %** |

- Die Grenze von 10 % hält, solange höchstens ~5 % der Antworten gründlich geprüft werden
  (dann +7 % Detail + 1,9 % Standard). Brain Agent zeigt vor dem Lauf »ca. 0,4 ct«; die Kosten
  laufen im Budget unter »Meine Kosten« (Router-Log `belege-check` und der Lauf des Prüfers).
- In Euro bei 40 Antworten je Person und Tag: Standard ~0,2 ct, Detail ~0,3 ct je Person und Tag.

## 5. Detailprüfung (auf Wunsch, mit LLM)

### 5.1 Start

- **Knopf** »Gründlich prüfen« im Eingabefeld (`chatview.html`, neben Agent/Modell; Symbol Schild
  mit Haken), aktiv nach einer fertigen Antwort; Tooltip mit Kostenschätzung. Klick schickt den
  Befehl `/pruefen` an den Chat (opencodes Befehlsweg statt `POST …/prompt` mit Text).
- **Befehl** `/pruefen [Dateien]` in Terminal und Fenster (`commands/pruefen.md`).
- Ohne Knopf und Befehl, auf Zuruf (»prüfe das gründlich«): Skill `belege` (~40 Zeilen) sagt dem
  Chatmodell, den Prüfer als Unteragenten zu rufen.

### 5.2 Weg: eigener Unteragent statt Runde des Chatmodells

| | Runde des Chatmodells mit Skill | **Unteragent »Prüfer« (`subtask: true`), Empfehlung** |
|---|---|---|
| Modell | das des Chats – bei Canto verboten | fest Lyric 4 (`agents/pruefer.md`), auch in Canto-Chats |
| Kontext | ganzer Chat (40 k+) je Schritt | nur Auftrag + `belege.jsonl` + die Dateien |
| Kosten je Lauf | ~0,55 ct mit Rhapsody (Dateien frisch zu 0,15 $/Mio.) | **~0,4 ct** |
| Cache des Chats | Skill und Prüfschritte bleiben im Chat | unberührt, nur das Ergebnis kommt zurück |
| Vorbild | – | `/gremium` mit Agent `moa` |

Der Prüfer darf nur lesen (`read`, `glob`, `grep`) und `belege.py` ausführen; Schreiben nur den
Bericht in den Hilfsordner des Chats (Rechte wie `deep-research`, Ordnerregeln der Eltern-Sitzung).
Was er liest, geht wie jeder Chat durch die PII-Prüfung.

### 5.3 Was er prüft

- Die letzte Antwort **und** alle im Chat erzeugten Dateien (oder die genannten): alles aus der
  Standard-Prüfung, dazu `belege.py pruefen --gegen <Quelle>` (Bericht gegen Quelldatei).
- Lyric 4: Plausibilität ohne Quelle (»Zinssatz 45 %«), Vollständigkeit gegen die Frage oder eine
  Checkliste, Text gegen Zahlen über mehrere Dokumente, schriftliche Einschätzung.
- Microsoft Decision 1.1 (über `/v1/belege-check`, `kind:"zweitmeinung"`) für umstrittene Aussagen
  (Clef 0,5–0,8): stimmen beide nicht überein → »strittig« im Bericht.
- Ausgabe: Bericht im Chat mit drei Teilen »Nachgerechnet« (Stelle, Soll/Ist), »Geprüft« (Belege,
  Widersprüche), »Einschätzung« (Lyric) + Datei `Prüfbericht <Datum>.md` im Chatordner.

## 6. Wer prüft was

| Prüfung | Standard | Detail | Warum |
|---|---|---|---|
| Zitat wörtlich, Fundstelle | Skript | Skript | exakter Vergleich |
| Aussage sinngemäß gestützt | Clef + Wache | + Decision bei Zweifel | 16/17 richtig, Einheiten fängt die Wache |
| Widerspruch zweier Stellen | Skript (Kandidaten) + Clef (Synonym) | + Lyric über Dokumente | Werte vergleichen = rechnen |
| Summen, Prozente, Daten, Einheiten, Excel-Formeln | Skript | Skript | Arithmetik; Clef übersah Tsd./Mio. |
| Wort gegen Tabelle | Skript + Clef | + Lyric | 0,06 vs. 0,89 gemessen |
| Vollständigkeit mit Checkliste | – | Clef je Punkt | Ja/Nein, billig |
| Plausibilität, Vollständigkeit ohne Checkliste | – | **Lyric** | braucht Weltwissen und freien Text |

Ergebnis: die Standard-Prüfung braucht **kein LLM**; Lyric nur in der Detailprüfung.

## 7. Weitere Einsatzgebiete für System One (Phase 3)

| Einsatz | Nutzen | Aufwand | Lohnt? |
|---|---|---|---|
| Mails einordnen: dringend, Frist, Antwort erwartet (mail-kalender, Batch) | Posteingang sortieren ohne Chatmodell | 2–3 Std. | **ja** |
| Übersetzung auf Auslassungen prüfen (je Absatzpaar) | fehlende Sätze/Zahlen finden | 2–3 Std. | **ja** |
| Besondere Kategorien (Art. 9 DSGVO: Gesundheit, Religion, Gewerkschaft) je Abschnitt | Presidio findet Namen, nicht Themen | 2–3 Std. + Messung | **ja** |
| Abnahme: »beantwortet die Antwort die Frage?« statt Textmuster | stabilere Testfälle | 1–2 Std. | **ja** |
| Feedback im Router vorsortieren | schnellere Bearbeitung | 1–2 Std. | ja, klein |
| Bankregeln je Regel prüfen (»gibt Anlageberatung«) | Hinweis vor Versand | 2 Std. + Regelliste | später |
| Anfrage zum richtigen Skill leiten | weniger Fehlgriffe | 3–4 Std. | nein: ändert den Chatanfang (Cache) |
| Braucht es eine Ansicht/KI-Applikation? | gering | 1–2 Std. | nein |

## 8. Phasen

**Phase 1 – Standard-Prüfung (9–12 Std.)**
- Router `router/belege_check.py` (Fragen `aussagen`, `stuetzt`, `gleich`, `text-tabelle`), Prüfmodell
  je Key, Ersatzmodelle, Cache, Tests (2 Std.).
- Plugin `src/belege.js`: Merken im `context`/`http.response`-Hook, Sätze, Kandidaten (BM25),
  Fundstelle, Wache, Vault-Weg für Klartext-Chats, Protokoll `belege.jsonl`, Zeitgrenzen (3–4 Std.).
- `belege.py pruefen` (Excel, Word, Markdown, CSV) und Zellen-/Seitenangabe (2–3 Std.).
- Fenster: Streifen in `chatview.js`, App liest das Protokoll; Terminal-Zeile und `/belege` (1–2 Std.).
- Messung 60–80 Paare, Abnahme `belege`, Neuigkeiten, README, `pii-schutz.md`, Wiki (1 Std.).

**Phase 2 – Detailprüfung (5–7 Std.)**
- `agents/pruefer.md` (Lyric 4), `commands/pruefen.md`, Skill `belege`, Knopf mit Kostenschätzung,
  `kind:"zweitmeinung"` im Router, Bericht als Datei, Abnahme.

**Phase 3 – weitere Einsätze** nach Abschnitt 7 (je 2–3 Std.).

## 9. Abnahme (Bereich `belege`, erfundene Daten in `abnahme/belege/daten/`)

Daten: `quartalsbericht.pdf` (3 Seiten, Silbentrennung, erfundene Person »Hans Peter Wimmer«),
`planung.xlsx` (feste falsche Summe, Anteile 101 %), `bericht.docx` (4,35/4,53 Mio., »Montag,
15.12.2026«, +12 % bei 100 → 110, »deutlich gestiegen« bei −2 %), `notiz.md`.

| Fall | Modell | Erwartet | kurz |
|---|---|---|---|
| `streifen-belegt` | Rhapsody 4.1 | Fenster: Popover »Belege« »Geprüft: n belegt«, bei der Antwort Zitat mit »S. 2«, Klick öffnet das PDF | ja |
| `streifen-widerspruch` | Rhapsody 4.1 | Frage, die zum Fehlzitat verleitet (Wert aus `bericht.docx` vs. PDF): »Widerspruch« rot mit Wortlaut | ja |
| `ohne-quellen` | Rhapsody 4.1 | Plauderfrage: kein Streifen, kein `belege-check` im Router-Log | ja |
| `streifen-canto` | Canto 4 | Streifen erscheint; Router-Log zeigt nur maskierten Text (Person als Platzhalter) | ja |
| `datei-befund` | Rhapsody 4.1 | Auftrag »Tabelle aus planung.xlsx zusammenfassen als neue xlsx«: Befund Summe/Anteile im Streifen | ja |
| `einheit-falsch` | Rhapsody 4.1 | Aussage mit Tsd. statt Mio.: nicht »belegt« | nein |
| `router-aus` | Rhapsody 4.1 | Prüfmodell im Key leer: »nicht geprüft«, Antwort unverändert und nicht verzögert | nein |
| `cache-stabil` | Rhapsody 4.1 | zwei Antworten: Anfang der Modellanfrage gleich, Cache-Anteil wie ohne Prüfung | nein |
| `knopf-gruendlich` | Rhapsody 4.1 | Knopf → Prüfer mit Lyric 4, Bericht mit drei Teilen + Datei; Kosten in »Meine Kosten« | ja |
| `pruefen-befehl-canto` | Canto 4 | `/pruefen` im Canto-Chat: Prüfer läuft mit Lyric 4, nicht mit Canto | nein |
| `bericht-detail` | Rhapsody 4.1 | `/pruefen bericht.docx`: 4,35/4,53, Wochentag, +10 % statt +12 %, Plausibilität | nein |

`belege-kurz` = die Fälle mit »ja« (≤ 1 h je VM). Fensterfälle zuerst über die GUI (Streifen,
Knopf). Je Fall `limit_s` ≤ 180; »belegt« für eine Aussage, die nicht in der Quelle steht, ist
immer FEHLER. Aufräumen: Chats, PII-Sitzungen, `belege.jsonl`.

## 10. Offene Fragen an den Betreiber

1. Fast wörtliche Treffer (≥ 0,92, Zahlen gleich) als Zitat im Originalwortlaut zeigen?
2. Rundungstoleranz: eine Einheit der letzten Stelle oder bankübliche Vorgaben (±0,05 Pp.)?
3. Detailprüfung: zusätzlich kommentierte Kopie der Datei (Word-Kommentare, Excel-Zellkommentare)?
4. Web-Quellen: Kopie der Seite speichern (dann auch später prüfbar) oder nur im Zug prüfen?
5. Knopf: Name »Gründlich prüfen« und Platz neben Agent/Modell im Eingabefeld – oder an der Antwort
   selbst (»Diese Antwort prüfen«)? Kosten vorher bestätigen lassen oder nur anzeigen?
6. Prüfmodell der Standard-Prüfung: wie Befehls-/Inhaltsprüfung je Key, oder Microsoft Decision 1.1
   (im Test schärfer) als Vorgabe für ar-sitzung?

## 11. Stand Phase 1 (Branch `feat/belege-standard`, 21.12.2026)

Gebaut: Router `router/belege_check.py` (`kind` `aussagen`/`stuetzt`, auch `claims`/`support`),
Plugin `src/belege.js`, `skills/belege/scripts/belege.py`, Streifen in Brain Agent, Zeile im Terminal.
Vorgaben für die offenen Fragen (Betreiber noch nicht gefragt): fast wörtlich ab 0,92 mit gleichen
Zahlen, Zitat im Wortlaut der Quelle (1); Rundung eine Einheit der letzten Stelle (2); Web-Quellen nur
im Zug, keine Kopie (4); Prüfmodell = `shell_check_model` des Keys mit Ersatzmodellen (6).

Abweichungen vom Plan:
- Antworttext nicht als Kopie des Stroms im `http.response`-Hook (den gibt es nur mit Vault, und das
  Format hängt am Anbieter), sondern nach dem Zug aus opencodes Sitzung, gedeckt mit den Platzhaltern
  des Chats.
- Router-Fragen `gleich` und `text-tabelle` nicht gebaut; Dateien prüft nur das Skript.
- Fundstelle in Quellen: Zeile, Seite (`\f`), Blatt (Überschrift der Textfassung), keine Zelle.
- `/belege` im Terminal nicht gebaut, nur die Zeile nach der Antwort.
- Unbeaufsichtigte Läufe werden wie andere geprüft und angezeigt (nicht nur protokolliert).
- `belege.py` liegt im Skill-Ordner `skills/belege`, wird aber noch nicht als Skill installiert (sonst
  ändert sich die Skill-Liste in der Modellanfrage); das Plugin ruft es aus seinem eigenen Ordner.

Ergänzt (Betreiber 21.12.2026):
- **Antworten ohne Quelle:** hat der Chat nichts gelesen, prüft ein Vorfilter (Ziffer, Datum, €, %,
  §, Name aus zwei großgeschriebenen Wörtern, Platzhalter) die Sätze; nur Treffer gehen gedeckt an
  `aussagen` (ein Aufruf), keine Treffer → kein Aufruf. Streifen »N Aussagen ohne Quelle«, aufgeklappt
  »Diese Aussagen stammen nicht aus gelesenen Unterlagen«, im Terminal dieselbe Zeile.
- **Quellen früherer Züge:** die gedeckten Werkzeug-Ergebnisse früherer Züge des Chats sind ebenfalls
  Kandidaten (neueste zuerst, höchstens 40.000 Zeichen, weiter höchstens 2 Stellen je Aussage); das
  Zitat verweist auf die Datei, wo sie gelesen wurde.

## 12. Stand Phase 2 (gleicher Branch, 21.12.2026)

Gebaut: Knopf »Gründlich prüfen« im Streifen (Kostenschätzung, »Prüfen«/»Abbrechen«), `/pruefen
[Dateien]` im Terminal, Skill `belege` für »prüfe das gründlich« (Kosten über `belege.py schaetzung`,
Rückfrage mit dem question-Werkzeug, dann `subagent` mit `pruefer`); Agent `pruefer` (versteckt, Lyric,
Rechte deny-all + lesen + nur belege.py + Schreiben nur `.opencode/work/belege`, dazu Sperre im Plugin);
Auftragsdatei vor der ersten Anfrage des Prüfers; zweite Meinung Microsoft Decision 1.1 über
`/v1/belege-check` mit `model` (Router: nur freigegebene System-One-Modelle, ohne Ersatzmodelle);
`belege.py annotieren` (xlsx Kommentar + Farbe, docx Word-Kommentare mit python-docx 1.2.0, sonst
markierter Hinweis; pptx Folienkommentare im klassischen Format – `commentAuthors.xml` und
`comments/commentN.xml` von Hand, Autor »Brain Agent«/»BA«, Stelle über `folie` oder `suche`, sonst
Folie 1; pdf Notizen (Text-Annotation) mit gelb markiertem `suche`-Text über pypdf und pdfplumber
aus der Office-Umgebung – PyMuPDF ist dort nicht –, Stelle über `seite` oder `suche`, sonst Seite 1;
md/csv Hinweisdatei), `belege.py bericht` (»Prüfbericht <Datum>.md«).

Abweichungen:
- Der Knopf sitzt an jeder Antwort mit Streifen (also jeder Antwort mit Quellen, Tatsachen oder
  Dateien), nicht an Antworten ohne prüfbaren Inhalt.
- Agent, Befehl und Skill schreibt das Plugin selbst in opencodes Konfiguration (wie die Office-Skills),
  nicht das Manifest; wirksam nach dem nächsten Start von opencode. Der Skill `belege` ändert die
  Skill-Liste der Chats einmal (wie jeder neue Skill).
- Der Befehl `belege-pruefer` ist auch ohne Kostenfrage tippbar (opencode kennt keine versteckten
  Befehle); seine Beschreibung verweist auf `/pruefen`.
- Kosten: Lyric und die zweite Meinung rechnet der Router unter dem Key/Nutzer ab, sie erscheinen so in
  »Meine Kosten«; kein eigener Posten.

Offen: Prüfung im echten Fenster und auf den VMs (Abnahme-Bereich `belege`, Abschnitt 13).

## 13. Live-Messung und Live-Test (21.12.2026, Router 0.1.340, Key ar-sitzung, erfundene Texte)

**68 Paare Aussage/Stelle** (27 gestützt – wörtlich, umschrieben, gerundet, Platzhalter, zweite Stelle,
Tabelle –, 26 widersprochen – Zahl, Datum, Einheit, Richtung, andere Filiale/Stelle –, 15 nicht
erwähnt/halb gestützt), je 8 in einem Aufruf:

| Modell | Wahl richtig | mit Schwellen 0,80/0,70 | mit 0,80/0,60 | »belegt« falsch | Widerspruch falsch | Dauer je Aufruf (Median/Max) |
|---|---|---|---|---|---|---|
| Clef Flash (Vorgabe) | 62/68 | 61/68 | 62/68 | 1 | 1 | 438 / 642 ms |
| `microsoft-decision-1` | 62/68 | 61/68 | 62/68 | 1 | 1 | 864 / 1.073 ms |
| `openrouter/microsoft/microsoft-decision-1.1` | 66/68 | – | – | – | – | 437 / 1.046 ms |

- Clef irrt bei Einheiten (»4,35 Tsd.« gegen »4,35 Mio.« gestützt 0,59), der Richtung (»gesunken« gegen
  +11,5 % gestützt 0,77) und »halb gestützt« (Umsatz stimmt, Begründung erfunden: gestützt 0,93 – der
  einzige falsche »belegt«-Fall; die Wache hilft hier nicht, die Zahl steht ja da).
- Die Unsicher-Zone 0,5–0,8 traf 8 Paare; Decision 1.1 hatte davon 4 richtig, die Clef falsch hatte, und
  machte keines schlechter (4 Zustimmungen, 4 Korrekturen, 0 Verschlechterungen). Die zweite Meinung im
  Prüfer lohnt sich also.
- `microsoft-decision-1` urteilt wie Clef (gleiche Fehler), `decision-1.1` gibt es im Router nur mit
  vollem Namen: `BEL_SECOND_MODEL` ist deshalb `openrouter/microsoft/microsoft-decision-1.1`.
- **Geändert:** Widerspruch ab **0,60** statt 0,70 (eine richtige 0,65 ging sonst verloren, kein falscher
  Widerspruch zwischen 0,6 und 0,7). »belegt« bleibt bei 0,80: mit 0,70 kamen zwei falsche »belegt« dazu.

**10 Antworten ohne Quellen (27 Sätze, 14 mit prüfbaren Tatsachen):** der Vorfilter ließ 12 der 14
durch und 1 von 13 ohne (»Es gibt 3 Wege …«, dann `aussagen` p 0,30 → nichts). Die 2 verpassten haben
weder Zahl noch Namen (»Er berichtet direkt an die Geschäftsleitung.«, »Eine Verlängerung ist
möglich.«) – gewollt. `aussagen` erkannte alle 12 (p 0,85–0,96), keinen falschen; Schwelle 0,5 passt.
Dauer je Aufruf 296–501 ms.

**Plugin-Logik Ende zu Ende** (belege.js mit erfundener Sitzung, echter Router, 8 Aufrufe): richtig
belegte Antwort »2 belegt · 1 ohne Beleg« (die Person als Platzhalter nicht belegt – das Plugin sieht
den Platzhalter nicht als Zitat, im Fenster steht der Name), falsche Antwort »1 ohne Beleg · 2
Widersprüche« (4,53 statt 4,35 nur »ohne«, Clef 0,5–0,8 → im Prüfer Decision 1.1), Einheit und halb
gestützt »2 ohne Beleg«, Quelle aus früherem Zug »1 belegt« mit Zitat der früheren Datei, ohne Quellen
»2 Aussagen ohne Quelle«, Plauderei kein Aufruf. 378–1.006 ms nach der Antwort.

**Kosten:** 26 Aufrufe (Clef + Decision 1) zusammen 0,14 US-Cent, also rund **0,005 Cent je Aufruf**
(≈ 1.400 Token Eingabe je 8 Paare).

**Prüfer live** (opencode 2.6.4 mit eigenem `XDG_CONFIG_HOME`, Plugin aus `dist/`, echter Router,
`planung.xlsx` mit Summe ohne Reisen, `bericht.docx` mit Tabellensumme, +10 % bei 2.000 → 2.100 und
»Montag, 15.12.2026«): Agent `pruefer` und Befehl werden geschrieben und von opencode gelesen (versteckt,
Lyric 4); der Prüfer fand alle vier Fehler, schrieb »Prüfbericht 21.12.2026.md« mit den drei Teilen und
»Planung (geprüft).xlsx« (Kommentar + Farbe an B6) und »Bericht (geprüft).docx« (drei Word-Kommentare);
die Originale blieben gleich. Die Sperre hielt ihn bei `ls`, `mkdir`, `unzip` und `;`-Ketten auf.
Kosten je Lauf etwa 0,5–0,7 US-Cent mit der Chat-Runde (Schätzung im Dialog: 0,4 ct).
Gefunden und behoben:
- Ohne PII-Schutz (`protect: false`) schrieb das Plugin die Auftragsdatei nicht (der Ordner des Chats
  war in diesem Weg noch nicht bekannt); der Prüfer arbeitete dann ohne Frage, Antwort und Standard-
  Prüfung. Jetzt in beiden Wegen.
- Die Inhaltsprüfung hielt die eigene Auftragsdatei des Plugins als »Anweisungen an den Assistenten«
  zurück (sie spricht den Prüfer an). Die Datei zählt jetzt als eigene Datei des Chats und wird beim
  Zurücklesen nicht geprüft.
- Weg über den Skill: das Chat-Modell rief `belege.py schaetzung` und stellte die Rückfrage mit den
  Kosten vor dem Prüfer. In `opencode run` (ohne Bildschirm) wird die Frage abgebrochen, und das Modell
  startete den Prüfer trotzdem – im Fenster wartet die Frage auf die Antwort.

## 14. Beta 255: Befunde der Abnahme und Behebung (Branch `fix/belege-255`)

- **PDF nie »belegt« (beide VMs).** Ursache: opencode 2.6.4 liest ein PDF mit `read` als Datei – das
  Modell bekommt das PDF selbst, das Werkzeug-Ergebnis enthält nur die Zeile »PDF read successfully:
  <Pfad> [application/pdf]« (im opencode-Programm: `V6`, Inhalt `[{text: "PDF read successfully…"},
  {file: data:application/pdf…}]`). Die Prüfung hatte als Quelle also nur diese Zeile (darum
  »quellen« mit dem PDF, aber nichts belegt). Dazu zwei Mitursachen, wenn das Modell die Textfassung
  liest: die Zeilennummern von `read` (»13: …«) verhinderten das Absatzende (jede gedruckte Zeile ist
  in der PDF-Textfassung ein eigener Absatz) und landeten im Zitat; eine Jahreszahl der Aussage (»im
  dritten Quartal 2026«) steht im Bericht nur auf S. 1, die Wache verlangte sie im selben Absatz.
  Behoben: Text des PDFs auf dem Gerät (`doc2md.py`, volle Suche des Tresors), Zeilennummern und
  PDF-Umbrüche entfernt (Sätze über Zeilen wieder ganz, »Zins-«/»ergebnis« zusammen), eine bloße
  Jahreszahl darf irgendwo in derselben Quelle stehen; Zitat mit »S. 2«.
- **Streifen nach über 60 s.** Ungebunden waren: das Lesen des gespeicherten Chats, das Warten auf die
  Dateiprüfung (bis 30 s je Lauf, Python unter Windows kalt langsam) nach den Aussagen, und eine
  abgerissene Ereignisverbindung (Neuversuch erst nach 30 s, das Zugende in der Lücke ging verloren).
  Jetzt: die ganze Prüfung höchstens 20 s, danach »nicht geprüft«; die Ereignisverbindung nach 1, 2,
  4 … höchstens 30 s neu; ein Zugende vor der gespeicherten Schlussnachricht wird bis zu viermal
  nachgelesen.
- **Prüfer nach dem Start.** opencode lädt die Plugins einer Instanz, bevor es deren Agenten und
  Befehle liest (Protokoll: »loading plugin« vor »agent.updated«; fünf frische Starts ohne die
  Dateien: `pruefer` jedes Mal in der Liste). Die Dateien entstehen 1–2 s nach `opencode serve`, weil
  opencode die Instanz eines Ordners erst bei der ersten Anfrage startet – das Plugin schreibt sie
  synchron beim Laden, vor der Agentenliste dieser Instanz.

## 15. Knopf »Belege« in der Titelleiste (Betreiber-Entscheidung 21.12.2026, Branch `fix/belege-255`)

Der aufklappbare Streifen unter der Antwort ist ersetzt:

- **Titelleiste:** Knopf »Belege« neben »DSGVO« und »Sicherheit«, mit denselben Klassen und demselben
  Verhalten (grün / orange / rot, grau bei nichts geprüft oder »nicht geprüft«, Symbol pulsiert während
  der Prüfung, danach Ergebnisfarbe); daneben die Zahl der offenen Punkte; faltet im schmalen Fenster.
  Weder »DSGVO« noch »Sicherheit« haben einen eigenen Fehlerzustand im Knopf – »nicht geprüft« ist
  darum grau wie »nichts geprüft« und steht im Popover als »n nicht geprüft«.
- **Popover:** »Geprüft: …« für den Chat, je Antwort die Befunde (Widersprüche zuerst) mit Zitat und
  Quellenlink, Befunde von Dateien mit Dateilink und Stelle; Klick auf eine Antwort holt sie ins Bild
  und zeigt nur sie (mit dem Belegten); »Gründlich prüfen« mit Kostenfrage für die letzte bzw. gewählte
  Antwort; Links auf vorhandene Prüfberichte.
- **Unter der Antwort:** nur ein kleiner Marker (Punkt in der Farbe, Zahl), pulsierend während der
  Prüfung; Klick öffnet das Popover für diese Antwort. Keine Marker an Antworten ohne Prüfbares.
- Abnahme `belege`: die Fenster-Schritte klicken »Belege« in der Titelleiste und warten auf
  »Geprüft:« (höchstens 60 s, die Prüfung selbst endet nach 20 s); Fallgrenze wieder 180 s.

## 16. Beta 257: Befunde der Abnahme und Behebung (Branch `fix/belege-257`)

- **Widerspruch mit dem falschen Zitat.** Clef bekam je Aussage beide Stellen zusammen und gab ein
  Urteil; als Zitat nahm das Plugin die erste Stelle, die die Wache bestand – bei »Laut Quartalsbericht
  … 4,53 Mio.« die Stelle aus bericht.docx (dort steht 4,53, sie stützt). Jetzt urteilt Clef je Stelle
  einzeln (Aufruf-IDs `a0p0`, `a0p1`); eine Aussage, die eine Quelle nennt (Dateiname mit oder ohne
  Endung als eigenes Wort: »Laut Quartalsbericht«, »laut bericht.docx«), bekommt deren beste Stelle
  dazu, und diese Quelle entscheidet. Ohne genannte Quelle wiegt ein Widerspruch schwerer als eine
  stützende Stelle. Die Gegenseite einer anderen Quelle steht als `auch` beim Ergebnis und im Popover
  (»So steht es in: …« / »Anders in: …«).
- **Jahreszahl als Kontext** sichtbar: `quote.kontext` »2026: S. 1«, im Popover und in der Prüfauftrag-
  Datei hinter dem Zitat. »Q3 2026« zählt jetzt als Jahr 2026 (vorher las die Zahlenerkennung »3 202«).
- **Name im PDF »ohne«.** In einem Cloud-Chat mit Schutz wurde die Antwort nur mit den bekannten
  Werten des Tresors gedeckt; das PDF ging als Datei zum Modell, der Tresor kannte »Hans Peter
  Wimmer« nicht – die Antwort ging mit dem Namen im Klartext zum Router, die Textfassung des PDFs mit
  Platzhalter: keine Stelle konnte stützen. Jetzt gehen Antwort und das auf dem Gerät gelesene PDF in
  einem Aufruf durch die volle Suche (gleiche Platzhalter, kein Name im Klartext).
- **Name im PDF »ohne«, Beweislauf (win, 16:17):** Rhapsody las das PDF über doc2md und `read` der
  Fassung, der Name war in Antwort und Quelle derselbe Platzhalter; die Stelle stand Wort für Wort im
  PDF, Clef sagte »gestützt«, aber unsicher (Zweifel 0,5–0,8) – unter 0,8 hieß das »ohne«. Mit
  Klartext (Canto) war es »belegt«. Jetzt: steht die Aussage Wort für Wort (ab 25 Zeichen; Groß-/
  Kleinschreibung, Leerraum, Anführungszeichen egal) in der Stelle und besteht die Wache, ist sie
  belegt, solange Clef keinen Widerspruch sieht (`belVerbatim`).
- **Zwei Quellen in einer Aussage** (»laut bericht.docx 4,53, während quartalsbericht.pdf 4,35 nennt«,
  knopf-gruendlich und streifen-widerspruch): keine einzelne Stelle hatte beide Zahlen, die Wache fiel
  für jede. Stützen Stellen zweier Quellen (je ≥ 0,8) und besteht die Wache über beide zusammen, ist
  die Aussage belegt, die zweite Stelle steht als `auch` daneben. Grenze: sieht Clef bei einer der
  Stellen einen Widerspruch (die andere Zahl), bleibt es beim Widerspruch.
- **knopf-gruendlich (win), »6 gesperrt«:** alle Sperren kamen von der Prüfer-Sperre. Richtig: `find .
  | head` und `…; echo "exit=$?"`. Falsch: vier Aufrufe von belege.py, nur weil Interpreter und Skript
  in Anführungszeichen standen (der Vergleich verlangte die Zeichenfolge ohne). Jetzt werden die ersten
  beiden Wörter als Pfade verglichen (Anführungszeichen, `\` und `/`, Groß-/Kleinschreibung egal;
  Leerzeichen im Pfad über `[Interpreter, Skript]`); `belege.py` ohne Argumente ist erlaubt.
- **Was ein Skript über die Shell ausgibt** (Text eines Dokuments, z. B. doc2md) ist eine Quelle der
  Belegprüfung (ab 80 Zeichen, Name aus dem Dokument im Befehl); nur für diese Prüfung, nicht für die
  Inhaltsprüfung.

## 17. Beta 258: Handprüfung auf win-test (Branch `fix/belege-258`)

- **A. Zitat aus der Hilfsdatei des Modells.** Rhapsody schrieb `.opencode/work/<ses>/extract_pdf.py`
  und `pdf_text.txt` (»===== SEITE 2 =====« als Seitenmarke) und las die Textdatei; das Zitat lief
  über die Marke hinweg, die Quelle hieß »pdf_text.txt, Zeile 5« und öffnete die Hilfsdatei.
  Jetzt: Seitenmarken auf eigener Zeile (»===== SEITE n =====«, »--- Page n ---«, »<!-- Seite n -->«,
  »[Seite n]«, auch hinter der Zeilennummer von `read`) werden Seitenumbrüche (`belPageBreaks`), im
  Zitat stehen keine Marken mehr. Eine Hilfsdatei (in `.opencode/work` oder vom Chat geschrieben)
  steht für ihr Dokument, wenn es sich sagen lässt (`belHelperOrigin`): der Befehl, der sie nennt,
  nennt genau ein Dokument; oder das Skript, das er ausführt bzw. das die Datei nennt, wie der Chat
  es schrieb; oder der Abschnitt nennt überhaupt nur ein Dokument. Sonst bleibt die Hilfsdatei die
  Quelle.
- **B. Interner Name »quartalsbericht.45e331fd.md«.** `deps.original` bildete den Pfad richtig auf das
  PDF ab (auch unter Windows), aber der angezeigte Name blieb der der Textfassung. Jetzt folgt der
  Name dem Pfad.
- **C. »Sicherheit · 10 gesperrt« (Prüfer).** Beweislauf-Chat: 9 Aufrufe von belege.py, gesperrt nur
  wegen der Anführungszeichen um Interpreter und Skript (falsch, behoben in 258), und `echo hello`
  (richtig). Wiederholung (10): `; echo "exit=$?"`, `ls … && file … | od`, `; ls`, `cd … &&`,
  `2>"….err"`, `python -c exec(…)`, `ls -la`, `python -X dev …` richtig; `… 2>&1` allein falsch
  (jetzt erlaubt). Ursache des Herumprobierens: `belege.py pruefen` endete bei einem PDF stumm mit
  Code 4; jetzt sagt es, dass nur .xlsx/.xlsm/.docx/.md/.csv nachgerechnet werden und ein PDF mit
  `read` gelesen wird. Der Prüfer-Auftrag nennt das und verbietet `find`, `ls`, `;`, `&&`, `|`,
  `echo` ausdrücklich; die opencode-Freigabe erlaubt belege.py auch mit Anführungszeichen.

## 18. Beta 258: Vergleich zweier Quellen (streifen-widerspruch, win und mac)

Das Modell schrieb den falschen Satz nicht und verglich stattdessen richtig: »Laut Quartalsbericht …
4,35 Mio. Euro; in bericht.docx stehen abweichend 4,53 Mio. Euro.« Clef sah jede Stelle der jeweils
anderen Hälfte widersprechen; die Aussage wurde ein Widerspruch mit der Stelle aus bericht.docx
(dieselbe Quelle, die die Aussage nennt). Jetzt wird eine Aussage, die zwei oder mehr Quellen nennt,
an den Namen in Teile geschnitten (`belNamedParts`, vom einen Namen bis zum nächsten), und jeder Teil
an seiner eigenen Quelle gemessen: stehen alle Zahlen jedes Teils in seiner Quelle → belegt, Zitat
und `auch` je aus ihrer Quelle; stehen die Zahlen eines Teils nicht in seiner Quelle und sieht Clef
dort einen Widerspruch → Widerspruch mit der Stelle dieser Quelle (»Laut Quartalsbericht … 4,53;
in bericht.docx 4,35« zeigt die 4,35 aus dem PDF, S. 2).

Für die Abnahme: Rhapsody weigert sich, den falschen Satz zu schreiben (beide VMs, 257 und 258). Ein
Widerspruch mit 4,35 im Zitat entsteht nur, wenn die Antwort dem Quartalsbericht 4,53 zuschreibt; der
Fall braucht eine Antwort, die das tut, oder er prüft stattdessen, dass der richtige Vergleich
»belegt« ist.

## 19. Beta 260: der Vergleich blieb »ohne Beleg« (streifen-vergleich, mac und win)

- **Ursache 1 (beide VMs):** doc2md gibt nur die Pfade seiner Textfassungen aus; zwei Pfade zusammen
  hatten über 80 Zeichen und wurden eine Quelle »quartalsbericht.pdf« (Name aus dem Befehl). Sie
  stand an derselben Stelle der Aussage wie die Textfassung des PDFs, nahm deren Teil und enthielt
  keine Zahl: der Teil fiel durch, die Aussage blieb »ohne«. Jetzt zählen von einer Shell-Ausgabe
  nur Zeilen, die keine bloßen Pfade und keine Ordnerliste sind (ab 80 Zeichen, mit Wörtern); und
  mehrere Quellen, die an derselben Stelle genannt sind, bilden einen Teil – es zählt die, deren
  Text die Zahlen hat.
- **Ursache 2 (mac):** der Satz nannte auch den Unterschied (»also 0,18 Mio. Euro mehr«), der in
  keiner Quelle steht. Eine Zahl, die der Unterschied (oder die Änderung in Prozent) zweier anderer
  Zahlen der Aussage ist, wird beim Vergleich nicht in einer Quelle gesucht (`belDerived`; von
  a − b = c gilt nur das kleinste als errechnet).
- Test aus den echten Sätzen und Texten beider VMs (doc2md-Ausgabe, Zeilennummern von `read`).


## 20. Viele Aussagen, Unterstreichungen, Export (Branch `feat/belege-gross`, 21.12.2026)

Betreiber: »mach alles«. Gebaut:

- **Ehrliche Abdeckung:** bis **30 Aussagen** je Antwort (vorher 8) und je geschriebenem Bericht; die
  Router-Aufrufe in Paketen von höchstens 8 Einträgen, höchstens 4 gleichzeitig, in den 20 s nach der
  Antwort (18 s für die Aussagen). Was bis dahin zurück ist, zählt; der Rest ist »nicht geprüft«
  (Eintrag `geprueft`/`gesamt`, Aussage `offen`). Popover: »N von M Aussagen geprüft« mit **»Alle
  prüfen«** – ohne Kostenfrage (nur Clef), »wird geprüft …«, eigene 60 s, was bleibt »nicht
  geprüft«; ein neuer Eintrag derselben Antwort (der neueste zählt). Die offenen Aussagen hält das
  Plugin maskiert im Speicher (letzte 20 Antworten des laufenden opencode); nach einem Neustart sagt
  das Popover »Die übrigen Aussagen lassen sich nicht mehr prüfen.«
- **Unterstreichungen in der Antwort:** Widerspruch rot gewellt, ohne Beleg orange gepunktet, belegt
  ganz schwach; Tooltip bei Maus oder Fokus (Status, Worte der Quelle, Link), Klick öffnet das
  Popover an der Stelle. Zuordnung über Buchstaben und Ziffern (Leerraum, Markdown, Groß/klein
  egal); nicht gefunden → keine Linie. Farben aus den Theme-Tokens (`--err`, `--warn`, `--ok`),
  Kontrast der Linien in allen 8 Themes hell/dunkel 4,5–11 : 1.
- **Popover für viele Befunde:** Filter-Chips oben, Probleme offen, »belegt« und »nicht geprüft« nur
  als Zahl bis zum Chip; Befunde nach Quelldatei gruppiert, Aussagen eines geschriebenen Berichts
  unter dieser Datei mit Fundstelle; höchstens 60 gezeichnet, »Weitere anzeigen«; Klick bringt den
  Satz im Chat in Sicht. 500 Befunde: unter 150 ms.
- **Nach dem Speichern** steht der Link zur Datei (oder der Grund, warum nicht) im Blick, auch bei langer Liste (seit Beta 308).
- **Export:** »Als Tabelle speichern« → »Belege <Chat-Titel> <Datum>.xlsx« im Ordner des Chats (Go,
  ohne Python): Antwort, Zeit, Aussage, Status, Zitat, Quelle, Fundstelle, auch, Hinweis. Die Werte
  wie im Popover: das Belege-Protokoll hält Klartext, weil das Plugin die Platzhalter vor dem
  Schreiben auf dem Gerät zurückverwandelt; die Datei bleibt auf dem Gerät.
- **Aussagen in geschriebenen Berichten:** `.docx`, `.md`, `.txt`, `.pptx`, `.pdf` der Runde (nicht
  unter `.opencode`, kein Prüfbericht, keine Datei, die die Runde auch gelesen hat; höchstens 3)
  werden auf dem Gerät gelesen (doc2md), mit der Antwort in einem Vault-Aufruf maskiert und wie die
  Antwort gegen die Quellen der Runde geprüft. Fundstelle: Abschnitt (Überschrift) oder Absatz,
  »S. n« im PDF, »Folie n« im pptx. Eine geschriebene `.xlsx` behält die Rechenprüfungen und gibt
  zusätzlich ihre Zahlen als Aussagen (`belege.py zellen`): Zeilentitel (erste Textzelle links) +
  Spaltentitel (erste Textzelle darüber) + Wert, Größe oder Währung eines Titels hinter dem Wert –
  »Personal Betrag: 1.200 Tsd. €«, Fundstelle »Blatt!B6«, höchstens 200 Zellen. Export und die
  kommentierte Kopie des Prüfers (`annotieren` mit `blatt`/`zelle`) zeigen sie ebenso.
- **Zwei Korrekturen aus Beta 257:** der Punkt neben »Antwort 1 · 16:31« ist wieder ein Punkt
  (`.popup button span` streckte ihn zum Balken); der Knopf »Belege« zeigt Orange mit Rahmen und
  hellem Grund wie Rot (vorher nur die Schrift).

**Kosten neu geschätzt** (Grundlage Abschnitt 4: Clef 0,038 $/Mio., ~140 Token je Passage, je
Router-Aufruf ~300 Token Anweisung):

| | Annahme | je Nutzung | Anteil | Plus im Mittel |
|---|---|---|---|---|
| Antwort ≤ 8 Aussagen | wie bisher, 1–2 Aufrufe mehr | ~0,013 ct (+4,6 %) | 85 % der Antworten mit Quellen | |
| Antwort mit 9–30 Aussagen | ~75 Passagen, ~10 Aufrufe, ~15 k Token | ~0,05 ct (+19 % dieser Antwort) | 15 % | |
| Standard, Aussagen zusammen | | ~0,016 ct je Antwort mit Quellen | 45 % | **+2,6 %** |
| Geschriebene Berichte | im Mittel 15 Aussagen, ~7 k Token | ~0,025 ct | ~10 % der Runden | **+0,9 %** |
| »Alle prüfen« | Rest einer langen Antwort | ~0,03 ct | selten | **+0,2 %** |
| Dateien (Skript) | unverändert | | | **+0,1 %** |
| Detailprüfung | unverändert | | | **+1,4–2,9 %** |
| **Summe** | | | | **+5,2–6,7 %** |

Die Grenze von 10 % hält; die Detailprüfung bleibt der größte Posten.

Abnahme: neuer Fall `bericht-viele` in »kurz« (erfundener `jahresbericht.md` mit 40 Kennzahlen):
»30 von 40«, »Alle prüfen«, danach ganz geprüft, Tabelle im Ordner des Chats.

## 21. Korrigieren lassen, Prüfungen nebeneinander, Vorprüfung (Branch `feat/belege-korrigieren`, 21.12.2026)

- **Laufende Prüfung bleibt:** Beginnt ein neuer Zug, während die Prüfung der Antwort davor noch
  läuft, bricht sie nicht mehr ab (bisher blieb die Antwort »nicht geprüft«). Sie endet im
  Hintergrund in ihren eigenen Zeitgrenzen (20 s gesamt, 18 s Aussagen); die Prüfung des neuen Zuges
  läuft daneben. Je Chat eine Menge laufender Prüfungen statt einer; Einträge und »Alle prüfen«
  bleiben je Antwort (`messageID`) getrennt.
- **Vorprüfung auf dem Gerät, Schattenbetrieb:** Vor »stuetzt« rechnet das Plugin aus, ob die
  Aussage ohne Router als belegt gälte (`belVorpruefung`): wörtlich (`belVerbatim`) oder fast
  wörtlich (ähnlichster Satz der Stelle ≥ `BEL_NEAR` 0,92) und alle Zahlen, Daten, Uhrzeiten gleich
  (`belGuard` in beide Richtungen). Nur diese Richtung – nie »ohne« oder »Widerspruch«. In diesem
  Stand ändert sie **nichts**: der Router wird gefragt wie bisher, der Status bleibt seiner. Je
  Eintrag nur Zähler `vorpruefung: {geprueft, waere_belegt, uebereinstimmung, abweichung}`
  (Übereinstimmung = Gerät »belegt« und Endstatus belegt; nicht beantwortete Aussagen zählen nicht),
  keine Texte. Aus den Zählern der Abnahmen und des Betriebs folgt, ob die Vorprüfung später Router-
  Aufrufe sparen darf.
- **»Korrigieren lassen«** im Popover »Belege«, sichtbar, wenn die neueste Prüfung der letzten Antwort
  mindestens einen Widerspruch oder eine Aussage ohne Beleg hat. Zwei Wahlen: »Letzte Antwort und
  ihre Dateien« (Vorgabe) und »Alle Dateien des Chats« (Befunde aller Antworten, alle geschriebenen
  Dateien). Der Klick schickt eine Nachricht als Eingabe der Person über die Chat-Ansicht (`POST
  /api/session/<id>/prompt`, wie das Eingabefeld: PII-Schutz, Ordnersperre, Inhaltsprüfung gelten).
  Inhalt (`belFixText`, `setup/ui/belege.js`, höchstens 40 Befunde, Sätze ≤ 400 Zeichen): Befunde mit
  Satz, Status, beim Widerspruch das Zitat der Quelle mit Datei und Stelle, bei einer geschriebenen
  Datei deren Stelle; Regeln: Widerspruch → Wert aus der Quelle; ohne Beleg → selbst an den Quellen
  des Chats prüfen, sonst **entfernen** (Betreiber-Entscheidung); nie eine Quelle oder Zahl erfinden;
  nur diese Stellen ändern; Dateien nur als Kopie `<Name> (korrigiert).<Endung>` neben dem Original,
  nie überschreiben; danach eine kurze Liste der Änderungen. Der Zug danach wird wie jeder andere
  geprüft – die neue Antwort und die geschriebenen Kopien.
- Offen: im Terminal (TUI) gibt es den Knopf noch nicht.

## 22. Schnelle Prüfung: Herkunft aus Abfragen (Beta 279, Bank 22.12.2026)

Eine TAMBAS-Antwort nannte die Quelle einmal über der Tabelle (»Quelle: Abfrage H010DTA.WF«). Die
schnelle Prüfung meldete trotzdem alle 28 Zeilen und die »Auffälligkeiten« als »ohne Quellenangabe«.
Die Einstufung war rein statisch (Zahl im Satz → Aussage; Quellenangabe im Satz selbst?), Clef war
dabei nicht beteiligt. Seit Beta 279 gilt:

- Stehen alle Zahlen und Daten einer Aussage in dem, was der Chat gelesen oder abgefragt hat, gilt sie
  als »mit Quelle«. Dazu zählen Werkzeugergebnisse, Dateien und auch der Aufruf selbst, also die
  Bedingungen einer Abfrage. Gerundete Werte zählen (»~90,4 Mio.« zu 90.372.034,87), ebenso Jahre und
  Datumsangaben in Datenbankform (»20261221«). Mindestens eine Zahl muss aussagekräftig sein (ein Jahr,
  eine Kommazahl, eine Größenangabe oder ≥ 100); kleine Zahlen allein beweisen nichts. Der Abgleich
  läuft nur auf dem Gerät, ohne Router.
- Sätze ohne Zahl, Datum oder Namen fragt die schnelle Prüfung nicht mehr nach einer Quellenangabe
  (Methodenhinweise wie »nicht umgerechnet«); dafür fällt auch der Clef-Aufruf weg. »Gründlich prüfen«
  prüft sie weiter.
- Seit Beta 280 gilt auch eine **gezeigte Rechnung** als »mit Quelle«, etwa »(2.600 − 2.500) / 2.500 = 4 %«,
  wenn mindestens ein eingehender Wert aussagekräftig in den Quellen steht. Ihr Ergebnis nach »=« ist das
  eigene des Modells; nachgerechnet wird es nur bei »Gründlich prüfen«. Weitere Eingangswerte dürfen
  Ergebnisse früherer Rechnungen derselben Antwort sein. Eine Summe ohne gezeigte Rechnung, die nicht in
  den Quellen steht, bleibt »ohne Quellenangabe«. Der Skill »recherche« wird seit Beta 280 tatsächlich
  installiert; vorher fehlte er, obwohl der Systemtext auf ihn verweist.
- Seit Beta 281 (nach der Kurzabnahme von 280): eine **Kette** von Ergebnissen (»= 1,01 = 101 %«) gehört zum
  Ergebnis; die **Einheit aus dem Spaltenkopf** zählt (»2.600 Tsd. €« gegen die Zelle 2600, wenn die Quelle
  »Tsd.« nennt); ein **Prozentwert gegen den Anteil** (»48 %« gegen 0,48). Eine Aussage, die sich selbst
  als **Schätzung** ausweist (»geschätzt«, »Schätzung«, »vermutlich«, »angenommen«, »ohne Quelle«), zählt nie
  aus dem Gelesenen als »mit Quelle« (win-test 280: »etwa 80 Tsd. €« traf zufällig eine Zelle 80).

**Nachtrag 23.12.2026 (Beta 287):** Ist »In diesem Chat prüfen« aus, zeigt der Chat keine Unterstreichungen, auch wenn es Befunde gibt; der Punkt
unter der Antwort bleibt und öffnet sie. Beim Einschalten sind sie wieder da. Eine danach von Hand geprüfte Antwort zeigt ihre
Unterstreichungen. Zeilen, die nur Dateien nennen (auch Bilder, »a.svg · PNG«), zählen nicht als Aussage.

**Nachtrag 23.12.2026 (Beta 292):** Auch Ansichten werden geprüft: jede Zeile einer gezeigten Tabelle, Liste oder eines Diagramms wie eine
Tabellenzeile, dazu Texte und fest eingetragene Kennzahlen (`belViewLines`). Formulare, Entwürfe und gerechnete Werte nicht. Bis Beta 291 galten
Ansichten als Codeblock, unter 40 Zahlen stand »Nichts zu prüfen« (mac-test, bericht-viele). Dateien, die die Antwort selbst erzeugt hat, sind
bekannt und nicht mehr »Quelle nicht gelesen«.

## 23. Eine Form für Quellenangaben (Beta 317, Betreiber 28.12.2026)

Anlass: Die Herkunft stand mal in Klammern, mal als Link, mal nur am Ende; `[1]` verstand die Prüfung nicht. Der Betreiber will eine
einheitliche Form wie in einem wissenschaftlichen Text, nach dem Vorbild des ersten Brain Agent, hinter **jeder** Aussage:
`[Quelle: <Datei>, <Stelle>]`, bei Webseiten `[Quelle: <Titel>, <Adresse>]`.

- **Kein wörtliches Zitat.** Zuerst war eines verlangt (5–25 Wörter). Der Betreiber: Dass Worte in der Quelle stehen, sagt ohne Modell
  nichts darüber, ob sie die Aussage stützen. Gemessen kostete das Zitat 29 % der Antwortlänge (Lyric). Ein mitgeliefertes Zitat wird
  weiter gelesen und zum Finden der Stelle benutzt.
- **Wo die Regel steht:** im Systemtext jedes Chats (`SOURCES_NOTE`) und als Hinweis an jedem gelesenen Inhalt (`BEL_SOURCE_HINT`).
  Der Skill »recherche« ist aufgelöst (das Modell entscheidet, ob es ihn lädt; Regeln für Quellen müssen immer gelten); die Kopie auf
  den Geräten wird entfernt (`OFFICE_MOVED_SKILLS`).
- **Schnelle Prüfung:** ob eine Quelle genannt ist und ob sie gelesen wurde (`belCheckCitation`: gelesen / ungelesen / offen). Kein Urteil:
  nur genannte Quellen geben weder Unterstreichung noch grünen Punkt (Stufe `cited`). Ob die Quelle die Aussage stützt, sagt nur
  »Gründlich prüfen«.
- **Passende Stelle** (`belFindPlace`): Die App sucht zu den Worten vor der Angabe den passenden Satz, zuerst an der genannten Stelle, auf
  dem Gerät. Passt keiner deutlich, zeigt sie keinen. Gegen 524 wörtliche Zitate gemessen: 397 richtig, 25 ein anderer Satz, 102 keiner.
- **Anzeige:** kleine Nummern, vom Browser gezählt, nie vom Modell. Klick: Karte mit Datei, Stelle und passendem Satz; »Im Dokument
  zeigen« öffnet die gelesene Datei dort, gelb markiert (PDF: die Seite wird gesucht). Gezeigt werden nur Dateien, die die Prüfung als
  gelesen vermerkt hat (`belSource`). Kopierter Text trägt »(Datei, Stelle)« statt der Nummer.
- **Kein Nachbessern durch das Modell** (im ersten Brain Agent führte das zu erfundenen Zitaten): Lücken werden nur markiert.

**Messung** (sieben Aufgaben, je zweimal; Aussagen mit Quelle direkt dahinter): Lyric bisher 18 %, mit Zitat 77 %, kurze Form **82 %** bei
gleichen Kosten wie bisher (0,23 ct je Antwort; mit Zitat 0,35 ct). Fakten unverändert vollständig.
Rhapsody bisher 35 %, kurze Form **76 %** (0,60 statt 0,61 ct). Canto bisher 5 %, mit Zitat 34 %, kurze Form **43 %** (Tabellen vollständig,
Vertragsvergleich nur 14 %; ein Lauf mit Excel endete am Zeitlimit ohne Antwort). Alle gesuchten Fakten waren bei beiden enthalten.

**Nachbesserung (Beta 318, Befunde der Gegenproben auf beiden VMs):**
- Eine Datei gilt als gelesen, wenn ein lesender Befehl sie nennt und etwas ausgibt, auch im Skript in Anführungszeichen
  (`python -c "… load_workbook('plan.xlsx')"`) oder in einem Skript, das der Chat vorher schrieb (`belCommandDocs`, `belChatFiles`). Auflisten,
  Verschieben und Fehlausgaben zählen nicht. Die Karte öffnet sie über `deps.place`.
- Mehrere Quellen in einer Klammer werden getrennt (`belCitationSplit`, gleich in `chatmd.js`), jede bekommt eine Nummer. Eine Webadresse, die auf
  `.html` endet, ist keine Datei.
- Ein PDF, das das Modell direkt liest, gibt Seite und passende Stelle (der Text kommt vom Gerät; vorher »offen« ohne Stelle).
- Prüfbericht und geprüfte Kopien sind eigene Dateien der App, keine ungelesene Quelle (`belOwnProduct`), solange der Satz keine eigene Zahl nennt.
- Tabellen: Die passende Zeile zählt auch mit dem Maßstab aus der Kopfzeile (»1.200 Tsd. €« – 1200) und mit Anteilen (»48 %« – 0,48).
- Nachgerechnet an 41 aufgezeichneten Antworten mit 551 Quellenangaben: zwei Meldungen »nicht gelesen«, beide berechtigt (falsch abgeschriebene Adresse).

**Beta 319:** Bei Tabellendateien ist nur eine Zeile mit Zellen eine »Passende Stelle«, nach `excel.py --analyse` nur eine aus der Datei übernommene
Zeile (`belAnalysisRows`); Summen, Gruppen und Programmmeldungen nie. Lieber keine Stelle als eine, die nicht in der Datei steht. Nennt das Modell die
Textfassung, zeigt die Karte den Namen des Originals (`wie` hält den geschriebenen Namen). Die Nummern haben keinen `title` mehr (macOS zeigte ihn über
der Karte), nur `aria-label`.

**Beta 320:** Das Popover »Belege« gruppiert nach der zitierten Quelle und nennt Seite oder Stelle, weitere Quellen stehen als »auch: …«; Aussagen, deren
Werte im Gelesenen stehen, ohne dass eine Quelle genannt ist, stehen unter »Aus den gelesenen Unterlagen« (vorher »Ohne Quelle« neben »mit Quelle«). »Als
Tabelle speichern« füllt Quelle, Fundstelle und Status ebenso. Der Prüfbericht als Quelle ist nie »nicht gelesen«. Aus Webseiten zeigt die Karte Text ohne
Markdown (`belWebText`). Nennt das Modell einen Hinweis der App als Quelle (»Systemhinweis …«), fällt die Angabe weg. Fettdruck gilt auch über Links,
Code und Nummern hinweg (`chatmd.js`).

**Beta 321:** Aussagen mit Quelle sind nicht mehr klickbar (ohne Unterstreichung öffnete ein Klick in den Text das Popover); Aussagen ohne Quellenangabe
und mit nicht gelesener Quelle öffnen es weiter. Der Hinweis an »ohne Quellenangabe« sagt nur noch, dass die Antwort keine Quelle nennt. Aus Absätzen über
400 Zeichen zeigt die Karte den Teil mit den meisten Zahlen und Worten der Aussage, Ausgelassenes als »…« (`belShort`).

**Beta 322:** Liest ein lokales Modell ein PDF direkt mit `read`, bekommt es dessen Text (`piiFileParts` mit `local`, docs/pii-schutz.md 4.1.1). Seit der
Systemtext nicht mehr »lade zuerst den Skill« sagt, endete der Abnahmefall `streifen-canto` öfter ohne Antwort. Aus Webseiten zeigt die Karte keine
Fußnotenzeichen (»\[7\]«) mehr; beginnt der Ausschnitt mitten im Satz, steht »…« davor.

**Beta 323:** Die passende Stelle muss dieselbe Zahl nennen oder eine gerundete (halbe letzte Stelle, höchstens 2 %: `belPlaceFact`). Vorher galt auch die
nächste (±1 in der letzten Stelle, `belSameNumber`): Zu »Bonitätsprüfung, 4 Bankarbeitstage« erschien »Sicherheiten … 3 Bankarbeitstage«. Liegt der beste
Satz nur knapp daneben, zählt ein anderer nur, wenn alle Zahlen stimmen, sonst zeigt die Karte keinen. An den aufgezeichneten Antworten (559 Angaben)
ändern sich 17 Stellen: falsche Nachbarsätze werden richtig oder fallen weg, einzelne richtige Teilbelege fallen auch weg (466 → 456 Stellen). Die schnelle
Prüfung und »Gründlich prüfen« rechnen wie bisher. Anführungszeichen in einem Titel bleiben paarweise (`belUnquote`), ein Ausschnitt, der auf einer Webseite
klein beginnt, trägt »…« davor.
