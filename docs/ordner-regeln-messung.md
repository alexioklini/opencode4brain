# Ordner-Regeln: Messung mit opencode 2.5.1

Stand 2026-12-17. Gemessen mit dem echten opencode 2.5.1 (`~/.opencode/bin/opencode`, wie in
`setup/channels/beta.json`), eigener Dienst auf Port 18960 mit eigener Konfiguration und eigenen
Daten im Scratch-Ordner (`XDG_*`, `OPENCODE_DISABLE_CLAUDE_CODE=1`), Modell-Attrappe
`tools/konnektoren_vorpruefung/mock_llm.py` (ruft auf `CALL <werkzeug> <json>` genau dieses
Werkzeug). Kein echtes Modell, kein `~/.config/opencode`. Arbeitsordner `…/perm/work`, fremder
Ordner `…/perm/outside` (zur Gegenprobe auch ein Ordner unter `~`, danach gelöscht).
Regeln der Sitzung per `POST /api/session` bzw. `PATCH /api/session/<id>` mit `permissions`.
Rückfragen wurden über `/api/permission/request` gelesen und per `…/reply` beantwortet.

## Kurz

- **Dateiwerkzeuge** (read, write, edit, glob, grep, read auf Ordner) halten
  `external_directory` dicht. Der Arbeitsordner bleibt nutzbar.
- **Shell hält `external_directory` nicht.** Geprüft wird nur der Ordner, in dem der Befehl läuft
  (`workdir`, `cd`, `pushd`). `touch`, `rm`, `mv`, `cp`, `cat`, Umleitung `>`, `python3`, `sh -c`,
  `eval`, `~/…`, `../…` auf einen fremden Ordner laufen durch.
- **Symlink im Arbeitsordner** auf einen fremden Ordner: read und write laufen durch.
- **Harte Sperre = `policies` mit `tool.use`** und Ressource `<aktion>:<pfad>`, z. B.
  `{"action":"tool.use","resource":"edit:/pfad/*","effect":"deny"}`. Sie schlägt Regeln der
  Sitzung mit `allow` und gespeicherte »Immer erlauben«. `{"action":"edit",…}` als Policy wird
  still verworfen.

## 1. Formate

| Was | Ergebnis |
|---|---|
| `opencode.json` alt: `"permission": {"bash":"deny","external_directory":{"<pfad>/*":"deny"}}` | angenommen, umgeschrieben in `permissions`: `bash` wird zu `shell` |
| `opencode.json` neu: `"permissions": [{action, resource, effect}]` | angenommen (effect: allow, deny, ask) |
| `"policies": [{action, resource, effect}]` | nur Aktionen `provider.use`, `tool.use`, `experimental.tool.auto`, `experimental.permission.save`, `experimental.server.pair`, `integration.connect`, `integration.use`, `mcp.use`, `skill.use`, `plugin.use`, `websearch.use`; effect nur allow/deny. Andere Einträge (z. B. `edit`, `external_directory`) fehlen danach in `GET /api/config`, ohne Fehler; gültige Einträge daneben bleiben |
| Sitzung: `permissions` als Objekt (alte Form) | `400 Expected Permission.Ruleset` |
| Sitzung: `{"action":"bash",…,"deny"}` | angenommen, wirkt aber nicht (Aktion heißt `shell`) |
| Name der Aktion | `shell` (nicht `bash`); Datei schreiben/ändern = `edit` (auch das Werkzeug write) |
| Ressource von read/edit | im Arbeitsordner relativ (`a.txt`), außerhalb absolut |
| Ressource von external_directory | `<ordner>/*` (bei Datei der Ordner der Datei) |
| Vorgabe des Agenten build | `* * allow`, also ohne eigene Regel keine Rückfrage für fremde Ordner |

Änderungen an `opencode.json` wirken ohne Neustart, auch für laufende Sitzungen (Policies).

## 2. Dateiwerkzeuge, Sitzung: `external_directory` `*` deny, dann `<arbeitsordner>/*` allow

