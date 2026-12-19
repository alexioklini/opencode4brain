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
  assert.match(home, /Automationen/)
  assert.match(home, /Agenten/)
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
