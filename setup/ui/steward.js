/* Brain-Agent – agents of a team or for everyone (app_router.go → router). Loaded before app.js.

   Everyone may hand an own agent in for a team they belong to or for everyone, and sees how it
   went. Who looks after a team's or everyone's agents (set at the router) gets »Verwalten«: what
   was handed in (look, try, approve with a group, or send back with a reason), the agents of the
   own areas (edit, switch on, delete), where and when one runs on a central computer, starting it
   there now, and what was done. Central runs and their results show under »Alle Läufe« → Zentral. */
'use strict';

function rapi(method, path, body, query) {
  return api('POST', 'router', { router: { method: method, path: path, body: body || null, query: query || '' } });
}
function scopeName(scope) {
  var me = state.me || {}, names = me.scope_names || {};
  if (names[scope]) return scope === 'global' ? 'Für alle' : 'Team ' + names[scope];
  return scope === 'global' ? 'Für alle' : scope && scope.indexOf('team:') === 0 ? 'Team' : '';
}
function isSteward() { return !!(state.me && state.me.steward && state.me.steward.length); }
function submitScopes() { return (state.me && state.me.submit) || []; }

function loadMe() {
  return rapi('GET', '/me').then(function (me) { state.me = me && !me.old ? me : null; })
    .catch(function () { state.me = null; })
    .then(function () {
      drawSide();
      if (isSteward()) loadManage();
      if (state.me) { loadSubs(); loadShares(true); }
    });
}
function loadSubs() {
  return rapi('GET', '/submissions/mine').then(function (res) { state.subs = res.submissions || []; })
    .catch(function () { state.subs = state.subs || []; })
    .then(function () { redrawPage(['mine']); if (state.view.kind === 'edit' && state.edit && !state.edit.dirty) redrawEditor(); });
}
function loadManage() {
  return rapi('GET', '/manage').then(function (res) { state.manage = res; state.manageError = ''; })
    .catch(function (e) { state.manage = state.manage || null; state.manageError = e.message; })
    .then(function () { drawSide(); redrawPage(['manage']); });
}

// ---- handing in ------------------------------------------------------------------------------

var SUB_STATES = { open: ['wird geprüft', 'pill-info'], approved: ['freigegeben', 'pill-ok'], rejected: ['zurückgegeben', 'pill-err'], withdrawn: ['zurückgezogen', 'pill-muted'] };
function lastSubmission(id) { return (state.subs || []).filter(function (x) { return x.agent_id === id; })[0]; }
function submissionPill(id) {
  var x = lastSubmission(id);
  if (!x || x.state === 'withdrawn') return '';
  var st = SUB_STATES[x.state] || [x.state, 'pill-muted'];
  return ' <span class="pill ' + st[1] + '" title="' + esc(x.comment || '') + '">' + esc(scopeName(x.scope)) + ': ' + esc(st[0]) + '</span>';
}
function submitSheet(l) {
  var scopes = submitScopes(), last = lastSubmission(l.id);
  var back = last && last.state === 'rejected' && last.comment ? '<div class="callout warn">' + icon('alert') + '<span>Zuletzt zurückgegeben: ' + esc(last.comment) + '</span></div>' : '';
  var open = last && last.state === 'open';
  sheet('<div class="sheet-head"><div class="sheet-title">„' + esc(l.draft.name) + '“ für andere einreichen</div>' +
    '</div>' +
    '<div class="sheet-body">' + back + (open ? '<div class="callout">' + icon('clock') + '<span>Wird geprüft (' + esc(scopeName(last.scope)) + ').</span></div>' : '') +
    '<div class="field"><label>Für wen?</label><div class="modes">' + scopes.map(function (sc, i) {
      return '<label class="mode"><input type="radio" name="sb-scope" value="' + esc(sc) + '"' + ((open ? sc === last.scope : i === 0) ? ' checked' : '') + '><span><b>' + esc(scopeName(sc)) + '</b></span></label>';
    }).join('') + '</div></div>' +
    '<div class="field"><label for="sb-note">Wofür ist er gut? Was ist neu?</label><textarea id="sb-note" rows="3"></textarea></div>' +
    '<div class="callout err hidden" id="sb-err"></div></div>' +
    '<div class="sheet-foot">' + (open ? '<button class="btn btn-danger" id="sb-back">Einreichung zurückziehen</button>' : '') +
    '<div class="right"><button class="btn" id="sb-cancel">Abbrechen</button><button class="btn btn-primary" id="sb-go">Einreichen</button></div></div>');
  $('sb-cancel').onclick = closeSheet;
  if ($('sb-back')) $('sb-back').onclick = function () {
    rapi('POST', '/submissions/' + last.id + '/withdraw').then(function () { closeSheet(); toast('Zurückgezogen.'); loadSubs(); })
      .catch(function (e) { $('sb-err').textContent = e.message; $('sb-err').classList.remove('hidden'); });
  };
  $('sb-go').onclick = function () {
    var scope = (document.querySelector('[name=sb-scope]:checked') || {}).value;
    var def = JSON.parse(JSON.stringify(l.draft));
    def.id = l.id;
    ['scope', 'key', 'draft', 'version', 'run'].forEach(function (k) { delete def[k]; });
    $('sb-go').disabled = true;
    rapi('POST', '/submissions', { scope: scope, definition: def, note: $('sb-note').value.trim() }).then(function () {
      closeSheet();
      toast('Eingereicht.');
      loadSubs();
      if (isSteward()) loadManage();
    }).catch(function (e) { $('sb-err').innerHTML = problemsHtml(e.message); $('sb-err').classList.remove('hidden'); $('sb-go').disabled = false; });
  };
}

// ---- editing a team or global agent ---------------------------------------------------------

