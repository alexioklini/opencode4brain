// End to end: the real vault service (Presidio), opencode itself and a scripted model.
//   node test/e2e.mjs
// Needs pii-vault/.venv (see pii-vault/README.md) and the opencode CLI. Nothing outside a
// temporary folder is touched: opencode runs with its own config and data directories.
import assert from "node:assert/strict"
import { execFileSync, spawn } from "node:child_process"
import fs from "node:fs"
import http from "node:http"
import os from "node:os"
import path from "node:path"
import { fileURLToPath } from "node:url"

const root = path.dirname(path.dirname(fileURLToPath(import.meta.url)))
const python = path.join(root, "pii-vault", ".venv", "bin", "python")
if (!fs.existsSync(python)) {
  console.log("skipped: pii-vault/.venv is missing")
  process.exit(0)
}
execFileSync("node", ["build.mjs"], { cwd: root, stdio: "ignore" })

const tmp = fs.mkdtempSync(path.join(os.tmpdir(), "opencode4brain-e2e-"))
const work = path.join(tmp, "work")
fs.mkdirSync(work)
fs.writeFileSync(path.join(work, "kunde.txt"), "Kundin: Frau Dr. Sabine Gruber, sabine.gruber@example.org, IBAN AT61 1904 3002 3457 3201\n")
// A table: surnames without a sentence around them, which only the column header gives away.
const CUSTOMERS = [
  ["2001", "Brandstetter", "Elfriede", "elfriede.brandstetter@example.at", "+43 676 5550101", "1250,00"],
  ["2002", "Hinterleitner", "Gottfried", "g.hinterleitner@example.org", "0676 5550102", "89,90"],
  ["2003", "Oberhuber", "Rosalinde", "rosalinde@example.at", "01 5550103", "15,00"],
]
fs.writeFileSync(path.join(work, "kunden.csv"), ["Kundennr;Nachname;Vorname;E-Mail;Telefon;Umsatz", ...CUSTOMERS.map((row) => row.join(";"))].join("\n") + "\n")
const VAULT_PORT = 18765
const MODEL_PORT = 18431
const ROUTER_PORT = 18432

// ---- the router's user management: who a user's key belongs to -----------------------
const PEOPLE = {
  "lru-anna": { user: { id: 1, name: "anna", display_name: "Anna Berger" }, teams: [{ id: 1, name: "Buchhaltung" }] },
  "lru-bert": { user: { id: 2, name: "bert", display_name: "Bert Huber" }, teams: [{ id: 2, name: "Vertrieb" }] },
  "lru-carl": { user: { id: 3, name: "carl", display_name: "Carl Wolf" }, teams: [{ id: 1, name: "Buchhaltung" }] },
}
const router = http.createServer((req, res) => {
  const person = PEOPLE[String(req.headers.authorization || "").replace(/^Bearer /, "")]
  res.writeHead(person && req.url === "/v1/identity" ? 200 : 401, { "content-type": "application/json" })
  res.end(JSON.stringify(person || { error: "unknown" }))
})
const children = []
const requests = []

