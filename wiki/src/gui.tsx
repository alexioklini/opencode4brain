import { existsSync } from "node:fs"
import { readFile } from "node:fs/promises"
import { homedir } from "node:os"
import { join } from "node:path"
import { For, Show, createResource, createSignal } from "solid-js"
import {
  Command,
  MenuItem,
  Panel,
  Plugin,
  usePlugin,
  type PanelTab,
} from "@opencode/plugin/gui"
import { WikiIpc } from "./contract"
import { createCorpus, suggestName, summary } from "./create.js"

const LINE = "1px solid rgba(128,128,128,0.25)"

interface Concept {
  title: string
  count: number
  summary: string
  page: string
}

interface Source {
  title: string
  doc: string
  tags: string[]
  original: string
  page: string
}

interface WikiRow {
  name: string
  scope: string
  search: string
  current: boolean
  reachable: boolean
  readable: boolean
  in_search: boolean
  path: string
  kind?: string
}

interface Snapshot {
  generated?: string
  wiki?: string
  active?: string
  name?: string
  scope?: string
  search?: string
  wikis?: WikiRow[]
  ocr?: { mode: string; model: string }
  warnings?: string[]
  kpis?: Record<string, number>
  concepts?: Concept[]
  sources?: Source[]
  log?: string[]
}

function Kpi(props: { label: string; value: number }) {
  return (
    <div style={{ border: LINE, "border-radius": "8px", padding: "6px 8px" }}>
      <div style={{ "font-size": "16px", "font-weight": 700 }}>{props.value}</div>
      <div style={{ "font-size": "10px", opacity: 0.6 }}>{props.label}</div>
    </div>
  )
}

const SCOPE: Record<string, string> = { global: "global", team: "Team", private: "privat", shared: "geteilt" }
const SEARCH: Record<string, string> = { always: "immer", "on-demand": "bei Bedarf", active: "nur wenn aktiv" }

function Badge(props: { text: string; title: string; strong?: boolean }) {
  return (
    <span
      title={props.title}
      style={{
        border: LINE,
        "border-radius": "999px",
        padding: "1px 7px",
        "font-size": "10px",
        "white-space": "nowrap",
        opacity: props.strong ? 1 : 0.75,
        "font-weight": props.strong ? 600 : 400,
      }}
    >
      {props.text}
    </span>
  )
}

function WikiList(props: { rows: WikiRow[] }) {
  return (
    <div style={{ padding: "0 12px 10px" }}>
      <div style={{ "font-size": "10px", opacity: 0.6, "margin-bottom": "4px" }}>
        Wikis · Herkunft · Suche
      </div>
      <For each={props.rows}>
        {(row) => (
          <div
            title={row.path}
            style={{ display: "flex", "align-items": "center", gap: "6px", padding: "3px 0", opacity: row.reachable && row.readable ? 1 : 0.5 }}
          >
            <span
              title={row.in_search ? "wird bei einer normalen Suche durchsucht" : "bei einer normalen Suche nicht dabei"}
              style={{ width: "7px", height: "7px", "border-radius": "50%", border: LINE, background: row.in_search ? "currentColor" : "transparent", flex: "none" }}
            />
            <span style={{ flex: 1, overflow: "hidden", "text-overflow": "ellipsis", "white-space": "nowrap", "font-weight": row.current ? 700 : 400 }}>
              {row.name}
              {row.current ? " (aktiv)" : ""}
              {!row.reachable ? " · nicht erreichbar" : !row.readable ? " · kein Leserecht" : ""}
            </span>
            <Show when={row.kind === "corpus"}>
              <Badge text="Korpus" title="Die Dateien eines Ordners, gelistet; eine Suche liefert Dateien" />
            </Show>
            <Badge text={SCOPE[row.scope] ?? row.scope} title="Herkunft der Liste: global, Team oder privat" />
            <Badge text={SEARCH[row.search] ?? row.search} title="Suchmodus: immer, bei Bedarf oder nur wenn aktiv" strong={row.search === "always"} />
          </div>
        )}
      </For>
    </div>
  )
}

const FIELD = { width: "100%", padding: "6px 8px", border: LINE, "border-radius": "6px", background: "transparent", color: "inherit" }
const BUTTON = { cursor: "pointer", background: "transparent", color: "inherit", border: LINE, "border-radius": "6px", padding: "3px 8px" }

