/* Brain-Agent – the window of the app. Talks only to the app's own service on 127.0.0.1
   (app_server.go). Three tabs: "Start" opens the harness (Terminal Agent, Desktop Agent),
   lists the open sessions and later the specialised agents, "Einstellungen" shows whether all is set up and the costs, "Admin"
   holds the details and every change, behind the admin key, which stays in this page's
   memory for a quarter of an hour and is never stored. For users the harness is called
   Brain-Agent; "opencode" appears only where it is technical (admin). */
'use strict';

var TOKEN = new URLSearchParams(location.search).get('t') || '';
var state = { status: null, admin: null, adminUntil: 0, op: null, opWaiters: [], tab: 'start',
  sessions: null, folders: [], home: '', dir: '', agents: null, categories: [], runs: [], agentsError: '',
  agentCat: store('agentCat'), agentQuery: '', history: null, hist: { agent: '', state: '', trigger: '', from: '', to: '', q: '', open: {} } };
// Per-viewer conveniences only (the chosen category); the page works without them.
function store(key, value) {
  try {
    if (value === undefined) return localStorage.getItem('brain.' + key) || '';
    localStorage.setItem('brain.' + key, value);
  } catch (e) { /* no storage: nothing is remembered */ }
  return '';
}

// ---- helpers -------------------------------------------------------------------------------

function $(id) { return document.getElementById(id); }
function esc(s) {
  return String(s == null ? '' : s).replace(/[&<>"']/g, function (c) {
    return { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c];
  });
}
function icon(name) { return '<span class="i i-' + name + '"></span>'; }
function api(method, path, body, admin) {
  var headers = { 'X-Token': TOKEN };
  if (body) headers['Content-Type'] = 'application/json';
  if (admin) headers['X-Admin-Key'] = state.admin || '';
  return fetch('/api/' + path, { method: method, headers: headers, body: body ? JSON.stringify(body) : undefined })
    .then(function (res) {
      return res.json().catch(function () { return {}; }).then(function (data) {
        if (!res.ok) {
          if (res.status === 403 && admin) { state.admin = null; state.adminUntil = 0; }
          throw new Error(data.error || ('HTTP ' + res.status));
        }
        return data;
      });
    });
}
function toast(text) {
  var t = $('toast');
  t.textContent = text;
  t.classList.remove('hidden');
  clearTimeout(toast.timer);
  toast.timer = setTimeout(function () { t.classList.add('hidden'); }, 3500);
}
var usd = new Intl.NumberFormat('de-DE', { style: 'currency', currency: 'USD' });
var num = new Intl.NumberFormat('de-DE');
function money(v) { return usd.format(v || 0); }
function tokens(v) {
  if (!v) return '0';
  if (v >= 1e6) return num.format(Math.round(v / 1e5) / 10) + ' Mio.';
  if (v >= 1e3) return num.format(Math.round(v / 100) / 10) + ' Tsd.';
  return num.format(v);
}
function ago(iso) {
  if (!iso) return '';
  var s = (Date.now() - Date.parse(iso)) / 1000;
  if (s < 60) return 'gerade eben';
  if (s < 3600) return 'vor ' + Math.round(s / 60) + ' Min.';
  return new Date(iso).toLocaleTimeString('de-DE', { hour: '2-digit', minute: '2-digit' }) + ' Uhr';
}
function lineClass(line) {
  if (/^\s*✓/.test(line)) return 'l-ok';
  if (/^\s*✗/.test(line)) return 'l-err';
  if (/^\s*(…|Hinweis)/.test(line)) return 'l-warn';
  if (/^\s*•/.test(line)) return 'l-info';
  return '';
}

// ---- events from the app -------------------------------------------------------------------

function listen() {
  var source = new EventSource('/api/events?t=' + encodeURIComponent(TOKEN));
  source.onmessage = function (msg) {
    var ev = JSON.parse(msg.data);
    if (ev.kind === 'status') { state.status = ev.data; if (!$('overlay').classList.contains('open-op')) render(); }
    else if (ev.kind === 'line') { opLine(ev.data); }
    else if (ev.kind === 'progress') { opProgress(ev.data); }
    else if (ev.kind === 'op') { opState(ev.data); }
    else if (ev.kind === 'agent') {
      // The update service reported something; a fresh status follows by itself.
      if (state.status) { state.status.agent = ev.data; if ($('overlay').classList.contains('hidden')) render(); }
    }
    else if (ev.kind === 'agents') { state.runs = ev.data || []; drawAgents(true); }
    else if (ev.kind === 'agentdefs') { loadAgents(); }
    else if (ev.kind === 'focus') { if (window.brainFocus) window.brainFocus(); }
    else if (ev.kind === 'restart') { toast('Brain-Agent startet in der neuen Version neu …'); }
  };
  source.onerror = function () { /* the browser reconnects by itself */ };
}

// A running change: lines go to the open log, the end resolves the waiting promise.
var opLog = null;
function opLine(line) {
  if (!opLog) return;
  opLog.insertAdjacentHTML('beforeend', '<div class="' + lineClass(line) + '">' + (esc(line) || '&nbsp;') + '</div>');
  opLog.scrollTop = opLog.scrollHeight;
}
// A download: one bar per file in the open log, updated in place.
function opProgress(p) {
  if (!opLog) return;
  var row = null;
  Array.prototype.forEach.call(opLog.querySelectorAll('.dl'), function (r) { if (r.dataset.file === p.file) row = r; });
  if (!row) {
    row = document.createElement('div');
    row.className = 'dl';
    row.dataset.file = p.file;
    row.innerHTML = '<div class="dl-head"><span class="dl-name"></span><span class="dl-num"></span></div><div class="dl-track"><div class="dl-fill"></div></div>';
    row.querySelector('.dl-name').textContent = p.file;
    opLog.appendChild(row);
  }
  var mb = function (n) { return Math.round(n / 1048576); };
  if (p.done < 0) {
    row.classList.add('dl-failed');
    row.querySelector('.dl-num').textContent = 'abgebrochen';
  } else if (p.total > 0) {
    var pct = Math.min(100, Math.floor(p.done * 100 / p.total));
    row.querySelector('.dl-fill').style.width = pct + '%';
    row.querySelector('.dl-num').textContent = pct + ' %  ·  ' + mb(p.done) + ' von ' + mb(p.total) + ' MB';
    if (p.done >= p.total) row.classList.add('dl-done');
  }
  opLog.scrollTop = opLog.scrollHeight;
}
function opState(op) {
  state.op = op;
  if (!op.running) {
    var waiters = state.opWaiters;
    state.opWaiters = [];
    waiters.forEach(function (w) { w(op); });
  }
}
function runOp(body, admin, logElement, keep) {
  opLog = logElement || null;
  if (opLog && !keep) opLog.innerHTML = '';
  return new Promise(function (resolve, reject) {
    state.opWaiters.push(resolve);
    api('POST', 'run', body, admin).catch(function (e) {
      state.opWaiters = state.opWaiters.filter(function (w) { return w !== resolve; });
      reject(e);
    });
  });
}

// ---- overview ------------------------------------------------------------------------------

var HEAD = {
  ok: ['check', 'Alles in Ordnung'],
  update: ['download', 'Ein Update ist verfügbar'],
  problem: ['alert', 'Es gibt Probleme'],
  setup: ['wrench', 'Brain-Agent ist nicht eingerichtet'],
};

function unlocked() { return !!state.admin && Date.now() < state.adminUntil; }

function render() {
  var s = state.status;
  if (!s) return;
  $('who').textContent = [s.user ? s.user.display_name : null, s.hostname, s.os].filter(Boolean).join(' · ');
  if (s.overall === 'setup' && !render.setupShown && !s.cli.installed) {
    render.setupShown = true;
    setTimeout(setupWizard, 50);
  }
  document.querySelectorAll('#nav [data-tab]').forEach(function (b) { b.classList.toggle('on', b.dataset.tab === (state.tab === 'history' ? 'start' : state.tab)); });
  $('admin-icon').className = 'i ' + (unlocked() ? 'i-unlock' : 'i-lock');
  if (state.tab === 'start') $('main').innerHTML = startView(s);
  else if (state.tab === 'history') {
    // A fresh state must not throw away the filters being used or the opened rows.
    if (!$('history')) { $('main').innerHTML = historyView(); bindHistory(); loadHistory(); }
  }
  else if (state.tab === 'settings') $('main').innerHTML = settingsView(s);
  else if (unlocked()) $('main').innerHTML = adminView(s);
  else {
    // A fresh state must not wipe a key being typed.
    var typed = $('unlock-key') ? $('unlock-key').value : '';
    $('main').innerHTML = lockView();
    bindLock();
    $('unlock-key').value = typed;
  }
  bindHero();
  bindStart();
  if ($('go-settings')) $('go-settings').onclick = function () { showTab('settings'); };
  if ($('lock')) $('lock').onclick = function () { state.admin = null; state.adminUntil = 0; render(); };
  if ($('autostart')) bindAdminSwitches();
  $('foot').innerHTML = '<span>' + (state.tab === 'admin' && unlocked()
    ? 'brain-setup ' + esc(s.version) + ' · Kanal ' + esc(s.channel) + (s.manifest.serial ? ' · Stand ' + esc(s.manifest.serial) : '')
    : 'Brain-Agent') + ' · geprüft ' + esc(ago(s.checked_at)) + '</span>';
}

function showTab(tab) {
  state.tab = tab;
  if (tab === 'start') loadSessions();
  render();
  $('main').scrollTop = 0;
}

// ---- start: the harness and the own applications ----

function startView(s) {
  var cli = !!s.cli.installed, desktop = !!s.desktop.installed;
  var head = HEAD[s.overall] || HEAD.problem;
  var dot = s.overall === 'ok' ? 'dot-ok' : s.overall === 'update' || s.overall === 'busy' ? 'dot-warn' : 'dot-err';
  return '<div class="launch">' +
    '<button id="go-cli"' + (cli ? '' : ' disabled') + '><div class="big-i">' + icon('terminal') + '</div><div><div class="launch-title">Terminal Agent</div>' +
    '<div class="launch-sub">' + (cli ? 'Neue Sitzung im Terminal' : 'Noch nicht eingerichtet') + '</div></div></button>' +
    '<button class="main" id="go-desktop"' + (desktop ? '' : ' disabled') + '><div class="big-i">' + icon('window') + '</div><div><div class="launch-title">Desktop Agent</div>' +
    '<div class="launch-sub">' + (desktop ? 'Neue Sitzung in der Desktop-App' : 'Auf diesem Gerät nicht installiert') + '</div></div></button></div>' +
    '<div class="folder-bar"><span class="folder-label">Arbeitsverzeichnis</span><select id="work-dir">' + folderOptions() + '</select>' +
    '<button class="btn btn-sm" id="choose-dir">Anderer Ordner …</button></div>' +
    '<div class="section-title">Offene Sitzungen</div><div id="open-sessions">' + sessionsList() + '</div>' +
    '<div class="section-title">Spezialisierte Agenten <span>laufen im Hintergrund in Brain-Agent</span></div>' +
    '<div id="special-agents">' + agentsBlock() + '</div>' +
    '<div class="statusline"><span class="dot ' + dot + '">' + icon(s.overall === 'ok' ? 'check' : s.overall === 'update' ? 'download' : 'alert') + '</span>' +
    '<span><b>' + esc(s.overall === 'setup' ? head[1] : (s.headline || head[1])) + '</b> – ' + esc(userSub(s)) + '</span><a id="go-settings">Einzelheiten</a></div>';
}

