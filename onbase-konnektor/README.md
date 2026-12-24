# OnBase-Konnektor

OnBase (Hyland, Dokumentenarchiv und Workflow) als zentraler Konnektor für Brain Agent: ein Programm
(`onbase-konnektor.exe`) auf einem Windows-Server der Bank, das die Geräte über MCP (HTTP) erreichen.
Es liest die OnBase-Datenbank (SQL Server, Schema `hsi`) direkt, nur lesend: Dokumente und ihre
Stichwörter je Kunde, und **wie die Dokumente durch die Workflows gelaufen sind** (Verlauf je
Warteschlange, wer, wie lange, wo sie jetzt warten, Status eines Workflows).
Ab 1.1.0 bietet er dasselbe auf Wunsch auch als [REST-Schnittstelle](#rest-schnittstelle) an (Vorgabe aus).

Aufbau wie der [TAMBAS-Konnektor](../tambas-konnektor/README.md): Go, eine Datei ohne weitere Laufzeit,
installiert sich als Windows-Dienst, jede Person trägt in Brain Agent ihr eigenes SQL-Login ein
(**Konnektoren → OnBase → Zugangsdaten**), das Manifest bringt den Konnektor auf die Geräte.

Version: `VERSION` (1.5.0).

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
| `onbase.freie_abfragen` | `onbase_query`, `onbase_tables`, `onbase_columns` anbieten; diese drei Werkzeuge sind in der Vorgabe aus | `false` |
| `onbase.file-access` | `ja`: Dateien von Dokumenten holen (`onbase_document_file`, REST `…/content`); das Dienstkonto braucht dann Leserechte auf die Freigaben der Disk Groups. `nein`: nicht anbieten. `dummy`: Testbetrieb, siehe [Testbetrieb](#testbetrieb-ohne-zugriff-auf-die-dateien) | `nein` |
| `onbase.inhalte_lesen` | der frühere Schalter, gilt nur ohne `file-access`: `true` ist `ja` | `false` |
| `onbase.datei_max_bytes` | größte Datei, die herausgegeben wird; höchstens 100 MB je Dokument | 20 MB |
| `rest.aktiv` | die REST-Schnittstelle anbieten | `false` |
| `rest.aufrufe_pro_minute`, `rest.gleichzeitig` | REST-Aufrufe je Person und Minute; gleichzeitig über alle | 120, 8 |
| `dienst.*` | wie beim TAMBAS-Konnektor (Host, Port, TLS, Router, öffentliche Adresse, Protokoll) | Port 8791 |
| `zugriff.*` | wer was sieht, je Team, siehe [Zugriff je Team](#zugriff-je-team) | `aus` |
| `grenzen.zeilen`, `grenzen.zeilen_max` | Zeilen je Antwort | 200, 2000 |
| `grenzen.zellen_breite` | Zeichen je Feld | 200 |
| `grenzen.sperre_versuche`, `grenzen.sperre_sekunden` | nach so vielen abgelehnten Anmeldungen einer Person so lange Pause | 5, 300 |

## Werkzeuge für das Modell

| Werkzeug | Zweck |
|---|---|
| `onbase_guide` | Leitfaden: Schema (Dokumente, Stichwörter, Dateien, Workflow), Musterabfragen; mit dem Wissen der Bank, wenn der Build es hat |
| `onbase_customer_overview` | Dokumente eines Kunden je Dokumenttyp (Anzahl, ältestes/neuestes) |
| `onbase_customer_documents` | Dokumente eines Kunden (Typ, Zeitraum, Reihenfolge, Blättern mit `skip`; `show`: Stichwortwerte als Spalten) |
| `onbase_customer_workflows` | Workflows der Dokumente eines Kunden: Status (offen/verlassen), aktuelle und letzte Warteschlange, Start, letzte Bewegung, Schritte |
| `onbase_search` | Dokumente nach einem oder mehreren Stichwörtern (`also`), auch Bereiche (`value_to`) und Platzhalter, je Kunde, oder nach Typ und Zeitraum allein; `count`: nur zählen, mit `show` auch Summen, mit `per` je Wert eines Stichworts; `show`, `sort`, `skip` wie oben. Namen dürfen unvollständig sein, was nicht passt, wird mit den vorhandenen beantwortet |
| `onbase_document` | ein Dokument: Daten, alle Stichwörter mit Werten, zusammengehörige Sätze einer Stichwortgruppe, Dateien mit Zahl der Notizen, ältere Fassungen |
| `onbase_document_workflow` | Weg eines Dokuments durch Workflow: jede Warteschlange mit Ein-/Austritt, Benutzer, Stunden; optional das Workflow-Protokoll (Aktionen, Regeln, Tasks) |
| `onbase_workflows` | alle Workflows mit Warteschlangen, Dokumenten darin und letztem Eintrag |
| `onbase_workflow_status` | je Warteschlange: Dokumente jetzt, längste Wartezeit, Eingänge und mittlere Verweildauer seit einem Tag |
| `onbase_workflow_queue` | Dokumente, die jetzt in einem Workflow (einer Warteschlange, eines Kunden) warten, älteste zuerst, mit Zuständigem; `min_days`: seit mindestens so vielen Tagen |
| `onbase_doctypes`, `onbase_keywords` | Dokumenttypen, Stichwörter (je Dokumenttyp) |
| `onbase_tables`, `onbase_columns`, `onbase_query` | nur mit `onbase.freie_abfragen`: Erkunden und eine T-SQL-Abfrage (`SELECT`) |
| `onbase_document_file` | nur mit `onbase.file-access` `ja` oder `dummy`: holt die Datei eines Dokuments in den Chat, ältere Fassung mit `revision`. Gelesen wird sie in Brain Agent wie jedes andere Dokument, siehe [Dateien](#dateien) |

**Bis 1.0.2 waren die freien Abfragen immer an.** Wer sie weiter braucht, setzt `onbase.freie_abfragen` auf `true`. Gemessen (24.12.2026, drei Modelle, erfundene
Datenbank): ohne sie waren die Antworten gleich gut, und kein Modell erfand Tabellennamen.

Findet eine Kundenabfrage nichts, steht unter der leeren Tabelle, was das heißt (ab 1.0.1): keine Dokumente zu dieser
Kundennummer, nur nicht mehr aktive, oder aktive, die nicht zur Abfrage passen. So sucht das Modell nicht auf anderen Wegen weiter.

**Stichwortgruppen (ab 1.1.0):** Stichwörter einer Gruppe liegen in OnBase in eigenen Tabellen (`keygroupdata<n>`, `keyrecorddata<n>`).
Der Konnektor liest einmal je Stunde nach, welche es gibt, und sucht und zeigt ihre Werte mit; bis 1.0.2 fehlten sie. Ebenso gefunden
werden jetzt Stichwörter vom Datentyp 12 (Groß-/Kleinschreibung, zwei Tabellen).

**Zählung in Workflows (ab 1.4.0):** `hsi.wflog` behält offene Aufenthalte gelöschter und ausgelagerter Dokumente. Gezählt und gezeigt werden nur aktive Dokumente;
bis 1.3.0 waren »jetzt in der Warteschlange« und die längste Wartezeit deshalb oft viel zu hoch.

Antworten sind tabulatorgetrennt mit Zeilenzahl. Ein offener Aufenthalt in einer Warteschlange hat in
`hsi.wflog` das Austrittsdatum 1964-01-01 (leeres Datum in OnBase): so erkennt der Konnektor, wo ein
Dokument jetzt wartet.

## Dateien

Ab 1.2.0 liest der Konnektor Dokumente nicht mehr selbst (`onbase_document_text` ist entfallen), er **holt** sie nur. Text, Prüfung auf
personenbezogene Daten, Vorschau und Belege macht Brain Agent wie bei jedem anderen Dokument. Nur mit `onbase.file-access: ja`.

1. `onbase_document_file` (`document`, optional `revision`) liest die Dateien von der Disk Group in den Speicher. Die Antwort hat drei Zeilen: was es ist,
   der Satz `Only Brain Agent can fetch the file.` und
   `BRAIN-DATEI {"v":1,"dokument":…,"titel":"…","dateien":[{"token":"…","name":"….pdf","typ":"application/pdf","bytes":…,"seite":1}]}`.
2. Brain Agent holt jede Datei mit `GET /brain/datei` am selben Port, Token im Kopf `X-Brain-Datei`, legt sie in den Chat und setzt die Pfade an die Stelle
   der letzten beiden Zeilen. Das Modell sieht die Token nicht. Steht ein Proxy davor, muss er auch diesen Pfad weiterreichen.

- **Token:** 32 Zufallsbytes, einmal verwendbar, 120 Sekunden gültig. Falsch, abgelaufen, benutzt: immer 404. Nach 30 falschen in einer Minute wartet die Adresse
  bis zur nächsten (429). Schickt der Abruf auch `X-OnBase-User` oder den Nutzerschlüssel mit, müssen sie zu der Person gehören, die das Dokument geholt hat.
- **Speicher:** alle wartenden Dateien zusammen höchstens 200 MB, die ältesten gehen zuerst; ein Dokument höchstens 100 MB und 100 Dateien, mehr nennt die Antwort.
- **Seiten:** Mehrseitige Scans liegen in OnBase als einzelne Dateien und kommen so an. Gibt es eine Seite in mehreren Formaten, kommt nur das erste.
- **Art und Endung** bestimmt der Konnektor am Inhalt, den Namen am Titel des Dokuments.
- **Druckdateien** (COLD) enthalten oft die Dokumente vieler Kunden in einer Datei. Verweisen mehrere Dokumente auf dieselbe Datei, gibt der Konnektor sie
  nicht heraus, auch nicht über REST.

`onbase.inhalt_max_bytes` und `grenzen.text_max` haben keine Wirkung mehr; in vorhandenen Einstellungen dürfen sie stehen bleiben.

### Testbetrieb ohne Zugriff auf die Dateien

Mit `onbase.file-access: "dummy"` (ab 1.3.0) lässt sich der ganze Weg bis zur Antwort im Chat prüfen, ohne dass der Server die Ablage erreicht:

- Der Konnektor sucht das Dokument und den Pfad jeder Datei wirklich in der Datenbank und wendet alle Regeln an: Druckdateien mit mehreren Dokumenten und
  Dokumente ohne Pfad lehnt er ab wie im Echtbetrieb. **Die Ablage öffnet er nie.**
- Statt der Datei kommt eine mit frei erfundenem Inhalt in derselben Art: PDF, Word, Excel, Text, HTML, XML, Bild oder je Seite ein Scan-Bild.
  Was er nicht nachmachen kann, kommt als PDF. Der Name beginnt mit `DUMMY`, und die Antwort sagt, dass es nicht das echte Dokument ist.
- PDF, Word, Excel und Text nennen Dokumentnummer, Dateityp, Art des Pfads (Netzwerkpfad oder Laufwerksbuchstabe) und den Pfad ab der Ablage, **ohne Server
  und Freigabe**, denn das geht ans Modell. Der ganze Pfad steht nur im Protokoll auf dem Server (Zeilen mit `dummy:`).
- Der erfundene Vertrag: Erika Mustermann, 250.000,00 EUR, 4,25 %, 20 Jahre, 1.548,09 EUR im Monat, Kündigung mit drei Monaten Frist. Bei Scans steht das auf drei Seiten.
- Bei REST trägt die Antwort zusätzlich `X-Dummy: true`.

Nicht geprüft sind damit Netz, Rechte auf der Freigabe und ob die Dateien gepackt sind. `pruefe` zeigt bei jeder Einstellung die Ablagen aus der
Datenbank und die Art ihres Pfads, mit `ja` auch, ob sie erreichbar sind.

## Zugriff je Team

Ab 1.4.0. Der Konnektor fragt den LLM-Router (`dienst.router`), wer anfragt und in welchen Teams die Person ist, und zeigt nur, was diese Teams dürfen.

```json
"zugriff": {
  "modus": "protokoll",
  "teams": {
    "Kredit": { "onbase_gruppen": ["GRUPPE_KREDIT"] },
    "Service": { "dokumenttypen": ["Konto - *"], "workflows": ["Kontoeröffnung"] },
    "Archiv-Leitung": { "alles": true }
  }
}
```

- **`modus`:** `aus` (Vorgabe); `protokoll`: nichts gesperrt, das Protokoll nennt je Aufruf, wie viele Dokumenttypen und Workflows erlaubt wären; `pruefen`: gilt.
- **`onbase_gruppen`:** Das Team bekommt, was diese OnBase-Benutzergruppen dürfen, aus `usergroupconfig` (Dokumenttypen) und `userglc` (Workflows) gelesen.
  Eine Änderung in OnBase wirkt nach höchstens fünf Minuten. Hyland beschreibt diese Tabellen nicht: Vor `pruefen` an einigen Personen mit dem OnBase-Client vergleichen.
- **`dokumenttypen`, `workflows`:** Namen, `*` steht für beliebigen Text. Mehrere Teams und Angaben addieren sich.
- **`alles`:** ohne Grenze; `freie_abfragen` (nur zusammen mit `alles`) erlaubt dazu die SQL-Werkzeuge, wenn `onbase.freie_abfragen` an ist.
- **Sicherheits-Stichwörter** der Gruppen (`usergroupseckeys`, ab 1.5.0): »gleich« zeigt nur Dokumente mit dem Wert (mehrere Werte eines Stichworts: einer genügt),
  »ungleich« alle ohne den Wert, auch solche ohne Eintrag. Mehrere Gruppen schränken sich gegenseitig ein. Welche Zahl was bedeutet (0 gleich, 1 ungleich), ist eine Annahme:
  vor `pruefen` am OnBase-Client vergleichen. In Workflows gelten sie hier auch, in OnBase dort nicht.
- **Im Zweifel nichts:** kein zugeordnetes Team, eine unbekannte Gruppe, nicht lesbare Rechte oder ein Sicherheits-Stichwort, das der Konnektor nicht versteht, geben
  keinen Zugriff. Ein Dokument ohne Recht ist »nicht vorhanden«.
- **Grenzen:** Rechte einzelner Personen und einzelner Warteschlangen wertet der Konnektor nicht aus; der Leitfaden mit den Namen der Dokumenttypen ist für alle gleich.
- **Voraussetzung:** Das Manifest muss den Nutzerschlüssel mitschicken (`onbase-konnektor.exe manifest` mit gesetztem `dienst.router`). Ohne TLS geht er im Klartext durchs Netz.
  Solange das SQL-Login auf den Geräten liegt, kommt man damit auch am Konnektor vorbei an die Datenbank; danach ein Dienstkonto (`sql.anmeldung: windows`).

## REST-Schnittstelle

Für Programme, die OnBase lesen sollen: dieselben Daten wie über MCP, aus derselben Schicht (`source.go`), als JSON. Einschalten
mit `rest.aktiv: true`. Sie ist in Pfaden, Feldnamen und Fehlern **angelehnt an** die REST-Dienste, die OnBase selbst als Zusatz anbietet,
aber **nicht kompatibel** und nicht vom Hersteller. Ein Programm, das nur die gemeinsamen Teile nutzt, sollte sich mit wenig Aufwand
umstellen lassen; geprüft ist das nicht.

- **Beschreibung:** [`openapi.json`](openapi.json), auch unter `/onbase/core/openapi.json` und mit `onbase-konnektor.exe openapi`.
- **Anmeldung** wie bei MCP: `X-OnBase-User` und `X-OnBase-Password`, mit `dienst.router` (auch) `Authorization: Bearer <Nutzerschlüssel>`.
  Ohne Anmeldung antwortet kein Pfad. In der Adresse steht nie ein Geheimnis; unbekannte Parameter werden abgelehnt.
- **Grenzen:** 64 KB je Anfrage, `rest.aufrufe_pro_minute`, `rest.gleichzeitig`, `grenzen.zeilen_max`, `onbase.datei_max_bytes`, Zeitlimit wie bei MCP.
- **Kein SQL:** `onbase_query`, `onbase_tables` und `onbase_columns` haben hier keine Entsprechung.

| Pfad (`GET`, wo nichts steht) | Zweck |
|---|---|
| `/onbase/core/document-types`, `/{id}`, `/{id}/keyword-type-groups` | Dokumenttypen, ihre Stichwörter |
| `/onbase/core/document-type-groups`, `/{id}`, `/{id}/document-types` | Dokumenttypgruppen |
| `/onbase/core/keyword-types`, `/{id}`; `/onbase/core/keyword-type-groups`, `/{id}`, `/{id}/keyword-types` | Stichworttypen und -gruppen |
| `/onbase/core/file-types`, `/{id}` | Dateitypen |
| `POST /onbase/core/documents/queries`, dann `…/queries/{query}/results`, `/columns` | Suche |
| `…/queries/{query}/count`, `/workflows` | *Zusatz:* Treffer je Dokumenttyp oder (`keywordTypeId`) je Wert eines Stichworts zählen, mit Summen; ihre Workflows |
| `/onbase/core/documents?id=…`, `/{id}`, `/{id}/keywords`, `/{id}/revisions` | Dokumente |
| `/onbase/core/documents/{id}/revisions/{revision}/renditions`, `/{type}/content` | Dateien (`latest`, `default` wie im Vorbild) |
| `/onbase/workflow/life-cycles`, `/{id}`; `/onbase/workflow/queues`, `/{id}` | Workflows, Warteschlangen |
| `/onbase/workflow/life-cycles/{id}/status` | *Zusatz:* Rückstand und Verweildauer je Warteschlange |
| `POST /onbase/workflow/queues/{id}/work-items` | was jetzt in der Warteschlange ist |
| `/onbase/workflow/work-items/locations`, `/history` | wo ein Dokument ist, welchen Weg es nahm |
| `/onbase/workflow/work-items/actions` | *Zusatz:* Workflow-Protokoll |

Beispiel:

```sh
curl -s -X POST "$ADRESSE/onbase/core/documents/queries" -H "X-OnBase-User: $BENUTZER" -H "X-OnBase-Password: $PASSWORT" \
  -d '{"queryType":[{"type":"DocumentType","ids":["185"]}],"queryKeywordCollection":[{"typeId":"777","value":"100001"}]}'
# {"id":"5f0c…"}  →  GET …/onbase/core/documents/queries/5f0c…/results
```

Die Suche braucht wie im Vorbild zwei Aufrufe: So stehen Kundennummern und Namen im Inhalt der Anfrage und nie in einer Adresse, die
Proxys mitschreiben. Gemerkt wird nur die Anfrage (zehn Minuten, nur für den, der sie anlegte), gesucht wird beim Abholen.

**Abweichungen vom Vorbild:**

- Anmeldung ohne Identitätsdienst und Token, siehe oben. **Rechte aus OnBase gelten nicht**, siehe [Sicherheit](#sicherheit).
- Nur lesen; es fehlen Notizen (nur ihre Zahl), Sperren, gespeicherte Abfragen (`CustomQuery`), Autofill-Sätze, Währungsformate,
  Dokumentverlauf, Hochladen, Workflow-Aufgaben, Filter und Genehmigungsrollen.
- Suche: kein `NotEqual`, kein `To`, `And` und `Or` nicht gemischt, höchstens fünf Stichwortspalten. Eigene Felder `customerNumber`, `sort`, `skip`.
  Gibt es mehr Treffer, steht `moreItems: true` in der Antwort. Unbekannte Felder sind ein Fehler statt still zu entfallen.
- Datei: Mehrseitige Scans liegen als einzelne Dateien, `pages` zählt deshalb Dateien; keine Umwandlung, Verkleinerung, Teilbereiche (`Range`) oder ETags.
  Die Zahl steht in `X-Item-Count`. Gepackt oder verschlüsselt abgelegte Dateien ergeben 422.
- Warteschlange: immer alle Dokumente, nicht nur die des angemeldeten Benutzers; ohne Filter; andere Dinge als Dokumente fehlen.
- Stichwörter: `value` ohne formatierte Fassung und ohne `keywordGuid`; **maskierte Stichwörter kommen unmaskiert**.
  Bei Dokumenttypen stehen alle Stichwörter in einer Gruppe. `name` und `systemName` sind gleich, `Accept-Language` ändert nichts.

## Vorbilder und Grundlage

Welche Fähigkeiten sinnvoll sind, haben wir an Hylands eigenem [OnBase MCP Server 1.1](https://docs.hyland.com/r/Other/OnBase-MCP-Server/1.1/OnBase-MCP-Server/Overview/Tools-Exposed-to-MCP-Clients), den
REST-Diensten von OnBase und MCP-Servern für Alfresco abgelesen und nur übernommen, was mit der Datenbank belegbar geht. Tabellen und Spalten stammen aus Hylands öffentlichem
[Database Reporting Guide](https://docs.hyland.com/r/OnBase/Database-Reporting-Guide/Foundation-25.1/Database-Reporting-Guide/Database-Tables/ITEMDATA). Der Inhalt von Notizen, Mappen und
gespeicherten Abfragen steht dort nicht und fehlt deshalb.

## Sicherheit

- **Eine Stelle für Rechte:** `service.source` meldet an und bestimmt, was die Person sehen darf (`zugriff.go`); jede Abfrage der gemeinsamen Schicht trägt
  das mit, für MCP und REST (`rights.go`). Ohne `zugriff` sieht jeder, der sich anmelden kann, alles.

- **Nur lesen:** Verbindung mit `ApplicationIntent=ReadOnly`; die festen Werkzeuge übergeben Werte als
  ODBC-Parameter, Tabellennamen entstehen nur aus Nummern, die die Datenbank selbst liefert.
  `onbase_query`: eine Anweisung `SELECT`/`WITH`, höchstens 8000 Zeichen, kein `;`, keine Kommentare,
  kein `INTO`, `EXEC`, `OPENROWSET` … und nichts mit »password« (OnBase speichert Kennwort-Hashes in
  `useraccount`, Verbindungen mit Kennwort in `keywordset`; diese Tabellen, `itemtypegroup` und `lifecycle` deshalb nur mit benannten Spalten, ohne `*`) und keine
  vierteiligen Namen (andere Server). Maßgeblich bleiben die Rechte des Logins: nur `db_datareader` vergeben.
- **Zeilen und Zeit:** höchstens `grenzen.zeilen_max` Zeilen je Antwort, Abfragen nach
  `sql.abfrage_timeout` Sekunden abgebrochen.
- **OnBase-Rechte gelten nur über `zugriff`:** Der Konnektor liest die Datenbank, nicht über den OnBase-Client. Ist `zugriff` aus, sieht jeder mit
  dem Login alle Dokumente.
- **Passwörter** kommen im Kopf `X-OnBase-Password`, werden nur für die Anmeldung benutzt und nie
  gespeichert oder protokolliert. Ohne TLS gehen sie im Klartext durch das Netz.
- **Protokoll:** Person, Werkzeug oder Pfadmuster, Status, Dauer; bei REST keine Nummern, Suchwerte oder Fehlertexte der Datenbank.
- **Dateien** gehen nie durch das Modell, sondern mit einem Einmal-Schlüssel an Brain Agent, siehe [Dateien](#dateien).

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
