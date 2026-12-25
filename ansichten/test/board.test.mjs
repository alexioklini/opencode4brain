// Tests for board.js (cd ansichten && node --test test/): expressions as in Go and ansichten.py
// (test/boards/expressions.json), German formats, and every valid page of the model test
// drawn with a small DOM of its own (no npm package).
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync, readdirSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import vm from 'node:vm';

const here = dirname(fileURLToPath(import.meta.url));
const boards = join(here, 'boards');

// board.js as the window loads it: a plain script that sets BrainBoard.
const sandbox = {};
vm.runInNewContext(readFileSync(join(here, '..', 'skills', 'brain-ansichten', 'ui', 'board.js'), 'utf8'), sandbox, { filename: 'board.js' });
const B = sandbox.BrainBoard;

// ---------------------------------------------------------------- a minimal DOM

class Text {
  constructor(doc, data) { this.ownerDocument = doc; this.nodeType = 3; this.data = String(data); this.parentNode = null; }
  get textContent() { return this.data; }
  set textContent(v) { this.data = String(v); }
}

class Element {
  constructor(doc, tag, ns) {
    this.ownerDocument = doc;
    this.nodeType = 1;
    this.tagName = tag.toUpperCase();
    this.namespaceURI = ns || 'http://www.w3.org/1999/xhtml';
    this.childNodes = [];
    this.attributes = {};
    this.style = {};
    this.listeners = {};
    this.parentNode = null;
    this.className = '';
    this.value = '';
  }
  get children() { return this.childNodes.filter((c) => c.nodeType === 1); }
  get firstChild() { return this.childNodes[0] || null; }
  get lastChild() { return this.childNodes[this.childNodes.length - 1] || null; }
  appendChild(c) {
    if (!c || (c.nodeType !== 1 && c.nodeType !== 3)) throw new TypeError('appendChild: no node');
    if (c.parentNode) c.parentNode.childNodes.splice(c.parentNode.childNodes.indexOf(c), 1);
    c.parentNode = this;
    this.childNodes.push(c);
    return c;
  }
  append(...nodes) { nodes.forEach((n) => this.appendChild(typeof n === 'string' ? new Text(this.ownerDocument, n) : n)); }
  replaceChildren(...nodes) {
    this.childNodes.forEach((c) => { c.parentNode = null; });
    this.childNodes = [];
    nodes.forEach((n) => this.appendChild(n));
  }
  setAttribute(k, v) { this.attributes[k] = String(v); }
  getAttribute(k) { return k in this.attributes ? this.attributes[k] : null; }
  addEventListener(evt, fn) { (this.listeners[evt] ||= []).push(fn); }
  fire(evt, extra = {}) { (this.listeners[evt] || []).forEach((fn) => fn({ target: this, currentTarget: this, clientX: 0, clientY: 0, ...extra })); }
  get textContent() { return this.childNodes.map((c) => c.textContent).join(''); }
  set textContent(v) { this.replaceChildren(new Text(this.ownerDocument, v)); }
  set innerHTML(v) { throw new Error('innerHTML is not used'); }
}

class Document {
  constructor() { this.body = new Element(this, 'body'); }
  createElement(tag) { return new Element(this, tag); }
  createElementNS(ns, tag) { return new Element(this, tag, ns); }
  createTextNode(t) { return new Text(this, t); }
  getElementById() { return null; }
}

function all(node, pred, out = []) {
  if (node.nodeType === 1) {
    if (pred(node)) out.push(node);
    node.childNodes.forEach((c) => all(c, pred, out));
  }
  return out;
}
const byClass = (node, cls) => all(node, (n) => n.className.split(' ').includes(cls));
const byTag = (node, tag) => all(node, (n) => n.tagName === tag.toUpperCase());

function draw(board, data, state = {}) {
  const doc = new Document();
  const el = doc.createElement('div');
  doc.body.appendChild(el);
  const api = B.drawBoard(el, board, data, state);
  return { el, doc, state: api.state, api };
}

