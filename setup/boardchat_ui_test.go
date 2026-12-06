package main

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// boardChatUIHarness loads ui/boards.js and ui/boardchat.js into a bare Node context: the way back
// from a view the chat draws itself (way A) and the panel holding back for such views.
const boardChatUIHarness = `
const vm = require('vm'), fs = require('fs');
const calls = [], toasts = [], posted = [], waiting = [], timers = [], listeners = [];
const BASE = 'http://127.0.0.1:4242';
const ctx = {
  console, JSON, Promise, Object, Array, String, Math, Intl, isFinite,
  setTimeout: (fn) => { timers.push(fn); return timers.length; }, clearTimeout() {},
  document: { getElementById: () => null, addEventListener() {}, querySelector() { return null; }, documentElement: { setAttribute() {} } },
  window: { addEventListener: (type, fn) => { if (type === 'message') listeners.push(fn); } },
  state: { frame: { base: BASE, ready: true, session: 'ses_1' }, view: { kind: 'chat', id: 'ses_1' } },
  toast: (t) => toasts.push(t),
  isView: (k) => ctx.state.view.kind === k,
  api: (method, path, body) => new Promise((ok, fail) => { calls.push([path, body]); waiting.push({ ok, fail }); }),
};
ctx.$ = (id) => id === 'chat-frame' ? { contentWindow: { postMessage: (m, o) => posted.push([m, o]) } } : null;
vm.createContext(ctx);
for (const f of process.argv.slice(2)) vm.runInContext(fs.readFileSync(f, 'utf8'), ctx, { filename: f });
const tick = async () => { for (let i = 0; i < 5; i++) await new Promise((r) => setImmediate(r)); };
const release = async (answer) => { const w = waiting.shift(); answer instanceof Error ? w.fail(answer) : w.ok(answer); await tick(); };
const runTimers = () => { const list = timers.splice(0); list.forEach((fn) => fn()); };
const send = (origin, data) => listeners.forEach((fn) => fn({ origin, data }));
const check = (cond, msg) => { if (!cond) { console.log('FAIL ' + msg + ' calls=' + JSON.stringify(calls) + ' posted=' + JSON.stringify(posted) + ' toasts=' + JSON.stringify(toasts)); process.exitCode = 1; } };
const submit = { type: 'brain-board-submit', session: 'ses_1', message: 'msg_1', index: 0, button: { label: 'Senden', action: 'send', x: 1 }, values: { kunde: 'Steiner KG' } };
(async () => {
  // Only from the chat's frame.
  send('http://evil.example', submit);
  check(calls.length === 0, 'other origin');
  // Passed on to the way back with the fields of the panel.
  send(BASE, submit);
  check(calls.length === 1 && calls[0][0] === 'chat/submit' &&
    JSON.stringify(calls[0][1]) === JSON.stringify({ id: 'ses_1', what: 'msg_1#0', form: { button: { label: 'Senden', action: 'send' }, values: { kunde: 'Steiner KG' } } }), 'submit');
  // Twice while it goes out: one call, nothing unlocked.
  send(BASE, submit);
  await tick();
  check(calls.length === 1 && posted.length === 0, 'no second call while sending');
  await release({ ok: true });
  check(posted.length === 0 && toasts.length === 0, 'sent: stays locked, no message');
  runTimers(); runTimers();
  // Failed: the message and the view unlocked in the frame.
  send(BASE, Object.assign({}, submit, { message: 'msg_2' }));
  await release(new Error('Der Dienst ist gerade nicht erreichbar.'));
  check(posted.length === 1 && posted[0][1] === BASE && JSON.stringify(posted[0][0]) === JSON.stringify({ brain: 'board-unlock', message: 'msg_2', index: 0 }), 'unlock');
  check(toasts[0] === 'Der Dienst ist gerade nicht erreichbar.', 'message');
  // Sent before (409): stays locked.
  send(BASE, Object.assign({}, submit, { message: 'msg_3' }));
  await release(new Error('Schon gesendet.'));
  check(posted.length === 1, 'sent before is not unlocked');
  runTimers(); runTimers();
  // Broken fields: ignored.
  send(BASE, Object.assign({}, submit, { index: 'x' }));
  check(calls.length === 3, 'index not a number');

  // A new view while the chat's frame shows the chat: the panel waits; drawn in the chat, it stays closed.
  const b = ctx.bchat;
  timers.length = 0;
  ctx.bchatNewest('ses_1', 'msg_5#0', true);
  check(b.closed.ses_1 === true, 'held');
  send(BASE, { brain: 'board-inline', session: 'ses_1', message: 'msg_5', index: 0 });
  runTimers();
  check(b.closed.ses_1 === true, 'drawn in the chat: closed');
  // Not drawn in the chat in time: the panel opens.
  ctx.bchatNewest('ses_1', 'msg_6#0', true);
  check(b.closed.ses_1 === true, 'held again');
  runTimers();
  check(!b.closed.ses_1, 'opened after waiting');
  // Known as drawn in the chat: closed at once.
  ctx.bchatNewest('ses_1', 'msg_5#0', true);
  check(b.closed.ses_1 === true && timers.length === 0, 'known');
  // Without the frame: as before, a new view opens the panel at once.
  ctx.state.frame.ready = false;
  ctx.bchatNewest('ses_1', 'msg_7#0', true);
  check(!b.closed.ses_1, 'without the frame');
  console.log(process.exitCode ? 'failed' : 'ok');
})();
`

func TestBoardChatUIWayBackFromTheChat(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("no node")
	}
	dir := t.TempDir()
	harness := dir + "/harness.js"
	if err := os.WriteFile(harness, []byte(boardChatUIHarness), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("node", harness, "ui/boards.js", "ui/boardchat.js").CombinedOutput()
	if err != nil || !strings.HasSuffix(strings.TrimSpace(string(out)), "ok") {
		t.Fatalf("%v\n%s", err, out)
	}
}
