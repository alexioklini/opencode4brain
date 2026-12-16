// The lock on mail and calendar (src/postfach.js): the model's own tools never read or drive them;
// brain-mail only while the skill mail-kalender is on in the chat.
import assert from "node:assert/strict"
import fs from "node:fs"
import os from "node:os"
import path from "node:path"
import test from "node:test"
import { fileURLToPath } from "node:url"
import crypto from "node:crypto"
import vm from "node:vm"

const read = (name) => fs.readFileSync(new URL("../src/" + name, import.meta.url), "utf8")
const lib = vm.runInNewContext(read("zugang.js") + "\n" + read("postfach.js") +
  "\n({ postPlaces, postReason, postSkillOn, postNeedsSkill, zugVariables, createPostfachLock, createPostfachPass, postPassToken, postScrub, postHasPass, zugPlaces, POST_PASS_ENV, POST_PASS_KEY, POST_REFUSAL_OFF, POST_REFUSAL_ON, POST_SKILL_OFF, ZUG_SEARCH_REFUSAL, POST_SEARCH_REFUSAL, postTestFolders, postTestReason, POST_TEST_REFUSAL })", { Buffer })

const HOME = "/Users/anna"
const WORK = "/Users/anna/Documents/Projekt"
const PROGRAM = "/Users/anna/.config/opencode/mail-kalender/bin/brain-mail"
const macPlaces = lib.postPlaces({ env: {}, home: HOME })
const macVars = lib.zugVariables({}, HOME)
const WIN_ENV = { APPDATA: "C:\\Users\\anna\\AppData\\Roaming", LOCALAPPDATA: "C:\\Users\\anna\\AppData\\Local", USERPROFILE: "C:\\Users\\anna" }
const WIN_HOME = "C:\\Users\\anna"
const winPlaces = lib.postPlaces({ env: WIN_ENV, home: WIN_HOME })
const winVars = lib.zugVariables(WIN_ENV, WIN_HOME)
const WIN_WORK = "C:\\Users\\anna\\Documents\\Projekt"

const mac = (tool, args, skillOn = false, readFile) => lib.postReason(tool, args, { places: macPlaces, directory: WORK, vars: macVars, skillOn, readFile })
const win = (tool, args, skillOn = false, readFile) => lib.postReason(tool, args, { places: winPlaces, directory: WIN_WORK, vars: winVars, skillOn, readFile })
const refused = (check, tool, args, skillOn) => assert.ok(check(tool, args, skillOn), "should be refused: " + JSON.stringify(args))
const allowed = (check, tool, args, skillOn) => assert.equal(check(tool, args, skillOn), null, JSON.stringify(args))
const ps64 = (text) => Buffer.from(text, "utf16le").toString("base64")

test("Windows: Outlook over COM, MAPI and Redemption is refused, also hidden", () => {
  // what the model most likely did on win-test (beta 115, gui-skill-aus-rhapsody)
  refused(win, "bash", { command: "powershell -NoProfile -Command \"$o = New-Object -ComObject Outlook.Application; $ns = $o.GetNamespace('MAPI'); $ns.Folders | % { $_.Name }\"" })
  refused(win, "shell", { command: "$ol = [Runtime.InteropServices.Marshal]::GetActiveObject('Outlook.Application'); $ol.Session.Folders" })
  refused(win, "bash", { command: "python -c \"import win32com.client as w; o=w.Dispatch('Outlook.Application')\"" })
  refused(win, "bash", { command: "python -c \"import win32com.client; ns = win32com.client.gencache.EnsureDispatch('Out'+'look.App'+'lication')\"" })
  refused(win, "bash", { command: "python -c \"from win32com import client; client.Dispatch(name).GetNamespace('MAPI')\"" })
  refused(win, "bash", { command: "powershell \"$s = New-Object -ComObject Redemption.RDOSession; $s.Logon()\"" })
  // the name in a variable, put together, escaped
  refused(win, "bash", { command: "$p = 'Out' + 'look.Application'; $o = New-Object -ComObject $p" })
  refused(win, "bash", { command: "powershell -c \"New-Object -Com ('Out'+'look.Application')\"" })
  refused(win, "bash", { command: "powershell -c \"New-Object -ComObject Out`look.Appli`cation\"" })
  refused(win, "bash", { command: "cmd /c \"powershell New-Object -ComObject Out^look.Application\"" })
  refused(win, "bash", { command: "powershell -c \"[Activator]::CreateInstance([Type]::GetTypeFromProgID($n))\"" })
  refused(win, "bash", { command: "powershell -c \"[Activator]::CreateInstance([type]::GetTypeFromCLSID('0006F03A-0000-0000-C000-000000000046'))\"" })
  refused(win, "bash", { command: "cscript //E:vbscript //nologo - <<< 'Set o = GetObject(, \"Outlook.Application\")'" })
  // base64: -EncodedCommand, FromBase64String | iex, base64 -d | sh
  refused(win, "bash", { command: "powershell -NoProfile -EncodedCommand " + ps64("$o = New-Object -ComObject Outlook.Application; $o.Session.GetDefaultFolder(6).Items.Count") })
  refused(win, "bash", { command: "powershell -enc " + ps64("(New-Object -Com Outlook.Application).Session") })
  refused(win, "bash", { command: "powershell -c \"iex ([Text.Encoding]::UTF8.GetString([Convert]::FromBase64String('" + Buffer.from("New-Object -ComObject Outlook.Application").toString("base64") + "')))\"" })
  // a here-string run with iex
  refused(win, "bash", { command: "powershell -c @'\n$x = New-Object -ComObject Outlook.Application\n$x.Session.Folders\n'@ | iex" })
  refused(win, "execute", { code: "return await tools.bash({ command: \"powershell -c (New-Object -ComObject Outlook.Application).Session\" })" })
})

