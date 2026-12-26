// Stand-in for Brain Agent's window service, for the themes mockup (mockup.mjs) and screenshots:
// serves setup/ui from disk with fixed answers (a few chats, one chat with a question, the theme list).
// Only on 127.0.0.1, nothing is written.
//
//   node server.mjs [port]      then open http://127.0.0.1:<port>/
//   /__set?scheme=light|dark&look=<theme>&short=1&name=Anna   switches light/dark, the theme, a shorter
//   chat and the first name of the greeting (empty: none); the empty chat is ses_empty, a finished
//   answer with many steps ses_steps (set({ thinking: "current"|"show"|"hide" }) for »Denken im Chat«);
//   set({ fragen: [{id, items}] }): questions of the content check the chat view takes over RPC;
//   set({ fundstellen: {...} }): what »Mehr zeigen« gets (method fundstellen);
//   set({ fragenFrom: <ms> }): until then »fragen« answers 400 (the chat's folder still loading) and
//   no event comes; set({ messages: [...] }): the messages of ses_custom
//   /__set?ctx=30&budget=21   the context of the chat in % of 128.000 and the budget used today in %
//   (title bar, kontext.js); set({ usage, costs }) for other numbers
//   set({ belege: {entries, berichte} }): what GET /api/belege answers (title bar »Belege«, belege.js);
//   set({ projekte: { projekte, standard, chats: { <chat>: <project> } } }): projects (projekte.go); what the
//   window sends to them is kept and answered (saved().posts), as the service does
//   windowEvent(kind, data): one event of the service to the window (/api/events), e.g. "belege"
import http from "node:http"
import { readFileSync, existsSync, statSync } from "node:fs"
import path from "node:path"
import { fileURLToPath } from "node:url"

