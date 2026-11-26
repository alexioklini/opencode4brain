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
