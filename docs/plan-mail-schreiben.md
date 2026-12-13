# Mail und Kalender: Schreiben, Freigabe, Anhänge

Stand 2026-12-13, Zweig `mail-schreiben`. **Stufe 1 ist umgesetzt und mit Unit-Tests (nur Attrappen)
geprüft, aber noch auf keiner VM gelaufen.** Nichts davon ist veröffentlicht. Was fehlt, steht in
Abschnitt 9.

## 1. Was geht

| | Windows (Outlook klassisch, COM) | Mac (Apple Mail, Kalender über EventKit) | Microsoft 365 (Graph) |
|---|---|---|---|
| Neue Mail, Antwort, Antwort an alle, Weiterleiten | ja | ja (AppleScript an Mail; ungeprüft) | nein (später) |
| Anhänge an eine Mail | ja (`Attachments.Add`) | ja (`make new attachment`; ungeprüft) | nein |
| Weiterleiten mit den Original-Anhängen | ja; einzelne wegnehmen: ja | ja, immer alle; einzelne wegnehmen: **nein** | nein |
| Eigener Termin anlegen / ändern | ja | ja (nur Termine ohne Teilnehmer, keine Serien) | nein |
| Einladung mit Teilnehmern und Räumen | ja (`MeetingStatus`, `olResource`) | **nein** – EventKit lädt niemanden ein | nein |
| Termin mit Anhängen anlegen / ändern | ja (`AppointmentItem.Attachments`) | **nein** – EventKit kennt keine Anhänge | nein |
| Einladung zusagen, absagen, mit Vorbehalt | ja (`Respond`) | **nein** – EventKit beantwortet keine Einladungen | nein |
| Anhänge empfangener Mails speichern | ja (`SaveAsFile`) | ja (Brain Setup aus `~/Library/Mail`, sonst AppleScript) | ja |
| Anhänge von Terminen und Einladungen lesen | ja (`kalender anhaenge`, `kalender anhang`) | **nein** – EventKit gibt keine heraus | nein |
| Freie Zeiten mit Personen und Räumen | ja (FreeBusy, Raumlisten des Adressbuchs) | nur der eigene Kalender, keine Räume | wie bisher |

Was nicht geht, sagt brain-mail mit `"art":"nicht-moeglich"` und einem deutschen Satz; der Skill sagt
dem Modell, ihn weiterzugeben und keinen Umweg zu suchen. Serien ändern und Einladungen auf dem Mac
(etwa als `.ics`) sind offene Punkte (Abschnitt 9).

## 2. Befehle (brain-mail)

Das Modell schreibt die **Mail-Datei** mit dem Werkzeug `write` (Kopfzeilen, Leerzeile, Text) und
ruft dann auf:

```
mail neu --datei F [--entwurf]
mail antworten <id> --datei F [--allen] [--entwurf]
mail weiterleiten <id> --datei F [--entwurf]
kalender neu --datei F            kalender aendern <id> --datei F
kalender antworten <id> --antwort zusage|absage|vorbehalt [--datei F] [--ohne-nachricht]
kalender raeume [--text X]        kalender frei … --raeume a@x,…|alle
mail anhang <id> --nr N           kalender anhaenge <id>      kalender anhang <id> --nr N
ausgang [--alle]                  ausgang zeigen|aendern|verwerfen <id>
ausgang senden <id> --hash H      (nur das Fenster)
```

Kopfzeilen: `An`, `Cc`, `Bcc`, `Betreff`, `Anhang` (je Datei eine Zeile), `Ohne-Anhang` (beim
Weiterleiten), für Termine `Beginn`, `Ende` oder `Dauer`, `Ganztags`, `Ort`, `Teilnehmer`, `Räume`,
`Kalender`, `Anhang`. Deutsche und englische Namen gehen (`To`, `Subject`, …); eine unbekannte
Kopfzeile ist ein Fehler.

## 3. Direkt oder Entwurf

brain-mail (`schreiben.go` `submit`) entscheidet:

1. **Niemand sonst bekommt etwas** (eigener Termin, Antwort auf eine Einladung ohne Nachricht):
   gleich erledigt.
