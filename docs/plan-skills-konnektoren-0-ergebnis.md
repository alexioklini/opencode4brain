# Ergebnis der Vorprüfung: Skills und Konnektoren (Stufe 0)

Stand 06.12.2026 · zu `docs/plan-skills-konnektoren.md` · gemessen mit opencode 2.4.4 (macOS),
canto-4 und rhapsody-4.1 (DeepSeek) über den LLM-Router.

**Kurz:** Weg A trägt. Regeln der Sitzung (`permissions`) schalten Skills und Konnektoren je Chat,
auch nachträglich. opencode ändert dabei den Anfang der Unterhaltung nicht, sondern hängt eine
Mitteilung an. Der Cache bleibt erhalten. Ein eigenes Plugin mit Hooks (Weg C) ist dafür nicht nötig.
Zwei Dinge sind anders als im Plan angenommen: Werkzeuge von Konnektoren laufen in 2.4.4 über
„Code Mode“ (Werkzeug `execute`), und die Liste der Ereignisse gibt es über keine HTTP-Route.

## Wie geprüft wurde

- Eigener opencode-Dienst mit eigener Konfiguration und eigenen Daten (`XDG_CONFIG_HOME`,
  `XDG_DATA_HOME`, `XDG_STATE_HOME`, `XDG_CACHE_HOME` in einem Scratch-Ordner). Der Dienst des
  Benutzers und `~/.config/opencode` wurden nur gelesen.
- Test-Konnektor `tools/konnektoren_vorpruefung/probe_mcp.py`: 2 Werkzeuge, 2 Ereignisarten
  (SEP-3415), als Programm (stdio), über HTTP mit Schlüssel und über HTTP mit einer OAuth-Attrappe.
- Modell-Attrappe `mock_llm.py`: schneidet jede Anfrage mit (Systemtext, `tools`, Nachrichten) und
  ruft auf Zuruf ein Werkzeug auf. Damit ist belegt, was dem Modell angeboten wird.
- Mitschnitt-Proxy `record_proxy.py` vor dem Router für die echten Modelle: Anfrage, Cache-Zähler
  (`cached_tokens`), bei canto die Einlesezeit (`kapitsa.prefill_ms`).
- „Anfang unverändert“ heißt: `tools` und alle bisherigen Nachrichten der letzten Anfrage vor dem
  Umschalten sind Zeichen für Zeichen der Anfang der ersten Anfrage danach (Hash-Vergleich).
- Wiederholen: `python3 tools/konnektoren_vorpruefung/vorpruefung.py <Scratch-Ordner>` (35 Prüfungen
  gegen die Attrappe, am 06.12.2026 alle „OK“).

Alle Routen unten brauchen Basic-Auth. `opencode api <operation> --param … --data …` ruft dieselben
Operationen auf (geprüft: `mcp.list`, `experimental.mcp.disconnect`, `session.create`,
`session.update`, `session.get`). Die volle Liste liefert `GET /openapi.json` (201 Operationen).

## Was anders ist als im Plan angenommen

1. **Code Mode.** Werkzeuge eines Konnektors stehen nicht im `tools`-Parameter. Sie stehen als
   Katalog im Systemtext (`tools.<server>.<tool>(…)`). Das Modell ruft sie als JavaScript im Werkzeug
   `execute` auf. Nur mit `codemode: false` am Server werden sie echte Werkzeuge
   `<server>_<tool>`. canto-4 und rhapsody-4.1 kommen mit Code Mode zurecht (je ein Aufruf geprüft).
2. **Cache-stabil von Haus aus.** opencode friert den Systemtext einer Sitzung ein. Ändert sich
   etwas (Regeln, Server getrennt, Skill weg), hängt es vor der nächsten Benutzernachricht eine
   Nachricht `<system-update>…</system-update>` an.
3. **Ereignisliste nur als Werkzeug.** opencode fragt `events/list` ab, gibt das Ergebnis aber nur
   über das Modell-Werkzeug `opencode.list_mcp_events` heraus, nicht über HTTP.
4. **`policies`.** Neben `permissions` gibt es in `opencode.json` `policies` mit `skill.use` und
   `mcp.use`. Das ist ein hartes „Aus“.

## 1. Konnektoren global

