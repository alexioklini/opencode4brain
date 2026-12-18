// Checks »Einstellungen → Darstellung«: a click on a theme shows it at once in the window (data-theme
// on <html>, the tile outlined, the colours) and in the chat frame, and a click on Hell/Dunkel keeps it
// – also when the service answers late and out of order and the settings are drawn anew meanwhile
// (beta 219, mac-test: »Klar«, then »Dunkel« → Graphit Dunkel). WebKit (as the Mac window) when
// installed (npx playwright-core install webkit), else Chromium.
//
//   node looks-check.mjs            exit code 0 = all right (ENGINE=chromium: Chromium)
import { webkit, chromium } from "playwright-core"
import path from "node:path"
import { fileURLToPath } from "node:url"
import { start } from "./server.mjs"

const here = path.dirname(fileURLToPath(import.meta.url))
const wait = (ms) => new Promise((r) => setTimeout(r, ms))
let browser, engine
try { if (process.env.ENGINE === "chromium") throw 0; browser = await webkit.launch({ headless: true }); engine = "webkit" }
catch { browser = await chromium.launch({ headless: true, executablePath: process.env.CHROME || "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome" }); engine = "chromium" }

const fails = []
const check = (what, ok, got) => { if (!ok) fails.push(`${what}: ${JSON.stringify(got)}`) }

async function run(name, { postDelay, statusEvery, pause }) {
  const srv = await start(path.resolve(here, "../../setup/ui"))
  srv.set({ look: "graphit", scheme: "light", postDelay, statusEvery })
  const page = await browser.newPage({ viewport: { width: 1280, height: 900 } })
  const B = `http://127.0.0.1:${srv.port}`
  await page.goto(`${B}/`)
  await page.evaluate(() => go({ kind: "chat", id: "ses_a1" }))
  await page.waitForFunction(() => state.frame && state.frame.ready, null, { timeout: 8000 }).catch(() => {})
  await page.evaluate(() => go({ kind: "settings" }))
  await page.waitForSelector('#theme-pick .th[data-look="klar"]')
  const frame = () => page.frames().find((f) => /__brain\/chat/.test(f.url()))
  const seen = async (want, scheme, step) => {
    const got = await page.evaluate(() => ({
      theme: document.documentElement.getAttribute("data-theme"),
      scheme: document.documentElement.getAttribute("data-scheme"),
      on: Array.from(document.querySelectorAll("#theme-pick .th.on")).map((b) => b.getAttribute("data-look")),
      // the colour the page shows: the outline of the chosen tile is the theme's accent
      accent: getComputedStyle(document.documentElement).getPropertyValue("--bg").trim(),
      seg: (document.querySelector("#scheme-seg .on") || {}).textContent,
    }))
    const want_bg = await page.evaluate(([t, s]) => {
      const d = document.createElement("div"); d.setAttribute("data-theme", t); d.setAttribute("data-scheme", s)
      document.body.appendChild(d); const v = getComputedStyle(d).getPropertyValue("--bg").trim(); d.remove(); return v
    }, [want, scheme])
    check(`${name} ${step}: data-theme`, got.theme === want, got)
    check(`${name} ${step}: Kachel`, got.on.length === 1 && got.on[0] === want, got)
    check(`${name} ${step}: Farben`, got.accent === want_bg, { got: got.accent, want: want_bg })
    check(`${name} ${step}: Hell/Dunkel`, got.scheme === scheme, got)
    const f = frame()
    if (f) {
      const ft = await f.evaluate(() => [document.documentElement.getAttribute("data-theme"), document.documentElement.getAttribute("data-scheme")]).catch(() => null)
      check(`${name} ${step}: Chat`, ft && ft[0] === want && ft[1] === scheme, ft)
    }
  }
  const tile = (id) => page.click(`#theme-pick .th[data-look="${id}"]`)
  const mode = (m) => page.click(`#scheme-seg button[data-scheme="${m}"]`)

  // all saved, in the order clicked: the service keeps the last click, and the window opened
  // again shows it
  const reopen = async (look, sch, step) => {
    await wait(postDelay * 2 + 400)
    const s = srv.saved()
    check(`${name} ${step}: gespeichertes Theme`, s.look === look, s)
    check(`${name} ${step}: gespeicherter Modus`, s.scheme === sch, s)
    await page.goto(`${B}/`)
    await page.evaluate(() => go({ kind: "settings" }))
    await page.waitForSelector('#theme-pick .th[data-look="klar"]')
    await wait(300)
    await seen(look, sch, `${step} neu geöffnet`)
  }

  // the case of mac-test: Graphit, »Klar«, then »Dunkel« – must stay Klar Dunkel
  await tile("klar"); await wait(pause); await seen("klar", "light", "Klar")
  await mode("dark"); await wait(pause); await seen("klar", "dark", "Klar → Dunkel")
  await reopen("klar", "dark", "Klar → Dunkel")
  // quick clicks through themes and modes
  const steps = [["t", "rund"], ["t", "graphit"], ["m", "light"], ["t", "warm"], ["m", "dark"], ["t", "petrol"], ["t", "fluent"], ["m", "light"], ["t", "violett"], ["m", "dark"]]
  let look = "klar", sch = "dark"
  for (const [k, v] of steps) {
    if (k === "t") { await tile(v); look = v } else { await mode(v); sch = v }
    await wait(pause)
    await seen(look, sch, `${k === "t" ? "Theme" : "Modus"} ${v}`)
  }
  await reopen(look, sch, "am Ende")
  await page.close()
  srv.close()
}

await run("schnell", { postDelay: 0, statusEvery: 5000, pause: 60 })
await run("langsamer Dienst", { postDelay: 400, statusEvery: 150, pause: 30 })
await browser.close()
if (fails.length) { console.log(`${engine}: ${fails.length} Fehler\n` + fails.join("\n")); process.exit(1) }
console.log(`${engine}: alles richtig`)
