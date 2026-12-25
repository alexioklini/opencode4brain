/* Brain-Agent – evaluations (Auswertungen, app_board.go, board_plugin.go). Loaded before app.js,
   whose helpers ($, esc, api, go, pageHead, popup, sheet, …) it uses when its functions are called.

   An evaluation is an agent with output type board: a page of fixed blocks and, per run, the data
   (a state). »Auswertungen« lists them as tiles with the time of their newest state; a tile opens
   the page, drawn by drawBoard from the plugin opencode-ansichten (/board/board.js, loaded when
   first needed). »Neu laden« starts a run (with the form, if the agent has fields), »Frühere
   Stände« shows an older state; key figures compare with the state before the one shown. The
   filters of each evaluation are kept in this window's storage. »Gemeldet« shows a report of »Nur
   melden, wenn«; »Im Chat ändern« and »Im Chat nachfragen« open a chat (chat.go, 4.4b);
   »Herunterladen« saves the tables as Excel or prints the page (board_export.go, 4.7). At the end:
   the window's side of views drawn in the chat itself (embed.js, way A). */
'use strict';

// ---- the renderer of the plugin ------------------------------------------------------------

var boardLibLoad = null;
function boardLib() {
  if (window.drawBoard) return Promise.resolve();
  if (boardLibLoad) return boardLibLoad;
  boardLibLoad = new Promise(function (resolve, reject) {
    var css = document.createElement('link');
    css.rel = 'stylesheet';
    css.href = '/board/board.css';
    document.head.appendChild(css);
    var js = document.createElement('script');
    js.src = '/board/board.js';
    js.onload = function () { if (window.drawBoard) resolve(); else reject(new Error('Ansichten sind nicht installiert.')); };
    js.onerror = function () { boardLibLoad = null; js.remove(); reject(new Error('Ansichten sind nicht installiert.')); };
    document.head.appendChild(js);
  });
  return boardLibLoad;
}

// The state drawBoard keeps per evaluation (filters, tabs, sorting, inputs), also in the storage.
var boardKept = {};
function boardDrawState(key) {
  if (!boardKept[key]) {
    var s = {};
    try { s = JSON.parse(store('board.' + key)) || {}; } catch (e) { s = {}; }
    boardKept[key] = s;
  }
  var st = boardKept[key];
  st.hideTitle = true;
  // a cell of a column of type mail or termin: the item opens in the mail program (mail_zeigen.go)
  st.onOpen = function (doc) {
    if (/^brain-mail:/i.test(String(doc || ''))) api('POST', 'link', { what: String(doc) }).catch(function (e) { toast(e.message); });
  };
  st.onChange = function () {
    store('board.' + key, JSON.stringify({ filters: st.filters, tabs: st.tabs, sort: st.sort, values: st.values }));
  };
  return st;
}
// drawInto: a page with its data into an element; a missing renderer is a short message.
function drawInto(el, page, data, st) {
  if (!el) return;
  if (!page) { el.innerHTML = '<div class="empty-card">' + tile('chart', 'teal') + '<div><b>Noch keine Seite</b></div></div>'; return; }
  boardLib().then(function () { window.drawBoard(el, page, data || {}, st); })
    .catch(function (e) { el.innerHTML = '<div class="callout warn">' + icon('alert') + '<span>' + esc(e.message) + '</span></div>'; });
}

// ---- data ----------------------------------------------------------------------------------

function loadBoards() {
  return api('GET', 'boards').then(function (res) { state.boards = res; })
    .catch(function () { state.boards = state.boards || { installed: false, boards: [] }; })
    .then(function () { drawSide(); redrawPage(['boards']); centralAfterLoad(); });
}
function boardsShown() { var b = state.boards; return !!b && (b.installed || (b.boards || []).length > 0); }
// loadBoard: one evaluation; drawn anew only when something it shows changed. An answer that a newer
// question has overtaken is dropped: it would put back the page from before the run's end.
var boardAsk = 0;
function loadBoard(key) {
  var pick = (state.bsel || {})[key] || '', mine = ++boardAsk;
  return api('GET', 'board?key=' + encodeURIComponent(key) + (pick ? '&state=' + encodeURIComponent(pick) : '')).then(function (res) {
    if (mine !== boardAsk) return;
    var sig = JSON.stringify([(res.states || []).map(function (s) { return s.id; }), res.running, res.error, pick]);
    var old = state.bview && state.bview.key === key ? state.bview : null;
    state.bview = { key: key, res: res, sig: sig, error: '' };
    if (isView('board', key) && (!old || old.sig !== sig)) redrawPage(['board']);
  }).catch(function (e) {
    if (mine !== boardAsk) return;
    if (pick) { delete state.bsel[key]; return loadBoard(key); }
    state.bview = { key: key, res: null, error: e.message };
    if (isView('board', key)) redrawPage(['board']);
  });
}
// A run of an evaluation started or ended: its tile and its page follow.
function boardsEvent() {
  if (!boardsShown()) return;
  loadBoards();
  if (state.view.kind === 'board') loadBoard(state.view.id);
}

