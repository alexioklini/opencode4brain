// Shared core of the opencode PII review plugin (terminal and desktop).
// Plain script without imports or exports: build.mjs inlines it into both
// entry points, so the desktop bundle stays a single CommonJS file.
// Texts and filter logic follow FM Showcase Web (web/src/datenschutzFunde.ts).

const PII_STATUS = {
  pending: "offen",
  confirmed: "korrekt",
  false_positive: "Fehlalarm",
  applied: "übernommen",
}

const PII_KIND = {
  name: "Name", adresse: "Adresse", email: "E-Mail", telefon: "Telefon",
  iban: "IBAN", kreditkarte: "Kreditkarte", geburtsdatum: "Datum",
  ausweisnummer: "Ausweisnummer", steuernummer: "Steuernummer",
  gesundheit: "Gesundheit", sonstiges: "Sonstiges",
}

const PII_ORIGIN = {
  query: "Eingabe", model_input: "Modell-Eingang", attachment: "Anhang", tool_result: "Werkzeugergebnis", unknown: "Unbekannt",
}

const PII_VALIDITY = {
  own_vote: "Eigene Bewertung", team: "Team", chat_rule: "Chat-Regel", session_decision: "Nur dieser Chat",
  partial: "Teilweise", ohne: "Ohne Grund",
}

// Decisions go to the router in blocks of at most this size.
const PII_BLOCK = 200

const PII_EMPTY_FILTER = { search: "", kind: "", status: "", origin: "", source: "", validity: "" }

// transport(method, path, body) -> Promise<{status, body}> with body as text.
function createPiiClient(transport, options) {
  const user = typeof options.user === "string" ? options.user.trim() : ""
  const sessions = new Map()

  async function call(method, path, body) {
    const response = await transport(method, path, body)
    let data = null
    try {
      data = response.body ? JSON.parse(response.body) : null
    } catch {
      data = null
    }
    if (response.status < 200 || response.status >= 300) {
      const message = (data && data.error && data.error.message) || `HTTP ${response.status}`
      const error = new Error(message)
      error.status = response.status
      throw error
    }
    return data
  }

  // The router derives the PII session from the opencode session id and the API key.
  async function routerSession(sessionID) {
    if (!sessions.has(sessionID)) {
      const data = await call("GET", "/v1/privacy/client-sessions/" + encodeURIComponent(sessionID))
      sessions.set(sessionID, data.session_id)
    }
    return sessions.get(sessionID)
  }

  const sessionPath = async (sessionID) => "/v1/privacy/sessions/" + encodeURIComponent(await routerSession(sessionID))

  async function pending(sessionID) {
    const sid = await routerSession(sessionID)
    const data = await call("POST", "/v1/privacy/review/pending", { session_ids: [sid] })
    return (data && data.pending && data.pending[sid]) || 0
  }

  // 404 means the session has no PII activity yet: report it as empty.
  async function review(sessionID) {
    try {
      return await call("GET", (await sessionPath(sessionID)) + "/review")
    } catch (error) {
      if (error.status === 404) return { findings: [], counts: {} }
      throw error
    }
  }

  // Any number of decisions, sent in blocks of at most 200. Returns the last review object.
  async function decide(sessionID, decisions) {
    const path = (await sessionPath(sessionID)) + "/review"
    let result = null
    for (const block of piiBlocks(decisions)) {
      const body = { decisions: block }
      if (user) body.user = user
      result = await call("POST", path, body)
    }
    return result
  }

  async function rules(sessionID, revoked) {
    try {
      return await call("GET", (await sessionPath(sessionID)) + "/review/rules" + (revoked ? "?revoked=1" : ""))
    } catch (error) {
      if (error.status === 404) return { rules: [], counts: {} }
      throw error
    }
  }

  // target: {scope: "chat"} | {scope: "source", source_key} | {scope: "column", source_key, sheet, column}
  async function createRule(sessionID, decision, target) {
    const body = { decision, scope: target.scope }
    if (target.scope !== "chat") body.source_key = target.source_key
    if (target.scope === "column") {
      body.sheet = target.sheet
      body.column = target.column
    }
    if (user) body.user = user
    return call("POST", (await sessionPath(sessionID)) + "/review/rules", body)
  }

  async function revokeRule(sessionID, ruleID) {
    const query = user ? "?user=" + encodeURIComponent(user) : ""
    return call("DELETE", (await sessionPath(sessionID)) + "/review/rules/" + Number(ruleID) + query)
  }

  // MoA runs of this opencode session, newest first; metadata only (no texts).
  async function moaRuns(sessionID, limit) {
    const query = "?client_session=" + encodeURIComponent(sessionID) + (limit ? "&limit=" + Number(limit) : "")
    const data = await call("GET", "/v1/orchestration/moa/latest" + query)
    return (data && data.runs) || []
  }

  return { pending, review, decide, rules, createRule, revokeRule, moaRuns, user }
}

