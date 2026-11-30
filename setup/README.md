# brain-setup

Hält ein Gerät (macOS, Windows) auf dem Soll-Stand: opencode CLI und Desktop-App in der
gewollten Version, die Plugins, und eine `opencode.json`, deren verwalteter Teil aktuell ist,
während alles Eigene des Nutzers stehen bleibt. Der Soll-Stand ist ein signiertes Manifest
auf GitHub oder einem lokalen Update-Server.

Wie alles zusammenhängt – Ablauf, Zusammenführen, Manifest, Signatur, Quellen, Grenzen – steht
in [`docs/setup.md`](../docs/setup.md); hier steht die Bedienung.

## Einrichten

Vorher `nutzer.key`, `llmrouter.key`, `llmrouter.url` und `piivault.url` nach
`~/.config/opencode` legen. Dann:

```sh
# macOS
curl -fsSL https://raw.githubusercontent.com/alexioklini/opencode4brain/main/setup/install.sh | sh
```

```powershell
# Windows
irm https://raw.githubusercontent.com/alexioklini/opencode4brain/main/setup/install.ps1 | iex
```

Mit lokalem Update-Server und Kanal: `… | sh -s -- --source http://updates.example/brain --channel beta`.
Ohne Desktop-App: `--no-desktop`.

## Befehle

| Befehl | |
|---|---|
| `brain-setup check` | zeigt, was vom Soll-Stand abweicht; ändert nichts (Rückgabe 2 bei Abweichung) |
| `brain-setup apply` | stellt den Soll-Stand her; wartet, solange eine Sitzung läuft (`--force`: nicht) |
| `brain-setup doctor` | `check`, dazu Programm, Zeitplan, Dateien, Dienst, PII-Dienst und Router |
| `brain-setup install` | Programm nach `~/.brain-setup`, erster Lauf, Zeitplan (alle 4 Stunden) |
| `brain-setup uninstall` | entfernt Zeitplan und `~/.brain-setup`; opencode und Konfiguration bleiben |
| `brain-setup mirror <Ordner>` | Manifest und alle Dateien für einen lokalen Update-Server |

Protokoll: `~/.brain-setup/log.txt`. Sicherungen der Konfiguration:
`opencode.json.vor-setup-<Stand>-<Zeit>` neben der Datei (die letzten fünf).

## Einen neuen Stand ausrollen

`setup/channels/<Kanal>.json` ändern (Plugin-Tag, opencode-Version mit Adressen und
Prüfsummen, Einstellungen), dann:

```sh
node setup/build.mjs --sign beta      # Stand +1, signiert
git commit -am "…" && git push        # die Geräte folgen beim nächsten Lauf
```

Eine neue Version von `brain-setup` selbst: `version.txt` erhöhen,
`node setup/build.mjs --publish beta,stable`, committen, Tag `setup-v<Version>`, pushen, die
vier Dateien aus `release/setup/` an die Veröffentlichung hängen.

Der geheime Schlüssel zum Signieren liegt in `~/.config/opencode4brain/setup-signing.key`
(oder `$BRAIN_SETUP_KEY`), nicht im Repository.

## Entwickeln

```sh
cd setup && go test .     # Zusammenführen an Beispielen, ganze Läufe gegen ein nachgestelltes opencode
```

| Datei | |
|---|---|
| `main.go` | Befehle, `doctor`, `install`, `mirror`, Schlüssel und Signieren |
| `apply.go` | ein Lauf: vergleichen, warten, ändern, Neustart, Zurücknehmen |
| `merge.go` | `opencode.json` zusammenführen (erzwungen, Vorgabe, Plugins) |
| `jsonc.go` | JSON mit Kommentaren lesen und an Ort und Stelle ändern |
| `manifest.go` | Manifest, Signatur, Quellen, Dateien mit Prüfsumme laden |
| `install.go` | CLI, Desktop-App, das Programm selbst, Zeitplan, Mitteilungen |
| `system.go` | Pfade, Einstellungen, Gedächtnis, Sperre, Abfragen an opencode |
| `keys.go` | die öffentlichen Schlüssel, denen das Programm traut |
| `channels/` | die Manifeste `stable` und `beta` mit ihren Signaturen |
