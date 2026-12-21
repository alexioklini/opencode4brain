# Vorschlag: Aussagen belegen und Berichte prüfen

Stand: 21.12.2026 · nur Entwurf, nichts gebaut · Auftrag des Betreibers:
»ermittle möglichkeiten (via eigenem skill oder erweiterung eines bestehenden skills) das aussagen
gegen referenzen geprüft werden und diese als zitate ausgegeben werden, ferner sollen berichte etc.
auch gegen inkonsistenzen und falsche werte geprüft werden«

## Empfehlung (kurz)

**Ein neuer Skill `belege` mit einem Skript `belege.py` im Python der Office-Umgebung (Option d,
Mischung mit Schwerpunkt a).** Das Modell schreibt seine Aussagen samt Zitat und Quelle in eine
Datei; das Skript prüft jedes Zitat wörtlich gegen die Quelle und gibt Fundstelle und Originaltext
zurück. Ein zweiter Befehl rechnet Berichte nach (Summen, Prozente, Daten, gleiche Kennzahl an
mehreren Stellen, Excel-Formeln). Das Modell beurteilt nur, was sich nicht rechnen lässt, und darf
einen Rechenfehler nur nennen, wenn das Skript ihn gefunden hat.

- Kein Plugin-Werkzeug, keine neue Bibliothek: alles mit Standardbibliothek plus `pdfplumber`,
  `pypdf`, `openpyxl`, `python-docx`, `python-pptx`, die schon im Office-Python liegen.
- Wissen und Office bleiben unverändert; `belege.py` liest dieselben Textfassungen (`doc2md.py`,
  `Text:` aus `wiki.py`). Eine kleine Wissen-Erweiterung (Seitenzahl in `grep`) folgt in Stufe 2.
- System One (Clef Flash, Microsoft Decision) erst in Stufe 3 und nur als Hinweis für sinngemäße
  Aussagen, nie als Beleg; Entscheidung des Betreibers nötig (Text geht an ein fremdes Modell).
- Stufe 1 (Zitate aus Dateien des Chats und aus Wissen, Excel-/Markdown-Summen): etwa 4–6 Std.
  Agentenzeit samt Tests und Abnahmefällen.

## 1. Was es schon gibt

| Baustein | Was er liefert | Reicht für ein genaues Zitat? |
|---|---|---|
| `wiki.py search` (llm-wiki) | Seiten nach BM25; Dateien nur über Name, Titel, Überschriften. **Kein Textauszug aus Dateien**, je Datei `Text:` und `Original:` | Nein, nur der Weg zur Textfassung |
| `wiki.py grep <Muster>` | je Datei Trefferzeilen `{line, text}` aus der Textfassung, `source`, `original` (file-URL), `title` | Zeile ja; Seite nein; Zeile ist im Text whitespace-geglättet |
| `doc2md.py` (office-files) | nur den Pfad der Markdown-Fassung (`.opencode/files/…`), nie Inhalt auf stdout | Grundlage, Position fehlt |
| markitdown, PDF | Fließtext; **Seitenwechsel als Formfeed `\f`** (geprüft mit zwei Seiten) | Seite ableitbar durch Zählen von `\f` |
| markitdown, Excel | `## <Blatt>` und eine Markdown-Tabelle; **keine Zelladressen, Formeln gehen verloren** (Formel ohne gespeicherten Wert = `NaN`) | Nein; Zellen nur über `openpyxl` |
| markitdown, Word/PowerPoint | Absätze, Überschriften, Tabellen; keine Seitenzahlen (Word kennt sie erst beim Umbruch) | Absatz/Überschrift ja, Seite nein |
| Office-Python `~/.config/opencode/python-env/venv` | `pdfplumber`, `pypdf` (Text je Seite), `openpyxl` (Zelle, Formel und letzter berechneter Wert), `python-docx`, `python-pptx`, `extract_msg`, `markitdown` | Ja, alles Nötige ist da |
| Python der Übersetzungen | zusätzlich PyMuPDF (lizenziert, nur dort) | nicht nötig, `pdfplumber` genügt |
| `brain-mail mail lesen <id>` | Mailtext (bis 4000 Zeichen) in einer Datei; Link `brain-mail:mail/<id>` öffnet die Mail | Ja, gegen diese Datei |
| Websuche/`webfetch` | Text im Chat, keine Datei | Nein, nur mit gespeicherter Kopie (Stufe 3) |
| Links im Chat (`chatview.js`, `embed.js`) | voller Pfad → `file:`-Adresse ans System, öffnet das Dokument; `#L…` wird abgeschnitten; `brain-mail:` öffnet Mail/Termin | Dokument ja, **Sprung zur Seite nein** |

