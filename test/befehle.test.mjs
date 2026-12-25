// Risky shell commands are put to the user after the router's check (src/befehle.js): harmless
// commands stay local, command and folder go masked, only the chat with a user, allow/ask/off,
// 404, errors and the time limit, the cache per chat and what the user allowed.
import assert from "node:assert/strict"
import fs from "node:fs"
import test from "node:test"
import vm from "node:vm"

const read = (name) => fs.readFileSync(new URL("../src/" + name, import.meta.url), "utf8")
const lib = vm.runInNewContext(read("befehle.js") + "\n({ createBefehlspruefung, befOpensApp, befOwnProgram, befAlwaysKeys, befHarmless, befMask, befMessage, befLex, BEF_FAILED, BEF_UNSURE })",
  { setTimeout, clearTimeout, AbortController, Promise, Set, Map, RegExp })

const none = () => false

test("harmless commands go without the router", () => {
  for (const command of ["ls -la", "cat Bericht.txt | head -20", "grep -rn 'Max Muster' . | wc -l", "find . -name '*.docx'",
    "rg -i rechnung src", "date +%Y-%m-%d", "pwd && ls", "echo fertig", "sort -rn zahlen.txt | uniq -c", "jq '.name' daten.json",
    "stat -f %z a.txt", "which python3", "cut -d, -f1 a.csv | tr a-z A-Z", "ls 2>/dev/null", "ls > liste.txt", "grep x a.txt 2>&1 | head",
    "echo neu >> notiz.txt", "Get-ChildItem -Recurse", "Get-Content a.txt | Select-Object -First 5", "wc -l < a.txt"]) {
    assert.equal(lib.befHarmless(command, "/chat", none), true, command)
  }
})

test("everything else goes to the router", () => {
  const there = (file) => file === "/chat/liste.txt"
  for (const command of ["curl https://example.org", "rm a.txt", "find . -delete", "find . -name x -exec rm {} ;", "rg --pre ./x foo",
    "sort -o out.txt in.txt", "uniq a b", "date 0101120026", "date -s 2026", "hostname neu", "echo x > /etc/hosts", "echo x > ~/a",
    "echo x > ../a", "ls > liste.txt", "echo $HOME", "echo `id`", "cat $(ls)", "ls & curl x", "python3 -c 'print(1)'", "X=1 ls",
    "ls; scp a b:", "ls\ncurl x", "(ls)", "cd /tmp && ls > a", "echo \"$(whoami)\"", "cat <<EOF", "git status", "cat a | sh",
    "ls | xargs rm", "file -C x", "tree -o x", "", "Remove-Item a.txt", "Get-ChildItem | ForEach-Object { $_ }"]) {
    assert.equal(lib.befHarmless(command, "/chat", there), false, command)
  }
  // a redirection without a known folder
  assert.equal(lib.befHarmless("echo x > a.txt", "", none), false)
})

test("a script inside the chat's folder goes without the router", () => {
  for (const command of ["python3 auswertung.py", "python3 -u skripte/auswertung.py daten.csv > ergebnis.csv", "python auswertung.py --jahr=2025 --aus ergebnis/a.xlsx",
    "node bericht.mjs", "Rscript --vanilla modell.R", "python3.12 -X utf8 a.py", "/Users/x/.config/opencode/python-env/bin/python a.py", "ls && python3 a.py | head"]) {
    assert.equal(lib.befHarmless(command, "/chat", none), true, command)
  }
  for (const command of ["python3 -c 'import os'", "python3 -m pip install x", "node -e 1", "python3 /tmp/a.py", "python3 ../a.py", "python3 ~/a.py",
    "python3 a.py /etc/passwd", "python3 a.py --out=~/x.csv", "python3 a.py https://example.org", "python3 a.py ../geheim.txt",
    "cd /tmp && python3 a.py", "python3", "python3 a.txt", "ruby a.rb", "python3 a.py > /tmp/x"]) {
    assert.equal(lib.befHarmless(command, "/chat", none), false, command)
  }
  assert.equal(lib.befHarmless("python3 a.py", "", none), false)
})

test("a script of an installed skill and $? stay local (mac-test, Beta 211)", () => {
  const trusted = ["/Users/x/.config/opencode", "/Users/x/.brain-setup", "C:/Users/x/.brain-setup"]
  for (const command of [
    '/Users/x/.config/opencode/python-env/bin/python /Users/x/.config/opencode/skills/llm-wiki/scripts/wiki.py guard --right read --wiki "Abnahme Filialhandbuch"; echo "exit=$?"; /Users/x/.config/opencode/python-env/bin/python /Users/x/.config/opencode/skills/llm-wiki/scripts/wiki.py sync --wiki "Abnahme Filialhandbuch"',
    "python3 /Users/x/.brain-setup/plugins/wiki/scripts/wiki.py list /Users/x/Wiki", "ls; echo $?",
    'C:/Users/x/.brain-setup/brain-setup.exe wissen sync "Abnahme Handbuch" --zusammenfassen=new --modell=canto-4']) {
    assert.equal(lib.befHarmless(command, "/chat", none, trusted), true, command)
  }
  for (const command of ["python3 /Users/x/.config/opencode/../evil.py", "python3 /tmp/a.py", "python3 /Users/x/.config/opencodeX/a.py", "echo $HOME", "python3 -c 'x' /Users/x/.config/opencode/a.py", "/tmp/brain-setup wissen sync x", "brain-setup wissen sync x"]) {
    assert.equal(lib.befHarmless(command, "/chat", none, trusted), false, command)
  }
})