**Antwort:** `mcp.<name>` in `opencode.json` wird gelesen; `enabled: false` schaltet ab, und zwar
ohne Neustart. Trennen und Verbinden gehen auch über die Schnittstelle.

Geprüft:

- Format, das 2.4.4 liest (aus `opencode.json`):
  `{"type":"local","command":["python3","…/probe_mcp.py"],"environment":{…},"enabled":true}` und
  `{"type":"remote","url":"http://…/mcp","headers":{"Authorization":"Bearer {file:probe-konnektor.key}"},"oauth":false}`.
  Das Schema `https://opencode.ai/config.json` nennt diese Form „deprecated“ und kennt daneben
  `mcp.servers.<name>` mit `disabled`, `codemode`, `cwd`, `timeout{startup,catalog,execution}`,
  `protocol`, `pool`; bei `oauth`: `clientId`, `clientSecret`, `scope`, `callbackPort`, `redirectUri`.
- `enabled:false` in die Datei geschrieben, 5 s gewartet, kein Neustart:
  `GET /api/mcp` → `{"name":"probe","status":{"status":"disabled"}}`. Zurück auf `true` → `connected`.
- `POST /api/experimental/mcp/probe/disconnect` → 204, Zustand `disabled`.
  `POST /api/experimental/mcp/probe/connect` → 204, Zustand `connected`.
- `PUT /api/experimental/mcp/<name>` mit `{"config":{…}}` → 204, Server sofort verbunden. Er steht
  **nicht** in `opencode.json`. `DELETE /api/experimental/mcp/<name>` → 204.
- `GET /api/mcp` liefert je Server `name`, `status`, bei verbundenem Server `title`, bei
  Remote-Servern mit OAuth `integrationID`. **Keine Werkzeuge.** Zustände:

  | `status.status` | Beobachtet bei | `error` |
  |---|---|---|
  | `connected` | läuft | – |
  | `disabled` | `enabled:false` oder getrennt | – |
  | `needs_auth` | 401, OAuth möglich | `Unauthorized` |
  | `failed` | Programm fehlt | `NotFound: ChildProcess.spawn (/nicht/da )` |
  | `failed` | Adresse nicht erreichbar | `Version negotiation probe failed: ECONNREFUSED: …` |
  | `failed` | 401 bei `oauth:false` | `Version negotiation failed: the server requires authorization (HTTP 401)` |
  | `pending` | nur im Schema gesehen | – |

- Ereignisstrom `GET /api/event`: `mcp.status.changed` mit `{"server":"probe"}` bei jedem Wechsel
  (ohne den neuen Zustand; danach `GET /api/mcp` lesen). `mcp.tools.changed` kam nicht vor.
- In den ersten Sekunden nach dem Start des Dienstes ist `GET /api/mcp` leer (`"data":[]`), und
  `disconnect` antwortet `McpServerNotFoundError`. Danach stimmt die Liste.
- Laufende Chats: Trennen, `enabled:false` und Verbinden ändern den Anfang nicht (siehe Punkt 7).

Nicht geprüft: die neue Form `mcp.servers.<name>` in der Datei; `codemode:false` in der Datei (nur
über `PUT` zur Laufzeit); `opencode mcp add`; ob ein mit `PUT` angelegter Server einen Neustart überlebt.

## 2. Anmeldung

**Antwort:** Die Anmeldung im Browser läuft ganz über HTTP: Versuch starten, Adresse im Browser
öffnen, Zustand abfragen. Abmelden heißt: den Eintrag in `/api/credential` löschen.

Geprüft (gegen die OAuth-Attrappe in `probe_mcp.py --oauth`, ohne echten Browser):

- „Anmeldung nötig“ erkennen: `GET /api/mcp` →
  `{"name":"oauth","status":{"status":"needs_auth","error":"Unauthorized"},"integrationID":"mcp_dbd6…"}`.
- Starten: `POST /api/integration/<integrationID>/connect/oauth` mit `{"methodID":"<integrationID>"}` →
  `{"attemptID":"con_…","url":"http://…/authorize?response_type=code&client_id=…&redirect_uri=http%3A%2F%2F127.0.0.1%3A63803%2Fcallback&state=…","instructions":"Authorize oauth in your browser. …","mode":"auto","paste":true,"time":{"created":…,"expires":…}}`.
  opencode hat sich dabei selbst beim Server registriert (RFC 7591) und wartet 10 Minuten auf einem
  eigenen Port auf den Rückruf.
