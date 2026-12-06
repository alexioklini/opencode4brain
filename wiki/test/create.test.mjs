import assert from "node:assert/strict"
import fs from "node:fs"
import os from "node:os"
import path from "node:path"
import test from "node:test"
import { fileURLToPath } from "node:url"
import { childEnv, createCorpus, findScript, suggestName, summary } from "../src/create.js"

const root = path.dirname(path.dirname(fileURLToPath(import.meta.url)))
const script = path.join(root, "skills", "llm-wiki", "scripts", "wiki.py")

function sandbox() {
  const home = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), "opencode-wiki-create-")))
  const folder = path.join(home, "Akten Müller & Co")
  fs.mkdirSync(path.join(folder, "vertrag"), { recursive: true })
  fs.writeFileSync(path.join(folder, "vertrag", "mietvertrag.md"), "# Mietvertrag\n\nText.\n")
  fs.writeFileSync(path.join(folder, "notiz.txt"), "Notiz.\n")
  const env = { ...childEnv(process.env, home), HOME: home, USERPROFILE: home, LLM_WIKI_REGISTRY: path.join(home, "llm-wiki.json") }
  for (const key of ["LLM_WIKI", "PII_VAULT_URL", "PII_VAULT_KEY", "XDG_CONFIG_HOME", "LLM_WIKI_HOME", "LLM_WIKI_SESSION", "OPENCODE_SESSION_ID"]) delete env[key]
  return { home, folder, env }
}

test("a name is suggested from the folder", () => {
  assert.equal(suggestName("/x/Akten Müller & Co/"), "akten-mueller-co")
  assert.equal(suggestName("C:\\Projekte\\Hafen_2026"), process.platform === "win32" ? "hafen_2026" : "c-projekte-hafen_2026")
  assert.equal(suggestName("/x/---"), "")
  assert.equal(suggestName(""), "")
})

test("the installed copy of wiki.py goes before the packaged one", () => {
  const home = fs.mkdtempSync(path.join(os.tmpdir(), "opencode-wiki-create-"))
  assert.equal(findScript(root, home, {}), script)
  const installed = path.join(home, ".config", "opencode", "skills", "llm-wiki", "scripts", "wiki.py")
  fs.mkdirSync(path.dirname(installed), { recursive: true })
  fs.writeFileSync(installed, "")
  assert.equal(findScript(root, home, {}), installed)
  assert.equal(findScript(path.join(home, "nichts"), path.join(home, "leer"), {}), "")
})

test("a collection is created for a folder, taken in and listed", async () => {
  const { home, folder, env } = sandbox()
  const result = await createCorpus({ folder, name: "akten" }, { env, script })
  const target = path.join(home, "Wissen", "akten")
  assert.deepEqual({ ...result, converted: 0 }, { ok: true, name: "akten", path: target, files: 2, unreadable: 0, converted: 0, pii: "not configured" })
  assert.equal(summary(result), "„akten“ angelegt: 2 Dateien.")
  assert.ok(fs.existsSync(path.join(target, "collection.json")))
  assert.ok(!fs.existsSync(path.join(folder, ".wiki")))
  const registry = JSON.parse(fs.readFileSync(path.join(home, "llm-wiki.json"), "utf8"))
  assert.equal(registry.wikis.akten.path, target)
  // Again for the same folder: the same collection where it is stored, nothing doubled, no new storage.
  const moved = path.join(home, "Woanders", "akten")
  fs.mkdirSync(path.dirname(moved))
  fs.renameSync(target, moved)
  registry.wikis.akten.path = moved
  fs.writeFileSync(path.join(home, "llm-wiki.json"), JSON.stringify(registry))
  const again = await createCorpus({ folder, name: "akten" }, { env, script })
  assert.deepEqual([again.ok, again.path, again.files], [true, moved, 2])
  assert.ok(!fs.existsSync(target))
  // The name belongs to this folder: another folder does not get it.
  const other = path.join(home, "anders")
  fs.mkdirSync(other)
  const refused = await createCorpus({ folder: other, name: "akten" }, { env, script })
  assert.deepEqual(refused, { ok: false, error: "Den Namen gibt es schon." })
  assert.equal(JSON.parse(fs.readFileSync(path.join(moved, "collection.json"), "utf8")).sources.length, 1)
  // A storage folder that is in use by something else: the fixed sentence, never wiki.py's own text.
  fs.mkdirSync(path.join(home, "Wissen", "voll"), { recursive: true })
  fs.writeFileSync(path.join(home, "Wissen", "voll", "x.txt"), "x")
  assert.deepEqual(await createCorpus({ folder, name: "voll" }, { env, script }),
    { ok: false, error: "Der Ordner ist nicht leer. Bitte einen leeren Ordner wählen." })
})

test("what cannot work is said without running anything", async () => {
  const { folder, env } = sandbox()
  const calls = []
  const exec = async (...args) => (calls.push(args), { code: 1, stdout: "", stderr: "" })
  for (const [input, pattern] of [
    [{ folder: "relativ", name: "a" }, /^Bitte einen Ordner wählen\.$/],
    [{ folder: path.join(folder, "fehlt"), name: "a" }, /^Nicht erreichbar\.$/],
    [{ folder, name: "../oben" }, /^Der Name ist nicht zulässig\.$/],
    [{ folder, name: "" }, /^Der Name ist nicht zulässig\.$/],
  ]) {
    const result = await createCorpus(input, { env, script, exec })
    assert.equal(result.ok, false)
    assert.match(result.error, pattern)
  }
  assert.equal(calls.length, 0)
  assert.equal((await createCorpus({ folder, name: "a" }, { env, script: "", exec })).error, "Wissen ist noch nicht eingerichtet.")
  assert.equal((await createCorpus({ folder, name: "a" }, { env, script, exec })).error, "Wissen ist noch nicht eingerichtet.")
  // wiki.py's own words (stderr, `error`) never reach the panel.
  const answers = [{ code: 0, stdout: "", stderr: "" }, { code: 0, stdout: '{"wikis": []}', stderr: "" },
    { code: 2, stdout: '{"error": "Traceback /secret/path", "code": 2, "reason": "busy"}', stderr: "Traceback" }]
  const scripted = async () => answers.shift() || { code: 1, stdout: "", stderr: "boom" }
  assert.equal((await createCorpus({ folder, name: "a" }, { env, script, exec: scripted })).error, "Läuft gerade schon.")
})

test("the side panel shows no internals, explanations or raw errors", () => {
  for (const file of ["src/gui.tsx", "src/create.js", "gui-experimental.cjs"]) {
    const text = fs.readFileSync(path.join(root, file), "utf8")
    for (const banned of ["voller Pfad", "Texterkennung", "Umgewandelt", "Liste(n)", "wiki.py nicht gefunden", "Python 3.10 oder",
      "werden durchsuchbar", "Herkunft der Liste", "Fehlgeschlagen:", "lastLine", "error.message", "\"Links\"", "dashboard.json"]) {
      assert.ok(!text.includes(banned), `${file}: ${banned}`)
    }
  }
})
