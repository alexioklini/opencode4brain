// Terminal UI half: /pii command and automatic review while the router holds a request.
// Many findings: grouped by kind, search over value, context, variants, occurrences and
// reason, filters, bulk actions on the shown set, rules, own votes.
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

    // ---- rules and own votes ----------------------------------------------------

    async function rulesAndVotes(sessionID) {
      let showRevoked = false
      for (;;) {
        const [ruleData, voteData] = await Promise.all([client.rules(sessionID, showRevoked), client.votes("", 0)])
        const rules = (ruleData && ruleData.rules) || []
        const votes = (voteData && voteData.votes) || []
        let next = null
        const chosen = await ctx.ui.dialog.select({
          title: "Regeln und Bewertungen",
          placeholder: "Suchen",
          options: [
            ...rules.map((rule) => ({
              title: `${DECISION[rule.decision] || rule.decision} · ${piiRuleScope(rule)}`,
              value: { rule },
              category: "Chat-Regeln",
              description: [rule.matched_count !== undefined && `${rule.matched_count} Gruppen`,
                rule.created_by && "von " + rule.created_by].filter(Boolean).join(" · ") || undefined,
              footer: rule.revoked_at ? "widerrufen" : "aktiv",
              disabled: Boolean(rule.revoked_at),
            })),
            ...(rules.length ? [] : [{ title: "Keine Chat-Regeln", value: null, category: "Chat-Regeln", disabled: true }]),
            ...(client.user
              ? votes.map((vote) => ({ title: vote.surface, value: { vote }, category: `Eigene Bewertungen (${voteData.total})`,
                  description: piiKind(vote.kind) + (vote.applies_to_teams && vote.applies_to_teams.length ? " · gilt für " + piiTeams(vote.applies_to_teams) : ""),
                  footer: "Fehlalarm" }))
              : [{ title: "Eigene Bewertungen gibt es nur mit der Option „user“", value: null, category: "Eigene Bewertungen", disabled: true }]),
          ],
          actions: [{ bind: "ctrl+t", title: showRevoked ? "Widerrufene ausblenden" : "Widerrufene zeigen", selection: "none",
            onTrigger: () => { next = "toggle"; ctx.ui.dialog.clear() } }],
        })
        if (next === "toggle") { showRevoked = !showRevoked; continue }
        if (!chosen) return
        if (chosen.rule) {
          const ok = await ctx.ui.dialog.confirm({ title: "Regel widerrufen",
            message: `${DECISION[chosen.rule.decision]} · ${piiRuleScope(chosen.rule)} widerrufen?`, label: { confirm: "Widerrufen" } })
          if (ok) await client.revokeRule(sessionID, chosen.rule.id)
        } else if (chosen.vote) {
          const ok = await ctx.ui.dialog.confirm({ title: "Bewertung zurücknehmen",
            message: `„${chosen.vote.surface}“ gilt danach wieder als PII, in allen deinen Chats.`, label: { confirm: "Zurücknehmen" } })
          if (ok) await client.withdrawVotes([chosen.vote.id])
        }
      }
    }

    // ---- the review list --------------------------------------------------------

    async function review(sessionID, automatic) {
      if (!sessionID) return toast("Keine Sitzung geöffnet.")
      if (open) return
      open = true
      const filter = { ...PII_EMPTY_FILTER }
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
          let query = ""
          let next = null
          const shown = () => (query ? filtered.filter((f) => piiSearchText(f, rules).includes(query)) : filtered)
          const close = (action) => () => { next = action; ctx.ui.dialog.clear() }
          const options = []
          for (const group of piiGroups(filtered)) {
            for (const finding of group.findings) {
              const variants = (finding.variants || []).length
              const first = (finding.occurrences || [])[0]
              options.push({
                title: finding.surface + (variants > 1 ? ` (+${variants - 1} Varianten)` : ""),
                value: finding,
                category: `${group.title} · ${group.open} offen von ${group.findings.length}`,
                description: [piiContext(finding, 28), first && piiOccurrenceText(first)].filter(Boolean).join(" · "),
                footer: finding.reason ? `${piiStatus(finding.status)} · ${piiReasonText(finding.reason, rules)}` : piiStatus(finding.status),
              })
            }
          }
          const counter = filtered.length === findings.length ? String(findings.length) : `${filtered.length} / ${findings.length}`
          const chosen = await ctx.ui.dialog.select({
            title: `PII-Prüfung · ${openCount} offen · ${counter} Funde${piiFilterActive(filter) ? " · gefiltert" : ""}`,
            placeholder: "Suchen in Wert, Kontext, Quelle, Grund",
            options: options.length ? options : [{ title: "Keine Treffer.", value: null, disabled: true }],
            search: (text, items) => {
              query = String(text || "").trim().toLocaleLowerCase("de")
              return query ? items.filter((item) => item.value && piiSearchText(item.value, rules).includes(query)) : items
            },
            actions: [
              { bind: "ctrl+g", title: "Angezeigte korrekt", selection: "none", onTrigger: close("confirmed") },
              { bind: "ctrl+f", title: "Angezeigte Fehlalarm", selection: "none", onTrigger: close("false_positive") },
              { bind: "ctrl+t", title: "Filter", selection: "none", onTrigger: close("filter") },
              { bind: "ctrl+r", title: "Regeln und Bewertungen", selection: "none", onTrigger: close("rules") },
            ],
          })
          try {
            if (next === "filter") { await filterMenu(filter, findings); continue }
            if (next === "rules") { await rulesAndVotes(sessionID); continue }
            if (next === "confirmed" || next === "false_positive") {
              const decisions = piiDecisionsFor(shown(), next)
              if (!decisions.length) { toast("Keine offenen Funde in der Anzeige."); continue }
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
            await findingMenu(sessionID, chosen, rules)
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

    ctx.keymap.layer(() => ({
      // Reachable from the prompt as well, so /pii shows in slash completion.
      mode: "global",
      commands: [{
        id: "opencode4brain.review",
        title: "PII-Prüfung",
        description: "PII-Funde dieser Sitzung als korrekt oder Fehlalarm einstufen",
        group: "llm-router",
        palette: true,
        slash: { name: "pii" },
        run: () => void review(currentSession(), false),
      }],
    }))

    const interval = Number(options.pollMs) > 0 ? Number(options.pollMs) : 1000
    const timer = setInterval(async () => {
      const sessionID = currentSession()
      // Every open session, not only while a request runs: the router decides at the
      // start of a request whether somebody reviews (interactive) or not (automatic).
      if (!sessionID || options.autoReview === false) return
      try {
        // Also while the dialog is open: each poll is the router's heartbeat that
        // keeps an "attended" request held until the decisions are made.
        const count = await client.pending(sessionID)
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
