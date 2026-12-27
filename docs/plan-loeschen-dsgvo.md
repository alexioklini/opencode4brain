# Plan: Chats automatisch löschen, Nutzer löschen, Datenschutz-Auskunft (DSGVO)

Stand 17.12.2026, Betreiber-Auftrag:

1. **Chats automatisch löschen**, wenn sie X Tage weder benutzt noch geöffnet wurden. Mit dem Chat gehen
   seine Arbeitsdateien; Ergebnisse dürfen bleiben – beides wählt der Nutzer. Die PII-Daten des Chats
   im PII-Dienst werden gelöscht. Die Frist ist eine Vorgabe im Manifest, der Nutzer kann sie ändern
   (Tage, Wochen, Monate, Jahre, nie).
2. **Nutzer im LLM-Router löschen**; im Hintergrund werden auch seine Daten im PII-Dienst gelöscht.
3. **Datenschutz-Auskunft je API-Schlüssel** im Router: Die Verwaltung gibt Suchbegriffe ein, alle
   Geräte mit diesem Schlüssel suchen in Chats, Wissen, Arbeits- und Ergebnisdateien; daraus wird ein
   Bericht, und die Funde lassen sich löschen.

Ausgangsstand: Brain Setup 0.33.2 (Beta 179), Plugin 0.27.1, PII-Dienst 1.10.1, Router 0.1.316.
**Beta-Limit:** Beta 180 ist die letzte, die ohne Rückfrage veröffentlicht werden darf – jede Stufe
hier braucht danach die Freigabe des Betreibers.

## Was es heute schon gibt (aus dem Code)

| Baustein | Stand | Ort |
|---|---|---|
| Chats | opencode-Dienst, SQLite `~/.local/share/opencode/opencode.db` (Tabelle `session_v2` mit `time_created`, `time_updated`, `time_viewed`, `time_idle`, `time_archived`; Inhalte in `session_message`, `session_part`, `blob`, `event`). Brain Setup spricht nur die HTTP-Schnittstelle: `GET /api/session?…&archived=false`, `GET /api/session/active`, `PATCH /api/session/{id}` (`archived`), `DELETE /api/session/{id}` (heute nur für leere neue Chats, `discardChat`) | `setup/chat.go` |
| Chat-Ordner | `location.directory` des Chats; oft der Home-Ordner | `setup/sessions.go` `workDir` |
| Arbeitsdateien | `<Chat-Ordner>/.opencode/work/<Chat-ID>`, ohne Projekt `<Temp>/opencode/<Chat-ID>` – eindeutig dem Chat zugeordnet | `src/server.js` `folders()`, Manifest `folders.work` |
| Ergebnisse | `<Chat-Ordner>/Ergebnisse`, ohne Projekt `~/Documents/opencode`. **Nicht je Chat vermerkt**: das Plugin erkennt »vom Chat angelegt« nur über die Entstehungszeit der Datei | `src/server.js` `result()`, Manifest `folders.output` |
| Textfassungen | `<Ordner>/.opencode/files/<Name>.<8 hex>.md` (Office/PDF) – gehören zum Dokument, nicht zum Chat | `src/office.js` |
| Wissen je Chat | `~/.config/opencode/llm-wiki-chats/<Chat-ID>.json` (nach 90 Tagen aufgeräumt); Sammlungen unter `~/Wissen/<Name>` oder auf einer Freigabe | `wiki/` |
| Papierkorb | `~/.brain-setup/papierkorb/<Datum>/<Zeit>-<n>/` mit `liste.json` (woher, wann, Chat, Befehl), 30 Tage | `src/rueckfrage.js` |
| Auswertungen | `~/.brain-setup/auswertungen/` | `setup/board*.go` |
| PII-Dienst | Werte je Chat (`entities`, `surfaces`, `aliases`, `findings`, `column_members`, `session_counts`), Besitzer je Chat (`session_owners`), Personen (`people`), Entscheidungen je Chat/Nutzer/Team/alle (`decisions` mit `raw_sample` im Klartext – Nutzer-Entscheidungen sind zugleich die »Stimmen«), Spaltenregeln, Fund-Zwischenspeicher (`detections`), Protokoll (`events`). `DELETE /v1/sessions/{id}` (eigener Chat mit Nutzerschlüssel) löscht Werte, Chat-Entscheidungen, Besitz und merkt den Chat in `session_forgotten` (nächste Anfrage wird voll durchsucht). Wöchentlicher Lauf löscht Chats ohne Anfrage seit 30 Tagen. **Kein** Löschen einer Person, **keine** Suche nach Werten | `pii-vault/pii_vault/engine.py`, `app.py` |
| Router → PII-Dienst | **Keine Verbindung.** Der PII-Dienst fragt den Router (`/v1/identity`), nie umgekehrt | `pii-vault/pii_vault/identity.py`, llm-router `CLAUDE.md` |
| Router → Gerät | **Keine Verbindung.** Geräte melden sich (`POST /v1/devices/report`) und fragen jede Minute `GET /v1/devices/command?device_id=` nach **einem** offenen Auftrag, Art nur `update`; Antwort über `POST /v1/devices/command` | llm-router `router/devices.py`, `setup/agent.go` `pollCommand` |
| Nutzer löschen | `DELETE /users/{id}` löscht Person, Teams, Nutzerschlüssel (Kaskade). Übrige Tabellen mit `user_id` bleiben: `devices`, `request_log`, `feedback` (mit Chat-Verlauf!), `agent_runs`, `agent_submissions`, `agent_shares` | llm-router `router/users.py`, `router/api/admin.py` |

**Wichtig für Stufe 6:** Ein heutiges Gerät behandelt jeden Auftrag, der nicht `update` heißt, als
»zurückgenommen« und verwirft dabei ein angekündigtes erzwungenes Update (`agent.go`, `c.Kind !=
"update"`). Neue Auftragsarten dürfen deshalb **nicht** über `/v1/devices/command` laufen.

## Grundsätze dieses Plans

- **Ein Löschweg für alles.** Einzeln löschen, automatisch löschen, Datenschutz-Löschung und
  Nutzer-Löschung rufen auf dem Gerät dieselbe Routine `chatLoeschen` (Stufe 2) – mit Schaltern
  »Papierkorb ja/nein«, »Arbeitsdateien«, »Ergebnisse«.
- **Nie löschen, was benutzt wird:** laufende oder wartende Chats, ein Chat, der im Fenster, im
  Terminal oder in der Desktop-App offen ist, ein Chat, der in den letzten 24 Stunden benutzt oder
  geöffnet wurde (auch bei kürzerer Frist), ein als »Behalten« markierter Chat (nur für das
  automatische Löschen). Ein Datenschutz-Löschauftrag für einen laufenden Chat **wartet**, bis der
  Chat ruht, und meldet das.
- **Papierkorb – Entscheidung:** Automatisches und einzelnes Löschen legen den Chat **in den
  Papierkorb** (30 Tage, wie die Rückfragen-Sicherung). Begründung: eine Frist trifft auch Chats nach
  Urlaub oder Krankheit; ein Fehler muss sich ohne Verwaltung beheben lassen; die Daten bleiben auf
  demselben Gerät, nichts wird zusätzlich verteilt; der Papierkorb ist ohnehin 30 Tage begrenzt.
  **Datenschutz-Löschung und Nutzer-Löschung löschen endgültig** (Art. 17: unverzüglich) – samt der
  Papierkorb-Einträge, in denen die Funde liegen. Die PII-Daten eines Chats werden **sofort** beim
  Weglegen gelöscht, nicht erst nach 30 Tagen: sie lassen sich bei einer Wiederherstellung neu
  bilden (`session_forgotten` sorgt für die volle Durchsuchung).
- **Datensparsam zum Router:** Eine Suche schickt nur Fundstellen (Art, Ort, Datum, Zahl der Treffer
  je Suchbegriff) – keinen Inhalt. Ausschnitte nur auf ausdrückliche Wahl und gedeckt (Stufe 7).
  Suchbegriffe werden beim Abschluss der Anfrage im Router und auf den Geräten gelöscht.
