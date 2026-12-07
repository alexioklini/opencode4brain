# brain-setup

Richtet opencode auf einem Gerät (macOS, Windows) komplett ein und bringt es auf Wunsch auf
den aktuellen Stand – als App „Brain-Agent“ mit Symbol in der Menüleiste bzw. im Infobereich
und Fenster (Start mit offenen Sitzungen, Einstellungen, Admin-Bereich), oder am Terminal:

- fragt ab, was nur dieses Gerät hat – Adressen von LLM-Router und PII-Dienst, API-Schlüssel,
  Nutzerschlüssel – und legt es **nur lokal** ab;
- holt alles andere zentral aus einem signierten Manifest (GitHub oder lokaler Update-Server):
  Modelle, Liste der Plugins, Versionen;
- lädt und installiert opencode CLI und Desktop-App, legt die `opencode.json` an bzw. führt sie
  zusammen (Eigenes des Nutzers bleibt);
- zeigt Zustand, Versionen und die Kosten des Nutzers (heute, Woche, 7 und 30 Tage, wie der
  LLM-Router sie meldet), öffnet opencode als Desktop-App (eine laufende kommt nach vorne) oder
  im Terminal;
- meldet den Zustand des Geräts an den LLM-Router (Seite „Geräte“ dort).

- hält das Gerät mit einem **Update-Dienst** aktuell: alle 2 Minuten prüfen (seit 0.9.8; vorher 10), einen neuen Stand
  einspielen (läuft ein Chat, nach einer Ankündigung von 5 Minuten; die Chats werden danach
  fortgesetzt), ein gescheitertes Update zurücknehmen und noch zweimal versuchen; App, `status` und opencode zeigen, was ansteht; der Router kann ein Update
  erzwingen.

**Jede Änderung von Hand braucht den Admin-Schlüssel**; Ansehen, Prüfen und Doctor nicht. Der
Update-Dienst braucht keinen: Er spielt nur den signierten zentralen Stand ein.

Wie alles zusammenhängt – App, Admin-Schlüssel, Meldung, Zusammenführen, Manifest, Signatur,
Quellen, Grenzen – steht in [`docs/setup.md`](../docs/setup.md); hier steht die Bedienung.

## Einrichten

**App:** aus der Veröffentlichung `Brain-Setup-macOS-arm64.zip` (Intel: `…-x64.zip`) entpacken
und `Brain Setup.app` öffnen bzw. unter Windows `brain-setup-app-windows-x64.zip` entpacken und
`brain-setup-app.exe` starten. Der Assistent führt durch Admin-Schlüssel, Zugangsdaten (mit
Verbindungsprüfung) und Installation. Für Windows gibt es nur ZIP-Dateien (Firewalls sperren
`.exe`-Downloads); `brain-setup-cli-windows-…zip` ist die Konsolenversion fürs Terminal, die die
App bei der Einrichtung selbst nachholt.

**Terminal:**

```sh
# macOS
curl -fsSL https://raw.githubusercontent.com/alexioklini/opencode4brain/main/setup/install.sh | sh
```

```powershell
# Windows
irm https://raw.githubusercontent.com/alexioklini/opencode4brain/main/setup/install.ps1 | iex
```

Erst der Admin-Schlüssel, dann die Zugangsdaten (Schlüssel werden beim Tippen nicht angezeigt);
die Eingaben werden sofort gegen die Dienste geprüft. Mit lokalem Update-Server und Kanal:
`… | sh -s -- --source http://updates.example/brain --channel beta`. Ohne Desktop-App:
`--no-desktop`.

## Befehle