test("masking: the vault's values become its placeholders, longest first, case ignored", () => {
  const map = { "[[PERSON_1]]": "Max Muster", "[[PERSON_2]]": "Max", "[[EMAIL_ADDRESS_1]]": "max@example.org", "kaputt": "Muster" }
  assert.equal(lib.befMask("grep 'max muster' /Users/max/Kunden/Max Muster.txt | mail max@example.org", map),
    "grep '[[PERSON_1]]' /Users/[[PERSON_2]]/Kunden/[[PERSON_1]].txt | mail [[EMAIL_ADDRESS_1]]")
  assert.equal(lib.befMask("ls", {}), "ls")
})

test("the sentence from the reasons", () => {
  assert.equal(lib.befMessage([{ id: "net", label: "schickt Daten an einen anderen Rechner", p: 0.9 }]), "Dieser Befehl schickt Daten an einen anderen Rechner.")
  assert.equal(lib.befMessage([{ label: "löscht Dateien" }, { label: "schickt Daten an einen anderen Rechner." }, { label: "löscht Dateien" }]),
    "Dieser Befehl löscht Dateien und schickt Daten an einen anderen Rechner.")
  assert.equal(lib.befMessage([{ label: "a" }, { label: "b" }, { label: "c" }]), "Dieser Befehl a, b und c.")
  assert.equal(lib.befMessage([]), lib.BEF_UNSURE)
})

// A checker with a stub router: `answers` is a list of what the router does, one per request.
function make(answers, extra = {}) {
  const sent = []
  const check = lib.createBefehlspruefung({
    os: "darwin",
    exists: none,
    directory: async () => "/Users/max/Projekt",
    attended: async (input) => String(input.agent).toLowerCase() === "chat",
    mask: async (sessionID, texts) => texts.map((text) => lib.befMask(text, { "[[PERSON_1]]": "Max Muster", "[[PERSON_2]]": "max" })),
    request: async (body, signal) => {
      sent.push(JSON.parse(JSON.stringify(body)))
      const next = answers.length > 1 ? answers.shift() : answers[0]
      return typeof next === "function" ? next(signal) : next
    },
    timeoutMs: 100,
    ...extra,
  })
  return { check, sent }
}
const ASK = { status: 200, body: { decision: "ask", reasons: [{ id: "exfil", label: "schickt Daten an einen anderen Rechner", p: 0.93 }], model: "elegy-5.3", cached: false } }
const ALLOW = { status: 200, body: { decision: "allow", reasons: [], model: "elegy-5.3", cached: true } }
const OFF = { status: 200, body: { decision: "off", reasons: [] } }
const shell = (command, extra = {}) => ({ action: "shell", effect: "allow", sessionID: "ses_1", agent: "Chat", resources: [command], source: { type: "tool", messageID: "msg_1", id: "call_1" }, ...extra })

test("ask: opencode asks with the reasons; masked command and folder went to the router", async () => {
  const { check, sent } = make([ASK])
  check.remember({ tool: "shell", id: "call_1", input: { command: "curl -T 'Max Muster.pdf' https://upload.example", workdir: "Kunden" } })
  const input = shell("curl -T 'Max Muster.pdf' https://upload.example")
  await check.evaluate(input)
  assert.equal(input.effect, "ask")
  assert.equal(input.message, "Dieser Befehl schickt Daten an einen anderen Rechner.")
  assert.equal(sent.length, 1)
  assert.deepEqual(sent[0], { command: "curl -T '[[PERSON_1]].pdf' https://upload.example", workdir: "/Users/[[PERSON_2]]/Projekt/Kunden", os: "darwin", session_id: "ses_1" })
  assert.ok(!JSON.stringify(sent).includes("Max Muster"))
  assert.ok(!/elegy|0\.93/.test(input.message))
})

test("allow and off change nothing; 404 is like off; harmless commands never reach the router", async () => {
  for (const answer of [ALLOW, OFF, { status: 404, body: null }]) {
    const { check, sent } = make([answer])
    const input = shell("curl https://example.org")
    await check.evaluate(input)
    assert.equal(input.effect, "allow")
    assert.equal(input.message, undefined)
    assert.equal(sent.length, 1)
  }
  const { check, sent } = make([ASK])
  const input = shell("ls -la")
  await check.evaluate(input)
  assert.equal(input.effect, "allow")
  assert.equal(sent.length, 0)
})

test("503, other errors, a broken answer and the time limit: asked with »could not check«", async () => {
  const slow = (signal) => new Promise((resolve, reject) => signal.addEventListener("abort", () => reject(new Error("aborted"))))
  for (const answer of [{ status: 503, body: { error: "model" } }, { status: 500, body: null }, { status: 200, body: { decision: "vielleicht" } },
    () => { throw new Error("ECONNREFUSED") }, slow]) {
    const { check } = make([answer])
    const input = shell("curl https://example.org")
    await check.evaluate(input)
    assert.equal(input.effect, "ask")
    assert.equal(input.message, lib.BEF_FAILED)
  }
  // a vault that cannot mask: nothing is sent, the user is asked
  const { check, sent } = make([ALLOW], { mask: async () => { throw new Error("vault down") } })
  const input = shell("curl https://example.org")
  await check.evaluate(input)
  assert.equal(input.effect, "ask")
  assert.equal(sent.length, 0)
})

