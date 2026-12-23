# TAMBAS-Konnektor

TAMBAS (Kernbankensystem auf IBM i) als zentraler Konnektor für Brain Agent: ein Programm
(`tambas-konnektor.exe`) auf einem Windows-Server der Bank, das die Geräte über MCP (HTTP) erreichen.
Es liest TAMBAS über den Linked Server des SQL Servers (`OPENQUERY`), nur lesend.

**Neben dem Skill `tambas`, nicht statt ihm.** Der Skill fragt TAMBAS vom Gerät aus ab (Python, ODBC
und Zugang auf jedem Gerät). Der Konnektor braucht auf dem Gerät nichts davon: Server, Port und
Anmeldeart stehen zentral auf dem Server, die Geräte bekommen den Konnektor über das Manifest, und
jede Person trägt in Brain Agent nur ihren eigenen Benutzer und ihr Passwort ein
(**Konnektoren → TAMBAS → Zugangsdaten**). Hat ein Chat beides, nimmt das Modell den Konnektor.
Den Konnektor bringt das Manifest; den Dienst richtet die Bank-IT von Hand ein (unten). Das Plugin
[`tambas/`](../tambas/README.md) (opencode-tambas) mit dem Skill steht seit Beta 141 (14.12.2026) nicht mehr
im Manifest: in der Bank läuft der Konnektor (wpbsvr09, per NSSM), und `tambas_guide` bringt dasselbe Wissen.

Version: `VERSION` (1.1.2). Programm in Go, eine Datei, ohne Python, ohne weitere Laufzeit.

## Einrichten auf dem Windows-Server

Voraussetzungen: Windows Server (x64), der **Microsoft ODBC Driver 17 oder 18 for SQL Server** (der
alte eingebaute Treiber »SQL Server« reicht nicht; fehlt der Treiber, sagt `pruefe` das), Zugang
vom Server zum SQL Server mit dem Linked Server zu TAMBAS, ein TLS-Zertifikat für den Namen, unter dem
die Geräte den Server erreichen.

1. `tambas-konnektor.exe` aus dem Release `tambas-konnektor-v<Version>` laden – oder, wenn das Netz
   keine exe herunterlädt, `tambas-konnektor-<Version>-windows-x64.zip` (dieselben Dateien) und
   entpacken. Prüfsumme mit `SHA256SUMS` vergleichen (`certutil -hashfile tambas-konnektor.exe SHA256`).
2. In einer Eingabeaufforderung **als Administrator**:
   ```
   tambas-konnektor.exe install
   ```
   Das kopiert das Programm nach `C:\Program Files\TAMBAS-Konnektor\`, legt die Einstellungen
   `C:\ProgramData\TAMBAS-Konnektor\konnektor.json` als Vorlage an, richtet den Windows-Dienst
   **TAMBAS-Konnektor** ein (automatischer Start, Neustart nach einem Fehler) und erlaubt den Port in der
   Windows-Firewall (`--ohne-firewall` lässt das). Mit `--konto BANK\svc-tambas$` läuft der Dienst unter
   einem gMSA, mit `--konto BANK\svc-tambas` unter einem Dienstkonto (das Passwort wird abgefragt);
   ohne `--konto` als Lokales System.
3. `konnektor.json` anpassen (siehe unten; die Vorlage ist für `http://wpbsvr09:8790/mcp` ohne TLS vorbereitet,
   einzutragen sind vor allem `sql.server` und `sql.linked_server`), dann prüfen – das meldet sich einmal mit einem TAMBAS-Login an
   und liest über den Linked Server:
   ```
   "C:\Program Files\TAMBAS-Konnektor\tambas-konnektor.exe" pruefe
   ```
4. `tambas-konnektor.exe start`, danach `status`. Protokoll:
   `C:\ProgramData\TAMBAS-Konnektor\tambas-konnektor.log` (UTF-8, ab 10 MB beginnt es neu, eine alte
   Datei bleibt). Solange der Dienst läuft, ist die Datei zum Schreiben offen: lesen mit `Get-Content`
   oder dem Editor geht, Werkzeuge, die sie exklusiv öffnen wollen, scheitern.
5. `tambas-konnektor.exe manifest` gibt den Eintrag für das Brain-Agent-Manifest aus; ihn trägt die
   Brain-Agent-Betreuung ein (siehe unten).

**Aktualisieren:** die neue `tambas-konnektor.exe` wieder mit `install` aufrufen – sie hält den Dienst
an, ersetzt das Programm, behält die Einstellungen und startet ihn wieder.
**Entfernen:** `tambas-konnektor.exe uninstall` (Einstellungen und Protokoll bleiben).