function remoteState(r) {
  if (!r.published_version) return ['Noch nicht freigeschaltet', 'pill-muted'];
  return r.draft_changed ? ['Freigeschaltet · Änderungen nicht freigeschaltet', 'pill-warn'] : ['Freigeschaltet', 'pill-ok'];
}
// remoteEdit loads a team or global agent into the editor (view »redit«).
function remoteEdit(id, redraw) {
  return rapi('GET', '/manage/agents/' + encodeURIComponent(id)).then(function (res) {
    var draft = res.draft || {};
    var changed = !!res.published && JSON.stringify(res.published) !== JSON.stringify(draft);
    state.edit = { id: id, def: prepareDef(JSON.parse(JSON.stringify(draft))), dirty: false,
      remote: { scope: res.scope, published_version: res.published_version, versions: res.versions || [], central: res.central,
        published: res.published, draft_changed: changed, problems: res.problems || [], assignment: res.assignment } };
    if (redraw !== false && isView('redit', id)) redrawEditor();
  }).catch(function (e) { toast(e.message); });
}
function publishSheet(ed) {
  sheet('<div class="sheet-head"><div class="sheet-title">„' + esc(ed.def.name) + '“ freischalten</div>' +
    '<div class="muted">' + esc(scopeName(ed.remote.scope)) + '</div></div>' +
    '<div class="sheet-body"><div class="field"><label for="lv-note">Was ist neu? (optional)</label><input type="text" id="lv-note"></div>' +
    '<div class="callout err hidden" id="lv-err"></div></div>' +
    '<div class="sheet-foot"><div class="right"><button class="btn" id="lv-cancel">Abbrechen</button><button class="btn btn-primary" id="lv-go">Freischalten</button></div></div>');
  $('lv-cancel').onclick = closeSheet;
  $('lv-go').onclick = function () {
    $('lv-go').disabled = true;
    rapi('POST', '/manage/agents/' + ed.id + '/publish', { note: $('lv-note').value }).then(function () {
      closeSheet(); toast('Freigeschaltet.'); remoteEdit(ed.id); loadManage();
    }).catch(function (e) { $('lv-err').innerHTML = problemsHtml(e.message); $('lv-err').classList.remove('hidden'); $('lv-go').disabled = false; });
  };
}
function remoteMenu(ed) {
  var agent = manageAgent(ed.id) || { id: ed.id, scope: ed.remote.scope, central: ed.remote.central, published_version: ed.remote.published_version, name: ed.def.name };
  var items = [{ label: 'Zentral ausführen …', icon: 'clock', act: function () { centralSheet(agent); } }];
  if (agent.central && (agent.central.runners || []).length && agent.published_version) items.push({ label: 'Jetzt zentral starten …', icon: 'play', act: function () { runNowSheet(agent); } });
  items.push({ sep: true }, { label: 'Löschen …', icon: 'x', danger: true, act: function () { deleteRemoteSheet(agent); } });
  return items;
}
function deleteRemoteSheet(agent) {
  sheet('<div class="sheet-head"><div class="sheet-title">„' + esc(agent.name) + '“ löschen?</div>' +
    '<div class="muted">' + esc(scopeName(agent.scope)) + '</div></div>' +
    '<div class="sheet-foot"><div class="right"><button class="btn" id="dl-cancel">Abbrechen</button><button class="btn btn-danger" id="dl-go">Löschen</button></div></div>');
  $('dl-cancel').onclick = closeSheet;
  $('dl-go').onclick = function () {
    rapi('DELETE', '/manage/agents/' + agent.id).then(function () { closeSheet(); toast('Gelöscht.'); state.edit = null; loadManage(); go({ kind: 'manage' }); })
      .catch(function (e) { toast(e.message); });
  };
}
function newRemoteSheet() {
  var scopes = (state.manage || {}).scopes || [];
  sheet('<div class="sheet-head"><div class="sheet-title">Neuer Agent</div></div>' +
    '<div class="sheet-body"><div class="field"><label for="nr-name">Name</label><input type="text" id="nr-name" placeholder="z. B. Wochenbericht"></div>' +
    '<div class="field"><label>Für wen?</label><div class="modes">' + scopes.map(function (sc, i) {
      return '<label class="mode"><input type="radio" name="nr-scope" value="' + esc(sc.scope) + '"' + (i === 0 ? ' checked' : '') + '><span><b>' + esc(scopeName(sc.scope)) + '</b></span></label>';
    }).join('') + '</div></div><div class="callout err hidden" id="nr-err"></div></div>' +
    '<div class="sheet-foot"><div class="right"><button class="btn" id="nr-cancel">Abbrechen</button><button class="btn btn-primary" id="nr-go">Anlegen</button></div></div>');
  $('nr-name').focus();
  $('nr-cancel').onclick = closeSheet;
  $('nr-go').onclick = function () {
    var name = $('nr-name').value.trim(), scope = (document.querySelector('[name=nr-scope]:checked') || {}).value;
    if (!name) { $('nr-err').textContent = 'Bitte einen Namen angeben.'; $('nr-err').classList.remove('hidden'); return; }
    var cats = (state.manage || {}).categories || [];
    var def = { id: slug(name, '-').slice(0, 40), name: name, description: '', category: cats.length ? cats[0].id : '', inputs: [], prompt: '', output: { type: 'text' }, permissions: [] };
    rapi('POST', '/manage/agents', { scope: scope, definition: def }).then(function (res) {
      closeSheet(); loadManage(); state.edit = null; go({ kind: 'redit', id: res.id });
    }).catch(function (e) { $('nr-err').innerHTML = problemsHtml(e.message); $('nr-err').classList.remove('hidden'); });
  };
}

// ---- »Verwalten« -----------------------------------------------------------------------------

function manageAgent(id) { return ((state.manage || {}).agents || []).filter(function (a) { return a.id === id; })[0]; }
function runnerName(id) { var r = ((state.manage || {}).runners || []).filter(function (x) { return x.id === id; })[0]; return r ? r.name : 'Ort ' + id; }
function centralText(c) {
  if (!c || !(c.runners || []).length) return '';
  var where = c.runners.map(runnerName).join(', ');
  var whenText = c.mode === 'schedule' && c.schedule ? 'regelmäßig ' + cronText(c.schedule.cron) : c.mode === 'event' ? 'bei einem Ereignis' : 'wenn jemand startet';
  return 'Zentral auf ' + where + ', ' + whenText;
}
var ACTION_WORDS = { create: 'angelegt', draft: 'bearbeitet', publish: 'freigeschaltet', restore: 'Fassung wiederhergestellt', delete: 'gelöscht',
  central: 'zentrale Ausführung geändert', run: 'zentral gestartet', approve: 'Einreichung freigegeben', reject: 'Einreichung zurückgegeben', category: 'Gruppe angelegt' };
