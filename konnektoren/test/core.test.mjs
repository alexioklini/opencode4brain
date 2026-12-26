// The shared logic (src/core.js): levels, what takes part, and how the session's rules change.
import assert from "node:assert/strict"
import { readFileSync } from "node:fs"
import path from "node:path"
import test from "node:test"
import vm from "node:vm"
import { fakeClient, SKILLS, MARKED, SERVERS, LEVELS, device } from "./helpers.mjs"

const source = readFileSync(new URL("../src/core.js", import.meta.url), "utf8")
const plain = (value) => JSON.parse(JSON.stringify(value))
const core = vm.runInNewContext(source + `\n({ konnParseLevels, konnLevel, konnRule, konnOn, konnSkillEntries, konnConnectorEntries,
  konnSwitchRules, konnResetRules, konnChanged, konnGroups, konnLine, konnMessage, konnReadDevice, createKonnStore,
  KONN_FAILED, KONN_CHILD, KONN_GONE, KONN_SKILL_MARKERS, konnModelNote, konnNoteFor, KONN_NOTE_KEY })`, {})

const FOREIGN = [{ action: "question", resource: "*", effect: "deny" }, { action: "skill", resource: "*", effect: "ask" }]
const byID = (entries) => Object.fromEntries(plain(entries).map((entry) => [entry.id, entry]))

test("the levels file: valid levels only, titles, the suggested ones; an old fixed part and a broken file count for nothing", () => {
  const levels = plain(core.konnParseLevels(JSON.stringify({
    skills: { a: "off", b: "immer", c: "ask" }, connectors: { crm: "always" },
    connector_info: { crm: { title: " Kundendaten ", description: "x" }, leer: { title: "" } },
    fixed: { skills: { c: "always" }, connectors: { crm: "bogus" } }, defaults: { skills: { a: "ask", d: "x" }, connectors: { mail: "always" } }, later: 1,
  })))
  assert.deepEqual(levels, { skills: { a: "off", c: "ask" }, connectors: { crm: "always" }, titles: { crm: "Kundendaten" },
    descriptions: { crm: "x" }, defaults: { skills: { a: "ask" }, connectors: { mail: "always" } } })
  for (const text of ["", "{", "[]", "null", '"x"']) {
    assert.deepEqual(plain(core.konnParseLevels(text)), { skills: {}, connectors: {}, titles: {}, descriptions: {}, defaults: { skills: {}, connectors: {} } })
  }
})

test("level: stored, else suggested, else ours „always“ and everything else „ask“", () => {
  assert.equal(core.konnLevel("always", "off", true), "always")
  assert.equal(core.konnLevel("off", "always", true), "off")
  assert.equal(core.konnLevel("", "ask", true), "ask")
  assert.equal(core.konnLevel(undefined, "bogus", true), "always")
  assert.equal(core.konnLevel("", undefined, false), "ask")
})

// The same table the Brain-Agent app is to be held against (setup/): level and „dabei“.
test("the shared table of cases: level and taking part for every skill and connector", () => {
  const table = JSON.parse(readFileSync(new URL("./stufen-faelle.json", import.meta.url), "utf8"))
  assert.ok(table.cases.length >= 10)
  for (const one of table.cases) {
    const levels = core.konnParseLevels(one.file === null ? "" : JSON.stringify(one.file))
    const file = (id) => "/cfg/skills/" + id + "/SKILL.md"
    const entries = byID(one.kind === "skills"
      ? core.konnSkillEntries(one.items.map((item) => ({ id: item.id, name: item.id, path: file(item.id), content: "" })), levels,
        one.items.filter((item) => item.given).map((item) => file(item.id)), one.rules)
      : core.konnConnectorEntries(one.items.map((item) => ({ name: item.id, status: { status: item.disabled ? "disabled" : "connected" } })), levels, one.rules))
    assert.deepEqual(one.expect.map((line) => line.id), one.items.map((item) => item.id), one.name + ": one line per item")
    const got = one.expect.map(({ id }) => (entries[id]
      ? { id, mode: entries[id].mode, on: entries[id].on }
      : { id, mode: "off" }))
    assert.deepEqual(got, one.expect, one.name)
    assert.ok(Object.values(entries).every((entry) => entry.mode !== "off"), one.name + ": „Aus“ is not listed")
  }
})

