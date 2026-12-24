// The pictures of »Neuigkeiten« (setup/ui/neuigkeiten/*.webp): the real window with invented data
// (tools/themes/server.mjs), cut to what the text talks about. Needs Chrome, playwright-core
// (PLAYWRIGHT_CORE=…/index.mjs, or npm i in tools/themes), cwebp and python3.
//
//   node tools/neuigkeiten/bilder.mjs [name …]      then look at every picture before committing it
import { execFileSync } from "node:child_process"
import fs from "node:fs"
import os from "node:os"
import path from "node:path"
import { fileURLToPath } from "node:url"
import { start } from "../themes/server.mjs"

const at = (p) => fileURLToPath(new URL(p, import.meta.url))
const pw = await import(process.env.PLAYWRIGHT_CORE || at("../themes/node_modules/playwright-core/index.mjs"))
const b = await pw.chromium.launch({ executablePath: process.env.CHROME || "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome" })
const out = at("../../setup/ui/neuigkeiten"), tmp = fs.mkdtempSync(path.join(os.tmpdir(), "neuigkeiten-"))
const only = process.argv.slice(2)
const ui = at("../../setup/ui")

const PRO = { projekte: [
  { id: "prj_t", name: "Kreditabteilung", ordner: "/Users/x/Brain/Brain Agent/Projekte/Kreditabteilung", jeChat: true },
  { id: "prj_k", name: "Quartalsbericht", ordner: "/Users/x/Brain/Brain Agent/Projekte/Quartalsbericht" }, { id: "prj_v", name: "Vorstand" }],
  standard: "prj_t", chats: { ses_a1: "prj_k", ses_a2: "prj_t", ses_a3: "prj_t", ses_a4: "prj_v" } }

async function save(name, page, clip) {
  const png = path.join(tmp, name + ".png")
  await page.screenshot({ path: png, clip })
  execFileSync("cwebp", ["-quiet", "-q", "82", png, "-o", path.join(out, name + ".webp")])
  console.log(name, Math.round(fs.statSync(path.join(out, name + ".webp")).size / 1024) + " KB")
}
async function window_(set = {}, size = { width: 1180, height: 760 }) {
  const srv = await start(ui)
  srv.set({ projekte: PRO, ...set })
  const page = await b.newPage({ viewport: size, deviceScaleFactor: 2 })
  await page.goto(`http://127.0.0.1:${srv.port}/`)
  await page.waitForSelector("[data-chat]")
  return { srv, page, end: async () => { await page.close(); srv.close() } }
}
const box = (page, sel) => page.locator(sel).first().boundingBox()
const around = (r, m = 16) => ({ x: Math.max(0, r.x - m), y: Math.max(0, r.y - m), width: r.width + 2 * m, height: r.height + 2 * m })
/** What several boxes span together. */
const span = (...r) => { const x = Math.min(...r.map((q) => q.x)), y = Math.min(...r.map((q) => q.y)); return { x, y, width: Math.max(...r.map((q) => q.x + q.width)) - x, height: Math.max(...r.map((q) => q.y + q.height)) - y } }
const settle = (page) => page.waitForTimeout(700)

/** A view of the skills »Tiefenrecherche«/»Gremium«, made by the skill's own script. */
async function view(name, kind, input, height) {
  const file = path.join(tmp, name + ".json")
  fs.writeFileSync(file, JSON.stringify(input))
  const text = execFileSync("python3", [at("../../skills/tiefenrecherche/scripts/tiefe.py"), "ansicht", kind, file], { encoding: "utf8" })
  const board = JSON.parse(text.split("\n")[1]), a = "../../ansichten/skills/brain-ansichten/ui/"
  const page = await b.newPage({ viewport: { width: 780, height: 1400 }, deviceScaleFactor: 2 })
  await page.setContent(`<style>body{margin:0;padding:18px;background:#fff;font:15px -apple-system,sans-serif}</style><style>${fs.readFileSync(at(a + "board.css"), "utf8")}</style><div id="h"></div>`)
  await page.addScriptTag({ content: fs.readFileSync(at(a + "board.js"), "utf8") })
  await page.evaluate((x) => window.drawBoard(document.getElementById("h"), x, {}), board)
  await settle(page)
  await save(name, page, { x: 0, y: 0, width: 780, height: Math.min(height, await page.evaluate(() => document.body.scrollHeight)) })
  await page.close()
}

