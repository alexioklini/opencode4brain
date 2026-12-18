# DSGVO-Aufträge: Vertrag Router ↔ Gerät ↔ PII-Dienst (Stufen 7–8)

Stand 17.12.2026. Kanal: `geraete_auftraege` (Router 0.1.323), `bezug = "dsgvo:<anfrage-id>"`.
Der PII-Dienst bekommt dieselben Arten über `pii_auftraege` (vorhanden, `pii-vault/pii_vault/auftraege.py`).

## dsgvo-suche

Nutzlast an das Gerät:

```json
{"anfrage": 12, "begriffe": ["Maria Muster", "AT61 1904 3002 3457 3201"], "ausschnitte": false}
```

Antwort `ergebnis` des Geräts (bei `stand: beantwortet`):

```json
{
  "funde": [
    {"nr": 1, "art": "chat", "ort": "Brief an Frau Muster", "datum": "2026-12-10T09:12:00Z",
     "treffer": {"Maria Muster": 3}, "loeschbar": true,
     "ausschnitte": ["… schrieb [Begriff 1] am <DATE_1> …"]},
    {"nr": 2, "art": "ergebnis", "ort": "~/Brain Agent/Chats/2026-12-10 09.00.00/Ergebnisse/Brief.docx", ...},
    {"nr": 3, "art": "dokument", "ort": "~/Projekte/Akte/Notiz.txt", "loeschbar": false, ...}
  ],
  "nicht_durchsucht": ["3 Dateien zu groß", "2 PDF ohne Textfassung"],
  "dauer_s": 41
}
```

- `art`: `chat` | `arbeitsdatei` | `ergebnis` | `dokument` (eigene Datei im Chat-Ordner, nur von Hand) |
  `textfassung` (nur von Hand) | `wissen` | `papierkorb` | `auswertung` | `sicherheit` (Verlauf
  »Sicherheit« eines Chats, den das Gerät nicht mehr kennt; löschbar – der Verlauf eines vorhandenen
  Chats zählt beim Chat).
- `ort`: Chat-Titel bzw. Pfad mit `~` für den Home-Ordner. Nie Chat-IDs.
- `treffer`: je Suchbegriff (wie gesendet) die Anzahl.
- `ausschnitte` nur bei `"ausschnitte": true`; höchstens 3 je Fund, ±60 Zeichen, Begriff als
  `[Begriff n]` (n = Position in `begriffe`, ab 1), der Rest über den PII-Dienst gedeckt; ohne PII-Dienst
  fehlt das Feld.
- `nr` ist je Anfrage und Gerät eindeutig und bleibt gültig, bis `dsgvo-abschluss` kommt (das Gerät
  merkt sich Nr. → Chat/Datei, Größe, Änderungszeit in `~/.brain-setup/dsgvo/<anfrage>.json`).

## dsgvo-loeschen

```json
{"anfrage": 12, "funde": [1, 2], "begriffe": ["Maria Muster", "..."]}
```

Antwort:

```json
{"funde": {"1": "geloescht", "2": "rest", "5": "geaendert"}, "offen": 0}
```

Je Nr.: `geloescht` (gelöscht und nachgeprüft) | `rest` (gelöscht, Nachprüfung fand noch etwas) |
`geaendert` (seit der Suche geändert – nicht gelöscht, neu suchen) | `nur-von-hand` | `fehlt` (schon weg) |
`fehler` | `wartet` (Chat arbeitet – dann `stand: in-arbeit`, kein Endstand, der Router gibt erneut aus).

## dsgvo-abschluss

```json
{"anfrage": 12}
```

Gerät löscht `~/.brain-setup/dsgvo/12.json`, Antwort `{"ok": true}`.

## Hinweis auf dem Gerät

Nach einer Suche: »Ihre Verwaltung hat für eine Datenschutz-Anfrage auf diesem Gerät gesucht.« – nach einer
Löschung: »Ihre Verwaltung hat auf diesem Gerät Daten für eine Datenschutz-Anfrage gelöscht.« Ohne Begriffe,
ohne Namen.

## PII-Dienst

`dsgvo-suche {begriffe}` → `{"funde": [{art: chat|entscheidung|zwischenspeicher, ref, chat, besitzer, datum, treffer}]}`;
`dsgvo-loeschen {funde: [{art, ref}], begriffe}` → `{"geloescht": {...}, "rest": n}` (vorhanden seit 1.11.0).
