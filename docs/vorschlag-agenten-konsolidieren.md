# Vorschlag: Agenten zusammenführen – ein Agent, eine Wahl des Ergebnisses, feste Fähigkeiten

Stand 07.12.2026 · Entwurf mit den Entscheidungen vom 07.12. · nichts davon ist gebaut · Entwurf zum
Ansehen: [`agenten-konsolidiert-mockup.html`](../agenten-konsolidiert-mockup.html)

**Anlass.** Heute gibt es drei Dinge, die sich ähnlich anfühlen und verwechselt werden: Agent mit Formular,
Auswertung (technisch ein Agent mit Ausgabe `board`, aber eigene Liste) und Ansicht im Chat (mit eigenem
Formular). Dazu wählt der Chat oben in der Titelleiste genau, welche **Skills, Konnektoren und Wissen** er
nutzt – der Agenten-Editor hat dafür nur die Karte „Wissen“ und die Rechte „Was der Agent darf“. Der
Vorschlag macht daraus **einen Begriff „Agent“**, trennt **Benutzen** von **Verwalten** und gibt jedem
Agenten eine **feste, eindeutige Liste** seiner Fähigkeiten.

**Entschieden (07.12.2026):**

1. Fehlt auf dem Gerät ein gewählter Skill, Konnektor oder eine Sammlung, startet der Lauf nicht – für alle
   drei Arten, mit klarem Grund.
2. Die Wahl im Agenten ist endgültig: Was dort eingeschaltet ist, nutzt er, und nichts sonst. Kein „Nur
   diese“, kein „Zusätzlich zu meinen“, keine Ausgangslage „wie in jedem Chat“. Eine Ausführung ändert die
   Fähigkeiten nicht.
3. **„KI-Applikationen“** (bisher „Auswertungen“) ist der Ort zum **Benutzen** (die bisherigen Auswertungen und
   die Agenten mit Eingabe), „Agenten“ der Ort zum **Anlegen und Verwalten**.
4. Team-Agenten bringen ihre Skills und Konnektoren über das Manifest mit.
5. Das Formular im Chat heißt „Rückfrage“, auch unter „Braucht dich“.
6. **„KI-Applikation“ heißt es überall einheitlich:** der Menüpunkt, die Ergebnisart im Editor („Antwort im Chat ·
   Datei · KI-Applikation“), „Als KI-Applikation speichern“ im Chat, Kacheln, Meldungen, Export und Doku. Das Wort
   „Auswertung“ verschwindet aus dem Fenster; interne Namen (`board`, Ordner `auswertungen/`) bleiben.

## 1. Begriffe: klein und fest

| Begriff im Fenster | Was es ist | Feld im Vertrag |
|---|---|---|
| **Agent** | eine wiederkehrende Aufgabe mit Namen, Auftrag und Ergebnis | Definition |
| **Eingabe** | die Felder, die man **vor dem Start** ausfüllt (Text, Datum, Auswahl, Datei, Ordner) | `inputs` |
| **Auftrag** | was der Agent tun soll, mit Platzhaltern aus der Eingabe | `prompt`, `title` |
| **Fähigkeiten** | welche Skills, Konnektoren und welches Wissen er nutzt – genau diese | neu: `capabilities` |
| **Rechte** | ob er vor einer Handlung fragt (Internet, Dateien ändern, Programme …) | `permissions` |
| **Ergebnis** | *Antwort im Chat* · *Datei* · *KI-Applikation* | `output.type` = `text` · `file` · `board` |
| **Ausführungen** | wann er läuft: *Von Hand* · *Regelmäßig* · *Wenn etwas passiert* | `run`, eigene Ausführungen |
| **Lauf** / **Stand** | ein einzelnes Mal / das Ergebnis eines Laufs einer KI-Applikation (die letzten 50) | `runs.json` / Stand-Datei |
| **Rückfrage** | ein Formular, das das Modell **im Chat** zeigt | Ansicht mit Abschlussknöpfen |

