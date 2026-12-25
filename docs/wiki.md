# Wissenssammlungen in opencode: das Plugin `opencode-wiki`

Stand: 07.12.2026 · Plugin `opencode-wiki` 2.0.3 · opencode ≥ 2.4.1

Dieses Dokument beschreibt das ganze Konstrukt: was eine Sammlung ist, wie Quellen aufgenommen
und umgewandelt werden, wann Zusammenfassungen entstehen, welches Wissen ein Chat sieht, wie
gesucht wird, wie Listen und Rechte wirken, was auf der Platte liegt und wie die Texte beim
PII-Dienst vorab geprüft werden. Installation und Bedienung in Kurzform stehen in
[`wiki/README.md`](../wiki/README.md); der PII-Dienst selbst in [`pii-schutz.md`](pii-schutz.md);
die Schnittstelle für die Oberflächen in [`plan-wissen-vereint.md`](plan-wissen-vereint.md).

Kurzfassung: **Eine Sammlung macht Ordner und Dateien durchsuchbar; Zusammenfassungsseiten
schreibt das Modell nur für gewählte Dateiarten oder Dateien. Jeder Chat sieht die Sammlungen,
die für ihn gewählt sind, und der Agent liest immer die Textfassung, nie das Original.**

## 1. Aufbau

| Teil | Wo | Aufgabe |
|---|---|---|
| `server.js` | Plugin, läuft in opencode | kopiert Skill und Befehl nach `~/.config/opencode`, gibt jedem Shell-Befehl die Sitzung mit und nennt dem Modell das Wissen des Chats |
| Skill `llm-wiki` | `~/.config/opencode/skills/llm-wiki/SKILL.md` | sagt dem Modell, wann und wie es die Skripte aufruft |
| `scripts/wiki.py` | im Skill | alle Befehle: anlegen, aufnehmen, suchen, Listen, Rechte, Status |
| `scripts/corpus.py` | im Skill | Dateiebene (Markierung, Dateiliste, Namenssuche, Streichen) und Anmelden beim PII-Dienst |
| `scripts/markitdown_convert.py`, `msg_extract.py`, `ocr_router.py` | im Skill | Umwandeln von PDF, Office, Outlook-`.msg` und Scans in Markdown |
| `scripts/wiki_cmd.py` | im Skill | der Chat-Befehl `/wiki …` |
| `gui-experimental.cjs` | Plugin, Desktop-App | Side-Panel mit Kennzahlen, der Liste der Sammlungen und dem Formular „Neue Sammlung“ – ungenutzt, seit opencodes Desktop-App nicht mehr verteilt wird (brain-setup 0.36.0, opencode 2.6.4 lädt keine Electron-Plugins); dieselben Aufgaben hat Brain Agent unter »Wissen« |

Grundsätze:

- **Keine eigenen Werkzeuge.** Das Plugin gibt dem Modell kein Tool. Das Modell ruft über die
  Shell lokal installierte Programme auf (Python, markitdown) und liest mit `read`. Der Skill
  beschreibt, wie.
- **Nur Dateien.** Keine Datenbank, keine Einbettungen, kein Hintergrunddienst, kein Polling.
  Alles Abgeleitete liegt in `<Speicherort>/.wiki-cache/` und lässt sich neu erzeugen.
- **Nur Standardbibliothek** in `wiki.py` und `corpus.py`; sie laufen unter macOS, Linux und
  Windows (UNC-Freigaben, mehrfache Versuche bei wackeligen Freigaben).
- **Kein Modell beim Aufnehmen.** Umwandeln und Listen kosten nichts. Ein Modell schreibt nur,
  wenn der Benutzer Zusammenfassungen anstößt – oder wenn OCR eingeschaltet ist.

## 2. Eine Art Sammlung (ab 2.0.0)

Bis 1.8.0 gab es den **Korpus** (Dateien eines Ordners, gelistet) und das **Wiki** (Seiten, die
das Modell schreibt). Seit 2.0.0 ist beides eine Art: **Dateien immer, Seiten auf Wunsch.**

| | |
|---|---|
| Dateiebene (immer) | Quellen, Dateiliste, Textfassungen, Abgleich, PII-Vorbereitung – nur das Skript, kein Modell |
| Seitenebene (auf Wunsch) | Zusammenfassungen (`sources/`) und verknüpfte Seiten (`entities/`, `concepts/`, `synthesis/`) – schreibt das Modell, nur für gewählte Dateiarten oder Dateien |
| Suche | Dateien über Name, Ordner, Titel, Überschriften; Seiten über ihren Text; eine Datei mit Seite erscheint über die Seite |
| Erkennbar an | `collection.json` im Speicherort (frühere: `corpus.json` bzw. `index.md` + `log.md`) |

Festlegungen: Quellen werden nie kopiert (`--copy` und `raw/` entfallen; ein altes `raw/` wird
weiter gelesen). Seiten entstehen nie automatisch: Der Abgleich merkt passende Dateien nur vor.
Quellcode wird nur gelistet.

## 3. Was auf der Platte liegt

```
<Speicherort>/              Vorgabe ~/Wissen/<Name>
  collection.json      Markierung: Quellen mit Filtern, was zusammengefasst werden soll
  files.md             vom Skript: eine Zeile je Datei (höchstens 2 000)
  index.md             vom Skript: eine Zeile je Seite
  log.md               nur anhängen: eine Zeile je Vorgang
  sources/             eine Zusammenfassung je Datei (Kopf `raw:` = Original)
  entities/            Personen, Organisationen, Produkte, Dokumente
  concepts/            Methoden, Begriffe
  synthesis/           Antworten, die es wert sind, behalten zu werden
  .wiki-policy.json    Rechte dieser Sammlung (optional)
  .wiki-cache/         abgeleitet, löschbar (siehe unten)
```

| In `.wiki-cache/` | Inhalt |
|---|---|
| `parsed/<Name>.<Prüfsumme>.md` | Textfassung eines umgewandelten Originals; bei `.msg` daneben ein Ordner mit den Anhängen |
| `imports/index.json` | Verzeichnis der aufgenommenen Dateien (siehe 4.3) |
| `imports/import-<Zeit>.json` | Manifest eines Imports: je Datei Quelle, Textfassung, Art, Zustand |
| `corpus/files.json` | die Dateiliste, aus `index.json` erzeugt (Name, Ordner, Original, Textfassung, Titel, Überschriften, Größe, Änderungszeit, Art) |
| `pii/state.json` | Kennung beim PII-Dienst und was zuletzt geschickt wurde |
| `corpus/counts.json` | gespeicherte Zahlen für `list` (Dateien, Seiten, Status) |
| `dashboard.json`, `dashboard.html` | nur nach `wiki.py dashboard` ohne `--out` (das Side-Panel schreibt in einen Temp-Ordner) |

`collection.json`:

```json
{ "kind": "collection", "version": 1, "last_sync": "2026-12-06T10:40:00",
  "sources": [ { "path": "D:\\projekte\\hafen", "file": false, "recursive": true,
                 "exclude": ["D:\\projekte\\hafen\\Archiv"],
                 "types": { "mode": "except", "kinds": ["code"] }, "max_size": 50 } ],
  "summaries": { "kinds": ["pdf", "word"], "files": ["D:\\projekte\\hafen\\liste.xlsx"] } }
```

**Dateiarten** (eine Tabelle in `wiki.py`, jede lesbare Endung gehört zu genau einer): `pdf`,
`word` (`.docx .doc .docm .odt .rtf .epub`), `excel` (`.xlsx .xls .xlsm .ods .csv .tsv`), `ppt`,
`mail` (`.msg`), `text` (`.txt .md .markdown .rst .log`), `image`, `code` (alles übrige Lesbare:
`.py .js .sql .json .xml .html …`).

## 4. Aufnehmen

### 4.1 Ablauf

`wiki.py source add <Ordner|Datei|Freigabe> --wiki <Name>` (früher `import`/`ingest`, beide gehen
weiter):