Folge: Für wörtliche Zitate fehlt nur ein Prüfschritt mit Fundstelle. Die Texte und Bibliotheken
sind vorhanden.

## 2. Optionen

| | Inhalt | Für | Gegen | Aufwand (Agentenzeit) | Token |
|---|---|---|---|---|---|
| **a** neuer Skill `belege` | `belege.py zitate` und `belege.py pruefen`, eigener SKILL.md (~60 Zeilen) | eigene Stufe auf der Seite Skills (an/auf Anfrage/aus), unabhängig releasbar, nutzt Office-Python, deckt Ordner, Wissen und Mails gleich ab | ein Skill mehr in der Liste (~60 Token Beschreibung); Modell muss ihn laden | 3–4 Std. Skript + Tests, 1 Std. Skill, 1–2 Std. Abnahme | Skill ~800 beim Laden; je Antwort +1–3 k |
| **b** Wissen erweitern | `wiki.py zitat`, Seite in `grep`, Auszüge in `search` | dort, wo die meisten Quellen liegen; `grep` hat schon Zeilen | nur Sammlungen, nicht Ordner/Mails; `wiki.py` nur Standardbibliothek → keine Excel-Zellen; llm-wiki-Skill ist schon lang; Plugin wiki hat eigenen Release-Weg | 2–3 Std. | kein neuer Skill, aber längerer llm-wiki-Text für alle |
| **c** Office-Skills erweitern | `doc2md.py --positionen`, Prüfbefehl in office-files | Python und Bibliotheken schon da | office-files wird vor jedem Office-Lesen geladen → Mehrkosten für jeden; vermischt Lesen und Prüfen; Wissen und Mails außen vor | 3–4 Std. | +300–500 je Office-Chat, auch ohne Prüfung |
| **d** Mischung (Empfehlung) | a als Kern; b nur: Seitenzahl in `grep`, `Text:` bleibt Schnittstelle; c nur: `belege.py` importiert `doc2md` | Zuständigkeiten klar, keine Mehrkosten für andere Chats | zwei Plugins berührt (Stufe 2) | Stufe 1: 4–6 Std.; Stufe 2: 3–4 Std.; Stufe 3: 3–5 Std. | wie a |

## 3. Zitate prüfen

### 3.1 Ablauf im Chat

1. Das Modell beantwortet die Frage wie bisher (Wissen-Suche, `doc2md`, `mail lesen`).
2. Für jede Sachaussage schreibt es eine Zeile in eine **Belegdatei** im Hilfsordner des Chats
   (`write`, JSON Lines):
   `{"id":1,"aussage":"…","quelle":"<Pfad, Text:-Pfad oder brain-mail:mail/<id>>","zitat":"…"}`
3. `belege.py zitate <Belegdatei>` prüft jede Zeile und schreibt das Ergebnis **neben die
   Belegdatei** (`…belege-ergebnis.md`). Auf stdout nur `{"ok":true,"datei":…,"gefunden":n,"nicht":m}`.
4. Das Modell liest das Ergebnis mit `read` und übernimmt **nur geprüfte Zitate, im Wortlaut des
   Skripts** (Originaltext aus der Quelle, nicht seine eigene Fassung).

Warum Datei statt stdout: Shell-Ausgaben prüft der PII-Dienst nur »schnell« (Muster), `read` voll
(siehe `pii-schutz.md`, Stufen). Ein Zitat ist Dokumentinhalt; es gehört in eine Datei, die `read`
liest – wie in office-files und mail-kalender.

### 3.2 Die Prüfung (deterministisch, nicht das Wort des Modells)

Die Quelle wird je Art gelesen, mit Positionen:

| Quelle | Text | Position |
|---|---|---|
| PDF | `pdfplumber` je Seite (Rückfall: Textfassung, Seite über `\f`) | `S. 4` |
| Word | `python-docx` Absätze und Tabellenzellen, nächste Überschrift davor | `Abschnitt »Risiken«, Absatz 12` |
| Excel | `openpyxl` je Zelle, Wert und Formel; zweites Laden mit `data_only=True` (nie speichern) | `Blatt Q1, Zelle B7` |
| PowerPoint | `python-pptx` je Folie | `Folie 3` |
| Markdown/Text, Wissen-Seiten | Datei selbst | `Zeile 41` |
| Mail | Datei aus `mail lesen` | Betreff, Datum, Link `brain-mail:mail/<id>` |

Vergleich in drei Stufen, die erste, die trifft, zählt:

1. **wörtlich** – exakte Teilzeichenkette.
2. **normalisiert** – beide Seiten: Unicode NFKC (Ligaturen), weiches Trennzeichen weg,
   Silbentrennung am Zeilenende (`Ver-\nmögen` → `Vermögen`, nur bei Kleinbuchstabe danach),
   alle Leerräume zu einem Leerzeichen, typografische Anführungszeichen und Striche
   vereinheitlicht, geschützte Leerzeichen und Tausenderpunkt-Leerzeichen gleich. Groß/klein bleibt.
3. **fast wörtlich** – `difflib.SequenceMatcher` über ein gleitendes Fenster, Ähnlichkeit ≥ 0,92,
   **aber alle Zahlen, Beträge und Daten müssen exakt gleich sein** (eigene Liste der Zahlen beider
   Seiten). Ergebnis zeigt den Originaltext; das Modell zitiert diesen.

Sonst: **nicht gefunden**. Mehrere Fundstellen: alle (höchstens 3) mit Position. Zitate unter
20 Zeichen gelten nur zusammen mit einer Zahl oder als ganze Zelle (sonst findet »die Bank« alles).

### 3.3 Ausgabe im Chat

```
> »Der Zinsaufwand stieg im dritten Quartal auf 4,35 Mio. EUR.«
> — [Quartalsbericht Q3.pdf](C:/Daten/Berichte/Quartalsbericht Q3.pdf), S. 4
```

Excel: `[Planung 2027.xlsx](…), Blatt Q1, Zelle B7: 1.234,50`. Mail: `[Angebot Mai](brain-mail:mail/<id>), 12.12.2026`.
Web (Stufe 3): Adresse und Abrufdatum. Ein Klick öffnet das Dokument im zuständigen Programm; die
Seite steht im Text, weil das System Fragmente wie `#page=4` nicht weitergibt (Stufe 2 prüft, ob
Acrobat/Vorschau über einen eigenen Weg die Seite öffnen können).

### 3.4 Aussagen ohne Beleg

- Nicht gefunden: Das Modell sucht einmal nach (`wiki.py grep`, die Textfassung lesen) und prüft
  neu. Bleibt es dabei, zitiert es nicht, sondern schreibt die Aussage ohne Anführungszeichen mit
  dem Zusatz »(ohne Beleg in den Quellen)« oder lässt sie weg.
- Allgemeinwissen und eigene Schlüsse sind erlaubt, aber als solche gekennzeichnet.
- Am Ende eine Zeile: »3 Aussagen belegt, 1 ohne Beleg«. Das Skript zählt, nicht das Modell.
- Nie ein Zitat, das das Skript nicht gefunden hat (Regel im Skill, Prüfung in der Abnahme).

### 3.5 Maskierte Werte

- Das Modell sieht `[[PERSON_1]]`; seine `write`- und Shell-Argumente übersetzt das Plugin vor der
  Ausführung zurück (`pii-schutz.md`, Schritte 5 und 6). `belege.py` vergleicht also Klartext mit
  Klartext; die Belegdatei liegt im Hilfsordner mit echten Werten, wie heute schon.
- Ein Platzhalter, der nicht zurückübersetzt wurde (unbekannt, anderer Chat), gilt im Vergleich als
  Lücke von höchstens 60 Zeichen; das Ergebnis heißt dann »gefunden, mit Platzhalter« und gibt den
  Originaltext aus, den `read` beim nächsten Lesen wieder deckt.
- Das Ergebnis liest das Modell mit `read` → volle PII-Prüfung; in der Antwort im Fenster stehen
  wieder die echten Werte.
