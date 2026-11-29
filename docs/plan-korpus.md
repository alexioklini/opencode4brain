# Plan: Projektkorpus im Wiki-Plugin, mit Vorab-Erkennung im PII-Dienst

Stand 29.11.2026 · für eine neue Sitzung geschrieben, die nichts von der bisherigen weiß.

## Ziel

Das Wiki-Plugin (`wiki/`, eigenständiges Plugin `opencode-wiki`, zuletzt `wiki-v1.4.0`) bekommt
eine zweite Art von Projekt: den **Korpus**. Ein Korpus nimmt die Dateien eines Ordners auf,
wandelt sie in Text um und listet sie – ohne dass ein Modell Seiten schreibt und ohne
Modellkosten. Nebeneffekt für Wiki **und** Korpus: Die Texte, die ein Agent später liest, werden
beim PII-Dienst vorab zur Prüfung angemeldet, sodass das Lesen im Chat keine Erkennung mehr kostet.

**Fertig heißt:**

- `wiki.py init --corpus`, `import`, `sync`, `search`, `files` arbeiten für einen Korpus; ein Wiki
  verhält sich wie bisher (alle vorhandenen Tests unverändert grün: in `wiki/` `npm run check`).
- Korpus-Projekte stehen in denselben Listen (global, Team, privat) mit denselben Suchmodi und
  Rechten wie Wikis und werden von `search` gleich einbezogen.
- Die Korpus-Suche liefert **nur eine Liste von Dateien**; das Modell wählt selbst, was es liest.
- Import und `sync` melden die lesbaren Texte beim PII-Dienst an und geben entfernte frei; ohne
  erreichbaren Dienst funktioniert alles andere unverändert.
- Skill-Text, README des Wiki-Plugins und `docs/pii-schutz.md` beschreiben es; Release
  `wiki-v1.5.0`.

## Festlegungen des Auftraggebers (29.11.2026)

1. Der Korpus ist ein **Modus im Wiki-Plugin**, kein eigenes Plugin.
2. Gesucht wird **über das Wiki**; je nach Art des Projekts kommen Wiki-Seiten oder Korpus-Dateien.
3. **Ein Ordner je Projekt.** Zentrale Ablagen für alle gehören zum Vorhaben Nutzer und Teams.
4. Funde im PII-Dienst bleiben, **solange die Datei im Wiki oder Korpus liegt**; alles andere
   30 Tage (im Dienst schon so gebaut).
5. Neu geprüft wird **bei jeder Änderung** einer Datei.
6. **Alle Dateitypen samt OCR**; die OCR läuft über ein lokales Modell.
7. Die Korpus-Suche liefert **nur passende Dateinamen bzw. eine Dateiliste**, keine Textauszüge.
   Später erweiterbar um einen Index mit Suchdaten je Datei (RAG) – **RAG jetzt nicht**.
8. **Keine eigenen Werkzeuge** im Plugin: lokal installierte Programme plus Skill. Der Versuch
   mit einem eigenen Tools-Dienst hat früher mehr Probleme gemacht als gelöst.
9. **Nicht Teil dieses Vorhabens:** Lesen, Erstellen und Ändern von Office- und PDF-Dateien im
   Chat („lies xyz.pdf“). Das wird gesamthaft als eigenes Vorhaben angegangen. Der Korpus wandelt
   nur beim Aufnehmen um, wie das Wiki heute.

## Ausgangslage

### Wiki-Plugin (gelesen, nicht verändert)

- `wiki/skills/llm-wiki/scripts/wiki.py` (2 516 Zeilen, nur Standardbibliothek): Befehle `init`,
  `import`/`ingest`, `search`, `grep`, `list`, `use`, `reindex`, `relink`, `lint`, `stats`,
  `status`, `dashboard`, Rechte (`guard`, `grant`, `config`).
- Ein Wiki ist ein Ordner mit `index.md` und `log.md` (`is_wiki`). Listen: Registry
  `~/.config/opencode/llm-wiki.json` verweist auf Listendateien mit `scope` global / team /
  private; je Eintrag `path`, `search` (`always`, `on-demand`, sonst nur aktiv), `permissions`.
  `search_targets` bestimmt, welche Wikis eine Suche umfasst.