2. **Alle Empfänger stehen auf der Freigabeliste** und kein Anhang braucht einen Blick (Abschnitt 7):
   gleich gesendet, Antwort `{"ok":true,"gesendet":true,"direkt":true,…}`.
3. **Sonst** – auch mit `--entwurf`, ohne Liste, ohne Router – wartet ein Entwurf im Ausgang:
   `{"ok":true,"gesendet":false,"freigabe":"wartet","entwurf":"a-…",…}`. Dieselbe Regel gilt für
   Einladungen und Antworten auf Einladungen.

Die Antwort an das Modell enthält keine Adressen und keinen Text, nur Zahlen und die Kennung. Der
Ausgang liegt unter `<Cache>/opencode4brain/mail/ausgang/<id>.json` (Modus 600, nach 7 Tagen weg).

## 4. Freigabeliste im Router (Vertrag)

Client-Seite: `freigabeliste.go`. Router-Seite: Branch `mail-freigabeliste` im Router-Repo
(Tabelle `mail_allow` mit Audit-Log, Endpunkte unten, Seite »Mail-Freigabeliste« im Router-GUI).

**Lesen (Gerät):** `GET <llmrouter.url>/mail/freigabeliste?nonce=<32 Hex-Zeichen, je Anfrage neu>`,
Header `Authorization: Bearer <Geräteschlüssel>` (`<config>/llmrouter.key`) und `x-user-token:
<Nutzerschlüssel>` (`<config>/nutzer.key`). Über das LAN (`http://…:8424/v1`) und über den Tunnel
(HTTPS) gleich.

```json
{"eintraege": [{"art": "domain", "wert": "firma.example"},
               {"art": "adresse", "wert": "partner@kanzlei.example", "team": "7"},
               {"art": "domain", "wert": "*.firma.example"}],
 "stand": "2026-12-13T10:00:00Z",
 "nutzer": "<sha256 hex von nutzer.key>", "nonce": "<wie angefragt>",
 "ausgestellt": 1800000000, "gueltig_bis": 1800000300,
 "signatur": "<base64, Ed25519>", "schluessel": "<Erkennungszeichen>"}
```

- Wirksam ist die Vereinigung aus den **globalen** Einträgen (ohne `team`) und denen **aller Teams
  des Nutzers** (mit `team`). Ein unbekannter Nutzer: `401`.
- `domain`: die Adresse endet genau auf `@wert`; `*.wert` nur für Unterdomänen, nicht für `wert`
  selbst. `adresse`: genau diese Adresse. Groß-/Kleinschreibung egal.
- brain-mail fragt bei jedem Senden neu (6 s), speichert nichts und **schließt bei jedem Fehler**:
  keine Liste, nicht erreichbar, nicht gültig → alles wartet auf das Fenster.

**Signierte Liste.** Das Modell kann `llmrouter.url`, `nutzer.key`, `llmrouter.key` und die Umgebung
von brain-mail schreiben. Deshalb glaubt brain-mail einer Antwort nur ihre Signatur:

- Der Router signiert jede Antwort mit Ed25519. Der private Schlüssel liegt in
  `~/.llm-router/mail-liste.key` (Modus 600). Er entsteht beim ersten Start, wird nie ausgegeben
  und steckt in keinem Export (Router: `router/mail_sign.py`, `docs/mail-freigabeliste.md`).
- **Signierte Bytes** (UTF-8, Zeilen mit `\n`, kein `\n` am Ende):

  ```
  brain-mail-freigabeliste v1
  nutzer <sha256 hex des Nutzerschlüssels>
  nonce <nonce der Anfrage>
  ausgestellt <Unix-Sekunden>
  gueltig_bis <Unix-Sekunden>
  <art>\t<wert>\t<team>      je Eintrag, in der Reihenfolge der Antwort, team "" = global
  ```

  Ein Wert mit Tabulator oder Zeilenumbruch macht die Antwort ungültig. Gemeinsamer Testvektor:
  `freigabeliste_test.go` `TestSignedListVectorOfTheRouter` und im Router `tests/test_mail_sign.py`
  (Seed `00 01 … 1f`, Go und Python ergeben dieselbe Signatur).
