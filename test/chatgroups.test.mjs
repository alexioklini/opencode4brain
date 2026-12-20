// Steps of an answer folded into one line in the app's own chat view (setup/ui/chatgroups.js, used by
// chatview.js): which runs become a group, their words, live vs. finished, »Denken im Chat«.
import test from "node:test"
import assert from "node:assert/strict"
import fs from "node:fs"
import vm from "node:vm"

const ctx = { window: {} }
vm.runInNewContext(fs.readFileSync(new URL("../setup/ui/chatgroups.js", import.meta.url), "utf8"), ctx)
const raw = ctx.window.brainGroups
// plain objects of this realm (deepEqual checks prototypes)
const plain = (x) => JSON.parse(JSON.stringify(x))
const G = { plan: (...a) => plain(raw.plan(...a)), label: (...a) => plain(raw.label(...a)) }
const read = (f) => fs.readFileSync(new URL("../setup/ui/" + f, import.meta.url), "utf8")

const think = (text = "Ich prüfe das.", live = false) => ({ type: "reasoning", text, ...(live ? { _live: true } : {}) })
const tool = (name, status = "completed", input = {}, id = name + Math.random()) => ({ type: "tool", id, name, state: { status, input } })
const text = (t = "Die Antwort.", live = false) => ({ type: "text", text: t, ...(live ? { _live: true } : {}) })
const user = (id) => ({ id, type: "user", text: "Frage" })
const asst = (id, content, extra = {}) => ({ id, type: "assistant", content, ...extra })

// a finished turn with eight steps: thinking, four web searches, a web page, thinking, three commands
const eight = [user("m1"), asst("m2", [think(), tool("websearch"), tool("websearch"), tool("websearch"), tool("websearch"), tool("webfetch"),
  think("Jetzt rechne ich."), tool("bash"), tool("bash"), tool("bash"), text()])]

test("labels: counts per kind in their order, plural and »(n×)«", () => {
  const l = (parts) => G.label(parts).text
  assert.equal(l([tool("websearch"), tool("websearch"), tool("websearch"), tool("websearch"), tool("webfetch")]), "Im Web gesucht (4×), 1 Webseite gelesen")
  assert.equal(l([tool("bash"), tool("bash"), tool("bash"), tool("bash"), tool("bash"), tool("read"), tool("read")]), "5 Befehle ausgeführt, 2 Dateien gelesen")
  assert.equal(l([think(), tool("bash")]), "1 Befehl ausgeführt", "thinking is not named beside steps")
  assert.equal(l([think(), think("weiter")]), "Nachgedacht")
  assert.equal(l([tool("websearch"), tool("websearch")]), "Im Web gesucht (2×)")
  assert.equal(l([tool("websearch"), tool("read")]), "Im Web gesucht, 1 Datei gelesen")
  assert.equal(l([tool("edit"), tool("apply_patch"), tool("write")]), "2 Dateien geändert, 1 Datei geschrieben")
  assert.equal(l([tool("task"), tool("task"), tool("skill")]), "2 Unter-Agenten beauftragt, 1 Fähigkeit genutzt")
  assert.equal(l([tool("grep"), tool("glob"), tool("mcp_foo")]), "Dateien durchsucht (2×), 1 Werkzeug genutzt")
  assert.equal(l([think(), tool("bash"), tool("read"), tool("websearch"), tool("edit")]), "Nachgedacht und 4 Schritte ausgeführt", "more than three kinds")
  assert.equal(l([tool("bash"), tool("read"), tool("websearch"), tool("edit")]), "4 Schritte ausgeführt")
})

test("labels carry no internals: no tool names, ids, JSON or paths", () => {
  const parts = [tool("mcp__brain_x.y", "completed", { secret: "{\"a\":1}", path: "/Users/x/geheim.txt" }, "call_123"), tool("bash", "completed", { command: "rm -rf /tmp/x" })]
  const l = G.label(parts)
  assert.doesNotMatch(l.text, /mcp|brain_x|call_123|[{}]|\/Users|rm -rf/)
})

test("failed steps show on the group's line", () => {
  const l = G.label([tool("bash"), tool("bash", "error"), tool("webfetch", "failed")])
  assert.equal(l.failed, 2)
  assert.equal(l.bad, "2 fehlgeschlagen")
  assert.equal(G.label([tool("bash"), tool("bash")]).bad, "")
})

test("a finished turn: groups and texts in order (all three modes)", () => {
  for (const mode of ["current", "hide", "show"]) {
    const g = G.plan(eight, { mode, busy: false })
    assert.equal(g.length, 1, mode)
    assert.equal(g[0].key, "m2:0", "the first step's key")
    assert.equal(g[0].steps.length, 10)
    assert.equal(g[0].text, "Im Web gesucht (4×), 1 Webseite gelesen, 3 Befehle ausgeführt")
    assert.equal(g[0].finished, true)
    assert.equal(g[0].open, mode === "show", mode)
  }
})

