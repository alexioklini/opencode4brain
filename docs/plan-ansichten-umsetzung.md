# Auftrag: Ansichten umsetzen (4.2–4.7) mit Unteragenten

**Abgeschlossen 06.12.2026:** alle Wellen umgesetzt und ausgerollt (brain-setup 0.16.0, Plugins `ansichten` 1.0.0,
`make-it-click` 1.0.0 und opencode4brain 0.19.0, Router 0.1.289). Handtest mit echtem opencode 2.4.4 und den Modellen
(eigene Umgebung): canto-4 und rhapsody-4.1 lieferten Vergleich, Fristenübersicht und Rückfrage-Formular als gültige
Ansichten; das Formular ging zurück (zweites Senden abgewiesen) und das Modell machte weiter. canto-4 nahm den Skill erst
mit dem Hinweis des Plugins in jedem Chat und prüft selten selbst – dafür die Reparatur in der App. Nicht von Hand
probiert: Windows, Druckdialog im echten Fenster, zentrale Auswertungen am echten Runner.

Stand 06.12.2026 · Grundlage: `docs/plan-ansichten.md` (Entscheidungen, Format, Schritte),
`ansichten-mockup.html` (Aussehen, Vorlage), `docs/plan-ansichten-4.0-ergebnis.md` (Modelltest).
Fertig sind 4.0 (Modelltest), 4.1 (`setup/board.go`, `board-schema`/`board-check`), 4.S und 4.Z.

Start in einer frischen Sitzung: „Setze `docs/plan-ansichten-umsetzung.md` Welle 1 um.“
Nach jeder Welle diesen Auftrag fortschreiben: Stand je Schritt, Abweichungen, offene Punkte.

## Stand

**Entscheidung 06.12.2026: Ansichten sind ein eigenes Plugin `ansichten/`** (`opencode-ansichten`,
eigene Version, Tags `ansichten-vX.Y.Z`, Manifest-Eintrag
`git+https://github.com/alexioklini/opencode4brain.git#ansichten-vX.Y.Z::path:ansichten`), nach dem
Muster von `wiki/`: `server.js` kopiert beim Start `skills/brain-ansichten/` (Skill, `scripts/`, `ui/`)
nach `<config>/skills/brain-ansichten`, eine neuere installierte Fassung bleibt. Ins Plugin kommt alles
außer der App-Anbindung; brain-setup bindet nur an (Menü, Läufe, Chat-Erkennung) und liest Renderer und
Prüfung aus dem installierten Skill.

Gewandert (Stand Plugin 1.0.0, **nicht released**):

| vorher | jetzt |
|---|---|
| `setup/ui/board.js`, `setup/ui/board.css` (4.2) | `ansichten/skills/brain-ansichten/ui/` |
| `setup/ui/board.test.mjs` | `ansichten/test/board.test.mjs` |
| `setup/testdata/board-preview.html` | `ansichten/dev/board-preview.html` (Hauptverzeichnis über HTTP ausliefern) |
| `setup/testdata/boards/` | `ansichten/test/boards/` |
| `setup/board.go` (Prüfung 4.1) | portiert nach `ansichten/skills/brain-ansichten/scripts/ansichten.py` (`schema`, `check`, `check --json`, `check-data`); gleiche Ergebnisse wie Go auf allen Fällen und im Vergleichstest mit Zufallsseiten; dazu `pii-placeholder` (Seite, Zeilen im Block, Datendatei; Fälle in `test/boards/pii.json`) |
| Skilltext 4.4a (`boardSkill` in `local_cli.go`, Branch nicht gemergt) | `ansichten/skills/brain-ansichten/SKILL.md`, Aufrufe über `ansichten.py` |

Mit 4.3 entfernt: `setup/board.go`, `setup/board_test.go`, `board-schema` und `board-check`. brain-setup
prüft nur noch über das Plugin (`setup/board_plugin.go`: `boardCheck` ruft `ansichten.py check|check-data
--json`; fehlt das Plugin: „Ansichten sind nicht installiert.“). Tests: `cd ansichten && npm run check`
(Node + Python) und `cd setup && go vet . && BRAIN_SETUP_NO_AGENT=1 go test .`. Die Pfade unten
(`setup/ui/board.js`, `testdata/boards`) sind die alten; es gilt die Tabelle.

**Stand 4.3 (06.12.2026, Unteragent, nicht released):** umgesetzt wie unten beschrieben, Einzelheiten in
`docs/setup.md` 14.4.

