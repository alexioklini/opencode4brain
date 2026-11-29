# Plan: Projektkorpus im Wiki-Plugin, mit Vorab-Erkennung im PII-Dienst

Stand 29.11.2026 · umgesetzt mit `wiki-v1.5.0` (siehe „Stand“ unten). Geschrieben für eine neue Sitzung, die nichts von der bisherigen weiß.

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

## Stand (29.11.2026): umgesetzt, `wiki-v1.5.0`

Alle sieben Schritte sind gebaut. Beschreibung für Nutzer: [`wiki/README.md`](../wiki/README.md),
Abschnitt „Projektkorpus“; die Anmeldung beim PII-Dienst: [`pii-schutz.md`](pii-schutz.md)
Abschnitt 11.

- `corpus.py` (Dateiliste, Namenssuche, Streichen, PII-Abgleich) und in `wiki.py`
  `init --corpus`, `import` mit Größe/Änderungszeit, `sync`, `files`, gemischte Suche, `Text:` in
  `search`, `grep` und `relink`. Tests: `wiki/test/test_corpus.py` (11 Fälle, mit einem
  Schein-PII-Dienst); die vorhandenen Tests sind unverändert grün.
- Gegenüber dem Entwurf dazugekommen: zwei Dateien gleichen Inhalts sind zwei Einträge (das
  Verzeichnis der Importe führt je Inhalt alle Pfade, `seen`); die Textfassungen stehen in der
  Liste relativ zum Korpus, damit sie auf einer Freigabe für jeden gelten; eine Datei ohne
  Text (Scan bei `ocr.mode = reject`) wird bei `sync` nicht jedes Mal neu versucht, sondern erst,
  wenn sie sich ändert oder die OCR-Einstellung wechselt; `sync --drop <Ordner>` nimmt einen
  Ordner wieder heraus; ein Text, den der Dienst noch nicht durchsucht hat, wird frühestens nach
  einer Stunde erneut geschickt.
- Mit echtem opencode 2.4.1 und dem Dienst 1.1.1 auf dem M4 geprüft: Korpus aus einem Ordner mit
  einem PDF (36 KB Text) und zwei Textdateien; der Agent rief `sync` und `files` auf, las die
  Textfassung und antwortete richtig. Im Protokoll des Dienstes: beim Lesen des PDF-Texts
  `pieces` 11, `pieces_known` 9, Erkennung 0,16 s.

**Dabei gefunden und im Dienst behoben (1.1.2):**

- Das erste und das letzte Textstück einer mit `read` gelesenen Datei traf der Dienst nicht,
  weil `read` eine Kopfzeile davor setzt und am Ende einen Zeilenumbruch weniger liefert; eine
  Datei aus nur einem Stück wurde beim Lesen ganz neu erkannt. Jetzt ist die Kopfzeile ein
  eigenes Stück und Leerraum am Ende zählt nicht: Alle Stücke der Datei treffen.
- Ein am Zeilenende getrennter Name (`Stadl-⏎bauer`) wurde ganz erkannt, aber nur bis zum
  Trennstrich gedeckt; der Rest ging im Klartext ans Modell. Jetzt wird er als Ganzes gedeckt.

Beides steht in [`pii-schutz.md`](pii-schutz.md), Abschnitte 6 und 11. Offen: ein Name, der ohne
Trennstrich über das Ende einer kurzen Zeile läuft, wird nicht erkannt (Abschnitt 13).

**Danach gebaut (`wiki-v1.6.0`):** der Eintrag im Side-Panel der Desktop-App („Korpus …“), der
einen Korpus für einen Ordner ohne Chat anlegt. OCR im Korpus ist mit `apple-vision-ocr`
geprüft (gescanntes PDF und Bild; erst abgelehnt, nach dem Umstellen vom nächsten `sync`
aufgenommen).

**Nicht gebaut:** RAG.

## Entschiedene Punkte (Auftraggeber, 29.11.2026)

- **Ordnerwahl:** beides. In diesem Vorhaben gibt der Nutzer den Ordner im Chat an („lege einen
  Korpus für diesen Ordner an“); ein Eintrag im Wiki-Seitenbereich der Desktop-App kommt als
  späterer Schritt dazu und ist nicht Teil von `wiki-v1.5.0`; er kam mit `wiki-v1.6.0`.
- **Zentrale Korpora auf einer Freigabe:** `sync` und die Anmeldung beim PII-Dienst führt nur
  aus, wer Schreibrecht auf den Korpus hat; alle anderen lesen.
- **Größe:** gerechnet wird mit bis zu einigen Hundert Dateien je Korpus. Dafür reichen die
  Namenssuche und die Grenze von 2 000 Zeilen in `index.md`.
- **OCR:** Der Korpus übernimmt die Einstellung des Administrators (`ocr.mode`); er schaltet OCR
  nicht von sich aus ein.
