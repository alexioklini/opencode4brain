package main

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// eventsUIHarness loads ui/local.js and ui/faehigkeiten.js into a bare Node context and draws
// what shows the events of a connector: its page, »Wenn etwas passiert« of an execution, the row
// of an execution. Every name of a connector, an event and a filter comes from outside.
const eventsUIHarness = `
const vm = require('vm'), fs = require('fs');
const esc = (s) => String(s == null ? '' : s).replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
const els = {};
const ctx = {
  console, JSON, Promise, Object, Array, String, Math, Number, isFinite, setTimeout,
  document: { addEventListener() {}, activeElement: null },
  state: { view: { kind: 'connector', id: 'post' }, local: { agents: [], executions: [], problems: {} },
    faeh: { skills: null, connectors: null, error: {}, tab: {}, draft: null, events: null } },
  esc, icon: (n) => '<i ' + n + '>', tile: (n) => '<t ' + n + '>', shortPath: (p) => p,
  pageHead: (title, sub, actions, lead) => '<head>' + (lead || '') + '<h1>' + title + '</h1>' + (actions || '') + '</head>',
  agentDef: (key) => (key === 'local:ablage' ? { id: 'ablage', name: 'Ablage' } : null), agentIcon: () => '<a>', cronText: (c) => c,
  $: (id) => els[id] || (els[id] = { id, value: '', innerHTML: '' }),
  went: null,
};
ctx.go = (v) => { ctx.went = v; };
ctx.isView = (kind) => ctx.state.view.kind === kind;
vm.createContext(ctx);
for (const file of process.argv.slice(2)) vm.runInContext(fs.readFileSync(file, 'utf8'), ctx);
const check = (cond, msg, html) => { if (!cond) { console.log('FAIL ' + msg + (html ? '\n' + (typeof html === 'string' ? html : JSON.stringify(html)) : '')); process.exitCode = 1; } };
const count = (html, part) => html.split(part).length - 1;

const bad = '<img src=x onerror=1>';
ctx.state.faeh.connectors = { mayAdd: true, list: [
  { id: 'post', name: 'Postfach ' + bad, description: '', given: false, mode: 'ask', fixed: false, local: false, address: 'https://p.intern/x', auth: 'none', state: 'ok', editable: true },
  { id: 'akten', name: 'Akten', description: '', given: true, mode: 'always', fixed: false, local: false, address: 'https://a.intern/x', auth: 'none', state: 'ok', editable: false },
  { id: 'stumm', name: 'Stiller Dienst', description: '', given: false, mode: 'ask', fixed: false, local: true, address: 'dienst', auth: 'none', state: 'ok', editable: true },
  { id: 'aus', name: 'Abgeschaltet', description: '', given: false, mode: 'off', fixed: false, local: false, address: 'https://x.intern', auth: 'none', state: 'off', editable: true },
] };
const events = {
  post: [
    { name: 'mail.neu', title: 'Neue Nachricht ' + bad, fields: [
        { name: 'absender', title: 'Absender ' + bad, type: 'text' },
        { name: 'prio' + bad, type: 'select', options: ['hoch', 'normal' + bad], required: true },
        { name: 'minuten', type: 'number' }, { name: 'stufe', type: 'select', options: ['1', '2'], numeric: true }, { name: 'gelesen', type: 'bool' }],
      agents: [{ id: 'kyc', name: 'KYC ' + bad }, { id: 'local:ablage', name: 'Ablage' }] },
    { name: 'technisch.' + bad, fields: [], agents: [] }],
  akten: [{ name: 'akte.neu', title: 'Neue Akte', fields: [], agents: [] }],
  stumm: [],
  aus: [{ name: 'nie', title: 'Nie', fields: [], agents: [] }],
};

// Before the lists are there: no section, nothing called unavailable.
let html = ctx.connectorPage('post');
check(!html.includes('Ereignisse') && !html.includes('data-fevent'), 'no section before the events came', html);
check(!ctx.eventGone({ server: 'post', event: 'mail.neu' }) && ctx.eventGone({ server: 'fehlt', event: 'x' }) && ctx.eventGone({ server: 'aus', event: 'nie' }), 'gone, before the lists');
ctx.state.faeh.events = events;

// The page of a connector: »Ereignisse« with the title (the name only without one), the agents, »+ Agent«.
html = ctx.connectorPage('post');
check(html.includes('<h2>Ereignisse</h2>') && count(html, 'data-fevent=') === 2 && count(html, '<i plus>Agent</button>') === 2, 'section with two events', html);
check(html.includes('<b>Neue Nachricht ' + esc(bad) + '</b>') && !html.includes('mail.neu') && html.includes('<b>technisch.' + esc(bad) + '</b>'), 'title, else the name', html);
check(html.includes('<span class="pill pill-muted">KYC ' + esc(bad) + '</span><span class="pill pill-muted">Ablage</span>'), 'the agents of an event', html);
check(!html.includes(bad), 'names from outside are escaped', html);
check(!ctx.connectorPage('stumm').includes('Ereignisse') && !ctx.connectorPage('aus').includes('Ereignisse'), 'no section without events or when off');
check(ctx.connectorPage('akten').includes('<b>Neue Akte</b>') && ctx.connectorPage('akten').includes('data-fevent="0"'), 'a given connector has the section too');
// »+ Agent«: the editor of a new own agent, the event kept for its execution.
ctx.state.edit = { id: 'x' };
ctx.eventAgentNew('post', 'mail.neu');
check(ctx.went && ctx.went.kind === 'edit' && ctx.went.id === '' && ctx.state.edit === null && ctx.state.eventStart.server === 'post' && ctx.state.eventStart.event === 'mail.neu' && ctx.state.eventStart.id === '', '+ Agent', ctx.state.eventStart);

// »Wenn etwas passiert«: only connectors with events that are not »Aus«.
check(ctx.eventConnectors().map((c) => c.id).join() === 'akten,post', 'connectors to choose from', ctx.eventConnectors());
// A new execution starts with the first event there is.
let ch = ctx.eventChoice(null);
check(ch.server === 'akten' && ch.event === 'akte.neu' && ctx.eventChosen(ch), 'a new one', ch);
html = ctx.eventBlock(ch, 'Ablage');
check(html.includes('<label for="xe-conn">Konnektor</label>') && html.includes('<label for="xe-event">Ereignis</label>') && count(html, '<option') === 3 && !html.includes('>–<') && !html.includes('Startet bei') && !html.includes('Im Chat'), 'two lists', html);
// Begun at an event (»+ Agent«): connector and event chosen, its filters as fields.
ch = ctx.eventChoice({ server: 'post', event: 'mail.neu' });
html = ctx.eventBlock(ch, 'Ablage');
check(ch.server === 'post' && html.includes('<option value="post" selected>Postfach ' + esc(bad) + '</option>') && html.includes('<option value="mail.neu" selected>Neue Nachricht ' + esc(bad) + '</option>'), 'preselected', html);
check(html.includes('<label for="xe-f0">Absender ' + esc(bad) + '</label><input type="text" id="xe-f0" value="" placeholder="Alle"') &&
  html.includes('<label for="xe-f1">prio' + esc(bad) + ' <span class="text-err">*</span></label><select id="xe-f1"><option value="" selected>Alle</option><option value="hoch">hoch</option>') &&
  html.includes('<input type="number" step="any" id="xe-f2"') && html.includes('<option value="true">Ja</option><option value="false">Nein</option>'), 'the filters as fields', html);
check(!html.includes(bad), 'names of events and filters are escaped', html);
// Stored as before: only the filters filled in, each as the connector expects it.
const typed = { 'xe-f0': ' *@kunde.at ', 'xe-f1': 'hoch', 'xe-f2': '15', 'xe-f3': '2', 'xe-f4': 'false' };
let got = ctx.eventRead(ch, (id) => typed[id] || '');
check(JSON.stringify(got) === JSON.stringify({ event: { server: 'post', event: 'mail.neu', args: { absender: '*@kunde.at', ['prio' + bad]: 'hoch', minuten: 15, stufe: 2, gelesen: false } } }), 'what is stored', got);
got = ctx.eventRead(ch, (id) => (id === 'xe-f1' ? 'normal' + bad : ''));
check(JSON.stringify(got) === JSON.stringify({ event: { server: 'post', event: 'mail.neu', args: { ['prio' + bad]: 'normal' + bad } } }), 'empty filters are left out', got);
check(ctx.eventRead(ch, () => '').error === '„prio' + bad + '“ fehlt.', 'a filter that must be given', ctx.eventRead(ch, () => ''));
ch = ctx.eventChoice({ server: 'akten', event: 'akte.neu' });
check(JSON.stringify(ctx.eventRead(ch, () => '')) === JSON.stringify({ event: { server: 'akten', event: 'akte.neu' } }), 'no filters, no args');
// The values stored show again.
ch = ctx.eventChoice({ server: 'post', event: 'mail.neu', args: { absender: 'a"b', minuten: 5, gelesen: true, stufe: 2 } });
html = ctx.eventBlock(ch, 'Ablage');
check(html.includes('id="xe-f0" value="a&quot;b"') && html.includes('id="xe-f2" value="5"') && html.includes('<option value="true" selected>Ja</option>') && html.includes('<option value="2" selected>2</option>'), 'stored values', html);

// A stored event whose connector is gone or »Aus«, or which the connector no longer names: kept,
// shown as text with the short error; the lists start empty, and saving keeps it.
for (const stored of [{ server: 'fehlt', event: 'x.' + bad, args: { a: 1 } }, { server: 'aus', event: 'nie' }, { server: 'post', event: 'mail.alt' }, { server: 'stumm', event: 'war.da' }]) {
  check(ctx.eventGone(stored), 'gone: ' + stored.server);
  ch = ctx.eventChoice(stored);
  html = ctx.eventBlock(ch, 'Ablage');
  check(ch.server === '' && html.includes('Startet bei: ' + esc(stored.server === 'aus' ? 'Nie' : stored.event)) && html.includes('<span class="text-err">Konnektor nicht verfügbar</span>') &&
    html.includes('<option value="" selected>–</option>') && html.includes('id="xe-event" disabled') && !html.includes(bad), 'kept as text: ' + stored.server, html);
  check(ctx.eventChosen(ch) && ctx.eventRead(ch, () => '').event === stored, 'saving keeps it: ' + stored.server);
}
check(!ctx.eventGone({ server: 'post', event: 'mail.neu' }) && !ctx.eventGone(null), 'not gone');
// No connector with events: the stored one as text, else the hint of before.
const keep = ctx.state.faeh.events;
ctx.state.faeh.events = { post: [], akten: [] };
html = ctx.eventBlock(ctx.eventChoice(null), 'Ablage ' + bad);
check(html.includes('Im Chat einrichten') && html.includes('Ablage ' + esc(bad)) && !html.includes('<select') && !ctx.eventChosen(ctx.eventChoice(null)) && ctx.eventRead(ctx.eventChoice(null), () => '').error, 'the hint of before', html);
html = ctx.eventBlock(ctx.eventChoice({ server: 'post', event: 'mail.neu' }), 'Ablage');
check(html.includes('Startet bei: mail.neu') && html.includes('Konnektor nicht verfügbar') && !html.includes('<select') && !html.includes('Im Chat'), 'stored, nothing to choose', html);
ctx.state.faeh.events = keep;

// In the sheet: another connector takes its first event, another event drops the filters; the
// lists coming late fill a choice nobody touched.
let changes = 0;
ch = ctx.eventChoice({ server: 'post', event: 'mail.neu', args: { absender: 'a' } });
ctx.bindEventBlock(ch, 'Ablage', () => { changes++; });
check(els['x-event'].innerHTML.includes('id="xe-f0" value="a"') && changes === 1, 'drawn into the sheet', els['x-event'].innerHTML);
els['xe-event'].value = 'technisch.' + bad;
els['xe-event'].onchange();
check(ch.event === 'technisch.' + bad && JSON.stringify(ch.args) === '{}' && !els['x-event'].innerHTML.includes('xe-f0') && ch.touched, 'another event', els['x-event'].innerHTML);
els['xe-conn'].value = 'akten';
els['xe-conn'].onchange();
check(ch.server === 'akten' && ch.event === 'akte.neu' && els['x-event'].innerHTML.includes('<option value="akte.neu" selected>Neue Akte</option>') && changes === 3, 'another connector', els['x-event'].innerHTML);
ctx.state.faeh.events = null;
ch = ctx.eventChoice({ server: 'post', event: 'mail.neu' });
ctx.bindEventBlock(ch, 'Ablage', () => {});
check(ch.server === '' && els['x-event'].innerHTML.includes('Startet bei: mail.neu') && !els['x-event'].innerHTML.includes('nicht verfügbar'), 'before the lists came', els['x-event'].innerHTML);
ctx.state.faeh.events = events;
ctx.state.faeh.eventSheet();
check(ch.server === 'post' && ch.event === 'mail.neu' && els['x-event'].innerHTML.includes('xe-f0') && !els['x-event'].innerHTML.includes('Startet bei'), 'the lists came', els['x-event'].innerHTML);

// The row of an execution: the title of the event; »Konnektor nicht verfügbar« where its state stands.
ctx.state.local.executions = [
  { id: 'x1', agent: 'local:ablage', name: 'Bei Post', mode: 'event', event: { server: 'post', event: 'mail.neu' } },
  { id: 'x2', agent: 'local:ablage', name: 'Alt', mode: 'event', event: { server: 'aus', event: 'nie' } },
  { id: 'x3', agent: 'local:ablage', name: 'Fremd ' + bad, mode: 'event', event: { server: 'fehlt', event: 'x.' + bad } },
  { id: 'x4', agent: 'local:ablage', name: 'Gemeldet', mode: 'event', event: { server: 'post', event: 'mail.neu' } },
  { id: 'x5', agent: 'local:ablage', name: 'Plan', mode: 'schedule', schedule: { cron: '0 7 * * *' } },
];
ctx.state.local.problems = { x2: 'Konnektor nicht verfügbar', x4: 'Konnektor nicht verfügbar', x5: 'etwas anderes' };
const rows = ctx.state.local.executions.map((x) => ctx.execRow(x, false));
check(rows[0].includes('Wenn etwas passiert: Neue Nachricht ' + esc(bad)) && !rows[0].includes('nicht verfügbar') && !rows[0].includes(bad), 'row of an event', rows[0]);
for (const i of [1, 2, 3]) check(count(rows[i], '<span class="text-err exec-problem">Konnektor nicht verfügbar</span>') === 1 && !rows[i].includes('Läuft nicht von selbst') && !rows[i].includes(bad), 'row ' + i + ' says the connector is not available', rows[i]);
check(rows[4].includes('Läuft nicht von selbst: etwas anderes') && !rows[4].includes('Konnektor'), 'other problems as before', rows[4]);

// Nothing of the inside in what the user reads.
const all = [ctx.connectorPage('post'), ctx.eventBlock(ctx.eventChoice(null), 'A'), ctx.eventBlock(ctx.eventChoice({ server: 'fehlt', event: 'x' }), 'A'), rows.join('')].join('\n')
  .split('mail.neu').join('').split('technisch.').join('');
for (const word of ['MCP', 'mcp', 'Server', 'server', 'Schema', 'JSON', 'Sitzung', 'opencode', 'args']) check(!all.includes(word), 'the word ' + word + ' shows', all);
console.log(process.exitCode ? 'failed' : 'ok');
`

func TestFaehUIEvents(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("no node")
	}
	harness := t.TempDir() + "/harness.js"
	if err := os.WriteFile(harness, []byte(eventsUIHarness), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("node", harness, "ui/local.js", "ui/faehigkeiten.js").CombinedOutput()
	if err != nil || !strings.HasSuffix(strings.TrimSpace(string(out)), "ok") {
		t.Fatalf("%v\n%s", err, out)
	}
}

// The words the events bring into the window and the answers: nothing of the inside.
func TestEventWordsWithoutJargon(t *testing.T) {
	for _, text := range []string{connectorUnavailable, eventUnknown} {
		for _, word := range []string{"MCP", "Server", "JSON", "Schema", "Sitzung", "opencode"} {
			if strings.Contains(text, word) {
				t.Errorf("%q names %s", text, word)
			}
		}
	}
}