// ---- dates ---------------------------------------------------------------------------------

function bTime(iso, year) {
  var d = new Date(iso);
  if (isNaN(d)) return '';
  return two(d.getDate()) + '.' + two(d.getMonth() + 1) + '.' + (year ? d.getFullYear() : '') + ', ' + two(d.getHours()) + ':' + two(d.getMinutes());
}

// ---- the left list and the tiles ---------------------------------------------------------------

// »KI-Applikationen«: where agents are used – evaluations to look at and agents to start.
function appAgents() { return state.agents ? agentGroups(true).reduce(function (n, g) { return n.concat(g.list); }, []) : []; }
function boardsSide() {
  var nb = boardsShown() ? (state.boards.boards || []).length : 0, na = appAgents().length;
  if (!boardsShown() && !na) return '';
  var n = nb + na;
  return '<div class="item menu-item' + (isView('boards') || isView('board') || isView('agents') ? ' on' : '') + '" data-go="boards" role="button" tabindex="0">' + tile('chart', 'teal') +
    '<span class="item-main"><span class="item-title">KI-Applikationen</span></span>' + (n ? '<span class="count">' + n + '</span>' : '') + '</div>';
}
// Where an evaluation comes from, for the tabs: own, a team, everyone, central.
function boardScope(b) {
  var s = b.scope || '';
  if (s === 'local') return 'local';
  if (s.indexOf('team:') === 0) return 'team';
  if (s === 'central') return 'central';
  return 'global';
}
var BOARD_TABS = [['', 'Alle'], ['local', 'Eigene'], ['team', 'Team'], ['global', 'Für alle'], ['central', 'Zentral']];
function boardTile(b) {
  var sub = b.running ? '<span class="spinner small"></span> Wird geladen …' : b.at ? 'Stand ' + esc(bTime(b.at)) : 'Noch keine Daten';
  return '<button class="agent-card board-tile" data-board="' + esc(b.key) + '">' + agentIcon(b, 40) +
    '<div><div class="agent-name">' + esc(b.name) + '</div><div class="agent-desc">' + sub + '</div>' +
    (b.reported ? '<div class="agent-desc"><span class="text-warn">Gemeldet: ' + esc(b.reported) + '</span></div>' : '') +
    (b.error ? '<div class="agent-desc" title="' + esc(b.error) + '"><span class="text-err">Letzter Fehler ' + esc(bTime(b.error_at)) + '</span></div>' : '') + '</div></button>';
}
function boardsPage() {
  var B = state.boards;
  var head = pageHead('KI-Applikationen', '', '<button class="btn" data-go="history">' + icon('history') + 'Alle Läufe</button>');
  if (!B || state.agents === null) return head + '<div class="loading small"><div class="spinner"></div></div>';
  var all = (B.boards || []).filter(function (b) { return matches(b.name + ' ' + (b.description || '')); });
  var groups = agentGroups(false);
  var have = {};
  all.forEach(function (b) { have[boardScope(b)] = true; });
  groups.forEach(function (g) { g.list.forEach(function (a) { have[boardScope(a)] = true; }); });
  var cur = state.btab || '';
  if (cur && !have[cur]) cur = '';
  var tabs = BOARD_TABS.filter(function (t) { return !t[0] || have[t[0]]; });
  var inTab = function (x) { return !cur || boardScope(x) === cur; };
  var list = all.filter(inTab);
  var start = groups.map(function (g) { return { cat: g.cat, list: g.list.filter(inTab) }; }).filter(function (g) { return g.list.length; });
  var view = list.length ? '<div class="section-title">Zum Ansehen</div><div class="agents">' + list.map(boardTile).join('') + '</div>' : '';
  var go = start.length ? '<div class="section-title">Zum Starten</div>' + start.map(function (g) {
    return (start.length > 1 || g.cat ? '<div class="agent-cat"><span class="cat-dot" style="background:' + esc((g.cat && g.cat.color) || 'var(--cat-default)') + '"></span>' + esc(g.cat ? g.cat.name : 'Weitere') + '</div>' : '') +
      '<div class="agents">' + g.list.map(agentCard).join('') + '</div>';
  }).join('') : '';
  return head + (state.agentsError ? '<div class="callout warn">' + icon('alert') + '<span>' + esc(state.agentsError) + '</span></div>' : '') +
    (tabs.length > 2 ? '<div class="seg">' + tabs.map(function (t) {
      return '<button class="' + (t[0] === cur ? 'on' : '') + '" data-btab="' + t[0] + '">' + esc(t[1]) + '</button>';
    }).join('') + '</div>' : '') +
    (view || go ? view + go : '<div class="empty-card">' + tile('chart', 'teal') + '<div><b>Noch keine KI-Applikationen</b></div></div>');
}
function bindBoards() {
  bindPage();
  var main = $('main');
  main.querySelectorAll('[data-btab]').forEach(function (b) { b.onclick = function () { state.btab = b.dataset.btab; drawPane(); }; });
  main.querySelectorAll('[data-board]').forEach(function (b) { b.onclick = function () { go({ kind: 'board', id: b.dataset.board }); }; });
}