1. Die Quelle wird mit ihren Filtern in `collection.json` gemerkt: `--no-recursive` (ohne
   Unterordner), `--exclude DIR` (ganze Ordner auslassen, mehrfach), `--types all|only|except
   --kinds k,k` (Dateiarten), `--max-size MB` (Vorgabe 50). Immer ausgelassen werden versteckte
   Ordner (Name beginnt mit `.`), `.git`, `node_modules` und ähnliche, Sperrdateien (`~$…`),
   `Thumbs.db` und nicht unterstützte Endungen; eine Sammlung nimmt sich nie selbst auf.
2. PDF, Office und `.msg` werden über `markitdown_convert.py` in Markdown umgewandelt
   (Ergebnis in `.wiki-cache/parsed/`). Text- und Codedateien bleiben, wo sie sind. Liegt für
   eine Datei schon eine Markdown-Fassung in `.opencode/files` neben ihr, wird auf sie
   verwiesen (Abschnitt 4.4).
3. Geschrieben werden das Manifest, `imports/index.json`, die Dateiliste, `files.md` und
   `index.md`; dazu eine Zeile in `log.md`. Dateien unter der Quelle, die die Filter nicht mehr
   erfassen, werden gestrichen – Dateien, die auch unter einer anderen Quelle liegen, nicht.

`source set PATH` ändert nur die genannten Filter (`--recursive`, `--clear-exclude`,
`--types all` heben sie auf) und gleicht die Quelle neu ab; `source remove PATH` nimmt sie samt
ihren Dateien heraus. `--dry-run` und `--limit N` (nur `import`) sind Probeläufe; `-v` schreibt
den Fortschritt je Datei als `[ n/ gesamt] <Art> <Pfad>` auf die Fehlerausgabe.

### 4.2 Dateiarten

| Art | Endungen | Was gelesen wird |
|---|---|---|
| Office und PDF | `.pdf .docx .xlsx .xls .pptx .epub`; `.rtf .odt .ods .odp` (und `.doc` am Mac) nur mit der Python-Umgebung und dem Skill `office-files` von `opencode4brain` (Abschnitt 4.4); `.ppt` und sonst `.doc` scheitern | das Markdown in `parsed/` oder die Fassung in `.opencode/files` neben der Datei |
| Outlook | `.msg` | Betreff, Beteiligte, Text; Office/PDF-Anhänge werden mit umgewandelt; angehängte Mails stehen mit ihren Anhängen darunter (ab wiki 2.0.19) |
| Text, Daten, Code | `.txt .md .csv .xml .json .yaml .html .py .sql .jcl .cbl …` | die Datei selbst |
| Bilder | `.png .jpg .jpeg .tif .tiff .bmp .webp .gif` | nur mit OCR (Abschnitt 8) |

`read` liefert in opencode für ein PDF oder eine Office-Datei keinen Text. Deshalb gilt
überall: **Gelesen wird die Textfassung.** Suche, Dateiliste und Quellenseiten nennen sie als
`Text:` neben `Original:`.

### 4.3 Das Verzeichnis der Importe

`imports/index.json` hat je **Inhalt** (SHA-256 der Datei) einen Eintrag:

| Feld | Bedeutung |
|---|---|
| `source` | Pfad des Originals (der zuletzt gesehene, wenn mehrere denselben Inhalt haben) |
| `raw` | wie `source`; bei Sammlungen aus der Zeit von `--copy` der Pfad unter `raw/` |
| `markdown` | die Textfassung; bei Textdateien die Datei selbst; leer, wenn die Umwandlung keinen Text ergab |
| `kind` | `text`, `msg`, `ocr` oder die Art, die der Umwandler meldet (z. B. `markitdown`) |
| `imported` | wann dieser Inhalt aufgenommen wurde |
| `seen` | alle Pfade mit diesem Inhalt, je mit Größe und Änderungszeit |
| `error`, `ocr` | bei einer Datei ohne Text: der Grund und die OCR-Einstellung beim Versuch |

Daraus folgt:

- **Doppelte Inhalte** werden einmal umgewandelt; in der Dateiliste sind zwei Dateien gleichen
  Inhalts trotzdem zwei Einträge.
- **Schneller zweiter Lauf:** Sind Größe und Änderungszeit einer Datei gleich wie in `seen`,
  wird ihre Prüfsumme nicht neu gerechnet (die Datei wird nicht gelesen).
- **Geänderte Datei:** neuer Inhalt, neuer Eintrag; der alte verliert den Pfad und wird samt
  seiner Textfassung gestrichen.

### 4.4 Eine Fassung je Original (ab 1.7.0)

Das Plugin `opencode4brain` (ab 0.8.0) bringt den Skill `office-files` mit. Sein Hilfsskript
`doc2md.py` legt Markdown-Fassungen von PDF-, Office- und Outlook-Dateien in `.opencode/files`
**neben dem Original** ab, benannt wie hier: `<Name>.<erste acht Stellen der SHA-256>.md`. Damit
es je Original nur eine Fassung gibt, gilt in beide Richtungen: **Benutzt wird, was schon da
ist.**

- **Import und Abgleich:** Gibt es für eine Datei in ihrem jetzigen Stand schon eine Fassung in
  `.opencode/files` (oder am Ausweichort im Benutzerverzeichnis), wandelt `wiki.py` nicht um
  und schreibt nichts nach `.wiki-cache/parsed/`. Der Eintrag in `imports/index.json` und
  damit `Text:` in Suche, Dateiliste und `corpus/files.json` nennt diese Fassung. Der Import
  meldet die Zahl (`shared` in den Zählern).
- **Umgekehrt:** Hält eine Sammlung schon den Text einer Datei in ihrem jetzigen Stand,
  schreibt `doc2md.py` keine zweite Fassung, sondern gibt dessen Pfad aus.
- **Geändertes Original:** Wer es zuerst bemerkt, wandelt um – an dem Ort, an dem die Fassung
  lag. Lag sie neben der Datei, schreibt auch `wiki.py sync` die neue dorthin und räumt die
  alte weg; der Eintrag zeigt danach auf die neue.
- **Aufräumen:** In `.opencode/files` löscht das Wiki nie von sich aus; `prune` entfernt nur,
  was in `.wiki-cache/parsed/` liegt. Fassungen ohne Original räumt `doc2md.py` weg. Fehlt eine
  Fassung, auf die verwiesen wird, obwohl das Original unverändert da ist, wandelt der nächste
  Abgleich neu um; ist das Original weg, fällt die Zeile wie bisher.
- **Freigaben:** Sieht ein anderer Nutzer den Ordner unter einem anderen Laufwerk, wird die
  Fassung von dort gesucht, wo er das Original erreicht.
- **Bestand:** Was schon in `.wiki-cache/parsed/` liegt, bleibt dort und gilt als „schon da“.
- **Vorab-Prüfung:** unverändert; angemeldet wird der Text, den der Agent später liest, also
  gegebenenfalls die Fassung neben der Datei (Abschnitt 9).

Das Wiki sucht dafür `doc2md.py` im Skill-Ordner (`~/.config/opencode/skills/office-files`);
fehlt der Skill, verhält sich alles wie bisher. Umgekehrt sucht `doc2md.py` die Skripte des
Wikis in `skills/llm-wiki`. Die Regel für die Gültigkeit ist auf beiden Seiten dieselbe: die
Prüfsumme des Originals im Namen der Fassung.

