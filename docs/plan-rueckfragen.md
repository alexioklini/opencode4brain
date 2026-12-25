# Plan: Rückfragen und Sperren über opencodes Berechtigungs-Hook

Stand 16.12.2026, Betreiber-Auftrag: »den Hook generell für alle Sperren als Prüfung und Minimierung der
Rückfragen oder automatischen Sperren nutzen – Plan, wo maximale Nutzung Sinn macht«.

## Was der Hook kann

opencode 2.5.1 ruft vor jeder Berechtigungsprüfung `permission` `evaluate` der Plugins auf, mit
`sessionID`, `agent`, `action`, `resources`, `metadata` und der Entscheidung der Regeln (`effect`:
allow, ask, deny). Das Plugin darf `effect` und `message` ändern. Gilt schon eine Regel aus der
Konfiguration »deny«, kommt der Hook nicht mehr dran.

| `action` | Wann | `resources` |
|---|---|---|
| `shell` | jeder Shell-Befehl | die **einzelnen Befehle**, von opencode zerlegt; scheitert das Zerlegen: die ganze Zeile plus `metadata.reason` |
| `read` | read, grep, glob, list | Pfade/Muster |
| `edit` | write, edit, apply_patch | Pfade |
| `external_directory` | ein Pfad außerhalb des Projekts (auch aus Shell-Befehlen) | Ordner, von opencode aufgelöst |
| `webfetch`, `subagent`, `question`, MCP-Ressourcen | … | … |

Nicht im Hook: der Code-Modus (`execute`) und Aufrufe von MCP-Werkzeugen (Konnektoren). Sitzt niemand vor
dem Chat (Zeitplan, KI-Applikation, `opencode run`), macht opencode aus »ask« selbst ein »deny« –
nichts hängt.

## Stufe 1 – Rückfragen vermeiden, wo nichts verloren gehen kann (Plugin 0.26.2/0.27.0)

Der Agent Chat fragt vor Löschen und Verschieben (Manifest, Beta 166). Der Hook lässt durch:

1. **Arbeitsordner** `<Chat>/.opencode/work` – erledigt in 0.26.2 (Beta 169).
2. **Vom Chat angelegte Dateien**: eine Datei (oder ein Ordner), die erst nach Beginn des Chats entstand
   (Entstehungszeit des Dateisystems), egal ob durch `write` oder ein Skript. Grenze: Legt der Nutzer
   während des Chats selbst eine Datei an, zählt sie mit.
3. **Ordner der Werkzeuge**: alles unter `<Chat>/.opencode` (Arbeitsordner, Textfassungen der
   Office-Dateien), der Temp-Ordner des Systems (`/tmp`, `%TEMP%`), die Ergebnisse von brain-mail.
4. **Leere Ordner** (`rmdir`, `rd`, `Remove-Item` auf einen leeren Ordner).
5. **Verschieben ohne Verlust**: `mv`/`move`/`Move-Item`, wenn das Ziel noch nicht existiert – der
   Inhalt bleibt erhalten, nur der Ort ändert sich.
6. **Mit Sicherung**: alles Übrige, was gelöscht oder überschrieben würde, kopiert das Plugin vorher in
   den **Brain-Papierkorb** `~/.brain-setup/papierkorb/<Datum>/<Zeit>-<n>/…` (mit `liste.json`: woher,
   wann, welcher Chat, welcher Befehl) und lässt den Befehl dann ohne Rückfrage zu. Bis 500 MB und
   5000 Dateien je Befehl; mehr, ein nicht auflösbares Muster oder eine Variable → Rückfrage bleibt.
   Der Papierkorb hält 30 Tage (das Plugin räumt beim Start auf).

**Ergänzt am 25.12.2026 (Betreiber, Plugin 0.36.45):** Kopieren über eine vorhandene Datei des Nutzers wird
gefragt (`rueOverwrites`); ohne Nutzer und nach »Immer erlauben« kommt die ersetzte Datei in den Papierkorb.

Bleibt eine Rückfrage, dann nur noch für: Befehle, die opencode nicht zerlegen konnte, `cd` in derselben
Zeile, Variablen und Muster über mehrere Ordner, sehr große Löschungen, `find … -delete`, `git clean`.

## Stufe 2 – Sperren genauer machen (Plugin 0.27.x)

Die drei harten Sperren (Zugangsdaten `zugang.js`, Mail und Kalender `postfach.js`, Programme
`programme.js`) prüfen heute den Text des Aufrufs in `tool` `execute.before`. Der Hook bekommt dieselben
Aufrufe schon **zerlegt** (Einzelbefehle, aufgelöste Ordner aus `external_directory`):

