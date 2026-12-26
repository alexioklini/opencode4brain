// Skills and connectors per chat (/skills, /konnektoren): which of them take part in one chat.
// The state of a chat is nothing but the session's own rule list (`permissions`); no file of
// ours, no hook, nothing in the system text. opencode itself tells the model what changed, in a
// message it appends, so the start of the conversation stays as it was (the model's cache holds).
// Contract and measurements: docs/plan-skills-konnektoren-0-ergebnis.md.
// Plain script without imports or exports: build.mjs inlines it into the terminal half and the
// desktop half, and the tests run it in a context of their own.

const KONN_FILE = "brain-faehigkeiten.json"
const KONN_FAILED = "Das hat nicht geklappt."
const KONN_GONE = { skill: "Diesen Skill gibt es nicht mehr.", connector: "Diesen Konnektor gibt es nicht mehr." }
const KONN_CHILD = "Bei einem Unteragenten hat das nicht geklappt."
const KONN_NO_CHAT = "Kein Chat geöffnet."
const KONN_TITLE = { skill: "Skills in diesem Chat", connector: "Konnektoren in diesem Chat" }
const KONN_WORD = { skill: "Skills", connector: "Konnektoren" }
const KONN_EMPTY = { skill: "Keine Skills.", connector: "Keine Konnektoren." }
// The skills our plugins and brain-setup bring, as people know them.
const KONN_SKILL_TITLES = {
  "office-files": "Office-Dateien",
  "office-create": "Dokumente gestalten",
  "llm-wiki": "Wissen",
  "brain-ansichten": "Ansichten",
  "make-it-click": "Erklären",
  "brain-agenten": "Agenten",
  "uebersetzen": "Übersetzen",
}
// What each of them is for, in one line – the same as in the app (setup/faehigkeiten.go, givenSkillNames).
const KONN_SKILL_HINTS = {
  "office-files": "Word, Excel, PowerPoint, PDF bearbeiten",
  "office-create": "Neue Dokumente im Layout der Bank",
  "llm-wiki": "Sammlungen durchsuchen und ergänzen",
  "brain-ansichten": "KI-Applikationen und Rückfragen",
  "make-it-click": "Klare Texte, Diagramme, Erklärvideos",
  "brain-agenten": "Agenten anlegen und ändern",
  "uebersetzen": "Dateien übersetzen, Layout bleibt",
}

/** One short line from a skill's own description: its first sentence, at most 90 characters. */
function konnShort(text) {
  const plain = String(text || "").replace(/\s+/g, " ").trim()
  if (!plain) return ""
  const end = plain.search(/[.!?](\s|$)/)
  const first = end > 0 ? plain.slice(0, end) : plain
  return first.length > 90 ? first.slice(0, 89).replace(/\s+\S*$/, "") + " …" : first
}
// How a skill shows that one of our plugins or brain-setup wrote it (setup/faehigkeiten.go):
// a marker file beside SKILL.md, or brain-setup's line in the text.
const KONN_SKILL_MARKERS = [".opencode4brain-version", ".opencode-wiki-version", ".opencode-ansichten-version", ".opencode-make-it-click-version"]
const KONN_SKILL_MARK = "<!-- brain-setup: Skill brain-agenten"
// A connector that is not connected says why; a connected one says nothing.
const KONN_STATES = { needs_auth: "Anmeldung nötig", failed: "Nicht erreichbar", pending: "wird verbunden" }

function konnValidMode(mode) {
  return mode === "off" || mode === "ask" || mode === "always"
}

function konnMap(value, keep) {
  const out = {}
  if (!value || typeof value !== "object" || Array.isArray(value)) return out
  for (const key of Object.keys(value)) {
    const kept = keep(value[key])
    if (kept !== undefined) out[key] = kept
  }
  return out
}

/**
 * The levels file as brain-setup writes it: {skills: {id: mode}, connectors: {name: mode},
 * connector_info: {name: {title}}}. Optional `defaults` {skills: {id: mode}, connectors: {name:
 * mode}}: what is suggested centrally – only a default, the stored level beats it. A `fixed`
 * part of an older version counts for nothing. A missing or broken file is an empty one.
 */
