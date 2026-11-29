# Plan: Nutzer, Teams und Entscheidungen je Nutzer

Stand 29.11.2026 · für eine neue Sitzung geschrieben, die nichts von der bisherigen weiß.

## Stand der Umsetzung

| Schritt | Stand |
|---|---|
| 1 Entscheidungen | geklärt am 29.11.2026, siehe „Entschieden“ |
| 2 Router: Nutzer, Teams, Auskunft, GUI | umgesetzt in `llm-router` 0.1.278 (`router/users.py`, `docs/users.md`) |
| 3 Vault: Anmeldung über den Router, Besitzer je Chat, Zugriffsprüfung | umgesetzt in Dienst 1.2.0 und Plugin 0.6.0 (`docs/pii-schutz.md` Abschnitt 9.1) |
| 4 Stimmen und Stufen | umgesetzt in Dienst 1.3.0: Geltung `user:<Nr>`, `team:<Nr>`, `GLOBAL` in `decisions`, Herkunft `origin` (Abschnitt 7.1) |
| 5 Ableitungsregeln | umgesetzt in Dienst 1.3.0 (Abschnitt 7.1.1): Rücknahme, Gegenstimme, Arten, die nie aufsteigen, Protokoll, Aufheben in der Weboberfläche |
| 6 Spaltenregeln | umgesetzt in Dienst 1.3.0 und Plugin 0.7.0 (Abschnitt 7.1.2) |
| 7 Plugin | umgesetzt in 0.7.0: Herkunft je Wert, Wortlaut „für mich merken“, Spaltenregeln in `/pii`; `test/e2e.mjs` mit zwei Nutzern in zwei Teams |
| 8 Doku | `docs/pii-schutz.md`, beide READMEs, `docs/users.md` im Router |

Wie umgesetzt, wo der Plan mehrere Wege offen ließ:

- **Stimmen** sind die Zeilen `user:<Nr>` in `decisions`, keine eigene Tabelle.
- **Schwellen** (Frage 5): 2 und 2, für den ganzen Dienst einstellbar, nicht je Team. Eine
  Gegenstimme („maskieren“) ist ein Veto: im Team gegen die Team-Regel, überall gegen die Regel für alle.
- **Von Hand** (Frage 6): nur die Verwaltung, in der Weboberfläche des Dienstes.
- **Sichtbarkeit** (Frage 7): Nutzer sehen die abgeleitete Regel und den Namen des Teams, nicht die Stimmen.
- **Nie aufsteigend** (Frage 8): `PII_VAULT_NO_RISE`, dazu alles aus Spalten.
- **Spalten** (Frage 10): wiedererkannt an Art, Überschrift und den Überschriften der ganzen
  Tabelle, ohne Auswahl im Dialog. Der Dateipfad zählt nicht (je Rechner anders). Eine
  Spaltenregel gilt für Chat oder Nutzer; für alle setzt sie nur die Verwaltung.
- **Bestand aus Spalten** (Frage 11): bleibt als Einzelentscheidungen; der Zwischenschritt
  entfiel, weil die Spaltenregeln gleich kamen.

## Entschieden (29.11.2026)

- **Nutzerverwaltung im Router, unabhängig von den API-Schlüsseln.** Eine Person hat eigene
  Nutzerschlüssel (`lru-…`), die nur `GET /v1/identity` öffnen; ein API-Schlüssel gehört zu keiner
  Person. Der Vault fragt den Router zur Laufzeit. Der Abschnitt „Wer ist wer“ unten (Spalte an
  `api_keys`) ist damit überholt.
- **Nutzer und Teams werden von Hand in der Router-GUI angelegt.**
- **„Maskieren und merken“ gilt künftig nur für den Nutzer**, wie „Fehlalarm“ (Schritt 4).
- **Bestand:** Die heute für alle geltenden Entscheidungen bleiben als „alle“ mit Herkunft
  „Bestand“ (Schritt 4).
- Für die Fragen 5 bis 8, 10 und 11 gelten bis auf Widerruf die Vorschläge dieses Plans.

## Ausgangslage

- Der PII-Vault (`pii-vault/`, Beschreibung in [`docs/pii-schutz.md`](pii-schutz.md)) kennt keine
  Nutzer. Es gibt **einen** Zugangsschlüssel für alle; wer ihn hat, kann die Werte jedes Chats
  abrufen (`/v1/sessions/{id}/tokens`, `/export`).
