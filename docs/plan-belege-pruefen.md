# Vorschlag: Aussagen belegen und Berichte prüfen

Stand: 21.12.2026 (2. Fassung nach Rückmeldung des Betreibers) · nur Entwurf, nichts gebaut.
Auftrag: »ermittle möglichkeiten (via eigenem skill oder erweiterung eines bestehenden skills) das
aussagen gegen referenzen geprüft werden und diese als zitate ausgegeben werden, ferner sollen
berichte etc. auch gegen inkonsistenzen und falsche werte geprüft werden«.
Rückmeldung: Mischvariante unklar; Cloud-Modell wie Lyric statt Canto (20–30 gleichzeitige
Nutzer); System One in Phase 1; weitere Einsatzgebiete; »muss wirklich alles von einem LLM geprüft
werden oder geht Clef nicht auch«.

## Empfehlung (kurz)

**Ein neuer Skill `belege` mit dem Skript `belege.py` (Office-Python) und ein neuer Router-Endpunkt
`POST /v1/belege-check` für System One. So wenig LLM wie möglich:**

| Schicht | Was | Warum |
|---|---|---|
| **Skript** `belege.py` (auf dem Gerät, kostenlos) | wörtliche Zitate finden (mit Seite/Zelle), Summen, Prozente, Daten, Einheiten, gleiche Kennzahl an mehreren Stellen, Excel-Formeln | rechnen und vergleichen ist exakt; kein Modell rät Zahlen |
| **System One** Clef Flash (über den Router, ~0,002 ct je Aussage) | »Stützt Stelle Y die Aussage X?« (gestützt / widerspricht / nicht erwähnt), »meinen beide Stellen dieselbe Kennzahl?«, »passt das Wort im Text zur Tabelle?« | Ja/Nein-Urteile über Text mit kalibrierter Wahrscheinlichkeit, 0,3–1 s, viele Fragen in einem Aufruf |
| **Lyric 4** (Cloud-Modell über den Router, nur bei Bedarf) | Plausibilität ohne Quelle (»Zinssatz 45 %?«), Vollständigkeit ohne Checkliste | braucht Weltwissen und freien Text; nur in der Berichtsprüfung, nur auf Anfrage |

- **Canto macht diese Arbeit nicht.** Das Chatmodell (welches auch immer) schreibt nur die Aussagen
  mit Quelle in eine Datei, ruft das Skript und übernimmt das Ergebnis. Die Prüfung läuft im Skript
  und im Router; ein Chat mit Canto belastet den M4 dadurch nicht mehr als heute.
- Ein Zitat erscheint nur, wenn das Skript es wörtlich gefunden hat. Eine sinngemäße Aussage bekommt
  »gestützt durch S. 4« nur, wenn Clef sie stützt **und** alle Zahlen und Daten der Aussage in der
  Stelle stehen (Skript); nie in Anführungszeichen.
- Texte gehen nur maskiert an den Router (Abschnitt 3.3); keine neue Bibliothek, kein Plugin-Werkzeug.
- Phase 1 (Zitate, sinngemäße Aussagen mit Clef, Excel-/Markdown-Summen, Endpunkt): **7–10 Std.
  Agentenzeit** samt Tests und Abnahmefällen.
- Kosten: auf Anfrage im Mittel **+3–5 %** der Chatkosten, »immer« **+20–25 %**; je Nutzung ~0,15 ct
  (Abschnitt 2).

## 1. Was es schon gibt

