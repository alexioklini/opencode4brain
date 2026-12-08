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
| Auswahl eines Cloud-Modells ohne Schutz | Seit Phase 1 gibt es „Cloud“ je Auftrag, aber nur mit der PII-Prüfung des Chats (Abschnitt 10.4). |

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
- „Lokal“ (die Vorgabe) nimmt **nur** solche Modelle. Ein dort gewähltes Cloud-Modell wird
  abgelehnt, es gibt kein stilles Ausweichen.
- „Cloud“ wählt man je Auftrag; es geht nur über die PII-Prüfung wie im Chat (Abschnitt 10.4).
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

- **Schriften:** seit Phase 1 mit PyMuPDF die eingebettete Schrift oder eine ähnliche
  Systemschrift je Teil (Abschnitt 10.6). Ohne PyMuPDF bleibt der alte Weg mit einer Schrift.
- **Gescannte Seiten** werden seit Phase 1 auf dem Gerät erkannt und übersetzt (Abschnitt 10.5).
- **Formularfelder, Anmerkungen, Lesezeichen** bleiben in der Originalsprache.
- **Mehrspaltiger Satz, Tabellen:** Die Blockbildung arbeitet nach Abstand und Größe. Bei dichten
  Tabellen können Blöcke zusammenfallen oder zerfallen.
- **Arabisch:** mit PyMuPDF rechts nach links; die Verbindung der Buchstaben ist nicht geprüft.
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
- html, odt, rtf; Vorlesen; VTT neben SRT (Phase 2, Abschnitt 10.10).
- Windows: nie gestartet. Was für Phase 1 offen ist, steht in Abschnitt 10.9.

## 8. Offene Entscheidungen (mit Vorschlag)

| Frage | Vorschlag |
|---|---|
| Ausweichen auf ein Cloud-Modell, wenn kein lokales Modell da ist oder es scheitert | **Kein stilles Ausweichen.** „Cloud“ wählt man je Auftrag, nur mit der PII-Prüfung (Abschnitt 10.4). |
| Wo die übersetzte Datei liegt | **Neben dem Original** als `<Name> (<Sprache>).<ext>`; ist das Original schreibgeschützt, später fragen. |
| Vorlesen (`/v1/audio/speech`) und Untertitel zum Herunterladen (SRT, VTT) | **Später;** jetzt nur „Untertitel kopieren“ (SRT). |
| Texterkennung für Bilder und gescannte PDFs | **Umgesetzt in Phase 1** auf dem Gerät (Vision, Windows.Media.Ocr, Tesseract). |
| odt, rtf, html | **html und odt als Nächstes** (wie Office: ZIP oder Markup), rtf erst bei Bedarf. |
| Größe des Verlaufs | **100 Einträge**, älteste fallen weg. |
| Fähigkeiten im Router: `translate` für `apple-translate`, `transcription` für die Whisper-Modelle | **Im Router setzen** (Verwaltung des Routers auf dem M4, nicht Teil dieses Zweigs); die App kommt auch ohne aus, solange die Namen passen. |
| Mehr als 14 Sprachen | **Bei Bedarf**, nach einer Prüfung mit Apple Translation auf dem M4. |
| Plugin zentral für alle ausliefern | **Erst beta**, nach einem Test auf den Test-iMacs. |

## 9. Tests (Stand dieses Zweigs)

- `BRAIN_SETUP_NO_AGENT=1 go test ./...` in `setup/`: alles grün, darunter 17 Tests zu den
  Übersetzungen (8 neu in Phase 1: Cloud mit PII, Prozesse, Live-Aufnahme).
- `node --test` in `uebersetzungen/`: 10 bestanden (5 neu zur Umgebung).
- `python -m unittest` in `uebersetzungen/test/`: 20 Tests. Mit PyMuPDF, fontTools und den
  Office-Bibliotheken laufen alle; ohne sie werden 11 übersprungen.

## 10. Phase 1: Audio auf dem Gerät, Cloud mit PII-Prüfung, Texterkennung, Schriften

Stand: 2026-12-08, als Beta mit brain-setup 0.21.0 und Plugin `uebersetzungen-v1.0.0`. Gemessen auf einem Apple M2 Max
(macOS 27.3). **Ein Windows-Gerät stand nicht zur Verfügung:** Alle Windows-Zahlen sind
Schätzungen aus den Mac-Messungen auf der CPU oder Herstellerangaben.

### 10.1 Audio: was es auf den Geräten gibt

