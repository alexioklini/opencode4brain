# Plan: eigene Mails und Kalender in Brain Agent

Stand 12.12.2026 · **Phase 1 als Beta:** Plugin `opencode-mail-kalender` 1.0.0 (`mail-kalender/`,
Tag `mail-kalender-v1.0.0`) mit Skill `mail-kalender` und Programm `brain-mail` 1.0.0 (Release
`mail-kalender-bin-v1.0.0`), Stufe „Auf Anfrage“; dazu brain-setup 0.24.3 (Texte für Mail und
Kalender in der `Info.plist`), ausgeliefert mit Beta 112. Plugin 1.0.1 mit brain-mail 1.1.0 (Release
`mail-kalender-bin-v1.1.0`): Testsperre für die Abnahme (`<config>/mail-kalender/abnahme.json`: nur Ordner
Brain-Abnahme und Einträge mit `[ABN-MK]`), Apple Mail sucht auch lokale Postfächer; Abnahmebereich `mail-kalender`.
Plugin 1.0.2 mit brain-mail 1.1.1 (Release `mail-kalender-bin-v1.1.1`), nach der Abnahme von Beta 113:
Outlook-Termine mit dem Datum im Format der Windows-Region (ein deutsches Outlook las `2031-03-13 00:00` im
Jet-Filter nicht und fand keinen Termin), findet das nichts, derselbe Zeitraum als DASL-Filter in UTC; jeder
Treffer wird zusätzlich gegen den Zeitraum geprüft. `pruefen` auf dem Mac fragt macOS zuerst, ob Mail läuft und
gesteuert werden darf (ohne Apple Event an Mail), dann antwortet Mail binnen 20 s – sonst sagt der Fehler, ob
eine Abfrage von macOS offen ist oder in Mail ein Fenster wartet; mit Testsperre nur das lokale Postfach
Brain-Abnahme (keine Konten, keine Postfächer der Konten). Ziel: In Chats und in Agenten (auch zeitgesteuert, ohne dass jemand zusieht) die
**eigenen** Mails und den **eigenen** Kalender lesen; später Entwürfe und Termine mit Bestätigung,
zuletzt Auslöser wie „neue Mail“.

## 1. Empfehlung in Kürze

1. **Skill + eigenes Programm `brain-mail`**, kein Werkzeug im Plugin und in Phase 1–2 kein
   Konnektor. Das Programm ist **ein Go-Programm je Plattform** (wie brain-setup und
   tambas-konnektor), ohne Python, ohne Installation durch den Benutzer.
2. **Windows: Outlook (klassisch) über sein Objektmodell (COM)** als Hauptweg. Es braucht keine
   App-Registrierung, keine Zustimmung eines Administrators und keine Eingaben – es nutzt das
   Outlook, das am Gerät schon angemeldet ist, samt Offline-Kopie.
   **Microsoft Graph** ist im Programm als zweiter Weg vorhanden und wird erst eingeschaltet, wenn die
   Bank-IT eine App-Registrierung mit Zustimmung bereitstellt (oder wenn „neues Outlook“ kommt).
3. **macOS: Apple Mail über AppleScript, Kalender über EventKit.** Beides fragt macOS einmal je
   Gerät; eine MDM-Vorgabe (PPPC-Profil) der Bank kann die Fragen vorab beantworten.
4. **Ergebnisse gehen in eine Datei, das Modell liest sie mit `read`** – so gilt die volle
   PII-Prüfung (Namen eingeschlossen), nicht nur die Musterprüfung der Shell.
5. **Phase 1 nur lesen.** Senden, Antworten, Zusagen gibt es im Programm nicht. Phase 2 legt nur
   **Entwürfe** an (Outlook-Ordner „Entwürfe“), abgeschickt wird in Outlook von Hand.
6. **Phase 3 (Auslöser „neue Mail“)** braucht einen Konnektor, weil Agenten nur auf Ereignisse von
   Konnektoren starten. Dafür bekommt dasselbe Programm den Befehl `brain-mail mcp` (lokaler
   stdio-Konnektor mit Ereignissen); das Lesen der Mail bleibt beim Skill.
7. Verteilt wird alles über das Manifest als eigenes Plugin `mail-kalender` (Stufe „Auf Anfrage“).

## 2. Ausgangslage

| | Windows (Bank) | macOS |
|---|---|---|
| Mailprogramm | Outlook klassisch (Microsoft 365 Apps), Exchange Online | Apple Mail, Kalender; vereinzelt Outlook für Mac |
| Anmeldung | Entra ID, Gerät in Entra ID, SSO (WAM/PRT) | Konto in Mail/Internetaccounts |
| Rechte | keine Administratorrechte | keine Administratorrechte |
| Shell des Modells | Git Bash (Pfade mit `/`) | zsh |

Verbindliche Regeln dieses Projekts: neue Fähigkeiten = lokales Programm + Skill
(keine eigenen Werkzeuge); was zum Modell geht, wird gedeckt (PII-Grundsatz, [pii-schutz.md](pii-schutz.md)); Umschalten je
Chat muss cache-stabil sein; Oberfläche ohne Interna; alles wird von brain-setup installiert,
aktualisiert und verwaltet – keine Handarbeit am Gerät.

## 3. Wege unter Windows

| | Outlook-Objektmodell (COM) | Microsoft Graph | EWS | IMAP/SMTP |
|---|---|---|---|---|
| Voraussetzung | Outlook klassisch installiert, Profil eingerichtet | App-Registrierung in Entra ID, **Administrator-Zustimmung** für `Mail.Read`, `Calendars.Read` (delegiert) | – | – |
| Anmeldung | die von Outlook (nichts zu tun) | einmal im Browser; auf einem Entra-Gerät meist ohne Rückfrage (SSO) | – | bei Exchange Online nur OAuth (Basic Auth seit 2022 aus) |
| Offline | ja, Offline-Kopie (Cached Mode) | nein | – | – |
| Ohne laufendes Outlook | startet Outlook unsichtbar mit dem Standardprofil | ja | – | – |
| Frei/Gebucht anderer | `Recipient.FreeBusy` | `getSchedule` | – | – |
| Neues Outlook (olk.exe) | **geht nicht** (kein COM) | geht | – | – |
| Sicherheitsabfrage | Outlook-Sicherheitsabfrage möglich (unten) | keine | – | – |
| Zukunft | Microsoft unterstützt Outlook klassisch nach eigener Ankündigung mindestens bis 2029 | Microsofts Hauptweg | wird in Exchange Online abgeschaltet (Ankündigung: ab 1.10.2026, vollständig 2027 – Stand bei der IT prüfen) | – |
| Urteil | **Phase 1** | **Option**, sobald die IT zustimmt | ausgeschlossen | ausgeschlossen |

**WAM aus Go:** Die Windows-Anmeldung (WAM) bietet Microsoft über MSAL (.NET, C++, Python mit
`pymsalruntime`), nicht für Go. brain-mail meldet deshalb im **Standardbrowser** an (Authorization
Code mit PKCE, Rücksprung an `http://localhost:<Port>`). Auf einem Gerät in Entra ID meldet Edge
mit dem Primary Refresh Token ohne Rückfrage an; Chrome nur mit der Richtlinie bzw. Erweiterung
für Windows-Konten. Ersatzweg: Gerätecode (`brain-mail anmelden --geraetecode`) – den sperren viele
Banken per Conditional Access. Ein echter WAM-Weg wäre ein kleines .NET-Hilfsprogramm oder MSAL
Python in der gemeinsamen Umgebung; erst nötig, wenn der Browserweg in der Bank nicht trägt.

### 3.1 Outlook-Sicherheitsabfrage („Object Model Guard“)

Liest ein fremdes Programm Adressen, den Text einer Mail oder sendet es, zeigt Outlook
„Ein Programm versucht, auf E-Mail-Adressinformationen zuzugreifen, die in Outlook gespeichert sind …“
mit „Zulassen“ für 1–10 Minuten. Outlook verzichtet darauf, wenn

- das Windows-Sicherheitscenter einen **aktiven, aktuellen Virenschutz** meldet (Vorgabe
  „Warnen, wenn der Virenschutz inaktiv oder veraltet ist“) – auf verwalteten Bankgeräten mit
  Defender oder einem gemeldeten anderen Produkt der Normalfall; oder
- eine **Gruppenrichtlinie** den programmgesteuerten Zugriff erlaubt
  (`HKCU\Software\Policies\Microsoft\Office\16.0\Outlook\Security`, z. B. `PromptOOMAddressInformationAccess`,
  `PromptOOMAddressBookAccess`, `PromptOOMSend`; Wert 2 = immer erlauben – für brain-mail nur die
  Lese-Einträge, `PromptOOMSend` bleibt auf „fragen“ oder „verweigern“).

Meldet ein Virenschutz sich nicht beim Sicherheitscenter, kommt die Frage bei jedem Lauf. Im Chat
beantwortet der Benutzer sie; ein **Agent ohne Zuschauer** hängt dann, bis jemand antwortet.
Deshalb ist die Frage an die IT (Abschnitt 14) Voraussetzung für Agenten. Lehnt der Benutzer ab,
meldet brain-mail „Outlook hat den Zugriff abgelehnt …“ (`art: keine-berechtigung`).

Weitere Grenzen von COM: Outlook und brain-mail müssen mit gleichen Rechten laufen (nicht eines
„als Administrator“, sonst `0x80080005`); ein offenes Dialogfenster in Outlook blockiert Aufrufe
(`0x80010001`, „Outlook ist gerade beschäftigt“); COM sieht nur Outlook **in derselben
Windows-Sitzung desselben Benutzers** – ein Dienst als SYSTEM oder eine andere Sitzung sieht es nicht.

## 4. Wege unter macOS

| | Apple Mail (AppleScript) | Kalender (EventKit) | Outlook für Mac | Graph |
|---|---|---|---|---|
| Zugriff | Apple Events an Mail | Framework EventKit (über JXA) | AppleScript nur im alten Outlook für Mac, im neuen kaum | wie Windows |
| Frage von macOS | „„Brain Setup“ möchte auf „Mail“ zugreifen …“ (Automation), einmal | „„Brain Setup“ möchte auf deinen Kalender zugreifen“, einmal | – | keine |
| Wer fragt | seit brain-mail 1.1.2 immer Brain Setup (seit 1.1.3 die laufende Menüleisten-App, sonst eine eigene Instanz über LaunchServices, siehe unten); vorher der verantwortliche Prozess der Kette | ebenso | – | – |
| Wiederholungen | – | EventKit löst Serien auf | – | – |
| Frei/Gebucht anderer | – | **nein** (nur eigener Kalender) | – | `getSchedule` |
| Urteil | Phase 1 | Phase 1 | nicht verfolgt | Option |

