// The terminal half (dist/tui.js) against a stand-in for opencode's TUI and the PII service:
// the review and /pii with marking (Tab, alt+a), what is marked rated at once, whole columns;
// /wissen against a stand-in wiki.py.
import assert from "node:assert/strict"
import { execFileSync } from "node:child_process"
import { mkdirSync, mkdtempSync, readFileSync, writeFileSync } from "node:fs"
import os from "node:os"
import path from "node:path"
import { fileURLToPath } from "node:url"
import test from "node:test"
import vm from "node:vm"
import { EventEmitter } from "node:events"

const root = fileURLToPath(new URL("..", import.meta.url))
execFileSync("node", ["build.mjs"], { cwd: root, stdio: "ignore" })
const { default: plugin } = await import(new URL("../dist/tui.js?" + Date.now(), import.meta.url))

const REVIEW = { id: "r1", session_id: "ses_1", items: [
  { index: 1, entity_type: "PERSON", text: "Lukas Maier", context: "Bericht an Herrn Mag. Lukas Maier und", source: "Eingabe", masked: false },
  { index: 2, entity_type: "ORGANIZATION", text: "LoggerFactory", context: "das Modul LoggerFactory prüfen", source: "Werkzeug read", masked: false },
  { index: 3, entity_type: "PERSON", text: "Anna Berger", context: "", source: "", masked: true },
] }

function start({ findings = [], decisions = [] } = {}) {
  const calls = []
  const state = { findings, decisions }
  globalThis.fetch = async (url, init) => {
    const path = String(url).replace("http://vault", "")
    const body = init && init.body ? JSON.parse(init.body) : undefined
    calls.push({ method: init.method, path, body })
    let answer = {}
    if (path.endsWith("/attend")) answer = REVIEW
    else if (path.endsWith("/resolve")) answer = { status: "resolved" }
    else if (path.includes("/findings")) {
      const query = new URLSearchParams(path.split("?")[1] || "")
      const column = (finding) => finding.reason === "column"
      let list = state.findings
      answer = { values: list.length, open: list.filter((finding) => finding.rating === "open").length }
      if (query.get("columns") === "group") {
        const keys = [...new Set(list.filter(column).map((finding) => finding.col.key))]
        answer.groups = keys.map((key) => {
          const members = list.filter((finding) => column(finding) && finding.col.key === key)
          return { key, entity_type: members[0].entity_type, rating: members[0].rating, masked: true, count: members.length,
            examples: members.slice(0, 3).map((finding) => finding.text), column: { label: members[0].col.label, source: "kunden.csv" } }
        })
        list = list.filter((finding) => !column(finding))
      } else if (query.get("column")) list = list.filter((finding) => column(finding) && finding.col.key === query.get("column"))
      answer.total = list.length
      answer.findings = list
    } else if (path.endsWith("/columns")) {
      for (const finding of state.findings) if (finding.col && finding.col.key === body.key) finding.rating = body.decision
      answer = { status: "ok" }
    } else if (path === "/v1/decisions" && init.method === "GET") answer = { decisions: state.decisions }
    else if (path === "/v1/decisions") {
      for (const decision of body.decisions) {
        const finding = state.findings.find((item) => item.text === decision.text)
        if (finding) finding.rating = decision.decision === "reset" ? "open" : decision.decision
        if (decision.decision === "reset") state.decisions = state.decisions.filter((item) => item.text !== decision.text)
      }
      answer = { status: "ok" }
    } else if (path === "/v1/column-rules") answer = { rules: [] }
    return { status: 200, text: async () => JSON.stringify(answer) }
  }

  // opencode's dialogs: one at a time; an action's clear() closes the open one.
  const open = []
  let waiting = null
  const show = (kind, options) => new Promise((resolve) => {
    open.push({ kind, options, resolve })
    if (waiting) { waiting(); waiting = null }
  })
  const toasts = []
  const listeners = {}
  let commands = []
  const ctx = {
    options: { vaultURL: "http://vault", vaultKey: "k", autoReview: true },
    ui: {
      router: { current: () => ({ type: "session", sessionID: "ses_1" }) },
      toast: { show: (toast) => toasts.push(toast) },
      dialog: {
        select: (options) => show("select", options),
        confirm: (options) => show("confirm", options),
        prompt: (options) => show("prompt", options),
        alert: (options) => show("alert", options),
        clear: () => { const dialog = open.pop(); if (dialog) dialog.resolve(undefined) },
      },
    },
    keymap: { layer: (make) => { commands = make().commands } },
    data: { on: (type, listener) => { listeners[type] = listener; return () => {} },
      session: { get: (id) => ({ id, location: { directory: "/work/kredit" } }) } },
    attention: { notify: async () => {} },
  }
  plugin.setup(ctx)
  const settle = () => new Promise((resolve) => setTimeout(resolve, 5))
  // The dialog that is open now, once it is.
  const dialog = async () => {
    await settle()
    if (!open.length) await new Promise((resolve) => { waiting = resolve })
    return open[open.length - 1]
  }
  const choose = async (value) => { const d = await dialog(); open.pop(); d.resolve(value); await settle() }
  const press = async (bind, value) => {
    const d = await dialog()
    const action = d.options.actions.find((item) => item.bind === bind)
    assert.ok(action, `no action ${bind}`)
    action.onTrigger(value)
    await settle()
  }
  const titles = async () => (await dialog()).options.options.map((option) => option.title)
  return { calls, state, toasts, listeners, dialog, choose, press, titles, run: (id) => commands.find((c) => c.id === id).run() }
}