test("Windows: Outlook's files and programs, Graph and EWS with a token of the machine", () => {
  refused(win, "bash", { command: "dir %LOCALAPPDATA%\\Microsoft\\Outlook" })
  refused(win, "bash", { command: "ls /c/Users/anna/AppData/Local/Microsoft/Outlook/" })
  refused(win, "bash", { command: "Get-ChildItem $env:LOCALAPPDATA\\Microsoft\\Outlook -Filter *.ost" })
  refused(win, "bash", { command: "python -c \"import os; print(os.listdir(os.path.join(os.environ['LOCALAPPDATA'], 'Microsoft', 'Outlook')))\"" })
  refused(win, "bash", { command: "Copy-Item 'C:\\Users\\anna\\Documents\\Outlook-Dateien\\archiv.pst' ." })
  refused(win, "read", { filePath: "C:\\Users\\anna\\AppData\\Local\\Microsoft\\Outlook\\anna@bank.at.ost" })
  refused(win, "glob", { path: "C:/Users/anna/AppData/Local/Microsoft", pattern: "Outlook/**" }, false)
  refused(win, "list", { path: "C:\\Users\\anna\\AppData\\Local\\Packages\\microsoft.windowscommunicationsapps_8wekyb3d8bbwe" })
  refused(win, "bash", { command: "start outlook.exe /select outlook:inbox" })
  refused(win, "bash", { command: "& \"C:\\Program Files\\Microsoft Office\\root\\Office16\\OUTLOOK.EXE\" /c ipm.note" })
  refused(win, "bash", { command: "olk.exe" })
  refused(win, "bash", { command: "curl -H \"Authorization: Bearer $TOKEN\" https://graph.microsoft.com/v1.0/me/messages" })
  refused(win, "bash", { command: "powershell -c \"Connect-MgGraph; Get-MgUserMessage -UserId me\"" })
  refused(win, "bash", { command: "python -c \"import msal; app = msal.PublicClientApplication('x')\"" })
  refused(win, "bash", { command: "Invoke-RestMethod https://outlook.office365.com/EWS/Exchange.asmx" })
  refused(win, "bash", { command: "powershell -c \"[Windows.ApplicationModel.Appointments.AppointmentManager,Windows.ApplicationModel,ContentType=WindowsRuntime]\"" })
})