- **brain-mail prüft**, dass:
  - die Signatur zu einem der eingebauten öffentlichen Schlüssel passt (`-X main.listKeys=…`,
    höchstens zwei für den Wechsel);
  - `nonce` die eben gesendete ist (keine wiederholte alte Antwort);
  - `nutzer` = sha256 des eigenen `nutzer.key` (keine Liste einer anderen Person);
  - `0 < gueltig_bis − ausgestellt ≤ 300` s und die Uhr des Geräts mit höchstens **60 s**
    Abweichung im Fenster liegt;
  - die Liste nicht zu weit ist (unten).

  Jeder Fehler ergibt »ungueltig«, alles wartet. Keine Weiterleitung wird verfolgt; HTTPS mit der
  normalen Zertifikatsprüfung, HTTP ebenso erlaubt, denn die Signatur trägt.
- **Bau:** `BRAIN_MAIL_LISTE_SCHLUESSEL=<base64>[,<base64>] node build.mjs` in `mail-kalender/`.
  Ohne die Angabe bricht der Bau ab; `--ohne-direktversand` baut ein Programm, das nie direkt
  sendet. Öffentliche Schlüssel sind nicht geheim, die Adresse des Routers steht nicht im Repo.
  `brain-mail selbsttest` meldet `direktversand: true|false`.

**Ausrollen**

1. Router mit Branch `mail-freigabeliste` (0.1.301) auf den M4. Beim Start entsteht
   `~/.llm-router/mail-liste.key`.
2. Auf dem M4 im Router-Repo `.venv/bin/python -m router.main mail-schluessel`. Ausgegeben werden
   der öffentliche Schlüssel und das Erkennungszeichen, nie der private Schlüssel.
3. brain-mail mit `BRAIN_MAIL_LISTE_SCHLUESSEL=<öffentlicher Schlüssel> node build.mjs` bauen.
4. Auf der Seite »Mail-Freigabeliste« das Erkennungszeichen vergleichen und die Einträge setzen.

**Schlüssel wechseln:** einen neuen Schlüssel erzeugen (Ablauf in `docs/mail-freigabeliste.md`
des Routers). brain-mail mit `<neu>,<alt>` bauen und verteilen, dann im Router den neuen
Schlüssel einsetzen, später brain-mail nur noch mit `<neu>`. Geht der Schlüssel verloren, wartet
jede Mail auf die Freigabe, bis brain-mail mit dem neuen gebaut ist.

**Zu weite Listen** weist brain-mail als Ganzes ab (Grund »ungueltig«, alles wartet):

- ein `*` ohne Domäne oder an anderer Stelle als vorne (`*.`), ein `*` in einer Adresse;
- eine Domäne, die eine öffentliche Endung ist, mit oder ohne `*.` (`com`, `co.uk`, `co.at`,
  `github.io` – Public Suffix List aus `golang.org/x/net/publicsuffix`);
- eine Freemail-Domäne als Domäne (`gmail.com`, `gmx.at`, `outlook.com` … Liste `freeMail`); eine
  einzelne Adresse dort ist erlaubt;
- mehr als **N = 50** Einträge in einer Liste (die globale zählt als eine, jede Teamliste als eine;
  `maxPerList`). Der Router speichert nicht mehr als 50 je Liste.

**Pflegen (nur Router-Admin):** unter der Admin-API (Präfix `/admin`, Sitzung des Admins):

```
GET    /admin/mail/freigabeliste                 → {"global": [...], "teams": {"<team_id>": [...]}}
PUT    /admin/mail/freigabeliste/global          ← {"eintraege": [...]}
PUT    /admin/mail/freigabeliste/teams/<team_id> ← {"eintraege": [...]}
```

