# Spezialisierte Agenten – Vertrag Router ↔ Gerät

Version 2.1, Stand 06.12.2026. Gilt für LLM-Router ≥ 0.1.282 und brain-setup ≥ 0.5.0 (eigene Agenten ≥ 0.8.0; Teilen und Zuweisen: Router ≥ 0.1.286, brain-setup ≥ 0.10.0; KI-Applikationen und Wissen: Router ≥ 0.1.289).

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
  "directory": "~/Documents/KYC/{{nachname}}",   // optional (Router ≥ 0.1.284, brain-setup ≥ 0.9.4): Arbeitsordner, Vorlage
  "inputs": [ {"id": "vorname", "label": "Vorname", "type": "text|textarea|date|select|file|folder",
               "required": true, "default": "", "placeholder": "", "hint": "",
               "options": [{"value": "pdf", "label": "PDF"}]} ],
  "prompt": "… {{vorname}} …",
  "output": {"type": "text"} | {"type": "file", "folder": "{{ort}}", "name": "KYC_{{nachname}}.{{format}}"} | {"type": "board"},
  "board": {"board": 1, "title": "…", "data": {…}, "layout": […]},   // nur KI-Applikationen (Router ≥ 0.1.289), siehe unten
  "capabilities": {"skills": ["office-files"], "connectors": ["demo-bank"], "knowledge": ["Verträge"]},   // v2.2 (Router ≥ 0.1.290), siehe unten
  "knowledge": {"collections": ["Verträge"], "only": true},          // v2.1, nur noch für Geräte vor 2.2
  "fetch": "import json\n…",                                        // optional, nur bei output board (Router ≥ 0.1.289)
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

## Fähigkeiten (v2.2, Router ≥ 0.1.290, brain-setup ≥ 0.20.0)

- **Feld `capabilities`:** drei vollständige Listen von Namen – `skills` (Ordnername des Skills), `connectors`
  (Name des Eintrags unter „Konnektoren“), `knowledge` (Name der Sammlung). Was darin steht, nutzt ein Lauf, und
  nichts sonst; eine leere Liste heißt „keine“. Je Liste höchstens 50 Namen, je höchstens 200 Zeichen; Leerraum
  am Rand und doppelte fallen weg. Andere Angaben → 400 mit `problems`. Der Router prüft nur die Form.
- Trägt eine Definition das Feld, verlangen Veröffentlichen, an Testnutzer senden, Einreichen und Freigeben alle
  drei Listen; ein Entwurf darf unvollständig sein. brain-setup ≥ 0.20.0 schickt das Feld bei jeder Definition,
  die im Fenster gespeichert wird, immer mit allen drei Listen.
- **Übergang:** Mit `capabilities.knowledge` setzt der Router `knowledge: {"collections": […], "only": true}`
  dazu, damit Geräte vor 2.2 das Wissen gleich begrenzen; ein mitgeschicktes altes `knowledge` verliert.
  Ohne `capabilities` läuft ein Agent wie bisher.
- **Auf dem Gerät** (`setup/agent_caps.go`): Ist ein gewählter Skill oder Konnektor auf dem Gerät „Aus“, fehlt
  er, braucht ein Konnektor eine Anmeldung oder fehlt eine Sammlung, startet der Lauf nicht und nennt den Grund.
  Sonst bekommt die Sitzung beim Anlegen, vor dem Auftrag, für jeden Skill und Konnektor des Geräts eine Regel
  (`allow` gewählt, sonst `deny`; dieselben Regeln wie die Wahl je Chat), nach den eigenen Rechten des Agenten;
  das Wissen sind genau die gewählten Sammlungen. Bei einer KI-Applikation ist der Skill der Ansichten immer
  dabei. Der Anfang der Unterhaltung ist bei jedem Lauf gleich (Cache).
- Team- und globale Agenten bringen ihre Skills und Konnektoren über das Manifest mit (`config.pluginFiles`,
  zentrale Konnektoren unter `config.settings` und `faehigkeiten.connectors`); Sammlungen kommen über „Wissen“.

## KI-Applikationen und Wissen (v2.1, Router ≥ 0.1.289)

- **Ausgabetyp `board`:** Der Agent ist eine KI-Applikation. Ein Lauf schreibt die Datendatei `daten.json`
  nach dem Datenschema der Seite; die App zeigt sie mit der Seite aus `board`.
