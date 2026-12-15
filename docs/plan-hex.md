# Plan: Hex als Spracherkennung in Brain Agent (Diktat, Besprechungen, Übersetzung)

Stand 15.12.2026 · **Schritte 1 und 2 umgesetzt** in brain-setup 0.31.0 (Beta 151): Hex verborgen eingerichtet, Eintrag „Besprechung mitschreiben“ unter „Neuer Chat“ mit Frage nach den Teilnehmenden. Offen: Schritt 3 (Übersetzungen) und 4 (Diktat). · Gemessen auf mac-test (macOS 27.2.1) und win-test (Windows 11 ARM64), je 4 GB RAM,
Hex 3.8.1 (anomalyco, MIT). Testsatz und Messwerkzeuge: [`abnahme/hex/`](../abnahme/hex/README.md).

**Ziel:** Hex ersetzt Whisper small als Spracherkennung. Brain Agent nutzt Hex für drei Dinge:
- **Diktat** in den Chat.
- **Besprechungs-Mitschriften**, vor allem den Systemton, also die anderen Teilnehmenden in Teams,
  Zoom usw.
- **Übersetzungen** von Ton.

Übersetzen und Verbessern laufen weiter über den heutigen Weg (Übersetzungen, PII-Prüfung, Router).
Der Benutzer sieht **kein** Fenster und kein Programm von Hex. Alles bedient er in Brain Agent.

## 1. Messergebnisse

### Systemton-Mitschrift (Hauptfrage)

Gemessen wurden 3 min 20 s deutscher Sprache (15 FLEURS-Sätze). Der Ton lief über den Systemausgang
und war damit genau der Ton, den eine Videokonferenz abspielt. Hex nahm ihn per `hex meetings record`
auf; danach lieferte `hex meetings stop` die Mitschrift. Die Fehlerquote wurde in der VM berechnet und
lokal mit Prüfsumme nachgerechnet.

| | Mac | Windows |
|---|---|---|
| Wortfehlerrate Systemton („Them“) | **7,1 %** | **7,8 %** |
| Mitschrift fertig nach Stopp | 5 s | 5 s |
| Mikrofonspur („You“) getrennt | ja, leer | ja, leer |
| Abfragen des Systems | einmal Mikrofon + einmal Bildschirm- und Systemaudioaufnahme | keine |
| Sichtbar während der Aufnahme | Zeitzähler in der Menüleiste und der orange Punkt von macOS | nichts |

Typische Fehler:
- Namen („Ahmand Versace“, „Robin Otapa“).
- Zerrissene Sätze („Transparenz. Als Sport“).
- „Städte“ statt „Stätte“.
- Unter Windows **einmal ein kyrillischer Einschub** („Форшн имбирайська“) mitten im Deutschen.
  Parakeet erkennt die Sprache selbst und lässt sich nicht auf Deutsch festlegen.

Für eine Zusammenfassung durch das Modell sind diese Fehler unkritisch. Für ein wörtliches Protokoll
muss jemand die Mitschrift durchsehen.

### Dateien umwandeln: Hex gegen heute

18 kurze Dateien und eine 3-Minuten-Datei, 226 s Ton, 328 Wörter. Heute läuft dafür `ue_sprache.py`
mit Whisper small (int8, CPU).

| | Fehlerrate gesamt | 3-min-Datei | Zeit Mac | Zeit Windows |
|---|---|---|---|---|
| heute: Whisper small | 12,8 % (Win 13,4 %) | 11,2 % (Win 9,7 %) | 117 s | 426 s |
| **Hex Parakeet v3** | **7,0 %** (beide) | **5,6 %** | **72 s** | **29 s** |

Ergebnis:
- **Fehler:** Hex macht etwa halb so viele Fehler.
- **Tempo Windows:** Hex ist 14-mal schneller. Whisper braucht dort fast doppelt so lange, wie der Ton
  dauert.
- **Tempo Mac:** Hex ist 1,6-mal schneller.
- **Bank-Sätze:** Beide sind dort schwach. Den IBAN-Satz b2 schreibt Hex mit 26 % Fehlern, Whisper mit
  44–48 %. Zahlenfolgen braucht in jedem Fall eine Nachbearbeitung durch das Modell.

### Was beim Test auffiel (wichtig für die Umsetzung)

1. **Windows: Hex lebt nur so lange wie der Prozess, der es startet.** Im Test endete Hex mit dem
   VM-Auftrag; der Modell-Download blieb als `.partial` liegen, und eine Besprechung ging verloren,
   obwohl `record` „done“ meldete. Brain Agent muss Hex deshalb **selbst und dauerhaft** starten
   (`hex app --hidden`) und vor jeder Aufnahme mit `hex status` prüfen, ob es läuft.
