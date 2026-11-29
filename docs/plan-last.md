# Plan: PII-Dienst für 70 gleichzeitige Nutzer

Stand 29.11.2026 · für eine neue Sitzung geschrieben, die nichts von der bisherigen weiß.

## Ziel

Der PII-Vault (`pii-vault/`) soll 70 gleichzeitig arbeitende opencode-Nutzer bedienen, ohne dass
jemand merklich wartet. Erkennung, Platzhalter, Entscheidungen und Prüfdialog bleiben fachlich
unverändert. Was der Dienst tut und wie, steht in [`docs/pii-schutz.md`](pii-schutz.md) – zuerst lesen.

**Fertig heißt** (gemessen mit `pii-vault/tools/bench.py`, 70 Nutzer, auf dem M4 oder einem
gleichwertigen Rechner ohne Nebenlast):

| Aufruf | Ziel Median | Ziel 95 % |
|---|---|---|
| unveränderter Verlauf (alles im Zwischenspeicher) | < 100 ms | < 500 ms |
| neue Eingabe (ein Absatz) | < 300 ms | < 1,5 s |
| Rückübersetzung vor einem Werkzeug, Platzhalterliste | < 20 ms | < 100 ms |
| neues Werkzeugergebnis, 20 KB mit 120 neuen Werten | < 3 s | < 10 s |

Die Zielwerte sind ein Vorschlag; vor Beginn mit dem Auftraggeber bestätigen.

## Ausgangslage (gemessen am 29.11.2026)

Lasttest mit `bench.py`: jeder Nutzer führt 3 Züge, je Zug eine neue Eingabe, ein neues
Werkzeugergebnis von 20 KB (120 Zeilen mit je einem Namen und einer Telefonnummer), dann der
unveränderte Verlauf und eine Rückübersetzung. Jeder Aufruf schickt den ganzen Verlauf
(Systemprompt 26 KB plus alles Bisherige).

| Aufruf | 1 Nutzer (Median) | 70 Nutzer (Median) | 70 Nutzer (95 %) |
|---|---|---|---|
| neue Eingabe | 37 ms | 3,6 s | 23 s |
| neues Werkzeugergebnis | 6,2 s | 111 s | 267 s |
| unveränderter Verlauf | 23 ms | 117 s | 274 s |
| Rückübersetzung | 1 ms | 381 ms | 814 ms |

42 von 70 Clients liefen in den Zeitüberlauf (300 s). Der Rechner war dabei durch andere Arbeit
belastet; die absoluten Werte sind zu hoch, das Bild stimmt.

Der Dienst ist ein Prozess (uvicorn, ein Worker), synchrone Endpunkte auf dem Thread-Vorrat,
eine Sperre (`Store.lock`, ein `RLock`) um Tresor, Datenbank **und Erkennung**.

## Vermutete Ursachen – zuerst messen, dann bauen

Der Dienst schreibt je Aufruf ein Protokoll (`events`, Art `anonymize`) mit `lock_wait_ms`,
`detect_ms`, `mask_ms`, `detected_texts`, `masked_texts`. `GET /v1/events` oder
`vault_ctl.py events --kind anonymize` zeigt es. Jede der folgenden Vermutungen ist damit oder mit
einem Profiler (`cProfile`, `py-spy`) zu belegen, bevor Code geändert wird.

1. **Aufnehmen neuer Werte ist teuer** (vermutlich der Grund für 6 s bei einem Nutzer):
   `SessionVault.register` schreibt je Wert einzeln und ruft `db.commit()` (fsync); `find`
   vergleicht jede neue Person mit allen bekannten (`_match_person`, RapidFuzz und Lautcode je
   Paar); `nz.aliases` und die Einfügungen laufen je Wert; `replace` schreibt neue Schreibweisen
   ebenfalls einzeln.
2. **Erkennung unter der Sperre** (`engine.anonymize`, Aufruf von `_detect` innerhalb
   `with self.lock`): Ein großer Text hält alle anderen Aufrufe an, auch die kurzen.
3. **Ein Prozess, ein Kern für spaCy:** Die Stufe „voll“ schafft insgesamt nur einen Kern.
4. **Beide Sprachmodelle je Text:** `detect._ner` rechnet jedes Stück mit dem deutschen und dem
   englischen Modell und verwirft danach die Funde der falschen Sprache.