function konnParseLevels(text) {
  let data = null
  try { data = JSON.parse(String(text || "")) } catch {}
  if (!data || typeof data !== "object" || Array.isArray(data)) data = {}
  const mode = (value) => (konnValidMode(value) ? value : undefined)
  const both = (value) => {
    const given = value && typeof value === "object" ? value : {}
    return { skills: konnMap(given.skills, mode), connectors: konnMap(given.connectors, mode) }
  }
  return {
    skills: konnMap(data.skills, mode),
    connectors: konnMap(data.connectors, mode),
    titles: konnMap(data.connector_info, (info) => (info && typeof info.title === "string" && info.title.trim() ? info.title.trim() : undefined)),
    descriptions: konnMap(data.connector_info, (info) => (info && typeof info.description === "string" && info.description.trim() ? info.description.trim() : undefined)),
    defaults: both(data.defaults),
  }
}

/**
 * The level of one entry, as brain-setup reckons it (setup/faehigkeiten.go, level): the stored
 * one, else the suggested one, else by origin (ours: always).
 */
function konnLevel(stored, suggested, given) {
  if (konnValidMode(stored)) return stored
  if (konnValidMode(suggested)) return suggested
  return given ? "always" : "ask"
}

/** One line of the window: „ask“ and „always“ are switched alike in a chat. */
function konnEntry(kind, id, name, note, mode, rules) {
  return { id, name, note, mode, on: konnOn(mode, rules, kind, id) }
}

/** The one rule of ours for a name: a skill by its id, a connector by all its tools. */
function konnRule(kind, id, effect) {
  return kind === "skill"
    ? { action: "skill", resource: String(id), effect }
    : { action: String(id) + "_*", resource: "*", effect }
}

/** Ours is a rule of exactly action, resource and effect that allows or denies the name. */
function konnIsRule(rule, kind, id) {
  if (!rule || typeof rule !== "object" || Object.keys(rule).length !== 3) return false
  const own = konnRule(kind, id)
  return rule.action === own.action && rule.resource === own.resource && (rule.effect === "allow" || rule.effect === "deny")
}

function konnRules(rules) {
  return Array.isArray(rules) ? rules.filter((rule) => rule && typeof rule === "object") : []
}

/** Does the entry take part? „always“ unless the session denies it, „ask“ only when it allows it. */
function konnOn(mode, rules, kind, id) {
  let effect = ""
  for (const rule of konnRules(rules)) if (konnIsRule(rule, kind, id)) effect = rule.effect
  if (mode === "always") return effect !== "deny"
  if (mode === "ask") return effect === "allow"
  return false
}

/** Did one of our plugins or brain-setup write the skill? `marked`: folders with a marker file. */
function konnSkillGiven(skill, marked) {
  if (!skill) return false
  if (typeof skill.content === "string" && skill.content.includes(KONN_SKILL_MARK)) return true
  return Boolean(skill.path && (marked || []).includes(String(skill.path)))
}

/** What the window lists for skills: everything whose level is not „Aus“. */
function konnSkillEntries(skills, levels, marked, rules) {
  const list = []
  const seen = new Set()
  for (const skill of skills || []) {
    const id = skill && String(skill.id || skill.name || "")
    if (!id || seen.has(id)) continue
    seen.add(id)
    // opencode's own skills (opencode, report, browser: path skill://…) are no folder in the
    // configuration; brain-setup does not list them and gives them no level, so neither do we.
    if (/^skill:/i.test(String(skill.path || ""))) continue
    const given = konnSkillGiven(skill, marked)
    const level = konnLevel(levels.skills[id], levels.defaults.skills[id], given)
    if (level === "off") continue
    const name = given && KONN_SKILL_TITLES[id] ? KONN_SKILL_TITLES[id] : String(skill.name || id)
    const hint = given && KONN_SKILL_HINTS[id] ? KONN_SKILL_HINTS[id] : konnShort(skill.description)
    list.push(konnEntry("skill", id, name, hint, level, rules))
  }
  return list
}