**Grundsatz:** Eine KI-Applikation (bisher „Auswertung“) ist ein Agent mit dem Ergebnis „KI-Applikation“.
Eingabe, Auftrag, Fähigkeiten, Rechte, Ausführungen, Teilen, Einreichen und Versionen sind für alle Agenten gleich. Was nur für KI-Applikationen
gilt – die Seite, „Frühere Stände“, „Nur melden, wenn …“, „Ohne Modell neu laden“ (`fetch`) – steht in der
Editor-Karte **Ergebnis**.

## 2. Wo was im Fenster steht: Benutzen und Verwalten

**„KI-Applikationen“ – benutzen.** Hier arbeitet man täglich. Zwei Abschnitte mit Kacheln:

- *Zum Ansehen*: Agenten mit dem Ergebnis „KI-Applikation“. Kachel mit Name, „Stand 07.12., 08:00“ bzw. „Noch keine Daten“, „Wird geladen …“ oder
  „Letzter Fehler“; „Öffnen“ zeigt die Seite, „Neu laden“ fragt zuerst die Eingabe, wenn es eine gibt.
- *Zum Starten*: Agenten mit Eingabe und dem Ergebnis „Antwort im Chat“ oder „Datei“. Kachel mit Name, Kurzbeschreibung, Ergebnis („Antwort im
  Chat“ / „Datei“) und **„Starten“** → Startdialog (Eingabe, darunter ruhig, was er nutzt, und wohin das
  Ergebnis geht). Der Lauf öffnet sich als Chat bzw. legt die Datei ab.
- Eine Kachel, deren Agent auf diesem Gerät nicht laufen kann, sagt den Grund vor dem Start (Warnfarbe) und
  bietet den Weg dorthin an („Anmelden“, „Zu den Skills“).
- Filter oben: Gruppen und Herkunft wie heute. „Alle Läufe“ bleibt eigener Menüpunkt.

**„Agenten“ – anlegen, bearbeiten, teilen, verwalten.** Eine Liste aller Agenten (auch der KI-Applikationen) mit
Ergebnis, Herkunft, Zustand (Entwurf, freigeschaltet, eingereicht, geteilt von …) und den Knöpfen
„Bearbeiten“, „Teilen“, „Einreichen“, „Als eigene Kopie“. Dort wird **nicht** gestartet; ausprobieren geht
im Editor („Ausprobieren“). Zu „Agenten“ gehören auch „Meine Ausführungen“, „Zu prüfen“ und „Geteilt“.

**Passen die Wörter zusammen?** Fast. *Agent* ist das, was man baut; *KI-Applikation* ist eine der drei
Ergebnisarten **und** der Ort zum Benutzen. Eine Reibung bleibt: Unter „KI-Applikationen“ stehen auch Agenten
mit Eingabe, deren Ergebnis „Antwort im Chat“ oder „Datei“ ist – also keine KI-Applikation im Sinn der
Ergebnisart. Vorschlag, damit es trotzdem eindeutig bleibt:

- Die Seite „KI-Applikationen“ hat zwei Abschnitte ohne das Wort im Titel: **„Zum Ansehen“** (Ergebnis
  KI-Applikation, mit Stand) und **„Zum Starten“** (Agenten mit Eingabe). Eine Kachel nennt ihr Ergebnis nur
  bei „Zum Starten“ („Antwort im Chat“, „Datei“).
- Die Liste unter „Agenten“ zeigt die Marke **„Unter KI-Applikationen“** bei jedem Agenten, der dort steht;
  der Editor sagt unter „Ergebnis“ in einer Zeile: „Erscheint unter KI-Applikationen.“
- **Nie „App“ als Kurzform:** „die App“ ist Brain Agent selbst. Es heißt immer „KI-Applikation“, Mehrzahl
  „KI-Applikationen“; der Knopf zum Anlegen heißt „Neuer Agent“ (er öffnet den Editor).

Wer die Reibung ganz loswerden will, entscheidet die offene Frage 2 (Abschnitt 10).

**Umbenennen: „Auswertung(en)“ → „KI-Applikation(en)“ überall im Sichtbaren.** Interne Namen bleiben
(`output.type: board`, `board`, `/api/board…`, `boards.js`, Ordner `~/.brain-setup/auswertungen/`, gemerkte
Filter, Vertragsfelder).

