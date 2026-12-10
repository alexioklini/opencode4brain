/* Brain-Agent – »Wissen«: the collections of the wiki plugin (wissen.go). Loaded before app.js,
   whose helpers ($, esc, api, sheet, go, …) it uses when its functions are called.

   One kind of collection: its sources (folders with filters, single files) are listed always;
   summaries are written for the chosen kinds of files or single files, and only on request – the
   app opens a chat with the task. The page of a collection shows its files with the state of
   their summary, its sources, a trial search, when it is brought up to date and the rights.
   Above a chat, »Wissen« shows and switches the collections of that chat (wiki.py chat). */
'use strict';

var W_MODES = [['always', 'Immer dabei'], ['on-demand', 'Auf Anfrage']];
var W_SCOPE = { private: 'Eigene', shared: 'Eigene', global: 'Für alle', team: 'Team' };
var W_KINDS = [['pdf', 'PDF'], ['word', 'Word'], ['excel', 'Excel'], ['ppt', 'PowerPoint'], ['mail', 'E-Mails'],
  ['text', 'Texte'], ['image', 'Bilder'], ['code', 'Programmcode']];
var W_KIND_NAME = {};
W_KINDS.forEach(function (k) { W_KIND_NAME[k[0]] = k[1]; });
var W_TYPEMODES = [['all', 'Alle Dateiarten'], ['only', 'Nur diese Dateiarten'], ['except', 'Alle außer diesen']];
var W_ST = { ok: 'Aktuell', old: 'Veraltet', miss: 'Fehlt', none: '–' };
var W_FILTERS = [['', 'Alle'], ['ok', 'Aktuell'], ['old', 'Veraltet'], ['miss', 'Fehlt'], ['none', 'Ohne Zusammenfassung']];
var W_MISSING = 'Wissen ist noch nicht eingerichtet.'; // as wissen.go errWikiMissing
var W_PLANS = [['manual', 'Von Hand', ''], ['daily', 'Täglich', '0 12 * * *'], ['weekly', 'Wöchentlich', '0 12 * * 1']];
// After a scheduled sync: summarise nothing, the new files, or the new and the outdated ones.
var W_AFTER = [['', 'Nein'], ['new', 'Neue Dateien'], ['all', 'Neue und veraltete Dateien']];
// The model of those summaries; the first is the default.
var W_MODELS = [['canto-4', 'Canto 4 (lokal)'], ['rhapsody-4.1', 'Rhapsody 4.1 (Cloud)']];

// ---- data ------------------------------------------------------------------------------------

function loadWissen() {
  return api('GET', 'wissen').then(function (res) { state.wissen = res; state.wissenError = ''; state.wjobs = res.jobs || []; })
    .catch(function (e) { state.wissen = state.wissen || { wikis: [] }; state.wissenError = e.message; })
    .then(function () { drawSide(); redrawPage(['wissens', 'wiki']); });
}
// Every load gets a number: an answer that comes after a later one was asked for is dropped, so a
// slow load started before a change cannot show the old state again (stable 63: »Automatisch
// aktualisieren« needed a second click).
var wdSeq = 0;
function loadWikiDetail(name) {
  var seq = ++wdSeq;
  return api('POST', 'wissen/detail', { wissen: { name: name } }).then(function (d) {
    if (seq !== wdSeq) return;
    state.wd = d; state.wdError = '';
    var f = state.wf;
    if (!f || f.name !== name) state.wf = { name: name, status: '', q: '', sel: {} };
    if (!state.wf.status && !state.wf.q) takeFiles(state.wf, d.files, false);
    else loadFiles(false);
  }).catch(function (e) { if (seq === wdSeq) { state.wd = null; state.wdError = e.message; } })
    .then(function () { if (seq === wdSeq && isView('wiki', name)) redrawPage(['wiki']); });
}
function takeFiles(f, res, more) {
  res = res || {};
  f.rows = more ? (f.rows || []).concat(res.files || []) : (res.files || []);
  f.total = res.total || 0;
  if (res.counts && !f.status && !f.q) f.counts = res.counts;
  else if (!f.counts && res.counts) f.counts = res.counts;
}
// The files of the open collection as filtered; more: the next page.
function loadFiles(more) {
  var f = state.wf;
  if (!f) return Promise.resolve();
  var name = f.name, seq = (f.seq || 0) + 1;
  f.seq = seq;
  f.busy = true;
  return api('POST', 'wissen/files', { wissen: { name: name, status: f.status, query: f.q, offset: more ? (f.rows || []).length : 0, limit: 25 } })
    .then(function (res) { if (state.wf === f && f.seq === seq) takeFiles(f, res, more); })
    .catch(function (e) { toast(e.message); })
    .then(function () { f.busy = false; if (state.wf === f && isView('wiki', name)) drawFiles(); });
}
// While something runs only its progress is fetched; when it ends, everything anew.
function wissenEvent() {
  api('GET', 'wissen/jobs').then(function (res) {
    var before = {};
    (state.wjobs || []).forEach(function (j) { before[j.name] = j.running; });
    state.wjobs = res.jobs || [];
    var ended = state.wjobs.filter(function (j) { return before[j.name] && !j.running; });
    state.wjobs.forEach(function (j) { drawJob(j); });
    if (ended.length || state.wjobs.some(function (j) { return before[j.name] === undefined; })) {
      loadWissen();
      if (state.view.kind === 'wiki') loadWikiDetail(state.view.id);
      state.wchat = {};
      if (isView('chat') && !$('popup')) drawChatBar(state.view.id);
    }
    ended.forEach(function (j) {
      if (j.error) toast(j.error);
      else if (!(isView('wnew') && state.wnew && state.wnew.created === j.name)) toast('„' + j.name + '“ ist auf dem Stand.');
    });
  }).catch(function () { /* the next event tries again */ });
}
function wikiByName(name) { return ((state.wissen || {}).wikis || []).filter(function (w) { return w.name === name; })[0]; }
function jobOf(name) { return (state.wjobs || []).filter(function (j) { return j.name === name; })[0]; }
function wScope(w) { return w.managed ? (W_SCOPE[w.scope] || 'Zentral') : 'Eigene'; }
function wFiles(n) { return num.format(n || 0) + ((n || 0) === 1 ? ' Datei' : ' Dateien'); }
function wIcon(size) {
  return '<span class="w-ic" style="width:' + (size || 34) + 'px;height:' + (size || 34) + 'px">' + icon('book') + '</span>';
}
function wModeSelect(w, attr) {
  var mode = w.search === 'always' ? 'always' : 'on-demand';
  return '<select ' + attr + (w.managed ? ' disabled' : '') + '>' + W_MODES.map(function (m) {
    return '<option value="' + m[0] + '"' + (mode === m[0] ? ' selected' : '') + '>' + m[1] + '</option>';
  }).join('') + '</select>';
}
function wDate(iso) {
  if (!iso) return '–';
  var d = new Date(String(iso).length === 10 ? iso + 'T12:00:00' : iso);
  return isNaN(d) ? String(iso) : d.toLocaleDateString('de-DE', { day: '2-digit', month: '2-digit', year: 'numeric' });
}
function wDateTime(iso) {
  var d = new Date(iso);
  return isNaN(d) ? '' : d.toLocaleDateString('de-DE', { day: '2-digit', month: '2-digit', year: 'numeric' }) + ', ' + d.toLocaleTimeString('de-DE', { hour: '2-digit', minute: '2-digit' });
}
// wByName: collections by name, case and accents aside (as in »Wissen in diesem Chat«).
function wByName(a, b) { return a.name.localeCompare(b.name, 'de', { sensitivity: 'base' }) || a.name.localeCompare(b.name, 'de'); }
// wName: a name as typed, composed (macOS hands »ä« over as »a« + mark).
function wName(v) { v = String(v || '').trim(); return v.normalize ? v.normalize('NFC') : v; }
function baseName(p) { return String(p || '').split(/[\\/]/).filter(Boolean).pop() || p; }
function kindNames(kinds) { return (kinds || []).map(function (k) { return W_KIND_NAME[k] || k; }).join(', '); }
function toggleIn(list, v) { var i = list.indexOf(v); if (i >= 0) list.splice(i, 1); else list.push(v); }
function inside(dir, p) {
  var a = String(dir).replace(/[\\/]+$/, ''), b = String(p);
  return b.length > a.length && b.indexOf(a) === 0 && /[\\/]/.test(b.charAt(a.length));
}

// ---- left list -------------------------------------------------------------------------------