- **Nur eigene Ablagen werden gelöscht:** Brain löscht automatisch nur, was es selbst angelegt hat
  (Chats, Arbeitsordner, vom Chat erzeugte Ergebnisse, Wissensseiten und Zwischenstände,
  Papierkorb, Auswertungen). Treffer in Dokumenten des Nutzers oder in Quellen einer Sammlung werden
  gemeldet (»nur von Hand löschbar«), nicht gelöscht.
- **Oberflächen ohne Interna:** keine Chat-IDs, Tabellen, Pfade von Brain-Interna, keine Wörter wie
  Session, Vault, Job, Tombstone in Brain Agent und Router-GUI.
- Mac und Windows gleich; Unterschiede bei den Rändern (Stufe 2, 7).

## Stufen und Reihenfolge

```
0 Vorklärung ─► 1 Ergebnisse je Chat (Plugin) ─► 2 Chat löschen (einzeln) ─► 3 Automatisch löschen
                                                        │
4 PII-Dienst: Person löschen, Suche, Auftragskanal ─────┼─► 5 Nutzer löschen im Router
                                                        │
6 Gerätekanal »Aufträge« (Router + Brain Setup) ────────┴─► 7 Datenschutz-Suche ─► 8 Datenschutz-Löschung
9 Doku, Abnahme-Bereich, Ausrollen (begleitend je Stufe)
```

Stufen 1–3 (Gerät) und 4–6 (Router/PII-Dienst) laufen parallel. 7 braucht 2, 4 und 6; 8 braucht 7.

---

## Stufe 0 – Vorklärung opencode (0,5–1 Tag, keine Version)

Auf dem Dev-Mac mit einem Wegwerf-Chat (nicht mit echten Mails/Daten), danach auf win-test:

1. Löscht `DELETE /api/session/{id}` auch **Unter-Chats**, `session_message`, `session_part`,
   `event`-Zeilen (`aggregate_id`), verwaiste `blob`-Einträge, `tool-output`-Dateien, Rückfragen,
   Formulare? Bleibt Inhalt in freien Seiten der SQLite-Datei (dann nach Löschläufen
   `VACUUM`/`incremental_vacuum` nötig – nur, wenn der Dienst das zulässt)?
2. **Snapshots** `~/.local/share/opencode/snapshot/<Projekt>`: enthalten Dateiinhalte der Projekte
   (Git-Objekte), nicht je Chat. Klären, ob opencode sie selbst räumt und ob `snapshot: false` für
   Brain sinnvoll ist (sie dienen dem Rückgängig-Machen im Chat). Ergebnis als Entscheidung in die
   offenen Fragen.
3. Wann setzt opencode `time_viewed` – auch beim Anzeigen im Brain-Agent-Fenster (Proxy) und im
   Terminal? Sonst setzt Brain Setup selbst einen »zuletzt geöffnet«-Wert (Stufe 3).
4. `opencode export <id>` / `opencode import`: vollständig (Unter-Chats, Anhänge) und unter Windows
   lauffähig? Grundlage für Papierkorb und Wiederherstellen.
5. Gibt es `GET /api/session/{id}/message` seitenweise für sehr lange Chats (Suche, Stufe 7)?

Ergebnis: kurzer Abschnitt »Ergebnis Stufe 0« in diesem Plan; ohne vollständiges Löschen in opencode
keine Stufe 8 (sonst müsste Brain Setup direkt in die opencode-Datenbank schreiben – nur als
letzter Ausweg, mit Versionsprüfung).

### Ergebnis Stufe 0 (Teil 1, 17.12.2026, opencode 2.5.1, abgetrennter Datenordner auf dem Dev-Mac)

- **Ablage eines Chats:** `session_v2` (Unter-Chat mit `parent_id`), `session_message`, `session_part`,
  `instruction_state` (je Chat), `event_sequence` (`aggregate_id` = Chat). `event`, `blob` blieben
  leer. **Zusätzlich** liegen Ausgaben von Shell-Befehlen als Dateien unter
  `<Daten>/opencode/shell/<Projekt-Hash>/sh_<id>.out` – mit Inhalt (also auch PII); sie hängen nicht
  am Chat, sondern am Shell-Aufruf. Muss Stufe 2 mit aufräumen (über die `callID`/Shell-Kennung der
  Teile des Chats).
- **Zwischenstände (snapshot):** Nur in Git-Projekten. Je Projekt ein eigenes Git-Verzeichnis
  `<Daten>/opencode/snapshot/<Projekt-Hash>/<Hash>/` ohne Refs, nur lose Objekte (Dateiinhalte im
  Klartext, gepackt). Welche Stände ein Chat nutzt, steht in seinen Nachrichten
  (`"snapshot":{"start":…,"end":…}`). **Löschen mit dem Chat (Entscheidung 12):** nach dem Löschen
  die Stände aller übrigen Chats des Projekts vorübergehend als Refs setzen, `git gc --prune=now`,
  Refs wieder entfernen – so geht nur, was allein der gelöschte Chat brauchte; »Rückgängig« der
  übrigen Chats bleibt.
- **`time_viewed`:** blieb bei Chats über `opencode run` leer. Brain Setup vermerkt deshalb selbst,
  wann ein Chat im Fenster geöffnet wurde (Stufe 3), und nimmt sonst `time_updated`.
- **`opencode session export <id>`** schreibt `{info, messages}` – **nur den Chat selbst, ohne
  Unter-Chats** (8 von 13 Nachrichten). Der Papierkorb muss jeden Unter-Chat eigens exportieren.
- `pragma auto_vacuum = 0`, WAL: gelöschte Inhalte bleiben in freien Seiten, bis `VACUUM` läuft.
- **`opencode session delete <id>`** (= `DELETE /api/session/{id}`, mit Freigabe des Betreibers im
  abgetrennten Datenordner geprüft) löscht den Chat **mit seinen Unter-Chats** samt `session_message`,
  `session_part`, `instruction_state` und `event_sequence`. **Nicht** gelöscht werden die
  Shell-Ausgaben (`shell/…/sh_<id>.out`) – die räumt Stufe 2 selbst.
- **Reste in der Datenbankdatei:** Text des gelöschten Chats stand danach noch in freien Seiten der
  Datei (9 Treffer eines Dateinamens, 0 in den Tabellen); nach `VACUUM` (an einer Kopie geprüft) 0.
  Für die Datenschutz-Löschung (Stufe 8) muss deshalb nach dem Löschen ein `VACUUM` laufen – nur
  während opencode ruht (Update-Dienst, wie beim Update), sonst beim nächsten Neustart des Dienstes.

## Stufe 1 – Ergebnisse je Chat vermerken (Plugin 0.30.0, umgesetzt 2026-12-17)

**Umgesetzt:** `src/chatdateien.js` (nach write/edit/patch/Shell/Code-Modus: Ergebnisordner des Chats und die vom Modell geschriebenen Dateien, soweit nach Chat-Beginn entstanden), `~/.brain-setup/chats` und `…/dsgvo` sind für das Modell gesperrt (`src/ordner.js`). Ohne PII-Schutz (`protect: false`) wird nichts vermerkt.

**Warum:** Heute weiß niemand, welche Ergebnisdatei welcher Chat erzeugt hat. Ohne das kann
»Ergebnisse mitlöschen« nicht sicher arbeiten, und die Datenschutz-Suche kann einen Fund keinem Chat
zuordnen.

- `src/server.js`: Nach `write`, `edit`, `apply_patch` und nach Shell-Befehlen: jede Datei im
  Ergebnisordner, die nach Beginn des Chats entstand (`born`), wird in
  `~/.brain-setup/chats/<Chat-ID>.json` vermerkt: `{ "ergebnisse": [{ "pfad", "angelegt",
  "groesse", "geaendert" }], "arbeit": "<Arbeitsordner>" }`. Höchstens 2000 Einträge; Schreiben
  atomar (tmp + rename), gleichzeitige Chats durch eine Datei je Chat.