function piiBlocks(values) {
  const blocks = []
  for (let index = 0; index < values.length; index += PII_BLOCK) blocks.push(values.slice(index, index + PII_BLOCK))
  return blocks
}

function piiKind(kind) {
  return PII_KIND[kind] || kind || "PII"
}

function piiStatus(status) {
  return PII_STATUS[status] || status
}

function piiOriginName(origin) {
  return PII_ORIGIN[origin] || origin || ""
}

// The service reports `attachment` and `input` as data; anything else is the source's name.
function piiSourceName(occurrence) {
  const name = (occurrence && (occurrence.source_label || occurrence.source_key)) || ""
  return name === "attachment" ? "Anhang" : name === "input" ? "Eingabe" : !name || name === "unknown" ? "Unbekannt" : name
}

function piiLocationText(location) {
  if (!location) return ""
  return [location.page !== undefined && location.page !== null && "Seite " + location.page,
    location.slide !== undefined && location.slide !== null && "Folie " + location.slide,
    location.sheet && "Blatt " + location.sheet, location.column && "Spalte " + location.column,
    location.row !== undefined && location.row !== null && "Zeile " + location.row]
    .filter(Boolean).join(" · ")
}

// Origin · source · location, without the same word twice (Eingabe · Eingabe).
function piiOccurrenceText(occurrence) {
  return [...new Set([piiOriginName(occurrence.origin_kind), piiSourceName(occurrence), piiLocationText(occurrence.location)])]
    .filter(Boolean).join(" · ")
}

function piiRuleScope(rule) {
  if (rule.scope === "chat") return "Ganzer Chat"
  const source = piiSourceName({ source_key: rule.source_key || "", source_label: rule.source_label })
  return rule.scope === "column" ? `${source} · Blatt ${rule.sheet} · Spalte ${rule.column}` : "Quelle " + source
}

function piiTeams(teams) {
  return `${teams.length === 1 ? "Team" : "Teams"} ${teams.map((team) => team.name).join(", ")}`
}

// Why a value is released or confirmed. A known rule is named with its scope.
function piiReasonText(reason, rules) {
  if (!reason) return ""
  const teams = reason.teams && reason.teams.length ? piiTeams(reason.teams) : ""
  if (reason.kind === "own_vote") return teams ? "Eigene Bewertung · gilt für " + teams : "Eigene Bewertung"
  if (reason.kind === "team") return teams || "Team"
  if (reason.kind === "chat_rule") {
    const rule = (rules || []).find((item) => item.id === reason.rule_id)
    return rule ? "Chat-Regel: " + piiRuleScope(rule) : "Chat-Regel"
  }
  if (reason.kind === "partial") return reason.parts && reason.parts.length ? "Teil kein Name: " + reason.parts.join(" ") : "Teil kein Name"
  if (reason.kind === "session_decision") return "Nur dieser Chat"
  return reason.kind
}

function piiValidity(finding) {
  return (finding.reason && finding.reason.kind) || "ohne"
}

