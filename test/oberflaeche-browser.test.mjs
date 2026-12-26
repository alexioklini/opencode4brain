// What only shows as drawn (findings of the acceptance, Beta 282): a table's text column keeps room
// beside a long one, the page »Skills« shows its whole list. Browser as in projekte-browser.test.mjs.
import assert from "node:assert/strict"
import fs from "node:fs"
import test from "node:test"
import { fileURLToPath } from "node:url"

const at = (p) => fileURLToPath(new URL(p, import.meta.url))
const own = at("../tools/themes/node_modules/playwright-core/index.mjs")
const where = process.env.PLAYWRIGHT_CORE || (fs.existsSync(own) ? own : "")
const CHROME = process.env.CHROME || "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"

async function browsers() {
  if (!where) return []
  const pw = await import(where)
  const out = []
  if (fs.existsSync(CHROME)) out.push(await pw.chromium.launch({ executablePath: CHROME }).catch(() => null))
  out.push(await pw.webkit.launch().catch(() => null)) // the Mac's window is WebKit
  return out.filter(Boolean)
}
const shot = (page, name) => process.env.PROJEKTE_BILDER && page.screenshot({ path: `${process.env.PROJEKTE_BILDER}/${name}.png` })

test("a view's table in the chat: »Frage« beside a long »Befund« is readable, no word is cut", async (t) => {
  const list = await browsers()
  if (!list.length) return t.skip("no browser")
  const ui = "../ansichten/skills/brain-ansichten/ui/"
  const long = "Umsatz: Im dritten Quartal stieg der Umsatz auf 4,35 Mio. Euro, nach 3,90 Mio. Euro im Vorjahresquartal (quartalsbericht.pdf, S. 2). ".repeat(4)
  const board = { board: 1, title: "T", data: { teil: { columns: { nr: "number", frage: "text", befund: "text", stand: "tone" }, rows: [
    { nr: 1, frage: "Welche Angaben macht quartalsbericht.pdf zu Umsatz, Zinsergebnis und Ausblick?", befund: long, stand: "ok" }] } },
    layout: [{ type: "section", title: "Teilfragen", children: [{ type: "table", data: "teil", columns: ["nr", "frage", "befund", "stand"] }] }] }
  for (const b of list) try {
    const page = await b.newPage({ viewport: { width: 760, height: 700 } })
    // the chat's text breaks anywhere (chatview.css); the view is drawn inside it
    await page.setContent('<style>body{font:15px sans-serif}#h{overflow-wrap:anywhere;width:680px}</style><style>' + fs.readFileSync(at(ui + "board.css"), "utf8") + '</style><div id="h"></div>')
    await page.addScriptTag({ content: fs.readFileSync(at(ui + "board.js"), "utf8") })
    await page.evaluate((x) => window.drawBoard(document.getElementById("h"), x, {}), board)
    const w = await page.evaluate(() => ({ cells: [...document.querySelectorAll("tbody tr:first-child td")].map((x) => x.getBoundingClientRect().width),
      over: document.querySelector(".bb-scroll").scrollWidth - document.querySelector(".bb-scroll").clientWidth }))
    await shot(page, "teilfragen")
    assert.ok(w.cells[1] >= 130, "»Frage« " + w.cells[1])
    assert.ok(w.cells[2] > w.cells[1], "»Befund« stays the wider one")
    assert.ok(w.over <= 1, "no sideways scrolling: " + w.over)
  } finally { await b.close() }
})