function wissenSide(searching) {
  var all = ((state.wissen || {}).wikis || []).slice().sort(wByName), q = state.q.trim().toLowerCase();
  var list = q ? all.filter(function (w) { return w.name.toLowerCase().indexOf(q) >= 0; }) : all;
  var open = state.open.wissen || (searching && list.length > 0);
  var html = section('wissen', 'book', 'amber', 'Wissen', state.wissen ? all.length : null, open);
  if (!open) return html;
  html += '<div class="sub-list">';
  if (!state.wissen) html += '<div class="empty"><span class="spinner small"></span></div>';
  else if (state.wissenError && !all.length) html += '<div class="empty">' + esc(state.wissenError) + '</div>';
  else if (!list.length) html += '<div class="empty">' + (searching ? 'Keine Treffer.' : 'Noch nichts angelegt.') + '</div>';
  list.forEach(function (w) {
    var job = jobOf(w.name);
    html += '<button class="item" data-wiki="' + esc(w.name) + '"' + (isView('wiki', w.name) ? ' aria-current="true"' : '') + '>' +
      '<span class="item-i">' + wIcon(24) + '</span><span class="item-main"><span class="item-title">' + esc(w.name) + '</span>' +
      '<span class="item-sub">' + (job && job.running ? 'wird aufgenommen …' : w.exists === false ? 'nicht erreichbar' : esc(wFiles(w.files))) + '</span></span></button>';
  });
  html += '<button class="item" data-go="wnew"' + (isView('wnew') ? ' aria-current="true"' : '') + '>' +
    '<span class="item-i"><span class="chat-i">' + icon('plus') + '</span></span><span class="item-main"><span class="item-title">Neu anlegen</span></span></button></div>';
  return html;
}
function bindWissenSide(root) {
  root.querySelectorAll('[data-wiki]').forEach(function (b) {
    b.onclick = function () { state.wd = null; state.wdError = ''; go({ kind: 'wiki', id: b.dataset.wiki }); };
  });
  root.querySelectorAll('[data-go="wnew"]').forEach(function (b) {
    b.onclick = function () { if (state.wnew && state.wnew.created) state.wnew = null; go({ kind: 'wnew' }); };
  });
}

// ---- the list --------------------------------------------------------------------------------

function wissensPage() {
  var head = pageHead('Wissen', '', '<button class="btn btn-primary" data-go="wnew">' + icon('plus') + 'Neu</button>');
  if (!state.wissen) return head + '<div class="loading small"><div class="spinner"></div></div>';
  var tab = state.wtab || '', all = (state.wissen.wikis || []).slice().sort(wByName);
  var rows = all.filter(function (w) {
    return !tab || (tab === 'own' ? !w.managed : tab === 'team' ? w.managed && w.scope === 'team' : w.managed && w.scope === 'global');
  });
  var tabs = '<div class="seg">' + [['', 'Alle'], ['own', 'Eigene'], ['team', 'Team'], ['global', 'Für alle']].map(function (t) {
    return '<button class="' + (t[0] === tab ? 'on' : '') + '" data-wtab="' + t[0] + '">' + t[1] + '</button>';
  }).join('') + '</div>';
  var list = rows.length ? '<div class="card list-card">' + rows.map(function (w) {
    var job = jobOf(w.name);
    var sub = wScope(w) + ' · ' + (w.exists === false ? 'nicht erreichbar' : wFiles(w.files));
    return '<div class="list-row w-row">' + wIcon() +
      // The name opens the collection too (a button: reachable with the keyboard).
      '<button class="list-main w-row-open" data-wiki="' + esc(w.name) + '"><b>' + esc(w.name) + '</b><span class="muted">' + esc(job && job.running ? 'wird aufgenommen …' : sub) + '</span></button>' +
      '<span class="list-side">' + wModeSelect(w, 'data-wmode="' + esc(w.name) + '" aria-label="Im Chat"') + '</span>' +
      '<button class="btn btn-sm" data-wiki="' + esc(w.name) + '">Öffnen</button></div>';
  }).join('') + '</div>'
    : '<div class="empty-card">' + tile('book', 'amber') + '<div><b>' + (tab ? 'Hier ist nichts.' : 'Noch nichts angelegt') + '</b></div></div>';
  var warn = (state.wissen.warnings || []).length ? '<div class="callout warn">' + icon('alert') + '<span>Nicht alles ist gerade erreichbar.</span></div>' : '';
  return head + (state.wissenError ? '<div class="callout err">' + esc(state.wissenError) + '</div>' : '') + warn + tabs + list;
}
function bindWissens() {
  bindPage();
  var main = $('main');
  bindWissenSide(main);
  main.querySelectorAll('[data-wtab]').forEach(function (b) { b.onclick = function () { state.wtab = b.dataset.wtab; drawPane(); }; });
  main.querySelectorAll('[data-wmode]').forEach(function (s) {
    s.onchange = function () { setMode(s.dataset.wmode, s.value); };
  });
}
function setMode(name, mode) {
  return api('POST', 'wissen/mode', { wissen: { name: name, search: mode } })
    .then(function () {
      var w = wikiByName(name);
      if (w) { w.search = mode; redrawPage(['wissens', 'wiki']); }  // at once, not after the reload
      toast('Gespeichert.'); state.wchat = {}; loadWissen(); if (isView('wiki', name)) loadWikiDetail(name); })
    .catch(function (e) { toast(e.message); loadWissen(); });
}

// ---- the filters of a folder source (new collection, »Ändern«) ------------------------------

// srcOpts: the switches of one folder; key marks them, so one page can hold several.
function srcOpts(x, key) {
  var k = ' data-src="' + key + '"';
  return '<div class="w-src-opts"><label class="switch"><input type="checkbox" data-wsub' + k + (x.recursive !== false ? ' checked' : '') + '>Unterordner</label>' +
    (x.exclude.length ? '<span class="chips">' + x.exclude.map(function (p, j) {
      return '<span class="chip w-chip-x" title="' + esc(p) + '">Ohne „' + esc(baseName(p)) + '“<button class="chip-x" data-wunskip="' + j + '"' + k + ' title="Entfernen">' + icon('x') + '</button></span>';
    }).join('') + '</span>' : '') +
    (x.recursive !== false ? '<button class="btn btn-sm btn-ghost" data-wskip' + k + '>' + icon('plus') + 'Ordner ausnehmen …</button>' : '') +
    '<select data-wtmode' + k + '>' + W_TYPEMODES.map(function (o) {
      return '<option value="' + o[0] + '"' + (x.types.mode === o[0] ? ' selected' : '') + '>' + o[1] + '</option>';
    }).join('') + '</select></div>' +
    (x.types.mode !== 'all' ? '<div class="w-src-opts chips">' + W_KINDS.map(function (t) {
      return '<button class="chip' + (x.types.kinds.indexOf(t[0]) >= 0 ? ' on' : '') + '" data-wtype="' + t[0] + '"' + k + '>' + t[1] + '</button>';
    }).join('') + '</div>' : '');
}
// bindSrcOpts: the switches change the source of their key; then redraw.
function bindSrcOpts(root, srcOf, redraw) {
  var each = function (sel, ev, fn) {
    root.querySelectorAll(sel).forEach(function (el) { el[ev] = function (e) { var x = srcOf(el.dataset.src); if (x) fn(x, el, e); }; });
  };
  each('[data-wsub]', 'onchange', function (x, el) { x.recursive = el.checked; if (!el.checked) x.exclude = []; redraw(); });
  each('[data-wtmode]', 'onchange', function (x, el) { x.types.mode = el.value; redraw(); });
  each('[data-wtype]', 'onclick', function (x, el) { toggleIn(x.types.kinds, el.dataset.wtype); redraw(); });
  each('[data-wunskip]', 'onclick', function (x, el) { x.exclude.splice(+el.dataset.wunskip, 1); redraw(); });
  each('[data-wskip]', 'onclick', function (x) {
    choose('folder').then(function (p) {
      if (!p) return;
      if (!inside(x.path, p)) { toast('Der Ordner liegt nicht in „' + baseName(x.path) + '“.'); return; }
      if (x.exclude.indexOf(p) < 0) x.exclude.push(p);
      redraw();
    }).catch(function (e) { toast(e.message); });
  });
}
function srcCheck(x) {
  return !x.file && x.types.mode !== 'all' && !x.types.kinds.length ? 'Bitte bei „' + baseName(x.path) + '“ mindestens eine Dateiart wählen.' : '';
}
function newSource(path, file) {
  return { path: path, file: !!file, recursive: true, exclude: [], types: { mode: 'all', kinds: [] } };
}
function srcBody(x) {
  var b = { path: x.path, file: x.file, recursive: x.recursive !== false, exclude: x.exclude, types: x.types };
  if (typeof x.max_size === 'number') b.max_size = x.max_size;
  return b;
}

// ---- new -------------------------------------------------------------------------------------

