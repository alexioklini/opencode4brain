// Belege (standard check, docs/plan-belege-pruefen.md phase 1): after an answer that used sources in
// its turn, the plugin checks beside the chat – never blocking, never changing the answer or the
// model's request – which sentences are factual claims and whether the sources read in this turn
// back them up. The chat shows a strip »Belege: 3 belegt · 1 ohne Beleg · 1 Widerspruch« under the
// answer; the terminal one line.
//   1. remember (`context` hook, after the PII protection): the turn's tool results (inhItems of
//      inhalte.js, art »inhalt« after the user's last message) with tool, path and text – in memory
//      only – and the files the turn's write tools named.
//   2. at the end of the turn (session idle): the answer as opencode stored it (session context).
//      No source and no file of the turn: nothing happens, nothing is sent.
//   3. masked: in a cloud chat with PII protection the sources are already masked; the answer is
//      masked with the placeholders the vault knows for the chat. In a chat whose sources went in
//      clear text (a local model, no protection) everything is masked by the vault first (full
//      search, nobody asked). The vault fails: nothing is sent, »nicht geprüft«.
//   4. sentences (no code, headings, questions, courtesies); a sentence with a figure, a date or a
//      placeholder is a claim without asking, the rest goes to the router (POST /v1/belege-check,
//      kind »aussagen«, one question per sentence, batched).
//   5. per claim at most BEL_PASSAGES passages: same figures and dates first, then BM25 over the
//      sources' paragraphs; at most BEL_MAX_CLAIMS claims per answer.
//   6. the router (kind »stuetzt«): gestuetzt / widersprochen / nicht_erwaehnt with p.
//   7. deterministic rules (belGuard): every figure, date and unit of the claim stands in the passage
//      (rounded by one unit of the claim's last digit, Tsd./Mio./Mrd. never mixed), else never
//      »belegt«. The quote is the source's own sentence with its place: file, line, page (form feed
//      of a text version), sheet (heading of a spreadsheet's text version).
//   8. one JSON line per check in <config>/opencode4brain/belege/<chat>.jsonl (like »Sicherheit«),
//      placeholders turned back on this device for the display.
// Files the turn wrote (.xlsx .docx .md .csv, at most BEL_FILES, each ≤ BEL_FILE_MAX): the script
// belege.py checks sums, shares, dates and repeated figures (deps.script, office Python, 30 s).
// Time limit BEL_TIMEOUT_MS for the claims; any failure → »nicht geprüft«, never »belegt«. One check
// per chat at a time; a new answer stops the old one.
// Plain script without imports or exports, like inhalte.js: build.mjs inlines it into the server half.

const BEL_TIMEOUT_MS = 18000       // the claims of an answer (with the batches of BEL_PARALLEL calls), within BEL_TOTAL_MS
const BEL_FILE_TIMEOUT_MS = 30000
const BEL_TOTAL_MS = 20000        // the whole check after the answer (stored chat, documents, vault, router, files): then »nicht geprüft«
// opencode's `read` of a PDF (or a picture) gives the model the file itself and the tool result only
// this line (opencode 2.6.4: »PDF read successfully: <path> [application/pdf]«) – no text to quote
const BEL_MEDIA = /^\s*(?:PDF|Image|Audio|Video) read successfully:/i
// a line number the read tool writes in front of each line (»12: …«, »00012| …«, »12→…«)
const BEL_LINE_NO = /(^|\n)[ \t]*\d{1,7}[ \t]*[:|→\t][ \t]?/g
const BEL_MAX_CLAIMS = 30          // per answer and per written file in the check after the answer; the rest with »Alle prüfen«
const BEL_BATCH = 8               // items per router call
const BEL_PARALLEL = 4            // router calls at a time
const BEL_ALL_MS = 60000          // »Alle prüfen«: the rest of an answer, then »nicht geprüft«
const BEL_GRACE_MS = 1500        // after the time limit: the router calls running get this long to stop
const BEL_AUTO_REST = 90          // up to this many sentences left after the first BEL_MAX_CLAIMS: checked on their own right after (operator 2026-12-21: »30 von 37« and a button for 7 looked odd)
const BEL_KEEP = 20               // answers whose rest »Alle prüfen« can still check (this process)
const BEL_FILE_CLAIM_FILES = 3    // written files whose claims are checked
const BEL_FILE_CLAIM_CHARS = 60000
const BEL_FILE_CLAIM_EXT = /\.(docx|md|txt|pptx|pdf|xlsx|xlsm)$/i
const BEL_CELL_EXT = /\.(xlsx|xlsm)$/i
const BEL_MAX_SENTENCES = 120
const BEL_PASSAGES = 2
const BEL_PASSAGE_MAX = 1500
const BEL_SENTENCE_MAX = 1800
const BEL_FILES = 5
const BEL_FILE_MAX = 2 * 1024 * 1024
const BEL_FILE_EXT = /\.(xlsx|xlsm|docx|md|csv)$/i
const BEL_CLAIM_P = 0.5           // »aussagen«: from here a sentence is a claim
const BEL_SUPPORT_P = 0.8         // »gestuetzt« from here (and the guard) → belegt
const BEL_CONTRA_P = 0.6          // »widersprochen« from here → Widerspruch (live measurement 21.12.: 0.7 lost a 0.65 contradiction, no false one from 0.6)
const BEL_NEAR = 0.92             // near-literal quote (operator default 2026-12-21: all figures equal)
const BEL_MAX = 200               // lines per chat file
const BEL_EARLIER_CHARS = 40000   // sources of earlier turns of the chat: at most this much text, newest first
const BEL_DOUBT = [0.5, 0.8]      // Clef that unsure: the detailed check asks a second model (Decision 1.1)
const BEL_WRITE_TOOLS = new Set(["write", "edit", "patch", "multiedit", "apply_patch"])

// ---------- sentences ----------

const BEL_ABBREV = new Set(["z", "b", "d", "h", "u", "a", "s", "ca", "bzw", "ggf", "inkl", "exkl", "vgl", "nr", "dr", "prof", "abs",
  "mio", "mrd", "tsd", "bzgl", "usw", "etc", "evtl", "jan", "feb", "mär", "apr", "jun", "jul", "aug", "sep", "sept", "okt", "nov", "dez",
  "mo", "di", "mi", "do", "fr", "sa", "so", "st", "str", "ff", "f", "i", "e", "v", "o", "zzgl", "max", "min", "rd", "bspw", "lt", "gem",
  "abschn", "kap", "ziff", "abb", "rz", "insb", "durchschn", "sog", "gez", "mtl"])
const BEL_COURTESY = /^(die (gründliche )?prüfung ist (abgeschlossen|fertig)|gerne?|gern geschehen|soll ich|möchtest du|möchten sie|willst du|wenn du|wenn sie|lass mich|ich kann|ich habe|ich werde|hier (ist|sind)|zusammengefasst|kurz gesagt|fazit|bitte|danke|viel erfolg|sag (mir )?bescheid|melde dich)\b/i

/** A line that only names files (»[a.svg](a.svg) · [PNG](a.png)«, Bank 23.12.2026) states nothing. */
const BEL_FILE_NAMES = /[^\s\[\](){}·,;|]*\.(?:pdf|docx?|xlsx?|xlsm|pptx?|md|csv|txt|msg|eml|json|svg|png|jpe?g|gif|webp|html?|mp3|wav|m4a|mp4|zip)\b/gi
function belFileLine(line) {
  const t = String(line).replace(/\[([^\]]+)\]\((?:[^()\n]|\([^()\n]*\))*\)/g, "`$1`")
    // a whole name between marks may hold blanks and brackets: »bericht (geprüft).docx«
    .replace(/`+([^`\n]+\.[a-z\d]{2,5})`+/gi, (_, name) => " " + name.replace(/[^\p{L}\d.]+/gu, "_") + " ").replace(/[*_`]/g, "")
  // names, or links to files whatever their words: »[SVG (bearbeitbar)](file:///…/antrag.svg)«
  const linked = /\]\((?:file:)?[^()\n]*(?:\([^()\n]*\)[^()\n]*)*\.[a-z\d]{2,5}\)/i.test(String(line))
  if (!linked && !(t.match(BEL_FILE_NAMES) || []).length) return false
  const rest = t.replace(BEL_FILE_NAMES, " ").replace(/\b(?:PDF|SVG|PNG|JPE?G|GIF|WEBP|DOCX|XLSX|PPTX|CSV|HTML|MD|Word|Excel|PowerPoint|und)\b/g, " ")
  // a short label before the names or a remark in brackets says nothing either: »SVG (bearbeitbar): …«,
  // »Bearbeitbare Quelle: …« (mac-test, Beta 287); with a figure in it the line may state something
  // (the size of a picture is none: »(1312 × 1164 px)«)
  const sized = rest.replace(/\d+\s*[×x]\s*\d+\s*(?:px|Pixel)?|\d+(?:[.,]\d+)?\s*(?:KB|MB)\b/gi, " ")
  if (/\d/.test(sized)) return false
  // »… – editierbare Quelle«, »… – Bild, 1312 × 1292 px«: what the file is, without a figure (Beta 288)
  const bare = sized.replace(/\([^()]*\)/g, " ").replace(/^([^\p{L}]*)[–—-]\s[^–—]{0,90}$/u, "$1").replace(/^([^:]{0,40}):/, (all, label) => ((label.match(/\p{L}+/gu) || []).length <= 3 ? " " : all))
  return !/\p{L}/u.test(bare)
}

/** What a view (```brain-ansicht) states, as lines like those of a table: the rows it shows, its texts and
 *  typed key figures. Not: forms, drafts, what an expression works out (it follows from the rows).
 *  Until Beta 291 a view was skipped as code and »Nichts zu prüfen« stood under 40 figures. */
function belViewLines(body) {
  let view
  try { view = JSON.parse(body) } catch { return [] }
  if (!view || typeof view !== "object" || !Array.isArray(view.layout)) return []
  const data = view.data && typeof view.data === "object" ? view.data : {}
  const out = [], done = new Set()
  const say = (text) => out.push(text.replace(/\s+/g, " ").trim().replace(/[.\s]*$/, "."), "")
  const cell = (v, type) => {
    if (v === null || v === undefined || typeof v === "object" || type === "tone" || type === "bool") return ""
    if (typeof v === "number") return v.toLocaleString("de-DE", { maximumFractionDigits: 6 }) + (type === "money" ? " €" : type === "percent" ? " %" : "")
    const month = type === "month" && /^(\d{4})-(\d{2})$/.exec(v)
    return month ? month[2] + "/" + month[1] : String(v).trim()
  }
  const rows = (name, only) => {
    const set = data[name]
    if (done.has(name) || !set || !Array.isArray(set.rows)) return
    done.add(name)
    const types = set.columns && typeof set.columns === "object" ? set.columns : {}
    for (const row of set.rows) {
      if (!row || typeof row !== "object") continue
      // every column, also one the table does not show: that is where the origin may stand
      const names = [...new Set([...(only || []), ...Object.keys(types), ...Object.keys(row)])].filter((k) => k in row)
      const cells = names.map((k) => cell(row[k], types[k])).filter(Boolean)
      if (cells.length) say(cells.join(" – "))
    }
  }
  const charts = []
  const walk = (blocks, depth) => {
    if (!Array.isArray(blocks) || depth > 8) return
    for (const b of blocks) {
      if (!b || typeof b !== "object") continue
      if (b.type === "table" || b.type === "list") rows(String(b.data), Array.isArray(b.columns) ? b.columns.filter((c) => typeof c === "string") : null)
      else if (b.type === "chart") charts.push(String(b.x || "").split(".")[0])
      else if (b.type === "text" && typeof b.text === "string") out.push(b.text, "")
      else if (b.type === "kpi" && /^\s*-?\d+(?:\.\d+)?\s*$/.test(String(b.value))) say(String(b.label || "") + ": " + cell(Number(b.value), b.format))
      walk(b.children, depth + 1)
      if (Array.isArray(b.tabs)) for (const t of b.tabs) walk(t && t.children, depth + 1)
    }
  }
  walk(view.layout, 0)
  for (const name of charts) rows(name, null)
  return out
}