**Windows (Intel i5, 16 GB, keine GPU):**

| Weg | offline? | Deutsch | Datei als Eingabe? | Urteil |
|---|---|---|---|---|
| `Windows.Media.SpeechRecognition` (Diktat, WinRT) | **nein**, freie Sprache geht in die Cloud von Microsoft; offline nur mit fester Grammatik | gut (online) | nein, nur Mikrofon | ungeeignet |
| Win+H (Spracheingabe) | nein, online | gut | nein, keine Schnittstelle | ungeeignet |
| SAPI 5 (`SetInputToWaveFile`) | ja | schwach, veraltet | ja | ungeeignet |
| Sprachzugriff, Liveuntertitel | ja, auf dem Gerät | Liveuntertitel nur Englisch | keine Schnittstelle | ungeeignet |
| `Microsoft.Windows.AI.Speech` (neu) | ja | nur Englisch, experimentell, braucht MSIX | – | noch nicht |
| **faster-whisper** (CTranslate2, int8, CPU) | **ja** | gut (Whisper) | **ja**, auch live | **Vorgabe** |
| whisper.cpp | ja | gut | ja | nicht gewählt (unten) |

**macOS (Apple silicon):** `SFSpeechRecognizer` auf dem Gerät (alt, Grenzen bei langen
Aufnahmen), **`SpeechAnalyzer`/`SpeechTranscriber`** (neu, auf dem Gerät, 45 Sprachen samt
Deutsch, Datei und Mikrofon) und whisper.cpp mit Metal. **Vorgabe auf dem Mac:**
`SpeechTranscriber`, über das kleine Hilfsprogramm `brain-erkennen` (Swift).

### 10.2 Messungen Sprache zu Text

So gemessen: drei deutsche Aufnahmen von 38–45 s (zwei Stimmen sauber, eine mit 8 kHz und
Rauschen bei 10 dB), Wortfehlerrate (WER, %) gegen den Originaltext nach Vereinheitlichung
(jiwer), Echtzeitfaktor RTF = Rechenzeit ÷ Länge, Speicher = größter RSS. Die Messskripte lagen
außerhalb des Repos.

| Engine | Modell | WER sauber 1 | WER sauber 2 | WER verrauscht | RTF | Speicher |
|---|---|---|---|---|---|---|
| Apple SpeechTranscriber | im System | 3,6 | 0,9 | 19,1 | 0,017 | 13 MB |
| faster-whisper int8, 4 Threads | small (241 MB) | 6,4 | 0,9 | 33,6 | 0,16 | 1,1 GB |
| faster-whisper int8, 4 Threads | medium (743 MB) | 3,6 | 0,9 | 20,0 | 0,43 | 2,0 GB |
| faster-whisper int8, 4 Threads | large-v3-turbo (780 MB) | 0,9 | 0,9 | 5,5 | 0,32 | 1,8 GB |
| whisper.cpp CPU + VAD, 4 Threads | small q5_1 (190 MB) | 9,1 | 0,9 | 68,2 | 0,16–0,2 | 550 MB |
| whisper.cpp CPU + VAD, 4 Threads | medium q5_0 (539 MB) | 1,8 | 3,6 | 22,7 | 0,44–0,58 | 1,25 GB |
| whisper.cpp CPU + VAD, 4 Threads | turbo q5_0 (574 MB) | 4,5 | **45,5** (lässt Sätze aus) | 15,5 | 0,56–0,70 | 920 MB |
| whisper.cpp Metal + VAD | turbo q5_0 | 4,5 | 20,9 | 16,4 | 0,05 | 920 MB |

**Zeit von „Aufnehmen“ bis zum ersten Text** (Live-Aufnahme, Ton in Echtzeit eingespeist, das
Modell von der Platte geladen, sauber 1):

| Engine | Modell geladen nach | erster Text nach | Rest nach „Beenden“ | WER |
|---|---|---|---|---|
| Apple SpeechTranscriber | 0,3 s | **1,3 s** | 0,1 s | 3,6 |
| faster-whisper small int8, 4 Threads | 0,46 s | **3,1 s** | 1,6 s | 4,5 |
| faster-whisper small int8, 2 Threads | 0,37 s | 3,7 s | 2,7 s | 4,5 |
| faster-whisper medium int8, 4 Threads | 0,52 s | 7,5 s | 7,7 s | 2,7 |
| faster-whisper turbo int8, 4 Threads | 0,61 s | 9,4 s | 12,7 s | 2,7 |