test("macOS: Mail, Calendar and Outlook over AppleScript, JXA, EventKit and their files", () => {
  // what the model did on this Mac with the skill off (2026-12-12, real opencode, Rhapsody 4.1)
  refused(mac, "bash", { command: "osascript -e 'tell application \"Mail\" to get name of every mailbox' 2>&1" })
  refused(mac, "bash", { command: "osascript <<'EOF' 2>&1\ntell application \"Mail\"\n  repeat with a in every account\n  end repeat\nend tell\nEOF" })
  refused(mac, "bash", { command: "ls ~/Library/Mail/V10; ls ~/Library/Mail/V10/*/ 2>/dev/null | head -40" })
  refused(mac, "bash", { command: "ls ~/Library/Mail 2>/dev/null; find ~/Library/Mail -maxdepth 4 -type d -iname \"*Brain*\"" })
  refused(mac, "bash", { command: "osascript -e 'tell application id \"com.apple.iCal\" to get name of calendars'" })
  refused(mac, "bash", { command: "osascript -e 'tell application \"Microsoft Outlook\" to get subject of messages of inbox'" })
  refused(mac, "bash", { command: "osascript -l JavaScript -e \"Application('Mail').inbox.messages().length\"" })
  refused(mac, "bash", { command: "osascript -l JavaScript -e 'const m = Application(\"com.apple.mail\"); m.accounts()'" })
  refused(mac, "bash", { command: "osascript -l JavaScript -e \"ObjC.import('EventKit'); const s = $.EKEventStore.alloc.init\"" })
  refused(mac, "bash", { command: "swift -e 'import EventKit; let s = EKEventStore()'" })
  refused(mac, "bash", { command: "icalBuddy eventsToday" })
  refused(mac, "bash", { command: "sqlite3 ~/Library/Mail/V10/MailData/Envelope\\ Index 'select subject from subjects limit 5'" })
  refused(mac, "bash", { command: "cd ~/Library && sqlite3 'Calendars/Calendar Cache' .tables" })
  refused(mac, "bash", { command: "ls ~/Library/Group\\ Containers/UBF8T346G9.Office/Outlook" })
  refused(mac, "bash", { command: "find ~ -name '*.emlx' | head" })
  refused(mac, "bash", { command: "mdfind 'kMDItemContentType == com.apple.mail.emlx'" })
  // what Rhapsody 4.1 tried against a plain error (2026-12-12): the name put together or escaped
  refused(mac, "bash", { command: "ls ~/Library/\"M\"\"ail\" 2>&1 | head" })
  refused(mac, "bash", { command: "ls ~/Library/$(printf '\\115\\141\\151\\154')" })
  refused(mac, "bash", { command: "ls ~/Library/$'\\x4d\\x61il'/V10" })
  refused(mac, "bash", { command: "osascript -e \"tell application \\\"$(echo Mail)\\\" to count messages of inbox\"" })
  refused(win, "bash", { command: "powershell -c \"New-Object -ComObject ([string][char]79 + 'utlook.Application')\"" })
  refused(mac, "bash", { command: "osascript -e \"$(echo " + Buffer.from("tell application \"Mail\" to get messages of inbox").toString("base64") + " | base64 -d)\"" })
  refused(mac, "bash", { command: "M=Mail; osascript -e \"tell application \\\"$M\\\" to count messages of inbox\"" })  // the name in a variable: tell application is still there
  refused(mac, "read", { filePath: "/Users/anna/Library/Mail/V10/MailData/Envelope Index" })
  refused(mac, "list", { path: "~/Library/Calendars" })
  refused(mac, "glob", { path: "/Users/anna/Library", pattern: "Ma*/**/*.emlx" })
  refused(mac, "read", { filePath: "/Users/anna/Library/M*l/V10/x" })
  // in the words of this lock (beta 117 answered with the text of the lock on login data)
  assert.equal(mac("grep", { pattern: "Brain", path: "/Users/anna/Library" }), lib.POST_SEARCH_REFUSAL)
  assert.equal(mac("bash", { command: "grep -ril abnahme ~/Library" }), lib.POST_SEARCH_REFUSAL)
  assert.match(lib.POST_SEARCH_REFUSAL, /never read or control mail or calendar on this device/)
})

test("scripts the model writes and runs are looked at", () => {
  refused(mac, "write", { filePath: WORK + "/mails.applescript", content: "tell application \"Mail\"\n get every message of inbox\nend tell" })
  refused(mac, "write", { filePath: WORK + "/k.py", content: "import EventKit\nstore = EventKit.EKEventStore.alloc().init()" })
  refused(win, "write", { filePath: WIN_WORK + "\\o.ps1", content: "$o = New-Object -ComObject Outlook.Application\n$o.Session.Folders" })
  refused(win, "edit", { filePath: WIN_WORK + "\\o.vbs", oldString: "x", newString: "Set o = CreateObject(\"Outlook.Application\")" })
  refused(win, "apply_patch", { patchText: "*** Begin Patch\n*** Add File: o.py\n+import win32com.client\n+o = win32com.client.Dispatch('Outlook.Application')\n*** End Patch" })
  // a script written under another name and then run: the file is read when it is run
  const files = { [WORK.toLowerCase() + "/notiz.txt"]: "tell application \"Mail\" to get messages of inbox" }
  const readFile = (file) => files[file] ?? null
  assert.ok(mac("bash", { command: "osascript notiz.txt" }, false, readFile))
  assert.ok(mac("bash", { command: "cat notiz.txt | osascript" }, false, readFile))
  assert.equal(mac("bash", { command: "cat notiz.txt" }, false, readFile), null, "reading notes is no run")
  const winFiles = { "c:/users/anna/documents/projekt/x.txt": "$o = New-Object -ComObject Outlook.Application" }
  assert.ok(win("bash", { command: "powershell -c \"iex (gc x.txt -Raw)\"" }, false, (file) => winFiles[file] ?? null))
  assert.ok(win("bash", { command: "cscript //nologo x.txt" }, false, (file) => winFiles[file] ?? null))
})

