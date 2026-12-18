# opencode 2.5.1 → 2.6.4 (ohne Desktop-App)

Stand: 18.12.2026 · Plugin 0.33.0 · brain-setup 0.36.0 · noch nicht veröffentlicht

## Was sich in opencode 2.6 für uns ändert

| Änderung in 2.6 | Folge für uns | Umsetzung |
|---|---|---|
| Web-Oberfläche neu (Rune, WebAssembly mit JSPI) | Das Fenster der App kann opencodes Oberfläche nicht mehr zeigen, `embed.js` greift nicht | Ab 2.6 immer die eigene Chat-Ansicht; die Wahl in »Einstellungen → Darstellung« entfällt (`chat_frontend.go` `opencodeWeb()`) |
| Electron-`.cjs`-Plugins der Desktop-App werden nicht mehr geladen (Log: »legacy Electron .cjs GUI bundle is no longer supported«) | Kein PII-Prüfdialog, kein `/pii`, `/feedback`, `/wissen` in der Desktop-App | `src/gui.js` und `dist/gui-experimental.cjs` entfernt; Desktop-App wird nicht mehr verteilt und entfernt |
| `/api/event` wird gzip-komprimiert, wenn der Client es anbietet | Der Proxy reichte `Accept-Encoding` des Fensters durch | Proxy und Ereignis-Mitleser senden `Accept-Encoding: identity` |
| ETag auf `/api/config`, `/api/model`, `/api/provider`, `/api/agent`, `/api/skill`, `/api/project` u. a. | keine (wir senden kein `If-None-Match`) | – |
| HTTP keep-alive 60 s, neue Cookie-Kopplung | keine (Basic-Anmeldung) | – |
| Neue Routen (`/api/experimental/generate/speech`, `…/transcription`, `…/location/scratch`, `…/session/:id/asset`) | ungenutzt | – |

## Geprüft gegen echtes 2.6.4 (und 2.5.1 zum Vergleich)

In eigenen Konfigurationsordnern im Scratch (nie `~/.config/opencode`), `opencode serve` je Version:

- **Antwortformen** der von der eigenen Chat-Ansicht genutzten Schnittstellen gleich: `/api/model`,
  `/api/agent`, `/api/config`, `/api/session`, `/api/session/active`, `/api/provider`, `/api/mcp`,
  `/api/credential`, `/api/integration`, `/api/experimental/automation`, `/api/permission/saved`,
  `/api/form`.
- **Ablauf eines Chats** gleich: anlegen mit `{location}`, Prompt `{text}`, Nachrichten, Sitzung,
  Abbrechen (200), Modell/Agent setzen (204).
- **Freigaben** gleich: `GET /permission` mit Aktion `shell`, Antwort `{decision:"once"}` → 204,
  Ereignisse `permission.asked` / `permission.replied`.
- **Ereignisarten** gleich.
- **Schlüssel im Klartext:** in beiden Versionen nur `/api/config`, der Proxy filtert ihn
  (TestFilterRealSamples mit echten Antworten beider Versionen).
- **CLI:** `service start|restart|get|set env`, `run` – Hilfe und Verhalten gleich.
- **Plugin:** Server-Hälfte lädt; Terminal-Hälfte (`tui.js`) lädt und richtet sich ein.
- **Plugin-e2e** (echter PII-Dienst, echtes opencode, Schein-Modell): 2.5.1 und 2.6.4 gleich.

## Desktop-App entfernen (brain-setup 0.36.0, `desktop_alt*.go`)

Nur eine App **vor 2.6.0**, nur wenn das Gerät nicht mit `--no-desktop` eingerichtet wurde.
Läuft sie, wird sie beendet. macOS: Bundle-Kennung `ai.opencode.desktop` geprüft, beiseite
umbenannt, gelöscht. Windows: stiller Deinstaller, danach `Run`-Werte, `opencode://`, Verknüpfungen
und Deinstallations-Eintrag, soweit sie auf die App zeigen. Chats und Einstellungen bleiben.
Fehler sind Hinweise, kein Rückrollen. Jeder Schritt im Protokoll; der zweite Lauf findet nichts.

## Windows: Verknüpfungen »Brain Agent« (`verknuepfung*.go`)

Startmenü (`Programme`) immer, Desktop einmal (gelöscht bleibt gelöscht). Ziel
`~/.brain-setup/brain-setup-app.exe`, Ordner `~/.brain-setup`, Symbol aus dem Programm; COM
(`IShellLinkW`), sonst PowerShell. Abweichende werden neu geschrieben, nie doppelt. Ordner aus
den Known Folders (auch OneDrive-Desktop). Die App setzt keine eigene AppUserModelID.

## Manifest

`node setup/build.mjs --publish beta` schreibt den Teil `opencode` für 2.6.4 (Prüfsummen von GitHub)
und entfernt `desktop`. `--opencode-show` zeigt ihn, ohne etwas zu ändern. 2.5.1-Geräte mit
brain-setup 0.35 bleiben bis zum Update unverändert lauffähig.

## Was die Test-VMs prüfen müssen (nicht durch Tests gedeckt)

1. Update von Beta 216 (2.5.1 + Desktop-App) auf den neuen Stand: CLI 2.6.4, Desktop-App
   beendet und entfernt, Chats danach vollständig in Brain Agent sichtbar.
2. Windows: kein `OpenCode.exe` mehr, kein `Run`-Wert, `opencode://` weg, alte Verknüpfungen
   weg; neue »Brain Agent« im Startmenü (Suche, Anheften, Taskleiste gruppiert richtig) und auf
   dem Desktop (auch OneDrive-Desktop); gelöschte Desktop-Verknüpfung kommt nicht wieder.
3. macOS: App weg aus `/Applications` bzw. `~/Applications`, Anmeldeobjekt der alten App?
4. Eigene Chat-Ansicht unter 2.6.4: Senden, Denken, Werkzeugzeilen, Freigaben, Rückfragen,
   Ansichten, Abbrechen, PII-Prüfdialog und `/pii`, Mail-Entwurf; »Darstellung« ohne
   Wahl der Chat-Ansicht.
5. Terminal (`opencode`): Prüfdialog, `/pii`, `/feedback`, `/wissen`, `/skills-chat`.
6. Dienst-Neustart nach Update, Versionsanzeige »opencode CLI 2.6.4«.
7. Office-e2e (lokal übersprungen), Mail und Kalender (nur VMs).
8. Volle Kurzabnahme beider VMs, Vergleich mit Beta 216.

## Nachtrag Beta 218

opencode 2.6.4 gibt der Terminal-Hälfte (`tui.js`) keine Plugin-Optionen mehr. Der Rückfall liest
`opencode.json`, erkannte den von brain-setup entpackten Ordner `opencode4brain-<version>` aber nicht als
eigenes Plugin: kein PII-Dienst im Terminal, Prüfdialog nur im Fenster (win-test 217). Plugin 0.33.1
erkennt den Ordnernamen mit Version.