- Definition: `board`, `knowledge` (`only` fehlt = `true`), `fetch` (nur durchgereicht) in `specialAgent`;
  `checkDefinition` verlangt die Seite bei `board`, das Plugin prüft sie beim Freischalten (`checkAgent`).
- Lauf: Arbeitsordner `directory`, sonst `~/.brain-setup/auswertungen/<key>/arbeit`; Seite als `.brain-seite.json`
  daneben, der Auftrag nennt Ziel, Datensätze/Spalten und den Prüfbefehl; Ende: `check-data`, Stand in
  `~/.brain-setup/auswertungen/<key>/` (50), sonst `failed` mit Grund in Alltagssprache. Wissen per `wiki.py list`
  (vor der Sitzung) und `chat --reset/--set … --on/--off` (vor dem Auftrag).
- Fenster: `ui/boards.js` (Menüpunkt, Kacheln, Seite, Frühere Stände, Neu laden, Vorschau), `drawBoard` von
  `/board/board.js` (nur `board.js`/`board.css` aus `<config>/skills/brain-ansichten/ui/`); Editor in `local.js`
  (Ausgabe „Auswertung“ nur mit Plugin, Vorschau, Karte „Wissen“). CLI `agents local board-preview`.
- Tests: `setup/board_plugin_test.go` (gefälschtes `ansichten.py`, `wiki.py` und opencode: gültige/kaputte/fehlende
  Daten, Wissen-Reihenfolge, fehlende Sammlung, Route, Vorschau, Grenze 50); `ui_test.go` kennt `drawBoard` als extern.
- Bildschirmfotos (hell/dunkel) aus einem eigenen Basisordner mit dem echten Plugin; drei Handtests auf dem Mac
  mit echtem opencode stehen aus (Hauptsitzung).
- Offen: `knowledge` bei Team/Alle-Auswertungen gegen private Sammlungen prüfen (4.6); zentrale Auswertungen
  (Daten vom Runner) zeigt die App noch nicht.

**Stand 4.3a (06.12.2026, Unteragent, nicht released):** Einzelheiten in `docs/setup.md` 14.4 („Ohne Modell“).

- Neu `setup/board_fetch.go`: `agents board-refresh <id> [--execution x]` schreibt `fetch` als `holen.py`, führt es
  mit der Python der gemeinsamen Umgebung im Arbeitsordner aus (60 s, `BRAIN_DATEN` = Zwischendatei, dazu
  `BRAIN_ARBEIT`, `BRAIN_WIKI`, `BRAIN_WERTE`), prüft mit `boardCheck`, erst dann `daten.json` und Stand. Kein Chat;
  Lauf `holen-…` in `runs.json`. Zwei Fehlschläge in Folge (`holen.json`) + Auftrag → Lauf mit Modell. Marke
  `laeuft.json`; `resumeBoardFetches` beim Start von Update-Dienst und App startet ein abgebrochenes Programm
  einmal neu. `agents run|exec`, „Neu laden“ (`agents/run`) und `exec/run` nehmen bei `fetch` diesen Weg; Zeitpläne
  werden Befehls-Automationen mit `board-refresh` (Ereignis: Shell-Aktion über die Einrichtungssitzung,
  ungetestet gegen echtes opencode); `runCentral` ebenso.
- „Nur melden, wenn“ (`notify` an der Ausführung): `ansichten.py eval` (neu, mit Test) nach jedem neuen Stand, auch
  nach Läufen mit Modell (`finishBoardRunReport`); gemeldet in `gemeldet.json`, an Lauf (`reported`), Kachel
  (`GET boards` → `reported`), Symbol der Statusleiste (eigener Zustand `report`, Menüzeile „Gemeldet: …“); Öffnen
  (`GET board`) hebt die Meldung auf. Editor in `local.js`: Kennzahl (kpi-Bausteine), über/unter, Grenze.
- Auswertungen haben keinen `/befehl` mehr (`commandAgents`). Skill `brain-ansichten`: kurz, wann `fetch`.
- Tests: `setup/board_fetch_test.go` (gültig, kaputt, Zeitüberschreitung, Zwischendatei nie übernommen, zwei
  Fehlschläge → Rückfall, über/unter, Automation, kein Befehl, Wiederaufnahme, Fenster).
- **Fehlt in `ui/boards.js`** (nicht angefasst, paralleler Agent): ~~„gemeldet“ an der Kachel und auf der Seite
  anzeigen (`card.reported`, `res.reported`)~~ (erledigt mit 4.4b); „Ausführung anlegen“ auf der Seite der Auswertung (sonst nur über
  „Eigene Agenten“). „Neu laden“ (`boardReload`) klappt unverändert (Antwort: Lauf mit `session_id: ""`,
  `board: true`). In `ui/app.js` nichts nötig.

