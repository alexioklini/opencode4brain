# Lastmessung brain-mail (großes Postfach, großer Kalender)

Seit 12.12.2026 auch der Abnahme-Bereich **`last`** (»Mail und Kalender unter Last«, `abnahme/last/`,
`abnahme/README.md`): je Schritt der Tabelle unten ein Fall, Median ≤ 2 s und die Treffer in
Klammern, ohne Lastdaten übersprungen; Lauf mit `abnahme.py --fall last/<id> --bericht`, Ergebnis im
Router. `messen.py` bleibt für die ausführliche Messung (CPU, Speicher, JSON-Datei).

Eine Messung: wie schnell brain-mail mit **20 000 Mails** und **2 000 Terminen**
(davon 100 Serien) antwortet. Alles erfunden (`daten.py`, fester Zufallswert, Absender nur
`@example.com`, jeder Betreff mit `[ABN-MK]`), auf beiden Test-VMs gleich. Die Daten bleiben für
Nachmessungen liegen.

## Wo die Daten liegen – getrennt von der Abnahme

| | Mails | Termine | Warum die Abnahme sie nicht sieht |
|---|---|---|---|
| win-test | Ordner `Brain-Last` im **eigenen Outlook-Profil `Brain-Last`** (nur Outlook-Datendatei `.pst`, kein Konto, nichts wird synchronisiert) | Standardkalender dieses Profils | Die Abnahme läuft im Standardprofil `Brain-Abnahme` (outlook.com); brain-mail liest das Profil, mit dem Outlook gerade läuft |
| mac-test | lokales Postfach `Brain-Last` (»Auf meinem Mac«) | Kalender `Brain-Last` (lokal), 15.06.2026–13.06.2027 | Testsperre der Abnahme = Ordner `Brain-Abnahme`; Abnahme-Termine liegen im März 2031; `mac.js` fasst nur `Brain-Abnahme*`/`ABN-Import*` an |

Mac: das leere `Importiert/Brain-Last-Import` bleibt stehen (Mail löscht per Skript nichts).
Windows: das Profil `Brain-Last` ist nie das Standardprofil; nach der Messung Outlook schließen und
normal starten (Standardprofil `Brain-Abnahme`), sonst findet die Abnahme ihre Daten nicht.

## Anlegen (einmal; Dauer gemessen am 12.12.2026)

Dateien nach `C:\Users\Public\abn-last` bzw. `/Users/Shared/abn-last` und nach
`~/abnahme/mail-kalender/last/` im Gast; Python des Bereichs (uebersetzungen-venv), nie `/usr/bin/python3`.

- **win-test** (≈ 10 min): `python daten.py tsv C:\Users\Public\abn-last`; Outlook schließen;
  Profil anlegen und starten mit `OUTLOOK.EXE /PIM Brain-Last` (als geplante Aufgabe mit `/it`, damit
  Outlook den Auftrag überlebt); dann
  `outlook-last.ps1 -Aktion pruefen` (bricht ab, wenn nicht Profil `Brain-Last` mit `.pst`),
  `-Aktion mails` (20 000 in 572 s, PST 114 MB), `-Aktion termine` (2 000 in 24 s). `-Aktion leeren`
  entfernt alles.
- **mac-test** (≈ 2 min): `python daten.py mbox /Users/Shared/abn-last` und `… tsv …`; dann über
  Brain Setup (Zugriff wie brain-mail): `python messen.py mac kalender /Users/Shared/abn-last/last-termine.tsv`
  (EventKit, 3 s), `messen.py mac import /Users/Shared/abn-last/Brain-Last-Import.mbox` (Mail-Import, ≈ 60 s),
  `messen.py mac verschieben` (alle 20 000 in einem Apple-Event nach `Brain-Last`, 48 s),
  `messen.py mac status` (nur Zahlen), `messen.py mac kennung` (Mails Nummer einer Mail für
  `messen.py --lesen-id N`, falls keine Suche durchkommt).

## Messen

Windows zuerst Outlook mit dem Profil starten: Outlook schließen, `schtasks /run /tn BrainLastOutlook`
(`ol.cmd /profile Brain-Last`); danach zurück: Outlook schließen, `schtasks /run /tn BrainOutlookStandard`
(`ol.cmd`, Standardprofil). Beide Aufgaben sind in win-test angelegt, ohne Zeitauslöser (seit 13.12.2026; nur `schtasks /run`). Dann im Gast:

    python messen.py --laeufe 3

`messen.py` setzt für die Dauer die Testsperre auf `{"ordner": "Brain-Last", "marke": "ABN-MK"}` und
stellt danach den vorherigen Zustand her; jeder Befehl 3×, Median und Maximum, dazu die Anzahl der
Treffer (nie Betreffe oder Texte) und CPU/Speicher von Outlook bzw. Mail. Erreicht ein Befehl das
Zeitlimit von brain-mail, bleibt es bei diesem einen Lauf. Ergebnis als JSON in `abn-last/`.
Feste Daten (`--seit 2026-11-12`, Tag 20.01.2027, Woche 18.–24.01.2027, Monat Januar 2027), damit eine
Nachmessung dasselbe misst.

## Basis: brain-mail 1.1.6, 12.12.2026 (Beta 120)

Sekunden, Median / Maximum aus 3 Läufen; »150*« = Zeitlimit von brain-mail (osascript 150 s), nur ein Lauf.
In Klammern die Treffer (`mehr`: `--max` erreicht).

