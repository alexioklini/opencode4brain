/* Brain-Agent – »Wissen«: wikis and corpora of the wiki plugin (wissen.go). Loaded before app.js,
   whose helpers ($, esc, api, sheet, go, …) it uses when its functions are called.

   Two kinds, in the user's words: a »Wissenssammlung« (the model writes pages) and a
   »durchsuchbarer Ordner« (the files of folders, listed – no model). The list shows both; the page
   of one entry shows its folders, files, a trial search, when it is brought up to date and the
   rights. Pages are written in a chat: the app opens one with the task. */
'use strict';

var W_KIND = { wiki: 'Wissenssammlung', corpus: 'Ordner durchsuchbar' };
var W_MODES = [['always', 'Bei jeder Suche dabei'], ['on-demand', 'Nur auf Wunsch'], ['active', 'Nur wenn ausgewählt']];
var W_SCOPE = { private: 'Eigene', shared: 'Eigene', global: 'Für alle', team: 'Team' };
var W_WHY = { scan: 'Scan ohne Texterkennung', ocr: 'Texterkennung fand keinen Text', reader: 'Format wird nicht gelesen',
  empty: 'Kein Text enthalten', error: 'Datei ließ sich nicht lesen' };
var W_TYPES = [['source', 'Quellen'], ['entity', 'Personen und Dinge'], ['concept', 'Begriffe'], ['synthesis', 'Zusammenfassungen']];

// ---- data ------------------------------------------------------------------------------------

function loadWissen() {
  return api('GET', 'wissen').then(function (res) { state.wissen = res; state.wissenError = ''; state.wjobs = res.jobs || []; })
    .catch(function (e) { state.wissen = state.wissen || { wikis: [] }; state.wissenError = e.message; })
    .then(function () { drawSide(); redrawPage(['wissens']); });
}
function loadWikiDetail(name) {
  return api('POST', 'wissen/detail', { wissen: { name: name } }).then(function (d) { state.wd = d; state.wdError = ''; })
    .catch(function (e) { state.wd = null; state.wdError = e.message; })
    .then(function () { if (isView('wiki', name)) redrawPage(['wiki']); });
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
    }
    ended.forEach(function (j) { if (j.error) toast(j.error); else toast('„' + j.name + '“ ist auf dem Stand.'); });
  }).catch(function () { /* the next event tries again */ });
}
function wikiByName(name) { return ((state.wissen || {}).wikis || []).filter(function (w) { return w.name === name; })[0]; }
function jobOf(name) { return (state.wjobs || []).filter(function (j) { return j.name === name; })[0]; }
function wScope(w) { return w.managed ? (W_SCOPE[w.scope] || 'Zentral') : 'Eigene'; }
function wCount(w) { return w.kind === 'corpus' ? w.files + ' Dateien' : w.pages + ' Seiten'; }
function wIcon(kind, size) {
  return '<span class="w-ic' + (kind === 'corpus' ? ' w-corpus' : '') + '" style="width:' + (size || 34) + 'px;height:' + (size || 34) + 'px">' + icon(kind === 'corpus' ? 'folder' : 'book') + '</span>';
}
function wModeSelect(w, attr) {
  return '<select ' + attr + (w.managed ? ' disabled title="Zentral festgelegt"' : '') + '>' + W_MODES.map(function (m) {
    return '<option value="' + m[0] + '"' + (w.search === m[0] ? ' selected' : '') + '>' + m[1] + '</option>';
  }).join('') + '</select>';
}
function wDate(iso) {
  if (!iso) return '';
  var d = new Date(String(iso).length === 10 ? iso + 'T12:00:00' : iso);
  return isNaN(d) ? String(iso) : d.toLocaleDateString('de-DE', { day: '2-digit', month: '2-digit', year: 'numeric' });
}
function wDateTime(iso) {
  var d = new Date(iso);
  return isNaN(d) ? '' : d.toLocaleDateString('de-DE', { day: '2-digit', month: '2-digit' }) + ', ' + d.toLocaleTimeString('de-DE', { hour: '2-digit', minute: '2-digit' });
}
function baseName(p) { return String(p || '').split(/[\\/]/).filter(Boolean).pop() || p; }

// ---- left list -------------------------------------------------------------------------------

function wissenSide(searching) {
  var all = (state.wissen || {}).wikis || [], q = state.q.trim().toLowerCase();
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
      '<span class="item-i">' + wIcon(w.kind, 24) + '</span><span class="item-main"><span class="item-title">' + esc(w.name) + '</span>' +
      '<span class="item-sub">' + (job && job.running ? 'wird aufgenommen …' : esc(W_KIND[w.kind] + ' · ' + wScope(w))) + '</span></span></button>';
  });
  html += '<button class="item" data-go="wnew"' + (isView('wnew') ? ' aria-current="true"' : '') + '>' +
    '<span class="item-i"><span class="chat-i">' + icon('plus') + '</span></span><span class="item-main"><span class="item-title">Neu anlegen</span>' +
    '<span class="item-sub">Ordner oder Wissenssammlung</span></span></button></div>';
  return html;
}
function bindWissenSide(root) {
  root.querySelectorAll('[data-wiki]').forEach(function (b) { b.onclick = function () { state.wd = null; state.wdError = ""; state.wfiles = null; go({ kind: "wiki", id: b.dataset.wiki }); }; });
}

