// Desktop half. The window renders the review; HTTP to the router runs in the
// app's main process (the router answers without CORS headers).
// Many findings (like FM Showcase Web): groups per kind with counts, collapsed when
// there are many, at most 50 rows per group with "show more", search over value,
// context, variants, occurrences and reason, filters, bulk actions on the shown set
// (false positive asks first), details with variants, occurrences and rules,
// chat rules.
const { Plugin, Command, Ipc } = require("@opencode/plugin/gui")
const { Schema } = require("effect")

const RouterIpc = Ipc.define({
  id: "opencode4brain",
  methods: {
    // Router request; the API key stays in the main process.
    call: {
      input: Schema.Struct({ method: Schema.String, path: Schema.String, body: Schema.String }),
      output: Schema.String,
    },
    // Non-secret settings for the window, as JSON.
    settings: { output: Schema.String },
  },
})

const PAGE = 50
const DECISION = { confirmed: "Korrekt", false_positive: "Fehlalarm" }
const LINE = "1px solid color-mix(in srgb, currentColor 14%, transparent)"
const MUTED = "opacity:.72;font-size:12px"

function baseOf(url) {
  return String(url || "").replace(/\/+$/, "").replace(/\/v1$/, "")
}

function el(tag, style, text) {
  const node = document.createElement(tag)
  if (style) node.style.cssText = style
  if (text !== undefined && text !== null) node.textContent = text
  return node
}

