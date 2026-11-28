import assert from "node:assert/strict"
import { readFileSync } from "node:fs"
import test from "node:test"
import vm from "node:vm"

const source = readFileSync(new URL("../src/core.js", import.meta.url), "utf8")
const plain = (value) => JSON.parse(JSON.stringify(value))
const core = vm.runInNewContext(source + "\n({ createPiiClient, piiParts, piiContext, piiOpenFindings, piiResolveOptions, moaModelNames, moaSummary, moaDetails, createMoaWatcher, createPollPacer, piiSessionRunning, createPollStats, piiStatusReport })", {})

function fakeRouter(routes) {
  const calls = []
  const transport = async (method, path, body) => {
    calls.push({ method, path, body })
    const handler = routes[method + " " + path.replace(/router-[^/]+/, "SID")]
    if (!handler) return { status: 404, body: JSON.stringify({ error: { message: "nicht gefunden" } }) }
    return { status: 200, body: JSON.stringify(handler(body)) }
  }
  return { transport, calls }
}

const routes = {
  "GET /v1/privacy/client-sessions/ses_1": () => ({ session_id: "router-5-abc" }),
  "POST /v1/privacy/review/pending": (body) => ({ pending: { [body.session_ids[0]]: 2 } }),
  "GET /v1/privacy/sessions/SID/review": () => ({ findings: [{ id: 1, status: "pending" }, { id: 2, status: "confirmed" }] }),
  "POST /v1/privacy/sessions/SID/review": (body) => ({ echoed: body }),
}

test("resolves the router session once and reports pending findings", async () => {
  const router = fakeRouter(routes)
  const client = core.createPiiClient(router.transport, {})
  assert.equal(await client.pending("ses_1"), 2)
  assert.equal(await client.pending("ses_1"), 2)
  const lookups = router.calls.filter((call) => call.path.startsWith("/v1/privacy/client-sessions/"))
  assert.equal(lookups.length, 1)
  assert.deepEqual(plain(router.calls[1].body), { session_ids: ["router-5-abc"] })
})

test("decisions carry the user only when configured", async () => {
  const anonymous = fakeRouter(routes)
  await core.createPiiClient(anonymous.transport, {}).decide("ses_1", [{ id: 1, decision: "confirmed" }])
  assert.deepEqual(plain(anonymous.calls.at(-1).body), { decisions: [{ id: 1, decision: "confirmed" }] })
  const named = fakeRouter(routes)
  await core.createPiiClient(named.transport, { user: " anna " }).decide("ses_1", [{ id: 1, decision: "false_positive" }])
  assert.deepEqual(plain(named.calls.at(-1).body), { decisions: [{ id: 1, decision: "false_positive" }], user: "anna" })
})

test("a session without PII activity reviews as empty, other errors surface", async () => {
  const empty = fakeRouter({ "GET /v1/privacy/client-sessions/ses_1": routes["GET /v1/privacy/client-sessions/ses_1"] })
  assert.deepEqual(plain(await core.createPiiClient(empty.transport, {}).review("ses_1")), { findings: [], counts: {} })
  const broken = core.createPiiClient(async () => ({ status: 500, body: '{"error":{"message":"kaputt"}}' }), {})
  await assert.rejects(broken.pending("ses_1"), /kaputt/)
})

test("open findings and partial words", () => {
  assert.deepEqual(core.piiOpenFindings({ findings: [{ status: "pending" }, { status: "applied" }] }).length, 1)
  assert.deepEqual(plain(core.piiParts(" Mein ,Name,, ")), ["Mein", "Name"])
  assert.equal(core.piiParts("  "), null)
  assert.throws(() => core.piiParts("a,b,c,d,e,f,g,h,i"), /Höchstens 8/)
  assert.equal(core.piiContext({ surface: "Erika", context_before: "Ich bin ", context_after: " aus Graz" }), "Ich bin [Erika] aus Graz")
})

