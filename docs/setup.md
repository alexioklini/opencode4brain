# opencode einrichten und aktuell halten: `brain-setup`

Stand: 01.12.2026 · `brain-setup` 0.2.0 · macOS und Windows · opencode 2.4.3

`brain-setup` ist ein kleines Programm, das ein Gerät **komplett einrichtet** und es später
**auf Aufruf** auf den aktuellen Stand bringt:

- Es **fragt ab**, was nur dieses Gerät bzw. dieser Nutzer hat und was nicht zentral liegen
  soll: Adressen von LLM-Router und PII-Dienst, API-Schlüssel, Nutzerschlüssel. Diese Werte
  bleiben auf dem Gerät.
- Es **holt zentral**, was für alle gleich ist: ein signiertes Manifest (GitHub oder lokaler
  Update-Server) mit den Modellen, der Liste der Plugins und den Versionen von opencode.
- Es **lädt und installiert** opencode CLI und Desktop-App.
- Es **legt die `opencode.json` an** bzw. führt eine vorhandene zusammen: der verwaltete Teil
  wird aktuell, alles, was der Nutzer selbst eingestellt hat, bleibt.
- `doctor` prüft das Ergebnis, `update` bringt ein eingerichtetes Gerät auf den aktuellen Stand.

**Es gibt keinen Zeitplan und keine Aktion von selbst.** `brain-setup` tut nur etwas, wenn es
aufgerufen wird; es richtet keinen Hintergrunddienst, keinen LaunchAgent und keine geplante
Aufgabe ein. (Version 0.1.0 lief alle vier Stunden von selbst; das ist seit 0.2.0 entfernt.)

Der Quelltext liegt unter [`setup/`](../setup/) (Go, keine fremden Pakete), die Kurzfassung
für die Bedienung in [`setup/README.md`](../setup/README.md).

## 1. Aufbau

| Teil | Wo | Aufgabe |
|---|---|---|
| Programm | `~/.brain-setup/brain-setup` (Windows: `brain-setup.exe`) | einrichten, prüfen, aktualisieren |
| Einstellungen des Geräts | `~/.brain-setup/settings.json` | Quellen, Kanal, ob die Desktop-App dazugehört |
| Gedächtnis | `~/.brain-setup/state.json` | zuletzt angenommener Stand, selbst geschriebene Vorgaben, verwaltete Plugins, letzter Lauf |
| Protokoll | `~/.brain-setup/log.txt` | jede Zeile jedes ändernden Laufs, ohne Zugangsdaten (ab 1 MB: `log.old.txt`) |
| Zugangsdaten | je eine Datei in `~/.config/opencode` (`llmrouter.url`, `llmrouter.key`, `piivault.url`, `nutzer.key`), nur für den Nutzer lesbar | was nur dieses Gerät hat; die `opencode.json` verweist mit `{file:…}` darauf |
| Manifest | `setup/channels/<Kanal>.json` und `.json.sig` | der zentrale Stand je Kanal, signiert |

Administratorrechte braucht nichts davon: alles liegt im Nutzerprofil. Einzige Ausnahme ist
die Desktop-App unter macOS, wenn sie in `/Applications` liegt und der Nutzer dort nicht
schreiben darf – dann meldet `brain-setup` das, statt sie zu ersetzen. Eine neu installierte
App kommt in diesem Fall nach `~/Applications`.

## 2. Befehle

```
brain-setup install      komplette Einrichtung (--source …, --channel …, --no-desktop)
brain-setup update       bringt alles auf den aktuellen Stand (--force: auch während einer Sitzung)
brain-setup check        zeigt, was abweicht, und ändert nichts
brain-setup doctor       check, dazu: Programme, opencode.json, Zugangsdaten, Dienst, Router, PII-Dienst
brain-setup credentials  fragt Adressen und Schlüssel neu ab
brain-setup uninstall    entfernt brain-setup; opencode, Konfiguration und Zugangsdaten bleiben
brain-setup mirror DIR   legt Manifest und alle Dateien für einen lokalen Update-Server ab
```