function managePage() {
  var M = state.manage;
  var head = pageHead('Verwalten', M ? (M.scopes || []).map(function (s) { return esc(scopeName(s.scope)); }).join(' · ') : '',
    '<button class="btn btn-primary" data-new-remote>' + icon('plus') + 'Neuer Agent</button>');
  if (!M) return head + (state.manageError ? '<div class="callout err">' + esc(state.manageError) + '</div>' : '<div class="loading small"><div class="spinner"></div></div>');
  var tab = state.manageTab || 'review';
  var subs = M.submissions || [];
  var tabs = '<div class="seg">' + [['review', 'Zur Prüfung' + (subs.length ? ' (' + subs.length + ')' : '')], ['agents', 'Agenten'], ['audit', 'Protokoll']].map(function (t) {
    return '<button class="' + (t[0] === tab ? 'on' : '') + '" data-mtab="' + t[0] + '">' + esc(t[1]) + '</button>';
  }).join('') + '</div>';
  var body;
  if (tab === 'review') {
    body = subs.length ? '<div class="card list-card">' + subs.map(function (x) {
      var d = x.definition || {};
      return '<div class="list-row">' + agentIcon({ name: d.name || x.agent_id, icon: d.icon }, 34) +
        '<span class="list-main"><b>' + esc(d.name || x.agent_id) + ' <span class="pill pill-muted">' + (x.kind === 'change' ? 'Änderung' : 'neu') + '</span></b>' +
        '<span class="muted">' + esc(x.author_name) + ' · ' + esc(scopeName(x.scope)) + ' · ' + esc(when(x.created_at)) + (x.note ? ' · „' + esc(x.note) + '“' : '') + '</span></span>' +
        '<span class="row-btns"><button class="btn btn-sm btn-primary" data-review="' + x.id + '">Ansehen</button></span></div>';
    }).join('') + '</div>' : '<div class="empty-card">' + tile('check', 'teal') + '<div><b>Nichts zu prüfen</b><div class="muted">Alles erledigt.</div></div></div>';
  } else if (tab === 'agents') {
    var list = M.agents || [];
    body = list.length ? (M.scopes || []).map(function (sc) {
      var mine = list.filter(function (a) { return a.scope === sc.scope; });
      if (!mine.length) return '';
      return '<div class="card list-card"><h2 class="pad">' + esc(scopeName(sc.scope)) + '</h2>' + mine.map(function (a) {
        var st = remoteState(a);
        return '<div class="list-row">' + agentIcon(a, 34) +
          '<span class="list-main"><b>' + esc(a.name) + '</b><span class="muted">' + esc(centralText(a.central) || a.description || '') + '</span></span>' +
          '<span class="list-side"><span class="pill ' + st[1] + '">' + esc(st[0]) + '</span></span>' +
          '<span class="row-btns"><button class="btn btn-sm" data-redit="' + esc(a.id) + '">Bearbeiten</button>' +
          '<button class="btn btn-sm" data-central="' + esc(a.id) + '">Zentral …</button>' +
          (a.central && (a.central.runners || []).length && a.published_version ? '<button class="btn btn-sm btn-primary" data-runnow="' + esc(a.id) + '">' + icon('play') + 'Starten</button>' : '') +
          '</span></div>';
      }).join('') + '</div>';
    }).join('') : '<div class="empty-card">' + tile('spark', 'teal') + '<div><b>Noch keine Agenten</b><div class="muted">Noch keine.</div></div></div>';
    var runners = M.runners || [];
    body += '<div class="card list-card"><h2 class="pad">Zentrale Rechner</h2>' + (runners.length ? runners.map(function (r) {
      return '<div class="list-row"><span class="dot ' + (r.online ? 'dot-ok' : 'dot-err') + '"></span><span class="list-main"><b>' + esc(r.name) + '</b>' +
        '<span class="muted">' + esc(scopeName(r.scope)) + ' · ' + (r.online ? 'erreichbar' : 'zuletzt ' + esc(r.last_seen ? when(r.last_seen) : 'nie')) + '</span></span></div>';
    }).join('') : '<div class="empty pad">Noch keine.</div>') + '</div>';
  } else {
    var audit = M.audit || [];
    body = '<div class="card list-card">' + (audit.length ? audit.map(function (x) {
      var a = manageAgent(x.agent_id);
      return '<div class="list-row"><span class="list-main"><b>' + esc(x.user_name) + ' · ' + esc(ACTION_WORDS[x.action] || x.action) + '</b>' +
        '<span class="muted">' + esc(a ? a.name : x.agent_id || '') + ' · ' + esc(scopeName(x.scope)) + (x.detail ? ' · ' + esc(x.detail) : '') + '</span></span>' +
        '<span class="list-side muted">' + esc(when(x.at)) + '</span></div>';
    }).join('') : '<div class="empty pad">Noch nichts.</div>') + '</div>';
  }
  return head + tabs + body;
}
function bindManage() {
  bindPage();
  var main = $('main');
  main.querySelectorAll('[data-mtab]').forEach(function (b) { b.onclick = function () { state.manageTab = b.dataset.mtab; drawPane(); }; });
  var n = main.querySelector('[data-new-remote]');
  if (n) n.onclick = newRemoteSheet;
  main.querySelectorAll('[data-review]').forEach(function (b) {
    b.onclick = function () { var x = ((state.manage || {}).submissions || []).filter(function (s) { return String(s.id) === b.dataset.review; })[0]; if (x) reviewSheet(x); };
  });
  main.querySelectorAll('[data-redit]').forEach(function (b) { b.onclick = function () { state.edit = null; go({ kind: 'redit', id: b.dataset.redit }); }; });
  main.querySelectorAll('[data-central]').forEach(function (b) { b.onclick = function () { centralSheet(manageAgent(b.dataset.central)); }; });
  main.querySelectorAll('[data-runnow]').forEach(function (b) { b.onclick = function () { runNowSheet(manageAgent(b.dataset.runnow)); }; });
}
// remotePage: the editor for a team or global agent; loads it first.
function remotePage(id) {
  if (!(state.edit && state.edit.remote && state.edit.id === id)) {
    state.edit = null;
    remoteEdit(id);
    return pageHead('Agent', '') + '<div class="loading small"><div class="spinner"></div></div>';
  }
  return editPage(id);
}

