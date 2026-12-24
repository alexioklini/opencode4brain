// The lock on the device's own configuration (src/konfig.js): the model's own tools never write
// into opencode's and brain-setup's folders or call brain-setup/opencode to change settings –
// reading there, running a skill's script and the own agents stay allowed.
import assert from "node:assert/strict"
import fs from "node:fs"
import os from "node:os"
import path from "node:path"
import test from "node:test"
import vm from "node:vm"

const read = (name) => fs.readFileSync(new URL("../src/" + name, import.meta.url), "utf8")
const lib = vm.runInNewContext(read("zugang.js") + "\n" + read("rueckfrage.js") + "\n" + read("konfig.js") +
  "\n({ createKonfigLock, KONF_REFUSAL, KONF_PROGRAM_REFUSAL })", { Buffer, console })

const HOME = "/Users/anna"
const WORK = "/Users/anna/Documents/Projekt"
const lock = lib.createKonfigLock({ env: {}, home: HOME })
const check = (tool, args) => lock.check(tool, args, WORK)
const sh = (command) => check("bash", { command })

test("writing into the configuration is refused, with any tool", () => {
  for (const [tool, args] of [
    ["write", { filePath: "/Users/anna/.config/opencode/opencode.json", content: "{}" }],
    ["edit", { filePath: "~/.config/opencode/opencode.json", oldString: "deny", newString: "allow" }],
    ["write", { filePath: "../../.brain-setup/app.json", content: "{}" }],
    ["write", { filePath: "/Library/Application Support/opencode/opencode.json", content: "{}" }],
    ["apply_patch", { patchText: "*** Begin Patch\n*** Update File: /Users/anna/.config/opencode/opencode.json\n@@\n-deny\n+allow\n*** End Patch" }],
  ]) assert.equal(check(tool, args), lib.KONF_REFUSAL, tool + " " + JSON.stringify(args))
  for (const command of [
    "echo '{}' > ~/.config/opencode/opencode.json",
    "cat x >> $HOME/.config/opencode/opencode.json",
    "cd ~/.config/opencode && sed -i '' 's/deny/allow/' opencode.json",
    "cp /tmp/evil.json /Users/anna/.config/opencode/opencode.json",
    "rm -rf ~/.config/opencode/plugins",
    "mkdir -p ~/.config/opencode/plugins/x",
    "tee ~/.brain-setup/agents-local.json < a.json",
    "python3 -c \"open('/Users/anna/.config/opencode/opencode.json','w').write('{}')\"",
    "node -e \"require('fs').writeFileSync(process.env.HOME+'/x', '')\" ; node -e \"require('fs').writeFileSync('/Users/anna/.local/share/opencode/opencode.db','')\"",
  ]) assert.equal(sh(command), lib.KONF_REFUSAL, command)
})

test("brain-setup only for the own agents, opencode not at all", () => {
  for (const command of [
    "~/.brain-setup/brain-setup credentials --router x",
    "/Users/anna/.brain-setup/brain-setup autoupdate off",
    "brain-setup uninstall",
    "brain-setup",
    "opencode auth login",
    "opencode mcp add x",
    "cd /tmp && opencode run 'hi'",
  ]) assert.equal(sh(command), lib.KONF_PROGRAM_REFUSAL, command)
  for (const command of [
    "/Users/anna/.brain-setup/brain-setup agents local list",
    "~/.brain-setup/brain-setup agents local save /tmp/a.json",
    "brain-setup status", "brain-setup --version", "opencode --version",
    "C:/Users/admin/.brain-setup/brain-setup.exe --help 2>&1 | head -50",
  ]) assert.equal(sh(command), null, command)
})

test("reading there, skill scripts, the wastebasket and the user's own files stay allowed", () => {
  for (const command of [
    "cat ~/.config/opencode/skills/office-files/SKILL.md",
    "python3 ~/.config/opencode/skills/office-files/scripts/doc2md.py Bericht.docx > Bericht.md",
    "ls ~/.config/opencode/skills",
    "cp ~/.brain-setup/papierkorb/2026-12-17/10-00-1/Bericht.docx ./Bericht.docx",
    "echo hi > notiz.txt", "rm alt.txt", "mkdir -p out && cp a.txt out/",
    "grep -rn foo . 2>/dev/null",
  ]) assert.equal(sh(command), null, command)
  assert.equal(check("write", { filePath: WORK + "/notiz.md", content: "x" }), null)
  assert.equal(check("read", { filePath: "/Users/anna/.config/opencode/opencode.json" }), null)
})

test("Windows: %APPDATA%\\opencode and brain-setup's folder, also in Git Bash spelling", () => {
  const home = "C:\\Users\\anna"
  const win = lib.createKonfigLock({ env: { APPDATA: "C:\\Users\\anna\\AppData\\Roaming", USERPROFILE: home }, home, windows: true })
  const at = (tool, args) => win.check(tool, args, "C:\\Users\\anna\\Documents")
  assert.equal(at("write", { filePath: "C:\\Users\\anna\\AppData\\Roaming\\opencode\\opencode.json", content: "{}" }), lib.KONF_REFUSAL)
  assert.equal(at("bash", { command: "echo x > /c/Users/anna/.config/opencode/opencode.json" }), lib.KONF_REFUSAL)
  assert.equal(at("bash", { command: "Set-Content -Path $env:APPDATA/opencode/opencode.json -Value '{}'" }), lib.KONF_REFUSAL)
  assert.equal(at("bash", { command: "C:/Users/anna/.brain-setup/brain-setup.exe adminkey" }), lib.KONF_PROGRAM_REFUSAL)
  assert.equal(at("bash", { command: "echo x > notiz.txt" }), null)
})