test("text, questions and open permissions end a run and are never folded", () => {
  const msgs = [user("m1"), asst("m2", [tool("read"), tool("read"), text("Zwischenstand"), tool("bash"), tool("bash"),
    tool("question", "completed", {}, "q1"), tool("websearch"), tool("websearch", "completed", {}, "c9"), tool("bash"), text()])]
  const g = G.plan(msgs, { mode: "hide", busy: false })
  assert.deepEqual(g.map((x) => x.text), ["2 Dateien gelesen", "2 Befehle ausgeführt", "Im Web gesucht (2×), 1 Befehl ausgeführt"])
  assert.ok(!g.some((x) => x.steps.some((s) => s.i === 2 || s.i === 5 || s.i === 9)), "text and question stay outside")
  // a step waiting for a permission ends the run and stays visible
  const asked = G.plan(msgs, { mode: "hide", busy: false, asks: { c9: 1 } })
  assert.deepEqual(asked.map((x) => x.text), ["2 Dateien gelesen", "2 Befehle ausgeführt"], "c9 stops; the single websearch before it and the bash after stay plain")
})

test("a single step stays a plain line", () => {
  const msgs = [user("m1"), asst("m2", [tool("bash"), text()]), user("m3"), asst("m4", [think(), text()])]
  for (const mode of ["current", "hide", "show"]) assert.deepEqual(G.plan(msgs, { mode, busy: false }), [], mode)
})

test("empty thinking and broken-off questions do not count", () => {
  const msgs = [user("m1"), asst("m2", [think(""), tool("bash"), text("")]), asst("m3", [tool("bash"), text()])]
  const g = G.plan(msgs, { mode: "current", busy: false })
  assert.equal(g.length, 1, "an empty text does not end a run, empty thinking is not a step")
  assert.deepEqual(g[0].steps, [{ id: "m2", i: 1 }, { id: "m3", i: 0 }])
})

test("a run goes across the messages of one answer and ends at the next user message", () => {
  const msgs = [user("m1"), asst("m2", [think(), tool("websearch")]), asst("m3", [think(), tool("webfetch")]), asst("m4", [text()]),
    user("m5"), asst("m6", [tool("bash"), tool("read")])]
  const g = G.plan(msgs, { mode: "current", busy: false })
  assert.deepEqual(g.map((x) => [x.key, x.text]), [["m2:0", "Im Web gesucht, 1 Webseite gelesen"], ["m6:0", "1 Befehl ausgeführt, 1 Datei gelesen"]])
  // a note between (a failure of a step) ends the run as well
  const err = [user("m1"), asst("m2", [tool("bash"), tool("bash")], { error: "kaputt" }), asst("m3", [tool("read"), tool("read")])]
  assert.equal(G.plan(err, { mode: "hide", busy: false }).length, 2)
})

test("live: »Nur aktuelles aufgeklappt« keeps the current steps as lines, folds once the answer comes", () => {
  const working = [user("m1"), asst("m2", [think(), tool("websearch"), tool("websearch", "running")], { _streaming: true })]
  assert.deepEqual(G.plan(working, { mode: "current", busy: true }), [], "still working")
  // all steps done, but the turn goes on (no text yet): still lines
  const between = [user("m1"), asst("m2", [think(), tool("websearch"), tool("websearch")])]
  assert.deepEqual(G.plan(between, { mode: "current", busy: true }), [])
  // the answer starts streaming: the run before it folds, closed
  const answer = [user("m1"), asst("m2", [think(), tool("websearch"), tool("websearch"), text("", true)], { _streaming: true })]
  const g = G.plan(answer, { mode: "current", busy: true })
  assert.equal(g.length, 1)
  assert.equal(g[0].open, false)
  assert.equal(g[0].finished, true)
  // the turn ended without text (stopped): its steps fold as well
  assert.equal(G.plan(between, { mode: "current", busy: false }).length, 1)
})

test("live: »Zugeklappt« folds already while working (closed), »Aufgeklappt« shows the group open", () => {
  const working = [user("m1"), asst("m2", [think("…", true), tool("websearch"), tool("websearch", "running")], { _streaming: true })]
  const hide = G.plan(working, { mode: "hide", busy: true })
  assert.equal(hide.length, 1)
  assert.equal(hide[0].open, false)
  assert.equal(hide[0].live, true)
  assert.equal(hide[0].finished, false)
  assert.equal(hide[0].text, "Im Web gesucht (2×)")
  const show = G.plan(working, { mode: "show", busy: true })
  assert.equal(show[0].open, true)
  // the key stays while the run grows (the user's own choice sticks to it)
  working[1].content.push(tool("webfetch", "running"))
  const more = G.plan(working, { mode: "hide", busy: true })
  assert.equal(more[0].key, hide[0].key)
  assert.equal(more[0].text, "Im Web gesucht (2×), 1 Webseite gelesen")
})

