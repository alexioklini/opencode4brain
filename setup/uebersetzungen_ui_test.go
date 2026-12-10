package main

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// ueUIHarness loads ui/uebersetzungen.js into a bare Node context with stand-ins for the window's
// helpers (esc, icon, tile, pageHead, …) and checks the entry on the left, the page and a request.
const ueUIHarness = `
const vm = require('vm'), fs = require('fs');
const calls = [];
const ctx = {
  console, JSON, Promise, Object, Array, String, Math, setTimeout,
  state: { view: { kind: 'uebersetzungen' } },
  esc: (s) => String(s == null ? '' : s).replace(/[&<>"]/g, (c) => '&#' + c.charCodeAt(0) + ';'),
  icon: (n) => '<i ' + n + '>', tile: (n) => '<t ' + n + '>',
  pageHead: (t, s, a) => '<h1>' + t + '</h1>' + (a || ''),
  isView: (k) => ctx.state.view.kind === k, ago: () => 'vorhin', shortPath: (p) => p, baseName: (p) => p.split('/').pop(),
  drawSide() {}, redrawPage() { ctx.redraws = (ctx.redraws || 0) + 1; }, toast() {}, $: () => null, store: () => '',
  api: (method, path, body) => { calls.push([method, path, body]); return Promise.resolve(path === 'uebersetzungen/start' ? { id: 'j1', kind: 'text', state: 'running' } : {}); },
};
vm.createContext(ctx);
vm.runInContext(fs.readFileSync(process.argv[2], 'utf8'), ctx);
const check = (cond, msg) => { if (!cond) { console.log('FAIL ' + msg); process.exitCode = 1; } };
(async () => {
  // Without the plugin no entry; with it one, without internals.
  check(ctx.ueSide() === '', 'no entry before loading');
  ctx.state.ue = { installed: false };
  check(ctx.ueSide() === '', 'no entry without the plugin');
  ctx.state.ue = { installed: true, settings: { target: 'en' }, languages: [{ code: 'de', name: 'Deutsch' }, { code: 'en', name: 'Englisch' }],
    models: [], jobs: [{ id: 'a', kind: 'text', state: 'done', title: 'Hallo', from: 'de', to: 'en', input: 'Hallo', result: 'Hello' }] };
  const side = ctx.ueSide();
  check(side.includes('Übersetzungen') && side.includes('data-go="uebersetzungen"'), 'entry ' + side);
  const page = ctx.uePage();
  for (const word of ['Text übersetzen', 'Text verbessern', 'Audio', 'Dokumente', 'Glossar', 'Sprache erkennen', 'Anrede automatisch', 'Beim Tippen', 'Verlauf', 'Hallo']) check(page.includes(word), 'page has ' + word);
  for (const word of ['apple', 'router', 'Modell', 'PII', 'JSON', 'opencode', 'lokal']) check(!page.includes(word), 'no internals: ' + word);
  // A text goes with its languages, style and address; the job shows at once.
  const d = ctx.ueState();
  d.tab = 'text'; d.text = 'Guten Tag'; d.from = 'de'; d.to = 'en'; d.style = 'formell'; d.formality = 'sie';
  await ctx.ueStart();
  const start = calls.find((c) => c[1] === 'uebersetzungen/start');
  check(start && JSON.stringify(start[2]) === JSON.stringify({ ue: { kind: 'text', from: 'de', to: 'en', style: 'formell', formality: 'sie', text: 'Guten Tag' } }), 'request ' + JSON.stringify(start));
  check(d.job === 'j1' && ctx.state.ue.jobs[0].id === 'j1', 'job kept');
  check(ctx.uePage().includes('Wird bearbeitet'), 'running shown');
  // Typed live, the next state replaces the live one before it.
  ctx.state.ue.jobs[0] = { id: 'j1', kind: 'text', state: 'done', live: true, input: 'Guten Tag', result: 'Good day' };
  calls.length = 0;
  await ctx.ueStart(true);
  check(calls[0][2].ue.live === true && calls[0][2].ue.replace === 'j1', 'live ' + JSON.stringify(calls[0]));
  // While a button is pressed the page is not drawn anew (its click would be lost); on release it is.
  ctx.redraws = 0;
  ctx.uePress.down = true;
  ctx.ueRedraw(); ctx.ueRedraw();
  check(ctx.redraws === 0 && ctx.uePress.waiting, 'no redraw while pressed');
  ctx.ueRelease();
  await new Promise((r) => setTimeout(r, 5));
  check(ctx.redraws === 1 && !ctx.uePress.waiting && !ctx.uePress.down, 'one redraw on release ' + ctx.redraws);
  ctx.ueRelease();
  await new Promise((r) => setTimeout(r, 5));
  check(ctx.redraws === 1, 'a release without a held redraw draws nothing');
  // Changes of an improved text: removed words struck, new ones marked.
  const diff = ctx.ueDiff('Das ist ein gutes Text.', 'Das ist ein guter Text.');
  check(diff === 'Das ist ein <del>gutes</del><ins>guter</ins> Text.', 'diff ' + diff);
  check(ctx.ueDiff('a b', 'a b') === 'a b', 'no change');
  // Subtitles from the times of the transcript.
  check(ctx.ueSrt({ segments: [{ start: 0, end: 1.5, text: 'Hallo' }, { start: 61.25, end: 3725, text: 'Tschüss' }] }) ===
    '1\n00:00:00,000 --> 00:00:01,500\nHallo\n\n2\n00:01:01,250 --> 01:02:05,000\nTschüss\n', 'srt');
  // The glossary tab lists the terms.
  ctx.state.ue.settings.glossary = [{ source: 'Kreditakte', target: 'loan file', lang: 'en' }];
  d.tab = 'glossar'; d.glossary = null;
  const g = ctx.uePage();
  check(g.includes('value="Kreditakte"') && g.includes('value="loan file"') && g.includes('Feste Übersetzungen'), 'glossary');
  d.tab = 'text';
  // Audio without translating sends no target language.
  calls.length = 0;
  d.tab = 'audio'; d.file = '/a/memo.m4a'; d.translate = false;
  await ctx.ueStart();
  check(calls[0][2].ue.to === '' && calls[0][2].ue.file === '/a/memo.m4a', 'audio ' + JSON.stringify(calls[0]));
  // Lokal or Cloud: offered only with a cloud model (the app sends none without the PII protection),
  // chosen for one job, then Lokal again; never while typing.
  d.tab = 'text'; d.text = 'Frau Huber'; d.job = '';
  check(!ctx.uePage().includes('data-ue-where'), 'no choice without cloud models');
  ctx.state.ue.cloud_models = [{ id: 'c1', name: 'Cloud A' }];
  const both = ctx.uePage();
  check(both.includes('data-ue-where="lokal"') && both.includes('data-ue-where="cloud"'), 'choice shown');
  for (const word of ['PII', 'router', 'Platzhalter']) check(!both.includes(word), 'no internals: ' + word);
  d.where = 'cloud';
  check(!ctx.uePage().includes('Beim Tippen'), 'no live typing with cloud');
  calls.length = 0;
  await ctx.ueStart(true);
  check(calls[0][2].ue.where === undefined, 'live never cloud');
  d.where = 'cloud'; calls.length = 0;
  await ctx.ueStart();
  check(calls[0][2].ue.where === 'cloud' && d.where === '', 'cloud for one job ' + JSON.stringify(calls[0]));
  // A live recording shows its text, what may still change in grey; a running file job can be cancelled.
  d.tab = 'audio'; d.job = 'r1';
  ctx.state.ue.jobs = [{ id: 'r1', kind: 'audio', state: 'running', recording: true, input: 'Guten Morgen', pending: 'zusammen' }];
  const rec = ctx.uePage();
  check(rec.includes('Guten Morgen') && rec.includes('<span class="muted">zusammen</span>'), 'live text ' + rec);
  ctx.state.ue.jobs = [{ id: 'r2', kind: 'audio', state: 'running', phase: 'Wird in Text umgewandelt', progress: 0.4 }];
  d.job = 'r2';
  const run = ctx.uePage();
  check(run.includes('40 %') && run.includes('data-ue-cancel="r2"'), 'progress and cancel');
  d.tab = 'dokument'; d.file = '';
  check(ctx.uePage().includes('Bild'), 'pictures offered');
  console.log(process.exitCode ? 'failed' : 'ok');
})();
`

func TestUebersetzungenPage(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("no node")
	}
	harness := t.TempDir() + "/harness.js"
	if err := os.WriteFile(harness, []byte(ueUIHarness), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("node", harness, "ui/uebersetzungen.js").CombinedOutput()
	if err != nil || !strings.HasSuffix(strings.TrimSpace(string(out)), "ok") {
		t.Fatalf("%v\n%s", err, out)
	}
}