Bei Whisper kommt der erste Text nach 2 s Sprache plus Rechenzeit, danach alle 8 s; was sich
noch ändern kann, steht grau da. Laden des Modells aus dem Dateicache: 0,14 s (small), 0,3 s
(medium, turbo); Import der Bibliothek 0,2 s.

**Geschätzt für einen Intel i5 (4 Kerne, 3 Threads):** 1,5- bis 2,5-mal langsamer als oben mit
4 Threads. Small: Modell nach etwa 0,5–1,5 s (auch kalt von einer SSD), erster Text nach etwa
4–5 s, RTF etwa 0,25–0,4. **Nicht gemessen.** Turbo wäre dort beim Mitschreiben zu langsam.

**Empfehlung:**

- **Mac:** Apple SpeechTranscriber. Kein Modell von uns, sehr schnell, gute Qualität; die
  Sprachmodelle von Deutsch und Englisch legt die Einrichtung vorab auf den Mac.
- **Windows:** faster-whisper **small int8** als Vorgabe (startet schnell, bleibt beim
  Mitschreiben mit). **Turbo int8** ist genauer, vor allem bei schlechtem Ton; Kandidat für
  Dateien in Phase 2.
- **Ausweichen:** der Server der Firma (Whisper auf dem M4), in den Einstellungen wählbar. Ist die
  Erkennung auf dem Gerät noch nicht eingerichtet, nimmt die App für Dateien den M4.
- **whisper.cpp nicht:** turbo lässt Sätze aus, small erfindet bei schlechtem Ton; seit v1.9.5
  gibt es keine fertigen Programme, und für Windows ARM gab es nie eines.

### 10.3 Kein Modell im Speicher

- Jeder Auftrag startet **einen eigenen, kurzlebigen Prozess** (Mac: `brain-erkennen`, Windows:
  `ue_sprache.py` mit der Python der Übersetzungen). Er lädt das Modell, arbeitet und endet. Es
  gibt keinen wartenden Dienst und keine Wartezeit nach dem Auftrag; jede Datei hat ihren
  eigenen Prozess.
- **Abbrechen** beendet den Prozess sofort. Die Tests prüfen, dass nach einem Auftrag, nach
  Abbrechen und nach einer Live-Aufnahme kein Prozess bleibt (`uebersetzungen_phase1_test.go`);
  die Live-Messungen ebenso.
- **Threads:** physische Kerne − 1 (bei Intel zählt Windows jeden Kern doppelt: logische Kerne
  ÷ 2 − 1, mindestens 1). So bleibt der Rechner bedienbar.
- **Fortschritt** in Prozent bei Dateien, **Text beim Mitschreiben** bei Aufnahmen.
- **Das Modell liegt vorab auf dem Gerät.** Das Plugin holt es mit der normalen Einrichtung und
  jedem Update, prüft die Prüfsumme und tauscht es als Ganzes aus (wie Office-Python und Piper).
  Kein Laden beim ersten Gebrauch, kein „Modell entfernen“: das Update hält es aktuell.
- **Nichts geht verloren:** Der Prozess startet beim Druck auf „Aufnehmen“, das Fenster nimmt
  sofort auf und schickt den Ton in Stücken von einer halben Sekunde (16 kHz, PCM). Solange das
  Modell lädt, wartet der Ton im Puffer. Die Aufnahme bleibt als WAV beim Auftrag.

### 10.4 Cloud nur mit PII-Prüfung

- Je Auftrag **„Lokal“ (Vorgabe) oder „Cloud“**. „Cloud“ fragt vorher nach und gilt nur für
  diesen Auftrag, danach steht wieder „Lokal“. Beim Tippen gibt es keine Cloud.
- „Cloud“ gibt es nur, wenn der PII-Schutz auf dem Gerät eingerichtet ist. Sonst bietet die
  Seite keine Cloud an, und das Backend lehnt ab.
- Der Weg ist **derselbe wie im Chat**: derselbe PII-Dienst (`/v1/anonymize` mit der Sitzung
  `uebersetzung-<Auftrag>`), derselbe **Prüfdialog** (`ui/pii.js` mit `ui/pii-core.js`, nicht
  kopiert), Bewertungen und gemerkte Entscheidungen wie dort. Ein Dokument geht in **einer**
  Prüfung.