test("options fall back to this plugin's entry in opencode.json", () => {
  const api = vm.runInNewContext(source + "\n({ piiOptionsFromConfig, piiResolveOptions })", {})
  const config = JSON.stringify({ plugins: [
    { package: "other-plugin", options: { baseURL: "x", apiKey: "y" } },
    { package: "/home/u/.config/opencode/plugins/opencode4brain/", options: { baseURL: "http://r/v1", apiKey: "k", user: "anna" } },
  ] })
  assert.deepEqual(plain(api.piiOptionsFromConfig(config, "opencode4brain")), { baseURL: "http://r/v1", apiKey: "k", user: "anna" })
  assert.equal(api.piiOptionsFromConfig("{not json", "opencode4brain"), null)
  const files = { "/h/.config/opencode/opencode.json": config }
  const read = (file) => {
    if (!(file in files)) throw new Error("missing")
    return files[file]
  }
  assert.equal(api.piiResolveOptions({}, read, {}, "/h").apiKey, "k")
  assert.equal(api.piiResolveOptions({ baseURL: "b", apiKey: "given" }, read, {}, "/h").apiKey, "given")
  assert.deepEqual(plain(api.piiResolveOptions({}, read, {}, "/nowhere")), {})
})

test("open findings are listed first", () => {
  const api = vm.runInNewContext(source + "\n({ piiSortedFindings })", {})
  const data = { findings: [{ id: 1, status: "confirmed" }, { id: 2, status: "pending" }, { id: 3, status: "false_positive" }, { id: 4, status: "pending" }] }
  assert.deepEqual(plain(api.piiSortedFindings(data).map((f) => f.id)), [2, 4, 1, 3])
})

test("Windows: home config first, APPDATA as fallback, backslash package paths", () => {
  const api = vm.runInNewContext(source + "\n({ piiConfigFiles, piiOptionsFromConfig })", {})
  const files = plain(api.piiConfigFiles({ APPDATA: "C:\\Users\\a\\AppData\\Roaming" }, "C:\\Users\\a"))
  assert.equal(files[0], "C:\\Users\\a/.config/opencode/opencode.json")
  assert.ok(files.includes("C:\\Users\\a\\AppData\\Roaming/opencode/opencode.json"))
  const config = JSON.stringify({ plugins: [{ package: "C:\\Users\\a\\.config\\opencode\\plugins\\opencode4brain", options: { baseURL: "b", apiKey: "k" } }] })
  assert.equal(api.piiOptionsFromConfig(config, "opencode4brain").apiKey, "k")
})

test("plugin name from every package spec form", () => {
  const api = vm.runInNewContext(source + "\n({ piiPackageName })", {})
  for (const spec of ["/Users/a/.config/opencode/plugins/opencode4brain", "C:\\Users\\a\\plugins\\opencode4brain\\",
    "opencode4brain@0.1.0", "git+https://github.com/alexioklini/opencode4brain.git#v0.1.0",
    "github:alexioklini/opencode4brain#v0.1.0", "https://github.com/alexioklini/opencode4brain"]) {
    assert.equal(api.piiPackageName(spec), "opencode4brain", spec)
  }
})

const api = vm.runInNewContext(source + `
({ createPiiClient, piiFilter, piiFilterValues, piiGroups, piiRuleTargets, piiReasonText, piiOccurrenceText,
   piiRuleScope, piiDecisionsFor, piiFilterActive, PII_EMPTY_FILTER })`, { URLSearchParams })

function recorder(answer) {
  const calls = []
  return { calls, transport: async (method, path, body) => {
    calls.push({ method, path, body: body === undefined ? undefined : JSON.parse(JSON.stringify(body)) })
    if (path.startsWith("/v1/privacy/client-sessions/")) return { status: 200, body: '{"session_id":"router-5-x"}' }
    return { status: 200, body: JSON.stringify(answer(method, path, body)) }
  } }
}

test("more than 200 decisions go out in blocks of at most 200", async () => {
  const r = recorder(() => ({ counts: {} }))
  const decisions = Array.from({ length: 450 }, (_, i) => ({ id: i + 1, decision: "confirmed" }))
  await api.createPiiClient(r.transport, {}).decide("ses", decisions)
  const posts = r.calls.filter((c) => c.method === "POST")
  assert.deepEqual(posts.map((c) => c.body.decisions.length), [200, 200, 50])
  assert.equal(posts[2].body.decisions[49].id, 450)
})

