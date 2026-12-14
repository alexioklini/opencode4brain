# opencode-ansichten

Ansichten für die Brain-Agent-App: Das Modell antwortet mit einer Seite aus festen Bausteinen
(Tabelle, Diagramm, Kennzahl, Formular, Brief …) statt mit Text, die App zeichnet sie. Dieses
Plugin bringt alles außer der App-Anbindung:

| Teil | Datei |
|---|---|
| Skill für das Modell (wann eine Ansicht, Format lesen, prüfen, Platzhalter) | `skills/brain-ansichten/SKILL.md` |
| Format und Prüfung (Python ≥ 3.10, nur Standardbibliothek) | `skills/brain-ansichten/scripts/ansichten.py` |
| Renderer (Vanilla JS, SVG-Diagramme) und Aussehen | `skills/brain-ansichten/ui/board.js`, `ui/board.css` |
| Testfälle (gelten für Python und JavaScript) | `test/boards/` |
| Vorschau zum Entwickeln | `dev/board-preview.html` |

Menü, Läufe und das Erkennen von `brain-ansicht`-Blöcken im Chat macht brain-setup (`setup/`);
es liest Renderer und Prüfung aus dem installierten Skill. Plan: [`docs/plan-ansichten.md`](../docs/plan-ansichten.md),
Umsetzung: [`docs/plan-ansichten-umsetzung.md`](../docs/plan-ansichten-umsetzung.md).

## Installation

```sh
opencode plugin add "git+https://github.com/alexioklini/opencode4brain.git#ansichten-v1.0.0::path:ansichten"
```

oder aus einem Ordner mit `install.sh` (macOS/Linux) bzw. `install.ps1` (Windows): kopiert das
Plugin nach `~/.config/opencode/plugins/opencode-ansichten/`. Danach opencode neu starten.

Beim Start kopiert das Plugin `skills/brain-ansichten/` (mit `scripts/` und `ui/`) nach
`~/.config/opencode/skills/brain-ansichten/`. In `.opencode-ansichten-version` steht die Version:
fehlt etwas oder ist sie älter, wird der Ordner neu geschrieben; ist sie gleich oder neuer, bleibt
er. Im Skill wird `python scripts/ansichten.py` zum vollen Aufruf: die Python der gemeinsamen
Umgebung (`~/.config/opencode/python-env/venv`, Windows `%APPDATA%\opencode\python-env\venv`),
sonst `python3`, `python` oder `py -3` (3.10+) – dieselbe Reihenfolge wie brain-setup. Pfade
stehen unter Windows mit `/` und, wo nötig, in doppelten Anführungszeichen (Git Bash).

## Befehle

```sh
P=~/.config/opencode/skills/brain-ansichten/scripts/ansichten.py
python3 $P schema                                   # Format für das Modell (Bausteine, Ausdrücke, Grenzen, Beispiel)
python3 $P check seite.json                         # Seite prüfen; auch eine ganze Antwort mit ```brain-ansicht-Block
python3 $P check - < antwort.md                     # von stdin
python3 $P check seite.json --data daten.json       # dazu die Datendatei eines Laufs (nur wenn die Seite gültig ist)
python3 $P check seite.json --json                  # maschinenlesbar
python3 $P check-data seite.json daten.json --json  # Datendatei gegen ihre Seite (wie check --data)
python3 $P eval seite.json daten.json 'sum(antraege.betrag)' --json   # ein Ausdruck über alle Zeilen
```

Exitcode 0 = gültig, 1 = Fehler gefunden, 2 = falscher Aufruf oder Datei nicht lesbar.

brain-setup ruft nur `check … --json`, `check-data … --json` und `eval … --json` auf (`setup/board_plugin.go`,
`setup/board_fetch.go`); eine eigene Prüfung hat es nicht mehr. Ohne `--json` (für das Modell):
`{"ok": true, "blocks": 6}` oder
`{"ok": false, "problems": ["unknown-column antraege.betrg (layout[1].y)", …]}`. Mit `--json`:

```json
{"ok": false,
 "problems": [{"code": "unknown-column", "detail": "antraege.betrg", "at": "layout[1].y"}],
 "info": {"datasets": {"antraege": {"betrag": "money"}}, "inline": ["antraege"], "blocks": 3, "types": ["row", "kpi", "table"]}}