// The folder a new session starts in: the home folder, the folders worked in lately, or
// one chosen in the system's dialog.
function shortPath(dir) {
  var home = state.home || '';
  if (!dir || dir === home) return 'Persönlicher Ordner';
  if (home && dir.indexOf(home) === 0) return '~' + dir.slice(home.length);
  return dir;
}
function folderOptions() {
  var dirs = (state.folders || []).slice();
  if (state.dir && dirs.indexOf(state.dir) < 0) dirs.unshift(state.dir);
  return '<option value="">Persönlicher Ordner</option>' + dirs.filter(function (d) { return d !== state.home; }).map(function (d) {
    return '<option value="' + esc(d) + '"' + (d === state.dir ? ' selected' : '') + '>' + esc(shortPath(d)) + '</option>';
  }).join('');
}
function sessionsList() {
  if (!state.sessions) return '<div class="muted sessions-empty"><span class="spinner small"></span> Suche offene Sitzungen …</div>';
  if (!state.sessions.length) return '<div class="muted sessions-empty">Keine offenen Sitzungen – oben eine neue starten.</div>';
  return '<div class="sessions">' + state.sessions.map(function (x) {
    var desk = x.kind === 'desktop';
    var title = desk ? 'Desktop Agent' : 'Terminal Agent' + (x.app ? ' <span class="muted">· ' + esc(x.app) + '</span>' : '');
    var sub = desk ? 'Die Desktop-App ist geöffnet' : (x.directory ? esc(shortPath(x.directory)) : 'Ordner unbekannt') + (x.chat ? ' · zuletzt „' + esc(x.chat) + '“' : '');
    return '<div class="session"><span class="session-i">' + icon(desk ? 'window' : 'terminal') + '</span><div class="session-text"><div>' + title + '</div>' +
      '<div class="session-sub">' + sub + '</div></div><button class="btn btn-sm" data-focus="' + esc(x.id) + '">Nach vorne</button></div>';
  }).join('') + '</div>';
}
function bindStart() {
  if (!$('go-cli')) return;
  $('go-cli').onclick = function () { startSession('cli'); };
  $('go-desktop').onclick = function () { startSession('desktop-new'); };
  $('work-dir').onchange = function (ev) { state.dir = ev.target.value; };
  $('choose-dir').onclick = function () {
    var b = $('choose-dir');
    b.disabled = true;
    choose('folder').then(function (dir) {
      if (dir) { state.dir = dir; $('work-dir').innerHTML = folderOptions(); }
    }).catch(function (e) { toast(e.message); }).then(function () { if ($('choose-dir')) $('choose-dir').disabled = false; });
  };
  bindSessions();
  bindAgents();
}
function bindSessions() {
  document.querySelectorAll('[data-focus]').forEach(function (b) {
    b.onclick = function () {
      api('POST', 'focus', { id: b.dataset.focus }).catch(function (e) { toast(e.message); loadSessions(); });
    };
  });
}
// The folder or file dialog: in the app window (macOS, Windows) its own, in front of the window;
// in a browser the service's. Resolves to the path, "" when cancelled.
function choose(kind) {
  if (window.brainChoose) return window.brainChoose(kind);
  return api('POST', kind === 'file' ? 'choosefile' : 'choose', {}).then(function (res) { return res.dir || res.file || ''; });
}
function startSession(what) {
  api('POST', 'open', { what: what, dir: state.dir }).then(function () {
    toast((what === 'cli' ? 'Terminal Agent' : 'Desktop Agent') + ' startet in ' + shortPath(state.dir) + ' …');
    setTimeout(loadSessions, 2500);
  }).catch(function (e) { toast(e.message); });
}
function loadSessions() {
  if (loadSessions.busy) return;
  loadSessions.busy = true;
  api('GET', 'sessions').then(function (res) {
    state.sessions = res.sessions || [];
    state.home = res.home || '';
    var before = JSON.stringify(state.folders || []);
    state.folders = res.folders || [];
    if ($('open-sessions')) { $('open-sessions').innerHTML = sessionsList(); bindSessions(); }
    if ($('work-dir') && before !== JSON.stringify(state.folders) && document.activeElement !== $('work-dir')) $('work-dir').innerHTML = folderOptions();
  }).catch(function () { /* the list stays as it was */ }).then(function () { loadSessions.busy = false; });
}

// ---- specialised agents: a form, then an ordinary opencode session in the background ----

