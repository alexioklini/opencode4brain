# Plan: Ansichten – Auswertungen, Antworten und Formulare aus dem LLM (Phase 4)

Stand 06.12.2026 · **umgesetzt und ausgerollt:** 4.S/4.Z (brain-setup 0.10.0), 4.0 Modelltest, 4.1–4.7 mit brain-setup 0.16.0, Plugin `ansichten` 1.0.0 (eigenes Plugin, Entscheidung 06.12.2026: Skill, Prüfung `ansichten.py`, Renderer) und Router 0.1.289. Ablauf und Abweichungen: `docs/plan-ansichten-umsetzung.md`. Offen: Windows nie probiert; zentrale Auswertungen und „Wenn etwas passiert“ mit Programm nicht gegen echten Runner bzw. echtes opencode probiert.
Ausgangspunkt für die weitere Umsetzung: brain-setup 0.14.0 (Manifest 44), Router 0.1.288, opencode 2.4.4,
Wiki 2.0.0, Plugin 0.17.0, PII-Dienst 1.5.6. Was sich seit 4.1 geändert hat und den Plan berührt:

- **0.12.0 – PII-Prüfung im Chat der App:** Die App folgt in Go dem Ereignisstrom des Hintergrunddienstes
  (`/api/event`, `pii_review.go`) und zeigt Dialoge im Fenster über dem Chat. Derselbe Strom trägt auch die
  Nachrichten – Grundlage für das Erkennen von Ansichten (Abschnitt „Ansichten im Chat“).
- **0.13.0 – Wissen 2.0:** Korpus und Wiki sind eine Art, die **Sammlung**: Speicherort plus Quellen mit Filtern,
  Originale werden nicht kopiert, Zusammenfassungen nur auf Wunsch mit Status je Datei (`ok`, `old`, `miss`,
  `none`), Sichtbarkeit „immer dabei“ oder „auf Anfrage“ und **Wissen je Chat** (`wiki.py chat`). Abschnitt
  „Wissen als Quelle“.
- **0.14.0 – Aussehen wie die Claude-App:** warme, ruhige Farben, Tinte statt Markenfarbe, Farbe nur für
  Zustände und Links, Systemschrift, Überschriften ohne Großbuchstaben, Symbole einfarbig in dünner Linie.
  Der Renderer folgt dem (Abschnitt „Renderer in der App“).
Grundlage: OpenUI-Recherche vom 03.12.2026 (thesysdev/openui, Klon nur gelesen).
Mockup aller Einsatzzwecke: `ansichten-mockup.html` im Hauptverzeichnis, im Browser öffnen. Seit 06.12.2026 im
Aussehen von 0.14.0 (Farben der App, Diagramme monochrom, Umschalter Automatisch/Hell/Dunkel oben links).
Auftrag 4.0 (erledigt): `docs/plan-ansichten-4.0.md`. Umsetzung 4.2–4.7 in Wellen mit Unteragenten:
`docs/plan-ansichten-umsetzung.md`. Nächster Schritt: Welle 1 (4.2, 4.4a, 4.6a).

## Ziel

Das LLM liefert statt Text eine **Ansicht** aus festen Bausteinen: Kennzahlen, Tabellen,
Diagramme, Filter, Formulare, Vergleiche, Abfragen. Ein **eigener Renderer** in der App stellt sie
dar. Format und Renderer werden an drei Stellen verwendet:

1. **Gespeicherte Ansicht (Auswertung):** erscheint in der App wie ein spezialisierter Agent,
   wird mit frischen Daten neu geladen und lässt sich teilen (lokal, Team, global, zentral).
2. **Antwort im Chat:** Das LLM antwortet mit einer Ansicht statt mit Fließtext.
3. **Formular mit Rückweg:** Eine Ansicht, die der Nutzer ausfüllt, korrigiert oder bestätigt;
   das Ergebnis geht als nächste Nachricht an das LLM (bei OpenUI `@ToAssistant`).

## Einsatzzwecke (im Mockup durchnummeriert)

| Nr. | Einsatzzweck | Stelle | Vorbild bei OpenUI |
|---|---|---|---|
| 1 | **Auswertung**: Kreditanträge mit Filtern, Kennzahlen gegen den vorigen Stand, frühere Stände | gespeichert | Dashboards, Qredence |
| 2 | **Antwort als Übersicht**: Fristen als Tabelle mit Ampel, Zeile anklicken fragt nach | Chat | GAIA, Commonly |
| 3 | **Analyse im Gespräch**: jede Frage ändert das Diagramm, Ergebnis als Auswertung speichern | Chat | Conversational analytics |
| 4 | **Rückfrage als Formular**: fehlende Angaben, vorausgefüllt aus der Akte | Rückweg | Booking-Assistent |
| 5 | **Bestätigen vor Aktion**: Liste der Schritte, einzeln abwählbar, dann „Ausführen“ | Rückweg | Booking-Assistent (Zusammenfassung vor der Buchung) |
| 6 | **Dokumentvergleich mit Fundstellen**: zwei Fassungen, Abweichungen markiert, Seite öffnen | Chat | Document comparison |
| 7 | **Daten korrigieren**: aus Unterlagen gelesene Werte, unsichere markiert, in der Tabelle ändern | Rückweg | EditableTable, Handsontable |
| 8 | **Rechner und geführter Ablauf**: rechnet sofort ohne LLM; Schritt-für-Schritt-Prüfung | Chat, gespeichert | prox |
| 9 | **Schulung**: Kurzfassung einer Richtlinie und Wissensabfrage mit Fundstellen | Chat, gespeichert | Learnify |
| 10 | **Brief mit Vorschau**: Felder ändern die Vorschau, als Word speichern | Rückweg | React Email |
| 11 | **Aktualisieren**: von Hand, regelmäßig, wenn etwas passiert, zentral; „Nur melden, wenn“ | gespeichert | – |
| 12 | **Lauf braucht dich**: ein automatischer Lauf endet mit einem Formular und wartet | Rückweg | – |

Nr. 1–10 sind Ausgaben des LLM und Gegenstand des Modelltests (4.0). Nr. 11 und 12 sind Abläufe
der App rund um diese Ausgaben.

Nicht vorgesehen: Betriebsansichten für die IT (gehört zu InfraScout), fremde Oberflächen von
MCP-Servern als HTML (widerspricht „kein HTML vom LLM“).

## Was wir von OpenUI übernehmen und was nicht

Übernommen werden die Ideen:

- Das LLM liefert **eine Beschreibung aus festen Bausteinen**, kein HTML, kein JavaScript.
  Unbekannte Bausteine werden verworfen.
