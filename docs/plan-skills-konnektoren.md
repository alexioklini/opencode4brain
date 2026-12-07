# Plan: Skills und Konnektoren in Brain Agent

Stand 07.12.2026 · Entscheidung vom 07.12.: Eine zentrale Stufe ist nur eine Vorgabe, nie bindend (kein Schloss mehr); im Chat lassen sich „Auf Anfrage“ und „Immer dabei“ zu- und wegschalten, „Aus“ nicht; die Anleitung steht bei jedem Skill. Zuvor umgesetzt und veröffentlicht mit brain-setup 0.17.0, Plugin `konnektoren` 1.0.0 und Wiki 2.0.1 (Stufen 0–4 und 6 für lokale Agenten). Offen: zentrale Liste der Konnektoren (Stufe 5), PII-Regeln für Konnektoren, Anmeldung an einem echten Dienst, Windows. Abweichungen vom Text unten stehen in „Ergebnis der Vorprüfung“ und in `docs/setup.md` Abschnitt 16 (u. a.: Befehl im Terminal `/skills-chat`; „Angemeldet“ statt Benutzername; kein Plugin-Ordner für die zentrale Liste, das Plugin `konnektoren/` trägt die Wahl je Chat für Terminal und Desktop). Betrifft brain-setup (`setup/`, zuletzt 0.16.0),
ein neues Plugin `konnektoren/` und das Manifest. Klickbarer Entwurf: `skills-konnektoren-mockup.html`.

**Kurz:** Brain Agent bekommt zwei neue Seiten, „Skills“ und „Konnektoren“. Jeder Eintrag hat eine
von drei Stufen: Aus, Auf Anfrage, Immer dabei. Oben im Chat stehen zwei neue Knöpfe. Dort schaltet
der Benutzer Skills und Konnektoren nur für diesen Chat ein und aus, wie heute bei „Wissen“.

## Begriffe

| Begriff in der Oberfläche | Bedeutung | Intern |
|---|---|---|
| Skill | Eine Anleitung, die der Agent bei Bedarf lädt | Ordner mit `SKILL.md` |
| Konnektor | Eine Verbindung zu einem anderen System | MCP-Server (`mcp` in `opencode.json`) |
| Vorgegeben | Kommt zentral auf jedes Gerät | Plugin + Manifest |
| Eigene | Hat der Benutzer selbst hinzugefügt | lokaler Eintrag |
| Ereignisse | Die Ereignisse, die ein Konnektor auslösen kann | MCP-Ereignisse (`server`, `event`, `args`), heute schon Auslöser für Agenten |

Das Wort „MCP“ steht in keiner Oberfläche (Regel „GUI ohne Interna“).

## Ausgangslage (geprüft am 06.12.2026)

- **Skills:** 6 Skills liegen in `<configDir>/skills`. Die Plugins kopieren sie beim Start dorthin;
  `brain-agenten` schreibt brain-setup selbst (`setup/local_cli.go:295`). Skills von Claude Code
  sind abgeschaltet (`setup/apply.go:609`). Eine Anzeige oder ein Abschalten gibt es nicht.
- **Konnektoren:** Niemand schreibt heute `mcp` in `opencode.json`. brain-setup lässt eigene
  Einträge unberührt (`setup/merge_test.go:14`, `docs/setup.md:229`). Der Weg für zentrale
  Einträge ist da (`config.settings` im Manifest, erzwungen oder als Vorgabe), wird aber nicht genutzt.
- **Vorlage „Wissen je Chat“:** Knopf in `drawChatBar` (`setup/ui/app.js:954`), Fenster in
  `setup/ui/wissen.js:796–916`, Route `POST /api/wissen/chat`, Datei je Sitzung, Wirkung über
  Hooks im Plugin (`wiki/server.js:340–365`).
- **opencode 2.4.4:** `GET /api/skill`, `GET /api/mcp`, `GET /api/integration` und
  `GET /api/permission/saved` antworten (mit einem Probe-Dienst getestet). Der Ereignisstrom
  `GET /api/event` wird schon gelesen (`setup/pii_review.go:263`).
