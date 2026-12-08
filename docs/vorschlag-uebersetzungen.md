# Vorschlag: Übersetzungen im Brain-Agent

Stand: 2026-12-08. Umgesetzt auf dem Zweig `worktree-agent-a88ff3d053e16caf2` und noch nicht
veröffentlicht. Dazu gehören:

- das Mockup [`uebersetzungen-mockup.html`](../uebersetzungen-mockup.html);
- das Erklärvideo [`erklärvideos/uebersetzungen/uebersetzungen.mp4`](../erklärvideos/uebersetzungen/);
- der App-Teil in [`setup.md`](setup.md) Abschnitt 17;
- der PII-Teil in [`pii-schutz.md`](pii-schutz.md) Abschnitt 8.1.

**Ziel:** ein möglichst vollständiger, lokal laufender Ersatz für DeepL und DeepL Write. Er
übersetzt Text, Audio und Dokumente und behält dabei das Format. Er läuft als eigenes Plugin mit
eigenem Eintrag links im Fenster. Die Arbeit machen die lokalen Modelle auf dem M4 über den
LLM-Router.

## 1. Was FM Showcase bietet

FM Showcase ist eingefroren. Es diente hier nur als Vorlage und wurde nur gelesen. Seine Seite
„Übersetzungen“ hat vier Reiter.

| Reiter | Inhalt |
|---|---|
| Text übersetzen | 14 Sprachen (de en fr es it pt nl pl uk ru tr ar zh ja), „Automatisch erkennen“, Stil: Original beibehalten, Formell, Locker, Einfach und verständlich, Technisch präzise, Überzeugend |
| Text verbessern | dieselben Stile in derselben Sprache |
| Audio & Video | nur hochladen (bis 25 MiB), Abschrift mit Whisper, Übersetzung, SRT/VTT zum Herunterladen |
| Dokumente | docx, pptx, pdf bis 10 MiB. Eine PDF kam als DOCX zurück. Je Absatz ging die Übersetzung in den ersten Lauf, darum ging Fett mitten im Satz verloren. |

Dazu kommen:

- ein Verlauf mit bis zu 50 Einträgen, ohne Löschen;
- Einstellungen mit einem Modell je Zweck und einer „Bevorzugten Zielsprache“;
- ein Menüeintrag unter „Mehr“, der sich anheften ließ.

Alles lief über den Router. Auf dem LLM-Weg schickte FM Showcase `llmrouter_pii_*`-Metadaten mit.

InfraScout (`native_translation.py`) geht so vor:

- Es nimmt zuerst Apple Translation, sonst das Sprachmodell in Stapeln von 50 mit dem Trenner
  `<<<§>>>`.
- Ein Glossar erzwingt den LLM-Weg.
- In DOCX und PPTX bleiben die Läufe erhalten.
- Eine PDF wird zu DOCX.

## 2. Was übernommen wird und was nicht

| Übernommen | Grund |
|---|---|
| Die vier Reiter, die 14 Sprachen, die sechs Stile, „Bevorzugte Zielsprache“, Modelle je Zweck | bewährt und den Nutzern bekannt |
| Der Weg über den Router mit Apple Translation zuerst, das Sprachmodell für Stil und Glossar | wie in InfraScout: schnell, genau, lokal |
| Abschrift mit Zeitangaben, Untertitel | gebraucht für Besprechungen |
| Läufe in Office-Dateien erhalten | sonst geht Formatierung verloren |

| Nicht übernommen | Grund |
|---|---|
| PDF → DOCX als einziger Weg | Eine PDF bleibt jetzt PDF; DOCX gibt es nur auf Wunsch im Chat. |
| Der ganze Absatz im ersten Lauf | Die Marken ⟦n⟧ halten Fett und Links mitten im Satz. |
| `llmrouter_pii_*`-Metadaten | Der Router hat keinen PII-Code; die App nimmt nur lokale Modelle (Abschnitt 4). |
| Menü „Mehr“ und Anheften | Brain-Agent hat ein festes linkes Menü; der Eintrag erscheint nur mit Plugin. |
| Verlauf ohne Löschen, 50 Einträge | Jetzt 100 Einträge, jeder einzeln löschbar. |
| Video hochladen mit eigener Tonspur-Umwandlung | Whisper nimmt mp4/mov direkt, ffmpeg ist nicht nötig (auf dem M4 noch nicht geprüft). |
| Auswahl eines Cloud-Modells | Es geht nur lokal; ein Ausweichen in die Cloud ist offen (Abschnitt 8). |

## 3. Entwurf

### 3.1 Plugin, Skill, Programme

Die verbindliche Regel gilt: **keine eigenen Plugin-Werkzeuge**. Neue Fähigkeiten entstehen aus
lokal installierten Programmen und einem Skill.

