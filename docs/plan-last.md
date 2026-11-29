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

Die Zielwerte sind vom Auftraggeber bestätigt (29.11.2026).

**Lastprofil laut Auftraggeber (29.11.2026):** Die Nutzer werden vor allem Dokumente auswerten
und im Web recherchieren, mit großen Dateien; auch das LLM-Wiki spielt eine Rolle. Das
20-KB-Werkzeugergebnis der Tabelle ist damit die untere Grenze, nicht der Regelfall. Gemessen
wird deshalb zusätzlich mit dem Profil `docs` von `bench.py` (je Zug ein Dokument von 200 KB in
der Stufe „voll“ und ein Webergebnis von 40 KB in der Stufe „nur Bekanntes“). Für das große
Dokument gibt es noch keinen Zielwert; er wird nach dem Bezugslauf vorgeschlagen.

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

## Bezugslauf (Schritt 1, 29.11.2026)

Entwicklungsrechner (M2 Max, 12 Kerne, 32 GB), eigene Testinstanz, Grundlast unter 2 von 12
Kernen. `bench.py <url> <token> 70 --profile all --timeout 3600`; alle 70 Chats kamen durch.
Das Werkzeugergebnis hat hier 23 KB (jeder Text trägt eine Kennung des Laufs, damit nichts aus
einem Zwischenspeicher kommt). Zeiten beim Client, Median / 95 %:

| Aufruf | Profil `values`, 1 Nutzer | `values`, 70 Nutzer | Profil `prose`, 1 Nutzer | `prose`, 70 Nutzer |
|---|---|---|---|---|
| neue Eingabe | 39 ms | 4,8 s / 37 s | 17 ms | 0,6 s / 1,1 s |
| neues Werkzeugergebnis | 5,0 s | 158 s / 454 s | 0,65 s | 24 s / 43 s |
| unveränderter Verlauf | 25 ms | 144 s / 441 s | 4 ms | 22 s / 43 s |
| Rückübersetzung | 2 ms | 0,8 s / 3,6 s | 2 ms | 81 ms / 120 ms |

Wo die Zeit bleibt (aus dem Protokoll des Dienstes):

- **Ein Nutzer, Werkzeugergebnis mit 120 neuen Namen und Nummern:** 5,0 s, davon Erkennung samt
  Aufnehmen der Werte 0,8 s und **Decken 4,2 s**. Ohne neue Werte (`prose`) dauert derselbe Text
  0,65 s, fast nur Erkennung. Das Aufnehmen (Vermutung 1) kostet also höchstens 0,15 s.
- **Profiler über diese Anfrage:** 11,0 von 14,3 s liegen in `re.Pattern.sub` in
  `SessionVault.replace`, also im Durchlauf des einen großen Suchmusters über den Text, nicht in
  seinem Bau (0,7 s) und nicht in der Datenbank. Die Dauer wächst mit der Zahl der Werte des
  Chats (2,4 s, 4,8 s, 7,1 s in den Zügen 1 bis 3; am Ende 456 Werte und 435 weitere
  Schreibungen). Vermutung 5 trifft zu, mit dem Unterschied, dass der Durchlauf teuer ist.
- **70 Nutzer:** Fast die ganze Zeit ist Warten auf die Sperre (`values`: 112 s im Median beim
  Werkzeugergebnis; `prose`: 22 s). Vermutung 2 trifft zu.
- **Zeit außerhalb des Dienstes** (Client minus Dienst): beim unveränderten Verlauf 105 s
  (`values`) und 19 s (`prose`) im Median. Die Anfragen warten, bevor sie den Dienst erreichen:
  70 gleichzeitige Aufrufe auf einen kleineren Thread-Vorrat. Das stützt Vermutung 6, auch ohne
  offene Prüfungen.

Folgerung für die Reihenfolge: Für Chats mit vielen Werten zuerst das Decken (Schritt 7 vor
Schritt 2), für alle die Erkennung aus der Sperre (Schritt 3) und der Thread-Vorrat (Schritt 4).
Bei dem vom Auftraggeber genannten Lastprofil (große Dokumente) zählt danach vor allem die
Erkennung selbst (Schritte 5 und 6). Der Bezugslauf für das Profil `docs` steht noch aus.

### Kleinere Sprachmodelle und schlankere Pipeline (gemessen 29.11.2026)