```

`detail` und `at` sind immer da (leer, wenn es nichts gibt). Bei unlesbarer Datei:
`{"ok": false, "error": "…", "problems": [], "info": null}`.

`eval` (für „Nur melden, wenn“ in brain-setup) rechnet einen Ausdruck – z. B. den `value` eines `kpi` – über alle
Zeilen der Seite und der Datendatei, ohne Filter; Eingaben (`$name`) haben keinen Wert. Antwort
`{"ok": true, "value": 12.5}` (`null` = kein Wert), Exitcode 0. Ist Seite, Datendatei oder Ausdruck fehlerhaft:
`{"ok": false, "error": "…"}`, Exitcode 2.

## Format kurz

`{"board": 1, "title": …, "data": {datensatz: {"columns": {spalte: typ}, "rows": [...]}}, "filters": [...], "layout": [...]}`.
23 Bausteine, Datentypen `text number money percent date month datetime bool tone mail termin` (percent: 12.5 =
12,5 %; `mail`/`termin`: die `id` von brain-mail, ab 1.1.0 – die Tabelle zeigt einen Knopf »Mail öffnen«/»Termin
öffnen«, der sie über Brain Setup im Mailprogramm öffnet, Excel lässt die Spalte weg), Ausdrücke `count sum avg min max share round rate pow if`. Ohne `rows` kommen die Zeilen
aus `daten.json` des Laufs. Höchstens 40 Bausteine, 64 KB Seite (200 KB mit Zeilen), 5 MB und
50 000 Zeilen je Datensatz in der Datendatei. Vollständig: `ansichten.py schema`.

Zusätzlich zur früheren Go-Prüfung meldet `ansichten.py` stehen gebliebene PII-Platzhalter (`[[PERSON_1]]`,
`[[EMAIL_ADDRESS_2v2]]`) als `pii-placeholder` – in der Seite, in Zeilen im Block und in der
Datendatei.

## Tests

```sh
cd ansichten
npm run check     # = node --test test/*.test.mjs && python3 -m unittest discover -s test
```

`test/board.test.mjs` (Renderer), `test/server.test.mjs` (Installation), `test/test_ansichten.py`
(Prüfung, Ausdrücke, `eval`). Die Fälle in `test/boards/` lesen Python und JavaScript; die PII-Fälle stehen
getrennt in `pii.json` (aus der Zeit, als auch Go sie las). brain-setup testet seine Aufrufe mit einem
Stellvertreter für `ansichten.py` (`setup/board_plugin_test.go`, `setup/board_fetch_test.go`). Vorschau: im Hauptverzeichnis
`python3 -m http.server 8123`, dann
`http://localhost:8123/ansichten/dev/board-preview.html?page=a01-rhapsody&scheme=dark`.

## Release

Eigene Version und eigene Tags `ansichten-vX.Y.Z`; Manifest-Eintrag
`git+https://github.com/alexioklini/opencode4brain.git#ansichten-vX.Y.Z::path:ansichten`.
Stand 1.0.0: nicht released.

**1.0.4** (13.12.2026): »Erstelle ein Dashboard / eine Übersicht …« heißt eine Ansicht im Chat, keine HTML- oder Bilddatei (Canto 4 schrieb sonst eine HTML-Seite; win-test, Beta 133). Der Skill infografik verweist für Dashboards und Tabellen im Chat auf brain-ansichten. Ein Formular für fehlende Angaben beginnt leer (Rhapsody füllte Betrag, Zins und Laufzeit selbst vor; beide VMs).
