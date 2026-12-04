# Wiki und Projektkorpus in opencode: das Plugin `opencode-wiki`

Stand: 04.12.2026 · Plugin `opencode-wiki` 1.8.0 · opencode ≥ 2.4.1

Dieses Dokument beschreibt das ganze Konstrukt: was ein Wiki und was ein Korpus ist, wie
Dateien aufgenommen und umgewandelt werden, wie gesucht wird, wie Listen und Rechte wirken, was
auf der Platte liegt und wie die Texte beim PII-Dienst vorab geprüft werden. Installation und
Bedienung in Kurzform stehen in [`wiki/README.md`](../wiki/README.md); der PII-Dienst selbst in
[`pii-schutz.md`](pii-schutz.md).

Kurzfassung in einem Satz: **Ein Wiki ist geschriebenes Wissen in verlinkten Seiten, ein Korpus
ist die Dateiliste eines Ordners – beide liegen als einfache Dateien auf der Platte, und der
Agent liest immer die Textfassung, nie das Original.**

## 1. Aufbau

| Teil | Wo | Aufgabe |
|---|---|---|
| `server.js` | Plugin, läuft in opencode | kopiert Skill und Befehl nach `~/.config/opencode` und hält sie auf dem Stand des Plugins |
| Skill `llm-wiki` | `~/.config/opencode/skills/llm-wiki/SKILL.md` | sagt dem Modell, wann und wie es die Skripte aufruft |
| `scripts/wiki.py` | im Skill | alle Befehle: anlegen, aufnehmen, suchen, Listen, Rechte, Status |
| `scripts/corpus.py` | im Skill | Korpus (Dateiliste, Namenssuche, Streichen) und Anmelden beim PII-Dienst |
| `scripts/markitdown_convert.py`, `msg_extract.py`, `ocr_router.py` | im Skill | Umwandeln von PDF, Office, Outlook-`.msg` und Scans in Markdown |
| `scripts/wiki_cmd.py` | im Skill | der Chat-Befehl `/wiki …` |
| `gui-experimental.cjs` | Plugin, Desktop-App | Side-Panel mit Kennzahlen, der Liste der Wikis und dem Formular „Korpus anlegen“ |

Grundsätze:

- **Keine eigenen Werkzeuge.** Das Plugin gibt dem Modell kein Tool. Das Modell ruft über die
  Shell lokal installierte Programme auf (Python, markitdown) und liest mit `read`. Der Skill
  beschreibt, wie.
- **Nur Dateien.** Keine Datenbank, keine Einbettungen, kein Hintergrunddienst, kein Polling.
  Alles Abgeleitete liegt in `<Wiki>/.wiki-cache/` und lässt sich neu erzeugen.
- **Nur Standardbibliothek** in `wiki.py` und `corpus.py`; sie laufen unter macOS, Linux und
  Windows (UNC-Freigaben, mehrfache Versuche bei wackeligen Freigaben).
- **Kein Modell beim Aufnehmen.** Umwandeln und Listen kosten nichts. Ein Modell schreibt nur
  dann, wenn der Agent im Wiki Seiten anlegt – oder wenn OCR eingeschaltet ist.

## 2. Zwei Arten von Projekt

| | Wiki | Korpus |
|---|---|---|
| Inhalt | Seiten, die der Agent schreibt: Quellen, Personen/Dinge, Begriffe, Synthesen | die Dateien eines Ordners, umgewandelt und gelistet |
| Wer schreibt | das Modell (kostet Modellzeit) | nur das Skript |
| Suche trifft | den Text der Seiten | Dateiname, Ordner, Titel, Überschriften – nicht den Inhalt |
| Antwort der Suche | Seiten mit Auszug | eine Dateiliste, ohne Auszüge |
| Gedacht für | Wissen, das zusammengefasst und verknüpft werden soll | mit den Dateien arbeiten, wie sie sind |
| Erkennbar an | `index.md` und `log.md` | zusätzlich `corpus.json` |

Beide stehen in denselben Listen (global, Team, privat), haben dieselben Suchmodi und Rechte
und werden von einer Suche gleich einbezogen. Technisch ist ein Korpus ein Wiki-Ordner mit der
Markierung `corpus.json`; deshalb greifen Listen und Rechte unverändert. Maßgeblich ist die
Markierung im Ordner, das Feld `kind` im Listeneintrag dient nur der Anzeige.