function wnewState() {
  return state.wnew || (state.wnew = { name: '', named: false, suggested: '', sources: [], where: '', whereSet: false,
    sum: 'none', kinds: ['pdf', 'word'], max: 50, open: false, created: '' });
}
function wnewName(n) { return n.named ? n.name : n.suggested; }
function wnewWhere(n) { return n.whereSet ? n.where : '~/Wissen/' + (wnewName(n) || '…'); }

function wnewPage() {
  var n = wnewState(), lock = n.created ? ' w-dim' : '';
  var src = n.sources.length ? n.sources.map(function (x, i) {
    return '<div class="w-src"><div class="w-src-top"><span class="w-src-ic">' + icon(x.file ? 'file' : 'folder') + '</span>' +
      '<span class="w-src-path" title="' + esc(x.path) + '">' + esc(shortPath(x.path)) + '</span>' +
      '<button class="btn btn-sm btn-ghost" data-wdel="' + i + '" title="Entfernen">' + icon('x') + '</button></div>' +
      (x.file ? '' : srcOpts(x, i)) + '</div>';
  }).join('') : '<div class="empty">Noch keine Quelle.</div>';
  var sum = '<div class="seg">' + [['none', 'Keine'], ['kinds', 'Für Dateiarten']].map(function (o) {
    return '<button data-wsum="' + o[0] + '" class="' + (n.sum === o[0] ? 'on' : '') + '">' + o[1] + '</button>';
  }).join('') + '</div>' + (n.sum === 'kinds' ? '<div class="chips">' + W_KINDS.map(function (k) {
    return '<button class="chip' + (n.kinds.indexOf(k[0]) >= 0 ? ' on' : '') + '" data-wkind="' + k[0] + '">' + k[1] + '</button>';
  }).join('') + '</div>' : '');
  return '<div class="w-narrow">' + pageHead('Neu anlegen', '', '', '<a class="link back" data-go="wissens" title="Zurück">' + icon('back') + '</a>') +
    '<div class="card w-card' + lock + '"><div class="field"><label for="wn-name">Name</label>' +
      '<input type="text" id="wn-name" value="' + esc(wnewName(n)) + '" spellcheck="false" autocomplete="off"></div>' +
      '<div class="field"><label for="wn-desc">Beschreibung</label><input type="text" id="wn-desc" value="' + esc(n.desc || '') +
      '" placeholder="Wofür ist diese Sammlung?" maxlength="200" autocomplete="off"></div></div>' +
    '<div class="card w-card' + lock + '"><h2>Quellen</h2><div class="w-sources">' + src + '</div>' +
      '<div class="w-src-foot"><button class="btn btn-sm" id="wn-folder">' + icon('folder') + 'Ordner …</button>' +
      '<button class="btn btn-sm" id="wn-file">' + icon('file') + 'Dateien …</button></div></div>' +
    '<div class="card w-card' + lock + '"><h2>Zusammenfassungen</h2>' + sum + '</div>' +
    '<div class="card w-card' + lock + '"><details id="wn-more"' + (n.open ? ' open' : '') + '><summary class="w-more">' + icon('chevron') + 'Weitere Einstellungen</summary><div class="w-more-in">' +
      '<div class="field"><label for="wn-where">Speicherort</label><div class="input-wrap">' +
        '<input type="text" id="wn-where" value="' + esc(wnewWhere(n)) + '" spellcheck="false" autocomplete="off">' +
        '<button class="btn btn-sm" id="wn-pick-where">Wählen …</button></div></div>' +
      '<div class="field"><label for="wn-max">Größere Dateien auslassen als</label><select id="wn-max" class="w-auto">' + [10, 50, 200, 0].map(function (v) {
        return '<option value="' + v + '"' + (v === n.max ? ' selected' : '') + '>' + (v ? v + ' MB' : 'keine Grenze') + '</option>';
      }).join('') + '</select></div>' +
    '</div></details></div>' +
    '<div class="callout err hidden" id="wn-err"></div>' +
    (n.created ? '<div class="card w-card" data-wjob="' + esc(n.created) + '" data-wjob-new="1">' + newJobHtml(n.created, jobOf(n.created)) + '</div>'
      : '<div class="w-actions"><button class="btn" data-go="wissens">Abbrechen</button><button class="btn btn-primary" id="wn-go">Anlegen</button></div>') +
    '</div>';
}
// newJobHtml: taking in after »Anlegen«, then what there is and what waits for a summary.
function newJobHtml(name, j) {
  if (!j || j.running) {
    var pct = j && j.total ? Math.round(j.done / j.total * 100) : 0;
    return '<b>Dateien werden aufgenommen …</b><div class="w-bar"><div style="width:' + pct + '%"></div></div>' +
      '<span class="muted">' + (j && j.total ? num.format(j.done) + ' von ' + num.format(j.total) + ' Dateien' + (j.file ? ' · ' + esc(j.file) : '') : 'Dateien werden gesucht …') + '</span>';
  }
  var r = j.result || {};
  return (j.error ? '<div class="callout err">' + icon('alert') + '<span>' + esc(j.error) + '</span></div>'
      : '<b>„' + esc(name) + '“ ist angelegt.</b><div class="muted w-gap">' + wFiles(r.files) + (r.pending ? ' · ' + num.format(r.pending) + ' zum Zusammenfassen vorgemerkt' : '') + '</div>') +
    '<div class="w-row-btns">' + (!j.error && r.pending ? '<button class="btn btn-primary" data-wnew-sum>' + icon('spark') + 'Jetzt zusammenfassen</button>' : '') +
    '<button class="btn" data-wnew-open>Öffnen</button></div>';
}
function bindNewJob(box) {
  var name = box.dataset.wjob;
  var s = box.querySelector('[data-wnew-sum]'), o = box.querySelector('[data-wnew-open]');
  if (s) s.onclick = function () {
    s.disabled = true;
    api('POST', 'wissen/write', { wissen: { name: name } }).then(function (c) { state.wnew = null; openRunChat({ session_id: c.id, title: 'Wissen: ' + name }); })
      .catch(function (e) { toast(e.message); s.disabled = false; });
  };
  if (o) o.onclick = function () { state.wnew = null; state.wd = null; state.wdError = ''; go({ kind: 'wiki', id: name }); };
}
function bindWnew() {
  var n = wnewState(), main = $('main');
  bindPage();
  bindWissenSide(main);
  var box = main.querySelector('[data-wjob-new]');
  if (box) bindNewJob(box);
  if (n.created) return;
  var keep = function () {
    var v = wName($('wn-name').value);
    if (v !== n.suggested) { n.name = v; n.named = !!v; }
    var w = $('wn-where').value.trim();
    if (w !== wnewWhere(n)) { n.where = w; n.whereSet = !!w; }
    n.max = +$('wn-max').value;
    n.open = $('wn-more').open;
  };
  var redraw = function () { keep(); var y = main.scrollTop; drawPane(); main.scrollTop = y; };
  var suggest = function () {
    var first = n.sources[0];
    if (n.named || !first) return;
    var p = first.file ? first.path.replace(/\.[A-Za-z0-9]{1,5}$/, '') : first.path;
    api('POST', 'wissen/suggest', { wissen: { folder: p } }).then(function (r) {
      if (n.named || !r.name) return;
      n.suggested = r.name;
      if ($('wn-name')) $('wn-name').value = r.name;
      if ($('wn-where') && !n.whereSet) $('wn-where').value = wnewWhere(n);
    });
  };
  var add = function (kind) {
    choose(kind).then(function (p) {
      if (!p) return;
      keep();
      if (!n.sources.some(function (x) { return x.path === p; })) n.sources.push(newSource(p, kind === 'file'));
      redraw();
      suggest();
    }).catch(function (e) { toast(e.message); });
  };
  $('wn-folder').onclick = function () { add('folder'); };
  $('wn-file').onclick = function () { add('file'); };
  main.querySelectorAll('[data-wdel]').forEach(function (b) {
    b.onclick = function () { n.sources.splice(+b.dataset.wdel, 1); if (!n.sources.length) n.suggested = ''; redraw(); suggest(); };
  });
  bindSrcOpts(main, function (k) { return n.sources[+k]; }, redraw);
  main.querySelectorAll('[data-wsum]').forEach(function (b) { b.onclick = function () { n.sum = b.dataset.wsum; redraw(); }; });
  main.querySelectorAll('[data-wkind]').forEach(function (b) { b.onclick = function () { toggleIn(n.kinds, b.dataset.wkind); redraw(); }; });
  $('wn-desc').oninput = function () { n.desc = $('wn-desc').value; };
  $('wn-name').oninput = function () {
    keep();
    if (!n.whereSet) $('wn-where').value = wnewWhere(n);
  };
  $('wn-pick-where').onclick = function () {
    choose('folder').then(function (p) { if (p) { keep(); n.where = p; n.whereSet = true; redraw(); } }).catch(function (e) { toast(e.message); });
  };
  $('wn-go').onclick = function () {
    keep();
    var err = $('wn-err'), name = wnewName(n);
    err.classList.add('hidden');
    var msg = !n.sources.length ? 'Bitte mindestens eine Quelle wählen.' : !name ? 'Bitte einen Namen angeben.'
      : n.sum === 'kinds' && !n.kinds.length ? 'Bitte mindestens eine Dateiart wählen.' : n.sources.map(srcCheck).filter(Boolean)[0] || '';
    if (msg) { err.textContent = msg; err.classList.remove('hidden'); return; }
    $('wn-go').disabled = true;
    api('POST', 'wissen/create', { wissen: { name: name, description: n.desc || '', sources: n.sources.map(srcBody), kinds: n.sum === 'kinds' ? n.kinds : [],
      where: n.whereSet ? n.where : '', max_size: n.max || 0 } }).then(function () {
      n.created = name;
      drawPane();
      loadWissen();
      wissenEvent();
    }).catch(function (e) { err.textContent = e.message; err.classList.remove('hidden'); $('wn-go').disabled = false; });
  };
}

