/* Brain-Agent – the window of the app. Talks only to the app's own service on 127.0.0.1
   (app_server.go). On the left a list: »Neuer Chat«, the automations, the specialised agents,
   then the chats – first those that need the user or still run, then the others by their last
   change – and at the bottom »Einstellungen« and »Admin«. On the right what was chosen: a chat
   is opencode's own interface of the background service, reduced to the session
   (chat_proxy.go, embed.js); everything else is a page of this app. »Admin« holds the details
   and every change, behind the admin key, which stays in this page's memory for a quarter of
   an hour and is never stored. For users the harness is called Brain-Agent; "opencode" appears
   only where it is technical (admin). */
'use strict';

var TOKEN = new URLSearchParams(location.search).get('t') || '';
// While the page is printed its address goes without the token: a web view that does not know the empty margin
// boxes of app.css prints the address below each page. Back afterwards, a reload of the window needs it.
(function () {
  var full = location.pathname + location.search;
  window.addEventListener('beforeprint', function () { try { history.replaceState(history.state, '', '/'); } catch (e) { /* stays */ } });
  window.addEventListener('afterprint', function () { try { history.replaceState(history.state, '', full); } catch (e) { /* stays */ } });
})();
var state = { status: null, admin: null, adminUntil: 0, op: null, opWaiters: [],
  view: readView(), chats: null, chatsError: '', folders: [], home: '', dir: store('dir'), more: false,
  autos: null, autosError: '', agents: null, categories: [], runs: [], agentsError: '', local: null, edit: null,
  q: '', open: { auto: store('open.auto') === '1', agent: store('open.agent') === '1', wissen: store('open.wissen') === '1' },
  wissen: null, wissenError: '', wjobs: [], wd: null, wdError: '', wf: null, wnew: null, wchat: {},
  frame: { base: '', key: '', frontend: '', ready: false, pending: '', session: '' }, fresh: '',
  projects: null, projectsError: '', defProject: '', pro: null, // projects (projekte.js)
  boards: null, bview: null, bsel: {}, btab: '', bpreview: undefined,
  faeh: { skills: null, connectors: null, error: {}, tab: {}, draft: null, events: null }, fchat: { skills: {}, connectors: {} },
  history: null, hist: { agent: '', state: '', trigger: '', scope: '', from: '', to: '', q: '', open: {} } };