Ein Dokument von 200 KB in der Stufe „voll“, ein Prozess, ein Nutzer. „Schlank“ heißt: Satzbau
(`parser`) und Grundformen (`lemmatizer`) abgeschaltet; `detect.py` braucht nur Namen und Wortart.

| Modelle | Pipeline | Sprachen je Text | Durchsatz | Speicher des Prozesses | Erkennungstests (136) |
|---|---|---|---|---|---|
| `lg` (heute) | voll | beide | 44 KB/s | 1,7 GB | grün |
| `lg` | schlank | beide | 64 KB/s | 1,7 GB | grün |
| `lg` | schlank | nur die passende | 137 KB/s | 1,7 GB (beide geladen) | – |
| `md` | voll | beide | 45 KB/s | 0,8 GB | grün |
| `md` | schlank | beide | 66 KB/s | 0,8 GB | grün |
| `sm` | voll | beide | 48 KB/s | 0,3 GB | 3 rot |

- Die Modellgröße ändert den Durchsatz nicht, nur den Speicher: `md` braucht weniger als die
  Hälfte von `lg`. Das zählt für Schritt 5 (jeder Erkennungsprozess lädt die Modelle selbst).
- Die schlanke Pipeline bringt rund 45 %, nur ein Modell je Text das Doppelte; zusammen etwa das
  Dreifache. Die Zeile „nur die passende“ ist mit rein deutschem Text und nur dem deutschen
  Modell gemessen; Schritt 6 muss die Sprache je Zeile vorab bestimmen.
- **Entscheidung des Auftraggebers (29.11.2026): `md` wird Standard**, auch im Hauptprozess. Die
  schlanke Pipeline ist in `detect.py` eingebaut.
- Mit einem geladenen Modellpaar und mehreren Threads (gemessen neben einem anderen Lauf, also
  ungenau): 1 Thread 60 KB/s, 2 Threads 102, 4 Threads 145, 8 Threads 92 – gleiche Funde. Threads
  teilen sich das Modell; bis etwa vier lohnt es sich, darüber nicht. Schritt 3 sollte die
  Erkennung deshalb auf etwa vier gleichzeitige Läufe begrenzen; mehrere Prozesse (Schritt 5)
  erst, wenn das nicht reicht.
- **Kein zusätzliches Modell** (Entscheidung des Auftraggebers, 29.11.2026). Der alte NER-Dienst
  (`hermes/pii-ner`) ließ `de_core_news_sm` als zweites Netz für Personen neben `md` laufen und
  vereinigte die Funde; das wird nicht übernommen. `sm` allein scheidet aus (nicht schneller,
  drei Erkennungstests rot).
- **M4 (gemessen 29.11.2026 über InfraScout):** 10 Kerne (4 schnelle), 24 GB, davon rund 7 GB
  verfügbar neben dem lokalen Modell (10,5 GB, Variante bis 16 GB). Für Schritt 5 heißt das:
  drei Erkennungsprozesse mit `md` (je 0,8 GB), höchstens vier; beim Ausrollen dort nachmessen.
- Grenze der Aussage: Die Tests prüfen bekannte Fälle. Ob `md` im Alltag Namen übersieht, die
  `lg` findet, zeigen sie nicht; dafür braucht es einen Vergleich auf echten Texten.

### Was der alte PII-Dienst besser machte (gelesen 29.11.2026, nicht nachgemessen)

Der alte Dienst (`PIIDienst`, Swift, im Repo `fm-showcase`, `Sources/FMShowcaseKern/Core/`; der
Aufrufer war `router/privacy.py` im `llm-router` bis Commit `5b8b1c8`) sparte nie das Senden, aber
das Rechnen:

- **Gedeckte Texte überleben neue Werte.** Sein Zwischenspeicher hielt je Text das gedeckte
  Ergebnis samt dem Stand der Werte. Kam ein Wert dazu, galt das Ergebnis weiter, wenn der neue
  Wert den Text nicht berühren kann (`PIIBekanntBezug.gleichwertig`); nur berührte Texte wurden
  neu gedeckt. Der neue Dienst verwirft bei jedem neuen Wert und jeder neuen Schreibweise alle
  gedeckten Texte des Chats (`vault.epoch` im Schlüssel).
- **Große Texte:** Das Suchmuster lief nur in Fenstern um die Stellen, an denen ein Wert
  wörtlich vorkommen kann (`PIISchnellsuche`, Trigramm-Index), nicht über den ganzen Text.