## 3. Was auf der Platte liegt

```
<Wiki>/
  index.md             Einstieg: eine Zeile je Seite
  log.md               nur anhängen: eine Zeile je Vorgang
  sources/             eine Seite je aufgenommener Quelle
  entities/            Personen, Organisationen, Produkte, Dokumente
  concepts/            Methoden, Begriffe
  synthesis/           Antworten, die es wert sind, behalten zu werden
  raw/                 Kopien der Quellen (nur bei --copy), nie verändert
  .wiki-policy.json    Rechte dieses Wikis (optional)
  .wiki-cache/         abgeleitet, löschbar (siehe unten)

<Korpus>/
  index.md             vom Skript: eine Zeile je Datei (höchstens 2 000)
  log.md               vom Skript: eine Zeile je Import oder Abgleich, der etwas änderte
  corpus.json          Markierung und die aufgenommenen Ordner
  .wiki-policy.json    Rechte (optional)
  .wiki-cache/
```

| In `.wiki-cache/` | Inhalt |
|---|---|
| `parsed/<Name>.<Prüfsumme>.md` | Textfassung eines umgewandelten Originals; bei `.msg` daneben ein Ordner mit den Anhängen |
| `imports/index.json` | Verzeichnis der aufgenommenen Dateien (siehe 4.3) |
| `imports/import-<Zeit>.json` | Manifest eines Imports: je Datei Quelle, Textfassung, Art, Zustand |
| `corpus/files.json` | nur Korpus: die Dateiliste, aus `index.json` erzeugt |
| `pii/state.json` | Kennung beim PII-Dienst und was zuletzt geschickt wurde |
| `dashboard.json`, `dashboard.html` | Kennzahlen für `/wiki` und das Side-Panel |

`corpus.json`:

```json
{ "kind": "corpus",
  "sources": [ { "path": "D:\\projekte\\hafen", "mode": "in-place", "max_size": 50.0, "file": false } ] }
```

## 4. Aufnehmen

### 4.1 Ablauf

`wiki.py import <Datei|Ordner|Freigabe> --wiki <Name>` (gleichbedeutend: `ingest`):

1. Der Ordner wird durchlaufen. Ausgelassen werden versteckte Ordner (Name beginnt mit `.`),
   `.git`, `node_modules` und ähnliche, Sperrdateien (`~$…`), `Thumbs.db`, nicht unterstützte
   Endungen und Dateien über `--max-size` (Vorgabe 50 MB).
2. PDF, Office und `.msg` werden über `markitdown_convert.py` in Markdown umgewandelt
   (Ergebnis in `.wiki-cache/parsed/`). Text- und Codedateien bleiben, wo sie sind. Liegt für
   eine Datei schon eine Markdown-Fassung in `.opencode/files` neben ihr, wird nicht
   umgewandelt, sondern auf sie verwiesen (Abschnitt 4.4).
3. Geschrieben werden das Manifest und `imports/index.json`. Seiten schreibt der Befehl nie.

Standard ist `--in-place`: Nichts wird kopiert, die Quelle bleibt die einzige Wahrheit.
`--copy` legt zuerst eine Kopie in `raw/` ab (für ein Wiki, das ohne die Freigabe auskommen
soll). `--dry-run` zeigt nur, was geschähe; `--limit N` ist ein Probelauf; `-v` schreibt den
Fortschritt je Datei.

Danach unterscheiden sich die Arten:

- **Wiki:** Der Agent liest das Manifest und schreibt Seiten (Skill, Abschnitt „Ingest“),
  danach `relink` und `reindex`.
- **Korpus:** Das Skript merkt sich die Quelle in `corpus.json`, schreibt Dateiliste und
  `index.md` neu und hängt eine Zeile an `log.md`. Es gibt nichts zu schreiben.

### 4.2 Dateiarten