- *Fenster* (`setup/ui/boards.js`, `local.js`, `boardchat.js`, `steward.js`, `app.js`): Menüpunkt und
  Seitentitel „KI-Applikationen“, Reiter, Leertext „Noch keine KI-Applikationen“, Ergebnisart
  „KI-Applikation“ im Editor, „Als KI-Applikation speichern“ an einer Ansicht im Chat, „Diese KI-Applikation
  gibt es nicht mehr.“, Kachel-, Prüf- und Einreich-Texte bei Verantwortlichen, Startseite („Agenten erledigen
  eine Aufgabe nach einer kurzen Eingabe.“).
- *Meldungen der App* (`setup/*.go`): „Die Seite der KI-Applikation fehlt / ist fehlerhaft / ist zu groß“,
  „Diese KI-Applikation lässt sich hier nicht ändern.“, „Das ist keine KI-Applikation.“, „… gibt es nur bei
  KI-Applikationen“ (Programm zum Datenholen, Melden), „Ich möchte die KI-Applikation „…“ ändern“, „Zur
  KI-Applikation „…““ (Nachfrage aus einer Tabelle), Anzeigename des Skills „Ansichten“ mit der Zeile
  „KI-Applikationen und Rückfragen“ (`faehigkeiten.go`), Text an das Modell „… saved under KI-Applikationen“.
- *Export* (`board_export.go`): Ersatztitel „KI-Applikation“ statt „Auswertung“ (Dateiname und Überschrift).
- *Skills:* `brain-ansichten` (Beschreibung und Text: „Als KI-Applikation speichern“, Wörter für den Nutzer
  „Ansicht“, „KI-Applikation“, „Rückfrage“; „Auswertung“ und „Dashboard“ bleiben nur als Suchwörter in der
  Beschreibung, damit der Skill auf diese Bitten weiter anspringt); `brain-agenten` (Ergebnisarten,
  „steht dann unter KI-Applikationen“, `capabilities`).
- *Router-Web-GUI* (`llm-router/web/js/pages_agents.js`): Typ „KI-Applikation“ in Agentenliste und Prüfung,
  Reiter „Ausgabe“ entsprechend; Fehlermeldungen des Routers („Ausgabe als KI-Applikation: die Seite fehlt“,
  „Programm zum Datenholen gibt es nur bei KI-Applikationen“).
- *Doku:* README, `docs/setup.md` (14.4 „KI-Applikationen“, 14.5 „Als KI-Applikation speichern“, „Braucht
  dich“ mit „Rückfrage“), `docs/agents-contract.md` (Abschnittstitel und Meldungen; Feldnamen bleiben),
  `docs/plan-ansichten.md`, `docs/plan-ansichten-umsetzung.md`, `docs/pii-schutz.md`, Wiki-Plugin
  (`docs/wiki.md`). Ältere Pläne bekommen nur einen Hinweis oben („heißt heute KI-Applikation“).

**Editor.** Eine Seite für jeden Agenten, Abschnitte in fester Reihenfolge: **Allgemein · Eingabe · Auftrag ·
Fähigkeiten und Rechte · Ergebnis · Ausführungen**, darunter „Modell“ und „Frühere Fassungen“. Die Karte
„Formular“ heißt künftig **Eingabe**; die Karte „Wissen“ und „Was der Agent darf“ gehen in **Fähigkeiten und
Rechte** auf – an einer Stelle steht, was der Agent benutzt und was er darf.

**Eingabe des Agenten ≠ Rückfrage im Chat.**

| | Eingabe des Agenten | Rückfrage im Chat |
|---|---|---|
| Wer legt sie an | der Mensch im Editor, fest | das Modell, mitten im Gespräch |
| Wann | **vor** dem Start, im Startdialog | **während** des Gesprächs |
| Wohin gehen die Werte | in den Auftrag (Platzhalter) | als nächste Nachricht in denselben Chat |
| Bleibt sie | ja, Teil der Definition | nein, gehört zu dieser einen Antwort |
| Knopf | „Starten“ | „Antworten“ |