test("rules: create with scope fields only, revoke with user, 404 reads as empty", async () => {
  const r = recorder(() => ({ rules: [] }))
  const client = api.createPiiClient(r.transport, { user: "anna" })
  await client.createRule("ses", "false_positive", { scope: "column", source_key: "file:a.xlsx", sheet: "Kunden", column: "A", title: "x" })
  await client.createRule("ses", "confirmed", { scope: "chat", title: "y" })
  await client.revokeRule("ses", 3)
  const [column, chat, revoke] = r.calls.filter((c) => c.method !== "GET")
  assert.deepEqual(column.body, { decision: "false_positive", scope: "column", source_key: "file:a.xlsx", sheet: "Kunden", column: "A", user: "anna" })
  assert.deepEqual(chat.body, { decision: "confirmed", scope: "chat", user: "anna" })
  assert.equal(revoke.method, "DELETE")
  assert.equal(revoke.path, "/v1/privacy/sessions/router-5-x/review/rules/3?user=anna")
  const missing = api.createPiiClient(async (m, p) => p.includes("client-sessions") ? { status: 200, body: '{"session_id":"s"}' } : { status: 404, body: "{}" }, {})
  assert.deepEqual(plain(await missing.rules("ses")), { rules: [], counts: {} })
})

const FINDINGS = [
  { id: 1, kind: "name", status: "pending", surface: "Quellbrunn Ostervald", context_before: "Vertrag mit ", context_after: " aus Pfeltenau",
    occurrences: [{ origin_kind: "tool_result", source_key: "file:kunden.xlsx", source_label: "kunden.xlsx", location: { sheet: "Kunden", column: "A", row: 2 } }] },
  { id: 2, kind: "adresse", status: "pending", surface: "Mühlgasse 9",
    occurrences: [{ origin_kind: "query", source_key: "input" }] },
  { id: 3, kind: "name", status: "false_positive", surface: "Mein Name", reason: { kind: "session_decision" },
    variants: [{ id: 30, surface: "Mein Namen" }] },
  { id: 4, kind: "name", status: "pending", surface: "Wert 4" },
]

test("filter by kind, status, origin, source, validity and search in context, variants and occurrences", () => {
  const ids = (filter) => plain(api.piiFilter(FINDINGS, { ...api.PII_EMPTY_FILTER, ...filter }, []).map((f) => f.id))
  assert.deepEqual(ids({}), [1, 2, 3, 4])
  assert.deepEqual(ids({ kind: "adresse" }), [2])
  assert.deepEqual(ids({ status: "false_positive" }), [3])
  assert.deepEqual(ids({ origin: "tool_result" }), [1])
  assert.deepEqual(ids({ source: "input" }), [2])
  assert.deepEqual(ids({ validity: "session_decision" }), [3])
  assert.deepEqual(ids({ search: "pfeltenau" }), [1], "context is searched")
  assert.deepEqual(ids({ search: "KUNDEN.XLSX" }), [1], "occurrence source is searched")
  assert.deepEqual(ids({ search: "namen" }), [3], "variants are searched")
  assert.deepEqual(ids({ search: "nur dieser chat" }), [3], "reason is searched")
  assert.deepEqual(ids({ kind: "telefon" }), [1, 2, 3, 4], "a value that no longer occurs does not filter")
  assert.equal(api.piiFilterActive(api.PII_EMPTY_FILTER), false)
  assert.equal(api.piiFilterActive({ ...api.PII_EMPTY_FILTER, search: " x " }), true)
  const values = api.piiFilterValues(FINDINGS)
  assert.deepEqual(plain(values.kinds), [{ id: "name", title: "Name", count: 3 }, { id: "adresse", title: "Adresse", count: 1 }])
})