Object.defineProperty(exports, "__esModule", { value: true })
exports.default = Plugin.define({
  main(ctx) {
    const fs = require("node:fs")
    const os = require("node:os")
    const options = piiResolveOptions(ctx.options, (file) => fs.readFileSync(file, "utf8"), process.env, os.homedir())
    ctx.provide(RouterIpc, {
      settings: () => JSON.stringify({
        configured: Boolean(options.baseURL && options.apiKey),
        user: typeof options.user === "string" ? options.user : "",
        autoReview: options.autoReview !== false,
        pollMs: Number(options.pollMs) || 0,
        modelNames: moaResolveNames((file) => fs.readFileSync(file, "utf8"), process.env, os.homedir()),
      }),
      call: async (input) => {
        if (!options.baseURL || !options.apiKey) throw new Error("baseURL und apiKey fehlen in den Plugin-Optionen.")
        const response = await fetch(baseOf(options.baseURL) + input.path, {
          method: input.method,
          headers: {
            Authorization: "Bearer " + options.apiKey,
            ...(input.body ? { "Content-Type": "application/json" } : {}),
          },
          body: input.body || undefined,
        })
        return JSON.stringify({ status: response.status, body: await response.text() })
      },
    })
  },

  setup(ctx) {
    const solid = require("solid-js")
    const web = require("solid-js/web")
    const ipc = ctx.main(RouterIpc)
    let options = { autoReview: false }
    let client = null
    const toast = (description, variant) => ctx.toast.show({ variant: variant || "default", title: "PII-Prüfung", description })
    const fail = (error) => toast(String((error && error.message) || error), "error")
    ipc.settings().then((text) => {
      options = JSON.parse(text)
      if (!options.configured) return toast("baseURL und apiKey fehlen in den Plugin-Optionen.", "error")
      client = createPiiClient(async (method, path, body) => {
        const result = await ipc.call({ method, path, body: body === undefined ? "" : JSON.stringify(body) })
        return JSON.parse(result)
      }, options)
      modelNames = options.modelNames || {}
      watchMoa = createMoaWatcher(client, (run) => ctx.toast.show({
        variant: run.status === "complete" ? "default" : "error", title: "MoA", description: moaSummary(run, modelNames),
      }))
    }).catch(fail)
    let dialog = null
    let notified = ""
    let watchMoa = null
    let modelNames = {}

    function openReview(sessionID, automatic) {
      if (dialog) return
      const state = {
        data: null, rules: [], filter: { ...PII_EMPTY_FILTER },
        flipped: new Set(), expandedFindings: new Set(), limits: new Map(),
        showRules: false, showRevoked: false, busy: false,
      }
      let owner = null
      let dispose = null
      const root = el("div", "display:flex;flex-direction:column;gap:10px;min-height:120px")
      const summary = el("div", MUTED)
      const filterBar = el("div", "display:flex;flex-wrap:wrap;gap:6px;align-items:center")
      const search = el("input", "flex:1 1 220px;min-width:0;padding:5px 8px;border-radius:6px;border:" + LINE + ";background:transparent;color:inherit;font:inherit")
      search.type = "search"
      search.placeholder = "Suchen in Wert, Kontext, Quelle oder Grund"
      search.setAttribute("aria-label", "Funde durchsuchen")
      let searchTimer = null
      search.addEventListener("input", () => {
        clearTimeout(searchTimer)
        searchTimer = setTimeout(() => { state.filter.search = search.value; render() }, 150)
      })
      const dynamicFilters = el("div", "display:contents")
      filterBar.append(search, dynamicFilters)
      const list = el("div", "display:flex;flex-direction:column")
      const rulesBox = el("div", "display:flex;flex-direction:column;gap:6px")
      const footer = el("div", "display:flex;flex-wrap:wrap;gap:6px;justify-content:flex-end")
      root.append(summary, filterBar, list, rulesBox)

      // Buttons are app components: create them inside the current render root.
      const button = (parent, label, variant, onClick, extra) =>
        web.insert(parent, solid.createComponent(ctx.ui.Button, { variant, size: "small", onClick, children: label, ...(extra || {}) }))

      async function run(work) {
        if (state.busy) return
        state.busy = true
        try {
          await work()
        } catch (error) {
          fail(error)
        } finally {
          state.busy = false
        }
        await load()
      }

      async function decide(decisions, confirmText) {
        if (!decisions.length) return toast("Keine offenen Funde in der Anzeige.")
        if (confirmText && !(await ctx.dialogs.confirm({ title: confirmText, confirm: "Markieren",
          description: client.user ? "Wird freigegeben und als deine Bewertung gespeichert." : "Wird in dieser Sitzung freigegeben." }))) return
        await run(() => client.decide(sessionID, decisions))
      }

      async function load() {
        try {
          const [data, ruleData] = await Promise.all([client.review(sessionID), client.rules(sessionID, state.showRevoked).catch(() => null)])
          state.data = data
          state.rules = (ruleData && ruleData.rules) || []
          if (automatic && !piiOpenFindings(data).length && dialog) {
            dialog.close()
            return toast("Alles entschieden, die Anfrage läuft weiter.", "success")
          }
        } catch (error) {
          fail(error)
        }
        render()
      }

      // ---- rendering ------------------------------------------------------------

      function chip(parent, label, pressed, onClick) {
        const node = el("button", "padding:3px 9px;border-radius:999px;border:" + LINE + ";font:inherit;font-size:12px;cursor:pointer;color:inherit;background:"
          + (pressed ? "color-mix(in srgb, currentColor 16%, transparent)" : "transparent"), label)
        node.type = "button"
        node.setAttribute("aria-pressed", String(pressed))
        node.addEventListener("click", onClick)
        parent.append(node)
      }

      function select(parent, title, field, items) {
        if (items.length < 2) return
        const node = el("select", "padding:4px 6px;border-radius:6px;border:" + LINE + ";background:transparent;color:inherit;font:inherit;font-size:12px")
        node.setAttribute("aria-label", title + " filtern")
        node.append(new Option(title + ": alle", ""))
        for (const item of items) node.append(new Option(`${title}: ${item.title}`, item.id))
        node.value = state.filter[field] || ""
        node.addEventListener("change", () => { state.filter[field] = node.value; render() })
        parent.append(node)
      }

      function renderFilters(findings) {
        dynamicFilters.replaceChildren()
        const values = piiFilterValues(findings)
        if (values.kinds.length > 1) {
          chip(dynamicFilters, `Alle ${findings.length}`, !state.filter.kind, () => { state.filter.kind = ""; render() })
          for (const kind of values.kinds) {
            chip(dynamicFilters, `${kind.title} ${kind.count}`, state.filter.kind === kind.id,
              () => { state.filter.kind = state.filter.kind === kind.id ? "" : kind.id; render() })
          }
        }
        select(dynamicFilters, "Status", "status", values.statuses)
        select(dynamicFilters, "Herkunft", "origin", values.origins)
        select(dynamicFilters, "Quelle", "source", values.sources)
        select(dynamicFilters, "Geltung", "validity", values.validities)
        if (piiFilterActive(state.filter)) {
          chip(dynamicFilters, "Filter aufheben", false, () => { state.filter = { ...PII_EMPTY_FILTER }; search.value = ""; render() })
        }
      }

      function details(finding, box) {
        const pending = finding.status === "pending"
        const variants = finding.variants || []
        if (finding.reason) box.append(el("div", MUTED, "Grund: " + piiReasonText(finding.reason, state.rules)))
        if (variants.length > 1) {
          box.append(el("div", "font-size:12px;font-weight:600;margin-top:4px", `Varianten (${variants.length})`))
          for (const variant of variants) {
            const row = el("div", "display:flex;gap:6px;align-items:center;flex-wrap:wrap;font-size:12px")
            row.append(el("span", "", variant.surface), el("span", MUTED, piiStatus(variant.status)))
            if (piiCanDecide(variant, "confirmed")) button(row, "Korrekt", "ghost", () => decide([{ id: variant.id, decision: "confirmed", scope: "variant" }]))
            if (piiCanDecide(variant, "false_positive")) button(row, "Fehlalarm", "ghost", () => decide([{ id: variant.id, decision: "false_positive", scope: "variant" }]))
            box.append(row)
          }
        }
        const occurrences = finding.occurrences || []
        if (occurrences.length) {
          const total = finding.occurrence_count || occurrences.length
          box.append(el("div", "font-size:12px;font-weight:600;margin-top:4px",
            `Vorkommen (${total}${total > occurrences.length ? `, neueste ${occurrences.length}` : ""})`))
          for (const occurrence of occurrences) {
            box.append(el("div", MUTED + ";word-break:break-word",
              `${piiOccurrenceText(occurrence)}: ${piiContext({ ...occurrence, surface: finding.surface }, 50)}`))
          }
        }
        box.append(el("div", "font-size:12px;font-weight:600;margin-top:4px", "Regel anlegen (gilt nur in diesem Chat)"))
        for (const target of piiRuleTargets(finding)) {
          const row = el("div", "display:flex;gap:6px;align-items:center;flex-wrap:wrap;font-size:12px")
          row.append(el("span", "flex:1 1 200px", target.title))
          button(row, "Fehlalarm", "ghost", () => run(async () => {
            await client.createRule(sessionID, "false_positive", target)
            toast("Regel angelegt: Fehlalarm · " + piiRuleScope(target), "success")
          }))
          button(row, "Korrekt", "ghost", () => run(async () => {
            await client.createRule(sessionID, "confirmed", target)
            toast("Regel angelegt: Korrekt · " + piiRuleScope(target), "success")
          }))
          box.append(row)
        }
        if (pending) {
          const partial = el("div", "display:flex;gap:6px;align-items:center;margin-top:4px")
          const input = el("input", "flex:1;min-width:0;padding:4px 6px;border-radius:6px;border:" + LINE + ";background:transparent;color:inherit;font:inherit;font-size:12px")
          input.placeholder = "Teilweise Fehlalarm: Wörter ohne PII, durch Kommas getrennt"
          partial.append(input)
          button(partial, "Freigeben", "neutral", () => {
            let parts
            try {
              parts = piiParts(input.value)
            } catch (error) {
              return fail(error)
            }
            if (parts) decide([{ id: finding.id, decision: "false_positive", parts }])
          })
          box.append(partial)
        }
      }

      function findingRow(finding) {
        const row = el("div", "display:flex;flex-direction:column;gap:4px;padding:8px 0;border-bottom:" + LINE)
        const head = el("div", "display:flex;align-items:baseline;gap:8px;flex-wrap:wrap")
        const variants = (finding.variants || []).length
        head.append(el("strong", "font-size:13px", finding.surface + (variants > 1 ? ` (+${variants - 1})` : "")))
        head.append(el("span", MUTED, piiKind(finding.kind)))
        head.append(el("span", "margin-left:auto;" + MUTED, finding.reason
          ? `${piiStatus(finding.status)} · ${piiReasonText(finding.reason, state.rules)}` : piiStatus(finding.status)))
        row.append(head)
        row.append(el("div", MUTED + ";word-break:break-word", piiContext(finding, 60)))
        const first = (finding.occurrences || [])[0]
        if (first) {
          const more = (finding.occurrence_count || 1) - 1
          row.append(el("div", MUTED, piiOccurrenceText(first) + (more > 0 ? ` · +${more} Vorkommen` : "")))
        }
        const actions = el("div", "display:flex;gap:6px;flex-wrap:wrap;align-items:center")
        // An open finding is decided; a rated one can be rated again where the service allows it.
        const variant = finding.status === "pending" ? "neutral" : "ghost"
        for (const decision of ["confirmed", "false_positive"]) {
          const decisions = piiRedecisions([finding], decision)
          if (decisions.length) button(actions, DECISION[decision], variant, () => decide(decisions))
        }
        const open = state.expandedFindings.has(finding.id)
        button(actions, open ? "Details ▴" : "Details ▾", "ghost", () => {
          open ? state.expandedFindings.delete(finding.id) : state.expandedFindings.add(finding.id)
          render()
        })
        row.append(actions)
        if (open) {
          const box = el("div", "display:flex;flex-direction:column;gap:3px;padding:6px 0 2px 12px;border-left:" + LINE)
          details(finding, box)
          row.append(box)
        }
        return row
      }

      function rows(parent, key, findings) {
        const limit = state.limits.get(key) || PAGE
        for (const finding of findings.slice(0, limit)) parent.append(findingRow(finding))
        if (findings.length > limit) {
          const more = el("div", "padding:6px 0")
          button(more, `Weitere anzeigen (${findings.length - limit})`, "ghost", () => { state.limits.set(key, limit + PAGE); render() })
          parent.append(more)
        }
      }

      // One block per person: the name, then "Neue Funde" (open) and "Bereits bewertet" (closed).
      // The person and each part can be rated as a whole; that rates everything listed under it.
      function bulk(parent, findings, what) {
        for (const decision of ["confirmed", "false_positive"]) {
          const decisions = piiRedecisions(findings, decision)
          if (!decisions.length) continue
          button(parent, "Alle " + DECISION[decision].toLowerCase(), "ghost", () => decide(decisions,
            decision === "false_positive" ? `${decisions.length} Werte (${what}) als Fehlalarm markieren?` : ""))
        }
      }

      function section(parent, key, title, findings, startsOpen) {
        if (!findings.length) return
        const flipped = state.flipped.has(key)
        const expanded = startsOpen ? !flipped : flipped
        const head = el("div", "display:flex;align-items:center;gap:8px;padding:6px 0;cursor:pointer")
        head.setAttribute("role", "button")
        head.setAttribute("aria-expanded", String(expanded))
        head.append(el("span", "font-size:12px;font-weight:600", `${expanded ? "▾" : "▸"} ${title} (${findings.length})`))
        head.addEventListener("click", (event) => {
          if (event.target.closest("button")) return
          flipped ? state.flipped.delete(key) : state.flipped.add(key)
          render()
        })
        const actions = el("div", "margin-left:auto;display:flex;gap:6px")
        bulk(actions, findings, title)
        head.append(actions)
        parent.append(head)
        if (expanded) {
          const body = el("div", "display:flex;flex-direction:column;padding-left:12px")
          rows(body, key, findings)
          parent.append(body)
        }
      }

      function renderList(filtered) {
        list.replaceChildren()
        if (!filtered.length) return list.append(el("div", "opacity:.7;padding:12px 0", state.data.findings.length ? "Keine Treffer." : "Keine PII-Funde in dieser Sitzung."))
        // A search shows its hits: rated findings open as well.
        const searching = Boolean(state.filter.search.trim())
        for (const person of piiIdentities(filtered)) {
          const box = el("div", "display:flex;flex-direction:column;padding:8px 0;border-bottom:" + LINE)
          const head = el("div", "display:flex;align-items:center;gap:8px;flex-wrap:wrap")
          head.append(el("strong", "font-size:14px", person.title))
          head.append(el("span", MUTED, [person.fresh.length && `${person.fresh.length} neu`,
            person.rated.length && `${person.rated.length} bewertet`].filter(Boolean).join(" · ")))
          const actions = el("div", "margin-left:auto;display:flex;gap:6px")
          bulk(actions, person.findings, person.title)
          head.append(actions)
          box.append(head)
          const inner = el("div", "display:flex;flex-direction:column;padding-left:10px")
          section(inner, person.id + ":neu", "Neue Funde", person.fresh, true)
          section(inner, person.id + (searching ? ":bewertet:suche" : ":bewertet"), "Bereits bewertet", person.rated, searching)
          box.append(inner)
          list.append(box)
        }
      }

      function renderRules() {
        rulesBox.replaceChildren()
        if (!state.showRules) return
        rulesBox.append(el("div", "font-weight:600;margin-top:6px", "Chat-Regeln"))
        const toggle = el("div", "")
        button(toggle, state.showRevoked ? "Widerrufene ausblenden" : "Widerrufene zeigen", "ghost",
          () => { state.showRevoked = !state.showRevoked; void load() })
        rulesBox.append(toggle)
        if (!state.rules.length) rulesBox.append(el("div", MUTED, "Keine Regeln."))
        for (const rule of state.rules) {
          const row = el("div", "display:flex;gap:8px;align-items:center;flex-wrap:wrap;padding:4px 0;border-bottom:" + LINE)
          row.append(el("span", "font-size:13px", `${DECISION[rule.decision] || rule.decision} · ${piiRuleScope(rule)}`))
          row.append(el("span", MUTED, [rule.matched_count !== undefined && `${rule.matched_count} Gruppen`,
            rule.created_by && "von " + rule.created_by, rule.revoked_at && "widerrufen"].filter(Boolean).join(" · ")))
          if (!rule.revoked_at) {
            const box = el("span", "margin-left:auto")
            button(box, "Widerrufen", "danger", async () => {
              if (await ctx.dialogs.confirm({ title: "Regel widerrufen?", description: piiRuleScope(rule), confirm: "Widerrufen", danger: true })) {
                await run(() => client.revokeRule(sessionID, rule.id))
              }
            })
            row.append(box)
          }
          rulesBox.append(row)
        }
      }

      function renderFooter(shown) {
        footer.replaceChildren()
        const open = piiDecisionsFor(shown, "confirmed").length
        if (open) {
          button(footer, `Angezeigte korrekt (${open})`, "neutral", () => decide(piiDecisionsFor(shown, "confirmed")))
          button(footer, `Angezeigte Fehlalarm (${open})`, "neutral", () =>
            decide(piiDecisionsFor(shown, "false_positive"), `${open} Werte als Fehlalarm markieren?`))
        }
        button(footer, state.showRules ? "Regeln ausblenden" : "Chat-Regeln", "ghost",
          () => { state.showRules = !state.showRules; void load() })
        button(footer, "Schließen", "contrast", () => dialog && dialog.close())
      }

      function render() {
        if (!owner) return
        if (dispose) dispose()
        solid.createRoot((disposeRoot) => {
          dispose = disposeRoot
          if (!state.data) {
            summary.textContent = "Lädt …"
            return
          }
          const findings = state.data.findings || []
          const filtered = piiFilter(findings, state.filter, state.rules)
          const openCount = piiOpenFindings(state.data).length
          summary.textContent = `${openCount} offen · ${filtered.length === findings.length ? findings.length : `${filtered.length} / ${findings.length}`} Funde · `
            + (client.user ? "Fehlalarme gelten als deine Bewertung." : "Entscheidungen gelten für diese Sitzung.")
          filterBar.style.display = findings.length > 1 ? "flex" : "none"
          renderFilters(findings)
          renderList(filtered)
          renderRules()
          renderFooter(filtered)
        }, owner)
      }

      dialog = ctx.dialogs.open((handle) => {
        owner = solid.getOwner()
        solid.onCleanup(() => {
          if (dispose) dispose()
          clearTimeout(searchTimer)
          dialog = null
          owner = null
        })
        queueMicrotask(render)
        return solid.createComponent(ctx.ui.Dialog, { title: "PII-Prüfung", size: "x-large", children: root, footer })
      })
      void load()
    }

    const currentSession = () => {
      const session = ctx.sessions.current()
      return session ? session.id : ""
    }

    let moaDialog = null
    async function openMoa(sessionID) {
      if (moaDialog) return
      let runs
      try {
        runs = await client.moaRuns(sessionID, 10)
      } catch (error) {
        return fail(error)
      }
      const root = el("div", "display:flex;flex-direction:column;gap:12px;max-height:60vh;overflow:auto")
      if (!runs.length) root.append(el("div", MUTED, "Keine MoA-Läufe in dieser Sitzung (der Router behält sie eine Stunde)."))
      for (const run of runs) {
        const box = el("section", "border:" + LINE + ";border-radius:8px;padding:10px 12px")
        const started = moaStarted(run)
        box.append(el("strong", "", (started ? started.toLocaleTimeString("de-AT") + " · " : "") + moaSummary(run, modelNames).replace(/^MoA /, "MoA ")))
        box.append(el("pre", "margin:8px 0 0;white-space:pre-wrap;font:12px/1.5 ui-monospace,monospace", moaDetails(run, modelNames)))
        root.append(box)
      }
      const footer = el("div", "display:flex;justify-content:flex-end;gap:8px")
      moaDialog = ctx.dialogs.open((handle) => {
        solid.onCleanup(() => { moaDialog = null })
        web.insert(footer, solid.createComponent(ctx.ui.Button, { variant: "contrast", size: "small", onClick: () => handle.close(), children: "Schließen" }))
        return solid.createComponent(ctx.ui.Dialog, { title: "MoA-Läufe dieser Sitzung", size: "large", children: root, footer })
      })
    }

    const stats = createPollStats(1000)
    let pending = 0
    let pendingSession = ""
    let statusDialog = null
    const running = (sessionID) => {
      const session = ctx.sessions.current()
      return session && session.id === sessionID && session.server ? piiSessionRunning(session.server.data, sessionID) : undefined
    }
    function openStatus() {
      if (statusDialog) return
      const sessionID = currentSession()
      const text = piiStatusReport(Date.now(), sessionID, sessionID ? running(sessionID) : false, stats.snapshot(Date.now()),
        { pending, dialog: !!dialog, autoReview: options.autoReview })
      const root = el("pre", "margin:0;white-space:pre-wrap;font:12px/1.6 ui-monospace,monospace", text)
      const footer = el("div", "display:flex;justify-content:flex-end;gap:8px")
      statusDialog = ctx.dialogs.open((handle) => {
        solid.onCleanup(() => { statusDialog = null })
        web.insert(footer, solid.createComponent(ctx.ui.Button, { variant: "contrast", size: "small", onClick: () => handle.close(), children: "Schließen" }))
        return solid.createComponent(ctx.ui.Dialog, { title: "PII-Status", size: "large", children: root, footer })
      })
    }

    ctx.add(Command, () => ({
      id: "status",
      title: "PII-Status",
      description: "Ob opencode einen laufenden Zug meldet und wie oft das Plugin den Router fragt",
      keywords: "pii status abfrage polling llm-router",
      group: "llm-router",
      section: "session",
      slash: { name: "pii-status" },
      run: () => openStatus(),
    }))

    ctx.add(Command, () => ({
      id: "review",
      title: "PII-Prüfung",
      description: "PII-Funde dieser Sitzung als korrekt oder Fehlalarm einstufen",
      keywords: "pii datenschutz fehlalarm regeln llm-router",
      group: "llm-router",
      section: "session",
      slash: { name: "pii" },
      run: () => {
        if (!client) return toast("Plugin ist nicht konfiguriert.", "error")
        const sessionID = currentSession()
        if (!sessionID) return toast("Keine Sitzung geöffnet.")
        openReview(sessionID, false)
      },
    }))

    ctx.add(Command, () => ({
      id: "moa",
      title: "MoA-Details",
      description: "Welche Modelle beim Expertengremium (MoA) mitgewirkt haben",
      keywords: "moa expertengremium modelle entwürfe llm-router",
      group: "llm-router",
      section: "session",
      slash: { name: "moa" },
      run: () => {
        if (!client) return toast("Plugin ist nicht konfiguriert.", "error")
        const sessionID = currentSession()
        if (!sessionID) return toast("Keine Sitzung geöffnet.")
        void openMoa(sessionID)
      },
    }))

    // The router holds a request until its findings are decided. Asked only while a
    // turn of the open session runs (see createPollPacer): the router waits at the
    // start of a turn for this client, so idle sessions stay silent.
    const due = createPollPacer()
    const timer = setInterval(async () => {
      const sessionID = currentSession()
      if (sessionID !== pendingSession) {
        pendingSession = sessionID
        pending = 0
      }
      const active = sessionID ? running(sessionID) : false
      stats.tick(active)
      if (!client || !due(Date.now(), sessionID, { running: active, dialog: !!dialog, pending })) return
      if (watchMoa) watchMoa(sessionID).catch(() => {})
      if (options.autoReview === false) return
      try {
        stats.asked(Date.now())
        // Also while the dialog is open: each poll tells the router that somebody
        // reviews, which keeps an "attended" request held until the decisions are made.
        const count = await client.pending(sessionID)
        pending = count
        if (dialog) return
        if (!count) {
          notified = ""
          return
        }
        if (notified !== sessionID) {
          notified = sessionID
          void ctx.attention.notify({ title: "PII-Prüfung", message: count + " Fund(e) warten auf deine Entscheidung." })
        }
        openReview(sessionID, true)
      } catch {
        // Next tick retries.
      }
    }, 1000)
    return () => clearInterval(timer)
  },
})
