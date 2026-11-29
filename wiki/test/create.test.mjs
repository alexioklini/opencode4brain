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
  for (const key of ["LLM_WIKI", "PII_VAULT_URL", "PII_VAULT_KEY", "XDG_CONFIG_HOME"]) delete env[key]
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

test("a corpus is created for a folder, taken in and listed", async () => {
  const { home, folder, env } = sandbox()
  const result = await createCorpus({ folder, name: "akten" }, { env, script })
  assert.deepEqual({ ...result, converted: 0 }, { ok: true, name: "akten", path: path.join(folder, ".wiki"), files: 2, unreadable: 0, converted: 0, pii: "not configured" })
  assert.match(summary(result), /Korpus „akten“ angelegt: 2 Dateien\. Im Chat: \/wiki use akten/)
  assert.ok(fs.existsSync(path.join(folder, ".wiki", "corpus.json")))
  const registry = JSON.parse(fs.readFileSync(path.join(home, "llm-wiki.json"), "utf8"))
  assert.equal(registry.wikis.akten.path, path.join(folder, ".wiki"))
  // Again for the same folder: the same corpus, nothing doubled.
  assert.equal((await createCorpus({ folder, name: "akten" }, { env, script })).files, 2)
  // The name belongs to this folder: another folder does not get it.
  const other = path.join(home, "anders")
  fs.mkdirSync(other)
  const refused = await createCorpus({ folder: other, name: "akten" }, { env, script })
  assert.equal(refused.ok, false)
  assert.match(refused.error, /schon vergeben/)
  assert.ok(!fs.existsSync(path.join(other, ".wiki")))
})

test("what cannot work is said without running anything", async () => {
  const { folder, env } = sandbox()
  const calls = []
  const exec = async (...args) => (calls.push(args), { code: 1, stdout: "", stderr: "" })
  for (const [input, pattern] of [
    [{ folder: "relativ", name: "a" }, /vollem Pfad/],
    [{ folder: path.join(folder, "fehlt"), name: "a" }, /Kein Ordner/],
    [{ folder, name: "../oben" }, /Name darf/],
    [{ folder, name: "" }, /Name darf/],
  ]) {
    const result = await createCorpus(input, { env, script, exec })
    assert.equal(result.ok, false)
    assert.match(result.error, pattern)
  }
  assert.equal(calls.length, 0)
  assert.match((await createCorpus({ folder, name: "a" }, { env, script: "", exec })).error, /wiki\.py nicht gefunden/)
  assert.match((await createCorpus({ folder, name: "a" }, { env, script, exec })).error, /Python 3\.10/)
})
