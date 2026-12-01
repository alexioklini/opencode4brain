// Terminal UI half: the review of new PII findings while a request is held (opened by an event
// from the server half, never by polling), /pii for the
// findings and ratings of the chat, /pii-status, and /moa (details of the router's MoA runs).
import fs from "node:fs"
import os from "node:os"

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

    // ---- review of new findings: the request waits for this -----------------------

    async function reviewDialog(review) {
      if (open) return
      open = true
      const items = review.items || []
      const choices = {}
      let cursor = "apply"
      const finish = async (decisions, rest, message) => {
        const result = await vault.resolve(review.id, decisions, rest)
        if (result && result.status === "resolved") toast(message, "success")
        else toast("Diese Prüfung ist nicht mehr offen; die Werte wurden für diesen Chat maskiert.")
      }
      try {
        for (;;) {
          let next = null
          const close = (action) => () => { next = action; ctx.ui.dialog.clear() }
          const rows = [{
            title: "✔ Übernehmen und fortfahren",
            value: "apply",
            description: piiChoiceSummary(items, choices),
          }]
          for (const group of piiReviewGroups(items)) {
            for (const item of group.items) {
              rows.push({
                title: piiItemTitle(item),
                value: item.index,
                category: `${group.title} (${group.items.length})`,
                description: [piiContextLine(item, 30), item.source, item.masked && "bisher ohne Entscheidung maskiert",
                  piiIsColumn(item) && PII_COLUMN_NOTE].filter(Boolean).join(" · "),
                footer: piiDecisionLabel(item, choices[item.index] || "confirmed", true),
              })
            }
          }
          const chosen = await ctx.ui.dialog.select({
            title: `PII-Prüfung · ${items.length} ${items.length === 1 ? "neuer Fund" : "neue Funde"} · die Anfrage wartet`,
            placeholder: "Enter wechselt die Einstufung: maskieren → Fehlalarm → nur dieser Chat",
            current: cursor,
            options: rows,
            actions: [
              { bind: "ctrl+g", title: "Alle maskieren und merken", selection: "none", onTrigger: close("confirmed") },
              { bind: "ctrl+f", title: "Alle Fehlalarm", selection: "none", onTrigger: close("false_positive") },
              { bind: "ctrl+o", title: "Alle nur dieser Chat", selection: "none", onTrigger: close("once") },
            ],
          })
          if (next === "false_positive") {
            const ok = await ctx.ui.dialog.confirm({ title: "Fehlalarm",
              message: `Alle ${items.length} Einträge als Fehlalarm merken? ${piiFalsePositiveQuestion(items)}`,
              label: { confirm: "Merken" } })
            if (!ok) continue
          }
          if (next) return await finish({}, next, `${items.length} Funde: ${PII_DECISION[next]}. Die Anfrage läuft weiter.`)
          if (chosen === undefined || chosen === null) {
            // Closed without deciding: safe side, and asked again in the next chat.
            return await finish({}, "once", "Nicht entschieden: für diesen Chat maskiert. /pii zeigt die Funde.")
          }
          if (chosen === "apply") return await finish(choices, "confirmed", piiChoiceSummary(items, choices) + ". Die Anfrage läuft weiter.")
          choices[chosen] = piiNextDecision(choices[chosen] || "confirmed")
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
          { title: PII_DECISION.confirmed, value: "confirmed", description: "In allen deinen Chats, ohne erneut zu fragen" },
          { title: PII_DECISION.once, value: "once", description: "Im nächsten Chat wird wieder gefragt" },
          { title: PII_DECISION.false_positive, value: "false_positive", description: "Für dich nie mehr maskieren, in keinem deiner Chats" },
          { title: "Entscheidung löschen", value: "reset", description: "Bleibt in diesem Chat maskiert; beim nächsten Mal wird gefragt" },
          { title: "Schreibweisen und Platzhalter", value: "details" },
          { title: "Zurück", value: "back" },
        ],
      })
      if (!choice || choice === "back") return
      if (choice === "details") {
        return ctx.ui.dialog.alert({ title: finding.text,
          message: [`Art: ${piiType(finding.entity_type)} · ${piiFindingFooter(finding)}`, "", "Schreibweisen in diesem Chat:",
            ...finding.surfaces.map((surface, index) => `  ${index ? finding.token.replace("]]", "v" + (index + 1) + "]]") : finding.token}  ${surface}`)].join("\n") })
      }
      await rate(sessionID, [finding], choice)
    }

    async function decisionsPanel() {
      for (;;) {
        const [values, rules] = await Promise.all([vault.decisions(), vault.columnRules().catch(() => [])])
        const decisions = [...rules.map((rule) => ({ rule })), ...values]
        const chosen = await ctx.ui.dialog.select({
          title: "Meine gemerkten Entscheidungen",
          options: decisions.length
            ? decisions.map((item, index) => item.rule
              ? { title: "Spalte „" + item.rule.label + "“", value: index, category: "Spaltenregeln",
                  description: piiColumnRuleLine(item.rule), footer: "Enter löscht" }
              : {
                title: item.text, value: index, category: piiDecisionReach(item) === "nur ein Chat" ? "Einzelne Chats" : "Alle meine Chats",
                description: piiType(item.entity_type), footer: (item.decision === "false_positive" ? "Fehlalarm" : "maskieren") + " – Enter löscht",
              })
            : [{ title: "Keine Entscheidungen gespeichert", value: null, disabled: true }],
        })
        if (chosen === undefined || chosen === null) return
        const item = decisions[chosen]
        if (item.rule) {
          const sure = await ctx.ui.dialog.confirm({ title: "Spaltenregel löschen",
            message: `${piiColumnRuleLine(item.rule)}: Regel löschen? Beim nächsten Mal wird wieder nach der Spalte gefragt.`,
            label: { confirm: "Löschen" } })
          if (sure) await vault.deleteColumnRule(item.rule.id)
          continue
        }
        const ok = await ctx.ui.dialog.confirm({ title: "Entscheidung löschen",
          message: `„${item.text}“ (${piiType(item.entity_type)}): Entscheidung löschen? Beim nächsten Vorkommen wird wieder gefragt.`,
          label: { confirm: "Löschen" } })
        if (ok) await vault.decide(item.scope_id, [{ entity_type: item.entity_type, text: item.text, decision: "reset" }])
      }
    }

    async function findingsPanel(sessionID) {
      if (!vault) return toast("Der PII-Dienst ist nicht eingerichtet.", "error")
      if (!sessionID) return toast("Keine Sitzung geöffnet.")
      if (open) return
      open = true
      // The list is loaded a page at a time. Values that a column rule decided (a table brings
      // thousands) are one line per type; `group` is the type whose values are being looked at.
      let limit = PII_PAGE
      let group = null
      const rated = (rating) => (PII_RATING[rating] ? PII_RATING[rating][0].toUpperCase() + PII_RATING[rating].slice(1) : rating)
      try {
        for (;;) {
          const data = await vault.findings(sessionID, group ? { limit, columns: "only", type: group.entity_type } : { limit, columns: "group" })
          const findings = piiSortedFindings(data.findings)
          const openOnes = findings.filter((finding) => finding.rating === "open")
          const groups = group ? [] : data.groups || []
          const total = typeof data.total === "number" ? data.total : findings.length
          const values = typeof data.values === "number" ? data.values : findings.length
          let next = null
          const close = (action) => () => { next = action; ctx.ui.dialog.clear() }
          const options = [
            ...groups.map((entry, index) => ({
              title: piiGroupTitle(entry), value: "group:" + index, category: "Tabellenspalten",
              description: piiGroupExamples(entry),
              footer: [rated(entry.rating), "Spaltenregel", entry.masked ? "maskiert" : "nicht maskiert"].join(" · "),
            })),
            ...findings.map((finding, index) => ({
              title: finding.text + (finding.surfaces.length > 1 ? ` (+${finding.surfaces.length - 1} Schreibweisen)` : ""),
              value: index,
              category: rated(finding.rating),
              description: `${piiType(finding.entity_type)} · ${finding.token}`,
              footer: [piiReason(finding), finding.masked ? "maskiert" : "nicht maskiert"].filter(Boolean).join(" · "),
            })),
            ...(total > findings.length ? [{ title: `Weitere anzeigen (${total - findings.length})`, value: "more", category: "Mehr" }] : []),
            ...(group ? [{ title: "Zurück zur Übersicht", value: "back", category: "Mehr" }] : []),
          ]
          const chosen = await ctx.ui.dialog.select({
            title: group
              ? `${piiType(group.entity_type)} aus Tabellenspalten · ${total} Werte`
              : `PII in diesem Chat · ${values} Werte · ${typeof data.open === "number" ? data.open : openOnes.length} ohne Entscheidung`,
            placeholder: "Suchen …",
            options: options.length ? options : [{ title: "Keine PII-Funde in diesem Chat.", value: null, disabled: true }],
            actions: [
              { bind: "ctrl+g", title: "Offene maskieren und für mich merken", selection: "none", onTrigger: close("confirmed") },
              { bind: "ctrl+f", title: "Offene Fehlalarm", selection: "none", onTrigger: close("false_positive") },
              { bind: "ctrl+d", title: "Gemerkte Entscheidungen", selection: "none", onTrigger: close("decisions") },
            ],
          })
          try {
            if (next === "decisions") { await decisionsPanel(); continue }
            if (next) {
              if (!openOnes.length) { toast("Keine Werte ohne Entscheidung."); continue }
              if (next === "false_positive" && !(await ctx.ui.dialog.confirm({ title: "Fehlalarm",
                message: `${openOnes.length} Werte als Fehlalarm merken? Sie werden für dich nie mehr maskiert.`, label: { confirm: "Merken" } }))) continue
              await rate(sessionID, openOnes, next)
              toast(`${openOnes.length} Werte: ${PII_DECISION[next]}.`, "success")
              continue
            }
            if (chosen === "more") { limit += PII_PAGE; continue }
            if (chosen === "back") { group = null; limit = PII_PAGE; continue }
            if (typeof chosen === "string" && chosen.startsWith("group:")) { group = groups[Number(chosen.slice(6))]; limit = PII_PAGE; continue }
            if (chosen === undefined || chosen === null) {
              if (!group) return
              group = null
              limit = PII_PAGE
              continue
            }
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
      if (!sessionID) return toast("Keine Sitzung geöffnet.")
      try {
        const runs = await router.moaRuns(sessionID, 10)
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

    // /feedback [good|bad] [comment]: a mask like /export – rating, comment, masked or plain
    // text – then the whole chat goes to the router's feedback page.
    async function feedbackPanel(sessionID, input) {
      const say = (message, variant) => ctx.ui.toast.show({ variant: variant || "info", title: "Feedback", message })
      const failed = (error) => say(String((error && error.message) || error), "error")
      if (!feedbackRouter) return say("baseURL und apiKey des Routers fehlen in den Plugin-Optionen.", "error")
      if (!sessionID) return say("Keine Sitzung geöffnet.")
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