function agentIcon(a, size) {
  var svg = a && a.icon && /^\s*<svg[\s>]/.test(a.icon) ? a.icon : '';
  return svg ? '<img class="agent-icon" style="width:' + size + 'px;height:' + size + 'px" alt="" src="data:image/svg+xml;charset=utf-8,' + encodeURIComponent(svg) + '">'
    : '<span class="agent-icon fallback" style="width:' + size + 'px;height:' + size + 'px">' + icon('apps') + '</span>';
}
function agentDef(id) { return (state.agents || []).filter(function (a) { return a.id === id; })[0]; }
function loadAgents() {
  return api('GET', 'agents').then(function (res) {
    state.agents = res.agents || [];
    state.categories = res.categories || [];
    state.runs = res.runs || [];
    state.agentsError = res.error || '';
    drawAgents();
  }).catch(function (e) { state.agents = []; state.agentsError = e.message; drawAgents(); });
}
// Redraws only what changed: run events touch the run list, so a search being typed keeps its focus.
function drawAgents(onlyRuns) {
  if (state.tab === 'history') { loadHistory(); return; }
  if (!$('special-agents')) return;
  if (onlyRuns && $('agent-runs')) $('agent-runs').innerHTML = runsBlock();
  else $('special-agents').innerHTML = agentsBlock();
  bindAgents();
}
function drawAgentList() {
  if ($('agent-list')) $('agent-list').innerHTML = agentList();
  document.querySelectorAll('[data-cat]').forEach(function (b) { b.classList.toggle('on', b.dataset.cat === state.agentCat); });
  bindAgents();
}
function agentsBlock() {
  if (state.agents === null) return '<div class="muted sessions-empty"><span class="spinner small"></span> Lade Agenten …</div>';
  var html = '';
  if (state.agentsError) html += '<div class="callout warn">' + icon('alert') + '<span>' + esc(state.agentsError) + '</span></div>';
  if (!state.agents.length) {
    html += '<div class="apps-empty"><div class="app-i">' + icon('apps') + '</div><div>Für dich sind noch keine spezialisierten Agenten freigegeben.</div></div>';
  } else {
    html += agentFilter() + '<div id="agent-list">' + agentList() + '</div>';
  }
  return html + '<div id="agent-runs">' + runsBlock() + '</div>';
}
// The categories in the router's order; agents without a known category go to "Weitere".
function agentGroups() {
  var known = {};
  var groups = (state.categories || []).slice().sort(function (x, y) { return (x.position || 0) - (y.position || 0); })
    .map(function (c) { known[c.id] = true; return { id: c.id, cat: c, list: state.agents.filter(function (a) { return a.category === c.id; }) }; });
  var rest = state.agents.filter(function (a) { return !known[a.category]; });
  if (rest.length) groups.push({ id: '_rest', cat: null, list: rest });
  return groups.filter(function (g) { return g.list.length; });
}
// Category chips and a search: with many agents the page would otherwise not end.
function agentFilter() {
  var groups = agentGroups();
  if (state.agentCat && !groups.some(function (g) { return g.id === state.agentCat; })) state.agentCat = '';
  // Shown as soon as the router names a category, even with only one: the filter is where the
  // agents are found once there are many.
  var chips = groups.some(function (g) { return g.cat; }) ? '<button class="chip' + (state.agentCat ? '' : ' on') + '" data-cat="">Alle <span>' + state.agents.length + '</span></button>' +
    groups.map(function (g) {
      return '<button class="chip' + (state.agentCat === g.id ? ' on' : '') + '" data-cat="' + esc(g.id) + '"><span class="agent-cat-dot" style="background:' +
        esc((g.cat && g.cat.color) || '#94a3b8') + '"></span>' + esc(g.cat ? g.cat.name : 'Weitere') + ' <span>' + g.list.length + '</span></button>';
    }).join('') : '';
  var search = state.agents.length > 6 ? '<input type="search" id="agent-search" placeholder="Agent suchen …" autocomplete="off" value="' + esc(state.agentQuery) + '">' : '';
  return chips || search ? '<div class="agent-filter">' + chips + search + '</div>' : '';
}
function agentList() {
  var q = (state.agentQuery || '').toLowerCase().trim();
  var groups = agentGroups().filter(function (g) { return !state.agentCat || g.id === state.agentCat; }).map(function (g) {
    return { id: g.id, cat: g.cat, list: g.list.filter(function (a) { return !q || (a.name + ' ' + (a.description || '')).toLowerCase().indexOf(q) >= 0; }) };
  }).filter(function (g) { return g.list.length; });
  if (!groups.length) return '<div class="muted sessions-empty">Kein Agent passt zum Filter.</div>';
  var many = groups.length > 1, html = '';
  groups.forEach(function (g) {
    if (many || g.cat) html += '<div class="agent-cat"><span class="agent-cat-dot" style="background:' + esc((g.cat && g.cat.color) || '#94a3b8') + '"></span>' +
      esc(g.cat ? g.cat.name : 'Weitere') + (g.cat && g.cat.description ? ' <span class="muted">– ' + esc(g.cat.description) + '</span>' : '') + '</div>';
    html += '<div class="agents">' + g.list.map(agentCard).join('') + '</div>';
  });
  return html;
}
// The start page: what still runs and the newest finished runs (the app sends at most five
// finished); everything else is in the history.
function runsBlock() {
  if (!state.runs || !state.runs.length) return '';
  return '<div class="section-title" style="margin-top:18px">Letzte Läufe <a class="link" id="go-history">Alle Läufe anzeigen ' + icon('chevron') + '</a></div>' +
    '<div class="sessions">' + state.runs.map(runRow).join('') + '</div>';
}
var WEEKDAYS = ['So', 'Mo', 'Di', 'Mi', 'Do', 'Fr', 'Sa'];
// A short German line for a cron of the router's editor (minute hour * * weekdays); others raw.
function cronText(cron) {
  var f = String(cron || '').trim().split(/\s+/);
  if (f.length !== 5 || !/^\d+$/.test(f[0]) || !/^\d+$/.test(f[1]) || f[2] !== '*' || f[3] !== '*') return cron;
  var time = ('0' + f[1]).slice(-2) + ':' + ('0' + f[0]).slice(-2);
  if (f[4] === '*') return 'täglich ' + time;
  var days = f[4].split(',').map(function (d) {
    var r = d.split('-');
    return r.length === 2 ? WEEKDAYS[+r[0] % 7] + '–' + WEEKDAYS[+r[1] % 7] : WEEKDAYS[+d % 7];
  });
  return days.join(', ') + ' ' + time;
}
function agentCard(a) {
  var run = a.run || {}, mode = run.mode || 'manual';
  var startable = mode === 'manual' || run.manual;
  var badges = (a.draft ? '<span class="badge b-warn">Test</span>' : '') +
    (mode === 'schedule' && run.schedule ? '<span class="badge">' + icon('refresh') + esc(cronText(run.schedule.cron)) + '</span>' : '') +
    (mode === 'event' && run.event ? '<span class="badge">' + icon('alert') + 'bei Ereignis</span>' : '');
  return '<button class="agent-card"' + (startable ? ' data-agent="' + esc(a.id) + '"' : ' disabled title="Läuft automatisch"') + '>' + agentIcon(a, 40) +
    '<div><div class="agent-name">' + esc(a.name) + (badges ? ' <span class="agent-badges">' + badges + '</span>' : '') + '</div>' +
    '<div class="agent-desc">' + esc(a.description || '') + '</div>' +
    (!startable ? '<div class="agent-desc"><i>Läuft automatisch</i></div>' : '') + '</div></button>';
}
function minutes(iso) {
  var m = Math.max(0, Math.round((Date.now() - Date.parse(iso)) / 60000));
  return m < 1 ? 'gerade gestartet' : 'seit ' + m + ' Min.';
}
function runRow(r) {
  var def = agentDef(r.agent), sub = '', actions = '';
  if (r.state === 'running') {
    sub = '<span class="spinner small"></span> läuft ' + minutes(r.started);
    actions = '<button class="btn btn-sm" data-run-stop="' + esc(r.id) + '">Abbrechen</button>';
  } else if (r.state === 'waiting') {
    var p = r.permission || {};
    sub = '<span class="text-warn">' + icon('alert') + ' Wartet auf Freigabe: ' + esc(p.action || '') + (p.resources && p.resources.length ? ' – ' + esc(p.resources.join(', ')) : '') + '</span>';
    actions = '<button class="btn btn-sm" data-run-perm="reject" data-id="' + esc(r.id) + '">Ablehnen</button><button class="btn btn-sm btn-primary" data-run-perm="once" data-id="' + esc(r.id) + '">Erlauben</button>';
  } else if (r.state === 'done') {
    sub = '<span class="text-ok">' + icon('check') + ' Fertig</span>' + (r.output ? ' · ' + esc(shortPath(r.output)) : '');
    if (r.output) actions = '<button class="btn btn-sm" data-run-open="folder" data-id="' + esc(r.id) + '">Im Ordner zeigen</button><button class="btn btn-sm btn-primary" data-run-open="file" data-id="' + esc(r.id) + '">Öffnen</button>';
  } else if (r.state === 'stopped') {
    sub = '<span class="muted">Abgebrochen</span>';
  } else {
    sub = '<span class="text-err">' + icon('x') + ' ' + esc(r.error || 'Fehlgeschlagen') + '</span>';
    actions = '<button class="btn btn-sm" data-run-open="folder" data-id="' + esc(r.id) + '">Ordner öffnen</button>';
  }
  var reply = r.text && (r.state === 'done' || r.state === 'failed') ? '<details class="run-reply"><summary>Antwort des Agenten</summary><div class="selectable">' + esc(r.text) + '</div></details>' : '';
  var how = r.trigger === 'schedule' ? ' <span class="badge">Zeitplan</span>' : r.trigger === 'event' ? ' <span class="badge">Ereignis</span>' : '';
  if (r.draft) how += ' <span class="badge b-warn">Test</span>';
  return '<div class="session run"><span class="run-i">' + agentIcon(def, 32) + '</span><div class="session-text"><div>' + esc(r.title || r.name) + how + '</div>' +
    '<div class="session-sub run-sub">' + sub + '</div>' + reply + '</div><div class="run-actions">' + actions + '</div></div>';
}
function bindAgents() {
  document.querySelectorAll('[data-cat]').forEach(function (b) {
    b.onclick = function () { state.agentCat = b.dataset.cat; store('agentCat', state.agentCat); drawAgentList(); };
  });
  if ($('agent-search')) $('agent-search').oninput = function (ev) { state.agentQuery = ev.target.value; drawAgentList(); };
  if ($('go-history')) $('go-history').onclick = function () { showTab('history'); };
  document.querySelectorAll('[data-agent]').forEach(function (b) { b.onclick = function () { agentForm(agentDef(b.dataset.agent)); }; });
  document.querySelectorAll('[data-run-stop]').forEach(function (b) {
    b.onclick = function () { api('POST', 'agents/stop', { id: b.dataset.runStop }).catch(function (e) { toast(e.message); }); };
  });
  document.querySelectorAll('[data-run-perm]').forEach(function (b) {
    b.onclick = function () { api('POST', 'agents/permission', { id: b.dataset.id, what: b.dataset.runPerm }).catch(function (e) { toast(e.message); }); };
  });
  document.querySelectorAll('[data-run-open]').forEach(function (b) {
    b.onclick = function () { api('POST', 'agents/open', { id: b.dataset.id, what: b.dataset.runOpen }).catch(function (e) { toast(e.message); }); };
  });
}
// ---- history: every run kept on this device, as a table; a row opens to the run as on the start page

function historyView() {
  var h = state.hist;
  var opt = function (v, label, cur) { return '<option value="' + esc(v) + '"' + (v === cur ? ' selected' : '') + '>' + esc(label) + '</option>'; };
  return '<div id="history"><div class="hist-head"><a class="link" id="hist-back">' + icon('back') + ' Start</a>' +
    '<div class="hist-title">Alle Läufe der spezialisierten Agenten</div></div>' +
    '<div class="hist-filter">' +
    '<label>Agent<select id="hf-agent"><option value="">Alle</option></select></label>' +
    '<label>Status<select id="hf-state">' + opt('', 'Alle', h.state) + opt('active', 'Läuft / wartet', h.state) + opt('done', 'Fertig', h.state) +
      opt('failed', 'Fehlgeschlagen', h.state) + opt('stopped', 'Abgebrochen', h.state) + '</select></label>' +
    '<label>Auslöser<select id="hf-trigger">' + opt('', 'Alle', h.trigger) + opt('manual', 'Von Hand', h.trigger) + opt('schedule', 'Zeitplan', h.trigger) +
      opt('event', 'Ereignis', h.trigger) + '</select></label>' +
    '<label>Von<input type="date" id="hf-from" value="' + esc(h.from) + '"></label>' +
    '<label>Bis<input type="date" id="hf-to" value="' + esc(h.to) + '"></label>' +
    '<label class="grow">Suche<input type="search" id="hf-q" placeholder="Titel, Antwort, Datei …" value="' + esc(h.q) + '" autocomplete="off"></label>' +
    '<button class="btn btn-sm" id="hf-reset">Zurücksetzen</button></div>' +
    '<div id="hist-table"><div class="muted sessions-empty"><span class="spinner small"></span> Lade Läufe …</div></div></div>';
}
function bindHistory() {
  $('hist-back').onclick = function () { showTab('start'); };
  var h = state.hist;
  [['hf-agent', 'agent'], ['hf-state', 'state'], ['hf-trigger', 'trigger'], ['hf-from', 'from'], ['hf-to', 'to'], ['hf-q', 'q']].forEach(function (x) {
    var el = $(x[0]);
    el.oninput = el.onchange = function () { h[x[1]] = el.value; drawHistory(); };
  });
  $('hf-reset').onclick = function () {
    state.hist = { agent: '', state: '', trigger: '', from: '', to: '', q: '', open: h.open };
    $('main').innerHTML = historyView();
    bindHistory();
    drawHistory();
  };
}
// Loaded when the page opens and on every change of a run; a run going on asks only every few seconds.
function loadHistory() {
  if (loadHistory.busy) { loadHistory.again = true; return; }
  loadHistory.busy = true;
  api('GET', 'agents/history').then(function (res) {
    state.history = res.runs || [];
    drawHistory();
  }).catch(function (e) { if ($('hist-table')) $('hist-table').innerHTML = '<div class="callout err">' + esc(e.message) + '</div>'; })
    .then(function () {
      setTimeout(function () {
        loadHistory.busy = false;
        if (loadHistory.again && state.tab === 'history') { loadHistory.again = false; loadHistory(); }
      }, 3000);
    });
}
function day(iso) { var d = new Date(iso); return d.getFullYear() + '-' + ('0' + (d.getMonth() + 1)).slice(-2) + '-' + ('0' + d.getDate()).slice(-2); }
function when(iso) {
  return new Date(iso).toLocaleString('de-DE', { day: '2-digit', month: '2-digit', year: 'numeric', hour: '2-digit', minute: '2-digit' });
}
function duration(r) {
  if (!r.finished || r.finished.indexOf('0001-') === 0) return r.state === 'running' || r.state === 'waiting' ? 'läuft' : '–';
  var s = Math.max(0, Math.round((Date.parse(r.finished) - Date.parse(r.started)) / 1000));
  return s < 60 ? s + ' s' : s < 3600 ? Math.round(s / 60) + ' Min.' : Math.floor(s / 3600) + ' Std. ' + Math.round((s % 3600) / 60) + ' Min.';
}
var STATES = { running: ['Läuft', 'b-info'], waiting: ['Wartet auf Freigabe', 'b-warn'], done: ['Fertig', 'b-ok'], failed: ['Fehlgeschlagen', 'b-err'], stopped: ['Abgebrochen', ''] };
var TRIGGERS = { schedule: 'Zeitplan', event: 'Ereignis' };
function drawHistory() {
  if (!$('hist-table') || !state.history) return;
  var h = state.hist, runs = state.history;
  // The agent list: every agent with a run here, also ones no longer released.
  var names = {};
  runs.forEach(function (r) { names[r.agent] = (agentDef(r.agent) || {}).name || r.name || r.agent; });
  var sel = $('hf-agent'), ids = Object.keys(names).sort(function (x, y) { return names[x].localeCompare(names[y], 'de'); });
  sel.innerHTML = '<option value="">Alle</option>' + ids.map(function (id) {
    return '<option value="' + esc(id) + '"' + (id === h.agent ? ' selected' : '') + '>' + esc(names[id]) + '</option>';
  }).join('');
  var q = h.q.toLowerCase().trim();
  var list = runs.filter(function (r) {
    if (h.agent && r.agent !== h.agent) return false;
    if (h.state === 'active' ? (r.state !== 'running' && r.state !== 'waiting') : (h.state && r.state !== h.state)) return false;
    if (h.trigger && (r.trigger || 'manual') !== h.trigger) return false;
    if (h.from && day(r.started) < h.from) return false;
    if (h.to && day(r.started) > h.to) return false;
    if (q && [r.title, r.name, r.text, r.output, r.error].join(' ').toLowerCase().indexOf(q) < 0) return false;
    return true;
  });
  if (!list.length) {
    $('hist-table').innerHTML = '<div class="muted sessions-empty">' + (runs.length ? 'Kein Lauf passt zum Filter.' : 'Noch keine Läufe auf diesem Gerät.') + '</div>';
    return;
  }
  $('hist-table').innerHTML = '<div class="hist-count muted">' + list.length + (list.length === runs.length ? ' Läufe' : ' von ' + runs.length + ' Läufen') + '</div>' +
    '<div class="sessions hist"><div class="hist-row hist-th"><span></span><span>Gestartet</span><span>Agent</span><span>Titel</span><span>Auslöser</span><span>Status</span><span>Dauer</span></div>' +
    list.map(function (r) {
      var st = STATES[r.state] || [r.state, ''], open = !!h.open[r.id];
      return '<div class="hist-item' + (open ? ' open' : '') + '"><button class="hist-row" data-hist="' + esc(r.id) + '"><span class="hist-caret">' + icon('chevron') + '</span>' +
        '<span>' + esc(when(r.started)) + '</span><span class="hist-agent">' + agentIcon(agentDef(r.agent), 20) + '<span>' + esc(names[r.agent]) + '</span></span>' +
        '<span class="hist-text">' + esc(r.title || r.name) + (r.draft ? ' <span class="badge b-warn">Test</span>' : '') + '</span>' +
        '<span>' + esc(TRIGGERS[r.trigger] || 'Von Hand') + '</span><span><span class="badge ' + st[1] + '">' + esc(st[0]) + '</span></span>' +
        '<span>' + esc(duration(r)) + '</span></button>' + (open ? '<div class="hist-detail">' + runRow(r) + '</div>' : '') + '</div>';
    }).join('') + '</div>';
  document.querySelectorAll('[data-hist]').forEach(function (b) {
    b.onclick = function () {
      if (h.open[b.dataset.hist]) delete h.open[b.dataset.hist]; else h.open[b.dataset.hist] = true;
      drawHistory();
    };
  });
  bindAgents();
}