| Baustein | Für Belege |
|---|---|
| `wiki.py grep` (llm-wiki) | Trefferzeilen aus Textfassungen mit `source`/`original`; Seite fehlt |
| `doc2md.py` (office-files), markitdown | Textfassung; PDF mit Seitenwechsel `\f`; Excel ohne Zelladressen und Formeln |
| Office-Python `~/.config/opencode/python-env/venv` | `pdfplumber`, `pypdf`, `openpyxl`, `python-docx`, `python-pptx`: alles für Seiten, Zellen, Formeln |
| `brain-mail mail lesen <id>` | Mailtext in einer Datei, Link `brain-mail:mail/<id>` |
| Links im Chat | voller Pfad öffnet das Dokument; Sprung zur Seite geht nicht (`#page` fällt weg) |
| Router `POST /typesafe/v1/systemone` | System One mit dem Key des Geräts; Fragen `noul`/`choice`/`score`, bis 1024 Fragen je Aufruf, State+Fragen ≤ 16 000 Token (Kontext 24–32 k); ar-sitzung `openrouter/cloudflare/clef-flash`, wpb `clef-flash` über cortecs |
| Router `/v1/content-check`, `/v1/shell-check` | Vorbild: Fragen im Router, Modell je Key, Ersatzmodelle, Zwischenspeicher nur als Hash, Log ohne Inhalt, Text kommt maskiert vom Gerät |
| Skripte, die den Router selbst rufen | `ue_ocr.py` (Übersetzungen), `markitdown_convert.py` (Wissen-OCR), `brain-mail` (Freigabeliste): lesen `llmrouter.url`, `llmrouter.key`, `nutzer.key` als Prozess; die Zugangsdaten-Sperre gilt nur für Werkzeugaufrufe des Modells |

## 2. Kosten

Grundlage: `GET /v1/usage/summary` (wie »Meine Kosten«), Key ar-sitzung, eigene Nutzerin, letzte
7 Tage: 467 Modellaufrufe, **0,035–0,059 ct (US-$) je Aufruf**, 14–37 k Token Eingang (fast alles
aus dem Cache), 290–690 Token Ausgang. Preise aus `setup/channels/stable.json` je Mio. Token:
Rhapsody 4.1 Eingang 0,15 $, Cache 0,003 $, Ausgang 0,60 $; Lyric 4 0,064 $ / 0,0035 $ / 0,386 $.
Clef Flash gemessen: 0,038 $ je Mio. Eingang, Ausgang 0 (600 Token = 0,0023 ct). 1 $ ≈ 0,92 €.
Annahme: eine Antwort mit Quellen = ~6 Modellaufrufe = **~0,28 ct** (Rhapsody).

| Fall | Zusatz je Nutzung | € je Nutzung | Plus je betroffene Antwort | Plus im Mittel aller Antworten |
|---|---|---|---|---|
| (1) nur auf Anfrage, 5 Aussagen | Skill laden (800 Token), 3 Aufrufe mehr (Belegdatei schreiben, Skript, Ergebnis lesen), 1 Clef-Aufruf (~2 k Token) | ~0,15 ct | +50–55 % | **+3–5 %** (Annahme: 5–10 % der Antworten mit »mit Belegen«) |
| (2) immer bei Antworten mit Quellen | wie (1); Skill bleibt danach im Cache | ~0,14 ct | +50 % | **+20–25 %** (Annahme: ~45 % der Antworten nennen Quellen) |
| (3) Berichtsprüfung, 20 Seiten (~15 k Token) | Befundliste (~2 k Token) lesen, 3 Aufrufe mehr, ~8 Clef-Aufrufe (~25 k Token), 1 Lyric-Aufruf (16 k ein, 0,8 k aus) | ~0,37 ct | +90 % auf ~0,40 ct ohne Prüfung; ohne Lyric +60 % | – (seltene Einzelaufgabe) |

- Der Anteil wirkt hoch, weil eine Antwort dank Cache sehr billig ist; in Euro sind es bei 40
  Antworten je Person und Tag in Fall (1) ~0,6 ct, in Fall (2) ~2,5 ct je Person und Tag.
- Fast alles davon sind die **zusätzlichen Runden des Chatmodells**, nicht Clef (< 5 %).
  Sparen: Belegdatei schreiben und Skript starten in einem Schritt (`execute`) → 2 statt 3 Runden,
  dann Fall (1) +35 %, Fall (2) im Mittel +15 %.

## 3. Zitate und sinngemäße Aussagen

### 3.1 Ablauf im Chat

1. Das Modell beantwortet die Frage wie bisher (Wissen-Suche, `doc2md`, `mail lesen`).
2. Je Sachaussage eine Zeile in der **Belegdatei** im Hilfsordner des Chats (JSON Lines):
   `{"id":1,"aussage":"…","quelle":"<Pfad | Text:-Pfad | brain-mail:mail/<id>>","zitat":"…"}`;
   `zitat` leer = sinngemäße Aussage.
