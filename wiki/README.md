# opencode-wiki

Wissenssammlungen für opencode: Ordner und Dateien werden durchsuchbar (PDF, Office,
Outlook-`.msg`, Text, Code über markitdown), Zusammenfassungsseiten schreibt das Modell nur für
gewählte Dateiarten oder Dateien. Dazu das Wissen je Chat, der Befehl `/wiki` und ein
Side-Panel in der Desktop-App. Eigenständiges Plugin; es braucht opencode4brain nicht und den
LLM-Router nur für OCR.

Wie alles zusammenhängt – Sammlung, Quellen, Zusammenfassungen, Wissen je Chat, Suche, Rechte,
Vorab-Prüfung beim PII-Dienst – steht in [`docs/wiki.md`](../docs/wiki.md); hier stehen
Installation und Bedienung.

Voraussetzungen: opencode ≥ 2.4.1, Python 3.10+, `uv` (für markitdown und OCR). Der
LLM-Router ist nur nötig, wenn OCR eingeschaltet ist.

## Installation

**A: aus Git**

```sh
opencode plugin add "git+https://github.com/alexioklini/opencode4brain.git#wiki-v2.0.1::path:wiki"
uv tool install "markitdown[all]" --with "lxml<6"
```

`lxml<6` ist nötig, weil markitdown mit lxml 6 DOCX-Dateien nicht mehr sauber liest.

**Mit `opencode4brain` ab 0.8.0 entfällt die zweite Zeile:** Dessen Python-Umgebung
(`~/.config/opencode/python-env`) enthält markitdown, `extract-msg` und alles für die
Texterkennung; das Wiki benutzt sie, sobald sie eingerichtet ist (ab 1.7.0), und braucht dann
weder `uv` noch ein eigenes markitdown. Außerdem gibt es je Original nur noch eine
Markdown-Fassung: Hat der Skill `office-files` eine Datei schon nach `.opencode/files` neben
ihr umgewandelt, verweist der Import darauf, statt neu umzuwandeln – und umgekehrt
([`docs/wiki.md`](../docs/wiki.md), Abschnitt 4.4).

**B: Release-Zip**

