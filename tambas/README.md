# opencode-tambas

TAMBAS (Kernbankensystem auf IBM i) in Chats und Agenten, nur lesen. Das Plugin bringt den Skill
`tambas`; den Konnektor TAMBAS bringt das Manifest von brain-setup. Der Dienst dazu
(`tambas-konnektor`, ein zentrales Windows-Programm) wird von Hand auf dem Server eingerichtet:
[`tambas-konnektor/README.md`](../tambas-konnektor/README.md).

| Teil | Ort |
|---|---|
| Skill: Befehle, DB2-Regeln, Hauptdaten, Lücken | `skills/tambas/SKILL.md`, `skills/tambas/references/` |
| Skript über SQL Server und Linked Server (pyodbc liegt bei) | `skills/tambas/scripts/tambas.py` |
| Felder der Zugangsdaten (Skills → TAMBAS → Zugangsdaten) | `skills/tambas/zugang.json` |
| Server-Teil: kopiert den Skill, kein Werkzeug, kein Haken | `server.js` |
| Tests | `test/*.test.mjs` |

## Was beim Start geschieht

Nur unter Windows: Das Plugin kopiert `skills/tambas/` nach `~/.config/opencode/skills/tambas/`
(Version, Python-Ordner und Shell in `.opencode-tambas-version`) und setzt dort den Pfad des
Office-Python (`__PYTHON__`, aus `python-env` des Plugins opencode4brain), des Skripts
(`__TAMBAS__`) und der Statusdatei (`__STATUS__`) ein – mit `/`, in Anführungszeichen, wo nötig;
ohne Git Bash zusätzlich die Regeln für PowerShell. Eine neuere Kopie bleibt. Auf dem Mac geschieht
nichts.

**Umzug aus opencode4brain:** Bis 0.22.2 brachte das Haupt-Plugin den Skill selbst (Markierung
`.opencode4brain-version`). Dieses Plugin ersetzt eine solche Kopie ganz; opencode4brain ab 0.22.3
löscht seine alte Kopie, solange keine Markierung dieses Plugins darin liegt. Es bleibt genau ein
Skill `tambas`, gleich in welcher Reihenfolge die beiden Plugins starten. Die Zugangsdaten liegen
außerhalb des Skills (`skill-zugang/tambas.env`) und bleiben erhalten.

## Keine Verbindung (ab 1.0.1)

Kommt keine Verbindung zustande, sagt `tambas.py` in einer Meldung, was fehlschlug, und dass das
Modell es dem Nutzer sagen und aufhören soll – kein anderer Treiber, Server, keine andere Option
oder Python, kein Lesen der Zugangsdaten oder des Skripts. Die Liste der installierten
ODBC-Treiber steht nur noch darin, wenn der Treiber der Zugangsdaten fehlt (`IM002`); bis 1.0.0 stand
sie nach jedem Fehler da, und die Modelle probierten die Treiber der Reihe nach durch (Beta 113,
win-test: 5 Fehlversuche bei `tambas-keine-verbindung-rhapsody`, Zeitlimit bei Canto 4). Ein
Passwort wird in der Meldung durch `***` ersetzt. `SKILL.md` sagt dasselbe, und dazu: Ist der
Konnektor TAMBAS im Chat dabei, aber nicht erreichbar, sagt das Modell das und hört auf, auch nicht
mit diesem Skript statt des Konnektors. Die Zugangsdaten selbst kann das Modell nicht lesen
(Sperre in opencode4brain ab 0.22.4); das Skript liest seine Datei als eigener Prozess.

## Der Konnektor

Der Eintrag `mcp.servers.tambas` bleibt im Manifest (`config.settings`, Ausgabe von
`tambas-konnektor manifest`), nicht in diesem Plugin. Geprüft am 12.12.2026 mit opencode 2.5.1:
Ein Plugin kann über `ctx.mcp.transform` zwar einen Server eintragen (er verbindet sich und zeigt
seine Werkzeuge), aber

- `{file:konnektor-zugang/tambas/TAMBAS_USER}` in den Kopfzeilen wird dabei **nicht** ersetzt
  (der Dienst bekam den Text wörtlich); das Plugin müsste das Passwort selbst lesen und im Speicher
  halten;
- brain-setup zeigt, schaltet und meldet unter „Konnektoren“ nur die Server aus `opencode.json` an
  (Zugangsdaten, Stufe, Aus); ein Server nur aus dem Plugin fehlte dort.

Das Stück für das Manifest (Adresse aus `dienst.oeffentliche_url` des Dienstes):

```jsonc
"config": { "settings": [
  { "path": "/mcp/servers/tambas/type", "value": "remote" },
  { "path": "/mcp/servers/tambas/url", "value": "http://wpbsvr09:8790/mcp" },
  { "path": "/mcp/servers/tambas/headers", "value": {
      "X-Tambas-User": "{file:konnektor-zugang/tambas/TAMBAS_USER}",
      "X-Tambas-Password": "{file:konnektor-zugang/tambas/TAMBAS_PASSWORD}" } },
  { "path": "/mcp/servers/tambas/oauth", "value": false }
] },
"faehigkeiten": {
  "skills": { "tambas": { "mode": "ask" } },
  "connectors": { "tambas": { "mode": "ask", "name": "TAMBAS",
    "description": "Kernbankensystem TAMBAS lesen: Konten, Kredite, Wertpapiere, Sicherheiten, MAUS-Stichtage",
    "fields": [ { "key": "TAMBAS_USER", "label": "Benutzer", "hint": "Ihr Login für TAMBAS (SQL Server)." },
                { "key": "TAMBAS_PASSWORD", "label": "Passwort", "kind": "secret" } ] } }
}
```

## Installation und Veröffentlichung

Über das Manifest (`git+https://github.com/alexioklini/opencode4brain.git#tambas-v1.0.0::path:tambas`,
die ZIP-Datei `opencode-tambas-1.0.0.zip` unter `config.pluginFiles`) oder aus einem Ordner mit
`install.sh` bzw. `install.ps1`. Die ZIP-Datei baut `node build.mjs --zip` im Hauptordner.
`tambas-konnektor/wissen/` muss den Dateien in `skills/tambas/references/` gleichen (Test
`TestKnowledgeAsInTheSkill`).
