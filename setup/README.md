# brain-setup

Richtet opencode auf einem Gerät (macOS, Windows) komplett ein und bringt es auf Wunsch auf
den aktuellen Stand:

- fragt ab, was nur dieses Gerät hat – Adressen von LLM-Router und PII-Dienst, API-Schlüssel,
  Nutzerschlüssel – und legt es **nur lokal** ab;
- holt alles andere zentral aus einem signierten Manifest (GitHub oder lokaler Update-Server):
  Modelle, Liste der Plugins, Versionen;
- lädt und installiert opencode CLI und Desktop-App;
- legt die `opencode.json` an bzw. führt sie zusammen (Eigenes des Nutzers bleibt).

`brain-setup` läuft **nur, wenn es aufgerufen wird**: kein Zeitplan, kein Hintergrunddienst,
keine Aktion von selbst.

Wie alles zusammenhängt – Ablauf, Zusammenführen, Manifest, Signatur, Quellen, Grenzen – steht
in [`docs/setup.md`](../docs/setup.md); hier steht die Bedienung.

## Einrichten

```sh
# macOS
curl -fsSL https://raw.githubusercontent.com/alexioklini/opencode4brain/main/setup/install.sh | sh
```

```powershell
# Windows
irm https://raw.githubusercontent.com/alexioklini/opencode4brain/main/setup/install.ps1 | iex
```

Das Programm fragt der Reihe nach (Schlüssel werden beim Tippen nicht angezeigt), prüft die
Eingaben sofort gegen die Dienste und installiert dann:

```
Adresse des LLM-Routers (z. B. https://router.example/v1):
API-Schlüssel für den LLM-Router:
Adresse des PII-Dienstes (z. B. https://pii.example):
Persönlicher Nutzerschlüssel für den PII-Dienst:
```

Mit lokalem Update-Server und Kanal: `… | sh -s -- --source http://updates.example/brain --channel beta`.
Ohne Desktop-App: `--no-desktop`.

## Befehle

| Befehl | |
|---|---|
| `brain-setup install` | komplette Einrichtung: Zugangsdaten abfragen, CLI und Desktop-App installieren, `opencode.json` anlegen, Ergebnis prüfen |
| `brain-setup update` | bringt alles auf den aktuellen Stand; fragt nur nach Zugangsdaten, die fehlen. Während einer Sitzung bleibt liegen, was sie unterbräche (`--force`: nicht) |
| `brain-setup check` | zeigt, was vom aktuellen Stand abweicht; ändert nichts (Rückgabe 2 bei Abweichung) |
| `brain-setup doctor` | `check`, dazu Programme, `opencode.json`, Zugangsdaten, Dienst, Router und PII-Dienst samt Schlüsseln; ändert nichts |
| `brain-setup credentials` | fragt Adressen und Schlüssel neu ab und startet den Dienst neu |
| `brain-setup uninstall` | entfernt `~/.brain-setup`; opencode, Konfiguration und Zugangsdaten bleiben |
| `brain-setup mirror <Ordner>` | Manifest und alle Dateien für einen lokalen Update-Server |

Das Programm liegt nach der Einrichtung in `~/.brain-setup/brain-setup` (Windows:
`brain-setup.exe`). Protokoll: `~/.brain-setup/log.txt` (ohne Zugangsdaten). Sicherungen der
Konfiguration: `opencode.json.vor-setup-<Stand>-<Zeit>` neben der Datei (die letzten fünf).

## Einen neuen Stand bereitstellen

`setup/channels/<Kanal>.json` ändern (Plugin-Tag, opencode-Version mit Adressen und
Prüfsummen, Modelle, abzufragende Zugangsdaten), dann:

```sh
node setup/build.mjs --sign beta      # Stand +1, signiert
git commit -am "…" && git push        # ein Gerät bekommt ihn beim nächsten »brain-setup update«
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
| `credentials.go` | Zugangsdaten abfragen, ablegen und gegen die Dienste prüfen |
| `tty_unix.go`, `tty_windows.go` | Eingabe eines Schlüssels nicht anzeigen |
| `apply.go` | ein Lauf: vergleichen, ändern, Neustart, Zurücknehmen |
| `merge.go` | `opencode.json` zusammenführen (erzwungen, Vorgabe, Plugins) |
| `jsonc.go` | JSON mit Kommentaren lesen und an Ort und Stelle ändern |
| `manifest.go` | Manifest, Signatur, Quellen, Dateien mit Prüfsumme laden |
| `install.go` | CLI, Desktop-App, das Programm selbst |
| `system.go` | Pfade, Einstellungen, Gedächtnis, Sperre, Abfragen an opencode |
| `keys.go` | die öffentlichen Schlüssel, denen das Programm traut |
| `channels/` | die Manifeste `stable` und `beta` mit ihren Signaturen |