Unter „Braucht dich“ steht ein wartender Chat künftig mit der Marke **„Rückfrage“** statt „Formular“. Das Wort
„Formular“ fällt im Fenster ganz weg (auch auf der Startseite: „Agenten erledigen eine Aufgabe nach einer
kurzen Eingabe.“). „Als KI-Applikation speichern“ an einer Ansicht legt einen Agenten mit dem Ergebnis „KI-Applikation“ an.

## 3. Fähigkeiten: derselbe Baustein, im Agenten endgültig

- Die Karte **Fähigkeiten und Rechte** beginnt mit derselben Leiste wie über dem Chat: „Skills 3“,
  „Konnektoren 1“, „Wissen 2“. Ein Klick öffnet **dasselbe Auswahlfenster** (Suche, „Dabei“, „Nicht dabei“,
  Schalter je Eintrag), Überschrift „Skills für diesen Agenten“. Im Agenten gibt es kein „Zurücksetzen“ und
  kein „Nur diese“; unten steht eine Zeile: „Der Agent nutzt genau, was dabei ist.“
- **Gespeichert wird die vollständige Liste je Art.** Was dabei ist, nutzt der Agent; was nicht dabei ist,
  nicht – unabhängig von den Stufen des Geräts.
- **Neuer Agent:** vorbelegt mit den Einträgen, die auf dem Gerät „Immer dabei“ sind – nur als Vorschlag;
  ab dem ersten Speichern gilt die ausdrückliche Liste.
- Unter der Leiste stehen die gewählten Einträge als Marken, darunter die **Rechte** („Was der Agent darf“:
  Im Internet suchen, Webseiten öffnen, Dateien lesen, Dateien anlegen und ändern, außerhalb des
  Arbeitsordners, Programme ausführen – je „wie üblich / ohne Nachfrage / nachfragen / nie“).
- Ein Konnektor, auf dessen Ereignis eine Ausführung startet, muss dabei sein; fehlt er, sagt das „Ausführung
  anlegen“ und bietet „Dazunehmen“ an.
- Das Auswahlfenster im Agenten zeigt auch, was auf diesem Gerät „Aus“ ist oder fehlt („auf diesem Gerät
  aus“, „auf diesem Gerät nicht vorhanden“) – wer einen Team-Agenten bearbeitet, soll wählen können, was
  andere Geräte haben.
- **Die Titelleiste des Chats bleibt unverändert** (Stufen, Wahl je Chat, „Zurücksetzen“, „Aus“ fehlt). Es
  ist derselbe Baustein mit einer anderen Quelle: Im Chat heißt „dabei“ *für diesen Chat zugeschaltet*, im
  Agenten *endgültig*.

**Die Stufen des Geräts wirken nur noch als Sperre:**

| Lage auf dem Gerät | Folge für den Lauf |
|---|---|
| Eintrag vorhanden, Stufe *Immer dabei* oder *Auf Anfrage* | gilt die Liste des Agenten |
| Stufe *Aus* | startet nicht: „Braucht den Skill „Office-Dateien“, der auf diesem Gerät aus ist.“ · „Einschalten“ |
| fehlt (Skill nicht installiert, Konnektor nicht eingetragen, Sammlung nicht da) | startet nicht: „„Demo-Bank“ gibt es auf diesem Gerät nicht.“ |
| Konnektor braucht Anmeldung | startet nicht: „„Postfach“ braucht eine Anmeldung.“ · „Anmelden“ |

Bei *Regelmäßig* und *Wenn etwas passiert* steht derselbe Grund als gescheiterter Lauf unter „Alle Läufe“ und
an der Kachel. Eine Ausführung ändert die Fähigkeiten nie; sie folgt der Version des Agenten.

**Umsetzung beim Lauf** (`specialAgent`, beim Anlegen der Sitzung, **vor** dem Auftrag): Für jeden Skill
und jeden Konnektor, den das Gerät kennt, eine Regel der Sitzung – in der Liste `allow`, sonst `deny`
(`skill.use`/`skill` bzw. `<name>_*`, dieselben Regelformen wie die Wahl je Chat). Wissen: `wiki.py chat
--reset`, jede Sammlung der Liste `--on`, jede andere `--off`. Die Prüfung „fehlt / Aus / Anmeldung“ läuft
davor; scheitert sie, wird keine Sitzung angelegt.

