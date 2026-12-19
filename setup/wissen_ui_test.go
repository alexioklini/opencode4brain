package main

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// wissenUIHarness loads ui/wissen.js into a bare Node context with stand-ins for the window's
// helpers; api answers in the order the test releases them.
const wissenUIHarness = `
const vm = require('vm'), fs = require('fs');
const calls = [], toasts = [], waiting = [];
let redraws = 0;
const el = () => ({ addEventListener() {}, classList: { add() {}, remove() {}, toggle() {}, contains() { return false; } } });
const ctx = {
  console, JSON, Promise, Object, Array, String, Math, Intl, setTimeout, clearTimeout,
  document: { getElementById: el, addEventListener() {}, querySelector() { return null; } },
  window: { addEventListener() {}, removeEventListener() {} },
  state: { wissen: null, wchat: {} },
  toast: (t) => toasts.push(t),
  isView: () => true, redrawPage: () => { redraws++; }, drawSide() {},
  esc: (t) => String(t).replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;'),
  api: (method, path, body) => new Promise((ok, fail) => { calls.push([path, JSON.parse(JSON.stringify(body.wissen))]); waiting.push({ ok, fail }); }),
};
vm.createContext(ctx);
vm.runInContext(fs.readFileSync(process.argv[2], 'utf8'), ctx);
const tick = () => new Promise((r) => setTimeout(r, 0));
const release = async (answer) => { const w = waiting.shift(); answer instanceof Error ? w.fail(answer) : w.ok(answer); for (let i = 0; i < 5; i++) await tick(); };
const check = (cond, msg) => { if (!cond) { console.log('FAIL ' + msg + ' calls=' + JSON.stringify(calls) + ' toasts=' + JSON.stringify(toasts)); process.exitCode = 1; } };
(async () => {
  // Names composed; list order without regard to case.
  check(ctx.wName(' Prüfung ') === 'Prüfung', 'wName');
  const names = [{ name: 'beta' }, { name: 'Alpha' }, { name: 'ärzte' }, { name: 'Zeta' }].sort(ctx.wByName).map((w) => w.name).join(',');
  check(names === 'Alpha,ärzte,beta,Zeta', 'wByName ' + names);

  // Kind chips: three quick clicks give two calls (one at a time, the second with the latest
  // choice), and the page is loaded once, at the end.
  let reloads = 0;
  ctx.state.wd = { name: 'akte', summaries: { kinds: ['pdf'], files: [] } };
  ctx.state.wsk = { akte: { kinds: ['pdf', 'word'], busy: false } };
  ctx.sendKinds('akte', () => reloads++);
  ctx.state.wsk.akte.kinds = ['pdf', 'word', 'excel'];
  ctx.sendKinds('akte', () => reloads++); // busy: nothing sent now
  ctx.state.wsk.akte.kinds = ['word', 'excel'];
  check(calls.length === 1 && calls[0][1].kinds.join() === 'pdf,word', 'first call');
  await release({ kinds: ['pdf', 'word'] });
  check(calls.length === 2 && calls[1][1].kinds.join() === 'word,excel', 'second call with the latest choice');
  check(reloads === 0, 'no reload in between');
  await release({ kinds: ['word', 'excel'] });
  check(reloads === 1 && !ctx.state.wsk.akte, 'one reload at the end');
  check(ctx.state.wd.summaries.kinds.join() === 'word,excel', 'stored choice is the start for the next click');
  // A failure: the message, the choice dropped, the page loaded anew.
  ctx.state.wsk.akte = { kinds: ['code'], busy: false };
  ctx.sendKinds('akte', () => reloads++);
  await release(new Error('Keine Berechtigung.'));
  check(reloads === 2 && !ctx.state.wsk.akte && toasts.includes('Keine Berechtigung.'), 'failure');
  // »Automatisch aktualisieren«: »Von Hand« has no second choice; a schedule shows »Danach
  // zusammenfassen« with the stored choice; without the right to change, nothing is clickable.
  const manual = ctx.scheduleCard({}, true);
  check(manual.includes('Automatisch aktualisieren') && !manual.includes('Danach zusammenfassen'), 'manual card');
  const daily = ctx.scheduleCard({ schedule: { cron: '0 12 * * *' }, summarize: 'all' }, true);
  check(daily.includes('Danach zusammenfassen') && /data-wafter="all" class="on"/.test(daily) && /data-wplan="daily" class="on"/.test(daily), 'daily card ' + daily);
  check(!/disabled/.test(daily), 'editable');
  check(/data-wmodel="canto-4" class="on"/.test(daily) && daily.includes('Rhapsody 4.1 (Cloud)') && !daily.includes('Höchstens 40 Dateien'), 'model default Canto 4 ' + daily);
  const cloud = ctx.scheduleCard({ schedule: { cron: '0 12 * * *' }, summarize: 'new', model: 'rhapsody-4.1' }, true);
  check(/data-wmodel="rhapsody-4.1" class="on"/.test(cloud), 'model kept');
  const plain = ctx.scheduleCard({ schedule: { cron: '0 12 * * 1' } }, false);
  check(!plain.includes('Modell'), 'no model without summarising');
  check(/data-wafter="" class="on"/.test(plain) && /data-wplan="weekly" class="on" disabled/.test(plain), 'read only ' + plain);
  // Who keeps it: an own one with the right to change; a team or global one only its heads.
  check(ctx.wKeeps({ managed: false }, { permissions: { permissions: { write: true } } }), 'own');
  check(!ctx.wKeeps({ managed: false }, { permissions: { permissions: { write: false } } }), 'own without right');
  check(!ctx.wKeeps({ managed: true }, { permissions: { permissions: { write: true } }, keep: false }), 'central, not head');
  check(ctx.wKeeps({ managed: true }, { keep: true }), 'central, head');
  check(ctx.wKeeper({ scope: 'team' }) === 'Gepflegt von: Team-Verantwortliche' && ctx.wKeeper({ scope: 'global' }) === 'Gepflegt von: Verantwortliche für alle', 'keeper words');
  // The description: a field for who may change it, the text for the others, nothing when empty.
  check(/id="w-desc" value="Akten"/.test(ctx.descCard('Akten', true)), 'description field');
  check(ctx.descCard('Akten <b>', false).includes('Akten &lt;b&gt;') && !ctx.descCard('Akten', false).includes('w-desc'), 'description text');
  check(ctx.descCard('', false) === '', 'no description, no card');
  // The list: the name opens the collection (a button, so also with the keyboard), as »Öffnen« does.
  Object.assign(ctx, { pageHead: (t) => '<h1>' + t + '</h1>', icon: () => '', tile: () => '', jobOf: () => null, num: { format: (n) => String(n) } });
  ctx.state.wissen = { wikis: [{ name: 'Abnahme Handbuch', files: 6, managed: false }] };
  const page = ctx.wissensPage();
  check(/<button class="list-main w-row-open" data-wiki="Abnahme Handbuch"><b>Abnahme Handbuch<\/b>/.test(page) && /data-wiki="Abnahme Handbuch">Öffnen/.test(page), 'name opens ' + page);
  // The page of a collection: an answer to an earlier load that comes after a later one is dropped
  // (stable 63: the plan was saved, a slow load from before showed the old one again).
  waiting.length = 0; calls.length = 0;
  ctx.state.wf = null;
  ctx.loadWikiDetail('akte');                      // before the change
  ctx.loadWikiDetail('akte');                      // after it
  const older = waiting.shift(), newer = waiting.shift();
  newer.ok({ name: 'akte', schedule: { cron: '0 12 * * *' }, files: {} });
  for (let i = 0; i < 5; i++) await tick();
  older.ok({ name: 'akte', schedule: null, files: {} });
  for (let i = 0; i < 5; i++) await tick();
  check(ctx.wPlanOf(ctx.state.wd) === 'daily', 'the later load wins: ' + JSON.stringify(ctx.state.wd.schedule));
  console.log(process.exitCode ? 'failed' : 'ok');
})();
`

func TestWissenUIQueuesKinds(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("no node")
	}
	dir := t.TempDir()
	harness := dir + "/harness.js"
	if err := os.WriteFile(harness, []byte(wissenUIHarness), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("node", harness, "ui/wissen.js").CombinedOutput()
	if err != nil || !strings.HasSuffix(strings.TrimSpace(string(out)), "ok") {
		t.Fatalf("%v\n%s", err, out)
	}
}