test("groups by kind with open counts, decisions only for open findings", () => {
  const groups = plain(api.piiGroups(FINDINGS))
  assert.deepEqual(groups.map((g) => [g.title, g.findings.length, g.open]), [["Name", 3, 2], ["Adresse", 1, 1]])
  assert.deepEqual(groups[0].findings.map((f) => f.id), [1, 4, 3], "open first")
  assert.deepEqual(plain(api.piiDecisionsFor(FINDINGS, "false_positive")).map((d) => d.id), [1, 2, 4])
})

test("rule targets, rule scopes, reasons and occurrence texts", () => {
  const targets = plain(api.piiRuleTargets(FINDINGS[0]))
  assert.deepEqual(targets.map((t) => t.scope), ["column", "source", "chat"])
  assert.equal(targets[0].title, "Diese Spalte: kunden.xlsx · Blatt Kunden · Spalte A")
  assert.deepEqual(plain(api.piiRuleTargets(FINDINGS[3])).map((t) => t.scope), ["chat"])
  assert.equal(api.piiOccurrenceText(FINDINGS[0].occurrences[0]), "Werkzeugergebnis · kunden.xlsx · Blatt Kunden · Spalte A · Zeile 2")
  assert.equal(api.piiOccurrenceText({ origin_kind: "query", source_key: "input" }), "Eingabe")
  const rule = { id: 7, scope: "column", source_key: "file:k", source_label: "k.xlsx", sheet: "S", column: "B" }
  assert.equal(api.piiRuleScope(rule), "k.xlsx · Blatt S · Spalte B")
  assert.equal(api.piiReasonText({ kind: "chat_rule", rule_id: 7 }, [rule]), "Chat-Regel: k.xlsx · Blatt S · Spalte B")
  assert.equal(api.piiReasonText({ kind: "own_vote", teams: [{ id: "t", name: "Vertrieb" }] }), "Eigene Bewertung · gilt für Team Vertrieb")
  assert.equal(api.piiReasonText({ kind: "partial", parts: ["Herrn"] }), "Teil kein Name: Herrn")
  assert.equal(api.piiReasonText(null), "")
})


const RUN = {
  id: "moa_1", status: "partial", duration_ms: 9040, mode: "answer",
  events: [{ kind: "run_started", at: 1795700000 }],
  experts: [
    { model: "deepseek/deepseek-v4.1-flash", status: "complete", duration_ms: 2400, usage: { fresh_in: 200, cache_read: 53, out: 182, cost_list_usd: 0.00042 } },
    { model: "mistral-medium-3.5", status: "failed", duration_ms: 300, http_status: 402, usage: null },
  ],
  synthesis: { model: "glm-5.3", status: "complete", duration_ms: 4500, usage: { fresh_in: 497, out: 208 }, truncated: true },
}
const CONFIG = JSON.stringify({ provider: { llmrouter: { models: {
  "rhapsody-4.1": { id: "deepseek/deepseek-v4.1-flash", name: "Rhapsody 4.1 (Standard)" },
  "epos-5.3-moa": { id: "glm-5.3", name: "Epos 5.3 MoA (Expertengremium)", options: { metadata: { llmrouter_moa: true } } },
  "epos-5.3": { id: "glm-5.3", name: "Epos 5.3 (Top-Tier)" },
} } } })

test("MoA runs come from the router per opencode session", async () => {
  const router = fakeRouter({ "GET /v1/orchestration/moa/latest?client_session=ses_1&limit=5": () => ({ runs: [RUN] }) })
  const runs = await core.createPiiClient(router.transport, {}).moaRuns("ses_1", 5)
  assert.equal(runs[0].id, "moa_1")
})

test("MoA summary and details use display names and mark failures", () => {
  const names = core.moaModelNames(CONFIG)
  assert.deepEqual(plain(names), { "deepseek/deepseek-v4.1-flash": "Rhapsody 4.1", "glm-5.3": "Epos 5.3" })
  assert.equal(core.moaSummary(RUN, names),
    "MoA ◐ 9,0 s · Rhapsody 4.1 ✓ 2,4 s · mistral-medium-3.5 ✗ 402 0,3 s · Synthese Epos 5.3 ✓ 4,5 s")
  const details = core.moaDetails(RUN, names)
  assert.match(details, /Rhapsody 4\.1 {2}✓ {2}2,4 s · 253 → 182 Token · 0,0004 \$/)
  assert.match(details, /Synthese: Epos 5\.3 {2}✓ {2}4,5 s · 497 → 208 Token · gekürzt/)
  assert.match(details, /Entwürfe selbst speichert der Router nicht/)
})