test("review: Tab and alt+a mark, ctrl+f rates what is marked, which moves down; Enter decides", async () => {
  const app = start()
  app.listeners["rpc.opencode4brain.review"]({ data: { sessionID: "ses_1", reviewID: "r1" } })
  let d = await app.dialog()
  assert.match(d.options.title, /3 neue Funde · die Anfrage wartet/)
  assert.ok(d.options.options.filter((o) => o.value !== "apply").every((o) => o.category.startsWith("Ohne Entscheidung")))
  await app.press("tab", 1)
  await app.press("tab", 3)
  d = await app.dialog()
  assert.match(d.options.title, /2 markiert/)
  assert.deepEqual(d.options.options.filter((o) => o.title.startsWith("✓ ")).map((o) => o.value), [1, 3])
  assert.equal(d.options.actions.find((a) => a.bind === "ctrl+f").title, "Markierte Fehlalarm")
  await app.press("ctrl+f")
  d = await app.dialog()
  assert.ok(!/markiert/.test(d.options.title), "the marks are used up")
  const byValue = Object.fromEntries(d.options.options.map((o) => [o.value, o]))
  assert.match(byValue[1].category, /^Bewertet/)
  assert.equal(byValue[1].footer, "Fehlalarm")
  assert.match(byValue[2].category, /^Ohne Entscheidung/)
  assert.equal(byValue[2].footer, "(maskieren)", "without a decision: what happens, in brackets")
  // alt+a: everything that contains a text.
  await app.press("alt+a")
  await app.choose("logger")
  d = await app.dialog()
  assert.deepEqual(d.options.options.filter((o) => o.title.startsWith("✓ ")).map((o) => o.value), [2])
  await app.press("ctrl+o")
  // Enter on a decided value goes on through the three.
  await app.choose(3)
  d = await app.dialog()
  assert.equal(d.options.options.find((o) => o.value === 3).footer, "nur dieser Chat")
  assert.equal(d.options.current, 3, "the cursor stays on it")
  await app.choose("apply")
  await new Promise((resolve) => setTimeout(resolve, 10))
  const resolve = app.calls.find((call) => call.path.endsWith("/resolve"))
  assert.deepEqual(resolve.body, { decisions: [{ index: 1, decision: "false_positive" }, { index: 2, decision: "once" }, { index: 3, decision: "once" }], default: "confirmed" })
})

test("review: Enter on a value without a decision makes it „maskieren“ first", async () => {
  const app = start()
  app.listeners["rpc.opencode4brain.review"]({ data: { sessionID: "ses_1", reviewID: "r1" } })
  await app.choose(2)
  const d = await app.dialog()
  const row = d.options.options.find((o) => o.value === 2)
  assert.equal(row.footer, "maskieren")
  assert.match(row.category, /^Bewertet/)
})

test("review without marks: ctrl+f is for all and asks first", async () => {
  const app = start()
  app.listeners["rpc.opencode4brain.review"]({ data: { sessionID: "ses_1", reviewID: "r1" } })
  await app.press("ctrl+f")
  const asked = await app.dialog()
  assert.equal(asked.kind, "confirm")
  assert.equal(asked.options.message, "Alle 3 als Fehlalarm merken?")
  await app.choose(true)
  await new Promise((resolve) => setTimeout(resolve, 10))
  assert.equal(app.calls.find((call) => call.path.endsWith("/resolve")).body.default, "false_positive")
})

