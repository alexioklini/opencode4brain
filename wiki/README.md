# opencode-wiki

Markdown-Wissensbasis für opencode: Import von PDF, Office und Outlook-`.msg` über
markitdown, der Befehl `/wiki` und ein Side-Panel in der Desktop-App. Eigenständiges
Plugin; es braucht weder den llm-router noch opencode4brain.

Voraussetzungen: opencode ≥ 2.4.1, Python 3.10+, `uv` (für markitdown).

## Installation

**A: aus Git**

```sh
opencode plugin add "git+https://github.com/alexioklini/opencode4brain.git#wiki-v1.1.0::path:wiki"
uv tool install "markitdown[all]" --with "lxml<6"
```

Das Repository ist privat, `git` braucht also Zugriff auf GitHub. `lxml<6` ist nötig,
weil markitdown mit lxml 6 DOCX-Dateien nicht mehr sauber liest.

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

Im Chat: `/wiki`, `/wiki use <name>`, `/wiki list`, `/wiki search <begriff>`, `/wiki lint`.

## Side-Panel

Das Panel liest `<wiki>/.wiki-cache/dashboard.json`, erzeugt durch `/wiki` oder
`wiki.py dashboard`. Standard ist `~/wiki`; ein anderer Pfad über die Plugin-Option
`wiki` in `opencode.json`:

```jsonc
{
  "plugins": [
    { "package": "git+https://github.com/alexioklini/opencode4brain.git#wiki-v1.1.0::path:wiki",
      "options": { "wiki": "D:/kunden/a/wiki" } }
  ]
}
```

## Entwicklung

```sh
cd wiki
npm run check          # node --test (server.js)
npm install && npm run bundle   # nur nach Änderungen an src/gui.tsx: baut gui-experimental.cjs
```

`server.js` ist bewusst reines JavaScript ohne Build, und `gui-experimental.cjs` ist
eingecheckt: So lädt das Paket aus Git, aus dem Zip und aus einem lokalen Ordner. Es
gibt kein `build`-Skript, weil opencode die Git-Vorbereitung, die es auslösen würde,
nicht ausführen kann. Das Release-Zip baut `node build.mjs --zip` im Repo-Stamm. Tags
des Wikis heißen `wiki-vX.Y.Z`, die von opencode4brain `vX.Y.Z`.