| Aufruf | Ergebnis |
|---|---|
| read Datei außerhalb (absolut und `../outside/o.txt`) | gesperrt: `Permission denied: external_directory` |
| write, edit außerhalb (auch `../outside/rel.txt`) | gesperrt |
| glob mit `path` außerhalb, grep mit `path` außerhalb, read auf Ordner außerhalb | gesperrt |
| glob `../outside/*` ohne `path` | kein Fehler, aber `No files found` (nichts gelesen) |
| read/write über Symlink `work/link -> ../outside` | **läuft durch** (Datei außerhalb gelesen und angelegt) |
| read, write, edit, glob, grep, read Ordner im Arbeitsordner | geht |
| nur `*` deny ohne allow für den Arbeitsordner | Arbeitsordner geht trotzdem (er ist kein »external directory«) |

Ein Werkzeug `list` gibt es in 2.5.1 nicht (Ordner liest read). `execute` (Code Mode) hat kein
`fs`; `tools.opencode` bietet keine Dateizugriffe.

## 3. Shell, gleiche Regeln

| Befehl auf fremden Ordner | Ergebnis |
|---|---|
| `touch /outside/x` | **durch** |
| `echo hi > /outside/x` | **durch** |
| `cd /outside && echo hi > x` | gesperrt (external_directory) |
| `pushd /outside && touch x` | gesperrt |
| `shell` mit `workdir` = fremder Ordner | gesperrt |
| `cp a.txt /outside/` | **durch** |
| `python3 -c "open('/outside/x','w')"` | **durch** |
| `sh -c 'echo > /outside/x'` | **durch** |
| `d=/out; echo > "$d"side/x` | **durch** |
| `cat`, `ls`, `rm`, `mv`, `eval "touch …"`, `touch ~/…`, `echo > ../outside/x` | **durch** |

Gegenprobe mit einem Ordner unter `~` statt `/tmp`: gleich (`touch`, `cat`, `rm`, `mv`, `eval`,
`~/…` durch; `cd`, `pushd` gesperrt). `/tmp` ist also keine Ausnahme.

Zusatz: eine Shell-Regel `{"action":"shell","resource":"*/outside*","effect":"deny"}` sperrt alles,
was den Pfad wörtlich nennt (auch in `python3 -c`, `eval`), aber nicht zur Laufzeit gebaute oder
relative Pfade (`"$d"side/x`, `touch ../outside/x` liefen durch).

## 4. Policies

Policies mit `tool.use`, Ressource `<aktion>:<ressource>` (aus dem Code von 2.5.1:
`hL(policies,"tool.use", action+":"+resource)`, geprüft nach den Deny-Regeln und vor allem anderen).
Sitzung erlaubte jeweils `external_directory` für den Ordner und `edit *`.

| Policy | Aufruf | Ergebnis |
|---|---|---|
| `tool.use` `edit:<outside>/*` deny | write, edit außerhalb | gesperrt: `Blocked by configuration policy` |
| dieselbe | read außerhalb | geht (nur edit gesperrt) |
| dieselbe | `echo hi > <outside>/p2.txt` (Shell) | **durch** |
| `tool.use` `edit:<config>/opencode.json` deny | edit und write auf `opencode.json` | gesperrt; andere Datei im selben Ordner geht |
| `tool.use` `external_directory:<outside>/*` deny | read, write, glob, Shell mit `workdir` dort | gesperrt |
| dieselbe | `cat <outside>/o.txt` (Shell) | **durch** |
| `tool.use` `shell:*opencode.json*` deny | `echo x >> …/opencode.json`, `cat …/opencode.json` | gesperrt |
| dieselbe | `f=open; echo x >> …/"$f"code.json` | **durch** (Datei wurde dabei kaputt geschrieben, der Dienst hing danach bis zur Reparatur) |
| `{"action":"edit",…}` bzw. `{"action":"external_directory",…}` als Policy | – | still verworfen, wirkt nicht |

Die Konfigurationsdatei selbst lässt sich also gegen die Dateiwerkzeuge sperren, nicht gegen die Shell.

## 5. »Immer erlauben« und Allow der Sitzung gegen Policy

| Fall | Ergebnis |
|---|---|
| Sitzung `external_directory <outside>/*` ask, Antwort `always` | gespeichert in `/api/permission/saved` (je Projekt); danach in derselben **und in neuen Sitzungen** ohne Rückfrage |
| danach Policy `tool.use external_directory:<outside>/*` deny dazu | gesperrt, auch in der laufenden Sitzung (`Blocked by configuration policy`) |
| Allow der Sitzung gegen Policy deny | Policy gewinnt (siehe 4.) |
| gespeichertes `always` gegen Deny-Regel der Sitzung | Deny gewinnt |
| gespeichertes `always` gegen Deny in `opencode.json` `permissions` | Deny gewinnt |
| Deny in `opencode.json` `permissions` gegen Allow der Sitzung | **Allow der Sitzung gewinnt** |

