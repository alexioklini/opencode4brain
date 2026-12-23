// Projects in the window (setup/ui/projekte.js), clicked through in a real browser against the
// window's stand-in (tools/themes/server.mjs). Needs playwright-core and Chrome or WebKit, as
// chatview-browser.test.mjs; skipped without them. PROJEKTE_BILDER=<folder> keeps pictures.
import assert from "node:assert/strict"
import fs from "node:fs"
import test from "node:test"
import { fileURLToPath } from "node:url"

const ui = fileURLToPath(new URL("../setup/ui", import.meta.url))
const own = fileURLToPath(new URL("../tools/themes/node_modules/playwright-core/index.mjs", import.meta.url))
const where = process.env.PLAYWRIGHT_CORE || (fs.existsSync(own) ? own : "")
const CHROME = process.env.CHROME || "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"

async function open(t, set) {
  if (!where) return t.skip("no playwright-core")
  const { chromium, webkit } = await import(where)
  const b = await (fs.existsSync(CHROME) ? chromium.launch({ executablePath: CHROME }) : webkit.launch()).catch(() => null)
  if (!b) return t.skip("no browser")
  const { start } = await import("../tools/themes/server.mjs")
  const srv = await start(ui)
  srv.set(set)
  const page = await b.newPage({ viewport: { width: 1360, height: 900 } })
  const errors = []
  page.on("pageerror", (e) => errors.push(String(e)))
  await page.goto(`http://127.0.0.1:${srv.port}/`)
  await page.waitForSelector("[data-chat]")
  return { page, srv, errors, posts: (k) => srv.saved().posts.filter((p) => p.k === k).map((p) => p.body),
    shot: (name) => process.env.PROJEKTE_BILDER && page.screenshot({ path: `${process.env.PROJEKTE_BILDER}/${name}.png` }),
    item: (label) => page.click(`#popup button:has-text("${label}")`),
    end: async () => { await b.close(); srv.close() } }
}
const TWO = { projekte: [{ id: "prj_k", name: "Kreditprüfung", beschreibung: "Alles zu Krediten", ordner: "/Users/x/Projekte/Kredite" }, { id: "prj_v", name: "Vorstand" }], standard: "", chats: { ses_a1: "prj_k", ses_a4: "prj_v" } }

test("projects: the list shows each chat once, below its project or under »Chats«; open and closed is kept", async (t) => {
  const w = await open(t, { projekte: TWO })
  if (!w) return
  try {
    const { page } = w
    const all = await page.$$eval("[data-chat]", (x) => x.map((e) => [e.dataset.chat, !!e.closest(".pro-chats")]))
    assert.deepEqual(all, [["ses_a1", true], ["ses_a4", true], ["ses_a2", false], ["ses_a3", false]])
    await w.shot("liste")
    // the stand-in's chats have no helpers: no »Unter-Agenten« above them (it always showed, Beta 281)
    await page.click('[data-chat="ses_a1"]')
    await page.waitForSelector("#chat-unter", { state: "attached" })
    assert.equal(await page.isVisible("#chat-unter"), false)
    await page.click('[data-pro="prj_k"]')
    assert.equal(await page.$('[data-chat="ses_a1"]'), null)
    await page.reload()
    await page.waitForSelector('[data-chat="ses_a2"]')
    assert.equal(await page.$('[data-chat="ses_a1"]'), null)
    // the search opens what it finds, also by the project's name
    await page.fill("#search", "vorstand")
    assert.deepEqual(await page.$$eval("[data-chat]", (x) => x.map((e) => e.dataset.chat)), ["ses_a4"])
    await page.fill("#search", "kreditprüfung")
    assert.deepEqual(await page.$$eval("[data-chat]", (x) => x.map((e) => e.dataset.chat)), ["ses_a1"])
    assert.deepEqual(w.errors, [])
  } finally { await w.end() }
})

