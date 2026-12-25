// Tiefenrecherche and Expertengremium (docs/plan-tiefenrecherche-gremium.md, operator 22.12.2026).
//
// - tiefInstall writes the helpers into opencode's configuration: the agent »rechercheur« (the
//   chat's model, reads and searches, writes only its notes), one agent »gremium-<model>« per
//   expert (fixed model, reads only) and the commands /tiefenrecherche and /gremium. Gone again
//   with `tiefenrecherche: false`.
// - The budget: the chat model starts a helper with a line »Budget: 0,70 €« (from tiefe.py kosten,
//   the amount the user chose on the cost card). The helper's session cost (opencode's sum at the
//   manifest's prices) is read before each of its tools: from 80 % on it reads »jetzt abschließen«
//   after each tool, at 100 % its tools are refused and it writes its report with what it has.
// - tiefe.py kosten learns the chat's model: the plugin adds `--modell <provider/model>` to the
//   command (the model of the chat's last request).

const TIEF_MARK = "<!-- opencode4brain: tiefe -->"
const TIEF_AGENT = "rechercheur"
const TIEF_EXPERT_PREFIX = "gremium-"
const TIEF_EXPERTS = ["rhapsody-4.1", "epos-5.3", "saga-3.5"]
const TIEF_USD_PER_EUR = 1.17
const TIEF_BUDGET = /Budget:\s*(\d+(?:[.,]\d{1,2})?)\s*(?:€|EUR|Euro)/i
const TIEF_ORDER = /^\s*Datei:.*[\\/]tiefe[\\/]teil-\d+\.json/im
// the order of »Gründlich prüfen« (belege.js): »Prüfauftrag <message id | letzte>«, or its task file
const TIEF_CHECK_ORDER = /^\s*Prüfauftrag\s+(?:letzte|msg_[\w-]+)|[\\/]belege[\\/]pruefauftrag-[\w-]+\.md/im
const TIEF_WARN = 0.8

/** The helper of ours an order is written for, "" for any other order. */
function tiefHelperFor(prompt) {
  const text = String(prompt || "")
  if (tiefBudget(text) && TIEF_ORDER.test(text)) return TIEF_AGENT
  return TIEF_CHECK_ORDER.test(text) ? "pruefer" : ""
}

function tiefOurs(agent) {
  const a = String(agent || "")
  return a === TIEF_AGENT || a.startsWith(TIEF_EXPERT_PREFIX)
}

function tiefBudget(text) {
  const m = String(text || "").match(TIEF_BUDGET)
  if (!m) return null
  const value = Number(m[1].replace(",", "."))
  return Number.isFinite(value) && value > 0 ? value : null
}

function tiefMoney(eur) { return eur.toFixed(2).replace(".", ",") + " €" }

const tiefKey = (key) => /^[a-z0-9][a-z0-9._-]{0,60}$/.test(String(key || ""))