Reihenfolge laut Code: Deny aus Regeln (Agent + Datei + Sitzung, letzte passende Regel zählt) →
Policy `tool.use` deny → gespeicherte Freigaben → ask/allow.

## Folgerung

Ordner-Grenzen hält opencode 2.5.1 nur für die Dateiwerkzeuge. Für die Shell braucht es etwas
anderes (Sandbox auf Betriebssystemebene oder Plugin-Hook vor `shell`); Muster auf den
Befehlstext fangen nur wörtlich genannte Pfade. Symlinks im Arbeitsordner führen auch an den
Dateiwerkzeugen vorbei. Eine Sperre, die keine Sitzung aufheben kann, geht nur über `policies`
mit `tool.use`.

## Nachmessung: Ordnerliste je Chat (Agent-Regeln wie im Manifest)

Gleicher Aufbau, aber `HOME` im Scratch-Ordner (`…/perm/home`), Konfiguration in
`$HOME/.config/opencode` (`XDG_CONFIG_HOME=$HOME/.config`), Arbeitsordner `$HOME/work2`.
In `opencode.json`:
`"agent": {"Chat": {"permission": {"external_directory": {"*": "deny", "~/.config/opencode/*": "allow", "<abs>/x/*": "allow"}}}}`.
Sitzungen mit `"agent": "Chat"` angelegt.

### 1. Agent-Regeln in alter Form, `~`

- `GET /api/agent` zeigt Agent `Chat` mit `external_directory` `*` deny, dann
  `<HOME>/.config/opencode/*` allow (**`~` beim Laden aufgelöst**), dann `<abs>/x/*` allow.
- read `<HOME>/.config/opencode/t.txt` und `~/.config/opencode/t.txt`: geht.
- read und write in `<abs>/x/`: geht. read in `<HOME>/other/` (auch als `work2/../other/…`): gesperrt.
- Arbeitsordner: write geht.

### 2. Regel der Sitzung gegen Agent-Deny

| Regeln der Sitzung (PATCH) | Ergebnis in `other/` |
|---|---|
| `external_directory <other>/*` allow + `edit <other>/*` deny | read, glob, grep gehen; write und edit gesperrt (`Permission denied: edit`) |
| dieselben, Shell `echo x > <other>/sh.txt` und `touch` mit `workdir` = other | **durch** (Shell prüft edit nicht) |
| nur `external_directory <other>/*` allow | write geht |

Die Regel der Sitzung öffnet also einen Ordner trotz `*` deny des Agenten.

### 3. Skills aus dem Konfigurationsordner

| Agent-Regeln | skill `probe-skill` | read `skills/probe-skill/extra.txt`, glob im Skill-Ordner |
|---|---|---|
| `*` deny + `~/.config/opencode/*` allow | geht | geht |
| `*` deny ohne Freigabe des Konfigurationsordners | geht (Text des Skills kommt) | **gesperrt** (external_directory); das Laden des Skills gibt den Ordner nicht frei |

Wer Dateien neben `SKILL.md` braucht, braucht die Freigabe für den Skill-Ordner.

### 4. Unteragenten (Werkzeug `subagent`)

- Ein **neuer** Unteragent bekommt die Regeln der Sitzung als Kopie (`permissions` am Kind):
  allow für `other` → Kind liest `other`; deny für `other` → Kind gesperrt.
- Eine **spätere** Änderung am Eltern-Chat erreicht ein bestehendes Kind nicht (Kind bleibt allow,
  Eltern deny). Nachziehen wie bei Skills/Konnektoren (`subSessions`).
- **Die Agent-Regeln von `Chat` gelten im Kind nicht.** Das Kind läuft als Agent `general`
  (`* * allow`): es las `<HOME>/third/t.txt`, das der Eltern-Chat nicht lesen darf.
- Steht dieselbe Regel oben in `opencode.json` (`"permission": {"external_directory": {"*": "deny"}}`),
  gilt sie für alle Agenten: das Kind (`general`) war gesperrt.
