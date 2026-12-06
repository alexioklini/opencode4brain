# Plan: Eine Art Wissenssammlung – Dateien immer, Seiten auf Wunsch

Stand 06.12.2026 · Entwurf, noch nicht umgesetzt. Betrifft das Wiki-Plugin (`wiki/`, zuletzt 1.8.0)
und die Wissen-Seite in Brain Agent (`setup/wissen.go`, `setup/ui/wissen.js`).

## Ausgangslage

Heute gibt es zwei Arten, die sich für den Benutzer gleich anfühlen, aber Gegensätzliches tun:

- **Ordner durchsuchbar (Korpus)**: Das Feld „Ordner“ meint die Quellen. Der Index liegt in
  `<erster Ordner>/.wiki`, weitere Ordner haben dort nichts Eigenes. Die Suche findet nur
  Dateiname, Ordner, Titel und Überschriften (`corpus.py` `search`), keinen Volltext.
- **Wissenssammlung (LLM-Wiki)**: Das Feld „Ordner“ meint den Zielordner der Seiten. Beim
  Anlegen werden keine Quellen abgefragt; Dateien kommen später über „Dateien aufnehmen …“,
  die Seiten erst über einen Chat.
- Beide lesen Unterordner immer mit (`iter_source_files`); fest ausgelassen werden nur `.git`,
  `node_modules`, `__pycache__`, Punktordner u. Ä. Weder „Unterordner ja/nein“ noch eigene
  Ausschlussmuster sind einstellbar.
- Technisch teilen beide schon Import, `.wiki-cache/imports/index.json`, Umwandlung, OCR,
  PII-Vorbereitung, Listen und Rechte. Getrennt sind sie durch `corpus.json` und die Weichen
  `is_corpus(root)` in `wiki.py` (search, import, reindex, sources, pending, list, status).

## Festlegungen des Auftraggebers (06.12.2026)

1. **Eine Art Sammlung.** Die Dateiebene (heute Korpus) hat jede Sammlung immer; Seiten
   (heute LLM-Wiki) kommen nur dazu, wenn der Benutzer es will.
2. **Kein Kopieren.** Quellen werden nur am Ort gelesen; `--copy` und `raw/` entfallen.
3. **Seiten nur für ausgewählte Dateien oder nach Dateityp**, nie pauschal für alles.

## Ziel

- Eine Sammlung hat **einen Ablageort** (eigenes Feld, Vorgabe z. B. `~/Wissen/<Name>`) und
  **beliebig viele Quellen** (Ordner oder Dateien), gleichrangig.
- Jede Quelle hat: **Unterordner einbeziehen** (ja/nein), **Ausschließen** (Muster),
  **.gitignore beachten** (ja/nein), Höchstgröße je Datei.
- **Dateiebene immer**: Dateiliste, umgewandelte Texte, Abgleich, PII-Vorbereitung.
- **Seitenebene optional**: Seiten für einzeln gewählte Dateien und/oder für gewählte
  Dateitypen (z. B. „PDF und Word ja, Code nein“). Neue passende Dateien beim Abgleich werden als
  „noch nicht zusammengefasst“ vorgemerkt.
- **Suche** liefert immer Dateien und, wo vorhanden, Seiten; eine Datei mit Seite erscheint
  über ihre Seite.
- Bestehende Korpora und Wikis laufen ohne Zutun des Benutzers weiter.

## Umsetzung

### 1. Wiki-Plugin (`wiki/skills/llm-wiki/scripts/`)

- **Markierung**: eine Datei für alle Sammlungen (Vorschlag `collection.json`), mit `sources`
  (je `path`, `recursive`, `exclude`, `gitignore`, `max_size`, `file`) und `pages`
  (`enabled`, `types`: Liste von Endungen, `files`: einzeln gewählte). `corpus.json` und die
  bisherige Wiki-Konfiguration werden beim ersten Zugriff gelesen und übernommen.
- **Zwei Indexdateien**: `files.md` (Dateiliste, heute `index.md` des Korpus) und `index.md`
  (Seiten). Heute überschreiben sich die beiden.
- **Import**: Quellen immer merken (auch bisher bei Wikis nicht); `recursive`, `exclude`,
  `gitignore` in `iter_source_files` beachten; `--copy` entfernen, `raw/` alter Wikis weiter
  lesen.
- **search**: Weiche entfernen – Dateien aus `corpus.search` und Seiten aus `search_pages`
  zusammenführen.
