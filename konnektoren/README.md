# opencode-konnektoren

Skills und Konnektoren je Chat für opencode im Terminal und in der Desktop-App. Die Brain-Agent-App
hat dieselbe Wahl als Knöpfe über dem Chat (`setup/`); beide schreiben an dieselbe Stelle.

| Befehl | Fenster |
|---|---|
| `/skills-chat` | „Skills in diesem Chat“ |
| `/konnektoren` | „Konnektoren in diesem Chat“ |

Das Fenster ist das von `/wissen`: Suche, „Dabei“, „Nicht dabei“, je Eintrag ein Schalter und eine
Zeile, wofür er da ist (ab 1.0.2, kürzer ab 1.0.3: mitgelieferte Skills mit dem Satz der App, eigene mit dem ersten
Satz ihrer Beschreibung, Konnektoren mit ihrer Beschreibung oder warum sie nicht bereit sind),
„Zurücksetzen“. Im Terminal schaltet die Eingabetaste, `ctrl+r` setzt zurück. Die Wahl gilt für den
Chat und seine Unteragenten und bleibt nach einem Neustart erhalten.

## Was zur Wahl steht

- Alle Skills und Konnektoren, die opencode gerade kennt und deren Stufe nicht „Aus“ ist. Die drei
  Skills, die opencode selbst mitbringt (`opencode`, `report`, `browser`), stehen nicht in der Liste.
- Die Stufe steht in `<Konfigurationsordner>/brain-faehigkeiten.json` (schreibt brain-setup):
  `skills` und `connectors` mit `off`, `ask` oder `always` je Name, dazu `defaults` (zentral
  vorgeschlagen) als `{skills: {…}, connectors: {…}}`. Ein `fixed` früherer Versionen zählt nicht.
- Reihenfolge der Stufe, dieselbe wie in der App (`level` in `setup/faehigkeiten.go`): die
  gespeicherte Stufe, sonst `defaults`, sonst die eingebaute Vorgabe – von unseren Plugins
  und von brain-setup ausgelieferte Skills „Immer dabei“, alle anderen Skills und alle Konnektoren
  „Auf Anfrage“.
- Konnektoren: ein abgeschalteter gilt als „Aus“ gespeichert; ein gespeichertes „Aus“ für einen, der
  läuft, zählt nicht.
- Namen: die sechs ausgelieferten Skills mit ihren deutschen Namen (Office-Dateien, Dokumente
  gestalten, Wissen, Ansichten, Erklären, Agenten), Konnektoren mit `connector_info.<name>.title`.
- Ein Konnektor, der nicht verbunden ist, zeigt „Anmeldung nötig“, „Nicht erreichbar“ oder „wird
  verbunden“.
- Eine zentrale Stufe ist nur eine Vorgabe. „Auf Anfrage“ und „Immer dabei“ werden im Chat zu- und
  weggeschaltet; was auf „Aus“ steht, fehlt in der Liste und lässt sich nicht zuschalten.

## Wo die Wahl steht

Nur in der Regel-Liste der Sitzung (`permissions`), in keiner eigenen Datei:

| Eintrag | Regel |
|---|---|
| Skill | `{"action":"skill","resource":"<id>","effect":"allow"\|"deny"}` |
| Konnektor | `{"action":"<name>_*","resource":"*","effect":"allow"\|"deny"}` |

„Dabei“ heißt: Stufe „Immer dabei“ ohne `deny` der Sitzung, oder Stufe „Auf Anfrage“ mit `allow`
der Sitzung; bei mehreren Regeln für einen Namen zählt die letzte. Als eigene Regel gilt nur eine
mit genau diesen drei Feldern und `allow` oder `deny`. Beim Umschalten liest das Plugin die Regeln der Sitzung, ersetzt die eigene Regel für
diesen Namen (oder entfernt sie, wenn wieder die Vorgabe gilt), lässt jede andere Regel stehen und
schreibt die Liste zurück. Danach dasselbe für jede Sitzung unterhalb des Chats, denn ein
Unteragent, den es schon gibt, übernimmt eine spätere Änderung nicht von selbst. Aus dem Chat eines
Unteragenten heraus gilt die oberste Sitzung als der Chat.

## Der Anfang der Unterhaltung bleibt gleich

Das Plugin hat kein Werkzeug für das Modell, und für die Wahl braucht es keinen Hook. Nach einer
Änderung der Regeln hängt opencode selbst vor der nächsten Nachricht eine Mitteilung an
(`<system-update>`); Systemtext, Werkzeugliste und alle früheren Nachrichten bleiben Zeichen für
Zeichen gleich. So bleibt der Cache des Modells erhalten (Messung:
[`docs/plan-skills-konnektoren-0-ergebnis.md`](../docs/plan-skills-konnektoren-0-ergebnis.md), Punkt 7).
Ein Test hält das fest (`test/halves.test.mjs`).