## 4. Vertrag (Router ↔ Gerät): Version 2.2

```json
"capabilities": {
  "skills":     ["office-files", "wiki"],
  "connectors": ["demo-bank"],
  "knowledge":  ["Richtlinien", "Verträge"]
}
```

- Drei vollständige Listen von Namen (Skill = Ordnername, Konnektor = Name des Eintrags, Wissen = Name der
  Sammlung). Je Liste höchstens 50 Namen, je höchstens 200 Zeichen, Leerraum am Rand und doppelte fallen weg;
  eine leere Liste heißt „keine“. Andere Angaben → 400 mit `problems` („Fähigkeiten: Skills müssen eine
  Liste von Namen sein“). Der Router prüft nur die Form, nicht, ob es die Einträge gibt.
- Ab 2.2 muss eine **neu gespeicherte** Definition `capabilities` mit allen drei Listen tragen (Entwurf darf
  unvollständig sein, Veröffentlichen und Einreichen nicht).
- `knowledge` (v2.1) entfällt in neuen Definitionen. Für Geräte vor 2.2 liefert der Router
  `knowledge: {collections: capabilities.knowledge, only: true}` mit, damit sie das Wissen wenigstens gleich
  begrenzen; Skills und Konnektoren kennen sie nicht.
- Reist überall mit, wo die Definition reist (Abruf, Runner, Einreichen, Teilen, Verwalten).
- Router-GUI: Agentenansicht mit Reiter „Fähigkeiten“ (nur lesen), Liste mit Spalte „Ergebnis“.

## 5. Umstellung bestehender Agenten

Die Listen werden aus dem heutigen Verhalten gesetzt, damit ein Agent nach der Umstellung dasselbe nutzt wie
vorher:

- **Wissen:** `knowledge` mit „Nur diese“ → genau diese Sammlungen; mit „Zusätzlich zu meinen“ → diese
  Sammlungen plus die heute vorbelegten; ohne `knowledge` → die heute vorbelegten.
- **Skills und Konnektoren:** die Einträge, die heute auf dem Gerät „Immer dabei“ sind; Konnektor eines
  Ereignisses dazu. Eine Rechte-Regel „alle Skills erlaubt“ (`skill`/`*`/`allow`) → alle vorhandenen Skills;
  die Regel entfällt.
- **Eigene Agenten** (`agents-local.json`): einmal beim Update des Geräts, ohne neue Version; die alte Datei
  bleibt als Kopie.
- **Router-Agenten** ohne `capabilities`: Das Gerät rechnet beim Lauf dieselben Regeln (also wie bisher);
  öffnen Verantwortliche den Agenten, ist der Editor damit vorbelegt, und das nächste Veröffentlichen
  speichert die ausdrückliche Liste. Die Router-GUI zeigt solche Agenten als „Fähigkeiten noch nicht
  festgelegt“.
- Bisherige Auswertungen bleiben Agenten mit `output.type: board` (im Fenster „KI-Applikation“) – an Daten und Ständen ändert sich nichts.
- Der Skill `brain-agenten` lernt `capabilities` und spricht im Chat von „Skills“, „Konnektoren“, „Wissen“.

## 6. Team-Agenten bringen ihre Fähigkeiten mit

Ein Team- oder globaler Agent nennt seine Skills und Konnektoren nur beim Namen. Damit er auf jedem
zugewiesenen Gerät läuft, liefert die IT sie über das **Manifest** aus:

- **Skills** wie die heutigen eigenen Plugins (`config.pluginFiles`, Release-ZIP mit Markierung im
  Skill-Ordner) – sie gelten dann als „Vorgegeben“.
- **Konnektoren** als zentral ausgelieferte Einträge (`config.settings` `/mcp/servers/<name>/…`, Name und
  Beschreibung unter `faehigkeiten.connectors.<name>`), wie bei `demo-bank`.
- Die Stufe in `faehigkeiten` kann „Auf Anfrage“ bleiben: Der Agent schaltet seine Einträge selbst zu, der
  Chat bleibt schlank.
