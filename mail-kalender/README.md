# opencode-mail-kalender

Eigene Mails und den eigenen Kalender in Chats und Agenten lesen und schreiben. Plan, Vergleich der
Wege, Sicherheit, Testablauf für win-test und mac-test:
[`docs/plan-mail-kalender.md`](../docs/plan-mail-kalender.md); Schreiben, Freigabe und Anhänge:
[`docs/plan-mail-schreiben.md`](../docs/plan-mail-schreiben.md).

| Teil | Ort |
|---|---|
| Skill für das Modell | `skills/mail-kalender/SKILL.md` |
| Server-Teil: kopiert den Skill, kein Werkzeug, kein Haken | `server.js` |
| Programm im Hintergrund holen, prüfen, tauschen | `programm.js`, `packages.json` |
| Programm `brain-mail` (Go): Outlook klassisch über COM, Apple Mail (Daten von Mail über Brain Setup, sonst AppleScript) und Kalender (EventKit), Microsoft Graph | `brain-mail/` |
| Bauen der Programme | `build.mjs` |
| Tests | `test/*.test.mjs` (Node), `brain-mail/*_test.go` |

## Installation

Über das Manifest von brain-setup (`git+https://github.com/alexioklini/opencode4brain.git#mail-kalender-v1.0.0::path:mail-kalender`,
die ZIP-Datei `opencode-mail-kalender-1.0.0.zip` unter `config.pluginFiles`) oder aus einem Ordner mit
`install.sh` (macOS) bzw. `install.ps1` (Windows).

Beim Start kopiert das Plugin `skills/mail-kalender/` nach `~/.config/opencode/skills/mail-kalender/`
(Version in `.opencode-mail-kalender-version`; eine gleiche oder neuere bleibt) und setzt dort den
Pfad des Programms (`__BRAIN_MAIL__`, unter Windows mit `/`) und der Statusdatei (`__STATUS__`) ein.
Im Hintergrund holt es `brain-mail` dieser Plattform aus dem Release `mail-kalender-bin-v<Version>`
(Adresse, Prüfsumme, Größe in `packages.json`), entpackt es mit `tar` des Systems, startet
`brain-mail version` zur Probe und legt es nach `~/.config/opencode/mail-kalender/bin/`. Stand:
`~/.config/opencode/mail-kalender/status.json` (`installing`, `ready`, `failed` mit Grund).
Neu geholt wird nur bei höherer Version oder fehlendem Programm. `OPENCODE4BRAIN_MAIL=off` schaltet
das Holen ab, `OPENCODE4BRAIN_MAIL_SOURCE` nennt einen Ordner oder eine Adresse mit den ZIP-Dateien.

## Nur über den Skill

Die Regeln des Skills („kein AppleScript, kein PowerShell, keine eigene Outlook-Steuerung“) sind
nur Text – und bei ausgeschaltetem Skill liest das Modell sie nicht einmal (Beta 115, win-test:
Skill aus, Rhapsody 4.1 erreichte das Postfach an brain-mail vorbei). Die Sperre sitzt deshalb im
Haupt-Plugin opencode4brain ab 0.22.5 (`src/postfach.js`, neben der Sperre für Zugangsdaten): die
eigenen Werkzeugaufrufe des Modells lesen oder steuern Outlook, Apple Mail, Kalender und Outlook für
Mac nie selbst (COM, MAPI, `win32com`, `*.ost`/`*.pst`, Graph aus der Shell; `tell application
"Mail"`, JXA, EventKit, `icalBuddy`, `~/Library/Mail`, `~/Library/Calendars` …), ob der Skill an
ist oder nicht. `brain-mail` und seine Ergebnisdateien laufen nur, wenn der Skill im Chat dabei ist
(die Regeln der Sitzung, sonst `opencode.json`); sonst liest das Modell »Mail und Kalender ist in
diesem Chat ausgeschaltet – der Nutzer kann es oben im Chat einschalten« und soll es dem Nutzer so
sagen. Einzelheiten: [`docs/pii-schutz.md`](../docs/pii-schutz.md), Abschnitt 4.2.

Weil die Sperre nur den Befehl sieht, kam eine Kopie von brain-mail unter anderem Namen an ihr
vorbei. Seit brain-mail 1.1.4 (Plugin 1.0.5, mit opencode4brain 0.22.6 und brain-setup 0.24.7)
fragt **brain-mail selbst nach einer Freigabe** (`brain-mail/freigabe.go`): ohne gültiges Zeichen in
`BRAIN_MAIL_FREIGABE` endet jeder Befehl außer `version`/`hilfe` mit demselben Satz,
`"art":"ausgeschaltet"` und Exit-Code 5. Das Zeichen ist ein HMAC-SHA256 mit dem Geheimnis
`<config>/brain-mail.key` (für das Modell gesperrte Zugangsdaten) und hat vier Arten:

| Art | Wer es setzt | Was es erlaubt |
|---|---|---|
| `chat` | opencode4brain in den Shell-Befehlen eines Chats, solange der Skill dort dabei ist (auch ein Agent mit dem Skill in seinen Fähigkeiten); über die Sitzungs-ID, fünf Minuten | alles, nur mit `OPENCODE_SESSION_ID` dieses Chats |
| `setup` | brain-setup für »Zugriff erlauben« im Fenster | nur `zugriff` und `pruefen` |
| `fenster` | brain-setup: Freigabe eines Entwurfs im Fenster; Klick auf eine Mail oder einen Termin (ab 1.4.0) | nur `ausgang …` sowie `mail zeigen` und `kalender zeigen` |
| `abnahme` | die Vorbereitung der Abnahme (`abnahme/mail-kalender/faelle.py`) | alles, nur solange die Testsperre `abnahme.json` an ist |

Auf dem Mac gibt brain-mail das Zeichen und die Sitzungs-ID an Brain Setup weiter (Socket und
`apple-zugriff`); Brain Setup führt ohne gültiges Zeichen kein Skript für Mail oder Kalender aus.

Seit brain-mail 1.1.5 (Plugin 1.0.6, mit brain-setup 0.24.8) fragt **»Zugriff erlauben« wirklich nach dem
Kalender**: JXA gibt den Status von EventKit als Zeichenkette zurück (`"0"`), der Vergleich `before === 0` war nie
wahr und die Anfrage ging nie an macOS (mac-test, Beta 117: keine TCC-Anfrage ohne `preflight`, keine Frage,
Kalender blieb »Noch nicht erlaubt«; auch jedes Lesen endete als `STATUS`). Jetzt rechnet das Skript mit Zahlen
(`calendarStatus()` in `brain-mail/apple.go`) und fragt auch bei »nur hinzufügen« (Status 4) nach vollem Zugriff.
Wichtig: Ein Skript, das die App **Kalender** über AppleScript steuert, lässt Kalender selbst fragen – diese Frage
gibt nur das Hinzufügen von Terminen (Status 4); Kalender lehnt danach jedes Lesen mit »Fehler in der
AppleEvent-Routine« (-10000) ab. Darum zuerst »Zugriff erlauben« (»Vollen Zugriff erlauben«), dann erst Testdaten.

Seit brain-mail 1.1.6 (Plugin 1.0.7) gilt **ein ganzer Befehl in einem Argument** wie getrennte Wörter:
`brain-mail "kalender termine --von 2031-03-11 --bis 2031-03-12"` (so rief Canto 4 in der Abnahme von Beta 119
auf, mehrere Fehlversuche) wird wie in einer Shell zerlegt (`brain-mail/joined.go`, `'…'` und `"…"` gelten,
Backslashes in Windows-Pfaden bleiben). Das geschieht nur bei genau einem Argument mit Leerzeichen, das mit einem
Befehlswort beginnt (`mail`, `kalender`, `pruefen`, `zugriff`, `version` …); ein führendes `brain-mail` fällt weg.
Freigabe und Testsperre sehen danach denselben Befehl wie sonst. Der Skill zeigt dazu ein Beispiel mit getrennten
Argumenten.

**Öffnen per Klick (ab 1.3.0 mit brain-mail 1.4.0 und brain-setup 0.30.0):** `brain-mail mail zeigen <id>`
und `kalender zeigen <id>` (`brain-mail/zeigen.go`) bringen eine Mail oder einen Termin im Programm des
Nutzers nach vorn – Outlook öffnet das Element (`Display`, dann `GetInspector.Activate`; danach holt
brain-mail ab 1.4.2 das Fenster von Outlook mit diesem Betreff selbst nach vorn, `front_windows.go` –
`Activate` allein und die Erlaubnis von Brain Setup 0.30.1 ließen es hinter Brain Agent), Apple Mail
öffnet die Mail per Skript in eigenem Fenster (ab brain-mail 1.4.1: `message://` brachte für eine Mail
»Auf meinem Mac« nur Mail nach vorn) und nur, wenn das scheitert, über die Message-ID
(`message://%3C…%3E`; mit »Mail-Daten lesen« aus Brain Setup, sonst per Skript),
Kalender über `ical://ekevent/<id>?method=show`, Microsoft 365 über `webLink` im Browser. Der Skill
bittet das Modell, jede genannte Mail und jeden Termin als Link `brain-mail:mail/<id>` bzw.
`brain-mail:termin/<id>` zu schreiben, und Ansichten haben dafür die Spaltentypen `mail` und `termin`;
ein Klick in Brain Agent ruft `zeigen` mit der Freigabe `fenster` (sie lässt sonst nur den Ausgang zu).
Im Terminal und in der Desktop-App öffnet ein solcher Link nichts (kein System kennt `brain-mail:`).
Unter der Testsperre der Abnahme öffnet `kalender zeigen` nur einen markierten Termin von einem Jahr
zurück bis acht Jahre voraus (Jahr für Jahr gesucht; die Testtermine liegen im März 2031 – bis 1.4.0
nur ±1 Jahr, dann »nicht (mehr) da«).

