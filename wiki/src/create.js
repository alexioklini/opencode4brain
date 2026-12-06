// Creating a collection for a folder from the side panel: what the chat does with
// "mach diesen Ordner durchsuchbar", run directly. Plain JavaScript, so that the test can
// load it without a build; the panel bundles it.
import { execFile } from "node:child_process"
import fs from "node:fs"
import os from "node:os"
import path from "node:path"

// As wiki.py takes it: letters (also ä ö ü ß), digits, spaces, '.', '_' and '-'; no path characters.
export const NAME = /^[\p{L}\p{N}][\p{L}\p{N} ._-]{0,63}$/u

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

function parse(text) {
  try {
    return JSON.parse(text)
  } catch {
    return null
  }
}

/** Where wiki.py stores a new collection: ~/Wissen/<name> (LLM_WIKI_HOME overrides). */
export function storageFor(name, env = process.env) {
  const home = env.HOME || env.USERPROFILE || os.homedir()
  return path.join(env.LLM_WIKI_HOME || path.join(home, "Wissen"), name)
}

// What a surface says for the `reason` of a failed wiki.py call (never its `error` text).
export const SENTENCES = {
  unknown: "Die Sammlung gibt es nicht mehr.",
  exists: "Den Namen gibt es schon.",
  invalid_name: "Der Name ist nicht zulässig.",
  not_empty: "Der Ordner ist nicht leer. Bitte einen leeren Ordner wählen.",
  inside_source: "Der Speicherort darf nicht in einer Quelle liegen.",
  not_source: "Die Quelle gibt es nicht mehr.",
  unreachable: "Nicht erreichbar.",
  no_permission: "Keine Berechtigung.",
  busy: "Läuft gerade schon.",
}
export const OTHER = "Das hat nicht geklappt."
export const NOT_SET_UP = "Wissen ist noch nicht eingerichtet."

/** The sentence for a wiki.py answer that failed. */
export function sentence(answer) {
  return SENTENCES[answer?.reason] || OTHER
}

/**
 * Creates the collection `name` (stored in ~/Wissen/<name>) and takes the folder in as its source;
 * for a name that already has this folder as a source, takes it in again where it is stored.
 * Returns { ok, error?, name, path, files, unreadable, converted, pii }. Never throws.
 */
export async function createCorpus(input, deps = {}) {
  const env = deps.env || childEnv()
  const exec = deps.exec || run
  const folder = String(input?.folder || "").trim()
  const name = String(input?.name || "").trim().normalize("NFC")
  const fail = (error) => ({ ok: false, error })
  if (!folder || !path.isAbsolute(folder)) return fail("Bitte einen Ordner wählen.")
  let stat = null
  try {
    stat = fs.statSync(folder)
  } catch {}
  if (!stat?.isDirectory()) return fail(SENTENCES.unreachable)
  if (!NAME.test(name) || /[ .]$/.test(name)) return fail(SENTENCES.invalid_name)
  const script = deps.script ?? findScript(deps.packageRoot || "")
  if (!script) return fail(NOT_SET_UP)
  const python = deps.python || (await findPython(env, deps.platform, exec))
  if (!python) return fail(NOT_SET_UP)
  const wiki = (args, timeout) => exec(python[0], [...python.slice(1), script, ...args, "--json"], { env, timeout, cwd: folder })

  // A name that is taken by another collection is not handed to this one; the same folder is taken in
  // again where that collection is stored (never a new storage location for it).
  const listed = parse((await wiki(["list"], 60_000)).stdout)
  if (!listed || listed.error) return fail(NOT_SET_UP)
  const taken = (listed.wikis || []).find((row) => row.name === name)
  let target = storageFor(name, env)
  if (taken) {
    const sources = parse((await wiki(["sources", "--wiki", name], 60_000)).stdout)?.sources || []
    if (!sources.some((row) => path.resolve(row.path) === path.resolve(folder))) return fail(SENTENCES.exists)
    target = taken.path
  } else {
    const made = await wiki(["init", target, "--name", name], 60_000)
    if (made.code !== 0) return fail(sentence(parse(made.stdout)))
  }
  const takenIn = await wiki(["source", "add", folder, "--wiki", name], 60 * 60_000)
  const report = parse(takenIn.stdout)
  if (!report || report.error || takenIn.code !== 0) return fail(sentence(report))
  return {
    ok: true,
    name,
    path: target,
    files: report.collection?.files ?? report.corpus?.files ?? 0,
    unreadable: report.collection?.unreadable ?? report.corpus?.unreadable ?? 0,
    converted: report.counts?.converted ?? 0,
    pii: report.pii?.status ?? "",
  }
}

/** One line for the panel. */
export function summary(result) {
  if (!result?.ok) return result?.error || OTHER
  return `„${result.name}“ angelegt: ${result.files} Dateien` + (result.unreadable ? `, ${result.unreadable} ohne Text.` : ".")
}