// Running jobs show their minutes; the list redraws itself while one runs.
setInterval(function () {
  if (state.tab === 'start' && (state.runs || []).some(function (r) { return r.state === 'running'; }) && $('overlay').classList.contains('hidden')) drawAgents(true);
}, 30000);

function agentForm(a) {
  if (!a) return;
  var fields = (a.inputs || []).map(function (f) {
    var id = 'af-' + f.id, req = f.required ? ' <span class="text-err">*</span>' : ' <span class="muted">(optional)</span>';
    var value = f.default || '', control;
    if (f.type === 'select') {
      control = '<select id="' + id + '">' + (f.required ? '' : '<option value="">–</option>') + (f.options || []).map(function (o) {
        return '<option value="' + esc(o.value) + '"' + (o.value === value ? ' selected' : '') + '>' + esc(o.label) + '</option>';
      }).join('') + '</select>';
    } else if (f.type === 'textarea') {
      control = '<textarea id="' + id + '" rows="4" placeholder="' + esc(f.placeholder || '') + '">' + esc(value) + '</textarea>';
    } else if (f.type === 'folder' || f.type === 'file') {
      control = '<div class="input-wrap"><input type="text" id="' + id + '" value="' + esc(value) + '" placeholder="' + esc(f.placeholder || '') + '" spellcheck="false">' +
        '<button class="btn btn-sm" data-pick="' + esc(f.type) + '" data-for="' + id + '">Wählen …</button></div>';
    } else {
      control = '<input type="' + (f.type === 'date' ? 'date' : 'text') + '" id="' + id + '" value="' + esc(value) + '" placeholder="' + esc(f.placeholder || '') + '" autocomplete="off">';
    }
    return '<div class="field"><label for="' + id + '">' + esc(f.label) + req + '</label>' + control +
      '<div class="hint" id="' + id + '-hint">' + esc(f.hint || '') + '</div></div>';
  }).join('');
  sheet('<div class="sheet-head"><div class="sheet-title agent-head">' + agentIcon(a, 36) + '<span>' + esc(a.name) + '</span></div></div>' +
    '<div class="sheet-body"><p class="lead">' + esc(a.description || '') + '</p>' + fields +
    '<div class="callout err hidden" id="af-err"></div>' +
    '<p class="muted" style="font-size:12.5px;margin:4px 0 0">Läuft als Chat im Brain-Agent-Dienst dieses Geräts; er erscheint auch in Terminal Agent und Desktop Agent.</p></div>' +
    '<div class="sheet-foot"><div class="right"><button class="btn" id="af-cancel">Abbrechen</button><button class="btn btn-primary" id="af-go">Starten</button></div></div>');
  $('af-cancel').onclick = closeSheet;
  document.querySelectorAll('[data-pick]').forEach(function (b) {
    b.onclick = function () {
      b.disabled = true;
      choose(b.dataset.pick).then(function (v) {
        if (v) $(b.dataset.for).value = v;
      }).catch(function (e) { toast(e.message); }).then(function () { b.disabled = false; });
    };
  });
  var first = document.querySelector('#sheet input, #sheet textarea');
  if (first) first.focus();
  $('af-go').onclick = function () {
    var values = {}, missing = false;
    (a.inputs || []).forEach(function (f) {
      var el = $('af-' + f.id), v = (el.value || '').trim();
      el.classList.remove('bad');
      if (f.required && !v) { el.classList.add('bad'); $('af-' + f.id + '-hint').textContent = 'Bitte angeben.'; missing = true; }
      values[f.id] = v;
    });
    if (missing) return;
    var go = $('af-go');
    go.disabled = true;
    go.innerHTML = '<span class="spinner small"></span> Startet …';
    api('POST', 'agents/run', { id: a.id, values: values }).then(function (run) {
      closeSheet();
      toast(a.name + ' läuft – das Ergebnis erscheint unter „Letzte Läufe“.');
      state.runs = [run].concat((state.runs || []).filter(function (r) { return r.id !== run.id; }));
      drawAgents(true);
    }).catch(function (e) {
      $('af-err').textContent = e.message;
      $('af-err').classList.remove('hidden');
      go.disabled = false;
      go.textContent = 'Starten';
    });
  };
}

// The state in words for users: what it means for them, not how it is made.
function userSub(s) {
  var a = s.agent;
  switch (s.overall) {
    case 'ok': return 'Brain-Agent ist bereit.';
    case 'update':
      if (a && s.agent_running && a.state === 'updating') return 'Die neue Version wird gerade eingespielt.';
      if (a && s.agent_running && a.state === 'forced') return 'Die neue Version wird gleich eingespielt – bitte laufende Arbeiten beenden.';
      return s.agent_running && s.auto_update ? 'Sie wird von selbst eingespielt, sobald 5 Minuten lang kein Chat lief.' : 'Die IT spielt sie ein.';
    case 'setup': return 'Die Einrichtung erfolgt im Admin-Bereich.';
    case 'busy': return 'Ein Vorgang läuft.';
  }
  return 'Einzelheiten unter „Einstellungen“; bleibt es so, bitte an die IT wenden.';
}

// ---- settings: is all set up, and the costs ----

function settingsView(s) {
  var head = HEAD[s.overall] || HEAD.problem;
  return '<div class="grid"><section class="card span2 hero state-' + esc(s.overall) + '"><div class="hero-icon">' + icon(head[0]) + '</div>' +
    '<div class="hero-text"><div class="hero-title">' + esc(s.overall === 'setup' ? head[1] : (s.headline || head[1])) + '</div>' +
    '<div class="hero-sub">' + esc(userSub(s)) + '</div></div></section>' +
    '<section class="card span2"><h2>Ist alles richtig eingerichtet?</h2><ul class="checks simple-checks">' + userChecks(s).map(function (c) {
      return '<li><span class="dot ' + (c[0] === true ? 'dot-ok' : c[0] === 'warn' ? 'dot-warn' : 'dot-err') + '">' +
        icon(c[0] === true ? 'check' : c[0] === 'warn' ? 'alert' : 'x') + '</span><span>' + esc(c[1]) + (c[2] ? '<div class="sub">' + esc(c[2]) + '</div>' : '') + '</span></li>';
    }).join('') + '</ul></section>' + costsCard(s) + '</div>';
}

// [ok (true | 'warn' | false), text, detail]
function userChecks(s) {
  var list = [];
  if (!s.cli.installed) list.push([false, 'Brain-Agent ist nicht installiert', 'Die Einrichtung erfolgt im Admin-Bereich.']);
  else list.push([true, 'Brain-Agent ist installiert', s.desktop.installed ? 'Desktop-App und Terminal' : 'Terminal']);
  if (s.user) list.push([true, 'Angemeldet als ' + s.user.display_name, s.user.teams && s.user.teams.length ? 'Team ' + s.user.teams.join(', ') : '']);
  var missing = (s.credentials || []).filter(function (c) { return !c.present; });
  if (missing.length) list.push([false, 'Zugangsdaten fehlen', missing.map(function (c) { return c.label; }).join(', ')]);
  (s.checks || []).forEach(function (c) {
    var i = c.text.indexOf(': ');
    var name = i > 0 ? c.text.slice(0, i) : c.text, detail = i > 0 ? c.text.slice(i + 2).replace(/\s*\([^)]*\)\s*$/, '') : '';
    list.push([c.ok, name, detail]);
  });
  if (s.cli.installed) {
    list.push([s.service.running, s.service.running ? 'Brain-Agent-Dienst läuft' : 'Der Brain-Agent-Dienst antwortet nicht',
      s.service.running && s.service.sessions ? s.service.sessions + ' laufende Sitzung(en)' : '']);
    var bad = (s.plugins || []).filter(function (p) { return p.status && p.status !== 'active'; });
    if (bad.length) list.push([false, 'Erweiterungen nicht geladen', bad.map(function (p) { return p.name; }).join(', ')]);
  }
  if (s.config.exists && !s.config.valid) list.push([false, 'Die Konfiguration ist fehlerhaft', 'Bitte an die IT wenden.']);
  if (s.other_cli) list.push([false, 'Eine zweite Installation stört', 'Bitte an die IT wenden.']);
  if (s.failed) list.push([false, 'Das letzte Update ist gescheitert', 'Es wurde zurückgenommen; die IT kümmert sich.']);
  else if ((s.deviations || []).length) list.push(['warn', 'Neue Version da', userSub(Object.assign({}, s, { overall: 'update' }))]);
  else if (s.cli.installed && !s.manifest.error) list.push([true, 'Aktuelle Version', s.manifest.serial ? 'Stand ' + s.manifest.serial : '']);
  if (s.manifest.error) list.push(['warn', 'Der zentrale Stand ist nicht erreichbar', 'Neue Versionen werden erst danach erkannt.']);
  if (s.cli.installed) list.push([s.agent_running ? true : 'warn', s.agent_running ? (s.auto_update ? 'Updates kommen von selbst' : 'Neue Versionen werden gemeldet') : 'Der Update-Dienst läuft nicht', '']);
  return list;
}