- Beim Veröffentlichen prüft die App gegen das Manifest: Nennt der Agent einen Skill oder Konnektor, der
  weder im Manifest steht noch auf dem eigenen Gerät liegt, warnt sie („„Kalender“ wird nicht an die Geräte
  verteilt.“). Stellt ein Benutzer einen solchen Eintrag auf „Aus“, startet der Agent bei ihm nicht (Abschnitt 3).
- Sammlungen (Wissen) bleiben, wie sie sind: geteilte Sammlungen kommen über „Wissen“, nicht über das Manifest.

## 7. Sprache im Fenster (Pflicht)

Im Fenster stehen nur: *Agent, Eingabe, Auftrag, Fähigkeiten, Rechte, Skills, Konnektoren, Wissen, Ergebnis,
Antwort im Chat, Datei, KI-Applikation(en), Stand, Zum Ansehen, Zum Starten, Ausführung, Von Hand, Regelmäßig, Wenn etwas passiert, Lauf,
Starten, Neu laden, Dabei, Nicht dabei, Rückfrage.* Nie: Board, Prompt, Session, Sitzung, Cron, MCP,
Plugin, Manifest, Policy, Permission, JSON, Kennung, `fetch`, opencode, Router, Runner, „Ausgabetyp“,
„Formular“, „Auswertung“, „App“ für eine KI-Applikation.
Keine Erklärung, wie es innen arbeitet; Hilfetexte höchstens eine Zeile. Vor dem Release: Brain-
Agent und Router-Web-GUI auf Interna prüfen.

## 8. PII und Cache

- **PII:** Gedeckt wird nur, was zum Modell geht – daran ändern Fähigkeiten nichts. Konnektoren sind
  Werkzeugaufrufe: sie bekommen Klartext; ihre Antwort geht voll oder schnell geprüft zum Modell, wie beim
  Konnektor eingestellt. Fundstellen aus Wissen gehen wie im Chat durch die Prüfung. Läufe ohne Menschen
  decken neue Funde sofort, wie bisher. Ein Agent kann die PII-Prüfung nicht abschalten.
- **Cache:** Die Liste wird beim Anlegen der Sitzung gesetzt, vor der ersten Nachricht; während eines Laufs
  schaltet niemand um. Jeder Lauf derselben Version beginnt gleich (gut für rhapsody-4.1 und canto-4).
  Startet man den Agenten als `/befehl` in einem laufenden Chat, schaltet das wie ein Klick in der
  Titelleiste: opencode hängt einen Hinweis an, der Anfang bleibt (`cache_probe_test.go` um diesen Fall
  erweitern). Konnektoren bleiben ohne `"codemode": false`.

## 9. Schritte

1. Vertrag 2.2 und Router (Feld, Prüfung, Übergang `knowledge`, Anzeige).
2. brain-setup: `capabilities` lesen/schreiben, Umstellung, Prüfung vor dem Start, Regeln der Sitzung.
3. Fenster: Auswahl-Baustein mit Quelle „Agent“, Karte „Fähigkeiten und Rechte“, Karte „Eingabe“,
   „KI-Applikationen“ als Ort zum Benutzen (umbenannt), „Agenten“ als Verwaltung, „Rückfrage“ unter „Braucht dich“.
4. Skill `brain-agenten`, Plugin `konnektoren/`; Probe mit rhapsody-4.1 und canto-4.
5. Doku: README, `setup.md` 14/16, `agents-contract.md`, Wiki.

## 10. Offene Fragen

1. **Agenten ohne Eingabe** (Ergebnis Chat oder Datei, nichts auszufüllen): stehen sie ebenfalls unter
   „KI-Applikationen“ (Starten ohne Dialog) oder nur unter „Agenten“?
2. **Reibung im Wort:** Unter „KI-Applikationen“ stehen auch Agenten, deren Ergebnis nicht „KI-Applikation“ ist
   (Abschnitt „Zum Starten“). Reicht die Trennung über die beiden Abschnitte, oder soll die Ergebnisart im
   Editor genauer heißen, z. B. „KI-Applikation mit eigener Seite“?
