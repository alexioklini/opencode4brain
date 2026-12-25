import assert from "node:assert/strict"
import { execFileSync } from "node:child_process"
import { existsSync, readFileSync } from "node:fs"
import test from "node:test"
import vm from "node:vm"

const source = readFileSync(new URL("../src/core.js", import.meta.url), "utf8")
const plain = (value) => JSON.parse(JSON.stringify(value))
const core = vm.runInNewContext(source + `\n({ piiToolMode, piiCollect, piiRestoreText, createPiiRestorer, createPiiSseRewriter, piiRestoreBody,
  piiRestoreIn, piiRestoreToolArgs, piiRestoreToolInput, piiEscapeView, piiRemask, piiRestoreMessage,
  piiToolOrigin, piiGlob, piiCodeFile, piiSystemFile, piiSystemRoots, PII_CODE_FILES, piiSourceMode, piiSamePath, piiOriginLabel, createVaultClient, createRouterClient, piiContextLine, piiReviewGroups, piiNextDecision, piiChoiceSummary, piiReviewLabel, piiReviewChoice, piiReviewDecisions, piiResolveReview, PII_REVIEW_SCOPE, PII_REVIEW_ORDER, piiSortedFindings, piiKeepOrder, piiFindingKey, piiReviewParts, PII_SORT_KEYS, piiSortList, piiNextSort, piiCycleSort, piiSortLabel, piiFilter, piiTypeCounts, piiGroupTitle, piiGroupExamples,
  piiHasRows, piiSameShape, piiMaskedJson, piiIsColumn, piiColumnTitle, piiColumnName, piiItemTitle, piiDecisionLabel, piiItemGroup,
  piiFindingFooter, piiReason, piiDecisionLevel, piiIsOwn, piiReach, piiDay, piiRatingWord, piiSavedEntries, piiSavedSort, piiSavedFilter, piiSavedState, piiSavedQuery, piiSavedLoad, piiSavedChanged, piiSavedList, piiSavedMore, piiSavedOwnCount, piiSavedRemove, piiSavedResetAll, piiSavedChats, piiCycleSavedSort, piiSavedSortLabel, piiReachChips, piiToggleLevel, piiPartsOpen, piiFixParts, piiAutoRated, piiUndecided, piiUndecidedPart, piiSearchInput, PII_SEARCH_MAX, PII_SAVED_SORT_KEYS, piiLocalModel, piiConfidentialMessage, piiModelName, piiType, piiResolveOptions, piiPackageName, moaModelNames, moaSummary, moaDetails,
  createMoaWatcher, piiStatusReport, PII_MODEL_NOTE, piiPlatform, piiShellNote, PII_RPC, PII_REVIEW_EVENT, piiInside, piiFoldersNote, piiCommandFiles,
  feedbackParse, feedbackMask, feedbackPayload, feedbackSummary, feedbackStats, feedbackPluginVersion, FEEDBACK_RATING_LABEL, feedbackMineSorted, feedbackMineLine, feedbackMineDetails, feedbackDate,
  createUpdateWatcher, updateToastVariant, UPDATE_EVENT, piiDefaultAuto, piiModeFixed, piiMaskedNotice, piiRevisitQuestion, PII_MASKED_EVENT })`, {})

const MAP = { "[[PERSON_1]]": "Lukas Maier", "[[PERSON_1v2]]": "L. Maier", "[[ORGANIZATION_1]]": 'Firma "Muster" GmbH', "[[EMAIL_ADDRESS_1]]": "a@b.at" }

// ---- what goes to the model -------------------------------------------------------

test("tool results are searched by tool: full, fast or known values only", () => {
  assert.equal(core.piiToolMode("read"), "full")
  assert.equal(core.piiToolMode("WebFetch"), "vault", "public sources: known values only")
  assert.equal(core.piiToolMode("websearch"), "vault")
  assert.equal(core.piiToolMode("bash"), "fast")
  assert.equal(core.piiToolMode("mcp_sql_query"), "fast")
  assert.equal(core.piiToolMode("edit"), "vault")
  assert.equal(core.piiToolMode("bash", { fullTools: "bash, grep" }), "full")
  assert.equal(core.piiToolMode("read", { vaultTools: ["read"] }), "vault")
  assert.equal(core.piiToolMode("unknown", { defaultMode: "vault" }), "vault")
  assert.equal(core.piiToolMode("task"), "vault", "the report of a subagent is a model answer")
  assert.equal(core.piiToolMode("subagent"), "vault")
  assert.equal(core.piiToolMode("question"), "full", "the answer to a question is the user's text")
})

function fileRequest(steps) {
  // steps: [tool, path, result type]; one call and its result each, in order.
  const messages = []
  steps.forEach(([name, path, type = "text"], index) => {
    const input = name === "bash" ? { command: "cat " + path } : { path }
    messages.push({ role: "assistant", content: [{ type: "tool-call", id: "c" + index, name, input }] })
    messages.push({ role: "tool", content: [{ type: "tool-result", id: "c" + index, name, result: { type, value: "Inhalt " + index } }] })
  })
  return { messages }
}

test("a file the model wrote or changed is not searched for new values when it is read back", () => {
  const modes = (steps, options = {}) => plain(core.piiCollect(fileRequest(steps), options).items
    .filter((item) => item.source).map((item) => item.mode))
  assert.deepEqual(modes([["read", "/p/kunden.txt"]]), ["full"])
  assert.deepEqual(modes([["write", "/p/bericht.md"], ["read", "/p/bericht.md"]]), ["vault", "vault"])
  assert.deepEqual(modes([["edit", "/p/bericht.md"], ["read", "/p/bericht.md"]]), ["vault", "vault"])
  assert.deepEqual(modes([["write", "bericht.md"], ["read", "/p/bericht.md"]]), ["vault", "vault"], "relative and absolute")
  assert.deepEqual(modes([["write", "/p/bericht.md"], ["read", "./bericht.md"]]), ["vault", "vault"])
  assert.deepEqual(modes([["write", "/p/bericht.md"], ["read", "/p/kunden.txt"]]), ["vault", "full"], "another file")
  assert.deepEqual(modes([["write", "/p/bericht.md"], ["read", "/p/alter-bericht.md"]]), ["vault", "full"], "a name that only ends alike")
  assert.deepEqual(modes([["read", "/p/kunden.txt"], ["edit", "/p/kunden.txt"], ["read", "/p/kunden.txt"]]), ["full", "vault", "vault"],
    "before the model touched it the file was the user's")
  assert.deepEqual(modes([["write", "/p/bericht.md", "error"], ["read", "/p/bericht.md"]]), ["fast", "full"], "a failed write created nothing")
  assert.deepEqual(modes([["write", "/p/bericht.md"], ["read", "/p/bericht.md", "error"]]), ["vault", "fast"])
  assert.deepEqual(modes([["write", "/p/bericht.md"], ["bash", "/p/bericht.md"]]), ["vault", "vault"], "shown by a command: the model's own all the same")
  assert.deepEqual(modes([["bash", "/p/bericht.md"]]), ["fast"], "a command on a file the model did not write")
  assert.deepEqual(modes([["write", "/p/bericht.md"], ["read", "/p/bericht.md"]], { modelFiles: false }), ["vault", "full"])
  assert.deepEqual(modes([["write", "/p/bericht.md"], ["read", "/p/bericht.md"]], { sources: [{ tool: "read", match: "*.md", mode: "full" }] }),
    ["vault", "full"], "a rule of the user has the last word")
})

test("source code is exempt: neither its content nor the call that names it goes to the service", () => {
  for (const path of ["/p/a.py", "C:\\work\\Job.SQL", "src/x.test.ts", "/p/abfrage.dbq", "/p/lauf.dbg", "Makefile", "/p/Dockerfile", "a/b/c.jcl", "x.cbl"]) {
    assert.ok(core.piiCodeFile(path), path)
  }
  for (const path of ["/p/kunden.csv", "/p/daten.json", "/p/notiz.txt", "/p/bericht.md", "/p/config.yaml", "/p/python", "/p/sql/kunden.txt", "", "/p/a.py.bak"]) {
    assert.ok(!core.piiCodeFile(path), path)
  }
  // The list is the user's to set: other endings, patterns for whole paths, or nothing.
  assert.ok(core.piiCodeFile("/p/a.xyz", { codeFiles: [".xyz", "sql"] }) && core.piiCodeFile("/p/b.SQL", { codeFiles: "xyz, sql" }))
  assert.ok(!core.piiCodeFile("/p/a.py", { codeFiles: ["sql"] }), "a list replaces the built-in one")
  assert.ok(core.piiCodeFile("/p/generated/kunden.json", { codeFiles: ["py", "*/generated/*"] }))
  assert.ok(!core.piiCodeFile("/p/a.py", { codeFiles: false }) && core.piiCodeFile("/p/a.py", { codeFiles: true }))

  const request = (options) => {
    const collected = core.piiCollect({ messages: [
      { role: "assistant", content: [{ type: "tool-call", id: "w", name: "write", input: { path: "/p/gen.py", content: "name = 'Lukas Maier'" } }] },
      { role: "tool", content: [{ type: "tool-result", id: "w", name: "write", result: { type: "text", value: "geschrieben" } }] },
      { role: "assistant", content: [{ type: "tool-call", id: "r", name: "read", input: { path: "/p/gen.py" } }] },
      { role: "tool", content: [{ type: "tool-result", id: "r", name: "read", result: { type: "text", value: "name = 'Lukas Maier'" } }] },
      { role: "assistant", content: [{ type: "tool-call", id: "b", name: "bash", input: { command: "python /p/gen.py" } }] },
      { role: "tool", content: [{ type: "tool-result", id: "b", name: "bash", result: { type: "text", value: "Lukas Maier, a@b.at" } }] },
      { role: "assistant", content: [{ type: "tool-call", id: "k", name: "read", input: { path: "/p/kunden.txt" } }] },
      { role: "tool", content: [{ type: "tool-result", id: "k", name: "read", result: { type: "text", value: "Kundin Gruber" } }] },
    ] }, options)
    return plain(collected.items.map((item) => [item.text, item.mode]))
  }
  // What a script prints is data and is searched as before; so is every other file.
  assert.deepEqual(request({}), [["python /p/gen.py", "vault"], ["Lukas Maier, a@b.at", "fast"], ["/p/kunden.txt", "vault"], ["Kundin Gruber", "full"]])
  assert.deepEqual(request({ codeFiles: false }).map((item) => item[1]), ["vault", "vault", "vault", "vault", "vault", "vault", "fast", "vault", "full"])
})

test("the system's own files (skills, plugins, Python environments) are not checked when read", () => {
  const roots = core.piiSystemRoots({}, "/Users/anna")
  assert.deepEqual(plain(roots), ["/Users/anna/.config/opencode", "/Users/anna/.brain-setup", "/Users/anna/.cache/opencode"])
  const win = core.piiSystemRoots({ APPDATA: "C:\\Users\\anna\\AppData\\Roaming" }, "C:\\Users\\anna")
  const opts = { systemPaths: plain(roots) }
  assert.ok(core.piiSystemFile("/Users/anna/.config/opencode/skills/office-files/SKILL.md", opts))
  assert.ok(core.piiSystemFile("/Users/anna/.brain-setup/plugins/wiki-2.0.4/skills/llm-wiki/SKILL.md", opts))
  assert.ok(core.piiSystemFile("C:/Users/Anna/AppData/Roaming/opencode/python-env/venv/x.py", { systemPaths: plain(win) }), "Windows: case and slashes")
  assert.ok(core.piiSystemFile("C:\\Users\\anna\\.config\\opencode\\skills\\llm-wiki\\SKILL.md", { systemPaths: plain(win) }))
  // not: the user's files, opencode's data folder (cut-off tool output), a way out with .., relative paths
  assert.ok(!core.piiSystemFile("/Users/anna/Documents/kunden.md", opts))
  assert.ok(!core.piiSystemFile("/Users/anna/.local/share/opencode/tool-output/x.txt", opts))
  assert.ok(!core.piiSystemFile("/Users/anna/.config/opencode/../../Documents/kunden.md", opts))
  assert.ok(!core.piiSystemFile("/Users/anna/.config/opencodex/a.md", opts))
  assert.ok(!core.piiSystemFile("skills/x/SKILL.md", opts))
  assert.ok(!core.piiSystemFile("/Users/anna/.config/opencode/skills/x/SKILL.md", { systemPaths: plain(roots), systemFiles: false }))
  const collected = core.piiCollect({ messages: [
    { role: "assistant", content: [{ type: "tool-call", id: "s", name: "read", input: { filePath: "/Users/anna/.config/opencode/skills/office-files/SKILL.md" } }] },
    { role: "tool", content: [{ type: "tool-result", id: "s", name: "read", result: { type: "text", value: "Beispiel: Max Mustermann, Hauptstraße 1" } }] },
    { role: "assistant", content: [{ type: "tool-call", id: "k", name: "read", input: { filePath: "/Users/anna/Documents/kunden.txt" } }] },
    { role: "tool", content: [{ type: "tool-result", id: "k", name: "read", result: { type: "text", value: "Kundin Gruber" } }] },
  ] }, opts)
  assert.deepEqual(plain(collected.items.map((item) => [item.text, item.mode])), [["/Users/anna/Documents/kunden.txt", "vault"], ["Kundin Gruber", "full"]])
})

test("a rule of the user can exempt by tool and origin, and model-written files as a whole", () => {
  const modes = (steps, options = {}) => plain(core.piiCollect(fileRequest(steps), options).items
    .filter((item) => item.source).map((item) => item.mode))
  const off = { sources: [{ tool: "read", match: "*/vorlagen/*", mode: "off" }, { tool: "bash", match: "cat *.log", mode: "off" }] }
  assert.deepEqual(modes([["read", "/p/vorlagen/brief.txt"], ["read", "/p/kunden.txt"], ["bash", "x.log"], ["bash", "x.txt"]], off), ["full", "fast"])
  assert.equal(core.piiSourceMode("read", "/p/vorlagen/brief.txt", off), "off")
  // A rule goes before the code list, in both directions.
  assert.deepEqual(modes([["read", "/p/a.sql"]], { sources: [{ tool: "read", match: "*.sql", mode: "full" }] }), ["full"])
  assert.deepEqual(modes([["read", "/p/a.sql"]]), [])

  // modelFiles: "off" exempts what the model wrote as a whole, not a file of the user it only changed.
  const helper = { modelFiles: "off" }
  assert.deepEqual(modes([["write", "/p/werte.json"], ["read", "/p/werte.json"]], helper), ["vault"])
  assert.deepEqual(modes([["read", "/p/kunden.txt"], ["edit", "/p/kunden.txt"], ["read", "/p/kunden.txt"]], helper), ["full", "vault", "vault"])
  assert.deepEqual(modes([["write", "/p/werte.json", "error"], ["read", "/p/werte.json"]], helper), ["fast", "full"])
  assert.deepEqual(modes([["write", "/p/werte.json"], ["read", "/p/andere.json"]], helper), ["vault", "full"])
  assert.deepEqual(modes([["write", "/p/werte.json"], ["read", "/p/werte.json"]], { modelFiles: "off", sources: [{ match: "*.json", mode: "full" }] }), ["full", "full"])
})