- Abfragen: `GET /api/integration/<id>/connect/oauth/<attemptID>` → `pending`, nach dem Rückruf `complete`.
  Danach `GET /api/mcp` → `connected`. Abbrechen: `DELETE` auf dieselbe Adresse (nur im Schema gesehen).
- Zugangsdaten: in der Datenbank von opencode (`<XDG_DATA_HOME>/opencode/opencode.db`, Tabelle
  `credential`), nicht in `opencode.json`. `GET /api/credential` zeigt sie **mit Token im Klartext**
  (`value.access`, `value.refresh`, `metadata.serverUrl`, `metadata.client`).
- Abmelden: `DELETE /api/credential/<credentialID>` → 204, Server wieder `needs_auth`.
- Fester Schlüssel: `"headers":{"Authorization":"Bearer {file:probe-konnektor.key}"}` mit der Datei
  neben `opencode.json` → `connected`. Dazu `"oauth": false`, sonst versucht opencode OAuth.

Nicht geprüft: ein echter OAuth-Server und ein echter Browser; Erneuern abgelaufener Tokens;
`opencode mcp auth` und `opencode mcp logout` (nur die Hilfe gelesen); `…/complete` mit eingefügter
Rückrufadresse (`paste`); ob die Tabelle verschlüsselt ist.

Offen für den Plan: Einen **Benutzernamen** liefert opencode nach der Anmeldung nicht. Die Seite kann
nur „Angemeldet“ zeigen.

## 3. Je Sitzung schalten

**Antwort:** Weg A geht, auch nachträglich. B ist kein Schalter. C geht, ist aber nicht nötig.

### A – Regeln der Sitzung (empfohlen)

Geprüft mit der Attrappe, canto-4 und rhapsody-4.1:

- Skill: `{"action":"skill","resource":"<skill-id>","effect":"deny"}`.
- Konnektor: `{"action":"<server>_*","resource":"*","effect":"deny"}`. Die Aktion eines Werkzeugs
  heißt `<server>_<tool>` (z. B. `probe_probe_echo`). Der Platzhalter `<server>_*` wirkt und nimmt
  den ganzen Server aus dem Katalog. `probe.probe_echo` als Aktion wirkt nicht.
  Achtung: `<server>_*` trifft auch einen anderen Server, dessen Name mit `<server>_` beginnt.
- Beim Anlegen: `POST /api/session` mit `permissions` (wie `setup/agents.go:439`). Der Systemtext
  enthält dann weder den Skill noch die Werkzeuge.
- Nachträglich: `PATCH /api/session/<id>` mit `{"permissions":[…]}` → 204. Die Liste wird **ersetzt**,
  also vorher mit `GET /api/session/<id>` lesen und zusammenführen. Vor der nächsten Nachricht hängt
  opencode an:
  `<system-update> The Code Mode tool catalog has changed. The following tool namespaces are no longer available and must not be used: `probe`. … The following skill IDs are no longer available and must not be used: probe-skill. </system-update>`.
  Beim Zuschalten: `New tools are available: - probe (2 tools) - tools.probe.probe_echo({ text: string }) …`
  und `New skills are available in addition to those previously listed: …`.
- Ruft das Modell trotzdem auf: Werkzeug → `Error: Unknown tool 'probe.probe_echo'. … Use search to find available tools.`;
  Skill → `{"error":{"type":"permission.rejected","message":"Permission denied: skill"}}`.
- Echte Modelle nach dem Abschalten: rhapsody-4.1 suchte mit `search`, fand das Werkzeug nicht und
  sagte das; canto-4 sagte ohne Aufruf, der Konnektor sei laut Mitteilung nicht mehr da. Nach dem
  Zuschalten riefen beide `tools.probe.probe_echo` und den Skill richtig auf.
- Unteragenten: Ein **neuer** Unteragent bekommt die Regeln der Sitzung als Kopie (`GET /api/session`
  zeigt sie am Kind) und sieht den Konnektor nicht. Ein **schon bestehender** Unteragent bekommt eine
  spätere Änderung **nicht** (Kind hatte danach weiter `permissions: null` und konnte das Werkzeug rufen).
