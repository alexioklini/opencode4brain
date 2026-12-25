// Tiefenrecherche and Expertengremium (src/tiefe.js, skills/tiefenrecherche, skills/gremium):
// helpers and commands, the budget guard, the chat's model for the cost card, and the views.
import assert from "node:assert/strict"
import { execFileSync, spawnSync } from "node:child_process"
import fs from "node:fs"
import os from "node:os"
import path from "node:path"
import test from "node:test"
import vm from "node:vm"

const root = new URL("..", import.meta.url).pathname
const read = (name) => fs.readFileSync(path.join(root, "src", name), "utf8")
const lib = vm.runInNewContext(read("tiefe.js") + "\n({ tiefInstall, createTiefe, tiefBudget, tiefOurs, TIEF_MARK })", { Promise, Map, Set, Date, Number, Math, String, JSON })
const models = { "rhapsody-4.1": { name: "Rhapsody" }, "epos-5.3": { name: "Epos" }, "saga-3.5": { name: "Saga" } }

test("helpers and commands are written with the mark, a user's own file stays, off removes ours", () => {
  const config = fs.mkdtempSync(path.join(os.tmpdir(), "tiefe-"))
  assert.equal(lib.tiefInstall({ fs, path, config, on: true, models }), true)
  const agents = fs.readdirSync(path.join(config, "agents")).sort()
  assert.deepEqual(agents, ["gremium-epos-5.3.md", "gremium-rhapsody-4.1.md", "gremium-saga-3.5.md", "rechercheur.md"])
  const saga = fs.readFileSync(path.join(config, "agents", "gremium-saga-3.5.md"), "utf8")
  assert.match(saga, /^model: llmrouter\/saga-3\.5$/m)
  assert.ok(saga.indexOf('action: "*"') < saga.indexOf("action: read"), "deny first, the last match wins")
  const rech = fs.readFileSync(path.join(config, "agents", "rechercheur.md"), "utf8")
  assert.doesNotMatch(rech, /^model:/m, "the chat's model")
  assert.match(rech, /action: task, resource: "\*", effect: deny/)
  assert.match(fs.readFileSync(path.join(config, "commands", "gremium.md"), "utf8"), /Skill »gremium«/)
  assert.equal(lib.tiefInstall({ fs, path, config, on: true, models }), false)
  // an expert no longer in the list goes; one the configuration does not know is not written
  lib.tiefInstall({ fs, path, config, on: true, models, experts: ["epos-5.3", "saga-3.5", "gibtsnicht"] })
  assert.equal(fs.existsSync(path.join(config, "agents", "gremium-rhapsody-4.1.md")), false)
  assert.equal(fs.existsSync(path.join(config, "agents", "gremium-gibtsnicht.md")), false)
  // the old MoA files of the release zip go, also when they hold a user's command name
  fs.writeFileSync(path.join(config, "agents", "moa.md"), "---\nmode: subagent\nmodel: llmrouter/epos-5.3-moa\n---\n")
  fs.writeFileSync(path.join(config, "commands", "gremium.md"), "---\nagent: moa\nsubtask: true\n---\n$ARGUMENTS\n")
  fs.writeFileSync(path.join(config, "commands", "recherche.md"), "---\nagent: deep-research\n---\n$ARGUMENTS\n")
  lib.tiefInstall({ fs, path, config, on: true, models })
  assert.equal(fs.existsSync(path.join(config, "agents", "moa.md")), false)
  assert.equal(fs.existsSync(path.join(config, "commands", "recherche.md")), false)
  assert.match(fs.readFileSync(path.join(config, "commands", "gremium.md"), "utf8"), /Skill »gremium«/)
  fs.writeFileSync(path.join(config, "commands", "tiefenrecherche.md"), "mein eigener Befehl")
  lib.tiefInstall({ fs, path, config, on: false, models })
  assert.deepEqual(fs.readdirSync(path.join(config, "agents")), [])
  assert.equal(fs.readFileSync(path.join(config, "commands", "tiefenrecherche.md"), "utf8"), "mein eigener Befehl")
})

