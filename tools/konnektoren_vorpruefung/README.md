# Vorprüfung „Skills und Konnektoren“

Werkzeuge zu Stufe 0 aus `docs/plan-skills-konnektoren.md`. Das Ergebnis steht in
`docs/plan-skills-konnektoren-0-ergebnis.md`. Nach jedem Update von opencode neu laufen lassen.

## Wiederholen

```sh
python3 tools/konnektoren_vorpruefung/vorpruefung.py /pfad/zu/einem/leeren/Scratch-Ordner
python3 tools/konnektoren_vorpruefung/vorpruefung.py /pfad/zum/Scratch-Ordner --modelle rhapsody-4.1,canto-4
```

Der erste Aufruf läuft nur gegen eine Modell-Attrappe (keine Kosten, etwa zwei Minuten). Der zweite
schickt zusätzlich echte Anfragen über einen Mitschnitt-Proxy an den LLM-Router.

Das Skript startet einen eigenen opencode-Dienst (Port 18940) mit eigener Konfiguration und eigenen
Daten im Scratch-Ordner (`XDG_CONFIG_HOME`, `XDG_DATA_HOME`, `XDG_STATE_HOME`, `XDG_CACHE_HOME`).
`~/.config/opencode` wird nur gelesen. Am Ende beendet es alle gestarteten Prozesse.

Jede Zeile der Ausgabe beginnt mit `OK`, `ANDERS` oder `INFO`. `ANDERS` heißt: opencode verhält sich
anders als am 06.12.2026 mit 2.4.4 gemessen.

## Dateien

| Datei | Zweck |
|---|---|
| `vorpruefung.py` | Die Probe: baut die Konfiguration, startet alles, prüft Punkt für Punkt |
| `probe_mcp.py` | Test-Konnektor ohne Abhängigkeiten: 2 Werkzeuge, Ereignisse (SEP-3415); stdio, HTTP mit Schlüssel (`--token`), HTTP mit OAuth-Attrappe (`--oauth`) |
| `mock_llm.py` | Modell-Attrappe: schneidet jede Anfrage mit und ruft auf Zuruf (`CALL <werkzeug> <json>`) ein Werkzeug auf |
| `record_proxy.py` | Mitschnitt-Proxy vor dem LLM-Router: Anfrage, Cache-Zähler und Zeit bis zur ersten Antwort |
| `probe-plugin/` | Plugin, das mitschreibt, was die Hooks bekommen; kann einen Satz in den Systemtext schreiben und Aufrufe ablehnen |
| `skills/probe-skill/` | Test-Skill |
