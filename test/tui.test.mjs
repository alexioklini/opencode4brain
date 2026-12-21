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

function start({ findings = [], decisions = [], paged = false, rules = [], sessions = {}, model = null, client } = {}) {
  const calls = []
  const state = { findings, decisions, rules }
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
      answer = { values: list.length, open: list.filter((finding) => finding.rating === "open").length,
        auto: list.filter((finding) => finding.auto).length }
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
    } else if (path.startsWith("/v1/decisions?") && paged) {
      // The service pages, filters and sorts.
      const query = new URLSearchParams(path.split("?")[1])
      const levels = (query.get("level") || "").split(",").filter(Boolean)
      let list = state.decisions.filter((item) => (!levels.length || levels.includes(item.level))
        && (!query.get("q") || (item.text || "").toLowerCase().includes(query.get("q").toLowerCase())))
      if (query.get("sort") === "created_at") list = [...list].sort((a, b) => a.created_at.localeCompare(b.created_at) * (query.get("order") === "desc" ? -1 : 1))
      const offset = Number(query.get("offset") || 0), limit = Number(query.get("limit") || 100)
      const counts = { session: 0, user: 0, team: 0, global: 0 }
      for (const item of state.decisions) counts[item.level]++
      answer = { decisions: list.slice(offset, offset + limit), total: list.length, counts }
    } else if (path.startsWith("/v1/decisions") && init.method === "GET") answer = { decisions: state.decisions }
    else if (path === "/v1/decisions/reset-matching") {
      const before = state.decisions.length
      state.decisions = state.decisions.filter((item) => item.own === false || (body.level.length && !body.level.includes(item.level)))
      answer = { reset: before - state.decisions.length, kept: state.decisions.length }
    } else if (path === "/v1/decisions") {
      for (const decision of body.decisions) {
        const finding = state.findings.find((item) => item.text === decision.text)
        if (finding) finding.rating = decision.decision === "reset" ? "open" : decision.decision
        if (decision.decision === "reset") state.decisions = state.decisions.filter((item) => item.text !== decision.text)
      }
      answer = { status: "ok" }
    } else if (path.startsWith("/v1/column-rules")) answer = { rules: state.rules }
    else if (path.endsWith("/mode")) {
      if (init.method === "PUT") state.mode = body.mode
      answer = { mode: state.mode || "ask", chosen: init.method === "PUT", auto_values: state.mode === "ask" ? 2 : 0 }
    }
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
    options: { vaultURL: "http://vault", vaultKey: "k", autoReview: true, localModels: ["llmrouter/canto-4"] },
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
      session: { get: (id) => (id === "ses_1" || sessions[id] ? { id, title: sessions[id], location: { directory: "/work/kredit" }, ...(model ? { model } : {}) } : undefined),
        sync: async () => {} } },
    attention: { notify: async () => {} },
    ...(client ? { client } : {}),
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
  // The rows of values, without those on top that stand for a key (Suchen …, Treffer markieren …).
  const values = (d) => d.options.options.filter((option) => !/^(do|find):/.test(String(option.value)))
  return { calls, state, toasts, listeners, dialog, choose, press, titles, values, run: (id, input) => commands.find((c) => c.id === id).run(input) }
}