- Entscheidungen „maskieren und merken“ und „Fehlalarm“ gelten für **alle** (Geltung `GLOBAL` in
  der Tabelle `decisions`), „nur dieser Chat“ für einen Chat.
- Der LLM-Router (`/Users/alexander/Documents/dev/llm-router`, eigene Regeln in dessen
  `CLAUDE.md`/`AGENTS.md`) kennt **API-Schlüssel**, aber keine Personen und keine Teams. Seit
  0.1.277 hat er keine PII-Funktion mehr. Am 29.11.2026 wurden alle Schlüssel außer `ar-sitzung`
  gelöscht.
- opencode meldet sich über seine Konfiguration an (`~/.config/opencode/opencode.json`, Schlüssel
  in Dateien daneben).

## Was der Auftraggeber will

1. **Nutzerverwaltung an einer Stelle, voraussichtlich im LLM-Router**, weil auch andere Dienste
   sie brauchen werden.
2. opencode meldet sich **über die Konfiguration** an; kein Anmeldedialog.
3. **Fehlalarm-Entscheidungen gelten zunächst nur für den Nutzer**, der sie trifft.
4. Erweiterbar auf **Teams** und **alle**, nach Regeln, zum Beispiel:
   - zwei Nutzer **desselben Teams** werten denselben Fund als Fehlalarm → gilt für das Team,
   - zwei Nutzer aus **verschiedenen Teams** tun es unabhängig → gilt für alle.

## Vorschlag für den Aufbau

### Wer ist wer: der Router

- Neue Tabellen im Router (`config.db`, nur ergänzend): `users` (Kennung, Anzeigename, aktiv),
  `teams`, `team_members`. Jeder API-Schlüssel gehört zu **einem** Nutzer (neue Spalte an
  `api_keys`, leer bei Dienst-Schlüsseln). Ein Nutzer kann mehrere Schlüssel haben (Geräte).
- Verwaltung in der Router-GUI (Deutsch): Nutzer anlegen, Teams, Schlüssel zuordnen.
- Eine Auskunft für andere Dienste: `GET /v1/identity` mit dem Schlüssel des Nutzers liefert
  `{user: {id, name}, teams: [{id, name}], key: {id, name}}`. Mehr braucht ein fremder Dienst nicht.
- Der Router bleibt ein Router: Er verwaltet Identität, er entscheidet nichts über PII.

### Wie der Vault den Nutzer erkennt

Das Plugin schickt dem Vault **den Router-Schlüssel des Nutzers** statt des gemeinsamen
Vault-Schlüssels. Der Vault fragt den Router einmal (`/v1/identity`) und merkt sich die Antwort
kurz (Minuten). So gibt es einen Schlüssel je Nutzer, keine zweite Nutzerverwaltung und keinen
eigenen Anmeldeschritt.

Zu entscheiden (siehe „Offene Fragen“): Damit hängt der Vault vom Router ab – der Vault ruft den
Router, nicht umgekehrt. Am 29.11.2026 hieß die Vorgabe „keine Verknüpfung von PII und Router“;
das hier wäre eine neue, schmale Verbindung in der anderen Richtung. Alternative ohne
Abhängigkeit zur Laufzeit: Der Router stellt signierte, kurzlebige Ausweise aus, die der Vault
ohne Rückfrage prüft (mehr Aufwand, Schlüsselverteilung).

### Was im Vault dem Nutzer gehört

- **Chats:** Jeder Chat bekommt einen Besitzer (Nutzer des ersten Aufrufs). Nur er darf dessen
  Werte lesen, bewerten, löschen. Die Web-GUI des Dienstes behält den Verwaltungszugang mit
  eigener Anmeldung.
- **Entscheidungen:** Die Geltung wird zu einer Stufe mit Besitzer: `chat`, `user`, `team`,
  `all`. „Maskieren und merken“ und „Fehlalarm“ aus dem Prüfdialog sind ab jetzt
  **Nutzer-Entscheidungen**.
- **Reihenfolge beim Nachschlagen** (die engste gewinnt): Chat → Nutzer → Team → alle. Ein Nutzer
  kann also eine Team- oder Allgemein-Regel für sich überstimmen.