// ---- one evaluation ----------------------------------------------------------------------------

function boardPage(key) {
  var v = state.bview && state.bview.key === key ? state.bview : null;
  if (!v) { loadBoard(key); return pageHead('KI-Applikation', '') + '<div class="loading small"><div class="spinner"></div></div>'; }
  if (!v.res) return pageHead('KI-Applikation', '') + '<div class="callout">' + esc(v.error || 'Diese KI-Applikation gibt es nicht mehr.') + '</div>';
  var r = v.res, a = r.agent, shown = r.state;
  var newest = (r.states || [])[0];
  var sub = r.running ? '<span class="spinner small"></span> Wird geladen …'
    : shown ? 'Stand ' + esc(bTime(shown.at, true)) : 'Noch keine Daten';
  if (r.running && shown) sub = 'Stand ' + esc(bTime(shown.at, true)) + ' · ' + sub;
  var own = key.indexOf('local:') === 0;
  var actions = ((r.states || []).length > 1 ? '<button class="btn" id="bd-states">' + icon('history') + 'Frühere Stände</button>' : '') +
    (shown ? '<button class="btn" id="bd-ask">' + icon('chat') + 'Im Chat nachfragen</button>' : '') +
    (shown && r.installed ? '<button class="btn" id="bd-down">' + icon('download') + 'Herunterladen</button>' : '') +
    (own ? '<button class="btn" id="bd-change">' + icon('chat') + 'Im Chat ändern</button>' : '') +
    (own ? '<button class="btn" data-go-edit="' + esc(a.id) + '">' + icon('pencil') + 'Bearbeiten</button>' : '') +
    (isCentralBoard(key) ? '' : '<button class="btn" id="bd-auto">' + icon('clock') + 'Automatisch aktualisieren</button>') +
    (isCentralBoard(key) ? centralBoardButton(r) : '<button class="btn btn-primary" id="bd-reload"' + (r.running ? ' disabled' : '') + '>' + icon('refresh') + 'Neu laden</button>');
  var older = shown && newest && shown.id !== newest.id;
  return pageHead(esc(a.name), sub, actions, '<a class="link back" data-go="boards">' + icon('back') + '</a>' + agentIcon(a, 40)) +
    (r.error ? '<div class="callout err">' + icon('alert') + '<span>' + esc(r.error) + '</span></div>' : '') +
    (r.reported ? '<div class="callout warn">' + icon('bell') + '<span>Gemeldet: ' + esc(r.reported) + '</span></div>' : '') +
    (isCentralBoard(key) ? '' : boardAutoLines(key)) +
    (older ? '<div class="callout board-old">' + icon('history') + '<span>Stand ' + esc(bTime(shown.at, true)) + '</span><button class="btn btn-sm" id="bd-newest">Neuester Stand</button></div>' : '') +
    (r.installed ? '' : '<div class="callout warn">' + icon('alert') + '<span>Ansichten sind nicht installiert.</span></div>') +
    '<div class="board-host" id="board-host"></div>';
}
function bindBoard(key) {
  bindPage();
  bindLocalButtons($('main'));
  var v = state.bview && state.bview.key === key ? state.bview : null;
  if (!v || !v.res) return;
  var r = v.res, st = boardDrawState(key);
  st.previous = r.previous || null;
  if (r.installed) drawInto($('board-host'), r.agent.board, r.state ? r.state.data : null, st);
  if ($('bd-newest')) $('bd-newest').onclick = function () { delete state.bsel[key]; loadBoard(key); };
  if ($('bd-states')) $('bd-states').onclick = function () {
    var cur = r.state ? r.state.id : '';
    popup($('bd-states'), [{ head: 'Frühere Stände' }].concat((r.states || []).slice(0, 50).map(function (s, i) {
      return { label: 'Stand ' + bTime(s.at, true), icon: 'clock', check: s.id === cur, act: function () {
        state.bsel = state.bsel || {};
        if (i === 0) delete state.bsel[key]; else state.bsel[key] = s.id;
        loadBoard(key);
      } };
    })));
  };
  if (isCentralBoard(key)) bindCentralBoard(key, r); else $('bd-reload').onclick = function () { boardReload(r.agent); };
  if ($('bd-auto')) $('bd-auto').onclick = function () { boardAutoMenu(key, $('bd-auto')); };
  if ($('bd-change')) $('bd-change').onclick = function () { boardChange(key, $('bd-change')); };
  if ($('bd-ask')) $('bd-ask').onclick = function () { boardFollowUp(key, r, $('bd-ask')); };
  if ($('bd-down')) $('bd-down').onclick = function () { boardDownload($('bd-down'), r.agent.name, $('board-host'), 'board'); };
}

