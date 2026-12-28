// The Markdown of the app's own chat view (setup/ui/chatmd.js): safe, and the boundary for streaming.
import test from "node:test"
import assert from "node:assert/strict"
import fs from "node:fs"
import vm from "node:vm"

const ctx = { window: {} }
vm.runInNewContext(fs.readFileSync(new URL("../setup/ui/chatmd.js", import.meta.url), "utf8"), ctx)
const md = ctx.window.brainMarkdown

test("nothing of the model's text becomes markup or a live link", () => {
  const html = md.render('<script>alert(1)</script> <img src=x onerror=alert(1)> [x](javascript:alert(1)) "q"')
  assert.ok(!html.includes("<script"))
  assert.ok(!html.includes("<img"))
  assert.ok(!/\shref="javascript/i.test(html))
  assert.match(html, /data-href="javascript:/) // chatview.js refuses it on a click
})

test("headings, emphasis, code, lists, tables, quotes", () => {
  const html = md.render("# T\n\n**f** *k* `a|b` snake_case_name\n\n- a\n- b\n  - c\n\n3. x\n4. y\n\n| A | B |\n|---|--:|\n| 1 | `x|y` |\n\n> z\n\n- [x] done")
  for (const s of ["<h1>T</h1>", "<strong>f</strong>", "<em>k</em>", "<code>a|b</code>", "snake_case_name", "<ul><li>a</li><li>b<ul><li>c</li></ul></li></ul>",
    '<ol start="3">', '<th style="text-align:right">B</th>', "<code>x|y</code>", "<blockquote>", 'type="checkbox" disabled checked'])
    assert.ok(html.includes(s), s + " in " + html)
})

test("a code block keeps its text; brain-ansicht becomes a place for a view", () => {
  assert.match(md.render("```python\nprint('<x>')\n```"), /<code class="language-python">print\(&#39;&lt;x&gt;&#39;\)|<code class="language-python">print\('&lt;x&gt;'\)/)
  const v = md.render('```brain-ansicht\n{"a":1}\n```')
  assert.match(v, /class="cv-bv" data-closed="1" data-text="\{&quot;a&quot;:1\}"/)
  assert.match(md.render("```brain-ansicht\n{\"a\":"), /data-closed=""/)
})

test("links: addresses and paths go into data-href", () => {
  const html = md.render("siehe https://example.com/a. und [Bericht](/Users/a/B.docx) und <mailto:x@y.de>")
  assert.ok(html.includes('data-href="https://example.com/a"'))
  assert.ok(html.includes('data-href="/Users/a/B.docx"'))
  assert.ok(html.includes('data-href="mailto:x@y.de"'))
  // spaces and brackets in pairs (a second attachment, Beta 252), angle brackets, a title
  const files = md.render("[kunden-test (2).csv](C:/Users/admin/Brain Agent/Chats/2026-12-21 13.02.13/Anhänge/kunden-test (2).csv) und " +
    "[B](</Users/a/Mein Ordner/B.docx>) und [C](/x/c.pdf \"Titel\").")
  assert.ok(files.includes('data-href="C:/Users/admin/Brain Agent/Chats/2026-12-21 13.02.13/Anhänge/kunden-test (2).csv" title=') && files.includes('>kunden-test (2).csv</a> und'), files)
  assert.ok(files.includes('data-href="/Users/a/Mein Ordner/B.docx"') && files.includes('data-href="/x/c.pdf"'), files)
  assert.ok(!files.includes(".csv.csv"), files)
})

test("safeBoundary: after a finished block, never inside code or between list items", () => {
  assert.equal(md.safeBoundary("abc\n\ndef"), 5)
  assert.equal(md.safeBoundary("```\nx\n\ny"), 0)
  assert.equal(md.safeBoundary("- a\n\n- b\n"), 0)
  assert.equal(md.safeBoundary("```\nx\n```\nmehr"), 10)
  // drawing piece by piece gives the same as drawing at once for whole blocks
  const text = "# A\n\nEins\n\n| a | b |\n|---|---|\n| 1 | 2 |\n\nZwei"
  const b = md.safeBoundary(text)
  assert.equal(md.render(text.slice(0, b)) + md.render(text.slice(b)), md.render(text))
})

test("a link text with a bracketed tag (»[ABN-MK]«, »[EXTERN]«) stays a link", () => {
  const id = "0123456789ABCDEF".repeat(9).slice(0, 140)
  const html = md.render("- 09:00–10:30: [Kreditausschuss Quartal [ABN-MK]](brain-mail:termin/" + id + ") – Raum Kranich")
  assert.match(html, /<a href="#" class="cv-link" data-href="brain-mail:termin\/[0-9A-F]{140}"/)
  assert.match(html, />Kreditausschuss Quartal \[ABN-MK\]<\/a>/)
  assert.match(html, /– Raum Kranich/)
})

test("under »Quellen« our own working files are left out, elsewhere they stand (Beta 306)", () => {
  const own = "- [gremium.json](/w/Chats/2026-12-25 15.48.22/.opencode/work/tiefe/gremium.json)"
  const said = "Einschätzung.\n\n## Quellen\n\n- Vertrag.pdf, S. 2\n" + own + "\n- Helper-Ergebnisse: `teil-1.json`\n- [EZB](https://ecb.europa.eu)\n\nEnde."
  const html = md.render(said)
  assert.ok(!html.includes("gremium.json") && !html.includes("teil-1.json"), html)
  assert.ok(html.includes("Vertrag.pdf") && html.includes("EZB") && html.includes("Ende."))
  // nothing else there: the heading goes as well, as a bold line too
  for (const head of ["## Quellen", "**Quellen:**", "Quellen"]) {
    const only = md.render("Text.\n\n" + head + "\n\n" + own + "\n\nEnde.")
    assert.equal(only, "<p>Text.</p><p>Ende.</p>", head)
  }
  // a line with a real source beside it stays; so does the file outside »Quellen«
  assert.ok(md.render("## Quellen\n- Bericht.pdf (über .opencode/work/tiefe/teil-1.json)").includes("teil-1.json"))
  assert.ok(md.render("## Dateien\n" + own).includes("gremium.json"))
  assert.ok(md.render("## Quellen\n- a.pdf\n\n## Dateien\n" + own).includes("gremium.json"))
  assert.ok(md.render("## Quellen\n- kunden.json").includes("kunden.json"))
  assert.ok(md.render("## Quellen\n- Abfrage H010DTA.WF").includes("H010DTA"))
})

test("citations: a small number in place of »[Quelle: …]«, safe, in tables and on their own line, not in code; one still being written stays hidden", () => {
  const cite = '[Quelle: a.pdf, S. 2 — "x | y <b> *z*"]'
  const html = md.render("Satz " + cite + ".\n\n| A | Q |\n|---|---|\n| 1 | " + cite + " |\n\nZeile\n" + cite)
  assert.equal(html.match(/<span role="button" tabindex="0" class="cv-cite"/g).length, 3)
  assert.match(html, /Satz<span[^>]*data-name="a.pdf" data-ort="S. 2" data-adresse="" data-zitat="x \| y &lt;b&gt; \*z\*"[^>]*><\/span>\./)
  assert.match(html, /<p>Zeile<span/)
  assert.ok(!/<b>|\[Quelle/.test(html))
  assert.match(md.render("```\n" + cite + "\n```"), /\[Quelle: a\.pdf/)
  assert.equal(md.render('Satz [Quelle: a.pdf — "halb', true), "<p>Satz</p>")
  assert.match(md.render('Satz [Quelle: a.pdf — "halb'), /\[Quelle: a\.pdf/)
  // without »Quelle:« (Canto), and with a link behind it; an ordinary link and other brackets stay
  assert.match(md.render('Satz [vertrag.docx, S. 17 — "darf 80 % nicht"].'), /<p>Satz<span[^>]*data-name="vertrag.docx" data-ort="S. 17"/)
  assert.match(md.render('Satz [Quelle: EZB — "auf 2,75 %"](https://ecb.europa.eu/x).'), /data-adresse="https:\/\/ecb.europa.eu\/x"[^>]*><\/span>\.<\/p>/)
  assert.ok(!/cv-cite/.test(md.render('[bericht.pdf](/a/bericht.pdf), [plan.xlsx – neu](/a/plan.xlsx), [1] und [x]')))
  assert.match(md.render("Satz [Quel", true), /^<p>Satz<\/p>$/)
})

test("several sources in one citation: one number each, as the check splits them (src/belege.js)", () => {
  const names = (t) => [...md.render(t).matchAll(/data-name="([^"]*)" data-ort="([^"]*)" data-adresse="([^"]*)"/g)].map((m) => m.slice(1))
  assert.deepEqual(names("Er ist hoch [Quelle: Britannica – Berg, https://b.com/x; ebenso GeoSphere, https://g.at/alpen.html]."), [["Britannica – Berg", "", "https://b.com/x"], ["GeoSphere", "", "https://g.at/alpen.html"]])
  assert.deepEqual(names("x [Quelle: A, https://a.at/x, B, https://b.at/y]"), [["A", "", "https://a.at/x"], ["B", "", "https://b.at/y"]])
  assert.deepEqual(names("x [Quelle: a.pdf, S. 2; b.docx, § 3]"), [["a.pdf", "S. 2", ""], ["b.docx", "§ 3", ""]])
  assert.deepEqual(names("x [Quelle: a.pdf, S. 2; S. 4]"), [["a.pdf", "S. 2; S. 4", ""]])
})

test("Beta 319: a bold address keeps its marks out of the link; the app's own hints are no source", () => {
  assert.match(md.render("Die Seite **https://wpbsvr09/** ist gesperrt."), /<strong><a [^>]*data-href="https:\/\/wpbsvr09\/"[^>]*>https:\/\/wpbsvr09\/<\/a><\/strong> ist/)
  assert.match(md.render("**[Name](https://a.at)** und **`code`**"), /^<p><strong><a [^>]*>Name<\/a><\/strong> und <strong><code>code<\/code><\/strong><\/p>$/)
  assert.match(md.render("**Satz [Quelle: b.pdf, S. 2]** Rest"), /^<p><strong>Satz<span [^>]*data-name="b\.pdf"[^>]*><\/span><\/strong> Rest<\/p>$/)
  assert.match(md.render("Satz **[Quelle: b.pdf, S. 2]** Rest"), /^<p>Satz<span [^>]*><\/span> Rest<\/p>$/)
  assert.match(md.render("https://a.at/**/glob"), /data-href="https:\/\/a\.at\/\*\*\/glob"/)
  assert.equal(md.render("Der Ordner ist nicht mehr freigegeben [Quelle: Systemhinweis zu den Ordnerfreigaben]."), "<p>Der Ordner ist nicht mehr freigegeben.</p>")
  assert.match(md.render("Laut Handbuch [Quelle: Systemhandbuch.pdf, S. 2]."), /data-name="Systemhandbuch\.pdf"/)
})