// Per-viewer conveniences only (the open view, the folder, open sections); the page works without them.
function store(key, value) {
  try {
    if (value === undefined) return localStorage.getItem('brain.' + key) || '';
    localStorage.setItem('brain.' + key, value);
  } catch (e) { /* no storage: nothing is remembered */ }
  return '';
}
function readView() {
  try { var v = JSON.parse(store('view')); if (v && v.kind) return v; } catch (e) { /* none */ }
  return { kind: 'home' };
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
  return inFront(method).then(function () {
    return fetch('/api/' + path, { method: method, headers: headers, body: body ? JSON.stringify(body) : undefined });
  })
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
// inFront: before a request the user started with a click or key (also one in the chat frame),
// the window passes its foreground right on (Windows, window_windows.go brainForeground): the
// Explorer, browser or Outlook the request opens comes in front of the window, not behind it.
// Requests without a user action (polling) and other systems change nothing.
function inFront(method) {
  if (method === 'GET' || typeof window.brainForeground !== 'function') return Promise.resolve();
  if (navigator.userActivation && !navigator.userActivation.isActive) return Promise.resolve();
  return Promise.resolve().then(function () { return window.brainForeground(); }).catch(function () { /* old window */ });
}
function toast(text, ms) {
  var t = $('toast');
  t.textContent = text;
  t.classList.remove('hidden');
  clearTimeout(toast.timer);
  toast.timer = setTimeout(function () { t.classList.add('hidden'); }, ms || 3500);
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
function startOfDay(t) { var d = new Date(t); d.setHours(0, 0, 0, 0); return +d; }
// A moment in the list: the time today, »Gestern«, the weekday within a week, else the date.
function rel(ms) {
  if (!ms) return '';
  var today = startOfDay(Date.now());
  if (ms >= today) return new Date(ms).toLocaleTimeString('de-DE', { hour: '2-digit', minute: '2-digit' });
  if (ms >= today - 864e5) return 'Gestern';
  if (ms >= today - 6 * 864e5) return new Date(ms).toLocaleDateString('de-DE', { weekday: 'short' });
  return new Date(ms).toLocaleDateString('de-DE', { day: '2-digit', month: '2-digit' });
}
// A moment ahead: »in 20 Min.«, »in 5 Std.«, else weekday, date and time.
function until(ms) {
  var s = (ms - Date.now()) / 1000;
  if (s < 60) return 'gleich';
  if (s < 3600) return 'in ' + Math.round(s / 60) + ' Min.';
  if (s < 12 * 3600) return 'in ' + Math.round(s / 3600) + ' Std.';
  return new Date(ms).toLocaleDateString('de-DE', { weekday: 'short', day: '2-digit', month: '2-digit' }) + ' ' +
    new Date(ms).toLocaleTimeString('de-DE', { hour: '2-digit', minute: '2-digit' });
}
function dayGroup(ms) {
  var today = startOfDay(Date.now());
  if (ms >= today) return 'Heute';
  if (ms >= today - 864e5) return 'Gestern';
  if (ms >= today - 6 * 864e5) return 'Letzte 7 Tage';
  if (ms >= today - 29 * 864e5) return 'Letzte 30 Tage';
  return 'Älter';
}
function shortPath(dir) {
  var home = state.home || '';
  if (!dir || dir === home) return 'Eigener Ordner je Chat';
  if (home && dir.indexOf(home) === 0) return '~' + dir.slice(home.length);
  return dir;
}
// A chat's own folder (~/Brain Agent/Chats/<Zeit>): not offered in the folder lists – it belongs to
// one chat; the lists show only outside folders (operator, 2026-12-18).
function isChatFolder(dir) {
  var rest = baseRest(dir);
  if (/^[\\/]Chats[\\/][^\\/]+[\\/]?$/.test(rest)) return true;
  // a chat's folder in a project's (projekte.go, »Eigener Unterordner je Chat«)
  var own = /^(.*)[\\/]\d{4}-\d\d-\d\d \d\d\.\d\d\.\d\d( \(\d+\))?[\\/]?$/.exec(dir || '');
  return !!own && (/^[\\/]Projekte[\\/][^\\/]+$/.test(baseRest(own[1])) || (state.projects || []).some(function (p) { return p.jeChat && p.ordner === own[1]; }));
}
// what follows a base folder (now or a former one, basisordner.go) in the path; '' when it is not below one
function baseRest(dir) {
  var hit = (state.bases || []).filter(function (b) { return dir && dir.toLowerCase().indexOf(b.toLowerCase()) === 0; })[0];
  return hit ? dir.slice(hit.length) : '';
}
// Folders in use by chats now, then the ones chosen lately on this device (a chat moved away from a
// folder still offers it); without the chats' own folders and the personal folder.
function outsideFolders() {
  var seen = {}, out = [];
  (state.folders || []).concat(recentFolders()).forEach(function (d) {
    var key = String(d || '').toLowerCase();
    if (!d || seen[key] || d === state.home || isChatFolder(d)) return;
    seen[key] = true; out.push(d);
  });
  return out;
}
function recentFolders() { try { var l = JSON.parse(store('recentDirs') || '[]'); return Array.isArray(l) ? l : []; } catch (e) { return []; } }
function rememberFolder(d) {
  if (!d || d === state.home || isChatFolder(d)) return;
  var l = recentFolders().filter(function (x) { return String(x).toLowerCase() !== String(d).toLowerCase(); });
  l.unshift(d);
  store('recentDirs', JSON.stringify(l.slice(0, 8)));
}
function lastPart(dir) {
  if (!dir || dir === state.home) return 'Persönlicher Ordner';
  var parts = dir.split(/[\\/]/).filter(Boolean);
  return parts[parts.length - 1] || dir;
}

// ---- no work while the Python environment is set up --------------------------------------------
// The plugin sets it up at opencode's start, after an installation and after an update that brings
// a new one; Office, PDF, Ansichten, Wissen and Übersetzungen run on it. Until it is ready the window
// is covered (Bank, 22.12.2026: a PDF asked for right after the installation found it not ready).
// A failed setup offers »Erneut versuchen«, and to go on without it.
function pyGate(s) {
  var py = s && s.python, gate = $('py-gate');
  var show = py && (py.state === 'installing' || (py.state === 'failed' && !pyGate.without));
  if (!show) {
    if (gate) gate.remove();
    clearTimeout(pyGate.timer);
    if (py && py.state === 'ready') pyGate.without = false;
    return;
  }
  if (!gate) {
    gate = document.createElement('div');
    gate.id = 'py-gate';
    gate.style.cssText = 'position:fixed;inset:0;z-index:9;display:grid;place-items:center;background:var(--bg)';
    document.body.appendChild(gate);
  }
  var html = py.state === 'installing'
    ? '<div style="text-align:center;max-width:420px;padding:24px"><div class="spinner" style="margin:0 auto 16px"></div>' +
      '<h2 style="margin:0 0 8px">Brain Agent wird eingerichtet</h2>' +
      '<p style="margin:0 0 6px">Office, PDF, Ansichten, Wissen und Übersetzungen werden vorbereitet. Das dauert einige Minuten; danach geht es von selbst weiter.</p>' +
      (py.step ? '<p class="muted" style="margin:0">' + esc(py.step) + ' …</p>' : '') + '</div>'
    : '<div style="text-align:center;max-width:420px;padding:24px">' +
      '<h2 style="margin:0 0 8px">Einrichtung nicht abgeschlossen</h2>' +
      '<p style="margin:0 0 16px">Office, PDF, Ansichten, Wissen und Übersetzungen gehen so nicht. Brain Agent startet beim erneuten Versuch neu.</p>' +
      '<button class="btn" data-py="retry">Erneut versuchen</button> <button class="btn btn-ghost" data-py="without">Ohne sie weiterarbeiten</button></div>';
  if (gate.getAttribute('data-html') !== html) {
    gate.setAttribute('data-html', html);
    gate.innerHTML = html;
    var r = gate.querySelector('[data-py="retry"]'), w = gate.querySelector('[data-py="without"]');
    if (r) r.onclick = function () { restartDialog(); };
    if (w) w.onclick = function () { pyGate.without = true; pyGate(s); };
  }
  // the state of the setup is not announced: asked for while the cover is up
  clearTimeout(pyGate.timer);
  pyGate.timer = setTimeout(function () {
    api('GET', 'status').then(function (n) { state.status = n; render(); }).catch(function () { pyGate(state.status); });
  }, 3000);
}

// ---- events from the app -------------------------------------------------------------------

function listen() {
  var source = new EventSource('/api/events?t=' + encodeURIComponent(TOKEN));
  source.onmessage = function (msg) {
    var ev = JSON.parse(msg.data);
    if (ev.kind === 'status') { state.status = ev.data; if (!$('overlay').classList.contains('open-op')) render(); cleanupNotice(ev.data && ev.data.agent); loadHello(); }
    else if (ev.kind === 'line') { opLine(ev.data); }
    else if (ev.kind === 'progress') { opProgress(ev.data); }
    else if (ev.kind === 'op') { opState(ev.data); }
    else if (ev.kind === 'agent') {
      // The update service reported something; a fresh status follows by itself.
      if (state.status) { state.status.agent = ev.data; if ($('overlay').classList.contains('hidden')) render(); else updStrip(); }
      cleanupNotice(ev.data);
    }
    else if (ev.kind === 'agents') { state.runs = ev.data || []; loadChats(); boardsEvent(); if (state.view.kind === 'history') loadHistory(); else if (/^auto/.test(state.view.kind)) loadAutos(); }
    else if (ev.kind === 'agentdefs') { loadAgents(); loadAutos(); loadLocal(); loadEvents(); loadBoards(); if (state.me) loadSubs(); if (isSteward()) loadManage(); }
    else if (ev.kind === 'boardpreview') { previewEvent(); }
    else if (ev.kind === 'wissen') { wissenEvent(); }
    else if (ev.kind === 'uebersetzungen') { ueEvent(); }
    else if (ev.kind === 'uezeigen') { go({ kind: 'uebersetzungen' }); }
    else if (ev.kind === 'besprechung') { meetingEvent(ev.data); }
    else if (ev.kind === 'faehigkeiten') { faehEvent(); }
    else if (ev.kind === 'pii') { piiEvent(ev.data); }
    else if (ev.kind === 'piimasked') { piiMaskedEvent(ev.data); }
    else if (ev.kind === 'sicherheit') { secEvent(ev.data); }
    else if (ev.kind === 'belege') { belEvent(ev.data); }
    else if (ev.kind === 'pruefen') { secBusyEvent(ev.data); }
    else if (ev.kind === 'mail') { mailEvent(ev.data); }
    else if (ev.kind === 'chatboards') { bchatEvent(ev.data); }
    else if (ev.kind === 'focus') { if (window.brainFocus) window.brainFocus(); }
    else if (ev.kind === 'restart') { toast('Brain-Agent startet in der neuen Version neu …'); }
    else if (ev.kind === 'restart-ask') { restartDialog(); }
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

// ---- the state of the device: the pages »Einstellungen« and »Admin«, the line at the bottom --

var HEAD = {
  ok: ['check', 'Alles in Ordnung'],
  update: ['download', 'Ein Update ist verfügbar'],
  problem: ['alert', 'Es gibt Probleme'],
  setup: ['wrench', 'Brain-Agent ist nicht eingerichtet'],
};

function unlocked() { return !!state.admin && Date.now() < state.adminUntil; }

// render: a new state of the device. Only the pages showing it are drawn anew – never the chat.
function render() {
  var s = state.status;
  if (!s) return;
  drawFoot();
  updStrip();
  pyGate(s);
  meterStatus();
  // The state this device has, beside the name; amber while a newer one waits.
  var stand = $('brand-stand');
  if (stand) {
    // Only a device on the test channel says so; »stable« is the normal case and stays unsaid.
    // While an update is brought in, the new state already: the device takes it on only at the very
    // end (after its own restart and the plugins), and the old number staying on a window that had
    // just restarted looked like a failed update.
    var coming = updInProgress(s) && s.manifest && s.manifest.serial > s.applied ? s.manifest.serial : 0;
    // Done: the service's news (»current«, »updated« with its serial) comes a moment before the
    // window has collected the status anew – the old number flashed up, orange (beta 236).
    var ag = s.agent;
    if (!coming && ag && (ag.state === 'current' || ag.state === 'updated') && ag.serial > s.applied) coming = ag.serial;
    stand.textContent = s.applied ? 'Stand ' + (coming || s.applied) + (s.channel === 'beta' ? ' · Beta' : '') : '';
    stand.classList.toggle('behind', !coming && !!(s.manifest && s.manifest.serial && s.applied && s.manifest.serial > s.applied));
    stand.title = s.manifest && s.manifest.serial > s.applied ? 'Stand ' + s.manifest.serial + ' kommt' : 'Neuigkeiten';
    stand.setAttribute('role', 'button');
    // its own click: the name around it leads to the start page (stable 103: the click went there too)
    stand.onclick = function (ev) { ev.stopPropagation(); go({ kind: 'neuigkeiten' }); };
    stand.onkeydown = function (ev) { if (ev.key === 'Enter' || ev.key === ' ') { ev.preventDefault(); ev.stopPropagation(); go({ kind: 'neuigkeiten' }); } };
    stand.classList.toggle('unseen', newsUnseen());
  }
  if (s.overall === 'setup' && !render.setupShown && !s.cli.installed) {
    render.setupShown = true;
    setTimeout(setupWizard, 50);
  }
  var kind = state.view.kind;
  if (kind === 'settings') {
    $('main').innerHTML = pageHead('Einstellungen', '') + settingsView(s);
    // the costs fresh when the page opens, at most once a minute (the status brings them back)
    if (!render.costsAt || Date.now() - render.costsAt > 60000) {
      render.costsAt = Date.now();
      api('GET', 'costs').catch(function () {});
    }
  }
  else if (kind === 'admin') {
    if (unlocked()) $('main').innerHTML = pageHead('Admin', '') + adminView(s);
    else {
      // A fresh state must not wipe a key being typed.
      var typed = $('unlock-key') ? $('unlock-key').value : '';
      $('main').innerHTML = lockView();
      bindLock();
      $('unlock-key').value = typed;
    }
  } else return;
  bindHero();
  if ($('faeh-card')) bindGo($('faeh-card'));
  if ($('lock')) $('lock').onclick = function () { state.admin = null; state.adminUntil = 0; render(); drawFoot(); };
  if ($('autostart')) bindAdminSwitches();
  if ($('scheme-seg')) bindScheme();
  if ($('theme-pick')) bindLooks();
  if ($('thinking-seg')) bindThinking();
  if ($('frontend-seg')) bindFrontend();
  if ($('belege-seg')) bindBelegeDefault();
  if ($('base-card')) bindBase($('base-card'));
  if ($('piichat-seg')) bindPiiChat();
  else if (isView('settings') && !piiState.mode && !state.piiAsked) {
    // the card needs the PII state; a settings page drawn before it came (mac-test 257–263:
    // »Automatisch schützen« missing) is drawn again once it is there – asked once per window
    state.piiAsked = true;
    api('GET', 'pii').then(function (res) {
      piiState.mode = Boolean(res.mode);
      piiState.chatAuto = Boolean(res.chatAuto);
      if (piiState.mode && isView('settings')) render();
    }).catch(function () { /* no card */ });
  }
  if ($('cl-period')) bindCleanup();
}

var PILL = { ok: ['pill-ok', 'OK'], update: ['pill-info', 'Update'], problem: ['pill-err', 'Problem'], setup: ['pill-warn', 'Einrichten'], busy: ['pill-muted', '…'] };
function drawFoot() {
  var s = state.status, pill = s ? (PILL[s.overall] || PILL.problem) : null;
  $('side-foot').innerHTML =
    '<button class="item menu-item' + (['settings', 'skills', 'connectors', 'skill', 'connector'].indexOf(state.view.kind) >= 0 ? ' on' : '') + '" data-go="settings">' + tile('gear', 'slate') +
      '<span class="item-main"><span class="item-title">Einstellungen</span></span>' + (pill && s.overall !== 'ok' ? '<span class="pill ' + pill[0] + '">' + pill[1] + '</span>' : '') + '</button>' +
    '<button class="item menu-item' + (state.view.kind === 'admin' ? ' on' : '') + '" data-go="admin">' + tile(unlocked() ? 'unlock' : 'lock', 'amber') +
      '<span class="item-main"><span class="item-title">Admin</span></span>' + (unlocked() ? '<span class="pill pill-warn">offen</span>' : '') + '</button>' +
    '<div class="who" title="' + esc(s ? [s.hostname, s.os].filter(Boolean).join(' · ') : '') + '">' +
      esc(s ? [s.user ? s.user.display_name : null, s.hostname].filter(Boolean).join(' · ') : '…') + '</div>';
  bindGo($('side-foot'));
}

// ---- the left list ------------------------------------------------------------------------

// A coloured square with a white symbol, as the system settings show them.
function tile(name, color) { return '<span class="tile t-' + color + '">' + icon(name) + '</span>'; }
// Agents are named by their key: own ones »local:<id>«, the router's by their id.
function agentKey(a) { return a.key || a.id; }
function agentDef(id) { return (state.agents || []).filter(function (a) { return agentKey(a) === id; })[0]; }
function categoryOf(a) { return a ? (state.categories || []).filter(function (c) { return c.id === a.category; })[0] : null; }
function initials(name) {
  return String(name || '?').split(/[\s-]+/).filter(Boolean).slice(0, 2).map(function (w) { return w[0]; }).join('').toUpperCase();
}
// The agent's own symbol, else its initials in the colour of its category.
// fitSvg: an icon drawn for a fixed size (width/height, no viewBox – often so from an LLM) is
// cut to its top left corner when shown smaller; with a viewBox it scales and stays centred.
var fitted = {};
function fitSvg(svg) {
  if (fitted[svg]) return fitted[svg];
  var out = svg;
  try {
    var doc = new DOMParser().parseFromString(svg, 'image/svg+xml'), el = doc.documentElement;
    if (el && el.nodeName.toLowerCase() === 'svg' && !doc.querySelector('parsererror')) {
      var w = parseFloat(el.getAttribute('width')), h = parseFloat(el.getAttribute('height'));
      if (!el.getAttribute('viewBox') && w > 0 && h > 0) el.setAttribute('viewBox', '0 0 ' + w + ' ' + h);
      if (el.getAttribute('viewBox')) { el.removeAttribute('width'); el.removeAttribute('height'); }
      if (!el.getAttribute('xmlns')) el.setAttribute('xmlns', 'http://www.w3.org/2000/svg');
      centreMotif(el);
      out = new XMLSerializer().serializeToString(el);
    }
  } catch (e) { /* shown as it is */ }
  fitted[svg] = out;
  return out;
}
// centreMotif: the shapes of an icon moved so that their outline sits in the middle – icons
// drawn by an LLM are often a little off. Every shape is measured where it is drawn (in groups,
// with transforms); one covering most of the area is the background and stays; without one
// the whole drawing is centred. Measured off screen; anything that cannot be measured stays.
var SHAPES = 'path,rect,circle,ellipse,line,polyline,polygon,text,use,image';
function drawn(svg) {
  return [].slice.call(svg.querySelectorAll(SHAPES)).filter(function (n) { return !n.closest('defs,clipPath,mask,pattern,symbol,marker'); });
}
function centreMotif(el) {
  var vb = (el.getAttribute('viewBox') || '').trim().split(/[\s,]+/).map(Number);
  if (vb.length !== 4 || !(vb[2] > 0 && vb[3] > 0)) return;
  var box = document.createElement('div');
  box.style.cssText = 'position:absolute;left:-9999px;top:0;width:' + vb[2] + 'px;height:' + vb[3] + 'px;visibility:hidden';
  var live = document.importNode(el, true);
  live.setAttribute('width', vb[2]);
  live.setAttribute('height', vb[3]);
  live.setAttribute('preserveAspectRatio', 'none');
  box.appendChild(live);
  document.body.appendChild(box);
  try {
    var root = live.getBoundingClientRect(), sx = vb[2] / root.width, sy = vb[3] / root.height;
    if (!(root.width > 0 && root.height > 0)) return;
    var shapes = drawn(live), originals = drawn(el);
    if (!shapes.length || shapes.length !== originals.length) return;
    var boxes = shapes.map(function (n) {
      var r = n.getBoundingClientRect();
      return { x1: (r.left - root.left) * sx + vb[0], y1: (r.top - root.top) * sy + vb[1], x2: (r.right - root.left) * sx + vb[0], y2: (r.bottom - root.top) * sy + vb[1] };
    });
    var bg = boxes.map(function (b) { return b.x2 - b.x1 >= vb[2] * 0.8 && b.y2 - b.y1 >= vb[3] * 0.8; });
    var motif = boxes.map(function (b, i) { return !bg[i] && (b.x2 > b.x1 || b.y2 > b.y1); });
    var area = { x1: vb[0], y1: vb[1], x2: vb[0] + vb[2], y2: vb[1] + vb[3] };
    if (bg.some(Boolean)) {
      // The middle of the background, not of the whole picture (a tile may not fill it).
      area = { x1: Infinity, y1: Infinity, x2: -Infinity, y2: -Infinity };
      boxes.forEach(function (b, i) { if (bg[i]) { area.x1 = Math.min(area.x1, b.x1); area.y1 = Math.min(area.y1, b.y1); area.x2 = Math.max(area.x2, b.x2); area.y2 = Math.max(area.y2, b.y2); } });
    }
    var x1 = Infinity, y1 = Infinity, x2 = -Infinity, y2 = -Infinity;
    boxes.forEach(function (b, i) { if (motif[i]) { x1 = Math.min(x1, b.x1); y1 = Math.min(y1, b.y1); x2 = Math.max(x2, b.x2); y2 = Math.max(y2, b.y2); } });
    if (!isFinite(x1)) return;
    var dx = (area.x1 + area.x2) / 2 - (x1 + x2) / 2, dy = (area.y1 + area.y2) / 2 - (y1 + y2) / 2;
    if (Math.abs(dx) < vb[2] * 0.015 && Math.abs(dy) < vb[3] * 0.015) return;
    shapes.forEach(function (n, i) {
      if (!motif[i]) return;
      // The shift in the shape's own units: its parent may scale or turn.
      var m = n.parentNode.getCTM ? n.parentNode.getCTM() : null, lx = dx / sx * 1, ly = dy / sy * 1;
      var px = dx / sx, py = dy / sy; // in viewport pixels
      if (m) {
        var det = m.a * m.d - m.b * m.c;
        if (Math.abs(det) > 1e-9) { lx = (m.d * px - m.c * py) / det; ly = (-m.b * px + m.a * py) / det; }
      }
      var o = originals[i], t = o.getAttribute('transform') || '';
      o.setAttribute('transform', ('translate(' + Math.round(lx * 100) / 100 + ' ' + Math.round(ly * 100) / 100 + ') ' + t).trim());
    });
  } finally {
    box.remove();
  }
}
function agentIcon(a, size) {
  var svg = a && a.icon && /^\s*<svg[\s>]/.test(a.icon) ? fitSvg(a.icon) : '';
  var style = 'width:' + size + 'px;height:' + size + 'px';
  if (svg) return '<img class="agent-icon" style="' + style + '" alt="" src="data:image/svg+xml;charset=utf-8,' + encodeURIComponent(svg) + '">';
  var cat = categoryOf(a);
  return '<span class="agent-icon initials" style="' + style + ';font-size:' + Math.round(size * 0.38) + 'px;background:' + esc((cat && cat.color) || 'var(--slate)') + '">' + esc(initials(a && a.name)) + '</span>';
}
function matches(text) { var q = state.q.trim().toLowerCase(); return !q || String(text).toLowerCase().indexOf(q) >= 0; }
function isView(kind, id) { return state.view.kind === kind && (id === undefined || state.view.id === id); }

// The order of the list:
//   needs you   waiting for a permission or a question, then failed and not yet seen, then
//               running – each newest change first, whoever started it
//   chats       newest change first, grouped by day
//   automations active before paused, the next run first, event triggers after them
//   agents      the categories in the router's order, the agents as the router lists them
//   (a failure stays on top only for a day, and only until the chat was looked at)
var RANK = { waiting: 0, failed: 1, busy: 2 };
function attention(c) {
  return c.state === 'waiting' || c.state === 'busy' || (c.state === 'failed' && c.unread && Date.now() - c.updated < 864e5);
}
function chatTitle(c) { return c.title || (c.id === state.fresh ? 'Neuer Chat' : 'Ohne Titel'); }
function filteredChats() {
  return (state.chats || []).filter(function (c) {
    var def = c.agent ? agentDef(c.agent) : null;
    return matches(chatTitle(c) + ' ' + c.directory + ' ' + (def ? def.name : ''));
  });
}
function sortedAutos() {
  return (state.autos || []).filter(function (x) { return matches(x.name + ' ' + (x.cron || '') + ' ' + (x.when || '')); })
    .sort(function (x, y) {
      var ax = x.status === 'active', ay = y.status === 'active';
      if (ax !== ay) return ax ? -1 : 1;
      return (x.next || Infinity) - (y.next || Infinity) || x.name.localeCompare(y.name, 'de');
    });
}
function agentGroups(all) {
  // Evaluations stand under »Zum Ansehen« (boards.js), the others under »Zum Starten«.
  var list = (state.agents || []).filter(function (a) { return (a.output || {}).type !== 'board' && (all || matches(a.name + ' ' + (a.description || ''))); });
  var known = {};
  var groups = (state.categories || []).slice().sort(function (x, y) { return (x.position || 0) - (y.position || 0); })
    .map(function (c) { known[c.id] = true; return { id: c.id, cat: c, list: list.filter(function (a) { return a.category === c.id; }) }; });
  var rest = list.filter(function (a) { return !known[a.category]; });
  if (rest.length) groups.push({ id: '_rest', cat: null, list: rest });
  return groups.filter(function (g) { return g.list.length; });
}

// The row is a link, not a button: a button inside a button (»Mehr«) is merged into one by the
// Mac's accessibility – »Mehr« could not be reached on its own (mac-test, Beta 197).
function chatItem(c) {
  var def = c.agent ? agentDef(c.agent) : null;
  // the chat open in the window is read: an answer that came in there was seen (noted at once)
  if (c.unread && isView('chat', c.id)) { c.unread = false; api('POST', 'chat/opened', { id: c.id }).catch(function () {}); }
  var mark = c.state === 'waiting' ? 'm-wait' : c.state === 'busy' ? 'm-busy' : c.state === 'failed' ? 'm-err' : c.unread ? 'm-unread' : '';
  var sub = c.state === 'waiting' ? '<span class="text-warn">' + esc(c.ask || 'Wartet auf dich') + '</span>'
    : c.state === 'busy' ? '<span class="text-info">arbeitet …</span>'
    : c.state === 'failed' ? '<span class="text-err">' + esc(c.error || 'Fehlgeschlagen') + '</span>'
    : c.due && !c.kept ? '<span class="text-warn">wird am ' + esc(new Date(c.due).toLocaleDateString('de-DE', { day: '2-digit', month: '2-digit' })) + ' gelöscht</span>'
    : (def ? esc(def.name) + ' · ' : '') + esc(lastPart(c.directory));
  // out of its project's place in the list (»Braucht dich«): which project it is of
  if (c.state === 'waiting' && proById(c.project)) sub = esc(proById(c.project).name) + ' · ' + sub;
  return '<div class="item chat-item' + (isView('chat', c.id) ? ' on' : '') + (c.unread ? ' unread' : '') + '" data-chat="' + esc(c.id) + '" role="link" tabindex="0">' +
    '<span class="item-i">' + (def ? agentIcon(def, 26) : '<span class="chat-i">' + icon('chat') + '</span>') + (mark ? '<span class="mark ' + mark + '"></span>' : '') + '</span>' +
    '<span class="item-main"><span class="item-title">' + esc(chatTitle(c)) + '</span><span class="item-sub">' + sub + '</span></span>' +
    '<span class="item-time">' + esc(rel(c.updated)) + '</span>' +
    '<button class="more-btn" data-chat-menu="' + esc(c.id) + '" title="Mehr" aria-label="Mehr">' + icon('more') + '</button></div>';
}
function autoWhen(x) {
  if (x.status === 'paused') return '<span class="pill pill-muted">pausiert</span>';
  if (x.status === 'done') return '<span class="pill pill-muted">erledigt</span>';
  if (x.next) return esc(until(x.next));
  return x.kind === 'event' ? '<span class="pill pill-info">Ereignis</span>' : '';
}
function autoFailed(x) { return x.last_outcome === 'failed' || (x.runs && x.runs[0] && x.runs[0].state === 'failed'); }
// failReason: the first telling line of the last failure, for the lists.
function failReason(x) {
  var text = x.output || (x.runs && x.runs[0] && x.runs[0].state === 'failed' && x.runs[0].error) || '';
  var line = text.split('\n').map(function (l) { return l.replace(/^[…✗\s]+/, '').trim(); }).filter(Boolean).pop() || '';
  return line.length > 90 ? line.slice(0, 88) + '…' : line;
}
function autoTrigger(x) { return x.cron ? cronText(x.cron) : x.kind === 'event' ? 'bei Ereignis' : x.when || x.kind; }
function autoItem(x) {
  var def = x.agent ? agentDef(x.agent) : null;
  return '<button class="item" data-auto="' + esc(x.id) + '"' + (isView('auto', x.id) ? ' aria-current="true"' : '') + '>' +
    '<span class="item-i">' + (def ? agentIcon(def, 24) : '<span class="chat-i auto-i">' + icon('clock') + '</span>') + (autoFailed(x) ? '<span class="mark m-err"></span>' : '') + '</span>' +
    '<span class="item-main"><span class="item-title">' + esc(x.name) + '</span><span class="item-sub">' + esc(autoTrigger(x)) + '</span></span>' +
    '<span class="item-time">' + autoWhen(x) + '</span></button>';
}
function agentItem(a) {
  return '<button class="item" data-agent="' + esc(agentKey(a)) + '"' + (isView('agent', agentKey(a)) ? ' aria-current="true"' : '') + '>' +
    '<span class="item-i">' + agentIcon(a, 24) + '</span>' +
    '<span class="item-main"><span class="item-title">' + esc(a.name) + (a.draft ? ' <span class="pill pill-warn">Test</span>' : '') + '</span>' +
    '<span class="item-sub">' + esc(a.description || '') + '</span></span></button>';
}
function section(id, tileName, color, label, count, open) {
  return '<div class="item menu-item' + (isView(id + 's') ? ' on' : '') + '" data-go="' + id + 's" role="button" tabindex="0">' + tile(tileName, color) +
    '<span class="item-main"><span class="item-title">' + label + '</span></span>' +
    (count != null ? '<span class="count">' + count + '</span>' : '') +
    '<button class="chev' + (open ? ' open' : '') + '" data-toggle="' + id + '" title="' + (open ? 'Zuklappen' : 'Aufklappen') + '">' + icon('chevron') + '</button></div>';
}

// where »Neuer Chat« begins: the default project, else the folder last chosen, else its own folder
function newChatPlace() {
  var p = proById(state.defProject);
  return p ? p.name : state.dir && state.dir !== state.home ? lastPart(state.dir) : 'eigenem Ordner';
}
// A click is lost when its button is drawn anew between press and release (mac-test, Beta 309: »Stoppen« of a
// recording did nothing, the page draws itself every 5 s). While the mouse is down inside a part, its drawing
// waits: afterPress(part, draw) → true, and draw runs after the click. At most 1.5 s: the release over a
// scroll bar is not reported everywhere.
var press = { on: null, later: [], timer: 0 };
function pressEnd() {
  press.on = null;
  setTimeout(function () { if (press.on) return; var l = press.later; press.later = []; l.forEach(function (draw) { draw(); }); }, 0);
}
document.addEventListener('pointerdown', function (ev) {
  press.on = ev.target;
  clearTimeout(press.timer); press.timer = setTimeout(pressEnd, 1500);
}, true);
['pointerup', 'pointercancel', 'dragend'].forEach(function (n) { document.addEventListener(n, function () { clearTimeout(press.timer); pressEnd(); }, true); });
function afterPress(part, draw) {
  if (!press.on || !part || !part.contains(press.on)) return false;
  if (press.later.indexOf(draw) < 0) press.later.push(draw);
  return true;
}

function drawSide() {
  if (afterPress($('side-list'), drawSide)) return;
  var html = '', searching = !!state.q.trim();
  html += '<div class="item menu-item new-chat' + (isView('home') ? ' on' : '') + '" data-new role="button" tabindex="0">' + tile('plus', 'brand') +
    '<span class="item-main"><span class="item-title">Neuer Chat</span><span class="item-sub">in ' + esc(newChatPlace()) + '</span></span>' +
    '<button class="more-btn show" id="new-menu" title="Ordner wählen und weitere Möglichkeiten">' + icon('folder') + '</button></div>';
  html += meetingSide(); // »Besprechung mitschreiben« (besprechung.js)

  var autos = state.autos ? sortedAutos() : [];
  var openAuto = state.open.auto || (searching && autos.length > 0);
  html += section('auto', 'clock', 'violet', 'Automationen', state.autos ? autos.length : null, openAuto);
  if (openAuto) {
    html += '<div class="sub-list">' + (state.autos === null ? '<div class="empty"><span class="spinner small"></span></div>'
      : autos.length ? autos.map(autoItem).join('') : '<div class="empty">' + (state.autosError ? esc(state.autosError) : searching ? 'Keine Treffer.' : 'Keine Automationen.') + '</div>') + '</div>';
  }
  // Agents are used under »KI-Applikationen« (boards.js); here they are made and looked after.
  html += boardsSide();
  var openAgent = state.open.agent;
  html += section('agent', 'spark', 'teal', 'Agenten', null, openAgent);
  if (openAgent) {
    html += '<div class="sub-list">';
    html += '<button class="item" data-go="mine"' + (isView('mine') || isView('edit') ? ' aria-current="true"' : '') + '>' +
      '<span class="item-i"><span class="chat-i">' + icon('pencil') + '</span></span><span class="item-main"><span class="item-title">Eigene Agenten</span>' +
      '<span class="item-sub">selbst erstellen</span></span></button>';
    if (isSteward()) {
      var open = ((state.manage || {}).submissions || []).length;
      html += '<button class="item" data-go="manage"' + (isView('manage') || isView('redit') ? ' aria-current="true"' : '') + '>' +
        '<span class="item-i"><span class="chat-i">' + icon('check') + '</span>' + (open ? '<span class="mark m-wait"></span>' : '') + '</span>' +
        '<span class="item-main"><span class="item-title">Verwalten</span><span class="item-sub">' + (open ? open + ' zur Prüfung' : 'Agenten für andere') + '</span></span></button>';
    }
    html += '</div>';
  }
  html += wissenSide(searching);
  html += ueSide(); // »Übersetzungen«, where the plugin is installed (uebersetzungen.js)
  // The chats get their own scroll area below: with every section open the chat list must still
  // show at once, not only after scrolling (mac-test, Beta 187).
  var nav = html;
  html = '';

  if (state.chats === null && !state.chatsError) html += '<div class="empty"><span class="spinner small"></span> Lade Chats …</div>';
  else if (state.chatsError) {
    html += '<div class="side-callout">' + icon('alert') + '<div>' + esc(state.chatsError) +
      (state.status && state.status.overall === 'setup' ? '<div><a class="link" data-go="admin">Einrichten im Admin-Bereich</a></div>' : '') + '</div></div>';
  }
  var chats = filteredChats();
  var top = chats.filter(attention).sort(function (x, y) { return RANK[x.state] - RANK[y.state] || y.updated - x.updated; });
  // a running chat of a project stays below its project
  var needs = top.filter(function (c) { return c.state !== 'busy'; }), busy = top.filter(function (c) { return c.state === 'busy' && !proById(c.project); });
  if (needs.length) html += '<div class="group attn">' + icon('bell') + 'Braucht dich<span class="count">' + needs.length + '</span></div>' + needs.map(chatItem).join('');
  if (busy.length) html += '<div class="group">Läuft<span class="count">' + busy.length + '</span></div>' + busy.map(chatItem).join('');
  var rest = chats.filter(function (c) { return !attention(c) && !proById(c.project); });
  if (state.chats) {
    html += proSide(chats.filter(function (c) { return needs.indexOf(c) < 0; }), searching);
    // Archiv and Papierkorb sit in the heading's row (operator, 2026-12-18): the foot keeps room for
    // Einstellungen and Admin, the chats keep theirs
    html += '<div class="group chats-head">Chats<span class="group-links">' +
      '<button class="group-link' + (isView('archiv') ? ' on' : '') + '" data-go="archiv" title="Archivierte Chats">' + icon('archive') + 'Archiv</button>' +
      '<button class="group-link' + (isView('papierkorb') ? ' on' : '') + '" data-go="papierkorb" title="Gelöschte Chats und Dateien">' + icon('trash') + 'Papierkorb</button>' +
      '</span></div>';
    if (!rest.length) html += '<div class="empty">' + (searching ? 'Kein Chat passt zur Suche.' : top.length ? 'Keine weiteren Chats.' : 'Noch keine Chats – oben einen neuen beginnen.') + '</div>';
    var limit = state.more || searching ? rest.length : 40, last = '';
    rest.slice(0, limit).forEach(function (c) {
      var g = dayGroup(c.updated);
      if (g !== last) { html += '<div class="group day">' + g + '</div>'; last = g; }
      html += chatItem(c);
    });
    if (rest.length > limit) html += '<button class="more-link" id="more-chats">Weitere ' + (rest.length - limit) + ' Chats anzeigen</button>';
  }
  var list = $('side-list'), navBox = $('side-nav'), chatBox = $('side-chats');
  var navScroll = navBox ? navBox.scrollTop : 0, chatScroll = chatBox ? chatBox.scrollTop : 0;
  var whole = '<div class="side-nav" id="side-nav">' + nav + '</div><div class="side-chats" id="side-chats">' + html + '</div>';
  // nothing changed (the list asked anew when the window comes to the front): the elements stay, so a
  // click that began on one of them still lands (mac-test, Beta 263–265: the first »Neuer Chat« after
  // the window came to the front did nothing – the side was drawn anew between press and release)
  if (list.firstChild && drawSide.last === whole) {
    if (typeof drawHome === 'function' && drawHome.sig != null && drawHome.sig !== homeSig()) redrawHome();
    return;
  }
  // the open chat was in sight and the list is sorted anew (it works now, or has answered): it stays in
  // sight (both VMs, Beta 286: gone below a project's chats until the answer was there). Whoever
  // scrolled away from it stays where they are.
  var seen = chatBox && inSight(chatBox, chatBox.querySelector('.chat-item.on'));
  drawSide.last = whole;
  list.innerHTML = whole;
  $('side-nav').scrollTop = navScroll;
  $('side-chats').scrollTop = chatScroll;
  var open = seen && $('side-chats').querySelector('.chat-item.on');
  if (open && !inSight($('side-chats'), open)) open.scrollIntoView({ block: 'nearest' });
  bindSide();
  // an area came or went (Besprechung, Übersetzungen, KI-Applikationen load later), a chat or a project changed: the start page follows
  if (typeof drawHome === 'function' && drawHome.sig != null && drawHome.sig !== homeSig()) redrawHome();
}

// Whether the row is wholly visible in its scrolling box.
function inSight(box, row) {
  if (!box || !row) return false;
  var b = box.getBoundingClientRect(), r = row.getBoundingClientRect();
  return r.height > 0 && r.top >= b.top - 1 && r.bottom <= b.bottom + 1;
}

function bindGo(root) {
  root.querySelectorAll('[data-go]').forEach(function (b) { b.onclick = function () { go({ kind: b.dataset.go }); }; });
}
function bindSide() {
  var list = $('side-list');
  bindGo(list);
  bindWissenSide(list);
  bindMeetingSide(list);
  bindProSide(list);
  list.querySelectorAll('[data-toggle]').forEach(function (b) {
    b.onclick = function (ev) {
      ev.stopPropagation();
      var id = b.dataset.toggle;
      state.open[id] = !state.open[id];
      store('open.' + id, state.open[id] ? '1' : '0');
      drawSide();
    };
  });
  list.querySelectorAll('[data-chat]').forEach(function (b) {
    b.onclick = function (ev) { if (!ev.target.closest('[data-chat-menu]')) go({ kind: 'chat', id: b.dataset.chat }); };
    b.onkeydown = function (ev) { if (ev.key === 'Enter') b.onclick(ev); };
  });
  list.querySelectorAll('[data-chat-menu]').forEach(function (b) {
    b.onclick = function (ev) { ev.stopPropagation(); chatMenu(b, b.dataset.chatMenu); };
  });
  list.querySelectorAll('[data-auto]').forEach(function (b) { b.onclick = function () { go({ kind: 'auto', id: b.dataset.auto }); }; });
  list.querySelectorAll('[data-agent]').forEach(function (b) { b.onclick = function () { go({ kind: 'agent', id: b.dataset.agent }); }; });
  var n = list.querySelector('[data-new]');
  n.onclick = function (ev) { if (!ev.target.closest('#new-menu')) newChat(); };
  $('new-menu').onclick = function (ev) { ev.stopPropagation(); newMenu($('new-menu')); };
  if ($('more-chats')) $('more-chats').onclick = function () { state.more = true; drawSide(); };
}

// ---- small menus ----------------------------------------------------------------------------

// popup shows a menu below the button: [{label, icon, act, check, sep, head, danger, disabled,
// muted, note (a short word at the end), toggle + on (a switch), more: [items]}]. An item with
// `more` gets a »⋯« at the end of its row (on hover and focus, always on touch screens): it opens
// those items in place of the menu, a click on the row itself still does `act`.
function popup(anchor, items) {
  // from inside a menu (its »⋯«) by keyboard: the new menu takes the focus
  var keyboard = !!(document.activeElement && document.activeElement.closest && document.activeElement.closest('#popup'));
  var r = anchor && anchor.isConnected ? anchor.getBoundingClientRect() : null;
  closePopup();
  // the folder button above the chat is drawn anew while a dialog is open (the folder dialog):
  // the menu goes to the button as it is now, not to the top left (mac-test, Beta 185)
  if (!r) {
    if (anchor && !anchor.isConnected && anchor.id && $(anchor.id)) anchor = $(anchor.id);
    r = anchor.getBoundingClientRect();
  }
  var m = document.createElement('div');
  m.className = 'popup';
  m.id = 'popup';
  m.setAttribute('role', 'menu');
  m.innerHTML = items.map(function (x, i) {
    if (x.sep) return '<div class="popup-sep"></div>';
    if (x.head) return '<div class="popup-head">' + esc(x.head) + '</div>';
    var cls = (x.danger ? ' danger' : '') + (x.muted ? ' muted' : '');
    var b = '<button data-i="' + i + '"' + (cls ? ' class="' + cls.slice(1) + '"' : '') + (x.disabled ? ' disabled' : '') + (x.title ? ' title="' + esc(x.title) + '"' : '') +
      (x.toggle ? ' role="menuitemcheckbox" aria-checked="' + (x.on ? 'true' : 'false') + '"' : ' role="menuitem"') + '>' +
      (x.icon ? icon(x.icon) : '<span class="i"></span>') + '<span>' + esc(x.label) + '</span>' +
      (x.note ? '<em class="popup-note">' + esc(x.note) + '</em>' : '') + (x.check ? icon('check') : '') +
      (x.toggle ? '<i class="popup-switch' + (x.on ? ' on' : '') + '"></i>' : '') + '</button>';
    if (!x.more) return b;
    return '<div class="popup-row' + (x.muted ? ' muted' : '') + '" title="' + esc(x.label) + '">' + b + '<button class="popup-more" data-more="' + i +
      '" title="Mehr" aria-label="Mehr zu ' + esc(x.label) + '" aria-haspopup="menu">' + icon('more') + '</button></div>';
  }).join('');
  document.body.appendChild(m);
  var w = m.offsetWidth, h = m.offsetHeight;
  m.style.left = Math.max(8, Math.min(r.left, window.innerWidth - w - 8)) + 'px';
  m.style.top = (r.bottom + h + 8 > window.innerHeight ? Math.max(8, r.top - h - 4) : r.bottom + 4) + 'px';
  m.querySelectorAll('[data-i]').forEach(function (b) {
    b.onclick = function () { if (items[+b.dataset.i].disabled) return; closePopup(); items[+b.dataset.i].act(); };
  });
  m.querySelectorAll('[data-more]').forEach(function (b) {
    b.onclick = function (ev) { ev.stopPropagation(); popup(b.parentNode, items[+b.dataset.more].more); };
  });
  // up and down go through the entries, Escape closes – also when the menu was opened with the
  // mouse and the focus stayed outside it (WebKit does not focus buttons on a click)
  m.onkeydown = function (ev) { popupKey(m, ev); };
  if (keyboard) { var first = m.querySelector('[data-i]:not([disabled])'); if (first) first.focus(); }
}
function popupKey(m, ev) {
  if (ev.key === 'Escape') { ev.preventDefault(); closePopup(); return; }
  if (ev.key !== 'ArrowDown' && ev.key !== 'ArrowUp') return;
    var all = Array.prototype.filter.call(m.querySelectorAll('button'), function (b) { return !b.disabled; });
    var at = all.indexOf(document.activeElement);
    ev.preventDefault();
    if (!all.length) return;
    var down = ev.key === 'ArrowDown';
    all[at < 0 ? (down ? 0 : all.length - 1) : (at + (down ? 1 : all.length - 1)) % all.length].focus();
}
function closePopup() { var m = $('popup'); if (m) m.remove(); }
// keys while a menu is open but the focus is outside it
document.addEventListener('keydown', function (ev) {
  var m = $('popup');
  if (m && !m.contains(document.activeElement)) popupKey(m, ev);
});
document.addEventListener('mousedown', function (ev) { if ($('popup') && !ev.target.closest('#popup')) closePopup(); });
// A click into the chat (its own frame) does not reach this document: the frame says so
// ({brain: 'pointer'}). Not on the frame taking the focus: a new chat focuses its input by itself
// and closed the folder menu that had just opened (abnahme beta 231, mac-test).

function newMenu(anchor) {
  var dirs = outsideFolders(), cur = state.dir || state.home;
  if (cur && cur !== state.home && !isChatFolder(cur) && dirs.indexOf(cur) < 0) dirs.unshift(cur);
  dirs.unshift(state.home);
  var items = [];
  if ((state.projects || []).length) {
    items = [{ head: 'Neuer Chat im Projekt …' }].concat(state.projects.map(function (p) {
      return { label: p.name, icon: 'project', check: p.id === state.defProject, act: function () { newChat(p.id); } };
    }), [{ sep: true }]);
  }
  items = items.concat([{ head: items.length ? 'Ohne Projekt in …' : 'Neuer Chat in …' }], dirs.slice(0, 9).map(function (d) {
    return { label: shortPath(d), icon: 'folder', check: d === cur && !state.defProject, act: function () { setDir(d); newChat(''); } };
  }));
  items.push({ label: 'Anderer Ordner …', icon: 'folder-plus', act: function () {
    choose('folder').then(function (d) { if (d) { setDir(d); newChat(''); } }).catch(function (e) { toast(e.message); });
  } });
  items.push({ sep: true });
  items.push({ label: 'Stattdessen im Terminal', icon: 'terminal', act: function () { openOutside('cli'); } });
  popup(anchor, items);
}
// choose opens the folder or file dialog: the window's own (Windows: brainChoose, in front of it),
// else the app's; resolves to the path, "" when cancelled.
function choose(kind) {
  if (window.brainChoose) return Promise.resolve(window.brainChoose(kind));
  return api('POST', kind === 'file' ? 'choosefile' : 'choose', {}).then(function (res) { return res.dir || res.file || ''; });
}
function setDir(d) { state.dir = d === state.home ? '' : d; store('dir', state.dir); rememberFolder(d); drawSide(); }
function openOutside(what) {
  api('POST', 'open', { what: what, dir: state.dir }).then(function () {
    toast('Das Terminal öffnet sich in ' + shortPath(state.dir || state.home) + ' …');
  }).catch(function (e) { toast(e.message); });
}

function chatMenu(anchor, id) {
  loadCleanup();
  var c = (state.chats || []).filter(function (x) { return x.id === id; })[0];
  if (!c) return;
  popup(anchor, [
    { label: 'Umbenennen …', icon: 'pencil', act: function () { renameChat(c); } },
    { label: 'Im Terminal weiterführen', icon: 'terminal', act: function () { chatCall('terminal', c, 'Der Chat öffnet sich im Terminal …'); } },
    { label: 'Ordner öffnen', icon: 'folder', act: function () { chatCall('folder', c); } },
    { label: 'In Projekt verschieben …', icon: 'project', act: function () { popup(anchor, proChatItems(c)); } },
    { sep: true },
    { label: 'Archivieren (nur ausblenden)', icon: 'archive', act: function () {
      chatCall('archive', c, '„' + chatTitle(c) + '“ archiviert. Sie finden den Chat unter »Archiv«.').then(function () {
        if (isView('chat', c.id)) go({ kind: 'home' });
        else if (isView('archiv')) loadArchive();
      });
    } },
    { label: c.kept ? 'Nicht mehr behalten' : 'Behalten (nicht automatisch löschen)', icon: 'check', act: function () {
      api('POST', 'chat/behalten', { id: c.id, what: c.kept ? 'off' : 'on' }).then(function () {
        toast(c.kept ? '„' + chatTitle(c) + '“ wird wieder aufgeräumt, wenn er lange nicht benutzt wird.' : '„' + chatTitle(c) + '“ wird nicht automatisch gelöscht.');
        loadChats();
      }).catch(function (e) { toast(e.message); });
    } },
    { label: 'Löschen …', icon: 'trash', danger: true, act: function () {
      deleteChat(c, function () { if (isView('chat', c.id)) go({ kind: 'home' }); loadChats(); });
    } },
  ]);
}
// »Löschen …« at a chat and in the archive: the chat with its work files, into the wastebasket for
// 30 days; its results (documents it made) only with the tick.
function deleteChat(c, after) {
  sheet('<div class="sheet-head"><div class="sheet-title">Chat löschen</div></div>' +
    '<div class="sheet-body"><p>„' + esc(chatTitle(c)) + '“ löschen? Er liegt danach noch 30 Tage im Papierkorb.</p>' +
    '<label class="check-line"><input type="checkbox" id="del-work"' + (cleanupState.rule && !cleanupState.rule.arbeitsdateien ? '' : ' checked') + '><span>Arbeitsdateien des Chats mitlöschen</span></label>' +
    '<label class="check-line"><input type="checkbox" id="del-results"' + (cleanupState.rule && cleanupState.rule.ergebnisse ? ' checked' : '') + '><span>Ergebnisse des Chats mitlöschen (z. B. erstellte Dokumente)</span></label></div>' +
    '<div class="sheet-foot"><div class="right"><button class="btn" id="del-cancel">Abbrechen</button><button class="btn btn-danger" id="del-ok">Löschen</button></div></div>');
  $('del-cancel').onclick = closeSheet;
  $('del-ok').onclick = function () {
    $('del-ok').disabled = true;
    api('POST', 'chat/delete', { id: c.id, loeschen: { papierkorb: true, arbeitsdateien: $('del-work').checked, ergebnisse: $('del-results').checked } })
      .then(function (res) {
        closeSheet();
        var more = (res && res.probleme && res.probleme.length) ? ' ' + res.probleme.join(' ') : '';
        toast('„' + chatTitle(c) + '“ gelöscht.' + more);
        if (after) after();
      })
      .catch(function (e) { $('del-ok').disabled = false; toast(e.message); });
  };
}

// ---- the archive: chats only hidden --------------------------------------------------------------
// listSearch: the search field over a page's list (Archiv, Papierkorb – operator, 2026-12-18); the
// list is drawn anew on each key, the field keeps focus and caret.
function listSearch(id, value, placeholder) {
  return '<div class="list-search"><span class="i i-search"></span><input type="search" id="' + id + '" placeholder="' + placeholder +
    '" value="' + esc(value || '') + '" autocomplete="off" spellcheck="false"></div>';
}
function listMatches(q, texts) {
  var words = String(q || '').toLowerCase().split(/\s+/).filter(Boolean);
  var hay = texts.join(' ').toLowerCase();
  return words.every(function (w) { return hay.indexOf(w) >= 0; });
}
function bindListSearch(id, key, redraw) {
  var input = $(id);
  if (!input) return;
  input.oninput = function () {
    var at = input.selectionStart;
    state[key] = input.value;
    redraw();
    var again = $(id);
    if (again) { again.focus(); try { again.setSelectionRange(at, at); } catch (e) { /* search fields allow it */ } }
  };
}
function archivePage() {
  var all = state.archived, q = state.archivedQ || '';
  var list = all && all.filter(function (c) { return listMatches(q, [c.title || 'Ohne Titel', c.projekt || '']); });
  var pros = all ? proArchiveRows() : '';
  var rows = !all ? '<div class="loading"><div class="spinner"></div></div>' : !all.length ? '<p class="muted">Keine archivierten Chats.</p>' :
    !list.length ? '<p class="muted">Kein archivierter Chat passt zur Suche.</p>' :
    '<div class="card list-card">' + list.map(function (c) {
      return '<div class="list-row"><span class="list-main"><b>' + esc(c.title || 'Ohne Titel') + '</b>' +
        '<span class="muted">' + (c.projekt ? esc(c.projekt) + ' · ' : '') + 'zuletzt benutzt ' + esc(new Date(c.used).toLocaleDateString('de-DE')) + '</span></span>' +
        '<button class="btn" data-arch-back="' + esc(c.id) + '">Wiederherstellen</button>' +
        '<button class="btn btn-danger" data-arch-del="' + esc(c.id) + '">Löschen …</button></div>';
    }).join('') + '</div>';
  return pageHead('Archiv', 'Archivierte Chats sind nur ausgeblendet, nicht gelöscht.',
    all && all.length ? '<button class="btn btn-danger" data-arch-all>Alle löschen …</button>' : '') +
    (all && (all.length || (state.archivedProjects || []).length) ? listSearch('arch-q', q, 'Archiv durchsuchen …') : '') + pros + rows;
}
function loadArchive() {
  return api('POST', 'chat/archived', {}).then(function (res) {
    state.archived = (res && res.chats) || [];
    state.archivedProjects = (res && res.projekte) || [];
    if (state.view.kind === 'archiv') { $('main').innerHTML = archivePage(); bindArchive(); }
  }).catch(function (e) { toast(e.message); });
}
function bindArchive() {
  var main = $('main');
  bindProArchive(main);
  bindListSearch('arch-q', 'archivedQ', function () { if (state.view.kind === 'archiv') { $('main').innerHTML = archivePage(); bindArchive(); } });
  main.querySelectorAll('[data-arch-back]').forEach(function (b) {
    b.onclick = function () {
      api('POST', 'chat/unarchive', { id: b.dataset.archBack }).then(function () { toast('Chat wiederhergestellt.'); loadChats(); loadArchive(); })
        .catch(function (e) { toast(e.message); });
    };
  });
  main.querySelectorAll('[data-arch-del]').forEach(function (b) {
    b.onclick = function () {
      var c = (state.archived || []).filter(function (x) { return x.id === b.dataset.archDel; })[0];
      if (c) deleteChat(c, loadArchive);
    };
  });
  var all = main.querySelector('[data-arch-all]');
  if (all) all.onclick = function () {
    var list = (state.archived || []).slice();
    sheet('<div class="sheet-head"><div class="sheet-title">Alle archivierten Chats löschen</div></div>' +
      '<div class="sheet-body"><p>' + list.length + ' Chats mit ihren Arbeitsdateien löschen? Sie liegen danach noch 30 Tage im Papierkorb. Ergebnisse (z. B. erstellte Dokumente) bleiben.</p></div>' +
      '<div class="sheet-foot"><div class="right"><button class="btn" id="arch-cancel">Abbrechen</button><button class="btn btn-danger" id="arch-ok">Alle löschen</button></div></div>');
    $('arch-cancel').onclick = closeSheet;
    $('arch-ok').onclick = function () {
      $('arch-ok').disabled = true;
      var failed = 0;
      list.reduce(function (p, c) {
        return p.then(function () {
          return api('POST', 'chat/delete', { id: c.id, loeschen: { papierkorb: true, arbeitsdateien: true, ergebnisse: false } }).catch(function () { failed++; });
        });
      }, Promise.resolve()).then(function () {
        closeSheet();
        toast(failed ? (list.length - failed) + ' Chats gelöscht, ' + failed + ' nicht.' : list.length + ' Chats gelöscht.');
        loadArchive();
      });
    };
  };
}
function chatCall(what, c, done) {
  return api('POST', 'chat/' + what, { id: c.id }).then(function () { if (done) toast(done); loadChats(); })
    .catch(function (e) { toast(e.message); });
}
function renameChat(c) {
  sheet('<div class="sheet-head"><div class="sheet-title">Chat umbenennen</div></div>' +
    '<div class="sheet-body"><div class="field"><input type="text" id="rn-title" value="' + esc(c.title) + '" autocomplete="off"></div></div>' +
    '<div class="sheet-foot"><div class="right"><button class="btn" id="rn-cancel">Abbrechen</button><button class="btn btn-primary" id="rn-ok">Speichern</button></div></div>');
  var input = $('rn-title');
  input.focus();
  input.select();
  $('rn-cancel').onclick = closeSheet;
  var ok = function () {
    api('POST', 'chat/rename', { id: c.id, title: input.value }).then(function () { closeSheet(); loadChats(); }).catch(function (e) { toast(e.message); });
  };
  $('rn-ok').onclick = ok;
  input.onkeydown = function (ev) { if (ev.key === 'Enter') ok(); };
}

// ---- what the right side shows ----------------------------------------------------------------

function go(view) {
  closePopup();
  var before = state.view;
  // A chat »Neuer Chat« opened and nobody wrote in goes again.
  if (state.fresh && before.kind === 'chat' && before.id === state.fresh && !(view.kind === 'chat' && view.id === state.fresh)) {
    var id = state.fresh;
    state.fresh = '';
    api('POST', 'chat/discard', { id: id }).then(loadChats).catch(function () { /* stays */ });
  }
  state.view = view;
  store('view', JSON.stringify(view.kind === 'agent' || view.kind === 'auto' || view.kind === 'chat' || view.kind === 'edit' || view.kind === 'redit' || view.kind === 'wiki' || view.kind === 'board' || view.kind === 'skill' || view.kind === 'connector' || view.kind === 'projekt' ? view : { kind: view.kind }));
  drawSide();
  drawFoot();
  drawPane();
  // a run may have ended while another page was open: the page drawn from memory asks again
  // (mac-test, Beta 307: »Noch keine Daten« until »Neu laden«)
  if (view.kind === 'board' && state.bview && state.bview.key === view.id) loadBoard(view.id);
  // the open chat in sight, also below a project with many chats (mac-test, Beta 285)
  var on = view.kind === 'chat' && $('side-chats') && $('side-chats').querySelector('.chat-item.on');
  if (on && on.scrollIntoView) on.scrollIntoView({ block: 'nearest' });
}

function drawPane() {
  var v = state.view, chat = v.kind === 'chat';
  $('chat').classList.toggle('hidden', !chat);
  $('main').classList.toggle('hidden', chat);
  if (chat) { showChat(v.id); return; }
  $('main').scrollTop = 0;
  if (v.kind === 'settings' || v.kind === 'admin') {
    if (state.status) render();
    else $('main').innerHTML = '<div class="loading"><div class="spinner"></div></div>';
  } else if (v.kind === 'autos') { $('main').innerHTML = autosPage(); bindPage(); }
  else if (v.kind === 'auto') { $('main').innerHTML = autoPage(v.id); bindPage(); }
  else if (v.kind === 'agents') { $('main').innerHTML = minePage(); bindMine(); }
  else if (v.kind === 'agent') { $('main').innerHTML = agentPage(v.id); bindAgentPage(v.id); }
  else if (v.kind === 'history') { $('main').innerHTML = historyView(); bindHistory(); loadHistory(); }
  else if (v.kind === 'mine') { $('main').innerHTML = minePage(); bindMine(); }
  else if (v.kind === 'edit') { $('main').innerHTML = editPage(v.id); bindEdit(v.id); }
  else if (v.kind === 'redit') { $('main').innerHTML = remotePage(v.id); bindEdit(v.id); }
  else if (v.kind === 'manage') { $('main').innerHTML = managePage(); bindManage(); }
  else if (v.kind === 'boards') { $('main').innerHTML = boardsPage(); bindBoards(); }
  else if (v.kind === 'board') { $('main').innerHTML = boardPage(v.id); bindBoard(v.id); }
  else if (v.kind === 'bpreview') { $('main').innerHTML = previewPage(); bindPreview(); }
  else if (v.kind === 'wissens') { $('main').innerHTML = wissensPage(); bindWissens(); }
  else if (v.kind === 'wnew') { $('main').innerHTML = wnewPage(); bindWnew(); }
  else if (v.kind === 'wiki') { $('main').innerHTML = wikiPage(v.id); bindWiki(v.id); }
  else if (v.kind === 'skills' || v.kind === 'connectors') { $('main').innerHTML = faehPage(v.kind); bindFaeh(v.kind); }
  else if (v.kind === 'skill') { $('main').innerHTML = skillPage(v.id); bindSkill(v.id); }
  else if (v.kind === 'connector') { $('main').innerHTML = connectorPage(v.id); bindConnector(v.id); }
  else if (v.kind === 'uebersetzungen') { $('main').innerHTML = uePage(); bindUe(); }
  else if (v.kind === 'besprechung') { $('main').innerHTML = meetingPage(); bindMeetingPage(); }
  else if (v.kind === 'projekt') { $('main').innerHTML = proPage(); bindPro(); }
  else if (v.kind === 'papierkorb') { state.bin = null; $('main').innerHTML = binPage(); loadBin(); }
  else if (v.kind === 'neuigkeiten') { $('main').innerHTML = newsPage(); loadNews(); }
  else if (v.kind === 'archiv') { state.archived = null; $('main').innerHTML = archivePage(); loadArchive(); }
  else drawHome();
}
// Pages whose data came anew are drawn again (not the agent form being filled in).
function redrawPage(kinds) {
  if (kinds.indexOf(state.view.kind) >= 0 && $('overlay').classList.contains('hidden')) {
    var scroll = $('main').scrollTop;
    drawPane();
    $('main').scrollTop = scroll;
  }
}

function pageHead(title, sub, actions, lead) {
  return '<div class="page-head">' + (lead || '') + '<div class="page-head-text"><h1>' + title + '</h1>' + (sub ? '<div class="page-sub">' + sub + '</div>' : '') + '</div>' +
    (actions ? '<div class="page-actions">' + actions + '</div>' : '') + '</div>';
}

// The start page's cards: every area of the left list, in its order, with its symbol; shown only
// where the left list shows the area (the same conditions as meetingSide, boardsSide, ueSide).
// `go` opens the area as its entry in the list does (bindGo); »Besprechung mitschreiben« asks
// first, as there (meetingOpen).
var HOME_AREAS = [
  { id: 'besprechung', icon: 'mic', name: 'Besprechung mitschreiben', text: 'Nimm eine Besprechung auf; ein Chat fasst sie danach zusammen.',
    shown: function () { return !!(state.meeting && state.meeting.available); } },
  { id: 'autos', icon: 'clock', name: 'Automationen', text: 'Laufen nach Plan; jeder Lauf ist ein Chat.' },
  { id: 'boards', icon: 'chart', name: 'KI-Applikationen', text: 'Starte fertige Agenten und sieh dir Auswertungen an.',
    shown: function () { return boardsShown() || appAgents().length > 0; } },
  { id: 'agents', icon: 'spark', name: 'Agenten', text: 'Erstelle eigene Agenten für Aufgaben, die oft wiederkommen.' },
  { id: 'wissens', icon: 'book', name: 'Wissen', text: 'Sammle Dokumente, auf die sich deine Chats stützen.' },
  { id: 'uebersetzungen', icon: 'translate', name: 'Übersetzungen', text: 'Übersetze Texte und Dokumente oder lass sie verbessern.',
    shown: function () { return !!(state.ue && state.ue.installed); } }
];
function homeAreas() { return HOME_AREAS.filter(function (a) { return !a.shown || a.shown(); }); }
function homeCard(a) {
  return '<button type="button" class="welcome-card" ' + (a.id === 'besprechung' ? 'data-home-meeting' : 'data-go="' + a.id + '"') + '>' +
    '<span class="welcome-ic">' + icon(a.icon) + '</span><span class="welcome-card-text"><b>' + esc(a.name) + '</b><span>' + esc(a.text) + '</span></span></button>';
}

// The start page's two lists (operator, 26.12.2026): the chats used last, to go on with, and the places
// a new chat can start in – the projects (default first, then those used last), the folders used last,
// any other folder, a new project. Attributes of their own: [data-chat] is the left list's.
var HOME_CHATS = 6, HOME_PROJECTS = 3, HOME_FOLDERS = 2; // all in sight in a window of usual size
function homeRow(attr, ic, title, sub, side) {
  return '<button type="button" class="home-row" ' + attr + '><span class="welcome-ic">' + icon(ic) + '</span>' +
    '<span class="home-main"><b>' + esc(title) + '</b>' + (sub ? '<span>' + sub + '</span>' : '') + '</span>' + (side || '') + '</button>';
}
function homeChats() {
  return (state.chats || []).filter(function (c) { return c.title && c.id !== state.fresh; })
    .sort(function (x, y) { return y.updated - x.updated; }).slice(0, HOME_CHATS);
}
function homeChatRow(c) {
  var p = proById(c.project), sub = c.state === 'waiting' ? '<span class="text-warn">' + esc(c.ask || 'Wartet auf dich') + '</span>'
    : c.state === 'busy' ? '<span class="text-info">arbeitet …</span>' : esc(p ? p.name : lastPart(c.directory));
  return homeRow('data-home-chat="' + esc(c.id) + '"', 'chat', chatTitle(c), sub, '<span class="home-side">' + esc(rel(c.updated)) + '</span>');
}
function homeProjects() {
  var used = {};
  (state.chats || []).forEach(function (c) { if (c.project) used[c.project] = Math.max(used[c.project] || 0, c.updated); });
  return (state.projects || []).slice().sort(function (x, y) {
    return (y.id === state.defProject) - (x.id === state.defProject) || (used[y.id] || 0) - (used[x.id] || 0) || x.name.localeCompare(y.name, 'de');
  });
}
// one project more than fits is shown itself instead of »1 weiteres«
function homeShown(pros) { return pros.length <= HOME_PROJECTS + 1 ? pros.length : HOME_PROJECTS; }
function homeStarts() {
  var pros = homeProjects(), shown = homeShown(pros), more = pros.length - shown;
  return pros.slice(0, shown).map(function (p) {
    var n = (state.chats || []).filter(function (c) { return c.project === p.id; }).length;
    return homeRow('data-home-pro="' + esc(p.id) + '"', 'project', p.name, esc(p.beschreibung || (n ? proCount(n) : 'Noch keine Chats')),
      p.id === state.defProject ? '<span class="pill pill-muted">Standard</span>' : '');
  }).join('') + (more > 0 ? '<button type="button" class="home-row home-more" data-home-pros>' + more + ' weitere Projekte …</button>' : '') +
    // a project's own folder stands above already, as the project (Beta 312)
    outsideFolders().filter(function (d) { return !pros.some(function (p) { return p.ordner && p.ordner.toLowerCase() === d.toLowerCase(); }); }).slice(0, HOME_FOLDERS).map(function (d) { return homeRow('data-home-dir="' + esc(d) + '"', 'folder', lastPart(d), esc(shortPath(d))); }).join('');
}
// all the lists and cards depend on, in one text: another one, and the page is drawn anew (drawSide)
function homeSig() {
  return homeAreas().map(function (a) { return a.id; }).join() + '|' + newChatPlace() + '|' + homeChats().map(homeChatRow).join('') + '|' + homeStarts();
}

// The start page: the greeting of the empty chat (hello.js, hello.css) – the theme's picture,
// »Guten Morgen, Anna« (the name of hello.go, as in the chat) and a quiet line –, »Neuer Chat« where
// new chats begin, and the two lists. Before the first chat there is nothing to go on with: a card for
// every area (HOME_AREAS) shows what there is; later the left list is enough for that.
function homePage() {
  var h = window.brainHello, g = h.greeting(new Date().getHours(), helloState.name, 'home'), areas = homeAreas(), chats = homeChats();
  drawHome.sig = homeSig();
  return '<div class="welcome"><div class="hello-art" aria-hidden="true" data-look="' + esc(lookNow()) + '">' + h.art(lookNow()) + '</div>' +
    '<h1 class="welcome-hello">' + esc(g.title) + '</h1><p class="welcome-sub">' + esc(g.sub) + '</p>' +
    '<div class="welcome-actions"><button class="btn btn-primary btn-lg" data-act-new>' + icon('plus') + 'Neuer Chat</button></div>' +
    '<p class="welcome-dir">' + (proById(state.defProject) ? 'Projekt: <b>' + esc(newChatPlace()) : 'Ordner: <b>' + esc(shortPath(state.dir || state.home))) + '</b></p>' +
    '<div class="home-lists' + (chats.length ? '' : ' one') + '">' +
    (chats.length ? '<section aria-label="Weitermachen"><h2>Weitermachen</h2><div class="home-list">' + chats.map(homeChatRow).join('') + '</div></section>' : '') +
    '<section aria-label="Neuer Chat in"><h2>Neuer Chat in …</h2><div class="home-list">' + homeStarts() +
    '<div class="home-foot"><button type="button" class="home-row" data-act-dir>' + icon('folder-plus') + 'Anderer Ordner …</button>' +
    '<button type="button" class="home-row" data-home-newpro>' + icon('plus') + 'Neues Projekt …</button></div></div></section></div>' +
    (state.chats && !chats.length ? '<nav class="welcome-hints" aria-label="Bereiche" style="--cols:' + homeCols(areas.length) + '">' + areas.map(homeCard).join('') + '</nav>' : '') + '</div>';
}
function bindHome(main) {
  var on = function (sel, act) {
    main.querySelectorAll('[' + sel + ']').forEach(function (b) { b.onclick = function () { act(b.getAttribute(sel), b); }; });
  };
  on('data-home-meeting', function () { meetingOpen(); });
  on('data-home-chat', function (id) { go({ kind: 'chat', id: id }); });
  on('data-home-pro', function (id) { newChat(id); });
  on('data-home-dir', function (d) { setDir(d); newChat(''); });
  on('data-home-newpro', function () { proEdit({}); });
  on('data-home-pros', function (_, b) {
    var pros = homeProjects();
    popup(b, [{ head: 'Neuer Chat im Projekt …' }].concat(pros.slice(homeShown(pros)).map(function (p) {
      return { label: p.name, icon: 'project', act: function () { newChat(p.id); } };
    })));
  });
}
// drawn anew (a new state, the name, the agents loaded …): the picture moving already stays (as long as
// the theme is the same), and the fade-in goes on where it was instead of starting again
function drawHome() {
  var main = $('main'), old = main.querySelector('.welcome'), oldArt = old && old.querySelector('.hello-art');
  if (!old) drawHome.at = Date.now();
  var at = old && old.contains(document.activeElement) ? Array.prototype.indexOf.call(old.querySelectorAll('button'), document.activeElement) : -1;
  main.innerHTML = homePage();
  var now = main.querySelector('.welcome'), art = now.querySelector('.hello-art');
  if (old) now.style.animationDelay = -(Date.now() - (drawHome.at || 0)) + 'ms';
  if (oldArt && oldArt.getAttribute('data-look') === art.getAttribute('data-look')) art.replaceWith(oldArt);
  bindPage();
  bindHome(main);
  if (at >= 0 && now.querySelectorAll('button')[at]) now.querySelectorAll('button')[at].focus({ preventScroll: true });
}
// the columns of the cards: rows as even as can be (5 or 6 cards in threes, 7 or 8 in fours); a narrow
// window takes fewer (app.css)
function homeCols(n) { return n <= 4 ? Math.max(n, 2) : n <= 6 ? 3 : 4; }
function redrawHome() {
  if ($('main').classList.contains('hidden') || !$('main').querySelector('.welcome') || afterPress($('main'), redrawHome)) return;
  if (!$('popup')) drawHome(); // a menu open on the page keeps its place; the next drawing of the list asks again
}
// a new hour (»Guten Tag« → »Guten Abend«) and a new theme (also one the service sends late)
setInterval(function () {
  var t = $('main').querySelector('.welcome-hello');
  if (t && t.textContent !== window.brainHello.greeting(new Date().getHours(), helloState.name, 'home').title) redrawHome();
}, 60000);
if (window.MutationObserver) new MutationObserver(redrawHome).observe(document.documentElement, { attributes: true, attributeFilter: ['data-theme'] });

// ---- automations ---------------------------------------------------------------------------

var WEEKDAYS = ['So', 'Mo', 'Di', 'Mi', 'Do', 'Fr', 'Sa'];
// cronText: a plan in words – »täglich um 07:00«, »Mo–Fr jede volle Stunde von 8 bis 18 Uhr«,
// »alle 15 Minuten«; what it cannot say plainly is »nach eigenem Plan«.
function cronDays(field) {
  if (field === '*') return '';
  if (!/^[0-7,-]+$/.test(field)) return null;
  return field.split(',').map(function (d) {
    var r = d.split('-');
    return r.length === 2 ? WEEKDAYS[+r[0] % 7] + '–' + WEEKDAYS[+r[1] % 7] : WEEKDAYS[+d % 7];
  }).join(', ');
}
function cronText(cron) {
  // Several plans (fixed times with different minutes): the times together.
  var parts = String(cron || '').split(';').map(function (x) { return x.trim(); }).filter(Boolean);
  if (parts.length > 1) {
    var f0 = parts.map(function (x) { return x.split(/\s+/); });
    if (f0.every(function (f) { return f.length === 5 && /^\d+$/.test(f[0]) && /^\d+(,\d+)*$/.test(f[1]) && f[2] === '*' && f[3] === '*' && f[4] === f0[0][4]; })) {
      var times = [];
      f0.forEach(function (f) { f[1].split(',').forEach(function (h) { times.push(('0' + h).slice(-2) + ':' + ('0' + f[0]).slice(-2)); }); });
      var d = cronDays(f0[0][4]);
      return (d ? d + ' um ' : 'täglich um ') + times.sort().join(', ');
    }
    return 'nach eigenem Plan';
  }
  var f = String(cron || '').trim().split(/\s+/);
  if (f.length !== 5 || f[2] !== '*' || f[3] !== '*') return 'nach eigenem Plan';
  var days = cronDays(f[4]), m = f[0], h = f[1], part = null, two = function (n) { return ('0' + n).slice(-2); };
  var rangeH = /^(\d+)-(\d+)\/(\d+)$/.exec(h);
  var range = /^(\d+)-(\d+)$/.exec(h) || rangeH, every = /^(?:\*|0)\/(\d+)$/.exec(m), everyH = /^(?:\*|0)\/(\d+)$/.exec(h);
  var span = range ? ' von ' + (+range[1]) + ' bis ' + (+range[2]) + ' Uhr' : '';
  if (/^\d+$/.test(m) && /^\d+$/.test(h)) part = 'um ' + two(h) + ':' + two(m);
  else if (/^\d+$/.test(m) && /^\d+(,\d+)+$/.test(h)) part = 'um ' + h.split(',').map(function (x) { return two(x) + ':' + two(m); }).join(', ');
  else if (/^\d+$/.test(m) && (h === '*' || range) && !rangeH) part = (+m === 0 ? 'jede volle Stunde' : 'stündlich um :' + two(m)) + span;
  else if (every && (h === '*' || range) && !rangeH) part = 'alle ' + every[1] + ' Minuten' + span;
  else if (m === '0,30' && (h === '*' || range)) part = 'alle 30 Minuten' + span;
  else if (m === '*' && (h === '*' || range)) part = 'jede Minute' + span;
  else if (/^\d+$/.test(m) && everyH) part = 'alle ' + everyH[1] + ' Stunden';
  else if (/^\d+$/.test(m) && rangeH) part = 'alle ' + rangeH[3] + ' Stunden' + span;
  if (part === null || days === null) return 'nach eigenem Plan';
  if (!days) return part.indexOf('um ') === 0 ? 'täglich ' + part : part;
  return days + ' ' + part;
}
function autoById(id) { return (state.autos || []).filter(function (x) { return x.id === id; })[0]; }
function autosPage() {
  var list = state.autos ? sortedAutos() : null;
  var body = list === null ? '<div class="loading small"><div class="spinner"></div></div>'
    : state.autosError ? '<div class="callout err">' + icon('alert') + '<span>' + esc(state.autosError) + '</span></div>'
    : !list.length ? '<div class="empty-card">' + tile('clock', 'violet') + '<div><b>Keine Automationen</b></div></div>'
    : '<div class="card list-card">' + list.map(function (x) {
      var def = x.agent ? agentDef(x.agent) : null;
      return '<button class="list-row" data-auto="' + esc(x.id) + '">' + (def ? agentIcon(def, 34) : tile('clock', 'violet')) +
        '<span class="list-main"><b>' + esc(x.name) + '</b><span class="muted">' + esc(autoTrigger(x)) + (autoFailed(x) ? ' · <span class="text-err">' + esc(failReason(x) || 'letzter Lauf fehlgeschlagen') + '</span>' : '') + '</span></span>' +
        '<span class="list-side">' + (x.status === 'active' && x.next ? '<span class="muted">nächster Lauf</span><b>' + esc(until(x.next)) + '</b>' : autoWhen(x)) + '</span>' + icon('chevron') + '</button>';
    }).join('') + '</div>';
  return pageHead('Automationen', '', '<button class="btn" data-go="history">' + icon('history') + 'Alle Läufe</button>') + body;
}
function autoPage(id) {
  var x = autoById(id);
  if (!x) return pageHead('Automation', '') + (state.autos === null ? '<div class="loading small"><div class="spinner"></div></div>' : '<div class="callout">Diese Automation gibt es nicht mehr.</div>');
  var def = x.agent ? agentDef(x.agent) : null;
  var actions = '';
  if ((x.managed || x.execution) && x.kind === 'cron') actions += '<button class="btn btn-primary" data-auto-act="run">' + icon('play') + 'Jetzt ausführen</button>';
  if (x.execution) actions += '<button class="btn" data-exec-edit="' + esc(x.execution) + '">' + icon('pencil') + 'Ändern</button>';
  if (!x.managed) actions += '<button class="btn btn-danger" data-auto-del>Löschen</button>';
  if (!x.managed && x.status !== 'done') actions += '<button class="btn" data-auto-act="' + (x.status === 'paused' ? 'resume' : 'pause') + '">' + icon(x.status === 'paused' ? 'play' : 'pause') + (x.status === 'paused' ? 'Fortsetzen' : 'Pausieren') + '</button>';
  var rows = [
    ['Wann', esc(x.cron ? 'Regelmäßig: ' + cronText(x.cron) : x.kind === 'event' ? 'Bei einem Ereignis' : x.when || '–')],
    ['Nächster Lauf', x.status === 'active' ? (x.next ? esc(until(x.next)) : x.kind === 'event' ? 'beim nächsten Ereignis' : '–') : x.status === 'paused' ? 'pausiert' : 'erledigt'],
    ['Zuletzt', x.last ? esc(new Date(x.last).toLocaleString('de-DE', { dateStyle: 'medium', timeStyle: 'short' })) + (x.last_outcome === 'failed' ? ' <span class="pill pill-err">fehlgeschlagen</span>' : '') : 'noch nie'],
    ['Läufe', esc(String(x.run_count || 0))],
  ];
  if (def) rows.unshift(['Agent', '<span class="inline-agent">' + agentIcon(def, 18) + esc(def.name) + '</span>']);
  if (x.managed) rows.push(['Geplant', 'von der IT']);
  if (x.execution) rows.push(['Geplant', 'von dir']);
  var runs = (x.runs || []);
  var failed = x.output || (autoFailed(x) && runs[0] && runs[0].error);
  return pageHead(esc(x.name), esc(autoTrigger(x)), actions, def ? agentIcon(def, 44) : tile('clock', 'violet')) +
    (failed ? '<div class="card"><h2>Letzter Fehler</h2><div class="run-reply err-text">' + esc(x.output || runs[0].error) + '</div></div>' : '') +
    '<div class="card"><h2>Plan</h2><div class="rows">' + rows.map(function (r) {
      return '<div class="row"><span class="row-label">' + r[0] + '</span><span class="row-value">' + r[1] + '</span></div>';
    }).join('') + '</div></div>' +
    '<div class="card list-card"><h2 class="pad">Letzte Läufe</h2>' + (runs.length ? runs.map(runLine).join('')
      : '<div class="empty pad">' + (x.managed || x.execution ? 'Auf diesem Gerät noch nicht gelaufen.' : 'Noch keine Läufe.') + '</div>') + '</div>';
}
var STATES = { running: ['Läuft', 'pill-info'], waiting: ['Wartet auf Freigabe', 'pill-warn'], done: ['Fertig', 'pill-ok'], failed: ['Fehlgeschlagen', 'pill-err'], stopped: ['Abgebrochen', 'pill-muted'] };
var TRIGGERS = { schedule: 'Regelmäßig', event: 'Bei Ereignis', test: 'Ausprobiert' };
function runLine(r) {
  var st = STATES[r.state] || [r.state, 'pill-muted'];
  return '<button class="list-row" data-open-chat="' + esc(r.session_id) + '"><span class="pill ' + st[1] + ' fixed">' + esc(st[0]) + '</span>' +
    '<span class="list-main"><b>' + esc(r.title || r.name) + '</b><span class="muted">' + esc(when(r.started)) + (r.error ? ' · ' + esc(r.error) : '') + '</span></span>' +
    '<span class="list-side muted">Chat öffnen</span>' + icon('chevron') + '</button>';
}

// ---- agents --------------------------------------------------------------------------------

function agentsPage() {
  var groups = state.agents ? agentGroups(true) : null;
  var body = groups === null ? '<div class="loading small"><div class="spinner"></div></div>'
    : (state.agentsError ? '<div class="callout warn">' + icon('alert') + '<span>' + esc(state.agentsError) + '</span></div>' : '') +
      (!groups.length ? '<div class="empty-card">' + tile('spark', 'teal') + '<div><b>Noch keine Agenten</b></div></div>'
      : groups.map(function (g) {
        return '<div class="agent-cat"><span class="cat-dot" style="background:' + esc((g.cat && g.cat.color) || 'var(--cat-default)') + '"></span>' + esc(g.cat ? g.cat.name : 'Weitere') +
          (g.cat && g.cat.description ? ' <span class="muted">– ' + esc(g.cat.description) + '</span>' : '') + '</div>' +
          '<div class="agents">' + g.list.map(agentCard).join('') + '</div>';
      }).join(''));
  return pageHead('Agenten', '', '<button class="btn" data-go="mine">' + icon('pencil') + 'Eigene Agenten</button><button class="btn" data-go="history">' + icon('history') + 'Alle Läufe</button>') + body;
}
function agentCard(a) {
  var run = a.run || {}, mode = run.mode || 'manual';
  var badges = (a.draft ? '<span class="pill pill-warn">Test</span>' : '') +
    (mode === 'schedule' && run.schedule ? '<span class="pill pill-muted">' + icon('clock') + esc(cronText(run.schedule.cron)) + '</span>' : '') +
    (mode === 'event' && run.event ? '<span class="pill pill-muted">' + icon('bell') + 'bei Ereignis</span>' : '');
  return '<button class="agent-card" data-agent="' + esc(agentKey(a)) + '">' + agentIcon(a, 40) +
    '<div><div class="agent-name">' + esc(a.name) + '</div>' + (badges ? '<div class="agent-badges">' + badges + '</div>' : '') +
    '<div class="agent-desc">' + esc(a.description || '') + '</div></div></button>';
}
function startable(a) { var r = a.run || {}; return !r.mode || r.mode === 'manual' || r.manual; }
function agentPage(id) {
  var a = agentDef(id);
  if (!a) return pageHead('Agent', '') + (state.agents === null ? '<div class="loading small"><div class="spinner"></div></div>' : '<div class="callout">Dieser Agent ist nicht mehr freigegeben.</div>');
  var cat = categoryOf(a);
  var sub = (cat ? '<span class="cat-dot" style="background:' + esc(cat.color || 'var(--cat-default)') + '"></span>' + esc(cat.name) : 'Spezialisierter Agent') + (a.draft ? ' · <span class="pill pill-warn">Testversion</span>' : '');
  var head = pageHead(esc(a.name), sub, agentActions(a), agentIcon(a, 48));
  if (!startable(a)) {
    var auto = (state.autos || []).filter(function (x) { return x.agent === a.id; })[0];
    return head + '<div class="card"><p class="lead" style="margin:0 0 12px">' + esc(a.description || '') + '</p>' +
      '<div class="callout">' + icon('clock') + '<span>Dieser Agent läuft automatisch' + (a.run && a.run.schedule ? ' (' + esc(cronText(a.run.schedule.cron)) + ')' : a.run && a.run.event ? ' bei einem Ereignis' : '') + '.</span></div>' +
      (auto ? '<button class="btn" data-auto="' + esc(auto.id) + '">' + icon('clock') + 'Zur Automation</button>' : '') + '</div>' + executionsCard(a);
  }
  var fields = (a.inputs || []).map(function (f) {
    var fid = 'af-' + f.id, req = f.required ? ' <span class="text-err">*</span>' : ' <span class="muted">(optional)</span>';
    var value = f.default || '', control;
    if (f.type === 'select') {
      control = '<select id="' + fid + '">' + (f.required ? '' : '<option value="">–</option>') + (f.options || []).map(function (o) {
        return '<option value="' + esc(o.value) + '"' + (o.value === value ? ' selected' : '') + '>' + esc(o.label) + '</option>';
      }).join('') + '</select>';
    } else if (f.type === 'textarea') {
      control = '<textarea id="' + fid + '" rows="4" placeholder="' + esc(f.placeholder || '') + '">' + esc(value) + '</textarea>';
    } else if (f.type === 'folder' || f.type === 'file') {
      control = '<div class="input-wrap"><input type="text" id="' + fid + '" value="' + esc(value) + '" placeholder="' + esc(f.placeholder || '') + '" spellcheck="false">' +
        '<button class="btn btn-sm" data-pick="' + esc(f.type) + '" data-for="' + fid + '">Wählen …</button></div>';
    } else {
      control = '<input type="' + (f.type === 'date' ? 'date' : 'text') + '" id="' + fid + '" value="' + esc(value) + '" placeholder="' + esc(f.placeholder || '') + '" autocomplete="off">';
    }
    return '<div class="field"><label for="' + fid + '">' + esc(f.label) + req + '</label>' + control +
      '<div class="hint" id="' + fid + '-hint">' + esc(f.hint || '') + '</div></div>';
  }).join('');
  var recent = (state.runs || []).filter(function (r) { return r.agent === agentKey(a); }).slice(0, 5);
  return head + '<div class="card form-card"><p class="lead">' + esc(a.description || '') + '</p>' + fields +
    '<div class="callout err hidden" id="af-err"></div>' +
    '<div class="form-foot"><span></span>' +
    '<button class="btn btn-primary btn-lg" id="af-go">' + icon('play') + 'Starten</button></div></div>' +
    executionsCard(a) + (recent.length ? '<div class="card list-card"><h2 class="pad">Zuletzt</h2>' + recent.map(runLine).join('') + '</div>' : '');
}
function bindAgentPage(id) {
  bindPage();
  var a = agentDef(id);
  if (a) bindAgentActions(a);
  if (!a || !$('af-go')) return;
  document.querySelectorAll('[data-pick]').forEach(function (b) {
    b.onclick = function () {
      b.disabled = true;
      choose(b.dataset.pick).then(function (v) { if (v) $(b.dataset.for).value = v; })
        .catch(function (e) { toast(e.message); }).then(function () { b.disabled = false; });
    };
  });
  var first = document.querySelector('#main .form-card input, #main .form-card textarea');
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
    var b = $('af-go');
    b.disabled = true;
    b.innerHTML = '<span class="spinner small light"></span> Startet …';
    api('POST', 'agents/run', { id: agentKey(a), values: values }).then(function (run) {
      state.runs = [run].concat((state.runs || []).filter(function (r) { return r.id !== run.id; }));
      openRunChat(run);
    }).catch(function (e) {
      $('af-err').textContent = e.message;
      $('af-err').classList.remove('hidden');
      b.disabled = false;
      b.innerHTML = icon('play') + 'Starten';
    });
  };
}
// A run that was just started: its chat comes at once, before the list knows it.
function openRunChat(run) {
  if (state.chats && !state.chats.some(function (c) { return c.id === run.session_id; })) {
    state.chats.unshift({ id: run.session_id, title: run.title, directory: run.directory, updated: Date.now(), state: 'busy', agent: run.agent });
  }
  go({ kind: 'chat', id: run.session_id });
  loadChats();
}

function bindPage() {
  var main = $('main');
  bindGo(main);
  main.querySelectorAll('[data-auto]').forEach(function (b) { b.onclick = function () { go({ kind: 'auto', id: b.dataset.auto }); }; });
  main.querySelectorAll('[data-agent]').forEach(function (b) { b.onclick = function () { go({ kind: 'agent', id: b.dataset.agent }); }; });
  main.querySelectorAll('[data-open-chat]').forEach(function (b) {
    b.onclick = function () { if (b.dataset.openChat) go({ kind: 'chat', id: b.dataset.openChat }); };
  });
  main.querySelectorAll('[data-exec-edit]').forEach(function (b) {
    b.onclick = function () { var x = execById(b.dataset.execEdit); if (x) execSheet(x.agent, x); else toast('Diese Ausführung gibt es nicht mehr.'); };
  });
  var del = main.querySelector('[data-auto-del]');
  if (del) del.onclick = function () {
    if (!del.dataset.sure) { del.dataset.sure = '1'; del.textContent = 'Wirklich löschen?'; return; }
    del.disabled = true;
    api('POST', 'automations/delete', { id: state.view.id }).then(function () {
      toast('Gelöscht.'); loadAutos(); loadLocal(); go({ kind: 'autos' });
    }).catch(function (e) { toast(e.message); del.disabled = false; });
  };
  main.querySelectorAll('[data-auto-act]').forEach(function (b) {
    b.onclick = function () {
      var act = b.dataset.autoAct;
      b.disabled = true;
      api('POST', 'automations/' + act, { id: state.view.id }).then(function (res) {
        if (act === 'run') openRunChat(res);
        else { toast(act === 'pause' ? 'Automation pausiert.' : 'Automation läuft wieder.'); loadAutos(); }
      }).catch(function (e) { toast(e.message); b.disabled = false; });
    };
  });
  var n = main.querySelector('[data-act-new]');
  if (n) n.onclick = function () { newChat(); };
  var d = main.querySelector('[data-act-dir]');
  if (d) d.onclick = function () { choose('folder').then(function (x) { if (x) { setDir(x); newChat(''); } }).catch(function (e) { toast(e.message); }); };
}

// ---- the chat: opencode's interface in a frame ------------------------------------------------

// project: the one the chat starts in; '' none; nothing given: the default project, if there is one
// (the service knows it, also before the list is loaded).
function newChat(project) {
  if (newChat.busy) return;
  newChat.busy = true;
  var dir = state.dir;
  if (project === undefined) project = 'standard';
  api('POST', 'chat/new', { dir: dir, project: project }).catch(function (e) {
    // The remembered folder is gone (moved, deleted): the new chat starts in the personal folder.
    if (!dir || (project && (project !== 'standard' || state.defProject))) throw e;
    setDir('');
    toast('Ordner nicht mehr da – der Chat bekommt einen eigenen Ordner');
    return api('POST', 'chat/new', { dir: '' });
  }).then(function (res) {
    // the empty chat before it goes: go() below looks only at the newest one
    var old = state.fresh;
    state.fresh = res.id;
    if (old && old !== res.id) {
      state.chats = (state.chats || []).filter(function (c) { return c.id !== old || c.title; });
      api('POST', 'chat/discard', { id: old }).then(loadChats).catch(function () { /* stays */ });
    }
    if (state.chats) state.chats.unshift({ id: res.id, title: '', directory: res.directory || state.dir || state.home, project: res.project || '', updated: Date.now(), state: 'idle' });
    if (res.project) store('open.pro.' + res.project, '1');
    if (res.hinweise && res.hinweise.length) toast(res.hinweise.join(' '), 9000);
    go({ kind: 'chat', id: res.id, focus: true });
    loadChats();
  }).catch(function (e) { toast(e.message); }).then(function () { newChat.busy = false; });
}

// The chat's folder above it: a click offers the recent folders and any other.
function drawChatBar(id) {
  var c = (state.chats || []).filter(function (x) { return x.id === id; })[0];
  var bar = $('chat-bar');
  if (!c) { bar.innerHTML = ''; return; }
  bar.innerHTML = '';
  proBarButton(bar, c); // its project (projekte.js), then its folder
  bar.insertAdjacentHTML('beforeend', '<button class="chat-dir" id="chat-dir" title="' + esc(shortPath(c.directory)) + '">' + icon('folder') + '<span>' + esc(lastPart(c.directory)) + '</span>' + icon('chevron') + '</button>');
  $('chat-dir').onclick = function () { chatFolderMenu($('chat-dir'), c); };
  piiBarButton(bar, c.id);
  secBarButton(bar, c.id);
  // »Belege« beside them, and the markers under the answers of this chat (belege.js)
  belBarButton(bar, c.id);
  capBarButtons(bar, c);
  wissenBarButton(bar, c);
  subBarButton(bar, c.id);
  feedbackBarButton(bar, c.id);
  bchatBar();
  meterBar(bar, c);
  barWatch();
}
function chatFolderMenu(anchor, c) {
  // the chat's own folder first, then outside folders only: no »Eigener Ordner je Chat« (that is how
  // a new chat starts, not a place) and no other chat's own folder
  var cur = c.directory || state.home;
  var dirs = outsideFolders().filter(function (d) { return d !== cur; });
  // the chat's own folder is always the first row (also the personal folder of an older chat: the
  // row's »⋯« opens it)
  if (cur) dirs.unshift(cur);
  // with the chat's results and helper files, when it has some: asked once (chat_umzug.go)
  var move = function (d, files) {
    if (d === cur) return;
    api('POST', 'chat/move', { id: c.id, dir: d, files: files || '' }).then(function (res) {
      if (res && res.ask) { chatMoveAsk(c, d, res.ask, move); return; }
      if ($('mv-take')) closeSheet();
      rememberFolder(cur); rememberFolder(d);
      c.directory = d;
      drawChatBar(c.id);
      toast('Ordner: ' + shortPath(d) + (res && res.problem ? ' – ' + res.problem : ''));
      loadChats();
    }).catch(function (e) { if ($('mv-take')) $('mv-take').disabled = $('mv-leave').disabled = false; toast(e.message); });
  };
  var show = function (d) {
    if (d === cur) { chatCall('folder', c); return; }
    api('POST', 'chat/folders', { id: c.id, dir: d, open: true }).catch(function (e) { toast(e.message); });
  };
  var row = function (d) {
    var label = d === state.home ? 'Persönlicher Ordner' : shortPath(d);
    return { label: label, icon: 'folder', check: d === cur, act: function () { move(d); }, more: [
      { head: label },
      { label: 'Ordner öffnen', icon: 'folder-open', act: function () { show(d); } },
      { label: 'Als Arbeitsordner verwenden', icon: 'folder', check: d === cur, disabled: d === cur, act: function () { move(d); } }] };
  };
  // The chat's folder with its results and helper files right below it, a line, the other folders,
  // a line, the further folders of this chat (operator's order, 2026-12-20).
  var others = dirs.filter(function (d) { return d !== cur; }).slice(0, 8);
  var build = function (res) {
    var items = [{ head: 'Ordner des Chats' }];
    if (cur) items.push(row(cur));
    // the chat's results and its helper files (ordner_chat_orte.go); one not there yet is greyed out
    var places = (res && res.places) || null;
    if (places) {
      [['results', 'Ergebnisse öffnen', 'file', places.results, places.resultsExists],
        ['work', 'Arbeitsdateien öffnen', 'wrench', places.work, places.workExists]].forEach(function (p) {
        items.push({ label: p[1], icon: p[2], title: p[3] ? shortPath(p[3]) : '', disabled: !p[4], muted: !p[4], note: p[4] ? '' : 'noch keine',
          act: function () { api('POST', 'chat/folders', { id: c.id, place: p[0] }).catch(function (e) { toast(e.message); }); } });
      });
    }
    items.push({ sep: true });
    others.forEach(function (d) { items.push(row(d)); });
    items.push({ label: 'Anderer Ordner …', icon: 'folder-plus', act: function () {
      choose('folder').then(function (d) { if (d) move(d); }).catch(function (e) { toast(e.message); });
    } });
    if (!res) return items;
    // Further folders this chat may use (ordner_chat.go); everything else stays closed to it. One
    // switched off stays in the list, muted, and is closed like the rest until it is switched on.
    var extra = res.folders || [];
    items.push({ sep: true }, { head: 'Weitere Ordner für diesen Chat' });
    extra.forEach(function (f) {
      items.push({ label: shortPath(f.path) + (f.write ? '' : ' · nur lesen') + (f.flat ? ' · ohne Unterordner' : ''), icon: 'folder',
        muted: !!f.off, note: f.off ? 'aus' : '', act: function () { chatFolderEdit(anchor, c, f); }, more: chatFolderItems(c, f) });
    });
    if (!extra.length) items.push({ label: 'Keine – nur der Ordner des Chats', icon: 'lock', disabled: true, act: function () {} });
    items.push({ label: 'Ordner freigeben …', icon: 'folder-plus', act: function () {
      choose('folder').then(function (d) { if (d) chatFolderEdit(anchor, c, { path: d, write: true, fresh: true }); }).catch(function (e) { toast(e.message); });
    } });
    return items;
  };
  api('POST', 'chat/folders', { id: c.id }).then(function (res) {
    popup(anchor, build(res));
  }).catch(function () { popup(anchor, build(null)); });
}
// The chat moves to another folder and has results or helper files in the old one: take them along,
// or leave them there (the chat still reads them).
function chatMoveAsk(c, d, ask, move) {
  var what = ask.ergebnisse && ask.arbeitsdateien ? 'Ergebnisse und Arbeitsdateien' : ask.ergebnisse ? 'Ergebnisse' : 'Arbeitsdateien';
  sheet('<div class="sheet-head"><div class="sheet-title">Ordner wechseln</div></div>' +
    '<div class="sheet-body"><p>Dieser Chat hat schon ' + what + '. In den neuen Ordner mitnehmen?</p>' +
    '<p class="muted">Liegen lassen: Der Chat kann sie im bisherigen Ordner weiter lesen.</p></div>' +
    '<div class="sheet-foot"><div class="right"><button class="btn" id="mv-cancel">Abbrechen</button><button class="btn" id="mv-leave">Liegen lassen</button>' +
    '<button class="btn btn-primary" id="mv-take">Mitnehmen</button></div></div>');
  $('mv-cancel').onclick = closeSheet;
  $('mv-take').onclick = function () { $('mv-take').disabled = $('mv-leave').disabled = true; move(d, 'move'); };
  $('mv-leave').onclick = function () { $('mv-take').disabled = $('mv-leave').disabled = true; move(d, 'leave'); };
}
// One added folder: open it, use it or not (switched off it stays in the list), read and write or
// read only, with or without its subfolders, or no longer.
function chatFolderEdit(anchor, c, f) { popup(anchor, chatFolderItems(c, f)); }
function chatFolderItems(c, f) {
  var off = !!f.off;
  var set = function (write, flat, remove, off) {
    api('POST', 'chat/folders', { id: c.id, dir: f.path, write: write, flat: flat, remove: remove, off: off }).then(function () {
      toast(remove ? 'Nicht mehr freigegeben: ' + shortPath(f.path)
        : off ? 'Ausgeschaltet – der Chat verwendet den Ordner nicht: ' + shortPath(f.path)
        : 'Freigegeben' + (write ? '' : ', nur lesen') + (flat ? ', ohne Unterordner' : '') + ': ' + shortPath(f.path));
    }).catch(function (e) { toast(e.message); });
  };
  var flat = !!f.flat, write = f.fresh ? true : !!f.write;
  var items = [{ head: shortPath(f.path) }];
  if (!f.fresh) items.push({ label: 'Ordner öffnen', icon: 'folder-open', act: function () {
    api('POST', 'chat/folders', { id: c.id, dir: f.path, open: true }).catch(function (e) { toast(e.message); });
  } }, { label: 'Verwenden', icon: 'unlock', toggle: true, on: !off, act: function () { set(write, flat, false, !off); } }, { sep: true });
  items = items.concat([
    { label: 'Lesen und schreiben', icon: 'pencil', check: !f.fresh && write, act: function () { set(true, flat, false, off); } },
    { label: 'Nur lesen', icon: 'eye', check: !f.fresh && !write, act: function () { set(false, flat, false, off); } },
    { sep: true },
    { label: 'Mit Unterordnern', icon: 'folder', check: !f.fresh && !flat, act: function () { set(write, false, false, off); } },
    { label: 'Nur dieser Ordner, ohne Unterordner', icon: 'folder', check: !f.fresh && flat, act: function () { set(write, true, false, off); } }]);
  if (!f.fresh) items.push({ sep: true }, { label: 'Nicht mehr freigeben', icon: 'trash', danger: true, act: function () { set(false, false, true, false); } });
  return items;
}
function showChat(id) {
  drawChatBar(id);
  api('POST', 'chat/opened', { id: id }).catch(function () {});
  // The views of this chat in the panel beside it (boardchat.js).
  bchatDraw();
  bchatLoad(id);
  var f = state.frame, frame = $('chat-frame');
  var focus = !!state.view.focus;
  if (!f.base) {
    $('chat-cover').classList.remove('hidden');
    api('GET', 'chat').then(function (info) { f.base = info.base; f.key = info.key; f.frontend = info.frontend || 'opencode'; f.choice = info.choice !== false; if (isView('chat')) showChat(state.view.id); })
      .catch(function (e) { $('chat-cover').innerHTML = '<div class="muted">' + esc(e.message) + '</div>'; });
    return;
  }
  if (!frame.getAttribute('src')) {
    $('chat-cover').classList.remove('hidden');
    // the app's own chat view (chat_frontend.go) or opencode's web interface
    var to = f.frontend === 'eigen' ? '/__brain/chat?session=' + encodeURIComponent(id) : '/server/' + f.key + '/session/' + encodeURIComponent(id);
    frame.src = f.base + '/__brain/enter?t=' + encodeURIComponent(TOKEN) + '&to=' + encodeURIComponent(to);
    f.pending = focus ? id : '';
    return;
  }
  if (!f.ready) { f.pending = id; return; }
  if (f.session !== id || focus) frame.contentWindow.postMessage({ brain: 'open', session: id, focus: focus }, f.base);
}

// ---- light or dark: as the system, or as chosen under »Einstellungen« ----------------------
var SCHEMES = [['auto', 'Automatisch'], ['light', 'Hell'], ['dark', 'Dunkel']];
var darkQuery = window.matchMedia ? window.matchMedia('(prefers-color-scheme: dark)') : null;
function schemePref() { return document.documentElement.getAttribute('data-scheme-pref') || 'auto'; }
function applyScheme() {
  var p = schemePref(), dark = p === 'dark' || (p !== 'light' && darkQuery && darkQuery.matches);
  document.documentElement.setAttribute('data-scheme', dark ? 'dark' : 'light');
  var f = state.frame, frame = $('chat-frame');
  if (f && f.base && f.ready && frame && frame.contentWindow) {
    frame.contentWindow.postMessage({ brain: 'scheme', scheme: p === 'auto' ? 'system' : p, theme: lookNow() }, f.base);
  }
  // the preview pictures of the themes follow light/dark
  Array.prototype.forEach.call(document.querySelectorAll('.th-pv'), function (pv) { pv.setAttribute('data-scheme', dark ? 'dark' : 'light'); });
}
if (darkQuery && darkQuery.addEventListener) darkQuery.addEventListener('change', applyScheme);

// ---- the greeting: the first name (hello.go) for the start page and the chat view ----------------
// Asked when the window starts and again when the router's person changes (the status came later);
// the chat view's page has it already and gets it again for a frame opened anew.
var helloState = { who: null, name: '', known: false };
function loadHello() {
  var who = state.status && state.status.user ? state.status.user.display_name || '' : '';
  if (helloState.who === who) return;
  helloState.who = who;
  api('GET', 'hello').then(function (r) {
    helloState.name = (r && r.name) || '';
    helloState.known = true;
    redrawHome();
    postHello();
  }).catch(function () { /* the name stays */ });
}
function postHello() {
  var f = state.frame, frame = $('chat-frame');
  if (!helloState.known || !f || !f.base || !f.ready || !frame || !frame.contentWindow) return;
  frame.contentWindow.postMessage({ brain: 'hello', name: helloState.name }, f.base);
}

// ---- the theme: colours, fonts and the chat's shape (themes.css, themes.json, look.go) ---------
// Each theme is a block of tokens in themes.css, chosen by data-theme on <html> – here, in the chat
// view (passed on with {brain: 'scheme', theme}) and in the preview pictures below.
var lookState = { list: null, preset: 'brain', chosen: false };
function lookNow() { return document.documentElement.getAttribute('data-theme') || 'brain'; }
function loadLooks() {
  api('GET', 'look').then(function (res) {
    lookState.list = res.themes || [];
    lookState.preset = res.preset || 'brain';
    // a theme clicked in this window meanwhile wins over the answer, which may be older
    if (!lookState.chosen && res.look && res.look !== lookNow()) { document.documentElement.setAttribute('data-theme', res.look); applyScheme(); }
    drawLooks();
  }).catch(function () { /* the picker stays empty */ });
}
// the picker drawn anew from the window's theme (new elements, so WKWebView shows the outline and
// the colours at once)
function drawLooks() {
  if ($('theme-pick')) { $('theme-pick').innerHTML = lookThumbs(); bindLooks(); }
}
function lookThumbs() {
  var cur = lookNow(), scheme = document.documentElement.getAttribute('data-scheme') || 'light';
  return (lookState.list || []).map(function (t) {
    return '<button type="button" class="th' + (t.id === cur ? ' on' : '') + '" data-look="' + esc(t.id) + '" aria-pressed="' + (t.id === cur) + '">' +
      '<span class="th-pv" data-theme="' + esc(t.id) + '" data-scheme="' + scheme + '"><span class="th-s"></span>' +
      '<span class="th-m"><i class="th-u"></i><i class="th-l"></i><i class="th-a"></i></span></span>' +
      '<span class="th-lbl">' + esc(t.name) + (t.id === lookState.preset ? '<span>Vorgabe</span>' : '') + '</span></button>';
  }).join('');
}
function bindLooks() {
  Array.prototype.forEach.call(document.querySelectorAll('#theme-pick .th'), function (b) {
    b.onclick = function () {
      var id = b.getAttribute('data-look');
      lookState.chosen = true;
      document.documentElement.setAttribute('data-theme', id);
      applyScheme();
      drawLooks();
      savePref('look', id);
    };
  });
}
// The choices under »Darstellung« reach the service one after the other, in the order clicked,
// and of several clicks on the same row only the last: requests at once could overtake each
// other or overwrite each other's change in settings.json (beta 219, mac-test: »Klar«, then
// »Dunkel« came back as Graphit Dunkel). The window shows a choice at once and never waits.
var prefSave = { busy: false, queue: [] };
function savePref(path, what) {
  prefSave.queue = prefSave.queue.filter(function (q) { return q.path !== path; });
  prefSave.queue.push({ path: path, what: what });
  if (!prefSave.busy) nextPref();
}
function nextPref() {
  var q = prefSave.queue.shift();
  prefSave.busy = !!q;
  if (!q) return;
  api('POST', q.path, { what: q.what }).catch(function () { /* stays for this window */ }).then(nextPref);
}
function schemeCard() {
  var p = schemePref(), t = thinkingPref();
  return '<section class="card span2"><h2>Darstellung</h2><div class="seg" id="scheme-seg">' + SCHEMES.map(function (o) {
    return '<button type="button" data-scheme="' + o[0] + '"' + (o[0] === p ? ' class="on"' : '') + '>' + o[1] + '</button>';
  }).join('') + '</div><h2>Theme</h2><div class="theme-pick" id="theme-pick">' + lookThumbs() + '</div><h2>Denken im Chat</h2><div class="seg" id="thinking-seg">' + THINKING.map(function (o) {
    return '<button type="button" data-thinking="' + o[0] + '"' + (o[0] === t ? ' class="on"' : '') + '>' + o[1] + '</button>';
  }).join('') + '</div><div id="frontend-box"' + (state.frame.choice === false ? ' hidden' : '') + '><h2>Chat-Ansicht</h2><div class="seg" id="frontend-seg">' + FRONTENDS.map(function (o) {
    return '<button type="button" data-frontend="' + o[0] + '"' + (o[0] === (state.frame.frontend || 'opencode') ? ' class="on"' : '') + '>' + o[1] + '</button>';
  }).join('') + '</div></div></section>';
}

// ---- who draws the chat: the app's own view or opencode's (chat_frontend.go) -----------------------
// A choice only while the device still has opencode 2.5 (»choice«); from 2.6 on the own view alone.
var FRONTENDS = [['eigen', 'Neu'], ['opencode', 'Bisherige']];
function bindFrontend() {
  if (!state.frame.frontend || state.frame.choice === undefined) {
    api('GET', 'chat').then(function (info) {
      state.frame.base = info.base; state.frame.key = info.key; state.frame.frontend = info.frontend || 'opencode';
      state.frame.choice = info.choice !== false;
      if ($('frontend-box')) $('frontend-box').hidden = !state.frame.choice;
      Array.prototype.forEach.call($('frontend-seg').querySelectorAll('button'), function (x) { x.classList.toggle('on', x.getAttribute('data-frontend') === state.frame.frontend); });
    }).catch(function () { /* stays */ });
  }
  Array.prototype.forEach.call($('frontend-seg').querySelectorAll('button'), function (b) {
    b.onclick = function () {
      var what = b.getAttribute('data-frontend');
      api('POST', 'chatfrontend', { what: what }).then(function (res) {
        var f = state.frame;
        f.frontend = res.frontend || what;
        // the frame starts anew with the other view at the next chat
        f.ready = false; f.session = '';
        $('chat-frame').src = 'about:blank';
        $('chat-frame').removeAttribute('src');
        Array.prototype.forEach.call($('frontend-seg').querySelectorAll('button'), function (x) { x.classList.toggle('on', x.getAttribute('data-frontend') === f.frontend); });
      }).catch(function (e) { toast(e.message); });
    };
  });
}

// ---- the model's thinking in the chat: only the newest open (default), all open, all closed -----
var THINKING = [['current', 'Nur aktuelles aufgeklappt'], ['show', 'Aufgeklappt'], ['hide', 'Zugeklappt']];
function thinkingPref() {
  var t = document.documentElement.getAttribute('data-thinking');
  return t === 'show' || t === 'hide' ? t : 'current';
}
function applyThinking() {
  var f = state.frame, frame = $('chat-frame'), t = thinkingPref();
  if (f && f.base && f.ready && frame && frame.contentWindow) {
    frame.contentWindow.postMessage({ brain: 'thinking', show: t !== 'hide', current: t === 'current' }, f.base);
  }
}
function bindThinking() {
  Array.prototype.forEach.call($('thinking-seg').querySelectorAll('button'), function (b) {
    b.onclick = function () {
      var t = b.getAttribute('data-thinking');
      document.documentElement.setAttribute('data-thinking', t);
      applyThinking();
      Array.prototype.forEach.call($('thinking-seg').querySelectorAll('button'), function (x) { x.classList.toggle('on', x === b); });
      savePref('thinking', t);
    };
  });
}
function bindScheme() {
  Array.prototype.forEach.call($('scheme-seg').querySelectorAll('button'), function (b) {
    b.onclick = function () {
      var p = b.getAttribute('data-scheme');
      document.documentElement.setAttribute('data-scheme-pref', p);
      applyScheme();
      Array.prototype.forEach.call($('scheme-seg').querySelectorAll('button'), function (x) { x.classList.toggle('on', x === b); });
      savePref('theme', p);
    };
  });
}

// ---- new findings in new chats: »Ich entscheide« or »Automatisch schützen« ----------------------
// The default for new chats (settings.json piiChat, read by the plugin); each chat can switch in
// its bar. Not offered when the administrator decided (pii.js piiState.mode).
function piiChatCard() {
  if (!piiState.mode) return '';
  var cur = piiState.chatAuto ? 'auto' : 'ask';
  return '<section class="card span2"><h2>Neue personenbezogene Daten</h2><div class="seg" id="piichat-seg">' +
    [['ask', 'Ich entscheide'], ['auto', 'Automatisch schützen']].map(function (o) {
      return '<button type="button" data-piichat="' + o[0] + '"' + (o[0] === cur ? ' class="on"' : '') + '>' + o[1] + '</button>';
    }).join('') + '</div></section>';
}
function bindPiiChat() {
  // the default may have changed elsewhere since the window loaded it (another window, the chat's
  // bar, a script): shown as stored when the page opens (Beta 262, win-test: stale »Automatisch«)
  api('GET', 'pii').then(function (res) {
    piiState.chatAuto = Boolean(res.chatAuto);
    var seg = $('piichat-seg');
    if (!seg) return;
    var cur = piiState.chatAuto ? 'auto' : 'ask';
    Array.prototype.forEach.call(seg.querySelectorAll('button'), function (x) { x.classList.toggle('on', x.getAttribute('data-piichat') === cur); });
  }).catch(function () { /* the shown value stays */ });
  Array.prototype.forEach.call($('piichat-seg').querySelectorAll('button'), function (b) {
    b.onclick = function () {
      var what = b.getAttribute('data-piichat');
      api('POST', 'piichat', { what: what }).then(function (res) {
        piiState.chatAuto = Boolean(res.chatAuto);
        Array.prototype.forEach.call($('piichat-seg').querySelectorAll('button'), function (x) { x.classList.toggle('on', x === b); });
      }).catch(function (e) { toast(e.message); });
    };
  });
}

// ---- the base folder of projects and chats (basisordner.go): in the settings and in the setup -------
function baseCard() { return '<section class="card span2"><h2>Ordner für Projekte und Chats</h2><div id="base-card">' + baseHtml() + '</div></section>'; }
function baseHtml() {
  var b = state.base;
  if (!b) return '<div class="muted">…</div>';
  return '<div class="pro-row"><span class="pro-path" id="base-path">' + icon('folder') + '<span>' + esc(shortPath(b.ordner)) + '</span></span>' +
    (b.eigen ? '<button class="btn btn-sm" id="base-std">Vorgabe verwenden</button>' : '') + '<button class="btn btn-sm" id="base-pick">Wählen …</button></div>' +
    (b.erreichbar ? '' : '<div class="callout warn">' + icon('alert') + '<span>Der Ordner ist gerade nicht erreichbar. Neue Chats brauchen ihn.</span></div>') +
    '<div class="muted">Neue Projekte und Chats bekommen ihre Ordner hier. Vorhandene bleiben, wo sie sind.</div>';
}
function bindBase(box) {
  var show = function (b) { state.base = b; if (box.isConnected) { box.innerHTML = baseHtml(); bindBase(box); } };
  if (!state.base) { api('GET', 'basisordner').then(show).catch(function (e) { box.textContent = e.message; }); return; }
  var set = function (dir) { api('POST', 'basisordner', { dir: dir }).then(function (b) { show(b); toast('Neue Projekte und Chats kommen in ' + shortPath(b.ordner) + '.'); loadChats(); }).catch(function (e) { toast(e.message, 9000); }); };
  box.querySelector('#base-pick').onclick = function () { choose('folder').then(function (d) { if (d) set(d); }).catch(function (e) { toast(e.message); }); };
  var std = box.querySelector('#base-std');
  if (std) std.onclick = function () { set(''); };
}

// ---- »Belege automatisch prüfen«: Immer, Bei Recherchen (default), Aus (belege_schalter.go); each
// chat switches in the popover of its button »Belege«
var BELEGE_VORGABE = [['immer', 'Immer'], ['recherche', 'Bei Recherchen'], ['aus', 'Aus']];
function belegeCard() {
  var cur = state.belegeVorgabe || 'recherche';
  return '<section class="card span2"><h2>Belege automatisch prüfen</h2><div class="seg" id="belege-seg">' +
    BELEGE_VORGABE.map(function (o) {
      return '<button type="button" data-belege="' + o[0] + '"' + (o[0] === cur ? ' class="on"' : '') + '>' + o[1] + '</button>';
    }).join('') + '</div></section>';
}
function bindBelegeDefault() {
  var mark = function () {
    var seg = $('belege-seg');
    if (!seg) return;
    var cur = state.belegeVorgabe || 'recherche';
    Array.prototype.forEach.call(seg.querySelectorAll('button'), function (x) { x.classList.toggle('on', x.getAttribute('data-belege') === cur); });
  };
  // as stored when the page opens
  api('GET', 'belege/schalter').then(function (res) { if (res && res.vorgabe) state.belegeVorgabe = res.vorgabe; mark(); }).catch(function () { /* the shown value stays */ });
  Array.prototype.forEach.call($('belege-seg').querySelectorAll('button'), function (b) {
    b.onclick = function () {
      api('POST', 'belege/schalter', { what: b.getAttribute('data-belege') }).then(function (res) {
        if (res && res.vorgabe) state.belegeVorgabe = res.vorgabe;
        mark();
      }).catch(function (e) { toast(e.message); });
    };
  });
}

window.addEventListener('message', function (ev) {
  var f = state.frame;
  if (!f.base || ev.origin !== f.base || !ev.data || typeof ev.data.brain !== 'string') return;
  if (ev.data.brain === 'ready') {
    f.ready = true;
    $('chat-cover').classList.add('hidden');
    if (f.pending && isView('chat')) $('chat-frame').contentWindow.postMessage({ brain: 'open', session: state.view.id, focus: true }, f.base);
    f.pending = '';
    applyScheme();
    postHello();
    // blocks of tasks known before the frame was there (sicherheit.js)
    if (typeof secState !== 'undefined') Object.keys(secState.blocked).forEach(secPostBlock);
    if (typeof belFrameReady === 'function') belFrameReady();
  } else if (ev.data.brain === 'skill-on' && typeof ev.data.session === 'string' && /^(tiefenrecherche|gremium)$/.test(ev.data.skill)) {
    // /tiefenrecherche or /gremium in the chat: the skill (»Auf Anfrage«) is switched on for this chat
    // first, as with the button above the chat; then the window starts the command
    var done = function () { $('chat-frame').contentWindow.postMessage({ brain: 'skill-on-done', session: ev.data.session }, f.base); };
    api('POST', 'skills/chat', { cap: { session: ev.data.session, id: ev.data.skill, on: true } }).then(done, done);
  } else if (ev.data.brain === 'pointer') {
    closePopup();
  } else if (ev.data.brain === 'link' && typeof ev.data.url === 'string') {
    // a link in the chat: to the system (the window itself opens no new windows); a mail or
    // appointment (brain-mail:) opens in the mail program. What does not open says why.
    api('POST', 'link', { what: ev.data.url }).catch(function (e) { toast(e.message, 6000); });
  } else if (ev.data.brain === 'gone') {
    // the open chat was deleted meanwhile: to the start page, the list without it
    if (isView('chat', ev.data.session)) { toast('Dieser Chat wurde gelöscht.'); go({ kind: 'home' }); }
    loadChats();
  } else if (ev.data.brain === 'route') {
    f.session = ev.data.session || '';
    if (!isView('chat')) return;
    if (!f.session) {
      // The interface left the session (its start page): back to the chat of the list.
      $('chat-frame').contentWindow.postMessage({ brain: 'open', session: state.view.id }, f.base);
    } else if (f.session !== state.view.id && (state.chats || []).some(function (c) { return c.id === f.session; })) {
      // Another chat was opened inside (a fork, a link): the list follows.
      state.view = { kind: 'chat', id: f.session };
      store('view', JSON.stringify(state.view));
      drawSide();
      drawChatBar(f.session);
      bchatLoad(f.session);
    }
  }
});

// ---- loading -------------------------------------------------------------------------------

function loadChats() {
  if (loadChats.busy) { loadChats.again = true; return; }
  loadChats.busy = true;
  api('GET', 'chats').then(function (res) {
    var fresh = state.fresh && (state.chats || []).filter(function (c) { return c.id === state.fresh; })[0];
    state.chats = res.chats || [];
    // A new chat shows before the service lists it; once listed, the service decides: one deleted
    // meanwhile (»Chats aufräumen«, another window) goes from the list (mac-test/win-test, Beta 187).
    if (fresh && state.chats.some(function (c) { return c.id === fresh.id; })) state.freshListed = fresh.id;
    else if (fresh && state.freshListed === fresh.id) state.fresh = '';
    else if (fresh) state.chats.unshift(fresh);
    state.folders = res.folders || [];
    state.home = res.home || '';
    var first = state.projects === null, before = state.defProject;
    state.projects = res.projekte || [];
    state.projectsError = res.projekteFehler || '';
    state.defProject = res.standard || '';
    state.bases = res.basis || [];
    if (first) redrawPage(['projekt']);
    if (before !== state.defProject) redrawHome();
    state.chatsError = '';
  }).catch(function (e) { state.chatsError = e.message; if (!state.chats) state.chats = null; })
    .then(function () {
      loadChats.busy = false;
      drawSide();
      // the bar anew only when its chat changed: drawn every 4 s it flickered, and its »Belege« button
      // reloaded the checks and redrew the answers each time (Bank, 22.12.2026)
      if (isView('chat') && !$('popup')) {
        var bc = (state.chats || []).filter(function (x) { return x.id === state.view.id; })[0];
        var sig = state.view.id + ' ' + JSON.stringify([bc || null, bc && proById(bc.project)]);
        if (sig !== loadChats.barSig || !$('chat-bar').firstChild) { loadChats.barSig = sig; drawChatBar(state.view.id); }
      }
      if (loadChats.again) { loadChats.again = false; loadChats(); }
    });
}
function loadAutos() {
  return api('GET', 'automations').then(function (res) { state.autos = res.automations || []; state.autosError = ''; })
    .catch(function (e) { state.autos = state.autos || []; state.autosError = e.message; })
    .then(function () { drawSide(); redrawPage(['autos', 'auto']); });
}
function loadAgents() {
  return api('GET', 'agents').then(function (res) {
    state.agents = res.agents || [];
    state.categories = res.categories || [];
    state.runs = res.runs || [];
    state.agentsError = res.error || '';
  }).catch(function (e) { state.agents = []; state.agentsError = e.message; })
    .then(function () { drawSide(); redrawPage(['agents', 'autos', 'auto', 'home']); });
}

// The run rows of the history: what still runs, waits or ended, with what can be done.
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
  } else if (r.state === 'done') {
    sub = '<span class="text-ok">' + icon('check') + ' Fertig</span>' + (r.output ? ' · ' + esc(shortPath(r.output)) : '');
    if (r.output) actions = '<button class="btn btn-sm" data-run-open="folder" data-id="' + esc(r.id) + '">Im Ordner zeigen</button><button class="btn btn-sm" data-run-open="file" data-id="' + esc(r.id) + '">Öffnen</button>';
  } else if (r.state === 'stopped') {
    sub = '<span class="muted">Abgebrochen</span>';
  } else {
    sub = '<span class="text-err">' + icon('x') + ' ' + esc(r.error || 'Fehlgeschlagen') + '</span>';
  }
  if (r.session_id) actions += '<button class="btn btn-sm btn-primary" data-open-chat="' + esc(r.session_id) + '">' + icon('chat') + 'Chat öffnen</button>';
  var how = r.trigger === 'schedule' ? ' <span class="pill pill-muted">Zeitplan</span>' : r.trigger === 'event' ? ' <span class="pill pill-muted">Ereignis</span>' : '';
  if (r.trigger === 'test') how += ' <span class="pill pill-muted">Ausprobiert</span>';
  if (r.draft) how += ' <span class="pill pill-warn">Test</span>';
  return '<div class="session run"><span class="run-i">' + agentIcon(def || { name: r.name }, 32) + '</span><div class="session-text"><div>' + esc(r.title || r.name) + how + '</div>' +
    '<div class="session-sub run-sub">' + sub + '</div></div><div class="run-actions">' + actions + '</div></div>';
}
function bindAgents() {
  bindPage();
  document.querySelectorAll('[data-run-stop]').forEach(function (b) {
    b.onclick = function () { api('POST', 'agents/stop', { id: b.dataset.runStop }).catch(function (e) { toast(e.message); }); };
  });
  document.querySelectorAll('[data-run-open]').forEach(function (b) {
    b.onclick = function () { api('POST', 'agents/open', { id: b.dataset.id, what: b.dataset.runOpen }).catch(function (e) { toast(e.message); }); };
  });
}

// ---- history: every run kept on this device, as a table; a row opens to the run as on the start page

function historyView() {
  var h = state.hist;
  var opt = function (v, label, cur) { return '<option value="' + esc(v) + '"' + (v === cur ? ' selected' : '') + '>' + esc(label) + '</option>'; };
  return '<div id="history">' + pageHead('Alle Läufe', '', '', '<a class="link back" id="hist-back">' + icon('back') + '</a>') +
    scopeTabs(h.scope) + '<div class="hist-filter">' +
    '<label>Agent<select id="hf-agent"><option value="">Alle</option></select></label>' +
    '<label>Status<select id="hf-state">' + opt('', 'Alle', h.state) + opt('active', 'Läuft / wartet', h.state) + opt('done', 'Fertig', h.state) +
      opt('failed', 'Fehlgeschlagen', h.state) + opt('stopped', 'Abgebrochen', h.state) + '</select></label>' +
    '<label>Auslöser<select id="hf-trigger">' + opt('', 'Alle', h.trigger) + opt('manual', 'Selbst gestartet', h.trigger) + opt('schedule', 'Regelmäßig', h.trigger) +
      opt('event', 'Bei Ereignis', h.trigger) + opt('test', 'Ausprobiert', h.trigger) + '</select></label>' +
    '<label>Von<input type="date" id="hf-from" value="' + esc(h.from) + '"></label>' +
    '<label>Bis<input type="date" id="hf-to" value="' + esc(h.to) + '"></label>' +
    '<label class="grow">Suche<input type="search" id="hf-q" placeholder="Titel, Antwort, Datei …" value="' + esc(h.q) + '" autocomplete="off"></label>' +
    '<button class="btn btn-sm" id="hf-reset">Zurücksetzen</button></div>' +
    '<div id="hist-table"><div class="muted sessions-empty"><span class="spinner small"></span> Lade Läufe …</div></div></div>';
}
function bindHistory() {
  $('hist-back').onclick = function () { go({ kind: 'boards' }); };
  var h = state.hist;
  document.querySelectorAll('[data-scope]').forEach(function (b) {
    b.onclick = function () {
      h.scope = b.dataset.scope;
      document.querySelectorAll('[data-scope]').forEach(function (x) { x.classList.toggle('on', x === b); });
      drawHistory();
    };
  });
  [['hf-agent', 'agent'], ['hf-state', 'state'], ['hf-trigger', 'trigger'], ['hf-from', 'from'], ['hf-to', 'to'], ['hf-q', 'q']].forEach(function (x) {
    var el = $(x[0]);
    el.oninput = el.onchange = function () { h[x[1]] = el.value; drawHistory(); };
  });
  $('hf-reset').onclick = function () {
    state.hist = { agent: '', state: '', trigger: '', scope: '', from: '', to: '', q: '', open: h.open };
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
        if (loadHistory.again && state.view.kind === 'history') { loadHistory.again = false; loadHistory(); }
      }, 3000);
    });
}
// The router writes some times as »2026-12-03 12:38:48« (UTC); WebKit reads only ISO.
function ts(iso) { return /^\d{4}-\d\d-\d\d \d\d:\d\d(:\d\d)?$/.test(iso || '') ? iso.replace(' ', 'T') + 'Z' : iso; }
function day(iso) { var d = new Date(ts(iso)); return d.getFullYear() + '-' + ('0' + (d.getMonth() + 1)).slice(-2) + '-' + ('0' + d.getDate()).slice(-2); }
function when(iso) {
  return new Date(ts(iso)).toLocaleString('de-DE', { day: '2-digit', month: '2-digit', year: 'numeric', hour: '2-digit', minute: '2-digit' });
}
function duration(r) {
  if (!r.finished || r.finished.indexOf('0001-') === 0) return r.state === 'running' || r.state === 'waiting' ? 'läuft' : '–';
  var s = Math.max(0, Math.round((Date.parse(ts(r.finished)) - Date.parse(ts(r.started))) / 1000));
  return s < 60 ? s + ' s' : s < 3600 ? Math.round(s / 60) + ' Min.' : Math.floor(s / 3600) + ' Std. ' + Math.round((s % 3600) / 60) + ' Min.';
}
function drawHistory() {
  if (state.hist.scope === 'central') { drawCentral(); return; }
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
    if (h.scope && runScope(r) !== h.scope) return false;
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
        '<span class="hist-text">' + esc(r.title || r.name) + (r.draft ? ' <span class="pill pill-warn">Test</span>' : '') + ' <span class="pill pill-muted">' + esc(SCOPES[runScope(r)]) + '</span></span>' +
        '<span>' + esc(TRIGGERS[r.trigger] || 'Selbst gestartet') + '</span><span><span class="badge ' + st[1] + '">' + esc(st[0]) + '</span></span>' +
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
    '<div class="hero-sub">' + esc(userSub(s)) + '</div></div>' + userUpdateButton(s) + '</section>' + faehCard() +
    '<section class="card span2"><h2>Ist alles richtig eingerichtet?</h2><ul class="checks simple-checks">' + userChecks(s).map(function (c) {
      return '<li><span class="dot ' + (c[0] === true ? 'dot-ok' : c[0] === 'warn' ? 'dot-warn' : 'dot-err') + '">' +
        icon(c[0] === true ? 'check' : c[0] === 'warn' ? 'alert' : 'x') + '</span><span>' + esc(c[1]) + (c[2] ? '<div class="sub">' + esc(c[2]) + '</div>' : '') +
        (c[3] === 'python-retry' ? '<div style="margin-top:6px"><button class="btn btn-sm" data-act="restart-user" title="Brain Agent startet dazu neu">Erneut versuchen</button></div>' : '') + '</span></li>';
    }).join('') + '</ul></section>' + costsCard(s) + piiChatCard() + belegeCard() + baseCard() + cleanupCard() + schemeCard() + '</div>';
}