// ---- the list --------------------------------------------------------------------------------

function wissensPage() {
  var head = pageHead('Wissen', 'Wissenssammlungen und durchsuchbare Ordner, die der Chat benutzt.',
    '<button class="btn btn-primary" data-go="wnew">' + icon('plus') + 'Neu</button>');
  if (!state.wissen) return head + '<div class="loading small"><div class="spinner"></div></div>';
  var tab = state.wtab || '', all = state.wissen.wikis || [];
  var rows = all.filter(function (w) {
    return !tab || (tab === 'own' ? !w.managed : tab === 'team' ? w.managed && w.scope === 'team' : w.managed && w.scope === 'global');
  });
  var tabs = '<div class="seg">' + [['', 'Alle'], ['own', 'Eigene'], ['team', 'Team'], ['global', 'Für alle']].map(function (t) {
    return '<button class="' + (t[0] === tab ? 'on' : '') + '" data-wtab="' + t[0] + '">' + t[1] + '</button>';
  }).join('') + '</div>';
  var current = state.wissen.current || '';
  var list = rows.length ? '<div class="card list-card">' + rows.map(function (w) {
    var job = jobOf(w.name), sel = current && w.path === current;
    var sub = W_KIND[w.kind] + ' · ' + wScope(w) + ' · ' + (w.exists === false ? 'gerade nicht erreichbar' : wCount(w));
    return '<div class="list-row w-row">' + wIcon(w.kind) +
      '<span class="list-main"><b>' + esc(w.name) + (sel ? ' <span class="pill pill-ok">ausgewählt</span>' : '') + '</b>' +
      '<span class="muted">' + esc(job && job.running ? 'wird aufgenommen …' : sub) + '</span></span>' +
      '<span class="list-side">' + wModeSelect(w, 'data-wmode="' + esc(w.name) + '" title="Suche"') + '</span>' +
      '<button class="btn btn-sm" data-wiki="' + esc(w.name) + '">Öffnen</button></div>';
  }).join('') + '</div>'
    : '<div class="empty-card">' + tile('book', 'amber') + '<div><b>' + (tab ? 'Hier ist nichts.' : 'Noch nichts angelegt') + '</b>' +
      '<div class="muted">Ein Ordner wird durchsuchbar, ohne dass etwas zusammengefasst wird; eine Wissenssammlung schreibt der Chat.</div></div></div>';
  var warn = (state.wissen.warnings || []).length ? '<div class="callout warn">' + icon('alert') + '<span>Eine Liste ist gerade nicht erreichbar; was darin steht, fehlt hier.</span></div>' : '';
  var tip = '<div class="callout">' + icon('chat') + '<span>Geht auch im Chat: „Mach den Ordner Akten durchsuchbar“ oder „Nimm diese Datei ins Wiki auf“.</span></div>';
  return head + (state.wissenError ? '<div class="callout err">' + esc(state.wissenError) + '</div>' : '') + warn + tabs + list + tip;
}
function bindWissens() {
  bindPage();
  var main = $('main');
  bindGo(main);
  bindWissenSide(main);
  main.querySelectorAll('[data-wtab]').forEach(function (b) { b.onclick = function () { state.wtab = b.dataset.wtab; drawPane(); }; });
  bindModes(main);
}
function bindModes(root) {
  root.querySelectorAll('[data-wmode]').forEach(function (s) {
    s.onchange = function () {
      api('POST', 'wissen/mode', { wissen: { name: s.dataset.wmode, search: s.value } })
        .then(function () { toast('Gespeichert.'); loadWissen(); }).catch(function (e) { toast(e.message); loadWissen(); });
    };
  });
}

// ---- new -------------------------------------------------------------------------------------

