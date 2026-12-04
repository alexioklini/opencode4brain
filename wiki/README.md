# opencode-wiki

Markdown-Wissensbasis für opencode: Import von PDF, Office und Outlook-`.msg` über
markitdown, der Befehl `/wiki` und ein Side-Panel in der Desktop-App. Dazu der
**Projektkorpus**: die Dateien eines Ordners, umgewandelt und gelistet, ohne dass ein Modell
Seiten schreibt. Eigenständiges
Plugin; es braucht opencode4brain nicht und den LLM-Router nur für OCR.

Wie alles zusammenhängt – Wiki und Korpus, Aufnehmen, Suche, Rechte, Vorab-Prüfung beim
PII-Dienst – steht in [`docs/wiki.md`](../docs/wiki.md); hier stehen Installation und Bedienung.

Voraussetzungen: opencode ≥ 2.4.1, Python 3.10+, `uv` (für markitdown und OCR). Der
LLM-Router ist nur nötig, wenn OCR eingeschaltet ist.

## Installation

**A: aus Git**

```sh
opencode plugin add "git+https://github.com/alexioklini/opencode4brain.git#wiki-v1.8.0::path:wiki"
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
# persönliches Wiki anlegen (~/wiki); am Mac python3, unter Windows python oder py -3
python3 ~/.config/opencode/skills/llm-wiki/scripts/wiki.py init --global

# Quelle aufnehmen (in-place, nichts wird kopiert)
python3 ~/.config/opencode/skills/llm-wiki/scripts/wiki.py ingest "/pfad/zum/ordner" --wiki global -v
```

Im Chat: `/wiki`, `/wiki use <name>`, `/wiki list`, `/wiki search <begriff>`,
`/wiki mode <name> always|on-demand|active`, `/wiki rename <alt> <neu>`, `/wiki lint`,
`/wiki sync [name]`, `/wiki files [name]`.

## Projektkorpus

Ein Korpus ist die zweite Art von Projekt neben dem Wiki. Er nimmt die Dateien eines Ordners
auf, wandelt sie in Text um und listet sie. Es werden keine Seiten geschrieben und kein
Modell gefragt; das Aufnehmen kostet nur die Umwandlung.

```sh
wiki.py init --corpus --name projekt-x        # legt ./.wiki im aktuellen Ordner an
wiki.py import /pfad/zum/ordner --wiki projekt-x
wiki.py sync --wiki projekt-x                 # Ordner erneut ansehen
wiki.py search "angebot 2025"                 # Dateien mit dem Pfad, den der Agent liest
wiki.py files --wiki projekt-x                # alle Dateien; --unreadable: die ohne Text
```

Im Chat genügt „lege einen Korpus für diesen Ordner an“; der Skill führt die Befehle aus.
In der Desktop-App geht es auch ohne Chat: im Side-Panel **Korpus …** (siehe „Side-Panel“).

- **Was ein Korpus ist:** ein Ordner mit `index.md`, `log.md` und der Markierung
  `corpus.json` (darin die aufgenommenen Ordner). Listen, Suchmodi und Rechte gelten wie
  beim Wiki; `wiki.py list` zeigt in der Spalte `kind`, was ein Korpus ist, und unter
  `pages` die Zahl seiner Dateien. `index.md` und `log.md` schreibt das Skript selbst.
- **Ein Ordner je Projekt.** Ohne Pfad legt `init --corpus` den Korpus als `.wiki` im
  aktuellen Ordner an; ein Import dieses Ordners lässt ihn aus.
- **Suche:** `search` sieht bei einem Korpus auf Dateiname, Ordner, Titel und Überschriften,
  **nicht auf den Inhalt**, und liefert eine Dateiliste ohne Textauszüge: je Treffer Name,
  `Text:` (die Textfassung, die der Agent mit `read` liest), `Original:`, Ordner, Größe und
  Datum. In einer Suche über mehrere Projekte stehen Wiki-Seiten und Korpus-Dateien
  untereinander. `grep` durchsucht wie bisher die Texte selbst. Gedacht ist die Namenssuche
  für Ordner bis zu einigen Hundert Dateien; `index.md` listet höchstens 2 000.