test("the skill on request is let through for our command only", async () => {
  let msgs = [{ role: "user", content: "Hallo" }, { role: "assistant", content: "…" },
    { role: "user", content: [{ type: "text", text: "<!-- opencode4brain: tiefe -->\nLade den Skill »tiefenrecherche« und folge ihm für diese Frage: Zinsen" }] }]
  const t = lib.createTiefe({ session: async () => ({}), messages: async () => msgs })
  const ask = (name) => ({ sessionID: "c", action: "skill", resources: [name], effect: "deny" })
  const a = ask("tiefenrecherche"); await t.permit(a); assert.equal(a.effect, "allow")
  const b = ask("gremium"); await t.permit(b); assert.equal(b.effect, "deny", "another skill than the command's")
  const o = ask("office-files"); await t.permit(o); assert.equal(o.effect, "deny")
  msgs = msgs.concat([{ role: "user", content: "Lade den Skill »tiefenrecherche«" }])
  const d = ask("tiefenrecherche"); await t.permit(d); assert.equal(d.effect, "deny", "typed by the user without the command: stays as the chat says")
})

test("budget line", () => {
  assert.equal(lib.tiefBudget("Budget: 0,70 €\nFrage …"), 0.7)
  assert.equal(lib.tiefBudget("Budget: 2 EUR"), 2)
  assert.equal(lib.tiefBudget("kein Budget"), null)
  assert.ok(lib.tiefOurs("rechercheur") && lib.tiefOurs("gremium-saga-3.5") && !lib.tiefOurs("pruefer"))
})

