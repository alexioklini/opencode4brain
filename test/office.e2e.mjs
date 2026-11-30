// The Python environment for Office and PDF files, for real: set up from the packages of this
// platform (release/office, built by `node office/build.mjs`), then doc2md.py tested with it.
//   node test/office.e2e.mjs
// Nothing outside a temporary folder is touched and nothing is fetched from the network.
import assert from "node:assert/strict"
import { execFileSync } from "node:child_process"
import fs from "node:fs"
import os from "node:os"
import path from "node:path"
import { fileURLToPath } from "node:url"

const root = path.dirname(path.dirname(fileURLToPath(import.meta.url)))
process.env.OPENCODE4BRAIN_OFFICE = "off"
execFileSync("node", ["build.mjs"], { cwd: root, stdio: "ignore" })
const { office } = await import("../dist/server.js")
const source = path.join(root, "release", "office")
const key = office.platform()
if (!key || !fs.existsSync(path.join(source, office.packages.libs.files[key].name))) {
  console.log("skipped: no packages for this platform in release/office (node office/build.mjs)")
  process.exit(0)
}

const tmp = fs.mkdtempSync(path.join(os.tmpdir(), "office-e2e-"))
const envDir = path.join(tmp, "config", "opencode", "python-env")
try {
  // 1. From nothing: Python and libraries, checked against the checksums the plugin carries.
  let started = Date.now()
  const first = await office.ensure({ envDir, source })
  assert.deepEqual(first, { state: "ready", changed: true, versions: { python: office.packages.python.version, libs: office.packages.libs.version } }, JSON.stringify(first))
  const python = office.interpreter(envDir)
  const about = execFileSync(python, ["-c", "import sys, markitdown, docx, openpyxl, pptx, pypdf, pdfplumber, reportlab, extract_msg, striprtf, pandas; print(sys.version.split()[0], sys.prefix)"], { encoding: "utf8" }).trim()
  assert.ok(about.endsWith(path.join(envDir, "venv")) || about.includes(fs.realpathSync(envDir)), about)
  assert.deepEqual(JSON.parse(fs.readFileSync(path.join(envDir, "versions.json"), "utf8")), first.versions)
  assert.equal(JSON.parse(fs.readFileSync(path.join(envDir, "status.json"), "utf8")).state, "ready")
  for (const left of ["downloads", "libs.new", ".lock"]) assert.ok(!fs.existsSync(path.join(envDir, left)), left + " is left")
  const size = Number(execFileSync("du", ["-sk", envDir], { encoding: "utf8" }).split(/\s/)[0]) / 1024
  console.log(`ok 1 - set up from the packages in ${((Date.now() - started) / 1000).toFixed(0)} s: Python ${about.split(" ")[0]}, ${size.toFixed(0)} MB`)

  // 2. A second start does nothing.
  assert.deepEqual(await office.ensure({ envDir, source: path.join(tmp, "nowhere") }), { state: "ready", changed: false, versions: first.versions })
  console.log("ok 2 - an environment that is there is left alone")

  // 3. Newer libraries only: one file is fetched, Python stays as it is.
  const newer = JSON.parse(JSON.stringify(office.packages))
  newer.libs.version = "99.0.0"
  const fetched = []
  const fetchImpl = async (url) => {
    fetched.push(url)
    return new Response(fs.readFileSync(path.join(source, path.basename(url))))
  }
  const marker = path.join(envDir, "python", "OFFICE-PYTHON.txt")
  const before = fs.statSync(marker).mtimeMs
  started = Date.now()
  const second = await office.ensure({ packages: newer, envDir, source: "https://pakete.example/office", fetchImpl })
  assert.deepEqual(second.versions, { python: office.packages.python.version, libs: "99.0.0" }, JSON.stringify(second))
  assert.deepEqual(fetched, ["https://pakete.example/office/" + office.packages.libs.files[key].name])
  assert.equal(fs.statSync(marker).mtimeMs, before, "Python was unpacked again")
  execFileSync(python, ["-c", "import markitdown"])
  console.log(`ok 3 - newer libraries: only that package is fetched and installed (${((Date.now() - started) / 1000).toFixed(0)} s)`)

  // 4. The helper of the skill, with the environment that was just set up.
  const config = path.join(tmp, "config", "opencode")
  office.installSkill({ root: path.join(root, "dist"), config, envDir })
  const skill = fs.readFileSync(path.join(config, "skills", "office-files", "SKILL.md"), "utf8")
  assert.ok(skill.includes(python), "the skill does not name the interpreter")
  execFileSync(python, ["-m", "unittest", "-q", "test/test_doc2md.py"], { cwd: root, stdio: ["ignore", "inherit", "inherit"] })
  console.log("ok 4 - doc2md.py: formats, reuse, tidying, fallback folder, Git note, wiki versions, Outlook")

  // 5. New documents from Markdown, with the same environment (needs typst and resvg_py: libs 1.1.0).
  execFileSync(python, ["-m", "unittest", "-q", "test/test_mkdoc.py"], { cwd: root, stdio: ["ignore", "inherit", "inherit"] })
  console.log("ok 5 - mkdoc.py: the blocks, Word, PowerPoint and PDF, themes, errors and warnings")
} finally {
  fs.rmSync(tmp, { recursive: true, force: true })
}