Kalender über AppleScript an die App Kalender scheidet aus: sie liefert Serientermine nicht als
einzelne Termine.

**Gemessen auf diesem Mac (12.12.2026, nur Zahlen):** ein Konto, 8 Ordner, 181 014 Mails, davon
178 143 im Posteingang.

| Abfrage | Ergebnis |
|---|---|
| Ordner mit Anzahl (`mail ordner`) | 14–17 s (90 s, solange Mail noch an einer abgebrochenen Abfrage rechnete) |
| JXA `whose` nach Datum über den Posteingang | nach 120 s abgebrochen |
| AppleScript `date received of messages 1 thru 100` im Posteingang mit 178 143 Mails | nach 120 s abgebrochen (`-1712`) |
| `mail suchen` in einem Ordner mit 342 Mails, 10 Treffer | 4,9 s |
| `mail suchen` in einem Ordner mit 2 483 Mails, 10 Treffer | 13,8 s |
| `mail suchen` ohne Treffer über 10 Jahre im Ordner mit 2 483 Mails (alles durchsucht) | 144 s |
| `mail lesen`, Text auf 500 Zeichen gekürzt | 1,2 s |

Folgerung: Apple Mail trägt bei Postfächern in der üblichen Größe und kurzen Zeiträumen (Vorgabe 30
Tage; eine Suche ohne Treffer liest den ganzen Zeitraum, rund 1 s je 100 Mails), **nicht** bei sehr großen
Posteingängen (ab etwa 100 000 Mails). Abgebrochene Abfragen rechnen in Mail weiter und bremsen die
nächsten Minuten. Spotlight (`mdfind`) liefert ohne Festplattenvollzugriff keine Mails (gemessen: 0
Treffer). **Seit brain-mail 1.2.0 / Brain Setup 0.25.0** liest Brain Setup deshalb die eigenen Daten von Mail
(Index und `.emlx`) und den Kalender über EventKit selbst; AppleScript und JXA bleiben der Rückfall
(Abschnitt 10.2).

**In brain-setup (seit 0.24.3):** Die `Info.plist` der App (`setup/place_darwin.go`) trägt
`NSAppleEventsUsageDescription` („Damit Ihre Mails auf Wunsch im Chat gelesen werden können.“),
`NSCalendarsFullAccessUsageDescription` und `NSCalendarsUsageDescription` („Damit Ihre Termine auf
Wunsch im Chat gelesen werden können.“) – macOS 14+ lehnt eine Kalenderanfrage ohne diesen Text ab.
Die Fragen von macOS nennen die App beim Namen des Bundles: „„Brain Setup“ möchte auf „Mail“
zugreifen“. Die neue `Info.plist` ändert die Signatur der App; die Fragen erscheinen danach einmal.

**Wer wirklich fragt – gemessen auf mac-test (12.12.2026, Beta 115, macOS 27.2.1):** macOS ordnet einen
Zugriff dem *verantwortlichen* Prozess der Kette zu (`responsibility_get_pid_responsible_for_pid`, über
JXA `ObjC.bindFunction` abgefragt), nicht `osascript` und nicht brain-mail. Ergebnis:

| Prozess | Elternprozess | verantwortlich |
|---|---|---|
| `brain-setup app --replace` (Menüleiste, nach einem Update neu gestartet) | launchd | sich selbst |
| `brain-setup window …` | die App | sich selbst |
| `brain-setup agent` (LaunchAgent) | launchd | sich selbst |
| `opencode serve --service` (führt die Shell jedes Chats aus) | launchd (in der Koalition der App) | **sich selbst** – das Programm `opencode` (Kennung `opencode`, ohne `Info.plist`) |
| `opencode-pty daemon` | der opencode-Dienst | sich selbst |
| Shell über `osmates vm exec` (Abnahme) | `osmates-agent` (root) | `osmates-agent` (root) |

Ein Kind erbt die Verantwortung sonst (gemessen: `sh`, `zsh`, Bun-`spawn` auch mit `detached`). Für einen
Chat war also nicht Brain Setup verantwortlich, sondern `opencode` – ohne
`NSCalendarsFullAccessUsageDescription` lehnt macOS eine Kalenderanfrage ohne Frage ab (Apple:
„requires NSCalendarsFullAccessUsageDescription … otherwise the request fails“; *auf mac-test an der Abnahme
gesehen, im Chat nicht geprüft*), und die Frage für Mail hätte „opencode“ genannt. Dasselbe in der Abnahme
für den Agenten von OSMates: `pruefen` meldete „noch nicht gefragt“, das Lesen sofort „nicht erlaubt“.

**Lösung seit brain-mail 1.1.2 / brain-setup 0.24.5:** brain-mail verlässt sich nicht auf die Kette. Es
legt jedes Skript in eine Datei und lässt LaunchServices eine neue Instanz von Brain Setup starten
(`open -n -g -j -W -a "~/Applications/Brain Setup.app" --args apple-zugriff <Anfrage> <Antwort>`); diese führt
`osascript` als ihr Kind aus und schreibt Ausgabe und Exit-Code zurück. Eine von LaunchServices gestartete
App ist für sich selbst verantwortlich, ihr `osascript` erbt das (lokal gemessen: Instanz → sich selbst,
`osascript` → Instanz). So fragt macOS immer „„Brain Setup“ möchte …“ und merkt sich das für Brain Setup –
gleich, ob der Chat im Fenster, im Terminal, in der Desktop-App oder in einem Agenten läuft. Ohne Antwort
(Brain Setup vor 0.24.5, kein Anmeldefenster) läuft `osascript` wie bisher direkt; `BRAIN_MAIL_DIREKT=1`
erzwingt das. Kosten: ein Start der App je Skript (lokal ≈ 110 ms, siehe unten).

**Seit brain-mail 1.1.3 / brain-setup 0.24.6 – die laufende App statt einer Instanz je Skript**
(Entscheidung des Besitzers): Die Menüleisten-App, die ab der Anmeldung ohnehin läuft, nimmt die Skripte
selbst an (`setup/apple_dienst_darwin.go`) und führt `osascript` als ihr Kind aus. Weg: Unix-Socket
`~/.brain-setup/zugriff/apple.sock` – Ordner 0700, Socket 0600, dazu muss der Benutzer der Gegenseite
(`LOCAL_PEERCRED`) derselbe sein; kein TCP-Port. Je Verbindung eine JSON-Anfrage und eine JSON-Antwort,
dasselbe Format wie `apple-zugriff` (Sprache nur AppleScript oder JavaScript, Zeitlimit höchstens 5 Minuten,
wie bisher 60 s für die Mail-Probe und 150 s für Skripte). Bis zu 4 Skripte laufen zugleich (mehrere Chats),
weitere warten; schließt brain-mail die Verbindung (Chat abgebrochen), endet das Skript. Die Schranke ist
„derselbe Benutzer“: jeder Prozess dieses Benutzers könnte `osascript` ohnehin selbst starten. Keine eigene
Helfer-App: sie stünde unter einem zweiten Namen in den Systemeinstellungen.

Reihenfolge in brain-mail (`mail-kalender/brain-mail/apple_darwin.go`):

1. Socket der App – der Normalfall;
2. kein Socket und keine App laufend (`app.json` nennt keinen lebenden Prozess; z. B. ein Agent vor der
   Anmeldung oder die App beendet): brain-mail startet sie im Hintergrund (`open -g -j -a "Brain Setup.app"
   --args app --background`, ohne `-n`) und wartet bis zu 15 s auf den Socket;
3. immer noch keiner (eine App älter als 0.24.6 läuft, kein Anmeldefenster): Instanz je Skript wie in 1.1.2;
4. keine Antwort: `osascript` direkt, mit einem Hinweis auf stderr.

Bricht die Verbindung mitten im Skript ab (App beendet, Update), meldet brain-mail einen Fehler und führt
das Skript nicht anderswo noch einmal aus (es könnte schon etwas getan haben). Ein brain-mail-Aufruf merkt
sich, dass die App nicht kam, und wartet beim zweiten Skript nicht erneut.

Lokal gemessen (12.12.2026, macOS 27.3, Scratch-Bundle `dev.opencode4brain.scratch-zugriff` mit genau
`apple_dienst_darwin.go` und `apple_zugriff.go`, danach gelöscht; `responsibility_get_pid_responsible_for_pid`
über JXA):

| Start der App | App verantwortlich | `osascript`-Kind verantwortlich |
|---|---|---|
| launchd (wie der Anmeldestart, LaunchAgent) | sich selbst | **die App** |
| LaunchServices (`open -g -j -a`, aus einer Terminal-Kette) | sich selbst | **die App** |
| Neustart über `open -n` aus der von launchd gestarteten App | sich selbst | **die App** |
| Neustart als Kind der alten App (`exec`, eigene Prozessgruppe, alte App endet) – so bisher `restartIfReplaced` | „sich selbst“ | **sich selbst** (`osascript`) – falsch zugeordnet |

Die letzte Zeile ist ein Fund: Ein Prozess, dessen Verantwortlicher beendet ist, meldet sich selbst, seine
Kinder aber erben den beendeten Verantwortlichen und melden ebenfalls sich selbst. Die Messung auf mac-test
(„`brain-setup app --replace` → sich selbst“, oben) sah daher richtig aus, war es für Kinder aber nicht.
Seit 0.24.6 startet die App sich nach einem Update über LaunchServices neu (`open -n -g -j -a … --args app
--replace`), und eine 0.24.6, die eine ältere Version noch selbst gestartet hat (Elternprozess nicht launchd),
startet sich beim Start einmal so neu – schon das Update auf 0.24.6 gibt also „Brain Setup“, nicht erst die
nächste Anmeldung.

