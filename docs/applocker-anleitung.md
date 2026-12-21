# Brain Agent unter AppLocker – Anleitung für die IT

Stand: 21.12.2026 · gilt ab Brain Agent Stable 109 (setup 0.39.15) und neuer · Windows 10/11, x64 und ARM64

AppLocker ist bei euch bereits im Einsatz; es kommen nur Zulassungsregeln dazu, nichts wird
strenger. Brain Agent installiert sich je Benutzer im Benutzerprofil, ohne Administratorrechte, und
aktualisiert sich dort selbst. Unter AppLocker müssen deshalb fünf Ordner im Profil für
ausführbare Dateien freigegeben werden (bei aktiver DLL-Regelsammlung zusätzlich DLLs).
Alles andere, was Brain Agent startet, liegt unter `%WINDIR%` oder `%PROGRAMFILES%` und ist
durch die AppLocker-Standardregeln abgedeckt.

Die Regeln wurden auf einem Testgerät mit **erzwungener** Richtlinie geprüft (Benutzer ohne
Adminrechte durch UAC, ohne die Regel »Administratoren: alle Dateien«), einschließlich eines
Selbst-Updates von Brain Agent unter der Sperre.

---

## 1. Ausgangslage bei euch

AppLocker ist bei euch seit Jahren aktiv; Dienst »Anwendungsidentität« und Standardregeln
sind also vorhanden. Für Brain Agent bitte nur prüfen:

1. **Standardregeln für ausführbare Dateien** (Jeder: `%WINDIR%\*`, `%PROGRAMFILES%\*`) oder
   gleichwertige Regeln erlauben: PowerShell, cmd, rundll32 (öffnet Dateien und Ordner),
   Explorer, Editor, Windows Terminal, Microsoft Edge WebView2 (das Fenster von Brain Agent)
   und Outlook (Mail und Kalender).
2. **Ist die DLL-Regelsammlung erzwungen?** Dann gilt Abschnitt 3.
3. **Skriptregeln** (`.ps1`, `.bat`, `.cmd`, `.vbs`, `.js`): Brain Agent selbst startet
   keine Skriptdateien, braucht also keine Skriptregel. Skripte, die der Assistent im Chat
   eventuell selbst anlegt, bleiben gesperrt – das ist gewollt.
4. **Ausnahmen für einzelne Benutzer** (wie für den Betreiber von Brain Agent) gelten weiter;
   **getestet werden muss mit einem Konto ohne Ausnahme**, sonst beweist der Test nichts.