| Art | Endungen | Was gelesen wird |
|---|---|---|
| Office und PDF | `.pdf .docx .xlsx .xls .pptx .epub`; `.rtf .odt .ods .odp` (und `.doc` am Mac) nur mit der Python-Umgebung und dem Skill `office-files` von `opencode4brain` (Abschnitt 4.4); `.ppt` und sonst `.doc` scheitern | das Markdown in `parsed/` oder die Fassung in `.opencode/files` neben der Datei |
| Outlook | `.msg` | Betreff, Beteiligte, Text; Office/PDF-Anhänge werden mit umgewandelt |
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
| `raw` | bei `--copy` der Pfad unter `raw/`, sonst wie `source` |
| `markdown` | die Textfassung; bei Textdateien die Datei selbst; leer, wenn die Umwandlung keinen Text ergab |
| `kind` | `text`, `msg`, `ocr` oder die Art, die der Umwandler meldet (z. B. `markitdown`) |
| `imported` | wann dieser Inhalt aufgenommen wurde |
| `seen` | alle Pfade mit diesem Inhalt, je mit Größe und Änderungszeit |
| `error`, `ocr` | bei einer Datei ohne Text: der Grund und die OCR-Einstellung beim Versuch |

Daraus folgt:

- **Doppelte Inhalte** werden einmal umgewandelt; im Korpus sind zwei Dateien gleichen Inhalts
  trotzdem zwei Einträge der Liste.
- **Schneller zweiter Lauf:** Sind Größe und Änderungszeit einer Datei gleich wie in `seen`,
  wird ihre Prüfsumme nicht neu gerechnet (die Datei wird nicht gelesen).
- **Geänderte Datei:** neuer Inhalt, neuer Eintrag; der alte verliert den Pfad und wird beim
  Korpus samt seiner Textfassung gestrichen.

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
- **Umgekehrt:** Hält ein Wiki oder Korpus schon den Text einer Datei in ihrem jetzigen Stand,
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
installiertes markitdown sind nötig. Ohne sie gilt der bisherige Weg über `uv`. Findet
`server.js` auf dem Rechner gar kein Python, trägt es den Interpreter dieser Umgebung in Skill
und Befehl ein.

**RTF und OpenDocument** (`.rtf .odt .ods .odp`, am Mac auch `.doc`) liest markitdown nicht
(RTF käme als Rohtext heraus). `markitdown_convert.py` gibt sie deshalb an die Leser von
`doc2md.py` weiter; ohne Umgebung und Skill meldet es für diese Endungen, was fehlt.

## 5. Korpus

### 5.1 Anlegen

```sh
wiki.py init --corpus --name projekt-x          # ./.wiki im aktuellen Ordner
wiki.py init D:\pfad\korpus --corpus --name kunde-a
wiki.py import <Ordner> --wiki projekt-x
```

Ohne Pfad liegt der Korpus als `.wiki` im aktuellen Ordner. Ein Import dieses Ordners lässt ihn
aus (versteckter Ordner; ein Korpus nimmt sich außerdem nie selbst auf). Ein Ordner, der schon
ein Wiki mit Seiten ist, kann kein Korpus werden. Vorgesehen ist ein Ordner je Projekt.

Zwei Wege führen dorthin:

- **Im Chat:** „lege einen Korpus für diesen Ordner an“; der Skill ruft die beiden Befehle auf.
- **In der Desktop-App** (ab 1.6.0): im Side-Panel **Korpus …**. Das Formular nimmt den Ordner
  (vorbelegt mit dem des offenen Chats, oder über den Ordner-Dialog des Systems) und einen Namen
  (aus dem Ordnernamen vorgeschlagen: `Akten Müller & Co` → `akten-mueller-co`). Der
  Hauptprozess der App ruft dann selbst `wiki.py init <Ordner>/.wiki --corpus --name <Name>` und
  `wiki.py import <Ordner> --wiki <Name>` auf – ohne Modell und ohne Chat – und meldet, wie
  viele Dateien gelistet sind und wie viele keinen Text ergaben. Ein Name, der schon einem
  anderen Projekt gehört, wird abgelehnt, bevor etwas angelegt wird. Aktiv wird der Korpus
  dadurch nicht (`/wiki use <Name>`). Benutzt wird die Kopie von `wiki.py`, die das Plugin für
  den Agenten installiert hat, sonst die im Paket; Python wird gesucht wie beim Start des
  Plugins (3.10 oder neuer).

### 5.2 Dateiliste

`corpus/files.json` hat je Datei: Name, Ordner, Pfad des Originals, Pfad der Textfassung,
Titel, Überschriften, Größe, Änderungsdatum, Art. Titel und Überschriften kommen ohne Modell
aus den ersten 400 Zeilen der Textfassung: die erste Markdown-Überschrift, bei einem
umgewandelten Dokument ohne Überschrift die erste Textzeile, sonst der Dateiname.