// ---- »Automatisch aktualisieren«: executions of the evaluation on a schedule or an event ----------

// The executions (local_agents.go) that update this evaluation by themselves: a schedule runs
// »agents board-refresh« (its program or a run of the model), an event of a connector the same
// (agents_sync.go). Made and changed with the sheet of every agent (local.js execSheet).
function boardAutos(key) {
  return ((state.local || {}).executions || []).filter(function (x) {
    return x.agent === key && (x.mode === 'schedule' || x.mode === 'event');
  });
}
function boardAutoLines(key) {
  return boardAutos(key).map(function (x) {
    var auto = (state.autos || []).filter(function (a) { return a.execution === x.id; })[0];
    var next = x.mode === 'schedule' && auto && auto.status === 'active' && auto.next ? ' · Nächster Lauf: ' + until(auto.next) : '';
    var problem = ((state.local || {}).problems || {})[x.id];
    return '<div class="callout board-auto">' + icon(x.mode === 'event' ? 'bell' : 'clock') + '<span>' + esc(execWhen(x)) + esc(next) +
      (problem ? ' · <span class="text-err">Läuft nicht von selbst: ' + esc(problem) + '</span>' : '') + '</span>' +
      '<button class="btn btn-sm" data-exec-edit="' + esc(x.id) + '">Ändern</button></div>';
  }).join('');
}
function boardAutoMenu(key, btn) {
  var start = function (mode) { return function () { execSheet(key, { agent: key, mode: mode, values: {} }); }; };
  var items = boardAutos(key).map(function (x) {
    return { label: execWhen(x), icon: x.mode === 'event' ? 'bell' : 'clock', act: function () { execSheet(x.agent, x); } };
  });
  if (items.length) items.push({ sep: true });
  items.push({ label: 'Regelmäßig …', icon: 'clock', act: start('schedule') },
    { label: 'Wenn etwas passiert …', icon: 'bell', act: start('event') });
  popup(btn, items);
}

// ---- »Herunterladen«: the tables as Excel, the view as PDF (board_export.go) ------------------------

// boardDownload: the menu under the button; host holds the view drawn, what says which one is printed
// (the print rules in app.css: html[data-print]).
function boardDownload(btn, title, host, what) {
  var items = [{ label: 'Als PDF', icon: 'file', act: function () { boardPrint(what); } }];
  // Excel only for a view with a table (a form has none).
  if (host && host.querySelector('table.bb-t:not(.bb-edit)')) {
    items.unshift({ label: 'Als Excel', icon: 'list', act: function () { boardExcel(btn, title, host); } });
  }
  popup(btn, items);
}