// ---- the scripted model: answers with the placeholders it was given ----------------
const TOKEN = /\[\[[A-Z_]+_\d+(?:v\d+)?\]\]/g
const model = http.createServer((req, res) => {
  let body = ""
  req.on("data", (chunk) => (body += chunk))
  req.on("end", () => {
    const json = JSON.parse(body || "{}")
    requests.push(json)
    res.writeHead(200, { "content-type": "text/event-stream" })
    const send = (delta, finish) => res.write("data: " + JSON.stringify({ id: "c", object: "chat.completion.chunk", model: json.model,
      choices: [{ index: 0, delta, finish_reason: finish || null }] }) + "\n\n")
    const text = JSON.stringify((json.messages || []).filter((message) => message.role !== "system"))
    const tokens = [...new Set(text.match(TOKEN) || [])]
    const person = tokens.find((token) => token.startsWith("[[PERSON")) || "NIEMAND"
    const pieces = (value) => value.match(/[\s\S]{1,5}/g)   // cuts placeholders apart, like a real stream
    const tools = (json.messages || []).filter((message) => message.role === "tool").length
    // Which file the turn is about is said in the prompt.
    const table = JSON.stringify((json.messages || []).filter((message) => message.role === "user")).includes("kunden.csv")
    const file = table ? "kunden.csv" : "kunde.txt"
    const target = table ? "tabelle.txt" : "out.txt"
    if (!(json.tools && json.tools.length)) {
      for (const piece of pieces("Notiz für " + person)) send({ content: piece })
      send({}, "stop")
    } else if (tools === 0) {
      send({ role: "assistant", content: "Ich lese die Datei." })
      send({ tool_calls: [{ index: 0, id: "call_1", type: "function", function: { name: "read", arguments: "" } }] })
      for (const piece of pieces(JSON.stringify({ path: path.join(work, file) }))) send({ tool_calls: [{ index: 0, function: { arguments: piece } }] })
      send({}, "tool_calls")
    } else if (tools === 1) {
      send({ tool_calls: [{ index: 0, id: "call_2", type: "function", function: { name: "bash", arguments: "" } }] })
      const command = `printf '%s\\n' "${tokens.join("|")}" > ${path.join(work, target)}`
      for (const piece of pieces(JSON.stringify({ command, description: "schreiben" }))) send({ tool_calls: [{ index: 0, function: { arguments: piece } }] })
      send({}, "tool_calls")
    } else {
      for (const piece of pieces(`Erledigt für ${person}. Alle Werte: ${tokens.join(", ")}`)) send({ content: piece })
      send({}, "stop")
    }
    res.end("data: [DONE]\n\n")
  })
})

async function waitFor(url, headers) {
  for (let attempt = 0; attempt < 240; attempt++) {
    try {
      const response = await fetch(url, { headers })
      if (response.ok) return response
    } catch {}
    await new Promise((resolve) => setTimeout(resolve, 250))
  }
  throw new Error("not reachable: " + url)
}

function opencode(args, env, modelName = "mock/m1") {
  return new Promise((resolve) => {
    const child = spawn("opencode", ["run", "--standalone", "--auto", "--archived", "-m", modelName, ...args], { cwd: work, env })
    children.push(child)
    let output = ""
    child.stdout.on("data", (chunk) => (output += chunk))
    child.stderr.on("data", (chunk) => (output += chunk))
    const timer = setTimeout(() => child.kill(), 180000)
    child.on("close", (code) => { clearTimeout(timer); resolve({ code, output }) })
  })
}