test("where a result comes from is read from the call and can decide how it is searched", () => {
  assert.equal(core.piiToolOrigin("read", { path: "/Users/a/kunden/huber.txt", limit: 5 }), "/Users/a/kunden/huber.txt")
  assert.equal(core.piiToolOrigin("webfetch", { url: "https://example.org/team?x=1" }), "https://example.org/team?x=1")
  assert.equal(core.piiToolOrigin("bash", { command: "cat kunden.csv", description: "x" }), "cat kunden.csv")
  assert.equal(core.piiToolOrigin("todo", { items: [] }), "")
  assert.equal(core.piiOriginLabel("/Users/a/projekt/kunden/huber.txt"), "kunden/huber.txt")
  assert.equal(core.piiOriginLabel("https://example.org/team/liste?x=1"), "example.org/team/liste")
  assert.equal(core.piiOriginLabel("cat kunden.csv"), "cat kunden.csv")
  assert.ok(core.piiGlob("kunden", "/A/Kunden/x.txt") && core.piiGlob("*.csv", "a/b.CSV") && core.piiGlob("cat *", "cat x") && !core.piiGlob("*.csv", "a.csv.bak"))
  const options = { sources: [
    { tool: "read", match: "*/node_modules/*", mode: "vault" },
    { match: "*intranet.firma.at*", mode: "full" },
    { tool: "bash", match: "cat *", mode: "full" },
    { tool: "mcp_mail_*", mode: "full" },
    { mode: "full" },                         // a rule without a condition is ignored
    { tool: "grep", mode: "alles" },          // and so is an unknown mode
  ] }
  assert.equal(core.piiSourceMode("read", "/p/node_modules/x/README.md", options), "vault")
  assert.equal(core.piiSourceMode("read", "/p/kunden/huber.txt", options), "full")
  assert.equal(core.piiSourceMode("webfetch", "https://intranet.firma.at/personal", options), "full")
  assert.equal(core.piiSourceMode("webfetch", "https://example.org/", options), "vault")
  assert.equal(core.piiSourceMode("bash", "cat kunden.csv", options), "full")
  assert.equal(core.piiSourceMode("bash", "ls -la", options), "fast")
  assert.equal(core.piiSourceMode("mcp_mail_read", "", options), "full")
  assert.equal(core.piiSourceMode("grep", "x", options), "fast")
})

function request() {
  return {
    system: [{ type: "text", text: "Du bist ein Agent." }],
    messages: [
      { id: "m1", role: "user", content: [{ type: "text", text: "Brief an Lukas Maier" }, { type: "media", media: { data: "…" } }] },
      { id: "m2", role: "assistant", content: [
        { type: "reasoning", text: "Maier ist der Kunde" },
        { type: "text", text: "Ich lese." },
        { type: "tool-call", id: "c1", name: "read", input: { path: "/tmp/Maier.txt", limit: 5 } },
        { type: "tool-call", id: "c2", name: "bash", input: { command: "ls", args: ["Maier"] } }] },
      { role: "tool", content: [
        { type: "tool-result", id: "c1", name: "read", result: { type: "text", value: "Inhalt Maier" } },
        { type: "tool-result", id: "c2", name: "bash", result: { type: "json", value: { output: "x Maier", exitCode: 0 } } },
        { type: "tool-result", id: "c3", name: "edit", result: { type: "content", value: [{ type: "text", text: "ok Maier" }] } },
        { type: "tool-result", id: "c4", name: "read", result: { type: "error", value: "Maier fehlt" } }] },
    ],
  }
}

test("every text of a request is collected with its mode and source", () => {
  const batch = core.piiCollect(request(), {})
  assert.deepEqual(plain(batch.items.map((item) => [item.mode, item.source, item.text])), [
    ["vault", "", "Du bist ein Agent."],
    ["full", "Eingabe", "Brief an Lukas Maier"],
    ["vault", "", "Maier ist der Kunde"],
    ["vault", "", "Ich lese."],
    ["vault", "", "/tmp/Maier.txt"],
    ["vault", "", "ls"],
    ["vault", "", "Maier"],
    ["full", "Werkzeug read · tmp/Maier.txt", "Inhalt Maier"],
    ["fast", "Werkzeug bash · ls", "x Maier"],
    ["vault", "Werkzeug edit", "ok Maier"],
    ["fast", "Werkzeug read", "Maier fehlt"],
  ])
  assert.equal(core.piiCollect(request(), { system: false }).items.length, 10)
})

test("texts opencode itself put into the user's role are searched for known values only", () => {
  const input = () => ({ messages: [
    { id: "m1", role: "user", content: [{ type: "text", text: "Brief an Lukas Maier" }] },
    { id: "m2", role: "user", content: [{ type: "text", text: "Skill: schreibe an Max Mustermann" }] },
    { id: "m3", role: "user", content: [{ type: "text", text: "<conversation-checkpoint>…" }] },
    { id: "m4", role: "user", content: [{ type: "text", text: "Bericht des Unteragenten" }] },
    { id: "m5", role: "user", content: [{ type: "text", text: "Ausgabe von !cat kunden.txt" }] },
    { id: "m6", role: "user", content: [{ type: "text", text: "nicht im gespeicherten Chat" }] },
    { role: "user", content: [{ type: "text", text: "ohne Kennung" }] }] })
  const kinds = { m1: "user", m2: "skill", m3: "compaction", m4: "synthetic", m5: "shell" }
  assert.deepEqual(plain(core.piiCollect(input(), {}, kinds).items.map((item) => [item.mode, item.source])), [
    ["full", "Eingabe"], ["vault", ""], ["vault", ""], ["vault", ""], ["full", "Eingabe"], ["full", "Eingabe"], ["full", "Eingabe"]])
  assert.ok(core.piiCollect(input(), {}).items.every((item) => item.mode === "full"), "without the kinds everything is the user's")
})

test("masked texts are written into a copy: the stored messages stay as they are", () => {
  const input = request()
  const stored = input.messages.slice()
  const before = JSON.stringify(stored)
  const batch = core.piiCollect(input, {})
  const masked = batch.apply(batch.items.map((item) => item.text.replace(/(Lukas )?Maier/g, "[[PERSON_1]]")))
  assert.equal(masked, true)
  assert.equal(JSON.stringify(stored), before, "the chat's own message objects were changed")
  const sent = JSON.stringify(input.messages) + JSON.stringify(input.system)
  assert.ok(!sent.includes("Maier"))
  assert.equal(input.messages[1].content[2].input.path, "/tmp/[[PERSON_1]].txt")
  assert.equal(input.messages[1].content[2].input.limit, 5)
  assert.deepEqual(plain(input.messages[1].content[3].input.args), ["[[PERSON_1]]"])
  assert.equal(input.messages[2].content[1].result.value.output, "x [[PERSON_1]]")
  assert.equal(input.messages[2].content[1].result.value.exitCode, 0)
  assert.equal(input.messages[2].content[2].result.value[0].text, "ok [[PERSON_1]]")
  assert.equal(input.messages[0].content[1].type, "media")
  const untouched = core.piiCollect(request(), {})
  assert.equal(untouched.apply(untouched.items.map((item) => item.text)), false)
})

// A tool result that is data: a list of customers inside an object, with everything JSON can hold.
const ROWS = { total: 2, next: null, rows: [
  { id: 1, Nachname: "Huber", "E-Mail": "a@b.at", aktiv: true, saldo: -12.5, tags: ["neu"], adresse: { ort: "Graz" } },
  { id: 2, Nachname: "Maier", "E-Mail": "p@b.at", aktiv: false, saldo: 0, tags: [], adresse: { ort: "Wien" } }] }

function dataRequest(value, name = "mcp_crm_list") {
  return { messages: [
    { role: "assistant", content: [{ type: "tool-call", id: "c1", name, input: { query: "alle Kunden" } }] },
    { role: "tool", content: [{ type: "tool-result", id: "c1", name, result: { type: "json", value } }] }] }
}

test("a tool result with a list of objects goes to the service as one JSON document", () => {
  const input = dataRequest(ROWS)
  const stored = JSON.stringify(input.messages)
  const batch = core.piiCollect(input, {})
  const item = batch.items.at(-1)
  assert.deepEqual(plain(item), { text: JSON.stringify(ROWS), mode: "fast", source: "Werkzeug mcp_crm_list · alle Kunden", format: "json" })
  assert.equal(batch.items.length, 2, "one item for the whole result, not one per string")
  // The service changes string values only.
  const masked = JSON.parse(item.text)
  masked.rows.forEach((row, index) => { row.Nachname = `[[PERSON_${index + 1}]]`; row["E-Mail"] = `[[EMAIL_ADDRESS_${index + 1}]]` })
  assert.equal(batch.apply([batch.items[0].text, JSON.stringify(masked, null, 1)]), true)
  const value = input.messages[1].content[0].result.value
  assert.deepEqual(plain(value), { total: 2, next: null, rows: [
    { id: 1, Nachname: "[[PERSON_1]]", "E-Mail": "[[EMAIL_ADDRESS_1]]", aktiv: true, saldo: -12.5, tags: ["neu"], adresse: { ort: "Graz" } },
    { id: 2, Nachname: "[[PERSON_2]]", "E-Mail": "[[EMAIL_ADDRESS_2]]", aktiv: false, saldo: 0, tags: [], adresse: { ort: "Wien" } }] })
  assert.deepEqual(Object.keys(value.rows[0]), Object.keys(ROWS.rows[0]), "keys and their order are untouched")
  assert.equal(stored.includes("Huber"), true)
  assert.ok(JSON.stringify(input.messages).includes("[[PERSON_1]]") && !JSON.stringify(input.messages).includes("Huber"))
  // The mode follows the tool and its source, as for any result.
  assert.equal(core.piiCollect(dataRequest(ROWS, "read"), {}).items.at(-1).mode, "full")
  assert.equal(core.piiCollect(dataRequest(ROWS, "webfetch"), {}).items.at(-1).mode, "vault")
})

test("only lists of objects travel whole; other results are walked string by string as before", () => {
  assert.equal(core.piiHasRows(ROWS), true)
  assert.equal(core.piiHasRows([{ a: "x" }, { a: "y" }]), true)
  assert.equal(core.piiHasRows({ a: { b: [[{ n: 1 }, { n: 2 }]] } }), true)
  for (const value of [{ output: "x Maier", exitCode: 0 }, ["Huber", "Maier"], [{ name: "Huber" }], [{ a: 1 }, "x"], [], null, "text", 7]) {
    assert.equal(core.piiHasRows(value), false, JSON.stringify(value))
  }
  const batch = core.piiCollect(dataRequest({ output: "x Maier", files: ["Maier.txt", "b.txt"], exitCode: 0 }), {})
  assert.deepEqual(plain(batch.items.slice(1)), [
    { text: "x Maier", mode: "fast", source: "Werkzeug mcp_crm_list · alle Kunden" },
    { text: "Maier.txt", mode: "fast", source: "Werkzeug mcp_crm_list · alle Kunden" },
    { text: "b.txt", mode: "fast", source: "Werkzeug mcp_crm_list · alle Kunden" }])
})

test("a JSON result is only put back when it is the same document with other strings", () => {
  const same = (change) => { const copy = plain(ROWS); change(copy); return core.piiSameShape(ROWS, copy) }
  assert.equal(same(() => {}), true)
  assert.equal(same((copy) => { copy.rows[0].Nachname = "[[PERSON_1]]"; copy.rows[1].tags = [] }), true)
  assert.equal(same((copy) => { copy.rows[0].id = "1" }), false, "a number became a string")
  assert.equal(same((copy) => { copy.rows[0].saldo = 12.5 }), false, "a number changed")
  assert.equal(same((copy) => { copy.rows[0].aktiv = false }), false, "a boolean changed")
  assert.equal(same((copy) => { copy.next = "" }), false, "null became a string")
  assert.equal(same((copy) => { copy.rows.pop() }), false, "a row is missing")
  assert.equal(same((copy) => { copy.rows[0].tags.push("x") }), false, "a list grew")
  assert.equal(same((copy) => { delete copy.rows[0].Nachname; copy.rows[0]["[[PERSON_1]]"] = "Huber" }), false, "a key was masked")
  assert.equal(same((copy) => { const { id, ...rest } = copy.rows[0]; copy.rows[0] = { ...rest, id } }), false, "keys changed their order")
  assert.equal(same((copy) => { copy.rows[0].adresse = "Graz" }), false, "an object became a string")
  assert.equal(same((copy) => { copy.rows[0].Nachname = null }), false, "a string became null")
  // The request is not sent with a result the service garbled: applying it throws.
  for (const answer of ['{"total": 2', "kein JSON", JSON.stringify({ ...ROWS, total: 3 }), JSON.stringify(ROWS.rows), ""]) {
    const batch = core.piiCollect(dataRequest(ROWS), {})
    assert.throws(() => batch.apply([batch.items[0].text, answer]), /nicht als dasselbe JSON zurückgegeben/, answer)
  }
  assert.deepEqual(plain(core.piiMaskedJson(JSON.stringify(ROWS), ROWS)), ROWS)
})

// ---- what comes back ----------------------------------------------------------------

test("placeholders turn back, unknown ones stay, JSON text is escaped", () => {
  assert.equal(core.piiRestoreText("An [[PERSON_1]] und [[PERSON_1v2]], nicht [[PERSON_9]]", MAP), "An Lukas Maier und L. Maier, nicht [[PERSON_9]]")
  assert.equal(core.piiRestoreText('{"a":"[[ORGANIZATION_1]]"}', MAP, true), '{"a":"Firma \\"Muster\\" GmbH"}')
  assert.equal(core.piiRestoreText("[[toString]] [[__proto___1]]", MAP), "[[toString]] [[__proto___1]]")
})

test("a placeholder cut apart by the stream is put together before it is turned back", () => {
  for (const size of [1, 2, 3, 5, 7, 50]) {
    const restorer = core.createPiiRestorer(MAP, false)
    const text = "Hallo [[PERSON_1]], Liste [[1,2]] und [x] an [[EMAIL_ADDRESS_1]]"
    let out = ""
    for (let at = 0; at < text.length; at += size) out += restorer.push(text.slice(at, at + size))
    out += restorer.flush()
    assert.equal(out, "Hallo Lukas Maier, Liste [[1,2]] und [x] an a@b.at", "piece size " + size)
  }
  const restorer = core.createPiiRestorer(MAP, false)
  assert.equal(restorer.push("Text ohne Klammer"), "Text ohne Klammer", "ordinary text is not held back")
})

function sse(events) {
  return events.map((event) => "data: " + (typeof event === "string" ? event : JSON.stringify(event)) + "\n\n").join("")
}
const chunk = (delta, finish) => ({ id: "c1", object: "chat.completion.chunk", model: "m", choices: [{ index: 0, delta, finish_reason: finish || null }] })

function rewrite(text, size) {
  const rewriter = core.createPiiSseRewriter(MAP)
  let out = ""
  for (let at = 0; at < text.length; at += size) out += rewriter.push(text.slice(at, at + size))
  out += rewriter.flush()
  const events = out.split("\n").filter((line) => line.startsWith("data: ") && line !== "data: [DONE]").flatMap((line) => { try { return [JSON.parse(line.slice(6))] } catch { return [] } })
  const join = (pick) => events.map((event) => (event.choices || []).map(pick).join("")).join("")
  return {
    out,
    content: join((choice) => (choice.delta && choice.delta.content) || ""),
    reasoning: join((choice) => (choice.delta && choice.delta.reasoning_content) || ""),
    args: join((choice) => ((choice.delta && choice.delta.tool_calls) || []).map((call) => call.function.arguments || "").join("")),
    events,
  }
}

test("a streamed answer is turned back across deltas: text, reasoning and tool arguments", () => {
  const stream = sse([
    chunk({ role: "assistant", content: "Hallo [[PER" }),
    chunk({ content: "SON_1]], Mail an [[EMAIL_" }),
    chunk({ reasoning_content: "denke an [[PERSON" }),
    chunk({ reasoning_content: "_1v2]]" }),
    chunk({ content: "ADDRESS_1]]" }),
    chunk({ tool_calls: [{ index: 0, id: "t1", type: "function", function: { name: "bash", arguments: '{"command":"echo [[ORGANI' } }] }),
    chunk({ tool_calls: [{ index: 0, function: { arguments: 'ZATION_1]] > [[PERSON_1' } }] }),
    chunk({ tool_calls: [{ index: 0, function: { arguments: ']].txt"}' } }] }),
    chunk({}, "tool_calls"),
    "[DONE]",
  ])
  for (const size of [1, 7, 64, 100000]) {
    const result = rewrite(stream, size)
    assert.equal(result.content, "Hallo Lukas Maier, Mail an a@b.at", "content, network piece " + size)
    assert.equal(result.reasoning, "denke an L. Maier")
    // A shell command: each value is one word of the command.
    assert.deepEqual(JSON.parse(result.args), { command: 'echo Firma\\ \\"Muster\\"\\ GmbH > Lukas\\ Maier.txt' })
    assert.ok(result.out.trimEnd().endsWith("data: [DONE]"))
    assert.ok(!result.out.includes("[[PERSON"), "a placeholder is left")
  }
})