test("the rules: a skill by its id, a connector by all its tools", () => {
  assert.deepEqual(plain(core.konnRule("skill", "llm-wiki", "deny")), { action: "skill", resource: "llm-wiki", effect: "deny" })
  assert.deepEqual(plain(core.konnRule("connector", "crm", "allow")), { action: "crm_*", resource: "*", effect: "allow" })
})

test("taking part: „always“ unless denied, „ask“ only when allowed; foreign rules do not count", () => {
  assert.equal(core.konnOn("always", [], "skill", "a"), true)
  assert.equal(core.konnOn("always", [core.konnRule("skill", "a", "deny")], "skill", "a"), false)
  assert.equal(core.konnOn("always", FOREIGN, "skill", "a"), true)
  assert.equal(core.konnOn("ask", [], "connector", "crm"), false)
  assert.equal(core.konnOn("ask", [core.konnRule("connector", "crm", "allow")], "connector", "crm"), true)
  assert.equal(core.konnOn("ask", [core.konnRule("connector", "crm_alt", "allow")], "connector", "crm"), false)
  assert.equal(core.konnOn("ask", [core.konnRule("skill", "a", "allow"), core.konnRule("skill", "a", "deny")], "skill", "a"), false, "the last one counts")
  assert.equal(core.konnOn("off", [core.konnRule("skill", "a", "allow")], "skill", "a"), false)
  assert.equal(core.konnOn("always", null, "skill", "a"), true)
})

test("skills: ours with their names and „always“, others „ask“, „Aus“ is not listed", () => {
  const entries = byID(core.konnSkillEntries(SKILLS, core.konnParseLevels(LEVELS), MARKED, [core.konnRule("skill", "eigener", "allow")]))
  assert.deepEqual(Object.keys(entries).sort(), ["brain-agenten", "eigener", "llm-wiki", "office-files"])
  assert.deepEqual(entries["office-files"], { id: "office-files", name: "Office-Dateien", note: "Word, Excel, PowerPoint, PDF bearbeiten", mode: "always", on: true })
  assert.equal(entries["llm-wiki"].name, "Wissen")
  assert.deepEqual([entries["brain-agenten"].name, entries["brain-agenten"].mode], ["Agenten", "always"], "brain-setup's line in the text marks it")
  assert.deepEqual(entries.eigener, { id: "eigener", name: "Mein Skill", note: "Prüft Kreditanträge auf Vollständigkeit", mode: "ask", on: true })
  const builtin = core.konnSkillEntries([{ id: "browser", name: "Browser", path: "skill://browser/SKILL.md", content: "" }], core.konnParseLevels(""), [], [])
  assert.equal(builtin.length, 0, "opencode's own skills are not listed")
  // A skill of the user's own that happens to carry one of our ids keeps its own name and „ask“.
  const own = byID(core.konnSkillEntries([{ id: "office-files", name: "office-files", path: "/p/SKILL.md", content: "" }], core.konnParseLevels(""), [], []))
  assert.deepEqual([own["office-files"].name, own["office-files"].mode, own["office-files"].on], ["office-files", "ask", false])
})

test("connectors: title from the file, the state in words, switched-off ones are not listed", () => {
  const entries = byID(core.konnConnectorEntries(SERVERS, core.konnParseLevels(LEVELS), []))
  assert.deepEqual(Object.keys(entries).sort(), ["archiv", "crm", "mail", "neu"])
  assert.deepEqual(entries.crm, { id: "crm", name: "Kundendaten", note: "", mode: "always", on: true })
  assert.deepEqual([entries.mail.name, entries.mail.note, entries.mail.mode, entries.mail.on], ["mail", "Anmeldung nötig", "ask", false])
  assert.equal(entries.archiv.note, "Nicht erreichbar")
  assert.equal(entries.neu.note, "wird verbunden")
  assert.ok(!JSON.stringify(entries).includes("ECONNREFUSED"), "no raw error text")
  // „off“ in the file while opencode still runs it: the level by origin, as brain-setup shows it.
  const stale = byID(core.konnConnectorEntries([{ name: "crm", status: { status: "connected" } }], core.konnParseLevels('{"connectors":{"crm":"off"}}'), []))
  assert.equal(stale.crm.mode, "ask")
  // An old „fixed“ part counts for nothing: the stored level holds, the line says no more.
  const old = byID(core.konnConnectorEntries(SERVERS, core.konnParseLevels('{"connectors":{"mail":"always"},"fixed":{"connectors":{"crm":"off","mail":"ask"}}}'), []))
  assert.deepEqual([old.crm.mode, old.mail.mode, old.mail.on, core.konnLine(old.mail), core.konnLine(old.crm)], ["ask", "always", true, "Anmeldung nötig", ""])
  // A suggested level counts where none is stored; a connector without any is „ask“.
  const suggested = byID(core.konnConnectorEntries(SERVERS, core.konnParseLevels('{"connectors":{"crm":"ask"},"defaults":{"connectors":{"crm":"always","mail":"always","neu":"off"}}}'), []))
  assert.deepEqual([suggested.crm.mode, suggested.mail.mode, suggested.archiv.mode, "neu" in suggested], ["ask", "always", "ask", false])
})

