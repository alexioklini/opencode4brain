// Context and cost in Brain Agent's title bar (setup/ui/kontext-core.js, drawn by kontext.js): the
// pill moves with every answer step, the amounts too, the base from the service wins once it comes.
import test from "node:test"
import assert from "node:assert/strict"
import fs from "node:fs"
import vm from "node:vm"

const ctx = { window: {}, Intl }
vm.runInNewContext(fs.readFileSync(new URL("../setup/ui/kontext-core.js", import.meta.url), "utf8"), ctx)
const M = ctx.window.brainMeter
const read = (f) => fs.readFileSync(new URL("../setup/ui/" + f, import.meta.url), "utf8")
const tok = (input, output = 0, read = 0) => ({ input, output, reasoning: 0, cache: { read, write: 0 } })
const base = (o = {}) => ({ used: 20000, limit: 100000, buffer: 16000, fixed: 12000, last: "msg_010", cost_usd: 0.117, router: false, ...o })

test("thresholds: blue below 60 %, orange to 85 %, red from 85 %; budget orange from 80 %, red from 100 %", () => {
  assert.equal(M.level(0.59, M.CTX_WARN, M.CTX_FULL), "ok")
  assert.equal(M.level(0.60, M.CTX_WARN, M.CTX_FULL), "warn")
  assert.equal(M.level(0.85, M.CTX_WARN, M.CTX_FULL), "full")
  assert.equal(M.level(0.79, M.COST_WARN, M.COST_FULL), "ok")
  assert.equal(M.level(0.8, M.COST_WARN, M.COST_FULL), "warn")
  assert.equal(M.level(1, M.COST_WARN, M.COST_FULL), "full")
})

test("a sequence of steps moves the pill and the chat's cost at every step", () => {
  const c = M.chat()
  M.setBase(c, base())
  const rate = 1.17
  let x = M.context(c)
  assert.equal(x.used, 20000)
  assert.equal(x.level, "ok")
  assert.equal(M.chatEUR(c, rate).toFixed(4), "0.1000")
  const seen = []
  for (const [id, used, cost] of [["msg_011", 45000, 0.0117], ["msg_012", 65000, 0.0234], ["msg_013", 90000, 0.0351]]) {
    assert.equal(M.addStep(c, { id, tokens: tok(used - 1000, 500, 500), cost }), true)
    x = M.context(c)
    seen.push([x.used, x.level, M.chatEUR(c, rate).toFixed(2)])
  }
  assert.deepEqual(seen, [[45000, "ok", "0.11"], [65000, "warn", "0.13"], [90000, "full", "0.16"]])
  // the same step twice (the event and a refetch) and a step already in the base count once
  assert.equal(M.addStep(c, { id: "msg_013", tokens: tok(1), cost: 1 }), false)
  assert.equal(M.addStep(c, { id: "msg_009", tokens: tok(1), cost: 1 }), false)
  // the base comes again: it has the steps now, the later ones stay on top
  M.addStep(c, { id: "msg_014", tokens: tok(91000), cost: 0.01 })
  M.setBase(c, base({ used: 90000, last: "msg_013", cost_usd: 0.1872, router: true, router_eur: 0.15 }))
  assert.deepEqual([...Object.keys(c.steps)], ["msg_014"])
  assert.equal(M.context(c).used, 91000)
  assert.equal(M.chatEUR(c, rate).toFixed(4), (0.15 + 0.01 / rate).toFixed(4))
})

test("the parts of the context fill the limit; the buffer shrinks when the context runs into it", () => {
  const c = M.chat()
  M.setBase(c, base({ used: 40000 }))
  let x = M.context(c)
  assert.deepEqual([x.fixed, x.messages, x.buffer, x.free], [12000, 28000, 16000, 44000])
  M.setBase(c, base({ used: 92000 }))
  x = M.context(c)
  assert.deepEqual([x.buffer, x.free], [8000, 0])
  // a new chat: empty pill; no limit known: no pill
  M.setBase(c, base({ used: 0, fixed: 0, last: "" }))
  assert.equal(M.context(c).used, 0)
  M.setBase(c, base({ limit: 0 }))
  assert.equal(M.context(c), null)
})

const costs = (todayPct) => ({
  periods: { today: { cost_usd: 1 }, week: { cost_usd: 2 }, last_7_days: { cost_usd: 3 }, last_30_days: { cost_usd: 4 } },
  budget: { state: "running", usd_per_eur: 1.25, me: {
    today: { spent_eur: 24 * todayPct, guide_eur: 24 }, week: { spent_eur: 40, guide_eur: 72 },
    last_7_days: { spent_eur: 50, guide_eur: 120 }, last_30_days: { spent_eur: 100, guide_eur: 480 } } },
})

