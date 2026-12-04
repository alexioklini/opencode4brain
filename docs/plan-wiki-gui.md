# Plan: Wissen verwalten in der Brain-Agent-App (Wikis und Korpora)

Stand 04.12.2026 · **W1 bis W4 ausgeliefert (brain-setup 0.10.0, Wiki 1.8.0), W5 bis W7 offen**. Grundlage: Plugin `opencode-wiki` 1.7.0
([`wiki.md`](wiki.md)), brain-setup 0.9.9 mit dem Teilen aus [`plan-ansichten.md`](plan-ansichten.md).

## Ziel

Alles, was heute in den Wiki-Dateien steht oder über das LLM (`wiki.py`, `/wiki …`) erledigt
wird, geht auch in der Brain-Agent-App, mit Knöpfen und Formularen, so wie bei den
spezialisierten Agenten:

- Wikis und Korpora anlegen, ändern, abgleichen, abmelden
- Suchmodus und Rechte einstellen
- Ordner aufnehmen und herausnehmen
- sehen, was nicht lesbar ist
- für das Team oder für alle bereitstellen, und Verantwortliche verwalten die zentralen Listen

Das LLM kann weiterhin alles im Chat. Beide Wege benutzen dasselbe Programm (`wiki.py`) und
dieselben Dateien.

## Heute

| Was | Wo | Wer pflegt es |
|---|---|---|
| zentrale Datei mit Verweisen auf Listen, allgemeine Rechte, OCR | `~/.config/opencode/llm-wiki.json` | der Rollout (von Hand) |
| globale und Team-Listen (Name, Pfad, Suchmodus, Rechte je Wiki) | JSON-Dateien auf einer Freigabe | du, von Hand |
| private Liste, aktives Wiki, eigene Rechte und Suchmodi | `llm-wiki.private.json` | `wiki.py` / LLM |
| Rechte eines Wikis als Obergrenze | `<Wiki>/.wiki-policy.json` | `wiki.py grant` |
| aufgenommene Ordner eines Korpus | `<Korpus>/corpus.json` | `wiki.py import/sync --drop` |
| Kennzahlen, Liste, „Korpus anlegen“ | Side-Panel der opencode-Desktop-App (experimentell) | – |

**Lücken:** Die globalen und Team-Listen pflegt jemand von Hand auf einer Freigabe, ohne
Prüfung und ohne Protokoll. Für Endnutzer gibt es außer dem experimentellen Side-Panel keine
Oberfläche. Abgleichen geschieht nur, wenn ein Chat mit dem Korpus beginnt.

## Grundentscheidungen

1. **Die App ruft `wiki.py … --json` auf**, die Kopie im Skill-Ordner, mit dem Python, das
   `server.js` gefunden hat, oder dem der Python-Umgebung. So macht es heute schon
   `create.js` im Side-Panel. Die App hat keine eigene Logik für Wikis; was fehlt, kommt als
   Befehl in `wiki.py` dazu.
2. **Globale und Team-Listen kommen vom Router**, nicht mehr von einer Freigabe. Gemeint ist
   das Verzeichnis (Name, Pfad, Art, Suchmodus, Rechte), nicht der Inhalt. Der Router bleibt
   inhaltsfrei.
   - brain-setup schreibt die Listen beim Abgleich nach `~/.config/opencode/llm-wiki/global.json`
     und `team-<id>.json` und trägt sie als `sources` in `llm-wiki.json` ein.
   - Für `wiki.py` ändert sich nichts.
   - Listen von Freigaben bleiben als Übergang erlaubt.
3. **Dasselbe Modell wie bei den Agenten:**
   - Bereiche: eigene, Team, für alle
   - Einreichen und Freigabe durch Verantwortliche
   - mit einzelnen Kollegen teilen ohne Freigabe
   - Protokoll im Router
4. **Abgleichen ohne LLM:** „Regelmäßig abgleichen“ ist eine Ausführung wie bei den
   Ansichten. Es ist eine Befehls-Automation in der versteckten Sitzung, die `wiki.py sync`
   aufruft, und erzeugt keinen Chat. Zentrale Korpora kann ein Runner abgleichen.
5. **Seiten schreiben bleibt Sache des LLM.** „Quelle aufnehmen“ in einem Wiki (nicht im
   Korpus) startet einen Chat mit dem Auftrag, den der Skill heute schon beschreibt.

## Oberfläche (Endnutzer, ohne Jargon)

Ein neuer Eintrag links: **„Wissen“**, mit den Reitern Alle · Eigene · Team · Für alle ·
Geteilt mit dir.

**Liste:** Je Eintrag Symbol (Wiki oder Ordnerliste), Name, Herkunft, Stand des letzten
Abgleichs und Kennzahlen (Seiten bzw. Dateien, davon ohne Text). Dazu kommen Schalter:

- **„Bei jeder Suche dabei“**, „Nur auf Wunsch“ oder „Nur wenn ausgewählt“: der Suchmodus,
  in Alltagssprache.
- **„Ausgewählt“**: das aktive Wiki. Mehrere Chats in verschiedenen Ordnern wählen ihr Wiki
  weiter über den Ordner.