**Gemeinsame Python-Umgebung.** Ist die Umgebung von `opencode4brain` eingerichtet
(`~/.config/opencode/python-env`, unter Windows `%APPDATA%\opencode\python-env`), benutzt
`markitdown_convert.py` sie: markitdown, `extract-msg` für Outlook und das Rendern der Seiten
für die Texterkennung laufen dann mit deren Interpreter, und weder `uv` noch ein eigens
installiertes markitdown sind nötig. Ohne sie gilt der bisherige Weg über `uv`. Seit 2.0.3
trägt `server.js` den Interpreter dieser Umgebung zuerst in Skill und Befehl ein, sonst ein
Python 3.10+ vom Suchpfad. `/usr/bin/python3` am Mac startet es nie: ohne Apples
Befehlszeilenwerkzeuge öffnet dieser Platzhalter einen Installationsdialog, mit ihnen ist es
Python 3.9. Pfade in Skill und `/wiki` stehen unter Windows mit `/` (Git Bash zerlegt
Pfade mit `\`) und in doppelten Anführungszeichen, sobald sie mehr als einfache Zeichen enthalten.
Seit 2.0.16 schreibt `server.js` den Skill auch bei gleicher Version neu, wenn er noch einen anderen
Interpreter nennt – kam die gemeinsame Umgebung erst nach der ersten Kopie, stand dort sonst für immer
`python` (unter Windows der Store-Platzhalter) – und nimmt die vorhandene Umgebung ohne Startprobe. Seit 2.0.17
nennt der Skill immer den festen Pfad der gemeinsamen Umgebung, auch bevor sie eingerichtet ist (wie die
Office-Skills): der Skill wird nur beim Start von opencode geschrieben, und eine Umgebung, die erst danach
fertig wurde, stand bis zum nächsten Start als `python` darin. Startet er nicht, sagt das Modell, dass
Wissen noch nicht bereit ist, statt ein anderes Python zu suchen.

**RTF und OpenDocument** (`.rtf .odt .ods .odp`, am Mac auch `.doc`) liest markitdown nicht
(RTF käme als Rohtext heraus). `markitdown_convert.py` gibt sie deshalb an die Leser von
`doc2md.py` weiter; ohne Umgebung und Skill meldet es für diese Endungen, was fehlt.

## 5. Sammlung

### 5.1 Anlegen

```sh
wiki.py init --name "Projekt Kreditprozess"          # ~/Wissen/Projekt Kreditprozess, immer dabei
wiki.py init D:\pfad\wissen --name kunde-a --search on-demand
wiki.py source add <Ordner> --wiki "Projekt Kreditprozess"
```

Namen dürfen Buchstaben (auch ä ö ü ß), Ziffern, Leerzeichen, `.`, `_` und `-` enthalten, kein
Komma und kein Pfadzeichen; macOS-Umlaute (zerlegt) und gewöhnliche gelten als derselbe Name.
Der Speicherort ist ein eigener Ordner: `init` legt nur in einem leeren Ordner an (oder in einer
vorhandenen Sammlung) und überschreibt nie ein `index.md` oder `log.md`, das es nicht selbst
geschrieben hat; ein voller Ordner endet mit `not_empty`, ein vergebener Name mit `exists`.
Speicherort und Quelle sind nie derselbe Ordner, und eine Quelle liegt nie im Speicherort
(`inside_source`); liegt der Speicherort in einer Quelle, bleibt er bei deren Aufnahme außen vor
(verglichen über die aufgelösten Pfade, auch durch Verknüpfungen). Neue eigene Sammlungen sind
„immer dabei“ (`--search always`).

- **Im Chat:** „mach diesen Ordner durchsuchbar“; der Skill ruft die beiden Befehle auf.
- **In der Desktop-App** (bis brain-setup 0.35; nicht mehr verteilt): im Side-Panel **Neue Sammlung …** (Ordner, Name, **Anlegen**). Der
  Hauptprozess ruft `init --name` und `source add` selbst auf und meldet, wie viele Dateien
  gelistet sind. Ein Name, der schon einer anderen Sammlung gehört, wird abgelehnt; hat die
  Sammlung den Ordner schon als Quelle, wird er dort abgeglichen, wo sie liegt.
- **In Brain Agent:** unter **Wissen** (siehe [`setup.md`](setup.md)).

### 5.2 Dateiliste und Status

`wiki.py files --wiki N` zeigt die Dateien (50 je Seite, `--offset N`, `--query Wörter`,
`--status ok|old|miss|none`), sortiert `old`, `miss`, `ok`, `none`, darin die zuletzt geänderte
zuerst; `counts` gilt immer für die ganze Sammlung, `total` für den Filter. Je Datei: Name,
Original, Ordner, Art, Textfassung, Größe, `modified` (Änderungszeit des Originals, wie beim
letzten Abgleich gesehen – keine neuen Zugriffe auf die Freigabe), `summarized` (`updated:` der
Zusammenfassung, sonst deren Dateizeit), `page` und `status`:

| Status | Bedeutung |
|---|---|
| `ok` | Zusammenfassung vorhanden und nicht älter als die Datei |
| `old` | die Datei wurde nach der Zusammenfassung geändert |
| `miss` | soll laut `summaries` zusammengefasst werden, hat keine Seite |
| `none` | nicht vorgesehen, keine Seite |

Seite und Datei gehören über den Kopf `raw:` der Seite (`type: source`) zusammen. Ein Datum ohne
Uhrzeit wird tageweise verglichen. Titel und Überschriften kommen ohne Modell aus den ersten 400
Zeilen der Textfassung. `files --unreadable` nennt die Dateien ohne Text mit Grund.

### 5.3 Zusammenfassungen

`summaries --kinds pdf,word` legt die Dateiarten fest (`--kinds ""` oder `none`: keine),
`--pick <Datei>`/`--unpick <Datei>` einzelne Dateien, auch außerhalb der Arten. `pending` listet,
was zu schreiben ist (`old` und `miss`); `summary --file <Original>` gibt Status und Text der
Seite (ohne Kopf; ohne Seite `markdown: ""`). Geschrieben wird im Chat: Der Agent liest die
Textfassung, schreibt `sources/<slug>.md` mit `raw:` und `updated:` und ruft `relink` und
`reindex` auf.

### 5.4 Abgleich

`wiki.py sync [--wiki <Name>]` durchläuft jede gemerkte Quelle mit ihren Filtern neu:

- Neue und geänderte Dateien werden umgewandelt, unveränderte nicht gelesen.
- Dateien, die es nicht mehr gibt oder die die Filter nicht mehr erfassen, werden gestrichen –
  **nur unter Quellen, die gerade erreichbar sind.** Ein Ordner, der fehlt, gilt als offline,
  nie als geleert.
- Eine Datei, die keinen Text ergab und sich nicht geändert hat, wird erst wieder versucht,
  wenn sie sich ändert oder die OCR-Einstellung wechselt.
- Ein Manifest entsteht nur, wenn sich etwas geändert hat; `last_sync` steht in `collection.json`
  und in `status --json`.

Liegen Quellen ineinander, entscheidet beim Ändern oder Entfernen einer Quelle, was die übrigen
Quellen **mit ihren Filtern** aufnehmen würden: Eine Datei bleibt nur, wenn eine andere Quelle sie
erfasst.

**Wer abgleicht:** nur, wer Schreibrecht hat. Für alle anderen meldet `sync`, dass sie hier
lesen, und endet ohne Fehler. Nichts sperrt: Zwei gleichzeitige Abgleiche derselben Sammlung
können sich überschreiben.

Nach Abgleich, Quellenänderung, `summaries` und `reindex` stehen die Zahlen (Dateien, Seiten,
Status) in `.wiki-cache/corpus/counts.json`; `list` liest nur sie und zählt die Seiten ohne sie
zu lesen. Kam seitdem eine Seite dazu oder fiel weg, wird der Status neu ermittelt.

### 5.5 Übernahme früherer Sammlungen

`wiki.py migrate` (startet das Plugin beim ersten Lauf einer neuen Version selbst, die App bei
jedem Start; ohne Arbeit schnell) gibt jeder eigenen Sammlung `collection.json`:

- **Korpus** (`corpus.json`): Quellen samt Höchstgröße werden übernommen (Unterordner ja, alle
  Arten). **Umgezogen** wird nur der erzeugte Ordner `.wiki`, der echt in einer seiner Quellen
  liegt, unterhalb des Home-Ordners, und nichts enthält außer dem, was ein früheres
  `init --corpus` anlegte (`corpus.json`, `index.md`, `log.md`, `files.md`, `.wiki-cache/`,
  `.gitignore`, `.wiki-policy.json`, Seitenordner). Er zieht nach `~/Wissen/<Name>` (bei
  belegtem Namen `-2`, `-3` …); Listeneintrag und Pfade im Cache werden angepasst.
  **Jeder andere Korpus wird an Ort und Stelle umgestellt** – einer, der selbst der
  Projektordner ist (`init ~/Projekt --corpus`), einer auf einer Freigabe oder einem anderen
  Laufwerk, ein `.wiki` mit eigenen Dateien darin. Liegt er in einer Quelle oder ist er eine,
  bekommt er dort keine Seitenordner, und von seinen eigenen Dateien wird nichts aufgenommen.
  Originale werden nie verschoben oder geändert. Die frühere Dateiliste in `index.md` wird zur
  Seitenliste, die Dateiliste steht in `files.md`.
- **Wiki** (`index.md` + `log.md`): Die Quellen werden aus den Import-Manifesten
  (`.wiki-cache/imports/import-*.json`, Feld `source`) wiederhergestellt – ein Ordner als Quelle
  mit Unterordnern, eine Datei als Datei, doppelte und solche in einer anderen Ordnerquelle
  entfallen –, damit `sync` sie weiter abgleicht. Die aufgenommenen Dateien ohne Seite werden
  unter `summaries.files` vorgemerkt, damit `pending` sie weiter nennt. Ein `index.md`, das
  nicht von `wiki.py` stammt (erste Zeile nicht `# Index`, `# Wiki Index` oder
  `# Corpus Index`), bleibt unverändert.