function wnewPage() {
  var n = state.wnew || (state.wnew = { kind: 'corpus', folder: state.dir || '', name: '', extra: [], named: false });
  var seg = '<div class="seg">' + [['corpus', 'Ordner durchsuchbar machen'], ['wiki', 'Wissenssammlung anlegen']].map(function (k) {
    return '<button class="' + (n.kind === k[0] ? 'on' : '') + '" data-wkind="' + k[0] + '">' + k[1] + '</button>';
  }).join('') + '</div>';
  var what = n.kind === 'corpus'
    ? 'Die Dateien des Ordners werden in Text umgewandelt und gelistet. Der Chat findet sie über Namen, Titel und Überschriften. Es wird nichts zusammengefasst.'
    : 'Der Chat schreibt aus deinen Quellen verknüpfte Seiten: Quellen, Personen und Dinge, Begriffe, Zusammenfassungen. Das braucht Rechenzeit.';
  var extra = n.kind === 'corpus' ? '<div class="field"><label>Weitere Ordner (optional)</label>' + n.extra.map(function (f, i) {
    return '<div class="input-wrap w-extra"><input type="text" data-wextra="' + i + '" value="' + esc(f) + '" spellcheck="false">' +
      '<button class="btn btn-sm" data-pick="folder" data-for="" data-wextra-pick="' + i + '">Wählen …</button>' +
      '<button class="btn btn-sm btn-ghost" data-wextra-del="' + i + '" title="Entfernen">' + icon('x') + '</button></div>';
  }).join('') + '<button class="btn btn-sm" id="wn-add">' + icon('plus') + 'Weiteren Ordner</button></div>' +
    '<div class="field"><label for="wn-max">Größere Dateien auslassen als</label><select id="wn-max">' + [10, 50, 200, 0].map(function (v) {
      return '<option value="' + v + '"' + (v === (n.max == null ? 50 : n.max) ? ' selected' : '') + '>' + (v ? v + ' MB' : 'keine Grenze') + '</option>';
    }).join('') + '</select></div>' : '';
  return pageHead('Neu anlegen', '', '', '<a class="link back" data-go="wissens">' + icon('back') + '</a>') +
    '<div class="card">' + seg + '<p class="muted">' + what + '</p>' +
    '<div class="field"><label for="wn-folder">' + (n.kind === 'corpus' ? 'Ordner' : 'Ordner für die Sammlung') + '</label>' +
      '<div class="input-wrap"><input type="text" id="wn-folder" value="' + esc(n.folder) + '" spellcheck="false" placeholder="voller Pfad">' +
      '<button class="btn btn-sm" data-pick="folder" data-for="wn-folder">Wählen …</button></div></div>' + extra +
    '<div class="field"><label for="wn-name">Name</label><input type="text" id="wn-name" value="' + esc(n.name) + '" spellcheck="false" placeholder="z. B. akte-steiner"></div>' +
    '<div class="field"><label for="wn-mode">Suche</label>' + wModeSelect({ search: n.search || 'active' }, 'id="wn-mode"') +
      '<div class="hint">„Nur wenn ausgewählt“: Der Chat nimmt es, wenn du es für den Chat auswählst. „Bei jeder Suche dabei“: immer.</div></div>' +
    '<div class="callout err hidden" id="wn-err"></div><div id="wn-job"></div>' +
    '<div class="sheet-foot plain"><div class="right"><button class="btn" data-go="wissens">Abbrechen</button>' +
      '<button class="btn btn-primary" id="wn-go">Anlegen</button></div></div></div>';
}
function bindWnew() {
  var n = state.wnew, main = $('main');
  bindPage();
  bindGo(main);
  var keep = function () {
    n.folder = $('wn-folder').value.trim(); n.name = $('wn-name').value.trim(); n.search = $('wn-mode').value;
    if ($('wn-max')) n.max = +$('wn-max').value;
    main.querySelectorAll('[data-wextra]').forEach(function (i) { n.extra[+i.dataset.wextra] = i.value.trim(); });
  };
  var suggest = function () {
    if (n.named || !$('wn-folder').value.trim()) return;
    api('POST', 'wissen/suggest', { wissen: { folder: $('wn-folder').value.trim() } }).then(function (r) { if (!n.named && r.name) $('wn-name').value = r.name; });
  };
  main.querySelectorAll('[data-wkind]').forEach(function (b) { b.onclick = function () { keep(); n.kind = b.dataset.wkind; drawPane(); }; });
  main.querySelectorAll('[data-pick][data-for="wn-folder"]').forEach(function (b) {
    b.onclick = function () { choose('folder').then(function (v) { if (v) { $('wn-folder').value = v; suggest(); } }).catch(function (e) { toast(e.message); }); };
  });
  main.querySelectorAll('[data-wextra-pick]').forEach(function (b) {
    b.onclick = function () { choose('folder').then(function (v) { if (v) { keep(); n.extra[+b.dataset.wextraPick] = v; drawPane(); } }); };
  });
  main.querySelectorAll('[data-wextra-del]').forEach(function (b) { b.onclick = function () { keep(); n.extra.splice(+b.dataset.wextraDel, 1); drawPane(); }; });
  if ($('wn-add')) $('wn-add').onclick = function () { keep(); n.extra.push(''); drawPane(); };
  $('wn-folder').onchange = suggest;
  $('wn-name').oninput = function () { n.named = true; };
  if (!n.name) suggest();
  $('wn-go').onclick = function () {
    keep();
    var err = $('wn-err');
    err.classList.add('hidden');
    if (!n.folder) { err.textContent = 'Bitte einen Ordner wählen.'; err.classList.remove('hidden'); return; }
    if (!n.name) { err.textContent = 'Bitte einen Namen angeben.'; err.classList.remove('hidden'); return; }
    $('wn-go').disabled = true;
    api('POST', 'wissen/create', { wissen: { kind: n.kind, folder: n.folder, name: n.name, search: n.search, max_size: n.max || 0,
      folders: n.extra.filter(Boolean) } }).then(function () {
      var name = n.name, kind = n.kind;
      state.wnew = null;
      toast(kind === 'corpus' ? 'Angelegt. Die Dateien werden jetzt aufgenommen …' : 'Wissenssammlung angelegt.');
      loadWissen().then(function () { state.wd = null; go({ kind: 'wiki', id: name }); });
    }).catch(function (e) { err.textContent = e.message; err.classList.remove('hidden'); $('wn-go').disabled = false; });
  };
}