// ---- one collection --------------------------------------------------------------------------

function jobHtml(j) {
  if (!j) return '';
  if (j.running) {
    var pct = j.total ? Math.round(j.done / j.total * 100) : 0;
    return '<div class="callout w-job"><span class="spinner small"></span><div style="flex:1"><b>' + (j.what === 'sync' ? 'Wird abgeglichen …' : 'Wird aufgenommen …') + '</b>' +
      '<div class="w-bar"><div style="width:' + pct + '%"></div></div><div class="muted small">' +
      (j.total ? num.format(j.done) + ' von ' + num.format(j.total) + ' Dateien' + (j.file ? ' · ' + esc(j.file) : '') : 'Dateien werden gesucht …') + '</div></div></div>';
  }
  if (j.error) return '<div class="callout err">' + icon('alert') + '<span>' + esc(j.error) + '</span></div>';
  return '';
}
function drawJob(j) {
  var box = document.querySelector('[data-wjob="' + CSS.escape(j.name) + '"]');
  if (!box) return;
  if (box.dataset.wjobNew) { box.innerHTML = newJobHtml(j.name, j); bindNewJob(box); }
  else box.innerHTML = jobHtml(j);
}

function wikiPage(name) {
  var w = wikiByName(name), d = state.wd && state.wd.name === name ? state.wd : null;
  var back = '<a class="link back" data-go="wissens" title="Zurück">' + icon('back') + '</a>';
  if (!w && state.wissen && !state.wissenError) return pageHead(esc(name), '', '', back) + '<div class="callout err">Diesen Eintrag gibt es nicht mehr.</div>';
  if (!d) {
    if (!state.wdError) loadWikiDetail(name);
    return pageHead(esc(name), '', '', back) + (state.wdError ? '<div class="callout err">' + esc(state.wdError) + '</div>' : '<div class="loading small"><div class="spinner"></div></div>');
  }
  w = w || { name: name, managed: false, search: d.status.search, scope: d.status.scope };
  var s = d.status || {}, perms = (d.permissions || {}).permissions || {}, mayWrite = perms.write !== false;
  // keep: syncs, summarises, plans and describes it – an own one with the right to change, a
  // team or global one only its Verantwortliche (the app asks the router).
  var keep = wKeeps(w, d);
  var f = state.wf || {}, counts = f.counts || s.counts || {}, todo = (counts.old || 0) + (counts.miss || 0);
  var last = s.last_sync || (s.last_import && s.last_import.created);
  var actions = (keep ? '<button class="btn" id="w-sync">' + icon('refresh') + 'Abgleichen</button>' +
      '<button class="btn btn-primary" id="w-sum"' + (todo ? '' : ' disabled') + '>' + icon('spark') + 'Zusammenfassen' + (todo ? ' (' + num.format(todo) + ')' : '') + '</button>' : '') +
    (!w.managed ? '<button class="btn btn-ghost" id="w-more" title="Mehr">' + icon('more') + '</button>' : '');
  var sub = last ? 'Abgeglichen ' + esc(wDateTime(last)) : (w.managed ? esc(wScope(w)) : '');
  if (w.managed) sub += (sub ? ' · ' : '') + wKeeper(w);
  var html = '<div class="w-wide">' + pageHead(esc(name), sub, actions, back + wIcon(44)) +
    '<div data-wjob="' + esc(name) + '">' + jobHtml(jobOf(name)) + '</div>';

  html += descCard(s.description || '', keep);
  html += '<div class="card w-card" id="wt-box">' + tilesHtml() + '</div>';
  if (!w.managed || keep) html += scheduleCard(d, keep);

  var mode = w.search === 'always' ? 'always' : 'on-demand';
  var kinds = wantKinds(name) || (d.summaries || {}).kinds || [];
  var fixed = !keep;
  html += '<div class="w-cols"><div class="card"><h2>Im Chat</h2><div class="seg w-seg">' + W_MODES.map(function (m) {
      return '<button data-wvis="' + m[0] + '" class="' + (mode === m[0] ? 'on' : '') + '"' + (w.managed ? ' disabled' : '') + '>' + m[1] + '</button>';
    }).join('') + '</div></div>' +
    '<div class="card"><h2>Zusammenfassen</h2><div class="chips w-kinds">' + W_KINDS.map(function (k) {
      return '<button class="chip' + (kinds.indexOf(k[0]) >= 0 ? ' on' : '') + '" data-wsk="' + k[0] + '"' + (fixed ? ' disabled' : '') + '>' + k[1] + '</button>';
    }).join('') + '</div></div></div>';

  html += sourcesCard(d, mayWrite && !w.managed);
  html += '<div class="card w-card" id="wf-box">' + filesHtml(keep) + '</div>';
  html += '<div class="card w-card"><h2>Probesuche</h2><div class="w-bar-row"><input type="search" id="wp-q" placeholder="Suchen">' +
    '<button class="btn btn-sm" id="wp-go">' + icon('search') + 'Suchen</button></div><div id="wp-out"></div></div>';
  if (!w.managed) html += '<div class="w-cols"><div></div>' + rightsCard(perms, d.permissions || {}) + '</div>';
  return html + '</div>';
}

function tilesHtml() {
  var f = state.wf || {}, c = f.counts || {};
  var total = (c.ok || 0) + (c.old || 0) + (c.miss || 0) + (c.none || 0);
  var t = function (key, label, val, cls) {
    return '<button class="tile w-tile ' + (val ? cls : '') + (f.status === key ? ' sel' : '') + '" data-wfilter="' + key + '"><span class="tile-label">' + label + '</span>' +
      '<span class="tile-value">' + num.format(val || 0) + '</span></button>';
  };
  return '<div class="tiles w-tiles">' + t('', 'Dateien', total, '') + t('ok', 'Aktuell', c.ok, 'w-t-ok') + t('old', 'Veraltet', c.old, 'w-t-warn') +
    t('miss', 'Fehlt', c.miss, 'w-t-err') + t('none', 'Ohne Zusammenfassung', c.none, '') + '</div>';
}

// srcText: the filters of a source in words.
function srcText(r) {
  var parts = [];
  if (!r.file) {
    parts.push(r.recursive === false ? 'Ohne Unterordner' : 'Mit Unterordnern');
    (r.exclude || []).forEach(function (p) { parts.push('ohne „' + baseName(p) + '“'); });
    var t = r.types || {};
    if (t.mode === 'only' && (t.kinds || []).length) parts.push('nur ' + kindNames(t.kinds));
    if (t.mode === 'except' && (t.kinds || []).length) parts.push('alle außer ' + kindNames(t.kinds));
  }
  if (r.files != null) parts.push(wFiles(r.files));
  if (r.unreadable) parts.push(num.format(r.unreadable) + ' ohne Text');
  return parts.join(' · ');
}
function sourcesCard(d, mayWrite) {
  var rows = (d.sources || {}).sources || [];
  return '<div class="card w-card"><h2>Quellen' + (mayWrite ? '<button class="btn btn-sm w-h2-btn" id="w-add">' + icon('plus') + 'Quelle …</button>' : '') + '</h2>' +
    (rows.length ? rows.map(function (r, i) {
      return '<div class="w-src-row"><span class="w-src-ic">' + icon(r.file ? 'file' : 'folder') + '</span><span class="w-src-t"><b title="' + esc(r.path) + '">' + esc(r.path) + '</b>' +
        '<span>' + esc(srcText(r)) + (r.reachable === false ? ' <span class="pill pill-warn">nicht erreichbar</span>' : '') + '</span></span>' +
        (mayWrite && !r.file ? '<button class="btn btn-sm" data-wsrc-edit="' + i + '">Ändern</button>' : '') +
        (mayWrite ? '<button class="btn btn-sm btn-ghost" data-wsrc-del="' + i + '" title="Entfernen">' + icon('x') + '</button>' : '') + '</div>';
    }).join('') : '<div class="empty">Noch keine Quelle.</div>') + '</div>';
}

