# Plan: brain-setup mit Developer ID signieren und beglaubigen (macOS)

Stand 2026-12-06 · **zurückgestellt**, wird später umgesetzt.

## Anlass

Nach dem Update auf brain-setup 0.12.1 (2026-12-05) hat das MacBook Air (M1) den PII-Dienst
nicht mehr erreicht: „PII-Dienst nicht erreichbar: EHOSTUNREACH“. macOS hatte die Freigabe
„Lokales Netzwerk“ für Brain Setup fallen lassen. Den Schalter unter Systemeinstellungen →
Datenschutz & Sicherheit → Lokales Netzwerk → „Brain Setup“ aus- und wieder einschalten hat es
behoben.

Grund: Seit 0.11.5 ist die App ad hoc unter der Kennung `dev.opencode4brain.setup` signiert
(`signBundle` in `setup/place_darwin.go`, `setup/build.mjs`). Eine Ad-hoc-Signatur hat kein
Zertifikat. macOS erkennt die App deshalb an der Prüfsumme ihres Programms (CDHash), und die
ändert sich mit jeder neuen Version. Die Freigabe hält damit nicht zuverlässig über ein Update.

Mit einer Developer-ID-Signatur knüpft macOS die Freigabe an Team-ID und Kennung der App. Sie
bleibt dann über alle Updates erhalten. Dazu kommt: Die App öffnet sich auf neuen Macs ohne
Gatekeeper-Warnung.

## Voraussetzungen (vom Account Holder, auf dem Mac Studio)

Stand 2026-12-06 ist **keine** der beiden erfüllt. Im Schlüsselbund liegt nur „FM Showcase Dev“,
ein selbst ausgestelltes Zertifikat, das dafür nicht taugt.

1. **Zertifikat „Developer ID Application“** im Anmelde-Schlüsselbund. In Xcode unter
   Einstellungen → Accounts → Team → Manage Certificates → „+“ → Developer ID Application
   anlegen. Das darf nur der Account Holder.
2. **Zugangsdaten für die Beglaubigung (Notarisierung)**, im Schlüsselbund unter dem Namen
   `brain-notary` gespeichert. Der Nutzer tippt den Befehl selbst ein, damit kein Geheimnis
   durch den Chat geht:
   ```
   xcrun notarytool store-credentials brain-notary --apple-id <Apple-ID> --team-id <Team-ID>
   ```
   Der Befehl fragt nach einem app-spezifischen Passwort von appleid.apple.com. Alternativ geht
   ein App Store Connect API-Schlüssel mit `--key`, `--key-id` und `--issuer`.

## Umsetzung

### 1. Build (`setup/build.mjs`)

- `darwin-arm64` und `darwin-x64` mit `codesign --force --options runtime --timestamp --sign
  "Developer ID Application: …" --identifier dev.opencode4brain.setup` signieren.
  `--options runtime` (Hardened Runtime) ist Pflicht für die Beglaubigung.
- „Brain Setup.app“ als Ganzes ebenso signieren und mit `xcrun notarytool submit <zip>
  --keychain-profile brain-notary --wait` bei Apple beglaubigen lassen. Danach mit
  `xcrun stapler staple` den Nachweis an die App heften und erst dann zippen.
- Die Identität kommt aus einer Umgebungsvariable oder wird im Schlüsselbund gesucht. Fehlt
  sie, bricht `--publish` ab, statt still ad hoc zu signieren.
- Zu prüfen: Das Fenster (`window_darwin.go`, cgo/WebKit) muss unter Hardened Runtime
  ohne Zusatzrechte laufen. WebKit kompiliert JavaScript in einem eigenen Prozess, also wird
  voraussichtlich kein Recht für JIT gebraucht.

### 2. Update auf dem Gerät

- Bisher lädt das Update nur das nackte Programm (`brain-setup-darwin-<arch>`), legt es in die
  App und signiert die App danach ad hoc neu. Das würde eine Developer-ID-Signatur zerstören.
- Neu: Das Update lädt die signierte App (`Brain-Setup-macOS-<arch>.zip`) und tauscht die
  ganze App aus. Dafür bekommt das Manifest je Architektur einen neuen Eintrag mit URL,
  sha256 und Größe. `--verify` prüft ihn mit.
- `signBundle` signiert nur noch dann ad hoc, wenn keine gültige Developer-ID-Signatur da ist.
  Das deckt Entwicklungsstände und alte Geräte ab.
- `writeBundle` darf `Info.plist` und das Symbol einer signierten App nicht neu schreiben.
  Das Siegel würde sonst ungültig.
- Der Befehl `brain-setup` auf dem Suchpfad (Verweis auf das Programm in der App) bleibt
  unverändert.
- `install.sh` für die Ersteinrichtung lädt ebenfalls die signierte App.

### 3. Übergang

- Beim Wechsel von ad hoc auf Developer ID ändert sich die Identität der App ein letztes Mal.
  Auf jedem Mac muss „Lokales Netzwerk“ für Brain Setup deshalb noch **einmal** umgelegt
  werden. Das kommt in die Ankündigung des Updates.
- Ältere brain-setup-Versionen kennen den neuen Eintrag im Manifest nicht. Das bloße Programm
  bleibt deshalb noch einige Versionen im Manifest (signiert, aber ohne Siegel der App), damit
  der Sprung auf die neue Version gelingt.

## Test

1. Auf dem Mac Studio: Build, Beglaubigung und `spctl --assess --type execute` für die App
   prüfen. `codesign --verify --strict --deep` muss grün sein.
2. Freigabe „Lokales Netzwerk“ einschalten, dann **zwei** Updates hintereinander einspielen
   (z. B. 0.x.1 → 0.x.2 → 0.x.3). Router und PII-Dienst müssen ohne erneutes Umschalten
   erreichbar bleiben.
3. Dasselbe auf dem MacBook Air (M1).
4. Ersteinrichtung auf einem frischen Benutzerkonto: Doppelklick auf die gezippte App ohne
   Gatekeeper-Warnung.
