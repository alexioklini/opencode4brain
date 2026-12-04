# Ergebnis 4.0: Modelltest für Ansichten

Stand 04.12.2026 · Auftrag: `docs/plan-ansichten-4.0.md` · Skript: `tools/ansichten_modelltest.py`,
Aufgaben in `tools/ansichten_modelltest/aufgaben/`. Rohdaten liegen nicht im Repo.

**Entscheidung: JSON bleibt das Format. Weg A (Ansicht im Chat ersetzen) trägt.**
Maßgeblich sind **rhapsody-4.1** (Standard) und **canto-4** (lokal). Funktioniert es mit diesen
beiden, reicht das (Vorgabe vom 04.12.2026); die übrigen Modelle stehen hier nur zur Einordnung.

## Aufbau

- **Eine Bausteinliste** im Skript (23 Bausteine, Felder mit Art und Pflicht). Daraus entstehen
  beide Systemprompts mit gleichem Inhalt, je rund 5 KB: einmal JSON, einmal OpenUI Lang (Grammatik
  aus `thesysdev/openui`, `spec/language.md` 1.1, nur gelesen). Beide enthalten dasselbe Beispiel.
- **JSON-Form:** `{"board": 1, "title", "data", "filters", "layout"}`, jeder Baustein mit
  `"type"`. Die Skizze im Plan (Bausteinname als erster Schlüssel) wurde im Vorlauf verworfen:
  Die Modelle schrieben das Feld doppelt oder ließen den Namen weg (Rhapsody 1 von 10 Aufgaben
  gültig beim ersten Mal, mit `type` 10 von 10).
- **Zwei Prüfer** im Skript: Bausteine, Felder, Pflichtfelder, Werte aus fester Liste,
  Datensätze, Spalten, Zeilen gegen Spaltentypen, Ausdrücke (eigene kleine Grammatik bzw.
  OpenUI-Ausdrücke), Bezüge auf Eingaben (`$id`), bei OpenUI dazu Syntax, nicht aufgelöste und
  nicht verwendete Zeilen. Fehler als Liste mit Code und Stelle, so wie später `board-check`.
- **Ablauf:** Einsatzzwecke 1–10 als Aufgaben mit erfundenen Bankdaten, je Modell, Format und
  dreimal; bei Fehlern bis zu drei Reparaturrunden mit der Fehlerliste. Dazu zehn Aufgaben ohne
  Hinweis auf das Format (5 sollen Text bleiben, 5 brauchen eine Ansicht), je dreimal und ohne
  Reparatur. Sonnet 5.5 einmal als Vergleich. Insgesamt 760 Läufe.

## Format: gültig beim ersten Mal und nach Reparatur

| Modell | JSON 1. Mal | JSON nach Rep. | OpenUI 1. Mal | OpenUI nach Rep. | Ø Reparaturen JSON / OpenUI |
|---|---|---|---|---|---|
| **rhapsody-4.1** | **97 %** | **100 %** | 93 % | 100 % | 0,0 / 0,1 |
| **canto-4** | **80 %** | **100 %** | 67 % | 100 % | 0,2 / 0,4 |
| elegy-5.3 | 79 % | 100 % | 80 % | 100 % | 0,2 / 0,2 |
| epos-5.3 | 93 % | 100 % | 93 % | 100 % | 0,1 / 0,1 |
| saga-3.5 | 70 % | 97 % | 37 % | 77 % | 0,5 / 1,4 |
| ballad-4 | 37 % | 80 % | 30 % | 53 % | 1,2 / 1,7 |
| sonnet-5.5 (Vergleich) | 100 % | 100 % | 100 % | 100 % | 0 / 0 |

Je 30 Läufe je Zelle (Sonnet 10). Elegy und Epos hatten 6 bzw. 5 Abbrüche (Zeitüberschreitung),
die nicht mitzählen.

**Aufwand je Aufgabe** (Mittel inklusive Reparatur):

| Modell | Tokens aus JSON / OpenUI | Sekunden JSON / OpenUI |
|---|---|---|
| rhapsody-4.1 | 1.654 / 1.534 | 6 / 6 |
| canto-4 | 5.571 / 5.918 | 93 / 106 |

Die Ersparnis von OpenUI Lang (laut Hersteller rund 50 % weniger Tokens) zeigt sich hier kaum: Bei
Rhapsody sind es 7 %, bei Canto braucht OpenUI wegen der Reparaturen sogar mehr. Canto rechnet
den Großteil im Denkmodus; das kostet Zeit, nicht Gültigkeit.

**Je Einsatzzweck** (gültig nach Reparatur, alle Modelle außer Vergleich): JSON liegt bei 89–100 %,
OpenUI bei 65–100 %. OpenUI fällt bei den Formularen ab: Rechner (Nr. 8) 65 %, Brief (Nr. 10)
76 %, Rückfrage (Nr. 4) 82 %, Bestätigen (Nr. 5) 83 %. Ursache sind Eingaben, die als `$name`
verbunden und von anderen Zeilen gelesen werden müssen.

**Häufigste Fehler beim ersten Mal**

