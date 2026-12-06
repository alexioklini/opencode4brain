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

function start({ pending = [REVIEW], findings = [], wissen = null } = {}) {
  const calls = []
  const toasts = []
  const commands = []
  const host = new Node("host")
  const listeners = {}
  const state = { pending, findings, confirm: true, decisions: [] }
  const answer = (method, path, body) => {
    calls.push({ method, path, body })
    if (path.endsWith("/attend")) return state.pending[0] || {}
    if (path.endsWith("/resolve")) { state.pending = []; return { status: "resolved", count: 3 } }
    if (path.split("?")[0].endsWith("/findings")) {
      // As the service answers: values a column rule decided are groups, or the only ones listed.
      const query = new URLSearchParams(path.split("?")[1] || "")
      const column = (finding) => finding.reason === "column"
      let list = state.findings
      const answer = { session_id: "ses_1", values: list.length, open: list.filter((finding) => finding.rating === "open").length }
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
    if (path === "/v1/decisions" && method === "GET") return { decisions: state.decisions }
    if (path === "/v1/decisions") {
      // The service takes the rating: the next list shows it.
      for (const decision of (body && body.decisions) || []) {
        const finding = state.findings.find((item) => item.entity_type === decision.entity_type && item.text === decision.text)
        if (finding) finding.rating = decision.decision === "reset" ? "open" : decision.decision
      }
      return { status: "ok" }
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
    sessions: { current: () => ({ id: "ses_1", directory: "/work/kredit" }) },
    servers: { list: () => ["sidecar"], get: () => ({ data: { on: (type, handler) => { listeners[type] = handler; return () => {} } } }) },
    add: (_registry, make) => commands.push(make()),
    main: () => ({
      settings: async () => JSON.stringify({ vault: true, router: false, vaultURL: "http://m4:8765", autoReview: true, modelNames: {} }),
      call: async ({ target, method, path, body }) => {
        assert.equal(target, "vault")
        return JSON.stringify({ status: 200, body: JSON.stringify(answer(method, path, body ? JSON.parse(body) : undefined)) })
      },
      wissen: async (input) => JSON.stringify(wissen(input)),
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
  assert.match(app.host.text, /3 maskieren und merken/)
  // Second row: LoggerFactory is a false positive.
  const rows = app.host.find((node) => node.attributes.role === "group")
  assert.equal(rows.length, 3)
  await rows[1].button("Fehlalarm").click()
  await app.settle()
  assert.match(app.host.text, /2 maskieren und merken · 1 Fehlalarm/)
  await app.host.button("Übernehmen und fortfahren").click()
  await app.settle()
  const resolve = app.calls.find((call) => call.path === "/v1/review/r1/resolve")
  assert.deepEqual(resolve.body, { decisions: [{ index: 2, decision: "false_positive" }], default: "confirmed" })
  assert.equal(app.host.children.length, 0, "the dialog closed")
  assert.equal(app.calls.filter((call) => call.path.endsWith("/resolve")).length, 1, "closing after deciding does not decide again")
})

test("type chips filter; what is selected is rated at once and moves down", async () => {
  const app = start()
  await app.settle()
  await app.tick()
  await app.host.button("Person 2").click()
  await app.settle()
  assert.equal(app.host.find((node) => node.attributes.role === "group").length, 2)
  assert.equal(app.host.selection.find((node) => node.textContent === "nur dieser Chat")[0].disabled, true, "nothing selected yet")
  await app.host.check("Alle auswählen").click()
  await app.settle()
  assert.match(app.host.selection.text, /2 ausgewählt/)
  await app.host.selection.button("nur dieser Chat").click()
  await app.settle()
  assert.match(app.host.text, /Ohne Entscheidung \(0\)[\s\S]*Bewertet \(2\)/)
  assert.match(app.host.selection.text, /0 ausgewählt/)
  await app.host.button("Übernehmen und fortfahren").click()
  await app.settle()
  const resolve = app.calls.find((call) => call.path.endsWith("/resolve"))
  assert.deepEqual(resolve.body.decisions, [{ index: 1, decision: "once" }, { index: 3, decision: "once" }])
})

test("one click for everything; false positives ask first; closing without deciding masks for this chat", async () => {
  const all = start()
  await all.settle()
  await all.tick()
  await all.host.button("Alle maskieren und merken").click()
  await all.settle()
  assert.deepEqual(all.calls.find((call) => call.path.endsWith("/resolve")).body, { decisions: [], default: "confirmed" })

  const none = start()
  await none.settle()
  await none.tick()
  await none.host.button("Alle Fehlalarm").click()
  await none.settle()
  assert.match(none.host.text, /Alle 3 als Fehlalarm merken\?/)
  await none.host.button("Abbrechen").click()
  await none.settle()
  assert.equal(none.calls.filter((call) => call.path.endsWith("/resolve")).length, 0)
  await none.host.button("Alle Fehlalarm").click()
  await none.settle()
  await none.host.button("Merken").click()
  await none.settle()
  assert.equal(none.calls.find((call) => call.path.endsWith("/resolve")).body.default, "false_positive")

  const closed = start()
  await closed.settle()
  await closed.tick()
  closed.host.cleanup()
  await closed.settle()
  assert.deepEqual(closed.calls.find((call) => call.path.endsWith("/resolve")).body, { decisions: [], default: "once" })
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
  assert.deepEqual(rows[0].children.map((node) => node.textContent), ["Spalte maskieren", "Fehlalarm in diesem Chat", "nur dieser Chat"])
  assert.deepEqual(rows[0].children.map((node) => node.title),
    ["Spalte maskieren und für mich merken", "Fehlalarm, nur für diesen Chat", "Spalte nur in diesem Chat maskieren"])
  assert.deepEqual(rows[2].children.map((node) => node.textContent), ["maskieren", "Fehlalarm", "nur dieser Chat"])
  // The chip for columns shows them alone; the search finds a column by a sample value.
  await app.host.button("Ganze Spalten 2").click()
  await app.settle()
  assert.equal(app.host.find((node) => node.attributes.role === "group").length, 2)
  await app.host.button("Alle 3").click()
  await app.settle()
  await app.host.find((node) => node.attributes.role === "group")[0].button("Fehlalarm in diesem Chat").click()
  await app.settle()
  assert.match(app.host.text, /2 maskieren und merken · 1 Fehlalarm/)
  await app.host.button("Übernehmen und fortfahren").click()
  await app.settle()
  assert.deepEqual(app.calls.find((call) => call.path === "/v1/review/r1/resolve").body,
    { decisions: [{ index: 2, decision: "false_positive" }], default: "confirmed" })
})

test("all false positives: asked first, then decided for all", async () => {
  const app = start({ pending: [TABLE_REVIEW] })
  await app.settle()
  await app.tick()
  await app.host.button("Alle Fehlalarm").click()
  await app.settle()
  assert.match(app.host.text, /Alle 3 als Fehlalarm merken\?/)
  await app.host.button("Merken").click()
  await app.settle()
  assert.deepEqual(app.calls.find((call) => call.path.endsWith("/resolve")).body, { decisions: [], default: "false_positive" })
})

test("/pii lists the chat's values; a rating can be changed and reset", async () => {
  const app = start({ pending: [], findings: [
    { entity_type: "PERSON", index: 1, token: "[[PERSON_1]]", text: "Lukas Maier", surfaces: ["Lukas Maier", "L. Maier"], masked: true, rating: "confirmed" },
    { entity_type: "IBAN_CODE", index: 1, token: "[[IBAN_CODE_1]]", text: "AT61 1904 3002 3457 3201", surfaces: ["AT61 1904 3002 3457 3201"], masked: true, rating: "open" },
  ] })
  await app.settle()
  app.commands.find((command) => command.id === "review").run()
  await app.settle()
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

test("/pii keeps a rated value in its place; reset only where there is something to reset", async () => {
  const app = start({ pending: [], findings: [
    { entity_type: "PERSON", index: 1, token: "[[PERSON_1]]", text: "Lukas Maier", surfaces: ["Lukas Maier"], masked: true, rating: "confirmed" },
    { entity_type: "IBAN_CODE", index: 1, token: "[[IBAN_CODE_1]]", text: "AT61 1904 3002 3457 3201", surfaces: ["AT61 1904 3002 3457 3201"], masked: true, rating: "open" },
  ] })
  await app.settle()
  app.commands.find((command) => command.id === "review").run()
  await app.settle()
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
  { name: "Richtlinien", files: 1240, pages: 30, preset: true, writable: false, reachable: true },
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
  assert.match(app.host.text, /Dabei[\s\S]*Projekt Kreditprozess[\s\S]*412 Dateien[\s\S]*Richtlinien[\s\S]*1\.240 Dateien[\s\S]*Nicht dabei[\s\S]*Altes Archiv/)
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
