# Plan: Office- und PDF-Dateien lesen, erstellen und ändern

Stand 29.11.2026 · **umgesetzt** mit `opencode4brain` 0.8.0 und `opencode-wiki` 1.7.0 (was beim
Bau anders wurde und was offen ist, steht unter „Ergänzungen“ am Ende).
Der Text darüber ist der Plan, wie er vor dem Bau stand.

## Ausgangslage

- opencode liest, erstellt und ändert PDF- und Office-Dateien heute schon: Das Modell schreibt
  dafür Python und führt es über die Shell aus. **Das funktioniert gut und bleibt so**, sofern
  die nötigen Bibliotheken auf dem Rechner sind. Sind sie es nicht, probiert das Modell herum
  (mehrere Runden, `pip install` ins System-Python, je Rechner anderes Ergebnis).
- `read` und Anhänge liefern für ein PDF oder eine Office-Datei keinen Text (geprüft an
  opencode 2.4.1).
- Das Wiki-Plugin (`wiki/`, [`wiki.md`](wiki.md)) wandelt beim Import schon um: markitdown,
  `msg_extract.py`, `ocr_router.py`. markitdown kommt dort über das Installationsskript
  (`uv tool install "markitdown[all]"`), der Skill wird vom Server-Teil nach
  `~/.config/opencode/skills` kopiert, der Python-Aufruf des Rechners wird in den Skill
  eingetragen (`wiki/server.js`, `installAssets`, `findPython`).
- Das Plugin `opencode4brain` wird per Git-Tag geladen (`opencode plugin add git+…#vX`); dabei
  läuft kein Installationsskript.
- PII: Was ein Werkzeug liefert, prüft der Dienst je nach Werkzeug. `read` wird voll geprüft
  (Namen und Muster), die Ausgabe von `bash` nur mit Mustern
  ([`pii-schutz.md`](pii-schutz.md) Abschnitt 4). Ein Text, den Python auf die Shell schreibt,
  wird also schwächer geprüft als derselbe Text aus einer Datei, die mit `read` gelesen wird.

## Was der Auftraggeber will (29.11.2026)

1. **Die nötigen Python-Bibliotheken werden mit `opencode4brain` ausgeliefert**, auf den
   Rechner, auf dem opencode läuft – für **Windows x64** und **macOS arm64**.
2. **Ein Skill erklärt dem Modell, dass sie da sind** und wofür:
   - Umwandeln nach Markdown mit markitdown,
   - gezieltes Auslesen mit Python,
   - Schreiben und Ändern mit Python.
3. **Markdown-Fassungen werden abgelegt:** Macht das Modell aus einer PDF- oder Office-Datei
   Markdown und liegt die Datei nicht in einem Korpus, kommt das Markdown in ein Verzeichnis
   `.opencode/files` **im selben Verzeichnis wie die Datei**.
4. **Erst nachsehen:** Der Skill sagt: Vor dem Lesen einer PDF- oder Office-Datei zuerst dort
   nachsehen, ob es eine Markdown-Fassung gibt, und diese benutzen.

Schon früher festgelegt und weiter gültig: keine eigenen Werkzeuge im Plugin, sondern lokal
installierte Programme und ein Skill.

## Vorschlag für den Aufbau

### 1. Eine eigene Python-Umgebung des Plugins

Die Bibliotheken kommen in **eine eigene Umgebung**, nicht ins System-Python:

- Ort: `~/.config/opencode/python-env` (Windows: `%APPDATA%\opencode\python-env`), mit einer
  Versionsdatei daneben – nicht unter dem Namen eines Plugins, weil das Wiki-Plugin dieselbe
  Umgebung später mitbenutzt.
- Der Skill nennt dem Modell **den genauen Aufruf** des Interpreters dieser Umgebung; der
  Server-Teil trägt ihn beim Einrichten in den Skill-Text ein (wie das Wiki-Plugin).
- Vorteil: auf jedem Rechner dieselben Versionen, kein `pip install` durch das Modell, nichts
  am System-Python verändert, sauber zu entfernen.

### 2. Was ausgeliefert wird

Eine festgeschriebene Liste mit Versionen (`office/requirements.lock`), als Vorschlag:

| Zweck | Bibliotheken |
|---|---|
| Umwandeln nach Markdown | `markitdown[all]` (bringt u. a. `pdfminer.six`, `mammoth`, `python-pptx`, `openpyxl`, `pandas`, `xlrd`, `olefile` mit) |
| Word lesen, schreiben, ändern | `python-docx` |
| Excel lesen, schreiben, ändern | `openpyxl` (über markitdown schon da), `xlsxwriter` |
| PowerPoint lesen, schreiben, ändern | `python-pptx` (schon da) |
| PDF gezielt auslesen (Seiten, Tabellen) | `pypdf`, `pdfplumber` |
| PDF erzeugen und zusammenfügen | `reportlab`, `pypdf` |
| Outlook-Nachrichten | `extract-msg` (wie im Wiki-Plugin) |

**Auslieferung für zwei Plattformen:** je Plattform ein Paket mit allen Rädern (Wheels),
`win_amd64` und `macosx_11_0_arm64`, für eine festgelegte Python-Version (Vorschlag 3.12),
gebaut mit einem eigenen Skript (`pip download --only-binary=:all: --platform … -r
requirements.lock`), zusammen mit dem eigenständigen Python der Plattform (unten). Installiert
wird ohne Netz: `pip install --no-index --find-links <Paket> -r requirements.lock`.

- Die Pakete sind groß (geschätzt 120–200 MB je Plattform samt Python, vor allem
  `pandas`/`numpy`; in Schritt 2 zu messen); sie
  gehören **nicht ins Git-Repository**, sondern als Anhang an die GitHub-Veröffentlichung
  (je Plattform `win_amd64` und `macos_arm64` zwei Dateien, siehe unten) mit Prüfsumme.
- Der Server-Teil des Plugins richtet beim Start ein, wenn die Umgebung fehlt oder älter ist:
  Paket der eigenen Plattform holen, Prüfsumme prüfen, Umgebung anlegen, installieren,
  Versionsdatei schreiben. Das läuft im Hintergrund und hält den Start nicht auf; bis es fertig
  ist, sagt der Skill „wird eingerichtet“.
- **Von Hand** (entschieden: beide Wege): Dieselben Pakete stehen auf GitHub zum Herunterladen.
  `office/install.sh` und `install.ps1` richten die Umgebung aus einem heruntergeladenen Paket
  ein, ohne dass das Plugin etwas holt. Was schon eingerichtet ist, holt das Plugin nicht noch
  einmal.

**Eigene Version der Pakete** (entschieden): Die Pakete haben eine Versionsnummer, die von der
des Plugins unabhängig ist (`office/VERSION`, Tag `office-v1.0.0`, wie `wiki-v…` beim
Wiki-Plugin). Ein neues Plugin holt und kopiert also nichts, solange sich an Python und
Bibliotheken nichts geändert hat.

- Das Plugin nennt die Paketversion, die es braucht (eine Zeile im Plugin). Beim Start
  vergleicht es sie mit der Versionsdatei der Umgebung; nur bei Abweichung wird geholt und
  eingerichtet.
- Die Paketversion steigt nur, wenn sich `requirements.lock` oder das mitgelieferte Python
  ändert. Skill und Hilfsskript sind klein, gehören zum Plugin und kommen mit dessen Version.
- **Zwei Teile mit je eigener Version** (entschieden): **Python** (ändert sich selten;
  `office-python-<Version>-<Plattform>.zip`) und **Bibliotheken**
  (`office-libs-<Version>-<Plattform>.zip`). Das Plugin nennt beide Versionen und vergleicht
  jede für sich; ändert sich nur eine Bibliothek, wird nur der zweite Teil geholt. Ein neues
  Python verlangt immer auch neue Bibliotheken (die Räder gehören zur Python-Version).
- Eine neuere eingerichtete Version bleibt stehen, wenn ein älteres Plugin startet (wie beim
  Skill des Wiki-Plugins).

**Python bringt das Plugin mit** (entschieden): Jedes Paket enthält ein eigenständiges
Python (Vorschlag: die Fassungen von `python-build-standalone`, Version 3.12, für
`x86_64-pc-windows-msvc` und `aarch64-apple-darwin`) und die dazu passenden Räder. Auf dem
Rechner muss damit **nichts** vorinstalliert sein, auch kein `uv`, und die Räder passen sicher
zur Python-Version. Die Umgebung ist dieses Python mit den installierten Bibliotheken; das
System-Python wird weder gesucht noch verändert. Beim Bau zu prüfen: Lizenzhinweise des
mitgelieferten Pythons im Paket, und unter macOS, dass die aus dem Netz geholten Programme
nicht von der Quarantäne des Systems aufgehalten werden.