// ---- one entry -------------------------------------------------------------------------------

function jobHtml(j) {
  if (!j) return '';
  if (j.running) {
    var pct = j.total ? Math.round(j.done / j.total * 100) : 0;
    return '<div class="callout w-job"><span class="spinner small"></span><div style="flex:1"><b>' + (j.what === 'sync' ? 'Wird abgeglichen …' : 'Wird aufgenommen …') + '</b>' +
      '<div class="w-bar"><div style="width:' + pct + '%"></div></div><div class="muted small">' +
      (j.total ? j.done + ' von ' + j.total + ' Dateien' + (j.file ? ' · ' + esc(j.file) : '') : 'Dateien werden gesucht …') + '</div></div></div>';
  }
  if (j.error) return '<div class="callout err">' + icon('alert') + '<span>' + esc(j.error) + '</span></div>';
  return '';
}
function drawJob(j) {
  var box = document.querySelector('[data-wjob="' + CSS.escape(j.name) + '"]');
  if (box) box.innerHTML = jobHtml(j);
}

function wikiPage(name) {
  var w = wikiByName(name), d = state.wd && state.wd.name === name ? state.wd : null;
  var back = '<a class="link back" data-go="wissens">' + icon('back') + '</a>';
  if (!w && state.wissen) return pageHead(esc(name), '', '', back) + '<div class="callout err">Diesen Eintrag gibt es nicht mehr.</div>';
  if (!d) {
    if (!state.wdError) loadWikiDetail(name);
    return pageHead(esc(name), '', '', back) + (state.wdError ? '<div class="callout err">' + esc(state.wdError) + '</div>' : '<div class="loading small"><div class="spinner"></div></div>');
  }
  w = w || { name: name, kind: d.status.kind, managed: false, search: d.status.search, scope: d.status.scope };
  var s = d.status, perms = (d.permissions || {}).permissions || {}, mayWrite = perms.write !== false;
  var corpus = s.kind === 'corpus', last = s.last_import && s.last_import.created;
  var sel = (state.wissen || {}).current === s.wiki;
  var sub = esc(W_KIND[s.kind] + ' · ' + wScope(w)) + (last ? ' · Stand ' + esc(wDateTime(last)) : '') + (sel ? ' · <span class="pill pill-ok">ausgewählt</span>' : '');
  var actions = (corpus && mayWrite ? '<button class="btn" id="w-sync">' + icon('refresh') + 'Jetzt abgleichen</button>' : '') +
    (!corpus ? '<button class="btn" id="w-lint">' + icon('check') + 'Prüfen</button>' : '') +
    (sel ? '' : '<button class="btn" id="w-use" title="Der Chat nimmt dies, wenn nichts anderes festgelegt ist">Auswählen</button>') +
    '<button class="btn btn-primary" id="w-chat">' + icon('chat') + 'Im Chat verwenden</button>' +
    (!w.managed ? '<button class="btn btn-ghost" id="w-more" title="Mehr">' + icon('more') + '</button>' : '');
  var html = pageHead(esc(name), sub, actions, back) + '<div data-wjob="' + esc(name) + '">' + jobHtml(jobOf(name)) + '</div><div id="w-lint-out"></div>';

  // numbers
  var tiles = corpus
    ? [['Dateien', s.files || 0], ['Ohne Text', s.unreadable || 0, s.unreadable ? 'warn' : ''], ['Ordner', (s.sources || []).length]]
    : W_TYPES.map(function (t) { return [t[1], (s.by_type || {})[t[0]] || 0]; });
  html += '<div class="card"><div class="tiles">' + tiles.map(function (t) {
    return '<div class="tile' + (t[2] ? ' w-warn' : '') + '"><div class="tile-label">' + t[0] + '</div><div class="tile-value">' + t[1] + '</div></div>';
  }).join('') + (corpus ? '<div class="tile"><div class="tile-label">Suche</div><div class="tile-sub w-mode">' + wModeSelect(w, 'data-wmode="' + esc(name) + '"') + '</div></div>' : '') +
  '</div>' + (!corpus ? '<div class="rows w-rows"><div class="row"><span>Suche</span>' + wModeSelect(w, 'data-wmode="' + esc(name) + '"') + '</div>' +
    '<div class="row"><span>Verweise zwischen Seiten</span><b>' + (s.links || 0) + '</b></div>' +
    '<div class="row"><span>Seiten, auf die nichts verweist</span><b' + (s.orphans ? ' class="w-warn-t"' : '') + '>' + (s.orphans || 0) + '</b></div>' +
    (s.broken_links ? '<div class="row"><span>Verweise ins Leere</span><b class="w-warn-t">' + s.broken_links + '</b></div>' : '') + '</div>' : '') + '</div>';

  if (corpus) html += foldersCard(name, d, mayWrite) + filesCard(d);
  else html += pendingCard(name, d, mayWrite) + recentCard(s);
  html += probeCard();
  if (corpus && mayWrite && !w.managed) html += scheduleCard(d);
  if (!w.managed) html += rightsCard(perms, d.permissions || {});
  html += '<div class="callout">' + icon('chat') + '<span>' + (corpus
    ? 'Im Chat: „Such in ' + esc(name) + ' nach dem Kreditvertrag“.'
    : 'Im Chat: „Nimm diese Datei in ' + esc(name) + ' auf“ oder „Was steht in ' + esc(name) + ' über …?“') + '</span></div>';
  return html;
}