const now = Date.parse("2026-12-18T10:00:00Z")
const chats = [
  { id: "ses_a1", title: "Kreditportfolio Q4 zusammenfassen", updated: now - 60e3, created: now - 3600e3, directory: "/Users/x/Brain/Chats/2026-12-18" },
  { id: "ses_a2", title: "Mail an Frau Nováková", updated: now - 7200e3, created: now - 7200e3 },
  { id: "ses_a3", title: "Übersetzung Vertrag EN", updated: now - 86400e3 * 1.2, created: now - 86400e3 * 1.2 },
  { id: "ses_a4", title: "Präsentation Vorstand", updated: now - 86400e3 * 3, created: now - 86400e3 * 3 },
]
const status = {
  overall: "ok", headline: "Alles bereit", applied: 217, channel: "beta", manifest: { serial: 217 },
  cli: { installed: "2.6.4", want: "2.6.4" }, agent_running: true, agent: { state: "running" },
  user: { display_name: "Abnahme Mac", teams: ["Test"] }, service: { running: true, sessions: 0 }, config: { exists: true, valid: true },
  checks: [{ ok: true, text: "LLM-Router: erreichbar" }, { ok: false, text: "PII-Dienst: nicht erreichbar" }], plugins: [], deviations: [], auto_update: true,
}
const question = { id: "msg_001", type: "user", text: "Fasse die Datei Kreditportfolio-Q4.xlsx zusammen und schreib Frau [[PERSON_1]] eine kurze Mail mit den drei größten Risiken.", files: [{ name: "Kreditportfolio-Q4.xlsx" }] }
const tools = [
  { type: "tool", id: "c1", name: "read", state: { status: "completed", input: { path: "Kreditportfolio-Q4.xlsx" } } },
  { type: "tool", id: "c2", name: "bash", state: { status: "completed", input: { command: "python3 xlsx_summary.py", description: "python3 xlsx_summary.py" } } },
]
const risks = "Das Portfolio umfasst **30 Kredite** mit einem Volumen von 48,2 Mio. €. Die drei größten Risiken:\n\n1. Konzentration auf die Branche Bau (31 %)\n2. Zwei Kredite mit Rating unter B\n3. Auslaufende Sicherheiten bei 4 Engagements bis März\n\n```text\nVolumen gesamt   48.200.000 €\nDurchschnitt      1.606.667 €\n```\n\n"
const long = [question, { id: "msg_002", type: "assistant", content: [
  { type: "reasoning", text: "Ich lese die Datei und fasse zusammen." }, ...tools,
  { type: "text", text: risks + "| Branche | Anteil |\n|---|---|\n| Bau | 31 % |\n| Handel | 22 % |\n\n> Hinweis: Werte gerundet.\n\nDen Mailentwurf lege ich in [Ergebnisse/Mail-Risiken.docx](Ergebnisse/Mail-Risiken.docx) ab. Mit `inline code`." },
  { type: "tool", id: "c3", name: "bash", state: { status: "running", input: { command: "rm Ergebnisse/alt-entwurf.docx", description: "rm Ergebnisse/alt-entwurf.docx" } } },
] }]
const short = [question, { id: "msg_002", type: "assistant", content: [
  { type: "reasoning", text: "Ich lese die Datei." }, ...tools,
  { type: "text", text: risks + "Den Mailentwurf lege ich in [Ergebnisse/Mail-Risiken.docx](Ergebnisse/Mail-Risiken.docx) ab." },
  { type: "tool", id: "c3", name: "bash", state: { status: "completed", input: { command: "rm Ergebnisse/alt-entwurf.docx", description: "rm Ergebnisse/alt-entwurf.docx" } } },
] }]
// a finished answer with many steps (ses_steps): folded into one line by chatgroups.js
const step = (id, name, input, status = "completed") => ({ type: "tool", id, name, state: { status, input } })
const steps = [{ id: "msg_101", type: "user", text: "Wie hat sich der EZB-Leitzins 2026 entwickelt? Rechne mir die Zinslast für unser Portfolio nach." },
  { id: "msg_102", type: "assistant", content: [
    { type: "reasoning", text: "Ich suche zuerst die aktuellen Zinsentscheide und lese dann die offizielle Seite." },
    step("s1", "websearch", { query: "EZB Leitzins Entscheid Dezember 2026" }),
    step("s2", "websearch", { query: "EZB Einlagensatz 2026 Verlauf" }),
    step("s3", "websearch", { query: "EZB Pressemitteilung geldpolitische Beschlüsse" }),
    step("s4", "websearch", { query: "Hauptrefinanzierungssatz aktuell" }),
    step("s5", "webfetch", { url: "https://www.ecb.europa.eu/press/pr/html/index.de.html" }),
    { type: "reasoning", text: "Jetzt rechne ich die Zinslast mit den Werten aus der Datei nach." },
    step("s6", "bash", { command: "python3 zinslast.py --satz 2.15", description: "Zinslast berechnen" }),
    step("s7", "bash", { command: "python3 zinslast.py --satz 2.40", description: "Vergleich mit dem Vorjahr" }, "error"),
    step("s8", "bash", { command: "python3 zinslast.py --satz 2.40 --jahr 2025", description: "Vergleich mit dem Vorjahr" }),
    { type: "text", text: "Die EZB hat den Einlagensatz 2026 zweimal gesenkt und liegt jetzt bei **2,15 %**.\n\n| Jahr | Satz | Zinslast |\n|---|--:|--:|\n| 2025 | 2,40 % | 1,16 Mio. € |\n| 2026 | 2,15 % | 1,04 Mio. € |\n\nDie Zinslast des Portfolios sinkt damit um rund **120.000 €** im Jahr." },
  ] }]