- **Abgleich:** `sync` wandelt neue und geänderte Dateien um, streicht entfernte und
  schreibt die Liste neu. Eine Datei, deren Größe und Änderungszeit gleich geblieben sind,
  wird nicht noch einmal gelesen. Ein Ordner, der gerade nicht erreichbar ist (Freigabe
  offline), behält seine Dateien in der Liste. Der Skill ruft `sync` zu Beginn der Arbeit mit
  einem Korpus auf; es gibt keinen Hintergrunddienst. `sync --drop <ordner>` nimmt einen
  Ordner wieder heraus.
- **Zentrale Korpora auf einer Freigabe:** `sync` und `import` führt nur aus, wer
  Schreibrecht auf den Korpus hat. Alle anderen lesen die Liste, die dabei entstand; `sync`
  meldet ihnen das und endet ohne Fehler. Die Textfassungen stehen in der Liste relativ zum
  Korpus, gelten also für jeden, gleich unter welchem Laufwerk er die Freigabe sieht; die
  Originale stehen so darin, wie sie beim Aufnehmen angegeben wurden (UNC-Pfade verwenden).
- **Scans:** Der Korpus übernimmt die Einstellung `ocr` (siehe unten) und schaltet OCR nicht
  von sich aus ein. Mit `reject` steht ein gescanntes PDF unter `files --unreadable`; nach
  dem Umstellen auf `router` nimmt der nächste `sync` es auf.

Auch ein Wiki nennt jetzt die Textfassung: `search` und `grep` geben neben `Original:` den
Pfad `Text:` aus, und `relink` schreibt ihn in die Quellenseiten. `read` liefert für ein PDF
oder eine Office-Datei keinen Text; gelesen wird deshalb immer die Textfassung.

### Vorab-Prüfung beim PII-Dienst

Ist der PII-Dienst von opencode4brain eingerichtet (`~/.config/opencode/piivault.url` und
`piivault.key`, oder `PII_VAULT_URL` und `PII_VAULT_KEY`), melden `import` und `sync` dort
die Texte an, die ein Agent später liest: die Textfassungen der aufgenommenen Dateien, beim
Wiki zusätzlich die Seiten. Der Dienst sucht sie im Hintergrund durch; das Lesen im Chat
kostet dann keine Erkennung mehr.

- Geschickt wird nur, was neu ist oder sich geändert hat; was es hier nicht mehr gibt, wird
  freigegeben. Der Dienst behält die Funde, solange die Datei im Wiki oder Korpus liegt.
- Angemeldet wird unter `wiki:<Kennung>/file/<Pfad des Originals>` und
  `wiki:<Kennung>/page/<Seite>`; die Kennung ist eine Zufallszahl je Wiki oder Korpus in
  `.wiki-cache/pii/state.json`.
- Der Dienst ist nie Voraussetzung: Ohne Einrichtung oder ohne Verbindung steht das in der
  Zeile `pii:` und alles andere läuft unverändert. `--no-pii` lässt die Anmeldung aus.
- `wiki.py unregister <name>` gibt alles frei, was das Wiki oder der Korpus angemeldet hat
  (`--keep-pii`, wenn andere es weiter nutzen); `wiki.py sync --release` tut nur das.
- An den Dienst gehen nur Texte von Dateien, die der Benutzer selbst in ein Wiki oder einen
  Korpus aufgenommen hat.

## Mehrere Wikis: global, Team, privat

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
  "default": "handbuch",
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
| `always` | bei jeder Suche dabei | globale und Team-Listen |
| `on-demand` | nur auf Wunsch (`--on-demand`, `--with <name>`) | – |
| `active` | nur, solange es das aktive Wiki ist | private Wikis |

