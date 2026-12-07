# Demo-Bank

Ein Konnektor zum Vorführen: eine erfundene Bank mit Kunden, Konten, Wertpapieren, Depots und
Buchungen in einer SQLite-Datenbank. Der Dienst läuft zentral (Mac mini M4, launchd) und kommt über
das Manifest von brain-setup auf jedes Gerät. Ein Modell kann die Daten nur lesen. Die Bank lebt:
Ein Simulator bucht laufend, und der Konnektor meldet Ereignisse, auf die ein Agent starten kann.

Version: Datei `VERSION` (1.0.0). Nur Python 3.11+ mit Standardbibliothek, keine weiteren Pakete.

## Starten

```sh
./install.sh                         # venv, launchd-Dienst dev.demobank.server, Port 8770 auf 127.0.0.1
./install.sh --host 0.0.0.0 --port 8770 --router http://127.0.0.1:8424 --per-minute 3
```

Daten und Protokolle liegen in `~/.demo-bank/` (`basis.sqlite`, `bank.sqlite`, `server.log`,
`server.error.log`, `steuerung.token`). Ein erneuter Aufruf aktualisiert den Dienst.

Von Hand, zum Ausprobieren:

```sh
DEMO_BANK_HOME=/tmp/demo-bank DEMO_BANK_TOKEN=geheim python3 -m demo_bank serve --port 18770
curl http://127.0.0.1:18770/health          # {"status": "ok", "version": "1.0.0"}
```

| Einstellung (Umgebung) | Bedeutung | Vorgabe |
|---|---|---|
| `DEMO_BANK_ROUTER_URL` | Adresse des LLM-Routers. Der Dienst fragt dort `GET /v1/identity`, wem ein Nutzerschlüssel (`lru-…`) gehört. | – |
| `DEMO_BANK_TOKEN` | Fester Schlüssel für Tests und lokale Läufe. | – |
| `DEMO_BANK_IDENTITY_TTL` | So viele Sekunden merkt sich der Dienst die Antwort des Routers. | 120 |
| `DEMO_BANK_HOME` | Datenordner. | `~/.demo-bank` |
| `DEMO_BANK_PRO_MINUTE` | Vorgänge des Simulators je Minute. `0` schaltet ihn ab. | 3 |
| `DEMO_BANK_LIVE_MAX` | Nach so vielen neuen Buchungen setzt sich die Bank auf die Ausgangsdaten zurück. | 20000 |
| `DEMO_BANK_SEED` | Fester Startwert für den Simulator (sonst zufällig). | – |

Ohne `DEMO_BANK_ROUTER_URL` und ohne `DEMO_BANK_TOKEN` startet der Dienst nicht.

## Schnittstelle

| Pfad | Schlüssel | Zweck |
|---|---|---|
| `POST /mcp` | `Authorization: Bearer <Nutzerschlüssel>` | Der Konnektor (MCP über HTTP, Protokoll 2026-07-28 und älter). Jede Anfrage steht für sich. |
| `GET /health` | – | Nur `ok` und die Version. |
| `POST /steuerung` | `steuerung.token` | Nur für `demo_bank_ctl.py` auf dem Rechner des Dienstes. |

Schlüssel stehen in keinem Protokoll. Ein falscher Schlüssel bekommt 401. Antwortet der Router
nicht und ist der Schlüssel noch unbekannt, kommt 503.

**Hinter dem Tunnel.** Öffentliche Adresse: `https://demo-bank.alexklinsky.dev/mcp`. Der Tunnel
muss nur `/mcp` und `/health` durchlassen, `/steuerung` nicht. Ereignisse kommen als lange offene
Antwort auf `POST /mcp` (`text/event-stream`). Das Gerät baut die Verbindung auf, der Dienst ruft
nie ein Gerät an. Alle 15 Sekunden geht ein Lebenszeichen über die Leitung. Der Tunnel darf diese
Antwort nicht puffern und nicht nach kurzer Zeit schließen. Bricht die Verbindung ab, verbindet
sich opencode neu.

## Werkzeuge

