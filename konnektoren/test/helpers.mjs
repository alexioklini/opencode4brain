// A stand-in for opencode's client: sessions with their rules, skills and connectors.
export function fakeClient({ sessions = {}, skills = [], servers = [], failUpdate = [] } = {}) {
  const calls = []
  const store = structuredClone(sessions)
  return {
    calls,
    store,
    rules: (id) => store[id].permissions || [],
    session: {
      get: async ({ sessionID }) => {
        calls.push(["get", sessionID])
        if (!store[sessionID]) throw new Error("NotFound: " + sessionID)
        return structuredClone({ id: sessionID, location: { directory: "/work" }, ...store[sessionID] })
      },
      update: async ({ sessionID, permissions }) => {
        calls.push(["update", sessionID, structuredClone(permissions)])
        if (failUpdate.includes(sessionID)) throw new Error("boom")
        store[sessionID].permissions = structuredClone(permissions)
      },
      list: async ({ parentID }) => {
        calls.push(["list", parentID])
        return { data: Object.entries(store).filter(([, session]) => session.parentID === parentID).map(([id, session]) => structuredClone({ id, ...session })), cursor: {} }
      },
    },
    skill: { list: async (input) => { calls.push(["skills", input]); return { location: {}, data: skills } } },
    mcp: { list: async (input) => { calls.push(["mcp", input]); return { location: {}, data: servers } } },
  }
}

export const SKILLS = [
  { id: "office-files", name: "office-files", path: "/cfg/skills/office-files/SKILL.md", content: "…" },
  { id: "llm-wiki", name: "llm-wiki", path: "/cfg/skills/llm-wiki/SKILL.md", content: "…" },
  { id: "brain-agenten", name: "brain-agenten", path: "/cfg/skills/brain-agenten/SKILL.md", content: "---\n---\n<!-- brain-setup: Skill brain-agenten 0.16.1 – wird von brain-setup geschrieben -->" },
  { id: "eigener", name: "Mein Skill", description: "Prüft Kreditanträge auf Vollständigkeit. Use when the user asks about a credit file.", path: "/cfg/skills/eigener/SKILL.md", content: "…" },
  { id: "abgeschaltet", name: "Alt", path: "/cfg/skills/abgeschaltet/SKILL.md", content: "…" },
]
export const MARKED = ["/cfg/skills/office-files/SKILL.md", "/cfg/skills/llm-wiki/SKILL.md"]
export const SERVERS = [
  { name: "crm", status: { status: "connected" }, title: "CRM Server" },
  { name: "mail", status: { status: "needs_auth", error: "Unauthorized" } },
  { name: "archiv", status: { status: "failed", error: "ECONNREFUSED 10.0.0.1" } },
  { name: "neu", status: { status: "pending" } },
  { name: "aus", status: { status: "disabled" } },
]
export const LEVELS = JSON.stringify({
  skills: { abgeschaltet: "off" },
  connectors: { crm: "always", aus: "always" },
  connector_info: { crm: { title: "Kundendaten" } },
})
export const device = (text = LEVELS, marked = MARKED) => async () => ({ text, marked })
