// Draws themes-mockup.html (repository root) from the real app: starts the stand-in server
// (server.mjs) on setup/ui, opens window, chat view and »Einstellungen → Darstellung« in Chrome
// without a screen and copies their page structure into the mockup. The mockup then draws it with
// setup/ui's own files (themes.css, hello.css, app.css, chatview.css, fonts.css), so a changed token shows
// there at once; run this again only when the window's structure changes.
//
//   cd tools/themes && npm install && node mockup.mjs
//   CHROME=/path/to/chrome node mockup.mjs   (default: Google Chrome under /Applications)
import { chromium } from "playwright-core"
import { writeFileSync } from "node:fs"
import path from "node:path"
import { fileURLToPath } from "node:url"
import { start } from "./server.mjs"

const HERE = path.dirname(fileURLToPath(import.meta.url))
const REPO = path.resolve(HERE, "../..")
const OUT = process.argv[2] || path.join(REPO, "themes-mockup.html")
const CHROME = process.env.CHROME || "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"
const UI = "setup/ui/"
const wait = (ms) => new Promise((r) => setTimeout(r, ms))

const srv = await start(path.join(REPO, "setup/ui"), 0)
const B = `http://127.0.0.1:${srv.port}`
const browser = await chromium.launch({ executablePath: CHROME, headless: true })
let snap
try {
  srv.set({ short: true, scheme: "light", look: "brain" })
  const page = await (await browser.newContext({ viewport: { width: 1280, height: 780 }, colorScheme: "light" })).newPage()
  await page.goto(`${B}/`); await wait(800)
  await page.evaluate(() => go({ kind: "chat", id: "ses_a1" })); await wait(1800)
  // a page's structure without its scripts; data-theme/-scheme/-os and inline styles of <html> are set by the mockup
  const take = () => {
    const body = document.body.cloneNode(true)
    body.querySelectorAll("script").forEach((s) => s.remove())
    body.querySelectorAll("iframe#chat-frame").forEach((f) => { f.removeAttribute("src"); f.setAttribute("data-mock", "chat") })
    const html = Array.from(document.documentElement.attributes).filter((a) => !["data-theme", "data-scheme", "data-os", "style"].includes(a.name)).map((a) => [a.name, a.value])
    return { html, body: body.innerHTML, bodyClass: document.body.className }
  }
  const win = await page.evaluate(take)
  const fr = page.frames().find((f) => f.url().includes("/__brain/chat"))
  if (!fr) throw new Error("chat view not found")
  await fr.evaluate(() => { document.getElementById("cv-scroll").scrollTop = 0 })
  const chat = await fr.evaluate(take)
  // the empty chat with its greeting (hello.js): the window again, with an empty chat open
  await page.evaluate(() => go({ kind: "chat", id: "ses_empty" })); await wait(1800)
  const fr2 = page.frames().find((f) => f.url().includes("/__brain/chat"))
  const empty = await fr2.evaluate(take)
  const winEmpty = await page.evaluate(take)
  // the start page (no chat open): the same greeting as the empty chat
  await page.evaluate(() => go({ kind: "home" })); await wait(1200)
  const home = await page.evaluate(take)
  await page.setViewportSize({ width: 1280, height: 1400 })
  await page.evaluate(() => go({ kind: "settings" })); await wait(900)
  const set = await page.evaluate(() => {
    const card = document.getElementById("theme-pick").closest("section.card")
    let node = card.cloneNode(true)
    const pane = card.closest(".pane")
    // keep the ancestors (without their other children) up to the pane, so the same rules apply
    for (let p = card.parentElement; p && p !== pane.parentElement; p = p.parentElement) {
      const c = p.cloneNode(false); c.appendChild(node); node = c
    }
    return { body: node.outerHTML, width: Math.round(pane.getBoundingClientRect().width) }
  })
  snap = { win, chat, set, empty, winEmpty, home }
} finally {
  await browser.close()
  srv.close()
}

const esc = (s) => String(s).replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&quot;").replace(/'/g, "&#x27;")
const attrs = (pairs, extra) => [...pairs.map(([k, v]) => `${k}="${esc(v)}"`), ...extra].join(" ")