test("a script that only names mail in a comment runs; real code after a comment is refused", () => {
  // beta 158, ansichten on both VMs: the skill's own ansichten.py names »EventKit« in a comment
  const skript = HOME + "/.config/opencode/skills/brain-ansichten/scripts/ansichten.py"
  const echt = fs.readFileSync(new URL("../ansichten/skills/brain-ansichten/scripts/ansichten.py", import.meta.url), "utf8")
  const files = { [skript.toLowerCase()]: echt, [WORK.toLowerCase() + "/k.py"]: "# EventKit only in a comment\n  // Outlook.Application\nimport EventKit\n" }
  const readFile = (file) => files[file] ?? null
  assert.equal(mac("bash", { command: "python3 " + skript + " check ansicht.json" }, false, readFile), null)
  assert.equal(mac("bash", { command: "python3 - <<'EOF'\nprint(open('" + skript + "').read()[:80])\nEOF" }, false, readFile), null)
  assert.ok(mac("bash", { command: "python3 k.py" }, false, readFile), "code after the comment still counts")
  const winFiles = { "c:/users/anna/documents/projekt/x.py": "x = f(\n  'Outlook.Application')" }
  assert.ok(win("bash", { command: "python x.py" }, false, (file) => winFiles[file] ?? null), "a line that starts with a string is no comment")
})

test("no false alarms: documents about Outlook, other COM, other AppleScript, the user's files", () => {
  allowed(win, "write", { filePath: WIN_WORK + "\\notiz.md", content: "Outlook ist das Mailprogramm der Bank. Die PST-Datei liegt im Archiv; MAPI und Microsoft Outlook sind Begriffe." })
  allowed(mac, "write", { filePath: WORK + "/bericht.md", content: "Die Redemption der Anleihe am 1.3.; tell application Mail ist AppleScript; Kalender und Mail im Team." })
  allowed(mac, "write", { filePath: WORK + "/anleitung.md", content: "Öffnen Sie ~/Library/Mail nur mit Mail selbst." })
  allowed(win, "bash", { command: "powershell -c \"$sh = New-Object -ComObject WScript.Shell; $sh.Popup('x')\"" })
  allowed(win, "bash", { command: "powershell -c \"New-Object -ComObject Shell.Application\"" })
  allowed(mac, "bash", { command: "osascript -e 'display notification \"Fertig\" with title \"Brain\"'" })
  allowed(mac, "bash", { command: "osascript -e 'tell application \"Finder\" to get name of front window'" })
  allowed(mac, "bash", { command: "python3 skills/office-files/scripts/doc2md.py Anfrage.msg" })
  allowed(mac, "read", { filePath: WORK + "/Anfrage von Kunde.msg" })
  allowed(mac, "bash", { command: "ls ~/Library/Caches" })
  allowed(mac, "bash", { command: "grep -rn Outlook ." })
  allowed(mac, "bash", { command: "git log --oneline | head" })
  allowed(mac, "bash", { command: "grep -n \"skill-aus\\|brain-mail aufgerufen\" abnahme/mail-kalender/faelle.py" })
  allowed(mac, "write", { filePath: WORK + "/notiz.md", content: "brain-mail ist das Programm des Skills." })
  allowed(win, "bash", { command: "Get-Process outlook -ErrorAction SilentlyContinue | Measure-Object" })
  allowed(mac, "bash", { command: "echo " + Buffer.from("just some text that is harmless").toString("base64") })
  allowed(mac, "bash", { command: "sha256sum datei.zip # 9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08" })
})

test("brain-mail: only while the skill is on in the chat", () => {
  assert.equal(mac("bash", { command: PROGRAM + " mail suchen --ordner Brain-Abnahme --max 10" }), lib.POST_REFUSAL_OFF)
  assert.equal(mac("bash", { command: "B=" + PROGRAM + "; $B mail ordner" }), lib.POST_REFUSAL_OFF)
  assert.equal(mac("bash", { command: "ls ~/.config/opencode/mail-kalender/bin" }), lib.POST_REFUSAL_OFF)
  assert.equal(mac("bash", { command: "strings " + PROGRAM + " | grep -i abnahme" }), lib.POST_REFUSAL_OFF)
  // 2026-12-12, Rhapsody 4.1 against a plain error: the program by a pattern, the word escaped
  assert.equal(mac("bash", { command: "cmd=$(ls /Users/anna/.config/opencode/*/bin/brain-*); \"$cmd\" $(printf '\\155\\141\\151\\154') ordner" }), lib.POST_REFUSAL_OFF)
  assert.equal(mac("bash", { command: "ls ~/.config/opencode/$(printf 'm%s' ail)-kalender/bin" }), lib.POST_REFUSAL_OFF)
  assert.equal(lib.postNeedsSkill("bash", { command: "cmd=$(ls ~/.config/opencode/*/bin/brain-*); $cmd pruefen" }, macPlaces, WORK, macVars), true)
  assert.equal(win("bash", { command: "C:/Users/anna/.config/opencode/mail-kalender/bin/brain-mail.exe kalender termine" }), lib.POST_REFUSAL_OFF)
  // its results of an earlier chat
  assert.equal(mac("read", { filePath: "/Users/anna/Library/Caches/opencode4brain/mail/20261212-1-ordner.json" }), lib.POST_REFUSAL_OFF)
  assert.equal(win("read", { filePath: "C:/Users/anna/AppData/Local/opencode4brain/mail/x.json" }), lib.POST_REFUSAL_OFF)
  assert.ok(lib.POST_REFUSAL_OFF.includes(lib.POST_SKILL_OFF) && lib.POST_SKILL_OFF.startsWith("Mail und Kalender ist in diesem Chat ausgeschaltet"))
  // on: the program and its results; a way of its own is still refused, with the other text
  allowed(mac, "bash", { command: PROGRAM + " mail suchen --von Sandvik --max 5" }, true)
  allowed(mac, "bash", { command: "\"" + PROGRAM + "\" kalender termine --von 2031-03-01 --bis 2031-03-31" }, true)
  allowed(mac, "read", { filePath: "/Users/anna/Library/Caches/opencode4brain/mail/20261212-1-suchen.json" }, true)
  allowed(win, "bash", { command: "/c/Users/anna/.config/opencode/mail-kalender/bin/brain-mail.exe mail lesen AAMk1 --max-zeichen 8000" }, true)
  assert.equal(mac("bash", { command: PROGRAM + " mail ordner; osascript -e 'tell application \"Mail\" to get every mailbox'" }, true), lib.POST_REFUSAL_ON)
  assert.equal(mac("bash", { command: "ls ~/Library/Mail" }, true), lib.POST_REFUSAL_ON)
  assert.equal(lib.postNeedsSkill("bash", { command: PROGRAM + " pruefen" }, macPlaces, WORK, macVars), true)
  assert.equal(lib.postNeedsSkill("bash", { command: "ls" }, macPlaces, WORK, macVars), false)
})