Die Textfassungen stehen relativ zum Korpus in der Liste. Auf einer Freigabe gilt sie damit für
jeden, gleich unter welchem Laufwerk er sie sieht. Die Originale stehen so darin, wie sie beim
Aufnehmen angegeben wurden – auf Freigaben also UNC-Pfade verwenden.

`wiki.py files` zeigt die Liste (50 je Seite, `--offset N` blättert), `files --unreadable` die
Dateien ohne Text mit dem Grund. `index.md` nennt höchstens 2 000 Dateien, damit die Regel des
Skills „zuerst `index.md` lesen“ auch hier gilt.

### 5.3 Abgleich

`wiki.py sync [--wiki <Name>]` durchläuft jede gemerkte Quelle neu:

- Neue und geänderte Dateien werden umgewandelt, unveränderte nicht gelesen.
- Dateien, die es nicht mehr gibt, werden gestrichen – **nur unter Quellen, die gerade
  erreichbar sind.** Ein Ordner, der fehlt, gilt als offline, nie als geleert; seine Dateien
  bleiben in der Liste.
- Eine Datei, die keinen Text ergab und sich nicht geändert hat, wird nicht jedes Mal neu
  versucht, sondern erst, wenn sie sich ändert oder die OCR-Einstellung wechselt.
- Ein Manifest entsteht nur, wenn sich etwas geändert hat.
- `sync --drop <Ordner>` nimmt einen Ordner samt seinen Dateien heraus.

Der Skill ruft `sync` zu Beginn der Arbeit mit einem Korpus auf. Mit jeder Änderung einer Datei
wird sie beim nächsten Abgleich neu umgewandelt und neu beim PII-Dienst angemeldet.

**Wer abgleicht:** nur, wer Schreibrecht auf den Korpus hat. Für alle anderen meldet `sync`,
dass sie hier lesen, und endet ohne Fehler. Bei einem zentralen Korpus auf einer Freigabe hält
ihn also aktuell, wer ihn pflegt; alle anderen lesen die Liste, die dabei entstand.

### 5.4 Grenzen des Korpus

- Die Suche kennt den Inhalt nicht. Wer eine Datei über das finden will, was darin steht,
  braucht `grep` (Abschnitt 6) oder ein Wiki.
- Gedacht für Ordner bis zu einigen Hundert Dateien. Ein Index mit Suchdaten je Datei (RAG) ist
  vorbereitet (`files.json` kann weitere Felder tragen), aber nicht gebaut.
- Nichts sperrt: Zwei gleichzeitige Abgleiche desselben Korpus können sich überschreiben.

## 6. Suche

`wiki.py search "<Wörter>"` durchsucht das aktive Projekt und alle mit Suchmodus `always`.

| Schalter | Umfang |
|---|---|
| (keiner) | aktives Projekt und alle `always` |
| `--on-demand` | zusätzlich alle `on-demand` |
| `--with A,B` | zusätzlich die genannten |
| `--all` | alle lesbaren |
| `--only-active` | nur das aktive |
| `--wiki X` | nur X |

**Wiki-Seiten** werden nach ihrem Text gewichtet (BM25 über die Wörter der Anfrage, Zuschlag
für Treffer in Titel und Schlagwörtern). Je Treffer: Titel, `Original:`, `Text:` (wenn das
Original umgewandelt wurde), `Wiki:` (die Seite) und ein Auszug.

**Korpus-Dateien** werden über Dateiname (stärkstes Gewicht), Titel, Ordner und Überschriften
gefunden. Der Text wird nicht durchsucht und nicht ausgegeben. Je Treffer: Name, `Text:`,
`Original:`, Ordner, Größe, Datum.

In einer Suche über mehrere Projekte stehen zuerst die Seiten, darunter in einem eigenen Block
die Dateien; jeder Treffer trägt den Namen seines Projekts in eckigen Klammern. Die letzte Zeile
nennt, was durchsucht wurde und welche `on-demand`-Projekte ausgelassen wurden.