/** A corpus for a folder: what "lege einen Korpus für diesen Ordner an" does in the chat. */
function CorpusForm(props: { onDone: () => void }) {
  const ctx = usePlugin()
  const [folder, setFolder] = createSignal(ctx.sessions.current()?.directory ?? "")
  const [name, setName] = createSignal(suggestName(folder()))
  const [named, setNamed] = createSignal(false)
  const [busy, setBusy] = createSignal(false)
  const [note, setNote] = createSignal("")

  const take = (value: string) => {
    setFolder(value)
    if (!named()) setName(suggestName(value))
  }
  const pick = async () => {
    const [picked] = (await ctx.desktop?.pick?.({ directory: true, title: "Ordner für den Korpus" })) ?? []
    if (picked) take(picked)
  }
  const create = async () => {
    setBusy(true)
    setNote("Ordner wird aufgenommen und umgewandelt …")
    try {
      const result = JSON.parse(await ctx.main(WikiIpc).create(JSON.stringify({ folder: folder().trim(), name: name().trim() })))
      setNote(summary(result))
      if (result.ok) props.onDone()
    } catch (error) {
      setNote(`Fehlgeschlagen: ${error instanceof Error ? error.message : String(error)}`)
    }
    setBusy(false)
  }

  return (
    <div style={{ padding: "0 12px 10px", display: "flex", "flex-direction": "column", gap: "6px" }}>
      <div style={{ "font-size": "10px", opacity: 0.6 }}>
        Korpus für einen Ordner: Dateien werden umgewandelt und gelistet, es werden keine Seiten geschrieben.
      </div>
      <div style={{ display: "flex", gap: "6px" }}>
        <input value={folder()} onInput={(event) => take(event.currentTarget.value)} placeholder="Ordner (voller Pfad)" style={FIELD} />
        <Show when={ctx.desktop?.pick}>
          <button onClick={pick} disabled={busy()} style={BUTTON}>Wählen…</button>
        </Show>
      </div>
      <div style={{ display: "flex", gap: "6px" }}>
        <input
          value={name()}
          onInput={(event) => {
            setNamed(true)
            setName(event.currentTarget.value)
          }}
          placeholder="Name, z. B. projekt-x"
          style={FIELD}
        />
        <button onClick={create} disabled={busy() || !folder().trim() || !name().trim()} style={{ ...BUTTON, "white-space": "nowrap" }}>
          {busy() ? "Läuft …" : "Anlegen"}
        </button>
      </div>
      <Show when={note()}>
        <div style={{ "font-size": "11px", opacity: 0.8 }}>{note()}</div>
      </Show>
    </div>
  )
}

