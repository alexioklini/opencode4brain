// The release gate of `node setup/build.mjs --promote stable`: a beta goes to stable only when
// abnahme/protokoll.md has, for exactly its serial, a passed run on every test VM of
// abnahme/bereiche.json for every area it affects (`--bereiche a,b`, else all). By default the short
// acceptance counts (an area's list »kurz«, about 1 h a VM in all; in the protocol »<area>-kurz«; a
// full run counts too); `--voll` asks for the full runs (2026-12-11: the full suites are for work on
// a feature, too long before every release). A run has passed
// when its result is "n/n ok" or "k/n ok, m bekannt" with k + m = n (known problems, faelle.json). `--ohne-abnahme "<Begründung>"` lets it through and writes the
// reason into the protocol.
import { appendFileSync, readFileSync } from "node:fs"
import path from "node:path"
import { fileURLToPath } from "node:url"

const here = path.dirname(fileURLToPath(import.meta.url))

export function parseProtocol(text) {
  const rows = []
  for (const line of text.split("\n")) {
    if (!line.startsWith("|")) continue
    const cells = line.split("|").slice(1, -1).map((c) => c.trim())
    if (cells.length < 5 || !/^\d{4}-\d{2}-\d{2}/.test(cells[0])) continue
    const [date, beta, vm, area, result, session = "", note = ""] = cells
    rows.push({ date, beta: Number(beta), vm, area, result, session, note })
  }
  return rows
}

// »53/53 ok«, or »50/53 ok, 3 bekannt«: every case ok or a known problem (faelle.json »bekannt«)
export function passed(result) {
  const m = /^(\d+)\s*\/\s*(\d+)\s+ok(?:,\s*(\d+)\s+bekannt)?$/.exec(result || "")
  return Boolean(m) && Number(m[1]) + Number(m[3] || 0) === Number(m[2]) && Number(m[2]) > 0
}

// What is missing for this serial: ["uebersetzungen auf win-test", …]; [] when the gate is open.
// `short`: the areas whose short run counts (»<area>-kurz«, the suite of the router's page »Tests«).
export function missingRuns({ rows, vms, areas, serial, short = [] }) {
  const missing = []
  for (const area of areas) {
    const names = short.includes(area) ? [area, `${area}-kurz`] : [area]
    for (const vm of vms) {
      if (!rows.some((r) => r.beta === serial && r.vm === vm && names.includes(r.area) && passed(r.result))) {
        missing.push(`${short.includes(area) ? area + "-kurz" : area} auf ${vm}`)
      }
    }
  }
  return missing
}

export function protocolLine({ date, beta, vm, area, result, session = "", note = "" }) {
  const clean = (s) => String(s).replace(/[|\n]/g, " ").trim()
  return `| ${[date, beta, vm, area, result, session, note].map(clean).join(" | ")} |\n`
}

// Throws when the gate is closed; with a reason it stays open and the reason goes into the protocol.
// `members`: the end-to-end suites of the router's group »Abnahme« (tools/testbericht.py
// --gruppe-zeigen) – the one list of what the acceptance runs and what this gate asks for (operator
// 2026-12-20: the group in the router and bereiche.json had said different things). »<area>-kurz«
// asks for the short run of an area, any other name for a run of exactly that suite.
export function gate({ serial, areas = [], members, without = "", full = false, dir = here, today = new Date().toISOString().slice(0, 10) }) {
  const config = JSON.parse(readFileSync(path.join(dir, "bereiche.json"), "utf8"))
  const known = Object.keys(config.bereiche)
  let short = full ? [] : known.filter((a) => (config.bereiche[a].kurz || []).length)
  let wanted
  if (areas.length) {
    wanted = areas
    const unknown = wanted.filter((a) => !known.includes(a))
    if (unknown.length) throw new Error(`Unbekannte Bereiche: ${unknown.join(", ")} (abnahme/bereiche.json)`)
  } else if (Array.isArray(members)) {
    if (!members.length) throw new Error("Die Gruppe »Abnahme« im Router hat keine End-to-End-Suiten")
    // every suite of the acceptance is a short one (operator 2026-12-20): »<area>-kurz«
    const loose = members.filter((m) => !m.endsWith("-kurz"))
    if (loose.length) throw new Error(`In der Gruppe »Abnahme« sind nur Kurz-Suiten erlaubt – nicht: ${loose.join(", ")}`)
    wanted = members.map((m) => (full ? m.replace(/-kurz$/, "") : m.endsWith("-kurz") ? m.slice(0, -5) : m))
    short = full ? [] : members.filter((m) => m.endsWith("-kurz")).map((m) => m.slice(0, -5))
  } else {
    wanted = known.filter((a) => config.bereiche[a].freigabe !== false || short.includes(a))
  }
  const file = path.join(dir, "protokoll.md")
  const rows = parseProtocol(readFileSync(file, "utf8"))
  const missing = missingRuns({ rows, vms: config.vms, areas: wanted, serial, short })
  if (!missing.length) return { ok: true, areas: wanted }
  if (without.trim()) {
    appendFileSync(file, protocolLine({ date: today, beta: serial, vm: "–", area: wanted.join(", "), result: "ohne Abnahme", note: without.trim() }))
    return { ok: true, areas: wanted, without: without.trim(), missing }
  }
  throw new Error(
    `Beta ${serial} ist nicht abgenommen – es fehlt ein bestandener Lauf (n/n ok) in abnahme/protokoll.md für: ${missing.join("; ")}. ` +
      `Erst die Abnahme auf beiden VMs (abnahme.py --alle <bereich> --kurz), oder --ohne-abnahme "<Begründung>".`,
  )
}