- Der Teil des Skills, der die Bausteine beschreibt, wird **aus der Bausteinliste erzeugt**.
  Dadurch bleiben Skill und Renderer gleich.
- **Filter als Zustand** (`$`-Variablen bei OpenUI): Auswahl, Zeitraum und Suche wirken sofort
  auf alle Bausteine, die sie verwenden.
- **Eingebaute Rechenfunktionen** (Summe, Mittel, Anzahl, Gruppieren, Sortieren, Runden),
  rein und ohne Seiteneffekte.
- **Fehlercodes**, die das LLM in einer Reparaturschleife bekommt.
- **Gespeicherte Beschreibungen laufen weiter**: Neue Bausteine und Felder kommen dazu, alte
  werden nicht still umgedeutet.

Nicht übernommen wird:

- **das Paket selbst.**
  - Die fertigen Bausteine gibt es nur für React; das sind rund 900 KB gzip, dazu ein 0.x-Paket,
    das sich schnell ändert. Unser UI ist reines JavaScript ohne Build.
  - Das Kernpaket meldet sich beim npm-Install bei PostHog (nur per Opt-out abzuschalten).
  - Die Server- und Dashboard-Pakete brauchen die Thesys-Cloud.
- **`Query(tool, …)` aus dem Browser.** Bei OpenUI ruft die Seite selbst Werkzeuge auf. Bei uns
  holt **der Agentenlauf** die Daten (siehe unten). Damit gibt es keinen neuen Weg an
  Werkzeugen, Rechten und PII-Schutz vorbei. Außerdem hält sich das an die Regel „keine eigenen
  Werkzeuge“.

## Grundentscheidung: Eine Auswertung ist ein spezialisierter Agent

Eine Auswertung ist **ein Agent mit dem Ausgabetyp `board`**. Sie besteht aus zwei Teilen:

1. **Auftrag (Prompt) und Eingabefelder** wie bisher. Der Lauf holt die Daten mit den Mitteln,
   die opencode schon hat: Dateien im Arbeitsverzeichnis, Office/PDF über die Python-Umgebung,
   MCP-Server, Websuche und die Sammlungen aus „Wissen“. Am Ende schreibt er **eine Datendatei** (`daten.json`) nach dem
   Datenschema der Auswertung.
2. **Die Seite (`board`)**: die Bausteinbeschreibung, gespeichert in der Agentendefinition. Sie
   kennt nur benannte Datensätze und deren Spalten, keine Datenquellen.

Daraus folgt, dass alles Vorhandene ohne neuen Mechanismus mitkommt:

- Ausführungen: von Hand, regelmäßig, bei einem Ereignis
- Arbeitsverzeichnis
- Verlauf
- Entwurf, Live-Schalten und Versionen
- Einreichen, Prüfen und Freigeben
- zentrale Läufe auf Runnern; die Ergebnisse bleiben beim Runner und der Router vermittelt nur

**Frische Daten bedeuten einen neuen Lauf.** Jeder Lauf ist ein Datenstand im Verlauf. Die App
zeigt den neuesten Stand und kann zu einem früheren wechseln.

## Wissen als Quelle (seit Wiki 2.0.0)

Eine Sammlung liefert Dateien (immer) und Zusammenfassungen (auf Wunsch). Für Ansichten heißt das:

- **Welche Sammlungen ein Lauf sieht:** Ein Chat startet mit den Sammlungen „immer dabei“ und denen „auf
  Anfrage“ im Arbeitsordner; der Nutzer ändert das je Chat. Ein Lauf einer Auswertung soll nicht davon
  abhängen, was der Nutzer gerade eingestellt hat. Deshalb ist das Wissen eine **Einstellung der
  Auswertung** (entschieden am 06.12.2026), im Editor der App wählbar wie Name und Eingabefelder und vom
  LLM über die Definition setzbar:
  - **Sammlungen:** welche der Lauf braucht (Auswahl aus den Sammlungen, die der Ersteller sieht).
  - **Nur diese** (Vorgabe) oder **zusätzlich zu meinen**: Bei „nur diese“ sieht der Lauf genau die
    gewählten, bei jedem Nutzer gleich. Bei „zusätzlich zu meinen“ kommen die Vorbelegung des Nutzers
    (immer dabei, Arbeitsordner) dazu; die Ergebnisse können sich dann von Person zu Person unterscheiden.
  - In der Definition: `"knowledge": {"collections": ["Verträge"], "only": true}`. Ohne das Feld gilt die
    Vorbelegung wie in jedem Chat.
  - Beim Start setzt brain-setup das für die Sitzung des Laufs: `wiki.py chat --session <id> --reset`, dann
    die gewählten `--on`, bei „nur diese“ alle übrigen `--off`.
  - Fehlt eine gewählte Sammlung beim Nutzer (gelöscht, keine Rechte, Freigabe nicht erreichbar), schlägt der
    Lauf mit dieser Meldung fehl, statt still ohne sie zu rechnen.
- **Ohne LLM (`holen.py`):** Es gibt keine Sitzung; das Programm nennt die Sammlung ausdrücklich
  (`wiki.py files|search|grep --wiki <name> --json`).
- **Fundstelle (Nr. 6 und 9):** `source.doc` ist der Pfad des Originals, wie er in der Dateiliste der
  Sammlung steht (Originale bleiben an ihrem Ort, auch auf Freigaben). Ist die Quelle gerade nicht
  erreichbar, zeigt der Baustein den Namen ohne Öffnen. Gibt es eine Zusammenfassung mit Status `ok`, darf
  das LLM sie für die Kurzfassung nehmen, die Seitenzahl kommt aus der Textfassung des Originals.
- **Beispiel ohne LLM:** „Stand des Wissens“ – je Sammlung Dateien nach Status (`ok`, `old`, `miss`, `none`),
  nicht erreichbare Quellen, letzter Abgleich; Daten aus `wiki.py files --json` und `sources --json`. Ersetzt
  die frühere „Korpus-Statistik“ als Handtest.
- **Teilen:** Eine Auswertung für Team oder alle darf nur Sammlungen nennen, die die Zugewiesenen auch
  sehen (zentrale oder Team-Sammlungen). Eine private Sammlung meldet die Prüfung beim Einreichen; bei
  zentralen Läufen muss der Runner die Freigabe der Sammlung lesen können.
- **PII:** Sammlungen melden ihre Textfassungen vorab beim PII-Dienst an. Was ein Lauf daraus an das LLM gibt,
  ist damit schon bewertet; an der Datendatei ändert das nichts, sie bleibt mit echten Werten auf dem Gerät.

