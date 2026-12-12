# mail-kalender (Prototyp, nicht veröffentlicht)

Eigene Mails und den eigenen Kalender in Chats und Agenten lesen. Plan, Vergleich der Wege,
Testablauf für win-test und mac-test: [`docs/plan-mail-kalender.md`](../docs/plan-mail-kalender.md).

| Teil | Ort |
|---|---|
| Programm `brain-mail` (Go, ein Programm je Plattform) | `brain-mail/` |
| Outlook (klassisch) über COM, nur Windows | `brain-mail/outlook.go`, `outlook_windows.go` (go-ole) |
| Apple Mail (AppleScript) und Kalender (EventKit über JXA), nur macOS | `brain-mail/apple.go`, `apple_darwin.go` |
| Microsoft Graph (Anmeldung im Browser mit PKCE oder Gerätecode) | `brain-mail/graph.go`, `token*.go` |
| Selbsttest ohne Inhalte (Zahlen, Feldnamen, Sekunden) | `brain-mail/selftest.go` |
| Skill (Entwurf) | `../skills/mail-kalender/SKILL.md` |

Bauen und prüfen (Mac, Go ≥ 1.26): `brain-mail/build.sh` → `brain-mail/dist/` (Windows x64 und ARM64,
macOS arm64, `SHA256SUMS`; `dist/` ist nicht im Repo). Tests mit Attrappen für alle drei Wege:
`cd brain-mail && go test ./...`.

Ausgabe: Jeder Befehl schreibt das Ergebnis als JSON in `<Benutzer-Cache>/opencode4brain/mail/`
(macOS `~/Library/Caches/…`, Windows `%LOCALAPPDATA%\…`, Rechte nur für den Benutzer, nach 24 Stunden
gelöscht) und gibt nur `{"ok":true,"datei":…,"anzahl":N}` aus. `--ausgabe -` schreibt das Ergebnis
selbst auf die Konsole (nur für Tests), `--ausgabe <Ordner>` in einen anderen Ordner.
Fehler: eine Zeile `{"ok":false,"art":…,"fehler":"…"}`, Exit-Code 2 (Eingabe), 3 (Quelle fehlt,
nicht erlaubt, nicht angemeldet), 4 (nicht gefunden), 1 (sonst).