// boardTables: the tables of a view as drawn – filtered and sorted, with all their rows (a table cut
// at its limit shows them all first). Cells as text; those of number columns marked.
function boardTables(host) {
  [].forEach.call(host.querySelectorAll('.bb-table .bb-foot button'), function (b) { b.click(); });
  var text = function (c) { return c.textContent.replace(/[▲▼]/g, '').replace(/\s+/g, ' ').trim(); };
  // a column of type mail or termin is a button in the window (bb-x), nothing for Excel
  var kept = function (tr) { return [].filter.call(tr.children, function (c) { return !c.classList.contains('bb-x'); }); };
  var cells = function (tr) {
    return kept(tr).map(function (c) { return { t: text(c), n: c.classList.contains('bb-n') }; });
  };
  // The name of a table: the nearest heading above it (its section or card), else its tab.
  var heading = function (t) {
    for (var n = t.parentNode; n && n !== host; n = n.parentNode) {
      var h = [].filter.call(n.children || [], function (c) { return c.classList.contains('bb-h'); })[0];
      if (h && h.textContent.trim()) return h.textContent.trim();
    }
    return '';
  };
  return [].filter.call(host.querySelectorAll('table.bb-t'), function (t) { return !t.classList.contains('bb-edit'); }).map(function (t) {
    var th = t.querySelector('thead tr'), ft = t.querySelector('tfoot tr');
    return { name: heading(t), head: th ? kept(th).map(text) : [],
      rows: [].map.call(t.querySelectorAll('tbody tr'), cells), foot: ft ? cells(ft) : [] };
  });
}

function boardExcel(btn, title, host) {
  var tables = host ? boardTables(host) : [];
  if (!tables.length) { toast('Keine Tabelle.'); return; }
  if (tables.length === 1 && !tables[0].name) tables[0].name = title;
  btn.disabled = true;
  api('POST', 'board/excel', { title: title, tables: tables }).then(function (res) {
    toastAction('Gespeichert.', 'Öffnen', function () {
      api('POST', 'board/excel-open', { id: res.id }).catch(function (e) { toast(e.message); });
    });
  }).catch(function (e) { toast(e.message); }).then(function () { btn.disabled = false; });
}

// boardPrint: the print dialog of the window with only the view (»Als PDF« is there). The window of
// the app prints through brainPrint (window_darwin.go); WebView2 and a browser know window.print.
function boardPrint(what) {
  document.documentElement.setAttribute('data-print', what);
  closePopup();
  setTimeout(function () {
    if (window.brainPrint) window.brainPrint(); else window.print();
  }, 50);
}

// toastAction: a short message with one button.
function toastAction(text, label, act) {
  toast(text);
  var t = $('toast'), b = document.createElement('button');
  b.type = 'button';
  b.className = 'toast-act';
  b.textContent = label;
  b.onclick = function () { t.classList.add('hidden'); act(); };
  t.appendChild(b);
  clearTimeout(toast.timer);
  toast.timer = setTimeout(function () { t.classList.add('hidden'); }, 8000);
}

// ---- in the chat: change an own evaluation, ask about what is shown (4.4b) ---------------------