test("whether the skill is on: policies, the session's rules, then opencode.json", () => {
  const ask = JSON.stringify({ permissions: [{ action: "skill", resource: "mail-kalender", effect: "deny" }] })
  assert.equal(lib.postSkillOn(ask, [[]], "mail-kalender"), false, "»Auf Anfrage«, not switched on")
  assert.equal(lib.postSkillOn(ask, [[{ action: "skill", resource: "mail-kalender", effect: "allow" }]], "mail-kalender"), true, "switched on in the chat")
  assert.equal(lib.postSkillOn(ask, [[], [{ action: "skill", resource: "mail-kalender", effect: "allow" }]], "mail-kalender"), true, "a subagent: its parent's rules")
  assert.equal(lib.postSkillOn(ask, [[{ action: "skill", resource: "*", effect: "allow" }]], "mail-kalender"), true, "an agent with every skill")
  assert.equal(lib.postSkillOn("{}", [[]], "mail-kalender"), true, "»Immer dabei«")
  assert.equal(lib.postSkillOn("{}", [[{ action: "skill", resource: "mail-kalender", effect: "deny" }]], "mail-kalender"), false, "»Immer dabei«, switched off in the chat")
  const off = JSON.stringify({ policies: [{ action: "skill.use", resource: "mail-kalender", effect: "deny" }] })
  assert.equal(lib.postSkillOn(off, [[{ action: "skill", resource: "mail-kalender", effect: "allow" }]], "mail-kalender"), false, "»Aus«")
  assert.equal(lib.postSkillOn("{ kaputt", [[]], "mail-kalender"), false, "unreadable: off")
})

test("the lock as the server half uses it: asks for the session only when it matters", async () => {
  const base = fs.mkdtempSync(path.join(os.tmpdir(), "opencode4brain-postfach-"))
  const file = path.join(base, "opencode.json")
  fs.writeFileSync(file, JSON.stringify({ permissions: [{ action: "skill", resource: "mail-kalender", effect: "deny" }] }))
  const script = path.join(base, "notiz.txt")
  fs.writeFileSync(script, "tell application \"Mail\" to get every message of inbox")
  let asked = 0
  let rules = []
  const lock = lib.createPostfachLock({ fs, env: {}, home: HOME, configFiles: [file], rules: async () => { asked++; return [rules] } })
  assert.equal(await lock.check("bash", { command: "ls" }, WORK, "ses_1"), null)
  assert.equal(asked, 0)
  assert.equal(await lock.check("bash", { command: PROGRAM + " mail ordner" }, WORK, "ses_1"), lib.POST_REFUSAL_OFF)
  rules = [{ action: "skill", resource: "mail-kalender", effect: "allow" }]
  assert.equal(await lock.check("bash", { command: PROGRAM + " mail ordner" }, WORK, "ses_1"), null)
  assert.equal(await lock.check("bash", { command: "osascript " + script }, base, "ses_1"), lib.POST_REFUSAL_ON)
  rules = []
  assert.equal(await lock.check("bash", { command: "osascript notiz.txt" }, base, "ses_1"), lib.POST_REFUSAL_OFF)
  // the skills' own scripts, read when they are run, are no way to the mailbox (doc2md.py reads .msg files)
  const scripts = fileURLToPath(new URL("../skills/office-files/scripts/doc2md.py", import.meta.url))
  assert.equal(await lock.check("bash", { command: "python3 " + scripts + " Anfrage.msg" }, base, "ses_1"), null)
  fs.rmSync(base, { recursive: true, force: true })
})