test("the chat view uses the groups: loaded before chatview.js, served by the proxy, own choice remembered", () => {
  const html = read("chatview.html"), js = read("chatview.js"), css = read("chatview.css")
  assert.ok(html.indexOf("chatgroups.js") > 0 && html.indexOf("chatgroups.js") < html.indexOf("chatview.js"))
  const proxy = fs.readFileSync(new URL("../setup/chat_proxy.go", import.meta.url), "utf8")
  assert.match(proxy, /"\/__brain\/chatgroups\.js"/)
  assert.match(js, /userGroup\[b\.getAttribute\('data-g'\)\]/, "a click is remembered per group")
  assert.match(js, /btn\.type = 'button'/, "a real button (keyboard)")
  assert.match(js, /aria-expanded/)
  assert.match(js, /userGroup = \{\};\s*groupsSoon\(\);/, "a new setting starts afresh")
  // only theme tokens for colours
  const rules = css.slice(css.indexOf(".cv-group {"), css.indexOf(".cv-working {"))
  assert.doesNotMatch(rules, /#[0-9a-f]{3,6}\b|rgba?\(/i)
})

test("live updates (all modes that show a running group): the line counts on, new kinds are appended, the key stays", () => {
  const m2 = asst("m2", [think("…", true), tool("websearch"), tool("websearch"), tool("websearch", "running")], { _streaming: true })
  const msgs = [user("m1"), m2]
  for (const mode of ["hide", "show"]) {
    const a = G.plan(msgs, { mode, busy: true })[0]
    assert.equal(a.text, "Im Web gesucht (3×)")
    m2.content.push(tool("websearch", "running"))
    const b = G.plan(msgs, { mode, busy: true })[0]
    assert.equal(b.text, "Im Web gesucht (4×)")
    m2.content.push(think("weiter", true), tool("webfetch", "running"))
    const c = G.plan(msgs, { mode, busy: true })[0]
    assert.equal(c.text, "Im Web gesucht (4×), 1 Webseite gelesen")
    assert.equal(c.steps.length, b.steps.length + 2, "new thinking and steps go inside the group")
    assert.ok(a.key === b.key && b.key === c.key, "the user's own open/closed choice sticks to the key")
    assert.equal(c.open, mode === "show")
    assert.equal(c.live, true)
    m2.content.splice(4)
  }
})

test("steps after a text start a new group; the earlier group keeps its steps", () => {
  const m2 = asst("m2", [tool("websearch"), tool("websearch"), text("Ich rechne jetzt nach."), tool("bash"), tool("bash", "running")], { _streaming: true })
  const msgs = [user("m1"), m2]
  const hide = G.plan(msgs, { mode: "hide", busy: true })
  assert.deepEqual(hide.map((g) => [g.key, g.text, g.steps.length, g.finished]), [["m2:0", "Im Web gesucht (2×)", 2, true], ["m2:3", "2 Befehle ausgeführt", 2, false]])
  // »Nur aktuelles aufgeklappt«: the earlier run is folded, the running one stays lines …
  assert.deepEqual(G.plan(msgs, { mode: "current", busy: true }).map((g) => g.key), ["m2:0"])
  // … and folds, with all its steps, when its text follows
  m2.content[4].state.status = "completed"
  m2.content.push(tool("read"), text("Fertig."))
  const done = G.plan(msgs, { mode: "current", busy: false })
  assert.deepEqual(done.map((g) => [g.key, g.text, g.steps.length]), [["m2:0", "Im Web gesucht (2×)", 2], ["m2:3", "2 Befehle ausgeführt, 1 Datei gelesen", 3]])
})

test("a skill's own program is a skill, not a command, with the skill's name", () => {
  const g = raw
  assert.equal(g.ownSkill("/Users/a/.config/opencode/mail-kalender/bin/brain-mail mail suchen --von eiza\\ gonsalez"), "Mail & Kalender")
  assert.equal(g.ownSkill("C:\\Users\\a\\AppData\\Roaming\\opencode\\mail-kalender\\bin\\brain-mail.exe mail"), "Mail & Kalender")
  assert.equal(g.ownSkill("/Users/a/.config/opencode/python-env/bin/python3 /Users/a/.config/opencode/skills/office-files/scripts/x.py a.docx"), "Office")
  assert.equal(g.ownSkill("/Users/a/.brain-setup/brain-setup wissen sync"), "Wissen")
  assert.equal(g.ownSkill("python3 auswertung.py"), "")
  assert.equal(g.ownSkill("ls -la"), "")
  assert.equal(g.kindOf({ name: "bash", state: { input: { command: "/Users/a/.config/opencode/mail-kalender/bin/brain-mail mail suchen" } } }), "skill")
  assert.equal(g.kindOf({ name: "bash", state: { input: { command: "ls" } } }), "shell")
})

test("a skill's id reads as its name", () => {
  assert.equal(raw.skillName("brain-ansichten"), "Ansichten")
  assert.equal(raw.skillName("mail-kalender"), "Mail & Kalender")
  assert.equal(raw.skillName("eigener-skill"), "eigener-skill")
  assert.equal(raw.skillName(""), "")
})