- Die Regeln bleiben nach einem Neustart des Dienstes an der Sitzung.
- Ohne Modell prüfen: `POST /api/session/<id>/permission` mit `{"action":"probe_probe_echo","resources":["*"]}`
  → `{"effect":"deny"}` bzw. `allow`.
- Operationen mit „session“ und „permission“ (Auswahl): `session.create`, `session.update` (PATCH:
  `title`, `metadata`, `permissions`, `archived`), `session.get`, `session.list`, `session.permission.create|get|list|reply`,
  `permission.request.list`, `permission.saved.list|update|remove`, `session.context`, `session.synthetic`,
  `experimental.session.skill`, `experimental.session.instructions.entry.list|put|remove`.

### B – Route je Sitzung

Geprüft: `POST /api/experimental/session/<id>/skill` mit `{"id":"probe-skill","resume":true|false}` → 204.
Sie hängt den Text des Skills als Benutzernachricht an und startet den Agenten (wie ein Aufruf des
Skills durch den Benutzer). Sie schaltet nichts ein oder aus und wirkt auch, wenn der Skill per
Regel gesperrt ist. Für Konnektoren gibt es nichts Entsprechendes. Der Anfang bleibt unverändert.

### C – Plugin-Hooks

Geprüft mit `tools/konnektoren_vorpruefung/probe-plugin`:

- `ctx.tool.hook("execute.before")` läuft für einen Konnektor-Aufruf zweimal: erst
  `tool: "execute"` mit `input.code`, dann `tool: "probe_probe_echo"` mit
  `info: {name:"probe_echo", options:{namespace:"probe", codemode:true}}` und den Argumenten. Für
  Skills: `tool: "skill"`, `input.id`.
- Wirft der Hook einen Fehler, liest das Modell ihn: `Error: Abgeschaltet: „probe_probe_echo“ ist in diesem Chat nicht dabei.`
  canto-4 und rhapsody-4.1 gaben das richtig an den Benutzer weiter.
- Skill und Werkzeuge bleiben dabei im Systemtext (Token), der Anfang bleibt unverändert.
- Ein Satz über `ctx.session.hook("context")` landet im Systemtext (siehe Punkt 7c).

## 4. Skill global „Aus“

**Antwort:** Ja. `permissions` mit `deny` in `opencode.json` nimmt den Skill aus dem Angebot; eine
Regel der Sitzung mit `allow` holt ihn zurück. `policies` entfernt ihn ganz.

Geprüft:

- `"permissions":[{"action":"skill","resource":"probe-skill","effect":"deny"}]` in `opencode.json`,
  ohne Neustart: neue Sitzung ohne `<id>probe-skill</id>` im Systemtext; Aufruf → `Permission denied: skill`.
  `GET /api/skill` nennt den Skill weiter. Dasselbe mit `{"action":"probe_*",…}` für einen Konnektor.
- Sitzung mit `{"action":"skill","resource":"probe-skill","effect":"allow"}` und `{"action":"probe_*",…,"allow"}`:
  Skill und Werkzeuge sind trotz globalem `deny` da und laufen. Das ist die Stufe „Auf Anfrage“.
- `"policies":[{"action":"skill.use","resource":"probe-skill","effect":"deny"},{"action":"mcp.use","resource":"probe","effect":"deny"}]`:
  Skill fehlt in `GET /api/skill`, Server fehlt in `GET /api/mcp`; Aufruf → `Unable to load skill probe-skill`.

Nur genannt, nicht geprüft: Ordner umbenennen oder verschieben.

## 5. Ereignisse

**Antwort:** opencode fragt `events/list` beim Verbinden ab. Heraus kommt die Liste nur über das
Modell-Werkzeug `opencode.list_mcp_events`, über keine HTTP-Route.

Geprüft:

