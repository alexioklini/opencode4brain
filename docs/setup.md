# Geräte auf dem Soll-Stand halten: `brain-setup`

Stand: 30.11.2026 · `brain-setup` 0.1.0 · macOS und Windows · opencode 2.4.3

`brain-setup` ist ein kleines Programm, das auf jedem Gerät im Nutzerkonto läuft. Es holt einen
signierten **Soll-Stand** (das Manifest) von GitHub oder einem lokalen Update-Server und sorgt
dafür, dass das Gerät ihm entspricht: opencode CLI und Desktop-App in der gewollten Version,
die Plugins, und eine `opencode.json`, in der der verwaltete Teil aktuell ist und alles, was
der Nutzer selbst eingestellt hat, stehen bleibt.

Kurzfassung in einem Satz: **Was auf den Geräten laufen soll, steht in einer signierten Datei;
`brain-setup` vergleicht alle vier Stunden und ändert nur, was abweicht – und nur, wenn gerade
keine Sitzung läuft.**

Der Quelltext liegt unter [`setup/`](../setup/) (Go, keine fremden Pakete), die Kurzfassung
für die Bedienung in [`setup/README.md`](../setup/README.md).

## 1. Aufbau

| Teil | Wo | Aufgabe |
|---|---|---|
| Programm | `~/.brain-setup/brain-setup` (Windows: `brain-setup.exe`) | vergleicht und stellt her |
| Einstellungen des Geräts | `~/.brain-setup/settings.json` | Quellen, Kanal, ob die Desktop-App dazugehört |
| Gedächtnis | `~/.brain-setup/state.json` | zuletzt angenommener Stand, selbst geschriebene Vorgaben, verwaltete Plugins, letzter Lauf |
| Protokoll | `~/.brain-setup/log.txt` | jede Zeile jedes ändernden Laufs (ab 1 MB: `log.old.txt`) |
| Zeitplan | macOS: LaunchAgent `dev.opencode4brain.setup`; Windows: Aufgabe `brain-setup` | `brain-setup apply --notify` bei der Anmeldung (macOS) und alle vier Stunden |
| Manifest | `setup/channels/<Kanal>.json` und `.json.sig` | der Soll-Stand je Kanal, signiert |

Administratorrechte braucht nichts davon: alles liegt im Nutzerprofil. Einzige Ausnahme ist
die Desktop-App unter macOS, wenn sie in `/Applications` liegt und der Nutzer dort nicht
schreiben darf – dann meldet `brain-setup` das, statt sie zu ersetzen. Eine neu installierte
App kommt in diesem Fall nach `~/Applications`.

## 2. Befehle

```
brain-setup check        zeigt, was abweicht, und ändert nichts
brain-setup apply        stellt den Soll-Stand her (--force: wartet nicht auf laufende Sitzungen)
brain-setup doctor       check, dazu: Programm, Zeitplan, Dateien, Dienst, PII-Dienst, Router
brain-setup install      richtet das Gerät ein (--source …, --channel …, --no-desktop)
brain-setup uninstall    entfernt Zeitplan und brain-setup; opencode und Konfiguration bleiben
brain-setup mirror DIR   legt Manifest und alle Dateien für einen lokalen Update-Server ab
```

| Rückgabe | Bedeutung |
|---|---|
| 0 | in Ordnung |
| 1 | Fehler (steht in der Ausgabe mit ✗) |
| 2 | `check`: das Gerät weicht ab |
| 3 | `apply`: ein Update wartet (laufende Sitzung, offene Desktop-App, Wartezeit nach einem Fehlschlag) |

## 3. Erste Einrichtung eines Geräts

macOS:

```sh
curl -fsSL https://raw.githubusercontent.com/alexioklini/opencode4brain/main/setup/install.sh | sh
```

Windows (PowerShell, ohne Administratorrechte):

```powershell
irm https://raw.githubusercontent.com/alexioklini/opencode4brain/main/setup/install.ps1 | iex
```

Beide Skripte laden das Programm, prüfen seine Prüfsumme und rufen `brain-setup install` auf.
Das legt das Programm nach `~/.brain-setup`, macht den ersten Lauf und richtet danach den
Zeitplan ein. Argumente gehen an `install` weiter, zum Beispiel
`… | sh -s -- --source http://updates.example/brain --channel beta`.

**Vorher** müssen im Konfigurationsordner von opencode (`~/.config/opencode`, unter Windows
`C:\Users\<Name>\.config\opencode`) die Dateien liegen, die nur dieser Nutzer hat:

| Datei | Inhalt |
|---|---|
| `nutzer.key` | der Schlüssel des Nutzers beim PII-Dienst |
| `llmrouter.key` | der API-Schlüssel des Routers |
| `llmrouter.url`, `piivault.url` | die Adressen der beiden Dienste |