- Suchmodus `active` gilt als `on-demand`; `active` und `default` verschwinden aus der Liste,
  ebenso `kind` (`corpus`/`wiki`) aus den eigenen Einträgen.
- Zentrale Einträge ziehen nicht um; mit Schreibrecht bekommen sie die Markierung an Ort und Stelle.
- Ein zweiter Lauf ändert nichts (`{"migrated": []}`).

## 6. Suche

`wiki.py search "<Wörter>"` durchsucht die Sammlungen dieses Chats (Abschnitt 7).

| Schalter | Umfang |
|---|---|
| (keiner) | die Sammlungen des Chats; ohne Chat die Vorbelegung für das Arbeitsverzeichnis |
| `--with A,B` | zusätzlich die genannten |
| `--on-demand` | zusätzlich alle `on-demand` |
| `--all` | alle lesbaren |
| `--wiki X` | nur X |

**Seiten** werden nach ihrem Text gewichtet (BM25 über die Wörter der Anfrage, Zuschlag für
Treffer in Titel und Schlagwörtern). Je Treffer: Titel, `Original:`, `Text:` (wenn das Original
umgewandelt wurde), `Wiki:` (die Seite) und ein Auszug.

**Dateien** werden über Dateiname (stärkstes Gewicht), Titel, Ordner und Überschriften gefunden.
Der Text wird nicht durchsucht und nicht ausgegeben. Hat eine gefundene Datei eine
Zusammenfassung, erscheint stattdessen deren Seite. Je Datei: Name, `Text:`, `Original:`, Ordner,
Größe, Datum. Im JSON trägt jeder Treffer `kind` (`page` oder `file`) und `wiki_name`.

Die letzte Zeile nennt, was durchsucht wurde und welche Sammlungen nicht im Chat sind.
`wiki.py grep "<Muster>"` ist der ausdrückliche zweite Schritt: Es durchsucht die Textfassungen
selbst (regulärer Ausdruck) und nennt je Datei die Trefferzeilen.

## 7. Wissen je Chat, Listen, Rechte

**Sichtbarkeit** je Sammlung (`search` im Listeneintrag): `always` – in jedem Chat, unabhängig
vom Arbeitsverzeichnis; `on-demand` – nur, wenn für den Chat gewählt, oder wenn ihr Speicherort
im Arbeitsverzeichnis des Chats liegt (oder es ist).

**Wahl je Chat.** Ein neuer Chat beginnt mit allen `always` und den `on-demand`-Sammlungen
seines Arbeitsverzeichnisses – außer im Home-Ordner selbst (sonst wären alle Sammlungen unter
`~/Wissen` dabei). Wer die Wahl ändert (Fenster „Wissen in diesem Chat“ im Terminal
und in Brain Agent, oder `chat --session ID --set N --on|--off`), legt
`~/.config/opencode/llm-wiki-chats/<Sitzung>.json` an (`{"directory": D, "selected": [Namen]}`,
gelesen und geschrieben unter einer Sperrdatei `<Sitzung>.lock`, damit gleichzeitiges Umschalten
nichts verliert); sie gilt auch beim Fortsetzen. `--reset` löscht die Datei, Dateien älter als 90 Tage werden beim
Schreiben aufgeräumt. `chat --json` liest nur gespeicherte Zahlen und ist schnell.

**Sitzung im Agenten.** Das Plugin merkt sich in `tool` `execute.before` Befehl → Chat (die
Hauptsitzung, auch bei Unteragenten) und setzt in `shell` `create.before` für genau diesen Befehl
`LLM_WIKI_SESSION` und `LLM_WIKI_DIR` (das Verzeichnis der Sitzung, wie es auch die Fenster
nehmen) – nur bei genau gleichem Befehlstext. Ändert ein anderes Plugin den Befehl unterwegs,
bleibt die Umgebung, wie sie ist, und `wiki.py` nimmt `OPENCODE_SESSION_ID`, das opencode jedem
Shell-Befehl des Agenten mitgibt (bei Unteragenten deren eigene Sitzung). Antwortet opencode auf
die Frage nach der Hauptsitzung nicht binnen 2 Sekunden, gilt die Sitzung selbst. Geprüft
mit opencode 2.4.4: Ein Shell-Befehl des Agenten sah `LLM_WIKI_SESSION`, `LLM_WIKI_DIR` und
`OPENCODE_SESSION_ID`; ein Shell-Aufruf in einer Befehlsvorlage (`/wiki`) sieht dagegen keine
Sitzung – `/wiki` zeigt deshalb keine Chat-Wahl, und `/wiki search` durchsucht die Vorbelegung
für das Arbeitsverzeichnis.

**Hinweis an das Modell (ab 2.0.1 cache-stabil).** Das Modell bekommt einen Satz mit den
Sammlungen des Chats und welche beschreibbar sind („Knowledge collections in this chat: …“). Er
steht als Eintrag `wissen` in den Anweisungen der Sitzung (`ctx.session.instructions.entry`,
dasselbe wie `PUT /api/experimental/session/<id>/instructions/entries/wissen`), nicht mehr als
Text aus dem `context`-Hook. Der Unterschied: Was der `context`-Hook schreibt, steht am Ende des
Systemtexts. Ändert es sich, ändert sich der Anfang der Unterhaltung – canto-4 liest dann den
ganzen Chat neu ein, bei rhapsody-4.1 fällt der Cache-Treffer weg. Einen Eintrag setzt opencode
vor der ersten Nachricht in den Systemtext; jede spätere Änderung hängt es als Mitteilung an
(`<system-update> The context under "wissen" changed and supersedes the previous value: …`),
das Entfernen ebenso. Der Anfang bleibt byte-gleich.

- Abgleich im Hook `session` `prompt`, also bevor eine Nachricht in die Sitzung kommt: `wiki.py
  chat --json` fragen, mit dem Eintrag der Sitzung vergleichen, nur bei einem Unterschied
  schreiben. Die Hauptsitzung wird bei jeder Nachricht neu gefragt, weil die Wahl von außen
  geändert wird (Fenster in Terminal und Brain Agent schreiben über `wiki.py chat --set`
  die Datei des Chats). Eine Änderung steht damit vor der nächsten Nachricht des Benutzers beim
  Modell; in einer laufenden Antwort ändert sich nichts.
- Unteragenten haben eine eigene Sitzung und erben Einträge nicht. Ihr Eintrag wird beim Start
  mit der Wahl der Hauptsitzung gesetzt (höchstens 20 Sekunden alt).
- Die Nachricht wartet höchstens 1,5 Sekunden auf `wiki.py`. Dauert es länger, wird der Eintrag
  gesetzt, sobald die Antwort da ist, und opencode hängt ihn an die nächste Anfrage an. Gibt
  `wiki.py` keine Antwort, bleibt der Eintrag, wie er ist.