// Rule scopes that follow from a finding's occurrences: columns, then sources, then the whole chat.
function piiRuleTargets(finding) {
  const columns = new Map()
  const sources = new Map()
  for (const occurrence of finding.occurrences || []) {
    if (!occurrence.source_key || occurrence.source_key === "unknown") continue
    const source = piiSourceName(occurrence)
    if (!sources.has(occurrence.source_key)) {
      sources.set(occurrence.source_key, { scope: "source", source_key: occurrence.source_key, title: "Diese Quelle: " + source })
    }
    const sheet = occurrence.location && occurrence.location.sheet
    const column = occurrence.location && occurrence.location.column
    if (sheet && column) {
      const key = JSON.stringify([occurrence.source_key, sheet, column])
      if (!columns.has(key)) {
        columns.set(key, { scope: "column", source_key: occurrence.source_key, sheet, column,
          title: `Diese Spalte: ${source} · Blatt ${sheet} · Spalte ${column}` })
      }
    }
  }
  return [...columns.values(), ...sources.values(), { scope: "chat", title: "Überall in diesem Chat" }]
}

// What the findings actually contain: only that is offered as a filter.
function piiFilterValues(findings) {
  const kinds = new Map()
  const statuses = new Set()
  const origins = new Set()
  const sources = new Map()
  const validities = new Set()
  for (const finding of findings) {
    kinds.set(finding.kind, (kinds.get(finding.kind) || 0) + 1)
    statuses.add(finding.status)
    validities.add(piiValidity(finding))
    for (const occurrence of finding.occurrences || []) {
      origins.add(occurrence.origin_kind)
      sources.set(occurrence.source_key, piiSourceName(occurrence))
    }
  }
  return {
    kinds: [...kinds].map(([id, count]) => ({ id, title: piiKind(id), count })),
    statuses: [...statuses].map((id) => ({ id, title: piiStatus(id) })),
    origins: [...origins].map((id) => ({ id, title: piiOriginName(id) })),
    sources: [...sources].map(([id, title]) => ({ id, title })),
    validities: [...validities].map((id) => ({ id, title: PII_VALIDITY[id] || id })),
  }
}

function piiSearchText(finding, rules) {
  return [finding.surface, finding.context_before, finding.context_after,
    ...(finding.variants || []).map((variant) => variant.surface),
    ...(finding.occurrences || []).flatMap((occurrence) =>
      [piiOccurrenceText(occurrence), occurrence.context_before, occurrence.context_after]),
    piiReasonText(finding.reason, rules)]
    .filter(Boolean).join("\n").toLocaleLowerCase("de")
}

// A chosen value that no longer occurs does not filter any more.
function piiFilter(findings, filter, rules) {
  const values = piiFilterValues(findings)
  const has = (list, id) => list.some((item) => item.id === id)
  const kind = filter.kind && has(values.kinds, filter.kind) ? filter.kind : ""
  const status = filter.status && has(values.statuses, filter.status) ? filter.status : ""
  const origin = filter.origin && has(values.origins, filter.origin) ? filter.origin : ""
  const source = filter.source && has(values.sources, filter.source) ? filter.source : ""
  const validity = filter.validity && has(values.validities, filter.validity) ? filter.validity : ""
  const search = String(filter.search || "").trim().toLocaleLowerCase("de")
  return findings.filter((finding) => (!kind || finding.kind === kind)
    && (!status || finding.status === status)
    && (!origin || (finding.occurrences || []).some((occurrence) => occurrence.origin_kind === origin))
    && (!source || (finding.occurrences || []).some((occurrence) => occurrence.source_key === source))
    && (!validity || piiValidity(finding) === validity)
    && (!search || piiSearchText(finding, rules).includes(search)))
}

function piiFilterActive(filter) {
  return Object.keys(PII_EMPTY_FILTER).some((key) => String(filter[key] || "").trim())
}