function foldersCard(name, d, mayWrite) {
  var rows = ((d.sources || {}).sources || []);
  return '<div class="card list-card"><h2 class="pad">Ordner</h2>' + (rows.length ? rows.map(function (r) {
    return '<div class="list-row">' + icon('folder') + '<span class="list-main"><b class="w-path">' + esc(r.path) + '</b>' +
      '<span class="muted">' + r.files + ' Dateien' + (r.unreadable ? ' · ' + r.unreadable + ' ohne Text' : '') + '</span></span>' +
      '<span class="list-side">' + (r.reachable ? '<span class="pill pill-ok">erreichbar</span>' : '<span class="pill pill-warn">gerade nicht erreichbar</span>') + '</span>' +
      (mayWrite && rows.length > 1 ? '<button class="btn btn-sm btn-ghost" data-wdrop="' + esc(r.path) + '">Herausnehmen</button>' : '') + '</div>';
  }).join('') : '<div class="empty pad">Noch kein Ordner aufgenommen.</div>') +
    (mayWrite ? '<div class="pad w-foot"><button class="btn btn-sm" id="w-add">' + icon('folder-plus') + 'Ordner hinzufügen …</button></div>' : '') + '</div>';
}

function filesCard(d) {
  var f = state.wfiles || (state.wfiles = { q: '', bad: false, page: 0 });
  var all = (d.files || {}).files || [], bad = d.unreadable || [];
  var rows = f.bad ? bad.map(function (u) { return { name: baseName(u.original), folder: baseName(u.original.replace(/[\\/][^\\/]*$/, '')), original: u.original, reason: u.reason || 'error' }; }) : all;
  var q = f.q.toLowerCase();
  if (q) rows = rows.filter(function (r) { return (r.name + ' ' + (r.title || '') + ' ' + (r.folder || '')).toLowerCase().indexOf(q) >= 0; });
  var shown = rows.slice(0, 100 * (f.page + 1));
  var more = (d.files || {}).total > all.length && !f.bad ? '<div class="hint pad">Gezeigt werden die ersten ' + all.length + ' von ' + d.files.total + ' Dateien; die Probesuche findet alle.</div>' : '';
  return '<div class="card list-card"><div class="pad w-head"><h2>Dateien</h2><input type="search" id="wf-q" placeholder="Filtern …" value="' + esc(f.q) + '">' +
    '<label class="w-check"><input type="checkbox" id="wf-bad"' + (f.bad ? ' checked' : '') + '>Ohne Text (' + bad.length + ')</label></div>' +
    (shown.length ? '<table class="w-table"><thead><tr><th>Datei</th><th>Ordner</th><th>' + (f.bad ? 'Warum kein Text' : 'Geändert') + '</th>' + (f.bad ? '' : '<th>Titel</th>') + '<th></th></tr></thead><tbody>' +
      shown.map(function (r) {
        return '<tr><td><b>' + esc(r.name) + '</b></td><td class="muted">' + esc(r.folder || '') + '</td>' +
          (f.bad ? '<td><span class="pill pill-warn">' + esc(W_WHY[r.reason] || W_WHY.error) + '</span></td>'
            : '<td>' + esc(wDate(r.modified)) + '</td><td class="muted">' + esc(r.title === r.name.replace(/\.[^.]*$/, '') ? '' : r.title || '') + '</td>') +
          '<td><button class="btn btn-sm btn-ghost" data-wopen="' + esc(r.original) + '">Öffnen</button></td></tr>';
      }).join('') + '</tbody></table>'
      : '<div class="empty pad">' + (f.bad ? 'Alle Dateien ergaben Text.' : q ? 'Keine Treffer.' : 'Noch keine Dateien.') + '</div>') +
    (rows.length > shown.length ? '<div class="pad"><button class="btn btn-sm" id="wf-more">Mehr zeigen</button></div>' : '') + more + '</div>';
}

