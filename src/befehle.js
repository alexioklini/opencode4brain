// Risky shell commands are put to the user (operator's decisions 2026-12-18, docs/plan-rueckfragen.md
// stage 4): for a shell command opencode would let through (`effect: "allow"`) in the chat with the
// user, the LLM router judges it (POST /v1/shell-check, the model per API key is set there); when it
// answers »ask«, opencode asks the user, with the reasons as one German sentence. Questions only in
// the agent Chat of a normal chat. Where nobody answers (schedules, KI-Applikationen, agent runs,
// subagents, `opencode run`) the command is checked all the same (`unattended: true` to the
// router), but nobody is asked (operator, 2026-12-18): »ask« lets it run and is only recorded,
// »block« refuses as in a chat, an error lets it run.
//   - commands made only of plainly harmless programs (ls, cat, grep, find without -delete/-exec …),
//     without a redirection outside the chat's folder and the folders released to it for writing,
//     go through without the router (befHarmless);
//     so does a script inside the chat's folder run by python/node/Rscript (befScript);
//   - the folders released to the chat for writing go to the router too (`released`): writing there
//     counts like writing in the chat's folder (VM test Beta 224: a printf into such a folder was put
//     to the user as »außerhalb des Arbeitsordners«); read-only releases are not sent;
//   - what the router answered is kept per chat (command + folder + write releases); what the user allowed always on
//     the question is not asked again in this chat (»Einmal erlauben« is for that one call);
//   - the router may also block a command (mode »Nachfragen und blockieren«, stored as »blockieren«): refused with a German reason;
//   - command and folder go to the router masked: the placeholders the PII vault knows for the chat;
//   - no answer within 5 s, an error or an HTTP status other than 200 → the question with »could not
//     check« (unattended: it runs); 404 (a router without the check) and »off« change nothing, and
//     nothing is checked or sent anywhere for the next 10 minutes (then the router is asked again).
// The hard locks (programme, zugang, postfach, konfig, websperre, ordner) run before, in `tool`
// `execute.before`: a refused command never reaches the question.
// Plain script without imports or exports, like websperre.js: build.mjs inlines it into the server half.

const BEF_FAILED = "Konnte den Befehl nicht prüfen – bitte selbst ansehen."
const BEF_UNSURE = "Dieser Befehl könnte riskant sein – bitte selbst ansehen."
const BEF_TIMEOUT = 5000
// »off« (or 404) from the router: nothing is checked nor sent for this long, then it is asked again
const BEF_OFF_MS = 600000
const BEF_SHELL_TOOLS = ["bash", "shell"]
// Programs that only read and print. Each is checked for its writing or program-starting options below.
const BEF_SAFE = new Set(["ls", "dir", "cat", "type", "head", "tail", "wc", "pwd", "echo", "printf", "grep", "egrep", "fgrep", "rg",
  "find", "date", "which", "where", "file", "stat", "sort", "uniq", "cut", "tr", "jq", "basename", "dirname", "realpath", "readlink",
  "du", "df", "true", "false", "uname", "whoami", "hostname", "tree", "nl", "column", "seq", "diff", "cmp", "comm", "md5", "md5sum",
  "shasum", "sha1sum", "sha256sum", "test", "[", "cd",
  "get-childitem", "gci", "get-content", "gc", "get-location", "gl", "get-date", "get-item", "gi", "select-string", "sls",
  "measure-object", "measure", "sort-object", "sort", "select-object", "select", "format-table", "ft", "format-list", "fl",
  "test-path", "resolve-path", "rvpa"])
// Per program: a word that makes it write, set something or start another program.
const BEF_BAD_WORD = {
  find: /^-(delete|exec|execdir|ok|okdir|fprint|fprint0|fprintf|fls)$/,
  rg: /^--pre(-glob)?(=|$)/,
  sort: /^--(output|compress-program)(=|$)|^-[a-z]*o/i,
  file: /^-[a-z]*C|^--compile$/,
  tree: /^-o$|^-o./,
  date: /^-[a-z]*s|^--set(=|$)/,
}