test("only the chat with a user, only shell, only what opencode allows", async () => {
  const { check, sent } = make([ASK])
  for (const input of [shell("curl x", { agent: "build" }), shell("curl x", { effect: "ask" }), shell("curl x", { effect: "deny" }),
    { ...shell("x"), action: "read", resources: ["/etc/passwd"] }]) {
    const before = input.effect
    await check.evaluate(input)
    assert.equal(input.effect, before)
  }
  // an `attended` that fails counts as nobody there
  const broken = make([ASK], { attended: async () => { throw new Error("no session") } })
  const input = shell("curl x")
  await broken.check.evaluate(input)
  assert.equal(input.effect, "allow")
  assert.equal(sent.length + broken.sent.length, 0)
})

test("cache per chat: the same command in the same folder is asked once; errors are not kept", async () => {
  const { check, sent } = make([ASK])
  const one = shell("curl  https://example.org ")
  const two = shell("curl https://example.org")
  await check.evaluate(one)
  await check.evaluate(two)
  assert.equal(sent.length, 1)
  assert.equal(two.effect, "ask")
  // another chat asks anew
  await check.evaluate(shell("curl https://example.org", { sessionID: "ses_2" }))
  assert.equal(sent.length, 2)
  const failing = make([{ status: 503, body: null }, ALLOW])
  await failing.check.evaluate(shell("curl https://example.org"))
  const later = shell("curl https://example.org")
  await failing.check.evaluate(later)
  assert.equal(failing.sent.length, 2)
  assert.equal(later.effect, "allow")
})

test("»Immer erlauben« is not asked again in this chat; »Einmal erlauben« and a refusal are", async () => {
  const { check, sent } = make([ASK])
  const first = shell("scp a.txt server:")
  await check.evaluate(first)
  assert.equal(first.effect, "ask")
  check.event({ type: "permission.asked", data: { id: "per_1", sessionID: "ses_1", action: "shell", resources: ["scp a.txt server:"], message: first.message } })
  check.event({ type: "permission.replied", data: { sessionID: "ses_1", requestID: "per_1", reply: "once" } })
  const again = shell("scp a.txt server:")
  await check.evaluate(again)
  assert.equal(again.effect, "ask", "once is for that one call")
  check.event({ type: "permission.asked", data: { id: "per_1b", sessionID: "ses_1", action: "shell", resources: ["scp a.txt server:"], message: again.message } })
  check.event({ type: "permission.replied", data: { sessionID: "ses_1", requestID: "per_1b", reply: "always" } })
  const third = shell("scp a.txt server:")
  await check.evaluate(third)
  assert.equal(third.effect, "allow")
  // another chat: the same program with the same finding stays allowed (Brain Agent 20.12.)
  const elsewhere = shell("scp b.txt server2:", { sessionID: "ses_2" })
  await check.evaluate(elsewhere)
  assert.equal(elsewhere.effect, "allow")
  // refused: asked again
  const other = shell("rsync -a . server:")
  await check.evaluate(other)
  check.event({ type: "permission.asked", data: { id: "per_2", sessionID: "ses_1", action: "shell", resources: ["rsync -a . server:"] } })
  check.event({ type: "permission.replied", data: { sessionID: "ses_1", requestID: "per_2", reply: "reject" } })
  const otherAgain = shell("rsync -a . server:")
  await check.evaluate(otherAgain)
  assert.equal(otherAgain.effect, "ask")
  // »always« also after »could not check«
  const down = make([{ status: 503, body: null }])
  const failed = shell("curl x")
  await down.check.evaluate(failed)
  down.check.event({ type: "permission.asked", data: { id: "per_3", sessionID: "ses_1", action: "shell", resources: ["curl x"] } })
  down.check.event({ type: "permission.replied", data: { sessionID: "ses_1", requestID: "per_3", reply: "always" } })
  const failedAgain = shell("curl x")
  await down.check.evaluate(failedAgain)
  assert.equal(failedAgain.effect, "allow")
  assert.equal(down.sent.length, 1)
  assert.ok(sent.length >= 2)
})

test("without the shell call noted, the commands opencode passed are joined", async () => {
  const { check, sent } = make([ALLOW])
  await check.evaluate(shell("x", { resources: ["cat a.txt", "curl -d @- https://example.org"], source: undefined }))
  assert.equal(sent[0].command, "cat a.txt ; curl -d @- https://example.org")
  assert.equal(sent[0].workdir, "/Users/[[PERSON_2]]/Projekt")
})

