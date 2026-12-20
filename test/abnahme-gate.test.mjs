// The release gate (abnahme/gate.mjs) of `node setup/build.mjs --promote stable`.
import assert from "node:assert/strict"
import { execFileSync } from "node:child_process"
import { mkdtempSync, readFileSync, writeFileSync } from "node:fs"
import os from "node:os"
import path from "node:path"
import { test } from "node:test"
import { fileURLToPath } from "node:url"
import { gate, missingRuns, parseProtocol, passed, protocolLine } from "../abnahme/gate.mjs"

const root = path.join(path.dirname(fileURLToPath(import.meta.url)), "..")

// the real protocol's header only: its rows are real runs, the tests bring their own
function header() {
  const text = readFileSync(path.join(root, "abnahme", "protokoll.md"), "utf8")
  const at = text.indexOf("|---")
  return text.slice(0, text.indexOf("\n", at) + 1)
}

function folder(lines = []) {
  const dir = mkdtempSync(path.join(os.tmpdir(), "abnahme-gate-"))
  writeFileSync(path.join(dir, "bereiche.json"), JSON.stringify({ vms: ["mac-test", "win-test"], bereiche: { uebersetzungen: {}, wiki: {} } }))
  writeFileSync(path.join(dir, "protokoll.md"), header() + lines.map((l) => protocolLine(l)).join(""))
  return dir
}
const run = (beta, vm, area, result) => ({ date: "2026-12-08", beta, vm, area, result, session: "s-1", note: "" })

test("only n/n ok has passed", () => {
  assert.ok(passed("34/34 ok"))
  assert.ok(!passed("32/34 ok"))
  assert.ok(!passed("0/0 ok"))
  assert.ok(!passed("ohne Abnahme"))
})

test("known problems count when ok and known make all cases", () => {
  assert.ok(passed("50/53 ok, 3 bekannt"))
  assert.ok(!passed("50/53 ok, 2 bekannt"))
  assert.ok(!passed("50/53 ok, 4 bekannt"))
  assert.ok(!passed("50/53 ok, 3 bekannt, 1 ungültig"))
})

test("the protocol's table is read, its header is not", () => {
  const rows = parseProtocol(readFileSync(path.join(folder([run(68, "mac-test", "uebersetzungen", "40/40 ok")]), "protokoll.md"), "utf8"))
  assert.deepEqual(rows.map((r) => [r.beta, r.vm, r.area, r.result]), [[68, "mac-test", "uebersetzungen", "40/40 ok"]])
})

test("both VMs for every affected area, for exactly this serial", () => {
  const rows = [run(68, "mac-test", "uebersetzungen", "40/40 ok"), run(67, "win-test", "uebersetzungen", "40/40 ok"), run(68, "win-test", "uebersetzungen", "38/40 ok")]
  assert.deepEqual(missingRuns({ rows, vms: ["mac-test", "win-test"], areas: ["uebersetzungen"], serial: 68 }), ["uebersetzungen auf win-test"])
  rows.push(run(68, "win-test", "uebersetzungen", "40/40 ok"))
  assert.deepEqual(missingRuns({ rows, vms: ["mac-test", "win-test"], areas: ["uebersetzungen"], serial: 68 }), [])
})

test("the gate is closed without the runs, open with them; all areas by default", () => {
  const dir = folder([run(68, "mac-test", "uebersetzungen", "40/40 ok"), run(68, "win-test", "uebersetzungen", "40/40 ok")])
  assert.ok(gate({ serial: 68, areas: ["uebersetzungen"], dir }).ok)
  assert.throws(() => gate({ serial: 68, dir }), /wiki auf mac-test; wiki auf win-test/)
  assert.throws(() => gate({ serial: 69, areas: ["uebersetzungen"], dir }), /Beta 69 ist nicht abgenommen/)
  assert.throws(() => gate({ serial: 68, areas: ["gibt-es-nicht"], dir }), /Unbekannte Bereiche/)
})

test("--ohne-abnahme without a reason is refused", () => {
  let failed = ""
  try {
    execFileSync("node", [path.join(root, "setup", "build.mjs"), "--promote", "stable", "--ohne-abnahme", ""], { stdio: "pipe" })
  } catch (err) {
    failed = String(err.stderr)
  }
  assert.match(failed, /braucht eine Begründung/)
})

test("--ohne-abnahme lets it through and writes the reason", () => {
  const dir = folder()
  const res = gate({ serial: 70, without: "Sicherheitsfix | dringend", dir, today: "2026-12-09" })
  assert.ok(res.ok)
  const rows = parseProtocol(readFileSync(path.join(dir, "protokoll.md"), "utf8"))
  assert.deepEqual(rows.at(-1), { date: "2026-12-09", beta: 70, vm: "–", area: "uebersetzungen, wiki", result: "ohne Abnahme", session: "", note: "Sicherheitsfix   dringend" })
  // the reason does not count as a passed run
  assert.throws(() => gate({ serial: 70, dir }))
})