test("/pii: mark, rate the marked at once; a whole column rated from its line", async () => {
  const person = (index, more) => ({ entity_type: "PERSON", index, order: index, token: `[[PERSON_${index}]]`, text: "Person " + index,
    surfaces: ["Person " + index], masked: true, rating: "open", reason: "", ...more })
  const app = start({ findings: [person(1), person(2), person(3), person(10, { rating: "confirmed", reason: "column", col: { key: "c1", label: "Nachname" } })] })
  app.run("opencode4brain.review")
  let d = await app.dialog()
  assert.match(d.options.title, /3 Werte · 3 ohne Entscheidung|4 Werte · 3 ohne Entscheidung/)
  const column = d.options.options.find((o) => String(o.value).startsWith("group:"))
  assert.equal(column.title, "Spalte „Nachname“ · 1 Wert")
  assert.equal(column.category, "Bewertet")
  await app.press("tab", 0)
  await app.press("tab", 2)
  d = await app.dialog()
  assert.equal(d.options.actions.find((a) => a.bind === "ctrl+g").title, "Markierte maskieren")
  await app.press("ctrl+g")
  await app.dialog()
  const rated = app.calls.filter((call) => call.method === "POST" && call.path === "/v1/decisions").at(-1)
  assert.deepEqual(rated.body.decisions.map((x) => x.text + "=" + x.decision), ["Person 1=confirmed", "Person 3=confirmed"])
  d = await app.dialog()
  assert.deepEqual(d.options.options.filter((o) => o.category === "Ohne Entscheidung").map((o) => o.title), ["Person 2"])
  // The column: its own menu, rated as a whole.
  await app.choose(column.value)
  const menu = await app.dialog()
  assert.deepEqual(menu.options.options.map((o) => o.title), ["Werte anzeigen", "Fehlalarm, nur für diesen Chat", "Spalte nur in diesem Chat maskieren", "Zurück"])
  await app.choose("false_positive")
  assert.deepEqual(app.calls.find((call) => call.path === "/v1/sessions/ses_1/columns").body, { key: "c1", decision: "false_positive" })
  // Its values, by the column's key.
  await app.choose((await app.dialog()).options.options.find((o) => String(o.value).startsWith("group:")).value)
  await app.choose("show")
  d = await app.dialog()
  assert.match(app.calls.filter((call) => call.path.includes("/findings")).at(-1).path, /columns=only&column=c1/)
  assert.match(d.options.title, /^Spalte „Nachname“/)
})

test("remembered decisions: mark several, delete them at once", async () => {
  const app = start({ decisions: [
    { scope_id: "user:1", entity_type: "PERSON", text: "Lukas Maier", decision: "confirmed", level: "user" },
    { scope_id: "user:1", entity_type: "PERSON", text: "Anna Berger", decision: "false_positive", level: "user" },
    { scope_id: "user:1", entity_type: "IBAN_CODE", text: "AT61", decision: "confirmed", level: "user" },
  ] })
  app.run("opencode4brain.review")
  await app.press("ctrl+d")
  await app.press("alt+a")
  await app.choose("person")
  let d = await app.dialog()
  assert.match(d.options.title, /2 markiert/)
  await app.press("ctrl+d")
  const asked = await app.dialog()
  assert.equal(asked.options.message, "2 Entscheidungen löschen?")
  await app.choose(true)
  d = await app.dialog()
  assert.deepEqual(d.options.options.map((o) => o.title), ["AT61"])
  const resets = app.calls.filter((call) => call.method === "POST" && call.path === "/v1/decisions").map((call) => call.body.decisions[0].text)
  assert.deepEqual(resets, ["Lukas Maier", "Anna Berger"])
})