// Groups by kind in first-seen order; each group lists open findings first.
function piiGroups(findings) {
  const groups = new Map()
  for (const finding of findings) {
    if (!groups.has(finding.kind)) groups.set(finding.kind, [])
    groups.get(finding.kind).push(finding)
  }
  return [...groups].map(([kind, items]) => {
    const sorted = piiSortedFindings({ findings: items })
    return { kind, title: piiKind(kind), findings: sorted, open: sorted.filter((finding) => finding.status === "pending").length }
  })
}

function piiContext(finding, width) {
  const limit = width || 40
  const before = String(finding.context_before || "").replace(/\s+/g, " ")
  const after = String(finding.context_after || "").replace(/\s+/g, " ")
  const left = before.length > limit ? "…" + before.slice(-limit) : before
  const right = after.length > limit ? after.slice(0, limit) + "…" : after
  return left + "[" + finding.surface + "]" + right
}

// Words for a partial false positive: separated by commas, 1-8 entries, up to 80 characters each.
function piiParts(text) {
  const parts = String(text || "")
    .split(",")
    .map((part) => part.trim())
    .filter(Boolean)
  if (!parts.length) return null
  if (parts.length > 8 || parts.some((part) => part.length > 80)) {
    throw new Error("Höchstens 8 Wörter mit je bis zu 80 Zeichen, durch Kommas getrennt.")
  }
  return parts
}

// Decisions for every open finding of a list (group scope for grouped findings).
function piiDecisionsFor(findings, decision) {
  return findings.filter((finding) => finding.status === "pending").map((finding) => ({ id: finding.id, decision }))
}

// May this finding (or variant) be set to `decision` now? Open ones always; a confirmed one can be
// released; a released one can be confirmed again only when the user released it (not a team or a rule).
function piiCanDecide(item, decision) {
  if (item.status === "pending") return true
  if (item.status === "confirmed") return decision === "false_positive"
  const reason = item.reason && item.reason.kind
  return item.status === "false_positive" && decision === "confirmed" && (reason === "own_vote" || reason === "session_decision")
}

// Decisions that set every finding of a list to `decision`, already decided ones included (re-rating).
// One decision per spelling, so a group with mixed states changes only where it can.
function piiRedecisions(findings, decision) {
  const decisions = []
  for (const finding of findings) {
    const variants = finding.variants && finding.variants.length ? finding.variants : [finding]
    for (const variant of variants) {
      if (piiCanDecide(variant, decision)) decisions.push({ id: variant.id, decision, scope: "variant" })
    }
  }
  return decisions
}

// Everything that belongs to one person, in first-seen order: new findings and already rated ones.
// Without an identity from the service a finding stands alone. The title is the person's name.
function piiIdentities(findings) {
  const groups = new Map()
  for (const finding of findings) {
    const id = finding.identity_id || "finding:" + finding.id
    if (!groups.has(id)) groups.set(id, { id, title: "", fresh: [], rated: [] })
    const group = groups.get(id)
    if (!group.title) group.title = finding.identity_label || ""
    ;(finding.status === "pending" ? group.fresh : group.rated).push(finding)
  }
  return [...groups.values()].map((group) => {
    const all = group.fresh.concat(group.rated)
    const name = all.find((finding) => finding.kind === "name")
    return { ...group, title: group.title || (name || all[0]).surface, findings: all }
  })
}