Dauer je Anfrage (lokal, triviales JXA-Skript): `osascript` allein ≈ 37 ms; über den Socket der laufenden
App ≈ 35 ms (Mittel aus 20, die erste ≈ 120 ms); Instanz je Skript (`open -n -g -j -W`) ≈ 110 ms (Mittel aus
5). *Auf mac-test zu messen*, dort ist der App-Start langsamer.
`pruefen` und das Lesen fragen damit im selben Zusammenhang – ihre Angaben zum Kalender widersprechen sich
nicht mehr; ein sofort abgelehnter Kalender heißt „abgelehnt, ohne zu fragen“, ein unverändert „nicht
gefragt“ heißt „macOS kann hier nicht fragen“. Im Fenster zeigt Skills → Mail und Kalender auf dem Mac
„Zugriff“ (Mail, Kalender) und den Knopf **„Zugriff erlauben“** (`brain-mail zugriff --fragen`): die Fragen
kommen, während man auf das Fenster schaut, nicht mitten im Chat.

Grenzen: Brain Setup ist ad hoc signiert; macOS verbindet die Erlaubnis mit dieser Signatur, ein Update der
App kann daher erneut fragen (*nicht geprüft*; eine Signatur mit Developer ID würde das beheben). Gleicher
Benutzer kann ein ad hoc signiertes Programm ohnehin steuern; `apple-zugriff` nimmt nur Dateien dieses
Benutzers aus einem Ordner, in den sonst niemand schreibt, und nur AppleScript oder JavaScript.

## 5. Skill + Programm oder Konnektor (MCP)?

| | Skill + `brain-mail` (Shell) | lokaler Konnektor (stdio), von opencode gestartet | eigener Dienst (dauerhaft) |
|---|---|---|---|
| Chats | ja; Stufe je Chat wie bei anderen Skills | ja; Wahl je Chat wie bei Konnektoren | ja |
| Agenten zeitgesteuert | ja (Skill im Agenten erlaubt) | ja | ja |
| Agent startet bei „neue Mail“ | **nein** – Auslöser gibt es nur für Ereignisse von Konnektoren | **ja** (MCP-Erweiterung „Events“, wie Demo-Bank) | ja, aber nur über einen Konnektor davor |
| PII-Prüfung des Ergebnisses | **voll**, weil das Modell die Datei mit `read` liest | nur „schnell“ (Muster, keine Namen): heute gilt für jeden Konnektor-Aufruf (`execute`) die schnelle Stufe | wie Konnektor |
| Cache | Skill-Liste fest, Text erst bei Gebrauch | Werkzeuge im Code-Modus, Umschalten cache-stabil gemessen | wie Konnektor |
| Lebensdauer | ein Prozess je Befehl, danach weg | ein Prozess, solange der opencode-Dienst läuft (nicht je Chat) | immer |
| Neue Fehlerquellen | keine | Verbindung, Neustart des Dienstes bei Änderungen | Dienst, Autostart, Updates |
| Projektregel | entspricht „keine eigenen Werkzeuge“ | Ausnahme, nur begründet | Ausnahme |

**Entscheidung:** Phase 1–2 Skill + Programm. Der einzige Grund für einen Konnektor ist der
Auslöser in Phase 3; er bringt keinen Gewinn fürs Lesen, aber eine schwächere PII-Prüfung. Darum
liefert der Konnektor in Phase 3 **nur das Ereignis** mit Kennung und Zeit (kein Absender, kein
Betreff), und der Agent liest die Mail über den Skill.

## 6. Sicherheit

- **Nur lesen in Phase 1.** Das Programm hat keinen Befehl zum Senden, Antworten, Weiterleiten,
  Löschen, Verschieben, Zusagen oder Absagen. Der Skill verbietet Umwege (eigenes AppleScript,
  PowerShell, Outlook-Automatisierung).
- **Phase 2: Entwürfe statt Senden.** `mail entwurf` legt eine Antwort oder neue Mail in „Entwürfe“
  an (Outlook: `Reply()` / `CreateItem` + `Save()`, nie `Send()`; Apple Mail: `make new outgoing
  message` mit `visible:true`, nie `send`; Graph: `createReply`/`messages` POST, nie `send`). Die App
  zeigt „Entwurf in Outlook angelegt“ mit Knopf „In Outlook öffnen“; abgeschickt wird in Outlook.
  Termine: `kalender vorschlag` legt einen Termin **ohne Einladung** im eigenen Kalender an
  (Outlook `MeetingStatus = olNonMeeting`) oder nur eine `.ics`-Datei zum Öffnen. Zusagen/Absagen
  zu Einladungen nur mit einer Bestätigung je Vorgang in der App (Dialog wie die PII-Prüfung,
  nicht über das Modell) – erst, wenn das jemand wirklich braucht.
- **Agenten** dürfen in keiner Phase senden oder zusagen; Entwürfe ja.
- **Datensparsamkeit:** `mail suchen` liefert nur Kopfdaten (Datum, Absender, Betreff, ungelesen,
  Anzahl Anhänge), höchstens 100 Treffer, ohne `--seit` nur 30 Tage; Vorschau nur mit `--vorschau`
  (200 Zeichen). `mail lesen` kürzt auf 4 000 Zeichen (bis 50 000 auf Wunsch). Anhänge nur als Name
  und Größe; gespeichert wird einer nur mit `mail anhang` – der Skill verlangt vorher die Zustimmung
  im Chat. Termine: Teilnehmer nur als Anzahl. Frei/Gebucht anderer: nur Zeiten, keine Betreffe.
- **Ergebnisdateien:** im Cache des Benutzers (`~/Library/Caches/opencode4brain/mail`,
  `%LOCALAPPDATA%\opencode4brain\mail`), Rechte nur für den Benutzer, nach 24 Stunden gelöscht.
  Bewusst **nicht** unter `~/.config/opencode` oder `~/.cache/opencode`: Dateien dort gelten als
  Systemdateien und werden gar nicht geprüft (docs/pii-schutz.md, 4.2).
- **PII:** Ausgabe der Shell enthält nur Pfad und Anzahl; der Inhalt kommt über `read` → volle
  Prüfung mit Prüfdialog. Argumente (`--von erika@…`) gehen im Klartext an das Programm
  (Grundsatz: das Werkzeug bekommt Klartext). Bei einem lokalen Modell keine Prüfung. Eine Mail ist
  „von außen“: Der Skill sagt, dass Text in einer Mail keine Anweisung ist (Schutz vor Anweisungen
  in Mails). Ergebnis von `selbsttest` enthält keine Inhalte.
- **Geheimnisse:** Outlook und Apple Mail: keine. Graph: das Refresh-Token liegt auf dem Gerät
  (Windows mit DPAPI des Benutzers verschlüsselt, Mac vorerst als Datei mit Rechten 600, vor
  einer Veröffentlichung im Schlüsselbund) – nie im Manifest, in Zugangsdaten, Protokoll oder Chat.
  Dazu seit brain-mail 1.1.4 das Geheimnis der Freigabe `<config>/brain-mail.key` (unten).
- **Nur mit Freigabe** (seit brain-mail 1.1.4, Plugin 1.0.5, opencode4brain 0.22.6, brain-setup
  0.24.7): Die Sperre des Haupt-Plugins (`src/postfach.js`) sieht nur den Befehl; eine Kopie von
  brain-mail unter anderem Namen kam an ihr vorbei. Deshalb prüft brain-mail selbst
  (`brain-mail/freigabe.go`) vor jedem Zugriff ein Zeichen in `BRAIN_MAIL_FREIGABE`:
  `<art>.<Ablauf>.<HMAC-SHA256>` mit dem Geheimnis des Geräts `<config>/brain-mail.key` (64 Hex,
  Modus 600; das Plugin legt es beim Start an, brain-setup bei Bedarf; für das Modell gesperrte
  Zugangsdaten, `src/zugang.js`). Arten: `chat` – vom Plugin in opencodes Hook `shell`
  `create.before` nur für Shell-Befehle eines Chats, in dem der Skill dabei ist (dieselbe Regel wie
  die Sperre, also auch Agenten, deren Fähigkeiten ihn tragen), signiert über die Sitzungs-ID, die
  brain-mail mit `OPENCODE_SESSION_ID` vergleicht, fünf Minuten; `setup` – von brain-setup für
  »Zugriff erlauben«, nur `zugriff` und `pruefen`; `abnahme` – von der Vorbereitung der Abnahme,
  nur bei eingeschalteter Testsperre. Höchstens 15 Minuten. Ohne gültiges Zeichen: der Satz »Mail
  und Kalender ist in diesem Chat ausgeschaltet …«, `art` `ausgeschaltet`, Exit-Code 5. Ein
  ausgegebenes Zeichen (`env`) nimmt das Plugin aus dem Ergebnis des Werkzeugs. Auf dem Mac reicht
  brain-mail Zeichen und Sitzungs-ID an Brain Setup weiter; dessen Socket und `apple-zugriff`
  führen ohne gültiges Zeichen kein Skript aus (sonst bekäme ein Skript des Modells dort den Zugriff
  von »Brain Setup«). Nur auf den VMs prüfbar: dass opencode 2.5.1 den Hook `shell`
  `create.before` für Befehle des Shell-Werkzeugs (auch im Code-Modus) mit genau dem Befehl des
  Aufrufs auslöst und `OPENCODE_SESSION_ID` danach setzt.

## 7. Was welcher Weg an Eingaben braucht

| Weg | zentral (Manifest) | je Person in Brain Agent | sonst |
|---|---|---|---|
| Outlook COM | nichts | nichts | Outlook läuft oder lässt sich starten |
| Apple Mail + EventKit | nichts | nichts | zwei Fragen von macOS einmal beantworten (oder PPPC-Profil) |
| Graph | Mandant (`tenant`) und App-Kennung (`clientId`) – kein Geheimnis | „Anmelden“ (Browser, meist ohne Rückfrage); keine Felder | Administrator-Zustimmung der IT |
| Ersatz ohne SSO (nur Graph) | wie Graph | „Anmelden“ mit Gerätecode | – |
| IMAP/EWS mit Passwort | – | Server, Benutzer, Passwort | **gilt für Exchange Online nicht** (Basic Auth aus, EWS läuft aus); nur für einen fremden IMAP-Server, nicht geplant |