// »Chats aufräumen« (aufraeumen.go): after how long unused chats go, and what goes with them.
var cleanupState = { rule: null, asked: 0 };
var PERIODS = [['', 'wie von der Verwaltung vorgegeben'], ['7d', '1 Woche'], ['14d', '2 Wochen'], ['30d', '30 Tagen'], ['3m', '3 Monaten'], ['6m', '6 Monaten'], ['1y', '1 Jahr'], ['nie', 'Nie']];
function periodWords(p) {
  var m = /^(\d+)\s*(min|d|w|m|y)$/.exec(p || '');
  if (!m) return 'nie';
  var n = +m[1], u = { min: ['Minute', 'Minuten'], d: ['Tag', 'Tagen'], w: ['Woche', 'Wochen'], m: ['Monat', 'Monaten'], y: ['Jahr', 'Jahren'] }[m[2]];
  return n + ' ' + (n === 1 ? u[0] : u[1]);
}
function loadCleanup() {
  if (Date.now() - cleanupState.asked < 30000) return;
  cleanupState.asked = Date.now();
  api('POST', 'cleanup', {}).then(function (rule) {
    cleanupState.rule = rule;
    if (state.view.kind === 'settings' && $('cleanup-card')) $('cleanup-card').outerHTML = cleanupCard();
    bindCleanup();
  }).catch(function () {});
}
function cleanupCard() {
  var r = cleanupState.rule;
  if (!r) { loadCleanup(); return '<section class="card span2" id="cleanup-card"><h2>Chats aufräumen</h2><div class="muted">…</div></section>'; }
  var fixed = r.festgelegt;
  var cur = r.eigen ? (r.frist || 'nie') : '';
  var options = PERIODS.filter(function (o) { return o[0] !== '' || r.vorgabe; }).slice();
  if (cur && !options.some(function (o) { return o[0] === cur; })) options.push([cur, periodWords(cur)]);
  var sel = '<select id="cl-period"' + (fixed ? ' disabled' : '') + '>' + options.map(function (o) {
    var label = o[0] === '' ? 'nach ' + periodWords(r.vorgabe) + ' (Vorgabe)' : o[0] === 'nie' ? 'Nie' : 'nach ' + o[1];
    return '<option value="' + o[0] + '"' + (o[0] === cur ? ' selected' : '') + '>' + esc(label) + '</option>';
  }).join('') + '</select>';
  return '<section class="card span2" id="cleanup-card"><h2>Chats aufräumen</h2>' +
    '<div class="field"><label for="cl-period">Chats löschen, die nicht mehr benutzt wurden</label>' + sel + '</div>' +
    '<div class="field"><label>Dabei auch löschen</label>' +
    '<label class="check-line"><input type="checkbox" id="cl-work"' + (r.arbeitsdateien ? ' checked' : '') + (fixed ? ' disabled' : '') + '><span>Arbeitsdateien des Chats</span></label>' +
    '<label class="check-line"><input type="checkbox" id="cl-results"' + (r.ergebnisse ? ' checked' : '') + (fixed ? ' disabled' : '') + '><span>Ergebnisse des Chats (z. B. erstellte Dokumente)</span></label></div>' +
    (fixed ? '<div class="hint muted">Von Ihrer Verwaltung festgelegt.</div>' : '') + '</section>';
}
function bindCleanup() {
  if (!$('cl-period')) return;
  var send = function (body) {
    api('POST', 'cleanup', { aufraeumen: body }).then(function (rule) { cleanupState.rule = rule; loadChats(); })
      .catch(function (e) { toast(e.message); cleanupState.asked = 0; loadCleanup(); });
  };
  $('cl-period').onchange = function () { send({ frist: $('cl-period').value }); };
  $('cl-work').onchange = function () { send({ arbeitsdateien: $('cl-work').checked }); };
  $('cl-results').onchange = function () { send({ ergebnisse: $('cl-results').checked }); };
}