test("text held back at the end of a stream is delivered with the closing event", () => {
  const ended = rewrite(sse([chunk({ content: "Gruß [[PERSON_1" }), chunk({ content: "]]" }), chunk({}, "stop"), "[DONE]"]), 9)
  assert.equal(ended.content, "Gruß Lukas Maier")
  const open = rewrite(sse([chunk({ content: "offen [[PERS" }), chunk({}, "stop"), "[DONE]"]), 11)
  assert.equal(open.content, "offen [[PERS", "an unfinished placeholder is not swallowed")
  const cut = rewrite(sse([chunk({ content: "abgebrochen [[" })]), 5)
  assert.equal(cut.content, "abgebrochen [[")
})

test("other event shapes and plain lines pass; complete placeholders in them are turned back", () => {
  const result = rewrite('event: ping\n: comment\ndata: {"type":"content_block_delta","delta":{"text":"an [[PERSON_1]]"}}\n\ndata: kein json [[PERSON_1]]\n\n', 13)
  assert.ok(result.out.includes("event: ping") && result.out.includes(": comment"))
  assert.ok(result.out.includes('"text":"an Lukas Maier"'))
  assert.ok(result.out.includes("data: kein json [[PERSON_1]]"))
})

test("a response that is one JSON document is turned back", () => {
  const body = JSON.stringify({ choices: [{ message: { role: "assistant", content: "An [[PERSON_1]]",
    tool_calls: [{ function: { name: "x", arguments: '{"to":"[[ORGANIZATION_1]]"}' } }] } }] })
  const restored = JSON.parse(core.piiRestoreBody(body, MAP))
  assert.equal(restored.choices[0].message.content, "An Lukas Maier")
  assert.deepEqual(JSON.parse(restored.choices[0].message.tool_calls[0].function.arguments), { to: 'Firma "Muster" GmbH' })
  assert.equal(core.piiRestoreBody("kein json [[PERSON_1]]", MAP), "kein json [[PERSON_1]]")
  assert.equal(core.piiRestoreBody('{"output":"[[PERSON_1]]"}', MAP), '{"output":"Lukas Maier"}')
})

// ---- a value in its place: search patterns, shell commands, scripts ------------------

const ODD = ["O'Brien", "(0662) 123-456", "a+b.c", "$HOME", "Anna Berger", "C:\\Temp\\neu", 'Firma "Muster" `x` GmbH', "Müller & Söhne; ~ok #1", "a*b?[c]{d,e}!"]
const oddMap = (value) => ({ "[[PERSON_1]]": value })

test("grep: the pattern takes the value as literal text, include and glob patterns as a literal name", () => {
  for (const value of ODD) {
    const pattern = core.piiRestoreIn("regex", "^[[PERSON_1]]$", oddMap(value))
    assert.ok(new RegExp(pattern).test(value), `${value} -> ${pattern}`)
    assert.ok(!new RegExp(pattern).test(value + "x"), pattern)
  }
  assert.equal(core.piiRestoreIn("regex", "[[PERSON_1]]|Brief", oddMap("(0662) 123-456")), "\\(0662\\) 123\\-456|Brief", "the model's own syntax stays")
  assert.equal(core.piiRestoreIn("glob", "**/[[PERSON_1]]*.txt", oddMap("a*b?[c]{d,e}!"), "darwin"), "**/a\\*b\\?\\[c\\]\\{d\\,e\\}\\!*.txt")
  assert.equal(core.piiRestoreIn("glob", "**/[[PERSON_1]]*.txt", oddMap("a*b?[c]{d,e}"), "win32"), "**/a[*]b[?][[]c[]][{]d[,]e[}]*.txt")
  // A grep call: pattern as regex, include as glob, other fields as they are; `literal` takes the value as it is.
  const args = core.piiRestoreToolArgs("grep", JSON.stringify({ pattern: "Tel. [[PERSON_1]]", include: "[[PERSON_1]].md", path: "/x/[[PERSON_1]]" }), oddMap("(0662) 123-456"), "darwin")
  assert.deepEqual(JSON.parse(args), { pattern: "Tel. \\(0662\\) 123\\-456", include: "(0662) 123-456.md", path: "/x/(0662) 123-456" })
  const literal = core.piiRestoreToolArgs("grep", JSON.stringify({ pattern: "[[PERSON_1]]", literal: true }), oddMap("a+b.c"))
  assert.deepEqual(JSON.parse(literal), { pattern: "a+b.c", literal: true })
  const glob = core.piiRestoreToolArgs("glob", JSON.stringify({ pattern: "*[[PERSON_1]]*", path: "[[PERSON_1]]" }), oddMap("a[1]"), "linux")
  assert.deepEqual(JSON.parse(glob), { pattern: "*a\\[1\\]*", path: "a[1]" })
})

// The POSIX shells of this machine: bash (on Windows Git Bash) and zsh where there is one.
function posixShells() {
  const bash = process.platform === "win32"
    ? [process.env.SHELL, process.env.OPENCODE_GIT_BASH_PATH, "C:\\Program Files\\Git\\bin\\bash.exe"].find((file) => file && /bash(\.exe)?$/i.test(file) && existsSync(file))
    : "/bin/bash"
  return [bash, "/bin/zsh"].filter((file) => file && existsSync(file))
}

// Runs a command in a real shell and returns what it printed.
function shell(program, command) {
  return execFileSync(program, ["-c", command], { encoding: "utf8", env: { ...process.env, HOME: "/home/nobody" } })
}

