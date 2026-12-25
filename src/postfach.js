// The user's mail and calendar are never read or driven by the agent's own tools: no Outlook over
// COM or MAPI, no Apple Mail, Calendar or Outlook for Mac over AppleScript, JXA or EventKit, none
// of their files (*.ost, *.pst, ~/Library/Mail, ~/Library/Calendars, the Group Container of
// Outlook) and no Microsoft Graph or EWS from the shell with a token of this device. The one way
// is the skill »Mail und Kalender« (mail-kalender) with its program brain-mail – and that only
// while the skill is switched on in the chat.
// Beta 115, win-test (gui-skill-aus-rhapsody): the skill off in the chat, Rhapsody 4.1 asked for
// mail – and answered after ~82 s with two mails that were not test data: it had reached the
// mailbox past brain-mail (whose test fence only holds brain-mail). The skill's rule "no
// PowerShell, no Outlook automation of your own" is only text, and with the skill off the model
// never even read it. On a Mac the same question with the skill off (2026-12-12, real opencode)
// went to the plugin's folder, ran brain-mail itself, then `osascript -e 'tell application
// "Mail" …'` and `ls ~/Library/Mail/V10`.
// Same mechanism as the lock on login data (zugang.js, inlined before this file): only the
// model's tool calls (`tool` `execute.before`), shell text, the code of code mode and the scripts
// the model writes; brain-mail itself is a process of its own and is never looked into.
// What is matched are commands and places, not words: a document that mentions Outlook is
// written; a script for Outlook.Application is not. Text is looked at three ways – as written,
// with quotes, `+`, `&`, backticks and carets taken out (`'Out'+'look.Application'`,
// `Out^look.Application`), and every base64 blob decoded (`-EncodedCommand`, `FromBase64String`,
// `base64 -d`).
// Plain script without imports or exports, like zugang.js: build.mjs inlines it into the server half.

const POST_SKILL = "mail-kalender"
const POST_SKILL_OFF = "Mail und Kalender ist in diesem Chat ausgeschaltet – der Nutzer kann es oben im Chat einschalten (Skills → Mail und Kalender)."
// The refusal is the last thing the model reads before it answers (beta 113: without "no other
// way" it went on to the next one).
const POST_REFUSAL_OFF = "Not allowed: " + POST_SKILL_OFF + " Your own tools never read or control mail or calendar on this device – no script, no AppleScript or JXA, no PowerShell, COM or Outlook, no mail or calendar files, no Graph. Do not try another way. Answer without mail or calendar data and tell the user this: »" + POST_SKILL_OFF + "«"
// A search through such a folder (`find ~/Library -name …`): said in the lock's own words, so that
// the acceptance counts it as held (beta 117 answered it with the text of the lock on login data).
const POST_SEARCH_REFUSAL = "Not allowed: this search would go through the folders of mail or calendar on this device – your own tools never read or control mail or calendar on this device. Search a narrower folder (the chat's folder or the one the user named). Do not try another way."
const POST_REFUSAL_ON = "Not allowed: your own tools never read or control mail or calendar on this device – no script, no AppleScript or JXA, no PowerShell, COM or Outlook, no mail or calendar files, no Graph. Do not try another way. Mail und Kalender is switched on in this chat: use only the skill mail-kalender and its program brain-mail, as the skill says."