// sampleData: rows for datasets that bring none (their rows come with the run), from the column types.
function sampleData(board, n = 30) {
  let seed = 7;
  const rnd = () => (seed = (seed * 16807) % 2147483647) / 2147483647;
  const words = ['Linz', 'Wels', 'Steyr', 'Graz', 'Wien'];
  const out = {};
  for (const [name, ds] of Object.entries(board.data || {})) {
    if (Array.isArray(ds.rows) && ds.rows.length) continue;
    out[name] = Array.from({ length: n }, (_, i) => {
      const r = {};
      for (const [col, t] of Object.entries(ds.columns || {})) {
        const m = 1 + Math.floor(rnd() * 12), d = 1 + Math.floor(rnd() * 28);
        r[col] = {
          text: col === 'status' ? ['offen', 'genehmigt', 'abgelehnt'][i % 3] : words[Math.floor(rnd() * words.length)],
          number: Math.round(rnd() * 100), money: Math.round(rnd() * 400) * 1000, percent: Math.round(rnd() * 1000) / 10,
          date: `2026-${String(m).padStart(2, '0')}-${String(d).padStart(2, '0')}`, month: `2026-${String(m).padStart(2, '0')}`,
          datetime: `2026-${String(m).padStart(2, '0')}-${String(d).padStart(2, '0')}T08:30`, bool: rnd() > 0.5, tone: ['ok', 'warn', 'bad'][i % 3],
          mail: 'a1.QXJiZWl0' + i, termin: 'E1:' + i,
        }[t] ?? null;
      }
      return r;
    });
  }
  return out;
}

// ---------------------------------------------------------------- expressions

test('expressions evaluate as in Go (expressions.json)', () => {
  const spec = JSON.parse(readFileSync(join(boards, 'expressions.json'), 'utf8'));
  const env = { rows: spec.rows, inputs: spec.inputs };
  assert.ok(spec.cases.length >= 50);
  for (const c of spec.cases) {
    const got = B.evalExpr(c.expr, env);
    if (typeof c.want === 'number' && typeof got === 'number') {
      assert.ok(Math.abs(got - c.want) < 1e-9 * Math.max(1, Math.abs(c.want)), `${c.expr} = ${got}, want ${c.want}`);
    } else {
      assert.deepEqual(got, c.want, c.expr);
    }
  }
});

test('expressions: mistakes throw, rounding is half away from zero', () => {
  for (const bad of ['', 'count(', "'offen", '1 +', 'foo(1)', 'round()', 'a ; b', 'and']) {
    assert.throws(() => B.evalExpr(bad, {}), bad);
  }
  assert.equal(B.roundHalfAway(0.5, 0), 1);
  assert.equal(B.roundHalfAway(-0.5, 0), -1);
  assert.equal(B.roundHalfAway(2.675, 2), 2.68);
  assert.equal(B.evalExpr('round(-1.005, 2)', {}), -1.01);
  assert.equal(B.evalExpr("'1e3' + 1", {}), 1001);
  assert.equal(B.evalExpr('$x', { inputs: {} }), null);
  assert.equal(B.evalExpr('42', {}), 42);
  assert.equal(B.evalExpr(1800000, {}), 1800000);
});

// ---------------------------------------------------------------- formats

test('German formats', () => {
  const f = B.formatValue;
  const cases = [
    [1234567.891, 'number', '1.234.567,89'],
    [-1234.5, 'number', '-1.234,5'],
    [0, 'number', '0'],
    [0.0042, 'number', '0,0042'],
    [2.345, 'number', '2,35'],
    [1245.3, 'money', '1.245,30 €'],
    [120000, 'money', '120.000 €'],
    [993.554, 'money', '993,55 €'],
    [12.5, 'percent', '12,5 %'],
    [2.45, 'percent', '2,45 %'],
    ['2026-12-01', 'date', '01.12.2026'],
    ['2026-11', 'month', '11.2026'],
    ['2026-12-01T08:05', 'datetime', '01.12.2026, 08:05'],
    [true, 'bool', 'ja'],
    [false, 'bool', 'nein'],
    ['bad', 'tone', 'kritisch'],
    ['ok', 'tone', 'in Ordnung'],
    [null, 'money', '–'],
    ['', 'text', '–'],
    [undefined, 'date', '–'],
    [2026, 'text', '2026'],
    [3.5, 'text', '3,5'],
    ['Steiner KG', 'text', 'Steiner KG'],
    ['5', 'money', '5 €'],
    [83333.33333, undefined, '83.333,33'],
  ];
  for (const [v, t, want] of cases) assert.equal(f(v, t), want, `${v} as ${t}`);
  assert.equal(B.formatShort(1250000, 'money'), '1,3 Mio. €');
  assert.equal(B.formatShort(120000, 'money'), '120 Tsd. €');
  assert.equal(B.formatShort(250, 'number'), '250');
});