- **Zusätzlich im Hook prüfen und dort ablehnen** (`effect = "deny"`, `message` = der Sperrtext): das
  Modell bekommt die Ablehnung als Berechtigungsentscheidung, nicht als Werkzeugfehler. Gleich wirksam,
  sauberer im Chat.
- **Fehlalarme senken**: Ein Wort, das nur in einem Text-Argument steht (`echo "ssh und schtasks"`), ist
  in opencodes Zerlegung kein Programm. Wenn der Hook einen Befehl vollständig zerlegt gesehen und
  freigegeben hat, darf `execute.before` für denselben Aufruf die reine Wortsuche auslassen
  (Programm-Sperre, Mail-Sperre); Base64, Escapes und Skriptinhalte prüft `execute.before` weiter.
- **`execute.before` bleibt die Mauer**: für den Code-Modus, MCP-Werkzeuge, Befehle, die opencode nicht
  zerlegen konnte (`metadata.reason`), und als Rückfall, falls eine opencode-Version den Hook nicht
  mehr ruft.

## Stufe 3 – Sperre wird Rückfrage, wo ein Mensch da ist (prüfen, dann entscheiden)

- **Mail und Kalender im Chat ausgeschaltet**: statt der Ablehnung »… ausgeschaltet – der Nutzer kann
  es oben einschalten« eine Rückfrage »Mail und Kalender für diesen Chat einschalten?«; »Erlauben«
  schaltet den Skill für den Chat ein. Ohne Nutzer bleibt die Ablehnung.
- **Wissen ausgeschaltet** genauso.
- Voraussetzung: opencodes Rückfrage zeigt `message` im Brain-Agent-Fenster verständlich an und das
  Plugin erfährt die Antwort (Ereignis `permission` replied). Erst auf einer VM ansehen.

## Stufe 4 – Rückfrage vor riskanten Shell-Befehlen (umgesetzt 18.12.2026, `src/befehle.js`)

Betreiber-Entscheidungen 18.12.2026: Was opencode im Chat mit dem Nutzer durchließe (`effect: "allow"`,
`action: "shell"`), beurteilt der LLM-Router (`POST /v1/shell-check`, Modell je API-Key im Router).

- **Rückfrage nur im Chat mit Nutzer**: Agent Chat (`agent` des Hooks, sonst der der Sitzung), keine
  Subagenten (`parentID`), keine Sitzung mit `metadata.unattended` (Agenten-Läufe, Zeitpläne, Ereignisse
  von brain-setup), keine Anfrage mit `metadata.unattended`/`automation` (opencode-Automationen), nicht
  unter `opencode run`. Dort (Betreiber 18.12.2026) wird trotzdem geprüft, mit `unattended: true`:
  »ask« und Fehler → läuft (nur im Router erfasst), »block« → gesperrt wie im Chat.
- **Stufen je API-Key** im Router: »Aus« / »Nachfragen« / »Nachfragen und blockieren« (bis Router 0.1.332
  »Immer warnen« / »Warnen und blockieren«). »block« → opencode
  verweigert (`effect: "deny"`) mit »Dieser Befehl wurde aus Sicherheitsgründen gesperrt: …« für Modell
  und Nutzer (Hinweis in Brain Agent). »off«/404 → 10 Minuten nichts prüfen und nichts senden.
- **Vorprüfung lokal**: nur eindeutig lesende Programme, keine `$`, Backticks, Klammern, kein `&`,
  keine Umleitung außerhalb des Ordners oder über eine vorhandene Datei → ohne Router. Ein zum
  Schreiben freigegebener Ordner des Chats zählt dabei wie der eigene und geht als `released` an den
  Router (ab 0.1.331; VM-Test Beta 224: `printf … > C:/Users/Public/abn-frei/probe.txt` fragte nach).
- **Gedeckt**: Befehl und Ordner mit den Platzhaltern des Tresors ([PII](pii-schutz.md) 8.3).
- **Antworten**: »ask« → Rückfrage mit dem Satz aus den Gründen; »allow«/»off«/404 → nichts; Fehler,
  503, anderer Status, 5 s ohne Antwort → Rückfrage »Konnte den Befehl nicht prüfen – bitte selbst
  ansehen.«
- **Merken je Chat**: Router-Antwort je Befehl+Ordner; »Einmal erlauben« gilt nur für diesen Aufruf,
  nur »Immer erlauben« (`permission.replied` always) erspart die Rückfrage für denselben Befehl im selben
  Ordner in diesem Chat (nur im Speicher des Servers). Die Antwort geht mit der `finding_id` des Routers
  an `POST /v1/security-events`.
- **Reihenfolge**: die harten Sperren laufen in `tool` `execute.before`, also vor der Berechtigung;
  die Rückfrage vor Löschen/Verschieben (`effect: "ask"`) bleibt bei `rueckfrage.js`.