`apply` ist ein zweiter Name für `update`.

| Rückgabe | Bedeutung |
|---|---|
| 0 | in Ordnung |
| 1 | Fehler (steht in der Ausgabe mit ✗) |
| 2 | `check`: das Gerät weicht ab |
| 3 | `update`: nicht alles eingespielt (laufende Sitzung, offene Desktop-App) – später erneut aufrufen |

## 3. Einrichtung eines Geräts

macOS:

```sh
curl -fsSL https://raw.githubusercontent.com/alexioklini/opencode4brain/main/setup/install.sh | sh
```

Windows (PowerShell, ohne Administratorrechte):

```powershell
irm https://raw.githubusercontent.com/alexioklini/opencode4brain/main/setup/install.ps1 | iex
```

Beide Skripte laden das Programm, prüfen seine Prüfsumme und rufen `brain-setup install` auf.
Argumente gehen an `install` weiter, zum Beispiel
`… | sh -s -- --source http://updates.example/brain --channel beta`.

`install` tut der Reihe nach:

1. Das Programm kommt nach `~/.brain-setup`, Quellen und Kanal werden gemerkt.
2. Das Manifest wird geholt und geprüft; nennt es eine neuere Version von `brain-setup`, wird
   erst diese geladen und mit ihr neu begonnen.
3. **Die Zugangsdaten werden abgefragt** – welche, steht im Manifest (`config.credentials`),
   heute:

   | Frage | Datei | |
   |---|---|---|
   | Adresse des LLM-Routers | `llmrouter.url` | mit `/v1` am Ende |
   | API-Schlüssel für den LLM-Router | `llmrouter.key` | Eingabe wird nicht angezeigt |
   | Adresse des PII-Dienstes | `piivault.url` | |
   | Persönlicher Nutzerschlüssel für den PII-Dienst | `nutzer.key` | Eingabe wird nicht angezeigt |

   Ist ein Wert schon da, behält die Eingabetaste allein ihn. Eine Adresse muss mit `http://`
   oder `https://` beginnen. Jeder Wert liegt in einer eigenen Datei, die nur der Nutzer lesen
   kann; er wird weder ausgegeben noch protokolliert und steht nie im Manifest.
4. **Die Eingaben werden sofort geprüft** (`checks` im Manifest): Router und PII-Dienst werden
   mit Adresse und Schlüssel angefragt. Ist etwas nicht erreichbar oder wird ein Schlüssel
   abgelehnt, sagt das Programm, was, und bietet an, die Zugangsdaten noch einmal einzugeben.
5. opencode CLI und Desktop-App werden geladen und installiert, die `opencode.json` wird
   angelegt, der Dienst gestartet und gewartet, bis die Plugins geladen sind (Abschnitt 4).
6. Zum Schluss läuft `doctor` und zeigt den Zustand.

Auf einem Gerät, auf dem opencode schon eingerichtet ist, tut `install` dasselbe und ändert
nur, was abweicht: vorhandene Zugangsdaten bleiben mit der Eingabetaste, eine vorhandene
`opencode.json` wird zusammengeführt (Abschnitt 5).

**Ohne Terminal** (Aufruf aus einem Skript ohne Eingabe) wird nichts gefragt. Fehlen dann
Zugangsdaten, werden die Programme installiert, aber **keine** `opencode.json` geschrieben:
eine Konfiguration, die auf eine fehlende Datei verweist, könnte opencode nicht lesen.
`brain-setup credentials` oder der nächste `update` im Terminal holt es nach. Die Dateien
können auch auf anderem Weg in den Konfigurationsordner gelegt werden.

**Zugangsdaten später ändern:** `brain-setup credentials` fragt alle neu ab, prüft sie und
startet den Dienst neu, damit opencode sie liest. Läuft gerade eine Sitzung, wird nicht
gefragt (außer mit `--force`).