// boardOpenChat: a chat the app opened for the window – shown at once.
function boardOpenChat(id) {
  go({ kind: 'chat', id: id, focus: true });
  loadChats();
}
// boardChange: »Im Chat ändern« – a new chat with the task.
function boardChange(key, btn) {
  if (btn) btn.disabled = true;
  api('POST', 'chat/change', { key: key, dir: state.dir || '' }).then(function (res) { boardOpenChat(res.id); })
    .catch(function (e) { toast(e.message); }).then(function () { if (btn) btn.disabled = false; });
}
// boardFollowUp: »Im Chat nachfragen« – the chat of the run shown; a run without one asks for the
// question first and opens a new chat with the cut-out shown.
function boardFollowUp(key, r, btn) {
  var run = r.state ? r.state.run : '';
  if (btn) btn.disabled = true;
  api('POST', 'chat/followup', { key: key, id: run }).then(function (res) {
    if (res.id) { boardOpenChat(res.id); return; }
    sheet('<div class="sheet-head"><div class="sheet-title">' + esc(r.agent.name) + '</div></div>' +
      '<div class="sheet-body"><div class="field"><label for="bq-text">Frage</label><textarea id="bq-text" rows="3"></textarea></div>' +
      '<div class="callout err hidden" id="bq-err"></div></div>' +
      '<div class="sheet-foot"><div class="right"><button class="btn" id="bq-cancel">Abbrechen</button><button class="btn btn-primary" id="bq-go">' + icon('chat') + 'Fragen</button></div></div>', true);
    $('bq-text').focus();
    $('bq-cancel').onclick = closeSheet;
    $('bq-go').onclick = function () {
      var q = $('bq-text').value.trim();
      if (!q) { $('bq-text').focus(); return; }
      $('bq-go').disabled = true;
      api('POST', 'chat/followup', { key: key, id: run, note: q, what: boardCutOut(key, r) }).then(function (res2) {
        closeSheet();
        boardOpenChat(res2.id);
      }).catch(function (e) { $('bq-err').textContent = e.message; $('bq-err').classList.remove('hidden'); $('bq-go').disabled = false; });
    };
  }).catch(function (e) { toast(e.message); }).then(function () { if (btn) btn.disabled = false; });
}

// boardCutOut: what the page shows – the stand, the filters set and the rows of its tables as they
// are drawn (filtered, sorted), shortened to a sensible size.
var BOARD_CUT_ROWS = 40, BOARD_CUT_CHARS = 10000;
function boardCutOut(key, r) {
  var lines = [], st = boardKept[key] || {}, page = r.agent.board || {};
  if (r.state && r.state.at) lines.push('Stand ' + bTime(r.state.at, true));
  var labels = {};
  (function walk(x) {
    if (Array.isArray(x)) { x.forEach(walk); return; }
    if (!x || typeof x !== 'object') return;
    if (x.type === 'filter' && typeof x.id === 'string') labels[x.id] = x.label || x.id;
    Object.keys(x).forEach(function (k) { if (x[k] && typeof x[k] === 'object') walk(x[k]); });
  })(page.layout);
  (Array.isArray(page.filters) ? page.filters : []).forEach(function (x) {
    if (x && typeof x.id === 'string') labels[x.id] = x.label || x.id;
  });
  Object.keys(st.filters || {}).forEach(function (id) {
    var v = st.filters[id], text = '';
    if (Array.isArray(v)) text = v.join(', ');
    else if (v && typeof v === 'object') text = [v.from || '', v.to || ''].join(' – ');
    else if (v !== null && v !== undefined) text = String(v);
    if (text.replace(/[\s–]/g, '')) lines.push('Filter ' + (labels[id] || id) + ': ' + text);
  });
  var host = $('board-host');
  (host ? [].slice.call(host.querySelectorAll('table')) : []).forEach(function (t) {
    var card = t.closest('.bb-card'), head = card && card.querySelector('.bb-h');
    var cells = function (tr) {
      return [].slice.call(tr.children).map(function (c) { return c.textContent.replace(/[▲▼]/g, '').replace(/\s+/g, ' ').trim(); }).join(' | ');
    };
    var rows = [].slice.call(t.querySelectorAll('tbody tr'));
    lines.push('');
    if (head && head.textContent.trim()) lines.push(head.textContent.trim());
    var th = t.querySelector('thead tr');
    if (th) lines.push(cells(th));
    rows.slice(0, BOARD_CUT_ROWS).forEach(function (tr) { lines.push(cells(tr)); });
    if (rows.length > BOARD_CUT_ROWS) lines.push('… ' + (rows.length - BOARD_CUT_ROWS) + ' weitere Zeilen');
  });
  var text = lines.join('\n');
  return text.length > BOARD_CUT_CHARS ? text.slice(0, BOARD_CUT_CHARS) + '\n…' : text;
}