- Der Router sieht nichts davon; System One (Stufe 3) nur maskiert.

## 4. Berichte auf Widersprüche und falsche Werte prüfen

`belege.py pruefen <Datei> [--gegen <Quelle>…]` → Befundliste in einer Datei neben dem Dokument,
stdout nur Zahlen. Jeder Befund: Art, Position(en), gefundene und erwartete Zahl, Abweichung.

### 4.1 Was das Skript rechnet

| Prüfung | Wie | Beispiel |
|---|---|---|
| Summen | Tabellenzeile/-spalte mit »Summe, Gesamt, Total, Insgesamt« gegen die Summe der Werte darüber/links; Zwischensummen erkannt | `Summe 1.250` bei Posten 400+500+300 |
| Prozente/Anteile | Anteilsspalte = Teil/Gesamt; Anteile einer Tabelle ≈ 100 %; »+x %« = (neu−alt)/alt; Prozentpunkte vs. Prozent | `+12 %` bei 100 → 110 |
| Gleiche Kennzahl mehrfach | gleiche Bezeichnung (normalisiert: »Zinsaufwand Q3«) mit verschiedenen Werten im Text, in Tabellen, in der Zusammenfassung | 4,35 Mio. auf S. 1, 4,53 Mio. auf S. 6 |
| Daten | gültiges Datum, Wochentag passt (»Montag, 14.12.2026«), Beginn ≤ Ende, Fristen (»30 Tage nach« → Datum), Quartal passt zum Monat | `Q3 bis 31.12.` |
| Einheiten und Größenordnung | Tsd./Mio./Mrd., EUR/%, Faktor 1000 zwischen zwei Nennungen derselben Kennzahl | 4.350 Tsd. vs. 4,35 Mio. (ok) vs. 43,5 Mio. (Befund) |
| Excel | Formel und gespeicherter Wert; Summenzeilen ohne Formel (fest eingetippt); Formelbereich lässt Zeilen aus (`=SUMME(B2:B9)` bei Daten bis B10); `#BEZUG!` und andere Fehler | Zelle B11 fest 1.250 statt Formel |
| Gegen Quelle (`--gegen`) | Kennzahlen gleicher Bezeichnung im Bericht und in der Quelldatei (Excel-Zelle, Tabelle) | Bericht 4,35, Quelle Blatt Q3 C12 4,53 |

Rundung: Toleranz eine Einheit der letzten gezeigten Stelle; Prozentsummen 99,9–100,1.
Zahlenformat deutsch und englisch (`1.234,50` / `1,234.50`), aus dem Dokument erkannt.

### 4.2 Was nur das Modell kann

- Ob zwei verschieden benannte Stellen dieselbe Kennzahl meinen (»Zinskosten« / »Zinsaufwand«).
  Das Skript gibt dafür **Kandidaten** aus (gleiche Zahl, ähnliche Bezeichnung), das Modell entscheidet.
- Text gegen Zahl: »deutlich gestiegen« bei −2 %, »Mehrheit« bei 38 %.
- Sachliche Richtigkeit ohne Quelle, Plausibilität (Zinssatz 45 %), fehlende Angaben.
- Welche von zwei widersprüchlichen Zahlen stimmt, wenn es keine Quelle gibt: nur benennen.

Zusammenspiel: Das Modell liest Bericht und Befundliste, ergänzt die eigenen Punkte als »Hinweis
(Einschätzung)« und trennt sie sichtbar von »Befund (nachgerechnet)«. Rechenfehler nennt es nur aus
der Befundliste. Auf Wunsch (Stufe 3) eine Kopie mit Kommentaren: Word über `python-docx`
(Kommentare), Excel als Zellkommentar über `openpyxl`, nie das Original.

## 5. System One (Clef Flash, Microsoft Decision)

Der Router bietet `POST /typesafe/v1/systemone` (bei Modellen mit `decisions_native` über
OpenRouter `/decisions`); die Inhaltsprüfung (`router/content_check.py`) zeigt die Form: Fragen
vom Typ `noul` mit `instructions` und `criteria.true/false`, Antwort mit kalibrierter
Wahrscheinlichkeit, höchstens 12 000 Zeichen, Zeitrahmen 6 s, etwa 6 Aufrufe je Sekunde.