## Ein Konnektor, der nicht geht (ab 1.0.4)

Ist ein Konnektor im Chat dabei, aber nicht verbunden, fehlen seine Werkzeuge einfach; opencode
sagt dem Modell sonst nichts. In Beta 113 suchten Rhapsody 4.1 und Canto 4 dann nach den
Werkzeugen, lasen Konfiguration und Plugins, starteten Skripte und `curl` – einmal mit den
gespeicherten Zugangsdaten. Seit 1.0.4 schreibt die Server-Hälfte vor jeder Nachricht eine Zeile in
den Eintrag `konnektoren` der Sitzung (`ctx.session.instructions.entry`, wie die Zeile zum Wissen):
welcher dabei-geschaltete Konnektor gerade nicht erreichbar ist (`failed`) oder eine Anmeldung
braucht (`needs_auth`), laut `ctx.mcp.list()` in diesem Moment; das Modell soll es dem Nutzer sagen
(Einstellungen → Konnektoren → Name → „Erneut verbinden“ bzw. „Anmelden“) und aufhören – kein Suchen, keine
Konfiguration, keine Zugangsdaten, kein `curl`, keine Skripte, kein anderer Skill. Geschrieben wird
nur, wenn sich die Zeile ändert; geht der Konnektor wieder, verschwindet sie. Vor der ersten
Nachricht steht sie im Systemtext, eine spätere Änderung hängt opencode an – der Anfang bleibt.
Ein Chat, in dem alles verbunden ist, bekommt nichts. Die Zeile: `konnModelNote` in `src/core.js`.

## Installation

```sh
opencode plugin add "git+https://github.com/alexioklini/opencode4brain.git#konnektoren-v1.0.0::path:konnektoren"
```

oder aus einem Ordner mit `install.sh` (macOS/Linux) bzw. `install.ps1` (Windows): kopiert das
Plugin nach `~/.config/opencode/plugins/opencode-konnektoren/`. Danach opencode neu starten.

## Aufbau

| Teil | Datei |
|---|---|
| Gemeinsame Logik: Stufen lesen, Regeln zusammenführen, Chat und Unteragenten | `src/core.js` |
| Terminal: die zwei Befehle und die Liste | `src/tui.js` → `tui.js` |
| Desktop: die zwei Befehle und das Fenster; die Datei mit den Stufen liest der Hauptprozess | `src/gui.js` → `gui-experimental.cjs` |
| Dienst: hält nur eine Kopie des Plugins geladen; die Zeile zu Konnektoren, die nicht gehen | `src/server.js` → `server.js` |

`server.js`, `tui.js` und `gui-experimental.cjs` baut `node build.mjs` aus `src/` (die Logik wird
eingefügt, kein Bundler). Alle drei liegen im Repository, weil eine Installation aus Git nichts baut.

## Prüfen

```sh
npm run check                              # Logik und beide Hälften gegen Attrappen
node build.mjs --check                     # server.js, tui.js und gui-experimental.cjs entsprechen src/
node dev/probe.mjs /pfad/zu/leerem/Ordner  # gegen ein echtes opencode, etwa eine Minute
```

Die Probe startet einen eigenen opencode-Dienst mit eigener Konfiguration und eigenen Daten im
angegebenen Ordner (Ports 18975 und 18976), dazu die Modell-Attrappe und den Test-Konnektor aus
`tools/konnektoren_vorpruefung/`. Sie führt `/skills-chat` und `/konnektoren` aus der gebauten
Terminal-Hälfte aus und prüft die Regeln der Sitzung und den unveränderten Anfang. Jede Zeile
beginnt mit `OK`, `ANDERS` oder `INFO`. Nach jedem Update von opencode neu laufen lassen.

Plugin und App müssen für jeden Skill und Konnektor dieselbe Stufe und dasselbe „Dabei“
errechnen. Die Fälle dafür stehen in `test/stufen-faelle.json` (Inhalt der Datei mit
den Stufen, Skills bzw. Konnektoren mit Herkunft, Regeln der Sitzung, Erwartung je Eintrag);
`npm run check` prüft das Plugin dagegen, ein Test der App kann dieselbe Datei lesen.

Nicht erprobt: die Befehle im echten Terminal-Fenster und in der echten Desktop-App (nur gegen
Attrappen der Oberfläche); Windows.