// What changes against the version in use, in words.
function changesOf(def, current) {
  if (!current) return [];
  var out = [], same = function (k) { return JSON.stringify(def[k] || null) === JSON.stringify(current[k] || null); };
  [['name', 'Name'], ['description', 'Kurzbeschreibung'], ['inputs', 'Eingabe'], ['prompt', 'Auftrag'], ['title', 'Titel des Chats'],
    ['output', 'Ergebnis'], ['model', 'Modell'], ['permissions', 'Rechte'], ['board', 'Seite'], ['fetch', 'Programm zum Datenholen'],
    ['knowledge', 'Wissen']].forEach(function (x) { if (!same(x[0])) out.push(x[1]); });
  return out;
}
function reviewSheet(x) {
  var d = x.definition || {}, shown = prepareDef(JSON.parse(JSON.stringify(d)));
  var changes = changesOf(d, x.current);
  var fields = (shown.inputs || []).map(function (f) { return esc(f.label) + (f.required ? ' *' : ''); }).join(', ') || 'keine';
  var board = !!(d.output && d.output.type === 'board'), colls = (d.knowledge && d.knowledge.collections) || [];
  sheet('<div class="sheet-head"><div class="sheet-title">' + esc(d.name || x.agent_id) + '</div>' +
    '<div class="muted">' + (x.kind === 'change' ? 'Änderung' : 'Neu') + ' von ' + esc(x.author_name) + ' für ' + esc(scopeName(x.scope)) + (x.note ? ' – „' + esc(x.note) + '“' : '') + '</div></div>' +
    '<div class="sheet-body">' +
    (x.kind === 'change' ? '<div class="callout">' + icon('pencil') + '<span>Geändert: ' + esc(changes.join(', ') || 'nichts Erkennbares') + '</span></div>' : '') +
    '<div class="rows">' +
      '<div class="row"><span class="row-label">Tut</span><span class="row-value">' + esc(d.description || '–') + '</span></div>' +
      '<div class="row"><span class="row-label">Eingabe</span><span class="row-value">' + fields + '</span></div>' +
      '<div class="row"><span class="row-label">Ergebnis</span><span class="row-value">' + (d.output && d.output.type === 'file' ? 'Datei ' + esc(shown.output.name || '')
        : board ? 'KI-Applikation' : 'Antwort im Chat') + '</span></div>' +
      (board ? '<div class="row"><span class="row-label">Sammlungen</span><span class="row-value">' + (colls.length
        ? '<ul class="problems">' + colls.map(function (c) { return '<li>' + esc(c) + '</li>'; }).join('') + '</ul>' : 'keine') + '</span></div>' : '') +
    '</div>' + (shown.prompt || !board ? '<div class="section-title" style="margin-top:12px">Auftrag</div><div class="run-reply">' + esc(shown.prompt || '') + '</div>' : '') +
    (board ? '<div class="section-title" style="margin-top:12px">Vorschau</div><div class="board-host rv-board" id="rv-board"></div>' : '') +
    (board && d.fetch ? '<div class="section-title" style="margin-top:12px">Programm zum Datenholen</div><pre id="rv-fetch" style="white-space:pre-wrap;font-family:var(--font-mono);font-size:12.5px;background:var(--soft);padding:10px 12px;border-radius:8px;max-height:320px;overflow:auto;margin:6px 0 0"></pre>' : '') +
    '<div class="callout err hidden" id="rv-err"></div></div>' +
    '<div class="sheet-foot"><button class="btn" id="rv-try">' + icon('play') + 'Ausprobieren</button>' +
    '<div class="right"><button class="btn btn-danger" id="rv-no">Zurückgeben …</button><button class="btn btn-primary" id="rv-yes">Freigeben …</button></div></div>', true);
  $('rv-try').onclick = function () { trySheet(d); };
  $('rv-no').onclick = function () { rejectSheet(x); };
  $('rv-yes').onclick = function () { approveSheet(x); };
  if (board) reviewBoard(d);
}
// reviewBoard: the page of an evaluation handed in, with the data of the newest try here (else
// empty), and its program as plain text.
function reviewBoard(d) {
  if ($('rv-fetch')) $('rv-fetch').textContent = d.fetch;
  api('GET', 'board/review?id=' + encodeURIComponent(d.id || '')).then(function (res) { return res.data || null; })
    .catch(function () { return null; })
    .then(function (data) { if ($('rv-board')) drawInto($('rv-board'), d.board, data, { hideTitle: true }); });
}
function approveSheet(x) {
  var cats = (state.manage || {}).categories || [], d = x.definition || {};
  var cur = (x.current && x.current.category) || d.category || (cats[0] && cats[0].id);
  var global = (state.me.steward || []).indexOf('global') >= 0;
  sheet('<div class="sheet-head"><div class="sheet-title">„' + esc(d.name || x.agent_id) + '“ freigeben</div>' +
    '<div class="muted">' + esc(scopeName(x.scope)) + '</div></div>' +
    '<div class="sheet-body"><div class="field"><label for="ap-cat">Gruppe</label><select id="ap-cat">' + cats.map(function (c) {
      return '<option value="' + esc(c.id) + '"' + (c.id === cur ? ' selected' : '') + '>' + esc(c.name) + '</option>';
    }).join('') + (global ? '<option value="_new">Neue Gruppe …</option>' : '') + '</select>' +
    '<input type="text" id="ap-newcat" class="hidden" placeholder="Name der neuen Gruppe" style="margin-top:8px"></div>' +
    '<div class="field"><label for="ap-note">Notiz (optional)</label><input type="text" id="ap-note" value="' + esc(x.note || '') + '"></div>' +
    '<div class="callout err hidden" id="ap-err"></div></div>' +
    '<div class="sheet-foot"><div class="right"><button class="btn" id="ap-cancel">Abbrechen</button><button class="btn btn-primary" id="ap-go">Freigeben</button></div></div>');
  $('ap-cat').onchange = function () { $('ap-newcat').classList.toggle('hidden', $('ap-cat').value !== '_new'); };
  $('ap-cancel').onclick = closeSheet;
  $('ap-go').onclick = function () {
    $('ap-go').disabled = true;
    var fail = function (e) { $('ap-err').innerHTML = problemsHtml(e.message); $('ap-err').classList.remove('hidden'); $('ap-go').disabled = false; };
    var category = $('ap-cat').value;
    var ready = category !== '_new' ? Promise.resolve(category)
      : rapi('POST', '/manage/categories', { name: $('ap-newcat').value.trim(), color: '#2563eb' /* theme-ok: the router's colour of a new category, data */ }).then(function (res) { return res.id; });
    ready.then(function (cat) {
      return rapi('POST', '/manage/submissions/' + x.id + '/approve', { category: cat, note: $('ap-note').value.trim() });
    }).then(function () { closeSheet(); toast('Freigegeben.'); loadManage(); loadSubs(); }).catch(fail);
  };
}
function rejectSheet(x) {
  sheet('<div class="sheet-head"><div class="sheet-title">Zurückgeben an ' + esc(x.author_name) + '</div></div>' +
    '<div class="sheet-body"><div class="field"><label for="rj-text">Was fehlt oder sollte anders sein?</label><textarea id="rj-text" rows="4"></textarea></div>' +
    '<div class="callout err hidden" id="rj-err"></div></div>' +
    '<div class="sheet-foot"><div class="right"><button class="btn" id="rj-cancel">Abbrechen</button><button class="btn btn-danger" id="rj-go">Zurückgeben</button></div></div>');
  $('rj-text').focus();
  $('rj-cancel').onclick = closeSheet;
  $('rj-go').onclick = function () {
    var text = $('rj-text').value.trim();
    if (!text) { $('rj-err').textContent = 'Bitte kurz begründen.'; $('rj-err').classList.remove('hidden'); return; }
    rapi('POST', '/manage/submissions/' + x.id + '/reject', { comment: text }).then(function () { closeSheet(); toast('Zurückgegeben.'); loadManage(); })
      .catch(function (e) { $('rj-err').innerHTML = problemsHtml(e.message); $('rj-err').classList.remove('hidden'); });
  };
}