// the script inside each frame: takes the theme and light/dark from the page around it, passes it on
const INNER = `<script>
addEventListener('message', function (e) {
  var d = e.data; if (!d || !d.mock) return;
  var h = document.documentElement; h.setAttribute('data-theme', d.theme); h.setAttribute('data-scheme', d.scheme);
  document.querySelectorAll('.th-pv').forEach(function (p) { p.setAttribute('data-scheme', d.scheme); });
  document.querySelectorAll('#theme-pick .th').forEach(function (b) { var on = b.dataset.look === d.theme; b.classList.toggle('on', on); b.setAttribute('aria-pressed', on); });
  document.querySelectorAll('#scheme-seg button').forEach(function (b) { b.classList.toggle('on', b.dataset.scheme === d.pref); });
  document.querySelectorAll('iframe').forEach(function (f) { if (f.contentWindow) f.contentWindow.postMessage(d, '*'); });
  // the greeting's picture belongs to the theme (hello.js draws it)
  if (window.brainHello) document.querySelectorAll('.hello-art').forEach(function (a) { a.innerHTML = brainHello.art(d.theme); });
  size();
});
// the settings take the width the window leaves beside the sidebar of the theme (--side-w)
function size() { parent.postMessage({ mockHeight: document.documentElement.scrollHeight, mockWidth: 1280 - parseFloat(getComputedStyle(document.documentElement).getPropertyValue('--side-w')), id: document.documentElement.id }, '*'); }
document.addEventListener('click', function (e) {
  var t = e.target.closest && e.target.closest('#theme-pick .th, #scheme-seg button'); if (!t) return;
  parent.postMessage(t.dataset.look ? { mockPick: t.dataset.look } : { mockPref: t.dataset.scheme }, '*');
});
if (/Mac/.test(navigator.platform || '')) document.documentElement.setAttribute('data-os', 'mac');
addEventListener('load', size);
</script>`

function page(pairs, css, body, bodyClass, rootId) {
  const links = css.map((c) => `<link rel="stylesheet" href="${UI}${c}">`).join("")
  const extra = ['data-theme="brain"', 'data-scheme="light"', `id="${rootId}"`]
  return `<!DOCTYPE html><html ${attrs(pairs, extra)}><head><meta charset="utf-8">${links}</head>` +
    `<body class="${esc(bodyClass)}">${body}${INNER}</body></html>`
}

const chatDoc = page(snap.chat.html, ["fonts.css", "themes.css", "hello.css", "chatview.css"], snap.chat.body, snap.chat.bodyClass, "m-chat")
const winBody = snap.win.body.replace('data-mock="chat"', () => `data-mock="chat" srcdoc="${esc(chatDoc)}"`)
if (winBody === snap.win.body) throw new Error("chat frame not found")
const winDoc = page(snap.win.html, ["fonts.css", "themes.css", "hello.css", "app.css"], winBody, snap.win.bodyClass, "m-win")
// the window with an empty chat: the greeting, its picture drawn anew for each theme
const emptyDoc = page(snap.empty.html, ["fonts.css", "themes.css", "hello.css", "chatview.css"], snap.empty.body + `<script src="${UI}hello.js"></script>`, snap.empty.bodyClass, "m-empty")
const winEmptyBody = snap.winEmpty.body.replace('data-mock="chat"', () => `data-mock="chat" srcdoc="${esc(emptyDoc)}"`)
if (winEmptyBody === snap.winEmpty.body) throw new Error("chat frame not found (empty chat)")
const winEmptyDoc = page(snap.winEmpty.html, ["fonts.css", "themes.css", "hello.css", "app.css"], winEmptyBody, snap.winEmpty.bodyClass, "m-winempty")
// the start page: its picture drawn anew for each theme as well
const homeDoc = page(snap.home.html, ["fonts.css", "themes.css", "hello.css", "app.css"], snap.home.body + `<script src="${UI}hello.js"></script>`, snap.home.bodyClass, "m-home")
// the settings alone: as in the 1280 px window (main's padding depends on the window's width)
const setDoc = page(snap.win.html, ["fonts.css", "themes.css", "hello.css", "app.css"],
  "<style>html,body{height:auto;min-height:0;overflow:hidden}.pane{height:auto;overflow:visible}main{padding-left:44px;padding-right:44px}</style>" + snap.set.body,
  snap.win.bodyClass, "m-set")