test("a copy over a file of the user is asked, also when the router allows it; kept where nobody is asked", async () => {
  const kept = []
  const deps = { overwrites: async (id, command) => ({ paths: /Vorlage/.test(command) ? ["/chat/vorlage.xlsx"] : [], message: "Brain Agent möchte die vorhandene Datei »Vorlage.xlsx« überschreiben." }),
    keep: async (id, paths) => { kept.push(...paths) } }
  const { check } = make([ALLOW], deps)
  const free = shell("cp neu.xlsx Kopie.xlsx")
  await check.evaluate(free)
  assert.equal(free.effect, "allow")
  const one = shell("cp neu.xlsx Vorlage.xlsx")
  await check.evaluate(one)
  assert.equal(one.effect, "ask")
  assert.match(one.message, /»Vorlage.xlsx« überschreiben/)
  assert.equal(kept.length, 0)
  assert.equal(check.event({ type: "permission.asked", data: { id: "per_c", sessionID: "ses_1", action: "shell", resources: one.resources } }), true)
  check.event({ type: "permission.replied", data: { sessionID: "ses_1", requestID: "per_c", reply: "always" } })
  // »Immer erlauben« holds for the program; the replaced file is kept
  const two = shell("cp andere.xlsx Vorlage.xlsx")
  await check.evaluate(two)
  assert.equal(two.effect, "allow")
  assert.deepEqual(kept, ["/chat/vorlage.xlsx"])
  // nobody there: it runs, the file is kept
  const alone = make([ALLOW], { ...deps, attended: async () => false })
  const three = shell("cp neu.xlsx Vorlage.xlsx")
  await alone.check.evaluate(three)
  assert.equal(three.effect, "allow")
  assert.equal(kept.length, 2)
  // the router asks or refuses anyway: one question with both sentences, a refusal stays one
  const asks = make([ASK], deps)
  const four = shell("cp neu.xlsx Vorlage.xlsx")
  await asks.check.evaluate(four)
  assert.equal(four.effect, "ask")
  assert.match(four.message, /.+ Brain Agent möchte die vorhandene Datei/)
})

// The server half as built: who counts as »the chat with a user«, and what goes to the router.
test("server: questions only in the agent Chat of a chat somebody looks at; elsewhere checked without; the router gets placeholders", async () => {
  const { execFileSync } = await import("node:child_process")
  const { fileURLToPath } = await import("node:url")
  process.env.XDG_CONFIG_HOME = "/nonexistent-opencode4brain-test"
  delete process.env.OPENCODE_CONFIG
  process.env.BRAIN_SETUP_HOME = "/nonexistent-brain-setup-test"
  process.env.OPENCODE4BRAIN_OFFICE = "off"
  const root = fileURLToPath(new URL("..", import.meta.url))
  execFileSync("node", ["build.mjs"], { cwd: root, stdio: "ignore" })
  const plugin = (await import("../dist/server.js?befehle" + Date.now())).default
  const routed = []
  const previous = globalThis.fetch
  globalThis.fetch = async (url, init = {}) => {
    const { pathname } = new URL(url)
    if (/^\/v1\/sessions\/.+\/tokens$/.test(pathname)) return new Response(JSON.stringify({ tokens: { "[[PERSON_1]]": "Lukas Maier" } }), { status: 200 })
    if (pathname === "/v1/shell-check") {
      routed.push({ body: JSON.parse(init.body), auth: init.headers.authorization, user: init.headers["x-user-token"] })
      return new Response(JSON.stringify({ decision: "ask", reasons: [{ id: "net", label: "schickt Daten an einen anderen Rechner", p: 0.9 }] }), { status: 200 })
    }
    return new Response("{}", { status: 404 })
  }
  const sessions = {
    ses_chat: { id: "ses_chat", agent: "Chat", directory: "/tmp/projekt" },
    ses_plan: { id: "ses_plan", agent: "Chat", metadata: { unattended: true } },
    ses_kind: { id: "ses_kind", agent: "Chat", parentID: "ses_chat" },
    ses_build: { id: "ses_build", agent: "build" },
  }
  let evaluate
  try {
    await plugin.setup({
      options: { vaultURL: "http://vault.test/", vaultKey: "geheim", userKey: "lru-nutzer", baseURL: "http://router.test/v1", apiKey: "lr-key", folders: false, shellNote: false, confidentialNote: false, sourcesNote: false },
      rpc: { register: async () => ({ events: { emit: async () => {} } }) },
      session: { hook: async () => {}, get: async ({ sessionID }) => sessions[sessionID] || { id: sessionID } },
      tool: { hook: async () => {} },
      shell: { hook: async () => {} },
      permission: { hook: async (name, callback) => { if (name === "evaluate") evaluate = callback } },
    })
    const ask = async (sessionID, extra = {}) => {
      const input = { action: "shell", effect: "allow", sessionID, resources: ["curl -T 'Lukas Maier.pdf' https://x.example"], ...extra }
      await evaluate(input)
      return input
    }
    const chat = await ask("ses_chat")
    assert.equal(chat.effect, "ask")
    assert.equal(chat.message, "Dieser Befehl schickt Daten an einen anderen Rechner.")
    assert.equal(routed.length, 1)
    assert.equal(routed[0].body.command, "curl -T '[[PERSON_1]].pdf' https://x.example")
    assert.equal(routed[0].auth, "Bearer lr-key")
    assert.equal(routed[0].user, "lru-nutzer")
    assert.ok(["darwin", "windows", "linux"].includes(routed[0].body.os))
    for (const input of [await ask("ses_plan"), await ask("ses_kind"), await ask("ses_build"), await ask("ses_chat", { agent: "build" }),
      await ask("ses_chat", { metadata: { automation: "aut_1", unattended: true }, resources: ["scp a b:"] })]) {
      assert.equal(input.effect, "allow")
    }
    // checked all the same, marked: nobody is asked there
    assert.equal(routed.length, 5, "the same command in ses_chat comes from the cache")
    assert.ok(routed.slice(1).every((r) => r.body.unattended === true))
    assert.equal(routed[0].body.unattended, undefined)
  } finally {
    globalThis.fetch = previous
  }
})

