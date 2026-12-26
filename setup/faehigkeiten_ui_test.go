package main

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// faehUIHarness loads ui/faehigkeiten.js into a bare Node context with stand-ins for the window's
// helpers and draws its pages from fixed data.
const faehUIHarness = `
const vm = require('vm'), fs = require('fs');
const esc = (s) => String(s == null ? '' : s).replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
const ctx = {
  console, JSON, Promise, Object, Array, String, Math, setTimeout,
  document: { addEventListener() {} },
  state: { view: { kind: 'skills' }, faeh: { skills: null, connectors: null, error: {}, tab: {}, draft: null } },
  esc, icon: (n) => '<i ' + n + '>', tile: (n) => '<t ' + n + '>', shortPath: (p) => p.replace('/Users/x', '~'),
  listMatches: (q, texts) => texts.join(' ').toLowerCase().includes(q), listSearch: (id) => '<input type="search" id="' + id + '">', bindListSearch: () => {},
  pageHead: (title, sub, actions, lead) => '<head>' + (lead || '') + '<h1>' + title + '</h1>' + (actions || '') + '</head>',
};
ctx.isView = (kind) => ctx.state.view.kind === kind;
vm.createContext(ctx);
vm.runInContext(fs.readFileSync(process.argv[2], 'utf8'), ctx);
const check = (cond, msg, html) => { if (!cond) { console.log('FAIL ' + msg + (html ? '\n' + html : '')); process.exitCode = 1; } };
const count = (html, part) => html.split(part).length - 1;

// Still loading: a spinner, no counter in the menu.
check(ctx.faehPage('skills').includes('spinner') && !ctx.faehCard().includes('count'), 'loading');

const bad = '<img src=x onerror=1>';
ctx.state.faeh.skills = { mayAdd: true, list: [
  { id: 'office-files', name: 'office-files', description: 'Office', given: true, version: '0.19.1', mode: 'always', text: 'Lies ' + bad },
  { id: 'kredit', name: 'kredit', description: 'Prüfliste ' + bad, given: false, mode: 'ask', dir: '/Users/x/cfg/skills/kredit', text: 'Prüfe.' },
] };
ctx.state.faeh.connectors = { mayAdd: false, list: [
  { id: 'kern', name: 'Kernbanksystem', description: 'Konten', given: true, mode: 'always', local: false, address: 'https://kern.intern/x', auth: 'login', state: 'ok', editable: false },
  { id: 'tickets', name: 'Tickets ' + bad, description: '', given: false, mode: 'ask', local: false, address: 'https://t.intern/x', auth: 'login', state: 'login', editable: true },
  { id: 'notizen', name: 'Notizen', description: '', given: false, mode: 'always', local: true, address: 'notizen-dienst', auth: 'key', has_key: true, state: 'err', editable: true },
  { id: 'aus', name: 'Abgeschaltet', description: '', given: false, mode: 'off', local: false, address: 'https://a.intern', auth: 'none', state: 'off', editable: false },
] };

let html = ctx.faehCard();
check(html.includes('Skills') && html.includes('Konnektoren') && html.includes('<span class="count">2</span>') && html.includes('<span class="count">4</span>') && html.includes('Anmeldung nötig') && html.includes('data-go="connectors"'), 'card in the settings', html);

// The list of the skills: »Neu«, the tabs, per row the origin, the level and »Öffnen«.
html = ctx.faehPage('skills');
check(html.includes('id="f-new"') && ['Alle', 'Eigene', 'Vorgegeben', 'Aus', 'Auf Anfrage', 'Immer dabei', 'Öffnen'].every((w) => html.includes('>' + w + '<')), 'skills list', html);
check(count(html, 'list-row') === 2 && !html.includes(' disabled'), 'skills rows, every level can be changed', html);
ctx.state.faeh.tab.skills = 'own';
html = ctx.faehPage('skills');
check(count(html, 'list-row') === 1 && html.includes('kredit') && !html.includes('office-files'), 'tab Eigene', html);
ctx.state.faeh.tab.skills = 'given';
check(count(ctx.faehPage('skills'), 'list-row') === 1 && ctx.faehPage('skills').includes('office-files'), 'tab Vorgegeben');

// The list of the connectors: no »Neu« where own ones are not allowed; the state beside the origin.
html = ctx.faehPage('connectors');
check(!html.includes('id="f-new"'), 'no Neu without the permission', html);
check(html.includes('Vorgegeben · verbunden') && html.includes('Eigene · Anmeldung nötig') && html.includes('Eigene · nicht erreichbar') && html.includes('>Eigene</span>'), 'states in the rows', html);
check(!html.includes(bad) && html.includes(esc(bad)), 'names are escaped', html);
ctx.state.faeh.connectors.mayAdd = true;
check(ctx.faehPage('connectors').includes('id="f-new"'), 'Neu with the permission');

// A given skill: description, version and the Anleitung as text, only the level to change.
html = ctx.skillPage('office-files');
check(html.includes('Version') && html.includes('0.19.1') && html.includes('Anleitung') && html.includes('Lies ' + esc(bad)) && !html.includes('<input') && !html.includes('Entfernen') && !html.includes('Bearbeiten') && !html.includes('Agenten'), 'given skill', html);
check(!html.includes('i lock') && count(html, 'data-fmode=') === 3 && !html.includes(' disabled'), 'the level can be changed', html);
check(!html.includes(bad), 'the text is escaped', html);
// An own skill: name, description, folder, »Bearbeiten«, »Entfernen«.
html = ctx.skillPage('kredit');
check(['Name', 'Beschreibung', 'Ordner'].every((w) => html.includes('<label>' + w + '</label>')) && html.includes('~/cfg/skills/kredit') && html.includes('id="fs-open"') &&
  html.includes('Anleitung') && html.includes('Prüfe.') && html.includes('id="fs-edit"') && html.includes('id="f-remove"') && !html.includes('Version') && !html.includes(' disabled'), 'own skill', html);
check(!html.includes(bad), 'the description is escaped', html);
check(ctx.skillPage('fehlt').includes('Diesen Skill gibt es nicht mehr.'), 'a skill that is gone');

// A given connector: only texts; signed in: »Angemeldet« and »Abmelden«, no name.
html = ctx.connectorPage('kern');
check(html.includes('pill-ok') && html.includes('Verbunden') && !html.includes('https://kern.intern/x') && !html.includes('<input') && !html.includes('<select') && !html.includes('Entfernen'), 'given connector', html);
check(html.includes('<span>Angemeldet</span><button class="btn btn-sm" id="fc-logout">Abmelden</button>') && html.includes('<label>Status</label>') && !html.includes('fc-login'), 'signed in', html);
// An own one with sign-in: all fields and »Anmelden«.
html = ctx.connectorPage('tickets');
check(['Name', 'Beschreibung', 'Art', 'Adresse', 'Status'].every((w) => html.includes('<label>' + w + '</label>')) && html.includes('Anmeldung nötig') &&
  html.includes('btn-primary" id="fc-login">Anmelden') && !html.includes('fc-logout') && html.includes('Im Browser anmelden') && html.includes('id="f-remove"') && !html.includes('Erneut verbinden'), 'own connector', html);
check(!html.includes(bad), 'the name is escaped', html);
// A program with a key that is not reachable: the key field without the key, »Erneut verbinden«.
html = ctx.connectorPage('notizen');
check(html.includes('<label>Programm</label>') && html.includes('<label>Schlüssel</label>') && html.includes('type="password"') && html.includes('id="fc-key-save"') &&
  html.includes('Erneut verbinden') && html.includes('Nicht erreichbar') && !html.includes('Im Browser anmelden'), 'program with key', html);
// Connected: »Erneut verbinden« all the same (a new state of the connector, operator 2026-12-22).
ctx.fById('connectors', 'tickets').state = 'ok';
html = ctx.connectorPage('tickets');
check(html.includes('id="fc-again">Erneut verbinden') && html.includes('Nach einer neuen Version des Konnektors'), 'reconnect while connected', html);
ctx.fById('connectors', 'tickets').state = 'login';
// The browser is open, or the connection is coming: no button to press.
ctx.fById('connectors', 'tickets').state = 'wait';
html = ctx.connectorPage('tickets');
check(html.includes('wird verbunden') && html.includes('Wird verbunden') && !html.includes('fc-login') && !html.includes('fc-logout'), 'signing in', html);
ctx.fById('connectors', 'tickets').state = 'login';
// Switched off: no state; not allowed to change: texts.
html = ctx.connectorPage('aus');
check(!html.includes('pill') && !html.includes('<input') && html.includes('Nicht nötig'), 'switched off', html);
// »Art« switched, the address not typed yet.
ctx.state.faeh.draft = { id: 'tickets', local: true, auth: 'none', address: '' };
html = ctx.connectorPage('tickets');
check(html.includes('<label>Programm</label>') && !html.includes('https://t.intern/x') && !html.includes('Im Browser anmelden'), 'draft of the kind', html);

// Nothing of the inside in any page.
const all = [ctx.faehCard(), ctx.faehPage('skills'), ctx.faehPage('connectors'), ctx.skillPage('kredit'), ctx.skillPage('office-files'), ctx.connectorPage('kern'), ctx.connectorPage('notizen')].join('\n');
for (const word of ['MCP', 'mcp', 'Server', 'JSON', 'opencode', 'SKILL.md']) check(!all.includes(word), 'the word ' + word + ' shows');
console.log(process.exitCode ? 'failed' : 'ok');
`