test("MoA watcher announces each finished run once, not the ones already there", async () => {
  let runs = [{ ...RUN, id: "old", status: "complete" }]
  const client = { moaRuns: async () => runs }
  const announced = []
  const watch = core.createMoaWatcher(client, (run) => announced.push(run.id), 1)
  await watch("ses_1")
  assert.deepEqual(announced, [])
  runs = [{ ...RUN, id: "new", status: "running" }, ...runs]
  await watch("ses_1")
  assert.deepEqual(announced, [])
  runs = [{ ...RUN, id: "newer", status: "complete" }, { ...RUN, id: "new", status: "complete" }, runs[1]]
  await watch("ses_1")
  await watch("ses_1")
  assert.deepEqual(announced, ["new", "newer"])
})

test("plugin options resolve {file:} and {env:} like opencode", () => {
  const files = {
    "/h/.config/opencode/opencode.json": JSON.stringify({ plugins: [{ package: "git+https://github.com/x/opencode4brain.git#v0.3.1",
      options: { baseURL: "{file:llmrouter.url}", apiKey: "{file:~/.config/opencode/llmrouter.key}", user: "{env:WHO}" } }] }),
    "/h/.config/opencode/llmrouter.url": "https://router.example/v1\n",
    "/h/.config/opencode/llmrouter.key": "lr-test\r\n",
  }
  const readFile = (file) => { if (!(file in files)) throw new Error("missing " + file); return files[file] }
  const unresolved = { baseURL: "{file:llmrouter.url}", apiKey: "{file:llmrouter.key}" }
  assert.deepEqual(plain(core.piiResolveOptions(unresolved, readFile, { WHO: "anna" }, "/h")),
    { baseURL: "https://router.example/v1", apiKey: "lr-test", user: "anna" })
  assert.equal(core.piiResolveOptions({}, () => { throw new Error("none") }, {}, "/h").apiKey, undefined)
})

test("the router is asked only around a running turn, never while idle", () => {
  const due = core.createPollPacer(3000)
  const idle = { running: false, dialog: false, pending: 0 }
  const busy = { running: true, dialog: false, pending: 0 }
  assert.equal(due(0, "", idle), false)
  // Opening a session asks once, then silence.
  assert.equal(due(1000, "ses_a", idle), true)
  assert.equal(due(2000, "ses_a", idle), false)
  assert.equal(due(600000, "ses_a", idle), false)
  // A turn: every tick, and three more seconds after it ended.
  assert.equal(due(601000, "ses_a", busy), true)
  assert.equal(due(602000, "ses_a", busy), true)
  assert.equal(due(603000, "ses_a", idle), true)
  assert.equal(due(604900, "ses_a", idle), true)
  assert.equal(due(605100, "ses_a", idle), false)
  // Waiting findings and an open dialog keep it asking although nothing runs.
  assert.equal(due(700000, "ses_a", { running: false, dialog: false, pending: 2 }), true)
  assert.equal(due(701000, "ses_a", { running: false, dialog: true, pending: 0 }), true)
  // Another session is opened: one ask, also back in the first.
  assert.equal(due(800000, "ses_b", idle), true)
  assert.equal(due(801000, "ses_b", idle), false)
  assert.equal(due(900000, "ses_a", idle), true)
  // No session (home screen), then the same session again: asked again.
  assert.equal(due(901000, "", idle), false)
  assert.equal(due(902000, "ses_a", idle), true)
})