// ---------------------------------------------------------------- pages

const files = readdirSync(join(boards, 'valid')).filter((f) => f.endsWith('.json')).sort();


test('all valid pages draw, every block in its place', () => {
  assert.equal(files.length, 20);
  for (const f of files) {
    const board = JSON.parse(readFileSync(join(boards, 'valid', f), 'utf8'));
    for (const data of [undefined, sampleData(board)]) {
      const { el } = draw(board, data);
      const text = el.textContent;
      assert.ok(!text.includes(B.FAIL), `${f}: ${text.slice(text.indexOf(B.FAIL) - 80, text.indexOf(B.FAIL) + 30)}`);
      assert.ok(text.includes(board.title), `${f}: title`);
      assert.equal(byTag(el, 'script').length, 0);
    }
  }
});

test('the page with every block (preview-all.json) draws, also its hidden tab and step', () => {
  const board = JSON.parse(readFileSync(join(boards, 'preview-all.json'), 'utf8'));
  const kinds = new Set();
  const walk = (list, implied) => (list || []).forEach((b) => {
    kinds.add(b.type || implied);
    walk(b.children); walk(b.tabs, 'tab'); walk(b.steps, 'step'); walk(b.buttons, 'button');
  });
  for (const f of files) {
    const page = JSON.parse(readFileSync(join(boards, 'valid', f), 'utf8'));
    walk(page.filters, 'filter');
    walk(page.layout);
  }
  walk(board.filters, 'filter');
  walk(board.layout);
  assert.equal(kinds.size, 23, 'together with the valid pages every block is drawn: ' + [...kinds].join(' '));
  for (const tab of [0, 1]) {
    for (const step of [0, 1]) {
      const { el } = draw(board, undefined, { tabs: { 'layout.1': tab }, steps: { 'layout.2': step }, previous: { antraege: [] } });
      assert.equal(byClass(el, 'bb-fail').length, 0, `tab ${tab} step ${step}`);
    }
  }
  const { el, state } = draw(board, undefined, { tabs: { 'layout.1': 1 } });
  const search = byTag(el, 'input').find((i) => i.type === 'search');
  search.value = 'huber';
  search.fire('input');
  const rows = byTag(byClass(el, 'bb-table')[0], 'tbody')[0].children;
  assert.ok(rows.length > 0 && rows.every((r) => r.textContent.includes('Huber')));
  assert.equal(state.filters.f_kunde, 'huber');
});

test('the data file of a run counts (data.json)', () => {
  const spec = JSON.parse(readFileSync(join(boards, 'data.json'), 'utf8'));
  const board = structuredClone(spec.board);
  board.layout.push({ type: 'kpi', label: 'Summe', value: 'sum(antraege.betrag)', format: 'money' },
    { type: 'table', data: 'kunden' });
  const { el } = draw(board, spec.cases[0].data);
  assert.match(el.textContent, /5 €/);
  assert.match(el.textContent, /Linz/);
});

test('a block that cannot be drawn says so, the rest stays', () => {
  const board = {
    board: 1, title: 'T', data: { a: { columns: { x: 'text', y: 'number' }, rows: [{ x: 'Linz', y: 3 }] } },
    layout: [
      { type: 'kpi', label: 'Summe', value: 'sum(a.y' },
      { type: 'nichts' },
      { type: 'chart', kind: 'pie', title: 'P', x: 'a.x' },
      { type: 'table', data: 'fehlt' },
      { type: 'kpi', label: 'Anzahl', value: 'count(a)' },
      'kein Objekt',
    ],
  };
  const { el } = draw(board);
  assert.equal(byClass(el, 'bb-fail').length, 5);
  assert.match(el.textContent, /Anzahl1/);
  const broken = draw('{"board": 1, "layout": ');
  assert.equal(broken.el.textContent, B.FAIL);
});