func TestFaehUIPages(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("no node")
	}
	harness := t.TempDir() + "/harness.js"
	if err := os.WriteFile(harness, []byte(faehUIHarness), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("node", harness, "ui/faehigkeiten.js").CombinedOutput()
	if err != nil || !strings.HasSuffix(strings.TrimSpace(string(out)), "ok") {
		t.Fatalf("%v\n%s", err, out)
	}
}

// The words of the window and of the answers: nothing of the inside (»GUI ohne Interna«).
func TestFaehWordsWithoutJargon(t *testing.T) {
	for _, text := range []string{capFailed, skillGone, connectorGone, connectorForbidden, errTooLarge.Error()} {
		for _, word := range []string{"MCP", "Server", "JSON", "opencode", "SKILL"} {
			if strings.Contains(text, word) {
				t.Errorf("%q names %s", text, word)
			}
		}
	}
}

// faehChatHarness: the two buttons above a chat and their window, with a document of the few
// things they touch. api answers when the test releases it.
const faehChatHarness = `
const vm = require('vm'), fs = require('fs');
const esc = (s) => String(s == null ? '' : s).replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
const calls = [], toasts = [], waiting = [];
let bars = 0, popup = null;
const classes = () => { const set = new Set(); return { add: (c) => set.add(c), remove: (c) => set.delete(c), contains: (c) => set.has(c),
  toggle: (c, on) => { on ? set.add(c) : set.delete(c); } }; };
// An element: its text, and stand-ins for what is found in it (buttons with data-fset, ids).
const element = () => {
  const el = { dataset: {}, style: {}, classList: classes(), kids: [], html: '', parts: {}, offsetWidth: 380, offsetHeight: 200,
    append(k) { el.kids.push(k); }, remove() { if (popup === el) popup = null; }, attrs: {}, setAttribute(k, v) { el.attrs[k] = v; },
    getBoundingClientRect: () => ({ left: 10, bottom: 30 }),
    querySelector: (sel) => el.part(sel.slice(1)),
    querySelectorAll: (sel) => { if (sel !== '[data-fset]') throw new Error(sel);
      return [...el.html.matchAll(/data-fset="([^"]*)"/g)].map((m) => el.parts['set ' + m[1]] = el.parts['set ' + m[1]] || { dataset: { fset: m[1] } }); },
    part(id) { const m = el.html.match(new RegExp('<[a-z]+[^>]* id="' + id + '"[^>]*>')); if (!m) return null;
      return el.parts[id] = el.parts[id] || { id, disabled: / disabled/.test(m[0]), value: '', focus() {}, setSelectionRange() {},
        classList: classes(), style: {}, offsetHeight: 100, scrollTop: 0, clientHeight: 100, scrollHeight: 300 }; } };
  Object.defineProperty(el, 'innerHTML', { get: () => el.html, set: (v) => { el.html = v; el.parts = {}; } });
  return el;
};
const bar = element();
const ctx = {
  console, JSON, Promise, Object, Array, String, Math, setTimeout,
  document: { addEventListener() {}, createElement: element, body: { appendChild(el) { popup = el; } }, activeElement: null },
  window: { addEventListener() {}, removeEventListener() {}, innerWidth: 1400, innerHeight: 900 },
  state: { view: { kind: 'chat', id: 's1' }, faeh: { skills: null, connectors: null, error: {}, tab: {}, draft: null }, fchat: { skills: {}, connectors: {} } },
  esc, icon: (n) => '<i ' + n + '>', toast: (t) => toasts.push(t),
  closePopup: () => { popup = null; },
  drawChatBar: () => { bars++; },
  api: (method, path, body) => new Promise((ok, fail) => { calls.push([path, JSON.parse(JSON.stringify(body.cap))]); waiting.push({ ok, fail }); }),
};
ctx.isView = (kind, id) => ctx.state.view.kind === kind && (id === undefined || ctx.state.view.id === id);
ctx.$ = (id) => id === 'popup' ? popup : bar.kids.filter((k) => k.id === id)[0] || bar.kids.map((k) => k.part(id)).filter(Boolean)[0] || (popup && popup.part(id)) || null;
vm.createContext(ctx);
vm.runInContext(fs.readFileSync(process.argv[2], 'utf8'), ctx);
const tick = () => new Promise((r) => setTimeout(r, 0));
const release = async (answer) => { const w = waiting.shift(); answer instanceof Error ? w.fail(answer) : w.ok(answer); for (let i = 0; i < 5; i++) await tick(); };
const check = (cond, msg, more) => { if (!cond) { console.log('FAIL ' + msg + (more ? '\n' + more : '') + '\ncalls=' + JSON.stringify(calls)); process.exitCode = 1; } };
const count = (html, part) => html.split(part).length - 1;
const drawBar = () => { bar.kids = []; ctx.capBarButtons(bar, chat); };
const chat = { id: 's1', directory: '/x' };
const bad = '<img src=x onerror=1>';
const skills = (kredit, office) => ({ changed: kredit || !office, items: [
  { name: 'office-files', title: 'Office-Dateien', description: 'Word', on: office, preset: true },
  { name: 'kredit', title: 'kredit ' + bad, on: kredit, preset: false },
  { name: 'fest', title: 'Vorgabe', on: true, preset: true } ] });
const connectors = { changed: false, items: [
  { name: 'kalender', title: 'Kalender', on: false, preset: false, state: 'login' },
  { name: 'notizen', title: 'Notizen', on: true, preset: true, state: 'err' },
  { name: 'kern', title: 'Kernbanksystem', on: true, preset: true, state: 'ok' },
  { name: 'post', title: 'Post', on: true, preset: true, state: 'wait' } ] };
(async () => {
  // Nothing is drawn before the answers are there; each kind is asked once.
  drawBar(); drawBar();
  check(bar.kids.length === 0 && calls.length === 2 && calls[0][0] === 'skills/chat' && calls[0][1].session === 's1' && calls[1][0] === 'connectors/chat', 'asked once');
  await release(skills(false, true));
  await release({ changed: false, items: [] });
  check(bars === 2, 'the bar is drawn anew with each answer: ' + bars);
  // Nothing to choose from: no button for that kind.
  drawBar();
  check(bar.kids.length === 1 && bar.kids[0].id === 'chat-skills', 'only Skills');
  let b = bar.kids[0];
  check(b.html.includes('>Skills<') && b.html.includes('<i star>') && b.html.includes('id="chat-skills-n">2<') && b.attrs['aria-label'] === 'Skills in diesem Chat' && !b.title, 'the button (no tooltip over the window)', b.html);
  ctx.state.fchat.connectors.s1 = { data: connectors };
  drawBar();
  check(bar.kids.length === 2 && bar.kids[1].html.includes('>Konnektoren<') && bar.kids[1].html.includes('<i plug>') && bar.kids[1].html.includes('id="chat-connectors-n">3<'), 'both buttons');

  // The window of the skills.
  b = bar.kids[0];
  b.onclick();
  let html = popup.html;
  check(popup.dataset.pop === 'skills' && popup.classList !== undefined && b.classList.contains('on') && !bar.kids[1].classList.contains('on'), 'open');
  check(html.includes('Skills in diesem Chat') && html.includes('placeholder="Suchen"') && html.includes('>Dabei<') && html.includes('>Nicht dabei<') &&
    html.includes('id="fpop-reset" disabled') && html.includes('Zurücksetzen') && !html.includes('Verwalten'), 'the window', html);
  check(html.indexOf('Office-Dateien') < html.indexOf('>Nicht dabei<') && html.indexOf('kredit') > html.indexOf('>Nicht dabei<'), 'the groups', html);
  check(count(html, 'data-fset=') === 3 && count(html, 'w-tog') === 3 && !html.includes('<i lock>') && html.includes('data-fset="fest"'), 'a switch for every entry, also for one »Immer dabei« from the manifest', html);
  check(!html.includes(bad) && html.includes(esc(bad)), 'names are escaped', html);
  check(calls.length === 3 && calls[2][0] === 'skills/chat' && !('name' in calls[2][1]), 'the newest state is fetched');
  // The list reaches down to the window's edge; what does not fit fades out at the bottom.
  const list = ctx.$('fpop-list');
  check(list && list.style.maxHeight === '752px' && list.classList.contains('more'), 'the list fits the window and shows there is more', list && list.style.maxHeight);
  list.scrollTop = 200; list.onscroll();
  check(!list.classList.contains('more'), 'scrolled to the end: no fade');
  await release(skills(false, true));

  // Two quick clicks: shown at once, sent one at a time, the answers taken in order.
  popup.querySelectorAll('[data-fset]').filter((x) => x.dataset.fset === 'kredit')[0].onclick();
  popup.querySelectorAll('[data-fset]').filter((x) => x.dataset.fset === 'office-files')[0].onclick();
  html = popup.html;
  check(html.indexOf('kredit') < html.indexOf('>Nicht dabei<') && html.indexOf('Office-Dateien') > html.indexOf('>Nicht dabei<') && !html.includes('id="fpop-reset" disabled'), 'shown at once', html);
  check(b.kids.length === 0 && ctx.$('chat-skills-n').textContent === 2, 'the counter follows: ' + ctx.$('chat-skills-n').textContent);
  check(calls.length === 4 && calls[3][1].name === 'kredit' && calls[3][1].on === true && calls[3][1].session === 's1', 'the first click is sent');
  await release(skills(true, true));
  check(calls.length === 5 && calls[4][1].name === 'office-files' && calls[4][1].on === false, 'then the second');
  check(popup.html.indexOf('Office-Dateien') > popup.html.indexOf('>Nicht dabei<'), 'nothing jumps back', popup.html);
  await release(skills(true, false));
  // The search.
  const input = ctx.$('fpop-q');
  input.value = ' OFFICE ';
  input.oninput();
  check(popup.html.includes('Office-Dateien') && !popup.html.includes('Vorgabe') && !popup.html.includes('>Dabei<'), 'search', popup.html);
  ctx.$('fpop-q').value = 'gibt es nicht';
  ctx.$('fpop-q').oninput();
  check(popup.html.includes('Keine Treffer.'), 'no hits', popup.html);
  ctx.$('fpop-q').value = '';
  ctx.$('fpop-q').oninput();
  // »Zurücksetzen«.
  ctx.$('fpop-reset').onclick();
  check(calls.length === 6 && calls[5][1].reset === true && popup.html.includes('id="fpop-reset" disabled') && popup.html.indexOf('Office-Dateien') < popup.html.indexOf('>Nicht dabei<'), 'reset', popup.html);
  await release(skills(false, true));
  // A failure says so and the window shows the last good state.
  popup.querySelectorAll('[data-fset]').filter((x) => x.dataset.fset === 'kredit')[0].onclick();
  await release(new Error('Das hat nicht geklappt.'));
  check(toasts.join() === 'Das hat nicht geklappt.' && popup.html.indexOf('kredit') > popup.html.indexOf('>Nicht dabei<'), 'failure', popup.html);
  // A second click on the button closes the window.
  b.onclick();
  check(popup === null && !b.classList.contains('on'), 'closed');

  // The window of the connectors: why one is not connected.
  bar.kids[1].onclick();
  html = popup.html;
  check(html.includes('Konnektoren in diesem Chat') && html.includes('<span>Anmeldung nötig</span>') && html.includes('<span>Nicht erreichbar</span>') &&
    html.includes('<span>wird verbunden</span>') && !html.includes('<i lock>') && count(html, 'data-fset=') === 4 && !html.includes('Verwalten'), 'connectors', html);
  check(bar.kids[1].classList.contains('on') && !b.classList.contains('on'), 'the other button is not pressed');
  await release(connectors);

  // Something changed elsewhere: asked anew.
  popup = null;
  const before = calls.length;
  ctx.loadSkills = ctx.loadConnectors = () => {};
  ctx.faehEvent();
  drawBar();
  check(calls.length === before + 2 && bar.kids.length === 0, 'asked anew after a change');

  for (const word of ['MCP', 'mcp', 'Server', 'JSON', 'opencode', 'Sitzung', 'Regel']) check(!html.includes(word) && !bar.kids.map((k) => k.html).join().includes(word), 'the word ' + word + ' shows');
  console.log(process.exitCode ? 'failed' : 'ok');
})();
`

func TestFaehUIChatButtons(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("no node")
	}
	harness := t.TempDir() + "/harness.js"
	if err := os.WriteFile(harness, []byte(faehChatHarness), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("node", harness, "ui/faehigkeiten.js").CombinedOutput()
	if err != nil || !strings.HasSuffix(strings.TrimSpace(string(out)), "ok") {
		t.Fatalf("%v\n%s", err, out)
	}
}