// A stand-in for the wiki plugin's script: `chat --session … --dir … [--set N --on|--off | --reset] --json`,
// its state in a file beside it, every call written down.
function fakeWiki(collections) {
  const config = mkdtempSync(path.join(os.tmpdir(), "o4b-wissen-"))
  const scripts = path.join(config, "opencode", "skills", "llm-wiki", "scripts")
  mkdirSync(scripts, { recursive: true })
  writeFileSync(path.join(scripts, "state.json"), JSON.stringify({ collections, selected: {} }))
  writeFileSync(path.join(scripts, "wiki.py"), `import json, os, sys
here = os.path.dirname(os.path.abspath(__file__))
args = sys.argv[1:]
with open(os.path.join(here, "calls.jsonl"), "a") as log:
    log.write(json.dumps(args) + "\\n")
with open(os.path.join(here, "state.json")) as f:
    st = json.load(f)
if "--set" in args:
    st["selected"][args[args.index("--set") + 1]] = "--on" in args
if "--reset" in args:
    st["selected"] = {}
with open(os.path.join(here, "state.json"), "w") as f:
    json.dump(st, f)
cols = [dict(c, on=st["selected"].get(c["name"], c["preset"])) for c in st["collections"]]
print(json.dumps({"session": args[args.index("--session") + 1], "directory": args[args.index("--dir") + 1] if "--dir" in args else "",
                  "changed": any(c["on"] != c["preset"] for c in cols), "collections": cols}))
`)
  return {
    env: config,
    calls: () => readFileSync(path.join(scripts, "calls.jsonl"), "utf8").trim().split("\n").map((line) => JSON.parse(line)),
  }
}

const COLLECTIONS = [
  { name: "Richtlinien", files: 1240, pages: 30, preset: true, writable: false, reachable: true },
  { name: "Projekt Kreditprozess", files: 412, pages: 0, preset: true, writable: true, reachable: true },
  { name: "Altes Archiv", files: 5210, pages: 0, preset: false, writable: true, reachable: true },
]

test("/wissen: the chat's collections in two groups, Enter switches one, Zurücksetzen only when changed", async () => {
  const wiki = fakeWiki(COLLECTIONS)
  const before = process.env.XDG_CONFIG_HOME
  process.env.XDG_CONFIG_HOME = wiki.env
  try {
    const app = start()
    app.run("opencode4brain.wissen")
    let d = await app.dialog()
    assert.equal(d.options.title, "Wissen in diesem Chat")
    assert.deepEqual(d.options.options.map((o) => [o.category, o.title, o.description, o.footer]), [
      ["Dabei", "Projekt Kreditprozess", "412 Dateien", "an"],
      ["Dabei", "Richtlinien", "1.240 Dateien", "an"],
      ["Nicht dabei", "Altes Archiv", "5.210 Dateien", "aus"],
    ])
    assert.deepEqual(d.options.actions, [], "nothing to reset yet")
    assert.deepEqual(wiki.calls()[0], ["chat", "--session", "ses_1", "--dir", "/work/kredit", "--json"])
    await app.choose("Altes Archiv")
    d = await app.dialog()
    assert.deepEqual(wiki.calls()[1], ["chat", "--session", "ses_1", "--dir", "/work/kredit", "--set", "Altes Archiv", "--on", "--json"])
    assert.equal(d.options.options.find((o) => o.value === "Altes Archiv").category, "Dabei")
    assert.equal(d.options.current, "Altes Archiv", "the cursor stays on it")
    assert.equal(d.options.actions[0].title, "Zurücksetzen")
    await app.press("ctrl+r")
    d = await app.dialog()
    assert.deepEqual(wiki.calls()[2].slice(-2), ["--reset", "--json"])
    assert.equal(d.options.options.find((o) => o.value === "Altes Archiv").category, "Nicht dabei")
    assert.deepEqual(d.options.actions, [])
    await app.choose(undefined)
    assert.equal(wiki.calls().length, 3)
  } finally {
    if (before === undefined) delete process.env.XDG_CONFIG_HOME
    else process.env.XDG_CONFIG_HOME = before
  }
})

test("/wissen without the wiki plugin says so", async () => {
  const before = process.env.XDG_CONFIG_HOME
  process.env.XDG_CONFIG_HOME = mkdtempSync(path.join(os.tmpdir(), "o4b-wissen-"))
  try {
    const app = start()
    app.run("opencode4brain.wissen")
    await new Promise((resolve) => setTimeout(resolve, 20))
    assert.deepEqual(app.toasts.filter((t) => t.title === "Wissen").map((t) => t.message), ["Wissen ist noch nicht eingerichtet."])
  } finally {
    if (before === undefined) delete process.env.XDG_CONFIG_HOME
    else process.env.XDG_CONFIG_HOME = before
  }
})

// wiki.py's own error answers: only the fixed sentence for its reason, never its English text.
function failingWiki(answer) {
  const config = mkdtempSync(path.join(os.tmpdir(), "o4b-wissen-"))
  const scripts = path.join(config, "opencode", "skills", "llm-wiki", "scripts")
  mkdirSync(scripts, { recursive: true })
  writeFileSync(path.join(scripts, "wiki.py"), `import json, sys\nprint(json.dumps(${JSON.stringify(answer)}))\nsys.exit(2)\n`)
  return config
}