const TOP = `<!DOCTYPE html>
<html lang="de">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Brain Agent – Themes (Mockup)</title>
<!-- The mockup shows the real state: the window, the chat view and the »Darstellung« card are copies
     of the real app's page (Brain Agent, setup/ui), drawn with its own files – setup/ui/themes.css
     (all tokens), app.css, chatview.css and the fonts in setup/ui/fonts/. Open it from the repository
     root. A new theme or a changed token goes into themes.css (and themes.json); the mockup follows. -->
<style>
/* ===== Mockup-Rahmen (nicht Teil des Produkts) ===== */
*{box-sizing:border-box}
html,body{margin:0}
body{background:#d9d7d2;font:14px/1.45 -apple-system,BlinkMacSystemFont,"Segoe UI",system-ui,sans-serif;color:#222;}
.bar{display:flex;gap:16px;align-items:center;flex-wrap:wrap;padding:12px 20px;background:#2b2b2b;color:#eee;position:sticky;top:0;z-index:5}
.bar b{font-weight:600}
.seg{display:inline-flex;background:#3a3a3a;border-radius:9px;padding:3px;gap:2px}
.seg button{border:0;background:transparent;color:#ddd;padding:6px 12px;border-radius:7px;font:inherit;cursor:pointer}
.seg button.on{background:#f2f2f2;color:#111}
.note{color:#aaa;font-size:12.5px}
.stage{padding:24px;display:flex;justify-content:center}
.win{width:1280px;height:780px;border:0;border-radius:12px;box-shadow:0 20px 60px rgba(0,0,0,.25);display:block;background:#fff}
.settings{width:%SETW%px;height:400px;border:0;border-radius:12px;box-shadow:0 10px 30px rgba(0,0,0,.15);display:block;background:#fff}
.cap{color:#555;font-size:13px;margin:0 0 8px}
.col{display:flex;flex-direction:column;align-items:flex-start}
</style>
</head>
<body>
<div class="bar">
  <b>Brain Agent – Themes (Mockup)</b>
  <div class="seg" id="themes">
    <button data-t="brain" class="on">Brain</button>
    <button data-t="warm">Warm</button>
    <button data-t="klar">Klar</button>
    <button data-t="fluent">Fluent</button>
    <button data-t="violett">Violett</button>
    <button data-t="petrol">Petrol</button>
    <button data-t="rund">Rund</button>
    <button data-t="graphit">Graphit</button>
  </div>
  <div class="seg" id="modes">
    <button data-m="light" class="on">Hell</button>
    <button data-m="dark">Dunkel</button>
  </div>
  <span class="note" id="vorbild">Vorbild: bisheriger Stand</span>
</div>
`

const BOTTOM = `
<script>
const VORBILD = { brain: "bisheriger Stand", warm: "Claude", klar: "ChatGPT", fluent: "Microsoft Copilot", violett: "Lumo", petrol: "Perplexity", rund: "Gemini", graphit: "Raycast AI" };
const st = { theme: "brain", mode: "light", pref: "light" };
const frames = () => [document.getElementById("win"), document.getElementById("empty"), document.getElementById("home"), document.getElementById("set")];
function set(t, m, pref) {
  if (t) st.theme = t;
  if (m) { st.mode = m; st.pref = pref || m; }
  document.querySelectorAll("#themes button").forEach(b => b.classList.toggle("on", b.dataset.t === st.theme));
  document.querySelectorAll("#modes button").forEach(b => b.classList.toggle("on", b.dataset.m === st.mode));
  document.getElementById("vorbild").textContent = "Vorbild (nur im Plan, nicht im Programm): " + VORBILD[st.theme];
  const msg = { mock: 1, theme: st.theme, scheme: st.mode, pref: st.pref };
  frames().forEach(f => f.contentWindow && f.contentWindow.postMessage(msg, "*"));
}
document.getElementById("themes").onclick = e => e.target.dataset.t && set(e.target.dataset.t);
document.getElementById("modes").onclick = e => e.target.dataset.m && set(null, e.target.dataset.m);
addEventListener("message", e => {
  const d = e.data || {};
  if (d.mockPick) set(d.mockPick);
  if (d.mockPref) set(null, d.mockPref === "auto" ? (matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light") : d.mockPref, d.mockPref);
  if (d.mockHeight && d.id === "m-set") { const f = document.getElementById("set"); f.style.width = d.mockWidth + "px"; f.style.height = d.mockHeight + "px"; }
});
frames().forEach(f => f.addEventListener("load", () => set()));
</script>
</body>
</html>
`

const out = TOP.replace("%SETW%", String(snap.set.width)) +
  '<div class="stage"><div class="col"><div class="cap">Fenster mit Chat</div>' +
  `<iframe class="win" id="win" title="Fenster" srcdoc="${esc(winDoc)}"></iframe></div></div>\n` +
  '<div class="stage"><div class="col"><div class="cap">Leerer Chat mit Begrüßung</div>' +
  `<iframe class="win" id="empty" title="Leerer Chat" srcdoc="${esc(winEmptyDoc)}"></iframe></div></div>\n` +
  '<div class="stage"><div class="col"><div class="cap">Startseite (kein Chat offen)</div>' +
  `<iframe class="win" id="home" title="Startseite" srcdoc="${esc(homeDoc)}"></iframe></div></div>\n` +
  '<div class="stage"><div class="col"><div class="cap">Einstellungen → Darstellung</div>' +
  `<iframe class="settings" id="set" title="Einstellungen" srcdoc="${esc(setDoc)}"></iframe></div></div>\n` +
  BOTTOM
writeFileSync(OUT, out)
console.log("geschrieben:", OUT, out.length, "Zeichen")