- **Plugin** [`uebersetzungen/`](../uebersetzungen) (`opencode-uebersetzungen` 1.0.0, eigene Tags
  `uebersetzungen-vX.Y.Z`, im Release-ZIP über `build.mjs`):
  - `server.js` hat weder Werkzeug noch Hook.
  - Beim Start kopiert es den Skill `uebersetzen` nach `~/.config/opencode/skills/uebersetzen/`,
    mit Versionsmarke. Dabei wird `python scripts/uebersetzen.py` durch den vollen Aufruf ersetzt.
  - Das Muster ist dasselbe wie bei `ansichten/`.
- **Skill** `uebersetzen` übersetzt im Chat ein Dokument mit dem Modell des Chats. Die Schritte:
  1. `extract` → `teil-N.json`
  2. das Modell schreibt `uebersetzt-N.json`
  3. `check`
  4. `apply`
- **Programm** `scripts/uebersetzen.py`:
  - Office, Text und Markdown nur mit der Python-Standardbibliothek;
  - PDF mit pdfplumber, pypdf und reportlab aus der gemeinsamen Python-Umgebung (`python-env`);
  - die App nimmt dasselbe Skript.

### 3.2 App-Seite und Schnittstelle

Die App-Seite ist `setup/ui/uebersetzungen.js`, das Backend `setup/uebersetzungen.go`. Die Reiter
sind Text übersetzen, Text verbessern, Audio, Dokumente und Glossar. Einzelheiten und die
Schnittstelle stehen in [`setup.md`](setup.md) Abschnitt 17.

So wählt die App das Modell:

| Fall | Modell |
|---|---|
| ohne Stil, Anrede und Glossarbegriff | Apple Translation (`apple-translate`) |
| mit Stil, Anrede oder Glossarbegriff; Verbessern; Erkennen; andere Formulierungen | Apple Foundation Models (`apple-fm-system`) |
| Audio | Whisper (`whisper-large-v3-turbo` auf `local-mlx-whisper`) |

### 3.3 PII-Weg

„Lokal ist lokal“:

- Was zu einem Modell geht, das der Router als lokal kennzeichnet, verlässt den M4 nicht.
  Deshalb wird nichts gedeckt.
- Der Router trägt die Kennzeichnung je Anbieter (`providers.is_local`, `llm-router/router/db.py`)
  und gibt sie in `/v1/models` mit (`llm-router/router/proxy.py`).
- Die App nimmt **nur** solche Modelle. Ein gewähltes Cloud-Modell wird abgelehnt, es gibt kein
  Ausweichen.
- „Im Chat weiterarbeiten“ öffnet einen normalen Chat, also mit PII-Schutz.
- Der Skill im Chat geht den Weg jedes Werkzeugergebnisses: Die Stücke werden gedeckt, die Datei
  bekommt die echten Werte.
- Einzelheiten in [`pii-schutz.md`](pii-schutz.md) 8.1.

### 3.4 Einstellungen und Verlauf

Alles liegt unter `~/.brain-setup/uebersetzungen/`.

- `einstellungen.json` enthält die Zielsprache, je Zweck ein Modell (Vorgabe „Automatisch“) und
  das Glossar.
- `verlauf/<id>.json` gibt es je Auftrag; 100 bleiben.
- Die Live-Zustände beim Tippen ersetzen einander, damit der Verlauf nicht voll läuft.

## 4. Vergleich mit DeepL und DeepL Write

| Funktion von DeepL | Stand | Anmerkung |
|---|---|---|
| Zwei Spalten, live beim Tippen | **abgedeckt** | Pause von 0,9 s, bis 5000 Zeichen; Längeres mit dem Knopf |
| Spracherkennung | **abgedeckt** | über das lokale Sprachmodell; „Erkannt: …“ |
| Sprachen tauschen | **abgedeckt** | ⇄, das Ergebnis wird zur Eingabe |
| Förmlich / informell (Sie/du) | **abgedeckt** | für alle Sprachen mit Anredeformen; geht über das Sprachmodell statt über Apple Translation |
| Glossar | **abgedeckt** | je Sprache oder für alle; ein Begriff im Text erzwingt das Sprachmodell; gilt für Text, Audio, Dokumente |
| Alternativen für Wort oder Satz | **abgedeckt** | ein Stück markieren, dann „Andere Formulierung“ (bis zu 3) |
| Ergebnis bearbeiten | **abgedeckt** | Das rechte Feld ist änderbar. |
| Dokumente im Format (docx, pptx, xlsx, pdf, txt, html) | **teilweise** | docx, pptx, xlsx, pdf, txt, md ja; html, odt und rtf noch nicht |
| Anzahl Sprachen (über 30) | **teilweise** | 14 Sprachen; mehr ginge, wenn Apple Translation und das Sprachmodell sie können |
| Sprachpakete | **teilweise** | Fehlt ein Apple-Sprachpaket auf dem M4, kommt eine klare Meldung; laden lässt es sich nur am M4 |
| Wörterbuch beim Klick auf ein Wort | **nicht** | Ein Wörterbuch ist lokal nicht vorhanden. |
| Vorlesen | **nicht** | `/v1/audio/speech` gibt es; offen (Abschnitt 8) |
| Bild und Kamera übersetzen | **nicht** | `apple-vision-ocr` gibt es, ist aber nicht angebunden (Abschnitt 8) |
| Browser- und Office-Erweiterung, Kurzbefehl in allen Apps | **nicht** | außerhalb des Fensters |
| Sprachübersetzung in Echtzeit (DeepL Voice) | **nicht** | `WS /v1/translate/stream` gibt es im Router; später |