function pendingCard(name, d, mayWrite) {
  var p = d.pending || { imported: 0, with_page: 0, pending: [] }, rows = p.pending || [];
  return '<div class="card list-card"><div class="pad w-head"><h2>Quellen ohne Seite</h2>' +
    '<span class="pill ' + (rows.length ? 'pill-warn' : 'pill-ok') + '">' + (rows.length ? rows.length + ' offen' : 'alles bearbeitet') + '</span></div>' +
    '<div class="hint pad">' + p.imported + ' Quellen aufgenommen, davon ' + p.with_page + ' mit Seite.</div>' +
    (rows.length ? '<table class="w-table"><thead><tr><th></th><th>Datei</th><th>Ordner</th><th>Aufgenommen</th><th></th></tr></thead><tbody>' +
      rows.slice(0, 200).map(function (r, i) {
        return '<tr><td><input type="checkbox" data-wpend="' + i + '"' + (r.text ? ' checked' : ' disabled title="' + esc(W_WHY[r.reason] || 'Kein Text') + '"') + '></td>' +
          '<td><b>' + esc(r.name) + '</b>' + (r.text ? '' : ' <span class="pill pill-warn">' + esc(W_WHY[r.reason] || 'Kein Text') + '</span>') + '</td>' +
          '<td class="muted">' + esc(r.folder) + '</td><td>' + esc(wDate(r.imported)) + '</td>' +
          '<td><button class="btn btn-sm btn-ghost" data-wopen="' + esc(r.original) + '">Öffnen</button></td></tr>';
      }).join('') + '</tbody></table>' : '') +
    (mayWrite ? '<div class="pad w-foot"><button class="btn btn-sm" id="w-add">' + icon('folder-plus') + 'Dateien aufnehmen …</button>' +
      (rows.length ? '<button class="btn btn-sm btn-primary" id="w-write">' + icon('chat') + 'Im Chat Seiten schreiben lassen</button>' : '') + '</div>' : '') + '</div>';
}

function recentCard(s) {
  var rows = s.recent || [];
  if (!rows.length) return '';
  return '<div class="card list-card"><h2 class="pad">Zuletzt geändert</h2>' + rows.map(function (r) {
    var path = typeof r === 'string' ? r : r.path || '';
    var title = typeof r === 'string' ? baseName(r) : r.title || baseName(path);
    return '<div class="list-row">' + icon('book') + '<span class="list-main"><b>' + esc(title) + '</b><span class="muted">' + esc(typeof r === 'object' && r.updated ? wDate(r.updated) : '') + '</span></span>' +
      (path ? '<button class="btn btn-sm btn-ghost" data-wopen="' + esc(path) + '">Öffnen</button>' : '') + '</div>';
  }).join('') + '</div>';
}

function probeCard() {
  return '<div class="card"><h2>Probesuche</h2><div class="hint">Zeigt, was der Chat bei dieser Suche findet.</div>' +
    '<div class="input-wrap"><input type="search" id="wp-q" placeholder="z. B. Bilanz 2025"><button class="btn btn-sm" id="wp-go">' + icon('search') + 'Suchen</button></div>' +
    '<div id="wp-out"></div></div>';
}

function scheduleCard(d) {
  var on = !!(d.schedule && d.schedule.cron);
  return '<div class="card"><h2>Aktualisieren</h2><div class="field"><div class="modes">' +
    '<label class="mode"><input type="radio" name="wsm" value="manual"' + (on ? '' : ' checked') + '><span><b>Von Hand</b></span></label>' +
    '<label class="mode"><input type="radio" name="wsm" value="schedule"' + (on ? ' checked' : '') + '><span><b>Regelmäßig</b></span></label></div></div>' +
    '<div id="ws-plan" class="sub-block">' + scheduleFields('ws-', on ? d.schedule.cron : '') + '</div>' +
    '<div class="hint">Dabei werden neue und geänderte Dateien aufgenommen und gelöschte gestrichen. Ein Ordner, der gerade nicht erreichbar ist, bleibt unverändert.</div>' +
    '<div class="w-foot"><button class="btn btn-sm btn-primary" id="ws-save">Speichern</button></div></div>';
}

function rightsCard(perms, info) {
  var locked = function (r) { return (info.origin && (info.origin[r] || []).some(function (o) { return /central|global|team|policy/.test(o); })) && perms[r] === false; };
  var row = function (r, label) {
    return '<label class="row w-right"><span>' + label + '</span>' + (locked(r) ? '<span class="pill pill-muted">zentral gesperrt</span>'
      : '<input type="checkbox" data-wright="' + r + '"' + (perms[r] !== false ? ' checked' : '') + '>') + '</label>';
  };
  return '<div class="card"><h2>Rechte</h2><div class="rows">' + row('read', 'Lesen und suchen') + row('write', 'Ändern und abgleichen') + '</div>' +
    '<div class="hint">Schutz vor Versehen auf diesem Rechner; wer was im Ordner darf, legen die Rechte des Ordners fest.</div></div>';
}

