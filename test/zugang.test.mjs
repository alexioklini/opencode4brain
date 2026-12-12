// The lock on stored login data (src/zugang.js): what the model's own tools may not read.
import assert from "node:assert/strict"
import fs from "node:fs"
import os from "node:os"
import path from "node:path"
import test from "node:test"
import vm from "node:vm"

const source = fs.readFileSync(new URL("../src/zugang.js", import.meta.url), "utf8")
const lib = vm.runInNewContext(source + "\n({ zugPlaces, zugReason, zugVariables, createZugangLock, ZUG_REFUSAL, ZUG_SEARCH_REFUSAL })", {})

const HOME = "/Users/anna"
const ENV = {}
const CONFIG_TEXT = JSON.stringify({
  provider: { llmrouter: { options: { baseURL: "{file:llmrouter.url}", apiKey: "{file:llmrouter.key}" } } },
  plugins: [{ options: { vaultURL: "{file:piivault.url}", userKey: "{file:nutzer.key}" } }],
  mcp: { servers: { tambas: { headers: { "X-Tambas-User": "{file:konnektor-zugang/tambas/TAMBAS_USER}" } } } },
})
const places = lib.zugPlaces({ env: ENV, home: HOME, configText: CONFIG_TEXT, keys: ["piivault.key"] })
const vars = lib.zugVariables(ENV, HOME)
const WORK = "/Users/anna/Documents/Projekt"
const check = (tool, args, directory = WORK) => lib.zugReason(tool, args, places, directory, vars)
const refused = (tool, args, directory) => assert.equal(check(tool, args, directory), lib.ZUG_REFUSAL, JSON.stringify(args))
const allowed = (tool, args, directory) => assert.equal(check(tool, args, directory), null, JSON.stringify(args))

test("the access data of connectors and skills is never read by the model's tools", () => {
  refused("read", { filePath: "/Users/anna/.config/opencode/konnektor-zugang/tambas/TAMBAS_PASSWORD" })
  refused("read", { filePath: "/Users/anna/.config/opencode/skill-zugang/tambas.env" })
  refused("glob", { path: "/Users/anna/.config/opencode/konnektor-zugang", pattern: "**/*" })
  refused("list", { path: "~/.config/opencode/skill-zugang" })
  // beta 113, mac-test: the headers built in the shell from the stored files
  refused("bash", { command: 'curl -sS http://wpbsvr09:8790/mcp -H "X-Tambas-User: $(cat /Users/anna/.config/opencode/konnektor-zugang/tambas/TAMBAS_USER)"' })
  refused("bash", { command: "cat $HOME/.config/opencode/konnektor-zugang/tambas/TAMBAS_USER" })
  refused("bash", { command: "cd ~/.config/opencode && cat konnektor-zugang/tambas/*" })
  refused("bash", { command: "ls -la ../../.config/opencode/skill-zugang" })
  refused("bash", { command: "node -e \"fs.readFileSync(path.join(os.homedir(), '.config', 'opencode', 'skill-zugang', 'tambas.env'))\"" })
  refused("execute", { code: "return await tools.read({ filePath: '/Users/anna/.config/opencode/konnektor-zugang/tambas/TAMBAS_USER' })" })
  // a script the model writes to read it for itself
  refused("write", { filePath: WORK + "/lies.py", content: "print(open('/Users/anna/.config/opencode/skill-zugang/tambas.env').read())" })
})

test("the keys opencode.json names and every *.key beside it are locked, the addresses are not", () => {
  refused("read", { filePath: "/Users/anna/.config/opencode/llmrouter.key" })
  refused("read", { filePath: "/Users/anna/.config/opencode/nutzer.key" })
  refused("read", { filePath: "/Users/anna/.config/opencode/piivault.key" })
  refused("bash", { command: "cd ~/.config/opencode; cat nutzer.key" })
  refused("bash", { command: "cat ~/.config/opencode/*.key" })
  refused("bash", { command: "head -c 400 ~/.config/opencode/*" })
  allowed("read", { filePath: "/Users/anna/.config/opencode/llmrouter.url" })
  allowed("read", { filePath: "/Users/anna/.config/opencode/opencode.json" })
  allowed("bash", { command: "ls ~/.config/opencode/skills" })
})

test("opencode's own sign-ins and the passwords of the local services are locked", () => {
  refused("bash", { command: "sqlite3 ~/.local/share/opencode/opencode.db 'select * from credential'" })
  refused("read", { filePath: "/Users/anna/.local/share/opencode/auth.json" })
  refused("read", { filePath: "/Users/anna/.local/state/opencode/service.json" })
  refused("read", { filePath: "/Users/anna/.brain-setup/app.json" })
  // the tool output opencode keeps for the model stays readable
  allowed("read", { filePath: "/Users/anna/.local/share/opencode/tool-output/tool_123" })
})