| Werkzeug | Zweck |
|---|---|
| `describe_database` | Tabellen, Spalten mit Bedeutung, Zeilenzahlen, Stichtag, drei Beispielabfragen. |
| `run_sql` | Genau ein `SELECT` (SQLite). Höchstens 200 Zeilen. Ein längeres Ergebnis wird gekürzt und nennt die Gesamtzahl. |
| `customer_overview` | Ein Kunde auf einen Blick: Stammdaten, Konten, Depot, letzte Buchungen. Suche über Kundennummer oder Namen. |

Kein Werkzeug schreibt. `run_sql` ist dreifach gesichert: Die Datei ist nur zum Lesen geöffnet, ein
Prüfer in SQLite lässt nur Lesen zu, und es läuft nur eine Anweisung. Eine Abfrage endet nach 4
Sekunden. Ergebnisse sind Text mit ` | ` zwischen den Spalten. Fehlertexte nennen, was zu ändern ist.

## Ereignisse

So zeigt sie Brain-Agent auf der Seite des Konnektors und unter „Wenn etwas passiert“:

| Name | Titel | Filter |
|---|---|---|
| `buchung.neu` | Neue Buchung | Art der Buchung |
| `buchung.gross` | Große Buchung (ab 10.000 Euro) | Ab Betrag in Euro |
| `konto.ueberzogen` | Konto überzogen | Nur über dem Überziehungsrahmen |
| `kunde.geaendert` | Kundendaten geändert | – |
| `kunde.neu` | Neuer Kunde | – |
| `konto.neu` | Neues Konto | Art des Kontos |
| `kurs.sprung` | Kurs stark verändert (ab 5 Prozent) | Ab Änderung in Prozent |

Jedes Ereignis trägt nur die Schlüssel, mit denen sich die Einzelheiten über `run_sql` lesen lassen
(zum Beispiel `transaktion_id`, `konto_id`, `kundennummer`, Betrag). Zustellung: als Strom
(`events/stream`) und zum Abholen (`events/poll`).

Für eine Vorführung löst man ein Ereignis sofort aus, auf dem Rechner des Dienstes:

```sh
./demo_bank_ctl.py ereignis grosse-buchung   # auch: buchung, ueberziehung, kundenaenderung, neuer-kunde, neues-konto, kurssprung, handel
./demo_bank_ctl.py status
./demo_bank_ctl.py zuruecksetzen             # zurück auf die Ausgangsdaten
```

## Daten

Die Ausgangsdaten entstehen aus einem festen Startwert und sind jedes Mal Byte für Byte gleich
(`python3 -m demo_bank build`, nur bei gestopptem Dienst). Stichtag ist der **30.11.2026**, die
Buchungen reichen 24 Monate zurück. Buchungen des Simulators tragen das heutige Datum.

| Tabelle | Zeilen | Inhalt |
|---|---|---|
| `kunden` | 250 | Stammdaten, Kundenbetreuer, Risikoklasse |
| `konten` | 456 | Giro, Spar, Depotverrechnung, Kredit; Saldo, Überziehungsrahmen, Status |
| `transaktionen` | 19.516 | Buchungen mit Gegenpartei und Verwendungszweck, bei Wertpapieren ISIN und Stück |
| `wertpapiere` | 80 | Aktien, Anleihen, Fonds, ETFs mit letztem Kurs |
| `kurse` | 2.000 | Kurse zum Monatsende |
| `depots` | 69 | Depot mit Verrechnungskonto |
| `depotpositionen` | 531 | Stück und Einstandskurs |
| `depotbestand` (Sicht) | 531 | Positionen mit Kurswert und Anteil am Depot in Prozent |
| `ereignisse` | – | Was der Simulator zuletzt gebucht hat |

**Geld** steht als ganze Cent in Spalten mit der Endung `_cent`. Regeln, die immer gelten (geprüft
in `demo_bank/pruefung.py`): Saldo = Eröffnungssaldo + Summe der Buchungen. Ein Kauf oder Verkauf
ist genau eine Buchung auf dem Verrechnungskonto über Stück × Kurs. Eine Position = Käufe − Verkäufe.

