# opencode einrichten und aktuell halten: `brain-setup`

Stand: 18.12.2026 · macOS und Windows · opencode 2.6.4 ab brain-setup 0.36.0 (bis 0.35: 2.5.1 mit Desktop-App)

`brain-setup` ist ein kleines Programm, das ein Gerät **komplett einrichtet** und es danach
**von selbst** auf dem aktuellen Stand hält:

- Es **fragt ab**, was nur dieses Gerät bzw. dieser Nutzer hat und was nicht zentral liegen
  soll: Adressen von LLM-Router und PII-Dienst, API-Schlüssel, Nutzerschlüssel. Diese Werte
  bleiben auf dem Gerät.
- Es **holt zentral**, was für alle gleich ist: ein signiertes Manifest (GitHub oder lokaler
  Update-Server) mit den Modellen, der Liste der Plugins und den Versionen von opencode.
- Es **lädt und installiert** die opencode CLI (seit 0.36.0 ohne opencodes Desktop-App, Abschnitt 4
  „Desktop-App entfernen“; unter Windows mit Verknüpfungen „Brain Agent“).
- Es **legt die `opencode.json` an** bzw. führt eine vorhandene zusammen: der verwaltete Teil
  wird aktuell, alles, was der Nutzer selbst eingestellt hat, bleibt.
- `doctor` prüft das Ergebnis, `update` bringt ein eingerichtetes Gerät auf den aktuellen Stand.
- Seit 0.3.0 gibt es dazu eine **App** (Abschnitt 10): ein Symbol in der Menüleiste (macOS)
  bzw. im Infobereich der Taskleiste (Windows) und ein Fenster mit Zustand, Versionen, Kosten
  des Nutzers und Assistenten für Einrichtung und Beheben. Der Chat läuft im Fenster; opencode
  im Terminal bleibt möglich.
  Ein Plugin des neuen Stands, das erst das Update lädt, zählt als „Neue Version da“ und steht in
  den Versionen als „kommt mit dem Update“, nicht als Problem (seit 0.24.2).
- Seit 0.4.0 läuft ein **Update-Dienst** (Abschnitt 13): Er prüft alle 2 Minuten und spielt
  einen neuen Stand ein – seit 0.11.0 auch während eines Chats: Er kündigt das Update 5 Minuten
  vorher an („bitte Arbeit beenden“), unterbricht laufende Chats, startet alles neu und setzt die
  Chats danach fort. Ein gescheitertes Update wird zurückgenommen und später noch zweimal
  versucht. App, `brain-setup status` und opencode selbst zeigen,
  was ansteht; im LLM-Router lässt sich ein Update für einzelne oder alle Geräte erzwingen.
- **Jede Änderung von Hand braucht den Admin-Schlüssel** (Abschnitt 11): Einrichten,
  Aktualisieren, Zugangsdaten ändern, Dienst neu starten, Entfernen. Ansehen, `check` und
  `doctor` sind frei. Der Update-Dienst braucht keinen: Er spielt nur ein, was das signierte
  Manifest nennt. Ebenfalls ohne Schlüssel: »Aktualisieren« (seit 0.32.1, über den Update-Dienst)
  und **»Brain Agent neu starten«** (seit 0.40.21, Knopf »Neu starten« und Eintrag im Menü des
  Symbols): nach einer Rückfrage – laufende Chats werden genannt – startet der opencode-Dienst neu,
  bis alle Plugins geladen sind. »Erneut verbinden« auf der Seite eines verbundenen Konnektors
  holt dessen neue Anweisung und Werkzeuge ohne Neustart.
- **Python-Umgebung** (seit 0.40.21): Die Übersicht zeigt »Python-Umgebung bereit / wird eingerichtet /
  fehlt« aus `python-env/status.json` (Windows `%APPDATA%\opencode\python-env`), die das Plugin beim Start
  von opencode im Hintergrund einrichtet. Fehlgeschlagen, seit 45 Minuten unfertig oder bei laufendem Dienst
  nie begonnen gilt als Problem: es geht mit den übrigen Problemen an den Router (Seite „Geräte“), und
  »Erneut versuchen« startet Brain Agent neu, worauf das Plugin die Einrichtung wiederholt.
  Seit 0.40.23 gilt ein Setup oder Update erst als fertig, wenn die Umgebung bereit ist: nach dem Start von
  opencode wartet brain-setup (bis 20 Minuten) und zeigt den Schritt (»Python-Umgebung wird eingerichtet: …«);
  ein Fehlschlag gilt nicht als gescheitertes Update (das Plugin versucht es beim nächsten Start erneut).
  Solange die Umgebung eingerichtet wird – auch bei einem Update im laufenden Betrieb, das eine neue bringt –,
  deckt das Fenster alles ab (»Brain Agent wird eingerichtet«); nach einem Fehlschlag mit »Erneut versuchen«
  und »Ohne sie weiterarbeiten«. Das Plugin schreibt »wird eingerichtet« schon beim Laden, bevor opencode es
  als geladen meldet. Alle Skills (Office, PDF, Ansichten, Wissen, Übersetzungen) nennen den festen Pfad der
  Umgebung, auch bevor sie da ist: er stimmt ohne Neustart, sobald sie fertig ist.
- **`python` in jedem Chat (seit Plugin 0.36.28):** In der Shell eines Chats führen `python`, `python3` und unter Windows
  auch `py` zur gemeinsamen Umgebung, nicht zum Platzhalter des Microsoft Store. Das Plugin legt dafür kleine
  Startprogramme in `python-env/bin` an und stellt den Ordner im `PATH` der Shell voran (`create.before`,
  `officeShellHook` in `src/office.js`), sobald die Umgebung bereit ist. `pip install` in die gemeinsame Umgebung lehnen
  sie ab. Anlass: WPBNB220, 23.12.2026, ein Mail-Chat fand kein Python und durchsuchte die Platte.
- **Downloads** (seit 0.40.23): nach einem Update ohne Fehler bleiben in `~/.brain-setup/downloads` die
  Dateien des Manifests und je Datei die Version davor als Rückfall; ältere Versionen werden entfernt.
- Jedes Gerät **meldet seinen Zustand an den LLM-Router**, der ihn auf der Seite „Geräte“
  zeigt (Abschnitt 12).

**Änderungen von selbst nur durch den Update-Dienst.** Er spielt ausschließlich den signierten
zentralen Stand ein, nie etwas anderes; läuft ein Chat, nach einer Ankündigung (Abschnitt 13). Mit `brain-setup autoupdate off` (oder dem Schalter „Updates selbst einspielen“ in der App)
meldet er einen neuen Stand nur noch.

Der Quelltext liegt unter [`setup/`](../setup/) (Go; für Symbol und Fenster `fyne.io/systray`,
`webview_go` auf macOS und `go-webview2` auf Windows), die Kurzfassung für die Bedienung in
[`setup/README.md`](../setup/README.md).

## 1. Aufbau

| Teil | Wo | Aufgabe |
|---|---|---|
| Programm | macOS: `~/Applications/Brain Setup.app`, dazu `~/.brain-setup/brain-setup` als Verweis für das Terminal; Windows: `~/.brain-setup/brain-setup.exe` (Konsole) und `brain-setup-app.exe` (Symbol und Fenster) | einrichten, prüfen, aktualisieren, App |
| Start bei der Anmeldung (wählbar) | macOS: LaunchAgent `dev.opencode4brain.setup.app` (nur `RunAtLoad`); Windows: `HKCU\…\Run` Wert `brain-setup` | startet nur das Symbol |
| Update-Dienst (immer, seit 0.4.0) | macOS: LaunchAgent `dev.opencode4brain.setup.agent` (`RunAtLoad`, `KeepAlive` bei Fehler-Ende); Windows: `HKCU\…\Run` Wert `brain-setup-agent` (`brain-setup-app.exe agent`, ohne Fenster) | prüft und aktualisiert (Abschnitt 13) |
| Zustand des Dienstes | `~/.brain-setup/agent.json` | was er sieht und tut, seine Meldung an opencode; App, `status` und Plugin lesen sie |
| Einstellungen des Geräts | `~/.brain-setup/settings.json` | Quellen, Kanal; `desktop: false` = eingerichtet mit `--no-desktop` (eine solche Desktop-App bleibt unberührt) |
| Gedächtnis | `~/.brain-setup/state.json` | zuletzt angenommener Stand, selbst geschriebene Vorgaben, verwaltete Plugins, letzter Lauf |
| Protokoll | `~/.brain-setup/log.txt` | jede Zeile jedes ändernden Laufs, ohne Zugangsdaten (ab 1 MB: `log.old.txt`) |
| Zugangsdaten | je eine Datei in `~/.config/opencode` (`llmrouter.url`, `llmrouter.key`, `piivault.url`, `nutzer.key`), nur für den Nutzer lesbar | was nur dieses Gerät hat; die `opencode.json` verweist mit `{file:…}` darauf |
| Git Bash (nur Windows, nur ohne eigenes Git) | `~/.brain-setup/git` (PortableGit, etwa 410 MB) | Shell des opencode-Dienstes (Abschnitt 4) |
| Hex (Apple silicon und Windows, seit 0.31.0) | `~/.brain-setup/hex` (macOS `Hex.app`, Windows `hex.exe` + `hex.com`); das Modell (739 MB) lädt Hex in seinen eigenen Datenordner | Spracherkennung für „Besprechung mitschreiben“ (Abschnitt 4) |
| Manifest | `setup/channels/<Kanal>.json` und `.json.sig` | der zentrale Stand je Kanal, signiert |

Administratorrechte braucht nichts davon: alles liegt im Nutzerprofil. Einzige Ausnahme ist das
Entfernen der alten Desktop-App unter macOS, wenn sie in `/Applications` liegt und der Nutzer
dort nicht schreiben darf – dann bleibt sie, und das Update vermerkt es (kein Fehler).

## 2. Befehle

```
brain-setup install      komplette Einrichtung (--source …, --channel …)
brain-setup update       bringt alles auf den aktuellen Stand (--force: auch während einer Sitzung)
brain-setup status       Zustand des Update-Dienstes: neuer Stand, ausstehend, eingespielt, gescheitert
brain-setup autoupdate on|off   neue Stände selbst einspielen (Vorgabe) oder nur melden (Admin-Schlüssel)
brain-setup check        zeigt, was abweicht, und ändert nichts (dazu eine Zeile zum Update-Dienst)
brain-setup doctor       check, dazu: Programme, opencode.json, Zugangsdaten, Dienst, Router, PII-Dienst
brain-setup credentials  fragt Adressen und Schlüssel neu ab
brain-setup remove-other entfernt ein opencode aus npm (@opencode/cli, opencode-ai), das im Suchpfad
                         vor dem eigenen steht, samt verwaister Starter (Admin-Schlüssel)
brain-setup uninstall    entfernt brain-setup; opencode, Konfiguration und Zugangsdaten bleiben
brain-setup mirror DIR   legt Manifest und alle Dateien für einen lokalen Update-Server ab
brain-setup app          Symbol und Fenster (--background: ohne Fenster beim Start)
brain-setup adminkey F   erzeugt einen Admin-Schlüssel in der Datei F und gibt den Hash für das Manifest aus
brain-setup agent        der Update-Dienst selbst (startet von allein; von Hand nur zum Prüfen)
brain-setup agents sync  holt die spezialisierten Agenten jetzt vom Router (Abschnitt 14)
brain-setup agents run ID  startet einen spezialisierten Agenten mit seinen festen Werten (für Zeitpläne)
```

`status` endet mit 0 (aktuell), 2 (ein neuer Stand steht an) oder 1 (gescheitert, Dienst läuft
nicht).

`apply` ist ein zweiter Name für `update`. `install`, `update`, `credentials` und `uninstall`
fragen am Terminal nach dem Admin-Schlüssel (verdeckt, drei Versuche); ohne Terminal kommt er
aus `$BRAIN_SETUP_ADMIN_KEY`. Nach `install`, `update`, `credentials` und `doctor` meldet das
Programm den Zustand an den Router.

| Rückgabe | Bedeutung |
|---|---|
| 0 | in Ordnung |
| 1 | Fehler (steht in der Ausgabe mit ✗) |
| 2 | `check`: das Gerät weicht ab |
| 3 | `update`: nicht alles eingespielt (laufende Sitzung) – später erneut aufrufen |

## 3. Einrichtung eines Geräts

**Mit der App:** `Brain-Setup-macOS-arm64.zip` (Apple-Chip) bzw. `…-x64.zip` (Intel) aus der
Veröffentlichung entpacken und `Brain Setup.app` öffnen, unter Windows
`brain-setup-app-windows-x64.zip` (ARM: `…-arm64.zip`) entpacken und `brain-setup-app.exe`
starten. Alles für Windows kommt als ZIP, weil Firewalls `.exe`-Downloads sperren; die
Konsolenversion (`brain-setup-cli-…zip`) braucht nur, wer am Terminal einrichtet – die App holt
sie selbst nach. Der Einrichtungs-Assistent öffnet sich von selbst
(Abschnitt 10). Für alles Weitere braucht es den Admin-Schlüssel (Abschnitt 11).

**Am Terminal**, ebenfalls mit Admin-Schlüssel:

macOS:

```sh
curl -fsSL https://raw.githubusercontent.com/alexioklini/opencode4brain/main/setup/install.sh | sh
```

Windows (PowerShell, ohne Administratorrechte):

```powershell
irm https://raw.githubusercontent.com/alexioklini/opencode4brain/main/setup/install.ps1 | iex
```

Beide Skripte laden das Programm, prüfen seine Prüfsumme und rufen `brain-setup install` auf.
Argumente gehen an `install` weiter, zum Beispiel
`… | sh -s -- --source http://updates.example/brain --channel beta`.

`install` tut der Reihe nach:

1. Das Programm kommt nach `~/.brain-setup`, Quellen und Kanal werden gemerkt.
   Seit 0.19.3 legt es auch jeder spätere Lauf mit Änderungen dort ab, wenn es fehlt – etwa nach
   „Probleme beheben“ in einer App, die aus dem Download-Ordner lief, weil opencode und die
   Konfiguration schon da waren; ohne das Programm dort gab es keinen Update-Dienst.
2. Das Manifest wird geholt und geprüft; nennt es eine neuere Version von `brain-setup`, wird
   erst diese geladen und mit ihr neu begonnen.
3. **Die Zugangsdaten werden abgefragt** – welche, steht im Manifest (`config.credentials`),
   heute:

   | Frage | Datei | |
   |---|---|---|
   | Adresse des LLM-Routers | `llmrouter.url` | mit `/v1` am Ende |
   | API-Schlüssel für den LLM-Router | `llmrouter.key` | Eingabe wird nicht angezeigt |
   | Adresse des PII-Dienstes | `piivault.url` | |
   | Persönlicher Nutzerschlüssel für den PII-Dienst | `nutzer.key` | Eingabe wird nicht angezeigt |

   Ist ein Wert schon da, behält die Eingabetaste allein ihn. Eine Adresse muss mit `http://`
   oder `https://` beginnen. Jeder Wert liegt in einer eigenen Datei, die nur der Nutzer lesen
   kann; er wird weder ausgegeben noch protokolliert und steht nie im Manifest.
4. **Die Eingaben werden sofort geprüft** (`checks` im Manifest): Router und PII-Dienst werden
   mit Adresse und Schlüssel angefragt. Ist etwas nicht erreichbar oder wird ein Schlüssel
   abgelehnt, sagt das Programm, was, und bietet an, die Zugangsdaten noch einmal einzugeben.
5. Die opencode CLI wird geladen und installiert, die `opencode.json` wird
   angelegt, der Dienst gestartet und gewartet, bis die Plugins geladen sind (Abschnitt 4).
6. Zum Schluss läuft `doctor` und zeigt den Zustand.

Auf einem Gerät, auf dem opencode schon eingerichtet ist, tut `install` dasselbe und ändert
nur, was abweicht: vorhandene Zugangsdaten bleiben mit der Eingabetaste, eine vorhandene
`opencode.json` wird zusammengeführt (Abschnitt 5).

**Ohne Terminal** (Aufruf aus einem Skript ohne Eingabe) wird nichts gefragt. Fehlen dann
Zugangsdaten, werden die Programme installiert, aber **keine** `opencode.json` geschrieben:
eine Konfiguration, die auf eine fehlende Datei verweist, könnte opencode nicht lesen.
`brain-setup credentials` oder der nächste `update` im Terminal holt es nach. Die Dateien
können auch auf anderem Weg in den Konfigurationsordner gelegt werden.

**Zugangsdaten später ändern:** `brain-setup credentials` fragt alle neu ab, prüft sie und
startet den Dienst neu, damit opencode sie liest. Läuft gerade eine Sitzung, wird nicht
gefragt (außer mit `--force`).

**Im Fenster: Zugangsdaten aus dem Router (seit 0.33.0, Router 0.1.315).** Beim Einrichten
und unter Admin → „Zugangsdaten ändern“ gibt es zwei Wege:

- **Aus dem Router** (Vorgabe): Adresse des LLM-Routers (mit oder ohne `/v1`, offiziell
  `https://llmrouter.alexklinsky.dev`) und das **Admin-Passwort des Routers** (seit 0.33.4,
  Router 0.1.318; wie bisher geht auch ein Einrichtungsschlüssel `lre-…` aus Einstellungen →
  „Geräte einrichten“). Die PII-Adresse, die der Router ausgibt, ist die offizielle
  `https://pii.alexklinsky.dev`, nie die interne IP. „Verbinden“ zeigt die aktiven API-Schlüssel
  mit Namen und die Personen; nach der Wahl holt „Weiter“ für dieses Gerät einen eigenen
  Schlüssel des gewählten API-Schlüssels und einen Nutzerschlüssel der Person – beide heißen
  im Router „Brain Agent · <Rechnername>“ – und die Adresse des PII-Dienstes aus den
  Router-Einstellungen. Wird dasselbe Gerät noch einmal eingerichtet, ersetzen die neuen
  Schlüssel die alten gleichen Namens. Hat der Router keine PII-Adresse, fragt der Schritt
  danach. Die Werte werden wie getippte geprüft und gespeichert.
- **Von Hand**: wie bisher die vier Felder (Router-Adresse, API-Schlüssel, PII-Adresse,
  Nutzerschlüssel).

Admin-Passwort und Einrichtungsschlüssel öffnen auf diesem Weg im Router nur `/provision/options` und `/provision/device`
(`router/provision.py`) – keine Verwaltung, kein Modell; fünf falsche in fünf Minuten von
einer Adresse sperren fünf Minuten. Beides bleibt nicht auf dem Gerät. Angeboten werden nur API-Schlüssel und Personen, die im Router
„Bei der Einrichtung zur Wahl“ haben (Router 0.1.316; Vorgabe aus – interne Schlüssel bleiben
verborgen, wer sie braucht, gibt sie von Hand ein). Die Kommandozeile fragt
weiter die vier Werte ab.

## 4. Was ein Lauf tut (`install`, `update`)

1. **Manifest holen.** Die Quellen werden in ihrer Reihenfolge gefragt; die erste, die ein
   gültig signiertes Manifest des verlangten Kanals liefert, das nicht älter ist als der schon
   angenommene Stand, gilt. Ohne gültiges Manifest wird nichts geändert.
2. **Sich selbst aktualisieren**, wenn das Manifest eine neuere Version von `brain-setup`
   nennt, und mit ihr neu beginnen.
3. **Fehlende Zugangsdaten abfragen** (`update` fragt nur, was fehlt; `install` alles).
4. **opencode CLI**: Weicht die Version in `~/.opencode/bin` ab, wird das Archiv der
   Veröffentlichung geladen, gegen die Prüfsumme des Manifests geprüft und das Programm
   ersetzt. Bei einer Neuinstallation kommt `~/.opencode/bin` in den Suchpfad (`.zshrc` oder
   `.bashrc`, unter Windows die Nutzervariable `Path`).
5. **Desktop-App entfernen** (seit 0.36.0): opencode 2.6 lädt keine Electron-Plugins mehr (kein
   PII-Prüfdialog in der Desktop-App), deshalb wird sie nicht mehr verteilt. Eine Desktop-App
   **vor 2.6.0**, die brain-setup installiert hat, wird entfernt – nicht bei `desktop: false`
   (eingerichtet mit `--no-desktop`), nicht ab 2.6.0 (dann hat sie der Nutzer selbst geholt).
   Läuft sie, wird sie zuerst beendet (macOS `pkill -TERM`, ohne Rückfrage des Systems).
   macOS: nur ein Bundle mit der Kennung `ai.opencode.desktop`, beiseite umbenannt und gelöscht.
   Windows: der Deinstaller der App still (`QuietUninstallString`, sonst `UninstallString /S`),
   danach Reste: `Run`-Werte und der Link-Handler `opencode://` in `HKCU`, die auf die App zeigen,
   Verknüpfungen auf Desktop und im Startmenü mit Ziel in ihrem Ordner, ein übrig gebliebener
   Deinstallations-Eintrag. **Die Chats bleiben** (`~/.local/share/opencode`), ebenso die
   Einstellungen der App. Jeder Schritt steht im Protokoll; der nächste Lauf findet nichts mehr
   (wiederholbar). Scheitert etwas, ist das ein Hinweis, kein Fehler: die CLI wird deshalb nicht
   zurückgenommen, der nächste Lauf versucht es erneut.
   **Windows: Verknüpfungen „Brain Agent“** (seit 0.36.0) im Startmenü (`Programme`) und auf dem
   Desktop des Nutzers (die Ordner nennt das System, auch einen von OneDrive verschobenen
   Desktop): Ziel `~/.brain-setup/brain-setup-app.exe` ohne Argumente (ein zweiter Start holt das
   laufende Fenster nach vorne), Arbeitsordner `~/.brain-setup`, Symbol aus dem Programm,
   geschrieben über COM (`IShellLinkW`), sonst über PowerShell. Weicht eine ab (anderes Ziel,
   Symbol oder Ordner), wird sie neu geschrieben, nie doppelt. Die Desktop-Verknüpfung wird nur
   einmal angelegt (`state.json` `desktopShortcut`): wer sie löscht, bekommt sie nicht wieder.
6. **Konfiguration** zusammenführen (Abschnitt 5), vorher eine Sicherung
   `opencode.json.vor-setup-<Stand>-<Zeit>` daneben; die jüngsten fünf bleiben, ältere eigene
   Sicherungen des Nutzers werden nie angefasst.
   **Ohne Claude-Inhalte** (seit 0.15.0): Danach setzt der Lauf `OPENCODE_DISABLE_CLAUDE_CODE=1`
   in die Umgebung des opencode-Dienstes (`opencode service set env …`, prüfbar mit
   `opencode service get`), sonst lädt opencode auch Skills aus `~/.claude/skills`, `CLAUDE.md`
   und Regeln von Claude Code. Terminal und der Chat der App laufen über den Dienst. Ein
   fehlender Eintrag gilt als Abweichung, wartet wie die Konfiguration auf eine laufende Sitzung
   und führt zu einem Neustart des Dienstes.
   **Git Bash unter Windows**: Davor sucht der Lauf ein Git Bash und setzt es als
   Shell des Dienstes – mehr dazu im Abschnitt „Windows: Git Bash als Shell“ unten.
   **Mac ohne Apples Entwicklerwerkzeuge** (seit 0.24.4): Stellvertreter für `git`, `python3`
   und Co. und ein `PATH` für den Dienst – Abschnitt „macOS ohne Entwicklerwerkzeuge“ unten.
7. **Dienst neu starten und warten**, bis er jedes verlangte Plugin als geladen meldet
   (`opencode api plugin.list`, Zustand `active`). Meldet er eines als fehlgeschlagen oder
   läuft die Wartezeit ab (`readyTimeoutSeconds`, sonst 10 Minuten), wird die Sicherung
   **zurückgespielt**, der Dienst nochmals neu gestartet und der Fehlschlag gemeldet.
8. **Zurücknehmen der CLI** (seit 0.4.0): Die bisherige CLI liegt während des Laufs in
   `~/.brain-setup/rollback/`. Endet der Lauf mit einem Fehler, kommt sie zurück und der Dienst
   startet nochmals neu – das Gerät steht dann wieder vollständig auf dem Stand davor. Eine
   entfernte Desktop-App kommt nicht zurück.
   Ein fehlerfreier Lauf räumt danach den Plugin-Cache von opencode auf (seit 0.6.1): opencode
   legt für jede Plugin-Version einen eigenen Ordner in `~/.cache/opencode/npm/` an (Windows:
   `%USERPROFILE%\.cache\opencode\npm\`) und löscht alte nie. Entfernt werden nur Ordner, deren
   `package.json` auf dieses Repository zeigt und deren Version (Plugin, Wiki oder make-it-click) die
   `opencode.json`/`tui.json` nicht mehr nennt; nennt die Konfiguration keine, bleibt alles. Ein
   unter Windows noch belegter Ordner geht beim nächsten Update. Übrige Reste: alte Programme
   (`.old-…`, unter Windows) verschwinden beim nächsten Lauf, Downloads gleich nach dem
   Installieren.
9. **Update-Dienst einrichten**: Nach jedem Lauf von Hand (`install`, `update`) wird der
   Update-Dienst angelegt bzw. auf das aktuelle Programm gesetzt und gestartet.

### Windows: Git Bash als Shell (seit 0.19.0)

opencode führt die Befehle der Modelle in einer Shell aus. Unter Windows wählt es ohne Vorgabe
PowerShell, und dort scheitern die Modelle oft: `&&` gibt es in PowerShell 5.1 nicht, ein Pfad
in Anführungszeichen ist ohne `&` kein Aufruf, `grep`, `sed` oder `head` fehlen. Gemessen am
07.12.2026 in einer Windows-11-VM (ARM) mit opencode 2.4.4: Mit Git Bash scheitern deutlich
weniger Befehle. Deshalb richtet brain-setup unter Windows Git Bash als Shell ein.

**Welches Git Bash.** Zuerst eines, das schon da ist: `%ProgramFiles%\Git\bin\bash.exe`,
`%ProgramFiles(x86)%\Git\bin\bash.exe`, `%LOCALAPPDATA%\Programs\Git\bin\bash.exe` oder das
Git, dessen `git.exe` im Suchpfad liegt (`…\Git\cmd\git.exe` → `…\Git\bin\bash.exe`). Erst
wenn keines da ist, das eigene unter `%USERPROFILE%\.brain-setup\git`. Das `bash.exe` von WSL in
`System32` nimmt brain-setup nie.

**Eigenes Git Bash (PortableGit).** Fehlt Git auf dem Gerät, lädt der Lauf PortableGit von Git
for Windows (Teil `git` im Manifest, als ZIP) und richtet es für den Nutzer ein, ohne
Administratorrechte: Das Programm entpackt sich selbst (`-o<Ordner> -y`, ohne Fenster) in einen
Ordner neben dem Ziel; danach muss `bin\bash.exe` da sein, dann wird der Ordner an seinen Platz
`.brain-setup\git` getauscht. Das dauert rund eine Minute (ARM-VM: 47 Sekunden) und belegt
etwa **410 MB**; geladen werden rund 70 MB. Eine Datei `.brain-setup-version` im Ordner sagt,
welche Version es ist. Eine neuere im Manifest ersetzt nur das eigene, nie ein Git des Nutzers
oder der IT, und wartet dafür auf eine Pause ohne laufende Sitzung. Kommt später ein Git for
Windows auf das Gerät, nimmt brain-setup ab dem nächsten Lauf dieses; das eigene bleibt liegen.
Die Prüfung (`check`) meldet ein fehlendes Git Bash als Abweichung. Scheitert das Einrichten (etwa der Download), nimmt der Lauf deshalb
nichts anderes zurück, auch kein opencode-Update desselben Laufs: Die Shell bleibt, wie sie war,
und das nächste Update versucht es erneut.

**Was im Dienst gesetzt wird** (`opencode service set env …`, prüfbar mit
`opencode service get`), zusätzlich zu `OPENCODE_DISABLE_CLAUDE_CODE=1`:

| Variable | Wert | warum |
|---|---|---|
| `SHELL` | Pfad zu `bash.exe` | opencode nimmt zuerst die Shell aus `SHELL` |
| `OPENCODE_GIT_BASH_PATH` | derselbe Pfad | allein reicht er nicht: opencode nimmt dann trotzdem PowerShell |
| `MSYS_NO_PATHCONV` | `1` | sonst schreibt Git Bash Argumente für Windows-Programme um: `/v1/api` wird zu `C:/Program Files/Git/v1/api`, `--url=/x/y` zu `--url=X:/y` |

Unter macOS bleibt die Shell, wie sie war. Findet brain-setup unter Windows kein Git Bash und lässt
sich auch keines einrichten, bleibt die Shell, wie opencode sie wählt.

### macOS ohne Entwicklerwerkzeuge (seit 0.24.4)

Auf einem Mac ohne Apples Befehlszeilenwerkzeuge (Command Line Tools) und ohne Xcode – so sind
die meisten Bank-Macs – sind `/usr/bin/git`, `/usr/bin/python3`, `pip3`, `make`, `cc`, `clang`
und einige mehr nur Stellvertreter von Apple: Aufgerufen öffnen sie das Fenster
»Befehlszeilenentwickler-Tools installieren« (das Administratorrechte braucht), statt zu laufen.
Gesehen auf mac-test am 12.12.2026 (Beta 113, Fall skills-wissen): Das Modell rief in der Shell
des Chats `python3` auf; laut Systemprotokoll kamen alle Installationsanfragen der Tage davor
ebenso von `python3` aus Befehlen des Chats (zsh des Dienstes), keine von git. opencode 2.5.1
selbst ruft git nur für einen Chat-Ordner in einem Git-Projekt (`.git` darüber; dann
Worktree-Erkennung, Versionsverwaltung und Snapshots); es nimmt dafür das git der Werkzeuge
und sonst das `git` im Suchpfad – ohne Werkzeuge also den Stellvertreter. Auch Skripte rufen git
(`doc2md.py`: steht der Ablageordner in einem Git-Projekt?). Seit 0.35.28 bekommen auch
`strings`, `nm`, `otool`, `objdump`, `lldb`, `swift`, `xcodebuild` und die übrigen
Binärwerkzeuge einen Platzhalter (mac-test, Beta 213: `unzip -p … | strings` öffnete das Fenster,
das danach die Knöpfe der App verdeckte).

**Was brain-setup tut.** Ob die Werkzeuge da sind, prüft der Lauf ohne etwas zu starten: ein
`usr/bin/git` im mit `xcode-select` gewählten Ordner (`/var/db/xcode_select_link`), in
`/Applications/Xcode.app/Contents/Developer` oder in `/Library/Developer/CommandLineTools`. Fehlen
sie, legt der Lauf `~/.brain-setup/ohne-entwicklerwerkzeuge/` an und setzt im Dienst

| Variable | Wert |
|---|---|
| `PATH` | `~/.brain-setup/ohne-entwicklerwerkzeuge:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin` |

(der Suchpfad, den der Dienst von launchd ohnehin hat, mit dem eigenen Ordner vorn). Darin:

- `python3` startet das gemeinsame Python (`~/.config/opencode/python-env/venv/bin/python`,
  sonst `python-env/python/bin/python3`) mit denselben Argumenten; ohne eingerichtetes Python
  sagt es das in einer Zeile und endet mit 127.
- `git`, `pip3`, `xcrun`, `make`, `cc`, `c++`, `gcc`, `g++`, `clang`, `clang++` sagen in einer
  Zeile, dass es das Programm auf diesem Mac nicht gibt (»… Ohne git weiterarbeiten, nicht
  installieren.«), und enden mit 127 – ohne Fenster.

Alles, was der Dienst startet, findet sie: die Befehle des Modells, opencodes eigenes git
(Worktree-Erkennung scheitert still wie ohne Git-Projekt), Plugins und ihre Skripte. Dass ein
`git` des Modells scheitert, ist gewollt: Ohne die Werkzeuge gibt es kein git, und die
Fehlermeldung sagt dem Modell, warum; das Fenster dagegen verwirrt den Nutzer, und
installieren kann er ohne Administratorrechte ohnehin nicht. Wer Apples `/usr/bin/…`
ausdrücklich mit vollem Pfad aufruft, bekommt das Fenster weiterhin – das tut kein Skill.

Ein Mac **mit** den Werkzeugen bleibt, wie er ist. Kommen sie später dazu, nimmt der nächste
Lauf den `PATH` wieder aus dem Dienst (`opencode service unset env PATH`, nur wenn er mit dem
eigenen Ordner beginnt); der Ordner bleibt liegen. Fehlende oder veränderte Stellvertreter
schreibt jeder Lauf neu; `check` meldet sie und einen fehlenden `PATH` als Abweichung. Der
`PATH` wartet wie die übrigen Einträge auf eine Pause ohne laufende Sitzung und führt zu einem
Neustart des Dienstes.

**Pfade in Befehlen.** In Git Bash geht ein Rückwärtsschrägstrich ohne Anführungszeichen
verloren (`cat C:\a\b` liest `C:ab`). Vorwärtsschrägstriche gehen überall: `C:/…`,
`//server/freigabe/…`, verbundene Laufwerke wie `T:/…`. brain-setup schreibt deshalb in die
Befehle seiner Automationen und in den Skill `brain-agenten` den eigenen Programmpfad mit
Vorwärtsschrägstrichen (Abschnitt 14.1).

**Laufende Sitzung.** Ein Tausch der CLI und jede Änderung der `opencode.json` ziehen einen
Neustart des Dienstes nach sich. Solange der Dienst eine laufende Sitzung meldet
(`opencode api session.active`), lässt `update` deshalb beides liegen, sagt das und endet mit
Rückgabe 3; nachgeholt wird es erst beim nächsten Aufruf. `--force` oder ein `deadline` im
Manifest (Datum) übergeht die Sitzung.

**Ohne Schutz in der Ladezeit.** Zwischen Neustart und geladenem Plugin (am Mac rund
20 Sekunden, unter Windows auch Minuten) läuft opencode ohne PII-Schutz. `brain-setup` meldet
»fertig« erst, wenn die Plugins geladen sind; verhindern kann es eine Eingabe in dieser Zeit
nicht.

### Hex: Spracherkennung für Besprechungen (seit 0.31.0)

Das Manifest nennt Hex als eigenen Teil `hex` (Version, `policy: "exact"`, Dateien für
`darwin-arm64`, `windows-x64`, `windows-arm64`). `build.mjs --wrap-hex beta` holt sie aus dem
Release-Feed von Hex (`anoma.ly/release/hex/desktop/stable.json`), prüft sie gegen dessen
Prüfsummen und legt sie in das Release `hex-v<Version>` dieses Repositorys: macOS `Hex.zip`
unverändert, Windows `hex.exe` und `hex.com` je Architektur in einer ZIP-Datei.

Der Lauf legt Hex **ohne Installer** nach `~/.brain-setup/hex` (macOS mit `ditto`, damit die
Signatur bleibt). Der Installer von Hex legte unter Windows einen Startmenü-Eintrag und einen
Eintrag unter „Apps“ an; der eigene Ordner hat beides nicht und ist unter macOS nicht in
Launchpad oder Spotlight. Läuft gerade eine Aufnahme, wartet ein neuer Stand von Hex bis zum
nächsten Lauf. Solange Hex oder sein Modell vorbereitet wird, fragt das Fenster alle 5 s
nach (seit 0.31.1); ein Klick auf den Eintrag prüft vorher noch einmal. Fehlt Hex noch (ein Update
bringt es erst nach dem Start des Fensters), fragt das Fenster alle 30 s, und der Eintrag erscheint
von selbst (seit 0.31.3; vorher erst nach einem Neustart der App).

Die App startet Hex und hält es am Leben (`keepHex`, alle 20 s ein `hex status`): unter macOS
`open -g -j -a Hex.app --args app --hidden`, damit macOS bei Mikrofon und Systemton nach Hex fragt
und nicht nach Brain Setup; unter Windows `hex.exe app --hidden`, losgelöst und ohne Fenster.
Danach setzt sie einmal je Version die Einstellungen (`hex settings set`): Diktat-Kürzel auf eine
Tastenkombination, die niemand drückt (Hex lässt es nicht abschalten; die linke Option-/Alt-Taste
allein startete Hex' eigenes Diktat mit eigener Anzeige), keine Töne, keine Anzeige, kein
Verlauf, Besprechungen nur auf Anstoß der App (`meetings.default_policy never_offer`), keine
Notizen durch ein Modell von Hex (`meetings.summaries off`; der Weg ginge an der PII-Prüfung
vorbei), Ton nach einem Tag, Besprechungen nach einer Woche weg, Ablage in `~/.brain-setup/hex/meetings`;
Windows ohne den Hörer für Kürzel (`enable_on_launch off`), macOS mit dem Menüleisten-Symbol nur
während einer Aufnahme und ohne Zeitzähler (Labs). Dann `hex model install parakeet_v3`.

Eine Aufnahme, in der niemand spricht, legt Hex nach der Umschrift in den Papierkorb; sie fehlt dann in
`hex meetings list`. Fehlt sie dreimal hintereinander, während Hex nichts tut, meldet die App »In der
Aufnahme wurde nichts gesprochen erkannt.« (`awaitMeeting`; bis setup 0.42.21 wartete sie 30 Minuten und
nahm so lange keine neue Aufnahme an).

Nach jeder fertigen Mitschrift zeigt Hex oben rechts ein eigenes Feld (»Transkript kopieren«, 15 s, unter dem
Mauszeiger ohne Ende); eine Einstellung dagegen hat es nicht. Darum beendet die App Hex, sobald sie die
Mitschrift gelesen hat (`hex quit`, ohne `--force`), und startet es gleich wieder (`hexFresh`, seit setup
0.42.23); bis es bereit ist, zeigt der Eintrag „wird vorbereitet …“.
Seit setup 0.42.24 schaut die App nach, ob das neue Hex wirklich läuft, und startet es sonst noch einmal
(auf win-test kam es 2 von 7 Mal erst nach rund 20 s). Seit 0.42.25 gilt der Eintrag schon ab der fertigen
Mitschrift als „wird vorbereitet …“; davor zeigte er bis zu 2 s lang »bereit«, und ein Klick wurde abgelehnt.

Selbst-Updates von Hex lassen sich ohne Administratorrechte nicht abschalten (die Richtlinie
`HKCU\Software\Policies\Anomaly\Hex` verweigert Windows dem Nutzer, unter macOS bräuchte sie ein
Profil). Neue Versionen kommen über das Manifest; was Hex selbst nachlädt, ist offen (docs/plan-hex.md).

## 5. Wie die `opencode.json` zusammengeführt wird

Die Datei wird nicht neu geschrieben, sondern **an Ort und Stelle** geändert: Ersetzt werden
nur die Zeichen des Werts, um den es geht. Kommentare, Reihenfolge der Schlüssel, Einrückung
und Zeilenenden bleiben, wie der Nutzer sie geschrieben hat. Ein Wert, der inhaltlich schon
stimmt, wird nicht angefasst – ein Lauf ohne Abweichung lässt die Datei Byte für Byte.

| Art | Im Manifest | Verhalten |
|---|---|---|
| Erzwungen | `settings` ohne `mode` (heute `$schema`, `enabled_providers`, `provider.llmrouter`, `agent.Chat`, `agent.build.hidden`) | wird immer auf den Soll-Stand gesetzt, als Ganzes: ein Modell, das dort nicht mehr steht, verschwindet |
| Vorgabe | `settings` mit `"mode": "default"` (heute `model`, `small_model`, `default_agent`) | wird gesetzt, wenn nichts dasteht, und folgt dem Manifest, solange der Wert noch der ist, den `brain-setup` zuletzt geschrieben hat. Hat der Nutzer ihn geändert, bleibt seiner |
| Plugins | `plugins` | ein Eintrag wird am Paket **ohne Version** erkannt (`…opencode4brain.git`, `…opencode4brain.git::path:wiki`, `…opencode4brain.git::path:make-it-click`) und samt Optionen ersetzt; fehlt er, kommt er ans Ende. Doppelte Einträge desselben Plugins gehen, ebenso ein Plugin, das aus dem Manifest verschwindet |
| Entfernt (seit 0.30.3) | `remove`: Liste von JSON-Pointern | was dort steht, wird gelöscht. Ein Konnektor (`/mcp/servers/<name>`) nimmt seine Regeln mit (`permissions` `<name>_*`, `policies` `mcp.use`); ein leeres `mcp.servers` geht auch. Ältere Versionen lesen den Schlüssel nicht. Erster Fall: die Demo-Bank (Beta 149) |
| Alles andere | – | wird nie angefasst: weitere Provider (sie bleiben aber unsichtbar, siehe unten), MCP-Server, Tasten, Berechtigungen, eigene Plugins |

Die Optionen der Plugins gehören zum erzwungenen Teil, auch `localModels`: Welche
Modelle Klartext sehen dürfen, soll kein Gerät für sich anders regeln.

**make-it-click als eigenes Plugin** (seit opencode4brain 0.19.0): Skill und Erklärvideos kommen
aus `…opencode4brain.git#make-it-click-v<Version>::path:make-it-click`, einem dritten Eintrag
unter `plugins` ohne Optionen. Es baut auf der Python-Umgebung von opencode4brain auf
(`python-env`) und übernimmt, was 0.18.0 eingerichtet hat: den Skill in
`skills/make-it-click` und die Umgebung `python-env/video` (dort wird nichts neu geladen).
opencode4brain ab 0.19.0 lässt beides liegen; fehlt der Eintrag im Manifest, bleibt der Skill
mit dem Stand von 0.18.0 stehen.

**Nur die Modelle des Routers** (seit Stand 35, 04.12.2026): `enabled_providers` = `["llmrouter"]`
ist erzwungen. Ohne die Einstellung bietet opencode in der Modellauswahl (Chat im Fenster,
Desktop, Terminal) auch seine kostenlosen Modelle und Anbieter mit einem Schlüssel aus der
Umgebung an (etwa Mistral), an Router und PII-Schutz vorbei. Geprüft mit opencode 2.4.3 und 2.4.4:
danach nur noch die Router-Modelle.

Ebenso die Ordner des Modells (seit 2026-12-01, Stand 7): `folders.work` = `.opencode/work`
(Hilfsdateien, darunter ein Ordner je Chat) und `folders.output` = `Ergebnisse` (Dokumente,
Berichte), beide **im Verzeichnis, in dem der Chat läuft**. Läuft ein Chat in keinem Projekt
(Benutzerordner, Laufwerksstamm) oder lässt sich dort nicht schreiben, gelten die Vorgaben
`%TEMP%\opencode` bzw. `~/Documents/opencode` (Regeln: `docs/pii-schutz.md`, „Ordner des
Modells“). Für jedes Modell gleich, lokal wie in der Cloud.

**Kaputte Datei.** Ist die vorhandene `opencode.json` kein gültiges JSON (das fehlende Komma
vom 29.11.2026), lädt opencode ohne jede Meldung kein Plugin. `brain-setup` ändert eine solche
Datei nicht, nennt aber Zeile und Spalte.

Gibt es nur eine `opencode.jsonc`, wird diese bearbeitet.
## 6. Das Manifest

```json
{
  "schema": 3,
  "serial": 2,
  "channel": "stable",
  "setup":    { "version": "0.2.0", "files": { "darwin-arm64": { "file": "…", "url": "…", "sha256": "…" } } },
  "opencode": { "version": "2.6.4", "policy": "exact",   "files": { … } },
  "git":      { "version": "2.56.1.2", "policy": "minimum", "files": { "windows-x64": { … }, "windows-arm64": { … } } },
  "config": {
    "settings": [
      { "path": "/model", "value": "llmrouter/rhapsody-4.1", "mode": "default" },
      { "path": "/provider/llmrouter", "value": { … } }
    ],
    "plugins": [ { "package": "git+https://…#v0.19.0", "options": { … } }, "git+https://…#wiki-v2.0.0::path:wiki",
                 "git+https://…#make-it-click-v1.0.0::path:make-it-click" ],
    "credentials": [
      { "file": "llmrouter.url", "label": "Adresse des LLM-Routers", "example": "https://router.example/v1" },
      { "file": "llmrouter.key", "label": "API-Schlüssel für den LLM-Router", "secret": true }
    ]
  },
  "admin": { "salt": "…", "iterations": 600000, "hash": "…" },
  "identity": { "urlFile": "piivault.url", "path": "/v1/me", "keyFile": "nutzer.key" },
  "usage":    { "urlFile": "llmrouter.url", "path": "/usage/summary", "keyFile": "llmrouter.key" },
  "report":   { "urlFile": "llmrouter.url", "path": "/devices/report", "keyFile": "llmrouter.key", "userKeyFile": "nutzer.key" },
  "readyTimeoutSeconds": 900,
  "checks": [
    { "name": "LLM-Router", "urlFile": "llmrouter.url", "path": "/models", "keyFile": "llmrouter.key" },
    { "name": "PII-Dienst", "urlFile": "piivault.url", "path": "/health" }
  ]
}
```

| Feld | Bedeutung |
|---|---|
| `admin` | PBKDF2-SHA256-Hash des Admin-Schlüssels (Abschnitt 11); nie der Schlüssel selbst |
| `identity`, `usage`, `report` | welche Dienste die App fragt: wer der Nutzer ist, was der API-Schlüssel gekostet hat, wohin das Gerät seinen Zustand meldet. Adresse und Schlüssel kommen aus den genannten Dateien |
| `schema` | Format des Manifests, heute 3. Ein Programm, das das Format nicht kennt, aktualisiert nur sich selbst |
| `beta` | nur in `stable.json`, seit dem Release-Skript vom 13.12.2026: der Stand von `beta.json`, aus dem `--promote stable` diesen Stand gemacht hat (`"beta": 132` bei stable 71). Signiert wie alles andere; brain-setup liest das Feld nicht (unbekannte Felder übergeht es). Der LLM-Router liest es, um die Testläufe aufzuräumen (`abnahme/README.md`, „Aufbewahrung im Router“) |
| `serial` | steigt mit jeder Veröffentlichung. Ein Gerät nimmt nie einen kleineren Stand an als den, den es schon hatte – auch **zurückrollen** heißt: neuer Stand mit höherer Nummer, der die alten Versionen nennt |
| `policy` | `exact`: genau diese Version; `minimum`: mindestens diese |
| `git` | PortableGit für Windows (nur `windows-x64`, `windows-arm64`): Git Bash, wo das Gerät keines hat (Abschnitt 4, „Windows: Git Bash als Shell“) |
| `files` je Plattform | `darwin-arm64`, `darwin-x64`, `windows-x64`, `windows-arm64`; `file` ist der Name im Spiegel, `url` die Herkunft, `sha256` die Prüfsumme |
| `path` | JSON-Zeiger in der `opencode.json` (`/provider/llmrouter`) |
| `config.credentials` | was abgefragt wird: `file` (Datei im Konfigurationsordner; endet sie auf `.url`, wird eine Adresse verlangt), `label` (die Frage), `secret` (Eingabe nicht anzeigen), `example`. Ohne diese Dateien wird keine `opencode.json` geschrieben. Das Manifest enthält nur die Fragen, nie die Werte |
| `config.pluginFiles` | seit 0.19.1: zu jedem Plugin (Schlüssel: das Paket wie in `config.plugins`) die ZIP-Datei seiner Veröffentlichung mit `file`, `url`, `sha256`, `size`. brain-setup lädt und prüft sie wie jede andere Datei, entpackt sie nach `~/.brain-setup/plugins/<Name>-<Version>` und trägt diesen Ordner statt der git-Adresse in die `opencode.json` ein (die Optionen bleiben); alte Ordner gehen nach einem gelungenen Lauf. Grund: opencode installiert `git+https://…` mit git, und das fehlt auf einem Mac ohne Apples Befehlszeilenwerkzeuge (dort ist `git` nur ein Platzhalter, der nach ihrer Installation fragt) – kein Plugin lud (gesehen 07.12.2026 in einer frischen macOS-Testmaschine). Ohne Eintrag bleibt die git-Adresse |
| `config.files` | Dateien mit festem Inhalt für alle Geräte; im öffentlichen Manifest unbenutzt und nie für Schlüssel |
| `deadline` | ab diesem Tag übergeht `update` eine laufende Sitzung |
| `checks` | Dienste, die erreichbar sein müssen: Adresse aus `urlFile` plus `path`; mit `keyFile` wird der Schlüssel mitgeschickt und muss angenommen werden. Geprüft nach der Eingabe der Zugangsdaten und von `doctor` |

**Zentral und lokal.** Im Manifest steht, was für alle gilt: Modelle samt Kosten und Grenzen
(`provider.llmrouter`), Vorgabe-Modelle, die Plugins mit Version und Optionen, die Versionen
von opencode. Adressen und Schlüssel stehen dort nicht; `provider.llmrouter` und die
Plugin-Optionen verweisen mit `{file:llmrouter.url}`, `{file:nutzer.key}` usw. auf die
lokalen Dateien.

**Signatur.** Neben jedem Manifest liegt `<Kanal>.json.sig`, eine Ed25519-Signatur über genau
diese Bytes. Der öffentliche Schlüssel ist ins Programm eingebaut (`setup/keys.go`, eine Liste,
damit ein Schlüssel gewechselt werden kann). Das ist der Kern der Sicherheit: Wer das Manifest
ändern könnte, bestimmte sonst, welches Programm installiert wird und welche Plugins laufen.
Weil die Prüfsummen aller Dateien im signierten Manifest stehen, ist gleichgültig, wer die
Dateien ausliefert.

Der **geheime Schlüssel** liegt nicht im Repository, sondern in
`~/.config/opencode4brain/setup-signing.key` auf dem Rechner, der veröffentlicht. Geht er
verloren, nimmt kein Gerät mehr einen neuen Stand an, bis ein neues Programm von Hand verteilt
ist – er gehört in eine Sicherung.

## 7. Quellen: GitHub und lokaler Update-Server

Eine Quelle ist eine Adresse (`https://…`, `http://…`), ein Ordner oder eine Freigabe. Unter
ihr liegen `<Kanal>.json`, `<Kanal>.json.sig` und, bei einem Spiegel, `files/<Datei>`.

- **GitHub** (Voreinstellung): Manifest aus
  `raw.githubusercontent.com/alexioklini/opencode4brain/main/setup/channels`, Dateien von den
  Veröffentlichungen (`setup-v…` hier, `v2.4.3` bei opencode).
- **Lokaler Update-Server**: jeder Webserver oder jede Freigabe, die einen Ordner ausliefert.
  `brain-setup mirror <Ordner>` füllt ihn mit dem Manifest und allen Dateien (`--platform
  windows-x64` begrenzt auf einzelne Plattformen; alles zusammen sind rund 1,7 GB). Auf dem
  Gerät: `brain-setup install --source http://updates.example/brain`. GitHub bleibt als
  Rückfall dahinter, außer mit `--no-github`.

Dateien werden zuerst im Spiegel gesucht, dann an ihrer Herkunft. Die Plugins selbst holt
opencode weiterhin von der Adresse, die im Manifest steht (heute GitHub).

**Kanäle.** `stable` und `beta` sind zwei Manifeste. `beta` ist der Prüfkanal: Auf ihm stehen nur
die beiden Test-VMs (`win-test`, `mac-test` auf den iMacs; Ablauf im InfraScout-Skill `test-vms`),
alle echten Geräte auf `stable`. Ein neuer Stand geht **immer zuerst nur nach `beta`** und wird auf
den Test-VMs geprüft; nach `stable` kommt er erst mit der Freigabe des Betreibers
(`--promote stable`, Abschnitt 8). Ein Gerät auf `beta` zeigt das im Fenster neben dem Stand
(„Stand 60 · Beta“); auf `stable` steht nur der Stand. Den Kanal eines eingerichteten Geräts hält
`~/.brain-setup/settings.json` (`"channel"`); bei der Einrichtung `--channel beta`. Jeder Kanal
zählt seinen Stand selbst; ein Gerät nimmt nie einen kleineren Stand als den angewandten an.
**Wechseln** (seit 0.41.4, `kanal.go`): im Admin-Bereich unter „Einstellungen des Geräts“ → „Kanal“ oder mit
`brain-setup channel stable|beta` (Admin-Schlüssel nötig). Das Gerät spielt sofort den Stand des anderen Kanals ein. Den Stand des
verlassenen Kanals merkt es sich (`serials` in `state.json`), damit der Rückweg geht und alte Stände trotzdem abgelehnt
werden. Ist der andere Kanal nicht erreichbar, ändert sich nichts. `brain-setup` selbst bleibt dabei auf der neueren Fassung.

**Tempo je Kanal** (Update-Dienst, `agent.go`, `paceFor`, seit 0.21.3):

| | `stable` (die 70 Geräte) | `beta` (die zwei Test-VMs) |
|---|---|---|
| Manifest holen | alle 2 min | alle 15 s (Runde 5 s); voll verglichen nur, wenn der Stand neu ist, sonst alle 2 min |
| Versatz je Gerät | bis 10 min (aus der Geräte-ID) | keiner |
| ohne laufenden Chat | sofort | sofort |
| mit laufendem Chat | Ankündigung, Update nach 5 min | Ankündigung, Update nach 30 s |
| neuer Versuch nach Fehler | 5 min × Versuch | 5 s × Versuch |
| Datei nicht ladbar (seit 0.41.4) | 1, 2, 5, 15, 30, dann alle 60 min | ebenso |
| nach der Anmeldung | erste Prüfung nach 2 min | nach 15 s |

Ein neuer Stand auf dem Router ist damit auf beiden VMs in unter 30 s (der Router liefert das
Manifest immer frisch; nur GitHub hält eine Kopie bis 5 min). Auf beiden Kanälen gilt: Startet sich
der Dienst für eine neue Version von brain-setup neu (macOS: launchd nach dem Ende, ohne
`--replace`), hinterlässt er den Auslöser `agent.trigger` und macht sofort mit dem Rest des Updates
weiter – Konfiguration, Plugins, Neustart von opencode. Bis 0.21.2 wartete dieser Rest bis zur
nächsten Runde (auf der Mac-VM blieb der Skill so über 5 min alt).
## 8. Veröffentlichen

```sh
node setup/build.mjs                    # alle Programme nach release/setup/
node setup/build.mjs --publish beta     # dazu: neue Version in channels/beta.json, Stand +1, signiert
node setup/build.mjs --sign beta        # nach einer Änderung von Hand: Stand +1, signiert
node setup/build.mjs --promote stable   # nach Abnahme und Freigabe: beta.json → stable.json, signiert
                                        # (--bereiche a,b; --ohne-abnahme "<Begründung>")
```

Der Bau braucht Go und, für macOS, die Xcode-Befehlszeilenwerkzeuge (cgo für Symbol und
Fenster), mit macOS 13 als Mindestversion (`MAC_MIN`; ohne sie nahm cgo die Version des
Bau-Macs, und macOS 27.2.1 startete die App nach einem Update nicht neu – seit 0.31.2 prüft der
Bau sie mit `vtool`). Er läuft `go vet` (macOS und Windows) und `go test` vorher und legt ab. Die beiden
Windows-Programme tragen seit 0.4.0 das App-Symbol (Explorer, Taskleiste): `brain-setup winicon`
schreibt es als Ressource `setup/rsrc_windows_<arch>.syso` (9 Größen bis 256 px), Go bindet sie
ein, der Bau löscht sie danach wieder. Seit 0.19.2 steht in derselben Ressource ein Manifest mit
`asInvoker`: Windows hält ein Programm ohne Manifest, dessen Name „setup“ enthält, für ein
Installationsprogramm und verlangt Administratorrechte – die App startete dann gar nicht.

| Datei | Für |
|---|---|
| `brain-setup-darwin-arm64`, `brain-setup-darwin-x64` | macOS: Programm für Terminal, Selbst-Update und `install.sh`; enthält auch die App |
| `Brain-Setup-macOS-arm64.zip`, `Brain-Setup-macOS-x64.zip` | macOS: `Brain Setup.app` zum Doppelklicken (mit unserem Zertifikat signiert, Abschnitt 9) |
| `brain-setup-cli-windows-x64.zip`, `brain-setup-cli-windows-arm64.zip` | Windows: Konsolenprogramm `brain-setup.exe` für Terminal und `install.ps1` (im Manifest `windows-x64-cli`, `windows-arm64-cli`) |
| `brain-setup-app-windows-x64.zip`, `brain-setup-app-windows-arm64.zip` | Windows: `brain-setup-app.exe`, Symbol und Fenster ohne Konsolenfenster (im Manifest `windows-x64-app`, `windows-arm64-app`) |

Windows bekommt nie eine `.exe` zum Herunterladen, sondern immer eine ZIP-Datei: Firewalls
sperren `.exe`-Downloads. Zwei Programme braucht Windows, weil ein Programm dort entweder ein
Konsolen- oder ein Fensterprogramm ist – das eine würde beim Symbol ein schwarzes Fenster
öffnen, das andere am Terminal nicht warten und keine verdeckte Eingabe können. Bei der
Einrichtung holt jedes das andere nach, ein Update erneuert beide.

Den Teil `opencode` (die CLI, je eine ZIP-Datei von opencodes GitHub-Veröffentlichung für
macOS und Windows, x64 und arm64) schreibt jedes `--publish` mit Prüfsummen und Größen, wie
GitHub sie nennt; die Version steht in `setup/build.mjs` (`OPENCODE`, seit 0.36.0 `2.6.4`),
`--opencode <Version>` nimmt für einen Aufruf eine andere. `--opencode-show` zeigt den Teil nur.
Jedes `--publish` entfernt außerdem den alten Teil `desktop` (die Desktop-App, bis 0.35 aus der
Veröffentlichung `desktop-v<Version>`; ältere brain-setup ignorieren das Fehlen).

Genauso PortableGit (Teil `git`): Git for Windows liefert es als `PortableGit-….7z.exe`. Nach
einer neuen Version im Manifest (Version, Adressen, Prüfsummen und Größen von Git for Windows
eintragen) zippt `--wrap-git` die Dateien unverändert in die Veröffentlichung `git-v<Version>`
dieses Repositorys und trägt die ZIP-Dateien ein:

```sh
node setup/build.mjs --wrap-git beta,stable       # lädt, prüft, zippt, hängt an, signiert
```

`--verify` prüft auch die Dateien des Teils `git`.

Die Plugins kommen als ZIP-Dateien ihrer Veröffentlichungen auf die Geräte (`config.pluginFiles`,
Abschnitt 5). Nach jeder neuen Plugin-Version im Manifest – die Veröffentlichung mit ihrer
ZIP-Datei muss schon bestehen (`node build.mjs --zip`, `gh release create … <zip>`) – trägt
`--plugin-zips` Adressen, Prüfsummen und Größen von GitHub ein und signiert:

```sh
node setup/build.mjs --plugin-zips beta,stable    # je Plugin die eine ZIP-Datei seines Tags
```

Jedes Signieren zählt die Nummer des Kanals um eins hoch. Kommt im selben Stand auch ein neues
`brain-setup`, gehört `--plugin-zips` daher in denselben Aufruf wie `--publish` (dieselben Kanäle):
`node setup/build.mjs --publish beta --plugin-zips beta` – eine Signatur, die Nummer steigt einmal
(bis Beta 138 waren es zwei Aufrufe und zwei Nummern). Allein, für einen Stand nur mit neuen
Plugins, signiert `--plugin-zips` selbst; ein `--sign` danach braucht es nicht.

`--verify` prüft auch diese Dateien.

- **Jeder neue Stand – zuerst nur `beta`, dann `stable`:**
  1. Ändern und bauen (siehe unten), dabei **nur `beta`** schreiben: `--publish beta` (mit neuen
     Plugins im selben Aufruf `--publish beta --plugin-zips beta`), `--sign beta` usw. `stable.json`, `install.sh` und `install.ps1` bleiben
     unverändert, damit neue Einrichtungen weiter den geprüften Stand bekommen.
  2. Tags und Veröffentlichungen anlegen – die Dateien aus `release/setup/` **erst nach** `--publish`
     hochladen (`--publish` baut und signiert die Programme neu; eine neue Mac-Signatur ergibt bei
     gleicher Größe andere Bytes, Beta 140) –, `node setup/build.mjs --verify beta` (prüft bei
     brain-setup und den Plugin-Zips auch die Prüfsumme), committen, `main`
     pushen und **nur** `setup/channels/beta.json(.sig)` per InfraScout nach `~/.llm-router/updates/`
     auf dem M4 legen.
  3. Prüfen auf den Test-VMs (Skill `test-vms`: Bildschirm an, VM fortsetzen; danach Bildschirm aus,
     VM anhalten): Update selbst geholt („Stand N · Beta“), Version, Plugins, Fenster.
  4. **Abnahme** auf `mac-test` und `win-test` für jeden betroffenen Bereich
     ([`abnahme/README.md`](../abnahme/README.md)): `abnahme.py --liste <bereich>`, dann **jeder Fall
     als eigener InfraScout-Auftrag** (`abnahme.py --fall <bereich>/<id> --aus <Ordner>`), Bericht,
     Protokoll der App und Dateien nach jedem Fall ansehen, erst dann der nächste. Die GUI-Fälle
     (`[GUI]` in der Liste) bedienen das Fenster wie ein Mensch und laufen vom iMac aus mit
     `abnahme-gui --vm <vm> --plattform mac|windows --fall <bereich>/<id>`. Danach je VM und
     Bereich eine Zeile in `abnahme/protokoll.md` (Datum, Stand von `beta.json`, VM, Bereich,
     „n/m ok“, InfraScout-Sitzung, Hinweis), committen. Ändert sich ein Skill (Wissen, Erklären,
     Dokumente gestalten, Office-Dateien), dazu der Bereich `skills-wissen`: dieselben Bankfälle mit
     Rhapsody 4.1 und Canto 4, mit Fehlversuchen und Umwegen je Modell – eine Messung, keine
     Freigabesperre.
     Mit `--bericht` (Gast) bzw. `--bericht <ordner>` (`abnahme-gui` auf dem iMac) erscheint jeder
     Fall schon während des Laufs im LLM-Router unter „Tests“, mit Schritten, Ergebnis und Dateien
     (`abnahme/README.md`, „Ergebnisse im Router“); die Unit-Tests, den Katalog und dieses Protokoll
     schickt `python3 tools/testbericht.py`. Maßgeblich für die Freigabe bleibt `protokoll.md`.
  5. Ergebnis dem Betreiber berichten. Erst mit seiner Freigabe:
     `node setup/build.mjs --promote stable` (Inhalt von `beta.json` nach `stable.json`, eigener Stand
     +1, dazu `"beta"`: der Stand der abgenommenen Beta, signiert; `install.sh`/`install.ps1` nennen dann die neue Version). Es **verweigert** den
     Stand, wenn `abnahme/protokoll.md` für genau diesen Stand nicht auf beiden VMs „n/n ok“ für jeden
     Bereich hat (`--bereiche a,b`: nur die betroffenen; sonst alle aus `abnahme/bereiche.json`;
     `abnahme/gate.mjs`); nur `--ohne-abnahme "<Begründung>"` lässt ihn durch und schreibt die
     Begründung ins Protokoll. Dann `--verify stable`,
     committen, pushen, `stable.json(.sig)` auf den M4. Jedes Gerät nimmt den Stand
     innerhalb von etwa 12 Minuten (2 Minuten Prüfabstand plus ein fester Versatz von bis zu
     10 Minuten je Gerät, damit nicht alle zugleich laden) und kündigt ihn an, wenn gerade ein
     Chat läuft (Abschnitt 13); ohne Versatz und Ankündigung mit „Update erzwingen“ im LLM-Router.
  6. Scheitert die Prüfung, bleibt `stable` unberührt; der Fehler wird mit einem neuen `beta`-Stand
     behoben und wieder geprüft.
- **Neue Plugin-Version, neue opencode-Version, neue Modelle:** die Stelle in
  `setup/channels/beta.json` ändern (Tag des Plugins, danach `--plugin-zips beta` – das signiert schon;
  Version, Adressen und Prüfsummen aus `SHA256SUMS` der opencode-Veröffentlichung;
  `provider.llmrouter`, dann `--sign beta`), dann wie oben ab Schritt 2. Nur ein Signieren je Stand.
- **Neue Version von `brain-setup`**, in dieser Reihenfolge – sonst holt ein Gerät ein Manifest,
  dessen Dateien es noch nicht gibt:
  1. `setup/version.txt` erhöhen, `node setup/build.mjs --publish beta`, committen;
  2. Tag `setup-v<Version>` pushen (nur den Tag, noch nicht `main`) und die Dateien aus
     `release/setup/` (ohne die Ordner `app-*` und `win-*`) an die Veröffentlichung hängen;
  3. `node setup/build.mjs --verify beta` – jede Adresse muss mit der richtigen Größe
     antworten, sonst nichts verteilen;
  4. `main` pushen und `setup/channels/beta.json(.sig)` per InfraScout nach `~/.llm-router/updates/`
     auf dem M4 legen; prüfen und freigeben wie oben ab Schritt 3.
- **Admin-Schlüssel wechseln:** `brain-setup adminkey <neue Datei>` und den ausgegebenen Hash
  als `admin` in beide Manifeste, dann `--sign`. Der Schlüssel liegt heute in
  `~/.config/opencode4brain/setup-admin.key` auf dem Mac, der veröffentlicht.

Tests: `cd setup && go test .` – das Zusammenführen an Beispielen, ganze Läufe gegen ein Gerät
in einem temporären Ordner mit einem nachgestellten opencode (Einrichtung mit Abfrage und
Prüfung der Zugangsdaten, Admin-Schlüssel fehlt, falsch, am Terminal, laufende Sitzung,
Zurücknehmen, gefälschtes und veraltetes Manifest, falsche Prüfsumme, kaputte Datei,
Desktop-App, Spiegel), dazu Zustand, Kosten, Nutzer und Meldung gegen einen nachgestellten
Router sowie der Dienst der App (Token, Admin-Schlüssel, Aktualisieren aus dem Fenster).

## 9. Grenzen und Offenes

**macOS-Freigabe „Lokales Netzwerk“** (gesehen 04.12.2026 auf einem frisch eingerichteten MacBook
Air mit einer Beta von macOS): Liegen Router und PII-Dienst im lokalen Netz (`192.168.…`), darf
`Brain Setup.app` sie erst erreichen, wenn der Nutzer in Systemeinstellungen → Datenschutz &
Sicherheit → Lokales Netzwerk „Brain Setup“ einschaltet. Bis dahin zeigen App und Update-Dienst
„nicht erreichbar“, obwohl `install` und `doctor` im Terminal grün waren (das Terminal hat die
Freigabe schon). macOS bindet die Freigabe an die Signatur des Programms: Bis 0.11.4 trug es die
Kennung `a.out` (so signiert Go), und die Freigabe griff auf dem Air nicht. Mit der Kennung
`dev.opencode4brain.setup` (seit 0.11.5) hält sie auch, wenn das Programm wechselt. Wer vor 0.11.5
eine Freigabe gegeben hat, schaltet „Brain Setup“ nach dem Update einmal aus und wieder ein, falls
die App „nicht erreichbar“ meldet. Nach dem Einrichten eines Macs auf die Freigabe hinweisen.

**Signatur der macOS-App: unser eigenes Zertifikat (seit 0.25.3).** Kalender »Vollzugriff« und
Festplattenvollzugriff bindet macOS an die *designated requirement* der App. Ad hoc signiert (0.11.5
bis 0.25.2) ist das der Hash des Programms – jedes Update fragte beide noch einmal (gesehen
0.24.8 → 0.25.0 → 0.25.1); »Lokales Netzwerk« und die Mail-Automation hielten, weil sie nur die
Kennung brauchen. Seit 0.25.3 signiert der Bau die App mit dem selbst signierten Zertifikat
»opencode4brain Brain Setup« (Code Signing, 10 Jahre, kein Apple-Developer-ID), die Anforderung ist
für jede Version dieselbe:

```
designated => identifier "dev.opencode4brain.setup" and certificate leaf = H"e8e025d0975885410c9db123bcbc2c7febf1ff10"
```

- **Zertifikat und Schlüssel:** einmal je Build-Mac `setup/signing/make-cert.sh`. Schlüssel,
  Schlüsselbund, sein Passwort und eine verschlüsselte `.p12`-Sicherung liegen in
  `~/.config/opencode4brain/signing/` (0700/0600), nie im Repo; im Repo nur `brain-setup.cer` und
  `brain-setup.sha1` (die Geräte vergleichen damit). Neuer Build-Mac: den Ordner kopieren und
  `make-cert.sh --restore` (neuer Schlüsselbund aus der `.p12`). Ein **neues** Zertifikat hieße:
  jeder Mac fragt noch einmal.
- **Bau** (`build.mjs`, `setup/signing/sign.mjs`): signiert wird das Programm *in* der App
  (`codesign --keychain … --identifier dev.opencode4brain.setup -r=…`, ohne Zeitstempel), dadurch
  versiegelt seine Signatur `Info.plist` und `_CodeSignature/CodeResources` (die Hashes des
  Symbols). Das Programm des Release (`brain-setup-darwin-*`, Prüfsumme im Manifest) ist dieses
  signierte aus der App. Der Bau legt zur Probe eine App an, wie ein Gerät sie schreibt, und bricht
  ab, wenn `codesign --verify --deep --strict -R=…` scheitert oder `codesign -d -r-` nicht die
  Anforderung oben zeigt. Fehlt der Schlüsselbund, bricht der Bau ab; nur zum Entwickeln
  `BRAIN_SETUP_ADHOC=1` (ad hoc, mit `--publish` verweigert).
- **Ohne gehärtete Laufzeit** (`--options runtime`): Sie ist nur für die Beglaubigung durch Apple
  nötig, die es ohne Developer ID nicht gibt, und verlangte Berechtigungen für Kalender, Apple
  Events und Mikrofon – ohne sie lehnte macOS die Anfragen ab, ohne zu fragen.
- **Gerät:** Das Update bringt nur das Programm. brain-setup schreibt `Info.plist`, Symbol und
  `CodeResources` Byte für Byte wie der Bau (`signing_darwin.go`) – nach einem Update schreibt sie
  das *neue* Programm selbst (`makebundle`), denn nur es kennt seine Dateien. Trägt das Programm
  unsere Signatur und die App ist gültig, signiert brain-setup nichts. Ad hoc (mit einer Zeile im
  Protokoll) nur noch für ein Programm ohne unsere Signatur oder eine App, zu der die Signatur
  nicht passt – damit die App läuft und »Lokales Netzwerk« hält.
- **Übergang:** Das Update von 0.25.2 oder älter signiert das neue Programm noch nach alter Art ad
  hoc. 0.25.3 merkt das beim ersten Lauf, lädt sein Programm laut Manifest noch einmal und legt es
  mit unserer Signatur ab (einmal je Version, Merker `~/.brain-setup/signature-<Version>`). Das
  erste Update auf die signierte Version fragt Kalender und Festplattenvollzugriff also **noch
  einmal**, danach nie mehr.
- **Gatekeeper** kennt das Zertifikat nicht: Für eine im Browser geladene App gilt weiter die
  Warnung unten.

Erprobt am 01.12.2026 am Mac mit echtem opencode 2.4.3 in eigenen, leeren Benutzerordnern
(eigener Dienst auf eigenem Port):

- Kommandozeile: `install` fragte die vier Zugangsdaten ab (Schlüssel ohne Anzeige), prüfte sie
  gegen den echten Router und PII-Dienst, lud die CLI von GitHub, legte die `opencode.json` an;
  beide Plugins geladen, `doctor` in Ordnung.
- App, im Browser durchgeklickt: Einrichtungs-Assistent von leerem Ordner bis „Alles in
  Ordnung“ (falscher und richtiger Admin-Schlüssel, Verbindungsprüfung, Installation, Start
  bei der Anmeldung); Doctor; Assistent „Beheben“ mit einem absichtlich falschen
  Router-Schlüssel.
- App als echtes Programm aus `Brain Setup.app`: Symbol und Fenster starten, die Seite lädt,
  ein zweiter Start übergibt an den ersten, Beenden schließt beides.
- Meldung an den Router und Kostenabfrage gegen eine lokale Test-Instanz des Routers 0.1.279.

Update-Dienst (0.4.0), erprobt am 01.12.2026 nur in den Tests gegen ein nachgestelltes opencode
und einen nachgestellten Router (Warten auf die Chat-Pause, Einspielen, Zurücknehmen ohne
Wiederholung, vom Router erzwungen während eines Chats, schon aktuell) sowie die Router-Seite
„Geräte“ mit Beispielgeräten. **Nicht erprobt:** der echte LaunchAgent bzw. Run-Eintrag, der
Neustart des Dienstes nach einem Selbst-Update, die Meldungen in opencode-TUI und -Desktop mit
echtem opencode.

Auf einem Gerät im Alltag eingerichtet ist `brain-setup` noch nicht.

- **Windows ist unerprobt.** Das Programm wird für Windows gebaut, gelaufen ist es dort noch
  nicht. Betroffen sind vor allem: Symbol im Infobereich und Fenster (WebView2; ohne die
  Laufzeit öffnet sich die Seite im Browser), das Nach-vorne-Holen der Desktop-App, die Version
  der Desktop-App aus der Registrierung, der stille Installer, Terminal (Windows Terminal oder
  Konsole) und die verdeckte Eingabe der Schlüssel.
- **Das Fenster und das Menüleisten-Symbol habe ich nicht gesehen**, nur geprüft, dass sie
  starten und die Seite laden (ohne Bildschirmaufnahme-Recht). Einsetzen mit ⌘V im Fenster
  hängt am Bearbeiten-Menü, das die App selbst anlegt.
- **Kosten und Geräteübersicht brauchen den Router ab 0.1.279.** Ältere Router antworten mit
  404; die App zeigt dann „Kosten nicht abrufbar“.
- **Der Admin-Schlüssel schützt nicht vor dem Nutzer selbst.** Wer auf seinem Konto Dateien
  ändern kann, kann auch `opencode.json` oder die Programme von Hand ändern; der Schlüssel
  verhindert, dass dies über brain-setup ohne Administrator geschieht.
- **Das Entfernen der echten Desktop-App und die Verknüpfungen über COM** sind mit
  nachgestellten Schritten getestet; das echte Entfernen (macOS, Windows-Deinstaller) und die
  echten `.lnk`-Dateien prüfen die Test-VMs (`docs/opencode-2.6.4-migration.md`).
- **Ein früher mit npm installiertes opencode** (`@opencode/cli`, `opencode-ai`) steht oft im
  Suchpfad vor `~/.opencode/bin`; `doctor` und der Zustand melden es, `remove-other` bzw.
  „Beheben“ entfernt es (`npm uninstall -g …`, dann verwaiste Starter in npms Ordner, aber nur
  solche, deren Paket weg ist). Erkannt wird nur npm; andere Wege (Homebrew, Scoop) bleiben Handarbeit.
- **`brain-setup` steht nicht im Suchpfad.** Der Aufruf ist `~/.brain-setup/brain-setup update`.
- **Die Zugangsdaten liegen als Klartext-Dateien** im Konfigurationsordner (nur für den Nutzer
  lesbar), nicht im Schlüsselbund: opencode liest sie über `{file:…}` selbst.
- **Nicht signiert für Gatekeeper und SmartScreen.** Die Installationsskripte laden das
  Programm ohne Browser, dabei entsteht keine Quarantäne-Markierung. `Brain Setup.app` und
  `brain-setup-app.exe` aus einer im Browser geladenen ZIP-Datei lösen die Warnung des Systems aus (macOS:
  Systemeinstellungen → Datenschutz & Sicherheit → „Dennoch öffnen“).
- **Plugins über einen Zweig statt eines Tags** aktualisiert opencode nicht von selbst (Test
  vom 30.11.2026); das Manifest nennt deshalb immer einen Tag.

## 10. Die App „Brain-Agent“

Für Nutzer heißt die App seit 0.4.2 **Brain-Agent** (Fenstertitel, Kopf, Symbol-Menü,
Tooltip, Meldungen in opencode); opencode ist der Harness darunter und erscheint nur noch im
Admin-Bereich, wo es technisch gemeint ist. Programm und Pfade heißen weiter `brain-setup`
bzw. `Brain Setup.app`.

Start: `Brain Setup.app` (macOS, nach der Einrichtung in `~/Applications`, auch über
Launchpad), `brain-setup-app.exe` (Windows) oder `brain-setup app`. Läuft schon eine, holt
ein zweiter Start nur deren Fenster nach vorne. Ob ein Aufruf ohne Befehl die App oder die
Hilfe meint, entscheidet die Eingabe: nur ein echtes Terminal gilt als Terminal. Finder und
`open` starten mit `/dev/null`, das bis 0.9.9 ebenfalls als Terminal galt – ein Doppelklick
zeigte dann nur die Hilfe, und es öffnete sich nichts (behoben in 0.9.10).

**Was die App öffnet, kommt nach vorne (Windows).** Ordner und Dateien im Explorer (»Im Ordner
zeigen«, »Ordner öffnen« eines Chats, Ergebnisse, Excel-Export, Wissen-Fundstellen), Links aus dem
Chat (Browser, `file:`, Programme), Mails/Termine in Outlook, Notepad, Terminal und die
Desktop-App erscheinen vor dem Brain-Agent-Fenster, nicht dahinter. Windows lässt nur den Prozess
ein Fenster nach vorne holen, der gerade den Vordergrund hat – das ist das Fenster
(`brain-setup window`), nicht der Dienst hinter dem Symbol, der die Programme startet; der
Explorer gibt den Ordner zudem an den laufenden Shell-Prozess weiter. Deshalb ruft die Seite vor
jeder Anfrage, die der Nutzer per Klick oder Taste auslöst (auch im Chat-Rahmen; nicht beim
Abfragen im Hintergrund), die Bindung `brainForeground` des Fensters auf
(`AllowSetForegroundWindow(ASFW_ANY)`, `ui/app.js` `inFront`, `window_windows.go`), und der Dienst
startet jedes solche Programm über `startInFront` (`place_windows.go`, ebenfalls
`AllowSetForegroundWindow` – wirkt bei Klicks im Symbol-Menü). macOS bleibt unverändert (`open`).

**Symbol** in der Menüleiste bzw. im Infobereich, Farbe nach Zustand (macOS: schwarz bei
„in Ordnung“, farbig sonst; Windows: das App-Symbol, das Quadrat rot/orange bei Problemen).
Seit 0.11.3 ist das Motiv ein Funkeln – ein großer und ein kleiner vierzackiger Stern, weiß
auf einem Verlauf von Blau nach Violett – statt des Schilds, das wie ein Virenschutz aussah (seit 0.11.4 auch das Logo oben im Fenster).
Seit 0.14.0 sehen Fenster und eingebetteter Chat aus wie die Claude-App: warme, ruhige Farben
(cremeweiß bzw. warmes Anthrazit), die Systemschrift auch im Chat (statt Inter), Überschriften ohne
Großbuchstaben, Symbole einfarbig in dünner Linie ohne farbige Kästchen. Auch das Logo oben im
Fenster ist nur noch das Funkeln in Textfarbe, Agenten-Bilder und Kategorie-Punkte sind grau;
farbig bleiben nur Zustände (grün/gelb/rot), Links und das App-Symbol in Dock, Taskleiste und
Menüleiste. Die Farben des Chats setzt `setup/ui/embed.css` über Variablen von opencodes
Oberfläche – nach einem opencode-Update prüfen, ob sie noch greifen. Seit 0.22.8 (opencode 2.5.1)
blendet `embed.css` außerdem aus, was der Chat von seinem eigenen Innenleben zeigt: die Trennlinie
„Zu <Modell> gewechselt“ (auch am Anfang eines neuen Chats), die eingeklappte Gruppe
„Aktualisierungen“, die nur solche Hinweise enthält, und die Wahl der Modellvariante („Default“)
im Eingabefeld – das Modell steht über dem Chat; in der bisherigen Ansicht bietet die App keine Varianten an. Die eigene Chat-Ansicht (seit 0.35.9) zeigt neben dem Modell die Auswahl »Denken« (opencodes Modellvarianten, z. B. low/medium/high als »wenig/mittel/viel«, dazu »Standard«), nur wenn das Modell Varianten hat. Im Fenster
„Skills/Konnektoren in diesem Chat“ reicht die Liste bis an den unteren Fensterrand; was nicht
hineinpasst, blendet unten aus, damit klar ist, dass es weitergeht. Seit 0.22.9 spricht opencodes
Oberfläche im Fenster Deutsch („Beliebige Frage stellen, / für Befehle …“ statt „Ask anything, / for commands …“): `scheme.js`
legt vor opencodes Skripten die Sprache `de` unter `opencode.global.dat:language` ab (opencode ≥ 2.5
nimmt sonst die Sprache des Systems).
Seit 0.23.0 (Beta-Manifest) heißt der Agent im Eingabefeld „Chat“ statt opencodes eingebautem
„Build“: Das Manifest legt einen eigenen Hauptagenten `Chat` mit denselben Rechten an (opencode gibt
jedem Agenten ohne eigene Regeln alles frei außer `.env`-Dateien; dazu `question: allow` wie bei
`build`), macht ihn mit `default_agent` (Vorgabe) zum Standard und blendet `build` mit `hidden: true`
aus. `build` bleibt bestehen: Agenten und ältere Chats, die ihn ausdrücklich nennen, laufen weiter.

**Löschen und Verschieben fragen nach (Beta 166, Betreiber-Entscheidung 16.12.2026, »Stufe A«).**
opencode erlaubt jedem Agenten ohne eigene Regeln alles ohne Rückfrage. Der Agent `Chat` fragt
seitdem vor Shell-Befehlen, die löschen oder verschieben: `rm`, `rmdir`, `unlink`, `shred`, `mv`,
`del`, `erase`, `rd`, `move`, `Remove-Item`, `Move-Item`, `find … -delete`, `git clean`
(`permission.bash` im Manifest: zuerst `"*": "allow"`, dann diese Muster mit `ask` – bei opencode
gilt die letzte passende Regel). Der Chat hält an und zeigt opencodes Rückfrage (einmal, immer,
ablehnen). **Seit Beta 169 (Plugin 0.26.2) nicht im eigenen Arbeitsordner:** Nennt ein solcher Befehl
nur Pfade in `<Chat-Ordner>/.opencode/work` (Hilfsskripte und Zwischendateien des Modells), lässt das
Plugin ihn ohne Rückfrage durch (opencodes Hook `permission` `evaluate`, `src/programme.js`
`progWorkAllowed`). Ein Pfad außerhalb, eine Variable, ein `cd` in derselben Zeile oder ein Befehl,
den opencode nicht zerlegen konnte, lässt die Rückfrage stehen. Anlass: Abnahme von Beta 168, beide
VMs – Rhapsody benannte sein eigenes `inspect.py` mit `mv` um, die Rückfrage wartete, der Chat hing.
Wo niemand vor dem Chat sitzt, macht opencode aus der Rückfrage eine Ablehnung (nichts hängt).
**Seit Beta 170 (Plugin 0.27.0, `src/rueckfrage.js`, Plan: [plan-rueckfragen.md](plan-rueckfragen.md))**
fragt der Chat nur noch, wenn etwas verloren gehen könnte und sich das nicht sichern lässt. Ohne
Rückfrage gehen durch: alles unter `<Chat>/.opencode`, im Temp-Ordner und in den Ergebnissen von
brain-mail; was erst nach Beginn des Chats entstand; `rmdir` auf leere Ordner; Verschieben an einen
freien Ort. Alles Übrige, was gelöscht oder überschrieben würde, kopiert das Plugin zuerst in den
**Brain-Papierkorb** `~/.brain-setup/papierkorb/<Datum>/<Zeit>-<n>/` (mit `liste.json`: Ort, Zeit, Chat,
Befehl; Dateinamen in ihrer Schreibweise) und lässt den Befehl dann zu – bis 500 MB und 5000 Dateien
je Befehl, 30 Tage aufbewahrt. Gefragt wird noch bei: Zeilen, die opencode nicht zerlegen konnte,
`cd` in derselben Zeile, Variablen, Mustern über mehrere Ordner, mehr als den Grenzen, `find -delete`,
`git clean`, mehreren Quellen in eine Datei.
**Seit Beta 304 (Plugin 0.36.45)** fragt der Chat auch, bevor `cp`, `copy` oder `Copy-Item` eine Datei
ersetzt, die schon vor dem Chat da war (Betreiber, 25.12.2026; Anlass: auf mac-test ersetzte Lyric eine
Vorlage). Nicht gefragt wird bei eigenen Dateien des Chats, gleichem Inhalt und Zeilen, deren Ziel sich nicht
bestimmen lässt (dann wie bisher). Nach »Immer erlauben« und wo niemand antworten kann, wird die ersetzte
Datei zuerst in den Papierkorb kopiert.
Ein Sicherheitsgurt gegen Versehen, keine Sperre: Ein Skript, das selbst löscht
(`python -c "os.remove(…)"`), fragt nicht. Nur `Chat`: spezialisierte Agenten, KI-Applikationen
und alles, was ohne Nutzer läuft (Zeitpläne, »Automatisch aktualisieren«, zentrale Ausführung),
bleiben ohne Rückfrage – dort säße niemand davor. Die festen Sperren des Plugins (Zugangsdaten,
Mail und Kalender, Wissen, PII) gelten unabhängig davon.
Einen Anzeigenamen für eingebaute Agenten kennt opencode 2.5.1 nicht. Die Modelle heißen ohne
Zusatz in Klammern und seit 0.37.7 ohne Versionsnummer („Rhapsody“, „Canto“), im Manifest wie im
Router – das Manifest wählt ein Modell nur über diesen Anzeigenamen, der API-Key entscheidet, welches
Modell dahinter läuft. Welches Modell Vorgabe ist, sieht man daran, dass es in einem neuen Chat
gewählt ist. Wo „lokal“ oder „Cloud“ für eine Entscheidung zählt, sagt es die Seite selbst
(Übersetzungen: Lokal/Cloud; Wissen: „Canto (lokal)“/„Rhapsody (Cloud)“ in der Wahl).
Ist nicht alles in Ordnung, zeigt ein rundes Abzeichen rechts unten das Zeichen des Zustands
(Pfeil: Update, Ausrufezeichen: Problem oder Einrichtung, drei Punkte: wird ermittelt). Das
Fenster öffnet seit 0.11.3 mit 1400 × 900 (vorher 1060 × 800), höchstens 92 % der freien
Bildschirmfläche, damit Chatliste und Chat nebeneinander Platz haben. Menü:

- Zustand in einer Zeile, Kosten heute und 30 Tage
- „Terminal Agent öffnen“ – neue Sitzung im Benutzerordner (macOS: Terminal; Windows:
  Windows Terminal, sonst eine Konsole)
- „Fenster öffnen …“; „Beenden“. Prüfen und Aktualisieren gibt es nur im Admin-Bereich.

**Fenster** (seit 0.7.0): links eine Liste, rechts der Chat oder die gewählte Seite – ohne
eigenes Terminal-Fenster. Das bleibt möglich („Stattdessen im Terminal“, „Im Terminal
weiterführen“).

| Links, von oben | Inhalt |
|---|---|
| **Neuer Chat** | legt im gewählten Ordner einen Chat an und öffnet ihn rechts; das Ordner-Symbol daneben bietet die Ordner der letzten Chats, „Anderer Ordner …“ (Ordnerdialog des Fensters selbst, damit er vorne erscheint) und Terminal bzw. Desktop-App. Ein neuer Chat, in den niemand schreibt, wird beim Verlassen wieder gelöscht. Über dem Chat zeigt der Ordnerknopf ab 0.33.5 auch »Weitere Ordner für diesen Chat«: „Ordner freigeben …“ (Ordnerdialog), je Ordner „Lesen und schreiben“ oder „Nur lesen“, „Mit Unterordnern“ (Vorgabe) oder ab 0.33.6 „Nur dieser Ordner, ohne Unterordner“, und „Nicht mehr freigeben“ (`POST /api/chat/folders`, `ordner_chat.go`; Regeln der Sitzung und ihrer Unter-Chats); sonst arbeitet der Chat nur in seinem Ordner, seinen Hilfs- und Ergebnisordnern (Plugin 0.29.0, `src/ordner.js`). Den ganzen persönlichen Ordner oder ein Laufwerk gibt man nicht frei. Ein Agentenlauf darf die Ordner und Dateien aus seinem Formular. Ohne gewählten Ordner (oder mit dem persönlichen Ordner) bekommt jeder neue Chat ab 0.33.4 einen eigenen, neuen Ordner `~/Brain Agent/Chats/<JJJJ-MM-TT HH.MM.SS>` (Betreiber-Entscheidung 2026-12-17: ein Chat arbeitet nie im ganzen persönlichen Ordner); ein leer verworfener Chat nimmt seinen leeren Ordner mit. ⌘N/Strg+N |
| **Automationen** (aufklappbar) | die opencode-Automationen; aktive vor pausierten, darin der nächste Lauf zuerst, Ereignis-Auslöser danach; roter Punkt, wenn der letzte Lauf scheiterte. Rechts: Plan (Agent, Auslöser, nächster und letzter Lauf) und letzte Läufe, jeder als Chat zu öffnen; „Jetzt ausführen“ bei Zeitplan-Agenten; Pausieren/Fortsetzen nur bei eigenen Automationen (die der Agenten plant die IT im Router) |
| **KI-Applikationen** | seit 0.20.0 der Ort zum Benutzen: „Zum Ansehen“ (KI-Applikationen mit Stand) und „Zum Starten“ (die übrigen Agenten nach Kategorie in der Reihenfolge des Routers). Rechts die Eingabe; „Starten“ öffnet den Lauf sofort als Chat. „Alle Läufe“ führt zur Historie (Abschnitt 14, 14.6) |
| **Agenten** (aufklappbar) | anlegen und verwalten: „Eigene Agenten“, bei Verantwortlichen „Verwalten“ |
| **Braucht dich** | Chats, die auf eine Freigabe oder Rückfrage warten, dann gescheiterte der letzten 24 Stunden, die noch niemand angesehen hat – neueste Änderung zuerst, gleich ob von Hand oder von einem Agenten gestartet |
| **Läuft** | Chats, die gerade arbeiten (seit 0.9.3 eine eigene Gruppe) |

**Ordner eines Chats wechseln** (seit 0.9.4): Über jedem Chat steht sein Ordner als Knopf; er bietet die zuletzt benutzten Ordner und „Anderer Ordner …“ (seit 0.35.16 nur den Ordner des Chats und äußere Ordner: keine eigenen Ordner anderer Chats unter `~/Brain Agent/Chats/`, kein „Eigener Ordner je Chat“ – das bleibt nur beim Neuen Chat). Nach 0.37.1: jede Ordnerzeile hat am Ende ein „⋯“ (beim Darüberfahren und bei Tastaturfokus, auf Touch-Bildschirmen immer; Pfeiltasten gehen durch das Menü). Unter „Ordner des Chats“ – der Ordner des Chats steht immer zuerst, bei einem älteren Chat im persönlichen Ordner als „Persönlicher Ordner“ – bietet es „Ordner öffnen“ und „Als Arbeitsordner verwenden“ (beim aktuellen ausgegraut mit Haken); ein Klick auf die Zeile wechselt wie bisher. Die eigene Zeile „Ordner des Chats öffnen“ entfällt. Nach 0.38.0 folgen unter „Ordner des Chats“ (nach „Anderer Ordner …“) „Ergebnisse öffnen“ (Symbol Datei) und „Arbeitsdateien öffnen“ (Symbol Werkzeug), der Pfad nur als Tooltip: der Ordner, in den das Modell Ergebnisse für den Nutzer legt, und der Ordner des Chats mit seinen Hilfsdateien. Brain Setup findet beide wie das Plugin (`src/server.js`, „Where the model puts files“) aus dessen Option `folders` in `opencode.json` (`pluginOptions` in `pii_review.go`, `ordner_chat_orte.go`): `output`/`work` relativ im Ordner des Chats, außer der Chat läuft in keinem Projekt (Laufwerkswurzel, persönlicher Ordner) – dann `outputFallback`/`workFallback` (nur absolut oder mit `~`), sonst `~/Documents/opencode` bzw. `<Temp>/opencode`; der Arbeitsordner ist der Ordner des Chats darunter (`<id>`), fehlt er, der vom Plugin vermerkte (`arbeit` in `~/.brain-setup/chats/<chat>.json`, etwa nach einem Ordnerwechsel); `"folders": false` = keiner. Brain Setup legt nichts an: ein Ordner, den es noch nicht gibt, steht ausgegraut mit „noch keine“ da (das Plugin legt beide mit der ersten Nachricht an). Konnte das Plugin nicht in den Projektordner schreiben und nahm deshalb die Ausweiche, zeigt und öffnet das Menü die Ausweiche: Das Plugin vermerkt die wirklich benutzten Ordner bei jeder Bestimmung (nur Haupt-Chats) in der Liste des Chats (`ergebnisordner`, `arbeit`, mit `ordner`), und Brain Setup nimmt sie, wenn sie für den jetzigen Ordner des Chats vermerkt sind (nach Plugin 0.34.0). Ohne Vermerk (älteres Plugin, Chat noch ohne Nachricht) probiert Brain Setup wie das Plugin: eine Probedatei `.brain-setup-probe-*.tmp` im Ordner, oder solange er fehlt im nächsten vorhandenen darüber, sofort wieder gelöscht; geht das nicht, die Ausweiche. `POST /api/chat/folders {id}` liefert dafür `places: {results, work, resultsExists, workExists}`, `{id, place: "results"|"work"}` öffnet den Ordner im Finder/Explorer; ist er inzwischen weg, öffnet sich nichts (`opened: false`, keine Meldung). Unter „Weitere Ordner für diesen Chat“ bieten ⋯ und ein Klick auf die Zeile dasselbe Menü: „Ordner öffnen“, Schalter „Verwenden“, „Lesen und schreiben“/„Nur lesen“, „Mit Unterordnern“/„Nur dieser Ordner, ohne Unterordner“, „Nicht mehr freigeben“. Ausgeschaltet bleibt der Ordner in der Liste (blass, „aus“), hat aber keine Regel mehr – der Chat kommt nicht hinein wie bei jedem nicht freigegebenen Ordner, für opencode und das Plugin gleich (`src/ordner.js` unverändert); die Sitzung merkt ihn sich in ihren Metadaten `brainFoldersOff: [{path, write, flat}]`, Einschalten setzt die Regeln mit derselben Wahl wieder (`POST /api/chat/folders {id, dir, write, flat, off}`; Antwort je Ordner `off: true`). Ändern sich die Freigaben eines Chats (Ordner dazu, nicht mehr freigegeben oder ausgeschaltet, wieder eingeschaltet, Nur lesen ↔ Lesen und schreiben, mit ↔ ohne Unterordner, anderer Arbeitsordner über „Als Arbeitsordner verwenden“), bekommt das Modell mit der nächsten Nachricht dieses Chats einmal einen kurzen Hinweis, etwa „Hinweis: Die Ordnerfreigaben dieses Chats haben sich geändert: C:/Users/Public/abn-frei ist jetzt wieder freigegeben (lesen und schreiben). Frühere Ablehnungen für diese Ordner gelten nicht mehr.“ (win-test, Beta 222: nach dem Wiedereinschalten berief sich Rhapsody auf die frühere Ablehnung). Das Plugin vergleicht dafür Regeln und Ordner der Sitzung – egal, wie sie geändert wurden – mit dem zuletzt Gesagten (`freigaben` in `~/.brain-setup/chats/<chat>.json`); der Hinweis ist der Sitzungseintrag `ordner`, den opencode einmal als `<system-update>` anhängt (Anfang der Anfrage unverändert, im Chat keine Nachricht des Nutzers). Bei der ersten Nachricht eines Chats, ohne Änderung, in Unteragenten und unbeaufsichtigten Läufen kommt nichts; Brain Setup selbst ändert sich dafür nicht (`src/ordner.js` `createOrdnerHinweis`). `POST /api/chat/folders {id, dir, open: true}` öffnet nur einen Ordner aus der Liste des Chats (auch einen ausgeschalteten) oder den Ordner eines Chats (die Arbeitsordner des Menüs). Der Wechsel geht über opencodes `session.move` (`POST /api/session/{id}/move`, `delivery: queue` – arbeitet der Chat gerade, nach dem laufenden Schritt).

**Dateien beim Ordnerwechsel** (nach 0.38.0, `chat_umzug.go`): Hat der Chat im bisherigen Ordner schon eigene Ergebnisse (die das Plugin ihm zugeordnet hat, `src/chatdateien.js`, und die seitdem unverändert sind, im Ergebnisordner des alten Ordners) oder einen Arbeitsordner mit Dateien, fragt „Als Arbeitsordner verwenden“/„Anderer Ordner …“ einmal: „Dieser Chat hat schon Ergebnisse und Arbeitsdateien. In den neuen Ordner mitnehmen?“ (nur eine Art: „… schon Ergebnisse.“ bzw. „… schon Arbeitsdateien.“) mit „Abbrechen“, „Liegen lassen“, „Mitnehmen“; ohne Dateien wechselt er ohne Frage. `POST /api/chat/move {id, dir}` antwortet dann `{ask: {ergebnisse, arbeitsdateien}}` (Anzahl) und wechselt nicht; `{id, dir, files: "move"|"leave"}` wechselt. Erst wechselt die Sitzung (lehnt opencode ab, ist nichts geschehen), dann:
- **Mitnehmen** (nicht, während der Chat arbeitet: 409 „Geht, sobald der Chat fertig ist.“): nur die eigenen unveränderten Ergebnisse des Chats – nicht der ganze Ergebnisordner, Dateien anderer Chats und vom Nutzer geänderte bleiben – gehen in den Ergebnisordner des neuen Ordners (wie das Plugin ihn findet, meist `<neu>/Ergebnisse`), mit ihren Unterordnern unterhalb des alten; der Arbeitsordner nach `<neu>/.opencode/work/<id>`. Nichts wird überschrieben: ein vergebener Name wird „Brief (2).docx“, „(3)“ …. Auf demselben Laufwerk umbenannt, sonst kopiert, per SHA-256 geprüft (Zeit der letzten Änderung bleibt) und das Original gelöscht; geht das Löschen nicht (Windows, Datei offen), bleibt das Original und die Kopie geht. Was nicht geht, bleibt und wird gemeldet („3 Dateien konnten nicht verschoben werden“, Antwort `fehler`, `problem`); dann wird der alte Ordner zusätzlich wie bei „Liegen lassen“ freigegeben. Die Liste des Plugins (`~/.brain-setup/chats/<id>.json`) bekommt die neuen Pfade (`ergebnisse[].pfad`, `arbeit`), so finden Links und „Chat löschen“ sie.
- **Liegen lassen**: der alte Ordner wird ein weiterer Ordner dieses Chats, „Nur lesen“ (wie „Ordner freigeben …“, auch für Unter-Chats; Antwort `freigegeben`); war er der persönliche Ordner oder ein Laufwerk, stattdessen der alte Ergebnisordner. Das geht auch, während der Chat arbeitet.

Jeder frühere Ordner des Chats kommt in dessen Liste (`fruehereOrdner`), damit „Chat löschen“, das Aufräumen und die DSGVO-Suche alle seine Arbeitsordner finden (`chatWorkFolders`: vermerkter Arbeitsordner, je Ordner `<Ordner>/.opencode/work/<id>` und der Arbeitsordner nach `folders`, `<Temp>/opencode/<id>`). Mit dem Wechsel schreibt Brain Setup `umzug: {ordner, von, mitgenommen, ergebnisse, arbeit, liegen}` in die Liste; der Hinweis des Plugins an das Modell zum neuen Arbeitsordner (`src/ordner.js`) sagt dann einmal dazu, wo die Dateien jetzt sind („Die bisherigen Ergebnisse dieses Chats liegen jetzt in …“, „Seine Arbeitsdateien liegen jetzt in …“, „Die bisherigen Dateien dieses Chats liegen weiter in … (nur lesen).“) und löscht `umzug`; ein `umzug` zu einem anderen als dem jetzigen Ordner wird nicht gesagt. Der Hinweis gehört zum Plugin (nach 0.34.0). Der eigene Ordner eines Chats (`~/Brain Agent/Chats/<Datum Uhrzeit>`) geht beim Löschen mit, wenn darin keine Datei mehr liegt; `.DS_Store`, `desktop.ini` und `Thumbs.db` zählen nicht (seit setup 0.42.16, vorher blieb der Ordner dann stehen).
| **Chats** | alle übrigen Chats des Dienstes, neueste Änderung zuerst, gruppiert nach Heute, Gestern, Letzte 7 Tage, Letzte 30 Tage, Älter (erst 40, dann „Weitere anzeigen“); fett und mit blauem Punkt, was seit dem letzten Ansehen neu ist. Das Menü „…“ je Chat: Umbenennen, Im Terminal weiterführen, Ordner öffnen, „Archivieren (nur ausblenden)“ und ab 0.34.0 „Löschen …“ (Dialog: „Arbeitsdateien des Chats mitlöschen“ an, „Ergebnisse des Chats mitlöschen“ aus; der Chat mit Unter-Chats, Arbeitsordner und gewählten Ergebnissen liegt danach 30 Tage im Brain-Papierkorb `~/.brain-setup/papierkorb/<Tag>/<Zeit>-<n>/` mit `chat.json`, `kinder/`, `liste.json` `"art": "chat"`; Ergebnisse nur, soweit das Plugin sie dem Chat zugeordnet hat und sie seitdem unverändert sind; die Werte des Chats im PII-Dienst werden gelöscht, ist er nicht erreichbar, holt der Update-Dienst das stündlich nach, `pii-offen.json`; ein laufender Chat wird nicht gelöscht; `chat_loeschen.go`, `POST /api/chat/delete`) |
| **Chats aufräumen** (ab 0.35.0, Einstellungen) | „Chats löschen, die nicht mehr benutzt wurden“: Vorgabe der Verwaltung, 1 Woche … 1 Jahr oder „Nie“; „Dabei auch löschen“: Arbeitsdateien, Ergebnisse. Ohne Block `aufbewahrung` im Manifest und ohne eigene Wahl löscht nichts von selbst. `festgelegt` graut alles aus, `hoechstens` begrenzt die eigene Wahl. Der Update-Dienst räumt einmal am Tag auf (höchstens 200 Chats, Papierkorb älter als `papierkorbTage` geht), ein Chat erst 7 Tage nach der ersten Ankündigung; die Chatliste zeigt „wird am … gelöscht“, das Menü am Chat „Behalten“ (`chats-behalten.json`); im Chat erscheint einmal am Tag ein Hinweis (`agent.json` `notice`, Art `cleanup`; ab 0.35.1 auch im Fenster von Brain Agent als Meldung, die Chatliste lädt dann neu; ab 0.35.3 bleibt der Hinweis 30 Minuten in `agent.json`, vorher löschte ihn die nächste Prüfung; ab 0.35.4 wartet die Meldung, bis das Fenster wieder sichtbar ist – ein verdecktes Fenster ließ sie sonst ungesehen ablaufen). Testschalter (nur beta): `~/.brain-setup/aufraeumen-test.json` `{"minuten": n, "ankuendigung_minuten": m}` – Frist und Ankündigung in Minuten, der Dienst räumt dann jede Minute auf, ab 0.35.1 auch der erste Lauf sofort. Ab 0.35.1 gehen bei jedem Lauf auch die Notizen `chats/<id>.json` von Chats, die der Dienst nicht mehr kennt (älter als ein Tag). `aufraeumen.go` |
| **Neuigkeiten** (ab 0.35.0, Klick auf „Stand …“ oben links) | was neu ist, aus Sicht der Nutzer (seit 0.42.18 auch Verbesserungen mit Bild; unter jedem Bild steht, was man sieht (`bildtext`), dazu „So geht’s“ (`schritte`) und ein Satz zum Ausprobieren (`beispiel`)): **seit 0.42.3 nach Version gruppiert** (Version = Stand von stable), je Version zuerst 1–5 Highlights, darunter aufklappbar die Details, jede große neue Funktion als eigene Karte mit eigenem Bild (nie zwei in einem Punkt). Gruppen in `neuigkeiten.json` unter `versionen` (`version`, `von`, `bis`, `datum`, `highlights`); der oberste Block ohne `version` ist die nächste, `--promote stable` trägt Nummer, `bis` und Datum ein – danach einen neuen Block anlegen, sonst bricht `--publish beta` ab. Im Manifest `neuigkeitenVersionen`; ältere Geräte lesen weiter `neuigkeiten`. Seit 0.41.5 neue Funktionen und Änderungen der Oberfläche mit Bild (`art: "neu"`, `bild` aus `ui/neuigkeiten`, erzeugt mit `node tools/neuigkeiten/bilder.mjs` aus der echten Oberfläche mit erfundenen Daten – jedes Bild vor dem Commit ansehen), Verbesserungen und Fehlerbehebungen darunter als Liste. Früher: Titel, Punkte mit „was heißt das für Sie“; das Neueste zuerst, ein Stand, den das Gerät noch nicht hat, als „kommt mit dem nächsten Update“. Ein Punkt an „Stand“ zeigt Ungelesenes (zuletzt gesehener Stand im Fenster gemerkt). Quelle `setup/neuigkeiten.json` (je Eintrag `beta` = erster Beta-Stand, `datum`, `titel`, `punkte`); `build.mjs` schreibt beim Veröffentlichen von beta die Einträge bis zum Stand ins signierte Manifest (`neuigkeiten`), `--promote stable` übernimmt sie; ein stable-Gerät zeigt sie bis zur Beta seines Stands (`beta` im Manifest). Texte ohne Interna und ohne Versionsnummern von Bestandteilen (Test `neuigkeiten_test.go`). `GET /api/neuigkeiten`, `neuigkeiten.go` |
| **Papierkorb** (ab 0.35.0; seit 0.35.16 neben „Archiv“ rechts in der Zeile „Chats“, mit Suchfeld) | gelöschte Chats und Dateien (auch die des Plugins vor Lösch-/Verschiebebefehlen) mit „Wiederherstellen“ (Chat per `opencode session import` mit seiner alten Kennung – ab 0.35.1 lädt das Fenster die Chat-Ansicht danach neu, sonst zeigte sie ihn leer; Dateien an ihren Ort, belegter Ort → „(wiederhergestellt)“) und „Endgültig löschen“ |
| **Archiv** (ab 0.34.0; seit 0.35.16 als Knopf rechts in der Zeile „Chats“, mit Suchfeld über der Liste) | die archivierten Chats mit dem Tag der letzten Benutzung, je Chat „Wiederherstellen“ (`archived: false`) und „Löschen …“, oben „Alle löschen …“ (mit Arbeitsdateien, Ergebnisse bleiben) |
| **Einstellungen**, **Admin** (unten untereinander; 0.35.13–0.35.15 in einer Zeile, seit 0.35.16 wieder untereinander, weil Archiv und Papierkorb in die Zeile „Chats“ gewandert sind) | wie bisher die Reiter; neben „Einstellungen“ der Zustand (Update, Problem, Einrichten; „OK“ seit 0.35.13 nicht mehr angezeigt) |

Die Suche oben filtert Chats, Automationen und Agenten zugleich (⌘F/Strg+F). Die Liste erneuert
sich alle 4 Sekunden, solange das Fenster sichtbar ist.

| Seite | Inhalt |
|---|---|
| **Einstellungen** (für alle) | Zustand in Worten für Nutzer; „Ist alles richtig eingerichtet?“ (installiert, angemeldet als, Zugangsdaten, Router und PII-Dienst, Brain-Agent-Dienst, Erweiterungen, Version, Update-Dienst); Kosten heute, diese Woche, letzte 7 und 30 Tage (seit 0.32.2 mit Budget, wenn der Router für den API-Schlüssel eines eingetragen hat (Router 0.1.313, `router/key_budget.py`): Kacheln in Euro mit Richtwert und Balken – Tagesbetrag × Arbeitstage, an denen man da war –, darunter „X € stehen dir je Arbeitstag zur Verfügung“ und der Stand des Teams; der Tagesbetrag = was übrig ist ÷ verbleibende Arbeitstage ohne österreichische Feiertage ÷ tatsächlich aktive Nutzer, täglich neu; nur Anzeige); seit 0.11.6 „Darstellung“: Automatisch (wie das System), Hell oder Dunkel – gilt für Fenster und Chat, wird in `settings.json` gemerkt und ohne Admin-Schlüssel gewählt; seit 0.29.0 darunter „Denken im Chat“: Zugeklappt (wie opencode) oder Aufgeklappt – zeigt das Denken des Modells im Chat offen, Werkzeugaufrufe und ihre Ausgaben bleiben zugeklappt (`thinking` in `settings.json`; geschrieben in opencodes Einstellung `settings.v3` → `general.timelineDetail.thinking`, vor jedem Laden des Chats, weil dessen Adresse je Start einen neuen Port hat; eine Änderung lädt den Chat-Bereich neu – nach einem opencode-Update prüfen); seit 0.32.1 braucht „Aktualisieren“ im Fenster keinen Admin-Schlüssel mehr, wenn der Update-Dienst läuft (seit 0.32.2 steht der Knopf auch für alle unter „Einstellungen“ oben, nicht nur im Admin-Bereich; seit 0.32.3 fragt das Fenster beim Klick den Dienst, ob gerade ein Chat läuft – der angezeigte Zustand kann Minuten alt sein – und zeigt dann Hinweis und Haken; ein Wunsch auf einem aktuellen Gerät steht als „schon aktuell“ in `log.txt`): das Fenster legt einen Wunsch ab (`~/.brain-setup/agent.update-now`, eine Stunde gültig) und weckt den Dienst; der spielt nur ein, was das signierte Manifest nennt – sofort, auch bei abgeschaltetem automatischem Update und vor der eigenen Minute des Geräts; läuft ein Chat, kommt die übliche Ankündigung, mit „Trotzdem jetzt einspielen“ werden laufende Chats sauber angehalten und nach dem Neustart fortgesetzt; seit 0.37.11 zeigt die Seitenleiste (über „Einstellungen“) in jeder Ansicht einen Streifen „Update wird vorbereitet …“ (nach dem Klick, bis der Dienst es aufnimmt) und „Update wird geladen und eingespielt … Brain-Agent startet danach kurz neu.“ (Dienst im Zustand `updating`, auch wenn er von selbst im Leerlauf aktualisiert) – vorher kam nur ein kurzer Hinweis und dann unvermittelt der Neustart (`updStrip()` in `app.js`); solange der Dienst einspielt (`updating`, auch `restarting`, wenn er sich mittendrin selbst neu startet) – seit 0.37.12 über beide Hälften: der Streifen hängt nicht an `agent_running` (ein Dienst beim Übergeben gilt als nicht laufend), nur ein Lebenszeichen älter als drei Minuten beendet ihn, und der neue Dienst beginnt nach einem Neustart mitten im Update mit `updating` »Das Update wird abgeschlossen …« (`continueUpdate` in `agent.go`); seit 0.37.13 schaut das Fenster alle 2 (seit 0.37.14 jede) statt 10 Sekunden nach dem Dienst (die erste Hälfte ist oft nach wenigen Sekunden vorbei, Beta 234 auf win-test: 6 s), und der Text »abgeschlossen« bleibt nach dem Neustart stehen; seit 0.37.15 auch danach: meldet der Dienst »aktuell« oder »eingespielt« mit einem höheren Stand, als das Fenster schon kennt, steht dieser sofort neben dem Namen (vorher blitzte für 1–3 s die alte Nummer orange auf, Beta 236); seit 0.37.16 kein »Problem« mehr kurz vor einem Update: ein neuer Stand wird als zwei Dateien veröffentlicht (Manifest und Signatur), und eine Kopie mit der neuen und der alten für etwa eine Minute ist ungültig (Beta 237: »kein gültiges Manifest gefunden« 60 s vor jedem Update auf beiden VMs) – Fenster und Update-Dienst nehmen dann bis zu 15 Minuten lang den zuletzt geladenen Stand (aus seinen signierten Bytes neu gelesen; `manifestFallback` in `manifest.go`), ein einzelner Befehl bleibt streng; seit 0.37.14 schreibt das Fenster in `log.txt`, was es als Problem zeigt (»Fenster zeigt Problem: …«, einmal je Änderung, Adressen und Heimordner gekürzt), und der Dienst, warum das Manifest nicht geladen wurde (»Manifest nicht geladen: …«, einmal je Ausfall) – der Router hält nur den letzten Zustand, »Problem« kurz vor Updates ließ sich nicht zurückverfolgen, statt sofort wieder »wird eingespielt« zu werden, steht neben dem Namen schon der neue Stand – das Gerät übernimmt ihn erst ganz am Ende (nach Programm-Neustart und Plugins), und die alte Nummer im gerade neu gestarteten Fenster sah wie ein gescheitertes Update aus; ohne Update-Dienst bleibt es beim Admin-Schlüssel, ebenso für Einrichten, Beheben, Zugangsdaten und Kanalwahl; seit 0.32.0 als dritte Stufe und neue Vorgabe „Nur aktuelles aufgeklappt“ (seit 0.33.1 schließt auch das letzte Denken, sobald die Antwort da ist – ein Textteil mit Worten nach ihm, `text-part`; seit 0.33.2 merkt sich das Fenster je Chat, was der Nutzer von Hand geöffnet hat, über die Kennung des Teils `data-timeline-part-id` – sonst ging es zu, wenn opencode die Zeile neu zeichnete): opencode zeigt alles offen, `embed.js` klappt jedes frühere Denken einmal über seinen eigenen Knopf zu (`[data-component="reasoning-part"]`, `aria-expanded`), sobald ein neueres erscheint, und beim Öffnen eines Chats alle bis auf das letzte; was der Nutzer wieder aufklappt, bleibt offen; seit 0.32.2 gilt als neuestes das Denken in der höchsten Zeile des Verlaufs (`data-index` der virtuellen Liste), nicht das zuletzt gezeichnete – sonst blieb nach dem Hochscrollen das letzte Denken der vorigen Antwort offen (`thinking` leer = diese Stufe, `show`, `hide`; Geräte mit dem alten „Zugeklappt“ als Vorgabe bekommen die neue Vorgabe); seit 0.22.0 „Neue Funde in neuen Chats“: Ich entscheide oder Automatisch schützen (`piiChat` in `settings.json`, nicht da, wenn die Verwaltung entschieden hat) |
| **Admin** (Admin-Schlüssel, 15 Minuten entsperrt, „Sperren“) | Zustand mit „Prüfen“, „Doctor“ und je nach Zustand „Aktualisieren“, „Beheben“ oder „Einrichten“; Konto und Zugangsdaten; Versionen; Dienste und Prüfungen; Einstellungen des Geräts („Beim Anmelden starten“, „Updates selbst einspielen“, `opencode.json`, Konfigurationsordner, Protokoll) |

**Chat – Technik.** Der Chat rechts ist (bis opencode 2.5; ab 2.6 die eigene Ansicht, unten) die Web-Oberfläche, die der opencode-Hintergrunddienst
selbst ausliefert, in einem Rahmen. Sie kommt über einen
kleinen Proxy der App auf einem eigenen Port von 127.0.0.1 (`chat_proxy.go`): Er meldet die
Anfragen mit dem Passwort des Dienstes an (aus `~/.local/state/opencode/service.json`; die
Seite sieht es nie), entfernt die Schlüssel der Sprachmodelle (`chat_filter.go`: opencode liefert
sie bei `/api/provider`, `/api/model`, `/api/model/default`, `/api/config` und `/api/agent` im
Klartext; nur aus diesen Antworten und aus den Ereignissen `provider.*`, `model.*`, `config.*`,
`agent.*` fallen die Felder `apiKey`/`api_key`, `userKey`/`user_key`, `headers`, `authorization`,
`x-user-token` und jeder vollständige Schlüssel `lr-…`/`lru-…` (mindestens 20 Zeichen) weg, nicht
maskiert; Nachrichten und Ereignisse des Verlaufs bleiben unverändert), lässt nur das App-Fenster herein (`/__brain/enter` nimmt den Token der
App-Seite und setzt ein HttpOnly-Cookie; andere Hostnamen werden abgewiesen) und fügt jeder
Seite `embed.css` und `embed.js` hinzu: Sie blenden die Reiterleiste von opencode aus und
öffnen den Chat, den die Liste wählt, ohne die Seite neu zu laden (`postMessage`). Links im Chat, die aus opencode hinausführen, gibt die App ans System weiter, das entscheidet, was sie öffnet – jede Art (`https:`, `mailto:`, `tel:`, `file:`, `smb:`, Protokolle installierter Programme; ab 0.28.1, Entscheidung des Betreibers: Programme sind zentral installiert und verwaltet). Solange die Maustaste auf der linken Liste oder der Seite einer Aufnahme gedrückt ist, wartet deren Neuzeichnen (höchstens 1,5 s; `afterPress` in `app.js`, ab 0.42.21): sonst ging ein Klick verloren, wenn der Knopf zwischen Drücken und Loslassen neu entstand (»Stoppen« einer Aufnahme, Beta 309). Das Fenster selbst öffnet keine neuen Fenster; `embed.js` meldet den Klick (auch `window.open`), `POST /api/link` weist nur ab, was keine Adresse ist (ohne Art, Steuerzeichen, `javascript:`, `data:`, `blob:`, `about:`). Geht ein Link nicht auf, sagt das Fenster warum: die Datei wurde nicht gefunden, oder das System hat sie nicht geöffnet, vielleicht fehlt ein Programm dafür (`link_open.go`, ab 0.42.20; vorher geschah nach dem Klick nichts; Freigaben im Netz prüft die App nicht vorab, Windows zeigt seine eigene Programmauswahl). opencode 2.5.1 nimmt Links auf Dateien und Programme die Adresse ab (`data-local-link`, `data-app-link`); ab 0.29.1 liest `embed.js` sie dort: eine Datei mit vollem Pfad (`C:/…`, `/Users/…`) geht als `file:`-Adresse ans System und öffnet im zuständigen Programm, ein Pfad im Ordner des Chats bleibt bei opencode. Das Plugin (ab 0.25.2) bittet das Modell, jede genannte Datei als Link mit vollem Pfad zu schreiben. Ab 0.30.0 öffnet ein Link `brain-mail:mail/<id>` oder `brain-mail:termin/<id>` (der Skill mail-kalender ab 1.3.0 bittet das Modell, jede genannte Mail und jeden Termin so zu verlinken) das Element im Programm des Nutzers statt beim System: `POST /api/link` ruft `brain-mail mail|kalender zeigen <id>` mit der Freigabe »fenster« (`mail_zeigen.go`); Outlook öffnet es in seinem Fenster, Apple Mail über die Message-ID (`message://`, aus Mails eigenen Daten, sonst per Skript), Kalender über `ical://ekevent/<id>`, Microsoft 365 im Browser. Geht es nicht (Mail verschoben oder gelöscht, Mail und Kalender nicht installiert), zeigt das Fenster den Grund als Hinweis. Dasselbe gilt für Spalten vom Typ `mail` und `termin` in Ansichten (ansichten ab 1.1.0): die Zelle ist ein Knopf »Mail öffnen«/»Termin öffnen« (über `chat/source`, auf der Seite einer KI-Applikation über `/api/link`); Excel lässt die Spalte weg. Startet der opencode-Dienst neu (Update), lädt `embed.js` die Seite im Rahmen selbst neu, sobald sie nur noch die Fehlerseite »Importing a module script failed« zeigt (bis sechsmal, mit wachsender Pause; ab 0.28.2). Gibt es den gemerkten Ordner nicht mehr, beginnt ein neuer Chat im persönlichen Ordner (ab 0.28.2; ab 0.33.4 in einem eigenen Ordner unter `~/Brain Agent/Chats`). Die Modellauswahl im Chat steht ab 0.31.5 in der Reihenfolge des Manifests (`/provider/llmrouter/models`, so auch in `opencode.json`), nicht alphabetisch: opencode 2.5.1 sortiert die Liste fest nach Namen und kennt keine Einstellung dafür. Der Proxy gibt `embed.js` die Reihenfolge aus `opencode.json` mit (`model_order.go`, `{{MODEL_ORDER}}`); `embed.js` stellt die Einträge um (`data-option-key` = `llmrouter:<id>`, auch beim Suchen) und führt die Pfeiltasten in dieser Reihenfolge. Eine andere Reihenfolge kommt mit einem Manifest-Update (Betreiber-Entscheidung 2026-12-16; ab 0.31.6 schreibt das Update einen Manifest-Wert auch dann, wenn nur die Reihenfolge seiner Schlüssel anders ist – 0.31.5 ließ eine bestehende `opencode.json` in der alten Reihenfolge; ab 0.31.6 ist beim Öffnen und nach jeder Suche der oberste gezeigte Eintrag markiert, nicht opencodes alphabetisch erster); ein Modell, das das Manifest nicht nennt, steht am Ende. Terminal und Desktop-App von opencode bleiben alphabetisch. Scheitert das Update von brain-setup selbst (z. B. Prüfsumme), ist das ab 0.28.3 ein Fehler des Laufs: der Stand des Geräts bleibt, wo er war, und der Update-Dienst meldet »Update gescheitert« statt den neuen Stand anzuzeigen. Die Liste
selbst liest der App-Dienst über die HTTP-Schnittstelle des Dienstes (`/api/session`,
`/api/session/active`, Freigaben und Rückfragen je laufendem Chat, auch in Unter-Sitzungen,
`/api/experimental/automation`). Läuft der Dienst nicht, startet die App ihn
(`opencode service start`). Die Oberfläche ist keine zugesicherte Schnittstelle von opencode:
Nach jedem opencode-Update ist zu prüfen, dass Reiterleiste (`#root > div > header`) und
Adressen (`/server/<Schlüssel>/session/<id>`) noch stimmen.

**Eigene Chat-Ansicht (ab 0.36.0; auf beta Vorgabe über `chatFrontend: "eigen"` im Manifest).** opencode 2.6.x ersetzt
seine Web-Oberfläche durch Rune (WebAssembly mit JSPI; das Fenster der App hat das nicht, und
`embed.js` greift dort nicht mehr). Darum kann der Rahmen statt opencodes Oberfläche eine eigene Seite
der App zeigen: `/__brain/chat?session=<id>` (`chat_frontend.go`, `ui/chatview.html`, `ui/chatview.js`,
`ui/chatview.css`, `ui/chatmd.js`), hinter demselben Cookie und Proxy. Sie spricht nur die API des
Dienstes (`/api/session/…`, `/api/model`, `/api/agent`, `/api/config`, Ereignisse aus `/api/event`)
und läuft unverändert mit 2.5.1 und 2.6.1. Der Proxy schreibt ihr die Adresse des Fensters, die
Modellreihenfolge (`model_order.go`), »Denken im Chat« und die Darstellung in die Seite
(`window.BRAIN_CHAT`); mit dem Fenster spricht sie dieselben Nachrichten wie `embed.js` (`ready`,
`route`, `open`, `link`, `scheme`, `thinking`, `board-*`). Welche Ansicht der Rahmen zeigt:
`chatFrontend` in `settings.json` (»Einstellungen → Darstellung → Chat-Ansicht«: »Neu« = `eigen`,
»Bisherige« = `opencode`), sonst `chatFrontend` des Manifests, sonst `opencode`;
`GET /api/chat` meldet sie als `frontend`, `POST /api/chatfrontend {what}` setzt sie.
**Ab opencode 2.6 (brain-setup 0.36.0) gibt es keine Wahl mehr:** die App zeigt immer die eigene
Ansicht (`opencodeWeb()` ist nur bei einer installierten CLI vor 2.6.0 wahr; bei unbekannter Version
gilt ebenfalls die eigene), `GET /api/chat` meldet `choice: false`, und die Einstellung
»Chat-Ansicht« ist ausgeblendet. Der Proxy und der Ereignis-Mitleser schicken dem Dienst
`Accept-Encoding: identity`, weil 2.6 `/api/event` sonst gzip-komprimiert.

Was sie zeigt: den Verlauf mit Markdown (Überschriften, Listen, Tabellen, Code mit »Kopieren«,
Links), das Denken nach »Denken im Chat« (bei »Nur aktuelles aufgeklappt« offen nur, solange es
läuft; von Hand Geöffnetes bleibt offen), jeden Werkzeugschritt als eine Zeile in Worten des Nutzers
(»Datei gelesen notiz.txt«, »Befehl ausgeführt …«, »Rückfrage Blau«, »Unter-Agent …«; Einzelheiten
erst beim Aufklappen); mehrere Schritte und Denken hintereinander fasst sie wie Claude zu **einer
Zeile** zusammen (`ui/chatgroups.js`, eingebunden vor `chatview.js`): »Im Web gesucht (4×), 1 Webseite
gelesen ›«, »5 Befehle ausgeführt, 2 Dateien gelesen ›«, nur Denken »Nachgedacht«, mehr als drei Arten
»Nachgedacht und 7 Schritte ausgeführt«; ein fehlgeschlagener Schritt steht als roter Punkt
»1 fehlgeschlagen« auf der Zeile. Eine Gruppe reicht über die Nachrichten einer Antwort und endet an
Text mit Worten, einer Rückfrage (`question`), einem Schritt mit offener Freigabe oder Frage und jeder
Notiz – die werden nie eingeklappt; ein einzelner Schritt bleibt eine eigene Zeile. Klick oder
Enter/Leertaste (echter Knopf, `aria-expanded`) klappt auf, die Schritte folgen eingerückt mit ihrem
eigenen Auf-/Zuklappen. »Denken im Chat« gilt auch hier: »Zugeklappt« – Gruppe schon während der Arbeit,
zu; »Aufgeklappt« – schon während der Arbeit, offen; »Nur aktuelles aufgeklappt« – die laufenden
Schritte stehen wie bisher einzeln da, sobald Text folgt (oder die Antwort endet), klappen sie zu einer
geschlossenen Gruppe zusammen. Zeile und Inhalt wachsen live mit (gleicher Schlüssel = erster Schritt
`nachricht:index`), was der Nutzer von Hand auf- oder zuklappt, bleibt so, solange der Chat offen ist;
eine neue Einstellung beginnt von vorn. Technisch werden die Zeilen nur versteckt (`cv-folded`, eine
Nachricht ohne Sichtbares `cv-msg-folded`), nicht neu gezeichnet – einmal je Moment per Microtask vor
dem nächsten Bild; ist man unten, bleibt man unten, sonst hält die erste sichtbare Nachricht ihren
Platz. Vorschau: `tools/themes/server.mjs` hat dafür den Chat `ses_steps`, `set({ thinking })` und
`event(type, data)` für Live-Ereignisse. Freigaben (»Einmal erlauben«, »Immer erlauben«, »Ablehnen«) und Rückfragen
(Auswahl, eigene Antwort, »Überspringen«) direkt unter ihrem Schritt – Formulare mit allen Feldarten
von opencode: Text mit oder ohne Auswahl, Mehrfachauswahl (`multiselect`, Häkchen), Ja/Nein, Zahlen,
Link; Vorgaben angehakt, Felder mit `when` erst bei passender Antwort, `hidden` weggelassen.
**Rückfragen der Inhaltsprüfung** (seit 20.12.2026, Plugin `src/inhalte.js`, Router 0.1.333): hält das
Plugin eine Anfrage, weil der Auftrag riskant wirkt oder ein gelesener Inhalt Anweisungen an den
Assistenten enthält, steht am Ende des Chats eine Karte – »Vor dem Ausführen« (»Dein Auftrag wirkt
riskant: er … Trotzdem ausführen?«, »Ausführen« / »Nicht ausführen«) bzw. »Bevor der Assistent das
verwendet« (»Diese Webseite … Für den Assistenten verwenden?«, »Quelle: example.org«, »Verwenden« /
»Nicht verwenden«); unter der Frage je Grund ein Satz, was er bedeutet (`erklaerung`, vom Router als
`explain`, Klasse `cv-explain`, Farben aus den Theme-Variablen); darunter »Mehr zeigen« (`button.cv-link`,
`aria-expanded`): erst dann `POST /api/rpc/opencode4brain/fundstellen` `{input: {id, item}}` →
`{ok, fundstellen: [Zitat], ganz: [{text, mark}], vollstaendig, fehler}` (entmaskiert und sichtbar gemacht
im Plugin), »Wird gesucht …«, dann »Gefunden in …:« mit Zitaten (`.cv-quote`) und `<details>` »Ganzen
geprüften Text ansehen« (`.cv-whole`, Fundstellen als `<mark>`); mehrere Funde: »Bevor es weitergeht«, je Fund eine Wahl (`aria-pressed`), dann
»Übernehmen«. Der erste Knopf hat den Fokus, Tab wechselt, Escape = »Nicht …« für alle. Die Karte holt
die Fragen über opencodes Plugin-RPC (`POST /api/rpc/opencode4brain/fragen?location[directory]=<Ordner des
Chats>` `{input: {sessionID}}`, beim Öffnen des Chats und auf das Ereignis `rpc.opencode4brain.frage`)
und antwortet mit `…/antworten` `{input: {id, answers}}`; das Abholen sagt dem Plugin, dass jemand die
Frage sieht (sonst nach 5 s: diesmal zurückgehalten, später wieder gefragt). Nicht nur auf das Ereignis
verlassen (mac-test, Beta 239: Karte 40–90 s zu spät – der Ordner des Chats lud noch, `fragen` → 400, und
niemand fragte wieder): die Ansicht fragt alle 0,5 s, solange der Chat arbeitet und in den ersten 30 s
nach dem Öffnen; eine beantwortete Frage kommt nicht zurück. Endet ein Lauf, weil die Prüfung den Auftrag
zurückhielt, steht der Satz des Plugins da (aus dem Fehler des Laufs: »Dein Auftrag wurde nicht
ausgeführt.« ruhig, eine Sperre rot) statt »Die Antwort konnte nicht fertig werden«, und die Chatliste
zeigt den Chat nicht als »Fehlgeschlagen« (`taskWithheld` in `sicherheit.go`: letzter Eintrag eine Sperre
oder ein Nein zum Auftrag, zum Ende des Laufs). Farben nur aus den
Theme-Variablen (`--ask-bg`, `--brand`, …), alle 8 Themes hell/dunkel. Vorschau: `tools/themes/server.mjs`
`set({ fragen: [{id, items}] })`, `set({ fragenFrom })` (bis dahin 400), `set({ messages })` (Chat
`ses_custom`); Browsertest `test/chatview-browser.test.mjs` (Karte ≤ 1 s, Sätze statt Fehler). Das Terminal fragt dasselbe mit `ctx.ui.dialog.select` (`src/tui.js`,
Zeilen aus `inhFrageRows` in `src/core.js`).
Ansichten (`brain-ansicht`) an ihrer Stelle über `/__brain/board`, »Senden« geht wie bei `embed.js`
als `brain-board-submit` ans Fenster. Bilder: Anhänge (eigene Nachricht, auch nach dem Neuladen –
gespeichert als `data`+`mime`) und Bilder, die ein Schritt gelesen hat, klein im Chat, groß per Klick;
in der Eingabe als kleines Bild am Anhang. Jeder Anhang wird beim Senden zusätzlich im Ordner des Chats unter `Anhänge/` gespeichert (`chat_anhaenge.go`, im Chat-Proxy vor `POST /api/session/<id>/prompt`; gleicher Name → »Name (2).ext«); das Modell bekommt die Pfade in einem Block `<brain-anhaenge>…</brain-anhaenge>` am Ende des Textes, den die Chat-Ansicht nicht zeigt – so kann es die Datei im erlaubten Ordner bearbeiten, statt sie außerhalb zu suchen (Ordnersperre, Fehlerbericht 21.12.2026). Ein Unter-Agent zeigt aufgeklappt seinen Auftrag und sein
Ergebnis (aus seiner Rückmeldung `synthetic`/`childID`), nicht die Notiz des Dienstes ans Modell;
seine Rückmeldung steht als Zeile »Unter-Agent fertig · …« im Verlauf. Unten: Eingabe (Enter sendet, Umschalt+Enter neue Zeile,
Esc hält an), Anhänge (bis 20 MB je Datei, auch per Ziehen und Einfügen), Agent und Modell (in der
Reihenfolge des Manifests; Vorgabe ist das Modell des Chats). Links gehen wie bisher ans System,
ein relativer Pfad als Datei im Ordner des Chats. Reißt der Ereignisstrom ab (Dienst-Neustart),
verbindet sie sich mit wachsender Pause neu und holt den Stand nach.

Schnell auch bei langen Chats: geladen werden die 60 neuesten Nachrichten, ältere beim Hochscrollen;
eine Nachricht weit außer Sicht behält nur ihre Höhe; beim Streamen wird nur das unfertige Ende
neu gezeichnet (`chatmd.js` `safeBoundary`), einmal je Bild. Gemessen (2026-12-17, Chat mit 500
Nachrichten, Chrome headless): sichtbar nach ~50 ms (Rune 2.6.1 ~730 ms, 2.5.1 ~320 ms), 0,8 MB
JS-Speicher (Rune 8 MB plus WebAssembly, 2.5.1 21–48 MB), Scrollen ohne Bild über 50 ms, Taste bis
Bild beim Streamen im Mittel ~4,5 ms (Rune ~10 ms, 2.5.1 ~6,4 ms). Tests: `chat_view_test.go`,
`test/chatmd.test.mjs`. Chat-Leiste (Ordner, PII-Schild, Sicherheit, Fähigkeiten, Wissen, Feedback) und der
PII-Prüfdialog bleiben im Fenster und sind unverändert. Offen vor einer Beta: Prüfung im echten
Fenster (WKWebView, WebView2; bisher Chrome headless), Unter-Agenten, Rückfragen mit mehreren Fragen,
Ansichten live, Vorschau angehängter Bilder, Eintrag in `neuigkeiten.json`, VM-Abnahme.

**Belege unter der Antwort (Plan `docs/plan-belege-pruefen.md` Phase 1; Branch `feat/belege-standard`,
noch nicht veröffentlicht).** Das Plugin prüft nach einer Antwort mit Quellen nebenher, ob ihre
Aussagen in den gelesenen Quellen stehen (README, »Belege«), und schreibt je Prüfung eine Zeile nach
`<opencode-Konfiguration>/opencode4brain/belege/<chat>.jsonl`. Die App liest die Datei wie
»Sicherheit« (`belege.go`, `GET /api/belege?id=<chat>`, älteste zuerst, höchstens 200) und reicht das
Ereignis `rpc.opencode4brain.belege` als App-Ereignis `belege` weiter; `ui/belege.js` lädt die
Einträge, sobald die Chat-Leiste gezeichnet wird, und schickt sie der Chat-Ansicht
(`postMessage {brain: 'belege', session, entries}`, erneut bei `ready`).

In der Titelleiste des Chats sitzt neben »DSGVO« und »Sicherheit« der Knopf **»Belege«** (`ui/belege.js`,
`belBarButton`). Er nimmt deren Klassen und Verhalten: grün (`sec-ok`) alles belegt, orange
(`sec-asked`) etwas ohne Beleg oder ohne Quelle, rot (`sec-locked`) ein Widerspruch oder ein Befund in
einer Datei, grau nichts geprüft oder »nicht geprüft«; während eine Antwort geprüft wird, pulsiert das
Symbol (`working`, Tooltip »Prüft gerade die Belege …«), danach die Ergebnisfarbe. Daneben die Zahl der
offenen Punkte (ohne Beleg + Widersprüche + Befunde). Im schmalen Fenster faltet er wie die anderen zum
Symbol (`leiste.js`, zwischen »Wissen« und »Sicherheit«). Sein Popover (an der Stelle der Menüs wie
»Kontext«): »Geprüft: 3 belegt · 1 ohne Beleg · 1 Widerspruch«, während einer Prüfung »Belege werden
geprüft …«, dann je Antwort eine Zeile (rot zuerst) mit ihren Befunden – Widerspruch mit »Die Quelle
sagt: …«, ohne Beleg, Befunde erzeugter Dateien mit Dateilink und Stelle; ein Klick auf eine Antwort
holt sie im Chat ins Bild und zeigt nur sie (dann auch das Belegte mit Zitat, Seite, Blatt oder
Zeile). Hinter einem Zitat steht eine Jahreszahl, die nur woanders in der Quelle steht (»(2026: S. 1)«);
sagt eine andere Quelle das Gegenteil, steht sie darunter (»So steht es in: …« / »Anders in: …«, rot). Darunter »Gründlich prüfen« für die letzte bzw. die gewählte Antwort: zuerst »Gründlich prüfen
kostet etwa X ct. Starten?« mit »Prüfen« / »Abbrechen« (Preise des Prüfers Lyric aus `opencode.json`,
die die App mit `GET /api/belege` als `preise` mitschickt; Umfang aus dem Eintrag); »Prüfen« lässt die
Chat-Ansicht `POST /api/session/<chat>/command {name: "belege-pruefer", text: "Prüfauftrag <id>"}`
schicken (`{brain: 'belege-detail'}`) und zeigt »Gründliche Prüfung läuft – der Bericht erscheint im Chat.« Die Datei geht mit dem Chat wie »Sicherheit«
(Papierkorb, Löschen, Datenschutz-Suche und -Löschung, `nutzer-loeschen`, tägliches Aufräumen). Zuletzt
im Popover die Prüfberichte im Ordner des Chats (`GET /api/belege` → `berichte`, »Prüfbericht
<Datum>.md«, neueste zuerst, höchstens 10). Unter jeder Antwort zeichnet `chatview.js` nur noch einen
kleinen Marker: Punkt in der Farbe des Knopfs und die Zahl der offenen Punkte, pulsierend während der
Prüfung; ein Klick öffnet das Popover für diese Antwort (`{brain: 'belege-open'}`). Antworten ohne
etwas zu prüfen haben keinen. Keine Modellnamen, keine Wahrscheinlichkeiten. Tests: `belege_test.go`,
`test/chatview-browser.test.mjs` (Marker und Knopf im echten Browser: läuft → Ergebnis für alle Farben,
Popover, »Gründlich prüfen«, schmales Fenster; mit playwright-core).

**Themes (Plan `docs/plan-themes.md`, Schritte 1–2; noch nicht veröffentlicht).** Das Aussehen von
Fenster und Chat-Ansicht hängt nur noch an Variablen (»Tokens«): Farben, Schriften, Rundungen,
Schatten und die Gestalt des Chats. Sie stehen alle in `ui/themes.css`; `app.css`, `chatview.css`,
die JS-Dateien und `board.css` (Plugin opencode-ansichten, mit Rückfallwerten) nutzen nur
`var(--…)`. `test/themes.test.mjs` schlägt bei jeder festen Farbe oder Schriftfamilie außerhalb von
`themes.css` fehl (ausgenommen: Masken-Grafiken in `url(data:…)`/`mask-image`, `@font-face`,
`embed.css`/`embed.js` für opencodes alte Oberfläche vor 2.6, Zeilen mit `theme-ok`).

- *Auswahl:* `<html data-theme="…" data-scheme="light|dark">` im Fenster (`index.html`, `{{LOOK}}`)
  und in der Chat-Ansicht (`chatview.html`, dazu `BRAIN_CHAT.look`). »Einstellungen → Darstellung →
  Theme« zeigt je Theme ein kleines Vorschaubild (es trägt selbst `data-theme`/`data-scheme` und
  zeigt so die Tokens des Themes) und wirkt sofort; das Fenster gibt das Theme mit
  `{brain: 'scheme', scheme, theme}` an die Chat-Ansicht weiter (auch beim `ready` einer neu
  geöffneten). Ansichten (`board.css`) stehen in der Seite und erben die Tokens. Gemerkt je Gerät
  in `settings.json` unter **`look`** (`theme` heißt dort seit 0.11.6 schon Hell/Dunkel), sonst
  `theme` des Manifests (wie `chatFrontend`), sonst `brain`; eine unbekannte Kennung zählt als keine
  Wahl (`look.go`). `GET /api/look` → `{look, preset, own, themes}`, `POST /api/look {what}` (`""` =
  zurück zur Vorgabe), ohne Admin-Schlüssel. Das Fenster zeigt einen Klick sofort (`data-theme`,
  Raster neu gezeichnet) und schickt Theme, Hell/Dunkel und »Denken im Chat« der Reihe nach
  (`savePref` in `app.js`, mehrere Klicks derselben Zeile: nur der letzte); der Dienst ändert
  `settings.json` nur unter einer Sperre (`lockSettings`). Vorher konnten zwei Anfragen zugleich
  die Änderung der anderen zurücknehmen (Beta 219, mac-test: »Klar«, dann »Dunkel« → Graphit
  Dunkel). Prüfung im Browser: `tools/themes/looks-check.mjs` (WebKit, sonst Chrome; der
  Ersatzdienst `server.mjs` antwortet auf Wunsch spät und außer der Reihe).
- *Senden ohne Text:* gedämpfte Schrift auf `--soft` statt eines blassen Akzents (Graphit zeigte
  »⌘↵« hellrosa mit weißer Schrift); `test/themes.test.mjs` prüft in jedem Theme mindestens 3:1.
- *Liste:* `ui/themes.json` (Kennung und Name, Reihenfolge der Auswahl): `brain` (Vorgabe, der
  bisherige Stand, pixelgleich), `warm`, `klar`, `fluent`, `violett`, `petrol`, `rund`, `graphit`.
  Die Namen sind neutral; welches Programm Vorbild war, steht nur im Plan.
- *Token-Blöcke:* je Theme `[data-theme="x"]` (helle Farben und alles, was nicht von Hell/Dunkel
  abhängt: Schriften, Rundungen, Chat-Gestalt) und `[data-theme="x"][data-scheme="dark"]` in
  `@media not print` (gedruckt wird immer hell). `brain` gilt zusätzlich für `:root`. Jedes Theme
  setzt alle Farb-Tokens der beiden `brain`-Blöcke; der Test prüft das. Alte Namen bleiben als
  Alias (`--brand` = `--accent`, `--brand-soft` = `--accent-soft`, `--on-brand`, `--radius` = `--r-card`).
- *Gestalt über Tokens, nicht über Selektoren:* eigene Nachricht als Blase rechts oder als Fläche
  über die ganze Breite (`--user-justify`, `--user-max`, `--user-width`), mit Umriss statt Fläche
  (`--user` transparent, `--user-line`), Rundung `--r-msg`; Eingabe als Kasten oder Pille
  (`--r-input`, `--input-bg`, `--input-line`, `--input-shadow`); Rückfragen-Karten (`--ask-bg`,
  `--ask-line`); Senden-Knopf eckig gerundet oder rund (`--r-send`) oder als kleine Taste mit dem
  Kürzel (`--send-keys: var(--keys)`, `--send-w`, `--send-h`, `--send-pad`, `--send-icon`; »⌘↵« auf
  dem Mac, sonst »Strg ↵«, die Chat-Ansicht setzt dafür `data-os="mac"`; beim Anhalten bleibt das
  Quadrat); Links mit Unterstrich (`--link-line`); Antwortschrift und -größe (`--font-answer`,
  `--answer-size`); Begrüßung (`--font-hello`, `--hello-size`, `--hello-weight`, `--hello-track`,
  `--hello-color`, Farben des Bildes `--hello-1`, `--hello-2`, `--hello-glow`);
  Dichte (`--list-pad`, `--list-min` für die Zeilen der Seitenleiste, `--msg-gap` zwischen
  Nachrichten); Breiten (`--chat-width`, `--side-w` – so breit, dass »Stand … · Beta« neben
  »Brain-Agent« ganz passt, bei Inter mindestens 254 px).
- *Auswahl-Raster:* vier Vorschaubilder je Zeile (bei acht Themes zwei Zeilen).
- *Begrüßung im leeren Chat:* statt des grauen »Womit kann ich helfen?« in Georgia zeigt ein leerer
  Chat ein Bild des Themes, darunter »Guten Morgen, Anna« (5–11 Uhr), »Guten Tag« (11–17),
  »Guten Abend« (17–24), nachts »Hallo« (»Gute Nacht« verabschiedet), und leiser »Womit kann ich
  helfen?«. Schrift, Größe, Gewicht und Farbe kommen aus den Tokens des Themes (Brain: Systemschrift
  halbfett in Textfarbe, Warm: Source Serif 4, Petrol: Newsreader, Rund: Figtree, Klar/Violett/
  Graphit: Inter, Fluent: Segoe UI Variable Display bzw. Selawik). Die Bilder (`ui/hello.js`, SVG im
  Programm, ohne Dateien von außen) je Theme: Brain das Funkeln des App-Symbols (großer Stern atmet,
  kleiner funkelt, Blau→Violett), Warm eine aufgehende Sonne über dem Horizont, Klar ein Punkt auf
  einer Umlaufbahn um einen atmenden Kern, Fluent drei ineinander gedrehte weiche Ebenen, Violett ein
  geschliffener Edelstein, dessen Facetten nacheinander aufleuchten, Petrol Wellen in einem runden
  Fenster, Rund schwebende Kreise, Graphit ein Punktraster, über das diagonal ein Licht läuft. Keine
  Marken oder Logos der Vorbilder. Bewegt wird nur `transform`/`opacity`, ruhig (6–24 s je Umlauf);
  mit »Bewegung reduzieren« steht alles still. Feste Größe (88 px), also kein Springen; das Bild
  wechselt mit dem Theme, die Begrüßung mit der Tageszeit (Prüfung jede Minute). Mit der ersten
  Nachricht ist alles weg (`place` in `chatview.js`); Eingabe, Menüs und Ziehen von Dateien bleiben
  unberührt.
  Der **Vorname** (`hello.go`): die Person, die der LLM-Router zum Schlüssel des Geräts kennt
  (`status.user.display_name`, wenn sie mehr als der Login ist), sonst der volle Name des
  Benutzerkontos (macOS »Vollständiger Name« über `user.Current`/`id -F`, Windows der Anzeigename;
  einmal je Start, höchstens 3 s). Es zählt nur das erste Wort, wenn es wie ein Vorname aussieht
  (»Anna«, »Zoë«, »Jean-Luc«; »Muster, Anna« → »Anna«; kein Login wie »amuster« oder »MPyzel«),
  sonst eine Begrüßung ohne Namen. Die Seite der Chat-Ansicht bekommt ihn in `BRAIN_CHAT.name`;
  kommt der Status später, holt das Fenster `GET /api/hello` → `{name}` und schickt
  `{brain: 'hello', name}`. Der Name steht nur im Fenster: nicht im Status, den der Router bekommt.
  Im Ersatzdienst `tools/themes/server.mjs` heißt die Person »Anna« (`/__set?name=` ändert das,
  leerer Chat: `ses_empty`); das Mockup zeigt den leeren Chat als eigenes Bild. Tests:
  `test/hello.test.mjs`, `setup/hello_test.go`.
- *Startseite (kein Chat offen):* begrüßt wie der leere Chat – dasselbe Bild des Themes, »Guten Morgen, Anna« (gleiche Regeln, Name aus `GET /api/hello`, gleiche Tokens), leiser »Was nehmen wir uns heute vor?«; darunter »Neuer Chat« mit dem Ort, an dem er beginnt, und zwei Listen (seit setup 0.42.23): »Weitermachen« mit den sechs zuletzt benutzten Chats und »Neuer Chat in …« mit Projekten (Standard zuerst, dann zuletzt benutzte; bis vier, sonst drei und »… weitere Projekte«), den zwei zuletzt benutzten Ordnern, »Anderer Ordner …« und »Neues Projekt …« (`homeChats`, `homeStarts`, `bindHome`; ändert sich etwas darin, zeichnet `drawSide` die Seite über `homeSig` neu). Nur solange es noch keinen Chat gibt, steht darunter je Bereich der linken Liste eine Karte mit dessen Symbol (Besprechung mitschreiben, Automationen, KI-Applikationen, Agenten, Wissen, Skills, Konnektoren, Übersetzungen – nur wo die Liste den Bereich zeigt, gleiche Bedingungen; ein Klick öffnet ihn wie der Eintrag; 3–4 Spalten, schmal weniger; `HOME_AREAS`/`homeAreas` in `app.js`, Ersatzdienst zeigt alle, `set({ areas: false })` nur die festen) in den Farben des Themes (`homePage`/`drawHome` in `app.js`; Bild und Bewegung gemeinsam in `ui/hello.css`, ein Neuzeichnen lässt das laufende Bild stehen). Der Name »Brain-Agent« oben links führt zur Startseite (Klick, Enter oder Leertaste; `#brand`).
- *Schriften:* freie Schriften (SIL OFL 1.1) liegen unverändert mit ihrer Lizenz in `ui/fonts/<familie>/`
  und werden in `ui/fonts.css` per `@font-face` erklärt: Inter, Source Serif 4, Newsreader,
  Instrument Sans, Figtree, Selawik, JetBrains Mono, Geist Mono, Cascadia Code (zusammen ~2 MB im
  Programm). Der Browser lädt eine Schrift erst, wenn eine Seite sie nutzt – »brain« nutzt keine.
  Nichts kommt aus dem Netz. Keine Herstellerschriften (Anthropic, OpenAI, Segoe UI wird nur genutzt,
  wenn das System sie hat; statt Google Sans Figtree). Die Chat-Ansicht holt sie über
  `/__brain/fonts/<familie>/<datei>` (hinter dem Cookie, nur `.woff2`/`.ttf`).
- *Ein neues Theme:* (1) in `ui/themes.css` die beiden Blöcke eines vorhandenen Themes (z. B. `warm`)
  kopieren und die Werte ändern, (2) in `ui/themes.json` Kennung und Namen eintragen. Sonst nichts;
  braucht es eine neue Schrift, kommt sie mit Lizenz nach `ui/fonts/` und in `fonts.css`. Danach
  `node --test test/themes.test.mjs`. Die Werte von `warm` … `graphit` wurden am 18.12.2026 an den
  Vorbildern gemessen; was dort nicht zu messen war (`--accent-soft`, `--hover`, `*-soft`, `--err`,
  `--info`, `--code-bg`), ist abgeleitet und vor dem Freigeben zu prüfen (Plan Schritt 5).
- *Entwurf `themes-mockup.html` (Wurzel des Repos):* zeigt den echten Stand – Fenster, Chat-Ansicht
  der leere Chat mit Begrüßung, die Startseite und die Karte »Darstellung« sind Abzüge der echten Seiten und werden mit den Dateien des Programms
  gezeichnet (`setup/ui/themes.css`, `hello.css`, `app.css`, `chatview.css`, `fonts.css` mit `fonts/`, relativ
  eingebunden; aus der Wurzel des Repos öffnen). Oben wählt eine Leiste Theme und Hell/Dunkel, ein
  Klick auf ein Vorschaubild geht auch. Ein geändertes Token gilt dort also sofort; ändert sich der
  Aufbau des Fensters, ist der Abzug neu zu machen.
- *Mockup neu erzeugen:* `cd tools/themes && npm install && node mockup.mjs` (braucht Google
  Chrome, anderer Ort per `CHROME=…`; schreibt `themes-mockup.html` in die Wurzel, ein anderes Ziel
  als erstes Argument). `mockup.mjs` startet `server.mjs` – einen Ersatz für den Fensterdienst nur
  auf 127.0.0.1, mit festen Antworten (vier Chats, ein Chat mit Rückfrage, Theme-Liste) –, öffnet
  Fenster, Chat-Ansicht und »Einstellungen → Darstellung« in Chrome ohne Bildschirm und übernimmt
  deren Aufbau ohne Skripte. `node server.mjs [port]` allein zeigt die Oberfläche im Browser
  (`/__set?scheme=dark&look=graphit` schaltet um). Nur Werkzeug: nicht im Programm, nicht im Build.

**PII-Prüfung im Chat (seit 0.12.0).** Der Chat im Fenster lädt keine Plugin-Oberflächen. Bis 0.11.6 hat deshalb im Chat der App
niemand eine PII-Prüfung übernommen: Neue Funde wurden nach 2 Sekunden ohne Rückfrage gedeckt
und bei jeder weiteren Anfrage wieder vorgelegt. Seit 0.12.0 übernimmt die App das selbst
(`pii_review.go`, `ui/pii.js`):

- Der App-Dienst hört den Ereignisstrom des Hintergrunddienstes mit (`GET /api/event`, ohne
  Abfragen im Takt; eine abgerissene Verbindung wird nach 1 bis 15 Sekunden wieder aufgenommen)
  und gibt `rpc.opencode4brain.review` an das Fenster weiter.
- Zeigt das Fenster gerade diesen Chat, übernimmt es die Prüfung und zeigt den Dialog: Funde nach Art, je Zeile maskieren oder Fehlalarm, Sammelaktionen,
  „Nur dieser Chat“ / „In allen Chats“; schließen ohne Knopf deckt alles für diesen Chat. Liegt das
  Fenster im Hintergrund, kommt es nach vorn; ist es geschlossen, übernimmt niemand und es gilt der Ablauf „Niemand da“.
- Die Texte folgen der Regel für Oberflächen der App: keine Erklärsätze, keine Platzhalter
  (`[[PERSON_1]]`), keine Fachbegriffe; die Bedeutung der drei Entscheidungen steht im Tooltip.
  Seit Plugin 0.15.0 zeigt das Terminal dieselben kurzen Texte.
- Was der Dialog weiß (Gruppen, Spalten, Beschriftungen, Rückfrage bei „Alle Fehlalarm“, der
  Aufruf beim Dienst), kommt aus dem Kern des Plugins: `build.mjs` schreibt `src/core.js` als
  `setup/ui/pii-core.js` (wird mit eingecheckt, ein Test prüft, dass sie aktuell ist).
- Die Aufrufe beim PII-Dienst macht der App-Dienst mit dem Schlüssel aus den Plugin-Optionen
  der `opencode.json` (`vaultURL`, `userKey` bzw. `vaultKey`, `{file:…}` aufgelöst); die Seite
  sieht ihn nie. Durch kommen nur `POST /v1/review/<id>/attend` und `…/resolve`.
- `autoReview: false` oder `protect: false` in den Plugin-Optionen schaltet auch diesen Dialog ab.
- Bedienung wie im Terminal (seit 0.12.1): oben „Ohne Entscheidung“, darunter „Bewertet“
  (seit 0.13.1 anfangs zugeklappt; Klick auf den Kopf mit ▸/▾ klappt jeden Teil auf und zu),
  Werte bleiben beim Bewerten an ihrem Platz; Suche, Chips je Art, Sortieren per Spaltenkopf,
  Häkchen mit Umschalt-Bereich und „Alle auswählen“, die Gewählten auf einmal bewerten.
  Seit 0.28.0 (PII-Dienst 1.9.0) heißt der obere Teil in einem Chat mit „Automatisch schützen“
  „Automatisch geschützt“, seine Werte sind „automatisch geschützt“ statt „offen“ und zählen nicht
  als offene Entscheidung (`docs/pii-schutz.md` Abschnitt 7.2.1).
- **PII-Modus je Chat** (seit 0.22.0): Der Knopf „PII“ in der Leiste über dem Chat öffnet ein
  Menü „Neue Funde in diesem Chat“ mit „Ich entscheide“ und „Automatisch schützen“ und darunter
  „Werte dieses Chats …“ (der Dialog von `/pii`). Bei „Automatisch“ heißt der Knopf „PII ·
  automatisch“; neue Werte werden ohne Dialog gedeckt, das Fenster meldet kurz „n neue Werte
  geschützt“. Zurück auf „Ich entscheide“ fragt es nach den automatisch gedeckten Werten
  („Prüfen“ oder „Behalten“; „Behalten“ lässt sie gedeckt, ohne sie in diesem Chat noch einmal zu
  fragen). Hat die Verwaltung entschieden, öffnet der Knopf wie bisher gleich
  `/pii`. Ist im Chat ein lokales Modell gewählt, heißt er „PII · lokal“ und die beiden Wahlen sind
  ausgegraut (nichts wird geprüft). Einzelheiten: [`pii-schutz.md`](pii-schutz.md) 7.2.1.
- **„Sicherheit“** (seit 2026-12-18, `ui/sicherheit.js`, `sicherheit.go`) rechts neben „PII“: zeigt,
  was in diesem Chat für die Sicherheit geschah. Beschriftung „Sicherheit“, „Sicherheit · N Hinweise“,
  „Sicherheit · N Rückfragen“ oder – mit warmem Akzent – „Sicherheit · N gesperrt“ (Sperren vor
  Rückfragen vor Hinweisen). Ein Hinweis oder eine Sperre der Prüfung von Auftrag und gelesenem Inhalt
  (und ein gesperrter Befehl) erscheint sofort als Meldung im Fenster. Ein Klick öffnet „Sicherheit
  in diesem Chat“: Chips „Alles“ / „Nur Auffälliges“ (Vorgabe, wenn es solches gibt), neueste
  zuerst, je Zeile Uhrzeit, Überschrift („Gesperrt: Programm“, „Gesperrt: Gelesener Inhalt · example.org“,
  „Hinweis: Auftrag“, „Hinweis: gelesener Inhalt · Brief.docx“ (ruhiger blauer Akzent),
  „Befehlsprüfung: Rückfrage“, „Befehlsprüfung: Warnung“ (ohne Nutzer), „Befehlsprüfung: erlaubt“,
  „Lokal als harmlos erkannt“, „Rückfrage von Brain Agent“), der Befehl bzw. Auszug
  (gedeckt, lange per Klick ganz) und Einzelheiten (Gründe mit Prozent, „aus dem Zwischenspeicher“,
  „geprüft von Jev“/„Clef Flash“, „ohne Nutzer, ohne Rückfrage“, Antwort „einmal erlaubt“/„immer
  erlaubt“/„abgelehnt“/„offen“). Die
  Liste kommt aus der Datei des Plugins (`GET /api/sicherheit?id=<Chat>`, höchstens 500 Einträge) und
  wächst live (`rpc.opencode4brain.security` → Ereignis „sicherheit“). Während das Plugin einen Befehl
  oder den Chat auf Personendaten prüft (`rpc.opencode4brain.busy` → „pruefen“), pulsiert in „Sicherheit“
  bzw. „PII“ nur das Symbol, ruhig und erst nach 300 ms, mindestens 600 ms lang, ohne andere Farbe oder
  Breite (bei „Bewegung reduzieren“ nur blasser); der Tooltip sagt „Prüft gerade die Sicherheit …“ bzw.
  „Prüft auf Personendaten …“; kommt nach 15 s kein Ende, hört es von selbst auf. Beim Löschen geht die
  Datei mit dem Chat in den Brain-Papierkorb (`sicherheit.jsonl`) und beim Wiederherstellen zurück; sie
  folgt damit auch „Chats aufräumen“ und der Datenschutz-Löschung. Die Datei eines Chats, der an Brain
  vorbei gelöscht wurde, entfernt das tägliche Aufräumen (`pruneSecFiles`: einen Tag alt und opencode
  kennt den Chat nicht mehr); `nutzer-loeschen` nimmt den ganzen Ordner `sicherheit/`.
- **`/pii`** als Schild-Symbol oben neben dem Ordner des Chats: öffnet denselben Dialog wie `/pii`
  im Terminal – alle Werte des Chats mit Schreibweisen und Bewertung, je Wert
  „maskieren / Fehlalarm / nur dieser Chat / zurücksetzen“, dieselbe Suche und Mehrfachwahl,
  eine Zeile je Tabellenspalte (als Ganzes bewertbar, „Werte anzeigen“) und „Gemerkte
  Entscheidungen“ (seit 0.13.1 eine Tabelle mit Inhalt, Art, Bewertung, Gültigkeit – bei einem
  einzelnen Chat dessen Titel – und Bewertet am; je Spalte sortierbar, Chips für die Gültigkeit,
  100 Einträge je Seite mit „Weitere laden“, „Alle gefundenen zurücksetzen“; Einträge von Team
  und für alle ohne Häkchen und ohne Zurücksetzen; siehe [pii-schutz.md](pii-schutz.md) 7.2).
  Die Titel holt die Seite aus der Chatliste, sonst über `GET /api/chat/titles?ids=…`. Dafür lässt
  der App-Dienst zusätzlich `GET /v1/sessions/<id>/findings`, `POST /v1/sessions/<id>/columns`,
  `GET /v1/decisions` und `GET /v1/column-rules` (je mit Abfrage), `POST /v1/decisions`,
  `POST /v1/decisions/reset-matching` und `DELETE /v1/column-rules/<id>` durch; was davon dem Nutzer gehört, entscheidet der Dienst an seinem
  Schlüssel. Ein Prüfdialog geht vor: ein offenes `/pii` schließt sich für ihn.

Der Prüfdialog besteht damit an **zwei Stellen**: Terminal (`src/tui.js`) und Chat der App
(`setup/ui/pii.js`); die dritte, opencodes Desktop-App (`src/gui.js`), ist mit Plugin 0.33.0 /
brain-setup 0.36.0 entfallen. Jede Änderung an Ablauf, Entscheidungen oder Texten wird an beiden
gleich nachgezogen.

**Terminal – Technik.** Neue Terminal-Sitzung: macOS über ein `.command`-Skript
im Terminal, Windows über Windows Terminal oder eine Konsole; „Im Terminal weiterführen“ gibt
`--session <id>` mit.

**Assistenten:**

- *Einrichten* (öffnet sich von selbst, wenn opencode fehlt): Willkommen mit Wahl von
  Start bei der Anmeldung, Quelle und Kanal → Admin-Schlüssel → Zugangsdaten mit
  „Verbindung prüfen“ → Installation mit laufender Ausgabe → Ergebnis mit „Neuer Chat“.
- *Beheben*: zeigt, was gefunden wurde, und schlägt Schritte vor (Zugangsdaten neu eingeben;
  ein anderes opencode aus npm entfernen, das im Suchpfad vor dem eigenen steht; auf den
  aktuellen Stand bringen; Dienst neu starten). Ein anderes opencode, das nicht von npm stammt,
  nennt er nur. Eine kaputte `opencode.json` ändert er
  nicht, sondern öffnet sie. Danach das Ergebnis.
- *Zugangsdaten ändern* und *Aktualisieren* (mit „Trotz laufender Sitzung“, wenn eine läuft).

**Downloads** zeigen einen Fortschrittsbalken je Datei – im Fenster, im Terminal als Balken
in einer Zeile, in einer Datei oder Pipe in Vierteln –, damit bei großen Dateien (Desktop-App
rund 300 MB) sichtbar ist, dass es weitergeht.

**Von selbst aktuell.** Das Symbol schaut alle 10 Sekunden in `agent.json`; meldet der
Update-Dienst etwas Neues (neuer Stand, wartet, spielt ein, fertig, gescheitert), zeigen Fenster
und Symbol es sofort, ohne „Prüfen“. Läuft der Dienst nicht, startet das Symbol ihn neu.

**Technik.** Das Symbol-Programm hält einen kleinen Dienst auf `127.0.0.1` (zufälliger Port,
zufälliges Token je Start, `~/.brain-setup/app.json`); das Fenster ist ein eigener Prozess mit
einer Web-Ansicht (macOS WebKit, Windows WebView2), der die Seite von dort lädt. Ein neues
`brain-setup` aus einem Update startet das Symbol selbst neu.

## 11. Der Admin-Schlüssel

Einrichten und jede Änderung von Hand (Aktualisieren, Zugangsdaten, Dienst neu starten, Start
bei der Anmeldung, „Updates selbst einspielen“, Entfernen) verlangen einen vorab festgelegten
Admin-Schlüssel – in der App wie am Terminal. Am Terminal brauchen Ansehen, `check` und
`doctor` ihn nicht; in der App liegen Prüfen und Doctor im Admin-Bereich, den der Schlüssel als
Ganzes entsperrt. Start, offene Sitzungen, Einstellungen und Kosten sind ohne Schlüssel.
Der Update-Dienst braucht ihn auch nicht: Er spielt nur den signierten Stand ein; ein Befehl
dafür ist von außen nicht aufrufbar.

- Im Manifest steht nur ein **PBKDF2-SHA256-Hash** mit 600 000 Durchgängen (`admin`), nie der
  Schlüssel; das Manifest ist signiert, ein fremder Hash würde abgelehnt. Das Gerät merkt sich
  den Hash des zuletzt angenommenen Manifests für den Fall, dass keine Quelle erreichbar ist.
- Der Schlüssel ist 32 Zeichen in Vierergruppen (`brain-setup adminkey`); ein falscher kostet
  eine Sekunde, damit Raten langsam bleibt. In der App bleibt ein richtiger Schlüssel 15
  Minuten im Speicher des Fensters, nie auf der Platte.
- Fehlt `admin` im Manifest, ist jede Änderung gesperrt.

## 12. Meldung an den Router und Kosten

Nach jeder Prüfung der App (beim Start, alle 30 Minuten, nach jedem Vorgang) und nach
`install`, `update`, `credentials` und `doctor` am Terminal schickt das Gerät seinen Zustand
an `POST <llmrouter.url>/devices/report` – mit dem API-Schlüssel des Geräts und dem
Nutzerschlüssel im Kopf `x-user-token`, damit der Router die Person nennen kann.

Gemeldet wird auch vom Update-Dienst nach jeder Prüfung und jedem Update: eine zufällige
Geräte-ID (bleibt), Rechnername, System, Gesamtzustand,
installierte und Soll-Version von brain-setup und CLI (dazu eine noch vorhandene alte Desktop-App), die Plugins mit
Ladezustand, Stand und Kanal, ob der Dienst läuft, Probleme und Abweichungen als Text (Adressen
darin ersetzt durch `<Adresse>`, der Benutzerordner durch `~`), der Zustand des Update-Dienstes
(`agent`: Zustand, sein Satz, ob er läuft, ob er selbst einspielt, letztes Update, gescheiterter
Stand). Keine Schlüssel, keine
Adressen, nichts aus der `opencode.json`.

Der Router zeigt alle Geräte auf der Seite **„Geräte“** seiner Oberfläche: aktuell, veraltet,
mit Problemen, seit 48 Stunden nicht gemeldet (Beschreibung in `llm-router/docs/devices.md`).

Die Kosten holt die App von `GET <llmrouter.url>/usage/summary` mit der Zeitzone des Geräts:
was der API-Schlüssel des Geräts heute, diese Woche, in 7 und in 30 Tagen gekostet hat
(`cost_usd`, also der echte Betrag; bei einem Flat-Plan 0).

**Kosten je Person (seit 0.31.7, Beta 164, Router 0.1.311).** Mehrere Personen teilen sich einen
API-Schlüssel (Bank: wpb); bis Beta 163 sah deshalb jeder die Kosten aller. Jetzt schicken
Chat-Anfragen den Nutzerschlüssel mit (Manifest: `headers` des Providers `llmrouter`,
`x-user-token` aus `nutzer.key`), ebenso die Übersetzungen; der Router schreibt die Person zu
jeder Anfrage. Die Abfrage der Kosten nennt den Nutzerschlüssel (`usage.userKeyFile`) und
bekommt nur die eigenen Anfragen – die Karte heißt dann **„Meine Kosten“**. Ein unbekannter
Nutzerschlüssel gibt „Kosten nicht abrufbar“ statt der Kosten aller. Die eigenen Kosten zählen ab
der Umstellung; ältere Anfragen haben keine Person. Als Admin zeigt die Router-Seite „Nutzer“
Anfragen und Kosten je Person (30 Tage). Seit 0.31.8 holt die Seite „Einstellungen“ die Kosten beim
Öffnen neu (höchstens einmal je Minute, `GET /api/costs`); bis dahin galten die Werte vom Start der
App oder der letzten Prüfung (alle 30 Minuten) – direkt nach dem Update auf Beta 164 stand deshalb
bis zu einer halben Stunde überall 0. Noch ohne Person: die Texterkennung des Übersetzungs-Skills
(`ue_ocr.py`).

**Kontext und Kosten in der Titelleiste (seit 0.39.0, Beta 240).** Rechts in der Leiste über dem
Chat (neben »Ordner«, »PII« …) stehen drei kleine Anzeigen (`ui/kontext.js`, Logik in
`ui/kontext-core.js`, Zahlen aus `chat_usage.go`):

- **Kontext-Pille** (28 × 12 px, ohne Text und Rand, füllt sich von links): blau, ab 60 % orange,
  ab 85 % rot (`CTX_WARN`/`CTX_FULL`; 85 % ist auch die Stelle, an der opencode von selbst
  komprimiert). Tooltip »Kontext: 42 % (54.000 von 128.000 Tokens)«. Genutzt = die Tokens des
  neuesten Antwortschritts (input + output + reasoning + cache read + cache write, wie opencodes
  TUI); Grenze = `limit.context` (bzw. das kleinere `limit.input`) des Modells in `opencode.json`,
  im Dienst gelesen – `/api/provider` und `/api/config` tragen die Schlüssel im Klartext und
  erreichen das Fenster nicht. Ein Klick öffnet »Kontext«: »33 % genutzt«, Zahlen, ein geteilter
  Balken und die Zeilen »Anweisungen und Werkzeuge« (Prompt des ersten Antwortschritts der Sitzung
  ohne die erste Nachricht, die mit 4 Zeichen je Token abgezogen wird), »Nachrichten« (der Rest),
  »Puffer für automatisches Komprimieren« (opencode 2.6.4 ohne eigene Einstellung: 15 % der
  Grenze, ab 32.000 mindestens 16.000) und »Freier Platz«; darunter **»Jetzt komprimieren«**
  (`POST /api/chat/compact` → opencodes `POST /api/session/<id>/compact`, eine Modellanfrage des
  Dienstes wie jede andere, also mit PII-Schutz und Inhaltsprüfung des Plugins; gesperrt, während
  der Chat arbeitet, sonst »Wird komprimiert …«), »Kosten dieses Chats« und »Komprimiert: vor 4
  Minuten«, wenn die Sitzung eine fertige Komprimierung hat. Nach einer Komprimierung gilt als
  genutzt: fester Teil + Zusammenfassung, bis der nächste Schritt kommt.
- **Kosten des Chats** in €, in der gedämpften Schriftfarbe. Unter 1 € mit vier Stellen
  (»0,0034 €«, »0,1834 €«; ab 1 € zwei; bis 0.39.1 zwischen 0,10 und 1 € nur drei – »Heute« bei
  0,183 € zeigte einen Schritt von 0,0002 € nicht, win-test Beta 241): ein Schritt mit Rhapsody kostet
  0,01–0,1 ct, auf ganze Cent gerundet stand nach sechs Schritten noch »0,00 €« da (mac-test,
  Beta 240). Dasselbe für die Beträge der Zeiträume; der Router liefert `spent_eur` dafür seit dem
  Zweig `fix/budget-cent-genau` auf 0,0001 € genau (bis 0.1.334 auf ganze Cent: »Heute« blieb bei
  0,17 € stehen, und ein eigener Aufschlag fiel beim Abgleich wieder auf den Cent zurück). Lokales
  Modell (Preise 0 im Manifest oder `pii.local`): kein Betrag, im Popover »lokal, ohne Kosten«.
- **Budget-Ring** (18 px), nur mit laufendem Budget des Keys: der Richtwert, der am meisten
  gebunden ist (höchster Anteil von Heute, Diese Woche, 7 und 30 Tage – dieselben Zahlen wie
  »Meine Kosten«, `budget.me`); blau, ab 80 % orange, ab 100 % rot. Ein Klick (auch auf den
  Betrag) öffnet »Deine Kosten« mit »Alle anzeigen →« (zu »Meine Kosten«): »Dieser Chat« nur der
  Betrag, die vier Zeiträume mit Richtwert, Anteil, Balken und »Neu ab morgen, 00:00« bzw. »Neu ab
  Montag, 00:00« (die gleitenden 7/30 Tage ohne Zeitpunkt). Ohne Budget: Beträge ohne Richtwert,
  kein Ring.

**Aufschlüsselung im Popover »Kontext« (main, unveröffentlicht).** Direkt unter »Kosten dieses
Chats« stehen immer (ohne Aufklappen) die Tokens des Chats nach Art, mit Tokens und Kosten in zwei
Spalten (`ui/kontext.js` `meterKinds`, Rechnung in `kontext-core.js` `kinds`, Summen aus
`chat_kinds.go`):

- **Eingabe** (`tokens.input`: die Eingabe, die nicht aus dem Zwischenspeicher kam), **Denken**
  (`reasoning`), **Ausgabe** (`output`), je Tokens und €.
- **Zwischenspeicher** (`cache.read`) mit Tokens und €, darunter klein »NN % der Eingabe«:
  Anteil = cache read ÷ (input + cache read + cache write), also wie viel der gesamten Eingabe
  aller Schritte aus dem Zwischenspeicher kam.
- Nur wenn cache write > 0: eine kleine Zeile **»davon neu gespeichert«** mit Tokens und €.

Summiert über alle Schritte dieses Chats (Antwortschritte und Komprimierungen), **nur der
Hauptchat**: ein Unter-Chat (Aufgabe eines Agenten) ist in opencode eine eigene Sitzung und zählt
hier so wenig mit wie in `session.cost` und in den Router-Kosten des Chats. Preise: Tokens × die
Preise des Modells des jeweiligen Schritts aus dem Manifest (`opencode.json`
`provider.<p>.models.<id>.cost`: `input`, `output`, `cache_read`, `cache_write`, US-Dollar je
Million; Denken zum Preis von `output`, außer das Manifest nennt `reasoning`), in € zum selben
Kurs wie überall (`budget.usd_per_eur`, sonst 1,17), unter 1 € mit vier Stellen. Der Dienst liest
dafür die Nachrichten, die er für die Pille ohnehin liest (die neuesten 100), und rechnet, was die
Sitzung darüber hinaus zählt (`tokens` der Sitzung minus diese Schritte, bei längeren Chats), zu den
Preisen des Sitzungsmodells – keine zusätzliche Anfrage. Live wie der Betrag: jeder Schritt aus
`{brain:'usage', step}` bringt seine Tokens je Art mit und wird zu `prices` (dieselben Preise, vom
Dienst mitgeliefert) aufgeschlagen, bis der Abgleich die Summen ersetzt. Lokales Modell: nur
Tokens, keine €-Spalte. »Deine Kosten« bleibt unverändert.

Die Summe der Arten kann vom Betrag »Kosten dieses Chats« abweichen: die Arten sind Listenpreise
des Manifests, der Betrag sind die echten Kosten vom Router, wo er antwortet (anderes
Rechenzentrum, Rundung, Ausweichmodell). Beides wird so gezeigt, wie es ist – der Betrag bleibt
der echte, die Arten die gerechneten; im Fenster steht dazu kein Hinweis.

**Die Leiste passt sich an (`ui/leiste.js`).** Reicht die Breite nicht, zeigen Knöpfe nur noch
ihr Symbol (die Zahl bleibt), einer nach dem anderen in fester Reihenfolge: Feedback, Ansicht,
Konnektoren, Skills, Wissen, Sicherheit, PII, zuletzt der Ordner. Pille und Ring bleiben immer.
Passen auch die Symbole nicht (win-test, Beta 241: ein Fenster auf halber Bildschirmbreite mit
150 % Skalierung ist rund 630 CSS-Pixel breit – die Anzeigen rechts wurden aus der Leiste
geschoben, Pille und Betrag waren weg), bleiben Pille, Betrag und Ring rechts in der ersten Zeile
stehen (`bar-tight`: Platz rechts frei gehalten, die Anzeigen dort festgesetzt) und die Knöpfe gehen
in einer zweiten Zeile weiter. Erst wenn die Anzeigen dann mehr als die Hälfte der Leiste bräuchten,
fällt der Betrag weg – als letztes Mittel. Geprüft mit 950, 800, 700, 633 und 560 CSS-Pixeln und
Pixeldichte 1, 1,25 und 1,5: nichts ragt heraus, nichts überdeckt die Anzeigen. Die ganzen Worte (»Sicherheit · 1 Rückfrage«, »Skills: 8«,
»PII · automatisch«) stehen dann in Tooltip und `aria-label`; kein Wort wird mehr mit »…«
abgeschnitten (Beta 240 bei 1400 px: »S… 8«, »Wis…«, »Feedb…«). Gemessen wird nach jedem Zeichnen
und bei jeder Breitenänderung (ResizeObserver, MutationObserver auf Inhalt, einmal je Frame): erst
alle aufklappen, dann so lange falten, bis nichts mehr übersteht. Bei 1400 px (Seitenleiste offen,
alle Knöpfe) ist nur Feedback gefaltet, bei 1200 px auch Skills, Konnektoren und Wissen, bei 1000 px
dazu Sicherheit; ab etwa 800 px zwei Zeilen.

Quellen und Takt: `GET /api/chat/usage?id=` (beim Öffnen eines Chats) liefert `used`, `limit`,
`buffer`, `fixed`, `last` (neuester gezählter Schritt), `cost_usd` (opencodes Summe zu den
Listenpreisen des Manifests), `router`/`router_eur`/`usd_per_eur` (die echten Kosten der Sitzung
vom Router, `GET <llmrouter.url>/usage/client-sessions/<opencode-Sitzung>` – neben `usage.path`
`/usage/summary`, gleiche Schlüssel; seit Router 0.1.334; ein älterer Router antwortet 404, dann
gilt opencodes Summe; geprüft am 20.12.2026 auf dem M4: opencode schickt in `x-opencode-session` die
Sitzungs-ID, der Router findet die Sitzung unter `router-<key>-sha256(<key>:client:<id>)` und seine
Summe stimmt mit opencodes Listenpreisen fast überein, 0,028234 gegen 0,028306 $),
`compacted`, `local`. Live ohne Arbeit je Anfrage: die eigene Chat-Ansicht schickt jeden fertigen
Schritt mit Tokens und Kosten (`session.step.ended`, opencode rechnet sie zu den Preisen des
Manifests) als `{brain:'usage', session, step}` ans Fenster, das ihn im nächsten Frame auf Pille,
Betrag und alle Zeiträume des Budgets aufschlägt; dazu `{busy}` beim Start und `{done}` am Ende der
Antwort bzw. einer Komprimierung. 2,5 s nach dem Ende fragt das Fenster einmal nach (`chat/usage`
und `GET /api/costs`) und ersetzt die eigenen Aufschläge durch die Zahlen von Dienst und Router.
€ wie »Meine Kosten«: der Kurs des Budgets (`budget.usd_per_eur`, Router-Zweig), sonst 1,17. In
opencodes eigener Oberfläche (ohne Schritte) werden die Zahlen beim Öffnen und nach jeder Antwort
geholt.

## 13. Der Update-Dienst

`brain-setup agent` läuft ab der Anmeldung im Hintergrund, als der Nutzer selbst (macOS:
LaunchAgent, den launchd nach einem Absturz neu startet; Windows: Run-Eintrag, ohne Fenster).
Ein echter Windows-Dienst bräuchte Administratorrechte und liefe als SYSTEM in einer anderen
Sitzung, ohne Zugang zum opencode des Nutzers.

| Wann | Was |
|---|---|
| 2 Minuten nach dem Start, dann alle 2 Minuten | Manifest holen und vergleichen (wie `check`) |
| neuer Stand | erst zur Minute dieses Geräts: ein fester Versatz von bis zu 10 Minuten aus seiner Kennung, damit 70 Geräte nicht zugleich laden |
| neuer Stand, kein Chat läuft | einspielen (wie `update`, ohne Admin-Schlüssel und Fragen) |
| neuer Stand, ein Chat läuft | **ankündigen**: „Update um HH:MM – bitte Arbeit beenden“; nach 5 Minuten (oder sobald kein Chat mehr läuft) laufende Chats unterbrechen (`session.interrupt`), einspielen, opencode und die Desktop-App neu starten und die unterbrochenen Chats mit „Bitte mach dort weiter, wo du aufgehört hast“ fortsetzen |
| Update gescheitert | Konfiguration und CLI werden zurückgenommen (Abschnitt 4) und das Update nach 5, dann 10 Minuten noch einmal versucht (ein Download, der abbrach, kommt meist nicht wieder); erst nach dem dritten Fehlschlag gilt der Stand als gescheitert und wird nicht wiederholt, bis ein neuerer kommt, jemand „Aktualisieren“ wählt oder der Router das Update erzwingt |
| Datei des Updates nicht ladbar (seit 0.41.4) | Lag es nur daran (fehlendes Release, kein Netz), gilt das Update nie als gescheitert: Die App versucht es nach 1, 2, 5, 15, 30 Minuten und dann stündlich weiter (»Update noch nicht ladbar«) und nimmt dazwischen auch einen neueren Stand. Eine falsche Prüfsumme zählt als Fehler. Anlass: Beta 284, Manifest 37 s vor den Dateien (`onlyDownloads`, `agent.go`) |
| neue Version von `brain-setup` | die neue Version muss erst einmal starten und ihre Version nennen; erst dann wird das Programm getauscht, der Dienst startet sich neu und macht weiter |
| jede Minute | beim Router nachfragen, ob ein Update erzwungen ist; eine Rückmeldung, die nicht ankam, wird wiederholt |
| `autoupdate off` | ein neuer Stand wird nur gemeldet |

„Chat läuft“ heißt: `opencode api session.active` meldet eine laufende Sitzung. Antwortet der
opencode-Dienst nicht, läuft auch kein Chat.

**Damit es bei vielen Geräten hält** (seit 0.11.0): Downloads brechen ab, wenn 60 Sekunden lang
nichts kommt (sonst hing der Dienst hinter einem Proxy für immer); eine Sperrdatei, deren
Prozess nicht mehr lebt, wird übernommen; mitten im Update meldet nur der Dienst selbst an den
Router (das Fenster schickte vorher den Zwischenstand „Plugin fehlt“); alle 30 Minuten fragt er
neben dem Router auch GitHub, damit eine vergessene Router-Kopie keinen neueren Stand verdeckt.

**Was der Nutzer sieht.** Der Dienst schreibt `~/.brain-setup/agent.json`; darin eine Meldung
(`notice`). Das Plugin (ab 0.14.0) liest sie alle 30 Sekunden und zeigt sie im Terminal:

| Meldung | Wann | Wiederholt |
|---|---|---|
| „Update um HH:MM – bitte Arbeit beenden“ – ein laufender Chat wird kurz unterbrochen und danach fortgesetzt | ein neuer Stand, während ein Chat läuft | einmal kurz vor dem Neustart |
| „Update wird eingespielt“ – bitte alle Arbeiten beenden (dazu die Nachricht des Admins; auch als Systemmitteilung) | der Router erzwingt es | einmal kurz vor dem Neustart |
| „opencode aktualisiert“ | nach dem Update (opencode startet dabei neu und zeigt es danach) | nein; nur in den ersten 30 Minuten |
| „Update gescheitert“ – der vorige Stand wurde wiederhergestellt | nach dem dritten Fehlschlag | nein |

`brain-setup status`, `check` und das Fenster der App zeigen denselben Satz.

**Erzwingen im LLM-Router** (ab 0.1.281, Seite „Geräte“): Geräte auswählen → „Update
erzwingen“, oder „Alle jetzt aktualisieren“; Vorlaufzeit (sofort bis 30 Minuten) und eine
eigene Nachricht. Das Gerät holt die Anordnung binnen einer Minute, meldet sie in opencode und
spielt das Update nach der Vorlaufzeit (plus bis zu 3 Minuten Versatz je Gerät) ein, **auch
während eines Chats** (wie `update --force`; die Chats werden danach fortgesetzt). Ist es schon
aktuell, antwortet es sofort „war schon aktuell“ (bei einem Manifest von GitHub nach bis zu
5 Minuten). Eine Anordnung, zu der 30 Minuten nach der Vorlaufzeit keine Rückmeldung kam, endet
als „keine Rückmeldung vom Gerät“; „Alle jetzt aktualisieren“ lässt Geräte aus, die sich seit
7 Tagen nicht gemeldet haben. Der Router zeigt je Gerät,
wie weit es ist (angeordnet, eingespielt, gescheitert, nicht alles eingespielt, zurückgenommen);
„Zurücknehmen“ hebt eine noch offene Anordnung auf. Abfrage und Rückmeldung:
`GET`/`POST <llmrouter.url>/devices/command` mit dem API-Schlüssel des Geräts
(`llm-router/docs/devices.md`). Der Router kann damit nur das Einspielen des signierten Stands
anstoßen, nie einen anderen Inhalt.

**Aufträge vom Router** (seit 0.35.4, Router 0.1.323, `auftraege.go`): ein eigener Kanal neben der
Update-Anordnung – ältere Geräte nähmen jede andere Art dort als „zurückgenommen“. Der Update-Dienst
holt jede Minute `GET <llmrouter.url>/devices/jobs?device_id=` und antwortet je Auftrag mit
`POST …/devices/jobs/<id>` („in-arbeit“ zu Beginn und alle 5 Minuten, dann „beantwortet“ oder „fehler“).
Jeder Auftrag läuft in einem eigenen Faden; einen, der gerade läuft, startet er nicht doppelt. Was noch
nicht geht (ein Chat arbeitet), bleibt „in-arbeit“; der Router gibt ihn nach 15 Minuten erneut aus.
Unbekannte Arten beantwortet das Gerät sofort mit „fehler“. Art `nutzer-loeschen` (Person im Router
gelöscht): alle Chats endgültig samt Arbeitsdateien (Ergebnisse nur, wenn der Auftrag es sagt),
Papierkorb, Notizen je Chat, „Behalten“-Liste, Wissen je Chat, „Sicherheit“ je Chat und `nutzer.key`; Wissenssammlungen
bleiben (sie können geteilt sein). Danach erscheint „Daten gelöscht“ im Fenster. Datenschutz-Anfragen (`dsgvo_suche.go`, Vertrag `docs/dsgvo-auftraege-vertrag.md`):
`dsgvo-suche` durchsucht Chats (Titel, alle Nachrichten samt Werkzeugaufrufen, Unter-Chats, ihr Verlauf
„Sicherheit“ ohne Zeiten und Kennungen; eine Datei „Sicherheit“ ohne ihren Chat als eigener, löschbarer Fund
`sicherheit`), Arbeitsordner und
Ergebnisse der Chats, die übrigen Dateien der Chat-Ordner (nicht der Home-Ordner als Ganzes; nur gemeldet),
Textfassungen (nur gemeldet), `~/Wissen` (nur gemeldet), Papierkorb und Auswertungen. Gelesen werden Text,
Office- und OpenDocument-Dateien (ihr XML); PDF nur über die Textfassung. Grenzen: 50 MB je Datei, 30 Minuten,
Pause solange ein Chat arbeitet. Vergleich: Groß/Klein egal, Umlaute/Akzente ausgeschrieben, Leerraum
zusammengezogen, Begriffe mit ≥ 6 Ziffern auch über die Ziffern. Zum Router gehen nur Fundstellen; Ausschnitte
nur auf Wunsch, gedeckt über den PII-Dienst (eigene Kennung, danach gelöscht). Das Gerät merkt Nr. → Ort in
`~/.brain-setup/dsgvo/<Anfrage>.json` (ohne Suchbegriffe). `dsgvo-loeschen` löscht ausgewählte Funde endgültig,
nur wenn unverändert seit der Suche (Chat ganz, ohne Papierkorb; Papierkorb-Eintrag ganz), und prüft nach;
`dsgvo-abschluss` löscht die Fundliste. Nach Suche und Löschung erscheint ein kurzer Hinweis im Fenster.

**Oberflächen ohne Erklärtexte** (seit 0.11.1): App und LLM-Router zeigen nur Bezeichnung, Wert, kurze
Bestätigung und Fehler – keine Unterzeilen, die Abläufe erklären, keine Fachbegriffe (Stand-Nummer, Kanal,
Update-Dienst, opencode.json). Die Meldungen des Update-Diensts sind kurz: „Update wird um HH:MM
eingespielt.“, „Update um HH:MM – bitte Arbeit beenden“ / „Brain-Agent startet um HH:MM neu.“, „Update um
HH:MM eingespielt.“, „Aktuell.“, „Update gescheitert; vorige Version wieder aktiv.“ (seit 0.11.2 ohne
Stand-Nummer) Was dahinter passiert, steht hier.

## 14. Spezialisierte Agenten

Ein spezialisierter Agent ist eine **wiederkehrende Aufgabe mit Formular**, zum Beispiel „KYC“.
Er baut keinen eigenen Harness: Jeder Auftrag ist eine normale Sitzung im opencode-Dienst des
Geräts, angelegt und mit dem ausgefüllten Prompt versehen über dessen Schnittstelle
(`session.create`, `session.prompt`) – so, als hätte der Nutzer ihn eingetippt. Plugins
(PII-Schutz), Skills und Modelle gelten wie sonst, der Chat erscheint auch im Terminal Agent.

**Verwaltet im LLM-Router** (seit Router 0.1.282, Seite „Agenten“, siehe
`llm-router/docs/agents.md`): Kategorien (frei anlegbar, mit Zuweisung an alle, Teams oder
Nutzer), Agenten mit Entwurf, Versionen, Testnutzern und Zusatz-Zuweisung. Die Schnittstelle
zwischen Router und Gerät steht in [`agents-contract.md`](agents-contract.md).

**Ausrollen.** Der Update-Dienst fragt jede Minute `GET /v1/agents` (mit Gerätekennung,
API-Schlüssel und Nutzerschlüssel wie bei der Gerätemeldung; `If-None-Match` → 304, solange
sich nichts geändert hat). Bei einer Änderung schreibt er drei Dinge:

| Was | Wo | Wofür |
|---|---|---|
| `brain-agents.json` | opencode-Konfigurationsordner | Karten der App, nach Kategorien geordnet; Testfassungen mit „Test“ |
| `commands/<id>.md` | dort | der Agent im **normalen Chat**: `/kyc` fragt die Felder mit opencodes `question`-Werkzeug ab und führt dann den Auftrag aus – mit Rückfragen und Prüfdialog wie in jedem Chat. Eigene Dateien gleichen Namens bleiben unberührt; Befehle nicht mehr zugewiesener Agenten verschwinden. |
| opencode-Automation | opencode-Dienst | Agenten mit Zeitplan oder Auslöser (unten) |

`brain-setup agents sync` holt sofort ab. GitHub liefert Manifest und Signatur als Kopie von bis zu 5 Minuten aus (`max-age=300`); weder ein Zusatz an der Adresse noch `no-cache` umgeht das (geprüft 03.12.2026). Deshalb fragt brain-setup (seit 0.9.9) zuerst den LLM-Router: `GET /v1/updates/<Kanal>.json` und `.sig` mit dem API-Schlüssel des Geräts (`llmrouter.url`/`.key`, Router ≥ 0.1.285). Der Router gibt die Dateien aus `~/.llm-router/updates/` frisch aus, ohne sie zu prüfen – echt macht sie die Signatur, die das Gerät prüft. Antwortet er nicht (älterer Router, offline, ungültig), gelten die Quellen wie bisher. Das Release legt beide Dateien je Kanal per InfraScout dort ab. Die großen Dateien kommen weiter über ihre Adressen in den GitHub-Releases; das erste Einrichten (`install.sh`) liest das Manifest von GitHub, weil es noch keinen Schlüssel gibt. Ein Router ohne Agenten (404) ändert nichts.
Bis 0.4.2 kam `brain-agents.json` mit dem Manifest (`config.files`); das Manifest trägt sie nicht mehr.

**Ausführung.**

- *Manuell:* Karte in der App, Formular, „Starten“.
- *Zeitgesteuert:* eine **opencode-Automation** mit Auslöser `cron` und der Aktion
  `brain-setup agents run <id> --trigger schedule` – jeder Lauf ist eine neue Sitzung mit den
  festen Werten des Agenten, wie aus der App. brain-setup legt sie an, ersetzt sie bei einer
  neuen Version und löscht sie, wenn der Agent nicht mehr zugewiesen ist; gelöschte kommen beim
  nächsten Prüfen (2 Minuten) wieder. Nur Automationen mit `(brain-agent <id>@<version>)` im
  Namen werden angefasst. `run.devices` beschränkt auf bestimmte Geräte.
- *Externer Auslöser (MCP-Ereignis):* eine opencode-Automation mit Auslöser `event` und der
  Aktion `prompt`. opencode erlaubt einen solchen Auslöser nur über sein Werkzeug
  `automation_create` in einer lokalen Sitzung, nicht über die HTTP-Schnittstelle; brain-setup
  legt dafür einmal je Version eine Sitzung „Einrichtung: … (Auslöser)“ an, die genau das tut.
  **Noch nicht mit einem echten MCP-Server mit Push-Ereignissen erprobt.**

**Ohne Rückfragen nur, wo niemand da ist.** Aufträge aus der App und den Automationen tragen in
der Sitzung `metadata.unattended`. Dort sind Fragen des Agenten verboten, und das Plugin
(≥ 0.14.1) legt neue Funde keinem Menschen vor, sondern deckt sie sofort – bei einem
Cloud-Modell; ein lokales Modell bekommt die Werte wie immer ungedeckt. Werkzeuge (Websuche)
bekommen die echten Werte. Derselbe Agent als `/befehl` im normalen Chat fragt wie gewohnt.
Seit 0.5.1 (Plugin 0.14.2) legt die App die Formularwerte in `metadata.piiInput` ab: nur sie werden
voll durchsucht, der Vorlagentext („Wiener Privatbank SE“, OFAC …) bleibt lesbar. Ohne Dateifeld
(`metadata.piiTools: "known"`) prüft der PII-Schutz Befehlsausgaben und andere Werkzeuge nur auf
bekannte Werte – öffentliche Webinhalte, die der Agent weiterverarbeitet, ergeben keine neuen Funde.

**Läufe.** Alle Läufe (aus der App und aus Automationen) liegen in `~/.brain-setup/runs.json`,
die neuesten 500. Die Startseite zeigt unter „Letzte Läufe“ alles, was noch läuft oder wartet,
und die neuesten fertigen bis fünf insgesamt: läuft (mit „Abbrechen“), wartet auf eine Freigabe
(mit „Erlauben“ und „Ablehnen“), fertig („Öffnen“, „Im Ordner zeigen“, letzte Antwort) oder
gescheitert. „Alle Läufe anzeigen“ führt zur Historie: eine Tabelle (Start, Agent, Titel,
Auslöser, Status, Dauer) mit Filtern nach Agent, Status, Auslöser, Zeitraum und Suchtext; eine
Zeile klappt zum Lauf wie auf der Startseite auf, mit denselben Knöpfen. Die Knöpfe wirken auch
auf Läufe der Automationen und früherer App-Starts (aus `runs.json`). Läufe aus der App, die beim
Beenden der App noch liefen, verfolgt sie beim nächsten Start weiter. Das Ende jedes Laufs geht
an den Router (`POST /v1/agents/runs`) für die Testläufe und die Übersicht.

Über den Agenten-Karten filtern Kategorie-Chips (mit Anzahl, schon ab einer Kategorie; die Wahl merkt sich das Fenster)
und ab sieben Agenten ein Suchfeld nach Name und Beschreibung.

### 14.1 Eigene Agenten und eigene Ausführungen (seit 0.8.0)

Neben den Agenten des Routers legt jeder Nutzer **eigene Agenten** an – nur auf seinem Gerät,
in `~/.brain-setup/agents-local.json` (schreibt nur die App bzw. `brain-setup agents local`).

- **Im Fenster:** Seitenleiste „Agenten“ → „Eigene Agenten“. Der Editor spricht die Sprache der
  Nutzer, ohne Technik: Allgemein (Name, Kurzbeschreibung, Arbeitsordner – optional, mit „Wählen …“ und Einfügeknöpfen, z. B. `~/Akten/{{Kunde}}`; der Agent arbeitet dort, ohne Angabe im Ordner der Ergebnisdatei bzw. im persönlichen Ordner), Formular (Bezeichnung, Art, vorbelegt mit,
  „muss ausgefüllt werden“, Hilfetext, Möglichkeiten einer Auswahl eine pro Zeile), Auftrag mit
  Einfügeknöpfen (im Text steht `{{Name des Kunden}}`; gespeichert wird `{{name_des_kunden}}`, beim
  Umbenennen eines Felds wandert der Platzhalter mit), Ergebnis (Antwort im Chat oder Datei mit Ordner
  und Dateiname), Modell, Gründlichkeit (`variant`) und „Was der Agent darf“ (Im Internet suchen,
  Webseiten öffnen, Dateien lesen, Dateien anlegen und ändern, außerhalb des Arbeitsordners arbeiten,
  Programme ausführen – je „wie üblich / ohne Nachfrage / nachfragen / nie“, also `websearch`,
  `webfetch`, `read`, `edit`, `external_directory`, `bash` mit Ressource `*`; andere Regeln aus dem
  Chat bleiben erhalten). Kennungen des Agenten und der Felder entstehen aus den Namen und bleiben
  danach fest; Symbol und opencode-Agent setzt nur der Chat. „Speichern“ darf unvollständig sein;
  „Ausprobieren“ startet den Stand in einem eigenen Chat (Auslöser `test`); „Freischalten“ prüft die
  Definition und macht sie zur nächsten **Version** (die letzten 20 bleiben als „Frühere Fassungen“
  mit „Wiederherstellen“). Freigeschaltet heißt: Karte unter „Meine Agenten“ und Befehl `/kennung`
  im Chat – außer ein Router-Agent trägt dieselbe Kennung, dann gilt dessen Befehl. „Nicht mehr
  anbieten“ entfernt Karte und Befehl.
- **Rechte aus dem Chat (seit 0.33.3):** `brain-setup agents local save` lehnt es ab, „außerhalb des Arbeitsordners arbeiten“, „Dateien anlegen und ändern“ oder „Programme ausführen“ auf „ohne Nachfrage“ (`allow`) zu setzen – so kann sich ein Chat nicht über einen selbst geschriebenen Agenten weitere Rechte geben. „Nachfragen“ und „nie“ gehen; was die Person im Fenster gesetzt hat, bleibt beim erneuten Speichern stehen.
- **Im Chat:** brain-setup schreibt den Skill `skills/brain-agenten/SKILL.md` in den
  opencode-Konfigurationsordner (mit dem Pfad des Programms; ein eigener Skill gleichen Namens bleibt
  unberührt). Damit legt das LLM auf „Erstelle mir einen Agenten, der …“ einen Entwurf an, ändert
  einen bestehenden, testet ihn und schaltet ihn erst nach Zustimmung live – über
  `brain-setup agents local list | schema | show <id> | save <datei.json> | copy <id> | live <id> --note …
  | offline | delete | restore <id> <version> | test <id> [--values werte.json] | exec-save <datei.json> | exec-delete <id>
  | board-preview <id> [--data <daten.json>] | board-refresh <id> [--execution <ausführung>]`
  (Antworten als JSON; dieselben Prüfungen wie im Fenster). Seit 0.31.9 endet `--help`, `-h` oder `help`
  an jeder Stelle mit Exit-Code 0 (vorher 1: Beta 170, das Modell zählte jede Hilfe als Fehlversuch), und
  `board-refresh` nimmt den Namen einer eigenen KI-Applikation mit und ohne `local:` an, auch als
  `agents local board-refresh <id>`. `board-preview` prüft die Seite einer eigenen KI-Applikation
  (und eine Datendatei) und lässt die laufende App sie als „Vorschau“ zeigen (14.4). Format und Prüfung von Ansichten
  kommen seit 4.3 allein aus dem Plugin `opencode-ansichten` (`ansichten.py schema|check`); `board-schema` und
  `board-check` gibt es nicht mehr. Einen im Chat gestarteten Testlauf
  verfolgt die App, sobald sie `runs.json` sich ändern sieht.
- **Kopie:** „Als eigene Kopie“ bei einem Agenten des Routers (oder `agents local copy <id>`) macht
  einen eigenen Entwurf `<id>-kopie`, der dem Original nicht mehr folgt.

**Eigene Ausführungen** gibt es für jeden Agenten – eigenen, des Teams, global („Ausführung
anlegen“ auf seiner Seite) mit der Wahl „Wann“: *Auf Knopfdruck* (gespeicherte Werte; „Starten“ unter „Meine
Ausführungen“ startet sofort damit, ohne Formular), *Regelmäßig* – *in Abständen* (alle 5, 10, 15, 20 oder 30 Minuten bzw. 1, 2, 3, 4, 6, 8 oder 12 Stunden, auf Wunsch nur zwischen zwei Uhrzeiten) oder *zu festen Zeiten* (eine oder mehrere Uhrzeiten), jeweils an gewählten Tagen; der Dialog sagt den Plan in Worten und den nächsten Lauf. Feste Zeiten mit verschiedenen Minuten werden mehrere Cron-Ausdrücke (`0 7 * * 1-5; 30 12 * * 1-5`) und je eine Automation (`… · 2 (brain-exec …)`); bei zentralen Agenten nimmt der Router nur einen, dort müssen die Minuten gleich sein; jedes Pflichtfeld braucht einen Wert; Zeitzone
Europe/Vienna; ein im Chat gesetzter freier Zeitplan bleibt, bis Tage gewählt werden) oder *Wenn etwas
passiert* (MCP-Ereignis – Konnektor, Ereignis und Filter wählt man im Fenster aus dem, was die
Konnektoren anbieten, Abschnitt 16; ohne einen Konnektor mit Ereignissen bleibt der Weg über den Chat). Eine Ausführung **folgt ihrem Agenten**: eine
neue Version gilt ab dem nächsten Lauf. Zeitplan und Ereignis werden opencode-Automationen mit
`(brain-exec <id>@<version>)` im Namen; der Zeitplan ruft `brain-setup agents exec <id> --trigger
schedule`. Anders als die des Routers lassen sie sich unter „Automationen“ pausieren und ändern.
Ist der Agent nicht mehr zugewiesen oder offline, wartet die Ausführung ohne Automation. Unter Windows beginnt der Befehl mit dem Programmpfad ohne Anführungszeichen und mit Vorwärtsschrägstrichen (`C:/Users/…/brain-setup.exe`; bei Leerzeichen die 8.3-Kurzform), damit er in Git Bash, PowerShell und cmd.exe gleich läuft. Gibt es keine Form ohne Anführungszeichen, steht der Pfad in einfachen Anführungszeichen für Git Bash (die Shell des Dienstes, Abschnitt 4), ohne Git Bash in der Form für PowerShell (`& '…'`). Eine Automation, deren Befehl oder Plan nicht mehr stimmt (alte Version, geänderter Zeitplan), legt der Abgleich neu an.

**Shell-Automationen brauchen eine Sitzung** (opencode ≥ 2.4.3, sonst „A shell action needs a session“, HTTP 400): brain-setup hängt alle an eine eigene, in der Chatliste verborgene Sitzung „Brain-Agent: Automationen“ (`metadata.setup`), deren Kennung in `~/.brain-setup/automation-session.json` steht; fehlt sie, wird sie neu angelegt (seit 0.9.5). Kann eine Automation nicht angelegt werden, steht der Grund bei der Ausführung („Läuft nicht von selbst: …“). Im Chat angelegte Automationen, die `agents exec <id>` einer vorhandenen Ausführung aufrufen, übernimmt brain-setup (gelöscht und unter eigenem Namen neu angelegt, nie doppelt); andere, die brain-setup aufrufen, bekommen einen lauffähigen Befehl.

**Löschen** einer Automation (seit 0.9.5): eine eigene Ausführung wird mitsamt Automation gelöscht (sonst legte der Abgleich sie wieder an); eine von Hand oder im Chat angelegte direkt; eine von der IT geplante (Router-Agent) nicht.

Ab 0.27.0 läuft der Abgleich der Befehle und Automationen (`syncLocal`) immer nur einmal zur Zeit; zwei gleichzeitige Speichervorgänge legten vorher dieselbe Automation doppelt an. Eine gelöschte eigene KI-Applikation nimmt ihre Stände (`~/.brain-setup/auswertungen/local_<id>`) und ihre beendeten Läufe mit, eine neue unter derselben Kennung beginnt leer.

**Der Update-Dienst kommt nach seinem Selbst-Update wieder** (seit 0.9.8): Ein Dienst gilt nur als lebendig, wenn sein Prozess wirklich läuft und er nicht gerade übergibt („restarting“). Vorher hielt der Nachfolger, den launchd nach dem Update startete, den gerade beendeten Vorgänger für aktiv, beendete sich mit 0 – und launchd startet nach einem Ende mit 0 nicht neu (`KeepAlive/SuccessfulExit=false`). Der Dienst blieb weg, bis die App ihn nach einigen Minuten wieder anstieß.

**Die App folgt dem Update-Dienst** (seit 0.9.7): Tauscht der Update-Dienst das Programm aus, merkt die App das am Zeitstempel der Datei, startet sich mit der neuen Version neu (das Fenster nur, wenn es offen war) und meldet danach die neue Version. Vorher lief sie mit dem alten Code weiter, zeigte die alte Oberfläche und meldete die alte Version an den Router; eine alte App (bis 0.9.6) lud außerdem alle 5 Minuten den Update-Dienst neu. Einmal muss eine alte App noch von Hand beendet und geöffnet werden.

**Erzwungene Updates warten auf den neuen Stand** (seit 0.9.7; seit 0.11.0 nur bei einem Manifest von GitHub und 5 statt 10 Minuten): Zeigt das Manifest beim Eintreffen des Befehls noch keinen neueren Stand, fragt der Update-Dienst eine Weile jede Minute nach, bevor er „war schon aktuell“ meldet. Kam das Manifest vom Router, ist es frisch: Die Antwort kommt sofort.

**Ein Update-Dienst** unter Windows (seit 0.9.5): ein benannter Mutex `Local\brain-setup-update-service` lässt nur einen laufen; ein Nachfolger nach einem Update (`--replace`) wartet bis 30 Sekunden auf die Freigabe. Vorher konnten mehrere gleichzeitig laufen (Anmeldung, Fenster, Update) und sich gegenseitig Downloads sperren.

**Fehlgeschlagene Automationen** zeigen ihren Grund: die Ausgabe des letzten Laufs aus opencode (`lastOutput`, die letzten 4000 Zeichen) als „Letzter Fehler“ auf ihrer Seite und die letzte Zeile in der Liste. Ein Lauf, der schon beim Start scheitert (`agents run`/`agents exec`, z. B. ein fehlender Wert), steht als „Fehlgeschlagen“ mit Grund unter „Alle Läufe“.

**Läufe eigener Agenten bleiben auf dem Gerät** (keine Meldung an den Router). Jeder Lauf trägt
`scope` (`local`, `team:<id>`, `global`; leer bei einem Router vor den Bereichen) und gegebenenfalls
`execution`. „Alle Läufe“ trennt nach Herkunft: Alle · Eigene · Team · Für alle · Bereitgestellt
(Router-Agent ohne `scope`).

**Sprache im Fenster:** keine Erklärungen der inneren Arbeitsweise und kein Fachjargon (Cron, MCP,
JSON, Kennung, opencode, Router); Auslöser heißen „Selbst gestartet“, „Regelmäßig“, „Bei Ereignis“,
„Ausprobiert“. Technisches steht hier und im Admin-Bereich.

### 14.2 Für andere: Einreichen, Verwalten, zentral ausführen (seit 0.9.0, Router ≥ 0.1.283)

Router-Agenten gehören einem **Bereich**: „Für alle“ (`global`) oder einem Team (`team:<id>`). Je
Bereich legt der Router-Admin **Verantwortliche** fest (Router-GUI, einzige Ausnahme neben den
zentralen Rechnern); alles Weitere geschieht in der Brain-Agent-App. Schnittstellen:
[`agents-contract.md`](agents-contract.md), Abschnitt „Bereiche, Verantwortliche …“. Die App geht dafür
über `POST /api/router` (`app_router.go`): die Seite nennt nur einen erlaubten Pfad unter
`/v1/agents/`, die App setzt API-Schlüssel und Nutzerschlüssel ein; der Router entscheidet nach der Person.

- **Einreichen:** Bei einem eigenen Agenten „Für andere einreichen …“ → für alle oder ein eigenes Team,
  mit Notiz. Der Stand steht als Hinweis am Agenten (wird geprüft, freigegeben, zurückgegeben mit
  Begründung); offene Einreichungen lassen sich zurückziehen oder ersetzen.
- **Verwalten** (nur Verantwortliche, Eintrag in der Seitenleiste mit der Zahl offener Prüfungen):
  *Zur Prüfung* – ansehen (was sich gegenüber der freigeschalteten Fassung ändert), ausprobieren (läuft
  in einem eigenen Chat, nur für die prüfende Person, über `POST /api/local/try`), freigeben mit
  Gruppe (globale Verantwortliche können eine neue Gruppe anlegen) oder zurückgeben mit Begründung;
  Selbstfreigabe ist erlaubt. *Agenten* – Team- und Firmen-Agenten im selben Editor wie eigene
  bearbeiten (zusätzlich „Gruppe“), freischalten, frühere Fassungen wiederherstellen, löschen, neu
  anlegen; die zentralen Rechner des Bereichs mit „erreichbar“. *Protokoll* – wer was getan hat.
- **Zentral ausführen:** je Agent die Rechner wählen (Team-Agent: Rechner des Teams oder globale;
  globaler Agent: globale) und wann – „Wenn ich starte“ oder „Regelmäßig“ (Tage, Uhrzeit) – mit festen
  Werten; „Starten“ legt einen Lauf von Hand an. Ereignisse für zentrale Agenten sind in der App noch
  nicht einstellbar.
- **Zentrale Läufe** sehen alle, die der Agent erreicht, unter „Alle Läufe“ → *Zentral*: Wo, Status,
  Dauer; „Ergebnis ansehen“ (Text) und „Datei speichern“ (nach `~/Downloads`, dann im Finder bzw.
  Explorer gezeigt). Die Ergebnisse bleiben auf dem zentralen Rechner; der Router holt sie nur auf
  Anfrage und speichert sie nicht.

**Zentraler Rechner (Runner).** Ein Rechner mit brain-setup wie jedes Gerät, dazu einmal
`brain-setup runner setup --token lrr-… --url http://<rechner>:8431 [--listen :8431]` (Token vom
Router-Admin, Seite Agenten → Ausführungsorte; `url` = Adresse, unter der der Router den Rechner
erreicht). Das legt `runner.key` und `runner.json` in den opencode-Konfigurationsordner. Der
Update-Dienst fragt dann alle 10 Sekunden `GET /v1/runner/poll` ab, schreibt
`~/.brain-setup/central-agents.json`, hält je regelmäßigem Agenten eine opencode-Automation
`Zentral … (brain-central <id>@<version>)` mit `brain-setup runner run <id> --trigger schedule`, führt
von Hand gestartete Läufe sofort aus (Werte der Verantwortlichen vor den festen Werten) und meldet
Beginn und Ende (`POST /v1/runner/runs`). Eine Ergebnisdatei landet in
`~/.brain-setup/central-results/<sitzung>/`, dazu `result.json` mit der letzten Antwort. Der kleine
Ergebnis-Dienst auf `listen` gibt sie nur mit `Authorization: Bearer <fetch_secret>` heraus (der
Router teilt das Geheimnis beim Abruf mit). Zentrale Läufe stehen nicht im eigenen Verlauf des
Rechners und gehen nicht an `POST /v1/agents/runs`. `brain-setup runner status` zeigt den Stand.

**Noch offen:** Ereignis-Läufe (Router, eigene, zentrale) erzeugen keinen Eintrag im Verlauf; Ereignisse
für zentrale Agenten nur über den Router-Admin; der Runner nimmt Läufe, die bei einem Neustart des
Update-Diensts liefen, nicht wieder auf (sie bleiben beim Router „läuft“).

**Aufbau einer Definition** (vom Router erzeugt, Felder siehe Vertrag):

| Feld | Bedeutung |
|---|---|
| `id`, `version`, `draft`, `category` | Kennung, veröffentlichte Version bzw. Testfassung, Kategorie |
| `name`, `description`, `icon` | Karte in der App (SVG, vom Router bereinigt) |
| `agent`, `model` | opencode-Agent; Modell mit `variant` als Reasoning-Stufe – beides optional |
| `title`, `inputs`, `prompt` | Chat-Titel, Formularfelder (`text`, `textarea`, `date`, `select`, `file`, `folder`), Auftrag mit Platzhaltern |
| `output` | `text` oder `file` mit Ordner und Dateiname |
| `permissions` | Freigaben der Sitzung (`allow`, `ask`, `deny`); `question` ist bei Aufträgen immer `deny` |
| `run` | `mode` (`manual`, `schedule`, `event`), `manual` (zusätzlich als Karte), `schedule.cron`/`tz`, `event.server`/`event`/`args`, feste `values`, `devices` |

**Platzhalter:** `{{feld}}`, `{{feld|Ersatz}}`, `{{feld.de}}` (Datum TT.MM.JJJJ), `{{feld.label}}`
(Text einer Auswahl), `{{date}}`, `{{date.de}}`, `{{time}}`, `{{home}}`; bei Ausgabe in eine
Datei `{{output.file}}`, `{{output.folder}}`, `{{output.name}}`, `{{output.stem}}`.

**KYC** ([`setup/agents/kyc.json`](../setup/agents/kyc.json), im Router als Vorlage importiert):
Vorname, Nachname, Geburtsdatum (optional), Ausgabeformat PDF, Word oder HTML, Ausgabeort. Der
Agent recherchiert Identität, PEP-Status nach FM-GwG, Sanktionslisten (EU, UN, OFAC, UK), negative
Medienberichte und wirtschaftliche Verflechtungen, trennt „bestätigt“, „möglicher Treffer“ und
„kein Treffer“ und schreibt einen Bericht mit Risikoeinstufung und Quellen für die Wiener
Privatbank (HTML direkt, PDF und Word über den Skill `office-create`). Zwei echte Läufe am
02.12.2026 (HTML, PDF, je etwa 7 Minuten); die Risikoeinstufung schwankte dabei zwischen „mittel“
und „hoch“ – eine feste Regel der Bank fehlt noch im Prompt.

### 14.3 Teilen mit Kollegen, Zuweisen (seit 0.10.0, Router ≥ 0.1.286)

- **Mit Kollegen teilen …** bei einem eigenen Agenten: eine oder mehrere Personen suchen (ohne
  Eingabe die Mitglieder der eigenen Teams), dazu eine Nachricht. Kein Verantwortlicher ist
  beteiligt. Der Router hält nur die Definition (ohne Ausführung und Bereich), bis die Person sie
  annimmt oder ablehnt oder 30 Tage vergehen. Im Chat: `brain-setup agents local share <id> --to
  "<Name>" [--note …]` (Skill `brain-agenten`, nur auf Wunsch des Nutzers).
- **Geteilt mit dir** (auf der Seite „Agenten“): ansehen (Formular, Auftrag, was der Agent darf),
  **Übernehmen** oder **Ablehnen**. Übernommen wird ein eigener Entwurf (`POST /api/local/adopt`,
  Herkunft `shared:<Name>`), nicht live; er folgt dem Original nicht. Teilt dieselbe Person ihn
  noch einmal, ersetzt das den Entwurf; ein anderer Agent mit derselben Kennung bekommt eine freie.
- **Zuweisen** (nur Verantwortliche, im Editor eines Team- oder Firmen-Agenten): *Weitere
  Personen* über den Bereich hinaus und *Zum Ausprobieren vorab* (Testnutzer); „Zum Ausprobieren
  schicken“ gibt den Entwurf, wie er gerade ist, an die Testnutzer, „Wird ausprobiert seit …“ mit
  Beenden. Teams weist weiterhin der Router-Admin zu.

Schnittstellen: [`agents-contract.md`](agents-contract.md), „Gerät: verwalten“ und „Gerät: teilen mit Kollegen“.

### 14.4 KI-Applikationen (seit 0.16.0, bis 0.19.x „Auswertungen“)

Eine **KI-Applikation** ist ein Agent mit dem Ausgabetyp `board` (Vertrag v2.1): Die Seite aus festen
Bausteinen steht im Feld `board` der Definition, jeder Lauf liefert die Daten dazu (`docs/plan-ansichten.md`).
Prüfung und Zeichnen kommen aus dem Plugin **opencode-ansichten** (`ansichten/`): es installiert
`<config>/skills/brain-ansichten/` mit `scripts/ansichten.py` und `ui/board.js`, `ui/board.css`. brain-setup
schreibt diesen Skill nie, es ruft nur `ansichten.py check|check-data … --json` mit der Python der gemeinsamen
Umgebung (wie `wiki.py`, Zeitgrenze 60 s) und liefert die zwei Renderer-Dateien unter `/board/board.js` und
`/board/board.css` aus – nur diese zwei, nie einen Pfad aus der Anfrage. Fehlt das Plugin: „Ansichten sind nicht
installiert.“ (`setup/board_plugin.go`, `setup/app_board.go`).

- **Definition:** `output.type = "board"` braucht `board` („Ausgabe als KI-Applikation: die Seite fehlt“); vor dem
  Freischalten prüft das Plugin die Seite („Die Seite der KI-Applikation ist fehlerhaft.“, die Einzelheiten mit Code
  und Stelle stehen für das LLM in `board_problems` von `agents local save|show`). `knowledge`
  (`{"collections": [...], "only": true}`, `only` fehlt = `true`) und `fetch` (nur gespeichert und weitergereicht,
  ausgeführt seit 4.3a, s. u.) reisen mit Router-Abgleich, Teilen und Einreichen unverändert mit.
- **Lauf:** Arbeitsordner ist `directory`, sonst ein eigener je KI-Applikation,
  `~/.brain-setup/auswertungen/<key>/arbeit` (`local:x` → `local_x`) – damit Hilfsdateien des Laufs nicht im
  persönlichen Ordner landen und ein Lauf Dateien des vorigen wiederfindet. Vor dem Start prüft das Plugin die Seite
  und legt sie als `.brain-seite.json` in den Arbeitsordner; der Auftrag bekommt am Ende angehängt, wohin
  `daten.json` kommt, die Datensätze mit Spalten und Typen und den Befehl zur eigenen Prüfung. Am Ende prüft
  `check-data` die Datei (sie muss im Lauf geschrieben sein): gültig → ein **Stand**
  `~/.brain-setup/auswertungen/<key>/<JJJJMMTT-hhmmss>-<lauf>.json` (`agent`, `run`, `version`, `draft`, `at`,
  `data`), höchstens 50 je KI-Applikation; sonst ist der Lauf fehlgeschlagen mit „Die Daten fehlen.“ bzw. „Die Daten
  passen nicht zur Seite: „antraege“ fehlt; falscher Wert in „antraege.betrag“ …“ (höchstens drei Gründe, ohne
  Codes). Ein Start, der scheitert, steht ebenfalls als fehlgeschlagener Lauf in `runs.json`.
- **Wissen des Laufs** (jeder Agent mit `knowledge`): vor dem Start `wiki.py list` – fehlt eine gewählte Sammlung,
  startet der Lauf nicht („Sammlung „X“ ist nicht verfügbar.“); nach dem Anlegen der Sitzung und vor dem Auftrag
  `wiki.py chat --session <id> --dir <ordner> --reset`, je gewählte Sammlung `--set <name> --on`, bei `only` jede
  übrige eingeschaltete `--set <name> --off`.
- **Fenster:** Menüpunkt „KI-Applikationen“ (nur mit dem Plugin oder wenn es KI-Applikationen gibt; ohne Plugin eine
  Meldung statt der Seiten), Reiter Alle/Eigene/Team/Für alle/Zentral nur für vorhandene Herkünfte. Kachel: Symbol,
  Name, „Stand 03.12., 08:00“ oder „Noch keine Daten“, „Wird geladen …“, „Letzter Fehler …“ (Grund beim Zeigen).
  Seite: Filter und Bausteine von `drawBoard`, „Frühere Stände“ (Liste, Klick zeigt den Stand), „Neu laden“ (mit
  Formular, wenn die KI-Applikation Felder hat), Kennzahlen gegen den Stand davor (`state.previous`); Filter je
  KI-Applikation im `localStorage`; während eines Laufs bleibt der alte Stand sichtbar. KI-Applikationen erscheinen nicht
  in der Agentenliste. Editor: Ausgabe „KI-Applikation“ nur mit dem Plugin, dann die Seite mit den letzten Daten
  (kein Bausteineditor); Karte „Wissen“ für jeden Agenten: Sammlungen wählen, „Nur diese“ oder „Zusätzlich zu
  meinen“ (ohne Wahl: wie in jedem Chat).
- **Vorschau aus dem Chat:** `agents local board-preview <id> [--data f]` prüft den Entwurf, schreibt
  `~/.brain-setup/board-preview.json` und klopft an die laufende App (`app.json`, `POST /api/board/preview`), die
  das Fenster mit „Vorschau“ öffnet; läuft keine, öffnet die App beim nächsten Start eine höchstens 10 Minuten alte
  Vorschau einmal.
- API (`/api`): `GET boards`, `GET board?key=…[&state=…][&draft=1]`, `GET|POST board/preview`.

**Ohne Modell (Schritt 4.3a, `setup/board_fetch.go`).** Hat eine KI-Applikation ein
Programm (`fetch`, Python), holt `brain-setup agents board-refresh <id> [--execution <x>] [--trigger …]` die
Daten ohne Modell und ohne Chat:

- Das Programm wird als `holen.py` in den Arbeitsordner geschrieben und mit der Python der gemeinsamen Umgebung
  (wie `wiki.py`) dort ausgeführt, höchstens 60 s (`boardFetchTimeout`). Umgebung: `BRAIN_DATEN` (die
  Zwischendatei `.daten-<lauf>.tmp` im Arbeitsordner, dorthin schreibt es das JSON), `BRAIN_ARBEIT`, `BRAIN_WIKI`
  (Pfad von `wiki.py`, für `files|search|grep --wiki <name> --json`), `BRAIN_WERTE` (Werte der Ausführung als JSON).
  Ausgabe des Programms (stdout/stderr, Ende) in `auswertungen/<key>/holen.log` – für die Reparatur.
- Erst nach `check-data` wird die Zwischendatei zu `daten.json` umbenannt und als Stand abgelegt; sonst wird sie
  gelöscht und nie übernommen. Fehlschlag (zu lange: „Das Programm hat länger als 60 Sekunden gebraucht.“, Fehler:
  „Das Programm ist fehlgeschlagen.“, keine Datei: „Die Daten fehlen.“, Daten passen nicht: wie beim Lauf) → der
  Stand bleibt, „Letzter Fehler“. Der Lauf steht in `runs.json` (Kennung `holen-…`, ohne Sitzung).
- Fehlschläge in Folge zählt `holen.json`; ab dem zweiten in Folge holt, wenn die Definition einen Auftrag hat,
  ein gewöhnlicher Lauf mit Modell die Daten (CLI: wird abgewartet; App: `startRun`). Ein Erfolg setzt zurück.
  Läuft das Programm schon (`laeuft.json` mit lebendem Prozess): „Läuft gerade schon.“
- **Update mitten im Programm:** `laeuft.json` (Prozess, Lauf, Ausführung, Werte) bleibt liegen. Beim Start des
  Update-Dienstes und der App (`resumeBoardFetches`) wird eine Marke ohne lebenden Prozess per Umbenennen
  übernommen (nur ein Prozess gewinnt), der alte Lauf auf „stopped“ gesetzt und das Programm genau einmal neu
  gestartet (ein zweites Mal nicht, `again`).
- **Wer es aufruft:** „Neu laden“ im Fenster (`POST agents/run`) und „Starten“ einer Ausführung (`exec/run`)
  starten bei KI-Applikationen mit Programm `startBoardFetch` statt eines Laufs – die Antwort kommt sofort, der Lauf
  erscheint als „Wird geladen …“. `agents run|exec` von solchen KI-Applikationen leiten ebenfalls dorthin. Regelmäßige
  Ausführungen werden Befehls-Automationen `Brain-Agent <Name> (brain-exec <x>@l<v>)` mit
  `agents board-refresh <key> --execution <x> --trigger schedule` in der versteckten Sitzung „Brain-Agent:
  Automationen“; zugewiesene KI-Applikationen mit Zeitplan `agents board-refresh <id> --trigger schedule`. Bei
  „Wenn etwas passiert“ legt die Einrichtungssitzung die Automation mit einer Shell-Aktion statt eines Auftrags an –
  ab 0.30.0 für **jede** KI-Applikation, auch ohne Programm (`agents exec <x> --trigger event` bzw.
  `agents run <id> --trigger event`): bis 0.29.x startete das Ereignis dort einen Auftrag in einer Sitzung, aus dem
  kein Stand wurde. Eine solche ältere Automation ersetzt `syncAutomations` beim nächsten Abgleich.
- **„Automatisch aktualisieren“ (ab 0.30.0):** Knopf auf der Seite jeder KI-Applikation (außer zentralen). Das
  Menü zeigt ihre Ausführungen mit Zeitplan oder Ereignis und bietet „Regelmäßig …“ und „Wenn etwas passiert …“ –
  derselbe Bogen wie „Ausführung anlegen“ bei Agenten (`execSheet`, Titel „Automatisch aktualisieren“), mit Werten
  und „Nur melden, wenn“. Über den Bausteinen steht je Ausführung eine Zeile („Regelmäßig: werktags 07:00 ·
  Nächster Lauf: …“ bzw. „Wenn etwas passiert: …“, „Läuft nicht von selbst: …“) mit „Ändern“.
  Zentrale KI-Applikationen mit Programm laufen auf dem Runner ebenso (`runCentral`, Stände bleiben dort).
- **Kein `/befehl`:** KI-Applikationen bekommen keinen Befehl im Chat mehr (`commandAgents`).
- **„Nur melden, wenn“** je Ausführung: `"notify": {"value": "<Ausdruck>", "label": "<Bezeichnung>", "op":
  "over|under", "limit": 100}`. Nach jedem neuen Stand eines Laufs dieser Ausführung (mit oder ohne Modell) rechnet
  `ansichten.py eval <seite> <daten> <ausdruck> --json` den Wert über alle Zeilen (ohne Filter); ist er eine Zahl
  über bzw. unter der Grenze, steht die KI-Applikation als gemeldet in `auswertungen/<key>/gemeldet.json`
  („Anträge über 1.000“), der Lauf trägt `reported`, die Kachel `reported` (`GET boards`). Das Symbol in der
  Statusleiste zeigt dann (wenn sonst alles in Ordnung ist) ein eigenes Abzeichen und im Menü „Gemeldet: <Namen>“
  (alle 30 s nachgesehen). Öffnen der KI-Applikation (`GET board`) zeigt `reported` einmal und hebt die Meldung auf.
  Editor (Ausführung anlegen/ändern): „Nur melden, wenn“ mit Auswahl der Kennzahlen (`kpi`-Bausteine der Seite,
  Bezeichnung sichtbar, Ausdruck intern), „über“/„unter“, Grenze; ohne Kennzahlen kein Feld. Im Fenster (4.4b):
  Kachel mit „Gemeldet: …“ (Zustandsfarbe), auf der Seite ein Hinweis „Gemeldet: …“ über den Bausteinen.

**Läufe sind keine Chats (Schritt 4.3b, `setup/chat.go`).** Ein Lauf einer KI-Applikation (jeder
Auslöser, auch „Neu laden“ und Testläufe) und ein Lauf eines Agenten mit Auslöser `schedule` oder `event` bekommt
beim Anlegen `metadata.view: true` (`startSpecialAgent`). Die Chatliste (`GET chats`) lässt solche Sitzungen weg,
außer sie **brauchen dich** (Zustand `waiting`: Freigabe oder Rückfrage offen, auch in einer Unter-Sitzung) oder
der Nutzer hat sie über „Im Chat nachfragen“ geöffnet (`metadata.kept: true`). Ist der Lauf vorbei (fertig,
fehlgeschlagen oder angehalten), archiviert `watchRun` die Sitzung (`opencode api session.update --data
{"archived":true}`), außer sie trägt `kept`. Fehlgeschlagene Läufe stehen nur unter „Letzter Fehler“ und im
Verlauf. Agenten von Hand bleiben Chats wie bisher; ältere Sitzungen ohne `view` bleiben sichtbar.

**Im Chat ändern und nachfragen (Schritt 4.4b).** Auf der Seite einer KI-Applikation:

- **„Im Chat ändern“** (nur eigene KI-Applikationen; ebenso im Editor unter der Vorschau): `POST chat/change`
  (`key`, `dir`) legt einen Chat im gewählten Ordner an und schickt „Ich möchte die KI-Applikation „<Name>“ ändern
  (local:<id>).“ – der Skill `brain-ansichten`/`brain-agenten` weiß, wie; das Fenster zeigt den Chat sofort.
- **„Im Chat nachfragen“** (wenn ein Stand gezeigt wird): `POST chat/followup` (`key`, `id` = Lauf des gezeigten
  Stands). Hatte der Lauf einen Chat, wird er geöffnet, aus dem Archiv geholt und mit `metadata.kept` in der Liste
  gehalten. Sonst (Programm ohne Modell, Chat gelöscht) antwortet die App `{ask: true}`, das Fenster fragt nach der
  Frage („Frage“, „Fragen“) und schickt sie mit dem gezeigten Ausschnitt (`what`): Stand, gesetzte Filter mit
  Bezeichnung und die Tabellen, wie sie gezeichnet sind (Kopfzeile, höchstens 40 Zeilen je Tabelle, „… weitere
  Zeilen“, höchstens 10 000 Zeichen). Der neue Chat bekommt „<Frage>\n\nZur KI-Applikation „<Name>“ (<key>):\n\n
  <Ausschnitt>“ (Frage höchstens 2000, Ausschnitt höchstens 12 000 Zeichen) im Arbeitsordner der KI-Applikation, ist
  das der eigene unter `~/.brain-setup`, im persönlichen Ordner. Der Text geht wie jede Nachricht durch die PII-Prüfung.


**Teilen und zentral (Schritt 4.6b, `setup/app_board_central.go`).** KI-Applikationen gehen wie
Agenten an Team oder alle (14.2); dazu:

- **Prüfung vor dem Router.** `routerProxy` prüft bei `POST /submissions` (Einreichen), `POST
  /manage/submissions/{id}/approve` (Freigeben; Definition aus `GET /manage`) und `POST
  /manage/agents/{id}/publish` (Freischalten; Entwurf aus `GET /manage/agents/{id}`) jede KI-Applikation, bevor der
  Aufruf weitergeht: Seite über das Plugin (`boardCheck`; „Die Seite der KI-Applikation fehlt.“ / „… ist fehlerhaft.“ /
  „Ansichten sind nicht installiert.“) und die Sammlungen aus `knowledge` und (ab 0.26.1) aus `capabilities.knowledge` gegen `wiki.py list --json`: Merkmal
  `scope` – `private` (Vorgabe, persönliche Sammlung) → „Die Sammlung „X“ sehen andere nicht.“; `team`, `global`
  (zentral verwaltet) und `shared` (Freigabe) gehen. Beim Einreichen auch „Die Sammlung „X“ ist nicht verfügbar.“
  für eine, die es beim Einreichenden nicht gibt; beim Freigeben nicht (Verantwortliche sehen nicht jede
  Team-Sammlung). Abgewiesen → 400 mit den Problemen (`·`-getrennt), der Router sieht nichts.
- **Prüfen/Freigeben.** „Zur Prüfung“ zeigt bei KI-Applikationen „Ergebnis: KI-Applikation“, die Sammlungen als Liste, die
  **Vorschau** (`drawBoard` mit den Daten des neuesten Ausprobierens auf diesem Gerät, `GET board/review?id=<agent>`
  → `{data}`; sonst leer) und das **Programm zum Datenholen** im Klartext (`textContent`). „Ausprobieren“
  (`local/try`) einer KI-Applikation mit Programm führt das Programm aus (`startBoardFetch`, kein Chat, „Gestartet.“);
  die Daten liegen als Test-Stand unter `auswertungen/<id>/`. „Geändert:“ nennt auch Seite, Programm, Wissen.
- **Runner.** `runCentral` legt bei KI-Applikationen die geprüften Daten des Laufs als `central-results/<run_key>/
  daten.json` ab (`keepCentralBoard`: der Stand des Laufs, sonst `daten.json` im Arbeitsordner) und meldet
  `has_file: true, file_name: "daten.json"` – mit und ohne Programm. `run_key` eines Programmlaufs ist seine
  Kennung `holen-…` (vorher `fehler-…`). Abruf über den vorhandenen `GET /results/<run_key>/file`.
- **Gerät.** `POST board/central/sync` (das Fenster nach dem Laden der KI-Applikationen, höchstens alle 2 Minuten;
  „Aktualisieren“ sofort) holt `GET /v1/agents/central/runs?limit=200`, behält die Läufe der KI-Applikationen des
  Routers, die dieser Nutzer hat (`auswertungen/zentral.json`), und holt je KI-Applikation bis zu 10 noch fehlende
  `daten.json` fertiger Läufe über `GET /v1/agents/central/runs/{id}/file` (`centralFileResponse`, wie „Datei
  speichern“). Jede Datei wird gegen die Seite geprüft und als Stand `auswertungen/central_<id>/<Zeit>-z<Lauf>.json`
  abgelegt (höchstens 50); passende Daten nur einmal, nicht passende werden mit Grund gemerkt und nicht wieder
  geholt; Router/Runner nicht erreichbar → beim nächsten Mal. Eine KI-Applikation mit zentralen Läufen erscheint als
  Kachel `central:<id>` (Reiter „Zentral“) statt ihrer Team- oder Für-alle-Kachel; Stand = neuester zentraler Lauf,
  „Frühere Stände“ = die geholten, „Wird geladen …“ bei `queued|running`, „Letzter Fehler“ bei `failed` oder nicht
  passenden Daten. `GET board?key=central:<id>` antwortet wie sonst (dazu `central: true`).
- **Knöpfe** (`ui/boards_central.js`): „Neu laden“ nur für Verantwortliche des Bereichs, wenn die KI-Applikation
  zentrale Rechner hat (ein Rechner, keine Felder: sofort `POST /manage/agents/{id}/run`; sonst „Jetzt zentral
  starten“), danach alle 15 s der neueste Stand, bis der Lauf fertig ist (höchstens 10 Minuten). Alle anderen:
  „Aktualisieren“ (nur den neuesten zentralen Stand holen).
- Tests: `setup/board_share_test.go` (private/fehlende Sammlung und kaputte Seite abgewiesen, gültige eingereicht,
  Freigeben prüft, Vorschau-Daten, Runner legt `daten.json` ab – mit Programm, ohne, fehlgeschlagen –, zentraler
  Stand geholt, gespeichert, Kachel unter „Zentral“, nicht passende Daten, kein zweites Holen).
**Herunterladen (Schritt 4.7, `setup/board_export.go`).** Auf der Seite einer KI-Applikation (wenn
ein Stand gezeigt wird) und oben in der Leiste neben dem Chat (Symbol) öffnet „Herunterladen“ ein Menü:

- **„Als Excel“** (nur, wenn die Ansicht eine Tabelle zeigt; bearbeitbare Tabellen eines Formulars zählen nicht): Das
  Fenster nimmt die Tabellen, wie sie gezeichnet sind – gefiltert, sortiert, mit allen Zeilen (eine Tabelle mit
  „Alle … Zeilen anzeigen“ wird dafür ganz aufgeklappt), Kopfzeile, „Summe“-Zeile – als Text je Zelle, Zellen der
  Zahlenspalten markiert (`bb-n`), und schickt sie an `POST board/excel` (`{title, tables: [{name, head, rows, foot}]}`,
  bis 32 MB, eigener Weg vor der allgemeinen Grenze von 512 KB). Die App schreibt die Datei **selbst** (zip + XML, keine
  Bibliothek, keine Python-Umgebung nötig) nach `~/Downloads/<Titel> <JJJJ-MM-TT>.xlsx` (belegt: „ (2)“ usw.; erst in
  eine Zwischendatei, dann umbenannt): je Tabelle ein Blatt (Name = Überschrift darüber, sonst bei einer einzigen
  Tabelle der Titel, sonst „Tabelle n“; höchstens 31 Zeichen, eindeutig), Kopfzeile fett und fixiert, Spaltenbreiten
  nach Inhalt. Zahlen werden echte Zahlen mit Format: `1.234,5` → `#,##0.0`, `250.000 €` → `#,##0 "€"`, `12,5 %` →
  0,125 mit `0.0%`; in allen Spalten `TT.MM.JJJJ` → Datum (`dd.mm.yyyy`), `TT.MM.JJJJ, hh:mm` → Datum mit Zeit,
  `MM.JJJJ` → Monat (`mm.yyyy`); „–“ bleibt leer; Text in Textspalten bleibt Text (Postleitzahlen mit 0 vorn).
  Danach „Gespeichert.“ mit „Öffnen“ (`POST board/excel-open` mit der Nummer der Datei; öffnet nur hier geschriebene
  Dateien, im Programm des Systems).
- **Zurück zur Seite:** Das Fenster zeichnet den gemerkten Stand und fragt gleich nach dem neuesten (seit setup 0.42.19; vorher blieb „Noch keine Daten“, wenn der Lauf endete, während eine andere Seite offen war). Überholte Antworten verfallen.
- **„Als PDF“**: der Druckdialog des Fensters mit „Als PDF sichern“. WKWebView (macOS) tut bei `window.print()` nichts, dort druckt das Fenster selbst (`brainPrint`). Gedruckt wird ohne Kopf- und Fußzeile des Browsers: unter Windows stand dort die Adresse des Fensters samt Kennung (bis setup 0.42.18; leere Randfelder in `app.css`, und während des Druckens steht die Kennung nicht in der Adresse). Karten bleiben ganz auf einer Seite: im Druck stehen sie untereinander als Block, weil WebKit sie in einer Flex-Spalte zerschnitt und übereinander zeichnete (bis setup 0.42.19). Ein PDF vom Mac kennt keine Durchsichtigkeit innerhalb eines Verlaufs: die Reglerskala war ein schwarzer Balken, eine Fläche verdeckte Raster und Reihen dahinter; `board.css` nimmt im Druck deckende Farben für die Skala und eine im Ganzen durchscheinende Fläche (ab ansichten 1.2.2). Die Summe einer langen Tabelle steht im Druck einmal nach der letzten Zeile, nicht am Fuß jeder Seite (ab ansichten 1.2.3).
  nichts; das Fenster bindet darum `brainPrint` (`window_darwin.go`: `printOperationWithPrintInfo:` des Web-Views,
  als Blatt am Fenster, Breite auf die Seite eingepasst). Unter Windows druckt WebView2 mit `window.print()`
  (ungetestet), im Browser ebenso. Gedruckt wird nur die Ansicht: `html[data-print="board"|"bchat"]` und die
  Druckregeln in `setup/ui/app.css` (`@media print`) – ohne Seitenleiste, Chat, Knöpfe und Aufklapp-Knöpfe, immer
  hell, Kennzahlen und Diagramme nicht über einen Seitenumbruch, Tabellen zeilenweise.

### 14.5 Ansichten im Chat (seit 0.16.0)

Das LLM liefert eine Ansicht im Chat als Codeblock mit der Sprache `brain-ansicht`, die Zeilen im Block
(`docs/plan-ansichten.md` „Ansichten im Chat und der Rückweg“). Die App zeichnet sie **an Stelle des Blocks im
Chat** (Weg A, unten); findet sie den Block dort nicht, in einer **Leiste rechts neben dem Chat** (Weg B).

- **Erkennen** (`setup/board_chat.go`): dieselbe Verbindung zum Ereignisstrom des Dienstes wie die PII-Prüfung
  (`/api/event`, `followEvents`) liefert die Textteile der Antworten: `session.text.started|delta|ended`
  (`sessionID`, `assistantMessageID`, `ordinal`, `delta` bzw. ganzer `text`) und `session.message.content.updated`.
  Ein Block zählt erst, wenn er vollständig ist: öffnende Zeile ```` ```brain-ansicht ```` (auch mehr Backticks),
  schließende Zeile mit mindestens so vielen Backticks – während des Streamens erst mit dem Zeilenumbruch danach,
  am Ende eines Textteils auch ohne. Ein Delta wird nur angehängt, wenn der Anfang des Teils gesehen wurde; sonst
  bringt das Ende (`ended`) den ganzen Text.
- **Prüfen:** jede Fassung eines Blocks einmal über das Plugin (`boardCheck`, die Seite mit ihren Zeilen); das
  Ergebnis bleibt nach dem SHA-256 des Blocks gemerkt (256 Fassungen), derselbe Block in einer anderen Antwort wird
  nicht neu geprüft. Höchstens zwei Prüfungen gleichzeitig. Ein Block über 200 KB wird nicht geprüft und gilt als
  ungültig. Fehlt das Plugin, gibt es keine Ansicht.
- **Gemerkt** je Chat, Nachricht und Nummer des Blocks in der Nachricht: gültig mit Seite, ungültig nur mit Titel;
  höchstens 50 je Chat. Gefolgt wird nur den Chats, die das Fenster zuletzt gezeigt hat (vier); ein Chat, den das
  Fenster öffnet, wird einmal über `GET /api/session/<id>/message?type=assistant&order=desc&limit=100` durchgesehen,
  ebenso nach jedem neuen Aufbau des Ereignisstroms. Jede neue oder geänderte Ansicht meldet die App dem Fenster
  (Ereignis `chatboards`, `{session}`).
- **Fenster** (`setup/ui/boardchat.js`): Die Leiste erscheint, sobald der gezeigte Chat Ansichten hat, und zeigt die
  neueste; bei mehreren darüber eine Auswahl „Ansicht: <Titel>“. Gezeichnet mit `drawBoard` des Plugins (wie
  „KI-Applikationen“), Filter, Reiter und Sortierung je Ansicht im Speicher des Fensters. Ungültig: Titel und „Kann nicht
  angezeigt werden“. Schließbar (×); geschlossen bringt der Knopf „Ansicht“ neben dem Ordner des Chats sie zurück,
  eine neue Ansicht öffnet sie von selbst (außer der Chat zeigt sie selbst, Weg A). Oben „Herunterladen“ (14.4). Breite 42 % (320–600 px), hell und dunkel wie das Fenster. Ohne Plugin
  keine Leiste. Abschlussknöpfe: Rückweg unten (4.5b).
- **Nachfragen und Fundstellen:** Eine Tabellenzeile mit `ask` schickt den Text der Frage als Nachricht in denselben
  Chat (`POST /api/session/<id>/prompt`, `delivery: queue`, höchstens 2000 Zeichen), kurz bestätigt mit „Frage
  gesendet.“. Eine Fundstelle öffnet ihre Datei: Pfad relativ zum Ordner des Chats, absolut, mit `~/` oder
  `file://`; nur Dokumente (PDF, Office, Text, Bilder, E-Mails) öffnen im Programm des Systems, jede andere Datei
  (ein Programm, ein Skript) wird nur im Finder bzw. Explorer gezeigt; fehlt sie: „Die Datei ist gerade nicht
  erreichbar.“ Die Seitenzahl der Fundstelle geht dabei nicht mit.
- API (`/api`): `GET chat/<session>/boards` → `{installed, boards: [{message, index, title, ok, board, kind, fixing,
  form}]}` (älteste zuerst; der Abruf lässt die App dem Chat folgen), `POST chat/ask` (`id`, `note`), `POST chat/source`
  (`id`, `what`), `POST chat/form|chat/submit|chat/keep` (`id`, `what` = `<Nachricht>#<Nummer>`, `form`).

**Reparatur (4.5b).** canto-4 liefert oft ungültige Blöcke und prüft nicht selbst. Endet ein Zug
des Dienstes (`session.execution.succeeded|failed|…`) und hat eine darin gestreamte Antwort eine ungültige Ansicht,
schickt die App die Probleme (`code detail (Stelle)`, höchstens 10, Titel je Ansicht) an denselben Chat zurück:
`POST /api/session/<id>/synthetic` ohne `description`, `delivery: queue`. opencode 2.4.4 gibt das dem Modell als
Eingabe des Nutzers und **zeigt es im Chat nicht an** (Weboberfläche: eine synthetische Nachricht ohne Beschreibung
wird ausgelassen; mit einem echten Dienst und Testmodell geprüft). Die Antwort darauf gehört zur selben Kette:
höchstens **3 Runden je Ursprungsantwort**, dazu höchstens 10 Reparaturen je Chat und Stunde; ist die Antwort wieder
ungültig, endet die Kette nach Runde 3, ohne Antwort auf die Reparatur (Zug ohne Antwort, Fehler beim Senden) sofort.
Nur gestreamte Antworten werden repariert, nie beim Durchsehen gefundene (keine Reparatur alter Chats). Während eine
Reparatur aussteht oder ansteht, zeigt die Leiste „Wird korrigiert …“, danach „Kann nicht angezeigt werden“. Endet
eine Kette mit einer gültigen Ansicht, verschwinden die ungültigen davor aus der Auswahl. Gefolgt wird dafür auch den
Chats der Agentenläufe von brain-setup (`metadata.brainAgent`, beim Start eines Zuges einmal nachgefragt, höchstens 8
zugleich): Dort sieht niemand eine kaputte Ansicht, und ein Formular am Ende eines Laufs muss bedienbar sein.

**Rückweg (4.5b).** Eingaben und der Schritt einer Schrittfolge liegen auf dem Gerät
(`~/.brain-setup/ansichten-chat/<Chat>.json`, je Nachricht und Blocknummer; `chat/form` 0,6 s nach der letzten
Änderung; 60 Tage, höchstens 500 Chats) und kommen nach Neustart oder Update zurück. Ein Abschlussknopf
(`chat/submit`) schickt eine Nachricht des Nutzers (`POST /api/session/<id>/prompt`, `delivery: queue`):
`metadata.displayText` ist die Zeile, die opencode im Chat zeigt, z. B. „Kreditanfrage abschicken – Laufzeit: 84 ·
Sicherheiten: Grundschuld · Gewünschter Auszahlungstermin: 01.03.2027“ (Knopf voran, Bezeichnungen der Felder,
deutsche Formate: `250.000 €`, `3,8 %`, `TT.MM.JJJJ`, ja/nein, Liste der angehakten Schritte, „n Zeilen geändert“ bei
bearbeitbaren Tabellen; leere Felder fehlen); der Text für das Modell ist dieselbe Zeile und darunter JSON
`{ansicht, knopf, aktion, werte}` (nur Felder der Seite). Ein Knopf mit `action: cancel` schickt nur seine Beschriftung
und die Werte im JSON. Vor dem Senden steht „sending“ auf dem Gerät, danach „sent“: ein zweites Senden wird mit
„Schon gesendet.“ abgewiesen, Felder und Abschlussknöpfe bleiben gesperrt (Filter, Reiter, Sortierung und die
Schritte bleiben bedienbar), unter der Ansicht „Gesendet“. Während des Sendens und solange danach eine PII-Prüfung
offen ist: „Wird gesendet …“. Bricht die App mitten im Senden ab, gilt die Ansicht wieder als offen.

**Braucht dich.** Ist die neueste Antwort eines Chats vollständig und enthält ein nicht gesendetes Formular (Ansicht
mit Abschlussknöpfen), steht der Chat in der Liste unter „Braucht dich“ mit „Formular“ (`chatsView` →
`formsWaiting`), bis es gesendet ist oder eine neuere Antwort kommt; der Zustand liegt in derselben Datei und
übersteht einen Neustart. Chats von Agentenläufen (Nr. 12), die seit dem letzten Blick geändert wurden (7 Tage,
höchstens 5 je Abruf der Liste), sieht die App dafür im Hintergrund einmal durch – auch wenn der Lauf endete, während
die App nicht lief. Die gesendete Nachricht startet den Chat wieder; der Eintrag des Laufs in „Verlauf“ bleibt beendet.

**Rechner und „Als KI-Applikation speichern“ (4.5c).** Formeln (`$feld`, `rate`, `pow`, `if`) rechnet
`board.js` bei jeder Eingabe neu, die Eingaben bleiben wie beim Formular auf dem Gerät; ein Rechner ohne Abschlussknöpfe
braucht niemanden. Eine gültige Ansicht mit Daten und ohne Eingaben zeigt oben „Als KI-Applikation speichern“
(`chat/keep`, einmal je Ansicht): eine Nachricht „Als KI-Applikation speichern: <Titel>“ in denselben Chat, für das Modell
mit dem Auftrag, nach den Skills `brain-ansichten`/`brain-agenten` einen eigenen Agenten mit Ausgabetyp `board`
anzulegen (Seite ohne Zeilen, Auftrag, der die Daten holt, ggf. `fetch`, `agents local save`); im Fenster
„Auftrag gesendet.“.

**Weg A – im Chat ersetzen (4.5d, `setup/ui/embed.js`, `setup/board_inline.go`).** `embed.js` beobachtet die
Seite (MutationObserver) und sucht `code.language-brain-ansicht` in `[data-component="markdown-code"]` (die zwei
Merkmale der opencode-Oberfläche, geprüft mit 2.4.4; nach jedem opencode-Update kurz prüfen). Ob ein Block fertig
und gültig ist, entscheidet weiter die App (Ereignisstrom, oben), nicht das DOM:

- Je Block fragt `embed.js` den Proxy: `POST /__brain/board` (`{session, text}`, nur mit dem Cookie des Fensters).
  Die App sucht unter den Ansichten des Chats die mit demselben SHA-256 (Text, ohne Zeilenende am Schluss) bzw.,
  wenn der Text im Chat andere Werte zeigt als der Strom (geschützte Werte), die einzige mit demselben Titel – dann
  wird der Text aus dem Chat gezeichnet. Antwort `{state: ok|invalid|wait|off, message, index, board}`; unbekannt
  heißt `wait`, und die App folgt dem Chat ab dann.
- Anzeige: Der Block wird ausgeblendet (`data-brain-bv="hidden"`), daneben steht ein Kasten `.brain-bv`. Während
  des Streamens und bis die Prüfung da ist „Wird geladen …“ (Nachfragen alle 0,7 s, solange sich der Text nicht
  ändert); gültig: die Ansicht von `drawBoard` (mit Titel), geladen über `/__brain/board.js` und `/__brain/board.css`
  (dieselben zwei Dateien des Plugins wie `/board/`); ungültig: der Block wie bisher mit „Kann nicht angezeigt
  werden“ darunter; ohne Plugin oder nach 60 s ohne Ergebnis bleibt der Block unverändert. Nach Neuladen und
  Sitzungswechsel wird der Block wiedergefunden.
- Farben: `embed.css` setzt im Kasten die Variablen der App (`--bg`, `--card`, `--line`, `--text`, `--muted`,
  `--soft`, `--brand`, `--brand-soft`, `--on-brand`, `--link`, `--ok|warn|err(-soft)`, `--shadow`, `--radius`) für
  hell und dunkel (`html[data-color-scheme]`), damit gleichnamige Variablen von opencode nicht durchschlagen.
- Meldungen an das Fenster (`postMessage`): `{brain: 'board-inline', session, message, index}` für jede im Chat
  gezeigte (auch ungültige) Ansicht – die Leiste daneben hält sich dann zurück (geschlossen, Knopf „Ansicht“ holt
  sie); `{brain: 'board-ask', session, text}` und `{brain: 'board-open', session, doc}` gehen wie aus der Leiste an
  `chat/ask` bzw. `chat/source` (`boards.js`). Ein Abschlussknopf schickt `{type: 'brain-board-submit', session,
  message, index, button, values}` und sperrt die Felder der Ansicht.
- **Rückweg aus dem Chat (4.7):** Das Fenster nimmt `brain-board-submit` nur vom Ursprung des Chat-Rahmens an
  (`boards.js`, wie die anderen Meldungen) und gibt ihn an denselben Rückweg wie die Leiste (`bchatFromFrame` →
  `bchatSend` in `boardchat.js`: `POST chat/submit` mit `id`, `what` = `<Nachricht>#<Nummer>`, `form: {button:
  {label, action}, values}`). Gesendet oder schon gesendet (409 „Schon gesendet.“) bleibt die Ansicht gesperrt; ein
  zweiter Klick während des Sendens schickt nichts. Schlägt es fehl: die Meldung als Hinweis und `{brain:
  'board-unlock', message, index}` an den Rahmen, der die Felder wieder freigibt. Die Antwort von `/__brain/board`
  trägt dafür `form` (gemerkte Eingaben und `state`): nach Neuladen zeigt der Chat die Eingaben wieder und eine
  gesendete Ansicht gesperrt – auch eine, die in der Leiste gesendet wurde.
- **Leiste hält sich zurück:** Kommt eine neue Ansicht und zeigt der Rahmen gerade diesen Chat (`state.frame.ready`,
  `session`), öffnet `boardchat.js` die Leiste nicht sofort, sondern wartet 3 s (`BCHAT_HOLD`), ob der Chat sie selbst
  zeichnet (`board-inline`); nur wenn nicht, öffnet sie sich (Weg B als Rückfall). Eine Ansicht, die der Chat schon
  zeigt, öffnet die Leiste nie von selbst; ohne Rahmen wie bisher sofort. Kein Aufblitzen der Leiste mehr.
- **Abnahme:** Ansichten im Chat und KI-Applikationen prüft der Bereich `ansichten` der Abnahme
  ([`abnahme/README.md`](../abnahme/README.md), „Bereich `ansichten`“) mit erfundenen Bankdaten (Kredit,
  Compliance, Kunde und Depot, unsaubere CSV/Excel, Python-Rechnungen, Rückfrage, »Neu laden«, Zeitplan,
  MCP-Ereignis der Demo-Bank, Teilen): Aufbau und Zahlen gegen die eigene Nachrechnung, keine erfundenen Zahlen.
  Noch keine Freigabe-Sperre, bis der Bereich zweimal auf beiden VMs bestanden hat.

### 14.5a Unter-Agenten eines Chats (seit 0.40.26)

Über dem Chat steht der Knopf **»Unter-Agenten«**, sobald der Chat einen Helfer gestartet hat (Rechercheur
der Tiefenrecherche, Experten des Gremiums, Prüfer, allgemeine Unter-Agenten). Er zeigt wie »PII« und
»Sicherheit« den Zustand: Das Symbol pulsiert, solange einer läuft, »· n aktiv«; nach einem Fehler rot mit
»· n Fehler«; sonst grün. Der Dialog listet je Helfer Name, Auftrag, Zustand (läuft, fertig, Fehler, beendet)
und Dauer, dazu »Beenden« für einen laufenden (opencode `…/interrupt`) und »Beendete entfernen (n)«. Das
Ergebnis eines Helfers steht im Chat und bleibt, auch wenn seine Sitzung entfernt wird. Hat ein Chat mehr als
20 beendete, entfernt brain-setup beim nächsten Abruf die ältesten, die seit mindestens 10 Minuten fertig sind.
Server: `POST /api/chat/subagents|subagents/stop|subagents/tidy` (`unteragenten.go`), Fenster:
`ui/unteragenten.js`; die Liste wird nur für den offenen Chat abgefragt, alle 3 s, solange einer läuft.

### 14.5b Projekte (seit 0.41.0)

Ein **Projekt** ist eine benannte Vorlage für alles, was die Leiste über einem Chat einstellt: Arbeitsordner,
weitere Ordner, Skills, Konnektoren, Wissen, »DSGVO«, »Belege«, dazu Modell und Denken; optional eine
Beschreibung. Links stehen die Projekte über »Chats«, jedes mit seinen Chats darunter. Wartende und
fehlgeschlagene Chats stehen wie bisher oben unter »Braucht dich«.

- **Neuer Chat im Projekt** (»+« am Projekt, Ordner-Knopf neben »Neuer Chat«): Er beginnt mit den Einstellungen
  des Projekts und lässt sich danach einzeln ändern. Ordner, Regeln und Modell stehen schon im Aufruf, der den Chat
  anlegt; Wissen, DSGVO und Belege folgen, bevor das Fenster ihn zeigt. Was nicht geht, sagt ein Hinweis. Fehlt
  ein selbst gewählter Ordner des Projekts, entsteht kein Chat; der eigene wird neu angelegt.
- **Ein geändertes Projekt** ändert keinen vorhandenen Chat.
- **Skills, Konnektoren, Wissen:** Gespeichert wird nur, was vom allgemeinen Stand abweicht. Alles andere folgt weiter
  den Einstellungen unter »Skills«, »Konnektoren« und »Wissen«. Ein »Aus« des Projekts gilt auch, wenn die Liste
  der Konnektoren gerade nicht lesbar ist.
- **Modell:** Gibt es die Kennung nicht mehr, nimmt der Chat das Modell mit demselben Namen ohne Version, sonst
  das Standardmodell mit Hinweis.
- **Standardprojekt:** »Neuer Chat« beginnt dort. Ohne Standardprojekt wie bisher: eigener Ordner je Chat.
- **Projekte der Teams (seit 0.41.1):** Für jedes Team des Nutzers legt die App einmal ein Projekt mit dem Namen des Teams und
  Standardeinstellungen an, auch für ein später dazukommendes Team. Jeder Chat darin hat seinen eigenen Unterordner (seit
  0.41.3). Beim ersten Mal wird das erste Team (Reihenfolge des Routers) Standard, wenn der Nutzer noch keines hat. Ohne
  Team entsteht keines. Gelöschte kommen nicht wieder; ein Projekt gleichen Namens bleibt, wie es ist
  (`ensureTeamProjects`, vermerkt unter `teamprojekte`).
- **Arbeitsordner:** Vorgabe ist der Ordner des Projekts `<Basisordner>/Projekte/<Name>`, angelegt beim Speichern (gibt es ihn schon,
  »<Name> (2)«); ein anderer lässt sich wählen. »Eigener Unterordner für jeden Chat« (`jeChat`, seit 0.41.3; bei neuen Projekten an seit 0.41.4) legt jedem Chat
  einen Ordner `<Zeit>` darin an, sonst teilen sich die Chats den Ordner. Beim Umbenennen behält der Ordner seinen Namen. Beim Löschen des
  Projekts geht er nur mit, wenn er leer ist und kein Chat darin arbeitet.
- **Basisordner (seit 0.41.3, `basisordner.go`):** Unter ihm entstehen `Projekte/<Name>` und `Chats/<Zeit>`. Vorgabe `~/Brain Agent`; der Nutzer
  wählt ihn bei der Einrichtung (Schritt »Ordner für Projekte und Chats«) oder in den Einstellungen (`settings.json`:
  `basisordner`, frühere unter `fruehereBasisordner`). Vorhandene Ordner bleiben, wo sie sind; nur leere, unbenutzte
  Projektordner ziehen um. Ist er nicht erreichbar (Laufwerk nicht verbunden), entsteht kein Chat, und die Meldung nennt
  die Einstellungen. API: `GET`/`POST /api/basisordner` (`dir`, leer = Vorgabe).
- **Knopf »Projekt« über dem Chat:** verschiebt den Chat; seine Einstellungen bleiben. »Einstellungen des Projekts
  übernehmen« setzt sie um, samt Ordnerwechsel mit der Frage »Mitnehmen / Liegen lassen« (14.5, `chat_umzug.go`). Ein noch
  leerer Chat übernimmt sie beim Verschieben sofort. »Als neues Projekt speichern …« füllt die Seite eines neuen
  Projekts aus dem Chat; ein eigener Ordner unter `~/Brain Agent/Chats` wird zum gemeinsamen Ordner des neuen Projekts.
- **Archivieren** blendet das Projekt mit allen Chats aus (Seite »Archiv«). »Wiederherstellen« bringt genau die Chats
  zurück, die mit ihm gingen.
- **Löschen:** nur das Projekt (seine Chats bleiben, ohne Projekt) oder mit allen Chats, auch den archivierten. Sie
  liegen dann 30 Tage im Papierkorb. Arbeitet einer gerade, wird nichts gelöscht; lässt sich einer nicht löschen, bleibt
  das Projekt. Dateien im Arbeitsordner bleiben, außer den ausdrücklich mitgelöschten.

Gespeichert in `~/.brain-setup/projekte.json` (für Chats gesperrt, `src/konfig.js`; eine unlesbare Datei wird gemeldet und
nie überschrieben). Die Zugehörigkeit steht in den Metadaten der Sitzung (`brainProject`). Server: `projekte.go`
(`POST /api/projekte/optionen|speichern|standard|loeschen|archivieren|chats|ordner|aus-chat`, `chat/projekt`, `chat/new` mit
`project`: Kennung, `""` oder `"standard"`), Fenster: `ui/projekte.js`. Tests: `projekte_test.go`,
`test/projekte-browser.test.mjs`, Abnahmebereich `projekte`.

### 14.6 Fähigkeiten eines Agenten, KI-Applikationen als Ort zum Benutzen (seit 0.20.0, Router ≥ 0.1.290)

Ein Agent hat eine **Eingabe** (die Felder vor dem Start, bisher „Formular“), einen **Auftrag**, seine
**Fähigkeiten und Rechte** und ein **Ergebnis**: *Antwort im Chat*, *Datei* oder *KI-Applikation* (bisher
„Auswertung“; intern weiter `output.type: board`, Ordner `~/.brain-setup/auswertungen/`).

- **Fenster:** „KI-Applikationen“ ist der Ort zum Benutzen – oben „Zum Ansehen“ (Agenten mit dem Ergebnis
  KI-Applikation, mit Stand), darunter „Zum Starten“ (alle anderen Agenten nach Gruppen; ohne Eingabe startet
  einer ohne Dialog), Reiter nach Herkunft, „Alle Läufe“. Unter „Agenten“ wird nur noch angelegt, bearbeitet,
  geteilt und verwaltet („Eigene Agenten“ mit dem Ergebnis je Agent, „Verwalten“).
- **Editor:** Allgemein · Eingabe · Auftrag · Fähigkeiten und Rechte · Ergebnis · Modell · Frühere Fassungen.
  „Fähigkeiten und Rechte“ zeigt dieselbe Leiste wie über einem Chat (Skills, Konnektoren, Wissen mit Zahl) und
  dasselbe Auswahlfenster (Suche, „Dabei“, „Nicht dabei“); was dabei ist, nutzt der Agent, und nichts sonst.
  Einträge, die auf diesem Gerät aus sind oder fehlen, stehen mit diesem Hinweis darin. Ein neuer Agent beginnt
  mit dem, was auf dem Gerät „Immer dabei“ ist; ein Agent von vorher mit dem, was er bisher nutzte (sein
  Wissen – bei „Zusätzlich zu meinen“ dazu die vorbelegten Sammlungen –, der Konnektor seines Ereignisses, alle
  Skills, wenn seine Rechte alle erlaubten). Gespeichert werden drei vollständige Listen (`capabilities`,
  Vertrag 2.2, [`agents-contract.md`](agents-contract.md)); „Nur diese“ und „Zusätzlich zu meinen“ gibt es nicht mehr.
- **Lauf:** Ist ein gewählter Eintrag auf dem Gerät aus, fehlt er oder braucht ein Konnektor eine Anmeldung,
  startet der Lauf nicht („Braucht den Skill „Office-Dateien“, der auf diesem Gerät aus ist.“, „„Postfach“
  braucht eine Anmeldung.“); bei Regelmäßig und Bei Ereignis steht das als gescheiterter Lauf unter „Alle Läufe“.
  Sonst werden die Listen beim Anlegen der Sitzung zu Regeln (`setup/agent_caps.go`). Eine Ausführung ändert
  die Fähigkeiten nicht. Agenten ohne `capabilities` laufen wie bisher, bis sie im Editor gespeichert werden.
- **Rückfrage:** das Formular, das das Modell im Chat zeigt, steht unter „Braucht dich“ mit „Rückfrage“.
- **Im Chat:** `brain-setup agents local schema` nennt die Skills, Konnektoren und Sammlungen des Geräts; der
  Skill `brain-agenten` schreibt immer alle drei Listen.

## 15. Wissen: Sammlungen verwalten (seit 0.10.0; eine Art Sammlung seit 0.13.0)

Unter **Wissen** in der Seitenleiste verwaltet die App die Sammlungen des Plugins
`opencode-wiki` ([`wiki.md`](wiki.md)), mit Knöpfen statt mit `/wiki …` im Chat. In der Liste öffnet
der Name eine Sammlung wie „Öffnen“ (seit 0.22.9). Seit 0.13.0 gibt es
nur noch eine Art: Eine Sammlung hat einen Speicherort und beliebig viele Quellen (Ordner mit
Filtern oder einzelne Dateien), die am Ort gelesen werden. Ihre Dateien sind immer aufgelistet;
Zusammenfassungen schreibt das Modell nur für gewählte Dateiarten oder Dateien und nur auf
Knopfdruck. Plan und verbindliche Schnittstelle: [`plan-wissen-vereint.md`](plan-wissen-vereint.md).

Die App hat dafür keine eigene Logik: `wissen.go` ruft `wiki.py … --json` auf, die Kopie im
Skill-Ordner (`<opencode-Konfiguration>/skills/llm-wiki/scripts/wiki.py`), mit dem Interpreter der
gemeinsamen Python-Umgebung oder sonst einem Python ab 3.10 aus dem Suchpfad. Fehlt der Skill oder
ein passendes Python, steht dort „Wissen ist noch nicht eingerichtet.“ Beim Start ruft die App einmal
`migrate --json` im Hintergrund auf (alte Korpora und Wikis werden zu Sammlungen; ohne den Befehl
geschieht nichts).

| In der App | Wiki-Befehl |
|---|---|
| Liste (Seitenleiste und Seite „Wissen“) mit Herkunft, Dateizahl und „Im Chat“ | `list` · `config --wiki N --search always\|on-demand` |
| **Neu anlegen**: Name, Beschreibung (freiwillig, eine Zeile), Quellen (je Ordner „Unterordner“, „Ordner ausnehmen …“, Dateiarten alle / nur diese / alle außer diesen), Zusammenfassungen (Keine / Für Dateiarten), unter „Weitere Einstellungen“ Speicherort (Vorgabe `~/Wissen/<Name>`) und „Größere Dateien auslassen als“ | `init <Speicherort> --name N` · mit Beschreibung `config --wiki N --description T` · `summaries --wiki N --kinds …` · je Quelle `source add --wiki N <Pfad> [--no-recursive] [--exclude D]… [--types only\|except --kinds …] --max-size MB -v` („keine Grenze“ = `--max-size 0`) |
| Nach „Anlegen“: Fortschritt, dann Dateizahl und „n zum Zusammenfassen vorgemerkt“; „Jetzt zusammenfassen“ nur, wenn etwas offen ist | `files --wiki N --limit 1` (`total`, `counts`) |
| Seite einer Sammlung: „Abgeglichen …“, Rechte | `status`, `permissions` |
| Beschreibung (nur mit Schreibrecht und nicht bei zentralen Sammlungen änderbar, gespeichert beim Verlassen des Felds; sonst nur der Text, wenn es einen gibt) | `config --wiki N --description T` (leer: keine; eine Zeile, höchstens 200 Zeichen) |
| Kacheln Dateien / Aktuell / Veraltet / Fehlt / Ohne Zusammenfassung (filtern die Liste wie die gleichnamigen Filter darüber) | `counts` aus `files` |
| Im Chat: Immer dabei / Auf Anfrage | `config --wiki N --search always\|on-demand` |
| Zusammenfassen: Dateiarten-Chips (schnelle Klicks nacheinander, immer mit der zuletzt gewählten Auswahl) | `summaries --wiki N --kinds k,k` |
| Quellen mit Filtern in Worten, „Ändern“, Entfernen, „Quelle …“ (Ordner mit Filtern oder Datei) | `sources` · `source set` mit dem ganzen Stand (`--recursive\|--no-recursive`, `--clear-exclude` und die `--exclude`, `--types all` bzw. `--types only\|except --kinds …`, `--max-size`), damit sich Filter auch wieder lockern lassen · `source remove` · `source add` |
| Dateien: Suche, Filter, je 25 mehr, Mehrfachauswahl → „Zusammenfassen“ | `files --wiki N [--status S] [--query Q] --limit 25 --offset O` |
| Klick auf eine Datei: Seitenblatt mit der Zusammenfassung, Daten, Status, Hinweis bei veralteter Zusammenfassung, „Datei öffnen“, „(Neu) zusammenfassen“ | `summary --wiki N --file <Original>` |
| „Zusammenfassen (n)“ oben, „Zusammenfassen“ für gewählte Dateien | ein neuer Chat „Wissen: N“ (Ordner: Home) mit dem Auftrag des Skills (Ingest), der `--wiki "N"` nennt; gewählte Dateien vorher `summaries --pick` (schlägt das fehl, öffnet sich kein Chat); im Chat ist genau diese Sammlung an (`chat --session <Chat> --dir ~ --set N --on`, jede andere dort eingeschaltete `--off`). Höchstens 40 Dateien je Chat; bei mehr meldet die App „40 von n werden zusammengefasst.“ |
| Probesuche | `search <Wörter> --wiki N` |
| „Abgleichen“ oben | `sync --wiki N` |
| Karte „Automatisch aktualisieren“ unter den Kacheln: Abgleichen Von Hand / Täglich / Wöchentlich; ohne „Von Hand“ dazu „Danach zusammenfassen“: Nein / Neue Dateien / Neue und veraltete Dateien (Vorgabe Nein); ohne „Nein“ dazu „Modell“: Canto 4 (lokal) / Rhapsody 4.1 (Cloud) (Vorgabe Canto 4) und die Zeile „Höchstens 40 Dateien je Durchgang, der Rest folgt beim nächsten Mal.“ Ohne Schreibrecht nur angezeigt | Zeitplan `0 12 * * *` bzw. `0 12 * * 1`, Wahl `summarize` `""`/`new`/`all`, `model` `canto-4`/`rhapsody-4.1` (siehe unten) |
| Rechte (Lesen und suchen, Ändern und abgleichen) | `config --wiki N --read/--no-read --write/--no-write` |
| „…“: Umbenennen, „Aus der Liste nehmen“, „Speicherort öffnen“ | `rename N neu --keep-folder` · `unregister N` |

**Wissen im Chat.** Über jedem Chat steht neben Ordner und PII der Knopf **Wissen** mit der Zahl
der Sammlungen, die dieser Chat nutzt. Er öffnet „Wissen in diesem Chat“: Suchfeld, Gruppen
„Dabei“ und „Nicht dabei“, je Sammlung ein Schalter mit Name und Dateizahl, „Zurücksetzen“ nur nach
einer Änderung. Unter dem Namen steht die Beschreibung der Sammlung, ohne eine die Dateizahl; so
auch in der Wissen-Liste des Agenten-Editors und in `/wissen` im Terminal. Dahinter `chat --session <Chat> --dir <Ordner des Chats> --json`, beim Schalten
`--set N --on|--off`, beim Zurücksetzen `--reset`. Schnelle Klicks werden der Reihe nach geschickt,
einer nach dem anderen; die Anzeige folgt dem letzten Klick. Die Wahl gilt je Chat und bleibt beim Fortsetzen;
ohne Wahl gilt die Vorbelegung (alle „Immer dabei“ und die „Auf Anfrage“-Sammlungen, deren
Speicherort im Ordner des Chats liegt). Ohne Sammlung steht im Fenster „Keine Sammlungen.“, ohne Wiki oder Python „Wissen ist noch nicht
eingerichtet.“, bei einem anderen Fehler „Das hat nicht geklappt.“

- **Speicherort**: Ohne eigene Wahl nimmt die App `~/Wissen/<Name>` (bzw. `$LLM_WIKI_HOME/<Name>`), wenn
  der Ordner neu oder leer ist, sonst still `~/Wissen/<Name> 2`, `… 3` usw. Ein selbst gewählter
  Ordner muss leer sein („Der Ordner ist nicht leer. Bitte einen leeren Ordner wählen.“, Grund
  `not_empty` von `init`) und darf nicht in einer der Quellen liegen („Der Speicherort darf nicht in
  einer Quelle liegen.“, prüft die App vor `init`, Grund `inside_source`).
- **Namen** werden zusammengesetzt übernommen (macOS liefert „ä“ aus Ordnernamen oft als „a“ + Akzent;
  die App setzt die üblichen lateinischen Buchstaben zusammen, sonst gilt der Name als nicht zulässig).
  Die Listen sind ohne Rücksicht auf Groß-/Kleinschreibung sortiert.
- **Fehlermeldungen** zeigt die App nie als Text von `wiki.py` oder des Systems, sondern nur als den
  festen Satz zum `reason` der JSON-Antwort (Tabelle „Fehlergründe“ in
  [`plan-wissen-vereint.md`](plan-wissen-vereint.md)); ohne bekannten Grund „Das hat nicht geklappt.“
- **Aufnehmen und Abgleichen** laufen im Hintergrund, eines je Sammlung zur selben Zeit. Die Seite
  zeigt den Fortschritt: Die App liest die Zeilen `[n/gesamt]`, die `wiki.py -v` schreibt, und
  meldet sie über das Ereignis `wissen`. `GET /api/wissen/jobs` liefert nur diesen Stand,
  `GET /api/wissen` die ganze Liste. Alle übrigen Aufrufe sind `POST /api/wissen/<was>` mit
  `{"wissen": {…}}`: `suggest`, `detail`, `create`, `source-add`, `source-set`, `source-remove`,
  `sync`, `summaries`, `files`, `summary`, `search`, `mode`, `description`, `rights`, `rename`, `remove`,
  `schedule`, `write`, `open`, `chat`. Entfallen sind `import`, `drop`, `use` und `lint`.
- **Regelmäßig abgleichen** (mit Schreibrecht): Der Zeitplan steht in
  `~/.brain-setup/agents-local.json` unter `wissen`. Die App hält je Zeitplan eine
  opencode-Automation `Brain-Agent Wissen N abgleichen (brain-wiki <Prüfsumme>@s)` mit
  `brain-setup wissen sync N`; er steht unter „Automationen“. Ein älterer, eigener Plan wird als
  „Täglich“ (jeder Tag oder Mo–Fr) bzw. „Wöchentlich“ angezeigt, bis er neu gewählt wird.
- **Danach zusammenfassen** (`summarize` im Zeitplan, seit 0.22.7): Mit „Neue Dateien“ bzw. „Neue
  und veraltete Dateien“ lautet der Befehl `brain-setup wissen sync N --zusammenfassen=new|all
  --modell=canto-4|rhapsody-4.1` (eine Änderung der Wahl ändert die Automation; ein älterer Zeitplan
  ohne Modell nimmt Canto 4; bis 0.22.8 gingen die Werte dieser beiden Angaben beim Einlesen
  verloren, die Automation glich nur ab). Nach einem gelungenen Abgleich fragt er `pending --wiki N` ab: `new`
  nimmt nur „Fehlt“ (`miss`), `all` erst diese, dann „Veraltet“ (`old`); höchstens 40 Dateien je
  Lauf, der Rest wartet auf den nächsten. Wartet nichts davon, startet nichts. Sonst öffnet er
  denselben Auftrag wie „Zusammenfassen“ (Ingest, nur diese Sammlung an, die Dateien einzeln
  genannt), aber unbeaufsichtigt: mit dem gewählten Modell (`llmrouter/<Modell>`), Metadaten
  `unattended`, `view`, `trigger: schedule`, Rückfragen verboten, der PII-Schutz deckt neue Funde
  sofort (bei Rhapsody 4.1 gehen also nur gedeckte Werte in die Cloud; Canto 4 bleibt lokal). Der Lauf steht als „Wissen N“ unter
  „Alle Läufe“ (bleibt auf dem Gerät), wird nach dem Ende archiviert; der Befehl wartet darauf.
  Ohne diese Wahl gleicht der Befehl nur ab, wie bisher.
- **Ohne Zeitplan nie automatisch zusammengefasst**: Abgleich und Anlegen merken passende Dateien nur
  vor („Fehlt“); geschrieben wird im Chat oder mit „Danach zusammenfassen“.
- **Aus der Liste nehmen** löscht nichts: Speicherort, Quellen und Dateien bleiben.
- **Zentrale Sammlungen pflegen** (seit 0.22.7): Eine Team-Sammlung pflegen die
  Team-Verantwortlichen, eine Sammlung „Für alle“ die Verantwortlichen für alle – dieselbe Rolle des
  Routers wie bei Agenten (`GET /me` → `steward`, Bereich `team:<id>` bzw. `global`; das Team nennt
  die zentrale Liste mit `team` – die Nummer steht in der Router-GUI unter Nutzer › Teams, Spalte „Nr.“; docs/wiki.md „Wer zentrale Sammlungen pflegt“). Für sie zeigt die
  Seite „Abgleichen“, „Zusammenfassen“, die Dateiarten, „Automatisch aktualisieren“ und die
  Beschreibung; der Kopf sagt „Gepflegt von: Team-Verantwortliche“ bzw. „Gepflegt von:
  Verantwortliche für alle“. Alle anderen sehen nur, ohne Knöpfe. Auch die App selbst lässt
  `wissen/sync`, `summaries`, `write`, `schedule` und `description` einer zentralen Sammlung nur
  für sie zu („Diese Sammlung pflegen nur ihre Verantwortlichen.“; ist der Router nicht
  erreichbar: „Der Router ist gerade nicht erreichbar – zentrale Sammlungen lassen sich jetzt
  nicht pflegen.“); die Antwort von `/me` gilt eine Minute. Für diese Sammlungen ruft sie
  `wiki.py` mit `LLM_WIKI_HEAD` auf und markiert den Chat, der zusammenfasst (`chat --head`). Ein
  Zeitplan läuft auf dem Gerät der/des Verantwortlichen wie ein eigener; wer es nicht mehr ist,
  verliert die Automation beim nächsten Abgleich der Agenten (ohne Antwort des Routers bleibt sie),
  und `brain-setup wissen sync` verweigert dann. Das Netzlaufwerk richten die Verantwortlichen
  selbst ein; die App prüft daran nichts.
- Zentrale Einträge (globale und Team-Listen) sind für alle lesbar und durchsuchbar. „Im Chat“ gilt
  je Nutzer und ist dort fest; Quellen, Rechte, Umbenennen und Entfernen sind gesperrt. Sie zu verwalten, zu teilen und
  einzureichen ist geplant (Schritte W5 und W6 des Plans) und braucht den Router.

## 16. Skills und Konnektoren (Wellen 1, 2a und 2b, noch nicht veröffentlicht)

Zwei Einträge in den **Einstellungen** (seit setup 0.42.23, davor in der linken Liste unter „Wissen“): **Skills** und **Konnektoren**, je mit Zähler (`faehCard`). Jeder öffnet eine Übersicht
wie „Wissen“ (Reiter Alle / Eigene / Vorgegeben, je Zeile Herkunft, Stufe und „Öffnen“) und je Eintrag eine
Seite mit Einstellungen. Plan: [`plan-skills-konnektoren.md`](plan-skills-konnektoren.md). Code:
`setup/faehigkeiten.go`, `setup/faehigkeiten_chat.go` (Regeln, Wahl je Chat, Anmeldung),
`setup/faehigkeiten_events.go` (Ereignisse), `setup/ui/faehigkeiten.js`.
Gemessene Grundlage: [`plan-skills-konnektoren-0-ergebnis.md`](plan-skills-konnektoren-0-ergebnis.md). Noch nicht
enthalten: Skills und Konnektoren als Felder eines Agenten (`skills`, `connectors`).

- **Stand 0.17.0, geändert am 2026-12-07:** Die Anleitung (`SKILL.md`) zeigt die Seite bei jedem Skill, auch
  bei vorgegebenen; „Bearbeiten“ gibt es nur bei eigenen. Eine Stufe aus dem Manifest ist nur eine Vorgabe:
  Der Benutzer ändert jede Stufe selbst, und im Chat schaltet er „Auf Anfrage“ wie „Immer dabei“ zu und weg. Im Terminal
  heißen die Befehle `/skills-chat` und `/konnektoren` (Plugin `konnektoren/`);
  opencode hat ein eigenes `/skills`.
- **Skill** = Ordner mit `SKILL.md` in `<configDir>/skills`. „Vorgegeben“ ist er, wenn eine Markierung
  unserer Plugins im Ordner liegt (`.opencode4brain-version`, `.opencode-wiki-version`,
  `.opencode-ansichten-version`, `.opencode-make-it-click-version`, `.opencode-uebersetzungen-version`,
  seit 0.24.3 `.opencode-mail-kalender-version` und `.opencode-tambas-version`; erste Zeile = Version) oder `SKILL.md`
  die Markierung von brain-setup trägt (`brain-agenten`). Alles andere ist „Eigene“.
  „Neu“ kopiert einen gewählten Ordner nach `<configDir>/skills/<name>` (Name aus `SKILL.md` oder vom Ordner,
  nur a–z, 0–9, Bindestrich; nie über einen vorhandenen). „Entfernen“ verschiebt nach
  `<configDir>/skills-entfernt/<name>-<Zeit>`.
- **Konnektor** = Eintrag in `opencode.json`. opencode 2.4.4 liest `mcp.servers.<name>`
  (`{"type": "remote", "url", "headers", "oauth"}` oder `{"type": "local", "command": […], "environment"}`,
  abgeschaltet mit `"disabled": true`) und versteht noch die ältere Form `mcp.<name>` mit `"enabled"`.
  Neue Einträge schreibt die App in der heutigen Form; vorhandene ändert sie an ihrem Ort, Feld für Feld –
  Kommentare, Reihenfolge und fremde Schlüssel bleiben. Vor jeder Änderung entsteht
  `opencode.json.vor-konnektor-<Zeit>` (die letzten 5 bleiben); danach wird die Datei gelesen, bei einem
  Fehler kommt die Kopie zurück. Anzeigename, Beschreibung und Art der Anmeldung stehen in
  `brain-faehigkeiten.json` (`connector_info`), weil `opencode.json` dafür keinen Platz hat.
- **Schlüssel** eines Konnektors: Datei `<configDir>/konnektor-<name>.key` (Rechte 600); in `opencode.json`
  steht nur der Verweis – bei einer Adresse `headers.Authorization: "Bearer {file:konnektor-<name>.key}"`,
  bei einem Programm `environment.API_KEY: "{file:…}"`. „Nicht nötig“ und „Schlüssel“ setzen bei einer
  Adresse `"oauth": false`.
- **Zugangsdaten** (seit 0.24.0): ein Skill oder ein zentraler Konnektor, der Server, Benutzer oder
  Passwort braucht, nennt Felder (`key` in Großbuchstaben, `label`, `hint`, `default`, `kind`: `text`,
  `number`, `bool`, `secret`); die Seite des Skills bzw. Konnektors zeigt sie unter „Zugangsdaten“. Die
  Werte bleiben auf dem Gerät, nie im Ordner des Skills, nie im Manifest; ein Passwort sieht das Fenster
  nicht wieder (nur „gespeichert“), leer gelassen bleibt es.
  - Skill: Felder in `zugang.json` neben `SKILL.md`; Werte in `<configDir>/skill-zugang/<id>.env`
    (`KEY=Wert`, Rechte 600), das Skript des Skills liest sie. So geht ein Skill wie `tambas` wie jeder
    andere aus, und jedes Gerät bringt seinen eigenen Zugang mit. Entfernen des Skills löscht die Datei.
  - Konnektor: Felder im Manifest, `faehigkeiten.connectors.<name>.fields`; jeder Wert eine eigene Datei
    `<configDir>/konnektor-zugang/<name>/<KEY>` (Rechte 600), die Einstellungen des Konnektors im Manifest
    nehmen sie mit `{file:konnektor-zugang/<name>/<KEY>}` (Header, Umgebung). brain-setup legt jede dieser
    Dateien an, bevor es `opencode.json` schreibt (leer bzw. mit dem `default`), weil opencode ohne die
    Datei eines `{file:…}` nicht startet; Eingetragenes bleibt.
- **Zustand** eines Konnektors: `GET /api/mcp` des laufenden Dienstes (`data: [{name, status: {status}}]`;
  `connected` → verbunden, `needs_auth` → Anmeldung nötig, `failed` → nicht erreichbar). Antwortet der Dienst
  nicht, steht kein Zustand da.
- **Stufen** (Aus · Auf Anfrage · Immer dabei): `<configDir>/brain-faehigkeiten.json`,
  `{"skills": {"<name>": "off|ask|always"}, "connectors": {…}}`. Ohne Eintrag: vorgegebene Skills „Immer
  dabei“, eigene Skills und alle Konnektoren „Auf Anfrage“. „Aus“ schaltet einen Konnektor zusätzlich in
  `opencode.json` ab.
- **Was eine Stufe bewirkt** (Regeln in `opencode.json`, ohne Neustart des Dienstes wirksam):

  | Stufe | In `opencode.json` |
  |---|---|
  | Aus | `policies`: `{"action": "skill.use", "resource": "<id>", "effect": "deny"}` bzw. `{"action": "mcp.use", "resource": "<name>", "effect": "deny"}`; Konnektor zusätzlich abgeschaltet |
  | Auf Anfrage | `permissions`: `{"action": "skill", "resource": "<id>", "effect": "deny"}` bzw. `{"action": "<name>_*", "resource": "*", "effect": "deny"}` |
  | Immer dabei | keine Regel |

  Die App schreibt sie beim Setzen einer Stufe, beim Hinzufügen, Umbenennen und Entfernen und gleicht sie beim
  Laden der Listen und nach jeder Statusabfrage ab (so gelten die Vorgaben ohne Klick). Sie
  fasst nur Regeln genau dieser Form für Namen an, die sie kennt; fremde Regeln, die Reihenfolge und Kommentare
  bleiben. Stimmt die Datei schon, wird nichts gesperrt, kopiert oder geschrieben. Eine Liste, die durch die
  letzte eigene Regel leer wird, verschwindet wieder. Ein Gerät ohne `opencode.json` bekommt keine.
  Konnektoren stehen nie mit `"codemode": false` in der Datei (beim Speichern eines eigenen wird es entfernt):
  Sonst stünden ihre Werkzeuge in jeder Anfrage, und jedes Umschalten im Chat kostete den Cache des Modells.
  Ein neuer Konnektor wird abgelehnt, wenn sein Name mit `<vorhandener>_` beginnt oder ein vorhandener mit
  `<neuer>_` (der Platzhalter `<name>_*` träfe sonst den anderen).
- **Für das Plugin `konnektoren/`** (Terminal, Desktop; es kann das Manifest nicht lesen) schreibt die App in
  `brain-faehigkeiten.json` zusätzlich `"defaults": {"skills": {"<id>": "<Stufe>"}, "connectors": {…}}` (Vorgaben
  des Manifests) – nur wenn sich etwas ändert. Ein `"fixed"`-Teil früherer Versionen wird dabei entfernt und
  zählt nirgends. Seit 0.35.14 gelten diese gemerkten Vorgaben auch im Fenster, solange die App kein Manifest
  hat (gleich nach dem Start, Router kurz nicht erreichbar), und werden dann nicht gelöscht – vorher galt
  jeder mitgelieferte Skill dann als „Immer dabei“, ein vom Manifest abgeschalteter (tambas) kam an.
- **Wahl je Chat**: Über dem Chat stehen „Skills“ und „Konnektoren“ mit Zähler (nur, wenn es etwas zu wählen
  gibt), daneben „Wissen“. Das Fenster ist wie das von Wissen gebaut (Suche, „Dabei“, „Nicht dabei“, Schalter,
  „Zurücksetzen“; jeder Eintrag mit Schalter und einer Zeile, wofür er da ist – bei mitgelieferten
  Skills der feste Satz der App, sonst der erste Satz der eigenen Beschreibung; bei Konnektoren ohne
  Verbindung statt dessen „Anmeldung nötig“, „Nicht erreichbar“ oder „wird verbunden“). Dieselbe
  Zeile zeigt das Auswahlfenster eines Agenten. Der Zustand ist **nur** die Regel-Liste der Sitzung, keine
  eigene Datei: „dabei“ = Stufe „Immer dabei“ ohne `deny` der Sitzung, oder Stufe „Auf Anfrage“ mit `allow` der
  Sitzung (das `allow` der Sitzung schlägt das `deny` der Datei). Umschalten: `GET /api/session/<id>`, die eigene
  Regel für diesen Namen ersetzen – bei Rückkehr zur Stufe entfernen, nicht das Gegenteil setzen –, fremde Regeln
  behalten, `PATCH`; ändert sich nichts, wird nichts gesendet. Danach dasselbe für alle Sitzungen unterhalb des
  Chats (Unteragenten, bis 6 Ebenen; bestehende erben spätere Änderungen nicht). Scheitert eine, bleibt der Chat
  geschaltet und die Oberfläche meldet „Bei einem Unteragenten hat das nicht geklappt.“ „Zurücksetzen“ entfernt
  die eigenen Regeln aller Einträge.
  Im Chat lassen sich „Auf Anfrage“ und „Immer dabei“ zu- und wegschalten, auch wenn die Stufe aus dem Manifest
  kommt. Was auf „Aus“ steht, fehlt im Fenster und lässt sich im Chat nicht zuschalten (App, Terminal und
  Desktop gleich). App und Plugin `konnektoren/` rechnen Stufe und „dabei“ gleich: Beide prüfen die Tabelle
  `konnektoren/test/stufen-faelle.json` (in der App `TestLevelsAsThePluginReckons`).
- **Reihenfolge beim Setzen einer Stufe**: erst die Regeln in `opencode.json`, dann die Stufe in
  `brain-faehigkeiten.json`. Lässt sich die Datei nicht schreiben (nicht lesbar, `permissions` keine Liste),
  bleibt die Stufe, wie sie war.
- **Cache**: opencode lässt beim Umschalten den Anfang der Unterhaltung stehen und hängt ein `<system-update>`
  an. Das prüft die Probe `setup/cache_probe_test.go` über die Routen der App gegen ein echtes opencode mit
  Modell-Attrappe (eigener Dienst im Scratch-Ordner, freie Ports; läuft nur auf Wunsch):
  `cd setup && BRAIN_SETUP_NO_AGENT=1 BRAIN_SETUP_CACHE_PROBE=<leerer Scratch-Ordner> go test -run TestCacheProbe -v .`
  Stand 06.12.2026, opencode 2.4.4: 16 Prüfungen „OK“ (Ab-/Zuschalten, „Zurücksetzen“, Stufenwechsel im
  laufenden Chat, „Auf Anfrage“ zuschalten, Agent mit `skill`/`*`/`allow`, „Aus“). Nach jedem opencode-Update
  wiederholen.
- **Agentenläufe** bekommen ihre `permissions` wie bisher (`runRules`). Ein Agent mit
  `{"action": "skill", "resource": "*", "effect": "allow"}` behält damit auch Skills der Stufe „Auf Anfrage“.
- **Ereignisse eines Konnektors** (Welle 2b): die Ereignisse, auf die ein Agent starten kann – kein Verlauf.
  opencode gibt die Liste über keine Route heraus, also fragt brain-setup den Konnektor selbst, so wie opencode
  2.4.4 es tut (MCP-Erweiterung „Events“, SEP-3415): `server/discover` mit
  `_meta["io.modelcontextprotocol/protocolVersion"] = "2026-07-28"`; nennt die Antwort
  `capabilities.extensions["io.modelcontextprotocol/events"]`, folgt `events/list` (Seiten über `nextCursor`).
  - *Programm auf dem Gerät*: `command` mit `environment` (`{file:…}`, `{env:…}` aufgelöst) starten, je Zeile
    ein JSON senden und lesen, beenden. Zeitgrenze 8 Sekunden für alles; danach wird die ganze Prozessgruppe
    beendet (Windows: `taskkill /T /F`).
  - *Adresse im Netz*: `POST <url>` je Anfrage mit `MCP-Protocol-Version`, `MCP-Method` und den `headers` des
    Eintrags (Schlüssel aus seiner Datei). Antwort als JSON oder als Ereignisstrom. Bei Anmeldung im Browser
    kommt `Authorization: Bearer …` aus `GET /api/credential` des Dienstes (`value.access` zur
    `integrationID` des Konnektors) – nur, wenn `metadata.serverUrl` zur Adresse des Eintrags passt (gleiches
    Schema, gleicher Host). Weiterleitungen werden nicht verfolgt. Das Token steht in keinem Protokoll und
    geht nicht an die Oberfläche.
  - Ein Konnektor, der „Aus“ ist, wird nicht gefragt. Ohne die Erweiterung, ohne Verbindung, ohne Anmeldung
    oder bei einem Fehler ist die Liste leer; der Grund steht nur in `log.txt`
    („Ereignisse von Konnektor <name>: …“, ohne Adresse und ohne Kopfzeilen).
  - Gezeigt werden nur Ereignisse, auf die opencode einen Agenten starten kann (`delivery` enthält `push` oder
    fehlt). Je Ereignis: `name`, `title`, `description` und die Filter als Felder aus `inputSchema.properties`
    in deren Reihenfolge: `string` → Text, `integer`/`number` → Zahl, `enum` → Auswahl, `boolean` → Ja/Nein;
    `required` → Pflicht; Beschriftung = `title` des Felds, sonst sein Name. Listen und Objekte werden
    ausgelassen.
  - Zwischenspeicher im Speicher je Konnektor: 5 Minuten, eine leere Liste 1 Minute. Neu gefragt wird nach
    jeder Änderung an einem Konnektor (Eintrag, Schlüssel, Stufe, An-/Abmelden, `mcp.status.changed`).
  - Route `GET /api/connectors/events?name=<Konnektor>` →
    `{"events": [{"name", "title"?, "description"?, "fields": [{"name", "title"?, "type": "text|number|select|bool", "options"?, "numeric"?, "required"?}], "agents": [{"id", "name"}]}]}`;
    ohne `name` für alle Konnektoren, die nicht „Aus“ sind: `{"connectors": {"<name>": […]}}`. `agents` sind die
    Agenten, die auf das Ereignis starten: zugewiesene mit `run.event` (`brain-agents.json`, nur für dieses
    Gerät) und Agenten mit einer eigenen Ausführung „Wenn etwas passiert“ (`agents-local.json`).
  - *Seite des Konnektors*: Abschnitt „Ereignisse“ (nur wenn die Liste nicht leer ist), je Zeile der Titel –
    der technische Name nur ohne Titel –, die Agenten als Marken und „+ Agent“. „+ Agent“ öffnet den Editor
    für einen neuen eigenen Agenten; der Auslöser gehört zur Ausführung (14.1), also öffnet sich nach dem
    Freischalten „Ausführung anlegen“ mit „Wenn etwas passiert“, diesem Konnektor und diesem Ereignis.
  - *Ausführung, „Wenn etwas passiert“*: zwei Auswahlfelder „Konnektor“ (nur Konnektoren mit Ereignissen, nicht
    „Aus“) und „Ereignis“, darunter die Filter als Felder (leer = alle). Gespeichert wird wie bisher
    `event: {server, event, args}`, `args` nur mit den ausgefüllten Filtern (Zahl als Zahl, Ja/Nein als
    Wahrheitswert). Ein gespeichertes Ereignis, dessen Konnektor fehlt oder „Aus“ ist oder das der Konnektor
    nicht mehr nennt, bleibt erhalten: „Startet bei: …“ mit „Konnektor nicht verfügbar“, auch an der Zeile der
    Ausführung. Gibt es keinen Konnektor mit Ereignissen, bleibt der Hinweis auf den Chat.
  - *Prüfung beim Speichern* (`saveExecution`, auch `agents local exec-save`): Ein neuer oder geänderter Auslöser
    muss ein Ereignis nennen, das der Konnektor anbietet – wenn die Liste zu haben ist; sonst zählt wie bisher
    nur die Form. Ändern sich Konnektor, Ereignis oder Filter einer Ausführung, wird ihre Automation beim
    nächsten Abgleich entfernt und neu angelegt (`events-redo.json`).
  - *Regeln des Laufs*: Die Sitzung, die die Automation anlegt, und der Lauf eines Agenten mit `run.event`
    tragen `{"action": "<server>_*", "resource": "*", "effect": "allow"}`. So nutzt der Agent den Konnektor
    seines Ereignisses auch bei der Stufe „Auf Anfrage“.
  - *Konnektor „Aus“*: Es startet nichts. Der Abgleich legt keine Automation an und entfernt eine vorhandene;
    die Ausführung zeigt „Konnektor nicht verfügbar“. Ist der Konnektor wieder an, wird die Automation neu
    angelegt. Ein Auslöser, dessen Konnektor nicht in `opencode.json` steht, bleibt unberührt.
- **Anmeldung im Browser**: „Anmelden“ = `POST /api/integration/<integrationID>/connect/oauth` am Dienst, die
  gelieferte Adresse im Browser öffnen, den Versuch abfragen, bis er nicht mehr `pending` ist (höchstens 10
  Minuten, dann Abbruch); solange zeigt die Seite „wird verbunden“. Danach „Angemeldet“ und „Abmelden“ – einen
  Benutzernamen liefert opencode nicht. „Abmelden“ sucht die Zugangsdaten in `GET /api/credential` (nur `id` und
  `integrationID` werden gelesen) und löscht sie. Tokens gehen nie an die Oberfläche und in kein Protokoll.
  „Erneut verbinden“ = `…/experimental/mcp/<name>/disconnect`, dann `/connect`. Meldet der Ereignisstrom des
  Dienstes `mcp.status.changed`, lädt das Fenster die Listen neu.
- **Anzeigenamen**: Die ausgelieferten Skills heißen im Fenster „Office-Dateien“, „Dokumente gestalten“,
  „Wissen“, „Ansichten“, „Erklären“, „Agenten“, „Übersetzen“, „Infografik“, „TAMBAS“ und (seit 0.24.3)
  „Mail und Kalender“, je mit einer deutschen Zeile Beschreibung (`givenSkillNames`).
- **Mail und Kalender schreiben** (Zweig `mail-schreiben`, noch nicht veröffentlicht;
  `docs/plan-mail-schreiben.md`): wartet ein Entwurf auf den Nutzer, meldet das Plugin
  `rpc.opencode4brain.mail`; `followEvents` (`pii_review.go`) gibt ihn als Ereignis `mail` ans Fenster,
  `ui/mail.js` zeigt ihn mit echten Werten (Empfänger, Betreff, Zeit, Anhänge mit Größe, Text) und den
  Knöpfen Senden, Ändern, Verwerfen, je Anhang Entfernen. Das Fenster ruft brain-mail über
  `POST /api/mail` (`mail_ausgang.go`) mit einer eigenen Freigabe der Art `fenster` auf – nur sie sendet
  einen wartenden Entwurf, und nur den, dessen Hash das Fenster gezeigt hat. `mailReleaseValid` nimmt
  `fenster` auch für die Skripte auf dem Mac an. Die Beschreibung des Skills heißt jetzt »Eigene Mails
  und Termine lesen und schreiben«.
- **Mail und Kalender** (seit 0.24.3, Beta): Plugin `opencode-mail-kalender` (`mail-kalender/`), Skill
  `mail-kalender` mit dem Programm `brain-mail` unter `<configDir>/mail-kalender/bin/`, Vorgabe „Auf
  Anfrage“ (`faehigkeiten.skills.mail-kalender.mode: "ask"`). Nur lesen: Outlook klassisch unter Windows,
  Apple Mail und Kalender auf dem Mac. Damit macOS dafür fragen darf, trägt die `Info.plist` der App
  `NSAppleEventsUsageDescription`, `NSCalendarsFullAccessUsageDescription` und `NSCalendarsUsageDescription`
  (`place_darwin.go`); die Fragen nennen die App „Brain Setup“. **Seit 0.24.5** (mit brain-mail 1.1.2)
  laufen die Skripte von brain-mail in einer eigenen Instanz der App: brain-mail startet sie über
  LaunchServices (`open -n -g -j -W -a "Brain Setup.app" --args apple-zugriff <Anfrage> <Antwort>`,
  `apple_zugriff.go`), und sie führt `osascript` als ihr Kind aus. Grund: macOS ordnet einen Zugriff dem
  „verantwortlichen“ Prozess der Kette zu; auf mac-test (Beta 115) war das für jeden Chat der opencode-Dienst
  selbst (`opencode`, ohne `Info.plist`) – eine Kalenderanfrage lehnte macOS dann ohne Frage ab. Eine von
  LaunchServices gestartete App ist für sich selbst verantwortlich, ihr `osascript` erbt das (lokal gemessen).
  Die Anfrage nimmt nur eine Datei dieses Benutzers in einem Ordner, in den sonst niemand schreibt.
  **Seit 0.24.6** (mit brain-mail 1.1.3) nimmt die Menüleisten-App selbst die Skripte an, die ohnehin ab
  der Anmeldung läuft (`apple_dienst_darwin.go`): Unix-Socket `~/.brain-setup/zugriff/apple.sock` (Ordner
  0700, Socket 0600, zusätzlich muss der Benutzer der Gegenseite laut `LOCAL_PEERCRED` derselbe sein; kein
  TCP-Port), eine JSON-Anfrage und eine JSON-Antwort je Verbindung im Format von `apple-zugriff`, bis zu 4
  Skripte zugleich, weitere warten; schließt brain-mail die Verbindung, endet das Skript. Lokal gemessen
  (Scratch-Bundle, 12.12.2026): `osascript` als Kind der von launchd oder LaunchServices gestarteten App ist
  der App zugeordnet; je Anfrage ≈ 35 ms (so viel wie `osascript` allein) statt ≈ 110 ms mit einer Instanz je
  Skript. `apple-zugriff` bleibt als Rückfallweg. Dabei gefunden: Eine App, die die alte Version nach einem
  Update selbst startete (`exec`, bisher `restartIfReplaced`), meldet sich zwar als für sich verantwortlich,
  ihre `osascript`-Kinder sind es aber nur für sich selbst – macOS hätte nicht für Brain Setup gefragt. Seit
  0.24.6 startet die App sich daher über LaunchServices neu (`open -n -g -j -a … --args app --replace`,
  `appRestart` in `place_darwin.go`), und eine App, die noch eine ältere Version so gestartet hat (Elternprozess
  nicht launchd), startet sich beim Start einmal über LaunchServices neu.
  **Seit 0.25.0** (mit brain-mail 1.2.0) liest die Menüleisten-App für brain-mail auch selbst: Anfragen
  einer festen Art (`kind`: `mail-suchen`, `mail-ordner`, `mail-lesen`, `mail-anhang`, `mail-daten`,
  `kalender-termine`, `kalender-status`) über denselben Socket, mit derselben Freigabe; beantwortet aus dem
  Index von Mail und den `.emlx` (`maildaten/`, SQLite des Systems über cgo, nur lesend) und über EventKit im
  eigenen Prozess (`kalender_darwin.go`), mit der Testsperre (`apple_daten_darwin.go`). Exit 4 nicht gefunden,
  6 kein Festplattenvollzugriff, 7 nicht lesbar, 8 kein Kalender-Vollzugriff – brain-mail nimmt dann seine
  Skripte. Die Karte „Zugriff“ zeigt dazu „Mail-Daten lesen“ (der Index wird probeweise geöffnet) und
  öffnet mit „Einstellungen öffnen“ Datenschutz & Sicherheit → Festplattenvollzugriff
  (`skills/zugriff-einstellungen`). Seit 0.25.4 entfernt dieser Knopf ohne Zugriff zuerst den alten Eintrag
  von Brain Setup (`tccutil reset SystemPolicyAllFiles dev.opencode4brain.setup`, ohne Admin): ein Eintrag aus
  der Zeit vor dem eigenen Zertifikat (bis 0.25.2, ad hoc) nennt den Code-Hash jenes Programms – der Schalter
  steht auf »ein«, macOS sagt trotzdem nein (M2, 13.12.2026: Aus- und Einschalten half nicht, nur »–« und »+«).
  Danach Brain Setup einschalten und Brain Setup neu starten. Unter
  Skills → Mail und Kalender zeigt das Fenster auf dem Mac „Zugriff“ (Mail, Kalender) mit dem Knopf
  „Zugriff erlauben“ (`skills/zugriff`, `mail_zugriff.go` → `brain-mail zugriff [--fragen]`): macOS fragt dann,
  während man auf das Fenster schaut. **Seit 0.24.7** (mit brain-mail 1.1.4, opencode4brain 0.22.6) gibt die
  App brain-mail dafür eine Freigabe der Art `setup` mit (`mail_freigabe.go`: HMAC-SHA256 mit
  `<config>/brain-mail.key`, legt die Datei an, wenn sie fehlt; brain-mail lässt damit nur `zugriff` und
  `pruefen` zu), nur in die Umgebung dieses einen Aufrufs. Socket und `apple-zugriff` führen ein Skript nur
  mit gültiger Freigabe aus, die brain-mail mit der Sitzungs-ID in der Anfrage mitschickt (`freigabe`,
  `sitzung`; Arten `chat`, `setup`, `abnahme` nur bei Testsperre); sonst Exit 5 mit dem Satz »Mail und
  Kalender ist in diesem Chat ausgeschaltet …« – ein Skript, das das Modell selbst schreibt, bekommt so den
  Zugriff von „Brain Setup“ nicht. **0.24.8** gehört zu brain-mail 1.1.5 (Plugin 1.0.6): erst damit fragt
  „Zugriff erlauben“ wirklich nach dem Kalender (der Vergleich im Skript sah den Status von EventKit als
  Zeichenkette und schickte nie eine Anfrage; die App selbst war richtig eingerichtet). Plan, Wege,
  Testablauf: [`plan-mail-kalender.md`](plan-mail-kalender.md).
- **TAMBAS** (seit 0.24.3 aus dem Plugin `opencode-tambas`, `tambas/`; bis Plugin 0.22.2 aus
  opencode4brain): Skill `tambas` nur unter Windows, Vorgabe „Auf Anfrage“
  (`faehigkeiten.skills.tambas`). Der Konnektor TAMBAS bleibt unter `config.settings` des Manifests
  (`mcp.servers.tambas`): Ein Plugin kann in opencode 2.5.1 zwar einen MCP-Server eintragen, aber dort
  ersetzt opencode `{file:…}` nicht, und diese Seite führt nur die Server aus `opencode.json`.
  Eigene Skills zeigen Namen und Beschreibung aus ihrer `SKILL.md`. Es zählen nur Skills aus
  `<configDir>/skills`; opencodes eigene (`skill://…`) erscheinen nirgends.
- **Manifest** (optional): `"faehigkeiten": {"skills": {"<name>": {"mode": "always"}},
  "connectors": {…}, "own_connectors": false}`. `mode` ist nur eine Vorgabe: Sie gilt, bis der Benutzer
  selbst eine Stufe wählt. Ein älteres `"fixed": true` wird überlesen (kein Fehler). Ein Konnektor, der hier
  genannt ist, gilt als vorgegeben (nur die Stufe ist änderbar). Ohne `own_connectors: true` darf der
  Benutzer keine eigenen Konnektoren anlegen, ändern oder entfernen; der Knopf „Neu“ fehlt dann. Für
  Entwicklung und Tests erlaubt es `BRAIN_SETUP_OWN_CONNECTORS=1`.
- **Zentral ausgelieferter Konnektor** (nach 0.17.0, noch nicht veröffentlicht): Das Manifest trägt den
  Eintrag als einzelne Felder unter `config.settings` (`/mcp/servers/<name>/type`, `/url`, `/headers`,
  `/oauth`), damit ein „Aus“ des Benutzers (`disabled`) den nächsten Lauf übersteht. Die Regel unter
  `faehigkeiten.connectors.<name>` kann `name` und `description` tragen. Dann zeigt die App diesen Namen
  und diese eine Zeile statt des Eintragsnamens, verbirgt bei vorgegebenen Konnektoren die Adresse und
  schreibt den Namen als `connector_info.<name>.title` in `brain-faehigkeiten.json`, damit auch
  `/konnektoren` ihn zeigt. Erster Fall: [`demo-bank/`](../demo-bank/README.md) mit dem genauen Stück für
  das Manifest (seit Beta 149 nicht mehr im Manifest, `config.remove` nimmt ihn von den Geräten; TAMBAS ersetzt ihn). Zweiter Fall mit Zugangsdaten je Person: [`tambas-konnektor/`](../tambas-konnektor/README.md) –
  die Felder Benutzer und Passwort stehen unter `faehigkeiten.connectors.tambas.fields`, die Köpfe der
  Einstellungen lesen sie mit `{file:konnektor-zugang/tambas/<KEY>}`. Tests: `faehigkeiten_vorgabe_test.go`; Probe mit echtem opencode: `demo_bank_probe_test.go`.
- **Schnittstelle der App**: `GET /api/skills`, `GET /api/connectors`; `POST /api/skills/<was>` mit
  `{"cap": {…}}` für `mode`, `add`, `save`, `remove`, `open`, `edit`; `POST /api/connectors/<was>` für
  `mode`, `add`, `save`, `remove`, `key`, `reconnect`, `login`, `logout`. Wahl je Chat:
  `POST /api/skills/chat` und `POST /api/connectors/chat` mit `{"cap": {"session", "name"?, "on"?, "reset"?}}` →
  `{"items": [{"name", "title", "on", "preset", "state"?}], "changed", "warning"?}`. Ereignisse: `GET /api/connectors/events` (oben). Nach jeder Änderung sendet die App
  das Ereignis `faehigkeiten`.

## 17. Übersetzungen (seit brain-setup 0.21.0, Beta)

Die Seite „Übersetzungen“ ersetzt DeepL und DeepL Write lokal. Sie erscheint links nur, wenn das
Plugin `opencode-uebersetzungen` installiert ist: Es legt den Skill `uebersetzen` mit
`scripts/uebersetzen.py` nach `<configDir>/skills/uebersetzen/`. Gibt es das Skript, gilt das Plugin als
installiert (`uInstalled`). Den Entwurf mit Begründungen, den Vergleich mit DeepL und die Grenzen
beschreibt [`vorschlag-uebersetzungen.md`](vorschlag-uebersetzungen.md).

- **Reiter:**
  - **Text übersetzen:** zwei Spalten; „Beim Tippen“ übersetzt etwa 1 s nach der letzten Taste,
    bis 5000 Zeichen. Weitere Bedienelemente:
    - „Sprache erkennen“ zeigt „Erkannt: …“;
    - ⇄ tauscht die Sprachen;
    - Anrede (automatisch, Sie, du);
    - Stil;
    - das Ergebnis ist änderbar; „Andere Formulierung“ zeigt bis zu drei Vorschläge für ein
      markiertes Wort oder einen markierten Satz.
  - **Text verbessern:**
    - Ton: Verbessern, Nur korrigieren, Einfach, Geschäftlich, Akademisch, Locker, Freundlich,
      Diplomatisch, Selbstbewusst;
    - Anrede;
    - „Änderungen zeigen“ (Wörter rot gestrichen, grün neu).
  - **Audio:** eine Datei (bis 25 MB) oder eine Aufnahme im Fenster. Daraus wird Text mit
    Zeitangaben; mit „Anschließend übersetzen“ kommt die Übersetzung dazu. „Untertitel kopieren“
    gibt SRT. Seit Phase 1 **auf dem Gerät** (unten); eine Aufnahme zeigt den Text schon beim
    Sprechen, was sich noch ändern kann, grau.
  - **Dokumente:** Word, PowerPoint, Excel, PDF, Text, Markdown und **Bilder** (png, jpg, heic,
    tiff, bmp). Die Übersetzung liegt neben dem Original als `<Name> (<Sprache>).<ext>` im
    selben Format und überschreibt nie etwas. „Öffnen“ und „Im Ordner zeigen“ führen hin.
    Bilder und gescannte PDF-Seiten werden auf dem Gerät erkannt (Apple Vision,
    Windows.Media.Ocr, sonst Tesseract) und mit der Übersetzung an Stelle des Textes geschrieben.
    PDFs behalten Schrift, Größe und Farbe je Textteil (PyMuPDF: kommerziell lizenziert
    (Lizenzvertrag); Vorschlag Abschnitt 10.6).
  - **Glossar:** Begriff → Übersetzung, für eine Sprache oder alle; gilt für Text, Audio und
    Dokumente.
- **Aufbau wie im Entwurf** (`uebersetzungen-mockup.html`, seit 0.21.2): oben die Reiter, rechts
  daneben „Lokal | Cloud“; darunter eine Zeile kleiner Auswahlfelder (Sprachen mit ⇄, Anrede, Stil,
  Modell) und „Beim Tippen“; die beiden Felder bekommen die übrige Höhe. Bei schmalem Fenster bricht
  die Zeile um. Ansehen ohne echtes Gerät: `BRAIN_SETUP_NO_AGENT=1 BRAIN_UE_UI_SERVE=<Datei> go test
  -run TestUIServeUebersetzungen` startet das Fenster mit erfundenen Daten und schreibt Adresse und
  Token in die Datei.
- **Was nie übersetzt wird** (seit 0.21.2, `uebersetzungen_schutz.go`): Beträge, Prozente, Daten,
  Zahlen, IBAN, BIC, Kunden- und Vertragsnummern und §-Angaben bleiben Zeichen für Zeichen wie im
  Original, in jeder Zielsprache; Namen von Personen, Straßen und Firmen werden nicht übersetzt
  (Anrede + Name, bekannte Vornamen, Straße mit Nummer, Wörter vor GmbH/AG, Formularfelder wie
  „Name:“); ein Glossarbegriff (auch gebeugt) wird immer zu seiner Übersetzung. Vor dem Modell wird
  jede solche Stelle ein Platzhalter `[[Z1]]`, `[[D1]]` (ein Datum: „ab dem [[D1]]“ wird „from“, nicht
  „to“), `[[N1]]`, `[[G1]]`, danach kommt das Original zurück. Seit 0.21.4 ist auch der Name einer Bank
  oder Sparkasse ein Name („Musterbank Nord“, nicht „Hausbank“ oder „Datenbank“), der Punkt nach
  „p.a.“ am Satzende wird nicht verdoppelt, und ein Rest wie „[]“ gilt als zerbrochener Platzhalter.
  Feste Bankbegriffe stehen in einer eingebauten Liste (Deutsch → Englisch, etwa „Ausfallquote“ →
  „default rate“, „geduldete Überziehung“ → „tolerated overdraft“, „Kreditrahmen“ → „credit limit“);
  ein Begriff des eigenen Glossars geht vor. Begriffe mit mehr als einer Bedeutung („Stichtag“,
  „Rahmen“, „Leistung“) bekommt das Sprachmodell als Hinweis. Weiche Trennstriche (U+00AD) aus PDF
  und Texterkennung werden am Zeilenende ein Trennstrich, im Wort entfernt.
  Seit 0.21.5 haben Beträge und Prozente eigene Platzhalter (`[[B1]]`, `[[P1]]`), damit das Modell
  „auf [[P1]]“ als „to“ übersetzt; „1. April“ (Tag und Monatsname) gilt als Datum.
- **Prüfung jeder Antwort** (seit 0.21.5): Laufmarken in anderer Schreibweise (`[1]…[/1]`, `【1】`)
  werden zurückgeführt und erreichen nie das Dokument; ein „[...]“, das das Original nicht hat, die
  falsche Anrede (du/Sie) und ein neuer Tippfehler mit doppelter Silbe („Nochmalmals“) führen zu
  einem zweiten Versuch mit einem festen Hinweis. Bleibt „Text verbessern“ fehlerhaft, kommt der
  Originaltext zurück. Ein Stück, das unübersetzt bliebe, versucht die App noch zweimal mit dem
  Sprachmodell der Wahl; gelingt es nicht, nennt der Auftrag die Stelle („Diese Stelle ist noch in
  der Originalsprache: …“). Kurze Excel-Zellen bekommen Tabellenblatt, Titel und Spalte als
  Zusammenhang (in der Nachricht, nie im festen Systemtext); Namen der Tabellenblätter werden
  übersetzt und in Formeln mitgeführt.
- **Texterkennung** (seit 0.21.5): Zeilen werden nach ihrer Mitte zu Reihen gruppiert, Feld und Wert
  („Ort, Datum: Hamburg, 15.02.2027“) bleiben ein Stück, ein Satz über zwei Zeilen bleibt ganz. Unter
  Windows nimmt die App die Texterkennung von Windows nur, wenn deren Sprache installiert ist, sonst
  die des Routers (`apple-vision-ocr`), dann Tesseract.
- **Erst wörtlich, dann Platzhalter** (seit 0.21.6): Ein Text geht zuerst so an das Modell, wie er
  ist – Glossarbegriffe schon in ihrer festen Übersetzung, Werte und Namen unverändert –, damit das
  Modell die Grammatik drumherum sieht („Ihren Kontokorrentkredit“, „bis zum 31.03.2027“ → „by“).
  Die Antwort gilt nur, wenn jeder Wert, jeder Name und jede Begriffsübersetzung unverändert darin
  steht; sonst folgt der Weg über Platzhalter. Bleibt die Anrede falsch („Sie“ statt „du“), schreibt
  das Sprachmodell die deutsche Antwort in die verlangte Anrede um, beim zweiten Mal mit dem Hinweis,
  was falsch blieb. Die verlangte deutsche Anrede steht außerdem als letzter Satz der Anweisung
  („Zuletzt: jede Anrede in der Du-Form …“). Einen Eintrag löschen versucht eine Datei, die Windows
  noch kurz festhält, bis zu fünfmal im Sekundenabstand. Kommt ein Stück unverändert
  zurück (eine Excel-Zelle „Preis je Jahr“), versucht es das Sprachmodell; ist die Antwort auf ein
  kurzes Stück viel länger als das Stück (das Modell übersetzte den Zusammenhang statt der Zelle),
  wird ohne Zusammenhang neu gefragt. Ein einzelnes „]“ oder „)“, das das Original nicht hat, gilt
  als Rest eines Platzhalters. Neu in der Liste der Bankbegriffe: „Dispositionskredit“ → „arranged
  overdraft“, „Girokonto“ → „current account“, „Dauerauftrag“ → „standing order“. Die Modellwahl
  auf der Seite folgt einer Änderung in den Einstellungen sofort.
- **Halb übersetzt erkannt** (seit 0.21.7): Im ersten Versuch bleiben Glossarbegriffe Platzhalter;
  nur Werte und Namen stehen wörtlich da – ein Text halb Deutsch, halb Englisch („Kontoführung
  current account“) ließen die Modelle halb deutsch. Apple Translation bekommt zuerst den Text, wie er
  ist. Wörter des Originals ab fünf Buchstaben, die in der Übersetzung stehen geblieben sind (ohne
  Namen, Werte, Abkürzungen in Großbuchstaben und Wörter, die in beiden Sprachen gleich sind), zählen
  als nicht übersetzt: eines mit Umlaut oder ß oder ab acht Buchstaben, sonst zwei. Dann folgt der
  nächste Versuch; bleibt es so, nimmt die App die Antwort und schreibt in den Hinweis des
  Dokuments „n Stellen sind noch teilweise in der Originalsprache“. Deutsche Anrede und Grußformeln
  („Sie“, „Sehr geehrte“, „Mit freundlichen Grüßen“) in einer anderen Zielsprache führen zu einem
  zweiten Versuch; „Formell“ in eine andere Sprache nennt deren Formen und fügt keine Anrede und
  keinen Gruß hinzu. Jede verworfene Antwort steht mit ihrem Grund (ohne ihren Text) in der
  Diagnose des Auftrags (`pruefung`). Nach dem Dateidialog behält kein Knopf den Fokus, so dass ein
  Tastendruck nicht „Aufnehmen“ auslöst (die Mikrofon-Abfrage der Abnahme beta 75 kam so).
  Fehlt ein Platzhalter oder ist er verändert, versucht es die App einmal anders (Apple Translation →
  Sprachmodell); klappt auch das nicht: „Die Übersetzung hat Zahlen, Namen oder feste Begriffe nicht
  unverändert übernommen.“ Ein Stück nur aus Zahlen und Namen geht an kein Modell. „Formell“ macht
  aus „Hallo Herr …“ „Sehr geehrter Herr …“.
- **Weniger Fehlalarme** (seit 0.21.8): Als „noch in der Originalsprache“ zählt nur ein Wort, das
  deutsch aussieht (Umlaut oder ß, „sch“, „konto“, Endungen wie „-ung“, „-lich“, „-en“); englische
  Wörter in deutschen Texten („Limit“, „girocard“, „Compliance“), Beträge und eine Zeile mit Ziffern,
  die unverändert geblieben ist (Anschrift, Ort und Datum), zählen nicht. Schreibt ein Modell einen
  Wert nur anders („11.25 %“ statt „11,25 %“, „31/03/2027“ statt „31.03.2027“), setzt die App ihn
  wieder wie im Original ein, statt die Antwort zu verwerfen (Abnahme beta 77: kurze Texte
  scheiterten). Bekannt und offen: Auf dem Mac fragt das Umwandeln einer Audiodatei nach dem
  Mikrofon; Apples Sprachmodell lässt die Excel-Zelle „Kontoführung Girokonto“ deutsch, erfindet bei
  „Formell“ ins Englische eine Anrede („Dear Mr. [Last Name]“) und vertauscht manchmal Präpositionen
  vor Datum und Satz – für Dokumente mit Fachbegriffen ist Canto 4 die bessere Wahl.
- **Canto 4 springt für Apple ein** (seit 0.21.9, Plugin 1.0.8): Hält bei Apple keine Antwort Zahlen,
  Namen und Fachbegriffe (Apples Modelle verändern die Platzhalter bei jedem Versuch), übersetzt
  Canto 4 den Text; der Hinweis sagt „Apple konnte den Text nicht sicher übersetzen; übersetzt hat
  Canto 4.“ Im Dokument geht ein Stück, das bei Apple unverändert oder halb deutsch bleibt („Preis je
  Jahr“, „Kontoführung Girokonto“), an Canto 4 („Eine Stelle hat Canto 4 übersetzt …“). Der Hinweis
  „noch in der Originalsprache“ nennt nur Stücke mit deutschen Wörtern – keine Beträge („EUR 5,0
  Mio.“), englischen Wörter („Limit“) und keine Zeilen von Anschrift, Ort und Datum (Abnahme beta 78).
  Seit 0.22.4 auch ein Stück, an dem Apple ganz scheitert (jeder Versuch abgelehnt oder verworfen,
  Abnahme beta 80: „Kontoführung Girokonto“): statt unverändert zu bleiben, übersetzt es Canto 4,
  der Hinweis zählt es mit. Nur in der lokalen Kette Apple → Canto 4, nie still in eine Cloud.
- **Reste von Platzhaltern** (seit 0.22.4): eine leere Klammer, auch mit Leerzeichen oder Schrägstrich
  („[ ]3,85 %“, „⟦⟧“, „[/]“), die das Original nicht hat, gilt in jeder Antwort als zerbrochener
  Platzhalter; im Dokument wird ein Stück mit einem solchen Rest wie ein gescheitertes noch einmal
  versucht, zuletzt mit Canto 4 (Abnahme beta 80, Fall 22: „[]3,85 %“). Seit 0.22.5 auch so geprüft,
  wie es ins Dokument kommt, also ohne die Formatierungsmarken ⟦n⟧: eine Klammer, die das Modell um
  eine Marke geschrieben hat („[⟦2⟧]3,85 % p.a.[⟦/2⟧ ]“), wäre ohne die Marke „[]3,85 % p.a.[ ]“
  (Abnahme beta 89, Windows, Fall 22). Ist das der einzige Fehler, bleibt die Übersetzung, nur ohne
  die Formatierung dieses Absatzes und ohne die leeren Klammern; sonst wird das Stück neu versucht.
  Nichts mit einem solchen Rest kommt ins Dokument. Seit 0.22.7 gelten auch Marken mit falscher
  Klammer als Marken („⟦3⟩…⟦/3⟩“, „⟨3⟩“; Abnahme beta 90, Windows, Fall 28: Canto 4), und ein
  einzelnes Markenzeichen ⟦ ⟧ ⟨ ⟩, das das Original nicht hat, ist ein Rest wie eine leere Klammer;
  beim Zurückschreiben fallen solche Zeichen und das doppelte Leerzeichen, das eine entfernte Marke
  hinterlässt, weg.
- **Abgelehnte Stücke:** Apples Sprachmodell lehnt manche Stücke ab (seine Schutzregeln, z. B. eine
  Absenderzeile mit Anschrift und BIC; der Router meldet 400 mit „guardrails“). Solche Stücke
  übersetzt Apple Translation.
- **Verlauf** je Reiter: einklappbar, „Löschen“ je Eintrag; 100 bleiben.
- **Laufende Aufträge** (seit 0.21.3): oben auf der Seite die Leiste „Läuft“ – je Auftrag Bereich
  (Text, Verbessern, Dokument, Audio, Bild), kurzer Titel, Sprachen, Lokal/Cloud, Fortschritt
  („12 von 30“ bei Dokumenten, nach Stücken), Zeit seit dem Start und „Abbrechen“; ein Klick öffnet
  den Auftrag in seinem Reiter. Solange eine Maustaste gedrückt ist, wird die Seite nicht neu
  gezeichnet (seit 0.22.9; vorher konnte ein Fortschritt „Abbrechen“ zwischen Drücken und Loslassen
  ersetzen, der Klick ging verloren). Auch Aufträge aus dem Skill oder der API stehen dort. Ein Reiter mit
  laufendem Auftrag trägt einen Punkt; das Drehsymbol im Menü nennt beim Darüberfahren die Aufträge
  („2 Übersetzungen laufen: …“). Jeder Auftrag schreibt Beginn, Schritte und Ende (nie den Text) in
  `~/.brain-setup/log.txt` („Übersetzungen <Auftrag> [<Korrelations-ID>]: …“).
- **Diagnose eines Auftrags** (seit 0.21.3, `uebersetzungen_diagnose.go`): der Auftrag hält in
  `diag` jeden Aufruf von Router, PII-Dienst und Skript (Art, Pfad, Status, Dauer; bei einem Fehler
  dessen Text, beim PII-Dienst nur sein Code; bei einem Skript der Rückgabewert und das Ende von
  stderr), nie einen Schlüssel oder den gesendeten Text. Ein Aufruf, der noch läuft, steht seit
  0.21.4 schon mit seinem Beginn darin (`running`, `ms` bis jetzt). Kommt der Start mit `X-Request-Id` (die
  Abnahme schickt `abn-<Fall>-<Schritt>`), behält der Auftrag sie (`trace`), schreibt sie in seine
  Zeilen und schickt sie als `X-Request-Id` an Router und PII-Dienst; die Skripte bekommen sie als
  `UEBERSETZEN_REQUEST_ID` für die Texterkennung des Routers.
- **„Im Chat weiterarbeiten“** öffnet einen normalen Chat mit Ausgangstext und Ergebnis.
- **Lokal oder Cloud je Auftrag:** „Lokal“ ist die Vorgabe. „Cloud“ erscheint nur, wenn der
  PII-Schutz eingerichtet ist; es fragt vorher nach, gilt für einen Auftrag und nie beim
  Tippen. Der Text geht dann durch denselben PII-Dienst und Prüfdialog wie ein Chat
  (`uebersetzungen_cloud.go`; [`pii-schutz.md`](pii-schutz.md) 8.1). Die Antwort muss genau die
  Platzhalter tragen, die hinausgingen, sonst wird sie verworfen.
- **Einstellungen:** „Bevorzugte Zielsprache“, „Modell“ (die lokalen Einträge der Liste unten),
  „Cloud-Modell“ (nur mit PII-Schutz) und seit 0.22.0 „Neue Funde bei »Cloud«“: Ich entscheide
  oder Automatisch schützen (`pii_auto`). Eine geänderte Einstellung zeigt das Fenster sofort, auch
  wenn sie über die API kam. Die Wahl „Audio in Text … Auf dem Server der Firma“ gibt es seit 0.21.4
  nicht mehr (eine alte Einstellung `audio_engine: m4` gilt als „auf dem Gerät“).
- **„Beim Tippen“:** übersetzt nach einer kurzen Pause von selbst (ein Live-Auftrag, nicht im
  Verlauf). Ein Klick auf „Übersetzen“ geht trotzdem: er startet einen normalen Auftrag, der in den
  Verlauf kommt, auch während der Live-Auftrag noch läuft.
- **Welche Modelle angeboten werden, gibt das Plugin vor** (seit 0.21.3,
  `uebersetzungen/skills/uebersetzen/modelle.json`, im signierten Plugin-Zip; ohne die Datei dieselbe
  Liste aus `uebersetzungen_modelle.go`), nie alles, was der Router für den Schlüssel hat:
  - Lokal: „Apple (auf dem M4)“ (Vorgabe) – je Auftrag Apple Translation (`apple-translate`) für eine
    schlichte Übersetzung, Apples Sprachmodell (`apple-fm-system`) für Stil, Sie/du, Verbessern und
    andere Formulierungen, `apple-vision-ocr` für die Texterkennung –, dazu „Canto 4“
    (`canto-4` aus `opencode.json`, für alles).
  - Cloud: nur „Rhapsody 4.1“ (`rhapsody-4.1`).
  - Ein Eintrag, dessen Modell beim Router fehlt oder auf der falschen Seite steht (`is_local`),
    wird nicht angeboten; das Protokoll sagt es einmal. Eine Einstellung außerhalb der Liste (etwa
    von früher) gilt als die Vorgabe. Eine andere Liste kommt mit einem Plugin-Release.
- **Sprache zu Text auf dem Gerät** (`uebersetzungen_lokal.go`):
  - Mac: `brain-erkennen` (Apples SpeechTranscriber), wo Apple die Sprache hat; sonst und unter
    Windows `ue_sprache.py` mit faster-whisper (Whisper small int8) aus `python-env/uebersetzungen/`
    (seit 0.21.4 auch auf dem Mac: `uebersetzungen-libs` 1.0.1 bringt faster-whisper für macOS mit,
    das Modell `whisper-small-int8` liegt auf jedem Mac vorab). Bei Deutsch bekommt Whisper die Begriffe
    des Glossars und einer kurzen Bankliste mit (`--begriffe`, als `hotwords` und `initial_prompt`):
    „Kontokorrentkredit“ statt „Kontokochentkredit“.
  - **Programm und Modell liegen vorab auf dem Gerät:** Das Plugin holt sie im Hintergrund mit der
    normalen Einrichtung und jedem Update, mit Prüfsumme (`uebersetzungen/umgebung.js`,
    `packages.json`). Nichts wird beim ersten Gebrauch geladen; „Modell entfernen“ gibt es nicht.
  - **Nichts bleibt im Speicher:** je Auftrag ein kurzlebiger Prozess, der das Modell lädt und
    danach endet; „Abbrechen“ beendet ihn sofort. Threads: physische Kerne − 1.
  - Eine Aufnahme startet den Prozess sofort; der Ton geht in Stücken von 0,5 s (16 kHz PCM) und
    wartet, bis das Modell geladen ist. Gemessen bis zum ersten Text: Mac 1,3 s, Whisper small
    3,1 s (M2 Max, 4 Threads); i5 geschätzt 4–5 s.
  - **Sprache geht nie an den Router** (Entscheidung vom 08.12.2026; der M4 hat kein Sprachmodell
    für Dateien, nur ein Echtzeitmodell). Ein Mac ohne Apples Sprachmodelle (eine virtuelle
    Maschine: `brain-erkennen sprachen` nennt keine Sprache; einmal je Programmdatei gefragt) und
    eine Sprache, die Apple nicht anbietet (`uEngine.speaks`), nehmen Whisper auf dem Gerät wie
    Windows (`uSpeechFor`). Fehlt auch das (Umgebung noch nicht geholt): „Die Spracherkennung ist
    auf diesem Gerät noch nicht eingerichtet. Bitte später noch einmal.“ – was fehlt, steht im
    Protokoll. Eine Datei umzuwandeln braucht kein Mikrofon; nur „Aufnehmen“ fragt danach.
- **Texterkennung** (Bilder und gescannte PDF-Seiten, `ue_ocr.py`): Mac Apple Vision über
  `brain-erkennen`; schlägt sie fehl oder findet nichts (ein Mac ohne Apples Textmodelle), das
  lokale Modell `apple-vision-ocr` des Routers (auf dem M4, ohne Deckung wie alles Lokale), dann
  Tesseract. Windows: `Windows.Media.Ocr`, dann Tesseract. Adresse und Schlüssel des Routers gibt
  die App dem Skript als Umgebung mit; im Chat liest das Skript sie wie opencode (Anbieter
  `llmrouter` in `opencode.json`, `{file:…}`). Der Router liefert Absätze ohne Lage: die Seite wird
  dann weiß abgedeckt und die Übersetzung von oben neu gesetzt (`flow_page`). Ein Formular behält
  Bezeichnung und Wert einer Zeile zusammen („Geburtsdatum: 14.02.1968“): Zeilen auf gleicher Höhe
  werden eins, beim Router auch „Bezeichnung:“ und der folgende Absatz; doppelt gelieferte Zeilen
  (Text und Tabelle) bleiben einmal.
- **Namen aus `opencode.json`** (seit 0.21.2): `canto-4`, `rhapsody-4.1` usw. sind Namen im Anbieter
  `llmrouter` (`models`), keine Modelle des Routers. Die App bietet sie unter ihrem Namen an
  („Canto 4“), schickt die Aufträge an das Modell dahinter und nimmt dessen `is_local`.
  Seit 0.37.7 nennt das Manifest jedes Modell nur über den Anzeigenamen des Routers („Canto“,
  `display_name`, ohne Versionsnummer). Die App findet darüber den Router-Eintrag für lokal oder
  Cloud (`is_local` seines Anbieters) und schickt die Aufträge mit dem Anzeigenamen; welcher
  Eintrag läuft, entscheidet der Router nach den Freigaben des API-Keys (Router 0.1.332: exakt
  Anzeigename oder Modell-ID, keine Familie, kein Rückfall).
- **Modelle:** nur solche, die der Router als lokal kennzeichnet (`is_local` in `/v1/models`),
  sonst eine Meldung (PII: [`pii-schutz.md`](pii-schutz.md) 8.1). Die Wahl:
  - **Ohne Stil, Anrede und Glossarbegriff:** Apple Translation (`apple-translate`; Fähigkeit
    `translate`). Es übersetzt über `chat/completions` mit der Systemzeile
    `to=<code> [from=<code>]`, zeilenweise in Stapeln unter 8000 Zeichen. Die Zeilenzahl wird
    geprüft.
  - **Mit Stil, Anrede oder Glossarbegriff und zum Verbessern:** das lokale Sprachmodell
    (`apple-fm-system`), in Stücken von 2500 Zeichen. Dasselbe Modell erkennt die Sprache und
    schlägt andere Formulierungen vor. In den Einstellungen lässt sich ein anderes lokales Modell
    wählen, etwa `canto-4`; ein Modell mit langem Kontext (`max_context` ab 16384) bekommt Stücke
    von 12000 Zeichen. Lokal oder Cloud entscheidet allein `is_local` des Routers, nie der Name.
  - **Ohne Denkphase** (seit 0.21.4): ein lokales Sprachmodell außer Apples (`canto-4` auf kapitsa)
    bekommt `chat_template_kwargs: {enable_thinking: false}` und `max_tokens` (⅔ der Zeichen + 512,
    höchstens 16384). Vorher dachte `canto-4` vor jeder Übersetzung 300 bis 3000 Tokens lang
    (15 bis 135 s je Stück).
  - Fehlercodes des Routers werden zu deutschen Sätzen ohne Statuscode. Ein technischer Fehler
    (nicht erreichbar, 429, 502/503/504/529, „startet gerade“) heißt „Das Modell ist gerade nicht
    erreichbar. Bitte in einer Minute noch einmal.“; jeder andere Fehler (auch 500) „Das Modell
    konnte diesen Text nicht übersetzen.“ Kann Apple Translation ein Stück nicht (fehlendes
    Sprachpaket, andere Sprache erkannt), übersetzt es das Sprachmodell.
- **Dokumente:** Die App ruft das Skript des Skills mit der Python von
  `python-env/uebersetzungen/venv` auf, sonst mit der gemeinsamen (`uPython`). Die Schritte:
  1. `extract` legt die Stücke in `uebersetzungen/arbeit/<id>/teil-N.json` ab.
  2. Die Sprache des Dokuments wird einmal erkannt (aus den ersten 1500 Zeichen) und für jedes
     Stück vorgegeben (`from=`): Apple Translation erkannte sonst je Stück selbst und hielt einen
     deutschen Absatz für Tschechisch (`unsupportedSourceLanguage`, das ganze Dokument scheiterte).
  3. Bis zu drei Stücke gehen gleichzeitig hinaus (`uParallel`, kapitsa bedient drei zugleich; Cloud
     ebenso, nach einer Maskierung für alle Stücke). Das Sprachmodell bekommt die Marken ⟦n⟧, die
     Formatierung tragen. Kann kein Modell ein Stück übersetzen, bleibt es wie im Original, und der
     Auftrag sagt: „N von M Stellen sind unverändert geblieben …“. Nur ein technischer Fehler
     (Router nicht erreichbar, überlastet) bricht das Dokument ab.
  4. Die Ergebnisse gehen nach `uebersetzt-N.json`.
  5. `apply` schreibt die Datei.
- **Ablage** unter `~/.brain-setup/uebersetzungen/`:
  - `einstellungen.json` (mit Glossar);
  - `verlauf/<id>.json` je Auftrag (`id` = `JJJJMMTT-hhmmss-xxxxxx`);
  - `arbeit/<id>/` (wird mit dem Eintrag gelöscht);
  - `aufnahmen/` (Live-Aufnahmen als WAV, 16 kHz mono).
  - Ein Live-Auftrag, den der nächste ersetzt hat, wird nicht wieder gespeichert.
- **Schnittstelle** (ohne Admin-Schlüssel, wie ein Chat):
  - `GET /api/uebersetzungen[?refresh=1]` →
    `{installed, settings, languages, jobs, models, cloud_models, here, models_error?}`
    (`cloud_models` leer ohne PII-Schutz, `here`: Erkennung auf dem Gerät da);
  - `POST /api/uebersetzungen/start` mit `{"ue": {kind, text|file, from, to, style, formality,
    translate, live, replace, where}}` (`where`: `lokal` oder `cloud`) → der Auftrag. Er läuft im
    Hintergrund; jede Stufe sendet das Ereignis `uebersetzungen`, eine PII-Prüfung das Ereignis
    `pii` mit der Sitzung `uebersetzung-<id>`.
  - `POST /api/uebersetzungen/live/start` (`{from, to, translate, where}`) startet Aufnahme und
    Prozess; `POST /api/uebersetzungen/live/chunk?id=…` mit PCM als Rohdaten (bis 1 MB);
    `POST /api/uebersetzungen/live/stop`; `POST /api/uebersetzungen/cancel` (`{id}`).
    Ein Auftrag hat dazu `recording`, `pending` (Text, der sich noch ändern kann), `progress`
    und den Zustand `cancelled`.
  - `POST /api/uebersetzungen/delete|settings|chat|open|alternativen`;
  - `POST /api/uebersetzungen/aufnahme` mit dem Ton als Rohdaten → `{file}`;
  - `POST /api/uebersetzungen/zeigen` öffnet das Fenster mit der Seite; `GET /api/pii/taken?id=…`
    sagt, ob das Fenster eine Prüfung übernommen hat (es übernimmt sie nur, um den Dialog zu zeigen).
- **Abnahme** (`abnahme/uebersetzungen/`, Abschnitt 17.1).
- **Tests:**
  - `uebersetzungen_test.go` und `uebersetzungen_extra_test.go`: nachgebauter Router mit lokalen
    Modellen und einem Cloud-Modell. Geprüft wird, dass nie das Cloud-Modell gerufen wird, außerdem
    Sprachpaket-Meldung, Audio, Dokument, Glossar, Anrede, Erkennung und Live-Ersetzen.
  - `uebersetzungen_phase1_test.go`: nachgebauter PII-Dienst – Platzhalter bleiben und werden
    zurückgesetzt, ein verlorener Platzhalter ist ein Fehler, ein Dokument in einer Prüfung,
    Cloud nur mit Schutz, „Streng vertraulich“ bleibt, Lokal fragt den Dienst nie; ein
    nachgebautes Erkennungsprogramm – nach Auftrag, Abbrechen und Live-Aufnahme bleibt kein
    Prozess, die WAV hat die richtige Länge.
  - `uebersetzungen_ui_test.go`: Seite ohne Interna, Anfragen, Änderungsansicht, SRT, Glossar,
    Lokal/Cloud je Auftrag, Live-Text, Fortschritt und Abbrechen.
  - `uebersetzungen_fallback_test.go`: Sprache ohne Apple-Modelle über den Router, Live nur
    aufgenommen, Stückgröße nach Kontext, Übernahme der Prüfung durch das Fenster.
  - `uebersetzungen_qa_test.go`: die Bank-QA gegen nachgebauten Router und PII-Dienst (nur mit
    `BRAIN_UE_QA_PYTHON`, einer Python mit PyMuPDF).
  - Im Plugin: `npm run check` (`node --test` mit `umgebung.test.mjs` und
    `python -m unittest`, mit PyMuPDF, fontTools und den Office-Bibliotheken auch die Format-,
    Schrift- und Scan-Tests).

### 17.1 Abnahme auf den Testmaschinen

Die Fälle des Bereichs `uebersetzungen` der Abnahme ([`abnahme/README.md`](../abnahme/README.md))
prüfen „Übersetzungen“ wie im Bankalltag über die laufende App des Geräts (dieselbe Schnittstelle
wie das Fenster; Port und Token aus `~/.brain-setup/app.json`, das Token wird nie ausgegeben). Die
Fälle stehen in `abnahme/uebersetzungen/faelle.json` (zuerst die Voraussetzungen `vor-modelle`,
`vor-pii`, `vor-fenster`), ihr Code in `faelle.py`; alles ist erfunden (`daten/bank.json`, die
Dokumente in `daten/`, gebaut mit `make_daten.py`). Jeder Fall ist ein eigener InfraScout-Auftrag
und legt `report.txt` (Schritte mit Zeit, Auftrag, Fortschritt, Rückfragen als Art und `E…u (16)`
mit der Antwort, das maskiert Gesendete, das Ergebnis, die Prüfungen mit erwartet/ist, die Zeilen
der App zum Auftrag aus `log.txt`), `result.json`, `screenshot.png` und die Ergebnisdatei in
`<aus>/uebersetzungen/<id>/`; die letzte Zeile ist `ERGEBNIS: ok|FEHLER – <Grund>`.

- **Teile:** Text de→en und en→de mit und ohne Glossar, Sie/du, Stil; Verbessern (formell,
  Rechtschreibung); Word, Excel, PowerPoint, Text-PDF, Scan-PDF und Bild; eine deutsche
  Sprachnachricht; der Weg in die Cloud mit Rhapsody 4.1 (`cloud-…`); der Dialog im Fenster
  (`cloud-fenster-pii-pruefung`).
- **Modelle:** jeder lokale Fall einmal mit „Apple (auf dem M4)“ (`…-apple`) und einmal mit
  „Canto 4“ (`…-canto4`); `vor-modelle` liest dafür nur die Modellnamen aus `opencode.json`.
- **Prüfungen:** Ergebnis nicht leer und in der Zielsprache, Glossarbegriffe, Beträge, Daten, IBAN,
  BIC und Kennungen Zeichen für Zeichen wie im Original, Namen von Personen, Straßen und der Bank
  nicht übersetzt, „formell“ mit „Sehr geehrte…“, keine ⟦n⟧ und keine Platzhalter übrig; Dokumente: Absätze,
  Tabellen, Folien, Notizen, Blätter, Formeln, verbundene Zellen, Zahlenformate, Fett, Kopf- und
  Fußzeile, Fußnote, mehr als eine Schrift im PDF, Name „<Name> (<Sprache>)“ neben dem Original.
  Das ganze Ergebnis steht im Bericht, zum Lesen.
- **Cloud:** erwartet die Rückfrage für die erfundenen Werte und zeigt nur Art und
  `E…u (16)`; antwortet wie ein Klick im Dialog („alles schützen“; einmal der Bankname als „kein
  PII“); „Streng vertraulich“ muss abgelehnt werden; ein verlorener Platzhalter muss den Auftrag
  scheitern lassen. Was das Gerät verließ, steht nur während des Laufs in
  `~/.brain-setup/uebersetzungen/qa/<id>.jsonl` (die Datei `qa-protokoll` schaltet es ein; nur der
  maskierte Text und die Antwort, nie die echten Werte). Danach setzt der Fall seine
  Entscheidungen zu den erfundenen Werten zurück und stellt die Einstellungen wieder her.
- **Fenster** (`vor-fenster`, `cloud-fenster-pii-pruefung`; mit `--ohne fenster` übersprungen): die Seite wird geöffnet, ein Cloud-Auftrag gestartet und
  geprüft, dass das Fenster die Prüfung übernimmt (`pii/taken`); ein Bildschirmfoto wird auf den
  Titel „PII-Prüfung“ gelesen.
- **Aufruf** (aus dem Ordner `abnahme`):
  - macOS: `~/.config/opencode/python-env/uebersetzungen/venv/bin/python abnahme.py --fall
    uebersetzungen/<id> --aus <Ordner>`
  - Windows: `& "$env:APPDATA\opencode\python-env\uebersetzungen\venv\Scripts\python.exe"
    abnahme.py --fall uebersetzungen/<id> --aus <Ordner>`
  - `--liste uebersetzungen` nennt die Fälle (lokal je mit „Apple (auf dem M4)“ und „Canto 4
    (Lokal)“, Cloud mit „Rhapsody 4.1“); `vor-modelle` prüft, dass nur die Modelle der Liste des
    Plugins angeboten werden. `--alle uebersetzungen` nur in der Entwicklung.
  - Selbsttest gegen nachgebauten Router und PII-Dienst: `TestQABank` (`BRAIN_UE_QA_PYTHON`)
    läuft alle Fälle und einen einzeln.
- **GUI-Fälle** (`gui-…`, seit 0.21.3): sie bedienen das Fenster wie ein Mensch – Menü
  „Übersetzungen“, Reiter, Modellwahl, Text tippen, „Datei wählen …“ im Dateidialog des Systems,
  „Übersetzen“, warten, bis „Läuft“ weg ist, PII-Prüfung mit „In allen Chats“ (alles maskiert) oder einem
  Wert als „Fehlalarm“, „Abbrechen“. Der Treiber `abnahme-gui` (Go, statisch, darwin/arm64, Quelle
  `abnahme/gui/`) läuft auf dem iMac-Host und steuert die VM über `osmates`: Elemente nach ihrem
  sichtbaren Text (zuerst die Bedienelemente der VM, sonst der Text auf dem Bildschirm, nie feste
  Koordinaten, jeder Klick mit dem Frame des Bildschirmfotos), jede Suche wiederholt bis zum
  Zeitlimit, nach jedem Schritt ein Bildschirmfoto, bei FEHLER Bildschirmtext, Foto und welcher
  Schritt welches Element nicht fand. Davor und danach ruft er im Gast `abnahme.py --vorbereite`
  (Einstellungen, PII-Entscheidungen, die Datei nach `/Users/Shared/abn` bzw.
  `C:\Users\Public\abn`) und `--pruefe` (der Auftrag, den das Fenster gestartet hat, geprüft wie
  die übrigen Fälle, Aufräumen, `diagnose/`). Fälle: Text mit Apple und mit Canto 4, Verbessern
  geschäftlich mit Sie, Word (mit „Öffnen“), Scan-PDF, Excel, PowerPoint, Sprachnachricht mit
  Übersetzung, Cloud mit PII-Prüfung (alles schützen; Bankname als Fehlalarm), nur Apple, Canto 4
  und Rhapsody 4.1 zur Wahl, die Leiste „Läuft“, Abbrechen. Selbsttest gegen ein nachgebautes
  `osmates`: `cd abnahme && go test ./...`.

**Denkstufen (ab Beta 287).** Im Manifest stehen je Modell eigene `variants` (`reasoningEffort`), wo »aus« beim Anbieter möglich ist: Rhapsody,
Lyric, Canto. Eine eigene Liste ersetzt die eingebaute von opencode (low/medium/high), deshalb sind alle vier genannt. Epos, Saga,
Ballad und Elegy haben kein »aus«: Anbieter lehnen es ab oder denken trotzdem (gemessen 23.12.2026 an beiden Zugängen).

**Skills messen statt vermuten (23.12.2026).** Dieselbe Aufgabe im echten opencode mit altem und neuem Skill: Zustandsdiagramm mit 9 Zuständen und
14 Übergängen bei Lyric 236 s und 12 Schritte → 9 s; Formular als Ansicht bei Rhapsody 73 s und 19 Schritte → 12 s und 2 Schritte.
Gründe: unlösbare Regeln (»Pfeile kreuzen sich nie«), Rechnen von Koordinaten durch das Modell, offene Fragen in der Anleitung
(das Modell las den Quellcode), doppeltes Schreiben. Regeln daraus: Rechnen gehört ins Programm; ein vollständiges Beispiel je
häufiger Aufgabe; Verhalten in Grenzfällen nennen; sagen, wann Schluss ist.

**Dateivorschau im Chat (ab Beta 289, `setup/chat_vorschau.go`, `ui/vorschau.js`).** Unter einer fertigen Antwort steht für jede Datei, die sie nennt und
die dieser Chat selbst angelegt hat (Liste des Plugins, `~/.brain-setup/chats/<id>.json`), eine Karte: Bilder, PDF (Seite 1), Excel und
CSV (erste Zeilen), Word, PowerPoint, Markdown und Text, Ton und Video. Zitierte Quellen bekommen keine. Dieselbe Grafik als SVG
und PNG ist eine Karte, sichtbar sind vier, der Rest auf Klick. Ein Klick zeigt die Datei groß (PDF blättern, Excel-Blätter).
Adressen hinter dem Cookie des Chats: `POST /__brain/dateien`, `GET /__brain/datei`, `GET /__brain/dateiinhalt`; jede prüft gegen
die Liste, Verknüpfungen werden nicht verfolgt, SVG läuft in einer Sandbox. PDF und Office liest die gemeinsame Python-Umgebung
(höchstens 40 MB, 25 s, zwei zugleich). Alles bleibt auf dem Gerät.

**Nur der Leser lässt das Ende los (ab 0.42.12).** Erscheint in der laufenden Antwort eine Ansicht, weicht ihr langer Text
erst einem Platzhalter: Der Chat wird kürzer und wächst wieder, bevor das `scroll`-Ereignis kommt. Das sah wie Hochscrollen
aus, und der Chat blieb beim Diagramm stehen (mac-test, Beta 300, 5 von 7 Läufen). Als Hochscrollen zählt jetzt nur, was der
Leser tut (Rad, Tasten, Bildlaufleiste oder gedrückte Maustaste, Finger, Sprung zu einer belegten Stelle) oder eine
Bewegung bei gleicher Höhe (`lastHeight`). Test: »a chat that gets shorter and grows again«.

**Die laufende Antwort wächst an Ort und Stelle (ab 0.42.11, `drawLive` und `grown` in `chatview.js`).** Bis Beta 299 wurde der
offene Teil (`.cv-tail`, bei einer langen Liste die ganze Liste) mit jedem Stück neu gezeichnet und ein fertiger Block nach
`.cv-stable` umgezogen. Auf dem Mac traf das Mausrad dadurch oft eine Zeile, die es nicht mehr gab, und die Bewegung ging
verloren; in Chrome und Edge hielt die eingebaute Verankerung sich an etwas unterhalb des umgezogenen Blocks fest und nahm den Leser Sekunden später
mit ans Ende. Jetzt gleicht `grown` nur ab: Was schon dasteht, bleibt dasselbe Element, fertige Blöcke (`_nodes`, bis
`_stable` im Text) werden nicht mehr angesehen. Test: »a running answer grows in place«.

**Hochscrollen in einer laufenden Antwort (ab 0.42.10).** Bis Beta 298 warf eine Raste nach oben den Leser auf dem Mac oft
wieder ans Ende: Safari scrollt neben der Seite her, und das `scroll`-Ereignis des letzten eigenen Schreibens kam erst nach dem
Mausrad. Wer nach oben geht (`letGo`: Rad, Bild auf, Pfeil auf, Pos1), hat das Ende jetzt so lange losgelassen (`up`), bis er
selbst wieder hinuntergeht, »Ende« oder den Pfeil nimmt oder etwas sendet. Test: »a running answer: one notch up«.

**Pos1, Ende und der Pfeil nach unten (ab 0.42.9).** Bis Beta 297 blieben sie in langen Chats unterwegs stehen (mac-test,
beim Pfeil auch win-test): Weit entfernte Nachrichten werden beim Näherkommen neu gezeichnet, und dabei schrieb `fill` dieselbe
Stelle noch einmal – das beendet eine laufende Bewegung. Geschrieben wird jetzt nur eine andere Stelle (`placeAt`), das Halten
der Lesestelle rechnet den Weg des Lesers heraus (`held.at`), der Chatbereich hält den Fokus (`tabindex="-1"`; Safari verlor
sonst das Ziel der Tasten, wenn der angeklickte Text geleert wurde), und Pos1/Ende springen direkt statt gleitend. Im
Eingabefeld gehören beide Tasten weiter dem Text. Test: »several long rounds« in `test/chatview-browser.test.mjs` (WebKit und Chrome).

**Scrollen im Chat (ab 0.42.4).** Der Chat hält die Stelle, an der gelesen wird: `chatview.js` lässt das Ende bei jeder Bewegung nach oben los
(auch 1–2 Pixel vom Trackpad oder vom sanften Mausrad unter Windows), gleicht auf dem Mac Höhenänderungen selbst aus (WebKit kann kein
`overflow-anchor`) und setzt nach dem Neuzeichnen einer Nachricht die Stelle zurück. Tabellen in Ansichten haben im Chat keine eigene
Scrollfläche mehr. Ein fehlerhafter Versuch einer Ansicht verschwindet, sobald die korrigierte steht (`bvTidy`).

**HTML-Seiten in der Vorschau (ab 0.42.5).** Vom Chat erzeugte `.html`-Dateien bekommen eine Karte (klein ohne Skripte) und laufen groß im
Chat. Schutz: eigener Ursprung (`sandbox allow-scripts`), `default-src 'none'` in der Antwort von `/__brain/datei`, dazu verhindert die Regel der
Chatseite (`default-src 'self'` gilt auch für Rahmen), dass die Seite sich selbst woandershin lenkt. Test mit Gegenprobe: `vorschau-browser.test.mjs`.

**Scans und Konnektor-Dateien (ab 0.42.6).** `doc2md.py` liest Bilder und PDF-Seiten ohne Text über die Texterkennung des Plugins uebersetzungen
(`uebersetzen.py erkennen`, höchstens 150 Seiten); fehlt sie auf dem Gerät, endet es wie bisher mit »kein Text«. Dateien, die ein Konnektor
übergibt, liegen unter `<Chat-Ordner>/.opencode/quellen/<Chat>/` und gehen mit dem Chat (`chat_loeschen.go`).

**Temporäre Dateien (ab 0.42.7, `setup/chat_temp.go`).** opencode legt je Sitzung `<Temp>/opencode/<Sitzung>` an. Beim Löschen eines Chats gehen dieser Ordner, die
der Unter-Agenten und lose Dateien daneben, die der Chat mit diesem Pfad nannte und seit seinem Beginn schrieb. Sitzungsordner ohne Chat, an denen
48 Stunden nichts geschrieben wurde, entfernt das tägliche Aufräumen. Seiten in der Vorschau bekommen Hell/Dunkel vom Fenster (`&hell=0|1`), weil
WebKit die Einstellung nicht in eingebettete Seiten weitergibt.

**Bilder in der Antwort (ab Beta 297, `ui/vorschau.js`).** Ein Bild des Chats steht dort, wo die Antwort es mit `![…](Pfad)` einfügt (bis zu acht, bei mehr als zweien
höchstens 320 statt 480 Pixel hoch). Nur genannte Bilder: eines oder zwei groß unter der Antwort, mehr als Karten. Bilder mit Webadresse lädt der
Chat nie, sie bleiben Links. Dem Modell wird dazu nichts gesagt (Betreiber, 24.12.2026).

**Reihenfolge nach dem Kalender (ab Beta 302, Ansichten 1.1.7, `comparer` in `board.js`).** Monate (»Jänner«, »Mär 2026«), Wochentage und Quartale (»Q1 2027«)
als Text ordnen Diagramm, Tabelle und Filter nach dem Kalender statt nach dem Alphabet – nur wenn alle Werte der Spalte von derselben Art sind, sonst wie
bisher. Linien zeigen solche Achsen ganz (nicht nur die 14 größten Werte). Ein JSON-Fehler nennt neben Zeile und Spalte den Text davor.

**Klammern einer Ansicht (ab setup 0.42.16, `board_mend.go`).** Beim Abschreiben langer Ansichten (Tiefenrecherche, 4.000–6.000 Zeichen) lässt Lyric
manchmal eine Klammer weg. Die App setzt bis zu vier Klammern selbst richtig und zeigt die Ansicht, wenn sie danach die Prüfung besteht; Werte ändert sie
nie. Sonst schreibt das Modell sie wie bisher neu (»Wird korrigiert …«).

**Diagramm ohne Wertspalte (ab Beta 304, Ansichten 1.1.8, `titledNumbers` in `board.js`).** Ohne `y` zählt ein Diagramm die Zeilen. Hat jede Zeile ihr
eigenes `x`, wären alle Balken 1. Nennt der Titel dann genau eine Zahlenspalte (»Umsatz je Monat«, Spalte `umsatz`), zeigt das Diagramm diese. Die
Prüfung (`ansichten.py check`) meldet ein solches Diagramm als Fehler; gewolltes Zählen sagt `agg: "count"`.

**Vorlage und Summenzeile (ab Plugin 0.36.44, `excel.py`).** Eine neue Datei überschreibt nie eine Datei, aus der sie liest (`datei` mit dem Namen der
Vorlage wird abgelehnt; bis Beta 302 war die Vorlage danach verloren, mac-test 25.12.2026). Eine Tabelle, die nur `aus` einer Datei übernimmt, behält
deren Summenzeile: richtige Summen als Formel, andere Werte so, wie sie dort stehen; als Datensatz zählt die Zeile nie. Wird gewählt, sortiert oder ergänzt
und gibt es keine eigene `summe`, steht in der Ausgabe »nicht übernommen aus …: die Summenzeile der Vorlage«.

**Ausgelassene Summenzeile wird genannt (ab Plugin 0.36.51, `excel.py`).** `--info` und `--analyse` zählten eine Summenzeile am Ende der Tabelle nicht mit, sagten das aber nicht; in der Abnahme von Beta 314 fehlte sie deshalb einmal in einer nachgebauten Kopie. Jetzt steht hinter der Zeilenzahl »(ohne die Summenzeile darunter)«. Die Ergebnisdatei von `--analyse` nennt die Zeile mit ihren Werten und sagt, wenn der Hauptbetrag dort nicht zur Summe der Zeilen passt. Die Werte stehen nur in dieser Datei, nicht in der Ausgabe des Programms. Am Wortlaut des Skills hat sich nichts geändert.

**Aufträge der Tiefenrecherche (ab Plugin 0.36.43, `src/tiefe.js`).** opencode nennt dem Modell nur seine eigenen Helfer (unsere sind `hidden`). Ein Auftrag mit
»Budget: …« und »Datei: …/tiefe/teil-1.json« an `general` oder `explore` geht deshalb an `rechercheur`; sonst galten weder Kostenrahmen noch Vorgaben
(win-test, Beta 301). Andere Aufträge bleiben, wie sie sind.

**Auswahl von Modell und Denkstufe mit Erklärung (ab Brain Setup 0.42.27, `ui/chatview.js`).** Beide Menüs im Eingabefeld zeigen oben einen Text zum
gewählten Eintrag; er wechselt mit der Maus und den Pfeiltasten (`MODEL_NOTES`, `VARIANT_NOTES`). Der Platz ist so hoch wie der längste Text, damit keine
Zeile springt. »Empfohlen« steht am Standardmodell aus der Konfiguration und bei »Standard«, »Deutlich teurer« bei Epos und Saga. Die Texte hängen am
Anzeigenamen ohne Version; ein Modell ohne Text zeigt nur seinen Namen. Sie nennen keine Herkunft (nur »lokal«, Betreiber 27.12.2026) und keine anderen
Modelle, weil die Abnahme die Zeilen über ihre Namen findet. Bekommt ein Name ein anderes Modell oder einen anderen Preis, den Text prüfen.

**Quellen als kleine Nummern (ab Brain Setup 0.42.28 und Plugin 0.36.52, `ui/chatmd.js`, `ui/chatview.js`, `chat_vorschau.go`).** Das Modell schreibt
hinter eine Aussage `[Quelle: <Datei>, <Stelle>]` oder `[Quelle: <Titel>, <Adresse>]`; die App zeigt dafür eine Nummer, die der Browser zählt. Ein Klick
öffnet eine Karte mit Datei, Stelle und passendem Satz; »Im Dokument zeigen« öffnet die gelesene Datei an dieser Stelle, gelb markiert. Der Skill
`recherche` ist aufgelöst: Seine Regeln stehen im Systemtext jedes Chats, die Kopie auf dem Gerät wird beim Aktualisieren entfernt. Aufbau und Messung:
[plan-belege-pruefen.md](plan-belege-pruefen.md), Abschnitt 23.