**Neu anlegen** (wie „Neuer Agent“):

| Art | Felder |
|---|---|
| **Ordner durchsuchbar machen** (Korpus) | Ordner (Wählen …, vorbelegt mit dem Ordner des Chats), Name (vorgeschlagen), weitere Ordner, größte Datei |
| **Wissenssammlung** (Wiki) | Ordner für das Wiki, Name, optional erste Quellen |

Beim Korpus läuft danach sofort die Aufnahme mit Fortschrittsanzeige. Beim Wiki bietet die App
an, die ersten Quellen im Chat aufnehmen zu lassen.

**Seite eines Wikis oder Korpus** (wie die Seite eines Agenten):

- **Kopf:** Name, Herkunft und Stand, dazu die Knöpfe „Jetzt abgleichen“, „Im Chat
  verwenden“ und „Mehr …“ (Umbenennen, Abmelden, Teilen, Einreichen).
- **Karte Ordner:** die aufgenommenen Ordner, je mit Dateianzahl und erreichbar ja/nein,
  „Ordner hinzufügen …“ und „Herausnehmen“.
- **Karte Dateien:** blätterbare Liste (Name, Ordner, Datum, Titel) mit Suche. Der Filter
  **„Ohne Text“** zeigt den Grund in Alltagssprache („Scan ohne Texterkennung“, „Datei zu
  groß“, „Format wird nicht gelesen“).
- **Karte Probesuche:** ein Suchfeld, das die Treffer zeigt wie das LLM sie bekäme (Seiten mit
  Auszug, Dateien). Damit lässt sich prüfen, ob etwas gefunden wird.
- **Karte Aktualisieren:** dasselbe Blatt wie bei Ausführungen: von Hand, regelmäßig (in
  Abständen oder zu festen Zeiten, an Tagen), wenn sich im Ordner etwas ändert.
- **Karte Rechte** (nur eigene, oder Verantwortliche bei zentralen): darf lesen, darf ändern,
  darf neue anlegen, als Schalter. Ein Verbot von zentraler Stelle ist sichtbar gesperrt.
- **Nur Wiki, Karte Quellen ohne Seite:** was aufgenommen ist, aber noch keine Seite in
  `sources/` hat (Vergleich von `imports/index.json` mit den Quellenseiten). „+ Dateien
  aufnehmen …“ nimmt ohne LLM auf (`wiki.py import`), „Im Chat Seiten schreiben lassen“
  startet einen Chat mit den ausgewählten Dateien.
- **Die Art ist fest:** Sie wird nach dem Anlegen nur angezeigt; ein Wiki mit Seiten kann
  kein Korpus werden, ein Korpus wird nicht zum Wiki.
- **Nur Wiki:** Seiten nach Art (Quellen, Personen und Dinge, Begriffe, Zusammenfassungen),
  verwaiste Seiten, „Prüfen“ (`lint`) mit Ergebnis in Alltagssprache und „Quelle aufnehmen …“
  (startet den Chat).
- **Datenschutz:** eine Zeile „Vorab geprüft: 412 von 430 Texten“, nur wenn der Dienst
  eingerichtet ist. Ohne Fachbegriffe.

**Für Verantwortliche** (unter „Verwalten“, neuer Reiter „Wissen“):

- die zentralen Einträge ihres Bereichs: anlegen (Name, Pfad auf der Freigabe, Art,
  Suchmodus, Rechte), ändern, entfernen
- Einreichungen prüfen und freigeben
- für global Verantwortliche außerdem die Texterkennung: aus, oder mit Modell aus der Liste
  des Routers
- Prüfung beim Einreichen: Der Pfad muss eine Freigabe sein (UNC bzw. `/Volumes/…`), sonst
  erreichen ihn die anderen nicht. Die App zeigt das vorher an.

## Teilen und Bereitstellen

| Weg | Was passiert |
|---|---|
| **Mit Kollegen teilen** | Der Router legt nur den Eintrag (Name, Pfad, Art) bereit. Der Kollege sieht ihn unter „Geteilt mit dir“ und trägt ihn mit „Übernehmen“ in seine private Liste ein. Erreicht er den Pfad nicht, sagt das die App beim Übernehmen. |
| **Für Team / alle einreichen** | wie bei den Agenten; nach der Freigabe steht der Eintrag in der Team- bzw. globalen Liste aller Betroffenen, schreibgeschützt |
| **Zentral abgleichen** | Verantwortliche wählen einen Runner, der den Korpus regelmäßig abgleicht. Der Runner braucht Schreibrecht auf den Ordner. |

## Router

Neue Tabellen und Endpunkte nach dem Muster der Agenten (`agent_scopes.py`):

- `wiki_entries`: `id`, `scope`, `name`, `path`, `kind`, `search`, `permissions`,
  `central_sync` (Runner, Zeitplan), Version, Zeiten
