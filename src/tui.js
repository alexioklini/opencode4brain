// Terminal UI half: /pii command and automatic review while the router holds a request.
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

    const fail = (error) =>
      ctx.ui.toast.show({ variant: "error", title: "PII-Prüfung", message: String((error && error.message) || error) })

    async function decide(sessionID, decisions) {
      await client.decide(sessionID, decisions)
    }

    async function chooseAction(sessionID, finding) {
      const action = await ctx.ui.dialog.select({
        title: finding.surface + " (" + piiKind(finding.kind) + ")",
        options: [
          { title: "Korrekt erkannt", value: "confirmed", description: "Bleibt geschützt" },
          { title: "Fehlalarm", value: "false_positive", description: client.user ? "Wird freigegeben und als dein Fehlalarm gespeichert" : "Wird in dieser Sitzung freigegeben" },
          { title: "Teilweise Fehlalarm …", value: "parts", description: "Nur einzelne Wörter freigeben" },
          { title: "Zurück", value: "back" },
        ],
      })
      if (!action || action === "back") return
      if (action === "parts") {
        const text = await ctx.ui.dialog.prompt({
          title: "Teilweise Fehlalarm",
          description: "Wörter aus „" + finding.surface + "“, die kein PII sind, durch Kommas getrennt",
          placeholder: "z. B. Mein",
        })
        const parts = piiParts(text)
        if (!parts) return
        await decide(sessionID, [{ id: finding.id, decision: "false_positive", parts }])
        return
      }
      await decide(sessionID, [{ id: finding.id, decision: action }])
    }

    async function review(sessionID, automatic) {
      if (!sessionID) {
        ctx.ui.toast.show({ variant: "info", title: "PII-Prüfung", message: "Keine Sitzung geöffnet." })
        return
      }
      if (open) return
      open = true
      try {
        for (;;) {
          const data = await client.review(sessionID)
          const findings = piiSortedFindings(data)
          const pendingCount = piiOpenFindings(data).length
          if (!findings.length) {
            if (!automatic) ctx.ui.toast.show({ variant: "info", title: "PII-Prüfung", message: "Keine PII-Funde in dieser Sitzung." })
            return
          }
          if (automatic && !pendingCount) {
            ctx.ui.toast.show({ variant: "success", title: "PII-Prüfung", message: "Alles entschieden, die Anfrage läuft weiter." })
            return
          }
          let bulk = false
          const chosen = await ctx.ui.dialog.select({
            title: pendingCount ? "PII-Prüfung: " + pendingCount + " offen" : "PII-Prüfung",
            placeholder: "Suchen",
            options: findings.map((finding) => ({
              title: finding.surface,
              value: finding,
              description: piiKind(finding.kind) + " · " + piiContext(finding, 30),
              footer: piiStatus(finding.status),
              category: finding.status === "pending" ? "Offen – Enter zum Entscheiden" : "Entschieden",
            })),
            actions: pendingCount
              ? [{
                  bind: "ctrl+g",
                  title: "Alle offenen korrekt",
                  selection: "none",
                  onTrigger: () => {
                    bulk = true
                    ctx.ui.dialog.clear()
                  },
                }]
              : [],
          })
          if (bulk) {
            const ids = piiOpenFindings(data).map((finding) => ({ id: finding.id, decision: "confirmed" }))
            if (ids.length) await decide(sessionID, ids)
            continue
          }
          if (!chosen) return
          try {
            await chooseAction(sessionID, chosen)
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

    // While a request runs, the router may hold it for review: poll and open the dialog.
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