**Statt `install` mit NSSM in einem eigenen Ordner** (so läuft er in der Bank seit 14.12.2026):
`konnektor.json` neben die exe legen, `pruefe --config <Ordner>\konnektor.json`, dann
`nssm install TAMBAS-Konnektor <Ordner>\tambas-konnektor.exe`, `nssm set TAMBAS-Konnektor AppParameters
"run --config <Ordner>\konnektor.json"`, `AppDirectory <Ordner>`, die Firewall-Regel für den Port von Hand
(`netsh advfirewall firewall add rule … localport=8790`). Der Dienst läuft dann im Modus `run`; `start`,
`stop`, `status` und `install` des Programms nicht benutzen, sondern `nssm`. Das Protokoll liegt neben
`konnektor.json`. Schnelltest: `Invoke-RestMethod http://<Server>:8790/health`.

## Einstellungen (`konnektor.json`)

| Schlüssel | Bedeutung | Vorgabe |
|---|---|---|
| `sql.server`, `sql.port` | SQL Server mit dem Linked Server | –, 1433 |
| `sql.datenbank` | Datenbank für die Anmeldung | `inbound` |
| `sql.linked_server` | Name des Linked Servers zu TAMBAS (Provider IBMDASQL) | – |
| `sql.treiber` | ODBC-Treiber, wie er in »ODBC-Datenquellen« heißt | `ODBC Driver 18 for SQL Server` |
| `sql.verschluesseln`, `sql.zertifikat_vertrauen` | Verbindung zum SQL Server verschlüsseln; dem Zertifikat des SQL Servers ohne Prüfung trauen | `true`, `false` |
| `sql.anmeldung` | `sql`: jede Person mit ihrem eigenen SQL-Login (es gelten ihre Rechte). `windows`: das Konto des Dienstes für alle – dann ist `dienst.router` Pflicht | `sql` |
| `sql.bibliothek` | Vorgabe-Bibliothek | `H010DTA` |
| `sql.anmelde_timeout`, `sql.abfrage_timeout` | Sekunden | 15, 120 |
| `dienst.host`, `dienst.port` | worauf der Dienst hört | `0.0.0.0`, 8790 |
| `dienst.tls_zertifikat`, `dienst.tls_schluessel` | PEM-Dateien; ohne sie nur HTTP – dann nur hinter einem TLS-Proxy betreiben | – |
| `dienst.oeffentliche_url` | Adresse, unter der die Geräte den Dienst erreichen (für `manifest`) | – |
| `dienst.router` | LLM-Router: dann braucht jede Anfrage zusätzlich den Router-Schlüssel der Person | – |
| `dienst.protokoll` | Protokolldatei | neben den Einstellungen |
| `grenzen.zeilen`, `grenzen.zeilen_max` | Zeilen je Antwort (Vorgabe, höchstens) | 200, 2000 |
| `grenzen.zellen_breite` | längere Feldinhalte werden gekürzt | 200 |
| `grenzen.sperre_versuche`, `grenzen.sperre_sekunden` | nach so vielen abgelehnten Anmeldungen einer Person so lange keine Versuche mehr – ein falsch gespeichertes Passwort sperrt so nicht das Konto am SQL Server | 5, 300 |

Ein falsch geschriebener Schlüssel wird abgelehnt (statt still die Vorgabe zu nehmen).

## Sicherheit

- **Nur lesen:** Verbindung mit `ApplicationIntent=ReadOnly`; Abfragen nur `SELECT`/`WITH`, eine
  Anweisung, höchstens 7000 Zeichen, eingepackt in `OPENQUERY` (Hochkommas verdoppelt). Maßgeblich bleiben
  die Rechte des Logins: für TAMBAS-Logins nur Leserechte vergeben.
- **Passwörter** kommen vom Gerät im Kopf `X-Tambas-Password` über TLS, werden nur für die Anmeldung am
  SQL Server benutzt und nirgends gespeichert oder protokolliert. Das Protokoll nennt je Aufruf Zeit,
  Werkzeug, Ergebnis und den Login-Namen. Zeichen außerhalb von Latin-1 (z. B. `€`) im Passwort kann
  das Gerät nicht senden.
- **Ohne Login** zeigt der Dienst nur die Liste seiner Werkzeuge und den Katalog; jede Abfrage sagt dem
  Modell, dass die Zugangsdaten fehlen.
- Das Programm ist nicht signiert; verlangt die Bank signierte Programme, signiert es die Bank selbst
  (`signtool`) oder baut es aus dem Quelltext (`./build.sh`, Go 1.24+).

## Werkzeuge für das Modell

| Werkzeug | Zweck |
|---|---|
| `tambas_guide` | Leitfaden (`wissen/guide.md`, unter 24.000 Zeichen – opencode schneidet Werkzeugergebnisse ab 25.600 ab): Einstieg über IE05 → IPID, Regeln, Joins, Fachbegriffe, Haupttabellen, Code-Tabellen, drei Musterabfragen |
| `tambas_wissen` | Nachschlagen ohne Datenbank (`wissen/sections.md`, gut 230 Abschnitte: Tabellen, Codes, Joins, Fachbegriffe, 25 Beispielabfragen, MAUS): die drei besten Abschnitte ganz, weitere als Überschrift |
| `tambas_libraries`, `tambas_tables`, `tambas_columns` | Bibliotheken, Tabellen, Spalten mit deutschen Feldtexten |
| `tambas_count`, `tambas_rows` | Zeilen zählen, erste Zeilen ansehen (mit Bedingung) |
| `tambas_query` | eine DB2-for-i-Abfrage (`SELECT`) |