// Plugin name of a package spec: a local path, name@version, a Git URL or github:owner/repo#tag.
function piiPackageName(spec) {
  return String(spec)
    .replace(/#.*$/, "")
    .replace(/[\\/]+$/, "")
    .split(/[\\/:]/)
    .pop()
    .replace(/\.git$/, "")
    .replace(/@.*$/, "")
}

// opencode 2.4 hands an empty ctx.options to local TUI plugins. Fallback: the
// options of this plugin's own entry in opencode.json ("plugins": [{package, options}]).
// Same placeholders as opencode: {env:NAME} and {file:path} (relative to the config
// file's folder, ~/ = home, trailing line breaks removed).
function piiSubstitute(value, context) {
  if (typeof value !== "string" || !context) return value
  return value
    .replace(/\{env:([^}]+)\}/g, (_, name) => (context.env && context.env[name.trim()]) || "")
    .replace(/\{file:([^}]+)\}/g, (_, file) => {
      let target = file.trim()
      if (target.startsWith("~/") || target.startsWith("~\\")) target = context.home + "/" + target.slice(2)
      else if (!/^([a-zA-Z]:[\\/]|[\\/])/.test(target)) target = context.dir + "/" + target
      try {
        return String(context.readFile(target)).replace(/[\r\n]+$/, "")
      } catch {
        return ""
      }
    })
}

function piiOptionsFromConfig(text, pluginName, context) {
  let config
  try {
    config = JSON.parse(text)
  } catch {
    return null
  }
  const entries = (config && (config.plugins || config.plugin)) || []
  for (const entry of entries) {
    const spec = Array.isArray(entry) ? entry[0] : entry && typeof entry === "object" ? entry.package : entry
    const options = Array.isArray(entry) ? entry[1] : entry && typeof entry === "object" ? entry.options : null
    if (typeof spec !== "string" || !options) continue
    const name = piiPackageName(spec)
    if (name !== pluginName) continue
    const resolved = {}
    for (const [field, value] of Object.entries(options)) resolved[field] = piiSubstitute(value, context)
    if (resolved.baseURL && resolved.apiKey) return resolved
  }
  return null
}

function piiConfigFiles(env, home) {
  const files = []
  if (env.OPENCODE_CONFIG) files.push(env.OPENCODE_CONFIG)
  // opencode uses ~/.config/opencode on macOS, Linux and Windows; APPDATA is a fallback.
  const bases = [env.XDG_CONFIG_HOME || home + "/.config"]
  if (env.APPDATA) bases.push(env.APPDATA)
  for (const base of bases) {
    files.push(base + "/opencode/opencode.json", base + "/opencode/opencode.jsonc", base + "/opencode/config.json")
  }
  return files
}