test("switching replaces our rule for the name, removes it on the way back, keeps every other rule", () => {
  const always = { id: "office-files", mode: "always" }
  const ask = { id: "crm", mode: "ask" }
  const off = core.konnSwitchRules(FOREIGN, "skill", always, false)
  assert.deepEqual(plain(off), [...FOREIGN, { action: "skill", resource: "office-files", effect: "deny" }])
  assert.deepEqual(plain(core.konnSwitchRules(off, "skill", always, true)), FOREIGN, "back to the level: no rule of ours")
  const on = core.konnSwitchRules(off, "connector", ask, true)
  assert.deepEqual(plain(on), [...plain(off), { action: "crm_*", resource: "*", effect: "allow" }])
  assert.deepEqual(plain(core.konnSwitchRules(on, "connector", ask, true)), plain(on), "twice is once")
  assert.deepEqual(plain(core.konnSwitchRules(on, "connector", ask, false)), plain(off))
  assert.deepEqual(plain(core.konnSwitchRules(null, "connector", ask, true)), [{ action: "crm_*", resource: "*", effect: "allow" }])
  // A stale rule of ours with the wrong effect is replaced, not doubled.
  assert.deepEqual(plain(core.konnSwitchRules([core.konnRule("connector", "crm", "deny")], "connector", ask, true)), [{ action: "crm_*", resource: "*", effect: "allow" }])
})

test("reset removes our rules of this window only", () => {
  const rules = [...FOREIGN, core.konnRule("skill", "office-files", "deny"), core.konnRule("connector", "crm", "allow"), core.konnRule("skill", "fest", "deny")]
  const entries = [{ id: "office-files", mode: "always" }, { id: "fest", mode: "always" }]
  assert.equal(core.konnChanged(rules, "skill", entries), true)
  const reset = core.konnResetRules(rules, "skill", entries)
  assert.deepEqual(plain(reset), [...FOREIGN, core.konnRule("connector", "crm", "allow")].map(plain))
  assert.equal(core.konnChanged(reset, "skill", entries), false)
  assert.equal(core.konnChanged(FOREIGN, "skill", entries), false)
})

test("groups: Dabei and Nicht dabei by name, filtered by a text", () => {
  const entries = [{ id: "b", name: "Wissen", on: true }, { id: "a", name: "Ansichten", on: true }, { id: "c", name: "Ärzte", on: false }]
  const groups = plain(core.konnGroups(entries, ""))
  assert.deepEqual([groups.on.map((entry) => entry.name), groups.off.map((entry) => entry.name)], [["Ansichten", "Wissen"], ["Ärzte"]])
  assert.deepEqual(plain(core.konnGroups(entries, " wis ")).on.map((entry) => entry.id), ["b"])
  assert.deepEqual(plain(core.konnGroups(entries, "zzz")), { on: [], off: [] })
})

test("messages: only our own sentences", () => {
  assert.equal(core.konnMessage(new Error("NotFound: ses_1 at /api/session")), core.KONN_FAILED)
  assert.equal(core.konnMessage(new Error("Diese Einstellung ist vorgegeben.")), core.KONN_FAILED)
  assert.equal(core.konnMessage(new Error(core.KONN_GONE.connector)), "Diesen Konnektor gibt es nicht mehr.")
})