| Befehl | win-test (Outlook COM, Restrict) | mac-test (AppleScript / EventKit) |
|---|---|---|
| pruefen | 0,07 / 0,15 | 0,31 / 2,22 |
| mail ordner | 0,14 / 0,18 | 0,58 / 0,58 |
| suchen --text (Betreff) | 0,38 / 2,45 (3) | 150* |
| suchen --von | 0,16 / 0,27 (1) | 150* |
| suchen --betreff | 0,20 / 0,28 (5) | 150* |
| suchen ohne Treffer | 0,27 / 0,37 (0) | 150* |
| ungelesen | 0,19 / 0,21 (20, mehr) | 31,8 / 36,9 (20, mehr) |
| mail lesen | 0,05 / 0,08 | 1,37 / 2,47 |
| suchen --von, 1 Jahr | 0,30 / 0,48 (20, mehr) | 150* |
| ohne Treffer, 1 Jahr | 0,26 / 0,30 (0) | 150* |
| termine 1 Tag | 0,19 / 0,47 (14) | 0,09 / 0,13 (14) |
| termine 1 Woche | 0,70 / 0,86 (50, mehr) | 0,12 / 0,13 (50, mehr) |
| termine 1 Monat (--max 200) | 2,89 / 2,92 (200, mehr) | 0,28 / 0,29 (200, mehr) |
| frei 1 Tag | 0,38 / 0,45 (3) | 0,09 / 0,09 (3) |

GUI-Chat mit Rhapsody 4.1, gleiche Frage auf beiden VMs (»Mails von Theodor Brandauer seit Dezember 2025,
drei neueste, und Termine am 20. Januar 2027«): win-test fertig in ≈ 70 s, richtig (drei Mails, 14 Termine).
mac-test: der Kalender kam sofort, jede Mailsuche lief ins Zeitlimit; Rhapsody vermutete eine
macOS-Abfrage und suchte in immer kleineren Zeitfenstern weiter – nach 14 min keine Mails, dann kam das
Update auf Beta 121 (brain-mail 1.2.0) und hat den Lauf unterbrochen.

## Nachmessung win-test: brain-mail 1.2.0 → 1.2.2, 12.12.2026 (Beta 122–128)

Gleiche Matrix (`messen.py --laeufe 3`), Profil Brain-Last, Median / Maximum in Sekunden. `weg` (Selbsttest und
eine COM-Probe mit jedem gemessenen Filter): **tabelle** – `GetTable`/`GetArray` nehmen jede Suche, Zeilen × Spalten,
`MessageClass` `IPM.Note`; der Rückfall über `Items` greift nicht.

| Befehl | 1.1.6 (Beta 120) | 1.2.0 (Beta 122) | 1.2.2 (Beta 126) | Fall `last` (Beta 128) |
|---|---|---|---|---|
| pruefen | 0,07 / 0,15 | 0,04 / 0,09 | 0,07 / 0,12 | 0,04 |
| mail ordner | 0,14 / 0,18 | 0,14 / 0,16 | 0,10 / 0,14 | 0,11 |
| suchen --text | 0,38 / 2,45 | 0,51 / 6,14¹ | 0,30 / 0,79 | 0,41 |
| suchen --von | 0,16 / 0,27 | 0,13 / 0,37 | 0,16 / 0,27 | 0,27 |
| suchen --betreff | 0,20 / 0,28 | 0,19 / 0,41 | 0,19 / 0,38 | 0,20 |
| suchen ohne Treffer | 0,27 / 0,37 | 0,28 / 0,51 | 0,24 / 0,50 | 0,26 |
| ungelesen | 0,19 / 0,21 | 0,08 / 0,11 | 0,07 / 0,09 | 0,13 |
| mail lesen | 0,05 / 0,08 | 0,06 / 0,11 | 0,05 / 0,09 | 0,05 |
| suchen --von, 1 Jahr | 0,30 / 0,48 | 0,19 / 0,39 | 0,15 / 0,23 | 0,17 |
| ohne Treffer, 1 Jahr | 0,26 / 0,30 | 0,29 / 0,51 | 0,29 / 0,44 | 0,29 |
| termine 1 Tag | 0,19 / 0,47 | 0,21 / 0,37 | 0,18 / 0,29 | 0,21 |
| termine 1 Woche | 0,70 / 0,86 | 0,75 / 0,82 | 0,52 / 0,64 | 0,68 |
| termine 1 Monat | 2,89 / 2,92 | 3,01 / 3,18 | **1,70 / 1,84** | 1,93 (max 2,23) |
| frei 1 Tag | 0,38 / 0,45 | 0,22 / 0,23 | 0,17 / 0,20 | 0,19 |

¹ erster Lauf gleich nach dem Start von Outlook. Treffer überall wie oben. »Termine 1 Monat«: bis 1.2.0 las die
Testsperre den ganzen Monat (bis 1000 Termine, auch für `--max 10`); seit 1.2.1 nur `max`, wenn alle markiert sind
(`sperre.go`). Übrig sind rund 14 COM-Aufrufe je Termin (Start, End, EntryID, AllDayEvent, Subject, Location,
Organizer, BusyStatus, IsRecurring, Recipients.Count, GetNext); `Items.SetColumns` mit `IncludeRecurrences` lehnt
Outlook ab. Mit 1,9 s liegt der Fall knapp unter der Grenze von 2 s.

GUI-Chat mit Rhapsody 4.1, gleiche Frage: Beta 122 ≈ 35 s (drei Mails, 14 Termine; die Adresse kam als
»u003c…« – behoben in brain-mail 1.2.2, `SetEscapeHTML(false)`; »Workshop Kofler« ohne Beginn – PII-Dienst 1.7.4),
Beta 126 **24 s**, richtig (drei Mails, 14 Termine, 8 Serientermine).