function piiResolveOptions(given, readFile, env, home) {
  const unresolved = (value) => typeof value !== "string" || !value || /\{(env|file):/.test(value)
  if (given && !unresolved(given.baseURL) && !unresolved(given.apiKey)) return given
  for (const file of piiConfigFiles(env, home)) {
    let text
    try {
      text = readFile(file)
    } catch {
      continue
    }
    const dir = file.replace(/[\\/][^\\/]*$/, "")
    const found = piiOptionsFromConfig(text, "opencode4brain", { readFile, env, home, dir })
    if (found) return found
  }
  return given || {}
}

// Open findings first, then decided ones; stable within each group.
function piiSortedFindings(data) {
  const findings = (data && data.findings) || []
  return findings.filter((f) => f.status === "pending").concat(findings.filter((f) => f.status !== "pending"))
}

function piiOpenFindings(data) {
  return ((data && data.findings) || []).filter((finding) => finding.status === "pending")
}

// Router model id -> display name, from every provider's models in opencode.json.
function moaModelNames(text) {
  let config
  try {
    config = JSON.parse(text)
  } catch {
    return {}
  }
  const names = {}
  for (const provider of Object.values((config && config.provider) || {})) {
    for (const [key, model] of Object.entries((provider && provider.models) || {})) {
      if (!model || typeof model !== "object") continue
      const id = model.id || key
      const name = String(model.name || key).replace(/\s*\(.*\)\s*$/, "")
      // The MoA entry shares the router id with its base model; the plain entry wins.
      const moa = Boolean(model.options && model.options.metadata && model.options.metadata.llmrouter_moa)
      if (!moa || !names[id]) names[id] = name
    }
  }
  return names
}

function moaResolveNames(readFile, env, home) {
  for (const file of piiConfigFiles(env, home)) {
    let text
    try {
      text = readFile(file)
    } catch {
      continue
    }
    const names = moaModelNames(text)
    if (Object.keys(names).length) return names
  }
  return {}
}

const MOA_STATUS = { complete: "✓", partial: "◐", failed: "✗", cancelled: "⊘", running: "…" }

function moaSeconds(ms) {
  return typeof ms === "number" ? (ms / 1000).toFixed(1).replace(".", ",") + " s" : ""
}

function moaName(model, names) {
  return (names && names[model]) || model || "?"
}

function moaMark(step) {
  if (!step) return ""
  const mark = MOA_STATUS[step.status] || "✗"
  return step.status === "complete" ? mark : mark + (step.http_status ? " " + step.http_status : "")
}

function moaSummary(run, names) {
  const parts = ["MoA " + (MOA_STATUS[run.status] || run.status) + (run.duration_ms ? " " + moaSeconds(run.duration_ms) : "")]
  for (const expert of run.experts || []) {
    parts.push(`${moaName(expert.model, names)} ${moaMark(expert)} ${moaSeconds(expert.duration_ms)}`.trim())
  }
  if (run.synthesis) parts.push(`Synthese ${moaName(run.synthesis.model, names)} ${moaMark(run.synthesis)} ${moaSeconds(run.synthesis.duration_ms)}`.trim())
  return parts.join(" · ")
}

function moaStepLine(label, step, names) {
  const usage = step.usage || {}
  const tokens = usage.out !== undefined
    ? ` · ${(usage.fresh_in || 0) + (usage.cache_read || 0)} → ${usage.out} Token` : ""
  const cost = typeof usage.cost_list_usd === "number" ? ` · ${usage.cost_list_usd.toFixed(4).replace(".", ",")} $` : ""
  const truncated = step.truncated ? " · gekürzt" : ""
  return `${label}${moaName(step.model, names)}  ${moaMark(step)}  ${moaSeconds(step.duration_ms)}${tokens}${cost}${truncated}`
}

function moaStarted(run) {
  const first = (run.events || []).find((event) => event.kind === "run_started")
  return first && typeof first.at === "number" ? new Date(first.at * 1000) : null
}

function moaDetails(run, names) {
  const started = moaStarted(run)
  const lines = [
    `Status: ${MOA_STATUS[run.status] || ""} ${run.status}${run.duration_ms ? " · " + moaSeconds(run.duration_ms) : ""}` +
      (started ? ` · ${started.toLocaleTimeString("de-AT")}` : "") + (run.mode === "plan" ? " · Modus Plan" : ""),
    "",
    "Experten:",
  ]
  for (const expert of run.experts || []) lines.push(moaStepLine("  ", expert, names))
  if (run.synthesis) lines.push("", moaStepLine("Synthese: ", run.synthesis, names))
  lines.push("", "Die Entwürfe selbst speichert der Router nicht.")
  return lines.join("\n")
}

// When the router is asked about a session. There is no heartbeat while idle: the
// router waits a moment at the start of a turn for the review client to report in
// (llm-router >= 0.1.275), so asking is only needed
// - once when a session is opened (ends the router's "nobody reviews here" shortcut),
// - while its turn runs, and a short time after (tool results, a quick follow-up),
// - while the dialog is open or findings wait.
// `running` is true, false, or undefined when the host cannot tell; unknown counts as
// running, which is the behaviour before this pacing existed.
function createPollPacer(lingerMs) {
  const linger = typeof lingerMs === "number" ? lingerMs : 3000
  let lastSession = ""
  let activeUntil = 0
  return function due(now, sessionID, state) {
    if (!sessionID) {
      lastSession = ""
      return false
    }
    const opened = sessionID !== lastSession
    lastSession = sessionID
    if (opened) activeUntil = 0
    if (state.running !== false || state.dialog || state.pending > 0) activeUntil = now + linger
    return opened || now < activeUntil
  }
}

// "running" / "idle" from the host's synced session data, undefined when unavailable.
function piiSessionRunning(data, sessionID) {
  try {
    const status = data.session.status(sessionID)
    return status === "running" ? true : status === "idle" ? false : undefined
  } catch {
    return undefined
  }
}

// What /pii-status shows: whether the host reports a running turn and how often the
// router was actually asked. Kept in memory only; reading it asks nobody.
function createPollStats(tickMs) {
  const tick = typeof tickMs === "number" && tickMs > 0 ? tickMs : 1000
  const asks = []
  const seen = { running: 0, idle: 0, unknown: 0 }
  return {
    tick(running) {
      seen[running === true ? "running" : running === false ? "idle" : "unknown"] += tick
    },
    asked(now) {
      asks.push(now)
      while (asks.length && now - asks[0] > 600000) asks.shift()
    },
    snapshot(now) {
      return {
        last: asks.length ? asks[asks.length - 1] : null,
        minute: asks.filter((at) => now - at <= 60000).length,
        tenMinutes: asks.filter((at) => now - at <= 600000).length,
        seen: { running: seen.running, idle: seen.idle, unknown: seen.unknown },
      }
    },
  }
}

function piiStatusReport(now, sessionID, running, snapshot, info) {
  const seconds = (ms) => Math.round(ms / 1000) + " s"
  const status = running === true ? "läuft" : running === false ? "ruht" : "unbekannt"
  let verdict
  if (!sessionID) verdict = "Kein Chat geöffnet: es wird nicht gefragt."
  else if (running === undefined) {
    verdict = "opencode meldet dem Plugin keinen Status. Es fragt deshalb wie früher jede Sekunde, auch im Leerlauf."
  } else if (running) verdict = "Ein Zug läuft: die Abfrage im Sekundentakt ist richtig."
  else if (info.dialog || info.pending > 0) verdict = "Der Chat ruht, aber Funde warten oder der Dialog ist offen: es wird weiter gefragt."
  else if (snapshot.minute <= 4) verdict = "Der Chat ruht und es wird nicht gefragt: die Statusmeldung funktioniert."
  else verdict = "Der Chat ruht, in der letzten Minute wurde aber " + snapshot.minute + "-mal gefragt. Kurz nach einem Zug ist das normal; nach einer Minute Ruhe erneut prüfen."
  return [
    "Chat: " + (sessionID || "keiner"),
    "Status laut opencode: " + status,
    "Letzte Abfrage beim Router: " + (snapshot.last === null ? "noch keine" : "vor " + seconds(now - snapshot.last)),
    "Abfragen: " + snapshot.minute + " in der letzten Minute, " + snapshot.tenMinutes + " in den letzten 10 Minuten",
    "Beobachtet seit Start des Plugins: läuft " + seconds(snapshot.seen.running) + ", ruht " + seconds(snapshot.seen.idle) +
      ", unbekannt " + seconds(snapshot.seen.unknown),
    "Wartende Funde: " + (info.pending || 0) + " · Dialog " + (info.dialog ? "offen" : "geschlossen") +
      " · automatischer Dialog " + (info.autoReview === false ? "aus" : "an"),
    "",
    verdict,
  ].join("\n")
}

// Announces each finished MoA run of the open session once. The first look at a
// session only records what is already there, so old runs are not announced again.
function createMoaWatcher(client, announce, every) {
  const seen = new Map()
  let tick = 0
  return async function watch(sessionID) {
    if (!sessionID || tick++ % (every || 3) !== 0) return
    const runs = await client.moaRuns(sessionID, 5)
    const finished = runs.filter((run) => run.status !== "running")
    if (!seen.has(sessionID)) {
      seen.set(sessionID, new Set(finished.map((run) => run.id)))
      return
    }
    const known = seen.get(sessionID)
    for (const run of finished.slice().reverse()) {
      if (known.has(run.id)) continue
      known.add(run.id)
      announce(run)
    }
  }
}