- **Erkennung überlebt den Neustart:** Erkennungsergebnisse lagen zusätzlich 24 Stunden in SQLite.
- **Erkennung gab den Dienst frei:** Andere Anfragen liefen währenddessen weiter.
- Zur Absicherung gab es einen Prüfschalter, der jeden weiterverwendeten Treffer frisch
  nachrechnete und Abweichungen zählte.

Übernommen wird (Reihenfolge siehe Schritte 3 und 7): Deckung nicht mehr an den Stand des Chats
binden, sondern bei einem älteren Eintrag nur prüfen, ob einer der seither geänderten Werte den
Text berühren kann – mit derselben Vorauswahl, die `_candidates` heute trifft, im Zweifel neu
decken; Entscheidungen und Zustandswechsel verwerfen weiter alles. Das Suchmuster nur in
Fenstern um wörtliche Fundstellen laufen lassen. Beides mit einem Vergleichstest, der jedes
weiterverwendete Ergebnis gegen ein frisch gerechnetes hält.

## Stand nach dem ersten Umbau (29.11.2026)

Gebaut, in dieser Reihenfolge: Decken nur an den Stellen, an denen ein Wert beginnen kann
(Schritt 7); gedeckte Texte bleiben gültig, solange kein neuer Wert sie berühren kann, auch
Tabellen, und eine Entscheidung verwirft nur Chats, die den Wert kennen; `md`-Modelle, schlanke
Pipeline, je Textstück nur das Modell der vorkommenden Sprache (Schritt 6); Erkennung vor der
Sperre mit vier Plätzen, die stückweise und nach bisherigem Verbrauch vergeben werden, gleiche
Texte werden nur einmal erkannt (Schritt 3); ein Commit je Anfrage, WAL (Schritt 2, ohne den
Personenindex); Thread-Vorrat 256 (`PII_VAULT_THREADS`, Teil von Schritt 4).

Gemessen auf dem Entwicklungsrechner, Median / 95 % beim Client. Die Nachher-Läufe liefen neben
einem anderen Messlauf, sind also eher zu langsam.

| Aufruf | vorher | nachher | Ziel |
|---|---|---|---|
| **1 Nutzer, 200-KB-Dokument** (`docs`) | 39 s | 3,5 s (vor Schritt 6) | offen |
| 1 Nutzer, Webergebnis 40 KB danach | 1,3 s | 42 ms | offen |
| 1 Nutzer, unveränderter Verlauf mit Dokumenten | 12 s | 66 ms | 0,1 s |
| **70 Nutzer, `values`:** neue Eingabe | 4,8 s / 37 s | 1,1 s / 3,9 s | 0,3 s / 1,5 s |
| neues Werkzeugergebnis 23 KB, 120 neue Werte | 158 s / 454 s | 13 s / 15 s | 3 s / 10 s |
| unveränderter Verlauf | 144 s / 441 s | 2,9 s / 6,6 s | 0,1 s / 0,5 s |
| Rückübersetzung | 0,8 s / 3,6 s | 0,9 s / 2,5 s | 20 ms / 100 ms |
| **70 Nutzer, `prose`:** neue Eingabe | 0,6 s / 1,1 s | 69 ms / 0,5 s | erreicht |
| neues Werkzeugergebnis 24 KB | 24 s / 43 s | 8,2 s / 13 s | 3 s / 10 s |
| unveränderter Verlauf | 22 s / 43 s | 6 ms / 11 ms | erreicht |
| Rückübersetzung | 81 ms / 120 ms | 5 ms / 8 ms | erreicht |

Was noch fehlt, nach dem Protokoll:

- **Durchsatz der Erkennung.** 70 Nutzer schicken im Lasttest im selben Augenblick je 24 KB neuen
  Text: 1,7 MB. Der Dienst schafft mit vier Threads rund 200 KB/s, also 8 s. Für 3 s braucht es
  etwa das Dreifache: mehrere Prozesse (Schritt 5).
- **Zeit unter der Sperre bei vielen neuen Werten** (`values`: 2,3 s Warten im Median). Je Fund
  zwei Abfragen der Entscheidungen und der Vergleich mit allen Personen des Chats: der
  Personenindex aus Schritt 2 und ein Nachschlagen der Entscheidungen je Anfrage statt je Fund.
