// Desktop dialog with many findings, in a real browser. The app modules (solid-js,
// ui.Button, ui.Dialog, IPC) are minimal stand-ins; the plugin's own DOM logic runs as built.
// Run: PLAYWRIGHT=/path/to/node_modules/playwright node test/gui.browser.cjs
const assert = require("node:assert/strict")
const fs = require("node:fs")
const path = require("node:path")
const { chromium } = require(process.env.PLAYWRIGHT || "playwright")

const bundle = fs.readFileSync(path.join(__dirname, "../dist/gui-experimental.cjs"), "utf8")
const KINDS = ["name", "adresse", "geburtsdatum"]
const findings = Array.from({ length: 250 }, (_, i) => ({
  id: i + 1, kind: KINDS[i % 3], status: "pending",
  surface: i === 7 ? "Quellbrunn Ostervald" : `Wert ${i + 1}`,
  context_before: "Laut Vertrag mit ", context_after: i === 7 ? " aus Pfeltenau" : " vom 3. März",
  variants: i === 7 ? [{ id: 1000, surface: "Quellbrunn Ostervald", status: "pending" }, { id: 1001, surface: "Q. Ostervald", status: "pending" }] : [],
  occurrences: i === 7 ? [{ origin_kind: "tool_result", source_key: "file:kunden.xlsx", source_label: "kunden.xlsx",
    location: { sheet: "Kunden", column: "A", row: 9 }, context_before: "A9: ", context_after: "" }] : [],
  occurrence_count: i === 7 ? 1 : 0,
}))

const page = `<!doctype html><meta charset="utf-8"><body><div id="host"></div><script>
window.calls = []; window.confirmAnswer = true
const findings = ${JSON.stringify(findings)}
const rules = []
function answer(method, path, body) {
  calls.push({ method, path, body: body ? JSON.parse(body) : null })
  if (path.startsWith('/v1/privacy/client-sessions/')) return { session_id: 'router-5-x' }
  if (path.startsWith('/v1/orchestration/moa/latest?client_session=ses_1')) return { runs: [{ id: 'moa_1', status: 'complete', duration_ms: 9000,
    events: [{ kind: 'run_started', at: 1795700000 }],
    experts: [{ model: 'deepseek/deepseek-v4.1-flash', status: 'complete', duration_ms: 2400, usage: { fresh_in: 250, out: 180 } },
              { model: 'glm-5.3-flash', status: 'failed', duration_ms: 400, http_status: 502, usage: null }],
    synthesis: { model: 'glm-5.3', status: 'complete', duration_ms: 4500, usage: { fresh_in: 500, out: 200 } } }] }
  if (path === '/v1/privacy/review/pending') return { pending: {} }
  if (path.endsWith('/review/rules') && method === 'GET') return { rules }
  if (path.endsWith('/review/rules') && method === 'POST') { const b = JSON.parse(body); rules.push({ id: rules.length + 1, ...b, matched_count: 1 }); return { rules } }
  if (path.endsWith('/review') && method === 'POST') {
    for (const d of JSON.parse(body).decisions) { const f = findings.find(x => x.id === d.id); if (f) f.status = d.decision }
    return { findings }
  }
  if (path.endsWith('/review')) return { findings: JSON.parse(JSON.stringify(findings)), counts: {} }
  return {}
}
const solid = {
  createRoot: (fn) => fn(() => {}), createComponent: (C, p) => C(p), getOwner: () => ({}), onCleanup: () => {},
}
const web = { insert: (parent, value) => { for (const v of [].concat(value)) parent.append(v) } }
let commands = []
const PluginStub = { define: (d) => d }
const IpcStub = { define: (spec) => ({ kind: 'ipc', id: spec.id, spec }) }
const S = new Proxy({}, { get: () => (x) => x })
const modules = {
  '@opencode/plugin/gui': { Plugin: PluginStub, Command: 'Command', Ipc: IpcStub },
  effect: { Schema: S }, 'solid-js': solid, 'solid-js/web': web,
  'node:fs': { readFileSync: () => '{}' }, 'node:os': { homedir: () => '/h' },
}
const require = (name) => modules[name]
const exports = {}; const module = { exports }
const process = { env: {} }
</script><script>(function (require, exports, module, process) {
${bundle.replace(/<\/script>/g, "<\\/script>")}
})(require, exports, module, process)</script><script>
const definition = exports.default
const button = (p) => { const b = document.createElement('button'); b.textContent = [].concat(p.children).join(''); b.dataset.variant = p.variant; b.onclick = p.onClick; return b }
const Dialog = (p) => { const d = document.createElement('section'); d.className = 'dialog'; d.append(p.children); const f = document.createElement('footer'); f.append(p.footer); d.append(f); return d }
let handle = null
window.ctx = {
  options: {}, toast: { show: (t) => (window.toasts = (window.toasts || []).concat(t)) },
  attention: { notify: async () => ({}) },
  dialogs: {
    open: (render) => { handle = { close: () => { document.getElementById('host').replaceChildren() } }; document.getElementById('host').replaceChildren(render(handle)); return handle },
    confirm: async (o) => { window.lastConfirm = o; return window.confirmAnswer },
  },
  ui: { Button: button, Dialog },
  sessions: { current: () => ({ id: 'ses_1' }) },
  add: (_registry, f) => commands.push(f()),
  main: () => ({ settings: async () => JSON.stringify({ configured: true, user: '', autoReview: false,
                   modelNames: { 'deepseek/deepseek-v4.1-flash': 'Rhapsody 4.1', 'glm-5.3-flash': 'Elegy 5.3', 'glm-5.3': 'Epos 5.3' } }),
                 call: async ({ method, path, body }) => JSON.stringify({ status: 200, body: JSON.stringify(answer(method, path, body)) }) }),
}
definition.setup(window.ctx)
window.openReview = () => commands[0].run()
window.openMoa = () => commands.find((c) => c.id === 'moa').run()
</script>`