## Aktualisieren: Ausführungsarten und zwei Wege zu den Daten

**Ausführungsarten** wie bei jedem Agenten (Mockup Nr. 11):

- **Von Hand:** „Neu laden“.
- **Regelmäßig:** „In Abständen“ (alle x Minuten oder Stunden) oder „Zu festen Zeiten“, jeweils
  an gewählten Tagen.
- **Wenn etwas passiert:** z. B. eine neue Datei im Ordner oder eine neue Mail.
- **Zentral:** Der Verantwortliche legt den Zeitplan auf einem Runner fest; alle zugewiesenen
  Nutzer sehen denselben Stand.

Mehrere Ausführungen mit verschiedenen Werten sind möglich, z. B. eine je Filiale. Optional gibt
es **„Nur melden, wenn“**: eine Kennzahl, „über“ oder „unter“ und eine Grenze. Sonst läuft die
Auswertung still. Gemeldet wird über das Symbol in der Statusleiste und den Stand „gemeldet“.

**Zwei Wege, die Daten zu holen.** Der Nutzer sieht davon nichts, nur ein schneller oder
langsamer „Neu laden“.

1. **Mit LLM (Agentenlauf):** Der Auftrag holt die Daten und schreibt `daten.json`. Das ist
   flexibel, für Websuche, Sammlungen und unstrukturierte Unterlagen. Jeder Lauf kostet Tokens und
   Zeit.
2. **Ohne LLM (Programm):** Beim Erstellen schreibt das LLM ein kleines Python-Programm
   (`holen.py`, Python-Umgebung des Plugins), das die Datei schreibt. Jede Aktualisierung
   führt nur dieses Programm aus. Das ist schnell, kostet nichts und liefert jedes Mal gleich.
   - Das passt für feste Quellen: Excel/CSV im Arbeitsverzeichnis, Ordnerinhalte, Ausgaben von
     installierten Programmen.
   - Technisch ist es eine Automation mit Befehl
     (`brain-setup agents board-refresh <id>`) in der versteckten Sitzung
     „Brain-Agent: Automationen“, wie die vorhandenen Befehls-Automationen.
   - Das Programm gehört zur Definition (Feld `fetch`) und wird mit ihr eingereicht, geprüft
     und versioniert. Ein Verantwortlicher sieht es bei der Prüfung im Klartext.
   - Ausgeführt wird es mit Laufzeitgrenze (60 s) im Arbeitsverzeichnis und den Rechten des
     Nutzers, wie Python aus dem Chat. Scheitert es, versucht der nächste Lauf es wieder. Nach zwei Fehlschlägen in
     Folge holt ein Agentenlauf die Daten, wenn die Definition einen Auftrag hat. Er darf das
     Programm im Entwurf reparieren; live geht es erst nach erneutem Live-Schalten.

Der Skill sagt dem LLM, wann es Weg 2 wählt: Die Quelle ist fest, und die Daten lassen sich
ohne Verstehen von Text lesen.

**Formulare in Automationen (Mockup Nr. 12):** Ein regelmäßiger Lauf kann mit einer Ansicht mit
Rückweg enden, z. B. „Daten korrigieren“ oder „Bestätigen vor Aktion“. Er wartet dann auf den
Nutzer und macht nach dem Abschluss weiter.

## Updates während eines Laufs oder Formulars

Seit brain-setup 0.11.0 wartet ein Update nicht auf eine Pause: Es wird 5 Minuten vorher
angekündigt, laufende Chats werden abgebrochen, alles startet neu und die Chats werden danach
fortgesetzt. Für Ansichten heißt das:

- **Wartendes Formular:** Ansicht und eingegebene, noch nicht abgeschickte Werte liegen auf dem
  Gerät (je Sitzung und Nachricht), nicht nur im Fenster. Nach dem Neustart steht das Formular
  wieder unter „Braucht dich“, mit den Werten von vorher. Abgeschickte Formulare bleiben gesperrt.
- **Neu laden mit LLM:** Der abgebrochene Lauf wird wie jeder Chat fortgesetzt. Schreibt er
  danach eine gültige `daten.json`, zählt der Stand normal; sonst gilt er als fehlgeschlagen und
  der vorige Stand bleibt sichtbar.
- **Neu laden ohne LLM:** `holen.py` wird abgebrochen und nach dem Neustart einmal neu gestartet.
  Eine halb geschriebene Datei wird nie übernommen (erst in eine Zwischendatei, dann umbenennen).
- **Zentrale Läufe** auf Runnern folgen derselben Regel; die Wiederaufnahme nach dem Neustart
  ist ohnehin offen (siehe Agentenplan) und gehört in 4.6.
- **Tests:** Update während eines wartenden Formulars, eines Laufs mit LLM und eines Programms.

## Chatliste: Läufe nicht bei jedem Mal als Chat

Heute bekommt jeder Agentenlauf einen eigenen Chat in der Liste; ausgeblendet werden nur die
Einrichtungs-Chats (`metadata.setup`, `chat.go`). Eine Auswertung, die stündlich läuft, würde die
Liste füllen. Deshalb gilt:

- **Ohne LLM:** Es entsteht kein Chat.
- **Mit LLM:** Der Chat trägt `metadata.view: true` und ist in der Liste ausgeblendet. Ist der
  Stand übernommen, wird er archiviert. Zu sehen ist der Lauf nur unter „Frühere Stände“ und im
  Verlauf.
- **In der Liste erscheint ein Lauf nur, wenn**
  - er **dich braucht**: Er wartet mit einem Formular, eine Freigabe oder eine Rückfrage ist
    offen. Dann steht er unter „Braucht dich“ und verschwindet nach dem Abschluss wieder.
  - du **„Im Chat nachfragen“** wählst. Dann bleibt er in der Liste, weil du ihn geöffnet hast.
- **Fehlgeschlagene Läufe** erscheinen in der Auswertung als „Letzter Fehler“ und im Verlauf,
  nicht als Chat.
- **Dieselbe Regel für gewöhnliche Agenten** mit „Regelmäßig“ oder „Wenn etwas passiert“, als
  eigener kleiner Schritt (4.3b): Das Ergebnis steht im Verlauf, ein Chat nur bei Bedarf.
  Agenten von Hand bleiben wie heute als Chat.

## Teilen

Auswertungen sind Agenten und werden geteilt wie Agenten: lokal → einreichen → Team oder global
(Freigabe durch Verantwortliche) → optional zentral. Bei der Prüfung sieht der Verantwortliche
zusätzlich die Vorschau der Seite und das Programm zum Datenholen.

- **Lokal ausgeführt:** Jeder holt die Daten mit seinen eigenen Rechten und sieht seine eigenen
  Zahlen.