- **Der Lasttest ist härter als der Alltag:** Alle 70 Nutzer senden gleichzeitig und ohne Pause.
  Im Betrieb liegt zwischen zwei Anfragen eines Nutzers die Antwortzeit des Modells. `bench.py`
  braucht dafür eine Denkpause je Nutzer; welche Lesart die Zielwerte meinen, ist zu klären.

Mit einer Denkpause von durchschnittlich 10 s zwischen den Anfragen eines Nutzers
(`bench.py --think 10`, 70 Nutzer) sind im Profil `values` alle vier Zielwerte erreicht: neue
Eingabe 36 ms / 0,2 s, Werkzeugergebnis 0,9 s / 3,2 s, unveränderter Verlauf 41 ms / 0,14 s,
Rückübersetzung 2 ms / 77 ms. Im Profil `docs` dauert das noch nie gesehene 200-KB-Dokument dann
42 s / 55 s (70 Nutzer bringen zusammen 350 KB/s, der Dienst schafft 150 KB/s); alles andere
liegt im Ziel bis auf das 95-%-Maß der Rückübersetzung (143 ms).

**Dienst-Teil der Vorab-Erkennung ist gebaut** (29.11.2026): Funde je Textstück in der
Datenbank, Stückgrenzen nach Inhalt, Zeilennummern von `read` ausgeblendet, `POST /v1/prepare`
im Hintergrund. Gemessen mit `bench.py --profile docs --prepare`: 200-KB-Dokument im Chat 0,18 s
statt 1,8 s (1 Nutzer), 1,0 s / 1,8 s statt 7,5 s / 15 s (10 Nutzer im selben Augenblick); das
Vorbereiten selbst läuft mit rund 120 KB/s auf einem Thread.

**Erkennungsprozesse sind gebaut** (Schritt 5, 29.11.2026; `workers.py`, spawn, je Prozess eine
eigene Leitung): einstellbar, Standard 2 Prozesse mit je 3 Threads, der Hauptprozess lädt dann
kein Modell. 70 Nutzer im selben Augenblick mit je 24 KB neuem Text: ganzer Lauf 14,8 s statt
27,5 s, Werkzeugergebnis 2,1 s / 11 s statt 5,5 s / 19 s; mit 4 × 2 sind es 10,8 s und
1,2 s / 8,4 s (Ziel erreicht), bei 3,4 GB statt 1,8 GB. Unter Windows noch nicht gelaufen.

**Aufbewahrung der Funde nach Herkunft ist gebaut:** unter einer Referenz angemeldete Dateien
(Wiki, Korpus) behalten ihre Funde, solange sie gehalten werden; alles andere 30 Tage.

**Festlegungen des Auftraggebers zum Korpus (29.11.2026):** Modus im Wiki-Plugin; gesucht wird
über das Wiki, je nach Art des Projekts (Wiki oder Korpus) kommen die entsprechenden Ergebnisse;
ein Ordner je Projekt; Funde bleiben, solange die Datei im Wiki oder Korpus liegt; neu geprüft
wird bei jeder Änderung; alle Dateitypen samt OCR (lokales Modell). Dazu ein Lesewerkzeug für
Dokumente: `read` und Anhänge liefern für PDF keinen Text (geprüft an opencode 2.4.1: die Datei
geht unverändert ans Modell oder, bei Modellen ohne PDF-Eingabe wie den eingetragenen, gar
nicht); „lies xyz.pdf“ soll über das Plugin umgewandelten, geprüften Text liefern.

**Auf dem M4 ausgerollt und dort gemessen (29.11.2026, Dienst 1.1.0, 2 Prozesse × 3 Threads,
eigene Testinstanz, lokales Modell geladen, aber ohne Anfrage):**

| Lauf | neue Eingabe | Werkzeugergebnis | unveränderter Verlauf | Rückübersetzung |
|---|---|---|---|---|
| 70 Nutzer mit 10 s Pause, 23 KB mit 120 neuen Werten | 25 ms / 61 ms | 0,31 s / 0,45 s | 10 ms / 29 ms | 2 ms / 6 ms |
| 70 Nutzer im selben Augenblick, 23 KB mit 120 neuen Werten | 0,29 s / 1,5 s | 4,6 s / 11 s | 0,25 s / 1,5 s | 60 ms / 1,5 s |
| 70 Nutzer im selben Augenblick, 24 KB ohne neue Werte | 29 ms / 0,18 s | 2,3 s / 10 s | 4 ms / 14 ms | 2 ms / 8 ms |
| 1 Nutzer, Dokument 200 KB | 15 ms | 1,4 s | 41 ms | 1 ms |
| 10 Nutzer im selben Augenblick, Dokument 200 KB | 95 ms / 0,39 s | 4,6 s / 5,4 s | 0,23 s / 0,87 s | 93 ms / 0,39 s |
| … vorab geprüft (Vorbereiten: 146 KB/s) | 0,18 s / 0,45 s | 0,76 s / 1,3 s | 0,16 s / 0,63 s | 70 ms / 0,47 s |