| Befehl | |
|---|---|
| `brain-setup install` | komplette Einrichtung: Zugangsdaten abfragen, CLI und Desktop-App installieren, `opencode.json` anlegen, Ergebnis prüfen (Admin-Schlüssel) |
| `brain-setup update` | bringt alles auf den aktuellen Stand; fragt nur nach Zugangsdaten, die fehlen (Admin-Schlüssel; `--force`: auch während einer Sitzung) |
| `brain-setup status` | Zustand des Update-Dienstes: neuer Stand, Update ausstehend (und warum), eingespielt, gescheitert (Rückgabe 0 aktuell, 2 steht an, 1 Fehler) |
| `brain-setup autoupdate on\|off` | neue Stände selbst einspielen (Vorgabe) oder nur melden (Admin-Schlüssel; in der App: „Updates selbst einspielen“) |
| `brain-setup check` | zeigt, was vom aktuellen Stand abweicht; ändert nichts (Rückgabe 2 bei Abweichung) |
| `brain-setup doctor` | `check`, dazu Programme, `opencode.json`, Zugangsdaten, Dienst, Router und PII-Dienst samt Schlüsseln; ändert nichts |
| `brain-setup credentials` | fragt Adressen und Schlüssel neu ab und startet den Dienst neu (Admin-Schlüssel) |
| `brain-setup app` | Symbol und Fenster (`--background`: ohne Fenster beim Start) |
| `brain-setup remove-other` | entfernt ein opencode aus npm (`@opencode/cli`, `opencode-ai`), das im Suchpfad vor dem eigenen steht (Admin-Schlüssel; in der App: „Beheben“) |
| `brain-setup uninstall` | entfernt die App und `~/.brain-setup`; opencode, Konfiguration und Zugangsdaten bleiben (Admin-Schlüssel) |
| `brain-setup mirror <Ordner>` | Manifest und alle Dateien für einen lokalen Update-Server |

Ohne Terminal (Skript, Softwareverteilung) kommt der Admin-Schlüssel aus
`$BRAIN_SETUP_ADMIN_KEY`.

Das Programm liegt nach der Einrichtung in `~/Applications/Brain Setup.app` mit dem Verweis
`~/.brain-setup/brain-setup` (macOS) bzw. in `~/.brain-setup\brain-setup.exe` und
`brain-setup-app.exe` (Windows). Protokoll: `~/.brain-setup/log.txt` (ohne Zugangsdaten).
Sicherungen der Konfiguration: `opencode.json.vor-setup-<Stand>-<Zeit>` neben der Datei (die
letzten fünf).

## Einen neuen Stand bereitstellen

`setup/channels/<Kanal>.json` ändern (Plugin-Tag, opencode-Version mit Adressen und
Prüfsummen, Modelle, abzufragende Zugangsdaten), dann:

```sh
node setup/build.mjs --sign beta      # Stand +1, signiert
# danach setup/channels/<Kanal>.json und .json.sig per InfraScout nach ~/.llm-router/updates/ auf dem M4 (Router ≥ 0.1.285)
git commit -am "…" && git push        # ein Gerät bekommt ihn beim nächsten Aktualisieren
```

Eine neue Version von `brain-setup` selbst: `version.txt` erhöhen,
`node setup/build.mjs --publish beta,stable` (braucht Go und die Xcode-Befehlszeilenwerkzeuge),
committen, nur den Tag `setup-v<Version>` pushen, die Dateien aus `release/setup/` (ohne die
Ordner `app-*` und `win-*`) an die Veröffentlichung hängen, `node setup/build.mjs --verify
beta,stable` (jede Datei erreichbar?), erst dann `main` pushen und die Manifeste auf den Router
legen ([`docs/setup.md`](../docs/setup.md), Abschnitt 8). Eine neue Desktop-Version im Manifest:
danach `node setup/build.mjs --wrap-desktop beta,stable` (zippt das Windows-Installationsprogramm
in die Veröffentlichung `desktop-v<Version>`). Eine neue PortableGit-Version (Teil `git`, Git
Bash für Windows): danach `node setup/build.mjs --wrap-git beta,stable` (Veröffentlichung
`git-v<Version>`).

Geheim und nicht im Repository, beide auf dem Mac, der veröffentlicht:

| Datei | |
|---|---|
| `~/.config/opencode4brain/setup-signing.key` (oder `$BRAIN_SETUP_KEY`) | signiert die Manifeste |
| `~/.config/opencode4brain/setup-admin.key` | der Admin-Schlüssel; im Manifest steht nur sein Hash. Neu: `brain-setup adminkey <Datei>` |