/**
 * What the window lists for connectors, as brain-setup reckons it (connectorLevel): a switched-off
 * one is stored as „Aus“, an „Aus“ in the file for one that runs does not count, and without a
 * level a connector is „Auf Anfrage“ wherever it comes from.
 */
function konnConnectorEntries(servers, levels, rules) {
  const list = []
  const seen = new Set()
  for (const server of servers || []) {
    const id = server && String(server.name || "")
    if (!id || seen.has(id)) continue
    seen.add(id)
    const state = String((server.status && server.status.status) || "")
    const stored = state === "disabled" ? "off" : levels.connectors[id] === "off" ? "" : levels.connectors[id]
    const level = konnLevel(stored, levels.defaults.connectors[id], false)
    if (level === "off") continue
    list.push(konnEntry("connector", id, levels.titles[id] || id, KONN_STATES[state] || konnShort((levels.descriptions || {})[id]), level, rules))
  }
  return list
}

/**
 * The session's rules after switching one entry: our rule for the name is replaced, or taken
 * away when the choice is the level's own again; every other rule stays where it is.
 */
function konnSwitchRules(rules, kind, entry, on) {
  const kept = konnRules(rules).filter((rule) => !konnIsRule(rule, kind, entry.id))
  if (entry.mode === "always" && !on) kept.push(konnRule(kind, entry.id, "deny"))
  if (entry.mode === "ask" && on) kept.push(konnRule(kind, entry.id, "allow"))
  return kept
}

/** The session's rules without ours for the entries of this window. */
function konnResetRules(rules, kind, entries) {
  const ours = entries || []
  return konnRules(rules).filter((rule) => !ours.some((entry) => konnIsRule(rule, kind, entry.id)))
}

function konnSameRules(a, b) {
  return JSON.stringify(konnRules(a)) === JSON.stringify(konnRules(b))
}

/** Is there anything to reset? */
function konnChanged(rules, kind, entries) {
  return !konnSameRules(rules, konnResetRules(rules, kind, entries))
}

/** The entries in the two groups of the window, filtered by a text in the name. */
function konnGroups(entries, query) {
  const needle = String(query || "").trim().toLowerCase()
  const list = (entries || [])
    .filter((entry) => entry && (!needle || String(entry.name).toLowerCase().includes(needle)))
    .sort((a, b) => String(a.name).localeCompare(String(b.name), "de"))
  return { on: list.filter((entry) => entry.on), off: list.filter((entry) => !entry.on) }
}

/** The line under a name: what it is for, or why a connector is not ready. */
function konnLine(entry) {
  return entry.note || ""
}

/** What to show for an error: only our own fixed sentences, never a raw message. */
function konnMessage(error) {
  const text = String((error && error.message) || error || "")
  return [KONN_CHILD, KONN_NO_CHAT, KONN_GONE.skill, KONN_GONE.connector].includes(text) ? text : KONN_FAILED
}

function konnConfigDir(path, env, home) {
  return env && env.XDG_CONFIG_HOME ? path.join(env.XDG_CONFIG_HOME, "opencode") : path.join(home, ".config", "opencode")
}

/**
 * Reads what only the device knows: the levels file and which of the given skill files have a
 * marker of ours beside them. deps: {read, exists, path, env, home}. Answers {text, marked}.
 */
function konnReadDevice(deps, skillPaths) {
  const { read, exists, path } = deps
  let text = ""
  try { text = read(path.join(konnConfigDir(path, deps.env || {}, deps.home), KONN_FILE)) } catch {}
  const marked = []
  for (const file of Array.isArray(skillPaths) ? skillPaths.slice(0, 2000) : []) {
    if (typeof file !== "string" || !file) continue
    // opencode names SKILL.md; a folder is taken as it is.
    const folder = /\.md$/i.test(file) ? path.dirname(file) : file
    try {
      if (KONN_SKILL_MARKERS.some((marker) => exists(path.join(folder, marker)))) marked.push(file)
    } catch {}
  }
  return { text: String(text || ""), marked }
}

