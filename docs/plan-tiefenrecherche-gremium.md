# Plan: Tiefenrecherche und Expertengremium (Betreiber-Entscheidungen 22.12.2026)

Zwei Fähigkeiten auf Abruf. Sie bauen auf dem Skill »recherche« (Quellenregeln) und dem Ablauf von
»Gründlich prüfen« (Kostenkarte, eigener Unter-Agent) auf. Synthese und Ausführung übernimmt immer das
**Chatmodell** des Chats.

## Entscheidungen

| Frage | Entscheidung |
|---|---|
| Websuche | erlaubt; Suchbegriffe gehen ungedeckt an den Suchanbieter (PII betrifft nur den Weg zum und vom LLM) |
| Wer | jeder |
| Stufe im Manifest | beide »Nachfragen« (auf Abruf), nicht »Immer an«; »recherche« bleibt »Immer an« |
| Umfang Tiefenrecherche | »Kompakt« (~10 Quellen) und »Ausführlich« (~30 Quellen) |
| Gremium-Experten | die stärksten freigegebenen Modelle des Keys (nicht Flash), im Router je Key einstellbar |
| Synthese/Ausführung | das Chatmodell |
| »Epos Expertengremium« | kommt aus der Modellliste (Manifest), Epos bleibt |

## Gemeinsamer Ablauf

1. **Start nur auf Wunsch:** `/tiefenrecherche <Frage>` bzw. `/gremium <Frage>`, oder der Skill ist im
   Chat zugeschaltet und die Nutzerin bzw. der Nutzer verlangt ihn ausdrücklich. Das Modell bietet beides
   höchstens an.
2. **Kostenkarte** (`question`-Werkzeug, wie bei »Gründlich prüfen«):
   - Tiefenrecherche: der Plan in 3–6 Teilfragen, dann »Kompakt · ~3 Min. · bis X €«,
     »Ausführlich · ~10 Min. · bis Y €«, »Abbrechen«.
   - Gremium: die Experten (Anzeigenamen), dann »Starten · bis Z €«, »Abbrechen«.
   - Die Beträge liefert der Router (`GET /v1/kosten/schaetzung?art=…&umfang=…`) aus den Preisen der
     Modelle des Keys, dem Kontext des Chats und dem Umfang. »bis« ist die Obergrenze.
3. **Harte Obergrenze im Router:** Der Unter-Agent läuft in einer eigenen Sitzung. Seine Anfragen tragen
   `metadata.llmrouter_budget_cents`. Der Router summiert die Kosten der Sitzung. Ab 80 % hängt er an die
   Antwort einen Hinweis »Budget fast erreicht – jetzt abschließen« an; ab 100 % lehnt er weitere Aufrufe
   mit einem eigenen Fehler ab. Teurer als angezeigt wird es nie.
4. **Bericht im Chat** nach den Regeln von »recherche« (Herkunft je Zahl, »Quellen« am Ende), dazu die
   tatsächlichen Kosten (»hat 0,47 € gekostet«). Sie zählen zum Tagesbudget des Keys.
5. Auf Wunsch zusätzlich als Datei über office-create.

## Tiefenrecherche

- **Unter-Agent `rechercheur`**, wie der `pruefer` von opencode4brain in die Konfiguration geschrieben;
  Modell = das Chatmodell. Werkzeuge: lesen, Wissen, Konnektoren (nur lesen), `websearch`, `webfetch`;
  kein Schreiben außer dem Bericht im Arbeitsordner des Chats, keine Shell außer office-files' Helfer.
- **Ablauf:** Teilfragen → je Teilfrage suchen und lesen (Web nur, wenn die Frage öffentlich ist oder
  Nutzende es wollen) → Widersprüche gegenprüfen → Lücken nachsuchen, solange das Budget reicht →
  Bericht: Kurzfassung, je Teilfrage ein Abschnitt, offene Punkte, Quellen.
- Kompakt: bis ~10 gelesene Quellen; Ausführlich: bis ~30.
- Am Ende das Angebot »vom Gremium prüfen lassen«.

## Expertengremium

- **Router:** neuer Endpunkt `POST /v1/gremium` (nur Entwürfe, keine Synthese): Frage + Kontext (was
  der Chat gelesen hat, gekürzt) → die Experten der Key-Richtlinie antworten parallel → Antwort:
  Einzelmeinungen mit Anzeigenamen, Dauer und Kosten. Nutzt `moa.py` (Experten, Budget, Spuren).
  Gedeckt wie jeder Weg zu einem LLM (Vault).
- **Plugin:** Skill `gremium` ruft den Endpunkt über ein kleines Programm auf; die **Synthese schreibt
  das Chatmodell** im Chat: Einigkeit, Abweichungen, Empfehlung; darunter jede Einzelmeinung
  aufklappbar (`<details>`), mit Modellname.
- Das bisherige MoA-Vorspiel (`metadata.llmrouter_moa` vor jedem Aufruf) bleibt im Router, wird von
  Brain Agent aber nicht mehr verwendet.

## Reihenfolge

1. Manifest: `epos-5.3-moa` entfernen (nächste Beta), README-Stellen anpassen.
2. Router: Budget je Sitzung (`llmrouter_budget_cents`), Kostenschätzung, `/v1/gremium`; Tests; Release
   über InfraScout.
3. Plugin: Skills `tiefenrecherche` und `gremium`, Agent `rechercheur`, Befehle, Kostenkarte; Manifest
   »Nachfragen«; Tests.
4. Abnahme (neuer Bereich `tiefenrecherche-kurz`, erfundene Daten und eine öffentliche Frage), dann stable.
