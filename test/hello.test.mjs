// The greeting of an empty chat and of the window's start page (setup/ui/hello.js, hello.css,
// chatview.js, app.js): time of day, first name or none,
// a picture for every theme in the theme's colours, calm movement that stops with reduced motion.
import test from "node:test"
import assert from "node:assert/strict"
import fs from "node:fs"
import vm from "node:vm"

const read = (f) => fs.readFileSync(new URL("../setup/ui/" + f, import.meta.url), "utf8")
const ctx = { window: {} }
vm.runInNewContext(read("hello.js"), ctx)
const hello = ctx.window.brainHello

test("the greeting follows the hour", () => {
  const at = (h) => hello.greeting(h, "Anna").title
  assert.equal(at(4), "Hallo, Anna")
  assert.equal(at(5), "Guten Morgen, Anna")
  assert.equal(at(10), "Guten Morgen, Anna")
  assert.equal(at(11), "Guten Tag, Anna")
  assert.equal(at(16), "Guten Tag, Anna")
  assert.equal(at(17), "Guten Abend, Anna")
  assert.equal(at(23), "Guten Abend, Anna")
  assert.equal(at(0), "Hallo, Anna")
  assert.equal(hello.greeting(9, "Anna").sub, "Womit kann ich helfen?")
  // the start page: the same title, its own quiet line
  assert.equal(hello.greeting(9, "Anna", "home").title, "Guten Morgen, Anna")
  assert.equal(hello.greeting(9, "Anna", "home").sub, "Was nehmen wir uns heute vor?")
})

test("without a name (or with something that is no name) the greeting has none", () => {
  for (const n of [undefined, null, "", "   ", "<b>x</b>", "a".repeat(41), "user42", "anna@bank.de"]) {
    assert.equal(hello.greeting(9, n).title, "Guten Morgen", String(n))
  }
  assert.equal(hello.greeting(9, "  Zoë ").title, "Guten Morgen, Zoë")
  assert.equal(hello.greeting(9, "Jean-Luc").title, "Guten Morgen, Jean-Luc")
  assert.equal(hello.greeting(NaN, "").title, "Guten Tag")
})

test("every theme has its own picture, drawn only with the theme's tokens", () => {
  const themes = JSON.parse(read("themes.json")).map((t) => t.id)
  const seen = new Set()
  for (const t of themes) {
    assert.ok(hello.themes.includes(t), `${t}: no picture`)
    const svg = hello.art(t)
    assert.match(svg, /^<svg viewBox="0 0 96 96"/)
    assert.doesNotMatch(svg, /#[0-9a-f]{3,8}\b|rgba?\(|<script|href=|on[a-z]+=/i, t)
    seen.add(svg)
  }
  assert.equal(seen.size, themes.length, "pictures twice")
  assert.equal(hello.art("unbekannt"), hello.art("brain"))
})

test("the picture moves slowly, only by transform and opacity, and not with reduced motion", () => {
  const css = read("hello.css")
  const frames = [...css.matchAll(/@keyframes (ha-[a-z-]+) \{(.*)\}\s*$/gm)]
  assert.ok(frames.length >= 8)
  for (const [, name, body] of frames) {
    const props = [...body.matchAll(/([a-z-]+)\s*:/g)].map((m) => m[1])
    assert.deepEqual(props.filter((p) => p !== "transform" && p !== "opacity"), [], name)
  }
  for (const m of css.matchAll(/animation: ha-[a-z-]+ ([\d.]+)s/g)) {
    assert.ok(+m[1] >= 6 && +m[1] <= 24, `too fast or slow: ${m[0]}`)
  }
  assert.match(css, /@media \(prefers-reduced-motion: reduce\) \{[^}]*\.hello-art svg \*[^}]*animation: none/)
  // the picture's rules once, in hello.css – not again in the pages' own styles
  for (const f of ["chatview.css", "app.css"]) assert.doesNotMatch(read(f), /@keyframes ha-|\.ha-[a-z]/, f)
  // the pages' own fade-in: transform and opacity, off with reduced motion
  for (const [f, cls, name] of [["chatview.css", "cv-empty", "cv-hello-in"], ["app.css", "welcome", "welcome-in"]]) {
    const c = read(f)
    const body = new RegExp(`@keyframes ${name} \\{(.*)\\}\\s*$`, "m").exec(c)
    assert.ok(body, `${f}: ${name}`)
    assert.deepEqual([...body[1].matchAll(/([a-z-]+)\s*:/g)].map((m) => m[1]).filter((p) => p !== "transform" && p !== "opacity"), [], name)
    assert.match(c, new RegExp(`@media \\(prefers-reduced-motion: reduce\\) \\{[^}]*\\.${cls}[^}]*animation: none`), f)
  }
})