5. **Deckung baut je Text ein Muster neu** (`_candidates` + `re.compile` in `replace`), bei
   vielen Werten eines Chats mit vielen Alternativen.
6. **Wartende Prüfungen halten Threads:** `/v1/review/{id}/wait` ist synchron und blockiert bis
   25 s; der Thread-Vorrat von Starlette/anyio ist begrenzt (Standard vermutlich 40, prüfen).
   Viele offene Prüfdialoge können damit den ganzen Dienst anhalten.
7. **Zwischenspeicher zu klein für viele Chats:** Erkennung 4 096, Deckung 8 192 Einträge für
   alle Chats zusammen; bei 70 Nutzern mit langen Verläufen verdrängen sie sich gegenseitig.
8. **Protokoll schreibt je Aufruf mit eigenem Commit** (`Store.event`).
9. **Ganzer Verlauf je Aufruf über das Netz:** je Modellanfrage mehrere hundert KB JSON vom
   Plugin zum Dienst, auch wenn alles im Zwischenspeicher liegt.

10. **Große Tabellen blähen einen Chat auf** (seit 0.4.0, `pii-schutz.md` Abschnitt 14): Eine
    Tabelle mit 5 000 Zeilen bringt über 14 000 Werte in den Chat. Gemessen: die erste Anfrage
    dauert 1,0 s, die Wiederholung 0,02 s – das Decken selbst ist schnell. Teuer werden die
    Nebenwege:
    - Das Plugin holt **je Modellantwort die ganze Platzhalterliste** des Chats
      (`GET /v1/sessions/{id}/tokens`, dann rund 23 000 Einträge) und sucht sie im Antwortstrom.
    - `/pii` und die Web-GUI listen jeden Wert einzeln (`/findings` 0,26 s, im Dialog unbenutzbar).
    - „Maskieren und merken“ für eine Spalte schreibt eine Entscheidung je Wert; `decisions`
      wächst mit jeder Tabelle, und das Nachschlagen je Chat lädt sie.
    - Nach einem neuen Wert im Chat wird die Tabelle neu gedeckt (0,22 s je Tabelle und Runde).
    - Das Laden eines solchen Chats nach einem Neustart dauert 0,18 s; bei 70 Nutzern mit Tabellen
      zählt das beim ersten Zugriff.

## Schritte in dieser Reihenfolge

Nach jedem Schritt: Tests grün, `bench.py` mit 1 und 70 Nutzern, Zahlen in dieses Dokument.

1. **Messgrundlage.** `bench.py` um eine Auswertung des Protokolls ergänzen (Summe und Verteilung
   von `lock_wait_ms`, `detect_ms`, `mask_ms`) und um ein zweites Profil ohne neue Werte (nur
   Fließtext), damit Erkennung und Aufnehmen getrennt sichtbar sind. Einen Lauf ohne Nebenlast
   als Bezugswert festhalten.
2. **Aufnehmen in einem Schritt.** Eine Transaktion je Aufruf statt eines Commits je Wert
   (`register`, `_add_surface`, `set_status`, `event`); SQLite auf WAL und `synchronous=NORMAL`
   prüfen. Personenvergleich über einen Index (Lautcode und Anfangsbuchstabe → Kandidaten) statt
   über alle Personen. Erwartung: der Einzelnutzer-Wert für das Werkzeugergebnis fällt deutlich.
3. **Erkennung aus der Sperre.** `_detect` vor dem Sperrabschnitt ausführen (hängt nur vom Text
   ab); der Erkennungs-Zwischenspeicher bekommt eine eigene kleine Sperre; gleichzeitige
   Erkennung desselben Texts zusammenlegen. Die Sperre bleibt für Entscheidungen, Tresor und
   Deckung. Erwartung: kurze Aufrufe warten nicht mehr auf fremde große Texte.
4. **Warten ohne Thread.** `/wait` als `async` mit `asyncio.Event` (Zustandswechsel der Prüfung
   weiter unter der Sperre), dazu den Thread-Vorrat ausdrücklich setzen. Test: 100 gleichzeitig
   offene Prüfungen, `/health` und `/v1/anonymize` antworten weiter.
