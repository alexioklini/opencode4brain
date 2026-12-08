# opencode-uebersetzungen

Übersetzungen für die Brain-Agent-App und für Chats: Text, Audio und Dokumente. Vorschlag und
Entscheidungen: [`docs/vorschlag-uebersetzungen.md`](../docs/vorschlag-uebersetzungen.md).

| Teil | Datei |
|---|---|
| Skill für das Modell im Chat (ein Dokument übersetzen) | `skills/uebersetzen/SKILL.md` |
| Zerlegen und Zurückschreiben (Python ≥ 3.10, nur Standardbibliothek) | `skills/uebersetzen/scripts/uebersetzen.py` |
| PDF mit Schriften, Bilder und Scans (PyMuPDF: kommerziell lizenziert (Lizenzvertrag)) | `skills/uebersetzen/scripts/ue_pdf.py` |
| Texterkennung: Apple Vision, ohne Apples Modelle `apple-vision-ocr` des Routers (lokal, M4), Windows.Media.Ocr, Tesseract | `skills/uebersetzen/scripts/ue_ocr.py` |
| Welche Modelle die Seite anbietet (Lokal: Apple, Canto 4; Cloud: Rhapsody 4.1) | `skills/uebersetzen/modelle.json` |
| Abnahme auf den Testmaschinen (Text, Verbessern, Dokumente, Sprache, Cloud mit PII-Prüfung, Fenster, Modelle) | `../abnahme/uebersetzungen/`, docs/setup.md 17.1 |
| Sprache zu Text auf Windows und auf einem Mac ohne Apples Sprachmodelle (faster-whisper, kurzlebiger Prozess; `--begriffe` für Fachwörter) | `skills/uebersetzen/scripts/ue_sprache.py` |
| Mac-Hilfsprogramm `brain-erkennen` (Vision, SpeechTranscriber) | `native/macos/brain-erkennen.swift` |
| Server-Teil: kopiert den Skill, kein Werkzeug, kein Hook | `server.js` |
| Umgebung im Hintergrund: Bibliotheken, Hilfsprogramm, Modell, mit Prüfsumme | `umgebung.js`, `packages.json`, `build.mjs` |

Die Seite »Übersetzungen« im linken Menü, die Aufträge an die lokalen Modelle und der Verlauf
gehören zu brain-setup (`setup/uebersetzungen.go`, `setup/ui/uebersetzungen.js`). Die App zeigt den
Menüeintrag nur, wenn dieses Plugin den Skill installiert hat.

## Installation

```sh
opencode plugin add "git+https://github.com/alexioklini/opencode4brain.git#uebersetzungen-v1.0.0::path:uebersetzungen"
```

oder aus einem Ordner mit `install.sh` (macOS/Linux) bzw. `install.ps1` (Windows). Beim Start
kopiert das Plugin `skills/uebersetzen/` nach `~/.config/opencode/skills/uebersetzen/`
(Version in `.opencode-uebersetzungen-version`; eine gleiche oder neuere bleibt). Im Skill wird
`python scripts/uebersetzen.py` zum vollen Aufruf mit der Python der gemeinsamen Umgebung
(`python-env/venv`), sonst `python3`, `python` oder `py -3`; sobald die eigene Umgebung
`python-env/uebersetzungen/venv` steht, deren Python.

## Die Umgebung (Phase 1)

Im Hintergrund, sobald die Office-Python von opencode4brain da ist, holt `umgebung.js` die Teile
dieser Plattform aus den Releases `uebersetzungen-<Teil>-v<Version>` (Prüfsummen in
`packages.json`) nach `python-env/uebersetzungen/`:

| Teil | macOS arm64 | Windows x64 (ARM64 über Emulation) |
|---|---|---|
| `venv/` aus den Wheels (1.0.1) | PyMuPDF, fontTools, faster-whisper, CTranslate2 (86 MB) | dazu winrt (111 MB) |
| `bin/brain-erkennen` | ja (0,15 MB); danach lädt es Apples Sprachmodelle für de und en | – |
| `modelle/whisper-small-int8` | ja (241 MB, für Sprachen ohne Apples Modell und Macs ohne Apples Sprachmodelle) | ja (241 MB), vorab, nicht beim ersten Gebrauch |