- **pending**: Dateien ohne Seite, die laut `pages.types`/`pages.files` eine bekommen sollen.
- **sources**, **sync**, **files** für jede Sammlung.
- **Tests**: `wiki/test/test_corpus.py` und die Wiki-Tests auf die eine Art umstellen;
  Übernahme alter Korpora und Wikis eigens prüfen.

### 2. Brain Agent (`setup/wissen.go`, `setup/ui/wissen.js`)

- **Dialog „Neu anlegen“**: Name · Quellen (Liste, je Unterordner/Ausschließen) · Ablageort ·
  Seiten schreiben lassen (aus / für Dateitypen …). Keine Wahl der Art mehr.
- **Seite einer Sammlung**: Quellen, Dateien (mit Markierung „hat Seite“ / „vorgemerkt“),
  Seiten-Einstellung, Probesuche, Abgleich.
- „Dateien aufnehmen …“ und „Ordner hinzufügen …“ zu „Quelle hinzufügen …“ zusammenlegen.
- GUI ohne Interna (Pflicht vor Release).

### 3. Skill, Befehl, Doku

- `SKILL.md` und `/wiki` auf die eine Art umschreiben, dabei kürzen.
- README, `docs/wiki.md`, `docs/pii-schutz.md` vor dem Commit nachziehen.

## Weitere Festlegungen (06.12.2026)

4. **Seiten nie automatisch.** Der Abgleich merkt passende Dateien nur vor; geschrieben wird auf
   Knopfdruck (bzw. im Chat).
5. **Alles migrieren.** Die bisherigen Sammlungen sind Testbestand: Korpora ziehen aus
   `<erster Ordner>/.wiki` an einen eigenen Ablageort um, Wikis bekommen die neue Markierung.
   Keine Rücksicht auf Altformate nötig, die über die einmalige Übernahme hinausgeht.
6. **Quellcode vorerst nur als Dateiliste.** Keine Symbol- oder Volltextsuche in diesem Vorhaben.
7. **Filter je Ordner-Quelle:** Unterordner ja/nein, ganze Ordner ausnehmen, Dateiarten „alle“ /
   „nur diese“ / „alle außer diesen“. Keine Muster.
8. **Sichtbarkeit im Chat** – je Sammlung eine von zwei:
   - **Immer dabei**: in jedem Chat, unabhängig vom Arbeitsverzeichnis.
   - **Auf Anfrage**: nur wenn ausdrücklich gewählt (oder automatisch, siehe 9).
   Das bisherige „Nur wenn ausgewählt“ und der globale Knopf „Auswählen“ entfallen; ebenso die
   Wahl „Suche“ beim Anlegen.
9. **Wissen je Chat:** Oben im Chat (neben Arbeitsverzeichnis und PII) ein Knopf, der zeigt,
   welches Wissen in diesem Chat dabei ist, und ein Fenster mit allen Sammlungen zum An-/Abwählen.
   - Neuer Chat: vorausgewählt sind alle „Immer dabei“ plus die „Auf Anfrage“-Sammlungen, die zum
     aktuellen Arbeitsverzeichnis gehören.
   - Der Benutzer kann für diesen Chat alles überstimmen; die Wahl wird **je Sitzung gespeichert**
     und gilt beim Fortsetzen weiter.
   - Die Suche des Agenten richtet sich nur nach dieser Wahl.
10. **Schreibziel:** Der Agent muss beim Schreiben immer wissen, wohin. Er schreibt nur in eine
    Sammlung, die im Chat dabei ist und für die er Schreibrecht hat.

### Umsetzung zu 8–10 (Ergänzung)

- `wiki.py`: Suchmodi auf `always` / `on-demand` reduzieren (`active` → `on-demand`), `use`
  entfernen; neue Sitzungsauswahl (Datei je Sitzung unter `~/.config/opencode/`), die `search`,
  `grep` und Schreibbefehle als Ziel nutzen; ohne Sitzungsauswahl gilt die Vorbelegung aus 9.
- Zuordnung „gehört zum Arbeitsverzeichnis“: der Speicherort liegt im Arbeitsverzeichnis (12).
- Wiki-Plugin: Sitzungskennung an die Skript-Aufrufe weitergeben.
- Fenster „Wissen in diesem Chat“ an allen drei Stellen wie der PII-Dialog (Terminal, Desktop,
  Brain-Agent-App).

11. **Wohin geschrieben wird, ergibt sich aus der Sammlung**: Jede Sammlung hat ihren festen
    Speicherort. Der Agent fragt nur nach, wenn nicht klar ist, *welche* Sammlung gemeint ist
    (mehrere beschreibbare im Chat und die Anfrage nennt keine). Kein eigenes Schreibziel im
    Fenster.