test("build.mjs --promote stable refuses a beta that was not accepted, before it touches stable", () => {
  const stable = readFileSync(path.join(root, "setup", "channels", "stable.json"))
  const protocol = readFileSync(path.join(root, "abnahme", "protokoll.md"), "utf8")
  const serial = JSON.parse(readFileSync(path.join(root, "setup", "channels", "beta.json"), "utf8")).serial
  if (parseProtocol(protocol).some((r) => r.beta === serial)) return // a real run of this serial is in the protocol
  let failed = ""
  try {
    execFileSync("node", [path.join(root, "setup", "build.mjs"), "--promote", "stable"], { stdio: "pipe", env: { ...process.env, BRAIN_SETUP_KEY: "/nicht/da" } })
  } catch (err) {
    failed = String(err.stderr)
  }
  // refused by the protocol, or already by the router's group (not readable, or a suite without »-kurz«)
  assert.match(failed, new RegExp(`Beta ${serial} ist nicht abgenommen|Gruppe »Abnahme«`))
  assert.deepEqual(readFileSync(path.join(root, "setup", "channels", "stable.json")), stable)
  assert.equal(readFileSync(path.join(root, "abnahme", "protokoll.md"), "utf8"), protocol)
})

test("an area that is a measurement counts only when named", () => {
  const dir = folder([run(70, "mac-test", "uebersetzungen", "40/40 ok"), run(70, "win-test", "uebersetzungen", "40/40 ok")])
  writeFileSync(path.join(dir, "bereiche.json"), JSON.stringify({ vms: ["mac-test", "win-test"], bereiche: { uebersetzungen: {}, "skills-wissen": { freigabe: false } } }))
  assert.ok(gate({ serial: 70, dir }).ok)
  assert.throws(() => gate({ serial: 70, areas: ["skills-wissen"], dir }), /skills-wissen auf mac-test/)
})

test("before a release the short acceptance counts (»<area>-kurz«), a full run too; --voll asks for the full runs", () => {
  const dir = mkdtempSync(path.join(os.tmpdir(), "abnahme-gate-"))
  writeFileSync(path.join(dir, "bereiche.json"), JSON.stringify({ vms: ["mac-test", "win-test"], bereiche: {
    uebersetzungen: { kurz: ["a"] }, messung: { freigabe: false, kurz: ["b"] }, alt: { freigabe: false } } }))
  const rows = [run(70, "mac-test", "uebersetzungen-kurz", "1/1 ok"), run(70, "win-test", "uebersetzungen", "40/40 ok"),
    run(70, "mac-test", "messung-kurz", "1/1 ok")]
  writeFileSync(path.join(dir, "protokoll.md"), header() + rows.map((l) => protocolLine(l)).join(""))
  assert.throws(() => gate({ serial: 70, dir }), /fehlt ein bestandener Lauf .* für: messung-kurz auf win-test\./)
  writeFileSync(path.join(dir, "protokoll.md"), header() + [...rows, run(70, "win-test", "messung-kurz", "1/1 ok")].map((l) => protocolLine(l)).join(""))
  assert.deepEqual(gate({ serial: 70, dir }).areas, ["uebersetzungen", "messung"])
  assert.throws(() => gate({ serial: 70, dir, full: true }), /uebersetzungen auf mac-test/)
})

test("the router's group decides: only its »-kurz« suites, nothing of bereiche.json", () => {
  const dir = mkdtempSync(path.join(os.tmpdir(), "abnahme-gate-"))
  writeFileSync(path.join(dir, "bereiche.json"), JSON.stringify({ vms: ["mac-test", "win-test"], bereiche: {
    uebersetzungen: { kurz: ["a"] }, ansichten: { freigabe: false, kurz: ["b"] }, loeschen: { kurz: ["c"] } } }))
  const rows = [run(70, "mac-test", "uebersetzungen-kurz", "1/1 ok"), run(70, "win-test", "uebersetzungen-kurz", "1/1 ok")]
  writeFileSync(path.join(dir, "protokoll.md"), header() + rows.map((l) => protocolLine(l)).join(""))
  // ansichten is in the group (although »freigabe«: false), loeschen is not
  const members = ["uebersetzungen-kurz", "ansichten-kurz"]
  assert.throws(() => gate({ serial: 70, dir, members }), /für: ansichten-kurz auf mac-test; ansichten-kurz auf win-test\./)
  const all = [...rows, ...["mac-test", "win-test"].map((vm) => run(70, vm, "ansichten-kurz", "7/7 ok"))]
  writeFileSync(path.join(dir, "protokoll.md"), header() + all.map((l) => protocolLine(l)).join(""))
  assert.deepEqual(gate({ serial: 70, dir, members }).areas, ["uebersetzungen", "ansichten"])
  assert.throws(() => gate({ serial: 70, dir, members: [] }), /keine End-to-End-Suiten/)
  assert.throws(() => gate({ serial: 70, dir, members: [...members, "fda-zuruecksetzen"] }), /nur Kurz-Suiten erlaubt – nicht: fda-zuruecksetzen/)
})