/** Views in an answer become their lines; everything else stays as it is. */
function belViews(markdown) {
  return String(markdown || "").replace(/\r\n?/g, "\n").replace(/^[ \t]*(```+|~~~+)[ \t]*brain-ansicht[^\n]*\n([\s\S]*?)\n[ \t]*\1[ \t]*$/gm, (_, f, body) => "\n" + belViewLines(body).join("\n") + "\n")
}

/** Markdown answer → plain lines: no code blocks, headings, separators; table rows as »cell – cell«. */
function belPlain(markdown) {
  const lines = belViews(markdown).split("\n")
  const out = []
  let fence = false, skip = false
  for (let i = 0; i < lines.length; i++) {
    const line = lines[i]
    if (/^\s*(```|~~~)/.test(line)) { fence = !fence; continue }
    if (fence) continue
    if (/^\s*#{1,6}\s/.test(line)) {
      // the change list of a correction (»## Änderungen«, belFixText) reports, it states no facts: skipped to the next heading
      skip = /^\s*#{1,6}\s*(?:änderungen|was ich geändert habe|quellen(?:verzeichnis|angaben)?|verwendete quellen)\b/i.test(line)
      out.push(""); continue
    }
    // »**Quellen:**« / »Quellen:« as a line of its own: the list under it names sources, no facts (Beta 266)
    if (/^\s*(?:\*\*|__)?\s*(?:quellen(?:verzeichnis|angaben)?|verwendete quellen)\s*:?\s*(?:\*\*|__)?\s*:?\s*$/i.test(line)) { skip = true; out.push(""); continue }
    if (skip) continue
    if (/^\s*\|?\s*:?-{3,}/.test(line) && line.includes("-") && /^[\s|:-]+$/.test(line)) continue
    if (/^\s*\|.*\|\s*$/.test(line)) {
      // a header row (followed by the separator) is no statement
      if (i + 1 < lines.length && /^[\s|:-]+$/.test(lines[i + 1]) && lines[i + 1].includes("-")) continue
      const cells = line.trim().replace(/^\||\|$/g, "").split("|").map((c) => c.trim()).filter(Boolean)
      out.push(cells.join(" – ") + ".")
      out.push("")
      continue
    }
    if (belFileLine(line.replace(/^\s*(?:[-*+]|\d+[.)])\s+/, ""))) { out.push(""); continue }
    out.push(line.replace(/^\s*(?:[-*+]|\d+[.)])\s+/, "").replace(/^\s*>\s?/, ""))
  }
  return out.join("\n")
    // a link's target may hold brackets (»…/bericht (geprüft).docx«): Beta 264 showed ».docx.docx«
    .replace(/!\[[^\]]*\]\((?:[^()\n]|\([^()\n]*\))*\)/g, "")
    .replace(/\[([^\]]+)\]\((?:[^()\n]|\([^()\n]*\))*\)/g, "$1")
    .replace(/(\*\*|__)(.+?)\1/g, "$2")
    .replace(/`([^`]+)`/g, "$1")
}

/** Sentences of a text, with their start in it; German abbreviations and ordinals do not end one. */
function belSplit(text) {
  const s = String(text || "")
  const out = []
  let start = 0
  const push = (end) => {
    const raw = s.slice(start, end)
    const lead = raw.length - raw.trimStart().length
    const t = raw.trim()
    if (t) out.push({ text: t, start: start + lead })
    start = end
  }
  for (let i = 0; i < s.length; i++) {
    const c = s[i]
    if (c === "\n" && s[i + 1] === "\n") { push(i); continue }
    if (c !== "." && c !== "!" && c !== "?" && c !== ";" && c !== ":") continue
    if (c === ":" || c === ";") {
      if (s[i + 1] === "\n") push(i + 1)
      continue
    }
    const next = s.slice(i + 1).match(/^["»“”)\]]*(\s+)(\S)/)
    if (!next) { if (i === s.length - 1 || /^\s*$/.test(s.slice(i + 1))) push(i + 1); continue }
    const after = next[2]
    if (c === ".") {
      const word = (s.slice(Math.max(0, i - 12), i).match(/([\p{L}\d]+)$/u) || ["", ""])[1]
      if (BEL_ABBREV.has(word.toLowerCase())) continue
      if (/^\d+$/.test(word)) continue          // »15. März«, »1. Quartal«
      if (!/[\p{Lu}\d"»“[(]/u.test(after)) continue
    }
    push(i + 1 + next[0].length - next[1].length - 1)
  }
  push(s.length)
  return out
}

/** The answer's sentences that could be statements: not too short, no question, no courtesy. */
function belSentences(markdown) {
  return belSplit(belPlain(markdown))
    .map((one) => one.text.replace(/\s+/g, " ").trim())
    .filter((t) => t.length >= 12 && t.length <= BEL_SENTENCE_MAX && !/\?\s*["»“)]*$/.test(t) && !BEL_COURTESY.test(t))
    .filter((t) => /[\p{L}]{3}/u.test(t))
    // a lead-in to what follows (»Was bericht.docx sagt (drei Sätze):«) states nothing itself (Beta 262)
    // (»…stimmen mit Seite 2 des Berichts überein:«: where it stands is no figure, Beta 318)
    .filter((t) => !(/:\s*["»“)*_]*$/.test(t) && !belFacts(t.replace(/(?:\bS\.|\b(?:Seiten?|Folien?|Zeilen?|Kapitel|Abschnitt|Punkt))\s*\d+(?:\s*(?:[–-]|und|bis)\s*\d+)?/giu, " ")).length))
    // a list of file names (»Prüfbericht 21.12.2026.md bericht (geprüft).docx …«) states nothing (Beta 264)
    .filter((t) => {
      const files = (t.match(/[^\s]*\.(?:pdf|docx?|xlsx?|xlsm|pptx?|md|csv|txt|json)\b/gi) || []).length
      if (files < 2) return true
      const words = (t.replace(/[^\s]*\.(?:pdf|docx?|xlsx?|xlsm|pptx?|md|csv|txt|json)\b|\([^)]*\)/gi, " ").match(/\p{L}{2,}/gu) || []).length
      return words > files * 2
    })
    .slice(0, BEL_MAX_SENTENCES)
}

// ---------- the citation form ----------
// »[Quelle: quartalsbericht.pdf, S. 2]« right after each statement (operator 2026-12-28, after the first
// Brain Agent; SOURCES_NOTE asks for it). The chat view draws it as a small number (setup/ui/chatmd.js
// reads the same form; also without »Quelle:« when a file is named, as Canto writes it, and with a link
// behind it). No quote is asked for: that words stand in a source does not say that it backs the
// statement (operator) – only »Gründlich prüfen« judges that. Here the place is looked for, to show it.
const BEL_CITE = /[`*_]{0,3}\[(?:Quelle:[ \t]*|(?=[^\[\]\n"„“»]{1,160}\.(?:pdf|docx?|xlsx?|xlsm|pptx?|md|csv|txt|msg|eml|html?)\b[^\[\]\n"„“»]{0,80}(?:[—–-]\s*["„“»]|\](?!\())))((?:[^\[\]\n]|\[\[[A-Z_]+_\d+\]\]|\[[^\[\]\n]{0,40}\]){1,1500})\](?:\(((?:[^()\n]|\([^()\n]*\))*)\))?[`*_]{0,3}/giu
const BEL_CITE_TOKEN = /\s*⟦\d+⟧/gu
const BEL_CITE_FILE_NAME = /^(.*?\.(?:pdf|docx?|xlsx?|xlsm|pptx?|md|csv|txt|msg|eml|html?|json|xml|rtf|tiff?|png|jpe?g))(?=$|[\s,;:)])[\s,;:]*(.*)$/iu

/** Several sources in one citation (»[Quelle: A, https://a; ebenso B, https://b]«, Beta 317): one body each.
 *  A part that names no file or address of its own belongs to the one before. As in setup/ui/chatmd.js. */
function belCitationSplit(body, link) {
  const all = String(body || "")
  if (link || /["„“”»«]/.test(all)) return [all]
  const own = (t) => /https?:\/\//i.test(t) || BEL_CITE_FILE_NAME.test(t.trim())
  const out = []
  for (const part of all.replace(/(https?:\/\/[^\s<>;]+?)[,;]?\s+(?:(?:und|sowie)\s+)?(?=[^\n]*https?:\/\/)/giu, "$1; ").split(/;\s+/)) {
    if (out.length && !(own(part) && own(out[out.length - 1]))) out[out.length - 1] += "; " + part
    else out.push(out.length ? part.replace(/^\s*(?:ebenso|sowie|und|auch|siehe auch|vgl\.)\s+(?:Quelle:\s*)?|^\s*Quelle:\s*/iu, "") : part)
  }
  return out
}

/** A name without the marks around it; one that belongs inside stays (»Donau, Infobox „Länge“«). The same in chatmd.js. */
function belUnquote(name) {
  const t = String(name).replace(/^`+|`+$/g, ""), q = /^["„»]+([^"„“»«]*)["“«]*$/.exec(t) || /^([^"„“»«]*)["“«]+$/.exec(t)
  return q ? q[1] : t
}

/** The inside of a citation: {name, ort, adresse, zitat} – name and place as written, quote without its marks. */
function belCitationParts(body) {
  let head = String(body || "").trim(), zitat = ""
  const q = /^(.*?)\s*(?:[—–-]+|:)\s*[*_]{0,2}["„“”»«‚‘](.+)["“”»«‘’][*_]{0,2}[.\s]*$/su.exec(head)
  if (q) { head = q[1].trim(); zitat = q[2].trim() }
  let adresse = ""
  head = head.replace(/<?(https?:\/\/[^\s<>"„“”»«]+)>?/iu, (_, u) => { adresse = u.replace(/[),.;:]+$/, ""); return " " }).replace(/\]\(\s*\)|[\[\]]/g, " ").replace(/\(\s*\)/g, " ")
    .replace(/\s+/g, " ").replace(/^[\s,;:–—-]+|[\s,;:–—-]+$/g, "")
  const file = adresse ? null : BEL_CITE_FILE_NAME.exec(head)
  return { name: belUnquote(file ? file[1] : head), ort: file ? file[2].replace(/^[\s–—-]+/, "") : "", adresse, zitat }
}

// what the app itself told the model is no source (»[Quelle: Systemhinweis zu den Ordnerfreigaben]«, win-test Beta 319)
const BEL_OWN_WORDS = /^(?:System(?:hinweis|text|nachricht|prompt|anweisung)|Hinweis (?:von|des) Brain[ -]Agent|Brain[ -]Agent$)/iu
/** The citations of an answer taken out: {text (⟦n⟧ in their place, before the sentence's full stop), list}. */
function belCitations(markdown) {
  const list = []
  let text = String(markdown || "").replace(/\r\n?/g, "\n").replace(BEL_CITE, (_, all, link) => belCitationSplit(all, link).map((body) => {
    const one = belCitationParts(body)
    if (BEL_OWN_WORDS.test(one.name)) return ""
    if (!one.adresse && /^https?:/i.test(link || "")) one.adresse = link.trim()
    // »ebd.«: the source named before
    if (/^(?:ebd|ebenda|a\.\s?a\.\s?o)\b/iu.test(one.name) && list.length) {
      const last = list[list.length - 1]
      const ort = one.name.replace(/^(?:ebd\.?|ebenda|a\.\s?a\.\s?o\.?)[\s,;:]*/iu, "")
      list.push({ ...one, name: last.name, ort: ort || one.ort || (one.zitat ? "" : last.ort), adresse: one.adresse || last.adresse })
    } else list.push(one)
    return "⟦" + (list.length - 1) + "⟧"
  }).join(""))
  if (!list.length) return { text: String(markdown || ""), list }
  // on a line of its own under the statement (never pulled into a table's row)
  text = text.replace(/^(?![ \t]*\|)([^\n]*[^\s\n][^\n]*)\n{1,2}[ \t]*(?:>[ \t]*|[-*+][ \t]+)?((?:⟦\d+⟧[ \t.]*)+)(?=\n|$)/gmu, "$1 $2")
  // »Satz. ⟦0⟧« → »Satz ⟦0⟧.«: it belongs to the sentence before
  text = text.replace(/([.!?])((?:[ \t]*⟦\d+⟧)+)[.]?/gu, "$2$1")
  // a list's item ends with its citation, also without a full stop
  text = text.replace(/(⟦\d+⟧[ \t.*_]*)\n(?!\n|[ \t]*\|)/gu, "$1\n\n")
  return { text, list }
}

/** The statements of a text with their citations: [{text (clean), mit (with »(name, place)«), zitate}]. */
function belStatements(markdown) {
  const { text, list } = belCitations(markdown)
  if (!list.length) return belSentences(markdown).map((one) => ({ text: one, mit: one, zitate: [] }))
  const out = []
  for (const one of belSentences(text)) {
    // `teil`: the words this citation stands behind (»Alpha 3 Jahre [..], Beta 6 Jahre [..]«)
    let zitate = [], from = 0, teil = ""
    for (const m of one.matchAll(/⟦(\d+)⟧/gu)) {
      const words = one.slice(from, m.index).replace(/⟦\d+⟧/gu, "").replace(/^[\s,;–.]+/u, "").trim()
      if (/\p{L}{3}|\d/u.test(words)) teil = words
      from = m.index + m[0].length
      if (list[+m[1]]) zitate.push({ ...list[+m[1]], teil })
    }
    // several sources behind the same words (a row with a value of each): each holds only its share
    zitate = zitate.map((z) => { const n = zitate.filter((x) => x.teil === z.teil).length; return n > 1 ? { ...z, anteil: 1 / (n + 1) } : z })
    const clean = one.replace(BEL_CITE_TOKEN, "").replace(/(?:\s*–)+\s*(?=\.?$)/u, "").replace(/\s+([.,;:!?])/g, "$1").trim()
    // a table's row »s. o.«: the citation of the row above
    if (!zitate.length && /–\s*(?:s\.\s?o\.|siehe oben)\.*$/iu.test(clean) && out.length) zitate = out[out.length - 1].zitate
    // a sentence of citations only belongs to the one before
    if (!/\p{L}{3}/u.test(clean)) { if (out.length) out[out.length - 1].zitate = [...out[out.length - 1].zitate, ...zitate]; continue }
    const names = [...new Set(zitate.map((z) => [z.name, z.adresse, z.ort].filter(Boolean).join(", ")).filter(Boolean))]
    out.push({ text: clean, mit: names.length ? clean.replace(/([.!?]*)$/u, " (" + names.join("; ") + ")$1") : clean, zitate })
  }
  return out
}

/** A text to look quotes up in: lower case, without marks, line numbers and hyphenation, with the way back. */
function belLookup(text) {
  const src = String(text || "").replace(/^Read file [^\n]*\n/, (m) => " ".repeat(m.length)).replace(BEL_LINE_NO, (m, a) => a + " ".repeat(m.length - a.length)).replace(BEL_PAGE_INLINE, (m) => " ".repeat(m.length))
  const out = [], at = []
  for (let i = 0; i < src.length; i++) {
    let c = src[i]
    if (/[­​„“”"»«‚‘’'`*_#>\\]/u.test(c)) continue
    if (/[‐‑‒–—−]/u.test(c)) c = "-"
    if (c === "-") {
      // a word a line's end cut: »Vor-« / »jahr«
      const cut = /^-[ \t]*\r?\n\s*(?=\p{Ll})/u.exec("-" + src.slice(i + 1, i + 40))
      if (cut) { i += cut[0].length - 1; continue }
    }
    if (/[\s|\f]/u.test(c)) { if (out.length && out[out.length - 1] !== " ") { out.push(" "); at.push(i) } continue }
    for (const x of c.normalize("NFKC").toLowerCase()) { out.push(x); at.push(i) }
  }
  return { text: out.join(""), at }
}
const belQuoteNorm = (text) => belLookup(text).text.trim().replace(/[\s.,;:!?]+$/u, "")

/** Where a quote stands in a source: {start, art: "woertlich" | "fast"} or null. »…« leaves words out. */
function belFindQuote(zitat, source) {
  const look = source.look || (source.look = belLookup(source.text))
  const parts = String(zitat || "").split(/\s*(?:\[\s*(?:…|\.{3})\s*\]|\(\s*(?:…|\.{3})\s*\)|…|\.{3}|["“”«»]\s*(?:und|sowie|[;,/])\s*["„“”»«])\s*/u).map(belQuoteNorm).filter((p) => p.length > 1)
  if (!parts.length) return null
  let from = 0, start = -1
  for (const p of parts) {
    const i = look.text.indexOf(p, from)
    if (i < 0) { start = -2; break }
    if (start < 0) start = i
    from = i + p.length
  }
  if (start >= 0) return { start: look.at[start], art: "woertlich" }
  // cells of a row, a letter changed: every figure and nearly every word in one short stretch
  const words = belQuoteNorm(zitat).split(/[^\p{L}\d.,%-]+/u).map((w) => w.replace(/^[.,-]+|[.,-]+$/g, "")).filter(Boolean)
  if (words.length < 3) return null
  const reach = Math.max(80, belQuoteNorm(zitat).length * 2)
  const rare = words.slice().sort((a, b) => (/\d/.test(b) - /\d/.test(a)) || b.length - a.length)[0]
  for (let i = look.text.indexOf(rare), n = 0; i >= 0 && n < 60; i = look.text.indexOf(rare, i + 1), n++) {
    const begin = Math.max(0, i - reach)
    const part = " " + look.text.slice(begin, i + reach).split(/[^\p{L}\d.,%-]+/u).map((w) => w.replace(/^[.,-]+|[.,-]+$/g, "")).join(" ") + " "
    const hit = words.filter((w) => part.includes(" " + w + " "))
    if (words.every((w) => !/\d/.test(w) || hit.includes(w)) && hit.length >= words.length * 0.9) return { start: look.at[i], art: "fast" }
  }
  return null
}

/** The part of a source a citation names (»S. 2«, »Abschnitt Laufzeit«, »§ 3«): {text, start}, or null. */
function belNamedPart(ort, text) {
  const page = /(?:^|\s)(?:S\.|Seiten?|Folie|p\.|page)\s*(\d{1,4})/iu.exec(ort || "")
  if (page && text.includes("\f")) {
    const parts = text.split("\f"), n = +page[1]
    if (n >= 1 && n <= parts.length) return { text: parts[n - 1], start: parts.slice(0, n - 1).join("\f").length + (n > 1 ? 1 : 0) }
  }
  const word = String(ort || "").replace(/(?:^|\s)(?:S\.|Seiten?|Zeilen?|Folie)\s*\d[\d–-]*/giu, " ").replace(/^[\s,;]*(?:Abschnitt|Kapitel|Blatt|Punkt|Tabelle|Zeile)\s+/iu, "").replace(/[„“”"»«]/g, "").replace(/^[\s,;]+|[\s,;]+$/g, "")
  if (word.length < 3) return null
  // a heading or the start of a line
  const at = new RegExp("(?:^|\\n)[ \\t]*(?:\\d{1,7}[ \\t]*[:|→\\t][ \\t]?)?[#*\\s]*(?:[\\d.]+\\s+)?" + word.replace(/[.*+?^${}()|[\]\\]/g, "\\$&").replace(/\s+/g, "\\s+"), "iu").exec(text)
  if (!at) return null
  return { text: text.slice(at.index, at.index + 1500), start: at.index }
}

/**
 * The sentence of a source that fits what a citation stands behind: {text, start} – or null when none
 * clearly does. Shown as »Passende Stelle«, never as a proof. First in the part the citation names.
 */
function belFindPlace(teil, ort, source, share = 0.5, address = "", sheet = false) {
  // what `excel.py --analyse` worked out (sums, groups) does not stand in the workbook: only the rows it
  // copied from there are a place (»5 Zeilen · Summe …« was shown as one, both VMs, Beta 318)
  const worked = belAnalysisRows(source)
  const facts = belFacts(teil), words = new Set(belWords(teil))
  // a row or printed line that carries the figures as a table does (»1.200 Tsd. €« – 1200 under
  // »Tsd. €«, »48 %« – 0,48) and a word of the statement (a sheet, Beta 317)
  const row = (part) => {
    if (!facts.length) return null
    const pool = source.pool || (source.pool = belFactPool([source]))
    let at = 0, best = null, most = 0
    for (const line of part.text.split("\n")) {
      const start = part.start + at
      at += line.length + 1
      if (line.length > 400 || !/\d/.test(line)) continue
      // of a sheet only a line with cells: a program's own words (»ok: 240 Zeilen ausgewertet«) are none
      if (sheet && !/\|[^|]*\||\t|;[^;]*;|^\s*[[(].*,.*[\])]\s*,?\s*$|\S {2,}\S.* {2,}\S/.test(line)) continue
      const have = belFacts(line), near = belWords(line)
      const same = facts.filter((f) => belPlaceFact(f, have) || (f.kind === "zahl" && have.some((b) => b.kind === "zahl" && !belSameNumber(f, b) && belPoolNumber(f, b, pool)))).length
      const shared = [...words].filter((w) => near.includes(w)).length
      if (!shared || same < Math.max(1, facts.length * share) || same * 2 + shared <= most) continue
      most = same * 2 + shared
      best = { text: belPassageText(line).replace(/^\s*\d{1,7}\s*[:→\t]\s?/, "").replace(/^[\s|]+|[\s|]+$/g, "").replace(/\s*\|[\s|]*/g, " – "), start }
    }
    return best
  }
  const fits = (part) => worked !== null || sheet ? row(part) : sentence(part) || row(part)
  // the best sentence; when its figures are only near (»2811« – »gut 2810«, Beta 322) another one that holds
  // every figure exactly, else none
  const sentence = (part) => {
    const find = (n) => belCandidates(teil, [{ id: "q", text: part.text }], n)
    const first = find(1)[0], got = first ? passage(part, first, belPlaceFact, share) : null
    if (got || !first || !facts.length || !passage(part, first, belGuardOne, share)) return got
    for (const c of find(6)) { const other = passage(part, c, belPlaceFact, 1); if (other) return other }
    return null
  }
  const passage = (part, c, same1, share) => {
    let q = belQuote(teil, part.text, { text: c.raw, start: c.start })
    if (!q || !q.text) return null
    // a table: its row that fits best, not the whole of it
    if (/\|[\s|]*-{3}|\|.*\|.*\|.*\|/.test(q.text)) {
      let at = 0, best = null, most = 0
      for (const line of c.raw.split("\n")) {
        const have = belFacts(line), near = belWords(line)
        const n = facts.filter((f) => same1(f, have)).length * 2 + [...words].filter((w) => near.includes(w)).length
        if (n > most) { most = n; best = { text: belPassageText(line), start: c.start + at } }
        at += line.length + 1
      }
      if (!best) return null
      q = { start: best.start, text: best.text.replace(/^[\s|]+|[\s|]+$/g, "").replace(/\s*\|[\s|]*/g, " – ") }
    }
    // begun inside a word (a very long paragraph is cut to a window): from the next word on
    if (/[\p{L}\d]/u.test(source.text[part.start + q.start - 1] || "") && /^[\p{L}\d]/u.test(q.text)) q = { ...q, text: "… " + q.text.replace(/^\S+\s+/, "") }
    let text = belShort(address ? belWebText(q.text) || q.text : q.text, facts, words)
    // a web page's text begun after a link or picture, inside its sentence
    if (address && /^\p{Ll}/u.test(text)) text = "… " + text
    const have = belFacts(text), same = facts.filter((f) => same1(f, have)).length
    const near = belWords(text), shared = [...words].filter((w) => near.includes(w)).length
    // figures: most of them in this one sentence, and a word besides; without figures half the words
    const good = facts.length ? same >= Math.max(1, facts.length * share) && (shared >= 1 || same >= 2) : shared >= Math.max(2, words.size * 0.5)
    return good ? { text, start: part.start + q.start } : null
  }
  // one page of several in a search's result: from its address on
  if (address) {
    const at = source.text.toLowerCase().indexOf(address)
    if (at >= 0 && (source.text.match(/https?:\/\//g) || []).length > 3) {
      const rest = source.text.slice(at + address.length), next = /\n#{1,4} \[[^\n]*\]\(https?:|\n[^\n]{0,40}(?:URL|Link|Source|Quelle)?:?\s*<?https?:\/\/[^\s)>\]]+[)>\]]?[ \t]*(?=\n)/i.exec(rest)
      return fits({ text: rest.slice(0, Math.min(6000, next ? next.index : 6000)), start: at + address.length })
    }
  }
  const whole = worked !== null ? worked : source.text
  const named = belNamedPart(ort, whole)
  return (named && fits(named)) || fits({ text: whole, start: 0 })
}

const BEL_SHEET = /\.(?:xlsx|xlsm|csv|tsv)$|\.werte\.[0-9a-f]{8}(?:\.md)?$/i
/** The text of an analysis with everything but the rows copied from the workbook blanked (places stay), or
 *  null when the source is none. */
function belAnalysisRows(source) {
  const text = source.text
  if (!/(?:^|\n)[^\n#]{0,12}# Analyse [^\n]+\.(?:xlsx|xlsm|csv|tsv)\s*(?:\n|$)/i.test(text.slice(0, 800))) return null
  let raw = false
  return text.split("\n").map((line) => {
    if (/^[^\n#|]{0,12}#{1,3} /.test(line)) raw = /## (?:Die zehn größten|.*, einzeln \(\d+\)|.*: \d+ von \d+ Zeilen)/.test(line)
    return raw && line.includes("|") ? line : " ".repeat(line.length)
  }).join("\n")
}
const belGuardOne = (a, have) => a.kind === "zeit" ? have.some((b) => b.kind === "zeit" && b.hour === a.hour && b.minute === a.minute)
  : a.kind === "datum" ? have.some((b) => b.kind === "datum" && belSameDate(a, b)) : have.some((b) => b.kind === "zahl" && belSameNumber(a, b))

/** A fact of the statement in the place shown beside it: a figure only the same or rounded, never the next one
 *  (belSameNumber takes the last digit ±1: »6 Monate« would get a sentence with »5 Monate«). */
const belPlaceFact = (a, have) => a.kind !== "zahl" ? belGuardOne(a, have) : have.some((b) => {
  if (b.kind !== "zahl" || !belSameNumber(a, b)) return false
  const step = (n) => Math.pow(10, -(n.decimals || 0)) * (n.scale === "mrd" ? 1e9 : n.scale === "mio" ? 1e6 : n.scale === "tsd" ? 1e3 : 1)
  // rounded: at most half a last digit and 2 % (»48 %« – 48,3 %, not »2 Tage« – »Schritt 2.3«)
  const off = Math.abs(Math.abs(a.value) - Math.abs(b.value))
  return off <= 1e-9 || off <= Math.max(step(a), step(b)) / 2 * (1 + 1e-9) && off <= Math.abs(a.value) * 0.02
})

/**
 * One citation held against what the chat read: {name, ort, adresse, stand, text?, …place}. stand:
 * »gelesen«, »ungelesen« (the source was never read), »offen« (cannot be told: read in an earlier round,
 * or no file or address named). text: the source's own words that fit, where the app finds them.
 */
function belCheckCitation(z, sources, known) {
  const out = { name: z.name, ...(z.ort ? { ort: z.ort } : {}), ...(z.adresse ? { adresse: z.adresse } : {}), teil: z.teil || "" }
  const base = (f) => String(f || "").replace(/\\/g, "/").split("/").pop().toLowerCase().replace(/(\.[0-9a-f]{8})?\.md$/, "").replace(/\.[a-z0-9]{1,5}$/, "")
  const address = z.adresse.replace(/^https?:\/\/(?:www\.)?/i, "").replace(/#.*$/, "").replace(/\/+$/, "").toLowerCase()
  const isFile = !address && BEL_CITE_FILE_NAME.test(z.name)
  const texts = (sources || []).filter((s) => !s.media && typeof s.text === "string" && s.text)
  const named = texts.filter((s) => isFile ? [s.name, s.path, s.origin].some((f) => f && base(f) === base(z.name))
    : address ? [s.name, s.path, s.query, s.text].some((f) => f && String(f).toLowerCase().includes(address)) : false)
  // the report of »Gründlich prüfen« or a checked copy: made by the app itself, never »not read« (mac-test, Beta 319)
  if (isFile && !named.length && belOwnProduct(z.name)) return { ...out, stand: "offen" }
  if (isFile && !named.length && belCiteStatus("(" + z.name + ")", known) === "ungelesen") return { ...out, stand: "ungelesen" }
  if (address && !named.length && texts.length && !(sources || []).some((s) => s.earlier)) return { ...out, stand: "ungelesen" }
  for (const s of named) {
    const quoted = z.zitat ? belFindQuote(z.zitat, s) : null
    const hit = quoted ? { text: z.zitat, start: quoted.start } : z.teil ? belFindPlace(z.teil, z.ort, s, z.anteil, address, [z.name, s.name, s.origin, s.path].some((f) => BEL_SHEET.test(f || ""))) : null
    if (hit) return { ...out, stand: "gelesen", text: hit.text, ...(s.path ? { path: s.path, ...(s.origin ? { origin: s.origin } : {}) } : {}), ...belPlaceOf(s.text, hit.start) }
  }
  const at = named.find((s) => s.path)
  return { ...out, stand: named.length ? "gelesen" : "offen", ...(at ? { path: at.path, ...(at.origin ? { origin: at.origin } : {}) } : {}) }
}

/** At most ~400 characters of a long passage: the stretch that carries most of the statement's figures and
 *  words, cut at words, »…« where something is left out (cut after 400 the figure was missing, Beta 320). */
function belShort(text, facts, words, max = 380) {
  text = String(text || "")
  if (text.length <= 400) return text
  const starts = [0, ...[...text.matchAll(/[.;!?]\s+(?=\S)/g)].map((m) => m.index + m[0].length)]
  for (let i = 60; i < text.length; i += 60) { const sp = text.indexOf(" ", i); if (sp > 0) starts.push(sp + 1) }
  let best = null, most = -1
  for (const from of [...new Set(starts)].sort((a, b) => a - b)) {
    let to = Math.min(text.length, from + max)
    if (to < text.length) { const sp = text.lastIndexOf(" ", to); if (sp > from) to = sp }
    const part = text.slice(from, to), have = belFacts(part), near = belWords(part)
    const clean = from === 0 || /[.;!?]\s+$/.test(text.slice(Math.max(0, from - 4), from))
    const n = facts.filter((f) => belGuardOne(f, have)).length * 10 + [...words].filter((w) => near.includes(w)).length + (clean ? 0.5 : 0)
    if (n > most) { most = n; best = [from, to] }
  }
  return (best[0] > 0 ? "… " : "") + text.slice(best[0], best[1]).trim() + (best[1] < text.length ? " …" : "")
}

/** A web page's Markdown as plain words for the card: no addresses, marks, footnote numbers or tags. */
function belWebText(text) {
  return String(text || "").replace(/(^|\n)[ \t]*Line \d+:[ \t]*/g, "$1").replace(/<sup[^>]*>.*?<\/sup>/gis, "")
    // the rest of a link cut off at either end
    .replace(/^[^\s\[(]*(?:\s?"[^"\n]*")\)\s*/, "").replace(/!?\[([^\[\]\n]*)\]\([^)\n]*$/, "$1").replace(/!\[[^\]\n]*\]\([^()\n]*(?:\([^()\n]*\)[^()\n]*)*\)/g, "")
    .replace(/\[((?:[^\[\]\n]|\[[^\[\]\n]*\])*)\]\([^()\n]*(?:\([^()\n]*\)[^()\n]*)*\)/g, "$1").replace(/<\/?[a-z][^<>]*>/gi, "")
    .replace(/<?https?:\/\/[^\s<>)\]]+>?/gi, "").replace(/(\*\*|__|`)/g, "").replace(/(^|\s)[*_](?=\S)|(?<=\S)[*_](?=[\s.,;:)]|$)/g, "$1")
    .replace(/\\?\[\d{1,3}\\?\]/g, "").replace(/\\([[\]()*_#.!>|~`-])/g, "$1").replace(/[ \t]+/g, " ").replace(/ +([.,;:])/g, "$1").trim()
}

/** The page, line and heading of a place in a source. */
function belPlaceOf(src, start) {
  const before = src.slice(0, start)
  const lineStart = before.lastIndexOf("\n") + 1
  const prefix = src.slice(lineStart, lineStart + 12).match(/^\s*(\d{1,7})\s*(?:[:|→\t])/)
  const out = { line: prefix ? Number(prefix[1]) : before.split("\n").length }
  if (src.includes("\f")) out.page = before.split("\f").length
  else {
    const pageMark = [...before.matchAll(/(?:^|\n)\s*(?:<!--\s*)?(?:Seite|Page)\s+(\d+)\b/gi)].pop()
    if (pageMark) out.page = Number(pageMark[1])
  }
  const heading = [...before.matchAll(/(?:^|\n)\s*(?:\d{1,7}\s*[:|→\t]\s?)?##\s+([^\n]+)/g)].pop()
  if (heading) out.sheet = heading[1].trim().slice(0, 80)
  return out
}

/** A sentence that only points to what »Gründlich prüfen« made (»Details stehen im Prüfbericht 28.12.2026.md«,
 *  »bericht (geprüft).pdf – kommentierte Kopie, 0 Befunde«): the app's own files, no unread source (Beta 317). */
function belOwnProduct(text) {
  const own = /Prüfbericht \d[^\n"“«»*`\])]{0,60}?\.(?:md|docx|pdf)|[^\n"“„«»*`(]{0,120}\((?:geprüft|korrigiert)\)(?: \(\d+\))?\.(?:docx|pdf|pptx|xlsx|md)/giu
  const t = String(text || "")
  if (!own.test(t)) return false
  // a figure beside it is a statement of its own; how many findings there are is not
  return !belFacts(t.replace(own, " ")).some((f) => f.kind !== "zahl" || f.unit || f.scale || f.decimals || Math.abs(f.value) > 200)
}

/** The statement's status from its citations: a source never read shows, else »zitiert«. */
const belCitedStatus = (checked) => checked.some((z) => z.stand === "ungelesen") ? "ungelesen" : "zitiert"

// ---------- figures, dates, units ----------

const BEL_MONTHS = { januar: 1, jan: 1, jänner: 1, februar: 2, feb: 2, märz: 3, maerz: 3, mär: 3, april: 4, apr: 4, mai: 5, juni: 6, jun: 6,
  juli: 7, jul: 7, august: 8, aug: 8, september: 9, sep: 9, sept: 9, oktober: 10, okt: 10, november: 11, nov: 11, dezember: 12, dez: 12 }
const BEL_SCALE = [
  [/^(mrd\.?|milliarden?|bn)$/i, 1e9, "mrd"],
  [/^(mio\.?|millionen?|mn)$/i, 1e6, "mio"],
  [/^(tsd\.?|tausend|k)$/i, 1e3, "tsd"],
]
const BEL_UNIT = [
  [/^(%|prozent)$/i, "%"],
  [/^(pp\.?|prozentpunkte?n?)$/i, "pp"],
  [/^(bp|basispunkte?n?)$/i, "bp"],
  [/^(€|eur|euro)$/i, "eur"],
  [/^(\$|usd|dollar)$/i, "usd"],
  [/^(chf|franken)$/i, "chf"],
]

/** A German or English number as written → {value, decimals} or null. */
function belNumber(raw) {
  let t = String(raw).replace(/[\s  ']/g, "")
  if (!/\d/.test(t)) return null
  let decimals = 0
  if (/^\d{1,3}(\.\d{3})+(,\d+)?$/.test(t)) { decimals = (t.split(",")[1] || "").length; t = t.replace(/\./g, "").replace(",", ".") }
  else if (/^\d{1,3}(,\d{3})+(\.\d+)?$/.test(t)) { decimals = (t.split(".")[1] || "").length; t = t.replace(/,/g, "") }
  else if (/^\d+,\d+$/.test(t)) { decimals = t.split(",")[1].length; t = t.replace(",", ".") }
  else if (/^\d+\.\d+$/.test(t)) { decimals = t.split(".")[1].length }
  else if (!/^\d+$/.test(t)) return null
  const value = Number(t)
  return Number.isFinite(value) ? { value, decimals } : null
}

/**
 * Figures and dates of a text: [{kind: "zahl", value (scaled), decimals, scale, unit, year?} |
 * {kind: "datum", day?, month?, year?}]. Placeholders ([[X_1]]) are no figures.
 */
// »(quartalsbericht.pdf, S. 2)«, »(bericht.docx, Abschnitt Ergebnis, Absatz 3)«, »(S. 2)«, »(planung.xlsx, Blatt Plan, B7)«
const BEL_CITATION = /\((?=[^()\n]{0,200}\))(?=[^()\n]*(?:\.(?:pdf|docx?|xlsx?|xlsm|pptx?|md|csv|txt|msg|eml|html?)\b|\b(?:S\.|Seite|Seiten|Zeile|Zelle|Blatt|Folie|Abschnitt|Absatz|Tabelle|Spalte)\s*[\dA-Z]))[^()\n]*\)/giu

// Where a sentence names its origin (the quick check since Beta 266, operator 22.12.2026: whether it
// cites, not whether the source backs it – that is »Gründlich prüfen«): a place in brackets
// (BEL_CITATION), a link or address, a file name, or »laut …« / »Quelle: …« / »gemäß …«.
const BEL_CITE_WORDS = /(?:^|[\s(„»"])(?:laut|lt\.|gemäß|gem\.|zufolge|quelle:|quellen:|siehe|vgl\.|nach angaben (?:von|der|des))\s/iu
const BEL_CITE_ADDRESS = /\]\(\s*<?(?:https?:|file:|\/|[a-z]:[\\/])|https?:\/\/\S+|(?:^|[\s(])(?:www\.)?[a-z0-9-]+(?:\.[a-z0-9-]+)*\.(?:at|de|ch|com|org|net|eu|io|in|gv\.at|info|gov)(?:\/\S*)?(?=[\s),.;:]|$)/iu
const BEL_CITE_FILE = /(?:^|[\s(„»"'`\/\\])([^\s()„»"'`\/\\]{1,120}\.(?:pdf|docx?|xlsx?|xlsm|pptx?|md|csv|txt|msg|eml|html?|json))(?=$|[\s),.;:«“"'`])/giu

/** The citation of a sentence: {cited, files: [file names it names]} – none: cited false. */
function belCitation(sentence) {
  const text = String(sentence || "")
  const files = [...text.matchAll(BEL_CITE_FILE)].map((m) => m[1])
  const place = new RegExp(BEL_CITATION.source, "iu").test(text)
  const cited = place || files.length > 0 || BEL_CITE_ADDRESS.test(text) || BEL_CITE_WORDS.test(text)
  return { cited, files }
}

/** The quick check of one claim: »zitiert« (names its origin, and a file it names was read in the
 *  chat), »ungelesen« (names a file the chat never read), »ohne« (no origin at all). */
const BEL_COMMAND_OUT = /(?:(?:^|\s)(?:-o|-O|--out|--output|-OutFile)(?:\s+|=)|(?:^|[^\d&>=-])\d?>{1,2}\s*)(?:"([^"\n]{1,400})"|'([^'\n]{1,400})'|([^\s"';&|<>()]{1,400}))/gi
/** Whether a stored call came back with something, and not with a failure. */
function belPrinted(p) {
  const s = p.state || {}
  if (s.status === "error") return false
  let text = ""
  try { text = [s.output, s.content, s.result, p.output, p.result].map((x) => typeof x === "string" ? x : x ? JSON.stringify(x) : "").join("\n") } catch {}
  return Boolean(text.trim()) && !/Traceback \(most recent|FileNotFoundError|No such file or directory|Cannot find path|ModuleNotFoundError/i.test(text)
}

/** The files the chat read at any time (stored messages: tool parts with a path) – a claim naming one
 *  of them names its origin, also when the model answered from what it read rounds before and
 *  opencode had cleared the old tool output (mac/win-test, Beta 270). */
function belChatFiles(stored) {
  const out = new Set(), scripts = new Map()
  for (const m of Array.isArray(stored) ? stored : []) {
    const parts = m && (Array.isArray(m.content) ? m.content : Array.isArray(m.parts) ? m.parts : [])
    for (const p of parts || []) {
      if (!p || typeof p !== "object") continue
      const input = (p.state && p.state.input) || p.input || {}
      const target = ["filePath", "file_path", "path"].map((k) => input[k]).find((v) => typeof v === "string")
      if (target && typeof input.content === "string") scripts.set(target.replace(/\\/g, "/").split("/").pop(), input.content)
      // what a command read and printed: `python -c "…load_workbook('plan.xlsx')…"`, or a script the chat
      // wrote before (»Quelle nicht gelesen« for a workbook read with openpyxl, win-test, Beta 317)
      if (typeof input.command === "string" && BEL_COMMAND_READS.test(input.command) && belPrinted(p)) {
        for (const f of belCommandDocs(input.command)) out.add(f)
        for (const [name, text] of scripts) if (input.command.includes(name)) for (const f of belCommandDocs(text)) out.add(f)
      }
      for (const k of ["filePath", "path", "file"]) if (typeof input[k] === "string" && input[k]) out.add(input[k])
      // what a command of the chat wrote (`curl -o x.html`, `> x.csv`): the chat's own, a link to it is no unread source (win-test, Beta 295)
      if (typeof input.command === "string") for (const m of input.command.matchAll(BEL_COMMAND_OUT)) out.add(m[1] || m[2] || m[3])
    }
  }
  return [...out]
}

/** The sessions of the helpers a chat started (Rechercheure, experts): what they read counts as read in
 *  the chat – 29 claims of a deep research were »Quelle nicht gelesen« (mac-test, Beta 293). */
function belHelperSessions(stored) {
  const out = new Set()
  for (const m of Array.isArray(stored) ? stored : []) {
    const parts = m && (Array.isArray(m.content) ? m.content : Array.isArray(m.parts) ? m.parts : [])
    for (const p of parts || []) {
      if (!p || typeof p !== "object" || !/^(task|subagent)$/i.test(String(p.tool || p.name || p.toolName || ""))) continue
      let text = ""
      try { text = JSON.stringify([p.metadata, p.state, p.output, p.result]) } catch { continue }
      for (const id of text.match(/\bses_[A-Za-z0-9]{6,}\b/g) || []) out.add(id)
    }
  }
  return [...out].slice(-12)
}

/** The reminder at the end of every content a tool brought (file, web, connector): the same words
 *  every time, so the request stays the same for the cache. The rules stand in the system
 *  text as well (SOURCES_NOTE); next to the data the models keep to them more often (Beta 267–271). */
const BEL_SOURCE_HINT = "\n\n[Brain Agent: Nenne bei jeder Aussage hieraus direkt dahinter [Quelle: <Datei>, <Stelle>], bei Webseiten [Quelle: <Titel>, <Adresse>].]"
const belNoHint = (text) => String(text || "").split(BEL_SOURCE_HINT).join("")
// what the Gremium, the Tiefenrecherche and the Prüfer keep for themselves is no source: read again, the
// reminder made the model name »gremium.json« under »Quellen« (win-test, Beta 304)
const BEL_OWN_WORK = /(^|\/)\.opencode\/work\/(tiefe|belege)\//i
function belSourceHint(input) {
  let items = []
  try { items = inhItems(input, {}, null) } catch { items = [] }
  for (const it of items) {
    if (it.art !== "inhalt" || !it.plain || !it.text || !it.text.trim() || it.text.endsWith(BEL_SOURCE_HINT)) continue
    if (BEL_MEDIA.test(it.text) || BEL_OWN_WORK.test(String(it.path || "").replace(/\\/g, "/"))) continue
    try { it.write(it.text + BEL_SOURCE_HINT) } catch {}
  }
}

function belCiteStatus(claim, sources) {
  const c = belCitation(claim)
  if (!c.cited) return "ohne"
  if (c.files.length && sources) {
    const base = (f) => String(f || "").replace(/\\/g, "/").split("/").pop().toLowerCase()
    const known = new Set()
    for (const s of sources) for (const f of [s.name, s.path, s.origin]) if (f) {
      const b = base(f)
      known.add(b)
      known.add(b.replace(/(\.[0-9a-f]{8})?\.md$/, ""))   // a text version names its original
    }
    const stem = (f) => base(f).replace(/\.[a-z0-9]{1,5}$/, "")
    const read = (f) => known.has(base(f)) || [...known].some((k) => k.replace(/\.[a-z0-9]{1,5}$/, "") === stem(f))
    if (!c.files.some(read)) {
      // a file the sentence is about, not from: »eigener Anhang: Frist.xlsx« stood in red though the mail that
      // was read names it (both VMs, Beta 306). Its name must stand in a source; »laut …« and »(…)« still cite.
      const text = String(claim || "")
      const about = (f) => {
        const name = f.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")
        if (new RegExp("(?:laut|lt\\.|gemäß|gem\\.|quellen?:|siehe|vgl\\.|steht in|aus)\\s[^.;()]{0,60}" + name, "iu").test(text)) return false
        const inside = new RegExp("\\(([^()]*)" + name + "[^()]*\\)", "iu").exec(text)
        if (inside && !/anh[aä]ng|anlagen?\b|beigefügt/iu.test(inside[1])) return false
        return (sources || []).some((s) => typeof s.text === "string" && s.text.toLowerCase().includes(f.toLowerCase()))
      }
      return c.files.every(about) ? "zitiert" : "ungelesen"
    }
  }
  return "zitiert"
}

function belFacts(text) {
  // a link's target is no figure (Beta 262: »[Termin](brain-mail:termin/<140 hex>)« in a calendar answer)
  const s = String(text || "").replace(/\[\[[A-Z_]+_\d+\]\]/g, " ").replace(/\]\(\s*<?[^()\s>]*>?\s*\)/g, "]")
    // nor are the digits of a file's name (»Tilgungsplan_120000_Euro.xlsx«, Beta 291)
    .replace(BEL_FILE_NAMES, " ")
    // digits spoken of as digits are no figures (»die Ziffern 3 und 5 sind vertauscht«, Beta 263 win)
    .replace(/\b(ziffern?|stellen?)\s+\d(?:\s*(?:,|und|&|\/)\s*\d)*(?!\d)/giu, "$1")
    // a source named in brackets is no figure of the claim (»4,35 Mio. Euro (quartalsbericht.pdf, S. 2)«,
    // SOURCES_NOTE since Beta 266): the page, line or cell says where, not what
    .replace(BEL_CITATION, " ")
  const facts = []
  const used = []
  const mark = (a, b) => used.push([a, b])
  const free = (a, b) => !used.some(([x, y]) => a < y && b > x)
  let m
  // dates: 15.03.2026, 2026-03-15, 15. März 2026, März 2026, 15. März
  // ISO, also with a time (»2031-03-11T09:00:00+01:00«, the JSON of a tool or connector – Beta 262)
  const iso = /\b(\d{4})-(\d{2})-(\d{2})(?:[T ](\d{2}):(\d{2})(?::\d{2}(?:\.\d+)?)?(?:Z|[+-]\d{2}:?\d{2})?)?(?![\d])/g
  while ((m = iso.exec(s))) {
    facts.push({ kind: "datum", year: +m[1], month: +m[2], day: +m[3] })
    if (m[4] !== undefined) facts.push({ kind: "zeit", hour: +m[4], minute: +m[5] })
    mark(m.index, m.index + m[0].length)
  }
  // times of day: 09:00, 9:30 Uhr, 14:00:00 (not a ratio inside a longer number)
  const clock = /(?<![\d:.,+-])([01]?\d|2[0-3]):([0-5]\d)(?::[0-5]\d)?(?!\d|:\d)/g
  while ((m = clock.exec(s))) {
    if (!free(m.index, m.index + m[0].length)) continue
    facts.push({ kind: "zeit", hour: +m[1], minute: +m[2] }); mark(m.index, m.index + m[0].length)
  }
  const dmy = /\b(\d{1,2})\.(\d{1,2})\.(\d{2,4})?(?!\d)/g
  while ((m = dmy.exec(s))) {
    if (!free(m.index, m.index + m[0].length)) continue
    const day = +m[1], month = +m[2]
    if (day < 1 || day > 31 || month < 1 || month > 12) continue
    const year = m[3] ? (m[3].length === 2 ? 2000 + +m[3] : +m[3]) : undefined
    facts.push({ kind: "datum", day, month, ...(year ? { year } : {}) }); mark(m.index, m.index + m[0].length)
  }
  const words = /(?:\b(\d{1,2})\.\s*)?\b(januar|jänner|februar|märz|maerz|april|mai|juni|juli|august|september|oktober|november|dezember|jan|feb|mär|apr|jun|jul|aug|sept?|okt|nov|dez)\b\.?(?:\s+(\d{4}))?/giu
  while ((m = words.exec(s))) {
    if (!free(m.index, m.index + m[0].length)) continue
    facts.push({ kind: "datum", month: BEL_MONTHS[m[2].toLowerCase()], ...(m[1] ? { day: +m[1] } : {}), ...(m[3] ? { year: +m[3] } : {}) })
    mark(m.index, m.index + m[0].length)
  }
  // figures with scale and unit: 4,35 Mio. €, 12 %, 1.250, -2 %, 100 Tsd.
  const num = /([+−-])?(\d{1,3}(?:[.,  ]\d{3})+(?:[.,]\d+)?|\d+(?:[.,]\d+)?)(?:\s*(%|[\p{L}€$]+\.?))?(?:\s*([\p{L}€$]+\.?))?/gu
  while ((m = num.exec(s))) {
    const at = m.index + (m[1] ? 1 : 0)
    if (!free(at, at + m[2].length)) continue
    // a number glued to letters (»Q1«, »S2«, »A4«) is a name, not a figure
    // (only its own digits: »Q3 2026« must not swallow the year as »3 202«)
    if (/[\p{L}_]/u.test(s[m.index - 1] || "")) { num.lastIndex = m.index + m[0].match(/^[+−-]?\d+/)[0].length; continue }
    const n = belNumber(m[2])
    if (!n) continue
    let scale = 1, scaleName = "", unit = ""
    for (const word of [m[3], m[4]]) {
      if (!word) continue
      const w = word.replace(/\.$/, "")
      const sc = BEL_SCALE.find(([re]) => re.test(w) || re.test(word))
      if (sc && !scaleName) { scale = sc[1]; scaleName = sc[2]; continue }
      const un = BEL_UNIT.find(([re]) => re.test(w))
      if (un && !unit) { unit = un[1]; continue }
      break
    }
    const sign = m[1] === "-" || m[1] === "−" ? -1 : 1
    const isYear = !scaleName && !unit && n.decimals === 0 && /^(19|20)\d{2}$/.test(m[2])
    facts.push({ kind: "zahl", value: sign * n.value * scale, decimals: n.decimals, scale: scaleName, unit, text: m[0], ...(isYear ? { year: true } : {}) })
  }
  return facts
}

/** Whether `b` (from the passage) carries the figure `a` (of the claim): same scale, rounding by one unit of a's last digit. */
function belSameNumber(a, b) {
  if (a.year || b.year) return a.value === b.value
  if (a.scale !== b.scale && (a.scale || b.scale)) {
    // 4,35 Mio. = 4.350 Tsd.: the same amount written otherwise counts; the same digits with another scale do not
    const tol = Math.pow(10, -a.decimals) * (a.scale === "mrd" ? 1e9 : a.scale === "mio" ? 1e6 : a.scale === "tsd" ? 1e3 : 1)
    if (Math.abs(Math.abs(a.value) - Math.abs(b.value)) > tol / 2 + 1e-9) return false
  }
  if (a.unit && b.unit && a.unit !== b.unit && !(["%", "pp"].includes(a.unit) && ["%", "pp"].includes(b.unit))) return false
  const unitScale = a.scale === "mrd" ? 1e9 : a.scale === "mio" ? 1e6 : a.scale === "tsd" ? 1e3 : 1
  const tol = Math.pow(10, -a.decimals) * unitScale
  return Math.abs(Math.abs(a.value) - Math.abs(b.value)) <= tol + 1e-9 * unitScale
}

function belSameDate(a, b) {
  return (a.day === undefined || a.day === b.day) && (a.month === undefined || a.month === b.month)
    && (a.year === undefined || a.year === b.year)
}

/** The figures and dates of texts (what the chat read, the calls it made), and the years written
 *  in them in any form (»20260101«, »'2026-01-01'«), for belFromPool. */
/** Numbers of contracts, customers, cases (»KR-1008«, »AT4711«): one the sources do not hold is made up or
 *  mixed up – Lyric wrote V-12 for KR-1008 beside the right amount (win-test, Beta 294). */
function belCodes(text) {
  return [...String(text || "").replace(/\[\[[A-Z_]+_\d+\]\]/g, " ").matchAll(/(?<![\p{L}\d])(\p{Lu}{1,6}-\d{2,}(?:[-/]\d+)*|\p{Lu}{2,6}\d{4,})(?![\p{L}\d])/gu)].map((m) => m[1].toUpperCase())
}

function belFactPool(sources) {
  const facts = [], years = new Set(), scales = new Set(), codes = new Set()
  for (const s of sources || []) {
    const text = String((s && s.text) || "")
    if (!text) continue
    for (const code of belCodes(text)) codes.add(code)
    for (const f of belFacts(text)) if (f.kind === "zahl" || f.kind === "datum" || f.kind === "zeit") facts.push(f)
    // a year on its own or at the head of a date in any form (»2026«, »2026-12-21«, »20261221«)
    for (const m of text.matchAll(/(?<!\d)((?:19|20)\d{2})(?=(?:\d{4})?(?!\d))/g)) years.add(+m[1])
    // a database's compact date: 20261221
    for (const m of text.matchAll(/(?<!\d)((?:19|20)\d{2})(\d{2})(\d{2})(?!\d)/g)) {
      const month = +m[2], day = +m[3]
      if (month >= 1 && month <= 12 && day >= 1 && day <= 31) facts.push({ kind: "datum", year: +m[1], month, day })
    }
    // the scales a table names in its header (»Betrag (Tsd. €)«): its cells are plain numbers
    if (/(?<![\p{L}])(?:tsd\.?|tausend|t€|teur)(?![\p{L}])/iu.test(text)) scales.add("tsd")
    if (/(?<![\p{L}])(?:mio\.?|millionen)(?![\p{L}])/iu.test(text)) scales.add("mio")
    if (/(?<![\p{L}])(?:mrd\.?|milliarden)(?![\p{L}])/iu.test(text)) scales.add("mrd")
  }
  return { facts, years, scales, codes }
}

/** Every figure and date of the claim stands in the pool, at least one of them not a small number
 *  (»Pos. 1–2« alone would be found anywhere): then the claim comes from there. */
// A figure of the answer against one of the pool: as belSameNumber, and also – only here, where the
// pool is what the chat read – the unit taken from a table's header (»2.600 Tsd. €« against the cell
// 2600) and a share written as percent (»48 %« against 0,48) (Kurzabnahme Beta 280, both VMs).
function belPoolNumber(a, b, pool) {
  if (belSameNumber(a, b)) return true
  if (a.year || b.year) return false
  const f = a.scale === "mrd" ? 1e9 : a.scale === "mio" ? 1e6 : a.scale === "tsd" ? 1e3 : 1
  const tol = Math.pow(10, -(a.decimals || 0)) / 2 + 1e-9
  if (f > 1 && !b.scale && pool && pool.scales && pool.scales.has(a.scale) && Math.abs(Math.abs(a.value) / f - Math.abs(b.value)) <= tol) return true
  if (a.unit === "%" && !b.unit && !b.scale && Math.abs(b.value) <= 1.5 && Math.abs(Math.abs(a.value) - Math.abs(b.value) * 100) <= tol) return true
  return false
}
// An estimate says itself that it is none of the sources' (win-test Beta 280: »Geschätzte Zahl (ohne
// Quelle): … etwa 80 Tsd. €« counted »mit Quelle« because a cell held 80).
const BEL_ESTIMATE = /(?:^|[^\p{L}])(?:geschätzt\p{L}*|schätz(?:e|ung|ungsweise)\p{L}*|vermutlich|angenommen\p{L}*|annahme\p{L}*|ohne quelle\p{L}*)(?![\p{L}])/iu

function belFromPool(claim, pool) {
  if (BEL_ESTIMATE.test(String(claim || ""))) return false
  if (pool && pool.codes && belCodes(claim).some((code) => !pool.codes.has(code))) return false
  // a calculation shown with its values (»(2.600 − 2.500) / 2.500 = 4 %«, as SOURCES_NOTE asks): the
  // values going in must come from the sources, the result after »=« is the model's own (»Gründlich
  // prüfen« recalculates it) – win/mac-test Beta 279: 101 %, 16 %, 46,2 % stayed »ohne Quellenangabe«
  // a value going in may be one the answer calculated before (»2.500.000« as the sum above): one of
  // them from the sources is enough; with none from there the calculation is made up
  const calc = /(\d[\d.,  ]*\s*(?:%|[\p{L}€$]+\.?)?\s*\)?\s*[+−\-–×*·:\/÷]\s*\(?\s*\d[^=]{0,120}?)=\s*[~≈]?\s*[+−-]?\d[\d.,  ]*(?:\s*(?:%|[\p{L}€$]+\.?))?/gu
  const shown = String(claim || "").match(calc)
  if (shown && pool) {
    // a chain of results (»= 1,01 = 101 %«) is the model's own like the first result
    const rest = String(claim).replace(calc, " ").replace(/(?:^|\s)=\s*[~≈]?\s*[+−-]?\d[\d.,  ]*(?:\s*%)?/gu, " ")
    const inputs = shown.flatMap((one) => belFacts(one.slice(0, one.lastIndexOf("="))))
    const found = (a) => a.kind === "zahl" && !a.year && pool.facts.some((b) => b.kind === "zahl" && !b.year && belPoolNumber(a, b, pool))
    if (!inputs.some((a) => found(a) && (a.scale || a.decimals > 0 || Math.abs(a.value) >= 100))) return false
    return !belFacts(rest).some((f) => f.kind === "zahl" || f.kind === "datum") || belFromPool(rest, pool)
  }
  const want = belFacts(claim).filter((f) => f.kind === "zahl" || f.kind === "datum" || f.kind === "zeit")
  if (!want.length || !pool) return false
  // a percent tells when the sources hold it as a percent or as the share (»48 %« – 0,48), never
  // only as a plain small number somewhere
  const share = (f) => f.kind === "zahl" && f.unit === "%" && pool.facts.some((b) => b.kind === "zahl" && !b.year &&
    ((b.unit === "%" && belSameNumber(f, b)) || (!b.unit && !b.scale && Math.abs(b.value) <= 1.5 && !belSameNumber(f, b) && belPoolNumber(f, b, pool))))
  const telling = (f) => f.kind !== "zahl" || f.year || f.scale || f.decimals > 0 || Math.abs(f.value) >= 100 || share(f)
  if (!want.some(telling)) return false
  return want.every((a) => {
    if (a.kind === "zahl" && a.year) return pool.years.has(a.value)
    if (a.kind === "zahl" && !telling(a)) return true
    if (a.kind === "datum") return pool.facts.some((b) => b.kind === "datum" && belSameDate(a, b)) || (a.year && a.month === undefined && pool.years.has(a.year))
    if (a.kind === "zeit") return pool.facts.some((b) => b.kind === "zeit" && b.hour === a.hour && b.minute === a.minute)
    return pool.facts.some((b) => b.kind === "zahl" && !b.year && belPoolNumber(a, b, pool))
  })
}

/** The guard: every figure, date and unit of the claim stands in the passage. */
/** The claim stands word for word in the passage (case, spaces and end marks aside; at least 25
 *  characters): the router's backing then needs no certainty (Beta 257: »Verantwortlich für den
 *  Bericht ist [[PERSON_1]], Leiter Finanzen.« stood so in the PDF, the router was unsure with the
 *  placeholder and the claim came out »ohne«). */
function belVerbatim(claim, passage) {
  const norm = (t) => String(t || "").toLowerCase().replace(/[\u00ad]/g, "").replace(/[„“”"»«‚‘’'*_]/g, "").replace(/\s+/g, " ").trim()
  const c = norm(claim).replace(/[.!?;:,\s]+$/, "")
  return c.length >= 25 && norm(passage).includes(c)
}

/**
 * The on-device pre-check (shadow mode, docs/plan-belege-pruefen.md): would the claim count as
 * belegt against this passage without the router? Only that direction – never »ohne« or
 * »Widerspruch«. Word for word, or near-literal (its closest sentence of the passage ≥ BEL_NEAR),
 * and every figure, date and time equal both ways. In this release it changes no status: it is only
 * counted beside the router's verdict.
 */
function belVorpruefung(claim, passage, context) {
  if (!belGuard(claim, passage, context)) return false
  if (belVerbatim(claim, passage)) return true
  const best = belBestSentence(passage, claim)
  return Boolean(best) && belSimilar(claim, best.text) >= BEL_NEAR && belGuard(claim, best.text, context) && belGuard(best.text, claim)
}
const BEL_VOR = Symbol("vorpruefung")   // on a judged claim: the pre-check said belegt (true) or not (false); never written

/** The pre-check's counters of an entry, added up from judged claims (the mark is taken off). */
function belVorTally(claims, into) {
  const out = into ? { ...into } : { geprueft: 0, waere_belegt: 0, uebereinstimmung: 0, abweichung: 0 }
  for (const c of claims || []) {
    if (!c || !(BEL_VOR in c)) continue
    const vor = c[BEL_VOR]
    delete c[BEL_VOR]
    // a claim the router did not answer is not compared
    if (c.status === "offen") continue
    out.geprueft++
    if (!vor) continue
    out.waere_belegt++
    if (c.status === "belegt") out.uebereinstimmung++
    else out.abweichung++
  }
  return out
}

function belGuard(claim, passage, context) {
  const want = belFacts(claim)
  if (!want.length) return true
  const have = belFacts(passage)
  // a bare year (»im dritten Quartal 2026«) may stand anywhere in the same source: a report names its
  // year in the title, not in every paragraph (Beta 255: the PDF's »Q3 2026« was on page 1 only)
  let around = null
  const inSource = (year) => {
    if (!context) return false
    if (!around) around = belFacts(context)
    return around.some((b) => (b.kind === "zahl" && b.value === year) || (b.kind === "datum" && b.year === year))
  }
  return want.every((a) => a.kind === "zeit" ? have.some((b) => b.kind === "zeit" && b.hour === a.hour && b.minute === a.minute)
    : a.kind === "datum"
    ? have.some((b) => b.kind === "datum" && belSameDate(a, b)) || (a.year && a.month === undefined && a.day === undefined && (have.some((b) => b.kind === "zahl" && b.value === a.year) || inSource(a.year)))
    : have.some((b) => b.kind === "zahl" && belSameNumber(a, b)) || (a.year && (have.some((b) => b.kind === "datum" && b.year === a.value) || inSource(a.value))))
}

/** A sentence that is a claim without asking: a figure, a date or a masked value. */
function belObviousClaim(sentence) {
  return /\[\[[A-Z_]+_\d+\]\]/.test(sentence) || belFacts(sentence).length > 0
}

/** The cheap filter for answers without sources (operator 2026-12-21): could the sentence state a
 *  fact – a digit, a date, € or %, a §, a placeholder, or a name (two capitalised words, not at the
 *  sentence's start)? Only such sentences go to the router; none → no call at all. */
function belFactCandidate(sentence) {
  const text = String(sentence || "")
  if (/\d|€|%|§|\[\[[A-Z_]+_\d+\]\]/.test(text)) return true
  if (/\b(januar|februar|märz|april|mai|juni|juli|august|september|oktober|november|dezember)\b/i.test(text)) return true
  const words = text.split(/\s+/)
  for (let i = 1; i + 1 < words.length; i++) {
    if (/^\p{Lu}\p{Ll}+$/u.test(words[i]) && /^\p{Lu}[\p{L}-]+[.,;:]?$/u.test(words[i + 1]) && !/[.!?:]$/.test(words[i - 1])) return true
  }
  return false
}

/** Sources of earlier turns of the chat (masked as they went to the model): newest first, cut
 *  where BEL_EARLIER_CHARS is reached. */
function belEarlier(items, max = BEL_EARLIER_CHARS) {
  const out = []
  let left = max
  for (let i = items.length - 1; i >= 0 && left > 0; i--) {
    const it = items[i]
    const text = String(it.text || "")
    if (!text.trim()) continue
    const cut = text.length > left ? text.slice(0, left) : text
    left -= cut.length
    out.push({ source: it.source, name: it.name, path: it.path || "", text: cut, earlier: true })
  }
  return out
}

// ---------- passages and BM25 ----------

const BEL_STOP = new Set(("der die das den dem des ein eine einer eines einem einen und oder aber auch als am an auf aus bei bis für "
  + "im in ist sind war waren wird werden wurde wurden mit nach nicht noch nur ob so über um von vor wie zu zum zur dass es sich sie er wir "
  + "ich du man hat haben hatte diese dieser dieses durch gegen sehr mehr mehrere sowie bzw the and of to in is are was for on with").split(" "))

function belWords(text) {
  return (String(text || "").toLowerCase().normalize("NFC").match(/[\p{L}\d]+/gu) || [])
    .filter((w) => w.length > 2 && !BEL_STOP.has(w))
    .map((w) => (w.length > 5 ? w.replace(/(en|er|es|e|n|s)$/u, "") : w))
}

/** A source's paragraphs (long ones in pieces), each with its start in the source text. */
function belParagraphs(text) {
  const s = String(text || "")
  const out = []
  const re = /\n[ \t]*(?:\d{1,7}[ \t]*[:|→\t][ \t]*)?\r?\n|\f/g
  let start = 0, m
  const add = (a, b) => {
    const piece = s.slice(a, b)
    if (!piece.trim()) return
    if (piece.length <= BEL_PASSAGE_MAX) { out.push({ text: piece, start: a }); return }
    // long: in windows of whole sentences (lines for tables)
    let from = 0
    const parts = piece.includes("\n|") || /\n.*\|.*\n/.test(piece) ? piece.split(/(?<=\n)/) : belSplit(piece).map((x, i, all) => piece.slice(x.start, i + 1 < all.length ? all[i + 1].start : piece.length))
    let buf = "", bufStart = 0
    for (const part of parts) {
      if (buf && buf.length + part.length > BEL_PASSAGE_MAX) { out.push({ text: buf, start: a + bufStart }); buf = ""; bufStart = from }
      if (!buf) bufStart = from
      buf += part
      from += part.length
    }
    if (buf.trim()) out.push({ text: buf.slice(0, BEL_PASSAGE_MAX * 2), start: a + bufStart })
  }
  while ((m = re.exec(s))) { add(start, m.index); start = m.index + m[0].length }
  add(start, s.length)
  // a PDF's text puts an empty line after every printed line: a sentence (»… 3,90 Mio. Euro im« /
  // »Vorjahresquartal.«, »Zins-« / »ergebnis …«) is joined again when the line breaks inside it
  const joined = []
  for (const p of out) {
    const prev = joined[joined.length - 1]
    const tail = prev ? belPassageText(prev.text).trimEnd() : ""
    const next = s.slice(p.start, p.start + p.text.length)
    if (prev && /[\p{Ll},\-–]$/u.test(tail) && /^\s*(?:\d{1,7}[ \t]*[:|→\t][ \t]?)?\s*[\p{Ll}\d]/u.test(next) && !s.slice(prev.start + prev.text.length, p.start).includes("\f")
      && p.start + p.text.length - prev.start <= BEL_PASSAGE_MAX) {
      prev.text = s.slice(prev.start, p.start + p.text.length)
    } else joined.push({ ...p })
  }
  return joined
}

/** A passage without the read tool's line numbers and with PDF line breaks undone (for the router and the guard). */
function belPassageText(text) {
  return String(text || "").replace(/^Read file [^\n]*\n/, "").replace(BEL_LINE_NO, "$1")
    .replace(/(\p{Ll})-\s*\n\s*\n?\s*(\p{Ll})/gu, "$1$2").replace(/[ \t]*\r?\n(?:[ \t]*\r?\n)+/g, "\n")
}

/** BM25 scores of the query over the paragraphs (k1 1.2, b 0.75). */
function belBm25(paragraphs, query) {
  const docs = paragraphs.map((p) => belWords(p.text))
  const avg = docs.reduce((n, d) => n + d.length, 0) / Math.max(1, docs.length) || 1
  const q = [...new Set(belWords(query))]
  const df = new Map(q.map((w) => [w, docs.filter((d) => d.includes(w)).length]))
  return docs.map((d) => {
    const tf = new Map()
    for (const w of d) tf.set(w, (tf.get(w) || 0) + 1)
    let score = 0
    for (const w of q) {
      const f = tf.get(w) || 0
      if (!f) continue
      const idf = Math.log(1 + (docs.length - df.get(w) + 0.5) / (df.get(w) + 0.5))
      score += idf * (f * 2.2) / (f + 1.2 * (1 - 0.75 + 0.75 * d.length / avg))
    }
    return score
  })
}

/**
 * The best passages for a claim over all sources: same figures and dates first, then BM25.
 * sources: [{id, text}] → [{source, text, start, score}] (≤ BEL_PASSAGES, score > 0).
 */
function belCandidates(claim, sources, max = BEL_PASSAGES) {
  const all = []
  for (const source of sources) for (const p of belParagraphs(source.text)) all.push({ source: source.id, text: p.text, start: p.start })
  if (!all.length) return []
  const bm = belBm25(all, claim)
  const want = belFacts(claim)
  const scored = all.map((p, i) => {
    let facts = 0
    if (want.length) {
      const have = belFacts(p.text)
      facts = want.filter((a) => a.kind === "zeit" ? have.some((b) => b.kind === "zeit" && b.hour === a.hour && b.minute === a.minute)
        : a.kind === "datum" ? have.some((b) => b.kind === "datum" && belSameDate(a, b))
        : have.some((b) => b.kind === "zahl" && belSameNumber(a, b))).length
    }
    return { ...p, score: facts * 10 + bm[i] }
  })
  // `raw`: the source's own text (for the quote's place); `text`: clean, as the router and the guard see it
  return scored.filter((p) => p.score > 0.5).sort((a, b) => b.score - a.score).slice(0, max)
    .map((p) => ({ ...p, raw: p.text, text: belPassageText(p.text.length > BEL_PASSAGE_MAX ? belWindow(p.text, claim) : p.text) }))
}

/** The sources a claim names (»Laut Quartalsbericht …«, »in bericht.docx«): ids of the sources whose
 *  file name (with or without its extension) stands in the claim as a word of its own. */
function belNamed(claim, sources) {
  const text = String(claim || "").toLowerCase()
  const out = new Set()
  for (const s of sources) {
    const file = String(s.name || s.path || "").replace(/\\/g, "/").split("/").pop().toLowerCase()
    if (!file) continue
    // the helper's Markdown version »quartalsbericht.1a2b3c4d.md« names the original »quartalsbericht«
    const stem = file.replace(/(\.[0-9a-f]{8})?\.[a-z0-9]{1,5}$/, "")
    for (const name of new Set([file, stem])) {
      if (name.length < 4) continue
      const at = new RegExp("(^|[^\\p{L}\\p{N}])" + name.replace(/[.*+?^${}()|[\]\\]/g, "\\$&") + "(?=$|[^\\p{L}\\p{N}])", "u")
      if (at.test(text)) { out.add(s.id); break }
    }
  }
  return out
}

/** Where the claim names each source (its first mention): [{id, at}] in the claim's order. */
function belNamedSpans(claim, sources) {
  const text = String(claim || "").toLowerCase()
  const out = []
  for (const s of sources) {
    const file = String(s.name || s.path || "").replace(/\\/g, "/").split("/").pop().toLowerCase()
    if (!file) continue
    const stem = file.replace(/(\.[0-9a-f]{8})?\.[a-z0-9]{1,5}$/, "")
    let first = -1
    for (const name of new Set([file, stem])) {
      if (name.length < 4) continue
      const m = new RegExp("(^|[^\\p{L}\\p{N}])" + name.replace(/[.*+?^${}()|[\]\\]/g, "\\$&") + "(?=$|[^\\p{L}\\p{N}])", "u").exec(text)
      if (m && (first < 0 || m.index + m[1].length < first)) first = m.index + m[1].length
    }
    if (first >= 0 && !out.some((x) => x.id === s.id)) out.push({ id: s.id, at: first })
  }
  return out.sort((a, b) => a.at - b.at)
}

/** A figure of a comparison that is worked out from two others of it: their difference or change
 *  in per cent (»also 0,18 Mio. Euro mehr«, Beta 260 mac). */
function belDerived(fact, others) {
  if (!fact || fact.kind !== "zahl" || typeof fact.value !== "number") return false
  const v = Math.abs(fact.value)
  const nums = others.filter((o) => o && o.kind === "zahl" && typeof o.value === "number" && o !== fact).map((o) => o.value)
  const near = (a, b) => Math.abs(a - b) <= Math.max(0.005, Math.abs(b) * 0.005)
  for (let i = 0; i < nums.length; i++) for (let j = 0; j < nums.length; j++) {
    if (i === j) continue
    const a = nums[i], b = nums[j]
    // the result, not an operand: a difference is smaller than both (of a + b = c only the smallest
    // counts as worked out – a sum would make the larger operand »derived« as well)
    if (near(v, Math.abs(a - b)) && v < Math.min(Math.abs(a), Math.abs(b))) return true
    if (fact.unit === "%" && b !== 0 && near(Math.round(v * 10), Math.round(Math.abs((a - b) / b * 1000)))) return true
  }
  return false
}

/** A claim that names two or more sources, cut into what it says of each (from one name to the
 *  next; the first part from the claim's start): [{id, text}]; [] for fewer than two names.
 *  Several mentions of one source keep its first. */
function belNamedParts(claim, sources) {
  // sources named at the same place (the PDF's text version and another source of that name) make
  // one part with all of them (`ids`); `id` is the first
  const spans = []
  for (const x of belNamedSpans(claim, sources)) {
    const same = spans.find((y) => y.at === x.at)
    if (same) same.ids.push(x.id)
    else spans.push({ at: x.at, ids: [x.id] })
  }
  if (spans.length < 2) return []
  const text = String(claim || "")
  return spans.map((x, i) => ({ id: x.ids[0], ids: x.ids, text: text.slice(i === 0 ? 0 : x.at, i + 1 < spans.length ? spans[i + 1].at : text.length) }))
}

/** Where a page or line of `text` begins at `at`: »S. 1« (pages by form feed or »Seite n«), else »Zeile n«. */
function belPlaceAt(text, at) {
  const before = String(text || "").slice(0, at)
  if (String(text).includes("\f")) return "S. " + before.split("\f").length
  const pageMark = [...before.matchAll(/(?:^|\n)\s*(?:<!--\s*)?(?:Seite|Page)\s+(\d+)\b/gi)].pop()
  if (pageMark) return "S. " + pageMark[1]
  return "Zeile " + before.split("\n").length
}

/** A bare year of the claim that the quote lacks but the same source names elsewhere (title, page 1):
 *  shown beside the quote (»2026: S. 1«, operator 2026-12-21), so »every figure in the quote, or a
 *  year as context from the same source« can be seen. → "" when there is none. */
function belYearNote(claim, quote, sourceText) {
  const have = belFacts(quote)
  const notes = []
  for (const a of belFacts(claim)) {
    const year = a.kind === "zahl" && a.year ? a.value : a.kind === "datum" && a.year && a.month === undefined && a.day === undefined ? a.year : 0
    if (!year) continue
    if (have.some((b) => (b.kind === "zahl" && b.value === year) || (b.kind === "datum" && b.year === year))) continue
    const m = new RegExp("(?<!\\d)" + year + "(?!\\d)").exec(String(sourceText || ""))
    if (m) notes.push(year + ": " + belPlaceAt(sourceText, m.index))
  }
  return [...new Set(notes)].join(", ")
}

/** A file a shell command names (the document a script read): its path, else "". */
/** Every document a command names, also inside a script given in quotes (`python -c "… load_workbook('plan.xlsx')"`). */
function belCommandDocs(command) {
  const out = new Set()
  for (const m of String(command || "").matchAll(/"([^"\n]+)"|'([^'\n]+)'|([^\s"'(),;=|&<>]+)/g)) {
    const word = m[1] || m[2] || m[3]
    if (BEL_COMMAND_DOC.test(word) && !/[=;"'\n]/.test(word)) { out.add(word); continue }
    if (m[1] || m[2]) for (const one of belCommandDocs(word)) out.add(one)
  }
  return [...out]
}
const BEL_COMMAND_OPENS = /load_workbook|read_excel|read_csv|Document\(|PdfReader|PdfDocument|Presentation\(|open\(/
const BEL_COMMAND_SAVES = /\.save\(|\.write|to_excel|to_csv|open\([^)]*,\s*(?:mode\s*=\s*)?["'][wax]/
const BEL_COMMAND_DOC = /\.(?:pdf|docx?|xlsx?|xlsm|pptx?|odt|ods|odp|rtf|msg|eml|md|txt|csv|tsv|json|xml|html?)$/i
// a program that reads what it is given – not one that only lists, moves or deletes files
const BEL_COMMAND_READS = /(?:^|[\s"'\/\\;&|(])(?:python[\d.]*|py|node|cat|head|tail|type|gc|get-content|import-csv|sed|awk|grep|rg|findstr|select-string|pdftotext|pandoc|textutil|jq|strings)(?:\.exe)?(?=["'\s]|$)/i

function belCommandFile(command) {
  const words = [...String(command || "").matchAll(/"([^"]+)"|'([^']+)'|(\S+)/g)].map((x) => x[1] || x[2] || x[3])
  // the last document-like word: »python doc2md.py bericht.pdf« → bericht.pdf, not the script
  const docs = words.filter((w) => /\.(pdf|docx?|xlsx?|xlsm|pptx?|odt|ods|odp|rtf|msg|eml|md|txt|csv)$/i.test(w))
  if (docs.length && !/[=;"'\n]/.test(docs[docs.length - 1])) return docs[docs.length - 1]
  const inside = belCommandDocs(command)
  return inside.length ? inside[inside.length - 1] : ""
}

/** What a shell command of the turn printed: a source for the check too (a skill's script that prints
 *  a document's text, Beta 257 with Canto). Only for this check, not for the content check. */
function belShellSources(messages, fromIndex) {
  const calls = new Map()
  const out = []
  ;(Array.isArray(messages) ? messages : []).forEach((message, n) => {
    for (const part of Array.isArray(message && message.content) ? message.content : []) {
      if (part && part.type === "tool-call" && part.id) calls.set(part.id, { name: part.name, input: part.input })
      if (!part || part.type !== "tool-result") continue
      const call = calls.get(part.id) || {}
      const tool = String(part.name || call.name || "").toLowerCase()
      if (tool !== "bash" && tool !== "shell") continue
      const command = call.input && typeof call.input.command === "string" ? call.input.command : ""
      const text = inhResultText(part.result)
      // a few words (»ok«), paths (doc2md prints where its text versions lie) and a folder listing
      // are no source (Beta 260: doc2md's two paths were a source »quartalsbericht.pdf« and spoilt
      // the comparison of the named sources)
      const prose = String(text || "").split(/\r?\n/).filter((line) => !/^\s*$/.test(line)
        && !/^\s*(?:[a-z]:)?[^\s]*[\\/][^\s]*\s*$/i.test(line)
        && !/^\s*(?:total \d+|[dl-][rwxsStT-]{9}[@+.]?\s)/.test(line)).join("\n")
      const file = belCommandFile(command)
      // a small table a script printed from a document it only opened counts from fewer characters on
      const opened = file && BEL_COMMAND_OPENS.test(command) && !BEL_COMMAND_SAVES.test(command)
      if (opened ? prose.trim().length < 12 || !/\p{L}{3}/u.test(prose) || /Traceback \(most recent/.test(prose)
        : prose.trim().length < 80 || !/\p{L}{3,}.*\s\p{L}{3,}/u.test(prose)) continue
      out.push({ source: "befehl", name: file ? file.replace(/\\/g, "/").split("/").pop() : "Befehl", path: "", text, fresh: n > fromIndex })
    }
  })
  return out
}

/** A long passage cut to the part around the claim's best sentence. */
function belWindow(text, claim) {
  const best = belBestSentence(text, claim)
  const at = best ? best.start : 0
  const from = Math.max(0, at - Math.floor(BEL_PASSAGE_MAX / 3))
  return text.slice(from, from + BEL_PASSAGE_MAX)
}

// ---------- the quote ----------

function belNorm(text) {
  return String(text || "").toLowerCase().normalize("NFC").replace(/[­]/g, "").replace(/-\n(?=\p{Ll})/gu, "")
    .replace(/[„“”"»«‚‘’']/g, "").replace(/\s+/g, " ").trim()
}

/** Dice similarity of character bigrams (0–1). */
function belSimilar(a, b) {
  const grams = (s) => { const m = new Map(); for (let i = 0; i < s.length - 1; i++) { const g = s.slice(i, i + 2); m.set(g, (m.get(g) || 0) + 1) } return m }
  const x = belNorm(a), y = belNorm(b)
  if (!x || !y) return 0
  if (x === y) return 1
  const gx = grams(x), gy = grams(y)
  let both = 0
  for (const [g, n] of gx) both += Math.min(n, gy.get(g) || 0)
  return (2 * both) / Math.max(1, x.length - 1 + y.length - 1)
}

/** The sentence of `text` closest to the claim (figures first, then words, then letters): {text, start}. */
function belBestSentence(text, claim) {
  // sentences, and lines on their own (tables, lists, numbered lines of the read tool)
  const lines = []
  let at = 0
  for (const line of String(text || "").split("\n")) {
    if (line.trim()) lines.push({ text: line.trim(), start: at + (line.length - line.trimStart().length) })
    at += line.length + 1
  }
  const sentences = [...belSplit(text), ...lines].filter((s) => s.text.length >= 3)
  if (!sentences.length) return null
  const want = new Set(belWords(claim))
  let best = null, bestScore = -1
  for (const s of sentences) {
    const words = belWords(s.text)
    const overlap = words.filter((w) => want.has(w)).length / Math.max(1, want.size)
    const score = (belGuard(claim, s.text) && belFacts(claim).length ? 2 : 0) + overlap + belSimilar(claim, s.text) * 0.5
    if (score > bestScore) { best = s; bestScore = score }
  }
  return best
}

/**
 * Where the quote stands in a source: {text, start, line, page?, sheet?, wortlaut: "woertlich" |
 * "fast" | ""}. `text` is the source's own wording. A line number the tool wrote in front of each
 * line (»12: …«, »00012| …«, »12→…«) is taken as the line.
 */
function belQuote(claim, sourceText, passage) {
  const src = String(sourceText || "")
  const base = passage && typeof passage.start === "number" ? passage.start : 0
  const scope = passage ? passage.text : src
  // literal first: the claim's words as they are in the source
  const plainClaim = claim.replace(/[.!]+$/, "").trim()
  let at = src.indexOf(plainClaim)
  let found = null, wortlaut = ""
  if (at >= 0 && plainClaim.length >= 12) {
    found = { text: plainClaim + (/[.!]/.test(src[at + plainClaim.length] || "") ? src[at + plainClaim.length] : ""), start: at }
    wortlaut = "woertlich"
  }
  if (!found) {
    const best = belBestSentence(scope, claim)
    if (!best) return null
    let text = belPassageText(best.text).replace(/\s+/g, " ").trim()
    if (!/[.!?]["»«“”)]*$/.test(text)) {
      // a sentence a PDF's line break cut: read on in the source until it ends
      const on = belSplit(belPassageText(src.slice(base + best.start, base + best.start + 800)).replace(/\s+/g, " ").trim())
      if (on.length && on[0].text.trim().length > text.length) text = on[0].text.trim()
    }
    found = { text, start: base + best.start }
    const sim = belSimilar(claim, best.text)
    if (belNorm(best.text).includes(belNorm(plainClaim)) && plainClaim.length >= 12) wortlaut = "woertlich"
    else if (sim >= BEL_NEAR && belGuard(claim, best.text) && belGuard(best.text, claim)) wortlaut = "fast"
  }
  return { text: belPassageText(found.text).replace(BEL_PAGE_INLINE, " ").replace(/\s+/g, " ").trim(), start: found.start, wortlaut, ...belPlaceOf(src, found.start) }
}

// ---------- verdict ----------

/** Router result + guard → "belegt" | "ohne" | "widerspruch" (unsure counts as »ohne Beleg«). */
function belVerdict(result, guard) {
  if (!result || typeof result !== "object") return "ohne"
  const p = result.p || {}
  if (result.choice === "gestuetzt" && (Number(p.gestuetzt) || 0) >= BEL_SUPPORT_P && guard) return "belegt"
  if (result.choice === "widersprochen" && (Number(p.widersprochen) || 0) >= BEL_CONTRA_P) return "widerspruch"
  return "ohne"
}

/** A claim as the entry keeps it: its key (for »Alle prüfen«), its text, a written file and the place there. */
function belItemBase(item) {
  return { id: item.key, text: item.text, ...(item.datei ? { datei: item.datei } : {}), ...(item.stelle ? { stelle: item.stelle } : {}) }
}

/**
 * A written file's text (Markdown, or doc2md's text version) in blocks with their place:
 * [{text, stelle}] – »S. 3« in a PDF (form feeds, »<!-- Seite 3 -->«), »Folie 2« in a pptx
 * (»<!-- Slide number: 2 -->«), else the heading above (»Abschnitt »Ergebnis««) or »Absatz 4«.
 */
function belFileBlocks(text, file) {
  const ext = (String(file).match(/\.([a-z0-9]+)$/i) || ["", ""])[1].toLowerCase()
  const out = []
  let page = 1, slide = 0, heading = "", para = 0, block = [], total = 0
  const place = () => ext === "pdf" ? "S. " + page : ext === "pptx" ? (slide ? "Folie " + slide : "") : heading ? "Abschnitt »" + heading + "«" : "Absatz " + para
  const flush = () => {
    const t = block.join("\n").trim()
    block = []
    if (!t || total >= BEL_FILE_CLAIM_CHARS) return
    para++
    total += t.length
    out.push({ text: t, stelle: place() })
  }
  for (let line of String(text || "").split(/\r?\n/)) {
    while (line.includes("\f")) {
      const at = line.indexOf("\f")
      if (line.slice(0, at).trim()) block.push(line.slice(0, at))
      flush()
      page++
      line = line.slice(at + 1)
    }
    let m
    if ((m = line.match(/^\s*<!--\s*Slide number:\s*(\d+)\s*-->/i))) { flush(); slide = Number(m[1]); continue }
    if ((m = line.match(/^\s*<!--\s*(?:Seite|Page)\s+(\d+)\s*-->/i))) { flush(); page = Number(m[1]); continue }
    if ((m = line.match(/^\s*#{1,6}\s+(.+?)\s*#*\s*$/))) {
      flush()
      heading = m[1].replace(/[*_`]/g, "").trim().slice(0, 80)
      continue
    }
    if (!line.trim()) { flush(); continue }
    block.push(line)
  }
  flush()
  return out
}

function belCounts(claims) {
  const c = { belegt: 0, ohne: 0, widerspruch: 0, offen: 0, zitiert: 0, ungelesen: 0 }
  for (const one of claims || []) if (c[one.status] !== undefined) c[one.status]++
  for (const k of ["offen", "zitiert", "ungelesen"]) if (!c[k]) delete c[k]
  return c
}

/** The strip's words: »3 belegt · 1 ohne Beleg · 1 Widerspruch« (parts that are 0 left out). */
function belSummary(entry) {
  if (!entry) return ""
  if (entry.status === "nicht-geprueft") return "nicht geprüft"
  const c = entry.counts || {}
  const parts = []
  // nothing was read in the chat: the claims come from the model itself
  if (entry.quellenlos && entry.art === "zitate") {
    if (c.ohne) parts.push(c.ohne + " ohne Quellenangabe")
  } else if (entry.quellenlos) {
    if (c.ohne) parts.push(c.ohne + (c.ohne === 1 ? " Aussage ohne Quelle" : " Aussagen ohne Quelle"))
  } else if (entry.art === "zitate") {
    if (c.zitiert) parts.push(c.zitiert + " mit Quelle")
    if (c.ohne) parts.push(c.ohne + " ohne Quellenangabe")
    if (c.ungelesen) parts.push(c.ungelesen + " Quelle nicht gelesen")
  } else {
    if (c.belegt) parts.push(c.belegt + " belegt")
    if (c.ohne) parts.push(c.ohne + " ohne Beleg")
  }
  if (c.widerspruch) parts.push(c.widerspruch + (c.widerspruch === 1 ? " Widerspruch" : " Widersprüche"))
  const findings = (entry.dateien || []).reduce((n, f) => n + ((f && f.befunde && f.befunde.length) || 0), 0)
  if (findings) parts.push(findings + (findings === 1 ? " Befund in Dateien" : " Befunde in Dateien"))
  if (c.offen) parts.push(c.offen + " nicht geprüft")
  return parts.join(" · ") || "keine prüfbaren Aussagen"
}

// ---------- the turn ----------

/** The answer of the last turn in opencode's stored chat: {messageID, text} or null (v2 and v1 shapes). */
function belAnswer(messages) {
  const list = Array.isArray(messages) ? messages : []
  const role = (m) => (m && (m.type || m.role || (m.info && m.info.role))) || ""
  let last = -1
  list.forEach((m, i) => { if (role(m) === "user") last = i })
  const texts = []
  let messageID = ""
  for (let i = last + 1; i < list.length; i++) {
    const m = list[i]
    if (role(m) !== "assistant") continue
    const parts = Array.isArray(m.content) ? m.content : Array.isArray(m.parts) ? m.parts : []
    const own = parts.filter((p) => p && p.type === "text" && typeof p.text === "string" && !p.synthetic && !p.ignored).map((p) => p.text)
    if (own.join("").trim()) { texts.push(own.join("\n")); messageID = String(m.id || (m.info && m.info.id) || messageID) }
  }
  // only the words after the last tool call count as the answer: the closing text of the turn
  const text = texts.length ? texts[texts.length - 1] : ""
  return text.trim() ? { messageID, text } : null
}

/** The files the turn's write tools named (after the user's last message), from a model request. */
// A page marker a helper script or a text version wrote on a line of its own (Beta 257: Rhapsody's
// extract_pdf.py wrote »===== SEITE 2 =====«): »===== SEITE n =====«, »--- Page n ---«,
// »<!-- Seite n -->«, »[Seite n]«; a read result may carry its line number in front (»5: …«).
const BEL_PAGE_LINE = /^([ \t]*(?:\d{1,7}[ \t]*[:|→\t][ \t]?)?)(?:<!--[ \t]*(?:Seite|Page)[ \t]+(\d+)[ \t]*-->|[=\-*#\[]{1,}[ \t]*(?:Seite|Page|SEITE|PAGE)[ \t]+(\d+)[ \t]*[=\-*\]]*)[ \t]*\r?$/gm
const BEL_PAGE_INLINE = /(?:<!--\s*(?:Seite|Page)\s+\d+\s*-->|[=\-*]{3,}\s*(?:Seite|Page)\s+\d+\s*[=\-*]{3,}|\[(?:Seite|Page)\s+\d+\])/gi

/** A source's page markers as page breaks (\f, page 2 onward; a first »Seite 1« goes) – the text
 *  keeps its line numbers; the markers are no longer text for quotes. Unchanged with \f in it. */
function belPageBreaks(text) {
  const src = String(text || "")
  if (src.includes("\f")) return src
  let seen = 0
  return src.replace(BEL_PAGE_LINE, (all, lead, a, b) => {
    const n = Number(a || b)
    if (!(n >= 1)) return all
    seen++
    return n === 1 && seen === 1 ? lead : lead + "\f"
  })
}

const BEL_DOC_FILE = /\.(pdf|docx?|xlsx?|xlsm|pptx?|odt|ods|odp|rtf|msg|eml)$/i

/**
 * The document a helper file of the chat came from (Beta 257: Rhapsody wrote .opencode/work/<ses>/
 * pdf_text.txt with its own extract_pdf.py; the quote named »pdf text.txt« and opened it). A helper
 * is a file in .opencode/work or one the chat wrote. Its document: the one document named by the
 * command that names the helper (or by the script that command runs, as the chat wrote it); else
 * the one document the turn named at all. → the name as written (may be relative) or "".
 */
function belHelperOrigin(messages, file, written) {
  const path = String(file || "").replace(/\\/g, "/")
  const base = path.split("/").pop()
  if (!base || BEL_DOC_FILE.test(base)) return ""
  const helper = /\/\.opencode\/work\//.test(path) || (written || []).some((w) => String(w).replace(/\\/g, "/") === path)
  if (!helper) return ""
  const words = (text) => [...String(text || "").matchAll(/"([^"]+)"|'([^']+)'|([^\s"'(),;=]+)/g)].map((x) => x[1] || x[2] || x[3])
  const docsIn = (text) => [...new Set(words(text).map((w) => w.replace(/[)\]}>,;]+$/, "")).filter((w) => BEL_DOC_FILE.test(w)))]
  const scripts = new Map()   // name → what the chat wrote into it
  const commands = []
  let all = []
  for (const m of Array.isArray(messages) ? messages : []) {
    for (const part of Array.isArray(m && m.content) ? m.content : []) {
      if (!part || part.type !== "tool-call") continue
      const a = part.input && typeof part.input === "object" ? part.input : {}
      const tool = String(part.name || "").toLowerCase()
      const target = ["filePath", "file_path", "path"].map((k) => a[k]).find((v) => typeof v === "string")
      if (BEL_WRITE_TOOLS.has(tool) && target) scripts.set(String(target).replace(/\\/g, "/").split("/").pop(), String(a.content || a.newString || a.new_string || ""))
      if (typeof a.command === "string") commands.push(a.command)
      all = all.concat(docsIn(Object.values(a).filter((v) => typeof v === "string").join("\n")))
    }
  }
  // one document (by its name), as written – the longest spelling (with its folder) wins
  const one = (list) => { const names = new Set(list.map((d) => d.replace(/\\/g, "/").split("/").pop().toLowerCase())); return names.size === 1 ? [...list].sort((x, y) => y.length - x.length)[0] : "" }
  for (const command of commands) {
    if (!command.replace(/\\/g, "/").includes(base)) continue
    const direct = docsIn(command)
    if (direct.length) { const d = one(direct); if (d) return d }
    for (const w of words(command)) {
      const own = scripts.get(String(w).replace(/\\/g, "/").split("/").pop())
      if (own) { const d = one(docsIn(own)); if (d) return d }
    }
  }
  // the script that wrote it, named in what the chat wrote
  for (const [name, text] of scripts) if (text.includes(base)) { const d = one(docsIn(text)); if (d) return d }
  return one(all)
}

function belWritten(request) {
  const messages = Array.isArray(request && request.messages) ? request.messages : []
  let last = -1
  messages.forEach((m, i) => { if (m && m.role === "user") last = i })
  const out = []
  messages.forEach((m, i) => {
    if (i <= last || !Array.isArray(m && m.content)) return
    for (const part of m.content) {
      if (!part || part.type !== "tool-call" || !BEL_WRITE_TOOLS.has(String(part.name || "").toLowerCase())) continue
      const a = part.input && typeof part.input === "object" ? part.input : {}
      const file = ["filePath", "file_path", "path"].map((k) => a[k]).find((v) => typeof v === "string" && v.trim())
      if (file && !out.includes(file)) out.push(file)
    }
  })
  return out
}

/**
 * deps:
 *   request(body, signal) → {status, body}      POST /v1/belege-check
 *   messages(sessionID) → stored chat            (session context)
 *   kinds(sessionID) → {id: kind} (optional), mailCall(command) (optional)   as for inhItems
 *   clear(input) → bool                          this request went to the model in clear text (local model, no protection)
 *   mask(sessionID, texts, clear) → texts        clear: full search by the vault; else known placeholders (throws: not checked)
 *   restore(sessionID, texts) → texts            placeholders turned back for the display
 *   files(sessionID, since, written) → [paths]   files the turn produced (optional)
 *   script(file, signal) → {befunde: [...]}      belege.py pruefen (optional)
 *   original(path) → path                        the original of a text version (optional)
 *   document(sessionID, path, signal) → text      the text of a PDF the model got as a file (optional; without it such a source is left out)
 *   log(sessionID, entry), emit(sessionID, data) (optional), active() → bool, now(), timeoutMs, fileTimeoutMs
 */
function createBelege(deps) {
  const now = typeof deps.now === "function" ? deps.now : () => Date.now()
  const timeoutMs = Number(deps.timeoutMs) > 0 ? Number(deps.timeoutMs) : BEL_TIMEOUT_MS
  const fileTimeoutMs = Number(deps.fileTimeoutMs) > 0 ? Number(deps.fileTimeoutMs) : BEL_FILE_TIMEOUT_MS
  const totalMs = Number(deps.totalMs) > 0 ? Number(deps.totalMs) : BEL_TOTAL_MS
  const allMs = Number(deps.allMs) > 0 ? Number(deps.allMs) : BEL_ALL_MS
  // »zitate« (Brain Agent since Beta 266): the quick check only asks whether a claim names its origin;
  // »stuetzt«: the former check whether the source backs it (the library's default, its tests)
  const zitate = deps.mode === "zitate"
  const turns = new Map()
  const offTurns = new Map()   // »sessionID messageID« → the round of an answer left unchecked (switch off)
  // sessionID → {user, since, sources, written}
  // sessionID → Set of AbortController: every check of the chat that runs. A new turn does not stop
  // the check of the answer before (it finishes in the background within its own time limits).
  const running = new Map()
  const limit = (map) => { if (map.size > 300) map.delete(map.keys().next().value) }

  async function remember(input) {
    try {
      if (!input || !input.sessionID || !Array.isArray(input.messages)) return
      if (deps.active && !(await deps.active(input))) return
      const sessionID = String(input.sessionID)
      let kinds = {}
      try { kinds = (deps.kinds && (await deps.kinds(sessionID))) || {} } catch {}
      const items = inhItems(input, kinds, deps.mailCall)
      // the turn: the user's last message; a new one starts a new turn
      let user = -1
      input.messages.forEach((m, i) => { if (m && m.role === "user") user = i })
      const userKey = user >= 0 ? String(input.messages[user].id || user) + ":" + inhHash(JSON.stringify(input.messages[user].content || "")) : ""
      const old = turns.get(sessionID)
      const since = old && old.user === userKey ? old.since : now()
      // a PDF the model got as a file: its text comes from the device later (deps.document)
      const media = (it) => BEL_MEDIA.test(it.text) ? { media: true } : {}
      const shell = belShellSources(input.messages, user)
      // a helper file of the chat stands for the document it came from
      const wrote = belWritten({ messages: input.messages.map((m, i) => i < user ? { ...m, role: "assistant" } : m) })
      const origin = (it) => { const o = it.path ? belHelperOrigin(input.messages, it.path, wrote) : ""; return o ? { origin: o } : {} }
      const sources = [...items.filter((it) => it.art === "inhalt" && it.fresh && it.text && it.text.trim() && (!BEL_MEDIA.test(it.text) || it.path)), ...shell.filter((it) => it.fresh)]
        .map((it, n) => ({ id: "q" + n, source: it.source, name: it.name, path: it.path || "", text: belPageBreaks(belNoHint(it.text)), ...(it.query ? { query: it.query } : {}), ...media(it), ...origin(it) }))
      // what earlier turns of the chat read: candidates as well (operator 2026-12-21), newest first, bounded
      const earlier = belEarlier([...items.filter((it) => it.art === "inhalt" && !it.fresh && it.text && (!BEL_MEDIA.test(it.text) || it.path)), ...shell.filter((it) => !it.fresh)])
        .map((it, n) => ({ id: "f" + n, ...it, text: belPageBreaks(belNoHint(it.text)), ...media(it), ...origin(it) }))
      turns.delete(sessionID)
      let clear = true
      try { clear = deps.clear ? Boolean(await deps.clear(input)) : true } catch { clear = true }
      // »Belege automatisch prüfen: Bei Recherchen«: whether this round loaded the skill recherche or belege
      // »Bei Recherchen«: the round loaded the skill recherche or belege, or it read sources (files,
      // knowledge, web) – the models seldom load the skill (mac/win-test, Beta 268)
      const research = belSkillUsed(input.messages.slice(user + 1)) || sources.length > 0
      turns.set(sessionID, { user: userKey, since, sources, earlier, written: belWritten(input), clear, research })
      limit(turns)
      // the round's sources for the Prüfer (»Gründlich prüfen«), as they went to the model
      if (deps.rounds && sources.length) {
        deps.rounds.set(sessionID, sources.filter((s) => !s.media).map((s) => ({ name: s.name || s.source || "", path: s.path || "", text: s.text })))
        if (deps.rounds.size > 300) deps.rounds.delete(deps.rounds.keys().next().value)
      }
    } catch {}
  }

  async function ask(kind, items, signal) {
    const answer = await deps.request({ kind, items }, signal)
    if (!answer || answer.status !== 200 || !answer.body || typeof answer.body !== "object") throw new Error("router " + (answer && answer.status))
    if (answer.body.decision === "off") return null
    if (!answer.body.results || typeof answer.body.results !== "object") throw new Error("results")
    return answer.body.results
  }

  // the router in batches: at most BEL_PARALLEL calls of ≤ BEL_BATCH items at a time. A batch that
  // did not come back (stopped, failed) leaves its ids out; none came back → throws; router off → null
  async function askMany(kind, items, signal) {
    if (!items.length) return {}
    const chunks = []
    for (let i = 0; i < items.length; i += BEL_BATCH) chunks.push(items.slice(i, i + BEL_BATCH))
    const results = {}
    let ok = 0, off = false, error = null, next = 0
    const worker = async () => {
      while (next < chunks.length && !signal.aborted && !off) {
        const chunk = chunks[next++]
        try {
          const got = await ask(kind, chunk, signal)
          if (got === null) { off = true; return }
          Object.assign(results, got)
          ok++
        } catch (e) { error = e }
      }
    }
    await Promise.all(Array.from({ length: Math.min(BEL_PARALLEL, chunks.length) }, worker))
    if (off) return null
    if (!ok) throw error || new Error("abort")
    return results
  }

  // the sentences of the answer and of the files the turn wrote (.docx, .md, .txt, .pptx, .pdf), masked
  // in one call with the sources the device read itself; the router says which sentences are claims.
  // → {sources, items: [{key, ord, text, p (null: unknown), datei?, stelle?}], sourceless, off}
  async function prepareClaims(sessionID, turn, answer, signal, written) {
    const clear = turn.clear !== false
    // a PDF read as a file: its text from the device (as clear text, masked by the vault below)
    const resolved = await Promise.all([...turn.sources, ...(turn.earlier || [])].map(async (s) => {
      if (!s.media) return s
      if (!deps.document) return null
      let text = null
      try { text = await deps.document(sessionID, s.path, signal) } catch { text = null }
      return typeof text === "string" && text.trim() ? { ...s, media: false, text, device: true } : null
    }))
    if (signal.aborted) throw new Error("abort")
    const all = resolved.filter(Boolean)
    // nothing read in the chat at all: only the sentences that could state a fact go out (none: no call)
    const sourceless = !all.length
    // the files the turn wrote (with sources only: there is nothing to hold them against otherwise)
    const blocks = []
    // a file the turn read as well (the model changed it): its own text would back every sentence
    const norm = (f) => String(f || "").replace(/\\/g, "/").replace(/^\.\//, "")
    const readToo = (file) => all.some((x) => x.path && (norm(file) === norm(x.path) || norm(file).endsWith("/" + norm(x.path))))
    if (!sourceless && written && written.length && (deps.fileText || deps.document || deps.cells)) {
      const texts = await Promise.all(written.filter((f) => !readToo(f)).slice(0, BEL_FILE_CLAIM_FILES).map(async (file) => {
        // a workbook: its numbers with row and column title (»Umsatz Q3 2026: 4,35«, »Blatt!B6«)
        if (BEL_CELL_EXT.test(file)) {
          let cells = null
          try { cells = deps.cells ? await deps.cells(sessionID, file, signal) : null } catch { cells = null }
          return { file, cells: Array.isArray(cells) ? cells : [] }
        }
        let text = null
        try { text = deps.fileText ? await deps.fileText(sessionID, file, signal) : await deps.document(sessionID, file, signal) } catch { text = null }
        return { file, text }
      }))
      texts.forEach((t, f) => {
        if (t.cells) for (const c of t.cells) { if (c && typeof c.text === "string" && c.text.trim()) blocks.push({ text: c.text, stelle: (c.blatt ? c.blatt + "!" : "") + (c.zelle || ""), cell: true, file: t.file, f }) }
        else if (typeof t.text === "string" && t.text.trim()) for (const b of belFileBlocks(t.text, t.file)) blocks.push({ ...b, file: t.file, f })
      })
    }
    if (signal.aborted) throw new Error("abort")
    // masked: the sources as they went to the model (cloud with protection) or by the vault (clear).
    // What the device read itself (a PDF the model got as a file) never went through the protection:
    // the vault's full search, in ONE call with the answer – the answer names what the PDF says
    // (»Hans Peter Wimmer«), and only one call gives both the same placeholder (Beta 257: the name
    // stayed in clear in the answer, masked in the PDF, the claim was »ohne«). The files the turn
    // wrote come from the device as well: in the same call.
    const sourceTexts = all.filter((s) => !s.device).map((s) => s.text)
    const deviceTexts = all.filter((s) => s.device).map((s) => s.text)
    const together = clear || deviceTexts.length > 0 || blocks.length > 0
    let maskedAnswer, deviceMasked = [], otherMasked = sourceTexts, blocksMasked = []
    if (together) {
      const first = [answer.text, ...deviceTexts, ...blocks.map((b) => b.text), ...(clear ? sourceTexts : [])]
      const got = await deps.mask(sessionID, first, true)
      if (!Array.isArray(got) || got.length !== first.length) throw new Error("mask")
      maskedAnswer = String(got[0])
      deviceMasked = got.slice(1, 1 + deviceTexts.length)
      blocksMasked = got.slice(1 + deviceTexts.length, 1 + deviceTexts.length + blocks.length)
      if (clear) otherMasked = got.slice(1 + deviceTexts.length + blocks.length)
    } else {
      const got = await deps.mask(sessionID, [answer.text], false)
      if (!Array.isArray(got) || got.length !== 1) throw new Error("mask")
      maskedAnswer = String(got[0])
    }
    let k = 0, d = 0
    const sources = all.map((s) => ({ ...s, text: String(s.device ? deviceMasked[d++] : otherMasked[k++]) }))
    if (signal.aborted) throw new Error("abort")
    const said = (one) => ({ text: zitate ? one.text : one.mit, ...(one.zitate.length ? { mit: one.mit, zitate: one.zitate } : {}) })
    const items = belStatements(maskedAnswer).map((one, i) => ({ key: "s" + i, ord: i, ...said(one) }))
    let n = 0
    blocks.forEach((b, j) => {
      for (const one of b.cell ? [String(blocksMasked[j] || "").trim()].filter(Boolean).map((text) => ({ text, mit: text, zitate: [] })) : belStatements(String(blocksMasked[j] || ""))) {
        items.push({ key: "d" + b.f + "s" + n, ord: 100000 * (b.f + 1) + n, ...said(one), datei: b.file, ...(b.stelle ? { stelle: b.stelle } : {}) })
        n++
      }
    })
    if (!items.length) return { sources, items: [], sourceless, off: false }
    // with sources a sentence with a figure, date or placeholder is a claim without asking; without
    // any, the router decides for every candidate (»Ich habe 3 Vorschläge« states no fact)
    const rest = items.filter((one) => {
      one.obvious = Boolean(one.zitate) || (!sourceless && belObviousClaim(one.text))
      if (one.obvious) one.p = 1
      // the quick check asks only for an origin: a sentence without a figure, date or name is not
      // asked for one (»Beträge sind in Abrechnungswährung«, Bank 22.12.2026) – »Gründlich prüfen« does
      return !one.obvious && ((!sourceless && !zitate) || belFactCandidate(one.text))
    })
    if (sourceless && !rest.length && !items.some((one) => one.obvious)) return { sources, items: [], sourceless, off: false }
    let ps = {}
    if (rest.length) {
      const got = await askMany("aussagen", rest.map((one) => ({ id: one.key, text: one.text })), signal)
      if (got === null) return { sources, items: [], sourceless, off: true }
      ps = got
    }
    for (const one of rest) one.p = ps[one.key] ? Number(ps[one.key].p) || 0 : null
    return { sources, items: items.filter((one) => one.p === null || one.p >= BEL_CLAIM_P), sourceless, off: false }
  }

  // which claims go first: per text (the answer, each file) the BEL_MAX_CLAIMS most likely ones
  function belFirst(items) {
    const units = new Map()
    for (const one of items) {
      if (one.p === null) continue
      const u = one.datei || ""
      if (!units.has(u)) units.set(u, [])
      units.get(u).push(one)
    }
    const out = []
    for (const list of units.values()) out.push(...list.sort((a, b) => b.p - a.p || a.ord - b.ord).slice(0, BEL_MAX_CLAIMS))
    return out.sort((a, b) => a.ord - b.ord)
  }

  // the claims judged against the sources: their candidates, »stuetzt« per passage in batches.
  // → [claim]; a claim whose passages got no answer is »offen« (not checked); null: router off
  async function judgeClaims(list, sources, signal) {
    // the candidates; a claim that names its source (»Laut Quartalsbericht …«) gets that source's best
    // passage as well, whether or not it ranked
    const claims = list.map((s, n) => {
      const named = belNamed(s.text, sources)
      const passages = belCandidates(s.text, sources)
      if (named.size && !passages.some((p) => named.has(p.source))) passages.push(...belCandidates(s.text, sources.filter((x) => named.has(x.id)), 1))
      return { id: "a" + n, text: s.text, named, passages, item: s }
    })
    // each passage judged on its own: one source may back a claim another contradicts (Beta 257: the
    // docx's 4,53 backed it, the PDF's 4,35 contradicted it – the quote came from the docx)
    const asked = []
    claims.forEach((c) => c.passages.forEach((p, j) => asked.push({ id: c.id + "p" + j, claim: c.text, passages: [p.text] })))
    let support = {}
    if (asked.length && !signal.aborted) {
      let got
      // stopped at the time limit before anything came back: the claims stay »nicht geprüft«
      try { got = await askMany("stuetzt", asked, signal) } catch (e) { if (!signal.aborted) throw e; got = {} }
      if (got === null) return null
      support = got
    }
    const whole = (p) => { const src = sources.find((x) => x.id === p.source); return src ? belPassageText(src.text) : "" }
    const quoteOf = (c, p, status) => {
      const source = sources.find((x) => x.id === p.source)
      if (!source) return null
      const q = belQuote(c.text, source.text, { ...p, text: p.raw || p.text })
      if (!q) return null
      const note = status === "belegt" ? belYearNote(c.text, q.text, source.text) : ""
      return { ...q, name: source.name, path: source.path, source: source.source, ...(source.origin ? { origin: source.origin } : {}), ...(note ? { kontext: note } : {}) }
    }
    // the pre-check beside the router (shadow mode): marked on the claim, counted by belVorTally
    const out = claims.map((c) => {
      const r = judgeOne(c)
      if (c.passages.length) r[BEL_VOR] = c.passages.some((p) => { try { return belVorpruefung(c.text, p.text, whole(p)) } catch { return false } })
      return r
    })
    return out
    function judgeOne(c) {
      // its passages were asked, no answer came back (stopped, router busy): not checked
      if (c.passages.length && !c.passages.some((p, j) => support[c.id + "p" + j])) return { ...belItemBase(c.item), status: "offen" }
      const judged = c.passages.map((p, j) => {
        const result = support[c.id + "p" + j]
        const guard = belGuard(c.text, p.text, whole(p))
        // word for word in the source: backed unless the router sees a contradiction
        // or every one of at least three figures, dates and times stands in the passage and the router
        // leans to »gestuetzt« (Beta 262: a calendar line against the tool's JSON – date, start and end
        // all there, Clef 0.5–0.8 on the JSON form)
        const facts = guard && result && result.choice === "gestuetzt" && (Number((result.p || {}).gestuetzt) || 0) >= BEL_DOUBT[0]
          && belFacts(c.text).length >= 3 && belFacts(c.text).some((f) => f.kind === "zeit" || f.kind === "datum")
        const status = result && guard && result.choice !== "widersprochen" && (belVerbatim(c.text, p.text) || facts) ? "belegt"
          : result ? belVerdict(result, guard) : "ohne"
        return { p, result, status }
      }).filter((x) => x.result)
      if (!judged.length) return { ...belItemBase(c.item), status: "ohne" }
      // a named source decides; else a contradiction outweighs a backing source (both are shown)
      const named = judged.filter((x) => c.named.has(x.p.source))
      const deciding = named.length ? named : judged
      let pick = deciding.find((x) => x.status === "widerspruch") || deciding.find((x) => x.status === "belegt") || deciding[0]
      // a claim that sets two sources side by side (»laut bericht.docx 4,53, während quartalsbericht.pdf
      // 4,35 nennt«, Beta 257 knopf-gruendlich and streifen-widerspruch): no single passage holds every
      // figure, so the guard failed for each. Backed by passages of two sources together, it is belegt;
      // the second one is shown beside it.
      let pair = null
      if (pick.status === "ohne") {
        const backing = judged.filter((x) => x.result.choice === "gestuetzt" && (Number((x.result.p || {}).gestuetzt) || 0) >= BEL_SUPPORT_P)
        const bySource = []
        for (const x of backing) if (!bySource.some((y) => y.p.source === x.p.source)) bySource.push(x)
        if (bySource.length >= 2 && belFacts(c.text).length && belGuard(c.text, bySource.map((x) => x.p.text).join("\n"), bySource.map((x) => whole(x.p)).join("\n"))) {
          pick = { ...bySource[0], status: "belegt" }
          pair = { ...bySource[1], status: "belegt" }
        }
      }
      // a claim that sets named sources side by side (Beta 258 streifen-widerspruch: »Laut
      // Quartalsbericht … 4,35 Mio. Euro; in bericht.docx stehen abweichend 4,53 Mio. Euro.« was a
      // Widerspruch with the docx's own passage – each passage contradicts the other half). Each part
      // is held against its own source: every figure there → belegt, with both sources; a part whose
      // figures are not in its source while the router sees a contradiction there → Widerspruch with
      // that source's passage (»Laut Quartalsbericht … 4,53« shows the PDF's 4,35).
      const parts = belNamedParts(c.text, sources).filter((part) => belFacts(part.text).length)
      if (parts.length >= 2) {
        const src = (id) => sources.find((x) => x.id === id)
        // a figure worked out from the others (a difference, a sum, a change in per cent) is no
        // claim about one source
        const facts = belFacts(c.text)
        const derived = facts.filter((f) => belDerived(f, facts))
        // and a bare small whole number (»3 und 5«, »2 Quellen«) is no figure of a source either
        const bare = facts.filter((f) => f.kind === "zahl" && !f.unit && !f.scale && !f.decimals && !f.year && Math.abs(f.value) < 10)
        const own = (text) => {
          let t = String(text)
          for (const f of derived) if (f.text) t = t.split(f.text).join(" ")
          for (const f of bare) if (f.text) t = t.replace(new RegExp("(?<![\\d.,])" + f.text.trim().replace(/[.*+?^${}()|[\]\\]/g, "\\$&") + "(?![\\d.,]\\d)", "g"), " ")
          return t
        }
        const checked = parts.map((part) => {
          // of the sources named here, the one that holds the part's figures
          const ids = (part.ids || [part.id]).filter((id) => src(id))
          const holds = (id) => { const all = belPassageText(src(id).text); return belFacts(own(part.text)).length ? belGuard(own(part.text), all, all) : false }
          const id = ids.find(holds) || ids.find((x) => src(x).source !== "befehl") || ids[0]
          const source = id ? src(id) : null
          const all = source ? belPassageText(source.text) : ""
          const ok = Boolean(source) && holds(id)
          part = { ...part, id, text: part.text }
          const at = judged.filter((x) => x.p.source === part.id)
          const passage = (ok ? at.find((x) => belGuard(part.text, x.p.text, all)) : at.find((x) => x.status === "widerspruch" || x.result.choice === "widersprochen"))
            || (source ? { p: belCandidates(part.text, [source], 1)[0] } : null)
          return { part, ok, passage, against: at.some((x) => x.result.choice === "widersprochen" && (Number((x.result.p || {}).widersprochen) || 0) >= BEL_CONTRA_P) }
        })
        const wrong = checked.find((x) => !x.ok && x.against && x.passage && x.passage.p)
        if (wrong) {
          pick = { ...wrong.passage, status: "widerspruch", result: wrong.passage.result || pick.result }
          const right = checked.find((x) => x.ok && x.passage && x.passage.p)
          pair = right ? { ...right.passage, status: "belegt", segment: right.part.text } : null
          pick.segment = wrong.part.text
        } else if (checked.every((x) => x.ok && x.passage && x.passage.p)) {
          pick = { ...checked[0].passage, status: "belegt", result: checked[0].passage.result || pick.result, segment: checked[0].part.text }
          pair = { ...checked[1].passage, status: "belegt", segment: checked[1].part.text }
        }
      }
      const status = pick.status
      // unsure (the chosen class between 0.5 and 0.8): kept masked for the second opinion of the
      // detailed check; never shown
      let doubt = null
      const chosen = pick.result ? Number((pick.result.p || {})[pick.result.choice]) || 0 : 0
      if (chosen >= BEL_DOUBT[0] && chosen < BEL_DOUBT[1]) doubt = { claim: c.text, passages: c.passages.map((p) => p.text), choice: String(pick.result.choice || "") }
      const quote = status !== "ohne" ? quoteOf(pick.segment ? { ...c, text: pick.segment } : c, pick.p, status) : null
      // the other side: what another source says (backs it where one contradicts, or the reverse)
      const other = pair || (status === "ohne" ? null : judged.find((x) => x !== pick && x.status !== "ohne" && x.status !== status && x.p.source !== pick.p.source))
      const also = other ? quoteOf(other.segment ? { ...c, text: other.segment } : c, other.p, other.status) : null
      return { ...belItemBase(c.item), status, ...(quote ? { quote } : {}), ...(also ? { auch: { ...also, status: other.status } } : {}), ...(doubt ? { zweifel: doubt } : {}) }
    }
  }

  async function checkClaims(sessionID, turn, answer, signal, written) {
    const prepared = await prepareClaims(sessionID, turn, answer, signal, zitate ? [] : written)
    const { sources, items, sourceless } = prepared
    if (prepared.off) return { claims: [], off: true }
    if (!items.length) return { claims: [], off: false, sourceless }
    // the quick check (Beta 266): does each claim name its origin – every claim, no router call
    // beyond the claims' sorting above; whether the source backs it is »Gründlich prüfen«
    if (zitate) {
      // also what this turn wrote: a sentence that names it is not »Quelle nicht gelesen« (both VMs, Beta 291)
      const known = [...(sources || []), ...[...(turn.chatFiles || []), ...(written || [])].map((path) => ({ path }))]
      const status = (text) => {
        if (!sourceless) return belCiteStatus(text, known)
        // nothing read this round: a claim naming a file the chat read before still names its origin
        const c = belCitation(text)
        return c.cited && c.files.length && (turn.chatFiles || []).length ? belCiteStatus(text, known) : "ohne"
      }
      // a claim whose figures all stand in what the chat read or asked (a table from a query, its
      // rounded sums, the query's own conditions) has its origin, named or not (Bank, 22.12.2026:
      // 28 rows of a TAMBAS table »ohne Quellenangabe«); only on the device, no router
      const pool = sourceless ? null : belFactPool([...(sources || []), ...(turn.sources || []).filter((s) => s.query).map((s) => ({ text: s.query }))])
      const claims = items.filter((one) => one.p !== null).map((one) => {
        if (one.zitate) {
          const checked = one.zitate.map((z) => belCheckCitation(z, sources || [], known))
          return { ...belItemBase(one), status: belCitedStatus(checked), zitate: checked }
        }
        const s = belOwnProduct(one.text) ? "zitiert" : status(one.text)
        return { ...belItemBase(one), status: s === "ohne" && pool && belFromPool(one.text, pool) ? "zitiert" : s }
      })
      return { claims, off: false, sourceless }
    }
    const first = belFirst(items)
    const judged = first.length ? await judgeClaims(first, sources, signal) : []
    if (judged === null) return { claims: [], off: true }
    const done = new Map(judged.map((c) => [c.id, c]))
    const claims = items.map((one) => done.get(one.key) || { ...belItemBase(one), status: "offen" })
    // what was not checked yet: kept for »Alle prüfen« (masked, on this device only)
    const open = items.filter((one) => !done.has(one.key) || done.get(one.key).status === "offen")
    return { claims, off: false, sourceless, keep: open.length ? { sources, open } : null }
  }

  // the files the turn produced (once per turn)
  async function changedFiles(sessionID, turn) {
    if (!deps.files) return []
    try { return ((await deps.files(sessionID, turn.since, turn.written)) || []).map(String) } catch { return [] }
  }

  async function checkFiles(files, signal) {
    if (!deps.script) return []
    files = files.filter((f) => BEL_FILE_EXT.test(String(f))).slice(0, BEL_FILES)
    const out = []
    for (const file of files) {
      if (signal.aborted) break
      try {
        const result = await deps.script(file, signal)
        if (!result || !Array.isArray(result.befunde)) { out.push({ file, status: "nicht-geprueft", befunde: [] }); continue }
        out.push({ file, status: "fertig", befunde: result.befunde.slice(0, 20).map((b) => ({ text: String(b.text || ""), where: String(b.where || ""), art: String(b.art || "") })) })
      } catch {
        out.push({ file, status: "nicht-geprueft", befunde: [] })
      }
    }
    return out
  }

  // for the display, on this device only: placeholders back, a helper file's or text version's path
  // turned into its document's
  async function present(id, claims) {
    if (deps.restore) {
      try {
        const texts = []
        for (const c of claims) { texts.push(c.text); if (c.quote) texts.push(c.quote.text); if (c.auch) texts.push(c.auch.text); for (const z of c.zitate || []) texts.push(z.text || "", z.name, z.teil) }
        const back = texts.length ? await deps.restore(id, texts) : []
        if (Array.isArray(back) && back.length === texts.length) {
          let k = 0
          for (const c of claims) { c.text = String(back[k++]); if (c.quote) c.quote.text = String(back[k++]); if (c.auch) c.auch.text = String(back[k++]); for (const z of c.zitate || []) { const t = String(back[k++]); if (t) z.text = t; z.name = String(back[k++]); z.teil = String(back[k++]) } }
        }
      } catch {}
    }
    for (const c of claims) for (const q of [c.quote, c.auch, ...(c.zitate || [])]) if (q && q.path) {
      const before = q.path
      // a helper file of the chat: its document (relative to the chat's folder, the part before
      // .opencode); a document's text version (.opencode/files/<name>.<8 hex>.md): its original
      if (q.origin) {
        const o = String(q.origin)
        const home = String(q.path).replace(/[\\/]\.opencode[\\/].*$/, "")
        q.path = /^([a-z]:)?[\\/]/i.test(o) || home === q.path ? o : home + (home.includes("\\") ? "\\" : "/") + o.replace(/^\.[\\/]/, "")
        delete q.origin
      } else if (deps.original) {
        try { const o = deps.original(q.path); if (o) q.path = o } catch {}
      }
      // the name shown is the file's own (Beta 257: »quartalsbericht.45e331fd.md, S. 2« for the PDF)
      if (q.path !== before) {
        const own = String(q.path).split(/[\\/]/).pop()
        // `wie`: as the answer wrote it, by which the window finds the number (a text version's name, Beta 318)
        if (q.stand && q.name && q.name !== own) q.wie = q.name
        q.name = own
      }
    }
  }

  // a cited file a command read has no path in the sources: its place on the device, so that the card can
  // open it (deps.place: the file in the chat's folder, or "" when it is not there)
  async function placed(id, claims, files) {
    if (!deps.place) return
    const base = (f) => String(f || "").replace(/\\/g, "/").split("/").pop().toLowerCase()
    for (const c of claims) for (const z of c.zitate || []) {
      if (z.path || z.adresse || z.stand === "ungelesen") continue
      const file = (files || []).find((f) => base(f) === base(z.name))
      if (!file) continue
      try { const full = await deps.place(id, file); if (full) z.path = full } catch {}
    }
  }

  // how much of the answer was checked: »N von M Aussagen geprüft«
  function coverage(entry) {
    const all = (entry.aussagen || []).length
    const open = (entry.aussagen || []).filter((c) => c.status === "offen").length
    entry.geprueft = all - open
    entry.gesamt = all
  }

  const kept = deps.kept && typeof deps.kept.get === "function" ? deps.kept : new Map()   // chat + answer → {sources, open, entry}: what »Alle prüfen« still checks

  /** The turn ended: check it, write the result. Resolves to the entry (null: nothing to check). */
  async function finished(sessionID, how) {
    const id = String(sessionID || "")
    const turn = turns.get(id)
    if (!turn) return null
    // the switch (»Belege automatisch prüfen«, »In diesem Chat prüfen«; deps.chatOn): asked once the
    // answer is known (its round's sources pinned for »Gründlich prüfen« all the same); off – the turn
    // is kept, unchecked; catchUp checks it then
    const gate = Boolean(deps.chatOn) && !(how && how.force)
    if (!gate) turns.delete(id)
    const sourceless = !turn.sources.length && !(turn.earlier || []).length
    const controller = new AbortController()
    if (!running.has(id)) running.set(id, new Set())
    running.get(id).add(controller)
    limit(running)
    let entry = null
    // the whole check is bounded: after totalMs everything stops and the answer is »nicht geprüft«
    const started = Date.now()
    const left = () => Math.max(1, totalMs - (Date.now() - started))
    const overall = setTimeout(() => controller.abort(), totalMs)
    const stopped = new Promise((_, reject) => controller.signal.addEventListener("abort", () => reject(new Error("timeout")), { once: true }))
    stopped.catch(() => {})
    try {
      let stored = null
      if (how && Array.isArray(how.stored)) stored = how.stored
      else try { stored = await Promise.race([deps.messages(id), stopped]) } catch { stored = null }
      let answer = belAnswer(stored)
      // the end of the turn can be told before its closing message is stored: a few tries more
      for (let n = 0; !answer && !(how && how.stored) && n < 4 && !controller.signal.aborted && left() > 1500; n++) {
        await Promise.race([new Promise((resolve) => setTimeout(resolve, 750)), stopped]).catch(() => {})
        try { stored = await Promise.race([deps.messages(id), stopped]) } catch { stored = null }
        answer = belAnswer(stored)
      }
      if (!answer) return null
      if (deps.rounds && deps.rounds.has(id)) {
        deps.rounds.set(id + " " + answer.messageID, deps.rounds.get(id))
        if (deps.rounds.size > 300) deps.rounds.delete(deps.rounds.keys().next().value)
      }
      if (gate) {
        let on = true
        try { on = (await deps.chatOn(id, { research: Boolean(turn.research) })) !== false } catch { on = true }
        // off: the round is kept per answer as well – a later request of the same session (opencode's
        // summary, small model) replaces the turn (mac/win-test, Beta 269: the catch-up said »ohne Quelle«)
        if (!on) {
          offTurns.set(id + " " + answer.messageID, turn)
          if (offTurns.size > 100) offTurns.delete(offTurns.keys().next().value)
          return null
        }
        if (turns.get(id) === turn) turns.delete(id)
      }
      // files first known: without sources and files nothing at all (no log, no router)
      const changed = await Promise.race([changedFiles(id, turn), stopped]).catch(() => [])
      const fileController = new AbortController()
      const fileTimer = setTimeout(() => fileController.abort(), Math.min(fileTimeoutMs, left()))
      const onAbort = () => fileController.abort()
      controller.signal.addEventListener("abort", onAbort)
      const filesDone = checkFiles(changed, fileController.signal).finally(() => { clearTimeout(fileTimer); controller.signal.removeEventListener("abort", onAbort) })
      // the reports the turn wrote: their claims as well (not the chat's own helper files)
      const written = changed.filter((f) => BEL_FILE_CLAIM_EXT.test(f) && !/[\\/]\.opencode[\\/]/.test(f) && !/(^|[\\/])Prüfbericht [^\\/]*$/.test(f))
      // nothing read in this turn and nothing that could state a fact: files only (no router)
      const skipClaims = !turn.sources.length && !belStatements(answer.text).some((s) => s.zitate.length || (sourceless ? belFactCandidate(s.text) : belObviousClaim(s.text) || belFactCandidate(s.text)))
      if (skipClaims) {
        const dateien = await filesDone
        if (!dateien.length) return null
        entry = { kind: "pruefung", messageID: answer.messageID, status: "fertig", counts: belCounts([]), aussagen: [], dateien }
      } else {
        try { if (deps.emit) deps.emit(id, { messageID: answer.messageID, state: "laeuft" }) } catch {}
        // at the time limit no new router call starts and the ones running stop; what came back counts
        // (the rest is »nicht geprüft«), a moment later everything stops
        const claimController = new AbortController()
        const timer = setTimeout(() => claimController.abort(), Math.max(1, Math.min(timeoutMs, left() - BEL_GRACE_MS)))
        let hardTimer = null
        const hard = new Promise((_, reject) => {
          const go = () => reject(new Error("timeout"))
          controller.signal.addEventListener("abort", go, { once: true })
          claimController.signal.addEventListener("abort", () => { hardTimer = setTimeout(go, BEL_GRACE_MS) }, { once: true })
        })
        hard.catch(() => {})
        const onStop = () => claimController.abort()
        controller.signal.addEventListener("abort", onStop, { once: true })
        let claims = [], failed = false, off = false, keep = null
        try {
          turn.chatFiles = belChatFiles(stored)
          const helpers = belHelperSessions(stored).filter((one) => one !== id)
          if (helpers.length) {
            const read = await Promise.race([Promise.all(helpers.map((one) => Promise.resolve(deps.messages(one)).then(belChatFiles, () => []))), new Promise((done) => setTimeout(() => done([]), 3000))])
            turn.chatFiles = [...new Set([...turn.chatFiles, ...read.flat()])]
          }
          const done = await Promise.race([checkClaims(id, turn, answer, claimController.signal, written), hard])
          claims = done.claims
          off = done.off
          keep = done.keep || null
        } catch {
          failed = true
        } finally {
          clearTimeout(timer)
          clearTimeout(hardTimer)
          controller.signal.removeEventListener("abort", onStop)
        }
        const dateien = await filesDone
        // a turn that read nothing: only claims make an entry (a chat answer without facts stays free)
        if (sourceless && !failed && !claims.length && !dateien.length) {
          try { if (deps.emit) deps.emit(id, { messageID: answer.messageID, state: "aus" }) } catch {}
          return null
        }
        if (off && !dateien.length) {
          // switched off in the router (no check model): nothing to show
          try { if (deps.emit) deps.emit(id, { messageID: answer.messageID, state: "aus" }) } catch {}
          return null
        }
        if (!failed) await present(id, claims)
        if (!failed) await placed(id, claims, turn.chatFiles)
        entry = failed
          ? { kind: "pruefung", messageID: answer.messageID, status: "nicht-geprueft", counts: belCounts([]), aussagen: [], dateien }
          : { kind: "pruefung", messageID: answer.messageID, status: "fertig", counts: belCounts(claims), aussagen: claims, dateien, ...(sourceless && !claims.some((c) => c.status !== "ohne") ? { quellenlos: true } : {}), ...(zitate ? { art: "zitate" } : {}) }
        if (!failed) coverage(entry)
        // the pre-check's counters (numbers only, no texts)
        const vor = belVorTally(claims)
        if (!failed && vor.geprueft) entry.vorpruefung = vor
        if (keep && !failed) {
          kept.set(id + " " + answer.messageID, { ...keep, entry })
          if (kept.size > BEL_KEEP) kept.delete(kept.keys().next().value)
        }
      }
      entry.summary = belSummary(entry)
      // the size of the material for the cost of »Gründlich prüfen« (the files the Prüfer will read)
      entry.umfang = answer.text.length + [...turn.sources, ...(turn.earlier || [])].reduce((n, s) => n + String(s.text || "").length, 0)
      for (const f of entry.dateien || []) { try { entry.umfang += Number(deps.size && deps.size(f.file)) || 0 } catch {} }
      const read = [...new Set([...turn.sources, ...(turn.earlier || [])].map((s) => s.path).filter(Boolean))]
      if (read.length) entry.quellen = read.slice(0, 20).map((file) => { try { return (deps.original && deps.original(file)) || file } catch { return file } })
      try { deps.log(id, entry) } catch {}
      // the rest of a long answer: on its own, right away (the popover shows »wird geprüft …«);
      // »Alle prüfen« stays for what this leaves (time limit, router busy) and very long answers
      const rest = kept.get(id + " " + answer.messageID)
      if (rest && deps.autoAll !== false && rest.open && rest.open.length && rest.open.length <= BEL_AUTO_REST) {
        Promise.resolve().then(() => all(id, answer.messageID)).catch(() => {})
      }
      return entry
    } finally {
      clearTimeout(overall)
      const set = running.get(id)
      if (set) { set.delete(controller); if (!set.size) running.delete(id) }
    }
  }

  /**
   * »In diesem Chat prüfen« switched on, or »Belege prüfen« under an answer not checked: that
   * answer's round (messageID; without it the newest) is checked now – the kept turn when it is the
   * newest, else the stored chat cut after that round and taken anew (remember). → {ok, geprueft}
   * (ok false: no such answer).
   */
  async function catchUp(sessionID, messageID) {
    const id = String(sessionID || "")
    const mid = String(messageID || "")
    // the newest answer, its round still kept: as it was (the window names the answer: when it is the
    // newest, the kept round is that one – win-test, Beta 268: rebuilt from the stored chat it had no
    // sources and every claim was »ohne Quelle«)
    let newestID = ""
    try { const a = belAnswer(await deps.messages(id)); newestID = a ? a.messageID : "" } catch {}
    // »In diesem Chat prüfen« switched off and on again: the newest answer has its check already –
    // nothing to run, the window shows it again (both VMs, Beta 287: checked anew, its entry was taken
    // for a duplicate and »Belege werden geprüft …« stayed)
    if (!mid && newestID && deps.checked && deps.checked(id, newestID)) return { ok: true, geprueft: true }
    // the round kept when its answer was not checked: as it was
    const keptTurn = offTurns.get(id + " " + (mid || newestID))
    if (keptTurn) {
      offTurns.delete(id + " " + (mid || newestID))
      const was = turns.get(id)
      turns.set(id, keptTurn)
      let entry = null
      if ((mid || newestID) === newestID) entry = await finished(id, { force: true })
      else {
        let stored = null
        try { stored = await deps.messages(id) } catch { stored = null }
        const list = Array.isArray(stored) ? stored : []
        const at = list.findIndex((m) => belMessageID(m) === mid)
        let end = at + 1
        while (end < list.length && belRole(list[end]) !== "user") end++
        entry = await finished(id, { force: true, stored: list.slice(0, end) })
      }
      if (was && was !== keptTurn && !turns.has(id)) turns.set(id, was)
      return { ok: true, geprueft: Boolean(entry) }
    }
    if (turns.has(id) && (!mid || mid === newestID)) {
      const entry = await finished(id, { force: true })
      return { ok: true, geprueft: Boolean(entry) }
    }
    // else from the stored chat: cut after that answer's round, the round taken anew
    let stored = null
    try { stored = await deps.messages(id) } catch { stored = null }
    const list = Array.isArray(stored) ? stored : []
    const at = mid ? list.findIndex((m) => belMessageID(m) === mid) : list.length - 1
    if (at < 0) return { ok: false }
    let end = at + 1
    while (end < list.length && belRole(list[end]) !== "user") end++
    const slice = list.slice(0, end)
    if (!belAnswer(slice)) return { ok: false }
    const was = turns.get(id)
    turns.delete(id)
    await remember({ sessionID: id, messages: belStoredRequest(slice) })
    if (!turns.has(id)) { if (was) turns.set(id, was); return { ok: false } }
    // the sources the round had while it ran (pinned per answer) win over the rebuilt ones
    const pinned = deps.rounds && mid ? deps.rounds.get(id + " " + mid) : null
    if (pinned && pinned.length) {
      const t2 = turns.get(id)
      t2.sources = pinned.map((s, n) => ({ id: "q" + n, source: "datei", name: s.name, path: s.path, text: s.text }))
    }
    const entry = await finished(id, { force: true, stored: slice })
    // the newest round, kept unchecked, stays kept when an older one was checked
    const newest = belAnswer(list)
    if (was && newest && newest.messageID !== (entry ? entry.messageID : belAnswer(slice).messageID)) turns.set(id, was)
    return { ok: true, geprueft: Boolean(entry) }
  }

  /**
   * »Alle prüfen«: the claims of an answer the check after it left open, within BEL_ALL_MS (no cost
   * question: the router's check model); what remains is »nicht geprüft«. The answer's entry is
   * written again (the newest entry of an answer counts). → {ok} (false: nothing kept for it – the
   * check ran in an earlier run of opencode, or everything is checked).
   */
  async function all(sessionID, messageID) {
    const id = String(sessionID || ""), mid = String(messageID || "")
    const key = id + " " + mid
    const k = kept.get(key)
    if (!k) return { ok: false }
    if (k.busy) return { ok: true, laeuft: true }
    k.busy = true
    try { if (deps.emit) deps.emit(id, { messageID: mid, state: "laeuft" }) } catch {}
    const controller = new AbortController()
    const timer = setTimeout(() => controller.abort(), Math.max(1, allMs - BEL_GRACE_MS))
    let hardTimer = null
    const hard = new Promise((_, reject) => { hardTimer = setTimeout(() => reject(new Error("timeout")), allMs) })
    hard.catch(() => {})
    let judged = [], dropped = new Set()
    try {
      await Promise.race([(async () => {
        // sentences the router had not yet judged: claims or not
        const unknown = k.open.filter((o) => o.p === null)
        if (unknown.length) {
          let got = {}
          try { got = (await askMany("aussagen", unknown.map((o) => ({ id: o.key, text: o.text })), controller.signal)) || {} } catch { got = {} }
          for (const o of unknown) if (got[o.key]) o.p = Number(got[o.key].p) || 0
        }
        for (const o of k.open) if (o.p !== null && o.p < BEL_CLAIM_P) dropped.add(o.key)
        const list = k.open.filter((o) => o.p !== null && o.p >= BEL_CLAIM_P).sort((a, b) => a.ord - b.ord)
        if (list.length && !controller.signal.aborted) judged = (await judgeClaims(list, k.sources, controller.signal)) || []
      })(), hard])
    } catch {}
    clearTimeout(timer)
    clearTimeout(hardTimer)
    judged = judged.filter((c) => c.status !== "offen")
    const vor = belVorTally(judged, k.entry.vorpruefung)
    await present(id, judged)
    const done = new Map(judged.map((c) => [c.id, c]))
    const entry = { ...k.entry, aussagen: (k.entry.aussagen || []).filter((c) => !dropped.has(c.id)).map((c) => done.get(c.id) || c), alle: true }
    delete entry.at
    entry.counts = belCounts(entry.aussagen)
    coverage(entry)
    if (vor.geprueft) entry.vorpruefung = vor
    entry.summary = belSummary(entry)
    kept.delete(key)
    try { deps.log(id, entry, { update: true }) } catch {}
    return { ok: true }
  }

  return {
    remember,
    finished,
    catchUp,
    all,
    /** the chat's checks that still run, all stopped (the chat is gone); a new turn does NOT stop them */
    cancel(sessionID) { const set = running.get(String(sessionID)); if (set) for (const c of set) c.abort() },
    /** how many checks of the chat run now */
    runningCount: (sessionID) => (running.get(String(sessionID)) || { size: 0 }).size,
    turn: (sessionID) => turns.get(String(sessionID)) || null,
  }
}

/** The chat's file of checks: one JSON line each, at most BEL_MAX; writing never throws. */
function createBelegelog(deps) {
  const { fs, root } = deps
  const now = typeof deps.now === "function" ? deps.now : () => Date.now()
  const safe = (id) => String(id || "").replace(/[^A-Za-z0-9_-]/g, "_").slice(0, 120)
  const file = (id) => `${root}/${safe(id)}.jsonl`
  return {
    file,
    append(sessionID, entry) {
      try {
        if (!sessionID || !entry) return null
        const line = { at: new Date(now()).toISOString(), ...entry }
        fs.mkdirSync(root, { recursive: true })
        const target = file(sessionID)
        fs.appendFileSync(target, JSON.stringify(line) + "\n")
        try {
          const lines = fs.readFileSync(target, "utf8").split("\n").filter((l) => l.trim())
          if (lines.length > BEL_MAX) {
            const tmp = `${target}.${typeof process === "undefined" ? 0 : process.pid}.tmp`
            fs.writeFileSync(tmp, lines.slice(-BEL_MAX).join("\n") + "\n")
            fs.renameSync(tmp, target)
          }
        } catch {}
        try { if (deps.emit) void Promise.resolve(deps.emit(String(sessionID), line)).catch(() => {}) } catch {}
        return line
      } catch {
        return null
      }
    },
    read(sessionID) {
      try {
        return fs.readFileSync(file(sessionID), "utf8").split("\n").filter((l) => l.trim())
          .map((l) => { try { return JSON.parse(l) } catch { return null } }).filter(Boolean)
      } catch {
        return []
      }
    },
  }
}

// ---------- Gründlich prüfen (phase 2): the agent »Prüfer« ----------
//
// The user asks for it per answer (button in Brain Agent, /pruefen in the terminal, the skill route
// »prüfe das gründlich«), always after the cost. opencode starts the hidden subagent `pruefer`
// (Lyric, also in Canto chats) in a child session of the chat: the chat's own requests stay as they
// were (a hidden agent is not listed in the subagent tool), only its result comes back. The child
// gets one line, »Prüfauftrag <message id> [files]«; before its first request the plugin writes
// what it needs into the chat's helper folder (createBelegeDetail): the question, the answer, the
// standard check's results with their quotes, the second opinion for the unsure claims and the
// files of the turn. The Prüfer reads that file (masked like every read), runs belege.py and writes
// only into .opencode/work/belege; belege.py puts the report and the annotated copies into the chat.

const BEL_AGENT = "pruefer"
// the Prüfer's model when the router names none for the key (GET /v1/belege-pruefer, router 0.1.342)
const BEL_PRUEFER_DEFAULT = "llmrouter/lyric-4"

/** The router's answer for the key's Prüfer model (a display name such as »Rhapsody«) as opencode's
 *  model of the provider llmrouter: the entry of opencode.json whose key, id or name it is.
 *  Unknown or none: the default (Lyric 4). */
function belPrueferModel(answer, config) {
  const want = String((answer && (answer.model || answer.name)) || "").trim().toLowerCase()
  const models = (((config || {}).provider || {}).llmrouter || {}).models || {}
  if (!want) return BEL_PRUEFER_DEFAULT
  for (const [key, m] of Object.entries(models)) {
    const names = [key, m && m.id, m && m.name].filter(Boolean).map((x) => String(x).toLowerCase())
    if (names.includes(want)) return "llmrouter/" + key
  }
  return BEL_PRUEFER_DEFAULT
}
const BEL_COMMAND = "belege-pruefer"
const BEL_MARK = "<!-- opencode4brain: belege -->"
const BEL_SECOND_MODEL = "openrouter/microsoft/microsoft-decision-1.1"   // the router has no family name for 1.1; »microsoft-decision-1« judged like Clef (live 21.12.)
const BEL_SECOND_MS = 12000
const BEL_TASK = /Prüfauftrag\s+([A-Za-z0-9_-]{1,80})([^\n]*(?:\n[\s\S]*)?)$/

/** The line the child session gets: »Prüfauftrag <id>« (id: the answer's message id or »letzte«). */
function belTaskLine(messageID, files) {
  const id = /^[A-Za-z0-9_-]{1,80}$/.test(String(messageID || "")) ? String(messageID) : "letzte"
  return ["Prüfauftrag " + id, ...(files || []).map((f) => String(f)).filter(Boolean)].join("\n")
}

/** Where the plugin writes the task for the Prüfer, relative to the chat's folder. */
function belTaskFile(id) {
  return ".opencode/work/belege/pruefauftrag-" + String(id).replace(/[^A-Za-z0-9_-]/g, "_") + ".md"
}

/** The text of a message of opencode's stored chat (v2 and v1 shapes). */
function belMessageText(m) {
  if (!m) return ""
  if (typeof m.text === "string") return m.text
  const parts = Array.isArray(m.content) ? m.content : Array.isArray(m.parts) ? m.parts : []
  if (typeof m.content === "string") return m.content
  return parts.filter((p) => p && p.type === "text" && typeof p.text === "string").map((p) => p.text).join("\n")
}

/** The answer to check in the stored chat: the message with that id, or (»letzte«, the skill route
 *  »prüfe das gründlich« runs inside a new turn) the newest answer before the user's latest message.
 *  → {messageID, text (the turn's texts up to it), question} or null. */
function belFindAnswer(messages, id) {
  const list = Array.isArray(messages) ? messages : []
  const role = (m) => (m && (m.type || m.role || (m.info && m.info.role))) || ""
  const mid = (m) => (m && (m.id || (m.info && m.info.id))) || ""
  const hasText = (m) => role(m) === "assistant" && belMessageText(m).trim()
  let at = id && id !== "letzte" ? list.findIndex((m) => mid(m) === id) : -1
  if (at < 0) {
    let lastUser = list.length
    for (let i = list.length - 1; i >= 0; i--) if (role(list[i]) === "user") { lastUser = i; break }
    for (let i = lastUser - 1; i >= 0 && at < 0; i--) if (hasText(list[i])) at = i
    for (let i = list.length - 1; i >= 0 && at < 0; i--) if (hasText(list[i])) at = i
  }
  if (at < 0 || role(list[at]) !== "assistant") return null
  let start = at
  while (start > 0 && role(list[start - 1]) !== "user") start--
  const text = list.slice(start, at + 1).filter(hasText).map(belMessageText).join("\n\n")
  const question = start > 0 ? belMessageText(list[start - 1]) : ""
  return { messageID: mid(list[at]), text, question }
}

/** What the round of an answer read (files, web pages, tool results such as JSON), whole, from the
 *  stored chat – for the Prüfer, who otherwise saw only the quick check's quotes (Beta 265: the
 *  weather from wttr.in was »ohne Beleg« for him). → [{name, path, text}] within BEL_ROUND_CHARS. */
const BEL_ROUND_CHARS = 80000, BEL_ROUND_ONE = 30000
function belRoundSources(messages, id) {
  const list = Array.isArray(messages) ? messages : []
  const mid = (m) => (m && (m.id || (m.info && m.info.id))) || ""
  let at = id ? list.findIndex((m) => mid(m) === id) : -1
  if (at < 0) at = list.length - 1
  let items = []
  // opencode's stored shape (type, tool parts with state) as the request's (role, tool-call/-result)
  try { items = inhItems({ messages: belStoredRequest(list.slice(0, at + 1)) }, {}, null) } catch { items = [] }
  const out = []
  let left = BEL_ROUND_CHARS
  for (const it of items) {
    if (!it || it.art !== "inhalt" || !it.fresh || typeof it.text !== "string" || !it.text.trim() || BEL_MEDIA.test(it.text)) continue
    if (left <= 0) break
    const own = belNoHint(it.text)
    const text = own.length > Math.min(BEL_ROUND_ONE, left) ? own.slice(0, Math.min(BEL_ROUND_ONE, left)) + "\n[… gekürzt]" : own
    left -= text.length
    out.push({ name: String(it.name || it.source || "Quelle"), path: String(it.path || ""), text })
  }
  return out
}

/** The Markdown the Prüfer reads first. */
function belTaskText({ question, answer, entry, second, files, secondFailed, sources }) {
  const out = ["# Prüfauftrag", ""]
  if (question) out.push("## Frage des Nutzers", "", question.trim(), "")
  out.push("## Antwort, die du prüfst", "", (answer || "").trim() || "(keine Antwort gefunden)", "")
  const claims = (entry && entry.aussagen) || []
  if (entry) {
    out.push("## Ergebnis der Standard-Prüfung", "")
    if (entry.quellenlos) out.push("Im Chat wurde nichts gelesen: diese Aussagen stammen nicht aus Unterlagen.", "")
    if (!claims.length) out.push("Keine prüfbaren Aussagen gefunden.", "")
    claims.forEach((c, n) => {
      const label = { belegt: "belegt", widerspruch: "WIDERSPRUCH", ohne: entry.art === "zitate" ? "ohne Quellenangabe" : entry.quellenlos ? "ohne Quelle" : "ohne Beleg", offen: "nicht geprüft", zitiert: "mit Quelle", ungelesen: "Quelle nicht gelesen" }[c.status] || c.status
      out.push(`${n + 1}. [${label}] ${c.text}${c.datei ? ` (in ${c.datei}${c.stelle ? ", " + c.stelle : ""})` : ""}`)
      const cite = (q) => `${q.path || q.name || ""}${q.page ? ", S. " + q.page : ""}${q.sheet ? ", Blatt " + q.sheet : ""}${q.line ? ", Zeile " + q.line : ""}${q.kontext ? " (" + q.kontext + ")" : ""}: „${q.text}“`
      if (c.quote) out.push(`   Quelle: ${cite(c.quote)}`)
      if (c.auch) out.push(`   ${c.auch.status === "belegt" ? "So steht es in" : "Anders in"}: ${cite(c.auch)}`)
      const s = second && second[n]
      if (s) out.push(`   Zweite Meinung: ${s.agrees ? "stimmt zu" : "STRITTIG"} (${{ gestuetzt: "gestützt", widersprochen: "widersprochen", nicht_erwaehnt: "nicht erwähnt" }[s.choice] || s.choice})`)
    })
    if (secondFailed) out.push("", "Zweite Meinung für unsichere Aussagen: nicht verfügbar.")
    out.push("")
    for (const f of entry.dateien || []) {
      if (!f || !(f.befunde || []).length) continue
      out.push(`Befunde in ${f.file}:`, ...f.befunde.map((b) => `- ${b.where ? b.where + ": " : ""}${b.text}`), "")
    }
  } else {
    out.push("## Ergebnis der Standard-Prüfung", "", "Für diese Antwort gibt es keine Standard-Prüfung.", "")
  }
  if (sources && sources.length) {
    out.push("## Quellen dieser Antwort (vollständig)", "", "Was das Modell in dieser Runde gelesen oder abgerufen hat. Prüfe jede Aussage gegen diese Texte – auch Werte in JSON oder Tabellen.", "")
    sources.forEach((s, n) => out.push(`### Quelle ${n + 1}: ${s.path || s.name}`, "", "```", s.text.replace(/```/g, "ˋˋˋ"), "```", ""))
  }
  if (files.length) out.push("## Dateien", "", ...files.map((f) => "- " + f), "")
  return out.join("\n")
}

function createBelegeDetail(deps) {
  const done = new Map()   // child session → Promise of the task file (once per child)
  const model = deps.secondModel || BEL_SECOND_MODEL

  async function second(claims) {
    const unsure = claims.map((c, n) => ({ c, n })).filter((x) => x.c.zweifel && x.c.zweifel.claim && Array.isArray(x.c.zweifel.passages) && x.c.zweifel.passages.length)
    if (!unsure.length) return { second: {}, failed: false }
    try {
      const controller = new AbortController()
      const timer = setTimeout(() => controller.abort(), deps.secondMs || BEL_SECOND_MS)
      let answer
      try {
        answer = await deps.request({ kind: "stuetzt", model, items: unsure.map((x) => ({ id: "z" + x.n, claim: x.c.zweifel.claim, passages: x.c.zweifel.passages.slice(0, BEL_PASSAGES) })) }, controller.signal)
      } finally { clearTimeout(timer) }
      const results = answer && answer.status === 200 && answer.body && answer.body.results
      if (!results) return { second: {}, failed: true }
      const out = {}
      for (const x of unsure) {
        const r = results["z" + x.n]
        if (r && r.choice) out[x.n] = { choice: String(r.choice), agrees: r.choice === x.c.zweifel.choice }
      }
      return { second: out, failed: false }
    } catch {
      return { second: {}, failed: true }
    }
  }

  // the answer's round as remembered while it ran (createBelege, deps.rounds), else from the stored chat
  function roundSources(parentID, found, messages) {
    const store = deps.rounds
    const mine = found && store && (store.get(parentID + " " + found.messageID) || null)
    const list = mine || belRoundSources(messages, found && found.messageID)
    const out = []
    let left = BEL_ROUND_CHARS
    for (const s of list || []) {
      if (left <= 0 || !s || typeof s.text !== "string" || !s.text.trim()) continue
      const text = s.text.length > Math.min(BEL_ROUND_ONE, left) ? s.text.slice(0, Math.min(BEL_ROUND_ONE, left)) + "\n[… gekürzt]" : s.text
      left -= text.length
      out.push({ name: s.name, path: s.path, text })
    }
    return out
  }

  async function build(sessionID, parentID, id, named) {
    let messages = null
    try { messages = await deps.messages(parentID) } catch {}
    const found = belFindAnswer(messages, id)
    const entries = (() => { try { return deps.entries(parentID) || [] } catch { return [] } })()
    const want = found ? found.messageID : ""
    const entry = [...entries].reverse().find((e) => e && e.kind === "pruefung" && (want ? e.messageID === want : true)) || null
    const { second: opinions, failed } = entry ? await second(entry.aussagen || []) : { second: {}, failed: false }
    const files = [...new Set([...(named || []), ...((entry && entry.quellen) || []),
      ...((entry && entry.dateien) || []).map((f) => f && f.file).filter(Boolean)])]
    const text = belTaskText({ question: found && found.question, answer: found && found.text, entry, second: opinions, files, secondFailed: failed,
      sources: roundSources(parentID, found, messages) })
    const target = belTaskFile(id)
    await deps.write(parentID, target, text)
    return target
  }

  return {
    /** opencode's `context` hook: a child session of the agent »Prüfer« gets its task file first. */
    async prepare(input) {
      try {
        if (!input || !input.sessionID || !Array.isArray(input.messages)) return null
        const sessionID = String(input.sessionID)
        if (done.has(sessionID)) return await done.get(sessionID)
        const session = await deps.session(sessionID)
        if (!session || session.agent !== BEL_AGENT) { done.set(sessionID, Promise.resolve(null)); if (done.size > 300) done.delete(done.keys().next().value); return null }
        const parentID = session.parentID || (session.parent && session.parent.id)
        if (!parentID) return null
        const first = input.messages.find((m) => m && m.role === "user")
        const text = first ? (typeof first.content === "string" ? first.content : (first.content || []).filter((p) => p && p.type === "text").map((p) => p.text).join("\n")) : ""
        const m = text.match(BEL_TASK)
        const id = m ? m[1] : "letzte"
        const named = m ? m[2].split(/\n/).map((l) => l.trim().replace(/^[-*]\s+/, "")).filter(Boolean) : []
        const job = build(sessionID, String(parentID), id, named).catch(() => null)
        done.set(sessionID, job)
        if (done.size > 300) done.delete(done.keys().next().value)
        return await job
      } catch {
        return null
      }
    },
  }
}

const belRole = (m) => (m && (m.role || m.type || (m.info && m.info.role))) || ""
const belMessageID = (m) => String((m && (m.id || (m.info && m.info.id))) || "")

/** The stored chat (opencode's messages: `type`, parts with `type: "tool"`, `state`) as a model
 *  request (`role`, »tool-call« / »tool-result« parts), for remember(); a message already in that
 *  shape stays as it is. */
function belStoredRequest(messages) {
  const out = []
  for (const m of Array.isArray(messages) ? messages : []) {
    if (!m || typeof m !== "object") continue
    const parts = Array.isArray(m.content) ? m.content : Array.isArray(m.parts) ? m.parts : null
    if (m.role || !parts) { out.push(m); continue }
    const role = belRole(m) === "user" ? "user" : "assistant"
    const content = []
    const results = []
    for (const p of parts) {
      if (!p || typeof p !== "object") continue
      if (p.type === "text" && typeof p.text === "string") { if (!p.synthetic && !p.ignored) content.push({ type: "text", text: p.text }); continue }
      if (p.type !== "tool") { content.push(p); continue }
      const name = String(p.name || p.tool || "")
      const callID = String(p.callID || p.id || name + ":" + content.length)
      const state = p.state || {}
      content.push({ type: "tool-call", id: callID, name, input: state.input || p.input || {} })
      const output = typeof state.output === "string" ? state.output : state.output && typeof state.output === "object" ? JSON.stringify(state.output) : ""
      if (state.status === "error") results.push({ type: "tool-result", id: callID, name, result: { type: "error", value: String(state.error || "") } })
      else if (output) results.push({ type: "tool-result", id: callID, name, result: { type: "text", value: output } })
    }
    out.push({ role, id: belMessageID(m), content })
    if (results.length) out.push({ role: "tool", content: results })
  }
  return out
}

/** Whether the stored chat (or a model request) loaded the skill recherche or belege: a tool part
 *  »skill« naming it (»Belege automatisch prüfen: Bei Recherchen«). opencode names the skill in
 *  `id` (2.6), earlier in `name`; a model request has a »tool-call« with `input`. */
function belSkillUsed(messages) {
  for (const m of Array.isArray(messages) ? messages : []) {
    const parts = m && (Array.isArray(m.content) ? m.content : Array.isArray(m.parts) ? m.parts : [])
    for (const p of parts || []) {
      if (!p || (p.name !== "skill" && p.tool !== "skill")) continue
      for (const input of [p.state && p.state.input, p.input]) {
        if (!input || typeof input !== "object") continue
        for (const k of ["id", "name", "skill"]) {
          if (typeof input[k] === "string" && ["recherche", "belege"].includes(input[k].trim().toLowerCase())) return true
        }
      }
    }
  }
  return false
}

/** The Prüfer may run belege.py and nothing else: no second command, no redirection, no variable –
 *  besides looking at a folder or file (ls, dir, cat, head …: one command, nothing else on the line;
 *  the Prüfer listed its helper folder with »ls -la .opencode/work/belege/«, operator 22.12.2026). */
function belPrueferCommandOk(command, prefix) {
  if (/^\s*(?:ls|dir|cat|head|tail|wc|stat|file|type|pwd)(?:\s+(?:-[A-Za-z0-9]+|"[^"\n]*"|'[^'\n]*'|[^\s;&|<>`$"'\n\r]+))*\s*$/.test(String(command || ""))
    && !/\.\.[\\/]/.test(String(command))) return true
  // the interpreter and the script may stand in quotes, with \ or / (Beta 257 on Windows: the model
  // wrote »"C:/…/python.exe" "C:/…/belege.py" pruefen …« and four calls were locked for that alone)
  const words = (text) => [...String(text || "").matchAll(/"([^"]*)"|'([^']*)'|(\S+)/g)]
  const same = (a, b) => String(a).replace(/\\/g, "/").toLowerCase() === String(b).replace(/\\/g, "/").toLowerCase()
  const c = String(command || "").trim()
  const clean = (rest) => !/[;&|<>`$\n\r]|\.\.[\\/]/.test(rest)
  // `prefix`: [interpreter, script] (paths may hold spaces), or the two in one line as before
  const want = Array.isArray(prefix) ? prefix.map(String) : words(prefix).map((m) => m[1] ?? m[2] ?? m[3])
  if (!Array.isArray(prefix) && prefix && c.startsWith(prefix + " ")) return clean(c.slice(prefix.length).replace(/\s+2>&1\s*$/, ""))
  if (!prefix || want.length !== 2 || !want[0] || !want[1]) return false
  const got = words(c).slice(0, 2)
  if (got.length < 2 || !same(got[0][1] ?? got[0][2] ?? got[0][3], want[0]) || !same(got[1][1] ?? got[1][2] ?? got[1][3], want[1])) return false
  // a trailing »2>&1« only joins the error output (Beta 257 win: locked though harmless)
  const rest = c.slice(got[1].index + got[1][0].length).replace(/\s+2>&1\s*$/, "")
  if (rest && !/^\s/.test(rest)) return false
  return clean(rest)
}

/** The agent »Prüfer« and the command that starts it, written into opencode's configuration
 *  (agents/pruefer.md, commands/belege-pruefer.md) – only files carrying BEL_MARK are touched;
 *  `on: false` removes them. → true when something changed. */
function belInstallAgent({ fs, path, config, python, script, on, model }) {
  const agentFile = path.join(config, "agents", BEL_AGENT + ".md")
  const commandFile = path.join(config, "commands", BEL_COMMAND + ".md")
  const ours = (file) => { try { return fs.readFileSync(file, "utf8").includes(BEL_MARK) } catch { return null } }
  let changed = false
  if (!on) {
    for (const file of [agentFile, commandFile]) if (ours(file)) { try { fs.rmSync(file, { force: true }); changed = true } catch {} }
    return changed
  }
  const prefix = `${python} ${script}`
  const yamlQ = (s) => JSON.stringify(s)
  const agent = `---
description: Prüfer – prüft eine Antwort und ihre Dateien gründlich (Belege, Rechnungen, Einschätzung)
mode: subagent
hidden: true
model: ${/^[A-Za-z0-9._-]+\/[A-Za-z0-9._:/-]+$/.test(String(model || "")) ? model : BEL_PRUEFER_DEFAULT}
color: "#0f766e"
permissions:
  - action: "*"
    resource: "*"
    effect: deny
  - { action: read, resource: "*", effect: allow }
  - { action: glob, resource: "*", effect: allow }
  - { action: grep, resource: "*", effect: allow }
  - { action: list, resource: "*", effect: allow }
  - { action: shell, resource: "ls *", effect: allow }
  - { action: shell, resource: "dir *", effect: allow }
  - { action: shell, resource: "pwd", effect: allow }
  - { action: shell, resource: ${yamlQ(prefix + " *")}, effect: allow }
  - { action: shell, resource: ${yamlQ(`"${python}" "${script}" *`)}, effect: allow }
  - { action: write, resource: "*.opencode/work/belege/*", effect: allow }
  - { action: edit, resource: "*.opencode/work/belege/*", effect: allow }
---
${BEL_MARK}
Du bist der Prüfer. Du prüfst eine Antwort des Assistenten und die Dateien dazu gründlich und
schreibst einen Prüfbericht. Du änderst nie eine Datei des Nutzers.
Ordner und Dateien siehst du dir nur mit den Werkzeugen list, glob und read an, nie über die Shell
(kein ls, dir, cat); die Shell nur für belege.py.

1. Dein Auftrag ist eine Zeile »Prüfauftrag <Kennung>«, darunter vielleicht Dateien. Lies zuerst
   \`.opencode/work/belege/pruefauftrag-<Kennung>.md\` im Ordner des Chats: Frage, Antwort, Ergebnis
   der Standard-Prüfung (mit Zitaten und zweiter Meinung) und die Dateien.
2. Rechne nach: für jede Datei (.xlsx .xlsm .docx .md .csv; .pptx und .pdf liest du mit \`read\`)
   \`${prefix} pruefen "<Datei>" --json ".opencode/work/belege/<Name>.json"\`.
   Lies Quellen mit \`read\`, \`grep\`, \`glob\`, wo eine Aussage ohne Beleg ist.
3. Prüfe selbst: Ist eine Aussage ohne Quelle plausibel (z. B. »Zinssatz 45 %«)? Fehlt etwas, wonach
   gefragt war? Passen Text und Zahlen über mehrere Dokumente zusammen? Was als »STRITTIG« markiert
   ist, entscheidest du anhand der Quelle.
4. Kommentierte Kopie je geprüfter Datei mit Befunden: schreibe die Befunde (die des Skripts und
   deine) als JSON \`{"befunde": [{"art", "text", "where", "blatt", "zelle", "folie", "seite", "suche"}]}\` nach
   \`.opencode/work/belege/befunde-<Name>.json\` und rufe
   \`${prefix} annotieren "<Datei>" --befunde ".opencode/work/belege/befunde-<Name>.json"\`.
   Auch für .pptx (\`folie\`) und .pdf (\`seite\`, ab 1 wie »Folie 2«, »S. 3«); \`suche\` = Text der Stelle.
   Das Original bleibt unverändert. Aussagen der Standard-Prüfung aus Zellen einer Tabelle (»in
   <Datei>.xlsx, Blatt!B6«) mit Widerspruch oder ohne Beleg gehören mit \`blatt\` und \`zelle\` in die
   Befunde dieser Datei.
5. Schreibe den Bericht nach \`.opencode/work/belege/bericht.md\` und lege ihn ab mit
   \`${prefix} bericht ".opencode/work/belege/bericht.md"\`.
   Aufbau, auf Deutsch, ohne Modellnamen und ohne Wahrscheinlichkeiten:
   - **Nachgerechnet** – je Stelle Soll und Ist
   - **Geprüft** – je Aussage belegt / ohne Beleg / Widerspruch, mit Fundstelle
   - **Einschätzung** – deine Bewertung in wenigen Sätzen
6. Antworte mit demselben Bericht, gefolgt von den Namen der angelegten Dateien.

Nur diese Befehle sind erlaubt, jeder für sich: kein \`find\`, \`ls\` oder \`dir\` (Dateien suchst du mit
\`glob\`), kein \`;\`, \`&&\`, \`|\`, \`echo\` oder \`$?\` dahinter. Jeder andere Befehl, jede Umleitung und jedes
Schreiben außerhalb von \`.opencode/work/belege\` wird abgelehnt. Kein Internet.
`
  const command = `---
description: Gründlich prüfen (ohne Kostenfrage – im Terminal /pruefen, in Brain Agent »Gründlich prüfen«)
agent: ${BEL_AGENT}
subtask: true
---
${BEL_MARK}
$ARGUMENTS
`
  for (const [file, text] of [[agentFile, agent], [commandFile, command]]) {
    const mine = ours(file)
    if (mine === false) continue          // the user's own file of that name stays
    let old = null
    try { old = fs.readFileSync(file, "utf8") } catch {}
    if (old === text) continue
    try { fs.mkdirSync(path.dirname(file), { recursive: true }); fs.writeFileSync(file, text); changed = true } catch {}
  }
  return changed
}
