# Plan: umschaltbare Themes in Brain Agent

Stand 18.12.2026 · Entwurf zur Freigabe · Umsetzung erst nach dem Ausrollen von opencode 2.6.4

## Ziel

Nutzer wählen in Brain Agent ein Erscheinungsbild, das sich so vertraut wie möglich anfühlt wie
die Chat-Programme, die sie kennen:

- **Claude Desktop**
- **ChatGPT Desktop**
- **Microsoft Copilot**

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
- **Namen der Themes:** Vorschlag sind neutrale Namen mit Untertitel im Auswahlfeld:
  - »Warm« (wie Claude)
  - »Klar« (wie ChatGPT)
  - »Fluent« (wie Copilot)
  - »Brain« (bisher)

  Produktnamen im Programm könnten eine Verbindung zu den Herstellern nahelegen, die es nicht
  gibt (siehe offene Frage 1).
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

Optional als fünftes Theme: **Hoher Kontrast** für Barrierefreiheit (offene Frage 4).

## Wo umgeschaltet wird

- **Wo:** »Einstellungen → Darstellung → Theme« mit kleinen Vorschaubildern je Theme. Hell,
  Dunkel und Automatisch bleiben daneben.
- **Wirkung:** sofort, ohne Neustart.
- **Speicherort:** je Gerät in `settings.json` (`theme`).
- **Vorgabe:** eine Vorgabe für neue Geräte über das Manifest (`theme`), so wie heute
  `chatFrontend`. Eine eigene Wahl gewinnt immer.
- **Weitergabe:** Fenster, Chat-Ansicht, Ansichten-Rahmen und PII-Dialog bekommen das Theme
  über dieselbe Nachricht wie heute Hell/Dunkel (`{brain: 'scheme', theme}`).
- **Terminal Agent:** eigene Themes von opencode. Er ist nicht Teil dieses Plans (offene Frage 3).

## Umsetzung in Schritten

| Schritt | Inhalt | Aufwand |
|---|---|---|
| 1. Tokens | alle festen Farben und Schriften in Variablen überführen (Fenster, Chat-Ansicht, Ansichten, PII-Dialog, Sicherheit); Test, der neue feste Farben verbietet; Aussehen danach unverändert (Bildvergleich vorher/nachher) | ½ Tag |
| 2. Theme-Rahmen | `data-theme`, Auswahl in den Einstellungen mit Vorschau, Weitergabe an alle Rahmen, Manifest-Vorgabe | ½ Tag |
| 3. Messen | Bildschirmfotos der drei Programme (Hell/Dunkel), Werte als Token-Tabellen festhalten | ½ Tag (braucht Fotos, siehe offene Frage 2) |
| 4. Themes | Warm, Klar, Fluent mit Chat-Gestalt; freie Schriften lokal einbinden | 1–1½ Tage |
| 5. Prüfen | Bildvergleich je Theme × Hell/Dunkel in Chrome headless, Kontrast-Prüfung automatisch, Durchlauf aller Seiten | ½ Tag |
| 6. VMs | Beta, auf mac-test (WKWebView) und win-test (WebView2) jedes Theme einmal durch alle Seiten, dazu die Kurzabnahme | ½ Tag |

Gesamt etwa **3½–4 Tage** Arbeit, verteilt auf 2–3 Betas. Schritt 1 lohnt sich auch ohne neue
Themes: Er räumt die festen Farben auf.

## Risiken

- **Nähe zum Original:** Wir kommen in Farben, Formen und Abständen nah heran, nicht in den
  Schriften der Hersteller. Ganz gleich wird es deshalb nicht aussehen.
- **Pflege:** Jedes neue Element der Oberfläche muss in allen Themes gut aussehen. Das sichern
  der Test gegen feste Farben und die Bildvergleiche.
- **Änderungen der Originale:** Die drei Programme ändern ihr Aussehen regelmäßig. Wir
  gleichen nur bei Bedarf nach, nicht automatisch.

## Offene Fragen an dich

1. **Namen:** neutrale Namen mit Untertitel (»Warm – wie Claude«) oder nur neutrale Namen ohne
   Produktbezug?
2. **Vorlagen:** Lieferst du Bildschirmfotos der drei Programme in Hell und Dunkel (Verlauf mit
   Antwort, Eingabe, Seitenleiste)? Oder soll ich sie selbst machen, auf diesem Mac nur Claude
   und ChatGPT, falls installiert, und Copilot auf win-test?
3. **Terminal Agent:** mit passendem opencode-Theme je Auswahl oder unverändert lassen?
4. **Weiteres Theme:** zusätzlich »Hoher Kontrast«?
5. **Vorgabe:** für alle Geräte »Brain (bisher)« lassen, oder eine Bank-Vorgabe über das
   Manifest?