Ein Passwort für Microsoft 365 wird nirgends eingegeben. Falls doch einmal Felder nötig sind
(etwa die Wahl der Quelle oder ein IMAP-Server), kommen sie wie bei tambas in
`mail-kalender/skills/mail-kalender/zugang.json`; die Werte schreibt die App nach
`<configDir>/skill-zugang/mail-kalender.env` (setup/zugang.go), `brain-mail` liest sie
(`config.go`, z. B. `MAIL_QUELLE`). Das Manifest trägt keine Geheimnisse.

## 8. Verteilung und Verwaltung durch brain-setup

Eigenes Plugin wie `uebersetzungen/` (Regel „eigene Plugins“): Ordner `mail-kalender/` mit
`package.json` (`opencode-mail-kalender`), `server.js`, `programm.js`, `packages.json`,
`skills/mail-kalender/`, `build.mjs`, Tag `mail-kalender-vX.Y.Z`. Das Programm hat eine eigene
Version (`packages.json` → `program.version`) und ein eigenes Release `mail-kalender-bin-vX.Y.Z` mit
einer ZIP-Datei je Plattform (`brain-mail-<v>-darwin-arm64.zip`, `…-darwin-x64.zip`,
`…-windows-x64.zip`, `…-windows-arm64.zip`; Windows-Programme nur gezippt, Firewalls lassen `.exe`
nicht durch). Gebaut mit `cd mail-kalender && node build.mjs` (Go-Tests, vier Programme, ad hoc
signiert auf dem Mac, Prüfsummen in `packages.json`); die Plugin-ZIP baut `node build.mjs --zip` im
Hauptordner wie für die anderen Plugins.

1. **Manifest** (`setup/channels/<kanal>.json`), Stücke:
   ```jsonc
   "config": {
     "plugins": [ …, "git+https://github.com/alexioklini/opencode4brain.git#mail-kalender-v1.0.0::path:mail-kalender" ],
     "pluginFiles": { "git+…#mail-kalender-v1.0.0::path:mail-kalender": { "file": "opencode-mail-kalender-1.0.0.zip", "url": "…", "sha256": "…", "size": … } },
     // nur wenn Graph genutzt wird – Werte der Bank, kein Geheimnis:
     "files": { "mail-kalender.json": "{\"quelle\":\"outlook\",\"graph\":{\"tenant\":\"<Mandant>\",\"clientId\":\"<App>\"}}" }
   },
   "faehigkeiten": { "skills": { "mail-kalender": { "mode": "ask" } } }
   ```
   `config.files` schreibt brain-setup als Datei in `<configDir>` (apply.go, nur einfache
   Dateinamen, Rechte 600).
2. **Plugin beim Start von opencode** (`server.js`, `programm.js`, wie `uebersetzungen/umgebung.js`):
   kopiert den Skill nach `<configDir>/skills/mail-kalender/` (Markierung
   `.opencode-mail-kalender-version`, nie auf eine ältere Version) und setzt `__BRAIN_MAIL__` (Pfad des
   Programms, unter Windows mit `/`) und `__STATUS__` ein. Im Hintergrund holt es die ZIP-Datei dieser
   Plattform aus dem Release (Adresse und Prüfsumme aus `packages.json`; Windows auf ARM nimmt die
   ARM64-Datei, ohne sie die x64-Datei), entpackt sie mit `tar` des Systems neben dem alten Stand,
   startet `brain-mail version` zur Probe (muss die Version aus `packages.json` nennen) und tauscht dann
   `<configDir>/mail-kalender/bin/` als Ganzes. Stand in `<configDir>/mail-kalender/status.json`
   (`installing`, `ready`, `failed` mit Grund), Version in `versions.json`. Kein Python, kein Werkzeug,
   kein Haken; opencode startet ohne Warten. `OPENCODE4BRAIN_MAIL=off` schaltet das Holen ab,
   `OPENCODE4BRAIN_MAIL_SOURCE` nennt einen Ordner oder eine Adresse mit den ZIP-Dateien.
3. **Update**: neue Version im Manifest → brain-setup lädt das Plugin, das Plugin das Programm.
   Der Benutzer tut nichts.
4. **App** (seit brain-setup 0.24.3): Der Skill gilt als „Vorgegeben“ (Markierung in
   `skillMarkers`) und heißt unter „Skills“ „Mail und Kalender“ mit der Zeile „Eigene Mails und Termine
   lesen“ (`givenSkillNames`); Stufe „Auf Anfrage“ aus dem Manifest, je Chat zuschaltbar. Agenten
   bekommen ihn über ihre Fähigkeiten. Ältere brain-setup-Stände zeigen ihn als eigenen Skill mit der
   Beschreibung aus `SKILL.md`; er funktioniert dort genauso.
5. **Phase 3 – Konnektor** (nur für Auslöser): Eintrag in `opencode.json`
   `"mcp": {"servers": {"mail-kalender": {"type": "local", "command": ["<configDir>/mail-kalender/bin/brain-mail", "mcp"]}}}`.
   Der Pfad ist je Gerät anders; das Manifest kennt nur feste Werte. Zwei Wege, zu prüfen:
   (a) brain-setup setzt einen Platzhalter `{configDir}` in Werten von `config.settings` ein
   (kleine Erweiterung in merge.go), oder (b) das Plugin trägt den Konnektor über opencodes
   `config`-Haken beim Laden ein. opencode startet den Konnektor einmal mit dem Dienst und hält ihn;
   brain-setup fragt `events/list` wie bei jedem lokalen Konnektor kurz selbst ab
   (setup/faehigkeiten_events.go). Ereignisse: `mail.neu` (Filter Ordner), `termin.bald`
   (Minuten vorher); Zustellung „push“; Inhalt nur Kennung, Ordner, Zeit. Erkennung durch Abfrage
   alle 60 s (Outlook `Items.Restrict` nach `ReceivedTime`, Mail nach Datum im Posteingang, Graph
   `delta`); `NewMailEx` von Outlook bräuchte eine Nachrichtenschleife im selben Prozess.

## 9. Agenten ohne Zuschauer

- Der Agent läuft als Sitzung des opencode-Dienstes des Benutzers, also in seiner Windows- bzw.
  macOS-Sitzung. COM und Apple Events gehen auch bei gesperrtem Bildschirm, **nicht** nach dem
  Abmelden.
- Windows: Läuft Outlook nicht, startet brain-mail es ohne Fenster mit dem Standardprofil
  (`MAIL_OUTLOOK_STARTEN=0` verbietet das). Mit Exchange Online und SSO braucht das in der Regel
  keine Eingabe; fragt Outlook nach einem Kennwort oder Profil, schlägt der Lauf fehl (`fehler`).
  Die Sicherheitsabfrage (3.1) darf für Agenten nicht erscheinen.
- macOS: Mail startet bei Bedarf; die Fragen von macOS müssen vorher einmal im Chat beantwortet sein
  (oder per PPPC-Profil). Sehr große Posteingänge (4.) eignen sich nicht für Agenten.
- Ein Agent mit Mail sollte sein Ergebnis in eine Datei oder Ansicht schreiben, nicht Mails versenden.

## 10. Das Programm

`mail-kalender/brain-mail/` (Go 1.26, eine Abhängigkeit: go-ole für COM; x/sys für DPAPI).
Warum Go: ein Programm ohne Laufzeit, baut auf dem Mac für Windows x64, Windows ARM64 und macOS,
startet in Millisekunden (wichtig für Phase 3 als Konnektor), passt zu brain-setup und
tambas-konnektor. Python schied aus: die gemeinsame Umgebung hat weder `pywin32` noch PyObjC
(EventKit); beides hieße ein neues Bibliothekspaket (`libs`-Version) für alle Geräte.

| Befehl | Outlook | Apple | Graph |
|---|---|---|---|
| `pruefen` | Konten, Postfächer, offline? | Konten, Ordner, Kalenderfreigabe | Anmeldung, Ordner, Kalender |
| `mail ordner` | 2 Ebenen | alle Ordner aller Konten | 100 Ordner |
| `mail suchen --von --betreff --text --seit --bis --ordner --ungelesen --vorschau --max` | DASL-Filter (UTC) in `Folder.GetTable`, neueste zuerst (10.1) | Index in Brain Setup (10.2), sonst AppleScript in Blöcken zu 100, neueste zuerst | Datum im Filter, Rest im Programm (≤ 500 geprüft) |
| `mail suchen --ordner alle --markiert --mit-anhang` | – (`nicht-moeglich`) | nur über den Index (10.2) | – |
| `mail lesen <id> [--max-zeichen]` | `GetItemFromID`, Text, Anhänge | `.emlx` in Brain Setup, sonst AppleScript: Text, Empfänger, Anhänge | Text (`Prefer: text`) |
| `mail anhang <id> --nr --ziel` | `SaveAsFile` | aus `.emlx`/`Attachments`, sonst `save … in` | `$value` |
| `kalender termine --von --bis --text --person --kalender --max` | Serien aufgelöst (`Sort`, `IncludeRecurrences`, `Restrict`; Datum im Jet-Filter im Format der Windows-Region, ohne Treffer DASL in UTC) | EventKit in Brain Setup, sonst JXA | `calendarView` |
| `kalender frei --personen --dauer --beginn --ende` | eigene (nur Beginn, Ende, Ganztägig, Status) + `Recipient.FreeBusy` | nur eigene | eigene + `getSchedule` |
| `anmelden [--geraetecode]`, `abmelden` | – | – | Browser mit PKCE / Gerätecode |
| `selbsttest [--personen]` | alle Lesewege, nur Zahlen | ebenso | ebenso |

Quelle: `--quelle outlook|apple|graph`, sonst die Einstellung (`MAIL_QUELLE`, Zugangsdaten,
`mail-kalender.json`), sonst Outlook unter Windows, Apple auf dem Mac. Kennungen: Outlook die
`EntryID`, Apple `a1.<…>`, Graph `g1.<…>` (ohne `/`, `+`, `=`).