`opencode-wiki-<version>.zip` aus den
[Releases](https://github.com/alexioklini/opencode4brain/releases) entpacken und im
Ordner `install.sh` (macOS/Linux) oder `install.ps1` (Windows) ausführen. Das Skript
installiert markitdown und kopiert das Plugin nach

| System | Ziel |
|---|---|
| macOS / Linux | `~/.config/opencode/plugins/opencode-wiki/` |
| Windows | `%USERPROFILE%\.config\opencode\plugins\opencode-wiki\` |

opencode lädt einen Ordner dort von selbst. `opencode plugin add` nimmt keinen lokalen
Pfad an.

**Danach:** `opencode service restart` (Desktop-App: Fenster neu laden), im rechten
Bereich **+ → Wiki**.

Nur einen der beiden Wege verwenden. Liegt neben einer Git-Installation noch ein Ordner
`plugins/opencode-wiki`, listet opencode das Plugin doppelt und führt den Ordner aus. Ab
1.1.0 räumt das Plugin das beim nächsten Start selbst auf: Steht in `opencode.json` eine
Paket-Installation, verschiebt es den Ordner nach
`~/.config/opencode/opencode-wiki.local-copy-<Zeit>`. Einen Ordner aus dem alten
1.0.0-Zip vorher von Hand löschen; unter Windows auch dann, wenn das Verschieben an
geöffneten Dateien scheitert.

## Skill und Befehl

Beim Start kopiert das Plugin den Skill `llm-wiki` nach `~/.config/opencode/skills/` und
schreibt `~/.config/opencode/commands/wiki.md`. In `skills/llm-wiki/.opencode-wiki-version`
steht die Version, aus der beides stammt:

- fehlt etwas oder ist die Version älter als das Plugin, wird neu geschrieben
  (eigene Änderungen an diesen Dateien gehen dabei verloren);
- ist sie gleich oder neuer, bleibt alles, wie es ist.

Den Python-Aufruf ermittelt das Plugin dabei selbst (`python3`, `python` oder `py -3`,
je nachdem, was auf dem Rechner Python 3.10+ startet) und trägt ihn in `wiki.md` und in
die Beispiele des Skills ein. Kam Python erst später dazu: Versionsdatei löschen und
opencode neu starten.

## Erste Schritte

```sh
W=~/.config/opencode/skills/llm-wiki/scripts/wiki.py   # am Mac python3, unter Windows python oder py -3
python3 $W init --name "Projekt Kreditprozess"          # Speicherort ~/Wissen/Projekt Kreditprozess
python3 $W source add "/pfad/zum/ordner" --wiki "Projekt Kreditprozess" -v
python3 $W search "angebot 2025"
```

Im Chat genügt „mach diesen Ordner durchsuchbar“; der Skill führt die Befehle aus. Befehl
`/wiki` (Liste), `/wiki status [name]`, `/wiki search <begriff>`,
`/wiki mode <name> always|on-demand`, `/wiki rename <alt> <neu>`, `/wiki sync [name]`,
`/wiki files [name]`, `/wiki pending [name]`, `/wiki sources [name]`, `/wiki lint [name]`.

## Sammlungen (ab 2.0.0)

Es gibt nur noch eine Art. Was früher „Korpus“ (Ordner durchsuchbar) und „Wiki“
(Wissenssammlung mit Seiten) hieß, ist dasselbe: **Dateien immer, Seiten auf Wunsch.**

- **Speicherort und Quellen getrennt.** Eine Sammlung hat einen Speicherort (Vorgabe
  `~/Wissen/<Name>`) mit `collection.json`, `files.md` (Dateiliste), `index.md` (Seiten),
  `log.md`, den Seitenordnern und `.wiki-cache/`. Dazu beliebig viele Quellen (Ordner oder
  Dateien), die nur am Ort gelesen werden; kopiert wird nichts mehr (`--copy` und `raw/`
  entfallen, ein altes `raw/` wird weiter gelesen). `init` legt nur in einem leeren Ordner an
  und überschreibt kein `index.md`/`log.md`, das es nicht selbst schrieb; der Speicherort ist
  nie selbst eine Quelle, liegt er in einer, bleibt er bei deren Aufnahme außen vor.
- **Filter je Quelle:** `--no-recursive` (ohne Unterordner), `--exclude DIR` (ganze Ordner
  auslassen), `--types only|except --kinds pdf,word` (Dateiarten), `--max-size MB`.
  `source set` ändert die Filter und gleicht ab, `source remove` nimmt eine Quelle samt
  ihren Dateien heraus, `sources` zeigt Quellen, Filter, Zahlen und Erreichbarkeit.
  Dateiarten: `pdf`, `word`, `excel`, `ppt`, `mail`, `text`, `image`, `code`.
- **Abgleich:** `sync` liest alle Quellen erneut: neue und geänderte Dateien werden
  umgewandelt, entfernte oder nicht mehr erfasste gestrichen. Eine Datei mit gleicher Größe
  und Änderungszeit wird nicht noch einmal gelesen; eine Quelle, die gerade nicht erreichbar
  ist, behält ihre Dateien. Nur wer Schreibrecht hat, gleicht ab; alle anderen lesen, was
  dabei entstand.
- **Zusammenfassungen nur auf Wunsch:** `summaries --kinds pdf,word` bzw. `--pick <datei>`
  legt fest, was eine Seite bekommen soll. Jede Datei hat einen Status: `ok` (Seite aktuell),
  `old` (Datei nach der Seite geändert), `miss` (soll eine Seite bekommen, hat keine), `none`
  (nicht vorgesehen). `files --status …` und `pending` (old + miss) zeigen ihn, `summary
  --file <original>` die Seite einer Datei. Geschrieben wird nie automatisch, sondern im Chat.
- **Suche:** `search` liefert Dateien (gefunden über Name, Ordner, Titel und Überschriften,
  nicht den Inhalt) und Seiten (über den Inhalt) zusammen; eine Datei mit Seite erscheint
  über ihre Seite. `grep` durchsucht die Texte selbst. `read` liefert für PDF und Office
  nichts; gelesen wird immer die Textfassung (`Text:`).
- **Zentrale Sammlungen auf einer Freigabe:** Die Textfassungen stehen in der Liste relativ
  zum Speicherort, gelten also für jeden, gleich unter welchem Laufwerk er die Freigabe sieht;
  die Originale stehen so darin, wie sie angegeben wurden (UNC-Pfade verwenden).
- **Namen** dürfen Buchstaben (auch ä ö ü ß), Ziffern, Leerzeichen, `.`, `_` und `-` enthalten.
- **Übernahme:** `wiki.py migrate` (beim ersten Start von 2.0.0 automatisch, wiederholbar)
  gibt jeder Sammlung `collection.json`. Nur der erzeugte Ordner `<Quelle>/.wiki` eines
  früheren Korpus zieht nach `~/Wissen/<Name>` um – wenn er unter dem Home-Ordner liegt und nur
  enthält, was `init --corpus` anlegte; jeder andere Korpus (der Projektordner selbst, eine
  Freigabe, ein `.wiki` mit eigenen Dateien) wird an Ort und Stelle umgestellt, Originale
  werden nie bewegt. Ein früheres Wiki bekommt seine Quellen aus den Import-Manifesten zurück;
  die aufgenommenen Dateien ohne Seite werden als „zusammenzufassen“ vorgemerkt.

## Wissen je Chat

Jede Sammlung ist entweder **immer dabei** (`always`, Vorgabe für neue und zentrale) oder
**auf Anfrage** (`on-demand`; das frühere `active` gilt als `on-demand`). Ein neuer Chat
beginnt mit allen „immer dabei“ und den „auf Anfrage“-Sammlungen, deren Speicherort im
Arbeitsverzeichnis des Chats liegt (nicht, wenn das der Home-Ordner ist). Der Benutzer kann das je Chat ändern; die Wahl steht in
`~/.config/opencode/llm-wiki-chats/<Sitzung>.json` (nach 90 Tagen aufgeräumt).

```sh
wiki.py chat --session ID --dir D --json                 # Wissen dieses Chats
wiki.py chat --session ID --set "Projekt X" --on|--off   # an- oder abwählen
wiki.py chat --session ID --reset                        # zurück zur Vorbelegung
```

Das Plugin setzt für jeden Shell-Befehl des Agenten `LLM_WIKI_SESSION` und `LLM_WIKI_DIR`
(Hooks `tool` `execute.before` und `shell` `create.before`) und nennt dem Modell die
Sammlungen des Chats in einem Satz. Seit 2.0.1 ist der Satz ein Eintrag `wissen` in den
Anweisungen der Sitzung (Abgleich im Hook `session` `prompt`, geschrieben nur bei einer
Änderung): Wer die Wahl im laufenden Chat ändert, bekommt eine angehängte Mitteilung, der Anfang
des Chats bleibt unverändert und im Cache des Modells. Probe dazu: `wiki/test/cache_probe.py`,
Einzelheiten in `docs/wiki.md`, Abschnitt 7. `search` und `grep` ohne `--wiki`,
`--with` oder `--all` durchsuchen genau diese; Schreibbefehle ohne `--wiki` nehmen die eine
beschreibbare Sammlung des Chats und brechen bei mehreren mit Exit 2 und den Namen ab. Fehlt
`LLM_WIKI_SESSION`, gilt `OPENCODE_SESSION_ID`, das opencode jedem Shell-Befehl des Agenten
mitgibt (nicht aber der Befehlsvorlage `/wiki`: dort gilt die Vorbelegung des Ordners).
Fenster dafür gibt es im Terminal, in der Desktop-App und in Brain Agent (opencode4brain).

Ab 2.0.12 gibt es den Satz auch, wenn keine Sammlung an ist (aber welche aus sind): Wissen ist aus,
der Benutzer schaltet es in der Leiste über dem Chat ein, Antworten nur aus dem Chat und den Dateien
seines Ordners, nicht aus Ordnern darüber, anderswo auf der Platte oder im Web. In der Shell eines
Chats nennen `wiki.py list` und `wiki.py chat` den Ort einer ausgeschalteten Sammlung nicht mehr
(`path`, `root`, `sources` leer, keine Zeile `registry:`); das Plugin fragt ohne die Variablen des
Chats und bekommt alle Orte für seine Sperre.

### Vorab-Prüfung beim PII-Dienst

Ist der PII-Dienst von opencode4brain eingerichtet (`~/.config/opencode/piivault.url` und
`piivault.key`, oder `PII_VAULT_URL` und `PII_VAULT_KEY`), melden `import` und `sync` dort
die Texte an, die ein Agent später liest: die Textfassungen der aufgenommenen Dateien, beim
Sammlung auch die Seiten, `index.md` und `files.md`. Der Dienst sucht sie im Hintergrund durch; das Lesen im Chat
kostet dann keine Erkennung mehr.

- Geschickt wird nur, was neu ist oder sich geändert hat; was es hier nicht mehr gibt, wird
  freigegeben. Der Dienst behält die Funde, solange die Datei in der Sammlung liegt.
- Angemeldet wird unter `wiki:<Kennung>/file/<Pfad des Originals>` und
  `wiki:<Kennung>/page/<Seite>`; die Kennung ist eine Zufallszahl je Sammlung in
  `.wiki-cache/pii/state.json`.
- Der Dienst ist nie Voraussetzung: Ohne Einrichtung oder ohne Verbindung steht das in der
  Zeile `pii:` und alles andere läuft unverändert. `--no-pii` lässt die Anmeldung aus.
- `wiki.py unregister <name>` gibt alles frei, was die Sammlung angemeldet hat
  (`--keep-pii`, wenn andere es weiter nutzen); `wiki.py sync --release` tut nur das.
- An den Dienst gehen nur Texte von Dateien, die der Benutzer selbst in eine Sammlung
  aufgenommen hat.

## Mehrere Listen: global, Team, privat

Für einen Rollout an viele Arbeitsplätze verweist `~/.config/opencode/llm-wiki.json` nur
noch auf Listen. Die zentrale Datei und die globalen und Team-Listen pflegst und verteilst
du; die private Liste gehört dem Benutzer.

```json
{
  "sources": [
    { "file": "\\\\server\\share\\llm-wiki\\global.json", "scope": "global" },
    { "file": "\\\\server\\share\\llm-wiki\\team-vertrieb.json", "scope": "team" },
    { "file": "llm-wiki.private.json", "scope": "private" }
  ],
  "permissions": { "create": true }
}
```

Eine Liste (`global.json`, `team-vertrieb.json`, …):

```json
{
  "scope": "team",
  "wikis": {
    "vertrieb": { "path": "\\\\server\\wiki\\vertrieb" },
    "angebote": { "path": "\\\\server\\wiki\\angebote", "search": "on-demand",
                  "permissions": { "write": false } }
  }
}
```

| `search` | Bedeutung | Vorgabe für |
|---|---|---|
| `always` | in jedem Chat dabei | globale und Team-Listen, neu angelegte |
| `on-demand` | nur, wenn für den Chat gewählt (oder im Arbeitsverzeichnis gespeichert) | private ohne Angabe |

- **Suche:** ohne Schalter die Sammlungen des Chats; `--with <name>` nimmt einzelne dazu,
  `--on-demand` alle `on-demand`-Sammlungen, `--all` alle lesbaren, `--wiki <name>` nur eine.
  Treffer tragen den Namen der Sammlung in eckigen Klammern.
- **Zentral gepflegt, lokal schreibgeschützt:** Einträge aus globalen und Team-Listen kann
  der Benutzer nicht ändern, abmelden oder überschreiben. Welchem Team jemand angehört,
  bestimmt, welche Team-Listen in seiner zentralen Datei stehen.
- **Privat:** `wiki.py init --name …`, `register` und `config` schreiben nur in die
  private Liste; dort stehen auch persönliche Rechte. Ob eine eigene Sammlung immer dabei
  ist, stellt der Benutzer selbst ein: im Chat `/wiki mode notizen always` (zurück:
  `/wiki mode notizen on-demand`), am Skript `wiki.py config --wiki notizen --search always`.
  `active` und `default` aus früheren Versionen werden beim nächsten Schreiben entfernt.
- **Rollout:** Die zentrale Datei wird vom Skript nicht mehr beschrieben, sobald sie
  `sources` enthält, und kann jederzeit neu verteilt werden. Pfade dürfen `~`, `$HOME`
  oder `%USERPROFILE%` enthalten; ein relativer `file`-Pfad gilt ab dem Ordner der
  zentralen Datei. Ist eine Liste nicht erreichbar (Laptop ohne Netz), wird sie
  übersprungen und in `wiki.py list` als Warnung genannt.
- **Rechte:** `permissions` in der zentralen Datei gelten allgemein; ein `false` dort kann
  der Benutzer nicht einschalten. `permissions` an einem zentralen Eintrag gelten für
  dieses Wiki. Das bleibt eine Leitplanke, keine Zugriffskontrolle: Harte Grenzen setzt
  das Dateisystem (NTFS-Rechte auf dem Share).
- **Gleicher Name in zwei Listen:** global vor Team vor privat.
- Ohne `sources` bleibt alles wie bisher in der einen Datei.

`/wiki` und das Side-Panel zeigen je Sammlung Herkunft und Sichtbarkeit; `wiki.py list`
zusätzlich Rechte, Dateien, Seiten und die Zahlen je Status.

## Sammlung umbenennen

```sh
wiki.py rename notizen merkzettel          # im Chat: /wiki rename notizen merkzettel
```

benennt den Listeneintrag und die Wahl in gespeicherten Chats um. Der Ordner wird mit
umbenannt, wenn er wie das Wiki hieß (`…/notizen` → `…/merkzettel`); die Pfade im
Umwandlungs-Cache werden dabei angepasst.

- Heißt der Ordner anders, etwa `wiki` in einem Projekt oder `~/wiki`, bleibt er stehen.
  Mit `--folder <name>` wird er trotzdem umbenannt, mit `--keep-folder` nie.
- Der Ordner wird nur an Ort und Stelle umbenannt, nicht verschoben; existiert das Ziel
  schon, bricht der Befehl ab, ohne etwas zu ändern.
- Zentrale Einträge kann der Benutzer nicht umbenennen. Als Pfleger:
  `wiki.py rename vertrieb sales --list \\\\server\\share\\llm-wiki\\team-vertrieb.json`
  ändert Eintrag und Ordner in dieser Liste; die Benutzer bekommen den neuen Namen mit
  dem nächsten Ausrollen der Liste.
- Was der Befehl nicht findet: Projekt-Konfigurationen (`.opencode/llm-wiki.json` usw.),
  die die Sammlung beim alten Namen oder Pfad nennen, und Chats anderer Benutzer. Für die Projekt-Konfiguration im aktuellen Ordner
  gibt er einen Hinweis aus.
- Unter Windows scheitert das Umbenennen, solange ein Programm Dateien des Wikis geöffnet
  hat.

## Texterkennung (OCR)

Gescannte PDFs (ohne Textebene) und Bilddateien behandelt das Wiki nach einer zentralen
Einstellung in `llm-wiki.json`:

```json
{ "ocr": { "mode": "reject" } }
```

lehnt sie ab (Vorgabe, auch wenn `ocr` fehlt): Das PDF wird mit einem Hinweis
abgewiesen, Bilddateien werden beim Import übersprungen.

```json
{ "ocr": { "mode": "router", "model": "apple-vision-ocr" } }
```

schickt jede Seite als Bild an dieses Modell beim LLM-Router (`/v1/chat/completions`) und
speichert die Antwort als Markdown im Cache. Dann nimmt der Import auch `.png .jpg .jpeg
.tif .tiff .bmp .webp .gif` auf. Das Modell muss Bilder annehmen.

| Schlüssel | Vorgabe | Bedeutung |
|---|---|---|
| `mode` | `reject` | `reject` oder `router` |
| `model` | – | Modell-ID beim Router; Pflicht bei `router` |
| `base_url` | `{file:llmrouter.url}` | Adresse des Routers samt `/v1` |
| `api_key` | `{file:llmrouter.key}` | API-Key des Benutzers |
| `max_pages` | `50` | Dateien mit mehr Seiten werden abgelehnt, nicht gekürzt |
| `dpi` | `150` | Auflösung beim Rendern von PDF-Seiten |
| `prompt`, `timeout`, `max_tokens` | – | Anweisung an das Modell, Sekunden je Seite, Antwortlänge |

- Die Einstellung steht nur in der zentralen Datei, nie in einer privaten Liste; du rollst
  sie also mit aus. `{file:name}` liest eine Datei relativ zum Ordner der zentralen Datei
  (`~` erlaubt), `{env:NAME}` eine Umgebungsvariable. Den Schlüssel so einbinden, nicht
  in die verteilte Datei schreiben; die Vorgaben sind die Dateien, die auch opencode4brain
  verwendet.
- Das Rendern der Seiten läuft über `uv` (`pypdfium2`, `pillow`), ohne weitere Installation.
- Ob ein Scan das Haus verlässt, entscheidet das Modell: `apple-vision-ocr` läuft lokal
  über fm-agent, ein Cloud-Modell bekommt die Seite als Bild. Der PII-Schutz des Routers
  prüft Text, keine Bilder.
- Erkannter Text ist im Ergebnis als `kind: ocr` gekennzeichnet; der Skill weist den Agenten
  an, das in der Quellseite zu vermerken und Zahlen und Namen nachzuprüfen.
- `wiki.py list` zeigt in der Zeile `ocr:` die geltende Einstellung.

## Side-Panel

Das Panel zeigt eine Sammlung mit Kennzahlen (Seiten, Zusammenfassungen, Themen, Verweise,
Seiten ohne Verweis, Dateien) und ihren Zusammenfassungen, darunter alle Sammlungen mit Herkunft
(global, Team, privat), Sichtbarkeit und einem Punkt für „in jedem Chat dabei“. Beim Öffnen und
bei **Aktualisieren** ruft es `wiki.py dashboard --out <Temp-Ordner>` auf und zeigt, was gerade
gilt; in die Sammlung schreibt es dabei nichts. Gezeigt wird die erste erreichbare Sammlung der
Liste (`wiki.py list`), `LLM_WIKI` oder eine feste über die Plugin-Option `wiki` (Name oder Pfad)
in `opencode.json`:

```jsonc
{
  "plugins": [
    { "package": "git+https://github.com/alexioklini/opencode4brain.git#wiki-v2.0.1::path:wiki",
      "options": { "wiki": "Projekt Kreditprozess" } }
  ]
}
```

**Neue Sammlung.** Der Knopf **Neue Sammlung …** im Kopf des Panels öffnet ein kleines
Formular: Ordner (vorbelegt mit dem Ordner des offenen Chats; **Wählen…** öffnet den
Ordner-Dialog), Name (aus dem Ordnernamen vorgeschlagen) und **Anlegen**. Das Panel legt die
Sammlung in `~/Wissen/<Name>` an und nimmt den Ordner als Quelle auf – dasselbe wie
`wiki.py init --name` und `wiki.py source add`. Sie ist danach in jedem Chat dabei. Ein Name,
der schon einer anderen Sammlung gehört, wird abgelehnt („Den Namen gibt es schon.“); hat die
Sammlung den Ordner schon als Quelle, wird er dort abgeglichen, wo sie liegt. Fehler zeigt das
Panel nur als festen Satz (z. B. „Der Ordner ist nicht leer. Bitte einen leeren Ordner
wählen.“), nie den Text von `wiki.py`.

**In der Brain-Agent-App.** Wer die App von opencode4brain hat, verwaltet Wikis und Korpora
dort unter **Wissen**: anlegen, Quellen mit Filtern, abgleichen, Dateien mit
Zusammenfassungs-Status, Suchen, Sichtbarkeit, Rechte. Die App ruft dafür nur `wiki.py … --json`
auf (Schnittstelle in [`docs/plan-wissen-vereint.md`](../docs/plan-wissen-vereint.md)). Siehe
[`docs/setup.md`](../docs/setup.md), Abschnitt 15.

## Entwicklung

**Vor jedem Release** den Skill [`skills/llm-wiki/SKILL.md`](skills/llm-wiki/SKILL.md) kritisch
durchgehen: jeden genannten Befehl und Schalter gegen `wiki.py` abgleichen, Veraltetes
berichtigen und alles streichen, was das Modell nicht braucht. Der Text kostet bei jedem Laden
Token, die `description` in jedem Chat.

```sh
cd wiki
npm run check          # node --test (server.js) und Python-Tests (wiki.py)
npm install && npm run bundle   # nach Änderungen unter src/: baut gui-experimental.cjs
```

`server.js` ist bewusst reines JavaScript ohne Build, und `gui-experimental.cjs` ist
eingecheckt: So lädt das Paket aus Git, aus dem Zip und aus einem lokalen Ordner. Es
gibt kein `build`-Skript, weil opencode die Git-Vorbereitung, die es auslösen würde,
nicht ausführen kann. Das Release-Zip baut `node build.mjs --zip` im Repo-Stamm. Tags
des Wikis heißen `wiki-vX.Y.Z`, die von opencode4brain `vX.Y.Z`.