### 3. Der Skill `office-files`

Liegt im Plugin unter `skills/office-files/SKILL.md`, wird vom Server-Teil nach
`~/.config/opencode/skills/office-files` gebracht. Inhalt, knapp gehalten:

- **Wann:** Sobald eine `.pdf`, `.docx`, `.xlsx`, `.pptx`, `.doc`, `.xls`, `.ppt`, `.msg`,
  `.rtf`, `.odt` gelesen, erstellt oder geändert werden soll.
- **Was da ist:** der Interpreter der Umgebung (genauer Aufruf) und die Liste der Bibliotheken
  mit je einem Satz, wofür.
- **Lesen, Reihenfolge:**
  1. Liegt die Datei in einem aktiven Korpus oder Wiki: dessen Textfassung lesen (wie heute).
  2. Sonst in `.opencode/files` neben der Datei nachsehen. Gibt es eine gültige
     Markdown-Fassung: **diese mit `read` lesen**.
  3. Sonst umwandeln (Hilfsskript, unten), dann die Fassung mit `read` lesen.
  4. Nur für gezielte Fragen, die das Markdown nicht trägt (eine Zelle, eine Seite, Formeln,
     Formatierung, Kommentare, Metadaten): Python mit den Bibliotheken.
- **Schreiben und Ändern:** mit Python und den genannten Bibliotheken, am Original; danach
  ist die Markdown-Fassung veraltet und wird beim nächsten Lesen neu erzeugt.
- **Nicht tun:** nichts nachinstallieren, kein System-Python, große Inhalte nicht auf die Shell
  schreiben, sondern in die Fassung und mit `read` lesen.

### 4. Die Ablage `.opencode/files`

- **Ort und Name** (entschieden: dieselbe Benennung wie im Wiki):
  `<Verzeichnis der Datei>/.opencode/files/<Name ohne Endung>.<Prüfsumme>.md`, also
  `Angebote/.opencode/files/Angebot Huber.3fa91c2e.md`. Die Prüfsumme sind die ersten acht
  Stellen der SHA-256 des Originals, genau wie in `.wiki-cache/parsed`
  (`markitdown_convert.py`: `{stem}.{digest[:8]}.md`). Anhänge einer Outlook-Nachricht liegen
  wie dort im Ordner `<Name>.<Prüfsumme>` daneben.
- **Gültigkeit:** steckt damit im Namen. Ändert sich das Original, ändert sich seine Prüfsumme;
  die neue Fassung bekommt einen neuen Namen, die alte gilt als verwaist und wird beim
  Aufräumen entfernt. `bericht.pdf` und `bericht.docx` fallen nicht zusammen, weil ihre
  Prüfsummen verschieden sind. Damit ein unverändertes Original nicht jedes Mal ganz gelesen
  wird, merkt sich das Skript je Verzeichnis Größe und Änderungszeit zur Prüfsumme (eine kleine
  Datei `index.json` in `.opencode/files`, wie `imports/index.json` im Wiki).
- **Ein kleines Hilfsskript im Skill** (`scripts/doc2md.py`, mit der Umgebung ausgeführt):
  nimmt eine Datei, sieht in `.opencode/files` nach, wandelt bei Bedarf mit markitdown um,
  schreibt die Fassung und gibt **nur deren Pfad** aus. Damit ist „erst nachsehen“ ein einziger
  Aufruf und hängt nicht daran, dass das Modell die Prüfung jedes Mal richtig nachbaut. Das ist
  ein Programm samt Skill, kein Werkzeug des Plugins.
- **Nicht beschreibbar** (Freigabe nur lesend, CD, fremder Ordner): Ausweichort im
  Benutzerverzeichnis, `~/.cache/opencode4brain/files/<Kennung des Verzeichnisses>/`; das
  Skript nennt den Pfad, der Skill muss den Ort nicht kennen (entschieden).
- **Versionsverwaltung:** `.opencode/files` enthält den Klartext der Dokumente. Das Plugin trägt
  nichts in `.gitignore` ein; der Skill und das Hilfsskript **weisen darauf hin**, wenn das
  Verzeichnis in einem Git-Projekt liegt und nicht ausgenommen ist (entschieden).