### Vom Nutzer zum Team zu allen

Regeln, einstellbar im Dienst, mit diesen Vorgaben als Anfang:

| Regel | Auslöser | Wirkung |
|---|---|---|
| Team | 2 Nutzer desselben Teams werten denselben Wert (gleiche Art, gleicher vereinheitlichter Schlüssel) als Fehlalarm | Fehlalarm für das Team |
| Alle | 2 Nutzer aus verschiedenen Teams tun es unabhängig | Fehlalarm für alle |

Festzulegen und zu bauen:

- **Stimmen statt Überschreiben:** Jede Nutzer-Entscheidung ist eine Stimme (Tabelle `votes`:
  Nutzer, Art, Schlüssel, Entscheidung, Zeitpunkt). Team- und Allgemein-Regeln werden daraus
  **abgeleitet** und mit ihrer Herkunft gespeichert (welche Stimmen, welche Regel).
- **Rücknahme:** Zieht ein Nutzer seine Stimme zurück oder ändert sie, wird die abgeleitete Regel
  neu berechnet und fällt weg, wenn die Schwelle nicht mehr erreicht ist.
- **Widerspruch:** Wertet ein Nutzer denselben Wert als „maskieren“, während andere „Fehlalarm“
  sagen – zählt das als Gegenstimme, die die Ableitung verhindert? Vorschlag: ja; eine
  Gegenstimme im Team verhindert die Team-Regel, eine beliebige die Allgemein-Regel.
- **Nur Fehlalarme steigen auf?** Vorschlag: ja. „Maskieren“ ist die sichere Richtung und braucht
  keine Mehrheit; ob bestätigte Werte auch für andere ohne Nachfrage maskiert werden sollen, ist
  eine eigene Frage (unten).
- **Unabhängigkeit:** „Unabhängig“ heißt hier: verschiedene Nutzer, kein gemeinsames Team.
  Nutzer in mehreren Teams zählen für jedes ihrer Teams.
- **Sichtbarkeit:** Im Prüfdialog und in `/pii` steht bei jedem Wert, warum er so behandelt wird
  („deine Entscheidung“, „Team Buchhaltung“, „alle“), und der Nutzer kann für sich anders
  entscheiden.
- **Schutz vor Missbrauch:** Fehlalarme für ganze Spalten (strukturierte Daten) und für besonders
  heikle Arten (Zugangsschlüssel, IBAN, Ausweisnummern) steigen nie auf. Liste einstellbar.
- **Nachvollziehbarkeit:** Jede Ableitung und jede Rücknahme steht im Protokoll des Dienstes
  (ohne echte Werte) und ist in der Web-GUI sichtbar und dort von Hand aufhebbar.

### Spalten: eine Regel statt tausender Einzelentscheidungen

**Heute** (Stand 0.4.0, `docs/pii-schutz.md` Abschnitt 14.4): Eine Spalte ist im Prüfdialog
**ein** Eintrag, die Entscheidung wird aber **je Wert** gespeichert.

| Entscheidung für eine Spalte | Was heute gespeichert wird |
|---|---|
| Maskieren und merken | eine allgemeine Entscheidung **je Wert** (bei 5 000 Zeilen über 14 000 Zeilen in `decisions`) |
| Nur in diesem Chat | eine Chat-Entscheidung je Wert |
| Fehlalarm | eine Chat-Entscheidung „Fehlalarm“ je Wert, nie allgemein |

Das hat Folgen, die mit Nutzern und Teams nicht mehr tragen:

- Die Liste der gemerkten Entscheidungen (GUI, `/pii`) wird unbrauchbar lang; sie besteht dann
  fast nur aus Tabellenzeilen.
- „Merken“ merkt sich die **Werte**, nicht die **Spalte**: Kommt dieselbe Datei mit neuen Zeilen,
  wird nach den neuen gefragt.
- Jeder Wert einer einmal bestätigten Kundenliste gilt in allen Chats aller Nutzer als
  entschieden. Bei Stimmen je Nutzer wären das zehntausende Stimmen eines Nutzers auf einen Klick.
- Die Ableitungsregeln (Team, alle) dürfen aus Spalten nichts ableiten – das muss am Datenmodell
  hängen, nicht an einer Ausnahmeliste.

**Vorschlag: Spaltenregeln als eigene Art von Entscheidung.**