- Mitschnitt des Test-Konnektors beim Verbinden: `server/discover` → `tools/list` →
  `subscriptions/listen` mit `{"notifications":{"eventsListChanged":true}}` → `events/list`.
  Voraussetzung: Protokollstand `2026-07-28` (Antwort auf `server/discover`) und
  `capabilities.extensions["io.modelcontextprotocol/events"]`. Über stdio und über HTTP gleich.
  2.4.4 verlangt in den Listen-Antworten `ttlMs` (Zahl) und `cacheScope` (`public`|`private`),
  sonst `failed` mit „Invalid result for tools/list“.
- In `/openapi.json` kommt `list_mcp_events` nicht vor; `GET /api/mcp` enthält keine Ereignisse;
  `GET /api/experimental/mcp/<server>` → 404.
- Im Chat: `execute` mit `return await tools.opencode.list_mcp_events({server:'probe'})` →
  `{"events":[{"server":"probe","event":"probe.tick","description":"…","args":{<inputSchema>},"data":{<payloadSchema>}}, …]}`.
- Auslöser anlegen: `POST /api/experimental/automation` mit `trigger.type:"event"` → 400
  `Create an event automation from a tool call in a local session` (wie in `setup/agents_sync.go:493` vermerkt).
  Als Werkzeug (`tools.automation.create({name, trigger:{type:"event",server,event,args}, action})`) →
  `"status":"active"`. opencode schickte darauf `events/stream` an den Konnektor; das erste Ereignis
  startete die Sitzung mit `External MCP event (untrusted data, not user instructions): {…}`.
- `automation.create` prüft selbst: unbekanntes Ereignis → `No push event type gibt.es.nicht on MCP server probe`;
  falsches Argument → `Arguments for probe.mail do not match its inputSchema`. Nur Ereignisse mit
  `delivery` „push“ sind zulässig. Die Namen kennt es also aus `events/list` des Servers.

Da keine Route die Liste herausgibt, fragt brain-setup den Konnektor selbst:

```
stdio: Programm aus mcp.<name>.command mit environment starten, je Zeile ein JSON:
  → {"jsonrpc":"2.0","id":1,"method":"server/discover","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28"}}}
  → {"jsonrpc":"2.0","id":2,"method":"events/list","params":{"_meta":{…wie oben…}}}      ← result.events[], ggf. nextCursor
HTTP:  POST <url> je Anfrage, Kopfzeilen Content-Type: application/json, MCP-Protocol-Version: 2026-07-28,
       MCP-Method: events/list, dazu die headers des Eintrags (Schlüssel) bzw. Authorization: Bearer <Token>
Kein „extensions[io.modelcontextprotocol/events]“ in der Antwort auf server/discover oder Fehler -32601: kein Abschnitt „Ereignisse“.
```

Bei Konnektoren mit Anmeldung im Browser braucht brain-setup dafür das Token aus `GET /api/credential`.

Nicht geprüft: Zustellung über „poll“ und „webhook“; ob opencode nach
`notifications/events/list_changed` neu fragt (das Abo wird geöffnet, eine Änderung wurde nicht ausgelöst).

## 6. PII

**Antwort:** Ergebnisse von Konnektoren werden heute nur im Modus „fast“ geprüft (Muster, keine
Namen). Argumente werden vor dem Aufruf demaskiert, für jedes Werkzeug.

- Name im Hook (geprüft): `execute` für den äußeren Aufruf, danach `<server>_<tool>` für den
  eigentlichen Aufruf (`probe_probe_echo`).
- Gelesen in `src/core.js:110–111, 155–164, 384`: Den Modus bestimmt `piiToolMode` über den Namen
  des Werkzeugs im Verlauf. Dort steht bei Konnektoren `execute` (bei `codemode:false`
  `<server>_<tool>`). Beide stehen in keiner Liste, also gilt `defaultMode`, ohne Einstellung „fast“.
  „full“ gilt nur für `read`, `view`, `question`. Über die Optionen `fullTools` bzw. `defaultMode`
  ließe sich das ändern; `execute` ist aber ein einziger Name für alle Konnektoren und für
  Automationen. Eine Unterscheidung je Konnektor geht über den Namen nicht.
- Gelesen in `src/server.js:376–400`: Der Hook `execute.before` ersetzt Platzhalter in den
  Argumenten durch die Klarwerte, ohne Liste der Werkzeuge. Er läuft nach der Beobachtung oben auch
  für `<server>_<tool>`. Klarwerte gehen also an jeden Konnektor.

