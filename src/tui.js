// Terminal UI half: /pii command and automatic review while the router holds a request.
// Many findings: grouped by kind, search over value, context, variants, occurrences and
// reason (filter, ctrl+t), bulk actions on the filter set, chat rules.
import fs from "node:fs"
import os from "node:os"

function routerTransport(options) {
  const base = String(options.baseURL || "").replace(/\/+$/, "").replace(/\/v1$/, "")
  return async (method, path, body) => {
    const response = await fetch(base + path, {
      method,
      headers: {
        Authorization: "Bearer " + options.apiKey,
        ...(body === undefined ? {} : { "Content-Type": "application/json" }),
      },
      body: body === undefined ? undefined : JSON.stringify(body),
    })
    return { status: response.status, body: await response.text() }
  }
}

const DECISION = { confirmed: "Korrekt", false_positive: "Fehlalarm" }
const FILTER_FIELDS = [
  ["kind", "Art", "kinds"], ["status", "Status", "statuses"], ["origin", "Herkunft", "origins"],
  ["source", "Quelle", "sources"], ["validity", "Geltung", "validities"],
]

const plugin = {
  id: "opencode4brain",
  // Synchronous on purpose: keymap layers must be created under the plugin's owner.
  setup(ctx) {
    const options = piiResolveOptions(ctx.options, (file) => fs.readFileSync(file, "utf8"), process.env, os.homedir())
    if (!options.baseURL || !options.apiKey) {
      ctx.ui.toast.show({ variant: "error", title: "PII-Prüfung", message: "baseURL und apiKey fehlen in den Plugin-Optionen." })
      return
    }
    const client = createPiiClient(routerTransport(options), options)
    const modelNames = moaResolveNames((file) => fs.readFileSync(file, "utf8"), process.env, os.homedir())
    const watchMoa = createMoaWatcher(client, (run) =>
      ctx.ui.toast.show({ variant: run.status === "complete" ? "info" : "warning", title: "MoA", message: moaSummary(run, modelNames) }))
    let open = false
    let notified = ""

    const currentSession = () => {
      const route = ctx.ui.router.current()
      return route && route.type === "session" ? route.sessionID : ""
    }
    const toast = (message, variant) => ctx.ui.toast.show({ variant: variant || "info", title: "PII-Prüfung", message })
    const fail = (error) => toast(String((error && error.message) || error), "error")
    const falsePositiveHint = client.user
      ? "Wird freigegeben und als deine Bewertung gespeichert"
      : "Wird in dieser Sitzung freigegeben"

    // ---- one finding ------------------------------------------------------------

    function details(finding, rules) {
      const lines = [
        `Art: ${piiKind(finding.kind)} · Status: ${piiStatus(finding.status)}`,
        finding.reason ? "Grund: " + piiReasonText(finding.reason, rules) : "",
        "Kontext: " + piiContext(finding, 80),
      ]
      const variants = finding.variants || []
      if (variants.length > 1) {
        lines.push("", `Varianten (${variants.length}):`)
        for (const variant of variants) lines.push(`  ${variant.surface} · ${piiStatus(variant.status)}`)
      }
      const occurrences = finding.occurrences || []
      if (occurrences.length) {
        const total = finding.occurrence_count || occurrences.length
        lines.push("", `Vorkommen (${total}${total > occurrences.length ? `, neueste ${occurrences.length}` : ""}):`)
        for (const occurrence of occurrences) {
          lines.push(`  ${piiOccurrenceText(occurrence)}: ${piiContext({ ...occurrence, surface: finding.surface }, 30)}`)
        }
      }
      return lines.filter((line) => line !== null).join("\n")
    }

    async function decideOne(sessionID, id, decision, scope) {
      if (decision === "parts") {
        const text = await ctx.ui.dialog.prompt({
          title: "Teilweise Fehlalarm",
          description: "Wörter, die kein PII sind, durch Kommas getrennt (höchstens 8)",
          placeholder: "z. B. Mein",
        })
        const parts = piiParts(text)
        if (!parts) return
        await client.decide(sessionID, [{ id, decision: "false_positive", parts, ...(scope ? { scope } : {}) }])
        return
      }
      await client.decide(sessionID, [{ id, decision, ...(scope ? { scope } : {}) }])
    }

    async function decisionMenu(title, withParts) {
      return ctx.ui.dialog.select({
        title,
        options: [
          { title: "Korrekt erkannt", value: "confirmed", description: "Bleibt geschützt" },
          { title: "Fehlalarm", value: "false_positive", description: falsePositiveHint },
          ...(withParts ? [{ title: "Teilweise Fehlalarm …", value: "parts", description: "Nur einzelne Wörter freigeben" }] : []),
          { title: "Zurück", value: "back" },
        ],
      })
    }

    async function ruleMenu(sessionID, finding) {
      const target = await ctx.ui.dialog.select({
        title: "Regel für „" + finding.surface + "“",
        options: piiRuleTargets(finding).map((item) => ({
          title: item.title, value: item,
          description: item.scope === "chat" ? "Alle gleichen Werte in diesem Chat" : "Alle Funde aus dieser Fundstelle",
        })).concat([{ title: "Zurück", value: null }]),
      })
      if (!target) return
      const decision = await ctx.ui.dialog.select({
        title: target.title,
        options: [
          { title: "Als Fehlalarm freigeben", value: "false_positive", description: "Die Regel gilt nur in diesem Chat; keine Bewertung" },
          { title: "Als korrekt bestätigen", value: "confirmed" },
          { title: "Zurück", value: null },
        ],
      })
      if (!decision) return
      const result = await client.createRule(sessionID, decision, target)
      const rule = ((result && result.rules) || []).slice(-1)[0]
      toast(`Regel angelegt: ${DECISION[decision]} · ${piiRuleScope(target)}${rule && rule.matched_count !== undefined ? ` · ${rule.matched_count} Gruppen` : ""}`, "success")
    }

    async function findingMenu(sessionID, finding, rules) {
      const variants = finding.variants || []
      const choice = await ctx.ui.dialog.select({
        title: `${finding.surface} (${piiKind(finding.kind)}, ${piiStatus(finding.status)})`,
        options: [
          { title: "Korrekt erkannt", value: "confirmed", description: variants.length > 1 ? `Alle ${variants.length} Varianten` : "Bleibt geschützt" },
          { title: "Fehlalarm", value: "false_positive", description: falsePositiveHint },
          { title: "Teilweise Fehlalarm …", value: "parts", description: "Nur einzelne Wörter freigeben" },
          ...(variants.length > 1 ? [{ title: "Einzelne Variante entscheiden …", value: "variant", description: variants.map((v) => v.surface).join(", ") }] : []),
          { title: "Regel anlegen …", value: "rule", description: "Für eine Spalte, eine Quelle oder den ganzen Chat" },
          { title: "Details", value: "details", description: "Varianten, Vorkommen, Grund" },
          { title: "Zurück", value: "back" },
        ],
      })
      if (!choice || choice === "back") return
      if (choice === "details") return ctx.ui.dialog.alert({ title: finding.surface, message: details(finding, rules) })
      if (choice === "rule") return ruleMenu(sessionID, finding)
      if (choice === "variant") {
        const variant = await ctx.ui.dialog.select({
          title: "Variante von „" + finding.surface + "“",
          options: variants.map((v) => ({ title: v.surface, value: v, footer: piiStatus(v.status),
            description: piiContext(v, 30) })).concat([{ title: "Zurück", value: null }]),
        })
        if (!variant) return
        const decision = await decisionMenu(variant.surface, true)
        if (decision && decision !== "back") await decideOne(sessionID, variant.id, decision, "variant")
        return
      }
      if (choice !== "parts" && finding.status !== "pending") {
        // Rating again: only what the service lets the user change.
        const decisions = piiRedecisions([finding], choice)
        if (!decisions.length) return toast("Nicht änderbar: schon so bewertet oder durch Team bzw. Regel festgelegt.")
        return client.decide(sessionID, decisions)
      }
      await decideOne(sessionID, finding.id, choice, null)
    }

    // ---- filters ----------------------------------------------------------------

    async function filterMenu(filter, findings) {
      const values = piiFilterValues(findings)
      const label = (field, list) => (list.find((item) => item.id === filter[field]) || {}).title || "Alle"
      const fields = FILTER_FIELDS.filter(([, , list]) => values[list].length > 1)
      const field = await ctx.ui.dialog.select({
        title: "Filter",
        options: [
          { title: "Suche: " + (filter.search || "–"), value: "search", description: "Wert, Kontext, Varianten, Vorkommen, Grund" },
          ...fields.map(([key, title, list]) => ({ title: `${title}: ${label(key, values[list])}`, value: key })),
          ...(piiFilterActive(filter) ? [{ title: "Alle Filter zurücksetzen", value: "reset" }] : []),
          { title: "Zurück", value: null },
        ],
      })
      if (!field) return
      if (field === "reset") return Object.assign(filter, PII_EMPTY_FILTER)
      if (field === "search") {
        const text = await ctx.ui.dialog.prompt({ title: "Funde durchsuchen", value: filter.search, placeholder: "Wert, Kontext oder Quelle" })
        if (text !== undefined) filter.search = text.trim()
        return
      }
      const [, title, list] = FILTER_FIELDS.find(([key]) => key === field)
      const chosen = await ctx.ui.dialog.select({
        title,
        current: filter[field],
        options: [{ title: "Alle", value: "" }].concat(values[list].map((item) => ({
          title: item.title, value: item.id, ...(item.count ? { footer: String(item.count) } : {}) }))),
      })
      if (chosen !== undefined) filter[field] = chosen
    }

    // ---- chat rules -------------------------------------------------------------

    async function rulesPanel(sessionID) {
      let showRevoked = false
      for (;;) {
        const ruleData = await client.rules(sessionID, showRevoked)
        const rules = (ruleData && ruleData.rules) || []
        let next = null
        const chosen = await ctx.ui.dialog.select({
          title: "Chat-Regeln",
          options: rules.length
            ? rules.map((rule) => ({
                title: `${DECISION[rule.decision] || rule.decision} · ${piiRuleScope(rule)}`,
                value: rule,
                description: [rule.matched_count !== undefined && `${rule.matched_count} Gruppen`,
                  rule.created_by && "von " + rule.created_by].filter(Boolean).join(" · ") || undefined,
                footer: rule.revoked_at ? "widerrufen" : "aktiv – Enter zum Widerrufen",
                disabled: Boolean(rule.revoked_at),
              }))
            : [{ title: "Keine Chat-Regeln", value: null, disabled: true }],
          actions: [{ bind: "ctrl+t", title: showRevoked ? "Widerrufene ausblenden" : "Widerrufene zeigen", selection: "none",
            onTrigger: () => { next = "toggle"; ctx.ui.dialog.clear() } }],
        })
        if (next === "toggle") { showRevoked = !showRevoked; continue }
        if (!chosen) return
        const ok = await ctx.ui.dialog.confirm({ title: "Regel widerrufen",
          message: `${DECISION[chosen.decision]} · ${piiRuleScope(chosen)} widerrufen?`, label: { confirm: "Widerrufen" } })
        if (ok) await client.revokeRule(sessionID, chosen.id)
      }
    }

    // ---- the review list --------------------------------------------------------

    async function review(sessionID, automatic) {
      if (!sessionID) return toast("Keine Sitzung geöffnet.")
      if (open) return
      open = true
      const filter = { ...PII_EMPTY_FILTER }
      const shownRated = new Set()
      try {
        for (;;) {
          const [data, ruleData] = await Promise.all([client.review(sessionID), client.rules(sessionID, false).catch(() => null)])
          const rules = (ruleData && ruleData.rules) || []
          const findings = (data && data.findings) || []
          const openCount = piiOpenFindings(data).length
          if (!findings.length) {
            if (!automatic) toast("Keine PII-Funde in dieser Sitzung.")
            return
          }
          if (automatic && !openCount) return toast("Alles entschieden, die Anfrage läuft weiter.", "success")
          const filtered = piiFilter(findings, filter, rules)
          let next = null
          const close = (action) => () => { next = action; ctx.ui.dialog.clear() }
          // One block per person: the name with an action for everything, then new findings and,
          // folded until asked for, the ones already rated.
          const options = []
          const row = (finding, category) => {
            const variants = (finding.variants || []).length
            const first = (finding.occurrences || [])[0]
            options.push({
              title: finding.surface + (variants > 1 ? ` (+${variants - 1} Varianten)` : ""),
              value: { finding },
              category,
              description: [piiKind(finding.kind), piiContext(finding, 28), first && piiOccurrenceText(first)].filter(Boolean).join(" · "),
              footer: finding.reason ? `${piiStatus(finding.status)} · ${piiReasonText(finding.reason, rules)}` : piiStatus(finding.status),
            })
          }
          for (const person of piiIdentities(filtered)) {
            const counts = [person.fresh.length && `${person.fresh.length} neu`, person.rated.length && `${person.rated.length} bewertet`].filter(Boolean).join(" · ")
            options.push({ title: "Alles zu dieser Identität bewerten …", value: { bulk: person.findings, what: person.title },
              category: `${person.title} · ${counts}`, description: "Gilt für alle zugeordneten Funde, auch bereits bewertete" })
            if (person.fresh.length) {
              const category = `${person.title} › Neue Funde (${person.fresh.length})`
              if (person.fresh.length > 1) options.push({ title: "Alle neuen Funde bewerten …", value: { bulk: person.fresh, what: "neue Funde, " + person.title }, category })
              for (const finding of person.fresh) row(finding, category)
            }
            if (person.rated.length) {
              const category = `${person.title} › Bereits bewertet (${person.rated.length})`
              const shown = shownRated.has(person.id)
              options.push({ title: shown ? "▾ Einklappen" : "▸ Aufklappen", value: { toggle: person.id }, category })
              if (shown) {
                if (person.rated.length > 1) options.push({ title: "Alle bewerteten neu bewerten …", value: { bulk: person.rated, what: "bereits bewertet, " + person.title }, category })
                for (const finding of person.rated) row(finding, category)
              }
            }
          }
          const counter = filtered.length === findings.length ? String(findings.length) : `${filtered.length} / ${findings.length}`
          const chosen = await ctx.ui.dialog.select({
            title: `PII-Prüfung · ${openCount} offen · ${counter} Funde${piiFilterActive(filter) ? " · gefiltert" : ""}`,
            // No custom search: it would flatten the list and drop the group headers.
            // Bulk actions act on the filter set (ctrl+t), not on the quick search.
            placeholder: "Schnellsuche (Sammelaktionen wirken auf den Filter, ctrl+t)",
            options: options.length ? options : [{ title: "Keine Treffer.", value: null, disabled: true }],
            actions: [
              { bind: "ctrl+g", title: piiFilterActive(filter) ? "Gefilterte korrekt" : "Alle korrekt", selection: "none", onTrigger: close("confirmed") },
              { bind: "ctrl+f", title: piiFilterActive(filter) ? "Gefilterte Fehlalarm" : "Alle Fehlalarm", selection: "none", onTrigger: close("false_positive") },
              { bind: "ctrl+t", title: piiFilterActive(filter) ? "Filter (aktiv)" : "Filter", selection: "none", onTrigger: close("filter") },
              { bind: "ctrl+r", title: "Chat-Regeln", selection: "none", onTrigger: close("rules") },
            ],
          })
          try {
            if (next === "filter") { await filterMenu(filter, findings); continue }
            if (next === "rules") { await rulesPanel(sessionID); continue }
            if (next === "confirmed" || next === "false_positive") {
              const decisions = piiDecisionsFor(filtered, next)
              if (!decisions.length) { toast("Keine offenen Funde im Filter."); continue }
              if (next === "false_positive") {
                const ok = await ctx.ui.dialog.confirm({ title: "Fehlalarm",
                  message: `${decisions.length} Werte als Fehlalarm markieren? ${falsePositiveHint}.`, label: { confirm: "Markieren" } })
                if (!ok) continue
              }
              await client.decide(sessionID, decisions)
              toast(`${decisions.length} Funde: ${DECISION[next]}.`, "success")
              continue
            }
            if (!chosen) return
            if (chosen.toggle) {
              shownRated.has(chosen.toggle) ? shownRated.delete(chosen.toggle) : shownRated.add(chosen.toggle)
              continue
            }
            if (chosen.bulk) {
              const decision = await decisionMenu(chosen.what, false)
              if (!decision || decision === "back") continue
              const decisions = piiRedecisions(chosen.bulk, decision)
              if (!decisions.length) { toast("Nichts zu ändern: alles ist schon so bewertet oder durch Team bzw. Regel festgelegt."); continue }
              await client.decide(sessionID, decisions)
              toast(`${decisions.length} Werte: ${DECISION[decision]}.`, "success")
              continue
            }
            await findingMenu(sessionID, chosen.finding, rules)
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
      if (!sessionID) return toast("Keine Sitzung geöffnet.")
      try {
        const runs = await client.moaRuns(sessionID, 10)
        if (!runs.length) {
          return ctx.ui.dialog.alert({ title: "MoA", message: "Keine MoA-Läufe in dieser Sitzung (der Router behält sie eine Stunde)." })
        }
        while (true) {
          const run = await ctx.ui.dialog.select({
            title: "MoA-Läufe dieser Sitzung",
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

    const interval = Number(options.pollMs) > 0 ? Number(options.pollMs) : 1000
    const stats = createPollStats(interval)
    let pending = 0
    let pendingSession = ""
    const statusPanel = () => {
      const sessionID = currentSession()
      const running = sessionID ? piiSessionRunning(ctx.data, sessionID) : false
      return ctx.ui.dialog.alert({
        title: "PII-Status",
        message: piiStatusReport(Date.now(), sessionID, running, stats.snapshot(Date.now()),
          { pending, dialog: open, autoReview: options.autoReview }),
      })
    }

    ctx.keymap.layer(() => ({
      // Reachable from the prompt as well, so /pii shows in slash completion.
      mode: "global",
      commands: [{
        id: "opencode4brain.status",
        title: "PII-Status",
        description: "Ob opencode einen laufenden Zug meldet und wie oft das Plugin den Router fragt",
        group: "llm-router",
        palette: true,
        slash: { name: "pii-status" },
        run: () => void statusPanel(),
      }, {
        id: "opencode4brain.review",
        title: "PII-Prüfung",
        description: "PII-Funde dieser Sitzung als korrekt oder Fehlalarm einstufen",
        group: "llm-router",
        palette: true,
        slash: { name: "pii" },
        run: () => void review(currentSession(), false),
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

    const due = createPollPacer()
    const timer = setInterval(async () => {
      const sessionID = currentSession()
      if (sessionID !== pendingSession) {
        pendingSession = sessionID
        pending = 0
      }
      const running = sessionID ? piiSessionRunning(ctx.data, sessionID) : false
      stats.tick(running)
      // Only while a turn of the open session runs (see createPollPacer): the router
      // waits at the start of a turn for this client, so idle sessions stay silent.
      if (!due(Date.now(), sessionID, { running, dialog: open, pending })) return
      watchMoa(sessionID).catch(() => {})
      if (options.autoReview === false) return
      try {
        stats.asked(Date.now())
        // Also while the dialog is open: each poll tells the router that somebody
        // reviews, which keeps an "attended" request held until the decisions are made.
        const count = await client.pending(sessionID)
        pending = count
        if (open) return
        if (!count) {
          notified = ""
          return
        }
        if (notified !== sessionID) {
          notified = sessionID
          void ctx.attention.notify({ title: "PII-Prüfung", message: count + " Fund(e) warten auf deine Entscheidung." })
        }
        await review(sessionID, true)
      } catch {
        // The next tick tries again; a failing router is reported by the request itself.
      }
    }, interval)
    return () => clearInterval(timer)
  },
}

export default plugin