test("the page »Skills«: 13 entries fit on a 900 pt screen; the search finds by name", async (t) => {
  const [b, ...rest] = await browsers()
  for (const x of rest) await x.close()
  if (!b) return t.skip("no browser")
  const { start } = await import("../tools/themes/server.mjs")
  const srv = await start(at("../setup/ui"))
  try {
    const names = ["Agenten", "Ansichten", "Belege gründlich prüfen", "Dokumente gestalten", "Erklären", "Expertengremium", "Infografik", "Mail und Kalender", "Office-Dateien", "Recherche", "Tiefenrecherche", "Übersetzen", "Wissen"]
    srv.set({ skills: names })
    const page = await b.newPage({ viewport: { width: 1400, height: 730 } })
    await page.goto(`http://127.0.0.1:${srv.port}/`)
    // in the settings, not in the left list (operator, 26.12.2026)
    await page.waitForSelector("[data-chat]")
    assert.equal(await page.locator('#side-list [data-go="skills"], #side-list [data-go="connectors"]').count(), 0)
    await page.click('#side-foot [data-go="settings"]')
    await page.click('#main [data-go="skills"]')
    await page.waitForSelector("[data-fopen]")
    await shot(page, "skills")
    const last = await page.$$eval(".f-list .list-row", (x) => [x.length, x.at(-1).getBoundingClientRect().bottom, innerHeight])
    assert.equal(last[0], 13)
    assert.ok(last[1] <= last[2], "the last one ends at " + last[1])
    await page.fill("#f-q", "tiefen")
    assert.deepEqual(await page.$$eval(".f-list b", (x) => x.map((e) => e.textContent)), ["Tiefenrecherche"])
    assert.equal(await page.evaluate(() => document.activeElement.id), "f-q")
    assert.ok(await page.locator('#side-foot [data-go="settings"].on').count(), "»Einstellungen« stays marked")
    await page.click('#main .back')
    assert.equal(await page.evaluate(() => state.view.kind), "settings")
    assert.equal(await page.locator("#faeh-card .list-row").count(), 2)
  } finally { srv.close(); await b.close() }
})

test("admin page: the channel is switched only after a question", async (t) => {
  const [b, ...rest] = await browsers()
  for (const x of rest) await x.close()
  if (!b) return t.skip("no browser")
  const { start } = await import("../tools/themes/server.mjs")
  const srv = await start(at("../setup/ui"))
  try {
    const page = await b.newPage({ viewport: { width: 1360, height: 900 } })
    await page.goto(`http://127.0.0.1:${srv.port}/`)
    await page.waitForSelector("[data-chat]")
    await page.evaluate(() => { 
      const v = { installed: "1", want: "1" }   // what the stand-in's status leaves out
      state.status = new Proxy(state.status, { get: (o, k) => (o[k] !== undefined ? o[k] : k === "desktop" || k === "setup" || k === "app" || k === "program" ? v : undefined) })
      state.admin = "x"; state.adminUntil = Date.now() + 9e5; go({ kind: "admin" })
    })
    await page.waitForSelector("#channel-seg")
    assert.equal(await page.textContent("#channel-seg .on"), "Beta")
    await page.locator("#channel-seg").scrollIntoViewIfNeeded()
    await shot(page, "kanal")
    await page.click('[data-channel="stable"]')
    await shot(page, "kanal-frage")
    assert.equal(srv.saved().posts.filter((p) => p.k === "run").length, 0)
    await page.click("#ch-ok")
    await page.waitForSelector("#op-log")
    await page.waitForTimeout(300)
    assert.deepEqual(srv.saved().posts.filter((p) => p.k === "run").map((p) => p.body), [{ op: "channel", channel: "stable" }])
  } finally { srv.close(); await b.close() }
})