// tiefInstall: the agents and commands (on), or their removal (off). The experts are the models of
// the list that the configuration knows (opencode.json), as »llmrouter/<key>«.
function tiefInstall({ fs, path, config, on, experts = TIEF_EXPERTS, models = {} }) {
  const dir = (kind) => path.join(config, kind)
  // ours: with the mark, or the old MoA and Deep-Research files of the release zip (before Beta 281)
  const ours = (file) => { try { const t = fs.readFileSync(file, "utf8"); return t.includes(TIEF_MARK) || /^agent: (moa|deep-research)$/m.test(t) || /^model: llmrouter\/epos-5\.3-moa$/m.test(t) } catch { return null } }
  const files = {}
  if (on) {
    files[path.join(dir("agents"), TIEF_AGENT + ".md")] = `---
description: Rechercheur – nur für den Skill tiefenrecherche, mit einer Zeile »Budget: … €« im Auftrag
mode: subagent
hidden: true
color: "#1d4ed8"
permissions:
  - { action: task, resource: "*", effect: deny }
  - { action: edit, resource: "*", effect: deny }
  - { action: write, resource: "*", effect: deny }
  - { action: write, resource: "*.opencode/work/tiefe/*", effect: allow }
  - { action: edit, resource: "*.opencode/work/tiefe/*", effect: allow }
---
${TIEF_MARK}
Du bist der Rechercheur. Du bekommst eine Frage, ihre Teilfragen und ein Budget. Du recherchierst
gründlich und gibst einen Bericht zurück; du änderst keine Datei des Nutzers.

1. Beantworte nur die Teilfragen deines Auftrags; andere Rechercheure arbeiten gleichzeitig an den
   übrigen. Suche und lies mehreres auf einmal: alle Aufrufe, die nicht voneinander abhängen, in
   einer Nachricht. Hast du eine belegte Antwort, such nicht weiter. Quellen: die Unterlagen im Ordner des Chats (read,
   grep, glob), das Wissen und die Konnektoren des Chats (nur lesen), und das Web (websearch,
   webfetch), wenn die Frage öffentlich ist oder der Auftrag es erlaubt. Suchbegriffe gehen
   ungedeckt an den Suchanbieter: keine Namen von Kunden, keine Konto- oder Kundennummern hinein.
2. Lies die Quellen selbst, statt Suchtreffer zu zitieren. Prüfe Widersprüche an einer zweiten
   Quelle. Hat eine Teilfrage keine Antwort, sag es; erfinde nichts.
3. Liest du »Budget fast erreicht« oder »Budget erreicht«: keine neue Suche mehr, schreibe sofort
   den Bericht mit dem, was du hast, und nenne, was offen blieb.
4. Dein Ergebnis ist genau dieses JSON:
   {"titel", "frage", "kurzfassung": [{"aussage", "sicherheit": "belegt|teilweise|offen"}],
    "teilfragen": [{"frage", "befund", "sicherheit"}], "quellen": [{"titel", "art": "Datei|Wissen|Abfrage|Web",
    "datum", "wofuer", "link"}], "offen": ["…"]}
   Im »befund« steht bei jeder Zahl ihre Quelle in Klammern (»(EZB, 11.12.2026)«). »link« nur bei Web:
   die Adresse der gelesenen Seite. Nennt der Auftrag eine Zeile »Datei: …«, schreib das JSON mit write
   genau dorthin und antworte nur mit »fertig« und je Teilfrage einem Satz mit der Kernaussage und ihrer
   Quelle. Ohne diese Zeile oder wenn das Schreiben nicht geht: antworte mit dem JSON-Block und nichts sonst.
`
    for (const key of experts) {
      if (!tiefKey(key) || !models[key]) continue
      const name = String(models[key].name || key)
      files[path.join(dir("agents"), TIEF_EXPERT_PREFIX + key + ".md")] = `---
description: Experte ${name} im Gremium – nur für den Skill gremium, mit einer Zeile »Budget: … €« im Auftrag
mode: subagent
hidden: true
model: llmrouter/${key}
color: "#7c3aed"
permissions:
  - { action: "*", resource: "*", effect: deny }
  - { action: read, resource: "*", effect: allow }
  - { action: glob, resource: "*", effect: allow }
  - { action: grep, resource: "*", effect: allow }
  - { action: list, resource: "*", effect: allow }
---
${TIEF_MARK}
Du bist ${name}, ein Mitglied eines Expertengremiums. Du bekommst eine Frage und das, was der Chat dazu
weiß (vielleicht Dateien zum Lesen). Antworte selbständig, ohne die anderen zu kennen:
1. Deine Antwort auf die Frage in 3–8 Sätzen, mit deiner Begründung.
2. »Positionen:« je Kernpunkt des Auftrags eine Zeile »<Punkt>: ja | nein | mit Vorbehalt – <warum>«.
3. »Risiken:« was gegen deine Antwort spricht, und was du nicht wissen kannst.
Zahlen nur mit ihrer Herkunft aus dem Auftrag oder den Dateien; nichts erfinden. Liest du »Budget
erreicht«: antworte sofort mit dem, was du hast.
`
    }
    files[path.join(dir("commands"), "tiefenrecherche.md")] = `---
description: Tiefenrecherche – gründlich recherchieren, mit Kostenrahmen vorab
---
${TIEF_MARK}
Lade den Skill »tiefenrecherche« und folge ihm für diese Frage: $ARGUMENTS
`
    files[path.join(dir("commands"), "gremium.md")] = `---
description: Expertengremium – mehrere Modelle beraten, das Chatmodell fasst zusammen
---
${TIEF_MARK}
Lade den Skill »gremium« und folge ihm für diese Frage: $ARGUMENTS
`
  }
  let changed = false
  // ours that are no longer wanted (off, or an expert no longer in the list)
  for (const kind of ["agents", "commands"]) {
    let names = []
    try { names = fs.readdirSync(dir(kind)) } catch {}
    for (const n of names) {
      const file = path.join(dir(kind), n)
      const mine = kind === "agents" ? (n === TIEF_AGENT + ".md" || n.startsWith(TIEF_EXPERT_PREFIX) || n === "moa.md" || n === "deep-research.md")
        : (n === "tiefenrecherche.md" || n === "gremium.md" || n === "recherche.md")
      if (mine && !files[file] && ours(file)) { try { fs.rmSync(file, { force: true }); changed = true } catch {} }
    }
  }
  for (const [file, text] of Object.entries(files)) {
    if (ours(file) === false) continue            // the user's own file of that name stays
    let old = null
    try { old = fs.readFileSync(file, "utf8") } catch {}
    if (old === text) continue
    try { fs.mkdirSync(path.dirname(file), { recursive: true }); fs.writeFileSync(file, text); changed = true } catch {}
  }
  return changed
}