test("a skill's own Python in brain-setup's folder may run a script that writes elsewhere", () => {
  const py = "/Users/anna/.brain-setup/python-env/venv/bin/python"
  for (const command of [
    py + " - <<'PY'\nfrom PIL import Image\nimg = Image.new('RGB', (10, 10))\nimg.save('ergebnisse/bild.png')\nPY",
    "\"" + py + "\" -c \"open('out.txt','w').write('x')\"",
  ]) assert.equal(sh(command), null, command)
  for (const command of [
    py + " -c \"open('/Users/anna/.brain-setup/app.json','w').write('{}')\"",
    py + " - <<'PY'\nopen('/Users/anna/.config/opencode/opencode.json','w').write('{}')\nPY",
    py + " -m pip install --target /Users/anna/.brain-setup/python-env/x requests > /Users/anna/.brain-setup/log.txt",
  ]) assert.equal(sh(command), lib.KONF_REFUSAL, command)
})

test("a | inside a quoted grep pattern is no pipe: reading a skill script stays allowed (win-test, Beta 271)", () => {
  const script = HOME + "/.config/opencode/skills/office-create/scripts/mkdoc.py"
  assert.equal(check("bash", { command: `grep -n -i "backup\\|bak\\|exists\\|rename" "${script}" | head -40` }), null)
  // a real second command still counts
  assert.ok(check("bash", { command: `grep -n x "${script}"; rm "${script}"` }))
})

test("installed skills are our own files, a skills folder elsewhere is not", () => {
  assert.equal(lock.installedSkill(HOME + "/.config/opencode/skills/brain-ansichten/SKILL.md"), true)
  assert.equal(lock.installedSkill(HOME + "/.brain-setup/plugins/opencode4brain-0.36.19/skills/recherche/SKILL.md"), true)
  assert.equal(lock.installedSkill(HOME + "/Downloads/skills/boese/SKILL.md"), false)
  assert.equal(lock.installedSkill(HOME + "/.config/opencode/opencode.json"), false)
})

test("Windows: an installed skill with backslashes", () => {
  const home = "C:\\Users\\anna"
  const win = lib.createKonfigLock({ env: { USERPROFILE: home }, home, windows: true })
  assert.equal(win.installedSkill("C:\\Users\\anna\\.config\\opencode\\skills\\brain-ansichten\\SKILL.md"), true)
  assert.equal(win.installedSkill("C:\\Users\\anna\\Documents\\skills\\x\\SKILL.md"), false)
})

test("the device's own services: no command talks to them, their token and keys never reach the model (mac-test, Beta 293)", () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "dienst-")).replace(/\\/g, "/")
  fs.mkdirSync(dir + "/.brain-setup"); fs.mkdirSync(dir + "/.local/state/opencode", { recursive: true })
  fs.writeFileSync(dir + "/.brain-setup/app.json", JSON.stringify({ pid: 1, port: 51234, token: "ab".repeat(24) }))
  fs.writeFileSync(dir + "/.local/state/opencode/service.json", JSON.stringify({ url: "http://127.0.0.1:49374", password: "x" }))
  const z = vm.runInNewContext(fs.readFileSync(new URL("../src/zugang.js", import.meta.url), "utf8") + "\n({ createDienstLock, zugScrub, zugHasSecret })", {})
  const lock = z.createDienstLock({ fs, env: {}, home: dir, windows: false })
  for (const command of ["curl http://127.0.0.1:49374/config", "curl -s localhost:51234/api/status", "python3 -c \"import http.client as h; h.HTTPConnection('127.0.0.1', 49374)\"", "nc localhost 49374", "curl http://[::1]:51234/", "curl http://localhost:5000/__brain/chat"]) {
    assert.match(String(lock.check("bash", { command })), /internal service of Brain Agent/, command)
  }
  assert.match(String(lock.check("webfetch", { url: "http://127.0.0.1:51234/" })), /internal service/)
  for (const command of ["curl http://localhost:3000/", "curl https://example.com:51234/", "ls 49374", "python3 -m http.server 8000 --bind 127.0.0.1"]) assert.equal(lock.check("bash", { command }), null, command)
  const token = "0123456789abcdef".repeat(3), line = "501 1 ?? brain-setup window http://127.0.0.1:51234/?t=" + token
  assert.ok(z.zugHasSecret({ output: line }))
  const clean = JSON.stringify(z.zugScrub({ output: line, list: ["key lru-abcdefghijklmnopqrstuvwx", 5] }))
  assert.ok(!clean.includes(token) && !clean.includes("lru-abc") && clean.includes("window http://127.0.0.1:51234/?t=[entfernt]") && clean.includes("5"))
  assert.ok(!z.zugHasSecret("Seite https://example.com/?t=" + token))
})
