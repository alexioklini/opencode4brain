// The desktop half as built (dist/gui-experimental.cjs) with stand-ins for the app: a minimal
// DOM, solid-js, the app's Button and Dialog, and the IPC to the main process.
import assert from "node:assert/strict"
import { execFileSync } from "node:child_process"
import { mkdirSync, mkdtempSync, readFileSync, writeFileSync } from "node:fs"
import { createRequire } from "node:module"
import os from "node:os"
import path from "node:path"
import test from "node:test"
import { fileURLToPath } from "node:url"
import vm from "node:vm"

const root = fileURLToPath(new URL("..", import.meta.url))
execFileSync("node", ["build.mjs"], { cwd: root, stdio: "ignore" })
const bundle = readFileSync(new URL("../dist/gui-experimental.cjs", import.meta.url), "utf8")

class Node {
  constructor(tag) {
    this.tag = tag
    this.children = []
    this.style = { cssText: "" }
    this.attributes = {}
    this.listeners = {}
    this.textContent = ""
  }
  append(...nodes) { this.children.push(...nodes.flat()) }
  replaceChildren(...nodes) { this.children = nodes.flat() }
  setAttribute(name, value) { this.attributes[name] = value }
  addEventListener(name, listener) { this.listeners[name] = listener }
  click() { return (this.onclick || this.listeners.click)({ target: this }) }
  get text() { return [this.textContent, ...this.children.map((child) => (typeof child === "string" ? child : child.text))].join(" ") }
  find(predicate, out = []) {
    for (const child of this.children) {
      if (typeof child === "string") continue
      if (predicate(child)) out.push(child)
      child.find(predicate, out)
    }
    return out
  }
  check(label) {
    const hit = this.find((node) => node.tag === "input" && node.attributes["aria-label"] === label)
    assert.ok(hit.length, `no checkbox "${label}"`)
    return hit[0]
  }
  get selection() { return this.find((node) => "data-selection" in node.attributes)[0] }
  button(label) {
    const hit = this.find((node) => node.tag === "button" && node.textContent === label && !node.disabled)
    assert.ok(hit.length, `no button "${label}" in: ${this.text.slice(0, 300)}`)
    return hit[0]
  }
}

const REVIEW = { id: "r1", session_id: "ses_1", items: [
  { index: 1, entity_type: "PERSON", text: "Lukas Maier", score: 0.85, context: "Bericht an Herrn Mag. Lukas Maier und", source: "Eingabe", masked: false },
  { index: 2, entity_type: "ORGANIZATION", text: "LoggerFactory", score: 0.8, context: "das Modul LoggerFactory prüfen", source: "Werkzeug read", masked: false },
  { index: 3, entity_type: "PERSON", text: "Anna Berger", score: 0.85, context: "", source: "", masked: true },
] }

// A review with a table in it: two columns and one single finding.
const TABLE_REVIEW = { id: "r1", session_id: "ses_1", items: [
  { index: 1, entity_type: "PERSON", text: "Lukas Maier", score: 0.85, context: "Bericht an Herrn Mag. Lukas Maier und", source: "Eingabe", masked: false },
  { index: 2, entity_type: "PERSON", text: "Vorname + Nachname", score: null, context: "", source: "Werkzeug read · kunden.csv", masked: false,
    column: { headers: ["Vorname", "Nachname"], format: "csv", rows: 5000, count: 312, samples: ["Anna Huber", "Max Koch", "Eva Gruber"] } },
  { index: 3, entity_type: "EMAIL_ADDRESS", text: "E-Mail", score: null, context: "", source: "Werkzeug read · kunden.csv", masked: true,
    column: { headers: ["E-Mail"], format: "csv", rows: 5000, count: 2, samples: ["a@b.at", "p@b.at"] } },
] }