## Bauen und veröffentlichen

```sh
cd mail-kalender && node build.mjs     # Go-Tests, vier Programme, ../release/mail-kalender/*.zip, packages.json
node build.mjs --zip                   # im Hauptordner: release/opencode-mail-kalender-<Version>.zip
```

Eine veröffentlichte Programmversion wird nie neu gebaut: zuerst `program.version` in `packages.json`
erhöhen. Ändert sich nur das Programm, steigt trotzdem die Plugin-Version (neue `packages.json`).

## Schreiben und Anhänge (ab 1.2.0)

Neue Mails, Antworten, Weiterleiten, Termine und Einladungen, Antworten auf Einladungen
(`schreiben.go`, `outlook_schreiben.go`, `apple_schreiben.go`). Gesendet wird sofort nur, wenn alle
Empfänger auf der Freigabeliste im Router stehen (je Team, nur der Admin pflegt sie) und jeder Anhang
aus einem Ordner des Chats kommt. Die Liste gilt nur, wenn der Router sie signiert hat (Ed25519, für
diese Anfrage, diese Person und höchstens 5 Minuten). Den öffentlichen Schlüssel bekommt brain-mail
beim Bau mit: `BRAIN_MAIL_LISTE_SCHLUESSEL=<base64> node build.mjs`; ohne ihn bricht der Bau ab,
`--ohne-direktversand` baut ein Programm, das nie direkt sendet. LAN und Tunnel gehen gleich. Eine
zu weite Liste (`*`, `*.com`, `gmail.com`, mehr als 50 Einträge je Liste) gilt als keine. Sonst wartet ein Entwurf (`ausgang.go`), den der Nutzer im Fenster
sendet, ändert oder verwirft – im Terminal, in der Desktop-App und in Brain Agent gleich. Nur das
Fenster darf `ausgang senden` (Freigabe der Art `fenster`). Anhänge: höchstens 10 Dateien und 25 MB je
Mail; empfangene Anhänge (`mail anhang`, `kalender anhang`) bis 50 MB, immer in den eigenen Ordner
`<Cache>/opencode4brain/mail/anhaenge/`, dort immer voll auf personenbezogene Daten geprüft
(`anhaenge.go`). Was je System geht und was nicht (Mac: keine Einladungen, keine Anhänge an Terminen):
`docs/plan-mail-schreiben.md`, Abschnitt 1. Die Testsperre (`sperre.go`) schickt nichts, sondern legt
es unter `<config>/mail-kalender/abnahme-ausgang/` ab.

**1.2.1 (brain-mail 1.3.1):** Auf dem Mac ließ sich das Skript zum Schreiben nicht übersetzen
(`with opening window false` statt `without opening window`); jede neue Mail, Antwort und
Weiterleitung endete mit »Mail meldet einen Fehler.«. Ein Test übersetzt jetzt jedes AppleScript von
brain-mail mit `osacompile` – das schickt Mail nichts und liest keine Mails.

## Das Programm

Jeder Befehl schreibt das Ergebnis als JSON in `<Benutzer-Cache>/opencode4brain/mail/` (macOS
`~/Library/Caches/…`, Windows `%LOCALAPPDATA%\…`, Rechte nur für den Benutzer, nach 24 Stunden
gelöscht) und gibt nur `{"ok":true,"datei":…,"anzahl":N}` aus. `--ausgabe -` schreibt das Ergebnis
selbst auf die Konsole (nur für Tests), `--ausgabe <Ordner>` in einen anderen Ordner. Fehler: eine
Zeile `{"ok":false,"art":…,"fehler":"…"}`, Exit-Code 2 (Eingabe), 3 (Quelle fehlt, nicht erlaubt,
nicht angemeldet), 4 (nicht gefunden), 1 (sonst). `brain-mail selbsttest` prüft alle Lesewege und
zeigt nur Zahlen, Feldnamen und Sekunden.

