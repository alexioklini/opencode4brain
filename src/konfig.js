// The agent never changes its own configuration (owner's rule 2026-12-17): no write by the model's
// own tools into opencode's configuration, data and state folders (opencode.json, plugins, skills,
// saved approvals in opencode.db), brain-setup's folder (~/.brain-setup, its wastebasket aside:
// that holds the user's own files) and the administrator's configuration of opencode
// (/Library/Application Support/opencode, /etc/opencode, %ProgramData%\opencode). Reading stays
// allowed (skills read their SKILL.md and run their scripts there; stored login data has its own
// lock, zugang.js). Neither may the model call brain-setup or opencode to change settings:
// brain-setup only for its own agents (»agents …«, skill brain-agenten) and to look (status,
// version, help, check, doctor, wissen); opencode only for its version and help.
// The rule also stands in the system text (CONFIDENTIAL_NOTE). A determined script that builds a
// path at run time can still get round this – the operating system is the wall, this is the
// agent's own rule that it knows it may not break.
// Same mechanism as zugang.js (inlined before this file, whose helpers are used): only the model's
// tool calls (`tool` `execute.before`).
// Plain script without imports or exports, like zugang.js: build.mjs inlines it into the server half.

const KONF_REFUSAL = "Not allowed: this would change the configuration of Brain Agent or opencode on this device (settings, rules, approvals, plugins, skills). You never change your own configuration – not directly, not with a script, another program or an agent you write – least of all to get round a limit. Tell the user what you wanted to do; only they change settings, in Brain Agent."
const KONF_PROGRAM_REFUSAL = "Not allowed: from a chat, brain-setup is only used for the own agents (»agents …«) and opencode not at all – their other commands change this device's setup. Tell the user what you wanted to do; only they change settings, in Brain Agent."