test("a helper reads »fast erreicht« from 80 %, its tools are refused at the budget; the chat's model goes to the cost card", async () => {
  const sessions = {
    chat: { id: "chat", agent: "Chat", cost: 5 },
    kind: { id: "kind", agent: "rechercheur", parentID: "chat", cost: 0, time: { created: 1000, updated: 181000, idle: 181000 } },
  }
  const t = lib.createTiefe({
    session: async (id) => sessions[id],
    messages: async () => [{ role: "user", content: [{ type: "text", text: "Budget: 1,00 €\nRecherchiere …" }] }],
  })
  // the chat itself has no budget: nothing is refused even with a high cost
  await t.before({ sessionID: "chat", tool: "read", input: {} })
  await t.before({ sessionID: "kind", tool: "websearch", input: {} })
  sessions.kind.cost = 0.9 * 1.17
  const out = { sessionID: "kind", tool: "webfetch", status: "completed", result: "Seite" }
  await t.after(out)
  assert.match(out.result, /Budget fast erreicht: 0,90 € von 1,00 €/)
  sessions.kind.cost = 1.2 * 1.17
  await assert.rejects(t.before({ sessionID: "kind", tool: "websearch", input: {} }), /Budget erreicht \(1,20 € von 1,00 €\)/)
  // the chat reads what its helper cost
  const back = { sessionID: "chat", tool: "task", status: "completed", result: "{…}", metadata: { sessionID: "kind" } }
  await t.after(back)
  assert.match(back.result, /\[Kosten des Unter-Agenten: 1,20 € · Dauer: 3 Min\.\]/)
  // opencode 2.6 calls the tool »subagent« (Beta 281); a helper still running gets no figures yet
  const sub = { sessionID: "chat", tool: "subagent", status: "completed", result: "{…}", metadata: { sessionId: "kind" } }
  await t.after(sub)
  assert.match(sub.result, /\[Kosten des Unter-Agenten: 1,20 €/)
  delete sessions.kind.time.idle
  const early = { sessionID: "chat", tool: "subagent", status: "completed", result: "gestartet", metadata: { sessionID: "kind" } }
  await t.after(early)
  assert.equal(early.result, "gestartet")
  sessions.kind.time.idle = 181000
  // the cost card learns the chat's model
  t.model({ sessionID: "chat", model: { providerID: "llmrouter", modelID: "saga-3.5" } })
  const call = { sessionID: "chat", tool: "bash", input: { command: '"/py" "/s/tiefe.py" kosten recherche --zeichen 100' } }
  await t.before(call)
  assert.equal(call.input.command, '"/py" "/s/tiefe.py" kosten recherche --modell llmrouter/saga-3.5 --zeichen 100')
})

test("an order of the skill for opencode's own helper goes to the Rechercheur; every other order stays", async () => {
  const agents = { chat: "Chat", ses_p: "pruefer", ses_r: "rechercheur", ses_g: "general" }
  const t = lib.createTiefe({ session: async (id) => { if (!agents[id]) throw new Error("unknown"); return { id, agent: agents[id], cost: 0 } }, messages: async () => [] })
  const order = "Budget: 0,25 €\nDatei: /tmp/x/.opencode/work/tiefe/teil-1.json\nWie hoch …"
  const agent = async (input, tool = "subagent") => { await t.before({ sessionID: "chat", tool, input }); return input.agent || input.subagent_type }
  assert.equal(await agent({ agent: "general", prompt: order }), "rechercheur")
  assert.equal(await agent({ agent: "explore", prompt: order.replaceAll("/", "\\") }), "rechercheur")
  assert.equal(await agent({ subagent_type: "general", prompt: order }, "task"), "rechercheur")
  assert.equal(await agent({ agent: "general", prompt: "Suche alle Verträge." }), "general")
  assert.equal(await agent({ agent: "general", prompt: "Prüfauftrag msg_0aB-1\n/tmp/a.xlsx" }), "pruefer")
  assert.equal(await agent({ agent: "explore", prompt: "Prüfauftrag letzte" }), "pruefer")
  assert.equal(await agent({ agent: "general", prompt: "Lies C:\\x\\.opencode\\work\\belege\\pruefauftrag-msg_1.md und prüfe." }), "pruefer")
  assert.equal(await agent({ agent: "general", prompt: "Fasse den Prüfauftrag der Bank zusammen." }), "general")
  assert.equal(await agent({ agent: "general", prompt: "Prüfauftrag Kreditakte: lies alle Verträge" }), "general")
  assert.equal(await agent({ agent: "general", prompt: "Budget: 0,25 €\nBerate …" }), "general")
  assert.equal(await agent({ agent: "gremium-saga-3.5", prompt: order }), "gremium-saga-3.5")
  // a later message to a helper that already runs: ours stays what it is
  const later = "Die Datei existiert jetzt; hier ist ihr vollständiger Inhalt."
  assert.equal(await agent({ agent: "general", prompt: later, sessionID: "ses_p" }), "pruefer")
  assert.equal(await agent({ prompt: later, sessionID: "ses_r" }), "rechercheur")
  assert.equal(await agent({ agent: "general", prompt: later, sessionID: "ses_g" }), "general")
  assert.equal(await agent({ agent: "general", prompt: order, sessionID: "ses_x" }), "general", "a session nobody knows")
})

const py = process.platform === "win32" ? "python" : "python3"
const script = path.join(root, "skills", "tiefenrecherche", "scripts", "tiefe.py")
const check = path.join(root, "ansichten", "skills", "brain-ansichten", "scripts", "ansichten.py")

test("tiefe.py: cost card by the chat's model, the experts without it; views pass the check", () => {
  const config = fs.mkdtempSync(path.join(os.tmpdir(), "tiefe-cfg-"))
  const cost = (i, o) => ({ input: i, output: o, cache_read: i / 10 })
  fs.writeFileSync(path.join(config, "opencode.json"), JSON.stringify({ provider: { llmrouter: { models: {
    "lyric-4": { name: "Lyric", id: "Lyric", cost: cost(0.1, 0.4) }, "rhapsody-4.1": { name: "Rhapsody", id: "Rhapsody", cost: cost(0.15, 0.6) },
    "epos-5.3": { name: "Epos", id: "Epos", cost: cost(1.4, 4.4) }, "saga-3.5": { name: "Saga", id: "Saga", cost: cost(1.5, 7.5) } } } } }))
  const run = (...a) => execFileSync(py, [script, ...a], { encoding: "utf8" })
  const r = run("kosten", "recherche", "--modell", "llmrouter/saga-3.5", "--config", config)
  assert.match(r, /^Modell: Saga$/m)
  assert.match(r, /^Kompakt: ~10 Quellen · ~3 Min\. · etwa \d+,\d\d € · höchstens \d+,\d\d € → Auftragszeile »Budget: \d+,\d\d €«$/m)
  assert.match(r, /^Ausführlich: ~30 Quellen/m)
  const g = run("kosten", "gremium", "--modell", "Rhapsody", "--config", config)
  assert.match(g, /^Experten: Epos \(Agent gremium-epos-5\.3\), Saga \(Agent gremium-saga-3\.5\)$/m)
  assert.match(g, /Auftragszeile je Experte »Budget: \d+,\d\d €«/)
  // three helpers at once share the budget and are quicker
  const three = run("kosten", "recherche", "--teile", "3", "--modell", "Saga", "--config", config)
  const money = (t, re) => Number(t.match(re)[1].replace(",", "."))
  assert.match(three, /^Kompakt: ~10 Quellen · ~2 Min\./m)
  assert.ok(Math.abs(money(three, /höchstens (\d+,\d\d)/) - 3 * money(three, /je Rechercheur »Budget: (\d+,\d\d)/)) < 0.001)
  assert.ok(money(three, /höchstens (\d+,\d\d)/) - money(r, /höchstens (\d+,\d\d)/) <= 0.03)
  // only one expert besides the chat's model: no panel
  assert.match(run("kosten", "gremium", "--modell", "Epos", "--experten", "epos-5.3,saga-3.5", "--config", config), /mindestens zwei/)

  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "tiefe-view-"))
  const cases = {
    recherche: { titel: "Leitzins", frage: "Wie geht es 2027 weiter?", kurzfassung: [{ aussage: "Zwei Senkungen 2026", sicherheit: "belegt" }, "Weitere erwartet"],
      teilfragen: [{ frage: "Stand", befund: "2,0 % (EZB, 11.12.2026)", sicherheit: "belegt" }, { frage: "Prognose", befund: "uneinig", sicherheit: "teilweise" }],
      quellen: [{ titel: "EZB", art: "Web", datum: "2026-12-11", wofuer: "Stand", link: "https://example.org" }], offen: ["Bundesbank fehlt"], kosten: "0,12 €", dauer: "3 Min." },
    gremium: { frage: "Verlängern?", empfehlung: "Ja, mit Auflagen.", einig: ["Bonität reicht"], strittig: ["Laufzeit"],
      positionen: [{ punkt: "Verlängern", haltungen: { Epos: "ja", Saga: "ja" } }, { punkt: "5 Jahre", haltungen: { Epos: "ja", Saga: "nein" } }],
      meinungen: [{ modell: "Epos", text: "Ja …" }, { modell: "Saga", text: "Bedenken …" }], kosten: "0,08 €" },
  }
  // the helpers' files: findings in order, a source named twice once, a missing part said openly
  const at = (n) => path.join(dir, n), part = (n, q) => ({ teilfragen: [{ frage: "T" + n, befund: "b", sicherheit: "belegt" }], quellen: q.map((titel) => ({ titel, art: "Datei" })), offen: [] })
  fs.writeFileSync(at("e.json"), JSON.stringify({ titel: "Zusammen", kurzfassung: ["Kern"] }))
  fs.writeFileSync(at("t1.json"), JSON.stringify(part(1, ["A.pdf", "B.pdf"])))
  fs.writeFileSync(at("t2.json"), "Hier:\n```json\n" + JSON.stringify(part(2, ["a.pdf", "C.pdf"])) + "\n```")
  assert.match(run("ansicht", "recherche", at("e.json"), at("t1.json"), at("t2.json"), at("weg.json")), /T1.*T2/)
  const all = JSON.parse(fs.readFileSync(at("e.json"), "utf8"))
  assert.deepEqual([all.teilfragen.map((x) => x.frage), all.quellen.map((x) => x.titel), all.offen.length], [["T1", "T2"], ["A.pdf", "B.pdf", "C.pdf"], 1])
  // called again: nothing twice
  run("ansicht", "recherche", at("e.json"), at("t1.json"), at("t2.json"))
  assert.deepEqual(JSON.parse(fs.readFileSync(at("e.json"), "utf8")).teilfragen.map((x) => x.frage), ["T1", "T2"])
  // a helper with names of its own: said, not dropped, and the result stays as it was (win-test, Beta 305)
  const before = fs.readFileSync(at("e.json"), "utf8")
  for (const [content, says] of [
    [{ befunde: [{ teilfrage: "T3", aussagen: ["x"] }] }, /t3\.json: keine »teilfragen«, stattdessen: befunde/],
    [{ teilfragen: [{ frage: "T3", aussagen: ["x"] }] }, /Teilfragen ohne »befund«/],
    [{ teilfragen: ["T3: x"] }, /falsch aufgebaut: teilfragen/],
    [{}, /keine »teilfragen«/],
  ]) {
    fs.writeFileSync(at("t3.json"), JSON.stringify(content))
    const res = spawnSync(py, [script, "ansicht", "recherche", at("e.json"), at("t1.json"), at("t3.json")], { encoding: "utf8" })
    assert.equal(res.status, 2)
    assert.match(res.stderr, says)
    assert.match(res.stderr, /"befund"/, "the form is named")
    assert.equal(res.stdout, "")
    assert.equal(fs.readFileSync(at("e.json"), "utf8"), before)
  }
  // nothing found, said openly: no error
  fs.writeFileSync(at("t3.json"), JSON.stringify({ teilfragen: [], quellen: [], offen: ["Dazu fand sich nichts."], status: "fertig" }))
  assert.match(run("ansicht", "recherche", at("e.json"), at("t3.json")), /Dazu fand sich nichts/)
  for (const [kind, data] of Object.entries(cases)) {
    const src = path.join(dir, kind + ".json")
    fs.writeFileSync(src, JSON.stringify(data))
    const out = run("ansicht", kind, src)
    assert.match(out, /^```brain-ansicht\n/)
    const board = out.replace(/^```brain-ansicht\n/, "").replace(/\n```\s*$/, "")
    const file = path.join(dir, kind + ".board.json")
    fs.writeFileSync(file, board)
    const res = JSON.parse(execFileSync(py, [check, "check", file], { encoding: "utf8" }))
    assert.equal(res.ok, true, kind + ": " + JSON.stringify(res))
    assert.doesNotMatch(board, /https?:/, "no links in a view: they go into »Quellen« below it")
  }
  const g2 = JSON.parse(run("ansicht", "gremium", path.join(dir, "gremium.json")).replace(/^```brain-ansicht\n/, "").replace(/\n```\s*$/, ""))
  assert.deepEqual(g2.data.positionen.rows.map((r) => r.einig), ["ok", "warn"])
})

test("both skills are on request, name the program and the helpers", () => {
  for (const [name, agent] of [["tiefenrecherche", "rechercheur"], ["gremium", "gremium-<key>"]]) {
    const text = fs.readFileSync(path.join(root, "skills", name, "SKILL.md"), "utf8")
    assert.match(text, /ONLY when the user asks/)
    assert.ok(text.includes("__PYTHON__ __TIEFE__ kosten"), name)
    assert.ok(text.includes("`question` tool"), name)
    assert.ok(text.includes(agent), name)
    assert.ok(text.length < 4000, name + " stays short: " + text.length)
  }
  const beta = JSON.parse(fs.readFileSync(path.join(root, "setup", "channels", "beta.json"), "utf8"))
  const s = JSON.stringify(beta)
  assert.ok(!s.includes("epos-5.3-moa"), "the old model entry is gone")
  assert.ok(s.includes('"tiefenrecherche":{"mode":"ask"}') && s.includes('"gremium":{"mode":"ask"}'))
})

test("tiefe.py writes UTF-8 also where the console is cp1252 (win-test Beta 281)", () => {
  const r = spawnSync(py, [script, "kosten", "recherche"], { env: { ...process.env, PYTHONIOENCODING: "cp1252" }, encoding: "utf8" })
  assert.equal(r.status, 0, r.stderr)
  assert.match(r.stdout, /→/)
})