- **Nicht geprüft** (nur Namen im Programm gefunden): Verbinden und Trennen
  (`/api/experimental/mcp/:server/connect|disconnect`), Anmeldung im Browser
  (`/api/integration/:id/connect/oauth…`), Skills je Sitzung
  (`/api/experimental/session/:id/skill`), Ereignisse `mcp.status.changed`, `mcp.tools.changed`.

## Festlegungen des Auftraggebers (06.12.2026)

1. **Eigene Konnektoren** sind zentral schaltbar (Manifest), Vorgabe „nein“. Eigene Skills sind erlaubt.
2. **Ereignisse** sind die möglichen Ereignisse, die ein Konnektor auslösen kann. Kein Verlauf,
   kein Protokoll.
3. **Terminal und Desktop** bekommen die Wahl je Chat zugleich mit der App.
4. **Zwei eigene Menüpunkte**, „Skills“ und „Konnektoren“, wie „Wissen“ und „Agenten“.
5. **Cache-stabil.** Das Dazu- oder Wegschalten in einem laufenden Chat darf den schon gesendeten
   Anfang der Unterhaltung nicht ändern (System-Prompt, Werkzeugdefinitionen, Skill-Liste), sonst
   verfällt der Cache. Neues darf nur hinten dazukommen. Zwei Fälle zählen:
   - **canto-4** (lokal): Ein geänderter Anfang wird ganz neu eingelesen; der Benutzer wartet lange
     auf das erste Wort. Das ist der wichtigere Fall.
   - **rhapsody-4.1** (DeepSeek, über den Router): Die folgenden Turns sollen den Cache treffen (Kosten).

## Ergebnis der Vorprüfung (06.12.2026)

Belege und Messwerte: [plan-skills-konnektoren-0-ergebnis.md](plan-skills-konnektoren-0-ergebnis.md).
Wo der Abschnitt „Umsetzung“ unten etwas anderes sagt, gilt dieser Abschnitt.

- **Weg je Chat: Regeln der Sitzung (Weg A).** Die Wahl je Chat ist nur die Regel-Liste der Sitzung;
  es gibt keine eigene Datei je Chat und kein Plugin mit Hooks dafür.
- **Cache-stabil.** opencode friert den Anfang einer Sitzung ein und hängt Änderungen als Mitteilung
  an. Gemessen beim Umschalten: canto-4 0,19 s → 0,47 s Einlesezeit, rhapsody-4.1 11.648 → 11.776
  Tokens aus dem Cache. Auch das erste Zuschalten eines „Auf Anfrage“-Eintrags wird nur angehängt.
- **Stufen in `opencode.json`:** „Aus“ = `policies` (`skill.use`, `mcp.use`) und abgeschalteter
  Konnektor; „Auf Anfrage“ = `permissions` mit `deny`, im Chat hebt `allow` der Sitzung es auf;
  „Immer dabei“ = keine Regel, im Chat schaltet `deny` der Sitzung ab.
- **Nie `codemode: false`** an einem Konnektor: Dann stehen seine Werkzeuge im Anfang, und jedes
  Umschalten bricht den Cache (canto-4 12,8 s, rhapsody-4.1 11.904 → 4.224).
- **Anmeldung** über die Routen von opencode; einen Benutzernamen liefert opencode nicht. Die
  Oberfläche zeigt „Angemeldet“ und „Abmelden“.
- **Ereignisse:** opencode gibt die Liste nicht über seine Schnittstelle heraus. brain-setup fragt
  den Konnektor selbst mit `events/list`.
- **Wissen je Chat** bricht heute bei jeder Änderung der Auswahl den Cache (canto-4 23,5 s). Das wird
  im Wiki-Plugin mit behoben.
- **PII:** Ergebnisse von Konnektoren werden heute nur nach Mustern geprüft, und Platzhalter in den
  Aufrufen werden für jedes Werkzeug aufgelöst. Entscheidung des Auftraggebers offen.

## Ziel

### Drei Stufen je Eintrag

| Stufe | Wirkung | In neuen Chats |
|---|---|---|
| Aus | Der Agent kennt den Eintrag nicht | nicht wählbar |
| Auf Anfrage | Der Benutzer kann ihn im Chat einschalten | nicht dabei |
| Immer dabei | Der Eintrag ist in jedem Chat vorbelegt | dabei, abschaltbar |