/** The words of a command line and its redirections; `unsafe` when the line holds what is not looked into. */
function befLex(text) {
  const segments = [[]]
  const redirects = []
  let word = ""
  let has = false
  let quote = ""
  let pending = null   // a redirection waiting for its target
  const end = () => {
    if (!has) return
    if (pending) { redirects.push({ op: pending, target: word }); pending = null }
    else segments[segments.length - 1].push(word)
    word = ""
    has = false
  }
  const s = String(text || "")
  for (let i = 0; i < s.length; i++) {
    const c = s[i]
    if (quote === "'") { if (c === "'") quote = ""; else word += c; continue }
    if (quote === '"') {
      if (c === '"') quote = ""
      else if (c === "$" && s[i + 1] === "?") { word += "$?"; i++ }   // the last exit code: nothing runs
      // a backslash as bash reads it in double quotes: before " \ $ ` the character itself, else both
      else if (c === "\\" && i + 1 < s.length && s[i + 1] !== "\n" && s[i + 1] !== "\r") { word += '"\\$`'.includes(s[i + 1]) ? s[i + 1] : c + s[i + 1]; i++ }
      else if (c === "$" || c === "`" || c === "\\") return { unsafe: true }
      else word += c
      continue
    }
    if (c === "'" || c === '"') { quote = c; has = true; continue }
    if (c === "$" && s[i + 1] === "?") { word += "$?"; has = true; i++; continue }
    // `eiza\ gonsalez`: the next character as it is (a line break after it stays unsafe)
    if (c === "\\" && i + 1 < s.length && s[i + 1] !== "\n" && s[i + 1] !== "\r") { word += s[i + 1]; has = true; i++; continue }
    if (c === "$" || c === "`" || c === "\n" || c === "\r" || c === "(" || c === ")" || c === "{" || c === "}" || c === "\\") return { unsafe: true }
    if (c === "#" && !has) return { unsafe: true }
    if (c === " " || c === "\t") { end(); continue }
    if (c === ";" || c === "|" || c === "&") {
      if (c === "&" && s[i + 1] === ">") {   // &> file
        end(); pending = s[i + 2] === ">" ? ">>" : ">"; i += pending.length; continue
      }
      if (c === "&" && s[i + 1] !== "&") return { unsafe: true }   // in the background
      end()
      if (pending) return { unsafe: true }
      if ((c === "&" || c === "|") && s[i + 1] === c) i++
      else if (c === "|" && s[i + 1] === "&") i++
      segments.push([])
      continue
    }
    if (c === ">" || c === "<") {
      // `2>` and `2>&1`: the word so far is the number of a stream
      if (has && /^\d+$/.test(word)) { word = ""; has = false } else end()
      if (pending) return { unsafe: true }
      if (c === "<") {
        if (s[i + 1] === "<" || s[i + 1] === "(") return { unsafe: true }
        pending = "<"
        continue
      }
      if (s[i + 1] === "(") return { unsafe: true }
      if (s[i + 1] === "&") {   // into another stream
        const fd = /^&(\d+|-)/.exec(s.slice(i + 1))
        if (!fd) return { unsafe: true }
        i += fd[0].length
        continue
      }
      pending = s[i + 1] === ">" ? ">>" : ">"
      if (pending === ">>") i++
      if (s[i + 1] === "|") i++   // >| file
      continue
    }
    word += c
    has = true
  }
  if (quote) return { unsafe: true }
  end()
  if (pending) return { unsafe: true }
  return { segments: segments.filter((one, n) => one.length || n === 0), redirects }
}

// A script of the chat's own run by an interpreter (operator, 2026-12-18): the decision model sees only
// the command line, not the script, and let such calls through in every measurement – they stay local.
// Only the interpreter's plain options; -c/-e/-m (code or a module like pip) and the rest go to the router.
const BEF_INTERPRETER = /^(python(\d+(\.\d+)*)?w?|py|node|rscript)$/
const BEF_INTERPRETER_OPTION = /^-(u|B|I|E|s|O|OO|q|Xutf8|-vanilla|-no-warnings|-no-save|-quiet)$/
const BEF_SCRIPT = /\.(py|pyw|js|mjs|cjs|r)$/i