`wiki.py grep "<Muster>"` ist der ausdrückliche zweite Schritt: Es durchsucht die Textfassungen
selbst (regulärer Ausdruck) und nennt je Datei die Trefferzeilen, `Original:` und `Text:`.

## 7. Listen, Auflösung, Rechte

**Welches Projekt gemeint ist** (das aktive, Ziel jedes Schreibens), in dieser Reihenfolge:
`--wiki` → Umgebungsvariable `LLM_WIKI` → Projekt-Konfiguration (`.opencode/llm-wiki.json`,
`llm-wiki.json`, `.wiki.json`) → `wiki.py use <Name>` → nächster Ordner `wiki/` oder `.wiki/`
aufwärts vom Arbeitsverzeichnis → `default` der Registry → `~/wiki`.

**Listen.** `~/.config/opencode/llm-wiki.json` nennt entweder die Projekte selbst (ein Nutzer)
oder verweist mit `sources` auf Listen:

| Liste | Gepflegt von | Für den Nutzer |
|---|---|---|
| `global` | zentral | schreibgeschützt; Suchmodus `always`, wenn nichts anderes steht |
| `team` | zentral, je Team | schreibgeschützt; `always` |
| `private` | Nutzer (`llm-wiki.private.json`) | `init --name`, `register`, `use`, `config` schreiben hierher; Suchmodus `active` |

Gleicher Name in zwei Listen: global vor Team vor privat. Eine Liste, die nicht erreichbar
ist, wird übersprungen und in `wiki.py list` als Warnung genannt.

**Rechte** – `read` (suchen, lesen), `write` (aufnehmen, ändern, abgleichen, anmelden),
`create` (neue Projekte anlegen) – auf drei Ebenen: allgemein für den Nutzer, je Projekt
(ersetzt die allgemeine Angabe), und `<Wiki>/.wiki-policy.json` des Eigentümers als Obergrenze.
Ein zentrales `false` kann der Nutzer nicht einschalten. `wiki.py guard --right write` endet
mit 3, wenn das Recht fehlt. Das ist eine Leitplanke, keine Zugriffskontrolle: Harte Grenzen
setzt das Dateisystem.

`wiki.py rename <alt> <neu>` benennt Eintrag und, wenn er so hieß, den Ordner um und passt die
Pfade im Cache an.

## 8. Texterkennung (OCR)

Gescannte PDFs und Bilder folgen der zentralen Einstellung `ocr` in `llm-wiki.json`:

- `reject` (Vorgabe): Ein Scan ergibt keinen Text. Im Wiki meldet der Import einen Fehler; im
  Korpus steht die Datei unter `files --unreadable`. Bilddateien werden ausgelassen.
- `router`: Jede Seite geht als Bild an das genannte Modell beim LLM-Router; das Ergebnis liegt
  als `kind: ocr` im Cache. Ob ein Scan das Haus verlässt, entscheidet damit das Modell
  (`apple-vision-ocr` läuft lokal).

Ein Korpus übernimmt die Einstellung und schaltet OCR nicht von sich aus ein. Wechselt sie auf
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
| Wann | nach `import` und in `sync` (bei einem Wiki tut `sync` nur das); abschaltbar mit `--no-pii` |
| Was | die Textfassungen der aufgenommenen Dateien, `index.md`, beim Wiki zusätzlich alle Seiten |
| Referenz | `wiki:<Kennung>/file/<Pfad des Originals>` und `wiki:<Kennung>/page/<Seite>.md` |
| Kennung | Zufallszahl je Projekt in `.wiki-cache/pii/state.json` |
| Zugang | `~/.config/opencode/piivault.url` und `piivault.key`, oder `PII_VAULT_URL` und `PII_VAULT_KEY` |
| Wer | nur Nutzer mit Schreibrecht; die Funde gelten für alle Chats aller Nutzer |

Ablauf je Abgleich: holen, was der Dienst unter der Kennung hält; schicken, was fehlt oder sich
geändert hat (Pakete bis 2 MB Text; Texte über 30 MB gar nicht); freigeben, was es hier nicht
mehr gibt. Ein Text, den der Dienst angenommen, aber noch nicht durchsucht hat, wird frühestens
nach einer Stunde noch einmal geschickt. `wiki.py unregister <Name>` gibt alles frei
(`--keep-pii`, wenn andere das Projekt weiter nutzen), `wiki.py sync --release` tut nur das.