- **Feld `board`:** die Seite als JSON-Objekt (Format in `docs/plan-ansichten.md`, „Format der Seite“). Der
  Router prüft nur: kompakt serialisiert (UTF-8) höchstens 64 KB und `"board": 1`; sonst 400 mit `problems`
  („Seite der KI-Applikation: höchstens 64 KB (jetzt … KB)“, „Seite der KI-Applikation: Fassung „board“ muss 1 sein“),
  auch schon beim Speichern eines Entwurfs. Die Fachprüfung (Bausteine, Ausdrücke, Datenschema) macht
  brain-setup beim Einreichen und Freigeben. Bei `output.type = "board"` ohne `board` kann der Agent nicht
  veröffentlicht oder eingereicht werden („Ausgabe als KI-Applikation: die Seite (board) fehlt“).
- **Feld `knowledge`:** welche Sammlungen aus „Wissen“ ein Lauf sieht. `collections`: Namen (höchstens 50, je
  höchstens 200 Zeichen; Leerraum am Rand und doppelte fallen weg); `only`: `true` = nur diese (Vorgabe, wenn
  es fehlt), `false` = zusätzlich zur Vorbelegung des Nutzers. Andere Angaben → 400. Der Router prüft nur die
  Form, nicht, ob es die Sammlungen gibt. Ohne das Feld gilt die Vorbelegung wie in jedem Chat.
- **Feld `fetch`:** das Programm, das die Daten ohne LLM holt (`holen.py`), als Python-Quelltext (Text). Höchstens
  64 KB UTF-8 und nur bei `output.type = "board"`; sonst 400 („Programm zum Datenholen: höchstens 64 KB (jetzt … KB)“,
  „Programm zum Datenholen (fetch) gibt es nur bei Ausgabe als KI-Applikation (board)“). Leerer Text = kein Programm.
  Der Router führt es nie aus; Verantwortliche sehen es bei der Prüfung im Klartext (Router-GUI: Reiter „Ausgabe“).
- `board`, `knowledge` und `fetch` reisen unverändert mit, wo die Definition ausgeliefert wird: `GET /v1/agents`, Runner-`poll`,
  Einreichungen (`manage.submissions[].definition`, `current`), `manage/agents/{id}` (`published`, `draft`),
  Teilen (`shares.incoming[].definition`, `accept`). Die Agentenliste der Router-GUI zeigt den Typ „KI-Applikation“.
- **Ergebnis eines zentralen Laufs:** Der Runner liefert bei einer KI-Applikation den Inhalt von `daten.json` als
  Datei des Laufs (`has_file: true`, `file_name: "daten.json"`). Das Gerät holt ihn über den vorhandenen
  Abruf `GET /v1/agents/central/runs/{id}/file`; der Router reicht die Bytes durch, ohne sie zu speichern.
  Neue Schnittstellen gibt es dafür nicht.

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

## Bereiche, Verantwortliche, Einreichen, zentrale Ausführung (Router ≥ 0.1.283, brain-setup ≥ 0.9.0)

**Bereich** (`scope`) eines Router-Agenten: `"global"` oder `"team:<team_id>"` (Spalte am Agenten,
nicht Teil der versionierten Definition; bestehende Agenten: `global`). `GET /v1/agents` liefert ihn
in jeder Definition mit. Reichweite: `global` wie bisher (Kategorie + Zusatz-Zuweisung); `team:<id>`
erreicht die Mitglieder dieses Teams und die Zusatz-Zuweisung – die Kategorie ordnet dann nur.

**Verantwortliche** (Tabelle `agent_stewards(scope, user_id)`): legt nur der Router-Admin fest
(Router-GUI, Ausnahme). Sie verwalten alles ihres Bereichs aus der Brain-Agent-App. Selbstfreigabe ist
erlaubt; jede Schreibaktion landet im Protokoll `agent_audit`.

**Anmeldung.** *Gerät* = API-Schlüssel (`Authorization: Bearer`) **und** `x-user-token` (Pflicht; ohne
erkannte Person 401). *Runner* = API-Schlüssel **und** `x-runner-token: lrr-…` (nur als SHA-256
gespeichert, vom Router-Admin erzeugt). Fehler: `{"error": "…"}` (deutsch, für Endnutzer lesbar);
401 unbekannt, 403 keine Rolle, 404, 409 Konflikt, 400 ungültig (`"problems": [..]` wo sinnvoll).

### Gerät: wer bin ich