Fehlt eine davon, installiert `brain-setup` die Programme, schreibt aber **keine**
`opencode.json` und sagt, was fehlt: eine Konfiguration, die auf eine fehlende Datei verweist,
könnte opencode nicht lesen. Sobald die Dateien da sind, holt der nächste Lauf es nach. Die
beiden Adressen kann ein Manifest auch selbst mitbringen (`config.files`, siehe Abschnitt 6);
im öffentlichen Manifest stehen sie nicht.

## 4. Was ein Lauf tut

1. **Manifest holen.** Die Quellen werden in ihrer Reihenfolge gefragt; die erste, die ein
   gültig signiertes Manifest des verlangten Kanals liefert, das nicht älter ist als der schon
   angenommene Stand, gilt. Ohne gültiges Manifest wird nichts geändert.
2. **Sich selbst aktualisieren**, wenn das Manifest eine neuere Version von `brain-setup`
   nennt, und mit ihr neu beginnen.
3. **opencode CLI**: Weicht die Version in `~/.opencode/bin` ab, wird das Archiv der
   Veröffentlichung geladen, gegen die Prüfsumme des Manifests geprüft und das Programm
   ersetzt. Bei einer Neuinstallation kommt `~/.opencode/bin` in den Suchpfad (`.zshrc` oder
   `.bashrc`, unter Windows die Nutzervariable `Path`).
4. **Desktop-App**: Fehlt sie oder ist sie älter als verlangt, wird sie installiert – unter
   macOS wird die gezippte App entpackt und getauscht, unter Windows läuft der Installer ohne
   Rückfragen (`/S`). Eine **neuere** App bleibt, denn sie aktualisiert sich auch selbst.
   Läuft die App gerade, wartet der Schritt bis zum nächsten Lauf.
5. **Konfiguration** zusammenführen (Abschnitt 5), vorher eine Sicherung
   `opencode.json.vor-setup-<Stand>-<Zeit>` daneben; die jüngsten fünf bleiben, ältere eigene
   Sicherungen des Nutzers werden nie angefasst.
6. **Dienst neu starten und warten**, bis er jedes verlangte Plugin als geladen meldet
   (`opencode api plugin.list`, Zustand `active`). Meldet er eines als fehlgeschlagen oder
   läuft die Wartezeit ab (`readyTimeoutSeconds`, sonst 10 Minuten), wird die Sicherung
   **zurückgespielt**, der Dienst nochmals neu gestartet und der Fehlschlag gemeldet. Dasselbe
   Manifest wird dann sechs Stunden lang nicht erneut versucht (außer mit `--force`).

**Wann gewartet wird.** Ein Tausch der CLI und jede Änderung der `opencode.json` ziehen einen
Neustart des Dienstes nach sich. Solange der Dienst eine laufende Sitzung meldet
(`opencode api session.active`), bleibt deshalb beides liegen; der Nutzer bekommt einmal am
Tag eine Mitteilung. Ein `deadline` im Manifest (Datum) oder `--force` beendet das Warten.

**Ohne Schutz in der Ladezeit.** Zwischen Neustart und geladenem Plugin (am Mac rund
20 Sekunden, unter Windows auch Minuten) läuft opencode ohne PII-Schutz. `brain-setup` meldet
»fertig« erst, wenn die Plugins geladen sind; verhindern kann es eine Eingabe in dieser Zeit
nicht.

## 5. Wie die `opencode.json` zusammengeführt wird

Die Datei wird nicht neu geschrieben, sondern **an Ort und Stelle** geändert: Ersetzt werden
nur die Zeichen des Werts, um den es geht. Kommentare, Reihenfolge der Schlüssel, Einrückung
und Zeilenenden bleiben, wie der Nutzer sie geschrieben hat. Ein Wert, der inhaltlich schon
stimmt, wird nicht angefasst – ein Lauf ohne Abweichung lässt die Datei Byte für Byte.

| Art | Im Manifest | Verhalten |
|---|---|---|
| Erzwungen | `settings` ohne `mode` (heute `$schema`, `provider.llmrouter`) | wird immer auf den Soll-Stand gesetzt, als Ganzes: ein Modell, das dort nicht mehr steht, verschwindet |
| Vorgabe | `settings` mit `"mode": "default"` (heute `model`, `small_model`) | wird gesetzt, wenn nichts dasteht, und folgt dem Manifest, solange der Wert noch der ist, den `brain-setup` zuletzt geschrieben hat. Hat der Nutzer ihn geändert, bleibt seiner |
| Plugins | `plugins` | ein Eintrag wird am Paket **ohne Version** erkannt (`…opencode4brain.git`, `…opencode4brain.git::path:wiki`) und samt Optionen ersetzt; fehlt er, kommt er ans Ende. Doppelte Einträge desselben Plugins gehen, ebenso ein Plugin, das aus dem Manifest verschwindet |
| Alles andere | – | wird nie angefasst: weitere Provider, MCP-Server, Tasten, Berechtigungen, eigene Plugins |