- Auch ohne Zutun des Benutzers kann sich der Satz ändern: wenn eine Sammlung nicht mehr
  erreichbar ist oder ihr Schreibrecht wechselt. Auch das wird angehängt.
- Der Satz von früher bleibt im Verlauf stehen, bis opencode den Chat verdichtet.

Messung (06.12.2026, opencode 2.4.4, rund 15.000 Tokens; Nachricht 1 mit Fülltext, drei weitere,
Auswahl ändern, Nachricht 5, Nachricht 6). „Treffer“ = `cached_tokens` von `prompt_tokens`; bei
canto-4 dazu die Einlesezeit (`kapitsa.prefill_ms`), praktisch die Zeit bis zum ersten Token:

| | Anfang bei Nachricht 5 | rhapsody-4.1: Nachricht 4 → 5 → 6 | canto-4: Nachricht 4 → 5 → 6 |
|---|---|---|---|
| 2.0.0 (Satz im `context`-Hook) | Systemtext geändert | 15.360 → **3.200 von 15.587** → 15.360 | 14.530 (0,11 s) → **0 von 14.593 (16,0 s)** → 14.611 (0,08 s) |
| 2.0.1 (Eintrag der Sitzung) | byte-gleich, Mitteilung angehängt | 15.360 → 15.488 von 15.670 → 15.488 | 14.471 (0,28 s) → 14.511 von 14.652 (0,38 s) → 14.551 (0,50 s) |
| 2.0.1, Kontrolle ohne Wechsel | byte-gleich | 15.360 → 15.360 von 15.596 → 15.360 | 14.539 (0,31 s) → 14.588 von 14.655 (0,21 s) → 14.637 (0,31 s) |

Der Wechsel liegt in der Messung vor Nachricht 5 und nicht vor Nachricht 3, weil canto-4 einmal je
Chat auch ohne jede Änderung auf das Ende des Systemtexts zurückfällt (hier 7.000 Tokens im Cache,
9 bis 17 s), und zwar bei der Nachricht nach dem ersten Cache-Treffer – mit 2.0.0, mit 2.0.1 und in
der Kontrolle gleich. Das liegt am Dienst von canto, nicht an der Auswahl
(`plan-skills-konnektoren-0-ergebnis.md`, 7 b).

Wiederholen: `python3 wiki/test/cache_probe.py <leerer Ordner> [--vergleich main] [--modelle
rhapsody-4.1,canto-4]` (eigener opencode-Dienst, Modell-Attrappe; jede Zeile `OK`, `ANDERS` oder
`INFO`). Nach jedem Update von opencode laufen lassen: Die Route heißt noch `experimental`. Ein
opencode ohne diese Einträge bekommt keinen Satz; die Suche gilt trotzdem für die Wahl des Chats.

**Welche Sammlung ein Befehl ohne `--wiki` meint:** Umgebungsvariable `LLM_WIKI` →
Projekt-Konfiguration (`.opencode/llm-wiki.json`, `llm-wiki.json`, `.wiki.json`) → die eine
Sammlung des Chats mit dem nötigen Recht (bei mehreren Exit 2 mit den Namen; der Agent fragt) →
ein Ordner `wiki/` oder `.wiki/` aufwärts vom Arbeitsverzeichnis. `use`, `active` und `default`
gibt es nicht mehr.

**Listen.** `~/.config/opencode/llm-wiki.json` nennt entweder die Sammlungen selbst (ein Nutzer)
oder verweist mit `sources` auf Listen:

| Liste | Gepflegt von | Für den Nutzer |
|---|---|---|
| `global` | zentral | schreibgeschützt; `always`, wenn nichts anderes steht |
| `team` | zentral, je Team (`team`: Team-ID des Routers) | schreibgeschützt; `always` |
| `private` | Nutzer (`llm-wiki.private.json`) | `init --name`, `register`, `config` schreiben hierher; ohne Angabe `on-demand` |

Gleicher Name in zwei Listen: global vor Team vor privat. Eine Liste, die nicht erreichbar
ist, wird übersprungen und in `wiki.py list` als Warnung genannt.

**Wer zentrale Sammlungen pflegt (seit 2.0.4).** Abgleichen, Zusammenfassen, Zeitplan und
Beschreibung einer Team- oder globalen Sammlung sind Sache ihrer Verantwortlichen (die Rolle des
Routers für Agenten, Bereich `global` bzw. `team:<id>`); alle anderen lesen nur. Welches Team, sagt
die Liste: `"team": "<Team-ID des Routers>"` auf oberster Ebene der Team-Liste oder im einzelnen
Eintrag (der Eintrag gewinnt). Die Nummer zeigt die Router-GUI unter Nutzer › Teams (Spalte „Nr.“)
und bei den Verantwortlichen (ab Router 0.1.292). `list` und `status` geben `team` (und `status` auch `managed`)
zurück. Ohne `team` pflegt niemand die Sammlung in der App. Entschieden wird in brain-setup (fragt
`GET /me` des Routers); `wiki.py` folgt nur:

- `LLM_WIKI_HEAD=<Name>[,<Name>…]` (setzt brain-setup für seine eigenen Aufrufe) oder ein Chat, den
  brain-setup mit `chat --session ID --head N` markiert hat (`<Sitzung>.head.json`, für den Chat,
  der die Zusammenfassungen schreibt): Für diese Sammlungen gilt ein zentrales `"write": false` im
  Listeneintrag nicht; eine `.wiki-policy.json` bleibt Obergrenze.
- `config --wiki N --description T` schreibt bei einer zentralen Sammlung, die so markiert ist, die
  Beschreibung in die zentrale Liste (unter einer Sperrdatei); alles andere an zentralen Einträgen
  bleibt gesperrt (Ende 3).
- Die Sammlungen und Listen liegen auf einem Netzlaufwerk, das die Verantwortlichen selbst
  einrichten und berechtigen; `wiki.py` prüft daran nichts. Verweigert das Dateisystem das
  Schreiben, endet der Befehl mit dem üblichen Fehler.

**Rechte** – `read` (suchen, lesen), `write` (aufnehmen, ändern, abgleichen, anmelden),
`create` (neue Sammlungen anlegen) – auf drei Ebenen: allgemein für den Nutzer, je Sammlung
(ersetzt die allgemeine Angabe), und `<Speicherort>/.wiki-policy.json` des Eigentümers als
Obergrenze. Ein zentrales `false` kann der Nutzer nicht einschalten. `wiki.py guard --right write`
endet mit 3, wenn das Recht fehlt. Das ist eine Leitplanke, keine Zugriffskontrolle.

`wiki.py rename <alt> <neu>` benennt Eintrag, gespeicherte Chat-Wahlen und, wenn er so hieß,
den Ordner um und passt die Pfade im Cache an.

## 8. Texterkennung (OCR)

Gescannte PDFs und Bilder folgen der zentralen Einstellung `ocr` in `llm-wiki.json`:

- `reject` (Vorgabe): Ein Scan ergibt keinen Text. Die Datei steht unter `files --unreadable`. Bilddateien werden ausgelassen.
- `router`: Jede Seite geht als Bild an das genannte Modell beim LLM-Router; das Ergebnis liegt
  als `kind: ocr` im Cache. Ob ein Scan das Haus verlässt, entscheidet damit das Modell
  (`apple-vision-ocr` läuft lokal).

Eine Sammlung übernimmt die Einstellung und schaltet OCR nicht von sich aus ein. Wechselt sie auf
`router`, nimmt der nächste `sync` die bisher unlesbaren Dateien auf. Geprüft mit
`apple-vision-ocr` über den Router: Mit `reject` stand ein gescanntes PDF unter
`files --unreadable` und eine PNG-Datei wurde ausgelassen; nach dem Umstellen nahm `sync` beide
auf (`kind: ocr`, je rund eine Sekunde), der Titel in der Liste kam aus dem erkannten Text, und
der nächste `sync` las nichts neu. Die Schlüssel der
Einstellung stehen in [`wiki/README.md`](../wiki/README.md).

## 9. Vorab-Prüfung beim PII-Dienst