- Keine Inhalte, nur Pfade. `~/.brain-setup` gilt für den PII-Schutz als Systemordner
  (`piiSystemRoots`, wird nicht maskiert) – Dateinamen können Personennamen tragen, daher darf das
  Modell diese Liste nie lesen (Lesesperre wie für andere Brain-Interna prüfen).
- Randfälle: Datei vom Nutzer danach geändert (`geaendert` neuer als letzte Chat-Aktivität) →
  später **nicht** mitlöschen; Datei verschoben → nicht gefunden, kein Fehler; derselbe Pfad von
  zwei Chats → gehört dem letzten.
- Tests: `src` Unit-Tests (write, Shell-Ergebnis, Grenze, zwei Chats).

## Stufe 2 – Einen Chat löschen, vollständig (Brain Setup 0.34.0, umgesetzt 2026-12-17)

**Windows, seit Brain Setup 0.42.25:** Der leere Ordner eines gelöschten Chats oder Projekts bleibt stehen, bis
opencode neu gestartet ist (`setup/leere_ordner.go`, Liste `~/.brain-setup/leere-ordner.json`). Dateien und
Arbeitsordner gehen wie bisher sofort. Grund: opencode 2.6.4 überwacht den Ordner, in dem ein Chat arbeitet;
verschwindet er unter Windows, belegt opencode bis zum nächsten Start einen ganzen Prozessorkern (win-test
27.12.2026: 97–102 %, rund 300.000 Aufrufe je Sekunde; Unterordner lösten es nicht aus, `.opencode` darin
nach einer Messung auch nicht; macOS nicht betroffen). opencode kann einen einzelnen Ordner nicht auf Wunsch loslassen
(`/api/location/reload` baut alle neu und bricht offene Rückfragen ab), und ohne Überwachung
(`OPENCODE_DISABLE_FILEWATCHER`) würden Änderungen an der Konfiguration nicht mehr sofort gelten. Der
Update-Dienst sieht alle 10 Minuten nach und entfernt den Ordner nur, wenn er noch leer ist und kein Chat darin
arbeitet; nach 30 Tagen gibt er auf. Ein neues Projekt gleichen Namens nimmt den leeren Ordner wieder.
Nicht abgedeckt: Jemand löscht einen Chatordner selbst im Explorer.

**Seit Brain Setup 0.42.26 auch ohne Löschen:** »Neuer Chat« öffnen und ohne Nachricht verlassen entfernt den
leeren Chatordner. Das lief bis 0.42.25 an `dropIfEmpty` vorbei und löste auf Windows dieselbe Dauerlast aus (win-test,
27.12.2026: 98 bis 101 % eines Kerns). Jetzt gehen auch dieser Weg und die Fehlerwege beim Anlegen von Projekten und
Chats darüber. Ein Ordner, in dem ein Chat arbeiten kann, wird nie direkt mit `os.Remove` entfernt.

**Textfassungen ohne Dokument (ab Brain Setup 0.42.27, `setup/textfassungen.go`):** Textfassungen gehören zum Dokument und bleiben
mit ihm. Im eigenen Ordner eines Chats blieb der Text aber auch liegen, wenn das Dokument mit dem Chat gelöscht oder
beim Verschieben mitgenommen wurde (win-test, Beta 315); der Helfer räumt nur auf, wenn er dort wieder arbeitet. Jetzt
gehen beim Löschen und beim »Mitnehmen« die Fassungen, deren Dokument nicht mehr daneben liegt, auch in früheren eigenen
Ordnern des Chats. Ordner, die der Nutzer gewählt hat, bleiben unberührt. In den Papierkorb kommen sie nicht, sie lassen
sich aus dem Dokument neu machen.

**Umgesetzt:** `setup/chat_loeschen.go` (Schritte 1–8 wie unten; Nachrichten seitenweise über den Cursor, opencode gibt höchstens 200 je Abruf), Menü »Löschen …« und Ansicht »Archiv« im Fenster. Am echten opencode 2.5.1 geprüft (Testordner): Export, Löschen, `archived: false` stellt wieder her. Offen für Stufe 3: Papierkorb-Seite (Wiederherstellen), VACUUM, Shell-Ausgaben von opencode.

Baustein für alle weiteren Stufen und zugleich sichtbar: neuer Menüpunkt am Chat.

**Routine `chatLoeschen(id, wie)`** in neuer Datei `setup/chat_loeschen.go`:

1. Sperren prüfen: aktiv/wartend (`/api/session/active`, Rückfrage, Formular), offen in einem Fenster
   (`sessions.go`, Proxy des Fensters), Spezialagent läuft (`allRuns`). Sonst Abbruch mit Grund.
2. Bei `wie.papierkorb`: `opencode export` des Chats (mit Unter-Chats) nach
   `~/.brain-setup/papierkorb/<Datum>/<Zeit>-chat-<n>/chat.json`, dazu Arbeitsordner und (falls
   gewählt) Ergebnisse als Kopie; `liste.json` im Format von `rueckfrage.js` erweitert um `"art":
   "chat"`, Titel, Ordner. Danach erst löschen. Scheitert die Kopie → nichts löschen.
3. Arbeitsordner löschen (wenn gewählt): `<Chat-Ordner>/.opencode/work/<ID>` bzw.
   `<Temp>/opencode/<ID>`.
4. Ergebnisse löschen (wenn gewählt): nur Einträge aus Stufe 1, die unverändert sind.
5. `DELETE /api/session/{id}` (Unter-Chats inklusive, laut Stufe 0).
6. PII-Dienst: `DELETE /v1/sessions/{id}` mit dem Nutzerschlüssel (`nutzer.key`), auch für jeden
   Unter-Chat. Nicht erreichbar → Eintrag in `~/.brain-setup/pii-offen.json`, Wiederholung durch den
   Update-Dienst jede Stunde; spätestens der 30-Tage-Lauf des Dienstes räumt. 403 (Chat gehört
   einer anderen Person) → nur vermerken.
7. Aufräumen: `llm-wiki-chats/<ID>.json`, `~/.brain-setup/chats/<ID>.json`, Einträge der Auswertungen,
   die nur diesen Chat betreffen.
8. Protokollzeile in `log.txt` ohne Titel (nur »Chat gelöscht, 2 Arbeitsdateien, 1 Ergebnis,
   Papierkorb ja«).

**Fenster** (`setup/ui/app.js`, `chat.go` `chatAction`): neue Aktion `chat/delete`.

- Menü am Chat: »Löschen …« → Dialog »Chat „<Titel>“ löschen? Er liegt danach noch 30 Tage im
  Papierkorb.« Darunter die zwei Häkchen mit den Werten aus den Einstellungen: »Arbeitsdateien des
  Chats mitlöschen«, »Ergebnisse des Chats mitlöschen (z. B. erstellte Dokumente)«. Knöpfe
  »Löschen« / »Abbrechen«.
- Läuft der Chat: »Dieser Chat arbeitet gerade. Bitte warten, bis er fertig ist.«

**Archiv (Betreiber-Entscheidung 2026-12-17).** Heute setzt »Archivieren« nur `archived: true` an der
Sitzung (`chat.go`, `chat/archive`): der Chat verschwindet aus der Liste, gelöscht wird nichts –
Nachrichten, Unter-Chats, Arbeitsdateien und die PII-Zuordnungen im PII-Dienst bleiben, und im Fenster
gibt es keinen Weg zurück. Deshalb in dieser Stufe:

- Am Chat stehen »Archivieren« und »Löschen …« nebeneinander; »Archivieren« bekommt den Hinweis
  »Der Chat wird nur ausgeblendet, nicht gelöscht.«
- Neue Ansicht **»Archiv«** in der Chatliste (eigener Eintrag unten in der Seitenleiste): die
  archivierten Chats mit Datum der letzten Benutzung, je Chat »Wiederherstellen« (`archived: false`)
  und »Löschen …« (dieselbe Routine `chatLoeschen`), oben »Alle löschen …« mit Rückfrage.
- Die Frist für das automatische Löschen (Stufe 3) gilt für archivierte Chats genauso; die Ansicht
  »Archiv« sagt das in einer Zeile (»Archivierte Chats werden nach <Frist> ohne Benutzung gelöscht.«).