Die Optionen der beiden Plugins gehören zum erzwungenen Teil, auch `localModels`: Welche
Modelle Klartext sehen dürfen, soll kein Gerät für sich anders regeln.

**Kaputte Datei.** Ist die vorhandene `opencode.json` kein gültiges JSON (das fehlende Komma
vom 29.11.2026), lädt opencode ohne jede Meldung kein Plugin. `brain-setup` ändert eine solche
Datei nicht, nennt aber Zeile und Spalte und meldet es dem Nutzer.

Gibt es nur eine `opencode.jsonc`, wird diese bearbeitet.

## 6. Das Manifest

```json
{
  "schema": 1,
  "serial": 1,
  "channel": "stable",
  "deadline": "2026-12-15",
  "setup":    { "version": "0.1.0", "files": { "darwin-arm64": { "file": "…", "url": "…", "sha256": "…" } } },
  "opencode": { "version": "2.4.3", "policy": "exact",   "files": { … } },
  "desktop":  { "version": "2.4.3", "policy": "minimum", "files": { … } },
  "config": {
    "settings": [
      { "path": "/model", "value": "llmrouter/rhapsody-4.1", "mode": "default" },
      { "path": "/provider/llmrouter", "value": { … } }
    ],
    "plugins": [ { "package": "git+https://…#v0.12.1", "options": { … } }, "git+https://…#wiki-v1.7.0::path:wiki" ],
    "requiredFiles": ["llmrouter.url", "llmrouter.key", "piivault.url", "nutzer.key"],
    "files": { "piivault.url": "http://…" }
  },
  "readyTimeoutSeconds": 900,
  "checks": [ { "name": "PII-Dienst", "urlFile": "piivault.url", "path": "/health" } ]
}
```

| Feld | Bedeutung |
|---|---|
| `serial` | steigt mit jeder Veröffentlichung. Ein Gerät nimmt nie einen kleineren Stand an als den, den es schon hatte – auch **zurückrollen** heißt: neuer Stand mit höherer Nummer, der die alten Versionen nennt |
| `policy` | `exact`: genau diese Version; `minimum`: mindestens diese |
| `files` je Plattform | `darwin-arm64`, `darwin-x64`, `windows-x64`, `windows-arm64`; `file` ist der Name im Spiegel, `url` die Herkunft, `sha256` die Prüfsumme |
| `path` | JSON-Zeiger in der `opencode.json` (`/provider/llmrouter`) |
| `requiredFiles` | Dateien im Konfigurationsordner, ohne die keine `opencode.json` geschrieben wird |
| `config.files` | Dateien mit festem Inhalt für alle Geräte (Adressen); nicht für Schlüssel |
| `deadline` | ab diesem Tag wird nicht mehr auf laufende Sitzungen gewartet |
| `checks` | was `doctor` anfragt: Adresse aus der genannten Datei plus `path` |

**Signatur.** Neben jedem Manifest liegt `<Kanal>.json.sig`, eine Ed25519-Signatur über genau
diese Bytes. Der öffentliche Schlüssel ist ins Programm eingebaut (`setup/keys.go`, eine Liste,
damit ein Schlüssel gewechselt werden kann). Das ist der Kern der Sicherheit: Wer das Manifest
ändern könnte, bestimmte sonst auf allen Geräten, welches Programm läuft und wohin `vaultURL`
zeigt. Weil die Prüfsummen aller Dateien im signierten Manifest stehen, ist gleichgültig, wer
die Dateien ausliefert.

Der **geheime Schlüssel** liegt nicht im Repository, sondern in
`~/.config/opencode4brain/setup-signing.key` auf dem Rechner, der veröffentlicht. Geht er
verloren, kann kein Gerät mehr aktualisiert werden, bis ein neues Programm von Hand verteilt
ist – er gehört in eine Sicherung.

## 7. Quellen: GitHub und lokaler Update-Server

Eine Quelle ist eine Adresse (`https://…`, `http://…`), ein Ordner oder eine Freigabe. Unter
ihr liegen `<Kanal>.json`, `<Kanal>.json.sig` und, bei einem Spiegel, `files/<Datei>`.

- **GitHub** (Voreinstellung): Manifest aus
  `raw.githubusercontent.com/alexioklini/opencode4brain/main/setup/channels`, Dateien von den
  Veröffentlichungen (`setup-v…` hier, `v2.4.3` bei opencode).
