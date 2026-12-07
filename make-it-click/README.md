# opencode-make-it-click

Der Skill **make-it-click** für opencode (nach
[ajithraghavan/make-it-click](https://github.com/ajithraghavan/make-it-click), MIT): Auf Wunsch
macht das Modell aus einer Erklärung kontrolliertes, einfaches Deutsch (im Stil von Simplified
Technical English), ein Diagramm, eine interaktive HTML-Seite oder ein **Erklärvideo mit
Sprecher**. Nur auf Wunsch („erkläre das verständlich“, „mach ein Diagramm“, „als HTML-Seite“,
„mach ein Erklärvideo“); gewöhnliche Antworten bleiben, wie sie sind.

Eigenes Plugin in diesem Repository, mit eigener Version und eigenen Tags
(`make-it-click-vX.Y.Z`). Bis opencode4brain 0.18.0 steckte es im Haupt-Plugin; seit 0.19.0
nicht mehr.

## Voraussetzungen

- opencode ≥ 2.4.1
- für Videos: **opencode4brain ab 0.8.0** auf demselben Rechner. Die Video-Umgebung baut auf
  dessen Python-Umgebung auf (`~/.config/opencode/python-env`, Windows
  `%APPDATA%\opencode\python-env`): Die Video-Bibliotheken sind Wheels genau für diese Python.
  Fehlt sie, holt das Plugin nichts und schreibt den Grund nach
  `python-env/video/status.json`; der Skill liest die Datei und sagt es dem Nutzer.
- macOS ab 27 auf Apple silicon oder Windows x64; Windows auf ARM nimmt seit 1.0.2 die
  x64-Pakete (Emulation von Windows 11). Auf anderen Systemen tut das Plugin nichts.

## Installation

**A: aus Git**

```sh
opencode plugin add "git+https://github.com/alexioklini/opencode4brain.git#make-it-click-v1.0.0::path:make-it-click"
```

Mit brain-setup kommt der Eintrag aus dem Manifest.

**B: Release-Zip**

`opencode-make-it-click-<version>.zip` aus den
[Releases](https://github.com/alexioklini/opencode4brain/releases) entpacken und im Ordner
`install.sh` (macOS) oder `install.ps1` (Windows) ausführen. Das Skript kopiert das Plugin nach
`~/.config/opencode/plugins/opencode-make-it-click/`. Nur einen der beiden Wege verwenden; steht
in `opencode.json` eine Git-Installation, verschiebt das Plugin den Ordner beim nächsten Start
nach `~/.config/opencode/opencode-make-it-click.local-copy-<Zeit>`.

Danach opencode neu starten (`opencode service restart`, Desktop: Fenster neu laden).

## Was beim Start passiert

1. **Skill:** nach `~/.config/opencode/skills/make-it-click`, mit den Pfaden dieses Rechners
   (Interpreter, Skripte, Stimme, `status.json`; unter Windows mit `/` und, wo nötig, in
   doppelten Anführungszeichen, dazu ein Satz zur Shell: Git Bash oder PowerShell). Die Datei
   `.opencode-make-it-click-version` darin nennt Version, Umgebung und Shell. Eine neuere
   installierte Fassung bleibt; eine Kopie von opencode4brain 0.18.0 (Datei
   `.opencode4brain-version`) wird übernommen und überschrieben.
2. **Warten auf opencode4brain:** solange dessen Einrichtung läuft (im selben Prozess oder über
   die Sperrdatei `python-env/.lock`), danach – oder nach etwa einer Minute, wenn sie nie
   beginnt – weiter mit Schritt 3.
3. **Video-Umgebung** in `python-env/video` (`venv/` aus der Python von opencode4brain mit Manim,
   Piper und ffmpeg, `voice/` mit der Stimme „Thorsten“, `versions.json`, `status.json`). Zwei
   Teile mit eigenen Versionen in [`video/packages.json`](video/packages.json): `libs` (je
   Plattform ein Paket, macOS arm64 etwa 150 MB, Windows x64 etwa 185 MB) und `voice` (etwa
   100 MB, für beide gleich), aus den GitHub-Releases `video-libs-v<version>` und
   `video-voice-v<version>`, gegen ihre SHA-256 geprüft. Nur ein Teil, der älter ist als
   genannt, oder Bibliotheken auf einer anderen Python als der jetzigen von opencode4brain,
   werden neu geholt. Eine von opencode4brain 0.18.0 eingerichtete Umgebung liegt am selben Ort
   und gilt weiter: nichts wird erneut geladen.

Alles läuft im Hintergrund und verzögert den Start von opencode nicht.

## Einstellungen

Als Optionen des Plugins in `opencode.json` oder als Umgebungsvariable:

| Option | Variable | |
|---|---|---|
| `"source": "<Ordner oder URL>"` | `OPENCODE4BRAIN_VIDEO_SOURCE` | Pakete von dort statt von GitHub (Prüfsummen gelten trotzdem) |
| `"enabled": false` | `OPENCODE4BRAIN_VIDEO=off` | weder Skill noch Umgebung |

Entfernen: Plugin austragen, `python-env/video` und `skills/make-it-click` löschen.

## Videos

Alles läuft auf dem Rechner, nichts geht an einen Sprachdienst:
[Manim](https://www.manim.community) zeichnet die Szenen,
[Piper](https://github.com/OHF-Voice/piper1-gpl) spricht mit der deutschen Stimme „Thorsten“
(high, CC0), ffmpeg (aus `imageio-ffmpeg`) fügt Bild, Ton und Untertitel zusammen. Das
Hilfsskript `scripts/video.py` erledigt die Schritte (`voice`, `render [--draft]`,
`build <name>.mp4`, `all`) aus einer `script.json` (Sätze je Szene) und einer `scenes.py` (eine
Manim-Szene je Schlüssel, mit `scripts/explainer.py` auf die Sätze getaktet). Kein LaTeX:
Formeln als Text.

Piper steht unter der GPL 3.0 (unverändert als Bibliothek benutzt). pycairo hat für macOS kein
Wheel und wird gegen Homebrews cairo gebaut, cairo und seine Bibliotheken stecken im Wheel
(`delocate`). **Offen:** Windows ist nur offline geprüft (alle Pakete lösen sich für
`win_amd64` ohne Netz auf), nie auf einem Windows-Rechner gelaufen.

## Entwicklung

```sh
cd make-it-click
npm test                  # node --test test/*.test.mjs
npm run video-packages    # ../release/video/: Pakete bauen, Prüfsummen nach video/packages.json
```

| Pfad | |
|---|---|
| `server.js` | Skill kopieren, auf opencode4brain warten, `python-env/video` einrichten (ohne Build, wird so geladen) |
| `skills/make-it-click/` | der Skill, `references/` je Stufe, `scripts/video.py`, `scripts/explainer.py`, `scripts/ste_check.py` |
| `video/` | `requirements.in`, `requirements.lock`, `packages.json` (Versionen, Prüfsummen), `build.mjs` |
| `test/` | Tests des Servers |

**Video-Pakete:** `libs` erhöhen, wenn sich `video/requirements.in` ändert
(`node video/build.mjs --lock`) und wenn sich die Python von opencode4brain ändert
(`office/packages.json` im Repository; die Wheels gehören zu ihrer Version), `voice` für eine
andere Stimme. Bauen auf einem Mac mit Apple silicon, Homebrews cairo und der Python von
opencode4brain; veröffentlichen als `video-libs-v<version>` (beide Plattformdateien) und
`video-voice-v<version>`. Ein veröffentlichtes Paket wird nie unter derselben Version neu gebaut.
Neue Paketversionen erreichen die Geräte nur mit einer neuen Version des Plugins: `server.js`
liest sie zur Laufzeit aus `video/packages.json`.

**Vor jedem Release** den Skill kritisch prüfen (Befehle, Schalter, Meldungen gegen den Code,
Stand dieses Releases, Tokenverbrauch) und `npm test` laufen lassen. Release: Version in
`package.json` erhöhen, Tag `make-it-click-vX.Y.Z`, Zip über `npm run pack-release` im
Hauptverzeichnis, Manifest-Eintrag `…opencode4brain.git#make-it-click-vX.Y.Z::path:make-it-click`.