5. **Erstinstallation:** Bisher läuft Brain Agent nur auf Geräten ohne AppLocker. Seit
   21.12.2026 entpackt und startet das Installationsskript das Programm in
   `%USERPROFILE%\.brain-setup\downloads\` (Regel 1) statt im Temp-Ordner und kommt ohne
   .NET-Aufrufe aus, läuft also auch im eingeschränkten Sprachmodus von PowerShell. Der
   Benutzer kann daher wie bisher selbst installieren:
   `irm https://raw.githubusercontent.com/alexioklini/opencode4brain/main/setup/install.ps1 | iex`
   Wo das Herunterladen von Skripten oder `iex` unterbunden ist, verteilt die IT stattdessen im
   Kontext des angemeldeten Benutzers (nicht als SYSTEM – Brain Agent installiert sich ins
   Benutzerprofil): `brain-setup.exe` aus `brain-setup-cli-windows-x64.zip` (bzw. `-arm64`)
   nach `%USERPROFILE%\.brain-setup\` kopieren und dort `brain-setup.exe install` starten.
   Die Installation fragt nach dem Admin-Schlüssel (hat der Betreiber von Brain Agent; für die
   Softwareverteilung über die Umgebungsvariable `BRAIN_SETUP_ADMIN_KEY` übergeben), beim
   ersten Start von Brain Agent dann nach dem Einrichtungsschlüssel aus dem LLM-Router.
   Unter erzwungener Sperre geprüft: Download, Prüfsumme, Entpacken und Start bis zur Frage
   nach dem Schlüssel laufen ohne Sperrereignis, auch im eingeschränkten Sprachmodus.
   Alle späteren Updates laufen in den freigegebenen Ordnern und brauchen nichts weiter.
6. **Regeln für App-Pakete (Packaged apps) müssen vorhanden sein.** Sobald EXE-Regeln
   erzwungen werden und es keine Regel für App-Pakete gibt, sperrt Windows **alle**
   App-Pakete (Ereignis 8027 im Protokoll »Packaged app-Execution«). Unter Windows 11 ist z. B.
   der Editor ein App-Paket – »Öffnen« einer Textdatei aus Brain Agent tut dann nichts. Die
   Standardregel »Jeder: alle signierten App-Pakete« genügt; sie ist bei euch vermutlich
   ohnehin vorhanden.

## 2. Regeln für ausführbare Dateien (EXE) – Pflicht

Fünf Pfadregeln, Aktion **Zulassen**, Benutzer/Gruppe **Jeder** (oder die Gruppe der
Brain-Agent-Nutzer):

| Nr. | Pfad | Wofür |
|---|---|---|
| 1 | `%OSDRIVE%\Users\*\.brain-setup\*` | Brain Agent (`brain-setup.exe`, `brain-setup-app.exe`), Besprechung mitschreiben (`hex\hex.exe`), Git-Bash (`git\…`, darin `bash.exe`, `git.exe` und die Werkzeuge in `git\usr\bin\`), Probestart jedes Updates (`downloads\brain-setup-probe-<Zahl>.exe`) |
| 2 | `%OSDRIVE%\Users\*\.opencode\bin\*` | `opencode.exe` – der Chat-Dienst |
| 3 | `%OSDRIVE%\Users\*\.config\opencode\*` | Mail und Kalender (`mail-kalender\bin\brain-mail.exe`), Erweiterungen von Brain Agent |
| 4 | `%OSDRIVE%\Users\*\AppData\Roaming\opencode\python-env\*` | Python für Office-Dateien, Wissen, Belegprüfung und Übersetzungen (`python.exe`, `pythonw.exe` in `python\` und den `venv\Scripts\`-Ordnern), ffmpeg für Erklärvideos |
| 5 | `%OSDRIVE%\Users\*\.cache\opencode\*` | Hilfsprogramme von opencode: Terminal (`opencode-pty.exe`) und Dateisuche (`rg.exe`) |

Hinweise:
- AppLocker kennt keine Variable `%USERPROFILE%`; deshalb `%OSDRIVE%\Users\*\…`. Liegen
  Benutzerprofile nicht unter `C:\Users`, den Pfad entsprechend anpassen.
- **Hash-Regeln sind ungeeignet:** Brain Agent aktualisiert sich selbst, die Prüfsummen
  ändern sich mit jedem Update, und der Probestart hat jedes Mal einen anderen Namen.
- Ohne Regel 5 läuft Brain Agent weiter, aber die Dateisuche des Assistenten scheitert und
  Antworten dauern deutlich länger.

## 3. Regeln für DLLs – nur wenn die DLL-Regelsammlung aktiv ist

Wenn ihr DLL-Regeln **nicht** verwendet (der Normalfall), entfällt dieser Abschnitt.
Andernfalls dieselben fünf Pfade wie oben als DLL-Regeln, plus:

| Nr. | Pfad | Wofür |
|---|---|---|
| 6 | `%OSDRIVE%\Users\*\AppData\Local\Temp\.bun-*.dll` | Laufzeit-DLL, die `opencode.exe` bei jedem Start in den Temp-Ordner entpackt – **ohne diese Regel startet der Chat nicht** |

## 4. Einrichten

### Variante A – Gruppenrichtlinie (empfohlen)

1. GPMC öffnen, die GPO der Brain-Agent-Geräte bearbeiten.
2. `Computerkonfiguration → Richtlinien → Windows-Einstellungen → Sicherheitseinstellungen →
   Anwendungssteuerungsrichtlinien → AppLocker → Regeln für ausführbare Dateien`
3. Rechtsklick → **Neue Regel erstellen …** → Weiter → **Zulassen**, Benutzer oder Gruppe:
   **Jeder** → Weiter → **Pfad** → Weiter → Pfad aus der Tabelle eintragen (exakt, mit
   `%OSDRIVE%`) → Weiter (keine Ausnahmen) → Name z. B. »Brain Agent 1 – brain-setup« →
   Erstellen. Für alle fünf Pfade wiederholen.
4. Nur bei aktiver DLL-Regelsammlung: dasselbe unter **DLL-Regeln** mit den sechs Pfaden.
5. **Nicht** »Richtlinie importieren« mit der XML-Datei unten verwenden – das ersetzt alle
   bestehenden AppLocker-Regeln der GPO.

### Variante B – mit der XML-Datei zusammenführen

Die Datei `applocker-brain-agent.xml` enthält alle Regeln (EXE und DLL) mit
`EnforcementMode="NotConfigured"`, d. h. der Erzwingungsmodus der bestehenden Richtlinie
bleibt unverändert.

```powershell
# lokal (Testgerät), als Administrator:
Set-AppLockerPolicy -XmlPolicy .\applocker-brain-agent.xml -Merge

