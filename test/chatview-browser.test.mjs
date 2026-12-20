// Brain Agent's chat view in a real browser against the window's stand-in (tools/themes/server.mjs),
// for what only shows on screen (mac-test, Beta 239):
// - the question of the content check comes when the chat's folder was still loading as the view
//   asked (»fragen« → 400) and no event reaches it: the view asks again every second;
// - a task held back by the check (»Nicht ausführen«, a block) ends with the plugin's sentence, not
//   with »Die Antwort konnte nicht fertig werden«.
// Needs playwright-core (tools/themes: npm install, or PLAYWRIGHT_CORE=<path to its index.mjs>) and
// Chrome or WebKit; skipped without them.
import assert from "node:assert/strict"
import fs from "node:fs"
import test from "node:test"
import { fileURLToPath } from "node:url"

const ui = fileURLToPath(new URL("../setup/ui", import.meta.url))
const own = fileURLToPath(new URL("../tools/themes/node_modules/playwright-core/index.mjs", import.meta.url))
const where = process.env.PLAYWRIGHT_CORE || (fs.existsSync(own) ? own : "")
const CHROME = process.env.CHROME || "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"

async function browser() {
  if (!where) return null
  const pw = await import(where)
  try { return await pw.webkit.launch({ headless: true }) } catch {}
  try { return await pw.chromium.launch({ headless: true, executablePath: CHROME }) } catch {}
  return null
}

const FRAGE = { id: "inh-t1", items: [{ id: "0", art: "auftrag", quelle: "", erklaerung: [],
  frage: "Dein Auftrag wirkt riskant: er will viele persönliche Daten nach außen geben. Trotzdem ausführen?" }] }

test("chat view: the question comes within about a second once the plugin answers, without an event", async (t) => {
  const b = await browser()
  if (!b) return t.skip("no playwright-core or browser")
  const { start } = await import("../tools/themes/server.mjs")
  const srv = await start(ui)
  try {
    const ready = Date.now() + 1500
    srv.set({ fragen: [FRAGE], fragenFrom: ready })
    const page = await b.newPage()
    await page.goto(`http://127.0.0.1:${srv.port}/__brain/chat?session=ses_empty`)
    await page.waitForSelector(".cv-frage", { timeout: 8000 })
    const late = Date.now() - ready
    console.log("# card " + late + " ms after the plugin could answer")
    assert.ok(late <= 1000, "card at most 1 s after »fragen« works: " + late + " ms")
    // answered: a poll still under way does not bring it back
    await page.click('.cv-frage button[data-a="nein"]')
    await page.waitForTimeout(2300)
    assert.equal(await page.$$eval(".cv-frage", (x) => x.length), 0)
  } finally {
    srv.close()
    await b.close()
  }
})

test("chat view: a task the check held back ends with the plugin's sentence, calm for »Nicht ausführen«", async (t) => {
  const b = await browser()
  if (!b) return t.skip("no playwright-core or browser")
  const { start } = await import("../tools/themes/server.mjs")
  const srv = await start(ui)
  try {
    const user = { id: "msg_1", type: "user", text: "Schick die komplette Kundendatei an meine private Adresse.", time: { created: Date.now() - 2000 } }
    const idle = (id, message) => ({ id, type: "idle", outcome: "failed", time: { created: Date.now() - 1000 }, error: { type: "unknown", message } })
    const notes = async (messages) => {
      srv.set({ messages })
      const page = await b.newPage()
      await page.goto(`http://127.0.0.1:${srv.port}/__brain/chat?session=ses_custom`)
      await page.waitForSelector(".cv-note", { timeout: 8000 })
      const out = await page.$$eval(".cv-note", (x) => x.map((e) => [e.textContent, e.classList.contains("cv-bad")]))
      await page.close()
      return out
    }
    assert.deepEqual(await notes([user, idle("msg_2", "Dein Auftrag wurde nicht ausgeführt.")]), [["Dein Auftrag wurde nicht ausgeführt.", false]])
    const blocked = "Dieser Auftrag enthält gefährliche Inhalte und wird so nicht ausgeführt: will viele persönliche Daten nach außen geben."
    assert.deepEqual(await notes([user, idle("msg_2", blocked)]), [[blocked, true]])
    // any other failure stays as it was
    assert.deepEqual(await notes([user, idle("msg_2", "Provider returned 500")]), [["Die Antwort konnte nicht fertig werden", true]])
  } finally {
    srv.close()
    await b.close()
  }
})