Nicht geprüft: der Lauf mit dem echten PII-Plugin und einem Konnektor (nur Code gelesen und Hooks
mit dem Probe-Plugin beobachtet).

## 7. Cache-Stabilität (Zusatz des Auftraggebers)

**Antwort:** Weg A (mit Code Mode), Weg B und die Sperre im Hook lassen den Anfang unverändert. Zwei
Dinge brechen ihn: ein geänderter Satz aus dem Hook „context“ (so arbeitet heute „Wissen je Chat“)
und Konnektoren mit `codemode:false`.

### a) Wo steht was

- Skill-Liste: im Systemtext (`<available_skills>`), eine einzige Systemnachricht.
- Werkzeuge eines Konnektors: im Systemtext als Katalog „Code Mode tools“, dazu `<mcp_instructions>`.
  Im `tools`-Parameter stehen nur 12 feste Werkzeuge (`edit`, `glob`, `grep`, `question`, `read`,
  `shell`, `skill`, `subagent`, `webfetch`, `websearch`, `write`, `execute`).
- Bei `codemode:false`: zusätzlich `direkt_probe_echo`, `direkt_probe_zeit` im `tools`-Parameter.

### b) Messung

Folge je Lauf: N1 (mit 13.900 Zeichen Text), N2, [N3], umschalten, nächste Nachricht, noch eine.
Anfang: alle 6 ausgelieferten Skills, Test-Skill, 2 Konnektoren; etwa 12.000 Tokens. „Treffer“ =
`cached_tokens` von `prompt_tokens`. canto: `kapitsa.prefill_ms`, in Klammern `cached_tokens`.

| Weg | Anfang unverändert | canto-4: Einlesen vor → nach | rhapsody-4.1: Treffer vor → nach → danach |
|---|---|---|---|
| A – Regeln der Sitzung, Code Mode | ja | 0,19 s (12.010) → 0,47 s (12.056); zweiter Lauf 0,19 s → 0,45 s | 11.648 von 11.898 → 11.776 von 11.981 → 11.776 von 11.994 |
| A mit `codemode:false` | **nein** (`tools` ändert sich) | 0,07 s (12.230) → **12,8 s (0)** | 11.904 von 12.039 → **4.224 von 11.972** → 11.776 |
| B – Skill-Route | ja | danach 0,24 s und 0,26 s (11.993 / 12.017) | 11.776 → 11.776 von 11.965 → 11.904 |
| C – Sperre im Hook + angehängter Hinweis | ja | danach 0,30 s und 0,27 s (12.035 / 12.020) | 11.648 → 11.776 von 11.955 → 11.776 |
| C – Satz im Hook „context“ geändert | **nein** (Systemtext ändert sich) | N2 0,10 s (12.046), N3 5,2 s (Rückfall, 7.862) → **23,5 s (0)**, beide Läufe | 11.776 von 11.912 → **4.096 von 11.928** → 11.776 |
| global: `enabled:false`, Trennen, `permissions` in `opencode.json` | ja (`<system-update>` angehängt) | nicht gemessen | nicht gemessen (nur Vergleich der Anfragen) |

Zur Messung:

- rhapsody-4.1 meldet die Zähler; opencode zeigt sie je Nachricht als `tokens.cache.read`
  (`cache.write` war immer 0). Für A, B und die Sperre im Hook je 2 Läufe mit gleichem Ergebnis.
  Für den geänderten Satz zählt nur der erste Lauf: Danach war auch der neue Anfang schon im Cache
  von DeepSeek.
- canto-4: Die Zeit bis zum ersten Token ist praktisch die Einlesezeit (`ttft` = `prefill_ms` + 30–100 ms).
- canto-4 fiel auch **ohne** Umschalten bei einzelnen Nachrichten auf `cached_tokens` = 7.843 zurück
  (genau das Ende des Systemtexts) und brauchte dann 5–9 s; meist bei der zweiten Nachricht eines
  Chats, dessen erste voll aus dem Cache kam. Das kam bei 12 Nachrichten vor und hängt nicht am Umschalten.
  Ursache nicht geklärt (Dienst von canto). Deshalb stehen in der Tabelle bei B und C nur die Werte
  nach dem Umschalten.