- Neue Tabelle `column_rules`: Besitzer und Stufe (Chat, Nutzer, Team, alle), **Quelle** (Muster
  für die Herkunft, z. B. Datei `…/kunden.csv`, Werkzeug `mcp_sql_query`, oder „jede Quelle“),
  **Überschrift(en)** in vereinheitlichter Form, Art, Entscheidung, Zeitpunkt, Herkunft.
- „Maskieren und merken“ für eine Spalte legt **eine Regel** an: „Spalte Nachname aus
  kunden.csv ist Person“. Künftige Anfragen mit dieser Spalte aus dieser Quelle werden ohne
  Nachfrage gedeckt, auch mit neuen Zeilen. Für die Werte entstehen **keine** Einzelentscheidungen.
- „Fehlalarm“ für eine Spalte legt eine Regel für diesen Chat an (wie heute nur für den Chat),
  auf Wunsch für den Nutzer („diese Spalte dieser Datei nie maskieren“) – aber nie für Team
  oder alle ohne ausdrückliche Handlung eines Verwalters.
- „Nur in diesem Chat“ bleibt eine Chat-Regel.
- **Reihenfolge beim Nachschlagen:** Einzelentscheidung für den Wert (Chat → Nutzer → Team →
  alle) vor Spaltenregel (Chat → Nutzer → Team → alle). Ein Wert, den jemand ausdrücklich als
  Fehlalarm gewertet hat, bleibt auch in einer maskierten Spalte frei – wie heute der einzelne
  Fund das letzte Wort hat.
- **Werte aus Spalten stimmen nicht ab:** Aus einer Spaltenregel entsteht keine Stimme je Wert;
  die Regeln „zwei aus einem Team“ und „zwei aus verschiedenen Teams“ gelten nur für einzeln
  bewertete Funde. Ob eine Spaltenregel selbst aufsteigen darf (zwei Nutzer eines Teams
  bestätigen dieselbe Spalte derselben Quelle), ist eine offene Frage.
- **Anzeige:** In `/pii`, im Prüfdialog und in der Web-GUI stehen Spaltenregeln als eigene,
  kurze Liste („Spalte Nachname · kunden.csv · Person · maskieren · 5 000 Werte in diesem Chat“),
  getrennt von den Einzelentscheidungen; Werte einer Spalte werden dort als Gruppe gezeigt,
  nicht einzeln.
- **Bestand:** Die seit 0.4.0 je Wert geschriebenen Entscheidungen aus Spalten sind von
  Einzelentscheidungen nicht zu unterscheiden. Entweder ab jetzt beim Schreiben kennzeichnen
  (kleiner Zwischenschritt, sofort möglich: Spalte `origin = 'column'` an `decisions`), oder den
  Bestand bei der Umstellung so lassen.

Was die Quelle eindeutig macht, ist die eigentliche Schwierigkeit: Ein Dateipfad ist je Rechner
anders, ein SQL-Werkzeug liefert jede Tabelle unter demselben Namen. Vorschlag: Die Regel
speichert Werkzeug, vereinheitlichte Herkunft (Dateiname ohne Verzeichnis; bei Abfragen nichts)
und die Menge der Überschriften der Tabelle als Fingerabdruck; der Nutzer wählt im Dialog
zwischen „diese Datei“, „jede Tabelle mit diesen Spalten“ und „nur dieses Mal“.

Die Lastseite großer Tabellen (Platzhalterliste je Antwort, Listen in `/pii`) steht in
[`plan-last.md`](plan-last.md).

### Plugin und Konfiguration

- `opencode.json`: `vaultKey` entfällt zugunsten des Router-Schlüssels des Nutzers (der schon als
  `apiKey` dort steht). Übergangszeit: beides zulassen.
- Prüfdialog und `/pii`: Herkunft der Bewertung anzeigen; Wortlaut der Entscheidungen anpassen
  („für mich merken“).
- Keine Änderung am Grundsatz: Das Plugin speichert nichts und pollt nicht.

## Schritte

1. **Entscheidungen klären** (Abschnitt „Offene Fragen“) – ohne sie nicht beginnen.
2. **Router: Nutzer, Teams, Zuordnung der Schlüssel, `/v1/identity`, GUI.** Tests, Version,
   Commit, Push, Ausrollen nach `docs/release-infrascout.md` des Routers. Für den verbliebenen
   Schlüssel `ar-sitzung` einen Nutzer anlegen.