Mit Pause sind alle vier Zielwerte mit großem Abstand erreicht. Im selben Augenblick werden sie
knapp verfehlt (Werkzeugergebnis 4,6 s statt 3 s im Median). Arbeitsspeicher: Hauptprozess
0,12 GB, je Erkennungsprozess 0,71 GB; der M4 meldete danach 32 % frei, keine zusätzliche
Auslagerung. Nicht gemessen: während das lokale Modell eine Antwort erzeugt.

**Zurückgestellt (Auftraggeber, 29.11.2026):** Das Lesen von Office- und PDF-Dateien im Chat
(„lies xyz.pdf“) wird nicht als Teil des Korpus gebaut. Lesen, Erstellen und Ändern von Office-
und PDF-Dateien ist ein eigenes Vorhaben und wird gesamthaft angegangen. Vorgabe dafür: keine
eigenen Werkzeuge im Plugin, sondern lokal installierte Programme und ein Skill. Die erzeugten
Textfassungen liegen im selben Verzeichnis wie das Original in `.opencode/files`, und der Skill
lässt das Modell dort zuerst nachsehen, bevor es eine Office- oder PDF-Datei liest. Der Korpus
wandelt weiterhin beim Import um, wie das Wiki es heute tut. Der Plan dazu:
[`plan-office.md`](plan-office.md).

### Vorhaben: Projektkorpus mit Vorab-Erkennung (Anforderung des Auftraggebers, 29.11.2026)

Große Dateien sollen im Vorfeld analysiert sein, sodass beim Lesen im Chat nichts mehr erkannt
werden muss. Abgelegt werden die **Funde je Textstück**, nicht geschwärzte Texte: Platzhalter
gelten je Chat, Entscheidungen je Nutzer; die Funde gelten für alle.

- Dienst: Funde dauerhaft in der Datenbank, je Stück eines Texts (Stücke entlang der Zeilen, damit
  auch ein Ausschnitt von `read` und eine leicht geänderte Datei treffen), mit Aufbewahrungsfrist;
  ein Aufruf „vorbereiten“, der mit niedrigster Priorität erkennt und nicht wartet. Mit
  Vorab-Erkennung kann die Grenze von 400 000 Zeichen für die Namenserkennung fallen.
- Quelle der Texte: das Wiki beim Import. Weil das Wiki selbst Modellkosten verursacht, als
  Alternative eine **einfache Variante ohne Modell**: ein Projektkorpus, der die Dateien nur
  umwandelt (markitdown) und indexiert, mit dem Nebeneffekt, dass ihre Texte dem Dienst zur
  Vorab-Erkennung geschickt werden.
- Offen: wo der Korpus liegt und wie das Modell darin liest (dieselben Werkzeuge wie das Wiki?),
  welche Ordner hineingehören, wie Änderungen an Dateien bemerkt werden, Aufbewahrungsfrist der Funde.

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

## Stand der Schritte (29.11.2026, Dienst 1.1.0 auf dem M4)