function filesHtml(mayWrite) {
  var f = state.wf || { rows: [] }, rows = f.rows || [], sel = Object.keys(f.sel || {});
  var head = '<h2>Dateien</h2><div class="w-bar-row"><input type="search" id="wf-q" placeholder="Suchen" value="' + esc(f.q || '') + '">' +
    '<div class="seg w-seg">' + W_FILTERS.map(function (o) {
      return '<button data-wfilter="' + o[0] + '" class="' + ((f.status || '') === o[0] ? 'on' : '') + '">' + o[1] + '</button>';
    }).join('') + '</div>' +
    '<div class="w-bar-right">' + (sel.length ? '<span class="muted">' + num.format(sel.length) + ' gewählt</span>' +
      (mayWrite ? '<button class="btn btn-sm btn-primary" id="wf-sum">' + icon('spark') + 'Zusammenfassen</button>' : '') +
      '<button class="btn btn-sm" id="wf-clear">Auswahl aufheben</button>' : '') + '</div></div>';
  if (!rows.length) return head + '<div class="empty">' + (f.busy ? '<span class="spinner small"></span>' : f.q || f.status ? 'Keine Dateien.' : 'Noch keine Dateien.') + '</div>';
  var all = rows.every(function (r) { return f.sel[r.original]; });
  var more = f.total > rows.length ? Math.min(25, f.total - rows.length) : 0;
  return head + '<table class="w-table w-files"><thead><tr><th class="w-cb"><input type="checkbox" id="wf-all"' + (all ? ' checked' : '') + ' aria-label="Alle"></th>' +
    '<th>Datei</th><th>Ordner</th><th>Datei geändert</th><th>Zusammengefasst</th><th>Status</th></tr></thead><tbody>' +
    rows.map(function (r, i) {
      var st = W_ST[r.status] ? r.status : 'none';
      return '<tr class="w-r" data-wrow="' + i + '"><td class="w-cb"><input type="checkbox" data-wsel="' + i + '"' + (f.sel[r.original] ? ' checked' : '') + '></td>' +
        '<td><b>' + esc(r.name || baseName(r.original)) + '</b></td><td class="muted">' + esc(r.folder || '') + '</td>' +
        '<td class="w-num">' + esc(wDate(r.modified)) + '</td><td class="w-num">' + esc(wDate(r.summarized)) + '</td>' +
        '<td><span class="w-st w-st-' + st + '">' + W_ST[st] + '</span></td></tr>';
    }).join('') + '</tbody></table>' +
    (more ? '<div class="w-more-row"><button class="btn btn-sm" id="wf-more">Weitere ' + num.format(more) + ' von ' + num.format(f.total - rows.length) + '</button></div>' : '');
}

// descCard: one line what the collection is for – shown under its name wherever it is chosen.
// Only who may change it gets a field; otherwise the text, if there is one.
function descCard(text, editable) {
  if (!editable) return text ? '<div class="card w-card"><h2>Beschreibung</h2><p>' + esc(text) + '</p></div>' : '';
  return '<div class="card w-card"><h2>Beschreibung</h2><input type="text" id="w-desc" value="' + esc(text) +
    '" placeholder="Wofür ist diese Sammlung?" maxlength="200" autocomplete="off"></div>';
}

// »Automatisch aktualisieren«: when the sources are read again, and whether the model then
// summarises what is new (or outdated). Without the right to change: shown, not changeable.
function wPlanOf(d) {
  var cron = d.schedule && d.schedule.cron, dow = cron ? String(cron).split(/\s+/)[4] : '';
  return !cron ? 'manual' : (dow === '*' || dow === '1-5') ? 'daily' : 'weekly';
}
function wKeeps(w, d) {
  var perms = (d.permissions || {}).permissions || {};
  return w && w.managed ? !!d.keep : perms.write !== false;
}

// wKeeper: who keeps a team or global collection, in words.
function wKeeper(w) { return 'Gepflegt von: ' + (w.scope === 'global' ? 'Verantwortliche für alle' : 'Team-Verantwortliche'); }

function scheduleCard(d, mayWrite) {
  var plan = wPlanOf(d), after = plan === 'manual' ? '' : (d.summarize || '');
  var off = mayWrite ? '' : ' disabled';
  var html = '<div class="card w-card" id="w-auto"><h2>Automatisch aktualisieren</h2><div class="rows">' +
    '<div class="row"><span>Abgleichen</span><div class="seg w-seg">' + W_PLANS.map(function (p) {
      return '<button data-wplan="' + p[0] + '" class="' + (plan === p[0] ? 'on' : '') + '"' + off + '>' + p[1] + '</button>';
    }).join('') + '</div></div>';
  if (plan !== 'manual') html += '<div class="row"><span>Danach zusammenfassen</span><div class="seg w-seg">' + W_AFTER.map(function (p) {
      return '<button data-wafter="' + p[0] + '" class="' + (after === p[0] ? 'on' : '') + '"' + off + '>' + p[1] + '</button>';
    }).join('') + '</div></div>';
  if (after) {
    var model = W_MODELS.some(function (m) { return m[0] === d.model; }) ? d.model : W_MODELS[0][0];
    html += '<div class="row"><span>Modell</span><div class="seg w-seg">' + W_MODELS.map(function (m) {
      return '<button data-wmodel="' + m[0] + '" class="' + (model === m[0] ? 'on' : '') + '"' + off + '>' + m[1] + '</button>';
    }).join('') + '</div></div><p class="note">Höchstens 40 Dateien je Durchgang, der Rest folgt beim nächsten Mal.</p>';
  }
  return html + '</div></div>';
}

function rightsCard(perms, info) {
  var locked = function (r) { return (info.origin && (info.origin[r] || []).some(function (o) { return /central|global|team|policy/.test(o); })) && perms[r] === false; };
  var row = function (r, label) {
    return '<label class="row w-right"><span>' + label + '</span>' + (locked(r) ? '<span class="pill pill-muted">zentral gesperrt</span>'
      : '<input type="checkbox" data-wright="' + r + '"' + (perms[r] !== false ? ' checked' : '') + '>') + '</label>';
  };
  return '<div class="card"><h2>Rechte</h2><div class="rows">' + row('read', 'Lesen und suchen') + row('write', 'Ändern und abgleichen') + '</div></div>';
}

// drawFiles: the tiles and the file list again, without the rest of the page.
function drawFiles() {
  var d = state.wd;
  if (!d || !$('wf-box')) return;
  var mayWrite = wKeeps(wikiByName(d.name), d);
  var q = $('wf-q'), focus = q && document.activeElement === q, pos = focus ? q.selectionStart : 0;
  $('wt-box').innerHTML = tilesHtml();
  $('wf-box').innerHTML = filesHtml(mayWrite);
  bindFiles(d.name, mayWrite);
  if (focus) { $('wf-q').focus(); $('wf-q').setSelectionRange(pos, pos); }
}
function bindFiles(name, mayWrite) {
  var f = state.wf, main = $('main');
  if (!f) return;
  var filter = function (st) { f.status = st; f.rows = []; drawFiles(); loadFiles(false); };
  main.querySelectorAll('[data-wfilter]').forEach(function (b) { b.onclick = function () { filter(b.dataset.wfilter); }; });
  $('wf-q').oninput = function () {
    f.q = $('wf-q').value.trim();
    clearTimeout(bindFiles.timer);
    bindFiles.timer = setTimeout(function () { loadFiles(false); }, 300);
  };
  if ($('wf-more')) $('wf-more').onclick = function () { $('wf-more').disabled = true; loadFiles(true); };
  if ($('wf-clear')) $('wf-clear').onclick = function () { f.sel = {}; drawFiles(); };
  if ($('wf-all')) $('wf-all').onclick = function () {
    var on = $('wf-all').checked;
    (f.rows || []).forEach(function (r) { if (on) f.sel[r.original] = true; else delete f.sel[r.original]; });
    drawFiles();
  };
  main.querySelectorAll('[data-wsel]').forEach(function (c) {
    c.onclick = function (ev) {
      ev.stopPropagation();
      var r = f.rows[+c.dataset.wsel];
      if (c.checked) f.sel[r.original] = true; else delete f.sel[r.original];
      drawFiles();
    };
  });
  main.querySelectorAll('td.w-cb').forEach(function (td) { td.onclick = function (ev) { ev.stopPropagation(); }; });
  main.querySelectorAll('[data-wrow]').forEach(function (tr) {
    tr.onclick = function () { fileSheet(name, f.rows[+tr.dataset.wrow], mayWrite); };
  });
  if ($('wf-sum')) $('wf-sum').onclick = function () { summarise(name, Object.keys(f.sel), $('wf-sum')); };
}
// The kinds to summarise: one call at a time, always with the latest choice; when nothing is left
// to send, the page is loaded anew. wantKinds: the choice not yet confirmed, else null.
function wantKinds(name) { var k = (state.wsk || {})[name]; return k ? k.kinds : null; }
function sendKinds(name, done) {
  var k = (state.wsk || {})[name];
  if (!k || k.busy) return;
  var sent = k.kinds.slice();
  k.busy = true;
  api('POST', 'wissen/summaries', { wissen: { name: name, kinds: sent } }).then(function () { return true; }, function (e) { toast(e.message); return false; })
    .then(function (ok) {
      k.busy = false;
      if (state.wsk[name] !== k) return;
      if (ok && k.kinds.join() !== sent.join()) { sendKinds(name, done); return; }
      if (ok) {
        toast('Gespeichert.');
        // Until the page is loaded anew, the next click starts from what was stored just now.
        if (state.wd && state.wd.name === name) state.wd.summaries = { kinds: sent, files: (state.wd.summaries || {}).files || [] };
      }
      delete state.wsk[name]; // after a failure the page shows again what is stored
      done();
    });
}