function start({ pending = [REVIEW], findings = [], wissen = null, mail = null, decisions = [], rules = [], titles = {}, model = null } = {}) {
  const calls = []
  const toasts = []
  const commands = []
  const host = new Node("host")
  const listeners = {}
  const state = { pending, findings, confirm: true, decisions, rules }
  const answer = (method, path, body) => {
    calls.push({ method, path, body })
    if (path.endsWith("/attend")) return state.pending[0] || {}
    if (path.endsWith("/resolve")) { state.pending = []; return { status: "resolved", count: 3 } }
    if (path.split("?")[0].endsWith("/findings")) {
      // As the service answers: values a column rule decided are groups, or the only ones listed.
      const query = new URLSearchParams(path.split("?")[1] || "")
      const column = (finding) => finding.reason === "column"
      let list = state.findings
      const answer = { session_id: "ses_1", values: list.length, open: list.filter((finding) => finding.rating === "open").length,
        auto: list.filter((finding) => finding.auto).length }
      if (query.get("columns") === "group") {
        // A service ≥ 1.5.5 groups by column (finding.col: {key, label}), an older one by type.
        const groupOf = (finding) => (finding.col ? finding.col.key : finding.entity_type)
        answer.groups = [...new Set(list.filter(column).map(groupOf))].map((key) => {
          const members = list.filter((finding) => column(finding) && groupOf(finding) === key)
          const first = members[0]
          return { key, entity_type: first.entity_type, rating: first.rating, masked: true, count: members.length,
            examples: members.slice(0, 3).map((finding) => finding.text), ...(first.col ? { column: { label: first.col.label, source: "kunden.csv" } } : {}) }
        })
        list = list.filter((finding) => !column(finding))
      } else if (query.get("columns") === "only") list = list.filter((finding) => column(finding) && finding.entity_type === query.get("type"))
      answer.total = list.length
      if (query.get("limit")) list = list.slice(Number(query.get("offset") || 0), Number(query.get("offset") || 0) + Number(query.get("limit")))
      return { ...answer, findings: list }
    }
    if (path.endsWith("/columns")) {
      for (const finding of state.findings) if (finding.col && finding.col.key === body.key) finding.rating = body.decision
      return { status: "ok" }
    }
    if (path.startsWith("/v1/decisions?")) {
      // A service that pages, filters and sorts.
      const query = new URLSearchParams(path.split("?")[1])
      const levels = (query.get("level") || "").split(",").filter(Boolean)
      let list = state.decisions.filter((item) => (!levels.length || levels.includes(item.level))
        && (!query.get("q") || (item.text || "").toLowerCase().includes(query.get("q").toLowerCase())))
      const rank = { session: 0, user: 1, team: 2, global: 3 }
      if (query.get("sort") === "reach") list = [...list].sort((a, b) => (rank[a.level] - rank[b.level]) * (query.get("order") === "desc" ? -1 : 1))
      if (query.get("sort") === "created_at") list = [...list].sort((a, b) => a.created_at.localeCompare(b.created_at) * (query.get("order") === "desc" ? -1 : 1))
      const offset = Number(query.get("offset") || 0)
      const counts = { session: 0, user: 0, team: 0, global: 0 }
      for (const item of state.decisions) counts[item.level]++
      return { decisions: list.slice(offset, offset + Number(query.get("limit"))), total: list.length, counts }
    }
    if (path.startsWith("/v1/column-rules")) return { rules: state.rules }
    if (path === "/v1/decisions/reset-matching") return { reset: 3, kept: 1 }
    if (path === "/v1/decisions") {
      // The service takes the rating: the next list shows it.
      for (const decision of (body && body.decisions) || []) {
        const finding = state.findings.find((item) => item.entity_type === decision.entity_type && item.text === decision.text)
        if (finding) finding.rating = decision.decision === "reset" ? "open" : decision.decision
      }
      return { status: "ok" }
    }
    if (path.endsWith("/mode")) {
      if (method === "PUT") state.mode = body.mode
      return { mode: state.mode || "ask", chosen: method === "PUT", auto_values: method === "PUT" && state.mode === "ask" ? 2 : 0 }
    }
    if (path === "/health") return { status: "ok", version: "1.0.0" }
    if (path === "/v1/stats") return { decisions: { confirmed: 1 }, sessions: 1, entities: 2 }
    return {}
  }
  const modules = {
    "@opencode/plugin/gui": { Plugin: { define: (d) => d }, Command: "Command", Ipc: { define: (spec) => spec } },
    effect: { Schema: new Proxy({}, { get: () => (x) => x }) },
    "solid-js": { createRoot: (fn) => fn(() => {}), createComponent: (C, p) => C(p), getOwner: () => ({}),
      createEffect: (fn) => fn(), onCleanup: (fn) => { if (!host.effectRan) host.effectCleanup = fn; else host.cleanup = fn } },
    "solid-js/web": { insert: (parent, value) => parent.append(value) },
  }
  const exports = {}
  const context = {
    require: (name) => modules[name], exports, module: { exports }, process: { env: {} }, JSON, Object, Map, Set, Date, Math, Promise, Array, String, Number, Boolean, Error, RegExp,
    document: { createElement: (tag) => new Node(tag) },
    queueMicrotask: (fn) => fn(),
    setInterval: () => { throw new Error("the desktop half must not poll") }, setTimeout, clearTimeout, console,
  }
  vm.runInNewContext(bundle, context)
  const ctx = {
    options: {},
    toast: { show: (toast) => toasts.push(toast) },
    attention: { notify: async () => ({}) },
    dialogs: {
      open: (render) => {
        const handle = { close: () => { host.replaceChildren(); if (host.cleanup) host.cleanup() } }
        host.replaceChildren(render(handle))
        return handle
      },
      confirm: async () => state.confirm,
    },
    ui: {
      Button: (p) => { const node = new Node("button"); node.textContent = [].concat(p.children).join(""); node.onclick = p.onClick; return node },
      Dialog: (p) => { const node = new Node("section"); node.title = p.title; node.append(p.children, p.footer); return node },
    },
    sessions: { current: () => ({ id: "ses_1", directory: "/work/kredit", server: {
      data: { session: { missing: (id) => !(id in titles) || id === "ses_far", get: (id) => ({ id, title: titles[id], ...(model ? { model } : {}) }) } },
      client: { session: { get: async ({ sessionID }) => ({ id: sessionID, title: sessionID === "ses_far" ? titles.ses_far : undefined }) } },
    } }) },
    servers: { list: () => ["sidecar"], get: () => ({ data: { on: (type, handler) => { listeners[type] = handler; return () => {} } } }) },
    add: (_registry, make) => commands.push(make()),
    main: () => ({
      settings: async () => JSON.stringify({ vault: true, router: false, vaultURL: "http://m4:8765", autoReview: true, modelNames: {}, localModels: ["llmrouter/canto-4"] }),
      call: async ({ target, method, path, body }) => {
        assert.equal(target, "vault")
        return JSON.stringify({ status: 200, body: JSON.stringify(answer(method, path, body ? JSON.parse(body) : undefined)) })
      },
      wissen: async (input) => JSON.stringify(wissen(input)),
      mail: async (input) => JSON.stringify(mail(input)),
    }),
  }
  exports.default.setup(ctx)
  host.effectRan = true
  const settle = () => new Promise((resolve) => setTimeout(resolve, 5))
  // What the server half sends when a review opens.
  const announce = async (sessionID = "ses_1") => {
    listeners["rpc.opencode4brain.review"]({ type: "rpc.opencode4brain.review", data: { sessionID, reviewID: "r1", count: 3 } })
    await settle()
  }
  return { host, calls, toasts, commands, state, settle, tick: announce, listeners, ctx }
}

// "Bewertet" starts closed: a click on its head opens it.
async function openRated(app) {
  const head = app.host.find((node) => node.tag === "button" && node.textContent.startsWith("▸ Bewertet"))[0]
  assert.ok(head, "a closed part „Bewertet“")
  await head.click()
  await app.settle()
}

test("a review opens on the event from the server half; another chat's review is left alone", async () => {
  const app = start()
  await app.settle()
  assert.deepEqual(app.calls, [], "nothing is asked while nothing happens")
  await app.tick("ses_other")
  assert.equal(app.host.children.length, 0)
  assert.deepEqual(app.calls, [])
  await app.tick()
  assert.deepEqual(app.calls.map((call) => call.path), ["/v1/review/r1/attend"])
  assert.match(app.host.text, /Lukas Maier/)
})

test("choices per finding are applied in one step", async () => {
  const app = start()
  await app.settle()
  await app.tick()
  assert.match(app.host.text, /Lukas Maier/)
  assert.match(app.host.text, /Bericht an Herrn Mag\. \[Lukas Maier\] und/)
  assert.match(app.host.text, /Werkzeug read/)
  assert.match(app.host.text, /bisher ohne Entscheidung maskiert/)
  assert.match(app.host.text, /3 maskieren/)
  // Two ratings per row, no third one; the old buttons are gone.
  const rows = app.host.find((node) => node.attributes.role === "group")
  assert.equal(rows.length, 3)
  assert.deepEqual(rows[0].children.map((node) => node.textContent), ["maskieren", "Fehlalarm"])
  assert.doesNotMatch(app.host.text, /nur dieser Chat|Übernehmen und fortfahren|Alle maskieren und merken/)
  // Second row: LoggerFactory is a false positive.
  await rows[1].button("Fehlalarm").click()
  await app.settle()
  assert.match(app.host.text, /2 maskieren · 1 Fehlalarm/)
  await app.host.button("In allen Chats").click()
  await app.settle()
  const resolve = app.calls.find((call) => call.path === "/v1/review/r1/resolve")
  assert.deepEqual(resolve.body, { decisions: [{ index: 1, decision: "confirmed" }, { index: 2, decision: "false_positive" },
    { index: 3, decision: "confirmed" }], default: "confirmed" })
  assert.equal(app.host.children.length, 0, "the dialog closed")
  assert.equal(app.calls.filter((call) => call.path.endsWith("/resolve")).length, 1, "closing after deciding does not decide again")
})