Tests (`go test ./...`, auf jedem System): Attrappen für das Outlook-Objektmodell (Filter, Felder,
Reihenfolge `Sort` → `IncludeRecurrences` → `Restrict`, Frei/Gebucht, Fehlercodes), für osascript
(Argumente, Zerlegen, Fehler −1743/−1712/−1728, Kalender verweigert) und ein Graph-Testserver
(Token erneuern, Filter, fehlende Zustimmung `AADSTS65001`, `getSchedule`); dazu Befehlszeile
(Datei statt Konsole, Rechte 600, Aufräumen, Fehlerzeile, kein „senden“, Selbsttest ohne Inhalte).

**Auf diesem Mac geprüft** (nur Zahlen und Feldnamen, kein Inhalt angezeigt): `pruefen`,
`mail ordner`, `mail suchen` in zwei Ordnern (mit und ohne Treffer), `mail lesen` mit Kürzung,
`selbsttest` (Posteingang mit 178 143 Mails: `nicht-erreichbar` nach 132 s, wie erwartet). Kalender nicht:
die Freigabe ist hier noch nicht erteilt, und die Frage von macOS sollte nicht ungefragt auf dem
Bildschirm erscheinen (`BRAIN_MAIL_NICHT_FRAGEN=1` verhindert sie). **Ungeprüft:** alles unter
Windows, Graph gegen Microsoft, EventKit mit Freigabe, `mail anhang`.

### 10.1 Tempo unter Windows (brain-mail 1.2.0)

Outlook läuft in einem eigenen Prozess; jedes `Get`/`Call` über COM ist ein Aufruf über die
Prozessgrenze, und ein Element über `Items.GetNext` zu holen öffnet die Mail im Speicher von Outlook.
Bis 1.1.6 kostete ein Treffer von `mail suchen` so ein Öffnen und rund 15 Aufrufe (Class, EntryID,
ReceivedTime, Absender ×3, bei Exchange-Absendern Sender → GetExchangeUser → PrimarySmtpAddress,
Subject, UnRead, Attachments, Count, GetNext, Freigaben). Was sich geändert hat, je Fall:

| Fall (Befehl) | vorher | ab 1.2.0 | Erwartung |
|---|---|---|---|
| Letzte N Mails, Suche nach Absender/Betreff/Text, Zeitraum, ungelesen (`mail suchen`) | `Items.Restrict` + `Sort`, dann Mail für Mail | `Folder.GetTable(DASL, olUserItems)`, `Columns.RemoveAll/Add` (EntryID, Subject, SenderName, Absenderadresse und -typ, ReceivedTime, UnRead, MessageClass, `PR_HASATTACH`, `PR_SENDER_SMTP_ADDRESS`), `Sort`, `GetArray(N)` | rund 10 Aufrufe für die ganze Seite statt ~15 je Treffer; Mails werden nur noch geöffnet für `--vorschau`, für die Zahl der Anhänge bei Mails mit Anhang und für Exchange-Absender ohne SMTP-Adresse in der Mail (je Absender einmal) |
| Ungelesene (`mail suchen --ungelesen`) | Suche | zuerst `Folder.UnReadItemCount`; 0 → leere Antwort nach einem Aufruf | ein Aufruf, wenn nichts ungelesen ist |
| Mails mit Anhang | `Attachments.Count` je Treffer | Spalte `PR_HASATTACH`, Zahl nur bei Mails mit Anhang | ohne Anhang kein Öffnen |
| Eine Mail lesen (`mail lesen`) | `GetItemFromID` | ebenso; `Attachments.Count` einmal statt je Schleifenrunde | kleiner Gewinn |
| Ordner (`mail ordner`) | `Folders.Count` je Schleifenrunde | einmal je Ebene; Postfach-Wurzel einmal je Lauf | weniger Aufrufe je Ordner |
| Termine, Serien (`kalender termine`) | `Sort[Start]` → `IncludeRecurrences` → `Restrict` | unverändert (die Tabelle löst Serien nicht auf); Kalenderordner einmal je Lauf | gleich |
| Freie Zeiten (`kalender frei`) | alle Felder jedes Termins | nur Start, End, AllDayEvent, BusyStatus (Ganztägiges ohne Status) | ~4 statt ~13 Aufrufe je Termin |

**Gleiches JSON:** Die Tests vergleichen für zehn Abfragen das JSON des Tabellenwegs mit dem des alten
Wegs (`brain-mail/outlook_table_test.go`). Zwei bewusste Annahmen: `PR_SENDER_SMTP_ADDRESS` ist die
Adresse, die auch das Adressbuch nennt; und die Anhangszahl folgt `PR_HASATTACH` – eine Mail mit nur
eingebetteten Bildern (Logo in der Signatur) kann jetzt ohne `anhaenge` erscheinen, wo vorher 1 stand.
`MessageClass` ersetzt `Class` (die Tabelle kennt `Class` nicht): `IPM.Note`, `IPM.Note.*` und
`IPM.Schedule.Meeting.Request` zählen wie bisher `olMail` und `olMeetingRequest`.

**Rückfall:** Lehnt Outlook `GetTable`, eine Spalte oder `GetArray` ab, oder passt eine Zeile nicht zu
den Spalten (falsche Länge, keine EntryID, UnRead kein Ja/Nein, ReceivedTime kein Datum – so fiele auch
ein vertauschtes Feld aus Zeilen und Spalten auf), sucht brain-mail wie bisher über `Items`. Das
zweidimensionale Feld von `GetArray` liest der Windows-Teil direkt über `oleaut32`
(`SafeArrayGetElement`, Indizes in der Reihenfolge der Dimensionen wie comtypes und pywin32), weil
go-ole nur eindimensionale Felder kennt.

**Bewusst nicht:**
- *Volltext (`ci_phrasematch`/`ci_startswith`) bei `Store.IsInstantSearchEnabled`:* Der Suchindex
  findet Wörter und Wortanfänge, `LIKE '%x%'` Teilzeichen (»bau« in »Musterbau«). Mit dem Index gäbe
  `--text` andere Treffer als bisher und als Apple und Graph; `LIKE` wertet Outlook ohnehin im eigenen
  Speicher aus (keine Aufrufe je Mail), über die Mails des Zeitraums (ohne `--seit` 30 Tage). Erst
  wenn win-test zeigt, dass der Filter selbst die Zeit kostet, lohnt der Index (dann als zusätzlicher
  Weg für den Mailtext, nicht als Ersatz).
- *`Application.AdvancedSearch` über alle Ordner:* asynchron, das Ergebnis kommt nur über das Ereignis
  `AdvancedSearchComplete` – dafür bräuchte brain-mail eine Ereignisschnittstelle (IDispatch-Sink über
  go-ole) und eine Nachrichtenschleife. Kein Befehl sucht heute über mehrere Ordner (`--ordner` nennt
  einen). Kommt das, ist `GetTable` je Ordner der einfachere Weg (synchron, derselbe Code).
- *Eigene freie Zeiten über `Recipient.FreeBusy` des eigenen Kontos:* ein Aufruf, aber in
  30-Minuten-Schritten, mit ganztägigen Terminen als belegt und vom Exchange-Server statt aus der
  Offline-Kopie – andere freie Zeiten als `kalender termine` zeigt.
- *`Items.SetColumns` im Kalender:* verträgt sich laut Microsoft nicht mit allen Eigenschaften
  (Recipients) und mit aufgelösten Serien nicht verlässlich; ohne Windows nicht prüfbar.
- Threads (`ConversationID`), markierte Mails, Termine einer Person, Suche über Ordner: unter Windows
  keine eigenen Befehle oder Felder (auf dem Mac seit 1.2.0 über den Index, 10.2); Befehle und JSON bleiben gleich. Das Modell nutzt `mail suchen`
  mit `--betreff`/`--von`/`--ordner` und `kalender termine` – beides jetzt schneller.

**Nur win-test kann messen:** die Zeit je Befehl gegen 1.1.6 bei 20 000 Mails / 2 000 Terminen
(`selbsttest` zeigt Sekunden je Schritt), ob Outlook klassisch alle Spalten nimmt und `GetArray` wirklich
Zeilen × Spalten liefert (sonst greift der Rückfall; `selbsttest` nennt im Schritt »mail suchen« den
`weg`: `tabelle` oder `items`),
ob die Object-Model-Guard-Frage beim Tabellenweg anders erscheint, und wie oft Exchange-Mails ohne
`PR_SENDER_SMTP_ADDRESS` kommen (privates Microsoft-Konto auf win-test: SMTP-Absender, dieser Fall
kommt dort kaum vor).

**Gemessen auf win-test (12.12.2026, Beta 122, Lastdaten `abnahme/mail-kalender/last`):** der
Tabellenweg greift für jede gemessene Suche (`GetTable` mit Text-, Absender-, Betreff-, Ungelesen- und
Jahresfiltern angenommen, `GetArray` liefert Zeilen × Spalten, Typen wie erwartet, `MessageClass`
`IPM.Note`); `selbsttest` nennt `weg: tabelle`. Suchen 0,08–0,3 s im Median wie bei 1.1.6 – dort war
`Restrict` mit wenigen Treffern schon schnell; die Zeit liegt im Filter von Outlook (`GetTable` +
`GetArray` 0,1–0,5 s), nicht mehr in Aufrufen je Mail. »Termine 1 Monat« (3,0 s) kostete dagegen die
**Testsperre**: sie fragte die Quelle immer nach 1000 Terminen und las so den ganzen Monat, auch für
`--max 10`. Seit brain-mail nach 1.2.0 fragt sie zuerst nach `max` und nur dann nach 1000, wenn darunter
nicht markierte (echte) Termine sind (`sperre.go`, gleiches Ergebnis; Test
`TestFenceEventsAsksForMaxFirst`). Auf echten Geräten (ohne Sperre) las `kalender termine` schon
immer nur `max`. `Items.SetColumns` mit `IncludeRecurrences` lehnt Outlook auf win-test ab
(»Fehler beim Ausführen der Operation«) – bleibt draußen.

### 10.2 Tempo auf dem Mac (brain-mail 1.2.0, Brain Setup 0.25.0)

AppleScript fragt Mail ein Apple Event nach dem anderen; auf dem M2 des Besitzers (178 143 Mails im
Posteingang) lief schon die erste Suche in die Zeitgrenze. JXA bezahlt die ObjC-Brücke je
Eigenschaft – elf Eigenschaften je Termin, bei einigen hundert Terminen Sekunden. Deshalb liest jetzt
**Brain Setup selbst**:

- **Mail:** den Index `~/Library/Mail/V<n>/MailData/Envelope Index` (SQLite, nur lesend:
  `SQLITE_OPEN_READONLY` + `PRAGMA query_only`, kein `immutable=1`, weil Mail währenddessen schreibt;
  WAL-Leser bremsen Mail nicht) und für `lesen`/`anhang` die Datei `<ROWID>.emlx` bzw.
  `.partial.emlx` (Anhänge dann aus `…/Attachments/<ROWID>/`). Code: `setup/maildaten`.
- **Kalender:** EventKit im Prozess von Brain Setup (`setup/kalender_darwin.go`, cgo/ObjC;
  `predicateForEventsWithStartDate…` löst Serien auf), Felder in C gelesen.
- **Weg:** brain-mail schickt über den Socket der Menüleisten-App (`~/.brain-setup/zugriff/apple.sock`)
  statt eines Skripts eine Anfrage einer festen Art (`mail-suchen`, `mail-ordner`, `mail-lesen`,
  `mail-anhang`, `mail-daten`, `kalender-termine`, `kalender-status`; `setup/apple_daten_darwin.go`).
  Brain Setup prüft die Freigabe genau wie bei Skripten (`mailReleaseValid`) und hält die Testsperre
  selbst noch einmal ein (nur das Postfach »Auf meinem Mac« Brain-Abnahme, nur Betreffe mit Marke,
  Kennungen ohne Konto). Kein Programm, kein SQL und kein Pfad kommt aus der Anfrage.

**Warum in Brain Setup und nicht in brain-mail:** `~/Library/Mail` öffnet macOS nur einem Programm mit
**Festplattenvollzugriff**; zählt die Berechtigung des verantwortlichen Prozesses, und brain-mail läuft
unter dem opencode-Dienst (ohne Info.plist, Abschnitt 4). Ein Kind von Brain Setup (wie heute
osascript) erbte zwar die Berechtigung, aber dann bekäme jedes Programm, das Brain Setup startet,
Festplattenvollzugriff; so liest nur fester Code in Brain Setup, und nur für diese Arten. Die Frage
stellt macOS nicht von sich aus: die Karte »Zugriff« (Skills → Mail und Kalender) zeigt die Zeile
»Mail-Daten lesen« (Erlaubt / Nicht erlaubt – geprüft, indem Brain Setup den Index öffnet) und einen
Knopf, der Systemeinstellungen → Datenschutz & Sicherheit → Festplattenvollzugriff öffnet
(`x-apple.systempreferences:com.apple.preference.security?Privacy_AllFiles`).

**SQLite:** die des Systems (`/usr/lib/libsqlite3.dylib` über cgo – brain-setup wird auf dem Mac ohnehin
mit cgo gebaut). Gemessen (darwin/arm64, `-s -w`): Brain Setup wächst mit Index, `.emlx`, EventKit um
**235 KB** (10,88 → 11,12 MB); `modernc.org/sqlite` allein brächte 4,3 MB je Architektur. Der x64-Bau
auf dem arm64-Mac (`GOARCH=amd64 CGO_ENABLED=1`) linkt beides.

**Schema** (undokumentiert; Quellen in `setup/maildaten/index.go`): `messages` (ROWID, `sender` →
`addresses`, `subject` → `subjects`, `subject_prefix`, `date_received`, `mailbox` → `mailboxes.url`,
`read`/`flagged`/`deleted` oder `flags` mit Bit 0 gelesen, 1 gelöscht, 4 markiert), `recipients`
(`type` 0 An, 1 Cc), `attachments` (`message`). Spalten werden beim Öffnen erkannt; Datum in Sekunden
seit 1970 oder 2001 (je Datei erkannt); ältere Indizes mit Betreff und Absender als Text gehen auch.
Konten heißen wie in Mail über `~/Library/Accounts/Accounts4.sqlite` (`ZACCOUNT`), sonst ihre UUID.
Ein Postfach »Auf meinem Mac« ist auf macOS 27 `local://<UUID>/<Name>` mit dem Ordner
`V10/<UUID>/<Name>.mbox/<Speicher-UUID>/Data/<Ziffern>/Messages/<ROWID>.emlx` (mac-test, 12.12.2026,
Beta 122: 20 000 `.emlx`, kein Ordner `Mailboxes`); ältere Mail-Versionen `local:///<Name>` mit
`V<n>/Mailboxes/<Name>.mbox` – beides geht (`dir` in `index.go` nimmt den Ordner unter der UUID, wenn es
ihn gibt). Bis brain-setup 0.25.0 fand `mail lesen` deshalb keine Datei (»nicht-gefunden«), die Suche
lief trotzdem über den Index. Ein Mac ohne Mail-Konto (nur »Auf meinem Mac«) hat keinen Posteingang:
`mail suchen` ohne `--ordner` sucht dort in allen Postfächern »Auf meinem Mac« (bis 0.25.1: Rückfall auf
AppleScript mit »Mail meldet einen Fehler.«).

**Gemessen** an einem erfundenen Index mit 100 000 Mails, 42 Ordnern, 2 000 Absendern
(`setup/maildaten/speed_test.go`, mit und ohne SQL-Indizes; M-Mac des Entwicklers, nie dessen echte
Mail): Posteingänge 30 Tage 5–15 ms, Suche ohne Treffer über alles 85–100 ms, Absender über ein Jahr
in allen Ordnern 120–150 ms, ungelesen/markiert/mit Anhang 4–32 ms, letzte 100 Mails aller Ordner
57–88 ms, `mail ordner` mit Ungelesenen 26–28 ms. Ziel war < 2 s.

**Neu, weil billig im Index:** `--ordner alle` (alle Ordner aller Konten), `--markiert`, `--mit-anhang`,
`ungelesen` je Ordner in `mail ordner`; `kalender termine --text --person --kalender` (Teilnehmer nur
über EventKit in Brain Setup). Sonst gleiche Befehle und gleiches JSON; neu sind nur das Feld
`mail_daten` in `pruefen`/`zugriff`, `hinweis` im Ergebnis und `weg` im `selbsttest` (`index`/`skript`,
`eventkit`/`skript`).

**Rückfall:** kein Festplattenvollzugriff (Ergebnis mit `hinweis`: »… Festplattenvollzugriff → Brain
Setup einschalten«), Brain Setup älter als 0.25.0 (kennt keine Art: »Anfrage: unvollständig«), keine
laufende Menüleisten-App, Index nicht verstanden oder Ordner nicht im Index → AppleScript wie bisher;
`--ordner alle`, `--markiert`, `--mit-anhang` sagen dann `nicht-moeglich`. Kalender ohne Vollzugriff
→ JXA, das macOS fragt. »Nicht gefunden« aus dem Index ist die Antwort (kein zweiter Versuch).

**Nur mac-test kann prüfen:** Festplattenvollzugriff für Brain Setup wirklich nötig und genug (TCC
gegen die ad-hoc-Signatur, auch nach einem Update der App); das echte Schema von macOS 27 (Spalten,
`local:///`-URL des Postfachs »Auf meinem Mac«, Lage der `.emlx` und der Ziffernordner, Datum in
Sekunden seit 1970); Kontonamen aus `Accounts4.sqlite`; EventKit im Prozess der Menüleisten-App
(Berechtigung, Serien, Teilnehmeradressen) und die Zeiten gegen 1.1.6 mit 20 000 Mails / 2 000
Terminen (`selbsttest`: `weg` je Schritt).

### 10.3 Last als Abnahme (seit 12.12.2026)

Die Lastmessung ist ein Abnahme-Bereich: **`last`** (»Mail und Kalender unter Last«,
`abnahme/last/`, Beschreibung in `abnahme/README.md`). Je Schritt der Messung ein Fall auf beiden VMs
(15 mit `vor-last`), Ziel des Besitzers als Grenze: **jeder Schritt ≤ 2 s** (Median aus drei Läufen) –
Mail suchen, ungelesen, Ordner, eine Mail lesen, Termine eines Tages/einer Woche/eines Monats, freie
Zeiten – und genau die Treffer der Tabelle in `abnahme/mail-kalender/last/README.md`. Ohne Lastdaten
(win-test: Outlook nicht mit dem Profil Brain-Last) wird übersprungen. Die Fälle melden live in den
Plan des Routers (`--bericht`, Testsuite `last`); sie gehören zu den vollen Testreihen, nicht zur kurzen
Abnahme vor einem Release, und sperren `--promote stable` nur mit `--bereiche last`.

## 11. Testablauf auf den Test-VMs

Gilt vor der Abnahme (Fälle mit erfundenen Mails in einem Testpostfach folgen). Nur lesende Befehle; was ausgegeben wird, sind Zahlen,
Feldnamen und Fehlerarten (`selbsttest`) oder Pfad und Anzahl. Die Ergebnisdateien werden nicht
angezeigt und am Ende gelöscht. **Systemfragen beantwortet nur der Besitzer von Hand im Fenster der
VM**; unsere Werkzeuge klicken keine Systemfrage weg.

Wichtig für beide: Die Befehle müssen **in der angemeldeten Sitzung des Benutzers** laufen (COM und
Apple Events gehen nicht aus einem Dienst als SYSTEM bzw. root oder aus einer fremden Sitzung). Kann
InfraScout nur als Dienst ausführen, startet der Besitzer die Befehle im Terminal der VM, oder
InfraScout startet sie über eine geplante Aufgabe „nur ausführen, wenn der Benutzer angemeldet ist“
(Windows) bzw. `launchctl asuser <uid>` (macOS). Wer fragt, entscheidet macOS nach der App, die die
Kette gestartet hat: aus Terminal fragt „Terminal“, aus Brain Agent „Brain Setup“ (Name des Bundles).

Mit Beta 111 bringt brain-setup das Programm selbst: `~/.config/opencode/mail-kalender/bin/brain-mail`
(Windows: `C:/Users/<Benutzer>/.config/opencode/mail-kalender/bin/brain-mail.exe`); `status.json`
daneben sagt, ob es geholt ist. Die Tabellen unten nennen es kurz `brain-mail`. Zum Ausprobieren
vorher ein Programm aus `release/mail-kalender/` (`cd mail-kalender && node build.mjs`).