- **Aufräumen** (entschieden): Fassungen, deren Original es nicht mehr gibt oder sich geändert
  hat (Prüfsumme im Namen passt zu keinem Original des Verzeichnisses), werden entfernt.
  Vorschlag für den Zeitpunkt: Jeder Aufruf des Hilfsskripts sieht das eine Verzeichnis
  `.opencode/files` durch, in dem er gerade arbeitet, und löscht dort die Fassungen ohne
  Original; ist das Verzeichnis danach leer, wird es mit entfernt. Kein eigener Lauf über die
  ganze Platte. Der Ausweichort im Benutzerverzeichnis wird genauso behandelt.
- **Korpus:** Liegt die Datei in einem Korpus, wird nichts in `.opencode/files` geschrieben.
  Woran das Skript das erkennt (aktiver Korpus des Projekts, Eintrag in `corpus/files.json`),
  ist beim Bau gegen `wiki.py` zu klären.

### 5. Wiki und Korpus: keine doppelten Markdown-Fassungen

Vorgabe des Auftraggebers (29.11.2026): **Es gibt je Original nur eine Markdown-Fassung.
Benutzt oder referenziert wird, was schon da ist.** Dafür brauchen das Wiki-Plugin und der
Korpus eine Erweiterung (`wiki/skills/llm-wiki/scripts/wiki.py`, `corpus.py`,
`markitdown_convert.py`):

- **Beim Import und beim Indexieren:** Liegt für ein Original schon eine gültige Fassung in
  `.opencode/files` (oder am Ausweichort), wird **nicht noch einmal umgewandelt** und nichts
  nach `.wiki-cache/parsed` kopiert. Der Eintrag des Wikis bzw. des Korpus (`corpus/files.json`,
  Feld für die Textfassung; `Text:` in Suche und Dateiliste) **verweist auf diese Fassung**.
- **Umgekehrt:** Liegt eine Datei schon in einem Korpus oder Wiki und hat dort eine Fassung,
  schreibt das Hilfsskript keine zweite nach `.opencode/files`, sondern gibt den Pfad der
  vorhandenen aus (oben, Abschnitt 4).
- **Eine Regel für die Gültigkeit:** Beide Seiten prüfen gleich (Prüfsumme des Originals im
  Namen der Fassung). Am einfachsten benutzen Wiki, Korpus und
  das Hilfsskript **dieselbe Funktion** zum Nachsehen und Umwandeln; sie liegt dann an einer
  Stelle und wird von beiden Plugins mitgeliefert oder vom einen beim anderen gesucht.
- **Veraltet:** Ist die referenzierte Fassung veraltet (Original geändert), wandelt um, wer es
  zuerst bemerkt, und zwar an dem Ort, an dem die Fassung liegt; der Verweis bleibt gültig.
- **Aufräumen:** Eine Fassung wird nur entfernt, wenn ihr Original fehlt. Ein Verweis aus einem
  Korpus auf eine so entfernte Fassung wird beim nächsten Indexieren ausgetragen, wie heute ein
  gelöschtes Original.
- **Vorab-Prüfung beim PII-Dienst:** Der Korpus meldet weiterhin an, was der Agent später
  liest – jetzt die referenzierte Fassung. Die Referenz (`ref`) nennt die Datei wie bisher.
- **Bestand:** Was schon in `.wiki-cache/parsed` liegt, bleibt und gilt als „schon da“; es wird
  nicht nach `.opencode/files` umgezogen.

Die Benennung ist an beiden Orten dieselbe (`<Name>.<Prüfsumme>.md`, Abschnitt 4); ein Verweis
ist damit überall gleich gebaut, und der Umwandler des Wikis (`markitdown_convert.py`, nimmt
schon `--cache-dir`) kann die gemeinsame Funktion sein.

### 6. PII

- Die Fassung wird mit `read` gelesen und damit **voll** geprüft; das ist der Hauptgrund für
  den Weg über die Datei statt über die Shell-Ausgabe.
- Die Fassung enthält **echte Werte** und liegt neben dem Original – wie das Original selbst.
  Sie verlässt den Rechner nicht.
- Gezieltes Auslesen über die Shell wird weiter nur mit Mustern geprüft; daran ändert dieses
  Vorhaben nichts (entschieden). Der Skill hält das Modell an, Ergebnisse, die Namen enthalten
  können, in eine Datei zu schreiben und mit `read` zu lesen.
- Schreiben: Platzhalter in Werkzeugargumenten werden vor der Ausführung zurückübersetzt
  (heute schon); ein Python-Skript des Modells schreibt also echte Werte in die Datei. Mit
  einem Test absichern.