for (const [answer, shown] of [
  [{ error: "unknown collection: Altes Archiv", code: 2, reason: "unknown" }, "Die Sammlung gibt es nicht mehr."],
  [{ error: "store is locked by another run", code: 2, reason: "busy" }, "Läuft gerade schon."],
  [{ error: "Traceback: KeyError 'x'", code: 1, reason: "several_writable" }, "Das hat nicht geklappt."],
  [{ error: "something went wrong in English", code: 1 }, "Das hat nicht geklappt."],
]) {
  test(`/wissen shows „${shown}“ for reason ${answer.reason || "(none)"}, never wiki.py's text`, async () => {
    const before = process.env.XDG_CONFIG_HOME
    process.env.XDG_CONFIG_HOME = failingWiki(answer)
    try {
      const app = start()
      app.run("opencode4brain.wissen")
      await new Promise((resolve) => setTimeout(resolve, 300))
      assert.deepEqual(app.toasts.filter((t) => t.title === "Wissen").map((t) => t.message), [shown])
    } finally {
      if (before === undefined) delete process.env.XDG_CONFIG_HOME
      else process.env.XDG_CONFIG_HOME = before
    }
  })
}

// The runner on its own (src/wissen.js is a plain script): which Python it tries next on Windows.
function wissenScript() {
  const context = { Object, String, Number, Array, JSON, Error, Promise, setTimeout, clearTimeout }
  vm.runInNewContext(readFileSync(path.join(root, "src", "wissen.js"), "utf8"), context)
  return context
}
function fakeSpawn(behaviour) {
  const tried = []
  const spawn = (command, args) => {
    tried.push([command, ...args.slice(0, -4)].join(" "))
    const how = behaviour[command]
    if (!how) { const error = new Error("spawn " + command + " ENOENT"); error.code = "ENOENT"; throw error }
    const child = new EventEmitter()
    child.stdout = new EventEmitter(); child.stdout.setEncoding = () => {}
    child.stderr = new EventEmitter(); child.stderr.setEncoding = () => {}
    child.kill = () => {}
    setTimeout(() => { if (how.out) child.stdout.emit("data", how.out); child.emit("close", how.code) }, 1)
    return child
  }
  return { spawn, tried }
}
const winDeps = (spawn) => ({ spawn, exists: (file) => file.endsWith("wiki.py"), path: path.win32, env: { APPDATA: "C:\\Users\\a\\AppData\\Roaming" },
  home: "C:\\Users\\a", platform: "win32" })

test("/wissen on Windows: a Store alias (9009) and a Python without our JSON make it try the next one", async () => {
  const { createWissenRunner } = wissenScript()
  const ok = JSON.stringify({ collections: [] })
  const one = fakeSpawn({ python: { code: 9009, out: "" }, py: { code: 0, out: "Python was not found; run without arguments to install" }, python3: { code: 0, out: ok } })
  const run = createWissenRunner(winDeps(one.spawn))
  assert.deepEqual(await run(["chat", "--session", "s", "--json"]), { collections: [] })
  assert.deepEqual(one.tried.map((line) => line.split(" ")[0]), ["python", "py", "python3"])
})

test("/wissen on Windows: only Store aliases means not set up; only foreign output means it did not work", async () => {
  const { createWissenRunner } = wissenScript()
  const alias = fakeSpawn({ python: { code: 9009 }, py: { code: 9009 }, python3: { code: 9009 } })
  await assert.rejects(createWissenRunner(winDeps(alias.spawn))(["chat", "--json"]), { message: "Wissen ist noch nicht eingerichtet." })
  const foreign = fakeSpawn({ python: { code: 0, out: "" }, py: { code: 1, out: "SyntaxError" } })
  await assert.rejects(createWissenRunner(winDeps(foreign.spawn))(["chat", "--json"]), { message: "Das hat nicht geklappt." })
  const reason = fakeSpawn({ python: { code: 2, out: JSON.stringify({ error: "name exists", code: 2, reason: "exists" }) } })
  await assert.rejects(createWissenRunner(winDeps(reason.spawn))(["chat", "--json"]), { message: "Den Namen gibt es schon." })
  assert.deepEqual(reason.tried.map((line) => line.split(" ")[0]), ["python"], "an answer of ours is final")
})
