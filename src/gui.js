// Desktop half. The window renders the review; HTTP to the PII vault and the router runs
// in the app's main process (they answer without CORS headers, and the keys stay there).
//
// Review of new findings: one table for the whole batch. Chips filter by type, every row
// has the three choices, bulk buttons act on what is shown, one button applies everything.
// /pii lists what the chat holds with its ratings, and the decisions remembered for all chats.
// /wissen switches the collections of the wiki plugin on and off for the chat (the script runs
// in the main process: the window cannot start programs).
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
    // Knowledge of one chat through `wiki.py chat`; change: "" (read), "on", "off" (with name) or "reset".
    // Answers {data} or {error} as JSON.
    wissen: {
      input: Schema.Struct({ session: Schema.String, directory: Schema.String, change: Schema.String, name: Schema.String }),
      output: Schema.String,
    },
  },
})

const PAGE = 100
// /pii loads up to this many values at once, so sorting covers them all (a column rule's values
// are one line per type and do not count).
const LOAD = 1000
// The lists are tables: #, Inhalt, Art, Bewertung, every row on the same columns.
const CELLS = "display:grid;grid-template-columns:2.6rem minmax(0,1fr) 6.5rem 26rem;gap:12px;align-items:start"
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
    const wissen = createWissenRunner({ spawn: require("node:child_process").spawn, exists: (file) => fs.existsSync(file),
      path: require("node:path"), env: process.env, home: os.homedir(), platform: process.platform })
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
      wissen: async (input) => {
        // Only the one command, with what the window may choose.
        if (!["", "on", "off", "reset"].includes(input.change) || !input.session) return JSON.stringify({ error: WISSEN_FAILED })
        try {
          return JSON.stringify({ data: await wissen(wissenChatArgs(input.session, input.directory, input.change, input.name)) })
        } catch (error) {
          return JSON.stringify({ error: wissenMessage(error) })
        }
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
            // A list keeps where it was scrolled to: with hundreds of values, a click far down
            // would otherwise start over at the top.
            const lists = () => (root.querySelectorAll ? [...root.querySelectorAll("[data-scroll]")] : [])
            const kept = lists().map((list) => list.scrollTop)
            // And the search being typed in keeps its focus.
            const active = typeof document !== "undefined" ? document.activeElement : null
            const typing = active && active.hasAttribute && active.hasAttribute("data-search") ? active.selectionStart : null
            root.replaceChildren()
            footer.replaceChildren()
            build(api)
            lists().forEach((list, index) => { if (kept[index]) list.scrollTop = kept[index] })
            const search = typing !== null && root.querySelector ? root.querySelector("[data-search]") : null
            if (search) { search.focus(); search.setSelectionRange(typing, typing) }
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
    // `preset`: the choice is only what happens without one (in the review, „maskieren“), shown
    // lighter than a real one.
    function choice(parent, current, onChoose, item, preset) {
      const box = el("div", "display:flex;gap:4px;flex-wrap:wrap")
      box.setAttribute("role", "group")
      for (const decision of PII_DECISION_ORDER) {
        const node = chip(box, piiDecisionLabel(item, decision, true), current === decision && !preset, () => onChoose(decision))
        node.title = piiDecisionLabel(item, decision)
        if (preset && current === decision) node.style.cssText += ";border-style:dashed"
      }
      parent.append(box)
    }

    // ---- the table both dialogs show -----------------------------------------------
    //
    // A list of values as a table (#, Inhalt, Art, Bewertung) with a search, a filter by type,
    // sorting by a column and a selection that is rated at once. Without a decision on top, rated
    // below; within each part a fixed order or the column chosen. The same as the app's
    // (setup/ui/pii.js piiTable) and, as far as a terminal goes, the terminal's.
    //
    // st (kept by the dialog): search, type, sort, sel {key: true}, anchor, limit, asking.
    // o: entries, key(e), number(e), decided(e), ratingOf(e), cells(e) -> {content, rating}, openCount,
    //    extra(list), parts (false: one list), bulk [{label, decision, ask, confirm}], onBulk(entries, decision), empty.
    const newList = () => ({ search: "", type: "", sort: null, sel: {}, anchor: null, limit: PAGE, asking: null })
    function check(parent, checked, mixed, label, onClick) {
      const box = el("input", "width:15px;height:15px;margin:0;cursor:pointer;flex:none")
      box.type = "checkbox"
      box.checked = checked
      box.indeterminate = Boolean(mixed)
      box.setAttribute("aria-label", label)
      box.addEventListener("click", (event) => { if (event && event.preventDefault) event.preventDefault(); onClick(event || {}) })
      parent.append(box)
      return box
    }
    function table(view, st, o) {
      const filtered = piiFilter(o.entries, st.search, st.type)
      const open = piiSortList(filtered.filter((e) => !o.decided(e)), st.sort, o.ratingOf)
      const done = piiSortList(filtered.filter((e) => o.decided(e)), st.sort, o.ratingOf)
      const ordered = [...open, ...done]
      const shown = ordered.slice(0, st.limit)
      const selected = filtered.filter((e) => st.sel[o.key(e)])
      const reset = () => { st.sel = {}; st.anchor = null; st.asking = null; st.limit = PAGE }

      const bar = el("div", "display:flex;flex-wrap:wrap;gap:6px;align-items:center")
      const search = el("input", "flex:1 1 200px;min-width:0;padding:5px 8px;border-radius:6px;border:" + LINE + ";background:transparent;color:inherit;font:inherit")
      search.type = "search"
      search.placeholder = "Suchen"
      search.setAttribute("aria-label", "Suchen")
      search.setAttribute("data-search", "")
      search.value = st.search
      let timer = null
      search.addEventListener("input", () => {
        clearTimeout(timer)
        timer = setTimeout(() => { st.search = search.value; reset(); view.render() }, 120)
      })
      bar.append(search)
      const types = piiTypeCounts(o.entries)
      if (types.length > 1) {
        chip(bar, `Alle ${o.entries.length}`, !st.type, () => { st.type = ""; reset(); view.render() })
        for (const t of types) chip(bar, `${t.title} ${t.count}`, st.type === t.type, () => { st.type = st.type === t.type ? "" : t.type; reset(); view.render() })
      }
      view.root.append(bar)

      // What is selected, rated at once; the bar keeps its height when nothing is selected.
      const act = el("div", "display:flex;flex-wrap:wrap;gap:6px;align-items:center;min-height:30px;padding:2px 8px;border-radius:8px;"
        + (selected.length || st.asking ? "background:color-mix(in srgb, currentColor 8%, transparent)" : "opacity:.55"))
      act.setAttribute("data-selection", "")
      if (st.asking) {
        const asked = st.asking
        act.append(el("span", "font-size:12px;font-weight:600", asked.question))
        view.button(act, "Abbrechen", "ghost", () => { st.asking = null; view.render() })
        view.button(act, asked.confirm, "contrast", () => { st.asking = null; o.onBulk(asked.entries, asked.decision) })
      } else {
        act.append(el("span", "font-size:12px;font-weight:600", `${selected.length} ausgewählt`))
        for (const b of o.bulk || []) {
          chip(act, b.label, false, () => {
            if (!selected.length) return
            if (b.ask) { st.asking = { question: b.ask(selected.length), confirm: b.confirm || "Merken", entries: selected, decision: b.decision }; view.render(); return }
            o.onBulk(selected, b.decision)
          }).disabled = !selected.length
        }
        chip(act, "Auswahl aufheben", false, () => { st.sel = {}; st.anchor = null; view.render() }).disabled = !selected.length
      }
      view.root.append(act)

      const head = el("div", CELLS + ";padding:0 4px 6px;border-bottom:" + LINE)
      const first = el("div", "display:flex;gap:8px;align-items:center;justify-content:space-between")
      const all = filtered.length > 0 && selected.length === filtered.length
      check(first, all, selected.length > 0 && !all, "Alle auswählen", () => {
        if (all) st.sel = {}
        else for (const e of filtered) st.sel[o.key(e)] = true
        view.render()
      })
      head.append(first)
      for (const [at, [key, label]] of PII_SORT_KEYS.entries()) {
        const on = Boolean(st.sort && st.sort.key === key)
        const button = el("button", "border:0;background:transparent;padding:2px 0;font:inherit;font-size:12px;font-weight:600;cursor:pointer;color:inherit;"
          + "text-align:" + (at === 0 ? "right" : "left") + ";opacity:" + (on ? "1" : ".7"), label + (on ? (st.sort.desc ? " ↓" : " ↑") : ""))
        button.type = "button"
        button.setAttribute("aria-sort", on ? (st.sort.desc ? "descending" : "ascending") : "none")
        button.addEventListener("click", () => { st.sort = piiNextSort(st.sort, key); view.render() })
        ;(at === 0 ? first : head).append(button)
      }
      view.root.append(head)

      const list = el("div", "display:flex;flex-direction:column;max-height:48vh;overflow:auto")
      list.setAttribute("data-scroll", "")
      const partRow = (label, entries) => {
        const row = el("div", "display:flex;gap:8px;align-items:center;font-size:12px;font-weight:600;opacity:.8;padding:10px 4px 6px;border-bottom:" + LINE)
        if (entries.length) {
          const every = entries.every((e) => st.sel[o.key(e)])
          const some = entries.some((e) => st.sel[o.key(e)])
          check(row, every, some && !every, label + " auswählen", () => {
            for (const e of entries) { if (every) delete st.sel[o.key(e)]; else st.sel[o.key(e)] = true }
            view.render()
          })
        }
        row.append(el("span", "", label))
        list.append(row)
      }
      const line = (e) => {
        const key = o.key(e)
        const row = el("div", CELLS + ";padding:8px 4px;border-bottom:" + LINE + (st.sel[key] ? ";background:color-mix(in srgb, currentColor 7%, transparent)" : ""))
        const cell = el("div", "display:flex;gap:8px;align-items:center;justify-content:space-between")
        check(cell, Boolean(st.sel[key]), false, "Auswählen", (event) => {
          // Shift extends from the last one clicked, over the rows as they stand.
          const keys = shown.map(o.key)
          const from = keys.indexOf(st.anchor)
          const to = keys.indexOf(key)
          const on = !st.sel[key]
          if (event.shiftKey && from >= 0 && to >= 0) {
            for (const k of keys.slice(Math.min(from, to), Math.max(from, to) + 1)) { if (on) st.sel[k] = true; else delete st.sel[k] }
          } else if (on) st.sel[key] = true
          else delete st.sel[key]
          st.anchor = key
          view.render()
        })
        const number = o.number(e)
        cell.append(el("span", MUTED + ";font-variant-numeric:tabular-nums", number === undefined || number === null ? "" : String(number)))
        const cells = o.cells(e)
        row.append(cell, cells.content, el("div", MUTED, piiIsColumn(e) ? "Ganze Spalte" : piiType(e.entity_type)), cells.rating)
        list.append(row)
      }
      if (!o.entries.length && !o.extraCount) list.append(el("div", "opacity:.7;padding:12px 0", o.empty))
      else if (o.parts === false) shown.forEach(line)
      else {
        partRow(`Ohne Entscheidung (${o.openCount !== undefined && !st.search && !st.type ? o.openCount : open.length})`, open)
        shown.slice(0, open.length).forEach(line)
        if (done.length || o.extra) {
          partRow(`Bewertet (${done.length})`, done)
          if (o.extra && !st.search && !st.type) o.extra(list)
          shown.slice(open.length).forEach(line)
        }
      }
      if (o.entries.length && !filtered.length) list.append(el("div", "opacity:.7;padding:12px 0", "Keine Treffer."))
      if (ordered.length > st.limit) {
        const more = el("div", "padding:6px 0")
        view.button(more, `Weitere anzeigen (${ordered.length - st.limit})`, "ghost", () => { st.limit += PAGE; view.render() })
        list.append(more)
      }
      view.root.append(list)
    }

    // ---- review of new findings: the request waits for this -----------------------

    function openReview(review) {
      // Whole columns first: one of them stands for hundreds of values.
      const items = [...(review.items || []).filter(piiIsColumn), ...(review.items || []).filter((item) => !piiIsColumn(item))]
      const state = { choices: {}, busy: false, done: false, asking: false, list: newList() }
      const choiceOf = (item) => state.choices[item.index] || "confirmed"
      const finish = async (decisions, rest, message) => {
        if (state.busy) return
        state.busy = true
        try {
          const result = await vault.resolve(review.id, decisions, rest)
          state.done = true
          toast(result && result.status === "resolved" ? message : "Nur für diesen Chat maskiert.",
            result && result.status === "resolved" ? "success" : "default")
          api.close()
        } catch (error) {
          fail(error)
        } finally {
          state.busy = false
        }
      }
      const api = openDialog(`PII-Prüfung · ${items.length} ${items.length === 1 ? "neuer Fund" : "neue Funde"}`, "x-large", (view) => {
        view.root.append(el("div", MUTED, "Die Anfrage wartet auf deine Entscheidung."))
        table(view, state.list, {
          entries: items,
          key: (item) => String(item.index),
          number: (item) => item.index,
          decided: (item) => Boolean(state.choices[item.index]),
          ratingOf: choiceOf,
          empty: "Keine Funde.",
          bulk: PII_DECISION_ORDER.map((decision) => ({ label: PII_DECISION_SHORT[decision], decision })),
          onBulk: (entries, decision) => {
            for (const item of entries) state.choices[item.index] = decision
            state.list.sel = {}
            state.list.anchor = null
            view.render()
          },
          cells: (item) => {
            const text = el("div", "min-width:0")
            const head = el("div", "display:flex;gap:8px;align-items:baseline;flex-wrap:wrap")
            head.append(el("strong", "font-size:13px;word-break:break-word", piiIsColumn(item) ? piiColumnName(item) : item.text))
            if (piiIsColumn(item)) head.append(el("span", MUTED, `${piiType(item.entity_type)} · ${piiColumnCount(item)}`))
            if (item.source) head.append(el("span", MUTED, item.source))
            if (item.masked) head.append(el("span", MUTED, "bisher ohne Entscheidung maskiert"))
            text.append(head)
            const context = piiIsColumn(item) ? piiColumnSamples(item) : piiContextLine(item, 70)
            if (context) text.append(el("div", MUTED + ";word-break:break-word", context))
            const rating = el("div", "")
            choice(rating, choiceOf(item), (decision) => { state.choices[item.index] = decision; view.render() }, item, !state.choices[item.index])
            return { content: text, rating }
          },
        })
        if (state.asking) {
          view.footer.append(el("span", MUTED + ";margin-right:auto;align-self:center", `Alle ${items.length} als Fehlalarm merken?`))
          view.button(view.footer, "Abbrechen", "ghost", () => { state.asking = false; view.render() })
          view.button(view.footer, "Merken", "contrast", () => finish({}, "false_positive", "Übernommen."))
          return
        }
        view.footer.append(el("span", MUTED + ";margin-right:auto;align-self:center", piiChoiceSummary(items, state.choices)))
        view.button(view.footer, "Alle Fehlalarm", "ghost", () => { state.asking = true; view.render() })
        view.button(view.footer, "Alle maskieren und merken", "neutral", () => finish({}, "confirmed", "Übernommen."))
        view.button(view.footer, "Übernehmen und fortfahren", "contrast", () => finish(state.choices, "confirmed", "Übernommen."))
      })
      if (!api) return
      // Closed without deciding: safe side, and asked again in the next chat.
      api.onClose = () => {
        if (state.done) return
        vault.resolve(review.id, {}, "once").then(() => toast("Nur für diesen Chat maskiert."), () => {})
      }
    }

    // ---- /pii: what this chat holds and how it is rated --------------------------------

    function openFindings(sessionID) {
      // Up to LOAD values at once; values a column rule decided come as one line per column, and
      // `state.group` is the column whose values are being looked at. `state.mode`: values or decisions.
      const state = { data: null, decisions: null, rules: null, mode: "values", busy: false, group: null, order: null, load: LOAD,
        list: newList(), saved: newList() }
      let api = null
      async function load() {
        try {
          if (state.mode === "decisions") {
            state.decisions = await vault.decisions()
            state.rules = await vault.columnRules().catch(() => [])
          } else {
            const group = state.group
            state.data = await vault.findings(sessionID, group
              ? (group.column ? { limit: state.load, columns: "only", column: group.key } : { limit: state.load, columns: "only", type: group.entity_type })
              : { limit: state.load, columns: "group" })
          }
        } catch (error) {
          // A chat the service has never seen holds nothing yet.
          if (error && error.status === 404 && state.mode === "values") state.data = { findings: [], groups: [] }
          else fail(error)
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
          state.list.sel = {}
          state.list.anchor = null
          state.saved.sel = {}
          state.saved.anchor = null
        }
        await load()
      }
      const rate = (findings, decision) => run(() =>
        vault.decide(sessionID, findings.map((finding) => ({ entity_type: finding.entity_type, text: finding.text, decision }))))
      const show = (group) => { state.group = group; state.data = null; state.order = null; state.load = LOAD; state.list = newList(); api.render(); void load() }
      const mode = (next) => { state.mode = next; state.data = null; state.decisions = null; api.render(); void load() }

      // A table column: one line, rated as a whole (service ≥ 1.5.5; before, per type, only to look at).
      const groupRow = (view, list, group) => {
        const row = el("div", CELLS + ";padding:8px 4px;border-bottom:" + LINE)
        const text = el("div", "min-width:0")
        text.append(el("strong", "font-size:13px", piiGroupTitle(group)))
        text.append(el("div", MUTED + ";word-break:break-word", [piiGroupExamples(group), group.masked ? "maskiert" : "nicht maskiert"].filter(Boolean).join(" · ")))
        const rating = el("div", "display:flex;gap:6px;align-items:center;flex-wrap:wrap")
        if (group.column && group.key) {
          const column = { column: { headers: [group.column.label] }, entity_type: group.entity_type, text: group.column.label }
          choice(rating, group.rating, (decision) => {
            if (decision !== group.rating) void run(() => vault.decideColumn(sessionID, group.key, decision))
          }, column)
        } else rating.append(el("span", MUTED, PII_DECISION_SHORT[group.rating] || ""))
        view.button(rating, "Werte anzeigen", "ghost", () => show(group))
        row.append(el("div", ""), text, el("div", MUTED, piiType(group.entity_type)), rating)
        list.append(row)
      }

      const values = (view) => {
        if (!state.data) return view.root.append(el("div", MUTED, "Lädt …"))
        const findings = piiKeepOrder(state.order, state.data.findings)
        state.order = findings.map(piiFindingKey)
        const groups = state.group ? [] : state.data.groups || []
        const total = typeof state.data.total === "number" ? state.data.total : findings.length
        const count = typeof state.data.values === "number" ? state.data.values : findings.length
        const undecided = typeof state.data.open === "number" ? state.data.open : findings.filter((finding) => finding.rating === "open").length
        if (state.group) {
          const back = el("div", "display:flex;gap:8px;align-items:center")
          view.button(back, "← Übersicht", "ghost", () => show(null))
          back.append(el("span", MUTED, `${state.group.column ? piiGroupTitle(state.group) : piiType(state.group.entity_type) + " aus Tabellenspalten"} · ${total} Werte`))
          view.root.append(back)
        } else {
          view.root.append(el("div", MUTED, `${count} Werte · ${undecided} ohne Entscheidung`))
        }
        table(view, state.list, {
          entries: findings,
          key: piiFindingKey,
          number: (finding) => (typeof finding.order === "number" ? finding.order : finding.index),
          decided: (finding) => finding.rating !== "open",
          openCount: state.group ? undefined : undecided,
          empty: "Keine PII-Funde in diesem Chat.",
          extraCount: groups.length,
          extra: groups.length ? (list) => { for (const group of groups) groupRow(view, list, group) } : null,
          bulk: [...PII_DECISION_ORDER.map((decision) => ({ label: PII_DECISION_SHORT[decision], decision,
            ask: decision === "false_positive" ? (n) => `${n} als Fehlalarm merken?` : null })), { label: "zurücksetzen", decision: "reset" }],
          onBulk: (entries, decision) => void rate(entries, decision),
          cells: (finding) => {
            const text = el("div", "min-width:0")
            text.append(el("strong", "font-size:13px;word-break:break-word", finding.text))
            text.append(el("div", MUTED, piiFindingFooter(finding)))
            if (finding.surfaces.length > 1) text.append(el("div", MUTED + ";word-break:break-word", `Schreibweisen: ${finding.surfaces.join(" · ")}`))
            const actions = el("div", "display:flex;gap:4px;flex-wrap:wrap")
            choice(actions, finding.rating, (decision) => rate([finding], decision))
            // Always in its place, so the row keeps its width; hidden while there is nothing to reset.
            const reset = chip(actions, "zurücksetzen", false, () => rate([finding], "reset"))
            reset.title = "Entscheidung löschen"
            if (finding.rating === "open") { reset.style.visibility = "hidden"; reset.disabled = true }
            return { content: text, rating: actions }
          },
        })
        if (total > findings.length) {
          const more = el("div", "padding:6px 0")
          view.button(more, `Weitere laden (${total - findings.length})`, "ghost", () => { state.load += LOAD; void load() })
          view.root.append(more)
        }
      }

      // The decisions remembered for all chats: search, select, delete.
      const saved = (view) => {
        const back = el("div", "display:flex;gap:8px;align-items:center")
        view.button(back, "← Werte dieses Chats", "ghost", () => mode("values"))
        back.append(el("strong", "font-size:13px", "Gemerkte Entscheidungen"))
        view.root.append(back)
        if (!state.decisions) return view.root.append(el("div", MUTED, "Lädt …"))
        const rules = state.rules || []
        const entries = [
          ...rules.map((rule, at) => ({ kind: "rule", rule, key: "r" + rule.id, index: at + 1, entity_type: rule.entity_type,
            text: piiColumnRuleLine(rule), rating: rule.decision })),
          ...state.decisions.map((item, at) => ({ kind: "value", item, key: `v${item.scope_id}|${item.entity_type}|${item.text}`,
            index: rules.length + at + 1, entity_type: item.entity_type, text: item.text, rating: item.decision })),
        ]
        const remove = (list) => run(async () => {
          for (const e of list) {
            if (e.kind === "rule") await vault.deleteColumnRule(e.rule.id)
            else await vault.decide(e.item.scope_id, [{ entity_type: e.item.entity_type, text: e.item.text, decision: "reset" }])
          }
        })
        table(view, state.saved, {
          entries,
          key: (e) => e.key,
          number: () => "",
          decided: () => true,
          parts: false,
          empty: "Keine Entscheidungen gespeichert.",
          bulk: [{ label: "Löschen", decision: "delete", confirm: "Löschen", ask: (n) => `${n} Entscheidungen löschen?` }],
          onBulk: (list) => void remove(list),
          cells: (e) => {
            const text = el("div", "min-width:0")
            text.append(el("strong", "font-size:13px;word-break:break-word", e.kind === "rule" ? `Spalte „${e.rule.label}“` : e.text))
            const rating = el("div", "display:flex;gap:8px;align-items:center;flex-wrap:wrap")
            rating.append(el("span", MUTED, `${e.rating === "false_positive" ? "Fehlalarm" : "maskieren"} · ${e.kind === "rule"
              ? (e.rule.level === "global" ? "alle" : e.rule.level === "user" ? "alle meine Chats" : "nur ein Chat") : piiDecisionReach(e.item)}`))
            view.button(rating, "Löschen", "ghost", () => void remove([e]))
            return { content: text, rating }
          },
        })
      }

      api = openDialog("PII in diesem Chat", "x-large", (view) => {
        if (state.mode === "decisions") saved(view)
        else values(view)
        if (state.mode === "values") view.button(view.footer, "Gemerkte Entscheidungen", "ghost", () => mode("decisions"))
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
      openDialog("MoA-Läufe dieses Chats", "large", (view) => {
        view.root.style.cssText += ";max-height:60vh;overflow:auto"
        if (!runs.length) view.root.append(el("div", MUTED, "Keine MoA-Läufe in diesem Chat."))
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

    // ---- /wissen: which collections take part in this chat ---------------------------------

    async function openWissen(session) {
      const say = (error) => ctx.toast.show({ variant: "error", title: "Wissen", description: wissenMessage(error) })
      // The chat's working directory decides which collections it starts with.
      const directory = session.directory || (session.location && session.location.directory) || ""
      const ask = async (change, name) => {
        const answer = JSON.parse(await ipc.wissen({ session: session.id, directory, change, name: name || "" }))
        if (answer.error) throw new Error(answer.error)
        return answer.data
      }
      const state = { data: null, query: "", busy: false }
      try {
        state.data = await ask("")
      } catch (error) {
        return say(error)
      }
      const run = async (view, change, name) => {
        if (state.busy) return
        state.busy = true
        try {
          state.data = await ask(change, name)
        } catch (error) {
          say(error)
        } finally {
          state.busy = false
        }
        view.render()
      }
      const row = (view, item) => {
        const node = el("button", "display:flex;align-items:center;gap:10px;width:100%;padding:8px 6px;border:0;border-radius:8px;"
          + "background:transparent;color:inherit;font:inherit;text-align:left;cursor:pointer")
        node.type = "button"
        node.setAttribute("role", "switch")
        node.setAttribute("aria-checked", String(Boolean(item.on)))
        node.setAttribute("aria-label", item.name)
        const text = el("span", "flex:1;min-width:0;display:flex;flex-direction:column")
        text.append(el("strong", "font-size:13px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap", item.name))
        text.append(el("span", MUTED, wissenFiles(item.files)))
        const track = el("span", "position:relative;flex:none;width:34px;height:20px;border-radius:999px;background:"
          + (item.on ? "color-mix(in srgb, currentColor 70%, transparent)" : "color-mix(in srgb, currentColor 18%, transparent)"))
        track.append(el("span", "position:absolute;top:2px;left:" + (item.on ? "16px" : "2px") + ";width:16px;height:16px;border-radius:50%;background:Canvas"))
        node.append(text, track)
        node.addEventListener("click", () => void run(view, item.on ? "off" : "on", item.name))
        return node
      }
      openDialog("Wissen in diesem Chat", "normal", (view) => {
        const search = el("input", "padding:5px 8px;border-radius:6px;border:" + LINE + ";background:transparent;color:inherit;font:inherit")
        search.type = "search"
        search.placeholder = "Suchen"
        search.setAttribute("aria-label", "Suchen")
        search.setAttribute("data-search", "")
        search.value = state.query
        search.addEventListener("input", () => { state.query = search.value; view.render() })
        view.root.append(search)
        const list = el("div", "display:flex;flex-direction:column;max-height:50vh;overflow:auto")
        list.setAttribute("data-scroll", "")
        const groups = wissenGroups(state.data, state.query)
        for (const [label, items] of [["Dabei", groups.on], ["Nicht dabei", groups.off]]) {
          if (!items.length) continue
          list.append(el("div", "font-size:11.5px;font-weight:600;opacity:.7;text-transform:uppercase;letter-spacing:.05em;padding:8px 6px 4px", label))
          for (const item of items) list.append(row(view, item))
        }
        if (!groups.on.length && !groups.off.length) {
          list.append(el("div", "opacity:.7;padding:12px 6px", ((state.data && state.data.collections) || []).length ? "Keine Treffer." : "Keine Sammlungen."))
        }
        view.root.append(list)
        if (state.data && state.data.changed) view.button(view.footer, "Zurücksetzen", "ghost", () => void run(view, "reset"))
        view.button(view.footer, "Schließen", "contrast", () => view.close())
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
        if (!sessionID) return toast("Kein Chat geöffnet.")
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
        if (!session) return toast("Kein Chat geöffnet.")
        void openFeedback(session, input)
      },
    }))

    ctx.add(Command, () => ({
      id: "wissen",
      title: "Wissen in diesem Chat",
      description: "Wissen in diesem Chat",
      keywords: "wissen wiki sammlung sammlungen korpus",
      group: "Wissen",
      section: "session",
      slash: { name: "wissen" },
      run: () => {
        const session = ctx.sessions.current()
        if (!session) return ctx.toast.show({ variant: "default", title: "Wissen", description: "Kein Chat geöffnet." })
        void openWissen(session)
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
        if (!sessionID) return toast("Kein Chat geöffnet.")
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