// ---- admin: behind the key ----

function lockView() {
  return '<div class="card lockcard"><div class="hero-icon">' + icon('lock') + '</div>' +
    '<div class="hero-title" style="font-size:17px">Admin-Bereich</div>' +
    '<p class="lead" style="margin-top:6px">Einrichten, Zugangsdaten, Versionen, Prüfungen und Updates – nur mit dem Admin-Schlüssel. Er wird nicht gespeichert.</p>' +
    '<div class="field"><input type="password" id="unlock-key" autocomplete="off" placeholder="xxxx-xxxx-…"></div>' +
    '<div class="callout err hidden" id="unlock-err"></div>' +
    '<button class="btn btn-primary" id="unlock-ok" style="width:100%;justify-content:center">' + icon('unlock') + 'Entsperren</button></div>';
}

function bindLock() {
  var input = $('unlock-key');
  input.focus();
  var submit = function () {
    var key = input.value.trim();
    if (!key) return;
    $('unlock-ok').disabled = true;
    api('POST', 'admin', { key: key }).then(function () {
      state.admin = key;
      state.adminUntil = Date.now() + 15 * 60 * 1000;
      render();
    }).catch(function (e) {
      $('unlock-err').textContent = e.message;
      $('unlock-err').classList.remove('hidden');
      $('unlock-ok').disabled = false;
      input.select();
    });
  };
  $('unlock-ok').onclick = submit;
  input.onkeydown = function (ev) { if (ev.key === 'Enter') submit(); };
}

function adminView(s) {
  var left = Math.max(1, Math.ceil((state.adminUntil - Date.now()) / 60000));
  return '<div class="admin-bar"><span>' + icon('unlock') + 'Entsperrt – noch ' + left + ' Min.</span>' +
    '<button class="btn btn-sm" id="lock">' + icon('lock') + 'Sperren</button></div>' +
    '<div class="grid">' + heroCard(s) + accountCard(s) + versionsCard(s) + servicesCard(s) + deviceCard(s) + '</div>';
}

function deviceCard(s) {
  return '<section class="card span2"><h2>Einstellungen des Geräts</h2>' +
    '<label class="check-line"><input type="checkbox" id="autostart"' + (s.autostart ? ' checked' : '') + '><span>Beim Anmelden starten' +
    '<div class="hint">Das Brain-Agent-Symbol startet mit der Anmeldung (Menüleiste bzw. Infobereich).</div></span></label>' +
    '<label class="check-line"><input type="checkbox" id="autoupdate"' + (s.auto_update ? ' checked' : '') + '><span>Updates selbst einspielen' +
    '<div class="hint">Neue Stände werden eingespielt, sobald 5 Minuten lang kein Chat lief; sonst nur gemeldet.</div></span></label>' +
    '<div class="tools"><button class="btn btn-sm" id="open-config">opencode.json</button><button class="btn btn-sm" id="open-folder">Konfigurationsordner</button>' +
    '<button class="btn btn-sm" id="open-log">Protokoll</button></div></section>';
}

function bindAdminSwitches() {
  $('autostart').onchange = function (ev) {
    var on = ev.target.checked;
    ev.target.checked = !on;
    withAdmin(function () {
      api('POST', 'autostart', { on: on }, true).then(function () {
        closeSheet();
        $('autostart').checked = on;
        toast(on ? 'Das Symbol startet bei der Anmeldung.' : 'Das Symbol startet nicht mehr bei der Anmeldung.');
      }).catch(function (e) { toast(e.message); });
    });
  };
  $('autoupdate').onchange = function (ev) {
    var on = ev.target.checked;
    ev.target.checked = !on;
    withAdmin(function () {
      api('POST', 'autoupdate', { on: on }, true).then(function () {
        closeSheet();
        $('autoupdate').checked = on;
        toast(on ? 'Neue Stände werden von selbst eingespielt.' : 'Neue Stände werden nur noch gemeldet.');
      }).catch(function (e) { toast(e.message); });
    });
  };
  $('open-config').onclick = function () { open('config'); };
  $('open-folder').onclick = function () { open('folder'); };
  $('open-log').onclick = function () { open('log'); };
}

function heroCard(s) {
  var head = HEAD[s.overall] || HEAD.problem;
  var items = [];
  problemsOf(s).forEach(function (p) { items.push('<li class="text-err">' + icon('x') + esc(p) + '</li>'); });
  (s.deviations || []).forEach(function (d) { items.push('<li class="text-warn">' + icon('download') + esc(d) + '</li>'); });
  var actions = '<button class="btn" data-act="check">' + icon('refresh') + 'Prüfen</button>' +
    '<button class="btn" data-act="doctor">' + icon('stetho') + 'Doctor</button>';
  if (s.overall === 'setup') actions += '<button class="btn btn-primary" data-act="setup">' + icon('wrench') + 'Einrichten</button>';
  else if (s.overall === 'problem') actions += '<button class="btn btn-primary" data-act="fix">' + icon('wrench') + 'Beheben</button>';
  else if (s.overall === 'update') actions += '<button class="btn btn-primary" data-act="update">' + icon('download') + 'Aktualisieren</button>';
  else actions += '<button class="btn" data-act="update">' + icon('download') + 'Aktualisieren</button>';
  var agent = agentLine(s);
  var sub = s.overall === 'ok' ? 'opencode, Desktop-App, Plugins und Konfiguration entsprechen dem Stand ' + (s.manifest.serial || '') + '.'
    : s.overall === 'update' ? (agent ? '' : 'Der zentrale Stand ist neuer als dieses Gerät. „Aktualisieren“ spielt ihn ein (Admin-Schlüssel).')
    : s.overall === 'setup' ? 'Der Assistent fragt die Zugangsdaten ab und installiert alles Nötige.'
    : 'Der Assistent „Beheben“ schlägt die passenden Schritte vor.';
  return '<section class="card span2 hero state-' + esc(s.overall) + '"><div class="hero-icon">' + icon(head[0]) + '</div>' +
    '<div class="hero-text"><div class="hero-title">' + esc(s.headline || head[1]) + '</div>' +
    (sub ? '<div class="hero-sub">' + esc(sub) + '</div>' : '') + (agent ? '<div class="hero-sub agent-line">' + agent + '</div>' : '') +
    (items.length ? '<ul class="hero-list">' + items.slice(0, 6).join('') + '</ul>' : '') + '</div>' +
    '<div class="hero-actions">' + actions + '</div></section>';
}

// What the update service says, for the head card ('' when there is nothing to say).
function agentLine(s) {
  var a = s.agent;
  if (!s.cli.installed) return '';
  if (!a || !s.agent_running) return icon('alert') + 'Der Update-Dienst läuft nicht' + (s.agent_installed ? ' – das Symbol startet ihn neu.' : ' – „Aktualisieren“ richtet ihn ein.');
  if (a.state === 'current' || a.state === 'starting') return '';
  var text = esc(a.text);
  if (a.state === 'updating') text = '<span class="spinner small"></span> ' + text;
  if (a.state === 'forced' && a.forced && a.forced.message) text += ' <span class="muted">„' + esc(a.forced.message) + '“</span>';
  return text;
}

function problemsOf(s) {
  var list = [];
  if (s.failed) list.push('Update auf Stand ' + s.failed.serial + ' gescheitert und zurückgenommen' + (s.failed.reason ? ': ' + s.failed.reason : '') + ' – es wird nicht von selbst wiederholt; „Aktualisieren“ versucht es erneut.');
  if (s.manifest.error) list.push('Zentraler Stand nicht erreichbar: ' + s.manifest.error);
  if (s.config.exists && !s.config.valid) list.push('opencode.json ist kein gültiges JSON (' + s.config.error + ')');
  if (s.cli.installed && !s.service.running) list.push('Der opencode-Dienst antwortet nicht');
  if (s.other_cli) list.push('Im Suchpfad steht ein anderes opencode zuerst: ' + s.other_cli.path + (s.other_cli.package ? ' (npm-Paket ' + s.other_cli.package + ')' : ''));
  (s.plugins || []).forEach(function (p) {
    if (p.status && p.status !== 'active') list.push('Plugin ' + p.name + ' ' + p.tag + ': ' + (p.error || (p.status === 'missing' ? 'nicht geladen' : p.status)));
  });
  (s.checks || []).forEach(function (c) { if (!c.ok) list.push(c.text); });
  (s.credentials || []).forEach(function (c) { if (!c.present) list.push(c.label + ' fehlt'); });
  (s.problems || []).forEach(function (p) { if (list.indexOf(p) < 0) list.push(p); });
  return list;
}

function bindHero() {
  document.querySelectorAll('[data-act]').forEach(function (b) {
    b.onclick = function () {
      var act = b.dataset.act;
      if (act === 'check' || act === 'doctor') lookDialog(act);
      else if (act === 'update') updateDialog();
      else if (act === 'setup') setupWizard();
      else if (act === 'fix') fixWizard();
      else if (act === 'credentials') credentialsWizard();
    };
  });
}

function costsCard(s) {
  var body;
  if (s.costs && s.costs.periods) {
    var p = s.costs.periods;
    var tile = function (label, x) {
      x = x || {};
      return '<div class="tile"><div class="tile-label">' + label + '</div><div class="tile-value">' + money(x.cost_usd) + '</div>' +
        '<div class="tile-sub">' + num.format(x.requests || 0) + ' Anfragen · ' + tokens((x.input_tokens || 0) + (x.output_tokens || 0)) + ' Tokens</div></div>';
    };
    body = '<div class="tiles">' + tile('Heute', p.today) + tile('Diese Woche', p.week) + tile('Letzte 7 Tage', p.last_7_days) +
      tile('Letzte 30 Tage', p.last_30_days) + '</div>' +
      '<div class="note">Wie vom LLM-Router für den API-Schlüssel' + (s.costs.key && s.costs.key.Name ? ' „' + esc(s.costs.key.Name) + '“' : '') +
      ' gemeldet' + (s.costs.complete ? '' : ' (der Router hält weniger als 30 Tage vor)') + '.</div>';
  } else {
    body = '<div class="muted">' + (s.costs_error ? 'Kosten nicht abrufbar: ' + esc(s.costs_error) : 'Noch keine Kostenangaben.') + '</div>';
  }
  return '<section class="card span2"><h2>Kosten</h2>' + body + '</section>';
}