test("the page »Neuigkeiten«: what is new with its picture, fixes as a list; a picture this version lacks is left out", async (t) => {
  const [b, ...rest] = await browsers()
  for (const x of rest) await x.close()
  if (!b) return t.skip("no browser")
  const { start } = await import("../tools/themes/server.mjs")
  const srv = await start(at("../setup/ui"))
  try {
    const page = await b.newPage({ viewport: { width: 1180, height: 900 } })
    const neu = (titel, bild) => ({ titel, text: "Text", art: "neu", bild, bildtext: "Bild" })
    await page.route("**/api/neuigkeiten", (r) => r.fulfill({ json: { kommt: 0, bis: 2, eintraege: [], versionen: [{ version: 12, von: 2, bis: 2, datum: "2026-12-23", highlights: ["Projekte <i>sind</i> da"], eintraege: [
      { beta: 2, datum: "2026-12-23", titel: "Neu", punkte: [neu("Projekte", "projekte.webp"), neu("Später", "gibt-es-nicht.webp"), neu("Fremd", "../app.js"), { titel: "Updates", text: "kommen <b>an</b>" },
        { titel: "Besser", text: "mit Bild", bild: "belege.webp", bildtext: "Was <i>man</i> sieht", schritte: ["Öffnen", "Klicken"], beispiel: "Zeig mir <b>das</b>" }] }] },
      { version: 11, von: 1, bis: 1, datum: "2026-12-22", highlights: ["Klein"], eintraege: [{ beta: 1, datum: "2026-12-22", titel: "Alt", punkte: [{ titel: "Kleines", text: "behoben" }] }] }] } }))
    await page.goto(`http://127.0.0.1:${srv.port}/`)
    await page.waitForSelector("[data-chat]")
    await page.evaluate(() => go({ kind: "neuigkeiten" }))
    await page.waitForFunction(() => document.querySelectorAll(".news-pic").length === 2 && document.querySelector(".news-pic").naturalWidth > 0)
    assert.deepEqual(await page.$$eval(".news-list", (x) => x.map((e) => e.textContent)), ["Updates: kommen <b>an</b>", "Kleines: behoben"])
    // an improvement with a picture: a card, what the picture shows, the steps and a sentence to try
    assert.deepEqual(await page.$$eval(".news-big", (x) => { const e = x.at(-1); return [e.querySelector(".pill").textContent, e.querySelector("figcaption").textContent, [...e.querySelectorAll("li")].map((l) => l.textContent).join("|"), e.querySelector("blockquote").textContent] }),
      ["Verbessert", "Was <i>man</i> sieht", "Öffnen|Klicken", "Zeig mir <b>das</b>"])
    // by version: highlights first, each feature on its own card, older versions folded
    assert.deepEqual(await page.$$eval(".news-version", (x) => x.map((e) => [e.querySelector("h2").textContent, e.querySelector(".news-high li").textContent, e.querySelectorAll(".news-big").length, e.querySelector("details").open])),
      [["Version 12", "Projekte <i>sind</i> da", 4, true], ["Version 11", "Klein", 0, false]])
  } finally { srv.close(); await b.close() }
})

test("printed: no header and footer of the browser, and no token in the address meanwhile (win-test, Beta 307)", async (t) => {
  const [b, ...rest] = await browsers()
  for (const x of rest) await x.close()
  if (!b) return t.skip("no browser")
  const { start } = await import("../tools/themes/server.mjs")
  const srv = await start(at("../setup/ui"))
  try {
    const page = await b.newPage({ viewport: { width: 1180, height: 900 } })
    await page.goto(`http://127.0.0.1:${srv.port}/?t=geheim0815`)
    await page.waitForSelector("[data-chat]")
    // what a web view does around its print
    const seen = await page.evaluate(() => { const out = []; dispatchEvent(new Event("beforeprint")); out.push(location.search); dispatchEvent(new Event("afterprint")); out.push(location.search); return out })
    assert.deepEqual(seen, ["", "?t=geheim0815"])
    // the six margin boxes are what makes Chromium leave out its own
    const css = await page.evaluate(() => [...document.styleSheets].flatMap((s) => { try { return [...s.cssRules].map((r) => r.cssText) } catch { return [] } }).join("\n"))
    for (const corner of ["top-left", "top-center", "top-right", "bottom-left", "bottom-center", "bottom-right"]) assert.ok(css.includes("@" + corner), corner)
  } finally { srv.close(); await b.close() }
})