12. **„Gehört zum Arbeitsverzeichnis“ entscheidet allein der Speicherort** der Sammlung: Er liegt
    im Arbeitsverzeichnis (oder ist es). Wo die Quelldateien liegen, spielt keine Rolle.

## Schnittstelle (verbindlich für alle Teile, Stand 06.12.2026)

Alle Oberflächen (App, Terminal, Desktop) arbeiten nur über `wiki.py … --json`. Namen der Befehle
und Felder sind fest; neue Felder dürfen dazukommen.

### Ablage einer Sammlung

- Speicherort = Wurzel der Sammlung: `collection.json`, `index.md` (Seiten), `files.md`
  (Dateiliste), `log.md`, Seitenordner (`sources/`, `entities/`, `concepts/`, `synthesis/`),
  `.wiki-cache/` (Umwandlungen, `imports/index.json`).
- `collection.json`:
  ```json
  {"kind": "collection", "version": 1,
   "sources": [{"path": "/abs/ordner", "file": false, "recursive": true,
                "exclude": ["/abs/ordner/Archiv"],
                "types": {"mode": "all|only|except", "kinds": ["pdf", "word"]},
                "max_size": 50}],
   "summaries": {"kinds": ["pdf", "word"], "files": ["/abs/einzeln/gewählt.xlsx"]}}
  ```
- Dateiarten (feste Schlüssel, eine Tabelle in `wiki.py`): `pdf`, `word`, `excel`, `ppt`,
  `mail`, `text`, `image`, `code`. Jede lesbare Endung gehört zu genau einer Art.
- Kein Kopieren: `--copy`/`raw/` entfallen; vorhandenes `raw/` alter Sammlungen wird weiter gelesen.
- Sichtbarkeit im Eintrag der Liste: `search` = `always` (Immer dabei) | `on-demand` (Auf Anfrage).
  `active` wird beim Lesen zu `on-demand`. Neu angelegte eigene Sammlungen: `always`.
  `active`/`use`/`default` als Auswahl entfallen.

### Befehle

| Befehl | Zweck | JSON-Antwort (Kern) |
|---|---|---|
| `init PATH --name N [--search always\|on-demand] --json` | Sammlung anlegen (immer diese eine Art; `--corpus` wird still angenommen) | `{name, path}` |
| `source add --wiki N PATH [--no-recursive] [--exclude DIR]… [--types all\|only\|except] [--kinds k,k] [--max-size MB] [-v] --json` | Quelle merken und aufnehmen (Fortschritt wie heute `import -v`) | Import-Bericht wie `import --json` |
| `source set --wiki N PATH [gleiche Schalter] --json` | Filter einer Quelle ändern, danach abgleichen | wie `source add` |
| `source remove --wiki N PATH --json` | Quelle und ihre Dateien entfernen | `{removed}` |
| `sources --wiki N --json` | Quellen mit Filtern und Zahlen | `{sources: [{path, file, recursive, exclude, types, max_size, files, unreadable, reachable}]}` |
| `sync --wiki N [-v] --json` | alle Quellen abgleichen | wie heute |
| `summaries --wiki N [--kinds k,k] [--pick FILE]… [--unpick FILE]… --json` | Dateiarten bzw. einzelne Dateien zum Zusammenfassen | `{kinds, files}` |
| `files --wiki N [--status ok\|old\|miss\|none] [--query Q] [--limit] [--offset] --json` | Dateiliste mit Zusammenfassungs-Status | `{total, counts: {ok, old, miss, none}, files: [{name, original, folder, kind, text, bytes, modified, summarized, page, status}]}` |
| `summary --wiki N --file ORIGINAL --json` | Zusammenfassung einer Datei | `{original, page, modified, summarized, status, title, markdown}` |
| `pending --wiki N --json` | was zusammenzufassen ist (`old` + `miss`) | `{files: [...wie files]}` |
| `chat --session ID [--dir D] --json` | Wissen dieses Chats | `{session, directory, changed, collections: [{name, files, pages, on, preset, writable, reachable}]}` |
| `chat --session ID [--dir D] --set N --on\|--off --json` / `--reset` | Wahl für diesen Chat ändern / zurück auf Vorgabe | wie `chat` |
| `migrate --json` | alte Korpora/Wikis in die neue Art überführen (idempotent) | `{migrated: [{name, from, to}]}` |

