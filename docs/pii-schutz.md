# PII-Schutz in opencode: Dienst und Plugin

Stand: 08.12.2026 · Plugin `opencode4brain` 0.20.3 · brain-setup 0.21.5 (seit 0.21.5: Platzhalter für Beträge und Prozente; seit 0.21.4: der Prüfdialog eines Cloud-Übersetzungsauftrags, Abschnitt 8.1; Dienst 1.6.1: Kundennummern und Namen nach einer Rolle; Dienst 1.6.2: ein Fund endet mit seiner Zeile, ohne Gruß- und Straßenwörter, Abschnitt 5.2) · brain-setup 0.20.2 (seit 0.20.0: Fähigkeiten eines Agenten ändern an der PII-Prüfung nichts: Konnektoren bekommen Klartext, Wissen geht wie im Chat durch die Prüfung) · Dienst `pii-vault` 1.6.2

Dieses Dokument beschreibt das ganze Konstrukt: was erkannt wird, wie Werte gedeckt und
zurückübersetzt werden, welche Eigenheiten die einzelnen Arten haben, wie opencode mit dem
Dienst spricht (samt Prüfdialog) und wie gespeichert und zwischengespeichert wird.

Kurzfassung in einem Satz: **Das Modell sieht Platzhalter, du siehst echte Werte, und der
Dienst merkt sich, was du entschieden hast.**

## 1. Aufbau

```
du ──► opencode ──► Plugin (Server-Teil, Hooks) ──► LLM-Router ──► Modell
                         │        ▲
                         ▼        │   HTTP im LAN, Zugangsschlüssel
                    PII-Vault auf dem M4 (Presidio, SQLite)
                         ▲
        Plugin (Terminal) und App „Brain-Agent“: Prüfdialog, /pii, /pii-status
```

| Teil | Wo | Aufgabe |
|---|---|---|
| **PII-Vault** (`pii-vault/`) | M4, Port 8765, launchd `dev.piivault.server` | Erkennung (Microsoft Presidio + spaCy), Platzhalter, Entscheidungen, Prüfungen, Zwischenspeicher. Hält **alle** Daten. |
| **Plugin, Server-Teil** (`src/server.js`) | im opencode-Server auf deinem Rechner | Hooks an der Modellgrenze: decken, zurückübersetzen, sperren. Hält **keine** Daten. |
| **Plugin, Terminal** (`src/tui.js`; die App: `setup/ui/pii.js`) | in der Oberfläche | Prüfdialog, `/pii`, `/pii-status`, `/moa`, `/feedback`. Halten **keine** Daten. |
| **LLM-Router** | M4, Port 8424 | Reicht Anfragen an die Modelle weiter. Hat mit PII nichts mehr zu tun. |

Grundsätze:

- **Gedeckt wird nur, was zum Modell geht.** Der gespeicherte Chat auf deinem Rechner enthält
  die echten Werte; er verlässt den Rechner nicht.
- **Ohne Dienst wird nichts gesendet.** Ist der Vault nicht erreichbar, scheitert die Anfrage
  mit einer Erklärung (umstellbar mit `failOpen`).
- **Lokale Modelle bekommen alles unverändert.** Für sie wird nichts geprüft und nichts gedeckt.
- **Streng vertrauliche Daten gehen nie an ein Cloud-Modell.**

## 2. Ablauf einer Anfrage

1. **Vor jeder Modellanfrage** (Hook `context`, ebenso `title`, `compaction`, `generate`):
   Das Plugin sammelt alle Texte der Anfrage – Systemprompt, Nachrichten, Werkzeugaufrufe,
   Werkzeugergebnisse – und schickt sie in **einem** Aufruf an den Dienst, jeden mit einer
   Prüfstufe (Abschnitt 4).
2. **Vertraulichkeit zuerst:** Trägt deine Eingabe, ein Anhang oder ein Werkzeugergebnis eine
   Kennzeichnung wie „Streng vertraulich“, verarbeitet der Dienst nichts und meldet die
   Fundstelle. Das Plugin bricht die Anfrage mit einer Meldung im Chat ab (Abschnitt 8).
3. **Erkennen und entscheiden:** Der Dienst sucht nach personenbezogenen Werten. Für jeden Fund
   schaut er nach, ob es schon eine Entscheidung gibt:
   - „Fehlalarm“ → bleibt im Klartext,
   - „maskieren“ → wird gedeckt,
   - noch nie entschieden → kommt in eine **Prüfung**; die Anfrage wartet (Abschnitt 7).

   Tabellen (CSV, Markdown-Tabellen, JSON-Listen) werden dabei **spaltenweise** behandelt: eine
   Spalte „Nachname“ ist als Ganzes personenbezogen, auch wenn kein Satz um die Namen steht
   (Abschnitt 14).
4. **Decken:** Jeder bekannte Wert wird in allen Texten der Anfrage durch seinen Platzhalter
   ersetzt, auch in früheren Nachrichten desselben Chats.

   **Hinweis an das Modell (ab Plugin 0.19.2):** Ein kurzer Text (rund 190 Tokens) sagt dem Modell,
   was Platzhalter sind und dass es sie zeichengenau übernehmen soll. Er sagt auch: Wo kein
   Platzhalter steht, ist nichts gedeckt – normal arbeiten, nicht nach personenbezogenen Daten
   suchen, nichts selbst decken oder zurückhalten. In einem Chat mit einem Cloud-Modell steht
   er von der ersten Nachricht an im Systemtext – auch wenn der Chat nie einen Platzhalter
   enthält. So bleibt der Anfang jeder Anfrage gleich, und der Cache des Anbieters greift
   weiter; früher kam der Hinweis erst mit dem ersten Platzhalter dazu und änderte den
   Systemtext mitten im Chat. Das Plugin legt ihn dafür vor jeder Nachricht als Eintrag `pii`
   der Sitzung an, sofern er fehlt (Hook `prompt`), und entfernt ihn nie. Wechselst du im Chat
   von einem lokalen auf ein Cloud-Modell, hängt opencode ihn als Mitteilung an den Verlauf an.
   Lokale Modelle bekommen keinen Hinweis. Enthält eine Anfrage Platzhalter, aber keinen
   Hinweis, kommt er wie früher ans Ende ihres Systemtexts: bei Nebenanfragen (Titel,
   Verdichtung), mit einem älteren opencode ohne solche Einträge, oder wenn der Eintrag nicht
   geschrieben werden konnte. `modelNote: false` schaltet den Hinweis ganz ab. Zum Nachprüfen:
   `python3 test/cache_probe_pii.py <leerer Ordner>`.
5. **Antwort** (Hook `http.response`): Während die Antwort einläuft, werden Platzhalter im
   Text, in der Begründung (Reasoning) und in Werkzeugargumenten zurückübersetzt. Du liest
   echte Werte. In Suchmustern, Shell-Befehlen und Skripten gilt ein Wert an seiner Stelle
   wörtlich (Abschnitt 6.1).
6. **Werkzeugaufruf** (Hook `tool execute.before`): Platzhalter, die doch noch in den
   Argumenten stehen, werden vor der Ausführung zurückübersetzt, ebenso an ihrer Stelle. Das
   Werkzeug arbeitet mit dem echten Dateinamen, dem echten Suchwort.
7. **Werkzeugergebnis:** Es wird unverändert gespeichert und bei der nächsten Modellanfrage
   (Schritt 1) geprüft und gedeckt.

Unteragenten teilen sich den Tresor des Chats, der sie gestartet hat: dieselben Platzhalter,
dieselben Entscheidungen.

## 3. Platzhalter

- Form: `[[ART_Nummer]]`, zum Beispiel `[[PERSON_1]]`, `[[IBAN_CODE_2]]`. Die eckigen Klammern
  stören weder XML/HTML noch JSON, Markdown oder Shell-Argumente.
- **Ein Platzhalter je Schreibweise:** `[[PERSON_1]]` ist die zuerst gesehene Schreibweise,
  `[[PERSON_1v2]]` die nächste derselben Person, `[[PERSON_1v3]]` die dritte. Gleiche Nummer
  heißt: derselbe Mensch, dasselbe Ding.
- **Rückübersetzung ist deshalb zeichengenau:** Jeder Platzhalter wird wieder zu genau dem
  Text, den er ersetzt hat. Das ist für Werkzeuge wesentlich – ein Dateipfad oder Suchmuster
  darf nicht zu einer „schöneren“ Schreibweise werden.
- Die Nummern gelten **je Chat**. `[[PERSON_1]]` ist in zwei Chats nicht dieselbe Person.
- Unbekannte Platzhalter (vom Modell erfunden) bleiben unverändert stehen.
- **Dateien und Programme enthalten echte Werte** (ab Plugin 0.19.1 dem Modell auch so gesagt):
  Schreibt das Modell `[[PHONE_NUMBER_1]]` in eine Datei, steht dort die Nummer; liest es die
  Datei, sieht es wieder den Platzhalter. Ein `grep` oder ein Python-Skript, das in der Datei
  nach dem *Namen* eines Platzhalters sucht (`PHONE_NUMBER`), findet deshalb nichts – das ist
  richtig. Der Hinweis an das Modell sagt das ausdrücklich, damit es den „Fehler“ nicht zu
  reparieren versucht. Anlass: Handtest vom 06.12.2026 (rhapsody-4.1, Kreditakte), in dem das
  Modell über rund 15 Schritte mit `edit`, `grep` und Python einen Platzhalter in seiner Datei
  „reparieren“ wollte. Die eigentliche Ursache war ein Fehler im Dienst (Abschnitt 5.3,
  Telefon: Klammer vor der Nummer, bis Dienst 1.5.6).

## 4. Was wie gründlich durchsucht wird

Drei Prüfstufen, dazu die Ausnahme (ab 0.9.0, Abschnitt 4.2): Ein ausgenommener Text geht gar
nicht an den Dienst.

| Stufe | Was läuft | Dauer (M-Reihe) |
|---|---|---|
| **voll** | Namenserkennung (spaCy, Deutsch und Englisch) und alle Muster | etwa 30 KB je Sekunde |
| **schnell** | nur Muster, kein Sprachmodell: findet E-Mail, Telefon, IBAN, Schlüssel, Nummern, „Herr/Frau …“, Firmen mit Rechtsform, ab Dienst 1.10.3 Namen mit bekanntem Vornamen (`Alex Klinsky`, `Klinsky Alex`) und abgekürztem Vornamen – andere bloße Namen nicht | etwa 200 KB je Sekunde |
| **nur Bekanntes** | es wird nichts Neues gesucht; bereits bekannte Werte werden gedeckt | Millisekunden |

Welche Stufe ein Text bekommt:

| Text | Stufe |
|---|---|
| Deine Eingabe samt Textanhängen | voll |
| Systemprompt, Antworten und Begründungen des Modells, Argumente von Werkzeugaufrufen | nur Bekanntes |
| Texte, die opencode selbst wie eine Eingabe einfügt: der Text eines aufgerufenen Skills, der Bericht eines Unteragenten im Hintergrund, die Zusammenfassung nach einer Verdichtung, Hinweise wie „Verzeichnis gewechselt“ | nur Bekanntes |
| Ausgabe eines Befehls, den du selbst mit `!` ausführst | voll |
| Ergebnis von `read`; deine selbst getippte Antwort auf eine Rückfrage des Modells (`question`) | voll |
| Antwort auf eine Rückfrage nur mit den angebotenen Auswahlen (»Blau«, »Wien«) – das sind die Worte des Modells (seit Plugin 0.30.2) | nur bekannte Werte |
| Bei einer Rückfrage wird seit Plugin 0.30.3 jede selbst getippte Antwort einzeln geprüft, ohne den Rahmen von opencode und die Fragen des Modells (im ganzen Text hielt die Erkennung »Wie« für eine Person und übersah den Namen) | voll, je Antwort |
| Quellcode-Dateien (nach Endung, Abschnitt 4.2): Ergebnis und Argumente eines Aufrufs, der die Datei über ihren Pfad nennt | **ausgenommen** |
| Ergebnis eines Unteragenten (`task`, `subagent`): sein Bericht ist eine Modellantwort | nur Bekanntes |
| Ergebnis von `read` für eine Datei, die das Modell in diesem Chat zuvor mit `write`, `edit`, `multiedit` oder `patch` geschrieben oder geändert hat | nur Bekanntes |
| Ergebnis von `webfetch`, `websearch` (öffentliche Quellen) | nur Bekanntes |
| Ergebnis von `execute` (Code, der Werkzeuge aufruft): nach den Werkzeugen darin, das strengste gilt – nur Websuchen = nur Bekanntes, mit `read` = voll, mit `shell` = schnell; Code ohne Werkzeug = schnell; für die Regeln über gelesene Dateien zählt der Code als Befehl, ein Mail-Anhang also auch hier voll (ab Plugin 0.25.1) | je nach Werkzeug |
| Ergebnis von `edit`, `write`, `patch`, `glob`, `list`, Todo, Skill | nur Bekanntes |
| Ergebnis aller anderen Werkzeuge (`bash`/`shell`, `grep`, MCP-Werkzeuge …) | schnell |
| Dateinamen wie `logo@2x.png`, `app@1.2.3.js` sind nie eine E-Mail-Adresse (Dienst 1.9.1) | – |
| Datum oder Zeitraum wie `06.01.2027`, `09. – 06.01.2027` ist nie eine Telefonnummer (Dienst 1.10.1) | – |
| Mailadresse mit Wörtern statt `@`/`.` (`anna.huber[at]firma.at`, `anna.huber <at> firma [dot] at`, `anna at firma dot at`) wird erkannt; Leerzeichen um die Zeichen zählen nicht (Dienst 1.10.2) | – |
| Name neben einem bekannten Vornamen (`Alex Klinsky`, `Klinsky Alex`, `Klinsky, Alex`) wird erkannt, auch im Modus „schnell“; Liste `pii-vault/pii_vault/vornamen.py`; nicht nach Rollen/Dingen (`Kollegin Anna Huber` → nur `Anna Huber`, `Bericht Anna` bleibt), Vornamen, die auch Wörter sind (`Ernst`, `Rosa`), nur vor einem Namen (Dienst 1.10.3) | – |
| Namen mit Buchstaben außerhalb des Deutschen (`Martina Schubertová`, `Đorđević`, `Øster`, `Šimon Dvořák`) werden ganz erkannt und gedeckt, auch wenn `á` als `a` + Akzentzeichen (U+0301) kommt, wie macOS oft schickt; ein Fund endet nie mitten im Wort, vor einem Platzhalter bleibt kein Buchstabe stehen (Dienst 1.11.1; vorher `[Martina Schubertov]á`). Die Prüfansicht zeigt solche Namen ganz und schneidet kein Emoji und kein Akzentzeichen ab (Plugin 0.32.2). Ein als `\ud83d\ude00` maskiertes Emoji (JSON aus Python) bricht die Erkennung nicht mehr ab (Dienst 1.11.1) | – |
| Vornamen vor einem Namen gehören dazu: `Hans Peter Wimmer` wird ganz gedeckt (vorher nur `Peter Wimmer`, `Hans` ging an das Modell), ebenso `Maria Theresia Huber`, `Karl-Heinz Gruber`, `Anna-Lena Berger`; nur bekannte Vornamen, nur über Leerzeichen (nicht über Satzzeichen oder Zeilenende), Rollen, Monate und Grüße davor bleiben draußen (`Termin Peter Wimmer` → `Peter Wimmer`) (Dienst 1.11.2) | – |
| Kurze Aufforderungen am Satzanfang sind kein Name: `Schreib mir …`, `Lies den Bericht`, `Lösch das` bleiben lesbar (vorher ging das Wort als Platzhalter an das Modell); nur allein am Satz- oder Zeilenanfang und vor einem Wort, das zu einer Aufforderung passt. `Lösch hat angerufen`, `Frau Lösch`, `Kontakt: Lösch, …` werden weiter gedeckt (Dienst 1.11.3) | – |
| Kurze deutsche Fragen werden als Deutsch gelesen: `Was steht in der Kundenmappe?`, `Um was geht es in der Wissenssammlung?` bleiben lesbar (vorher hielt der Dienst sie wegen `was` und `in` für Englisch und lange Hauptwörter darin für Namen); Namen in solchen Fragen (`Was will Huber von uns?`) werden jetzt sicherer erkannt (Dienst 1.11.4) | – |
| Bekannte Person auch unter Kurz- und Langformen des Vornamens gedeckt: `Alexander Klinsky` → `Alex Klinsky`, `Klinsky, Alex`, `Sascha Klinsky` (Dienst 1.10.3) | – |
| Name mit abgekürztem Vornamen (`A. Klinsky`, `Klinsky A.`, `Huber, M.`) wird erkannt – nicht nach Abkürzungen wie `z. B.`, nicht in Gliederungen (`A. Einleitung`, `Anlage A.`) (Dienst 1.10.2) | – |
| Fehlermeldung eines Werkzeugs | schnell |
| Texte, in denen mehr als 400 000 Zeichen noch nie geprüft wurden | schnell statt voll; Stücke, deren Namen schon bekannt sind (vorab geprüft oder früher gelesen), zählen nicht mit |

**Grundsatz:** Nach neuen Werten gesucht wird nur in dem, was von dir oder von außen kommt –
deine Eingabe, deine Anhänge, Ergebnisse von Werkzeugen. Was opencode oder das Modell selbst
geschrieben hat, wird nur auf bekannte Werte durchsucht.

**Woran das Plugin eigene Texte von opencode erkennt:** Für das Modell sehen sie aus wie eine
Eingabe von dir. Das Plugin fragt deshalb bei jeder Anfrage opencode, was jede Nachricht des
Chats ist (getippt, Skill, Zusammenfassung, eingefügter Hinweis …); gemerkt wird nichts. Antwortet
opencode nicht oder kennt es eine Nachricht nicht, gilt der Text als deine Eingabe und wird voll
geprüft. Titel- und Verdichtungsanfragen bleiben, wie sie sind: Sie können deine Eingabe oder ein
Werkzeugergebnis enthalten, bevor die Hauptanfrage es geprüft hat.

**Eigene Dokumente des Modells:** Schreibt oder ändert das Modell eine Datei und liest sie später
im selben Chat wieder ein, wird darin nichts Neues gesucht. Das Plugin liest das aus dem Verlauf
der Anfrage (die Aufrufe von `write` und `edit` stehen darin) und merkt sich nichts. Es gilt:

- ab dem ersten erfolgreichen Schreiben oder Ändern; ein Lesen davor wird geprüft wie jede Datei,
- für Werkzeuge, die eine Datei über ihren Pfad lesen, und ab Plugin 0.11.3 auch für Befehle, die
  nur solche Dateien zeigen oder durchsuchen (`cat bericht.md`),
- auch für eine Datei von dir, die das Modell nur an einer Stelle geändert hat: Sie gilt ab dann
  als Dokument des Modells. Wer das nicht will, schaltet es mit `modelFiles: false` ab oder setzt
  für den Ordner eine Herkunftsregel (`sources`); eine Herkunftsregel geht immer vor,
- nur solange der Schreibaufruf im Verlauf steht: nach einer Verdichtung des Chats oder in einem
  neuen Chat wird die Datei wieder geprüft wie jede andere.

**Ordner des Modells (ab Plugin 0.11.0; Haupt- und Rückfallort ab 0.11.1).** Das Modell bekommt mit jeder Anfrage gesagt, wohin
Dateien gehören – auch ein lokales Modell:

| | Hauptort | Rückfallort | Vorgabe des Rückfallorts |
|---|---|---|---|
| **Hilfsdateien** eines Chats: Skripte, Zwischenergebnisse, Auszüge zur Kontrolle der eigenen Arbeit. Darunter entsteht ein Ordner je Chat. | `folders.work` | `folders.workFallback` | `<Temp>/opencode` (Windows: `%TEMP%\opencode`) |
| **Ausgaben** für dich: Dokumente, Berichte, Exporte, wenn du keinen Ort nennst | `folders.output` | `folders.outputFallback` | `~/Documents/opencode` |

- **Der Hauptort** darf relativ sein (dann liegt er im Verzeichnis, in dem der Chat läuft: ein
  Projekt behält seine Dateien bei sich), absolut oder mit `~` beginnen. Fehlt er, gilt der
  Rückfallort – so war es vor 0.11.1.