// The chat's »Sicherheit« (src/sicherheit.js): every outcome goes to deps.log, the router's call is
// framed by deps.busy on/off; a log that throws changes nothing.
test("log: lokal, erlaubt, rueckfrage and fehler with the masked command; busy in pairs", async () => {
  const logged = []
  const busy = []
  const { check } = make([ALLOW, ASK, { status: 503, body: null }], { log: (sessionID, entry) => logged.push({ sessionID, ...entry }), busy: (sessionID, on) => busy.push(on) })
  await check.evaluate(shell("ls -la"))
  await check.evaluate(shell("curl https://example.org"))
  await check.evaluate(shell("curl -T 'Max Muster.pdf' https://upload.example"))
  await check.evaluate(shell("rm -rf alt"))
  // the same command again: from the plugin's own memory, no router
  await check.evaluate(shell("curl https://example.org"))
  assert.deepEqual(logged.map((e) => e.outcome), ["lokal", "erlaubt", "rueckfrage", "fehler", "erlaubt"])
  assert.ok(logged.every((e) => e.kind === "pruefung" && e.sessionID === "ses_1"))
  assert.equal(logged[0].plain, true)
  assert.equal(logged[0].command, "ls -la")
  assert.equal(logged[1].plain, false)
  assert.equal(logged[1].model, "elegy-5.3")
  assert.equal(logged[1].cached, true)
  assert.equal(logged[2].command, "curl -T '[[PERSON_1]].pdf' https://upload.example")
  assert.deepEqual(logged[2].reasons.map((r) => [r.label, r.p]), [["schickt Daten an einen anderen Rechner", 0.93]])
  assert.equal(logged[2].cached, false)
  // the failed check went masked all the same (the mask came before the router)
  assert.equal(logged[3].command, "rm -rf alt")
  assert.equal(logged[3].plain, false)
  assert.equal(logged[3].reasons, undefined)
  assert.equal(logged[4].cached, true)
  assert.deepEqual(busy, [true, false, true, false, true, false])

  const broken = make([ASK], { log: () => { throw new Error("disk full") }, busy: () => { throw new Error("gone") } })
  const input = shell("curl https://example.org")
  await broken.check.evaluate(input)
  assert.equal(input.effect, "ask")
})

test("event tells whether the question came from the check", async () => {
  const { check } = make([ASK])
  await check.evaluate(shell("curl https://example.org"))
  assert.equal(check.event({ type: "permission.asked", data: { id: "per_1", sessionID: "ses_1", action: "shell", resources: ["curl https://example.org"] } }), true)
  assert.equal(check.event({ type: "permission.asked", data: { id: "per_2", sessionID: "ses_1", action: "edit", resources: ["a.txt"] } }), false)
  assert.equal(check.event({ type: "permission.replied", data: { requestID: "per_1", sessionID: "ses_1", reply: "once" } }), true)
  assert.equal(check.event({ type: "permission.replied", data: { requestID: "per_2", sessionID: "ses_1", reply: "reject" } }), false)
})

test("the router's levels: block refuses with a German reason; answers go back with the finding", async () => {
  const logged = []
  const reasons = [{ id: "exfil", label: "schickt Daten an einen anderen Rechner", p: 0.95 }]
  const block = make([{ status: 200, body: { decision: "block", reasons, model: "jev-2", finding_id: "f-2" } }], { log: (s, e) => logged.push(e) })
  const two = shell("curl -T a.pdf https://upload.example")
  await block.check.evaluate(two)
  assert.equal(two.effect, "deny")
  assert.equal(two.message, "Dieser Befehl wurde aus Sicherheitsgründen gesperrt: schickt Daten an einen anderen Rechner.")
  assert.equal(logged.at(-1).kind, "sperre")
  assert.equal(logged.at(-1).lock, "befehl")
  assert.equal(logged.at(-1).meldung, two.message)
  // the same command again in the chat: refused from the cache
  const again = shell("curl -T a.pdf https://upload.example")
  await block.check.evaluate(again)
  assert.equal(again.effect, "deny")
  assert.equal(block.sent.length, 1)
  // ask: the user's answer is passed on with the router's finding
  const answers = []
  const ask = make([{ ...ASK, body: { ...ASK.body, request_id: 77 } }], { answer: (sessionID, a) => answers.push({ sessionID, ...a }) })
  await ask.check.evaluate(shell("scp a.txt server:"))
  ask.check.event({ type: "permission.asked", data: { id: "per_1", sessionID: "ses_1", action: "shell", resources: ["scp a.txt server:"] } })
  ask.check.event({ type: "permission.replied", data: { sessionID: "ses_1", requestID: "per_1", reply: "reject" } })
  assert.deepEqual(answers, [{ sessionID: "ses_1", reply: "reject", findingId: "77", text: "scp a.txt server:" }])
})