# in eine GPO zusammenführen (RSAT/GroupPolicy-Modul):
Set-AppLockerPolicy -XmlPolicy .\applocker-brain-agent.xml -Merge `
  -Ldap "LDAP://CN={GPO-GUID},CN=Policies,CN=System,DC=bank,DC=local"
```

Wer DLL-Regeln nicht verwendet, löscht vor dem Zusammenführen den Block
`<RuleCollection Type="Dll" …>` aus der Datei (er wäre sonst wirkungslos, stört aber nicht).

## 5. Vorgehen: erst überwachen, dann erzwingen

1. Regeln einspielen und auf einem Testgerät mit einem **Testkonto ohne AppLocker-Ausnahme**
   prüfen. Wer eine eigene Test-OU hat, kann dort zuerst »Nur überwachen« setzen
   (Eigenschaften von AppLocker → Erzwingung); sonst direkt erzwingen – die Regeln erlauben
   nur zusätzlich, sie sperren nichts, was heute läuft.
2. `gpupdate /force` auf einem Testgerät, Brain Agent einen Arbeitstag normal nutzen
   (siehe Prüfliste unten).
3. Ereignisanzeige: `Anwendungs- und Dienstprotokolle → Microsoft → Windows → AppLocker →
   EXE und DLL`. Ereignis **8003** = »wäre gesperrt worden«. Schnell als Liste:
   ```powershell
   Get-WinEvent -LogName "Microsoft-Windows-AppLocker/EXE and DLL" |
     Where-Object Id -in 8003,8004 | Select-Object TimeCreated, Id, Message -First 50
   ```
   Erscheint dort nichts unter `.brain-setup`, `.opencode`, `.config\opencode`,
   `.cache\opencode` oder `opencode\python-env`, ist die Liste vollständig.
4. Danach auf **Erzwingen** umstellen. Gesperrte Starts erscheinen als Ereignis **8004**.

## 6. Prüfliste auf dem Testgerät

- Brain Agent startet, Chat antwortet
- Datei anhängen (»+«) und eine Frage dazu stellen
- Den Assistenten eine Datei im Arbeitsordner suchen lassen (Dateisuche, Regel 5)
- Word-/Excel-/PDF-Datei auswerten lassen (Python, Regel 4)
- Datei- und Ordnerlinks im Chat öffnen
- »Besprechung mitschreiben« starten (Hex, Regel 1)
- »Übersetzungen«: ein kurzes Dokument übersetzen (Regel 4)
- Mail und Kalender, falls genutzt (brain-mail, Regel 3, mit Outlook)
- Ein Update abwarten: Stand oben links ändert sich, kein Ereignis 8004 (Regel 1 und 2)

## 7. Sicherheitshinweis

Die freigegebenen Ordner liegen im Benutzerprofil, der Benutzer kann dort schreiben. Wer dort
ein eigenes Programm ablegt, könnte es starten. Das ist bei Software, die sich je Benutzer
installiert, der übliche Kompromiss. Strenger wäre eine Herausgeberregel; dafür müssen die
Programme von Brain Agent mit einem Code-Signing-Zertifikat signiert sein (in Vorbereitung).
Python, Git und ffmpeg selbst sind von ihren Herstellern signiert.

Brain Agent selbst sperrt zusätzlich, unabhängig von AppLocker, gefährliche Programme und
Befehle für den Assistenten (Programm-Sperre, Ordnersperre, Sicherheitsprotokoll im Chat).

## 8. Rückgängig machen

Die Regeln mit Namen »Brain Agent …« in der GPO löschen, `gpupdate /force`.

Hinweis aus dem Test: Windows behält erzwungene Regeln in Cache-Dateien unter
`C:\Windows\System32\AppLocker\` (z. B. `Script.AppLocker`, `Appx.AppLocker`) auch dann,
wenn die Richtlinie schon leer ist – PowerShell blieb im eingeschränkten Sprachmodus. Wer eine
Regelsammlung ganz entfernt, startet das Gerät neu oder hält den Dienst »Anwendungsidentität«
an, löscht die betreffende Datei und startet den Dienst wieder.