2. **Windows lädt zuerst ein englisches Modell** (`parakeet_unified_en`). Brain Agent muss
   `parakeet_v3` installieren und einstellen.
3. **Mac: Der erste Start zeigt das Einstellungsfenster.** `hex window hide` und `show_dock_icon false`
   blenden es aus. Die zwei Abfragen von macOS kommen beim **ersten** `meetings record`. Brain Agent
   muss sie beim Einrichten auslösen, nicht mitten in der ersten Besprechung.
4. **Mac: Der Zeitzähler in der Menüleiste** gehört zu Hex. Der orange Punkt kommt von macOS und bleibt
   immer.
5. **Modell-Download:** 739 MB. In den VMs dauerte er mehrere Minuten. Brain Agent sollte das Modell
   über das Manifest vorab laden, wie heute Whisper.
6. **Speicher:** Beide VMs mit 4 GB liefen ohne Auslagerungsprobleme.

## 2. Wie Brain Agent Hex steuert

Hex wird ein **Hintergrunddienst von Brain Agent**, genau wie heute `ue_sprache.py` oder der
PII-Dienst. Die Bedienung liegt in Brain Agent; Hex selbst bleibt unsichtbar.

| Teil | Weg |
|---|---|
| Installieren | brain-setup aus dem Manifest. Mac: `~/Applications/Hex.app`. Windows: das Installationspaket je Benutzer, ohne Administrator, still. Version und Prüfsumme im Manifest. |
| Starten | Der Brain-Agent-Dienst startet `hex app --hidden` und hält es am Leben (Neustart bei Absturz). |
| Einstellungen | `hex settings set … --json` beim Einrichten und nach jedem Update (siehe unten). |
| Modell | `hex model install parakeet_v3` beim Einrichten; Status über `hex status --json`. |
| Besprechung | `hex meetings record --title …` und `hex meetings stop`. Die laufende Mitschrift liest Brain Agent per `hex meetings show latest --json`; das Ergebnis kommt als Markdown/SRT. |
| Diktat | Lokale API von Hex (`/streams`): Brain Agent schickt den Mikrofonton, den das Fenster heute schon aufnimmt (`getUserMedia`). Hex' eigene Tastenkombination und das Einfügen in fremde Programme bleiben **aus**. |
| Dateien | `hex transcribe <datei> --model parakeet_v3`. Das ersetzt Whisper in Übersetzungen → Sprache. |

**Feste Einstellungen** (von brain-setup gesetzt, Benutzer sieht sie nicht):
- `show_dock_icon false`
- `sound_effects false`
- `meetings.enabled true`
- `meetings.default_policy never_offer`: Hex schlägt nie selbst eine Aufnahme vor; das macht Brain Agent.
- `meetings.summaries off`: Die Zusammenfassung macht Brain Agent mit PII-Prüfung, nicht Hex.
- `dictation_processing` ohne OpenCode-Umschreiben: Hex' eigener Weg zum Modell
  (`/api/experimental/generate/text`) ginge **an der PII-Prüfung vorbei** und bleibt deshalb aus.
- Updates aus. Neue Hex-Versionen kommen nur über das Manifest, nach Test in den VMs.
  - Mac: Profil-Schlüssel `DisableUpdates` und `DisableOpenCodeProcessing` in der Domäne `anomaly.hex`.
  - Windows: `HKCU\SOFTWARE\Policies\Anomaly\Hex\DisableUpdates`. Windows liest nur diesen Schlüssel.

Die offizielle Hex-OpenCode-Kopplung (`hex mcp`, Skill `hex`, `service.json`) nutzen wir **nicht**.
Sie umgeht Router und PII-Prüfung, und unser Weg über den Dienst ist vollständiger.

## 3. Was der Benutzer in Brain Agent sieht

1. **Besprechung mitschreiben:**
   - Ein Knopf startet und stoppt die Mitschrift.
   - Während der Aufnahme zeigt Brain Agent, wie lange sie läuft, und die laufende Mitschrift.
   - Danach öffnet Brain Agent einen Chat mit der Mitschrift als Anhang. „Zusammenfassen“,
     „Aufgaben herausziehen“ und „Übersetzen“ laufen als normale Chat-Anfragen über den Router mit
     PII-Prüfung.
   - Die Sprecher sind getrennt: „Ich“ (Mikrofon) und „Andere“ (Systemton).
   - Wahlweise speichert Brain Agent die Mitschrift ins Wissen.
2. **Diktieren:**
   - Das Mikrofon im Chat-Eingabefeld schreibt den Text ins Feld.
   - „Verbessern“ ist ein Knopf daneben. Er schickt den Text über den heutigen Weg ans Modell.
3. **Übersetzungen → Sprache:** sieht aus wie heute, mit Hex statt Whisper darunter. Live-Übersetzung
   und Datei-Übersetzung nutzen dieselbe Spracherkennung.