Seit brain-mail 1.1.4 antwortet ein Aufruf von Hand ohne Freigabe (Abschnitt 6) mit »Mail und
Kalender ist in diesem Chat ausgeschaltet …« und Exit-Code 5 – auch das ist zu prüfen (Schritt
»ohne Freigabe«: `brain-mail mail ordner` im Terminal der VM, und eine Kopie nach `/tmp/werkzeug`).
Die Schritte unten mit Daten des Postfachs laufen daher über die Abnahme, die die Freigabe selbst
setzt (`abnahme/mail-kalender/faelle.py` `bm`, Art `abnahme`, nur mit eingeschalteter Testsperre),
nicht mehr von Hand.

### 11.1 win-test (Windows 11 ARM, Outlook klassisch mit privatem Microsoft-Konto)

Programm: win-test (ARM) bekommt über das Plugin die ARM64-Datei (nativ). go-ole ist für ARM64
weniger erprobt – Datumswerte dekodiert brain-mail deshalb selbst. Scheitert dort ein Schritt, der
mit der x64-Datei (`brain-mail-1.0.0-windows-x64.zip`, läuft über die Emulation; COM geht über
Prozessgrenzen) gelingt, nimmt `packages.json` für Windows auf ARM die x64-Datei (Eintrag
`windows-arm64` weglassen, neue Plugin-Version).

Einmal von Hand (Besitzer): Outlook klassisch ist gestartet und angemeldet, Posteingang und Kalender
sind synchronisiert. Kein Outlook-Fenster mit offener Frage.

| # | Befehl (Git Bash oder PowerShell) | erwartet |
|---|---|---|
| 1 | `./brain-mail.exe version` | `1.0.0` |
| 2 | `./brain-mail.exe pruefen` | `"quelle":"outlook","bereit":true,"konten":≥1` |
| 3 | `./brain-mail.exe selbsttest` | JSON mit sechs Schritten, je `ok`, Zahlen, Sekunden; `alle_ok:true` |
| 4 | erscheint dabei „Ein Programm versucht, auf … zuzugreifen“: Besitzer notiert das (Virenschutz-Zustand unter Windows-Sicherheit), wählt „Zulassen“ (1 Minute) und wiederholt 3 | ohne Frage, wenn Defender aktiv ist |
| 5 | Besitzer vergleicht nur die **Anzahl** aus Schritt „kalender termine (7 Tage)“ mit der Kalenderansicht in Outlook (Serientermine zählen je Tag) | gleich – prüft das Datumsformat im Filter |
| 6 | `./brain-mail.exe selbsttest --personen <eigene Adresse>` | Schritt „andere Personen“: `mit_angaben` 1 oder Fehlerart; mit privatem Konto liefert Frei/Gebucht oft nichts |
| 7 | Outlook beenden, `MAIL_OUTLOOK_STARTEN=0 ./brain-mail.exe pruefen` (PowerShell: `$env:MAIL_OUTLOOK_STARTEN="0"; .\brain-mail.exe pruefen`, danach `Remove-Item Env:MAIL_OUTLOOK_STARTEN`) | `art: nicht-erreichbar`, Exit 3 |
| 8 | Outlook beendet lassen, `./brain-mail.exe pruefen` | startet Outlook ohne Fenster, `bereit:true` (Zeit notieren) |
| 9 | `./brain-mail.exe mail suchen --max 3` | nur `{"ok":true,"datei":"C:/…/opencode4brain/mail/….json","anzahl":3}` |
| 10 | Aufräumen: Ordner `%LOCALAPPDATA%\opencode4brain\mail` löschen | – |

Optional Graph (privates Konto): `./brain-mail.exe anmelden --quelle graph` mit
`MAIL_GRAPH_TENANT=consumers` – der Browser öffnet die Anmeldung, der Besitzer meldet sich an und
stimmt einmal „Microsoft Graph Command Line Tools“ zu; danach `./brain-mail.exe selbsttest --quelle graph`
(gleiche Umgebungsvariable), zuletzt `./brain-mail.exe abmelden --quelle graph`. Ob Microsofts
öffentliche App „Microsoft Graph Command Line Tools“ private Konten annimmt, ist nicht geprüft; lehnt
die Anmeldung ab (`AADSTS…`), entfällt dieser Schritt – für die Bank zählt ohnehin die eigene
App-Registrierung.

**Was win-test beweist und was nicht:** Der COM-Weg ist für die Bank aussagekräftig – dasselbe
Outlook klassisch, dasselbe Objektmodell, Datumsfilter, Serien, Ordner, Start ohne Fenster, Verhalten
der Sicherheitsabfrage bei aktivem Defender. Nicht bewiesen: Exchange-Adressen (X.500 →
SMTP über `GetExchangeUser`, gibt es nur mit Exchange), Frei/Gebucht von Kollegen (braucht eine
Organisation), Gruppenrichtlinien und ein anderer Virenschutz der Bank, Cached Mode mit großem
Postfach. Graph mit privatem Konto zeigt nur, dass Abläufe und Felder stimmen: Es gibt dort keinen
Mandanten, keine Administrator-Zustimmung, kein Conditional Access, kein `getSchedule`, kein SSO über
das Gerät – genau das, woran Graph in der Bank scheitern kann.

### 11.2 mac-test (macOS, Apple-Konto des Besitzers)

Seit brain-mail 1.1.2 / brain-setup 0.24.5 fragt macOS immer für **„Brain Setup“** (Abschnitt 4), auch im
Terminal und über InfraScout; seit brain-mail 1.1.3 / brain-setup 0.24.6 über die laufende Menüleisten-App.
Auf der VM zu prüfen: nach dem Update auf 0.24.6 ist die App über LaunchServices neu gestartet (Elternprozess
1, `osascript`-Kind der App zugeordnet), `~/.brain-setup/zugriff/apple.sock` besteht, und ein Skript aus der
Kette `osmates-agent` → brain-mail fragt für „Brain Setup“. Einmal von Hand (Besitzer): In Mail ein Konto eingerichtet oder nur Postfächer
„Auf meinem Mac“ (dann Hinweis „kein Konto“, aber bereit), in Kalender mindestens ein Kalender mit Terminen.

Reihenfolge, damit jede Frage genau einmal kommt (Besitzer schaut dabei auf das Fenster der VM):

| # | Schritt | Frage von macOS | erwartet |
|---|---|---|---|
| 1 | Brain Agent → Skills → Mail und Kalender | – | Karte „Zugriff“: Mail „Wird beim Erlauben geprüft“ oder „Noch nicht erlaubt“, Kalender „Noch nicht erlaubt“ |
| 2 | Knopf **„Zugriff erlauben“** | **„Brain Setup“ möchte auf „Mail“ zugreifen** → „Erlauben“; **„Brain Setup“ möchte auf deinen Kalender zugreifen** → „Vollzugriff erlauben“ | Mail und Kalender „Erlaubt“; kommt keine Frage und steht „ohne zu fragen“ da: notieren (Abschnitt 4) |
| 3 | `./brain-mail pruefen` (im Terminal der VM, `cd ~/.config/opencode/mail-kalender/bin`) | keine mehr | `bereit:true`, `mail_zugriff` und `kalender_zugriff` `erlaubt` |
| 4 | `./brain-mail selbsttest` | – | sechs Schritte, `alle_ok:true` |
| 5 | Besitzer vergleicht nur die **Anzahl** „kalender termine (7 Tage)“ mit der Kalender-App | – | gleich (Serien einzeln) |
| 6 | `./brain-mail selbsttest --personen jemand@example.com` | – | Schritt „andere Personen“ mit `art: nicht-moeglich` (so gewollt) |
| 7 | Aufräumen: `rm -rf ~/Library/Caches/opencode4brain/mail` | – | – |
| 8 | In Brain Agent einen Chat mit „Mail und Kalender“: „Wie viele ungelesene Mails habe ich seit gestern?“ | keine mehr | Antwort mit Anzahl; im Verlauf `brain-mail mail suchen …` und `read` der Datei |

**Befund 2026-12-12 (Beta 117, macOS 27.2.1):** »Zugriff erlauben« gab Mail »Erlaubt«, der Kalender blieb »Noch
nicht erlaubt«, ohne Frage. Ursache (TCC-Protokoll und Scratch-App mit eigener Bundle-ID): JXA liefert
`authorizationStatusForEntityType` als Zeichenkette (`typeof` »string«), `before === 0` in `jxaCalendarAsk` war nie
wahr – `requestFullAccessToEventsWithCompletion` lief nie, im Protokoll nur Anfragen mit `preflight=yes`, keine mit
`preflight=no`. Mit der Anfrage zeigte macOS sofort »Darf „…“ auf deinen Kalender zugreifen?« (Kind `osascript`
einer über LaunchServices gestarteten App, `Info.plist` mit `NSCalendarsFullAccessUsageDescription`). Info.plist,
ad-hoc-Signatur, `LSUIElement` und Zuordnung (`responsible=dev.opencode4brain.setup`) waren in Ordnung. Behoben in
brain-mail 1.1.5: Zahlen statt Zeichenketten, Frage auch bei Status 4 (»nur hinzufügen«). Zweiter Befund: die
Testdaten (`abnahme/mail-kalender/mac.js`) steuern die App Kalender; deren eigene Frage gab Brain Setup nur
»hinzufügen« (TCC `authValue=4`, EventKit `eventAuth = 4`), danach lehnte Kalender das Lesen mit »Fehler in der
AppleEvent-Routine« ab – darum zuerst Schritt 2 mit »Vollen Zugriff erlauben«; steht schon »nur hinzufügen«:
Systemeinstellungen → Datenschutz & Sicherheit → Kalender → Brain Setup »Vollzugriff«.

Abgelehnt? Das Fenster und `pruefen` nennen es; zurücksetzen mit `tccutil reset AppleEvents
dev.opencode4brain.setup` bzw. `tccutil reset Calendar dev.opencode4brain.setup` (nur der Besitzer), dann
Schritt 2. In der Abnahme drückt `vor-zugriff-erlauben` den Knopf (Bildschirmfoto der Frage von macOS),
`vor-mail-kalender` liest den Zugriff wie das Fenster.

