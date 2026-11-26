// Desktop half. The window renders the review; HTTP to the router runs in the
// app's main process (the router answers without CORS headers).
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

function baseOf(url) {
  return String(url || "").replace(/\/+$/, "").replace(/\/v1$/, "")
}

function element(tag, style, text) {
  const node = document.createElement(tag)
  if (style) node.style.cssText = style
  if (text !== undefined) node.textContent = text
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
    ipc.settings().then((text) => {
      options = JSON.parse(text)
      if (!options.configured) {
        ctx.toast.show({ variant: "error", title: "PII-Prüfung", description: "baseURL und apiKey fehlen in den Plugin-Optionen." })
        return
      }
      client = createPiiClient(async (method, path, body) => {
        const text = await ipc.call({ method, path, body: body === undefined ? "" : JSON.stringify(body) })
        return JSON.parse(text)
      }, options)
    }).catch((error) => {
      ctx.toast.show({ variant: "error", title: "PII-Prüfung", description: String((error && error.message) || error) })
    })
    let dialog = null
    let notified = ""

    const button = (label, variant, onClick) =>
      solid.createComponent(ctx.ui.Button, { variant, size: "small", onClick, children: label })

    function findingRow(finding, act) {
      const row = element("div", "display:flex;flex-direction:column;gap:6px;padding:10px 0;border-bottom:1px solid color-mix(in srgb, currentColor 14%, transparent)")
      const head = element("div", "display:flex;align-items:baseline;gap:8px;flex-wrap:wrap")
      head.append(element("strong", "font-size:14px", finding.surface))
      head.append(element("span", "opacity:.7;font-size:12px", piiKind(finding.kind)))
      const status = element("span", "margin-left:auto;font-size:12px;opacity:.8", piiStatus(finding.status))
      head.append(status)
      row.append(head)
      row.append(element("div", "font-size:12px;opacity:.75;word-break:break-word", piiContext(finding, 60)))
      if (finding.status === "pending") {
        const actions = element("div", "display:flex;gap:6px;flex-wrap:wrap;align-items:center")
        const partial = element("div", "display:none;gap:6px;align-items:center;width:100%")
        const input = element("input", "flex:1;min-width:0;padding:4px 6px;border-radius:6px;border:1px solid color-mix(in srgb, currentColor 25%, transparent);background:transparent;color:inherit;font:inherit")
        input.placeholder = "Wörter ohne PII, durch Kommas getrennt"
        web.insert(actions, button("Korrekt", "neutral", () => act([{ id: finding.id, decision: "confirmed" }])))
        web.insert(actions, button("Fehlalarm", "neutral", () => act([{ id: finding.id, decision: "false_positive" }])))
        web.insert(actions, button("Teilweise …", "ghost", () => {
          partial.style.display = "flex"
          input.focus()
        }))
        partial.append(input)
        web.insert(partial, button("Freigeben", "contrast", () => {
          let parts
          try {
            parts = piiParts(input.value)
          } catch (error) {
            ctx.toast.show({ variant: "error", title: "PII-Prüfung", description: error.message })
            return
          }
          if (parts) act([{ id: finding.id, decision: "false_positive", parts }])
        }))
        row.append(actions, partial)
      }
      return row
    }

    function openReview(sessionID, automatic) {
      if (dialog) return
      const [data, setData] = solid.createSignal(null)
      const [busy, setBusy] = solid.createSignal(false)
      const load = async () => {
        try {
          const next = await client.review(sessionID)
          setData(next)
          if (automatic && !piiOpenFindings(next).length && dialog) {
            dialog.close()
            ctx.toast.show({ variant: "success", title: "PII-Prüfung", description: "Alles entschieden, die Anfrage läuft weiter." })
          }
        } catch (error) {
          ctx.toast.show({ variant: "error", title: "PII-Prüfung", description: String(error.message || error) })
        }
      }
      const act = async (decisions) => {
        if (busy()) return
        setBusy(true)
        try {
          await client.decide(sessionID, decisions)
        } catch (error) {
          ctx.toast.show({ variant: "error", title: "PII-Prüfung", description: String(error.message || error) })
        } finally {
          setBusy(false)
        }
        await load()
      }
      dialog = ctx.dialogs.open((handle) => {
        solid.onCleanup(() => {
          dialog = null
        })
        return solid.createComponent(ctx.ui.Dialog, {
          title: "PII-Prüfung",
          get description() {
            const value = data()
            if (!value) return "Lädt …"
            const open = piiOpenFindings(value).length
            const who = client.user ? "Fehlalarme werden als deine Stimme gespeichert." : "Entscheidungen gelten für diese Sitzung."
            return (open ? open + " offen · " : "") + who
          },
          size: "large",
          get children() {
            const value = data()
            const list = element("div", "display:flex;flex-direction:column")
            if (!value) return list
            const findings = piiSortedFindings(value)
            if (!findings.length) list.append(element("div", "opacity:.7;padding:12px 0", "Keine PII-Funde in dieser Sitzung."))
            for (const finding of findings) list.append(findingRow(finding, act))
            return list
          },
          get footer() {
            const value = data()
            const nodes = []
            if (value && piiOpenFindings(value).length) {
              nodes.push(button("Alle offenen korrekt", "neutral", () =>
                act(piiOpenFindings(value).map((finding) => ({ id: finding.id, decision: "confirmed" })))))
            }
            nodes.push(button("Schließen", "contrast", () => handle.close()))
            return nodes
          },
        })
      })
      void load()
    }

    const currentSession = () => {
      const session = ctx.sessions.current()
      return session ? session.id : ""
    }

    ctx.add(Command, () => ({
      id: "review",
      title: "PII-Prüfung",
      description: "PII-Funde dieser Sitzung als korrekt oder Fehlalarm einstufen",
      keywords: "pii datenschutz fehlalarm llm-router",
      group: "llm-router",
      section: "session",
      slash: { name: "pii" },
      run: () => {
        if (!client) {
          ctx.toast.show({ variant: "error", title: "PII-Prüfung", description: "Plugin ist nicht konfiguriert." })
          return
        }
        const sessionID = currentSession()
        if (!sessionID) {
          ctx.toast.show({ title: "PII-Prüfung", description: "Keine Sitzung geöffnet." })
          return
        }
        openReview(sessionID, false)
      },
    }))

    // The router holds a request until its findings are decided: poll the open session.
    const interval = 1000
    const timer = setInterval(async () => {
      const sessionID = currentSession()
      if (!client || !sessionID || options.autoReview === false) return
      try {
        // Also while the dialog is open: each poll is the router's heartbeat that
        // keeps an "attended" request held until the decisions are made.
        const count = await client.pending(sessionID)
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
    }, interval)
    return () => clearInterval(timer)
  },
})