## 4. Was ein Lauf tut (`install`, `update`)

1. **Manifest holen.** Die Quellen werden in ihrer Reihenfolge gefragt; die erste, die ein
   gültig signiertes Manifest des verlangten Kanals liefert, das nicht älter ist als der schon
   angenommene Stand, gilt. Ohne gültiges Manifest wird nichts geändert.
2. **Sich selbst aktualisieren**, wenn das Manifest eine neuere Version von `brain-setup`
   nennt, und mit ihr neu beginnen.
3. **Fehlende Zugangsdaten abfragen** (`update` fragt nur, was fehlt; `install` alles).
4. **opencode CLI**: Weicht die Version in `~/.opencode/bin` ab, wird das Archiv der
   Veröffentlichung geladen, gegen die Prüfsumme des Manifests geprüft und das Programm
   ersetzt. Bei einer Neuinstallation kommt `~/.opencode/bin` in den Suchpfad (`.zshrc` oder
   `.bashrc`, unter Windows die Nutzervariable `Path`).
5. **Desktop-App**: Fehlt sie oder ist sie älter als verlangt, wird sie installiert – unter
   macOS wird die gezippte App entpackt und getauscht, unter Windows läuft der Installer ohne
   Rückfragen (`/S`). Eine **neuere** App bleibt, denn sie aktualisiert sich auch selbst.
   Ist die App gerade geöffnet, bleibt der Schritt liegen: App schließen, `update` erneut.
6. **Konfiguration** zusammenführen (Abschnitt 5), vorher eine Sicherung
   `opencode.json.vor-setup-<Stand>-<Zeit>` daneben; die jüngsten fünf bleiben, ältere eigene
   Sicherungen des Nutzers werden nie angefasst.
7. **Dienst neu starten und warten**, bis er jedes verlangte Plugin als geladen meldet
   (`opencode api plugin.list`, Zustand `active`). Meldet er eines als fehlgeschlagen oder
   läuft die Wartezeit ab (`readyTimeoutSeconds`, sonst 10 Minuten), wird die Sicherung
   **zurückgespielt**, der Dienst nochmals neu gestartet und der Fehlschlag gemeldet.

**Laufende Sitzung.** Ein Tausch der CLI und jede Änderung der `opencode.json` ziehen einen
Neustart des Dienstes nach sich. Solange der Dienst eine laufende Sitzung meldet
(`opencode api session.active`), lässt `update` deshalb beides liegen, sagt das und endet mit
Rückgabe 3; nachgeholt wird es erst beim nächsten Aufruf. `--force` oder ein `deadline` im
Manifest (Datum) übergeht die Sitzung.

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
Datei nicht, nennt aber Zeile und Spalte.

Gibt es nur eine `opencode.jsonc`, wird diese bearbeitet.
## 6. Das Manifest

```json
{
  "schema": 2,
  "serial": 2,
  "channel": "stable",
  "setup":    { "version": "0.2.0", "files": { "darwin-arm64": { "file": "…", "url": "…", "sha256": "…" } } },
  "opencode": { "version": "2.4.3", "policy": "exact",   "files": { … } },
  "desktop":  { "version": "2.4.3", "policy": "minimum", "files": { … } },
  "config": {
    "settings": [
      { "path": "/model", "value": "llmrouter/rhapsody-4.1", "mode": "default" },
      { "path": "/provider/llmrouter", "value": { … } }
    ],
    "plugins": [ { "package": "git+https://…#v0.12.1", "options": { … } }, "git+https://…#wiki-v1.7.0::path:wiki" ],
    "credentials": [
      { "file": "llmrouter.url", "label": "Adresse des LLM-Routers", "example": "https://router.example/v1" },
      { "file": "llmrouter.key", "label": "API-Schlüssel für den LLM-Router", "secret": true }
    ]
  },
  "readyTimeoutSeconds": 900,
  "checks": [
    { "name": "LLM-Router", "urlFile": "llmrouter.url", "path": "/models", "keyFile": "llmrouter.key" },
    { "name": "PII-Dienst", "urlFile": "piivault.url", "path": "/health" }
  ]
}
```