`GET /v1/agents/me` → `{"user": {id, name, display_name}, "teams": [{id, name}], "steward": ["global", "team:3"],
"submit": ["global", "team:3", …], "scope_names": {"global": "Alle", "team:3": "Retail"}}` – `submit`: global
und jedes eigene Team.

### Gerät: einreichen (jede Person)

- `POST /v1/agents/submissions` `{"scope", "definition", "note", "device_id"}` → 201 `{"id", "agent_id", "kind": "new"|"change"}`.
  `definition` wie oben (ohne `version`/`draft`/`run`/`scope`; `category` optional), muss vollständig
  gültig sein (sonst 400 mit `problems`). `kind`: `change`, wenn es den Agenten in diesem Bereich schon
  gibt; gibt es ihn in einem anderen Bereich → 409. Eine noch offene Einreichung derselben Person für
  denselben Agenten und Bereich wird ersetzt (gleiche `id`).
- `GET /v1/agents/submissions/mine` → `{"submissions": [{id, scope, scope_name, agent_id, name, kind,
  state: "open"|"approved"|"rejected"|"withdrawn", note, comment, decided_by_name, created_at, decided_at,
  version}]}`, neueste zuerst, höchstens 100.
- `POST /v1/agents/submissions/{id}/withdraw` → 204 (nur die eigene, nur offen).

### Gerät: verwalten (Verantwortliche; sonst 403)

- `GET /v1/agents/manage` → `{"scopes": [{scope, name}], "categories": [{id, name, color}],
  "agents": [{id, scope, scope_name, name, description, icon, category, published_version, draft_changed,
  central, updated_at, updated_by}], "submissions": [{id, scope, scope_name, agent_id, kind, note,
  author_name, created_at, definition, current}], "runners": [{id, name, scope, online, last_seen}],
  "audit": [{at, user_name, scope, agent_id, action, detail}]}` – nur die eigenen Bereiche; offene
  Einreichungen; `current` = veröffentlichte Definition oder `null`; `online` = Abruf in den letzten 2 Min.;
  Protokoll die letzten 100.
- `GET /v1/agents/manage/agents/{id}` → `{id, scope, draft, published, published_version, versions: [{version,
  note, author, created_at}], problems, central}`.
- `POST /v1/agents/manage/agents` `{"scope", "definition"}` → `{"id", "problems"}` (neu, Entwurf).
- `PUT /v1/agents/manage/agents/{id}/draft` `{"definition"}` → `{"id", "problems"}`.
- `POST /v1/agents/manage/agents/{id}/publish` `{"note"}` → `{"version"}` (Autor = Anzeigename der Person).
- `POST /v1/agents/manage/agents/{id}/restore` `{"version"}` → `{"ok": true}`.
- `DELETE /v1/agents/manage/agents/{id}` → `{"ok": true}`.
- `PUT /v1/agents/manage/agents/{id}/central` `{"runners": [ids], "mode": "manual"|"schedule"|"event",
  "schedule": {cron, tz}, "event": {server, event, args}, "values": {}}` → `{"ok": true}`; `"runners": []`
  beendet die zentrale Ausführung. Runner müssen zum Bereich passen (Team-Agent: Runner desselben Teams oder
  globale; globaler Agent: globale Runner). Bei `schedule` müssen alle Pflichtfelder in `values` stehen.
  `central` im Agenten: dieses Objekt oder `null`.
- `POST /v1/agents/manage/agents/{id}/run` `{"runner_id", "values"}` → `{"run_id"}` (zentraler Lauf von Hand,
  wartet als `queued`, bis der Runner ihn abholt; nur veröffentlichte Agenten).
- `POST /v1/agents/manage/submissions/{id}/approve` `{"category", "note"}` → `{"agent_id", "version"}`: neu →
  Agent im Bereich der Einreichung anlegen; Änderung → Entwurf ersetzen; beides veröffentlichen.
- `POST /v1/agents/manage/submissions/{id}/reject` `{"comment"}` (Pflicht) → `{"ok": true}`.
- `POST /v1/agents/manage/categories` `{"name", "color"}` → `{"id"}` (nur globale Verantwortliche; für alle).

- `PUT /v1/agents/manage/agents/{id}/assignment` `{"user_ids", "tester_ids"}` → `{"users": [{id, name}],
  "testers": [{id, name}], "test": {number, sent_at} | null}` (Router ≥ 0.1.286); Teams bleiben dem Router-Admin.
  `GET /v1/agents/manage/agents/{id}` liefert dasselbe als `assignment`.
