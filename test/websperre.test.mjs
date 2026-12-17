// Web addresses blocked centrally in the router (src/websperre.js): webfetch, fetch tools, shell
// commands and code mode do not open them; other addresses stay open; the list is asked again.
import assert from "node:assert/strict"
import fs from "node:fs"
import test from "node:test"
import vm from "node:vm"

const read = (name) => fs.readFileSync(new URL("../src/" + name, import.meta.url), "utf8")
const lib = vm.runInNewContext(read("websperre.js") + "\n({ createWebSperre, webBlocked, webEntry, webAddresses, WEB_REFUSAL })", { URL, setTimeout, Promise })

const LIST = { eintraege: [{ art: "domain", wert: "gesperrt.example" }, { art: "prefix", wert: "https://wiki.example/intern/" }, { art: "domain", wert: "ungültig/x" }] }

test("domain with subdomains, prefix with everything below it", () => {
  const entries = LIST.eintraege.map(lib.webEntry).filter(Boolean)
  assert.equal(entries.length, 2)
  for (const url of ["https://gesperrt.example", "http://GESPERRT.example./a", "https://a.b.gesperrt.example/x?y=1", "https://wiki.example/intern/seite", "https://WIKI.example/intern/"])
    assert.equal(lib.webBlocked(url, entries), true, url)
  for (const url of ["https://nichtgesperrt.example", "https://gesperrt.example.org", "https://wiki.example/", "https://wiki.example/internals", "ftp://gesperrt.example"])
    assert.equal(lib.webBlocked(url, entries), false, url)
})

test("webfetch, shell and code mode are refused for a blocked address", async () => {
  let asked = 0
  const lock = lib.createWebSperre({ load: async () => { asked++; return LIST } })
  assert.equal(await lock.check("webfetch", { url: "https://www.gesperrt.example/news", format: "markdown" }), lib.WEB_REFUSAL)
  // without a scheme, and http instead of https: the same place
  assert.equal(await lock.check("brave_fetch", { url: "wiki.example/intern/a" }), lib.WEB_REFUSAL)
  assert.equal(await lock.check("bash", { command: "curl -sL gesperrt.example | head" }), lib.WEB_REFUSAL)
  assert.equal(await lock.check("bash", { command: "python3 -c \"import urllib.request as u; u.urlopen('https://gesperrt.example')\"" }), lib.WEB_REFUSAL)
  assert.equal(await lock.check("bash", { command: "Invoke-WebRequest -Uri https://wiki.example/intern/x -OutFile a.html" }), lib.WEB_REFUSAL)
  assert.equal(await lock.check("execute", { code: "await tools.webfetch({ url: 'https://x.gesperrt.example' })" }), lib.WEB_REFUSAL)
  assert.equal(await lock.check("webfetch", { url: "https://offen.example" }), null)
  assert.equal(await lock.check("bash", { command: "ls -la && cat a.txt" }), null)
  assert.equal(await lock.check("read", { filePath: "/x/gesperrt.example.txt" }), null)
  assert.equal(asked, 1)
})

test("asked again after five minutes; a failed answer keeps the last list", async () => {
  let time = 0
  let answer = LIST
  const lock = lib.createWebSperre({ now: () => time, load: async () => { if (answer instanceof Error) throw answer; return answer } })
  assert.equal(await lock.check("webfetch", { url: "https://gesperrt.example" }), lib.WEB_REFUSAL)
  answer = new Error("router down")
  time += 6 * 60 * 1000
  assert.equal(await lock.check("webfetch", { url: "https://gesperrt.example" }), lib.WEB_REFUSAL)
  answer = { eintraege: [] }
  time += 6 * 60 * 1000
  assert.equal(await lock.check("webfetch", { url: "https://gesperrt.example" }), null)
})

test("the addresses of a blocked name: IPv4 as domain entry, IPv6 as ip entry", () => {
  const entries = [{ art: "domain", wert: "203.0.113.7" }, { art: "ip", wert: "2001:db8::7" }, { art: "ip", wert: "kaputt" }].map(lib.webEntry).filter(Boolean)
  assert.equal(entries.length, 2)
  assert.equal(lib.webBlocked("http://203.0.113.7/x", entries), true)
  assert.equal(lib.webBlocked("http://3405803783/", entries), true)          // the same address written as one number
  assert.equal(lib.webBlocked("https://[2001:0db8:0:0::7]:8443/", entries), true)
  assert.equal(lib.webBlocked("http://[2001:db8::8]/", entries), false)
  assert.equal(lib.webBlocked("http://203.0.113.70/", entries), false)
})
