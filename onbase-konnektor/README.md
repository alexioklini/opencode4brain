# OnBase-Konnektor

OnBase (Hyland, Dokumentenarchiv und Workflow) als zentraler Konnektor für Brain Agent: ein Programm
(`onbase-konnektor.exe`) auf einem Windows-Server der Bank, das die Geräte über MCP (HTTP) erreichen.
Es liest die OnBase-Datenbank (SQL Server, Schema `hsi`) direkt, nur lesend: Dokumente und ihre
Stichwörter je Kunde, und **wie die Dokumente durch die Workflows gelaufen sind** (Verlauf je
Warteschlange, wer, wie lange, wo sie jetzt warten, Status eines Workflows).

Aufbau wie der [TAMBAS-Konnektor](../tambas-konnektor/README.md): Go, eine Datei ohne weitere Laufzeit,
installiert sich als Windows-Dienst, jede Person trägt in Brain Agent ihr eigenes SQL-Login ein
(**Konnektoren → OnBase → Zugangsdaten**), das Manifest bringt den Konnektor auf die Geräte.

Version: `VERSION` (1.0.0).

## Einrichten auf dem Windows-Server

Voraussetzungen: Windows Server (x64), **Microsoft ODBC Driver 17 oder 18 for SQL Server**, Zugang vom
Server zum SQL Server mit der OnBase-Datenbank, für jede Person (oder ein gemeinsames technisches
Konto) ein SQL-Login mit **nur `db_datareader`** auf der OnBase-Datenbank.

1. `onbase-konnektor.exe` (oder `onbase-konnektor-<Version>-windows-x64.zip`) auf den Server bringen,
   Prüfsumme mit `SHA256SUMS` vergleichen.
2. Als Administrator: `onbase-konnektor.exe install` – kopiert nach `C:\Program Files\OnBase-Konnektor\`,
   legt `C:\ProgramData\OnBase-Konnektor\konnektor.json` als Vorlage an, richtet den Dienst
   **OnBase-Konnektor** ein (automatischer Start, Neustart nach Fehler) und öffnet den Port in der
   Firewall (`--ohne-firewall` lässt das; `--konto BANK\svc-onbase$` für ein gMSA).
3. `konnektor.json` anpassen: vor allem `sql.server`, `sql.datenbank` und `onbase.kunden_keywords`
   (das Stichwort, das die Kundennummer trägt), dann prüfen – meldet sich einmal an, zählt Dokumente,
   Dokumenttypen, Workflows und die Werte der Kunden-Stichwörter:
   ```
   "C:\Program Files\OnBase-Konnektor\onbase-konnektor.exe" pruefe
   ```
4. `onbase-konnektor.exe start`, `status`. Protokoll: `C:\ProgramData\OnBase-Konnektor\onbase-konnektor.log`.
5. `onbase-konnektor.exe manifest` gibt den Eintrag für das Brain-Agent-Manifest aus.

Mit NSSM statt `install` wie beim TAMBAS-Konnektor (`run --config <Ordner>\konnektor.json`, Port 8791).
Schnelltest: `Invoke-RestMethod http://<Server>:8791/health`.

## Einstellungen (`konnektor.json`)

| Schlüssel | Bedeutung | Vorgabe |
|---|---|---|
| `sql.server`, `sql.port` | SQL Server mit der OnBase-Datenbank | –, 1433 |
| `sql.datenbank` | die OnBase-Datenbank | – |
| `sql.schema` | Schema der OnBase-Tabellen | `hsi` |
| `sql.treiber` | ODBC-Treiber | `ODBC Driver 18 for SQL Server` |
| `sql.verschluesseln`, `sql.zertifikat_vertrauen` | Verbindung verschlüsseln; Zertifikat ohne Prüfung trauen (ODBC 18 bei internem Zertifikat) | `true`, `false` |
| `sql.anmeldung` | `sql`: jede Person mit ihrem SQL-Login. `windows`: Konto des Dienstes für alle – dann ist `dienst.router` Pflicht | `sql` |
| `sql.anmelde_timeout`, `sql.abfrage_timeout` | Sekunden | 15, 120 |
| `onbase.kunden_keywords` | Stichwörter (Name wie in OnBase oder Nummer), die die Kundennummer tragen; eines genügt | – |
| `onbase.inhalte_lesen` | Dateien lesen (`onbase_document_text`, nur Textformate); das Dienstkonto braucht dann Leserechte auf die Freigaben der Disk Groups | `false` |
| `onbase.inhalt_max_bytes` | so viele Bytes einer Datei höchstens | 2 MB |
| `dienst.*` | wie beim TAMBAS-Konnektor (Host, Port, TLS, Router, öffentliche Adresse, Protokoll) | Port 8791 |
| `grenzen.zeilen`, `grenzen.zeilen_max` | Zeilen je Antwort | 200, 2000 |
| `grenzen.zellen_breite`, `grenzen.text_max` | Zeichen je Feld, je Dokumenttext | 200, 20000 |
| `grenzen.sperre_versuche`, `grenzen.sperre_sekunden` | nach so vielen abgelehnten Anmeldungen einer Person so lange Pause | 5, 300 |