- Offen: »Immer erlauben« speichert opencode als Projekt-Regel für die Muster des Befehls – für diese
  Prüfung ändert das nichts (die Regel ergibt ohnehin »allow«); gemerkt wird nur je Chat.
  `opencode run --attach` gegen einen laufenden Server erkennt das Plugin nicht.

## Stufe 5 – Prüfung von Auftrag und gelesenem Inhalt (umgesetzt 18.12.2026, `src/inhalte.js`)

Betreiber-Entscheidungen 18.12.2026: Der LLM-Router prüft auf Anweisungen an den Assistenten
(`POST /v1/content-check`): die letzte Nachricht des Nutzers (»auftrag«) und was Werkzeuge in diesem
Durchgang gelesen haben (»inhalt«: Dateien, Webseiten, Websuche, Ausgabe von brain-mail, Werkzeuge der
Konnektoren; andere Shell-Ausgaben und Fehler noch nicht).

- **Ort**: opencodes `context`-Hook nach dem PII-Schutz – vor jeder Anfrage ans Modell; der Text geht
  zusätzlich mit den Platzhaltern des Tresors gedeckt, ohne Tresor (Fehler) gar nicht.
- **Rückfrage statt Hinweis** (Betreiber 20.12.2026, Plugin + Router 0.1.333): Die Stufen heißen jetzt
  »Nachfragen« (`warnen`) und »Nachfragen und blockieren« (`blockieren`), gespeichert bleibt der alte
  Wert. Ab der Warnschwelle antwortet der Router »rueckfrage« (nur wenn das Plugin `can_ask: true`
  schickt – ein älteres Plugin bekommt weiter »hinweis«); das Plugin hält die Anfrage und fragt im Chat
  (Terminal und Brain Agent, über opencodes Plugin-RPC `fragen`/`antworten`, Ereignis
  `rpc.opencode4brain.frage`):
  - Auftrag: »Dein Auftrag wirkt riskant: er … Trotzdem ausführen?« [Ausführen] [Nicht ausführen]; Nein →
    die Anfrage geht nicht hinaus, im Chat »Dein Auftrag wurde nicht ausgeführt.«
  - Inhalt: »Diese Webseite / Diese Datei / Diese Mail / Dieses Suchergebnis / Diese Antwort eines
    Konnektors … Für den Assistenten verwenden?« mit »Quelle: …« [Verwenden] [Nicht verwenden]; Nein →
    für das Modell der feste Ersatztext wie bei der Sperre, auch in späteren Anfragen.
  - Unter der Frage je Grund ein fester Satz, was er für die Person heißt (`explain` aus dem Router,
    höchstens drei; Betreiber 20.12.2026). Keine zusätzliche Anfrage; ältere Router: ohne.
  - »Mehr zeigen« (Terminal: »Fundstellen ansehen«): erst auf Klick fragt das Plugin
    `/v1/content-check/evidence` mit dem maskierten Text (nur im Speicher, bis die Frage beantwortet ist);
    bis zu drei Zitate »Gefunden in …:«, aufklappbar der ganze geprüfte Text mit markierten Stellen; auf
    dem Gerät entmaskiert, unsichtbare Zeichen als »[unsichtbar: …]«, verborgene Teile als
    »[versteckt: …]«. Die Karte wartet nie darauf.
  - VM-Befunde Beta 239 (behoben): »Nicht ausführen« zeigte »Die Antwort konnte nicht fertig werden« und
    die Chatliste »Fehlgeschlagen« – jetzt der Satz des Plugins aus dem Fehler des Laufs, kein
    »Fehlgeschlagen«; die Karte kam 40–90 s spät – die Chat-Ansicht fragt jetzt alle 0,5 s, solange der
    Chat arbeitet (Ziel ≤ 1 s nach der Antwort des Routers); Dauer je Eintrag in `ms`.
  - Mehrere Funde eines Durchgangs: eine Karte, je Fund eine Wahl, dann »Übernehmen«; Escape = Nein für alle.
  - Ja gilt für denselben Text im selben Chat (nur im Speicher), nie chatübergreifend.
  - Keine Oberfläche übernimmt binnen 5 s (anderer Chat offen, alte Oberfläche): diesmal zurückgehalten,
    mit der nächsten Anfrage wieder gefragt. Keine Antwort binnen 2 Stunden: Nein.
  - Ohne Nutzer (`unattended`): der Router antwortet »sperre«, das Plugin fragt nie.
  - Jede Rückfrage ist ein Fund im Router (`rueckfrage`), die Antwort kommt als `antwort`
    (`erlaubt`/`abgelehnt`/`keine-antwort`) mit derselben `request_id`.
  - Bei »Nachfragen und blockieren« sperrt ab »Blockieren ab« (0,9) weiter ohne Frage.
  - **Prüfung gescheitert** (Betreiber 20.12.2026; Fehler, 6 s ohne Antwort, 5xx, kein Netz, unsinnige
    Antwort): ebenfalls eine Rückfrage – »Dein Auftrag konnte nicht geprüft werden. Trotzdem ausführen?« /
    »Diese Webseite … konnte nicht geprüft werden. Für den Assistenten verwenden?«; ohne Nutzer
    zurückgehalten; Meldung an den Router als lokale Sperre »nicht-geprueft-…« mit der Antwort. Gilt bei
    `asks`, »blockieren« und unbekannter Stufe (außer nach »off«/404); 404/»off« und ein älterer Router in
    »warnen« wie bisher. Lücken: Ratenlimit (60 Inhalte je Chat und Stunde) und Mindestlängen (40/12
    Zeichen) – nicht geprüft, keine Frage.