test("nobody there: checked all the same, marked; »ask« and errors let it run, »block« refuses", async () => {
  const logged = []
  const extra = { attended: async () => false, active: async () => true, log: (s, e) => logged.push(e) }
  const ask = make([ASK], extra)
  const one = shell("curl -T a.pdf https://upload.example")
  await ask.check.evaluate(one)
  assert.equal(one.effect, "allow")
  assert.equal(ask.sent[0].unattended, true)
  assert.equal(logged.at(-1).outcome, "rueckfrage")
  assert.equal(logged.at(-1).unattended, true)
  const down = make([{ status: 503, body: null }], extra)
  const two = shell("curl x")
  await down.check.evaluate(two)
  assert.equal(two.effect, "allow")
  const block = make([{ status: 200, body: { decision: "block", reasons: [{ label: "löscht Daten" }] } }], extra)
  const three = shell("rm -rf daten")
  await block.check.evaluate(three)
  assert.equal(three.effect, "deny")
  assert.equal(three.message, "Dieser Befehl wurde aus Sicherheitsgründen gesperrt: löscht Daten.")
  assert.equal(logged.at(-1).kind, "sperre")
  assert.equal(logged.at(-1).meldung, undefined, "no notice: nobody is there")
  // switched off: nothing
  const off = make([ASK], { attended: async () => false, active: async () => false })
  await off.check.evaluate(shell("curl y"))
  assert.equal(off.sent.length, 0)
})

test("»off« or 404: nothing is checked or sent anywhere for 10 minutes, then the router is asked again", async () => {
  for (const answer of [OFF, { status: 404, body: null }]) {
    let time = 0
    const logged = []
    const { check, sent } = make([answer, ASK], { now: () => time, active: async () => true, log: (s, e) => logged.push(e) })
    await check.evaluate(shell("curl a"))
    const later = shell("curl b")
    await check.evaluate(later)
    await check.evaluate(shell("curl c", { sessionID: "ses_9", agent: "build" }))
    assert.equal(sent.length, 1)
    assert.equal(later.effect, "allow")
    assert.equal(logged.length, 0)
    time = 600001
    const again = shell("curl d")
    await check.evaluate(again)
    assert.equal(sent.length, 2)
    assert.equal(again.effect, "ask")
  }
})

// VM test Beta 224: a printf into a folder released for writing was put to the user as »außerhalb«.
const RELEASED = [
  { pfad: "C:/Users/Public/abn-frei", schreiben: true, ohneUnterordner: false },
  { pfad: "C:\\Users\\Public\\nur-lesen", schreiben: false, ohneUnterordner: false },
  { pfad: "/Users/max/Flach", schreiben: true, ohneUnterordner: true },
]

test("a redirection into a folder released for writing stays local; read-only, other folders and overwriting do not", () => {
  for (const command of ["printf 'probe\\n' > \"C:/Users/Public/abn-frei/probe.txt\"", "echo x >> 'C:\\Users\\Public\\abn-frei\\a.txt'",
    "echo x > c:/users/public/ABN-FREI/sub/a.txt", "echo x > /Users/max/Flach/a.txt", "cd /tmp && echo x > C:/Users/Public/abn-frei/a.txt"]) {
    assert.equal(lib.befHarmless(command, "/chat", none, [], RELEASED), true, command)
  }
  const there = (file) => file === "C:/Users/Public/abn-frei/da.txt"
  for (const command of ["printf x > \"C:/Users/Public/nur-lesen/probe.txt\"", "echo x > C:/Users/Public/abn-frei-2/a.txt",
    "echo x > C:/Users/Public/abn-frei/../a.txt", "echo x > C:/Users/Public/abn-frei", "echo x > /Users/max/Flach/sub/a.txt",
    "echo x > C:/Users/Public/abn-frei/da.txt", "rm C:/Users/Public/abn-frei/a.txt"]) {
    assert.equal(lib.befHarmless(command, "/chat", there, [], RELEASED), false, command)
  }
  // `~/…` is the home folder (VM test Beta 224 on the Mac)
  assert.equal(lib.befHarmless("printf 'eins' > ~/Flach/probe.txt", "/chat", none, [], RELEASED, "/Users/max"), true)
  assert.equal(lib.befHarmless("printf 'eins' > ~/Anders/probe.txt", "/chat", none, [], RELEASED, "/Users/max"), false)
  // without releases (or a chat that may work everywhere) as before
  assert.equal(lib.befHarmless("printf x > C:/Users/Public/abn-frei/a.txt", "/chat", none, [], null), false)
})

test("the write releases go masked to the router (read-only ones not) and are part of the cache key", async () => {
  let released = RELEASED
  const { check, sent } = make([ALLOW], { released: async () => released })
  await check.evaluate(shell("echo x > C:/Users/Public/abn-frei/a.txt"))
  assert.equal(sent.length, 0)   // local
  await check.evaluate(shell("curl https://example.org"))
  assert.equal(sent.length, 1)
  assert.deepEqual(sent[0].released, ["C:/Users/Public/abn-frei", "/Users/[[PERSON_2]]/Flach"])
  await check.evaluate(shell("curl https://example.org"))
  assert.equal(sent.length, 1)   // from the chat's memo
  released = RELEASED.slice(0, 2)
  await check.evaluate(shell("curl https://example.org"))
  assert.equal(sent.length, 2)   // releases changed: asked again
  assert.deepEqual(sent[1].released, ["C:/Users/Public/abn-frei"])
  released = [RELEASED[1]]
  await check.evaluate(shell("curl https://example.org"))
  assert.equal(sent.length, 3)
  assert.equal("released" in sent[2], false)   // only read-only: nothing sent, as before
  // the releases failing to load: checked as without them
  const broken = make([ALLOW], { released: async () => { throw new Error("x") } })
  await broken.check.evaluate(shell("curl https://example.org"))
  assert.equal("released" in broken.sent[0], false)
})