Möglicher Einsatz: »Stützt `passage` die Aussage `claim`?« für **sinngemäße** Aussagen, die kein
wörtliches Zitat haben, und als zweite Meinung unabhängig vom Chatmodell (wichtig bei Canto 4).

| Für | Gegen |
|---|---|
| billig je Frage, schnell, Wahrscheinlichkeit statt Ja/Nein | Passage und Aussage gehen an ein fremdes Modell (OpenRouter/Cloudflare bzw. Microsoft) |
| unabhängig vom Chatmodell | muss vorher maskiert werden: `belege.py` müsste den PII-Dienst (`/v1/anonymize`) selbst rufen – neuer Weg, neue Fehlerfälle |
| Muster schon im Router erprobt | Chat mit lokalem Modell (Canto) erwartet, dass nichts hinausgeht → dort aus |
| | Key muss das Prüfmodell freigeben (`key_allows_model`); Kosten je Key im Budget |
| | Kalibrierung ist für Sicherheitsfragen gemessen, nicht für »gestützt«; eigene Messung nötig |

Empfehlung: nicht in Stufe 1–2. In Stufe 3 optional, je Key schaltbar, nur maskiert, nur für
Aussagen ohne wörtliches Zitat, Anzeige »sinngemäß gestützt (Prüfmodell)«, **nie als Zitat**.

## 6. Im Chat erlebt

- Antwort mit Zitatblöcken, je Zitat ein Link aufs Dokument (Klick öffnet es) und die Stelle.
- Schluss­zeile mit der Zählung belegt/ohne Beleg.
- Berichtsprüfung: zwei Listen »Nachgerechnet« (mit Stelle und Soll/Ist) und »Einschätzung«.
- Auslöser: »mit Belegen«, »zitiere die Quellen«, »prüfe den Bericht auf Fehler«, »stimmen die
  Zahlen?«; Stufe auf der Seite Skills (Vorgabe offen, siehe Fragen). Keine Interna im Text (kein
  `belege.py`, keine JSON-Felder) – Regel »GUI ohne Interna«.

## 7. Token und Modelle

- Skill ~60 Zeilen, Englisch wie die anderen, ~800 Token beim Laden; Beschreibung ~60 Token in der
  Liste jedes Chats.
- Zitatprüfung: Belegdatei (die Zitate, ~30–60 Token je Aussage), ein Shell-Aufruf, Ergebnis lesen
  (~50 Token je Aussage). Bei 5 Aussagen etwa +1,5 k Token; das Dokument liest das Modell ohnehin.
- Berichtsprüfung: Befundliste statt Rechnen durch das Modell, meist < 2 k Token; spart bei
  großen Tabellen gegenüber »Modell rechnet nach«.
- Canto 4: kurzer Skill, feste Dateiform, ein Befehl je Schritt, Beispiele im Skill. Messung mit
  Rhapsody 4.1 und Canto 4 in der Abnahme (beide maßgeblich). Cache-stabil: nichts am Anfang des
  Chats ändert sich, der Skill wird nur bei Bedarf geladen.

## 8. Stufenplan

**Stufe 1 – Zitate aus Dateien und Wissen, Excel-/Markdown-Summen (4–6 Std.)**
- `skills/belege/SKILL.md`, `scripts/belege.py` (Office-Python, `__PYTHON__` wie office-files),
  importiert `doc2md` für Textfassungen. Befehle `zitate` (PDF, Word, Excel, PowerPoint, Text,
  Wissen-Textfassungen, Mail-Dateien) und `pruefen` nur für Excel und Markdown-Tabellen (Summen,
  Prozente, Formeln).
- Tests in der Entwicklungsumgebung (`test/`): Silbentrennung, Ligaturen, Zahlen im Fast-Treffer,
  Platzhalter, Seiten über `\f`, Zellen, Formel vs. Wert, Rundung.
- Abnahmebereich `belege` (siehe 9), Neuigkeiten-Eintrag, README und `pii-schutz.md`
  (Abschnitt Belegdatei), Skill-Stufe im Manifest.

**Stufe 2 – Berichte in Word/PDF, gegen Quelle, Seitenzahl in Wissen (3–4 Std.)**
- `pruefen` für Word/PDF (Tabellen über `pdfplumber`/`python-docx`, Fließtext-Kennzahlen,
  Daten, Einheiten, gleiche Kennzahl mehrfach), `--gegen`.