test("projects: »Neuer Chat« follows the default; the project's + and »ohne Projekt« win over it", async (t) => {
  const w = await open(t, { projekte: TWO })
  if (!w) return
  try {
    const { page } = w
    const wait = (n) => page.waitForFunction((n) => document.querySelectorAll('[data-chat^="ses_neu"]').length >= 1 && document.querySelector("#chat-projekt") && document.querySelector('[data-chat="ses_neu' + n + '"]'), n)
    await page.click("[data-new] .item-main")
    await wait(1)
    assert.equal((await page.textContent("#chat-projekt")).trim(), "Kein Projekt")
    await page.hover('[data-pro="prj_v"]')
    await page.click('[data-pro-menu="prj_v"]')
    await w.item("Als Standard für neue Chats")
    await page.waitForFunction(() => document.querySelector("[data-new]").textContent.includes("in Vorstand"))
    await page.click("[data-new] .item-main")
    await wait(2)
    assert.equal((await page.textContent("#chat-projekt")).trim(), "Vorstand")
    await page.hover('[data-pro="prj_k"]')
    await page.click('[data-pro-chat="prj_k"]')
    await wait(3)
    assert.equal((await page.textContent("#chat-projekt")).trim(), "Kreditprüfung")
    await page.click("#new-menu")
    await w.shot("neu-menue")
    await w.item("Projekte/Kredite")
    await wait(4)
    assert.equal((await page.textContent("#chat-projekt")).trim(), "Kein Projekt")
    assert.deepEqual(w.posts("chat/new").map((b) => b.project), ["standard", "standard", "prj_k", ""])
    assert.deepEqual(w.errors, [])
  } finally { await w.end() }
})

test("projects: a chat is moved from the bar and keeps its settings; taking them over asks about its files", async (t) => {
  const w = await open(t, { projekte: TWO, ask: true })
  if (!w) return
  try {
    const { page } = w
    await page.click('[data-chat="ses_a2"]')
    await page.waitForSelector("#chat-projekt")
    await page.click("#chat-projekt")
    await w.shot("kopf-menue")
    await w.item("Kreditprüfung")
    await page.waitForSelector('.pro-chats [data-chat="ses_a2"]')
    assert.deepEqual(w.posts("chat/projekt"), [{ id: "ses_a2", project: "prj_k" }])
    await page.click("#chat-projekt")
    await w.item("Einstellungen des Projekts übernehmen")
    await page.click("#mv-leave")
    await page.waitForFunction(() => document.querySelector("#overlay").classList.contains("hidden") && document.querySelector("#chat-dir").title.includes("Kredite"))
    assert.deepEqual(w.posts("chat/projekt").slice(1), [{ id: "ses_a2", project: "prj_k", apply: true, files: "" }, { id: "ses_a2", project: "prj_k", apply: true, files: "leave" }])
    await page.click("#chat-projekt")
    await w.item("Kein Projekt")
    await page.waitForFunction(() => !document.querySelector('.pro-chats [data-chat="ses_a2"]') && document.querySelector('[data-chat="ses_a2"]'))
    assert.deepEqual(w.errors, [])
  } finally { await w.end() }
})