// ---- the wastebasket ---------------------------------------------------------------------------
// ---- Neuigkeiten: what is new, stand by stand, for the people (setup/neuigkeiten.json) ----------
// A click on »Stand …« opens it; a dot marks a stand whose news were not looked at yet.
var NEWS_SEEN = 'brain.neuigkeiten.gesehen';
function newsUnseen() {
  var s = state.status;
  if (!s || !s.applied) return false;
  var seen = Number(localStorage.getItem(NEWS_SEEN) || 0);
  if (!seen) { localStorage.setItem(NEWS_SEEN, String(s.applied)); return false; }   // a first start: nothing to point at
  return s.applied > seen;
}
// Every new feature stands alone, with its picture; improvements and fixes come as a list below. A
// picture this version does not have (the news of the next update) is left out.
// An improvement with a picture stands on a card as well (owner's wish 2026-12-25): below the picture what
// it shows, then how to get there and a sentence to try.
function newsPoints(points) {
  var shown = function (p) { return p.art === 'neu' || !!p.bild; };
  var big = points.filter(function (p) { return p.art === 'neu'; }).concat(points.filter(function (p) { return p.art !== 'neu' && p.bild; }));
  var small = points.filter(function (p) { return !shown(p); });
  return big.map(function (p) {
    var pic = /^[a-z0-9-]+\.webp$/.test(p.bild || '') ? '<figure class="news-fig"><img class="news-pic" loading="lazy" src="/static/neuigkeiten/' + p.bild + '" alt="' + esc(p.bildtext || p.titel) + '" onerror="this.parentNode.remove()">' +
      (p.bildtext ? '<figcaption>' + esc(p.bildtext) + '</figcaption>' : '') + '</figure>' : '';
    var steps = Array.isArray(p.schritte) && p.schritte.length ? '<div class="news-how"><b>So geht’s</b><ol>' + p.schritte.map(function (s) { return '<li>' + esc(s) + '</li>'; }).join('') + '</ol></div>' : '';
    var say = p.beispiel ? '<div class="news-try"><b>Zum Ausprobieren im Chat</b><blockquote>' + esc(p.beispiel) + '</blockquote></div>' : '';
    return '<section class="card news-big">' + (p.art === 'neu' ? '<span class="pill pill-info">Neu</span>' : '<span class="pill">Verbessert</span>') +
      '<h3>' + esc(p.titel) + '</h3><p>' + esc(p.text) + '</p>' + pic + steps + say + '</section>';
  }).join('') + (!small.length ? '' : '<section class="card news-small"><h3>Verbesserungen und Fehlerbehebungen</h3>' +
    '<ul class="news-list">' + small.map(function (p) { return '<li><b>' + esc(p.titel) + ':</b> ' + esc(p.text) + '</li>'; }).join('') + '</ul></section>');
}
// By version (the stand everybody gets), newest first: its highlights, then the details. Open are the
// versions up to the newest one with a new feature; the older ones open with a click.
function newsPage() {
  var n = state.news;
  if (!n) return pageHead('Neuigkeiten', '') + '<div class="loading"><div class="spinner"></div></div>';
  if (!n.versionen.length) return pageHead('Neuigkeiten', '') + '<p class="muted">Für diesen Stand gibt es noch keine Beschreibung.</p>';
  var open = true;
  var html = n.versionen.map(function (v) {
    var points = [].concat.apply([], v.eintraege.map(function (e) { return e.punkte || []; }));
    var date = v.datum || v.eintraege[0].datum, now = open, high = v.highlights || [];
    if (!v.kommt && points.some(function (p) { return p.art === 'neu'; })) open = false;
    return '<div class="news-version' + (v.kommt ? ' news-coming' : '') + '">' +
      '<div class="news-head"><h2>' + (v.version ? 'Version ' + esc(String(v.version)) : 'Nächste Version') + '</h2><span class="muted">' +
      (v.kommt ? 'kommt mit dem nächsten Update' : (v.version ? '' : 'im Test · ') + new Date(date).toLocaleDateString('de-DE', { day: 'numeric', month: 'long', year: 'numeric' })) + '</span></div>' +
      (high.length ? '<div class="news-high"><b>Highlights</b><ul>' + high.map(function (h) { return '<li>' + esc(h) + '</li>'; }).join('') + '</ul></div>' : '') +
      '<details class="news-details"' + (now ? ' open' : '') + '><summary>Details</summary>' + newsPoints(points) + '</details></div>';
  }).join('');
  return pageHead('Neuigkeiten', 'Was Brain Agent neu kann – das Neueste zuerst.') + html;
}
function loadNews() {
  return api('GET', 'neuigkeiten').then(function (res) {
    state.news = res && res.versionen ? res : { versionen: [] };
    if (state.status && state.status.applied) localStorage.setItem(NEWS_SEEN, String(state.status.applied));
    var stand = $('brand-stand');
    if (stand) stand.classList.remove('unseen');
    if (state.view.kind === 'neuigkeiten') $('main').innerHTML = newsPage();
  }).catch(function (e) { toast(e.message); });
}