- Vorab-Prüfung (`POST /v1/prepare`): optional kann das Hilfsskript die neue Fassung beim
  Dienst anmelden, damit das erste Lesen schnell ist – das braucht aber den Schlüssel des
  Nutzers im Skript; Vorschlag: zunächst nicht, erst messen.

## Schritte

1. **Fragen klären** – erledigt.
2. **Liste und Bau:** `office/requirements.lock`, Skript, das je Plattform das Räderpaket baut
   und die Prüfsummen schreibt; Größe messen.
3. **Einrichten:** Server-Teil legt die Umgebung an (Hintergrund, Versionsdatei, Fehler schlicht
   im Chat gemeldet, kein Abbruch des Starts); Installationsskripte für beide Plattformen.
4. **Skill und Hilfsskript:** `SKILL.md`, `doc2md.py` (nachsehen, umwandeln, Gültigkeit,
   Ausweichort, Korpus erkennen); Tests für das Skript mit kleinen Beispieldateien je Format.
5. **PII:** Test, dass eine umgewandelte Datei über `read` voll geprüft wird und dass
   geschriebene Dateien echte Werte enthalten.
6. **Erprobung am echten opencode** auf macOS arm64 und Windows x64: lesen (PDF, Word, Excel,
   PowerPoint, gescanntes PDF), gezielt auslesen, erstellen, ändern; `test/e2e.mjs` um einen
   Lauf erweitern.
7. **Wiki und Korpus erweitern** (Abschnitt 5): vorhandene Fassungen benutzen und referenzieren
   statt neu umzuwandeln; gemeinsame Funktion; Tests in `wiki/` (Import mit vorhandener
   Fassung, veraltete Fassung, entfernte Fassung); dabei die gemeinsame Python-Umgebung
   übernehmen. Eigene Version des Wiki-Plugins.
8. **Doku:** `README.md`, `docs/pii-schutz.md`, `docs/wiki.md`, `wiki/README.md`, Versionen,
   Veröffentlichung mit den Paketen.

## Später, nur bei Bedarf

**Lokale Verzeichnisse in einer Datenbank** (Auftraggeber, 29.11.2026): Sollte das Lesen der
Indexdateien spürbar langsam werden (`index.json` je Verzeichnis in `.opencode/files`,
`imports/index.json` und `corpus/files.json` im Wiki), kommen diese lokalen Verzeichnisse in
eine Datenbank auf dem Rechner (SQLite) und werden dort abgefragt, statt die Dateien zu lesen.
Nicht Teil dieses Vorhabens und nur, wenn es wirklich zu langsam ist. Vorher messen: wie lange
Nachsehen und Indexieren bei großen Ordnern dauern (Schritt 6). Beim Bau jetzt nur darauf
achten, dass das Lesen und Schreiben der Verzeichnisse an einer Stelle im Code liegt, damit
sich die Ablage später tauschen lässt.

## Entschieden (29.11.2026)

| Frage | Entscheidung |
|---|---|
| Python | das Plugin bringt ein eigenständiges Python mit; auf dem Rechner ist nichts vorausgesetzt |
| Wiki-Plugin | benutzt später dieselbe Umgebung statt `uv tool install markitdown` (eigener Schritt nach diesem Vorhaben; der Ort der Umgebung wird dafür jetzt schon so gewählt, dass beide ihn finden) |
| Aufräumen | Fassungen ohne Original werden entfernt |
| Wiki und Korpus | keine doppelten Fassungen: Import und Indexierung benutzen oder referenzieren die Fassung, die schon da ist (Abschnitt 5) |
| Benennung der Fassungen | in `.opencode/files` wie in `.wiki-cache/parsed`: `<Name>.<Prüfsumme>.md` |
| Version der Pakete | eigene Versionsnummern, unabhängig vom Plugin, getrennt für Python und Bibliotheken; geholt und eingerichtet wird nur der Teil, dessen Version sich ändert |
| Auslieferung | das Plugin holt das Paket seiner Plattform von GitHub; dieselben Pakete stehen dort auch zum Herunterladen für die Installation von Hand |
| Umfang der Bibliotheken | die Liste oben; ohne PyMuPDF, ohne Texterkennung für gescannte PDFs |
| Nicht beschreibbare Ordner | Ausweichort im Benutzerverzeichnis |
| `.gitignore` | nur hinweisen, nichts selbst eintragen |
| Shell-Ausgaben des Interpreters | bleiben bei der Prüfung mit Mustern |

