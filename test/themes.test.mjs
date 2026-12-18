// Themes of Brain Agent (setup/ui/themes.css, themes.json, docs/plan-themes.md): colours and fonts
// only as tokens. A fixed colour or font outside themes.css fails here – a new element of the
// interface has to look right in every theme, light and dark.
import assert from "node:assert/strict"
import { readFileSync, readdirSync } from "node:fs"
import test from "node:test"

const UI = new URL("../setup/ui/", import.meta.url)
const read = (name) => readFileSync(new URL(name, UI), "utf8")
// embed.js/embed.css: only for opencode's own web interface before 2.6 (they set opencode's own
// variables), not themed.
const SKIP = new Set(["themes.css", "embed.css", "embed.js"])
const files = readdirSync(UI).filter((f) => /\.(css|js|html)$/.test(f) && !SKIP.has(f))

const COLOR = /#[0-9a-fA-F]{3,8}\b|\b(?:rgba?|hsla?|hwb|lab|lch|oklch|oklab)\(/
const NAMED = /\b(?:white|black|red|green|blue|gray|grey|silver|orange|yellow|purple|navy|teal|maroon|olive|lime|aqua|fuchsia)\b/
const FAMILY = /(?:sans-serif|\bserif\b|monospace|system-ui|-apple-system|BlinkMacSystemFont|Georgia|Menlo|Consolas|Arial|Helvetica|Times|"[^"]+")/

// what does not count: comments, pictures given inline (url(data:…)) and masks (only their shape matters)
function strip(text) {
  return text
    .replace(/\/\*[\s\S]*?\*\//g, (m) => m.replace(/[^\n]/g, " "))
    .replace(/@font-face\s*\{[^}]*\}/g, "")
    .replace(/url\('data:[^']*'\)|url\("data:[^"]*"\)|url\(data:[^)]*\)/g, "url()")
    .replace(/(?:-webkit-)?mask-image\s*:[^;}]*/g, "")
}

function problems(name) {
  const out = []
  const text = strip(read(name))
  text.split("\n").forEach((line, i) => {
    if (/theme-ok/.test(read(name).split("\n")[i] || "")) return
    const at = `${name}:${i + 1}: ${line.trim().slice(0, 140)}`
    if (COLOR.test(line)) out.push("colour " + at)
    // CSS (also inline style in JS/HTML strings): a colour name as a value, a font family not as token
    for (const m of line.matchAll(/(?:^|[\s{;"'])((?:background|color|border(?:-[a-z]+)*|outline|fill|stroke|box-shadow|text-decoration-color|caret-color)\s*:\s*[^;}"']*)/g)) {
      if (NAMED.test(m[1].replace(/var\([^)]*\)/g, ""))) out.push("colour name " + at)
    }
    for (const m of line.matchAll(/font(?:-family)?\s*:\s*([^;}]*)/g)) {
      if (FAMILY.test(m[1].replace(/var\([^)]*\)/g, ""))) out.push("font " + at)
    }
  })
  return out
}

test("no fixed colour or font outside themes.css", () => {
  const all = files.flatMap(problems)
  assert.deepEqual(all, [], "put the value into themes.css as a token and use var(--…):\n" + all.join("\n"))
})

test("the check finds what it should", () => {
  const probe = (css) => {
    const out = []
    strip(css).split("\n").forEach((line) => {
      if (COLOR.test(line)) out.push("c")
      for (const m of line.matchAll(/font(?:-family)?\s*:\s*([^;}]*)/g)) if (FAMILY.test(m[1].replace(/var\([^)]*\)/g, ""))) out.push("f")
    })
    return out.join("")
  }
  assert.equal(probe(".a { color: #fff; }"), "c")
  assert.equal(probe(".a { box-shadow: 0 1px 2px rgba(0,0,0,.1); }"), "c")
  assert.equal(probe('.a { font: 14px/1.4 Georgia, serif; }'), "f")
  assert.equal(probe(".a { font: 14px/1.4 var(--font); color: var(--text); }"), "")
  assert.equal(probe(".a { --m: url('data:image/svg+xml;utf8,<svg stroke=\"black\" fill=\"#000\"/>'); }"), "")
  assert.equal(probe("/* #fff */ .a { font: inherit; }"), "")
})

// the token blocks: [data-theme="x"] (light and the rest) and [data-theme="x"][data-scheme="dark"]
function blocks() {
  const css = read("themes.css").replace(/\/\*[\s\S]*?\*\//g, "")
  const out = {}
  for (const m of css.matchAll(/([^{}]+)\{([^{}]*)\}/g)) {
    const sel = m[1].trim(), body = m[2]
    const vars = new Set([...body.matchAll(/(--[a-z0-9-]+)\s*:/g)].map((x) => x[1]))
    for (const s of sel.split(",").map((x) => x.trim())) {
      const t = /\[data-theme="([a-z0-9-]+)"\](\[data-scheme="dark"\])?$/.exec(s)
      if (t) out[t[1] + (t[2] ? ":dark" : ":light")] = vars
    }
  }
  return out
}

test("every theme of the list has a light and a dark block with all colour tokens of »brain«", () => {
  const list = JSON.parse(read("themes.json"))
  assert.equal(list[0].id, "brain", "brain comes first (the default)")
  assert.equal(new Set(list.map((t) => t.id)).size, list.length, "ids twice")
  const b = blocks()
  const want = { light: b["brain:light"], dark: b["brain:dark"] }
  assert.ok(want.light && want.light.has("--bg") && want.dark && want.dark.has("--bg"), "brain blocks not found")
  for (const t of list) {
    assert.match(t.id, /^[a-z0-9-]{1,40}$/)
    assert.ok(t.name && !/claude|chatgpt|openai|copilot|microsoft|lumo|proton|anthropic/i.test(t.name), `neutral name: ${t.name}`)
    for (const mode of ["light", "dark"]) {
      const got = b[`${t.id}:${mode}`]
      assert.ok(got, `${t.id}: no ${mode} block in themes.css`)
      const missing = [...want[mode]].filter((v) => !got.has(v))
      assert.deepEqual(missing, [], `${t.id} ${mode}: tokens missing`)
    }
  }
  for (const key of Object.keys(b)) assert.ok(list.some((t) => key.startsWith(t.id + ":")), `${key}: block without entry in themes.json`)
})

test("window and chat view load themes.css before their own styles and carry data-theme", () => {
  for (const [page, own] of [["index.html", "app.css"], ["chatview.html", "chatview.css"]]) {
    const html = read(page)
    assert.match(html, /<html[^>]* data-theme="\{\{LOOK\}\}"/)
    const t = html.indexOf("themes.css"), o = html.indexOf(own)
    assert.ok(t > 0 && t < o, `${page}: themes.css before ${own}`)
  }
})
