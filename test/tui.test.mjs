// The terminal half (dist/tui.js) against a stand-in for opencode's TUI and the PII service:
// the review and /pii with marking (Tab, alt+a), what is marked rated at once, whole columns.
import assert from "node:assert/strict"
import { execFileSync } from "node:child_process"
import { fileURLToPath } from "node:url"
import test from "node:test"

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
    data: { on: (type, listener) => { listeners[type] = listener; return () => {} } },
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