function binPage() {
  var all = state.bin, q = state.binQ || '';
  // only what the row shows: file names, not their whole paths (»zz« found a chat by its path, mac-test Beta 207)
  var list = all && all.filter(function (x) {
    // a chat's places are its stored files with random names (»zz« matched one, mac-test Beta 208)
    var names = x.art === 'chat' ? [] : (x.orte || []).map(function (o) { return o.split(/[\\/]/).pop(); });
    return listMatches(q, [x.titel || '', names.join(' '), x.art === 'chat' ? 'Chat' : 'Dateien']);
  });
  var rows = !all ? '<div class="loading"><div class="spinner"></div></div>' : !all.length ? '<p class="muted">Der Papierkorb ist leer.</p>' :
    !list.length ? '<p class="muted">Nichts im Papierkorb passt zur Suche.</p>' :
    '<div class="card list-card">' + list.map(function (x) {
      var name = x.art === 'chat' ? (x.titel || 'Chat') : (x.orte || []).map(function (o) { return o.split('/').pop(); }).join(', ');
      var sub = (x.art === 'chat' ? 'Chat' : 'Dateien') + ' · gelöscht am ' + new Date(x.zeit).toLocaleDateString('de-DE') +
        (x.art !== 'chat' && x.orte && x.orte.length ? ' · aus ' + shortPath(x.orte[0].replace(/\/[^/]*$/, '')) : '');
      return '<div class="list-row"><span class="list-main"><b>' + esc(name) + '</b><span class="muted">' + esc(sub) + '</span></span>' +
        '<button class="btn" data-bin-back="' + esc(x.pfad) + '">Wiederherstellen</button>' +
        '<button class="btn btn-danger" data-bin-del="' + esc(x.pfad) + '">Endgültig löschen</button></div>';
    }).join('') + '</div>';
  return pageHead('Papierkorb', 'Gelöschte Chats und Dateien liegen hier ' + ((cleanupState.rule && cleanupState.rule.papierkorbTage) || 30) + ' Tage.') +
    (all && all.length ? listSearch('bin-q', q, 'Papierkorb durchsuchen …') : '') + rows;
}
function loadBin() {
  return api('POST', 'bin', {}).then(function (res) {
    state.bin = (res && res.eintraege) || [];
    if (state.view.kind === 'papierkorb') { $('main').innerHTML = binPage(); bindBin(); }
  }).catch(function (e) { toast(e.message); });
}
// »Chats aufgeräumt« / »Chats werden aufgeräumt« from the update service: once in the window, as
// a note, and the list anew (before, only terminal and desktop showed it – mac-test, Beta 187).
function cleanupNotice(agent) {
  var n = agent && agent.notice;
  if (!n || n.kind !== 'cleanup' || !n.id || store('cleanup.seen') === n.id) return;
  store('cleanup.seen', n.id);
  var text = (n.title ? n.title + ': ' : '') + (n.message || '');
  // A hidden or covered window would let the note run out unseen (mac-test, Beta 190): it waits.
  if (document.hidden) state.cleanupToast = text; else toast(text, 12000);
  loadChats();
  if (isView('papierkorb')) loadBin();
}