// summarise opens the chat that writes the summaries (of the files named, else all that wait).
function summarise(name, files, button) {
  if (button) button.disabled = true;
  return api('POST', 'wissen/write', { wissen: { name: name, files: files || [] } }).then(function (c) {
    if (state.wf) state.wf.sel = {};
    if (c.chosen > c.files) toast(num.format(c.files) + ' von ' + num.format(c.chosen) + ' werden zusammengefasst.');
    closePopup();
    if (!$('overlay').classList.contains('hidden')) closeSheet();
    openRunChat({ session_id: c.id, title: 'Wissen: ' + name });
  }).catch(function (e) { toast(e.message); if (button) button.disabled = false; });
}

function bindWiki(name) {
  bindPage();
  var main = $('main'), d = state.wd;
  bindWissenSide(main);
  if (!d || d.name !== name) return;
  var w = wikiByName(name) || {}, mayWrite = wKeeps(w, d);
  var reload = function () { loadWissen(); loadWikiDetail(name); };
  var post = function (path, body, done) {
    body.name = name;
    return api('POST', path, { wissen: body }).then(function (r) { if (done) done(r); return r; }).catch(function (e) { toast(e.message); throw e; });
  };
  var on = function (id, f) { if ($(id)) $(id).onclick = f; };
  on('w-sync', function () { post('wissen/sync', {}, function () { toast('Abgleich läuft …'); }).then(wissenEvent, function () {}); });
  on('w-sum', function () { summarise(name, [], $('w-sum')); });
  on('w-more', function () { wikiMoreSheet(name, d); });
  main.querySelectorAll('[data-wvis]').forEach(function (b) { b.onclick = function () { if (!b.classList.contains('on')) setMode(name, b.dataset.wvis); }; });
  main.querySelectorAll('[data-wsk]').forEach(function (b) {
    b.onclick = function () {
      // From the latest choice (also one still on its way), not from the page as drawn.
      state.wsk = state.wsk || {};
      var k = state.wsk[name] || (state.wsk[name] = { kinds: null, busy: false });
      var kinds = (k.kinds || ((state.wd || d).summaries || {}).kinds || []).slice();
      toggleIn(kinds, b.dataset.wsk);
      k.kinds = kinds;
      main.querySelectorAll('[data-wsk]').forEach(function (x) { x.classList.toggle('on', kinds.indexOf(x.dataset.wsk) >= 0); });
      sendKinds(name, reload);
    };
  });
  // sources
  var rows = (d.sources || {}).sources || [];
  on('w-add', function () {
    popup($('w-add'), [
      { label: 'Ordner …', icon: 'folder', act: function () {
        choose('folder').then(function (p) { if (p) sourceSheet(name, newSource(p, false), true); }).catch(function (e) { toast(e.message); });
      } },
      { label: 'Datei …', icon: 'file', act: function () {
        choose('file').then(function (p) {
          if (p) post('wissen/source-add', { source: newSource(p, true) }, function () { toast('Wird aufgenommen …'); }).then(wissenEvent, function () {});
        }).catch(function (e) { toast(e.message); });
      } },
    ]);
  });
  main.querySelectorAll('[data-wsrc-edit]').forEach(function (b) {
    b.onclick = function () {
      var r = rows[+b.dataset.wsrcEdit], t = r.types || {};
      sourceSheet(name, { path: r.path, file: false, recursive: r.recursive !== false, exclude: (r.exclude || []).slice(),
        types: { mode: t.mode || 'all', kinds: (t.kinds || []).slice() }, max_size: r.max_size }, false);
    };
  });
  main.querySelectorAll('[data-wsrc-del]').forEach(function (b) {
    b.onclick = function () {
      if (!b.dataset.sure) { b.dataset.sure = '1'; b.classList.remove('btn-ghost'); b.classList.add('btn-danger'); b.textContent = 'Wirklich entfernen?'; return; }
      b.disabled = true;
      post('wissen/source-remove', { folder: rows[+b.dataset.wsrcDel].path }, function () { toast('Entfernt.'); reload(); }).catch(function () { b.disabled = false; });
    };
  });
  bindFiles(name, mayWrite);
  // trial search
  var probe = function () {
    var q = $('wp-q').value.trim();
    if (!q) return;
    $('wp-out').innerHTML = '<div class="loading small"><div class="spinner"></div></div>';
    post('wissen/search', { query: q }).then(function (r) {
      var hits = Array.isArray(r) ? r : (r.results || []);
      $('wp-out').innerHTML = hits.length ? '<div class="rows w-hits">' + hits.map(function (x) {
        var file = x.type === 'file';
        var title = file ? (x.document_title && x.document_title !== x.title ? x.document_title + ' · ' + x.title : x.title) : x.title;
        var open = file ? x.source || x.path : x.raw || x.source || x.path;
        var sub = [file ? '' : 'Zusammenfassung', x.folder || '', x.updated ? wDate(x.updated) : ''].filter(Boolean).join(' · ');
        return '<div class="row"><span class="w-hit">' + icon(file ? 'file' : 'book') + '<span><b>' + esc(title || baseName(open)) + '</b>' +
          (sub ? '<span class="muted small">' + esc(sub) + '</span>' : '') + '</span></span>' +
          (open ? '<button class="btn btn-sm btn-ghost" data-wopen="' + esc(open) + '">Öffnen</button>' : '') + '</div>';
      }).join('') + '</div>' : '<div class="empty">Nichts gefunden.</div>';
      $('wp-out').querySelectorAll('[data-wopen]').forEach(function (b) { b.onclick = function () { post('wissen/open', { folder: b.dataset.wopen }).catch(function () {}); }; });
    }, function () { $('wp-out').innerHTML = ''; });
  };
  on('wp-go', probe);
  $('wp-q').onkeydown = function (ev) { if (ev.key === 'Enter') probe(); };
  // schedule
  if ($('w-desc')) $('w-desc').onchange = function () {
    post('wissen/description', { description: $('w-desc').value }, function () { toast('Gespeichert.'); loadWissen(); }).catch(function () {});
  };
  var saveAuto = function (plan, after, model) {
    var p = W_PLANS.filter(function (x) { return x[0] === plan; })[0];
    var sched = p[2] ? { cron: p[2], tz: Intl.DateTimeFormat().resolvedOptions().timeZone || '' } : null;
    model = model || (state.wd && state.wd.model) || W_MODELS[0][0];
    post('wissen/schedule', { schedule: sched, summarize: sched ? after : '', model: sched && after ? model : '' }, function () {
      // shown at once: the reload of the whole page takes seconds (wiki.py, five calls)
      if (state.wd && state.wd.name === name) {
        state.wd.schedule = sched; state.wd.summarize = sched ? after : ''; state.wd.model = model;
        redrawPage(['wiki']);
      }
      toast('Gespeichert.'); reload(); setTimeout(loadAutos, 1500);
    }).catch(function () {});
  };
  main.querySelectorAll('[data-wplan]').forEach(function (b) {
    b.onclick = function () {
      if (b.classList.contains('on') || b.disabled) return;
      saveAuto(b.dataset.wplan, (state.wd && state.wd.summarize) || '');
    };
  });
  main.querySelectorAll('[data-wafter]').forEach(function (b) {
    b.onclick = function () {
      if (b.classList.contains('on') || b.disabled) return;
      saveAuto(wPlanOf(state.wd || {}), b.dataset.wafter);
    };
  });
  main.querySelectorAll('[data-wmodel]').forEach(function (b) {
    b.onclick = function () {
      if (b.classList.contains('on') || b.disabled) return;
      saveAuto(wPlanOf(state.wd || {}), (state.wd && state.wd.summarize) || '', b.dataset.wmodel);
    };
  });
  // rights
  main.querySelectorAll('[data-wright]').forEach(function (c) {
    c.onchange = function () {
      var body = {};
      body[c.dataset.wright] = c.checked;
      post('wissen/rights', body, function () { toast('Gespeichert.'); reload(); }).catch(function () { reload(); });
    };
  });
  if (w.managed) main.querySelectorAll('[data-wvis]').forEach(function (b) { b.disabled = true; });
}