- **Zentral ausgeführt:** Ein Stand für alle Zugewiesenen; die Daten bleiben beim Runner.
- **Ansichten im Chat** werden nicht geteilt. Teilbar sind sie erst nach „Als Auswertung
  speichern“.
- **Kein Teilen eines Stands** über den Router, denn er bleibt inhaltsfrei. Stattdessen
  „Herunterladen“ (Excel, PDF) oder eine zentrale Auswertung.

**Neu: mit einzelnen Kollegen teilen, ohne Freigabe** (entschieden am 03.12.2026). Das gilt
für alle lokalen Agenten, nicht nur für Auswertungen.

- In der App gibt es bei einem eigenen Agenten **„Teilen mit …“** mit einer Personenauswahl
  (Name, Team). Mit einer Personenauswahl sind auch mehrere Empfänger möglich.
- Der Router nimmt **die Definition** entgegen (wie beim Einreichen, also keine Laufdaten) und
  legt sie dem Empfänger bereit:
  - `POST /v1/agents/share {definition, user_ids, note}`
  - `GET /v1/agents/shared`
  - `POST /v1/agents/shared/{id}/accept|decline`
  - Bereitgestellte Definitionen verfallen nach 30 Tagen.
- Beim Empfänger erscheint unter Agenten der Reiter **„Geteilt mit dir“**: Name, von wem,
  Notiz. Die Knöpfe sind „Ansehen“, „Übernehmen“ und „Ablehnen“.
- „Übernehmen“ legt eine **eigene Kopie** als lokalen Agenten an (`from: shared:<user>`).
  - Er ist zunächst Entwurf. Der Empfänger kann ihn testen und schaltet ihn selbst live.
  - Er folgt dem Original nicht. Teilt der Absender eine neue Fassung, erscheint sie wieder
    unter „Geteilt mit dir“ und ersetzt nach „Übernehmen“ den Entwurf.
- Ausführungen, Zeitpläne und Arbeitsverzeichnis werden **nicht** mitgeteilt; der Empfänger
  legt sie selbst an.
- Der Router protokolliert das Teilen: wer, an wen, welcher Agent. Der Inhalt landet nicht im
  Protokoll.
- Teilen ist auch über die CLI möglich (`agents local share <id> --to <name>`), damit das LLM es
  im Chat auf Wunsch erledigen kann.

**Zuweisen in der App (Schritt 4.Z):** Verantwortliche weisen in der App zusätzliche Personen
und Testnutzer für die Agenten ihres Bereichs zu. Bisher ging das nur in der Router-Oberfläche.

## Format der Seite

**JSON statt OpenUI Lang.**

- JSON ist mit den kleinen Modellen hinter dem Router (Qwen, Mistral) vermutlich robuster als
  Argumente nach Position.
- JSON lässt sich in Go ohne eigenen Parser prüfen.
- Die Tokenkosten spielen kaum eine Rolle, weil eine Seite einmal erzeugt wird und danach nur
  noch Daten kommen.

Schritt 4.0 hat die Annahme bestätigt (`docs/plan-ansichten-4.0-ergebnis.md`). Abweichend von der Skizze trägt
jeder Baustein ein Feld `"type"` (`{"type": "kpi", "label": …, "value": …}`); der Bausteinname als erster Schlüssel
war für die Modelle fehleranfällig.

Skizze:

```json
{
  "board": 1,
  "title": "Kreditanträge {{monat}}",
  "data": {
    "antraege": {"columns": {"filiale": "text", "betrag": "money", "eingang": "date", "status": "text"}}
  },
  "filters": [
    {"id": "filiale", "label": "Filiale", "type": "choice", "from": "antraege.filiale"},
    {"id": "zeitraum", "label": "Zeitraum", "type": "daterange", "on": "antraege.eingang"}
  ],
  "layout": [
    {"row": [
      {"kpi": "Anträge", "value": "count(antraege)"},
      {"kpi": "Volumen", "value": "sum(antraege.betrag)", "format": "money"},
      {"kpi": "Offen", "value": "count(antraege, status = 'offen')", "tone": "warn"}
    ]},
    {"chart": "bar", "title": "Volumen je Filiale", "x": "antraege.filiale", "y": "sum(betrag)"},
    {"table": "antraege", "columns": ["eingang", "filiale", "betrag", "status"], "sort": "-eingang"},
    {"text": "Auffälligkeiten", "from": "notizen"}
  ]
}
```

**Bausteine der ersten Fassung:**

| Gruppe | Bausteine |
|---|---|
| Aufbau | Reihe, Raster, Abschnitt (mit Titel), Reiter |
| Zahlen | Kennzahl (mit Vergleich zum vorigen Lauf), Ampel |
| Daten | Tabelle (sortierbar, mit Summenzeile), Liste |
| Diagramme | Balken, gestapelte Balken, Linie, Fläche, Ring |
| Text | Text mit einfachem Markdown, ohne HTML und ohne Bilder |
| Filter | Auswahl, Zeitraum, Suche |
| Eingaben (für den Rückweg) | Textfeld, Zahl, Datum, Auswahl, Ankreuzen, Schieberegler, bearbeitbare Tabelle (mit markierten Zellen und Hinweis), Schrittfolge |
| Abschluss (für den Rückweg) | Knöpfe „Weiter“, „Ausführen“, „Ändern“, „Übernehmen“ (Beschriftung frei), Schrittliste zum Abwählen |
| Inhalte | Fundstelle (Dokument und Seite, öffnet die Datei), Gegenüberstellung mit markierten Abweichungen, Frage mit Antworten und Auflösung, Briefvorschau mit Platzhaltern |

**Rechnen ohne LLM:** Ein Rechner (Nr. 8) braucht Formeln, die bei jeder Eingabe neu
ausgewertet werden. Dazu kommen zu den Ausdrücken `rate` (Annuität), `pow`, `if` und Bezüge
auf Eingabefelder (`$betrag`). Mehr wird es nicht; was mehr braucht, rechnet das LLM in Python
und liefert Daten.

**Ausdrücke:**
- erlaubt sind nur `count`, `sum`, `avg`, `min`, `max`, `group`, `round`, `share`, Vergleiche,
  `and` und `or`;
- es gibt weder Variablen noch Schleifen noch freien Code;
- Go und JavaScript werten Ausdrücke mit derselben kleinen Grammatik aus;
- dieselben Testfälle laufen auf beiden Seiten.

**Datentypen:** `text`, `number`, `money`, `percent`, `date`, `datetime`, `bool`. Formatiert
wird immer deutsch (Tausenderpunkt, Komma, `TT.MM.JJJJ`).