- `wiki_submissions` und `wiki_shares` (wie bei Agenten)
- Protokoll in `agent_audit` mit Bereich und Aktion `wiki-…`
- **Gerät:** `GET /v1/wikis` liefert die Einträge, die dem Nutzer zustehen (global plus seine
  Teams), mit ETag wie `/v1/agents`.
- **Verwalten:** `/v1/wikis/manage…` (anlegen, ändern, löschen, Einreichungen, OCR).
- **Teilen:** `/v1/wikis/shares`.
- **Router-GUI:** nur eine Liste zum Ansehen; das Verwalten geschieht in der App.
- **OCR-Einstellung:** Der Router liefert sie mit `GET /v1/wikis` aus. brain-setup schreibt
  sie in die zentrale `llm-wiki.json`, wo sie heute schon gelesen wird.

## `wiki.py`: was dazukommen muss

Das meiste ist mit `--json` schon da: `list`, `files`, `status`, `stats`, `search`, `sync`,
`init`, `import`, `rename`, `unregister`, `config`, `grant`, `lint`. Neu oder erweitert:

- `sources --json`: die Ordner eines Korpus mit Dateianzahl und erreichbar ja/nein
- `files --json` mit Grund in festen Codes für „ohne Text“ (`scan`, `too-large`,
  `unsupported`, `empty`, `error`); die App übersetzt sie
- `--progress-json` bei `import` und `sync`: eine Zeile je Datei, für die Fortschrittsanzeige
- `config --json` für das Lesen der Einstellung eines Eintrags
- `pii-status --json`: wie viele Texte vorab geprüft sind
- `pending --json` (nur Wiki): aufgenommene Quellen ohne Quellenseite

## Schritte

| Schritt | Inhalt | Wo | Aufwand (geschätzt) |
|---|---|---|---|
| W1 ✓ | `wiki.py`-Erweiterungen und Tests (`sources`, `pending`, `reason`) | wiki | 1–2 Tage |
| W2 ✓ | App: „Wissen“ mit Liste, Anlegen (Korpus und Wiki), Seite mit Ordnern, Dateien, Probesuche, Suchmodus, Ausgewählt, Umbenennen, Abmelden | brain-setup | 3–4 Tage |
| W3 ✓ (ohne „wenn sich im Ordner etwas ändert“) | Aktualisieren ohne LLM (Befehls-Automation, „wenn sich im Ordner etwas ändert“), Fortschritt, Fehler in Alltagssprache | brain-setup | 2 Tage |
| W4 ✓ | Wiki-Seiten: Kennzahlen, Prüfen, „Quelle aufnehmen …“ im Chat; Rechte-Karte | brain-setup | 1–2 Tage |
| W5 | Router: Einträge, Verwalten, Einreichen, Teilen, OCR, Protokoll; brain-setup schreibt die Listen | Router + brain-setup | 3 Tage |
| W6 | Zentral abgleichen auf einem Runner | Router + brain-setup | 1–2 Tage |
| W7 | Doku (`wiki.md`, `wiki/README.md`, `setup.md`), Side-Panel des Plugins auf „In der Brain-Agent-App verwalten“ zurückführen | alle | 1 Tag |

Gesamt geschätzt 12 bis 16 Arbeitstage. W2 bis W4 lassen sich ohne Router-Änderung ausrollen.

## Abhängigkeiten zu Phase 4

- Personenauswahl, „Geteilt mit dir“ und Zuweisen aus Schritt 4.S/4.Z werden wiederverwendet.
- Das Blatt „Aktualisieren“ und die Befehls-Automation ohne Chat (4.3a) sind dieselben.
- Eine Auswertung kann einen Korpus als Datenquelle nennen: die Dateiliste als Datensatz.

Gebaut nach den Vorschlägen unten (1 bis 4): Aus der Liste nehmen löscht nichts; „wenn sich im
Ordner etwas ändert“ kommt später; das Side-Panel des Plugins bleibt unverändert. Noch nicht in
der App: die Zeile „Vorab geprüft“ (Datenschutz) und `--progress-json` (die App liest die Zeilen
von `-v`).

## Offene Entscheidungen

1. **Zentrale Listen vom Router** statt von einer Freigabe? Vorschlag: ja, Freigabe-Listen
   bleiben als Übergang.
2. **Abmelden oder löschen:** Darf die App ein eigenes Wiki samt Ordner löschen, oder nur aus
   der Liste nehmen? Vorschlag: nur aus der Liste nehmen; Löschen des Ordners mit zweiter
   Bestätigung und nur bei eigenen, lokal liegenden.
3. **„Wenn sich im Ordner etwas ändert“** braucht eine Ordnerüberwachung im Update-Dienst.
   Vorschlag: zuerst nur regelmäßig, die Überwachung später.
4. **Side-Panel des Plugins:** behalten (für Nutzer ohne Brain-Agent-App) oder entfernen?
   Vorschlag: behalten, aber auf Anzeige und einen Verweis in die App reduzieren.
5. **Reihenfolge zu Phase 4:** vor den Ansichten, danach, oder verschränkt? Vorschlag: nach
   4.S/4.Z und vor 4.0, weil W2 bis W4 rasch Nutzen bringen und viel von dort wiederverwenden.