| Schritt | Stand |
|---|---|
| 1 Messgrundlage | **erledigt** (`bench.py`: Protokollauswertung, Profile `prose` und `docs`, `--think`, `--prepare`) |
| 2 Aufnehmen in einem Schritt | **erledigt**: ein Schreibvorgang je Anfrage, WAL; die Funde eines Texts werden je Chat nur einmal übernommen; Personen und Firmen werden über einen Index nachgeschlagen (Laut und Schreibung), ein Test hält das gegen die alte Regel (Dienst 1.1.1) |
| 3 Erkennung aus der Sperre | **erledigt** |
| 4 Warten ohne Thread | **erledigt**: `/wait` belegt keinen Thread mehr; Test mit 100 offenen Prüfungen bei 4 Threads, `/health` und `/v1/anonymize` antworten weiter (Dienst 1.1.1); Thread-Vorrat 256 |
| 5 Erkennung auf mehrere Prozesse | **erledigt** (`workers.py`, einstellbar, Standard 2 × 3; unter Windows nicht gelaufen) |
| 6 Nur das passende Sprachmodell | **erledigt** |
| 7 Deckung | **erledigt**, dazu: gedeckte Texte überleben neue Werte, auch Tabellen |
| 8 Zwischenspeicher | **erledigt**: nach Größe begrenzt, Budget `PII_VAULT_CACHE_MB` (512), höchstens `PII_VAULT_CHATS` (300) Tresore im Speicher (Dienst 1.1.1). Gemessen auf dem Entwicklungsrechner: Hauptprozess 113 MB nach dem Start, 279 MB mit 70 Chats und 32 000 Werten, 567 MB mit 140 Chats, 58 000 Werten und 42 MB Dokumenten; die Zwischenspeicher belegten dabei 98 MB, den Rest die Tresore (4 bis 5 KB je Wert) |
| 9 Weniger über das Netz | **nicht gebaut und nach den Messungen nicht nötig** (Zeit außerhalb des Dienstes: Millisekunden) |
| 10 Große Tabellen | **erledigt** (Plugin 0.10.0, Dienst 1.4.0). Die Spaltenregel kam mit [`plan-nutzer.md`](plan-nutzer.md) (Dienst 1.3.0), samt einer Zeile je Spalte im Prüfdialog. Dazu jetzt: Das Plugin fragt je Antwort nur die Platzhalter ab, die seine Anfrage enthielt (`POST /v1/sessions/{id}/tokens`, 40 ms → 2 ms bei 25 000 Platzhaltern); `/findings` blättert und fasst Werte aus Spalten zu Gruppen zusammen (317 ms → 18 ms), ebenso `/pii` im Terminal, in der Desktop-App und die Chat-Ansicht der Weboberfläche; `bench.py --profile table` misst das. Beschrieben in `pii-schutz.md`, Abschnitt 14.5. Der gleichzeitige Fall (zehn Nutzer lesen im selben Augenblick je eine Tabelle mit 5 000 Zeilen) ist entschärft, nicht beseitigt: Die Tabellenanalyse läuft in den Erkennungsprozessen, die Schreibweisen der Werte werden dort mit berechnet; Median 8,2 s → 5,3 s. Was bleibt, ist das Eintragen der Werte im einen Hauptprozess (0,65 s je Tabelle, nacheinander); mehr bräuchte mehrere Hauptprozesse |
| 11 Abschlussmessung | **erledigt für den M4** (Tabelle oben); nicht gemessen, während das lokale Modell rechnet |
| Windows-Server | **offen**, vollständig (Abschnitt unten) |
| Mehrere Hauptprozesse | **offen**, vollständig (Abschnitt „Mehrere Hauptprozesse“ unten); nur nötig, wenn viele Nutzer im selben Augenblick große Tabellen lesen |

Zusätzlich gebaut, nicht im ursprünglichen Plan: Funde je Textstück in der Datenbank, Vorab-Prüfen
im Hintergrund (`POST /v1/prepare`), Aufbewahrung nach Herkunft, `md`-Modelle mit schlanker Pipeline.

Nicht nachgewiesen: gleiche Funde auf echten Dokumenten (`md` statt `lg`, Zerlegung in
Textstücke) – geprüft ist nur an den Testfällen. Offen beim Auftraggeber: ob die Zielwerte für
70 gleichzeitig arbeitende Nutzer gelten (erreicht) oder für 70 Anfragen im selben Augenblick
(auf dem M4 knapp verfehlt: Werkzeugergebnis 4,6 s statt 3 s im Median).

Kleiner Rest: Die Warteschlange fürs Vorab-Prüfen liegt nur im Arbeitsspeicher und geht bei
einem Neustart verloren. Das anschließende Vorhaben, der Projektkorpus im Wiki-Plugin, ist
umgesetzt (`wiki-v1.5.0`): [`plan-korpus.md`](plan-korpus.md).

## Schritte in dieser Reihenfolge (ursprüngliche Fassung; Stand siehe oben)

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

## Mehrere Hauptprozesse (offen, eigenes Vorhaben)