// ---- views drawn in the chat itself (embed.js, way A) ---------------------------------------------
// The frame tells which views it drew in place of their block: the panel beside the chat then holds
// back (its button »Ansicht« stays). A question from a row and a source go the same way as from
// the panel. A closing button sends {type: 'brain-board-submit', …}: the way back of the panel
// (bchatFromFrame in boardchat.js). Only from the chat's frame.
var boardInline = {};
window.addEventListener('message', function (ev) {
  var f = state.frame, d = ev.data;
  if (!f || !f.base || ev.origin !== f.base || !d || typeof d.session !== 'string') return;
  if (d.type === 'brain-board-submit') { bchatFromFrame(d); return; }
  if (typeof d.brain !== 'string') return;
  if (d.brain === 'board-inline') {
    var seen = boardInline[d.session] || (boardInline[d.session] = {});
    var k = d.message + '#' + d.index;
    if (seen[k]) return;
    seen[k] = true;
    // Also when the panel learns of this view only after the frame drew it (then it would come to
    // the front): checked again a little later.
    var hold = function (first) {
      var n = bchat.session === d.session && bchat.list.length ? bchat.list[bchat.list.length - 1] : null;
      if (!first && !(n && seen[n.message + '#' + n.index])) return;
      if (bchat.closed[d.session] && !first) return;
      bchat.closed[d.session] = true;
      if (isView('chat') && state.view.id === d.session) bchatDraw();
    };
    hold(true);
    setTimeout(hold, 1500);
    setTimeout(hold, 4000);
  } else if (d.brain === 'board-ask') {
    api('POST', 'chat/ask', { id: d.session, note: String(d.text || '') }).then(function () { toast('Frage gesendet.'); })
      .catch(function (e) { toast(e.message); });
  } else if (d.brain === 'board-open') {
    api('POST', 'chat/source', { id: d.session, what: String(d.doc || '') }).catch(function (e) { toast(e.message); });
  }
});// boardReload starts a run; an evaluation with fields asks for their values first, as a card does.
function boardReload(a) {
  var start = function (values, done) {
    return api('POST', 'agents/run', { id: agentKey(a), values: values }).then(function (run) {
      state.runs = [run].concat((state.runs || []).filter(function (x) { return x.id !== run.id; }));
      state.bsel = state.bsel || {};
      delete state.bsel[agentKey(a)];
      if (done) done();
      loadBoard(agentKey(a));
      loadBoards();
    });
  };
  if (!(a.inputs || []).length) {
    $('bd-reload').disabled = true;
    start({}).catch(function (e) { toast(e.message); loadBoard(agentKey(a)); $('bd-reload').disabled = false; });
    return;
  }
  sheet('<div class="sheet-head"><div class="sheet-title">' + esc(a.name) + '</div></div>' +
    '<div class="sheet-body">' + formFields(a.inputs, store('board.values.' + agentKey(a)) ? JSON.parse(store('board.values.' + agentKey(a))) : {}, 'bv-') +
    '<div class="callout err hidden" id="bv-err"></div></div>' +
    '<div class="sheet-foot"><div class="right"><button class="btn" id="bv-cancel">Abbrechen</button><button class="btn btn-primary" id="bv-go">' + icon('refresh') + 'Neu laden</button></div></div>', true);
  bindPickers($('sheet'));
  $('bv-cancel').onclick = closeSheet;
  $('bv-go').onclick = function () {
    var values = readFields(a.inputs, 'bv-'), missing = (a.inputs || []).filter(function (f) { return f.required && !values[f.id] && !f.default; });
    if (missing.length) { $('bv-err').textContent = '„' + (missing[0].label || missing[0].id) + '“ fehlt'; $('bv-err').classList.remove('hidden'); return; }
    $('bv-go').disabled = true;
    store('board.values.' + agentKey(a), JSON.stringify(values));
    start(values, closeSheet).catch(function (e) { $('bv-err').textContent = e.message; $('bv-err').classList.remove('hidden'); $('bv-go').disabled = false; });
  };
}

// ---- the preview the command line asks for --------------------------------------------------------