try {
  await new Promise((resolve) => model.listen(MODEL_PORT, "127.0.0.1", resolve))
  await new Promise((resolve) => router.listen(ROUTER_PORT, "127.0.0.1", resolve))
  const home = path.join(tmp, "vault")
  const service = spawn(python, ["-m", "pii_vault", "--port", String(VAULT_PORT)], {
    cwd: path.join(root, "pii-vault"), env: { ...process.env, PII_VAULT_HOME: home, PII_VAULT_GRACE: "3", PII_VAULT_ROUTER_URL: `http://127.0.0.1:${ROUTER_PORT}` }, stdio: "ignore" })
  children.push(service)
  await waitFor(`http://127.0.0.1:${VAULT_PORT}/health`)
  const key = fs.readFileSync(path.join(home, "token"), "utf8").trim()
  const vaultURL = `http://127.0.0.1:${VAULT_PORT}`
  const auth = { Authorization: "Bearer " + key }

  const config = path.join(tmp, "config", "opencode")
  fs.mkdirSync(config, { recursive: true })
  const provider = { mock: { npm: "@ai-sdk/openai-compatible", name: "Mock", options: { baseURL: `http://127.0.0.1:${MODEL_PORT}/v1`, apiKey: "x" },
    models: { m1: { id: "m1", name: "M1", limit: { context: 100000, output: 4000 } },
      lokal: { id: "lokal-upstream", name: "Lokal", limit: { context: 100000, output: 4000 } } } } }
  const write = (options) => fs.writeFileSync(path.join(config, "opencode.json"), JSON.stringify({
    model: "mock/m1", small_model: "mock/m1", provider, plugins: [{ package: path.join(root, "dist"), options }] }))
  const env = { ...process.env, XDG_CONFIG_HOME: path.join(tmp, "config"), XDG_DATA_HOME: path.join(tmp, "data"),
    XDG_STATE_HOME: path.join(tmp, "state"), XDG_CACHE_HOME: path.join(tmp, "cache") }
  delete env.OPENCODE_CONFIG

  // 1. A whole turn: prompt, file read, shell command, answer.
  write({ vaultURL, vaultKey: key, localModels: ["mock/lokal"] })
  const prompt = "Lies kunde.txt und schreibe die Daten von Herrn Mag. Lukas Maier (Tel. +43 664 1234567) in eine Datei."
  const run = await opencode([prompt], env)
  const sent = JSON.stringify(requests)
  for (const clear of ["Maier", "664 1234567", "Sabine", "Gruber", "sabine.gruber@example.org", "AT61 1904"]) {
    assert.ok(!sent.includes(clear), `"${clear}" reached the model\n${run.output}`)
  }
  assert.ok(sent.includes("Herrn Mag. [[PERSON_1]]"), "the prompt was not masked\n" + run.output)
  const toolTexts = requests.flatMap((request) => request.messages.filter((message) => message.role === "tool").map((message) => JSON.stringify(message.content)))
  assert.ok(sent.includes("[[EMAIL_ADDRESS_1]]") && sent.includes("[[IBAN_CODE_1]]"), "the file content was not masked\n" + toolTexts.join("\n") + "\n" + run.output)
  assert.ok(sent.includes("copy it exactly"), "the model was not told about placeholders")
  const out = fs.readFileSync(path.join(work, "out.txt"), "utf8")
  for (const real of ["Lukas Maier", "+43 664 1234567", "Sabine Gruber", "sabine.gruber@example.org", "AT61 1904 3002 3457 3201"]) {
    assert.ok(out.includes(real), `the tool did not get "${real}": ${out}`)
  }
  assert.ok(!out.includes("[["), "a placeholder reached the tool: " + out)
  assert.ok(run.output.includes("Erledigt für Lukas Maier"), "the answer was not turned back\n" + run.output)
  assert.ok(!/Erledigt.*\[\[/.test(run.output), "a placeholder is left in the answer\n" + run.output)
  console.log("ok 1 - a turn with file read and shell command: nothing clear reaches the model, tools and user get real values")

  // 2. The service knows the chat; the plugin stored nothing.
  const stats = await (await fetch(vaultURL + "/v1/stats", { headers: auth })).json()
  assert.ok(stats.entities >= 5 && stats.sessions === 1, JSON.stringify(stats))
  console.log("ok 2 - findings live in the service: " + JSON.stringify(stats.entities_by_type))

  // 3. A decision made once holds in the next chat: a false positive is not masked any more.
  await fetch(vaultURL + "/v1/decisions", { method: "POST", headers: { ...auth, "Content-Type": "application/json" },
    body: JSON.stringify({ decisions: [{ entity_type: "PERSON", text: "Lukas Maier", decision: "false_positive" }] }) })
  requests.length = 0
  await opencode(["Grüße an Lukas Maier und an Anna Berger."], env)
  const next = JSON.stringify(requests)
  assert.ok(next.includes("Lukas Maier") && !next.includes("Anna Berger") && next.includes("[[PERSON_1]]"), next.slice(0, 600))
  console.log("ok 3 - a false positive is remembered across chats")

  // 4. A review: the request is held while somebody decides, and continues with the decisions.
  requests.length = 0
  const started = Date.now()
  let reviewed = null
  const reviewer = setInterval(async () => {
    try {
      const all = (await (await fetch(vaultURL + "/v1/review/pending", { headers: auth })).json()).reviews
      if (!all.length || reviewed === "done") return
      const review = all[0]
      // What a review screen does on the event from the server half: it takes the review, once.
      if (!reviewed) {
        await fetch(vaultURL + "/v1/review/" + review.id + "/attend", { method: "POST", headers: auth })
        reviewed = Date.now()
      }
      if (Date.now() - reviewed < 12000) return
      reviewed = "done"
      const wrong = review.items.filter((item) => item.text === "Georg Steiner").map((item) => ({ index: item.index, decision: "false_positive" }))
      await fetch(vaultURL + "/v1/review/" + review.id + "/resolve", { method: "POST", headers: { ...auth, "Content-Type": "application/json" },
        body: JSON.stringify({ decisions: wrong, default: "confirmed" }) })
    } catch {}
  }, 300)
  const held = await opencode(["Termin mit Petra Novak und Georg Steiner vereinbaren."], env)
  clearInterval(reviewer)
  const after = JSON.stringify(requests.filter((request) => request.tools && request.tools.length))
  assert.equal(reviewed, "done", "no review was opened\n" + held.output)
  assert.ok(Date.now() - started >= 12000, "the request did not wait for the review")
  assert.ok(after.includes("Georg Steiner") && !after.includes("Petra Novak"), "the decisions were not applied: " + after.slice(-400))
  console.log("ok 4 - a request is held for the review and continues with the decisions")

  // 5. Strictly confidential: a cloud model is refused, a local model gets everything unchecked.
  fs.writeFileSync(path.join(work, "plan.txt"), "STRENG VERTRAULICH\nÜbernahmeplan Nordstern, Ansprechpartner Georg Steiner\n")
  requests.length = 0
  const refused = await opencode(["-f", path.join(work, "plan.txt"), "Fasse den Plan zusammen."], env)
  assert.equal(requests.filter((request) => JSON.stringify(request).includes("Nordstern")).length, 0, "the plan reached a cloud model")
  assert.ok(/Streng vertraulich: „STRENG VERTRAULICH“ \(Eingabe\)/.test(refused.output) && /lokales Modell \(mock\/lokal\)/.test(refused.output),
    "the refusal is not explained\n" + refused.output)
  requests.length = 0
  const local = await opencode(["-f", path.join(work, "plan.txt"), "Fasse den Plan zusammen."], env, "mock/lokal")
  const sentLocal = JSON.stringify(requests.filter((request) => request.model === "lokal-upstream"))
  assert.ok(sentLocal.includes("Nordstern") && sentLocal.includes("Georg Steiner") && !sentLocal.includes("[["),
    "the local model did not get the plain text\n" + local.output)
  console.log("ok 5 - strictly confidential: refused for the cloud model with a plain message, plain text for the local model")

  // 6. A tool result that is a table of customers: the personal columns reach the model masked,
  // the other columns as they are; the tool and the user get the real values.
  requests.length = 0
  const listed = await opencode(["Lies kunden.csv und schreibe die Werte in eine Datei."], env)
  const table = JSON.stringify(requests)
  const fromTool = requests.flatMap((request) => request.messages.filter((message) => message.role === "tool").map((message) => JSON.stringify(message.content))).join("\n")
  for (const row of CUSTOMERS) {
    for (const clear of row.slice(1, 5)) assert.ok(!table.includes(clear), `"${clear}" reached the model\n${fromTool}\n${listed.output}`)
    const masked = new RegExp(row[0] + ";\\[\\[PERSON_\\d+v\\d+\\]\\];\\[\\[PERSON_\\d+v\\d+\\]\\];\\[\\[EMAIL_ADDRESS_\\d+\\]\\];\\[\\[PHONE_NUMBER_\\d+\\]\\];" + row[5])
    assert.ok(masked.test(fromTool), `row ${row[0]} was not masked cell by cell\n${fromTool}\n${listed.output}`)
  }
  assert.ok(fromTool.includes("Kundennr;Nachname;Vorname;E-Mail;Telefon;Umsatz"), "the header row changed\n" + fromTool)
  const written = fs.readFileSync(path.join(work, "tabelle.txt"), "utf8")
  for (const row of CUSTOMERS) for (const real of row.slice(1, 5)) assert.ok(written.includes(real), `the tool did not get "${real}": ${written}`)
  assert.ok(!written.includes("[["), "a placeholder reached the tool: " + written)
  assert.ok(/Erledigt für (Elfriede|Brandstetter)/.test(listed.output) && !/Erledigt.*\[\[/.test(listed.output), "the answer was not turned back\n" + listed.output)
  // The service's diary says how the columns were typed, without the values or the headers.
  const diary = (await (await fetch(vaultURL + "/v1/events?kind=anonymize&limit=50", { headers: auth })).json()).events
  const typed = diary.flatMap((event) => event.data.tables || []).flatMap((entry) => entry.typed.map((column) => column.type + " by " + column.by))
  for (const column of ["PERSON by header", "EMAIL_ADDRESS by values", "PHONE_NUMBER by values"]) assert.ok(typed.includes(column), column + " is missing: " + typed.join(", "))
  assert.ok(!JSON.stringify(diary).includes("Brandstetter") && !JSON.stringify(diary).includes("Nachname"), "the diary holds values or headers")
  console.log("ok 6 - a table from a tool: personal columns are masked cell by cell, the rest stays; tool and user get real values")

  // 7. Two users in two teams, each with the own key in the configuration. What one decides
  // holds for that one; two who share no team make it hold for all, also for a third.
  const as = (name) => ({ Authorization: "Bearer lru-" + name, "Content-Type": "application/json" })
  const greet = "Notiz an Konrad Wiesinger schreiben."
  const turn = async (name) => {
    write({ vaultURL, userKey: "lru-" + name, localModels: ["mock/lokal"] })
    requests.length = 0
    const result = await opencode([greet], env)
    return { clear: JSON.stringify(requests).includes("Konrad Wiesinger"), output: result.output }
  }
  const falseAlarm = (name) => fetch(vaultURL + "/v1/decisions", { method: "POST", headers: as(name),
    body: JSON.stringify({ decisions: [{ entity_type: "PERSON", text: "Konrad Wiesinger", decision: "false_positive" }] }) })
  const first = await turn("anna")
  assert.ok(!first.clear, "the name reached the model\n" + first.output)
  const me = await (await fetch(vaultURL + "/v1/me", { headers: as("anna") })).json()
  assert.deepEqual(me.user.teams, [{ id: 1, name: "Buchhaltung" }])
  const annas = (await (await fetch(vaultURL + "/v1/sessions", { headers: as("anna") })).json()).sessions
  assert.equal(annas.length, 1, "Anna sees her chat and no other: " + JSON.stringify(annas))
  const foreign = await fetch(vaultURL + "/v1/sessions/" + annas[0].session_id + "/tokens", { headers: as("bert") })
  assert.equal(foreign.status, 403, "Bert reached Anna's chat")
  assert.equal((await falseAlarm("anna")).status, 200)
  assert.ok((await turn("anna")).clear, "Anna's false positive does not hold in her next chat")
  assert.ok(!(await turn("bert")).clear, "Anna's false positive holds for Bert")
  assert.ok(!(await turn("carl")).clear, "one vote made a rule for the team")
  assert.equal((await falseAlarm("bert")).status, 200)
  const derived = (await (await fetch(vaultURL + "/v1/events?kind=rule_derived", { headers: auth })).json()).events
  assert.deepEqual(derived.map((event) => [event.data.level, event.data.voters]), [["global", [1, 2]]])
  assert.ok(!JSON.stringify(derived).includes("Wiesinger"), "the diary holds the value")
  const third = await turn("carl")
  assert.ok(third.clear, "the rule for all does not reach a third user\n" + third.output)
  const carls = (await (await fetch(vaultURL + "/v1/sessions", { headers: as("carl") })).json()).sessions
  // His first chat held the value masked; it now says why it is free. The new chat never took it in.
  assert.equal(carls.length, 2, JSON.stringify(carls))
  const why = (await (await fetch(vaultURL + "/v1/sessions/" + carls.at(-1).session_id + "/findings", { headers: as("carl") })).json()).findings
  assert.deepEqual(why.filter((finding) => finding.text === "Konrad Wiesinger").map((finding) => [finding.rating, finding.reason, finding.origin]),
    [["false_positive", "all", "rule"]])
  console.log("ok 7 - two users in two teams: a decision holds for its user, two apart make a rule for all")

  // 8. Without the service nothing is sent.
  service.kill()
  await new Promise((resolve) => setTimeout(resolve, 500))
  requests.length = 0
  const closed = await opencode(["Hallo Lukas Maier"], env)
  assert.equal(requests.filter((request) => JSON.stringify(request).includes("Hallo")).length, 0, "a request left without protection")
  assert.ok(/PII-Schutz/.test(closed.output), "the failure is not explained\n" + closed.output)
  console.log("ok 8 - service down: the request is not sent")
} finally {
  for (const child of children) child.kill()
  model.close()
  router.close()
  fs.rmSync(tmp, { recursive: true, force: true })
}