function accountCard(s) {
  var rows = [];
  if (s.user) {
    rows.push(['Nutzer', esc(s.user.display_name) + (s.user.display_name !== s.user.name ? ' <span class="muted">(' + esc(s.user.name) + ')</span>' : '')]);
    if (s.user.teams && s.user.teams.length) rows.push(['Teams', esc(s.user.teams.join(', '))]);
  }
  (s.credentials || []).forEach(function (c) {
    var value = !c.present ? '<span class="badge b-err">fehlt</span>'
      : c.secret ? '<span class="badge b-ok">' + icon('lock') + 'hinterlegt</span>'
      : '<span class="mono selectable" title="' + esc(c.value) + '">' + esc(c.value) + '</span>';
    rows.push([esc(c.label), value]);
  });
  return '<section class="card"><h2>Konto und Zugangsdaten <button class="btn btn-sm" data-act="credentials">' + icon('key') + 'Ändern</button></h2>' +
    '<div class="rows">' + rows.map(function (r) {
      return '<div class="row"><span class="row-label">' + r[0] + '</span><span class="row-value">' + r[1] + '</span></div>';
    }).join('') + '</div></section>';
}

function versionBadge(c) {
  if (!c.installed) return '<span class="badge b-err">nicht installiert</span>' + (c.wanted ? ' <span class="muted">→ ' + esc(c.wanted) + '</span>' : '');
  var ok = !c.wanted || (c.policy === 'minimum' ? cmpVersion(c.installed, c.wanted) >= 0 : c.installed === c.wanted);
  return '<span class="mono">' + esc(c.installed) + '</span> ' + (ok ? '<span class="badge b-ok">' + icon('check') + 'aktuell</span>'
    : '<span class="badge b-warn">→ ' + esc(c.wanted) + '</span>');
}
function cmpVersion(a, b) {
  var x = String(a).split('.').map(Number), y = String(b).split('.').map(Number);
  for (var i = 0; i < 3; i++) { if ((x[i] || 0) !== (y[i] || 0)) return (x[i] || 0) - (y[i] || 0); }
  return 0;
}

function versionsCard(s) {
  var rows = [['opencode CLI', versionBadge(s.cli)], ['Desktop-App', s.desktop.wanted || s.desktop.installed ? versionBadge(s.desktop) : '<span class="muted">nicht vorgesehen</span>'],
    ['brain-setup', versionBadge(s.setup)]];
  (s.plugins || []).forEach(function (p) {
    var badge = p.status === 'active' ? '<span class="badge b-ok">' + icon('check') + 'geladen</span>'
      : !p.status ? '<span class="badge">unbekannt</span>'
      : '<span class="badge b-err" title="' + esc(p.error) + '">' + (p.status === 'missing' ? 'nicht geladen' : esc(p.status)) + '</span>';
    rows.push(['Plugin ' + esc(p.name), '<span class="mono">' + esc(p.tag) + '</span> ' + badge]);
  });
  return '<section class="card"><h2>Versionen</h2><div class="rows">' + rows.map(function (r) {
    return '<div class="row"><span class="row-label">' + r[0] + '</span><span class="row-value">' + r[1] + '</span></div>';
  }).join('') + '</div></section>';
}

function servicesCard(s) {
  var items = [];
  var add = function (ok, text, warn) {
    items.push('<li><span class="dot ' + (ok ? 'dot-ok' : warn ? 'dot-warn' : 'dot-err') + '">' + icon(ok ? 'check' : warn ? 'alert' : 'x') + '</span><span>' + esc(text) + '</span></li>');
  };
  if (s.cli.installed) add(s.service.running, s.service.running ? 'opencode-Dienst läuft' + (s.service.sessions ? ', ' + s.service.sessions + ' laufende Sitzung(en)' : '') : 'opencode-Dienst antwortet nicht');
  add(s.config.exists && s.config.valid, !s.config.exists ? 'opencode.json fehlt' : s.config.valid ? 'opencode.json ist gültig' : 'opencode.json: ' + s.config.error);
  (s.checks || []).forEach(function (c) { add(c.ok, c.text); });
  if (s.desktop.installed) add(true, 'Desktop-App ' + (s.desktop.running ? 'ist geöffnet' : 'ist geschlossen'));
  if (s.cli.installed) add(s.agent_running, s.agent_running ? 'Update-Dienst läuft' + (s.auto_update ? ' und spielt neue Stände selbst ein' : ' und meldet neue Stände') : 'Update-Dienst läuft nicht', !s.agent_running && s.agent_installed);
  if (!s.installed) add(false, 'brain-setup ist nicht an seinem Platz eingerichtet', true);
  return '<section class="card span2"><h2>Dienste und Prüfungen</h2><ul class="checks">' + items.join('') + '</ul></section>';
}

function open(what) {
  api('POST', 'open', { what: what }).catch(function (e) { toast(e.message); });
}

// ---- sheets ---------------------------------------------------------------------------------

function sheet(html, wide) {
  var o = $('overlay'), s = $('sheet');
  s.className = 'sheet' + (wide ? ' wide' : '');
  s.innerHTML = html;
  o.classList.remove('hidden');
  return s;
}
function closeSheet() {
  $('overlay').classList.add('hidden');
  $('overlay').classList.remove('open-op');
  opLog = null;
  render();
}

// The admin key: asked once, then kept in memory for fifteen minutes.
function withAdmin(then, cancel) {
  if (state.admin && Date.now() < state.adminUntil) { then(); return; }
  var s = sheet('<div class="sheet-head"><div class="sheet-title">' + icon('lock') + ' Admin-Schlüssel</div></div>' +
    '<div class="sheet-body"><p class="lead">Änderungen an diesem Gerät brauchen den Admin-Schlüssel.</p>' +
    '<div class="field"><input type="password" id="admin-key" autocomplete="off" placeholder="xxxx-xxxx-…"></div>' +
    '<div class="callout err hidden" id="admin-err"></div></div>' +
    '<div class="sheet-foot"><div class="right"><button class="btn" id="admin-cancel">Abbrechen</button>' +
    '<button class="btn btn-primary" id="admin-ok">Entsperren</button></div></div>');
  var input = $('admin-key');
  input.focus();
  var submit = function () {
    var key = input.value.trim();
    if (!key) return;
    $('admin-ok').disabled = true;
    $('admin-ok').innerHTML = '<span class="spinner small"></span> Prüfe …';
    api('POST', 'admin', { key: key }).then(function () {
      state.admin = key;
      state.adminUntil = Date.now() + 15 * 60 * 1000;
      then();
    }).catch(function (e) {
      $('admin-err').textContent = e.message;
      $('admin-err').classList.remove('hidden');
      $('admin-ok').disabled = false;
      $('admin-ok').textContent = 'Entsperren';
      input.select();
    });
  };
  $('admin-ok').onclick = submit;
  input.onkeydown = function (ev) { if (ev.key === 'Enter') submit(); };
  $('admin-cancel').onclick = function () { if (cancel) cancel(); else closeSheet(); };
  return s;
}

// Check and doctor: a look, no change.
function lookDialog(kind) {
  var title = kind === 'check' ? 'Prüfen' : 'Doctor';
  var lead = kind === 'check' ? 'Vergleicht das Gerät mit dem zentralen Stand. Es wird nichts geändert.'
    : 'Prüft Installation, Konfiguration, Zugangsdaten, Dienst, LLM-Router und PII-Dienst. Es wird nichts geändert.';
  sheet('<div class="sheet-head"><div class="sheet-title">' + title + '</div></div><div class="sheet-body"><p class="lead">' + lead + '</p>' +
    '<div class="log" id="look-log"><span class="spinner small"></span></div><div id="look-result"></div></div>' +
    '<div class="sheet-foot"><div class="right"><button class="btn btn-primary" id="look-close">Schließen</button></div></div>', true);
  $('overlay').classList.add('open-op');
  $('look-close').onclick = closeSheet;
  runOp({ op: kind }, false, $('look-log')).then(function (op) {
    var text = op.code === 0 ? ['ok', 'check', 'In Ordnung.'] : op.code === 2 ? ['warn', 'download', 'Das Gerät weicht vom zentralen Stand ab.'] : ['err', 'alert', 'Es gibt Probleme.'];
    $('look-result').innerHTML = '<div class="callout ' + text[0] + '" style="margin-top:12px">' + icon(text[1]) + '<span>' + text[2] + '</span></div>';
  }).catch(function (e) { $('look-log').textContent = e.message; });
}

// A change with its log, after the admin key.
function progressSheet(title, lead) {
  sheet('<div class="sheet-head"><div class="sheet-title">' + esc(title) + '</div></div><div class="sheet-body">' +
    (lead ? '<p class="lead">' + lead + '</p>' : '') + '<div class="log" id="op-log"></div><div id="op-result"></div></div>' +
    '<div class="sheet-foot"><div class="right"><button class="btn btn-primary" id="op-close" disabled><span class="spinner small"></span> Läuft …</button></div></div>', true);
  $('overlay').classList.add('open-op');
  return $('op-log');
}
function progressDone(op, okText) {
  var ok = op.code === 0, deferred = op.code === 3;
  $('op-result').innerHTML = '<div class="callout ' + (ok ? 'ok' : deferred ? 'warn' : 'err') + '" style="margin-top:12px">' +
    icon(ok ? 'check' : 'alert') + '<span>' + (ok ? okText : deferred ? 'Nicht alles wurde eingespielt, weil gerade eine Sitzung läuft. Später erneut oder mit „Trotz laufender Sitzung“.' :
      'Es gab Fehler – Einzelheiten stehen oben.') + '</span></div>';
  var close = $('op-close');
  close.disabled = false;
  close.textContent = 'Schließen';
  close.onclick = closeSheet;
}