- **Suche:** `/wiki search <begriff>` durchsucht das aktive Wiki und alle `always`-Wikis.
  Mit `--on-demand` kommen die `on-demand`-Wikis dazu, mit `--with <name>` einzelne,
  `--all` nimmt alle lesbaren, `--only-active` nur das aktive. Treffer tragen den
  Wiki-Namen in eckigen Klammern.
- **Zentral gepflegt, lokal schreibgeschützt:** Einträge aus globalen und Team-Listen kann
  der Benutzer nicht ändern, abmelden oder überschreiben. Welchem Team jemand angehört,
  bestimmt, welche Team-Listen in seiner zentralen Datei stehen.
- **Privat:** `wiki.py init --name …`, `register`, `use` und `config` schreiben nur in die
  private Liste; dort stehen auch `active`, `default` und persönliche Rechte. Ob ein
  eigenes Wiki immer mitsucht, stellt der Benutzer selbst ein:
  im Chat `/wiki mode notizen always` (zurück: `/wiki mode notizen active`), am Skript
  `wiki.py config --wiki notizen --search always`.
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

`/wiki`, `/wiki list` und das Side-Panel zeigen je Wiki Herkunft, Suchmodus und ob eine
normale Suche es erfasst; `wiki.py list` zusätzlich die Rechte und die Art (Wiki oder Korpus).

## Wiki umbenennen

```sh
wiki.py rename notizen merkzettel          # im Chat: /wiki rename notizen merkzettel
```

benennt den Listeneintrag um und führt `default` und `active` mit. Der Ordner wird mit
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
  die das Wiki beim alten Namen oder Pfad nennen, und ein per `/wiki use` gewähltes
  zentrales Wiki bei anderen Benutzern. Für die Projekt-Konfiguration im aktuellen Ordner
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

Das Panel zeigt neben Kennzahlen und Quellen alle Wikis mit Herkunft (global, Team,
privat), Suchmodus und einem Punkt für „bei einer normalen Suche dabei“; unten steht die
OCR-Einstellung. Es liest `<wiki>/.wiki-cache/dashboard.json`, erzeugt durch `/wiki` oder
`wiki.py dashboard`. Standard ist `~/wiki`; ein anderer Pfad über die Plugin-Option
`wiki` in `opencode.json`:

```jsonc
{
  "plugins": [
    { "package": "git+https://github.com/alexioklini/opencode4brain.git#wiki-v1.8.0::path:wiki",
      "options": { "wiki": "D:/kunden/a/wiki" } }
  ]
}
```

**Korpus anlegen (ab 1.6.0).** Der Knopf **Korpus …** im Kopf des Panels öffnet ein kleines
Formular: Ordner (vorbelegt mit dem Ordner des offenen Chats; **Wählen…** öffnet den
Ordner-Dialog des Systems, wo die App ihn anbietet), Name (aus dem Ordnernamen vorgeschlagen)
und **Anlegen**. Das Panel legt den Korpus als `<Ordner>/.wiki` an, trägt ihn unter dem Namen in
die private Liste ein und nimmt den Ordner auf – dasselbe wie `wiki.py init --corpus` und
`wiki.py import`. Darunter steht danach, wie viele Dateien gelistet sind und wie viele keinen
Text ergaben. Aktiv wird der Korpus dadurch nicht; das geschieht im Chat mit `/wiki use <name>`.
Ein Name, der schon einem anderen Projekt gehört, wird abgelehnt. In der Liste der Wikis trägt
ein Korpus das Schild „Korpus“.

**In der Brain-Agent-App.** Wer die App von opencode4brain hat, verwaltet Wikis und Korpora
dort unter **Wissen**: anlegen, Ordner hinzufügen und herausnehmen, regelmäßig abgleichen,
Dateien ohne Text mit Grund, Probesuche, Suchmodus, Rechte. Die App ruft dafür `wiki.py` auf;
neu sind dafür die Befehle `sources` (Ordner eines Korpus) und `pending` (Quellen eines Wikis
ohne Seite) sowie das Feld `reason` in `files --unreadable --json`. Siehe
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