test("review: Tab and alt+a mark, ctrl+f rates what is marked, which stays in its place; Enter decides", async () => {
  const app = start()
  app.listeners["rpc.opencode4brain.review"]({ data: { sessionID: "ses_1", reviewID: "r1" } })
  let d = await app.dialog()
  assert.match(d.options.title, /3 neue Funde · die Anfrage wartet/)
  assert.ok(app.values(d).filter((o) => typeof o.value === "number").every((o) => o.category.startsWith("Ohne Entscheidung")))
  // On top: the two entries that finish, then the two that only set every rating.
  assert.deepEqual(d.options.options.slice(0, 4).map((o) => o.title), ["✔ In allen Chats", "✔ Nur dieser Chat", "Alle maskieren", "Alle Fehlalarm"])
  assert.equal(d.options.current, "scope:all")
  assert.equal(d.options.placeholder, "Enter: maskieren ↔ Fehlalarm")
  assert.ok(!d.options.actions.some((a) => a.bind === "ctrl+o"), "no third rating")
  await app.press("tab", 1)
  await app.press("tab", 3)
  d = await app.dialog()
  assert.match(d.options.title, /2 markiert/)
  assert.deepEqual(d.options.options.filter((o) => o.title.startsWith("✓ ")).map((o) => o.value), [1, 3])
  assert.equal(d.options.actions.find((a) => a.bind === "ctrl+f").title, "Markierte Fehlalarm")
  await app.press("ctrl+f")
  d = await app.dialog()
  assert.ok(!/markiert/.test(d.options.title), "the marks are used up")
  // Rated in the dialog: the values stay where they are, with their new rating; nothing jumps.
  assert.ok(!d.options.options.some((o) => o.value === "part:decided"), "no part „Bewertet“ while the dialog is open")
  assert.deepEqual(app.values(d).filter((o) => typeof o.value === "number").map((o) => [o.value, o.footer]),
    [[1, "Fehlalarm"], [3, "Fehlalarm"], [2, "(maskieren)"]])
  assert.ok(app.values(d).filter((o) => typeof o.value === "number").every((o) => o.category.startsWith("Ohne Entscheidung")))
  // alt+a (or the row „Treffer markieren …“): everything shown that contains a text.
  await app.choose("do:match")
  await app.choose("logger")
  d = await app.dialog()
  assert.deepEqual(d.options.options.filter((o) => o.title.startsWith("✓ ")).map((o) => o.value), [2])
  await app.press("ctrl+f")
  // Enter on a decided value goes back and forth between the two.
  await app.choose(3)
  d = await app.dialog()
  assert.equal(d.options.options.find((o) => o.value === 3).footer, "maskieren")
  assert.equal(d.options.current, 3, "the cursor stays on it")
  assert.equal(d.options.options.find((o) => o.value === "scope:chat").description, "1 maskieren · 2 Fehlalarm")
  await app.choose("scope:chat")
  await new Promise((resolve) => setTimeout(resolve, 10))
  const resolve = app.calls.find((call) => call.path.endsWith("/resolve"))
  assert.deepEqual(resolve.body, { decisions: [{ index: 1, decision: "once_false_positive" }, { index: 2, decision: "once_false_positive" },
    { index: 3, decision: "once" }], default: "once" })
})

test("review: Enter rates the value under the cursor, again and again – it stays in its place", async () => {
  const app = start()
  app.listeners["rpc.opencode4brain.review"]({ data: { sessionID: "ses_1", reviewID: "r1" } })
  const footers = []
  for (let i = 0; i < 3; i++) {
    await app.choose(2)
    const d = await app.dialog()
    const row = d.options.options.find((o) => o.value === 2)
    assert.ok(row, "still shown")
    assert.match(row.category, /^Ohne Entscheidung/)
    assert.equal(d.options.current, 2, "the cursor stays on it")
    footers.push(row.footer)
  }
  assert.deepEqual(footers, ["maskieren", "Fehlalarm", "maskieren"])
  assert.equal((await app.dialog()).options.options.find((o) => o.value === 1).footer, "(maskieren)", "the next value untouched")
})