test("type chips filter; what is selected is rated at once and stays in its place", async () => {
  const app = start()
  await app.settle()
  await app.tick()
  await app.host.button("Person 2").click()
  await app.settle()
  assert.equal(app.host.find((node) => node.attributes.role === "group").length, 2)
  assert.equal(app.host.selection.find((node) => node.textContent === "Fehlalarm")[0].disabled, true, "nothing selected yet")
  await app.host.check("Alle auswählen").click()
  await app.settle()
  assert.match(app.host.selection.text, /2 ausgewählt/)
  await app.host.selection.button("Fehlalarm").click()
  await app.settle()
  assert.match(app.host.text, /Ohne Entscheidung \(2\)/)
  assert.ok(!/Bewertet/.test(app.host.text), "nothing moves while the dialog is open")
  assert.equal(app.host.find((node) => node.attributes.role === "group").length, 2)
  assert.match(app.host.selection.text, /0 ausgewählt/)
  // Nur dieser Chat: Fehlalarm for this chat only, maskieren for this chat only.
  await app.host.button("Nur dieser Chat").click()
  await app.settle()
  const resolve = app.calls.find((call) => call.path.endsWith("/resolve"))
  assert.deepEqual(resolve.body, { decisions: [{ index: 1, decision: "once_false_positive" }, { index: 2, decision: "once" },
    { index: 3, decision: "once_false_positive" }], default: "once" })
})

test("»Alle maskieren« and »Alle Fehlalarm« only set the ratings; closing without deciding masks for this chat", async () => {
  const none = start()
  await none.settle()
  await none.tick()
  await none.host.button("Alle Fehlalarm").click()
  await none.settle()
  assert.equal(none.calls.filter((call) => call.path.endsWith("/resolve")).length, 0, "nothing is decided yet")
  assert.ok(none.host.children.length > 0, "the dialog stays")
  assert.match(none.host.text, /3 Fehlalarm/)
  await none.host.button("Alle maskieren").click()
  await none.settle()
  assert.match(none.host.text, /3 maskieren/)
  await none.host.button("Alle Fehlalarm").click()
  await none.settle()
  await none.host.button("In allen Chats").click()
  await none.settle()
  assert.deepEqual(none.calls.find((call) => call.path.endsWith("/resolve")).body.decisions.map((entry) => entry.decision),
    ["false_positive", "false_positive", "false_positive"])

  const closed = start()
  await closed.settle()
  await closed.tick()
  // Rows set to Fehlalarm become readable only through a button, never by closing.
  await closed.host.find((node) => node.attributes.role === "group")[1].button("Fehlalarm").click()
  await closed.settle()
  closed.host.cleanup()
  await closed.settle()
  assert.deepEqual(closed.calls.find((call) => call.path.endsWith("/resolve")).body, { decisions: [], default: "once" })
  assert.equal(closed.calls.filter((call) => call.path.endsWith("/resolve")).length, 1)
  assert.ok(closed.toasts.some((toast) => JSON.stringify(toast).includes("Nur für diesen Chat maskiert.")))
})