5. **Erkennung auf mehrere Prozesse.** Ein Prozess-Vorrat mit je eigenem `Detector`; Zustand,
   SQLite und Zwischenspeicher bleiben im Hauptprozess. Zahl der Prozesse einstellbar. **Vorher
   den Speicherbedarf je Prozess messen** (beide `lg`-Modelle; der Dienst belegt heute rund
   0,8–1,7 GB) – der M4 hat 24 GB und teilt sie mit Router und lokalem Modell. Alternative
   prüfen: kleinere Modelle (`md`) oder nur das deutsche Modell im Zusatzprozess.
6. **Nur das passende Sprachmodell.** Sprache je Zeile vor der Erkennung bestimmen und nur dieses
   Modell rechnen. Absicherung durch `tests/test_presidio.py`; Erkennungsqualität darf nicht
   sinken (gleiche Funde auf den Testtexten).
7. **Deckung.** Das Suchmuster je Chat-Stand vorhalten statt je Text neu zu bauen, oder die Werte
   über einen Mehrfach-Sucher (Aho-Corasick) vorfiltern. Nur wenn die Messung nach Schritt 2–5
   zeigt, dass `mask_ms` zählt.
8. **Zwischenspeicher.** Größe einstellbar und für 70 Chats bemessen; Speicherverbrauch messen.
9. **Weniger über das Netz** (nur wenn nötig): Das Plugin schickt je Text zuerst nur die
   Prüfsumme; der Dienst fordert nur an, was er nicht kennt. Das Plugin bleibt dabei ohne
   Zustand. Größerer Eingriff in `src/core.js`/`src/server.js`; erst nach den Schritten davor.
10. **Große Tabellen.**
    - Platzhalterliste je Antwort verkleinern: Der Dienst liefert nur die Platzhalter, die in der
      gerade gesendeten Anfrage vorkamen (er kennt sie aus dem letzten `anonymize` des Chats),
      oder das Plugin fragt nur die Platzhalter ab, die im Antwortstrom tatsächlich auftauchen.
      Das Plugin bleibt ohne Zustand über die Antwort hinaus.
    - `/findings` blättert und fasst Werte aus Spalten zu Gruppen zusammen; die Dialoge zeigen
      Spalten als eine Zeile.
    - Entscheidungen für Spalten als **eine Regel** statt je Wert: fachlich beschrieben in
      [`plan-nutzer.md`](plan-nutzer.md), Abschnitt „Spalten“. Wenn dieses Vorhaben zuerst
      kommt, hier nur den Zwischenschritt umsetzen (Entscheidungen aus Spalten kennzeichnen) und
      messen, ab welcher Größe von `decisions` das Nachschlagen zählt.
    - `bench.py` um ein Profil „Tabelle“ ergänzen (z. B. jeder zehnte Nutzer liest eine Tabelle
      mit 2 000 Zeilen) und Obergrenzen festlegen, ab denen eine Tabelle nur noch in der Stufe
      „schnell“ oder gar nicht mehr spaltenweise behandelt wird.
11. **Abschlussmessung** auf dem M4 mit 70 Nutzern, Ergebnis in `docs/pii-schutz.md`
    (Abschnitt Zwischenspeicher/Leistung) und hier.

## Zielumgebung in Produktion: Windows Server

Entscheidung des Auftraggebers (29.11.2026): In Produktion läuft der PII-Dienst **auf einem
eigenen Windows Server, getrennt vom M4**. Der M4 ist dann nur noch für Inferenz und LLM-Router
zuständig. Der M4 bleibt bis dahin die Entwicklungs- und Testumgebung.

Was das für dieses Vorhaben heißt:

- **Der Speicherengpass des M4 entfällt** (kein lokales Modell daneben). Die Zahl der
  Erkennungsprozesse richtet sich nach Kernen und Speicher des Windows-Servers; beides vor
  Schritt 5 erfragen.
- **Mehrere Prozesse unter Windows starten per `spawn`, nicht per `fork`:** Jeder Prozess lädt
  die Sprachmodelle selbst (Startzeit, Speicher je Prozess messen), und alles, was an die
  Prozesse übergeben wird, muss übertragbar sein. Den Prozess-Vorrat von Anfang an so bauen und
  unter Windows testen, nicht erst am Ende.