- Eine DSGVO-Suche (Stufe 7) findet archivierte Chats mit; der Bericht nennt sie als »archiviert«.

**Mac/Windows:** Windows: geöffnete Datei (Word hält sie) → Löschen scheitert → Datei bleibt, Meldung
»1 Datei ist gerade geöffnet und blieb erhalten«; lange Pfade (`\\?\`); Groß/Klein egal. Mac:
`~/Documents/opencode` liegt im geschützten Ordner »Dokumente« – der Update-Dienst (Stufe 3) braucht
dafür die Freigabe; Brain Setup ist mit eigenem Zertifikat signiert, die Freigabe bleibt über Updates
(wie Kalender/FDA). Beim ersten Mal kann macOS fragen → im Abnahmefall prüfen.

**Tests:** `chat_loeschen_test.go` mit Test-Dienst (wie `chat_test.go`): Sperren, Papierkorb-Inhalt,
Ergebnis geändert → bleibt, PII offen → Wiederholung, Unter-Chats.

## Stufe 3 – Chats automatisch löschen (Brain Setup 0.35.0 + Manifest, umgesetzt 2026-12-17)

**Umgesetzt:** `setup/aufraeumen.go`. Abweichend vom Vorschlag unten ein einziger Schutz statt
Pause-Regel und »Frist verkürzt«: Ein Chat wird frühestens 7 Tage, nachdem er zum ersten Mal als
»in 7 Tagen fällig« gesehen wurde, gelöscht (`aufraeumen.json` `noticed`) – das deckt ausgeschaltete
Geräte, verkürzte Fristen und den ersten Tag mit Frist ab. Letzte Benutzung zusätzlich aus
`chats-geoeffnet.json` (das Fenster vermerkt jedes Öffnen, Stufe 0: `time_viewed` fehlt bei
`opencode run`). Papierkorb-Seite: Chats per `opencode session import` (am echten 2.5.1 geprüft:
gleiche ID, alle Nachrichten), Dateien an ihren Ort, belegter Ort → »(wiederhergestellt)«.
Testschalter nur auf Kanal beta: `~/.brain-setup/aufraeumen-test.json`
`{"minuten": 2, "ankuendigung_minuten": 1}`. Manifest beta: `"aufbewahrung": {"chats": "30d",
"arbeitsdateien": "loeschen", "ergebnisse": "behalten", "papierkorbTage": 30}`.
**Noch offen:** opencode löscht die Shell-Ausgaben eines Chats nicht mit, und gelöschter Text
bleibt bis `VACUUM` in freien Seiten der Datenbank (Stufe 0) – beides braucht einen Weg, der
den laufenden Dienst nicht stört.

**Manifest** (`setup/manifest.go`, neuer Block, `setup/channels/*.json`):

```json
"aufbewahrung": {
  "chats": "3m",              // "<Zahl>d|w|m|y" oder "nie"; Vorgabe für neue und unveränderte Geräte
  "arbeitsdateien": "loeschen",  // loeschen | behalten
  "ergebnisse": "behalten",      // behalten | loeschen
  "papierkorbTage": 30,
  "hoechstens": "",           // leer: Nutzer darf frei wählen; z. B. "1y": längste erlaubte Frist, »nie« nicht wählbar
  "festgelegt": false         // true: Nutzer kann nichts ändern (Feld nur sichtbar)
}
```

Ohne Block: kein automatisches Löschen (ältere Manifeste ändern nichts). Vorschlag Startwert:
**3 Monate**, Arbeitsdateien löschen, Ergebnisse behalten (offene Frage 1).

**Einstellungen** (`setup/system.go` `settings`): `chatAufbewahrung` (leer = Manifest),
`chatArbeitsdateien`, `chatErgebnisse` (leer = Manifest). Ein leerer Wert folgt jeder späteren
Änderung der Vorgabe; ein eigener Wert bleibt – wie bei `piiChat`. Zusätzlich
`~/.brain-setup/chats-behalten.json` (Liste der Chats mit »Behalten«).

**Wer löscht:** der Update-Dienst (`setup/agent.go`), nicht das Fenster – er läuft auch ohne offenes
Fenster. Einmal am Tag (zufällige Minute aus der Geräte-ID, wie `spreadOffset`), nicht während eines
Updates.

- Letzte Benutzung = größter Wert aus `time_updated`, `time_viewed`, `time_idle`, `time_created`
  (und dem eigenen »zuletzt geöffnet« aus dem Fenster, falls Stufe 0 das verlangt). Archivierte Chats
  und versteckte Läufe der Ansichten zählen mit, Unter-Chats gehen mit dem Haupt-Chat.
- Fällig: letzte Benutzung älter als die Frist und älter als 24 Stunden; nicht »Behalten«; keine
  Sperre aus Stufe 2.
- **Schutz nach langer Pause:** Lief der Dienst länger als 7 Tage nicht (Gerät aus, Urlaub), löscht
  der erste Lauf nichts, sondern kündigt nur an; gelöscht wird frühestens 7 Tage später.
- Höchstens 200 Chats je Lauf; der Rest am nächsten Tag.
- Danach räumt derselbe Lauf den Papierkorb (älter als `papierkorbTage`) – heute macht das nur das
  Plugin beim Start.

**Fenster:**

- Einstellungen, neuer Abschnitt »Chats aufräumen«:
  - »Chats löschen, die nicht mehr benutzt wurden: nach [ 3 ] [ Monaten ▾ ]« (Tagen, Wochen, Monaten,
    Jahren) oder »Nie«.
  - »Dabei auch löschen: [x] Arbeitsdateien des Chats  [ ] Ergebnisse des Chats (z. B. erstellte
    Dokumente)«
  - Hinweis: »Gelöschte Chats liegen noch 30 Tage im Papierkorb. Ein Chat, den Sie öffnen, beginnt
    wieder von vorn.«
  - Festgelegt: »Von Ihrer Verwaltung festgelegt: nach 3 Monaten.« (Felder ausgegraut).
- Chatliste: ab 7 Tagen vor dem Löschen kleiner Hinweis »wird am 12.01. gelöscht«; Menü »Behalten«
  bzw. »Nicht mehr behalten«.
- Einmal täglich, wenn etwas ansteht: »3 Chats werden in den nächsten 7 Tagen gelöscht.
  [Ansehen]«. Nach einem Lauf: »5 Chats wurden in den Papierkorb gelegt. [Papierkorb]«.
- **Papierkorb-Seite** (aus plan-rueckfragen.md, »später«, hier nötig): Liste »Chats« und »Dateien«,
  je »Wiederherstellen« (Chat: `opencode import`, Dateien an den alten Ort, Konflikt → neuer Name)
  und »Endgültig löschen«. Wiederherstellen eines Chats setzt seine Benutzung auf jetzt.

**Randfälle:** Uhr des Geräts falsch (Zukunft) → Chat gilt als benutzt, nichts passiert; zwei Fenster
gleichzeitig → Dienst ist der einzige, der automatisch löscht; Chat in einem Netzlaufwerk-Ordner, der
gerade fehlt → Chat löschen, Dateien als »nicht erreichbar« vermerken und beim nächsten Lauf erneut;
Manifest verkürzt die Frist drastisch → erst ankündigen (7 Tage), dann löschen.

**Tests:** Unit: Fristrechnung (Monate/Jahre kalendarisch), Vorrang Einstellung/Manifest/hoechstens,
Pause-Schutz, Grenze 200, »Behalten«. UI-Test der Einstellungsseite (`ui_test.go`).

## Stufe 4 – PII-Dienst: Person löschen, Suchen, Auftragskanal (PII-Dienst 1.11.0, umgesetzt 2026-12-17)

**Umgesetzt:** `pii_vault/datenschutz.py`, `pii_vault/auftraege.py`, Verwaltungsrouten `/v1/admin/erase-user/{id}` und `/v1/admin/search`, `vault_ctl.py erase-user|search`. Der Zwischenspeicher wird über `detections.findings` (Wert und Umgebung) durchsucht; das Protokoll enthält nie Werte und wird nur nach Personen-IDs durchsucht. Auftragsformat: `GET /v1/pii/auftraege` → `{"auftraege": [{id, art, nutzlast}]}`, Antwort `{stand: beantwortet|fehler, ergebnis, detail}`.

Der Router ruft den PII-Dienst nie (Grundsatz). Darum **holt der PII-Dienst Aufträge beim Router ab**,
wie die Geräte.

- Neuer Zugang im Router »Zugang für den PII-Dienst« (ein Schlüssel, Präfix `lrp-`, nur für
  `/v1/pii/auftraege`), auf dem M4 als Umgebungswert `PII_VAULT_ROUTER_TOKEN` gesetzt (über
  InfraScout). Ohne ihn läuft alles wie bisher.
- Hintergrund-Faden im Dienst (`pii_vault/auftraege.py`): jede Minute `GET
  /v1/pii/auftraege`, Antwort `POST /v1/pii/auftraege/{id}`.
- `engine.erase_user(user_id)`: alle Chats aus `session_owners` → `delete_session`; `decisions` und
  `column_rules` mit `scope_id = "user:<id>"` (das sind auch die Stimmen); `people`-Zeile;
  `events`, deren Daten die Person nennen. Abgeleitete Team-/Alle-Regeln (`origin = 'rule'`) bleiben
  – offene Frage 6. Rückmeldung: Zahl der gelöschten Chats/Entscheidungen.
- `engine.search(begriffe)`: sucht in `surfaces`, `aliases`, `decisions.raw_sample`,
  `findings.sample`, `column_members`, im Zwischenspeicher `detections` und in `events.data`
  (gleiche Normalisierung wie `normalize.py`). Ergebnis je Fund: Art (Wert eines Chats, gemerkte
  Entscheidung, Zwischenspeicher, Protokoll), Chat-ID, Besitzer, Datum, Zahl je Begriff – **kein
  Wert**.
- `engine.erase_hits(liste)`: Chats → `delete_session`; Entscheidungen → Zeile löschen; Zwischenspeicher
  → `detections`-Einträge und `detection_refs`; Protokoll → Zeilen löschen.
- `delete_session` ergänzen: Protokollzeilen des Chats (`events`) sofort mitlöschen (heute erst beim
  Aufräumen).
- `vault_ctl.py`: `erase-user <id>`, `search <Begriff>` für den Notfall ohne Router.
- Tests: `tests/test_erase.py`, `tests/test_search.py` (inkl. Umlaut-, Leerzeichen-, Ziffernvarianten),
  Auftragskanal mit Fake-Router.
- Ausrollen über InfraScout auf den M4 (wie 1.10.x), Rückweg: alte Version, Kanal bleibt still.

## Stufe 5 – Nutzer im Router löschen (Router 0.1.321, umgesetzt und auf dem M4 2026-12-17)

**Umgesetzt:** `llm-router/router/nutzer_loeschen.py`, Seite »Nutzer« mit Lösch-Dialog und Liste »Gelöschte Nutzer«, Zugang für den PII-Dienst (`lrp-…`, nur als SHA-256 im Router, beim PII-Dienst als `PII_VAULT_ROUTER_TOKEN` in der launchd-Datei). Durchgehende Probe auf dem M4 mit einer Wegwerf-Person (Nr. 5, »von probe«): Auftrag nach 21 s abgeholt und beantwortet. Der Wunsch »auch auf den Geräten« wird vermerkt (`geraete_stand = geplant`); die Geräteaufträge selbst kommen mit Stufe 6.

`router/users.py` `delete_user` wird zum Ablauf:

1. Nutzerschlüssel ungültig (wie heute, Kaskade).
2. Router-eigene Daten der Person:
   - `feedback` der Person (enthält Chat-Verläufe) → löschen samt `feedback_events`.
   - `request_log.user_id` → `NULL` (Kosten bleiben beim API-Schlüssel, Abrechnung stimmt weiter).
   - `devices`: `user_id`/`user_name` leeren (Gerät bleibt für eine neue Person).
   - `agent_runs`, `agent_submissions`, `agent_shares`: Name leeren; eigene, nicht geteilte Agenten
     der Person löschen; Agenten für Team/alle bleiben (offene Frage 7).
   - Testläufe (`qa_runs`, Pläne) bleiben – nur Testnutzer.
3. Merkzeile `nutzer_loeschungen(user_id, geloescht_am, von, pii_stand, pii_am, pii_detail,
   geraete_stand)` **ohne Namen** (die ID wird nie wieder vergeben, `AUTOINCREMENT`).
4. Auftrag an den PII-Dienst `nutzer-loeschen {user_id}` (Stufe 4).
5. Optional (Häkchen): Auftrag an die Geräte der Person `nutzer-loeschen` (Stufe 6): alle Chats,
   Arbeitsordner, Papierkorb, eigene Wissenssammlungen, `nutzer.key` – endgültig. Ergebnisse
   nur, wenn ein zweites Häkchen es sagt (offene Frage 8).

**Router-GUI** (`web/js/pages_users.js`):

- Dialog: »Nutzer „Maria Muster“ löschen? Seine Zugänge gelten sofort nicht mehr. Seine Daten im
  PII-Schutz werden im Hintergrund gelöscht.« Häkchen: »Auch die Chats und Dateien auf seinen
  Geräten löschen (Ergebnisdokumente bleiben)«. Knöpfe »Endgültig löschen« / »Abbrechen«.
- Neue Liste »Gelöschte Nutzer«: Nr., gelöscht am, von, »PII-Schutz: gelöscht am 17.12., 14:02« /
  »wird gelöscht« / »PII-Schutz nicht erreichbar seit …«, »Geräte: 2 von 2 erledigt«.
- In »Einstellungen«: »PII-Schutz hat zuletzt nachgefragt: vor 1 Minute« – sonst Warnung, dass
  Löschungen dort nicht ankommen.

**Tests:** `tests/test_users_erase.py` (alle Tabellen, Abrechnung unverändert), Auftrag an PII-Dienst,
Merkzeile ohne Namen, GUI-Text.

## Stufe 6 – Aufträge an Geräte (Router 0.1.323 + Brain Setup 0.35.4, umgesetzt 2026-12-17)

**Umgesetzt:** Router `router/geraete_auftraege.py` (Tabelle `geraete_auftraege` mit `bezug`,
`nachgereicht`; ohne Lebenszeichen 15 Min. → erneut ausgegeben), `GET /v1/devices/jobs`,
`POST /v1/devices/jobs/{id}`; Nutzer löschen legt je Gerät der Person `nutzer-loeschen` an (Frist 90
Tage), »Gelöschte Nutzer« zeigt »1 von 2 erledigt«. Brain Setup `setup/auftraege.go`: Abholen jede
Minute, eigener Faden je Auftrag, `nutzer-loeschen` löscht endgültig (Wissenssammlungen bleiben – sie
können geteilt sein; Stufe 7 meldet sie), unbekannte Arten → »fehler«. Abweichung vom Plan: kein
Zwischenstand in `agent.json` – der Router gibt einen unterbrochenen Auftrag nach 15 Minuten erneut aus.

Neuer, vom Update-Befehl getrennter Kanal (siehe oben: alte Geräte verwerfen fremde Arten).

**Router** (`router/devices.py`, `router/api/proxy.py`):

```
geraete_auftraege(id TEXT PK, device_row_id, art, nutzlast TEXT, frist TEXT, stand, detail,
                  ergebnis TEXT, erstellt, abgeholt, beantwortet)
  art:   dsgvo-suche | dsgvo-loeschen | nutzer-loeschen
  stand: wartet | abgeholt | in-arbeit | beantwortet | fehler | abgelaufen | zurueckgenommen
```

- `GET /v1/devices/jobs?device_id=` → offene Aufträge des Geräts (API-Schlüssel + Geräte-ID wie
  bei `command`); `POST /v1/devices/jobs/{id}` mit `stand`, `detail`, `ergebnis` (bis 2 MB,
  seitenweise bei mehr).
- `nutzlast` (Suchbegriffe) wird geleert, sobald das Gerät beantwortet hat oder die Anfrage
  abgeschlossen ist.
- Ein altes Gerät kennt den Pfad nicht → Auftrag bleibt »wartet« → nach Frist »nicht erreicht«.

**Brain Setup** (`setup/agent.go`, neue Datei `setup/auftraege.go`): jede Minute neben
`pollCommand` abholen; jede Art ein eigener Faden mit niedriger Priorität; Zwischenstand
»in-arbeit« alle 5 Minuten; nach Neustart weiter (Stand in `agent.json`). Geräte ohne Nutzerschlüssel
bearbeiten keine Aufträge mit Personenbezug.

**Tests:** Router: Kanal, Rechte (fremdes Gerät sieht nichts), Ablauf. Setup: Abholen, Wiederholen
nach Abbruch, alter Router ohne Pfad (404 = still).

## Stufe 7 – Datenschutz-Suche (Router + Brain Setup + PII-Dienst, 4–5 Tage)

**Gerät umgesetzt 2026-12-17** (Brain Setup 0.35.4, `setup/dsgvo_suche.go`, Vertrag `docs/dsgvo-auftraege-vertrag.md`).
Abweichungen: Office/OpenDocument werden direkt gelesen (ohne Python), PDF nur über die Textfassung (sonst »PDF
ohne Textfassung« im Bericht); Wissensseiten werden gemeldet, nicht automatisch gelöscht (Sammlungen können geteilt
sein und gleichen sich sonst nicht sauber ab); Ergebnisse in `~/Documents/opencode` werden nur gelesen, wenn ein
Chat sie als seine vermerkt hat.

**Ablauf**

1. Verwaltung legt im Router eine Anfrage an: API-Schlüssel, Suchbegriffe (je Zeile einer, 3–200
   Zeichen, höchstens 50), Aktenzeichen/Notiz, Antwortfrist (Vorgabe 14 Tage), Umfang »Fundstellen«
   oder »Fundstellen mit Ausschnitt«, optional Einschränkung auf Personen/Geräte (für Tests nötig:
   `ar-sitzung` hat auch Geräte des Betreibers).
2. Router legt je Gerät des Schlüssels einen Auftrag `dsgvo-suche` an, dazu einen für den PII-Dienst
   und sucht selbst in seinen Daten (Feedback-Verläufe; `responses.db`, solange vorhanden).
3. Jedes Gerät sucht, merkt sich seine Funde **lokal** (`~/.brain-setup/dsgvo/<Anfrage>.json`: Fund-Nr.
   → Chat-ID/Pfad, Größe, Änderungszeit) und schickt nur die Fundstellen.
4. Bericht im Router, laufend ergänzt; nachgereichte Antworten nach der Frist werden angenommen und
   als »nachgereicht« markiert.

**Suche auf dem Gerät** (`setup/dsgvo_suche.go`):

| Ort | Wie |
|---|---|
| Chats (auch archiviert, Unter-Chats, versteckte Läufe) | Titel und alle Nachrichten über die opencode-Schnittstelle, inkl. Werkzeugaufrufe und -ausgaben |
| Arbeitsordner der Chats | Dateien lesen |
| Ergebnisse | Ergebnisordner aller Chat-Ordner und `~/Documents/opencode`, Zuordnung zum Chat über Stufe 1 |
| Textfassungen | `.opencode/files/*.md` in den Chat-Ordnern (gehören zu Dokumenten des Nutzers → »nur von Hand löschbar«) |
| Wissen | eigene Sammlungen unter `~/Wissen` (Seiten, Index, Zwischenstände); zentrale Sammlungen nur auf dem Gerät ihrer Verantwortlichen (`wissen_keep.go`), sonst mehrfach gemeldet; `llm-wiki-chats` |
| Papierkorb | `~/.brain-setup/papierkorb` samt exportierten Chats (und ihrem `sicherheit.jsonl`) |
| Verlauf »Sicherheit« | `<opencode-Konfiguration>/opencode4brain/sicherheit/<Chat>.jsonl`: mit dem Chat; ohne Chat eigener Fund `sicherheit` |
| Auswertungen, Mail-Ergebnisse | `~/.brain-setup/auswertungen`, Ergebnisordner von brain-mail |

Nicht durchsucht: eigene Dokumente außerhalb dieser Orte, das Postfach selbst, Netzlaufwerke (außer
zentralen Sammlungen), opencode-Snapshots (Stufe 0). Der Bericht nennt das ausdrücklich.

Vergleich: Groß/Klein egal, Unicode-Faltung, ä/ae-Varianten, Leerraum zusammengezogen; Begriffe mit
mindestens 6 Ziffern zusätzlich nur über die Ziffern (IBAN, Telefon, Kontonummer). Office/PDF nur
über vorhandene Textfassungen bzw. die Python-Umgebung (`python-env`, markitdown) mit Grenzen: 50 MB
je Datei, 30 Minuten je Gerät, Pause, solange ein Chat arbeitet. Überschrittene Grenzen kommen als
»nicht vollständig durchsucht: 3 Dateien zu groß« in den Bericht.

**Was in den Bericht geht (Vorschlag)**

- Je Fund: Gerät, Person, Art (Chat, Arbeitsdatei, Ergebnis, Wissen, Papierkorb, Auswertung,
  PII-Schutz, Router-Feedback), Ort (Chat-Titel bzw. Dateiname und Ordner, Home-Ordner als `~`),
  Datum der letzten Änderung, Zahl der Treffer je Suchbegriff, »automatisch löschbar« ja/nein.
- **Kein Inhalt** als Vorgabe. Mit »Fundstellen mit Ausschnitt«: höchstens 3 Ausschnitte je Fund,
  ±60 Zeichen; der Suchbegriff erscheint als »[Begriff 1]«; der Rest wird auf dem Gerät über den
  PII-Dienst gedeckt (`/v1/anonymize` unter einer eigenen Kennung `dsgvo-<Anfrage>`, danach sofort
  gelöscht); ist der PII-Dienst nicht erreichbar, gibt es keinen Ausschnitt. Chat-Titel und
  Dateinamen werden nicht gedeckt – sie sind die Fundstelle.
- Kopie der Daten für die betroffene Person (Art. 15 Abs. 3) ist **nicht** Teil der Suche – offene
  Frage 3.

**Router** (neue Datei `router/dsgvo.py`, `router/api/admin.py`, `web/js/pages_datenschutz.js`):

```
dsgvo_anfragen(id, api_key_id, aktenzeichen, notiz, begriffe TEXT, umfang, frist, erstellt, von,
               stand: offen | abgeschlossen, abgeschlossen_am)
dsgvo_teilnehmer(anfrage_id, teilnehmer (Geräte-Zeile | 'pii' | 'router'), stand, zuletzt_gesehen,
                 abgeholt, beantwortet, zusammenfassung TEXT, fehler)
dsgvo_funde(anfrage_id, teilnehmer, fund_nr, art, ort, datum, treffer TEXT, ausschnitte TEXT,
            loeschbar, loesch_stand, loesch_detail)
```

- Teilnehmerstand im Bericht: »beantwortet«, »sucht noch (seit 10:12)«, »noch nicht abgeholt –
  zuletzt gesehen vor 3 Tagen«, »nicht erreicht bis zur Frist«, »Fehler: …«. Geräte, die seit über 30
  Tagen nicht gemeldet haben, stehen getrennt als »vermutlich nicht mehr in Betrieb«.
- `begriffe` liegen nur bis zum Abschluss; beim Abschluss werden sie, alle Ausschnitte und die
  lokalen Fundlisten der Geräte (Auftrag) gelöscht. Es bleibt: Aktenzeichen, Datum, wer, Zahl der
  Funde je Art, was gelöscht wurde, welche Geräte nicht geantwortet haben. Aufbewahrung des
  Rests: offene Frage 4.
- Nur Verwaltung (Admin-Anmeldung), jede Ansicht und jeder Export im Protokoll des Routers.

**Router-GUI** – neuer Menüpunkt **»Datenschutz-Anfragen«**:

- »Neue Anfrage«: »Für Schlüssel [wpb ▾]«, »Wonach suchen? (ein Begriff je Zeile – z. B. Name,
  Geburtsdatum, Kontonummer)«, »Aktenzeichen«, »Antwort bis [31.12.2026]«, »Was soll der Bericht
  zeigen? ( ) nur Fundstellen (•) Fundstellen mit kurzem, geschütztem Ausschnitt«, »Nur diese
  Personen/Geräte …«. Knopf »Suche starten«.
- Anfrage: Fortschritt »38 von 70 Geräten haben geantwortet, 2 nicht erreichbar«; Tabelle der
  Geräte; Funde gruppiert nach Person und Art, Filter nach Begriff; »Bericht herunterladen« (PDF und
  CSV); »Anfrage abschließen« mit Hinweis »Die Suchbegriffe werden danach gelöscht.«
- Auf dem Gerät des Nutzers: Hinweis ja/nein und Wortlaut → offene Frage 5. Vorschlag: »Ihre
  Verwaltung hat für eine Datenschutz-Anfrage auf diesem Gerät gesucht. Dabei wurden keine Inhalte
  übertragen.«

**Tests:** Unit je Ort und Vergleichsregel (Mac/Windows-Pfade), Grenzen, Ausschnitt ohne PII-Dienst;
Router: Ablauf, Fristen, nachgereicht, Abschluss löscht Begriffe; PII-Dienst-Suche (Stufe 4).

## Stufe 8 – Datenschutz-Löschung (2–3 Tage)

1. Verwaltung wählt im Bericht Funde (oder »alle automatisch löschbaren«) → Rückfrage »12 Fundstellen
   auf 4 Geräten und im PII-Schutz endgültig löschen? Das lässt sich nicht rückgängig machen. Chats
   mit einem Fund werden ganz gelöscht.« (offene Frage 2: ganzer Chat oder nur die Nachricht).
2. Router legt `dsgvo-loeschen {anfrage, fund_nr[]}` je Gerät und für den PII-Dienst an; eigene
   Funde (Feedback) löscht er selbst.
3. Gerät prüft je Fund, ob er noch derselbe ist (Größe, Änderungszeit, Chat noch da); sonst
   »seit der Suche geändert – nicht gelöscht, bitte neu suchen«.
4. Löschen über `chatLoeschen` **ohne Papierkorb** (Arbeitsdateien immer, Ergebnisse des Chats
   ebenfalls, soweit sie Funde enthalten), Dateien endgültig, Papierkorb-Einträge mit Funden,
   Wissensseiten und deren Zwischenstände (die Sammlung gleicht sich danach neu ab; Quelle nicht
   angefasst). Laufender Chat → »wartet, Chat arbeitet« und neuer Versuch alle 10 Minuten bis zur
   Frist.
5. **Nachprüfung:** gleiche Suche nur über die gelöschten Orte; Antwort je Fund »gelöscht und
   geprüft« / »gelöscht, Rest gefunden« / »nicht löschbar: Datei geöffnet« / »nur von Hand«.
6. Bericht zeigt den Stand je Fund; Geräte offline → »Löschung ausstehend«, die Anfrage lässt sich
   erst abschließen, wenn alles erledigt ist oder die Verwaltung bewusst »mit offenen Löschungen
   abschließen« wählt (der Auftrag bleibt dann bis zu 90 Tage bestehen, ohne Suchbegriffe).

**Tests:** Unit: Prüfung »noch derselbe«, kein Papierkorb, Nachprüfung, Wiederholung bei Sperre;
Router: Teil-Löschung, Abschluss mit Offenen.

## Stufe 9 – Doku, Abnahme, Ausrollen (begleitend, 2 Tage gesamt)

**Doku vor jedem Commit:** README.md, docs/setup.md (Einstellungen, Manifest-Block
`aufbewahrung`), docs/pii-schutz.md (Löschen je Chat, Person, Suche, Auftragskanal), docs/wiki.md
(Wissen bei Löschung/Suche), pii-vault/README.md, llm-router `CLAUDE.md` und GUI-Hilfe.
Skills prüfen, ob einer »Chats bleiben für immer« o. ä. behauptet.

**Umgesetzt (Abnahme, 2026-12-17, noch auf keiner VM gelaufen):** `abnahme/loeschen/` mit
`vor-aufbewahrung`, `gui-chat-loeschen`, `papierkorb-wiederherstellen`, `auto-frist` (kurz) und
`gui-chat-loeschen-ergebnisse`, `auto-behalten` (voll); in `bereiche.json` mit `"freigabe": false`
und `"freigabe_kurz": false`, bis der Bereich auf beiden VMs bestanden hat. Testschalter ist die
vorhandene Datei `~/.brain-setup/aufraeumen-test.json` (nur Kanal beta) statt einer Kennung in
`~/.osmates-test`; die automatischen Fälle setzen alle anderen Chats für die Dauer auf »Behalten«.
Neuer Schritt `menue_am_chat` im GUI-Treiber (der Knopf »Mehr« erscheint nur unter der Maus) –
`abnahme-gui` muss dafür neu gebaut werden. Datenschutz-Suche, -Löschung, -Abschluss und
`nutzer-loeschen` bleiben Handfälle (`abnahme/loeschen/README.md`); `auto-pause`,
`win-datei-offen`, `mac-dokumente-freigabe` und `dsgvo-offline` fehlen noch.

**Abnahme-Bereich `loeschen`** (`abnahme/bereiche.json`, Fälle in `abnahme/loeschen/`, GUI zuerst,
je VM eigener Testnutzer, alles im Router sichtbar). Für die Zeit ein Testschalter, der nur mit der
Abnahme-Kennung in `~/.osmates-test` wirkt: Frist in Minuten statt Tagen.

| Fall | kurz | Prüft |
|---|---|---|
| `vor-aufbewahrung` | ja | Manifest-Vorgabe steht in den Einstellungen, »festgelegt« ausgegraut |
| `gui-chat-loeschen` | ja | Menü »Löschen …«: Chat weg, Arbeitsordner weg, Ergebnis bleibt; PII-Dienst kennt den Chat nicht mehr (`GET /v1/sessions/{id}/tokens` leer) |
| `gui-chat-loeschen-ergebnisse` | | mit Häkchen »Ergebnisse«: unveränderte Ergebnisse weg, vom Nutzer geänderte bleiben |
| `auto-frist` | ja | Frist 2 Minuten: ruhender Chat liegt im Papierkorb; offener und laufender Chat bleiben |
| `auto-behalten` | | »Behalten« schützt; Ankündigung in der Chatliste |
| `auto-pause` | | Dienst 8 Tage »aus« (Uhr der VM) → nur Ankündigung |
| `papierkorb-wiederherstellen` | ja | Chat und Dateien zurück, Chat läuft weiter |
| `win-datei-offen` | (win) | Ergebnis in Word geöffnet → bleibt, Meldung |
| `mac-dokumente-freigabe` | (mac) | keine macOS-Abfrage beim Löschen in `~/Documents/opencode` |
| `nutzer-loeschen` | ja | Testperson `abnahme-loesch-<vm>` mit Chat und PII-Werten anlegen, im Router löschen: PII-Dienst meldet »gelöscht«, Gerät optional geleert |
| `dsgvo-suche` | ja | Testbegriff (erfundene Person) in Chat, Ergebnis, Wissen, Papierkorb; Suche nur auf die Test-VMs: alle Fundstellen, kein Inhalt im Router |
| `dsgvo-offline` | | eine VM angehalten: Bericht »nicht erreicht«, nach Start »nachgereicht« |
| `dsgvo-loeschen` | ja | Auswahl löschen, Nachprüfung »gelöscht und geprüft«, laufender Chat wartet |
| `dsgvo-abschluss` | | Begriffe weg (Router-DB, Gerätedateien) |

Dev-Umgebung (nicht VM) mit API-Tests: Router-Kanal, Rechte, Ablauf der Frist, PII-Suche.

**Ausrollen** (jeweils erst Beta + Abnahme beider VMs, stable nach Freigabe):

| Schritt | Version | Abhängig von |
|---|---|---|
| 1 | Plugin 0.28.0 (Stufe 1) + Brain Setup 0.34.0 (Stufe 2) – Beta | Stufe 0 |
| 2 | Brain Setup 0.34.x + Manifest `aufbewahrung` (Stufe 3) – Beta, zuerst mit »nie« als Vorgabe, dann Frist einschalten | 1 |
| 3 | PII-Dienst 1.11.0 auf den M4 (InfraScout), Zugang setzen | – |
| 4 | Router 0.1.32x (Stufen 5, 6, Grundgerüst 7) auf den M4 | 3 |
| 5 | Brain Setup 0.35.0 (Stufen 6–8) – Beta | 4 |
| 6 | stable nach Kurzabnahme; Datenschutz-Seite im Router erst danach sichtbar schalten | 5 |

## Aufwand

| Stufe | Aufwand |
|---|---|
| 0 Vorklärung | 0,5–1 Tag |
| 1 Ergebnisse je Chat | 1 Tag |
| 2 Chat löschen | 1,5 Tage |
| 3 Automatisch löschen + Papierkorb-Seite | 2–3 Tage |
| 4 PII-Dienst | 2 Tage |
| 5 Nutzer löschen | 1,5–2 Tage |
| 6 Geräte-Aufträge | 1,5 Tage |
| 7 Datenschutz-Suche | 4–5 Tage |
| 8 Datenschutz-Löschung | 2–3 Tage |
| 9 Doku, Abnahme | 2 Tage |
| **Summe** | **etwa 18–22 Arbeitstage** |

## Risiken

- **opencode löscht unvollständig** (Ereignisse, Blobs, freie Seiten, Snapshots) → Stufe 0 klärt;
  sonst ist »gelöscht« im Bericht nicht wahr.
- **opencode-Updates** ändern Schnittstelle oder Felder (`time_viewed`) → Tests gegen die
  Manifest-Version, Löschlauf bricht bei unbekannter Antwort ab, statt zu raten.
- **Falsches automatisches Löschen** (Uhr, Pause, Manifestfehler) → 24-h-Grenze, Pause-Schutz,
  Ankündigung, Papierkorb, Startwert »nie« im ersten Ausrollen.
- **macOS-Abfragen** für »Dokumente« im Hintergrund → Abnahmefall; Ergebnisse dort nur löschen, wenn
  die Freigabe schon besteht, sonst »ausstehend«.
- **Last auf 70 Geräten** bei einer Suche → Grenzen, niedrige Priorität, Pause bei laufendem Chat.
- **Suchbegriffe sind selbst Personendaten** → nur bis Abschluss, nur an Geräte des Schlüssels,
  nicht in Logs (Brain Setup `log.txt`, Router-Protokoll nur »Anfrage 12, 3 Begriffe«).
- **PII-Dienst-Kanal still** (Zugang fehlt) → Router zeigt »zuletzt nachgefragt«, Löschungen
  bleiben sichtbar »ausstehend«.
- **Zentrale Sammlungen**: Löschen trifft alle Nutzer der Sammlung; nur deren Verantwortliche dürfen
  → Fund »nur durch die Verantwortlichen von … löschbar«.
- **Betriebsrat/Arbeitsrecht**: eine Suche auf den Arbeitsplätzen ist auch eine Kontrolle der
  Mitarbeitenden → offene Frage 5.

## Offene Fragen an den Betreiber

1. **Entschieden 2026-12-17:** Frist 30 Tage; gelöscht werden Chat und Arbeitsdateien, Ergebnisse bleiben; der Nutzer wählt frei, auch »nie«.
   Frage war – **Startwerte im Manifest:** Frist 3 Monate? Arbeitsdateien löschen, Ergebnisse behalten? Darf der
   Nutzer »nie« wählen, oder gilt eine Höchstfrist (`hoechstens`, z. B. 1 Jahr) bzw. eine feste Frist
   für die Bank (`festgelegt`)?
2. **Entschieden 2026-12-17:** ganzer Chat.
   Frage war – **Datenschutz-Löschung im Chat:** ganzen Chat löschen (einfach, sicher) oder nur die Nachrichten
   mit Treffern (opencode kann einzelne Nachrichten nur eingeschränkt löschen, Verlauf wird
   lückenhaft)? Vorschlag: ganzer Chat.
3. **Entschieden 2026-12-17:** der Fundstellen-Bericht reicht, kein Schritt »Kopie anfordern«.
   Frage war – **Kopie für die betroffene Person (Art. 15 Abs. 3):** Reicht der Fundstellen-Bericht, oder soll es
   einen dritten Schritt »Kopie anfordern« geben, bei dem die Geräte die gefundenen Stellen im
   Klartext an den Router schicken?
4. **Entschieden 2026-12-17:** der Bericht bleibt 1 Monat, dann löscht ihn der Router; die Verwaltung kann ihn vorher von Hand löschen.
   Frage war – **Aufbewahrung des Berichts** nach Abschluss (ohne Suchbegriffe): wie lange (Vorschlag 3 Jahre,
   Rechenschaftspflicht)?
5. **Entschieden 2026-12-17:** Brain Agent zeigt eine kurze Meldung bei Suche und Löschung (ohne zu nennen, nach wem gesucht wurde); keine Einbindung des Betriebsrats.
   Frage war – **Nutzer informieren:** Soll Brain Agent eine Suche bzw. Löschung auf dem Gerät anzeigen? Ist der
   Betriebsrat einzubinden?
6. **Entschieden 2026-12-17:** neu nachrechnen – ohne die Stimmen der gelöschten Person wird neu gezählt; Regeln, die dann nicht mehr reichen, fallen weg.
   Frage war – **PII-Entscheidungen beim Löschen einer Person:** Team- und Alle-Regeln, die (auch) aus ihren
   Stimmen entstanden, bleiben lassen oder neu nachrechnen (dann fallen manche Regeln weg)?
7. **Entschieden 2026-12-17:** eigene Agenten werden gelöscht, an Team/alle gegebene bleiben ohne Namen.
   Frage war – **Agenten der gelöschten Person:** eigene Agenten löschen, an Team/alle gegebene bleiben (ohne
   Namen) – einverstanden?
8. **Entschieden 2026-12-17:** Häkchen »auch auf seinen Geräten löschen« vorab an; Ergebnisdokumente bleiben.
   Frage war – **Geräte beim Löschen einer Person:** Häkchen »auch auf seinen Geräten löschen« standardmäßig an
   oder aus? Ergebnisdokumente mitlöschen?
9. **Entschieden 2026-12-17:** sofort endgültig, kein Papierkorb.
   Frage war – **Datenschutz-Löschung und Papierkorb:** endgültig (Vorschlag) – oder 7 Tage Papierkorb für
   Fehlbedienungen der Verwaltung?
10. **Entschieden 2026-12-17:** Feedback-Verläufe und gespeicherte Antworten werden mitdurchsucht; der Router löscht Feedback automatisch nach 30 Tagen.
    Frage war – **Router-eigene Daten:** Sollen Feedback-Verläufe und `responses.db` in die Suche (Vorschlag: ja),
    und soll das automatische Löschen auch Feedback nach einer Frist entfernen?
11. **Entschieden 2026-12-17:** auch die eigenen Dokumente in den Chat-Ordnern werden durchsucht; Treffer dort werden nur gemeldet, nicht gelöscht.
    Frage war – **Umfang der Gerätesuche:** reicht »Brain-eigene Ablagen« (Tabelle Stufe 7), oder sollen auch
    die eigenen Dokumente in Chat-Ordnern vollständig durchsucht werden (deutlich mehr Last, mehr
    Treffer, die Brain nicht löschen darf)?
12. **Entschieden 2026-12-17:** die Zwischenstände eines Chats werden mit dem Chat gelöscht.
    Frage war – **opencode-Snapshots** (Stufe 0): abschalten, mit dem Chat räumen oder als bekannte Lücke im
    Bericht nennen?
13. **Entschieden 2026-12-17:** der Plan ist als Ganzes freigegeben; je Stufe Tests, Beta auf den VMs und ein Bericht.
    Frage war – **Freigabe-Rahmen:** Ab Beta 181 nötig – soll dieser Plan als Ganzes freigegeben werden oder je
    Stufe?