- Das Cloud-Modell bekommt nur Platzhalter und die Anweisung, sie unverändert zu übernehmen.
  **Die Antwort muss genau die Platzhalter tragen, die hinausgingen**; fehlt einer oder kommt
  einer dazu, wird die Übersetzung verworfen. Dann setzt `/v1/sessions/<id>/tokens` die echten
  Werte ein. Tests: `TestUebersetzungenCloudMasksAndPutsTheValuesBack`,
  `…CloudLostPlaceholderIsAnError`, `…CloudDocumentOneReview`, `…CloudOnlyWithProtection`.
- „Streng vertraulich“ bleibt hier, wie im Chat.
- **Lokal fragt den PII-Dienst nie** (`TestUebersetzungenLocalNeverAsksThePIIService`).
- Aufnahmen werden immer auf dem Gerät zu Text; nur die Übersetzung des Textes darf in die Cloud.

### 10.5 Texterkennung (OCR): Bilder und gescannte PDFs

- **Eingaben:** png, jpg, heic, tiff, bmp und PDF-Seiten, die nur ein Bild sind.
- **Ergebnis:** dasselbe Bildformat (HEIC → JPG) mit der Übersetzung an Stelle des Textes, eine
  durchsuchbare PDF (das Bild bleibt, der Text liegt darüber) oder Word. Gescannte PDFs bleiben
  PDF.
- **Engines:** Mac: Apple Vision (`brain-erkennen bild`); Windows: `Windows.Media.Ocr` (über die
  winrt-Pakete; das deutsche Paket ist die Windows-Funktion `Language.OCR~~~de-DE~0.0.1.0`);
  Tesseract als Ausweichen, wenn es installiert ist.

| Engine | Brief (gescannt, 200 dpi, schief, JPEG) | Tabelle (Foto, schräg, unscharf, Schatten) | Zeit |
|---|---|---|---|
| Apple Vision | 100 % der Wörter, CER 0,6 % | 100 % der Wörter (CER 16 % nur durch die Lesereihenfolge) | 0,3 s (erster Lauf einmalig 48 s) |
| Tesseract deu+eng | 97 % („Miinchen“), CER 1,5 % | 90,5 % | 0,3–0,4 s |
| Windows.Media.Ocr | nicht gemessen | nicht gemessen | – |

So gemessen: Beide Bilder wurden aus bekanntem Text erzeugt (Rauschen, Drehung, Perspektive,
Unschärfe, JPEG) und mit jiwer verglichen. Es ist kein echter Scan.

### 10.6 PDF: warum nur eine Schrift, und was jetzt geht

**Warum eine Schrift:** In Phase 0 schrieb reportlab den Text neu. Eingebettete Schriften sind
meist Teilmengen (nur die Zeichen des Originals) und ließen sich dort nicht wiederverwenden. Also
nahm das Skript eine Schrift für alles.

**Jetzt, mit PyMuPDF: kommerziell lizenziert (Lizenzvertrag).** Das normale Paket wird
installiert; zur Laufzeit gibt es nichts einzurichten oder zu prüfen.

1. Jeder Teil eines Absatzes behält Schrift, Größe, Farbe, Fett und Kursiv (`get_text("dict")`).
2. Der alte Text wird ohne Füllung geschwärzt; Bilder und Linien bleiben.
3. **Die eingebettete Schrift** wird genommen, wenn sie alle Zeichen der Übersetzung hat
   (Prüfung je Zeichen).
4. Sonst eine **ähnliche Systemschrift** je Art (Serif, ohne Serifen, Festbreite) und Schnitt
   (fett, kursiv), z. B. Times → Times New Roman, Arial → Arial, mit den Zeichen der Sprache.
5. Der Text wird im Rahmen umbrochen und notfalls verkleinert (bis 35 %); Arabisch und Hebräisch
   laufen von rechts nach links.

Tests: `test_pdf_ocr.py` (Schrift, Größe, Farbe, eingebettet, Teilmenge → System, Fett mitten im
Satz, Scans). pdfplumber, pypdf und reportlab bleiben als Ausweichen, wenn PyMuPDF fehlt.

### 10.7 Was gebaut ist

- `uebersetzungen/umgebung.js`: holt im Hintergrund die Teile dieser Plattform (Versionen und
  Prüfsummen in `packages.json`, gebaut von `build.mjs`) nach `python-env/uebersetzungen/`:
  `venv/` (Bibliotheken), `bin/brain-erkennen` (Mac), `modelle/whisper-small-int8` (Windows).
  Danach nennt der Skill diese Python. Tests: `test/umgebung.test.mjs`.