test("projects: a chat's settings become a project, changed on its page; only what differs from the general setting is stored", async (t) => {
  const w = await open(t, { projekte: TWO })
  if (!w) return
  try {
    const { page } = w
    await page.click('[data-chat="ses_a2"]')
    await page.waitForSelector("#chat-projekt")
    await page.click("#chat-projekt")
    await w.item("Als neues Projekt speichern")
    await page.waitForSelector("#pro-model")
    assert.deepEqual([await page.inputValue("#pro-model"), await page.inputValue("#pro-think"), await page.inputValue("#pro-pii")], ["brain:epos", "high", "auto"])
    // without a name the service refuses; here a name there is already
    await page.fill("#pro-name", "Vorstand")
    await page.click("#pro-save")
    await page.waitForSelector("#pro-err:not(.hidden)")
    await page.fill("#pro-name", "Berichte")
    // the chat's chosen folder is the project's; else its own shared one, or one per chat
    assert.equal(await page.inputValue("#pro-dir"), "wahl")
    await page.selectOption("#pro-dir", "projekt")
    assert.equal((await page.textContent("#pro-dir-path")).trim(), "~/Brain Agent/Projekte/Berichte")
    await page.check("#pro-each")
    await page.click('[data-pro-open="skills"]')
    assert.equal(await page.inputValue("#pro-name"), "Berichte", "what is typed survives a click")
    await w.shot("seite")
    await page.click('[data-pro-set="office"]')
    await page.click('[data-pro-set="tiefenrecherche"]')
    await page.selectOption("#pro-model", "brain:rhapsody")
    assert.equal(await page.inputValue("#pro-think"), "", "another model starts with its standard")
    await page.selectOption("#pro-think", "low")
    await page.selectOption("#pro-bel", "aus")
    await page.check("#pro-std")
    await page.click("#pro-save")
    await page.waitForSelector('.pro-chats [data-chat="ses_a2"]')
    const saved = w.posts("projekte/speichern").at(-1).projekt
    assert.deepEqual([saved.projektordner, saved.ordner, saved.jeChat], [true, "", true])
    assert.deepEqual([saved.name, saved.skills, saved.modell, saved.belege, saved.dsgvo], ["Berichte", { tiefenrecherche: true }, { id: "rhapsody", providerID: "brain", name: "Rhapsody", variant: "low" }, false, "auto"])
    assert.equal(w.posts("projekte/standard").length, 1)
    assert.equal(w.posts("chat/projekt").at(-1).id, "ses_a2")
    // deleting keeps the chats
    await page.hover('[data-pro="' + saved.id + '"]')
    await page.click('[data-pro-menu="' + saved.id + '"]')
    await w.item("Löschen")
    await page.click("#pro-del-ok")
    await page.waitForFunction((id) => !document.querySelector('[data-pro="' + id + '"]') && document.querySelector('[data-chat="ses_a2"]'), saved.id)
    assert.deepEqual(w.errors, [])
  } finally { await w.end() }
})

test("projects: an empty chat takes a project's settings at once, and saving it as a project starts a new chat there", async (t) => {
  const w = await open(t, { projekte: TWO })
  if (!w) return
  try {
    const { page } = w
    await page.click("[data-new] .item-main")
    await page.waitForSelector('[data-chat="ses_neu1"]')
    await page.waitForFunction(() => document.querySelector("#chat-projekt"))
    await page.click("#chat-projekt")
    await w.item("Kreditprüfung")
    await page.waitForFunction(() => document.querySelector("#chat-projekt").textContent.includes("Kreditprüfung"))
    assert.equal(w.posts("chat/projekt")[0].apply, true)
    await page.click("#chat-projekt")
    await w.item("Als neues Projekt speichern")
    await page.waitForSelector("#pro-name")
    await page.fill("#pro-name", "Frisch")
    await page.click("#pro-save")
    await page.waitForFunction(() => (document.querySelector("#chat-projekt") || {}).textContent?.includes("Frisch"))
    assert.equal(w.posts("chat/new").length, 2)
    assert.deepEqual(w.errors, [])
  } finally { await w.end() }
})

test("projects: archived with its chats and brought back; deleted alone or with all chats", async (t) => {
  const w = await open(t, { projekte: TWO })
  if (!w) return
  try {
    const { page } = w
    const menu = async (id, label) => { await page.hover(`[data-pro="${id}"]`); await page.click(`[data-pro-menu="${id}"]`); await w.item(label) }
    await menu("prj_k", "Archivieren")
    await page.waitForFunction(() => !document.querySelector('[data-pro="prj_k"]') && !document.querySelector('[data-chat="ses_a1"]'))
    await page.click('[data-go="archiv"]')
    await page.waitForSelector('[data-pro-back="prj_k"]')
    await w.shot("archiv")
    await page.click('[data-pro-back="prj_k"]')
    await page.waitForSelector('.pro-chats [data-chat="ses_a1"]')
    await page.waitForFunction(() => !document.querySelector("[data-pro-back]"))
    // with its chats: only after the choice, which the button then says
    await menu("prj_k", "Löschen")
    await page.waitForSelector("#pro-del-ok")
    assert.equal(await page.isVisible("#pro-del-more"), false)
    await page.click('.mode:has-text("Projekt und alle Chats")')
    assert.equal(await page.textContent("#pro-del-ok"), "Projekt und 1 Chat löschen")
    await w.shot("loeschen")
    await page.click("#pro-del-ok")
    await page.waitForFunction(() => !document.querySelector('[data-pro="prj_k"]') && !document.querySelector('[data-chat="ses_a1"]'))
    // alone: the chat goes to »Chats«
    await menu("prj_v", "Löschen")
    await page.click("#pro-del-ok")
    await page.waitForFunction(() => !document.querySelector("[data-pro]") && document.querySelector('[data-chat="ses_a4"]'))
    assert.deepEqual(w.posts("projekte/loeschen"), [{ id: "prj_k", loeschen: { papierkorb: true, arbeitsdateien: true, ergebnisse: false } }, { id: "prj_v" }])
    assert.deepEqual(w.errors, [])
  } finally { await w.end() }
})