test("review without marks: ctrl+f and »Alle …« set every rating, nothing is decided until a finishing entry", async () => {
  const app = start()
  app.listeners["rpc.opencode4brain.review"]({ data: { sessionID: "ses_1", reviewID: "r1" } })
  await app.press("ctrl+f")
  let d = await app.dialog()
  assert.notEqual(d.kind, "confirm", "nothing to confirm: nothing is executed")
  assert.equal(app.calls.filter((call) => call.path.endsWith("/resolve")).length, 0)
  assert.deepEqual(app.values(d).filter((o) => typeof o.value === "number").map((o) => o.footer), ["Fehlalarm", "Fehlalarm", "Fehlalarm"])
  await app.choose("all:confirmed")
  d = await app.dialog()
  assert.deepEqual(app.values(d).filter((o) => typeof o.value === "number").map((o) => o.footer), ["maskieren", "maskieren", "maskieren"])
  await app.choose("all:false_positive")
  await app.choose("scope:all")
  await new Promise((resolve) => setTimeout(resolve, 10))
  assert.deepEqual(app.calls.find((call) => call.path.endsWith("/resolve")).body.decisions.map((entry) => entry.decision),
    ["false_positive", "false_positive", "false_positive"])
})

test("review closed with Escape: everything masked for this chat, the rows' Fehlalarm ignored", async () => {
  const app = start()
  app.listeners["rpc.opencode4brain.review"]({ data: { sessionID: "ses_1", reviewID: "r1" } })
  await app.choose("all:false_positive")
  await app.choose(undefined)
  await new Promise((resolve) => setTimeout(resolve, 10))
  const resolves = app.calls.filter((call) => call.path.endsWith("/resolve"))
  assert.equal(resolves.length, 1)
  assert.deepEqual(resolves[0].body, { decisions: [], default: "once" })
  assert.ok(app.toasts.some((toast) => toast.message === "Nur für diesen Chat maskiert."))
})

test("/pii in a chat »Automatisch schützen«: values masked without asking are „automatisch geschützt“, no open question", async () => {
  const person = (index, more) => ({ entity_type: "PERSON", index, order: index, token: `[[PERSON_${index}]]`, text: "Person " + index,
    surfaces: ["Person " + index], masked: true, rating: "open", auto: true, reason: "", ...more })
  const app = start({ findings: [person(1), person(2), person(3, { rating: "confirmed", auto: undefined })] })
  app.run("opencode4brain.review")
  const d = await app.dialog()
  assert.match(d.options.title, /3 Werte · 2 automatisch geschützt/)
  assert.doesNotMatch(d.options.title, /ohne Entscheidung/)
  assert.equal(d.options.options.find((o) => o.value === "part:open").category, "Automatisch geschützt (2)")
  assert.equal(d.options.options.find((o) => o.value === "part:decided").category, "Bewertet (1)")
  assert.match(d.options.options.find((o) => o.title === "Person 1").footer, /^automatisch geschützt · maskiert/)
  assert.equal(d.options.actions.find((a) => a.bind === "ctrl+g").title, "Geschützte maskieren")
  await app.press("ctrl+g")
  await app.dialog()
  const rated = app.calls.filter((call) => call.method === "POST" && call.path === "/v1/decisions").at(-1)
  assert.deepEqual(rated.body.decisions.map((x) => x.text + "=" + x.decision), ["Person 1=confirmed", "Person 2=confirmed"])
})

