#!/usr/bin/env node
// Probe of opencode-konnektoren against a real opencode (2.4.4 on 06.12.2026), to repeat after
// every opencode update:
//
//   node konnektoren/dev/probe.mjs <empty scratch folder>
//
// Starts an opencode service of its own (own configuration and data: XDG_* in the scratch
// folder, port 18975), the model stand-in and the test connector from
// tools/konnektoren_vorpruefung/, loads this plugin there, and runs the terminal half's /skills
// and /konnektoren (the built tui.js, with a stand-in for the terminal's dialog and opencode's
// client talking to that service). It then shows that (a) the session's rules are what the
// contract says and (b) system text, tools and every earlier message are the same before and
// after switching. Nothing of the user's is read or changed; everything started is stopped.
// Every line starts with OK, ANDERS or INFO; ANDERS means: not as measured, look into it.
import { spawn } from "node:child_process"
import crypto from "node:crypto"
import fs from "node:fs"
import path from "node:path"
import { fileURLToPath, pathToFileURL } from "node:url"

const here = path.dirname(fileURLToPath(import.meta.url))
const plugin = path.dirname(here)
const repo = path.dirname(plugin)
const tools = path.join(repo, "tools", "konnektoren_vorpruefung")
const PORT = 18975, P_MOCK = 18976
const U = `http://127.0.0.1:${PORT}`
const AUTH = "Basic " + Buffer.from("opencode:probe").toString("base64")
const S = path.resolve(process.argv[2] || "")
if (!process.argv[2]) { console.error("usage: node konnektoren/dev/probe.mjs <empty scratch folder>"); process.exit(2) }

let anders = 0
const say = (ok, text, detail) => {
  if (ok === false) anders++
  console.log((ok === null ? "INFO  " : ok ? "OK    " : "ANDERS") + " " + text + (detail !== undefined ? "  | " + String(typeof detail === "string" ? detail : JSON.stringify(detail)).slice(0, 400) : ""))
}
const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms))
const procs = []
function start(command, args, env, log, cwd) {
  const out = fs.openSync(log, "w")
  const child = spawn(command, args, { env, cwd, stdio: ["ignore", out, out], detached: true })
  procs.push(child)
  return child
}
function stopAll() {
  for (const child of procs) { try { process.kill(-child.pid, "SIGTERM") } catch {} }
}
async function call(method, route, body) {
  const response = await fetch(U + route, { method, headers: { Authorization: AUTH, "content-type": "application/json" }, body: body === undefined ? undefined : JSON.stringify(body) })
  const text = await response.text()
  let data = null
  try { data = text ? JSON.parse(text) : null } catch { data = text }
  return { status: response.status, data }
}
const hash = (value) => crypto.createHash("sha256").update(JSON.stringify(value)).digest("hex").slice(0, 10)

// opencode's own client when a copy is at hand (the one the terminal hands a plugin as
// ctx.client), else the same four routes by hand.
async function makeClient(sent) {
  const fetchLogged = async (input, init) => {
    const request = input instanceof Request ? input : new Request(input, init)
    sent.push(request.method + " " + new URL(request.url).pathname + new URL(request.url).search)
    return fetch(request)
  }
  const candidates = [process.env.OPENCODE_CLIENT, path.join(repo, "wiki", "node_modules", "@opencode", "client"),
    path.join(repo.split(`${path.sep}.claude${path.sep}`)[0], "wiki", "node_modules", "@opencode", "client")].filter(Boolean)
  for (const folder of candidates) {
    const entry = path.join(folder, "dist", "promise", "index.js")
    if (!fs.existsSync(entry)) continue
    try {
      const { OpenCode } = await import(pathToFileURL(entry).href)
      const version = JSON.parse(fs.readFileSync(path.join(folder, "package.json"), "utf8")).version
      return { client: OpenCode.make({ baseUrl: U, headers: { Authorization: AUTH }, fetch: fetchLogged }), name: "@opencode/client " + version }
    } catch {}
  }
  const get = async (method, route, body) => {
    sent.push(method + " " + route)
    const answer = await call(method, route, body)
    if (answer.status >= 300) throw new Error(method + " " + route + " → " + answer.status)
    return answer.data
  }
  const query = (input) => (input && input.location && input.location.directory ? "?directory=" + encodeURIComponent(input.location.directory) : "")
  return { name: "eigene HTTP-Aufrufe", client: {
    session: {
      get: async ({ sessionID }) => (await get("GET", "/api/session/" + sessionID)).data,
      update: async ({ sessionID, ...body }) => { await get("PATCH", "/api/session/" + sessionID, body) },
      list: async ({ parentID, limit }) => get("GET", `/api/session?parentID=${encodeURIComponent(parentID)}&limit=${limit}`),
    },
    skill: { list: async (input) => get("GET", "/api/skill" + query(input)) },
    mcp: { list: async (input) => get("GET", "/api/mcp" + query(input)) },
  } }
}