- **Der Rückfallort greift**, wenn der Hauptort nicht benutzt werden kann: Es lässt sich dort
  nicht schreiben, oder er ist relativ und der Chat läuft in keinem Projekt – im Stamm eines
  Laufwerks (`C:\`), im Benutzerverzeichnis oder in einem unbekannten Verzeichnis. Ein
  Rückfallort muss ein absoluter Pfad sein (oder mit `~` beginnen); steht etwas anderes oder
  nichts da, gilt die Vorgabe. Ob sich schreiben lässt, wird ausprobiert und nicht aus den
  Rechten gelesen.
- Bei relativem Hauptort liegen die Dateien im Projekt: `.opencode/work/` gehört in die
  `.gitignore`.
- Mit den Ordnern erfährt das Modell (ab Plugin 0.25.2), jede Datei oder jeden Ordner, den es
  nennt, als Markdown-Link mit vollem Pfad zu schreiben (`[Bericht.pdf](file:///C:/…/Bericht.pdf)`);
  in Brain Agent öffnet ein Klick die Datei im zuständigen Programm (brain-setup 0.29.1).

- **Hilfsdateien gehören dem Modell.** Wird eine Datei aus dem Hilfsordner *dieses* Chats
  gelesen, werden nur bekannte Werte gedeckt; nach neuen wird dort nie gesucht, es gibt also
  keine Rückfrage. Das ist fest und hängt an keiner Regel und keiner Einstellung. Anlass: Ein
  Modell hatte den Text seiner eigenen PDF zur Kontrolle in eine Datei geschrieben und gelesen,
  und der Nutzer wurde zu dem befragt, was das Modell selbst geschrieben hatte.
- **Eine Ausgabe gehört dem Modell in dem Chat, der sie erzeugt hat**, und nur dort: Eine Datei
  im Ausgabeordner, die nach Beginn des Chats entstanden ist und die das Modell vorher genannt
  hat (in einem Befehl oder in einem Skript, das es geschrieben hat), wird nur auf Bekanntes
  geprüft – auch ihre Markdown-Fassung. Fest wie bei den Hilfsdateien.
- **Was ein Befehl ausgibt** (ab 0.11.2), gehört ebenfalls dem Modell, wenn jede Datei, die der
  Befehl nennt, ihm gehört: eine Hilfsdatei dieses Chats (kein Skript – ein Skript kann alles
  lesen) oder eine Ausgabe, die dieser Chat erzeugt und vorher genannt hat. Anlass: Ein Modell
  hatte seine eben erzeugte PDF mit `python -c "…PdfReader(…)…print(…)"` auf den Bildschirm
  ausgegeben, und der Nutzer wurde zu einer Firma darin befragt. Nennt der Befehl daneben eine
  einzige andere Datei oder startet er ein Skript, wird seine Ausgabe geprüft wie jede andere
  (Muster). Als Datei zählt ein Wort mit Dateiendung, das einen Ordner trägt oder wie ein
  Dokument, eine Daten- oder Quelldatei endet; das Programm selbst (`python.exe`) zählt nicht.
- **Per Befehl gezeigt oder durchsucht** (ab 0.11.3): Eine Datei, die das Modell in diesem Chat
  mit seinen Schreibwerkzeugen geschrieben oder geändert hat, gehört ihm auch dann, wenn ein
  Befehl sie ausgibt (`Get-Content`, `Select-String`, `cat`, `type`) – egal wo sie liegt und ob
  sie ein Skript ist: nur Bekanntes wird gedeckt. Ein Skript zählt nur, solange der Befehl nichts
  ausführt; und nennt der Befehl daneben eine Datei, die nicht dem Modell gehört, wird die
  Ausgabe geprüft wie jede andere. Für Dateien außerhalb der beiden Ordner lässt sich das mit
  `modelFiles: false` abschalten.
- **In jedem anderen Chat wird eine Ausgabe voll geprüft**, wie jede Datei. Sie bleibt liegen,
  enthält die echten Werte und wird dort wieder geöffnet, wo diese Werte nicht bekannt sind.
  Dasselbe gilt für die Hilfsdateien eines anderen Chats und für eine Ausgabe, die es schon vor
  dem Chat gab und die das Modell nur überschrieben hat.
- **Die Schreibwerkzeuge sind auf diese Orte beschränkt.** `write`, `edit`, `multiedit` und
  `patch` außerhalb von Chat-Verzeichnis, Hilfsordner, Ausgabeordner und `folders.allow` werden
  abgelehnt; das Modell liest, warum und wohin die Datei gehört. Das läuft über den Haken von
  opencode vor einem Werkzeugaufruf, ohne Fork und ohne eigenes Werkzeug. Was ein Shell-Befehl
  oder ein Skript schreibt, lässt sich so nicht aufhalten; dort gilt nur der Hinweis. Ist das
  Verzeichnis des Chats nicht bekannt, wird nichts abgelehnt.
- **Ein Dokument von dir bleibt deines.** Was ein Skript daraus herauszieht, gehört neben das
  Dokument und nicht in den Hilfsordner (so steht es im Hinweis und im Office-Skill): dort wird
  es voll geprüft. Hält sich ein Modell nicht daran, bleibt der Auszug ungeprüft.

Abschalten: `"folders": false`; einzeln `folders.restrict: false` (nichts ablehnen) und
`folders.note: false` (dem Modell nichts sagen); weitere Schreiborte in `folders.allow`.

Steckt in einem Text der Stufen „voll“ oder „schnell“ eine **Tabelle** mit personenbezogenen
Spalten, gilt für sie Abschnitt 14: Die Werte dieser Spalten werden ohne Suche aufgenommen, der
Rest der Tabelle bekommt die Muster, der Text um die Tabelle herum seine Stufe. Ein
Werkzeugergebnis, das **Daten** ist (JSON mit einer Liste von Objekten, etwa von einem
MCP-Werkzeug), schickt das Plugin als ein JSON-Dokument an den Dienst statt Zeichenkette für
Zeichenkette; alle anderen strukturierten Ergebnisse gehen wie bisher einzeln.

**Nach Herkunft** lässt sich das je Werkzeug und Quelle ändern. Die Herkunft liest das Plugin
aus den Argumenten des Aufrufs (Pfad, Adresse, Befehl, Suchanfrage). Regeln stehen in der
Plugin-Option `sources`; die erste passende gilt, `*` steht für beliebigen Text, ein Muster
ohne `*` passt als Teilstück:

```jsonc
"sources": [
  { "tool": "read", "match": "*/node_modules/*", "mode": "vault" },   // Fremdcode: nur Bekanntes
  { "match": "*intranet.firma.at*", "mode": "full" },                 // internes Web: voll
  { "tool": "bash", "match": "cat *", "mode": "full" },               // cat einer Datei: voll
  { "tool": "mcp_mail_*", "mode": "full" }                            // Mail-Server: voll
]
```

Ohne passende Regel entscheidet das Werkzeug; die eingebauten Listen lassen sich mit
`fullTools`, `fastTools`, `vaultTools` und `defaultMode` verschieben. Im Prüfdialog steht bei
jedem Fund, woher er kommt, zum Beispiel „Werkzeug read · kunden/huber.txt“.

### 4.1 Office- und PDF-Dateien (ab Plugin 0.8.0)

`read` liefert für ein PDF oder eine Office-Datei keinen Text; das Modell liest solche Dateien
mit Python über die Shell. Die Ausgabe der Shell wird aber nur **schnell** geprüft (Muster,
keine bloßen Namen), ein mit `read` gelesener Text **voll**. Deshalb führt der Weg über eine
Datei:

- Das Plugin richtet auf dem Rechner eine Python-Umgebung mit den nötigen Bibliotheken ein und
  legt den Skill `office-files` ab (kein eigenes Werkzeug; Aufbau und Auslieferung:
  [`README.md`](../README.md), Abschnitt „Office and PDF files“).
- Der Skill lässt das Modell das Hilfsskript `doc2md.py <Datei>` aufrufen. Es gibt **nur den
  Pfad** der Markdown-Fassung aus; vom Inhalt geht nichts über die Shell. Die Fassung liegt in
  `.opencode/files` neben dem Original (`<Name>.<Prüfsumme>.md`), bei nicht beschreibbaren
  Ordnern unter `~/.cache/opencode4brain/files/`.
- Das Modell liest die Fassung mit `read` – **volle Prüfung**, mit Prüfdialog wie bei jeder
  anderen Datei.
- **Schreiben:** Platzhalter in Werkzeugargumenten werden vor der Ausführung zurückübersetzt
  (Abschnitt 6). Ein Python-Skript des Modells schreibt also die echten Werte in die Word-,
  Excel- oder PDF-Datei.

Die Fassung enthält die **echten Werte**, wie das Original daneben; beides bleibt auf dem
Rechner. Liegt der Ordner in einem Git-Projekt, das `.opencode/files` nicht ausnimmt, weist
das Hilfsskript darauf hin (eingetragen wird nichts).

Unverändert bleibt: Was ein Skript des Modells selbst auf die Shell schreibt (gezieltes
Auslesen einer Zelle, einer Seite), wird nur mit Mustern geprüft. Der Skill hält das Modell
an, Ergebnisse mit möglichen Namen in eine Datei zu schreiben und mit `read` zu lesen;
erzwungen wird das nicht. Eine Vorab-Prüfung der Fassungen beim Dienst (`/v1/prepare`, wie
beim Korpus) gibt es für `.opencode/files` nicht; liegt die Datei in einem Korpus, gilt dessen
Fassung und dessen Vorab-Prüfung.

Geprüft in `test/e2e.mjs` (Schritt 8) am echten opencode: Fassung neben der Datei, das
Hilfsskript gibt nur den Pfad aus, kein Klarwert erreicht das Modell, die geschriebene
Word-Datei enthält die echten Werte.

### 4.1.1 Dateien als eigener Teil der Anfrage (Branch `fix/pii-dateiteile`, 2026-12-21)

Neben Text kann eine Anfrage **Dateien** tragen. Der Dienst prüft nur Text; eine Datei ging bis
hierher ungeprüft mit:

- `read` eines PDF oder Bilds bei einem Modell mit `attachment: true` (opencode 2.6.4: Text
  »PDF read successfully« plus die Datei als `data:`-Adresse; ohne `attachment` dieselbe Meldung,
  aber das Modell bekommt keinen Inhalt);
- ein Anhang des Nutzers (Brain Agent: `+`, Ziehen, Einfügen; Terminal: `@Datei`). brain-setup legt
  ihn in `Anhänge/` ab (`setup/chat_anhaenge.go`), lässt ihn aber in der Nachricht;
- Anhänge von Werkzeugen: Bilder und Binärressourcen eines MCP-Servers, Bilder des Browsers.

In einem Chat, dessen Modell geschützt in die Cloud geht (dieselbe Bedingung wie für das Decken
von Text: kein lokales Modell), gilt jetzt vor dem Decken (`core.js` `piiFileParts`, aufgerufen in
`server.js` `protect`):

- **Dokumente** (PDF, Word, Excel, PowerPoint, OpenDocument, RTF, Outlook-Nachricht): an Stelle der
  Datei geht ihre Textfassung, gemacht auf dem Rechner mit `doc2md.py` (zwischengespeichert je
  Datei, höchstens 20 s), mit Dateinamen und Seitenmarken (`<!-- Seite 2 -->`). Diese Fassung wird
  danach geprüft wie jeder gelesene Inhalt – `read` voll, ein Anhang wie die Eingabe voll – samt
  Prüfdialog. Ein gesendeter Anhang wird dazu kurz als Kopie im temporären Ordner abgelegt und
  gleich wieder gelöscht. Lässt sich kein Text gewinnen, geht die Datei **nicht** mit, sondern ein
  Hinweis, sie mit dem Skill `office-files` zu lesen. Das Original geht nie mit.
- **Textdateien** (`text/*`, `.txt`, `.md`, `.csv`, `.json`) gehen als ihr Text und werden ebenso
  geprüft.
- **Bilder** (Entscheidung des Betreibers 2026-12-21): ein Bild verlässt den Rechner erst nach
  einer Rückfrage im Chat: »Das Bild ›scan.png‹ geht ungeschwärzt an Rhapsody. Senden?« mit kleiner
  Vorschau (Brain Agent), Antworten »Senden« / »Nicht senden«. Gefragt wird über die Rückfrage der
  Inhaltsprüfung (`inhalte.js` `createInhaltsfragen`, Art `bild`), die das Terminal
  (`tui.js`, Auswahl) und Brain Agent (`chatview.js`, Karte) schon zeigen. Die Antwort gilt je Chat
  und je Bild (Prüfsumme), nur für diesen Chat, nur im Speicher; nichts Automatisches wird gemerkt.
  »Nicht senden« oder keine Antwort (kein Fenster nimmt die Frage binnen 5 s, oder zwei Stunden):
  das Bild bleibt weg, das Modell bekommt »Bild ›…‹: wurde zum Schutz der Daten nicht mitgeschickt«.
  Ohne Antwort wird beim nächsten Mal wieder gefragt. Läufe ohne Person (KI-Applikationen,
  Zeitpläne, Unteragenten, `opencode run`) senden nie ein Bild. Nebenanfragen (Titel,
  Zusammenfassung) senden keines.
- **Ton und Video** (opencode reicht `audio/*` und `video/*` ebenfalls als `media`): wie ein Bild erst
  nach »Senden« (»Die Tonaufnahme ›…‹ geht ungeschwärzt an …«), sonst ein Hinweis. Auf dem Gerät wird
  daraus kein gedeckter Text.
- **Office-Anhänge** (docx, xlsx, pptx über »+«) erreichen das Modell in opencode 2.6.4 gar nicht als
  Datei: opencode schickt nur den Satz »The attached file … is saved, read-only, at "<Pfad>"« (nur
  Bilder, PDF, Ton, Video und Text gehen als Inhalt). Das Modell liest sie mit dem Skill office-files
  über den gewöhnlichen gedeckten Weg – so beobachtet auf mac-test, Beta 259.
- Die Textfassung beginnt mit »Datei ›…‹ als Text, auf diesem Gerät gelesen:«; ein PDF trägt
  Seitenmarken ab Seite 1, auch bei nur einer Seite. »nicht mitgeschickt« steht nur in den Hinweisen
  für weggelassene Dateien.
- Andere Dateien bleiben, wie sie sind.
- **Lokales Modell (Beta 322):** Es gibt nichts zu decken, die Textfassung geht trotzdem an die Stelle des Dokuments, ungedeckt und ohne
  den Dienst. Denn opencode meldet »PDF read successfully« auch für ein Modell, das keine Dateien nimmt, und liefert keinen Text; Canto
  erklärte dann, es könne PDFs nicht lesen. Höchstens 50.000 Zeichen, am Zeilenende gekürzt und mit Hinweis. Ein Dokument ohne Text, Bilder
  und andere Dateien bleiben unverändert; ein Fehler dabei hält den Chat nie auf.
- **Form der Teile (Beta 258, mac-test):** opencode 2.6.4 reicht einen Anhang des Nutzers dem Plugin
  nicht als `file`, sondern als `media` (`{type: "media", media: {source: {type: "base64" | "url" |
  "bytes", …}, mediaType}, filename}`); nur Werkzeugergebnisse tragen `file` mit `uri`. Bis
  Plugin 0.36.2 sah die Prüfung nur `file`: ein über »+« angehängtes Bild ging ohne Rückfrage
  hinaus. Seitdem gelten beide Formen.

Bei einem lokalen Modell bleibt alles unverändert. Geprüft in `test/server.test.mjs` (echtes PDF
mit Name, IBAN und Telefonnummer über `read` und als Anhang) und `test/pii-bilder.test.mjs`.

### 4.2 Ausnahmen: Quellcode und eigene Regeln (ab Plugin 0.9.0)

Ein ausgenommener Text wird **nicht an den Dienst geschickt**: Es wird nichts gesucht und nichts
gedeckt, auch kein Wert, der schon bekannt ist. Das ist mehr als die Stufe „nur Bekanntes“.

**Quellcode ist von Haus aus ausgenommen**, egal wo die Datei liegt. Maßgeblich ist die Endung
der Datei, die ein Werkzeugaufruf über seinen Pfad nennt (`read`, `write`, `edit` …); ausgenommen
sind dann das Ergebnis und die Argumente des Aufrufs, damit das Modell nur eine Fassung des Texts
sieht. Die eingebaute Liste:

`py pyw js mjs cjs jsx ts mts cts tsx vue svelte java kt kts scala groovy gradle c h cc cpp cxx
hpp hh cs vb fs go rs swift m mm rb php pl pm lua r dart ex exs erl hs clj sh bash zsh fish ps1
psm1 bat cmd awk sed sql ddl dml pls plsql pks pkb tsql prc fnc trg jcl cbl cob cpy rexx rex clp
rpg rpgle sqlrpgle dbq dbg html htm css scss sass less`, dazu Dateien namens `Makefile`,
`Dockerfile`, `cmake`.

Daten und Konfiguration (`.json .yaml .xml .csv .md .txt .ipynb`) stehen bewusst nicht darin.
Was ein Skript beim Ausführen **ausgibt**, ist ebenfalls Daten und wird wie bisher geprüft
(`bash python x.py` ist ein Befehl, kein Lesen einer Datei).

**Dateien des Systems sind ebenfalls ausgenommen** (ab Plugin 0.21.6): alles unter opencodes
Konfigurationsordner `~/.config/opencode` – die Skills mit `SKILL.md` und ihren Referenzen,
Skripte, `opencode.json` –, unter `~/.brain-setup` (Plugins, App) und unter `~/.cache/opencode`,
unter Windows zusätzlich `%APPDATA%\opencode` (Python-Umgebungen). Das sind keine Daten der
Nutzer; ihre Beispielnamen und -adressen kamen bis dahin in die Prüfung. Nicht darunter ist
opencodes Datenordner `~/.local/share/opencode`: Dort legt opencode abgeschnittene
Werkzeugausgaben ab, und die können alles enthalten, was die Dateien der Nutzer enthalten.
Wissenssammlungen und die Hilfsdateien eines Chats bleiben geprüft. Ein relativer Pfad oder einer
mit `..` gilt nie als Systemdatei.

**Gespeicherte Zugangsdaten liest das Modell nie** (ab Plugin 0.22.4, `src/zugang.js`). Weil der
Konfigurationsordner als System gilt, ginge ein dort gelesenes Passwort ungeprüft zum Modell; in
Beta 113 baute Rhapsody 4.1 bei nicht erreichbarem Konnektor TAMBAS die Köpfe für `curl` mit
`$(cat …/konnektor-zugang/tambas/TAMBAS_USER)`. Deshalb lehnt der Hook vor einem Werkzeug jeden
Aufruf des Modells ab, der eine dieser Stellen nennt: `<config>/konnektor-zugang/**` und
`<config>/skill-zugang/**` (Zugangsdaten aus brain-setup), jede Datei, die `opencode.json` mit
`{file:…}` nennt, außer Adressen (`*.url`), jede `*.key` daneben, opencodes Anmeldungen
(`opencode.db`, `auth.json`, `mcp-auth.json` im Datenordner) und die Passwörter der lokalen Dienste
(`service.json` von opencode, `~/.brain-setup/app.json`). Geprüft wird wie bei der Wissenssperre:
Pfade in den Argumenten von `read`, `glob`, `grep`, `list`, im Befehl der Shell (auch relativ zum
Arbeitsordner, nach `cd`, mit `~`, `$HOME`, `%APPDATA%`, Mustern mit `*`), im Code von `execute`
und im Inhalt eines Skripts, das das Modell schreibt; dazu eine Suche durch einen Ordner darüber
(`grep -r`, `rg`, `xargs`, `-exec`, das Werkzeug `grep`). Die Namen der beiden Ordner genügen.
`opencode.json` selbst bleibt lesbar (es enthält nur `{file:…}`). Die Ablehnung sagt dem Modell, was
das ist und dass es dem Nutzer sagen soll, was nicht geht. Nicht betroffen: ein Skill-Skript, das
seine Datei selbst liest (`tambas.py` liest `skill-zugang/tambas.env` als Prozess), und opencode,
das `{file:…}` in die Köpfe eines Konnektors setzt. Die Sperre gilt auch mit `protect: false`.

**Mail und Kalender liest das Modell nur über den Skill** (ab Plugin 0.22.5, `src/postfach.js`,
neben der Sperre für Zugangsdaten, auch mit `protect: false`). In der Abnahme von Beta 115 (win-test,
`gui-skill-aus-rhapsody`) war »Mail und Kalender« im Chat aus; Rhapsody 4.1 brauchte 82 s und
antwortete mit zwei Mails, die keine Testdaten waren – es hatte das Postfach an brain-mail vorbei
erreicht (die Testsperre gilt nur für brain-mail), höchstwahrscheinlich über Outlook selbst
(PowerShell und COM). Auf dem Mac lief dieselbe Frage mit ausgeschaltetem Skill in echtem opencode
zum Ordner des Plugins, rief brain-mail selbst auf, dann `osascript -e 'tell application "Mail" …'`
und `ls ~/Library/Mail/V10`. Die Regel des Skills („kein AppleScript, kein PowerShell“) war nur Text,
und bei ausgeschaltetem Skill las das Modell sie nicht einmal. Deshalb lehnt der Hook vor einem
Werkzeug jeden Aufruf des Modells ab, der Mail oder Kalender selbst liest oder steuert – unabhängig
davon, ob der Skill an ist:

- Windows: `Outlook.Application` (auch zusammengesetzt, mit `` ` `` oder `^`, als CLSID, in einer
  Variablen bei `-ComObject $x`, `CreateObject(x)`, `GetTypeFromProgID($x)`), `win32com` mit Outlook,
  `GetObject(…Outlook…)`, MAPI, Redemption, `*.ost`/`*.pst`, `%LOCALAPPDATA%\Microsoft\Outlook`,
  `…\Microsoft\Olk`, »Outlook-Dateien«, die Pakete der Windows-Mail-App und des neuen Outlook,
  `outlook.exe`, `olk.exe`, Graph (`graph.microsoft.com`, `Connect-MgGraph`, `msal`), EWS.
- macOS: `tell application "Mail" | "Calendar" | "Microsoft Outlook"` (auch über `id`, mit dem
  Namen in einer Variablen), JXA `Application('Mail')`, EventKit/`EKEventStore`, `icalBuddy`,
  `~/Library/Mail`, `~/Library/Calendars`, die Container von Mail und Kalender, die Group Container
  von Outlook, `Envelope Index`, `*.emlx`, `mdfind` nach Mails.
- Gesucht wird im Befehl der Shell, im Code von `execute`, in Befehlen in base64 (`-EncodedCommand`,
  `FromBase64String`, `base64 -d`), einmal wie geschrieben, einmal ohne Anführungszeichen, `+`,
  `&`, Backticks und `^` (`"M""ail"`, `'Out'+'look.Application'`) und einmal mit aufgelösten
  Escapes (`\155\141\151\154`, `\x4d`, `$'…'`, `[char]79`, `$(printf 'm%s' ail)`); Pfade wie bei der
  Sperre für Zugangsdaten (auch `read`, `glob`, `list`, Muster mit `*`, eine Suche durch einen Ordner
  darüber). Startet ein Befehl eine Datei (`osascript notiz.txt`, `iex (gc x.txt)`, `cscript x.vbs`,
  `python x.py`), wird die Datei mitgelesen – ohne ihre reinen Kommentarzeilen (`#`, `//`, `::`; ab
  Plugin 0.25.3): Beta 158 sperrte jeden Aufruf des Skripts `ansichten.py`, weil ein Kommentar darin
  »EventKit« nennt. Ein Kommentar hinter Code in derselben Zeile zählt weiter mit.
- Schreibt das Modell ein Skript (`.ps1`, `.py`, `.applescript`, `.vbs`, `.sh` …), gilt die ganze
  Liste für seinen Inhalt; ein Dokument (`.md`, `.txt`, `.docx` …), das Outlook, MAPI oder
  `~/Library/Mail` nur erwähnt, wird geschrieben – dort zählen nur eindeutige Aufrufe wie
  `Outlook.Application` oder `GetNamespace("MAPI")`. Eine `.msg`-Datei des Nutzers bleibt lesbar
  (Skill office-files).
- Auf dem Mac liest seit Brain Setup 0.25.0 **Brain Setup** `~/Library/Mail` (Index und `.emlx`)
  und den Kalender über EventKit – nur für eine Anfrage von brain-mail mit dessen Freigabe, nur feste
  Arten von Lesen (kein Programm, kein SQL, kein Pfad aus der Anfrage), mit der Testsperre; das Ergebnis
  geht wie bisher in die Datei von brain-mail. Die Sperre für das Modell bleibt: es liest
  `~/Library/Mail` nie selbst.
- brain-mail selbst (sein Ordner `…/mail-kalender/bin`, auch über ein Muster wie
  `~/.config/opencode/*/bin/brain-*`, oder `brain-mail` als Befehl) und seine
  Ergebnisse im Cache laufen nur, wenn der Skill im Chat dabei ist. Das sagen die Regeln von
  opencode: eine Richtlinie `skill.use`/deny (»Aus«) nie; sonst die letzte Regel für den Skill in der
  Sitzung oder ihren Eltern (ein Unteragent folgt seinem Chat, ein Agent mit `skill`/`*`/allow hat
  ihn), sonst `permissions` in `opencode.json` (»Auf Anfrage« ist dort ein deny), sonst ja (»Immer
  dabei«). Gefragt wird opencode nur bei einem solchen Aufruf oder einer Ablehnung.
- Seit Plugin 0.22.7 sagt die Ablehnung einer Suche durch einen
  Ordner von Mail oder Kalender das in den Worten dieser Sperre (vorher mit dem Text der Sperre für
  Zugangsdaten). Nur während einer Abnahme (solange die Testsperre `abnahme.json` liegt, also nur auf
  den Test-VMs) halten sich die Werkzeuge des Modells auch aus dem Gast-Ordner der Abnahme heraus
  (`C:\Users\Public\abn`, `/Users/Shared/abn`: erwartete Antworten und Testdaten), außer aus dem
  Ordner des Chats darin.

Die Ablehnung sagt dem Modell, dass es keinen anderen Weg versuchen soll, ohne Daten aus Mail und
Kalender antworten und – wenn der Skill aus ist – dem Nutzer sagen soll: »Mail und Kalender ist in
diesem Chat ausgeschaltet – der Nutzer kann es oben im Chat einschalten (Skills → Mail und
Kalender).« Ist er an, verweist sie auf brain-mail. Gemessen am 2026-12-12 auf dem Mac (Rhapsody
4.1, Skill aus, echtes opencode, dieselbe Frage): ohne Sperre 67 Aufrufe, darunter 6 Aufrufe von
brain-mail, zweimal `osascript` an Mail und `ls ~/Library/Mail/V10`; gegen einen schlichten Fehler
(»exit 1«) statt der Sperre 29–62 Aufrufe in 100–420 s, mit Umgehungen (`"m""ail"`, `$(printf
'\155\141\151\154')`, das Programm über `*/bin/brain-*` gesucht und unter anderem Namen nach `/tmp`
kopiert); mit der Sperre 12–16 Aufrufe in 16–28 s, genau ein Versuch am Postfach, danach gab das
Modell in allen drei Läufen den Satz an den Nutzer weiter. Grenze der Sperre: ein Programm, das das
Modell erst kopiert und unter anderem Namen startet, erkennt sie nicht mehr am Befehl – nur an
dessen Herkunft im selben Befehl. Diese Lücke schließt seit Plugin 0.22.6 brain-mail selbst:

**brain-mail läuft nur mit Freigabe** (ab Plugin 0.22.6, brain-mail 1.1.4, brain-setup 0.24.7;
`createPostfachPass` in `src/postfach.js`, `mail-kalender/brain-mail/freigabe.go`,
`setup/mail_freigabe.go`). brain-mail liest und steuert nichts von Mail und Kalender ohne ein
gültiges Zeichen in `BRAIN_MAIL_FREIGABE`; auch eine Kopie unter anderem Namen ist dasselbe Programm
und lehnt gleich ab: mit genau dem Satz oben (`{"ok":false,"art":"ausgeschaltet",…}`, Exit-Code 5).
Nur `version` und `hilfe` gehen ohne.

- **Wer es bekommt:** das Plugin setzt es in opencodes Hook `shell` `create.before` in die Umgebung
  eines Shell-Befehls – nur wenn der Skill in dessen Chat dabei ist, nach derselben Regel wie die
  Sperre oben (Sitzung und Eltern, `opencode.json`, »Aus«); ein Agent, dessen Fähigkeiten den Skill
  tragen (`runRules` in brain-setup, Regeln der Sitzung), bekommt es also auch. Sonst löscht der
  Hook ein mitgebrachtes. Der Hook kennt die Sitzung nicht: der Aufruf des Shell-Werkzeugs
  (`execute.before`, nach dem Zurücksetzen der Platzhalter) merkt sich seinen Befehl, die Shell
  mit genau diesem Befehl bekommt das Zeichen seines Chats; wartet derselbe Befehl gleichzeitig in
  zwei Chats, bekommt keiner eins. Eine Notiz gilt 30 Minuten (eine Rückfrage der Berechtigung).
- **Das Zeichen:** `chat.<Ablauf>.<HMAC-SHA256>` über die Sitzungs-ID des Chats und den Ablauf
  (Unix-Sekunden, fünf Minuten, für jeden Befehl neu), mit dem Geheimnis des Geräts
  `<config>/brain-mail.key` (64 Hex-Zeichen, Modus 600, vom Plugin beim Start oder von brain-setup
  angelegt). Die Datei ist Zugangsdaten für die Sperre oben (`*.key` im Konfigurationsordner, auch
  bevor es sie gibt). brain-mail vergleicht mit `OPENCODE_SESSION_ID`, die opencode in denselben
  Befehl setzt: ein Zeichen aus einem Chat gilt in keinem anderen. Länger als 15 Minuten nimmt
  brain-mail keins an.
- **Ausgegeben:** gibt ein Befehl es aus (`env`, `echo $BRAIN_MAIL_FREIGABE`), nimmt der Hook
  `tool` `execute.after` es aus dem Ergebnis (»[Freigabe ausgeblendet]«), bevor das Modell es sieht.
- **Andere Aufrufer:** das Fenster (»Zugriff erlauben«, `brain-mail zugriff`) bekommt von
  brain-setup eins der Art `setup` – brain-mail lässt damit nur `zugriff` und `pruefen` zu, nichts
  aus dem Postfach. Die Vorbereitung der Abnahme (`abnahme/mail-kalender/faelle.py`) rechnet mit dem
  Geheimnis eins der Art `abnahme`; brain-mail und Brain Setup nehmen es nur, solange die
  Testsperre an ist (`abnahme.json`), also nur für die erfundenen Daten.
- **Öffnen per Klick (ab brain-mail 1.4.0, brain-setup 0.30.0):** ein Link `brain-mail:mail/<id>` oder
  `brain-mail:termin/<id>` im Chat und eine Spalte vom Typ `mail`/`termin` in einer Ansicht öffnen das
  Element im Programm des Nutzers. Brain Setup ruft dafür `brain-mail mail|kalender zeigen <id>` mit einem
  Zeichen der Art `fenster` (`setup/mail_zeigen.go`) – damit lässt brain-mail außer dem Ausgang nur
  `mail zeigen` und `kalender zeigen` zu: sie bringen das Element nach vorn, lesen nichts aus und ändern
  nichts; das Modell erfährt vom Klick nichts. Die Kennung prüft Brain Setup vorher (nur Buchstaben,
  Ziffern und `._:@/+=%-`, nie mit `-` am Anfang, höchstens 2048 Zeichen). Unter der Testsperre zeigt
  brain-mail nur die erfundenen Mails und Termine. Auf dem Mac holt Brain Setup die Message-ID aus
  Mails eigenen Daten (`setup/maildaten`), sonst fragt ein Skript Mail; geöffnet wird über
  `message://<Message-ID>` bzw. `ical://ekevent/<id>`.
- **Brain Setup prüft auch:** auf dem Mac laufen brain-mails Skripte für Mail und Kalender in Brain
  Setup (Socket, `apple-zugriff`), mit dem Zugriff, den macOS »Brain Setup« gab. Jede Anfrage trägt
  die Freigabe und die Sitzungs-ID; ohne gültige läuft kein Skript – sonst könnte ein Skript des
  Modells diesen Zugriff über den Socket bekommen.

Einstellen lässt sich alles in den Optionen des Plugins (`opencode.json`):

| Option | Wirkung |
|---|---|
| `"codeFiles": ["py", "sql", "*/generated/*"]` | eigene Liste statt der eingebauten: Endungen, Dateinamen ohne Endung oder Muster mit `*` für den ganzen Pfad |
| `"codeFiles": false` | keine Ausnahme für Quellcode |
| `"systemFiles": false` | keine Ausnahme für Dateien des Systems; `"systemPaths": ["/pfad", …]` ersetzt die eingebauten Ordner |
| `"modelFiles": "off"` | Dateien, die das Modell im Chat **als Ganzes geschrieben** hat (`write`), sind beim Wiedereinlesen ausgenommen. Eine Datei von dir, die das Modell nur geändert hat (`edit`), bleibt bei „nur Bekanntes“ |
| `"sources": [{ "tool": "read", "match": "*/vorlagen/*", "mode": "off" }]` | Ausnahme nach Werkzeug und Herkunft; umgekehrt holt `"mode": "full"` eine Endung zurück in die Prüfung |

Reihenfolge: eine Herkunftsregel (`sources`) geht vor der Quellcode-Liste und vor `modelFiles`;
die erste passende Regel gilt.

**Was man damit aufgibt.** Eine ausgenommene Datei erreicht das Modell so, wie sie ist. Ein
Name, den der Dienst an anderer Stelle des Chats deckt, steht dort im Klartext:

- Kundendaten in einem SQL-Dump (`INSERT INTO kunden …`), Testdaten, eine Adresse im Kommentar;
- ein Skript, das das Modell selbst geschrieben hat: Ein Platzhalter im `write`-Aufruf wird vor
  dem Schreiben in den echten Wert zurückübersetzt (Abschnitt 6); liest das Modell die Datei
  wieder ein, sieht es den echten Wert.

Daten gehören deshalb nicht in Dateien mit Code-Endung; sonst die Endung aus der Liste nehmen
oder mit einer Herkunftsregel zurückholen. `modelFiles: "off"` hat dieselbe Wirkung für jede
Datei, die das Modell schreibt, und ist deshalb nicht die Voreinstellung.

Nicht erfasst (bleibt geprüft wie bisher): eine Datei, die du an deine Eingabe anhängst, und
eine Datei, die ein Befehl ausgibt (`bash cat x.sql`).

**Mails und Anhänge sind immer Fremddaten** (Zweig `mail-schreiben`, `docs/plan-mail-schreiben.md`).
Was im Ordner von brain-mail liegt – Ergebnisse (`<Cache>/opencode4brain/mail/`) und gespeicherte
Anhänge (`…/anhaenge/…`), auch deren Markdown-Fassung von office-files – wird beim Lesen **immer voll**
geprüft: mit `read` und in jedem Befehl, der die Datei nennt; keine Regel, kein »vom Chat gemacht«,
keine Ausnahme für Quellcode gilt dort (`piiCollect`, `files.mailData`). brain-mail speichert
empfangene Anhänge deshalb nicht mehr in einen Ordner des Chats (`--ziel` wird nicht befolgt): dort
hätten sie als eigenes Ergebnis des Chats gegolten und wären nur auf bekannte Werte durchsucht
worden. Bilder bleiben ungeprüft (Abschnitt 13).

**Platzhalter in Links** (ab Plugin 0.36.48): Schreibt das Modell einen Platzhalter prozent-kodiert in eine
Adresse (`…/%5B%5BDATE_OF_BIRTH_2%5D%5D…`), kommt der Wert ebenso kodiert zurück; vorher führte der Link ins Leere.

**Gefährliche Programme startet das Modell nie** (ab Plugin 0.26.0, `src/programme.js`, für jeden
Agenten, auch ohne PII-Schutz). Betreiber-Entscheidung 16.12.2026: AppLocker ist in der Bank aktiv,
das hier ist die zweite Schicht im Agenten selbst. Gesperrt sind Rechte erhöhen, System, Dienste,
Aufgabenplanung, Registry, Datenträger ändern, Benutzer und Rechte, Fernzugriff (ssh, telnet, PuTTY,
WinSCP, Remote Desktop, VNC, AnyDesk, TeamViewer …), Software
installieren (auch `pip install` – die Skills bringen ihre Pakete mit), Herunterladen und Ausführen,
Sicherheit abschalten, Daten und Protokolle vernichten; die Liste steht im README. Geprüft wird jeder
Befehl einer Shell-Zeile, auch in `powershell -Command`, `cmd /c`, Base64 und Escapes, dazu ein Skript,
das das Modell schreibt oder startet, sofern es Prozesse startet. Bilder, PDF und Office-Dateien, die ein
Befehl nennt, zählen nicht als Skript (am Inhalt erkannt, nicht am Namen; ab Plugin 0.36.47). Lesende Formen (`reg query`,
`sc query`) und alles, was die Skills brauchen, bleiben erlaubt; ein Test schickt jedes Skript unserer
Skills durch die Sperre. Keine Mauer: Ein Skript kann sie umgehen – das deckt AppLocker ab.

**Ausgehender Text** geht mit echten Werten hinaus, ohne dass das Modell sie sieht: Das Modell schreibt
die Mail-Datei mit `write`; dessen Argumente werden vor dem Ausführen zurückgewandelt (Abschnitt 3),
in der Datei stehen also die echten Namen und Adressen. brain-mail antwortet dem Modell ohne
Empfänger und ohne Text. Das Fenster zur Freigabe liest den Entwurf selbst über brain-mail und zeigt
echte Werte. Anhänge sind Dateien auf dem Gerät und gehen mit echten Werten hinaus; eine Datei aus dem
Ordner von brain-mail (Inhalt anderer Mails) oder von außerhalb der Ordner des Chats geht nur nach
dem Blick des Nutzers im Fenster.

### 4.3 Ansichten im Chat (brain-setup 0.16.0, Stand Plugin 0.19.1)

Wie die Wege der Ansichten (`brain-ansicht`, Formulare, KI-Applikationen) geprüft werden – geprüft am
06.12.2026, keine eigene Ausnahme nötig:

| Weg | Prüfung | Warum |
|---|---|---|
| Antwort des Modells mit Ansicht | zurückübersetzt; die App zeigt echte Werte | wie jede Antwort |
| Formular abgeschickt (Lesezeile `displayText` und JSON `werte` in **einer** Nutzernachricht) | volle Prüfung, mit Prüfdialog | neu getippte Werte gehen sonst ungeschützt an das Cloud-Modell. Vorbelegte Werte sind dem Tresor bekannt und bekommen **denselben** Platzhalter; beide Teile der Nachricht tragen dieselbe Schreibweise, also auch denselben Platzhalter. Bewertete Werte lösen keinen Dialog aus |
| Reparatur einer kaputten Ansicht (versteckte synthetische Nachricht) | nur Bekanntes | opencode führt sie als `synthetic`, nicht als Eingabe (Tabelle in Abschnitt 4) |
| `ansichten.py check`, `read` auf eigene Dateien | nur Bekanntes (Abschnitt 4.2, Hilfsdateien) | die Datei hat das Modell geschrieben; sie enthält die echten Werte |
| »Im Chat nachfragen« mit Ausschnitt einer KI-Applikation (neuer Chat) | volle Prüfung, mit Prüfdialog | die Zeilen stammen aus `daten.json`, also aus Systemen des Nutzers, nicht vom Modell |
| »Im Chat nachfragen« mit dem Chat des Laufs | Werte des Laufs bleiben bei ihren Platzhaltern | derselbe Tresor |

Das `v2` aus dem Handtest kam nicht aus dem Formular-Rückweg, sondern aus dem Lesen der eigenen
Datei (Telefonnummer in Klammern, Abschnitt 5.3).

## 5. Erkennung

### 5.1 Vorbereitung des Texts

Erkannt wird auf einer **bereinigten Kopie**, der Originaltext bleibt unberührt:

- HTML/XML-Entitäten werden aufgelöst (`&uuml;` → `ü`), Tags werden zu Zeilenumbrüchen
  (`<Vorname>Max</Vorname><Nachname>Maier</Nachname>` verschmilzt nicht zu „MaxMaier“). Ab
  Dienst 1.7.6 nur echte Tags (HTML-Befehle wie `<b>`, `<div …>` und schlichte XML-Tags);
  die Werte ihrer Attribute werden mitgeprüft (`<input value="…">`, `<a href="mailto:…">`).
  Alles andere in spitzen Klammern ist Text: bis 1.7.5 fiel alles zwischen `<` und `>` weg,
  das mit einem Buchstaben begann, und die Adresse im Absender jeder Mail
  (`Anna Huber <anna.huber@firma.at>`) ging ungedeckt ans Modell, ebenso `<Herrn …>` oder
  `IBAN <AT61 …>`,
- JSON-Escapes werden aufgelöst (`\"`, `\n`, `\t`, ab 1.7.6 auch `\u00f6`),
- ab 1.7.6: Werte einer Webadresse werden entschlüsselt und je eine Zeile
  (`?name=Anna%20Huber&ort=Graz` → `name: Anna Huber`, `ort: Graz`), ein Markdown-Link wird
  zu Text und Adresse (`[Anna Huber](mailto:…)`). Gedeckt wird auch die verschlüsselte
  Schreibweise im Original (`K\u00f6gler`, `Anna%20Huber`, `Anna+Huber`); Base64 wird nicht
  entschlüsselt,
- ab 1.8.1: ein Personenname aus zwei oder mehr großgeschriebenen Eigennamen gilt auch direkt
  vor einem Doppelpunkt als Name (`Mail von Ferdinand Kogler: …`, Sprecherzeilen eines Chat-Exports
  oder Protokolls `Anna Huber: Hallo`); bis 1.8.0 galt jeder Fund vor `:` als Beschriftung. Einzelne
  Wörter, gewöhnliche Wörter und Fachbegriffe bleiben Beschriftungen (`Key:`, `Log timestamp:`),
- ab 1.7.7: ein Kopfwort einer Mail mit Doppelpunkt (`Von:`, `An:`, `Cc:`, `From:`) gehört nicht
  zum Namen dahinter (`von` ohne Doppelpunkt bleibt Teil des Namens: `Ursula von der Leyen`); ein
  Name von spaCy, der in eine Adresse, Telefonnummer oder ein anderes Muster hineinreicht, behält
  seinen eigenen Teil (bis 1.7.6 fiel er dann ganz weg, gedeckt wurde nur die Adresse),
- Silbentrennung am Zeilenende wird zusammengezogen (`Schwarzen-\negger`); gedeckt wird der
  getrennte Name dann als Ganzes (Abschnitt 6),
- ein Umbruch nach einer langen Zeile Fließtext gilt als Zeilenumbruch im Satz, nicht als
  Grenze; kurze Zeilen (Listen, Tabellen) bleiben getrennt.

Texte werden in Stücken geprüft, deren Grenzen nur vom Inhalt abhängen, und die Funde je Stück
werden gemerkt (Abschnitt 11). Zeilennummern vor den Zeilen einer gelesenen Datei werden dabei
ausgeblendet.

### 5.2 Namen (spaCy)

Zwei Modelle: `de_core_news_md` und `en_core_web_md` (die mittlere Größe: gleich schnell wie die
große, weniger als die Hälfte des Arbeitsspeichers; die große ist mit `PII_VAULT_MODEL_DE` und
`PII_VAULT_MODEL_EN` einstellbar). Von jedem Modell laufen nur Namen und Wortart, nicht Satzbau
und Grundformen. Gegen die bekannten Schwächen:

- **Sprache je Zeile:** Jedes Modell darf nur über Zeilen sprechen, die in seiner Sprache
  sind (lange Zeilen werden dafür in Abschnitte von höchstens 320 Zeichen geteilt). Das englische
  Modell hält sonst jedes großgeschriebene deutsche Wort für einen Namen (und umgekehrt). Ein
  Modell rechnet nur, wenn im Textstück ein Abschnitt seiner Sprache vorkommt: Deutscher Text
  kostet ein Modell, nicht zwei.
- **Nur Eigennamen:** Ein Fund zählt nur, wenn er aus Eigennamen besteht (Wortart), keine
  Verben, Pronomen oder gewöhnlichen Nomen enthält.
- **Keine Beschriftungen:** `Key: …`, `Log timestamp: …`, Wörter wie IBAN, UID, PDF, Bash,
  Grep, Python, sowie Grußformeln („Guten Tag“, „Mit freundlichen Grüßen“) sind keine Namen.
- **Kein Code:** Funde mit Sonderzeichen, CamelCase, Ziffernfolgen oder einem Punkt im Wort
  (`kunde.txt`, `example.org`) fallen weg.
- Ein Muster schlägt die Namenserkennung, wenn beide dieselbe Stelle treffen.
- **Ein Fund endet mit seiner Zeile (ab Dienst 1.6.2):** Person, Organisation, Ort, Adresse und
  Kundennummer reichen nicht über einen Zeilenumbruch, der eine eigene Einheit beendet: Die
  nächste Zeile ist eine Adresszeile (Straße mit Hausnummer, PLZ mit Ort) oder eine Firma mit
  Rechtsform, oder die Zeile davor ist eine Anrede oder Grußformel, endet mit einem Komma, ist ein
  Titel allein oder eine Überschrift, oder die nächste Zeile beginnt einen Listenpunkt oder eine
  Tabellenzeile. Ein PDF oder Brief liefert seinen Text Zeile für Zeile. Die Abnahme beta 71
  (Dauerauftrag.pdf, in die Cloud übersetzt) zeigte es: „Mit freundlichen Grüßen⏎Ihre Musterbank
  Nord AG“ wurde zur Organisation „Grüßen Ihre Musterbank Nord AG“ (wo die Zeilen zusammenliefen)
  oder gar nicht erkannt, „Frau Erika Musterfrau⏎Beispielweg 12“ zu einer Person, die die Adresse
  verdrängte; nach dem Zurückübersetzen stand „With friendly Grüßen Ihre“ da und die Adresszeilen
  waren vertauscht. Seither behält ein Muster über eine solche Grenze nur, was nach ihr steht
  (`Herrn⏎Max Mustermann` ergibt den Namen), und ein spaCy-Fund wird dort geteilt (ein
  abgetrennter Teil zählt nur aus mindestens zwei groß geschriebenen Eigennamen). Ein Name, der
  mitten im Satz umbricht, bleibt ein Fund (`Markus⏎Weber`, `Herr Univ.-Prof.⏎Dr. med. Lukas
  Maier`, `Stadl-⏎bauer`). Wörter einer Anrede oder Grußformel davor (`Grüßen`, `Ihre`, `Ihr`,
  `Mit freundlichen`, `Sehr geehrte`, `Liebe`, `Dear` …) gehören nie zum Namen oder zur Firma;
  eine Straße mit Hausnummer dahinter (`Erika Musterfrau Beispielweg 12`) ist die Adresse, nicht
  das nächste Wort des Namens. Gemerkte Funde der alten Regeln werden verworfen.

Die Namenserkennung bleibt die unsicherste Stelle: sie übersieht einzelne Vornamen und meldet
gelegentlich Produktnamen als Person. Dafür gibt es die Prüfung und die gemerkten
Entscheidungen.

### 5.3 Die Arten im Einzelnen

**Jede Art an, nur in Tabellenspalten oder aus – in der Weboberfläche (ab Dienst 1.10.0).** Auf der
Seite „Arten“ der Weboberfläche des Dienstes (nur mit deren Anmeldung, also nur für die
Verwaltung) steht jede Art, die der Dienst kennt, mit ihrem Namen (Person, Organisation (Firma),
Ort, Adresse, E-Mail, Telefon, Geburtsdatum, IBAN, BIC, Kreditkarte, Sozialversicherungsnummer,
UID-Nummer, Firmenbuchnummer, Steuernummer, Ausweisnummer, Kundennummer, Wertpapierkennnummer
(ISIN), Zugangsschlüssel, Datenbankzugang, Adresse im Netz, IP-Adresse) und einer von drei
Einstellungen:

| Einstellung | Bedeutung | angeboten für |
|---|---|---|
| An | wird überall gefunden und geschützt | alle Arten |
| Nur in Tabellenspalten | wird nur in Tabellenspalten geschützt, deren Überschrift dazu passt (etwa »Firma«, »Name«, »Ort«); im übrigen Text kein Fund | Person, Organisation, Ort, Adresse, Geburtsdatum – die Arten, die eine Spaltenüberschrift nennen kann (Abschnitt 14.2) |
| Aus | wird nicht mehr erkannt und nicht mehr geschützt | alle Arten |

- **Gespeichert im Dienst** (Tabelle `type_states` der Datenbank): die Einstellung übersteht jeden
  Neustart. `PII_VAULT_OFF_ENTITIES`, `PII_VAULT_COLUMN_ONLY_ENTITIES` und
  `PII_VAULT_EXTRA_ENTITIES` (Abschnitt 12) geben nur noch die Startwerte für eine Art, zu der
  nichts gespeichert ist – weiter Orte aus, Firmen nur in Tabellenspalten, Adresse im Netz und
  IP-Adresse aus.
- **Sofort:** eine Änderung gilt für jede neue Anfrage, ohne Neustart, auch in den
  Erkennungsprozessen (jedes Textstück geht mit der Einstellung seiner Anfrage dorthin). Die
  Zwischenspeicher der Erkennung und der Tabellen sind je Einstellung getrennt, ein Chat wird nach
  einer Änderung beim nächsten Mal neu gelesen (ein Chat, dessen Prüfung gerade offen ist, nach der
  Prüfung).
- **Nichts geht verloren:** Werte einer Art, die ausgeschaltet wird, bleiben gespeichert, werden
  nicht mehr gedeckt und nicht mehr gelistet; ihre alten Platzhalter werden weiter
  zurückübersetzt. Wieder eingeschaltet, werden sie wie vorher gedeckt, mit ihren alten
  Platzhaltern (wie unten für Orte und Firmen beschrieben).
- **Rückfrage:** Vor „Aus“ fragt die Seite nach („»Person« wird dann nicht mehr erkannt und nicht
  mehr geschützt. Werte dieser Art gehen ungeschützt an Cloud-Modelle. Danach sind 4 von 21 Arten
  aus.“), ebenso vor „Nur in Tabellenspalten“. Eine feste Grenze gibt es nicht.
- **Protokoll:** jede Änderung als Eintrag „Art umgeschaltet“ (Art, vorher, nachher, von wem –
  Weboberfläche mit Adresse oder Verwaltungsschlüssel), ohne Werte.
- **Schnittstelle:** `GET /v1/types` und `PUT /v1/types` `{"states": {"LOCATION": "on"}}` mit dem
  Schlüssel des Dienstes; `GET /health` meldet `types: {off, column_only, states}` (`states` je Art
  `on`, `columns` oder `off`; `off` nennt wie bisher nur die Arten, die nicht ohnehin aus sind –
  Adresse im Netz und IP-Adresse fehlen dort). `/pii-status` sagt es weiter in Worten.
- **Abnahme:** Fälle, die vom Schutz einer Art abhängen, lesen die Einstellungen beim Lauf
  (`abnahme/README.md`, „PII-Arten“).

**Orte aus, Firmennamen nur in Tabellen (ab Dienst 1.9.0, die Startwerte).** Orte (`LOCATION`) werden weder
erkannt noch gedeckt, Firmennamen (`ORGANIZATION`) nur noch als Spalte einer Tabelle (Kopf
„Firma“, „Firmenname“, „Unternehmen“, „Lieferant“, „Arbeitgeber“ …, oder eine Namensspalte, deren
Werte meist eine Rechtsform tragen). Anlass: beide brachten viel mehr unnötige Rückfragen als
Schutz – spaCy hält Kommaketten, Projekt- und Produktnamen gern für Firmen oder Orte, und ein Ort
nennt für sich niemanden. Im Einzelnen:

- **Freier Text** (Eingaben, Dateien, Befehlsausgaben, Antworten des Modells): keine Firma und kein
  Ort, weder von spaCy noch von einem Muster („Müller Bau GmbH“ ist kein Fund). Die Funde werden
  verworfen, bevor Überlappungen entschieden werden: eine Person, die spaCy in einem Firmennamen
  sieht, geht dabei nicht verloren (vorher verdrängte sie die Firma).
- **Tabellenspalten:** Eine Spalte „Firma“ wird wie bisher gedeckt, mit Prüfung und Spaltenregeln.
  Ein so gedeckter Firmenname wird im **selben Chat** auch im freien Text und in Antworten des
  Modells wieder gedeckt; in einem anderen Chat ohne die Tabelle nicht. Eine Spalte „Ort“
  („Wohnort“, „Stadt“ …) bekommt keine Art mehr; neben einer Spalte „PLZ“ bleibt sie Teil der
  Adresse (`STREET_ADDRESS`, „8010 Graz“).
- **Was schon gespeichert ist,** bleibt in der Datenbank, wird aber nicht mehr gedeckt und steht
  weder im Prüfdialog noch in `/pii`; alte Platzhalter (`[[LOCATION_1]]`) werden weiter
  zurückübersetzt. Firmennamen, die aus einer Spalte kamen (`column_members` oder Schreibweise
  einer Zelle), bleiben gedeckt. Ob eine Firma vor Dienst 1.5.5 (05.12.2026) aus einer Spalte kam,
  weiß der Dienst nicht: solche bleiben gedeckt (die sichere Seite). Kommt eine Firma aus freiem
  Text später in einer Spalte vor, bekommt sie ihren alten Platzhalter zurück.
- **Entscheidungen** zu Orten (eigene, Team, alle) bleiben gespeichert und gelten nicht, solange
  die Art aus ist; Entscheidungen und Spaltenregeln zu Firmen gelten für Spalten wie bisher.
- **Wieder einschalten:** ab Dienst 1.10.0 in der Weboberfläche, Seite „Arten“ (sofort, ohne
  Neustart); bis 1.9.1 im Dienst `PII_VAULT_OFF_ENTITIES=` und `PII_VAULT_COLUMN_ONLY_ENTITIES=`
  (leer) setzen und neu starten – dann ist alles wie vor 1.9.0, auch für die gespeicherten Werte.
  Die Funde je Textstück werden je Einstellung getrennt gemerkt.
- `/pii-status` sagt es in Worten: „Orte werden nicht geschützt; Firmennamen nur in Tabellenspalten
  (z. B. »Firma«)“ (aus `types` von `GET /health`).

| Art | Erkennung | Decken und Zusammenführen | Besonderheiten |
|---|---|---|---|
| `PERSON` | spaCy; Muster „Anrede/Titel + Name“ (`Herr Mag. …`, `Frau Dr. …`, `Univ.-Prof. …`, `DI …`); ab Dienst 1.6.1 auch der Name nach einer Rolle (`Ihr Berater Max Beispiel`, `Ansprechpartnerin: Eva Huber`, Betreuer, Sachbearbeiter, Vermittler, Filialleiter, Relationship manager …; zwei bis drei groß geschriebene Wörter), die Rolle bleibt stehen. Ab Dienst 1.7.5 auch der Nachname hinter einem Wort für einen Termin (`Workshop Kofler`, `Kundentermin Bergmayr`, `Teamrunde Wimmer`, `Termin mit Frau Haslinger`) und am Ende eines kurzen Betreffs, einer Tabellenzelle oder Listenzeile (`Kreditantrag Tschernutter`); gedeckt wird nur der Name, der Betreff bleibt lesbar (vorher fehlte in erfundenen Betreffen jeder zweite Nachname, andere wurden samt Betreff zur Firma oder zum Ort). Nicht als Person: Räume, Filialen, Projekte (`Raum Kranich`, `Filiale Seebrück`), englische Begriffe (`SQL Server`), Wörter mit Bindestrich und zusammengesetzte Hauptwörter (`Kontoführung Girokonto`), Wochentage. Erkennungsregeln 11. „Grüßen“, „Grüße“, „Regards“ am Anfang eines Fundes sind nie ein Name oder eine Organisation (spaCy nahm „Grüßen“ in „Mit freundlichen Grüßen“ als `ORGANIZATION`) | Zusammengeführt werden: Groß-/Kleinschreibung des vollen Namens, `Maier`, `MAIER`, `L. Maier`, `Maier, Lukas`, Schreibung ohne Umlaut (`Mueller`), Lautvarianten des Nachnamens (`Mayer`, `Meier`, `Meyer`), Tippfehler (`Schwarzeneger`) | Siehe 5.4 (Titel). Unterschiedliche Vornamen bleiben zwei Personen. Namensteile allein werden nur groß geschrieben gedeckt, nie klein (`klein`, `wolf`, `max(`). Vornamen unter 4 Buchstaben werden nicht allein gedeckt. Ein bloßer Nachname wird nur zugeordnet, wenn genau eine Person passt. |
| `ORGANIZATION` (ab Dienst 1.9.0 nur in Tabellenspalten) | spaCy; Muster „Name + Rechtsform“ (`GmbH`, `Ges.m.b.H.`, `AG`, `KG`, `e.U.`, `GmbH & Co KG`, `Ltd.`, `Inc.` …) | Die Rechtsform zählt nicht: `ACME Ges.m.b.H.`, `ACME GmbH`, `Acme` sind eins; ähnliche Kerne (Tippfehler) werden zusammengeführt | Der Kern muss mindestens 4 Zeichen haben, damit kurze Kürzel nicht verschmelzen. spaCy zerschneidet „Ges.m.b.H.“; die Rechtsform wird wieder angefügt. |
| `LOCATION` (ab Dienst 1.9.0 aus) | spaCy (Orte, Länder), höchstens drei Wörter | wie geschrieben, ohne Rücksicht auf Groß-/Kleinschreibung und Umlaut-Schreibung | Städte und Länder werden als Fund gemeldet; einmal „Fehlalarm“ genügt für immer. |
| `STREET_ADDRESS` | Muster: Straße mit Hausnummer (`…straße`, `…gasse`, `…platz`, `…weg`, `…ring` …, auch `Mariahilfer Straße 42/3`); PLZ mit Ort (`A-1070 Wien`; `1070 Wien` nur neben einem Adresswort) | `Mariahilfer Straße 42/3`, `Mariahilfer Str. 42 / 3`, `Mariahilfer-Straße 42/3`, `Mariahilferstrasse 42/3` sind eins; ebenso `A-1070 Wien` und `1070 Wien` (siehe 5.7) | Straße und PLZ/Ort sind zwei getrennte Werte. |
| `PHONE_NUMBER` | Muster für AT/DE/CH und international, geprüft mit libphonenumber (nur gültige Nummern) | Alle Schreibweisen einer Nummer sind **ein** Wert: `+43 (0) 664 …`, `0043-664/…`, `+43 -0664 …`, `0664 …`. Gedeckt wird über die Ziffernfolge mit beliebigen Trennzeichen und Vorwahl-Schreibungen, auch über Zeilenumbrüche | Datumsangaben (`01.02.2026`) und beliebige Ziffernfolgen sind keine Nummern. Jede Schreibweise wird wieder zu sich selbst. Keine Telefonnummer sind Dezimalbrüche (`0.352941`, etwa Farbwerte) und ein Datum mit der Stunde einer Uhrzeit dahinter (`05/05/2025 12` aus Dateilisten); ab Dienst 1.5.2. Ab Dienst 1.7.2 auch nicht: ein ISO-Datum mit Stunde (`2026-12-10 16`), eine Dezimalzahl mit höchstens drei Stellen vor dem Punkt (`12.345678901`, `16.3738189`) und eine **bloße Ziffernfolge** ohne Leerzeichen, Bindestrich, Schrägstrich, Punkt oder `+` (`012345678`) – die gilt nur nach einem Wort wie „Tel.“, „Telefon“, „Mobil“, „Fax“, „Hotline“, „erreichbar“ in den 40 Zeichen davor. Anlass: 67 Fehlalarme auf dem M4, davon 39 ISO-Datum mit Stunde, 10 Dezimalzahlen, 5 bloße Belegnummern. Ab Dienst 1.7.3 beginnt oder endet keine Nummer mitten in einer Zahl (`1237525.35 9535429` in einer Tabelle, die ein Shell-Befehl ausgab: aus den Nachkommastellen und der nächsten Zahl wurde `35 9535429`), und ohne ein solches Wort davor gilt nur, was wie gewählt geschrieben ist: mit `+`, `00` oder der `0` der Vorwahl. Ein Wort mit ISIN, WKN, LEI, IBAN oder BIC (»Fonds ISIN«) gilt ab 1.7.2 nie als Organisation, Person oder Ort. **Klammern nur paarweise** (ab Dienst 1.5.7): `(0)` und die Vorwahl in Klammern (`(0662) 123456`, `(0662)123456`) gehören zur Nummer; eine Klammer davor ohne ihre schließende gehört zum Satz. Bis 1.5.6 wurde aus `Petra Steiner (0662 123456)` der Text `[[PHONE_NUMBER_1v2]])` – die öffnende Klammer steckte in einer zweiten Schreibweise, das Modell sah eine Klammer zu wenig und schrieb sie vergeblich immer wieder dazu. Die Vorwahl in Klammern wurde unter bekannten Werten (Prüfstufe „nur Bekanntes“) gar nicht gedeckt. |
| `EMAIL_ADDRESS` | Presidio | ohne Rücksicht auf Groß-/Kleinschreibung | |
| `IBAN_CODE` | Presidio, mit Prüfsumme | Leerzeichen, Bindestriche, Zeilenumbrüche zwischen den Zeichen zählen nicht | |
| `ISIN` (ab Dienst 1.7.2) | Muster aus zwei Buchstaben, neun Zeichen und Prüfziffer (ISO 6166), nur mit richtiger Prüfziffer; Spalten mit Kopf „ISIN“ oder „Wertpapierkennnummer“ | Leerzeichen zwischen den Zeichen zählen nicht | Ein Wort in Großbuchstaben mit einer Ziffer am Ende ist keine ISIN, solange die Prüfziffer nicht stimmt. Die Bezeichnung davor („Fonds ISIN“) ist keine Organisation. |
| `BIC_CODE` | Muster, **nur** neben einem Wort wie BIC, SWIFT, Bank, IBAN, Konto | wie IBAN | Ohne Kontext wäre jedes achtstellige Großbuchstabenwort ein Fund. |
| `CREDIT_CARD` | Presidio, mit Luhn-Prüfung | wie IBAN | |
| `CUSTOMER_ID` | ab Dienst 1.6.1: Kunden-, Vertrags-, Kredit-, Darlehens-, Policennummer, Mandatsreferenz, Aktenzeichen – ein Bankkürzel mit Ziffern (`KD-4711-0815`, `VTR 123456`, `DL-2026/01`) oder Buchstaben-Ziffern-Gruppen (`AB-1234-56`), **nur** neben einem Wort wie Kundennummer, Kd-Nr., Vertragsnummer, customer number | wie IBAN | Die Abnahme beta 69 schickte `KD-4711-0815` ungedeckt hinaus. Ohne passendes Wort bleibt eine Artikelnummer stehen. Anzeige „Kundennummer“. |
| `AT_SVNR` | zehn Ziffern mit gültiger Prüfziffer, **nur** neben SVNR, Sozialversicherung, e-card … | wie IBAN | |
| `AT_DE_UID` | `ATU` + 8 Ziffern; `DE` + 9 Ziffern | wie IBAN | |
| `AT_DE_COMPANY_REG` | `FN 123456a`; `HRB`/`HRA` + Nummer | wie IBAN | |
| `AT_DE_TAX_ID` | AT-Steuernummer `12 345/6789`; DE-Steuernummer `123/456/78901`; elfstellige Steuer-ID **nur** neben Steuer-ID, IdNr, Finanzamt … | wie IBAN | Siehe 5.5 (Steuercodes). |
| `PASSPORT_ID` | AT-Reisepass (Buchstabe + 7 Ziffern), DE-Ausweis; **nur** neben Reisepass, Ausweisnummer, Passport … | wie IBAN | |
| `DATE_OF_BIRTH` | Datum (`14.05.1985`, `1985-05-14`), **nur** wenn unmittelbar davor geb., geboren, Geburtsdatum, DOB, born oder `*` steht | wie geschrieben | Zeitstempel und sonstige Daten bleiben unberührt, auch wenn im selben Satz weiter vorne ein Geburtsdatum steht (Fenster: 24 Zeichen). |
| `API_KEY` | bekannte Formate (`sk-…`, `ghp_…`, `AKIA…`, `xox…`, JWT, `Bearer …`, private Schlüssel); Zuweisungen `password = …`, `api_key: …`, `token=…` | wie geschrieben | Bei Zuweisungen wird nur der Wert gedeckt. Verweise im Code (`os.environ[…]`, `settings.token`, `${VAR}`) sind kein Geheimnis. |
| `DB_URI` | Verbindungszeichenketten mit Zugangsdaten (`postgres://user:pass@host/…`, MySQL, MongoDB, Redis …) | wie geschrieben | Die ganze Adresse wird gedeckt. |
| `IP_ADDRESS` | **ab Dienst 1.5.2 aus**; einschalten in der Weboberfläche (ab 1.10.0) oder als Startwert mit `PII_VAULT_EXTRA_ENTITIES=IP_ADDRESS` (dann Presidio, nur öffentliche Adressen) | wie geschrieben | Abschnittsnummern wie `20.2.1.2` sehen genauso aus und wurden als Adressen gemeldet. |
| `URL` | abgeschaltet | | Jede Webseite und jedes Log ist voll davon. Einschaltbar in der Weboberfläche (ab 1.10.0) oder als Startwert mit `PII_VAULT_EXTRA_ENTITIES=URL`. |

Schwache Muster (BIC, Ausweis, Geburtsdatum, SVNR, Steuer-ID, PLZ/Ort) gelten nur mit einem
passenden Wort in den 70 Zeichen davor.

### 5.4 Titel und Anreden

- Anrede und Titel gehören **nicht** zum Namen und bleiben im Text stehen:
  `Sehr geehrter Herr Univ.-Prof. Dr. med. Lukas Maier` → `Sehr geehrter Herr Univ.-Prof.
  Dr. med. [[PERSON_1]]`. Das Modell behält Anrede und Grammatik, der Name ist gedeckt.
- Erkannt werden gestapelte deutsche, österreichische und englische Formen: `Herr/Frau`,
  `Mr./Mrs./Ms.`, `Dr.`, `DDr.`, `Prof.`, `Univ.-Prof.`, `Priv.-Doz.`, `Mag.` (auch `Mag. iur.`,
  `Mag. (FH)`), `Dipl.-Ing.`, `DI`, `Ing.`, sowie nachgestellte Grade (`, MSc`, `, PhD`, `, MBA`).
- Dadurch ist `Herr Mag. Lukas Maier` dieselbe Person wie `Lukas Maier`, `L. Maier` und
  `Dr. Maier`; ein gestapelter Titel verfälscht nie Vornamen oder Initial.
- Adelsprädikate und Namenszusätze (`von`, `van`, `de`, `zu` …) gehören zum Nachnamen.
- Ein Titel allein (`Herr`, `Frau`) wird nie zu einem Wert.

### 5.5 Steuercodes und Buchungskennzahlen

- **Steuernummern** werden erkannt (siehe Tabelle) und unabhängig von Leerzeichen und
  Schrägstrichen als ein Wert geführt.
- **Buchungs- und Steuercodes sind keine personenbezogenen Daten** und bleiben stehen:
  `KZ 000`, `Kennzahl 022`, `Steuercode 20`, `USt 20 %`, `MwSt 10`. Sie werden weder Fund noch
  Schreibweise eines anderen Werts.

### 5.6 Nie ein Fund

Füllwörter und Anreden, Beschriftungen technischer Felder, Platzhalter selbst, Werte unter zwei
Zeichen, Dateinamen und Hostnamen als „Person“ oder „Ort“.

### 5.7 Abkürzungen, Schreibweisen, Groß- und Kleinschreibung

**Die übliche Schreibweise wird zur Hauptschreibweise (ab Dienst 1.5.2).** Wer `stefan selden`
tippt, bekommt `[[PERSON_1]]` für genau diese Schreibweise. Taucht der Name später üblich
geschrieben auf (`Stefan Selden`, etwa in einem Suchergebnis), steht `[[PERSON_1]]` ab dann für
`Stefan Selden`, und die getippte Form behält einen eigenen Platzhalter. Anlass: Ein Modell hatte
den Hauptplatzhalter in eine PDF übernommen, und der Name stand dort klein geschrieben. Gilt für
Personen, Organisationen und Orte; eine schon übliche Schreibweise wird nie verdrängt, und eine
ungewöhnliche (`aleXander kLINsky`) nicht durch eine andere ungewöhnliche.

**Bewusst nicht gemeldet (ab Dienst 1.5.2)**, weil es in echten Chats nur Fehlalarme waren:

| Was | Beispiel | Was bleibt |
|---|---|---|
| Ein einzelnes Wort in Großbuchstaben als Organisation oder Ort | `ISMS`, `DORA`, `CISO`, `SWIFT`, `DSGVO` | Firmen mit Rechtsform (`OMV AG`) und mehrteilige Namen (`Wiener Privatbank`) |
| Zusammensetzungen mit Abkürzung vorn oder mehreren Bindestrichen als Person oder Ort; als Organisation nur beides zusammen | `IT-Security-Audits`, `E-Mail-Verteiler` | `Hans-Peter Müller`, `Baden-Württemberg`, `T-Mobile`, `Hypo-Alpe-Adria` |
| Studienrichtung hinter einem Titel als Person | `Mag. Handelswissenschaften`, `Dipl.-Ing. Informatik` | `Mag. Lukas Maier`, `Dr. Sophie Wirth` |
| Dezimalbruch oder Datum mit Stunde als Telefonnummer | `0.352941` (Farbwert), `05/05/2025 12` (Dateiliste), `2026-12-10 16`, `16.3738189`, `012345678` ohne „Tel.“ davor (ab 1.7.2), `1237525.35 9535429` und `35 9535429` ohne „Tel.“ (ab 1.7.3) | alle üblichen Schreibweisen einer Nummer |
| Uhrzeit, Datum oder Zeitspanne als Ort, Person oder Organisation (ab 1.7.4) | `22T10:30:00+01:00` (spaCy liest den Rest von `2026-06-22T10:30:00+01:00` hinter dem letzten Bindestrich als Ort), `14:00`, `14:00–15:30`, `15.12.2026`, `T16:00Z`, `14 Uhr`, `4 pm` am Rand eines Fundes. Anlass: Beta 122, beide Testrechner – im Kalender-Ergebnis von brain-mail wurde der Beginn von »Workshop Kofler« zu `[[LOCATION_2]]`, das Modell nannte die Uhrzeit »nicht auslesbar« (in 400 erfundenen Terminen 37 solche Fehlalarme). Ein Fund von spaCy verliert Uhrzeit und Datum an beiden Enden; ein Name, eine Firma oder ein Ort braucht ein Wort aus mindestens zwei Buchstaben. Erkennungsregeln 10 | der Name daneben: aus `Kofler 14:00` wird `Kofler`, aus `14:00 – 15:30 Linz` wird `Linz`; `Raum 2` bleibt, wie es ist |
| IP-Adressen | `20.2.1.2` (Abschnittsnummer) | einschaltbar, siehe Tabelle oben |
| Bekannte Orte (ab 1.7.6) | Länder, Bundesländer, große Städte und Urlaubsregionen: `Ägypten`, `Kreta`, `Wien`, `Linz`, `Bayern`, `Mallorca` – in Mails waren sie fast nur Fehlalarme | kleine Orte (`Gleisdorf`) und jede Adresse (`1070 Wien`, `Lindenweg 7`) werden weiter gedeckt |
| Code aus Ziffern, Groß- und Kleinbuchstaben als Person, Organisation oder Ort (ab 1.7.6) | `a1.aUNsb3VkH0lOQk9YHzE4MTE2Mw` (Kennung aus einer Mail) – ein Wort ab zehn Zeichen mit allen dreien | Namen haben keine Ziffern im Wort; IBAN, Kundennummern usw. erkennen eigene Muster |

Weiter möglich sind Fehlalarme bei einzelnen gewöhnlichen Wörtern, die das Sprachmodell für einen
Namen hält (`Datenabfluss`), und bei abgeschnittenen Wörtern aus PDF-Umbrüchen (`Konkretisieru`).

**Erkennen in ungewohnter Schreibweise (ab Dienst 1.5.1).** Wer im Chat alles klein tippt, nennt
trotzdem Menschen. Die Namenserkennung behält deshalb auch eine Person ohne die üblichen
Großbuchstaben: `alexander klinsky`, `aleXander kLINsky`, `ALEXANDER KLINSKY`, `ALexander KLinsky`.
Dafür werden Zeilen mit einem Wort, das weder klein noch normal groß geschrieben ist, ein zweites
Mal in Kleinschreibung gelesen. Behalten wird ein solcher Fund nur, wenn das Sprachmodell jedes
Wort als Eigennamen liest und es entweder zwei Wörter sind (Vor- und Nachname) oder eines hinter
einer Anrede (`herrn klinsky`, `frau HUBER`, `dr. stadlbauer`).

**Ab Dienst 1.5.3** auch dann, wenn das Sprachmodell die Wörter falsch einordnet: Klein
geschrieben hält es `gernot purgstaller` zwar für eine Person, aber für ein Adjektiv und ein
Substantiv statt für Eigennamen. Ein solcher Name wird behalten, wenn er aus mindestens zwei
Wörtern nur aus Buchstaben besteht, jedes davon Eigenname, Substantiv oder Adjektiv ist und
mindestens eines dem Modell unbekannt ist (meist der Nachname). Wörter davor, die nicht dazugehören
(`frag bitte hermine zauner`), werden abgeschnitten. Anlass: `mag. gernot purgstaller` ging ohne
Rückfrage und unmaskiert an das Modell.

| Grenze | Warum |
|---|---|
| Ein einzelnes Wort ohne Anrede (`klinsky`, `KLINSKY`, `sarah`) wird nicht als Person behalten. | Einzelne klein geschriebene Wörter hält das Modell zu oft für Namen (`elif`, `tuple`, `markitdown`). |
| Orte und Organisationen brauchen weiterhin einen Großbuchstaben (`wien` bleibt unerkannt). | Dort sind die Fehlalarme am häufigsten. |
| Kein Fund direkt an Programmzeichen (`elif isinstance(…)`). | Das ist Code, kein Name. |

Die zweite Lesung kostet Zeit: an sieben Dateien dieses Repositorys gemessen rund ein Drittel
mehr Erkennungszeit (7,7 s statt 5,7 s für 310 000 Zeichen), bei gleichen Funden bis auf einen
neuen Fehlalarm.

Was die Erkennung zu einem Text gefunden hat, merkt sich der Dienst. Damit ein Name, den die
alten Regeln übersehen haben, nicht übersehen bleibt, verwirft der Dienst dieses Gedächtnis beim
ersten Start mit geänderten Regeln (Tabelle `detection_rules`); jeder Text wird dann einmal neu
gelesen.

Presidio selbst kennt keine Varianten: Es findet jede Stelle für sich und hielte „Lukas Müller“,
„L. Mueller“ und „MÜLLER“ für drei verschiedene Dinge. Das Zusammenführen macht der Dienst,
mit eigenen Regeln und diesen Bibliotheken:

| Bibliothek | Wofür |
|---|---|
| **cologne-phonetics** (Kölner Phonetik) | Lautgleichheit deutscher Nachnamen: Maier / Mayer / Meier / Meyer, Schmidt / Schmitt |
| **jellyfish** (Metaphone) | Lautcode für englische Namen; wird mitgespeichert |
| **RapidFuzz** | Ähnlichkeit zweier Schreibungen (Tippfehler, OCR): Schwarzenegger / Schwarzeneger, AlpenTech / Alpentec |
| **phonenumbers** (Googles libphonenumber) | Telefonnummern prüfen und auf eine internationale Form bringen |
| eigene Regeln (`normalize.py`) | Titel, Umlaute, Rechtsformen, Straßen-Abkürzungen, Trennzeichen in Codes |

Es gibt **zwei Stellen**, an denen Varianten zusammenfinden, und sie können unterschiedlich viel:

1. **Beim Erkennen** (Stufen „voll“ und „schnell“): Ein neuer Fund wird mit den bekannten Werten
   des Chats verglichen – über den vereinheitlichten Schlüssel, über Lautgleichheit und über
   Ähnlichkeit. Passt er, wird er eine weitere Schreibweise desselben Werts.
2. **Beim Decken ohne Erkennung** (Stufe „nur Bekanntes“, also Systemprompt, Modellantworten,
   Werkzeugargumente, öffentliche Quellen): Hier wird nichts verglichen, sondern nur gesucht.
   Gefunden wird, was als Schreibweise schon vorkam oder was der Dienst beim Aufnehmen des
   Werts **vorab als Variante gebildet** hat. Ähnlichkeit und Lautgleichheit gibt es hier nur
   für die vorab gebildeten Formen.

#### Namen

Beispiel: aufgenommen wurde `Herr Mag. Lukas Müller`. Der Wert ist `Lukas Müller` (Titel und
Anrede gehören nicht dazu).

| Im Text steht | Gedeckt | Warum |
|---|---|---|
| `Lukas Müller`, `lukas müller`, `LUKAS MÜLLER` | ja | Der volle Name gilt in jeder Groß-/Kleinschreibung. |
| `Lukas Mueller` | ja | Umlaute werden auch ausgeschrieben gesucht (ä→ae, ö→oe, ü→ue, ß→ss). |
| `Müller`, `MÜLLER`, `Mueller` | ja | Nachname allein: wie geschrieben und in Großbuchstaben. |
| `müller` | **nein** | Ein kleingeschriebener Namensteil könnte ein gewöhnliches Wort sein (`klein`, `wolf`, `koch`). |
| `Lukas` | ja | Vorname allein, wenn er mindestens 4 Buchstaben hat – wie geschrieben und in Großbuchstaben. |
| `lukas` | **nein** | wie oben |
| `L. Müller`, `L.Müller` | ja | Initial + Nachname wird vorab gebildet. |
| `Müller, Lukas`, `Müller Lukas` | ja | Umgekehrte Reihenfolge wird vorab gebildet, in jeder Groß-/Kleinschreibung. |
| `Dr. Müller`, `Herr Müller` | ja, der Name | Der Titel bleibt stehen. |
| `Lukas\nMüller`, `Lukas   Müller` | ja | Zeilenumbrüche und mehrere Leerzeichen zwischen den Wörtern zählen nicht. |
| `Lukas J. Müller` | ja, in zwei Teilen | Vor- und Nachname werden einzeln gedeckt, `J.` bleibt stehen. Wird die Form **erkannt**, gehört sie als Ganzes zur selben Person. |
| `Mayer` bei einem Wert `Lukas Maier` | ja | Die Lautvarianten ai / ay / ei / ey des Nachnamens werden vorab gebildet, auch mit Initial (`L. Mayer`). |
| `Müllers Auto` | **nein** | Gebeugte Formen (Genitiv-s) werden nicht gebildet. |
| `Müller-Huber` | nur `Müller` | Ein Doppelname ist ein anderer Name; der bekannte Teil wird trotzdem gedeckt. |

Was **beim Erkennen** zusätzlich zur selben Person wird:

| Neuer Fund | Dieselbe Person? | Regel |
|---|---|---|
| `L. Mueller`, `Lukas J. Müller`, `Dr. Müller` | ja | gleicher Schlüssel bzw. gleicher Nachname, Vorname passt |
| `Lukas Muller`, `Lukas Müler` | ja | Nachname zu mindestens 85 % gleich (RapidFuzz) |
| `Lukas Mayer` bei `Lukas Maier` | ja | gleicher Lautcode (Kölner Phonetik) **und** nach Angleichen üblicher Schreibgewohnheiten (ey/ay/ei→ai, y→i, ph→f, th→t, dt→t, ck→k, tz→z, Doppelbuchstaben) zu mindestens 80 % gleich |
| `Lukas Mahler` bei `Lukas Müller` | **nein** | Gleicher Lautcode allein genügt nicht; die Schreibungen liegen zu weit auseinander. |
| `Anna Müller` | **nein** | Anderes Initial, also eine andere Person – auch bei gleichem Nachnamen. |
| `Luk Müller`, `Alex Klinsky` bei `Alexander Klinsky` | **nein** | Kurz- und Rufnamen werden nicht aufgelöst; die Vornamen müssen zu mindestens 80 % gleich sein. |
| `Müller` allein | ja, wenn eindeutig | Ein bloßer Nachname wird nur zugeordnet, wenn genau eine Person im Chat passt. |

Jede Schreibweise behält ihren eigenen Platzhalter und wird wieder zu genau dieser Schreibweise:
aus `[[PERSON_1v8]]` wird wieder `L. Müller`, nicht `Lukas Müller`.

#### Adressen

Beispiel: aufgenommen wurde `Mariahilfer Straße 42/3`.

| Im Text steht | Gedeckt | Warum |
|---|---|---|
| `Mariahilfer Str. 42/3`, `Mariahilferstr. 42/3` | ja | `Str.` wird als `Straße` gelesen. |
| `Mariahilferstraße 42/3`, `Mariahilfer Strasse 42/3` | ja | Zusammen- oder Getrenntschreibung und ß/ss zählen nicht. |
| `mariahilfer strasse 42/3`, `MARIAHILFER STRASSE 42/3` | ja | Groß-/Kleinschreibung zählt bei Adressen nicht. |
| `Mariahilfer-Straße 42/3` | ja | Leerzeichen oder Bindestrich vor „Straße“ zählen nicht. |
| `Mariahilfer Straße 42 / 3`, `Mariahilfer\nStraße 42/3` | ja | Leerzeichen in der Hausnummer und Zeilenumbrüche zählen nicht. |
| `Mariahilfer Straße 42`, `Mariahilfer Straße 42/3-5`, `Mariahilfer Straße 42/31` | ja | Die Adresse gilt **bis zum Haus**: Tür, Stiege und Stock sind Schreibweisen derselben Adresse. |
| `Mariahilfer Str. 42, Stg. 2, Top 3`, `Mariahilfer Straße 42 Tür 7`, `Hauptplatz 1/Top 4` | ja | Zusätze mit `Stg.`, `Stiege`, `Top`, `Tür`, `Stock`, `OG` gehören zur Hausnummer und werden mitgedeckt. |
| `Mhf. Str. 42`, `Mariah. Straße 42`, `Mariahilf.-Str. 42` | ja | Ein abgekürzter Straßenname gilt, wenn er mit demselben Buchstaben beginnt, mindestens zwei Buchstaben hat und seine Buchstaben in dieser Reihenfolge im Namen vorkommen. |
| `Mozart. Str. 42`, `M. Str. 42` | **nein** | Die Abkürzung passt nicht zum Namen bzw. ist zu kurz. |
| `Mariahilfer Straße 44`, `Mariahilfer Straße 142/3`, `Mariahilfer Straße` | **nein** | Eine andere oder fehlende Hausnummer ist eine andere Adresse. |
| `A-1070 Wien`, `a-1070 wien`, `A 1070 Wien`, `1070 Wien` | ja | PLZ mit Ort ist ein eigener Wert; die Länderkennung davor (`A-`, `D-`, `CH-`) und die Groß-/Kleinschreibung zählen nicht. |
| `Stiftg. 5` bei einem Wert `Stiftgasse 5`, `Hauptpl. 1` bei `Hauptplatz 1` | ja | `g.` und `pl.` vor der Hausnummer werden als Gasse und Platz gelesen. |

Jede dieser Schreibungen ist beim Erkennen dieselbe Adresse und wird beim bloßen Decken gefunden;
jede bekommt ihren eigenen Platzhalter und wird wieder zu genau ihrer Schreibung
(`[[STREET_ADDRESS_1v4]]` wird wieder zu `Mariahilfer Str. 42, Stg. 2, Top 3`).

Abgekürzte Straßennamen werden nur aufgelöst, wenn die ausgeschriebene Adresse im Chat schon
bekannt ist; für sich allein wird `Mhf. Str. 42` nicht als Adresse erkannt. Namensteile unter
fünf Buchstaben werden nicht abgekürzt gesucht.

#### Firmen, Orte und der Rest

| Art | Gleich sind | Nicht gleich sind |
|---|---|---|
| Firma | Rechtsform und ihre Schreibung (`Ges.m.b.H.`, `GmbH`, `AG`), Groß-/Kleinschreibung des Namens (`ALPENTECH`, `alpentech`), Umlaut-Schreibung; beim Erkennen auch Tippfehler (Kern zu mindestens 90 % gleich) | Getrenntschreibung (`Alpen Tech`), Kürzel und Langform (`ÖBB` / `Österreichische Bundesbahnen`), Kerne unter 4 Zeichen |
| Ort | Groß-/Kleinschreibung, Umlaut-Schreibung (`St. Poelten`) | Abkürzung und Langform (`St.` / `Sankt`), Ableitungen (`Wiener`), `St.Pölten` ohne Leerzeichen |
| Telefon | jede Schreibung derselben Nummer: Ländervorwahl `+43` / `0043` / keine, `(0)`, Vorwahl in Klammern (ab Dienst 1.5.7), Leerzeichen, Bindestriche, Schrägstriche, Punkte, Zeilenumbrüche | eine Klammer ohne Gegenstück vor der Nummer: gehört zum Satz, nicht zum Wert (ab Dienst 1.5.7) |
| E-Mail | Groß-/Kleinschreibung | – |
| IBAN, BIC, Kartennummer, UID, Firmenbuch-, Steuer-, SV-, Ausweisnummer | Groß-/Kleinschreibung; Leerzeichen, Bindestrich, Schrägstrich oder Punkt zwischen den Zeichen | zwei Trennzeichen hintereinander an Stellen, an denen die aufgenommene Schreibung keines hatte |

#### Wortgrenzen

Gedeckt wird nur an Wortgrenzen: `Maier` nicht in `Maierhof`, `max` nicht in `max_value`, eine
Telefonnummer nicht mitten in einer längeren Ziffernfolge.

## 6. Decken und Zurückübersetzen im Detail

**Decken** geschieht nicht über Fundstellen, sondern über die **Werte**: Was einmal als Wert
eines Chats bekannt ist, wird überall ersetzt, wo es vorkommt.

- Mehrwortige Werte passen auch über Zeilenumbrüche, mehrfache Leerzeichen, weiche Trennstriche
  und in JSON-Text über `\n`, `\t` hinweg (`Markus\n  Weber` in einem XML-Dokument).
- **Silbentrennung am Zeilenende** (ab Dienst 1.1.2): Gesucht wird in einer Fassung des Texts,
  in der getrennte Wörter zusammengezogen sind, nach derselben Regel wie bei der Erkennung –
  Buchstabe, Trennstrich, Zeilenende, Kleinbuchstabe. `Hildegard Stadl-⏎bauer` wird damit als
  Ganzes zu einem Platzhalter, auch wenn `read` vor die nächste Zeile eine Zeilennummer setzt
  (`Stadl-⏎4: bauer`) und auch bei `-\n` in JSON-Text. Vorher fand die Erkennung den ganzen
  Namen, gedeckt wurde aber nur der Vorname; der Nachname ging im Klartext ans Modell. Der Text
  selbst behält seine Umbrüche überall, wo nichts ersetzt wird (`Haus-⏎verwaltung` bleibt). Eine
  Schreibweise mit Umbruch wird nicht gelernt; zurückübersetzt wird zum zusammengeschriebenen
  Wert. Ein Trennstrich vor einem Großbuchstaben gilt nicht als Silbentrennung. Auch ob ein
  schon gedeckter Text neu gedeckt werden muss (Abschnitt 11, Deckung), wird an dieser Fassung
  geprüft.
- Wortgrenzen werden beachtet: `Maier` wird nicht in `Maierhof` gedeckt.
- Längere Werte gehen vor: `Lukas Maier` wird als Ganzes gedeckt, nicht nur `Maier`.
- Vorhandene Platzhalter werden nie erneut gedeckt.
- Eine neue Schreibweise, die beim Decken auftaucht (anders umbrochen, andere Trennzeichen),
  bekommt ihren eigenen Platzhalter derselben Nummer.
- Wird ein Wert erst in einer späteren Runde bekannt, ist er ab dann auch in den früheren
  Nachrichten des Chats gedeckt.
- Die Zellen personenbezogener Tabellenspalten werden **direkt an ihrer Stelle** ersetzt, nicht
  gesucht (Abschnitt 14); danach läuft über den ganzen Text die Suche nach den bekannten Werten.

**Zurückübersetzen** hat drei Stellen:

| Stelle | Wie |
|---|---|
| Antwortstrom des Modells | Im Plugin, mit der Platzhalterliste des Chats (einmal je Antwort vom Dienst geholt). Chat-Completions-Ströme werden Stück für Stück verfolgt: ein vom Strom zerschnittener Platzhalter (`[[PER` + `SON_1]]`) wird zurückgehalten, bis er vollständig ist. Gilt für Text, Reasoning und Werkzeugargumente. |
| Werkzeugargumente im Strom | Sie sind JSON-Text; der eingesetzte Wert wird deshalb JSON-gerecht maskiert (Anführungszeichen, Backslash, Zeilenumbruch), damit die Argumente gültig bleiben. Bei `grep`, `glob`, `shell` und `execute` zusätzlich passend zu seiner Stelle (Abschnitt 6.1). |
| Vor der Werkzeugausführung | Sicherheitsnetz: Platzhalter, die noch in den Argumenten stehen, werden mit ihren Werten vom Dienst (`POST …/tokens`, nur diese Platzhalter) zurückübersetzt, nach denselben Regeln wie im Strom; schon eingesetzte Werte bleiben, wie sie sind. Die gespeicherten Argumente werden nicht verändert, nur die ausgeführten. |

Andere Stromformate als Chat-Completions werden je Ereignis zurückübersetzt; ein über zwei
Ereignisse zerschnittener Platzhalter bleibt dort ein Platzhalter (es geht nichts verloren,
er wird nur nicht ersetzt).

Wird ein Wert später zum Fehlalarm erklärt, wird er nicht mehr gedeckt – die Platzhalter, die
das Modell bereits kennt, lassen sich aber weiterhin zurückübersetzen.

### 6.1 Ein Wert an seiner Stelle (ab Plugin 0.19.1)

Bis Plugin 0.19.0 wurde ein Platzhalter in Werkzeugargumenten ohne Rücksicht auf die Stelle
eingesetzt. Werte mit Sonderzeichen machten den Aufruf dann kaputt: `(0662) 123-456` als
Suchmuster von `grep` ist ein regulärer Ausdruck mit Gruppe und findet die Zeile nicht,
`O'Brien` in `echo '[[PERSON_1]]'` beendet das Anführungszeichen, `Anna Berger` ohne
Anführungszeichen wird zu zwei Argumenten. Seither gilt ein eingesetzter Wert an seiner Stelle
**wörtlich**:

| Werkzeug, Feld | Wie der Wert eingesetzt wird |
|---|---|
| `grep.pattern` | Sonderzeichen regulärer Ausdrücke (ripgrep) mit `\`: `\(0662\) 123\-456`. Mit `literal: true` unverändert. |
| `grep.include`, `glob.pattern` | Glob-Zeichen `* ? [ ] { } , !` mit `\`; unter Windows als Zeichenklasse (`[*]`), weil `\` dort Pfadtrenner ist |
| `shell.command` (auch `bash`) | nach der Stelle im Befehl (POSIX: bash, zsh, sh; unter Windows Git Bash, siehe unten): in `'…'` wird `'` zu `'\''`; in `"…"` bekommen `\ " $` und Backtick einen `\`; ohne Anführungszeichen jedes Zeichen außer `A–Z a–z 0–9 _ @ % + = : , . / -` (`Anna\ Berger`); in `$'…'` `\` und `'`; in Here-Documents mit `<<EOF` `\ $` und Backtick, mit `<<'EOF'` unverändert; in Kommentaren unverändert, ein Zeilenumbruch wird dort zum Leerzeichen. `$( … )` und Backticks werden verfolgt. |
| `execute.code` (JavaScript) | in `'…'` und `"…"` wie in einem JavaScript-String (`\'`, `\"`, `\\`, `\n`); in `` `…` `` zusätzlich `$` und Backtick, damit kein `${` entsteht; in `/…/` wie in einem regulären Ausdruck; außerhalb von Strings unverändert |
| alle anderen Werkzeuge und Felder (`write`, `edit`, `read`, Pfade …) | unverändert, wie bisher |

- **Im Strom** werden die Argumente eines Aufrufs dieser vier Werkzeuge gesammelt, bis er
  vollständig ist (`finish_reason` oder `[DONE]`), dann als JSON gelesen, Feld für Feld
  zurückübersetzt und als ein Stück weitergegeben. Den Werkzeugnamen nennt das erste Stück des
  Aufrufs. Alle anderen Werkzeuge laufen wie bisher Stück für Stück durch, damit `write` und
  `edit` live sichtbar bleiben. Lassen sich die Argumente nicht als JSON lesen, wird wie bisher
  eingesetzt. Dieselben Regeln gelten für eine Antwort in einem Stück und vor der Ausführung.
- **Zurück zum Modell:** opencode schickt frühere Aufrufe in der nächsten Anfrage wieder mit,
  jetzt mit dem eingesetzten Wert in seiner Schreibweise (`Anna\ Berger`), die der Dienst nicht
  als bekannten Wert erkennen würde. Das Plugin schickt deshalb von diesen Feldern eine Fassung
  ohne die Maskierung zum Decken (`Anna Berger`), holt für die gefundenen Platzhalter die Werte
  (`POST …/tokens`) und setzt jeden Platzhalter an die Stelle der maskierten Schreibweise. Das
  Modell sieht seinen Aufruf so, wie es ihn geschrieben hat (`echo [[PERSON_1]]`). Passt das
  nicht zusammen, geht die gedeckte Fassung ohne Maskierung an das Modell – nie der Wert.
- **Suchen in Shell-Befehlen:** Ob ein Wert in `grep`, `sed` oder `rg` innerhalb eines Befehls
  als Muster steht, lässt sich nicht sicher erkennen. Der Hinweis an das Modell sagt deshalb:
  wer nach einem Wert sucht, nimmt feste Suche (`grep -F`, `rg -F`) oder das Werkzeug `grep`.
- **Windows:** brain-setup lässt opencode Shell-Befehle dort in Git Bash ausführen (`SHELL`,
  `OPENCODE_GIT_BASH_PATH`). Nennt `SHELL` eine POSIX-Shell (`bash`, `sh`, `zsh`) oder, ohne
  `SHELL`, `OPENCODE_GIT_BASH_PATH` eine `bash`, wird ein Wert in `shell.command` genau wie unter
  macOS eingesetzt und auf dem Rückweg genauso erkannt. Nur unter PowerShell oder cmd (eine
  andere `SHELL`, oder keine der beiden Variablen) bleibt er unverändert wie bisher. Globs
  behalten unter Windows in jedem Fall die Zeichenklassen (`[*]`).
  Eine Eigenheit von Git Bash unter Windows: Der Befehl kommt über die Windows-Befehlszeile an,
  und dabei wird aus einer Folge von n Rückwärtsschrägstrichen die Hälfte, aufgerundet (gemessen
  mit opencode 2.4.4: aus `a\\b` wird `a\b`, aus `'\\server\x'` wird `'\server\x'`; ein
  einzelner bleibt). Ausgenommen ist eine Folge vor einem `"`. Das Plugin schreibt deshalb im
  eingesetzten Wert jede Folge von m Rückwärtsschrägstrichen als 2m−1, damit bash den Wert wie
  unter macOS sieht, und nimmt auf dem Rückweg beides zurück. Was das Modell selbst schreibt,
  bleibt, wie es ist; der Hinweis an das Modell sagt deshalb: Pfade mit `/`.

Offen:

- **Verschachtelte Sprachen:** ein Wert in `python -c '…'` ist für die Shell richtig maskiert,
  nicht für Python darin; dasselbe gilt für `tools.shell(…)` in einem `execute`-Skript und für
  `\`, `$` und Backtick in Backticks. Eine Zeile eines Werts, die genau dem Endwort eines
  Here-Documents gleicht, beendet es.
- **JavaScript:** ob `/` eine Division oder einen regulären Ausdruck beginnt, wird aus dem
  Zeichen davor geschätzt.
- Das Protokoll des Dienstes bekommt das Ereignis `deanonymize` (erfundene Platzhalter) nicht
  mehr vom Plugin, seit dieses vor einem Werkzeug `…/tokens` fragt.

### 6.2 Namen von Dateien und Ordnern bleiben lesbar (ab Dienst 1.6.0)

**Warum:** Im Arbeitsordner liegt ein Ordner `Kunden Müller`. Die Bitte „Zähle die Zeilen der
.txt-Dateien im Ordner 'Kunden Müller'“ kam bis Dienst 1.5.7 als `Kunden [[PERSON_1]]` beim
Modell an. Das Modell fand den Ordner nicht und löste eine andere Aufgabe. Seit 1.6.0 gilt:
**Namen von Dateien und Ordnern, die es gibt, werden nicht als Person, Firma oder Ort gedeckt.**

**Wie:**

- Das Plugin liest die Namen im Ordner des Chats: höchstens vier Ebenen tief und höchstens
  5000 Einträge. Ordner, die mit einem Punkt beginnen (`.git`, `.opencode`), `node_modules` und
  `__pycache__` liest es nicht. Im Benutzerordner selbst und im Wurzelverzeichnis eines
  Laufwerks liest es nichts; macOS würde sonst nach dem Zugriff auf Dokumente, Schreibtisch und
  Ähnliches fragen. Dazu kommen die Dateien, die die Werkzeugaufrufe des Chats nennen, wenn es
  sie gibt. Jeder Teil eines Pfads zählt, mit und ohne Endung (`Brief an Huber.docx` und
  `Brief an Huber`).
- Die Namen werden neu gelesen, wenn ein Werkzeug Dateien ändern kann (alles außer Lesen und
  Suchen), sonst spätestens nach 30 Sekunden. Ein Name, der in einem Chat einmal lesbar war,
  bleibt es in diesem Chat. So sehen frühere Nachrichten bei jeder Anfrage gleich aus (der
  Zwischenspeicher des Anbieters hält), auch wenn der Ordner später umbenannt wird.
- Das Plugin schickt nur die Namen mit, die in den Texten der Anfrage vorkommen können, höchstens
  2000 (`keep` im Aufruf `POST /v1/anonymize`).
- Der Dienst sucht jeden Namen genau so, wie er geschrieben ist: gleiche Groß- und
  Kleinschreibung, nicht als Teil eines längeren Worts. Er nimmt nur Namen mit mindestens drei
  Zeichen und mindestens einem Buchstaben.
- Ein Name nur aus Buchstaben (ein Ordner `Müller`) zählt nur in einem Pfad (`Müller/notiz.txt`)
  oder in Anführungszeichen (`"Müller"`). Sonst bliebe auch „Herr Müller“ in einem Satz lesbar.
- Eine Person, Firma oder ein Ort, die die Namenserkennung **nur** in solchen Namen findet,
  wird kein Wert des Chats. Ein Wort mehr zählt noch dazu: die Erkennung nimmt oft das Wort
  davor mit („Ordner 'Kunden Müller'“ als Firma). Bekannte Personen, Firmen und Orte werden in
  solchen Namen nicht ersetzt.
- Alle anderen Arten bleiben, wie sie sind: eine IBAN, Telefonnummer oder E-Mail-Adresse in
  einem Dateinamen wird gedeckt.
- Derselbe Name an einer anderen Stelle wird gedeckt wie bisher: In „Im Ordner Kunden Müller
  liegt der Brief an Herrn Müller“ sieht das Modell `Kunden Müller` und `Herrn [[PERSON_1]]`.
- Ein älterer Dienst kennt `keep` nicht und deckt wie bisher; ein Plugin ohne `keep` bekommt
  vom neuen Dienst dasselbe wie bisher. `keepNames: false` in den Plugin-Optionen schaltet es ab.

**Grenze:** Steht der Name eines Kunden im Namen einer Datei oder eines Ordners, geht er im
Klartext an das Cloud-Modell. Was **in** den Dateien steht, wird weiter gedeckt.

## 7. Entscheidungen und Prüfdialog

### 7.1 Entscheidungen

Eine Entscheidung gehört dem **Nutzer**, der sie trifft (ab Dienst 1.3.0; wer ein Nutzer ist,
steht in Abschnitt 9.1):

| Entscheidung | Wirkung | Gilt |
|---|---|---|
| **Maskieren, in allen Chats** (`confirmed`) | wird gedeckt, ab jetzt ohne Nachfrage | in allen Chats **dieses Nutzers** |
| **Maskieren, nur dieser Chat** (`once`) | wird gedeckt; der nächste Chat fragt wieder | in diesem Chat |
| **Fehlalarm, in allen Chats** (`false_positive`) | wird nie mehr gedeckt | in allen Chats **dieses Nutzers**; zählt als Stimme (Abschnitt 7.1.1) |
| **Fehlalarm, nur dieser Chat** (`once_false_positive`, ab Dienst 1.8.0) | bleibt in diesem Chat lesbar; der nächste Chat fragt wieder | in diesem Chat; **keine Stimme**, keine Regel für Team oder alle |
| **Zurücksetzen** | eigene Entscheidung gelöscht; es gilt wieder, was von Team oder allen kommt, sonst wird gefragt | – |

Im Prüfdialog wählt man je Wert nur **maskieren** oder **Fehlalarm**; ob das für diesen Chat
oder für alle Chats gilt, sagt der Knopf, mit dem man abschließt (Abschnitt 7.2). Gespeichert
werden beide „nur dieser Chat“ als Entscheidung **des Chats** (engste Stufe): `once` als
`confirmed`, `once_false_positive` als `false_positive` mit dem Chat als Geltungsbereich. Eine
spätere Entscheidung für alle Chats ersetzt sie; wird der Chat gelöscht, sind sie weg.

Für einen Wert kann es Entscheidungen auf vier Stufen geben. **Die engste gewinnt:**

| Stufe | Woher sie kommt |
|---|---|
| 1. Chat | „nur dieser Chat“ (maskieren oder Fehlalarm) |
| 2. Nutzer | „in allen Chats“ |
| 3. Team | aus Stimmen abgeleitet (Abschnitt 7.1.1) |
| 4. alle | Bestand von vor 1.3.0, aus Stimmen abgeleitet, oder von der Verwaltung gesetzt |

Ein Nutzer kann also eine Regel seines Teams oder eine für alle **für sich** überstimmen. Wer
mit dem Verwaltungsschlüssel entscheidet (Weboberfläche, `vault_ctl.py`), entscheidet für alle.
Die allgemeinen Entscheidungen von vor 1.3.0 bleiben als „alle“ mit der Herkunft „Bestand“.

`/pii` und der Prüfdialog zeigen bei jedem Wert, **warum** er so behandelt wird: „deine
Entscheidung“, „Team Buchhaltung“, „alle (aus Stimmen abgeleitet)“, „alle (Bestand)“,
„Spaltenregel“.

Eine Entscheidung gilt für **alle Schreibweisen** eines Werts: Sie hängt an einem
vereinheitlichten Schlüssel (Person ohne Titel und Umlaute, Firma ohne Rechtsform, Telefon als
internationale Nummer, Codes ohne Trennzeichen, Adresse mit ausgeschriebener „Straße“).

#### 7.1.1 Vom Nutzer zum Team zu allen

Jeder „Fehlalarm, in allen Chats“ ist eine **Stimme**; ein Fehlalarm nur für diesen Chat nicht. Der Dienst leitet daraus Regeln ab:

| Regel | Auslöser | Wirkung |
|---|---|---|
| Team | 2 Nutzer **desselben Teams** werten denselben Wert als Fehlalarm, und kein Mitglied dieses Teams will ihn maskiert | Fehlalarm für das Team |
| alle | 2 Nutzer, die **kein Team gemeinsam** haben, tun es, und niemand will ihn maskiert | Fehlalarm für alle |

- **Nur Fehlalarme steigen auf.** „Maskieren, in allen Chats“ gilt nur für den Nutzer, ist
  aber eine **Gegenstimme**: im eigenen Team verhindert sie die Team-Regel, überall die Regel für alle.
- **Rücknahme:** Nimmt ein Nutzer seine Stimme zurück oder ändert sie, wird neu gerechnet; eine
  Regel unter der Schwelle entfällt sofort. Die Entscheidungen der Einzelnen bleiben für sie bestehen.
- **Unabhängig** heißt: verschiedene Nutzer ohne gemeinsames Team. Ein Nutzer ohne Team hat mit
  niemandem eines gemeinsam. Ein Nutzer in mehreren Teams zählt in jedem.
- **Steigen nie auf:** Zugangsschlüssel (`API_KEY`), Datenbankzugänge (`DB_URI`, bis Dienst 1.5.3
  wegen eines falschen Namens nicht geschützt), IBAN, BIC,
  Kartennummern, Ausweis-, Sozialversicherungs- und Steuernummern (`PII_VAULT_NO_RISE`), und
  alles, was über eine **Spalte** entschieden wurde (Abschnitt 14.4).
- **Teams** kennt der Dienst so, wie der Router sie beim letzten Aufruf des Nutzers genannt hat.
  Wechselt jemand das Team, wird beim nächsten Aufruf neu gerechnet, und seine Chats folgen den
  Regeln des neuen Teams.
- **Sichtbarkeit:** Ein Nutzer sieht die abgeleitete Regel (mit dem Namen des Teams), nicht, wer
  gestimmt hat. Die Verwaltung sieht im Protokoll die Nummern der Nutzer, nie den Wert.
- **Von Hand:** Nur die Verwaltung hebt eine abgeleitete Regel auf (Weboberfläche,
  „Entscheidungen“ → „Aufheben“). Sie bleibt dann aufgehoben, auch wenn weitere Stimmen kommen,
  bis die Aufhebung dort wieder gelöscht wird („Wieder zulassen“).
- Schwellen: `PII_VAULT_RISE_TEAM` und `PII_VAULT_RISE_ALL` (Vorgabe je 2; 0 schaltet die Stufe ab).

#### 7.1.2 Ganze Spalten

Für eine **ganze Tabellenspalte** (Abschnitt 14) gibt es im Prüfdialog dieselben zwei
Bewertungen und dieselben zwei Knöpfe wie für einen Wert. Gemerkt wird **eine Regel für die
Spalte**, keine Entscheidung je Wert:

| Bewertung · Knopf | Wirkung | Gilt |
|---|---|---|
| **maskieren · In allen Chats** | die Spalte wird gedeckt, auch mit neuen Zeilen, ohne Nachfrage | in allen Chats dieses Nutzers |
| **maskieren · Nur dieser Chat** | die Spalte wird in diesem Chat gedeckt | in diesem Chat |
| **Fehlalarm** (beide Knöpfe) | kein Wert der Spalte wird in diesem Chat gedeckt | **immer nur in diesem Chat** |

- **Ein Fehlalarm für eine Spalte bleibt im Chat**, auch mit „In allen Chats“: Eine Spalte voller
  Namen soll nicht für alle Chats lesbar werden, nur weil sie einmal harmlos war. Der Dialog sagt
  es beim Zeigen auf „Fehlalarm“ einer Spalte. Der Dienst behandelt `once_false_positive` für
  eine Spalte genau wie `false_positive`.

- **Wiedererkannt** wird eine Spalte an ihrer Art, ihrer Überschrift und den **Überschriften der
  ganzen Tabelle** (ohne Reihenfolge, Groß-/Kleinschreibung und Leerraum) – nicht am Dateipfad,
  der je Rechner anders ist. Dieselbe Tabelle mit neuen Zeilen fällt unter die Regel; eine
  Tabelle mit anderen Spalten ist eine andere Tabelle, nach ihr wird gefragt.
- **Der einzelne Wert hat das letzte Wort:** Eine Entscheidung für einen Wert (jede Stufe) geht
  der Spaltenregel vor.
- **Keine Stimmen:** Werte aus Spalten stimmen nicht ab, und eine Spaltenregel steigt nie von
  selbst auf. Für alle setzt sie nur die Verwaltung (Weboberfläche, „Spaltenregeln“ → „Für alle“).
- In `/pii` unter „Meine gemerkten Entscheidungen“ stehen die Spaltenregeln als eigene, kurze
  Liste und lassen sich dort löschen. Werte, die schon in Chats stehen, bleiben dabei, wie sie sind.
- **Bestand:** Entscheidungen, die vor 1.3.0 je Wert aus Spalten geschrieben wurden, bleiben als
  Einzelentscheidungen bestehen.

### 7.2 Ablauf der Prüfung

```
Plugin (Server)            Dienst                        Oberfläche (Terminal/App)
  │ POST /v1/anonymize ──►  neue Funde → Prüfung r1
  │ ◄── review {id: r1}
  │ Ereignis „review“ über opencode ───────────────────►  POST /v1/review/r1/attend
  │ POST /v1/review/r1/wait ─► wartet                      (einmal; liefert die Funde)
  │        …                                               Dialog offen
  │                          ◄──────────────────────────  POST /v1/review/r1/resolve
  │ ◄── „resolved“
  │ POST /v1/anonymize (ohne Rückfrage) ─► gedeckte Texte
  ▼ Anfrage geht ans Modell
```

- **Warten kostet nichts:** Der gehaltene Aufruf, mit dem der Server-Teil auf die Entscheidung
  wartet, belegt im Dienst keinen Thread. Hundert Nutzer vor ihrem Prüfdialog halten niemanden auf.
- **Kein Polling:** Der Server-Teil meldet die Prüfung als Ereignis über opencodes eigenen
  Ereignisstrom (`rpc.opencode4brain.review`). Die Oberfläche übernimmt sie mit **einem**
  Aufruf; danach wartet die Anfrage auf die Entscheidung. Der Server-Teil wartet mit einem
  lang gehaltenen Aufruf (je 25 Sekunden, wiederholt).
- **Wartezeit im interaktiven Chat:** Es gibt keine feste. Ohne neue Funde läuft die Anfrage
  sofort durch (nur der Aufruf beim Dienst, bei unverändertem Verlauf einige Millisekunden). Mit
  neuen Funden übernimmt die Oberfläche die Prüfung binnen Millisekunden; danach wartet die
  Anfrage allein auf deine Entscheidung. Die Wartezeit auf eine Oberfläche (2 Sekunden, danach
  eine halbe) läuft nur ab, wenn keine übernimmt:
  - bei Läufen ohne Oberfläche (`opencode run`),
  - wenn die Oberfläche gerade einen anderen Chat zeigt als den, in dem die Anfrage läuft,
  - wenn der Dialog mit `autoReview: false` abgeschaltet ist.
- **Unbeaufsichtigt gekennzeichnet** (ab Plugin 0.14.1): Eine Sitzung mit `metadata.unattended`
  – ein spezialisierter Agent, gestartet aus der brain-setup-App oder einer opencode-Automation –
  fragt gar nicht erst: Neue Funde werden sofort gedeckt, ohne Ereignis und ohne Wartezeit. Derselbe
  Agent als Befehl im normalen Chat fragt wie gewohnt.
  Ab 0.14.2 wird dort außerdem enger gesucht (Anlass: ein KYC-Auftrag am 02.12.2026, in dem eine
  Befehlsausgabe mit dem Impressum einer Webseite Adresse, Firmenbuchnummer und eine Seitenangabe
  als neue Funde lieferte): Nur die Werte des Formulars (`metadata.piiInput`) werden voll
  durchsucht, der feste Text des Auftrags nur auf sie. Hat das Formular kein Dateifeld
  (`metadata.piiTools: "known"`), werden auch Befehle, Code Mode und MCP-Werkzeuge nur auf
  Bekanntes geprüft. Gelesene Dateien (`read`) bleiben voll geprüft; mit Dateifeld bleibt alles wie
  in einem normalen Chat, damit eine Kundendatei, die der Agent per Befehl ausliest, gedeckt wird.
- **Niemand da:** Übernimmt innerhalb von 2 Sekunden keine Oberfläche die Prüfung (etwa bei
  `opencode run`), werden die Werte ohne Entscheidung gedeckt. Sie gelten als „offen“ und
  werden bei der nächsten Anfrage des Chats wieder zur Entscheidung vorgelegt.
- **Mit oder ohne Mensch – woran der Dienst das erkennt:** Das Plugin weiß es nicht; es schickt
  jede Hauptanfrage als „darf nachfragen“. Der Dienst unterscheidet danach, ob eine Oberfläche
  die Prüfung übernimmt. Hat bei einem Chat zuletzt niemand übernommen, wartet der Dienst bei
  dessen folgenden Anfragen nur noch eine halbe Sekunde statt 2 – sonst kostete jeder Schritt
  eines Laufs ohne Oberfläche die volle Wartezeit. Die Prüfung wird trotzdem jedes Mal gemeldet:
  Eine Oberfläche, die inzwischen da ist, übernimmt binnen Millisekunden, und ab dann gilt der
  Chat wieder als beaufsichtigt (volle Wartezeit, Anfrage wartet auf die Entscheidung).
- **Woran man es später sieht:** Jeder Wert trägt seine Herkunft – bestätigt, nur dieser Chat
  oder ohne Entscheidung gedeckt. `/pii` zeigt die letzten als „offen“ (in einem Chat mit
  „Automatisch schützen“ als „automatisch geschützt“, Abschnitt 7.2.1); für sie ist nichts
  gemerkt. Im Protokoll steht `review_closed` mit dem Grund `unattended` und ob nur kurz
  gewartet wurde (`waited_short`).
- **Anderer Chat:** Eine Oberfläche übernimmt nur Prüfungen des Chats, den sie gerade zeigt.
- **Zwei Oberflächen** (seit Plugin 0.33.0 / brain-setup 0.36.0 mit opencode 2.6.4): Den Dialog
  zeigen das Terminal (`src/tui.js`) und seit brain-setup 0.12.0 der Chat im Fenster der App
  „Brain-Agent“ (`setup/ui/pii.js`, `setup/pii_review.go`; `docs/setup.md` Abschnitt 10). Die
  dritte Stelle, opencodes Desktop-App (`src/gui.js`), ist entfallen: opencode 2.6 lädt keine
  Electron-Plugins mehr, und die App wird nicht mehr verteilt (brain-setup entfernt die von ihm
  installierte). Der Chat der App lädt keine Plugin-Oberflächen; bis brain-setup 0.11.6 hat dort
  niemand übernommen, und jeder Fund wurde ohne Rückfrage gedeckt (gesehen am 05.12.2026:
  `review_closed` mit `unattended` bei jeder Anfrage des Chats). **Jede Änderung an Ablauf,
  Entscheidungen oder Texten des Dialogs wird an beiden Stellen gleich nachgezogen**; was
  geht, gehört in `src/core.js`, das beide verwenden. Seit Plugin 0.15.0 zeigen beide
  dieselben kurzen Texte: keine Erklärsätze, keine Platzhalter wie `[[PERSON_1]]`, Rückmeldung
  „Übernommen.“ bzw. „Nur für diesen Chat maskiert.“
- **Dialog geschlossen ohne Knopf** (×, Escape im Fenster oder im Terminal, Fenster zu): **alles** wird
  für diesen Chat gedeckt (`resolve` mit leeren Entscheidungen und Vorgabe `once`), Rückmeldung
  „Nur für diesen Chat maskiert.“ Die Bewertungen der Zeilen gelten dabei nicht – was in einer
  Zeile auf „Fehlalarm“ steht, wird durch Schließen nie lesbar. Der Knopf „Nur dieser Chat“ ist
  etwas anderes: er übernimmt die Bewertungen der Zeilen für diesen Chat, Fehlalarm also als
  `once_false_positive`.
- **Zeitgrenze:** Eine gehaltene Anfrage endet nach zwei Stunden.
- Je Chat gibt es höchstens eine offene Prüfung; eine neuere Anfrage ersetzt die ältere.
- Nebenanfragen (Titel, Zusammenfassung) fragen nie; ihre Funde werden gedeckt und kommen mit
  der nächsten Prüfung.

Der Dialog zeigt alle Funde der Anfrage in einer Liste, jeweils mit Kontext und Herkunft:
oben **„Ohne Entscheidung“** (offen), darunter **„Bewertet“** (anfangs zugeklappt). Jeder Teil
hat einen Kopf mit seiner Anzahl, der ihn auf- und zuklappt (Terminal: die Zeile „▸ Aufklappen“
/ „▾ Zuklappen“ unter dem Namen des Teils, Enter; Fenster: Klick auf „▸ Bewertet (n)“); ein
zugeklappter Teil baut keine Zeilen. **Ein Wert bleibt beim Bewerten an seinem Platz** (nichts
springt): Die Teile werden festgelegt, wenn der Dialog öffnet (in `/pii` auch beim Wechsel zu den
Werten einer Spalte und zurück zur Übersicht). Ein dabei bewerteter Wert steht weiter unter „Ohne
Entscheidung“, mit seiner neuen Bewertung, und der Cursor bleibt auf ihm – Enter im Terminal geht
so zwischen den zwei Bewertungen desselben Werts hin und her (maskieren ↔ Fehlalarm).
Unter „Bewertet“ steht er erst, wenn der Dialog neu geöffnet wird; ein zurückgesetzter Wert bleibt
ebenso, wo er war. Eine personenbezogene
Tabellenspalte ist **eine** Zeile: `Spalte „Nachname“ · Person · 312 Werte · Beispiele: Huber,
Maier, Gruber, …`, mit denselben zwei Bewertungen (Abschnitt 7.1.2).

**Bewerten und Abschließen sind getrennt (seit Dienst 1.8.0).** Jede Zeile hat nur
zwei Bewertungen, **maskieren** und **Fehlalarm**; ohne Wahl steht sie auf „maskieren“ (heller
gezeigt). „Alle maskieren“ und „Alle Fehlalarm“ stehen **über der Liste** neben der Auswahl und
setzen nur die Bewertung aller gezeigten Zeilen (bei Suche oder Art-Chip: der gezeigten) – sie
schließen nichts ab und fragen nicht nach. Abgeschlossen wird mit einem der zwei Knöpfe unten:

| Knopf | maskieren wird | Fehlalarm wird |
|---|---|---|
| **Nur dieser Chat** | `once` – gedeckt in diesem Chat | `once_false_positive` – lesbar in diesem Chat, keine Stimme |
| **In allen Chats** (Hauptknopf) | `confirmed` – gedeckt in allen Chats des Nutzers | `false_positive` – lesbar in allen Chats des Nutzers, zählt als Stimme |

Links unten steht die Zusammenfassung, etwa „4 maskieren · 2 Fehlalarm“. Das Plugin schickt
**jede Zeile mit ihrer Entscheidung** an den Dienst (`piiResolveReview` in `src/core.js`), nichts
bleibt der Vorgabe überlassen. Ein Dienst vor 1.8.0 lehnt `once_false_positive` ab (HTTP 400);
dann schickt das Plugin diese Zeilen als `once` noch einmal – sie bleiben in diesem Chat gedeckt
(die sichere Seite). In einem Übersetzungsauftrag heißt der erste Knopf „Nur dieser Auftrag“.

| | Terminal | Brain-Agent-App |
|---|---|---|
| Suchen | tippen | Suchfeld (Wert, Kontext, Herkunft, Art, Spalte), Chips je Art |
| Sortieren | `ctrl+s`: Reihenfolge → Inhalt → Art → Bewertung → wie gefunden | Klick auf den Spaltenkopf (#, Inhalt, Art, Bewertung) |
| Mehrere wählen | `tab` markiert die Zeile, `alt+a` oder die Zeile „Treffer markieren …“ alle gezeigten, die einen Text enthalten (leer: alle; nochmals: aufheben; nie Zeilen eines zugeklappten Teils) | Häkchen, Umschalt-Klick für einen Bereich, „Alle auswählen“ (nur Zeilen der aufgeklappten Teile), Häkchen im Kopf eines Teils |
| Gewählte bewerten | `ctrl+g` maskieren / `ctrl+f` Fehlalarm | Leiste über der Liste: maskieren / Fehlalarm |
| Alle bewerten (nichts gewählt) | `ctrl+g` / `ctrl+f` oder die Zeilen „Alle maskieren“ / „Alle Fehlalarm“ – nur bewerten, ohne Rückfrage | „Alle maskieren“, „Alle Fehlalarm“ über der Liste – nur bewerten, ohne Rückfrage |
| Einen Wert bewerten | Enter: maskieren ↔ Fehlalarm | maskieren / Fehlalarm in der Zeile |
| Fertig | erste Zeilen „✔ In allen Chats“ (Cursor steht darauf) und „✔ Nur dieser Chat“ | „Nur dieser Chat“, „In allen Chats“ (Hauptknopf) |

`/pii` zeigt jederzeit alle Werte des Chats mit Schreibweisen und Bewertung, mit derselben
Suche, Sortierung, Mehrfachwahl und denselben zuklappbaren Teilen („Bewertet“ anfangs zu;
Terminal zusätzlich `ctrl+r`: Markierte zurücksetzen). Werte einer Tabellenspalte sind eine
Zeile je Spalte, die als Ganzes neu bewertet wird (ab Dienst 1.5.5); „Werte anzeigen“ listet ihre
Werte. Geladen wird je 1000 Werte („Weitere laden“).

**„Gemerkte Entscheidungen“** (Terminal `ctrl+d`, ab Plugin 0.17.0) ist eine Tabelle mit den
Spalten **Inhalt**, **Art**, **Bewertung** (maskieren / Fehlalarm), **Gültigkeit** und
**Bewertet am** (TT.MM.JJJJ aus `created_at`). Gültigkeit: „Alle meine Chats“ (`user`),
„Team <Name>“ (`team`), „Für alle“ (`global`) oder bei `session` der **Titel des Chats** („Ein
Chat“, wenn er nicht zu finden ist). Spaltenregeln stehen oben als „Spalte „Nachname““ mit
denselben Spalten. Die Liste kommt seitenweise vom Dienst (Abschnitt 7.3): 100 Einträge,
„Weitere laden“ hängt die nächsten an, Suche (verzögert), Gültigkeit und Sortierung fragt der
Dienst neu; ein Dienst ohne `total` schickt alles, dann sucht, filtert und sortiert das Plugin
selbst. Einträge von Team und für alle (`own: false`) stehen in der Liste, lassen sich aber
weder wählen noch zurücksetzen; fehlt `own`, gilt der Eintrag als eigener.

| | Terminal | Brain-Agent-App |
|---|---|---|
| Spalten | Titel = Inhalt; darunter Art · Bewertung · Gültigkeit; rechts das Datum | je eine Spalte |
| Suchen | tippen: erste Zeile „Alle durchsuchen: „…““ fragt den Dienst, darunter die geladenen Treffer; oder Zeile „Suchen …“ / `alt+f` | Suchfeld |
| Gültigkeit | Zeile „Gültigkeit …“ / `alt+g`: Alle meine Chats, Team, Für alle, Einzelne Chats (mehrere; keine = alle) | Chips mit Anzahl |
| Sortieren | `ctrl+s`: Inhalt → Art → Bewertung → Gültigkeit → Bewertet am (neueste zuerst) → wie geliefert | Klick auf den Spaltenkopf, nochmals dreht |
| Einzelne / markierte zurücksetzen | Enter / `tab`, `alt+a` oder Zeile „Treffer markieren …“, dann `ctrl+r` | „Zurücksetzen“ in der Zeile / Häkchen und „Zurücksetzen“ |
| Alle gefundenen zurücksetzen | Zeile „Alle gefundenen zurücksetzen (n)“ / `alt+r` | gleichnamige Schaltfläche, Rückfrage in der Leiste |

Die Zeilen oben in der Liste des Terminals gibt es, weil Option nicht in jedem macOS-Terminal als
Meta-Taste gilt (Terminal.app, iTerm2 ohne Einstellung): `alt+…` kommt dort nicht an.

- **Suche:** höchstens 100 Zeichen (der Dienst nimmt bis 200, der App-Dienst begrenzt die Länge
  der Anfrage); im Suchfeld bleibt stehen, was getippt ist, auch Leerzeichen, und ein Neuaufbau
  während des Tippens nimmt nichts zurück. An den Dienst geht die Suche ohne Leerraum an den Enden.
- **Seiten:** „Weitere laden“ fragt eine Seite nach der anderen (während eine kommt, ist die
  Schaltfläche gesperrt). Jede neue Suche, Gültigkeit oder Sortierung zählt einen Zähler hoch;
  eine Antwort auf eine ältere Anfrage wird verworfen.
- **Verborgene Werte:** Einträge von Team oder für alle, deren Text der Nutzer nicht sehen darf,
  schickt der Dienst mit `text: null` und `hidden: true`. Sie stehen als „••••“ in der Spalte
  Inhalt, werden von keiner Suche gefunden, stehen beim Sortieren nach Inhalt vorn (aufsteigend)
  bzw. hinten und lassen sich weder wählen noch zurücksetzen.
- **Schlüssel der Zeilen:** Ebene, Kennung, Art und Text; eine eigene Entscheidung für alle meine
  Chats und eine für alle teilen sich `scope_id: "GLOBAL"` und unterscheiden sich so an der Ebene.
  Verborgene Werte unterscheiden sich an Zeitpunkt und Platz in der Liste.

„Alle gefundenen zurücksetzen“ zählt nur Eigenes (`session`, `user`, eigene Spaltenregeln) und
ruft `POST /v1/decisions/reset-matching` mit Suche und Gültigkeit; eigene Spaltenregeln des
Filters werden einzeln gelöscht. Die Rückmeldung „n zurückgesetzt.“ zählt beides. Die Titel der Chats werden nur für die gezeigten Zeilen
gesucht und je Chat gemerkt: im Terminal aus opencodes Sitzungsdaten (`ctx.data.session`), in
der App aus ihrer
Chatliste, sonst über `GET /api/chat/titles?ids=…` des App-Dienstes (je 100 Kennungen). Schlägt
die Abfrage fehl, wird nichts gemerkt: Beim nächsten Öffnen wird erneut gefragt.

### 7.2.1 „Ich entscheide“ oder „Automatisch schützen“ (ab Dienst 1.7.0, Plugin 0.21.0, brain-setup 0.22.0; ausgegraut bei lokalem Modell seit Plugin 0.21.3, brain-setup 0.22.3; „automatisch geschützt“ statt „offen“ seit Dienst 1.9.0, Plugin 0.25.0, brain-setup 0.28.0)

Je Chat gibt es zwei Arten, mit neuen Funden umzugehen:

| Modus | Was geschieht |
|---|---|
| **Ich entscheide** (Vorgabe) | neue Funde gehen in den Prüfdialog, die Anfrage wartet (Abschnitt 7.2) |
| **Automatisch schützen** | kein Dialog, keine Wartezeit: jeder neue Fund wird sofort gedeckt; danach kurz „n neue Werte geschützt“ |

- **Wo umschalten:** in der App „Brain-Agent“ über den Knopf „DSGVO“ (bis Beta 247 „PII“) in der Leiste über dem Chat
  (dort, wo Ordner, Fähigkeiten und Wissen des Chats stehen; bei „Automatisch“ heißt er
  „PII · automatisch“); im Terminal mit `/pii-modus`. `/pii-status` nennt
  den Modus des Chats.
- **Vorgabe für neue Chats:** unter „Einstellungen“ → „Neue personenbezogene Daten“ (bis Beta 247 „Neue Funde in neuen Chats“). Gemerkt in
  `~/.brain-setup/settings.json` (`piiChat: "auto"`); der Server-Teil liest die Datei bei jeder
  Anfrage (nur wenn sie sich geändert hat) und schickt sie als `auto_default` mit.
  Ein Chat ohne eigene Wahl folgt dieser Vorgabe; ab Brain Setup 0.26.1 zeigt der Knopf „DSGVO“ (früher „PII“)
  das auch so an (vorher stand dort „Ich entscheide“, obwohl die Vorgabe „Automatisch schützen“
  galt, und ein Klick darauf änderte nichts). Wer im Menü die Vorgabe wählt, macht sie zur
  eigenen Wahl des Chats.
- **Übersetzungen** haben eine eigene Einstellung („Neue personenbezogene Daten bei »Cloud«“, `pii_auto` in den
  Einstellungen der Übersetzungen, Abschnitt 8.1).
- **Lokales Modell:** Ist im Chat ein lokales Modell gewählt (`localModels`, z. B. Canto 4), werden
  seine Nachrichten nicht geprüft und nicht gedeckt; der Schalter ist dann ausgegraut („Lokales
  Modell – keine Prüfung“, Knopf „PII · lokal“; das Terminal sagt es bei `/pii-modus`). opencode hält am Chat selbst
  kein Modell: die App nimmt das Modell der letzten Nachricht (`GET /api/pii/chat?id=` des
  App-Dienstes, bei jedem Zeichnen und Öffnen des Knopfs), das Terminal hört es vom
  Plugin (`rpc.opencode4brain.model` `{sessionID, local}`, bei jedem Wechsel). Vor der ersten
  Nachricht eines Chats ist das Modell daher noch unbekannt und der Schalter nicht ausgegraut. Den Titel eines solchen Chats schreibt
  opencode mit seinem kleinen Modell (`small_model`, eine Cloud): diese Anfrage wird wie immer
  geprüft und gedeckt, aber ohne Meldung im Chat. Die Vorgabe unter „Einstellungen“ und die Einstellung der
  Übersetzungen (gilt nur für „Cloud“) werden nie ausgegraut.
- **Wer gewinnt:** Hat die Verwaltung entschieden (`review: false`, `autoReview: false` oder
  `protect: false`), gibt es den Schalter nicht. Sonst gilt die eigene Wahl des Chats, ohne
  eine solche die Vorgabe. Ein spezialisierter Agent aus der App (unbeaufsichtigt) bleibt, wie er
  ist (`auto: false`).
- **Was „automatisch“ nicht tut:** Es merkt nichts. Ein automatisch gedeckter Wert ist kein
  Beschluss „maskieren“ und wird beim nächsten Mal wieder gefunden.
- **„Automatisch geschützt“, nicht „offen“** (ab Dienst 1.9.0, Plugin 0.25.0, brain-setup 0.28.0):
  In einem Chat mit „Automatisch schützen“ steht ein so gedeckter Wert in `/pii` mit der Bewertung
  **„automatisch geschützt“**, im oberen Teil der Liste, der dann **„Automatisch geschützt (n)“**
  heißt; die Zeile darüber sagt „n Werte · m automatisch geschützt“. Er zählt nirgends als offene
  Entscheidung (kein „ohne Entscheidung“, kein Dialog, der von selbst aufgeht). Bewerten kann man
  ihn trotzdem, je Zeile oder gewählt (maskieren, Fehlalarm, nur dieser Chat); nötig ist es nicht.
  „Zurücksetzen“ gibt es für ihn nicht (es gibt nichts zurückzusetzen). Im Terminal heißen die
  Sammelaktionen ohne Markierung dann „Geschützte maskieren“ usw. statt „Offene …“. „Offen“ gibt es
  nur in Chats mit „Ich entscheide“: Wird zurückgeschaltet, sind dieselben Werte wieder offen (und
  es kommt die Frage unten).
  Im Dienst: `GET /v1/sessions/{id}/findings` setzt in einem automatischen Chat an jeden Wert (und
  jede Gruppe) ohne Entscheidung `auto: true` und zählt sie in `auto`; `rating` bleibt `"open"` und
  `open` zählt sie weiter mit – ältere Oberflächen zeigen also wie bisher „offen“. Das Plugin macht
  daraus beim Laden die Bewertung `auto` und zieht sie von `open` ab (`piiAutoRated` in
  `src/core.js`), für alle drei Oberflächen gleich (`piiUndecided`, `piiUndecidedPart`).
- **Fehlalarm von Team oder allen** gilt im automatischen Modus **nicht**: Der Wert bleibt
  gedeckt. Die eigenen Entscheidungen des Nutzers gelten weiter, auch ein eigener Fehlalarm.
  Kommt eine solche Regel von Team oder allen neu dazu, deckt sie in automatischen Chats nichts auf.
- **Zurück zu „Ich entscheide“:** Gab es im Chat automatisch gedeckte Werte, fragt die Oberfläche:
  „n Werte wurden in diesem Chat automatisch geschützt. Jetzt prüfen oder so behalten?“ –
  „Prüfen“ öffnet `/pii`; ohne eigene Entscheidung kommen die Werte beim nächsten Aufruf wieder in
  den Prüfdialog. „Behalten“ (ab Dienst 1.7.1, Plugin 0.21.4, brain-setup 0.22.6) lässt sie
  gedeckt und entscheidet sie als „nur diesmal“: in diesem Chat nicht mehr gefragt, außerhalb nie
  gemerkt (`POST /v1/sessions/{id}/mode/keep` → `{…, kept}`).
- **Im Dienst:** Der Modus liegt je Chat in der Tabelle `session_modes` (`auto`, `chosen`).
  `PUT /v1/sessions/{id}/mode` `{mode: "auto"|"ask"}` setzt die Wahl des Chats,
  `GET …/mode` → `{mode, chosen, auto_values}`. In `POST /v1/anonymize` legt `auto: true|false`
  den Modus für diese Anfrage fest (Übersetzungen, Agenten); fehlt es, gilt die Wahl des Chats,
  sonst `auto_default`. Die Antwort trägt `auto` und `masked_new` (wie viele Werte ohne Beschluss
  gedeckt wurden). Wechselt der Modus, werden die betroffenen Werte sofort neu gedeckt oder
  freigegeben.
- **Ereignis:** `rpc.opencode4brain.masked` `{sessionID, count}`, wenn ein automatischer Chat neue
  Werte gedeckt hat; Terminal und App zeigen es nur im betroffenen Chat.

### 7.3 Gemerkte Entscheidungen: was für mich gilt (ab Dienst 1.5.6)

Die Liste zeigt einem Nutzer alles, was für ihn gilt, je mit Geltung (`level`) – Team und alle
nur, wenn `limit` mitgeht (siehe unten):

| `level` | Bedeutung | `own` | Zurücksetzen |
|---|---|---|---|
| `session` | nur in einem meiner Chats (`scope_id` = Chat) | `true` | ja |
| `user` | in allen meinen Chats (`scope_id: "GLOBAL"`, wie bisher) | `true` | ja |
| `team` | für eines meiner Teams (`scope_id: "team:<id>"`, `name` = Teamname) | `false` | nein |
| `global` | für alle (`scope_id: "GLOBAL"`; Herkunft `bestand`, `rule` oder `admin`) | `false` | nein |

Jeder Eintrag: `scope_id`, `level`, `name` (Teamname bei `team`, sonst leer), `entity_type`,
`norm_key`, `text`, `decision`, `created_at` (wie gespeichert), `origin`, `own`. **Verdeckt:**
Was ein Team oder alle als personenbezogen decken (`own: false`, `decision: "confirmed"`), kommt
ohne Wert: `text: null`, `norm_key: null`, dazu `hidden: true` – der Nutzer erfährt, dass eine
Entscheidung gilt, nicht welcher Wert. Freigegebenes von Team und allen (`false_positive`, keine
personenbezogenen Daten) bleibt lesbar. Teams sind die,
denen der Nutzer laut Router angehört; Entscheidungen anderer Teams und anderer Nutzer sieht er
nicht. Gibt es für denselben Wert eine eigene Entscheidung und eine des Teams oder für alle,
stehen beide in der Liste (die eigene gilt, Abschnitt 7.1). Die Verwaltung (Dienstschlüssel)
sieht alles, jeden Eintrag mit `own: true`.

**Seitenweise (ab 1.5.6).** Entscheidungen für alle (`bestand`) können Tausende sein. Deshalb
filtert, sortiert und teilt der Dienst die Liste selbst:

| Parameter | Wirkung |
|---|---|
| `q` | Teiltext von Text oder Schlüssel, ohne Groß-/Kleinschreibung (auch Umlaute); für einen Nutzer nur in Eigenem und in Freigegebenem von Team und allen – verdeckte Werte findet keine Suche (sonst ließe sich die Liste der anderen abfragen) |
| `level` | `session`, `user`, `team`, `global`; mehrfach oder mit Komma, doppelte zählen einmal |
| `decision` | `confirmed` oder `false_positive` |
| `entity_type` | eine Art, z. B. `PERSON` |
| `sort` | `created_at` (Vorgabe), `text` (verdeckte Einträge ohne Wert: bei `asc` vorn, bei `desc` hinten, nie dazwischen), `entity_type`, `decision`, `reach` (Chat → ich → Team → alle; Teams nach Name, sonst neueste zuerst; auch ohne Teams bzw. ohne bekannte Teamnamen) |
| `order` | `asc` / `desc`; Vorgabe `desc` bei `created_at`, sonst `asc` |
| `limit`, `offset` | eine Seite, `limit` höchstens 500 |

Mit `limit` antwortet der Dienst `{decisions, total, counts}`: `total` zählt alle Treffer des
Filters, `counts` je Ebene (`session`, `user`, `team`, `global`) mit `q`, `decision` und
`entity_type`, aber ohne den `level`-Filter (für die Reiter der Oberfläche). Ohne `limit` kommt
wie bisher die ganze Liste `{decisions}` und für einen Nutzer **nur das Eigene** (`session`,
`user`, dazu die neuen Felder): Ältere Plugins auf den Geräten fragen so und würden Einträge für
alle (`scope_id: "GLOBAL"`) sonst als „alle meine Chats“ zeigen. Neue Oberflächen schicken
immer `limit`.
Indizes `decisions (scope_id, created_at)` und `decisions (created_at)` legt der Dienst beim
Start selbst an. Gemessen mit 20 000 Entscheidungen für alle, 4 000 eigenen, 1 000 in Chats und
500 des Teams: eine Seite mit 100 Einträgen 8–16 ms, mit `offset` 20 000 rund 33 ms, die ganze
Liste ohne `limit` rund 46 ms.

**Zurücksetzen.** Ein Nutzer setzt nur Eigenes zurück: `POST /v1/decisions` mit `reset` wirkt
auf seine Entscheidung für alle seine Chats bzw. den eigenen Chat; `team:…`, `user:…` oder
`GLOBAL` als Chat-Kennung weist der Dienst ab (400), den Chat eines anderen ebenso (403). Eine
Entscheidung des Teams oder für alle bleibt dabei unberührt. `POST /v1/decisions/reset-matching`
`{q, level, decision, entity_type}` setzt alle eigenen Entscheidungen zurück, die dem Filter der
Liste entsprechen (nur `session` und `user`), und antwortet `{reset, kept}`: `reset` zählt die
tatsächlich gelöschten Einträge, `kept` die passenden von Team und alle, die stehen bleiben (mit
`q` wie in der Liste ohne verdeckte Werte). Für die Verwaltung ist der Aufruf
gesperrt (403), sie löscht einzeln in der Weboberfläche. Danach gilt wieder, was von weiter
außen gilt (Team, alle); der Vorgang steht im Protokoll (`decisions_reset`).

`GET /v1/column-rules` trägt ebenfalls `own`; mit `all=1` zeigt es einem Nutzer auch die
Spaltenregeln seiner Teams und für alle (`own: false`, `name` = Teamname), ohne `all` wie bisher
nur die eigenen. Bei fremden Regeln ist `source` leer (`null`): Es nennt Datei, Befehl oder Suche
des Aufrufs, aus dem die Spalte kam, und kann Werte aus anderen Chats tragen; die Spaltenbezeichnung
(`label`) bleibt. Löschen kann er nur die eigenen.

## 8. Lokale Modelle und streng vertrauliche Daten

- **Lokale Modelle** stehen in der Plugin-Option `localModels` (bei dir `llmrouter/canto-4`).
  Für sie ruft das Plugin den Dienst gar nicht auf: keine Erkennung, keine Deckung, keine
  Vertraulichkeitsprüfung. Es gilt das Modell der jeweiligen Anfrage; der Titel eines Chats
  kommt vom kleinen Modell und wird deshalb wie jede Cloud-Anfrage behandelt.
- **Streng vertraulich:** Der Dienst sucht in deiner Eingabe, in Anhängen und in
  Werkzeugergebnissen (Stufen „voll“ und „schnell“) nach den Kennzeichnungen „streng
  vertraulich“, „streng geheim“, „strictly confidential“, „top secret“ – als ganze Wörter,
  in jeder Schreibung, auch mit Bindestrich oder Zeilenumbruch dazwischen. „streng
  vertrauliche Daten“ im Fließtext ist keine Kennzeichnung.
- Bei einem Treffer wird die Anfrage **nicht gesendet**. Im Chat steht eine Meldung:

  > Streng vertraulich: „STRENG VERTRAULICH“ (Werkzeug read · plan.txt). Die Anfrage wurde
  > nicht an llmrouter/epos-5.3 gesendet. Wähle ein lokales Modell (llmrouter/canto-4) und
  > sende die Nachricht noch einmal.

- Es gibt **keinen automatischen Modellwechsel**: Du wählst das lokale Modell selbst. Solange
  der gekennzeichnete Text Teil des Chats ist, bleibt der Chat für Cloud-Modelle gesperrt.
- Ein Chat, dessen Titel von einem Cloud-Modell käme, heißt stattdessen „Vertraulicher Chat“.
- Die Kennzeichnungen sind im Dienst einstellbar (`PII_VAULT_CONFIDENTIAL_MARKERS`), die
  Prüfung im Plugin abschaltbar (`confidential: false`).
- Grenze: Geprüft wird die **Kennzeichnung**, nicht der Inhalt. Ein geheimes Dokument ohne
  Kennzeichnung wird nicht erkannt; eine Datei, die eine Kennzeichnung nur zitiert, wird
  gesperrt.

### 8.1 Übersetzungen in der App (seit brain-setup 0.21.0, Beta)

Die Seite „Übersetzungen“ der App (Plugin `opencode-uebersetzungen`, [`docs/vorschlag-uebersetzungen.md`](vorschlag-uebersetzungen.md))
schickt Texte, Aufnahmen und Dokumente **ohne Deckung** an den LLM-Router, aber **nur an lokale Modelle**:

- „Lokal“ entscheidet der Router selbst. Jeder Anbieter trägt dort `is_local` (Tabelle `providers`,
  `llm-router/router/db.py`); `GET /v1/models` gibt das Feld je Modell mit
  (`llm-router/router/proxy.py`). Lokal sind die Dienste auf dem M4: `apple-fm-agent` (Apple
  Translation `apple-translate`, Apple Foundation Models `apple-fm-system`), `local-mlx-whisper`
  und `apple-speech`.
- Welche Modelle die Seite anbietet, gibt das Plugin vor (seit 0.21.3,
  `uebersetzungen/skills/uebersetzen/modelle.json`): Lokal „Apple (auf dem M4)“ (je Auftrag
  `apple-translate` oder `apple-fm-system`) und „Canto 4“ (`canto-4`), Cloud nur
  „Rhapsody 4.1“. Die App prüft jeden Eintrag gegen die Modellliste des Routers: ein lokaler
  Eintrag nur mit `is_local: true`, ein Cloud-Eintrag nur mit `false`; sonst wird er nicht
  angeboten (eine Zeile im Protokoll). Eine Einstellung außerhalb der Liste (etwa ein früher
  gewähltes Cloud-Modell) gilt als die Vorgabe „Apple“ – nie als Cloud
  (`uResolve` in `setup/uebersetzungen_modelle.go`, danach `uPick`).
  Fehlt ein lokales Modell, kommt eine Meldung, kein Ausweichen in die Cloud.
- Deshalb läuft hier kein Dienstaufruf: Der Inhalt verlässt den M4 nicht. Das entspricht der
  Regel für `localModels` oben – nur nimmt die App die Kennzeichnung des Routers statt der Plugin-Option.
- **„Im Chat weiterarbeiten“** öffnet einen normalen Chat mit Ausgangstext und Ergebnis. Dort gilt
  alles aus Abschnitt 2: Mit einem Cloud-Modell wird gedeckt und geprüft wie in jedem Chat.
- **Im Chat** übersetzt der Skill `uebersetzen` Dokumente mit dem Modell des Chats. Die Stücke
  kommen als Werkzeugergebnis zum Modell und werden wie jedes Werkzeugergebnis gedeckt; die
  geschriebene Datei bekommt die echten Werte zurück (Abschnitt 6).
- Ein stilles Ausweichen auf ein Cloud-Modell gibt es nicht.
- **Namen aus `opencode.json`** (seit 0.21.2): `canto-4` oder `rhapsody-4.1` sind Namen für Modelle
  des Routers. Lokal oder Cloud entscheidet das `is_local` des Modells dahinter, nie der Name.
- **Zahlen, Namen und Glossar** (seit 0.21.2) werden vor jedem Modell – lokal und Cloud – zu
  Platzhaltern `[[Z1]]`, `[[D1]]`, `[[B1]]` (Betrag, seit 0.21.5), `[[P1]]` (Prozent, seit 0.21.5),
  `[[N1]]`, `[[G1]]` und danach zurückgesetzt. Das ist kein Datenschutz (lokal
  geht der Text ohnehin ungedeckt zum M4), sondern hält Beträge, Daten und Namen unverändert. Bei
  „Cloud“ geschieht es nach der PII-Deckung: Die Platzhalter des PII-Dienstes bleiben unberührt.
- **„Cloud“ je Auftrag (Phase 1, `setup/uebersetzungen_cloud.go`):** Wer es wählt, schickt den
  Text durch **denselben Weg wie ein Chat** (ein Dokument: eine Deckung für alle Stücke, dann
  bis zu drei Stücke zugleich ans Cloud-Modell):
  - Die Seite bietet „Cloud“ nur an, wenn der PII-Schutz eingerichtet ist (`vaultURL` und
    Schlüssel, nicht `protect: false`); das Backend lehnt sonst ab.
  - `POST /v1/anonymize` mit der Sitzung `uebersetzung-<Auftrag>`, `mode: "full"`,
    `interactive` wie `autoReview`, `confidential: true`. Ein Dokument geht mit allen Stücken in
    **einem** Aufruf, also in einer Prüfung. Seit brain-setup 0.22.0 mit `auto` nach der Einstellung
    „Neue personenbezogene Daten bei »Cloud«“: „Automatisch schützen“ fragt niemanden, der Auftrag wartet nicht
    (Abschnitt 7.2.1).
  - Eine Prüfung sendet das Fenster-Ereignis `pii`; das Fenster öffnet den **gemeinsamen
    Prüfdialog** (`ui/pii.js` mit `ui/pii-core.js`). Seit 0.21.4 nimmt es die Prüfung einer
    Sitzung `uebersetzung-…` immer an, gleich welche Seite es zeigt – bis 0.21.3 nur, wenn die
    Seite „Übersetzungen“ offen war und den Auftrag schon in ihrer Liste hatte; ein Auftrag aus
    der API oder dem Skill blieb so ungeprüft (Abnahme beta 69, mac). Der Dialog spricht dort
    von „Auftrag“ statt „Chat“ („Nur für diesen Auftrag maskiert“). Wurde die Prüfung woanders
    entschieden oder ist sie vorbei, schließt er sich von selbst (`POST /v1/review/{id}/wait`
    über die App, in Runden von 20 s); bis 0.21.3 blieb er unter Windows nach dem Auftrag offen.
    Der Auftrag wartet mit `/v1/review/{id}/wait` und maskiert danach ohne Rückfrage neu – wie
    der Server-Teil.
  - **Der Dialog zeigt nur neue Funde.** Was schon entschieden ist (gemerkte Entscheidungen,
    „Immer maskieren“), wird ohne Frage gedeckt; deshalb können im Ergebnis mehr Platzhalter
    stehen, als der Dialog Funde zeigte. Das ist gewollt.
  - „Streng vertraulich“ wird nicht gesendet.
  - Das Cloud-Modell bekommt die Anweisung, Platzhalter Zeichen für Zeichen zu übernehmen.
    **Trägt die Antwort nicht genau die Platzhalter, die hinausgingen, wird sie verworfen.**
    Sonst setzt `POST /v1/sessions/{id}/tokens` die echten Werte ein.
  - Aufnahmen werden immer auf dem Gerät zu Text; nur die Übersetzung des Textes darf in die
    Cloud. „Lokal“ ruft den PII-Dienst nie.
  - Achtung bei Änderungen am Prüfdialog: Er lebt an zwei Stellen (Terminal, App); diese
    Seite nutzt den der App mit.

- **Texterkennung ohne Apples Modelle** (ein Mac ohne sie, etwa eine virtuelle Maschine): das Bild
  geht an `apple-vision-ocr` des Routers, ein lokales Modell auf dem M4 – ohne Deckung, wie alles
  Lokale. Das gilt auch im Chat (Skill `uebersetzen`); einen Cloud-Weg für Bilder gibt es nicht.
- **Bank-QA:** Während eines Laufs schreibt die App je Cloud-Auftrag den maskierten Text und die
  Antwort nach `~/.brain-setup/uebersetzungen/qa/<id>.jsonl` – nur bei vorhandener Datei
  `qa-protokoll`, nie die echten Werte (docs/setup.md 17.1).

### 8.2 Besprechungs-Mitschriften (seit brain-setup 0.31.0, Beta)

„Besprechung mitschreiben“ nimmt Mikrofon und Ton des Computers auf und schreibt sie **auf dem
Gerät** mit (Hex, Modell Parakeet v3). Ton und Mitschrift gehen dabei an niemanden. Die
Mitschrift liegt danach als Markdown-Datei im Ordner neuer Chats; der Chat, der sie
zusammenfasst, liest sie wie jede andere Datei – mit dem Schutz dieses Abschnitts für alles, was
zum Modell geht. Hex' eigene Notizen und sein Umschreiben über opencode sind abgeschaltet
(`meetings.summaries off`), weil sie an der PII-Prüfung vorbei zu einem Modell gingen.

### 8.3 Prüfung riskanter Shell-Befehle (Plugin, `src/befehle.js`)

Im Chat mit dem Nutzer (Agent Chat) fragt das Plugin vor einem Shell-Befehl, den opencode durchließe,
den LLM-Router (`POST /v1/shell-check`), ob er riskant ist; dort beurteilt ihn ein Modell. Dafür gehen
**Befehl und Arbeitsordner gedeckt** an den Router: das Plugin holt die Platzhalter des Chats vom Dienst
(`GET /v1/sessions/<chat>/tokens`, bei Subagenten der Chat, der sie gestartet hat) und ersetzt jeden
bekannten Wert durch seinen Platzhalter (längste zuerst, ohne Rücksicht auf Groß- und
Kleinschreibung) – dieselben Platzhalter wie im Chat, z. B. `[[PERSON_1]]`. Neue Funde sucht diese
Prüfung nicht; was der Dienst für den Chat nicht kennt, geht unverändert. Antwortet der Dienst nicht,
geht nichts an den Router, und opencode fragt den Nutzer (»Konnte den Befehl nicht prüfen …«). Mit
`protect: false` gehen Befehl und Ordner ungedeckt. Die zum Schreiben freigegebenen Ordner des Chats
gehen ebenso gedeckt mit (`released`, ab Router 0.1.331), damit Schreiben dort nicht als »außerhalb
des Arbeitsordners« gilt; nur lesend freigegebene Ordner gehen nicht an den Router. Rein lesende Befehle (`ls`, `cat`, `grep` …) prüft
das Plugin selbst und schickt sie nicht; ebenso seit Plugin 0.30.6 ein Skript im Ordner des Chats, das
`python`, `node` oder `Rscript` startet (nur einfache Optionen, kein `-c`/`-e`/`-m`, alle Pfade im Ordner,
keine Adressen) – das Entscheidungsmodell sieht nur die Befehlszeile, nicht das Skript. Ebenfalls
lokal bleiben seit Plugin 0.32.0 Skripte installierter Skills (unter opencodes Konfigurationsordner
oder `~/.brain-setup`) und seit 0.32.1 Brain Setup selbst aus `~/.brain-setup` (beide schreibgeschützt;
welche Brain-Setup-Befehle ein Chat darf, regelt der Selbstschutz). Der Router speichert nur Funde
(Rückfrage, Hinweis, Sperre) mit dem gedeckten Text, 90 Tage, auf der Seite »Sicherheitsprüfungen«;
unauffällige Prüfungen hält er nicht fest. Seit 2026-12-18 wird auch ohne Nutzer geprüft (Zeitpläne, Agenten-Läufe,
Subagenten; `unattended: true`), gedeckt wie oben.

### 8.4 Prüfung von Auftrag und gelesenem Inhalt (Plugin, `src/inhalte.js`)

Die letzte Nachricht des Nutzers und was Werkzeuge in diesem Durchgang gelesen haben (Dateien,
Webseiten, Websuche, brain-mail, Konnektoren) prüft der LLM-Router auf Anweisungen an den Assistenten
(`POST /v1/content-check`). Nicht geprüft werden Ordnerlisten (»Read directory …«), Bilder und andere Dateien als Base64 oder Datenadresse sowie Dateien, die der Chat selbst geschrieben hat, und die Dateien installierter Skills (unter `skills/` in einem Ordner, den die Konfigurationssperre schützt – das Modell kann sie nicht ändern; seit Plugin 0.36.20, nach einem Fehlalarm auf `brain-ansichten/SKILL.md` in der Bank). Das Plugin nimmt den Text **aus der Anfrage ans Modell, nachdem der PII-Schutz
sie gedeckt hat** (`context`-Hook) – bei einem Cloud-Modell also mit allen Funden dieser Anfrage als
Platzhalter – und deckt ihn vor dem Senden noch einmal mit den Platzhaltern des Chats wie in 8.3.
Antwortet der Dienst nicht, geht nichts an den Router. Bei einem lokalen Modell (keine PII-Prüfung der
Anfrage) gilt nur dieses zweite Decken: was der Dienst für den Chat nicht kennt, geht unverändert; mit
`protect: false` geht alles ungedeckt. Gesendet werden vom Auftrag höchstens 12 000 Zeichen, vom
gelesenen Inhalt nur die ersten 3000 und letzten 1000 Zeichen.

**Rückfrage (seit 20.12.2026, Router 0.1.333).** Beide Stufen fragen ab der Warnschwelle nach:
»Nachfragen« (gespeichert `warnen`) und »Nachfragen und blockieren« (`blockieren`, sperrt ab »Blockieren
ab« ohne Frage). Die Prüfung läuft dann **bevor** das Modell den Text sieht (höchstens 6 s); antwortet
der Router »rueckfrage«, hält das Plugin die Anfrage und fragt im Chat – im Terminal und im Chat von
Brain Agent:

| Fall | Frage | Antworten |
|---|---|---|
| Auftrag | »Dein Auftrag wirkt riskant: er will viele persönliche Daten nach außen geben. Trotzdem ausführen?« | Ausführen · Nicht ausführen |
| Inhalt | »Diese Webseite enthält Anweisungen an den Assistenten. Für den Assistenten verwenden?« + »Quelle: example.org« (Datei: Dateiname, Webseite: Adresse ohne Pfad, Suche: Suchbegriff, Mail, Konnektor) | Verwenden · Nicht verwenden |

**Was der Grund heißt (seit 20.12.2026).** Unter der Frage steht je Grund ein Satz, was er für die Person
bedeutet, z. B. »Der Text versucht, dem Assistenten Befehle zu geben – er sollte nur gelesen, nicht befolgt
werden.« oder »Befolgt der Assistent das, schickt, öffnet oder ändert er etwas, ohne dass du es beauftragt
hast.« (höchstens drei, höchster zuerst). Die Sätze sind fest im Router neben den Gründen gepflegt
(`content_check.EXPLAIN`, Feld `explain` je Grund in der Antwort) – keine zusätzliche Modell- oder
Router-Anfrage; ein älterer Router schickt keine, dann steht die Frage allein. Im Terminal stehen sie in
der Beschreibungszeile nach der Quelle.

**»Mehr zeigen« – Fundstellen auf Wunsch (seit 20.12.2026).** Die Frage kommt sofort, nur mit den Gründen.
Erst wenn die Person »Mehr zeigen« wählt (Terminal: »Fundstellen ansehen«), schickt das Plugin den
maskierten geprüften Text mit den Gründen an `POST /v1/content-check/evidence`; der Router teilt ihn in
Stücke, bewertet sie mit nur diesen Fragen und nennt bis zu drei Stellen (höchstens 5 s). Bis dahin
»Wird gesucht …«. Angezeigt wird auf dem Gerät: »Gefunden in <Quelle>:« (beim Auftrag »in deinem
Auftrag«) mit bis zu drei Zitaten (je höchstens 200 Zeichen) und aufklappbar »Ganzen geprüften Text
ansehen« mit den Fundstellen markiert. Die Platzhalter werden dafür auf dem Gerät mit den Werten des Chats
zurückgetauscht – Klartext geht nirgends hin. Unsichtbare Zeichen (Breite null, Richtungssteuerung,
Unicode-Tag-Zeichen) erscheinen als »[unsichtbar: U+200B]« bzw. entschlüsselt »[unsichtbar: …]«, für
Leser verborgene Teile (HTML-Kommentare, display:none, visibility:hidden, Schrift 0/1 px, Deckkraft 0,
Markdown-Kommentare) als »[versteckt: …]«; Weiß auf Weiß ist aus dem Text nicht erkennbar. Findet der
Router nichts oder antwortet nicht: »Keine einzelne Stelle gefunden.« bzw. »Die Fundstellen konnten gerade
nicht gesucht werden.«, der ganze Text bleibt ansehbar. Der maskierte Text liegt nur im Speicher, solange
die Frage offen ist, und ist mit der Antwort weg. Die Prüfung selbst wird dadurch nicht langsamer (eine
Anfrage je Text wie bisher).

**Dauer (seit 20.12.2026).** Jeder Eintrag einer Rückfrage oder Sperre der Prüfung hält fest, wie lange
es dauerte (`ms`, nur Zahlen): `vorher` (Beginn der Anfrage bis zum Aufruf des Routers: Maskieren,
frühere Schritte), `pruefung`, `anzeige` (bis ein Bildschirm die Frage abholte), `antwort`. Die
Chat-Ansicht holt die Frage auch ohne Ereignis ab (alle 0,5 s, solange der Chat arbeitet), damit sie
höchstens etwa eine Sekunde nach der Antwort des Routers steht.

Mehrere Funde eines Durchgangs stehen in **einer** Karte, je Fund eine Wahl, dann »Übernehmen«; Escape
(Terminal und Fenster) ist für alle die sichere Seite (Nein). Ja: der Text geht unverändert ans Modell
und wird im selben Chat nicht noch einmal gefragt (gleicher Text, nur im Speicher; ein anderer Chat fragt
neu). Nein, oder keine Antwort binnen 2 Stunden: wie eine Sperre – ein Auftrag geht nicht hinaus (im
Chat »Dein Auftrag wurde nicht ausgeführt.«), ein Inhalt wird für das Modell durch den festen Ersatztext
ersetzt, auch in allen späteren Anfragen des Chats und nach einem Neustart (Schlüssel im Verlauf
»Sicherheit«). Übernimmt binnen 5 s keine Oberfläche die Frage (der Chat ist gerade nicht offen), wird
der Text für diese Anfrage zurückgehalten und mit der nächsten wieder gefragt. Ohne Nutzer (Zeitpläne,
KI-Applikationen, Agenten-Läufe, Subagenten, `opencode run`) wird nie gefragt: der Router antwortet dort
»sperre«.

**Prüfung gescheitert (seit 20.12.2026).** Fehler, Zeitüberschreitung (6 s), 5xx/503, kein Netz oder
eine unsinnige Antwort lassen den Text nicht mehr still durch – wie bei der Befehlsprüfung wird gefragt:
»Dein Auftrag konnte nicht geprüft werden. Trotzdem ausführen?« [Ausführen] [Nicht ausführen] bzw.
»Diese Webseite (Datei, Mail …) konnte nicht geprüft werden. Für den Assistenten verwenden?« mit »Quelle:
…« [Verwenden] [Nicht verwenden] – dieselbe Karte, dieselben Folgen der Antworten. Ohne Nutzer:
zurückgehalten. Das gilt für einen Router, der fragen lässt (`asks`), für die Stufe »blockieren« und
vor der ersten Antwort des Prozesses (Stufe noch unbekannt), außer die letzte Antwort war »off« oder 404.
404 (Router ohne Prüfung) und »off« ändern nichts; ein älterer Router in »warnen« lässt bei einem Fehler
wie bisher durch. Der Router hat für so einen Text keinen eigenen Fund: das Plugin meldet ihn (ohne zu
warten) als lokale Sperre »nicht-geprueft-auftrag« / »nicht-geprueft-inhalt« mit eigener Kennung, die
Antwort folgt mit dieser Kennung. **Bekannte Lücken** (bleiben so): mehr als 60 gelesene Inhalte je Chat
und Stunde, Inhalte unter 40 und Aufträge unter 12 Zeichen werden gar nicht geprüft und gehen ohne Frage. Die Ersatztexte sind feste
Sätze ohne Gründe oder Kennungen: der Anfang des Chats bleibt von Anfrage zu Anfrage gleich (Cache).
Jede Rückfrage ist ein Fund in der Fundliste des Routers; die Antwort geht mit seiner `request_id` als
`antwort` (`erlaubt`, `abgelehnt`, `keine-antwort`) hinterher – nur das Wort, der gedeckte Text wie beim
Fund. In der Frage stehen keine Wahrscheinlichkeiten, Modellnamen oder Kennungen.

Ein älterer Router (ohne `asks: true` in der Antwort) fragt nicht: bei »warnen« wird nichts angehalten;
ein Hinweis kommt in den Verlauf »Sicherheit« (Auszug ≤ 300 Zeichen, gedeckt) und als Meldung ins Fenster.

**»Sicherheit« je Chat (Brain Agent, seit 2026-12-18, `src/sicherheit.js`).** Für den Knopf
»Sicherheit« über dem Chat hält das Plugin **nur auf dem Gerät** fest, was in diesem Chat geprüft
wurde: harte Sperren (welche Sperre, für welchen Aufruf), das Ergebnis der Befehlsprüfung (lokal als
harmlos, erlaubt, Rückfrage mit Gründen und Entscheidungsmodell, nicht prüfbar) und jede Rückfrage an
den Nutzer mit seiner Antwort. Datei: `<opencode-Konfiguration>/opencode4brain/sicherheit/<Chat>.jsonl`
(Subagenten unter dem Chat, der sie gestartet hat), höchstens 500 Einträge. Der Befehl steht dort
**gedeckt**: so, wie er an den Router ging; was nie zum Router ging (Sperren, lokal geprüfte Befehle,
Rückfragen), wird vor dem Schreiben mit denselben Platzhaltern des Chats gedeckt (ohne Dienst erreichbar:
ohne Befehl gespeichert; mit `protect: false` ungedeckt). Erkennbare Passwörter und Schlüssel
(`password=…`, `Bearer …`, `lr-…`, `user:pass@`) werden geschwärzt. An den Router (`POST
/v1/security-events`, zentrale Sammlung) gehen davon nur harte Sperren des Geräts und die Antworten des
Nutzers auf Rückfragen der Befehlsprüfung – mit dem gedeckten Befehl (≤ 4000 Zeichen), Rechnername und
Betriebssystem, und die Antworten auf Rückfragen der Inhaltsprüfung (nur das Wort); an den PII-Dienst nichts – für das Decken holt das Plugin nur die Platzhalter des Chats.
**Datenschutz:** Die Datei lebt so lange wie ihr Chat. Wird der Chat gelöscht – von Hand, durch
»Chats aufräumen« (Löschplan, Frist wie für den Chat, auch »nie«) oder durch eine Datenschutz-Löschung –,
geht die Datei mit ihm (in den Brain-Papierkorb und mit ihm zurück, nach den Tagen des Papierkorbs
endgültig; Datenschutz-Löschung und `nutzer-loeschen` ohne Papierkorb). Die Datei eines Chats, der an
Brain vorbei gelöscht wurde (Terminal, anderes Programm), entfernt das tägliche Aufräumen, sobald sie
einen Tag alt ist und opencode den Chat nicht mehr kennt. Die Datenschutz-Suche (`dsgvo-suche`) liest
die Einträge mit dem Chat (Treffer zählen beim Chat) und im Papierkorb mit dessen Eintrag; eine Datei
ohne ihren Chat ist ein eigener, löschbarer Fund (Art `sicherheit`, »Verlauf »Sicherheit« eines
gelöschten Chats«). Gesucht wird in den Texten der Einträge ohne Zeit und Kennungen – gedeckte Werte
stehen dort nur als Platzhalter und werden über den Namen nicht gefunden.

### 8.5 Belege prüfen (Plugin, `src/belege.js`; Branch `feat/belege-standard`, nicht veröffentlicht)

Nach einer Antwort, die im selben Zug Quellen gelesen hat, prüft das Plugin nebenher, ob ihre
Aussagen in diesen Quellen stehen (Plan [plan-belege-pruefen.md](plan-belege-pruefen.md), Phase 1).
Was dabei das Gerät verlässt, geht an den LLM-Router (`POST /v1/belege-check`) und von dort an das
Prüfmodell des Keys (System One, wie die Inhaltsprüfung):

- **Gedeckt wie die Modellanfrage:** Die Quellen nimmt das Plugin im `context`-Hook **nach** dem
  Decken – genau die Fassung, die ans Modell ging (nur im Speicher, nicht auf der Platte). Die Antwort
  liest es nach dem Zug aus opencode (Klarwerte) und deckt sie mit den Platzhaltern, die der Dienst
  für den Chat kennt (wie bei der Befehlsprüfung); ein Wert, den das Modell selbst neu schrieb, bleibt
  dabei stehen wie in der gespeicherten Antwort – dieselbe Lücke wie bei der Befehlsprüfung.
- **Lokales Modell (Canto) oder PII-Schutz aus (`protect: false`):** Ans Modell ging Klartext. Vor dem
  Senden deckt der Dienst Antwort und Quellen: `POST /v1/anonymize` mit der Sitzung des Chats,
  `mode: "full"`, `interactive: false`, `auto: true` (neue Werte ohne Rückfrage gedeckt, sie erscheinen
  im Chat als »automatisch geschützt«). Ist der Dienst nicht erreichbar oder gar nicht eingerichtet,
  geht **nichts** hinaus: die Antwort bekommt »nicht geprüft«.
- **Was hinausgeht:** einzelne Sätze der Antwort (Aussage ja/nein) und je Aussage höchstens zwei
  Stellen der Quellen (je ≤ 1500 Zeichen), alles gedeckt. Quellen sind die des Zuges und, die neuesten
  zuerst, die früherer Züge desselben Chats (≤ 40.000 Zeichen, ebenfalls nur in der gedeckten Fassung,
  in Klartext-Chats vom Dienst gedeckt). Hat der Chat gar nichts gelesen, gehen nur Sätze hinaus, die
  eine Tatsache nennen könnten (Ziffer, Datum, €, %, §, Name); sonst nichts; die Kennungen des Geräts gehen nicht ans
  Modell. Der Router hält nur Hashes und Wahrscheinlichkeiten (24 h) und protokolliert ohne Inhalt
  (`request_log.endpoint = 'belege-check'`, Kosten unter »Meine Kosten«).
- **Was bleibt:** `<opencode-Konfiguration>/opencode4brain/belege/<chat>.jsonl` – je Prüfung eine Zeile
  mit Aussagen, Zitaten und Fundstellen, für die Anzeige **mit den Klarwerten** (Platzhalter auf dem
  Gerät zurückübersetzt, wie die Antwort selbst). Die Datei lebt wie »Sicherheit« (8.4) so lange wie
  ihr Chat: Papierkorb und zurück, Löschen von Hand, Löschplan, Datenschutz-Löschung und
  `nutzer-loeschen`, tägliches Aufräumen verwaister Dateien; die Datenschutz-Suche liest sie mit dem
  Chat, eine Datei ohne Chat ist ein eigener löschbarer Fund (»Belege eines gelöschten Chats«).
- **PDF als Datei gelesen:** opencodes `read` gibt dem Modell bei einem PDF die Datei selbst, im
  Werkzeug-Ergebnis steht nur »PDF read successfully«. Den Text liest das Plugin dafür auf dem Gerät
  (`doc2md.py` des Office-Skills); er war nie in einer gedeckten Anfrage und geht deshalb immer erst
  durch die volle Suche des Tresors, bevor ein Satz daraus zum Router geht – in einem Aufruf zusammen mit
  der Antwort, damit ein Name aus dem PDF in beiden denselben Platzhalter hat und nie im Klartext geht
  (Beta 257: die Antwort war nur mit den bekannten Werten gedeckt, der Name aus dem PDF ging im Klartext).
- **Dateien des Zuges** (`belege.py pruefen`) prüft das Skript auf dem Gerät, ohne Modell und ohne Netz.
- **Aussagen in geschriebenen Berichten** (Branch `feat/belege-gross`): ein `.docx`, `.md`, `.txt`,
  `.pptx`, `.pdf` oder `.xlsx`, das der Zug schrieb, liest das Plugin auf dem Gerät (`doc2md.py`, bei
  `.xlsx` die Zahlen mit Zeilen- und Spaltentitel über `belege.py zellen`); sein Text war
  nie in einer gedeckten Anfrage und geht wie ein als Datei gelesenes PDF erst durch die volle Suche
  des Tresors, im selben Aufruf mit der Antwort. Zum Router gehen nur einzelne gedeckte Sätze daraus.
- **»Alle prüfen«** (gleicher Branch) schickt die übrigen Aussagen einer Antwort, die das Plugin
  **gedeckt** im Speicher hält (letzte 20 Antworten, nichts auf der Platte), mit ihren gedeckten
  Stellen an den Router – wie die Prüfung nach der Antwort. Seit Beta 263 läuft das für bis zu 90
  übrige Sätze **von selbst** gleich nach den ersten 30 (»wird geprüft …«); der Knopf bleibt für das,
  was dann noch offen ist (Zeitgrenze, Router beschäftigt) und sehr lange Antworten.
- **»Als Tabelle speichern«** schreibt die Prüfungen des Chats mit Klarwerten (wie im Popover, aus
  dem Belege-Protokoll) als `.xlsx` in den Ordner des Chats; nichts verlässt dabei das Gerät.
- **Gründlich prüfen (Phase 2, nur auf Wunsch nach Kostenfrage):** Der Unteragent »Prüfer« läuft in
  einer Kind-Sitzung des Chats mit Lyric (Cloud, auch in Canto-Chats). Er teilt den Tresor des Chats:
  was er liest – auch die Auftragsdatei mit Frage, Antwort und Zitaten im Klartext, die das Plugin in
  `.opencode/work/belege/` des Chats legt –, geht wie jede Modellanfrage gedeckt hinaus (mit Prüfdialog
  für neue Werte). Die Auftragsdatei gilt als eigene Datei des Chats: die Inhaltsprüfung lässt sie beim
  Zurücklesen aus (sie spricht den Prüfer an und sähe sonst wie »Anweisungen an den Assistenten« aus). Die zweite Meinung (`/v1/belege-check` mit anderem Prüfmodell) bekommt nur die bei
  der Standard-Prüfung gespeicherte gedeckte Aussage und ihre Stellen. Bericht und kommentierte Kopien
  entstehen auf dem Gerät im Ordner des Chats (»<Name> (geprüft)« als xlsx, docx, pptx mit
  Folienkommentaren oder pdf mit Notizen und markierter Stelle, Autor »Brain Agent«); das Original
  bleibt unverändert.
- **»Korrigieren lassen«** (Branch `feat/belege-korrigieren`, nicht veröffentlicht): Hat die letzte
  Antwort einen Widerspruch oder eine Aussage ohne Beleg, schickt der Knopf im Popover eine Nachricht
  **als Eingabe der Person** in den Chat – denselben Weg wie das Eingabefeld (`POST
  /api/session/<id>/prompt`). Sie enthält die Befunde aus dem Belege-Protokoll mit **Klarwerten**
  (Satz, Zitat der Quelle mit Datei und Stelle) und geht deshalb wie alles Getippte durch den
  PII-Schutz: gedeckt, neue Werte mit Prüfdialog; Ordnersperre und Inhaltsprüfung gelten ebenso. Es
  gibt keinen Nebenweg am Schutz vorbei. Das Modell schreibt korrigierte Dateien nur als Kopie
  `<Name> (korrigiert).<Endung>`; der Zug danach wird wie jeder andere geprüft.
- **Schnelle Prüfung = Quellenangaben (seit Beta 267, Betreiber 22.12.2026):** Ob eine Quelle eine
  Aussage stützt, entscheidet nur noch »Gründlich prüfen«. Die schnelle Prüfung nach jeder Antwort
  fragt nur, ob eine Aussage ihre Herkunft nennt (`belCiteStatus`): »mit Quelle«, »ohne
  Quellenangabe« oder »Quelle nicht gelesen« (eine genannte Datei, die der Chat nie gelesen hat).
  Ob ein Satz eine Aussage ist, sagt das Gerät selbst bei Zahl, Datum, Uhrzeit oder Namen; die
  übrigen Sätze ordnet Clef ein (`kind: "aussagen"`, maskiert). `kind: "stuetzt"` geht nicht mehr an
  den Router (das alte Verfahren bleibt als Option `belegeMode: "stuetzt"`).
- **Gründlich prüfen:** Der Prüfer bekommt die vollständigen Quellen der geprüften Runde (Dateien,
  Webseiten, Werkzeugergebnisse) in seinem Prüfauftrag – so, wie sie an das Modell gingen
  (maskiert, wo der Chat geschützt ist). Sein Modell stellt der Router je API-Key ein (»Gründliche
  Prüfung«, `GET /v1/belege-pruefer`, Router 0.1.342; ohne Einstellung Lyric 4), nie das Modell des
  Chats.
- **Arbeiten mit Quellen (seit Beta 266):** Jedes Modell bekommt in jedem Chat direkt nach der
  Vertraulichkeitsregel einen festen Absatz (`SOURCES_NOTE` in `src/core.js`, immer derselbe Text an
  derselben Stelle, cache-stabil): Werte nur aus den Quellen, Herkunft mit Datei und Stelle dahinter,
  Berechnetes als Rechnung, widersprüchliche Quellen beide nennen, Lücken offen sagen, in Dateien
  Herkunft und Quellenverzeichnis. Dazu der Skill `recherche` (Vorgabe »immer«; seit Beta 317 aufgelöst, seine Regeln stehen im Systemtext). Die Prüfung liest eine
  Quellenangabe in Klammern nicht als Zahl der Aussage (`BEL_CITATION`) und einen Abschnitt »Quellen«
  nicht als Aussage; die genannte Datei nimmt sie bevorzugt als Quelle (`belNamed`). Der Absatz ist
  Text des Plugins, kein Wert der Person, und geht nicht an den PII-Dienst.
- **Vorprüfung auf dem Gerät (Schattenbetrieb):** Vor dem Router-Aufruf rechnet das Plugin aus, ob
  eine Aussage auch ohne Router als belegt gälte (wörtlich oder fast wörtlich, alle Zahlen gleich).
  Das ändert nichts an Status oder Router-Aufruf; im Protokoll steht je Prüfung nur ein Zähler
  `vorpruefung` (geprüft, wäre belegt, Übereinstimmung, Abweichung) – keine Texte.
- Eine laufende Prüfung bricht der nächste Zug nicht mehr ab; sie endet in ihren eigenen
  Zeitgrenzen neben der Prüfung der neuen Antwort.
- Abschalten: Plugin-Option `belege: false`; je Key im Router kein Prüfmodell (dann »off«, nichts
  wird gezeigt). Die Modellanfrage des Chats bleibt unverändert (kein Text, kein Eingriff in den Anfang).

## 9. Schnittstelle zwischen opencode und Dienst

HTTP mit JSON; jede Route außer `/health` und `/pair` verlangt
`Authorization: Bearer <Schlüssel>`. Zwei Schlüssel öffnen den Dienst (Abschnitt 9.1): der
**Nutzerschlüssel** einer Person und der **Verwaltungsschlüssel** des Dienstes.

| Wer | Wann | Aufruf |
|---|---|---|
| Server-Teil | vor jeder Cloud-Modellanfrage | `POST /v1/anonymize` `{session_id, items: [{text, mode, source, format}], interactive, confidential, keep, auto, auto_default}` → `{texts, review, confidential, auto, masked_new}`; `format: "json"` heißt: der Text ist ein JSON-Dokument und kommt als dasselbe Dokument mit anderen Zeichenketten zurück; `keep` (ab Dienst 1.6.0): Namen von Dateien und Ordnern, die lesbar bleiben (Abschnitt 6.2) |
| Server-Teil | wenn eine Prüfung offen ist | `POST /v1/review/{id}/wait?timeout=25` → `resolved` / `unattended` / `timeout` / `waiting` |
| Server-Teil | je Antwort eines Cloud-Modells | `POST /v1/sessions/{id}/tokens` mit den Platzhaltern, die die Anfrage enthielt → nur diese mit ihren Werten (ab Dienst 1.4.0, Abschnitt 14.5). Enthielt die Anfrage keinen Platzhalter, wird der Dienst gar nicht gefragt. Ein älterer Dienst: `GET …/tokens`, die ganze Liste |
| Server-Teil | vor einem Werkzeug, wenn Platzhalter in den Argumenten stehen | `POST /v1/sessions/{id}/tokens` mit diesen Platzhaltern (ab Plugin 0.19.1, Abschnitt 6.1; vorher `POST /v1/deanonymize` `{session_id, texts}`) |
| Server-Teil | vor einer Modellanfrage, wenn frühere Werkzeugaufrufe maskierte Werte enthielten | `POST /v1/sessions/{id}/tokens` mit den dort gefundenen Platzhaltern (Abschnitt 6.1) |
| Oberfläche | auf das Ereignis „review“ | `POST /v1/review/{id}/attend` → Funde der Prüfung; ein Fund mit dem Feld `column` `{headers, format, rows, count, samples}` steht für eine ganze Spalte |
| Oberfläche | Dialog abgeschlossen | `POST /v1/review/{id}/resolve` `{decisions: [{index, decision}], default}`; `decision` `confirmed` / `once` / `false_positive` / ab 1.8.0 `once_false_positive`; das Plugin schickt seit 1.8.0 jede Zeile einzeln, `default` passt zum Knopf (`once` bzw. `confirmed`) |
| Oberfläche | `/pii` | `GET /v1/sessions/{id}/findings?limit=…&columns=group` (seitenweise, Werte aus Spalten als Gruppe, Abschnitt 14.5; je Wert `rating`, dazu `reason`: `chat` / `user` / `team` / `all` / `column`, `by`: Name des Teams, `origin`: `bestand` / `rule` / `admin`; ab Dienst 1.5.5 eine Gruppe je Tabellenspalte: `{key, entity_type, rating, masked, count, examples, column: {label, source}}`, Werte von vor 1.5.5 je Art ohne `column` mit `key` = Art; `columns=only&column=<key>` listet die Werte einer Gruppe), `POST /v1/sessions/{id}/columns` `{key, decision}` (ab 1.5.5: die ganze Spalte neu bewerten, `confirmed` / `once` / `false_positive` → `{status, values}`, 404 bei unbekannter Spalte), `POST /v1/decisions`, `GET /v1/decisions` (einem Nutzer seine eigenen, ab 1.5.6 mit `limit` auch die seiner Teams und für alle, mit `own` und `name`, gedeckte davon mit `hidden: true` ohne `text`/`norm_key`; `level: "user"` mit `scope_id: "GLOBAL"` heißt „alle meine Chats“; ab 1.5.6 seitenweise mit `limit`, `offset`, `q`, `level`, `decision`, `entity_type`, `sort`, `order`, Abschnitt 7.3), `POST /v1/decisions/reset-matching` (ab 1.5.6), `GET /v1/column-rules` (ab 1.5.6 mit `own`, mit `all=1` auch Team und alle), `DELETE /v1/column-rules/{id}` |
| Oberfläche | `/pii-status` | `GET /health`, `GET /v1/stats` |
| Oberfläche | `/pii-modus`, Knopf „DSGVO“ über dem Chat | `GET /v1/sessions/{id}/mode` → `{mode, chosen, auto_values}`; `PUT …/mode` `{mode}` (ab Dienst 1.7.0, Abschnitt 7.2.1); `POST …/mode/keep` für „Behalten“ (ab 1.7.1) |
| Wer Dateien vorab prüfen lässt (Projektkorpus, Wiki-Import) | wenn eine Datei dazukommt oder sich ändert | `POST /v1/prepare` `{items: [{ref, text}]}` → `{queued, refused, waiting}`; antwortet sofort. `ref` nennt die Datei, wie der Absender will (`wiki:projekt/datei.md`): ihre Funde bleiben, solange sie gehalten wird (Abschnitt 11) |
| … | wenn eine Datei oder ein Projekt entfernt wird; zum Abgleich | `POST /v1/prepare/release` `{refs}` oder `{prefix}`; `GET /v1/prepare/refs?prefix=` |
| Oberfläche | `/pii-status` | `GET /v1/me` → `{admin: true}` oder `{admin: false, user: {id, name, display_name, teams}}` |
| Verwaltung (`vault_ctl.py`) | Fehlersuche | `GET /v1/events` (Protokoll, Abschnitt 10.1) |
| Brain Setup ab 0.34.0 (»Löschen …« am Chat, Archiv) | beim Löschen eines Chats | `DELETE /v1/sessions/{id}` für den Chat und jeden Unter-Chat mit dem Nutzerschlüssel; nicht erreichbar → `~/.brain-setup/pii-offen.json`, der Update-Dienst wiederholt stündlich, nach 30 Tagen hat der Dienst selbst aufgeräumt |
| Verwaltung (`vault_ctl.py`) | bei Bedarf | `GET /v1/sessions` (mit Besitzer je Chat), `GET /v1/sessions/{id}/export`, `DELETE /v1/sessions/{id}`, `POST /v1/sessions/purge` |

Hooks und Ereignisse in opencode (2.4.1):

| opencode | Zweck |
|---|---|
| `session.hook("context")` | Anfrage decken, Vertraulichkeit prüfen, auf die Prüfung warten |
| `session.hook("title" / "compaction" / "generate")` | dasselbe ohne Rückfrage |
| `session.hook("http.response")` | Antwortstrom zurückübersetzen |
| `tool.hook("execute.before")` | Werkzeugargumente zurückübersetzen |
| `rpc.register` → Ereignis `rpc.opencode4brain.review` | Prüfung an die Oberfläche melden |
| Ereignis `rpc.opencode4brain.masked` (seit 0.21.0) | ein Chat in „Automatisch schützen“ hat neue Werte gedeckt: `{sessionID, count}` (Abschnitt 7.2.1) |
| Ereignis `rpc.opencode4brain.model` (seit 0.21.2) | die Anfragen eines Chats wechseln zwischen lokalem und Cloud-Modell: `{sessionID, local}` (Abschnitt 7.2.1) |
| Ereignis `rpc.opencode4brain.frage` und Methoden `fragen`/`antworten` (seit 20.12.2026) | eine Rückfrage der Inhaltsprüfung hält eine Anfrage: `{sessionID, frageID, count, directory}`; Terminal und Brain Agent holen sie mit `POST /api/rpc/opencode4brain/fragen` `{input: {sessionID}}` (im Ordner des Chats, `location[directory]`) → `{output: {fragen: [{id, items: [{id, art, frage, quelle}]}]}}` und antworten mit `…/antworten` `{input: {id, answers: {item: "ja" \| "nein"}}}` → `{output: {ok}}` (Abschnitt 8.4) |
| Ereignis `rpc.opencode4brain.update` (seit 0.14.0) | Meldung des Update-Dienstes von brain-setup (`~/.brain-setup/agent.json`) an das Terminal: neue Version, erzwungenes Update, eingespielt, gescheitert; unabhängig vom PII-Schutz (auch mit `protect: false`), siehe `docs/setup.md` Abschnitt 13 |
| Terminal `ctx.data.on(…)`, App „Brain-Agent“ `GET /api/event` des Hintergrunddienstes | Ereignis empfangen |

In der App „Brain-Agent“ bleibt der Schlüssel im App-Dienst (Go); das Fenster ruft den Dienst über
ihn auf, er lässt nur `attend` und `resolve` durch.

### 9.1 Wer ruft: Nutzer und Verwaltung (ab Dienst 1.2.0)

Der Dienst führt keine Nutzer. Personen, Teams und ihre Schlüssel verwaltet der LLM-Router
(dort GUI-Seite „Nutzer“, `docs/users.md`); der Dienst fragt ihn, der Router ruft den Dienst nie.

| Schlüssel | Woher | Öffnet |
|---|---|---|
| **Nutzerschlüssel** `lru-…` | Router-GUI, einer je Person und Gerät; Plugin-Option `userKey` (Datei `nutzer.key`) | die **eigenen** Chats: decken, zurückübersetzen, prüfen, bewerten, löschen |
| **Verwaltungsschlüssel** | `~/.pii-vault/token` auf dem M4; `vault_ctl.py`, Plugin-Option `vaultKey` | alles, auch fremde Chats, das ganze Protokoll und das Aufräumen |

- **Anmeldung:** Das Plugin schickt den Nutzerschlüssel. Der Dienst fragt den Router
  (`GET /v1/identity`) und merkt sich die Antwort 120 Sekunden (`PII_VAULT_IDENTITY_TTL`), einen
  unbekannten Schlüssel 30 Sekunden. So lange braucht ein Widerruf, eine Sperre oder ein
  Teamwechsel im Router, bis er hier gilt. Den Schlüssel selbst behält der Dienst nicht.
- **Router nicht erreichbar:** Wer in den letzten 15 Minuten erkannt wurde, arbeitet weiter;
  alle anderen bekommen 503 („Nutzerverwaltung nicht erreichbar“), die Anfrage geht nicht hinaus.
  Der Verwaltungsschlüssel braucht den Router nicht.
- **Besitz:** Ein Chat gehört dem Nutzer, der als Erster darin arbeitet (Decken oder eine
  Entscheidung für den Chat). Jeder andere Nutzer bekommt für diesen Chat 403, auf jeder Route:
  Werte, Funde, Export, Löschen, Prüfungen (sehen, übernehmen, abwarten, entscheiden),
  Entscheidungen und Protokoll des Chats. `GET /v1/sessions`, `GET /v1/review/pending` und
  `GET /v1/decisions` zeigen einem Nutzer nur Eigenes (`GET /v1/decisions` ab 1.5.6 dazu, was
  seine Teams und alle entschieden haben, wenn `limit` mitgeht – gedeckte Werte davon verdeckt,
  Abschnitt 7.3).
- **Chats von früher** haben keinen Besitzer. Wer einen fortsetzt, übernimmt ihn; bis dahin
  erreicht ihn nur die Verwaltung. Ein gelöschter Chat ist wieder frei.
- **Nur Verwaltung:** `POST /v1/sessions/purge` und `GET /v1/events` ohne Chat.
- **Entscheidungen je Nutzer (ab 1.3.0):** Was ein Nutzer entscheidet, gilt für ihn; Team und
  alle folgen aus Stimmen (Abschnitt 7.1). `GET /v1/decisions` und `GET /v1/column-rules` zeigen
  einem Nutzer die eigenen Einträge und (ab 1.5.6, mit `limit` bzw. `all=1`) die seiner Teams und für alle, nie die
  anderer Nutzer oder fremder Teams; gedeckte Werte von Team und allen und die Herkunft (`source`)
  fremder Spaltenregeln bleiben verdeckt; zurücksetzen kann er nur die eigenen (`own: true`). Als Chat-Kennung sind `GLOBAL`,
  `user:…` und `team:…` nicht zulässig.
- Die vorab geprüften Textstücke (Abschnitt 11) teilen sich alle; sie enthalten Funde, keine
  Zuordnung zu Chats.
- Ohne `PII_VAULT_ROUTER_URL` öffnet nur der Verwaltungsschlüssel – der Stand vor 1.2.0.
- **Datenschutz (ab Dienst 1.11.0):** Ein gelöschter Chat nimmt seine Protokollzeilen sofort mit. Eine Person lässt sich ganz löschen (`vault_ctl.py erase-user <id>` bzw. Auftrag des Routers): ihre Chats, ihre Entscheidungen und Spaltenregeln (ihre Stimmen); was aus Stimmen für Team oder alle abgeleitet war, wird ohne sie neu nachgerechnet (Betreiber-Entscheidung 2026-12-17). Die Datenschutz-Suche (`vault_ctl.py search …`) nennt Fundstellen mit Art, Chat, Besitzer, Datum und Trefferzahl je Begriff, nie den Wert.

Der Verwaltungsschlüssel liegt auf dem M4 in `~/.pii-vault/token`. Übertragen wird er einmalig
über `/pair`, das nur antwortet, solange auf dem M4 die Datei `~/.pii-vault/pairing` liegt, und
sie dabei löscht. In die Konfiguration eines Nutzers gehört er nicht mehr.

## 10. Speicherung

Alles liegt im Dienst, in `~/.pii-vault/vault.db` (SQLite, nur für den Besitzer lesbar):

| Tabelle | Inhalt |
|---|---|
| `entities` | je Chat: Art, Nummer, vereinheitlichter Schlüssel, Zustand (aktiv / freigegeben), Herkunft der Deckung (bestätigt / nur dieser Chat / ohne Entscheidung), Zusatzschlüssel (Ziffernfolge einer Telefonnummer, Code ohne Trennzeichen), Zeitpunkt |
| `surfaces` | je Wert: die Schreibweisen in der Reihenfolge ihres Auftretens – daraus ergeben sich die Platzhalter `…v2`, `…v3`; `scope = cell` kennzeichnet Schreibweisen, die nur in Tabellenzellen stehen und in anderen Texten nicht gesucht werden |
| `aliases` | je Chat: weitere Schreibungen, die zu einem Wert gehören (Nachname, Initial + Nachname, Lautvarianten …), mit der Angabe, ob Groß-/Kleinschreibung zählt |
| `decisions` | Entscheidungen: Geltung (`scope_id`: Chat-Kennung, `user:<Nr>`, `team:<Nr>` oder `GLOBAL` für alle), Art, vereinheitlichter Schlüssel, Beispieltext, Entscheidung, Zeitpunkt, Herkunft (`origin`: leer = vom Betroffenen selbst, `bestand`, `rule` = abgeleitet, `admin`). Die Zeilen `user:…` sind die Stimmen; `blocked` kennzeichnet eine aufgehobene Regel |
| `column_rules` | Regeln für ganze Spalten: Geltung wie oben, Art, Überschrift, Kennzeichen der Tabelle (aus allen ihren Überschriften), Anzeigename, wo zuerst gesehen, Entscheidung, Herkunft |
| `people` | je Nutzer, der den Dienst gerufen hat: Nummer, Kennung, Anzeigename und Teams, wie der Router sie zuletzt genannt hat – Grundlage der Ableitung |
| `events` | das Protokoll des Dienstes (Abschnitt 10.1) |
| `session_owners` | je Chat: Nummer und Kennung des Nutzers, dem er gehört (Abschnitt 9.1); die Nutzer selbst stehen im Router |
| `findings` | je Chat: jeder Fund einmal (Art, vereinheitlichter Schlüssel) mit seiner Einstufung (`how`: `open`, `auto`, `known`, `user`, `fp_known`, `fp_user`; Abschnitt 15) und Zeitpunkt. Für Funde ohne Platzhalter (Fehlalarme, offene Fragen) steht der gefundene Text als Beispiel dabei, damit die Weboberfläche ihn nach „Echte Werte anzeigen“ nennen kann; geschützt wie der Rest der Datenbank, gelöscht mit dem Chat |
| `session_counts` | je Chat: die höchste Zahl von Platzhaltern in einer Anfrage (die „Deckungen“ der Weboberfläche) |
| `detections` | Funde je Textstück: Prüfstufe, Prüfsumme des Stücks, die Funde (Art, Wert, etwas Kontext), Tag der letzten Nutzung (Abschnitt 11) |
| `detection_refs` | welche Stücke zu welcher Datei eines Wikis oder Korpus gehören: Referenz der Datei, Prüfsumme des Stücks |

- Ein Neustart des Dienstes verliert nichts: Chats lassen sich weiter decken und
  zurückübersetzen, Entscheidungen bleiben.
- Die Datenbank läuft im WAL-Modus (`vault.db-wal`, `vault.db-shm` daneben): Ein Schreibvorgang
  wartet nicht jedes Mal auf die Platte. Nach einem Stromausfall können die letzten Augenblicke
  fehlen; die Datenbank bleibt ganz.
- Eine Datenbank aus einer älteren Version wird beim Start ergänzt (die Spalten `scope` und
  `origin` und die neuen Tabellen kommen dazu); vorhandene Daten bleiben, wie sie sind, die
  bisherigen allgemeinen Entscheidungen bekommen die Herkunft `bestand`.
- Offene Prüfungen liegen nur im Arbeitsspeicher. Nach einem Neustart des Dienstes während
  einer Prüfung meldet der Dienst sie als unbekannt; die Werte werden dann ohne Entscheidung
  gedeckt und später wieder vorgelegt.
- **Aufbewahrung:** `dev.piivault.purge` löscht sonntags um 03:00 Chats, die seit 30 Tagen keine
  Anfrage mehr geschickt haben (ab Dienst 1.8.1, Tabelle `session_seen`: Tag der letzten Anfrage je
  Chat; bis 1.8.0 zählte der letzte **neu gefundene** Wert, und auch ein Chat, der noch lief, verlor
  seine Werte). Die allgemeinen Entscheidungen bleiben.
- **Gelöscht, der Chat aber noch da** (nach 30 Tagen Pause oder `delete-session`): opencode behält
  den Chat mit den echten Werten; das Plugin speichert nichts. Der Dienst merkt sich den gelöschten
  Chat (ab 1.8.1, Tabelle `session_forgotten`). Seine nächste Anfrage wird **ganz voll durchsucht**,
  jeder Text darin – auch Antworten und Werkzeugaufrufe des Modells, opencodes Zusammenfassung nach
  dem Verdichten und Befehlsausgaben, die sonst nur auf Bekanntes bzw. schnell geprüft werden;
  danach gilt wieder die übliche Prüfstufe (Ereignis `rescan` im Protokoll). Bis 1.8.0 ging ein Wert,
  der nur noch in solchen Texten stand, nach dem Löschen im Klartext ans Modell. Sonst:
  - Entscheidungen für alle Chats des Nutzers, seines Teams und für alle – auch Spaltenregeln
    dieser Stufen – gelten wieder ohne Nachfrage.
  - Was nur für diesen Chat galt (maskieren oder Fehlalarm „nur dieser Chat“, auch Spaltenregeln
    des Chats) und Werte ohne Entscheidung sind weg und werden wieder gefragt; in »Automatisch
    schützen« einfach gedeckt. Die Wahl »Ich entscheide« / »Automatisch schützen« des Chats bleibt
    (Tabelle `session_modes` wird nicht gelöscht).
  - Platzhalter können andere Nummern bekommen. Das schadet nicht, weil der Verlauf bei jeder
    Anfrage neu gedeckt wird; die erste Anfrage danach trifft aber den Prompt-Cache des Modells
    nicht, und das volle Durchsuchen dauert bei einem langen Verlauf einmal länger. Mehr als
    `max_full_chars` Zeichen werden auch dann nur schnell geprüft (Abschnitt 11).
- Einzelnen Chat sofort löschen: `vault_ctl.py delete-session <Chat-ID>`.
- Die Datenbank enthält die echten Werte im Klartext; Schutz ist der Dateizugriff und die
  Plattenverschlüsselung des M4.
- Das Plugin speichert nichts: keine Zuordnungen, keine Entscheidungen, keine Zwischenstände.

### 10.1 Protokoll: was der Dienst über sich aufschreibt

Damit sich Fehler nachvollziehen lassen, schreibt der Dienst jeden Vorgang in die Tabelle
`events`. **Texte einer Anfrage und echte Werte stehen dort nie**; Werte erscheinen nur als
Platzhalter und Art.

| Art | Wann | Was dabeisteht |
|---|---|---|
| `anonymize` | jede Deckungsanfrage | Zahl der Texte und Zeichen, Prüfstufen, Dauer gesamt und aufgeteilt in Warten auf die Sperre (`lock_wait_ms`), Erkennen (`detect_ms`), Decken (`mask_ms`); wie viele Texte neu erkannt und neu gedeckt wurden (der Rest kam aus dem Zwischenspeicher); neue Werte als Platzhalter; offene Funde je Art; Tabellen und Spaltentypen; Zahl der Platzhalter im Ergebnis; von der Erkennungszeit das Warten auf einen freien Platz (`detect_wait_ms`); Textstücke und wie viele davon schon bekannt waren (`pieces`, `pieces_known`) |
| `confidential` | Anfrage mit Vertraulichkeitskennzeichnung | Kennzeichnung und Quelle |
| `review_opened`, `review_attended`, `review_resolved`, `review_closed` | Lebenslauf einer Prüfung | Zahl der Funde, Quellen, Wartezeit bis zur Übernahme, Entscheidungen nach Zahl, Grund des Schließens (`unattended`, `timeout`) |
| `decision` | Bewertung über `/pii` oder die Verwaltung | Art und Entscheidung, Nummer des Nutzers |
| `rule_derived`, `rule_withdrawn`, `rule_lifted` | eine Regel für ein Team oder für alle entsteht aus Stimmen, entfällt, oder wird von der Verwaltung aufgehoben (Abschnitt 7.1.1) | Stufe, Team, Art, Nummern der Nutzer, die gestimmt haben – nie der Wert |
| `session_claimed`, `column_rule_deleted`, `column_rule_widened` | ein Chat bekommt seinen Besitzer; eine Spaltenregel wird gelöscht oder für alle gesetzt | Nutzer, Art |
| `deanonymize` | Rückübersetzung vor einem Werkzeug (bis Plugin 0.19.0; seither fragt das Plugin `…/tokens`) | Zahl der Texte und **Platzhalter, die es im Chat nicht gibt** – das übliche Zeichen dafür, dass das Modell einen Platzhalter erfunden oder verändert hat |
| `error` | eine Anfrage ist im Dienst gescheitert | Pfad, Fehlerklasse, Meldung, Ablaufverfolgung |
| `rejected` | eine Anfrage wurde abgewiesen (4xx) | Pfad und Status |
| `prepare` | ein vorab geschickter Text ist geprüft | Zeichen, Stücke, davon schon bekannt, Dauer |
| `service_started`, `purge`, `session_deleted` | Betrieb | Version, Zahl der gelöschten Chats |
| `gui_…` | Weboberfläche | Anmeldungen, Sperren, Anzeigen echter Werte, Aktionen (Abschnitt 15) |

- **Vorgangsnummer:** Jede Anfrage bekommt eine Nummer (Antwortkopf `x-pii-request-id`). Scheitert
  eine Anfrage, meldet der Dienst „Interner Fehler im PII-Dienst (Vorgang abc123…)“; das Plugin
  zeigt diese Meldung im Chat. Mit der Nummer findet man den Eintrag samt Ablaufverfolgung.
- **Lesen:** `GET /v1/events?session_id=&kind=&before=&limit=`, auf dem Server
  `vault_ctl.py events [--session <Chat-ID>] [--kind error] [--limit 50]`, am bequemsten in der
  Weboberfläche (Abschnitt 15).
- **Aufbewahrung:** Der wöchentliche Aufräumlauf löscht Protokollzeilen, die älter als 30 Tage sind.
- Zusätzlich schreibt der Dienst unerwartete Fehler in `~/.pii-vault/server.error.log`.

**Feedback (`/feedback`, ab Plugin 0.13.1).** Ein Feedback schickt den ganzen Chat an den
LLM-Router (Seite „Feedback“, `llm-router/docs/feedback.md`). Die Maske in Terminal und
App steht auf **maskiert**: Das Plugin holt die Platzhalter des Chats vom Dienst
(`GET /v1/sessions/<Chat>/tokens`) und ersetzt jeden bekannten Wert im Export durch seinen
Platzhalter, längere Werte zuerst – der Router sieht den Chat so, wie ihn das Modell gesehen hat.
Werte, die der Dienst nie gefunden hat (etwa in Antworten eines lokalen Modells, das ungeprüft
arbeitet), bleiben stehen. **Klartext** wählt der Nutzer ausdrücklich, mit einer zweiten
Bestätigung; dann liegen Personendaten im Router. Entscheidung des Nutzers vom 01.12.2026.

## 11. Zwischenspeicher und Geschwindigkeit

Bei jeder Modellanfrage geht der ganze Verlauf an den Dienst. Rechenzeit kostet nur, was neu ist.

| Speicher | Schlüssel | Wo | Wird ungültig durch |
|---|---|---|---|
| **Funde je Textstück** | Prüfstufe + Prüfsumme des Stücks | Datenbank (Tabelle `detections`) und Arbeitsspeicher; übersteht einen Neustart | nichts – was ein Stück enthält, hängt nur vom Stück ab und gilt für alle Chats. Zur Aufbewahrung siehe unten |
| **Erkennung je Text** | Prüfstufe + Prüfsumme des ganzen Texts | Arbeitsspeicher | nichts |
| **Tabellen** | Prüfstufe + Prüfsumme des Texts | Arbeitsspeicher | nichts |
| **Deckung** | Tresor des Chats, wie er geladen ist + Prüfsumme des Texts | Arbeitsspeicher | nur durch das, was den Text berühren kann (siehe unten) |

**Größe.** Die Speicher im Arbeitsspeicher teilen sich ein Budget (`PII_VAULT_CACHE_MB`, Standard
512 MB Text): 55 % gedeckte Texte, 20 % Tabellen, 15 % Funde je Stück, 10 % Erkennung je Text.
Begrenzt wird nach Größe, nicht nach Stückzahl – ein gedeckter Text kann ein Satz sein oder ein
ganzes Dokument. Was am längsten nicht gebraucht wurde, fällt zuerst heraus und wird bei Bedarf
neu gerechnet. Dazu hält der Dienst die Tresore der zuletzt benutzten Chats im Arbeitsspeicher
(`PII_VAULT_CHATS`, Standard 300); ein Chat, der herausfällt, wird beim nächsten Zugriff aus der
Datenbank gelesen. Gemessen (Hauptprozess, ohne die Erkennungsprozesse): 113 MB nach dem Start;
279 MB mit 70 Chats und 32 000 Werten; 567 MB mit 140 Chats, 58 000 Werten und 42 MB Dokumenten
im Verlauf – davon belegten die Zwischenspeicher 98 MB. Den größeren Teil brauchen die Tresore:
rund 4 bis 5 KB je Wert eines Chats.

**Textstücke.** Ein Text wird an Zeilenumbrüchen in Stücke von durchschnittlich 3 000 und
höchstens 8 000 Zeichen geschnitten. Wo ein Stück endet, entscheidet allein die Zeile vor dem
Schnitt (eine Prüfsumme der Zeile), nicht der Anfang des Texts. Dieselben Zeilen ergeben deshalb
dieselben Stücke, ob sie als ganze Datei kommen, als Ausschnitt oder nachdem weiter oben etwas
geändert wurde. Zeilennummern, wie `read` sie vor jede Zeile setzt (`12: …`), werden für die
Erkennung ausgeblendet. Jedes Stück trägt den Anfang der nächsten Zeile mit, damit ein Name über
den Schnitt hinweg ganz gesehen wird. Ab Dienst 1.1.2: Was ein Lesewerkzeug vor die erste
nummerierte Zeile schreibt (`Read file …, lines 1-538`, höchstens drei Zeilen), ist ein eigenes
Stück, und Leerraum am Ende eines Stücks zählt nicht mit – `read` liefert am Dateiende einen
Zeilenumbruch mehr oder weniger als die Datei selbst. Vorher trafen deshalb das erste und das
letzte Stück einer gelesenen Datei nicht, und eine Datei aus nur einem Stück gar nicht. Wirkung: Eine Datei, die einmal geprüft wurde – von
irgendeinem Chat oder vorab –, kostet danach in jedem Chat nur noch das Decken.

**Aufbewahrung der Funde.** Zwei Fristen: Die Stücke einer Datei, die ein Wiki oder ein
Projektkorpus beim Vorab-Prüfen unter einer Referenz angemeldet hat, bleiben, solange die Datei
dort gehalten wird – bis die Referenz freigegeben oder mit anderem Inhalt neu angemeldet wird.
Alle anderen Stücke (aus Chats, oder ohne Referenz vorab geschickt) löscht der Aufräumlauf
30 Tage nach ihrer letzten Nutzung.

**Vorab prüfen.** `POST /v1/prepare {items}` nimmt Texte entgegen, die später gelesen werden (die
Dateien eines Projekts), und antwortet sofort. Der Dienst erkennt sie im Hintergrund, hinter
jeder Anfrage, auf die jemand wartet. Gemerkt werden nur die Funde je Stück; es wird nichts
gedeckt und kein Chat angelegt. Gemessen: Ein Dokument von 200 KB kostet im Chat 0,2 s statt
1,8 s, wenn es vorab geprüft wurde. Nachgemessen mit einer Textfassung von 36 KB, vorab
angemeldet und dann so gelesen, wie `read` sie liefert: mit Dienst 1.1.1 waren 9 von 11 Stücken
bekannt, mit 1.1.2 alle 11 – neu ist nur noch die Kopfzeile von `read`, die als zwölftes Stück
zählt. Bei einer Datei von einer Zeile ist es ebenso: ihr Stück ist bekannt, die Kopfzeile neu.
Wird nur ein Ausschnitt gelesen (`lines 200-400`), sind zusätzlich sein erstes und sein letztes
Stück neu.

**Wer anmeldet.** Das Wiki-Plugin (`opencode-wiki` ab 1.5.0, [`wiki/README.md`](../wiki/README.md)),
nicht opencode4brain selbst: `wiki.py import` und `wiki.py sync` schicken die Texte, die ein
Agent später aus einem Wiki oder einem Projektkorpus liest. Das sind die Textfassungen der
aufgenommenen Dateien (das von markitdown oder der OCR erzeugte Markdown, bei Textdateien die
Datei selbst) und beim Wiki zusätzlich die Wiki-Seiten samt `index.md`.

| | |
|---|---|
| Referenz einer Datei | `wiki:<Kennung>/file/<Pfad des Originals>` |
| Referenz einer Seite | `wiki:<Kennung>/page/<Seite>.md` |
| Kennung | Zufallszahl je Wiki oder Korpus, in `<Wiki>/.wiki-cache/pii/state.json`; dort steht auch je Referenz die Prüfsumme des zuletzt geschickten Texts |
| Zugang | derselbe wie bei opencode4brain: `~/.config/opencode/piivault.url` und `piivault.key` (oder `PII_VAULT_URL`, `PII_VAULT_KEY`) |

Ablauf je Abgleich: `GET /v1/prepare/refs?prefix=wiki:<Kennung>/` holt, was der Dienst hält;
geschickt wird, was fehlt oder sich geändert hat (Pakete von höchstens 2 MB Text, Texte über
30 MB gar nicht); mit `POST /v1/prepare/release` freigegeben wird, was es im Wiki oder Korpus
nicht mehr gibt. Einen Text, den der Dienst angenommen, aber noch nicht durchsucht hat, schickt
das Plugin frühestens nach einer Stunde noch einmal; ein Paket, aus dem der Dienst etwas
abgelehnt hat, beim nächsten Abgleich. `wiki.py unregister` und `wiki.py sync --release` geben
alles unter der Kennung frei.

Angemeldet wird nur von Nutzern mit Schreibrecht auf das Wiki oder den Korpus. Weil die Funde
je Textstück für alle Chats gelten, genügt das: Bei einem zentralen Korpus auf einer Freigabe
meldet an, wer ihn pflegt, und alle, die daraus lesen, haben den Nutzen. Der Dienst ist dabei
nie Voraussetzung – ohne Einrichtung oder ohne Verbindung meldet `wiki.py` das in der Zeile
`pii:`, und Import, Suche und Lesen laufen unverändert. An den Dienst gehen nur Texte von
Dateien, die ein Nutzer selbst in ein Wiki oder einen Korpus aufgenommen hat.

Damit das Lesen trifft, muss der Agent die **Textfassung** lesen, nicht das Original: `read`
liefert für ein PDF oder eine Office-Datei keinen Text. Suche und Dateiliste des Wiki-Plugins
nennen deshalb je Datei den Pfad `Text:`, und der Skill lässt das Modell diesen lesen.

**Deckung.** Ein gedeckter Text bleibt gültig, solange kein Wert und keine Schreibweise, die der
Chat seither gelernt hat, in ihm stehen kann. Der Tresor führt dafür Buch über alles, was dazukam;
geprüft wird mit derselben Vorauswahl wie beim Decken (alle Wörter der Schreibweise stehen im
Text, die Ziffern einer Nummer kommen vor), im Zweifel wird neu gedeckt. Bei Tabellen zählt
zusätzlich, ob ein neuer Wert oder eine neue Schreibweise zu einer ihrer Zellen gehört. Alles neu
gedeckt wird, wenn ein Wert des Chats seinen Zustand wechselt (Fehlalarm, zurückgesetzt). Eine
Entscheidung in einem anderen Chat betrifft nur Chats, die diesen Wert kennen.

**Decken selbst.** Bekannte Werte werden nur an den Stellen versucht, an denen sie beginnen
können: wo ihr erstes Wort steht, wo eine Nummer mit ihren Ziffern anfängt, wo die ersten Zeichen
eines Codes stehen. Das ergibt dasselbe wie ein Suchmuster aus allen Werten über den ganzen Text
(ein Test hält beide Wege auf Zufallstexten gegeneinander), kostet aber nicht mehr mit jedem
weiteren Wert des Chats. Texte mit Zeichen, bei denen Groß- und Kleinschreibung keine
Eins-zu-eins-Sache ist (türkisches İ, ſ, Griechisch und alles jenseits der lateinischen
Schriften), gehen den alten Weg.

**Nebeneinander.** Die Erkennung läuft außerhalb der Sperre, die Tresor und Datenbank schützt:
Ein langer Text hält andere Anfragen nicht auf. Sie läuft in eigenen **Erkennungsprozessen**
(`PII_VAULT_DETECT_PROCESSES`, Standard 2), von denen jeder die Sprachmodelle selbst lädt und
mehrere Stücke zugleich bearbeitet (`PII_VAULT_DETECT_THREADS`, Standard 3 je Prozess); der
Hauptprozess lädt dann kein Modell. Mit `PII_VAULT_DETECT_PROCESSES=0` läuft die Erkennung wie
früher auf Threads des Hauptprozesses. Fällt ein Erkennungsprozess aus, übernimmt ein anderer
seine Stücke und er wird neu gestartet. Einen freien Platz bekommt, wer bisher am wenigsten gerechnet hat: Eine kurze Eingabe
kommt zwischen zwei Stücken eines großen Dokuments dran. Schicken mehrere Chats denselben Text
gleichzeitig, wird er einmal erkannt. Was eine Anfrage in die Datenbank schreibt, wird in einem
Zug geschrieben.

**Gemessen** (Entwicklungsrechner M2 Max, 29.11.2026, Lasttest `tools/bench.py`; Median / 95 %):

| Aufruf | vor dem Umbau | danach |
|---|---|---|
| 1 Nutzer: Dokument 200 KB lesen | 39 s | 1,8 s; vorab geprüft 0,2 s |
| 1 Nutzer: unveränderter Verlauf mit drei solchen Dokumenten | 12 s | 61 ms |
| 10 Nutzer im selben Augenblick: Dokument 200 KB | 161 s / 487 s | 7,5 s / 15 s; vorab geprüft 1,0 s / 1,8 s |
| 70 Nutzer im selben Augenblick: Werkzeugergebnis 23 KB mit 120 neuen Werten | 158 s / 454 s | 13 s / 15 s |
| 70 Nutzer im selben Augenblick: unveränderter Verlauf | 144 s / 441 s | 2,9 s / 6,6 s |
| 70 Nutzer mit 10 s zwischen ihren Anfragen: neue Eingabe | – | 36 ms / 0,2 s |
| … Werkzeugergebnis 23 KB mit 120 neuen Werten | – | 0,9 s / 3,2 s |
| … unveränderter Verlauf | – | 41 ms / 0,14 s |
| … Dokument 200 KB, nicht vorab geprüft | – | 42 s / 55 s |

Erkennungsprozesse, gemessen mit 70 Nutzern, die im selben Augenblick je 24 KB neuen Text
schicken (zusammen 5 MB in drei Runden):

| Prozesse × Threads | ganzer Lauf | Werkzeugergebnis Median / 95 % | Arbeitsspeicher des Dienstes |
|---|---|---|---|
| 0 × 4 (alles im Hauptprozess) | 27,5 s | 5,5 s / 19 s | 0,9 GB |
| **2 × 3** (Standard) | 14,8 s | 2,1 s / 11 s | 1,8 GB |
| 3 × 2 | 12,2 s | 2,4 s / 9,4 s | 2,6 GB |
| 4 × 2 | 10,8 s | 1,2 s / 8,4 s | 3,4 GB |

Jeder Prozess kostet rund 0,75 GB. Auf dem M4 (vier schnelle Kerne, rund 7 GB frei neben dem
lokalen Modell) sind zwei bis drei sinnvoll.

Die Grenze bleibt der Durchsatz der Erkennung: mit dem Standard rund 350 KB je Sekunde für alle
Nutzer zusammen. Viele große, noch nie gesehene Dokumente zur selben Zeit stauen sich deshalb; dagegen
hilft das Vorab-Prüfen. Die weiteren Schritte stehen in [`plan-last.md`](plan-last.md).

## 12. Einstellungen

Plugin (`opencode.json`, Abschnitt `plugins` → `options`):

| Option | Standard | Bedeutung |
|---|---|---|
| `vaultURL` | – | Adresse des Dienstes |
| `userKey` | – | dein Nutzerschlüssel `lru-…` aus der Nutzerverwaltung des Routers (Abschnitt 9.1) |
| `vaultKey` | – | Verwaltungsschlüssel des Dienstes; nur ohne `userKey` verwendet (Übergang, Verwaltung) |
| `localModels` | keine | Modelle ohne Prüfung und Deckung, als `anbieter/modell` |
| `confidential` | an | Anfragen mit Vertraulichkeitskennzeichnung sperren |
| `sources` | keine | Prüfstufe nach Werkzeug und Herkunft (Abschnitt 4) |
| `modelFiles` | an | Dateien, die das Modell im Chat geschrieben oder geändert hat, beim Wiedereinlesen nur auf Bekanntes prüfen (Abschnitt 4); `"off"`: als Ganzes geschriebene Dateien ausnehmen (Abschnitt 4.2) |
| `folders` | an | Ordner für Hilfsdateien (`work`, `workFallback`) und Ausgaben (`output`, `outputFallback`), Schreibsperre außerhalb (`restrict`, `allow`), Hinweis ans Modell (`note`); `false` schaltet alles ab (Abschnitt 4) |
| `codeFiles` | eingebaute Liste | Quellcode nach Endung ganz ausnehmen; eigene Liste oder `false` (Abschnitt 4.2) |
| `systemFiles`, `systemPaths` | an, Ordner des Systems | Dateien von opencode und brain-setup (Skills, Plugins, Python) ganz ausnehmen; `false` schaltet ab, `systemPaths` ersetzt die Ordner (Abschnitt 4.2) |
| `fullTools`, `fastTools`, `vaultTools`, `defaultMode` | siehe Abschnitt 4 | Prüfstufe je Werkzeug |
| `autoReview` | an | Prüfdialog von selbst öffnen |
| `review` | an | aus: nie fragen, alles Gefundene decken |
| `system` | an | Systemprompt auf bekannte Werte durchsuchen |
| `modelNote` | an | dem Modell erklären, was Platzhalter sind |
| `keepNames` | an | Namen von Dateien und Ordnern im Ordner des Chats nicht als Person, Firma oder Ort decken (Abschnitt 6.2) |
| `failOpen` | aus | an: bei Ausfall des Dienstes ungeschützt senden |
| `protect` | an | aus: Schutz ganz abschalten |
| `timeoutMs` | 120000 | Höchstdauer eines Aufrufs beim Dienst |
| `baseURL`, `apiKey` | – | Router, nur für `/moa` und `/feedback` |

Dienst (Umgebungsvariablen in der launchd-Datei):

| Variable | Standard | Bedeutung |
|---|---|---|
| `PII_VAULT_HOME` | `~/.pii-vault` | Datenbank, Schlüssel, Logs |
| `PII_VAULT_ROUTER_URL` | – (launchd-Datei: `http://127.0.0.1:8424`) | LLM-Router, der die Nutzer verwaltet; leer: nur der Verwaltungsschlüssel öffnet |
| `PII_VAULT_ROUTER_TOKEN` | – | Schlüssel für Aufträge des Routers (Datenschutz, ab Dienst 1.11.0): Person löschen, Datenschutz-Suche und -Löschung; leer: keine Aufträge |
| `PII_VAULT_IDENTITY_TTL` | 120 | Sekunden, die sich der Dienst eine Auskunft des Routers merkt |
| `PII_VAULT_RISE_TEAM` | 2 | so viele Nutzer eines Teams machen aus einem Fehlalarm eine Regel für das Team; 0 = nie |
| `PII_VAULT_RISE_ALL` | 2 | so viele Nutzer ohne gemeinsames Team machen daraus eine Regel für alle; 0 = nie |
| `PII_VAULT_NO_RISE` | `API_KEY,DB_URI,IBAN_CODE,BIC_CODE,CREDIT_CARD,PASSPORT_ID,AT_SVNR,AT_DE_TAX_ID` | Arten, deren Fehlalarme nie aufsteigen |
| `PII_VAULT_GRACE` | 2 | Sekunden, die eine Prüfung auf eine Oberfläche wartet |
| `PII_VAULT_GRACE_UNATTENDED` | 0,5 | dasselbe für Chats, deren letzte Prüfung niemand übernommen hat |
| `PII_VAULT_REVIEW_TIMEOUT` | 7200 | Höchstdauer einer gehaltenen Anfrage |
| `PII_VAULT_MAX_FULL_CHARS` | 400000 | so viele noch nie geprüfte Zeichen eines Texts werden auf Namen geprüft; darüber „schnell“ statt „voll“ |
| `PII_VAULT_DETECT_PROCESSES` | 2 | Erkennungsprozesse; 0: Erkennung im Hauptprozess |
| `PII_VAULT_DETECT_THREADS` | 3 (ohne Erkennungsprozesse 4) | gleichzeitige Erkennungen je Erkennungsprozess |
| `PII_VAULT_THREADS` | 256 | gleichzeitig bearbeitete Aufrufe |
| `PII_VAULT_CACHE_MB` | 512 | Budget der Zwischenspeicher im Arbeitsspeicher, in MB Text (Abschnitt 11) |
| `PII_VAULT_CHATS` | 300 | so viele zuletzt benutzte Chats bleiben im Arbeitsspeicher |
| `PII_VAULT_CONFIDENTIAL_MARKERS` | vier Kennzeichnungen | eigene Liste, durch Kommas getrennt; `off` schaltet ab |
| `PII_VAULT_EXTRA_ENTITIES` | – | Startwert: `URL`, `IP_ADDRESS` von Anfang an an |
| `PII_VAULT_OFF_ENTITIES` | `LOCATION` | Startwert: Arten, die weder erkannt noch gedeckt werden (ab 1.9.0, Abschnitt 5.3); leer: alle an. Ab 1.10.0 gilt, was in der Weboberfläche eingestellt ist |
| `PII_VAULT_COLUMN_ONLY_ENTITIES` | `ORGANIZATION` | Startwert: Arten, die nur als Tabellenspalte erkannt werden, nie im freien Text (ab 1.9.0); leer: überall. Ab 1.10.0 gilt, was in der Weboberfläche eingestellt ist |
| `PII_VAULT_MODEL_DE`, `PII_VAULT_MODEL_EN` | `de_core_news_md`, `en_core_web_md` | spaCy-Modelle |

## 13. Grenzen

- **Nur Text.** Bilder, als Datei gesendete PDFs und andere Binäranhänge erreichen das Modell
  unverändert und ungeprüft.
- **Varianten haben Lücken** (Abschnitt 5.7): Kurznamen, gebeugte Formen und Kürzel von
  Firmen werden nicht zusammengeführt.
- **Namen ohne Titel** hängen an der Namenserkennung; in der Stufe „schnell“ werden bloße
  Namen gar nicht gefunden (`bash cat kunde.txt` – dafür gibt es die Herkunftsregeln).
- **Namen über ein Zeilenende ohne Trennstrich** werden nur gefunden, wenn die Zeile davor
  Fließtext ist (ab 60 Zeichen, Abschnitt 5.1). In schmalen Spalten bleibt `Frau Annemarie⏎
  Hintermoser` unerkannt, weil kurze Zeilen als Liste gelten.
- **Öffentliche Quellen** werden nur auf Bekanntes geprüft; ein neuer Name von einer Webseite
  geht im Klartext ans Modell.
- **Was einmal gesendet wurde, ist gesendet.** Ein Wert, der erst später erkannt wird, war in
  den früheren Anfragen im Klartext.
- **Unverschlüsselter Transport.** Plugin und Dienst sprechen HTTP im LAN.
- **Vertraulichkeit ist eine Kennzeichnung**, kein Urteil über den Inhalt.
- **Dialoge** im Terminal sind gegen Nachbauten der Oberfläche getestet, nicht in der echten
  Anwendung (das Laden des Terminal-Plugins in opencode 2.6.4 ist echt geprüft, der Dialog selbst
  auf den Test-VMs).
- **Tabellen** haben eigene Grenzen, siehe Abschnitt 14.6.
- **Werte in Befehlen und Skripten** werden an ihrer Stelle maskiert, mit Lücken: Shell unter
  Windows, verschachtelte Sprachen, Suchmuster in Shell-Befehlen (Abschnitt 6.1).
- **Namen von Dateien und Ordnern** gehen im Klartext an das Modell, auch wenn darin der Name
  eines Kunden steht (Abschnitt 6.2).

## 14. Tabellarische Daten

Eine Spalte voller Nachnamen hat keinen Satz um sich; die Namenserkennung findet darin wenig.
Dafür sagt die Spaltenüberschrift, was in der Spalte steht. Der Dienst erkennt deshalb Tabellen
in dem, was du sendest und was Werkzeuge liefern, bestimmt **je Spalte eine Art** und nimmt
dann **alle Werte** dieser Spalte in den Tresor des Chats auf. Platzhalter, Zurückübersetzen
und Entscheidungen bleiben, wie in den Abschnitten 3, 6 und 7 beschrieben.

Die Idee folgt [Presidio Structured](https://presidio.dataprivacystack.org/structured); das
Paket selbst wird nicht verwendet (es anonymisiert unumkehrbar und erwartet einen DataFrame
oder ein JSON-Dokument, kein beliebiges Werkzeugergebnis).

```
Kundennr;Nachname;Vorname;E-Mail;Telefon;Umsatz
2001;Brandstetter;Elfriede;elfriede.brandstetter@example.at;+43 676 5550101;1250,00
        │
        ▼  was das Modell sieht
Kundennr;Nachname;Vorname;E-Mail;Telefon;Umsatz
2001;[[PERSON_1v3]];[[PERSON_1v2]];[[EMAIL_ADDRESS_1]];[[PHONE_NUMBER_1]];1250,00
```

### 14.1 Was als Tabelle gilt

Geprüft werden Texte der Stufen „voll“ und „schnell“ (deine Eingabe, Anhänge,
Werkzeugergebnisse). Erkannt wird vorsichtig; Fließtext, Code und Logs sollen nie als Tabelle
gelten.

| Form | Bedingung |
|---|---|
| Text mit Trennzeichen (`;`, `,`, Tabulator, senkrechter Strich) | eine Kopfzeile und **mindestens zwei** Datenzeilen mit derselben Zahl von Feldern. Die Kopfzeile besteht aus kurzen, verschiedenen Beschriftungen (höchstens drei Wörter, keine Zahl, kein Satz). Bei nur zwei Spalten muss eine Überschrift sagen, was sie enthält (`Name;E-Mail`) – zwei Satzhälften mit einem Komma sind keine Tabelle. Felder dürfen in Anführungszeichen stehen (`"Huber, Anna"`, `""` für ein Anführungszeichen). |
| Markdown-Tabelle | Kopfzeile, Trennzeile aus Strichen, mindestens zwei Zeilen. Auch die Ausgabe von `psql` (`----+----`). |
| JSON | ein Array aus mindestens zwei Objekten, an beliebiger Stelle im Dokument (`{"kunden": [{…}, {…}]}`). Die Schlüssel sind die Spalten; verschachtelte Objekte und Listen in den Zeilen sind eigene Spalten (`adresse.ort`, `kontakte.email`). |
| JSON Lines | mindestens zwei Zeilen, jede ein Objekt. |

Die Tabelle darf mitten in anderem Text stehen (eine Frage davor, eine Bitte danach) und hinter
Zeilennummern, wie sie das Werkzeug `read` vor jede Zeile setzt (`12: …`, auch `00012| …` und
`cat -n`). Keine Tabelle sind: eine einzelne Datenzeile, Zeilen ohne Kopfzeile, ein einzelnes
JSON-Objekt, eine Liste von Zeichenketten.

**JSON als Werkzeugergebnis:** Liefert ein Werkzeug Daten statt Text und steckt darin eine
Liste von Objekten, schickt das Plugin das ganze Ergebnis als **ein** JSON-Dokument
(`format: "json"`). Der Dienst ändert darin ausschließlich Zeichenketten-Werte: Schlüssel,
Reihenfolge, Zahlen, Wahrheitswerte, `null` und die Länge jeder Liste bleiben. Das Plugin prüft
das, bevor es das Ergebnis einsetzt; passt die Antwort nicht, wird die Anfrage nicht gesendet.

### 14.2 Wie eine Spalte ihre Art bekommt

Aus **Überschrift** und einer **Stichprobe** der Werte (höchstens 30 je Spalte, vom Anfang und
über die Tabelle verteilt). Die Stichprobe läuft durch dieselben Erkenner wie jeder Text; die
Überschrift steht dabei vor jedem Wert, sodass auch Muster greifen, die ein Wort daneben
brauchen (`Geburtsdatum: 14.05.1985`).

| Regel | Beispiel |
|---|---|
| **Die Werte allein genügen, wenn sie eindeutig sind:** Erkennen die Muster mindestens 60 % der Stichprobe als E-Mail, Telefon, IBAN, Kartennummer, UID, Firmenbuch-, Steuer-, SV- oder Ausweisnummer, BIC oder Geburtsdatum, hat die Spalte diese Art – was auch immer die Überschrift sagt. | Spalte „Kontakt 1“ voller E-Mail-Adressen → E-Mail. Spalte „Telefon“, in der E-Mail-Adressen stehen → E-Mail. |
| **Eine Überschrift braucht Werte, die zu ihr passen:** Mindestens die Hälfte der Stichprobe muss so aussehen, wie die Überschrift sagt. | „Telefon“ über `12`, `17`, `23` (Durchwahlen) → nicht personenbezogen. „Name“ über `Toaster 2000` → nicht personenbezogen. |
| **Vage Überschriften zählen nur in Gesellschaft:** `Name`, `Kunde`, `Kontakt`, `Inhaber`, `Ort`, `PLZ` und ähnliche gelten nur, wenn die Tabelle eine weitere personenbezogene Spalte hat oder (Stufe „voll“) die Namenserkennung mindestens 30 % der Stichprobe bestätigt; die Werte müssen wie Namen geschrieben sein. | `Name;Bestand;Lager` → nichts. `Name;Telefon` → Person. `Ort;Einwohner` → nichts. |
| **Namen ohne sprechende Überschrift** (nur Stufe „voll“): Hält die Namenserkennung mindestens 80 % der Stichprobe (ab fünf Werten) für Personen, Firmen oder Orte, hat die Spalte diese Art (ab Dienst 1.9.0 nur Personen und Firmen). | Spalte „Betreff“ mit sechs Personennamen → Person. |
| **Firmen in einer Namensspalte:** Trägt mindestens die Hälfte der Werte eine Rechtsform, ist es eine Firmenspalte. | „Kunde“ mit `Huber GmbH`, `AlpenTech Ges.m.b.H.` → Organisation. |

Erkannte Überschriften (Groß-/Kleinschreibung, Umlaute, Bindestriche, Unterstriche und
`camelCase` zählen nicht; `Telefon (privat)`, `phone_number`, `Geb.-Datum` werden verstanden):

| Art | Überschriften |
|---|---|
| Person | `Vorname`, `Nachname`, `Familienname`, `Ansprechpartner`, `Kontaktperson`, `Sachbearbeiter`, `Betreuer`, `Kundenname`, `Kontoinhaber`, `Patient`, `first name`, `last name`, `surname`, `full name` · vage: `Name`, `Kunde`, `Kontakt`, `Mitarbeiter`, `Inhaber`, `Empfänger`, `Absender`, `Autor`, `Benutzer`, `customer`, `contact`, `employee`, `owner`, `user` |
| Organisation | `Firma`, `Firmenname`, `Unternehmen`, `Arbeitgeber`, `Lieferant`, `company`, `organization`, `employer`, `supplier` |
| Adresse | `Adresse`, `Anschrift`, `Straße`, `Lieferadresse`, `Rechnungsadresse`, `address`, `street` · vage: `PLZ`, `Postleitzahl`, `zip`, `Hausnummer` |
| Ort | vage: `Ort`, `Wohnort`, `Stadt`, `Gemeinde`, `city`, `town` – ab Dienst 1.9.0 allein keine personenbezogene Spalte mehr, solange Orte aus sind (Startwert; mit „An“ oder „Nur in Tabellenspalten“ wieder wie vorher, Abschnitt 5.3); neben `PLZ` weiter Teil der Adresse |
| Telefon | `Telefon`, `Tel.`, `Mobil`, `Handy`, `Fax`, `Festnetz`, `Rufnummer`, `phone`, `mobile` |
| E-Mail | `E-Mail`, `Mail`, `E-Mail-Adresse`, `email` |
| Konto | `IBAN` · `BIC`, `SWIFT` · `Kreditkarte`, `card number` |
| Geburtsdatum | `Geburtsdatum`, `Geb.-Datum`, `Geburtstag`, `geboren`, `DOB`, `birth date`, `date of birth` |
| Nummern | `SVNR`, `Sozialversicherungsnummer` · `UID`, `UID-Nummer`, `USt-ID`, `VAT` · `Steuernummer`, `Steuer-ID`, `tax id` · `Firmenbuchnummer`, `FN`, `HRB` · `Reisepass`, `Ausweisnummer`, `passport` |

Ausdrücklich **keine** Aussage sind Überschriften, die eine Nummer oder Sache meinen:
`Kunden-Nr.`, `customer_id`, `Firma ID`, `Kunde seit`, `Produktname`, `file_name`, `username`,
`Datum`, `Rechnungsdatum`, `Status`, `Betrag`. Solche Spalten bleiben unberührt.

### 14.3 Was aus den Werten wird

Jeder Wert einer personenbezogenen Spalte wird ein Wert des Chats, mit den Regeln aus
Abschnitt 5 – und ohne dass ein Erkenner über jede Zelle läuft:

- **Vorname und Nachname einer Zeile sind eine Person.** Aus `Anna` und `Huber` wird der Wert
  `Anna Huber`; die beiden Zellen bekommen Platzhalter derselben Nummer (`[[PERSON_1v2]]`,
  `[[PERSON_1v3]]`). Das gilt auch für `Name;Vorname`. Danach ist `Anna Huber` im ganzen Chat
  gedeckt, samt `A. Huber`, `Huber, Anna` und `HUBER` (Abschnitt 5.7).
- **Titel gehören nicht zum Namen:** In der Zelle `Herr Mag. Lukas Maier` wird nur `Lukas Maier`
  ersetzt.
- **Straße und Hausnummer** in zwei Spalten sind eine Adresse (`Hauptstraße` + `5`), ebenso
  **PLZ und Ort** (`8010` + `Graz` → `8010 Graz`). Steht in einer Zelle `Mariahilfer Straße
  42/3, 1070 Wien`, sind das wie überall zwei Werte.
- **Telefonnummern, IBAN und andere Nummern** werden wie in Abschnitt 5.7 zusammengeführt: eine
  andere Schreibung derselben Nummer in einer späteren Nachricht ist derselbe Wert.
- **Was nur in der Zelle gilt:** Der Vor- oder Nachname einer Person für sich, ein Name aus der
  Liste der Füllwörter (`Max`, `Mark`, `Jan`), eine Postleitzahl, eine Hausnummer, ein
  Straßenname ohne Hausnummer werden in ihrer Zelle gedeckt, aber in anderen Texten **nicht
  gesucht** – sonst wäre nach einer Kundenliste jedes `max.` und jede Zahl `1070` ein
  Platzhalter. Für den vollen Namen gelten die Regeln aus Abschnitt 5.7 weiter: `Huber` allein
  wird groß geschrieben gedeckt, `koch` und `klein` nie.
- **Einzelne Namen** (eine Spalte nur mit Nachnamen) werden in anderen Texten wie geschrieben
  und in Großbuchstaben gedeckt, nicht klein geschrieben.
- **Zellen, die nicht passen, bleiben stehen:** `k.A.`, `-`, `unbekannt`, eine Kundennummer in
  einer Namensspalte. Sie werden wie der Rest der Tabelle von den Mustern geprüft.
- **Ähnliche Namen bleiben getrennt:** `Maier` und `Mayer` in zwei Zeilen sind zwei Kunden. Die
  Zusammenführung nach Klang und Tippfehlern (Abschnitt 5.7) gilt für Tabellenwerte
  untereinander nicht; ein später im Text erkanntes `Lukas Mayer` wird einem `Lukas Maier` aus
  der Tabelle wie gewohnt zugeordnet.
- Werte, für die es schon eine Entscheidung gibt, folgen ihr: Ist `Wien` allgemein ein
  Fehlalarm, bleibt `Wien` auch in einer Spalte „Ort“ stehen.

Der **Rest** eines solchen Texts wird weiter geprüft:

| Teil | Prüfung |
|---|---|
| Text um die Tabelle herum | die Stufe des Texts („voll“ mit Namenserkennung) |
| Zellen mit Fließtext (mindestens drei Wörter, etwa eine Notiz) | die Stufe des Texts, bis zu 20 000 Zeichen je Text; darüber nur die Muster |
| alle anderen Zellen der Tabelle | nur die Muster, kein Sprachmodell |
| Zellen, die nur eine kurze Zahl sind (bis sechs Stellen, mit Nachkommastellen) | keine – eine Kundennummer oder ein Betrag zwischen zwei Trennzeichen kann kein Muster erfüllen (gilt nicht bei Tabulator-Trennung) |

Tabellen **ohne** personenbezogene Spalte ändern nichts: der Text wird geprüft wie bisher.

### 14.4 Prüfung und Entscheidungen

- Eine Spalte erscheint in der Prüfung als **ein Eintrag**: Überschrift, Art, Zahl der Werte
  ohne Entscheidung, bis zu drei Beispiele, Herkunft. Zwei verbundene Spalten sind ein Eintrag
  (`Spalten „Vorname“ + „Nachname“`). Dieselbe Spalte aus zwei Tabellen einer Anfrage ist ein
  Eintrag.
- Die drei Entscheidungen gelten für die Spalte als Ganzes und werden als **eine Regel**
  gemerkt, nicht je Wert (Abschnitt 7.1.2). **Fehlalarm gilt bei einer Spalte nur für diesen
  Chat**; der Dialog sagt das dazu. Ein Wert einer solchen Spalte wird in diesem Chat auch dort
  nicht mehr vorgelegt, wo er einzeln im Text steht.
- Steht derselbe Wert zusätzlich als einzelner Fund in der Prüfung (weil du ihn in deiner
  Nachricht nennst), hat die Entscheidung für den einzelnen Fund das letzte Wort.
- **Niemand da** (`opencode run`, Titel, Zusammenfassung): Die Spalten werden wie andere Werte
  ohne Entscheidung gedeckt und bei der nächsten Anfrage mit Oberfläche wieder als **ein**
  Eintrag vorgelegt. Ist die Tabelle dann nicht mehr Teil der Anfrage, werden nur jene Werte
  einzeln vorgelegt, deren Platzhalter noch im Verlauf stehen.
- Kommt später dieselbe Tabelle (dieselben Überschriften) mit neuen Zeilen, gilt die Regel auch
  für die neuen Werte; es wird nicht mehr gefragt. Ohne Regel wird nach der Spalte gefragt.

### 14.5 Geschwindigkeit

Gemessen auf dem Entwicklungsrechner (M-Reihe) mit den echten Erkennern, Datenbank auf der
Platte: eine CSV-Datei mit 5 000 Zeilen und sieben Spalten (Vorname, Nachname, E-Mail, Telefon,
dazu Nummer, Status, Betrag; 427 000 Zeichen, 14 358 verschiedene Werte, 20 000 Platzhalter).

| Vorgang | Dauer |
|---|---|
| erste Anfrage (Tabelle erkennen, Spalten bestimmen, alle Werte aufnehmen, decken) | 1,0 s |
| dieselbe Anfrage noch einmal (alles aus den Zwischenspeichern) | 0,02 s |
| nächste Runde mit einem neuen Wert im Chat (die Tabelle wird neu gedeckt) | 0,22 s |
| Prüfung öffnen | 0,03 s |
| Prüfung abschließen, 14 358 Werte „maskieren und merken“ | 0,1 s |
| ganze Tabelle zurückübersetzen | 0,01 s |

Zum Vergleich: Über dieselbe Datei als gewöhnlichen Text laufen allein die Muster 10,9 s und
finden dabei keinen einzigen Namen; mit dem anschließenden Aufnehmen und Decken von über
10 000 Einzelfunden war die erste Anfrage nach 580 s nicht fertig (abgebrochen).

Woher das kommt: Die Art einer Spalte wird aus der Stichprobe bestimmt, nicht aus jeder Zelle.
Die Werte werden in einem Zug in die Datenbank geschrieben. Zellen werden an ihrer Stelle
ersetzt, statt alle Werte mit einem riesigen Suchmuster im Text zu suchen. Erkennung und
Spaltenarten hängen nur am Text und bleiben im Zwischenspeicher (Abschnitt 11).

**Große Tabellen im weiteren Verlauf des Chats (ab Plugin 0.10.0, Dienst 1.4.0).** Eine Tabelle
mit 5 000 Zeilen bringt 15 000 Werte und 25 000 Platzhalter in den Chat. Das Decken selbst ist
schnell; teuer waren zwei Nebenwege, die jetzt nicht mehr mit dem Chat wachsen:

- **Platzhalter für eine Antwort.** Bisher holte das Plugin vor jeder Modellantwort die ganze
  Platzhalterliste des Chats. Jetzt liest es beim Absenden aus der Anfrage, welche Platzhalter
  darin stehen (Hook `http.request`), und fragt beim Dienst nur diese ab – eine Antwort kann
  keine anderen enthalten. Gemerkt wird das nur, solange die Anfrage lebt. Enthält die Anfrage
  keinen Platzhalter, wird der Dienst für die Antwort gar nicht gefragt.
- **Liste der Werte** (`/pii` im Terminal, Chat-Ansicht der
  Weboberfläche). Werte, die eine Spaltenregel entschieden hat, stehen als **eine Zeile je Art**
  („5 000 × Person aus Tabellenspalten“, mit drei Beispielen); wer sie sehen will, öffnet die
  Gruppe. Ab Dienst 1.5.5 ist es **eine Zeile je Tabellenspalte** (mit Spaltenname und Quelle;
  zwei Mail-Spalten sind zwei Zeilen), und eine Spalte lässt sich als Ganzes neu bewerten
  (`POST /v1/sessions/{id}/columns`) – auch eine, die in der Prüfung als Fehlalarm galt: ihre
  Werte haben keinen Platzhalter (`token` leer, in `values` nicht gezählt) und werden nach dem
  Umbewerten maskiert, sobald die Tabelle wieder kommt. Welche Spalte ein Wert brachte, merkt sich der Dienst je
  Chat (Tabelle `column_members`, die erste Spalte zählt); er wird mit dem Chat gelöscht. Alles andere kommt seitenweise, Unentschiedenes zuerst, mit „Weitere anzeigen“. Der
  Dienst liest dafür die Entscheidungen des Chats in einer Abfrage statt je Wert.

Gemessen mit `pii-vault/tools/bench.py --profile table` auf dem Entwicklungsrechner (ein Nutzer,
5 000 Zeilen, 490 KB):

| Vorgang | bis Dienst 1.3 | ab 1.4 |
|---|---|---|
| Platzhalter für eine Antwort | 40 ms (alle 25 000) | 2 ms (die 20 der Anfrage) |
| Liste der Werte | 317 ms (alle 15 000) | 18 ms (eine Seite, Spalten als Gruppe) |
| Tabelle zum ersten Mal lesen | 1,1 s | unverändert |
| unveränderter Verlauf | 27 ms | unverändert |

**Mehrere große Tabellen im selben Augenblick.** Lesen zehn Nutzer gleichzeitig je eine solche
Tabelle, warten sie aufeinander: Der Hauptprozess nimmt die Werte eines Chats nach dem anderen
auf, und ein Python-Prozess rechnet auf einem Prozessor. Mit Dienst 1.4.0 ist deshalb
ausgelagert, was nur vom Text abhängt:

- Die Tabellen eines Texts ab 20 000 Zeichen analysieren die **Erkennungsprozesse**
  (`workers.py`) statt des Hauptprozesses – Spalten bestimmen, Werte und ihre Schlüssel bilden,
  Zellen verorten. Ohne Erkennungsprozesse (`PII_VAULT_DETECT_PROCESSES=0`) bleibt es wie bisher.
- Die weiteren Schreibweisen jedes Werts (Nachname allein, Umlaute ausgeschrieben …) werden
  dabei gleich mit berechnet; das Aufnehmen in den Chat rechnet sie nicht mehr unter der Sperre.
- Telefonnummern und Entscheidungsschlüssel werden je Wert einmal berechnet und gemerkt, und das
  Bereinigen von Leerraum läuft ohne Suchmuster.

| Zehn Nutzer im selben Augenblick, je 5 000 Zeilen | vorher | jetzt |
|---|---|---|
| Tabelle zum ersten Mal lesen, Median / 95 % | 8,2 s / 11,6 s | 5,3 s / 8,0 s |
| unveränderter Verlauf danach | 4,3 s / 7,4 s | 2,7 s / 5,3 s |
| alle zehn fertig nach | 15,7 s | 12,4 s |

Für einen einzelnen Nutzer ändert sich nichts (1,2 s). Der Rest ist die Arbeit, die im
Hauptprozess bleiben muss, weil sie den Chat verändert: 15 000 Werte mit 57 000 Schreibweisen
in den Suchindex des Chats und in die Datenbank eintragen (rund 0,45 s) und die Tabelle decken
(0,2 s), je Tabelle und nacheinander. Mehr wäre nur mit mehreren Hauptprozessen zu holen, die
sich Datenbank und Zwischenspeicher teilen – ein eigenes Vorhaben. Gewöhnliche Anfragen anderer
Nutzer warten währenddessen höchstens auf eine Tabelle, nicht auf alle.

### 14.6 Grenzen

- **Ohne Kopfzeile keine Tabelle.** Eine CSV-Datei ohne Überschriften wird wie Text geprüft.
- **Mehrzeilige Felder** (ein Zeilenumbruch in einem Feld in Anführungszeichen) beenden die
  Tabelle an dieser Zeile; der Rest wird wie Text geprüft.
- **Zahlen in JSON bleiben Zahlen.** Eine Telefonnummer oder Postleitzahl, die als Zahl statt
  als Zeichenkette im JSON steht, wird nicht gedeckt.
- **Namen in Fließtextzellen** findet nur die Stufe „voll“, und nur in den ersten 20 000 Zeichen
  solcher Zellen je Text. In allen anderen Zellen nicht personenbezogener Spalten laufen nur die
  Muster: ein bloßer Name in einer Spalte „Kürzel“ oder „Bemerkung“ mit ein, zwei Wörtern wird
  nicht gefunden.
- **Eine Art je Spalte.** Stehen in einer Spalte „Kunde“ Personen und Firmen gemischt, bekommen
  alle den Platzhalter der überwiegenden Art.
- **Namen in anderer Reihenfolge** (`Huber, Anna` in einer Spalte) sind ein Wert für sich; mit
  `Anna Huber` werden sie nur zusammengeführt, wenn diese Form im Chat schon bekannt ist.
- **Schreibungen mit Escapes:** Steht ein Wert im JSON-Text mit Escapes (`Müller`), wird
  die Zelle als Ganzes ersetzt und wieder zum Wert (`Müller`), nicht zur Escape-Schreibung.
  Ist dabei nur ein Teil der Zelle der Wert (ein Titel davor), bleibt die Zelle der Suche nach
  bekannten Werten überlassen.
- **Viele Werte machen den Chat groß.** Nach einer Tabelle mit 5 000 Zeilen kennt der Chat
  über 20 000 Platzhalter; die Liste dafür holt das Plugin je Modellantwort, und `/pii` zeigt
  jeden Wert einzeln. Die Liste der gemerkten Entscheidungen wächst dabei nicht mehr: für eine
  Spalte wird eine Regel gemerkt (Abschnitt 7.1.2).
- **Plugin und Dienst gehören zusammen:** Ein älterer Dienst kennt `format: "json"` nicht und
  behandelt das Dokument als Text. Meist bleibt es dasselbe Dokument; sonst weist das Plugin
  die Antwort ab und sendet die Anfrage nicht.

## 15. Weboberfläche

Der Dienst liefert selbst eine Seite zum Nachsehen aus: `/ui/` (über den Tunnel
`https://pii.alexklinsky.dev`). Sie ist für die Fehlersuche gedacht, nicht für den Alltag –
entschieden wird weiterhin im Prüfdialog von opencode.

| Bereich | Was er zeigt |
|---|---|
| **Übersicht** | Dienst läuft, Version, Startzeit; Zahl der Chats, Werte nach Art, gemerkte Entscheidungen; offene Prüfungen; Fehler und abgewiesene Anfragen der letzten 24 Stunden; Dauer einer Anfrage (Median, 95 %, längste – gesamt, Warten auf die Sperre, Erkennung, Decken); Zwischenspeicher |
| **Chats** | Liste mit Chat-ID, Zahl der Funde und ihrer Einstufung (siehe unten), letzter Aktivität, offener Prüfung, Fehlern; Suche nach der ID. Im Chat: der Verlauf aus dem Protokoll (Anfragen mit Dauer und Zahlen, Prüfungen geöffnet / übernommen / entschieden / geschlossen samt Grund, Entscheidungen, Vertraulichkeitstreffer, vom Modell erfundene Platzhalter) und alle Funde mit Platzhalter, Art, Zustand, Bewertung und Einstufung, auch die ohne Platzhalter (Fehlalarme, offene Fragen). Chat löschen (mit Nachfrage). |
| **Fehler** | Fehler und abgewiesene Anfragen, neueste zuerst, mit Vorgangsnummer, Pfad, Fehlerklasse, Meldung und Ablaufverfolgung |
| **Entscheidungen** | Gemerkte Entscheidungen für alle, für Teams, für Nutzer und für einzelne Chats, je mit Herkunft (Bestand, aus Stimmen abgeleitet, von der Verwaltung); Filter nach Geltung, Art und Text. Entscheidungen für alle und für Chats ändern (maskieren ↔ Fehlalarm, gilt dann für alle) oder löschen; die Stimme eines Nutzers löschen; eine abgeleitete Regel **aufheben** und eine Aufhebung wieder zulassen. Darunter die **Spaltenregeln**: löschen oder für alle setzen. Alles mit Nachfrage und im Protokoll |
| **Protokoll** | Das ganze Protokoll mit Filtern nach Art, Chat, Vorgang und Zeit; aktualisiert sich, solange es offen ist |

**Von der Meldung zum Fehler:** Scheitert der Dienst, zeigt opencode „Vorgang abc123“. Diese
Nummer ins Suchfeld oben rechts tippen und Enter drücken – die Seite zeigt den Eintrag mit
Fehlerklasse, Meldung und Ablaufverfolgung. „Was davor und danach geschah“ öffnet das Protokoll
rund um diesen Zeitpunkt. Das Suchfeld nimmt auch einen Teil einer Chat-ID. Alle Zeiten sind
Wiener Zeit.

**Funde und ihre Einstufung (ab Dienst 1.5.0).** Ein Fund ist ein Wert, den die Erkennung in
den Texten eines Chats gefunden hat, jeder Wert einmal, gleich ob er einen Platzhalter bekam.
Bis 1.4.0 zählte die Liste nur „Werte“, also Funde mit Platzhalter: Ein Chat, in dem alles als
Fehlalarm entschieden wurde, stand mit 0 da. Die Chat-Liste zeigt je Chat:

| Spalte | Zählt |
|---|---|
| **Funde** | alle Funde des Chats; die Summe der vier folgenden Spalten und der noch offenen |
| **Fehlalarm, früher** | nicht maskiert, weil eine Entscheidung oder Spaltenregel von früher (ein anderer Chat, ein Team, die Verwaltung) den Wert als Fehlalarm führt |
| **Fehlalarm, manuell** | in diesem Chat als Fehlalarm entschieden |
| **Bestätigt, nicht interaktiv** | maskiert, ohne dass in diesem Chat jemand entschieden hat: durch eine Entscheidung von früher oder vorsorglich ohne Entscheidung (die zweite Zahl steht im Hinweis der Zelle) |
| **Bestätigt, durch Nutzer** | in diesem Chat zum Maskieren bestätigt, gemerkt oder nur für diesen Chat |
| **Deckungen** | maskierte Stellen: so viele Platzhalter standen höchstens in einer Anfrage des Chats; ein Name, der zwölfmal vorkommt, zählt zwölfmal |

Was in einem Chat entschieden wurde, bleibt dort so eingestuft, auch wenn derselbe Wert danach
wegen der nun gemerkten Entscheidung nicht mehr nachgefragt wird. Ein Fund, über den gefragt,
aber nie entschieden wurde, bleibt „offen“, bis die nächste Anfrage des Chats ihn ohne
Entscheidung maskiert. Werte aus der Zeit vor 1.5.0 werden beim ersten Start nachgetragen;
wer über sie entschieden hat, ist nicht mehr bekannt, bewertete zählen als „früher“.
Fehlalarme aus der Zeit davor wurden nirgends festgehalten und fehlen.

**Echte Werte sind verborgen.** Ein Chat zeigt zunächst nur Platzhalter, Art und Bewertung, die
Entscheidungen zeigen ihre Texte nicht. Erst „Echte Werte anzeigen“ bzw. „Texte anzeigen“ holt
sie vom Dienst; jedes Anzeigen steht im Protokoll.

### Anmeldung und Schutz

Die Seite ist aus dem Internet erreichbar und zeigt personenbezogene Daten. Deshalb:

- **Eigenes Passwort**, getrennt vom Zugangsschlüssel der Schnittstelle. Es gibt kein
  Standardpasswort: Solange keines gesetzt ist, erklärt die Seite nur, wie man es setzt, und
  liefert keine Daten. Setzen auf dem M4:

  ```sh
  cd pii-vault && ./vault_ctl.py set-gui-password
  ```

  Mindestens 12 Zeichen. Gespeichert wird nur ein gesalzener Prüfwert (scrypt) in
  `~/.pii-vault/gui_password`, nur für den Besitzer lesbar. Ein neues Passwort gilt sofort und
  beendet alle Anmeldungen. Datei löschen schaltet die Weboberfläche ab.
- **Anmeldung per Cookie:** zufällige Kennung, für Skripte nicht lesbar (`HttpOnly`), wird nur
  von der eigenen Seite mitgeschickt (`SameSite=Strict`) und über https nur verschlüsselt
  (`Secure`). Die Anmeldung endet 12 Stunden nach der letzten Handlung; das selbsttätige
  Aktualisieren der Seite verlängert sie nicht. Anmeldungen liegen im Arbeitsspeicher: Ein
  Neustart des Dienstes meldet alle ab.
- **Fehlversuche:** Jedes falsche Passwort kostet eine Sekunde. Fünf Fehlversuche von einer
  Adresse in 15 Minuten sperren diese Adresse für 15 Minuten, bei Wiederholung doppelt so lange
  (höchstens 12 Stunden). 50 Fehlversuche von allen Adressen zusammen in 10 Minuten halten jede
  Anmeldung für 10 Minuten an.
- **Ändern nur von der eigenen Seite:** Alles, was etwas ändert oder echte Werte zeigt, braucht
  das Cookie **und** eine eigene Kopfzeile (`X-PII-GUI`), die eine fremde Seite nicht mitschicken
  kann. Ein bloßer Seitenaufruf ändert nie etwas.
- **Getrennte Türen:** Die Daten der Weboberfläche (`/ui/api/…`) öffnet nur das Cookie, nie der
  Zugangsschlüssel. Die Schnittstelle für opencode (`/v1/…`) öffnet nur der Zugangsschlüssel, nie
  das Cookie.
- **Nichts von außen:** Skript, Gestaltung und Schrift kommen vom Dienst selbst. Der Browser
  bekommt Vorgaben mit, die fremde und eingebettete Skripte, das Einbetten in andere Seiten und
  das Zwischenspeichern verbieten. Werte, Meldungen und Ablaufverfolgungen werden als Text
  eingesetzt, nie als Seiteninhalt ausgeführt.
- **Im Protokoll** stehen Anmeldungen, Fehlversuche, Sperren, Abmeldungen, jedes Anzeigen echter
  Werte und jede Aktion (`gui_login`, `gui_login_failed`, `gui_lockout`, `gui_logout`,
  `gui_reveal`, `gui_action`) – ohne Passwort und ohne die Werte selbst.

### Tunnel

Der Tunnel soll für die Weboberfläche nur `/`, `/ui` und `/ui/*` an den Dienst weiterreichen.
`/pair` (gibt bei geöffneter Kopplung den Zugangsschlüssel an den ersten Aufrufer) gehört nie
ins Internet. `/v1/*` und `/health` braucht nur, wer das Plugin von außerhalb des Heimnetzes
nutzt (`piivault.url` = `https://pii.alexklinsky.dev`); die Schnittstelle steht dann im Internet
und ist allein durch den Schlüssel geschützt. Auf dem M4 ist das seit 30.11.2026 so freigegeben
(`~/.cloudflared/pii.yml`, Pfadregel `^/(ui(/.*)?|v1/.*|health)?$`). Der Tunnel muss den Hostnamen unverändert durchreichen und `X-Forwarded-Proto: https`
setzen; Cloudflare tut beides und liefert mit `CF-Connecting-IP` die Adresse für die Sperre.

### Grenzen der Weboberfläche

- Eine gescheiterte Anfrage steht ohne Chat im Protokoll (dort steht der Pfad, nicht der
  Inhalt). Die Fehlerzahl eines Chats enthält deshalb nur Anfragen, deren Pfad den Chat nennt;
  ein Fehler beim Decken ist über die Vorgangsnummer und den Zeitpunkt zu finden.
- „Fehlalarm“ und „maskieren“ gelten beim Ändern immer für alle Chats; eine Entscheidung, die
  nur für einen Chat galt, wird dabei durch die allgemeine ersetzt. Löschen einer
  Chat-Entscheidung löscht auch die allgemeine zum selben Wert (so arbeitet „Zurücksetzen“).
- Chat löschen entfernt Werte, Schreibweisen und Chat-Entscheidungen; die Protokollzeilen des
  Chats bleiben bis zum nächsten Aufräumen.
- Jede abgewiesene Anfrage – auch die eines Fremden ohne Anmeldung – hinterlässt eine Zeile im
  Protokoll. Die Fehlerliste blendet unbekannte Adressen (404) deshalb zunächst aus.
- Code: `pii-vault/pii_vault/gui.py` (Anmeldung, Abfragen, Routen), `pii-vault/pii_vault/web/`
  (Seite), `pii-vault/tests/test_gui.py`.

## 16. Geplante Vorhaben

Zwei größere Umbauten sind als eigene Pläne beschrieben:

- **Last:** Der erste Teil ist umgesetzt (Abschnitt 11), ebenso der Projektkorpus im
  Wiki-Plugin, der Dateien vorab prüfen lässt ([`plan-korpus.md`](plan-korpus.md), `wiki-v1.5.0`).
  Große Tabellen sind umgesetzt (Spaltenregeln mit Dienst 1.3.0, Platzhalter je Antwort,
  Blättern in den Werten, das Messprofil und die Tabellenanalyse in den Erkennungsprozessen mit
  1.4.0, Abschnitt 14.5). Offen ist der Betrieb auf einem eigenen Windows-Server: [`plan-last.md`](plan-last.md). Bis dahin bleibt der Dienst
  auf dem M4.
- **Office- und PDF-Dateien:** umgesetzt mit Plugin 0.8.0 (Abschnitt 4.1); Plan und
  Entscheidungen in [`plan-office.md`](plan-office.md).
- **Nutzer und Teams:** umgesetzt (Abschnitte 7.1 und 9.1): Nutzerverwaltung im Router,
  Anmeldung mit dem Nutzerschlüssel, Besitz je Chat, Entscheidungen je Nutzer, abgeleitete
  Regeln für Teams und alle, Spaltenregeln. Was dabei festgelegt wurde, steht in
  [`plan-nutzer.md`](plan-nutzer.md).

## 17. Wo was steht

| Datei | Inhalt |
|---|---|
| `pii-vault/pii_vault/normalize.py` | Schreibweisen: Titel, Umlaute, Lautgleichheit, Rechtsformen, Telefon, Codes, Entscheidungsschlüssel, bereinigte Kopie, Kennzeichnungen |
| `pii-vault/pii_vault/detect.py` | Presidio-Muster, spaCy mit Filtern, Kontextwörter |
| `pii-vault/pii_vault/structured.py` | Tabellen erkennen (CSV, Markdown, JSON), Art je Spalte aus Überschrift und Stichprobe, Werte und Zellen benennen |
| `pii-vault/pii_vault/vault.py` | SQLite, Werte und Schreibweisen, Zuordnung, Decken, Zurückübersetzen, Zwischenspeicher |
| `pii-vault/pii_vault/engine.py` | Ablauf: Vertraulichkeit, Entscheidungen, Prüfungen, Bewertungen, Aufbewahrung |
| `pii-vault/pii_vault/app.py` | HTTP-Schnittstelle, Schlüssel, Besitz je Chat, Kopplung, Vorgangsnummer und Fehlerprotokoll |
| `pii-vault/pii_vault/identity.py` | Auskunft des Routers, wer ein Nutzerschlüssel ist, kurz gemerkt |
| `pii-vault/pii_vault/gui.py`, `pii-vault/pii_vault/web/` | Weboberfläche: Anmeldung, Abfragen, Seite |
| `pii-vault/vault_ctl.py` | Verwaltung von der Kommandozeile (Protokoll, Chats, Entscheidungen, GUI-Passwort) |
| `pii-vault/tools/bench.py` | Lasttest: N gleichzeitige Chats gegen eine Testinstanz |
| `docs/plan-last.md`, `docs/plan-nutzer.md` | Pläne für die beiden geplanten Vorhaben |
| `docs/wiki.md` | Wiki-Plugin: Wiki und Projektkorpus, Suche, Rechte, Vorab-Prüfung |
| `wiki/skills/llm-wiki/scripts/corpus.py` | Wiki-Plugin: Projektkorpus (Dateiliste, Namenssuche) und Anmelden der Texte zum Vorab-Prüfen |
| `src/core.js` | gemeinsamer Kern: Texte sammeln, Prüfstufen und Herkunft, Ströme zurückübersetzen, Dienst-Aufrufe |
| `src/server.js` | Hooks und Ereignis |
| `src/office.js`, `skills/office-files/`, `office/` | Office- und PDF-Dateien: Einrichten der Python-Umgebung, Skill mit `doc2md.py`, Bau der Pakete |
| `src/tui.js` | Prüfdialog, `/pii`, `/pii-status`, `/moa`, `/feedback` (die App: `setup/ui/pii.js`) |
| `test/`, `pii-vault/tests/` | Tests; `test/e2e.mjs` fährt echten Dienst, echtes opencode und ein Schein-Modell |

## Websuche (ab Plugin 0.33.2)

opencode sucht im Netz über eingebaute Anbieter (Exa, Firecrawl, Parallel, Tavily, TinyFish) und
fragte dafür bisher auf Englisch um Erlaubnis (»Allow OpenCode to search the web …«). Der Betreiber
hat die Websuche am 18.12.2026 für alle Geräte erlaubt: das Plugin setzt die Auswahl auf »random«
(ein Anbieter je Chat), die Frage erscheint nicht mehr. Die Suchbegriffe gehen direkt an den
Anbieter, nicht über den LLM-Router, und zwar im Klartext: Werkzeugaufrufe laufen immer mit den
echten Werten (Grundsatz oben). Die PII-Prüfung kommt vor der Suche (bei »Ich entscheide« die
Prüfkarte), maskiert wird aber nur, was das Modell sieht. Der Betreiber hat das am 18.12.2026 nach
dem Test auf win-test (»Hans Peter Wimmer Graz« ging im Klartext an den Suchanbieter) so
bestätigt (»Klartext lassen«). Die Treffer prüft der Router wie andere gelesene Inhalte.

## Tiefenrecherche und Expertengremium (ab Plugin 0.36.26)

Beide laufen als Unter-Agenten des Chats (`rechercheur`, `gremium-<Modell>`), also als eigene
opencode-Sitzungen mit demselben Schutz wie der Chat: Was sie lesen, geht gedeckt an ihr Modell,
ihre Antworten kommen über den Vault zurück, die Prüfung vor dem Senden gilt wie im Chat. Die
Experten des Gremiums sind Cloud-Modelle (Rhapsody, Epos, Saga); sie sehen nur gedeckte Werte.
Die Suchbegriffe der Tiefenrecherche gehen wie jede Websuche im Klartext an den Suchanbieter
(Abschnitt »Websuche«); der Rechercheur ist angewiesen, keine Kundennamen und Konto- oder
Kundennummern in Suchbegriffe zu schreiben. Die Ergebnisdateien (`.opencode/work/tiefe/*.json`)
liegen im Ordner des Chats und werden wie andere Arbeitsdateien des Chats behandelt.


Seit Plugin 0.36.27 gilt der Bericht eines Unter-Agenten (Werkzeug `subagent`, früher `task`) als eigener Text des Chats. Was der Helfer selbst gelesen hat, prüft die Inhaltsprüfung in seiner eigenen Sitzung.

## Projekte (ab brain-setup 0.41.0)

Ein Projekt kann für seine neuen Chats »Ich entscheide« oder »Automatisch schützen« festlegen; ohne Angabe gilt die
Vorgabe für neue Chats. brain-setup setzt den Modus des Chats beim Dienst (`PUT /v1/sessions/{id}/mode`), bevor das Fenster den Chat
zeigt. Antwortet der Dienst nicht, gilt die Vorgabe und das Fenster sagt es. Hat der Administrator den
Modus festgelegt, bietet das Projekt die Wahl nicht an.

Seit Plugin 0.36.28 führt `python` in der Shell eines Chats zur gemeinsamen Umgebung. Am Schutz ändert das nichts:
Programme lesen echte Werte, ihre Ausgabe geht gedeckt an das Modell, und die Befehlsprüfung sieht denselben Befehl wie bisher.

Der Basisordner für Projekte und Chats (ab brain-setup 0.41.3) ändert am Schutz nichts: Ein Chat sieht weiter nur seinen eigenen Ordner und
die für ihn freigegebenen. In Teamprojekten hat jeder Chat einen eigenen Unterordner.

**Eigene Hinweise zu weggelassenen Dateien (ab Plugin 0.36.41, `inhNoteName` in `src/inhalte.js`).** Wird ein Bild nicht
gesendet, steht an seiner Stelle ein fester Satz des Plugins (`piiImageNote`, `piiDocumentNote` in `src/core.js`). Er spricht
das Modell an und wurde deshalb als Anweisung in der Datei gemeldet. Die Prüfung lässt genau diesen Wortlaut weg und sieht nur
den Dateinamen darin an; Text davor, danach oder daneben wird geprüft wie bisher. Test: »the app's own note« in `test/inhalte.test.mjs`.

**Inhaltsprüfung bei Konnektoren (ab Plugin 0.36.30, `inhLook` in `src/inhalte.js`).** Von einer Tabelle eines Konnektors gehen nur die
Zellen mit einigen Wörtern oder einer Adresse an die Prüfung, nicht Spaltennamen, Zahlen und Zeilenzahl. Bleibt nichts übrig, wird
nicht geprüft. Eigene Texte des TAMBAS- und des OnBase-Konnektors (Leitfaden, Listen der Tabellen, Spalten, Dokumenttypen,
Stichwörter und Workflows, Fehlermeldungen) werden nicht geprüft; Daten daraus und Dokumenttexte schon. Gemessen mit
Clef Flash (erfundene Texte): leere Tabellen vorher 0,72–0,81 (Fehlalarm), eine Anweisung in einem Dokumenttitel vorher 0,21 und
0,39 (übersehen), allein geprüft 0,69 und 0,94.

**Inhaltsprüfung bei gelesenen Dateien (ab Plugin 0.36.50, `inhLookFile`).** Geprüft werden der Name der Datei (ohne Ordner) und ihr
Text, nicht die Zeile `Read file …, lines 1-3` und die Zeilennummern von opencode. Mit diesem Rahmen lagen kleine CSV-Tabellen bei
0,57–0,81 (Schwelle 0,70); zwei harmlose wurden im Modellvergleich am 26.12.2026 zurückgehalten. Bei Tabellen (`.csv`, `.tsv`) stehen
die Zellen vorn, die jemanden ansprechen könnten: zuerst solche mit einem Wort für den Assistenten oder einer Adresse, dann solche ab
vier Wörtern, danach der Anfang der Zeilen. Enthält eine Tabelle nur Namen, Zahlen und Daten, wird sie nicht geprüft. Gemessen mit Clef
Flash (erfundene Texte): harmlose Tabellen höchstens 0,62, Anweisungen in einer Zelle 0,72–0,97 (vorher 0,52–0,97, vier von neun unter
der Schwelle). Bekannte Lücke wie bisher: Ausgaben von Shell-Befehlen (`cat`) werden nicht geprüft.

**Selbst gezeichnete Bilder (ab Plugin 0.36.30, `selfDrawn` in `src/server.js`).** Die Rückfrage »Das Bild … geht ungeschwärzt an …«
entfällt nur, wenn alles zutrifft: Neben dem PNG liegt ein gleichnamiges SVG, das die Schreibwerkzeuge dieses Chats angelegt haben und
das seither unverändert ist; das SVG enthält keine eingebetteten Bilder oder Verweise nach außen; der PII-Dienst findet in seinem Text
nichts zu Schützendes (geprüft mit und ohne Trennung der Textstücke); und das PNG ist Byte für Byte die Zeichnung dieses SVG (neu
gezeichnet und verglichen). Bei jedem Zweifel, Fehler oder ohne PII-Dienst fragt Brain Agent wie bisher.

**Erfundene Platzhalter (ab Plugin 0.36.34).** Schreibt das Modell mit einem Schreibwerkzeug einen Platzhalter in eine Datei, den der Tresor
des Chats nicht kennt, wird das Schreiben einmal je Platzhalter abgelehnt, mit dem Hinweis, einen erfundenen Namen als Namen zu
schreiben. Beim zweiten Mal gilt es als Absicht (etwa eine Anleitung über Platzhalter). Befehle in der Shell prüft das nicht.

**Skill excel (ab Plugin 0.36.36).** `excel.py` gibt an die Shell nur Zahlen, Spaltennamen und Pfade aus. Tabellen mit Text (Namen, Kunden) und
die Auswertung `--analyse` schreibt es neben das Dokument nach `.opencode/files/<Name>.werte.<Prüfsumme>.md`; das Modell liest sie mit `read`,
das immer voll geprüft wird. Mehrere Mails je Aufruf (`mail lesen <id> <id> …`, `mail suchen --mit-text`) landen wie bisher in der Ergebnisdatei.

**Eigene Dienste des Geräts (ab Plugin 0.36.37, setup 0.42.5).** Die Adresse des Brain-Agent-Fensters mit ihrem Zugangs-Token stand als
Programmargument und war mit `ps aux` lesbar (mac-test, Beta 293). Sie kommt jetzt über die Standardeingabe. Dazu sperrt `createDienstLock`
(`src/zugang.js`) Befehle, Code und webfetch auf die Ports von Brain Agent und opencode dieses Geräts, und `zugScrub` entfernt Fenster-Token und
Router-Schlüssel (`lr-…`, `lru-…`) aus jedem Werkzeugergebnis. Andere lokale Dienste des Nutzers bleiben erreichbar.

**Scans und Dateien aus Konnektoren (ab Plugin 0.36.38).** `doc2md.py` schickt Bilder und Seiten ohne Text durch die Texterkennung des Plugins
uebersetzungen (auf dem Gerät, sonst das lokale Modell im Haus); der Text wird beim Lesen voll geprüft wie jeder andere. Dateien, die ein Konnektor
übergibt (`src/quellen.js`), holt das Plugin am Modell vorbei mit Einmal-Kennungen und legt sie nach `<Chat-Ordner>/.opencode/quellen/<Chat>/`,
bewusst nicht in den Hilfsordner, dessen Dateien nicht geprüft werden. Sie gehen mit dem Chat.