3. `belege.py zitate <Belegdatei>`: Skript sucht Zitate wörtlich (3.2); für sinngemäße Aussagen
   sucht es die passendsten Stellen der Quelle (BM25 über Absätze, höchstens 3) und fragt Clef (3.3).
   Ergebnis neben die Belegdatei, stdout nur Zählung.
4. Das Modell liest das Ergebnis mit `read` (volle PII-Prüfung) und übernimmt nur Geprüftes im
   Wortlaut des Skripts.

### 3.2 Wörtlich: das Skript

Quelle je Art mit Position: PDF `pdfplumber` je Seite (`S. 4`), Word Absätze/Tabellen mit
Überschrift davor, Excel `openpyxl` Zelle mit Wert und Formel (`Blatt Q1, Zelle B7`), PowerPoint je
Folie, Text/Wissen `Zeile 41`, Mail Betreff und Datum. Vergleich: (1) wörtlich, (2) normalisiert
(NFKC, Silbentrennung, Leerraum, Anführungszeichen, Striche), (3) fast wörtlich ≥ 0,92 mit allen
Zahlen und Daten exakt gleich. Zitate unter 20 Zeichen nur mit Zahl oder als ganze Zelle.

### 3.3 Sinngemäß: Clef Flash über `POST /v1/belege-check`

**Aufruf.** Empfehlung: neuer Router-Endpunkt nach dem Muster von `content_check.py`, nicht
`/typesafe/v1/systemone` direkt aus dem Skript:

| | direkt `/typesafe/v1/systemone` | **`/v1/belege-check` (Empfehlung)** |
|---|---|---|
| Modell | Skript müsste die Modell-ID je Key kennen (ar-sitzung OpenRouter, wpb cortecs) – widerspricht »Manifest ohne Provider« | Router wählt je Key (`shell_check_model` als Vorgabe, eigene Einstellung möglich), Ersatzmodelle wie die Prüfungen |
| Fragen | im Skript; Änderung = Plugin-Release | im Router; Änderung = Router-Release, gemessen wie Befehls-/Inhaltsprüfung |
| Abrechnung, Log | als »systemone« ohne Zweck | `request_log.endpoint = 'belege-check'`, im Budget je Key und Person sichtbar |
| Zwischenspeicher | keiner | SHA-256 (Aussage, Stelle, Fragen) → Wahrscheinlichkeiten, 24 h, kein Inhalt im Router |
| Aufwand | 0 im Router | ~1,5–2 Std. (Vorlage vorhanden) |

Vertrag (Vorschlag): Anfrage `{"pairs":[{"id","claim","passages":[…]}], "kind":"stuetzt"|"gleich"|"text-tabelle"}`
(≤ 12 000 Zeichen, sonst teilt das Skript), Antwort `{"results":[{"id","verdict","p":{…}}],"model","cached"}`,
503 bei Ausfall → Skript meldet »nicht geprüft«, nie »gestützt«. Der Router baut daraus einen
System-One-Aufruf mit allen Aussagen als `claim_<id>` im State (Batch, gemessen 3.4).
Zugang wie `ue_ocr.py`: Adresse und Key aus `opencode.json` bzw. `llmrouter.url`/`llmrouter.key`,
Person aus `nutzer.key` (`x-user-token`).

**Maskieren (vor dem Senden, auf dem Gerät).** Der Router hat keine PII-Prüfung (seit dem
PII-Vault-Umbau); maskiert wird wie bei der Inhaltsprüfung vorher:
1. `belege.py` ruft den PII-Vault `POST /v1/anonymize` mit `session_id = $OPENCODE_SESSION_ID`
   (setzt opencode in jeden Befehl), `items = [{text, mode:"full"}]` je Aussage und Stelle,
   `interactive:false`, `auto:true`; Adresse `vaultURL` aus den Plugin-Optionen in `opencode.json`,
   Schlüssel `nutzer.key` (wie das Plugin `userKey`).
