// Desktop half. The window renders the review; HTTP to the PII vault and the router runs
// in the app's main process (they answer without CORS headers, and the keys stay there).
//
// Review of new findings: one table for the whole batch. Chips filter by type, every row
// has the three choices, bulk buttons act on what is shown, one button applies everything.
// /pii lists what the chat holds with its ratings, and the decisions remembered for all chats.
const { Plugin, Command, Ipc } = require("@opencode/plugin/gui")
const { Schema } = require("effect")

const ServiceIpc = Ipc.define({
  id: "opencode4brain",
  methods: {
    // Request to the vault or the router; the keys stay in the main process.
    call: {
      input: Schema.Struct({ target: Schema.String, method: Schema.String, path: Schema.String, body: Schema.String }),
      output: Schema.String,
    },
    // Non-secret settings for the window, as JSON.
    settings: { output: Schema.String },
    // /v1/feedback… of the router, with the user's key as x-user-token.
    feedback: { input: Schema.Struct({ method: Schema.String, path: Schema.String, body: Schema.String }), output: Schema.String },
  },
})

const PAGE = 100
const LINE = "1px solid color-mix(in srgb, currentColor 14%, transparent)"
const MUTED = "opacity:.72;font-size:12px"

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
    const targets = {
      vault: { base: String(options.vaultURL || "").replace(/\/+$/, ""), key: options.vaultKey },
      router: { base: String(options.baseURL || "").replace(/\/+$/, "").replace(/\/v1$/, ""), key: options.apiKey },
    }
    ctx.provide(ServiceIpc, {
      settings: () => JSON.stringify({
        vault: Boolean(targets.vault.base && targets.vault.key),
        router: Boolean(targets.router.base && targets.router.key),
        vaultURL: targets.vault.base,
        autoReview: options.autoReview !== false,
        localModels: piiLocalModels(options),
        confidential: options.confidential !== false,
        modelNames: moaResolveNames((file) => fs.readFileSync(file, "utf8"), process.env, os.homedir()),
        host: { hostname: os.hostname(), os: os.platform() + " " + os.release() },
      }),
      feedback: async (input) => {
        const target = targets.router
        if (!target.base || !target.key) throw new Error("baseURL und apiKey des Routers fehlen in den Plugin-Optionen.")
        if (!/^\/v1\/feedback(\/mine)?(\?[\w=&]*)?$/.test(input.path)) throw new Error("Nicht erlaubt: " + input.path)
        const response = await fetch(target.base + input.path, {
          method: input.method,
          headers: {
            Authorization: "Bearer " + target.key,
            ...(input.body ? { "Content-Type": "application/json" } : {}),
            ...(options.userKey ? { "x-user-token": options.userKey } : {}),
          },
          body: input.body || undefined,
        })
        return JSON.stringify({ status: response.status, body: await response.text() })
      },
      call: async (input) => {
        const target = targets[input.target]
        if (!target || !target.base || !target.key) throw new Error("Nicht eingerichtet: " + input.target)
        const response = await fetch(target.base + input.path, {
          method: input.method,
          headers: {
            Authorization: "Bearer " + target.key,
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
    const ipc = ctx.main(ServiceIpc)
    const transport = (target) => async (method, path, body) =>
      JSON.parse(await ipc.call({ target, method, path, body: body === undefined ? "" : JSON.stringify(body) }))
    let options = { autoReview: false }
    let vault = null
    let router = null
    let watchMoa = null
    let modelNames = {}
    const toast = (description, variant) => ctx.toast.show({ variant: variant || "default", title: "PII-Schutz", description })
    const fail = (error) => toast(String((error && error.message) || error), "error")
    ipc.settings().then((text) => {
      options = JSON.parse(text)
      modelNames = options.modelNames || {}
      if (options.vault) vault = createVaultClient(transport("vault"))
      else toast("vaultURL und userKey fehlen in den Plugin-Optionen: Anfragen werden nicht gesendet.", "error")
      if (options.router) {
        router = createRouterClient(transport("router"))
        watchMoa = createMoaWatcher(router, (run) => ctx.toast.show({
          variant: run.status === "complete" ? "default" : "error", title: "MoA", description: moaSummary(run, modelNames),
        }))
      }
    }).catch(fail)
    let dialog = null
    let notified = ""

    // A dialog whose content is plain DOM, rebuilt by `render` inside the dialog's owner
    // (buttons are app components and must be created under it).
    function openDialog(title, size, build) {
      if (dialog) return null
      let owner = null
      let dispose = null
      const root = el("div", "display:flex;flex-direction:column;gap:10px;min-height:120px")
      const footer = el("div", "display:flex;flex-wrap:wrap;gap:6px;justify-content:flex-end")
      const api = {
        root, footer,
        button: (parent, label, variant, onClick, extra) =>
          web.insert(parent, solid.createComponent(ctx.ui.Button, { variant, size: "small", onClick, children: label, ...(extra || {}) })),
        close: () => dialog && dialog.close(),
        render() {
          if (!owner) return
          if (dispose) dispose()
          solid.createRoot((disposeRoot) => {
            dispose = disposeRoot
            root.replaceChildren()
            footer.replaceChildren()
            build(api)
          }, owner)
        },
      }
      dialog = ctx.dialogs.open(() => {
        owner = solid.getOwner()
        solid.onCleanup(() => {
          if (dispose) dispose()
          dialog = null
          owner = null
          if (api.onClose) api.onClose()
        })
        queueMicrotask(api.render)
        return solid.createComponent(ctx.ui.Dialog, { title, size, children: root, footer })
      })
      return api
    }

    function chip(parent, label, pressed, onClick) {
      const node = el("button", "padding:3px 9px;border-radius:999px;border:" + LINE + ";font:inherit;font-size:12px;cursor:pointer;color:inherit;background:"
        + (pressed ? "color-mix(in srgb, currentColor 16%, transparent)" : "transparent"), label)
      node.type = "button"
      node.setAttribute("aria-pressed", String(pressed))
      node.addEventListener("click", onClick)
      parent.append(node)
      return node
    }

    // Three choices as one control; the chosen one is pressed. `item`: a review item, whose
    // choices are worded for a whole column when it stands for one.
    function choice(parent, current, onChoose, item) {
      const box = el("div", "display:flex;gap:4px;flex-wrap:wrap")
      box.setAttribute("role", "group")
      for (const decision of PII_DECISION_ORDER) {
        chip(box, piiDecisionLabel(item, decision, true), current === decision, () => onChoose(decision)).title = piiDecisionLabel(item, decision)
      }
      parent.append(box)
    }

    // ---- review of new findings: the request waits for this -----------------------

    function openReview(review) {
      // Whole columns first: one of them stands for hundreds of values.
      const items = [...(review.items || []).filter(piiIsColumn), ...(review.items || []).filter((item) => !piiIsColumn(item))]
      const state = { choices: {}, type: "", search: "", limit: PAGE, busy: false, done: false }
      const shown = () => items.filter((item) => (!state.type || piiItemGroup(item) === state.type)
        && (!state.search || (piiItemTitle(item) + " " + (item.context || "")).toLocaleLowerCase("de").includes(state.search)))
      const finish = async (decisions, rest, message) => {
        if (state.busy) return
        state.busy = true
        try {
          const result = await vault.resolve(review.id, decisions, rest)
          state.done = true
          toast(result && result.status === "resolved" ? message : "Diese Prüfung ist nicht mehr offen; die Werte wurden für diesen Chat maskiert.",
            result && result.status === "resolved" ? "success" : "default")
          api.close()
        } catch (error) {
          fail(error)
        } finally {
          state.busy = false
        }
      }
      const api = openDialog(`PII-Prüfung · ${items.length} ${items.length === 1 ? "neuer Fund" : "neue Funde"}`, "x-large", (view) => {
        const visible = shown()
        view.root.append(el("div", MUTED, "Die Anfrage wartet. Lege fest, was maskiert wird: „maskieren“ gilt ab jetzt in allen Chats, "
          + "„Fehlalarm“ wird nie mehr maskiert, „nur dieser Chat“ fragt beim nächsten Mal wieder."))
        if (items.some(piiIsColumn)) view.root.append(el("div", MUTED, PII_COLUMN_NOTE))
        const bar = el("div", "display:flex;flex-wrap:wrap;gap:6px;align-items:center")
        if (items.length > 8) {
          const search = el("input", "flex:1 1 200px;min-width:0;padding:5px 8px;border-radius:6px;border:" + LINE + ";background:transparent;color:inherit;font:inherit")
          search.type = "search"
          search.placeholder = "Suchen in Wert und Kontext"
          search.setAttribute("aria-label", "Funde durchsuchen")
          search.value = state.search
          search.addEventListener("change", () => { state.search = search.value.trim().toLocaleLowerCase("de"); view.render() })
          bar.append(search)
        }
        const groups = piiReviewGroups(items)
        if (groups.length > 1) {
          chip(bar, `Alle ${items.length}`, !state.type, () => { state.type = ""; view.render() })
          for (const group of groups) {
            chip(bar, `${group.title} ${group.items.length}`, state.type === group.type,
              () => { state.type = state.type === group.type ? "" : group.type; view.render() })
          }
        }
        view.root.append(bar)
        if (visible.length > 1) {
          const bulk = el("div", "display:flex;flex-wrap:wrap;gap:6px;align-items:center")
          bulk.append(el("span", MUTED, `Angezeigte (${visible.length}) setzen auf:`))
          for (const decision of PII_DECISION_ORDER) {
            chip(bulk, PII_DECISION_SHORT[decision], false, () => {
              for (const item of visible) state.choices[item.index] = decision
              view.render()
            })
          }
          view.root.append(bulk)
        }
        const list = el("div", "display:flex;flex-direction:column;max-height:52vh;overflow:auto")
        for (const item of visible.slice(0, state.limit)) {
          const row = el("div", "display:flex;gap:10px;align-items:flex-start;justify-content:space-between;padding:8px 0;border-bottom:" + LINE)
          const text = el("div", "min-width:0;flex:1")
          const head = el("div", "display:flex;gap:8px;align-items:baseline;flex-wrap:wrap")
          head.append(el("strong", "font-size:13px;word-break:break-word", piiIsColumn(item) ? piiColumnName(item) : item.text),
            el("span", MUTED, piiType(item.entity_type)))
          if (piiIsColumn(item)) head.append(el("span", MUTED, piiColumnCount(item)))
          if (item.source) head.append(el("span", MUTED, item.source))
          if (item.masked) head.append(el("span", MUTED, "bisher ohne Entscheidung maskiert"))
          text.append(head)
          const context = piiIsColumn(item) ? piiColumnSamples(item) : piiContextLine(item, 70)
          if (context) text.append(el("div", MUTED + ";word-break:break-word", context))
          row.append(text)
          choice(row, state.choices[item.index] || "confirmed", (decision) => { state.choices[item.index] = decision; view.render() }, item)
          list.append(row)
        }
        if (visible.length > state.limit) {
          const more = el("div", "padding:6px 0")
          view.button(more, `Weitere anzeigen (${visible.length - state.limit})`, "ghost", () => { state.limit += PAGE; view.render() })
          list.append(more)
        }
        if (!visible.length) list.append(el("div", "opacity:.7;padding:12px 0", "Keine Treffer."))
        view.root.append(list)
        view.footer.append(el("span", MUTED + ";margin-right:auto;align-self:center", piiChoiceSummary(items, state.choices)))
        view.button(view.footer, "Alle Fehlalarm", "ghost", async () => {
          if (await ctx.dialogs.confirm({ title: `Alle ${items.length} Einträge als Fehlalarm merken?`, confirm: "Merken",
            description: piiFalsePositiveQuestion(items) })) {
            await finish({}, "false_positive", `${items.length} Funde: Fehlalarm. Die Anfrage läuft weiter.`)
          }
        })
        view.button(view.footer, "Alle maskieren und merken", "neutral", () =>
          finish({}, "confirmed", `${items.length} Funde: maskieren und merken. Die Anfrage läuft weiter.`))
        view.button(view.footer, "Übernehmen und fortfahren", "contrast", () =>
          finish(state.choices, "confirmed", piiChoiceSummary(items, state.choices) + ". Die Anfrage läuft weiter."))
      })
      if (!api) return
      // Closed without deciding: safe side, and asked again in the next chat.
      api.onClose = () => {
        if (state.done) return
        vault.resolve(review.id, {}, "once").then(() => toast("Nicht entschieden: für diesen Chat maskiert. /pii zeigt die Funde."), () => {})
      }
    }

    // ---- /pii: what this chat holds and how it is rated --------------------------------

    function openFindings(sessionID) {
      // The list is loaded a page at a time; values a column rule decided are one line per type,
      // and `state.group` is the type whose values are being looked at.
      const state = { data: null, decisions: null, rules: null, showDecisions: false, limit: PAGE, busy: false, group: null }
      let api = null
      async function load() {
        try {
          state.data = await vault.findings(sessionID, state.group
            ? { limit: state.limit, columns: "only", type: state.group.entity_type } : { limit: state.limit, columns: "group" })
          state.decisions = state.showDecisions ? await vault.decisions() : null
          state.rules = state.showDecisions ? await vault.columnRules().catch(() => []) : null
        } catch (error) {
          fail(error)
        }
        if (api) api.render()
      }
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
      const rate = (findings, decision) => run(() =>
        vault.decide(sessionID, findings.map((finding) => ({ entity_type: finding.entity_type, text: finding.text, decision }))))
      api = openDialog("PII in diesem Chat", "x-large", (view) => {
        if (!state.data) return view.root.append(el("div", MUTED, "Lädt …"))
        const findings = piiSortedFindings(state.data.findings)
        const openOnes = findings.filter((finding) => finding.rating === "open")
        const groups = state.group ? [] : state.data.groups || []
        const total = typeof state.data.total === "number" ? state.data.total : findings.length
        const values = typeof state.data.values === "number" ? state.data.values : findings.length
        const undecided = typeof state.data.open === "number" ? state.data.open : openOnes.length
        const show = (group) => { state.group = group; state.limit = PAGE; state.data = null; view.render(); void load() }
        if (state.group) {
          const back = el("div", "display:flex;gap:8px;align-items:center")
          view.button(back, "← Übersicht", "ghost", () => show(null))
          back.append(el("span", MUTED, `${piiType(state.group.entity_type)} aus Tabellenspalten · ${total} Werte, von einer Spaltenregel entschieden.`))
          view.root.append(back)
        } else {
          view.root.append(el("div", MUTED, `${values} Werte · ${undecided} ohne Entscheidung. `
            + "Maskierte Werte sieht das Modell nur als Platzhalter; du siehst immer den echten Wert."))
        }
        const list = el("div", "display:flex;flex-direction:column;max-height:48vh;overflow:auto")
        if (!findings.length && !groups.length) list.append(el("div", "opacity:.7;padding:12px 0", "Keine PII-Funde in diesem Chat."))
        for (const group of groups) {
          const row = el("div", "display:flex;gap:10px;align-items:center;justify-content:space-between;padding:8px 0;border-bottom:" + LINE)
          const text = el("div", "min-width:0;flex:1")
          text.append(el("strong", "font-size:13px", piiGroupTitle(group)))
          text.append(el("div", MUTED + ";word-break:break-word", [piiGroupExamples(group), "Spaltenregel",
            group.masked ? "maskiert" : "nicht maskiert"].filter(Boolean).join(" · ")))
          row.append(text)
          view.button(row, "Werte anzeigen", "ghost", () => show(group))
          list.append(row)
        }
        for (const finding of findings) {
          const row = el("div", "display:flex;gap:10px;align-items:flex-start;justify-content:space-between;padding:8px 0;border-bottom:" + LINE)
          const text = el("div", "min-width:0;flex:1")
          const head = el("div", "display:flex;gap:8px;align-items:baseline;flex-wrap:wrap")
          head.append(el("strong", "font-size:13px;word-break:break-word", finding.text), el("span", MUTED, piiType(finding.entity_type)),
            el("span", MUTED, piiFindingFooter(finding)))
          text.append(head)
          text.append(el("div", MUTED + ";word-break:break-word", finding.surfaces.length > 1
            ? `${finding.token} · Schreibweisen: ${finding.surfaces.join(" · ")}` : finding.token))
          row.append(text)
          const actions = el("div", "display:flex;gap:4px;flex-wrap:wrap;justify-content:flex-end")
          choice(actions, finding.rating, (decision) => rate([finding], decision))
          if (finding.rating !== "open") chip(actions, "zurücksetzen", false, () => rate([finding], "reset")).title = "Entscheidung löschen"
          row.append(actions)
          list.append(row)
        }
        if (total > findings.length) {
          const more = el("div", "padding:6px 0")
          view.button(more, `Weitere anzeigen (${total - findings.length})`, "ghost", () => { state.limit += PAGE; void load() })
          list.append(more)
        }
        view.root.append(list)
        if (state.showDecisions) {
          const box = el("div", "display:flex;flex-direction:column;gap:4px;max-height:28vh;overflow:auto")
          box.append(el("div", "font-weight:600;margin-top:6px", "Meine gemerkten Entscheidungen"))
          const decisions = state.decisions || []
          const rules = state.rules || []
          if (!decisions.length && !rules.length) box.append(el("div", MUTED, "Keine Entscheidungen gespeichert."))
          for (const rule of rules) {
            const row = el("div", "display:flex;gap:8px;align-items:center;flex-wrap:wrap;padding:4px 0;border-bottom:" + LINE)
            row.append(el("span", "font-size:13px;word-break:break-word", piiColumnRuleLine(rule)))
            const side = el("span", "margin-left:auto")
            view.button(side, "Löschen", "ghost", () => run(() => vault.deleteColumnRule(rule.id)))
            row.append(side)
            box.append(row)
          }
          for (const item of decisions) {
            const row = el("div", "display:flex;gap:8px;align-items:center;flex-wrap:wrap;padding:4px 0;border-bottom:" + LINE)
            row.append(el("span", "font-size:13px;word-break:break-word", item.text), el("span", MUTED,
              `${piiType(item.entity_type)} · ${item.decision === "false_positive" ? "Fehlalarm" : "maskieren"} · ${piiDecisionReach(item)}`))
            const side = el("span", "margin-left:auto")
            view.button(side, "Löschen", "ghost", () => run(() =>
              vault.decide(item.scope_id, [{ entity_type: item.entity_type, text: item.text, decision: "reset" }])))
            row.append(side)
            box.append(row)
          }
          view.root.append(box)
        }
        if (openOnes.length) {
          view.button(view.footer, `Offene maskieren und für mich merken (${openOnes.length})`, "neutral", () => rate(openOnes, "confirmed"))
          view.button(view.footer, `Offene Fehlalarm (${openOnes.length})`, "neutral", async () => {
            if (await ctx.dialogs.confirm({ title: `${openOnes.length} Werte als Fehlalarm merken?`, confirm: "Merken",
              description: "Sie werden für dich nie mehr maskiert, auch nicht in deinen anderen Chats." })) await rate(openOnes, "false_positive")
          })
        }
        view.button(view.footer, state.showDecisions ? "Entscheidungen ausblenden" : "Gemerkte Entscheidungen", "ghost",
          () => { state.showDecisions = !state.showDecisions; void load() })
        view.button(view.footer, "Schließen", "contrast", () => view.close())
      })
      if (api) void load()
    }

    const currentSession = () => {
      const session = ctx.sessions.current()
      return session ? session.id : ""
    }

    function openText(title, text) {
      openDialog(title, "large", (view) => {
        view.root.append(el("pre", "margin:0;white-space:pre-wrap;font:12px/1.6 ui-monospace,monospace", text))
        view.button(view.footer, "Schließen", "contrast", () => view.close())
      })
    }

    async function openMoa(sessionID) {
      let runs
      try {
        runs = await router.moaRuns(sessionID, 10)
      } catch (error) {
        return fail(error)
      }
      openDialog("MoA-Läufe dieser Sitzung", "large", (view) => {
        view.root.style.cssText += ";max-height:60vh;overflow:auto"
        if (!runs.length) view.root.append(el("div", MUTED, "Keine MoA-Läufe in dieser Sitzung (der Router behält sie eine Stunde)."))
        for (const run of runs) {
          const box = el("section", "border:" + LINE + ";border-radius:8px;padding:10px 12px")
          const started = moaStarted(run)
          box.append(el("strong", "", (started ? started.toLocaleTimeString("de-AT") + " · " : "") + moaSummary(run, modelNames)))
          box.append(el("pre", "margin:8px 0 0;white-space:pre-wrap;font:12px/1.5 ui-monospace,monospace", moaDetails(run, modelNames)))
          view.root.append(box)
        }
        view.button(view.footer, "Schließen", "contrast", () => view.close())
      })
    }

    // /feedback [good|bad] [comment]: a mask like /export – rating, comment, masked or plain
    // text – then the whole chat goes to the router's feedback page.
    async function openFeedback(session, input) {
      const say = (description, variant) => ctx.toast.show({ variant: variant || "default", title: "Feedback", description })
      const failed = (error) => say(String((error && error.message) || error), "error")
      if (!options.router) return say("baseURL und apiKey des Routers fehlen in den Plugin-Optionen.", "error")
      let exported
      try {
        exported = await session.server.client.experimental.session.export({ sessionID: session.id })
      } catch (error) {
        return failed(error)
      }
      // The router client for /v1/feedback goes through the main process (keys stay there).
      const feedbackRouter = createRouterClient(async (method, path, body) =>
        JSON.parse(await ipc.feedback({ method, path, body: body === undefined ? "" : JSON.stringify(body) })))
      const state = { ...feedbackParse(input), masked: Boolean(vault), sending: false, view: "form", mine: null, open: null }
      openDialog("Feedback an den LLM-Router", "normal", (view) => {
        if (state.view === "mine") {
          view.root.style.cssText += ";max-height:65vh;overflow:auto"
          if (!state.mine) view.root.append(el("div", MUTED, "Lade …"))
          else if (!state.mine.length) view.root.append(el("div", MUTED, "Du hast noch kein Feedback gesendet."))
          let group = ""
          for (const item of state.mine || []) {
            const label = FEEDBACK_STATUS_LABEL[item.status] || "Offen"
            if (label !== group) {
              group = label
              view.root.append(el("div", "font-weight:600;font-size:13px;margin-top:6px", label))
            }
            const row = el("button", "text-align:left;padding:8px 10px;border-radius:8px;border:" + LINE + ";font:inherit;color:inherit;background:transparent;cursor:pointer", feedbackMineLine(item))
            row.type = "button"
            row.addEventListener("click", () => { state.open = state.open === item ? null : item; view.render() })
            view.root.append(row)
            if (state.open === item) view.root.append(el("pre", "margin:0 0 6px;padding:8px 10px;white-space:pre-wrap;font:12px/1.55 ui-monospace,monospace;border-left:2px solid currentColor;opacity:.85", feedbackMineDetails(item)))
          }
          view.button(view.footer, "← Zurück", "ghost", () => { state.view = "form"; view.render() })
          view.button(view.footer, "Schließen", "contrast", () => view.close())
          return
        }
        const section = (label) => {
          const box = el("div", "display:flex;flex-direction:column;gap:6px")
          box.append(el("div", "font-weight:600;font-size:13px", label))
          view.root.append(box)
          return box
        }
        const rating = el("div", "display:flex;gap:6px;flex-wrap:wrap")
        for (const value of ["good", "bad", ""]) chip(rating, FEEDBACK_RATING_LABEL[value], state.rating === value, () => { state.rating = value; view.render() })
        section("Bewertung").append(rating)

        const comment = el("textarea", "min-height:90px;resize:vertical;padding:8px;border-radius:6px;border:" + LINE + ";font:inherit;color:inherit;background:transparent")
        comment.placeholder = "Optional: was war gut oder schlecht?"
        comment.maxLength = FEEDBACK_MAX_COMMENT
        comment.value = state.comment
        comment.addEventListener("input", () => { state.comment = comment.value })
        section("Kommentar").append(comment)

        const data = el("div", "display:flex;gap:6px;flex-wrap:wrap")
        if (vault) chip(data, "Maskiert (Platzhalter)", state.masked, () => { state.masked = true; view.render() })
        chip(data, "Klartext", !state.masked, () => { state.masked = false; view.render() })
        const box = section("Daten")
        box.append(data)
        box.append(el("div", MUTED, state.masked
          ? "Bekannte Personendaten gehen als Platzhalter wie [[PERSON_1]] hinaus – so, wie das Modell sie gesehen hat."
          : "Achtung: Der Chat geht mit allen Namen, Adressen und Werten an den Router und ist dort auf der Seite „Feedback“ lesbar."))

        const lines = feedbackSummary(state, exported).split("\n")
        view.root.append(el("div", MUTED, lines[0] + " · " + lines[1]))

        view.button(view.footer, "Meine Feedbacks", "ghost", () => {
          state.comment = comment.value
          state.view = "mine"
          state.mine = null
          view.render()
          feedbackRouter.myFeedback(50).then((items) => { state.mine = feedbackMineSorted(items); view.render() })
            .catch((error) => { state.view = "form"; view.render(); failed(error) })
        })
        view.button(view.footer, "Abbrechen", "ghost", () => view.close())
        view.button(view.footer, state.sending ? "Sende …" : state.masked ? "Senden" : "Klartext senden", "contrast", async () => {
          if (state.sending) return
          state.comment = comment.value.trim()
          state.sending = true
          view.render()
          try {
            let transcript = exported
            let replaced = 0
            if (state.masked) {
              const masked = feedbackMask(exported, await vault.tokens(session.id))
              transcript = masked.value
              replaced = masked.replaced
            }
            const payload = feedbackPayload({
              exported: transcript, sessionID: session.id, rating: state.rating, comment: state.comment, masked: state.masked,
              client: { app: "desktop", plugin: feedbackPluginVersion(), ...(options.host || {}) },
            })
            const result = await feedbackRouter.feedback(payload)
            view.close()
            say(`Feedback gesendet (Nr. ${result && result.id}${state.masked ? `, ${replaced} Wert(e) maskiert` : ", Klartext"}).`)
          } catch (error) {
            state.sending = false
            view.render()
            failed(error)
          }
        })
      })
    }

    async function openStatus() {
      const info = { dialog: !!dialog, autoReview: options.autoReview, url: options.vaultURL, options }
      if (vault) {
        try {
          info.health = await vault.health()
          info.stats = await vault.stats()
          info.me = await vault.me().catch(() => null)   // a service before 1.2.0 does not know the route
        } catch (error) {
          info.error = String((error && error.message) || error)
        }
      }
      openText("PII-Status", piiStatusReport(currentSession(), info))
    }

    ctx.add(Command, () => ({
      id: "status",
      title: "PII-Status",
      description: "Ob der PII-Dienst erreichbar ist, was er gespeichert hat und welche Modelle als lokal gelten",
      keywords: "pii status dienst presidio",
      group: "PII-Schutz",
      section: "session",
      slash: { name: "pii-status" },
      run: () => void openStatus(),
    }))

    ctx.add(Command, () => ({
      id: "review",
      title: "PII in diesem Chat",
      description: "Maskierte Werte dieses Chats ansehen und als korrekt oder Fehlalarm einstufen",
      keywords: "pii datenschutz fehlalarm maskieren presidio",
      group: "PII-Schutz",
      section: "session",
      slash: { name: "pii" },
      run: () => {
        if (!vault) return toast("Der PII-Dienst ist nicht eingerichtet.", "error")
        const sessionID = currentSession()
        if (!sessionID) return toast("Keine Sitzung geöffnet.")
        openFindings(sessionID)
      },
    }))

    ctx.add(Command, () => ({
      id: "feedback",
      title: "Feedback senden",
      description: "Diesen Chat mit Bewertung (gut/schlecht) und Kommentar an den LLM-Router schicken: /feedback [good|bad] [Kommentar]",
      keywords: "feedback bewertung gut schlecht kommentar llm-router",
      group: "llm-router",
      section: "session",
      slash: { name: "feedback", arguments: true },
      run: (input) => {
        const session = ctx.sessions.current()
        if (!session) return toast("Keine Sitzung geöffnet.")
        void openFeedback(session, input)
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
        if (!router) return toast("baseURL und apiKey des Routers fehlen in den Plugin-Optionen.", "error")
        const sessionID = currentSession()
        if (!sessionID) return toast("Keine Sitzung geöffnet.")
        void openMoa(sessionID)
      },
    }))

    // No timer and no polling: the server half announces a new review on the server's event
    // stream, and this window takes it when it shows that chat.
    function onReview(event) {
      const data = (event && event.data) || {}
      if (!vault || options.autoReview === false || dialog || !data.reviewID || data.sessionID !== currentSession()) return
      vault.attend(data.reviewID).then((review) => {
        void ctx.attention.notify({ title: "PII-Prüfung", message: (review.items || []).length + " Fund(e) warten auf deine Entscheidung." })
        openReview(review)
      }).catch(() => {})
    }
    // What brain-setup's update service says: a new version, an update the administrator
    // forces (also as a system notification), done, failed.
    function onUpdate(event) {
      const notice = (event && event.data) || {}
      if (!notice.message) return
      ctx.toast.show({ variant: updateToastVariant(notice.kind, "gui"), title: notice.title, description: notice.message,
        ...(notice.kind === "forced" ? { duration: 60000 } : {}) })
      if (notice.kind === "forced") void ctx.attention.notify({ title: notice.title, message: notice.message })
    }
    function onTurn(event) {
      const sessionID = event && event.data && event.data.sessionID
      if (watchMoa && sessionID && sessionID === currentSession()) watchMoa(sessionID).catch(() => {})
    }
    // One subscription per server the app lists; the effect follows servers that come and go.
    solid.createEffect(() => {
      const offs = []
      for (const id of ctx.servers.list()) {
        const server = ctx.servers.get(id)
        if (!server || !server.data || typeof server.data.on !== "function") continue
        offs.push(server.data.on(PII_REVIEW_EVENT, onReview))
        offs.push(server.data.on(UPDATE_EVENT, onUpdate))
        offs.push(server.data.on("session.execution.started", onTurn))
        offs.push(server.data.on("session.execution.succeeded", onTurn))
      }
      solid.onCleanup(() => offs.forEach((off) => typeof off === "function" && off()))
    })
  },
})