- JSON (Rhapsody und Canto): fehlendes `type` (4, alle Canto, meist bei Filtern), fehlendes
  `agg` im Diagramm (2), Monat als `2026-06` in einer Datumsspalte, einzelne JSON-Syntaxfehler.
- OpenUI (alle Modelle): falsche Argumentart an einer Position (65), Zeilen, die nicht verwendet
  werden und deshalb nicht erscheinen (50), nicht deklarierte `$`-Variablen (44), Syntaxfehler
  (29), Verweise auf fehlende Zeilen (26).

Die JSON-Fehler sind klein und eindeutig; die Reparaturrunde behebt sie alle. Für 4.1 folgt daraus:

- In `filters` darf `type` fehlen (ist immer `filter`).
- Ein Diagramm ohne `agg` zählt mit `sum` bei angegebenem `y`, sonst mit `count`.
- Ein Datentyp für Monate (`month`, `JJJJ-MM`) kommt dazu.
- Spalten dürfen mit und ohne Datensatz angegeben werden (`"betrag"` oder `"antraege.betrag"`);
  das war im Test schon erlaubt.

## Gespür: Ansicht oder Text ohne Hinweis

| Modell | richtig JSON / OpenUI | Ansicht nötig, Text geliefert | Text nötig, Ansicht geliefert | Ansichten gültig ohne Reparatur |
|---|---|---|---|---|
| **rhapsody-4.1** | 97 % / 100 % | 0 | 1 | 84 % |
| **canto-4** | 100 % / 97 % | 1 | 0 | 83 % |
| elegy-5.3 | 100 % / 100 % | 0 | 0 | 75 % |
| epos-5.3 | 100 % / 100 % | 0 | 0 | 62 % |
| saga-3.5 | 100 % / 93 % | 0 | 2 | 62 % |
| ballad-4 | 90 % / 73 % | 0 | 11 | 80 % |

Je 30 Läufe je Format. Rhapsody und Canto treffen die Wahl fast immer richtig. Kurze Fragen,
Erklärungen, ein Satz für eine Mail, „Danke“ und eine einfache Zinsrechnung bleiben Text;
Überziehungsliste, Angebotsvergleich, fehlende Angaben und „erst zeigen, dann ausführen“ werden
Ansichten. Die zwei Fehlgriffe: Rhapsody erklärte „Was bedeutet LTV?“ einmal mit einer Ansicht,
Canto zeigte das Stornieren mit Kartensperre einmal nur als Text. Etwa jede sechste Ansicht hat beim ersten Mal einen Fehler. Die Reparatur mit
`board-check` ist deshalb Pflicht, auch im Chat.

## Weg A: Ansicht im Chat ersetzen

Versuch mit opencode 2.4.3 und 2.4.4 (Weboberfläche des Dienstes über einen Nachbau von
`chat_proxy.go`, Chromium ohne Fenster, Beobachter per MutationObserver). Antworten von
Rhapsody mit einem `brain-ansicht`-Block.

- **Wo der Block landet:** `<pre><code class="language-brain-ansicht">` in
  `[data-component="markdown-code"]` innerhalb der Antwort (`text-part` →
  `session-turn-assistant-content`). Eigene Nachrichten des Nutzers erscheinen als Text, nicht als
  Codeblock; ein Block im Prompt wird also nicht verwechselt.
- **Beim Streamen:** derselbe Knoten wächst, er wird nicht neu erzeugt. Ein Platzhalter neben dem
  Block (Original ausgeblendet) blieb während des Streamens, bei einer weiteren Antwort und nach
  dem Abschluss stehen; opencode hat ihn in keinem Fall entfernt.
- **Neu laden und Sitzungswechsel:** Der Block wird an derselben Stelle wiedergefunden; nach dem
  Wechsel zurück waren die Platzhalter noch da.
- **opencode 2.4.4:** gleicher Aufbau, gleiches Ergebnis; auch die Stellen, die `embed.css`
  und `embed.js` heute nutzen (Kopfleiste, Eingabefeld), sind unverändert.

**Ergebnis: trägt.** Es hängt an zwei Merkmalen der opencode-Oberfläche: der Klasse
`language-brain-ansicht` (übliche Markdown-Ausgabe) und `data-component="markdown-code"`. Nach
jedem opencode-Update gehört eine kurze Prüfung dazu. Findet `embed.js` den Block nicht, bleibt
Weg B als Rückfall. Während des Streamens zeigt der Platzhalter „lädt“, bis der Block vollständig
und gültig ist.

## Folgen für die nächsten Schritte

- 4.1 baut auf JSON mit `type` auf (Format oben, Ergänzungen aus den Fehlern).
- Kein Modell der beiden maßgeblichen braucht den Hinweis „Ansichten nur auf Nachfrage“.
  Ballad 4 und Saga 3.5 bleiben unter 80 % bzw. nur knapp darüber; sie werden für die Umsetzung
  nicht berücksichtigt.
- 4.5d (Weg A) ist machbar und kann mit 4.5a kommen statt danach; Weg B bleibt als Rückfall.