- **Der Dienst ist heute auf macOS zugeschnitten.** Zu ergänzen, ohne die macOS-Fassung zu
  verlieren:
  - Installation und Start als Windows-Dienst (z. B. NSSM oder ein geplanter Task) statt
    `install.sh` und launchd; ein `install.ps1`.
  - Der wöchentliche Aufräumlauf als geplanter Task.
  - Schutz von Datenbank, Zugangsschlüssel und GUI-Passwort über NTFS-Rechte: `os.chmod(…, 0o600)`
    bewirkt unter Windows fast nichts (`app.py`, `gui.py`, `vault_ctl.py`).
  - Pfade (`~/.pii-vault` → Profil des Dienstkontos), Zeilenenden, Kodierung der Konsole in
    `vault_ctl.py`.
  - Die Tests unter Windows laufen lassen (pytest; `test/e2e.mjs` nutzt Unix-Annahmen wie
    `printf` in einem Shell-Befehl).
- **Transport:** Zwischen opencode-Rechnern, Router und einem eigenen Server reicht
  unverschlüsseltes HTTP nicht mehr. TLS vor dem Dienst (Zertifikat, Reverse Proxy oder uvicorn
  mit Zertifikat) gehört zur Produktivsetzung; Windows-Firewall nur für die nötigen Quellen öffnen.
- **Abschlussmessung** (Schritt 11) auf dem Windows-Server wiederholen; die Zielwerte gelten dort.
- **Web-GUI:** `pii.alexklinsky.dev` zeigt dann auf den Windows-Server; der Cloudflare-Tunnel auf
  dem M4 ist dafür nicht mehr der richtige Ort.

## Was sich nicht ändern darf

- Fachliches Verhalten: gleiche Funde, gleiche Platzhalter, gleiche Entscheidungen. Alle
  vorhandenen Tests bleiben unverändert grün (`cd pii-vault && .venv/bin/python -m pytest tests -q`,
  `npm run -s check`, `node test/e2e.mjs`).
- Alle Daten liegen im Dienst; das Plugin speichert nichts. Kein Polling in den Oberflächen.
- Das Protokoll enthält nie Texte oder echte Werte.
- Änderungen an der Datenbank nur ergänzend; die Datenbank auf dem M4 (`~/.pii-vault/vault.db`)
  muss ohne Handarbeit weiterlaufen.
- Zwischenspeicher müssen richtig bleiben: Eine Entscheidung oder ein neuer Wert macht genau das
  ungültig, was sich ändern kann (siehe Abschnitt Zwischenspeicher in `pii-schutz.md`).

## Betrieb und Ausrollen

- Der Dienst läuft auf dem M4 unter `~/pii-vault` (launchd `dev.piivault.server`, Port 8765).
  Verwaltung des M4 **nur über InfraScout**.
- Der InfraScout-Worker auf dem M4 kann keine Rechner im LAN ansprechen. Bewährter Weg: per
  InfraScout einen einmaligen Empfänger auf dem M4 öffnen (Python-Socket, Port 18999), das Paket
  vom Entwicklungsrechner mit `nc` schicken, Prüfsumme auf dem M4 prüfen, entpacken,
  `launchctl kickstart -k gui/<uid>/dev.piivault.server`.
- Lasttest nicht gegen die laufende Instanz mit echten Chats: eigene Instanz mit eigenem
  `PII_VAULT_HOME` und Port starten.

## Offene Punkte für den Auftraggeber

- Zielwerte bestätigen (Tabelle oben) und das Lastprofil: Wie groß und wie häufig sind
  Werkzeugergebnisse im Alltag wirklich? Das Protokoll des laufenden Dienstes liefert nach
  einigen Tagen echte Zahlen.
- Ausstattung des Windows-Servers (Kerne, Arbeitsspeicher, Windows-Version, vorhandenes Python)
  und wer ihn verwaltet (InfraScout-Knoten oder ein anderer Weg).
- Nutzer, Teams und getrennte Zugangsschlüssel sind ein eigenes Vorhaben:
  [`docs/plan-nutzer.md`](plan-nutzer.md). Beide Vorhaben berühren `engine.py`; nacheinander
  umsetzen, die Last zuerst.