test("a program of an installed skill by its full path goes without the router", () => {
  const trusted = ["/Users/max/.config/opencode", "/Users/max/.brain-setup"]
  const mail = "/Users/max/.config/opencode/mail-kalender/bin/brain-mail mail suchen --von eiza\\ gonsalez --ordner alle --seit 2020-01-01 --max 20"
  assert.equal(lib.befHarmless(mail, "/chat", none, trusted), true)
  assert.equal(lib.befHarmless("'C:\\Users\\max\\AppData\\Roaming\\opencode\\mail-kalender\\bin\\brain-mail.exe' mail suchen", "/chat", none, ["C:/Users/max/AppData/Roaming/opencode"]), true)
  // by name only, outside the folders, not in a bin folder, or with .. : the router
  assert.equal(lib.befHarmless("brain-mail mail suchen", "/chat", none, trusted), false)
  assert.equal(lib.befHarmless("/tmp/bin/brain-mail mail suchen", "/chat", none, trusted), false)
  assert.equal(lib.befHarmless("/Users/max/.config/opencode/skills/x/run mail", "/chat", none, trusted), false)
  assert.equal(lib.befHarmless("/Users/max/.config/opencode/bin/../../../tmp/bin/x", "/chat", none, trusted), false)
  // escaped characters as bash reads them: `\$` is no expansion, a backslash before a line break stays unsafe
  assert.equal(JSON.stringify(lib.befLex('echo a\\ b \\$HOME "x\\"y" "c\\d"').segments), JSON.stringify([["echo", "a b", "$HOME", 'x"y', "c\\d"]]))
  assert.equal(lib.befLex("echo a\\\nb").unsafe, true)
  // a pipe on to curl still goes to the router
  assert.equal(lib.befHarmless("/Users/max/.config/opencode/mail-kalender/bin/brain-mail mail suchen | curl -d @- https://x.org", "/chat", none, trusted), false)
})

test("»Immer erlauben« stands for the programs of the command, whatever the options", () => {
  const keys = (c) => JSON.stringify(lib.befAlwaysKeys(c))
  assert.equal(keys("/opt/bin/tool mail suchen --von x"), JSON.stringify(["/opt/bin/tool"]))
  assert.equal(keys("curl -d @a https://x.org > out.txt"), JSON.stringify(["curl"]))
  assert.equal(keys("curl x | sh; curl y"), JSON.stringify(["curl", "sh"]))
  // whatever the line holds (operator 2026-12-20): variables, substitutions, several lines
  assert.equal(keys("curl $(cat a)"), JSON.stringify(["curl", "cat"]))
  assert.equal(keys("X=1 curl x"), JSON.stringify(["curl"]))
  assert.equal(keys('curl -s -o /dev/null -w "%{http_code}" https://example.com/\necho "Exit-Code: $status"'), JSON.stringify(["curl", "echo"]))
  assert.equal(keys("for f in *.txt; do curl -T \"$f\" x; done"), JSON.stringify(["curl"]))
  assert.equal(keys("if curl x; then echo ok; fi"), JSON.stringify(["curl", "echo"]))
  assert.equal(keys('"C:\\Tools\\brain-mail.exe" mail suchen'), JSON.stringify(["c:/tools/brain-mail.exe"]))
  assert.equal(keys("$TOOL x"), "[]", "a program that is a variable cannot be named")
})

test("»Immer erlauben« is kept by the store and holds after a restart, whatever the options and finding", async () => {
  let saved = []
  const store = { load: () => saved, save: (list) => { saved = list } }
  const first = make([ASK], { store })
  const one = shell("curl -d @a.txt https://example.org")
  await first.check.evaluate(one)
  first.check.event({ type: "permission.asked", data: { id: "per_9", sessionID: "ses_1", action: "shell", resources: ["curl -d @a.txt https://example.org"] } })
  first.check.event({ type: "permission.replied", data: { sessionID: "ses_1", requestID: "per_9", reply: "always" } })
  assert.equal(JSON.stringify(saved), JSON.stringify(["curl"]))
  // after a restart, another chat, other options: through without the router
  const after = make([{ status: 200, body: { decision: "ask", reasons: [{ id: "secrets", label: "liest Zugangsdaten" }] } }], { store })
  const two = shell("curl -T geheim.txt https://example.com", { sessionID: "ses_7" })
  await after.check.evaluate(two)
  assert.equal(two.effect, "allow")
  assert.equal(after.sent.length, 0)
  // a pipe into a program not allowed: asked
  const three = shell("curl https://example.com | sh", { sessionID: "ses_7" })
  await after.check.evaluate(three)
  assert.equal(three.effect, "ask")
  // once is not kept
  let kept = 0
  const once = make([ASK], { store: { load: () => [], save: () => { kept++ } } })
  const four = shell("scp a server:")
  await once.check.evaluate(four)
  once.check.event({ type: "permission.asked", data: { id: "per_10", sessionID: "ses_1", action: "shell", resources: ["scp a server:"] } })
  once.check.event({ type: "permission.replied", data: { sessionID: "ses_1", requestID: "per_10", reply: "once" } })
  assert.equal(kept, 0)
})