;(async () => {
  const browser = await chromium.launch()
  const tab = await browser.newPage()
  const errors = []
  tab.on("pageerror", (error) => errors.push(error.message))
  await tab.setContent(page)
  if (errors.length) console.error("page errors:", errors)
  await tab.waitForTimeout(100)
  await tab.evaluate(() => window.openReview())
  await tab.waitForTimeout(300)
  const text = () => tab.locator("#host").innerText()
  const rows = () => tab.locator("#host strong").count()

  // Groups per kind, collapsed, with counts; no rows drawn.
  assert.match(await text(), /250 offen · 250 Funde/)
  assert.match(await text(), /▸ Name 84/)
  assert.equal(await tab.locator("[role=button][aria-expanded]").count(), 3, "one group per kind")
  assert.equal(await tab.getByRole("button", { name: "Korrekt", exact: true }).count(), 0, "collapsed groups draw no rows")

  // Opening a group shows 50 rows and "show more".
  await tab.locator("[role=button]", { hasText: "Name 84" }).locator("strong").click()
  await tab.waitForTimeout(50)
  assert.equal(await tab.getByRole("button", { name: "Korrekt", exact: true }).count(), 50)
  await tab.getByRole("button", { name: /Weitere anzeigen \(34\)/ }).click()
  await tab.waitForTimeout(50)
  assert.equal(await tab.getByRole("button", { name: "Korrekt", exact: true }).count(), 84)

  // Kind chip: flat list of one kind, counter x / 250.
  await tab.getByRole("button", { name: "Adresse 83", exact: true }).click()
  await tab.waitForTimeout(50)
  assert.match(await text(), /83 \/ 250 Funde/)
  assert.equal(await tab.locator("[role=button][aria-expanded]").count(), 0, "one kind: no group headers")
  await tab.getByRole("button", { name: "Filter aufheben" }).click()
  await tab.waitForTimeout(50)

  // Search covers the context and opens the matching group.
  await tab.fill("input[type=search]", "pfeltenau")
  await tab.waitForTimeout(250)
  assert.match(await text(), /1 \/ 250 Funde/)
  assert.match(await text(), /Quellbrunn Ostervald \(\+1\)/)
  assert.match(await text(), /Werkzeugergebnis · kunden\.xlsx · Blatt Kunden · Spalte A · Zeile 9/)

  // Details: variants with their own decision, rules from the occurrence.
  await tab.getByRole("button", { name: "Details ▾" }).click()
  await tab.waitForTimeout(50)
  assert.match(await text(), /Varianten \(2\)/)
  assert.match(await text(), /Diese Spalte: kunden\.xlsx · Blatt Kunden · Spalte A/)
  assert.match(await text(), /Überall in diesem Chat/)
  const before = await tab.evaluate(() => calls.length)
  const ruleRow = tab.locator("div", { hasText: /^Diese Spalte: kunden\.xlsx · Blatt Kunden · Spalte AFehlalarmKorrekt$/ })
  await ruleRow.getByRole("button", { name: "Fehlalarm" }).click()
  await tab.waitForTimeout(150)
  const rule = await tab.evaluate((n) => calls.slice(n).find((c) => c.method === "POST" && c.path.endsWith("/rules")), before)
  assert.deepEqual(rule.body, { decision: "false_positive", scope: "column", source_key: "file:kunden.xlsx", sheet: "Kunden", column: "A" })

  // Bulk on the filtered set only.
  await tab.fill("input[type=search]", "wert 24")
  await tab.waitForTimeout(250)
  const shown = Number((await text()).match(/(\d+) \/ 250 Funde/)[1])
  await tab.getByRole("button", { name: new RegExp(`Angezeigte korrekt \\(${shown}\\)`) }).click()
  await tab.waitForTimeout(150)
  const decided = await tab.evaluate(() => calls.filter((c) => c.method === "POST" && c.path.endsWith("/review")).flatMap((c) => c.body.decisions))
  assert.equal(decided.length, shown)
  assert.ok(decided.every((d) => d.decision === "confirmed"))

  // "False positive" asks first; cancelling sends nothing; confirmed goes in blocks of 200.
  await tab.fill("input[type=search]", "")
  await tab.waitForTimeout(250)
  await tab.evaluate(() => { window.confirmAnswer = false })
  const posts = () => tab.evaluate(() => calls.filter((c) => c.method === "POST" && c.path.endsWith("/review")).length)
  const postsBefore = await posts()
  await tab.getByRole("button", { name: /^Angezeigte Fehlalarm/ }).click()
  await tab.waitForTimeout(100)
  assert.equal(await posts(), postsBefore, "cancel sends no decision")
  assert.match(await tab.evaluate(() => window.lastConfirm.title), /Werte als Fehlalarm markieren\?/)
  await tab.evaluate(() => { window.confirmAnswer = true })
  await tab.getByRole("button", { name: /^Angezeigte Fehlalarm/ }).click()
  await tab.waitForTimeout(200)
  const blocks = await tab.evaluate((n) => calls.filter((c) => c.method === "POST" && c.path.endsWith("/review")).slice(n).map((c) => c.body.decisions.length), postsBefore)
  assert.ok(blocks.length >= 2 && blocks.every((size) => size <= 200), "blocks of at most 200: " + blocks)
  assert.match(await text(), /^0 offen/)

  // Rules panel: the created rule is listed and revocable; no votes section.
  await tab.getByRole("button", { name: "Chat-Regeln" }).click()
  await tab.waitForTimeout(150)
  assert.match(await text(), /Fehlalarm · kunden\.xlsx · Blatt S?.*Spalte A|Fehlalarm · Quelle|Fehlalarm · file:kunden\.xlsx/)
  assert.equal(await tab.getByRole("button", { name: "Widerrufen", exact: true }).count(), 1)
  assert.doesNotMatch(await text(), /Eigene Bewertungen/)

  // MoA details: one box per run, display names, failure with HTTP status, no texts.
  await tab.evaluate(() => window.openMoa())
  await tab.waitForTimeout(150)
  assert.match(await text(), /MoA ✗|MoA ✓ 9,0 s · Rhapsody 4\.1 ✓ 2,4 s · Elegy 5\.3 ✗ 502 0,4 s · Synthese Epos 5\.3 ✓ 4,5 s/)
  assert.match(await text(), /Rhapsody 4\.1 {2}✓ {2}2,4 s · 250 → 180 Token/)
  assert.match(await text(), /Entwürfe selbst speichert der Router nicht/)
  assert.equal(await tab.getByRole("button", { name: "Schließen", exact: true }).count(), 1)

  assert.deepEqual(errors, [])
  await browser.close()
  console.log("gui ok")
})().catch((error) => { console.error(error); process.exit(1) })