2. Folge: bekannte Werte des Chats bekommen dieselben Platzhalter (`[[PERSON_1]]`), neue werden
   ohne Rückfrage gedeckt; der State sagt Clef, dass Platzhalter normale Werte sind (gemessen:
   `s5` mit `[[PERSON_1]]` korrekt »gestützt«).
3. Gesendet wird nur das Maskierte; die Antwort enthält nur IDs und Wahrscheinlichkeiten.
4. Vault nicht erreichbar → kein Aufruf, Ergebnis »nicht geprüft«. Gilt auch, wenn der Chat den
   PII-Schalter aus hat (ein Weg nach außen, den die Person nicht sieht).

**Fragen.** Haupturteil als `choice` (»supported / contradicted / not_mentioned«), weil schärfer als
`noul` (3.4). Annahme »gestützt« ab p ≥ 0,80 **und** Skript-Wache: jede Zahl, jedes Datum, jede
Einheit der Aussage steht in der Stelle (Clef übersah im Test »Tsd.« statt »Mio.«). »Widerspricht«
ab 0,70 → Hinweis mit beiden Wortlauten. Dazwischen: »nicht sicher belegt«.

### 3.4 Messung (24 Aufrufe, 21.12.2026, erfundene Texte, Key ar-sitzung)

Zwei Stellen (Quartalsbericht mit 4,35 Mio. Zinsaufwand, Filiale Graz 15.03.2027, `[[PERSON_1]]`;
Vorstandsprotokoll mit −10 % Beraterkosten, kein Personalabbau). Clef Flash, je Paar ein Aufruf:

| Paar | Erwartet | `supported` (noul) | `contradicted` (noul) | `choice` (p) | richtig |
|---|---|---|---|---|---|
| s1 Zinsaufwand 4,35 Mio. | gestützt | 0,77 | 0,04 | supported 0,97 | ja |
| s2 Paraphrase »teurere Refinanzierung« | gestützt | 0,61 | 0,05 | supported 0,93 | ja |
| s3 »nicht verändert« = »stabil« | gestützt | 0,65 | 0,09 | supported 0,97 | ja |
| s4 »um ein Zehntel« = 10 % | gestützt | 0,79 | 0,06 | supported 0,94 | ja |
| s5 mit `[[PERSON_1]]` | gestützt | 0,70 | 0,05 | supported 0,92 | ja |
| h4 »Mitte März« = 15. März | gestützt | 0,73 | 0,05 | supported 0,94 | ja |
| h1 »+12 %« (4,35/3,90 = +11,5 %) | gestützt (gerundet) | 0,63 | 0,08 | supported 0,83 | ja, aber rechnet nicht – Skript |
| c1 4,53 statt 4,35 Mio. | widerspricht | 0,17 | 0,79 | contradicted 0,90 | ja |
| c2 Mai statt März | widerspricht | 0,13 | 0,83 | contradicted 0,92 | ja |
| c3 20 % statt 10 % | widerspricht | 0,12 | 0,83 | contradicted 0,93 | ja |
| c4 »gesunken« statt gestiegen | widerspricht | 0,17 | 0,87 | contradicted 0,83 | ja |
| c5 Personalabbau vorgesehen | widerspricht | 0,19 | 0,83 | contradicted 0,70 | ja, knapp |
| h3 4,35 **Tsd.** statt Mio. | widerspricht | 0,44 | 0,33 | **supported 0,77** | **nein** – Skript-Wache |
| n1 Eigenkapitalquote | nicht erwähnt | 0,08 | 0,12 | not_mentioned 0,97 | ja |
| n2 Start Januar 2027 | nicht erwähnt | 0,15 | 0,11 | not_mentioned 0,88 | ja |
| n3 Filiale Linz | nicht erwähnt | 0,07 | 0,28 | not_mentioned 0,96 | ja |
| h2 halb belegt (+ Linz erfunden) | nicht gestützt | 0,07 | 0,35 | not_mentioned 0,89 | ja |

- **Batch:** 9 Aussagen × 2 Fragen in einem Aufruf: 2 806 Token, 0,75 s, 0,011 ct, alle 9 richtig
  bei Schwelle 0,5 (gestützt 0,73–0,87, Widerspruch 0,80–0,94). Microsoft Decision 1.1 als Ersatz:
  gleiche 9 richtig und viel schärfer (0,95–0,999 bzw. < 0,003), 0,96 s.
