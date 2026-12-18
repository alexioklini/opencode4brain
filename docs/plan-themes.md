# Plan: umschaltbare Themes in Brain Agent

Stand 18.12.2026 · freigegeben mit den Antworten unten · Umsetzung nach dem Ausrollen von opencode 2.6.4

## Ziel

Nutzer wählen in Brain Agent ein Erscheinungsbild, das sich so vertraut wie möglich anfühlt wie
die Chat-Programme, die sie kennen:

- **Claude Desktop**
- **ChatGPT Desktop**
- **Microsoft Copilot**
- **Lumo** (Proton, lumo.proton.me), ergänzt am 18.12.2026

Das betrifft Farben, Schrift, Abstände, Rundungen, die Form der Nachrichten und der Eingabe sowie
die Seitenleiste, jeweils in Hell und Dunkel. Funktion und Bedienung bleiben gleich. Ein Theme
ändert nur, wie Brain Agent aussieht, nicht was es kann.

## Ausgangslage

- **Fenster:** `setup/ui/app.css` (996 Zeilen) arbeitet schon mit Farbvariablen (`--bg`,
  `--card`, `--text`, `--brand` …) für Hell und Dunkel (`data-scheme`). Heute ist das der
  »Claude-Look« seit setup 0.14.0.
- **Chat-Ansicht:** `chatview.css` ist ein eigener Rahmen. Sie bekommt Hell/Dunkel per Nachricht
  `{brain: 'scheme'}`. Mit opencode 2.6.4 ist sie die einzige Chat-Ansicht; `embed.css` fällt weg.
- **Feste Farben:** Noch rund 40 Stellen sind hart kodiert (28 in `app.css`, 10 in
  `chatview.css`, 3 in `app.js`).
- **Feste Schriften:** Die Schriften sind fest eingetragen (Systemschrift, Georgia für die
  Begrüßung).
- **Weitere Oberflächen:** Der PII-Prüfdialog, die Ansichten (`/__brain/board`), die
  Sicherheit-Ansicht und die Neuigkeiten nutzen dieselben Variablen nur teilweise.

## Grenzen (wichtig)

- **Keine Marken:** keine Logos, Produktnamen im Fenster, App-Symbole oder geschützten Grafiken
  der drei Hersteller. Das Brain-Agent-Symbol bleibt.
- **Keine fremden Schriftdateien:**
  - Claude (Anthropic Sans/Serif) und ChatGPT (OpenAI Sans bzw. Söhne) nutzen lizenzierte
    Schriften, die wir nicht mitliefern dürfen.
  - Stattdessen nehmen wir die Systemschrift oder freie Schriften mit ähnlichem Charakter
    (OFL-Lizenz), lokal mitgeliefert und ohne Laden aus dem Netz.
  - Segoe UI Variable (Copilot unter Windows) ist auf Windows-Geräten vorhanden. Auf dem Mac
    braucht es einen Ersatz.
- **Namen der Themes:** nur neutrale Namen ohne Produktbezug, auch nicht im Untertitel
  (Entscheidung 18.12.2026): »Brain«, »Warm«, »Klar«, »Fluent«, »Violett«. Welches Theme
  welchem Vorbild folgt, steht nur hier im Plan, nicht im Programm.
- **Barrierefreiheit:** Jedes Theme muss in Hell und Dunkel den Kontrast nach WCAG AA einhalten
  (Text 4,5:1, große Schrift und Bedienelemente 3:1). Das wird automatisch geprüft. Wo das
  Original weniger Kontrast hat, gewinnt der Kontrast.

## Umfang je Theme (»Design-Tokens«)

| Gruppe | Beispiele |
|---|---|
| Farben | Hintergrund, Fläche, Seitenleiste, Linie, Text, gedämpft, Akzent, Link, Auswahl, Zustände (ok/warn/fehler/info) mit Hell und Dunkel |
| Schrift | Familie für Text, Überschriften, Code; Größen (Basis, klein, Titel); Zeilenhöhe; Gewichte |
| Form | Rundungen (Knöpfe, Karten, Eingabe, Nachrichten), Schatten, Linienstärke der Symbole |
| Abstände | Dichte der Seitenleiste, Breite des Chat-Verlaufs, Abstand zwischen Nachrichten |
| Chat-Gestalt | eigene Nachricht als Blase oder Fläche, Antwort ohne/mit Fläche, Eingabe als Pille oder Kasten, Lage von Senden/Anhängen, Denken-Block, Werkzeugzeilen, Code-Blöcke |
| Seitenleiste | Breite, Gruppenüberschriften, Hervorhebung des aktiven Chats, Suchfeld |

Die Chat-Gestalt geht über Farben hinaus. Gelöst wird sie mit wenigen Klassen je Theme
(`data-theme` am `<html>`), nicht mit einer eigenen Seite je Theme. Die Bedienung bleibt
überall gleich.

## Die vier Themes (Vorschlag)

Die Werte werden nicht geraten. Wir messen sie an Bildschirmfotos der echten Programme, in Hell und
Dunkel, an denselben Stellen: Verlauf, Eingabe, Seitenleiste, Einstellungen.