**Stand 4.5a (06.12.2026, Unteragent, nicht released):** Weg B umgesetzt, Einzelheiten in `docs/setup.md` 14.5.

- `setup/board_chat.go`: liest in `followEvents` (`pii_review.go`) zusätzlich `session.text.started|delta|ended` und
  `session.message.content.updated` (Namen und Felder aus opencode 2.4.4), erkennt vollständige Blöcke, prüft jede
  Fassung einmal über das Plugin (Hash), merkt gültig/ungültig je Chat+Nachricht+Blocknummer, meldet `chatboards`.
  Gefolgt wird den vier zuletzt gezeigten Chats; ein geöffneter Chat wird einmal über die Nachrichtenliste
  durchgesehen (auch nach Neuaufbau des Stroms). Grenze 200 KB je Block.
- API `GET chat/<id>/boards`, `POST chat/ask` (Nachfrage aus einer Zeile mit `ask`, `delivery: queue`),
  `POST chat/source` (Fundstelle). Geändert dafür: `app_server.go` (Feld, drei Routen), `pii_review.go` (Strom),
  `ui/index.html` (`chat-body` mit Leiste `#bchat`), `ui/app.js` (Ereignis, `showChat`, `drawChatBar`), `ui/app.css`.
- Fenster `setup/ui/boardchat.js` (in `ui_test.go`): Leiste rechts, neueste Ansicht, Auswahl bei mehreren, schließbar
  mit Knopf „Ansicht“ zum Zurückholen, ungültig „Kann nicht angezeigt werden“, ohne Plugin nichts; Abschlussknöpfe
  gesperrt (4.5b). `ui/board.js` blieb unberührt (liegt im Plugin).
- Abweichung: Fundstellen öffnen nur Dokumente (Liste von Endungen), alles andere zeigt den Ordner – der Pfad kommt
  vom Modell; die Seitenzahl geht nicht mit. Der vorhandene Weg `wissen/open` öffnete jede Datei und wurde darum nicht
  genommen.
- Tests: `setup/board_chat_test.go` (Blöcke beim Streamen, einmal prüfen, mehrere/ungültig/>200 KB, Hash, nicht
  gezeigter Chat, Durchsehen beim Öffnen, API mit gefälschtem Dienst, Ereignisstrom bis zum Fenster). Sichttest mit
  gefälschtem Dienst (Nachrichtenliste, Strom, Seite) und dem echten Plugin, hell/dunkel.
- Offen: Handtest mit echtem opencode (Ereignisnamen und `ordinal` sind aus dem Programm gelesen, nicht gegen einen
  laufenden Dienst probiert); ob die Ereignisse im Strom schon zurückübersetzte PII-Werte tragen.
  Nachtrag 4.5b: `session.text.*` mit `assistantMessageID`/`ordinal` und `session.execution.started|succeeded` an einem
  eigenen opencode 2.4.4 (`--standalone`-Konfiguration, Testmodell) bestätigt.

**Stand 4.5b/4.5c + Reparatur (06.12.2026, Unteragent, nicht released):** Einzelheiten in `docs/setup.md` 14.5.

- Reparatur in `setup/board_chat.go`: am Ende eines Zuges (`session.execution.*`) gehen die Probleme ungültiger,
  gestreamter Ansichten als synthetische Nachricht ohne Beschreibung an denselben Chat (in der Weboberfläche von
  opencode 2.4.4 unsichtbar, geprüft); Kette je Ursprungsantwort, 3 Runden, 10 je Chat und Stunde; „Wird korrigiert …“.
  Auch für Chats von Agentenläufen (`metadata.brainAgent`), entschieden: dort sieht niemand die kaputte Ansicht.
- Rückweg, Rechner, „Als Auswertung speichern“ in neu `setup/board_chat_form.go` (Routen `chat/form|submit|keep` in
  `app_server.go`, Feld `form`); Zeile für den Nutzer über `metadata.displayText` (opencode zeigt sie statt des
  Textes), Werte als JSON im selben Text – kein zweiter Textteil nötig. Gerätedatei
  `~/.brain-setup/ansichten-chat/<Chat>.json`. „Braucht dich“: eine Zeile in `chat.go` (`a.formsWaiting(items)`).
- Fenster: `setup/ui/boardchat.js` (Sperre nach dem Senden, „Wird gesendet …“ auch während der PII-Prüfung,
  „Gesendet“, Knopf „Als Auswertung speichern“), `setup/ui/app.css` (drei Zeilen der Leiste; die CSS-Sperre der
  Abschlussknöpfe aus 4.5a entfernt), `ui_test.go` (`MutationObserver`). Skill `ansichten/.../SKILL.md`: Formulare,
  Reparatur, „Als Auswertung speichern“ (51 Zeilen).