- **Lokaler Update-Server**: jeder Webserver oder jede Freigabe, die einen Ordner ausliefert.
  `brain-setup mirror <Ordner>` füllt ihn mit dem Manifest und allen Dateien (`--platform
  windows-x64` begrenzt auf einzelne Plattformen; alles zusammen sind rund 1,7 GB). Auf dem
  Gerät: `brain-setup install --source http://updates.example/brain`. GitHub bleibt als
  Rückfall dahinter, außer mit `--no-github`.

Dateien werden zuerst im Spiegel gesucht, dann an ihrer Herkunft. Die Plugins selbst holt
opencode weiterhin von der Adresse, die im Manifest steht (heute GitHub).

**Kanäle.** `stable` und `beta` sind zwei Manifeste. Ein neuer Stand geht zuerst nach `beta`
(eigene Geräte: `--channel beta`), danach nach `stable`.

## 8. Veröffentlichen

```sh
node setup/build.mjs                    # vier Programme nach release/setup/
node setup/build.mjs --publish beta     # dazu: neue Version in channels/beta.json, Stand +1, signiert
node setup/build.mjs --sign stable      # nach einer Änderung von Hand: Stand +1, signiert
```

- **Neue Plugin-Version oder neue opencode-Version ausrollen:** die Stelle in
  `setup/channels/<Kanal>.json` ändern (Tag des Plugins; Version, Adressen und Prüfsummen aus
  `SHA256SUMS` der opencode-Veröffentlichung), `--sign <Kanal>`, committen, pushen. Die Geräte
  folgen beim nächsten Lauf.
- **Neue Version von `brain-setup`:** `setup/version.txt` erhöhen, `--publish`, committen,
  Tag `setup-v<Version>`, pushen, dann die vier Dateien aus `release/setup/` an die
  Veröffentlichung hängen. Der Bau ist wiederholbar (gleicher Quelltext, gleiche Go-Version,
  gleiche Datei), die Prüfsummen im Manifest und in den beiden Installationsskripten stammen
  aus demselben Lauf.

Tests: `cd setup && go test .` – das Zusammenführen an Beispielen und ganze Läufe gegen ein
Gerät in einem temporären Ordner mit einem nachgestellten opencode (Erstinstallation, Warten
bei laufender Sitzung, Zurücknehmen, gefälschtes und veraltetes Manifest, falsche Prüfsumme,
kaputte Datei, Desktop-App, Spiegel).

## 9. Grenzen und Offenes

Erprobt am 30.11.2026 am Mac mit echtem opencode 2.4.3 in einem eigenen Benutzerordner
(eigener Dienst auf eigenem Port): CLI aus der Veröffentlichung installiert, eine vorhandene
`opencode.json` mit Kommentar und eigenen Einstellungen zusammengeführt, Dienst neu gestartet,
beide Plugins nach 13 Sekunden geladen; ein anstehendes Update wartete während einer laufenden
Sitzung und kam danach; ein Dienst, der nicht starten konnte, führte zum Zurückspielen der
Sicherung. Auf einem Gerät im Alltag eingerichtet ist `brain-setup` noch nicht.

- **Windows ist unerprobt.** Das Programm wird für Windows gebaut, gelaufen ist es dort noch
  nicht. Betroffen sind vor allem: die Version der Desktop-App aus der Registrierung, der
  stille Installer, die Aufgabenplanung (ohne Lauf bei der Anmeldung, und das Fenster des
  Programms blitzt bei jedem Lauf kurz auf), die Mitteilung an den Nutzer.
- **Neustart, wenn die Desktop-App den Dienst gestartet hat.** Läuft die Desktop-App, gehört
  ihr der Hintergrunddienst (sie startet ihn mit ihrer eigenen, mitgelieferten CLI). Ob
  `opencode service restart` aus einem geplanten Lauf dann sauber übernimmt, ist nur für den
  Dienst erprobt, den die CLI selbst gestartet hat.
- **Die Desktop-App aktualisiert sich selbst** und kann der festgelegten CLI vorauslaufen;
  deshalb gilt für sie »mindestens«, nicht »genau«.
- **Schlüssel verteilt `brain-setup` nicht.** `nutzer.key` und `llmrouter.key` müssen auf
  anderem Weg aufs Gerät.
- **Keine Rückmeldung an eine Zentrale.** Welches Gerät auf welchem Stand ist, steht nur auf
  dem Gerät (`brain-setup check`, `state.json`, `log.txt`).
- **Nicht signiert für Gatekeeper und SmartScreen.** Die Installationsskripte laden das
  Programm ohne Browser, dabei entsteht keine Quarantäne-Markierung; wer die Datei im Browser
  lädt, bekommt die Warnung des Systems.
- **Plugins über einen Zweig statt eines Tags** aktualisiert opencode nicht von selbst (Test
  vom 30.11.2026); das Manifest nennt deshalb immer einen Tag.