**Alles ist erfunden.** Namen sind zufällige Paare häufiger Vor- und Nachnamen. E-Mail-Adressen
enden auf `example.com` oder `.example`. Telefonnummern haben die Vorwahl 000. IBANs haben richtige
Prüfziffern und die Bankleitzahl 00000. ISINs haben eine richtige Prüfziffer und den Ländercode `QZ`,
den es für echte Wertpapiere nicht gibt.

### Geschichten in den Daten

| Kunde | Geschichte |
|---|---|
| 100017 | Drei ungewöhnlich große Überweisungen (49.500 bis 62.000 Euro) an denselben Empfänger nach einem Eingang von 185.000 Euro |
| 100156 | Acht Überweisungen knapp unter 10.000 Euro in wenigen Wochen |
| 100042 | Über 80 % des Depots in einem Wertpapier; 100059, 100133 und einige weitere liegen über 30 % |
| 100088 | Girokonto 2.340 Euro im Minus, Rahmen 1.000 Euro; vier weitere Konten sind innerhalb ihres Rahmens überzogen |
| 100123 | Das Gehalt kam jeden Monat und bleibt seit August 2026 aus |
| 100201 | Geboren 1931, ruhendes Sparkonto mit über 84.000 Euro; insgesamt 12 ruhende Konten |

Der Simulator lässt die Konten und Depots dieser Kunden in Ruhe. Die Datei bleibt begrenzt: Nach
20.000 neuen Buchungen setzt sich die Bank auf die Ausgangsdaten zurück, und von `ereignisse`
bleiben die letzten 2.000 Zeilen.

## Ausrollen

1. Ordner `demo-bank/` auf den M4 bringen und dort `./install.sh` ausführen (über InfraScout).
2. Tunnel: `demo-bank.alexklinsky.dev` auf `http://127.0.0.1:8770`, nur `/mcp` und `/health`.
3. Prüfen: `curl https://demo-bank.alexklinsky.dev/health`.
4. Das Stück unten in das Manifest aufnehmen (`setup/channels/*.json`) und das Manifest veröffentlichen.
   Damit die Geräte den Namen „Demo-Bank“ zeigen, brauchen sie brain-setup ab der Version mit
   `name` und `description` im Manifest.

### Eintrag im Manifest

Die Datei `manifest-fragment.json` enthält genau das. `setup/faehigkeiten_vorgabe_test.go` liest sie.

```json
{
  "config": {
    "settings": [
      { "path": "/mcp/servers/demo-bank/type", "value": "remote" },
      { "path": "/mcp/servers/demo-bank/url", "value": "https://demo-bank.alexklinsky.dev/mcp" },
      { "path": "/mcp/servers/demo-bank/headers", "value": { "Authorization": "Bearer {file:nutzer.key}" } },
      { "path": "/mcp/servers/demo-bank/oauth", "value": false }
    ]
  },
  "faehigkeiten": {
    "connectors": {
      "demo-bank": {
        "mode": "ask",
        "name": "Demo-Bank",
        "description": "Erfundene Kunden, Konten, Depots und Buchungen einer Bank zum Ausprobieren"
      }
    }
  }
}
```

Die vier Einträge unter `settings` kommen zu den vorhandenen dazu. Es sind vier einzelne Felder und
nicht ein ganzes Objekt, damit ein „Aus“ des Benutzers das nächste Update übersteht. Der Schlüssel
ist der persönliche Nutzerschlüssel, den jedes Gerät schon hat (`nutzer.key` im Konfigurationsordner
von opencode). `mode: "ask"` heißt „Auf Anfrage“ als Vorgabe. Der Benutzer kann die Stufe ändern.

## Tests

```sh
python3 -m unittest discover -s tests                 # Daten, SQL-Sperre, Simulator, Dienst, Ereignisse
python3 tools/opencode_probe.py <leerer Ordner>       # echtes opencode mit Modell-Attrappe
python3 tools/opencode_probe.py <leerer Ordner> --modelle rhapsody-4.1,canto-4
cd ../setup && BRAIN_SETUP_NO_AGENT=1 BRAIN_SETUP_DEMO_BANK_PROBE=<leerer Ordner> go test -run TestDemoBankProbe -v -timeout 15m .
```

Die beiden Proben starten eigene Dienste auf eigenen Ports und beenden sie wieder. Nach jedem
Update von opencode wiederholen.