test("settings: the base folder of projects and chats is chosen and given back", async (t) => {
  const w = await open(t, { projekte: TWO, choose: "/Volumes/Daten/Arbeit" })
  if (!w) return
  try {
    const { page } = w
    await page.click('[data-go="settings"]')
    await page.waitForSelector("#base-pick")
    assert.equal((await page.textContent("#base-path")).trim(), "~/Brain Agent")
    await page.click("#base-pick")
    await page.waitForFunction(() => document.querySelector("#base-path").textContent.includes("/Volumes/Daten/Arbeit"))
    await page.locator("#base-card").scrollIntoViewIfNeeded()
    await w.shot("basis")
    // a new project shows its place there
    await page.waitForFunction(() => baseRest("/Volumes/Daten/Arbeit/Projekte/X") === "/Projekte/X")
    assert.deepEqual(await page.evaluate(() => ["/Volumes/Daten/Arbeit/Chats/2026-12-23 10.00.00", "/Users/x/Brain/Brain Agent/Chats/alt", "/Volumes/Daten/Arbeit/Projekte/X/2026-12-23 10.00.00 (2)", "/Volumes/Daten/Arbeit/Projekte/X", "/Users/x/Projekte/Kredite"].map(isChatFolder)), [true, true, true, false, false])
    await page.click('[data-go="settings"]')
    await page.click("#base-std")
    await page.waitForFunction(() => document.querySelector("#base-path").textContent.includes("~/Brain Agent"))
    assert.deepEqual(w.posts("basisordner"), [{ dir: "/Volumes/Daten/Arbeit" }, { dir: "" }])
    assert.deepEqual(w.errors, [])
  } finally { await w.end() }
})

test("projects: with an empty team project the newest chat is whole in sight at the Mac's usual window size", async (t) => {
  const w = await open(t, { projekte: { projekte: [{ id: "prj_a", name: "Archivteam" }, { id: "prj_t", name: "Abnahme Wissen" }], standard: "prj_t" } })
  if (!w) return
  try {
    const { page } = w
    await page.setViewportSize({ width: 1400, height: 692 }) // mac-test, Beta 284
    const see = await page.evaluate(() => {
      const box = document.querySelector("#side-chats").getBoundingClientRect(), row = document.querySelector("[data-chat]").getBoundingClientRect()
      return { row: row.bottom, end: box.bottom, order: [...document.querySelectorAll("[data-pro]")].map((x) => x.dataset.pro) }
    })
    await w.shot("klein")
    assert.ok(see.row <= see.end, `the chat ends at ${see.row}, the list at ${see.end}`)
    assert.deepEqual(see.order, ["prj_t", "prj_a"], "the default first")
  } finally { await w.end() }
})

test("projects: a new project gives each chat a folder of its own", async (t) => {
  const w = await open(t, { projekte: TWO })
  if (!w) return
  try {
    const { page } = w
    await page.click("[data-pro-new]")
    await page.waitForSelector("#pro-each")
    assert.equal(await page.isChecked("#pro-each"), true)
    await page.fill("#pro-name", "Neu")
    await page.click("#pro-save")
    await page.waitForSelector('[data-pro="prj_3"]')
    const p = w.posts("projekte/speichern").at(-1).projekt
    assert.deepEqual([p.projektordner, p.jeChat], [true, true])
    assert.deepEqual(w.errors, [])
  } finally { await w.end() }
})

