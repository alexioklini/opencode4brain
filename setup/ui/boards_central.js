/* Brain-Agent – central evaluations (app_board_central.go). Loaded after boards.js, before app.js.

   A central evaluation runs on a central computer; its data come from there through the router
   and are kept here as states (key central:<id>, tab »Zentral«). »Neu laden« starts a central run
   and is only there for those who look after it (»Verwalten«); everybody else gets
   »Aktualisieren«, which fetches the newest central data. */
'use strict';

function isCentralBoard(key) { return String(key || '').indexOf('central:') === 0; }

// syncCentralBoards fetches the newest central data – at most every two minutes unless forced;
// resolves with whether something the window shows changed.
var centralSync = { at: 0, busy: null };
function syncCentralBoards(force) {
  if (centralSync.busy) return centralSync.busy;
  if (!force && Date.now() - centralSync.at < 120000) return Promise.resolve(false);
  centralSync.at = Date.now();
  centralSync.busy = api('POST', 'board/central/sync', {}).then(function (res) { return !!(res && res.changed); })
    .catch(function () { return false; })
    .then(function (changed) { centralSync.busy = null; return changed; });
  return centralSync.busy;
}
// centralAfterLoad: after the tiles were loaded, the central data once in a while.
function centralAfterLoad() {
  syncCentralBoards(false).then(function (changed) { if (changed) loadBoards(); });
}

// centralManaged: the evaluation as »Verwalten« knows it, when this user may start it centrally.
function centralManaged(a) {
  if (!a || !isSteward()) return null;
  var m = manageAgent(a.id);
  return m && m.central && (m.central.runners || []).length && m.published_version ? m : null;
}
function centralBoardButton(r) {
  if (centralManaged(r.agent)) return '<button class="btn btn-primary" id="bd-reload"' + (r.running ? ' disabled' : '') + '>' + icon('refresh') + 'Neu laden</button>';
  return '<button class="btn" id="bd-reload">' + icon('refresh') + 'Aktualisieren</button>';
}
function bindCentralBoard(key, r) {
  var b = $('bd-reload');
  if (!b) return;
  var m = centralManaged(r.agent);
  b.onclick = function () {
    if (m) { centralReload(key, m); return; }
    b.disabled = true;
    syncCentralBoards(true).then(function () { loadBoards(); return loadBoard(key); }).then(function () { if ($('bd-reload')) $('bd-reload').disabled = false; });
  };
}
// centralReload: one central computer and no fields – started at once; otherwise the sheet of
// »Jetzt zentral starten«. Then the page follows the run.
function centralReload(key, m) {
  var runners = m.central.runners || [];
  rapi('GET', '/manage/agents/' + m.id).then(function (res) {
    var def = res.published || {};
    if (runners.length > 1 || (def.inputs || []).length) { runNowSheet(m); centralWatch(key); return; }
    $('bd-reload').disabled = true;
    return rapi('POST', '/manage/agents/' + m.id + '/run', { runner_id: runners[0], values: m.central.values || {} }).then(function () {
      toast('Gestartet.');
      centralWatch(key);
    });
  }).catch(function (e) { toast(e.message); if ($('bd-reload')) $('bd-reload').disabled = false; });
}
// centralWatch: after a start, the central data every 15 seconds until the run is over (at most
// 10 minutes).
var centralWatchers = {};
function centralWatch(key) {
  if (centralWatchers[key]) clearInterval(centralWatchers[key]);
  var n = 0;
  var tick = function () {
    n++;
    syncCentralBoards(true).then(function () {
      loadBoards();
      return isView('board', key) ? loadBoard(key) : null;
    }).then(function () {
      var v = state.bview && state.bview.key === key ? state.bview.res : null;
      if (n >= 40 || (n >= 2 && v && !v.running)) { clearInterval(centralWatchers[key]); delete centralWatchers[key]; }
    });
  };
  centralWatchers[key] = setInterval(tick, 15000);
  setTimeout(tick, 2000);
}