- Tests: `setup/board_chat_form_test.go` (Reparatur: 3 Runden und Schluss, gültige Korrektur beendet und ersetzt,
  nur gestreamte, Stundengrenze, höchstens 10 Probleme; Agentenlauf repariert und „braucht dich“; Rückweg über die API:
  Werte überstehen Neustart, Zeile und JSON, zweites Senden 409, gesperrt, nicht mehr wartend; „Als Auswertung
  speichern“ einmal; Lauf ohne laufende App wird durchgesehen; Formatierung). Sichttest mit gefälschtem Dienst.
- Offen: Plugin-Version von `ansichten` für den geänderten Skill erhöhen (Release); Reparaturzähler nur im Speicher
  (nach einem Neustart mitten in einer Kette beginnt sie neu, durch die Stundengrenze begrenzt); der Eintrag des
  Laufs im Verlauf bleibt nach dem Senden „Fertig“, nur der Chat läuft weiter; Handtest mit canto-4.

**Stand 4.3b, 4.4b, „gemeldet“, 4.5d (06.12.2026, Unteragent, nicht released):** Einzelheiten in `docs/setup.md`
14.4 („Läufe sind keine Chats“, „Im Chat ändern und nachfragen“) und 14.5 („Weg A“).

- 4.3b (`chat.go`, in `agents.go` nur die Marke beim Anlegen und das Archivieren am Ende von `watchRun`): Läufe von
  Auswertungen und von Agenten mit `schedule`/`event` tragen `metadata.view`, die Chatliste lässt sie weg, außer
  „braucht dich“ (`waiting`, der vorhandene Mechanismus – ein wartendes Formular zählt, sobald es dort als
  `waiting` erscheint) oder `metadata.kept` (über „Im Chat nachfragen“ geöffnet). Vorbei → archiviert
  (`session.update`, außer `kept`), auch fehlgeschlagene.
- 4.4b (`boards.js`, `chat.go`, eine Zeile in `app_server.go`): „Im Chat ändern“ (Seite und Editor, nur eigene) →
  neuer Chat mit „Ich möchte die Auswertung „X“ ändern (local:x).“, sofort gesendet (kein vorausgefülltes
  Eingabefeld). „Im Chat nachfragen“ → Chat des Laufs (aus dem Archiv, `kept`) oder, ohne Chat, ein Blatt „Frage“
  und ein neuer Chat mit Frage + Ausschnitt (Filter, gezeichnete Tabellen, gekürzt) als Text. „Gemeldet: …“ an Kachel
  und Seite. `app.js` nicht angefasst.
- 4.5d (`embed.js`, `embed.css`, neu `board_inline.go`, Routen in `chat_proxy.go`): wie geplant; Zuordnung über den
  Hash des Blocktexts, Rückfall Titel. Die Leiste hält sich zurück (`boards.js` hört auf `board-inline`).
  Abschlussknöpfe im Chat schicken `{type: 'brain-board-submit', session, message, index, button, values}` an das
  Fenster – **das Fenster muss ihn an den Rückweg (4.5b) weiterreichen** und bei Fehlschlag
  `{brain: 'board-unlock', message, index}` an den Rahmen schicken.
- Tests: `setup/chat_view_test.go` (Liste, Marke, Archiv, `kept`, ändern/nachfragen über die API, Proxy-Route und
  Renderer). Gegen das echte opencode 2.4.4 (`opencode serve` in eigenem HOME im Scratchpad, ein nachgebautes
  Modell streamt den Block, `brain-setup app --serve`, Chromium ohne Fenster): Platzhalter beim Streamen, Ansicht
  an Stelle des Blocks, ungültig mit Hinweis, nach Neuladen wiedergefunden, Abschlussknopf → Meldung + gesperrt,
  Leiste zurückgehalten; `session.update` archiviert/holt zurück, Metadaten werden ganz ersetzt (darum zusammengeführt).
- Offen: Ob die Ereignisse des Stroms und der Text im Chat bei geschützten Werten gleich sind (sonst greift der
  Titel-Rückfall, der den Text aus dem Chat zeichnet). ~~Kommt eine neue Ansicht in der Leiste an, bevor der Rahmen sie
  gezeichnet hat, blitzt die Leiste kurz auf~~ (erledigt mit 4.7: die Leiste wartet 3 s auf den Chat).