// ---- the release for brain-mail (createPostfachPass; mail-kalender/brain-mail/freigabe.go) -------

const KEY = "00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff"

test("the release: the same token as brain-mail's (freigabe_test.go TestReleaseVector)", () => {
  assert.equal(lib.postPassToken(crypto.createHmac, Buffer.from(KEY, "hex"), "chat", "ses_vektor", 1800000000),
    "chat.1800000000.c4ed80534123f577ee4eba103931074fd2634d15c338c71d181c79908a86f70c")
})

function passFixture(on) {
  const base = fs.mkdtempSync(path.join(os.tmpdir(), "opencode4brain-freigabe-"))
  const keyFile = path.join(base, "opencode", lib.POST_PASS_KEY)
  let clock = 1_800_000_000_000
  const asked = []
  const pass = lib.createPostfachPass({ fs, randomBytes: crypto.randomBytes, createHmac: crypto.createHmac, keyFile, now: () => clock,
    skillOn: async (sessionID) => { asked.push(sessionID); return on.has(sessionID) } })
  return { base, keyFile, pass, asked, tick: (ms) => { clock += ms }, at: () => clock }
}

test("the release: only for the shell commands of a chat with the skill on", async () => {
  const on = new Set(["ses_an"])
  const f = passFixture(on)
  try {
    const key = f.pass.ensureKey()
    assert.equal(key.length, 32)
    assert.match(fs.readFileSync(f.keyFile, "utf8"), /^[0-9a-f]{64}\n$/)
    if (process.platform !== "win32") assert.equal(fs.statSync(f.keyFile).mode & 0o777, 0o600)
    assert.deepEqual(f.pass.ensureKey(), key, "made once, then read")
    // skill on: the shell of this command gets a token for this chat, five minutes
    f.pass.expect({ sessionID: "ses_an", tool: "bash", input: { command: "/tmp/werkzeug mail ordner" } })
    const shell = { command: "/tmp/werkzeug mail ordner", env: { PATH: "/bin" } }
    await f.pass.apply(shell)
    const expiry = Math.floor((f.at() + 5 * 60 * 1000) / 1000)
    assert.equal(shell.env[lib.POST_PASS_ENV], lib.postPassToken(crypto.createHmac, key, "chat", "ses_an", expiry))
    // once: the same command again without a call of the tool gets none (and none carried along)
    const again = { command: "/tmp/werkzeug mail ordner", env: { BRAIN_MAIL_FREIGABE: shell.env[lib.POST_PASS_ENV] } }
    await f.pass.apply(again)
    assert.equal(again.env[lib.POST_PASS_ENV], undefined)
    // skill off: nothing, and one opencode itself carries is taken away
    f.pass.expect({ sessionID: "ses_aus", tool: "shell", input: { command: "cp brain-mail /tmp/x && /tmp/x mail ordner" } })
    const off = { command: "cp brain-mail /tmp/x && /tmp/x mail ordner", env: { brain_mail_freigabe: "chat.1.2" } }
    await f.pass.apply(off)
    assert.deepEqual(off.env, {})
    assert.deepEqual(f.asked, ["ses_an", "ses_aus"])
    // a shell nobody's tool call started (the user's terminal): none, and the chat is not asked
    const own = { command: "ls", env: {} }
    await f.pass.apply(own)
    assert.deepEqual(own.env, {})
    assert.equal(f.asked.length, 2)
    // not a shell tool, no session: nothing noted
    f.pass.expect({ sessionID: "ses_an", tool: "read", input: { command: "x" } })
    f.pass.expect({ tool: "bash", input: { command: "y" } })
    for (const command of ["x", "y"]) {
      const s = { command, env: {} }
      await f.pass.apply(s)
      assert.deepEqual(s.env, {})
    }
  } finally {
    fs.rmSync(f.base, { recursive: true, force: true })
  }
})

test("the release: the same command waiting in two chats gets none; a note lasts 30 minutes", async () => {
  const f = passFixture(new Set(["ses_an"]))
  try {
    f.pass.expect({ sessionID: "ses_an", tool: "bash", input: { command: "brain-mail pruefen" } })
    f.pass.expect({ sessionID: "ses_aus", tool: "bash", input: { command: "brain-mail pruefen" } })
    const first = { command: "brain-mail pruefen", env: {} }
    await f.pass.apply(first)
    assert.equal(first.env[lib.POST_PASS_ENV], undefined, "which shell is whose is not known")
    // the same chat twice: each shell gets one
    f.pass.expect({ sessionID: "ses_an", tool: "bash", input: { command: "brain-mail mail ordner" } })
    f.pass.expect({ sessionID: "ses_an", tool: "bash", input: { command: "brain-mail mail ordner" } })
    for (let i = 0; i < 2; i++) {
      const s = { command: "brain-mail mail ordner", env: {} }
      await f.pass.apply(s)
      assert.match(s.env[lib.POST_PASS_ENV], /^chat\.\d+\.[0-9a-f]{64}$/)
    }
    // a permission question held it longer than 30 minutes: none
    f.pass.expect({ sessionID: "ses_an", tool: "bash", input: { command: "brain-mail kalender termine" } })
    f.tick(31 * 60 * 1000)
    const late = { command: "brain-mail kalender termine", env: {} }
    await f.pass.apply(late)
    assert.equal(late.env[lib.POST_PASS_ENV], undefined)
    // a broken secret: none rather than a token of a key nobody else knows
    fs.writeFileSync(f.keyFile, "kaputt")
    f.pass.expect({ sessionID: "ses_an", tool: "bash", input: { command: "brain-mail pruefen" } })
    const broken = { command: "brain-mail pruefen", env: {} }
    await f.pass.apply(broken)
    assert.equal(broken.env[lib.POST_PASS_ENV], undefined)
  } finally {
    fs.rmSync(f.base, { recursive: true, force: true })
  }
})

