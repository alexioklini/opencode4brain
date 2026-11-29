// Creating a corpus for a folder from the side panel: what the chat does with
// "lege einen Korpus für diesen Ordner an", run directly. Plain JavaScript, so that
// the test can load it without a build; the panel bundles it.
import { execFile } from "node:child_process"
import fs from "node:fs"
import os from "node:os"
import path from "node:path"

export const NAME = /^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$/

/** A registry name from a folder name: "Akten Müller & Co" -> "akten-mueller-co". */
export function suggestName(folder) {
  const base = path.basename(String(folder || "").replace(/[\\/]+$/, ""))
  const name = base
    .toLowerCase()
    .replace(/ä/g, "ae").replace(/ö/g, "oe").replace(/ü/g, "ue").replace(/ß/g, "ss")
    .normalize("NFKD").replace(/[^\x00-\x7f]/g, "")
    .replace(/[^a-z0-9._-]+/g, "-")
    .replace(/^[^a-z0-9]+|[-._]+$/g, "")
    .slice(0, 64)
  return NAME.test(name) ? name : ""
}

/** wiki.py: the copy the plugin installed for the agent, else the one in this package. */
export function findScript(packageRoot, home = os.homedir(), env = process.env) {
  const config = env.XDG_CONFIG_HOME ? path.join(env.XDG_CONFIG_HOME, "opencode") : path.join(home, ".config", "opencode")
  const candidates = [
    path.join(config, "skills", "llm-wiki", "scripts", "wiki.py"),
    path.join(packageRoot, "skills", "llm-wiki", "scripts", "wiki.py"),
  ]
  return candidates.find((file) => fs.existsSync(file)) || ""
}

/** A desktop app starts with a short PATH: add where Python, uv and markitdown usually are. */
export function childEnv(env = process.env, home = os.homedir(), platform = process.platform) {
  if (platform === "win32") return { ...env, PYTHONUTF8: "1" }
  const extra = [path.join(home, ".local", "bin"), "/opt/homebrew/bin", "/usr/local/bin"]
  const have = String(env.PATH || "").split(":").filter(Boolean)
  return { ...env, PYTHONUTF8: "1", PATH: [...have, ...extra.filter((dir) => !have.includes(dir))].join(":") }
}

function run(command, args, options) {
  return new Promise((resolve) => {
    execFile(command, args, { maxBuffer: 256 * 1024 * 1024, windowsHide: true, ...options }, (error, stdout, stderr) => {
      resolve({ code: error ? (typeof error.code === "number" ? error.code : -1) : 0, missing: error?.code === "ENOENT", stdout: String(stdout || ""), stderr: String(stderr || "") })
    })
  })
}

/** The command that starts Python 3.10+ here, as server.js chooses it. */
export async function findPython(env, platform = process.platform, exec = run) {
  const candidates = platform === "win32" ? [["python", []], ["py", ["-3"]], ["python3", []]] : [["python3", []], ["python", []]]
  for (const [command, args] of candidates) {
    const probe = await exec(command, [...args, "-c", "import sys; raise SystemExit(0 if sys.version_info >= (3, 10) else 1)"], { env, timeout: 8000 })
    if (probe.code === 0) return [command, ...args]
  }
  return null
}

function lastLine(text) {
  const lines = String(text || "").trim().split("\n").filter((line) => line.trim())
  return (lines[lines.length - 1] || "").replace(/^wiki:\s*/, "").slice(0, 300)
}

function parse(text) {
  try {
    return JSON.parse(text)
  } catch {
    return null
  }
}

/**
 * Creates the corpus `<folder>/.wiki`, registers it as `name` and takes the folder in.
 * Returns { ok, error?, name, path, files, unreadable, converted, pii }. Never throws.
 */
export async function createCorpus(input, deps = {}) {
  const env = deps.env || childEnv()
  const exec = deps.exec || run
  const folder = String(input?.folder || "").trim()
  const name = String(input?.name || "").trim()
  const fail = (error) => ({ ok: false, error })
  if (!folder || !path.isAbsolute(folder)) return fail("Bitte einen Ordner mit vollem Pfad angeben.")
  let stat = null
  try {
    stat = fs.statSync(folder)
  } catch {}
  if (!stat?.isDirectory()) return fail(`Kein Ordner: ${folder}`)
  if (!NAME.test(name)) return fail("Der Name darf Buchstaben, Ziffern, '.', '_' und '-' enthalten und muss mit Buchstabe oder Ziffer beginnen.")
  const script = deps.script ?? findScript(deps.packageRoot || "")
  if (!script) return fail("wiki.py nicht gefunden. opencode neu starten, damit das Plugin den Skill installiert.")
  const python = deps.python || (await findPython(env, deps.platform, exec))
  if (!python) return fail("Python 3.10 oder neuer nicht gefunden.")
  const wiki = (args, timeout) => exec(python[0], [...python.slice(1), script, ...args], { env, timeout, cwd: folder })
  const target = path.join(folder, ".wiki")

  // A name that is taken by another project is not handed to this one.
  const listed = parse((await wiki(["list", "--json"], 60_000)).stdout)
  const taken = (listed?.wikis || []).find((row) => row.name === name)
  if (taken && path.resolve(taken.path) !== path.resolve(target)) {
    return fail(`Der Name „${name}“ ist schon vergeben (${taken.path}).`)
  }

  const made = await wiki(["init", target, "--corpus", "--name", name, "--json"], 60_000)
  if (made.code !== 0) return fail(lastLine(made.stderr) || "Der Korpus konnte nicht angelegt werden.")
  const taken_in = await wiki(["import", folder, "--wiki", name, "--json"], 60 * 60_000)
  const report = parse(taken_in.stdout)
  if (!report) return fail(lastLine(taken_in.stderr) || "Der Ordner konnte nicht aufgenommen werden.")
  if (deps.dashboard) await wiki(["dashboard", "--wiki", deps.dashboard], 60_000)
  return {
    ok: true,
    name,
    path: target,
    files: report.corpus?.files ?? 0,
    unreadable: report.corpus?.unreadable ?? 0,
    converted: report.counts?.converted ?? 0,
    pii: report.pii?.status ?? "",
  }
}

/** One line for the panel. */
export function summary(result) {
  if (!result?.ok) return result?.error || "Fehlgeschlagen."
  const parts = [`Korpus „${result.name}“ angelegt: ${result.files} Dateien`]
  if (result.unreadable) parts.push(`${result.unreadable} ohne Text`)
  if (result.pii === "ok") parts.push("beim PII-Dienst angemeldet")
  return parts.join(", ") + ". Im Chat: /wiki use " + result.name
}