**Stand 4.7 + Rückweg aus Weg A (06.12.2026, Unteragent, nicht released):** Einzelheiten in `docs/setup.md` 14.4
(„Herunterladen“) und 14.5 („Rückweg aus dem Chat“, „Leiste hält sich zurück“).

- Rückweg aus Weg A: `boards.js` nimmt `brain-board-submit` nur vom Ursprung des Chat-Rahmens und gibt ihn an
  `bchatFromFrame` → `bchatSend` (`boardchat.js`, derselbe `chat/submit` wie die Leiste, auch von ihr benutzt); 409 =
  gesendet, Fehler → Hinweis + `board-unlock`. `/__brain/board` liefert `form` mit (`board_inline.go`), `embed.js`
  zeigt danach gemerkte Eingaben und sperrt eine gesendete Ansicht auch nach Neuladen. Die Leiste öffnet neue Ansichten
  bei sichtbarem Rahmen erst nach 3 s, wenn der Chat sie nicht selbst zeichnet (`bchatNewest`).
- 4.7 Herunterladen: neu `setup/board_export.go` – **Excel in Go selbst geschrieben** (zip + XML, ohne Abhängigkeit),
  nicht über die Python-Umgebung: openpyxl ist dort nur mit den Office-Paketen, eine Auswertung soll auch ohne sie
  herunterladbar sein, und der Weg braucht keinen Prozessstart. Zellen kommen als gezeichneter Text vom Fenster,
  deutsche Zahlen/Beträge/Prozente/Daten/Monate werden Zahlen mit Format. Ablage in `~/Downloads` (wie `central/file`),
  ohne Speichern-Dialog (der unter Windows einen weiteren COM-Dialog bräuchte), „Gespeichert.“ mit „Öffnen“.
  **PDF über den Druckdialog:** `brainPrint` in `window_darwin.go` (WKWebView kennt `window.print()` nicht), Windows
  `window.print()` von WebView2; Druckregeln in `setup/ui/app.css`. Routen `board/excel`, `board/excel-open` in
  `app_server.go` (zwei kleine Stellen).
- Tests: `board_export_test.go` (Zahlen/Daten/Text, Blattnamen, Arbeitsmappe als XML und – wo installiert – mit
  openpyxl zurückgelesen: Blätter, Zahl/Datum als Typ mit Format; API: Ablage, Name, zweite Datei, Größe über 512 KB,
  „Öffnen“ nur bekannte); `boardchat_ui_test.go` (Node: Ursprung, Felder, einmal senden, Fehler → `board-unlock`, 409
  bleibt gesperrt, Leiste wartet/öffnet); `board_chat_form_test.go` (`form` in `/__brain/board` nach dem Senden).
  Sichttest mit gefälschtem Dienst und dem Plugin aus dem Repo (Chromium ohne Fenster): Menü, Excel-Datei, Druckbild
  (`printToPDF`), Weg-A-Senden → „Gesendet“.
- Offen: `brainPrint` nicht von Hand im echten Fenster probiert (nur gebaut); Windows-Druck ungetestet; Herunterladen
  direkt in einer im Chat gezeichneten Ansicht (Weg A) gibt es nicht – dafür die Leiste („Ansicht“) öffnen.

**Stand 4.6b (06.12.2026, Unteragent, nicht released):** Einzelheiten in `docs/setup.md` 14.4 („Teilen und zentral“).

- Neu `setup/app_board_central.go`: Prüfung in `routerProxy` vor Einreichen, Freigeben und Freischalten (Seite über
  das Plugin; Sammlung mit `scope: private` aus `wiki.py list --json` → „Die Sammlung „X“ sehen andere nicht.“;
  `team`, `global`, `shared` gehen); `GET board/review?id=` (Daten des neuesten Ausprobierens); zentrale
  Auswertungen auf dem Gerät (`POST board/central/sync`, Stände unter `auswertungen/central_<id>/`, Kachel
  `central:<id>` im Reiter „Zentral“ statt der Team-/Für-alle-Kachel).
- `setup/runner.go`: `keepCentralBoard` legt `daten.json` als Datei des Laufs ab (mit und ohne Programm), `run_key`
  eines Programmlaufs = `holen-…`. `setup/app_router.go`: `centralFileResponse` (aus `centralFile` gelöst),
  `tryDefinition` führt bei Auswertungen mit Programm das Programm aus.