- `cmd_import` (Zeile 1075): durchläuft Datei, Ordner oder Freigabe, wandelt PDF, Office und
  `.msg` über `markitdown_convert.py` um (Ergebnis in `<wiki>/.wiki-cache/parsed/<name>.<sha8>.md`),
  Text- und Codedateien bleiben am Ort. Es schreibt **keine** Wiki-Seiten, sondern ein Manifest
  und `.wiki-cache/imports/index.json` (Schlüssel SHA-256 der Datei → `source`, `raw`, `markdown`,
  `kind`, `imported`). Standard ist `--in-place` (nichts wird kopiert).
- `markitdown_convert.py`: `CONVERTIBLE`, `TEXT_SOURCES`, `file_sha256`, OCR über den Router
  (`ocr_settings`, Modus `reject` oder `router`).
- Wiki-Seiten enthalten eine Zusammenfassung und einen Verweis auf das Original (`raw:` und die
  Zeile „Original“). Die Suche gibt Titel, Original und Wiki-Seite aus, **nicht** den Pfad der
  umgewandelten Fassung.
- Tests: `wiki/test/test_wiki_lists.py`, `test_ocr.py` (unittest, rufen `wiki.py` als Prozess in
  einer Sandbox mit eigenem `HOME` und `LLM_WIKI_REGISTRY` auf), `server.test.mjs`.

### PII-Dienst (gebaut, Dienst 1.1.0 läuft auf dem M4)

- `POST /v1/prepare` `{items: [{ref, text}]}` → `{queued, refused, waiting}`; antwortet sofort,
  erkennt im Hintergrund. Mit `ref` bleiben die Funde, bis die Referenz freigegeben oder mit
  anderem Text neu angemeldet wird.
- `POST /v1/prepare/release` `{refs}` oder `{prefix}`; `GET /v1/prepare/refs?prefix=`.
- Funde liegen je **Textstück** vor (Stückgrenzen nach Inhalt, Zeilennummern von `read`
  ausgeblendet): Auch ein Ausschnitt einer angemeldeten Datei trifft.
- Zugang lokal bei jedem Nutzer: `~/.config/opencode/piivault.url` und `piivault.key`.
- Beschreibung: `docs/pii-schutz.md` Abschnitt 11; Messwerte in `docs/plan-last.md`.

### Am echten opencode 2.4.1 geprüft

- `read` liefert „Read file <Pfad>, lines a-b“ und danach jede Zeile als `N: Text`.
- Für ein PDF liefern weder ein Anhang noch `read` Text: Die Datei geht unverändert ans Modell
  (nur bei Modellen mit PDF-Eingabe) oder gar nicht. Ein Modell hilft sich dann über die Shell
  (im Versuch: pymupdf in eine Textdatei, dann `read`). Daraus folgt: **Der Agent muss die
  Textfassung lesen, nicht das Original.**

## Entwurf

### Was ein Korpus ist

- Ein Wiki-Ordner mit `index.md` und `log.md` (damit `is_wiki`, Rechte und Listen unverändert
  greifen) und der Markierung `corpus.json` (`{"kind": "corpus", "sources": [{path, mode}]}`).
  Keine Ordner `sources/`, `entities/`, `concepts/`, `synthesis/`.
- `wiki.py init --corpus [--name …]` legt ihn an und trägt ihn wie ein Wiki in die Liste ein
  (zusätzliches Feld `kind`, nur zur Anzeige; maßgeblich ist die Markierung im Ordner).
- `index.md` wird aus der Dateiliste erzeugt (eine Zeile je Datei, höchstens 2 000), damit die
  Regel des Skills „zuerst `index.md` lesen“ weiter gilt.

### Aufnehmen und Abgleichen

- `wiki.py import <Ordner> --wiki <Korpus>` wie heute. Danach, nur bei einem Korpus: Quelle in
  `corpus.json` merken, Dateiliste neu schreiben (`.wiki-cache/corpus/files.json`: Name, Ordner,
  Original, Pfad der Textfassung, Titel und Überschriften aus den ersten Zeilen, Größe, Datum).