test("printed: the cards of a view stand in a block, not in a flex column that WebKit cuts through (mac-test, Beta 308)", async (t) => {
  const all = await browsers()
  if (!all.length) return t.skip("no browser")
  const { start } = await import("../tools/themes/server.mjs")
  const srv = await start(at("../setup/ui"))
  try {
    for (const b of all) {
      const page = await b.newPage()
      await page.goto(`http://127.0.0.1:${srv.port}/`)
      await page.waitForSelector("[data-chat]")
      const css = (await import("node:fs")).readFileSync(at("../ansichten/skills/brain-ansichten/ui/board.css"), "utf8")
      await page.addStyleTag({ content: css }) // comes after app.css, as in the window
      const look = () => page.evaluate(() => {
        const h = document.createElement("div")
        h.innerHTML = '<div class="bb"><div class="bb-row"><div class="bb-card"></div></div><div class="bb-stack"></div><div class="bb-row"><div class="bb-card bb-table"></div></div></div>'
        document.body.append(h)
        const s = (q, k, n = 0) => getComputedStyle(h.querySelectorAll(q)[n])[k]
        const out = [s(".bb", "display"), s(".bb-stack", "display"), s(".bb-stack", "marginTop"), s(".bb-row", "breakInside"), s(".bb-row", "breakInside", 1)]
        h.remove()
        return out
      })
      assert.deepEqual(await look(), ["flex", "flex", "0px", "auto", "auto"])
      await page.emulateMedia({ media: "print" })
      assert.deepEqual(await look(), ["block", "block", "12px", "avoid", "auto"], "a row with a long table may break")
      // no transparency inside a gradient: a PDF of the Mac showed the slider's scale as a black bar and an area as a solid one
      const paint = () => page.evaluate(() => {
        const h = document.createElement("div")
        h.innerHTML = '<div class="bb"><input type="range" class="bb-range-in"><svg><path class="bb-area" d="M0,0L9,9L0,9Z" style="fill:url(#x);--bb-c:rgb(1, 2, 3)"></path></svg></div>'
        document.body.append(h)
        const p = getComputedStyle(h.querySelector("path")), out = [getComputedStyle(h.querySelector("input")).backgroundImage, p.fill, p.fillOpacity]
        h.remove()
        return out
      })
      const [scale, fill, see] = await paint()
      assert.match(scale, /^repeating-linear-gradient/)
      assert.doesNotMatch(scale, /transparent|rgba\(|\/ 0/, "opaque colours only")
      assert.deepEqual([fill, see], ["rgb(1, 2, 3)", "0.16"])
      await page.emulateMedia({ media: "screen" })
      const [onScreen, grad] = await paint()
      const foot = () => page.evaluate(() => {
        const h = document.createElement("div")
        h.innerHTML = '<div class="bb"><table class="bb-t"><tbody><tr><td>1</td></tr></tbody><tfoot><tr><td>Summe</td></tr></tfoot></table></div>'
        document.body.append(h)
        const out = getComputedStyle(h.querySelector("tfoot")).display
        h.remove()
        return out
      })
      assert.equal(await foot(), "table-footer-group")
      await page.emulateMedia({ media: "print" })
      assert.equal(await foot(), "table-row-group", "the sum stands once, not on every page")
      assert.match(onScreen, /transparent|rgba\(|\/ 0/)
      assert.match(grad, /url\(/, "the window keeps the soft gradient")
    }
  } finally { srv.close(); for (const b of all) await b.close() }
})

test("the start page: go on with a chat, start one in a project or a folder, a new project (operator, 26.12.2026)", async (t) => {
  const all = await browsers()
  if (!all.length) return t.skip("no browser")
  const { start } = await import("../tools/themes/server.mjs")
  const srv = await start(at("../setup/ui"))
  const five = ["Kreditabteilung", "Quartalsbericht", "Vorstand", "Revision", "Marketing <b>"].map((name, i) => ({ id: "p" + (i + 1), name, ordner: i === 2 ? "/Users/x/Projekte/Kredite" : "" }))
  const pro = (projekte) => ({ projekte, standard: "p1", chats: { ses_a1: "p2", ses_a2: "p1", ses_a4: "p3" } })
  try {
    for (const b of all) {
      srv.set({ projekte: pro(five), weg: [] })
      const page = await b.newPage({ viewport: { width: 1180, height: 760 } }), started = [], errors = []
      page.on("pageerror", (e) => errors.push(e.message))
      await page.route("**/api/chat/new", (r) => { started.push(r.request().postDataJSON()); return r.fulfill({ status: 500, json: { error: "nur gezählt" } }) })
      await page.goto(`http://127.0.0.1:${srv.port}/`)
      await page.waitForSelector("[data-home-chat]")
      const attr = (a) => page.locator(`[${a}]`).evaluateAll((l, a) => l.map((e) => e.getAttribute(a)), a)
      assert.deepEqual(await attr("data-home-chat"), ["ses_a1", "ses_a2", "ses_a3", "ses_a4"], "used last first")
      assert.deepEqual(await attr("data-home-pro"), ["p1", "p2", "p3"], "the default project, then those used last")
      assert.equal(await page.locator(".welcome-card").count(), 0)
      const low = await page.locator("[data-home-newpro]").boundingBox()
      assert.ok(low.y + low.height <= 760, "all in sight without scrolling")
      const click = async (sel) => { const n = started.length; await page.locator(sel).first().click(); for (let i = 0; i < 40 && started.length === n; i++) await page.waitForTimeout(50); await page.waitForTimeout(100); return started[n] }
      assert.equal((await click('[data-home-pro="p2"]')).project, "p2")
      await page.locator("[data-home-pros]").click()
      assert.deepEqual((await page.locator("#popup button").allTextContents()).map((x) => x.trim()), ["Marketing <b>", "Revision"])
      await page.keyboard.press("Escape")
      assert.ok(!(await attr("data-home-dir")).includes("/Users/x/Projekte/Kredite"), "a project's folder is not listed again")
      const dir = await page.locator("[data-home-dir]").first().getAttribute("data-home-dir"), got = await click("[data-home-dir]")
      assert.deepEqual([got.dir, got.project], [dir, ""], "in this folder, without a project")
      // a chat that comes up shows at once; a press going on is not lost to the redraw
      const r = await page.locator('[data-home-pro="p3"]').boundingBox(), n = started.length
      await page.mouse.move(r.x + 60, r.y + r.height / 2)
      await page.mouse.down()
      await page.evaluate(() => { state.chats.unshift({ id: "ses_neu", title: "Ganz neu", updated: Date.now(), state: "idle" }); drawSide() })
      await page.mouse.up()
      await page.waitForTimeout(300)
      assert.equal(started.length, n + 1); assert.equal(started[n].project, "p3")
      assert.equal((await attr("data-home-chat"))[0], "ses_neu")
      await page.locator('[data-home-chat="ses_a3"]').click()
      assert.deepEqual(await page.evaluate(() => [state.view.kind, state.view.id]), ["chat", "ses_a3"])
      await page.evaluate(() => go({ kind: "home" }))
      await page.locator("[data-home-newpro]").click()
      assert.equal(await page.evaluate(() => state.view.kind), "projekt")
      await page.close()
      // before the first chat: the cards, and the places to start in
      srv.set({ projekte: pro(five.slice(0, 4)), weg: ["ses_a1", "ses_a2", "ses_a3", "ses_a4"] })
      const first = await b.newPage()
      await first.goto(`http://127.0.0.1:${srv.port}/`)
      await first.waitForSelector(".welcome-card")
      assert.equal(await first.locator("[data-home-chat]").count(), 0)
      assert.equal(await first.locator("[data-home-pro]").count(), 4, "the fourth itself, not »1 weiteres«")
      assert.equal(await first.locator("[data-home-pros]").count(), 0)
      await first.close()
      assert.deepEqual(errors, [])
    }
  } finally { srv.close(); for (const b of all) await b.close() }
})
test("a recording without a transcript: the page says why until the next one starts", async (t) => {
  const all = await browsers()
  if (!all.length) return t.skip("no browser")
  const { start } = await import("../tools/themes/server.mjs")
  const srv = await start(at("../setup/ui")), error = "In der Aufnahme wurde nichts <b>gesprochen</b> erkannt."
  srv.set({ besprechung: { available: true, ready: true, state: "idle", error } })
  try {
    for (const b of all) {
      const page = await b.newPage()
      await page.goto(`http://127.0.0.1:${srv.port}/`)
      await page.waitForSelector("#meeting-item")
      await page.evaluate(() => go({ kind: "besprechung" }))
      assert.equal(await page.locator("#meeting-last").textContent(), error)
      assert.equal(await page.locator("#meeting-page-start").count(), 1, "a new recording can start")
      await page.evaluate(() => { state.meeting = { available: true, ready: true, state: "recording", started: Date.now() }; drawMeetingPage() })
      assert.equal(await page.locator("#meeting-last").count(), 0)
      // elsewhere when it ended: the entry shows the reason first, the next click asks to record
      await page.evaluate((error) => { go({ kind: "home" }); state.meeting = { available: true, ready: true, state: "idle", error }; drawSide() }, error)
      await page.click("#meeting-item")
      assert.equal(await page.locator("#meeting-last").textContent(), error)
      await page.click("#meeting-item")
      await page.waitForSelector("#meeting-go")
      await page.close()
    }
  } finally { srv.close(); for (const b of all) await b.close() }
})
test("»Stoppen« of a recording: a redraw between press and release does not swallow the click (mac-test, Beta 309)", async (t) => {
  const all = await browsers()
  if (!all.length) return t.skip("no browser")
  const { start } = await import("../tools/themes/server.mjs")
  const srv = await start(at("../setup/ui"))
  srv.set({ besprechung: { available: true, ready: true, state: "recording", started: Date.now(), title: "Jour fixe", lines: [] } })
  try {
    for (const b of all) {
      for (const [where, sel] of [["page", "#meeting-page-stop"], ["left list", "#meeting-stop"]]) {
        const page = await b.newPage()
        let stops = 0
        await page.route("**/api/besprechung/stop", (r) => { stops++; return r.fulfill({ json: { available: true, ready: true, state: "saving" } }) })
        await page.goto(`http://127.0.0.1:${srv.port}/`)
        await page.waitForSelector("#meeting-stop")
        if (where === "page") await page.evaluate(() => go({ kind: "besprechung" }))
        await page.waitForSelector(sel)
        await page.waitForTimeout(800) // the list's parts have come
        if (where === "left list") assert.deepEqual(await page.evaluate(() => { const e = document.getElementById("meeting-time"), p = e.closest(".item-sub"); return [/^\d+:\d\d$/.test(e.textContent), !!p && p.scrollWidth <= p.clientWidth] }), [true, true], "the time is seen whole")
        const r = await page.locator(sel).boundingBox()
        await page.mouse.move(r.x + r.width / 2, r.y + r.height / 2)
        await page.mouse.down()
        await page.evaluate(() => { state.meeting.started -= 5000; state.meeting.lines = [{ who: "Ich", at: 3, text: "Guten Morgen" }]; drawSide(); if (state.view.kind === "besprechung") drawMeetingPage() })
        await page.mouse.up()
        await page.waitForTimeout(200)
        assert.equal(stops, 1, `${where}: the recording is stopped`)
        // a press held for long, or never released: the drawing does not wait for ever
        await page.evaluate(() => { document.getElementById("side-list").dispatchEvent(new PointerEvent("pointerdown", { bubbles: true })); state.meeting = { available: true, ready: true, state: "idle" }; drawSide() })
        await page.waitForSelector("#meeting-item:not(:has(.spinner))", { timeout: 4000 })
        await page.close()
      }
    }
  } finally { srv.close(); for (const b of all) await b.close() }
})
