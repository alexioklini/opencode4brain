// Desktop half of opencode-konnektoren: /skills and /konnektoren open a dialog with what takes
// part in the chat (search, Dabei, Nicht dabei, a switch per entry, Zurücksetzen). The choice is
// written into the session's rules through the session's own server. Only the levels file and
// the markers of our skills are read in the main process: the window cannot read files.
const { Plugin, Command, Ipc } = require("@opencode/plugin/gui")
const { Schema } = require("effect")

const KonnIpc = Ipc.define({
  id: "opencode-konnektoren",
  methods: {
    // What only the device knows; `paths`: the skill files as a JSON list. Answers {text, marked} as JSON.
    device: { input: Schema.Struct({ paths: Schema.String }), output: Schema.String },
  },
})

const KONN_LINE = "1px solid color-mix(in srgb, currentColor 14%, transparent)"
const KONN_MUTED = "opacity:.72;font-size:12px"

function konnEl(tag, style, text) {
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
    const path = require("node:path")
    ctx.provide(KonnIpc, {
      device: async (input) => {
        let paths = []
        try { paths = JSON.parse(input.paths) } catch {}
        return JSON.stringify(konnReadDevice({ read: (file) => fs.readFileSync(file, "utf8"), exists: (file) => fs.existsSync(file),
          path, env: process.env, home: os.homedir() }, paths))
      },
    })
  },

  setup(ctx) {
    const solid = require("solid-js")
    const web = require("solid-js/web")
    const ipc = ctx.main(KonnIpc)
    const device = async (skillPaths) => JSON.parse(await ipc.device({ paths: JSON.stringify(skillPaths || []) }))
    let dialog = null

    // One dialog at a time; the list keeps its scroll position and the search its focus.
    function openDialog(title, build) {
      if (dialog) return
      let owner = null
      let dispose = null
      const root = konnEl("div", "display:flex;flex-direction:column;gap:10px;min-height:120px")
      const footer = konnEl("div", "display:flex;flex-wrap:wrap;gap:6px;justify-content:flex-end")
      const api = {
        root, footer,
        button: (parent, label, variant, onClick) =>
          web.insert(parent, solid.createComponent(ctx.ui.Button, { variant, size: "small", onClick, children: label })),
        close: () => dialog && dialog.close(),
        render() {
          if (!owner) return
          if (dispose) dispose()
          solid.createRoot((disposeRoot) => {
            dispose = disposeRoot
            const lists = () => (root.querySelectorAll ? [...root.querySelectorAll("[data-scroll]")] : [])
            const kept = lists().map((list) => list.scrollTop)
            const active = typeof document !== "undefined" ? document.activeElement : null
            const typing = active && active.hasAttribute && active.hasAttribute("data-search") ? active.selectionStart : null
            const typed = typing !== null ? active.value : null
            root.replaceChildren()
            footer.replaceChildren()
            build(api)
            lists().forEach((list, index) => { if (kept[index]) list.scrollTop = kept[index] })
            const search = typing !== null && root.querySelector ? root.querySelector("[data-search]") : null
            if (search) { search.value = typed; search.focus(); search.setSelectionRange(typing, typing) }
          }, owner)
        },
      }
      dialog = ctx.dialogs.open(() => {
        owner = solid.getOwner()
        solid.onCleanup(() => {
          if (dispose) dispose()
          dialog = null
          owner = null
        })
        queueMicrotask(api.render)
        return solid.createComponent(ctx.ui.Dialog, { title, size: "normal", children: root, footer })
      })
    }

    async function openPanel(kind, session) {
      const say = (text, variant) => ctx.toast.show({ variant: variant || "error", title: KONN_WORD[kind], description: text })
      const client = session.server && session.server.client
      if (!client) return say(KONN_FAILED)
      const store = createKonnStore({ client, device })
      const state = { data: null, query: "", busy: false }
      try {
        state.data = await store.view(kind, session.id)
      } catch (error) {
        return say(konnMessage(error))
      }
      const run = async (view, work) => {
        if (state.busy) return
        state.busy = true
        try {
          state.data = await work()
          if (state.data.partial) say(KONN_CHILD, "default")
        } catch (error) {
          say(konnMessage(error))
          try { state.data = await store.view(kind, session.id) } catch {}
        } finally {
          state.busy = false
        }
        view.render()
      }
      const row = (view, entry) => {
        const node = konnEl(entry.locked ? "div" : "button", "display:flex;align-items:center;gap:10px;width:100%;padding:8px 6px;border:0;border-radius:8px;"
          + "background:transparent;color:inherit;font:inherit;text-align:left;" + (entry.locked ? "" : "cursor:pointer"))
        const text = konnEl("span", "flex:1;min-width:0;display:flex;flex-direction:column")
        text.append(konnEl("strong", "font-size:13px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap", entry.name))
        if (konnLine(entry)) text.append(konnEl("span", KONN_MUTED, konnLine(entry)))
        node.append(text)
        if (entry.locked) return node
        node.type = "button"
        node.setAttribute("role", "switch")
        node.setAttribute("aria-checked", String(Boolean(entry.on)))
        node.setAttribute("aria-label", entry.name)
        const track = konnEl("span", "position:relative;flex:none;width:34px;height:20px;border-radius:999px;background:"
          + (entry.on ? "color-mix(in srgb, currentColor 70%, transparent)" : "color-mix(in srgb, currentColor 18%, transparent)"))
        track.append(konnEl("span", "position:absolute;top:2px;left:" + (entry.on ? "16px" : "2px") + ";width:16px;height:16px;border-radius:50%;background:Canvas"))
        node.append(track)
        node.addEventListener("click", () => void run(view, () => store.change(kind, state.data.session, entry.id, !entry.on)))
        return node
      }
      openDialog(KONN_TITLE[kind], (view) => {
        const search = konnEl("input", "padding:5px 8px;border-radius:6px;border:" + KONN_LINE + ";background:transparent;color:inherit;font:inherit")
        search.type = "search"
        search.placeholder = "Suchen"
        search.setAttribute("aria-label", "Suchen")
        search.setAttribute("data-search", "")
        search.value = state.query
        search.addEventListener("input", () => { state.query = search.value; view.render() })
        view.root.append(search)
        const list = konnEl("div", "display:flex;flex-direction:column;max-height:50vh;overflow:auto")
        list.setAttribute("data-scroll", "")
        const groups = konnGroups(state.data.entries, state.query)
        for (const [label, entries] of [["Dabei", groups.on], ["Nicht dabei", groups.off]]) {
          if (!entries.length) continue
          list.append(konnEl("div", "font-size:11.5px;font-weight:600;opacity:.7;text-transform:uppercase;letter-spacing:.05em;padding:8px 6px 4px", label))
          for (const entry of entries) list.append(row(view, entry))
        }
        if (!groups.on.length && !groups.off.length) {
          list.append(konnEl("div", "opacity:.7;padding:12px 6px", state.data.entries.length ? "Keine Treffer." : KONN_EMPTY[kind]))
        }
        view.root.append(list)
        if (state.data.changed) view.button(view.footer, "Zurücksetzen", "ghost", () => void run(view, () => store.reset(kind, state.data.session)))
        view.button(view.footer, "Schließen", "contrast", () => view.close())
      })
    }

    const command = (kind, id, slash, keywords) => ctx.add(Command, () => ({
      id,
      title: KONN_TITLE[kind],
      description: KONN_TITLE[kind],
      keywords,
      group: KONN_WORD[kind],
      section: "session",
      slash: { name: slash },
      run: () => {
        const session = ctx.sessions.current()
        if (!session) return ctx.toast.show({ variant: "default", title: KONN_WORD[kind], description: KONN_NO_CHAT })
        void openPanel(kind, session)
      },
    }))
    command("skill", "skills-chat", "skills-chat", "skills skill chat")
    command("connector", "konnektoren", "konnektoren", "konnektoren konnektor verbindung chat")
  },
})