Die Stufen entsprechen „Auf Anfrage“ und „Immer dabei“ bei den Wissenssammlungen. Zentral kann eine
Stufe vorgegeben werden. Sie ist nur eine Vorgabe: Der Benutzer kann jede Stufe selbst ändern.

### Linkes Menü und Übersicht

„Skills“ und „Konnektoren“ sind zwei Menüpunkte. Jeder öffnet eine Übersicht, die wie die Seite
„Wissen“ gebaut ist (`wissensPage`, `setup/ui/wissen.js:146`):

- Kopf mit dem Knopf „Neu“.
- Reiter „Alle“, „Eigene“, „Vorgegeben“.
- Je Zeile: Name, darunter Herkunft und bei Konnektoren der Zustand; die Auswahl der Stufe
  („Aus“, „Auf Anfrage“, „Immer dabei“; immer änderbar); der Knopf „Öffnen“.
- „Öffnen“ führt zu den Einstellungen des Eintrags.

Verwaltet wird nur hier. Das Fenster im Chat hat keinen Knopf „Verwalten“.

### Seite „Skills“

- „Öffnen“ zeigt die Einstellungen des Skills: Stufe, Beschreibung, Agenten, die ihn nutzen, und die
  Anleitung zum Lesen (bei jedem Skill). Vorgegebene Skills zeigen die Version. Eigene Skills zeigen den Ordner und
  haben „Name“, „Bearbeiten“ und „Entfernen“.
- „Neu“ nimmt einen Ordner mit einem Skill auf.

### Seite „Konnektoren“

- Zustand je Konnektor: Verbunden, Anmeldung nötig, Nicht erreichbar.
- „Öffnen“ zeigt die Einstellungen des Konnektors. Bei eigenen Konnektoren sind Name, Beschreibung,
  Art und Art der Anmeldung änderbar, dazu „Entfernen“:
  - **Anmeldung:** „Anmelden“ öffnet den Browser; danach steht dort der Benutzername und „Abmelden“.
    Bei der Art „Schlüssel“ steht dort ein Feld. Bei „Nicht nötig“ steht nichts zur Wahl.
  - **Adresse** oder **Programm:** bei eigenen Konnektoren änderbar, bei vorgegebenen nur Anzeige.
  - **Ereignisse:** die Liste der Ereignisse, die dieser Konnektor auslösen kann. Je Zeile der Name
    und die Agenten, die darauf starten. „+ Agent“ öffnet einen neuen Agenten mit
    „Wenn etwas passiert“ und diesem Ereignis.
- „Neu“ (nur wenn zentral erlaubt): Name, Art (Adresse im Netz oder Programm auf diesem Gerät), Adresse, Anmeldung.

### Im Chat

- Zwei Knöpfe neben „Wissen“: **Skills** und **Konnektoren**, jeder mit Zähler.
- Das Fenster ist das von „Wissen“: Suche, „Dabei“, „Nicht dabei“, Schalter, „Zurücksetzen“.
- Ein Konnektor ohne Anmeldung zeigt „Anmeldung nötig“. Jeder Eintrag hat einen Schalter; was auf
  „Aus“ steht, fehlt im Fenster.
- Die Wahl gilt für den Chat und seine Unteragenten. Sie bleibt nach einem Neustart erhalten.

## Umsetzung

### 0. Vorprüfung (vor jeder weiteren Arbeit)

Ein Skript wie `tools/ansichten_modelltest.py` klärt mit echtem opencode 2.4.4, canto-4 und rhapsody-4.1:

1. Schaltet `mcp.<name>.enabled` einen Konnektor ohne Neustart des Dienstes ab? Wenn nein:
   Reicht Trennen über die Schnittstelle?
2. Wie startet und beendet man die Anmeldung im Browser, und wo liegen danach die Zugangsdaten?
3. Welcher Weg schaltet **je Sitzung**? Reihenfolge der Versuche:
   - **A** Regeln der Sitzung (`permissions` mit `action: "skill"` bzw. dem Werkzeug des Konnektors,
     `effect: "deny"`), auch nachträglich änderbar?
   - **B** die Route für Skills je Sitzung.
   - **C** Hooks im Plugin wie bei Wissen: Aufruf vor der Ausführung ablehnen, dazu ein Satz im Kontext.