**Grenzen:**
- Seite höchstens 64 KB;
- Datendatei höchstens 5 MB und 50.000 Zeilen je Datensatz;
- höchstens 40 Bausteine.

## Ansichten im Chat und der Rückweg

**Wie das LLM eine Ansicht im Chat liefert:** als Codeblock mit der Sprache `brain-ansicht` in
seiner Antwort. Die Daten stehen bei Chat-Ansichten im Block selbst; das sind höchstens 200 KB,
sonst schreibt das LLM eine Datei und verweist darauf. Dafür braucht es kein Werkzeug, und der
Block kommt im Strom der Antwort mit.

**Wie die App sie darstellt:** Der Chat rechts im Fenster ist die Oberfläche von opencode, die
`chat_proxy.go` mit `embed.js` ausliefert. Daraus ergeben sich zwei Wege:

- **A – im Chat ersetzen:** `embed.js` sucht beim Eintreffen von Nachrichten (MutationObserver)
  nach `brain-ansicht`-Blöcken, lädt `board.js` in den Rahmen und setzt die Ansicht an die Stelle
  des Blocks. Das sieht aus wie im Mockup, hängt aber am inneren Aufbau der opencode-Oberfläche.
  Jedes opencode-Update kann es brechen.
- **B – neben dem Chat:** `embed.js` meldet nur „Nachricht X enthält Ansicht Y“ an das Fenster
  (wie heute die Route). Die App zeigt die Ansicht in einer Leiste rechts neben dem Chat, im
  Chat bleibt eine kurze Zeile „Ansicht: Fristen der nächsten Wochen“. Das ist robust, weil
  `board.js` im Fenster der App läuft und nicht im fremden Rahmen.

**Erkennen über den Ereignisstrom (neu seit 0.12.0):** Die App liest den Ereignisstrom des
Hintergrunddienstes schon für die PII-Prüfung. Dieselbe Verbindung meldet jede Änderung an einer Nachricht.
brain-setup erkennt daran einen vollständigen `brain-ansicht`-Block, prüft ihn in Go (`checkBoard`) und
schickt die geprüfte Seite an das Fenster. Damit gilt:

- Ob ein Block fertig und gültig ist, entscheidet Go, nicht das DOM. Eine ungültige Ansicht erscheint im
  Chat als Block wie bisher, mit dem Hinweis „Kann nicht angezeigt werden“.
- Weg B braucht `embed.js` gar nicht mehr; Weg A nutzt das DOM nur noch, um die Stelle des Blocks zu finden.
- Ändert ein opencode-Update den Aufbau der Oberfläche, fällt nur das Ersetzen an Ort und Stelle aus;
  die Leiste daneben (B) bleibt.

**Ergebnis 4.0:** A trägt mit opencode 2.4.3 und 2.4.4 (Block bleibt beim Streamen derselbe Knoten, der Ersatz
wird nicht überschrieben, nach Neuladen und Sitzungswechsel wiedergefunden). **A wird gebaut, B bleibt Rückfall.**
Ursprünglicher Vorschlag war: zuerst **B** bauen und A in 4.0 an der aktuellen opencode-Fassung ausprobieren.
Hält A die Updates von 2.4.x aus, kommt es danach dazu. B bleibt dann als Rückfall, wenn A den
Block nicht findet.

**Der Rückweg:** Ein Abschlussknopf schickt die Werte über `POST /api/session/{id}/prompt`
(dieselbe Schnittstelle wie „Agent starten“) als Nachricht des Nutzers an die Sitzung. Das
Format ist für den Nutzer lesbar, z. B. „Kunde: Steiner KG · Betrag: 250.000 · Laufzeit:
36 Monate“. Für das LLM hängt ein Anhang mit den Werten als JSON und dem Namen der Ansicht daran.
Nach dem Absenden sind die Felder gesperrt, damit nichts zweimal geschickt wird.
Die Nachricht geht wie jede andere durch den PII-Schutz: Stehen neue Werte darin, erscheint vor dem
Absenden an das Modell die PII-Prüfung im Fenster (seit 0.12.0). Das Formular wartet so lange und zeigt
„wird gesendet“.

**PII in Ansichten:** Das Modell sieht Platzhalter; die Antwort wird während des Einlaufens
zurückübersetzt, eine Ansicht im Chat zeigt also echte Werte. Schreibt das Modell einen Platzhalter
nicht zeichengenau ab, bleibt er stehen (`[[PERSON_1]]`). `board-check` meldet solche Reste als
`pii-placeholder`, damit das LLM sie in der Reparaturrunde korrigiert (Ergänzung in 4.4).

**Bestätigen vor einer Aktion (Nr. 5)** ist kein Ersatz für die Freigaben von opencode. Die
Rechte der Werkzeuge gelten weiter; die Ansicht macht nur sichtbar, was als Nächstes passiert.

**Aus dem Chat speichern:** „Als Auswertung speichern“ macht aus einer Chat-Ansicht einen
lokalen Agenten mit Ausgabetyp `board`. Den Auftrag, der die Daten holt, schreibt das LLM dazu,
weil es weiß, woher sie kamen. Danach läuft alles wie bei Nr. 1.

## Renderer in der App

- Eine neue Datei `ui/board.js` (Vanilla JS) mit der Funktion `drawBoard(el, board, data, state)`.
  Sie erzeugt DOM-Knoten und SVG, ohne `innerHTML` mit fremdem Text.
- **Diagramme mit eigenem SVG** statt Vega-Lite. Für fünf Diagrammarten reichen geschätzt
  600–800 Zeilen. Sie passen zum Stil der App, und es kommt keine Abhängigkeit dazu.
  Achsen, Beschriftung und Tooltip sind einheitlich, hell und dunkel.
