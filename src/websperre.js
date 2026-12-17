// Web addresses the operator blocks centrally (owner's rule 2026-12-17): the router keeps the list
// (»Gesperrte Webadressen«, GET /v1/web/sperrliste with the device's API key), the plugin fetches it
// every five minutes and refuses the model's own calls that would open such an address – webfetch
// (and any tool whose name says fetch, with a url), and in a shell command or code mode every
// http(s) address plus what curl, wget, Invoke-WebRequest … are given without a scheme.
// An entry {art: "domain", wert: host} blocks the host and all its subdomains, {art: "prefix",
// wert: url} every address that starts with it. Without an answer from the router the last list
// stays; a device that never got one blocks nothing (the router's own models are out of reach then
// anyway). A script that builds an address at run time can still get round it – the network's
// filter is the wall, this is the agent's own rule.
// Plain script without imports or exports, like zugang.js: build.mjs inlines it into the server half.

const WEB_REFUSAL = "Not allowed: the administrator has blocked this web address for Brain Agent. Do not try it another way (no other tool, program, spelling, mirror, cache or translation service of the page). Tell the user that the address is blocked; they ask IT if they need it."
const WEB_TOOLS = /fetch/i
const WEB_SHELL_TOOLS = ["bash", "shell", "execute"]
const WEB_CLIENTS = /^(curl|wget|wget2|http|https|xh|aria2c|invoke-webrequest|iwr|invoke-restmethod|irm|start-bitstransfer)$/i
const WEB_URL = /\bhttps?:\/\/[^\s"'`<>|;)\]}]+/gi
const WEB_TTL = 5 * 60 * 1000

/** One entry of the router's list in the shape compared here, or null when it makes no sense. */
function webEntry(entry) {
  if (!entry || typeof entry !== "object") return null
  const value = String(entry.wert || "").trim()
  if (entry.art === "domain") {
    const host = value.toLowerCase().replace(/\.+$/, "")
    return host && !/[\/\s:@]/.test(host) ? { art: "domain", host } : null
  }
  if (entry.art === "ip") {
    // an IPv6 address of a blocked name (router 0.1.322+), compared as the URL parser writes it
    try { return { art: "ip", host: new URL("http://[" + value.replace(/^\[|\]$/g, "") + "]/").hostname.replace(/^\[|\]$/g, "") } } catch { return null }
  }
  if (entry.art === "prefix") {
    try {
      const url = new URL(value)
      if (!/^https?:$/.test(url.protocol)) return null
      return { art: "prefix", host: url.hostname.toLowerCase().replace(/\.+$/, ""), port: url.port, path: url.pathname + url.search }
    } catch { return null }
  }
  return null
}

/** `address` (a full http(s) URL) is blocked by one of `entries` (webEntry shapes). */
function webBlocked(address, entries) {
  let url
  try { url = new URL(address) } catch { return false }
  if (!/^https?:$/.test(url.protocol)) return false
  const host = url.hostname.toLowerCase().replace(/\.+$/, "").replace(/^\[|\]$/g, "")
  const rest = url.pathname + url.search
  return entries.some((entry) => entry.art === "ip" ? host === entry.host
    : entry.art === "domain"
    ? host === entry.host || host.endsWith("." + entry.host)
    : host === entry.host && (!entry.port || entry.port === url.port) && rest.startsWith(entry.path))
}

/** The addresses a tool call would open, as full URLs. */
function webAddresses(tool, args) {
  if (!args || typeof args !== "object") return []
  const name = String(tool || "").toLowerCase()
  const out = []
  if (WEB_SHELL_TOOLS.includes(name)) {
    const text = String((name === "execute" ? args.code : args.command) || "")
    for (const match of text.matchAll(WEB_URL)) out.push(match[0])
    for (const segment of text.split(/&&|\|\||[;\n|]/)) {
      const words = segment.trim().split(/\s+/).map((word) => word.replace(/^["']+|["']+$/g, ""))
      const program = (words[0] || "").replace(/\\/g, "/").split("/").pop().replace(/\.exe$/i, "")
      if (!WEB_CLIENTS.test(program)) continue
      for (const word of words.slice(1)) {
        if (!word.startsWith("-") && !/^[a-z]+:\/\//i.test(word) && /^[a-z0-9-]+(\.[a-z0-9-]+)+(:\d+)?(\/|$)/i.test(word)) out.push("http://" + word)
      }
    }
    return out
  }
  if (WEB_TOOLS.test(name)) {
    for (const value of Object.values(args)) {
      if (typeof value !== "string") continue
      if (/^https?:\/\//i.test(value.trim())) out.push(value.trim())
      else if (/^[a-z0-9-]+(\.[a-z0-9-]+)+(:\d+)?(\/|$)/i.test(value.trim())) out.push("http://" + value.trim())
    }
  }
  return out
}

/**
 * The lock as the server half uses it. deps: {load: async () => router answer, now, ttl}.
 * check(tool, args) → refusal or null; asks the router again when the list is older than ttl.
 */
function createWebSperre(deps) {
  const now = deps.now || Date.now
  const ttl = deps.ttl || WEB_TTL
  let entries = []
  let at = -Infinity
  let pending = null
  const refresh = () => {
    if (!pending) {
      pending = Promise.resolve().then(deps.load).then((answer) => {
        if (answer && Array.isArray(answer.eintraege)) entries = answer.eintraege.map(webEntry).filter(Boolean)
      }).catch(() => {}).finally(() => { at = now(); pending = null })
    }
    return pending
  }
  return {
    async check(tool, args) {
      const addresses = webAddresses(tool, args)
      if (!addresses.length) return null
      if (now() - at > ttl) await Promise.race([refresh(), new Promise((resolve) => setTimeout(resolve, 3000))])
      return addresses.some((address) => webBlocked(address, entries)) ? WEB_REFUSAL : null
    },
    refresh,
  }
}