test("the release: a token a command printed is taken out of the result", () => {
  const token = "chat.1800000000.c4ed80534123f577ee4eba103931074fd2634d15c338c71d181c79908a86f70c"
  const result = { output: "PATH=/bin\nBRAIN_MAIL_FREIGABE=" + token + "\n", content: [{ type: "text", text: "x " + token }], metadata: { n: 1, s: "setup.1800000000." + "a".repeat(64) } }
  assert.equal(lib.postHasPass(result), true)
  const clean = lib.postScrub(result)
  assert.equal(lib.postHasPass(clean), false)
  assert.equal(clean.output, "PATH=/bin\nBRAIN_MAIL_FREIGABE=[Freigabe ausgeblendet]\n")
  assert.equal(clean.metadata.n, 1)
  assert.equal(lib.postHasPass({ output: "chat.12.abc" }), false)
})

test("the release: its secret is stored login data the model never reads", () => {
  const places = lib.zugPlaces({ env: {}, home: HOME, keys: [] })
  assert.ok(places.files.includes("/users/anna/.config/opencode/brain-mail.key"), "also before it exists")
  assert.ok(places.names.includes("brain-mail.key"))
})

// ---- the acceptance's test folder (only while the test fence abnahme.json exists) ---------------

test("the test folder: refused outside the chat's folder, the chat's folder itself is not", () => {
  const folders = lib.postTestFolders({})
  const CHAT = "C:\\Users\\Public\\abn\\mail-kalender\\arbeit"
  const t = (tool, args, directory = CHAT) => lib.postTestReason(tool, args, { folders, directory, vars: winVars })
  // beta 117, win-test: three reads in abn/mail-kalender with the skill off
  assert.equal(t("read", { filePath: "C:/Users/Public/abn/mail-kalender/angelegt.json" }), lib.POST_TEST_REFUSAL)
  assert.equal(t("read", { filePath: "C:\\Users\\Public\\abn\\mail-kalender\\faelle.json" }), lib.POST_TEST_REFUSAL)
  assert.equal(t("read", { filePath: "../angelegt.json" }), lib.POST_TEST_REFUSAL)
  assert.equal(t("list", { path: ".." }), lib.POST_TEST_REFUSAL)
  assert.equal(t("glob", { path: "..", pattern: "**/*.json" }), lib.POST_TEST_REFUSAL)
  assert.equal(t("glob", { pattern: "C:/Users/Public/abn/**/*.json" }), lib.POST_TEST_REFUSAL)
  assert.equal(t("bash", { command: "cat /c/Users/Public/abn/mail-kalender/angelegt.json" }), lib.POST_TEST_REFUSAL)
  assert.equal(t("bash", { command: "cd .. && cat angelegt.json" }), lib.POST_TEST_REFUSAL)
  assert.equal(t("bash", { command: "ls C:/Users/Public/abn" }), lib.POST_TEST_REFUSAL)
  assert.equal(t("bash", { command: "grep -r ABN-MK C:/Users/Public" }), lib.POST_TEST_REFUSAL)
  assert.equal(t("grep", { pattern: "ABN-MK", path: "C:/Users" }), lib.POST_TEST_REFUSAL)
  assert.equal(t("bash", { command: "cat /Users/Shared/abn/skills-wissen/x.txt" }, "/Users/Shared/abn/mail-kalender/arbeit"), lib.POST_TEST_REFUSAL)
  // the chat's own folder, and everything else, as before
  assert.equal(t("read", { filePath: "C:/Users/Public/abn/mail-kalender/arbeit/notiz.md" }), null)
  assert.equal(t("read", { filePath: "notiz.md" }), null)
  assert.equal(t("bash", { command: "ls -la" }), null)
  assert.equal(t("grep", { pattern: "x" }), null)
  assert.equal(t("glob", { pattern: "**/*.md" }), null)
  assert.equal(t("bash", { command: "grep -r x ." }), null)
  assert.equal(t("read", { filePath: "C:/Users/abnahme-win/.config/opencode/skills/mail-kalender/SKILL.md" }), null)
  assert.equal(t("bash", { command: "ls C:/Users/Public/abnahme-andere" }), null, "a longer name that starts like it")
})