// ---- central runs: where and when -------------------------------------------------------------

function runnersFor(agent) {
  return ((state.manage || {}).runners || []).filter(function (r) {
    return agent.scope === 'global' ? r.scope === 'global' : r.scope === agent.scope || r.scope === 'global';
  });
}
function centralSheet(agent) {
  if (!agent) return;
  var c = agent.central || { runners: [], mode: 'manual', values: {} };
  var runners = runnersFor(agent);
  // The form of the version in use (or the draft before the first switch on).
  rapi('GET', '/manage/agents/' + agent.id).then(function (res) {
    var def = res.published || res.draft || {};
    var mode = function (m, label, sub) {
      return '<label class="mode"><input type="radio" name="cm" value="' + m + '"' + ((c.mode || 'manual') === m ? ' checked' : '') + '><span><b>' + label + '</b></span></label>';
    };
    sheet('<div class="sheet-head"><div class="sheet-title">„' + esc(agent.name) + '“ zentral ausführen</div>' +
      '<div class="muted">' + esc(scopeName(agent.scope)) + '</div></div>' +
      '<div class="sheet-body">' +
      '<div class="field"><label>Auf welchen Rechnern?</label>' + (runners.length ? '<div class="days">' + runners.map(function (r) {
        return '<label class="day"><input type="checkbox" value="' + r.id + '"' + ((c.runners || []).indexOf(r.id) >= 0 ? ' checked' : '') + '>' + esc(r.name) + '</label>';
      }).join('') + '</div>' : '<div class="muted">Noch keine zentralen Rechner.</div>') + '</div>' +
      '<div class="field"><label>Wann</label><div class="modes">' + mode('manual', 'Auf Knopfdruck') +
        mode('schedule', 'Regelmäßig') + '</div></div>' +
      '<div id="c-schedule">' + scheduleFields('cs-', c.schedule && c.schedule.cron) + '</div>' +
      ((def.inputs || []).length ? '<div class="field-group"><div class="section-title">Werte</div>' + formFields(def.inputs, c.values, 'cv-') + '</div>' : '') +
      '<div class="callout err hidden" id="c-err"></div></div>' +
      '<div class="sheet-foot">' + ((c.runners || []).length ? '<button class="btn btn-danger" id="c-off">Nicht mehr zentral</button>' : '') +
      '<div class="right"><button class="btn" id="c-cancel">Abbrechen</button><button class="btn btn-primary" id="c-save"' + (runners.length ? '' : ' disabled') + '>Speichern</button></div></div>', true);
    var show = function () { $('c-schedule').classList.toggle('hidden', ((document.querySelector('[name=cm]:checked') || {}).value || 'manual') !== 'schedule'); };
    document.querySelectorAll('[name=cm]').forEach(function (r) { r.onchange = show; });
    show();
    bindSchedule('cs-');
    bindPickers($('sheet'));
    $('c-cancel').onclick = closeSheet;
    var save = function (body, done) {
      rapi('PUT', '/manage/agents/' + agent.id + '/central', body).then(function () { closeSheet(); toast(done); loadManage(); })
        .catch(function (e) { $('c-err').innerHTML = problemsHtml(e.message); $('c-err').classList.remove('hidden'); });
    };
    if ($('c-off')) $('c-off').onclick = function () { save({ runners: [] }, 'Läuft nicht mehr zentral.'); };
    $('c-save').onclick = function () {
      var picked = [].slice.call(document.querySelectorAll('.sheet-body > .field:first-child input:checked')).map(function (x) { return +x.value; });
      if (!picked.length) { $('c-err').textContent = 'Bitte mindestens einen Rechner wählen.'; $('c-err').classList.remove('hidden'); return; }
      var m = (document.querySelector('[name=cm]:checked') || {}).value || 'manual';
      var body = { runners: picked, mode: m, values: readFields(def.inputs, 'cv-') };
      if (m === 'schedule') {
        var plan = readSchedule('cs-', true);
        if (plan.error) { $('c-err').textContent = plan.error; $('c-err').classList.remove('hidden'); return; }
        body.schedule = plan.keep ? c.schedule : { cron: plan.cron, tz: 'Europe/Vienna' };
      }
      save(body, 'Gespeichert.');
    };
  }).catch(function (e) { toast(e.message); });
}
function runNowSheet(agent) {
  if (!agent) return;
  var c = agent.central || {};
  rapi('GET', '/manage/agents/' + agent.id).then(function (res) {
    var def = res.published || {};
    sheet('<div class="sheet-head"><div class="sheet-title">„' + esc(agent.name) + '“ jetzt zentral starten</div></div>' +
      '<div class="sheet-body"><div class="field"><label for="rn-runner">Auf</label><select id="rn-runner">' + (c.runners || []).map(function (id) {
        return '<option value="' + id + '">' + esc(runnerName(id)) + '</option>';
      }).join('') + '</select></div>' + formFields(def.inputs, c.values, 'rn-') +
      '<div class="callout err hidden" id="rn-err"></div></div>' +
      '<div class="sheet-foot"><div class="right"><button class="btn" id="rn-cancel">Abbrechen</button><button class="btn btn-primary" id="rn-go">' + icon('play') + 'Starten</button></div></div>', true);
    bindPickers($('sheet'));
    $('rn-cancel').onclick = closeSheet;
    $('rn-go').onclick = function () {
      $('rn-go').disabled = true;
      rapi('POST', '/manage/agents/' + agent.id + '/run', { runner_id: +$('rn-runner').value, values: readFields(def.inputs, 'rn-') }).then(function () {
        closeSheet(); toast('Gestartet.');
      }).catch(function (e) { $('rn-err').innerHTML = problemsHtml(e.message); $('rn-err').classList.remove('hidden'); $('rn-go').disabled = false; });
    };
  }).catch(function (e) { toast(e.message); });
}