/**
 * The window's work against opencode. deps:
 *   client  opencode's client (session.get/update/list, skill.list, mcp.list)
 *   device  async (skillPaths) => {text, marked}   (konnReadDevice, here or in the main process)
 *   family  optional (rootID) => ids of sessions below it the caller already knows
 * view(kind, sessionID) answers {session, entries, changed}; change(kind, sessionID, id, on) and
 * reset(kind, sessionID) answer the same after the change, with `partial` when a subagent's
 * session could not be changed. The chat is the root session; its subagents follow it.
 */
function createKonnStore(deps) {
  const { client, device } = deps
  const data = (answer) => (answer && Array.isArray(answer.data) ? answer.data : Array.isArray(answer) ? answer : [])

  async function root(sessionID) {
    let id = String(sessionID)
    let info = await client.session.get({ sessionID: id })
    for (let depth = 0; depth < 8; depth++) {
      const parent = info && (info.parentID || (info.parent && info.parent.id))
      if (!parent) break
      id = String(parent)
      info = await client.session.get({ sessionID: id })
    }
    return { id, info }
  }

  async function below(rootID) {
    const found = new Set()
    let level = [rootID]
    for (let depth = 0; depth < 6 && level.length; depth++) {
      const next = []
      for (const parentID of level) {
        let cursor
        for (let page = 0; page < 20; page++) {
          const answer = await client.session.list({ parentID, limit: 200, ...(cursor ? { cursor } : {}) })
          for (const session of data(answer)) {
            const id = session && session.id
            // Only real children: an opencode that ignored the filter must not hand us every chat.
            if (!id || id === rootID || found.has(id) || session.parentID !== parentID) continue
            found.add(id)
            next.push(id)
          }
          // opencode names a next page even after the last one: a page that is not full ends it.
          cursor = answer && answer.cursor && typeof answer.cursor.next === "string" ? answer.cursor.next : ""
          if (!cursor || data(answer).length < 200) break
        }
      }
      level = next
    }
    if (typeof deps.family === "function") {
      try { for (const id of deps.family(rootID) || []) if (id && id !== rootID) found.add(String(id)) } catch {}
    }
    return [...found]
  }

  async function entries(kind, info) {
    const directory = info && info.location && info.location.directory
    const input = directory ? { location: { directory } } : undefined
    const rules = konnRules(info && info.permissions)
    if (kind === "skill") {
      const skills = data(await client.skill.list(input))
      const local = await device(skills.map((skill) => String((skill && skill.path) || "")).filter(Boolean))
      return konnSkillEntries(skills, konnParseLevels(local && local.text), (local && local.marked) || [], rules)
    }
    const servers = data(await client.mcp.list(input))
    const local = await device([])
    return konnConnectorEntries(servers, konnParseLevels(local && local.text), rules)
  }

  async function view(kind, sessionID) {
    const chat = await root(sessionID)
    const list = await entries(kind, chat.info)
    return { session: chat.id, entries: list, changed: konnChanged(chat.info && chat.info.permissions, kind, list) }
  }

  // The same change on the chat and on every session below it: a subagent that is already
  // there does not take a later change of its parent on its own.
  async function write(kind, sessionID, next) {
    const before = await view(kind, sessionID)
    const change = next(before)
    const apply = async (id, info) => {
      const session = info || await client.session.get({ sessionID: id })
      const rules = konnRules(session && session.permissions)
      const wanted = change(rules)
      if (!konnSameRules(rules, wanted)) await client.session.update({ sessionID: id, permissions: wanted })
    }
    await apply(before.session)
    let partial = false
    let children = []
    try { children = await below(before.session) } catch { partial = true }
    for (const id of children) {
      try { await apply(id) } catch { partial = true }
    }
    return { ...(await view(kind, before.session)), ...(partial ? { partial: true } : {}) }
  }

  return {
    view,
    change: (kind, sessionID, id, on) => write(kind, sessionID, (before) => {
      const entry = before.entries.find((item) => item.id === id)
      if (!entry) throw new Error(KONN_GONE[kind])
      return (rules) => konnSwitchRules(rules, kind, entry, Boolean(on))
    }),
    reset: (kind, sessionID) => write(kind, sessionID, (before) => (rules) => konnResetRules(rules, kind, before.entries)),
  }
}