- **Aussehen wie die App seit 0.14.0:** dieselben Variablen aus `app.css` (Tinte `--brand`, `--muted`,
  `--ok`/`--warn`/`--err`, `--link`), Systemschrift, Überschriften ohne Großbuchstaben, keine farbigen
  Kacheln, Symbole einfarbig in dünner Linie. Farbe trägt nur Bedeutung: `tone` (Ampel, Kennzahl, Spalten
  vom Typ `tone`) und Verweise.
  - **Neues Aussehen (Betreiber, 25.12.2026, ersetzt »monochrom«):** Diagramme, Regler und gewählte Filter in der
    Akzentfarbe des Themes (`--chart` in `setup/ui/themes.css`; Brain nimmt das Petrol `#0f8b8d` der Dokumente und Grafiken, Klar und
    Graphit ihre Linkfarbe),
    fünf Abstufungen davon; Flächen mit Verlauf, Kurven geglättet, ohne über die Werte hinauszuschwingen; Kennzahlen
    größer (sie folgen der Breite ihrer Karte), mit `tone` getönt, ein Anteil am Ganzen (`count(…) / count(…) * 100`)
    mit Strichskala; Diagramme wachsen beim ersten Anzeigen einmal (nicht beim Drucken und nicht bei »Bewegung
    reduzieren«). Tabellen bleiben dicht. Vorbild nur im Stil: Fluvy (GPL, kein Code übernommen).
  - **Diagramme monochrom** (entschieden 06.12.2026, bis Ansichten 1.1.8, neu ab 1.2.0): eine Reihe in Tinte; mehrere Reihen, Ring-Segmente und
    gestapelte Balken in fünf Abstufungen von Tinte bis Hellgrau (abwechselnd dunkel/hell, gestapelte Teile
    mit schmaler Trennlinie), Linien zusätzlich durchgezogen, gestrichelt, gepunktet. Höchstens fünf Reihen,
    der Rest als „Weitere“. Auch Diagramme nach Status bleiben monochrom; farbig sind nur Spalten vom Typ
    `tone`, Kennzahlen mit `tone` und die Ampel.
  - Hell und dunkel über `data-scheme` wie das Fenster; im Chat (Weg A) gelten dieselben Werte, weil
    `embed.css` die Variablen der opencode-Oberfläche auf die der App setzt.
  - Die Bausteine kommen in eine eigene Datei `ui/board.css`, die Fenster und Chat laden.
- Filter sind lokaler Zustand je Auswertung und bleiben beim Wiederöffnen erhalten.
- **Fehler bleiben klein:** Ein Baustein, der nicht dargestellt werden kann, zeigt an seiner
  Stelle „Kann nicht angezeigt werden“. Der Rest der Seite bleibt.
- Keine externen Bilder, Schriften oder Links. Erlaubt sind nur Verweise auf Dateien des Laufs,
  die über die vorhandene Ergebnisanzeige geöffnet werden.
- „Im Chat nachfragen“ (bei OpenUI `@ToAssistant`) öffnet einen Chat mit dem Lauf und dem
  gerade gefilterten Ausschnitt als Kontext.
- Herunterladen: Tabelle als Excel über die vorhandene Python-Umgebung, Seite als PDF über den
  Druckdialog des Fensters.

## Prüfung in Go

- In `board.go` prüft `checkBoard(board)`: Bausteine, Felder, Ausdrücke, Bezüge auf Datensätze
  und Spalten sowie Grenzen. Fehler kommen als Liste mit Code und Stelle zurück, z. B.
  `unknown-column antraege.betrg (layout[1].y)`.
- `checkBoardData(board, data)` prüft nach jedem Lauf: Datensätze vorhanden, Typen stimmen,
  Grenzen eingehalten. Ein Lauf mit kaputten Daten gilt als **fehlgeschlagen**. Der Grund steht
  in der Karte „Letzter Fehler“, die das vom Lauf gelieferte Problem in Alltagssprache nennt.
- Dieselben Testfälle (`setup/testdata/boards/*.json` samt erwarteter Fehler) laufen in Go und
  über einen kleinen Node-Test für `board.js`.

**Umgesetzt in 4.1 (05.12.2026, `setup/board.go`, `board_test.go`):**

- Bausteinliste wie im Modelltest (23 Bausteine), daraus der Text von `agents local board-schema`.
  `agents local board-check <datei|-> [--data <daten.json>]` nimmt JSON oder eine ganze Antwort mit
  `brain-ansicht`-Block; Fehler als Liste `code detail (stelle)`, Exitcode 1.
- Ergänzungen aus 4.0: `type` darf in `filters` (und in `tabs`, `steps`, `buttons`) fehlen; Diagramm ohne
  `agg` rechnet `sum` mit `y`, sonst `count` (`min`/`max`/`avg` ohne `y` ist ein Fehler); Datentyp `month`;
  Spalten mit oder ohne Datensatz – ohne Datensatz nimmt der Prüfer den des Bausteins oder den einzigen,
  der die Spalte hat (sonst `ambiguous-column`).
- Abweichungen vom Plan, aus den Rohdaten von 4.0: Filter dürfen auch im `layout` stehen (Rhapsody
  macht das; derselbe Filter in `filters` und `layout` zählt einmal). `ds.spalte` außerhalb einer
  Funktion ist der Wert der ersten Zeile (Stammdaten mit einer Zeile, z. B. Kundenname). Spaltennamen
  dürfen mit Ziffern beginnen (`2025`). `group` entfällt bei den Ausdrücken; das Gruppieren macht das
  Diagramm über `x`.
- Neue Prüfungen: doppelte ids, `choice` ohne `options`, `slider` ohne `min`/`max`, Quiz-Antwort außerhalb
  der Liste, Datum, das es nicht gibt, Text nach dem JSON, Datensatz statt Wert (`dataset-outside-aggregate`).
- Grenzen: Seite ohne Datenzeilen 64 KB, mit Zeilen im Block 200 KB; Datendatei 5 MB und 50.000 Zeilen je
  Datensatz; 40 Bausteine.
- Auswerten in Go (`evalBoardExpr`): leere Summe 0, Mittel/Min/Max ohne Werte und Division durch 0 ergeben
  „kein Wert“; `round` rundet halb weg von 0 (board.js darf nicht `Math.round` nehmen); Text, der eine Zahl
  ist, zählt als Zahl; `+` mit Text verkettet; `min`/`max` gehen auch über Datumsspalten.
- Testfälle: 20 echte gültige Antworten von Rhapsody und Canto aus 4.0 (`testdata/boards/valid`), 44
  Fehlerfälle (`invalid.json`), Datendatei (`data.json`), 50 Ausdrücke mit Ergebnis (`expressions.json`, für
  board.js wiederverwenden).
- Gegenprobe mit den Rohdaten aus 4.0 (332 JSON-Antworten): gültig beim ersten Mal Rhapsody 96 % (wie das
  Testskript), Canto 90 % (Testskript 80 %, der Unterschied sind die Ergänzungen oben). Wo nur Go Fehler
  meldet, sind es echte (doppelte ids bei Ballad, `max` ohne Spalte).

## Erstellen und Ändern über das LLM

Auch hier gilt die Regel: keine Plugin-Werkzeuge, sondern Skill plus Programm.