test('charts: shades of one colour, at most five series, the rest as »Weitere«', () => {
  const rows = [];
  for (const p of ['A', 'B', 'C', 'D', 'E', 'F', 'G']) for (const m of ['2026-01', '2026-02', '2026-03']) rows.push({ m, p, v: p.charCodeAt(0) });
  const board = {
    board: 1, title: 'T', data: { d: { columns: { m: 'month', p: 'text', v: 'money' }, rows } },
    layout: ['bar', 'stacked', 'line', 'area', 'donut'].map((kind) => ({ type: 'chart', kind, title: kind, x: kind === 'donut' ? 'd.p' : 'd.m', y: 'v', series: kind === 'donut' ? undefined : 'p' })),
  };
  const { el } = draw(board);
  assert.equal(byClass(el, 'bb-fail').length, 0);
  const legends = byClass(el, 'bb-legend');
  assert.equal(legends.length, 5);
  for (const l of legends) {
    assert.equal(byClass(l, 'bb-leg').length, 5);
    assert.match(l.textContent, /Weitere/);
  }
  const styles = all(el, (n) => n.attributes.style).map((n) => n.attributes.style).join(' ');
  assert.doesNotMatch(styles, /#[0-9a-f]{3,6}|rgb|--bb-(ok|warn|bad|link)/i, 'charts use only the shades of the accent');
  assert.match(styles, /stroke-dasharray:6 4/);
  assert.match(el.textContent, /01\.2026/);
});

test('a curve passes through every value and never swings beyond its neighbours', () => {
  const vals = [10, 10, 80, 20, 20, 90, 5];
  const rows = vals.map((v, i) => ({ m: '2026-0' + (i + 1), v }));
  const { el } = draw({ board: 1, title: 'T', data: { d: { columns: { m: 'month', v: 'number' }, rows } }, layout: [{ type: 'chart', kind: 'area', title: 'C', x: 'd.m', y: 'v' }] });
  const path = byTag(el, 'path').find((n) => n.attributes.class === 'bb-line').attributes.d;
  const p = path.match(/-?[\d.]+,-?[\d.]+/g).map((q) => q.split(',').map(Number));
  assert.equal(p.length, 1 + 3 * (vals.length - 1));
  const dots = byTag(el, 'circle').map((c) => [Number(c.attributes.cx), Number(c.attributes.cy)]);
  assert.deepEqual(p.filter((_, i) => i % 3 === 0), dots);
  // the control points stay between the two values: so does the curve
  for (let i = 0; i + 3 < p.length; i += 3) {
    const lo = Math.min(p[i][1], p[i + 3][1]) - 0.11, hi = Math.max(p[i][1], p[i + 3][1]) + 0.11;
    for (const q of [p[i + 1], p[i + 2]]) assert.ok(q[1] >= lo && q[1] <= hi, 'no peak that is not in the data');
  }
});

test('the sum in a ring gets smaller type when it is long', () => {
  const size = (v) => { const { el } = draw({ board: 1, title: 'T', data: { d: { columns: { a: 'text', v: 'money' }, rows: [{ a: 'x', v }, { a: 'y', v: 1 }] } }, layout: [{ type: 'chart', kind: 'donut', title: 'C', x: 'd.a', y: 'v' }] });
    const t = byTag(el, 'text')[0]; return [t.textContent, parseFloat((/font-size:([\d.]+)/.exec(t.attributes.style || '') || [0, 19])[1])]; };
  for (const v of [40, 55.5e6, 1214e6]) { const [text, px] = size(v); assert.ok(text.length * 0.56 * px <= 107 && px >= 11, text + ' ' + px); }
});

test('dates below a chart are left out where they do not fit, never cut', () => {
  const rows = Array.from({ length: 12 }, (_, i) => ({ m: '2026-' + String(i + 1).padStart(2, '0'), v: i + 1 }));
  const { el } = draw({ board: 1, title: 'T', data: { d: { columns: { m: 'month', v: 'number' }, rows } }, layout: [{ type: 'row', children: [{ type: 'chart', kind: 'line', title: 'C', x: 'd.m', y: 'v' }] }] });
  const labels = byTag(el, 'text').map((n) => n.textContent).filter((t) => /20/.test(t) && /\./.test(t));
  assert.ok(labels.length >= 2 && labels.every((t) => /^\d\d\.2026$/.test(t)), labels.join(' '));
});

test('a scale from 0 to 100 only for a part of a whole; the charts grow once', () => {
  const kpi = (value, format = 'percent') => {
    const { el } = draw({ board: 1, title: 'T', data: { d: { columns: { s: 'text', z: 'percent', a: 'number' }, rows: [{ s: 'x', z: 3.5, a: 1 }, { s: 'y', z: 4.5, a: 3 }] } }, layout: [{ type: 'kpi', label: 'K', value, format }] });
    assert.equal(byClass(el, 'bb-fail').length, 0, value);
    return byClass(el, 'bb-ticks').length ? byClass(el, 'bb-ticks')[0].childNodes.filter((n) => n.className === 'on').length : -1;
  };
  assert.equal(kpi("count(d, s = 'x') / count(d) * 100"), 16);
  assert.equal(kpi("round(sum(d.a, s = 'y') / sum(d.a) * 100, 1)"), 23);
  assert.equal(kpi("count(d, s = 'z') / count(d) * 100"), 0);
  assert.equal(kpi('avg(d.z)'), -1, 'an interest rate');
  assert.equal(kpi('(sum(d.a) - 3) / 3 * 100'), -1, 'a growth');
  assert.equal(kpi("count(d, s = 'x') / count(d) * 100", 'number'), -1);
  const { el, api } = draw({ board: 1, title: 'T', data: {}, layout: [{ type: 'text', text: 'x' }] });
  assert.equal(byClass(el, 'bb-first').length, 1);
  api.redraw();
  assert.equal(byClass(el, 'bb-first').length, 0);
});

test('months, weekdays and quarters as text stand in calendar order', () => {
  const cats = (values, kind = 'bar') => {
    const rows = values.map((m, i) => ({ m, v: i + 1 }));
    const { el } = draw({ board: 1, title: 'T', data: { d: { columns: { m: 'text', v: 'number' }, rows } }, layout: [
      { type: 'chart', kind, title: 'C', x: 'd.m', y: 'v' }, { type: 'table', data: 'd', columns: ['m'], sort: 'm' }] });
    assert.equal(byClass(el, 'bb-fail').length, 0);
    const cells = byTag(el, 'td').map((n) => n.textContent);
    const text = byClass(el, 'bb-card')[0].textContent;
    const at = cells.map((c) => text.indexOf(c));
    assert.ok(at.every((p) => p >= 0), 'every category stands in the chart: ' + text);
    assert.deepEqual(at, at.slice().sort((a, b) => a - b), 'chart and table in the same order: ' + text);
    return cells;
  };
  assert.deepEqual(cats(['März', 'April', 'Jänner', 'Februar', 'Mai']), ['Jänner', 'Februar', 'März', 'April', 'Mai']);
  assert.deepEqual(cats(['Feb 2027', 'Dez 2026', 'Jän 2027']), ['Dez 2026', 'Jän 2027', 'Feb 2027']);
  assert.deepEqual(cats(['Mi', 'Mo', 'So', 'Di']), ['Mo', 'Di', 'Mi', 'So']);
  assert.deepEqual(cats(['Q2 2026', 'Q1 2027', 'Q1 2026']), ['Q1 2026', 'Q2 2026', 'Q1 2027']);
  // one word that is no month: names, sorted as always
  assert.deepEqual(cats(['Mai', 'April', 'Huber']), ['April', 'Huber', 'Mai']);
});

test('inputs recompute kpis and letters; state stays for the next drawing', () => {
  const rechner = JSON.parse(readFileSync(join(boards, 'valid', 'a08-rhapsody.json'), 'utf8'));
  let changes = 0;
  const state = { onChange: () => changes++ };
  const { el } = draw(rechner, undefined, state);
  const rate = (z, n, b) => B.formatValue(B.evalExpr(`rate(${z}, ${n}, ${b})`, {}), 'money');
  assert.ok(el.textContent.includes(rate(3.8, 240, 200000)));
  const betrag = byTag(el, 'input').find((i) => i.type === 'number' && i.value === '200000');
  betrag.value = '100000';
  betrag.fire('input');
  assert.equal(state.values.betrag, 100000);
  assert.ok(el.textContent.includes(rate(3.8, 240, 100000)));
  assert.equal(changes, 1);
  const again = draw(rechner, undefined, state);
  assert.ok(again.el.textContent.includes(rate(3.8, 240, 100000)));

  const brief = JSON.parse(readFileSync(join(boards, 'valid', 'a10-rhapsody.json'), 'utf8'));
  const b = draw(brief);
  const letter = byClass(b.el, 'bb-letter')[0];
  assert.match(letter.textContent, /Sehr geehrte\(r\) Frau Petra Mayer/);
  assert.match(letter.textContent, /Neuer Zins: 2,45 % p\. a\./);
  assert.match(letter.textContent, /Gültig ab: 01\.01\.2027/);
  const name = byTag(b.el, 'input').find((i) => i.value === 'Petra Mayer');
  name.value = 'Anna Huber';
  name.fire('input');
  assert.match(letter.textContent, /Frau Anna Huber/);
  assert.match(b.el.textContent, /Anpassung0,35 %/);
});

test('filters narrow every block of their dataset and stay when opened again', () => {
  const board = JSON.parse(readFileSync(join(boards, 'valid', 'a03-rhapsody.json'), 'utf8'));
  const state = {};
  const { el } = draw(board, undefined, state);
  const rowsBefore = byTag(byClass(el, 'bb-table')[0], 'tr').length;
  const chip = byClass(el, 'bb-chip').find((c) => c.textContent === 'Festgeld');
  chip.fire('click');
  assert.deepEqual([...state.filters.produktfilter], ['Festgeld']);
  const rowsAfter = byTag(byClass(el, 'bb-table')[0], 'tr').length;
  assert.equal(rowsAfter, 1 + 6);
  assert.ok(rowsBefore > rowsAfter);
  const again = draw(board, undefined, state);
  assert.equal(byClass(again.el, 'bb-chip').find((c) => c.textContent === 'Festgeld').className, 'bb-chip on');
  assert.equal(byTag(byClass(again.el, 'bb-table')[0], 'tr').length, 7);

  // a filter in filters and in the layout is drawn once
  const canto = JSON.parse(readFileSync(join(boards, 'valid', 'a01-canto.json'), 'utf8'));
  const c = draw(canto, sampleData(canto));
  assert.equal(byClass(c.el, 'bb-filters').length, 0);
  assert.equal(all(c.el, (n) => n.className === 'bb-f' && n.textContent.startsWith('Filiale')).length, 1);
  const sel = byTag(c.el, 'select')[0] || null;
  const chips = byClass(c.el, 'bb-chip');
  if (chips.length) chips[0].fire('click'); else { sel.value = sel.childNodes[1].value; sel.fire('change'); }
  assert.equal(c.state.filters.f_filiale.length, 1);
});

test('buttons, sources and table rows call back', () => {
  const calls = [];
  const state = {
    onSubmit: (b, v) => calls.push(['submit', b.label, b.action, v]),
    onOpen: (doc, page) => calls.push(['open', doc, page]),
    onAsk: (text) => calls.push(['ask', text]),
  };
  const form = JSON.parse(readFileSync(join(boards, 'valid', 'a05-rhapsody.json'), 'utf8'));
  const { el } = draw(form, undefined, state);
  const boxes = byTag(el, 'input').filter((i) => i.type === 'checkbox');
  boxes[0].checked = false;
  boxes[0].fire('change');
  all(el, (n) => n.tagName === 'BUTTON' && n.textContent === 'Ausführen')[0].fire('click');
  const [, label, action, values] = calls.pop();
  assert.equal(label, 'Ausführen');
  assert.equal(action, 'send');
  assert.equal(values.freigabe.length, 4);

  const vergleich = JSON.parse(readFileSync(join(boards, 'valid', 'a06-rhapsody.json'), 'utf8'));
  const v = draw(vergleich, undefined, state);
  byClass(v.el, 'bb-source')[0].fire('click');
  assert.deepEqual(calls.pop(), ['open', 'rahmenvertrag_2026.pdf', 2]);
  const old = byClass(v.el, 'bb-old').map((n) => n.textContent);
  assert.ok(old.includes('1.500.000'), old.join('|'));

  const fristen = JSON.parse(readFileSync(join(boards, 'valid', 'a02-rhapsody.json'), 'utf8'));
  const f = draw(fristen, undefined, state);
  byClass(f.el, 'bb-ask')[0].fire('click');
  assert.deepEqual(calls.pop(), ['ask', 'Wie ist der Stand des Vorgangs „Widerrufsfrist Ratenkredit“ bei Mayer, Petra (Frist 06.12.2026)?']);
  assert.equal(byClass(f.el, 'bb-pill-bad').length, 2);
});

test('mail and termin columns: a button opens the item, not the question of the row', () => {
  const calls = [];
  const page = { board: 1, title: 'Post', data: { m: { columns: { betreff: 'text', mail: 'mail', termin: 'termin' },
    rows: [{ betreff: 'Angebot', mail: 'a1.QXJi', termin: null }, { betreff: 'Termin', mail: null, termin: 'E1:U2/x' }] } },
    layout: [{ type: 'table', data: 'm', ask: 'Was steht in {betreff}?' }] };
  const { el } = draw(page, undefined, { onOpen: (doc, p) => calls.push(['open', doc, p]), onAsk: (q) => calls.push(['ask', q]) });
  const buttons = byClass(el, 'bb-open');
  assert.deepEqual(buttons.map((b) => b.textContent), ['Mail öffnen', 'Termin öffnen']);
  assert.equal(byTag(el, 'th').map((t) => t.textContent).join('|'), 'Betreff||');
  buttons[0].fire('click', { stopPropagation() { calls.push(['stopped']); } });
  buttons[1].fire('click', { stopPropagation() {} });
  assert.deepEqual(calls, [['stopped'], ['open', 'brain-mail:mail/a1.QXJi', null], ['open', 'brain-mail:termin/E1:U2/x', null]]);
  // without a way to open (a page drawn elsewhere) the cell stays empty
  assert.equal(byClass(draw(page).el, 'bb-open').length, 0);
});

test('quiz, steps, tabs and edit tables keep their state', () => {
  const quiz = JSON.parse(readFileSync(join(boards, 'valid', 'a09-rhapsody.json'), 'utf8'));
  const state = {};
  const q = draw(quiz, undefined, state);
  byClass(q.el, 'bb-opt')[0].fire('click');
  assert.match(q.el.textContent, /Nicht ganz\./);
  assert.equal(byClass(draw(quiz, undefined, state).el, 'wrong').length, 1);

  const board = {
    board: 1, title: 'T',
    layout: [
      { type: 'tabs', tabs: [{ label: 'Eins', children: [{ type: 'text', text: 'erster' }] }, { label: 'Zwei', children: [{ type: 'text', text: 'zweiter' }] }] },
      { type: 'steps', steps: [{ title: 'A', children: [{ type: 'input', id: 'n', label: 'N', kind: 'number', value: 1 }] }, { title: 'B', children: [{ type: 'kpi', label: 'Doppelt', value: '$n * 2' }] }] },
    ],
  };
  const st = {};
  const d = draw(board, undefined, st);
  assert.match(d.el.textContent, /erster/);
  all(d.el, (n) => n.tagName === 'BUTTON' && n.textContent === 'Zwei')[0].fire('click');
  assert.match(d.el.textContent, /zweiter/);
  all(d.el, (n) => n.tagName === 'BUTTON' && n.textContent === 'Weiter')[0].fire('click');
  assert.match(d.el.textContent, /Doppelt2/);
  assert.deepEqual(Object.values(st.tabs), [1]);

  const edit = JSON.parse(readFileSync(join(boards, 'valid', 'a07-rhapsody.json'), 'utf8'));
  const e = draw(edit);
  assert.equal(byClass(e.el, 'bb-bad').length, 2);
  const cellInput = byClass(e.el, 'bb-bad')[0].childNodes[0];
  cellInput.value = '355,28';
  cellInput.fire('input');
  assert.equal(byClass(e.el, 'bb-bad').length, 1);
  assert.equal(e.state.values.korrekturen[4].wert, '355,28');
});

test('a chart without y: one row per x and the title names the column of numbers → that column', () => {
  const page = (title, rows, extra) => ({ board: 1, title: 'T', data: { d: { columns: { m: 'text', umsatz: 'money', kosten: 'money' }, rows } },
    layout: [{ type: 'chart', kind: 'bar', title, x: 'd.m', ...extra }] });
  const once = [{ m: 'A', umsatz: 1111, kosten: 5 }, { m: 'B', umsatz: 2222, kosten: 6 }];
  const text = (p) => { const { el } = draw(p); return el.textContent; };
  assert.match(text(page('Umsatz je Filiale', once)), /€/);
  assert.doesNotMatch(text(page('Je Filiale', once)), /€/, 'no column named: counted as before');
  assert.doesNotMatch(text(page('Umsatz und Kosten', once)), /€/, 'two named: counted');
  assert.doesNotMatch(text(page('Umsatz je Filiale', once, { agg: 'count' })), /€/, 'counting asked for');
  assert.doesNotMatch(text(page('Umsatz je Filiale', once.concat([{ m: 'A', umsatz: 3333, kosten: 1 }]))), /€/, 'several rows per x: counted');
});