function updateDialog() {
  withAdmin(function () {
    var s = state.status, busy = s.service && s.service.sessions > 0;
    var list = (s.deviations || []).map(function (d) { return '<li>' + esc(d) + '</li>'; }).join('');
    sheet('<div class="sheet-head"><div class="sheet-title">Aktualisieren</div></div><div class="sheet-body">' +
      '<p class="lead">Bringt opencode CLI, Desktop-App, Plugins und Konfiguration auf den zentralen Stand. Eigene Einstellungen in der opencode.json bleiben erhalten; vorher wird eine Sicherung angelegt.</p>' +
      (list ? '<ul>' + list + '</ul>' : '<div class="callout ok">' + icon('check') + '<span>Nach dem letzten Prüfen ist nichts zu tun; das Update prüft trotzdem alles erneut.</span></div>') +
      (busy ? '<div class="callout warn">' + icon('alert') + '<span>Es läuft gerade ein Chat. Ein Update startet opencode neu; eine laufende Antwort bricht ab. ' +
        (s.agent_running && s.auto_update ? 'Ohne Eingriff spielt der Update-Dienst es von selbst ein, sobald 5 Minuten lang kein Chat lief.' : 'Am besten nach dem Chat aktualisieren.') + '</span></div>' +
        '<label class="check-line"><input type="checkbox" id="upd-force"><span>Trotz laufender Sitzung jetzt einspielen<div class="hint">Der Dienst startet neu; eine laufende Antwort bricht ab.</div></span></label>' : '') +
      '</div><div class="sheet-foot"><div class="right"><button class="btn" id="upd-cancel">Abbrechen</button><button class="btn btn-primary" id="upd-go">' + icon('download') + 'Aktualisieren</button></div></div>');
    $('upd-cancel').onclick = closeSheet;
    $('upd-go').onclick = function () {
      var force = $('upd-force') && $('upd-force').checked;
      var log = progressSheet('Aktualisieren');
      runOp({ op: 'update', force: force }, true, log).then(function (op) { progressDone(op, 'Das Gerät ist auf dem aktuellen Stand.'); })
        .catch(function (e) { log.textContent = e.message; progressDone({ code: 1 }); });
    };
  });
}

// ---- wizards --------------------------------------------------------------------------------

function wizard(title, steps) {
  var index = 0, ctx = {};
  function show() {
    var step = steps[index];
    var bars = steps.map(function (_, i) { return '<div class="step' + (i <= index ? ' done' : '') + '"></div>'; }).join('');
    sheet('<div class="sheet-head"><div class="sheet-title">' + esc(title) + '</div><div class="steps">' + bars + '</div>' +
      '<div class="step-label">Schritt ' + (index + 1) + ' von ' + steps.length + ': ' + esc(step.title) + '</div></div>' +
      '<div class="sheet-body" id="wz-body"></div><div class="sheet-foot"><button class="btn btn-ghost" id="wz-cancel">Abbrechen</button>' +
      '<div class="right"><button class="btn" id="wz-back">Zurück</button><button class="btn btn-primary" id="wz-next">Weiter</button></div></div>', true);
    var nav = { next: $('wz-next'), back: $('wz-back'), cancel: $('wz-cancel') };
    nav.back.classList.toggle('hidden', index === 0 || !!step.noBack);
    nav.cancel.onclick = closeSheet;
    nav.back.onclick = function () { index--; show(); };
    nav.next.onclick = function () {
      Promise.resolve(step.leave ? step.leave(ctx, nav) : true).then(function (ok) {
        if (ok === false) return;
        if (index === steps.length - 1) { closeSheet(); return; }
        index++;
        show();
      });
    };
    step.enter($('wz-body'), ctx, nav);
  }
  show();
}

function adminStep() {
  return {
    title: 'Admin-Schlüssel',
    enter: function (body, ctx, nav) {
      if (state.admin && Date.now() < state.adminUntil) {
        body.innerHTML = '<div class="callout ok">' + icon('check') + '<span>Entsperrt – der Admin-Schlüssel wurde bereits eingegeben.</span></div>';
        return;
      }
      body.innerHTML = '<p class="lead">Einrichten und Ändern braucht den Admin-Schlüssel. Er wird nicht gespeichert.</p>' +
        '<div class="field"><label for="wz-admin">Admin-Schlüssel</label><input type="password" id="wz-admin" autocomplete="off" placeholder="xxxx-xxxx-…"></div>' +
        '<div class="callout err hidden" id="wz-admin-err"></div>';
      var input = $('wz-admin');
      input.focus();
      input.onkeydown = function (ev) { if (ev.key === 'Enter') nav.next.click(); };
    },
    leave: function () {
      if (state.admin && Date.now() < state.adminUntil) return true;
      var key = ($('wz-admin').value || '').trim();
      if (!key) return false;
      $('wz-next').disabled = true;
      return api('POST', 'admin', { key: key }).then(function () {
        state.admin = key;
        state.adminUntil = Date.now() + 15 * 60 * 1000;
        return true;
      }).catch(function (e) {
        $('wz-next').disabled = false;
        $('wz-admin-err').textContent = e.message;
        $('wz-admin-err').classList.remove('hidden');
        return false;
      });
    },
  };
}

// The form for the access data; empty fields keep what is there.
function credentialsStep(required) {
  return {
    title: 'Zugangsdaten',
    enter: function (body, ctx) {
      var creds = state.status.credentials || [];
      ctx.values = ctx.values || {};
      body.innerHTML = '<p class="lead">Diese Angaben gehören nur zu diesem Gerät bzw. Nutzer. Sie bleiben im Konfigurationsordner von opencode und werden nirgends zentral abgelegt.</p>' +
        creds.map(function (c) {
          var hint = c.present ? (c.secret ? 'Hinterlegt – leer lassen, um den vorhandenen Schlüssel zu behalten.' : 'Leer lassen, um ' + c.value + ' zu behalten.') : '';
          return '<div class="field"><label for="cr-' + esc(c.file) + '">' + esc(c.label) + '</label><div class="input-wrap">' +
            '<input type="' + (c.secret ? 'password' : 'text') + '" id="cr-' + esc(c.file) + '" data-file="' + esc(c.file) + '" autocomplete="off" spellcheck="false" ' +
            'placeholder="' + esc(c.present ? (c.secret ? '••••••••' : c.value) : (c.example || '')) + '" value="' + esc(ctx.values[c.file] || '') + '">' +
            (c.secret ? '<button class="btn btn-sm" data-eye="' + esc(c.file) + '" title="Anzeigen">' + icon('eye') + '</button>' : '') + '</div>' +
            '<div class="hint" id="hint-' + esc(c.file) + '">' + esc(hint) + '</div></div>';
        }).join('') +
        '<button class="btn" id="cr-test">' + icon('refresh') + 'Verbindung prüfen</button><div id="cr-result" style="margin-top:12px"></div>';
      body.querySelectorAll('[data-eye]').forEach(function (b) {
        b.onclick = function () { var i = $('cr-' + b.dataset.eye); i.type = i.type === 'password' ? 'text' : 'password'; };
      });
      body.querySelectorAll('input[data-file]').forEach(function (i) {
        i.oninput = function () { ctx.values[i.dataset.file] = i.value.trim(); ctx.tested = false; };
      });
      $('cr-test').onclick = function () { testCredentials(ctx); };
      var first = body.querySelector('input'); if (first) first.focus();
    },
    leave: function (ctx) {
      var missing = (state.status.credentials || []).filter(function (c) { return !c.present && !ctx.values[c.file]; });
      if (required && missing.length) {
        missing.forEach(function (c) { $('cr-' + c.file).classList.add('bad'); $('hint-' + c.file).textContent = 'Bitte angeben.'; });
        return false;
      }
      if (ctx.tested === 'ok') return true;
      return testCredentials(ctx).then(function (ok) {
        if (ok) return true;
        if (ctx.tested === 'warned') return true;
        ctx.tested = 'warned';
        $('cr-result').insertAdjacentHTML('beforeend', '<div class="callout warn">' + icon('alert') + '<span>Mit „Weiter“ trotzdem fortfahren.</span></div>');
        return false;
      });
    },
  };
}

function testCredentials(ctx) {
  var box = $('cr-result');
  box.innerHTML = '<span class="spinner small"></span> Prüfe Router und PII-Dienst …';
  return api('POST', 'credentials/test', { values: ctx.values }, true).then(function (res) {
    var bad = false;
    Object.keys(res.problems || {}).forEach(function (file) {
      bad = true;
      var input = $('cr-' + file);
      if (input) input.classList.add('bad');
      var hint = $('hint-' + file);
      if (hint) { hint.textContent = res.problems[file]; hint.className = 'hint text-err'; }
    });
    var items = (res.results || []).map(function (r) {
      bad = bad || !r.ok;
      return '<li><span class="dot ' + (r.ok ? 'dot-ok' : 'dot-err') + '">' + icon(r.ok ? 'check' : 'x') + '</span><span>' + esc(r.text) + '</span></li>';
    }).join('');
    box.innerHTML = items ? '<ul class="checks">' + items + '</ul>' : '';
    ctx.tested = bad ? 'bad' : 'ok';
    return !bad;
  }).catch(function (e) { box.innerHTML = '<div class="callout err">' + esc(e.message) + '</div>'; return false; });
}

function runStep(title, lead, job) {
  return {
    title: title, noBack: true,
    enter: function (body, ctx, nav) {
      body.innerHTML = '<p class="lead">' + lead + '</p><div class="log" id="wz-log"></div><div id="wz-result"></div>';
      nav.next.disabled = true;
      nav.back.classList.add('hidden');
      nav.cancel.classList.add('hidden');
      nav.next.innerHTML = '<span class="spinner small"></span> Läuft …';
      $('overlay').classList.add('open-op');
      job(ctx, $('wz-log')).then(function (code) {
        ctx.code = code;
        nav.next.disabled = false;
        nav.next.textContent = 'Weiter';
        var ok = code === 0;
        $('wz-result').innerHTML = '<div class="callout ' + (ok ? 'ok' : code === 3 ? 'warn' : 'err') + '" style="margin-top:12px">' + icon(ok ? 'check' : 'alert') +
          '<span>' + (ok ? 'Fertig.' : code === 3 ? 'Nicht alles wurde eingespielt (laufende Sitzung).' : 'Es gab Fehler – Einzelheiten stehen oben.') + '</span></div>';
      }).catch(function (e) {
        $('wz-log').textContent = e.message;
        nav.next.disabled = false;
        nav.next.textContent = 'Weiter';
      });
    },
  };
}