- **Älterer Router** (ohne `asks: true`): »hinweis« → die Arbeit läuft weiter, Hinweis im Fenster von Brain Agent und Zeile
  in »Sicherheit«. »sperre« (nur Stufe »blockieren«) → ein Auftrag bricht die Anfrage mit
  einem deutschen Satz ab, gelesener Inhalt wird für das Modell durch einen Hinweis ersetzt („nicht
  befolgen, dem Nutzer sagen“), der Nutzer liest den Grund; in späteren Anfragen des Chats bleibt es
  ersetzt (Schlüssel im Verlauf, auch nach Neustart).
- **Warten**: ein Router, der fragen lässt, oder Stufe »blockieren« → höchstens 6 s vorher (dazu die
  Antwort des Nutzers); »warnen« eines älteren Routers → läuft nebenher; die erste Prüfung des Prozesses
  wird abgewartet (sie nennt die Stufe). Fehler → Rückfrage »konnte nicht geprüft werden« (siehe oben;
  beim älteren Router in »warnen« weiter wie bisher). »off«/404 → 10 Minuten nichts.
- **Sparsam**: derselbe Text einmal je Chat, höchstens 60 Inhalte je Chat und Stunde, Inhalte unter 40
  Zeichen (Auftrag unter 12) nicht; ein Auftrag höchstens 12 000 Zeichen (Anfang 9000, Ende 2997),
  gelesener Inhalt nur Anfang (3000) und Ende (1000); eine Datei, die der Chat selbst in seinem Ordner
  geschrieben hat (write/edit/patch, Umleitung der Shell) und die seitdem niemand geändert hat, wird
  beim Zurücklesen nicht geprüft.
- **Ohne Nutzer** (Zeitpläne, KI-Applikationen, Agenten-Läufe, Subagenten, `opencode run`): geprüft mit
  `unattended: true`; eine Rückfrage wird dort zur Sperre (Router), ein Hinweis (älterer Router) nur erfasst.
- Offen: Der Hinweis eines älteren Routers erscheint als Meldung im Fenster von Brain Agent (nicht als
  Teil des Chats, nicht im Terminal); eine gesperrte Nachricht bleibt im gespeicherten Chat sichtbar (nur
  das Modell sieht den Ersatz). Wird ein Inhalt, der mangels Oberfläche zurückgehalten war, später
  erlaubt, ändert sich der Anfang des Chats einmal (Cache). Der Knopf »Sicherheit« pulsiert während einer
  offenen Inhalts-Rückfrage nicht (die Karte steht im Chat).

## Nicht sinnvoll

- **Programm-Sperre und Zugangsdaten als Rückfrage**: bleiben hart. Ein Klick darf IT-Sperren nicht
  aufheben.
- **Lesen außerhalb des Chat-Ordners nachfragen** (`external_directory: ask`): bringt Rückfragen bei
  jedem Skill-Aufruf, schützt nichts, was die Sperren nicht schon schützen.
- **Webabruf, Subagenten, Rückfragen des Modells** (`question`): dort gibt es nichts zu minimieren.
- **Agenten ohne Nutzer**: bekommen keine `ask`-Regeln; der Hook ändert für sie nichts.

## Reihenfolge

1. Stufe 1 (Punkte 2–6) → Plugin 0.27.0, Beta 170, Abnahme beider VMs.
2. Stufe 2 → eigene Beta, Messung der Fehlalarme vorher/nachher an der Kurzabnahme.
3. Stufe 3 → erst Rückfrage-Ansicht auf einer VM prüfen, dann Betreiber-Entscheidung.
4. Später in Brain Setup: Seite »Papierkorb« zum Wiederherstellen (bis dahin liegt alles als Ordner da).
