// Terminal UI half: the review of new PII findings while a request is held (opened by an event
// from the server half, never by polling), /pii for the
// findings and ratings of the chat, /pii-status, /moa (details of the router's MoA runs) and
// /wissen (which collections take part in the chat).
import { spawn } from "node:child_process"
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
    // with the keys that otherwise act on all. The app and the desktop app tick boxes instead.
    const MARK = "✓ "
    async function markMatching(entries, marks, keyOf) {
      const query = await ctx.ui.dialog.prompt({ title: "Markieren", placeholder: "Suchen (leer: alle)" })
      if (query === undefined || query === null) return
      const hits = piiFilter(entries, query, "")
      const all = hits.length > 0 && hits.every((entry) => marks.has(keyOf(entry)))
      for (const entry of hits) { if (all) marks.delete(keyOf(entry)); else marks.add(keyOf(entry)) }
    }

    // ---- review of new findings: the request waits for this -----------------------

    async function reviewDialog(review) {
      if (open) return
      open = true
      const items = review.items || []
      const choices = {}
      const marks = new Set()
      let cursor = "apply"
      let sort = null
      const finish = async (decisions, rest, message) => {
        const result = await vault.resolve(review.id, decisions, rest)
        if (result && result.status === "resolved") toast(message, "success")
        else toast("Nur für diesen Chat maskiert.")
      }
      try {
        for (;;) {
          let next = null
          let picked = null
          const close = (action) => (value) => { next = action; picked = value; ctx.ui.dialog.clear() }
          const rows = [{
            title: "✔ Übernehmen und fortfahren",
            value: "apply",
            description: piiChoiceSummary(items, choices),
          }]
          // Not yet decided on top, decided below; the cursor stays on the value just chosen.
          // Sorted (ctrl+s) each part is one list; otherwise grouped by type.
          const parts = piiReviewParts(items, choices)
          const choiceOf = (item) => choices[item.index] || "confirmed"
          const grouped = (list) => (sort ? [{ title: piiSortLabel(sort), items: piiSortList(list, sort, choiceOf) }].filter((group) => group.items.length)
            : piiReviewGroups(list))
          for (const [label, list] of [["Ohne Entscheidung", parts.open], ["Bewertet", parts.decided]]) for (const group of grouped(list)) {
            for (const item of group.items) {
              rows.push({
                title: (marks.has(item.index) ? MARK : "") + piiItemTitle(item),
                value: item.index,
                category: `${label} · ${group.title} (${group.items.length})`,
                description: [piiContextLine(item, 30), item.source, item.masked && "bisher ohne Entscheidung maskiert"].filter(Boolean).join(" · "),
                footer: choices[item.index] ? piiDecisionLabel(item, choices[item.index], true) : "(" + piiDecisionLabel(item, "confirmed", true) + ")",
              })
            }
          }
          const some = marks.size
          const chosen = await ctx.ui.dialog.select({
            title: `PII-Prüfung · ${items.length} ${items.length === 1 ? "neuer Fund" : "neue Funde"} · die Anfrage wartet`
              + (some ? ` · ${some} markiert` : "") + (sort ? " · " + piiSortLabel(sort) : ""),
            placeholder: "Enter: maskieren → Fehlalarm → nur dieser Chat",
            current: cursor,
            options: rows,
            actions: [
              { bind: "tab", title: "Markieren", onTrigger: close("mark") },
              { bind: "alt+a", title: "Treffer markieren", selection: "none", onTrigger: close("match") },
              { bind: "ctrl+g", title: some ? "Markierte maskieren" : "Alle maskieren und merken", selection: "none", onTrigger: close("confirmed") },
              { bind: "ctrl+f", title: some ? "Markierte Fehlalarm" : "Alle Fehlalarm", selection: "none", onTrigger: close("false_positive") },
              { bind: "ctrl+o", title: some ? "Markierte nur dieser Chat" : "Alle nur dieser Chat", selection: "none", onTrigger: close("once") },
              { bind: "ctrl+s", title: "Sortieren", selection: "none", onTrigger: close("sort") },
            ],
          })
          if (next === "sort") { sort = piiCycleSort(sort); continue }
          if (next === "mark") {
            if (typeof picked === "number") { if (marks.has(picked)) marks.delete(picked); else marks.add(picked); cursor = picked }
            continue
          }
          if (next === "match") { await markMatching(items, marks, (item) => item.index); continue }
          if (next && some) {
            // The marked ones get the choice and move down; the dialog stays.
            for (const index of marks) choices[index] = next
            marks.clear()
            continue
          }
          if (next === "false_positive") {
            const ok = await ctx.ui.dialog.confirm({ title: "Fehlalarm",
              message: `Alle ${items.length} als Fehlalarm merken?`,
              label: { confirm: "Merken" } })
            if (!ok) continue
          }
          if (next) return await finish({}, next, "Übernommen.")
          if (chosen === undefined || chosen === null) {
            // Closed without deciding: safe side, and asked again in the next chat.
            return await finish({}, "once", "Nur für diesen Chat maskiert.")
          }
          if (chosen === "apply") return await finish(choices, "confirmed", "Übernommen.")
          // Enter: first „maskieren“ (the value is decided now), then on through the three.
          choices[chosen] = choices[chosen] ? piiNextDecision(choices[chosen]) : "confirmed"
          cursor = chosen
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
          ...(finding.rating !== "open" ? [{ title: "Zurücksetzen", value: "reset" }] : []),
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

    async function decisionsPanel() {
      const marks = new Set()
      let cursor
      for (;;) {
        const [values, rules] = await Promise.all([vault.decisions(), vault.columnRules().catch(() => [])])
        const decisions = [
          ...rules.map((rule) => ({ rule, key: "r" + rule.id, text: piiColumnRuleLine(rule), entity_type: rule.entity_type })),
          ...values.map((item) => ({ item, key: `v${item.scope_id}|${item.entity_type}|${item.text}`, text: item.text, entity_type: item.entity_type })),
        ]
        for (const key of [...marks]) if (!decisions.some((entry) => entry.key === key)) marks.delete(key)
        let next = null
        let picked = null
        const close = (action) => (value) => { next = action; picked = value; ctx.ui.dialog.clear() }
        const chosen = await ctx.ui.dialog.select({
          title: "Gemerkte Entscheidungen" + (marks.size ? ` · ${marks.size} markiert` : ""),
          placeholder: "Suchen …",
          ...(cursor !== undefined && cursor < decisions.length ? { current: cursor } : {}),
          options: decisions.length
            ? decisions.map((entry, index) => entry.rule
              ? { title: (marks.has(entry.key) ? MARK : "") + entry.text, value: index, footer: "Enter löscht" }
              : {
                title: (marks.has(entry.key) ? MARK : "") + entry.text, value: index,
                description: `${piiType(entry.item.entity_type)} · ${entry.item.decision === "false_positive" ? "Fehlalarm" : "maskieren"} · ${piiDecisionReach(entry.item)}`,
                footer: "Enter löscht",
              })
            : [{ title: "Keine Entscheidungen gespeichert", value: null, disabled: true }],
          actions: [
            { bind: "tab", title: "Markieren", onTrigger: close("mark") },
            { bind: "alt+a", title: "Treffer markieren", selection: "none", onTrigger: close("match") },
            { bind: "ctrl+d", title: "Markierte löschen", selection: "none", onTrigger: close("delete") },
          ],
        })
        const remove = async (list) => {
          for (const entry of list) {
            if (entry.rule) await vault.deleteColumnRule(entry.rule.id)
            else await vault.decide(entry.item.scope_id, [{ entity_type: entry.item.entity_type, text: entry.item.text, decision: "reset" }])
          }
        }
        if (next === "mark") {
          if (typeof picked === "number") { const key = decisions[picked].key; if (marks.has(key)) marks.delete(key); else marks.add(key); cursor = picked }
          continue
        }
        if (next === "match") { await markMatching(decisions, marks, (entry) => entry.key); continue }
        if (next === "delete") {
          const list = decisions.filter((entry) => marks.has(entry.key))
          if (!list.length) { toast("Nichts markiert."); continue }
          if (await ctx.ui.dialog.confirm({ title: "Löschen", message: `${list.length} Entscheidungen löschen?`, label: { confirm: "Löschen" } })) {
            await remove(list)
            marks.clear()
          }
          continue
        }
        if (chosen === undefined || chosen === null) return
        const entry = decisions[chosen]
        cursor = chosen
        const ok = await ctx.ui.dialog.confirm({ title: "Löschen",
          message: entry.rule ? `${entry.text} löschen?` : `„${entry.text}“ (${piiType(entry.entity_type)}) löschen?`,
          label: { confirm: "Löschen" } })
        if (ok) await remove([entry])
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
      let sort = null
      let cursor
      const marks = new Set()
      const rated = (rating) => (PII_RATING[rating] ? PII_RATING[rating][0].toUpperCase() + PII_RATING[rating].slice(1) : rating)
      const leave = () => { group = null; load = 1000; order = null; cursor = undefined; marks.clear() }
      try {
        for (;;) {
          // A chat the service has never seen holds nothing yet.
          const query = group
            ? (group.column ? { limit: load, columns: "only", column: group.key } : { limit: load, columns: "only", type: group.entity_type })
            : { limit: load, columns: "group" }
          const data = await vault.findings(sessionID, query)
            .catch((error) => { if (error && error.status === 404) return { findings: [], groups: [] }; throw error })
          const kept = piiKeepOrder(order, data.findings)
          order = kept.map(piiFindingKey)
          // Sorted (ctrl+s) within each part: undecided on top stays.
          const findings = [...piiSortList(kept.filter((finding) => finding.rating === "open"), sort),
            ...piiSortList(kept.filter((finding) => finding.rating !== "open"), sort)]
          const openOnes = findings.filter((finding) => finding.rating === "open")
          const groups = group ? [] : data.groups || []
          const total = typeof data.total === "number" ? data.total : findings.length
          const values = typeof data.values === "number" ? data.values : findings.length
          let next = null
          let picked = null
          const close = (action) => (value) => { next = action; picked = value; ctx.ui.dialog.clear() }
          // Without a decision on top, rated below (columns a rule decided among them).
          const row = (finding, index) => ({
            title: (marks.has(piiFindingKey(finding)) ? MARK : "") + finding.text,
            value: index,
            category: finding.rating === "open" ? "Ohne Entscheidung" : "Bewertet",
            description: [piiType(finding.entity_type), finding.surfaces.length > 1 && "Schreibweisen: " + finding.surfaces.join(" · ")].filter(Boolean).join(" · "),
            footer: piiFindingFooter(finding),
          })
          const options = [
            ...findings.map(row).filter((option) => option.category === "Ohne Entscheidung"),
            ...groups.map((entry, index) => ({
              title: piiGroupTitle(entry), value: "group:" + index, category: "Bewertet",
              description: piiGroupExamples(entry),
              footer: [rated(entry.rating), entry.masked ? "maskiert" : "nicht maskiert"].join(" · "),
            })),
            ...findings.map(row).filter((option) => option.category === "Bewertet"),
            ...(total > findings.length ? [{ title: `Weitere laden (${total - findings.length})`, value: "more", category: "Mehr" }] : []),
            ...(group ? [{ title: "Zurück zur Übersicht", value: "back", category: "Mehr" }] : []),
          ]
          const some = marks.size
          const chosen = await ctx.ui.dialog.select({
            title: (group
              ? `${group.column ? piiGroupTitle(group) : piiType(group.entity_type) + " aus Tabellenspalten"} · ${total} Werte`
              : `PII in diesem Chat · ${values} Werte · ${typeof data.open === "number" ? data.open : openOnes.length} ohne Entscheidung`)
              + (some ? ` · ${some} markiert` : "") + (sort ? " · " + piiSortLabel(sort) : ""),
            placeholder: "Suchen …",
            // The cursor stays on the value just rated, wherever it stands now.
            ...(cursor !== undefined && findings.some((finding) => piiFindingKey(finding) === cursor)
              ? { current: findings.findIndex((finding) => piiFindingKey(finding) === cursor) } : {}),
            options: options.length ? options : [{ title: "Keine PII-Funde in diesem Chat.", value: null, disabled: true }],
            actions: [
              { bind: "tab", title: "Markieren", onTrigger: close("mark") },
              { bind: "alt+a", title: "Treffer markieren", selection: "none", onTrigger: close("match") },
              { bind: "ctrl+g", title: some ? "Markierte maskieren" : "Offene maskieren", selection: "none", onTrigger: close("confirmed") },
              { bind: "ctrl+f", title: some ? "Markierte Fehlalarm" : "Offene Fehlalarm", selection: "none", onTrigger: close("false_positive") },
              { bind: "ctrl+o", title: some ? "Markierte nur dieser Chat" : "Offene nur dieser Chat", selection: "none", onTrigger: close("once") },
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
            if (next === "match") { await markMatching(findings, marks, piiFindingKey); continue }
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
      const sessions = ctx.data && ctx.data.session
      let info = sessions && typeof sessions.get === "function" ? sessions.get(sessionID) : undefined
      if (!info && sessions && typeof sessions.sync === "function") {
        try { await sessions.sync(sessionID) } catch {}
        info = sessions.get(sessionID)
      }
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
          const row = (category) => (item) => ({ title: item.name, value: item.name, category, description: wissenFiles(item.files), footer: item.on ? "an" : "aus" })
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

    const statusPanel = async () => {
      const info = { dialog: open, autoReview: options.autoReview, url: vaultURL, options }
      if (vault) {
        try {
          info.health = await vault.health()
          info.stats = await vault.stats()
          info.me = await vault.me().catch(() => null)   // a service before 1.2.0 does not know the route
        } catch (error) {
          info.error = String((error && error.message) || error)
        }
      }
      return ctx.ui.dialog.alert({ title: "PII-Status", message: piiStatusReport(currentSession(), info) })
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
        title: "PII in diesem Chat",
        description: "Maskierte Werte dieses Chats ansehen und als korrekt oder Fehlalarm einstufen",
        group: "PII-Schutz",
        palette: true,
        slash: { name: "pii" },
        run: () => void findingsPanel(currentSession()),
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
      }],
    }))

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