- Fenster: `ui/steward.js` (Prüfen: Ergebnis „Auswertung“, Sammlungen, Vorschau, „Programm zum Datenholen“ als
  Text), neu `ui/boards_central.js` („Neu laden“ nur für Verantwortliche, sonst „Aktualisieren“; in `ui_test.go`
  und `index.html`), `ui/boards.js` nur drei Zeilen (Aufrufe), `ui/local.js` eine Zeile (Ausprobieren ohne Chat),
  `app_server.go` zwei Routen, `app_board.go` zwei Zeilen.
- Tests: `setup/board_share_test.go`; `fakeWiki` (`wissen_test.go`) meldet `scope`.
- Offen: Bildschirmfotos und Handtest mit echtem Router/Runner (Hauptsitzung); ob eine Auswertung mit zentralen
  Läufen auch lokal (eigene Rechte) laufen soll – jetzt ersetzt die Kachel „Zentral“ die Team-Kachel.

## Rollen

**Hauptsitzung** (plant, führt zusammen, gibt frei):

- verteilt die Schritte einer Welle an Unteragenten, je einer eigenen Arbeitskopie (`isolation: worktree`);
- liest jedes Ergebnis gegen (Diff, nicht nur die Zusammenfassung), führt zusammen, lässt die ganze
  Testsuite laufen;
- probiert in der echten App aus (Fenster und Chat, hell und dunkel; Brain Setup per `go run`/Build);
- macht die **Pflichtprüfung der Oberfläche** (s. u.), die Doku, Commits, Release und Ausrollen;
- alles auf verwalteten Rechnern (M4-Router, Manifeste, Geräte) **nur über InfraScout** – das machen
  keine Unteragenten.

**Unteragent** (setzt einen Schritt um):

- bekommt Schritt, Dateien, Tests und „fertig, wenn“ aus diesem Auftrag; liest dazu die genannten
  Abschnitte des Plans und das Mockup;
- ändert nur die genannten Dateien (neue dazu, wenn nötig), schreibt Tests, lässt sie laufen;
- committet in seiner Arbeitskopie, pusht nicht, released nicht, fasst nichts außerhalb des Repos an;
- meldet zurück: geänderte Dateien, Testergebnis, Abweichungen vom Plan mit Grund, offene Fragen.

**Nie gleichzeitig:** Zwei Unteragenten, die `setup/ui/app.js`, `setup/ui/app.css`, `setup/app_server.go`
oder `setup/agents.go` ändern. Oberflächenschritte laufen nacheinander.

## Regeln für alle (aus Plan und Vorgaben)

- Keine eigenen Plugin-Werkzeuge: neue Fähigkeiten über das Programm (`brain-setup agents local …`) plus Skill.
- Kein Code und kein HTML vom LLM; Text immer als Text einsetzen (kein `innerHTML` mit fremdem Inhalt).
- Oberfläche ohne Interna, Fachbegriffe und Erklärsätze: nur Bezeichnung, Wert, kurze Bestätigung,
  Fehlermeldung. Deutsch, Aussehen von 0.14.0 (Variablen aus `app.css`, Systemschrift, Diagramme
  monochrom, Farbe nur für `tone` und Verweise), hell und dunkel über `data-scheme`.
- Maßgebliche Modelle: rhapsody-4.1 und canto-4. Klappt es mit beiden, reicht das.
- Ausdrücke rechnen in Go, Python und JavaScript gleich: `ansichten/test/boards/expressions.json` ist die Messlatte
  (Runden halb weg von 0, „kein Wert“ statt Fehler, Text-Zahlen zählen als Zahl).
- Doku vor jedem Commit: README (Zeile `plan-ansichten`, Zeile `setup.md`), `docs/setup.md`, betroffene docs.
- Nach Änderung an `opencode.json`-Erzeugung: JSON parsen und `opencode plugin list` prüfen.

## Tests

| Was | Befehl |
|---|---|
| brain-setup | `cd setup && go vet . && go test .` (ganze Suite, ca. 20 s) |
| Oberfläche: aufgerufene Funktionen definiert | in `go test .` (`ui_test.go`); neue `ui/*.js` dort eintragen |
| Plugin ansichten | `cd ansichten && npm run check` (board.js, Installation, `ansichten.py`; liest `test/boards/*.json`) |
| Plugin | `npm test` im Hauptverzeichnis (nur falls berührt) |
| Router | `cd ../llm-router && python3 -m pytest tests/test_agents.py tests/test_agent_scopes.py -q` |
| Prüfer gegen echte Antworten | `ansichten/test/boards/valid/*.json` in `test_ansichten.py` |

## Welle 1 – parallel, kein Release

### 4.2 Renderer (Unteragent A)