- `status`: `modified` = Änderungszeit der Originaldatei (ISO), `summarized` = `updated:` der
  Quellseite (`type: source`, `raw:` = Original) bzw. deren Dateizeit, `status`:
  `ok` (summarized ≥ modified), `old` (summarized < modified), `miss` (soll laut `summaries`
  zusammengefasst werden, hat keine Seite), `none` (nicht vorgesehen, keine Seite).
- `list --json` / `status --json` bleiben, `kind` ist immer `collection`; dazu `counts` wie bei `files`.

### Wissen je Chat

- Ablage: `~/.config/opencode/llm-wiki-chats/<session>.json` = `{"directory": D, "selected": [Namen]}`;
  fehlt die Datei, gilt die Vorbelegung: alle `always` + alle `on-demand`, deren Speicherort im
  Verzeichnis D liegt (oder D ist). `--reset` löscht die Datei. Dateien älter als 90 Tage werden
  beim Schreiben aufgeräumt.
- Umgebung: `LLM_WIKI_SESSION` (+ `LLM_WIKI_DIR`). Ist sie gesetzt, durchsuchen `search`/`grep`
  ohne `--wiki`/`--with`/`--all` genau die Wahl dieses Chats; Schreibbefehle ohne `--wiki` nehmen
  die eine beschreibbare Sammlung der Wahl, bei mehreren endet der Befehl mit der Liste der Namen
  (Exit 2), damit der Agent nachfragt.
- Das Wiki-Plugin (`wiki/server.js`) setzt diese Umgebung für jeden Shell-Befehl einer Sitzung
  (`tool` `execute.before` merkt Befehl→Sitzung, `shell` `create.before` setzt `env`) und nennt dem
  Modell im `context`-Hook die Sammlungen dieses Chats.

## Wünsche Terminal/Desktop an Wiki-Plugin

Stand 06.12.2026, aus der Umsetzung von `/wissen` (Plugin opencode4brain 0.16.0, `src/wissen.js`).

- **Arbeitsverzeichnis gleich bestimmen**: Terminal übergibt `--dir` = `SessionInfo.location.directory`
  der Sitzung (ohne `subpath`), Desktop `MountedSession.directory`. `wiki/server.js` sollte für
  `LLM_WIKI_DIR` dasselbe nehmen, sonst weichen Vorbelegung im Fenster und Suche des Agenten ab.
- **Fehler im JSON-Modus**: bei `--json` eine Meldung für Menschen als `{"error": "…"}` auf stdout und
  Exit ≠ 0 (z. B. unbekannter Name bei `--set`). Sonst zeigen Terminal und Desktop nur
  „Wissen konnte nicht geladen werden.“ (Tracebacks und argparse-Texte werden nie gezeigt).
- **Schnell**: `chat` läuft bei jedem Umschalten; bitte nur Liste und gespeicherte Zahlen lesen,
  keine Quellen durchgehen (Ziel < 1 s).
- **Keine Sammlungen**: `collections: []` statt Fehler (Fenster zeigt „Keine Sammlungen.“).
- `files` = Zahl der Dateien der Sammlung (wird als „1.240 Dateien“ gezeigt); Reihenfolge egal,
  die Oberflächen sortieren nach Name.

## Wünsche App an Wiki-Plugin

Stand 06.12.2026, aus der Umsetzung in Brain Agent (setup 0.13.0, `setup/wissen.go`, `setup/ui/wissen.js`).
Die App ruft nur die Befehle der Schnittstelle oben; wo etwas fehlt, zeigt sie es einfach nicht.

- **Reihenfolge von `files`**: Die App blättert seitenweise (`--limit 25 --offset …`), sortiert also
  nicht selbst. Bitte `old`, `miss`, `ok`, `none`, darin die zuletzt geänderte Datei zuerst.
- **`counts` in `files` immer über die ganze Sammlung**, auch mit `--status`/`--query` (die Kacheln
  zeigen sie unverändert, `total` gilt für den Filter).
- **`summaries --kinds ""`** (leerer Wert) schaltet alle Dateiarten ab; die App schickt so das
  Abwählen des letzten Chips.
- **`status --json`: `last_sync`** (ISO-Zeit des letzten Abgleichs oder Aufnehmens) für die Zeile
  „Abgeglichen …“; ohne das Feld nimmt die App `last_import.created`.
- **`summary` ohne Seite**: kein Fehler, sondern `markdown: ""` mit `modified`, `status` (die App
  zeigt dann „Noch keine Zusammenfassung.“). `markdown` gern ohne Kopf (`---`); die App entfernt
  ihn sonst selbst.