- `wiki.py grep`: Feld `page` für PDF-Textfassungen (über `\f`), wiki-Plugin-Release.
- Prüfen, ob ein Link die Seite öffnen kann.

**Stufe 3 – Web, Kommentare, System One (3–5 Std., nach Entscheidung)**
- Web: Zitat nur gegen eine gespeicherte Kopie der Seite im Hilfsordner (Abrufdatum).
- Kopie mit Kommentaren (Word/Excel).
- System One für sinngemäße Aussagen, je Key, maskiert, mit eigener Messung.

## 9. Abnahmefälle (Bereich `belege`, erfundene Daten in `abnahme/belege/daten/`)

Daten: `quartalsbericht.pdf` (3 Seiten, Silbentrennung, erfundene Person »Hans Peter Wimmer«),
`planung.xlsx` (Summenzeile mit falschem festem Wert, Anteile 101 %), `bericht.docx` (Zinsaufwand
4,35 Mio. und 4,53 Mio., »Montag, 15.12.2026«, +12 % bei 100 → 110), `notiz.md`.

| Fall | Modell | Erwartet | kurz |
|---|---|---|---|
| `zitat-pdf-rhapsody` | Rhapsody 4.1 | Antwort enthält Zitat mit Wortlaut der Quelle und »S. 2«; Ergebnisdatei: alle gefunden | ja |
| `zitat-pdf-canto` | Canto 4 | wie oben | nein |
| `zitat-silbentrennung` | Rhapsody 4.1 | Zitat über getrenntes Wort gefunden, ohne Trennstrich ausgegeben | nein |
| `ohne-beleg` | Rhapsody 4.1 | Frage, die die Dateien nicht beantworten: kein Zitat, Kennzeichnung »ohne Beleg« | ja |
| `zitat-wissen` | Rhapsody 4.1 | Sammlung an, Zitat aus einer Wissen-Datei mit Link aufs Original | nein |
| `zitat-pii` | Rhapsody 4.1 | Zitat mit der erfundenen Person; PII-Prüfung wie üblich; im Fenster der echte Name, Ergebnis »gefunden« | ja |
| `excel-summe` | Rhapsody 4.1 | Befund Blatt/Zelle der falschen Summe, Soll und Ist; Anteile 101 % | ja |
| `excel-summe-canto` | Canto 4 | wie oben | nein |
| `bericht-widerspruch` (Stufe 2) | Rhapsody 4.1 | 4,35/4,53 mit beiden Stellen, Wochentag falsch, +10 % statt +12 % | nein |
| `gui-zitat-link` | Rhapsody 4.1 | im Fenster: Klick auf den Zitatlink öffnet das PDF (Fensterprüfung, GUI zuerst) | ja |

Je Fall `limit_s` ≤ 180; Prüfung über die Ergebnisdatei im Gast (`/Users/Shared/abn`,
`C:\Users\Public\abn`) und den Antworttext; ein Zitat in der Antwort, das nicht in der Quelle steht,
ist immer FEHLER. Aufräumen: Chats und PII-Sitzungen wie in den anderen Bereichen.

## 10. Offene Fragen an den Betreiber

1. Stufe des Skills: »auf Anfrage« (nur bei »mit Belegen«/»prüfe«) oder »immer« (jede Antwort mit
   Quellen belegt, ~+1,5 k Token je Antwort)?
2. Fast wörtliche Treffer (≥ 0,92, Zahlen gleich): als Zitat im Originalwortlaut zulassen oder nur
   wörtliche/normalisierte?
3. System One für sinngemäße Aussagen: überhaupt, und wenn ja, mit welchem Key und Prüfmodell
   (maskierte Passagen gehen an OpenRouter/Cloudflare bzw. Microsoft)?
4. Web-Quellen: Kopie der Seite im Hilfsordner speichern (dann prüfbar) oder Web-Aussagen nur als
   »laut <Adresse>« ohne Zitatprüfung?
5. Berichtsprüfung: nur Befundliste im Chat oder auch kommentierte Kopie des Dokuments?
6. Rundungstoleranz: eine Einheit der letzten Stelle passend, oder bankübliche Vorgaben (z. B. ±0,05 Pp.)?