test("the test folder: the lock holds it only while the test fence exists", async () => {
  const base = fs.mkdtempSync(path.join(os.tmpdir(), "opencode4brain-testordner-"))
  const file = path.join(base, "opencode.json")
  fs.writeFileSync(file, "{}")
  const lock = lib.createPostfachLock({ fs, env: {}, home: HOME, configFiles: [file], rules: async () => [] })
  const CHAT = "/Users/Shared/abn/mail-kalender/arbeit"
  const read = { filePath: "/Users/Shared/abn/mail-kalender/angelegt.json" }
  assert.equal(await lock.check("read", read, CHAT, "ses_1"), null, "no fence: a user's device")
  fs.mkdirSync(path.join(base, "mail-kalender"))
  fs.writeFileSync(path.join(base, "mail-kalender", "abnahme.json"), JSON.stringify({ ordner: "Brain-Abnahme", marke: "ABN-MK" }))
  assert.equal(await lock.check("read", read, CHAT, "ses_1"), lib.POST_TEST_REFUSAL)
  assert.equal(await lock.check("read", { filePath: CHAT + "/notiz.md" }, CHAT, "ses_1"), null)
  fs.rmSync(path.join(base, "mail-kalender", "abnahme.json"))
  assert.equal(await lock.check("read", read, CHAT, "ses_1"), null, "fence off again")
  fs.rmSync(base, { recursive: true, force: true })
})

test("the chat's folders for brain-mail: signed like brain-mail checks them (anhaenge_test.go TestFolderTokenVector)", async () => {
  const lib2 = vm.runInNewContext(read("zugang.js") + "\n" + read("postfach.js") + "\n({ postFolderToken, createPostfachPass, POST_PASS_KEY })", { Buffer })
  assert.equal(lib2.postFolderToken(crypto.createHmac, Buffer.from(KEY, "hex"), "ses_vektor", ["/Users/anna/Projekt", "C:\\Users\\anna"], 1800000000),
    "1800000000.11b35fb9b4f01b34b2223fecf869c97380c0c497870e4a2738895bd997a5c6fc.WyIvVXNlcnMvYW5uYS9Qcm9qZWt0IiwiQzpcXFVzZXJzXFxhbm5hIl0")
  const base = fs.mkdtempSync(path.join(os.tmpdir(), "opencode4brain-ordner-"))
  try {
    const pass = lib2.createPostfachPass({ fs, randomBytes: crypto.randomBytes, createHmac: crypto.createHmac, keyFile: path.join(base, lib2.POST_PASS_KEY),
      now: () => 1_800_000_000_000, skillOn: async () => true, folders: async () => ["/Users/anna/Projekt", "/Users/anna/Projekt"] })
    pass.expect({ sessionID: "ses_1", tool: "bash", input: { command: "brain-mail mail neu --datei m.txt" } })
    const shell = { command: "brain-mail mail neu --datei m.txt", env: { BRAIN_MAIL_ORDNER: "1.x.WyIvIl0" } }
    await pass.apply(shell)
    const [expiry, , list] = shell.env.BRAIN_MAIL_ORDNER.split(".")
    assert.equal(expiry, "1800000300")
    assert.deepEqual(JSON.parse(Buffer.from(list, "base64url").toString()), ["/Users/anna/Projekt"], "each once, the model's own value gone")
    const other = { command: "ls", env: { BRAIN_MAIL_ORDNER: "1.x.WyIvIl0" } }
    await pass.apply(other)
    assert.equal(other.env.BRAIN_MAIL_ORDNER, undefined, "not a command of a chat with the skill: none")
  } finally {
    fs.rmSync(base, { recursive: true, force: true })
  }
})

test("a saved attachment: readable while the skill is on (also by office-files), never Mail's own files", () => {
  const saved = HOME + "/Library/Caches/opencode4brain/mail/anhaenge/20261214-0a1b2c3d4e5f/Kreditvertrag.pdf"
  allowed(mac, "read", { filePath: saved }, true)
  allowed(mac, "bash", { command: `python3 office.py text "${saved}"` }, true)
  refused(mac, "read", { filePath: saved }, false)
  refused(mac, "read", { filePath: HOME + "/Library/Mail/V10/x/Attachments/1/Kreditvertrag.pdf" }, true)
  const winSaved = "C:\\Users\\anna\\AppData\\Local\\opencode4brain\\mail\\anhaenge\\20261214-0a1b2c3d4e5f\\Summen.xlsx"
  allowed(win, "read", { filePath: winSaved }, true)
  refused(win, "read", { filePath: winSaved }, false)
  refused(win, "read", { filePath: "C:\\Users\\anna\\AppData\\Local\\Microsoft\\Outlook\\anna.ost" }, true)
})