Ein Teil wird nur neu geholt, wenn seine Version steigt; er wird neben dem alten entpackt und
als Ganzes getauscht. Nichts davon läuft dauerhaft: brain-setup startet je Auftrag einen Prozess,
der danach endet. `OPENCODE4BRAIN_UEBERSETZUNGEN=off` schaltet die Umgebung ab,
`OPENCODE4BRAIN_UEBERSETZUNGEN_SOURCE` nennt einen Ordner oder eine URL statt GitHub.
Gebaut wird mit `node build.mjs` auf einem Mac mit Apple silicon (uv, swiftc, zip).

## Das Skript

```sh
P=~/.config/opencode/skills/uebersetzen/scripts/uebersetzen.py
python3 $P extract Bericht.docx arbeit/          # teil-1.json, teil-2.json … (je ≤ 40 Stücke, ≤ 6000 Zeichen)
python3 $P check arbeit/                         # welche Stücke in uebersetzt-*.json noch fehlen
python3 $P apply Bericht.docx arbeit/ "Bericht (Englisch).docx"
```

- **Word, PowerPoint, Excel:** Die Datei wird als ZIP kopiert; nur der Text in den Absätzen
  (`w:t`, `a:t`, `t` in `sharedStrings.xml` und Inline-Texten der Blätter) wird ersetzt. Bilder,
  Tabellen, Formatvorlagen, Kopf- und Fußzeilen, Namensräume bleiben byte-gleich.
- **Teile eines Absatzes:** Nachbarläufe mit gleicher Formatierung sind ein Teil. Mehrere Teile
  stehen als `⟦1⟧…⟦/1⟧` im Text; bleiben die Marken in der Übersetzung, behält jeder Teil seine
  Formatierung (fett mitten im Satz). Ohne Marken kommt der ganze Absatz in den ersten Teil.
- **Was nicht übersetzt wird:** Stücke nur aus Zahlen, Beträgen, Datumsangaben, URLs oder
  E-Mail-Adressen; Formeln (Excel), Feldcodes (Word, `w:instrText`) und Blattnamen bleiben.
- **PowerPoint:** Wird der Text einer Folie deutlich länger, bekommen die Textfelder ohne eigene
  Einstellung `<a:normAutofit/>`: PowerPoint verkleinert den Text im Feld.
- **Text und Markdown:** Blöcke zwischen Leerzeilen; die Leerzeilen bleiben.
- **PDF → PDF (mit PyMuPDF):** Blöcke mit ihren Teilen (Schrift, Größe, Farbe, fett, kursiv).
  Der alte Text wird ohne Füllung geschwärzt, Bilder und Linien bleiben. Die Übersetzung kommt in
  der eingebetteten Schrift, wenn sie alle Zeichen hat, sonst in einer ähnlichen Systemschrift je
  Art und Schnitt; umbrochen und notfalls kleiner, rechts nach links für Arabisch und Hebräisch.
  Gescannte Seiten werden erkannt und überschrieben. Ohne PyMuPDF bleibt der alte Weg (pdfplumber,
  pypdf, reportlab, eine Schrift). Ist das Ziel `.docx`, entsteht eine Word-Datei, ein Absatz je Block.
- **Bilder:** Der Text wird erkannt (`ue_ocr.py`), zu Absätzen gefügt und nach der Übersetzung in
  der Farbe des Textes auf die Hintergrundfarbe geschrieben; Ziel dasselbe Format, `.pdf`
  (durchsuchbar) oder `.docx`.
- Grenzen: 30 MB, ausgepackt 300 MB, keine Pfade mit `..`; das Ziel wird nie überschrieben.

## Tests

```sh
cd uebersetzungen && npm run check    # node --test + python -m unittest
```