const pictures = {
  async projekte() {
    const w = await window_({}, { width: 1180, height: 900 })
    await w.page.route("**/api/session/*/message*", (r) => r.fulfill({ json: { data: [
      { id: "msg_1", type: "user", text: "Fass mir das Kreditportfolio für den Quartalsbericht zusammen.", time: { created: Date.now() - 9000 } },
      { id: "msg_2", type: "assistant", content: [{ type: "text", text: "Das Portfolio umfasst **30 Kredite**. Die größten Risiken:\n\n1. Ein Drittel entfällt auf die Baubranche.\n2. Zwei Kredite haben ein schwaches Rating.\n3. Fünf Kredite laufen im nächsten Quartal aus.\n\nIm Vergleich zum Vorquartal:\n\n| | Q3 | Q4 |\n|---|---|---|\n| Kredite | 28 | 30 |\n| Anteil Bau | 29 % | 31 % |\n| Schwaches Rating | 1 | 2 |\n\nDer Anteil der Baubranche ist also leicht gestiegen. Dazu kommt ein weiterer Kredit mit schwachem Rating.\n\n**Mein Vorschlag:** eine Seite mit den drei Risiken, der Tabelle und einem kurzen Ausblick.\n\nSoll ich daraus eine Seite für den Bericht machen?" }], time: { created: Date.now() - 8000, completed: Date.now() - 1000 } }] } }))
    await w.page.route("**/api/session/*/permission*", (r) => r.fulfill({ json: [] }))
    await w.page.click('[data-chat="ses_a1"]')
    await w.page.waitForSelector("#chat-projekt")
    await settle(w.page)
    // from the heading »Projekte« down, with the start of the chat beside it
    const from = (await box(w.page, '#side-chats')).y, last = await w.page.locator("[data-chat]").last().boundingBox()
    await save("projekte", w.page, { x: 0, y: from - 6, width: 700, height: Math.min(900 - from, last.y + last.height - from + 24) })
    await w.end()
  },
  async "projekt-menue"() {
    const w = await window_()
    await w.page.click('[data-chat="ses_a2"]')
    await w.page.waitForSelector("#chat-projekt")
    await w.page.click("#chat-projekt")
    await w.page.addStyleTag({ content: "iframe{visibility:hidden}" }) // the menu alone, not half a chat behind it
    await settle(w.page)
    const pop = await box(w.page, "#popup"), btn = await box(w.page, "#chat-projekt")
    const r = span(pop, btn)
    await save("projekt-menue", w.page, { x: Math.max(0, btn.x - 24), y: 0, width: 720, height: r.y + r.height + 20 })
    await w.end()
  },
  async "projekt-seite"() {
    const w = await window_({}, { width: 1060, height: 1000 })
    await w.page.hover('[data-pro="prj_k"]')
    await w.page.click('[data-pro-menu="prj_k"]')
    await settle(w.page)
    await w.page.click('#popup button:has-text("Bearbeiten")')
    await w.page.waitForSelector("#pro-model")
    await settle(w.page)
    const main = await box(w.page, "#main")
    await save("projekt-seite", w.page, { x: main.x, y: main.y, width: Math.min(main.width, 800), height: 640 })
    await w.end()
  },
  async onbase() {
    const now = Date.now()
    const w = await window_({ messages: [
      { id: "msg_1", type: "user", text: "Welche Dokumente hat die Muster GmbH in OnBase, und wo steht die Kreditprüfung?", time: { created: now - 9000 } },
      { id: "msg_2", type: "assistant", content: [
        { type: "text", text: "Zur **Muster GmbH** liegen vier Dokumente in OnBase:\n\n| Dokument | Art | Datum |\n|---|---|---|\n| Kreditvertrag 2026 | Vertrag | 12.11.2026 |\n| Jahresabschluss 2025 | Bilanz | 30.06.2026 |\n| Vollmacht Geschäftsführung | Vollmacht | 14.03.2026 |\n| Firmenbuchauszug | Auszug | 02.03.2026 |\n\nDie **Kreditprüfung** liegt seit 18. Dezember bei »Zweite Freigabe«. Davor war sie drei Tage bei »Unterlagen prüfen«." }],
        time: { created: now - 8000, completed: now - 1000 } }] })
    const page = await b.newPage({ viewport: { width: 780, height: 1000 }, deviceScaleFactor: 2 })
    await page.goto(`http://127.0.0.1:${w.srv.port}/__brain/chat?session=ses_custom`)
    await page.waitForSelector("table")
    await settle(page)
    const t = await page.evaluate(() => [...document.querySelectorAll("p")].at(-1).getBoundingClientRect().bottom)
    await save("onbase", page, { x: 0, y: 0, width: 780, height: t + 22 })
    await page.close(); await w.end()
  },
  async ordner() {
    const w = await window_({ choose: "/Volumes/Daten/Arbeit" })
    await w.page.click('[data-go="settings"]')
    await w.page.waitForSelector("#base-pick")
    await w.page.click("#base-pick")
    await w.page.waitForFunction(() => document.querySelector("#base-path").textContent.includes("/Volumes/Daten/Arbeit"))
    await w.page.waitForTimeout(6000) // the toast goes
    await w.page.locator("#base-card").scrollIntoViewIfNeeded()
    await settle(w.page)
    await save("ordner", w.page, around(await box(w.page, "#base-card"), 14))
    await w.end()
  },
  async skills() {
    const w = await window_({ skills: ["Agenten", "Ansichten", "Dokumente gestalten", "Erklären", "Expertengremium", "Infografik", "Mail und Kalender", "Office-Dateien", "Recherche", "Tiefenrecherche", "Übersetzen"] }, { width: 1060, height: 760 })
    await w.page.click('#side-nav [data-go="skills"]')
    await w.page.waitForSelector("[data-fopen]")
    await settle(w.page)
    const main = await box(w.page, "#main")
    await save("skills", w.page, { x: main.x, y: main.y, width: Math.min(800, main.width), height: 520 })
    await w.end()
  },
  tiefenrecherche: () => view("tiefenrecherche", "recherche", { titel: "Wohnbaukredite: Lage und Ausblick", frage: "Wie entwickeln sich Wohnbaukredite in Österreich, und was heißt das für unser Neugeschäft?",
    kurzfassung: [{ aussage: "Die Nachfrage nach Wohnbaukrediten zieht seit dem Frühjahr wieder an.", sicherheit: "gut belegt" }, { aussage: "Unser Neugeschäft wächst langsamer als der Markt.", sicherheit: "gut belegt" }, { aussage: "Fixzinsen bleiben bei neuen Verträgen die häufigste Wahl.", sicherheit: "teilweise belegt" }],
    teilfragen: [{ frage: "Wie hat sich der Markt entwickelt?", befund: "Mehr neue Kredite als im Vorjahr, vor allem für gebrauchte Wohnungen.", sicherheit: "belegt" }, { frage: "Wie steht unser Neugeschäft da?", befund: "Leichtes Plus, stärkste Region ist der Süden.", sicherheit: "belegt" }, { frage: "Was erwarten Fachleute für das nächste Jahr?", befund: "Die Einschätzungen gehen auseinander.", sicherheit: "teilweise" }],
    quellen: [{ titel: "Quartalsbericht Q3.pdf", art: "Datei", datum: "10/2026", wofuer: "Neugeschäft" }, { titel: "Kreditrichtlinien", art: "Wissen", datum: "2026", wofuer: "Vorgaben" }, { titel: "Marktbericht Wohnbau", art: "Web", datum: "11/2026", wofuer: "Marktlage" }] }, 640),
  gremium: () => view("gremium", "gremium", { titel: "Neue Filiale oder mehr Beratung per Video?", frage: "Sollen wir eine neue Filiale eröffnen oder die Videoberatung ausbauen?",
    empfehlung: "Zuerst die Videoberatung ausbauen und nach sechs Monaten entscheiden, ob es die Filiale noch braucht.",
    einig: ["Videoberatung ist schneller und günstiger zu starten.", "Für ältere Kunden bleibt ein Ort in der Nähe wichtig."], strittig: ["Wie viele neue Kunden eine Filiale bringt.", "Ob sechs Monate für eine Entscheidung reichen."],
    positionen: [{ punkt: "Mit Video beginnen", haltungen: { Epos: "ja", Saga: "ja", Elegy: "ja" } }, { punkt: "Filiale jetzt planen", haltungen: { Epos: "nein", Saga: "ja", Elegy: "später" } }],
    meinungen: [{ modell: "Epos", text: "Klein anfangen und messen." }, { modell: "Saga", text: "Beides zugleich planen." }, { modell: "Elegy", text: "Erst Video, dann neu bewerten." }] }, 640),
  async vorschau() {
    const dir = fs.mkdtempSync(path.join(tmp, "v-")), py = process.env.BRAIN_PYTHON || path.join(os.homedir(), ".config/opencode/python-env/venv/bin/python")
    const script = at("../../skills/infografik/scripts/diagramm.py"), D = "/Users/x/Brain/Chats/2026-12-18/Ergebnisse/"
    fs.writeFileSync(path.join(dir, "d.json"), execFileSync(py, [script, "--beispiel"]))
    execFileSync(py, [script, path.join(dir, "d.json")])
    const png = fs.readFileSync(path.join(dir, "d.png")).toString("base64"), now = Date.now()
    const names = [["Kreditantrag.png", ""], ["Kreditliste.xlsx", ""], ["Quartalsbericht.pdf", ""], ["Zusammenfassung.docx", ""]]
    const w = await window_({ files: {
      [D + "Kreditantrag.png"]: { art: "bild", raw: path.join(dir, "d.png"), groesse: 116000 }, [D + "Kreditantrag.svg"]: { art: "bild", raw: path.join(dir, "d.svg"), groesse: 9000 },
      [D + "Kreditliste.xlsx"]: { art: "tabelle", groesse: 14000, inhalt: { art: "tabelle", blaetter: [{ name: "Kredite", zeilen: [["Kunde", "Betrag", "Stand"], ["Muster GmbH", "120.000 €", "offen"], ["Beispiel KG", "80.000 €", "geprüft"], ["Test AG", "45.500 €", "geprüft"], ["Probe OG", "210.000 €", "offen"], ["Demo GmbH", "66.000 €", "geprüft"]] }] } },
      [D + "Quartalsbericht.pdf"]: { art: "pdf", groesse: 240000, inhalt: { art: "pdf", seiten: 1, png } },
      [D + "Zusammenfassung.docx"]: { art: "text", groesse: 21000, inhalt: { art: "text", text: "# Zusammenfassung\n\nDas Portfolio umfasst 30 Kredite. Ein Drittel entfällt auf die Baubranche.\n\n- zwei Kredite mit schwachem Rating\n- fünf laufen im nächsten Quartal aus" } } },
      messages: [{ id: "msg_1", type: "user", text: "Mach mir die Unterlagen für den Quartalsbericht fertig.", time: { created: now - 9000 } },
        { id: "msg_2", type: "assistant", content: [{ type: "text", text: "Die Unterlagen sind fertig:\n\n" + [`- [Kreditantrag.png](${D}Kreditantrag.png) · [SVG](${D}Kreditantrag.svg)`, ...names.slice(1).map(([n]) => `- [${n}](${D}${n})`)].join("\n") }], time: { created: now - 8000, completed: now - 1000 } }] })
    const page = await b.newPage({ viewport: { width: 780, height: 1000 }, deviceScaleFactor: 2 })
    await page.goto(`http://127.0.0.1:${w.srv.port}/__brain/chat?session=ses_custom`)
    await page.waitForFunction(() => document.querySelectorAll(".vs-card").length === 4)
    await settle(page)
    const f = await box(page, ".vs-files"), m = await box(page, ".cv-user")
    await save("vorschau", page, { x: 0, y: Math.max(0, m.y - 16), width: 780, height: f.y + f.height - m.y + 34 })
    await page.close(); await w.end()
  },
  async diagramm() {
    const dir = fs.mkdtempSync(path.join(tmp, "d-")), script = at("../../skills/infografik/scripts/diagramm.py")
    const py = process.env.BRAIN_PYTHON || path.join(os.homedir(), ".config/opencode/python-env/venv/bin/python")
    fs.writeFileSync(path.join(dir, "d.json"), execFileSync(py, [script, "--beispiel"]))
    execFileSync(py, [script, path.join(dir, "d.json")])
    execFileSync("cwebp", ["-quiet", "-q", "82", path.join(dir, "d.png"), "-o", path.join(out, "diagramm.webp")])
    console.log("diagramm")
  },
  async denken() {
    const w = await window_()
    const page = await b.newPage({ viewport: { width: 780, height: 420 }, deviceScaleFactor: 2 })
    await page.route("**/api/model*", (r) => r.fulfill({ json: [{ id: "rhapsody-4.1", providerID: "brain", name: "Rhapsody", variants: ["none", "low", "medium", "high"] }] }))
    await page.goto(`http://127.0.0.1:${w.srv.port}/__brain/chat?session=ses_empty`)
    await page.waitForFunction(() => document.querySelector("#cv-variant") && document.querySelector("#cv-variant").style.display !== "none")
    await page.fill("textarea", "Übersetze diesen Satz ins Englische: Die Unterlagen sind vollständig.").catch(() => {})
    await page.click("#cv-variant")
    await settle(page)
    await save("denken", page, { x: 0, y: 60, width: 780, height: 360 })
    await page.close(); await w.end()
  },
  async belege() {
    const w = await window_({}, { width: 1180, height: 760 }), now = Date.now(), Q = "/Users/x/Brain/Unterlagen/Quartalsbericht.pdf"
    const said = ["Das Neugeschäft stieg im dritten Quartal auf 4,35 Mio. Euro (Quartalsbericht.pdf, S. 2).", "Die Ausfallquote lag bei 1,2 % (Quartalsbericht.pdf, S. 4).", "Der Markt wuchs im selben Zeitraum um 6 %."]
    await w.page.route("**/api/session/*/message*", (r) => r.fulfill({ json: { data: [
      { id: "msg_1", type: "user", text: "Wie lief das dritte Quartal im Vergleich zum Markt?", time: { created: now - 9000 } },
      { id: "msg_2", type: "assistant", content: [{ type: "text", text: said.join("\n\n") }], time: { created: now - 8000, completed: now - 1000 } }] } }))
    await w.page.route("**/api/session/*/permission*", (r) => r.fulfill({ json: [] }))
    await w.page.click('[data-chat="ses_a1"]')
    await w.page.waitForFunction(() => state.frame && state.frame.ready && document.querySelector("#chat-belege"))
    await settle(w.page)
    w.srv.windowEvent("belege", { sessionID: "ses_a1", entry: { kind: "pruefung", messageID: "msg_2", at: new Date(now).toISOString(), status: "fertig", art: "zitate", geprueft: 3, gesamt: 3, counts: { belegt: 0, zitiert: 2, ohne: 1, widerspruch: 0 },
      summary: "2 mit Quelle · 1 ohne Quellenangabe", dateien: [], aussagen: said.map((text, i) => ({ text, status: i < 2 ? "zitiert" : "ohne" })) } })
    await settle(w.page)
    await w.page.click("#chat-belege")
    await w.page.waitForSelector("#popup.bel-pop")
    await settle(w.page)
    const main = await box(w.page, "#main"), pop = await box(w.page, "#popup")
    await save("belege", w.page, { x: 268, y: 0, width: 1180 - 268, height: Math.max(420, Math.min(700, pop.y + pop.height + 18)) })
    await w.end()
  },
  async office() {
    const dir = fs.mkdtempSync(path.join(tmp, "o-")), py = process.env.BRAIN_PYTHON || path.join(os.homedir(), ".config/opencode/python-env/venv/bin/python")
    fs.writeFileSync(path.join(dir, "d.md"), `---
title: Quartalsbericht
organisation: Muster Bank
---
# Das Neugeschäft wächst in jedem Quartal

::: kpi
12,2 Mio. € | Neugeschäft | + 18 % | coins
615 | Neue Kunden | + 9 % | users
:::

::: chart bar Neugeschäft je Quartal in Mio. €
Q1 | 2,4
Q2 | 2,8
Q3 | 3,2
Q4 | 3,8
:::
`)
    execFileSync(py, [at("../../skills/office-create/scripts/mkdoc.py"), path.join(dir, "d.md"), "--to", "pptx", "--out", dir], { stdio: "inherit" })
    execFileSync("soffice", ["--headless", "--convert-to", "pdf", "--outdir", dir, path.join(dir, "d.pptx")], { stdio: "ignore" })
    execFileSync(py, ["-c", "import sys,pypdfium2 as p; p.PdfDocument(sys.argv[1])[1].render(scale=1.6).to_pil().save(sys.argv[2])", path.join(dir, "d.pdf"), path.join(dir, "d.png")])
    execFileSync("cwebp", ["-quiet", "-q", "82", path.join(dir, "d.png"), "-o", path.join(out, "office.webp")])
    console.log("office")
  },
  async excel() {
    const dir = fs.mkdtempSync(path.join(tmp, "x-")), py = process.env.BRAIN_PYTHON || path.join(os.homedir(), ".config/opencode/python-env/venv/bin/python")
    const B = ["Bau", "Handel", "Gastronomie", "Industrie", "Immobilien"], rows = Array.from({ length: 60 }, (_, i) => [B[[0, 0, 0, 1, 1, 2, 3, 4, 1, 0, 3][i % 11]], 40000 + ((i * 7919) % 90) * 5000, [2, 3, 3, 1, 4, 3, 5][i % 7]])
    fs.writeFileSync(path.join(dir, "k.json"), JSON.stringify({ datei: "k.xlsx", blaetter: [
      { name: "Übersicht", titel: "Kredite nach Branche und Rating", ergebnisse: [["Kredite", "=COUNT(Daten[Betrag])", "zahl"], ["Volumen", "=SUM(Daten[Betrag])", "eur0"]],
        tabellen: [{ name: "Branchen", titel: "Je Branche", je: "Daten[Branche]", sortiert: "-Volumen", summe: ["Anzahl", "Volumen", "Anteil"], spalten: [["Anzahl", "=COUNTIF(Daten[Branche],[Branche])", "zahl"], ["Volumen", "=SUMIF(Daten[Branche],[Branche],Daten[Betrag])", "eur0"], ["Anteil", "=[Volumen]/SUM(Daten[Betrag])", "prozent"]] },
          { name: "Ratings", titel: "Je Rating", je: "Daten[Rating]", summe: ["Volumen"], spalten: [["Anzahl", "=COUNTIF(Daten[Rating],[Rating])", "zahl"], ["Volumen", "=SUMIF(Daten[Rating],[Rating],Daten[Betrag])", "eur0"]], hervorheben: [{ wenn: "[Rating]=5", farbe: "rot" }] }],
        diagramm: { art: "balken", titel: "Volumen je Branche", aus: "Branchen", x: "Branche", y: ["Volumen"] } },
      { name: "Daten", tabelle: { daten: rows, spalten: [["Branche"], ["Betrag", "eur0"], ["Rating"]] } }] }))
    execFileSync(py, [at("../../skills/excel/scripts/excel.py"), "k.json"], { cwd: dir, stdio: "ignore" })
    execFileSync("soffice", ["--headless", "--convert-to", "pdf", "--outdir", dir, path.join(dir, "k.xlsx")], { stdio: "ignore" })
    execFileSync(py, ["-c", "import sys,pypdfium2 as p\nim=p.PdfDocument(sys.argv[1])[0].render(scale=2.2).to_pil()\nfrom PIL import ImageChops,Image\nb=ImageChops.difference(im.convert('RGB'),Image.new('RGB',im.size,'white')).getbbox()\nim.crop((b[0]-30,b[1]-30,b[2]+30,b[3]+30)).save(sys.argv[2])", path.join(dir, "k.pdf"), path.join(dir, "k.png")])
    execFileSync("cwebp", ["-quiet", "-q", "84", path.join(dir, "k.png"), "-o", path.join(out, "excel.webp")])
    console.log("excel")
  },
  async auswerten() {
    const now = Date.now(), w = await window_({ messages: [
      { id: "msg_1", type: "user", text: "Was hat sich in kredite.xlsx seit dem Vormonat geändert, und welche Branche ist jetzt die größte?", time: { created: now - 9000 } },
      { id: "msg_2", type: "assistant", content: [{ type: "text", text: "Das Volumen stieg um **102.000 €** auf 112,5 Mio. €:\n\n| Veränderung | Kredite | Betrag |\n|---|---|---|\n| Neu | 3 | + 327.000 € |\n| Entfallen | 2 | − 125.000 € |\n| Betrag gesenkt | 4 | − 100.000 € |\n\nDie größte Branche ist jetzt **Dienstleistung** mit 21,0 Mio. € (18,7 %), knapp vor Bau mit 20,6 Mio. €." }],
        time: { created: now - 8000, completed: now - 1000 } }] })
    const page = await b.newPage({ viewport: { width: 780, height: 1000 }, deviceScaleFactor: 2 })
    await page.goto(`http://127.0.0.1:${w.srv.port}/__brain/chat?session=ses_custom`)
    await page.waitForSelector("table")
    await settle(page)
    const t = await page.evaluate(() => [...document.querySelectorAll("p")].at(-1).getBoundingClientRect().bottom)
    await save("auswerten", page, { x: 0, y: 0, width: 780, height: t + 22 })
    await page.close(); await w.end()
  },
  async scans() {
    const now = Date.now(), w = await window_({ messages: [
      { id: "msg_1", type: "user", text: "Lies den eingescannten Vertrag_Muster.pdf: Zinssatz, Betrag und Kündigungsfrist?", time: { created: now - 9000 } },
      { id: "msg_2", type: "assistant", content: [{ type: "text", text: "Aus dem Scan (6 Seiten, mit Texterkennung gelesen):\n\n| Punkt | Wert | Seite |\n|---|---|---|\n| Betrag | 920.000 € | 2 |\n| Zinssatz | 5,10 % | 2 |\n| Kündigungsfrist | 6 Monate | 5 |\n\nPrüfe diese Werte bitte noch am Original." }],
        time: { created: now - 8000, completed: now - 1000 } }] })
    const page = await b.newPage({ viewport: { width: 780, height: 1000 }, deviceScaleFactor: 2 })
    await page.goto(`http://127.0.0.1:${w.srv.port}/__brain/chat?session=ses_custom`)
    await page.waitForSelector("table")
    await settle(page)
    const t = await page.evaluate(() => [...document.querySelectorAll("p")].at(-1).getBoundingClientRect().bottom)
    await save("scans", page, { x: 0, y: 0, width: 780, height: t + 22 })
    await page.close(); await w.end()
  },
  async bilder() {
    const now = Date.now(), D = "/Users/x/Brain/Chats/2026-12-24/Ergebnisse/", raw = path.join(tmp, "balken.svg")
    const bars = [["Bau", 20.6], ["Dienstleistung", 21.0], ["Handel", 17.4], ["Industrie", 15.2], ["Tourismus", 12.9]]
    fs.writeFileSync(raw, `<svg xmlns="http://www.w3.org/2000/svg" width="1100" height="430" font-family="Helvetica,Arial" font-size="22"><rect width="1100" height="430" fill="#fff"/>` +
      bars.map(([n, v], i) => `<text x="190" y="${66 + i * 74}" text-anchor="end" fill="#444">${n}</text><rect x="210" y="${40 + i * 74}" width="${v * 36}" height="40" rx="5" fill="#0f8b8d"/><text x="${224 + v * 36}" y="${68 + i * 74}" fill="#222">${String(v.toFixed(1)).replace(".", ",")}</text>`).join("") + "</svg>")
    const w = await window_({ files: { [D + "branchen.svg"]: { art: "bild", raw } }, messages: [
      { id: "msg_1", type: "user", text: "Zeig mir das Kreditvolumen je Branche als Diagramm.", time: { created: now - 9000 } },
      { id: "msg_2", type: "assistant", content: [{ type: "text", text: `Dienstleistung liegt knapp vor Bau (Beträge in Mio. €):\n\n![Kreditvolumen je Branche](${D}branchen.svg)\n\nZusammen machen beide fast die Hälfte aus.` }],
        time: { created: now - 8000, completed: now - 1000 } }] })
    const page = await b.newPage({ viewport: { width: 780, height: 1000 }, deviceScaleFactor: 2 })
    await page.goto(`http://127.0.0.1:${w.srv.port}/__brain/chat?session=ses_custom`)
    await page.waitForSelector(".vs-pic img")
    await settle(page)
    const t = await page.evaluate(() => [...document.querySelectorAll(".cv-text p")].at(-1).getBoundingClientRect().bottom)
    await save("bilder", page, { x: 0, y: 0, width: 780, height: t + 22 })
    await page.close(); await w.end()
  },
  async erklaerseite() {
    const dir = fs.mkdtempSync(path.join(tmp, "e-")), script = at("../../make-it-click/skills/make-it-click/scripts/seite.py")
    fs.writeFileSync(path.join(dir, "e.json"), execFileSync("python3", [script, "--beispiel"]))
    execFileSync("python3", [script, path.join(dir, "e.json")])
    const page = await b.newPage({ viewport: { width: 1000, height: 960 }, deviceScaleFactor: 1.6 })
    await page.goto("file://" + path.join(dir, "e.html"))
    await settle(page)
    await save("erklaerseite", page, { x: 0, y: 0, width: 1000, height: 945 })
    await page.close()
  },
  async "unter-agenten"() {
    const w = await window_()
    const agents = [{ id: "s1", name: "Rechercheur", state: "running", running: true, seconds: 74, task: "Marktberichte zu Wohnbaukrediten suchen und zusammenfassen" },
      { id: "s2", name: "Rechercheur", state: "running", running: true, seconds: 51, task: "Eigene Quartalsberichte nach dem Neugeschäft durchsehen" },
      { id: "s3", name: "Prüfer", state: "done", running: false, seconds: 38, task: "Zahlen der Kurzfassung mit den Quellen vergleichen" }]
    await w.page.route("**/api/chat/subagents", (r) => r.fulfill({ json: { agents } }))
    await w.page.click('[data-chat="ses_a1"]')
    await w.page.waitForSelector("#chat-unter:not([hidden])")
    await w.page.click("#chat-unter")
    await w.page.waitForSelector(".sub-list")
    await settle(w.page)
    const d = await box(w.page, ".pii-sheet")
    await save("unter-agenten", w.page, around(d, 18))
    await w.end()
  },
}

fs.mkdirSync(out, { recursive: true })
for (const [name, make] of Object.entries(pictures)) if (!only.length || only.includes(name)) await make().catch((e) => { console.error(name + ": " + String(e.message).slice(0, 500)); process.exitCode = 1 })
await b.close()
fs.rmSync(tmp, { recursive: true, force: true })