## Entwickeln

```sh
cd setup && go test .     # Zusammenführen, ganze Läufe gegen ein nachgestelltes opencode, App-Dienst, Meldung
go run . app --serve      # nur der Dienst der App; die ausgegebene Adresse im Browser öffnen
```

Die Tests nehmen Ordner mit einem opencode aus dem Suchpfad (`main_test.go`); ein auf dem
Rechner installiertes opencode stört sie nicht.

| Datei | |
|---|---|
| `main.go` | Befehle, `doctor`, `install`, `mirror`, Schlüssel und Signieren |
| `admin.go` | Admin-Schlüssel: Hash, Prüfung, Abfrage, `adminkey` |
| `credentials.go` | Zugangsdaten abfragen, ablegen und gegen die Dienste prüfen |
| `status.go` | Zustand des Geräts, Kosten, Nutzer, Meldung an den Router |
| `agent.go` | der Update-Dienst: prüfen, auf eine Chat-Pause warten, einspielen, Befehle des Routers, `agent.json`, `status`, `autoupdate` |
| `winres.go` | das Symbol der Windows-Programme als Ressource (`winicon`, vom Bau aufgerufen) |
| `foreign.go` | ein anderes opencode im Suchpfad erkennen und (npm) entfernen |
| `app.go`, `app_server.go` | App: ein Exemplar, Fenster-Prozess, lokaler Dienst mit Token und Vorgängen |
| `tray.go`, `window_darwin.go`, `window_windows.go` | Symbol und Menü, Fenster (WebKit bzw. WebView2) |
| `agents.go`, `agents/` | spezialisierte Agenten: Definitionen (zentral, je `.json` und `.svg`), Formularwerte prüfen, Sitzung im opencode-Dienst anlegen und verfolgen |
| `local_agents.go`, `local_cli.go`, `app_local.go`, `ui/local.js` | eigene Agenten (Entwurf, Test, Live, Versionen) und eigene Ausführungen jedes Agenten; `agents local …` und der Skill `brain-agenten` für den Chat |
| `app_router.go`, `ui/steward.js` | Einreichen, Verwalten (Verantwortliche), zentrale Läufe – die App reicht erlaubte Pfade an den Router weiter |
| `runner.go` | zentraler Rechner: `runner setup`, Abruf, Automationen, Läufe, Meldungen, Ergebnis-Dienst |
| `sessions.go`, `sessions_darwin.go`, `sessions_windows.go` | offene Sitzungen (Terminal, Desktop-App) finden und nach vorne holen, neue in einem Ordner, Ordnerdialog |
| `ui/` | die Seite des Fensters (HTML, CSS, JavaScript, ohne fremde Bibliotheken) |
| `icons.go` | Symbole, gezeichnet: Menüleiste, Infobereich, App |
| `place_darwin.go`, `place_windows.go` | App-Paket, Start bei der Anmeldung, Update-Dienst (LaunchAgent bzw. Run-Eintrag), opencode öffnen, System |
| `apply.go` | ein Lauf: vergleichen, ändern, Neustart, Zurücknehmen |
| `merge.go`, `jsonc.go` | `opencode.json` zusammenführen, JSON mit Kommentaren an Ort und Stelle ändern |
| `manifest.go` | Manifest, Signatur, Quellen, Dateien mit Prüfsumme laden |
| `install.go` | CLI, Desktop-App, das Programm selbst |
| `gitbash.go` | Windows: Git Bash finden oder PortableGit einrichten, Umgebung des opencode-Dienstes (`SHELL`, `MSYS_NO_PATHCONV`) |
| `system.go` | Pfade, Einstellungen, Gedächtnis, Sperre, Abfragen an opencode |
| `keys.go` | die öffentlichen Schlüssel, denen das Programm traut |
| `channels/` | die Manifeste `stable` und `beta` mit ihren Signaturen |