// ---- central runs in the history --------------------------------------------------------------

var CENTRAL_STATES = { queued: ['Wartet', 'pill-muted'], running: ['Läuft', 'pill-info'], done: ['Fertig', 'pill-ok'], failed: ['Fehlgeschlagen', 'pill-err'], stopped: ['Abgebrochen', 'pill-muted'] };
function drawCentral() {
  var box = $('hist-table');
  if (!box) return;
  if (!state.centralRuns) box.innerHTML = '<div class="muted sessions-empty"><span class="spinner small"></span> Lade …</div>';
  rapi('GET', '/central/runs', null, 'limit=200').then(function (res) {
    state.centralRuns = res.runs || [];
    if (state.hist.scope === 'central') paintCentral();
  }).catch(function (e) { if (state.hist.scope === 'central' && $('hist-table')) $('hist-table').innerHTML = '<div class="callout err">' + esc(e.message) + '</div>'; });
  if (state.centralRuns) paintCentral();
}
function paintCentral() {
  var h = state.hist, q = (h.q || '').toLowerCase().trim();
  var list = (state.centralRuns || []).filter(function (r) {
    if (h.state === 'active' ? (r.state !== 'running' && r.state !== 'queued') : (h.state && r.state !== h.state)) return false;
    if (h.from && day(r.started || r.finished) < h.from) return false;
    if (h.to && day(r.started || r.finished) > h.to) return false;
    if (q && [r.title, r.name, r.runner_name, r.error].join(' ').toLowerCase().indexOf(q) < 0) return false;
    return true;
  });
  if (!list.length) { $('hist-table').innerHTML = '<div class="muted sessions-empty">Noch keine zentralen Läufe.</div>'; return; }
  $('hist-table').innerHTML = '<div class="sessions hist"><div class="hist-row hist-th"><span></span><span>Gestartet</span><span>Agent</span><span>Titel</span><span>Wo</span><span>Status</span><span>Dauer</span></div>' +
    list.map(function (r) {
      var st = CENTRAL_STATES[r.state] || [r.state, ''], open = !!h.open['c' + r.id];
      var detail = '<div class="hist-detail"><div class="session run"><div class="session-text"><div>' + esc(r.title || r.name) + ' <span class="pill pill-muted">' + esc(scopeName(r.scope)) + '</span></div>' +
        '<div class="session-sub run-sub">' + (r.error ? '<span class="text-err">' + esc(r.error) + '</span>' : r.requested_by_name ? 'gestartet von ' + esc(r.requested_by_name) : TRIGGERS[r.trigger] || '') + '</div></div>' +
        '<div class="run-actions">' + (r.state === 'done' ? '<button class="btn btn-sm btn-primary" data-cres="' + r.id + '">Ergebnis ansehen</button>' : '') +
        (r.has_file ? '<button class="btn btn-sm" data-cfile="' + r.id + '">' + icon('download') + 'Datei speichern</button>' : '') + '</div></div></div>';
      return '<div class="hist-item' + (open ? ' open' : '') + '"><button class="hist-row" data-chist="' + r.id + '"><span class="hist-caret">' + icon('chevron') + '</span>' +
        '<span>' + esc(r.started ? when(r.started) : '–') + '</span><span class="hist-agent">' + agentIcon({ name: r.name }, 20) + '<span>' + esc(r.name) + '</span></span>' +
        '<span class="hist-text">' + esc(r.title || r.name) + '</span><span>' + esc(r.runner_name || '') + '</span>' +
        '<span><span class="badge ' + st[1] + '">' + esc(st[0]) + '</span></span><span>' + esc(duration(r)) + '</span></button>' + (open ? detail : '') + '</div>';
    }).join('') + '</div>';
  document.querySelectorAll('[data-chist]').forEach(function (b) {
    b.onclick = function () { var k = 'c' + b.dataset.chist; if (h.open[k]) delete h.open[k]; else h.open[k] = true; paintCentral(); };
  });
  document.querySelectorAll('[data-cres]').forEach(function (b) {
    b.onclick = function () {
      b.disabled = true;
      rapi('GET', '/central/runs/' + b.dataset.cres + '/result').then(function (res) {
        sheet('<div class="sheet-head"><div class="sheet-title">Ergebnis</div>' + (res.file_name ? '<div class="muted">Mit Datei ' + esc(res.file_name) + '</div>' : '') + '</div>' +
          '<div class="sheet-body"><div class="run-reply">' + esc(res.text || 'Keine Antwort.') + '</div></div>' +
          '<div class="sheet-foot"><div class="right"><button class="btn btn-primary" id="cr-ok">Schließen</button></div></div>', true);
        $('cr-ok').onclick = closeSheet;
      }).catch(function (e) { toast(e.message); }).then(function () { b.disabled = false; });
    };
  });
  document.querySelectorAll('[data-cfile]').forEach(function (b) {
    b.onclick = function () {
      b.disabled = true;
      api('POST', 'central/file', { id: b.dataset.cfile }).then(function (res) { toast('Gespeichert in ' + shortPath(res.file) + '.'); })
        .catch(function (e) { toast(e.message); }).then(function () { b.disabled = false; });
    };
  });
}