test("»Deine Kosten«: this chat, the periods of »Meine Kosten« with their guide, the binding one for the ring", () => {
  const rows = M.costRows(costs(0.21), 0.23, 0, 1.25, false)
  assert.deepEqual(JSON.parse(JSON.stringify(rows.map((r) => r.label))), ["Dieser Chat", "Heute", "Diese Woche", "Letzte 7 Tage", "Letzte 30 Tage"])
  assert.equal(rows[0].quota, undefined)
  assert.equal(rows[1].reset, "Neu ab morgen, 00:00")
  assert.equal(rows[2].reset, "Neu ab Montag, 00:00")
  assert.equal(rows[3].reset, "")
  // week 40/72 = 56 % binds more than today 21 %
  assert.equal(M.binding(rows).key, "week")
  // a step since the costs were asked is in every period at once
  const later = M.costRows(costs(0.95), 0.23, 2, 1.25, false)
  assert.equal(later[1].eur, 24 * 0.95 + 2)
  assert.equal(M.binding(later).key, "today")
  assert.equal(M.binding(later).level, "full")
  assert.equal(M.ringLabel(M.binding(M.costRows(costs(0.21), 0, 0, 1.25, false).slice(0, 2))).replace(/\s/g, " "), "Heute: 21 % (5,04 € von 24,00 €)")
  // without a budget: amounts in euro at the rate, no guide, no ring
  const plain = M.costRows({ periods: costs(0).periods }, 0.5, 0, 1.25, false)
  assert.equal(plain[1].eur, 0.8)
  assert.equal(M.binding(plain), null)
  // a local model: the chat costs nothing
  assert.equal(M.costRows(null, 0, 0, 1.17, true)[0].eur, null)
})

test("words: tooltip, euro, ago", () => {
  const c = M.chat()
  M.setBase(c, base({ used: 54000, limit: 128000 }))
  assert.equal(M.ctxLabel(M.context(c)), "Kontext: 42 % (54.000 von 128.000 Tokens)")
  assert.equal(M.money(0.23).replace(/\s/g, " "), "0,23 €")
  assert.equal(M.ago(0, 4 * 60e3), "vor 4 Minuten")
  assert.equal(M.ago(0, 30e3), "gerade eben")
})

test("the chat view sends each step, its start and its end to the window; the window loads the scripts", () => {
  const view = read("chatview.js")
  assert.match(view, /case 'session\.step\.ended':\s*\n\s*usage\(\{ step: \{ id: d\.assistantMessageID, tokens: d\.tokens, cost: d\.cost \} \}\)/)
  assert.match(view, /usage\(\{ busy: true \}\)/)
  assert.match(view, /latest\(\); usage\(\{ done: true \}\)/)
  const html = read("index.html")
  assert.ok(html.indexOf("kontext-core.js") > 0 && html.indexOf("kontext-core.js") < html.indexOf("kontext.js?"))
  assert.match(read("app.js"), /meterBar\(bar, c\);/)
  // no jargon in the window's words
  const words = read("kontext.js") + read("kontext-core.js")
  assert.doesNotMatch(words.replace(/\/\*[\s\S]*?\*\/|\/\/.*$/gm, ""), /context window|Token-Limit|Compaction|Prompt/)
})

test("amounts below 1 € keep their places: a step of a fraction of a cent moves them (beta 240)", () => {
  const n = (v) => M.amount(v).replace(/\s/g, " ")
  assert.equal(n(0), "0,00 €")
  assert.equal(n(0.0034), "0,0034 €")
  assert.equal(n(0.0041), "0,0041 €")
  assert.equal(n(0.1832), "0,1832 €")
  assert.equal(n(0.1834), "0,1834 €")   // »Heute« moves by a step of 0,0002 € (beta 241)
  assert.equal(n(0.23), "0,2300 €")
  assert.equal(n(0.99994), "0,9999 €")
  assert.equal(n(5.04), "5,04 €")
  // six Rhapsody steps of beta 240's test (USD, router request_log): every one moves the chat's amount
  const c = M.chat()
  M.setBase(c, base({ cost_usd: 0, last: "" }))
  const seen = [0.000955, 0.000156, 0.000768, 0.000141, 0.000867, 0.00011].map((cost, i) => {
    M.addStep(c, { id: "msg_02" + i, tokens: tok(9000), cost })
    return n(M.chatEUR(c, 1.17))
  })
  assert.equal(new Set(seen).size, 6, seen.join(" "))
})

