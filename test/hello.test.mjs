// The greeting of an empty chat (setup/ui/hello.js, chatview.js): time of day, first name or none,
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
  const css = read("chatview.css")
  const frames = [...css.matchAll(/@keyframes (ha-[a-z-]+) \{(.*)\}\s*$/gm)]
  assert.ok(frames.length >= 8)
  for (const [, name, body] of frames) {
    const props = [...body.matchAll(/([a-z-]+)\s*:/g)].map((m) => m[1])
    assert.deepEqual(props.filter((p) => p !== "transform" && p !== "opacity"), [], name)
  }
  for (const m of css.matchAll(/animation: ha-[a-z-]+ ([\d.]+)s/g)) {
    assert.ok(+m[1] >= 6 && +m[1] <= 24, `too fast or slow: ${m[0]}`)
  }
  assert.match(css, /@media \(prefers-reduced-motion: reduce\) \{[^}]*\.cv-hello-art svg \*[^}]*animation: none/)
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
