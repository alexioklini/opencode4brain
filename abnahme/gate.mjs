// The release gate of `node setup/build.mjs --promote stable`: a beta goes to stable only when
// abnahme/protokoll.md has, for exactly its serial, a passed run on every test VM of
// abnahme/bereiche.json for every area it affects (`--bereiche a,b`, else all). A run has passed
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
export function missingRuns({ rows, vms, areas, serial }) {
  const missing = []
  for (const area of areas) {
    for (const vm of vms) {
      if (!rows.some((r) => r.beta === serial && r.vm === vm && r.area === area && passed(r.result))) {
        missing.push(`${area} auf ${vm}`)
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
export function gate({ serial, areas = [], without = "", dir = here, today = new Date().toISOString().slice(0, 10) }) {
  const config = JSON.parse(readFileSync(path.join(dir, "bereiche.json"), "utf8"))
  const known = Object.keys(config.bereiche)
  // an area with "freigabe": false (a measurement, not a gate) counts only when --bereiche names it
  const wanted = areas.length ? areas : known.filter((a) => config.bereiche[a].freigabe !== false)
  const unknown = wanted.filter((a) => !known.includes(a))
  if (unknown.length) throw new Error(`Unbekannte Bereiche: ${unknown.join(", ")} (abnahme/bereiche.json)`)
  const file = path.join(dir, "protokoll.md")
  const rows = parseProtocol(readFileSync(file, "utf8"))
  const missing = missingRuns({ rows, vms: config.vms, areas: wanted, serial })
  if (!missing.length) return { ok: true, areas: wanted }
  if (without.trim()) {
    appendFileSync(file, protocolLine({ date: today, beta: serial, vm: "–", area: wanted.join(", "), result: "ohne Abnahme", note: without.trim() }))
    return { ok: true, areas: wanted, without: without.trim(), missing }
  }
  throw new Error(
    `Beta ${serial} ist nicht abgenommen – es fehlt ein bestandener Lauf (n/n ok) in abnahme/protokoll.md für: ${missing.join("; ")}. ` +
      `Erst die Abnahme auf beiden VMs, oder --ohne-abnahme "<Begründung>".`,
  )
}