const KONF_WRITE_TOOLS = ["write", "edit", "multiedit", "patch", "apply_patch"]
const KONF_SHELL_TOOLS = ["bash", "shell"]
const KONF_CODE_TOOLS = ["execute"]
// Programs that write to (or remove, move, link, unpack into) the paths they are given.
const KONF_WRITERS = /^(cp|mv|rm|rmdir|unlink|touch|mkdir|ln|install|tee|truncate|dd|rsync|unzip|tar|ditto|patch|chmod|chflags|xattr|defaults|plutil|copy|xcopy|robocopy|move|del|erase|rd|ren|rename|md|mklink|set-content|add-content|out-file|new-item|copy-item|move-item|remove-item|rename-item|set-itemproperty|new-itemproperty|expand-archive|export-clixml|export-csv)$/i
// Editing in place, and script code that writes.
const KONF_INPLACE = /(^|\s)-(i|-in-place)\b|(^|\s)-[a-z]*i[a-z]*\b/
const KONF_CODE_WRITES = /open\s*\([^)]*,\s*["'][^"']*[wax+]|\.write_(text|bytes)\s*\(|write(file|filesync)\s*\(|append(file|filesync)\s*\(|createwritestream\s*\(|\b(shutil|os)\s*\.\s*(copy\w*|move|remove|unlink|rename|replace|makedirs|mkdir|rmdir|rmtree|symlink|chmod)\b|\.(unlink|rename|replace|mkdir|rmdir|symlink_to|touch)\s*\(|json\.dump\s*\(|\b(rm|rmsync|cpsync|copyfile|copyfilesync|renamesync|mkdirsync|symlinksync)\s*\(|set-content|out-file|add-content|\[io\.file\]::(write|append|copy|move|delete)/i
const KONF_BRAIN_SETUP_OK = /^(agents|status|version|--version|-v|help|--help|-h|check|doctor|wissen)$/i
const KONF_OPENCODE_OK = /^(--version|-v|version|help|--help|-h)$/i

/** The folders the model may not write into, as zugSame paths in both spellings. */
// interpreters whose own path is no target when a segment starts with it
const KONF_INTERPRETER = /^(python[\d.]*w?|node|bun|deno|bash|sh|zsh|pwsh|powershell|ruby|perl)(\.exe)?$/i

function konfRoots({ env, home, configDir, windows }) {
  const e = env || {}
  const homeDir = String(home || "")
  const roots = [
    configDir || (e.XDG_CONFIG_HOME ? e.XDG_CONFIG_HOME + "/opencode" : homeDir + "/.config/opencode"),
    homeDir + "/.config/opencode",
    (e.XDG_DATA_HOME || homeDir + "/.local/share") + "/opencode",
    (e.XDG_STATE_HOME || homeDir + "/.local/state") + "/opencode",
    e.BRAIN_SETUP_HOME || homeDir + "/.brain-setup",
    "/Library/Application Support/opencode",
    "/etc/opencode",
  ]
  if (e.APPDATA) roots.push(e.APPDATA + "/opencode")
  if (e.LOCALAPPDATA) roots.push(e.LOCALAPPDATA + "/opencode")
  roots.push((e.ProgramData || e.PROGRAMDATA || "C:/ProgramData") + "/opencode")
  const bin = zugResolve(zugSame((e.BRAIN_SETUP_HOME || homeDir + "/.brain-setup") + "/" + RUE_BIN), "")
  const all = [...new Set(roots.map((root) => zugResolve(zugSame(root), "")).flatMap(zugSpellings))]
  return { roots: all, spared: zugSpellings(bin), windows: !!windows }
}

/** `path` lies in a folder the model may not write into (and not in the wastebasket). */
function konfProtected(path, places) {
  if (!path || places.spared.some((dir) => zugInside(path, dir))) return false
  return places.roots.some((root) => zugInside(path, root))
}

/** The program of a command segment: its first word without path, quotes and .exe. */
function konfProgram(segment) {
  const words = String(segment || "").trim().replace(/^(?:[A-Za-z_][A-Za-z0-9_]*=\S*\s+)+/, "").split(/\s+/)
  let first = words[0] || ""
  if (/^(sudo|env|command|exec|nohup|time|xargs|&|\.)$/i.test(first) && words[1]) { words.shift(); first = words[0] }
  const name = first.replace(/^["'&]+|["']+$/g, "").replace(/\\/g, "/").split("/").pop().replace(/\.(exe|cmd|bat)$/i, "")
  return { name, rest: words.slice(1).map((word) => word.replace(/^["']+|["']+$/g, "")) }
}

/** The targets of the redirections in a command (`> x`, `>> x`, `2> x`, `| tee x` is a writer). */
function konfRedirects(command) {
  const out = []
  for (const match of String(command || "").matchAll(/(?:^|[^<>&=-])\d?>>?\s*(?!&)["']?([^\s"';|&)<>]+)/g)) out.push(match[1])
  return out
}

/**
 * Why the model's own call may not run: it would change the setup of this device (null when it may).
 * tool: opencode's name of the tool; args: its input; places: konfRoots; directory: the chat's folder.
 */
function konfReason(tool, args, places, directory, vars) {
  if (!args || typeof args !== "object" || !places) return null
  const name = String(tool || "").toLowerCase()
  const known = vars || {}
  const here = zugSame(directory)
  const resolve = (word, base) => zugResolve(zugExpand(zugSame(word), known), base)
  if (KONF_WRITE_TOOLS.includes(name)) {
    const paths = Object.entries(args).filter(([key, value]) => typeof value === "string" && /path|file/i.test(key)).map(([, value]) => value)
    // a patch names its files inside the text: *** Add/Update/Delete File: <path>, *** Move to: <path>
    for (const value of Object.values(args)) {
      if (typeof value !== "string") continue
      for (const match of value.matchAll(/^\*\*\*\s+(?:add|update|delete)\s+file:\s*(.+)$|^\*\*\*\s+move\s+to:\s*(.+)$/gim)) paths.push((match[1] || match[2]).trim())
    }
    return paths.some((path) => konfProtected(resolve(path, here), places)) ? KONF_REFUSAL : null
  }
  const code = KONF_CODE_TOOLS.includes(name)
  if (!KONF_SHELL_TOOLS.includes(name) && !code) return null
  const command = String((code ? args.code : args.command) || "")
  let base = args.workdir ? resolve(args.workdir, here) : here
  // Code mode and inline scripts: a protected place named in code that writes.
  // The interpreter a segment starts with is the program, not a target: a skill's own Python in
  // ~/.brain-setup/python-env running a script that saves a picture in the chat's folder is no
  // change of the setup (mac-test, Beta 201, infografik). Writing into that folder stays locked.
  const programs = code ? [] : konfSegments(command).map((segment) => {
    const word = /^\s*(?:[A-Za-z_][A-Za-z0-9_]*=\S*\s+)*["']?([^\s"']+)/.exec(segment)
    return word && KONF_INTERPRETER.test(word[1].replace(/\\/g, "/").split("/").pop()) ? resolve(word[1], base) : null
  }).filter(Boolean)
  const named = zugWords(command, base, known).some((word) => !programs.includes(word) && konfProtected(word, places))
  if (named && KONF_CODE_WRITES.test(command)) return KONF_REFUSAL
  if (code) return null
  for (const target of konfRedirects(command)) {
    if (konfProtected(resolve(target, base), places)) return KONF_REFUSAL
  }
  for (const segment of konfSegments(command)) {
    const cd = /^\s*(?:cd|pushd|set-location|sl)\s+["']?([^"'\s;|&]+)/i.exec(segment)
    const { name: program, rest } = konfProgram(segment)
    const lower = program.toLowerCase()
    if (/^brain-setup(-app|-cli)?$/.test(lower)) {
      const words = rest.filter((word) => word && !/^\d?[<>]/.test(word))   // not 2>&1, > x
      const sub = words.find((word) => !word.startsWith("-")) || words[0] || ""
      if (!KONF_BRAIN_SETUP_OK.test(sub)) return KONF_PROGRAM_REFUSAL
    }
    if (lower === "opencode" && !(rest.length && KONF_OPENCODE_OK.test(rest[0]))) return KONF_PROGRAM_REFUSAL
    const writes = KONF_WRITERS.test(program) || (/^(sed|perl|ruby)$/i.test(program) && KONF_INPLACE.test(rest.join(" ")))
    if (writes && zugWords(segment, base, known).some((word) => konfProtected(word, places))) return KONF_REFUSAL
    if (cd) base = resolve(cd[1], base)
  }
  return null
}

/** The lock as the server half uses it. deps: {env, home, configDir, windows}. check(tool, args, directory). */
/** A command's segments at && || ; | and line breaks – not inside quotes: `grep "a\\|rename" f`
 *  is one segment (win-test, Beta 271: the alternation in a grep pattern made »rename« a program that
 *  writes, and reading a skill script was locked). */
function konfSegments(command) {
  const out = []
  let cur = "", quote = ""
  const s = String(command || "")
  for (let i = 0; i < s.length; i++) {
    const ch = s[i]
    if (quote) {
      if (ch === "\\" && quote === '"' && i + 1 < s.length) { cur += ch + s[++i]; continue }
      if (ch === quote) quote = ""
      cur += ch
      continue
    }
    if (ch === '"' || ch === "'") { quote = ch; cur += ch; continue }
    if (ch === "\\" && i + 1 < s.length) { cur += ch + s[++i]; continue }
    if ((ch === "&" && s[i + 1] === "&") || (ch === "|" && s[i + 1] === "|")) { out.push(cur); cur = ""; i++; continue }
    if (ch === ";" || ch === "\n" || ch === "|") { out.push(cur); cur = ""; continue }
    cur += ch
  }
  out.push(cur)
  return out
}

function createKonfigLock(deps) {
  const e = deps.env || {}
  const places = konfRoots({ env: e, home: deps.home, configDir: deps.configDir, windows: deps.windows })
  const vars = zugVariables(e, deps.home)
  return {
    check: (tool, args, directory) => konfReason(tool, args, places, directory, vars),
    // an installed skill's file: in a folder the model cannot write into, under »skills«
    // (Bank, 22.12.2026: our own brain-ansichten/SKILL.md was held as »enthält Anweisungen«)
    installedSkill: (file) => {
      const p = zugResolve(zugSame(String(file || "")), "")
      return /\/skills\/[^/]+\//i.test(p) && konfProtected(p, places)
    },
  }
}
