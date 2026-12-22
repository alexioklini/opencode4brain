import assert from "node:assert/strict"
import fs from "node:fs"
import test from "node:test"

const app = fs.readFileSync(new URL("../setup/ui/app.js", import.meta.url), "utf8")
const office = fs.readFileSync(new URL("../src/office.js", import.meta.url), "utf8")

test("the window is covered while the Python environment is set up, also after an update (Bank, 22.12.2026)", () => {
  assert.match(app, /function render\(\) \{[\s\S]{0,200}pyGate\(s\);/)
  assert.match(app, /py\.state === 'installing' \|\| \(py\.state === 'failed' && !pyGate\.without\)/)
  assert.match(app, /Brain Agent wird eingerichtet/)
})

test("the plugin says »installing« at once, before opencode counts it as loaded", () => {
  const start = office.slice(office.indexOf("function officeStart("))
  assert.ok(start.indexOf('state: "installing"') > 0 && start.indexOf('state: "installing"') < start.indexOf("return officeEnsure("))
})