// A chat back from the wastebasket keeps its id; an open chat view still holds it as deleted and
// would show it empty until loaded anew (mac-test, Beta 187): the view starts afresh.
function freshChatFrame() {
  var f = state.frame, frame = $('chat-frame');
  if (!frame || !frame.getAttribute('src')) return;
  frame.src = 'about:blank';
  frame.removeAttribute('src');
  f.ready = false; f.session = ''; f.pending = '';
}

function bindBin() {
  var main = $('main');
  bindListSearch('bin-q', 'binQ', function () { if (state.view.kind === 'papierkorb') { $('main').innerHTML = binPage(); bindBin(); } });
  main.querySelectorAll('[data-bin-back]').forEach(function (b) {
    b.onclick = function () {
      b.disabled = true;
      api('POST', 'bin/restore', { key: b.dataset.binBack }).then(function (res) {
        if (res && res.chat) freshChatFrame();
        toast(res && res.chat ? 'Chat wiederhergestellt.' : 'Wiederhergestellt.');
        loadChats(); loadBin();
      }).catch(function (e) { b.disabled = false; toast(e.message); });
    };
  });
  main.querySelectorAll('[data-bin-del]').forEach(function (b) {
    b.onclick = function () {
      sheet('<div class="sheet-head"><div class="sheet-title">Endgültig löschen</div></div>' +
        '<div class="sheet-body"><p>Dieser Eintrag wird endgültig gelöscht. Das lässt sich nicht rückgängig machen.</p></div>' +
        '<div class="sheet-foot"><div class="right"><button class="btn" id="bin-cancel">Abbrechen</button><button class="btn btn-danger" id="bin-ok">Endgültig löschen</button></div></div>');
      $('bin-cancel').onclick = closeSheet;
      $('bin-ok').onclick = function () {
        api('POST', 'bin/delete', { key: b.dataset.binDel }).then(function () { closeSheet(); loadBin(); }).catch(function (e) { toast(e.message); });
      };
    };
  });
}