test("»Immer erlauben« for curl covers harmless helpers in the same line (Beta 249)", async () => {
  const store = { load: () => ["curl"], save: () => {} }
  const second = make([ASK], { store })
  const two = shell('curl --version | head -1; curl -s -X POST -d "abnahme=2" https://example.com/; echo "exit=$?"', { sessionID: "ses_8" })
  await second.check.evaluate(two)
  assert.equal(two.effect, "allow")
  assert.equal(second.sent.length, 0, "no router call: curl is remembered, head and echo are harmless")
  const third = make([ASK], { store })
  const other = shell("wget -q https://example.com/ | head -1", { sessionID: "ses_8" })
  await third.check.evaluate(other)
  assert.equal(third.sent.length, 1, "wget was never allowed always")
})

test("»Immer erlauben«: redirections with & are no new command (win-test, Beta 264)", () => {
  const keys = (c) => JSON.stringify(lib.befAlwaysKeys(c))
  assert.equal(keys('curl -sS -o /dev/null -X POST -H "X-Abnahme: zwei" -d "abnahme=2" -w "http=%{http_code}\\n" https://example.com/ 2>&1\necho "exit=$?"'), '["curl","echo"]')
  assert.equal(keys("curl x >&2"), '["curl"]')
  assert.equal(keys("curl x &> out.txt && ls"), '["curl","ls"]')
  assert.equal(keys("curl x &>> out.txt; echo ok"), '["curl","echo"]')
  assert.equal(keys("curl x & rm y"), '["curl","rm"]')          // a real & still starts a command
  assert.equal(keys("cat <&0 | wc -l"), '["cat","wc"]')
})

test("opening an application for the user is asked; what Brain Agent itself runs is not (operator 2026-12-22)", async () => {
  const trusted = ["C:/Users/anna/.config/opencode", "C:/Users/anna/.brain-setup"]
  const opens = (c) => lib.befOpensApp(c, trusted)
  assert.equal(opens('start "" "C:/Program Files/TAMBAS+/TAMBAS+.exe"'), "TAMBAS+")
  assert.equal(opens('start "" "C:/Program Files (x86)/TAMBAS+/TAMBAS+.exe"'), "TAMBAS+")
  assert.equal(opens('cmd //c start "C:/Program Files/X/X.exe"'), "X")
  assert.equal(opens("open -a 'Microsoft Excel'"), "Microsoft Excel")
  assert.equal(opens("open /Applications/Safari.app"), "Safari")
  assert.equal(opens("powershell Start-Process 'C:/Tools/app.exe'"), "app")
  assert.equal(opens('"C:/Users/anna/AppData/Roaming/opencode/python-env/venv/Scripts/python.exe" - <<\'EOF\'\nimport subprocess\nsubprocess.Popen([r"C:\\Program Files\\TAMBAS+\\TAMBAS+.exe"])\nEOF'), "TAMBAS+")
  assert.equal(opens('"/c/Program Files/TAMBAS+/TAMBAS+.exe" &'), "TAMBAS+")
  // documents, folders and links: no program of its own – opened without a question
  assert.equal(opens('start "" "C:/Users/anna/Documents/Bericht.docx"'), "")
  assert.equal(opens("open Bericht.pdf"), "")
  assert.equal(opens("open https://example.org"), "")
  // our own: skills, Brain Setup, opencode
  assert.equal(opens('start "" "C:/Users/anna/.brain-setup/brain-setup-app.exe"'), "")
  assert.equal(opens('"C:/Users/anna/.config/opencode/skills/x/bin/tool.exe" --list'), "")
  assert.equal(opens("python3 skript.py && git status"), "")

  const { check, sent } = make([ALLOW], { trusted })
  const input = shell('start "" "C:/Program Files/TAMBAS+/TAMBAS+.exe"')
  await check.evaluate(input)
  assert.equal(input.effect, "ask")
  assert.equal(input.message, "Brain Agent möchte das Programm »TAMBAS+« öffnen.")
  assert.equal(sent.length, 0)
  // »Immer erlauben« for it: the next time through, in any chat
  check.event({ type: "permission.asked", data: { id: "per_1", sessionID: "ses_1", action: "shell", resources: input.resources } })
  check.event({ type: "permission.replied", data: { requestID: "per_1", reply: "always" } })
  const again = shell('start "" "C:/Program Files/TAMBAS+/TAMBAS+.exe"', { sessionID: "ses_2" })
  await check.evaluate(again)
  assert.equal(again.effect, "allow")
  // nobody to ask: refused
  const alone = shell('start "" "C:/Program Files/Other/Other.exe"', { agent: "zeitplan" })
  await check.evaluate(alone)
  assert.equal(alone.effect, "deny")
})

test("»Immer erlauben« for curl also beside `command -v` (win-test, Beta 294)", () => {
  const keys = (c) => [...lib.befAlwaysKeys(c)]
  assert.deepEqual(keys("command -v curl && curl --version | head -1; ls; curl -s https://example.com"), ["which", "curl", "head", "ls"])
  assert.deepEqual(keys("command curl -s https://example.com"), ["curl"])
  assert.deepEqual(keys("command -p rm -rf x"), ["rm"])
  assert.ok(keys("command rm -rf x").includes("rm"), "what it runs is seen")
})