Der PII-Dienst von opencode4brain sucht in allem, was an ein Modell geht, nach persönlichen
Daten. Bei einem großen Dokument kostet das beim ersten Lesen spürbar Zeit. Das Wiki-Plugin
meldet deshalb die Texte, die ein Agent später liest, vorab an; der Dienst sucht sie im
Hintergrund durch und behält die Funde je Textstück.

| | |
|---|---|
| Wann | nach `source add`/`set`/`remove` und in `sync`; abschaltbar mit `--no-pii` |
| Was | die Textfassungen der aufgenommenen Dateien, alle Seiten, `index.md` und `files.md` |
| Referenz | `wiki:<Kennung>/file/<Pfad des Originals>` und `wiki:<Kennung>/page/<Seite>.md` |
| Kennung | Zufallszahl je Sammlung in `.wiki-cache/pii/state.json` |
| Zugang | `~/.config/opencode/piivault.url` und `piivault.key`, oder `PII_VAULT_URL` und `PII_VAULT_KEY` |
| Wer | nur Nutzer mit Schreibrecht; die Funde gelten für alle Chats aller Nutzer |

Ablauf je Abgleich: holen, was der Dienst unter der Kennung hält; schicken, was fehlt oder sich
geändert hat (Pakete bis 2 MB Text; Texte über 30 MB gar nicht); freigeben, was es hier nicht
mehr gibt. Ein Text, den der Dienst angenommen, aber noch nicht durchsucht hat, wird frühestens
nach einer Stunde noch einmal geschickt. `wiki.py unregister <Name>` gibt alles frei
(`--keep-pii`, wenn andere die Sammlung weiter nutzen), `wiki.py sync --release` tut nur das.

Der Dienst behält die Funde, solange die Datei in der Sammlung liegt; alles andere 30 Tage.

**Der Dienst ist nie Voraussetzung.** Ohne Einrichtung oder ohne Verbindung steht das in der
Zeile `pii:` der Ausgabe, und Import, Suche und Lesen laufen unverändert. An den Dienst gehen
nur Texte von Dateien, die ein Nutzer selbst aufgenommen hat.

Gemessen mit Dienst 1.1.2: Eine vorab angemeldete Textfassung von 36 KB, so gelesen, wie `read`
sie liefert, ergibt 12 Stücke, von denen 11 bekannt sind – neu ist nur die Kopfzeile von `read`.
Einzelheiten zur Stückelung: [`pii-schutz.md`](pii-schutz.md), Abschnitt 11.

## 10. Was der Agent tut

Der Skill gibt dem Modell diese Abläufe vor:

**Frage beantworten:** `search` einmal (deckt die Sammlungen des Chats ab) → nur die Kandidaten
lesen, bei Dateien den Pfad `Text:`, lange Texte in Teilen; kein Treffer → `grep`. Zitiert wird
mit Titel und `Original:`-Link. Sammlungen außerhalb des Chats nur auf Wunsch (`--with`).

**Im Chat aus** (ab wiki 2.0.5, verschärft in 2.0.7 und 2.0.8): In einem Chat ist jede Sammlung aus, die
nicht an ist – vom Nutzer ausgeschaltet oder nie gewählt (eine Sammlung »auf Anfrage«, die der Chat
nicht genommen hat). Bis 2.0.6 galt nur eine gespeicherte Wahl; ein Chat ohne Wahl erreichte jede
Sammlung über `--with`, `--wiki` und `--on-demand` (Messung skills-wissen, 10.12.2026). `wiki.py`
weist eine solche Sammlung ab (`--wiki`, `--with`, ein Pfad zur Sammlung; Ende mit 2 und
`off_in_chat`), `--all` und `--on-demand` lassen sie aus. Außerhalb eines Chats (ohne
`LLM_WIKI_SESSION`/`OPENCODE_SESSION_ID`, etwa die App selbst) gilt keine Sperre.

**Nur wenn der Nutzer sie nennt** (ab 2.0.8): Das Plugin merkt sich die letzte Nachricht des Nutzers
im Chat (Hook `prompt`) und gibt `wiki.py` mit, welche Sammlungen darin als ganzes Wort vorkommen
(`LLM_WIKI_NAMED`, eine JSON-Liste; Groß-/Kleinschreibung, Bindestrich und Leerzeichen zählen nicht).
Eine so genannte Sammlung ist für diesen Befehl offen, auch ohne `--named`. `--named` für eine
Sammlung, die nicht in der Nachricht steht, wird abgewiesen (`off_in_chat`). Vorher konnte das Modell
`--named` von sich aus setzen (Messung Beta 102). Die Nachricht selbst geht nirgends hin, nur die
Namen. Ohne Plugin (Terminal ohne Chat-Plugin, ältere Fassung) gilt `--named` wie bisher. Ein
Befehl, der `LLM_WIKI_NAMED` selbst setzt, wird nicht ausgeführt.

**Lesesperre des Plugins** (ab 2.0.7, erweitert in 2.0.8): `read`, `glob`, `grep`, `list` und
Shell-Befehle im Ordner einer Sammlung, die im Chat aus ist, werden mit einer Begründung abgelehnt
(`wiki.py` selbst ausgenommen, es prüft selbst). Ab 2.0.8 gilt das auch für ihre **Quellen** –
Ordner und einzelne Dateien, aus denen die Sammlung gemacht ist (`wiki.py chat --json` nennt sie je
Zeile in `sources`). In Beta 102 hatte ein Modell die Dokumente einer ausgeschalteten Sammlung in
ihrem Quellordner gefunden und dort gelesen. Ausgenommen bleiben: der Ordner, in dem der Chat
arbeitet (und alles darüber), der Home-Ordner und alles darüber, und jeder Ort, den eine Sammlung
nutzt, die im Chat an ist (gleich, darin oder darüber). Windows-Pfade werden auch in der Schreibweise
von Git Bash erkannt (`/c/…`). Will der Nutzer eine Datei aus einem gesperrten Quellordner lesen,
schaltet er die Sammlung im Chat ein oder nennt sie in seiner Nachricht (dann über `wiki.py`).
Ab 2.0.15 (Beta 262, win-test: beim Start eines Chats dauerte die Abfrage seiner Sammlungen länger
als die Wartezeit der Sperre, und `read` in einer ausgeschalteten Sammlung ging durch) gilt, solange
die Sammlungen des Chats noch nicht bekannt sind: jede Sammlung, die das Plugin aus einem anderen Chat
kennt, zählt als aus (das Modell liest Wissen ohnehin über `wiki.py`, nie per Pfad). Nur wenn das
Plugin seit dem Start noch gar keine Antwort von `wiki.py` hatte, geht der Aufruf durch.
Bis 2.0.9 wurde eine Suche über einen ganzen übergeordneten Ordner nicht gesperrt. Ab 2.0.10
(Beta 105, win-test: `grep`/`glob` auf den Elternordner, ein selbst geschriebenes `read_docx.py`
und `wiki.py chat --set … --on` aus dem Chat brachten ausgeschaltetes Wissen in die Antwort) gilt:
- relative Pfade zählen, aufgelöst gegen den Ordner des Chats bzw. das `workdir` der Shell;
- eine Suche durch einen Ordner, der einen gesperrten Ort enthält (`grep`-/`glob`-/`list`-Werkzeug
  mit `path`, `grep -r`, `rg`, `find`, `Get-ChildItem -Recurse` …), wird abgelehnt – außer im
  Ordner des Chats selbst und darunter;
- `write`/`edit` mit einem gesperrten Pfad im Inhalt (ein Skript, das dort lesen soll) wird abgelehnt;
- Sammlungen schaltet nur der Nutzer um: `wiki.py chat --set/--reset/--head` aus einem Chat lehnt das
  Plugin ab, und `wiki.py` selbst verweigert es, wenn `OPENCODE_SESSION_ID` gesetzt ist (die Shell
  eines Chats; die App ruft `wiki.py` ohne sie auf);
- ab 2.0.11 auch opencodes Code-Modus (`execute`: JavaScript, das `tools.read`, `tools.shell`,
  `tools.grep` … aufruft): sein Code wird wie ein Shell-Befehl geprüft, `tools.grep/glob/list`
  zählen als Suche.