| Feld | Bedeutung |
|---|---|
| `schema` | Format des Manifests, heute 2. Ein Programm, das das Format nicht kennt, aktualisiert nur sich selbst |
| `serial` | steigt mit jeder Veröffentlichung. Ein Gerät nimmt nie einen kleineren Stand an als den, den es schon hatte – auch **zurückrollen** heißt: neuer Stand mit höherer Nummer, der die alten Versionen nennt |
| `policy` | `exact`: genau diese Version; `minimum`: mindestens diese |
| `files` je Plattform | `darwin-arm64`, `darwin-x64`, `windows-x64`, `windows-arm64`; `file` ist der Name im Spiegel, `url` die Herkunft, `sha256` die Prüfsumme |
| `path` | JSON-Zeiger in der `opencode.json` (`/provider/llmrouter`) |
| `config.credentials` | was abgefragt wird: `file` (Datei im Konfigurationsordner; endet sie auf `.url`, wird eine Adresse verlangt), `label` (die Frage), `secret` (Eingabe nicht anzeigen), `example`. Ohne diese Dateien wird keine `opencode.json` geschrieben. Das Manifest enthält nur die Fragen, nie die Werte |
| `config.files` | Dateien mit festem Inhalt für alle Geräte; im öffentlichen Manifest unbenutzt und nie für Schlüssel |
| `deadline` | ab diesem Tag übergeht `update` eine laufende Sitzung |
| `checks` | Dienste, die erreichbar sein müssen: Adresse aus `urlFile` plus `path`; mit `keyFile` wird der Schlüssel mitgeschickt und muss angenommen werden. Geprüft nach der Eingabe der Zugangsdaten und von `doctor` |

**Zentral und lokal.** Im Manifest steht, was für alle gilt: Modelle samt Kosten und Grenzen
(`provider.llmrouter`), Vorgabe-Modelle, die Plugins mit Version und Optionen, die Versionen
von opencode. Adressen und Schlüssel stehen dort nicht; `provider.llmrouter` und die
Plugin-Optionen verweisen mit `{file:llmrouter.url}`, `{file:nutzer.key}` usw. auf die
lokalen Dateien.

**Signatur.** Neben jedem Manifest liegt `<Kanal>.json.sig`, eine Ed25519-Signatur über genau
diese Bytes. Der öffentliche Schlüssel ist ins Programm eingebaut (`setup/keys.go`, eine Liste,
damit ein Schlüssel gewechselt werden kann). Das ist der Kern der Sicherheit: Wer das Manifest
ändern könnte, bestimmte sonst, welches Programm installiert wird und welche Plugins laufen.
Weil die Prüfsummen aller Dateien im signierten Manifest stehen, ist gleichgültig, wer die
Dateien ausliefert.

Der **geheime Schlüssel** liegt nicht im Repository, sondern in
`~/.config/opencode4brain/setup-signing.key` auf dem Rechner, der veröffentlicht. Geht er
verloren, nimmt kein Gerät mehr einen neuen Stand an, bis ein neues Programm von Hand verteilt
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

- **Neue Plugin-Version, neue opencode-Version, neue Modelle:** die Stelle in
  `setup/channels/<Kanal>.json` ändern (Tag des Plugins; Version, Adressen und Prüfsummen aus
  `SHA256SUMS` der opencode-Veröffentlichung; `provider.llmrouter`), `--sign <Kanal>`,
  committen, pushen. Ein Gerät bekommt den Stand, wenn dort `brain-setup update` läuft – von
  selbst geschieht nichts.