// »Aktualisieren« for everyone (since 0.32.1): the update service brings in the signed manifest, no
// admin key (updateByService). Only with the service running and the device set up.
function userUpdateButton(s) {
  if (!s.agent_running || !s.cli || !s.cli.installed || s.overall === 'setup' || s.overall === 'busy') return '';
  var wanted = (s.deviations || []).length > 0;
  return '<div class="hero-actions"><button class="btn' + (wanted ? ' btn-primary' : '') + '" data-act="update">' + icon('download') + 'Aktualisieren</button>' +
    '<button class="btn" data-act="restart-user">' + icon('refresh') + 'Neu starten</button></div>';
}

// »Brain Agent neu starten« for everyone (window and the icon's menu): asked first, a running chat
// is named; then the service anew and the plugins loaded (restart-request, no admin key).
function restartDialog() {
  if ($('rst-go')) return;
  var busy = state.status && state.status.service && state.status.service.sessions > 0;
  sheet('<div class="sheet-head"><div class="sheet-title">Brain Agent neu starten</div></div><div class="sheet-body">' +
    '<p>Brain Agent startet neu und verbindet sich frisch mit den Sprachmodellen und Konnektoren. Das dauert etwa eine Minute.</p>' +
    (busy ? '<div class="callout warn">' + icon('alert') + '<span>Gerade läuft ein Chat. Seine Antwort bricht ab; den Chat kannst du danach fortsetzen.</span></div>' : '') +
    '</div><div class="sheet-foot"><div class="right"><button class="btn" id="rst-cancel">Abbrechen</button><button class="btn btn-primary" id="rst-go">' + icon('refresh') + 'Neu starten</button></div></div>');
  $('rst-cancel').onclick = closeSheet;
  $('rst-go').onclick = function () {
    $('rst-go').disabled = true;
    var log = progressSheet('Brain Agent neu starten');
    runOp({ op: 'restart-request', confirmed: true }, false, log).then(function (op) { progressDone(op, 'Brain Agent läuft wieder.'); })
      .catch(function (e) { toast(e.message || 'Das hat nicht geklappt.'); closeSheet(); });
  };
}

// [ok (true | 'warn' | false), text, detail]
var CHECK_WORDS = { 'LLM-Router': 'Verbindung zu den Sprachmodellen', 'PII-Dienst': 'Datenschutz-Prüfung', 'PII-Dienst, Nutzerschlüssel': 'Datenschutz-Prüfung: Anmeldung' };
function userChecks(s) {
  var list = [];
  if (!s.cli.installed) list.push([false, 'Brain-Agent ist nicht installiert', 'Die Einrichtung erfolgt im Admin-Bereich.']);
  else list.push([true, 'Brain-Agent ist installiert', '']);
  if (s.user) list.push([true, 'Angemeldet als ' + s.user.display_name, s.user.teams && s.user.teams.length ? 'Team ' + s.user.teams.join(', ') : '']);
  var missing = (s.credentials || []).filter(function (c) { return !c.present; });
  if (missing.length) list.push([false, 'Zugangsdaten fehlen', missing.map(function (c) { return c.label; }).join(', ')]);
  // The checks of the manifest are named for the IT (»LLM-Router«, »PII-Dienst«); here in the users' words.
  (s.checks || []).forEach(function (c) {
    var i = c.text.indexOf(': ');
    var name = i > 0 ? c.text.slice(0, i) : c.text, detail = i > 0 ? c.text.slice(i + 2) : '';
    var word = CHECK_WORDS[name] || name;
    var why = c.ok ? '' : /abgelehnt/.test(detail) ? 'Zugang abgelehnt – bitte an die IT wenden.'
      : /nicht erreichbar/.test(detail) ? 'Keine Verbindung – bitte an die IT wenden.' : 'Funktioniert gerade nicht – bitte an die IT wenden.';
    list.push([c.ok, word, why]);
  });
  if (s.cli.installed) {
    list.push([s.service.running, s.service.running ? 'Brain-Agent arbeitet im Hintergrund' : 'Brain-Agent antwortet gerade nicht',
      s.service.running && s.service.sessions ? (s.service.sessions === 1 ? 'Ein Chat arbeitet gerade' : s.service.sessions + ' Chats arbeiten gerade') : '']);
    var bad = (s.plugins || []).filter(function (p) { return p.status && p.status !== 'active' && p.status !== 'update'; });
    if (bad.length) list.push([false, 'Nicht alles ist geladen', 'Bitte an die IT wenden.']);
  }
  // the shared Python (Office, PDF, TAMBAS, Ansichten, Übersetzungen): set up by the plugin at the start
  var py = s.python;
  if (py && py.state === 'ready') list.push([true, 'Python-Umgebung bereit', '']);
  else if (py && py.state === 'installing') list.push(['warn', 'Python-Umgebung wird eingerichtet', py.step || '']);
  else if (py) list.push([false, 'Python-Umgebung fehlt',
    'Office, PDF, Ansichten und Übersetzungen gehen so nicht. Brain Agent startet beim erneuten Versuch neu.', 'python-retry']);
  if (s.config.exists && !s.config.valid) list.push([false, 'Die Konfiguration ist fehlerhaft', 'Bitte an die IT wenden.']);
  if (s.other_cli) list.push([false, 'Eine zweite Installation stört', 'Bitte an die IT wenden.']);
  if (s.failed) list.push([false, 'Das letzte Update ist gescheitert', 'Es wurde zurückgenommen; die IT kümmert sich.']);
  else if ((s.deviations || []).length) list.push(['warn', 'Neue Version da', userSub(Object.assign({}, s, { overall: 'update' }))]);
  else if (s.cli.installed && !s.manifest.error) list.push([true, 'Aktuelle Version', '']);
  if (s.manifest.error) list.push(['warn', 'Updates gerade nicht erreichbar', '']);
  if (s.cli.installed) list.push([s.agent_running ? true : 'warn', s.agent_running ? (s.auto_update ? 'Updates kommen von selbst' : 'Neue Versionen werden gemeldet') : 'Automatische Updates laufen nicht', '']);
  return list;
}

// ---- admin: behind the key ----

function lockView() {
  return '<div class="card lockcard"><div class="hero-icon">' + icon('lock') + '</div>' +
    '<div class="hero-title" style="font-size:17px">Admin-Bereich</div>' +
    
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
    '<label class="check-line"><input type="checkbox" id="autostart"' + (s.autostart ? ' checked' : '') + '><span>Beim Anmelden starten</span></label>' +
    '<label class="check-line"><input type="checkbox" id="autoupdate"' + (s.auto_update ? ' checked' : '') + '><span>Updates selbst einspielen</span></label>' +
    '<div class="field" style="margin-top:8px"><label>Kanal</label><div class="seg" id="channel-seg">' + [['stable', 'Stable'], ['beta', 'Beta']].map(function (c) {
      return '<button data-channel="' + c[0] + '"' + ((s.channel || 'stable') === c[0] ? ' class="on"' : '') + '>' + c[1] + '</button>';
    }).join('') + '</div><div class="hint">Beta bekommt neue Stände zuerst, zum Testen.</div></div>' +
    '<div class="tools"><button class="btn btn-sm" id="open-config">Konfiguration</button><button class="btn btn-sm" id="open-folder">Ordner</button>' +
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
  $('channel-seg').querySelectorAll('[data-channel]').forEach(function (b) {
    b.onclick = function () { if (!b.classList.contains('on')) channelDialog(b.dataset.channel); };
  });
  $('open-config').onclick = function () { open('config'); };
  $('open-folder').onclick = function () { open('folder'); };
  $('open-log').onclick = function () { open('log'); };
}

// The other channel (kanal.go): asked first – the device takes that channel's state at once and
// starts anew.
function channelDialog(to) {
  var beta = to === 'beta';
  sheet('<div class="sheet-head"><div class="sheet-title">Auf ' + (beta ? 'Beta' : 'Stable') + ' wechseln</div></div><div class="sheet-body"><p>' +
    (beta ? 'Dieses Gerät bekommt dann neue Stände zuerst, bevor sie für alle freigegeben sind.' : 'Dieses Gerät bekommt dann wieder nur freigegebene Stände. Was nur in Beta steckt, fällt weg, bis es freigegeben ist.') +
    '</p><p class="muted">Brain Agent startet dabei neu. Chats und Einstellungen bleiben.</p></div>' +
    '<div class="sheet-foot"><div class="right"><button class="btn" id="ch-no">Abbrechen</button><button class="btn btn-primary" id="ch-ok">Wechseln</button></div></div>');
  $('ch-no').onclick = closeSheet;
  $('ch-ok').onclick = function () {
    withAdmin(function () {
      var log = progressSheet('Auf ' + (beta ? 'Beta' : 'Stable') + ' wechseln');
      runOp({ op: 'channel', channel: to }, true, log).then(function (op) { progressDone(op, 'Das Gerät ist jetzt auf ' + (beta ? 'Beta' : 'Stable') + '.'); })
        .catch(function (e) { progressDone({ code: 1 }); toast(e.message); });
    });
  };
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
  var sub = '';
  return '<section class="card span2 hero state-' + esc(s.overall) + '"><div class="hero-icon">' + icon(head[0]) + '</div>' +
    '<div class="hero-text"><div class="hero-title">' + esc(s.headline || head[1]) + '</div>' +
    (sub ? '<div class="hero-sub">' + esc(sub) + '</div>' : '') + (agent ? '<div class="hero-sub agent-line">' + agent + '</div>' : '') +
    (items.length ? '<ul class="hero-list">' + items.slice(0, 6).join('') + '</ul>' : '') + '</div>' +
    '<div class="hero-actions">' + actions + '</div></section>';
}

// The service brings an update in: also while it restarts itself in the middle of it.
// Not tied to agent_running: a service handing over to its new version counts as not running
// (agent.go alive) – only a sign of life older than three minutes ends it.
function updInProgress(s) {
  var a = s && s.agent;
  if (!a || (a.state !== 'updating' && a.state !== 'restarting')) return false;
  var beat = Date.parse(a.beat || '');
  return !beat || Date.now() - beat < 3 * 60 * 1000;
}

// An update on its way, in every view (sidebar, above the foot): asked for in the window, or
// brought in by the service on its own (also when the device was idle). Brain-Agent restarts at
// the end, so the strip stays until then; a failure or a later time ends it with the service's text.
function updStrip() {
  var el = $('upd-strip');
  if (!el) return;
  var s = state.status || {}, a = s.agent || null, st = updInProgress(s) ? 'updating' : s.agent_running && a && a.state;
  var asked = state.updAsked && Date.now() - state.updAsked < 15 * 60 * 1000;
  if (st === 'failed' || st === 'waiting' || st === 'forced' || st === 'error') state.updAsked = 0, asked = false;
  // The service looked after the click and found nothing new: no »vorbereitet« for 15 minutes
  // (stable 103: it stayed when there was no newer version).
  if (asked && a && (a.state === 'current' || a.state === 'updated') && Date.parse(a.checkedAt || '') >= Math.floor(state.updAsked / 1000) * 1000 &&
      !(s.manifest && s.manifest.serial > s.applied)) {
    state.updAsked = 0; asked = false;
    if (a.state === 'current') toast('Brain-Agent ist auf dem neuesten Stand.');
  }
  var html = '';
  if (st === 'updating' && a && /abgeschlossen/.test(a.text || '')) html = '<span class="spinner small"></span><span><b>Update wird abgeschlossen …</b><br>Noch einen Moment.</span>';
  else if (st === 'updating') html = '<span class="spinner small"></span><span><b>Update wird geladen und eingespielt …</b><br>Brain-Agent startet danach kurz neu.</span>';
  else if (asked) html = '<span class="spinner small"></span><span><b>Update wird vorbereitet …</b><br>Brain-Agent startet danach kurz neu.</span>';
  else if (st === 'forced') html = icon('download') + '<span>' + esc(a.text || 'Update gleich.') + '</span>';
  el.innerHTML = html;
  el.classList.toggle('hidden', !html);
}

// What the update service says, for the head card ('' when there is nothing to say).
function agentLine(s) {
  var a = s.agent;
  if (!s.cli.installed) return '';
  if (!a || !s.agent_running) return icon('alert') + 'Automatische Updates laufen nicht';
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
    if (p.status && p.status !== 'active' && p.status !== 'update') list.push('Plugin ' + p.name + ' ' + p.tag + ': ' + (p.error || (p.status === 'missing' ? 'nicht geladen' : p.status)));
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
      else if (act === 'restart-user') restartDialog();
      else if (act === 'setup') setupWizard();
      else if (act === 'fix') fixWizard();
      else if (act === 'credentials') credentialsWizard();
    };
  });
}