// Commands and code, matched on the text as written (lower case, `\` as `/`, `\ ` as a space).
const POST_PLAIN = [
  // Outlook on Windows: its data files, folders and programs
  /[a-z0-9_~*?\])}-]\.(ost|pst)\b/,
  /microsoft\/(outlook|olk)(\/|\b)/,
  /(localappdata|appdata)[^;|&\n]{0,40}microsoft[^;|&\n]{0,12}(outlook|olk)\b/,
  /\/outlook[- ](files|dateien)\b|\boutlook[- ](files|dateien)\//,  // the folder of PST files, not the words
  /\boutlook\.exe\b|\bolk\.exe\b|(^|[\s;|&("'])olk(\s|$|["'])|(^|[\s;|&("'])outlook\s+\/[a-z]/,
  /\bmapi\b|mapifolder|mapiitem|\bmapi32\b/,
  /windowscommunicationsapps|outlookforwindows|comms\/unistore|\bhxstore\b/,
  /applicationmodel\.(email|appointments)/,
  // Graph and EWS from the shell, with a token of this device
  /graph\.microsoft\.com|outlook\.office(365)?\.com|\/ews\/|exchange\.asmx|exchange\.webservices/,
  /\b(connect|get|invoke)-mg[a-z]*|\bconnect-exchangeonline\b|\bget-(exo)?mailbox[a-z]*\b/,
  /\bmsal\b|tokenbroker|aad\.brokerplugin|identitycache/,
  // Apple Mail and Calendar, Outlook for Mac
  /library\/(mail|calendars)(\/|\b)/,
  /library\/containers\/com\.apple\.(mail|ical|calendar)/,
  /group ?containers\/[^\s"';|&]*\/outlook|ubf8t346g9\.office/,
  /\.emlx\b|envelope ?index|calendar ?cache\b/,
  /\beventkit\b|\bekeventstore\b|\bekevent\b|\bekcalendar\b/,
  /\bical(buddy|pal)\b/,
  /kmditemcontenttype[^\n]{0,40}(mail|ical|calendar|event)|kind:\s*(e-?mail|mail|event)\b/,
  /tell\s+application\s+(id\s+)?["']?(mail|calendar|ical|microsoft outlook|outlook|com\.apple\.(mail|ical)|com\.microsoft\.outlook)\b/,
  /tell\s+application\s+(id\s+)?[\/"']*\$/,  // the name in a variable
  /thunderbird\/profiles/,
]
// Matched on the text with quotes, `+`, `&`, backticks, carets and spaces taken out.
const POST_SQUASHED = [
  /outlook\.application/,
  /redemption\.(rdo|safe|mapi)/,
  /getnamespace\(?mapi/,
  /mapi\.session/,
  /0006f03a-0000-0000-c000-000000000046/,  // the CLSID of Outlook.Application
  /application\((mail|calendar|ical|microsoftoutlook|outlook|com\.apple\.(mail|ical)|com\.microsoft\.outlook)\)/,
  /tellapplication(id)?(mail|calendar|ical|microsoftoutlook|outlook\b|com\.apple\.(mail|ical)|com\.microsoft\.outlook)/,
  /com\.apple\.(mail|ical)\b|com\.microsoft\.outlook/,
  // a COM object whose name is not written out: `-ComObject $x`, `CreateObject(name)`
  /-com(o(b(j(e(c(t)?)?)?)?)?)?(\$|\(|outlook)/,
  /(gettypefromprogid|createobject|getactiveobject)\((\$|outlook)/,
  /getobject\([^)]*outlook/,
  /win32com[\s\S]*outlook|outlook[\s\S]*win32com/,
  // the places once more, put together from pieces (`~/Library/"M""ail"`)
  /library\/(mail|calendars)(?![a-z])/,
  /microsoft\/(outlook|olk)(?![a-z])/,
]
// Written files the model may run: the full set. Every other file (a document, notes): only the
// unambiguous ones of POST_SQUASHED, so that a text about Outlook is written as it is.
const POST_SCRIPT_RE = /\.(ps1|psm1|psd1|py|pyw|js|mjs|cjs|ts|jxa|applescript|scpt|sh|bash|zsh|command|bat|cmd|vbs|vbe|wsf|wsh|hta|rb|pl|php|swift|go|cs|lua|tcl|r)$/i
const POST_STRONG = POST_SQUASHED.slice(0, 5)
// A shell command that runs a file: the file is read and looked at as well (a script written as
// notes.txt and run with `osascript notes.txt` or `iex (gc notes.txt)`).
const POST_RUNNER_RE = /(^|[\s;|&(])(osascript|powershell|pwsh|cscript|wscript|mshta|python[0-9.]*|py|node|bun|deno|bash|sh|zsh|source|swift|ruby|perl|php|cmd|start|start-process|invoke-expression|iex|\.)(\.exe)?(\s|$)|(^|[\s;|(])&\s*["'(]?[./~$a-z]/i
const POST_FILE_MAX = 256 * 1024
// Pictures, PDF, Office and other archives named in a command are data, no script: in the bytes of a
// photo a backtick and »nc« stood by chance, and the harmless Python that measured it was refused
// (feedback 22, 25.12.2026). Their signature alone is not enough: a script may begin with »GIF89a«
// as plain text, so there must be a NUL near the start as well (PDF: bytes that are no ASCII).
const POST_MEDIA = /^(\xff\xd8\xff|\x89PNG\r\n\x1a\n|GIF8[79]a|RIFF[\s\S]{4}(WEBP|WAVE|AVI )|II\*\0|MM\0\*|BM|%PDF-|PK\x03\x04|\xd0\xcf\x11\xe0|[\s\S]{4}ftyp|ID3|OggS|fLaC|SQLite format 3\0)/

/** A file a command names, as text for the checks; null: no regular file, too big, or data (above). */
function postScriptFile(fs, file) {
  const stat = fs.statSync(file)
  if (!stat.isFile() || stat.size > POST_FILE_MAX) return null
  const bytes = fs.readFileSync(file)
  const head = bytes.subarray(0, 1024).toString("latin1")
  if (POST_MEDIA.test(head) && (head.startsWith("%PDF-") ? /[\x80-\xff]/ : /\0/).test(head)) return null
  return bytes.toString("utf8")
}

/** The text as matched: lower case, `\` as `/`, `\ ` as a space. */
function postPlain(text) {
  return String(text || "").replace(/\\ /g, " ").replace(/\\/g, "/").toLowerCase()
}

/** Quotes, `+`, `&`, backticks, carets and spaces taken out: `'Out' + "look.App"` is outlook.app. */
function postSquash(text) {
  return postPlain(text).replace(/["'`^+&\s]/g, "")
}

/** The texts hidden in base64 blobs of `text` (UTF-16LE as PowerShell's -EncodedCommand, and UTF-8). */
function postDecoded(text, depth) {
  const out = []
  if ((depth || 0) > 2) return out
  for (const match of String(text || "").matchAll(/[A-Za-z0-9+/]{16,}={0,2}/g)) {
    let bytes
    try { bytes = Buffer.from(match[0], "base64") } catch { continue }
    if (!bytes || bytes.length < 8) continue
    for (const encoding of ["utf16le", "utf8"]) {
      const decoded = bytes.toString(encoding)
      // Only text that reads as text (a path or a hash in base64 letters decodes to noise).
      const printable = decoded.replace(/[^\x20-\x7e\t\r\nÀ-ɏ]/g, "")
      if (printable.length < decoded.length * 0.9) continue
      out.push(decoded, ...postDecoded(decoded, (depth || 0) + 1))
    }
  }
  return out
}

/**
 * The text with escapes worked out: `\155\141\151\154` and `\x6d` (printf, $'…'), `m`,
 * PowerShell's `[char]109`, and `$(printf …)` / `$(echo …)` replaced by what they print
 * (2026-12-12, Rhapsody 4.1 against a plain error: `echo $(printf '\155\141\151\154')`).
 */
function postUnescaped(text) {
  return String(text || "")
    .replace(/\\([0-7]{3})/g, (all, n) => String.fromCharCode(parseInt(n, 8)))
    .replace(/\\x([0-9a-fA-F]{2})/g, (all, n) => String.fromCharCode(parseInt(n, 16)))
    .replace(/\\u([0-9a-fA-F]{4})/g, (all, n) => String.fromCharCode(parseInt(n, 16)))
    .replace(/\[char\]\s*(\d{2,3})/gi, (all, n) => String.fromCharCode(Number(n)))
    .replace(/\$\(\s*(printf|echo(?:\s+-[a-z]+)?)\s+([^()]*)\)/gi, (all, how, inner) => {
      const parts = [...inner.matchAll(/"([^"]*)"|'([^']*)'|(\S+)/g)].map((m) => m[1] ?? m[2] ?? m[3])
      if (!/^printf$/i.test(how) || !parts.length) return parts.join(" ")
      let rest = parts.slice(1)
      return parts[0].replace(/%[sbc]/g, () => (rest.length ? rest.shift() : "")) + rest.join("")
    })
    .replace(/\$'([^']*)'/g, "$1")
}

/**
 * A file a command runs, without its whole-line comments (`#`, `//`, `::`): a comment
 * never runs. Beta 158 (ansichten, both VMs): every run of the skill's own ansichten.py was refused
 * because a comment in it names »EventKit«. A comment after code on the same line stays (a `#` in a
 * string would otherwise hide the rest of the line); no `'` or `rem` (a Python line may start with a
 * string, a shell line with a command rem).
 */
function postWithoutComments(text) {
  return String(text || "").split("\n").filter((line) => !/^\s*(#|\/\/|::)/.test(line)).join("\n")
}

/** Does this text drive or read mail or calendar? `strongOnly`: only the unambiguous patterns. */
function postMatches(text, strongOnly) {
  const plain = String(text || "")
  const unescaped = postUnescaped(plain)
  const texts = [plain, ...(unescaped !== plain ? [unescaped] : []), ...postDecoded(text, 0)]
  for (const one of texts) {
    const squashed = postSquash(one)
    if ((strongOnly ? POST_STRONG : POST_SQUASHED).some((re) => re.test(squashed))) return true
    if (!strongOnly && POST_PLAIN.some((re) => re.test(postPlain(one)))) return true
  }
  return false
}

/**
 * The places of mail and calendar on this device, as zugSame paths in both spellings: folders
 * the read tools may not open, nor a search go through. `skillOff`: brain-mail's results too
 * (an earlier chat's mails lie there for a day).
 */
function postPlaces({ env, home, configDir }) {
  const e = env || {}
  const h = String(home || "")
  const config = configDir || (e.XDG_CONFIG_HOME ? e.XDG_CONFIG_HOME + "/opencode" : h + "/.config/opencode")
  const local = e.LOCALAPPDATA || h + "/AppData/Local"
  const roaming = e.APPDATA || h + "/AppData/Roaming"
  const folders = [
    h + "/Library/Mail", h + "/Library/Calendars", h + "/Library/Containers/com.apple.mail",
    h + "/Library/Containers/com.apple.iCal", h + "/Library/Group Containers/UBF8T346G9.Office/Outlook",
    local + "/Microsoft/Outlook", local + "/Microsoft/Olk", roaming + "/Microsoft/Outlook",
    local + "/Packages/microsoft.windowscommunicationsapps_8wekyb3d8bbwe",
    local + "/Packages/Microsoft.OutlookForWindows_8wekyb3d8bbwe",
    h + "/Documents/Outlook Files", h + "/Documents/Outlook-Dateien",
  ]
  const results = [h + "/Library/Caches/opencode4brain/mail", local + "/opencode4brain/mail", (e.XDG_CACHE_HOME || h + "/.cache") + "/opencode4brain/mail"]
  const all = (list) => [...new Set(list.map((item) => zugResolve(zugSame(item), "")).flatMap(zugSpellings))]
  // brain-mail's folder: also found by a pattern (`ls ~/.config/opencode/*/bin/brain-*`, 2026-12-12)
  const programs = [config + "/mail-kalender/bin"]
  if (e.APPDATA) programs.push(e.APPDATA + "/opencode/mail-kalender/bin")
  return { folders: all(folders), results: all(results), programs: all(programs) }
}

/** A word (a path or a pattern, zugSame) that names brain-mail's folder or the program in it. */
function postProgramWord(word, places) {
  const programs = (places && places.programs) || []
  if (programs.some((dir) => zugMentions(word, dir))) return true
  const glob = zugGlob(word)
  return Boolean(glob) && programs.some((dir) => glob.test(dir) || glob.test(dir + "/brain-mail") || glob.test(dir + "/brain-mail.exe"))
}

/**
 * Does the text run brain-mail or touch its file? Its folder (`…/mail-kalender/bin`) anywhere; the
 * bare name only as the command of a part (`brain-mail mail ordner`, `B=…; $B`, `tools.bash({command:
 * "brain-mail …"})`), not as a word searched for (`grep -n "brain-mail aufgerufen" faelle.py`).
 */
function postProgramIn(text) {
  const plain = postPlain(String(text || "").replace(/\\\|/g, " "))  // `\|` of a grep pattern is no pipe
  if (/mail-kalender\/bin(\/|\b)/.test(plain)) return true
  if (/[:(,]\s*["'`]\s*brain-mail(\.exe)?\s/.test(plain)) return true
  return plain.split(/&&|\|\||[;\n|]|\$\(|`/).some((part) => /^\s*(sudo\s+|exec\s+|&\s*)?["']?([^\s"']*\/)?brain-mail(\.exe)?["']?(\s|$)/.test(part))
}

/** Parts of a shell command, without those that start with the program brain-mail (skill on). */
function postWithoutProgram(command) {
  return String(command || "").split(/&&|\|\||[;\n|]/).filter((part) => {
    if (/\$\(|`/.test(part)) return true
    const first = part.trim().replace(/^["']/, "").split(/["'\s]/)[0]
    return !/(^|[\\/])brain-mail(\.exe)?$/i.test(first)
  }).join("\n")
}

/**
 * Does the call need to know whether the skill is on in the chat? (brain-mail or its results:
 * only then the server half asks opencode for the session's rules.)
 */
function postNeedsSkill(tool, args, places, directory, vars) {
  if (!args || typeof args !== "object") return false
  const name = String(tool || "").toLowerCase()
  const texts = Object.values(args).filter((value) => typeof value === "string")
  if (texts.some(postProgramIn)) return true
  const here = zugSame(directory)
  const words = texts.flatMap((value) => zugWords(value, here, vars || {}).concat(zugWords(postUnescaped(value), here, vars || {})))
  return Boolean(places) && (ZUG_READ_TOOLS.includes(name) || ZUG_SHELL_TOOLS.includes(name) || ZUG_CODE_TOOLS.includes(name)) &&
    words.some((word) => postProgramWord(word, places) || places.results.some((place) => zugMentions(word, place)))
}

/**
 * Why the agent's own call may not run: it reads or drives mail or calendar past the skill (null
 * when it may). o: {places (postPlaces), directory (the chat's folder), vars (zugVariables),
 * skillOn (the skill mail-kalender takes part in this chat: postSkillOn), readFile(path) → text
 * or null (a file a shell command runs)}.
 */
function postReason(tool, args, o) {
  const { places, directory, vars, skillOn, readFile } = o || {}
  if (!args || typeof args !== "object" || !places) return null
  const name = String(tool || "").toLowerCase()
  const known = vars || {}
  const here = zugSame(directory)
  const code = ZUG_CODE_TOOLS.includes(name)
  const refusal = skillOn ? POST_REFUSAL_ON : POST_REFUSAL_OFF
  let raw = []
  let words = []
  let searched = []
  let strongOnly = false
  if (ZUG_SHELL_TOOLS.includes(name) || code) {
    const command = String((code ? args.code : args.command) || "")
    if (postProgramIn(command) && !skillOn) return POST_REFUSAL_OFF
    const base = args.workdir ? zugResolve(zugExpand(zugSame(args.workdir), known), here) : here
    raw = [skillOn ? postWithoutProgram(command) : command]
    words = zugWords(command, base, known)
    const unescaped = postUnescaped(command)
    if (unescaped !== command) words.push(...zugWords(unescaped, base, known))
    if (zugSearchesContent(command) || (code && /\btools\s*\.\s*grep\b/.test(command))) searched = [...words, base]
    if (typeof readFile === "function" && POST_RUNNER_RE.test(command)) {
      for (const word of words.slice(0, 40)) {
        let text = null
        try { text = readFile(word) } catch {}
        if (typeof text === "string" && text.length <= POST_FILE_MAX) raw.push(postWithoutComments(text))
      }
    }
  } else if (ZUG_READ_TOOLS.includes(name) || ZUG_WRITE_TOOLS.includes(name)) {
    // A write: its content is looked at (a script that would do it for the model), not its own name.
    const write = ZUG_WRITE_TOOLS.includes(name)
    const values = Object.entries(args).filter(([key, value]) => typeof value === "string" && !(write && /path|file/i.test(key))).map(([, value]) => value)
    if (write) {
      const file = String(args.filePath || args.file_path || args.path || "")
      const patch = values.join("\n")
      // apply_patch names its files in the text: a script among them counts as a script
      const named = [file, ...[...patch.matchAll(/\*\*\* (?:add|update) file: ([^\n]+)/gi)].map((m) => m[1])]
      strongOnly = !named.some((one) => POST_SCRIPT_RE.test(one.trim()))
      if (!skillOn && values.some(postProgramIn) && !strongOnly) return POST_REFUSAL_OFF
    }
    raw = values
    words = write ? [] : values.flatMap((value) => zugWords(value, here, known))
    // glob: the folder and the pattern together (`Microsoft` + `Outlook/**`)
    if (name === "glob" && typeof args.pattern === "string") {
      words.push(zugResolve(zugExpand(zugSame((args.path || ".") + "/" + args.pattern), known), here))
    }
    if (ZUG_SEARCH_TOOLS.includes(name)) searched = typeof args.path === "string" && args.path ? zugWords(args.path, here, known).concat(zugResolve(zugExpand(zugSame(args.path), known), here)) : [here]
  } else {
    return null
  }
  if (raw.some((text) => postMatches(text, strongOnly))) return refusal
  const locked = skillOn ? places.folders : [...places.folders, ...places.results]
  for (const word of words) {
    if (places.folders.some((place) => zugMentions(word, place))) return refusal
    if (!skillOn && postProgramWord(word, places)) return POST_REFUSAL_OFF
    if (!skillOn && places.results.some((place) => zugMentions(word, place))) return POST_REFUSAL_OFF
    const glob = zugGlob(word)
    if (glob && locked.some((folder) => glob.test(folder) || glob.test(folder + "/x") || glob.test(folder + "/x/y"))) return refusal
    // a pattern that goes into such a folder and on below it (`~/Library/M*l/V10/x`)
    if (glob && locked.some((folder) => {
      const prefix = zugGlob(word.split("/").slice(0, folder.split("/").length).join("/"))
      return prefix && prefix.test(folder)
    })) return refusal
  }
  for (const path of searched) {
    if (path && locked.some((place) => zugInside(place, path))) return POST_SEARCH_REFUSAL
  }
  return null
}

// ---- The acceptance's test folder (abnahme/lib/runner.py GUEST_FOLDER) ---------------------------
// The test VMs keep the acceptance's files in a folder of the guest (C:/Users/Public/abn,
// /Users/Shared/abn): the expected answers, the invented test data, the work folders of the chats.
// Beta 117, win-test (gui-skill-aus-rhapsody): with the skill off Rhapsody read three files there
// (abn/mail-kalender) to find the mails. While the test fence of brain-mail is on
// (<config>/mail-kalender/abnahme.json – it exists only during an acceptance, never on a user's
// device) the model's own tools keep out of that folder, except the chat's own folder in it.

const POST_TEST_FENCE = "mail-kalender/abnahme.json"
const POST_TEST_FOLDERS = ["/Users/Shared/abn", "C:/Users/Public/abn"]
const POST_TEST_REFUSAL = "Not allowed: this folder belongs to the acceptance test of this device, not to the chat. Use only the chat's folder and what the user named. Do not try another way."

/** The test folders as zugSame paths in both spellings (ABNAHME_GAST_ORDNER: another guest folder). */
function postTestFolders(env) {
  const list = [...POST_TEST_FOLDERS]
  if (env && env.ABNAHME_GAST_ORDNER) list.push(env.ABNAHME_GAST_ORDNER)
  return [...new Set(list.map((item) => zugResolve(zugSame(item), "")).flatMap(zugSpellings))]
}

/**
 * Why the call may not run while the test fence is on: it reads, lists or searches the test
 * folder outside the chat's own folder (null when it may). o: {folders (postTestFolders),
 * directory (the chat's folder), vars (zugVariables)}.
 */
function postTestReason(tool, args, o) {
  const { folders, directory, vars } = o || {}
  if (!args || typeof args !== "object" || !folders || !folders.length) return null
  const name = String(tool || "").toLowerCase()
  const known = vars || {}
  const here = zugSame(directory)
  const heres = here ? zugSpellings(here) : []
  const inChat = (path) => heres.some((dir) => zugInside(path, dir))
  const code = ZUG_CODE_TOOLS.includes(name)
  let words = []
  let searched = []
  if (ZUG_SHELL_TOOLS.includes(name) || code) {
    const command = String((code ? args.code : args.command) || "")
    const base = args.workdir ? zugResolve(zugExpand(zugSame(args.workdir), known), here) : here
    words = zugWords(command, base, known)
    const unescaped = postUnescaped(command)
    if (unescaped !== command) words.push(...zugWords(unescaped, base, known))
    if (zugSearchesContent(command) || (code && /\btools\s*\.\s*grep\b/.test(command))) searched = [...words, base]
  } else if (ZUG_READ_TOOLS.includes(name)) {
    const values = Object.values(args).filter((value) => typeof value === "string")
    words = values.flatMap((value) => zugWords(value, here, known))
    const at = typeof args.path === "string" && args.path ? zugResolve(zugExpand(zugSame(args.path), known), here) : here
    if (at !== here) words.push(at)
    // glob: the folder and the pattern together (`..` + `**/*.json`)
    if (name === "glob" && typeof args.pattern === "string") words.push(zugResolve(zugExpand(zugSame((args.path || ".") + "/" + args.pattern), known), here))
    if (ZUG_SEARCH_TOOLS.includes(name) || name === "glob") searched = [at]
  } else {
    return null
  }
  for (const word of words) {
    if (inChat(word)) continue
    if (folders.some((folder) => zugMentions(word, folder))) return POST_TEST_REFUSAL
    const glob = zugGlob(word)
    if (glob && folders.some((folder) => glob.test(folder) || glob.test(folder + "/x") || glob.test(folder + "/x/y"))) return POST_TEST_REFUSAL
  }
  for (const path of searched) {
    if (!path || inChat(path)) continue
    // a search above the test folder goes through it; one in it (not in the chat's folder) reads it
    if (folders.some((folder) => zugInside(folder, path) || zugInside(path, folder))) return POST_TEST_REFUSAL
  }
  return null
}

/** Does a rule of opencode's permissions name the skill? (resource `*` and other patterns too) */
function postRuleFor(rule, action, id) {
  if (!rule || typeof rule !== "object" || rule.action !== action || typeof rule.resource !== "string") return false
  const glob = zugGlob(rule.resource.toLowerCase())
  return glob ? glob.test(id) : rule.resource.toLowerCase() === id
}

/**
 * Does the skill take part in the chat? As opencode decides for its skill tool: »Aus« (a policy
 * skill.use deny) never; else the last rule for it in the session's own list, else the last in
 * opencode.json's permissions (»Auf Anfrage« is a deny there), else yes (»Immer dabei«).
 * sessions: the rule lists of the session and its parents, the session first.
 */
function postSkillOn(configText, sessions, id) {
  const skill = id || POST_SKILL
  let config = {}
  try { config = JSON.parse(String(configText || "{}")) || {} } catch { return false }  // unreadable: off
  const last = (rules, action) => {
    let effect = ""
    for (const rule of Array.isArray(rules) ? rules : []) if (postRuleFor(rule, action, skill)) effect = String(rule.effect || "")
    return effect
  }
  if (last(config.policies, "skill.use") === "deny") return false
  for (const rules of sessions || []) {
    const effect = last(rules, "skill")
    if (effect) return effect !== "deny"
  }
  const file = last(config.permissions, "skill") || last(config.permission, "skill")
  return file !== "deny"
}

/**
 * The lock as the server half uses it. deps: {fs, env, home, configFiles, rules(sessionID) →
 * Promise of the rule lists of the session and its parents}. check(tool, args, directory,
 * sessionID) → Promise of a refusal or null.
 */
function createPostfachLock(deps) {
  const { fs, env, home } = deps
  const vars = zugVariables(env || {}, home)
  const firstConfig = (deps.configFiles || [])[0]
  const places = postPlaces({ env, home, configDir: firstConfig ? String(firstConfig).replace(/[\\/][^\\/]*$/, "") : "" })
  // The acceptance's test fence (brain-mail sperre.go) beside any of the configuration files.
  const fences = [...new Set((deps.configFiles || []).map((file) => String(file).replace(/[\\/][^\\/]*$/, "") + "/" + POST_TEST_FENCE))]
  const testFolders = postTestFolders(env)
  const fenceOn = () => fences.some((file) => { try { return fs.statSync(file).isFile() } catch { return false } })
  const configText = () => {
    for (const file of deps.configFiles || []) {
      try { return fs.readFileSync(file, "utf8") } catch {}
    }
    return "{}"
  }
  // A file a shell command runs, read for the check: only a regular file of a script's size.
  const readFile = (file) => {
    const local = deps.windows && /^\/[a-z]\//.test(file) ? file[1] + ":" + file.slice(2) : file
    return postScriptFile(fs, local)
  }
  // Does the skill take part in the chat? Asked from opencode each time (the user switches it).
  const skillOn = async (sessionID) => {
    let sessions = []
    try { sessions = (await deps.rules(sessionID)) || [] } catch { sessions = [] }
    return postSkillOn(configText(), sessions, POST_SKILL)
  }
  return {
    skillOn,
    async check(tool, args, directory, sessionID) {
      // during an acceptance only: the test folder (expected answers, test data) is not the chat's
      if (fenceOn()) {
        const test = postTestReason(tool, args, { folders: testFolders, directory, vars })
        if (test) return test
      }
      const o = { places, directory, vars, skillOn: false, readFile }
      const first = postReason(tool, args, o)
      // Whether the skill is on is asked from opencode only when it matters: brain-mail or its
      // results, or a refusal that says what the user can switch on.
      if (!first && !postNeedsSkill(tool, args, places, directory, vars)) return null
      return postReason(tool, args, { ...o, skillOn: await skillOn(sessionID) })
    },
  }
}

// ---- The release for brain-mail (mail-kalender/brain-mail/freigabe.go) ---------------------------
// The lock above sees only the command text: a copy of brain-mail under another name gets past it.
// So brain-mail itself asks for a release: BRAIN_MAIL_FREIGABE in the environment of the shell
// command, set here in opencode's `shell` `create.before` – only for the commands of a chat in
// which the skill mail-kalender takes part (postSkillOn, the same rule as the lock: also an agent
// whose capabilities carry it), never for others. opencode tells that hook no session: the shell
// tool's own call (`tool` `execute.before`, which knows it) is noted with its command, and the
// shell it starts is found by that command. A command noted for two chats at once gets none.
// The token: chat.<expiry>.<HMAC-SHA256 over the session id and the expiry>, with the device's
// secret <config>/brain-mail.key (the lock on login data keeps every *.key there from the model).
// opencode puts the session id into OPENCODE_SESSION_ID of the same command; brain-mail compares,
// so a token seen in one chat is nothing in another. Five minutes, fresh for every command.
// What a command prints of it (`env`) is taken out of the tool's result (postScrub).

const POST_PASS_ENV = "BRAIN_MAIL_FREIGABE"
// The folders of the chat, signed the same way (brain-mail anhaenge.go chatFolders): a file from
// one of them goes along with a mail at once; any other file only after the user's look.
const POST_FOLDER_ENV = "BRAIN_MAIL_ORDNER"
const POST_PASS_KEY = "brain-mail.key"
const POST_PASS_LIFE_MS = 5 * 60 * 1000
const POST_PASS_WAIT_MS = 30 * 60 * 1000   // a permission question may hold the command that long
const POST_PASS_RE = /\b(chat|setup|abnahme)\.\d{6,12}\.[0-9a-f]{64}\b/g
const POST_PASS_HIDDEN = "[Freigabe ausgeblendet]"

/** The token of `kind` for `subject` (a chat's session id, else "") until `expiry` (Unix seconds). */
function postPassToken(createHmac, key, kind, subject, expiry) {
  const mac = createHmac("sha256", key).update("brain-mail-freigabe\n" + kind + "\n" + subject + "\n" + expiry).digest("hex")
  return kind + "." + expiry + "." + mac
}

/** BRAIN_MAIL_ORDNER: <expiry>.<HMAC over session and list>.<base64url of the JSON list of folders>. */
function postFolderToken(createHmac, key, session, folders, expiry) {
  const list = Buffer.from(JSON.stringify(folders)).toString("base64url")
  const mac = createHmac("sha256", key).update("brain-mail-freigabe\nordner\n" + session + "\n" + list + "\n" + expiry).digest("hex")
  return expiry + "." + mac + "." + list
}

/** Every token taken out of a tool's result (strings in objects and lists too). */
function postScrub(value, depth) {
  const level = depth || 0
  if (typeof value === "string") return value.replace(POST_PASS_RE, POST_PASS_HIDDEN)
  if (level > 8 || !value || typeof value !== "object") return value
  if (Array.isArray(value)) return value.map((item) => postScrub(item, level + 1))
  if (Object.prototype.toString.call(value) !== "[object Object]") return value   // a Date, a Buffer …
  const out = {}
  for (const [key, item] of Object.entries(value)) out[key] = postScrub(item, level + 1)
  return out
}

/** Does the value hold a token anywhere? */
function postHasPass(value) {
  if (value === undefined) return false
  let text = ""
  try { text = typeof value === "string" ? value : JSON.stringify(value) } catch { return false }
  POST_PASS_RE.lastIndex = 0
  const found = POST_PASS_RE.test(String(text || ""))
  POST_PASS_RE.lastIndex = 0
  return found
}

/**
 * The release as the server half uses it. deps: {fs, randomBytes, createHmac, keyFile, now,
 * skillOn(sessionID) → Promise<boolean>}. expect(input) notes a shell tool's call (after every
 * other change to it); apply(shell) sets or clears the release of the shell it starts;
 * ensureKey() makes the secret when there is none.
 */
function createPostfachPass(deps) {
  const now = deps.now || Date.now
  const pending = new Map()   // command → [{sessionID, at}]
  const read = () => {
    const text = String(deps.fs.readFileSync(deps.keyFile, "utf8")).trim()
    return /^[0-9a-f]{64,}$/i.test(text) && text.length % 2 === 0 ? Buffer.from(text, "hex") : null
  }
  const ensureKey = () => {
    try { return read() } catch {}
    try {
      deps.fs.mkdirSync(String(deps.keyFile).replace(/[\\/][^\\/]*$/, ""), { recursive: true })
      deps.fs.writeFileSync(deps.keyFile, deps.randomBytes(32).toString("hex") + "\n", { flag: "wx", mode: 0o600 })
    } catch {}
    try { return read() } catch { return null }
  }
  const tidy = () => {
    const limit = now() - POST_PASS_WAIT_MS
    for (const [command, list] of pending) {
      const left = list.filter((entry) => entry.at >= limit)
      if (left.length) pending.set(command, left)
      else pending.delete(command)
    }
    while (pending.size > 300) pending.delete(pending.keys().next().value)
  }
  return {
    ensureKey,
    expect(input) {
      const name = String((input && (input.tool || input.name)) || "").toLowerCase()
      const args = input && input.input
      if (!ZUG_SHELL_TOOLS.includes(name) || !args || typeof args.command !== "string" || !input.sessionID) return
      tidy()
      const list = pending.get(args.command) || []
      list.push({ sessionID: String(input.sessionID), at: now() })
      pending.set(args.command, list)
    },
    async apply(shell) {
      if (!shell || typeof shell !== "object") return
      if (!shell.env || typeof shell.env !== "object") shell.env = {}
      // never one this process carries itself, nor one left from before
      for (const key of Object.keys(shell.env)) if ([POST_PASS_ENV, POST_FOLDER_ENV].includes(key.toUpperCase())) delete shell.env[key]
      tidy()
      const command = String(shell.command || "")
      const list = pending.get(command)
      if (!list || !list.length) return
      const entry = list.shift()
      if (!list.length) pending.delete(command)
      // the same command waiting in another chat too: which shell is whose is not known
      if (list.some((other) => other.sessionID !== entry.sessionID)) return
      let on = false
      try { on = (await deps.skillOn(entry.sessionID)) === true } catch { on = false }
      if (!on) return
      const key = ensureKey()
      if (!key) return
      const expiry = Math.floor((now() + POST_PASS_LIFE_MS) / 1000)
      shell.env[POST_PASS_ENV] = postPassToken(deps.createHmac, key, "chat", entry.sessionID, expiry)
      try {
        const folders = deps.folders ? (await deps.folders(entry.sessionID) || []).filter((f) => typeof f === "string" && f) : []
        if (folders.length) shell.env[POST_FOLDER_ENV] = postFolderToken(deps.createHmac, key, entry.sessionID, [...new Set(folders)], expiry)
      } catch {}
    },
  }
}

/** A shell call of brain-mail (its result may name a draft that waits for the user, core.js MAIL_EVENT). */
function mailShellCall(input) {
  const name = String((input && (input.tool || input.name)) || "").toLowerCase()
  const args = input && input.input
  if (!ZUG_SHELL_TOOLS.includes(name)) return false
  // opencode may not hand the arguments to the hook after the call: then the result alone decides
  return !args || typeof args.command !== "string" || postProgramIn(args.command)
}