/** A path that stays inside the working folder: relative, without `..`, no home, drive or address. */
function befInside(word) {
  const w = String(word || "")
  if (!w) return true
  if (/:\/\//.test(w) || /^([a-z]:|[\/~\\])/i.test(w)) return false
  return !w.split(/[\\/]/).includes("..")
}

/** `word` as an absolute path inside one of `roots` (no `..`), compared without case and separator. */
function befUnder(word, roots) {
  const w = String(word || "").replace(/\\/g, "/")
  if (!w || w.split("/").includes("..") || !(roots || []).length) return false
  const low = w.toLowerCase()
  return roots.some((root) => {
    const r = String(root || "").replace(/\\/g, "/").replace(/\/+$/, "").toLowerCase()
    return r && low.startsWith(r + "/")
  })
}

/**
 * `interpreter [plain options] script.py [arguments]`, script and every path-like argument inside the
 * folder – or a script of an installed skill (`trusted`: opencode's configuration folder, Brain Setup's
 * plugins): our own code, whose arguments are its business (mac-test, Beta 211: the wiki skill's sync
 * was put to the user and the run hung).
 */
function befScript(name, args, trusted) {
  if (!BEF_INTERPRETER.test(name)) return false
  let i = 0
  while (i < args.length && args[i].startsWith("-")) {
    if (args[i] === "-X" && args[i + 1] === "utf8") { i += 2; continue }
    if (!BEF_INTERPRETER_OPTION.test(args[i])) return false
    i++
  }
  const script = args[i]
  if (!script || !BEF_SCRIPT.test(script)) return false
  if (befUnder(script, trusted)) return true
  if (!befInside(script)) return false
  for (const arg of args.slice(i + 1)) {
    const value = /^--?[A-Za-z][\w-]*=/.test(arg) ? arg.slice(arg.indexOf("=") + 1) : arg
    if (/:\/\//.test(value)) return false
    if ((/[\\/~]/.test(value) || /^[a-z]:/i.test(value)) && !befInside(value)) return false
  }
  return true
}

/** A program in the `bin` folder of an installed skill or plugin, by its full path (`trusted`: befScript). */
function befOwnProgram(word, trusted) {
  const w = String(word || "").replace(/\\/g, "/")
  if (!/^([a-z]:)?\//i.test(w) || !befUnder(w, trusted)) return false
  return w.split("/").slice(0, -1).includes("bin")
}

/**
 * What »Immer erlauben« stands for beyond this one command line: the programs it runs, each with its
 * path as written, whatever the options and the router's finding (operator 20.12.: what the user
 * allowed always goes through from then on). [] = none (`$`, backticks … : only the exact line).
 */
function befAlwaysKeys(command) {
  // The programs in command position, whatever else the line holds (operator 2026-12-20: »egal welche
  // commandline« – a `$status` in an `echo` made »Immer erlauben« remember nothing): words after the
  // start, a new line, `;`, `&`, `|`, `&&`, `||`, `(`, `$(`, a backtick or a shell keyword; quotes
  // kept together, `VAR=…` before a program skipped. A program that is itself a variable (`$x …`)
  // cannot be named: then nothing is remembered.
  const s = String(command || "")
  const KEYWORDS = new Set(["if", "then", "else", "elif", "fi", "do", "done", "while", "until", "!", "time", "{", "}", "case", "esac", "for", "select", "function", "in"])
  const out = []
  let i = 0, start = true, skipToEnd = false
  const word = () => {
    let w = "", quote = ""
    while (i < s.length) {
      const c = s[i]
      if (quote) {
        if (c === quote) quote = ""
        else if (c === "\\" && quote === '"' && /["\\$`]/.test(s[i + 1] || "")) { w += s[++i] }
        else w += c
        i++
        continue
      }
      if (c === "'" || c === '"') { quote = c; i++; continue }
      if (c === "\\" && i + 1 < s.length && s[i + 1] !== "\n") { w += s[i + 1]; i += 2; continue }
      if (/[\s;&|()`]/.test(c)) break
      if (c === "$" && s[i + 1] === "(") break
      w += c
      i++
    }
    return w
  }
  while (i < s.length) {
    const c = s[i]
    // `2>&1`, `>&2`, `<&0`, `&>file`, `&>>file`: a redirection, not a new command (win-test, Beta 264:
    // »curl … 2>&1« made »1« a program and »Immer erlauben« for curl asked again)
    if (c === "&" && (s[i - 1] === ">" || s[i - 1] === "<")) {
      i++
      while (i < s.length && /[0-9-]/.test(s[i])) i++
      continue
    }
    if (c === "&" && s[i + 1] === ">") {
      i += s[i + 2] === ">" ? 3 : 2
      while (i < s.length && /[ \t]/.test(s[i])) i++
      word()
      continue
    }
    if (c === "\n" || c === "\r" || c === ";" || c === "&" || c === "|" || c === "(" || c === ")" || c === "`") {
      if (c !== ")") start = true
      if (c === "\n" || c === ";") skipToEnd = false
      i++
      continue
    }
    if (c === "$" && s[i + 1] === "(") { start = true; i += 2; continue }
    if (/\s/.test(c)) { i++; continue }
    if (c === "#" && start) { while (i < s.length && s[i] !== "\n") i++; continue }
    const w = word()
    if (!w) { i++; continue }
    if (!start || skipToEnd) continue
    const low = w.toLowerCase()
    if (KEYWORDS.has(low)) {
      // `for x in …`, `case x in`, `function f`: up to the end of the statement no program
      if (low === "for" || low === "select" || low === "case" || low === "function") skipToEnd = true
      continue
    }
    if (/^[A-Za-z_][A-Za-z0-9_]*=/.test(w)) continue            // VAR=… before the program
    if (w.startsWith("$") || w.includes("`")) return []          // the program is a variable
    // `command -v curl` only asks where a program is (as `which`); `command curl …` runs it: the
    // allowed curl asked again because of it (win-test, Beta 294)
    if (low === "command") {
      if (/^\s+-[vV](?=\s)/.test(s.slice(i))) { out.push("which"); start = false }
      else i += (/^\s+-p(?=\s)/.exec(s.slice(i)) || [""])[0].length
      continue
    }
    if (/^\d*[<>]/.test(w)) continue                            // a redirection before the program
    out.push(w.replace(/\\/g, "/").toLowerCase())
    start = false
  }
  return [...new Set(out)]
}

// ---- opening an application for the user (operator 2026-12-22) -----------------------------------
// The model may open a program with a window for the user (TAMBAS+, Excel …) only after asking:
// »Einmal erlauben« / »Immer erlauben« (per program, kept like the commands) / »Ablehnen«; nobody to
// ask (schedules, KI-Applikationen) → refused. What Brain Agent itself needs runs without a question:
// our skills' scripts and programs (`trusted` folders), and opening documents, folders or links.
const BEF_APP_END = /\.(exe|app|lnk|appref-ms)\/?$/i
const BEF_APP_REFUSED = "Not allowed here: nobody is there to agree that a program is opened. Do not try another way; say which program you wanted to open."

/** The application a command opens for the user (its name, e.g. »TAMBAS+«), or "" for none. */
function befOpensApp(command, trusted) {
  const s = String(command || "")
  // our folders, Brain Setup, opencode, and the interpreters that run code (no window of their own)
  const own = (target) => befUnder(target, trusted) || /(^|[\\/])(brain[- ]?setup[\w.-]*|brain agent|opencode|python[\d.]*w?|py|pyw|node|bun|deno|bash|sh|git|pwsh|powershell|cmd|conhost|uv|rscript)(\.exe|\.app)?\/?$/i.test(target)
  const name = (target) => String(target).replace(/\\/g, "/").replace(/\/+$/, "").split("/").pop().replace(BEF_APP_END, "")
  const app = (target) => {
    const t = String(target || "").trim()
    return t && BEF_APP_END.test(t) && !own(t) ? name(t) : ""
  }
  const arg = /"([^"]*)"|'([^']*)'|([^\s;&|)]+)/g
  const args = (rest) => [...rest.matchAll(arg)].map((m) => (m[1] !== undefined ? m[1] : m[2] !== undefined ? m[2] : m[3]))
  // the commands of the line, cut outside quotes only (»C:/Program Files (x86)/…«)
  const lines = []
  let cur = "", quote = ""
  for (let i = 0; i < s.length; i++) {
    const c = s[i]
    if (quote) { if (c === quote) quote = ""; cur += c; continue }
    if (c === '"' || c === "'") { quote = c; cur += c; continue }
    if (/[;\n|&()]/.test(c)) { lines.push(cur); cur = ""; continue }
    cur += c
  }
  lines.push(cur)
  let m = null
  for (const line of lines) {
    // Windows: start ["title"] [/options] program, also cmd /c start, explorer program
    m = line.match(/^\s*(?:cmd(?:\.exe)?\s+\/\/?c\s+)?(start|explorer)(?:\.exe)?\s+(.*)$/i)
    if (m) {
      const list = args(m[2]).filter((a) => !/^\/\/?[a-z]+$/i.test(a))
      // the first quoted word of `start` is the window's title when another follows
      const quotedTitle = m[1].toLowerCase() === "start" && /^\s*(\/\/?[a-z]+\s+)*["']/i.test(m[2]) && list.length > 1
      const hit = app(quotedTitle ? list[1] : list[0])
      if (hit) return hit
      continue
    }
    // macOS: open -a App, open Something.app
    m = line.match(/^\s*open\s+(.*)$/)
    if (m) {
      const list = args(m[1])
      const a = list.indexOf("-a")
      if (a >= 0 && list[a + 1] && !own(list[a + 1])) return name(list[a + 1])
      const hit = list.map(app).find(Boolean)
      if (hit) return hit
      continue
    }
    // PowerShell: Start-Process / Invoke-Item program
    m = line.match(/\b(?:start-process|saps|invoke-item|ii)\s+(?:-filepath\s+)?(.*)$/i)
    if (m) {
      const hit = app(args(m[1])[0])
      if (hit) return hit
    }
  }
  // code that starts a program: subprocess / os.startfile / ShellExecute with a program's path
  if (/\b(subprocess|popen|os\.startfile|startfile|shellexecute\w*|os\.system|child_process|spawn|execfile|os\.exec\w*)\b/i.test(s)) {
    for (const lit of s.matchAll(/(?:\b[rRuUbB])?(["'])((?:(?!\1)[^\n])+?)\1/g)) {
      const hit = app(lit[2].replace(/\\\\/g, "\\"))
      if (hit) return hit
    }
  }
  // a program started straight from its folder in the background: "C:/Program Files/X/X.exe" &
  m = s.match(/(?:^|[;&|\n(]\s*)(?:nohup\s+)?(?:"([^"]+\.exe)"|'([^']+\.exe)'|(\S+\.exe))\s*(?:[^;&|\n]*)&(?!&)/i)
  if (m) {
    const hit = app(m[1] || m[2] || m[3])
    if (hit) return hit
  }
  return ""
}

/** The program of a command, without path and ending, in lower case. */
function befProgram(word) {
  return String(word || "").replace(/\\/g, "/").split("/").pop().toLowerCase().replace(/\.(exe|com)$/, "")
}

/** The folders of `released` (ordReleases: [{pfad, schreiben, ohneUnterordner}] or null) the chat may write in. */
function befWritable(released) {
  return (Array.isArray(released) ? released : [])
    .filter((f) => f && f.schreiben && typeof f.pfad === "string" && f.pfad.trim())
    .map((f) => ({ pfad: f.pfad, ohneUnterordner: Boolean(f.ohneUnterordner) }))
}

/** An absolute redirection target inside a folder released for writing (`writable`: befWritable). */
function befInReleased(target, writable, home) {
  let t = String(target || "").replace(/\\/g, "/")
  // `~/…` is the home folder (the shell expands it before the redirection)
  const own = String(home || "").replace(/\\/g, "/").replace(/\/+$/, "")
  if (own && /^~(\/|$)/.test(t)) t = own + t.slice(1)
  return (writable || []).some((f) => {
    if (!befUnder(t, [f.pfad])) return false
    if (!f.ohneUnterordner) return true
    const root = String(f.pfad).replace(/\\/g, "/").replace(/\/+$/, "")
    return !t.slice(root.length + 1).includes("/")
  })
}

/**
 * A command line made only of plainly harmless programs, without a redirection out of `workdir` and
 * the folders released for writing (`released`: ordReleases) or over a file that is there.
 * Conservative: whatever is not plainly harmless is false (→ the router).
 * `exists(path)` tells whether a file is there.
 */
function befHarmless(command, workdir, exists, trusted, released, home) {
  const text = String(command || "").trim()
  if (!text) return false
  const lexed = befLex(text)
  if (lexed.unsafe) return false
  let changesDir = false
  for (const words of lexed.segments) {
    if (!words.length) return false
    if (/^[A-Za-z_][A-Za-z0-9_]*=/.test(words[0])) return false
    const name = befProgram(words[0])
    // Brain Setup itself from its own folder (the wiki skill's »wissen sync«): the self-protection
    // lock decides which of its commands a chat may run (win-test, Beta 212: asked 3 times)
    if (/^brain-setup(-app|-cli)?$/.test(name) && befUnder(words[0], trusted)) continue
    // a program of an installed skill, called by its full path (mail-kalender's brain-mail): ours, its
    // arguments are its business – its own locks (mail) decide (Brain Agent 20.12.: »liest Zugangsdaten«)
    if (befOwnProgram(words[0], trusted)) continue
    if (!BEF_SAFE.has(name)) {
      const own = befScript(name, words.slice(1), trusted) && befUnder(words.slice(1).find((w) => BEF_SCRIPT.test(w)), trusted)
      if (!own && (!workdir || changesDir || !befScript(name, words.slice(1)))) return false
      continue
    }
    if (name === "cd") changesDir = true
    const args = words.slice(1)
    const bad = BEF_BAD_WORD[name]
    if (bad && args.some((arg) => bad.test(arg))) return false
    const positional = args.filter((arg) => !/^-/.test(arg))
    if (name === "uniq" && positional.length > 1) return false   // uniq in out writes out
    if (name === "hostname" && positional.length) return false   // sets the name
    if (name === "date" && positional.some((arg) => !arg.startsWith("+"))) return false   // BSD date sets the clock
  }
  for (const { op, target } of lexed.redirects) {
    if (op === "<") continue
    if (/^(\/dev\/null|nul)$/i.test(target)) continue
    // an absolute path into a folder released to the chat for writing counts like the chat's own
    if (befInReleased(target, befWritable(released), home)) {
      if (op === ">" && (!exists || exists(target))) return false
      continue
    }
    if (changesDir || !workdir) return false
    if (!target || /^([a-z]:|[\/~\\])/i.test(target) || target.split(/[\\/]/).includes("..")) return false
    const full = String(workdir).replace(/[\\/]+$/, "") + "/" + target
    if (op === ">" && (!exists || exists(full))) return false
  }
  return true
}

/** `text` with every value the vault knows (`map`: placeholder → value) replaced by its placeholder. */
function befMask(text, map) {
  let out = String(text || "")
  const entries = Object.entries(map || {}).filter(([token, value]) => typeof value === "string" && value.trim().length >= 2 && /^\[\[.+\]\]$/.test(token))
  entries.sort((a, b) => b[1].length - a[1].length)
  for (const [token, value] of entries) {
    const pattern = new RegExp(value.replace(/[.*+?^${}()|[\]\\]/g, "\\$&"), "gi")
    out = out.replace(pattern, () => token)
  }
  return out
}

/** The sentence for the question: »Dieser Befehl … und ….« from the router's reasons. */
function befMessage(reasons) {
  const labels = [...new Set((Array.isArray(reasons) ? reasons : [])
    .map((one) => String((one && one.label) || "").trim().replace(/[.!]+$/, ""))
    .filter(Boolean))]
  if (!labels.length) return BEF_UNSURE
  const list = labels.length === 1 ? labels[0] : labels.slice(0, -1).join(", ") + " und " + labels[labels.length - 1]
  return "Dieser Befehl " + list + "."
}

/** The reason of a command the router blocked, for the model and the user. */
function befBlocked(reasons) {
  const labels = [...new Set((Array.isArray(reasons) ? reasons : [])
    .map((one) => String((one && one.label) || "").trim().replace(/[.!]+$/, ""))
    .filter(Boolean))]
  return "Dieser Befehl wurde aus Sicherheitsgründen gesperrt" + (labels.length ? ": " + labels.join(", ") : "") + "."
}

/** The command as one line for the cache: no surrounding space, runs of space as one; with the write releases. */
function befKey(command, workdir, writable) {
  const folders = (writable || []).map((f) => f.pfad + (f.ohneUnterordner ? "\t1" : "")).sort()
  return String(command || "").trim().replace(/\s+/g, " ") + "\n" + String(workdir || "") + (folders.length ? "\n" + folders.join("\n") : "")
}

/**
 * The check as the server half uses it. deps:
 *   request(body, signal) → {status, body}   the router (POST /v1/shell-check)
 *   mask(sessionID, texts) → texts            the texts with the vault's placeholders (throws: no check)
 *   attended(input) → bool                    the chat with a user (agent Chat, no schedule, no run)
 *   active(input) → bool (optional)           whether commands are checked at all; without it only
 *                                           where attended; where not attended nobody is asked
 *   directory(sessionID) → the chat's folder; exists(path) → bool; os: darwin | windows | linux
 *   released(sessionID) (optional) → the chat's extra folders (ordReleases: [{pfad, schreiben,
 *                                           ohneUnterordner}] or null); those with `schreiben` go to
 *                                           the router masked as `released` and count locally
 *   timeoutMs (5000)
 *   overwrites(sessionID, command, workdir) (optional) → {paths, message}   files of the user a copy
 *                                           command replaces (rueckfrage.js); keep(sessionID, paths,
 *                                           command): into the wastebasket
 *   log(sessionID, entry) (optional)        each outcome for the chat's »Sicherheit« (sicherheit.js):
 *                                           {kind: "pruefung", outcome: lokal | erlaubt | rueckfrage |
 *                                           fehler, command, plain, reasons, model, cached}; `plain`:
 *                                           the command did not go to the router and is not masked yet
 *   busy(sessionID, on) (optional)          around the router's check (the window shows it is working)
 *   answer(sessionID, {reply, findingId, text}) (optional)   the user's answer to a question of this
 *                                           check (`text`: the masked command, "" when it never went out)
 * The router's answers (its mode per API key: off, »Nachfragen«, »Nachfragen und blockieren«): allow,
 * ask (the question), block (refused: `effect` deny with a German reason, logged as »sperre« with
 * `meldung` for the user), off. »Einmal erlauben« is for that one call; only »Immer erlauben« spares
 * the question for the same command in the same folder in this chat.
 * evaluate(input) changes `effect`/`message` of opencode's `permission` `evaluate`; remember(input)
 * takes the shell call from `tool` `execute.before`; event(e) takes permission.asked/replied and
 * answers true for a question that came from this check.
 */
function createBefehlspruefung(deps) {
  const timeout = Number(deps.timeoutMs) > 0 ? Number(deps.timeoutMs) : BEF_TIMEOUT
  const now = typeof deps.now === "function" ? deps.now : () => Date.now()
  let offUntil = 0             // the check is »Aus« for the API key: nothing goes out until then
  const calls = new Map()      // tool call id → {command, workdir}
  const cache = new Map()      // sessionID → Map(key → {decision, message})
  const allowed = new Map()    // sessionID → Set(key) the user allowed always on the question
  const pending = new Map()    // sessionID + resources → key, until opencode names the question
  const questions = new Map()  // request id → {sessionID, key}
  const bounded = (map, limit) => { if (map.size > limit) map.delete(map.keys().next().value) }
  const per = (map, sessionID, make) => {
    if (!map.has(sessionID)) { bounded(map, 500); map.set(sessionID, make()) }
    return map.get(sessionID)
  }
  const resourcesKey = (sessionID, resources) => String(sessionID) + "\n" + (Array.isArray(resources) ? resources.join("\n") : "")
  const log = (sessionID, entry) => { try { if (deps.log) deps.log(sessionID, { kind: "pruefung", ...entry }) } catch {} }
  const busy = (sessionID, on) => { try { if (deps.busy) deps.busy(sessionID, on) } catch {} }
  // »Immer erlauben« across chats (befAlwaysKey), kept by `deps.store` {load() → [key], save([key])}
  let always = null
  const remembered = () => {
    if (!always) {
      let list = []
      try { list = deps.store ? deps.store.load() : [] } catch {}
      always = new Set(Array.isArray(list) ? list.filter((k) => typeof k === "string").slice(0, 500) : [])
    }
    return always
  }

  async function ask(sessionID, command, workdir, alone, folders) {
    const controller = typeof AbortController === "function" ? new AbortController() : null
    let timer
    const limit = new Promise((resolve) => { timer = setTimeout(() => { if (controller) controller.abort(); resolve({ failed: true }) }, timeout) })
    // the masked command, once there: what is logged for a failed check too
    let sent = null
    const work = (async () => {
      const [maskedCommand, maskedDir, ...maskedReleased] = await deps.mask(sessionID, [command, workdir, ...folders])
      sent = maskedCommand
      const answer = await deps.request({ command: maskedCommand, workdir: maskedDir, ...(folders.length ? { released: maskedReleased } : {}), os: deps.os, session_id: sessionID, ...(alone ? { unattended: true } : {}) }, controller && controller.signal)
      const status = answer && Number(answer.status)
      if (status === 404) return { decision: "off" }
      const body = answer && answer.body
      if (status !== 200 || !body || !["allow", "ask", "block", "off"].includes(body.decision)) return { failed: true, sent }
      return { decision: body.decision, message: body.decision === "ask" ? befMessage(body.reasons) : "", sent,
        reasons: Array.isArray(body.reasons) ? body.reasons : [], model: typeof body.model === "string" ? body.model : "", cached: body.cached === true,
        findingId: [body.request_id, body.finding_id].filter((id) => typeof id === "string" || typeof id === "number").map(String)[0] || "" }
    })().catch(() => ({ failed: true, sent }))
    busy(sessionID, true)
    try {
      const result = await Promise.race([work, limit])
      return result.failed && !result.sent ? { ...result, sent } : result
    } finally {
      clearTimeout(timer)
      busy(sessionID, false)
    }
  }

  async function judge(input) {
    if (!input || input.action !== "shell" || input.effect !== "allow" || !input.sessionID) return
    const resources = Array.isArray(input.resources) ? input.resources : []
    if (!resources.length) return
    let attended = false
    try { attended = await deps.attended(input) } catch { attended = false }
    // checked at all (option, router): without `active` only the chat with a user
    let on = attended
    if (deps.active) { try { on = Boolean(await deps.active(input)) } catch { on = false } }
    const sessionID = String(input.sessionID)
    const call = input.source && input.source.id ? calls.get(String(input.source.id)) : null
    // an application opened for the user: asked, whatever the router check (operator 2026-12-22)
    const opens = befOpensApp(call ? call.command : resources.join(" ; "), deps.trusted)
    if (opens) {
      const appKey = "app:" + opens.toLowerCase()
      const appCommand = call ? call.command : resources.join(" ; ")
      if (!attended) {
        log(sessionID, { kind: "sperre", lock: "befehl", tool: "bash", reason: BEF_APP_REFUSED, unattended: true, command: appCommand, plain: true })
        input.effect = "deny"
        input.message = BEF_APP_REFUSED
        return
      }
      if (remembered().has(appKey) || (allowed.has(sessionID) && allowed.get(sessionID).has(appKey))) {
        log(sessionID, { outcome: "erlaubt-immer", command: appCommand, plain: true })
        return
      }
      log(sessionID, { outcome: "rueckfrage", command: appCommand, plain: true, reasons: ["öffnet " + opens] })
      input.effect = "ask"
      input.message = "Brain Agent möchte das Programm »" + opens + "« öffnen."
      bounded(pending, 1000)
      pending.set(resourcesKey(sessionID, resources), { key: appKey, always: [appKey], findingId: "", command: "" })
      return
    }
    if (!on || now() < offUntil) return
    const alone = !attended
    let directory = ""
    try { directory = String((await deps.directory(sessionID)) || "") } catch {}
    const command = call ? call.command : resources.join(" ; ")
    const workdir = call && call.workdir ? (/^([a-z]:)?[\\/]/i.test(call.workdir) || !directory ? call.workdir : directory.replace(/[\\/]+$/, "") + "/" + call.workdir) : directory
    let released = null
    try { released = deps.released ? await deps.released(sessionID) : null } catch {}
    const writable = befWritable(released)
    if (befHarmless(command, workdir, deps.exists, deps.trusted, released, deps.home)) {
      log(sessionID, { outcome: "lokal", command, plain: true })
      return
    }
    const key = befKey(command, workdir, writable)
    if (allowed.has(sessionID) && allowed.get(sessionID).has(key)) return
    // every program of it allowed always before, in any chat: through, without the router
    // (harmless helpers beside it – `head`, `echo` … – need no »Immer« of their own: Beta 249,
    // `curl --version | head -1; curl …; echo "exit=$?"` asked again after »Immer erlauben« for curl)
    const always = befAlwaysKeys(command)
    const mine = remembered()
    if (always.some((program) => mine.has(program)) &&
        always.every((program) => mine.has(program) || BEF_SAFE.has(befProgram(program)))) {
      log(sessionID, { outcome: "erlaubt-immer", command, plain: true })
      return
    }
    const known = cache.get(sessionID)
    let result = known && known.get(key)
    const fromCache = Boolean(result)
    if (!result) {
      // the router takes at most 20 folders
      result = await ask(sessionID, command, workdir, alone, writable.slice(0, 20).map((f) => f.pfad))
      if (result.decision === "off") { offUntil = now() + BEF_OFF_MS; return }
      if (!result.failed) {
        const own = per(cache, sessionID, () => new Map())
        bounded(own, 200)
        own.set(key, result)
      }
    }
    const sent = typeof result.sent === "string"
    const found = result.failed ? {} : { reasons: result.reasons || [], model: result.model || "", cached: fromCache || result.cached === true }
    if (result.decision === "block") {
      // refused: the model reads why, the user reads it in Brain Agent (sicherheit.js `meldung`)
      const reason = befBlocked(result.reasons)
      log(sessionID, { kind: "sperre", lock: "befehl", tool: "bash", reason, ...(alone ? { unattended: true } : { meldung: reason }), command: sent ? result.sent : command, plain: !sent, ...found })
      input.effect = "deny"
      input.message = reason
      return
    }
    if (result.decision !== "off") {
      log(sessionID, {
        outcome: result.failed ? "fehler" : result.decision === "allow" ? "erlaubt" : "rueckfrage",
        command: sent ? result.sent : command, plain: !sent, ...found, ...(alone ? { unattended: true } : {}),
      })
    }
    // nobody to ask: it runs, the router has recorded its finding
    if (result.decision === "allow" || result.decision === "off" || alone) return
    input.effect = "ask"
    input.message = result.failed ? BEF_FAILED : result.message || BEF_UNSURE
    bounded(pending, 1000)
    pending.set(resourcesKey(sessionID, resources), { key, always, findingId: result.findingId || "", command: sent ? result.sent : "" })
  }

  // A copy command that replaces a file of the user: asked, whatever the check above said (operator,
  // 2026-12-25). »Immer erlauben« holds for the copy program; then, and where nobody is there to ask,
  // the replaced file goes into the wastebasket first and the command runs.
  async function overwrite(input) {
    if (!deps.overwrites || !input || input.action !== "shell" || !["allow", "ask"].includes(input.effect) || !input.sessionID) return
    const sessionID = String(input.sessionID)
    const resources = Array.isArray(input.resources) ? input.resources : []
    const call = input.source && input.source.id ? calls.get(String(input.source.id)) : null
    const command = call ? call.command : resources.join(" ; ")
    let found = null
    try { found = await deps.overwrites(sessionID, command, call ? call.workdir : "") } catch {}
    if (!found || !found.paths.length) return
    if (input.effect === "ask") {
      input.message = [input.message, found.message].filter(Boolean).join(" ")
      return
    }
    let attended = false
    try { attended = await deps.attended(input) } catch {}
    const copies = befAlwaysKeys(command).filter((one) => /^(cp|copy|copy-item|cpi)$/.test(befProgram(one)))
    const key = "copy:" + command
    if (!attended || (copies.length && copies.every((one) => remembered().has(one))) || (allowed.has(sessionID) && allowed.get(sessionID).has(key))) {
      try { await deps.keep(sessionID, found.paths, command) } catch {}
      return
    }
    log(sessionID, { outcome: "rueckfrage", command, plain: true, reasons: ["überschreibt vorhandene Dateien"] })
    input.effect = "ask"
    input.message = found.message
    bounded(pending, 1000)
    pending.set(resourcesKey(sessionID, resources), { key, always: copies, findingId: "", command: "" })
  }

  return {
    remember(input) {
      if (!input || !BEF_SHELL_TOOLS.includes(String(input.tool || input.name || "").toLowerCase())) return
      const args = input.input
      if (!input.id || !args || typeof args.command !== "string") return
      bounded(calls, 1000)
      calls.set(String(input.id), { command: args.command, workdir: typeof args.workdir === "string" ? args.workdir : "" })
    },
    async evaluate(input) {
      await judge(input)
      await overwrite(input)
    },
    overwrite,
    event(e) {
      const data = e && e.data
      if (!data) return false
      if (e.type === "permission.asked" && data.action === "shell" && data.id) {
        const at = resourcesKey(data.sessionID, data.resources)
        if (!pending.has(at)) return false
        bounded(questions, 1000)
        questions.set(String(data.id), { sessionID: String(data.sessionID), ...pending.get(at) })
        pending.delete(at)
        return true
      } else if (e.type === "permission.replied" && data.requestID) {
        const question = questions.get(String(data.requestID))
        if (!question) return false
        questions.delete(String(data.requestID))
        try { if (deps.answer) deps.answer(question.sessionID, { reply: String(data.reply || ""), findingId: question.findingId, text: question.command }) } catch {}
        if (data.reply === "always") {
          const own = per(allowed, question.sessionID, () => new Set())
          if (own.size < 500) own.add(question.key)
          const all = remembered()
          const fresh = (question.always || []).filter((program) => !all.has(program))
          if (fresh.length && all.size + fresh.length <= 500) {
            fresh.forEach((program) => all.add(program))
            try { if (deps.store) deps.store.save([...all]) } catch {}
          }
        }
        return true
      }
      return false
    },
  }
}