| Funktion von DeepL Write | Stand | Anmerkung |
|---|---|---|
| Verbessern | **abgedeckt** | „Verbessern“ |
| Nur korrigieren (Rechtschreibung, Grammatik) | **abgedeckt** | „Nur korrigieren“ |
| Schreibstile (einfach, geschäftlich, akademisch, locker) | **abgedeckt** | dazu Technisch, Überzeugend |
| Tonalität (freundlich, diplomatisch, selbstbewusst, begeistert) | **abgedeckt** | freundlich, diplomatisch, selbstbewusst; „begeistert“ fehlt |
| Änderungen zeigen | **abgedeckt** | Wortvergleich: rot gestrichen, grün neu |
| Alternativen per Klick | **teilweise** | im Ergebnisfeld bei ausgeschalteter Änderungsansicht: markieren, dann „Andere Formulierung“; im Mockup auch per Klick auf ein grünes Wort |
| Erklärung je Änderung | **nicht** | geht im Chat |
| Sprachen | **teilweise** | jede Sprache des lokalen Modells; gut geprüft nur Deutsch und Englisch |

## 5. Formate: was bleibt, was nicht

Die Tests dazu sind `uebersetzungen/test/test_formate.py` (echte Dateien) und
`test_uebersetzen.py`.

| Format | Bleibt | Bleibt nicht oder unübersetzt |
|---|---|---|
| **Word (.docx)** | Formatvorlagen, Überschriften, Fett/Kursiv/Links mitten im Satz (⟦n⟧-Marken), Tabellen, Aufzählungen, Kopf- und Fußzeilen, Fußnoten, Endnoten, Kommentare (übersetzt), Bilder, Ränder, Feldcodes (`w:instrText`), Zahlen, Beträge, Daten, URLs, E-Mails | Texte in Diagrammen, SmartArt und Textfeld-Grafiken (DrawingML außerhalb `w:t`); gelöschter Text der Änderungsverfolgung; ohne Marken in der Antwort kommt der Absatz in den ersten Lauf |
| **PowerPoint (.pptx)** | Folien, Layouts, Master, Formen, Positionen, Farben, Tabellen, Bilder, Sprechernotizen (übersetzt); bei deutlich längerem Text `normAutofit` (PowerPoint verkleinert im Feld) | Texte in Diagrammen und SmartArt; Layout- und Mastertexte; das Verkleinern greift erst beim Öffnen in PowerPoint |
| **Excel (.xlsx)** | Blätter, Blattnamen, Formeln, Zahlen, Formate, Spaltenbreiten; Texte aus `sharedStrings` und Inline-Texte übersetzt | Blattnamen (Formeln verweisen darauf), Kommentare, Diagrammtitel, Datenüberprüfung |
| **PDF (.pdf)** | Seiten, Seitengröße, Bilder, Linien, Flächen, Logos; Text an seiner Stelle, je Block, Größe, Fett und Farbe aus dem Original, notfalls kleiner | siehe Abschnitt 6 |
| **Text (.txt), Markdown (.md)** | Blöcke und Leerzeilen | Markdown-Syntax wird mitgegeben, das Modell soll sie halten (nicht erzwungen) |
| **odt, rtf, html** | – | noch nicht (offen, Abschnitt 8) |

## 6. PDF: die ehrlichen Grenzen

Eine PDF ist ein Bild aus positionierten Zeichen, kein Textdokument. Der Weg:

1. pdfplumber liest die Zeilen mit Größe, Fett und Farbe.
2. Die Zeilen werden zu Blöcken; getrennte Wörter werden wieder verbunden.
3. pypdf löscht den Text der Seiten (`remove_text`).
4. reportlab schreibt die Übersetzung in den Rahmen jedes Blocks und verkleinert sie, bis sie passt.