test("the bar above the chat folds buttons to their symbol in a fixed order, the pill and the ring never", () => {
  const js = read("leiste.js")
  const order = js.match(/var BAR_FOLD = \[([^\]]*)\]/)[1]
  assert.deepEqual(order.split(",").map((s) => s.trim().replace(/'/g, "")),
    ["#chat-feedback", "#chat-bchat", "#chat-connectors", "#chat-skills", "#chat-wissen", "#chat-belege", "#chat-sicherheit", ".chat-pii", "#chat-dir", "#chat-projekt"])
  // the area on the right never folds; the amount goes only in the last resort (two lines, area > half the bar)
  assert.doesNotMatch(order, /meter/)
  assert.match(js, /bar\.classList\.add\('bar-tight'\)[\s\S]*BAR_METER_SHARE\) \{\n    cost\.classList\.add\('bar-hidden'\)/)
  assert.match(read("app.css"), /\.chat-bar\.bar-tight > \.meter \{ position: absolute; right: 14px;/)
  assert.match(read("app.js"), /meterBar\(bar, c\);\n  barWatch\(\);\n\}/)
  assert.match(read("app.css"), /\.chat-dir\.icon-only > span:not\(\.i\):not\(\.w-n\) \{ display: none; \}/)
})

test("the chat's tokens by kind: the service's sums plus every later step at the model's prices", () => {
  const prices = { input: 0.28, output: 0.42, reasoning: 0.42, cache_read: 0.028, cache_write: 0.3 }
  const c = M.chat()
  M.setBase(c, base({ prices, kinds: {
    input: { tokens: 10000, usd: 0.0028 }, reasoning: { tokens: 2000, usd: 0.00084 }, output: { tokens: 3000, usd: 0.00126 },
    cache_read: { tokens: 30000, usd: 0.00084 }, cache_write: { tokens: 0, usd: 0 } } }))
  const rate = 1.17
  let k = M.kinds(c, rate, false)
  assert.equal(k.input.tokens, 10000)
  assert.equal(k.input.eur.toFixed(6), (0.0028 / rate).toFixed(6))
  assert.equal(k.cacheShare, 30000 / 40000)
  // a step: each kind moves at once, priced per million at the model's prices
  M.addStep(c, { id: "msg_011", tokens: { input: 1000, output: 400, reasoning: 600, cache: { read: 39000, write: 2000 } }, cost: 0.01 })
  k = M.kinds(c, rate, false)
  assert.deepEqual([k.input.tokens, k.reasoning.tokens, k.output.tokens, k.cache_read.tokens, k.cache_write.tokens], [11000, 2600, 3400, 69000, 2000])
  assert.equal(k.reasoning.usd.toFixed(8), (0.00084 + 600 * 0.42 / 1e6).toFixed(8))
  assert.equal(k.cache_write.eur.toFixed(8), (2000 * 0.3 / 1e6 / rate).toFixed(8))
  // »NN % der Eingabe«: cache read of input + cache read + cache write
  assert.equal(M.pct(k.cacheShare), Math.round(69000 / (11000 + 69000 + 2000) * 100) + " %")
  // the base comes again with the step: counted once
  M.setBase(c, base({ last: "msg_011", prices, kinds: { input: { tokens: 11000, usd: 0.00308 } } }))
  assert.equal(M.kinds(c, rate, false).input.tokens, 11000)
  // on the device: tokens, no euro
  const l = M.kinds(c, rate, true)
  assert.equal(l.input.tokens, 11000)
  assert.equal(l.input.eur, null)
  // a service without the sums (older): zeros, the steps still count
  const o = M.chat()
  M.setBase(o, base())
  M.addStep(o, { id: "msg_011", tokens: tok(500, 20), cost: 0 })
  assert.equal(M.kinds(o, rate, false).input.tokens, 500)
  assert.equal(M.kinds(o, rate, false).input.eur, 0)
})

test("the kinds sit in the »Kontext« popover below the chat's cost, »Deine Kosten« stays as it was", () => {
  const js = read("kontext.js")
  assert.match(js, /Kosten dieses Chats[^\n]*\n    meterKinds\(brainMeter\.kinds\(m, rate, local\)\) \+/)
  for (const w of ["'Eingabe'", "'Denken'", "'Ausgabe'", "'Zwischenspeicher'", "' der Eingabe", "'davon neu gespeichert'"]) assert.ok(js.includes(w), w)
  assert.match(js, /k\.cache_write\.tokens > 0 \? row\('davon neu gespeichert'/)
  const costPop = js.slice(js.indexOf("function meterCostPop"))
  assert.ok(!costPop.includes("meterKinds"))
})

test("a period before the first counted day: »seit …«, no guide and no ring", () => {
  const c = costs(0.21)
  c.budget.me.last_30_days = { spent_eur: 0.09, guide_eur: 13.47, complete: false, data_since: "2026-12-16" }
  const rows = M.costRows(c, 0.23, 0, 1.25, false)
  const month = rows.find((r) => r.key === "last_30_days")
  assert.equal(month.since, "2026-12-16")
  assert.equal(month.quota, undefined)
  assert.notEqual(M.binding(rows).key, "last_30_days")
})

test("no period with a guide: the ring stays empty and says why", () => {
  const c = costs(0.21)
  c.budget.me.today = { spent_eur: 0, guide_eur: 0, complete: true, data_since: "2026-12-16" }
  for (const k of ["week", "last_7_days", "last_30_days"]) c.budget.me[k] = { spent_eur: 1, guide_eur: 40, complete: false, data_since: "2026-12-16" }
  const rows = M.costRows(c, 0.23, 0, 1.25, false)
  assert.equal(M.binding(rows), null)
  assert.equal(M.noGuide(c, rows), "Heute kein Richtwert – kein Arbeitstag")
  c.budget.me.today = { spent_eur: 0, guide_eur: 10, complete: false, data_since: "2026-12-20" }
  assert.equal(M.noGuide(c, M.costRows(c, 0.23, 0, 1.25, false)), "Noch kein Richtwert – zu wenige gezählte Tage")
  assert.equal(M.noGuide(costs(0.21), M.costRows(costs(0.21), 0.23, 0, 1.25, false)), "")
})