4. **Einstellungen → Sprache:** Mikrofon wählen, „Mitschriften behalten: 30 Tage / immer“ und ob der
   Ton nach der Mitschrift gelöscht wird (Vorgabe: löschen).

## 4. Umsetzung in Schritten

| Schritt | Inhalt | Abnahme |
|---|---|---|
| 1 | brain-setup: Hex installieren, starten, überwachen, Einstellungen, Modell vorab. Manifest-Eintrag `hex` mit Version und Prüfsumme je Plattform. | beide VMs: Hex läuft verborgen, `hex status` ok, kein Fenster, Windows-Tray geprüft |
| 2 | Besprechungs-Mitschrift im Fenster (Knopf, laufende Mitschrift, Chat danach). Mac: Abfragen beim Einrichten auslösen. | Systemton-Test aus `abnahme/hex/` im Fenster, Fehlerrate ≤ 10 % |
| 3 | Übersetzungen → Sprache auf Hex umstellen; Whisper bleibt als Rückfall, solange Hex fehlt oder nicht läuft. | `messen.py` auf beiden VMs |
| 4 | Diktat im Chat über `/streams`. | Diktat-Fall im Fenster |
| 5 | Aufräumen: Whisper-Modell nicht mehr vorab laden (spart ~250 MB), sobald Hex auf allen Geräten läuft. | – |

Jeder Schritt geht erst als Beta auf die VMs (Abnahmebereich `hex`, kurz), dann nach Freigabe auf stable.

## 5. Was die Umsetzung geändert hat

- **Kein Installer.** Der Hex-Installer legte unter Windows einen Startmenü-Eintrag und einen
  Eintrag unter „Apps“ an. brain-setup legt stattdessen `hex.exe`/`hex.com` bzw. `Hex.app` in
  `~/.brain-setup/hex` (eigenes Release `hex-v3.8.1`, geprüft gegen den Feed von Hex).
- **Diktat-Kürzel.** Hex lässt das Diktat-Kürzel nicht abschalten; ab Werk startete die linke
  Option-/Alt-Taste Hex' eigenes Diktat mit eigener Anzeige. brain-setup legt es auf
  Strg+Option+Umschalt+F19; unter Windows bleibt der Hörer für Kürzel ganz aus.
- **Menüleiste am Mac.** Labs-Schalter: das Hex-Symbol nur während einer Aufnahme, ohne Zeitzähler.
- **Frage vor jeder Aufnahme.** „Sind alle Teilnehmenden informiert …?“ mit „Ja, alle sind informiert – starten“ / „Abbrechen“; beim ersten Mal am Mac der Hinweis auf die zwei Fragen von macOS.
- **Nach dem Stoppen:** Datei `Besprechungen/<Datum Zeit> Besprechung.md` im Ordner neuer Chats, dazu ein Chat, der sie zusammenfasst.
- **Übersetzungen (Schritt 3) nur, wo heute Whisper läuft.** Auf echten Macs nutzt Übersetzungen
  Apples eigene Spracherkennung; gegen sie ist Hex nicht gemessen. Umgestellt wird deshalb nur
  Windows und Macs ohne Apples Sprachmodelle.
- **Selbst-Updates von Hex** lassen sich ohne Administratorrechte nicht sperren (Windows verweigert
  `HKCU\Software\Policies`). Offen, ob Hex sie still einspielt oder etwas zeigt.

## 6. Offene Punkte

- **Hinweis an die anderen Teilnehmenden:** Der Mitschnitt des Systemtons ist gewollt. Ob Brain Agent
  vor dem Start einen Hinweis zeigt („Alle Teilnehmenden informiert?“), entscheidet der Betreiber.
- **Menüleisten-Zähler am Mac:** Ob ein Labs-Schalter ihn ausblendet, ist nicht geprüft. Notfalls
  bleibt er; der orange Punkt bleibt in jedem Fall.
- **Windows-Tray-Symbol:** Ob Hex mit `--hidden` eins zeigt, ist nicht geprüft (nur der Bildschirmtext).
- **Fremdsprachige Einschübe:** Parakeet springt selten in eine andere Sprache (einmal in 3 min).
  Mögliche Gegenmittel: die Mitschrift nach fremder Schrift prüfen und den Abschnitt mit
  `whisper_large_v3_turbo --language de` neu umwandeln, oder für Besprechungen gleich das
  Whisper-Modell in Hex nehmen. Das muss noch gemessen werden.
- **Zahlen und IBAN** bleiben schwach. „Verbessern“ über das Modell hilft nur, wenn die Zahl hörbar war.
- **Windows-Gruppenrichtlinie:** Hex liest unter Windows nur `DisableUpdates`. Dass Hex nicht selbst ans
  Modell geht, muss dort die Einstellung sichern, nicht eine Richtlinie.