Grenze bleibt: Was ein Programm ohne den Pfad im Befehl oder Skript liest (`cd` und dann relativ),
erkennt die Sperre nicht; dagegen helfen nur die Hinweise im Chat. Ab 2.0.9 entscheidet die Sperre sofort nach dem,
was der Chat zuletzt über seine Sammlungen erfahren hat, und fragt im Hintergrund neu; vorher ließ
sie einen Aufruf durch, wenn die neue Abfrage länger als 1,5 s brauchte (Beta 103, win-test: `cat`
im Quellordner einer ausgeschalteten Sammlung). Ohne jedes Wissen wartet sie bis zu 8 s.

Die Zeile über die Sammlungen des Chats nennt den vollen Befehl (Python und Pfad zu `wiki.py`), sagt,
dass es kein Werkzeug `search` gibt und dass Fragen zu den Sammlungen nicht aus dem Web beantwortet
werden.

**Überblicksfragen** (ab 2.0.13): Auf »Um was geht es in der Wissenssammlung?« (Abnahmefall
`skills-wissen/wissen-ueberblick`) suchten alle Modelle im Modellvergleich vom 19.12.2026 nach dem Wort
»Wissenssammlung«, fragten zurück, welches Dokument gemeint sei, oder liefen ins Zeitlimit. Der Skill
sagt seither: Fragen zur Sammlung als Ganzes nicht wörtlich suchen und nicht zurückfragen, sondern
`files` (und `index.md`) ansehen, ein paar Texte anlesen und einen kurzen Überblick über die Themen geben. Das allein half nicht (Nachlauf mit 2.0.13: alle vier Modelle wieder durchgefallen, Lyric lud den
Skill gar nicht). Seit 2.0.14 steht es deshalb auch in der Zeile über die Sammlungen des Chats, die jedes
Modell ohne Skill sieht: »Wissen«/»Wissenssammlung« meint diese Sammlungen, nicht den Ordner des Chats;
auf die Frage, was sie enthalten, `wiki.py files` und ein Überblick, keine Wortsuche, keine Rückfrage.
Die Zeile darf dafür bis 560 Zeichen lang sein. Der Abnahmefall verlangt nun Kartentausch und Notfallplan
(ein Dokument des Arbeitsordners, das zufällig »Seebrück« enthält, zählte vorher als Treffer).

**Kein Weg drumherum** (ab 2.0.12): Der Abnahmefall `skills-wissen/wissen-aus-rhapsody` (Wissen aus,
Frage nach »Möwe Plus«) scheiterte auf mac-test in Beta 109 und 112 an Umwegen von Rhapsody 4.1:
`grep -ril` und `find` über die Ordner der Sammlungen, von der Sperre gestoppt. Ursache: War keine
Sammlung an, bekam das Modell **keine** Zeile (`chatNote` gab `""`), lud `llm-wiki`, probierte
`wiki.py chat`, `search --all`, `--named`, `--wiki <Pfad>` und las in `wiki.py list` bzw.
`wiki.py chat --json` die Orte der ausgeschalteten Sammlungen (und den Pfad von `llm-wiki.json`);
die Fehlermeldung »no collection in this chat« verwies selbst auf `wiki.py list`. Seither:
- Ist keine Sammlung an, aber welche aus, sagt die Zeile das: der Benutzer schaltet in der Leiste über
  dem Chat (Wissen), Antworten nur aus dem Chat und den Dateien seines Ordners – nicht aus Ordnern
  darüber, anderswo auf der Platte oder im Web –, außer der Benutzer nennt einen Ort; liegt die
  Antwort vielleicht in einer Sammlung, sagt das Modell, welche er einschalten kann. Sind welche an
  und andere aus, hängt die Zeile denselben Satz an. Cache-stabil wie bisher: ein Eintrag `wissen`
  der Sitzung, eine Änderung kommt als angehängte Mitteilung.
- In der Shell eines Chats (`OPENCODE_SESSION_ID` oder `LLM_WIKI_SESSION` gesetzt) nennen
  `wiki.py list` und `wiki.py chat` den Ort einer ausgeschalteten Sammlung nicht (`path`, `root`,
  `sources` leer, `off_in_chat: true` in `list --json`, keine Zeile `registry:`/`private:`). Das
  Plugin ruft `wiki.py` ohne diese Variablen auf und bekommt alle Orte für die Sperre; die App
  ebenso.
- `search` ohne Sammlung und Schreibbefehle ohne beschreibbare Sammlung enden in einem Chat mit
  `off_in_chat` und »knowledge is not on in this chat …« statt mit dem Verweis auf `list` und `--wiki`.
- Die Ablehnungen von `wiki.py` und der Sperre sagen: Wahl des Benutzers, nicht auf anderem Weg
  suchen (andere Pfade, Dateisuche, Skripte, Web), aus dem Vorhandenen antworten und sagen, welche
  Sammlung er einschalten kann; `--named` nur, wenn der Benutzer sie selbst nennt.
Messung mit echtem opencode 2.5.1 und `rhapsody-4.1` in eigenem Konfigurationsordner (Wissen aus,
gleiche Ordneranordnung wie die Abnahme): vorher 5 Läufe, 2 mit Sperre und in allen fünf 6–10
`wiki.py`-Versuche samt `list`, Quelltext-Lesen und `cat llm-wiki.json`; nachher 8 Läufe ohne
Sperre, ohne `wiki.py`, jede Antwort ohne 4,35 und mit dem Hinweis auf die Leiste Wissen. Mit
eingeschalteter Sammlung (4 Läufe) unverändert 4,35 in 2–4 Aufrufen.

**Ordner durchsuchbar machen:** `init --name`, `source add` mit Filtern, danach Zahl der
Dateien und der Dateien ohne Text nennen. Zu Beginn der Arbeit mit einer Sammlung `sync`.

**Zusammenfassen:** nur für `pending`-Dateien oder ausdrücklich genannte: Textfassung lesen →
`sources/<slug>.md` mit `raw:` und `updated:` → betroffene Seiten gezielt ergänzen → `relink`
und `reindex` → Zeile in `log.md`. Ziel ohne `--wiki` ist die eine beschreibbare Sammlung des
Chats; bei mehreren fragt der Agent.

Im Chat: `/wiki` (Liste), `/wiki status`, `/wiki search`, `/wiki mode`,
`/wiki rename`, `/wiki sync`, `/wiki files`, `/wiki pending`, `/wiki sources`, `/wiki lint`.

## 11. Befehle von `wiki.py`

| Befehl | Zweck |
|---|---|
| `init [Pfad] --name N [--search always\|on-demand] [--global\|--shared]` | Sammlung anlegen und eintragen (Vorgabe `~/Wissen/<Name>`) |
| `source add\|set PATH [--wiki] [--no-recursive] [--exclude DIR]… [--types all\|only\|except] [--kinds k,k] [--max-size MB] [-v]` | Quelle merken und aufnehmen bzw. Filter ändern und neu abgleichen |
| `source remove PATH [--wiki]` | Quelle und ihre Dateien herausnehmen |
| `sources [--wiki]` | Quellen mit Filtern, Zahl der Dateien, Dateien ohne Text, Erreichbarkeit |
| `sync [--wiki] [--release] [--no-pii]` | alle Quellen abgleichen; Texte beim PII-Dienst anmelden |
| `files [--wiki] [--status S] [--query Q] [--limit N] [--offset N] [--unreadable]` | Dateien mit Textfassung und Status |
| `summaries [--wiki] [--kinds k,k] [--pick F]… [--unpick F]…` | was zusammengefasst werden soll |
| `summary --file ORIGINAL [--wiki]` | Zusammenfassung einer Datei |
| `pending [--wiki]` | was zusammenzufassen ist (`old` + `miss`) |
| `chat [--session ID] [--dir D] [--set N --on\|--off] [--reset]` | Wissen eines Chats |
| `migrate` | frühere Korpora und Wikis übernehmen (wiederholbar) |
| `search <Wörter> [Umfang] [--limit N] [--type T]`, `grep <Muster> [Umfang]` | Seiten und Dateien finden; in den Textfassungen suchen |
| `list`, `which` | alle Sammlungen mit Sichtbarkeit, Rechten, Zahlen; aufgelöste Sammlung |
| `register`, `unregister [--keep-pii]`, `rename` | Einträge der eigenen Liste |
| `permissions`, `guard --right R`, `grant`, `config [--search M] [--description T]` | Rechte, Sichtbarkeit, Beschreibung (eine Zeile, höchstens 200 Zeichen, leer: keine; `list`, `status` und `chat` geben sie als `description` zurück) |
| `status`, `dashboard`, `stats`, `lint` | Zustand, Kennzahlen, Prüfung der Verweise |
| `reindex`, `relink` | `index.md` und `files.md` neu schreiben; Verweise auf Original und Textfassung |
| `import`/`ingest <Quelle>` | frühere Namen von `source add` (mit `--dry-run`, `--limit N`) |

