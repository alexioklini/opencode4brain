# Auftrag 4.0: Modelltest für Ansichten

Stand 04.12.2026 · **erledigt**, Ergebnis in `docs/plan-ansichten-4.0-ergebnis.md`. Gehört zu `docs/plan-ansichten.md`
(Phase 4, Schritt 4.0). Danach entscheidet sich das Format für 4.1.

## Fragen, die 4.0 beantwortet

1. **Format:** Liefern die Modelle hinter dem Router eine gültige Seite eher als **JSON** (Skizze
   im Plan, Abschnitt „Format der Seite“) oder als **OpenUI Lang**?
   - gemessen: gültig beim ersten Mal, gültig nach Reparatur (höchstens 3 Runden mit Fehlerliste),
     Tokens und Zeit je Aufgabe
2. **Gespür:** Merkt das Modell von selbst, wann eine Ansicht passt und wann Text besser ist?
   Gemischte Aufgaben ohne Hinweis, darunter kurze Fragen, die Text bleiben sollen.
3. **Weg A:** Lässt sich ein `brain-ansicht`-Block in der Chat-Oberfläche von opencode 2.4.3
   zuverlässig finden und ersetzen (`setup/ui/embed.js`, MutationObserver)? Ergebnis:
   trägt / trägt nicht, mit Begründung.

## Aufgaben

Die Einsatzzwecke **1–10** aus der Tabelle im Plan (Nr. 11 und 12 sind Abläufe der App und
nicht Teil des Tests). Je Zweck eine realistische Aufgabe mit kleinen, erfundenen Bankdaten
(keine echten Kundendaten): Prompt plus Daten als Datei bzw. im Prompt. Dazu für Frage 2 rund
zehn Aufgaben ohne Hinweis auf das Format, etwa die Hälfte davon soll Text bleiben.

## Modelle

Über den LLM-Router (`~/.config/opencode/llmrouter.url`, Schlüssel `llmrouter.key`, beide nicht
ins Repo). Getestet werden die Namen, die die Nutzer in opencode sehen:

| Name | Zielmodell |
|---|---|
| rhapsody-4.1 (Standard) | deepseek-v4.1-flash |
| elegy-5.3 (Schnell, `small_model`) | glm-5.3-flash |
| epos-5.3 (Top-Tier) | glm-5.3 |
| saga-3.5 (Komplex) | mistral-medium-3.5 |
| ballad-4 (Einfach) | mistral-small-latest |
| canto-4 (Lokal) | qwen3.6-35b-a3b:16gb |

Die Claude-Modelle laufen höchstens als Vergleich mit. Vor dem Start mit
`GET /v1/models` prüfen, ob die Namen noch so heißen. Der Router läuft auf dem M4 (Produktion);
der Test ist nur lesender Verkehr und braucht kein InfraScout. Admin-Arbeiten am M4 dagegen
nur über InfraScout.

## Vorgehen

1. Skript `tools/ansichten_modelltest.py` (nur Standardbibliothek, OpenAI-kompatibles
   `/v1/chat/completions`). Aufgaben in `tools/ansichten_modelltest/aufgaben/*.json`.
2. Zwei Systemprompts mit gleichem Inhalt: Bausteinliste als JSON-Schema-Kurzfassung bzw. als
   OpenUI-Lang-Kurzfassung. Die OpenUI-Grammatik aus `thesysdev/openui` lesen (Klon nur in den
   Scratchpad, nichts installieren: das npm-Paket meldet sich bei PostHog).
3. Prüfer für beide Formate im Skript: Bausteine, Felder, Bezüge auf Datensätze und Spalten,
   Ausdrücke (Liste im Plan). Die Fehler gehen als Liste mit Code und Stelle in die
   Reparaturrunde – so, wie es später `board-check` tut.
4. Jede Aufgabe je Modell und Format dreimal (Streuung). Ergebnis als Tabelle in
   `docs/plan-ansichten-4.0-ergebnis.md`, Rohdaten nicht ins Repo.
5. Weg A: In der App einen Chat öffnen, eine Antwort mit `brain-ansicht`-Block erzeugen und im
   Browser prüfen, wo der Block im DOM landet, ob er beim Streamen stabil bleibt und ob er nach
   Neuladen und Sitzungswechsel wiedergefunden wird. Nur ausprobieren, nichts ausrollen.

## Entscheidungsregel

- JSON bleibt, wenn es bei den Standardmodellen (rhapsody, elegy) nach Reparatur mindestens so
  oft gültig ist wie OpenUI Lang. OpenUI Lang nur bei klarem Vorsprung (mehr als 10 Punkte).
- Modelle, die auch nach Reparatur unter 80 % bleiben, bekommen im Skill den Hinweis, Ansichten
  nur auf Nachfrage zu liefern, oder der Skill empfiehlt ein anderes Modell.
- Ergebnis und Entscheidung in `docs/plan-ansichten.md` eintragen (Abschnitt „Entscheidungen“),
  dann weiter mit 4.1.

## Regeln, die dabei gelten

- Keine eigenen Plugin-Werkzeuge; später Skill plus Programm.
- Doku vor jedem Commit aktualisieren (README, betroffene docs).
- Kein Release in 4.0. Wenn später etwas in die Oberfläche geht: vorher Pflichtprüfung auf
  Interna, Fachbegriffe und unnötige Beschreibungen (App und Router-Oberfläche).