- **Ziel:** `setup/ui/board.js` mit `drawBoard(el, board, data, state)` und `setup/ui/board.css`: alle 23
  Bausteine, SVG-Diagramme (bar, stacked, line, area, donut), Filter (choice, daterange, search), Ausdrücke,
  deutsche Formate (Tausenderpunkt, Komma, TT.MM.JJJJ, MM.JJJJ für `month`), „Kann nicht angezeigt werden“
  je Baustein statt Abbruch.
- **Dateien:** neu `setup/ui/board.js`, `setup/ui/board.css`, `setup/ui/board.test.mjs`; Vorschauseite nur
  zum Entwickeln (z. B. `setup/ui/board-preview.html`, nicht ausgeliefert) oder Vorschau über `board-preview`.
- **Vorlage:** `ansichten-mockup.html` (Aufbau, Diagrammstil, Farben) – Code daraus darf übernommen werden.
- **Plan:** Abschnitte „Format der Seite“, „Renderer in der App“, „Umgesetzt in 4.1“.
- **Fertig, wenn:** alle Fälle aus `expressions.json` in Node grün; die 20 Seiten in `testdata/boards/valid`
  zeichnen ohne Ausnahme (Node mit minimalem DOM oder Prüfung im Browser); Vorschau hell/dunkel als
  Bildschirmfoto für die Hauptsitzung; `go test .` grün.

### 4.4a Skill und Platzhalter (Unteragent B)

- **Ziel:** Skill `brain-ansichten` (wie `brain-agenten`: von `syncSkill` geschrieben, mit Programmpfad):
  wann Ansicht, wann Text (Abschnitt „Wann eine Ansicht“ aus 4.0), Format über `board-schema`, Reparatur mit
  `board-check` (höchstens 3 Runden, Pflicht auch im Chat). Dazu in `board-check` den Code
  `pii-placeholder` für stehen gebliebene Platzhalter `[[TYP_n]]`.
- **Dateien:** `setup/local_cli.go` (Skill schreiben), `setup/board.go`, `setup/board_test.go`,
  `testdata/boards/invalid.json`.
- **Fertig, wenn:** Skill wird geschrieben und bei Änderung erneuert (Test wie für `brain-agenten`);
  `pii-placeholder` als Fehlerfall getestet; Skill kurz (Vorgabe: Skills vor Release kritisch kürzen).
- Nicht Teil: „Im Chat ändern“/„Im Chat nachfragen“ (braucht 4.3, kommt in Welle 3).

### 4.6a Router (Unteragent C, Repo `../llm-router`)

- **Ziel:** Ausgabetyp `board` zulassen, Feld `board` in der Definition speichern und ausliefern; Router
  prüft nur Größe (64 KB) und `"board": 1`. Agentenliste der Router-GUI zeigt den Typ „Auswertung“.
  Feld `knowledge` (`{"collections": [...], "only": bool}`) durchreichen. Vertrag `docs/agents-contract.md`
  in opencode4brain auf v2.1.
- **Dateien:** `../llm-router/router/agents.py`, zugehörige Tests, GUI-Agentenliste; hier nur
  `docs/agents-contract.md`.
- **Fertig, wenn:** Router-Tests grün, neuer Test für `board` (zu groß, falsche Version, Durchreichen).
  **Nicht ausrollen** – das macht die Hauptsitzung über InfraScout zusammen mit Welle 2.

## Welle 2 – nacheinander, danach erstes Release

### 4.3 Auswertungen (ein Unteragent, dann Hauptsitzung)

- **Ziel:** Ausgabetyp `board` im Lauf: `daten.json` mit `checkBoardData` prüfen (kaputte Daten = Lauf
  fehlgeschlagen, Grund in „Letzter Fehler“), Stand im Verlauf ablegen, Menüpunkt „Auswertungen“ mit
  Reitern wie bei Agenten, Kachel mit Stand der Daten, Seite mit Filtern, „Neu laden“, „Frühere Stände“,
  Kennzahl gegen den vorigen Lauf (`compare`). Einstellung „Wissen“ im Editor (Sammlungen; „nur diese“
  als Vorgabe oder „zusätzlich zu meinen“) und beim Start des Laufs per `wiki.py chat` setzen; fehlende
  Sammlung = Lauf mit Meldung fehlgeschlagen. `agents local board-preview <id> [--data]`.
- **Dateien:** `setup/agents.go`, `setup/local_agents.go`, `setup/local_cli.go`, `setup/app_local.go`,
  `setup/app_server.go`, `setup/ui/app.js`, `setup/ui/local.js`, `setup/ui/index.html`, Tests.