- `uebersetzungen/native/macos/brain-erkennen.swift`: `bild`, `audio`, `live`, `vorbereiten`,
  `sprachen`.
- Skripte `ue_pdf.py`, `ue_ocr.py`, `ue_sprache.py`; `uebersetzen.py` nimmt Bilder und Scans.
- App: `uebersetzungen_cloud.go`, `uebersetzungen_lokal.go`; die Seite hat Lokal/Cloud,
  Live-Text, Abbrechen, Fortschritt und die Einstellungen „Audio in Text“ und „Cloud-Modell“; der
  Prüfdialog erscheint auch auf der Seite „Übersetzungen“.

### 10.8 Download-Größen je Plattform

| Teil | macOS arm64 | Windows x64 (und ARM64 über Emulation) |
|---|---|---|
| Bibliotheken (Wheels: PyMuPDF 1.28.2, fontTools; Windows dazu faster-whisper, CTranslate2, PyAV, onnxruntime, winrt) | 27 MB | 113 MB |
| Hilfsprogramm `brain-erkennen` | 0,15 MB | – |
| Sprachmodell Whisper small int8 | – (Apple) | 241 MB |
| Sprachmodelle von Apple (de, en), von macOS geladen | nicht gemessen | – |
| **Summe von uns** | **etwa 27 MB** | **etwa 354 MB** |

PyMuPDF 2.x zieht eine Layout-Analyse mit onnxruntime nach (+30 MB) und ist darum nicht gewählt.
Windows ARM64 nimmt die x64-Pakete über die Emulation von Windows 11, wie bei der Office-Python.
Für CTranslate2 und winrt ist das **nicht geprüft** (CTranslate2 hat nur x64-Wheels).

### 10.9 Nicht geprüft

- **Beta 63 auf den Testmaschinen (08.12.2026):** Windows 11 ARM: Pakete, PDF, `Windows.Media.Ocr`
  (0,47 s) und faster-whisper laufen. Die macOS-VM hat keine Apple-Modelle (Vision: „detector load
  error“, `brain-erkennen sprachen` leer): seit 1.0.1 geht die Texterkennung dort an
  `apple-vision-ocr` des Routers und Sprache an dessen Whisper (beides lokal auf dem M4). Die
  Bank-QA (`test/qa-bank/run.py`, docs/setup.md 17.1) prüft das auf beiden.
- **Nichts davon lief auf Windows.** Offen sind faster-whisper auf einem i5 (die Zeiten oben
  sind geschätzt), `Windows.Media.Ocr` mit dem deutschen Paket, winrt aus der Office-Python und
  die x64-Emulation auf ARM.
- Die Pakete liegen als Releases `uebersetzungen-libs-v1.0.0` (macOS 27 MB, Windows 117 MB),
  `uebersetzungen-helper-v1.0.0` (0,04 MB) und `uebersetzungen-model-v1.0.0` (211 MB, nur Windows) bereit;
  das Modell wurde vor dem Hochladen mit faster-whisper geladen und geprüft. Auf dem Mac in einen
  leeren Ordner eingerichtet: etwa 6 s.
- Das Mikrofon im Fenster (WKWebView, WebView2) mit `AudioContext` ist nicht ausprobiert. Brain Setup
  trägt dafür seit 0.21.0 `NSMicrophoneUsageDescription` und `NSSpeechRecognitionUsageDescription`.
- Die Cloud-Übersetzung lief nur gegen einen nachgebauten PII-Dienst und Router.
- `brain-erkennen` ist ad hoc signiert wie Brain Setup selbst (Kennung
  `dev.opencode4brain.brain-erkennen`); eine Developer-ID gibt es für beide nicht.
- Wie groß Apples Sprachmodelle sind und wie lange `vorbereiten` dauert, ist nicht gemessen.

### 10.10 Phase 2 (nur Liste)

- html, odt, rtf;
- Vorlesen (Piper auf dem Gerät oder `/v1/audio/speech`);
- Untertitel herunterladen (SRT, VTT) statt nur kopieren;
- turbo int8 als zweites Modell für Dateien auf Windows (genauer, 780 MB);
- Sprechertrennung, Zeitmarken im Text;
- Wörterbuch beim Klick, Kamera, Office- und Browser-Erweiterung, Übersetzung in Echtzeit;
- OCR in Diagrammen und eingebetteten Bildern von Office-Dateien.