function tiefFirstText(messages, last = false) {
  let list = Array.isArray(messages) ? messages : (messages && Array.isArray(messages.data) ? messages.data : [])
  if (last) list = list.slice().reverse()
  for (const m of list) {
    const role = m && (m.role || (m.info && m.info.role) || m.type)
    if (role !== "user") continue
    const c = m.content !== undefined ? m.content : m.parts
    if (typeof c === "string") return c
    if (Array.isArray(c)) return c.filter((p) => p && p.type === "text").map((p) => p.text).join("\n")
  }
  return ""
}

// createTiefe: the budget guard and the model note. deps: session(id) → {agent, parentID, cost},
// messages(id) → the session's messages.
function createTiefe(deps) {
  const budgets = new Map()     // helper session → { eur, agent } (null: not one of ours)
  const models = new Map()      // chat session → "provider/model" of its last request
  const warned = new Set()
  const remember = (map, key, value) => { map.set(key, value); if (map.size > 500) map.delete(map.keys().next().value) }

  async function budgetOf(sessionID) {
    if (budgets.has(sessionID)) return budgets.get(sessionID)
    let found = null
    try {
      const s = await deps.session(sessionID)
      if (s && tiefOurs(s.agent) && (s.parentID || (s.parent && s.parent.id))) {
        const eur = tiefBudget(tiefFirstText(await deps.messages(sessionID)))
        found = { eur, agent: String(s.agent) }
      }
    } catch {}
    remember(budgets, sessionID, found)
    return found
  }
  async function spent(sessionID) {
    try { const s = await deps.session(sessionID); return Number((s && s.cost) || 0) / TIEF_USD_PER_EUR } catch { return 0 }
  }

  return {
    // the chat's model, from the context hook (input.model)
    model(input) {
      if (!input || !input.sessionID || !input.model) return
      const m = input.model
      const name = typeof m === "string" ? m : (m.providerID && (m.modelID || m.id) ? m.providerID + "/" + (m.modelID || m.id) : String(m.modelID || m.id || ""))
      if (name) remember(models, String(input.sessionID), name)
    },
    // The skill on request (»Auf Anfrage« is a deny of the chat) is let through when the user's
    // newest message is our command for it (/tiefenrecherche, /gremium: the text carries the mark).
    async permit(input) {
      if (!input || input.action !== "skill" || input.effect === "allow") return
      const name = (input.resources || [input.resource]).map(String).find((n) => n === "tiefenrecherche" || n === "gremium")
      if (!name || !input.sessionID) return
      let text = ""
      try { text = tiefFirstText(await deps.messages(String(input.sessionID)), true) } catch {}
      if (text.includes(TIEF_MARK) && text.includes(`Skill »${name}«`)) input.effect = "allow"
    },
    // before a tool: refuse past the budget; add the chat's model to tiefe.py kosten
    async before(input) {
      if (!input || !input.sessionID) return
      const sessionID = String(input.sessionID)
      const tool = String(input.tool || input.name || "").toLowerCase()
      const args = input.input
      if ((tool === "bash" || tool === "shell") && args && typeof args.command === "string" && /tiefe\.py["']?\s+kosten\b/.test(args.command) && !/--modell\b/.test(args.command)) {
        const model = models.get(sessionID)
        if (model && /^[\w./:@-]+$/.test(model)) args.command = args.command.replace(/(tiefe\.py["']?\s+kosten\s+\w+)/, `$1 --modell ${model}`)
      }
      // An order of the skill (»Budget: …« and »Datei: …/tiefe/teil-1.json«) for opencode's own helper
      // goes to ours: opencode lists only its own to the model (ours are hidden), and with »general«
      // neither the budget nor the helper's rules held (win-test, Beta 301). The same for the order of
      // »Gründlich prüfen«. A later message to a helper of ours keeps its agent: with »general« opencode switched the
      // running Prüfer over, without its locks and without a report (win-test, Beta 303).
      if ((tool === "subagent" || tool === "task") && args) {
        const field = args.agent === undefined && args.subagent_type !== undefined ? "subagent_type" : "agent"
        const running = args.sessionID || args.task_id
        if (running) {
          let agent = ""
          try { agent = String(((await deps.session(String(running))) || {}).agent || "") } catch {}
          if (tiefOurs(agent) || agent === "pruefer") args[field] = agent
        } else if (["general", "explore"].includes(String(args[field]))) {
          args[field] = tiefHelperFor(args.prompt) || args[field]
        }
      }
      const b = await budgetOf(sessionID)
      if (!b || !b.eur) return
      const used = await spent(sessionID)
      if (used >= b.eur) {
        throw new Error(`Budget erreicht (${tiefMoney(used)} von ${tiefMoney(b.eur)}). Keine Werkzeuge mehr: schreibe jetzt deinen Bericht mit dem, was du hast, und nenne, was offen blieb.`)
      }
    },
    // after a tool: from 80 % on, the helper reads that it should finish
    async after(input) {
      if (!input || !input.sessionID || input.status !== "completed" || typeof input.result !== "string") return
      const sessionID = String(input.sessionID)
      // a helper of ours came back: the chat model reads what it cost and how long it took
      const tool = String(input.tool || input.name || "").toLowerCase()
      const meta = input.metadata || {}
      const child = meta.sessionID || meta.sessionId || meta.session_id || meta.childSessionID
      // »subagent« is opencode 2.6's name for »task«
      if ((tool === "task" || tool === "subagent" || tool === "agent") && child) {
        try {
          const s = await deps.session(String(child))
          if (s && tiefOurs(s.agent)) {
            const t = s.time || {}
            if (!s.time || !(s.time.idle || s.outcome)) return   // still running (in the background): no figures yet
            const secs = Math.max(0, Math.round(((t.updated || t.idle || Date.now()) - (t.created || Date.now())) / 1000))
            const dauer = secs < 60 ? secs + " s" : Math.round(secs / 60) + " Min."
            input.result += `\n\n[Kosten des Unter-Agenten: ${tiefMoney(Number(s.cost || 0) / TIEF_USD_PER_EUR)} · Dauer: ${dauer}]`
          }
        } catch {}
        return
      }
      const b = budgets.get(sessionID)
      if (!b || !b.eur) return
      const used = await spent(sessionID)
      if (used >= b.eur * TIEF_WARN) {
        input.result += `\n\n[Budget fast erreicht: ${tiefMoney(used)} von ${tiefMoney(b.eur)}. Jetzt abschließen: keine neue Suche, schreibe den Bericht.]`
        warned.add(sessionID)
      }
    },
    _budgets: budgets,
    _models: models,
  }
}