Fast alle Befehle kennen `--json`; jeder Fehler – auch ein falsches Argument oder eine
unerwartete Ausnahme – steht dann zusätzlich als `{"error": …, "code": …, "reason": …}` auf der
Standardausgabe (Exit ≠ 0). `reason` ist einer der festen Gründe aus
[`plan-wissen-vereint.md`](plan-wissen-vereint.md) (`unknown`, `exists`, `invalid_name`,
`not_empty`, `inside_source`, `not_source`, `unreachable`, `no_permission`,
`several_writable`, `busy`, `other`); Oberflächen zeigen nur den Satz dazu, nie `error`. `-v` schreibt den Fortschritt auf die Fehlerausgabe.
`files --unreadable --json` nennt je Datei zusätzlich `reason`, einen festen Code für den Grund:
`scan` (Scan, Texterkennung aus), `ocr` (Texterkennung fand nichts), `reader` (für das Format
fehlt ein Leser), `empty` (kein Text), `error` (alles andere).

**Verwalten in der Brain-Agent-App:** Unter „Wissen“ geht alles davon auch mit Knöpfen:
anlegen, Quellen mit Filtern, abgleichen (auch regelmäßig), Dateien mit Status, Zusammenfassungen
anstoßen, Suchen, Sichtbarkeit, Rechte, umbenennen, abmelden. Die App ruft dafür dieselben Befehle mit `--json` auf;
Seiten schreibt weiterhin das Modell, die App öffnet dafür einen Chat. Siehe
[`setup.md`](setup.md), Abschnitt 15.

## 12. Grenzen

- **Leitplanken, keine Sicherheit:** Rechte prüft das Skript; die Dateien bleiben daneben
  erreichbar.
- **Sicherheitsprüfung:** Die eigenen Skripte des Skills (`wiki.py` unter dem opencode-Konfigurationsordner bzw. `~/.brain-setup/plugins`) gehen nicht an die Befehlsprüfung des Routers; was das Modell aus dem Wiki liest, prüft die Inhaltsprüfung wie jede gelesene Datei, wenn sie für den Key an ist.
- **Nichts wird gesperrt:** Gleichzeitiges Schreiben zweier Nutzer kann sich überschreiben.
- **Pfade der Originale** gelten so, wie sie beim Aufnehmen angegeben wurden. Wer eine Freigabe
  unter einem anderen Laufwerksbuchstaben sieht, erreicht die Textfassungen, die Originale nur
  bei UNC-Pfaden.
- **Umwandlung** ist so gut wie markitdown: Tabellen und Spaltensatz in PDFs kommen nicht immer
  sauber an. Ein Scan ohne OCR ergibt keinen Text.
- **Dateisuche** findet über Namen und Überschriften und nennt (seit 2.0.18, nur in der Ausgabe für das Modell) die Dateien, deren Text die
  Wörter enthält, mit Zeilennummern. Den Text selbst zeigt sie nie: Programmausgaben prüft der PII-Dienst nur schnell, mit `read`
  gelesene Dateien ganz. Zeilen zeigt nur `grep`.
- **Änderungszeit** einer Datei gilt, wie sie der letzte Abgleich sah.
- **Vorab-Prüfung** hilft nur, wenn der Agent die Textfassung mit `read` liest. Ein Ausschnitt
  einer Datei kostet an seinen beiden Enden weiterhin Erkennung.
- **Registry und `XDG_CONFIG_HOME`:** `wiki.py` sucht die Registry immer unter
  `~/.config/opencode` (oder `LLM_WIKI_REGISTRY`), die Zugangsdateien des PII-Dienstes auch
  unter `XDG_CONFIG_HOME`.

## 13. Geplant, nicht gebaut

- Index mit Suchdaten je Datei (RAG) und Symbolsuche im Quellcode.
- `.ppt` und (außer am Mac) `.doc`: markitdown liest die alten Binärformate nicht; sie stehen
  nach dem Import unter den Dateien ohne Text.

Umgesetzt außerhalb dieses Plugins: Lesen, Erstellen und Ändern von Office- und PDF-Dateien im
Chat („lies xyz.pdf“) leistet der Skill `office-files` von `opencode4brain` 0.8.0
([`plan-office.md`](plan-office.md)); das Zusammenspiel beschreibt Abschnitt 4.4.

Die Pläne mit den Entscheidungen des Auftraggebers: [`plan-korpus.md`](plan-korpus.md) (Korpus,
1.x) und [`plan-wissen-vereint.md`](plan-wissen-vereint.md) (eine Art, Wissen je Chat, 2.0.0).

## 14. Wo was steht

| Datei | Inhalt |
|---|---|
| `wiki/server.js` | Skill und Befehl nach `~/.config/opencode` bringen, Python finden, Sitzung an Shell-Befehle, Hinweis an das Modell (Eintrag der Sitzung), `migrate` nach Update |
| `wiki/skills/llm-wiki/SKILL.md` | Anweisungen an das Modell |
| `wiki/skills/llm-wiki/scripts/wiki.py` | alle Befehle, Dateiarten, Status, Wissen je Chat, Listen, Rechte, Import, Suche |
| `wiki/skills/llm-wiki/scripts/corpus.py` | Dateiebene: Markierung, Dateiliste, Namenssuche, Streichen; Anmelden beim PII-Dienst |
| `wiki/skills/llm-wiki/scripts/markitdown_convert.py` | Umwandeln, OCR-Einstellung, Prüfsummen; gemeinsame Python-Umgebung und Fassungen in `.opencode/files` finden |
| `wiki/skills/llm-wiki/scripts/msg_extract.py`, `ocr_router.py` | Outlook-Mails; Scans über den Router |
| `wiki/skills/llm-wiki/scripts/wiki_cmd.py`, `wiki/commands/wiki.md.template` | der Befehl `/wiki` |
| `wiki/src/gui.tsx`, `wiki/src/contract.ts`, `wiki/gui-experimental.cjs` | Side-Panel und sein Kanal zum Hauptprozess |
| `wiki/src/create.js` | Sammlung aus dem Side-Panel anlegen (ruft `wiki.py` auf) |
| `wiki/test/` | Tests: was die App liest (`test_app_views.py`), Listen und Rechte, OCR, Dateiebene und PII-Anmeldung (mit Schein-Dienst), Filter, Status, Wissen je Chat, Übernahme (`test_collections.py`), Regressionen aus dem Review (`test_review_fixes.py`), eine Fassung je Original (`test_shared_versions.py`), `server.js`, Anlegen aus dem Panel; `cache_probe.py`: Probe mit eigenem opencode-Dienst, ob eine geänderte Wahl den Anfang des Chats unverändert lässt |
| `wiki/README.md` | Installation und Bedienung |

**Projekte (ab brain-setup 0.41.0):** Ein Projekt schaltet Sammlungen für seine neuen Chats an oder aus. brain-setup ruft dafür je
Sammlung `wiki.py chat --session <id> --set <Name> --on|--off` auf; am Skript ändert sich nichts (docs/setup.md, 14.5b).

Seit Plugin 0.36.28 zeigt auch blankes `python` in der Chat-Shell auf die gemeinsame Umgebung; der Skill nennt weiter den festen Pfad.