## Noch offen

Keine Frage an den Auftraggeber. Beim Bau zu klären: Größe der Pakete, Zeitpunkt des
Aufräumens (Vorschlag oben), Erkennen des Korpus im Hilfsskript.

## Ergänzungen

### Umsetzung (29.11.2026): was beim Bau geklärt oder anders wurde

**Gemessen.** Pakete je Plattform: Python 24 MB (macOS arm64) bzw. 23 MB (Windows x64),
Bibliotheken 137 MB bzw. 117 MB. Eingerichtet belegt die Umgebung rund 600 MB. Einrichten aus
den Paketen dauert am Mac 23 Sekunden; ein Aufruf des Hilfsskripts für eine vorhandene Fassung
0,03 Sekunden.

**Anders als im Plan.**

- **Zwei Veröffentlichungen statt einer:** `office-python-v<Version>` und
  `office-libs-v<Version>`, weil die beiden Teile getrennte Versionen haben. Versionen und
  Prüfsummen stehen in `office/packages.json` (statt `office/VERSION`) und werden beim Bau ins
  Plugin übernommen; das Plugin prüft jedes geholte Paket dagegen.
- **Die Umgebung** ist das mitgelieferte Python (`python-env/python`) plus eine virtuelle
  Umgebung darin (`python-env/venv`) mit den Bibliotheken. So lassen sich die Bibliotheken
  allein ersetzen. Der Skill nennt den Interpreter der virtuellen Umgebung.
- **macOS ab 13:** `onnxruntime` (über markitdown) gibt es für ältere Systeme nicht.
- **Das Repository war beim Bau privat** (seit dem Abend des 29.11.2026 öffentlich: die Pakete
  kommen jetzt ohne Anmeldung, geprüft mit einem Lauf ganz ohne Zugangsdaten), eine Datei der
  Veröffentlichung war also nicht ohne Anmeldung abrufbar. Das Plugin versucht erst die offene Adresse, dann die GitHub-Schnittstelle mit dem
  Zugang des Nutzers (`GH_TOKEN`/`GITHUB_TOKEN`, sonst `git credential fill`, sonst
  `gh auth token`). Dazu neu: `"office": { "source": "<Ordner oder Adresse>" }` für eine
  Freigabe oder einen eigenen Server, und `"office": false`.
- **Formate:** markitdown liest weder `.doc` noch `.ppt` noch `.odt`, und `.rtf` nur als
  Rohtext. Das Hilfsskript liest `.rtf` mit `striprtf` (eine kleine Bibliothek mehr als im
  Plan), OpenDocument ohne Bibliothek, `.doc` nur am Mac über `textutil`; `.ppt` wird mit
  einer klaren Meldung abgelehnt. Eine Datei, deren Inhalt nicht zur Endung passt, wird nicht
  als Rohtext „umgewandelt“.
- **Gemeinsame Funktion:** Sie liegt an einer Stelle, in `doc2md.py` des Skills. Das Wiki sucht
  sie im Skill-Ordner (`lookup`, `in_store`, `cleanup`, und die Leser für RTF und
  OpenDocument); umgekehrt sucht `doc2md.py` die Skripte des Wikis, um zu erfahren, ob ein Wiki
  oder Korpus die Datei schon hält (alle Wikis der Listen, nicht nur der aktive Korpus). Der
  Outlook-Extraktor bleibt im Wiki und wird beim Bau in den Skill kopiert.
- **Aufräumen:** bei jedem Aufruf des Hilfsskripts, im Ordner der Datei, auch wenn der Aufruf
  scheitert oder eine Textdatei betrifft.
- **Hinweis für `.gitignore`:** Die vorgeschlagene Zeile ist `**/.opencode/files/`; ohne `**/`
  gälte sie nur im obersten Ordner des Projekts.
- **Fehler beim Einrichten:** stehen in `python-env/status.json`; der Skill lässt das Modell
  die Datei lesen und dem Nutzer sagen, was dort steht. Eine eigene Meldung des Plugins im
  Chat gibt es nicht.
- **Wiki:** benutzt die gemeinsame Umgebung schon jetzt, sobald sie da ist (markitdown,
  Outlook, Rendern für OCR), sonst weiter `uv`. Der Skill `llm-wiki` wurde dabei gekürzt
  (28 KB auf 12 KB) und nennt nur noch den einen Weg über `wiki.py ingest`.