- **`init` in einen vorhandenen leeren Ordner**: Die App legt den Speicherort vorher an
  (`~/Wissen/<Name>` oder gewählt) und ruft `init` ohne `--search` (Vorgabe `always`).
- **Fortschritt von `source add|set -v`** in der Form `[ n/ gesamt] <Wort> <Pfad>` auf stderr, wie
  heute `import -v` – die App liest nur diese Zeilen.
- **`summaries --pick`** auch für Dateien außerhalb der gewählten Arten: Die App merkt so von Hand
  gewählte Dateien vor, bevor sie den Chat „Zusammenfassen“ öffnet.
- **`chat --session ID --dir D --set N --on --json`** gleich nach dem Anlegen eines Chats: Die App
  schaltet damit die Sammlung im Chat „Wissen: N“ ein, in dem die Zusammenfassungen geschrieben
  werden.
- **`migrate --json`** läuft bei jedem Start der App (im Hintergrund, Fehler werden ignoriert):
  bitte schnell, wenn nichts zu tun ist.

## Abweichungen Wiki-Plugin

Stand 06.12.2026, Umsetzung in `opencode-wiki` 2.0.0. Nichts aus der Schnittstelle oben ist
umbenannt oder entfallen; dazugekommen bzw. genauer festgelegt:

- **Fehler bei `--json`**: zusätzlich `{"error": "…", "code": N}` auf stdout, Exit ≠ 0 (Wunsch
  Terminal/Desktop). Mehrere beschreibbare Sammlungen ohne `--wiki`: Exit 2, Namen sortiert in
  `error`.
- **Namen** wie eingegeben: Buchstaben jeder Schrift (ä ö ü ß), Ziffern, Leerzeichen, `.`, `_`,
  `-`; kein Komma (Namenslisten bei `--with`), kein Pfadzeichen, nicht mit Punkt/Leerzeichen am
  Ende. Speicherort ohne Pfad: `~/Wissen/<Name>` (ungültige Pfadzeichen ersetzt; `LLM_WIKI_HOME`
  überschreibt `~/Wissen`). Alte Namen gelten weiter.
- **`files`**: Zeilen zusätzlich mit `title`; Antwort zusätzlich `wiki`, `offset`. `page` ist der
  Pfad der Seite relativ zum Speicherort mit `.md` (z. B. `sources/bericht.md`), leer ohne Seite.
  `modified` ISO mit Sekunden (Stand beim letzten Abgleich), `summarized` = `updated:` wie
  geschrieben (oft nur Datum; dann wird tageweise verglichen). Reihenfolge `old`, `miss`, `ok`,
  `none`, darin jüngste Änderung zuerst; `counts` immer über die ganze Sammlung, `total` für den
  Filter. `--query` sucht in Name, Titel und Ordner (Wörter ab 2 Zeichen). `kind` ist die
  Dateiart; die Art der Umwandlung steht in `.wiki-cache/corpus/files.json` als `conversion`.
- **`pending`**: Antwort `{wiki, counts, files}` (die früheren Felder `imported`, `with_page`,
  `pending` entfallen).
- **`summary`**: zusätzlich `text` (Textfassung); `markdown` ohne Kopf. Datei, die nicht zur
  Sammlung gehört: Exit 2.
- **`summaries`**: `--kinds ""` und `--kinds none` = keine Art; Antwort zusätzlich `wiki`.
- **`source add|set`**: Antwort wie `import --json` mit `corpus` und gleichlautend `collection`
  (`{files, unreadable, removed}`) sowie `source_spec`; Zähler `skipped.filtered` für per Art
  ausgelassene Dateien. `--exclude` darf relativ zur Quelle sein (gespeichert absolut).
  Zusätzliche Schalter für `set`: `--recursive` (wieder mit Unterordnern), `--clear-exclude`,
  `--types all`. `set` auf eine unbekannte Quelle: Exit 2.
- **`source remove`**: `{wiki, source, removed: [Pfade], files}`. Dateien, die auch unter einer
  anderen Quelle liegen, bleiben.
- **`status --json`**: zusätzlich `last_sync` (auch in `collection.json`; sonst Zeit des letzten
  Manifests), `counts`, `files`, `unreadable`, `sources`, `summaries`; `in_search` in `wikis`
  heißt jetzt „immer dabei“.
- **`list --json`**: `default` und `current` entfallen (Auswahlmechanismus weg); `files`, `pages`,
  `counts` je Eintrag.