Der Dienst behält die Funde, solange die Datei im Wiki oder Korpus liegt; alles andere 30 Tage.

**Der Dienst ist nie Voraussetzung.** Ohne Einrichtung oder ohne Verbindung steht das in der
Zeile `pii:` der Ausgabe, und Import, Suche und Lesen laufen unverändert. An den Dienst gehen
nur Texte von Dateien, die ein Nutzer selbst aufgenommen hat.

Gemessen mit Dienst 1.1.2: Eine vorab angemeldete Textfassung von 36 KB, so gelesen, wie `read`
sie liefert, ergibt 12 Stücke, von denen 11 bekannt sind – neu ist nur die Kopfzeile von `read`.
Einzelheiten zur Stückelung: [`pii-schutz.md`](pii-schutz.md), Abschnitt 11.

## 10. Was der Agent tut

Der Skill gibt dem Modell diese Abläufe vor:

**Frage beantworten:** `guard --right read` → `index.md` des aktiven Projekts lesen →
`search` einmal → nur die Kandidaten lesen. Bei Treffern aus einem Korpus den Pfad `Text:`
lesen, lange Texte in Teilen. Zitiert wird mit Titel und `Original:`-Link.

**Korpus:** zu Beginn `sync`; suchen mit Wörtern, die in einem Dateinamen oder Titel stünden,
nicht mit der ganzen Frage; kein Treffer → `files` durchsehen oder `grep`. Nie Seiten in einen
Korpus schreiben.

**Wiki, Quelle aufnehmen:** `guard --right write` → `import` → Textfassung lesen → Seite in
`sources/` schreiben, betroffene Seiten gezielt ergänzen → `relink` und `reindex` → Zeile in
`log.md`. `relink` schreibt in jede Quellenseite den Link zum Original und darunter
`- **Text:** …`, den Pfad der Textfassung relativ zum Wiki.

Im Chat: `/wiki` (Status), `/wiki use`, `/wiki list`, `/wiki search`, `/wiki mode`,
`/wiki rename`, `/wiki lint`, `/wiki sync`, `/wiki files`.

## 11. Befehle von `wiki.py`

| Befehl | Zweck |
|---|---|
| `init [Pfad] [--corpus] [--name N] [--global\|--shared] [--search M]` | Wiki oder Korpus anlegen und eintragen |
| `import`/`ingest <Quelle> [--wiki] [--copy] [--dry-run] [--limit N] [--max-size MB] [--no-pii]` | aufnehmen und umwandeln |
| `sync [--wiki] [--drop Ordner] [--release] [--no-pii]` | Korpus abgleichen; Texte beim PII-Dienst anmelden |
| `files [--wiki] [--limit N] [--offset N] [--unreadable]` | Dateien mit ihrer Textfassung |
| `search <Wörter> [Umfang] [--limit N] [--type T]` | Seiten und Korpus-Dateien finden |
| `grep <Muster> [Umfang]` | in den Textfassungen suchen |
| `list`, `which`, `use <Name\|auto>` | Projekte, aktives Projekt |
| `register`, `unregister [--keep-pii]`, `rename` | Einträge der eigenen Liste |
| `permissions`, `guard --right R`, `grant`, `config` | Rechte, Suchmodus, Vorgabe |
| `status`, `dashboard`, `stats`, `lint` | Zustand, Kennzahlen, Prüfung der Verweise |
| `reindex`, `relink` | `index.md` neu schreiben; Verweise auf Original und Textfassung |
| `sources [--wiki]` | nur Korpus: die aufgenommenen Ordner mit Dateianzahl, Dateien ohne Text und ob sie gerade erreichbar sind |
| `pending [--wiki]` | nur Wiki: aufgenommene Dateien, die noch keine Quellenseite haben (Feld `raw` im Kopf der Seite) |

Fast alle Befehle kennen `--json`; `-v` schreibt den Fortschritt auf die Fehlerausgabe.
`files --unreadable --json` nennt je Datei zusätzlich `reason`, einen festen Code für den Grund:
`scan` (Scan, Texterkennung aus), `ocr` (Texterkennung fand nichts), `reader` (für das Format
fehlt ein Leser), `empty` (kein Text), `error` (alles andere).