- **Nebenbei behoben:** Der Outlook-Extraktor scheiterte an signierten Nachrichten.

**Geprüft.** `npm run check` (60 Tests), `npm run check-office` (echte Einrichtung aus den
Paketen, Teil-Update nur der Bibliotheken, `doc2md.py` mit Beispieldateien je Format),
`npm run check-e2e` Schritt 8 (echtes opencode: Fassung über `read` voll geprüft, geschriebene
Word-Datei mit echten Werten, Skill wird dem Modell angeboten), Tests des Wikis (30, davon
vier neu für „eine Fassung je Original“), dazu von Hand drei echte Outlook-Nachrichten.

**Offen.**

1. **Windows x64 ist gebaut, aber nicht erprobt** (kein Windows-Rechner in dieser Sitzung): das
   Einrichten durch das Plugin (`tar.exe` aus System32, Pfade unter `%APPDATA%`),
   `office-install.ps1`, und der Aufruf eines Interpreters mit Leerzeichen im Pfad aus der
   Shell von opencode. Schritt 6 des Plans ist damit nur für macOS erledigt.
2. **Veröffentlicht** am 29.11.2026: die Pakete als `office-python-v1.0.0` und
   `office-libs-v1.0.0` (je vier Dateien samt `SHA256SUMS` und Installationsskripten), die
   Plugins als `v0.8.0` und `wiki-v1.7.0`.
3. **Gescannte PDFs:** ohne Texterkennung, wie entschieden; das Hilfsskript meldet sie.
4. **Messen bei großen Ordnern** (Nachsehen, Aufräumen, Lesen der Wiki-Verzeichnisse je
   Aufruf), bevor über die Datenbank entschieden wird.

## Ergänzung 30.11.2026: gestaltete neue Dokumente (Skill `office-create`)

Stand: gebaut und geprüft, **nicht veröffentlicht** (Plugin 0.12.0, Bibliotheken 1.1.0 liegen
nur in `release/office`).

**Anlass.** Neue Word-, PowerPoint- und PDF-Dateien schrieb das Modell bisher frei mit
python-docx, python-pptx und reportlab. Das Ergebnis hatte kein Design, und kleine Modelle
scheiterten an den Schnittstellen der Bibliotheken.

**Lösung.** Das Modell schreibt **eine Markdown-Datei** mit wenigen Gestaltungsblöcken; ein
festes Programm (`skills/office-create/scripts/mkdoc.py`) macht daraus das Dokument. Kein
eigenes Werkzeug im Plugin, wie bisher: Programm plus Skill.

- **Blöcke:** `kpi`, `chart` (bar, hbar, line, donut), `cards`, `timeline`, `steps`, `callout`,
  `quote`, `banner`, `columns`; dazu Überschriften, Text, Listen, Bilder und Tabellen
  (Prozentspalten werden Balken, `[ok]`/`[warn]`/`[bad]` werden farbige Marken).
- **Ausgaben:** Word (echte Überschriften, Kopf- und Fußzeile, Titelseite), PowerPoint (jede
  `#`-Überschrift eine Folie, Blöcke ordnen sich selbst an, Diagramme sind echte
  Office-Diagramme), PDF über Typst.
- **Themes:** Farben, Schriften, Name und Logo aus `themes/*.json`; eigene in
  `~/.config/opencode/office-themes/`.
- **Rückmeldung:** Fehler und Warnungen nennen die Zeile der Markdown-Datei; bei einem Fehler
  wird nichts geschrieben.
- **Neu in den Bibliotheken (1.1.0):** `typst` und `resvg_py`, beide als fertige Räder für
  macOS arm64 und Windows x64. Mitgeliefert im Skill: 116 Symbole (Lucide, ISC) und die
  Schrift Inter (OFL), zusammen 2,4 MB.
- Der Skill `office-files` verweist für neue Word-, PowerPoint- und PDF-Dateien auf
  `office-create`; sein reportlab-Beispiel ist entfallen.

**Geprüft.** `npm run check` (70 Tests), `npm run check-office` (frische Umgebung aus den
Paketen 1.1.0, `test/test_mkdoc.py`), und vier Läufe mit dem kleinsten lokalen Modell
(canto-4) in echtem opencode: Bericht als PDF und Word sowie Präsentation, je zweimal, jedes
Mal ohne Fehler des Formats.