test("the device: the levels file from the configuration folder and the markers beside our skills", () => {
  const files = { "/x/opencode/brain-faehigkeiten.json": "{\"skills\":{}}", "/x/opencode/skills/a/.opencode4brain-version": "0.19.1", "/x/opencode/skills/c/.opencode-wiki-version": "2" }
  const deps = { read: (file) => { if (!(file in files)) throw new Error("ENOENT"); return files[file] }, exists: (file) => file in files, path, env: { XDG_CONFIG_HOME: "/x" }, home: "/home/u" }
  const answer = core.konnReadDevice(deps, ["/x/opencode/skills/a/SKILL.md", "/x/opencode/skills/b/SKILL.md", "/x/opencode/skills/c", 7, ""])
  assert.deepEqual(plain(answer), { text: "{\"skills\":{}}", marked: ["/x/opencode/skills/a/SKILL.md", "/x/opencode/skills/c"] })
  assert.deepEqual(plain(core.konnReadDevice({ ...deps, env: {} }, [])), { text: "", marked: [] }, "no file: no levels")
  assert.equal(core.KONN_SKILL_MARKERS.length, 4)
})

// ---- against opencode --------------------------------------------------------------------

test("the chat is the root session; a change goes to it and to every session below it", async () => {
  const client = fakeClient({ skills: SKILLS, servers: SERVERS, sessions: {
    root: { permissions: FOREIGN },
    kid: { parentID: "root", permissions: null },
    grandkid: { parentID: "kid", permissions: [{ action: "edit", resource: "*", effect: "deny" }] },
    other: { permissions: [] },
  } })
  const store = core.createKonnStore({ client, device: device() })
  const view = await store.view("skill", "grandkid")
  assert.equal(view.session, "root")
  assert.equal(view.changed, false)
  assert.deepEqual(plain(client.calls.find((call) => call[0] === "skills")[1]), { location: { directory: "/work" } })

  const after = await store.change("skill", "grandkid", "office-files", false)
  const deny = { action: "skill", resource: "office-files", effect: "deny" }
  assert.deepEqual(client.rules("root"), [...FOREIGN, deny])
  assert.deepEqual(client.rules("kid"), [deny])
  assert.deepEqual(client.rules("grandkid"), [{ action: "edit", resource: "*", effect: "deny" }, deny], "the subagent's own rules stay")
  assert.deepEqual(client.rules("other"), [])
  assert.equal(byID(after.entries)["office-files"].on, false)
  assert.equal(after.changed, true)
  assert.equal("partial" in after, false)

  const connector = await store.change("connector", "root", "mail", true)
  assert.equal(byID(connector.entries).mail.on, true)
  assert.deepEqual(client.rules("kid"), [deny, { action: "mail_*", resource: "*", effect: "allow" }])

  const reset = await store.reset("skill", "kid")
  assert.equal(reset.changed, false)
  assert.deepEqual(client.rules("root"), [...FOREIGN, { action: "mail_*", resource: "*", effect: "allow" }], "the connector's choice is another window's")
  assert.deepEqual(client.rules("grandkid"), [{ action: "edit", resource: "*", effect: "deny" }, { action: "mail_*", resource: "*", effect: "allow" }])
})

test("nothing is written when nothing changes", async () => {
  const client = fakeClient({ skills: SKILLS, sessions: { root: { permissions: FOREIGN }, kid: { parentID: "root" } } })
  const store = core.createKonnStore({ client, device: device() })
  await store.change("skill", "root", "office-files", true)
  await store.reset("skill", "root")
  assert.deepEqual(client.calls.filter((call) => call[0] === "update"), [])
})

test("a suggested „always“ is switched off and on, a suggested „ask“ on; „Aus“ and vanished entries are not there; a failing subagent is reported, the chat is done", async () => {
  const sessions = { root: { permissions: [] }, kid: { parentID: "root" } }
  const client = fakeClient({ skills: SKILLS, sessions })
  const store = core.createKonnStore({ client, device: device(JSON.stringify({ defaults: { skills: { "office-files": "always", "llm-wiki": "ask" } }, skills: { eigener: "off" } })) })
  await assert.rejects(store.change("skill", "root", "eigener", true), { message: core.KONN_GONE.skill })
  await assert.rejects(store.change("skill", "root", "gibt-es-nicht", true), { message: core.KONN_GONE.skill })
  assert.deepEqual(client.calls.filter((call) => call[0] === "update"), [])
  const deny = { action: "skill", resource: "office-files", effect: "deny" }
  const off = await store.change("skill", "root", "office-files", false)
  assert.deepEqual([byID(off.entries)["office-files"].on, off.changed, client.rules("root"), client.rules("kid")], [false, true, [deny], [deny]])
  const back = await store.change("skill", "root", "office-files", true)
  assert.deepEqual([byID(back.entries)["office-files"].on, back.changed, client.rules("root")], [true, false, []])
  const wiki = { action: "skill", resource: "llm-wiki", effect: "allow" }
  const on = await store.change("skill", "root", "llm-wiki", true)
  assert.deepEqual([byID(on.entries)["llm-wiki"].on, on.changed], [true, true])
  assert.deepEqual([client.rules("root"), client.rules("kid")], [[wiki], [wiki]])
  assert.equal((await store.reset("skill", "root")).changed, false)
  assert.deepEqual(client.rules("root"), [])

  const broken = fakeClient({ skills: SKILLS, sessions, failUpdate: ["kid"] })
  const after = await core.createKonnStore({ client: broken, device: device() }).change("skill", "root", "eigener", true)
  assert.equal(after.partial, true)
  assert.deepEqual(broken.rules("root"), [{ action: "skill", resource: "eigener", effect: "allow" }])
})