function bindWiki(name) {
  bindPage();
  var main = $('main'), d = state.wd;
  bindGo(main);
  bindModes(main);
  if (!d || d.name !== name) return;
  var reload = function () { loadWissen(); loadWikiDetail(name); };
  var post = function (path, body, done) {
    body.name = name;
    return api('POST', path, { wissen: body }).then(function (r) { if (done) done(r); return r; }).catch(function (e) { toast(e.message); throw e; });
  };
  var on = function (id, f) { if ($(id)) $(id).onclick = f; };
  on('w-sync', function () { post('wissen/sync', {}, function () { toast('Abgleich läuft …'); }).then(wissenEvent, function () {}); });
  on('w-use', function () { post('wissen/use', {}, function () { toast('Ausgewählt.'); reload(); }); });
  on('w-chat', function () {
    post('wissen/use', {}).then(function () { loadWissen(); go({ kind: 'home' }); toast('„' + name + '“ ist für neue Chats ausgewählt.'); }, function () {});
  });
  on('w-lint', function () {
    $('w-lint').disabled = true;
    post('wissen/lint', {}).then(function (r) {
      var n = function (k) { return (r[k] || []).length; };
      var items = [['broken_links', 'Verweise auf Seiten, die es nicht gibt'], ['orphans', 'Seiten, auf die nichts verweist'],
        ['missing_frontmatter', 'Seiten ohne Kopfangaben'], ['ambiguous_links', 'Verweise, die nicht eindeutig sind'], ['oversized', 'Sehr lange Seiten']];
      var bad = items.some(function (i) { return n(i[0]); });
      $('w-lint-out').innerHTML = '<div class="card"><h2>Ergebnis der Prüfung</h2><div class="rows">' + items.map(function (i) {
        return '<div class="row"><span>' + i[1] + '</span><span class="pill ' + (n(i[0]) ? 'pill-warn' : 'pill-ok') + '">' + n(i[0]) + '</span></div>';
      }).join('') + '</div>' + (bad ? '<div class="w-foot"><button class="btn btn-sm btn-primary" id="w-fix">' + icon('chat') + 'Im Chat beheben lassen</button></div>' : '') + '</div>';
      on('w-fix', function () { post('wissen/write', { query: 'lint' }, function (c) { go({ kind: 'chat', id: c.id }); }); });
    }, function () {}).then(function () { $('w-lint').disabled = false; });
  });
  on('w-add', function () {
    choose('folder').then(function (v) {
      if (!v) return;
      post('wissen/import', { folder: v }, function () { toast('Wird aufgenommen …'); }).then(wissenEvent, function () {});
    }).catch(function (e) { toast(e.message); });
  });
  on('w-write', function () {
    var rows = (d.pending || {}).pending || [];
    var files = [].slice.call(main.querySelectorAll('[data-wpend]:checked')).map(function (c) { return rows[+c.dataset.wpend].original; });
    if (!files.length) { toast('Bitte mindestens eine Datei auswählen.'); return; }
    post('wissen/write', { files: files }, function (c) { toast('Chat geöffnet.'); go({ kind: 'chat', id: c.id }); });
  });
  main.querySelectorAll('[data-wdrop]').forEach(function (b) {
    b.onclick = function () {
      if (!b.dataset.sure) { b.dataset.sure = '1'; b.textContent = 'Wirklich herausnehmen?'; return; }
      b.disabled = true;
      post('wissen/drop', { folder: b.dataset.wdrop }, function () { toast('Herausgenommen. Die Dateien selbst bleiben, wo sie sind.'); reload(); });
    };
  });
  main.querySelectorAll('[data-wopen]').forEach(function (b) { b.onclick = function () { post('wissen/open', { folder: b.dataset.wopen }); }; });
  // files
  if ($('wf-q')) {
    var f = state.wfiles;
    $('wf-q').oninput = function () { f.q = $('wf-q').value; f.page = 0; var pos = $('wf-q').selectionStart; drawPane(); $('wf-q').focus(); $('wf-q').setSelectionRange(pos, pos); };
    $('wf-bad').onchange = function () { f.bad = $('wf-bad').checked; f.page = 0; drawPane(); };
    on('wf-more', function () { f.page++; drawPane(); });
  }
  // trial search
  var probe = function () {
    var q = $('wp-q').value.trim();
    if (!q) return;
    $('wp-out').innerHTML = '<div class="loading small"><div class="spinner"></div></div>';
    post('wissen/search', { query: q }).then(function (r) {
      var rows = Array.isArray(r) ? r : (r.results || []);
      $('wp-out').innerHTML = rows.length ? '<div class="rows">' + rows.map(function (x) {
        var file = x.type === 'file';
        var title = file ? (x.document_title && x.document_title !== x.title ? x.document_title + ' · ' + x.title : x.title) : x.title;
        var open = file ? x.source || x.path : x.path;
        return '<div class="row"><span class="w-hit">' + icon(file ? 'folder' : 'book') + '<span><b>' + esc(title) + '</b>' +
          '<span class="muted small">' + esc(file ? (x.folder || '') + (x.updated ? ' · ' + wDate(x.updated) : '') : (x.snippet || '').slice(0, 160)) + '</span></span></span>' +
          (open ? '<button class="btn btn-sm btn-ghost" data-wopen="' + esc(open) + '">Öffnen</button>' : '') + '</div>';
      }).join('') + '</div>' : '<div class="empty">Nichts gefunden. ' + (d.status.kind === 'corpus' ? 'Gesucht wird in Dateinamen, Titeln und Überschriften, nicht im Inhalt.' : '') + '</div>';
      $('wp-out').querySelectorAll('[data-wopen]').forEach(function (b) { b.onclick = function () { post('wissen/open', { folder: b.dataset.wopen }); }; });
    }, function () { $('wp-out').innerHTML = ''; });
  };
  on('wp-go', probe);
  $('wp-q').onkeydown = function (ev) { if (ev.key === 'Enter') probe(); };
  // schedule
  if ($('ws-save')) {
    var showPlan = function () { $('ws-plan').classList.toggle('hidden', (document.querySelector('[name=wsm]:checked') || {}).value !== 'schedule'); };
    document.querySelectorAll('[name=wsm]').forEach(function (r) { r.onchange = showPlan; });
    bindSchedule('ws-');
    showPlan();
    $('ws-save').onclick = function () {
      var m = (document.querySelector('[name=wsm]:checked') || {}).value, sched = null;
      if (m === 'schedule') {
        var plan = readSchedule('ws-');
        if (plan.error) { toast(plan.error); return; }
        sched = plan.keep ? d.schedule : { cron: plan.cron, tz: Intl.DateTimeFormat().resolvedOptions().timeZone || '' };
      }
      post('wissen/schedule', { schedule: sched }, function () { toast(sched ? 'Wird jetzt regelmäßig abgeglichen.' : 'Gespeichert.'); reload(); setTimeout(loadAutos, 1500); });
    };
  }
  // rights
  main.querySelectorAll('[data-wright]').forEach(function (c) {
    c.onchange = function () {
      var body = {};
      body[c.dataset.wright] = c.checked;
      post('wissen/rights', body, function () { toast('Gespeichert.'); reload(); });
    };
  });
  on('w-more', function () { wikiMoreSheet(name, d); });
}

