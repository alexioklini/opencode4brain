// Shared core of the opencode PII review plugin (terminal and desktop).
// Plain script without imports or exports: build.mjs inlines it into both
// entry points, so the desktop bundle stays a single CommonJS file.

const PII_STATUS = {
  pending: "offen",
  confirmed: "korrekt",
  false_positive: "Fehlalarm",
  applied: "übernommen",
}

const PII_KIND = {
  name: "Name", adresse: "Adresse", telefon: "Telefon", email: "E-Mail", iban: "IBAN",
  datum: "Datum", firma: "Firma", ort: "Ort", ausweis: "Ausweis", konto: "Konto",
}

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

  async function pending(sessionID) {
    const sid = await routerSession(sessionID)
    const data = await call("POST", "/v1/privacy/review/pending", { session_ids: [sid] })
    return (data && data.pending && data.pending[sid]) || 0
  }

  // 404 means the session has no PII activity yet: report it as empty.
  async function review(sessionID) {
    const sid = await routerSession(sessionID)
    try {
      return await call("GET", "/v1/privacy/sessions/" + encodeURIComponent(sid) + "/review")
    } catch (error) {
      if (error.status === 404) return { findings: [], counts: {} }
      throw error
    }
  }

  async function decide(sessionID, decisions) {
    const sid = await routerSession(sessionID)
    const body = { decisions }
    if (user) body.user = user
    return call("POST", "/v1/privacy/sessions/" + encodeURIComponent(sid) + "/review", body)
  }

  return { pending, review, decide, user }
}

function piiKind(kind) {
  return PII_KIND[kind] || kind || "PII"
}

function piiStatus(status) {
  return PII_STATUS[status] || status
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
function piiOptionsFromConfig(text, pluginName) {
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
    if (name === pluginName && options.baseURL && options.apiKey) return options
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
  if (given && given.baseURL && given.apiKey) return given
  for (const file of piiConfigFiles(env, home)) {
    let text
    try {
      text = readFile(file)
    } catch {
      continue
    }
    const found = piiOptionsFromConfig(text, "opencode4brain")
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