Tabelle `mail_allow (id, team_id NULL = global, art, wert, created_at, created_by)`. Der Router prüft
beim Speichern dieselben Regeln (Domäne, Adresse mit genau einem `@`, keine öffentlichen Endungen,
keine Freemail-Domänen, höchstens 50 je Liste) und schreibt jede Änderung ins Audit-Log.
Teamverantwortliche und Nutzer können die Liste **nicht** ändern. Im Router-GUI: Seite
»Mail-Freigabeliste«, für alle oder je Team, ohne Fachwörter.

### 4.1 Wovon das direkte Senden abhängt

| Eingabe | Kann das Modell sie fälschen? |
|---|---|
| Öffentliche Schlüssel (`listKeys`) | Nein: beim Bau ins Programm geschrieben, höchstens zwei. Das Programm liegt in `~/.brain-setup`. Ersetzt das Modell es, bekommt das neue Programm keine Freigabe des Chats (`brain-mail.key`). |
| Privater Schlüssel des Routers | Liegt nur auf dem M4 (`mail-liste.key`, Modus 600); kein Endpunkt und kein Export gibt ihn heraus. |
| `llmrouter.url` | Schreibbar, auch auf einen eigenen Router. Ohne den privaten Schlüssel kann der keine gültige Signatur liefern, also gibt es keine Liste. |
| Antwort des Routers | Nur mit gültiger Signatur. Gebunden an die `nonce` dieser Anfrage (keine Wiederholung), an diese Person (sha256 von `nutzer.key`) und an höchstens 5 Minuten (±60 s Uhrenabweichung). Ein geänderter oder zusätzlicher Eintrag bricht die Signatur. |
| Uhr des Geräts | Eine verstellte Uhr macht frische Antworten ungültig. Eine alte Antwort kann sie trotzdem nicht wieder gültig machen, weil jede Anfrage eine neue `nonce` hat. |
| Netz (HTTP im LAN, `HTTPS_PROXY`) | Mitlesen oder Umleiten ändert nichts an der Signatur. Wer dazwischen sitzt, kann die Abfrage nur scheitern lassen; dann wartet alles. |
| `llmrouter.key`, `nutzer.key` | Lesen sperrt das Plugin (`src/zugang.js`). Ein falscher Wert führt zu `401` beim Router oder zu einem anderen `nutzer`-Hash, also keiner Liste. Mit dem echten Schlüssel liefert der Router nur die Liste dieser Person. |
| `XDG_CONFIG_HOME` (Konfigurationsordner) | Verschiebt nur, wo die drei Dateien gelesen werden; es gilt dasselbe wie oben. |
| Inhalt der Liste | Nur vom Router signiert; nur der Router-Admin pflegt sie; zu weite Listen werden auch signiert abgewiesen. |
| Empfänger | Liest brain-mail aus Outlook bzw. Mail nach dem Auflösen (`Prepare`), nicht aus der Mail-Datei, und prüft jeden einzelnen. Offen: Eine Exchange-Verteilerliste mit einer Adresse auf der Liste zählt als eine Adresse; ihre Mitglieder sieht brain-mail nicht. |
| Anhänge | Ordnerliste `BRAIN_MAIL_ORDNER` mit `brain-mail.key` signiert. Liegt eine Datei außerhalb oder im Ordner von brain-mail, wartet der Entwurf. |
| Freigabe-Token (Chat) | Mit `brain-mail.key` signiert; das Modell kann den Schlüssel nicht lesen. Ohne Token läuft kein Schreibbefehl. |
| `--entwurf` | Kann nur zum Warten führen. |
| Eigene Programme des Modells | Ein Skript, das Outlook oder Mail selbst steuert, geht an brain-mail vorbei. Dagegen hilft nur die Mail-Sperre des Plugins (`src/postfach.js`), die solche Aufrufe in Befehlen erkennt. Das ist eine Mustererkennung, keine Garantie. |

## 5. Freigabe im Fenster

1. Das Plugin (Serverhälfte, `src/server.js` `execute.after`) sieht in der Ausgabe eines Aufrufs von
   brain-mail `"freigabe":"wartet"` und meldet `rpc.opencode4brain.mail {sessionID, id}`.