test("window and chat view load hello.css and hello.js", () => {
  const idx = read("index.html"), cv = read("chatview.html")
  for (const html of [idx, cv]) {
    assert.ok(html.indexOf("themes.css") < html.indexOf("hello.css"), "hello.css after themes.css")
  }
  assert.ok(idx.indexOf("hello.js") > 0 && idx.indexOf("hello.js") < idx.indexOf("/app.js"), "hello.js before app.js")
})

test("the start page greets as the empty chat: picture of the theme, name of hello.go, folder, buttons, cards", () => {
  const js = read("app.js")
  const home = /function homePage\(\) \{([\s\S]*?)\n\}/.exec(js)[1]
  assert.match(home, /h\.greeting\(new Date\(\)\.getHours\(\), helloState\.name, 'home'\)/)
  assert.match(home, /h\.art\(lookNow\(\)\)/)
  assert.match(home, /esc\(g\.title\)/)
  assert.match(home, /Ordner: /)
  assert.match(home, /data-act-new/)
  assert.match(home, /data-act-dir/)
  assert.match(home, /homeAreas\(\)/)
  assert.match(home, /areas\.map\(homeCard\)/)
  assert.match(home, /state\.chats && !chats\.length \? '<nav class="welcome-hints"/) // the cards: before the first chat
  assert.match(home, /homeStarts\(\)/)
  assert.doesNotMatch(home, /tile\(|Woran arbeiten|display_name/)
  // the name from GET /api/hello (as the chat view), again when the router's person changes
  assert.match(js, /api\('GET', 'hello'\)/)
  assert.match(js, /frame\.contentWindow\.postMessage\(\{ brain: 'hello', name: helloState\.name \}/)
  // a new theme draws the picture anew
  assert.match(js, /attributeFilter: \['data-theme'\]/)
  // the start page's styles use the greeting's tokens
  const css = read("app.css")
  const hello = /\.welcome-hello \{([^}]*)\}/.exec(css)[1]
  for (const t of ["--font-hello", "--hello-size", "--hello-weight", "--hello-track", "--hello-color"]) assert.match(hello, new RegExp(`var\\(${t}\\)`))
})

test("the chat view shows the greeting only while the chat is empty and takes a later name", () => {
  const js = read("chatview.js"), html = read("chatview.html")
  assert.ok(html.indexOf("hello.js") > 0 && html.indexOf("hello.js") < html.indexOf("chatview.js"))
  assert.match(js, /list\.innerHTML = helloHtml\(\)/)
  assert.match(js, /empty = list\.querySelector\('\.cv-empty'\);\s*\n\s*if \(empty\) empty\.remove\(\)/)
  assert.match(js, /d\.brain === 'hello' && typeof d\.name === 'string'/)
  // the name goes through esc() like any text
  assert.match(js, /esc\(g\.title\)/)
})

// the start page's cards (HOME_AREAS in app.js), run with a stand-in state
function homeCtx() {
  const js = read("app.js")
  const pick = (re) => { const m = re.exec(js); assert.ok(m, String(re)); return m[0] }
  const src = [
    pick(/var HOME_AREAS = \[[\s\S]*?\n\];/),
    pick(/function homeAreas\(\) \{[^\n]*\}/),
    pick(/function homeCard\(a\) \{[\s\S]*?\n\}/),
    pick(/function homeCols\(n\) \{[^\n]*\}/),
  ].join("\n")
  const ctx = { state: {}, nb: false, na: 0, icon: (n) => `<i ${n}>`, esc: (s) => String(s) }
  ctx.boardsShown = () => ctx.nb
  ctx.appAgents = () => new Array(ctx.na).fill({})
  vm.runInNewContext(src + "\nthis.HOME_AREAS = HOME_AREAS; this.homeAreas = homeAreas; this.homeCard = homeCard; this.homeCols = homeCols", ctx)
  return { ctx, js }
}

test("the start page has a card for every area of the left list, where the list shows it", () => {
  const { ctx } = homeCtx()
  const ids = () => ctx.homeAreas().map((a) => a.id).join()
  // always: as the left list (section, faehSide)
  assert.equal(ids(), "autos,agents,wissens,skills,connectors")
  ctx.state.meeting = { available: false }; ctx.state.ue = { installed: false }
  assert.equal(ids(), "autos,agents,wissens,skills,connectors")
  ctx.state.meeting = { available: true }
  ctx.state.ue = { installed: true }
  ctx.nb = true
  assert.equal(ids(), "besprechung,autos,boards,agents,wissens,skills,connectors,uebersetzungen")
  // KI-Applikationen also with agents to start alone, as boardsSide
  ctx.nb = false; ctx.na = 2
  assert.ok(ids().includes("boards"))
  ctx.na = 0
  assert.ok(!ids().includes("boards"))
  // as many columns as keep the rows even
  assert.deepEqual([5, 6, 7, 8].map(ctx.homeCols), [3, 3, 4, 4])
})

test("the cards use the left list's conditions, symbols and pages", () => {
  const { ctx, js } = homeCtx()
  // the same conditions as the left list
  assert.match(read("besprechung.js"), /function meetingSide\(\) \{\s*var m = state\.meeting;\s*if \(!m \|\| !m\.available\) return '';/)
  assert.match(read("uebersetzungen.js"), /function ueSide\(\) \{\s*if \(!state\.ue \|\| !state\.ue\.installed\) return '';/)
  assert.match(read("boards.js"), /if \(!boardsShown\(\) && !na\) return '';/)
  // the same symbols as the entries of the left list
  const sym = Object.fromEntries(ctx.HOME_AREAS.map((a) => [a.id, a.icon]))
  assert.match(read("besprechung.js"), new RegExp(`tile\\('${sym.besprechung}', 'slate'\\)`))
  assert.match(js, new RegExp(`section\\('auto', '${sym.autos}'`))
  assert.match(js, new RegExp(`section\\('agent', '${sym.agents}'`))
  assert.match(read("boards.js"), new RegExp(`tile\\('${sym.boards}', 'teal'\\)`))
  assert.match(read("wissen.js"), new RegExp(`section\\('wissen', '${sym.wissens}'`))
  assert.match(read("faehigkeiten.js"), new RegExp(`skills: \\{[^}]*icon: '${sym.skills}'`))
  assert.match(read("faehigkeiten.js"), new RegExp(`connectors: \\{[^}]*icon: '${sym.connectors}'`))
  assert.match(read("uebersetzungen.js"), new RegExp(`tile\\('${sym.uebersetzungen}', 'slate'\\)`))
  // every card opens a page the window has (drawPane), as the entry; the meeting asks first (meetingOpen)
  const pane = /function drawPane\(\) \{([\s\S]*?)\n\}/.exec(js)[1]
  for (const a of ctx.HOME_AREAS) {
    const html = ctx.homeCard(a)
    assert.match(html, /^<button type="button" class="welcome-card"/, a.id)
    if (a.id === "besprechung") { assert.match(html, /data-home-meeting/); continue }
    assert.match(html, new RegExp(`data-go="${a.id}"`))
    assert.match(pane, new RegExp(`'${a.id}'`), a.id)
  }
  assert.match(js, /on\('data-home-meeting', function \(\) \{ meetingOpen\(\); \}\)/)
  assert.match(read("besprechung.js"), /item\.onclick = function \(ev\) \{ if \(!ev\.target\.closest\('#meeting-stop'\)\) meetingOpen\(\); \};/)
  // a later area (Übersetzungen, Besprechung …) draws the start page anew
  assert.match(js, /drawHome\.sig !== homeSig\(\)/)
})

test("the cards speak to the person: short, no numbers, no names of models or providers", () => {
  const { ctx } = homeCtx()
  for (const a of ctx.HOME_AREAS) {
    assert.ok(a.text.length <= 80, a.text)
    assert.doesNotMatch(a.text, /\d|Modell|Plugin|Server|Router|API|opencode|Rhapsody|Canto|Claude|cortecs/i, a.text)
    assert.doesNotMatch(a.text, /\bSie\b|\bIhr|\bIhnen\b/, a.text)
  }
})

test("the cards' styles use the theme's tokens only", () => {
  const css = read("app.css")
  const rules = [...css.matchAll(/\.welcome-(?:card|hints)[^{]*\{([^}]*)\}/g)].map((m) => m[1]).join("\n")
  assert.ok(rules.length > 0)
  assert.doesNotMatch(rules, /#[0-9a-f]{3,8}\b|rgba?\(|hsla?\(/i)
  for (const t of ["--card", "--line", "--r-card", "--shadow"]) assert.match(rules, new RegExp(`var\\(${t}\\)`))
})

test("the name at the top leads to the start page", () => {
  const html = fs.readFileSync(new URL("../setup/ui/index.html", import.meta.url), "utf8")
  const js = fs.readFileSync(new URL("../setup/ui/app.js", import.meta.url), "utf8")
  assert.match(html, /<div class="brand" id="brand" role="link" tabindex="0" title="Startseite"/)
  assert.match(js, /b\.onclick = function \(\) \{ go\(\{ kind: 'home' \}\); \};/)
  assert.match(js, /ev\.key === 'Enter' \|\| ev\.key === ' '/)
})

test("a click into the chat frame closes a menu of the window", () => {
  const app = fs.readFileSync(new URL("../setup/ui/app.js", import.meta.url), "utf8")
  const cv = fs.readFileSync(new URL("../setup/ui/chatview.js", import.meta.url), "utf8")
  assert.match(cv, /addEventListener\('mousedown', function \(\) \{ post\(\{ brain: 'pointer' \}\); \}, true\)/)
  assert.match(app, /ev\.data\.brain === 'pointer'\) \{\n    closePopup\(\);/)
  assert.doesNotMatch(app, /window\.addEventListener\('blur'/)
})

test("an update on its way shows a strip in every view, also one the service brings in on its own", () => {
  const app = fs.readFileSync(new URL("../setup/ui/app.js", import.meta.url), "utf8")
  const html = fs.readFileSync(new URL("../setup/ui/index.html", import.meta.url), "utf8")
  assert.match(html, /id="upd-strip" role="status" aria-live="polite"/)
  assert.match(app, /function render\(\) \{\n  var s = state\.status;\n  if \(!s\) return;\n  drawFoot\(\);\n  updStrip\(\);/)
  assert.match(app, /st === 'updating'\) html = .*Update wird geladen und eingespielt/)
  assert.match(app, /state\.updAsked = Date\.now\(\); updStrip\(\);/)
  assert.doesNotMatch(app, /toast\(force \|\| !box \? 'Das Update wird eingespielt\.'/)
})

test("while an update is brought in, the state beside the name shows the new one already", () => {
  const app = fs.readFileSync(new URL("../setup/ui/app.js", import.meta.url), "utf8")
  assert.match(app, /a\.state !== 'updating' && a\.state !== 'restarting'/)
  // both halves: also while the service hands over to its new version (not »running« then)
  assert.match(app, /function updInProgress\(s\) \{\n  var a = s && s\.agent;/)
  assert.match(app, /Update wird abgeschlossen/)
  assert.match(app, /var coming = updInProgress\(s\) && s\.manifest && s\.manifest\.serial > s\.applied \? s\.manifest\.serial : 0;/)
  assert.match(app, /'Stand ' \+ \(coming \|\| s\.applied\)/)
})

test("a finished update shows its new state at once, before the status is collected anew", () => {
  const app = fs.readFileSync(new URL("../setup/ui/app.js", import.meta.url), "utf8")
  assert.match(app, /\(ag\.state === 'current' \|\| ag\.state === 'updated'\) && ag\.serial > s\.applied\) coming = ag\.serial;/)
})