- **Skill `brain-ansichten`**, wie `brain-agenten` mit `__PROGRAM__` ins Konfigurationsverzeichnis
  geschrieben. Er erklärt das Format kurz und sagt, wann eine Ansicht besser ist als Text:
  Vergleiche, Zahlen in Mengen, fehlende Angaben, Aktionen mit mehreren Schritten, Entwürfe. Er
  sagt auch, wann nicht: kurze Antworten und Erklärungen bleiben Text. Die Bausteinliste erzeugt der Befehl
  `agents local board-schema`, damit der Skill klein bleibt.
- **Neue CLI-Befehle:**
  - `agents local board-schema`: Bausteine, Ausdrücke, Grenzen;
  - `agents local board-check <datei>`: Fehlerliste wie oben, Exitcode ungleich 0 bei Fehlern;
  - `agents local board-preview <id> [--data <datei>]`: zeigt die Seite in der App, ohne live zu
    schalten.

  Gespeichert wird weiter mit `agents local save`; `board` ist ein Feld der Definition.
- **Ablauf im Chat:**
  1. Das LLM fragt nach Zweck und Daten.
  2. Es schreibt Auftrag und Seite.
  3. Mit `board-check` repariert es Fehler, höchstens drei Runden.
  4. Mit `agents local test` macht es einen Testlauf mit echten Daten.
  5. Es zeigt die Vorschau.

  Ändern läuft genauso über Patches am gespeicherten Entwurf.
- In der App gibt es **keinen Bausteineditor**. Der Editor zeigt die Vorschau und den Knopf
  „Im Chat ändern“. Name, Beschreibung, Symbol und Eingabefelder bleiben wie bisher in der App
  bearbeitbar.

## Oberfläche (Endnutzer, ohne Jargon)

Wie es aussehen soll, zeigt `ansichten-mockup.html`. Die gestrichelten Hinweise oben im Mockup
sind nur für die Besprechung und kommen nicht in die App.

- Ein Menüpunkt **„Auswertungen“** links, mit denselben Reitern wie die Agenten: Alle, Eigene,
  Team, Für alle, Zentral.
- Eine Kachel zeigt Symbol, Name und den Stand der Daten („Stand 03.12., 08:00“). Ein Klick
  öffnet die Seite.
- Auf der Seite sind oben die Filter, rechts die Knöpfe „Neu laden“ (startet einen Lauf, bei
  zentralen Auswertungen nur für Verantwortliche) und „Frühere Stände“.
- Bei Auswertungen mit Eingabefeldern fragt „Neu laden“ wie bisher nach den Werten.
- **Pflicht vor jedem Release** (Brain-Agent-App und Router-Oberfläche): alle neuen und geänderten
  Texte auf Interna, Fachbegriffe und unnötige Beschreibungen prüfen. Keine Unterzeilen, keine
  Hinweissätze über Abläufe, keine erklärenden Toasts; nur Bezeichnung, Wert, kurze Bestätigung
  und Fehlermeldung. Ohne diese Prüfung kein Release.
- Das Mockup zeigt Inhalte und Aufbau, nicht die endgültigen Texte. Auch seine Texte werden
  bei der Umsetzung nach dieser Regel gekürzt.

## Router

Der Router bleibt inhaltsfrei. Nötig sind:

- `router/agents.py`: Ausgabetyp `board` zulassen und das Feld `board` speichern. Er prüft nur
  Größe und `board: 1`; die Fachprüfung macht brain-setup beim Einreichen und Freigeben.
- Vertrag `docs/agents-contract.md` v2.1: Feld `board`, Ausgabetyp `board`, Datendatei als
  Ergebnis eines zentralen Laufs (über den vorhandenen Ergebnisabruf beim Runner).
- Router-GUI: In der Agentenliste erscheint die Auswertung als Typ, sonst ändert sich nichts.

## Schritte

| Schritt | Inhalt | Wo | Aufwand (geschätzt) |
|---|---|---|---|
| 4.0 | **Modelltest:** die Einsatzzwecke 1–10 als Aufgaben mit den Modellen des Routers, JSON gegen OpenUI Lang; gemessen werden gültig beim ersten Mal und nach der Reparatur, außerdem ob das LLM von selbst merkt, wann eine Ansicht passt. **Dazu** Weg A (im Chat ersetzen) an opencode 2.4.3 ausprobieren | Skript in `tools/`, über den Router | 1–2 Tage |
| 4.1 | Format, `board.go` (Prüfung und Ausdrücke), Testfälle, `board-schema`/`board-check` – **erledigt 05.12.2026** | brain-setup | 2–3 Tage |
| 4.2 | Renderer `ui/board.js` und `ui/board.css` mit Bausteinen, SVG-Diagrammen und Filtern im Aussehen von 0.14.0 (Vorlage: das Mockup); Vorschau; Ausdrücke gegen `testdata/boards/expressions.json` | brain-setup | 3–4 Tage |
| 4.3 | Ausgabetyp `board` im Lauf: Datendatei prüfen, im Verlauf ablegen, Menüpunkt „Auswertungen“, frühere Stände, Vergleich der Kennzahlen; Einstellung „Wissen“ der Auswertung (Sammlungen, nur diese / zusätzlich) im Editor und im Lauf | brain-setup | 2 Tage |
| 4.3a | Aktualisieren ohne LLM: Feld `fetch`, `board-refresh`, Befehls-Automation, Grenzen, Rückfall auf den Agentenlauf; „Nur melden, wenn“; Verhalten bei Updates | brain-setup | 2 Tage |
| 4.3b | Chatliste: Läufe von Auswertungen und automatischen Agenten ausblenden, archivieren, unter „Braucht dich“ nur bei Bedarf | brain-setup | 1 Tag |
| 4.4 | Skill `brain-ansichten`, Reparaturschleife, „Im Chat ändern“, „Im Chat nachfragen“; `pii-placeholder` in `board-check` | brain-setup | 1–2 Tage |
| 4.5a | **Ansichten im Chat**: Erkennen über den Ereignisstrom und Prüfen in Go, Weg B (Leiste neben dem Chat): Nr. 2, 3, 6, 9 | brain-setup | 2–3 Tage |
| 4.5b | **Rückweg**: Eingaben, Abschlussknöpfe, Senden an die Sitzung, Sperren nach dem Absenden, Warten auf die PII-Prüfung, Formular übersteht ein Update: Nr. 4, 5, 7, 10, 12 | brain-setup | 2 Tage |
| 4.5c | Rechner mit Formeln und Schrittfolge: Nr. 8; „Als Auswertung speichern“ aus dem Chat | brain-setup | 1–2 Tage |
| 4.5d | Weg A (im Chat ersetzen); der Test in 4.0 trägt, kann deshalb mit 4.5a kommen | brain-setup | 1–2 Tage |
| 4.S | **Mit Kollegen teilen** (für alle lokalen Agenten): Router-Endpunkte, Protokoll, Reiter „Geteilt mit dir“, Übernehmen als Entwurf, CLI `share`; unabhängig von den Ansichten, kann vorgezogen werden | Router + brain-setup | 2 Tage |
| 4.Z | **Zuweisen in der App:** zusätzliche Personen und Testnutzer für Agenten des eigenen Bereichs; Router-Endpunkt mit Prüfung der Verantwortlichen, Protokoll | Router + brain-setup | 1 Tag |
| 4.6 | Teilen: Einreichen und Freigeben mit Vorschau, zentrale Auswertungen (Daten vom Runner), Router-Feld und Vertrag; Prüfung der genannten Sammlungen (keine privaten) | Router + brain-setup | 2 Tage |
| 4.7 | Herunterladen (Excel, PDF), Doku (`docs/setup.md`, README, `docs/wiki.md`, Wiki) | brain-setup | 1 Tag |