// The budget (router key_budget.py): what one may really spend per working day – what is left,
// divided by the working days left and the people really using it – and where one stands.
var euro = new Intl.NumberFormat('de-DE', { style: 'currency', currency: 'EUR' }); // »0,17 €« (de-AT puts the sign first)
function budgetLine(me) {
  if (!me) return '';
  var share = me.guide_eur > 0 ? me.spent_eur / me.guide_eur : 0;
  var cls = share > 1 ? ' over' : share > 0.8 ? ' near' : '';
  return '<div class="budget-row"><span>Richtwert ' + euro.format(me.guide_eur) + '</span>' +
    '<div class="budget-bar' + cls + '"><i style="width:' + Math.min(100, Math.round(share * 100)) + '%"></i></div></div>';
}
function budgetTeam(b) {
  if (!b) return '';
  if (b.state === 'not_started') return '<div class="muted budget-team">Budget beginnt am ' + esc(budgetDay(b.start)) + '.</div>';
  if (b.state === 'over') return '<div class="muted budget-team">Der Budget-Zeitraum ist vorbei.</div>';
  var plan = b.budget_used > b.time_used + 0.05 ? 'über Plan' : b.budget_used < b.time_used - 0.05 ? 'unter Plan' : 'im Plan';
  return '<div class="budget-team"><b>' + euro.format(b.per_working_day_eur) + '</b> stehen dir je Arbeitstag zur Verfügung.' +
    '<div class="muted">Team: ' + euro.format(b.spent_eur) + ' von ' + euro.format(b.amount_eur) + ' verbraucht, ' +
    Math.round(b.time_used * 100) + ' % der Zeit vorbei – ' + plan + '. Noch ' + b.working_days_left + ' Arbeitstage bis ' + esc(budgetDay(b.end)) + '.</div></div>';
}
function budgetDay(iso) { var p = String(iso || '').split('-'); return p.length === 3 ? p[2] + '.' + p[1] + '.' + p[0] : iso; }

function costsCard(s) {
  var body;
  if (s.costs && s.costs.periods) {
    var p = s.costs.periods, b = s.costs.budget, me = b && b.state === 'running' ? b.me : null;
    var tile = function (label, x, name) {
      x = x || {};
      var mine = me && me[name];
      // a period that began before costs were counted for the person: »seit …«, no guide (Router 0.1.336)
      var partial = mine && mine.complete === false;
      return '<div class="tile"><div class="tile-label">' + label + (partial ? ' <span class="muted">· seit ' + esc(budgetDay(mine.data_since).slice(0, 6)) + '</span>' : '') + '</div><div class="tile-value">' + (mine ? euro.format(mine.spent_eur) : money(x.cost_usd)) + '</div>' +
        '<div class="tile-sub">' + num.format(x.requests || 0) + ' Anfragen · ' + tokens((x.input_tokens || 0) + (x.output_tokens || 0)) + ' Tokens</div>' +
        (partial || !(mine && mine.guide_eur > 0) ? '' : budgetLine(mine)) + '</div>';   // a day off: no »Richtwert 0,00 €«
    };
    body = '<div class="tiles">' + tile('Heute', p.today, 'today') + tile('Diese Woche', p.week, 'week') + tile('Letzte 7 Tage', p.last_7_days, 'last_7_days') +
      tile('Letzte 30 Tage', p.last_30_days, 'last_30_days') + '</div>' + (s.costs.scope === 'user' ? budgetTeam(b) : '');
  } else {
    body = '<div class="muted">' + (s.costs_error ? 'Kosten gerade nicht abrufbar.' : 'Noch keine Kostenangaben.') + '</div>';
  }
  return '<section class="card span2" id="costs-card"><h2>' + (s.costs && s.costs.scope === 'user' ? 'Meine Kosten' : 'Kosten') + '</h2>' + body + '</section>';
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
  var rows = [['opencode CLI', versionBadge(s.cli)], ['brain-setup', versionBadge(s.setup)]];
  (s.plugins || []).forEach(function (p) {
    var badge = p.status === 'active' ? '<span class="badge b-ok">' + icon('check') + 'geladen</span>'
      : !p.status ? '<span class="badge">unbekannt</span>'
      : p.status === 'update' ? '<span class="badge b-warn">kommt mit dem Update</span>'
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
  o.classList.remove('w-side-open');
  s.innerHTML = html;
  o.classList.remove('hidden');
  return s;
}
function closeSheet() {
  $('overlay').classList.add('hidden');
  $('overlay').classList.remove('open-op', 'w-side-open');
  opLog = null;
  render();
}

// The admin key: asked once, then kept in memory for fifteen minutes.
function withAdmin(then, cancel) {
  if (state.admin && Date.now() < state.adminUntil) { then(); return; }
  var s = sheet('<div class="sheet-head"><div class="sheet-title">' + icon('lock') + ' Admin-Schlüssel</div></div>' +
    '<div class="sheet-body">' +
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
  sheet('<div class="sheet-head"><div class="sheet-title">' + title + '</div></div><div class="sheet-body">' +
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

// Every user may update: with the update service running, the window only asks it (no admin key –
// it brings in only the signed manifest; agent.go requestUpdate). Without the service the old way.
function updateDialog() {
  var s0 = state.status || {};
  if (s0.agent_running) return updateByService(s0);
  withAdmin(function () {
    var s = state.status, busy = s.service && s.service.sessions > 0;
    var list = (s.deviations || []).map(function (d) { return '<li>' + esc(d) + '</li>'; }).join('');
    sheet('<div class="sheet-head"><div class="sheet-title">Aktualisieren</div></div><div class="sheet-body">' +
      (list ? '<ul>' + list + '</ul>' : '<div class="callout ok">' + icon('check') + '<span>Alles aktuell.</span></div>') +
      (busy ? '<div class="callout warn">' + icon('alert') + '<span>Gerade läuft ein Chat.</span></div>' +
        '<label class="check-line"><input type="checkbox" id="upd-force"><span>Trotzdem jetzt einspielen</span></label>' : '') +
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

function updateByService(s) {
  var busy = s.service && s.service.sessions > 0;
  var list = (s.deviations || []).map(function (d) { return '<li>' + esc(d) + '</li>'; }).join('');
  sheet('<div class="sheet-head"><div class="sheet-title">Aktualisieren</div></div><div class="sheet-body">' +
    (list ? '<ul>' + list + '</ul>' : '<div class="callout">' + icon('download') + '<span>Brain-Agent sucht nach einem neuen Stand und spielt ihn ein, wenn es einen gibt.</span></div>') +
    (busy ? '<div class="callout warn">' + icon('alert') + '<span>Gerade läuft ein Chat. Ohne Haken kommt das Update in wenigen Minuten, nach einer Ankündigung im Chat.</span></div>' +
      '<label class="check-line"><input type="checkbox" id="upd-force"><span>Trotzdem jetzt einspielen (laufende Chats machen danach weiter)</span></label>' : '') +
    '<p class="muted">Brain-Agent startet dabei neu.</p>' +
    '</div><div class="sheet-foot"><div class="right"><button class="btn" id="upd-cancel">Abbrechen</button><button class="btn btn-primary" id="upd-go">' + icon('download') + 'Aktualisieren</button></div></div>');
  $('upd-cancel').onclick = closeSheet;
  $('upd-go').onclick = function () {
    var box = $('upd-force'), force = box && box.checked;
    $('upd-go').disabled = true;
    api('POST', 'run', { op: 'update-request', force: !!force, confirmed: !!box }).then(function (r) {
      if (r && r.running) {
        // a chat runs now (the status did not know yet): ask, then the same button goes on
        state.status.service = Object.assign({}, state.status.service, { sessions: r.running });
        return updateByService(state.status);
      }
      closeSheet();
      // until the service takes it up (a few seconds), the strip says it is on its way
      if (force || !box) { state.updAsked = Date.now(); updStrip(); }
      else toast('Das Update kommt in wenigen Minuten – der Chat wird vorher informiert.');
    }).catch(function (e) { $('upd-go').disabled = false; toast(e.message || 'Das hat nicht geklappt.'); });
  };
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
      body.innerHTML = '' +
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
// Access data, two ways: from the router (address + setup key, then the API key by name and the
// person – the router issues this device's keys and names the PII service) or typed in by hand.
function credentialsStep(required) {
  return {
    title: 'Zugangsdaten',
    enter: function (body, ctx) {
      var creds = state.status.credentials || [];
      ctx.values = ctx.values || {};
      ctx.prov = ctx.prov || {};
      if (!ctx.how) ctx.how = 'router';
      var routerNow = (creds.filter(function (c) { return c.file === 'llmrouter.url'; })[0] || {}).value || '';
      if (ctx.prov.router === undefined) ctx.prov.router = routerNow.replace(/\/v1\/?$/, '');
      var hand = creds.map(function (c) {
        var hint = c.present ? (c.secret ? 'Hinterlegt – leer lassen, um den vorhandenen Schlüssel zu behalten.' : 'Leer lassen, um ' + c.value + ' zu behalten.') : '';
        return '<div class="field"><label for="cr-' + esc(c.file) + '">' + esc(c.label) + '</label><div class="input-wrap">' +
          '<input type="' + (c.secret ? 'password' : 'text') + '" id="cr-' + esc(c.file) + '" data-file="' + esc(c.file) + '" autocomplete="off" spellcheck="false" ' +
          'placeholder="' + esc(c.present ? (c.secret ? '••••••••' : c.value) : (c.example || '')) + '" value="' + esc(ctx.how === 'hand' ? (ctx.values[c.file] || '') : '') + '">' +
          (c.secret ? '<button class="btn btn-sm" data-eye="' + esc(c.file) + '" title="Anzeigen">' + icon('eye') + '</button>' : '') + '</div>' +
          '<div class="hint" id="hint-' + esc(c.file) + '">' + esc(hint) + '</div></div>';
      }).join('');
      body.innerHTML = '<div class="seg" id="cr-how"><button data-how="router">Aus dem Router</button><button data-how="hand">Von Hand</button></div>' +
        '<div id="cr-router">' +
        '<div class="field"><label for="pv-router">Adresse des LLM-Routers</label><input type="text" id="pv-router" autocomplete="off" spellcheck="false" placeholder="https://router.example" value="' + esc(ctx.prov.router || '') + '"></div>' +
        '<div class="field"><label for="pv-key">Admin-Passwort des LLM-Routers</label><div class="input-wrap"><input type="password" id="pv-key" autocomplete="off" spellcheck="false" value="' + esc(ctx.prov.setup_key || '') + '">' +
        '<button class="btn btn-sm" id="pv-eye" title="Anzeigen">' + icon('eye') + '</button></div></div>' +
        '<button class="btn" id="pv-load">' + icon('refresh') + 'Verbinden</button>' +
        '<div id="pv-choose" style="margin-top:12px"></div></div>' +
        '<div id="cr-hand">' + hand + '<button class="btn" id="cr-test">' + icon('refresh') + 'Verbindung prüfen</button></div>' +
        '<div id="cr-result" style="margin-top:12px"></div>';
      function show() {
        body.querySelectorAll('#cr-how button').forEach(function (b) { b.classList.toggle('on', b.dataset.how === ctx.how); });
        $('cr-router').classList.toggle('hidden', ctx.how !== 'router');
        $('cr-hand').classList.toggle('hidden', ctx.how !== 'hand');
        $('cr-result').innerHTML = '';
      }
      body.querySelectorAll('#cr-how button').forEach(function (b) {
        b.onclick = function () {
          if (ctx.how === b.dataset.how) return;
          // what the other way filled in does not carry over
          ctx.how = b.dataset.how; ctx.tested = false; ctx.values = {};
          if (ctx.prov) ctx.prov.issued = null;
          body.querySelectorAll('input[data-file]').forEach(function (i) { i.value = ''; });
          show();
        };
      });
      body.querySelectorAll('[data-eye]').forEach(function (b) {
        b.onclick = function () { var i = $('cr-' + b.dataset.eye); i.type = i.type === 'password' ? 'text' : 'password'; };
      });
      body.querySelectorAll('input[data-file]').forEach(function (i) {
        i.oninput = function () { ctx.values[i.dataset.file] = i.value.trim(); ctx.tested = false; };
      });
      $('pv-eye').onclick = function () { var i = $('pv-key'); i.type = i.type === 'password' ? 'text' : 'password'; };
      $('pv-router').oninput = $('pv-key').oninput = function () {
        ctx.prov.router = $('pv-router').value.trim(); ctx.prov.setup_key = $('pv-key').value.trim();
        ctx.prov.options = null; ctx.prov.issued = null; $('pv-choose').innerHTML = '';
      };
      $('pv-load').onclick = function () { provisionLoad(ctx); };
      $('cr-test').onclick = function () { testCredentials(ctx); };
      show();
      if (ctx.prov.options) provisionChoose(ctx);
      var first = body.querySelector(ctx.how === 'router' ? '#pv-router' : '#cr-hand input'); if (first) first.focus();
    },
    leave: function (ctx) {
      if (ctx.how === 'router') return provisionLeave(ctx);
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

function provisionLoad(ctx) {
  ctx.prov.router = $('pv-router').value.trim();
  ctx.prov.setup_key = $('pv-key').value.trim();
  var box = $('pv-choose');
  box.innerHTML = '<span class="spinner small"></span> Verbinde …';
  return api('POST', 'provision/options', { prov: { router: ctx.prov.router, setup_key: ctx.prov.setup_key } }, true).then(function (o) {
    ctx.prov.options = o;
    ctx.prov.issued = null;
    provisionChoose(ctx);
    return true;
  }).catch(function (e) { box.innerHTML = '<div class="callout err">' + icon('alert') + '<span>' + esc(e.message) + '</span></div>'; return false; });
}

function provisionChoose(ctx) {
  var o = ctx.prov.options, box = $('pv-choose');
  if (!o.keys || !o.keys.length) { box.innerHTML = '<div class="callout warn">' + icon('alert') + '<span>Im Router ist kein API-Schlüssel aktiv.</span></div>'; return; }
  if (!o.users || !o.users.length) { box.innerHTML = '<div class="callout warn">' + icon('alert') + '<span>Im Router ist keine Person angelegt.</span></div>'; return; }
  box.innerHTML = '<div class="field"><label for="pv-api">API-Schlüssel</label><select id="pv-api">' + o.keys.map(function (k) {
      return '<option value="' + k.id + '">' + esc(k.name) + '</option>';
    }).join('') + '</select></div>' +
    '<div class="field"><label for="pv-user">Person</label><select id="pv-user">' + o.users.map(function (u) {
      return '<option value="' + u.id + '">' + esc(u.display_name ? u.display_name + ' (' + u.name + ')' : u.name) + '</option>';
    }).join('') + '</select></div>' +
    (o.pii_url ? '<div class="hint">PII-Dienst: ' + esc(o.pii_url) + '</div>' :
      '<div class="field"><label for="pv-pii">Adresse des PII-Dienstes</label><input type="text" id="pv-pii" autocomplete="off" spellcheck="false" placeholder="https://pii.example" value="' + esc(ctx.prov.pii || '') + '"></div>');
  if (ctx.prov.key_id) $('pv-api').value = ctx.prov.key_id;
  if (ctx.prov.user_id) $('pv-user').value = ctx.prov.user_id;
  $('pv-api').onchange = $('pv-user').onchange = function () { ctx.prov.issued = null; ctx.tested = false; };
}

// »Weiter« in the router way: issue this device's keys once for the chosen pair, then test them.
function provisionLeave(ctx) {
  var o = ctx.prov.options;
  if (!o) {
    return provisionLoad(ctx).then(function () { return false; });
  }
  if (!$('pv-api') || !$('pv-user')) return false;
  var keyId = parseInt($('pv-api').value, 10), userId = parseInt($('pv-user').value, 10);
  var pii = $('pv-pii') ? $('pv-pii').value.trim() : '';
  if ($('pv-pii') && !pii && !(state.status.credentials || []).some(function (c) { return c.file === 'piivault.url' && c.present; })) {
    $('pv-pii').classList.add('bad');
    return false;
  }
  ctx.prov.key_id = keyId; ctx.prov.user_id = userId; ctx.prov.pii = pii;
  var issued = ctx.prov.issued && ctx.prov.issued.key_id === keyId && ctx.prov.issued.user_id === userId ? Promise.resolve(ctx.prov.issued) :
    api('POST', 'provision/device', { prov: { router: ctx.prov.router, setup_key: ctx.prov.setup_key, key_id: keyId, user_id: userId } }, true).then(function (r) {
      ctx.prov.issued = { key_id: keyId, user_id: userId, values: r.values, label: r.label };
      return ctx.prov.issued;
    });
  $('cr-result').innerHTML = '<span class="spinner small"></span> Hole die Schlüssel …';
  return issued.then(function (got) {
    ctx.values = Object.assign({}, got.values);
    if (!ctx.values['piivault.url'] && pii) ctx.values['piivault.url'] = pii;
    if (ctx.tested === 'ok') return true;
    return testCredentials(ctx).then(function (ok) {
      if (ok || ctx.tested === 'warned') return true;
      ctx.tested = 'warned';
      $('cr-result').insertAdjacentHTML('beforeend', '<div class="callout warn">' + icon('alert') + '<span>Mit „Weiter“ trotzdem fortfahren.</span></div>');
      return false;
    });
  }).catch(function (e) { $('cr-result').innerHTML = '<div class="callout err">' + icon('alert') + '<span>' + esc(e.message) + '</span></div>'; return false; });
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
      body.innerHTML = (lead ? '<p class="lead">' + lead + '</p>' : '') + '<div class="log" id="wz-log"></div><div id="wz-result"></div>';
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
            '<div style="display:flex;gap:8px;justify-content:center"><button class="btn btn-primary" id="res-chat">' + icon('plus') + 'Neuer Chat</button></div>' : '');
        if ($('res-chat')) $('res-chat').onclick = function () { closeSheet(); loadChats(); newChat(); };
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
        ctx.autostart = ctx.autostart !== false;
        body.innerHTML = '<div>' +
          '<label class="check-line"><input type="checkbox" id="opt-autostart"' + (ctx.autostart ? ' checked' : '') + '><span>Beim Anmelden starten</span></label>' +
          '<details><summary>Erweitert: Quelle und Kanal</summary><div class="field" style="margin-top:10px"><label for="opt-source">Lokaler Update-Server oder Ordner (leer: GitHub)</label>' +
          '<input type="text" id="opt-source" placeholder="http://updates.example/brain" value="' + esc(ctx.source || '') + '"></div>' +
          '<div class="field"><label for="opt-channel">Kanal</label><select id="opt-channel"><option value="stable">stable</option><option value="beta">beta</option></select></div></details></div>';
        $('opt-channel').value = ctx.channel || s.channel || 'stable';
      },
      leave: function (ctx) {
        ctx.autostart = $('opt-autostart').checked;
        ctx.source = $('opt-source').value.trim();
        ctx.channel = $('opt-channel').value;
        return true;
      },
    },
    adminStep(),
    credentialsStep(true),
    {
      title: 'Ordner für Projekte und Chats',
      enter: function (body) { body.innerHTML = '<div id="wz-base">' + baseHtml() + '</div>'; bindBase($('wz-base')); },
      leave: function () { return true; },
    },
    runStep('Installation', 'Das kann einige Minuten dauern.', function (ctx, log) {
      return runOp({ op: 'install', values: ctx.values, on: ctx.autostart, source: ctx.source, channel: ctx.channel }, true, log)
        .then(function (op) { return op.code; });
    }),
    resultStep(),
  ]);
}

function credentialsWizard() {
  wizard('Zugangsdaten ändern', [
    adminStep(),
    credentialsStep(false),
    runStep('Speichern', '', function (ctx, log) {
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
  if (credIssue) actions.push({ id: 'credentials', title: 'Zugangsdaten neu eingeben und prüfen', hint: '' });
  var needsUpdate = (s.deviations || []).length || (s.plugins || []).some(function (p) { return p.status && p.status !== 'active' && p.status !== 'update'; }) || !s.config.exists;
  if (needsUpdate) actions.push({ id: 'update', title: 'Auf den aktuellen Stand bringen', hint: '' });
  if (s.other_cli && s.other_cli.manager === 'npm') actions.push({ id: 'removeother', title: 'Anderes opencode entfernen' + (s.other_cli.package ? ' (npm-Paket ' + s.other_cli.package + ')' : ' (Reste einer npm-Installation)'), hint: '»opencode« im Terminal startet sonst ' + s.other_cli.path + ' statt der von brain-setup verwalteten Version.' });
  if (s.cli.installed && !s.service.running && !needsUpdate) actions.push({ id: 'restart', title: 'Dienst neu starten', hint: '' });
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
            (a.hint ? '<div class="hint">' + esc(a.hint) + '</div>' : '') + '</span></label>';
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

$('search').oninput = function (ev) { state.q = ev.target.value; drawSide(); };
$('search').onkeydown = function (ev) { if (ev.key === 'Escape') { ev.target.value = ''; state.q = ''; drawSide(); } };
// The chats are looked at every few seconds while the window is seen; automations less often.
setInterval(function () { if (!document.hidden) loadChats(); }, 4000);
setInterval(function () { if (!document.hidden) loadAutos(); }, 60000);
// Handed-in agents and the stewards' list change at the router: looked at every minute.
setInterval(function () { if (document.hidden) return; if (state.me) loadSubs(); if (isSteward()) loadManage(); }, 60000);
document.addEventListener('visibilitychange', function () {
  if (document.hidden) return;
  loadChats();
  if (state.cleanupToast) { toast(state.cleanupToast, 12000); state.cleanupToast = ''; }
});
// The admin key runs out after a quarter of an hour: the admin page locks itself again.
setInterval(function () {
  if (!state.admin || !$('overlay').classList.contains('hidden')) return;
  if (!unlocked()) { state.admin = null; state.adminUntil = 0; drawFoot(); }
  if (state.view.kind === 'admin') render();
}, 30000);
// The name at the top leads to the start page (no other way back to it once a page is open).
(function () {
  var b = $('brand');
  if (!b) return;
  b.onclick = function () { go({ kind: 'home' }); };
  b.onkeydown = function (ev) { if (ev.key === 'Enter' || ev.key === ' ') { ev.preventDefault(); go({ kind: 'home' }); } };
})();
listen();
piiLoad();
drawFoot();
drawSide();
// A chat or page from last time comes back; an old chat that is gone shows the start.
if (state.view.kind === 'chat') state.view.focus = false;
drawPane();
loadChats();
loadAgents();
loadAutos();
loadLocal();
loadWissen();
loadUe();
loadMeeting(state.view.kind === 'besprechung');
loadSkills();
loadConnectors();
loadBoards();
previewAtStart();
loadMe();
loadLooks();
api('GET', 'status').then(function (s) { state.status = s; render(); cleanupNotice(s && s.agent); loadHello(); }).catch(function (e) {
  if (state.view.kind === 'settings' || state.view.kind === 'admin') $('main').innerHTML = '<div class="loading">' + esc(e.message) + '</div>';
});
document.addEventListener('keydown', function (ev) {
  if (ev.key === 'Escape' && $('popup')) { closePopup(); return; }
  if (ev.key === 'Escape' && !$('overlay').classList.contains('hidden') && !$('overlay').classList.contains('open-op')) closeSheet();
  if ((ev.metaKey || ev.ctrlKey) && (ev.key === 'n' || ev.key === 'N') && $('overlay').classList.contains('hidden')) { ev.preventDefault(); newChat(); }
  if ((ev.metaKey || ev.ctrlKey) && (ev.key === 'f' || ev.key === 'k') && $('overlay').classList.contains('hidden')) { ev.preventDefault(); $('search').focus(); }
});