// ---- people, sharing with colleagues, assignment ---------------------------------------------
// A person picker: a search field, the matches below, the chosen ones as chips. `chosen` is a
// list of {id, name}; `changed` is called after every pick or removal.
function peoplePicker(root, chosen, changed) {
  root.innerHTML = '<div class="chips pp-chosen"></div><input type="search" class="pp-q" placeholder="Name suchen …" autocomplete="off">' +
    '<div class="pp-found"></div>';
  var q = root.querySelector('.pp-q'), found = root.querySelector('.pp-found'), box = root.querySelector('.pp-chosen'), seq = 0;
  var draw = function () {
    box.innerHTML = chosen.map(function (p, i) {
      return '<span class="chip on">' + esc(p.name) + '<button class="chip-x" data-i="' + i + '" title="Entfernen">' + icon('x') + '</button></span>';
    }).join('');
    box.querySelectorAll('[data-i]').forEach(function (b) { b.onclick = function () { chosen.splice(+b.dataset.i, 1); draw(); changed && changed(); }; });
  };
  var search = function () {
    var my = ++seq;
    rapi('GET', '/people', null, 'q=' + encodeURIComponent(q.value.trim())).then(function (res) {
      if (my !== seq) return;
      var ids = chosen.map(function (p) { return p.id; });
      var list = (res.people || []).filter(function (p) { return ids.indexOf(p.id) < 0; });
      found.innerHTML = list.length ? list.map(function (p, i) {
        return '<button class="list-row pp-row" data-p="' + i + '"><span class="list-main"><b>' + esc(p.name) + '</b>' +
          (p.teams && p.teams.length ? '<span class="muted">' + esc(p.teams.join(', ')) + '</span>' : '') + '</span>' + icon('plus') + '</button>';
      }).join('') : (q.value.trim() ? '<div class="muted small pad">Niemand gefunden.</div>' : '');
      found.querySelectorAll('[data-p]').forEach(function (b) {
        b.onclick = function () { var p = list[+b.dataset.p]; chosen.push({ id: p.id, name: p.name }); q.value = ''; draw(); search(); q.focus(); changed && changed(); };
      });
    }).catch(function (e) { if (my === seq) found.innerHTML = '<div class="text-err small pad">' + esc(e.message) + '</div>'; });
  };
  var t = null;
  q.oninput = function () { clearTimeout(t); t = setTimeout(search, 200); };
  draw();
  search();
  return q;
}

function loadShares(force) {
  if (!state.me) return Promise.resolve();
  if (!force && state.sharesAt && Date.now() - state.sharesAt < 30000) return Promise.resolve();
  state.sharesAt = Date.now();
  var before = JSON.stringify((state.shares || {}).incoming || []);
  return rapi('GET', '/shares').then(function (res) { state.shares = res; })
    .catch(function () { state.shares = state.shares || { incoming: [], sent: [] }; })
    .then(function () { if (JSON.stringify(state.shares.incoming || []) !== before) { redrawPage(['mine']); drawSide(); } });
}
function sharedCount() { return ((state.shares || {}).incoming || []).length; }

function shareSheet(l) {
  var chosen = [];
  sheet('<div class="sheet-head"><div class="sheet-title">„' + esc(l.draft.name || l.id) + '“ teilen</div></div>' +
    '<div class="sheet-body"><div class="field"><label>Mit wem?</label><div id="sh-people"></div></div>' +
    '<div class="field"><label for="sh-note">Nachricht (optional)</label><input type="text" id="sh-note" placeholder="z. B. Für die Fristen am Monatsende"></div>' +
    '<div class="callout err hidden" id="sh-err"></div></div>' +
    '<div class="sheet-foot"><div class="right"><button class="btn" id="sh-cancel">Abbrechen</button><button class="btn btn-primary" id="sh-go" disabled>Teilen</button></div></div>');
  var q = peoplePicker($('sh-people'), chosen, function () { $('sh-go').disabled = !chosen.length; });
  q.focus();
  $('sh-cancel').onclick = closeSheet;
  $('sh-go').onclick = function () {
    var def = JSON.parse(JSON.stringify(l.draft));
    def.id = l.id;
    ['scope', 'key', 'draft', 'version', 'run'].forEach(function (k) { delete def[k]; });
    $('sh-go').disabled = true;
    rapi('POST', '/shares', { definition: def, user_ids: chosen.map(function (p) { return p.id; }), note: $('sh-note').value.trim() }).then(function () {
      closeSheet();
      toast('Geteilt mit ' + chosen.map(function (p) { return p.name; }).join(', ') + '.');
    }).catch(function (e) { $('sh-err').innerHTML = problemsHtml(e.message); $('sh-err').classList.remove('hidden'); $('sh-go').disabled = false; });
  };
}