test("a table column is one row of the review, with its own wording", async () => {
  const app = start({ pending: [TABLE_REVIEW] })
  await app.settle()
  await app.tick()
  const strong = app.host.find((node) => node.tag === "strong").map((node) => node.textContent)
  assert.deepEqual(strong, ["Spalten „Vorname“ + „Nachname“", "Spalte „E-Mail“", "Lukas Maier"], "whole columns first")
  assert.match(app.host.text, /312 Werte\s+Werkzeug read · kunden\.csv/)
  assert.match(app.host.text, /Beispiele: Anna Huber, Max Koch, Eva Gruber, …/)
  assert.match(app.host.text, /Beispiele: a@b\.at, p@b\.at\s/)
  assert.match(app.host.text, /Die Anfrage wartet auf deine Entscheidung\./)
  assert.doesNotMatch(app.host.text, /Eine Spalte gilt als Ganzes|\[\[PERSON_/, "no explanations, no placeholders")
  const rows = app.host.find((node) => node.attributes.role === "group")
  assert.equal(rows.length, 3, "one row per column, not one per value")
  assert.deepEqual(rows[0].children.map((node) => node.textContent), ["maskieren", "Fehlalarm"])
  assert.deepEqual(rows[0].children.map((node) => node.title),
    ["Ganze Spalte maskieren", "Fehlalarm, die Spalte bleibt nur in diesem Chat lesbar"])
  assert.deepEqual(rows[2].children.map((node) => node.textContent), ["maskieren", "Fehlalarm"])
  // The chip for columns shows them alone; the search finds a column by a sample value.
  await app.host.button("Ganze Spalten 2").click()
  await app.settle()
  assert.equal(app.host.find((node) => node.attributes.role === "group").length, 2)
  await app.host.button("Alle 3").click()
  await app.settle()
  await app.host.find((node) => node.attributes.role === "group")[0].button("Fehlalarm").click()
  await app.settle()
  assert.match(app.host.text, /2 maskieren · 1 Fehlalarm/)
  await app.host.button("In allen Chats").click()
  await app.settle()
  assert.deepEqual(app.calls.find((call) => call.path === "/v1/review/r1/resolve").body.decisions.find((entry) => entry.index === 2),
    { index: 2, decision: "false_positive" })
})

test("/pii lists the chat's values; a rating can be changed and reset", async () => {
  const app = start({ pending: [], findings: [
    { entity_type: "PERSON", index: 1, token: "[[PERSON_1]]", text: "Lukas Maier", surfaces: ["Lukas Maier", "L. Maier"], masked: true, rating: "confirmed" },
    { entity_type: "IBAN_CODE", index: 1, token: "[[IBAN_CODE_1]]", text: "AT61 1904 3002 3457 3201", surfaces: ["AT61 1904 3002 3457 3201"], masked: true, rating: "open" },
  ] })
  await app.settle()
  app.commands.find((command) => command.id === "review").run()
  await app.settle()
  await openRated(app)
  assert.match(app.host.text, /2 Werte · 1 ohne Entscheidung/)
  assert.match(app.host.text, /Schreibweisen: Lukas Maier · L\. Maier/)
  const strong = app.host.find((node) => node.tag === "strong").map((node) => node.textContent)
  assert.deepEqual(strong, ["AT61 1904 3002 3457 3201", "Lukas Maier"], "open values first")
  const rows = app.host.find((node) => node.attributes.role === "group")
  await rows[1].button("Fehlalarm").click()
  await app.settle()
  assert.deepEqual(app.calls.find((call) => call.method === "POST" && call.path === "/v1/decisions").body,
    { session_id: "ses_1", decisions: [{ entity_type: "PERSON", text: "Lukas Maier", decision: "false_positive" }] })
  await app.host.button("zurücksetzen").click()
  await app.settle()
  assert.equal(app.calls.filter((call) => call.method === "POST" && call.path === "/v1/decisions").at(-1).body.decisions[0].decision, "reset")
  await app.host.check("Ohne Entscheidung (2) auswählen").click()
  await app.settle()
  await app.host.selection.button("maskieren").click()
  await app.settle()
  assert.equal(app.calls.filter((call) => call.method === "POST" && call.path === "/v1/decisions").at(-1).body.decisions[0].text, "AT61 1904 3002 3457 3201")
})

test("/pii in a chat »Automatisch schützen«: values masked without asking are „automatisch geschützt“, no open question", async () => {
  const app = start({ pending: [], findings: [
    { entity_type: "PERSON", index: 1, token: "[[PERSON_1]]", text: "Lukas Maier", surfaces: ["Lukas Maier"], masked: true, rating: "open", auto: true },
    { entity_type: "IBAN_CODE", index: 1, token: "[[IBAN_CODE_1]]", text: "AT61 1904 3002 3457 3201", surfaces: ["AT61 1904 3002 3457 3201"], masked: true, rating: "open", auto: true },
    { entity_type: "EMAIL_ADDRESS", index: 1, token: "[[EMAIL_ADDRESS_1]]", text: "a@b.at", surfaces: ["a@b.at"], masked: true, rating: "confirmed" },
  ] })
  await app.settle()
  app.commands.find((command) => command.id === "review").run()
  await app.settle()
  assert.match(app.host.text, /3 Werte · 2 automatisch geschützt/)
  assert.match(app.host.text, /Automatisch geschützt \(2\)/)
  assert.doesNotMatch(app.host.text, /ohne Entscheidung|Ohne Entscheidung|offen/)
  assert.match(app.host.text, /automatisch geschützt · maskiert/)
  // Still to be rated, one by one; nothing to reset.
  const rows = app.host.find((node) => node.attributes.role === "group")
  await rows[0].button("Fehlalarm").click()
  await app.settle()
  assert.deepEqual(app.calls.find((call) => call.method === "POST" && call.path === "/v1/decisions").body.decisions.map((x) => x.decision), ["false_positive"])
})

test("/pii keeps a rated value in its place; reset only where there is something to reset", async () => {
  const app = start({ pending: [], findings: [
    { entity_type: "PERSON", index: 1, token: "[[PERSON_1]]", text: "Lukas Maier", surfaces: ["Lukas Maier"], masked: true, rating: "confirmed" },
    { entity_type: "IBAN_CODE", index: 1, token: "[[IBAN_CODE_1]]", text: "AT61 1904 3002 3457 3201", surfaces: ["AT61 1904 3002 3457 3201"], masked: true, rating: "open" },
  ] })
  await app.settle()
  app.commands.find((command) => command.id === "review").run()
  await app.settle()
  await openRated(app)
  const names = () => app.host.find((node) => node.tag === "strong").map((node) => node.textContent)
  const resets = () => app.host.find((node) => node.tag === "button" && node.title === "Entscheidung löschen")
  assert.deepEqual(names(), ["AT61 1904 3002 3457 3201", "Lukas Maier"])
  assert.equal(resets().length, 2, "every row has its reset, so all rows are alike")
  assert.deepEqual(resets().map((node) => node.style.visibility === "hidden"), [true, false])
  await app.host.find((node) => node.attributes.role === "group")[0].button("Fehlalarm").click()
  await app.settle()
  assert.deepEqual(names(), ["AT61 1904 3002 3457 3201", "Lukas Maier"], "no longer open, still first")
  assert.deepEqual(resets().map((node) => node.style.visibility === "hidden"), [false, false])
})

test("columns sort the list: by content, turned on a second click; the parts stay", async () => {
  const app = start({ pending: [], findings: [
    { entity_type: "PERSON", index: 1, order: 2, token: "[[PERSON_1]]", text: "Zoe Berger", surfaces: ["Zoe Berger"], masked: true, rating: "confirmed" },
    { entity_type: "PERSON", index: 2, order: 3, token: "[[PERSON_2]]", text: "Anna Huber", surfaces: ["Anna Huber"], masked: true, rating: "open" },
    { entity_type: "IBAN_CODE", index: 1, order: 1, token: "[[IBAN_CODE_1]]", text: "AT61", surfaces: ["AT61"], masked: true, rating: "false_positive" },
    { entity_type: "PERSON", index: 3, order: 4, token: "[[PERSON_3]]", text: "Max Koch", surfaces: ["Max Koch"], masked: true, rating: "open" },
  ] })
  await app.settle()
  app.commands.find((command) => command.id === "review").run()
  await app.settle()
  await openRated(app)
  const names = () => app.host.find((node) => node.tag === "strong").map((node) => node.textContent)
  const head = (label) => app.host.find((node) => node.tag === "button" && node.textContent.startsWith(label) && node.attributes["aria-sort"])[0]
  await head("Inhalt").click()
  await app.settle()
  assert.deepEqual(names(), ["Anna Huber", "Max Koch", "AT61", "Zoe Berger"], "undecided on top, each part by content")
  await head("Inhalt").click()
  await app.settle()
  assert.deepEqual(names(), ["Max Koch", "Anna Huber", "Zoe Berger", "AT61"])
  assert.equal(head("Inhalt").attributes["aria-sort"], "descending")
  await head("#").click()
  await app.settle()
  assert.deepEqual(names(), ["Anna Huber", "Max Koch", "AT61", "Zoe Berger"], "in the order they came up")
  await head("Bewertung").click()
  await app.settle()
  assert.deepEqual(names(), ["Anna Huber", "Max Koch", "Zoe Berger", "AT61"])
})

test("/pii with a large table: column values are one line per type, the rest loaded at once and shown in pages", async () => {
  const person = (index, more) => ({ entity_type: "PERSON", index, token: `[[PERSON_${index}]]`, text: "Person " + index, surfaces: ["Person " + index], masked: true, ...more })
  const app = start({ pending: [], findings: [
    ...Array.from({ length: 1200 }, (_, index) => person(index + 1, { rating: "confirmed", reason: "column" })),
    ...Array.from({ length: 150 }, (_, index) => person(index + 5000, { rating: "open", reason: "" })),
  ] })
  await app.settle()
  app.commands.find((command) => command.id === "review").run()
  await app.settle()
  await openRated(app)
  const asked = () => app.calls.filter((call) => call.path.includes("/findings")).map((call) => call.path.split("?")[1])
  assert.deepEqual(asked(), ["limit=1000&columns=group"], "up to 1000 at once, so sorting covers them all")
  assert.match(app.host.text, /1350 Werte · 150 ohne Entscheidung/)
  assert.match(app.host.text, /1.200 × Person aus Tabellenspalten/, "the count, with the thousands separator of the locale")
  assert.match(app.host.text, /z\. B\. Person 1, Person 2, Person 3 …/)
  assert.equal(app.host.find((node) => node.tag === "strong").length, 101, "one line for the column, one page of the others")
  await app.host.button("Weitere anzeigen (50)").click()
  await app.settle()
  assert.equal(asked().length, 1, "the next page was loaded already")
  assert.equal(app.host.find((node) => node.tag === "strong").length, 151)
  await app.host.button("Werte anzeigen").click()
  await app.settle()
  assert.equal(asked().at(-1), "limit=1000&columns=only&type=PERSON")
  assert.match(app.host.text, /aus Tabellenspalten · 1200 Werte/)
  assert.equal(app.host.find((node) => node.tag === "strong").length, 100)
  // Beyond what was loaded, the next page is asked for.
  await app.host.button("Weitere anzeigen (900)").click()
  await app.settle()
  assert.equal(app.host.find((node) => node.tag === "strong").length, 200, "the next page of what is loaded")
  await app.host.button("Weitere laden (200)").click()
  await app.settle()
  assert.equal(asked().at(-1), "limit=2000&columns=only&type=PERSON")
  await app.host.button("← Übersicht").click()
  await app.settle()
  assert.equal(asked().at(-1), "limit=1000&columns=group")
})

test("/pii: search, shift selects a range, a whole column is rated in one go", async () => {
  const person = (index, more) => ({ entity_type: "PERSON", index, order: index, token: `[[PERSON_${index}]]`, text: "Person " + index, surfaces: ["Person " + index], masked: true, rating: "open", reason: "", ...more })
  const app = start({ pending: [], findings: [
    ...[1, 2, 3, 4, 5].map((index) => person(index)),
    ...[10, 11, 12].map((index) => person(index, { rating: "confirmed", reason: "column", col: { key: "c1", label: "Nachname" } })),
  ] })
  await app.settle()
  app.commands.find((command) => command.id === "review").run()
  await app.settle()
  await openRated(app)
  const names = () => app.host.find((node) => node.tag === "strong").map((node) => node.textContent)
  // The column: one line, with its name, rated as a whole.
  assert.match(app.host.text, /Spalte „Nachname“ · 3 Werte/)
  assert.match(app.host.text, /kunden\.csv · z\. B\. Person 10/)
  const column = app.host.find((node) => node.attributes.role === "group").find((group) => group.text.includes("Spalte maskieren"))
  await column.button("Fehlalarm in diesem Chat").click()
  await app.settle()
  assert.deepEqual(app.calls.find((call) => call.path === "/v1/sessions/ses_1/columns").body, { key: "c1", decision: "false_positive" })
  // Shift: from the last one clicked to this one.
  const boxes = () => app.host.find((node) => node.tag === "input" && node.attributes["aria-label"] === "Auswählen")
  await boxes()[1].click()
  await app.settle()
  boxes()[3].listeners.click({ shiftKey: true })
  await app.settle()
  assert.match(app.host.selection.text, /3 ausgewählt/)
  await app.host.selection.button("Fehlalarm").click()
  await app.settle()
  assert.match(app.host.selection.text, /3 als Fehlalarm merken\?/)
  await app.host.selection.button("Merken").click()
  await app.settle()
  assert.deepEqual(app.calls.filter((call) => call.path === "/v1/decisions").at(-1).body.decisions.map((d) => d.text), ["Person 2", "Person 3", "Person 4"])
  // The search keeps what matches, in value, spellings or type.
  const search = app.host.find((node) => node.tag === "input" && node.type === "search")[0]
  search.value = "person 5"
  search.listeners.input()
  await new Promise((resolve) => setTimeout(resolve, 150))
  await app.settle()
  assert.deepEqual(names(), ["Person 5"])
})

test("/pii: „Bewertet“ starts closed and opens on a click; „Ohne Entscheidung“ open", async () => {
  const app = start({ pending: [], findings: [
    { entity_type: "PERSON", index: 1, token: "[[PERSON_1]]", text: "Lukas Maier", surfaces: ["Lukas Maier"], masked: true, rating: "confirmed" },
    { entity_type: "IBAN_CODE", index: 1, token: "[[IBAN_CODE_1]]", text: "AT61", surfaces: ["AT61"], masked: true, rating: "open" },
  ] })
  await app.settle()
  app.commands.find((command) => command.id === "review").run()
  await app.settle()
  const names = () => app.host.find((node) => node.tag === "strong").map((node) => node.textContent)
  const head = (label) => app.host.find((node) => node.tag === "button" && node.textContent.includes(label))[0]
  assert.equal(head("Ohne Entscheidung").textContent, "▾ Ohne Entscheidung (1)")
  assert.equal(head("Bewertet").textContent, "▸ Bewertet (1)")
  assert.equal(head("Bewertet").attributes["aria-expanded"], "false")
  assert.deepEqual(names(), ["AT61"], "a closed part builds no rows")
  await head("Bewertet").click()
  await app.settle()
  assert.deepEqual(names(), ["AT61", "Lukas Maier"])
  await head("Ohne Entscheidung").click()
  await app.settle()
  assert.deepEqual(names(), ["Lukas Maier"])
  assert.equal(head("Ohne Entscheidung").textContent, "▸ Ohne Entscheidung (1)")
})

test("remembered decisions: own columns, chat titles, sort by date and Gültigkeit, pages, chips, reset of all found", async () => {
  const many = Array.from({ length: 105 }, (_, i) => ({ scope_id: "ses_9", level: "session", entity_type: "PERSON", text: "Wert " + i,
    decision: "confirmed", created_at: "2026-02-01 10:00:00", own: true }))
  const app = start({ pending: [], titles: { ses_1: "Kreditantrag Huber", ses_far: "Alter Chat" }, rules: [
    { id: 5, label: "IBAN", entity_type: "IBAN_CODE", decision: "confirmed", level: "user", own: true, created_at: "2026-01-02 09:00:00" },
  ], decisions: [
    { scope_id: "team:1", level: "team", name: "Buchhaltung", entity_type: "PERSON", text: "Team-Wert", decision: "false_positive", created_at: "2026-03-01 08:00:00", own: false },
    { scope_id: "ses_1", level: "session", entity_type: "PERSON", text: "Im Chat", decision: "confirmed", created_at: "2026-03-05 08:00:00" },
    { scope_id: "ses_far", level: "session", entity_type: "PERSON", text: "Fern", decision: "confirmed", created_at: "2026-01-05 08:00:00" },
    ...many,
  ] })
  await app.settle()
  app.commands.find((command) => command.id === "review").run()
  await app.settle()
  await app.host.button("Gemerkte Entscheidungen").click()
  await app.settle()
  const rows = () => app.host.find((node) => "data-row" in node.attributes)
  const cells = (row) => row.children.slice(1, 6).map((cell) => cell.textContent)
  const asked = () => app.calls.filter((call) => call.path.startsWith("/v1/decisions?")).map((call) => call.path.split("?")[1])
  assert.deepEqual(asked(), ["limit=100&offset=0"])
  assert.ok(app.calls.some((call) => call.path === "/v1/column-rules?all=1"))
  assert.equal(rows().length, 101, "the rule and one page")
  assert.deepEqual(cells(rows()[0]), ["Spalte „IBAN“", "IBAN", "maskieren", "Alle meine Chats", "02.01.2026"])
  assert.deepEqual(cells(rows()[1]), ["Team-Wert", "Person", "Fehlalarm", "Team Buchhaltung", "01.03.2026"])
  assert.deepEqual(cells(rows()[2]).slice(3), ["Kreditantrag Huber", "05.03.2026"])
  assert.equal(cells(rows()[3])[3], "Alter Chat", "asked of the server")
  assert.equal(cells(rows()[4])[3], "Ein Chat")
  // A team's decision: no box, no reset.
  assert.equal(rows()[1].find((node) => node.tag === "input").length, 0)
  assert.equal(rows()[1].find((node) => node.tag === "button").length, 0)
  assert.equal(rows()[2].find((node) => node.tag === "input").length, 1)
  // Every column sorts, through the service.
  const head = (label) => app.host.find((node) => node.tag === "button" && node.textContent.startsWith(label) && node.attributes["aria-sort"])[0]
  assert.deepEqual(app.host.find((node) => node.attributes["aria-sort"]).map((node) => node.textContent), ["Inhalt", "Art", "Bewertung", "Gültigkeit", "Bewertet am"])
  await head("Bewertet am").click()
  await app.settle()
  assert.equal(asked().at(-1), "limit=100&offset=0&sort=created_at&order=asc")
  assert.equal(cells(rows()[1])[0], "Fern")
  await head("Gültigkeit").click()
  await app.settle()
  assert.equal(asked().at(-1), "limit=100&offset=0&sort=reach&order=asc")
  // The next page is appended.
  await app.host.button("Weitere laden (8)").click()
  await app.settle()
  assert.equal(asked().at(-1), "limit=100&offset=100&sort=reach&order=asc")
  assert.equal(rows().length, 109)
  // Gültigkeit chips with counts; several at once.
  const chipOf = (label) => app.host.find((node) => node.tag === "button" && node.textContent.startsWith(label) && node.attributes["aria-pressed"])[0]
  assert.equal(chipOf("Einzelne Chats").textContent, "Einzelne Chats 107")
  assert.equal(chipOf("Alle meine Chats").textContent, "Alle meine Chats 1", "the user's column rule counts")
  await chipOf("Team").click()
  await app.settle()
  await chipOf("Alle meine Chats").click()
  await app.settle()
  assert.equal(asked().at(-1), "limit=100&offset=0&level=team%2Cuser&sort=reach&order=asc")
  // Reset of all found: only the own ones, asked in the dialog, then loaded anew.
  assert.equal(app.host.button("Alle gefundenen zurücksetzen (1)").textContent, "Alle gefundenen zurücksetzen (1)")
  await app.host.button("Alle gefundenen zurücksetzen (1)").click()
  await app.settle()
  assert.match(app.host.selection.text, /Alle 1 gefundenen Entscheidungen zurücksetzen\?/)
  await app.host.selection.button("Zurücksetzen").click()
  await app.settle()
  assert.ok(app.calls.some((call) => call.method === "DELETE" && call.path === "/v1/column-rules/5"))
  assert.deepEqual(app.calls.find((call) => call.path === "/v1/decisions/reset-matching").body, { q: "", level: ["team", "user"] })
  assert.equal(app.toasts.at(-1).description, "4 zurückgesetzt.", "the column rule counts as well")
})

test("/pii: a value rated stays in „Ohne Entscheidung“ until opened anew; „Alle auswählen“ only takes open parts", async () => {
  const findings = [
    { entity_type: "PERSON", index: 1, token: "[[PERSON_1]]", text: "Lukas Maier", surfaces: ["Lukas Maier"], masked: true, rating: "confirmed" },
    { entity_type: "IBAN_CODE", index: 1, token: "[[IBAN_CODE_1]]", text: "AT61", surfaces: ["AT61"], masked: true, rating: "open" },
    { entity_type: "PERSON", index: 2, token: "[[PERSON_2]]", text: "Anna Huber", surfaces: ["Anna Huber"], masked: true, rating: "open" },
  ]
  const app = start({ pending: [], findings })
  await app.settle()
  app.commands.find((command) => command.id === "review").run()
  await app.settle()
  const names = () => app.host.find((node) => node.tag === "strong").map((node) => node.textContent)
  await app.host.check("Alle auswählen").click()
  await app.settle()
  assert.match(app.host.selection.text, /2 ausgewählt/, "not the rows of the closed part")
  await app.host.selection.button("Fehlalarm").click()
  await app.settle()
  await app.host.selection.button("Merken").click()
  await app.settle()
  assert.deepEqual(names(), ["AT61", "Anna Huber"], "still in their place")
  assert.match(app.host.text, /▾ Ohne Entscheidung/)
  assert.match(app.host.text, /▸ Bewertet/)
  assert.equal(app.calls.filter((call) => call.method === "POST" && call.path === "/v1/decisions").at(-1).body.decisions.length, 2)
  // Opened anew: they are rated now.
  app.host.button("Schließen").click()
  await app.settle()
  app.commands.find((command) => command.id === "review").run()
  await app.settle()
  assert.deepEqual(names(), [])
  assert.match(app.host.text, /▸ Bewertet \(3\)/)
})

test("remembered decisions: the search keeps what is typed, at most 100; hidden values; the next page once", async () => {
  const many = Array.from({ length: 150 }, (_, i) => ({ scope_id: "GLOBAL", level: "user", entity_type: "PERSON", text: "Wert " + i,
    decision: "confirmed", created_at: "2026-02-01 10:00:00", own: true }))
  const app = start({ pending: [], decisions: [
    { scope_id: "GLOBAL", level: "global", entity_type: "PERSON", text: null, hidden: true, decision: "confirmed", created_at: "2026-03-01 08:00:00", own: false },
    { scope_id: "GLOBAL", level: "global", entity_type: "PERSON", text: null, hidden: true, decision: "confirmed", created_at: "2026-03-01 08:00:00", own: false },
    ...many,
  ] })
  await app.settle()
  app.commands.find((command) => command.id === "review").run()
  await app.settle()
  await app.host.button("Gemerkte Entscheidungen").click()
  await app.settle()
  const rows = () => app.host.find((node) => "data-row" in node.attributes)
  const asked = () => app.calls.filter((call) => call.path.startsWith("/v1/decisions?")).map((call) => call.path.split("?")[1])
  assert.deepEqual(rows().slice(0, 2).map((row) => row.children[1].textContent), ["••••", "••••"])
  assert.equal(rows()[0].find((node) => node.tag === "input").length, 0, "a hidden value cannot be chosen")
  // „Weitere laden“ twice in a row: one page.
  const more = app.host.button("Weitere laden (52)")
  more.click()
  more.click()
  await app.settle()
  assert.deepEqual(asked(), ["limit=100&offset=0", "limit=100&offset=100"])
  assert.equal(rows().length, 152)
  // The search: as typed, with its spaces; trimmed for the query; at most 100 characters.
  const search = () => app.host.find((node) => node.tag === "input" && node.attributes["data-search"] !== undefined)[0]
  assert.equal(search().maxLength, 100)
  search().value = "Wert 1 "
  search().listeners.input()
  await new Promise((resolve) => setTimeout(resolve, 320))
  await app.settle()
  assert.equal(asked().at(-1), "limit=100&offset=0&q=Wert%201")
  assert.equal(search().value, "Wert 1 ", "the space stays")
  search().value = "Wert 1  "
  search().listeners.input()
  await new Promise((resolve) => setTimeout(resolve, 320))
  await app.settle()
  assert.equal(asked().at(-1), "limit=100&offset=0&q=Wert%201", "a space more asks nothing new")
  search().value = "y".repeat(150)
  search().listeners.input()
  await new Promise((resolve) => setTimeout(resolve, 320))
  await app.settle()
  assert.equal(asked().at(-1), "limit=100&offset=0&q=" + "y".repeat(100))
})

test("/pii-status asks the service and shows what it holds", async () => {
  const app = start({ pending: [] })
  await app.settle()
  app.commands.find((command) => command.id === "status").run()
  await app.settle()
  assert.match(app.host.text, /PII-Dienst: http:\/\/m4:8765 · erreichbar, Version 1\.0\.0/)
  assert.match(app.host.text, /Streng vertrauliche Daten: sperren Cloud-Modelle/)
})

// /wissen: the window asks the main process, which runs the wiki plugin's script.
const COLLECTIONS = [
  { name: "Richtlinien", description: "Richtlinien des Hauses", files: 1240, pages: 30, preset: true, writable: false, reachable: true },
  { name: "Projekt Kreditprozess", files: 412, pages: 0, preset: true, writable: true, reachable: true },
  { name: "Altes Archiv", files: 5210, pages: 0, preset: false, writable: true, reachable: true },
]
function wissenStandIn() {
  const calls = []
  const selected = {}
  const handler = (input) => {
    calls.push(input)
    if (input.change === "on" || input.change === "off") selected[input.name] = input.change === "on"
    if (input.change === "reset") for (const name of Object.keys(selected)) delete selected[name]
    const collections = COLLECTIONS.map((item) => ({ ...item, on: item.name in selected ? selected[item.name] : item.preset }))
    return { data: { session: input.session, directory: input.directory, changed: collections.some((item) => item.on !== item.preset), collections } }
  }
  return { calls, handler }
}
const switches = (host) => host.find((node) => node.attributes.role === "switch")

test("/wissen: Dabei and Nicht dabei, a click switches, search filters, Zurücksetzen only when changed", async () => {
  const wiki = wissenStandIn()
  const app = start({ pending: [], wissen: wiki.handler })
  await app.settle()
  app.commands.find((command) => command.id === "wissen").run()
  await app.settle()
  assert.deepEqual({ ...wiki.calls[0] }, { session: "ses_1", directory: "/work/kredit", change: "", name: "" })
  assert.match(app.host.text, /Dabei[\s\S]*Projekt Kreditprozess[\s\S]*412 Dateien[\s\S]*Richtlinien[\s\S]*Richtlinien des Hauses[\s\S]*Nicht dabei[\s\S]*Altes Archiv/)
  assert.deepEqual(switches(app.host).map((node) => node.attributes["aria-checked"]), ["true", "true", "false"])
  assert.equal(app.host.find((node) => node.tag === "button" && node.textContent === "Zurücksetzen").length, 0)
  await switches(app.host)[2].click()
  await app.settle()
  assert.deepEqual({ ...wiki.calls[1] }, { session: "ses_1", directory: "/work/kredit", change: "on", name: "Altes Archiv" })
  assert.deepEqual(switches(app.host).map((node) => node.attributes["aria-label"]), ["Altes Archiv", "Projekt Kreditprozess", "Richtlinien"])
  assert.ok(!/Nicht dabei/.test(app.host.text))
  const search = app.host.find((node) => node.tag === "input" && "data-search" in node.attributes)[0]
  search.value = "archiv"
  search.listeners.input()
  await app.settle()
  assert.deepEqual(switches(app.host).map((node) => node.attributes["aria-label"]), ["Altes Archiv"])
  await app.host.button("Zurücksetzen").click()
  await app.settle()
  assert.equal(wiki.calls[2].change, "reset")
  assert.deepEqual(switches(app.host).map((node) => node.attributes["aria-checked"]), ["false"])
  assert.equal(app.host.find((node) => node.tag === "button" && node.textContent === "Zurücksetzen").length, 0)
})

test("/wissen without the wiki plugin: a message, no window", async () => {
  const app = start({ pending: [], wissen: () => ({ error: "Wissen ist noch nicht eingerichtet." }) })
  await app.settle()
  app.commands.find((command) => command.id === "wissen").run()
  await app.settle()
  assert.equal(app.host.children.length, 0)
  assert.deepEqual(app.toasts.filter((toast) => toast.title === "Wissen").map((toast) => toast.description), ["Wissen ist noch nicht eingerichtet."])
})

test("/wissen in the window: a text that is not one of the fixed sentences is never shown", async () => {
  const app = start({ pending: [], wissen: () => ({ error: "KeyError: 'collections' in wiki.py line 812" }) })
  await app.settle()
  app.commands.find((command) => command.id === "wissen").run()
  await app.settle()
  assert.deepEqual(app.toasts.filter((toast) => toast.title === "Wissen").map((toast) => toast.description), ["Das hat nicht geklappt."])
})

test("/wissen in the main process: runs wiki.py chat with only what the window may choose", async () => {
  const config = mkdtempSync(path.join(os.tmpdir(), "o4b-wissen-"))
  const scripts = path.join(config, "opencode", "skills", "llm-wiki", "scripts")
  mkdirSync(scripts, { recursive: true })
  writeFileSync(path.join(scripts, "wiki.py"), "import json, sys\nprint(json.dumps({'args': sys.argv[1:], 'collections': []}))\n")
  const nodeRequire = createRequire(import.meta.url)
  const exports = {}
  vm.runInNewContext(bundle, {
    require: (name) => ({ "@opencode/plugin/gui": { Plugin: { define: (d) => d }, Command: "Command", Ipc: { define: (spec) => spec } },
      effect: { Schema: new Proxy({}, { get: () => (x) => x }) } })[name] || nodeRequire(name),
    exports, module: { exports }, process: { ...process, env: { ...process.env, XDG_CONFIG_HOME: config } },
    JSON, Object, Map, Set, Date, Math, Promise, Array, String, Number, Boolean, Error, RegExp, setTimeout, clearTimeout, console,
  })
  let methods = null
  exports.default.main({ options: {}, provide: (_ipc, impl) => { methods = impl } })
  const answer = JSON.parse(await methods.wissen({ session: "ses_1", directory: "/work/kredit", change: "off", name: "Richtlinien" }))
  assert.deepEqual(answer.data.args, ["chat", "--session", "ses_1", "--dir", "/work/kredit", "--set", "Richtlinien", "--off", "--json"])
  assert.equal(JSON.parse(await methods.wissen({ session: "ses_1", directory: "", change: "rm -rf", name: "" })).error, "Das hat nicht geklappt.")
  // wiki.py's error answer: the sentence for its reason, not its English text.
  writeFileSync(path.join(scripts, "wiki.py"), "import json, sys\nprint(json.dumps({'error': 'unknown collection: X', 'code': 2, 'reason': 'unknown'}))\nsys.exit(2)\n")
  assert.deepEqual(JSON.parse(await methods.wissen({ session: "ses_1", directory: "", change: "on", name: "X" })), { error: "Die Sammlung gibt es nicht mehr." })
  writeFileSync(path.join(scripts, "wiki.py"), "import json, sys\nprint(json.dumps({'error': 'boom', 'code': 1}))\nsys.exit(1)\n")
  assert.deepEqual(JSON.parse(await methods.wissen({ session: "ses_1", directory: "", change: "", name: "" })), { error: "Das hat nicht geklappt." })
})

test("/pii-modus: automatic for this chat, a notice after masking; back to asking offers to look at the values", async () => {
  const app = start()
  await app.settle()
  const button = (label) => app.host.find((node) => node.tag === "button" && node.textContent === label)[0]
  app.commands.find((command) => command.id === "mode").run()
  await app.settle()
  assert.match(app.host.text, /Ich entscheide/)
  assert.match(app.host.text, /Automatisch/)
  const radios = app.host.find((node) => node.tag === "input")
  assert.equal(radios.length, 2)
  radios[1].onchange()
  await button("Übernehmen").click()
  await app.settle()
  assert.equal(app.state.mode, "auto")
  assert.equal(app.host.children.length, 0)
  app.listeners["rpc.opencode4brain.masked"]({ data: { sessionID: "ses_1", count: 1 } })
  app.listeners["rpc.opencode4brain.masked"]({ data: { sessionID: "ses_other", count: 4 } })
  assert.deepEqual(app.toasts.map((toast) => toast.description), ["Automatisch.", "1 neuer Wert geschützt"])
  app.commands.find((command) => command.id === "mode").run()
  await app.settle()
  app.host.find((node) => node.tag === "input")[0].onchange()
  await button("Übernehmen").click()
  await app.settle()
  assert.match(app.host.text, /2 Werte wurden in diesem Chat automatisch geschützt/)
  await button("Prüfen").click()
  await app.settle()
  await app.settle()
  assert.ok(app.calls.some((call) => call.path.includes("/v1/sessions/ses_1/findings")))
})

test("/pii-modus with a local model: the choices are greyed out, only »Schließen«", async () => {
  const app = start({ model: { providerID: "llmrouter", id: "canto-4" } })
  await app.settle()
  app.commands.find((command) => command.id === "mode").run()
  await app.settle()
  assert.match(app.host.text, /Lokales Modell – die Nachrichten dieses Chats werden nicht geprüft\./)
  const radios = app.host.find((node) => node.tag === "input")
  assert.equal(radios.length, 2)
  assert.ok(radios.every((radio) => radio.disabled))
  assert.deepEqual(app.host.find((node) => node.tag === "button").map((node) => node.textContent), ["Schließen"])
})

test("/pii-modus: »Behalten« after switching back keeps the automatic values as decided for this chat", async () => {
  const app = start()
  app.state.mode = "auto"
  await app.settle()
  const button = (label) => app.host.find((node) => node.tag === "button" && node.textContent === label)[0]
  app.commands.find((command) => command.id === "mode").run()
  await app.settle()
  app.host.find((node) => node.tag === "input")[0].onchange()
  await button("Übernehmen").click()
  await app.settle()
  await button("Behalten").click()
  await app.settle()
  assert.ok(app.calls.some((call) => call.path === "/v1/sessions/ses_1/mode/keep"))
  assert.ok(!app.calls.some((call) => call.path.includes("/v1/sessions/ses_1/findings")))
})

test("a waiting draft opens in the chat it belongs to: real values, changed in place, sent with the hash shown", async () => {
  const asked = []
  let view = { id: "a-0123456789abcdef", status: "wartet", art: "mail-neu", hash: "h1", empfaenger: ["erika@firma.example"],
    inhalt: { art: "mail-neu", an: ["erika@firma.example"], betreff: "Angebot Mai", text: "Hallo Erika,\nanbei." } }
  const app = start({ mail: (input) => {
    asked.push(input)
    if (input.action === "change") { view = { ...view, hash: "h2", inhalt: { ...view.inhalt, betreff: /Betreff: (.*)/.exec(input.text)[1] } } }
    return { data: input.action === "show" || input.action === "change" ? view : { ok: true } }
  } })
  await app.settle()
  app.listeners["rpc.opencode4brain.mail"]({ data: { sessionID: "ses_other", id: view.id } })
  await app.settle()
  assert.equal(asked.length, 0, "another chat's draft is left alone")
  app.listeners["rpc.opencode4brain.mail"]({ data: { sessionID: "ses_1", id: view.id } })
  await app.settle()
  assert.equal(app.host.children[0].title, "Mail senden?")
  assert.match(app.host.text, /erika@firma\.example/)
  assert.match(app.host.text, /Hallo Erika/)
  assert.doesNotMatch(app.host.text, /a-0123|h1/, "no id, no hash")
  await app.host.button("Ändern").click()
  await app.settle()
  const subject = app.host.find((node) => node.tag === "input")[1]
  subject.value = "Angebot Juni"
  subject.listeners.input()
  await app.host.button("Übernehmen").click()
  await app.settle()
  assert.match(asked[1].text, /^An: erika@firma\.example\nBetreff: Angebot Juni\n/)
  assert.match(app.host.text, /Angebot Juni/)
  await app.host.button("Senden").click()
  await app.settle()
  assert.deepEqual(asked.map((a) => a.action), ["show", "change", "send"])
  assert.equal(asked[2].hash, "h2")
  assert.equal(app.host.children.length, 0, "closed")
  assert.equal(app.toasts.at(-1).description, "Gesendet.")
})

test("a waiting draft lists its attachments with size and note; one is taken away before sending", async () => {
  const asked = []
  let view = { id: "a-0123456789abcdef", status: "wartet", art: "mail-neu", hash: "h1", empfaenger: ["erika@firma.example"],
    inhalt: { art: "mail-neu", an: ["erika@firma.example"], betreff: "Angebot", text: "Anbei.",
      anhaenge: [{ pfad: "/u/ausgaben/angebot.pdf", name: "angebot.pdf", groesse: 1258291 }, { pfad: "/tmp/fremd.xlsx", name: "fremd.xlsx", groesse: 4000, pruefen: "ausserhalb" }] } }
  const app = start({ mail: (input) => {
    asked.push(input)
    if (input.action === "change") view = { ...view, hash: "h2", inhalt: { ...view.inhalt, anhaenge: view.inhalt.anhaenge.slice(0, 1) } }
    return { data: input.action === "send" ? { ok: true } : view }
  } })
  await app.settle()
  app.listeners["rpc.opencode4brain.mail"]({ data: { sessionID: "ses_1", id: view.id } })
  await app.settle()
  assert.match(app.host.text, /angebot\.pdf · 1,2 MB/)
  assert.match(app.host.text, /fremd\.xlsx · 4 KB – liegt nicht in den Ordnern dieses Chats/)
  const line = app.host.find((node) => node.attributes["data-attachment"] === "own:1")[0]
  await line.button("Entfernen").click()
  await app.settle()
  assert.equal(asked[1].action, "change")
  assert.ok(!asked[1].text.includes("fremd.xlsx") && asked[1].text.includes("Anhang: /u/ausgaben/angebot.pdf"))
  assert.doesNotMatch(app.host.text, /fremd\.xlsx/)
  await app.host.button("Senden").click()
  await app.settle()
  assert.equal(asked[2].hash, "h2")
})