test("/pii: mark, rate the marked at once; a whole column rated from its line", async () => {
  const person = (index, more) => ({ entity_type: "PERSON", index, order: index, token: `[[PERSON_${index}]]`, text: "Person " + index,
    surfaces: ["Person " + index], masked: true, rating: "open", reason: "", ...more })
  const app = start({ findings: [person(1), person(2), person(3), person(10, { rating: "confirmed", reason: "column", col: { key: "c1", label: "Nachname" } })] })
  app.run("opencode4brain.review")
  let d = await app.dialog()
  assert.match(d.options.title, /3 Werte · 3 ohne Entscheidung|4 Werte · 3 ohne Entscheidung/)
  assert.ok(!d.options.options.some((o) => String(o.value).startsWith("group:")), "Bewertet starts closed")
  assert.equal(d.options.options.find((o) => o.value === "part:decided").category, "Bewertet (1)")
  await app.choose("part:decided")
  d = await app.dialog()
  const column = d.options.options.find((o) => String(o.value).startsWith("group:"))
  assert.equal(column.title, "Spalte „Nachname“ · 1 Wert")
  assert.equal(column.category, "Bewertet (1)")
  await app.press("tab", 0)
  await app.press("tab", 2)
  d = await app.dialog()
  assert.equal(d.options.actions.find((a) => a.bind === "ctrl+g").title, "Markierte maskieren")
  await app.press("ctrl+g")
  await app.dialog()
  const rated = app.calls.filter((call) => call.method === "POST" && call.path === "/v1/decisions").at(-1)
  assert.deepEqual(rated.body.decisions.map((x) => x.text + "=" + x.decision), ["Person 1=confirmed", "Person 3=confirmed"])
  d = await app.dialog()
  // Rated: they stay in their part (with their rating) until /pii is opened anew.
  assert.deepEqual(d.options.options.filter((o) => o.category === "Ohne Entscheidung (1)").map((o) => o.title),
    ["▾ Zuklappen", "Person 1", "Person 2", "Person 3"])
  assert.match(d.options.options.find((o) => o.title === "Person 1").footer, /^bestätigt/)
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

test("remembered decisions (older service): mark several, reset them at once", async () => {
  const app = start({ decisions: [
    { scope_id: "GLOBAL", entity_type: "PERSON", text: "Lukas Maier", decision: "confirmed", level: "user" },
    { scope_id: "GLOBAL", entity_type: "PERSON", text: "Anna Berger", decision: "false_positive", level: "user" },
    { scope_id: "GLOBAL", entity_type: "IBAN_CODE", text: "AT61", decision: "confirmed", level: "user" },
  ] })
  app.run("opencode4brain.review")
  await app.press("ctrl+d")
  await app.press("alt+a")
  await app.choose("berger")
  await app.press("alt+a")
  await app.choose("maier")
  let d = await app.dialog()
  assert.match(d.options.title, /2 markiert/)
  await app.press("ctrl+r")
  const asked = await app.dialog()
  assert.equal(asked.options.message, "2 Entscheidungen zurücksetzen?")
  await app.choose(true)
  d = await app.dialog()
  assert.deepEqual(app.values(d).map((o) => o.title), ["AT61"])
  const resets = app.calls.filter((call) => call.method === "POST" && call.path === "/v1/decisions").map((call) => call.body.decisions[0].text)
  assert.deepEqual(resets.sort(), ["Anna Berger", "Lukas Maier"])
})

test("remembered decisions: columns, chat titles, pages, sort by date, Gültigkeit; others' not to reset", async () => {
  const many = Array.from({ length: 130 }, (_, i) => ({ scope_id: "ses_" + (i % 2 ? "2" : "1"), level: "session", entity_type: "PERSON",
    text: "Wert " + i, decision: "confirmed", created_at: `2026-02-${String(1 + (i % 28)).padStart(2, "0")} 10:00:00`, own: true }))
  const app = start({ paged: true, sessions: { ses_1: "Kreditantrag Huber" }, rules: [
    { id: 5, label: "IBAN", entity_type: "IBAN_CODE", decision: "confirmed", level: "global", own: false, created_at: "2026-01-02 09:00:00" },
  ], decisions: [
    { scope_id: "team:1", level: "team", name: "Buchhaltung", entity_type: "PERSON", text: "Team-Wert", decision: "false_positive", created_at: "2026-03-01 08:00:00", own: false },
    { scope_id: "GLOBAL", level: "user", entity_type: "PERSON", text: "Meiner", decision: "confirmed", created_at: "2026-03-02 08:00:00", own: true },
    ...many,
  ] })
  app.run("opencode4brain.review")
  await app.press("ctrl+d")
  let d = await app.dialog()
  assert.equal(d.options.title, "Gemerkte Entscheidungen · 133")
  assert.deepEqual(d.options.options.slice(0, 4).map((o) => o.title),
    ["Suchen …", "Gültigkeit …", "Treffer markieren …", "Alle gefundenen zurücksetzen (131)"])
  const rows = app.values(d)
  assert.equal(rows.length, 102, "the rule, a page of 100 and „Weitere laden“")
  assert.deepEqual([rows[0].title, rows[0].description, rows[0].footer], ["Spalte „IBAN“", "IBAN · maskieren · Für alle", "02.01.2026"])
  assert.equal(rows[1].description, "Person · Fehlalarm · Team Buchhaltung")
  assert.equal(rows[2].description, "Person · maskieren · Alle meine Chats")
  assert.equal(rows[3].description, "Person · maskieren · Kreditantrag Huber")
  assert.equal(rows[4].description, "Person · maskieren · Ein Chat", "a chat without a title")
  assert.equal(rows.at(-1).title, "Weitere laden (32)")
  // Not the user's: no mark, no reset.
  await app.press("tab", 1)
  d = await app.dialog()
  assert.ok(!/markiert/.test(d.options.title))
  await app.choose(1)
  d = await app.dialog()
  assert.equal(d.kind, "select", "nothing asked for a team's decision")
  // The next page is appended.
  await app.choose("more")
  d = await app.dialog()
  assert.equal(app.values(d).length, 133)
  assert.match(app.calls.filter((call) => call.path.startsWith("/v1/decisions?")).at(-1).path, /offset=100/)
  // ctrl+s: Inhalt, Art, Bewertung, Gültigkeit, Bewertet am (newest first) – asked of the service.
  for (let i = 0; i < 5; i++) await app.press("ctrl+s")
  d = await app.dialog()
  assert.match(d.options.title, /sortiert: Bewertet am/)
  assert.match(app.calls.filter((call) => call.path.startsWith("/v1/decisions?")).at(-1).path, /sort=created_at&order=desc/)
  assert.equal(app.values(d)[1].title, "Meiner")
  // Gültigkeit: one of them.
  await app.press("alt+g")
  const levels = await app.dialog()
  assert.deepEqual(levels.options.options.map((o) => o.title), ["✓ Alle", "Alle meine Chats", "Team", "Für alle", "Einzelne Chats"])
  assert.equal(levels.options.options[1].footer, "1")
  await app.choose("user")
  await app.choose(undefined)
  d = await app.dialog()
  assert.match(app.calls.filter((call) => call.path.startsWith("/v1/decisions?")).at(-1).path, /level=user/)
  assert.deepEqual(app.values(d).map((o) => o.title), ["Meiner"])
  // Everything found: only the user's own.
  assert.equal(d.options.actions.find((a) => a.bind === "alt+r").title, "Alle gefundenen zurücksetzen (1)")
  await app.press("alt+r")
  await app.choose(true)
  await app.dialog()
  assert.deepEqual(app.calls.find((call) => call.path === "/v1/decisions/reset-matching").body, { q: "", level: ["user"] })
})

test("remembered decisions: rows for search, Gültigkeit and reset; typing searches all; hidden values", async () => {
  const app = start({ paged: true, rules: [
    { id: 7, label: "Nachname", entity_type: "PERSON", decision: "confirmed", level: "user", own: true, created_at: "2026-01-02 09:00:00" },
  ], decisions: [
    { scope_id: "GLOBAL", level: "user", entity_type: "PERSON", text: "Lukas Maier", decision: "confirmed", own: true, created_at: "2026-03-02 08:00:00" },
    { scope_id: "GLOBAL", level: "global", entity_type: "PERSON", text: null, hidden: true, decision: "confirmed", own: false, created_at: "2026-03-01 08:00:00" },
    { scope_id: "GLOBAL", level: "global", entity_type: "PERSON", text: null, hidden: true, decision: "confirmed", own: false, created_at: "2026-03-01 08:00:00" },
  ] })
  app.run("opencode4brain.review")
  await app.press("ctrl+d")
  let d = await app.dialog()
  assert.deepEqual(app.values(d).map((o) => o.title), ["Spalte „Nachname“", "Lukas Maier", "••••", "••••"])
  // Hidden values: not to mark, nothing asked on Enter.
  await app.press("tab", 2)
  d = await app.dialog()
  assert.ok(!/markiert/.test(d.options.title))
  // Typing: the first row searches all remembered decisions, below the loaded ones that hold it.
  const found = d.options.search("  maier ", d.options.options)
  assert.deepEqual(found.map((o) => o.title), ["Alle durchsuchen: „maier“", "Lukas Maier"])
  await app.choose(found[0].value)
  d = await app.dialog()
  assert.match(app.calls.filter((call) => call.path.startsWith("/v1/decisions?")).at(-1).path, /q=maier(&|$)/)
  assert.match(d.options.title, /„maier“/)
  // „Suchen …“: kept as typed, trimmed for the query, at most 100 characters.
  await app.choose("do:search")
  const asked = await app.dialog()
  assert.equal(asked.kind, "prompt")
  await app.choose("x".repeat(150))
  assert.match(app.calls.filter((call) => call.path.startsWith("/v1/decisions?")).at(-1).path, new RegExp(`q=x{100}(&|$)`))
  await app.choose("do:search")
  await app.choose("")
  // „Gültigkeit …“ opens the same choice as alt+g.
  await app.choose("do:levels")
  assert.equal((await app.dialog()).options.title, "Gültigkeit")
  await app.choose(undefined)
  // „Alle gefundenen zurücksetzen (n)“: the toast counts the column rule as well.
  d = await app.dialog()
  const all = d.options.options.find((o) => o.value === "do:all")
  assert.equal(all.title, "Alle gefundenen zurücksetzen (2)")
  await app.choose("do:all")
  await app.choose(true)
  await app.dialog()
  assert.ok(app.calls.some((call) => call.method === "DELETE" && call.path === "/v1/column-rules/7"))
  assert.equal(app.toasts.at(-1).message, "2 zurückgesetzt.")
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
  { name: "Richtlinien", description: "Richtlinien des Hauses", files: 1240, pages: 30, preset: true, writable: false, reachable: true },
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
      ["Dabei", "Richtlinien", "Richtlinien des Hauses", "an"],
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

test("/pii-modus: automatic for this chat, a notice after masking; back to asking offers to look at the values", async () => {
  const app = start()
  app.state.mode = "ask"
  app.run("opencode4brain.mode")
  const picker = await app.dialog()
  assert.deepEqual(picker.options.options.map((option) => option.title), ["Ich entscheide", "Automatisch"])
  assert.equal(picker.options.current, "ask")
  await app.choose("auto")
  assert.deepEqual(app.calls.filter((call) => call.path === "/v1/sessions/ses_1/mode").map((call) => call.method), ["GET", "PUT"])
  assert.equal(app.state.mode, "auto")
  app.listeners["rpc.opencode4brain.masked"]({ data: { sessionID: "ses_1", count: 3 } })
  app.listeners["rpc.opencode4brain.masked"]({ data: { sessionID: "ses_other", count: 5 } })
  assert.deepEqual(app.toasts.filter((toast) => toast.title === "PII-Schutz").map((toast) => toast.message), ["Automatisch.", "3 neue Werte geschützt"])
  app.run("opencode4brain.mode")
  await app.choose("ask")
  const question = await app.dialog()
  assert.equal(question.kind, "confirm")
  assert.equal(question.options.message, "2 Werte wurden in diesem Chat automatisch geschützt. Jetzt prüfen oder so behalten?")
  await app.choose(true)
  await app.dialog()                                      // the chat's values, as with /pii
  assert.ok(app.calls.some((call) => call.path.includes("/v1/sessions/ses_1/findings")))
})

test("/pii-modus with a local model: nothing to choose, a note instead", async () => {
  const app = start({ model: { providerID: "llmrouter", id: "canto-4" } })
  app.run("opencode4brain.mode")
  await new Promise((resolve) => setTimeout(resolve, 10))
  assert.deepEqual(app.toasts.map((toast) => toast.message), ["Lokales Modell – die Nachrichten dieses Chats werden nicht geprüft."])
  assert.ok(!app.calls.some((call) => call.path.endsWith("/mode")))
})

test("/pii-modus: »Behalten« after switching back keeps the automatic values as decided for this chat", async () => {
  const app = start()
  app.state.mode = "auto"
  app.run("opencode4brain.mode")
  await app.dialog()
  await app.choose("ask")
  await app.dialog()
  await app.choose(false)
  await new Promise((resolve) => setTimeout(resolve, 10))
  assert.ok(app.calls.some((call) => call.path === "/v1/sessions/ses_1/mode/keep"))
  assert.ok(!app.calls.some((call) => call.path.includes("/v1/sessions/ses_1/findings")))
})

// A stand-in for brain-mail (never the real program): answers the outbox commands of the window
// from a file beside it and writes every call down with the kind of release it got.
function fakeBrainMail(view) {
  const config = mkdtempSync(path.join(os.tmpdir(), "o4b-mail-"))
  const bin = path.join(config, "opencode", "mail-kalender", "bin")
  mkdirSync(bin, { recursive: true })
  writeFileSync(path.join(config, "opencode", "brain-mail.key"), "ab".repeat(32) + "\n")
  writeFileSync(path.join(bin, "view.json"), JSON.stringify(view))
  writeFileSync(path.join(bin, "brain-mail"), `#!/usr/bin/env node
const fs = require("fs"), path = require("path")
const here = __dirname, args = process.argv.slice(2)
fs.appendFileSync(path.join(here, "calls.jsonl"), JSON.stringify({ args, kind: String(process.env.BRAIN_MAIL_FREIGABE || "").split(".")[0] }) + "\\n")
const view = JSON.parse(fs.readFileSync(path.join(here, "view.json"), "utf8"))
if (args[1] === "aendern") {
  const text = fs.readFileSync(args[4], "utf8")
  view.inhalt.betreff = (/^Betreff: (.*)$/m.exec(text) || [])[1] || view.inhalt.betreff
  view.hash = "h2"
  fs.writeFileSync(path.join(here, "view.json"), JSON.stringify(view))
}
if (args[1] === "senden" && args[4] !== view.hash) { console.log(JSON.stringify({ ok: false, fehler: "Geändert." })); process.exit(2) }
console.log(JSON.stringify(args[1] === "zeigen" ? view : { ok: true }))
`, { mode: 0o755 })
  return { env: config, calls: () => readFileSync(path.join(bin, "calls.jsonl"), "utf8").trim().split("\n").map((line) => JSON.parse(line)) }
}

const DRAFT = { id: "a-0123456789abcdef", status: "wartet", art: "mail-neu", hash: "h1", empfaenger: ["erika@firma.example"],
  inhalt: { art: "mail-neu", an: ["erika@firma.example"], betreff: "Angebot Mai", text: "Hallo Erika,\nanbei." } }

test("a waiting draft: shown with recipients and text, changed, then sent with the hash it showed", { skip: process.platform === "win32" }, async () => {
  const mail = fakeBrainMail(DRAFT)
  const before = process.env.XDG_CONFIG_HOME
  process.env.XDG_CONFIG_HOME = mail.env
  try {
    const app = start()
    app.listeners["rpc.opencode4brain.mail"]({ data: { sessionID: "ses_other", id: DRAFT.id } })
    app.listeners["rpc.opencode4brain.mail"]({ data: { sessionID: "ses_1", id: DRAFT.id } })
    let d = await app.dialog()
    assert.equal(d.options.title, "Mail senden?")
    assert.deepEqual(d.options.options.slice(0, 4).map((o) => o.title), ["✔ Senden", "Ändern …", "Verwerfen", "Später"])
    assert.deepEqual(d.options.options.filter((o) => o.category).map((o) => [o.category, o.title]),
      [["Empfänger", "erika@firma.example"], ["Betreff", "Angebot Mai"], ["Text", "Hallo Erika,"], ["Text", "anbei."]])
    await app.choose("edit")
    await app.choose("betreff")
    d = await app.dialog()
    assert.equal(d.options.value, "Angebot Mai")
    await app.choose("Angebot Juni")
    d = await app.dialog()
    assert.ok(d.options.options.some((o) => o.title === "Angebot Juni"), "shown again after the change")
    await app.choose("send")
    await new Promise((resolve) => setTimeout(resolve, 300))
    const calls = mail.calls()
    assert.deepEqual(calls.map((c) => c.args.slice(0, 2).join(" ")), ["ausgang zeigen", "ausgang aendern", "ausgang zeigen", "ausgang senden"], "only the chat shown")
    assert.ok(calls.every((c) => c.kind === "fenster"), "the window's own release")
    assert.deepEqual(calls[3].args.slice(3, 5), ["--hash", "h2"])
    assert.equal(app.toasts.at(-1).message, "Gesendet.")
  } finally {
    if (before === undefined) delete process.env.XDG_CONFIG_HOME
    else process.env.XDG_CONFIG_HOME = before
  }
})

test("Belege: one short line after the answer, only in its chat and only when the check is done", async () => {
  const app = start()
  const on = app.listeners["rpc.opencode4brain.belege"]
  on({ data: { sessionID: "ses_other", entry: { kind: "pruefung", summary: "1 belegt", counts: { belegt: 1 } } } })
  on({ data: { sessionID: "ses_1", entry: { kind: "laeuft", messageID: "m1" } } })
  assert.equal(app.toasts.filter((t) => t.title === "Belege").length, 0)
  on({ data: { sessionID: "ses_1", entry: { kind: "pruefung", summary: "3 belegt · 1 ohne Beleg · 1 Widerspruch", counts: { belegt: 3, ohne: 1, widerspruch: 1 } } } })
  const shown = app.toasts.filter((t) => t.title === "Belege")
  assert.deepEqual(shown.map((t) => [t.message, t.variant]), [["3 belegt · 1 ohne Beleg · 1 Widerspruch", "warning"]])
  on({ data: { sessionID: "ses_1", entry: { kind: "pruefung", quellenlos: true, summary: "2 Aussagen ohne Quelle", counts: { ohne: 2 } } } })
  assert.equal(app.toasts.filter((t) => t.title === "Belege").at(-1).message, "2 Aussagen ohne Quelle – stammen nicht aus gelesenen Unterlagen")
})

test("/pruefen: the cost first; »Prüfen« starts the Prüfer on the chat's newest answer, »Abbrechen« nothing", async () => {
  const sent = []
  const client = {
    experimental: { session: { export: async () => ({ messages: [{ type: "user", id: "u1" }, { type: "assistant", id: "m9", content: [{ type: "text", text: "x".repeat(300) }] }] }) } },
    session: { command: async (args) => { sent.push(args) } },
  }
  const app = start({ client })
  app.run("opencode4brain.pruefen", "")
  let d = await app.dialog()
  assert.equal(d.kind, "confirm")
  assert.match(d.options.message, /^Gründlich prüfen kostet (etwa \d+,\d ct|weniger als 0,1 ct)\. Starten\?$/)
  assert.deepEqual(d.options.label, { confirm: "Prüfen", cancel: "Abbrechen" })
  d.resolve(false)
  await new Promise((resolve) => setTimeout(resolve, 10))
  assert.equal(sent.length, 0)
  app.run("opencode4brain.pruefen", '"Bericht Q1.xlsx"')
  d = await app.dialog()
  d.resolve(true)
  await new Promise((resolve) => setTimeout(resolve, 10))
  assert.deepEqual(sent, [{ sessionID: "ses_1", name: "belege-pruefer", text: "Prüfauftrag m9\nBericht Q1.xlsx" }])
  assert.ok(app.toasts.some((t) => t.title === "Gründlich prüfen" && /läuft/.test(t.message)))
})