3. **Vault: Anmeldung über den Router**, Besitzer je Chat, Zugriffsprüfung auf allen Routen.
   Übergang: der bisherige gemeinsame Schlüssel bleibt als Verwaltungsschlüssel gültig.
4. **Vault: Stimmen und Stufen.** Tabellen ergänzend; Umstellung der bestehenden allgemeinen
   Entscheidungen (Vorschlag: sie bleiben als „alle“ mit Herkunft „Bestand“ erhalten).
   Nachschlagen in der Reihenfolge Chat → Nutzer → Team → alle; Zwischenspeicher je Nutzer richtig
   ungültig machen (der Stand der Entscheidungen ist dann je Nutzer, nicht mehr einer für alle).
5. **Vault: Ableitungsregeln** mit Rücknahme, Widerspruch, Ausnahmen; Protokoll; Web-GUI.
6. **Vault und Plugin: Spaltenregeln** (Tabelle, Nachschlagen, Dialog mit Wahl der Reichweite,
   Anzeige als eigene Liste), Umgang mit dem Bestand.
7. **Plugin:** Anmeldung, Anzeige der Herkunft, Wortlaut; Tests und `test/e2e.mjs` mit zwei
   Nutzern in zwei Teams.
8. **Doku:** `docs/pii-schutz.md` (Entscheidungen, Schnittstelle, Speicherung), Router-Doku.

Reihenfolge zu [`docs/plan-last.md`](plan-last.md): die Last zuerst; beide Vorhaben ändern
`engine.py` und die Zwischenspeicher.

## Offene Fragen an den Auftraggeber

1. **Nutzerverwaltung im Router – ja?** Und darf der Vault den Router zur Laufzeit fragen
   (einfach), oder sollen signierte Ausweise her (unabhängig, aufwendiger)?
2. **Woher kommen die Nutzer?** Von Hand in der Router-GUI, oder aus einem vorhandenen
   Verzeichnis (welches)?
3. **Ein Schlüssel je Nutzer** in der opencode-Konfiguration: reicht das als Anmeldung, oder
   braucht es Ablauf und Sperre je Gerät?
4. **Gilt „nur für den Nutzer“ auch für „maskieren und merken“?** Oder sollen bestätigte Werte
   weiter für alle ohne Nachfrage maskiert werden (sichere Richtung)?
5. **Schwellen:** genau 2 Stimmen, oder einstellbar je Team? Zählt eine Gegenstimme als Veto?
6. **Wer darf Regeln von Hand setzen oder aufheben** (Team-Verantwortliche, nur Verwalter)?
7. **Was sehen Team-Mitglieder voneinander?** Nur die abgeleitete Regel, oder auch wer gestimmt hat?
8. **Welche Arten steigen nie auf?** Vorschlag: Zugangsschlüssel, Datenbankzugänge, IBAN,
   Kartennummern, Ausweis- und Sozialversicherungsnummern, ganze Spalten.
9. **Bestand:** Sollen die heute für alle geltenden Entscheidungen bleiben oder dem einen
   bisherigen Nutzer zugeschrieben werden?
10. **Spaltenregeln:** Woran wird eine Spalte wiedererkannt – an der Datei, an den Überschriften,
    oder wählt der Nutzer das je Fall? Darf eine Spaltenregel für Team oder alle gelten, und wer
    darf das festlegen?
11. **Soll der Zwischenschritt sofort kommen** (Entscheidungen aus Spalten ab jetzt kennzeichnen),
    damit der Bestand später sauber umgestellt werden kann?

## Zum Vergleich: wie es früher war

Der alte PII-Dienst (bis 29.11.2026) kannte bereits Nutzer und Teams: eigene Bewertungen, Teams,
Chat-Regeln; der Router reichte dafür den Kopf `x-llmrouter-pii-user` weiter. Das alles ist
entfernt. Die damalige Oberfläche zeigte bei jedem Fund den Grund („Eigene Bewertung“, „Team …“,
„Chat-Regel“) – als Vorbild für die Anzeige brauchbar, der Code dazu liegt in der Git-Geschichte
von `opencode4brain` (bis Version 0.3.7) und `llm-router` (bis 0.1.276).
