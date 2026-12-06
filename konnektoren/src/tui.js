// Terminal half of opencode-konnektoren: /skills and /konnektoren open a list of what takes part
// in the chat (Dabei on top, Nicht dabei below, opencode's search by name). Enter switches an
// entry, ctrl+r resets. The choice is written into the session's rules and nowhere else.
import fs from "node:fs"
import os from "node:os"
import path from "node:path"

const plugin = {
  id: "opencode-konnektoren",
  // Synchronous on purpose: keymap layers must be created under the plugin's owner.
  setup(ctx) {
    const store = createKonnStore({
      client: ctx.client,
      device: async (skillPaths) => konnReadDevice({ read: (file) => fs.readFileSync(file, "utf8"), exists: (file) => fs.existsSync(file),
        path, env: process.env, home: os.homedir() }, skillPaths),
      family: (rootID) => (ctx.data && ctx.data.session && typeof ctx.data.session.family === "function" ? ctx.data.session.family(rootID) : []),
    })
    const currentSession = () => {
      const route = ctx.ui.router.current()
      return route && route.type === "session" ? route.sessionID : ""
    }

    let open = false
    async function panel(kind) {
      const say = (message, variant) => ctx.ui.toast.show({ variant: variant || "info", title: KONN_WORD[kind], message })
      const sessionID = currentSession()
      if (!sessionID) return say(KONN_NO_CHAT)
      if (open) return
      open = true
      try {
        let data = await store.view(kind, sessionID)
        let cursor
        for (;;) {
          const groups = konnGroups(data.entries, "")
          // The search lists flat, so the footer says whether an entry is on.
          const row = (category) => (entry) => ({ title: entry.name, value: entry.id, category, description: konnLine(entry), footer: entry.on ? "an" : "aus" })
          const options = [...groups.on.map(row("Dabei")), ...groups.off.map(row("Nicht dabei"))]
          let next = null
          const chosen = await ctx.ui.dialog.select({
            title: KONN_TITLE[kind],
            placeholder: "Suchen",
            ...(cursor !== undefined && options.some((option) => option.value === cursor) ? { current: cursor } : {}),
            options: options.length ? options : [{ title: KONN_EMPTY[kind], value: null, disabled: true }],
            actions: data.changed ? [{ bind: "ctrl+r", title: "Zurücksetzen", selection: "none", onTrigger: () => { next = "reset"; ctx.ui.dialog.clear() } }] : [],
          })
          try {
            if (next === "reset") {
              data = await store.reset(kind, data.session)
            } else {
              if (chosen === undefined || chosen === null) return
              const entry = data.entries.find((item) => item.id === chosen)
              if (!entry) continue
              cursor = chosen
              if (entry.locked) { say(KONN_FIXED); continue }
              data = await store.change(kind, data.session, entry.id, !entry.on)
            }
            if (data.partial) say(KONN_CHILD, "warning")
          } catch (error) {
            say(konnMessage(error), "error")
            try { data = await store.view(kind, sessionID) } catch {}
          }
        }
      } catch (error) {
        say(konnMessage(error), "error")
      } finally {
        open = false
      }
    }

    ctx.keymap.layer(() => ({
      // Reachable from the prompt as well, so the commands show in slash completion.
      mode: "global",
      commands: [{
        id: "opencode-konnektoren.skills",
        title: KONN_TITLE.skill,
        description: KONN_TITLE.skill,
        group: "Skills",
        palette: true,
        // opencode has a /skills of its own (it puts a skill into the prompt); the second name
        // reaches this list whichever of the two the terminal offers under /skills.
        slash: { name: "skills", aliases: ["skills-chat"] },
        run: () => void panel("skill"),
      }, {
        id: "opencode-konnektoren.konnektoren",
        title: KONN_TITLE.connector,
        description: KONN_TITLE.connector,
        group: "Konnektoren",
        palette: true,
        slash: { name: "konnektoren" },
        run: () => void panel("connector"),
      }],
    }))
  },
}

export default plugin