Dabei gilt:

- **Eine Schrift:** Arial Unicode (Mac), sonst Arial oder DejaVu. Die Originalschriften sind
  meist nur als Teilmenge eingebettet und taugen nicht für neuen Text.
- **Gescannte Seiten** (nur Bild) bleiben unübersetzt. Texterkennung (`apple-vision-ocr`) ist
  nicht angebunden.
- **Formularfelder, Anmerkungen, Lesezeichen** bleiben in der Originalsprache.
- **Mehrspaltiger Satz, Tabellen:** Die Blockbildung arbeitet nach Abstand und Größe. Bei dichten
  Tabellen können Blöcke zusammenfallen oder zerfallen.
- **Arabisch:** ohne richtige Verbindung der Buchstaben und ohne Leserichtung rechts nach links.
- **Chinesisch und Japanisch:** nur mit einer Schrift, die die Zeichen hat. Arial Unicode hat sie,
  DejaVu nicht. Nicht geprüft.
- **Unterstreichung, Hochstellung, Text in Vektorgrafiken** gehen verloren.
- Im Chat gibt es auf Wunsch Word statt PDF, dann ein Absatz je Block.

## 7. Was noch nicht geht oder nicht geprüft ist

- **Gegen den echten Router auf dem M4 ist nichts gelaufen.** Insbesondere ist offen:
  - ob `apple-translate` dort mit der Fähigkeit `translate` gelistet ist (`docs/m4-responses-capability-matrix.md` nennt es; in der Kopie der Datenbank auf dem M2 fehlt es);
  - ob die Whisper-Modelle `transcription` tragen. Die App nimmt auch Modelle, deren Name mit
    `whisper-` beginnt.
- Apple Foundation Models haben etwa 4000 Token Kontext. Die Stücke sind auf 2500 Zeichen
  begrenzt; ob das mit Anweisung und Glossar immer reicht, ist offen.
- Welche Apple-Sprachpakete auf dem M4 geladen sind, ist offen. Für Chinesisch ist die
  Zuordnung der Sprachcodes offen.
- Das Mikrofon im Fenster (WKWebView, WebView2) ist nicht ausprobiert. macOS fragt einmal nach
  der Freigabe.
- Ob Whisper Videodateien (mp4, mov) über den Router annimmt, ist nicht geprüft.
- html, odt, rtf; Vorlesen; Bilder und gescannte PDFs; VTT neben SRT.
- Windows: nie gestartet.

## 8. Offene Entscheidungen (mit Vorschlag)

| Frage | Vorschlag |
|---|---|
| Ausweichen auf ein Cloud-Modell, wenn kein lokales Modell da ist oder es scheitert | **Aus.** Wenn gewünscht, nur über eine opencode-Sitzung (Deckung wie ein Chat), nie direkt aus der App. |
| Wo die übersetzte Datei liegt | **Neben dem Original** als `<Name> (<Sprache>).<ext>`; ist das Original schreibgeschützt, später fragen. |
| Vorlesen (`/v1/audio/speech`) und Untertitel zum Herunterladen (SRT, VTT) | **Später;** jetzt nur „Untertitel kopieren“ (SRT). |
| Texterkennung für Bilder und gescannte PDFs (`apple-vision-ocr`) | **Nächster Schritt** nach dem ersten Einsatz. |
| odt, rtf, html | **html und odt als Nächstes** (wie Office: ZIP oder Markup), rtf erst bei Bedarf. |
| Größe des Verlaufs | **100 Einträge**, älteste fallen weg. |
| Fähigkeiten im Router: `translate` für `apple-translate`, `transcription` für die Whisper-Modelle | **Im Router setzen** (Verwaltung des Routers auf dem M4, nicht Teil dieses Zweigs); die App kommt auch ohne aus, solange die Namen passen. |
| Mehr als 14 Sprachen | **Bei Bedarf**, nach einer Prüfung mit Apple Translation auf dem M4. |
| Plugin zentral für alle ausliefern | **Erst beta**, nach einem Test auf den Test-iMacs. |

## 9. Tests (Stand dieses Zweigs)

- `BRAIN_SETUP_NO_AGENT=1 go test ./...` in `setup/`: alles grün, darunter 9 Tests zu den
  Übersetzungen.
- `node --test` in `uebersetzungen/`: 5 bestanden.
- `python -m unittest` in `uebersetzungen/test/`: 13 Tests. Mit python-docx, python-pptx,
  openpyxl, pdfplumber, pypdf und reportlab laufen alle; ohne diese Bibliotheken werden die
  4 Formattests übersprungen.