**Verwalten in der Brain-Agent-App:** Unter „Wissen“ geht alles davon auch mit Knöpfen:
anlegen, Ordner hinzufügen und herausnehmen, abgleichen (auch regelmäßig), Probesuche,
Suchmodus, Rechte, umbenennen, abmelden. Die App ruft dafür dieselben Befehle mit `--json` auf;
Seiten schreibt weiterhin das Modell, die App öffnet dafür einen Chat. Siehe
[`setup.md`](setup.md), Abschnitt 15.

## 12. Grenzen

- **Leitplanken, keine Sicherheit:** Rechte prüft das Skript; die Dateien bleiben daneben
  erreichbar.
- **Nichts wird gesperrt:** Gleichzeitiges Schreiben zweier Nutzer kann sich überschreiben.
- **Pfade der Originale** gelten so, wie sie beim Aufnehmen angegeben wurden. Wer eine Freigabe
  unter einem anderen Laufwerksbuchstaben sieht, erreicht die Textfassungen, die Originale nur
  bei UNC-Pfaden.
- **Umwandlung** ist so gut wie markitdown: Tabellen und Spaltensatz in PDFs kommen nicht immer
  sauber an. Ein Scan ohne OCR ergibt keinen Text.
- **Korpus-Suche** findet nur über Namen und Überschriften (Abschnitt 5.4).
- **Vorab-Prüfung** hilft nur, wenn der Agent die Textfassung mit `read` liest. Ein Ausschnitt
  einer Datei kostet an seinen beiden Enden weiterhin Erkennung.
- **Registry und `XDG_CONFIG_HOME`:** `wiki.py` sucht die Registry immer unter
  `~/.config/opencode` (oder `LLM_WIKI_REGISTRY`), die Zugangsdateien des PII-Dienstes auch
  unter `XDG_CONFIG_HOME`.

## 13. Geplant, nicht gebaut

- Index mit Suchdaten je Datei (RAG) für die Korpus-Suche.
- `.ppt` und (außer am Mac) `.doc`: markitdown liest die alten Binärformate nicht; sie stehen
  nach dem Import unter den Dateien ohne Text.

Umgesetzt außerhalb dieses Plugins: Lesen, Erstellen und Ändern von Office- und PDF-Dateien im
Chat („lies xyz.pdf“) leistet der Skill `office-files` von `opencode4brain` 0.8.0
([`plan-office.md`](plan-office.md)); das Zusammenspiel beschreibt Abschnitt 4.4.

Der Plan, nach dem der Korpus gebaut wurde, mit den Entscheidungen des Auftraggebers:
[`plan-korpus.md`](plan-korpus.md).

## 14. Wo was steht

| Datei | Inhalt |
|---|---|
| `wiki/server.js` | Skill und Befehl nach `~/.config/opencode` bringen, Python finden |
| `wiki/skills/llm-wiki/SKILL.md` | Anweisungen an das Modell |
| `wiki/skills/llm-wiki/scripts/wiki.py` | alle Befehle, Listen, Rechte, Import, Suche über Seiten |
| `wiki/skills/llm-wiki/scripts/corpus.py` | Korpus: Dateiliste, Namenssuche, Streichen; Anmelden beim PII-Dienst |
| `wiki/skills/llm-wiki/scripts/markitdown_convert.py` | Umwandeln, OCR-Einstellung, Prüfsummen; gemeinsame Python-Umgebung und Fassungen in `.opencode/files` finden |
| `wiki/skills/llm-wiki/scripts/msg_extract.py`, `ocr_router.py` | Outlook-Mails; Scans über den Router |
| `wiki/skills/llm-wiki/scripts/wiki_cmd.py`, `wiki/commands/wiki.md.template` | der Befehl `/wiki` |
| `wiki/src/gui.tsx`, `wiki/src/contract.ts`, `wiki/gui-experimental.cjs` | Side-Panel und sein Kanal zum Hauptprozess |
| `wiki/src/create.js` | Korpus aus dem Side-Panel anlegen (ruft `wiki.py` auf) |
| `wiki/test/` | Tests: was die App liest (`test_app_views.py`), Listen und Rechte, OCR, Korpus und PII-Anmeldung (mit Schein-Dienst), eine Fassung je Original (`test_shared_versions.py`), `server.js`, Anlegen aus dem Panel |
| `wiki/README.md` | Installation und Bedienung |