function wikiMoreSheet(name, d) {
  sheet('<div class="sheet-head"><div class="sheet-title">' + esc(name) + '</div><div class="muted w-path">' + esc(d.status.wiki) + '</div></div>' +
    '<div class="sheet-body"><div class="field"><label for="wm-name">Umbenennen</label><div class="input-wrap"><input type="text" id="wm-name" value="' + esc(name) + '" spellcheck="false">' +
    '<button class="btn btn-sm" id="wm-rename">Umbenennen</button></div><div class="hint">Der Ordner behält seinen Namen.</div></div>' +
    '<div class="field"><label>Aus der Liste nehmen</label><div class="hint">Der Eintrag verschwindet aus „Wissen“ und aus der Suche des Chats. Der Ordner und alle Dateien bleiben, wo sie sind.</div>' +
    '<button class="btn btn-danger" id="wm-remove">Aus der Liste nehmen</button></div>' +
    '<div class="callout err hidden" id="wm-err"></div></div>' +
    '<div class="sheet-foot"><button class="btn" id="wm-folder">' + icon('folder') + 'Ordner öffnen</button><div class="right"><button class="btn" id="wm-close">Schließen</button></div></div>');
  var fail = function (e) { $('wm-err').textContent = e.message; $('wm-err').classList.remove('hidden'); };
  $('wm-close').onclick = closeSheet;
  $('wm-folder').onclick = function () { api('POST', 'wissen/open', { wissen: { name: name, folder: d.status.wiki } }).catch(fail); };
  $('wm-rename').onclick = function () {
    var n = $('wm-name').value.trim();
    if (!n || n === name) return;
    api('POST', 'wissen/rename', { wissen: { name: name, new_name: n } }).then(function (r) {
      closeSheet(); toast('Umbenannt.'); state.wd = null;
      loadWissen().then(function () { go({ kind: 'wiki', id: r.name }); });
    }).catch(fail);
  };
  $('wm-remove').onclick = function () {
    var b = $('wm-remove');
    if (!b.dataset.sure) { b.dataset.sure = '1'; b.textContent = 'Wirklich aus der Liste nehmen?'; return; }
    api('POST', 'wissen/remove', { wissen: { name: name } }).then(function () {
      closeSheet(); toast('Aus der Liste genommen.'); loadWissen().then(function () { go({ kind: 'wissens' }); });
    }).catch(fail);
  };
}