- **Schneller zweiter Lauf:** `cmd_import` merkt je Datei Größe und Änderungszeit im
  `index.json` und überspringt das Prüfsummen-Rechnen, wenn beides gleich ist.
- `wiki.py sync [--wiki …]` (neu): für einen Korpus jede gemerkte Quelle neu durchlaufen
  (geänderte Dateien werden neu umgewandelt), Einträge entfernter Dateien streichen – **nur
  unter Quellen, die gerade erreichbar sind**, damit eine Freigabe, die offline ist, nichts
  verliert –, Liste neu schreiben, PII abgleichen. Für ein Wiki: nur PII abgleichen.
- Wann `sync` läuft: der Skill ruft es zu Beginn der Arbeit mit einem Korpus auf („beim Öffnen
  des Projekts“). Kein Hintergrunddienst, kein Polling.

### Suche

- `wiki.py search "<Wörter>"` unverändert für Wikis. Ist ein Ziel ein Korpus, kommen von dort
  Dateien: Treffer über Dateiname (stärkstes Gewicht), Titel, Ordner, Überschriften; **der Text
  der Dateien wird nicht durchsucht und nicht ausgegeben.** Ausgabe je Treffer: Name, Ordner,
  Größe, Datum, `Text:` (der Pfad, den der Agent mit `read` liest) und `Original:`.
- `wiki.py files [--wiki …]` (neu): alle Dateien eines Korpus, blätterbar.
- `grep` (vorhanden, durchsucht umgewandelte Originale) bleibt als ausdrücklicher zweiter Schritt.
- Auch die Wiki-Suche und die Quellenseiten nennen künftig neben „Original“ den Pfad der
  Textfassung (`Text:`), damit der Agent nicht das Original liest.
- Vorbereitet für später, jetzt nicht gebaut: `files.json` kann je Datei weitere Suchdaten
  aufnehmen (RAG).

### Anmelden beim PII-Dienst

- Neues Modul `wiki/skills/llm-wiki/scripts/corpus.py` (nur Standardbibliothek), von `wiki.py`
  nur bei Bedarf geladen.
- Angemeldet wird, was ein Agent später liest: bei Wiki und Korpus die Textfassungen der
  aufgenommenen Dateien (umgewandelte Fassung oder die Textdatei selbst), beim Wiki zusätzlich
  die Wiki-Seiten.
- Referenz: `wiki:<Kennung>/file/<Pfad des Originals>` bzw. `wiki:<Kennung>/page/<Seite>`. Die
  Kennung ist eine Zufallszahl je Wiki/Korpus in `.wiki-cache/pii/state.json`; dort steht auch
  je Referenz die Prüfsumme des zuletzt gesendeten Texts.
- Ablauf je Abgleich: vom Dienst die gehaltenen Referenzen holen; senden, was fehlt oder sich
  geändert hat (in Paketen von höchstens 2 MB Text); freigeben, was es hier nicht mehr gibt.
- Der Dienst ist optional: ohne `piivault.url`/`piivault.key` oder ohne Verbindung wird das
  gemeldet und sonst nichts; Import, Suche und Lesen hängen nicht daran.
- Beim Entfernen eines Wikis/Korpus aus der Liste (`unregister`) bzw. ausdrücklich
  (`sync --release`): alles unter der Kennung freigeben.

### Skill

Ein kurzer Abschnitt „Corpus“ in `SKILL.md` (kein zweiter Skill): anlegen, aufnehmen, zu Beginn
`sync`, suchen (liefert Dateien), dann die unter `Text:` genannte Datei mit `read` lesen – nie
das Original-PDF. Kein Schreiben von Seiten in einem Korpus.

## Schritte in dieser Reihenfolge

Nach jedem Schritt: in `wiki/` `npm run check` grün.