**Unter Windows schneller (ab 1.2.0):** Jeder Zugriff auf Outlook ist ein Aufruf in dessen Prozess.
`mail suchen` liest deshalb nicht mehr Mail für Mail über `Items` (rund 15 Aufrufe und ein Öffnen je
Treffer), sondern über die Tabelle des Ordners (`Folder.GetTable` mit demselben DASL-Filter, nur die
nötigen Spalten, `Sort`, alle Zeilen mit einem `GetArray`). Geöffnet wird eine Mail nur noch für
`--vorschau`, für die Zahl der Anhänge (nur bei Mails mit Anhang, `PR_HASATTACH`) und für die
SMTP-Adresse eines Exchange-Absenders, wenn die Mail sie nicht trägt (`PR_SENDER_SMTP_ADDRESS`, je
Absender einmal). `--ungelesen` in einem Ordner ohne Ungelesenes antwortet nach einem Aufruf
(`UnReadItemCount`). `kalender frei` liest für den eigenen Kalender nur Beginn, Ende, Ganztägig und
Status. Standardordner holt brain-mail einmal je Lauf. Befehle und JSON bleiben gleich; einzige
Abweichung: eine Mail, die nur Bilder im Text hat (Logo in der Signatur), kann jetzt ohne Anhangszahl
erscheinen. Lehnt Outlook die Tabelle ab oder liefert sie anders als erwartet, sucht brain-mail wie
bisher über `Items` (`selbsttest` nennt den `weg`: `tabelle` oder `items`). Gründe und was nur win-test messen kann: `docs/plan-mail-kalender.md`, 10.1.

**Auf dem Mac schnell (ab 1.2.0, mit Brain Setup 0.25.0):** Suchen, Ordner, Lesen und Anhänge kommen
aus den eigenen Daten von Mail (Index `Envelope Index` und `.emlx`), die Termine über EventKit – gelesen
von Brain Setup selbst, nicht von brain-mail: brain-mail schickt über den Socket eine Anfrage einer
festen Art statt eines Skripts, Brain Setup prüft die Freigabe und die Testsperre (`setup/maildaten`,
`setup/apple_daten_darwin.go`, `setup/kalender_darwin.go`). Dafür braucht Brain Setup
**Festplattenvollzugriff**; Skills → Mail und Kalender zeigt »Mail-Daten lesen« und öffnet die
Systemeinstellungen. Eine Suche über 100 000 Mails dauert so Millisekunden statt Minuten. Neu dabei:
`mail suchen --ordner alle`, `--markiert`, `--mit-anhang`, `ungelesen` je Ordner in `mail ordner`,
`kalender termine --text --person --kalender`. Ohne Festplattenvollzugriff (dann mit `hinweis` im
Ergebnis), mit älterem Brain Setup oder einem Index, den brain-mail nicht versteht, gilt der Weg unten;
`selbsttest` nennt den `weg` (`index`/`skript`, `eventkit`/`skript`) und seit 1.2.4 `mail_daten: nicht-erlaubt`, wenn der Festplattenvollzugriff fehlt. Ohne ihn hat die Suche per Skript seit 1.2.4 nur 20 s: ein großes Postfach (181 054 Mails am M2, 13.12.2026: 122 s ohne Antwort) endet dann mit `nicht-moeglich` und dem Satz, was hilft. Einzelheiten:
`docs/plan-mail-kalender.md`, 10.2.

**Auf dem Mac (seit 1.1.2, dauerhaft laufend seit 1.1.3):** Die Skripte für Mail (AppleScript) und
Kalender (EventKit über JXA) laufen als Kind von Brain Setup. Seit 1.1.3 schickt brain-mail jedes Skript an
die Menüleisten-App, die ohnehin ab der Anmeldung läuft (Socket `~/.brain-setup/zugriff/apple.sock`, nur
dieser Benutzer; braucht brain-setup 0.24.6) – Kosten wenige Millisekunden statt eines App-Starts je
Skript. Läuft die App nicht, startet brain-mail sie im Hintergrund (`open -g -j -a … --args app
--background`) und wartet bis zu 15 s; antwortet dann immer noch keine (ältere App ohne Socket, kein
Anmeldefenster), startet es wie in 1.1.2 eine Instanz je Skript (`open -n … --args apple-zugriff`, ab
brain-setup 0.24.5), zuletzt läuft `osascript` direkt (Hinweis auf stderr). Bricht die App mitten in einem
Skript ab, meldet brain-mail einen Fehler und führt das Skript nicht ein zweites Mal aus. macOS fragt daher
immer für „Brain Setup“, ob brain-mail im Chat, im Terminal oder in einem Agenten läuft;
`BRAIN_MAIL_DIREKT=1` schaltet das ab. `brain-mail zugriff` zeigt, was macOS
erlaubt (`mail`, `kalender`: `erlaubt`, `nicht-gefragt`, `abgelehnt`, `gesperrt`, `nur-schreiben`,
`unbekannt`), `--fragen` lässt macOS jetzt fragen – das tut der Knopf „Zugriff erlauben“ unter Skills →
Mail und Kalender. `pruefen` ist auch nur mit Postfächern „Auf meinem Mac“ bereit (Hinweis: kein
Konto), mit der Testsperre, sobald Mail antwortet, und nennt den Kalender in `kalender_zugriff`.