test("projects: a new chat somebody wrote in is no empty one any more – moved it keeps its settings, saved as a project it goes along", async (t) => {
  const w = await open(t, { projekte: TWO })
  if (!w) return
  try {
    const { page } = w
    await page.click("[data-new] .item-main")
    await page.waitForSelector('[data-chat="ses_neu1"]')
    w.srv.set({ written: ["ses_neu1"] })
    await page.click("#chat-projekt")
    await w.item("Kreditprüfung")
    await page.waitForSelector('.pro-chats [data-chat="ses_neu1"]')
    assert.deepEqual(w.posts("chat/projekt"), [{ id: "ses_neu1", project: "prj_k" }])
    await page.click("#chat-projekt")
    await w.item("Als neues Projekt speichern")
    await page.waitForSelector("#pro-name")
    await page.fill("#pro-name", "Aus dem Chat")
    await page.click("#pro-save")
    await page.waitForFunction(() => (document.querySelector("#chat-projekt") || {}).textContent?.includes("Aus dem Chat"))
    assert.equal(w.posts("chat/new").length, 1, "no second chat")
    assert.equal(w.posts("chat/projekt").at(-1).id, "ses_neu1")
    assert.deepEqual(w.errors, [])
  } finally { await w.end() }
})

test("»Neuer Chat« twice leaves one empty chat; the open chat is in sight below a project with many", async (t) => {
  const w = await open(t, { projekte: { ...TWO, chats: { ses_a1: "prj_k", ses_a2: "prj_k", ses_a3: "prj_k" } } })
  if (!w) return
  try {
    const { page } = w
    await page.setViewportSize({ width: 1400, height: 692 })
    await page.click("[data-new] .item-main")
    await page.waitForSelector('[data-chat="ses_neu1"]')
    await page.waitForTimeout(300)
    await page.click("[data-new] .item-main")
    await page.waitForSelector('[data-chat="ses_neu2"]')
    await page.waitForFunction(() => !document.querySelector('[data-chat="ses_neu1"]'))
    await page.waitForTimeout(4500) // the list asked anew
    assert.equal(await page.$('[data-chat="ses_neu1"]'), null)
    assert.deepEqual(w.posts("chat/discard"), [{ id: "ses_neu1" }])
    await page.locator('[data-chat="ses_a4"]').click()
    const see = await page.evaluate(() => {
      const box = document.querySelector("#side-chats").getBoundingClientRect(), row = document.querySelector(".chat-item.on").getBoundingClientRect()
      return row.top >= box.top - 1 && row.bottom <= box.bottom + 1
    })
    assert.ok(see)
    assert.deepEqual(w.errors, [])
  } finally { await w.end() }
})

// both VMs, Beta 286: after sending, the open chat went out of sight below its project until the answer came
test("projects: the open chat stays in sight when the list is sorted anew; whoever scrolled away stays there", async (t) => {
  const w = await open(t, { projekte: TWO })
  if (!w) return
  try {
    const { page } = w
    await page.setViewportSize({ width: 1200, height: 520 })
    await page.click('[data-chat="ses_a1"]')
    const look = () => page.evaluate(() => ({ seen: inSight(document.querySelector("#side-chats"), document.querySelector(".chat-item.on")), top: document.querySelector("#side-chats").scrollTop }))
    // the same list, the open chat now last and others before it
    const resort = (n) => page.evaluate((n) => {
      const mine = state.chats.find((c) => c.id === "ses_a1"), rest = state.chats.filter((c) => c.id !== "ses_a1" && !c.id.startsWith("ses_x"))
      const more = Array.from({ length: n }, (_, i) => ({ ...mine, id: "ses_x" + i, title: "Chat " + i, updated: mine.updated + 1000 + i }))
      state.chats = [...more, mine, ...rest]
      drawSide()
    }, n)
    assert.equal((await look()).seen, true)
    await resort(6)
    assert.equal((await look()).seen, true, "still in sight")
    await page.evaluate(() => { document.querySelector("#side-chats").scrollTop = 0 })
    assert.equal((await look()).seen, false)
    await resort(7)
    assert.deepEqual(await look(), { seen: false, top: 0 }, "not pulled back")
    assert.deepEqual(w.errors, [])
  } finally { await w.end() }
})