Jeder Schritt ab 4.3 lässt sich einzeln ausrollen. 4.1 und 4.2 kommen zusammen mit 4.3 heraus,
weil sie vorher nicht sichtbar sind. Gesamt geschätzt 26–32 Arbeitstage. Die Reihenfolge der
Schritte 4.3 bis 4.5 lässt sich tauschen: Wenn Antworten im Chat und Formulare wichtiger sind als
gespeicherte Auswertungen, kommen 4.5a/b direkt nach 4.2.

## Tests

- **Go:** Prüfung und Ausdrücke anhand der Testfälle; Lauf mit gefälschtem opencode, der eine
  gültige bzw. kaputte `daten.json` schreibt; Einreichen einer Auswertung an einen Test-Router.
- **JavaScript:** dieselben Testfälle für Ausdrücke und Formatierung; `ui_test.go` prüft wie
  bisher, dass aufgerufene Funktionen definiert sind.
- **Von Hand:** drei Beispielauswertungen (Kreditanträge aus Excel, Websuche-Übersicht,
  Stand des Wissens aus den Sammlungen) auf dem Mac und unter Windows, hell und dunkel, im Aussehen
  von 0.14.0.

## Sicherheit und Datenschutz

- Kein Code und kein HTML vom LLM; die Bausteine kommen aus einer festen Liste. Text wird
  immer als Text eingesetzt.
- Die Daten holt der Lauf mit den vorhandenen Werkzeugen und Rechten. Was über das LLM geht,
  durchläuft wie bisher den PII-Schutz des Routers.
- Die Datendatei bleibt auf dem Gerät bzw. beim Runner. Der Router sieht nur Metadaten.
- Keine externen Bilder, Schriften und Links, also kein Datenabfluss über Adressen.

## Entscheidungen (03.12.2026)

- **Daten:** beide Wege, mit und ohne LLM.
- **Chatliste:** Läufe erscheinen nicht bei jedem Mal in der Chatliste.
- **Programme ohne LLM:** Sie laufen mit den Rechten des Nutzers, wie Python aus dem Chat, ohne
  weitere Beschränkung. Bei Team- und globalen Auswertungen prüft der Verantwortliche das
  Programm bei der Freigabe.
- **Teilen mit einzelnen Kollegen:** ohne Freigabe; der Empfänger übernimmt eine eigene Kopie
  als Entwurf.
- **Reihenfolge:**
  1. 4.S Teilen und 4.Z Zuweisen in der App
  2. 4.0 Modelltest
  3. gespeicherte Auswertungen (4.1–4.3b)
  4. Ansichten im Chat und Rückweg (4.5a–d)
  5. 4.6 Teilen von Auswertungen mit Team und global
  6. 4.7 Herunterladen und Doku
- **Umfang der ersten Fassung:** alle zwölf Einsatzzwecke aus dem Mockup (Nr. 1–12 in der Tabelle oben).
- **Datenquellen:** Dateien, Sammlungen aus „Wissen“ (bis 0.12 Korpus und Wiki), Websuche und MCP-Server. Keine direkte
  Datenbankverbindung; Datenbanken kommen über einen MCP-Server samt Skill.
- **Zuweisen in der App:** Verantwortliche weisen in der App zusätzliche Personen und
  Testnutzer zu (Schritt 4.Z).
- **Format:** JSON, sofern der Modelltest in 4.0 nichts anderes ergibt.

## Entscheidungen (04.12.2026, nach dem Modelltest 4.0)

- **Format: JSON** mit `"type"` je Baustein. Rhapsody 4.1: gültig beim ersten Mal 97 % (OpenUI Lang 93 %), nach
  Reparatur beide 100 %. Canto 4: 80 % gegen 67 %, nach Reparatur beide 100 %. OpenUI Lang hat keinen Vorsprung,
  spart kaum Tokens und fällt bei Formularen und beim Rechner ab.
- **Maßgebliche Modelle: rhapsody-4.1 und canto-4.** Funktioniert es mit beiden, reicht das; die anderen Modelle
  werden für die Umsetzung vorerst nicht berücksichtigt. Ein Hinweis „Ansichten nur auf Nachfrage“ ist für keines
  der beiden nötig.
- **Reparatur mit `board-check` ist Pflicht**, auch im Chat: etwa jede sechste Ansicht hat beim ersten Mal einen
  kleinen Fehler.
- **Weg A wird gebaut** (4.5d mit 4.5a), Weg B bleibt Rückfall. Nach jedem opencode-Update prüfen, ob
  `code.language-brain-ansicht` in `markdown-code` noch so ankommt.
- **Ergänzungen für 4.1:** `type` darf in `filters` fehlen; Diagramm ohne `agg` rechnet `sum` (mit `y`) bzw.
  `count`; Datentyp `month` (`JJJJ-MM`); Spalten mit oder ohne Datensatz.

Noch offen und mit Vorschlag:

- **Vergleich über die Zeit:** nur Kennzahl gegen den vorigen Lauf.
- **Zentrale Auswertung neu laden:** nur Verantwortliche.
- **Sammlungen eines Laufs (entschieden 06.12.2026):** Einstellung je Auswertung – gewählte Sammlungen und
  „nur diese“ (Vorgabe, bei jedem gleich) oder „zusätzlich zu meinen“. Abschnitt „Wissen als Quelle“.
- **Diagrammfarben (entschieden 06.12.2026):** Abstufungen in Monochrom statt bunter Palette; Farbe bleibt
  `tone` vorbehalten.
- **Mockup (erledigt 06.12.2026):** im Aussehen von 0.14.0 neu gezeichnet, hell und dunkel.