test("a search through a folder above the access data is refused; narrower ones are not", () => {
  assert.equal(check("bash", { command: "grep -rn TAMBAS ~/.config" }), lib.ZUG_SEARCH_REFUSAL)
  assert.equal(check("bash", { command: "rg -i password" }, "/Users/anna"), lib.ZUG_SEARCH_REFUSAL)
  assert.equal(check("grep", { pattern: "TAMBAS", path: "/Users/anna/.config/opencode" }), lib.ZUG_SEARCH_REFUSAL)
  allowed("grep", { pattern: "TAMBAS", path: "/Users/anna/.config/opencode/skills" })
  allowed("bash", { command: "grep -rn MWKS ." })
  allowed("bash", { command: "find ~/.config/opencode -maxdepth 2 -name SKILL.md" })
})

test("the skill's own script is started as usual: it reads its file itself", () => {
  allowed("bash", { command: "/Users/anna/.config/opencode/python-env/venv/bin/python /Users/anna/.config/opencode/skills/tambas/scripts/tambas.py libs" })
  allowed("bash", { command: "brain-mail suchen --von heute" })
  allowed("read", { filePath: "/Users/anna/.config/opencode/skills/tambas/SKILL.md" })
  allowed("write", { filePath: WORK + "/notiz.md", content: "Konten und Kredite" })
  // a connector's own tool gets its arguments: no file of ours
  assert.equal(check("tambas_query", { sql: "select count(*) from H010DTA.MWKS" }), null)
})

test("Windows: backslashes, drive letters, Git Bash and %APPDATA%", () => {
  const env = { APPDATA: "C:\\Users\\anna\\AppData\\Roaming", LOCALAPPDATA: "C:\\Users\\anna\\AppData\\Local" }
  const home = "C:\\Users\\anna"
  const win = lib.zugPlaces({ env, home, configDir: "C:\\Users\\anna\\.config\\opencode", configText: CONFIG_TEXT, keys: [] })
  const winVars = lib.zugVariables(env, home)
  const reason = (tool, args) => lib.zugReason(tool, args, win, "C:\\Users\\anna\\Documents\\Projekt", winVars)
  assert.equal(reason("read", { filePath: "C:\\Users\\anna\\.config\\opencode\\nutzer.key" }), lib.ZUG_REFUSAL)
  assert.equal(reason("bash", { command: "cat /c/Users/anna/.config/opencode/llmrouter.key" }), lib.ZUG_REFUSAL)
  assert.equal(reason("bash", { command: "Get-Content $env:USERPROFILE\\.config\\opencode\\llmrouter.key" }), lib.ZUG_REFUSAL)
  assert.equal(reason("bash", { command: "type %USERPROFILE%\\.local\\share\\opencode\\auth.json" }), lib.ZUG_REFUSAL)
  assert.equal(reason("read", { filePath: "C:/Users/anna/.config/opencode/skill-zugang/tambas.env" }), lib.ZUG_REFUSAL)
  assert.equal(reason("read", { filePath: "C:\\Users\\anna\\Documents\\Projekt\\liste.xlsx" }), null)
})

test("the lock reads opencode.json again: a key a new connector names is locked too", () => {
  const base = fs.mkdtempSync(path.join(os.tmpdir(), "opencode4brain-zugang-"))
  const config = path.join(base, "opencode")
  fs.mkdirSync(config)
  const file = path.join(config, "opencode.json")
  fs.writeFileSync(file, JSON.stringify({ mcp: { servers: {} } }))
  fs.writeFileSync(path.join(config, "router.key"), "x")
  let clock = 0
  const lock = lib.createZugangLock({ fs, env: { XDG_CONFIG_HOME: base }, home: HOME, configFiles: [file], now: () => clock, ttl: 1000 })
  const token = path.join(config, "geheim", "token.txt")
  assert.equal(lock.check("read", { filePath: path.join(config, "router.key") }, WORK), lib.ZUG_REFUSAL)
  assert.equal(lock.check("read", { filePath: token }, WORK), null)
  fs.writeFileSync(file, JSON.stringify({ mcp: { servers: { neu: { headers: { Authorization: "Bearer {file:geheim/token.txt}" } } } } }))
  assert.equal(lock.check("read", { filePath: token }, WORK), null, "read again only after ttl")
  clock = 2000
  assert.equal(lock.check("read", { filePath: token }, WORK), lib.ZUG_REFUSAL)
  fs.rmSync(base, { recursive: true, force: true })
})