- `POST /v1/agents/manage/agents/{id}/test` `{}` → `{"number"}` (Entwurf an die Testnutzer) · `{"end": true}` →
  `{"ok": true}` (Test beenden).

### Gerät: teilen mit Kollegen (jede Person, ohne Verantwortliche; Router ≥ 0.1.286)

- `GET /v1/agents/people?q=…` → `{"people": [{id, name, teams}]}`: aktive Personen ohne die fragende, ohne `q`
  die Mitglieder der eigenen Teams, höchstens 20.
- `POST /v1/agents/shares` `{"definition", "user_ids", "note"}` → 201 `{"shared", "problems"}`; höchstens 50
  Personen, nicht an sich selbst; `run`, `scope`, `category`, `version`, `draft`, `key` werden entfernt. Eine
  offene Freigabe desselben Agenten an dieselbe Person wird ersetzt.
- `GET /v1/agents/shares` → `{"incoming": [{id, from_name, agent_id, name, note, created_at, definition}],
  "sent": [{id, to_name, agent_id, name, state: "open"|"accepted"|"declined"|"expired", created_at, decided_at}]}`;
  offene verfallen nach 30 Tagen.
- `POST /v1/agents/shares/{id}/accept` → `{"definition", "from_name"}` · `…/decline` → `{"ok": true}`; nur die
  Empfängerin (sonst 404), nur einmal (sonst 409). Das Gerät legt die Definition als eigenen Entwurf ab.

### Gerät: zentrale Läufe (alle, die der Agent erreicht, und die Verantwortlichen des Bereichs)

- `GET /v1/agents/central/runs?limit=100` → `{"runs": [{id, agent_id, name, scope, scope_name, runner_id,
  runner_name, version, trigger: "manual"|"schedule"|"event", state: "queued"|"running"|"done"|"failed"|"stopped",
  title, error, started, finished, has_file, file_name, requested_by_name}]}`, neueste zuerst.
- `GET /v1/agents/central/runs/{id}/result` → der Router holt `GET {runner.url}/results/{run_key}` mit
  `Authorization: Bearer {fetch_secret}` und gibt `{"text", "file_name"}` durch, ohne zu speichern
  (Runner nicht erreichbar → 502 „Der Ausführungsort ist gerade nicht erreichbar.“).
- `GET /v1/agents/central/runs/{id}/file` → ebenso `GET {runner.url}/results/{run_key}/file`, Bytes mit
  `Content-Disposition: attachment; filename*=UTF-8''…`.

### Runner (zentrale opencode-Instanz: brain-setup mit `runner.key`)

- `GET /v1/runner/poll?url=<adresse für ergebnisse>` → `{"runner": {id, name, scope}, "fetch_secret",
  "etag", "agents": [Definition wie GET /v1/agents mit "id", "version", "scope", "central": {mode, schedule,
  event, values}], "commands": [{"run_id", "agent_id", "version", "values"}]}`; vermerkt `last_seen` und
  `url`. `agents`: veröffentlichte Version jedes Agenten, dessen `central.runners` diesen Runner enthält.
  `commands`: Läufe `queued` dieses Runners (bis der Runner sie meldet).
- `POST /v1/runner/runs` `{"run_id"?, "run_key", "agent_id", "version", "trigger", "state", "title", "started",
  "finished", "error", "has_file", "file_name"}` → `{"run_id"}`: mit `run_id` (aus `commands`) wird dieser Lauf
  fortgeschrieben, sonst nach (`runner`, `run_key`) angelegt oder fortgeschrieben. `state`: running, done,
  failed, stopped. Der Router behält je Agent die neuesten 500 zentralen Läufe.
- Der Runner liefert `GET /results/{run_key}` (`{"text", "file_name"}`) und `GET /results/{run_key}/file` nur
  mit `Authorization: Bearer {fetch_secret}`.

### Router-Admin (Ausnahme im Router-GUI)

- `GET /admin/agent-stewards` → `{"global": [user_ids], "team:3": [...]}`; `PUT` dasselbe (ersetzt).
- `GET /admin/agent-runners` → Liste `{id, name, scope, url, last_seen, online, created_at}`;
  `POST {name, scope}` → `{id, token}` (Token nur dieses eine Mal); `DELETE /admin/agent-runners/{id}`.
- Im Agenten-Editor des Routers: Bereich wählbar.