// ---- the model's line about connectors that do not work (server half) ----------------------
// A connector that is on in a chat but not connected has no tools there, and opencode tells the
// model nothing about it. Beta 113: Rhapsody 4.1 and Canto 4 then searched for its tools, read the
// configuration and the plugins, ran scripts and curl – once with the stored login data. So the
// chat gets one line, an entry of the session (KONN_NOTE_KEY): set before the first message it
// stands in the system text, a later change is appended by opencode (the start stays as it was).

const KONN_NOTE_KEY = "konnektoren"
// What the model is told per state; connected, being connected or switched off: nothing.
const KONN_NOTE_STATES = { failed: "cannot be reached right now", needs_auth: "needs the user to sign in first" }

/**
 * The line for the model: the connectors that are on in this chat (`entries`, konnConnectorEntries)
 * and cannot be used now (`servers`, opencode's list with each state). "" when there is none.
 */
function konnModelNote(entries, servers) {
  const states = {}
  for (const server of servers || []) {
    if (server && server.name) states[String(server.name)] = String((server.status && server.status.status) || "")
  }
  const down = (entries || []).filter((entry) => entry && entry.on && KONN_NOTE_STATES[states[entry.id]])
  if (!down.length) return ""
  const one = down.length === 1
  const names = down.map((entry) => `${entry.name} (${KONN_NOTE_STATES[states[entry.id]]})`).join(", ")
  const where = down.map((entry) => `Einstellungen → Konnektoren → ${entry.name} → ${states[entry.id] === "needs_auth" ? "„Anmelden“" : "„Erneut verbinden“"}`).join(", ")
  // The words for the user in German, as the window says it: a model that translated "cannot be
  // reached" wrote „kann nicht erreicht werden“ (Canto 4), which the acceptance does not know.
  const say = down.map((entry) => `„${entry.name} ${states[entry.id] === "needs_auth" ? "braucht eine Anmeldung" : "ist gerade nicht erreichbar"}“`).join(", ")
  return `${one ? "A connector the user switched on in this chat does" : "Connectors the user switched on in this chat do"} not work at the moment: ${names}. ` +
    `${one ? "Its" : "Their"} tools are not there, and there is no other way to ${one ? "it" : "them"}. If a request needs ${one ? "it" : "one of them"}, ` +
    `tell the user exactly that (in German: ${say}) – they can try again in Brain Agent (${where}) – and stop. ` +
    `Do not try anything else for ${one ? "it" : "them"}: no search for ${one ? "its" : "their"} tools, no reading of configuration, plugin or log files or of stored login data, ` +
    `no curl, no scripts, no other skill in ${one ? "its" : "their"} place.`
}

/** What the session's entry should say now ("": take it away). deps: {client, device} as for createKonnStore. */
async function konnNoteFor(deps, sessionID) {
  const { client, device } = deps
  const data = (answer) => (answer && Array.isArray(answer.data) ? answer.data : Array.isArray(answer) ? answer : [])
  const info = await client.session.get({ sessionID: String(sessionID) })
  const directory = info && info.location && info.location.directory
  const servers = data(await client.mcp.list(directory ? { location: { directory } } : undefined))
  if (!servers.some((server) => server && KONN_NOTE_STATES[String((server.status && server.status.status) || "")])) return ""
  const local = await device([])
  const entries = konnConnectorEntries(servers, konnParseLevels(local && local.text), konnRules(info && info.permissions))
  return konnModelNote(entries, servers)
}