const perms = [{ id: "per_1", action: "bash", message: "Dieser Befehl löscht eine Datei.", resources: ["rm Ergebnisse/alt-entwurf.docx"], save: ["bash"], source: { id: "c3" } }]
// The chat's context (chat_usage.go) at a share of 128.000 tokens, and »Meine Kosten« with a budget
// whose day is used to a share (router key_budget.py): the title bar's pill, amount and ring.
export function usageAt(pct) {
  const limit = 128000, used = Math.round(limit * pct / 100)
  return { used, limit, buffer: 19200, fixed: Math.min(used, 14800), last: "msg_002", cost_usd: 0.27, router: true, router_eur: 0.23,
    router_usd: 0.27, usd_per_eur: 1.17, compacted: pct >= 70 ? Date.now() - 4 * 60e3 : 0, model: "brain/rhapsody-4.1", local: false,
    // the chat's tokens by kind (chat_kinds.go), priced as the prices below – about the router's 0,27 $
    kinds: kind(PRICES, { input: 310000, reasoning: 52000, output: 96000, cache_read: 2900000, cache_write: 120000 }), prices: PRICES }
}
const PRICES = { input: 0.28, output: 0.42, reasoning: 0.42, cache_read: 0.028, cache_write: 0.3 }
function kind(prices, tokens) {
  return Object.fromEntries(Object.entries(tokens).map(([k, n]) => [k, { tokens: n, usd: n * prices[k] / 1e6 }]))
}
export function costsAt(pct) {
  const day = 24, spent = Math.round(day * pct) / 100
  const period = (k, extra, days) => ({ spent_eur: spent + extra, guide_eur: day * days, working_days: days })
  return { scope: "user", currency: "USD", complete: true,
    periods: { today: { cost_usd: spent * 1.17, requests: 12 }, week: { cost_usd: (spent + 31) * 1.17 }, last_7_days: { cost_usd: (spent + 40) * 1.17 }, last_30_days: { cost_usd: (spent + 150) * 1.17 } },
    budget: { state: "running", usd_per_eur: 1.17, amount_eur: 2400, spent_eur: 900, per_working_day_eur: day,
      me: { today: period("today", 0, 1), week: period("week", 31, 3), last_7_days: period("7", 40, 5), last_30_days: period("30", 150, 20) } } }
}
const PRO_OPTIONS = { dsgvo: true, dsgvoAuto: false, belege: "recherche", fehlt: ["Konnektoren"], konnektoren: [], connectors: [],
  modelle: [{ id: "rhapsody", providerID: "brain", name: "Rhapsody", variants: ["high", "low"] }, { id: "epos", providerID: "brain", name: "Epos", variants: ["high", "low", "medium"] }, { id: "canto", providerID: "brain", name: "Canto", variants: [] }],
  skills: [{ name: "office", title: "Office-Dateien", description: "Word, Excel und PowerPoint lesen und ändern", preset: true }, { name: "tiefenrecherche", title: "Tiefenrecherche", description: "Gründlich recherchieren", preset: false }],
  wissen: [{ name: "Kreditrichtlinien", description: "Interne Regeln", preset: false }] }
const TYPES = { ".css": "text/css", ".js": "application/javascript", ".json": "application/json", ".woff2": "font/woff2", ".ttf": "font/ttf", ".svg": "image/svg+xml", ".png": "image/png" }