// sourceSheet: a folder with its filters, before it is added or after »Ändern«.
function sourceSheet(name, x, isNew) {
  var draw = function () {
    sheet('<div class="sheet-head"><div class="sheet-title">' + (isNew ? 'Quelle hinzufügen' : 'Quelle ändern') + '</div></div>' +
      '<div class="sheet-body"><div class="w-src"><div class="w-src-top"><span class="w-src-ic">' + icon('folder') + '</span>' +
        '<span class="w-src-path" title="' + esc(x.path) + '">' + esc(shortPath(x.path)) + '</span></div>' + srcOpts(x, 's') + '</div>' +
        '<div class="callout err hidden" id="ws-err"></div></div>' +
      '<div class="sheet-foot"><div class="right"><button class="btn" id="ws-cancel">Abbrechen</button>' +
        '<button class="btn btn-primary" id="ws-ok">' + (isNew ? 'Hinzufügen' : 'Speichern') + '</button></div></div>');
    var box = $('sheet');
    bindSrcOpts(box, function () { return x; }, draw);
    $('ws-cancel').onclick = closeSheet;
    $('ws-ok').onclick = function () {
      var msg = srcCheck(x);
      if (msg) { $('ws-err').textContent = msg; $('ws-err').classList.remove('hidden'); return; }
      $('ws-ok').disabled = true;
      api('POST', isNew ? 'wissen/source-add' : 'wissen/source-set', { wissen: { name: name, source: srcBody(x) } }).then(function () {
        closeSheet();
        toast(isNew ? 'Wird aufgenommen …' : 'Gespeichert.');
        wissenEvent();
      }).catch(function (e) { $('ws-err').textContent = e.message; $('ws-err').classList.remove('hidden'); $('ws-ok').disabled = false; });
    };
  };
  draw();
}

// fileSheet: one file with its summary, at the side.
function fileSheet(name, r, mayWrite) {
  if (!r) return;
  var st = W_ST[r.status] ? r.status : 'none';
  var draw = function (sum, error) {
    var s = sum || r, stNow = W_ST[s.status] ? s.status : st;
    var body = '<div class="w-kv"><span>Ordner</span><span>' + esc(r.folder || '') + '</span>' +
      '<span>Datei geändert</span><span>' + esc(wDate(s.modified || r.modified)) + '</span>' +
      '<span>Zusammengefasst</span><span>' + esc(wDate(s.summarized)) + '</span>' +
      '<span>Status</span><span><span class="w-st w-st-' + stNow + '">' + W_ST[stNow] + '</span></span></div>';
    if (error) body += '<div class="callout err">' + esc(error) + '</div>';
    else if (!sum) body += '<div class="loading small"><div class="spinner"></div></div>';
    else if (sum.markdown) {
      if (stNow === 'old') body += '<div class="callout warn">Die Datei wurde nach der Zusammenfassung geändert.</div>';
      body += '<div class="w-summary selectable">' + mdHtml(sum.markdown) + '</div>';
    } else body += '<div class="w-none">Noch keine Zusammenfassung.</div>';
    var act = stNow === 'ok' || stNow === 'old' ? 'Neu zusammenfassen' : 'Zusammenfassen';
    sheet('<div class="sheet-head"><div class="sheet-title w-sheet-title">' + esc(r.name || baseName(r.original)) + '</div></div>' +
      '<div class="sheet-body">' + body + '</div>' +
      '<div class="sheet-foot"><button class="btn" id="wfs-open">' + icon('file') + 'Datei öffnen</button>' +
        '<div class="right"><button class="btn" id="wfs-close">Schließen</button>' +
        (mayWrite ? '<button class="btn' + (stNow === 'ok' ? '' : ' btn-primary') + '" id="wfs-sum">' + (stNow === 'ok' ? '' : icon('spark')) + act + '</button>' : '') +
        '</div></div>');
    $('sheet').classList.add('w-side');
    $('overlay').classList.add('w-side-open');
    $('wfs-close').onclick = closeSheet;
    $('wfs-open').onclick = function () { api('POST', 'wissen/open', { wissen: { name: name, folder: r.original } }).catch(function (e) { toast(e.message); }); };
    if ($('wfs-sum')) $('wfs-sum').onclick = function () { summarise(name, [r.original], $('wfs-sum')); };
  };
  draw(null);
  api('POST', 'wissen/summary', { wissen: { name: name, file: r.original } }).then(function (s) {
    if ($('wfs-close')) draw(s);
  }).catch(function (e) { if ($('wfs-close')) draw(null, e.message); });
}