function previewPage() {
  var p = state.bpreview;
  if (p === undefined) {
    api('GET', 'board/preview').then(function (res) { state.bpreview = res.preview || null; if (isView('bpreview')) redrawPage(['bpreview']); })
      .catch(function () { state.bpreview = null; });
    return pageHead('Vorschau', '') + '<div class="loading small"><div class="spinner"></div></div>';
  }
  if (!p) return pageHead('Vorschau', '') + '<div class="empty-card">' + tile('chart', 'teal') + '<div><b>Keine Vorschau</b></div></div>';
  return pageHead(esc(p.name || 'Vorschau'), '<span class="pill pill-warn">Vorschau</span>') + '<div class="board-host" id="board-host"></div>';
}
function bindPreview() {
  bindPage();
  var p = state.bpreview;
  if (p) drawInto($('board-host'), p.board, p.data, { hideTitle: true });
}
// A new preview: shown at once, also when the window opened for it.
function previewEvent() {
  state.bpreview = undefined;
  go({ kind: 'bpreview' });
}
// At the start: a fresh preview not yet seen opens.
function previewAtStart() {
  api('GET', 'board/preview').then(function (res) {
    var p = res.preview;
    if (!p || store('preview.seen') === p.at) return;
    store('preview.seen', p.at);
    state.bpreview = p;
    go({ kind: 'bpreview' });
  }).catch(function () { /* none */ });
}

// ---- in the editor: the page with the newest data, and the knowledge of a run -------------------

function editorBoard(ed) {
  var host = $('ed-board');
  if (!host) return;
  var page = ed.def.board;
  // »Im Chat ändern«: the page is changed by the model, not here.
  if (ed.id && !$('ed-board-chat')) {
    var b = document.createElement('button');
    b.className = 'btn btn-sm';
    b.id = 'ed-board-chat';
    b.type = 'button';
    b.style.marginTop = '10px';
    b.innerHTML = icon('chat') + 'Im Chat ändern';
    b.onclick = function () { boardChange('local:' + ed.id, b); };
    host.parentNode.insertBefore(b, host.nextSibling);
  }
  if (!page || !ed.id) { drawInto(host, page, null, { hideTitle: true }); return; }
  api('GET', 'board?draft=1&key=' + encodeURIComponent('local:' + ed.id)).then(function (res) {
    var st = { hideTitle: true, previous: res.previous || null };
    drawInto($('ed-board'), page, res.state ? res.state.data : null, st);
  }).catch(function () { drawInto($('ed-board'), page, null, { hideTitle: true }); });
}
// knowledgeCard: the collections a run sees – none chosen: as in any chat.
function knowledgeCard(d) {
  return '<div class="card"><h2>Wissen</h2><div id="ed-know">' + knowledgeBody(d) + '</div></div>';
}
function knowledgeBody(d) {
  if (!state.wissen) return '<div class="loading small"><div class="spinner"></div></div>';
  var k = d.knowledge || { collections: [], only: true };
  var names = ((state.wissen || {}).wikis || []).map(function (w) { return w.name; });
  (k.collections || []).forEach(function (c) { if (names.indexOf(c) < 0) names.push(c); });
  names.sort(function (x, y) { return x.localeCompare(y, 'de'); });
  if (!names.length) return '<div class="muted">Keine Sammlungen.</div>';
  var known = ((state.wissen || {}).wikis || []).map(function (w) { return w.name; });
  var only = k.only !== false;
  return '<div class="ed-know">' + names.map(function (n, i) {
    var on = (k.collections || []).indexOf(n) >= 0;
    return '<label class="switch"><input type="checkbox" data-know="' + i + '" value="' + esc(n) + '"' + (on ? ' checked' : '') + '> ' + esc(n) +
      (known.indexOf(n) < 0 ? ' <span class="text-err">nicht verfügbar</span>' : '') + '</label>';
  }).join('') + '</div>' +
    '<div class="modes" style="margin-top:12px"><label class="mode"><input type="radio" name="ed-know-only" value="1"' + (only ? ' checked' : '') + '><span><b>Nur diese</b></span></label>' +
    '<label class="mode"><input type="radio" name="ed-know-only" value="0"' + (!only ? ' checked' : '') + '><span><b>Zusätzlich zu meinen</b></span></label></div>';
}
// readKnowledge: the editor's choice into the definition.
function readKnowledge(d) {
  if (!$('ed-know') || !state.wissen) return;
  var chosen = [].slice.call(document.querySelectorAll('[data-know]')).filter(function (c) { return c.checked; }).map(function (c) { return c.value; });
  var only = (document.querySelector('[name=ed-know-only]:checked') || {}).value !== '0';
  if (chosen.length) d.knowledge = { collections: chosen, only: only };
  else delete d.knowledge;
}
function bindKnowledge(ed) {
  if (state.wissen) return;
  loadWissen().then(function () {
    if (state.edit === ed && $('ed-know')) $('ed-know').innerHTML = knowledgeBody(ed.def);
  });
}