- **Neue Version von `brain-setup`:** `setup/version.txt` erhöhen, `--publish`, committen,
  Tag `setup-v<Version>`, pushen, dann die vier Dateien aus `release/setup/` an die
  Veröffentlichung hängen. Der Bau ist wiederholbar (gleicher Quelltext, gleiche Go-Version,
  gleiche Datei), die Prüfsummen im Manifest und in den beiden Installationsskripten stammen
  aus demselben Lauf.

Tests: `cd setup && go test .` – das Zusammenführen an Beispielen und ganze Läufe gegen ein
Gerät in einem temporären Ordner mit einem nachgestellten opencode (Einrichtung mit Abfrage
und Prüfung der Zugangsdaten, falsche Adresse, abgelehnter Schlüssel, Schlüssel nicht im
Protokoll, laufende Sitzung, Zurücknehmen, gefälschtes und veraltetes Manifest, falsche
Prüfsumme, kaputte Datei, Desktop-App, Spiegel).

## 9. Grenzen und Offenes

Erprobt am 01.12.2026 am Mac mit echtem opencode 2.4.3 in einem eigenen, leeren
Benutzerordner (eigener Dienst auf eigenem Port), an einem echten Terminal: `install` fragte
die vier Zugangsdaten ab (Schlüssel ohne Anzeige), prüfte sie gegen den echten Router und den
echten PII-Dienst, lud die CLI von GitHub, legte die `opencode.json` an und startete den
Dienst; beide Plugins waren geladen, `doctor` meldete alles in Ordnung. Aus dem Stand vom
30.11.2026 (0.1.0) unverändert erprobt: Zusammenführen einer vorhandenen `opencode.json` mit
Kommentar und eigenen Einstellungen, Liegenlassen während einer laufenden Sitzung,
Zurückspielen nach einem Dienst, der nicht starten konnte. Auf einem Gerät im Alltag
eingerichtet ist `brain-setup` noch nicht.

- **Windows ist unerprobt.** Das Programm wird für Windows gebaut, gelaufen ist es dort noch
  nicht. Betroffen sind vor allem: die Version der Desktop-App aus der Registrierung, der
  stille Installer und die verdeckte Eingabe der Schlüssel (gelingt sie nicht, wird sichtbar
  getippt).
- **Die echte Desktop-App wurde nicht installiert oder getauscht**, nur eine nachgestellte in
  den Tests: auf dem Testrechner lag die App schon in der verlangten Version.
- **Neustart, wenn die Desktop-App den Dienst gestartet hat.** Läuft die Desktop-App, gehört
  ihr der Hintergrunddienst (sie startet ihn mit ihrer eigenen, mitgelieferten CLI). Ob
  `opencode service restart` dann sauber übernimmt, ist nur für den Dienst erprobt, den die
  CLI selbst gestartet hat.
- **Die Desktop-App aktualisiert sich selbst** und kann der festgelegten CLI vorauslaufen;
  deshalb gilt für sie »mindestens«, nicht »genau«.
- **Kein Gerät aktualisiert sich von selbst.** Ein neuer Stand kommt erst an, wenn jemand
  `brain-setup update` aufruft; ob ein Gerät zurückliegt, zeigt dort `brain-setup check`.
  Eine Rückmeldung an eine Zentrale gibt es nicht.
- **`brain-setup` steht nicht im Suchpfad.** Der Aufruf ist `~/.brain-setup/brain-setup update`.
- **Die Zugangsdaten liegen als Klartext-Dateien** im Konfigurationsordner (nur für den Nutzer
  lesbar), nicht im Schlüsselbund: opencode liest sie über `{file:…}` selbst.
- **Nicht signiert für Gatekeeper und SmartScreen.** Die Installationsskripte laden das
  Programm ohne Browser, dabei entsteht keine Quarantäne-Markierung; wer die Datei im Browser
  lädt, bekommt die Warnung des Systems.
- **Plugins über einen Zweig statt eines Tags** aktualisiert opencode nicht von selbst (Test
  vom 30.11.2026); das Manifest nennt deshalb immer einen Tag.