test("sessions the terminal already knows are changed too; a list that ignores the filter is not trusted", async () => {
  const client = fakeClient({ servers: SERVERS, sessions: { root: {}, kid: { parentID: "root" }, stranger: {} } })
  client.session.list = async () => ({ data: [{ id: "stranger" }, { id: "root" }], cursor: {} })
  const store = core.createKonnStore({ client, device: device(), family: () => ["root", "kid"] })
  await store.change("connector", "root", "crm", false)
  assert.deepEqual(client.rules("kid"), [{ action: "crm_*", resource: "*", effect: "deny" }])
  assert.deepEqual(client.rules("stranger"), [])
})

// ---- the model's line about connectors that do not work -------------------------------------

const allow = (name) => ({ action: name + "_*", resource: "*", effect: "allow" })

test("the model's line names the connectors that are on and do not work, and says to stop", () => {
  const levels = core.konnParseLevels(JSON.stringify({ connectors: { crm: "always" }, connector_info: { archiv: { title: "Archiv" } } }))
  const entries = (rules) => core.konnConnectorEntries(SERVERS, levels, rules)
  assert.equal(core.konnModelNote(entries([]), SERVERS), "", "nothing on that does not work: no line")
  const one = core.konnModelNote(entries([allow("archiv")]), SERVERS)
  assert.match(one, /^A connector the user switched on in this chat does not work at the moment: Archiv \(cannot be reached right now\)\./)
  assert.match(one, /Einstellungen → Konnektoren → Archiv → „Erneut verbinden“/)
  assert.match(one, /in German: „Archiv ist gerade nicht erreichbar“/)
  assert.match(one, /no search for its tools, no reading of configuration, plugin or log files or of stored login data, no curl, no scripts/)
  const two = core.konnModelNote(entries([allow("archiv"), allow("mail")]), SERVERS)
  assert.match(two, /^Connectors the user switched on in this chat do not work at the moment: mail \(needs the user to sign in first\), Archiv \(cannot be reached right now\)\./)
  assert.match(two, /Einstellungen → Konnektoren → mail → „Anmelden“/)
  assert.match(two, /no search for their tools/)
  // connected, being connected, switched off: nothing to say
  assert.equal(core.konnModelNote(entries([allow("neu"), allow("aus")]), SERVERS), "")
  // switched off in the chat: not named, though it does not work
  assert.equal(core.konnModelNote(entries([{ action: "archiv_*", resource: "*", effect: "deny" }]), SERVERS), "")
})

test("the line for a session: its rules, the chat's folder and the states opencode gives now", async () => {
  const client = fakeClient({ sessions: { on: { permissions: [allow("archiv")] }, off: { permissions: [] } }, servers: SERVERS })
  const deps = { client, device: device() }
  assert.match(await core.konnNoteFor(deps, "on"), /archiv \(cannot be reached right now\)/)
  assert.deepEqual(plain(client.calls.filter((call) => call[0] === "mcp").map((call) => call[1])), [{ location: { directory: "/work" } }])
  assert.equal(await core.konnNoteFor(deps, "off"), "")
  const fine = fakeClient({ sessions: { on: { permissions: [allow("crm")] } }, servers: [{ name: "crm", status: { status: "connected" } }] })
  let asked = false
  assert.equal(await core.konnNoteFor({ client: fine, device: async () => { asked = true; return { text: "", marked: [] } } }, "on"), "")
  assert.equal(asked, false, "all connected: the levels file is not even read")
  assert.equal(core.KONN_NOTE_KEY, "konnektoren")
})