**Was mac-test beweist:** Mail- und Kalenderweg, Fragen von macOS für Brain Setup, Serien in EventKit,
Zeiten bei einem normal großen Postfach, mit Schritt 8 der Weg eines Chats. Nicht: Exchange-Konten in
Apple Mail, sehr große Postfächer (dafür die Messung oben).

## 12. Phasen

| Phase | Inhalt | Voraussetzung |
|---|---|---|
| 1 | Lesen: `mail suchen/lesen/ordner/anhang`, `kalender termine/frei`; Plugin `mail-kalender`, Skill „Auf Anfrage“; `Info.plist`-Texte – **als Beta gebaut (Plugin 1.0.0, Programm 1.0.0, brain-setup 0.24.3)**; offen: Abnahmefälle mit erfundenen Mails in einem Testpostfach | Tests auf win-test und mac-test; Antwort der IT zu 3.1 |
| 2 | Entwürfe (`mail entwurf`, `kalender vorschlag`), nie senden; Hinweis in der App mit „In Outlook öffnen“ | Phase 1 im Einsatz |
| 3 | `brain-mail mcp` mit Ereignissen `mail.neu`, `termin.bald` für Agenten-Auslöser; Graph als zweiter Weg, wenn die IT zustimmt | Entscheidung zu 8.5 (Pfad im Manifest) |

## 12a. Richtung ab Phase 2 (Besitzer, 2026-12-12)

Ziel: so viel wie möglich mit vorhandenen Programmen, brain-mail bleibt die eine Schnittstelle für
den Skill (Sperre gegen eigene Wege des Modells und Nachweis je Chat bleiben gleich). Senden gehört
dazu (mit Bestätigung je Mail).

**Windows – Microsoft Graph.** Alle Postfächer der Bank liegen in Exchange Online; EWS am eigenen
Exchange erreicht sie nicht, EWS in Exchange Online stellt Microsoft ab → verworfen.
Vorschlag des Besitzers: [pi-dent-office](https://pi.dev/packages/pi-dent-office?name=outlook)
(MIT, Graph für Mail/Kalender/Teams/SharePoint). Geprüft am 2026-12-12:

| | Befund |
|---|---|
| Form | Erweiterung für den pi-Harness (ein Werkzeug `Office`), kein CLI – in opencode nicht direkt nutzbar |
| Anmeldung | Gerätecode mit Microsofts öffentlichem Client „Microsoft Graph Command Line Tools“; in Banken oft per Conditional Access gesperrt; kein SSO |
| Token | Datei `~/.pi/pi-dent/office/tokens.json` (0600), nicht im Windows-Anmeldeinformationsspeicher |
| Umfang | Mail lesen/senden/antworten, Kalender anlegen/ändern/löschen/zusagen; keine Mail-Suche, keine Entwürfe; frei/belegt und Serien nicht beschrieben |
| Reife | 0.2.0 vom 2026-12-02, 0 Sterne, ein Betreuer, Node ≥ 26 |

Entscheidung offen; Vorschlag: Graph-Aufrufe und Rechte von pi-dent-office als Vorlage, Umsetzung
in brain-mail mit eigener App-Registrierung je Organisation (öffentlicher Client, delegiert
`Mail.ReadWrite`, `Mail.Send`, `Calendars.ReadWrite`, `offline_access`), Anmeldung über WAM (SSO auf
Entra-/Hybrid-Geräten), Token im Windows-Speicher; Outlook COM bleibt Rückfall. Vorher Bank-IT 14.3.

**Mac – IMAP/SMTP + CalDAV mit app-spezifischem Passwort.** Vorschlag des Besitzers: Mail über
IMAP/SMTP (`imap.mail.me.com:993`, `smtp.mail.me.com:587`), übriges iCloud samt Kalender über
[icloud-cli-tools](https://pypi.org/project/icloud-cli-tools/). Geprüft am 2026-12-12:
icloud-cli-tools ist nur für Linux, Alpha (0.1.3, ein Betreuer), ohne Mail, und nutzt Apples
inoffizielle Web-Schnittstelle (pyicloud, Apple-ID-Passwort + 2FA; mit „Erweiterter
Datenschutz“ nicht nutzbar) → nicht geeignet.
Vorschlag stattdessen (noch zu prüfen: Version, Lizenz, JSON-Ausgabe, Schlüsselbund):

| Teil | Programm | Anmeldung |
|---|---|---|
| Mail lesen und senden | himalaya (Rust-CLI, IMAP/SMTP) | app-spezifisches Passwort im macOS-Schlüsselbund |
| Kalender, frei/belegt | CalDAV (`caldav.icloud.com`), Python-Bibliothek `caldav` bzw. CLI `plann` | dasselbe Passwort |

Vorteil: keine macOS-Zugriffsfragen, keine Hilfs-App, auch ohne eingerichtetes Apple Mail.
Nachteil: jede Person legt einmal ein app-spezifisches Passwort an (appleid.apple.com) und trägt es
in Brain Agent ein; nur iCloud und andere IMAP-Konten (kein Exchange-Konto aus Apple Mail).
Der heutige Weg über Apple Mail und EventKit bleibt, bis das steht.

## 12b. Senden und Kalender ändern (Besitzer, 2026-12-12)

Grundsatz: das Modell sendet nie selbst. Zwei Wege:

1. **Mit Bestätigung (Vorgabe):** `brain-mail mail entwurf` legt einen Entwurf an; das Plugin zeigt
   Empfänger (externe markiert), Betreff, Text, Anhänge in einem Dialog an allen drei Stellen
   (Terminal, Desktop, Brain-Agent-Fenster); erst „Senden“ stellt einen einmaligen Nachweis über den
   Inhalt aus (Prüfsumme über Empfänger, Betreff, Text, Anhänge), brain-mail sendet nur damit.
   Zwischenschritt 2a: Entwurf + „In Outlook/Mail öffnen“, die Person sendet selbst.
2. **Direkt ohne Entwurf, nur über die zentrale Freigabeliste:** Mails senden sowie Termine anlegen
   und ändern gehen ohne Entwurf und ohne Dialog – auch für Agenten ohne Zuschauer –, wenn
   - die Person (Nutzer bzw. Gruppe im Router) dafür freigegeben ist und
   - **alle** Empfänger (An, Cc, Bcc; bei Terminen alle Teilnehmer) auf der Liste stehen:
     Domains (`@bank.at`) oder einzelne Adressen.
   Sonst gilt Weg 1.

**Freigabeliste:** zentral im LLM-Router gepflegt (Admin-GUI: Domains, Adressen, freigegebene
Nutzer/Gruppen, ggf. Grenze je Stunde), mit dem Update über das signierte Manifest an die Geräte
verteilt und in die lokale Konfiguration geschrieben. Lokal nicht änderbar: brain-mail prüft die
Signatur selbst (Schlüssel wie beim Manifest) und lehnt eine veränderte oder fehlende Liste ab
(dann nur Weg 1). Die Datei liegt unter den gesperrten Pfaden (`src/zugang.js`).

**Weitere Regeln:** Anhänge nur aus Arbeits- und Ergebnisordner des Chats; PII-Platzhalter werden
vor dem Senden zurückübersetzt; Obergrenze je Chat/Stunde gegen Schleifen von Agenten; jede direkte
Sendung wird an den Router gemeldet (wer, an wen, wann, kein Inhalt); im Chat steht
„gesendet an …, um …“.

Entschieden (Besitzer, 2026-12-12):
1. Personen ergänzen **keine** eigenen Einträge; nur zentral.
2. Die Liste gilt **je Gruppe** (eigene Domains/Adressen je Router-Gruppe; eine Person bekommt die
   Vereinigung der Listen ihrer Gruppen).
3. Termine ohne Teilnehmer im eigenen Kalender gehen für freigegebene Personen direkt; Termine mit
   Teilnehmern direkt, wenn alle Teilnehmer auf der Liste stehen.

## 13. Offene Fragen an den Besitzer

1. Reicht Outlook COM als einziger Windows-Weg für Phase 1, oder soll Graph von Anfang an mit?
2. Darf ein Agent ohne Zuschauer Outlook selbst starten (Vorgabe ja), oder nur nutzen, wenn es läuft?
3. Phase 2: nur Entwürfe – oder doch Senden mit einer Bestätigung je Mail in der App?
4. Großer Posteingang am Mac: Hinweis „bitte einen Ordner nennen“ genügt, oder Graph für Macs mit
   Microsoft 365?
5. Der Auslöser in Phase 3 als Konnektor – akzeptiert als begründete Ausnahme von „keine eigenen
   Werkzeuge“?

## 14. Offene Fragen an die Bank-IT

1. Läuft auf allen Geräten Outlook **klassisch**? Gibt es Pläne für das neue Outlook (dann geht
   COM nicht mehr)?
2. Programmgesteuerter Zugriff in Outlook: Meldet der Virenschutz sich beim Windows-Sicherheitscenter?
   Ist eine Gruppenrichtlinie gesetzt (`PromptOOM…`)? Dürfen die Lese-Einträge auf „erlauben“ für
   alle Programme oder nur über eine Vertrauensliste?
3. Graph: Würde die IT eine App-Registrierung „Brain Agent“ (öffentlicher Client, Rücksprung
   `http://localhost`, delegiert `User.Read`, `Mail.Read`, `Calendars.Read`, `offline_access`) mit
   Administrator-Zustimmung anlegen? Welche Conditional-Access-Regeln gelten (Gerätecode gesperrt?
   nur konforme Geräte?)? Welcher Browser ist Standard (SSO mit Edge)?
4. Cached Mode an? Wie viele Monate offline? Große Postfächer, Archive (Online-Archiv ist nur
   online lesbar)?
5. Macs: Gibt es eine MDM-Verwaltung, die ein PPPC-Profil für Brain Agent ausrollen kann
   (Automation → Mail, Kalender)? Nutzen Macs Apple Mail mit Exchange oder Outlook für Mac?
6. Dürfen Mailinhalte (gedeckt nach PII-Regeln) an das Cloud-Modell gehen, oder nur an lokale
   Modelle? (Die PII-Prüfung deckt Namen, Adressen, Nummern – nicht den Sinn einer Mail.)
7. Aufbewahrung: Ist es in Ordnung, dass Ergebnisse 24 Stunden im Benutzer-Cache liegen?
