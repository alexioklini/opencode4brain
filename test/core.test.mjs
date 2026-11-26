import assert from "node:assert/strict"
import { readFileSync } from "node:fs"
import test from "node:test"
import vm from "node:vm"

const source = readFileSync(new URL("../src/core.js", import.meta.url), "utf8")
const plain = (value) => JSON.parse(JSON.stringify(value))
const core = vm.runInNewContext(source + "\n({ createPiiClient, piiParts, piiContext, piiOpenFindings })", {})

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

test("votes need a user; withdrawals go in blocks", async () => {
  const none = recorder(() => ({}))
  assert.equal((await api.createPiiClient(none.transport, {}).votes("")).total, 0)
  assert.equal(none.calls.length, 0, "no request without a user")
  const r = recorder((method, path, body) => method === "POST" ? { withdrawn: body.ids.length } : { votes: [], total: 0 })
  const client = api.createPiiClient(r.transport, { user: "anna" })
  await client.votes("Müller", 0)
  assert.match(r.calls[0].path, /^\/v1\/privacy\/votes\?user=anna&offset=0&limit=200&q=M%C3%BCller$/)
  assert.equal(await client.withdrawVotes(Array.from({ length: 250 }, (_, i) => i + 1)), 250)
  assert.deepEqual(r.calls.filter((c) => c.method === "POST").map((c) => c.body.ids.length), [200, 50])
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