**Offen.**

1. Veröffentlichen: Pakete `office-libs-v1.1.0`, danach Plugin `v0.12.0`.
2. Word und PowerPoint wurden nur über LibreOffice als Bild geprüft, nicht in den Programmen
   von Microsoft. Windows ist ungeprüft.
3. Schrift für Word und PowerPoint: Calibri als Vorgabe; eine eigene Hausschrift muss auf den
   Geräten installiert sein.
4. Auf einem Rechner mit Claude-Code-Skills (`~/.claude/skills`) bietet opencode auch deren
   Skill `pptx` an; canto-4 nahm einmal diesen statt `office-create`.
   `OPENCODE_DISABLE_CLAUDE_CODE_SKILLS=1` schaltet das ab.
5. Inhaltliche Schwächen kleiner Modelle bleiben: erfundene Ergänzungen, dünn besetzte Folien.

### Nachtrag 0.12.1: ein Einrichten je Rechner, auch bei mehreren Projekten

Beim Ausrollen von 0.12.0 stand auf dem Mac kurz `"state":"failed"` in `status.json` (eine
`.part`-Datei fehlte beim Umbenennen), eine halbe Minute später `ready`.

**Ursache.** opencode lädt ein Plugin je Projekt, im selben Prozess. Jede Kopie startete das
Einrichten für sich; die Sperrdatei hielt sie nicht auseinander, weil eine Sperre mit der
eigenen Prozessnummer als verwaist galt. Alle Kopien luden dasselbe Paket in dieselbe
`.part`-Datei. Nachgestellt im Test: drei Aufrufe, drei Abrufe.

**Behoben.**

- Im Prozess teilen sich alle Kopien einen Lauf (Liste an `globalThis`, weil jede Kopie des
  Moduls eigene Variablen hat). Zwischen Prozessen gilt weiter die Sperrdatei.
- Ein Abruf schreibt in eine Datei mit eigenem Namen (Prozessnummer und Zufallsteil) und
  räumt sie bei einem Fehler weg. Ein Fehler des Schreibstroms ist jetzt eine Fehlermeldung
  des Einrichtens; vorher hatte er keinen Abnehmer und wäre ein unbehandelter Fehler von
  opencode selbst gewesen.
- `versions.json` und `"ready"` werden geschrieben, bevor aufgeräumt wird. Scheitert das
  Aufräumen (unter Windows hält etwa ein Virenscanner frische Dateien offen), gilt das
  Einrichten trotzdem als fertig und beginnt beim nächsten Start nicht von vorn.
- Löschen der alten Umgebung mit Wiederholungen (unter Windows ist `python.exe` kurz gesperrt).

**Unter Windows** (Protokoll eines Chats vom 30.11.2026) blieb die Umgebung kaputt zurück:
`venv` nur mit `Scripts`, ohne `pyvenv.cfg`, `status.json` mit „ensurepip … exit status 1“.
Zwei Läufe hatten im selben Ordner gebaut, einer löschte dem anderen die Umgebung weg. Das
Modell installierte daraufhin selbst alle Pakete ins Basis-Python. Dazu kommt: Auch ein kurzer
Befehl wie `opencode plugin list` lädt das Plugin, beginnt das Einrichten und ist eine Sekunde
später beendet.

- Die neue Umgebung entsteht jetzt **neben** der benutzten (`venv.new.<Prozess>`), wird
  geprüft und erst fertig an ihre Stelle gesetzt; startet sie dort nicht, kommt die alte
  zurück. Ein Lauf, der mittendrin endet, lässt die funktionierende Umgebung stehen; seine
  Reste räumt der nächste Lauf weg.
- Beide Skills sagen jetzt: Startet der Interpreter nicht, `status.json` lesen, dem Nutzer
  sagen, was dort steht, und aufhören – nichts reparieren, nichts installieren.

**Nebenbei (PDF).** Karten einer Reihe sind gleich hoch; eine Spalte mit Zeiträumen
(„2007 – 2010“) gilt als Text, nicht als Zahl.

**Für den Betrieb.** `opencode plugin list` zeigt nach einem Neustart oder Versionswechsel
erst „No plugins found“, bis die Plugins geholt und geladen sind (am Mac etwa 20 Sekunden,
unter Windows am 30.11.2026 mehrere Minuten). Das ist kein Fehler; in dieser Zeit läuft
opencode aber **ohne PII-Schutz**.