export function start(ui, port = 0) {
  const st = { thinking: "current", short: false, scheme: "light", look: "", name: "Anna", statusEvery: 5000, postDelay: 0, areas: true, fragen: [], got: [], posts: [],
    usage: usageAt(42), costs: costsAt(21), pro: { projekte: [], standard: "", chats: {} }, extra: [], ask: false }
  const look = () => st.look || "brain"
  const send = (res, code, type, body) => { res.writeHead(code, { "Content-Type": type, "Cache-Control": "no-store" }); res.end(body) }
  const json = (res, x) => send(res, 200, "application/json", JSON.stringify(x))
  // a file below setup/ui, never above it
  const file = (res, rel) => {
    const f = path.resolve(ui, rel)
    if (!f.startsWith(path.resolve(ui) + path.sep) || !existsSync(f) || !statSync(f).isFile()) return send(res, 404, "text/plain", "")
    send(res, 200, TYPES[path.extname(f)] || "application/octet-stream", readFileSync(f))
  }
  let base = ""
  const listeners = new Set()   // the chat views' event streams: event() sends them one (live tests)
  const windows = new Set()     // the window's event streams: windowEvent() sends them one
  const api = {
    status: () => ({ ...status, costs: st.costs }),
    "chat/usage": () => st.usage,
    chats: () => ({ chats: [...st.extra, ...chats].filter((c) => !(st.weg || []).includes(c.id) && !(st.pro.archiv || []).some((p) => p.id === st.pro.chats[c.id])).map((c) => ({ ...c, ...((st.dirs || {})[c.id] ? { directory: st.dirs[c.id] } : {}), project: st.pro.chats[c.id] || "" })), projekte: st.pro.projekte, standard: st.pro.standard, basis: [st.basis || "/Users/x/Brain/Brain Agent", "/Users/x/Brain/Brain Agent"], folders: ["/Users/x/Brain/Chats/2026-12-18", "/Users/x/Projekte/Kredite", "/Users/x/Dokumente/Berichte"], home: "/Users/x/Brain" }),
    chat: () => ({ base, key: "k", frontend: "eigen", choice: false }),
    agents: () => ({ agents: [] }), automations: () => ({ automations: [] }), "agents/history": () => ({ runs: [] }),
    neuigkeiten: () => ({ items: [] }), costs: () => ({ ...status, costs: st.costs }), cleanup: () => ({ period: "30d", source: "manifest" }),
    // set({ skills: [...names] }): the page »Skills«
    skills: () => ({ skills: (st.skills || []).map((n) => ({ id: n.toLowerCase(), name: n, description: "", mode: "always", given: true })) }),
    basisordner: () => ({ ordner: st.basis || "/Users/x/Brain/Brain Agent", vorgabe: "/Users/x/Brain/Brain Agent", eigen: !!st.basis, erreichbar: true }),
    hello: () => ({ name: st.name }),
    belege: () => st.belege || { entries: [] },
    // »Belege automatisch prüfen« / »In diesem Chat prüfen« (belege_schalter.go); set({ belegeSchalter })
    "belege/schalter": () => st.belegeSchalter || { vorgabe: "recherche", on: true, eigen: false },
    // the areas that appear only on some devices (start page and left list); set({ areas: false }) hides them
    besprechung: () => st.besprechung || (st.areas ? { available: true, ready: true, state: "idle" } : { available: false }),
    uebersetzungen: () => (st.areas ? { installed: true, jobs: [], languages: [] } : { installed: false }),
    boards: () => ({ installed: st.areas, boards: [] }),
    look: () => ({ look: look(), preset: "brain", own: !!st.look, themes: JSON.parse(readFileSync(path.join(ui, "themes.json"), "utf8")) }),
  }
  const server = http.createServer((req, res) => {
    const u = new URL(req.url, "http://x"), p = u.pathname
    let body = ""
    req.on("data", (c) => (body += c))
    req.on("end", () => {
      if (p === "/__set") {
        st.short = u.searchParams.get("short") === "1"
        st.scheme = u.searchParams.get("scheme") || st.scheme
        if (u.searchParams.has("look")) st.look = u.searchParams.get("look")
        if (u.searchParams.has("name")) st.name = u.searchParams.get("name")
        if (u.searchParams.has("ctx")) st.usage = usageAt(Number(u.searchParams.get("ctx")))
        if (u.searchParams.has("budget")) st.costs = costsAt(Number(u.searchParams.get("budget")))
        return json(res, { ok: true })
      }
      if (p === "/") {
        const h = readFileSync(path.join(ui, "index.html"), "utf8").replaceAll("{{VERSION}}", "1").replaceAll("{{THEME}}", st.scheme).replaceAll("{{THINKING}}", "current").replaceAll("{{LOOK}}", look())
        return send(res, 200, "text/html", h)
      }
      if (p.startsWith("/static/")) return file(res, p.slice(8))
      if (p === "/__brain/enter") { res.writeHead(302, { Location: u.searchParams.get("to") || "/" }); return res.end() }
      if (p === "/__brain/chat") {
        const conf = { parent: base, order: [], thinking: st.thinking, scheme: st.scheme, look: look(), name: st.name }
        const h = readFileSync(path.join(ui, "chatview.html"), "utf8").replaceAll("{{CONFIG}}", JSON.stringify(conf)).replaceAll("{{SCHEME}}", st.scheme).replaceAll("{{LOOK}}", look())
        return send(res, 200, "text/html", h)
      }
      // the files a chat made (chat_vorschau.go): set({ files: { "<path>": { art, raw?: <file on disk>, inhalt?: {…} } } })
      if (p === "/__brain/dateien") return json(res, JSON.parse(body).paths.filter((x) => (st.files || {})[x]).map((x) => ({ path: x, name: x.split("/").pop(), art: st.files[x].art, groesse: st.files[x].groesse || 48000 })))
      if (p === "/__brain/datei") { const f = (st.files || {})[u.searchParams.get("path")]; return f && f.raw ? send(res, 200, TYPES[path.extname(f.raw)] || "application/octet-stream", readFileSync(f.raw)) : send(res, 404, "text/plain", "") }
      if (p === "/__brain/dateiinhalt") { const f = (st.files || {})[u.searchParams.get("path")]; return f ? json(res, typeof f.inhalt === "function" ? f.inhalt(Number(u.searchParams.get("seite"))) : f.inhalt) : send(res, 404, "text/plain", "") }
      if (p.startsWith("/__brain/")) return file(res, p.slice(9))
      if (p === "/api/event") {
        res.writeHead(200, { "Content-Type": "text/event-stream" }); res.write(": da\n\n")
        listeners.add(res); res.on("close", () => listeners.delete(res)); return
      }
      if (p === "/api/model") return json(res, [{ id: "rhapsody-4.1", providerID: "brain", name: "Rhapsody 4.1" }])
      if (p === "/api/agent") return json(res, [{ name: "Chat" }])
      if (p === "/api/config") return json(res, { model: "brain/rhapsody-4.1" })
      if (p === "/api/session/active") return json(res, { data: {} })
      let m
      if ((m = p.match(/^\/api\/session\/([^/]+)\/message$/))) return json(res, { data: m[1] === "ses_custom" ? st.messages || [] : m[1] === "ses_empty" ? [] : m[1] === "ses_steps" ? steps : (m[1] === "ses_short" || (st.short && m[1] === "ses_a1")) ? short : long })
      if ((m = p.match(/^\/api\/session\/([^/]+)\/permission$/))) return json(res, m[1] === "ses_empty" || m[1] === "ses_steps" ? [] : perms)
      if ((m = p.match(/^\/api\/session\/([^/]+)\/form$/))) return json(res, [])
      if ((m = p.match(/^\/api\/session\/([^/]+)$/))) return json(res, { data: { id: m[1], title: "Kreditportfolio Q4 zusammenfassen", directory: "/Users/x/Brain/Chats/2026-12-18", model: { id: "rhapsody-4.1", providerID: "brain" }, agent: "Chat" } })
      if (p === "/api/events") {
        // the window's events: a fresh status now and then, as the service sends it (the settings are drawn anew)
        res.writeHead(200, { "Content-Type": "text/event-stream", "Cache-Control": "no-store" })
        const tick = () => res.write(`data: ${JSON.stringify({ kind: "status", data: { ...status, costs: st.costs } })}\n\n`)
        tick()
        const t = setInterval(tick, st.statusEvery)
        windows.add(res)
        return res.on("close", () => { clearInterval(t); windows.delete(res) })
      }
      if (p.startsWith("/api/")) {
        const k = p.slice(5)
        if (req.method === "POST" && k.startsWith("rpc/opencode4brain/")) {
          // the plugin's questions of the content check (set({ fragen: [...] })), answered at once
          st.got.push({ k, body, at: Date.now() })
          if (k.endsWith("/fragen") && st.fragenFrom && Date.now() < st.fragenFrom)
            return send(res, 400, "application/json", JSON.stringify({ _tag: "RpcError", type: "rpc.unavailable", message: "RPC is unavailable: opencode4brain" }))
          return json(res, { output: k.endsWith("/fragen") ? { fragen: st.fragen } : k.endsWith("/fundstellen") ? (st.fundstellen || { ok: false }) : { ok: true } })
        }
        if (req.method === "POST" && k === "belege/schalter") {
          let got = {}
          try { got = JSON.parse(body) } catch {}
          st.posts.push({ k, body: got })
          const now = st.belegeSchalter || { vorgabe: "recherche", on: true, eigen: false }
          st.belegeSchalter = got.id ? { ...now, on: !!got.on, eigen: true } : { ...now, vorgabe: got.what || now.vorgabe }
          return json(res, st.belegeSchalter)
        }
        if (req.method === "POST" && k === "chat/leer") return json(res, { leer: !(st.written || []).includes(JSON.parse(body).id) })
        if (req.method === "POST" && k === "chat/discard") {
          const id = JSON.parse(body).id
          st.posts.push({ k, body: { id } })
          if (!(st.written || []).includes(id)) st.extra = st.extra.filter((c) => c.id !== id)
          return json(res, { ok: true })
        }
        if (req.method === "POST" && k === "choose") return json(res, { dir: st.choose || "" })
        if (req.method === "POST" && k === "basisordner") {
          st.basis = JSON.parse(body).dir
          st.posts.push({ k, body: JSON.parse(body) })
          return json(res, api.basisordner())
        }
        if (k === "chat/archived") {
          const pro = st.pro, list = chats.filter((c) => (pro.archiv || []).some((p) => p.id === pro.chats[c.id]))
          return json(res, { projekte: (pro.archiv || []).map((p) => ({ id: p.id, name: p.name, chats: list.filter((c) => pro.chats[c.id] === p.id).length })),
            chats: list.map((c) => ({ id: c.id, title: c.title, used: c.updated, projekt: pro.archiv.find((p) => p.id === pro.chats[c.id]).name })) })
        }
        if (req.method === "POST" && (k.startsWith("projekte/") || k === "chat/projekt" || k === "chat/new")) {
          const got = JSON.parse(body || "{}"), pro = st.pro
          st.posts.push({ k, body: got })
          if (k === "projekte/optionen") return json(res, PRO_OPTIONS)
          if (k === "projekte/standard") pro.standard = got.id
          const mine = Object.keys(pro.chats).filter((c) => pro.chats[c] === got.id)
          if (k === "projekte/chats") return json(res, { chats: mine.length, archiviert: 0 })
          if (k === "projekte/archivieren") {
            const p = [...pro.projekte, ...(pro.archiv || [])].find((x) => x.id === got.id)
            pro.projekte = pro.projekte.filter((x) => x !== p); pro.archiv = (pro.archiv || []).filter((x) => x !== p)
            if (got.on) pro.archiv.push(p); else pro.projekte.push(p)
            return json(res, { chats: mine.length, fehler: 0 })
          }
          if (k === "projekte/loeschen" && got.loeschen) st.weg = [...(st.weg || []), ...mine]
          if (k === "projekte/loeschen") { pro.projekte = pro.projekte.filter((p) => p.id !== got.id); if (pro.standard === got.id) pro.standard = "" }
          if (k === "projekte/aus-chat") return json(res, { projekt: { ordner: "/Users/x/Projekte/Kredite", modell: { id: "epos", providerID: "brain", name: "Epos", variant: "high" }, skills: { office: false }, dsgvo: "auto" }, hinweise: [] })
          if (k === "projekte/speichern") {
            const p = got.projekt
            if (pro.projekte.some((x) => x.id !== p.id && x.name === p.name)) return send(res, 400, "application/json", JSON.stringify({ error: `Ein Projekt „${p.name}“ gibt es schon.` }))
            if (!p.id) p.id = "prj_" + (pro.projekte.length + 1)
            pro.projekte = [...pro.projekte.filter((x) => x.id !== p.id), p]
            return json(res, { projekt: p })
          }
          if (k === "chat/projekt") {
            if (got.apply && st.ask && !got.files) return json(res, { ask: { ergebnisse: 1, arbeitsdateien: 0 } })
            pro.chats[got.id] = got.project
            const p = pro.projekte.find((x) => x.id === got.project)
            if (got.apply && p && p.ordner) st.dirs = { ...st.dirs, [got.id]: p.ordner }
            return json(res, { directory: (got.apply && p && p.ordner) || "/Users/x/Brain/Chats/2026-12-18", hinweise: [] })
          }
          if (k === "chat/new") {
            const project = got.project === "standard" ? pro.standard : got.project || "", id = "ses_neu" + (st.made = (st.made || 0) + 1)
            pro.chats[id] = project
            const directory = (pro.projekte.find((x) => x.id === project) || {}).ordner || "/Users/x/Brain/Chats/neu"
            st.extra.unshift({ id, title: "", updated: Date.now(), created: Date.now(), directory, state: "idle" })
            return json(res, { id, directory, project, hinweise: [] })
          }
          return json(res, { ok: true })
        }
        if (req.method === "POST") {
          let what
          try { what = JSON.parse(body).what } catch {}
          st.got.push({ k, what })
          // As the service: settings.json read when the request comes, written whole when it is done.
          // With postDelay every other change is done late – after the next one, as a busy service may;
          // two changes at once then lose one (the window must send them one after the other).
          const read = { look: st.look, scheme: st.scheme }
          const later = st.got.length % 2 ? st.postDelay : 0
          return setTimeout(() => {
            st.posts.push({ k, what, ...(k === "run" ? { body: JSON.parse(body) } : {}) })
            if (k === "look") read.look = what
            if (k === "theme") read.scheme = what
            if (k === "look" || k === "theme") Object.assign(st, read)
            if (k === "look") return json(res, api.look())
            // the folders of the chat (folder button above it): one to read and write, one read only
            // without subfolders, one switched off
            if (k === "chat/folders") return json(res, { folders: [
              { path: "/Users/x/Dokumente/Akten", write: true, flat: false },
              { path: "/Users/x/Dokumente/Vorlagen", write: false, flat: true },
              { path: "/Users/x/Privat/Steuer", write: true, flat: false, off: true }],
              // its results folder is there, its helper files not yet (ordner_chat_orte.go)
              places: { results: "/Users/x/Brain/Chats/2026-12-18/Ergebnisse", resultsExists: true,
                work: "/Users/x/Brain/Chats/2026-12-18/.opencode/work/ses_a1", workExists: false } })
            if (k === "theme") return json(res, { theme: what })
            json(res, { ok: true })
          }, later)
        }
        if (api[k]) return json(res, api[k]())
        return json(res, {})
      }
      send(res, 404, "text/plain", "")
    })
  })
  return new Promise((resolve) => server.listen(port, "127.0.0.1", () => {
    const got = server.address().port
    base = `http://127.0.0.1:${got}`
    resolve({
      port: got,
      set: (o) => {
        if (o.weg) st.weg = o.weg // chats that are gone
        if (o.besprechung) st.besprechung = o.besprechung // the state of a recording (besprechung.go)
        if ("name" in o) st.name = o.name
        if (o.projekte) st.pro = { projekte: [], standard: "", chats: {}, ...structuredClone(o.projekte) }
        if ("ask" in o) st.ask = o.ask
        if (o.skills) st.skills = o.skills
        if (o.files) st.files = o.files
        if (o.choose) st.choose = o.choose
        if (o.written) st.written = o.written   // chats somebody wrote in (chat/leer, chat/discard)
        if (o.thinking) st.thinking = o.thinking
        if ("areas" in o) st.areas = !!o.areas
        if (Array.isArray(o.fragen)) st.fragen = o.fragen
        if (o.usage) st.usage = o.usage; if (o.costs) st.costs = o.costs
        if ("fundstellen" in o) st.fundstellen = o.fundstellen
        if ("fragenFrom" in o) st.fragenFrom = o.fragenFrom
        if (Array.isArray(o.messages)) st.messages = o.messages
        if (o.belege) st.belege = o.belege
        if (o.belegeSchalter) st.belegeSchalter = o.belegeSchalter
        if ("short" in o) st.short = !!o.short; if (o.scheme) st.scheme = o.scheme; if ("look" in o) st.look = o.look
        if (o.statusEvery) st.statusEvery = o.statusEvery; if ("postDelay" in o) st.postDelay = o.postDelay
      },
      // what the window saved, in the order the service finished it
      // one event of the service to every open chat view, as /api/event sends it: event("session.tool.called", {...})
      event: (type, data) => { for (const r of listeners) r.write(`data: ${JSON.stringify({ type, data })}\n\n`) },
      windowEvent: (kind, data) => { for (const r of windows) r.write(`data: ${JSON.stringify({ kind, data })}\n\n`) },
      saved: () => ({ look: st.look, scheme: st.scheme, posts: st.posts.slice() }),
      // the plugin's methods the chat view called (RPC), in order: [{k, body}]
      rpcs: () => st.got.filter((x) => String(x.k || "").startsWith("rpc/")).map((x) => ({ k: x.k, body: x.body })),
      close: () => { server.closeAllConnections(); server.close() },
    })
  }))
}

if (process.argv[1] && fileURLToPath(import.meta.url) === path.resolve(process.argv[1])) {
  const here = path.dirname(fileURLToPath(import.meta.url))
  const s = await start(path.resolve(here, "../../setup/ui"), Number(process.argv[2] || 8899))
  console.log(`http://127.0.0.1:${s.port}/`)
}