## Werkzeuge für das Modell

| Werkzeug | Zweck |
|---|---|
| `onbase_guide` | Leitfaden: Schema (Dokumente, Stichwörter, Dateien, Workflow), Musterabfragen; mit dem Wissen der Bank, wenn der Build es hat |
| `onbase_customer_overview` | Dokumente eines Kunden je Dokumenttyp (Anzahl, ältestes/neuestes) |
| `onbase_customer_documents` | Dokumente eines Kunden, neueste zuerst (Typ, Zeitraum filterbar) |
| `onbase_customer_workflows` | Workflows der Dokumente eines Kunden: Status (offen/verlassen), aktuelle und letzte Warteschlange, Start, letzte Bewegung, Schritte |
| `onbase_search` | Dokumente nach beliebigem Stichwort (exakt, Anfang, enthält; Zahl, Datum) |
| `onbase_document` | ein Dokument: Daten, alle Stichwörter mit Werten, Dateien |
| `onbase_document_workflow` | Weg eines Dokuments durch Workflow: jede Warteschlange mit Ein-/Austritt, Benutzer, Stunden; optional das Workflow-Protokoll (Aktionen, Regeln, Tasks) |
| `onbase_workflows` | alle Workflows mit Warteschlangen, Dokumenten darin und letztem Eintrag |
| `onbase_workflow_status` | je Warteschlange: Dokumente jetzt, längste Wartezeit, Eingänge und mittlere Verweildauer seit einem Tag |
| `onbase_workflow_queue` | Dokumente, die jetzt in einem Workflow (einer Warteschlange, eines Kunden) warten, älteste zuerst |
| `onbase_doctypes`, `onbase_keywords` | Dokumenttypen, Stichwörter (je Dokumenttyp) |
| `onbase_tables`, `onbase_columns`, `onbase_query` | Erkunden und eine T-SQL-Abfrage (`SELECT`) |
| `onbase_document_text` | nur mit `onbase.inhalte_lesen`: Text einer Datei (txt, XML, HTML, Unity Forms) |

Findet eine Kundenabfrage nichts, steht unter der leeren Tabelle, was das heißt (ab 1.0.1): keine Dokumente zu dieser
Kundennummer, nur nicht mehr aktive, oder aktive, die nicht zur Abfrage passen. So sucht das Modell nicht auf anderen Wegen weiter.

Antworten sind tabulatorgetrennt mit Zeilenzahl. Ein offener Aufenthalt in einer Warteschlange hat in
`hsi.wflog` das Austrittsdatum 1964-01-01 (leeres Datum in OnBase): so erkennt der Konnektor, wo ein
Dokument jetzt wartet.

## Sicherheit

- **Nur lesen:** Verbindung mit `ApplicationIntent=ReadOnly`; die festen Werkzeuge übergeben Werte als
  ODBC-Parameter, Tabellennamen entstehen nur aus Nummern, die die Datenbank selbst liefert.
  `onbase_query`: eine Anweisung `SELECT`/`WITH`, höchstens 8000 Zeichen, kein `;`, keine Kommentare,
  kein `INTO`, `EXEC`, `OPENROWSET` … und nichts mit »password« (OnBase speichert Kennwort-Hashes in
  `useraccount`; diese Tabelle und `itemtypegroup` deshalb nur mit benannten Spalten, ohne `*`) und keine
  vierteiligen Namen (andere Server). Maßgeblich bleiben die Rechte des Logins: nur `db_datareader` vergeben.
- **Zeilen und Zeit:** höchstens `grenzen.zeilen_max` Zeilen je Antwort, Abfragen nach
  `sql.abfrage_timeout` Sekunden abgebrochen.
- **OnBase-Rechte gelten nicht:** der Konnektor liest die Datenbank, nicht über den OnBase-Client – die
  Dokumenttyp-Rechte der OnBase-Benutzer greifen nicht. Wer das Login hat, sieht alle Dokumente.
- **Passwörter** kommen im Kopf `X-OnBase-Password`, werden nur für die Anmeldung benutzt und nie
  gespeichert oder protokolliert. Ohne TLS gehen sie im Klartext durch das Netz.

## Das Wissen der Bank

Dokumenttypen, Stichwörter (welches die Kundennummer trägt), Workflows und ihre Bedeutung sind internes
Wissen der Bank und liegen **nicht** in diesem öffentlichen Repository: `build.sh` kopiert `bank.md`
(an `onbase_guide` angehängt) und optional `instructions.txt` aus `$ONBASE_WISSEN` (Vorgabe
`~/Documents/dev/onbase-wissen-privat`) nach `wissen/` (per `.gitignore` ausgeschlossen). Ohne sie
läuft der Konnektor mit dem allgemeinen Leitfaden [`guide.md`](guide.md). Mit dem Wissen wird die exe
nicht öffentlich veröffentlicht, sondern direkt an die Bank-IT gegeben.

## Entwickeln

```sh
go test ./...        # mit einer erfundenen Datenbank, ohne ODBC
./build.sh           # Tests, dann dist/onbase-konnektor.exe (Windows x64), ZIP, SHA256SUMS
```