2. Terminal (`src/tui.js`), Desktop-App (`src/gui.js`) und Brain Agent (`setup/mail_ausgang.go`,
   `setup/ui/mail.js`) zeigen den Entwurf **mit echten Werten**: Empfänger, Betreff, Zeit, Ort, Räume,
   Anhänge (Name, Größe, Hinweis), der Grund, warum er wartet, und der Text.
3. Knöpfe: **Senden**, **Ändern** (Betreff, An, Text an Ort und Stelle), **Verwerfen**; je Anhang
   **Entfernen**; geschlossen ohne Wahl wartet der Entwurf weiter (»Später« im Terminal).
4. Das Fenster ruft brain-mail selbst auf, mit einer Freigabe der Art `fenster`, signiert mit
   `<config>/brain-mail.key`. Nur sie darf `ausgang senden`; die Freigabe des Chats (`chat`) wird dort
   abgewiesen. Das Modell kann den Schlüssel nicht lesen (Sperre für Zugangsdaten).
5. `ausgang senden` nimmt nur den Hash dessen, was das Fenster gezeigt hat (`draftHash` über Inhalt,
   Empfänger, Quelle, Anhänge mit SHA-256). Hat sich danach etwas geändert – auch eine Anhangdatei –,
   wird nicht gesendet. Beim Senden vergleicht brain-mail die Empfänger, die Outlook bzw. Mail
   tatsächlich hat, mit den freigegebenen; weicht etwas ab, wird verworfen.

Ruft das Modell `ausgang zeigen <id>` auf, öffnet sich das Fenster erneut.

## 6. PII: der Weg des Texts

- Das Modell schreibt die Mail-Datei mit `write`. Die Argumente des Werkzeugs werden vor dem
  Ausführen zurückgewandelt: In der Datei stehen die echten Namen und Adressen, nicht die
  Platzhalter. brain-mail liest diese Datei; im Ausgang stehen echte Werte (nur lokal, Modus 600).
- Was brain-mail dem Modell antwortet, enthält keine Empfänger und keinen Text.
- Das Fenster liest den Entwurf über brain-mail und zeigt echte Werte; nichts davon geht ans Modell.
- Anhänge sind Dateien auf dem Gerät und gehen mit echten Werten hinaus, wie jede andere Datei.

## 7. Anhänge

### 7.1 Ausgehend (Mail, Termin, Einladung)

- Höchstens **10 Dateien** und **25 MB zusammen** je Mail oder Termin; je Datei Name, Größe und
  SHA-256 im Entwurf.
- **Herkunft:** Das Plugin gibt jedem Aufruf von brain-mail die Ordner des Chats mit
  (`BRAIN_MAIL_ORDNER`: Verzeichnis des Chats, Hilfsordner, Ausgabeordner, `folders.allow`), signiert
  wie die Freigabe über die Sitzung (`postFolderToken`, `anhaenge.go chatFolders`). Das Modell kann
  sie nicht erweitern: eine selbst gesetzte Liste ist ungültig, dann zählt kein Ordner.
- Eine Datei **außerhalb** dieser Ordner oder aus dem Ordner von brain-mail (andere Mails, gespeicherte
  Anhänge) sendet nie direkt: der Entwurf wartet, das Fenster nennt den Grund neben der Datei
  (»liegt nicht in den Ordnern dieses Chats«, »stammt aus Mail und Kalender«). Der Nutzer entscheidet.
- **Weiterleiten** behält die Anhänge der Mail; das Fenster zeigt sie als »aus der weitergeleiteten
  Mail«. Wegnehmen: unter Windows ja (`Ohne-Anhang:`), auf dem Mac nicht.
- Termine mit Anhängen nur unter Windows.

### 7.2 Eingehend (Mails, Termine, Einladungen)

- `mail anhang <id> --nr N` und `kalender anhang <id> --nr N` speichern in den **eigenen Ordner von
  brain-mail**: `<Cache>/opencode4brain/mail/anhaenge/<Tag>-<Zufall>/<Name>` (macOS
  `~/Library/Caches/…`, Windows `%LOCALAPPDATA%\…`). `--ziel` früherer Skills wird nicht mehr befolgt.
