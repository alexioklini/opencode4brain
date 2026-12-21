// Terminal UI half: the review of new PII findings while a request is held (opened by an event
// from the server half, never by polling), /pii for the
// findings and ratings of the chat, /pii-status, /moa (details of the router's MoA runs) and
// /wissen (which collections take part in the chat).
import { spawn } from "node:child_process"
import crypto from "node:crypto"
import fs from "node:fs"
import os from "node:os"
import path from "node:path"

function httpTransport(base, key, extra) {
  return async (method, path, body) => {
    const response = await fetch(base + path, {
      method,
      headers: {
        ...(extra || {}),
        Authorization: "Bearer " + key,
        ...(body === undefined ? {} : { "Content-Type": "application/json" }),
      },
      body: body === undefined ? undefined : JSON.stringify(body),
    })
    return { status: response.status, body: await response.text() }
  }
}

// Chats whose last request ran on a local model (PII_MODEL_EVENT): the PII mode does not apply.
const localChats = new Map()

const plugin = {
  id: "opencode4brain",
  // Synchronous on purpose: keymap layers must be created under the plugin's owner.
  setup(ctx) {
    const options = piiResolveOptions(ctx.options, (file) => fs.readFileSync(file, "utf8"), process.env, os.homedir())
    const vaultURL = String(options.vaultURL || "").replace(/\/+$/, "")
    const vault = vaultURL && options.vaultKey ? createVaultClient(httpTransport(vaultURL, options.vaultKey)) : null
    const routerURL = String(options.baseURL || "").replace(/\/+$/, "").replace(/\/v1$/, "")
    const router = routerURL && options.apiKey ? createRouterClient(httpTransport(routerURL, options.apiKey)) : null
    // A feedback names its sender: the user's key tells the router who it is.
    const feedbackRouter = routerURL && options.apiKey
      ? createRouterClient(httpTransport(routerURL, options.apiKey, options.userKey ? { "x-user-token": options.userKey } : {}))
      : null
    const toast = (message, variant) => ctx.ui.toast.show({ variant: variant || "info", title: "PII-Schutz", message })
    const fail = (error) => toast(String((error && error.message) || error), "error")
    if (!vault) toast("vaultURL und userKey fehlen in den Plugin-Optionen: Anfragen werden nicht gesendet.", "error")

    const modelNames = moaResolveNames((file) => fs.readFileSync(file, "utf8"), process.env, os.homedir())
    const watchMoa = router ? createMoaWatcher(router, (run) =>
      ctx.ui.toast.show({ variant: run.status === "complete" ? "info" : "warning", title: "MoA", message: moaSummary(run, modelNames) })) : null
    let open = false
    let notified = ""

    const currentSession = () => {
      const route = ctx.ui.router.current()
      return route && route.type === "session" ? route.sessionID : ""
    }

    // Marking in the terminal, as in fzf: Tab marks the value under the cursor, alt+a every value
    // that contains a text (asked for; empty: all, again: none). What is marked is rated at once
    // with the keys that otherwise act on all. The Brain Agent window ticks boxes instead.
    const MARK = "✓ "
    async function markMatching(entries, marks, keyOf) {
      const query = await ctx.ui.dialog.prompt({ title: "Markieren", placeholder: "Suchen (leer: alle)" })
      if (query === undefined || query === null) return
      const hits = piiFilter(entries, query, "")
      const all = hits.length > 0 && hits.every((entry) => marks.has(keyOf(entry)))
      for (const entry of hits) { if (all) marks.delete(keyOf(entry)); else marks.add(keyOf(entry)) }
    }

    // What can be marked: the rows of the parts that are open, never those of a closed one.
    const visibleItems = (parts, shown) => [...(shown.open ? parts.open : []), ...(shown.decided ? parts.decided : [])]

    // A chat as opencode knows it (title, location); fetched when it is not loaded yet.
    async function sessionInfo(sessionID) {
      const sessions = ctx.data && ctx.data.session
      if (!sessions || typeof sessions.get !== "function") return undefined
      let info
      try { info = sessions.get(sessionID) } catch {}
      if (!info && typeof sessions.sync === "function") {
        try { await sessions.sync(sessionID); info = sessions.get(sessionID) } catch {}
      }
      return info
    }

    // The two parts of a list ("Ohne Entscheidung", "Bewertet"): a head row with the count that
    // opens and closes the part (Enter); a closed part's rows are not built.
    const partHead = (part, label, count, shown) =>
      ({ title: shown[part] ? "▾ Zuklappen" : "▸ Aufklappen", value: "part:" + part, category: `${label} (${count})` })
    const togglePart = (chosen, shown) => {
      if (typeof chosen !== "string" || !chosen.startsWith("part:")) return false
      const part = chosen.slice(5)
      shown[part] = !shown[part]
      return true
    }
    // A row that went into a closed part: the cursor stays where it was in the list.
    const keepCursor = (rows, cursor, at) => {
      if (cursor === undefined || rows.some((row) => row.value === cursor)) return cursor
      const index = Math.min(Math.max(at, 0), rows.length - 1)
      const head = (row) => typeof row.value === "string" && row.value.startsWith("part:")
      // Not onto the next part's head: the row before it, in the same part.
      const row = rows[index] && head(rows[index]) && index > 0 && !head(rows[index - 1]) ? rows[index - 1] : rows[index]
      return row ? row.value : undefined
    }

    // ---- review of new findings: the request waits for this -----------------------

    async function reviewDialog(review) {
      if (open) return
      open = true
      const items = review.items || []
      const choices = {}
      const marks = new Set()
      let cursor = "scope:all"
      let at = 0
      let sort = null
      // "Bewertet" starts closed; Enter on a part's head opens or closes it.
      const shown = piiPartsOpen()
      // The parts as the dialog opened: a value chosen now stays in its place, so Enter goes on
      // between the two choices of the same value.
      const fixed = piiFixParts(null, items, (item) => String(item.index), (item) => !choices[item.index])
      // scope "chat" (Nur dieser Chat) or "all" (In allen Chats): every row's rating goes out with it.
      // Without a scope: closed without deciding, the safe side, and asked again in the next chat.
      const finish = async (scope) => {
        const result = scope ? await piiResolveReview(vault, review.id, items, choices, scope) : await vault.resolve(review.id, {}, "once")
        const message = scope ? "Übernommen." : "Nur für diesen Chat maskiert."
        if (result && result.status === "resolved") toast(message, "success")
        else toast("Nur für diesen Chat maskiert.")
      }
      const every = (decision) => { for (const item of items) choices[item.index] = decision }
      try {
        for (;;) {
          let next = null
          let picked = null
          const close = (action) => (value) => { next = action; picked = value; ctx.ui.dialog.clear() }
          // Two entries finish the review; „Alle …“ only set the ratings.
          const summary = piiChoiceSummary(items, choices)
          const rows = [
            { title: "✔ " + PII_REVIEW_SCOPE.all, value: "scope:all", description: summary },
            { title: "✔ " + PII_REVIEW_SCOPE.chat, value: "scope:chat", description: summary },
            { title: "Alle maskieren", value: "all:confirmed" },
            { title: "Alle Fehlalarm", value: "all:false_positive" },
            { title: "Treffer markieren …", value: "do:match" },
          ]
          // Not yet decided on top, decided below, each under a head that opens and closes it; the
          // cursor stays on the value just chosen. Sorted (ctrl+s) each part is one list; otherwise
          // grouped by type.
          const parts = piiReviewParts(items, choices, fixed)
          const choiceOf = (item) => piiReviewChoice(item, choices)
          const grouped = (list) => (sort ? [{ title: piiSortLabel(sort), items: piiSortList(list, sort, choiceOf) }].filter((group) => group.items.length)
            : piiReviewGroups(list))
          for (const [part, label, list] of [["open", "Ohne Entscheidung", parts.open], ["decided", "Bewertet", parts.decided]]) {
            if (!list.length) continue
            rows.push(partHead(part, label, list.length, shown))
            if (!shown[part]) continue
            for (const group of grouped(list)) for (const item of group.items) {
              rows.push({
                title: (marks.has(item.index) ? MARK : "") + piiItemTitle(item),
                value: item.index,
                category: `${label} · ${group.title} (${group.items.length})`,
                description: [piiContextLine(item, 30), item.source, item.masked && "bisher ohne Entscheidung maskiert"].filter(Boolean).join(" · "),
                footer: choices[item.index] ? piiReviewLabel(item, choiceOf(item), true) : "(" + piiReviewLabel(item, "confirmed", true) + ")",
              })
            }
          }
          const some = marks.size
          cursor = keepCursor(rows, cursor, at)
          const chosen = await ctx.ui.dialog.select({
            title: `PII-Prüfung · ${items.length} ${items.length === 1 ? "neuer Fund" : "neue Funde"} · die Anfrage wartet`
              + (some ? ` · ${some} markiert` : "") + (sort ? " · " + piiSortLabel(sort) : ""),
            placeholder: "Enter: maskieren ↔ Fehlalarm",
            current: cursor,
            options: rows,
            actions: [
              { bind: "tab", title: "Markieren", onTrigger: close("mark") },
              { bind: "alt+a", title: "Treffer markieren", selection: "none", onTrigger: close("match") },
              { bind: "ctrl+g", title: some ? "Markierte maskieren" : "Alle maskieren", selection: "none", onTrigger: close("confirmed") },
              { bind: "ctrl+f", title: some ? "Markierte Fehlalarm" : "Alle Fehlalarm", selection: "none", onTrigger: close("false_positive") },
              { bind: "ctrl+s", title: "Sortieren", selection: "none", onTrigger: close("sort") },
            ],
          })
          if (next === "sort") { sort = piiCycleSort(sort); continue }
          if (next === "mark") {
            if (typeof picked === "number") { if (marks.has(picked)) marks.delete(picked); else marks.add(picked); cursor = picked }
            continue
          }
          if (next === "match" || chosen === "do:match") { await markMatching(visibleItems(parts, shown), marks, (item) => item.index); continue }
          if (next) {
            // The marked ones (none marked: all) get the rating and stay where they are; the dialog stays.
            if (some) for (const index of marks) choices[index] = next
            else every(next)
            marks.clear()
            continue
          }
          if (chosen === undefined || chosen === null) return await finish(null)
          if (chosen === "scope:all") return await finish("all")
          if (chosen === "scope:chat") return await finish("chat")
          if (typeof chosen === "string" && chosen.startsWith("all:")) { every(chosen.slice(4)); cursor = chosen; continue }
          at = rows.findIndex((row) => row.value === chosen)
          cursor = chosen
          if (togglePart(chosen, shown)) continue
          // Enter: first „maskieren“ (the value is decided now), then maskieren ↔ Fehlalarm.
          choices[chosen] = choices[chosen] ? piiNextDecision(choices[chosen]) : "confirmed"
        }
      } catch (error) {
        fail(error)
      } finally {
        open = false
      }
    }

    // ---- /pii: what this chat holds and how it is rated --------------------------------

    async function rate(sessionID, findings, decision) {
      await vault.decide(sessionID, findings.map((finding) => ({ entity_type: finding.entity_type, text: finding.text, decision })))
    }

    async function findingMenu(sessionID, finding) {
      const choice = await ctx.ui.dialog.select({
        title: `${finding.text} (${piiType(finding.entity_type)}, ${piiFindingFooter(finding)})`,
        options: [
          ...PII_DECISION_ORDER.map((decision) => ({ title: PII_DECISION[decision], value: decision })),
          ...(!piiUndecided(finding) ? [{ title: "Zurücksetzen", value: "reset" }] : []),
          { title: "Zurück", value: "back" },
        ],
      })
      if (!choice || choice === "back") return
      await rate(sessionID, [finding], choice)
    }

    // A table column: rated as a whole (service ≥ 1.5.5), or its values looked at.
    async function columnMenu(sessionID, group) {
      const column = { column: { headers: [group.column.label] }, entity_type: group.entity_type, text: group.column.label }
      const choice = await ctx.ui.dialog.select({
        title: piiGroupTitle(group),
        options: [
          { title: "Werte anzeigen", value: "show" },
          ...PII_DECISION_ORDER.filter((decision) => decision !== group.rating)
            .map((decision) => ({ title: piiDecisionLabel(column, decision), value: decision })),
          { title: "Zurück", value: "back" },
        ],
      })
      if (!choice || choice === "back") return null
      if (choice === "show") return "show"
      await vault.decideColumn(sessionID, group.key, choice)
      toast("Übernommen.", "success")
      return null
    }

    // The chat a decision for one chat belongs to, by its title; looked up once per chat.
    const chatTitles = new Map()
    async function resolveTitles(ids) {
      await Promise.all(ids.filter((id) => !chatTitles.has(id)).map(async (id) => {
        const info = await sessionInfo(id)
        chatTitles.set(id, (info && info.title) || "")
      }))
    }

    // The typed filter of the remembered decisions: a first row that searches all of them (not
    // only those loaded), then the loaded rows that hold every word.
    function savedSearchRows(query, options) {
      const text = piiSearchInput(query).trim()
      if (!text) return options
      const words = text.toLocaleLowerCase("de").split(/\s+/)
      const hits = options.filter((option) => typeof option.value === "number"
        && words.every((word) => (option.title + " " + (option.description || "")).toLocaleLowerCase("de").includes(word)))
      return [{ title: `Alle durchsuchen: „${text}“`, value: "find:" + text }, ...hits]
    }

    // Gültigkeit: several at once, none = all; Enter switches one, Esc goes back.
    async function levelMenu(st, counts) {
      let current
      for (;;) {
        const chosen = await ctx.ui.dialog.select({
          title: "Gültigkeit",
          ...(current !== undefined ? { current } : {}),
          options: [
            { title: (st.levels.length ? "" : MARK) + "Alle", value: "" },
            ...piiReachChips(st, counts).map((chip) => ({ title: (chip.on ? MARK : "") + chip.title, value: chip.level, footer: String(chip.count) })),
          ],
        })
        if (chosen === undefined || chosen === null) return
        if (chosen === "") st.levels = []
        else piiToggleLevel(st, chosen)
        current = chosen
      }
    }

    // The decisions remembered for all chats: Inhalt, Art, Bewertung, Gültigkeit, Bewertet am;
    // searched, filtered and sorted by the service, a page at a time.
    async function decisionsPanel() {
      const st = piiSavedState()
      const marks = new Set()
      let cursor
      let fresh = true
      for (;;) {
        if (fresh) { await piiSavedLoad(vault, st); fresh = false }
        const list = piiSavedList(st)
        const entries = list.entries
        await resolveTitles(piiSavedChats(entries))
        for (const key of [...marks]) if (!entries.some((entry) => entry.key === key && entry.own)) marks.delete(key)
        const own = piiSavedOwnCount(st)
        const levels = PII_REACH_FILTERS.filter(([level]) => st.levels.includes(level)).map((pair) => pair[1])
        let next = null
        let picked = null
        const close = (action) => (value) => { next = action; picked = value; ctx.ui.dialog.clear() }
        // Rows on top for what otherwise needs alt (Option is no Meta key in every macOS terminal).
        const tools = [
          { title: "Suchen …", value: "do:search" },
          { title: "Gültigkeit …", value: "do:levels" },
          ...(entries.some((entry) => entry.own) ? [{ title: "Treffer markieren …", value: "do:match" }] : []),
          ...(own ? [{ title: `Alle gefundenen zurücksetzen (${own})`, value: "do:all" }] : []),
        ]
        const valid = (value) => typeof value === "string" ? value === "more" ? list.more > 0 : tools.some((tool) => tool.value === value)
          : typeof value === "number" && value < entries.length
        const chosen = await ctx.ui.dialog.select({
          title: ["Gemerkte Entscheidungen · " + list.total, st.search && `„${st.search}“`, levels.join(", "),
            marks.size && `${marks.size} markiert`, piiSavedSortLabel(st.sort)].filter(Boolean).join(" · "),
          placeholder: "Suchen …",
          ...(cursor !== undefined && valid(cursor) ? { current: cursor } : {}),
          options: [
            ...tools,
            ...(entries.length
              ? [
                ...entries.map((entry, index) => ({
                  title: (marks.has(entry.key) ? MARK : "") + entry.text, value: index,
                  description: [piiType(entry.entity_type), piiRatingWord(entry.rating), piiReach(entry, chatTitles.get(entry.scope_id))].join(" · "),
                  footer: piiDay(entry.created_at),
                })),
                ...(list.more ? [{ title: `Weitere laden (${list.more})`, value: "more" }] : []),
              ]
              : [{ title: st.search || st.levels.length ? "Keine Treffer" : "Keine Entscheidungen gespeichert", value: null, disabled: true }]),
          ],
          // What is typed searches all remembered decisions (Enter on the first row), and shows
          // the loaded ones that hold it below.
          search: (query, options) => savedSearchRows(query, options),
          actions: [
            { bind: "tab", title: "Markieren", onTrigger: close("mark") },
            { bind: "alt+a", title: "Treffer markieren", selection: "none", onTrigger: close("match") },
            { bind: "ctrl+r", title: "Markierte zurücksetzen", selection: "none", onTrigger: close("delete") },
            ...(own ? [{ bind: "alt+r", title: `Alle gefundenen zurücksetzen (${own})`, selection: "none", onTrigger: close("all") }] : []),
            { bind: "alt+f", title: "Suchen", selection: "none", onTrigger: close("search") },
            { bind: "alt+g", title: "Gültigkeit", selection: "none", onTrigger: close("levels") },
            { bind: "ctrl+s", title: "Sortieren", selection: "none", onTrigger: close("sort") },
          ],
        })
        const changed = () => { marks.clear(); cursor = undefined; fresh = piiSavedChanged(st) }
        if (next === "mark") {
          if (typeof picked === "number" && entries[picked] && entries[picked].own) {
            const key = entries[picked].key
            if (marks.has(key)) marks.delete(key); else marks.add(key)
            cursor = picked
          }
          continue
        }
        if (typeof chosen === "string" && chosen.startsWith("do:") && !next) { next = chosen.slice(3); cursor = chosen }
        if (typeof chosen === "string" && chosen.startsWith("find:") && !next) { st.search = piiSearchInput(chosen.slice(5)).trim(); changed(); continue }
        if (next === "match") { await markMatching(entries.filter((entry) => entry.own), marks, (entry) => entry.key); continue }
        if (next === "search") {
          const query = await ctx.ui.dialog.prompt({ title: "Suchen", placeholder: "Inhalt", value: st.search })
          if (query !== undefined && query !== null) { st.search = piiSearchInput(query).trim(); changed() }
          continue
        }
        if (next === "levels") { const before = st.levels.join(); await levelMenu(st, list.counts); if (st.levels.join() !== before) changed(); continue }
        if (next === "sort") { st.sort = piiCycleSavedSort(st.sort); changed(); continue }
        if (next === "delete") {
          const chosenOnes = entries.filter((entry) => marks.has(entry.key))
          if (!chosenOnes.length) { toast("Nichts markiert."); continue }
          if (await ctx.ui.dialog.confirm({ title: "Zurücksetzen", message: `${chosenOnes.length} Entscheidungen zurücksetzen?`, label: { confirm: "Zurücksetzen" } })) {
            await piiSavedRemove(vault, chosenOnes)
            marks.clear()
            fresh = true
          }
          continue
        }
        if (next === "all") {
          if (await ctx.ui.dialog.confirm({ title: "Zurücksetzen", message: `Alle ${own} gefundenen Entscheidungen zurücksetzen?`, label: { confirm: "Zurücksetzen" } })) {
            const result = await piiSavedResetAll(vault, st)
            toast(`${result && typeof result.reset === "number" ? result.reset : own} zurückgesetzt.`, "success")
            marks.clear()
            cursor = "do:search"
            fresh = true
          }
          continue
        }
        if (chosen === undefined || chosen === null) return
        if (chosen === "more") { cursor = entries.length; await piiSavedMore(vault, st); continue }
        const entry = entries[chosen]
        cursor = chosen
        if (!entry || !entry.own) continue
        const ok = await ctx.ui.dialog.confirm({ title: "Zurücksetzen",
          message: entry.kind === "rule" ? `${entry.text} zurücksetzen?` : `„${entry.text}“ (${piiType(entry.entity_type)}) zurücksetzen?`,
          label: { confirm: "Zurücksetzen" } })
        if (ok) { await piiSavedRemove(vault, [entry]); fresh = true }
      }
    }

    async function findingsPanel(sessionID) {
      if (!vault) return toast("Der PII-Dienst ist nicht eingerichtet.", "error")
      if (!sessionID) return toast("Kein Chat geöffnet.")
      if (open) return
      open = true
      // Up to 1000 values at once. Values that a column rule decided (a table brings thousands) are
      // one line per column; `group` is the column whose values are being looked at.
      let load = 1000
      let group = null
      // The list keeps its order while it is open, and the cursor stays on the value just rated.
      let order = null
      // The parts as the list was opened: a value rated now stays where it is (piiFixParts).
      let fixed = null
      let sort = null
      let cursor
      let at = 0
      // "Bewertet" starts closed; Enter on a part's head opens or closes it.
      const shown = piiPartsOpen()
      const marks = new Set()
      const rated = (rating) => (PII_RATING[rating] ? PII_RATING[rating][0].toUpperCase() + PII_RATING[rating].slice(1) : rating)
      const leave = () => { group = null; load = 1000; order = null; fixed = null; cursor = undefined; marks.clear() }
      try {
        for (;;) {
          // A chat the service has never seen holds nothing yet.
          const query = group
            ? (group.column ? { limit: load, columns: "only", column: group.key } : { limit: load, columns: "only", type: group.entity_type })
            : { limit: load, columns: "group" }
          const data = await vault.findings(sessionID, query)
            .catch((error) => { if (error && error.status === 404) return { findings: [], groups: [] }; throw error })
          fixed = piiFixParts(fixed, data.findings, piiFindingKey, piiUndecided)
          const inOpen = (finding) => fixed.get(piiFindingKey(finding))
          const kept = piiKeepOrder(order, data.findings, inOpen)
          order = kept.map(piiFindingKey)
          // Sorted (ctrl+s) within each part: undecided on top stays.
          const openPart = piiSortList(kept.filter(inOpen), sort)
          const findings = [...openPart, ...piiSortList(kept.filter((finding) => !inOpen(finding)), sort)]
          // without a decision: asked about, or (»Automatisch schützen«) masked without asking
          const openOnes = findings.filter(piiUndecided)
          const part = piiUndecidedPart(group ? null : data, findings)
          const groups = group ? [] : data.groups || []
          const total = typeof data.total === "number" ? data.total : findings.length
          const values = typeof data.values === "number" ? data.values : findings.length
          let next = null
          let picked = null
          const close = (action) => (value) => { next = action; picked = value; ctx.ui.dialog.clear() }
          // Without a decision on top, rated below (columns a rule decided among them), each under a
          // head with its count; a closed part's rows are not built.
          const openCount = group ? openOnes.length : part.count
          const ratedCount = !group && typeof data.values === "number" && typeof data.open === "number"
            ? data.values - part.count : findings.length - openOnes.length + groups.length
          const openLabel = `${part.label} (${openCount})`
          const openWord = part.open || !part.count ? "Offene" : "Geschützte"
          const ratedLabel = `Bewertet (${ratedCount})`
          const row = (category) => (finding) => ({
            title: (marks.has(piiFindingKey(finding)) ? MARK : "") + finding.text,
            value: findings.indexOf(finding),
            category,
            description: [piiType(finding.entity_type), finding.surfaces.length > 1 && "Schreibweisen: " + finding.surfaces.join(" · ")].filter(Boolean).join(" · "),
            footer: piiFindingFooter(finding),
          })
          const ratedOnes = findings.slice(openPart.length)
          const options = [
            ...(findings.length ? [{ title: "Treffer markieren …", value: "do:match" }] : []),
            ...(openPart.length ? [partHead("open", part.label, openCount, shown)] : []),
            ...(shown.open ? openPart.map(row(openLabel)) : []),
            ...(ratedOnes.length || groups.length ? [partHead("decided", "Bewertet", ratedCount, shown)] : []),
            ...(shown.decided ? groups.map((entry, index) => ({
              title: piiGroupTitle(entry), value: "group:" + index, category: ratedLabel,
              description: piiGroupExamples(entry),
              footer: [rated(entry.rating), entry.masked ? "maskiert" : "nicht maskiert"].join(" · "),
            })) : []),
            ...(shown.decided ? ratedOnes.map(row(ratedLabel)) : []),
            ...(total > findings.length ? [{ title: `Weitere laden (${total - findings.length})`, value: "more", category: "Mehr" }] : []),
            ...(group ? [{ title: "Zurück zur Übersicht", value: "back", category: "Mehr" }] : []),
          ]
          const some = marks.size
          // The cursor stays on the value just rated, wherever it stands now (or, in a closed part,
          // where it was in the list).
          const cursorValue = typeof cursor === "string" && cursor.startsWith("part:") ? cursor
            : findings.findIndex((finding) => piiFindingKey(finding) === cursor)
          const current = keepCursor(options, cursorValue === -1 ? (cursor === undefined ? undefined : null) : cursorValue, at)
          const chosen = await ctx.ui.dialog.select({
            title: (group
              ? `${group.column ? piiGroupTitle(group) : piiType(group.entity_type) + " aus Tabellenspalten"} · ${total} Werte`
              : `Personenbezogene Daten in diesem Chat · ${values} Werte · ${part.count} ${part.summary}`)
              + (some ? ` · ${some} markiert` : "") + (sort ? " · " + piiSortLabel(sort) : ""),
            placeholder: "Suchen …",
            ...(current !== undefined && current !== null ? { current } : {}),
            options: options.length ? options : [{ title: "Keine PII-Funde in diesem Chat.", value: null, disabled: true }],
            actions: [
              { bind: "tab", title: "Markieren", onTrigger: close("mark") },
              { bind: "alt+a", title: "Treffer markieren", selection: "none", onTrigger: close("match") },
              { bind: "ctrl+g", title: some ? "Markierte maskieren" : openWord + " maskieren", selection: "none", onTrigger: close("confirmed") },
              { bind: "ctrl+f", title: some ? "Markierte Fehlalarm" : openWord + " Fehlalarm", selection: "none", onTrigger: close("false_positive") },
              { bind: "ctrl+o", title: some ? "Markierte nur dieser Chat" : openWord + " nur dieser Chat", selection: "none", onTrigger: close("once") },
              { bind: "ctrl+r", title: "Markierte zurücksetzen", selection: "none", onTrigger: close("reset") },
              { bind: "ctrl+d", title: "Gemerkte Entscheidungen", selection: "none", onTrigger: close("decisions") },
              { bind: "ctrl+s", title: "Sortieren", selection: "none", onTrigger: close("sort") },
            ],
          })
          try {
            if (next === "decisions") { await decisionsPanel(); continue }
            if (next === "sort") { sort = piiCycleSort(sort); continue }
            if (next === "mark") {
              if (typeof picked === "number") {
                const key = piiFindingKey(findings[picked])
                if (marks.has(key)) marks.delete(key); else marks.add(key)
                cursor = key
              }
              continue
            }
            if (next === "match" || chosen === "do:match") {
              await markMatching(visibleItems({ open: openPart, decided: ratedOnes }, shown), marks, piiFindingKey)
              continue
            }
            if (next) {
              // The marked ones, else (except for a reset) those without a decision.
              const list = some ? findings.filter((finding) => marks.has(piiFindingKey(finding))) : next === "reset" ? [] : openOnes
              if (!list.length) { toast(next === "reset" ? "Nichts markiert." : "Keine Werte ohne Entscheidung."); continue }
              if (next === "false_positive" && !(await ctx.ui.dialog.confirm({ title: "Fehlalarm",
                message: `${list.length} Werte als Fehlalarm merken?`, label: { confirm: "Merken" } }))) continue
              await rate(sessionID, list, next)
              marks.clear()
              toast("Übernommen.", "success")
              continue
            }
            at = options.findIndex((option) => option.value === chosen)
            if (togglePart(chosen, shown)) { cursor = chosen; continue }
            if (chosen === "more") { load += 1000; continue }
            if (chosen === "back") { leave(); continue }
            if (typeof chosen === "string" && chosen.startsWith("group:")) {
              const column = groups[Number(chosen.slice(6))]
              if (column.column && column.key && (await columnMenu(sessionID, column)) !== "show") continue
              leave()
              group = column
              continue
            }
            if (chosen === undefined || chosen === null) {
              if (!group) return
              leave()
              continue
            }
            cursor = piiFindingKey(findings[chosen])
            await findingMenu(sessionID, findings[chosen])
          } catch (error) {
            fail(error)
          }
        }
      } catch (error) {
        fail(error)
      } finally {
        open = false
      }
    }

    async function moaPanel(sessionID) {
      if (!router) return toast("baseURL und apiKey des Routers fehlen in den Plugin-Optionen.", "error")
      if (!sessionID) return toast("Kein Chat geöffnet.")
      try {
        const runs = await router.moaRuns(sessionID, 10)
        if (!runs.length) {
          return ctx.ui.dialog.alert({ title: "MoA", message: "Keine MoA-Läufe in diesem Chat." })
        }
        while (true) {
          const run = await ctx.ui.dialog.select({
            title: "MoA-Läufe dieses Chats",
            options: runs.map((item) => {
              const started = moaStarted(item)
              return {
                title: (started ? started.toLocaleTimeString("de-AT") + " · " : "") + moaSummary(item, modelNames).replace(/^MoA /, ""),
                value: item,
              }
            }),
          })
          if (!run) return
          await ctx.ui.dialog.alert({ title: "MoA-Lauf", message: moaDetails(run, modelNames) })
        }
      } catch (error) {
        fail(error)
      }
    }

    // /feedback [good|bad] [comment]: a mask like /export – rating, comment, masked or plain
    // text – then the whole chat goes to the router's feedback page.
    async function feedbackPanel(sessionID, input) {
      const say = (message, variant) => ctx.ui.toast.show({ variant: variant || "info", title: "Feedback", message })
      const failed = (error) => say(String((error && error.message) || error), "error")
      if (!feedbackRouter) return say("baseURL und apiKey des Routers fehlen in den Plugin-Optionen.", "error")
      if (!sessionID) return say("Kein Chat geöffnet.")
      let exported
      try {
        exported = await ctx.client.experimental.session.export({ sessionID })
      } catch (error) {
        return failed(error)
      }
      const mineList = async () => {
        let items
        try {
          items = feedbackMineSorted(await feedbackRouter.myFeedback(50))
        } catch (error) {
          return failed(error)
        }
        if (!items.length) return ctx.ui.dialog.alert({ title: "Meine Feedbacks", message: "Du hast noch kein Feedback gesendet." })
        for (;;) {
          const item = await ctx.ui.dialog.select({
            title: "Meine Feedbacks",
            options: items.map((entry) => ({
              title: feedbackMineLine(entry),
              value: entry,
              category: FEEDBACK_STATUS_LABEL[entry.status] || "Offen",
              description: entry.comment || undefined,
            })),
          })
          if (!item) return
          await ctx.ui.dialog.alert({ title: item.title || "Feedback", message: feedbackMineDetails(item) })
        }
      }
      const state = { ...feedbackParse(input), masked: Boolean(vault) }
      let cursor = "send"
      for (;;) {
        const lines = feedbackSummary(state, exported).split("\n")
        const choice = await ctx.ui.dialog.select({
          title: "Feedback an den LLM-Router",
          current: cursor,
          options: [
            { title: "Bewertung: " + FEEDBACK_RATING_LABEL[state.rating || ""], value: "rating", description: "gut, schlecht oder ohne" },
            { title: "Kommentar: " + (state.comment || "–"), value: "comment", description: "was gut oder schlecht war" },
            {
              title: state.masked ? "Daten: maskiert" : "Daten: KLARTEXT",
              value: "masked",
              description: vault ? "umschalten: maskiert (Platzhalter) oder Klartext (echte Namen und Werte)" : "ohne PII-Dienst nur Klartext",
            },
            { title: "Senden", value: "send", description: lines[0] + " · " + lines[1] },
            { title: "Meine Feedbacks ansehen", value: "mine", description: "was du gesendet hast, mit Status und Antworten" },
            { title: "Abbrechen", value: "cancel" },
          ],
        })
        if (!choice || choice === "cancel") return
        cursor = choice
        if (choice === "rating") {
          const rating = await ctx.ui.dialog.select({
            title: "Bewertung",
            current: state.rating || "",
            options: [
              { title: FEEDBACK_RATING_LABEL.good, value: "good" },
              { title: FEEDBACK_RATING_LABEL.bad, value: "bad" },
              { title: FEEDBACK_RATING_LABEL[""], value: "" },
            ],
          })
          if (rating !== undefined) state.rating = rating
        } else if (choice === "comment") {
          const comment = await ctx.ui.dialog.prompt({ title: "Kommentar", description: "Optional: was war gut oder schlecht?", value: state.comment })
          if (comment !== undefined) state.comment = comment.trim().slice(0, FEEDBACK_MAX_COMMENT)
        } else if (choice === "mine") {
          await mineList()
        } else if (choice === "masked") {
          if (vault) state.masked = !state.masked
        } else if (choice === "send") {
          if (!state.masked) {
            const sure = await ctx.ui.dialog.confirm({
              title: "Klartext senden?",
              message: "Der Chat geht mit allen Namen, Adressen und Werten an den Router und ist dort auf der Seite „Feedback“ lesbar.",
              label: { confirm: "Klartext senden", cancel: "Zurück" },
            })
            if (!sure) continue
          }
          try {
            let transcript = exported
            let replaced = 0
            if (state.masked) {
              const masked = feedbackMask(exported, await vault.tokens(sessionID))
              transcript = masked.value
              replaced = masked.replaced
            }
            const result = await feedbackRouter.feedback(feedbackPayload({
              exported: transcript, sessionID, rating: state.rating, comment: state.comment, masked: state.masked,
              client: { app: "tui", plugin: feedbackPluginVersion(), hostname: os.hostname(), os: os.platform() + " " + os.release() },
            }))
            say(`Feedback gesendet (Nr. ${result && result.id}${state.masked ? `, ${replaced} Wert(e) maskiert` : ", Klartext"}).`, "success")
          } catch (error) {
            failed(error)
          }
          return
        }
      }
    }

    // ---- /wissen: which collections take part in this chat ---------------------------------

    const wissen = createWissenRunner({ spawn, exists: (file) => fs.existsSync(file), path, env: process.env, home: os.homedir(), platform: process.platform })
    // The chat's working directory: where the session runs, else where the terminal was started.
    async function sessionDirectory(sessionID) {
      const info = await sessionInfo(sessionID)
      return (info && info.location && info.location.directory) || (ctx.location && ctx.location.directory) || process.cwd()
    }

    let wissenOpen = false
    async function wissenPanel(sessionID) {
      const say = (message, variant) => ctx.ui.toast.show({ variant: variant || "info", title: "Wissen", message })
      if (!sessionID) return say("Kein Chat geöffnet.")
      if (wissenOpen) return
      wissenOpen = true
      try {
        const directory = await sessionDirectory(sessionID)
        const call = (change, name) => wissen(wissenChatArgs(sessionID, directory, change, name))
        let data = await call("")
        let cursor
        for (;;) {
          // Dabei on top, Nicht dabei below; the opencode search filters by name (results flat, so
          // the footer says whether a collection is on).
          const groups = wissenGroups(data, "")
          const row = (category) => (item) => ({ title: item.name, value: item.name, category, description: item.description || wissenFiles(item.files), footer: item.on ? "an" : "aus" })
          const options = [...groups.on.map(row("Dabei")), ...groups.off.map(row("Nicht dabei"))]
          let next = null
          const chosen = await ctx.ui.dialog.select({
            title: "Wissen in diesem Chat",
            placeholder: "Suchen",
            ...(cursor !== undefined && options.some((option) => option.value === cursor) ? { current: cursor } : {}),
            options: options.length ? options : [{ title: "Keine Sammlungen.", value: null, disabled: true }],
            actions: data.changed ? [{ bind: "ctrl+r", title: "Zurücksetzen", selection: "none", onTrigger: () => { next = "reset"; ctx.ui.dialog.clear() } }] : [],
          })
          try {
            if (next === "reset") { data = await call("reset"); continue }
            if (chosen === undefined || chosen === null) return
            const item = (data.collections || []).find((entry) => entry.name === chosen)
            if (!item) continue
            cursor = chosen
            data = await call(item.on ? "off" : "on", item.name)
          } catch (error) {
            say(wissenMessage(error), "error")
          }
        }
      } catch (error) {
        say(wissenMessage(error), "error")
      } finally {
        wissenOpen = false
      }
    }

    // /pii-modus: »Ich entscheide« or »Automatisch« for this chat (the service keeps it; the bar
    // above the app's chat shows the same). Back to »Ich entscheide«: asked whether to look at the
    // values masked without a decision.
    const modePanel = async (sessionID) => {
      const say = (message, variant) => ctx.ui.toast.show({ variant: variant || "info", title: "PII-Schutz", message })
      if (!vault || !sessionID) return say("Kein Chat oder kein PII-Dienst.", "warning")
      if (piiModeFixed(options)) return say("Von der Verwaltung festgelegt.", "warning")
      // The chat's model, as its last request ran (PII_MODEL_EVENT): a local one is never checked.
      const session = ctx.data && ctx.data.session && typeof ctx.data.session.get === "function" ? ctx.data.session.get(sessionID) : null
      const local = localChats.has(sessionID) ? localChats.get(sessionID) : Boolean(session && piiLocalModel(session.model, options))
      if (local) return say(PII_LOCAL_NOTE, "info")
      try {
        const now = await vault.mode(sessionID)
        const chosen = await ctx.ui.dialog.select({
          title: "Neue personenbezogene Daten in diesem Chat",
          current: now.mode,
          options: [{ title: PII_MODE_LABEL.ask, value: "ask", description: "Neue personenbezogene Daten werden dir zur Entscheidung gezeigt" },
            { title: PII_MODE_LABEL.auto, value: "auto", description: "Neue personenbezogene Daten werden ohne Rückfrage geschützt" }],
        })
        if (!chosen || chosen === now.mode) return
        const after = await vault.setMode(sessionID, chosen)
        say(PII_MODE_LABEL[after.mode] + ".", "success")
        if (after.mode === "ask" && after.auto_values > 0) {
          const look = await ctx.ui.dialog.confirm({ title: "PII-Schutz",
            message: piiRevisitQuestion(after.auto_values), label: { confirm: "Prüfen", cancel: "Behalten" } })
          if (look) await findingsPanel(sessionID)
          else await vault.keepAuto(sessionID)
        }
      } catch (error) {
        say(String((error && error.message) || error), "error")
      }
    }

    const statusPanel = async () => {
      const info = { dialog: open, autoReview: options.autoReview, url: vaultURL, options }
      if (vault) {
        try {
          info.health = await vault.health()
          info.stats = await vault.stats()
          info.me = await vault.me().catch(() => null)   // a service before 1.2.0 does not know the route
          if (currentSession()) info.mode = (await vault.mode(currentSession()).catch(() => null) || {}).mode
        } catch (error) {
          info.error = String((error && error.message) || error)
        }
      }
      return ctx.ui.dialog.alert({ title: "PII-Status", message: piiStatusReport(currentSession(), info) })
    }

    // ---- Gründlich prüfen (Belege, phase 2): the cost first, then the agent »Prüfer« ------------
    // /pruefen [Datei …]: the chat's newest answer (and the named files) – the estimate from the size
    // of what the standard check read for it, at Lyric's prices; »Prüfen« starts the command
    // belege-pruefer (a child session of the chat, the chat's own requests stay as they were).
    const belConfig = process.env.XDG_CONFIG_HOME ? path.join(process.env.XDG_CONFIG_HOME, "opencode") : path.join(os.homedir(), ".config", "opencode")
    function belEntries(sessionID) {
      try {
        return fs.readFileSync(path.join(belConfig, "opencode4brain", "belege", String(sessionID).replace(/[^A-Za-z0-9_-]/g, "_") + ".jsonl"), "utf8")
          .split("\n").filter((l) => l.trim()).map((l) => { try { return JSON.parse(l) } catch { return null } }).filter(Boolean)
      } catch { return [] }
    }
    const belWords = (text) => (String(text || "").match(/"[^"]+"|'[^']+'|\S+/g) || []).map((w) => w.replace(/^["']|["']$/g, ""))
    async function pruefenPanel(sessionID, input) {
      const say = (message, variant) => ctx.ui.toast.show({ variant: variant || "info", title: "Gründlich prüfen", message })
      if (!sessionID) return say("Kein Chat geöffnet.")
      let newest = null
      try { newest = belNewestAnswer(((await ctx.client.experimental.session.export({ sessionID })) || {}).messages) } catch {}
      if (!newest) return say("In diesem Chat gibt es noch keine Antwort zum Prüfen.")
      const entry = belEntries(sessionID).reverse().find((e) => e.kind === "pruefung" && e.messageID === newest.messageID)
      const files = belWords(input)
      let chars = (entry && Number(entry.umfang)) || newest.chars
      for (const file of files) { try { chars += fs.statSync(path.resolve(file)).size } catch {} }
      for (const f of (entry && entry.dateien) || []) { try { chars += fs.statSync(f.file).size } catch {} }
      const prices = belLyricPrices((file) => fs.readFileSync(file, "utf8"), piiConfigFiles(process.env, os.homedir()))
      const ok = await ctx.ui.dialog.confirm({ title: "Gründlich prüfen",
        message: `Gründlich prüfen kostet ${belCentText(belDetailCents(chars, prices))}. Starten?`, label: { confirm: "Prüfen", cancel: "Abbrechen" } })
      if (!ok) return
      try {
        await ctx.client.session.command({ sessionID, name: "belege-pruefer", text: ["Prüfauftrag " + newest.messageID, ...files].join("\n") })
        say("Die gründliche Prüfung läuft. Der Bericht erscheint im Chat.")
      } catch (error) {
        say("Die gründliche Prüfung konnte nicht starten: " + String((error && error.message) || error), "error")
      }
    }

    ctx.keymap.layer(() => ({
      // Reachable from the prompt as well, so /pii shows in slash completion.
      mode: "global",
      commands: [{
        id: "opencode4brain.status",
        title: "PII-Status",
        description: "Ob der PII-Dienst erreichbar ist, was er gespeichert hat und welche Modelle als lokal gelten",
        group: "PII-Schutz",
        palette: true,
        slash: { name: "pii-status" },
        run: () => void statusPanel(),
      }, {
        id: "opencode4brain.review",
        title: "Personenbezogene Daten in diesem Chat",
        description: "Maskierte Werte dieses Chats ansehen und als korrekt oder Fehlalarm einstufen",
        group: "PII-Schutz",
        palette: true,
        slash: { name: "pii" },
        run: () => void findingsPanel(currentSession()),
      }, {
        id: "opencode4brain.mode",
        title: "PII: Ich entscheide oder automatisch",
        description: "Ob neue Funde in diesem Chat dir gezeigt oder ohne Rückfrage geschützt werden",
        group: "PII-Schutz",
        palette: true,
        slash: { name: "pii-modus" },
        run: () => void modePanel(currentSession()),
      }, {
        id: "opencode4brain.feedback",
        title: "Feedback senden",
        description: "Diesen Chat mit Bewertung (gut/schlecht) und Kommentar an den LLM-Router schicken: /feedback [good|bad] [Kommentar]",
        group: "llm-router",
        palette: true,
        slash: { name: "feedback", arguments: true },
        run: (input) => void feedbackPanel(currentSession(), input),
      }, {
        id: "opencode4brain.wissen",
        title: "Wissen in diesem Chat",
        description: "Wissen in diesem Chat",
        group: "Wissen",
        palette: true,
        slash: { name: "wissen" },
        run: () => void wissenPanel(currentSession()),
      }, {
        id: "opencode4brain.moa",
        title: "MoA-Details",
        description: "Welche Modelle beim Expertengremium (MoA) mitgewirkt haben",
        group: "llm-router",
        palette: true,
        slash: { name: "moa" },
        run: () => void moaPanel(currentSession()),
      }, {
        id: "opencode4brain.pruefen",
        title: "Gründlich prüfen",
        description: "Die letzte Antwort und ihre Dateien gründlich prüfen lassen (zeigt zuerst die Kosten): /pruefen [Dateien]",
        group: "Belege",
        palette: true,
        slash: { name: "pruefen", arguments: true },
        run: (input) => void pruefenPanel(currentSession(), input),
      }],
    }))


    // ---- Mail und Kalender: a draft waits for the user (core.js MAIL_EVENT) ---------------------
    // The same three choices as in Brain Agent: send, change, drop; »Später« leaves it waiting.
    const outbox = createMailOutbox({
      spawn, readFile: (file) => fs.readFileSync(file, "utf8"), createHmac: crypto.createHmac,
      writeTemp: (text) => {
        const file = path.join(os.tmpdir(), "brain-mail-" + crypto.randomBytes(6).toString("hex") + ".txt")
        fs.writeFileSync(file, text, { mode: 0o600 })
        return file
      },
      remove: (file) => fs.rmSync(file, { force: true }),
      env: process.env, home: os.homedir(), platform: process.platform,
    })
    let mailOpen = false
    async function mailDialog(id) {
      if (mailOpen) return
      mailOpen = true
      const say = (message, variant) => ctx.ui.toast.show({ variant: variant || "info", title: "Mail und Kalender", message })
      try {
        let view = await outbox.show(id)
        for (;;) {
          if (view.status !== "wartet") return
          const shown = mailApprovalView(view)
          const rows = [
            { title: "✔ " + MAIL_TEXT.send, value: "send" },
            { title: MAIL_TEXT.edit + " …", value: "edit" },
            { title: MAIL_TEXT.drop, value: "drop" },
            { title: MAIL_TEXT.later, value: "later" },
            ...shown.rows.map((row, i) => ({ title: row.value, value: "row:" + i, category: row.label })),
            ...shown.attachments.map((a) => ({ title: a.name + " · " + a.size, value: "att:" + a.key, category: "Anhänge",
              ...(a.note ? { description: a.note } : {}) })),
            ...shown.text.split("\n").map((line, i) => ({ title: line || " ", value: "text:" + i, category: "Text" })),
          ]
          const chosen = await ctx.ui.dialog.select({ title: shown.title, placeholder: "Enter: wählen", current: "send", options: rows })
          if (chosen === "send") {
            await outbox.send(id, view.hash)
            return say(MAIL_TEXT.sent, "success")
          }
          if (chosen === "drop") {
            await outbox.drop(id)
            return say(MAIL_TEXT.dropped)
          }
          if (chosen === "edit") {
            const isMail = String(view.art || "").startsWith("mail-")
            const field = await ctx.ui.dialog.select({
              title: MAIL_TEXT.edit, options: [
                ...(view.art === "termin-antwort" ? [] : [{ title: "Betreff", value: "betreff" }]),
                ...(isMail && view.art !== "mail-antworten" && view.art !== "mail-allen" ? [{ title: "An", value: "an" }] : []),
                { title: "Text", value: "text" },
                { title: "Zurück", value: "back" },
              ],
            })
            if (!field || field === "back") continue
            const o = view.inhalt || {}
            const current = field === "an" ? (o.an || []).join(", ") : field === "text" ? String(o.text || "").replace(/\n/g, "\\n") : String(o[field] || "")
            const value = await ctx.ui.dialog.prompt({ title: field === "an" ? "An" : field === "text" ? "Text" : "Betreff",
              description: field === "text" ? "Neue Zeile: \\n" : undefined, value: current })
            if (value === undefined || value === null) continue
            const change = field === "an" ? { an: mailPeople(value) } : field === "text" ? { text: String(value).replace(/\\n/g, "\n") } : { [field]: String(value) }
            view = await outbox.change(id, mailDraftFile(view, change))
            say(MAIL_TEXT.changed)
            continue
          }
          if (typeof chosen === "string" && chosen.startsWith("att:")) {
            const sure = await ctx.ui.dialog.select({ title: "Anhang entfernen?", options: [{ title: "Entfernen", value: "remove" }, { title: "Zurück", value: "back" }] })
            if (sure === "remove") {
              view = await outbox.change(id, mailDraftFile(view, mailWithout(view, chosen.slice(4))))
              say(MAIL_TEXT.changed)
            }
            continue
          }
          if (typeof chosen === "string" && (chosen.startsWith("row:") || chosen.startsWith("text:"))) continue
          return say(MAIL_TEXT.kept)
        }
      } catch (error) {
        say(String((error && error.message) || error), "error")
      } finally {
        mailOpen = false
      }
    }

    // ---- questions of the content check (inhalte.js): the request waits for this ----------
    // The server half holds the request and announces the question; this screen takes it (opencode's
    // RPC »fragen« in the chat's folder) and sends the answers (»antworten«). Escape: the safe side.
    let frageOpen = false
    async function rpcCall(method, input, directory) {
      const rpc = ctx.client && ctx.client.rpc
      if (!rpc || typeof rpc.call !== "function") throw new Error("no rpc")
      const once = async (where) => {
        const result = await rpc.call({ rpcID: PII_RPC.id, method, input, ...(where ? { location: { directory: where } } : {}) })
        return (result && (result.output || (result.data && result.data.output))) || {}
      }
      try { return await once(directory) } catch (error) { if (!directory) throw error; return once("") }
    }
    async function frageDialog(frage, directory) {
      const items = Array.isArray(frage.items) ? frage.items : []
      const answers = {}
      const title = "Rückfrage zur Sicherheit · die Anfrage wartet"
      // »Fundstellen ansehen«: asked only now, then back to the question
      const showMore = async (chosen) => {
        const id = String(chosen).slice(5)
        const item = items.find((one) => one.id === id)
        let out = null
        try { out = await rpcCall("fundstellen", { id: frage.id, item: id }, directory) } catch {}
        await ctx.ui.dialog.alert({ title: "Fundstellen", message: inhFundText(item, out) })
      }
      if (items.length === 1) {
        for (;;) {
          const chosen = await ctx.ui.dialog.select({ title, options: inhFrageRows(items, answers) })
          if (typeof chosen === "string" && chosen.startsWith("mehr:")) { await showMore(chosen); continue }
          return { [items[0].id]: chosen === "ja" ? "ja" : "nein" }
        }
      }
      let cursor = "send"
      for (;;) {
        const chosen = await ctx.ui.dialog.select({ title, placeholder: "Enter: zulassen ↔ nicht zulassen", current: cursor, options: inhFrageRows(items, answers) })
        if (chosen === undefined || chosen === null) return Object.fromEntries(items.map((item) => [item.id, "nein"]))
        if (typeof chosen === "string" && chosen.startsWith("mehr:")) { cursor = chosen; await showMore(chosen); continue }
        if (chosen === "send") return Object.fromEntries(items.map((item) => [item.id, answers[item.id] === "ja" ? "ja" : "nein"]))
        const id = String(chosen).replace(/^item:/, "")
        answers[id] = answers[id] === "ja" ? "nein" : "ja"
        cursor = chosen
      }
    }
    async function takeFragen(sessionID, directory) {
      if (frageOpen) return
      frageOpen = true
      try {
        const out = await rpcCall("fragen", { sessionID }, directory)
        for (const frage of Array.isArray(out.fragen) ? out.fragen : []) {
          void ctx.attention.notify({ title: "Rückfrage", message: "Brain Agent wartet auf deine Entscheidung." })
          const answers = await frageDialog(frage, directory)
          await rpcCall("antworten", { id: frage.id, answers }, directory)
        }
      } catch {
        // an older server half, or the question is gone: nothing to show
      } finally {
        frageOpen = false
      }
    }

    // No timer and no polling: the server half announces a new review on opencode's event stream,
    // and this screen takes it. A review of another chat is left alone (its values are masked
    // and can be rated through /pii).
    const listeners = []
    // What brain-setup's update service says: a new version, an update the administrator
    // forces (also as a system notification), done, failed.
    listeners.push(ctx.data.on(UPDATE_EVENT, (event) => {
      const notice = (event && event.data) || {}
      if (!notice.message) return
      ctx.ui.toast.show({ variant: updateToastVariant(notice.kind, "tui"), title: notice.title, message: notice.message,
        ...(notice.kind === "forced" ? { duration: 60000 } : {}) })
      if (notice.kind === "forced") void ctx.attention.notify({ title: notice.title, message: notice.message })
    }))
    // A question of the content check holds the request of the chat shown.
    listeners.push(ctx.data.on(INH_QUESTION_EVENT, (event) => {
      const data = (event && event.data) || {}
      if (!data.frageID || data.sessionID !== currentSession()) return
      void takeFragen(data.sessionID, data.directory)
    }))
    // Belege of an answer (src/belege.js): one short line after it, in the chat it belongs to;
    // nothing for an answer without sources or a check that is still running.
    listeners.push(ctx.data.on(BEL_EVENT, (event) => {
      const data = (event && event.data) || {}
      const entry = data.entry || {}
      if (entry.kind !== "pruefung" || data.sessionID !== currentSession() || typeof entry.summary !== "string") return
      ctx.ui.toast.show({ variant: entry.counts && entry.counts.widerspruch ? "warning" : "info", title: "Belege", message: entry.summary + (entry.quellenlos ? " – stammen nicht aus gelesenen Unterlagen" : "") })
    }))
    // A draft of brain-mail waits for the user's approval: shown in the chat it belongs to.
    listeners.push(ctx.data.on(MAIL_EVENT, (event) => {
      const data = (event && event.data) || {}
      if (!data.id || data.sessionID !== currentSession()) return
      void ctx.attention.notify({ title: "Mail und Kalender", message: "Ein Entwurf wartet auf deine Freigabe." })
      void mailDialog(data.id)
    }))
    if (vault) {
      listeners.push(ctx.data.on(PII_MODEL_EVENT, (event) => {
        const data = (event && event.data) || {}
        if (data.sessionID) localChats.set(data.sessionID, Boolean(data.local))
      }))
      // »Automatisch schützen«: a short notice in the chat it concerns.
      listeners.push(ctx.data.on(PII_MASKED_EVENT, (event) => {
        const data = (event && event.data) || {}
        const message = piiMaskedNotice(data.count)
        if (message && data.sessionID === currentSession()) ctx.ui.toast.show({ variant: "info", title: "PII-Schutz", message })
      }))
    }
    if (vault && options.autoReview !== false) {
      listeners.push(ctx.data.on(PII_REVIEW_EVENT, (event) => {
        const data = (event && event.data) || {}
        if (open || !data.reviewID || data.sessionID !== currentSession()) return
        vault.attend(data.reviewID).then((review) => {
          void ctx.attention.notify({ title: "PII-Prüfung", message: (review.items || []).length + " Fund(e) warten auf deine Entscheidung." })
          return reviewDialog(review)
        }).catch(() => {})
      }))
    }
    if (watchMoa) {
      // First look when a turn starts (remembers what is there), announcement when it ends.
      for (const type of ["session.execution.started", "session.execution.succeeded"]) {
        listeners.push(ctx.data.on(type, (event) => {
          const sessionID = event && event.data && event.data.sessionID
          if (sessionID && sessionID === currentSession()) watchMoa(sessionID).catch(() => {})
        }))
      }
    }
    return () => listeners.forEach((off) => typeof off === "function" && off())
  },
}

export default plugin