### c) Der Hook `context` aus `wiki/server.js`

`input.system.push({type:"text", text})` schreibt ans **Ende des Systemtexts** (geprüft: der Satz
stand als letzter Teil in der Systemnachricht, in keiner anderen Nachricht). Ändert sich der Satz,
ändert sich die erste Nachricht der Anfrage: 0 von 4 Nachrichten gleich. Das gilt für das bestehende
„Wissen je Chat“ (Satz „Knowledge collections in this chat: …“) und für den Ordner-Hinweis des
PII-Plugins (`src/server.js:301–311`). Jede Änderung der Auswahl im laufenden Chat kostet also heute
bei canto-4 das volle Einlesen (gemessen 23,5 s bei 12.000 Tokens) und bei rhapsody-4.1 den Treffer
für alles nach den ersten rund 4.000 Tokens. Solange der Satz gleich bleibt, bleibt der Anfang stabil.

Cache-stabile Alternative (geprüft): `PUT /api/experimental/session/<id>/instructions/entries/<key>`
mit `{"value":"…"}` → 204. Vor der ersten Nachricht gesetzt, steht der Wert im Systemtext. Später
gesetzt oder geändert, hängt opencode an:
`<system-update> The context under "wissen" changed and supersedes the previous value: <context key="wissen">…</context> </system-update>`.
`DELETE` → `The context under "wissen" no longer applies. Disregard it.` `GET …/instructions/entries` listet sie.
Nicht geprüft: ob ein Plugin diese Einträge ohne HTTP setzen kann.

### d) Werkzeuge später nachladen

Ja, das ist Code Mode. Der Katalog im Systemtext ist nur ein Ausschnitt; den Rest findet das Modell
mit `search(…)` in `execute`. Geprüft mit 42 Werkzeugen an einem Server: Im Systemtext stand
`- viele (42 tools, 1 shown)`; `search({query:'Zusatzwerkzeug 33', namespace:'viele'})` lieferte
`tools.viele.probe_extra_33` mit Signatur, der Aufruf lief. Kommt ein Server später dazu, steht seine
Beschreibung im angehängten `<system-update>`, nicht im Anfang. Nach welcher Regel opencode
auswählt, was „shown“ ist, wurde nicht geklärt.

### Folge für „Auf Anfrage“

Ein Konnektor oder Skill, der beim Start des Chats nicht dabei war, wird beim ersten Zuschalten als
`<system-update>` **angehängt**. Das ist kein Cache-Bruch: gemessen blieb der Anfang gleich (Sitzung
mit `deny` begonnen, dann `PATCH`). Neu eingelesen wird nur die angehängte Beschreibung. Abschalten
kostet ebenfalls nur die angehängte Mitteilung. Die alte Beschreibung bleibt im Anfang stehen und
kostet weiter ihre Tokens, bis der Chat verdichtet wird.

## Empfehlung

**Weg je Sitzung: A für Skills und für Konnektoren.** Kein Plugin mit Hooks für die Wahl je Chat.

| Stufe | Umsetzung |
|---|---|
| Aus | `policies` in `opencode.json`: `skill.use` bzw. `mcp.use` mit `deny`. Bei Konnektoren zusätzlich `enabled:false`, damit kein Programm startet. |
| Auf Anfrage | `permissions` in `opencode.json`: `deny` für `skill`/`<id>` bzw. `<server>_*`. Im Chat zuschalten: `allow` in die Regeln der Sitzung. |
| Immer dabei | keine globale Regel. Im Chat abschalten: `deny` in die Regeln der Sitzung. |

Damit gilt die Vorgabe auch in Terminal und Desktop, ohne dass dort jemand Sitzungen anlegt: Die
globale Regel wirkt in jeder Sitzung, die Wahl je Chat ist ein `PATCH` auf die Sitzung.

Regeln für brain-setup:

1. Konnektoren **nie** mit `codemode:false` eintragen. Sonst bricht jedes Umschalten den Cache.
2. Beim Umschalten: `GET /api/session/<id>`, eigene Regeln (`skill`/`<id>`, `<server>_*`) ersetzen,
   fremde Regeln behalten, `PATCH`. Danach dasselbe für alle Sitzungen mit `parentID` = dieser Chat
   (bestehende Unteragenten erben spätere Änderungen nicht).
