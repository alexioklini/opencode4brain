// Probe-Plugin für die Vorprüfung „Skills und Konnektoren“ (Weg C und PII-Fragen).
// PROBE_PLUGIN_DIR=<Ordner>: dorthin kommt hooks.log; dort liest es zwei Steuerdateien:
//   note.txt   Text, den der Hook „context“ an input.system anhängt (wie wiki/server.js)
//   block.txt  je Zeile ein Teil eines Werkzeugnamens oder -aufrufs; passt er, wird der Aufruf abgelehnt
import fs from "node:fs"
import path from "node:path"

const dir = process.env.PROBE_PLUGIN_DIR || ""
const read = (name) => { try { return fs.readFileSync(path.join(dir, name), "utf8").trim() } catch { return "" } }
const log = (entry) => { if (dir) try { fs.appendFileSync(path.join(dir, "hooks.log"), JSON.stringify(entry) + "\n") } catch {} }
const shape = (value, depth = 0) => {
  if (Array.isArray(value)) return depth > 1 ? `[${value.length}]` : value.map((item) => shape(item, depth + 1))
  if (value && typeof value === "object") return depth > 2 ? "{…}" : Object.fromEntries(Object.entries(value).map(([k, v]) => [k, shape(v, depth + 1)]))
  if (typeof value === "string") return value.length > 160 ? value.slice(0, 160) + `… (${value.length})` : value
  return value
}

export default {
  id: "konnektoren-vorpruefung",
  async setup(ctx) {
    log({ hook: "setup", ctx: Object.keys(ctx || {}) })
    for (const name of ["execute.before", "execute.after"]) {
      try {
        await ctx.tool.hook(name, async (input) => {
          log({ hook: "tool." + name, input: shape(input) })
          if (name !== "execute.before") return
          const text = JSON.stringify([input.tool, input.name, input.input])
          const hit = read("block.txt").split("\n").map((line) => line.trim()).filter(Boolean).find((part) => text.includes(part))
          if (hit) throw new Error(`Abgeschaltet: „${hit}“ ist in diesem Chat nicht dabei.`)
        })
      } catch (error) { log({ hook: "tool." + name, register: String(error) }) }
    }
    try {
      await ctx.session.hook("context", async (input) => {
        log({ hook: "session.context", keys: Object.keys(input || {}), input: shape(input) })
        const note = read("note.txt")
        if (note && Array.isArray(input.system)) input.system.push({ type: "text", text: note })
      })
    } catch (error) { log({ hook: "session.context", register: String(error) }) }
  },
}