**Anlass.** Gemessen am 29.11.2026 mit `bench.py --profile table` (Dienst 1.4.0): Lesen zehn
Nutzer im selben Augenblick je eine Tabelle mit 5 000 Zeilen, wartet jeder im Median 5,3 s
(95 %: 8,0 s); einer allein braucht 1,2 s. Alles, was nur vom Text abhängt, läuft schon in den
Erkennungsprozessen (Tabellenanalyse, Schreibweisen der Werte). Was bleibt, verändert den Chat
und liegt deshalb im einen Hauptprozess, nacheinander: 15 000 Werte mit 57 000 Schreibweisen in
den Suchindex des Chats und in die Datenbank eintragen (rund 0,45 s je Tabelle) und die Tabelle
decken (0,2 s). Ein Python-Prozess rechnet dabei auf einem Prozessor; mehr Threads helfen nicht.

**Ob es nötig ist,** entscheidet das Lastprofil: Gewöhnliche Anfragen anderer Nutzer warten
höchstens auf eine Tabelle (unter einer Sekunde), nicht auf alle. Betroffen sind nur Nutzer, die
gleichzeitig selbst große Tabellen lesen. Vor dem Bau im Protokoll des Dienstes nachsehen, wie
oft das im Betrieb vorkommt (`lock_wait_ms` bei Anfragen mit vielen neuen Werten).

**Was zu bauen wäre.** Mehrere Hauptprozesse, die Anfragen annehmen und Chats bearbeiten:

- **Zuordnung:** Ein Chat gehört immer demselben Prozess (nach der Chat-ID verteilt), damit sein
  Tresor im Speicher an einer Stelle liegt. Unteragenten teilen den Chat ihres Aufrufers und
  damit den Prozess.
- **Gemeinsamer Stand:** Entscheidungen, Spaltenregeln, Nutzer und Teams, das Protokoll und die
  Vorab-Prüfung gelten für alle. Heute liegt dafür ein Zähler im Speicher (`global_epoch`), der
  Zwischenspeicher ungültig macht; er müsste über die Datenbank oder einen Kanal zwischen den
  Prozessen laufen. SQLite im WAL-Modus trägt mehrere schreibende Prozesse, aber nacheinander:
  messen, ob das Schreiben dann die neue Engstelle ist.
- **Prüfungen:** Eine offene Prüfung, das Warten darauf und das Übernehmen durch eine Oberfläche
  müssen den Prozess erreichen, der den Chat hält.
- **Zwischenspeicher:** Erkennung und Tabellenanalyse je Text sind heute im Hauptprozess
  gemerkt; je Prozess ein eigener Speicher verdoppelt den Bedarf, ein geteilter braucht einen
  Ort (Datenbank oder eigener Prozess).
- **Weboberfläche und Verwaltung** lesen über alle Chats und brauchen eine Sicht auf alle
  Prozesse.

**Kleinere Schritte davor,** falls doch Bedarf entsteht, ohne mehrere Prozesse: die
Namensprofile (Lautbild, Namensteile) und die Wörter für den Suchindex ebenfalls mit der
Tabelle vorberechnen; die Schreibweisen nicht mehr einzeln in die Datenbank schreiben, sondern
beim Laden eines Chats aus den Werten ableiten. Geschätzt bringt das je Tabelle noch einmal
0,1 bis 0,2 s, also etwa 4 s statt 5,3 s im gemessenen Fall.

**Fertig hieße:** zehn Nutzer im selben Augenblick, je 5 000 Zeilen, Median unter 3 s; alle
anderen Zielwerte dieses Plans unverändert erreicht; die Tests des Dienstes laufen mit einem
und mit mehreren Hauptprozessen.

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

- Zielwert für große Dokumente (Profil `docs`) festlegen; übliche und größte Dateigröße der
  Dokumentauswertung und der Zugriffsweg auf das LLM-Wiki (welches Werkzeug, welche Prüfstufe)
  sind noch zu klären. Das Protokoll des laufenden Dienstes liefert nach einigen Tagen echte Zahlen.
- Ausstattung des Windows-Servers (Kerne, Arbeitsspeicher, Windows-Version, vorhandenes Python)
  und wer ihn verwaltet (InfraScout-Knoten oder ein anderer Weg).
- Nutzer, Teams und getrennte Zugangsschlüssel sind ein eigenes Vorhaben:
  [`docs/plan-nutzer.md`](plan-nutzer.md). Beide Vorhaben berühren `engine.py`; nacheinander
  umsetzen, die Last zuerst.
