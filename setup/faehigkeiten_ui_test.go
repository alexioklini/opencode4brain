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
  console, JSON, Promise, Object, Array, String, Math,
  state: { view: { kind: 'skills' }, faeh: { skills: null, connectors: null, error: {}, tab: {}, draft: null } },
  esc, icon: (n) => '<i ' + n + '>', tile: (n) => '<t ' + n + '>', shortPath: (p) => p.replace('/Users/x', '~'),
  pageHead: (title, sub, actions, lead) => '<head>' + (lead || '') + '<h1>' + title + '</h1>' + (actions || '') + '</head>',
};
ctx.isView = (kind) => ctx.state.view.kind === kind;
vm.createContext(ctx);
vm.runInContext(fs.readFileSync(process.argv[2], 'utf8'), ctx);
const check = (cond, msg, html) => { if (!cond) { console.log('FAIL ' + msg + (html ? '\n' + html : '')); process.exitCode = 1; } };
const count = (html, part) => html.split(part).length - 1;

// Still loading: a spinner, no counter in the menu.
check(ctx.faehPage('skills').includes('spinner') && !ctx.faehSide().includes('count'), 'loading');

const bad = '<img src=x onerror=1>';
ctx.state.faeh.skills = { mayAdd: true, list: [
  { id: 'office-files', name: 'office-files', description: 'Office', given: true, version: '0.19.1', mode: 'always', fixed: true, text: 'Lies ' + bad },
  { id: 'kredit', name: 'kredit', description: 'Prüfliste ' + bad, given: false, mode: 'ask', fixed: false, dir: '/Users/x/cfg/skills/kredit', text: 'Prüfe.' },
] };
ctx.state.faeh.connectors = { mayAdd: false, list: [
  { id: 'kern', name: 'Kernbanksystem', description: 'Konten', given: true, mode: 'always', fixed: true, local: false, address: 'https://kern.intern/x', auth: 'login', state: 'ok', editable: false },
  { id: 'tickets', name: 'Tickets ' + bad, description: '', given: false, mode: 'ask', fixed: false, local: false, address: 'https://t.intern/x', auth: 'login', state: 'login', editable: true },
  { id: 'notizen', name: 'Notizen', description: '', given: false, mode: 'always', fixed: false, local: true, address: 'notizen-dienst', auth: 'key', has_key: true, state: 'err', editable: true },
  { id: 'aus', name: 'Abgeschaltet', description: '', given: false, mode: 'off', fixed: false, local: false, address: 'https://a.intern', auth: 'none', state: 'off', editable: false },
] };

let html = ctx.faehSide();
check(html.includes('Skills') && html.includes('Konnektoren') && html.includes('<span class="count">2</span>') && html.includes('<span class="count">4</span>') && !html.includes('chev'), 'menu', html);

// The list of the skills: »Neu«, the tabs, per row the origin, the level and »Öffnen«.
html = ctx.faehPage('skills');
check(html.includes('id="f-new"') && ['Alle', 'Eigene', 'Vorgegeben', 'Aus', 'Auf Anfrage', 'Immer dabei', 'Öffnen'].every((w) => html.includes('>' + w + '<')), 'skills list', html);
check(count(html, 'list-row') === 2 && count(html, ' disabled') === 1, 'skills rows, the fixed one locked', html);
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

// A given skill: description and version as text, nothing to change.
html = ctx.skillPage('office-files');
check(html.includes('Version') && html.includes('0.19.1') && html.includes('Anleitung') && !html.includes('<input') && !html.includes('Entfernen') && !html.includes('Bearbeiten') && !html.includes('Agenten'), 'given skill', html);
check(html.includes('i lock') && count(html, 'data-fmode=') === 3 && count(html, ' disabled') === 3, 'fixed level', html);
check(!html.includes(bad), 'the text is escaped', html);
// An own skill: name, description, folder, »Bearbeiten«, »Entfernen«.
html = ctx.skillPage('kredit');
check(['Name', 'Beschreibung', 'Ordner'].every((w) => html.includes('<label>' + w + '</label>')) && html.includes('~/cfg/skills/kredit') && html.includes('id="fs-open"') &&
  html.includes('id="fs-edit"') && html.includes('id="f-remove"') && !html.includes('Version') && !html.includes(' disabled'), 'own skill', html);
check(!html.includes(bad), 'the description is escaped', html);
check(ctx.skillPage('fehlt').includes('Diesen Skill gibt es nicht mehr.'), 'a skill that is gone');

// A given connector: only texts; signed in, »Abmelden« is drawn but waits for wave 2.
html = ctx.connectorPage('kern');
check(html.includes('pill-ok') && html.includes('Verbunden') && html.includes('https://kern.intern/x') && !html.includes('<input') && !html.includes('<select') && !html.includes('Entfernen'), 'given connector', html);
check(html.includes('id="fc-logout" disabled') && html.includes('<label>Angemeldet</label>'), 'Abmelden waits', html);
// An own one with sign-in: all fields, »Anmelden« drawn and waiting.
html = ctx.connectorPage('tickets');
check(['Name', 'Beschreibung', 'Art', 'Adresse', 'Angemeldet'].every((w) => html.includes('<label>' + w + '</label>')) && html.includes('Anmeldung nötig') &&
  html.includes('id="fc-login" disabled') && html.includes('Im Browser anmelden') && html.includes('id="f-remove"') && !html.includes('Erneut verbinden'), 'own connector', html);
check(!html.includes(bad), 'the name is escaped', html);
// A program with a key that is not reachable: the key field without the key, »Erneut verbinden«.
html = ctx.connectorPage('notizen');
check(html.includes('<label>Programm</label>') && html.includes('<label>Schlüssel</label>') && html.includes('type="password"') && html.includes('id="fc-key-save"') &&
  html.includes('Erneut verbinden') && html.includes('Nicht erreichbar') && !html.includes('Im Browser anmelden'), 'program with key', html);
// Switched off: no state; not allowed to change: texts.
html = ctx.connectorPage('aus');
check(!html.includes('pill') && !html.includes('<input') && html.includes('Nicht nötig'), 'switched off', html);
// »Art« switched, the address not typed yet.
ctx.state.faeh.draft = { id: 'tickets', local: true, auth: 'none', address: '' };
html = ctx.connectorPage('tickets');
check(html.includes('<label>Programm</label>') && !html.includes('https://t.intern/x') && !html.includes('Im Browser anmelden'), 'draft of the kind', html);

// Nothing of the inside in any page.
const all = [ctx.faehSide(), ctx.faehPage('skills'), ctx.faehPage('connectors'), ctx.skillPage('kredit'), ctx.skillPage('office-files'), ctx.connectorPage('kern'), ctx.connectorPage('notizen')].join('\n');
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
	for _, text := range []string{capFailed, capFixed, skillGone, connectorGone, connectorForbidden, errTooLarge.Error()} {
		for _, word := range []string{"MCP", "Server", "JSON", "opencode", "SKILL"} {
			if strings.Contains(text, word) {
				t.Errorf("%q names %s", text, word)
			}
		}
	}
}