1. **Brain (bisher):** der heutige Stand, unverändert, als Vorgabe für alle, die nichts wählen.
2. **Warm (wie Claude):**
   - Farben: cremefarbener, warmer Grund und Tinte als Akzent; im Dunkeln warmes Grau.
   - Schrift: Serifenschrift für Begrüßung und Antworttext möglich (freie Schrift wie Source
     Serif oder Literata), sonst Systemschrift.
   - Chat: eigene Nachricht als dezente Fläche, Eingabe als großer gerundeter Kasten.
3. **Klar (wie ChatGPT):**
   - Farben: neutral Weiß bzw. Grau, sehr zurückhaltend, Akzent Schwarz bzw. Weiß.
   - Schrift: Systemschrift oder Inter.
   - Chat: eigene Nachricht als graue Blase rechts, Antwort ohne Fläche, Eingabe als Pille mit
     rundem Senden-Knopf, schmale Seitenleiste mit dichter Liste.
4. **Fluent (wie Copilot):**
   - Farben: Fluent-Farbwelt, helle Flächen mit leichter Tiefe; Akzent aus der Copilot-Palette,
     als eigene Abwandlung, nicht als Logo-Verlauf.
   - Schrift: Segoe UI Variable unter Windows, auf dem Mac Systemschrift.
   - Form: größere Rundungen, weiche Schatten.
   - Chat: eigene Nachricht als farbige Blase.

5. **Violett (wie Lumo):** Proton-Farbwelt mit Violett als Akzent, ruhige dunkle Flächen im
   Dunkelmodus, gerundete Eingabe. Ohne Maskottchen und ohne Proton-Logo.

Kein Theme »Hoher Kontrast« (Entscheidung 18.12.2026).

## Wo umgeschaltet wird

- **Wo:** »Einstellungen → Darstellung → Theme« mit kleinen Vorschaubildern je Theme. Hell,
  Dunkel und Automatisch bleiben daneben.
- **Wirkung:** sofort, ohne Neustart.
- **Speicherort:** je Gerät in `settings.json` (`theme`).
- **Vorgabe:** eine Vorgabe für neue Geräte über das Manifest (`theme`), so wie heute
  `chatFrontend`. Eine eigene Wahl gewinnt immer.
- **Weitergabe:** Fenster, Chat-Ansicht, Ansichten-Rahmen und PII-Dialog bekommen das Theme
  über dieselbe Nachricht wie heute Hell/Dunkel (`{brain: 'scheme', theme}`).
- **Terminal Agent:** bleibt unverändert (Entscheidung 18.12.2026).
- **Vorgabe:** »Brain« für alle Geräte, keine eigene Bank-Vorgabe (Entscheidung 18.12.2026).

## Umsetzung in Schritten

| Schritt | Inhalt | Durchlaufzeit |
|---|---|---|
| 1. Tokens | alle festen Farben und Schriften in Variablen überführen (Fenster, Chat-Ansicht, Ansichten, PII-Dialog, Sicherheit); Test, der neue feste Farben verbietet; Aussehen danach unverändert (Bildvergleich vorher/nachher) | ~30 Min. |
| 2. Theme-Rahmen | `data-theme`, Auswahl in den Einstellungen mit Vorschau, Weitergabe an alle Rahmen, Manifest-Vorgabe | ~30 Min. |
| 3. Messen | Bildschirmfotos der vier Vorbilder selbst machen (Hell/Dunkel): Claude und ChatGPT auf diesem Mac, falls installiert, sonst im Browser; Copilot auf win-test; Lumo im Browser ohne Anmeldung. Nur zum Messen, die Fotos kommen nicht ins Repository. Werte als Token-Tabellen festhalten | ~45 Min. |
| 4. Themes | Warm, Klar, Fluent, Violett mit Chat-Gestalt; freie Schriften lokal einbinden | ~1–1½ Std. |
| 5. Prüfen | Bildvergleich je Theme × Hell/Dunkel in Chrome headless, Kontrast-Prüfung automatisch, Durchlauf aller Seiten | ~30 Min. |
| 6. VMs | Beta, auf mac-test (WKWebView) und win-test (WebView2) jedes Theme einmal durch alle Seiten, dazu die Kurzabnahme | ~1 Std. je Beta |

Gesamt etwa **4–5 Stunden** Durchlaufzeit (Agenten parallel, Schritte 1–2 und 3 gleichzeitig), mit 1–2 Betas; eine Korrekturrunde kostet ~1 Std. mehr. Schritt 1 lohnt sich auch ohne neue
Themes: Er räumt die festen Farben auf.

## Risiken

- **Nähe zum Original:** Wir kommen in Farben, Formen und Abständen nah heran, nicht in den
  Schriften der Hersteller. Ganz gleich wird es deshalb nicht aussehen.
- **Pflege:** Jedes neue Element der Oberfläche muss in allen Themes gut aussehen. Das sichern
  der Test gegen feste Farben und die Bildvergleiche.
- **Änderungen der Originale:** Die drei Programme ändern ihr Aussehen regelmäßig. Wir
  gleichen nur bei Bedarf nach, nicht automatisch.

## Entscheidungen (18.12.2026)

1. Namen: neutral, ohne Produktbezug.
2. Vorlagen: Ich mache die Bildschirmfotos selbst.
3. Terminal Agent: unverändert.
4. Kein Theme »Hoher Kontrast«.
5. Vorgabe bleibt »Brain«. Zusätzlich ein Theme nach Lumo (»Violett«).