// mdHtml: a summary as the model wrote it, shown plainly (headings, lists, paragraphs, emphasis).
function mdHtml(text) {
  var src = String(text || '').replace(/\r/g, '');
  src = src.replace(/^---\n[\s\S]*?\n---\n/, '');
  var inline = function (s) {
    return esc(s)
      .replace(/\[\[([^\]|]+)\|([^\]]+)\]\]/g, '$2').replace(/\[\[([^\]]+)\]\]/g, '$1')
      .replace(/\[([^\]]+)\]\([^)]*\)/g, '$1')
      .replace(/\*\*([^*]+)\*\*/g, '<b>$1</b>').replace(/__([^_]+)__/g, '<b>$1</b>')
      .replace(/(^|[\s(])\*([^*\s][^*]*)\*/g, '$1<i>$2</i>')
      .replace(/`([^`]+)`/g, '<code>$1</code>');
  };
  var out = [], list = null, para = [];
  var flush = function () {
    if (para.length) { out.push('<p>' + para.map(inline).join('<br>') + '</p>'); para = []; }
    if (list) { out.push('<' + list.tag + '>' + list.items.map(function (i) { return '<li>' + inline(i) + '</li>'; }).join('') + '</' + list.tag + '>'); list = null; }
  };
  src.split('\n').forEach(function (line) {
    var h = /^(#{1,6})\s+(.*)$/.exec(line), ul = /^\s*[-*+]\s+(.*)$/.exec(line), ol = /^\s*\d+[.)]\s+(.*)$/.exec(line);
    if (h) { flush(); out.push('<h4>' + inline(h[2]) + '</h4>'); }
    else if (ul || ol) {
      if (para.length) flush();
      var tag = ul ? 'ul' : 'ol';
      if (list && list.tag !== tag) flush();
      list = list || { tag: tag, items: [] };
      list.items.push((ul || ol)[1]);
    } else if (!line.trim() || /^\s*(---|\*\*\*)\s*$/.test(line)) flush();
    else { if (list) flush(); para.push(line.replace(/^>\s?/, '')); }
  });
  flush();
  return out.join('');
}

function wikiMoreSheet(name, d) {
  sheet('<div class="sheet-head"><div class="sheet-title">' + esc(name) + '</div></div>' +
    '<div class="sheet-body"><div class="field"><label for="wm-name">Umbenennen</label><div class="input-wrap"><input type="text" id="wm-name" value="' + esc(name) + '" spellcheck="false">' +
    '<button class="btn btn-sm" id="wm-rename">Umbenennen</button></div></div>' +
    '<div class="field">' +
    '<button class="btn btn-danger" id="wm-remove">Aus der Liste nehmen</button></div>' +
    '<div class="callout err hidden" id="wm-err"></div></div>' +
    '<div class="sheet-foot"><button class="btn" id="wm-folder">' + icon('folder') + 'Speicherort öffnen</button><div class="right"><button class="btn" id="wm-close">Schließen</button></div></div>');
  var fail = function (e) { $('wm-err').textContent = e.message; $('wm-err').classList.remove('hidden'); };
  $('wm-close').onclick = closeSheet;
  $('wm-folder').onclick = function () { api('POST', 'wissen/open', { wissen: { name: name, folder: d.status.wiki || d.status.path } }).catch(fail); };
  $('wm-rename').onclick = function () {
    var n = wName($('wm-name').value);
    if (!n || n === name) return;
    api('POST', 'wissen/rename', { wissen: { name: name, new_name: n } }).then(function (r) {
      closeSheet(); toast('Umbenannt.'); state.wd = null; state.wchat = {};
      loadWissen().then(function () { go({ kind: 'wiki', id: r.name }); });
    }).catch(fail);
  };
  $('wm-remove').onclick = function () {
    var b = $('wm-remove');
    if (!b.dataset.sure) { b.dataset.sure = '1'; b.textContent = 'Wirklich aus der Liste nehmen?'; return; }
    api('POST', 'wissen/remove', { wissen: { name: name } }).then(function () {
      closeSheet(); toast('Aus der Liste genommen.'); state.wchat = {}; loadWissen().then(function () { go({ kind: 'wissens' }); });
    }).catch(fail);
  };
}

// ---- »Wissen« above a chat: the collections of this chat --------------------------------------

function chatWissenOn(k) { return ((k.data || {}).collections || []).filter(function (c) { return c.on; }).length; }

// loadChatWissen: what this chat uses; the bar is drawn again when it comes.
function loadChatWissen(c) {
  var k = state.wchat[c.id];
  if (k && k.busy) return;
  state.wchat[c.id] = { dir: c.directory || '', busy: true, data: k && k.data };
  api('POST', 'wissen/chat', { wissen: { session: c.id, dir: c.directory || '' } }).then(function (res) {
    state.wchat[c.id] = { dir: c.directory || '', data: res };
  }).catch(function (e) {
    state.wchat[c.id] = { dir: c.directory || '', error: e.message === W_MISSING ? W_MISSING : 'Das hat nicht geklappt.' };
  }).then(function () {
    if (isView('chat', c.id) && !$('popup')) drawChatBar(c.id);
  });
}

// wissenBarButton: »Wissen« with the number of collections this chat uses (always shown).
function wissenBarButton(bar, c) {
  var k = state.wchat[c.id];
  if (!k || (!k.busy && k.dir !== (c.directory || ''))) { loadChatWissen(c); k = state.wchat[c.id]; }
  if (!k || (!k.data && !k.error)) return;
  var b = document.createElement('button');
  b.type = 'button';
  b.className = 'chat-dir chat-wissen';
  b.id = 'chat-wissen';
  b.title = 'Wissen in diesem Chat';
  b.innerHTML = icon('book') + '<span>Wissen</span><span class="w-n" id="chat-wissen-n">' + chatWissenOn(k) + '</span>';
  b.onmousedown = function (ev) { ev.stopPropagation(); };
  b.onclick = function () {
    if ($('popup') && $('popup').dataset.pop === 'wissen') { closePopup(); b.classList.remove('on'); return; }
    wissenPopover(b, c);
  };
  bar.append(b);
}

function wissenPopover(anchor, c) {
  closePopup();
  var q = '';
  var m = document.createElement('div');
  m.className = 'w-pop';
  m.id = 'popup';
  m.dataset.pop = 'wissen'; // the windows of »Skills« and »Konnektoren« look the same (faehigkeiten.js)
  document.body.appendChild(m);
  anchor.classList.add('on');
  var place = function () {
    var r = anchor.getBoundingClientRect(), w = m.offsetWidth;
    m.style.left = Math.max(8, Math.min(r.left, window.innerWidth - w - 8)) + 'px';
    m.style.top = (r.bottom + 6) + 'px';
  };
  // Clicks are queued and sent one at a time; each answer is taken in order, with what is still
  // queued shown on top of it – so the last click wins and nothing jumps back.
  var queue = [], flight = null, good = (state.wchat[c.id] || {}).data || null;
  var shown = function () {
    var d = JSON.parse(JSON.stringify(good || { collections: [] }));
    (flight ? [flight] : []).concat(queue).forEach(function (b) {
      if (b.reset) { d.changed = false; (d.collections || []).forEach(function (x) { x.on = !!x.preset; }); }
      else if (b.set) { d.changed = true; (d.collections || []).forEach(function (x) { if (x.name === b.set) x.on = b.on; }); }
    });
    return d;
  };
  var show = function () {
    var k = state.wchat[c.id] || {};
    state.wchat[c.id] = { dir: c.directory || '', data: good ? shown() : null, error: good ? '' : k.error };
    if ($('popup') === m) draw();
    else if ($('chat-wissen-n')) $('chat-wissen-n').textContent = chatWissenOn(state.wchat[c.id]);
  };
  var pump = function () {
    if (flight || !queue.length) return;
    flight = queue.shift();
    var body = { session: c.id, dir: c.directory || '' };
    if (flight.reset) body.reset = true;
    if (flight.set) { body.set = flight.set; body.on = flight.on; }
    api('POST', 'wissen/chat', { wissen: body }).then(function (res) { good = res; }, function (e) {
      if (!flight.fetch) toast(e.message);
      if (!good) state.wchat[c.id] = { dir: c.directory || '', error: e.message === W_MISSING ? W_MISSING : 'Das hat nicht geklappt.' };
    }).then(function () { flight = null; show(); pump(); });
  };
  var set = function (body) { queue.push(body); show(); pump(); };
  var row = function (x) {
    return '<button class="w-pop-item' + (x.on ? ' on' : '') + '" data-wset="' + esc(x.name) + '" role="switch" aria-checked="' + (x.on ? 'true' : 'false') + '">' +
      '<span class="w-pop-ic">' + icon('book') + '</span><span class="w-pop-t"><b>' + esc(x.name) + '</b>' +
      '<span>' + (x.reachable === false ? 'nicht erreichbar' : esc(x.description || wFiles(x.files))) + '</span></span><span class="w-tog"></span></button>';
  };
  var draw = function () {
    var k = state.wchat[c.id] || {}, data = k.data || {}, all = (data.collections || []).slice().sort(function (a, b) { return a.name.localeCompare(b.name, 'de'); });
    var n = $('chat-wissen-n');
    if (n) n.textContent = chatWissenOn(k);
    var match = function (x) { return !q || x.name.toLowerCase().indexOf(q) >= 0; };
    var yes = all.filter(function (x) { return x.on && match(x); }), no = all.filter(function (x) { return !x.on && match(x); });
    var input = m.querySelector('#wpop-q'), focus = input && document.activeElement === input;
    m.innerHTML = '<div class="w-pop-head">Wissen in diesem Chat</div>' +
      '<div class="w-pop-search"><input type="search" id="wpop-q" placeholder="Suchen" value="' + esc(q) + '" autocomplete="off"></div>' +
      '<div class="w-pop-list">' + (yes.length ? '<div class="popup-head">Dabei</div>' + yes.map(row).join('') : '') +
        (no.length ? '<div class="popup-head">Nicht dabei</div>' + no.map(row).join('') : '') +
        (!all.length ? '<div class="empty">' + (k.error ? esc(k.error) : 'Keine Sammlungen.') + '</div>' : !yes.length && !no.length ? '<div class="empty">Keine Treffer.</div>' : '') + '</div>' +
      '<div class="w-pop-foot"><button class="btn btn-sm" id="wpop-reset"' + (data.changed ? '' : ' disabled') + '>Zurücksetzen</button></div>';
    m.querySelectorAll('[data-wset]').forEach(function (b) {
      b.onclick = function () {
        var x = all.filter(function (y) { return y.name === b.dataset.wset; })[0];
        if (x) set({ set: x.name, on: !x.on });
      };
    });
    $('wpop-reset').onclick = function () { set({ reset: true }); };
    var inp = $('wpop-q');
    inp.oninput = function () { q = inp.value.trim().toLowerCase(); draw(); };
    if (focus) { inp.focus(); inp.setSelectionRange(inp.value.length, inp.value.length); }
    place();
  };
  draw();
  // A click into the chat (another document) closes it as well.
  var blur = function () { if ($('popup') === m) { closePopup(); anchor.classList.remove('on'); } window.removeEventListener('blur', blur); };
  window.addEventListener('blur', blur);
  // the newest state
  set({ fetch: true });
}

// »Wissen« above the chat looks pressed only while its window is open.
document.addEventListener('mousedown', function () {
  setTimeout(function () { var b = $('chat-wissen'), p = $('popup'); if (b && !(p && p.dataset.pop === 'wissen')) b.classList.remove('on'); }, 0);
});

// The side sheet of a file closes with a click beside it.
document.getElementById('overlay').addEventListener('click', function (ev) {
  if (ev.target === ev.currentTarget && ev.currentTarget.classList.contains('w-side-open')) closeSheet();
});