async function main() {
  const cfg = path.join(S, "cfg", "opencode")
  for (const folder of ["llm", "work", path.join("cfg", "opencode", "skills")]) fs.mkdirSync(path.join(S, folder), { recursive: true })
  for (const file of fs.readdirSync(path.join(S, "llm"))) fs.rmSync(path.join(S, "llm", file))
  // Two skills: one of the user's own (level „ask“) and one that carries our marker („always“).
  fs.cpSync(path.join(tools, "skills", "probe-skill"), path.join(cfg, "skills", "probe-skill"), { recursive: true })
  fs.mkdirSync(path.join(cfg, "skills", "office-files"), { recursive: true })
  fs.writeFileSync(path.join(cfg, "skills", "office-files", "SKILL.md"), "---\nname: office-files\ndescription: Stand-in for the probe. Use when the user asks for the word BUEROPROBE.\n---\n\n# Stand-in\n\nAnswer with BUEROPROBE.\n")
  fs.writeFileSync(path.join(cfg, "skills", "office-files", ".opencode4brain-version"), "0.0.0-probe\n")
  fs.writeFileSync(path.join(cfg, "brain-faehigkeiten.json"), JSON.stringify({ skills: {}, connectors: { probe: "always" }, connector_info: { probe: { title: "Probe-Konnektor" } } }, null, 2))
  const config = {
    $schema: "https://opencode.ai/config.json",
    plugins: [plugin],
    model: "probe/mock",
    enabled_providers: ["probe"],
    provider: { probe: { npm: "@ai-sdk/openai-compatible", name: "Attrappe", options: { baseURL: `http://127.0.0.1:${P_MOCK}/v1`, apiKey: "x" },
      models: { mock: { name: "Mock", limit: { context: 100000, output: 8000 } } } } },
    mcp: { probe: { type: "local", command: ["python3", path.join(tools, "probe_mcp.py")], environment: { PROBE_MCP_LOG: path.join(S, "mcp-probe.log") }, enabled: true } },
  }
  fs.writeFileSync(path.join(cfg, "opencode.json"), JSON.stringify(config, null, 2))
  JSON.parse(fs.readFileSync(path.join(cfg, "opencode.json"), "utf8"))
  const env = { ...process.env, OPENCODE_DISABLE_CLAUDE_CODE: "1", OPENCODE_SERVER_PASSWORD: "probe",
    XDG_CONFIG_HOME: path.join(S, "cfg"), XDG_DATA_HOME: path.join(S, "data"), XDG_STATE_HOME: path.join(S, "state"), XDG_CACHE_HOME: path.join(S, "cache") }

  // Never talk to somebody else's service: both ports must be free before anything starts.
  for (const port of [PORT, P_MOCK]) {
    let taken = false
    try { await fetch(`http://127.0.0.1:${port}/`, { signal: AbortSignal.timeout(1500) }); taken = true } catch (error) { taken = !/ECONNREFUSED/.test(String(error && error.cause && (error.cause.code || error.cause.message))) }
    if (taken) throw new Error(`Port ${port} ist belegt – die Probe startet nichts.`)
  }
  start("python3", [path.join(tools, "mock_llm.py"), String(P_MOCK), path.join(S, "llm")], env, path.join(S, "mock.log"))
  const service = start("opencode", ["serve", "--port", String(PORT)], env, path.join(S, "serve.log"), path.join(S, "work"))
  let up = false
  for (let i = 0; i < 60 && !up; i++) {
    await sleep(500)
    try { up = (await call("GET", "/api/mcp")).status === 200 } catch {}
  }
  if (!up || service.exitCode !== null) throw new Error("der eigene opencode-Dienst antwortet nicht (siehe " + path.join(S, "serve.log") + ")")
  for (let i = 0; i < 40; i++) {
    const servers = (await call("GET", "/api/mcp")).data.data
    if (servers.some((server) => server.name === "probe" && server.status.status === "connected")) break
    await sleep(500)
  }

  console.log("== 1 Plugin geladen")
  // `opencode plugin list` is not used: it wants the managed service, which is the user's.
  const listed = await call("GET", "/api/plugin")
  const own = ((listed.data && listed.data.data) || []).find((entry) => /konnektoren/.test(JSON.stringify(entry)))
  say(Boolean(own) && Boolean(own.state) && own.state.status === "active", "der eigene Dienst führt das Plugin als geladen (GET /api/plugin)", own)

  const reqs = () => fs.readdirSync(path.join(S, "llm")).filter((name) => name.startsWith("req-")).sort()
  const session = async (extra) => {
    const answer = await call("POST", "/api/session", { title: "probe", model: { providerID: "probe", id: "mock" }, ...(extra || {}) })
    if (answer.status !== 200) throw new Error("session.create → " + answer.status + " " + JSON.stringify(answer.data))
    return answer.data.data.id
  }
  // One turn; answers the request the model got for it (without side requests such as the title).
  const prompt = async (sid, text) => {
    const before = new Set(reqs())
    await call("POST", `/api/session/${sid}/prompt`, { text })
    await call("POST", `/api/experimental/session/${sid}/wait`, {})
    const fresh = reqs().filter((name) => !before.has(name)).map((name) => JSON.parse(fs.readFileSync(path.join(S, "llm", name), "utf8")))
    return fresh.filter((request) => (request.tools || []).length > 3).pop()
  }
  const rules = async (sid) => (await call("GET", "/api/session/" + sid)).data.data.permissions || []
  const effect = async (sid, action, resource) => (await call("POST", `/api/session/${sid}/permission`, { action, resources: [resource] })).data.data
  const system = (request) => JSON.stringify(request.messages.filter((message) => message.role === "system"))
  // Is request a (tools and every message) unchanged the start of request b?
  const stable = (a, b) => hash(a.tools) === hash(b.tools) && a.messages.every((message, index) => hash(message) === hash(b.messages[index]))
  const appended = (a, b) => b.messages.slice(a.messages.length).filter((message) => message.role === "user").map((message) => JSON.stringify(message.content)).join(" ")

  // The terminal half as built, with opencode's client and a dialog that answers by script.
  const sent = []
  const { client, name: clientName } = await makeClient(sent)
  say(null, "Client für die Befehle: " + clientName)
  const { default: tui } = await import(pathToFileURL(path.join(plugin, "tui.js")).href)
  process.env.XDG_CONFIG_HOME = env.XDG_CONFIG_HOME   // where the terminal half looks for the levels file
  let route = { type: "home" }
  let commands = []
  const dialogs = []
  const toasts = []
  const script = []
  tui.setup({
    client,
    data: { session: { family: () => [] } },
    keymap: { layer: (make) => { commands = make().commands } },
    ui: { router: { current: () => route }, toast: { show: (toast) => toasts.push(toast) },
      dialog: { clear: () => {}, select: async (options) => { dialogs.push(options); const step = script.shift(); return step ? step(options) : undefined } } },
  })
  // Runs /name in the chat: picks the given entry (or presses ctrl+r), then closes the list.
  const command = async (sid, name, pick) => {
    route = { type: "session", sessionID: sid }
    const from = dialogs.length
    const wanted = pick === undefined ? 1 : 2
    if (pick === "reset") script.push((options) => { options.actions.find((action) => action.title === "Zurücksetzen").onTrigger() })
    else if (pick !== undefined) script.push(() => pick)
    script.push(() => undefined)
    commands.find((entry) => entry.slash.name === name).run()
    for (let i = 0; i < 200 && dialogs.length < from + wanted; i++) await sleep(50)
    await sleep(100)
    if (dialogs.length < from + wanted) throw new Error("/" + name + " hat nicht geantwortet: " + JSON.stringify(toasts))
    return dialogs.slice(from).map((dialog) => dialog.options.map((option) => `${option.category}: ${option.title}${option.description ? " (" + option.description + ")" : ""}`))
  }
  const same = (a, b) => JSON.stringify(a) === JSON.stringify(b)
  const DENY_SKILL = { action: "skill", resource: "office-files", effect: "deny" }
  const ALLOW_SKILL = { action: "skill", resource: "probe-skill", effect: "allow" }
  const DENY_CONNECTOR = { action: "probe_*", resource: "*", effect: "deny" }
  const FOREIGN = { action: "question", resource: "*", effect: "deny" }

  say(null, "Skills laut opencode: " + (await call("GET", "/api/skill")).data.data.map((skill) => skill.id + " ← " + skill.path).join(" · "))
  console.log("== 2 Was die Befehle zeigen")
  const sid = await session({ permissions: [FOREIGN] })
  const filler = "Bitte merke dir diesen Text. ".repeat(200)
  const n1 = await prompt(sid, "N1 " + filler)
  const n2 = await prompt(sid, "N2 hallo")
  say(Boolean(n1 && n2) && stable(n1, n2), "ohne Umschalten: N1 ist unverändert der Anfang von N2")
  const [skillsBefore] = await command(sid, "skills", undefined)
  say(same(skillsBefore, ["Dabei: Office-Dateien", "Nicht dabei: probe-skill"]), "/skills: ausgelieferter Skill „Dabei“ mit Anzeigenamen, eigener Skill „Nicht dabei“", skillsBefore)
  const [connectorsBefore] = await command(sid, "konnektoren", undefined)
  say(same(connectorsBefore, ["Dabei: Probe-Konnektor"]), "/konnektoren: Test-Konnektor mit Anzeigenamen aus brain-faehigkeiten.json, Stufe „Immer dabei“", connectorsBefore)
  say(same(await rules(sid), [FOREIGN]), "Ansehen allein schreibt nichts", await rules(sid))

  console.log("== 3 Skill abschalten (Stufe „Immer dabei“ → deny) und zurück")
  const [, skillsOff] = await command(sid, "skills", "office-files")
  say(same(await rules(sid), [FOREIGN, DENY_SKILL]), "(a) Regeln der Sitzung: fremde Regel behalten, eigene deny-Regel angehängt", await rules(sid))
  say(skillsOff.includes("Nicht dabei: Office-Dateien"), "das Fenster zeigt den Skill danach unter „Nicht dabei“", skillsOff)
  say((await effect(sid, "skill", "office-files")).effect === "deny", "opencode wertet die Regel aus: skill/office-files → deny")
  const n3 = await prompt(sid, "N3 weiter")
  say(stable(n2, n3), "(b) tools und alle bisherigen Nachrichten von N2 sind unverändert der Anfang von N3")
  say(system(n2) === system(n3), "(b) Systemtext vor und nach dem Abschalten Zeichen für Zeichen gleich", "sha " + hash(system(n2)) + " = " + hash(system(n3)))
  say(/system-update/.test(appended(n2, n3)) && /office-files/.test(appended(n2, n3)), "opencode hängt selbst die Mitteilung an (<system-update> … office-files)", appended(n2, n3).slice(0, 260))
  await command(sid, "skills", "office-files")
  say(same(await rules(sid), [FOREIGN]), "(a) zurückgeschaltet: eigene Regel entfernt, nur die fremde bleibt", await rules(sid))
  say((await effect(sid, "skill", "office-files")).effect !== "deny", "skill/office-files ist nicht mehr gesperrt", await effect(sid, "skill", "office-files"))
  const n4 = await prompt(sid, "N4 weiter")
  say(stable(n3, n4) && system(n3) === system(n4), "(b) nach dem Zurückschalten: Anfang und Systemtext unverändert", "sha " + hash(system(n4)))

  console.log("== 4 Skill zuschalten (Stufe „Auf Anfrage“ → allow) und zurück")
  await command(sid, "skills", "probe-skill")
  say(same(await rules(sid), [FOREIGN, ALLOW_SKILL]), "(a) Regeln der Sitzung: allow für skill/probe-skill", await rules(sid))
  const n5 = await prompt(sid, "N5 weiter")
  say(stable(n4, n5) && system(n4) === system(n5), "(b) Anfang und Systemtext unverändert")
  await command(sid, "skills", "reset")
  say(same(await rules(sid), [FOREIGN]), "(a) „Zurücksetzen“ entfernt die eigene Regel, die fremde bleibt", await rules(sid))
  const n6 = await prompt(sid, "N6 weiter")
  say(stable(n5, n6) && system(n5) === system(n6), "(b) nach „Zurücksetzen“: Anfang und Systemtext unverändert")

  console.log("== 5 Test-Konnektor abschalten und zurück, mit Unteragent")
  const kid = await session({ parentID: sid })
  const echo = 'CALL execute {"code":"return await tools.probe.probe_echo({text:\'hallo\'})"}'
  const n7 = await prompt(sid, "N7 " + echo)
  say(/hallo/.test(JSON.stringify(n7.messages[n7.messages.length - 1].content)), "vorher: der Konnektor antwortet im Chat", JSON.stringify(n7.messages[n7.messages.length - 1].content).slice(0, 160))
  const [, connectorsOff] = await command(sid, "konnektoren", "probe")
  say(same(await rules(sid), [FOREIGN, DENY_CONNECTOR]), "(a) Regeln der Sitzung: deny für probe_*", await rules(sid))
  say(same(await rules(kid), [FOREIGN, DENY_CONNECTOR]), "(a) dieselbe Regel an der Sitzung des Unteragenten (parentID = dieser Chat), seine übrigen Regeln bleiben", await rules(kid))
  say(same(connectorsOff, ["Nicht dabei: Probe-Konnektor"]), "das Fenster zeigt ihn unter „Nicht dabei“", connectorsOff)
  say((await effect(sid, "probe_probe_echo", "*")).effect === "deny", "opencode wertet die Regel aus: probe_probe_echo → deny")
  const n8 = await prompt(sid, "N8 " + echo)
  say(stable(n7, n8) && system(n7) === system(n8), "(b) tools, Systemtext und alle bisherigen Nachrichten unverändert", "sha " + hash(system(n7)) + " = " + hash(system(n8)))
  say(/system-update/.test(appended(n7, n8)) && /probe/.test(appended(n7, n8)), "opencode hängt die Mitteilung an (Konnektor nicht mehr verfügbar)", appended(n7, n8).slice(0, 260))
  say(/Unknown tool|not available|denied/i.test(JSON.stringify(n8.messages[n8.messages.length - 1].content)), "ein Aufruf trotz Abschalten wird abgelehnt", JSON.stringify(n8.messages[n8.messages.length - 1].content).slice(0, 200))
  // From the subagent's chat: the chat is the root session.
  await command(kid, "konnektoren", "probe")
  say(same(await rules(sid), [FOREIGN]) && same(await rules(kid), [FOREIGN]), "(a) zurückgeschaltet aus dem Chat des Unteragenten: Regel an beiden Sitzungen entfernt", [await rules(sid), await rules(kid)])
  const n9 = await prompt(sid, "N9 " + echo)
  say(stable(n8, n9) && system(n8) === system(n9), "(b) nach dem Zurückschalten: Anfang und Systemtext unverändert")
  say(/hallo/.test(JSON.stringify(n9.messages[n9.messages.length - 1].content)), "der Konnektor antwortet wieder", JSON.stringify(n9.messages[n9.messages.length - 1].content).slice(0, 160))
  say(system(n1) === system(n9), "Systemtext der ersten und der letzten Anfrage des Chats gleich", "sha " + hash(system(n1)) + " = " + hash(system(n9)))

  console.log("== 6 Womit das Plugin opencode anspricht")
  say(null, "Aufrufe (ohne Wiederholungen): " + [...new Set(sent.map((line) => line.replace(/ses_[A-Za-z0-9]+/g, "<id>")))].join(" · "))
  say(toasts.length === 0, "keine Fehlermeldung in den Befehlen", toasts)
}

let failed = false
try {
  await main()
} catch (error) {
  failed = true
  console.log("ANDERS abgebrochen: " + ((error && error.stack) || error))
} finally {
  stopAll()
  await sleep(1500)
  for (const child of procs) { try { process.kill(-child.pid, "SIGKILL") } catch {} }
}
console.log(anders || failed ? `\n${anders} Punkt(e) ANDERS${failed ? ", abgebrochen" : ""}.` : "\nAlles OK.")
process.exit(anders || failed ? 1 : 0)