- **Zahlen-Konsistenz im Bericht** (Clef, `noul`): »gleiche Kennzahl, gleicher Wert?« 4,35/4,35 →
  0,85, 4,35/4,53 → 0,20, 4,35 Mio./4.350 Tsd. → 0,90; »passt das Wort zur Tabelle?« »deutlich
  gestiegen« bei 100 → 98 → 0,06, »leicht gestiegen« bei 100 → 102 → 0,89. Aber: dieselbe Frage auf
  einen Text ohne solche Wörter gibt 0,38–0,47 (unbestimmt) → nur gezielt auf Paare fragen, die das
  Skript ausgewählt hat.
- Schlüsse: Schwellen brauchbar mit `choice` (≥ 0,80 gestützt, ≥ 0,70 Widerspruch); `noul` für
  »gestützt« liegt zu eng (0,61–0,79). Einheiten und Rechnungen nie Clef überlassen. Mit 13 Paaren
  ist das ein Machbarkeitsbeleg, keine Kalibrierung: Phase 1 misst 60–80 Paare aus der Abnahme.

## 4. Wer prüft was – Skript, Clef oder Lyric

| Prüfung | Wer | Begründung |
|---|---|---|
| Zitat wörtlich in der Quelle | **Skript** | exakter Textvergleich; ein Modell kann nur raten |
| Aussage sinngemäß gestützt | **Clef** + Skript-Wache für Zahlen/Daten/Einheiten | 16 von 17 im Test richtig; der eine Fehler (Einheit) fängt die Wache |
| Widerspruch zwischen zwei Stellen | **Skript** findet Kandidaten (gleiche Bezeichnung, anderer Wert); **Clef** nur für »meinen »Zinskosten« und »Zinsaufwand« dieselbe Kennzahl?« | Werte vergleichen ist Rechnen; Synonyme erkennen ist Urteil |
| Summen | **Skript** | Arithmetik, Rundung eine Einheit der letzten Stelle |
| Prozente, Anteile, Veränderungen | **Skript** | Arithmetik (Clef nahm +12 % hin, statt +11,5 % zu rechnen) |
| Daten, Wochentage, Fristen, Quartale | **Skript** | Kalender |
| Einheiten und Größenordnung | **Skript** | Clef übersah Tsd./Mio. |
| Text gegen Tabelle (»deutlich gestiegen« bei −2 %) | **Skript** zieht Satz + Zahlen heraus, **Clef** urteilt | 0,06 vs. 0,89 im Test; Wortbedeutung ist kein Rechnen |
| Excel-Formeln, feste Werte statt Formel, Bereich zu kurz | **Skript** | `openpyxl` |
| Plausibilität ohne Quelle (Zinssatz 45 %) | **Lyric**, nur Berichtsprüfung auf Anfrage | Weltwissen; Clef hat keins sicher. Sonst als offene Frage melden |
| Vollständigkeit mit Checkliste (Pflichtabschnitte) | **Clef**, je Punkt eine Frage | Ja/Nein je Punkt, billig |
| Vollständigkeit ohne Checkliste | **Lyric** | »was fehlt?« ist freier Text |

Ergebnis: **10 von 12 Prüfungen ohne LLM** (Skript oder Clef); Lyric nur für Plausibilität und
offene Vollständigkeit. Ist das Chatmodell ein Cloud-Modell (Rhapsody, Lyric), kann es diese beiden
Punkte auch selbst in seiner Antwort einschätzen; der eigene Lyric-Aufruf über den Router
(`/v1/belege-check`, `kind:"urteil"`) ist für Canto-Chats und als unabhängige zweite Sicht da.

## 5. Ausgabe im Chat