**Das Wissen** (seit 1.1.0, 22.12.2026) stammt aus der Abfragensammlung der Bank (Showcase-Berichte und
SQL-Server-Skripte, 647 Dateien, 226 Tabellen), ohne Kundendaten – Kundennummern stehen nur als Platzhalter.
Es ist internes Wissen der Bank und liegt **nicht in diesem öffentlichen Repository** (Entscheidung 22.12.2026):
`build.sh` kopiert `guide.md`, `sections.md` und `instructions.txt` aus `$TAMBAS_WISSEN` (Vorgabe
`~/Documents/dev/tambas-wissen-privat`) nach `wissen/` (dort per `.gitignore` ausgeschlossen); ohne sie läuft
der Konnektor mit einem kurzen eigenen Hinweis. Die exe enthält das Wissen und wird deshalb **nicht als
öffentliches Release** veröffentlicht, sondern direkt an die Bank-IT gegeben.

Seit 1.1.2 gilt `sql.abfrage_timeout` wirklich: Ein Aufruf endet spätestens nach Anmelde- plus Abfragezeit (15 + 120 s), die Abfrage wird am SQL Server abgebrochen; vorher war die Einstellung wirkungslos. Seit 1.1.1 kommen Texte, die der SQL Server als Windows-1252 liefert (Umlaute, €), als Text an und nicht mehr als `0x…`; `tambas_wissen` nimmt das Feld `search` (und `suche` von 1.1.0).
Die Server-Anweisung (`wissen/instructions.txt`) geht in jeder Anfrage mit (opencode setzt sie als
`<mcp_instructions>` in den Systemtext); die Beschreibungen der Werkzeuge sieht das Modell nur mit
`codemode: false` am Server (im Manifest), sonst erst nach `search()` im Code-Modus. Showcase-Syntax
(`{ oj … }`, `DATE(x, YYYYMMDD)`) lehnt `tambas_query` mit Hinweis ab; die üblichen SQL-Fehler bekommen
einen Hinweis angehängt.

Antworten sind tabulatorgetrennt mit Zeilenzahl. Zahlen aus `DECIMAL` sind bis 15 gültige Stellen genau;
größere Werte stehen mit `≈` davor. SQL-Fehler (z. B. `SQL0104`) gehen an das Modell, damit es die
Abfrage verbessert.

## Auf die Geräte bringen

**Bank: `http://wpbsvr09:8790/mcp`** (im Manifest seit Beta 109). Vorerst ohne TLS, so entschieden am
11.12.2026: die Passwörter gehen bis dahin unverschlüsselt durch das Netz der Bank. Für HTTPS stellt die
Bank-IT ein Zertifikat für `wpbsvr09` aus (`dienst.tls_zertifikat`/`tls_schluessel`); dann im Manifest nur die
Adresse auf `https://` ändern und prüfen, dass opencode auf den Geräten der internen CA traut.


`tambas-konnektor.exe manifest` gibt aus, was in das Manifest von brain-setup gehört
(`setup/channels/<kanal>.json`): unter `config.settings` den MCP-Server `tambas` (Adresse, Köpfe mit
`{file:konnektor-zugang/tambas/…}`, ohne OAuth) und unter `faehigkeiten.connectors.tambas` den Eintrag
mit Stufe `ask` und den Feldern Benutzer und Passwort. Die Geräte legen die Dateien leer an; die Person
füllt sie in Brain Agent unter **Konnektoren → TAMBAS → Zugangsdaten**. Das Passwort zeigt das Fenster
danach nie wieder an. Der Eintrag bleibt im Manifest und nicht im Plugin `tambas/`: opencode 2.5.1 setzt
`{file:…}` nur in `opencode.json` ein, und brain-setup führt unter „Konnektoren“ nur die Server von dort
(geprüft am 12.12.2026, [`tambas/README.md`](../tambas/README.md)).

## Entwickeln

```sh
go test ./...        # mit einer erfundenen Datenbank, ohne ODBC
./build.sh           # Tests, dann dist/tambas-konnektor.exe (Windows x64), dieselben Dateien als ZIP, SHA256SUMS
go run . run --config konnektor.json   # auf dem Mac ohne ODBC-Treiber: nur Protokoll und Werkzeugliste
```

Der ODBC-Treiber (`github.com/alexbrainman/odbc`) ruft unter Windows `odbc32.dll` direkt auf (ohne cgo)
und kennt nur x86/x64; Windows auf ARM führt das x64-Programm emuliert aus. `wissen/` ist eine Kopie von
`tambas/skills/tambas/references/` – bei Änderungen dort mitziehen (ein Test prüft das).