function WikiPanel() {
  const ctx = usePlugin()
  const [form, setForm] = createSignal(false)
  const [tick, setTick] = createSignal(0)
  const [query, setQuery] = createSignal("")
  const [raw] = createResource(tick, () => ctx.main(WikiIpc).read())

  const data = (): Snapshot => {
    try {
      return JSON.parse(raw() ?? "{}") as Snapshot
    } catch {
      return {}
    }
  }

  const sources = () => {
    const q = query().trim().toLowerCase()
    const list = data().sources ?? []
    if (!q) return list
    return list.filter((source) =>
      `${source.title} ${source.doc} ${(source.tags ?? []).join(" ")}`.toLowerCase().includes(q),
    )
  }

  const kpi = (key: string) => data().kpis?.[key] ?? 0

  return (
    <div style={{ display: "flex", "flex-direction": "column", height: "100%", "font-size": "12px" }}>
      <div style={{ padding: "10px 12px", "border-bottom": LINE, display: "flex", gap: "8px", "align-items": "center" }}>
        <strong style={{ "font-size": "13px" }}>Wiki</strong>
        <span style={{ opacity: 0.6, overflow: "hidden", "text-overflow": "ellipsis", "white-space": "nowrap", flex: 1 }}>
          {data().wiki ?? ""}
        </span>
        <button onClick={() => setForm((open) => !open)} title="Einen Korpus für einen Ordner anlegen" style={BUTTON}>
          {form() ? "Schließen" : "Korpus …"}
        </button>
        <button
          onClick={() => setTick((n) => n + 1)}
          style={{ cursor: "pointer", background: "transparent", color: "inherit", border: LINE, "border-radius": "6px", padding: "3px 8px" }}
        >
          Aktualisieren
        </button>
      </div>

      <Show when={form()}>
        <CorpusForm onDone={() => setTick((n) => n + 1)} />
      </Show>

      <div style={{ display: "grid", "grid-template-columns": "repeat(3, 1fr)", gap: "6px", padding: "10px 12px" }}>
        <Kpi label="Seiten" value={kpi("pages")} />
        <Kpi label="Quellen" value={kpi("sources")} />
        <Kpi label="Concepts" value={kpi("concepts")} />
        <Kpi label="Links" value={kpi("links")} />
        <Kpi label="Waisen" value={kpi("orphans")} />
        <Kpi label="Cache" value={kpi("cache_files")} />
      </div>

      <Show when={(data().wikis ?? []).length > 0}>
        <WikiList rows={data().wikis ?? []} />
      </Show>

      <div style={{ padding: "0 12px 8px" }}>
        <input
          value={query()}
          onInput={(event) => setQuery(event.currentTarget.value)}
          placeholder="Quellen filtern …"
          style={{ width: "100%", padding: "6px 8px", border: LINE, "border-radius": "6px", background: "transparent", color: "inherit" }}
        />
      </div>

      <div style={{ padding: "0 12px 8px", display: "flex", "flex-wrap": "wrap", gap: "4px" }}>
        <For each={data().concepts ?? []}>
          {(concept) => (
            <button
              onClick={() => ctx.system.openExternal(concept.page)}
              title={concept.summary}
              style={{ padding: "3px 8px", "border-radius": "999px", border: LINE, background: "transparent", color: "inherit", cursor: "pointer", "font-size": "11px" }}
            >
              {concept.title} · {concept.count}
            </button>
          )}
        </For>
      </div>

      <div style={{ flex: 1, "overflow-y": "auto", padding: "0 12px 12px" }}>
        <Show
          when={(data().sources ?? []).length > 0}
          fallback={<p style={{ opacity: 0.6 }}>Kein Dashboard gefunden. `wiki.py dashboard` ausführen.</p>}
        >
          <For each={sources()}>
            {(source) => (
              <div style={{ padding: "8px 0", "border-bottom": LINE }}>
                <a
                  onClick={() => ctx.system.openExternal(source.original)}
                  style={{ cursor: "pointer", "font-weight": 600, color: "inherit" }}
                  title="Original öffnen"
                >
                  {source.title}
                </a>
                <div style={{ opacity: 0.6, "font-size": "11px", "margin-top": "2px" }}>{source.doc}</div>
                <div style={{ opacity: 0.45, "font-size": "10px", "margin-top": "2px" }}>
                  {(source.tags ?? []).join(" · ")}
                </div>
              </div>
            )}
          </For>
        </Show>
      </div>

      <div style={{ padding: "6px 12px", "border-top": LINE, opacity: 0.55, "font-size": "10px" }}>
        aktiv: {data().active ?? "auto"} · OCR:{" "}
        {data().ocr?.mode === "router" ? data().ocr?.model || "Modell fehlt" : "aus"} · Stand {data().generated ?? "?"}
        <Show when={(data().warnings ?? []).length > 0}>
          <div title={(data().warnings ?? []).join("\n")}>Hinweis: {(data().warnings ?? []).length} Liste(n) nicht lesbar</div>
        </Show>
      </div>
    </div>
  )
}

export default Plugin.define({
  i18n: { en: { title: "Wiki" }, de: { title: "Wiki" } },
  main(ctx) {
    const options = (ctx.options ?? {}) as { wiki?: unknown }
    const configured =
      typeof options.wiki === "string" && options.wiki.trim() ? options.wiki.trim() : ""
    const root = configured || process.env.LLM_WIKI || join(homedir(), "wiki")
    const dashboard = join(root, ".wiki-cache", "dashboard.json")

    ctx.provide(WikiIpc, {
      read: async () => {
        try {
          return await readFile(dashboard, "utf8")
        } catch {
          return "{}"
        }
      },
      create: async (input) => {
        let request: { folder?: string; name?: string } = {}
        try {
          request = JSON.parse(input)
        } catch {}
        // The list of wikis in the panel comes from the dashboard file: write it anew when there is one.
        return JSON.stringify(await createCorpus(request, { packageRoot: __dirname, dashboard: existsSync(dashboard) ? root : "" }))
      },
    })
  },
  setup(ctx) {
    const panelID = `${ctx.id}:wiki`
    const tab: PanelTab = {
      id: "wiki",
      get title() {
        return "Wiki"
      },
      closable: "compact",
    }

    ctx.add(Panel, {
      id: "wiki",
      region: "side",
      width: 420,
      list: (input) => (input.open.includes("wiki") ? [tab] : []),
      render: () => <WikiPanel />,
    })

    ctx.add(MenuItem, () => {
      const session = ctx.sessions.current()
      return {
        menu: "session.panel" as const,
        id: "wiki",
        title: "Wiki",
        icon: "folder",
        description: "Status und Quellen",
        opened: !!session && ctx.layout.state(panelID, session) !== "closed",
        run: () => {
          if (session) ctx.layout.open(panelID, session)
        },
      }
    })

    ctx.add(Command, () => ({
      id: "open",
      title: "Wiki öffnen",
      slash: { name: "wiki-panel" },
      run: () => {
        const session = ctx.sessions.current()
        if (session) ctx.layout.open(panelID, session)
      },
    }))
  },
})