- **`chat`**: Zeilen zusätzlich `search`; `files` ist die gespeicherte Zahl aus der Dateiliste,
  `pages` gezählt ohne Lesen (schnell, Ziel < 1 s). Ohne `--session` und ohne Umgebung: die
  Vorbelegung (nur Anzeige); `--set`/`--reset` brauchen eine Sitzung. `--dir` fehlt: gespeichertes
  Verzeichnis, sonst `LLM_WIKI_DIR`, sonst Arbeitsverzeichnis – beim ersten `--set` also `--dir`
  mitgeben. `--reset` behält für die Antwort das bisherige Verzeichnis. Keine Sammlungen:
  `collections: []`. `LLM_WIKI_CHATS` überschreibt den Ablageordner (Tests).
- **Sitzung ohne Plugin-Hook**: Fehlt `LLM_WIKI_SESSION`, nimmt `wiki.py` `OPENCODE_SESSION_ID`
  (setzt opencode 2.4.4 für jeden Shell-Befehl des Agenten; bei Unteragenten deren eigene
  Sitzung). `LLM_WIKI_DIR` ist das Verzeichnis der Hauptsitzung (`location.directory`), wie es
  Terminal und Desktop für `--dir` nehmen.
- **Plugin-Hooks**: Das Bash-Werkzeug heißt in opencode 2.4.4 `shell`; gemerkt wird jeder
  Werkzeugaufruf mit `input.command`. Zuordnung im Shell-Hook über den Befehlstext; hat ein anderes
  Plugin ihn geändert (z. B. PII-Platzhalter zurückgesetzt), der jüngste Aufruf der letzten 5 s.
  Hinweis an das Modell (englisch, ein Satz, nur wenn Sammlungen an sind), je Chat 20 s gepuffert.
  Geprüft mit opencode 2.4.4 (`opencode run --standalone`): der Shell-Befehl sah
  `LLM_WIKI_SESSION`, `LLM_WIKI_DIR` und den Hinweis im Kontext.
- **`migrate`**: Antwort zusätzlich `skipped` (`[{name, from, to, skipped}]`) und bei
  gleichzeitigem Lauf `busy: true` (Sperrdatei `~/.config/opencode/llm-wiki-migrate.lock`, 10 min).
  Ein Korpus zieht nur um, wenn er in einer seiner Quellen liegt; belegtes Ziel → `<Name>-2`.
  Frühere Wikis: aufgenommene Dateien ohne Seite kommen nach `summaries.files`. Das Plugin startet
  `migrate` selbst einmal nach jeder neuen Version.
- **Entfallen**: `use`, `config --default`, `search/grep --only-active`, `import --copy`
  (Fehler); `--corpus` bei `init` wird still angenommen, `sync --drop` bleibt verdeckt als
  `source remove`.
- **`search --json`**: `kind` je Treffer `page` oder `file` (früher `corpus`), `wiki_name` immer
  gesetzt. Eine gefundene Datei mit Seite kommt als Seite mit `text` = Textfassung.

## Fehlergründe (verbindlich, Nachtrag 06.12.2026)

Mit `--json` schreibt `wiki.py` jeden Fehler (auch Argumentfehler und unerwartete Ausnahmen) als
`{"error": "<englischer Text fürs Modell>", "code": <Exit>, "reason": "<Grund>"}` auf stdout.
Oberflächen zeigen **nie** `error`, sondern nur den festen deutschen Satz zum `reason`:

| reason | Satz |
|---|---|
| `unknown` | Die Sammlung gibt es nicht mehr. |
| `exists` | Den Namen gibt es schon. |
| `invalid_name` | Der Name ist nicht zulässig. |
| `not_empty` | Der Ordner ist nicht leer. Bitte einen leeren Ordner wählen. |
| `inside_source` | Der Speicherort darf nicht in einer Quelle liegen. |
| `not_source` | Die Quelle gibt es nicht mehr. |
| `unreachable` | Nicht erreichbar. |
| `no_permission` | Keine Berechtigung. |
| `several_writable` | (nur fürs Modell; Oberflächen wie `other`) |
| `busy` | Läuft gerade schon. |
| `other` / fehlt | Das hat nicht geklappt. |

Weitere Festlegung: Die Vorauswahl „Auf Anfrage im Arbeitsverzeichnis“ gilt nicht, wenn das
Verzeichnis der Home-Ordner ist (sonst wären dort alle `~/Wissen/*` vorausgewählt).