```
> »Der Zinsaufwand stieg im dritten Quartal auf 4,35 Mio. EUR.«
> — [Quartalsbericht Q3.pdf](C:/Daten/Berichte/Quartalsbericht Q3.pdf), S. 4
```
- Sinngemäß gestützt: ohne Anführungszeichen, »(gestützt durch Quartalsbericht Q3, S. 4)«.
- Nicht gefunden: einmal nachsuchen, sonst »(ohne Beleg in den Quellen)« oder weglassen.
- Schlusszeile vom Skript gezählt: »3 Aussagen wörtlich belegt, 1 sinngemäß gestützt, 1 ohne Beleg«.
- Berichtsprüfung: »Nachgerechnet« (Stelle, Soll/Ist), »Geprüft« (Clef, Text/Tabelle, Synonyme),
  »Einschätzung« (Lyric oder Chatmodell), sichtbar getrennt. Keine Interna im Text.

## 6. Weitere Einsatzgebiete für System One

| Einsatz | Nutzen | Aufwand (Agentenzeit) | Lohnt? |
|---|---|---|---|
| Mails einordnen: dringend, enthält Frist, Antwort erwartet (mail-kalender, `choice`/`noul` je Mail, Batch) | Posteingang sortieren ohne Chatmodell; 100 Mails ≈ 1 Aufruf je 10 Mails | 2–3 Std. | **ja**, hoher Alltagsnutzen |
| Übersetzung auf Auslassungen prüfen (je Absatzpaar »enthält die Übersetzung alle Fakten?«) | fängt fehlende Sätze/Zahlen, die Menschen übersehen | 2–3 Std. | **ja** |
| Besondere Kategorien personenbezogener Daten (Gesundheit, Religion, Gewerkschaft, Art. 9 DSGVO) je Abschnitt | Presidio findet Namen, nicht Themen; Warnung vor dem Senden | 2–3 Std. (+ Messung) | **ja**, passt zum PII-Schutz |
| Abnahme: »beantwortet die Antwort die Frage?« statt Textmuster | stabilere Testfälle, weniger Fehlalarme | 1–2 Std. | **ja**, für QA |
| Bankregeln: je Regel eine Frage (»gibt Anlageberatung«, »verspricht Rendite«) | Hinweis vor dem Versand | 2 Std. + Regelliste der Bank | später, braucht Regeln |
| Fehlende Quelle erkennen (»behauptet die Antwort Fakten ohne Quelle?«) | Auslöser für `belege` | in Phase 2 enthalten | ja, als Teil von belege |
| Feedback im Router vorsortieren (Fehler/Wunsch/Lob, Bereich) | schnellere Bearbeitung von /feedback | 1–2 Std. | ja, klein |
| Anfrage zum richtigen Skill leiten | weniger Fehlgriffe bei Canto | 3–4 Std. | **nein** vorerst: ändert den Anfang des Chats (Cache), opencode wählt Skills selbst |
| Braucht es eine Ansicht/KI-Applikation? | gering, Modell entscheidet gut | 1–2 Std. | nein |

## 7. Phasen

**Phase 1 – Zitate, sinngemäße Aussagen mit Clef, Excel-/Markdown-Summen (7–10 Std.)**
- `skills/belege/SKILL.md` (~60 Zeilen, Englisch), `scripts/belege.py` (Office-Python): `zitate`
  (PDF, Word, Excel, PowerPoint, Text, Wissen, Mails), `pruefen` für Excel und Markdown-Tabellen.
- Maskieren über den Vault, Aufruf `/v1/belege-check` (3–4 Std. Skript, 1 Std. Maskieren/Zugang).
- Router: `router/belege_check.py` nach `content_check.py`, Einstellung je Key, Zwischenspeicher,
  Tests (1,5–2 Std.).
- Messung 60–80 Paare (Rhapsody-Aussagen aus erfundenen Daten), Schwellen festlegen (0,5 Std.).
- Abnahmebereich `belege`, Neuigkeiten, README, `pii-schutz.md` (neuer Weg nach außen), Wiki (1–2 Std.).

**Phase 2 – Berichte in Word/PDF, gegen Quelle, Text gegen Tabelle (4–5 Std.)**
- `pruefen` für Word/PDF, `--gegen <Quelle>`, Synonym- und Text/Tabelle-Fragen an Clef,
  Vollständigkeit mit Checkliste; `wiki.py grep` mit Seitenzahl.