4. Verschwinden bei A oder B die Werkzeuge eines abgeschalteten Konnektors aus dem Kontext?
   Bei C bleiben sie drin und kosten Token.
5. Die Liste der Ereignisse ist MCP-Standard: Erweiterung „Events“ (`io.modelcontextprotocol/events`,
   SEP-3415, ab Protokollstand 2026-07-28). Ein Konnektor, der sie anbietet, beantwortet `events/list`
   mit seinen Ereignisarten und deren Filtern; Änderungen meldet er mit
   `notifications/events/list_changed`. opencode 2.4.4 enthält diese Methoden (`events/list`,
   `events/subscribe`, `events/poll`, `events/stream`). Zu klären bleibt nur: Über welche Route gibt
   opencode das Ergebnis von `events/list` heraus? Wenn über keine: brain-setup fragt den Konnektor
   selbst mit `events/list`. Ein Konnektor ohne die Erweiterung hat keinen Abschnitt „Ereignisse“.

6. **Cache:** Wo stehen Skill-Liste und Werkzeugdefinitionen in der Anfrage ans Modell? Welcher Weg
   lässt sie beim Umschalten unverändert? Gemessen an der mitgeschnittenen Anfrage, bei canto-4 an
   der Zeit bis zum ersten Wort vor und nach dem Umschalten, bei rhapsody-4.1 an den Cache-Zählern. Dieselbe Frage gilt für den Satz von „Wissen je Chat“.

Ergebnis als `docs/plan-skills-konnektoren-0-ergebnis.md`. Wegen Festlegung 5 gilt vorab: Die
Definitionen bleiben im Chat stehen; gesperrt wird bei der Ausführung, und ein angehängter Hinweis
sagt dem Modell, was gerade dabei ist (Weg C). Die Wege A und B kommen nur in Frage, wenn die
Messung zeigt, dass sie den Anfang nicht ändern.

### 1. Plugin `konnektoren/` (eigenes Plugin, eigener Tag)

- Trägt die zentrale Liste `connectors.json`: Name, Anzeigename, Beschreibung, Art, Adresse,
  Anmeldung, vorgeschlagene Stufe. Dieselbe Datei nennt die Stufen der vorgegebenen Skills.
- Trägt die Hooks für die Wahl je Chat (nur bei Weg C nötig) und das gleiche Fenster für Terminal
  und Desktop (wie `src/wissen.js`).
- Schreibt **nicht** selbst in `opencode.json`.

### 2. brain-setup

- **Eintragen:** brain-setup liest `connectors.json` aus dem installierten Plugin und führt die
  Einträge mit `mergeConfig` nach `/mcp/<name>` zusammen (die Stufe ist nur eine Vorgabe).
  Sicherung und Prüfung der Datei bleiben wie heute.
- **Herkunft:** Ein Eintrag aus `connectors.json` ist „Vorgegeben“, jeder andere `mcp`-Eintrag
  „Eigene“. Bei Skills gilt dasselbe über die Liste der Skills in den Plugins.
- **Stufe:** Datei `<configDir>/brain-faehigkeiten.json` (`skills`, `connectors`, je Name die Stufe).
  „Aus“ setzt bei Konnektoren zusätzlich `enabled: false`.
- **Je Chat:** Datei `<configDir>/brain-chats/<Sitzung>.json` mit den Abweichungen von der Vorgabe,
  Löschung nach 90 Tagen wie bei Wissen.
- **Schlüssel:** eigene Datei mit Verweis `{file:…}` wie in `credentials.go`, nie in `opencode.json`.
- **Ereignisse:** Das sind dieselben Ereignisse wie der Auslöser „Wenn etwas passiert“ bei den
  Agenten (`run.event` mit `server`, `event`, `args`; `docs/agents-contract.md`). Es gibt eine Quelle
  und zwei Stellen, die sie zeigen:
  - Quelle: `events/list` des Konnektors (MCP-Erweiterung „Events“), für vorgegebene und eigene
    Konnektoren gleich; neu geladen bei `notifications/events/list_changed`.
  - Seite des Konnektors: die Liste, je Ereignis die Agenten, die darauf starten (aus
    `brain-agents.json`), und „+ Agent“.
  - Agenten-Editor (`setup/ui/local.js:349`): Bei „Wenn etwas passiert“ wählt der Benutzer
    Konnektor und Ereignis aus dieser Liste. Heute lässt sich das Ereignis dort nicht wählen; es
    kommt nur aus dem Chat (Skill brain-agenten). Die Filter des Ereignisses werden zu Feldern (`args`).
  - Ein Agent, dessen Konnektor „Aus“ ist oder fehlt, zeigt das als Fehler an der Karte.
  Es wird nichts mitgeschrieben. Am Vertrag ändert sich für Ereignisse nichts.
