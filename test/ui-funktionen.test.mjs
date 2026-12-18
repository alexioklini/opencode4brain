// The window's scripts are plain scripts sharing one global scope: a second top-level function of the
// same name silently replaces the first (Beta 203: a new `matches` broke the chat list).
import { test } from "node:test"
import assert from "node:assert/strict"
import { readFileSync, readdirSync } from "node:fs"

test("no top-level function is declared twice across setup/ui", () => {
  const seen = new Map()
  for (const file of readdirSync(new URL("../setup/ui/", import.meta.url)).filter((f) => f.endsWith(".js") && f !== "pii-core.js")) {
    const text = readFileSync(new URL("../setup/ui/" + file, import.meta.url), "utf8")
    for (const m of text.matchAll(/^function ([A-Za-z0-9_$]+)\s*\(/gm)) {
      assert.ok(!seen.has(m[1]), `${m[1]} in ${file} and ${seen.get(m[1])}`)
      seen.set(m[1], file)
    }
  }
})