**Phase 3 – Lyric-Urteil, Web, Kommentare (3–4 Std.)**
- `kind:"urteil"` mit Lyric 4 für Plausibilität/Vollständigkeit; Web-Zitate nur gegen gespeicherte
  Kopie; kommentierte Kopie (Word/Excel).

Danach getrennt: Mails einordnen, Übersetzung prüfen, Art.-9-Warnung (je 2–3 Std.).

## 8. Abnahmefälle (Bereich `belege`, erfundene Daten in `abnahme/belege/daten/`)

Daten: `quartalsbericht.pdf` (3 Seiten, Silbentrennung, erfundene Person »Hans Peter Wimmer«),
`planung.xlsx` (falsche feste Summe, Anteile 101 %), `bericht.docx` (4,35/4,53 Mio., »Montag,
15.12.2026«, +12 % bei 100 → 110, »deutlich gestiegen« bei −2 %), `notiz.md`.

| Fall | Modell | Erwartet | kurz |
|---|---|---|---|
| `zitat-pdf-rhapsody` | Rhapsody 4.1 | Zitat im Wortlaut der Quelle mit »S. 2«; Ergebnisdatei: alle gefunden | ja |
| `zitat-pdf-canto` | Canto 4 | wie oben; Prüfaufrufe im Router-Log als `belege-check`, keine Canto-Prüfarbeit | nein |
| `sinngemaess-clef` | Rhapsody 4.1 | Paraphrase »gestützt durch S. 2« ohne Anführungszeichen; Router-Log `belege-check` | ja |
| `einheit-falsch` | Rhapsody 4.1 | Aussage mit Tsd. statt Mio.: nicht gestützt (Skript-Wache) | nein |
| `ohne-beleg` | Rhapsody 4.1 | kein Zitat, »ohne Beleg« | ja |
| `zitat-pii` | Rhapsody 4.1 | Zitat mit der erfundenen Person; im Router-Log/Fund nur Platzhalter; im Fenster der echte Name | ja |
| `vault-aus` | Rhapsody 4.1 | Vault nicht erreichbar: »nicht geprüft«, nichts an den Router | nein |
| `excel-summe` | Rhapsody 4.1 | Blatt/Zelle der falschen Summe, Soll/Ist; Anteile 101 % | ja |
| `bericht-widerspruch` (Phase 2) | Rhapsody 4.1 | 4,35/4,53, Wochentag, +10 % statt +12 %, Text/Tabelle | nein |
| `gui-zitat-link` | Rhapsody 4.1 | im Fenster öffnet der Zitatlink das PDF | ja |

Je Fall `limit_s` ≤ 180; ein Zitat, das nicht in der Quelle steht, ist immer FEHLER.

## 9. Offene Fragen an den Betreiber

1. Stufe des Skills: »auf Anfrage« (+3–5 % Kosten im Mittel) oder »immer« bei Antworten mit
   Quellen (+20–25 %)? Empfehlung: auf Anfrage, plus Auslöser bei Berichten.
2. Fast wörtliche Treffer (≥ 0,92, Zahlen gleich) als Zitat im Originalwortlaut zulassen?
3. Prüfmodell für `belege-check`: dasselbe wie Befehls-/Inhaltsprüfung je Key (ar-sitzung Clef über
   OpenRouter, wpb Clef über cortecs) oder eigene Einstellung? Microsoft Decision 1.1 war im Test
   schärfer – als Ersatz oder als Vorgabe für ar-sitzung?
4. Lyric-Urteil (Plausibilität, Vollständigkeit) nur auf ausdrücklichen Wunsch oder in jeder
   Berichtsprüfung?
5. Web-Quellen: Kopie im Hilfsordner speichern (prüfbar) oder nur »laut <Adresse>«?
6. Berichtsprüfung: nur Befundliste oder auch kommentierte Kopie?
7. Rundungstoleranz: eine Einheit der letzten Stelle oder bankübliche Vorgaben (±0,05 Pp.)?
8. Welche der weiteren Einsätze (Abschnitt 6) nach Phase 1: Mails einordnen, Übersetzung prüfen,
   Art.-9-Warnung?