function resultStep() {
  return {
    title: 'Ergebnis', noBack: true,
    enter: function (body, ctx, nav) {
      $('overlay').classList.remove('open-op');
      nav.cancel.classList.add('hidden');
      nav.next.textContent = 'Fertig';
      body.innerHTML = '<div class="loading" style="height:180px"><div class="spinner"></div><div>Prüfe das Ergebnis …</div></div>';
      api('GET', 'status?refresh=1').then(function (s) {
        state.status = s;
        var head = HEAD[s.overall] || HEAD.problem;
        var problems = problemsOf(s);
        body.innerHTML = '<div class="big-result state-' + esc(s.overall) + '"><div class="hero-icon">' + icon(head[0]) + '</div>' +
          '<div class="hero-title">' + esc(head[1]) + '</div></div>' +
          (problems.length ? '<ul class="checks" style="margin-top:14px">' + problems.map(function (p) {
            return '<li><span class="dot dot-err">' + icon('x') + '</span><span>' + esc(p) + '</span></li>';
          }).join('') + '</ul>' : '') +
          (s.overall === 'ok' ? '<p class="lead" style="text-align:center;margin-top:10px">Brain-Agent ist bereit.</p>' +
            '<div style="display:flex;gap:8px;justify-content:center"><button class="btn" id="res-cli">' + icon('terminal') + 'Terminal Agent</button>' +
            '<button class="btn btn-primary" id="res-desktop">' + icon('window') + 'Desktop Agent</button></div>' : '');
        if ($('res-cli')) $('res-cli').onclick = function () { closeSheet(); showTab('start'); startSession('cli'); };
        if ($('res-desktop')) $('res-desktop').onclick = function () { closeSheet(); showTab('start'); startSession('desktop-new'); };
      });
    },
  };
}

function setupWizard() {
  var s = state.status;
  wizard('Brain-Agent einrichten', [
    {
      title: 'Willkommen',
      enter: function (body, ctx) {
        ctx.desktop = ctx.desktop !== false;
        ctx.autostart = ctx.autostart !== false;
        body.innerHTML = '<p class="lead">Der Assistent richtet Brain-Agent (opencode) auf diesem Gerät vollständig ein:</p><ul class="checks">' +
          ['Zugangsdaten abfragen und prüfen (bleiben auf diesem Gerät)', 'Modelle, Plugins und Versionen vom zentralen Stand holen',
           'opencode CLI und Desktop-App laden und installieren', 'opencode.json anlegen und den Dienst starten'].map(function (t) {
            return '<li><span class="dot dot-ok">' + icon('check') + '</span><span>' + t + '</span></li>';
          }).join('') + '</ul><div style="margin-top:14px">' +
          '<label class="check-line"><input type="checkbox" id="opt-desktop"' + (ctx.desktop ? ' checked' : '') + '><span>Desktop-App installieren<div class="hint">Sonst nur die opencode CLI für das Terminal.</div></span></label>' +
          '<label class="check-line"><input type="checkbox" id="opt-autostart"' + (ctx.autostart ? ' checked' : '') + '><span>Symbol bei der Anmeldung starten<div class="hint">Zeigt Zustand und Kosten in der Menüleiste bzw. im Infobereich. Es ändert nichts von selbst.</div></span></label>' +
          '<details><summary>Erweitert: Quelle und Kanal</summary><div class="field" style="margin-top:10px"><label for="opt-source">Lokaler Update-Server oder Ordner (leer: GitHub)</label>' +
          '<input type="text" id="opt-source" placeholder="http://updates.example/brain" value="' + esc(ctx.source || '') + '"></div>' +
          '<div class="field"><label for="opt-channel">Kanal</label><select id="opt-channel"><option value="stable">stable</option><option value="beta">beta</option></select></div></details></div>';
        $('opt-channel').value = ctx.channel || s.channel || 'stable';
      },
      leave: function (ctx) {
        ctx.desktop = $('opt-desktop').checked;
        ctx.autostart = $('opt-autostart').checked;
        ctx.source = $('opt-source').value.trim();
        ctx.channel = $('opt-channel').value;
        return true;
      },
    },
    adminStep(),
    credentialsStep(true),
    runStep('Installation', 'opencode wird geladen und eingerichtet. Das kann einige Minuten dauern (CLI rund 110 MB, Desktop-App rund 300 MB).', function (ctx, log) {
      return runOp({ op: 'install', values: ctx.values, desktop: ctx.desktop, on: ctx.autostart, source: ctx.source, channel: ctx.channel }, true, log)
        .then(function (op) { return op.code; });
    }),
    resultStep(),
  ]);
}

function credentialsWizard() {
  wizard('Zugangsdaten ändern', [
    adminStep(),
    credentialsStep(false),
    runStep('Speichern', 'Die Zugangsdaten werden gespeichert und geprüft; der opencode-Dienst startet neu, damit er sie liest.', function (ctx, log) {
      return runOp({ op: 'credentials', values: ctx.values }, true, log).then(function (op) { return op.code; });
    }),
    resultStep(),
  ]);
}

// Fixing: from what is wrong to the steps that help, chosen by the user.
function fixWizard() {
  var s = state.status;
  var actions = [];
  var credIssue = (s.credentials || []).some(function (c) { return !c.present; }) ||
    (s.checks || []).some(function (c) { return !c.ok; });
  if (credIssue) actions.push({ id: 'credentials', title: 'Zugangsdaten neu eingeben und prüfen', hint: 'Eine Adresse oder ein Schlüssel fehlt, oder ein Dienst lehnt ihn ab bzw. ist nicht erreichbar.' });
  var needsUpdate = (s.deviations || []).length || (s.plugins || []).some(function (p) { return p.status && p.status !== 'active'; }) || !s.config.exists;
  if (needsUpdate) actions.push({ id: 'update', title: 'Auf den aktuellen Stand bringen', hint: 'Installiert, was fehlt oder veraltet ist, schreibt die opencode.json und startet den Dienst neu.' });
  if (s.other_cli && s.other_cli.manager === 'npm') actions.push({ id: 'removeother', title: 'Anderes opencode entfernen' + (s.other_cli.package ? ' (npm-Paket ' + s.other_cli.package + ')' : ' (Reste einer npm-Installation)'), hint: '»opencode« im Terminal startet sonst ' + s.other_cli.path + ' statt der von brain-setup verwalteten Version.' });
  if (s.cli.installed && !s.service.running && !needsUpdate) actions.push({ id: 'restart', title: 'opencode-Dienst neu starten', hint: 'Der Dienst antwortet nicht.' });
  var manual = [];
  if (s.config.exists && !s.config.valid) manual.push('Die opencode.json ist kein gültiges JSON (' + s.config.error + '). brain-setup ändert eine kaputte Datei nicht – bitte die Stelle von Hand richten.');
  if (s.other_cli && s.other_cli.manager !== 'npm') manual.push('Im Suchpfad steht ein anderes opencode zuerst: ' + s.other_cli.path + '. Es stammt nicht von npm – bitte mit dem Programm entfernen, mit dem es installiert wurde.');
  if (s.manifest.error) manual.push('Der zentrale Stand ist nicht erreichbar: ' + s.manifest.error + '. Netzwerkverbindung prüfen.');

  var steps = [adminStep(), {
    title: 'Was getan wird',
    enter: function (body, ctx) {
      ctx.chosen = ctx.chosen || actions.map(function (a) { return a.id; });
      body.innerHTML = '<p class="lead">Gefunden:</p><ul class="checks">' + problemsOf(s).concat(s.deviations || []).map(function (p) {
        return '<li><span class="dot dot-err">' + icon('x') + '</span><span>' + esc(p) + '</span></li>';
      }).join('') + '</ul>' +
        manual.map(function (m) {
          return '<div class="callout warn" style="margin-top:12px">' + icon('alert') + '<span>' + esc(m) + '</span></div>';
        }).join('') +
        (s.config.exists && !s.config.valid ? '<button class="btn" id="fix-open">opencode.json öffnen</button>' : '') +
        (actions.length ? '<p class="lead" style="margin-top:16px">Vorgeschlagene Schritte:</p>' + actions.map(function (a) {
          return '<label class="check-line"><input type="checkbox" data-action="' + a.id + '"' + (ctx.chosen.indexOf(a.id) >= 0 ? ' checked' : '') + '><span>' + esc(a.title) +
            '<div class="hint">' + esc(a.hint) + '</div></span></label>';
        }).join('') : '<p class="lead" style="margin-top:16px">Hier lässt sich nichts automatisch beheben.</p>');
      if ($('fix-open')) $('fix-open').onclick = function () { open('config'); };
    },
    leave: function (ctx) {
      ctx.chosen = Array.prototype.filter.call(document.querySelectorAll('[data-action]'), function (i) { return i.checked; })
        .map(function (i) { return i.dataset.action; });
      return true;
    },
  }];
  var credStep = credentialsStep(false);
  steps.push({
    title: 'Zugangsdaten',
    enter: function (body, ctx, nav) {
      if (ctx.chosen.indexOf('credentials') < 0) { body.innerHTML = '<p class="lead">Die Zugangsdaten bleiben, wie sie sind.</p>'; return; }
      credStep.enter(body, ctx, nav);
    },
    leave: function (ctx, nav) { return ctx.chosen.indexOf('credentials') < 0 ? true : credStep.leave(ctx, nav); },
  });
  steps.push(runStep('Beheben', 'Die gewählten Schritte laufen nacheinander.', function (ctx, log) {
    var queue = [];
    if (ctx.chosen.indexOf('credentials') >= 0 && Object.keys(ctx.values || {}).some(function (k) { return ctx.values[k]; })) queue.push({ op: 'credentials', values: ctx.values });
    if (ctx.chosen.indexOf('removeother') >= 0) queue.push({ op: 'removeother' });
    if (ctx.chosen.indexOf('update') >= 0) queue.push({ op: 'update' });
    if (ctx.chosen.indexOf('restart') >= 0) queue.push({ op: 'restart' });
    if (!queue.length) { log.textContent = 'Nichts gewählt.'; return Promise.resolve(0); }
    var worst = 0;
    log.innerHTML = '';
    return queue.reduce(function (p, body) {
      return p.then(function () {
        return runOp(body, true, log, true).then(function (op) { if (op.code > worst) worst = op.code; });
      });
    }, Promise.resolve()).then(function () { return worst; });
  }));
  steps.push(resultStep());
  wizard('Probleme beheben', steps);
}

// ---- start ---------------------------------------------------------------------------------

document.querySelectorAll('#nav [data-tab]').forEach(function (b) { b.onclick = function () { showTab(b.dataset.tab); }; });
// The open sessions: looked at while the start page is shown.
setInterval(function () { if (state.tab === 'start' && !document.hidden) loadSessions(); }, 5000);
// The admin key runs out after a quarter of an hour: the admin tab locks itself again.
setInterval(function () {
  if (state.tab !== 'admin' || !state.admin || !$('overlay').classList.contains('hidden')) return;
  if (!unlocked()) { state.admin = null; state.adminUntil = 0; }
  render();
}, 30000);
listen();
loadSessions();
loadAgents();
api('GET', 'status').then(function (s) { state.status = s; render(); }).catch(function (e) {
  $('main').innerHTML = '<div class="loading">' + esc(e.message) + '</div>';
});
document.addEventListener('keydown', function (ev) {
  if (ev.key === 'Escape' && !$('overlay').classList.contains('hidden') && !$('overlay').classList.contains('open-op')) closeSheet();
});