- **Plan:** „Grundentscheidung“, „Wissen als Quelle“, „Oberfläche“.
- **Fertig, wenn:** Lauf mit gefälschtem opencode schreibt gültige bzw. kaputte `daten.json` (Test);
  Auswertung im Fenster sichtbar und neu ladbar; drei Handtests aus dem Plan („Tests“) auf dem Mac.
- **Release (Hauptsitzung):** 4.1 + 4.2 + 4.3 zusammen; Router 0.1.289+ vorher auf den M4 (InfraScout);
  brain-setup wie gewohnt (`node setup/build.mjs --publish beta,stable`, Tag, `gh release`, `--verify`,
  Manifeste auf den M4, Router-Abruf prüfen); danach Geräte prüfen.

## Welle 3 – parallel, wenn Dateien getrennt

- **4.3a ohne LLM** (erledigt, s. Stand) – Feld `fetch`, `board-refresh`, Befehls-Automation, 60 s, Rückfall auf den Lauf,
  „Nur melden, wenn“; `holen.py` mit `wiki.py … --wiki <name>`. Dateien: `setup/runner.go`, `setup/agents.go`.
- **4.3b Chatliste** – Läufe von Auswertungen und automatischen Agenten ausblenden/archivieren.
  Dateien: `setup/chat.go`, `setup/ui/app.js` (nicht gleichzeitig mit 4.5a!).
- **4.5a Ansichten im Chat** – Ereignisstrom wie `pii_review.go` (`/api/event`), vollständigen
  `brain-ansicht`-Block erkennen, in Go prüfen, an das Fenster melden; Weg B (Leiste neben dem Chat).
  Dateien: neu `setup/board_chat.go`, `setup/ui/app.js`, `setup/ui/board.js`.
- **4.4b** „Im Chat ändern“ und „Im Chat nachfragen“ (Ausschnitt als Kontext).

## Welle 4 – nach 4.5a

- **4.5b Rückweg** – Eingaben, Abschlussknöpfe, `POST /api/session/{id}/prompt`, Felder nach dem Senden
  gesperrt, Warten auf die PII-Prüfung, Formular übersteht ein Update (Nr. 4, 5, 7, 10, 12).
- **4.5c Rechner** – Formeln bei jeder Eingabe, Schrittfolge (Nr. 8); „Als Auswertung speichern“.
- **4.5d Weg A** – Ersetzen im Chat (`embed.js`, `code.language-brain-ansicht` in
  `[data-component="markdown-code"]`), Platzhalter „lädt“ während des Streamens; Weg B bleibt Rückfall.

## Welle 5

- **4.6b Teilen in der App** – Einreichen und Freigeben mit Vorschau und Programm im Klartext, zentrale
  Auswertungen (Daten vom Runner), Prüfung der Sammlungen (keine privaten bei Team/Alle).
- **4.7** – Herunterladen (Tabelle als Excel über die Python-Umgebung, Seite als PDF über den Druckdialog),
  Doku (`docs/setup.md`, README, `docs/wiki.md`, Wiki).

Jeder Schritt ab Welle 3 kann einzeln ausgerollt werden; vor jedem Release die Pflichtprüfung.

## Pflichtprüfung vor jedem Release

1. Alle neuen und geänderten Texte in App und Router-GUI: keine Interna, keine Fachbegriffe (Board, JSON,
   Renderer, Lauf-ID …), keine Unterzeilen oder Erklärsätze, keine erklärenden Toasts.
2. Hell und dunkel ansehen (Fenster und Chat), Bildschirmfotos.
3. Ganze Testsuiten grün (brain-setup, Plugin falls berührt, Router falls berührt).
4. Doku aktualisiert (README, `docs/setup.md`, dieser Auftrag, `docs/plan-ansichten.md` Stand).

## Vorlage für den Auftrag an einen Unteragenten

```
Du setzt Schritt <X> aus docs/plan-ansichten-umsetzung.md im Repo opencode4brain um (eigene Arbeitskopie).
Lies dazu: den Abschnitt zu <X> in diesem Auftrag, in docs/plan-ansichten.md die Abschnitte <…>,
ansichten-mockup.html (Aussehen) und die genannten Dateien.
Ändere nur: <Dateien>. Regeln: Abschnitt „Regeln für alle“.
Fertig, wenn: <aus dem Auftrag>. Lass `cd setup && go vet . && go test .` <und …> laufen.
Committe in deiner Arbeitskopie, pushe nicht, released nicht, nichts außerhalb des Repos.
Melde: geänderte Dateien, Testausgabe (Zusammenfassung), Abweichungen vom Plan mit Grund, offene Fragen.
```