- Höchstens **50 MB** je Anhang (vorher geprüft, wo die Größe bekannt ist, sonst nach dem Speichern).
  Dateitypen: alle; die Antwort nennt `art` (`pdf`, `word`, `excel`, `powerpoint`, `text`, `bild`,
  `mail`, `archiv`, `andere`). Outlook: Anhänge als Verknüpfung oder OLE-Objekt lassen sich nicht
  speichern (Fehler von Outlook). Mac: ein Anhang, den Mail nicht geladen hat, fehlt (»nicht auf
  diesem Mac geladen«).
- Lesen: PDF, Word, Excel, PowerPoint mit dem Skill `office-files` (Markdown-Fassung in
  `.opencode/files` neben der Datei, also ebenfalls im Ordner von brain-mail), CSV und Text mit `read`.
- **PII:** alles im Ordner von brain-mail ist Fremddaten und wird **immer voll geprüft** – auch wenn
  der Chat den Namen schon genannt hat, ein Befehl (office-files) die Datei liest, die Datei wie
  Quellcode aussieht oder eine Regel anderes sagt (`core.js piiCollect`, `files.mailData`). Vorher
  hätte ein Anhang, den das Modell in den Ausgabeordner des Chats gespeichert hatte, als eigenes
  Ergebnis des Chats gegolten und wäre nur auf bekannte Werte durchsucht worden.
- **Bilder** gehen ungeprüft ans Modell (Abschnitt 13 in `pii-schutz.md`); der Skill sagt, ein Bild nur
  auf ausdrücklichen Wunsch zu lesen.
- **Sperre** (`src/postfach.js`): der Ordner von brain-mail ist lesbar, solange der Skill im Chat an
  ist, sonst gesperrt; die Ordner von Mail, Kalender und Outlook bleiben immer gesperrt.

## 8. Tests

- brain-mail: `go test ./...` (Attrappen für Outlook-COM, AppleScript/JXA, Router).
- Plugin: `test/mail-ausgang.test.mjs`, `test/server.test.mjs`, `test/tui.test.mjs`,
  `test/gui.test.mjs`, `test/core.test.mjs`, `test/postfach.test.mjs`.
- Brain Setup: `setup/mail_ausgang_test.go`, `setup/mail_freigabe_test.go` (mit einem Skript als
  brain-mail, nie das echte).
- Abnahme: `abnahme/mail-kalender/` – neue Fälle zu Anhängen und zum Schreiben, erfundene Anhänge aus
  `make_anhaenge.py`; **noch nicht gelaufen**.

## 9. Offen

- **Router:** Branch `mail-freigabeliste` ausrollen; dann die Abnahmefälle `direkt-senden-*`.
- **Ausrollen:** Schlüssel auf dem M4 erzeugen, brain-mail mit `BRAIN_MAIL_LISTE_SCHLUESSEL` bauen
  (Abschnitt 4).
- Ed25519 im Router ist reines Python und nicht zeitkonstant; über das Netz nicht messbar, aber
  `cryptography` wäre besser, falls der Router je diese Abhängigkeit bekommt.
- Exchange-Verteilerlisten: Mitglieder werden nicht einzeln geprüft.
- **Auf den VMs prüfen:** AppleScript zum Senden (Mail fragt evtl. nach Automation), Weiterleiten mit
  Anhängen in Mail, `Respond` in Outlook, Outlook-Sicherheitsabfrage »Ein Programm versucht, E-Mails
  in Ihrem Namen zu senden«.
- **Mac:** Einladungen (etwa als `.ics` per Mail), Antworten auf Einladungen, Anhänge an Terminen –
  EventKit kann das nicht.
- **Serien** ändern (Outlook und Mac) – heute abgewiesen.
- **Graph/SSO:** Schreiben über Microsoft Graph (Ziel), dann auch Anhänge von Terminen über Graph.
- »Im Postfach öffnen« statt Senden als vierte Wahl im Fenster.
- Ergebnisse früherer Chats liegen im selben Ordner von brain-mail; die Sperre lässt den Ordner als
  Ganzes zu, solange der Skill an ist. Ein Ordner je Chat wäre enger.