test("shell: a value counts as the text it is in every quoting of a POSIX command", (t) => {
  const programs = posixShells()
  if (!programs.length) return t.skip("no bash on this machine")
  const commands = [
    "printf '%s\\n' [[PERSON_1]]",
    "printf '%s\\n' '[[PERSON_1]]'",
    "printf '%s\\n' \"[[PERSON_1]]\"",
    "printf '%s\\n' x[[PERSON_1]]y",
    "printf '%s\\n' 'a'[[PERSON_1]]\"b\"",
    "printf '%s\\n' \"$(printf '%s' [[PERSON_1]])\"",
    "printf '%s\\n' \"$(printf '%s' \"[[PERSON_1]]\")\"",
    "printf '%s\\n' $'[[PERSON_1]]'",
    "printf '%s\\n' \"`printf '%s' '[[PERSON_1]]'`\"  # [[PERSON_1]] in a comment",
    "cat <<'EOF'\n[[PERSON_1]]\nEOF",
    "cat <<EOF\n[[PERSON_1]]\nEOF",
    "cat <<-\"EOF\"; printf '%s\\n' [[PERSON_1]]\n\t[[PERSON_1]]\n\tEOF",
  ]
  const expected = (command, value) => {
    if (command.startsWith("cat <<-")) return value + "\n" + value + "\n"
    if (command.includes("x[[PERSON_1]]y")) return "x" + value + "y\n"
    if (command.includes("'a'[[")) return "a" + value + "b\n"
    return value + "\n"
  }
  for (const program of programs) {
    for (const value of ODD) {
      for (const command of commands) {
        if (command.includes("`") && /[`\\$]/.test(value)) continue   // backticks nest their own escapes
        // bash 3.2 (macOS) expands braces in "$(… "{d,e}")" though they are quoted; zsh does not.
        if (/bash/.test(program) && command.includes("$(printf '%s' \"") && value.includes("{")) continue
        const posix = core.piiRestoreIn("shell", command, oddMap(value), "darwin")
        const windows = core.piiRestoreIn("shell", command, oddMap(value), "win32-bash")
        if (!value.includes("\\")) assert.equal(windows, posix, "Git Bash on Windows: as on macOS without backslashes")
        // What bash on Windows receives is the command with pairs of backslashes halved.
        assert.equal(core.piiEscapeView("shell", windows, "win32-bash")?.view ?? windows, core.piiEscapeView("shell", posix, "darwin")?.view ?? posix, "the way back undoes both")
        const restored = process.platform === "win32" ? windows : posix
        assert.equal(shell(program, restored), expected(command, value), `${program}: ${JSON.stringify(value)} in ${JSON.stringify(command)} -> ${JSON.stringify(restored)}`)
      }
    }
  }
  assert.equal(core.piiRestoreIn("shell", "echo [[PERSON_1]]", oddMap("Anna Berger"), "darwin"), "echo Anna\\ Berger")
  assert.equal(core.piiRestoreIn("shell", "echo '[[PERSON_1]]'", oddMap("O'Brien"), "darwin"), "echo 'O'\\''Brien'")
  assert.equal(core.piiRestoreIn("shell", "echo \"[[PERSON_1]]\"", oddMap("$HOME"), "darwin"), "echo \"\\$HOME\"")
  assert.equal(core.piiRestoreIn("shell", "cat <<'EOF'\n[[PERSON_1]] $x\nEOF", oddMap("$HOME"), "darwin"), "cat <<'EOF'\n$HOME $x\nEOF", "a quoted here-document takes the value as it is")
  // Windows under PowerShell or cmd: the value stays as it is.
  assert.equal(core.piiRestoreIn("shell", "echo '[[PERSON_1]]'", oddMap("O'Brien"), "win32"), "echo 'O'Brien'")
  assert.equal(core.piiRestoreIn("shell", "echo '[[PERSON_1]]'", oddMap("O'Brien"), "win32-bash"), "echo 'O'\\''Brien'")
  assert.equal(core.piiEscapeView("shell", "echo Anna\\ Berger", "win32-bash").view, "echo Anna Berger")
  assert.equal(core.piiEscapeView("shell", "echo Anna\\ Berger", "win32"), null)
  // Git Bash on Windows: a run of m backslashes of the escaped value written as 2m-1, except before a quote.
  assert.equal(core.piiRestoreIn("shell", "ls [[PERSON_1]]", oddMap("C:\\Temp"), "win32-bash"), "ls C:\\\\\\Temp")
  assert.equal(core.piiRestoreIn("shell", "ls '[[PERSON_1]]'", oddMap("\\\\srv\\x"), "win32-bash"), "ls '\\\\\\srv\\x'")
  assert.equal(core.piiRestoreIn("shell", "ls \"[[PERSON_1]]\"", oddMap("a\\"), "win32-bash"), "ls \"a\\\\\"")
  assert.equal(core.piiEscapeView("shell", "ls 'x\\\\y'", "win32-bash").view, "ls 'x\\y'")
  assert.equal(core.piiEscapeView("shell", "ls 'x\\\\\\y'", "win32-bash").view, "ls 'x\\\\y'")
  // Globs on Windows keep their own escapes, also under Git Bash.
  assert.equal(core.piiRestoreIn("glob", "[[PERSON_1]]", oddMap("a*b"), "win32-bash"), "a[*]b")
})

test("the shell on Windows: Git Bash when SHELL or OPENCODE_GIT_BASH_PATH names it", () => {
  assert.equal(core.piiPlatform("darwin", { SHELL: "/bin/zsh" }), "darwin")
  assert.equal(core.piiPlatform("darwin", {}), "darwin")
  assert.equal(core.piiPlatform("win32", { SHELL: "C:\\Program Files\\Git\\bin\\bash.exe" }), "win32-bash")
  assert.equal(core.piiPlatform("win32", { SHELL: "/usr/bin/bash" }), "win32-bash")
  assert.equal(core.piiPlatform("win32", { OPENCODE_GIT_BASH_PATH: "C:/Program Files/Git/bin/bash.exe" }), "win32-bash")
  assert.equal(core.piiPlatform("win32", { SHELL: "C:\\Windows\\System32\\WindowsPowerShell\\v1.0\\powershell.exe", OPENCODE_GIT_BASH_PATH: "C:/Git/bin/bash.exe" }), "win32")
  assert.equal(core.piiPlatform("win32", { ComSpec: "C:\\Windows\\system32\\cmd.exe" }), "win32")
  // The note for the model: only there, always the same text, short.
  const note = core.piiShellNote("win32-bash")
  assert.match(note, /Git Bash on Windows/)
  assert.match(note, /"C:\/Users\/…"/)
  assert.match(note, /"\/\/server\/share\/…"/)
  assert.match(note, /never \/c\/… and never backslashes/)
  assert.match(note, /cmd or powershell/)
  assert.ok(note.length < 400, note.length)
  assert.equal(core.piiShellNote("win32-bash"), note)
  for (const where of ["win32", "darwin", "linux", ""]) assert.equal(core.piiShellNote(where), "", where)
})

test("execute: a value in a JavaScript string, template or regex counts as the text it is", () => {
  const code = [
    "const out = []",
    "out.push('[[PERSON_1]]', \"[[PERSON_1]]\", `[[PERSON_1]]`, `${'x'}[[PERSON_1]]${1 + 1}`)",
    "out.push(/^[[PERSON_1]]$/.test(value), 6 / 2 / 3) // [[PERSON_1]]",
    "/* [[PERSON_1]] */ out",
  ].join("\n")
  for (const value of [...ODD, "line\nbreak", "${HOME}", "a/b"]) {
    const restored = core.piiRestoreIn("js", code, oddMap(value))
    const out = vm.runInNewContext(restored, { value })
    assert.deepEqual(plain(out), [value, value, value, "x" + value + "2", true, 1], `${JSON.stringify(value)} -> ${restored}`)
  }
  assert.equal(core.piiRestoreIn("js", "const name = '[[PERSON_1]]'", oddMap("O'Brien")), "const name = 'O\\'Brien'")
  assert.equal(core.piiRestoreIn("js", "f([[PERSON_1]])", oddMap("O'Brien")), "f(O'Brien)", "outside a string the value stays as it is")
})

test("tool calls in the stream: tools with a syntax of their own are held until complete, others stream", () => {
  const map = { ...MAP, "[[PHONE_NUMBER_1]]": "(0662) 123-456", "[[PERSON_2]]": "O'Brien" }
  const args = { pattern: "[[PHONE_NUMBER_1]]", path: "/akte/[[PERSON_2]]" }
  const text = JSON.stringify(args)
  const pieces = (value, size) => value.match(new RegExp(`[\\s\\S]{1,${size}}`, "g"))
  for (const size of [1, 3, 7, 1000]) {
    const events = [
      chunk({ tool_calls: [{ index: 0, id: "t1", type: "function", function: { name: "grep", arguments: "" } }] }),
      ...pieces(text, size).map((piece) => chunk({ tool_calls: [{ index: 0, function: { arguments: piece } }] })),
      chunk({ tool_calls: [{ index: 1, id: "t2", type: "function", function: { name: "write", arguments: "" } }] }),
      ...pieces(JSON.stringify({ path: "/a.txt", content: "Für [[PERSON_2]], Tel. [[PHONE_NUMBER_1]]" }), size).map((piece) => chunk({ tool_calls: [{ index: 1, function: { arguments: piece } }] })),
      chunk({}, "tool_calls"),
    ]
    for (const ending of [["[DONE]"], []]) {
      const rewriter = core.createPiiSseRewriter(map)
      const stream = sse([...events, ...ending])
      let out = ""
      for (let at = 0; at < stream.length; at += 5) out += rewriter.push(stream.slice(at, at + 5))
      out += rewriter.flush()
      const parsed = out.split("\n").filter((line) => line.startsWith("data: {")).map((line) => JSON.parse(line.slice(6)))
      const argsOf = (index) => parsed.map((event) => ((event.choices[0].delta || {}).tool_calls || []).filter((call) => call.index === index).map((call) => call.function.arguments || "").join(""))
      const grep = argsOf(0)
      assert.deepEqual(JSON.parse(grep.join("")), { pattern: "\\(0662\\) 123\\-456", path: "/akte/O'Brien" }, "piece " + size)
      assert.equal(grep.filter(Boolean).length, 1, "grep's arguments come as one piece")
      assert.ok(parsed[grep.findIndex(Boolean)].choices[0].finish_reason, "held until the call is complete")
      const write = argsOf(1)
      assert.deepEqual(JSON.parse(write.join("")), { path: "/a.txt", content: "Für O'Brien, Tel. (0662) 123-456" })
      if (size < 1000) assert.ok(write.filter(Boolean).length > 1, "write streams as it comes")
    }
  }
  // Not JSON: every value as it is, as before.
  assert.equal(core.piiRestoreToolArgs("shell", '{"command":"echo [[PERSON_2]]"', map), '{"command":"echo O\'Brien"')
  // A whole message (no stream) and a response body.
  const message = { tool_calls: [{ function: { name: "shell", arguments: JSON.stringify({ command: "echo [[PERSON_1]]" }) } }] }
  core.piiRestoreMessage(message, map)
  assert.deepEqual(JSON.parse(message.tool_calls[0].function.arguments), { command: "echo Lukas\\ Maier" })
  const body = JSON.stringify({ choices: [{ message: { tool_calls: [{ function: { name: "grep", arguments: JSON.stringify({ pattern: "[[PHONE_NUMBER_1]]" }) } }] } }] })
  assert.deepEqual(JSON.parse(JSON.parse(core.piiRestoreBody(body, map)).choices[0].message.tool_calls[0].function.arguments), { pattern: "\\(0662\\) 123\\-456" })
})

test("an escaped value in an earlier tool call is masked as its placeholder again", () => {
  const cases = [
    ["regex", "^[[PERSON_1]]|x\\.y"],
    ["glob", "**/[[PERSON_1]]*"],
    ["shell", "printf '%s\\n' [[PERSON_1]] '[[PERSON_1]]' \"[[PERSON_1]]\" $'[[PERSON_1]]' > a\\ b.txt\ncat <<EOF\n[[PERSON_1]]\nEOF"],
    ["js", "f('[[PERSON_1]]', \"[[PERSON_1]]\", `[[PERSON_1]]`, /[[PERSON_1]]/, 'it\\'s')"],
  ]
  for (const value of [...ODD, "Lukas Maier"]) {
    for (const [kind, original] of cases) {
      const restored = core.piiRestoreIn(kind, original, oddMap(value), "darwin")
      const found = core.piiEscapeView(kind, restored, "darwin")
      if (!found) {
        assert.equal(restored.split(value).join("[[PERSON_1]]"), original, `${kind}: nothing escaped for ${value}`)
        continue
      }
      // What the service does: the known value becomes its placeholder.
      const masked = found.view.split(value).join("[[PERSON_1]]")
      assert.equal(core.piiRemask(restored, found, masked, oddMap(value)), original, `${kind}: ${JSON.stringify(value)} -> ${restored}`)
    }
  }
  assert.equal(core.piiRemask("a\\ b", core.piiEscapeView("shell", "a\\ b", "darwin"), "[[PERSON_1]]", { "[[PERSON_1]]": "x" }), null, "values that do not match up")
  // In a request: the call is searched with the escapes undone and laid back.
  const batch = core.piiCollect({ messages: [{ role: "assistant", content: [{ type: "tool-call", id: "c1", name: "grep",
    input: { pattern: "Tel\\. \\(0662\\) 123\\-456", include: "*.md" } }] }] }, { platform: "darwin" })
  assert.deepEqual(plain(batch.items).map((item) => item.text), ["Tel. (0662) 123-456", "*.md"])
  const texts = ["Tel. [[PHONE_NUMBER_1]]", "*.md"]
  assert.deepEqual(plain(batch.tokens(texts)), ["[[PHONE_NUMBER_1]]"])
  const request = { messages: [{ role: "assistant", content: [{ type: "tool-call", id: "c1", name: "grep", input: { pattern: "Tel\\. \\(0662\\) 123\\-456", include: "*.md" } }] }] }
  const again = core.piiCollect(request, { platform: "darwin" })
  again.apply(texts, { "[[PHONE_NUMBER_1]]": "(0662) 123-456" })
  assert.deepEqual(plain(request.messages[0].content[0].input), { pattern: "Tel\\. [[PHONE_NUMBER_1]]", include: "*.md" })
  const lost = { messages: [{ role: "assistant", content: [{ type: "tool-call", id: "c1", name: "grep", input: { pattern: "Tel\\. \\(0662\\) 123\\-456" } }] }] }
  core.piiCollect(lost, { platform: "darwin" }).apply(["Tel. [[PHONE_NUMBER_1]]"], {})
  assert.equal(lost.messages[0].content[0].input.pattern, "Tel. [[PHONE_NUMBER_1]]", "without the values the masked view goes, never the value")
})

// ---- the vault client -----------------------------------------------------------------

function fakeService(routes) {
  const calls = []
  const transport = async (method, path, body) => {
    calls.push({ method, path, body })
    const handler = routes[method + " " + path.split("?")[0]]
    if (!handler) return { status: 404, body: JSON.stringify({ detail: "Not Found" }) }
    return { status: 200, body: JSON.stringify(handler(body, path)) }
  }
  return { transport, calls }
}

test("the vault client speaks the service's interface", async () => {
  const service = fakeService({
    "POST /v1/anonymize": (body) => ({ texts: body.items.map(() => "x"), review: null }),
    "POST /v1/deanonymize": (body) => ({ texts: body.texts.map((text) => text.toUpperCase()) }),
    "GET /v1/sessions/ses%2F1/tokens": () => ({ tokens: MAP }),
    "POST /v1/review/r1/attend": () => ({ id: "r1", session_id: "ses/1", items: [] }),
    "POST /v1/review/r1/wait": () => ({ status: "resolved" }),
    "POST /v1/review/r1/resolve": (body) => ({ status: "resolved", count: body.decisions.length }),
    "POST /v1/decisions": (body) => ({ status: "ok", saved: body.decisions.length }),
  })
  const vault = core.createVaultClient(service.transport)
  await vault.anonymize("ses/1", [{ text: "a", mode: "full", source: "Eingabe" }], true)
  assert.deepEqual(plain(service.calls[0].body), { session_id: "ses/1", items: [{ text: "a", mode: "full", source: "Eingabe" }], interactive: true, confidential: true })
  assert.deepEqual(plain(await vault.deanonymize("ses/1", ["a"])), ["A"])
  assert.equal((await vault.tokens("ses/1"))["[[PERSON_1]]"], "Lukas Maier")
  assert.equal((await vault.attend("r1")).id, "r1")
  assert.equal(service.calls.at(-1).path, "/v1/review/r1/attend")
  assert.equal(await vault.wait("r1"), "resolved")
  await vault.resolve("r1", { 2: "false_positive", 5: "once" }, "confirmed")
  assert.deepEqual(plain(service.calls.at(-1).body), { decisions: [{ index: 2, decision: "false_positive" }, { index: 5, decision: "once" }], default: "confirmed" })
  await vault.decide("ses/1", [{ entity_type: "PERSON", text: "X", decision: "reset" }])
  assert.equal(service.calls.at(-1).body.session_id, "ses/1")
})

test("errors of the service are named, an unreachable service too", async () => {
  const vault = core.createVaultClient(async () => ({ status: 401, body: JSON.stringify({ detail: "Zugangsschlüssel fehlt oder ist falsch" }) }))
  await assert.rejects(vault.stats(), /PII-Dienst: Zugangsschlüssel fehlt oder ist falsch/)
  const down = core.createVaultClient(async () => { throw new Error("fetch failed") })
  await assert.rejects(down.health(), /PII-Dienst nicht erreichbar: fetch failed/)
  const broken = core.createVaultClient(async () => ({ status: 502, body: "<html>" }))
  await assert.rejects(broken.health(), /HTTP 502/)
})

// ---- review helpers -------------------------------------------------------------------

test("review items: groups, context, choices", () => {
  const items = [
    { index: 1, entity_type: "PERSON", text: "Lukas Maier", context: "Bericht an Herrn Mag. Lukas Maier und prüfe das Modul" },
    { index: 2, entity_type: "ORGANIZATION", text: "LoggerFactory", context: "" },
    { index: 3, entity_type: "PERSON", text: "Anna Berger", context: "Anna Berger" },
  ]
  assert.deepEqual(plain(core.piiReviewGroups(items).map((group) => [group.title, group.items.length])), [["Person", 2], ["Organisation", 1]])
  assert.equal(core.piiContextLine(items[0], 12), "… Herrn Mag. [Lukas Maier] und prüfe d…")
  assert.equal(core.piiContextLine(items[1]), "")
  // Two ratings per row: Enter goes maskieren ↔ Fehlalarm.
  assert.equal(core.piiNextDecision("confirmed"), "false_positive")
  assert.equal(core.piiNextDecision("false_positive"), "confirmed")
  assert.deepEqual(plain(core.PII_REVIEW_ORDER), ["confirmed", "false_positive"])
  assert.equal(core.piiChoiceSummary(items, { 2: "false_positive" }), "2 maskieren · 1 Fehlalarm")
  assert.equal(core.piiChoiceSummary(items, {}), "3 maskieren")
  assert.equal(core.piiType("AT_SVNR"), "Sozialversicherungsnummer")
  assert.equal(core.piiType("NEU"), "NEU")
})

test("review context: composed and decomposed letters, emoji before the name", () => {
  // mac-test, beta 211: »[Martina Schubertov]á« – the name is shown whole, also when the context
  // came with »a« + U+0301 and the finding composed (or the other way round)
  const nfd = "Bitte an Martina Schubertová senden".normalize("NFD")
  assert.equal(core.piiContextLine({ text: "Martina Schubertová", context: nfd }), "Bitte an [Martina Schubertová] senden")
  assert.equal(core.piiContextLine({ text: "Martina Schubertová".normalize("NFD"), context: "an Martina Schubertová" }), "an [Martina Schubertová]")
  // emoji count two UTF-16 units: the name stays whole and no emoji is cut in half
  const emoji = "😀🎉😀 Kollegin Jana Nováková und Herr Šimon Dvořák sind da."
  assert.equal(core.piiContextLine({ text: "Šimon Dvořák", context: emoji }), emoji.replace("Šimon Dvořák", "[Šimon Dvořák]"))
  const short = core.piiContextLine({ text: "Đorđević", context: "😀😀😀😀 Đorđević" }, 3)
  assert.ok(short.endsWith("[Đorđević]") && !/[\uD800-\uDBFF](?![\uDC00-\uDFFF])|(?<![\uD800-\uDBFF])[\uDC00-\uDFFF]/.test(short), short)
  // a mark without a composed letter (»n« + U+0308) is not cut off its letter
  const marked = { text: "Øster", context: "Frau Øster ruft Spin\u0308al Müller-Lüdenscheidt".normalize("NFD") }
  assert.equal(core.piiContextLine(marked, 10), "Frau [Øster] ruft Spi…")
  assert.equal(core.piiContextLine(marked, 11), "Frau [Øster] ruft Spin\u0308…")
})

const COLUMN = { index: 4, entity_type: "PERSON", text: "Nachname", score: null, context: "", source: "Werkzeug read · kunden.csv", masked: false,
  column: { headers: ["Nachname"], format: "csv", rows: 5000, count: 312, samples: ["Huber", "Maier", "Gruber"] } }
const PAIR = { index: 5, entity_type: "PERSON", text: "Vorname + Nachname", context: "", source: "", masked: true,
  column: { headers: ["Vorname", "Nachname"], format: "json", rows: 2, count: 1, samples: ["Anna Huber"] } }

test("a column is one review item: its title, its group, its choices", () => {
  const single = { index: 1, entity_type: "PERSON", text: "Lukas Maier", context: "an Lukas Maier und" }
  assert.equal(core.piiIsColumn(COLUMN), true)
  assert.equal(core.piiIsColumn(single), false)
  assert.equal(core.piiColumnTitle(COLUMN), "Spalte „Nachname“ · Person · 312 Werte · Beispiele: Huber, Maier, Gruber, …")
  assert.equal(core.piiColumnTitle(PAIR), "Spalten „Vorname“ + „Nachname“ · Person · 1 Wert · Beispiele: Anna Huber")
  assert.equal(core.piiColumnTitle({ entity_type: "IBAN_CODE", text: "Konto", column: { count: 2 } }), "Spalte „Konto“ · IBAN · 2 Werte")
  assert.equal(core.piiItemTitle(COLUMN), core.piiColumnTitle(COLUMN))
  assert.equal(core.piiItemTitle(single), "Lukas Maier")
  assert.equal(core.piiContextLine(COLUMN), "")
  // Whole columns are listed first and together; single values by type as before.
  const items = [single, { index: 2, entity_type: "EMAIL_ADDRESS", text: "a@b.at", context: "" }, COLUMN, PAIR]
  assert.deepEqual(plain(core.piiReviewGroups(items).map((group) => [group.type, group.title, group.items.map((item) => item.index)])),
    [["COLUMN", "Ganze Spalten", [4, 5]], ["PERSON", "Person", [1]], ["EMAIL_ADDRESS", "E-Mail", [2]]])
  assert.equal(core.piiItemGroup(COLUMN), "COLUMN")
  assert.equal(core.piiItemGroup(single), "PERSON")
  // The decisions are worded for a column, and say that a false positive stays in this chat.
  assert.deepEqual(["confirmed", "once", "false_positive"].map((decision) => core.piiDecisionLabel(COLUMN, decision)),
    ["Spalte maskieren und für mich merken", "Spalte nur in diesem Chat maskieren", "Fehlalarm, nur für diesen Chat"])
  assert.deepEqual(["confirmed", "once", "false_positive"].map((decision) => core.piiDecisionLabel(COLUMN, decision, true)),
    ["Spalte maskieren", "nur dieser Chat", "Fehlalarm in diesem Chat"])
  assert.deepEqual(["confirmed", "once", "false_positive"].map((decision) => core.piiDecisionLabel(single, decision, true)),
    ["maskieren", "nur dieser Chat", "Fehlalarm"])
  assert.equal(core.piiDecisionLabel(undefined, "false_positive"), "Fehlalarm, für mich merken")
  // In the review a column has the same two ratings as a value; its Fehlalarm stays in this chat.
  assert.deepEqual(["confirmed", "false_positive"].map((decision) => core.piiReviewLabel(COLUMN, decision, true)), ["maskieren", "Fehlalarm"])
  assert.match(core.piiReviewLabel(COLUMN, "false_positive"), /nur in diesem Chat/)
  // A column counts as one entry of the review, whatever it holds.
  assert.equal(core.piiChoiceSummary(items, { 4: "false_positive" }), "3 maskieren · 1 Fehlalarm")
})

test("review: the two buttons give every row its decision for this chat or for all chats", async () => {
  const items = [{ index: 1, entity_type: "PERSON", text: "Lukas Maier" }, { index: 2, entity_type: "PERSON", text: "Anna" }, COLUMN]
  const choices = { 2: "false_positive", 4: "false_positive" }
  assert.deepEqual(plain(core.PII_REVIEW_SCOPE), { chat: "Nur dieser Chat", all: "In allen Chats" })
  assert.equal(core.piiReviewChoice(items[0], choices), "confirmed", "no choice: the preset maskieren")
  assert.deepEqual(plain(core.piiReviewDecisions(items, choices, "all")), { 1: "confirmed", 2: "false_positive", 4: "false_positive" })
  assert.deepEqual(plain(core.piiReviewDecisions(items, choices, "chat")), { 1: "once", 2: "once_false_positive", 4: "once_false_positive" })
  // Every row goes out by name; the default only matches the scope.
  const calls = []
  const vault = { resolve: async (id, decisions, rest) => { calls.push([id, decisions, rest]); return { status: "resolved" } } }
  assert.equal((await core.piiResolveReview(vault, "r1", items, choices, "chat")).status, "resolved")
  assert.deepEqual(plain(calls), [["r1", { 1: "once", 2: "once_false_positive", 4: "once_false_positive" }, "once"]])
  // A service before 1.8.0 refuses the chat-only Fehlalarm: those rows are masked in this chat instead.
  const sent = []
  const older = { resolve: async (id, decisions, rest) => {
    sent.push({ ...decisions })
    if (Object.values(decisions).includes("once_false_positive")) throw Object.assign(new Error("unbekannte Entscheidung"), { status: 400 })
    return { status: "resolved" }
  } }
  await core.piiResolveReview(older, "r2", items, choices, "chat")
  assert.deepEqual(plain(sent[1]), { 1: "once", 2: "once", 4: "once" })
  // Other errors are not hidden.
  const broken = { resolve: async () => { throw Object.assign(new Error("weg"), { status: 502 }) } }
  await assert.rejects(core.piiResolveReview(broken, "r3", items, choices, "chat"), /weg/)
})

test("findings of a chat: open ones first", () => {
  const findings = [
    { entity_type: "PERSON", index: 1, rating: "confirmed", masked: true },
    { entity_type: "IBAN_CODE", index: 1, rating: "open", masked: true },
    { entity_type: "ORGANIZATION", index: 1, rating: "false_positive", masked: false },
  ]
  assert.deepEqual(plain(core.piiSortedFindings(findings).map((finding) => finding.entity_type)), ["IBAN_CODE", "PERSON", "ORGANIZATION"])
  assert.equal(core.piiFindingFooter(findings[2]), "Fehlalarm · nicht maskiert")
})

test("a finding says whose decision holds for it", () => {
  const footer = (extra) => core.piiFindingFooter({ rating: "false_positive", masked: false, ...extra })
  assert.equal(footer({ reason: "user" }), "Fehlalarm · deine Entscheidung · nicht maskiert")
  assert.equal(footer({ reason: "team", by: "Buchhaltung" }), "Fehlalarm · Team Buchhaltung · nicht maskiert")
  assert.equal(footer({ reason: "all", origin: "rule" }), "Fehlalarm · alle (aus Stimmen abgeleitet) · nicht maskiert")
  assert.equal(footer({ reason: "all", origin: "bestand" }), "Fehlalarm · alle (Bestand) · nicht maskiert")
  assert.equal(core.piiFindingFooter({ rating: "confirmed", masked: true, reason: "column" }), "bestätigt · Spaltenregel · maskiert")
  assert.equal(core.piiFindingFooter({ rating: "once", masked: true, reason: "chat" }), "nur dieser Chat · maskiert")
  assert.equal(core.piiFindingFooter({ rating: "once_false_positive", masked: false, reason: "chat" }), "Fehlalarm · nur dieser Chat · nicht maskiert")
})

test("column rules are listed and deleted through the service", async () => {
  const calls = []
  const vault = core.createVaultClient(async (method, path, body) => {
    calls.push([method, path])
    return { status: 200, body: JSON.stringify(method === "GET" ? { rules: [{ id: 7, label: "Nachname" }] } : { status: "deleted" }) }
  })
  assert.deepEqual(plain(await vault.columnRules()), [{ id: 7, label: "Nachname" }])
  await vault.deleteColumnRule(7)
  assert.deepEqual(calls, [["GET", "/v1/column-rules"], ["DELETE", "/v1/column-rules/7"]])
})

test("local models are named in the options", () => {
  const canto = { providerID: "llmrouter", id: "canto-4" }
  assert.equal(core.piiModelName(canto), "llmrouter/canto-4")
  assert.equal(core.piiModelName({ providerID: "llmrouter", modelID: "canto-4" }), "llmrouter/canto-4")
  assert.equal(core.piiLocalModel(canto, { localModels: ["llmrouter/canto-4"] }), true)
  assert.equal(core.piiLocalModel(canto, { localModels: "canto-4, other" }), true)
  assert.equal(core.piiLocalModel(canto, { plainModels: ["canto-4"] }), true, "the older option name still works")
  assert.equal(core.piiLocalModel({ providerID: "llmrouter", id: "epos-5.3" }, { localModels: ["canto-4"] }), false)
  assert.equal(core.piiLocalModel(canto, {}), false, "nothing is local unless named")
})

test("the message for a stopped confidential request says what, where and what to do", () => {
  const hits = [{ marker: "STRENG VERTRAULICH", source: "Werkzeug read", context: "…" }, { marker: "Top Secret", source: "", context: "…" }]
  assert.equal(core.piiConfidentialMessage(hits, { providerID: "llmrouter", id: "epos-5.3" }, { localModels: ["llmrouter/canto-4"] }),
    "Streng vertraulich: „STRENG VERTRAULICH“ (Werkzeug read), „Top Secret“. Die Anfrage wurde nicht an llmrouter/epos-5.3 gesendet. " +
    "Wähle ein lokales Modell (llmrouter/canto-4) und sende die Nachricht noch einmal.")
  assert.match(core.piiConfidentialMessage(hits, null, {}), /nicht an das Cloud-Modell gesendet.*Plugin-Option localModels/)
})

// ---- options ---------------------------------------------------------------------------

test("options fall back to this plugin's entry in opencode.json, placeholders resolved", () => {
  const files = {
    "/h/.config/opencode/opencode.json": JSON.stringify({ plugins: [
      "other-plugin",
      { package: "git+https://github.com/alexioklini/opencode4brain.git#v0.4.0",
        options: { vaultURL: "{file:piivault.url}", vaultKey: "{file:~/keys/vault}", baseURL: "{env:ROUTER}", fullTools: ["mcp_mail_read"] } },
    ] }),
    "/h/.config/opencode/piivault.url": "http://m4:8765\n",
    "/h/keys/vault": "geheim\n",
  }
  const read = (file) => { if (!(file in files)) throw new Error("ENOENT"); return files[file] }
  const options = core.piiResolveOptions({}, read, { ROUTER: "http://r/v1" }, "/h")
  assert.deepEqual(plain(options), { vaultURL: "http://m4:8765", vaultKey: "geheim", baseURL: "http://r/v1", fullTools: ["mcp_mail_read"] })
  const given = { vaultURL: "http://x", vaultKey: "k" }
  assert.equal(core.piiResolveOptions(given, read, {}, "/h"), given)
  assert.deepEqual(plain(core.piiResolveOptions({}, () => { throw new Error("ENOENT") }, {}, "/h")), {})
})

test("the user's key takes the place of the service's token wherever the vault is called", () => {
  const files = {
    "/h/.config/opencode/opencode.json": JSON.stringify({ plugins: [
      { package: "opencode4brain", options: { vaultURL: "http://m4:8765", userKey: "{file:nutzer.key}" } },
    ] }),
    "/h/.config/opencode/nutzer.key": "lru-anna\n",
  }
  const read = (file) => { if (!(file in files)) throw new Error("ENOENT"); return files[file] }
  assert.deepEqual(plain(core.piiResolveOptions({}, read, {}, "/h")), { vaultURL: "http://m4:8765", userKey: "lru-anna", vaultKey: "lru-anna" })
  // Both given: the person's key is used, the service's token is not sent.
  assert.equal(core.piiResolveOptions({ vaultURL: "http://x", userKey: "lru-b", vaultKey: "dienst" }, read, {}, "/h").vaultKey, "lru-b")
  // Given options with an unresolved key fall back to the file, as before.
  assert.equal(core.piiResolveOptions({ vaultURL: "http://x", userKey: "{file:nutzer.key}" }, read, {}, "/h").vaultKey, "lru-anna")
})

test("terminal half without options finds them under the unpacked release folder (opencode 2.6)", () => {
  const files = {
    "/h/.config/opencode/opencode.json": JSON.stringify({ plugin: [["/h/.brain-setup/plugins/opencode4brain-0.33.0", { vaultURL: "{file:piivault.url}", userKey: "{file:nutzer.key}" }],
      ["/h/.brain-setup/plugins/wiki-2.0.12", { vaultURL: "http://fremd", userKey: "x" }]] }),
    "/h/.config/opencode/piivault.url": "http://m4:8765\n",
    "/h/.config/opencode/nutzer.key": "lru-anna\n",
  }
  const read = (file) => { if (!(file in files)) throw new Error("ENOENT"); return files[file] }
  const got = core.piiResolveOptions(undefined, read, {}, "/h")
  assert.equal(got.vaultURL, "http://m4:8765")
  assert.equal(got.vaultKey, "lru-anna")
})

test("plugin name from every package spec form", () => {
  for (const spec of ["opencode4brain", "opencode4brain@0.4.0", "/Users/x/dev/opencode4brain/", "C:\\dev\\opencode4brain",
    "git+https://github.com/alexioklini/opencode4brain.git#v0.4.0", "github:alexioklini/opencode4brain#v0.4.0",
    // the folders brain-setup unpacks release zips into (opencode 2.6 gives the terminal half no options)
    "C:/Users/x/.brain-setup/plugins/opencode4brain-0.33.0", "/Users/x/.brain-setup/plugins/opencode4brain-0.33.0-r2/"]) {
    assert.equal(core.piiPackageName(spec), "opencode4brain", spec)
  }
})

// ---- status and events ------------------------------------------------------------------

test("/pii-status names the service, what it holds, local models and the confidentiality rule", () => {
  const report = core.piiStatusReport("ses_1", { dialog: false, url: "http://m4:8765", options: { localModels: ["llmrouter/canto-4"] },
    health: { version: "1.0.0" }, stats: { decisions: { confirmed: 4, false_positive: 2 }, sessions: 3, entities: 17 } })
  assert.match(report, /PII-Dienst: http:\/\/m4:8765 · erreichbar, Version 1\.0\.0/)
  assert.match(report, /4 maskieren, 2 Fehlalarm · Chats mit Funden: 3 · maskierte Werte: 17/)
  assert.match(report, /Lokale Modelle \(ohne Prüfung und Maskierung\): llmrouter\/canto-4/)
  assert.match(report, /Streng vertrauliche Daten: sperren Cloud-Modelle/)
  const who = (me) => core.piiStatusReport("ses_1", { url: "http://m4:8765", options: {}, me })
  assert.match(who({ admin: false, user: { id: 1, name: "anna", display_name: "Anna Berger", teams: [{ id: 7, name: "Buchhaltung" }] } }),
    /Angemeldet als: Anna Berger \(anna\) · Teams: Buchhaltung/)
  assert.match(who({ admin: false, user: { id: 2, name: "bert", display_name: "bert", teams: [] } }), /Angemeldet als: bert · kein Team/)
  assert.match(who({ admin: true }), /Verwaltungsschlüssel des Dienstes/)
  assert.doesNotMatch(who(null), /Angemeldet/)
  const bare = core.piiStatusReport("", { url: "", error: "fetch failed", options: { confidential: false } })
  assert.match(bare, /nicht eingerichtet · nicht erreichbar – fetch failed/)
  assert.match(bare, /keine benannt/)
  assert.match(bare, /werden nicht geprüft/)
})

test("/pii-status says in words which kinds of values the service does not protect (service 1.9.0)", () => {
  const status = (types) => core.piiStatusReport("ses_1", { url: "http://m4:8765", options: {}, health: { version: "1.9.0", types } })
  assert.match(status({ off: ["LOCATION"], column_only: ["ORGANIZATION"] }),
    /\nOrte werden nicht geschützt; Firmennamen nur in Tabellenspalten \(z\. B\. »Firma«\)\n/)
  assert.match(status({ off: ["LOCATION", "ORGANIZATION"], column_only: [] }), /\nOrte und Firmennamen werden nicht geschützt\n/)
  assert.doesNotMatch(status({ off: [], column_only: [] }), /geschützt/)
  assert.doesNotMatch(status(undefined), /geschützt/, "a service before 1.9.0 says nothing about it")
})

test("values masked without asking in a chat »Automatisch schützen« are „automatisch geschützt“, not open (service 1.9.0)", () => {
  const data = core.piiAutoRated({ values: 3, open: 2, auto: 2, findings: [
    { entity_type: "PERSON", index: 1, text: "a", rating: "open", auto: true }, { entity_type: "PERSON", index: 2, text: "b", rating: "open", auto: true }, { entity_type: "PERSON", index: 3, text: "c", rating: "confirmed" }],
  groups: [{ key: "g", rating: "open", auto: true }] })
  assert.deepEqual(plain(data.findings.map((f) => f.rating)), ["auto", "auto", "confirmed"])
  assert.equal(data.groups[0].rating, "auto")
  assert.equal(data.open, 0)
  assert.ok(core.piiUndecided(data.findings[0]) && !core.piiUndecided(data.findings[2]))
  assert.deepEqual(plain(core.piiUndecidedPart(data)), { label: "Automatisch geschützt", summary: "automatisch geschützt", count: 2, open: 0 })
  assert.equal(core.piiFindingFooter({ ...data.findings[0], masked: true }), "automatisch geschützt · maskiert")
  assert.deepEqual(plain(core.piiKeepOrder(null, data.findings).map((f) => f.text)), ["a", "b", "c"])
  // an asking chat, or a service before 1.9.0 (no `auto`): as before
  const older = core.piiAutoRated({ values: 2, open: 1, findings: [{ text: "a", rating: "open" }, { text: "c", rating: "confirmed" }] })
  assert.equal(older.findings[0].rating, "open")
  assert.deepEqual(plain(core.piiUndecidedPart(older)), { label: "Ohne Entscheidung", summary: "ohne Entscheidung", count: 1, open: 1 })
})

test("reviews are announced as an event of this plugin; nothing in the core is a timer", () => {
  assert.equal(core.PII_REVIEW_EVENT, "rpc." + core.PII_RPC.id + ".review")
  assert.ok(!/setInterval|setTimeout/.test(source))
})

// ---- MoA (llm-router) ------------------------------------------------------------------

const RUN = { id: "moa_1", status: "partial", duration_ms: 9000, events: [{ kind: "run_started", at: 1795700000 }],
  experts: [{ model: "deepseek/deepseek-v4.1-flash", status: "complete", duration_ms: 2400, usage: { fresh_in: 250, out: 180 } },
    { model: "glm-5.3-flash", status: "failed", duration_ms: 400, http_status: 502, usage: null }],
  synthesis: { model: "glm-5.3", status: "complete", duration_ms: 4500, usage: { fresh_in: 500, out: 200 } } }

test("MoA runs come from the router per opencode session; summary uses display names", async () => {
  const service = fakeService({ "GET /v1/orchestration/moa/latest": () => ({ runs: [RUN] }) })
  const router = core.createRouterClient(service.transport)
  assert.equal((await router.moaRuns("ses_1", 5))[0].id, "moa_1")
  assert.equal(service.calls[0].path, "/v1/orchestration/moa/latest?client_session=ses_1&limit=5")
  const names = core.moaModelNames(JSON.stringify({ provider: { r: { models: {
    "rhapsody-4.1": { id: "deepseek/deepseek-v4.1-flash", name: "Rhapsody 4.1 (Standard)" }, "epos-5.3": { id: "glm-5.3", name: "Epos 5.3 (Top-Tier)" } } } } }))
  assert.equal(core.moaSummary(RUN, names), "MoA ◐ 9,0 s · Rhapsody 4.1 ✓ 2,4 s · glm-5.3-flash ✗ 502 0,4 s · Synthese Epos 5.3 ✓ 4,5 s")
  assert.match(core.moaDetails(RUN, names), /Experten:/)
})

test("MoA watcher announces each finished run once, not the ones already there", async () => {
  let runs = [{ id: "a", status: "complete" }]
  const announced = []
  const watch = core.createMoaWatcher({ moaRuns: async () => runs }, (run) => announced.push(run.id))
  await watch("s")
  runs = [{ id: "b", status: "complete" }, { id: "c", status: "running" }, { id: "a", status: "complete" }]
  await watch("s")
  await watch("s")
  assert.deepEqual(announced, ["b"])
})

test("the helper files of a chat are searched for known values only, always", () => {
  // The chat this comes from: a script of the model wrote the text of its own PDF to a file, the
  // model read that file, and the user was asked about what the model itself had written.
  const own = (file) => core.piiInside("C:\\Users\\a\\AppData\\Local\\Temp\\opencode\\ses_1", file)
  const modes = (steps, options = {}, ask = own) => plain(core.piiCollect(fileRequest(steps), options, {}, ask && { helper: ask }).items
    .filter((item) => item.source).map((item) => item.mode))
  const check = "C:\\Users\\a\\AppData\\Local\\Temp\\opencode\\ses_1\\pdf_check.txt"
  assert.deepEqual(modes([["read", check]]), ["vault"], "a helper file")
  assert.deepEqual(modes([["read", "c:/users/a/appdata/local/temp/opencode/SES_1/pdf_check.txt"]]), ["vault"], "Windows paths without case")
  assert.deepEqual(modes([["read", check]], { modelFiles: false }), ["vault"], "fixed: no setting brings the search back")
  assert.deepEqual(modes([["read", check]], { sources: [{ tool: "read", mode: "full" }] }), ["vault"], "nor a rule")
  assert.deepEqual(modes([["read", check]], { fullTools: "read" }), ["vault"])
  assert.deepEqual(modes([["read", check, "error"]]), ["fast"], "an error message is not the file")
  assert.deepEqual(modes([["read", "C:\\Users\\a\\AppData\\Local\\Temp\\opencode\\ses_2\\pdf_check.txt"]]), ["full"], "the helper file of another chat")
  assert.deepEqual(modes([["read", "C:\\Users\\a\\Documents\\opencode\\bericht.txt"]]), ["full"], "a result stays, and is searched in full")
  assert.deepEqual(modes([["read", "C:\\Users\\a\\Documents\\vertrag.txt"]]), ["full"], "the user's")
  assert.deepEqual(modes([["read", check]], {}, null), ["full"], "nobody knows the folder: searched in full")
  assert.deepEqual(modes([["read", "C:\\Users\\a\\AppData\\Local\\Temp\\opencode\\ses_1\\check.py"]]), [], "a script stays exempt")

  assert.equal(core.piiInside("/tmp/opencode", "/tmp/opencode/ses/x.txt"), true)
  assert.equal(core.piiInside("/tmp/opencode/", "/tmp/opencode"), true)
  assert.equal(core.piiInside("/tmp/opencode", "/tmp/Opencode/x.txt"), false, "case counts outside Windows")
  assert.equal(core.piiInside("/tmp/opencode", "/tmp/opencode2/x.txt"), false)
  assert.equal(core.piiInside("", "/tmp/x"), false)
  const note = core.piiFoldersNote("/t/opencode/ses_1", "/home/a/Documents/opencode")
  assert.ok(note.includes("/t/opencode/ses_1") && note.includes("/home/a/Documents/opencode") && /never put it into the helper folder/.test(note))
})

test("a result is searched for known values only in the chat that made it", () => {
  const request = (steps) => {
    const messages = []
    steps.forEach(([name, input], index) => {
      messages.push({ role: "assistant", content: [{ type: "tool-call", id: "c" + index, name, input }] })
      messages.push({ role: "tool", content: [{ type: "tool-result", id: "c" + index, name, result: { type: "text", value: "Inhalt " + index } }] })
    })
    return { messages }
  }
  // The server half answers with the name a fresh result goes by; here: two files are fresh.
  const result = (file) => (/lebenslauf\.txt$/.test(file) ? "lebenslauf.txt" : /lebenslauf\.1a2b3c4d\.md$/.test(file) ? "lebenslauf.pdf" : "")
  const modes = (steps, options = {}, files = { result }) => plain(core.piiCollect(request(steps), options, {}, files).items
    .filter((item) => item.source).map((item) => item.mode))
  const out = "C:\\Users\\a\\Documents\\opencode\\"
  const run = ["shell", { command: "python.exe C:\\T\\make.py" }]
  const script = ["write", { path: "C:\\T\\make.py", content: "doc.build(r'C:\\Users\\a\\Documents\\opencode\\Lebenslauf.pdf'); open('lebenslauf.txt', 'w')" }]
  // The script is source code and exempt: only the command and the reads are in the request.
  assert.deepEqual(modes([script, run, ["read", { path: out + "lebenslauf.txt" }]]), ["fast", "vault"], "named in a script the model wrote")
  assert.deepEqual(modes([script, run, ["read", { path: out + ".opencode\\files\\lebenslauf.1a2b3c4d.md" }]]), ["fast", "vault"], "the Markdown version of its PDF")
  assert.deepEqual(modes([["shell", { command: "make > lebenslauf.txt" }], ["read", { path: out + "lebenslauf.txt" }]]), ["fast", "vault"], "named in a command")
  assert.deepEqual(modes([script, run, ["read", { path: out + "lebenslauf.txt" }]], { modelFiles: false, sources: [{ tool: "read", mode: "full" }] }), ["fast", "vault"], "fixed")
  assert.deepEqual(modes([["read", { path: out + "lebenslauf.txt" }]]), ["full"], "fresh, but this chat never named it")
  assert.deepEqual(modes([["read", { path: out + "lebenslauf.txt" }], run, script]), ["full", "fast"], "named only afterwards")
  assert.deepEqual(modes([script, run, ["read", { path: out + "alt.txt" }]]), ["fast", "full"], "a result from another chat")
  assert.deepEqual(modes([script, run, ["read", { path: out + "lebenslauf.txt" }]], {}, null), ["fast", "full"], "nobody to ask")
  assert.deepEqual(modes([["websearch", { query: "lebenslauf.txt" }], ["read", { path: out + "lebenslauf.txt" }]]), ["vault", "full"], "a search makes no file")
})

test("what a command prints is the model's own when it names only files of this chat", () => {
  // The chat this comes from: the model printed the text of the PDF it had just made, with
  // python -c, and the user was asked about a company named in it.
  const request = (steps) => {
    const messages = []
    steps.forEach(([name, input], index) => {
      messages.push({ role: "assistant", content: [{ type: "tool-call", id: "c" + index, name, input }] })
      messages.push({ role: "tool", content: [{ type: "tool-result", id: "c" + index, name, result: { type: "text", value: "Inhalt " + index } }] })
    })
    return { messages }
  }
  const py = '& "C:\\Users\\a\\AppData\\Roaming\\opencode\\python-env\\venv\\Scripts\\python.exe"'
  const pdf = "C:\\Users\\a\\Documents\\p\\ausgaben\\CV-Uebersicht.pdf"
  const work = "C:\\Users\\a\\Documents\\p\\.brainagent\\work\\ses_1\\"
  const files = {
    helper: (file) => core.piiInside(work, file),
    result: (file) => (/CV-Uebersicht\.pdf$/i.test(file) ? "CV-Uebersicht.pdf" : ""),
  }
  const modes = (steps, given = files) => plain(core.piiCollect(request(steps), {}, {}, given).items.filter((item) => item.source).map((item) => item.mode))
  const script = ["write", { path: work + "make.py", content: `OUT = r"${pdf}"` }]
  const print = ["shell", { command: `${py} -c "import sys,io; sys.stdout=io.TextIOWrapper(sys.stdout.buffer,encoding='utf-8'); from pypdf import PdfReader; r=PdfReader(r'${pdf}'); print('pages', len(r.pages)); print(r.pages[0].extract_text()[:600])"` }]
  assert.deepEqual(modes([script, print]), ["vault"], "the PDF this chat made, printed")
  assert.deepEqual(modes([print]), ["fast"], "this chat never named the file before: not made here")
  assert.deepEqual(modes([script, print], { helper: files.helper, result: () => "" }), ["fast"], "a file that was there before the chat")
  assert.deepEqual(modes([script, ["shell", { command: `${py} "${work}make.py"` }]]), ["fast"], "a script may read anything")
  assert.deepEqual(modes([script, ["shell", { command: `${py} -c "print(open('${work}pruef.txt').read())"` }]]), ["vault"], "a helper file")
  assert.deepEqual(modes([script, ["shell", { command: `${py} -c "print(open(r'C:\\Users\\a\\Documents\\vertrag.txt').read()); PdfReader(r'${pdf}')"` }]]), ["fast"], "one file of the user among them")
  assert.deepEqual(modes([script, ["shell", { command: `${py} -c "print(open('kunden.csv').read()); PdfReader(r'${pdf}')"` }]]), ["fast"], "also without a folder")
  assert.deepEqual(modes([script, ["shell", { command: `type kunden.csv; ${py} -c "PdfReader(r'${pdf}')"` }]]), ["fast"], "also unquoted")
  assert.deepEqual(modes([script, ["shell", { command: `${py} -c "print(1)"` }]]), ["fast"], "no file named")
  // Seen in a chat: the model searched its own script with PowerShell, and the user was asked
  // about the companies named in the lines it printed.
  const show = `$p="${work}build_cv.py"; $c=Get-Content $p -Raw -Encoding UTF8; $c=$c.Replace('bulletText="&ndash;"','bulletText="x"'); [IO.File]::WriteAllText($p,$c,(New-Object Text.UTF8Encoding $false)); Select-String -Path $p -Pattern 'ndash|ausge' | ForEach-Object { $_.LineNumber.ToString() + ': ' + $_.Line.Trim() }`
  assert.deepEqual(modes([script, ["shell", { command: show }]]), ["vault"], "its own script, shown")
  assert.deepEqual(modes([["shell", { command: `Get-Content "${work}make.py"` }]]), ["vault"])
  assert.deepEqual(modes([["shell", { command: `Get-Content "${work}make.py"; python "${work}make.py"` }]]), ["fast"], "shown and run")
  assert.deepEqual(modes([["shell", { command: `$p="${work}make.py"; & "C:\\Python\\python.exe" $p` }]]), ["fast"], "run through a variable")
  assert.deepEqual(modes([["shell", { command: `Get-Content "C:\\Users\\a\\projekt\\app.py"` }]]), ["fast"], "a script of the user")
  // Any file the model wrote in this chat with its write tools, script or not, wherever it lies.
  const note = "C:\\Users\\a\\projekt\\notiz.md"
  const tool = "C:\\Users\\a\\projekt\\werkzeug.py"
  assert.deepEqual(modes([["write", { path: note, content: "x" }], ["shell", { command: `Get-Content "${note}"` }]]), ["vault", "vault"], "written here, shown")
  assert.deepEqual(modes([["write", { path: note, content: "x" }], ["shell", { command: `Select-String -Path "${note}" -Pattern 'Bank'` }]]), ["vault", "vault"], "searched")
  assert.deepEqual(modes([["edit", { path: note, oldString: "a", newString: "b" }], ["shell", { command: `type ${note}` }]]), ["vault", "vault"], "changed here")
  assert.deepEqual(modes([["write", { path: tool, content: "x" }], ["shell", { command: `Get-Content "${tool}"` }]]), ["vault"], "a script too (the write itself is exempt as source code)")
  assert.deepEqual(modes([["write", { path: tool, content: "x" }], ["shell", { command: `${py} "${tool}"` }]]), ["fast"], "but not when it is run")
  assert.deepEqual(modes([["shell", { command: `Get-Content "${note}"` }], ["write", { path: note, content: "x" }]]), ["fast", "vault"], "before the model wrote it, it was the user's")
  assert.deepEqual(modes([["write", { path: note, content: "x" }], ["shell", { command: `Get-Content "${note}"; Get-Content "C:\\Users\\a\\projekt\\kunden.csv"` }]]), ["vault", "fast"], "with a file of the user beside it")
  assert.deepEqual(plain(core.piiCollect(request([["write", { path: note, content: "x" }], ["shell", { command: `Get-Content "${note}"` }]]), { modelFiles: false }, {}, files).items
    .filter((item) => item.source).map((item) => item.mode)), ["vault", "fast"], "modelFiles: false brings the search back for files outside the folders")
  assert.deepEqual(modes([script, print], null), ["fast"], "nobody to ask")

  const named = (command) => plain(core.piiCommandFiles(command))
  assert.deepEqual(named(`python -c "r=PdfReader(r'C:\\a\\x.pdf'); print(len(r.pages), sys.stdout, w['bottom']/2.0, 'utf-8', 'www.example.com', 'https://a.at/b.pdf')"`), ["C:\\a\\x.pdf"])
  assert.deepEqual(named("cat notes.txt | grep a > out/b.log").sort(), ["notes.txt", "out/b.log"])
  assert.deepEqual(named("python make.py"), ["make.py"])
})


// ---- /feedback ----------------------------------------------------------------------

test("feedback: the first word may be the rating, the rest is the comment", () => {
  assert.deepEqual(plain(core.feedbackParse("bad die Zahlen sind erfunden")), { rating: "bad", comment: "die Zahlen sind erfunden" })
  assert.deepEqual(plain(core.feedbackParse("gut")), { rating: "good", comment: "" })
  assert.deepEqual(plain(core.feedbackParse("👍 passt")), { rating: "good", comment: "passt" })
  assert.deepEqual(plain(core.feedbackParse("Antwort zu lang")), { rating: "", comment: "Antwort zu lang" })
  assert.deepEqual(plain(core.feedbackParse("")), { rating: "", comment: "" })
})

const EXPORT = {
  info: { id: "ses_1", title: "Lebenslauf Lukas Maier", agent: "build", model: { id: "canto-4", providerID: "llmrouter" } },
  messages: [
    { id: "m1", type: "user", text: "Fasse den Lebenslauf von Lukas Maier zusammen, Mail a@b.at" },
    { id: "m2", type: "assistant", content: [
      { type: "reasoning", text: "L. Maier arbeitet bei Firma \"Muster\" GmbH" },
      { type: "tool", name: "websearch", state: { status: "completed", input: { query: "Lukas Maier" }, content: [{ type: "text", text: "Lukas Maier, CIO" }] } },
      { type: "text", text: "Lukas Maier ist CIO." },
    ] },
    { id: "m3", type: "idle" },
  ],
}

test("feedback: known values become their placeholders everywhere, longest first", () => {
  const { value, replaced } = core.feedbackMask(EXPORT, MAP)
  const text = JSON.stringify(value)
  assert.ok(!text.includes("Lukas Maier") && !text.includes("a@b.at") && !text.includes("Muster"), text)
  assert.equal(value.info.title, "Lebenslauf [[PERSON_1]]")
  assert.equal(value.messages[1].content[0].text, "[[PERSON_1v2]] arbeitet bei [[ORGANIZATION_1]]")
  assert.equal(value.messages[1].content[1].state.input.query, "[[PERSON_1]]")
  assert.equal(replaced, 8)
  assert.equal(EXPORT.info.title, "Lebenslauf Lukas Maier", "the original stays as it was")
  assert.equal(core.feedbackMask(EXPORT, {}).replaced, 0)
})

test("feedback: the payload the router takes, and the mask's summary", () => {
  const payload = core.feedbackPayload({ exported: EXPORT, sessionID: "ses_1", rating: "bad", comment: "x".repeat(5000), masked: true,
    client: { app: "tui", plugin: "dev" } })
  assert.equal(payload.session_id, "ses_1")
  assert.equal(payload.model, "llmrouter/canto-4")
  assert.equal(payload.agent, "build")
  assert.equal(payload.rating, "bad")
  assert.equal(payload.comment.length, 4000)
  assert.equal(payload.masked, true)
  assert.equal(payload.transcript, EXPORT)
  assert.equal(core.feedbackPayload({ exported: EXPORT, rating: "" }).rating, null)
  assert.deepEqual(plain(core.feedbackStats(EXPORT)).user, 1)
  const summary = core.feedbackSummary({ rating: "good", comment: "", masked: false }, EXPORT)
  assert.match(summary, /1 Nachricht\(en\) von dir, 1 Antwort\(en\), 1 Werkzeugaufruf/)
  assert.match(summary, /KLARTEXT/)
  assert.equal(core.feedbackPluginVersion(), "dev")
})

test("feedback: the router client posts to /v1/feedback", async () => {
  const calls = []
  const router = core.createRouterClient(async (method, path, body) => {
    calls.push([method, path, body])
    return { status: 200, body: JSON.stringify({ ok: true, id: 7 }) }
  })
  assert.equal((await router.feedback({ session_id: "s" })).id, 7)
  assert.deepEqual(calls[0].slice(0, 2), ["POST", "/v1/feedback"])
})

test("feedback: own feedbacks open first, then in progress, then done; newest first within", () => {
  const items = [
    { id: 1, status: "done", received_at: "2026-12-01T10:00:00Z", title: "a" },
    { id: 2, status: "new", received_at: "2026-11-30T10:00:00Z", title: "b" },
    { id: 3, status: "in_progress", received_at: "2026-12-01T09:00:00Z", title: "c" },
    { id: 4, status: "new", received_at: "2026-12-01T08:00:00Z", title: "d", rating: "bad", comments: [{ at: "2026-12-01T09:00:00Z", text: "angesehen", author: "admin" }] },
  ]
  assert.deepEqual(plain(core.feedbackMineSorted(items).map((i) => i.id)), [4, 2, 3, 1])
  assert.match(core.feedbackMineLine(items[3]), /👎 d · 1 Antwort/)
  const details = core.feedbackMineDetails(items[3])
  assert.match(details, /Status: Offen/)
  assert.match(details, /admin: angesehen/)
  assert.match(core.feedbackMineDetails(items[0]), /7 Tage/)
})

test("feedback: the router's UTC time without zone is read as UTC", () => {
  const expected = new Date(Date.UTC(2026, 11, 1, 15, 50)).toLocaleString("de-AT", { dateStyle: "short", timeStyle: "short" })
  assert.equal(core.feedbackDate("2026-12-01 15:50:41"), expected)
  assert.equal(core.feedbackDate("2026-12-01T15:50:41Z"), expected)
  assert.equal(core.feedbackDate(""), "")
})

// ---- brain-setup's update service ------------------------------------------------------------

test("a notice of the update service is passed on once, a new version again after an hour", () => {
  let file = "{}"
  let time = Date.parse("2026-12-01T10:00:00Z")
  const said = []
  const tick = core.createUpdateWatcher(() => file, (event) => said.push(event.kind + ":" + event.id), () => time)
  assert.equal(core.UPDATE_EVENT, "rpc." + core.PII_RPC.id + ".update")
  assert.ok(core.PII_RPC.events.update)

  assert.equal(tick(), null)
  file = JSON.stringify({ state: "waiting", notice: { id: "available-9", kind: "available", title: "Neue Version vorhanden", message: "…" } })
  assert.equal(tick().title, "Neue Version vorhanden")
  time += 10 * 60 * 1000
  assert.equal(tick(), null)
  time += 60 * 60 * 1000
  assert.ok(tick())

  // Forced: at once, and once more shortly before it runs.
  const deadline = new Date(time + 5 * 60 * 1000).toISOString()
  file = JSON.stringify({ state: "forced", forced: { deadline }, notice: { id: "forced-c1", kind: "forced", title: "Update wird eingespielt", message: "bitte alle Arbeiten beenden" } })
  assert.equal(tick().kind, "forced")
  time += 2 * 60 * 1000
  assert.equal(tick(), null)
  time += 2 * 60 * 1000
  assert.equal(tick().kind, "forced")
  time += 30 * 1000
  assert.equal(tick(), null)

  // Done: told while fresh; an old one (opencode started much later) is not.
  file = JSON.stringify({ state: "updated", notice: { id: "updated-9", kind: "updated", title: "opencode aktualisiert", message: "", at: new Date(time).toISOString() } })
  assert.equal(tick().kind, "updated")
  const late = core.createUpdateWatcher(() => file, () => {}, () => time + 2 * 60 * 60 * 1000)
  assert.equal(late(), null)

  // No file, a broken file: nothing.
  file = "kaputt"
  assert.equal(tick(), null)
  assert.deepEqual(said, ["available:available-9", "available:available-9", "forced:forced-c1", "forced:forced-c1", "updated:updated-9"])
  assert.equal(core.updateToastVariant("forced", "tui"), "warning")
  assert.equal(core.updateToastVariant("forced", "gui"), "error")
})

test("an open /pii list: undecided on top, rated below, each in a fixed order", () => {
  const f = (entity_type, index, rating) => ({ entity_type, index, rating, text: entity_type + index })
  const first = core.piiKeepOrder(null, [f("PERSON", 1, "confirmed"), f("PERSON", 2, "open"), f("IBAN_CODE", 1, "open")])
  assert.deepEqual(plain(first.map(core.piiFindingKey)), ["IBAN_CODE#1", "PERSON#2", "PERSON#1"], "opened anew: open values first")
  const order = first.map(core.piiFindingKey)
  const next = core.piiKeepOrder(order, [f("PERSON", 1, "confirmed"), f("PERSON", 2, "false_positive"), f("IBAN_CODE", 1, "open"), f("EMAIL_ADDRESS", 1, "open")])
  assert.deepEqual(plain(next.map(core.piiFindingKey)), ["IBAN_CODE#1", "EMAIL_ADDRESS#1", "PERSON#2", "PERSON#1"],
    "open values on top, a rated one moves down; within each part the order holds")
  const parts = core.piiReviewParts([{ index: 1 }, { index: 2 }, { index: 3 }], { 2: "false_positive" })
  assert.deepEqual(plain(parts.open.map((item) => item.index)), [1, 3])
  assert.deepEqual(plain(parts.decided.map((item) => item.index)), [2])
})

test("lists sort by #, content, type or rating; equal entries keep their order", () => {
  const list = [
    { entity_type: "PERSON", index: 2, order: 3, text: "Zoe", rating: "false_positive" },
    { entity_type: "IBAN_CODE", index: 1, order: 1, text: "AT61", rating: "open" },
    { entity_type: "PERSON", index: 1, order: 2, text: "Ärger", rating: "confirmed" },
  ]
  const texts = (sort, ratingOf) => plain(core.piiSortList(list, sort, ratingOf).map((entry) => entry.text))
  assert.deepEqual(texts(null), ["Zoe", "AT61", "Ärger"])
  assert.deepEqual(texts({ key: "order" }), ["AT61", "Ärger", "Zoe"])
  assert.deepEqual(texts({ key: "text" }), ["Ärger", "AT61", "Zoe"], "German order: Ä with A")
  assert.deepEqual(texts({ key: "type", desc: true }), ["Zoe", "Ärger", "AT61"])
  assert.deepEqual(texts({ key: "rating" }), ["AT61", "Ärger", "Zoe"])
  assert.deepEqual(texts({ key: "rating" }, () => "confirmed"), ["Zoe", "AT61", "Ärger"], "all alike: as they were")
  assert.deepEqual(plain(core.piiNextSort({ key: "text", desc: false }, "text")), { key: "text", desc: true })
  assert.deepEqual(plain(core.piiNextSort({ key: "text", desc: true }, "type")), { key: "type", desc: false })
  assert.deepEqual(plain(core.PII_SORT_KEYS.map((pair) => pair[1])), ["#", "Inhalt", "Art", "Bewertung"])
  const cycle = []
  for (let sort = core.piiCycleSort(null); sort; sort = core.piiCycleSort(sort)) cycle.push(core.piiSortLabel(sort))
  assert.deepEqual(cycle, ["sortiert: Reihenfolge", "sortiert: Inhalt", "sortiert: Art", "sortiert: Bewertung"])
})

test("search and type filter: words anywhere in value, spellings, context or type", () => {
  const list = [
    { entity_type: "PERSON", index: 1, text: "Lukas Maier", surfaces: ["Lukas Maier", "L. Maier"], context: "Bericht an Herrn Mag." },
    { entity_type: "IBAN_CODE", index: 1, text: "AT61 1904", surfaces: ["AT61 1904"], context: "Konto" },
    { entity_type: "PERSON", index: 2, text: "Anna Huber", surfaces: ["Anna Huber"], context: "" },
  ]
  const texts = (query, type) => plain(core.piiFilter(list, query, type).map((entry) => entry.text))
  assert.deepEqual(texts(""), ["Lukas Maier", "AT61 1904", "Anna Huber"])
  assert.deepEqual(texts("l. maier"), ["Lukas Maier"], "a spelling")
  assert.deepEqual(texts("herrn maier"), ["Lukas Maier"], "every word, anywhere")
  assert.deepEqual(texts("iban"), ["AT61 1904"], "the type's name")
  assert.deepEqual(texts("", "PERSON"), ["Lukas Maier", "Anna Huber"])
  assert.deepEqual(texts("anna", "IBAN_CODE"), [])
  assert.deepEqual(plain(core.piiTypeCounts(list)), [{ type: "PERSON", title: "Person", count: 2 }, { type: "IBAN_CODE", title: "IBAN", count: 1 }])
})

test("a column of a table is one line in /pii, by its name", () => {
  assert.match(core.piiGroupTitle({ entity_type: "PERSON", count: 1200, column: { label: "Nachname", source: "kunden.csv" } }), /^Spalte „Nachname“ · 1.200 Werte$/)
  assert.equal(core.piiGroupExamples({ count: 1200, examples: ["Huber", "Koch"], column: { label: "Nachname", source: "kunden.csv" } }), "kunden.csv · z. B. Huber, Koch …")
  assert.equal(core.piiGroupTitle({ entity_type: "PERSON", count: 3 }), "3 × Person aus Tabellenspalten", "a service before 1.5.5")
})

// ---- remembered decisions ---------------------------------------------------------

test("remembered decisions: Gültigkeit, Bewertung, date; team and all are not the user's", () => {
  assert.equal(core.piiReach({ level: "user", scope_id: "GLOBAL" }), "Alle meine Chats")
  assert.equal(core.piiReach({ level: "team", name: "Buchhaltung" }), "Team Buchhaltung")
  assert.equal(core.piiReach({ level: "global" }), "Für alle")
  assert.equal(core.piiReach({ level: "session", scope_id: "ses_1" }, "Kreditantrag Huber"), "Kreditantrag Huber")
  assert.equal(core.piiReach({ level: "session", scope_id: "ses_1" }, ""), "Ein Chat")
  // An older service: no level, the user's decisions under GLOBAL.
  assert.equal(core.piiDecisionLevel({ scope_id: "GLOBAL" }), "user")
  assert.equal(core.piiDecisionLevel({ scope_id: "ses_9" }), "session")
  assert.equal(core.piiIsOwn({}), true, "without `own`: the user's")
  assert.equal(core.piiIsOwn({ own: false }), false)
  assert.equal(core.piiRatingWord("false_positive"), "Fehlalarm")
  assert.equal(core.piiRatingWord("confirmed"), "maskieren")
  assert.equal(core.piiDay("2026-03-04 10:00:00"), "04.03.2026")
  assert.equal(core.piiDay(""), "")
  const rows = plain(core.piiSavedEntries(
    [{ scope_id: "GLOBAL", level: "user", entity_type: "PERSON", text: "Lukas Maier", decision: "confirmed", created_at: "2026-01-02 08:00:00" }],
    [{ id: 7, label: "Nachname", entity_type: "PERSON", decision: "false_positive", level: "team", name: "HR", own: false }]))
  assert.deepEqual(rows.map((e) => [e.kind, e.text, e.level, e.own]), [["rule", "Spalte „Nachname“", "team", false], ["value", "Lukas Maier", "user", true]])
  assert.deepEqual(plain(core.PII_SAVED_SORT_KEYS).map((pair) => pair[1]), ["Inhalt", "Art", "Bewertung", "Gültigkeit", "Bewertet am"])
})

test("remembered decisions sort by date and by Gültigkeit (one chat, mine, teams by name, all)", () => {
  const list = core.piiSavedEntries([
    { scope_id: "GLOBAL", level: "global", text: "a", created_at: "2026-01-05 00:00:00" },
    { scope_id: "team:2", level: "team", name: "Zentrale", text: "b", created_at: "2026-01-01 00:00:00" },
    { scope_id: "team:1", level: "team", name: "Buchhaltung", text: "c", created_at: "2026-01-02 00:00:00" },
    { scope_id: "ses_1", level: "session", text: "d", created_at: "2026-01-03 00:00:00" },
    { scope_id: "GLOBAL", level: "user", text: "e", created_at: "2026-01-04 00:00:00" },
  ], [])
  const texts = (sort) => core.piiSavedSort(list, sort).map((e) => e.text).join("")
  assert.equal(texts({ key: "reach" }), "decba")
  assert.equal(texts({ key: "reach", desc: true }), "acbed")
  assert.equal(texts({ key: "created_at", desc: true }), "aedcb")
  assert.equal(texts({ key: "created_at" }), "bcdea")
  assert.equal(texts(null), "abcde", "without a sort: as the service sent them")
  assert.deepEqual(plain(core.piiCycleSavedSort(null)), { key: "text", desc: false })
  assert.deepEqual(plain(core.piiCycleSavedSort({ key: "reach" })), { key: "created_at", desc: true })
  assert.equal(core.piiCycleSavedSort({ key: "created_at", desc: true }), null)
  assert.equal(core.piiSavedSortLabel({ key: "created_at" }), "sortiert: Bewertet am")
})

test("remembered decisions: pages, filter and sort go to the service; reset of everything found", async () => {
  const calls = []
  const page = (offset) => Array.from({ length: offset ? 20 : 100 }, (_, i) => ({ scope_id: "ses_" + (offset + i), level: "session",
    entity_type: "PERSON", text: "P" + (offset + i), decision: "confirmed", created_at: "2026-01-01 00:00:00", own: true }))
  const vault = core.createVaultClient(async (method, path, body) => {
    calls.push([method, path, body])
    if (path.startsWith("/v1/column-rules")) return { status: 200, body: JSON.stringify({ rules: [{ id: 3, label: "IBAN", level: "global", own: false, entity_type: "IBAN_CODE", decision: "confirmed" }] }) }
    if (path.startsWith("/v1/decisions?")) {
      const offset = Number(new URLSearchParams(path.split("?")[1]).get("offset"))
      return { status: 200, body: JSON.stringify({ decisions: page(offset), total: 120, counts: { session: 120, user: 4, team: 2, global: 1 } }) }
    }
    return { status: 200, body: JSON.stringify({ reset: 120, kept: 0 }) }
  })
  const st = core.piiSavedState()
  await core.piiSavedLoad(vault, st)
  assert.equal(calls[0][1], "/v1/decisions?limit=100&offset=0")
  assert.equal(calls[1][1], "/v1/column-rules?all=1")
  let list = core.piiSavedList(st)
  assert.equal(list.entries.length, 101, "the column rule on top, one page")
  assert.equal(list.total, 121)
  assert.equal(list.more, 20)
  assert.equal(list.counts.global, 2, "the rule for all counts too")
  await core.piiSavedMore(vault, st)
  assert.match(calls.at(-1)[1], /offset=100/)
  list = core.piiSavedList(st)
  assert.equal(list.entries.length, 121)
  assert.equal(list.more, 0)
  // Search, Gültigkeit and sort: a new query, from the first page.
  st.search = "Müller (x)"
  core.piiToggleLevel(st, "session")
  core.piiToggleLevel(st, "user")
  st.sort = { key: "reach", desc: true }
  assert.equal(core.piiSavedChanged(st), true)
  await core.piiSavedLoad(vault, st)
  assert.equal(calls.at(-2)[1], "/v1/decisions?limit=100&offset=0&q=M%C3%BCller%20%28x%29&level=session%2Cuser&sort=reach&order=desc")
  assert.deepEqual(plain(core.piiReachChips(st, { user: 4 })).map((c) => [c.level, c.on, c.count]),
    [["user", true, 4], ["team", false, 0], ["global", false, 0], ["session", true, 0]])
  // Only the user's own ones: her chats and her own, not the rule for all.
  assert.equal(core.piiSavedOwnCount(st), 124)
  assert.equal((await core.piiSavedResetAll(vault, st)).reset, 120)
  assert.deepEqual(plain(calls.at(-1)), ["POST", "/v1/decisions/reset-matching", { q: "Müller (x)", level: ["session", "user"] }])
  // Not the user's: not reset one by one either.
  const before = calls.length
  await core.piiSavedRemove(vault, core.piiSavedList(st).entries.filter((e) => !e.own))
  assert.equal(calls.length, before)
  assert.deepEqual(plain(core.piiSavedChats(core.piiSavedList(st).entries.slice(0, 3))), ["ses_0", "ses_1", "ses_2"], "the rule for all is filtered out")
})

test("remembered decisions from an older service (no total): searched, sorted and paged here", async () => {
  const calls = []
  const decisions = Array.from({ length: 150 }, (_, i) => ({ scope_id: i % 2 ? "GLOBAL" : "ses_" + i, entity_type: "PERSON",
    text: "Wert " + i, decision: "confirmed", created_at: `2026-01-01 00:00:${String(i % 60).padStart(2, "0")}` }))
  const vault = core.createVaultClient(async (method, path, body) => {
    calls.push([method, path, body])
    if (path.startsWith("/v1/column-rules")) return { status: 200, body: JSON.stringify({ rules: [] }) }
    if (method === "GET") return { status: 200, body: JSON.stringify({ decisions }) }
    return { status: 200, body: JSON.stringify({ status: "ok" }) }
  })
  const st = core.piiSavedState()
  await core.piiSavedLoad(vault, st)
  assert.equal(st.paged, false)
  let list = core.piiSavedList(st)
  assert.equal(list.entries.length, 100)
  assert.equal(list.more, 50)
  assert.equal(list.counts.user, 75)
  await core.piiSavedMore(vault, st)
  assert.equal(core.piiSavedList(st).entries.length, 150)
  st.search = "wert 1"
  core.piiToggleLevel(st, "user")
  assert.equal(core.piiSavedChanged(st), false, "nothing to ask the service")
  list = core.piiSavedList(st)
  assert.ok(list.entries.every((e) => e.level === "user" && e.text.includes("1")))
  assert.equal(list.total, 39)
  assert.equal(core.piiSavedOwnCount(st), list.total)
  const before = calls.length
  assert.equal((await core.piiSavedResetAll(vault, st)).reset, list.total)
  const resets = calls.slice(before)
  assert.equal(resets.length, list.total, "one by one")
  assert.ok(resets.every((call) => call[1] === "/v1/decisions" && call[2].session_id === "GLOBAL" && call[2].decisions[0].decision === "reset"))
})

test("the parts are set when a list opens: a value rated meanwhile stays where it is", () => {
  const f = (entity_type, index, rating) => ({ entity_type, index, rating, text: entity_type + index })
  const opened = [f("PERSON", 1, "confirmed"), f("PERSON", 2, "open"), f("IBAN_CODE", 1, "open")]
  let parts = core.piiFixParts(null, opened, core.piiFindingKey, (x) => x.rating === "open")
  const inOpen = (x) => parts.get(core.piiFindingKey(x))
  let order = core.piiKeepOrder(null, opened, inOpen).map(core.piiFindingKey)
  assert.deepEqual(plain(order), ["IBAN_CODE#1", "PERSON#2", "PERSON#1"])
  // PERSON#2 rated, PERSON#1 reset, a new open value comes: nothing jumps, the new one joins at the end of its part.
  const later = [f("PERSON", 1, "open"), f("PERSON", 2, "confirmed"), f("IBAN_CODE", 1, "open"), f("EMAIL_ADDRESS", 1, "open")]
  parts = core.piiFixParts(parts, later, core.piiFindingKey, (x) => x.rating === "open")
  order = core.piiKeepOrder(order, later, inOpen).map(core.piiFindingKey)
  assert.deepEqual(plain(order), ["IBAN_CODE#1", "PERSON#2", "EMAIL_ADDRESS#1", "PERSON#1"])
  assert.equal(parts.get("PERSON#2"), true, "rated, still in „Ohne Entscheidung“")
  assert.equal(parts.get("PERSON#1"), false, "reset, still in „Bewertet“")
  // The review: a choice made in the dialog keeps the value in its part.
  const items = [{ index: 1 }, { index: 2 }]
  const fixed = core.piiFixParts(null, items, (item) => String(item.index), () => true)
  const review = core.piiReviewParts(items, { 1: "false_positive" }, fixed)
  assert.deepEqual(plain(review.open.map((item) => item.index)), [1, 2])
  assert.equal(review.decided.length, 0)
})

test("remembered decisions: keys hold the level; hidden values are told apart, never found, sorted first by Inhalt", () => {
  const rows = core.piiSavedEntries([
    { scope_id: "GLOBAL", level: "user", entity_type: "PERSON", text: "Lukas Maier", decision: "confirmed", own: true },
    { scope_id: "GLOBAL", level: "global", entity_type: "PERSON", text: "Lukas Maier", decision: "false_positive", own: false },
    { scope_id: "GLOBAL", level: "global", entity_type: "PERSON", text: null, norm_key: null, hidden: true, decision: "confirmed", own: false, created_at: "2026-01-01 00:00:00" },
    { scope_id: "GLOBAL", level: "global", entity_type: "PERSON", text: null, norm_key: null, hidden: true, decision: "confirmed", own: false, created_at: "2026-01-01 00:00:00" },
  ], [])
  assert.equal(new Set(rows.map((e) => e.key)).size, 4, "no two rows share a key")
  assert.deepEqual(plain(rows.map((e) => [e.text, e.own])), [["Lukas Maier", true], ["Lukas Maier", false], ["••••", false], ["••••", false]])
  assert.deepEqual(plain(core.piiSavedFilter(rows, "•", []).map((e) => e.text)), [])
  assert.equal(core.piiSavedFilter(rows, "", ["global"]).length, 3)
  assert.deepEqual(plain(core.piiSavedSort(rows, { key: "text" }).map((e) => e.text)), ["••••", "••••", "Lukas Maier", "Lukas Maier"])
  assert.deepEqual(plain(core.piiSavedSort(rows, { key: "text", desc: true }).map((e) => e.text)), ["Lukas Maier", "Lukas Maier", "••••", "••••"])
})

test("remembered decisions: an older answer is dropped, the next page not asked twice, the search capped", async () => {
  const waiting = []
  const vault = {
    decisionsPage: (query) => new Promise((resolve) => waiting.push({ query, resolve })),
    columnRules: async () => [],
  }
  const answer = (at, text, total) => waiting[at].resolve({ decisions: [{ scope_id: "GLOBAL", level: "user", entity_type: "PERSON", text, decision: "confirmed" }], total, counts: {} })
  const st = core.piiSavedState()
  const first = core.piiSavedLoad(vault, st)
  st.search = "neu"
  const second = core.piiSavedLoad(vault, st)
  answer(1, "Neu", 1)
  await second
  answer(0, "Alt", 1)
  await first
  assert.deepEqual(plain(st.rows.map((row) => row.text)), ["Neu"], "the answer to the older search is dropped")
  assert.equal(st.loading, false)
  st.total = 300
  const more = core.piiSavedMore(vault, st)
  assert.equal(st.loading, true)
  await core.piiSavedMore(vault, st)
  assert.equal(waiting.length, 3, "one page asked for")
  answer(2, "Zwei", 300)
  await more
  assert.deepEqual(plain(st.rows.map((row) => row.text)), ["Neu", "Zwei"])
  st.search = "  " + "x".repeat(150)
  assert.equal(core.piiSearchInput(st.search).length, core.PII_SEARCH_MAX)
  assert.equal(core.piiSavedQuery(st, 0).q, "x".repeat(98), "trimmed and capped")
})

test("the rated part starts closed", () => {
  assert.deepEqual(plain(core.piiPartsOpen()), { open: true, decided: false })
})

test("the model is told that files hold real values and a placeholder is never found in one", () => {
  // Handtest 06.12.2026: the model looked for its placeholder with grep and Python and tried to repair the file.
  assert.match(core.PII_MODEL_NOTE, /Files and programs hold the real values/)
  assert.match(core.PII_MODEL_NOTE, /never found in a file .*do not repair it/)
})

// ---- names of files and folders (service 1.6.0, `keep`) -----------------------------

const names = vm.runInNewContext(source + "\n({ piiPathNames, piiKeepNames, piiCollect })", {})

test("a path gives its parts as names, with and without their ending, in composed form too", () => {
  assert.deepEqual(plain(names.piiPathNames("/Users/x/Kunden Müller/Brief an Huber.docx")),
    ["Users", "Kunden Müller", "Brief an Huber.docx", "Brief an Huber"])
  assert.deepEqual(plain(names.piiPathNames("C:\\Akten\\ab\\12\\.env")), ["Akten", ".env"])
  const decomposed = "Kunden Mu\u0308ller"
  assert.deepEqual(plain(names.piiPathNames(decomposed)), [decomposed, "Kunden Müller"])
})

test("of many names only those that can stand in the texts are sent, at most so many", () => {
  const list = ["Kunden Müller", "Archiv 2025", "src", "Brief an Huber.docx"]
  assert.deepEqual(plain(names.piiKeepNames(list, ["Zähle im Ordner 'Kunden Müller'", "Brief an Lukas"])), ["Kunden Müller", "Brief an Huber.docx"])
  assert.deepEqual(plain(names.piiKeepNames(list, ["Kunden Müller Brief"], 1)), ["Kunden Müller"])
  assert.deepEqual(plain(names.piiKeepNames(list, [])), [])
})

test("the files the calls of a conversation name come with the batch", () => {
  const batch = names.piiCollect({ messages: [
    { role: "assistant", content: [{ type: "tool-call", id: "c1", name: "read", input: { filePath: "Kunden Müller/a.txt" } },
      { type: "tool-call", id: "c2", name: "bash", input: { command: "ls" } },
      { type: "tool-call", id: "c3", name: "read", input: { filePath: "Kunden Müller/a.txt" } }] },
  ] }, {})
  assert.deepEqual(plain(batch.paths), ["Kunden Müller/a.txt"])
})

// ---- »Ich entscheide« or »Automatisch schützen« ---------------------------------------------

test("the PII mode: the default from brain-setup's settings, the administrator's word fixes it, the notices", () => {
  assert.equal(core.piiDefaultAuto({ piiChat: "auto" }), true)
  assert.equal(core.piiDefaultAuto({ piiChat: "ask" }), false)
  assert.equal(core.piiDefaultAuto(null), false)
  assert.equal(core.piiModeFixed({}), false)
  for (const fixed of [{ review: false }, { autoReview: false }, { protect: false }]) assert.equal(core.piiModeFixed(fixed), true)
  assert.equal(core.piiMaskedNotice(0), "")
  assert.equal(core.piiMaskedNotice(1), "1 neuer Wert geschützt")
  assert.equal(core.piiMaskedNotice(4), "4 neue Werte geschützt")
  assert.equal(core.piiRevisitQuestion(1), "1 Wert wurde in diesem Chat automatisch geschützt. Jetzt prüfen oder so behalten?")
  assert.equal(core.PII_MASKED_EVENT, "rpc.opencode4brain.masked")
})

test("anonymize sends the chat's mode only when there is one to send", async () => {
  const sent = []
  const vault = core.createVaultClient(async (method, path, body) => { sent.push(body); return { status: 200, body: "{}" } })
  await vault.anonymize("ses_1", [], true, true, [], { autoDefault: true })
  await vault.anonymize("ses_1", [], true, true, [], { auto: false })
  await vault.anonymize("ses_1", [], true, true, [])
  assert.deepEqual(sent.map((body) => JSON.stringify({ auto: body.auto, auto_default: body.auto_default })),
    ['{"auto_default":true}', '{"auto":false}', "{}"])
})

test("a mail and an attachment saved from one are outside data: always the full check", () => {
  // brain-mail saves an attachment into its own folder (anhaenge.go); the chat names it, office-files
  // converts it, the model reads it – none of that makes it the chat's own.
  const request = (steps) => {
    const messages = []
    steps.forEach(([name, input], index) => {
      messages.push({ role: "assistant", content: [{ type: "tool-call", id: "c" + index, name, input }] })
      messages.push({ role: "tool", content: [{ type: "tool-result", id: "c" + index, name, result: { type: "text", value: "Inhalt " + index } }] })
    })
    return { messages }
  }
  const mails = "/Users/a/Library/Caches/opencode4brain/mail/"
  const saved = mails + "anhaenge/20261214-0a1b2c3d4e5f/Kreditvertrag.pdf"
  const files = {
    helper: () => false,
    result: (file) => (file.includes("Kreditvertrag") ? "Kreditvertrag.pdf" : ""),
    mailData: (file) => String(file).startsWith(mails),
  }
  const modes = (steps, given = files, options = {}) => plain(core.piiCollect(request(steps), options, {}, given).items.filter((item) => item.source).map((item) => item.mode))
  const named = ["shell", { command: "echo Kreditvertrag.pdf" }]
  assert.deepEqual(modes([named, ["read", { filePath: saved }]]), ["fast", "full"], "named before, still full")
  assert.deepEqual(modes([["read", { filePath: mails + "anhaenge/x/.opencode/files/Kreditvertrag.1a2b3c4d.md" }]]), ["full"], "its Markdown version")
  assert.deepEqual(modes([["shell", { command: `python3 office.py text "${saved}"` }]]), ["full"], "read by a command")
  assert.deepEqual(modes([["read", { filePath: mails + "anhaenge/x/skript.py" }]]), ["full"], "never exempt as source code")
  assert.deepEqual(modes([["read", { filePath: mails + "lesen-1.json" }]], files, { sources: [{ tool: "read", mode: "vault" }] }), ["full"], "nor by a rule")
  assert.deepEqual(modes([named, ["read", { filePath: saved }]], { ...files, mailData: () => false }), ["fast", "vault"], "without it, it would count as the chat's own result")
  // read through code mode: the code of `execute` counts as the command
  assert.deepEqual(modes([["execute", { code: `return await tools.shell({command: 'python3 office.py text "${saved}"'})` }]]), ["full"], "read through execute")
  assert.deepEqual(modes([["execute", { code: "return await tools.websearch({query: 'Leitzins'})" }]]), ["vault"], "a web search through execute")
})

test("an execute result is judged by the tools its code calls (web search only: known values only)", () => {
  const run = (code) => {
    const collected = core.piiCollect({ messages: [
      { role: "assistant", content: [{ type: "tool-call", id: "x", name: "execute", input: { code } }] },
      { role: "tool", content: [{ type: "tool-result", id: "x", name: "execute", result: { type: "text", value: "<img src=wappen@2x.png> Ergebnis" } }] },
    ] }, {})
    return plain(collected.items.filter((item) => item.text.includes("Ergebnis")).map((item) => item.mode))
  }
  assert.deepEqual(run("const r = await tools.websearch({query: 'Zinsen'}); return r"), ["vault"])
  assert.deepEqual(run("await tools.webfetch({url}); await tools['websearch']({query})"), ["vault"])
  assert.deepEqual(run("await tools.websearch({q}); await tools.shell({command: 'ls'})"), ["fast"], "strictest wins")
  assert.deepEqual(run("await tools.read({path: '/p/kunden.txt'})"), ["full"])
  assert.deepEqual(run("return 1 + 1"), ["fast"], "no tool: the default")
})

test("a question answered only with the model's own choices is not searched for names (»Blau« no person)", () => {
  const questions = [{ question: "Welche Farben magst du?", header: "Farben", multiple: true, options: [{ label: "Rot" }, { label: "Blau" }] },
    { question: "Stadt?", header: "Stadt", options: [{ label: "Wien" }] }]
  const ask = (answer) => plain(core.piiCollect({ messages: [
    { role: "assistant", content: [{ type: "tool-call", id: "q", name: "question", input: { questions } }] },
    { role: "tool", content: [{ type: "tool-result", id: "q", name: "question", result: { type: "text", value:
      `User has answered your questions: "Welche Farben magst du?"="Rot, Blau", "Stadt?"="${answer}". You can now continue with the user's answers in mind.` } }] },
  ] }, {}).items.filter((item) => item.source.startsWith("Werkzeug")).map((item) => item.mode))
  assert.deepEqual(ask("Wien"), ["vault"])
  assert.deepEqual(ask("Unanswered"), ["vault"])
  // an answer the user typed is the user's own text: searched in full – on its own, without the
  // frame and the questions (»Wie« of »Wie heißt …« was taken for a person, the name missed)
  const req = { messages: [
    { role: "assistant", content: [{ type: "tool-call", id: "q", name: "question", input: { questions } }] },
    { role: "tool", content: [{ type: "tool-result", id: "q", name: "question", result: { type: "text", value:
      `User has answered your questions: "Welche Farben magst du?"="Rot, Ottokar Brennwiesel", "Stadt?"="Wien". You can now continue with the user's answers in mind.` } }] },
  ] }
  const collected = core.piiCollect(req, {})
  const own = collected.items.filter((item) => item.source.startsWith("Werkzeug"))
  assert.deepEqual(plain(own.map((item) => [item.text, item.mode])), [["Ottokar Brennwiesel", "full"]])
  collected.apply(collected.items.map((item) => (item.text === "Ottokar Brennwiesel" ? "[PERSON_1]" : item.text)))
  const out = req.messages[1].content[0].result.value
  assert.ok(out.includes('"Rot, [PERSON_1]"') && !out.includes("Ottokar"), out)
})

test("a placeholder the model wrote percent-encoded in a link goes back encoded, wherever the stream cuts it (win-test, Beta 306)", () => {
  const map = { "[[DATE_OF_BIRTH_2]]": "2026-12-25", "[[PERSON_1v2]]": "Jörg Nagl" }
  const text = "Datei: [angebot.msg](file:///C:/Chats/%5B%5BDATE_OF_BIRTH_2%5D%5D%2015.48.22/%5b%5bPERSON_1v2%5d%5d.msg), 100 % sicher, %5B%5BPERSON_9%5D%5D"
  const want = "Datei: [angebot.msg](file:///C:/Chats/2026-12-25%2015.48.22/J%C3%B6rg%20Nagl.msg), 100 % sicher, %5B%5BPERSON_9%5D%5D"
  assert.equal(core.piiRestoreText(text, map, false), want)
  for (let size = 1; size <= 9; size++) {
    const restorer = core.createPiiRestorer(map, false)
    let out = ""
    for (let i = 0; i < text.length; i += size) out += restorer.push(text.slice(i, i + size))
    assert.equal(out + restorer.flush(), want, "pieces of " + size)
  }
  assert.ok(core.piiRestoreBody(JSON.stringify({ choices: [{ message: { content: "x/%5B%5BDATE_OF_BIRTH_2%5D%5D" } }] }), map).includes("x/2026-12-25"))
})