function sharedCard() {
  var list = (state.shares || {}).incoming || [];
  if (!list.length) return '';
  return '<div class="card list-card"><h2 class="pad">Geteilt mit dir</h2>' + list.map(function (s) {
    var d = s.definition || {};
    return '<div class="list-row">' + agentIcon({ name: d.name || s.name, icon: d.icon, category: '_local' }, 34) +
      '<span class="list-main"><b>' + esc(d.name || s.name) + '</b><span class="muted">von ' + esc(s.from_name) + ' · ' + esc(when(s.created_at)) +
      (s.note ? ' · „' + esc(s.note) + '“' : '') + '</span></span>' +
      '<span class="row-btns"><button class="btn btn-sm" data-sh-view="' + s.id + '">Ansehen</button>' +
      '<button class="btn btn-sm" data-sh-no="' + s.id + '">Ablehnen</button>' +
      '<button class="btn btn-sm btn-primary" data-sh-yes="' + s.id + '">Übernehmen</button></span></div>';
  }).join('') + '</div>';
}
function shareById(id) { return ((state.shares || {}).incoming || []).filter(function (s) { return String(s.id) === String(id); })[0]; }
function acceptShare(s, btn) {
  if (btn) btn.disabled = true;
  return rapi('POST', '/shares/' + s.id + '/accept').then(function (res) {
    return api('POST', 'local/adopt', { agent: res.definition, note: res.from_name || s.from_name });
  }).then(function (l) {
    closeSheet();
    toast('„' + (l.draft.name || l.id) + '“ übernommen.');
    loadShares(true);
    state.edit = null;
    return loadLocal().then(function () { go({ kind: 'edit', id: l.id }); });
  }).catch(function (e) { toast(e.message); if (btn) btn.disabled = false; });
}
function declineShare(s, btn) {
  if (btn) btn.disabled = true;
  return rapi('POST', '/shares/' + s.id + '/decline').then(function () { closeSheet(); toast('Abgelehnt.'); loadShares(true); })
    .catch(function (e) { toast(e.message); if (btn) btn.disabled = false; });
}
function viewShareSheet(s) {
  var d = s.definition || {}, out = d.output || {};
  var allowed = (d.permissions || []).map(function (p) {
    var a = ABILITIES.filter(function (x) { return x[0] === p.action; })[0];
    return a ? a[1] + ': ' + ({ allow: 'ohne Nachfrage', ask: 'nachfragen', deny: 'nie' }[p.effect] || p.effect) : '';
  }).filter(Boolean);
  sheet('<div class="sheet-head"><div class="sheet-title">' + esc(d.name || s.name) + '</div><div class="muted">von ' + esc(s.from_name) + '</div></div>' +
    '<div class="sheet-body">' + (d.description ? '<p>' + esc(d.description) + '</p>' : '') +
    ((d.inputs || []).length ? '<div class="section-title">Eingabe</div><div class="chips">' + d.inputs.map(function (f) { return '<span class="chip">' + esc(f.label || f.id) + '</span>'; }).join('') + '</div>' : '') +
    '<div class="section-title" style="margin-top:12px">Auftrag</div><div class="pre-box selectable">' + esc(toWords(d.prompt || '', d.inputs || [])) + '</div>' +
    '<div class="section-title" style="margin-top:12px">Ergebnis</div><div>' + (out.type === 'file' ? 'Datei' + (out.name ? ': ' + esc(toWords(out.name, d.inputs || [])) : '') : 'Antwort im Chat') + '</div>' +
    (allowed.length ? '<div class="section-title" style="margin-top:12px">Was der Agent darf</div><div>' + allowed.map(esc).join('<br>') + '</div>' : '') +
    '</div><div class="sheet-foot"><div class="right"><button class="btn" id="vs-close">Schließen</button><button class="btn" id="vs-no">Ablehnen</button>' +
    '<button class="btn btn-primary" id="vs-yes">Übernehmen</button></div></div>', true);
  $('vs-close').onclick = closeSheet;
  $('vs-no').onclick = function () { declineShare(s, $('vs-no')); };
  $('vs-yes').onclick = function () { acceptShare(s, $('vs-yes')); };
}
function bindShared(root) {
  root.querySelectorAll('[data-sh-view]').forEach(function (b) { b.onclick = function () { var s = shareById(b.dataset.shView); if (s) viewShareSheet(s); }; });
  root.querySelectorAll('[data-sh-yes]').forEach(function (b) { b.onclick = function () { var s = shareById(b.dataset.shYes); if (s) acceptShare(s, b); }; });
  root.querySelectorAll('[data-sh-no]').forEach(function (b) { b.onclick = function () { var s = shareById(b.dataset.shNo); if (s) declineShare(s, b); }; });
}

// The steward's card in a team or global agent: extra people and testers.
function assignmentCard(r) {
  var a = r.assignment || { users: [], testers: [] };
  return '<div class="card"><h2>Wer ihn außerdem bekommt</h2>' +
    '<div class="field"><label>Weitere Personen</label><div id="as-users"></div></div>' +
    '<div class="field"><label>Zum Ausprobieren vorab</label><div id="as-testers"></div>' +
    '<div class="row-btns" style="margin-top:10px"><button class="btn btn-sm" id="as-test"' + (a.testers.length ? '' : ' disabled') + '>' + icon('play') + 'Entwurf zum Ausprobieren schicken</button>' +
    (a.test ? '<span class="pill pill-warn">Wird ausprobiert seit ' + esc(when(a.test.sent_at)) + '</span><button class="btn btn-sm" id="as-end">Beenden</button>' : '') + '</div></div></div>';
}
function bindAssignment(id, r) {
  if (!$('as-users')) return;
  var a = r.assignment || { users: [], testers: [] };
  var users = (a.users || []).slice(), testers = (a.testers || []).slice();
  var save = function () {
    rapi('PUT', '/manage/agents/' + id + '/assignment', { user_ids: users.map(function (p) { return p.id; }), tester_ids: testers.map(function (p) { return p.id; }) })
      .then(function (res) { r.assignment = res; $('as-test').disabled = !res.testers.length; toast('Gespeichert.'); })
      .catch(function (e) { editError(e.message); });
  };
  peoplePicker($('as-users'), users, save);
  peoplePicker($('as-testers'), testers, save);
  $('as-test').onclick = function () {
    $('as-test').disabled = true;
    saveDraft().then(function () { return rapi('POST', '/manage/agents/' + id + '/test', {}); })
      .then(function () { toast('Zum Ausprobieren geschickt.'); remoteEdit(id); })
      .catch(function (e) { editError(e.message); $('as-test').disabled = false; });
  };
  if ($('as-end')) $('as-end').onclick = function () {
    rapi('POST', '/manage/agents/' + id + '/test', { end: true }).then(function () { toast('Beendet.'); remoteEdit(id); })
      .catch(function (e) { editError(e.message); });
  };
}