test("a host that cannot tell whether a turn runs is asked like before", () => {
  const due = core.createPollPacer(3000)
  for (const now of [1000, 2000, 3000, 60000]) {
    assert.equal(due(now, "ses_a", { running: undefined, dialog: false, pending: 0 }), true)
  }
  assert.equal(core.piiSessionRunning({ session: { status: () => "running" } }, "s"), true)
  assert.equal(core.piiSessionRunning({ session: { status: () => "idle" } }, "s"), false)
  assert.equal(core.piiSessionRunning({ session: { status: () => "other" } }, "s"), undefined)
  assert.equal(core.piiSessionRunning({ session: {} }, "s"), undefined)
  assert.equal(core.piiSessionRunning(undefined, "s"), undefined)
})

test("/pii-status tells whether the host reports turns and how often the router is asked", () => {
  const stats = core.createPollStats(1000)
  for (let i = 0; i < 60; i++) stats.tick(false)
  stats.asked(1000)
  let snap = stats.snapshot(61000)
  assert.deepEqual(plain(snap), { last: 1000, minute: 1, tenMinutes: 1, seen: { running: 0, idle: 60000, unknown: 0 } })
  const idle = core.piiStatusReport(61000, "ses_a", false, snap, { pending: 0, dialog: false })
  assert.match(idle, /Status laut opencode: ruht/)
  assert.match(idle, /Letzte Abfrage beim Router: vor 60 s/)
  assert.match(idle, /1 in der letzten Minute/)
  assert.match(idle, /die Statusmeldung funktioniert/)

  for (let now = 62000; now <= 121000; now += 1000) { stats.tick(undefined); stats.asked(now) }
  snap = stats.snapshot(121000)
  assert.equal(snap.minute, 60)
  const unknown = core.piiStatusReport(121000, "ses_a", undefined, snap, { pending: 0, dialog: false })
  assert.match(unknown, /Status laut opencode: unbekannt/)
  assert.match(unknown, /meldet dem Plugin keinen Status/)

  assert.match(core.piiStatusReport(121000, "ses_a", true, snap, {}), /Ein Zug läuft/)
  assert.match(core.piiStatusReport(121000, "ses_a", false, snap, { pending: 2 }), /Funde warten oder der Dialog ist offen/)
  assert.match(core.piiStatusReport(121000, "ses_a", false, snap, { pending: 0 }), /60-mal gefragt/)
  assert.match(core.piiStatusReport(0, "", false, core.createPollStats().snapshot(0), {}), /Kein Chat geöffnet/)
  // Asks older than ten minutes are forgotten.
  stats.asked(900000)
  assert.equal(stats.snapshot(900000).tenMinutes, 1)
})

test("identities group everything of one person; re-rating covers rated findings", () => {
  const api = vm.runInNewContext(source + "\n({ piiIdentities, piiRedecisions, piiCanDecide })", {})
  const findings = [
    { id: 1, kind: "name", surface: "Theresia Wallnöfer", status: "confirmed", identity_id: "p1", identity_label: "Theresia Wallnöfer" },
    { id: 2, kind: "email", surface: "t@beispiel.at", status: "pending", identity_id: "p1", identity_label: "Theresia Wallnöfer" },
    { id: 3, kind: "iban", surface: "AT61 1904", status: "pending" },
    { id: 4, kind: "telefon", surface: "+43 1", status: "false_positive", identity_id: "p1", reason: { kind: "team" },
      variants: [{ id: 4, status: "false_positive", reason: { kind: "team" } }, { id: 5, status: "false_positive", reason: { kind: "own_vote" } }] },
  ]
  const people = plain(api.piiIdentities(findings))
  assert.deepEqual(people.map((p) => [p.title, p.fresh.map((f) => f.id), p.rated.map((f) => f.id)]),
    [["Theresia Wallnöfer", [2], [1, 4]], ["AT61 1904", [3], []]])
  // Whole identity as correct: the open one and the user's own release, not the team's.
  assert.deepEqual(plain(api.piiRedecisions(people[0].findings, "confirmed")).map((d) => d.id), [2, 5])
  // Whole identity as false positive: the open one and the confirmed one.
  assert.deepEqual(plain(api.piiRedecisions(people[0].findings, "false_positive")),
    [{ id: 2, decision: "false_positive", scope: "variant" }, { id: 1, decision: "false_positive", scope: "variant" }])
})
