# Spezialisierte Agenten – Vertrag Router ↔ Gerät

Stand 03.12.2026. Gilt für LLM-Router ≥ 0.1.282 und brain-setup ≥ 0.5.0 (eigene Agenten ≥ 0.8.0).

## Definition (was ein Gerät bekommt)

```json
{
  "id": "kyc",                       // [a-z0-9-]{1,40}, fest nach dem ersten Veröffentlichen
  "version": 3,                      // veröffentlichte Version; bei Testfassung die Entwurfsnummer
  "draft": false,                    // true = Testfassung für Testnutzer
  "scope": "global",                 // optional, ab den Bereichen: "global" | "team:<id>"; fehlt = unbekannt
  "category": "compliance",          // id der Kategorie
  "name": "KYC",
  "description": "…",
  "icon": "<svg …>",                 // bereinigt: kein <script>, keine on*-Attribute, keine externen href; ≤ 20 KB
  "agent": "build",                  // opencode-Agent, leer = Standard
  "model": {"id": "epos-5.3", "providerID": "llmrouter", "variant": "high"},  // oder null; variant = Reasoning-Stufe, optional
  "title": "KYC {{vorname}} {{nachname}}",
  "inputs": [ {"id": "vorname", "label": "Vorname", "type": "text|textarea|date|select|file|folder",
               "required": true, "default": "", "placeholder": "", "hint": "",
               "options": [{"value": "pdf", "label": "PDF"}]} ],
  "prompt": "… {{vorname}} …",
  "output": {"type": "text"} | {"type": "file", "folder": "{{ort}}", "name": "KYC_{{nachname}}.{{format}}"},
  "permissions": [ {"action": "websearch", "resource": "*", "effect": "allow|ask|deny"} ],
  "run": {
    "mode": "manual|schedule|event",
    "manual": true,                  // bei schedule/event zusätzlich als Karte startbar
    "schedule": {"cron": "0 7 * * 1", "tz": "Europe/Vienna"},
    "event": {"server": "mcp-email", "event": "message.received", "args": {}},
    "values": {"format": "pdf", "ort": "~/Documents/KYC"},   // feste Werte für schedule/event
    "devices": []                    // device_ids; leer = alle Geräte der zugewiesenen Nutzer
  }
}
```

Platzhalter wie in brain-setup (`setup/agents.go`): `{{feld}}`, `{{feld|Ersatz}}`, `{{feld.de}}` (Datum),
`{{feld.label}}` (Auswahl), `{{date}}`, `{{date.de}}`, `{{time}}`, `{{home}}`, `{{output.file}}`,
`{{output.folder}}`, `{{output.name}}`, `{{output.stem}}`.

## Kategorie

```json
{"id": "compliance", "name": "Compliance", "color": "#0f766e", "description": "…", "position": 1}
```

## Geräte-Schnittstellen (API-Schlüssel des Geräts + `x-user-token`, wie `/v1/devices/report`)

- `GET /v1/agents?device_id=<id>` → `{"etag": "<hash>", "categories": [...], "agents": [...]}`.
  `If-None-Match: <etag>` → 304. Sichtbar: veröffentlichte Version jedes Agenten, dessen Kategorie
  oder dessen Zusatz-Zuweisung den Nutzer erfasst (alle / Team des Nutzers / Nutzer selbst); für
  Testnutzer zusätzlich die Testfassung (`draft: true`), die dann die veröffentlichte ersetzt.
  Ohne erkannten Nutzer: nur „alle“. Agenten mit `run.devices` ≠ [] erscheinen bei den anderen
  Geräten ohne Zeitplan/Ereignis (nur manuell, wenn `run.manual`). Nur Kategorien mit sichtbaren
  Agenten. Der Router merkt sich je Gerät, welche Version es abgeholt hat (Ausroll-Stand).
- `POST /v1/agents/runs` `{"device_id", "agent_id", "version", "draft", "trigger": "manual|schedule|event",
  "state": "done|failed|stopped", "started", "finished", "error"}` → 204. Für „Testläufe“ und Übersicht.

## Eigene Agenten (nur Gerät, brain-setup ≥ 0.8.0)

Eigene Agenten haben dasselbe Definitionsformat ohne `version`/`draft`/`run`, liegen in
`~/.brain-setup/agents-local.json` und werden nie an den Router gemeldet. Ihr Schlüssel auf dem
Gerät ist `local:<id>` (Läufe: `agent`, Sitzung: `metadata.brainAgent`); Router-Agenten behalten
ihre `id`. Läufe tragen zusätzlich `scope` und bei eigenen Ausführungen `execution`;
`POST /v1/agents/runs` geht nur für Router-Agenten.