1. **`corpus.py` fertigstellen und testen.** Ein Entwurf liegt vor (siehe „Stand“), ist aber nie
   gelaufen. Neuer Test `wiki/test/test_corpus.py` im Stil von `test_wiki_lists.py`: Sandbox,
   Textdateien (brauchen kein markitdown), ein Schein-PII-Dienst (`http.server` in einem Thread),
   der Anmeldungen, Freigaben und Referenzen mitschreibt.
2. **`wiki.py`:** `init --corpus`; `cmd_import` mit Größe/Änderungszeit und dem Nachlauf für den
   Korpus; `sync`; `files`; `search` mischt Wiki-Seiten und Korpus-Dateien; `reindex` schreibt
   bei einem Korpus die Dateiliste; `list` zeigt die Art; `unregister` gibt frei.
3. **Textfassung sichtbar machen (Wiki):** `search` und `relink` nennen `Text:` neben `Original:`.
4. **PII-Abgleich einhängen:** nach `import` und in `sync`, abschaltbar mit `--no-pii`.
5. **Skill-Abschnitt, README des Wiki-Plugins, `docs/pii-schutz.md`** (Abschnitt 11: wer anmeldet
   und unter welcher Referenz), `README.md` im Repo.
6. **Mit echtem opencode prüfen:** ein Korpus aus einem Ordner mit Text- und PDF-Dateien, eine
   Frage, die eine Datei daraus braucht; im Protokoll des Dienstes (`pieces`, `pieces_known`)
   nachsehen, dass das Lesen keine Erkennung mehr kostet.
7. **Release** `wiki-v1.5.0` (Version in `wiki/package.json`, Tag, Zeile in der lokalen
   `opencode.json`).

## Was sich nicht ändern darf

- Wikis verhalten sich wie bisher; die vorhandenen Tests bleiben unverändert grün.
- Keine neuen Werkzeuge, kein Hintergrunddienst, kein Polling.
- `wiki.py` und `corpus.py` bleiben bei der Standardbibliothek und laufen unter Windows
  (Pfade, UNC-Freigaben, `retry_io` für wackelige Freigaben wie im Bestand).
- Der PII-Dienst ist nie Voraussetzung dafür, dass Import, Suche oder Lesen funktionieren.
- An den PII-Dienst gehen nur Texte von Dateien, die der Nutzer selbst in ein Wiki oder einen
  Korpus aufgenommen hat.

## Stand zum Zeitpunkt dieses Plans

- `wiki/skills/llm-wiki/scripts/corpus.py` liegt als **Entwurf** im Repo (zusammen mit diesem
  Plan committet, nie ausgeführt, kein Test, von `wiki.py` nicht benutzt): Markierung, Dateiliste aus `index.json`, Suche über
  Namen, Streichen entfernter Einträge, PII-Abgleich und Freigabe. Vor dem Weiterbauen lesen und
  an Schritt 1 prüfen; er ist kein geprüfter Stand.
- `wiki.py`, Skill, Tests und READMEs sind unverändert.
- Repo: `main` bei Tag `v0.5.0` (Plugin 0.5.0, Dienst 1.1.0), Dienst 1.1.0 auf dem M4.

## Offene Punkte für den Auftraggeber

- **Ordnerwahl:** Gibt der Nutzer den Ordner beim Anlegen im Chat an („lege einen Korpus für
  diesen Ordner an“), oder soll es dafür einen Eintrag im Wiki-Seitenbereich der Desktop-App
  geben? Der Plan geht vom Chat aus; die Oberfläche bliebe unverändert.
- **Zentrale Korpora auf einer Freigabe:** Wer führt dort `sync` aus und meldet beim PII-Dienst
  an – jeder Nutzer, der den Korpus öffnet, oder nur, wer Schreibrecht hat? Vorschlag: nur mit
  Schreibrecht; alle anderen lesen.
- **Größe:** Ab welcher Dateizahl ist die Namenssuche zu grob? Erst mit echten Ordnern zu sehen.
- **OCR:** läuft nur, wenn im Wiki `ocr.mode = router` gesetzt ist. Soll ein Korpus das von sich
  aus einschalten oder die Einstellung des Administrators übernehmen? Vorschlag: übernehmen.