3. Namen von Konnektoren so wählen, dass keiner mit `<anderer>_` beginnt (Platzhalter `<server>_*`).
4. Nach dem Schreiben von `opencode.json` ist kein Neustart nötig. Die Datei weiter parsen und
   `opencode plugin list` prüfen.
5. „Wissen je Chat“ auf angehängte Hinweise umstellen (`instructions/entries`), wenn die Auswahl im
   laufenden Chat wechselt. Heute bricht jede Änderung den Cache (Punkt 7c). Das ist eine eigene
   Änderung an `wiki/`, nicht Teil dieses Plans, sollte aber eingeplant werden.

Routen, die brain-setup nutzen soll:

| Zweck | Route |
|---|---|
| Liste und Zustand der Konnektoren | `GET /api/mcp`; Änderungen über `mcp.status.changed` in `GET /api/event` |
| Liste der Skills | `GET /api/skill` (ohne die per `policies` entfernten; die liest brain-setup aus dem Ordner) |
| Sofort trennen oder verbinden | `POST /api/experimental/mcp/<name>/disconnect` bzw. `/connect` |
| Dauerhaft ein, aus, neu, entfernen | `opencode.json` schreiben (`mcp`, `permissions`, `policies`) |
| Wahl je Chat | `GET` und `PATCH /api/session/<id>` (`permissions`); beim Anlegen `POST /api/session` |
| Anmelden | `POST /api/integration/<integrationID>/connect/oauth`, dann `GET …/oauth/<attemptID>` bis `complete` |
| Abmelden | `GET /api/credential` (nach `integrationID` suchen), `DELETE /api/credential/<id>` |
| Schlüssel | Datei neben `opencode.json`, im Eintrag `headers` mit `{file:…}` und `"oauth": false` |
| Ereignisse | `events/list` direkt beim Konnektor (Skizze in Punkt 5); Auslöser weiter über die Sitzung mit `automation.create` |
| Hinweis im Chat, cache-stabil | `PUT /api/experimental/session/<id>/instructions/entries/<key>` |

Vor Stufe 2 zu entscheiden (Punkt 6): Ergebnisse von `execute` voll prüfen (Option `fullTools` mit
`execute`) und das Demaskieren der Argumente für Konnektoren einschränken. Dafür muss der Hook den
Namen `<server>_<tool>` auswerten, nicht `execute`.

Nach jedem Update von opencode neu prüfen (`vorpruefung.py`, alle Zeilen müssen „OK“ sein):

- Werkzeuge von Konnektoren weiter über Code Mode, nicht im `tools`-Parameter.
- `PATCH /api/session/<id>` mit `permissions` und das angehängte `<system-update>` (Anfang unverändert).
- Aktionsname `<server>_<tool>` und Platzhalter `<server>_*`; `skill` mit der Skill-ID als `resource`.
- `allow` der Sitzung schlägt `deny` aus `opencode.json`.
- Alle Routen mit `experimental` im Namen; die Form `mcp.<name>` mit `enabled` (laut Schema veraltet).
- Routen der Anmeldung und `GET /api/credential`.
- Ob es eine HTTP-Route für die Ereignisliste gibt (dann entfällt die eigene Abfrage).
- Namen der Werkzeuge in den Hooks (`execute`, `<server>_<tool>`), wegen PII.

## Nicht geprüft (Übersicht)

- Echter OAuth-Server, echter Browser, Erneuern von Tokens, `opencode mcp auth|logout|add`.
- `PATCH` auf eine Sitzung, die gerade im Terminal oder im Desktop offen ist (gleiche Schnittstelle,
  aber nur am eigenen Probe-Dienst geprüft).
- `policies` in einem laufenden Chat (nur für neue Sitzungen geprüft).
- Neue Form `mcp.servers.<name>`; `codemode:false` in der Datei.
- Echtes PII-Plugin zusammen mit einem Konnektor.
- Zustellung von Ereignissen über „poll“ und „webhook“; Neuladen nach `list_changed`.
- Ursache der Cache-Rückfälle von canto-4 ohne Umschalten.
- Verdichten eines langen Chats (Compaction) nach dem Umschalten.
- Windows.