- **Routen:** `GET /api/skills`, `GET /api/connectors`, `POST /api/skills/*`, `POST /api/connectors/*`
  (mode, add, remove, login, logout, key, chat), neuer `ev.kind` für Zustand und Ereignisse.
- **Oberfläche:** `setup/ui/faehigkeiten.js` vor `app.js`; Menüpunkte in `drawSide`, Zweige in
  `drawPane`, Knöpfe in `drawChatBar`. Das Fenster von Wissen wird zu einem gemeinsamen Baustein.
- **Agentenläufe:** `specialAgent` bekommt `skills` und `connectors` (Listen von Namen), gesetzt
  beim Anlegen der Sitzung wie `setKnowledge`. Dafür: `docs/agents-contract.md` und Router anpassen.

### 3. Reihenfolge

| Stufe | Inhalt | Ergebnis |
|---|---|---|
| 0 | Vorprüfung | Weg je Sitzung steht fest |
| 1 | Seiten „Skills“ und „Konnektoren“ nur zur Anzeige, mit Zustand | Benutzer sieht, was da ist |
| 2 | Stufen, Hinzufügen, Entfernen, Anmeldung, Schlüssel | Verwaltung vollständig |
| 3 | Knöpfe im Chat, Wahl je Chat – in der App, im Terminal und im Desktop zugleich | Hauptwunsch erfüllt |
| 4 | Ereignisse | Liste je Konnektor; Auswahl von Konnektor und Ereignis im Agenten-Editor |
| 5 | Zentrale Liste im Plugin, Manifest | ausrollbar auf alle Geräte |
| 6 | Agenten mit `skills` und `connectors` | Vertrag und Router |

Vor dem Release: Doku (`README`, `docs/setup.md`), Skills prüfen, GUI ohne Interna, `opencode.json`
parsen und `opencode plugin list`, Test mit canto-4 und rhapsody-4.1.

## Risiken

- **PII:** Ein Konnektor sendet Daten an ein anderes System. Der PII-Schutz kennt heute nur feste
  Namen von Werkzeugen (`src/core.js:108–111`); Werkzeuge von Konnektoren sind nicht darunter.
  Vor Stufe 2 muss feststehen, wie Aufrufe und Ergebnisse von Konnektoren geprüft werden. Vorschlag:
  Ergebnisse voll prüfen, Aufrufe nach außen nur mit Platzhaltern, Klarwerte nur für vorgegebene Konnektoren.
- **Eigene Konnektoren in der Bank:** Ein eigener Konnektor kann Daten an beliebige Adressen senden.
  Deshalb der Schalter im Manifest (Festlegung 1).
- **Experimentelle Schnittstellen:** Mehrere Routen heißen `experimental`. Bei `policy: exact` im
  Manifest ist das tragbar; nach jedem opencode-Update muss die Vorprüfung neu laufen.
- **`opencode.json`:** Ein Syntaxfehler schaltet die Plugins still ab. Deshalb schreibt nur brain-setup.
- **Token:** Bei Weg C bleiben die Werkzeuge abgeschalteter Konnektoren im Kontext. Das ist gewollt:
  Sie liegen im Cache und kosten wenig; ein Umbau des Anfangs kostet bei jedem Umschalten voll.
  Offen ist, was ein „Auf Anfrage“-Konnektor kostet, der beim Start des Chats nicht dabei war.

## Offen

- Welche Konnektoren zuerst zentral kommen, und mit welcher Anmeldung (Auftraggeber: kommt später).
  Stufe 5 wartet darauf; die Stufen 0–4 nicht.
