# opencode-uebersetzungen

Übersetzungen für die Brain-Agent-App und für Chats: Text, Audio und Dokumente. Vorschlag und
Entscheidungen: [`docs/vorschlag-uebersetzungen.md`](../docs/vorschlag-uebersetzungen.md).

| Teil | Datei |
|---|---|
| Skill für das Modell im Chat (ein Dokument übersetzen) | `skills/uebersetzen/SKILL.md` |
| Zerlegen und Zurückschreiben (Python ≥ 3.10, nur Standardbibliothek) | `skills/uebersetzen/scripts/uebersetzen.py` |
| Server-Teil: kopiert den Skill, kein Werkzeug, kein Hook | `server.js` |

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
(`python-env/venv`), sonst `python3`, `python` oder `py -3`.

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
- **PDF → PDF:** Textzeilen (pdfplumber, mit Größe, Fett, Farbe) werden zu Blöcken. Beim Anwenden
  löscht pypdf den Text der Seiten (`remove_text`), Bilder, Linien und Flächen bleiben; reportlab
  schreibt die Übersetzung an die Stelle jedes Blocks, notfalls kleiner, in einer Unicode-Schrift
  (Arial Unicode, Arial, DejaVu). Gescannte Seiten ohne Text, Formularfelder und die
  Originalschriften gehen nicht. Ist das Ziel `.docx`, entsteht eine Word-Datei, ein Absatz je Block.
- Grenzen: 30 MB, ausgepackt 300 MB, keine Pfade mit `..`; das Ziel wird nie überschrieben.

## Tests

```sh
cd uebersetzungen && npm run check    # node --test + python -m unittest
```
