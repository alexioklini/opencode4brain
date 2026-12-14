/* Brain-Agent – own agents and own executions (local_agents.go, app_local.go). Loaded before
   app.js, whose helpers ($, esc, api, sheet, go, …) it uses when its functions are called.

   »Eigene Agenten« lists the user's agents (draft, live vN, draft changed) and the executions of
   any agent. The editor holds one agent: general, fields, task, result, model and permissions,
   versions; »Testen« runs the draft in an own chat, »Live schalten« makes it a card and a
   /command. An execution runs an agent – own, of a team or global – by hand with saved values,
   on a schedule or on an MCP event. The same can be done from a chat (skill brain-agenten). */
'use strict';

// ---- data ----------------------------------------------------------------------------------

function loadLocal() {
  return api('GET', 'local').then(function (res) { state.local = res; })
    .catch(function (e) { state.local = state.local || { agents: [], executions: [], models: [], error: e.message }; })
    .then(function () { redrawPage(['mine']); if (state.view.kind === 'edit' && !state.edit) drawPane(); });
}
function localAgentById(id) { return ((state.local || {}).agents || []).filter(function (l) { return l.id === id; })[0]; }
function execById(id) { return ((state.local || {}).executions || []).filter(function (x) { return x.id === id; })[0]; }
function sameDef(a, b) {
  var x = JSON.parse(JSON.stringify(a || {})), y = JSON.parse(JSON.stringify(b || {}));
  delete x.version; delete y.version;
  return JSON.stringify(x) === JSON.stringify(y);
}
function localState(l) {
  if (!l.live) return ['Noch nicht freigeschaltet', 'pill-muted'];
  return sameDef(l.live, l.draft) ? ['Freigeschaltet', 'pill-ok'] : ['Freigeschaltet · Änderungen nicht freigeschaltet', 'pill-warn'];
}
// The name of an agent by key – also of an own agent that is not live.
function agentName(key) {
  var a = agentDef(key);
  if (a) return a.name;
  var l = key.indexOf('local:') === 0 ? localAgentById(key.slice(6)) : null;
  return l ? l.draft.name || l.id : key;
}

// Where an agent (and so its run) is defined: own, a team, everyone, or a router before the scopes.
var SCOPES = { '': 'Alle', local: 'Eigene', team: 'Team', global: 'Für alle', router: 'Bereitgestellt', central: 'Zentral' };
function runScope(r) {
  var s = r.scope || (String(r.agent).indexOf('local:') === 0 ? 'local' : '');
  if (s === 'local' || s === 'global') return s;
  if (s.indexOf('team:') === 0) return 'team';
  return 'router';
}
function scopeTabs(cur) {
  return '<div class="seg scope-tabs">' + ['', 'local', 'team', 'global', 'router', 'central'].map(function (k) {
    return '<button class="' + (k === (cur || '') ? 'on' : '') + '" data-scope="' + k + '">' + esc(SCOPES[k]) + '</button>';
  }).join('') + '</div>';
}

// ---- on an agent's page --------------------------------------------------------------------

function agentActions(a) {
  var own = agentKey(a).indexOf('local:') === 0;
  return '<button class="btn" data-exec-new>' + icon('clock') + 'Ausführung anlegen</button>' +
    (own ? '<button class="btn" data-go-edit="' + esc(a.id) + '">' + icon('pencil') + 'Bearbeiten</button>'
      : '<button class="btn" data-copy="' + esc(agentKey(a)) + '">' + icon('pencil') + 'Als eigene Kopie</button>');
}
function bindAgentActions(a) {
  var main = $('main');
  var n = main.querySelector('[data-exec-new]');
  if (n) n.onclick = function () { execSheet(agentKey(a)); };
  bindLocalButtons(main);
}
function bindLocalButtons(root) {
  root.querySelectorAll('[data-go-edit]').forEach(function (b) { b.onclick = function () { state.edit = null; state.eventStart = null; go({ kind: 'edit', id: b.dataset.goEdit }); }; });
  root.querySelectorAll('[data-copy]').forEach(function (b) {
    b.onclick = function () {
      b.disabled = true;
      api('POST', 'local/copy', { id: b.dataset.copy }).then(function (l) {
        toast('Kopie „' + l.draft.name + '“ angelegt.');
        state.edit = null;
        return loadLocal().then(function () { go({ kind: 'edit', id: l.id }); });
      }).catch(function (e) { toast(e.message); b.disabled = false; });
    };
  });
  root.querySelectorAll('[data-exec-edit]').forEach(function (b) {
    b.onclick = function () { var x = execById(b.dataset.execEdit); if (x) execSheet(x.agent, x); };
  });
  root.querySelectorAll('[data-exec-run]').forEach(function (b) {
    b.onclick = function () {
      b.disabled = true;
      api('POST', 'exec/run', { id: b.dataset.execRun }).then(function (run) {
        // An evaluation with a program makes no chat: its page shows the new state.
        if (!run.session_id && run.board) go({ kind: 'board', id: run.agent });
        else openRunChat(run);
      }).catch(function (e) { toast(e.message); b.disabled = false; });
    };
  });
}
function execWhen(x) {
  var n = x.notify && x.notify.value ? ' · Nur melden, wenn ' + (x.notify.label || 'Kennzahl') + (x.notify.op === 'under' ? ' unter ' : ' über ') +
    Number(x.notify.limit).toLocaleString('de-DE') : '';
  if (x.mode === 'schedule' && x.schedule) return 'Regelmäßig: ' + cronText(x.schedule.cron) + n;
  if (x.mode === 'event' && x.event) return 'Wenn etwas passiert: ' + eventLabel(x.event.server, x.event.event) + n;
  return 'Auf Knopfdruck mit gespeicherten Werten' + n;
}
function execRow(x, withAgent) {
  var def = agentDef(x.agent), problem = (state.local.problems || {})[x.id];
  // The connector of its event is gone or »Aus«, or no longer names the event.
  var gone = x.mode === 'event' && eventGone(x.event);
  if (problem === EVENT_GONE) { gone = true; problem = ''; }
  return '<div class="list-row">' + agentIcon(def || { name: agentName(x.agent) }, 32) +
    '<span class="list-main"><b>' + esc(x.name) + '</b><span class="muted">' + esc(execWhen(x)) + (withAgent ? ' · ' + esc(agentName(x.agent)) : '') +
    (!def ? ' · <span class="text-warn">Agent zurzeit nicht verfügbar</span>' : '') +
    (gone ? '<span class="text-err exec-problem">' + EVENT_GONE + '</span>' : '') +
    (problem ? '<span class="text-err exec-problem">Läuft nicht von selbst: ' + esc(problem) + '</span>' : '') + '</span></span>' +
    '<span class="row-btns">' + (x.mode === 'manual' && def ? '<button class="btn btn-sm btn-primary" data-exec-run="' + esc(x.id) + '">' + icon('play') + 'Starten</button>' : '') +
    '<button class="btn btn-sm" data-exec-edit="' + esc(x.id) + '">Ändern</button></span></div>';
}
// The agent page is drawn anew only after a change of its executions (not while its form is filled).
function redrawAgent() { if (state.view.kind === 'agent' || state.view.kind === 'board') drawPane(); }
function executionsCard(a) {
  var list = ((state.local || {}).executions || []).filter(function (x) { return x.agent === agentKey(a); });
  if (!list.length) return '';
  return '<div class="card list-card"><h2 class="pad">Meine Ausführungen</h2>' + list.map(function (x) { return execRow(x, false); }).join('') + '</div>';
}

// ---- form fields (test run, execution values) ------------------------------------------------

function formFields(inputs, values, prefix, optional) {
  return (inputs || []).map(function (f) {
    var fid = prefix + f.id, req = f.required && !optional ? ' <span class="text-err">*</span>' : ' <span class="muted">(optional)</span>';
    var value = values && values[f.id] != null ? values[f.id] : f.default || '', control;
    if (f.type === 'select') {
      control = '<select id="' + fid + '"><option value="">–</option>' + (f.options || []).map(function (o) {
        return '<option value="' + esc(o.value) + '"' + (o.value === value ? ' selected' : '') + '>' + esc(o.label) + '</option>';
      }).join('') + '</select>';
    } else if (f.type === 'textarea') {
      control = '<textarea id="' + fid + '" rows="3" placeholder="' + esc(f.placeholder || '') + '">' + esc(value) + '</textarea>';
    } else if (f.type === 'folder' || f.type === 'file') {
      control = '<div class="input-wrap"><input type="text" id="' + fid + '" value="' + esc(value) + '" placeholder="' + esc(f.placeholder || '') + '" spellcheck="false">' +
        '<button class="btn btn-sm" data-pick="' + esc(f.type) + '" data-for="' + fid + '">Wählen …</button></div>';
    } else {
      control = '<input type="' + (f.type === 'date' ? 'date' : 'text') + '" id="' + fid + '" value="' + esc(value) + '" placeholder="' + esc(f.placeholder || '') + '" autocomplete="off">';
    }
    return '<div class="field"><label for="' + fid + '">' + esc(f.label || f.id) + req + '</label>' + control +
      (f.hint ? '<div class="hint">' + esc(f.hint) + '</div>' : '') + '</div>';
  }).join('');
}
function readFields(inputs, prefix) {
  var values = {};
  (inputs || []).forEach(function (f) { var el = $(prefix + f.id); if (el && el.value.trim()) values[f.id] = el.value.trim(); });
  return values;
}
function bindPickers(root) {
  root.querySelectorAll('[data-pick]').forEach(function (b) {
    b.onclick = function () {
      b.disabled = true;
      choose(b.dataset.pick).then(function (v) { if (v) $(b.dataset.for).value = v; })
        .catch(function (e) { toast(e.message); }).then(function () { b.disabled = false; });
    };
  });
}
function problemsHtml(message) {
  var list = String(message || '').split(' · ');
  return list.length > 1 ? '<ul class="problems">' + list.map(function (p) { return '<li>' + esc(p) + '</li>'; }).join('') + '</ul>' : esc(message);
}

// ---- execution sheet -----------------------------------------------------------------------

var DAYS = [['1', 'Mo'], ['2', 'Di'], ['3', 'Mi'], ['4', 'Do'], ['5', 'Fr'], ['6', 'Sa'], ['0', 'So']];
// ---- the plan of a regular run --------------------------------------------------------------
// Two ways: »in Abständen« – every x minutes or hours on chosen days, optionally only between two
// hours – or »zu festen Zeiten« – one or more times on chosen days. Stored as a cron; fixed times
// with different minutes need several (»;«, own executions only; the router takes one). A plan
// made in a chat that this cannot show stays until the user picks anew.
var EVERY = { min: [5, 10, 15, 20, 30], hour: [1, 2, 3, 4, 6, 8, 12] };
function cronDaysField(days) {
  var nums = days.map(Number).map(function (d) { return d === 0 ? 7 : d; }).sort(function (a, b) { return a - b; });
  if (nums.length === 7 || !nums.length) return '*';
  var runs = [], start = nums[0], prev = nums[0];
  nums.slice(1).concat([null]).forEach(function (n) {
    if (n === prev + 1) { prev = n; return; }
    runs.push(start === prev ? String(start % 7) : start + '-' + (prev % 7 === 0 ? 7 : prev));
    start = prev = n;
  });
  return runs.join(',');
}
function parseDays(field) {
  var days = [];
  if (field === '*') return ['0', '1', '2', '3', '4', '5', '6'];
  if (!/^[0-7,-]+$/.test(field)) return null;
  field.split(',').forEach(function (p) {
    var r = p.split('-').map(Number);
    if (r.length === 1) days.push(String(r[0] % 7));
    else for (var d = r[0]; d <= r[1]; d++) days.push(String(d % 7));
  });
  return days.filter(function (d, i) { return days.indexOf(d) === i; });
}
function two(n) { return ('0' + n).slice(-2); }
// parsePlan: the choice a cron stands for, or null.
function parsePlan(cron) {
  var parts = String(cron || '').split(';').map(function (x) { return x.trim(); }).filter(Boolean);
  if (!parts.length) return null;
  var fields = parts.map(function (x) { return x.split(/\s+/); });
  if (fields.some(function (f) { return f.length !== 5 || f[2] !== '*' || f[3] !== '*' || f[4] !== fields[0][4]; })) return null;
  var days = parseDays(fields[0][4]);
  if (!days) return null;
  // Fixed times: every part a minute and one or more hours.
  if (fields.every(function (f) { return /^\d+$/.test(f[0]) && /^\d+(,\d+)*$/.test(f[1]); })) {
    var times = [];
    fields.forEach(function (f) { f[1].split(',').forEach(function (h) { times.push(two(h) + ':' + two(f[0])); }); });
    times.sort();
    return { kind: 'times', times: times, days: days, every: 1, unit: 'hour', from: '', to: '' };
  }
  if (parts.length !== 1) return null;
  var m = fields[0][0], h = fields[0][1];
  var hm = /^(\*|(\d+)-(\d+))(?:\/(\d+))?$/.exec(h);
  if (!hm) return null;
  var plan = { kind: 'every', days: days, times: ['07:00'], from: hm[2] || '', to: hm[3] || '' };
  var mm = /^(?:\*|0)\/(\d+)$/.exec(m);
  if (mm && !hm[4]) { plan.unit = 'min'; plan.every = +mm[1]; }
  else if (m === '0,30' && !hm[4]) { plan.unit = 'min'; plan.every = 30; }
  else if (m === '0') { plan.unit = 'hour'; plan.every = +(hm[4] || 1); }
  else return null;
  return EVERY[plan.unit].indexOf(plan.every) >= 0 ? plan : null;
}
// planCron: the cron of a choice; fixed times are grouped by their minute.
function planCron(plan) {
  var d = cronDaysField(plan.days);
  if (plan.kind === 'times') {
    var byMinute = {};
    plan.times.forEach(function (t) { var x = t.split(':'); (byMinute[+x[1]] = byMinute[+x[1]] || []).push(+x[0]); });
    return Object.keys(byMinute).sort(function (a, b) { return a - b; }).map(function (m) {
      return m + ' ' + byMinute[m].sort(function (a, b) { return a - b; }).filter(function (h, i, all) { return all.indexOf(h) === i; }).join(',') + ' * * ' + d;
    }).join('; ');
  }
  var span = plan.from !== '' && plan.to !== '' ? (+plan.from) + '-' + (+plan.to) : '*';
  if (plan.unit === 'min') return '*/' + plan.every + ' ' + span + ' * * ' + d;
  return '0 ' + (plan.every > 1 ? span + '/' + plan.every : span) + ' * * ' + d;
}
// scheduleFields: the choice in a sheet; ids start with the prefix. One: only one cron (router).
function scheduleFields(p, cron) {
  var plan = parsePlan(cron), raw = cron && !plan;
  plan = plan || { kind: 'times', times: ['07:00'], days: ['1', '2', '3', '4', '5'], every: 1, unit: 'hour', from: '', to: '' };
  var opt = function (v, label, cur) { return '<option value="' + v + '"' + (String(v) === String(cur) ? ' selected' : '') + '>' + label + '</option>'; };
  var hours = function (cur) { var o = opt('', '–', cur); for (var i = 0; i < 24; i++) o += opt(String(i), i + ' Uhr', cur); return o; };
  var kind = function (k, label) {
    return '<label class="mode"><input type="radio" name="' + p + 'kind" value="' + k + '"' + (plan.kind === k ? ' checked' : '') + '><span><b>' + label + '</b></span></label>';
  };
  return (raw ? '<div class="callout" id="' + p + 'raw">' + icon('clock') + '<span>Bisher: ' + esc(cronText(cron)) + '</span></div>' : '') +
    '<div class="field"><div class="modes">' + kind('every', 'In Abständen') + kind('times', 'Zu festen Zeiten') + '</div></div>' +
    '<div id="' + p + 'every"><div class="field"><label>Alle</label><div class="span-row"><select id="' + p + 'n"></select><select id="' + p + 'unit">' +
      opt('min', 'Minuten', plan.unit) + opt('hour', 'Stunden', plan.unit) + '</select></div></div>' +
      '<div class="field"><label>Nur zwischen (optional)</label><div class="span-row"><select id="' + p + 'from">' + hours(plan.from) + '</select>' +
      '<span>und</span><select id="' + p + 'to">' + hours(plan.to) + '</select></div></div></div>' +
    '<div id="' + p + 'times" class="field"><label>Um</label><div class="times" id="' + p + 'tlist">' + plan.times.map(function (t) {
      return '<span class="time-item"><input type="time" value="' + esc(t) + '"><button class="btn btn-sm btn-ghost" data-tdel title="Entfernen">' + icon('x') + '</button></span>';
    }).join('') + '<button class="btn btn-sm" id="' + p + 'tadd">' + icon('plus') + 'Zeit</button></div></div>' +
    '<div class="field"><label>An diesen Tagen</label><div class="days" id="' + p + 'days">' + DAYS.map(function (d) {
      return '<label class="day"><input type="checkbox" value="' + d[0] + '"' + (!raw && plan.days.indexOf(d[0]) >= 0 ? ' checked' : '') + '>' + d[1] + '</label>';
    }).join('') + '</div></div>' +
    '<div class="hint" id="' + p + 'says"></div>' +
    '<span class="hidden" id="' + p + 'every0">' + (plan.kind === 'every' ? plan.every : '') + '</span>';
}
function bindSchedule(p) {
  var fillN = function (keep) {
    var unit = $(p + 'unit').value, cur = keep || $(p + 'n').value;
    $(p + 'n').innerHTML = EVERY[unit].map(function (n) { return '<option value="' + n + '"' + (String(n) === String(cur) ? ' selected' : '') + '>' + n + '</option>'; }).join('');
  };
  var show = function () {
    var kind = (document.querySelector('[name=' + p + 'kind]:checked') || {}).value || 'times';
    $(p + 'every').classList.toggle('hidden', kind !== 'every');
    $(p + 'times').classList.toggle('hidden', kind !== 'times');
    var r = readSchedule(p);
    $(p + 'says').textContent = r.cron ? 'Läuft: ' + cronText(r.cron) + '.' : r.error || '';
  };
  var bindTimes = function () {
    $(p + 'tlist').querySelectorAll('input').forEach(function (i) { i.onchange = i.oninput = show; });
    $(p + 'tlist').querySelectorAll('[data-tdel]').forEach(function (b) {
      b.onclick = function () { if ($(p + 'tlist').querySelectorAll('.time-item').length > 1) b.parentNode.remove(); show(); };
    });
  };
  fillN($(p + 'every0').textContent);
  $(p + 'unit').onchange = function () { fillN(); show(); };
  [p + 'n', p + 'from', p + 'to'].forEach(function (id) { $(id).onchange = show; });
  document.querySelectorAll('[name=' + p + 'kind]').forEach(function (r) { r.onchange = show; });
  $(p + 'days').querySelectorAll('input').forEach(function (c) { c.onchange = show; });
  $(p + 'tadd').onclick = function () {
    var item = document.createElement('span');
    item.className = 'time-item';
    item.innerHTML = '<input type="time" value="12:00"><button class="btn btn-sm btn-ghost" data-tdel title="Entfernen">' + icon('x') + '</button>';
    $(p + 'tlist').insertBefore(item, $(p + 'tadd'));
    bindTimes();
    show();
  };
  bindTimes();
  show();
}
// readSchedule: {cron} or {error}; {keep: true} when nothing was picked for a plan from a chat.
function readSchedule(p, one) {
  var days = [].slice.call($(p + 'days').querySelectorAll('input:checked')).map(function (c) { return c.value; });
  if (!days.length) return $(p + 'raw') ? { keep: true } : { error: 'Bitte mindestens einen Tag wählen.' };
  var kind = (document.querySelector('[name=' + p + 'kind]:checked') || {}).value || 'times';
  if (kind === 'times') {
    var times = [].slice.call($(p + 'tlist').querySelectorAll('input')).map(function (i) { return i.value; }).filter(Boolean);
    if (!times.length) return { error: 'Bitte mindestens eine Uhrzeit angeben.' };
    var cron = planCron({ kind: 'times', times: times, days: days });
    if (one && cron.indexOf(';') >= 0) return { error: 'Hier müssen alle Uhrzeiten dieselben Minuten haben (z. B. 07:00 und 12:00).' };
    return { cron: cron };
  }
  var from = $(p + 'from').value, to = $(p + 'to').value;
  if ((from === '') !== (to === '') || (from !== '' && +from > +to)) return { error: 'Bitte zwei Uhrzeiten wählen, die erste früher.' };
  return { cron: planCron({ kind: 'every', every: +$(p + 'n').value, unit: $(p + 'unit').value, days: days, from: from, to: to }) };
}

// boardKpis: the kpi blocks of an evaluation's page – label and expression, for »Nur melden, wenn«.
function boardKpis(page) {
  var out = [];
  (function walk(v) {
    if (Array.isArray(v)) { v.forEach(walk); return; }
    if (!v || typeof v !== 'object') return;
    if (v.type === 'kpi' && typeof v.value === 'string') out.push({ label: String(v.label || v.value), value: v.value });
    Object.keys(v).forEach(function (k) { if (k !== 'data') walk(v[k]); });
  })(page && page.layout);
  return out;
}
// notifyFields: »Nur melden, wenn« – Kennzahl, über/unter, Grenze; '' without kpis.
function notifyFields(kpis, n) {
  n = n || {};
  if (!kpis.length) return '';
  return '<div class="field"><label for="x-kpi">Nur melden, wenn</label><div class="span-row">' +
    '<select id="x-kpi"><option value="">–</option>' + kpis.map(function (k, i) {
      return '<option value="' + i + '"' + (k.value === n.value ? ' selected' : '') + '>' + esc(k.label) + '</option>';
    }).join('') + '</select>' +
    '<select id="x-op"><option value="over"' + (n.op !== 'under' ? ' selected' : '') + '>über</option>' +
    '<option value="under"' + (n.op === 'under' ? ' selected' : '') + '>unter</option></select>' +
    '<input type="number" step="any" id="x-limit" aria-label="Grenze" placeholder="Grenze" value="' + (n.value && n.limit != null ? esc(String(n.limit)) : '') + '">' +
    '</div></div>';
}

function execSheet(key, x) {
  x = x || { agent: key, mode: 'manual', values: {} };
  var def = agentDef(key);
  var local = !def && key.indexOf('local:') === 0 ? localAgentById(key.slice(6)) : null;
  var inputs = def ? def.inputs : local ? (local.live || local.draft).inputs : [];
  var shape = def || (local ? local.live || local.draft : null) || {};
  var kpis = shape.output && shape.output.type === 'board' ? boardKpis(shape.board) : [];
  if (x.notify && x.notify.value && !kpis.some(function (k) { return k.value === x.notify.value; })) {
    kpis = kpis.concat([{ label: x.notify.label || 'Kennzahl', value: x.notify.value }]);
  }
  var auto = x.id && (state.autos || []).filter(function (a) { return a.execution === x.id; })[0];
  var next = auto && auto.status === 'active' ? auto.next : 0;
  var choice = eventChoice(x.event);
  var mode = function (m, label, sub) {
    return '<label class="mode"><input type="radio" name="xm" value="' + m + '"' + (x.mode === m ? ' checked' : '') + '><span><b>' + label + '</b></span></label>';
  };
  var board = shape.output && shape.output.type === 'board';
  sheet('<div class="sheet-head"><div class="sheet-title">' + (board && x.mode !== 'manual' ? 'Automatisch aktualisieren' : x.id ? 'Ausführung ändern' : 'Ausführung anlegen') + '</div>' +
    '<div class="muted">' + esc(agentName(key)) + '</div></div>' +
    '<div class="sheet-body">' +
    '<div class="field"><label for="x-name">Name</label><input type="text" id="x-name" value="' + esc(x.name || '') + '" placeholder="' + esc(agentName(key)) + '"></div>' +
    '<div class="field"><label>Wann</label><div class="modes">' + mode('manual', 'Auf Knopfdruck') +
      mode('schedule', 'Regelmäßig') + mode('event', 'Wenn etwas passiert') + '</div></div>' +
    '<div id="x-schedule" class="sub-block">' +
      scheduleFields('xs-', x.schedule && x.schedule.cron) + (next ? '<div class="callout">' + icon('clock') + '<span>Nächster Lauf: ' + esc(until(next)) + '</span></div>' : '') + '</div>' +
    '<div id="x-event" class="sub-block"></div>' +
    (inputs && inputs.length ? '<div class="field-group"><div class="section-title">Werte</div>' + formFields(inputs, x.values, 'xv-') + '</div>' : '') +
    notifyFields(kpis, x.notify) +
    '<div class="callout err hidden" id="x-err"></div></div>' +
    '<div class="sheet-foot">' + (x.id ? '<button class="btn btn-danger" id="x-del">Löschen</button>' : '') +
    '<div class="right"><button class="btn" id="x-cancel">Abbrechen</button><button class="btn btn-primary" id="x-save">Speichern</button></div></div>', true);
  var show = function () {
    var m = (document.querySelector('[name=xm]:checked') || {}).value || 'manual';
    $('x-schedule').classList.toggle('hidden', m !== 'schedule');
    $('x-event').classList.toggle('hidden', m !== 'event');
    $('x-save').disabled = m === 'event' && !eventChosen(choice);
    if ($('x-kpi')) {
      $('x-op').classList.toggle('hidden', !$('x-kpi').value);
      $('x-limit').classList.toggle('hidden', !$('x-kpi').value);
    }
  };
  document.querySelectorAll('[name=xm]').forEach(function (r) { r.onchange = show; });
  if ($('x-kpi')) $('x-kpi').onchange = show;
  bindEventBlock(choice, agentName(key), show);
  bindSchedule('xs-');
  bindPickers($('sheet'));
  $('x-cancel').onclick = closeSheet;
  if ($('x-del')) {
    $('x-del').onclick = function () {
      if (!$('x-del').dataset.sure) { $('x-del').dataset.sure = '1'; $('x-del').textContent = 'Wirklich löschen?'; return; }
      api('POST', 'exec/delete', { id: x.id }).then(function () { closeSheet(); toast('Ausführung gelöscht.'); loadLocal().then(redrawAgent); loadAutos(); })
        .catch(function (e) { $('x-err').innerHTML = problemsHtml(e.message); $('x-err').classList.remove('hidden'); });
    };
  }
  $('x-save').onclick = function () {
    var m = (document.querySelector('[name=xm]:checked') || {}).value || 'manual';
    var out = { id: x.id || '', agent: key, name: $('x-name').value.trim(), mode: m, values: readFields(inputs, 'xv-') };
    if (m === 'schedule') {
      var plan = readSchedule('xs-');
      if (plan.error) { $('x-err').textContent = plan.error; $('x-err').classList.remove('hidden'); return; }
      out.schedule = plan.keep ? x.schedule : { cron: plan.cron, tz: (x.schedule && x.schedule.tz) || '' };
    }
    if (m === 'event') {
      var picked = eventRead(choice, function (id) { return $(id) ? $(id).value : ''; });
      if (picked.error) { $('x-err').textContent = picked.error; $('x-err').classList.remove('hidden'); return; }
      out.event = picked.event;
    }
    if ($('x-kpi') && $('x-kpi').value) {
      var k = kpis[+$('x-kpi').value], limit = parseFloat($('x-limit').value);
      if (!isFinite(limit)) { $('x-err').textContent = 'Bitte eine Grenze angeben.'; $('x-err').classList.remove('hidden'); return; }
      out.notify = { value: k.value, label: k.label, op: $('x-op').value, limit: limit };
    }
    $('x-save').disabled = true;
    api('POST', 'exec/save', { exec: out }).then(function () {
      closeSheet();
      toast('Gespeichert.');
      loadLocal().then(redrawAgent);
      setTimeout(loadAutos, 1500);
    }).catch(function (e) { $('x-err').innerHTML = problemsHtml(e.message); $('x-err').classList.remove('hidden'); $('x-save').disabled = false; });
  };
}

// ---- »Eigene Agenten« ------------------------------------------------------------------------

// outWord: the result of an agent in the user's words.
function outWord(o) { var t = (o || {}).type; return t === 'board' ? 'KI-Applikation' : t === 'file' ? 'Datei' : 'Antwort im Chat'; }
function minePage() {
  var L = state.local;
  var head = pageHead('Eigene Agenten', '',
    '<button class="btn btn-primary" data-new-agent>' + icon('plus') + 'Neuer Agent</button>');
  if (!L) return head + '<div class="loading small"><div class="spinner"></div></div>';
  var agents = L.agents || [], execs = L.executions || [];
  var list = agents.length ? '<div class="card list-card"><h2 class="pad">Meine Agenten</h2>' + agents.map(function (l) {
    var st = localState(l), d = l.draft || {};
    return '<button class="list-row" data-go-edit="' + esc(l.id) + '">' + agentIcon({ name: d.name || l.id, icon: d.icon, category: '_local' }, 34) +
      '<span class="list-main"><b>' + esc(d.name || l.id) + '</b><span class="muted">' + esc(d.description || '') + '</span></span>' +
      '<span class="list-side"><span class="pill pill-muted">' + outWord(d.output) + '</span><span class="pill ' + st[1] + '">' + esc(st[0]) + '</span>' + submissionPill(l.id) + '</span>' + icon('chevron') + '</button>';
  }).join('') + '</div>'
    : '<div class="empty-card">' + tile('spark', 'teal') + '<div><b>Noch keine eigenen Agenten</b><div class="muted">Noch keine.</div></div></div>';
  var xs = '<div class="card list-card"><h2 class="pad">Meine Ausführungen</h2>' + (execs.length ? execs.map(function (x) { return execRow(x, true); }).join('')
    : '<div class="empty pad">Noch keine.</div>') + '</div>';
  var tip = '';
  return head + (L.error ? '<div class="callout err">' + esc(L.error) + '</div>' : '') + sharedCard() + list + xs + tip;
}
function bindMine() {
  bindPage();
  bindLocalButtons($('main'));
  bindShared($('main'));
  loadShares();
  var n = $('main').querySelector('[data-new-agent]');
  if (n) n.onclick = function () { state.edit = null; state.eventStart = null; go({ kind: 'edit', id: '' }); };
}

// ---- the editor ------------------------------------------------------------------------------
// The user sees words, not internals: fields by their label ({{Name des Kunden}} in the task,
// turned into {{name_des_kunden}} when saved), ids made from names, permissions as plain choices.

var TYPES = [['text', 'Text'], ['textarea', 'Längerer Text'], ['date', 'Datum'], ['select', 'Auswahl'], ['file', 'Datei'], ['folder', 'Ordner']];
var ABILITIES = [['websearch', 'Im Internet suchen'], ['webfetch', 'Webseiten öffnen'], ['read', 'Dateien lesen'], ['edit', 'Dateien anlegen und ändern'],
  ['external_directory', 'Außerhalb des Arbeitsordners arbeiten'], ['bash', 'Programme auf dem Rechner ausführen']];
// Values every agent knows, by the words the user sees.
var BUILTIN_WORDS = { 'date.de': 'Datum heute', date: 'Datum heute (JJJJ-MM-TT)', time: 'Uhrzeit', home: 'Persönlicher Ordner',
  'output.file': 'Ergebnisdatei', 'output.folder': 'Ergebnisordner', 'output.name': 'Dateiname', 'output.stem': 'Dateiname ohne Endung' };

function slug(text, sep) {
  return String(text || '').toLowerCase().replace(/ä/g, 'ae').replace(/ö/g, 'oe').replace(/ü/g, 'ue').replace(/ß/g, 'ss')
    .replace(/[^a-z0-9]+/g, sep).replace(new RegExp('^\\' + sep + '+|\\' + sep + '+$', 'g'), '');
}
// The words of each placeholder for these fields.
function wordsOf(inputs) {
  var w = {};
  Object.keys(BUILTIN_WORDS).forEach(function (k) { w[k] = BUILTIN_WORDS[k]; });
  inputs.forEach(function (f) {
    if (!f.id) return;
    var label = f.label || f.id;
    if (f.type === 'date') { w[f.id + '.de'] = label; w[f.id] = label + ' (JJJJ-MM-TT)'; }
    else if (f.type === 'select') { w[f.id + '.label'] = label; w[f.id] = label + ' (Kürzel)'; }
    else w[f.id] = label;
  });
  return w;
}
var PH = /\{\{\s*([^}|]+?)\s*(\|[^}]*)?\}\}/g;
function toWords(text, inputs) {
  var w = wordsOf(inputs);
  return String(text || '').replace(PH, function (m, name, rest) { return w[name] ? '{{' + w[name] + (rest || '') + '}}' : m; });
}
function fromWords(text, inputs) {
  var w = wordsOf(inputs), back = {};
  Object.keys(w).forEach(function (k) { back[w[k].toLowerCase()] = k; });
  return String(text || '').replace(PH, function (m, name, rest) {
    var k = back[name.toLowerCase()];
    return k ? '{{' + k + (rest || '') + '}}' : m;
  });
}

function editState(id) {
  var remote = state.view.kind === 'redit';
  if (state.edit && state.edit.id === id && !!state.edit.remote === remote) return state.edit;
  if (remote) return null; // loaded by remoteEdit (steward.js)
  var l = id ? localAgentById(id) : null;
  if (id && !l) return null;
  var def = l ? JSON.parse(JSON.stringify(l.draft)) : { id: '', name: '', description: '', inputs: [], prompt: '', output: { type: 'text' }, permissions: [] };
  state.edit = { id: id, def: prepareDef(def), local: l, dirty: false };
  return state.edit;
}
// prepareDef: a definition as the editor shows it – texts in words.
function prepareDef(def) {
  def.inputs = def.inputs || [];
  def.permissions = (def.permissions || []).map(function (p) { return typeof p === 'string' ? JSON.parse(p) : p; });
  def.output = def.output || { type: 'text' };
  // Texts as the user reads them.
  ['prompt', 'title'].forEach(function (k) { def[k] = toWords(def[k], def.inputs); });
  def.output.folder = toWords(def.output.folder, def.inputs);
  def.output.name = toWords(def.output.name, def.inputs);
  def.directory = toWords(def.directory, def.inputs);
  return def;
}
// storedDef: the editor's definition with the texts turned back into placeholders.
function storedDef(d) {
  var body = JSON.parse(JSON.stringify(d));
  ['prompt', 'title'].forEach(function (k) { body[k] = fromWords(body[k], body.inputs); });
  if (body.output.type === 'file') {
    body.output.folder = fromWords(body.output.folder, body.inputs);
    body.output.name = fromWords(body.output.name, body.inputs);
  }
  body.directory = fromWords(body.directory, body.inputs);
  if (!body.directory) delete body.directory;
  return body;
}
// The choice of a permission for an ability: the rule for all of it (resource *), else none.
function abilityChoice(perms, action) {
  var p = perms.filter(function (x) { return x.action === action && (x.resource || '*') === '*'; })[0];
  return p ? p.effect : '';
}
function editPage(id) {
  if (!state.local) return pageHead('Agent', '') + '<div class="loading small"><div class="spinner"></div></div>';
  var ed = editState(id);
  if (!ed) return pageHead('Agent', '') + (state.view.kind === 'redit' ? '<div class="loading small"><div class="spinner"></div></div>' : '<div class="callout">Diesen Agenten gibt es nicht mehr.</div>');
  var d = ed.def, l = ed.local, r = ed.remote, st = r ? remoteState(r) : l ? localState(l) : ['Neu', 'pill-muted'];
  var model = d.model || {};
  var opt = function (v, label, cur) { return '<option value="' + esc(v) + '"' + (v === cur ? ' selected' : '') + '>' + esc(label) + '</option>'; };
  var models = (state.local.models || []);
  var inputs = d.inputs.map(function (f, i) {
    return '<div class="ed-input" data-in="' + i + '">' +
      '<div class="ed-grid">' +
      '<label>Bezeichnung<input type="text" data-k="label" value="' + esc(f.label || '') + '" placeholder="z. B. Name des Kunden"></label>' +
      '<label>Art<select data-k="type">' + TYPES.map(function (t) { return opt(t[0], t[1], f.type || 'text'); }).join('') + '</select></label>' +
      '<label>Vorbelegt mit<input type="text" data-k="default" value="' + esc(f.default || '') + '"></label>' +
      '<label class="switch ed-req"><input type="checkbox" data-k="required"' + (f.required ? ' checked' : '') + '> Muss ausgefüllt werden</label>' +
      '<label class="span2">Hilfetext unter dem Feld<input type="text" data-k="hint" value="' + esc(f.hint || '') + '"></label>' +
      (f.type === 'select' ? '<label class="span2">Möglichkeiten – eine pro Zeile<textarea data-k="options" rows="3">' +
        esc((f.options || []).map(function (o) { return o.label; }).join('\n')) + '</textarea></label>' : '') +
      '</div><div class="ed-row-btns"><button class="btn btn-sm btn-ghost" data-mv="-1" title="Nach oben">↑</button><button class="btn btn-sm btn-ghost" data-mv="1" title="Nach unten">↓</button>' +
      '<button class="btn btn-sm btn-ghost" data-rm title="Entfernen">' + icon('x') + '</button></div></div>';
  }).join('');
  var abilities = ABILITIES.map(function (a) {
    var cur = abilityChoice(d.permissions, a[0]);
    return '<div class="ed-perm"><span>' + esc(a[1]) + '</span><select data-ability="' + a[0] + '">' + opt('', 'wie üblich', cur) +
      opt('allow', 'ohne Nachfrage', cur) + opt('ask', 'nachfragen', cur) + opt('deny', 'nie', cur) + '</select></div>';
  }).join('');
  var fileOut = d.output.type === 'file', boardOut = d.output.type === 'board';
  // »KI-Applikation« only with the plugin opencode-ansichten; one that is already stays visible.
  var boardChoice = state.local.board || boardOut;
  var vlist = r ? (r.versions || []).slice() : l ? (l.versions || []).slice().reverse() : [];
  var liveVersion = r ? r.published_version : l && l.live ? l.live.version : 0;
  var versions = vlist.length ? '<div class="card list-card"><h2 class="pad">Frühere Fassungen</h2>' + vlist.map(function (v) {
    return '<div class="list-row"><span class="pill ' + (liveVersion === v.version ? 'pill-ok' : 'pill-muted') + ' fixed">' + v.version + '</span>' +
      '<span class="list-main"><b>' + esc(v.note || 'ohne Notiz') + '</b><span class="muted">' + esc(when(v.at || v.created_at)) + (v.author ? ' · ' + esc(v.author) : '') + '</span></span>' +
      '<button class="btn btn-sm" data-restore="' + v.version + '">Wiederherstellen</button></div>';
  }).join('') + '</div>' : '';
  var actions = '<button class="btn" id="ed-save">Speichern</button><button class="btn" id="ed-test">' + icon('play') + 'Ausprobieren</button>' +
    '<button class="btn btn-primary" id="ed-live">Freischalten</button><button class="btn btn-ghost" id="ed-more" title="Mehr">' + icon('more') + '</button>';
  var sub = '<span class="pill ' + st[1] + '">' + esc(st[0]) + '</span>' + (r ? ' · ' + esc(scopeName(r.scope)) : '') +
    (!r && state.eventStart && state.eventStart.id === (id || '') ? ' · Startet bei: ' + esc(eventLabel(state.eventStart.server, state.eventStart.event)) : '') +
    (l && l.from ? (l.from.indexOf('shared:') === 0 ? ' · Von ' + esc(l.from.slice(7)) + ' geteilt' : ' · Kopie von ' + esc(agentName(l.from.split('@')[0]))) : '') + (l ? submissionPill(l.id) : '');
  return pageHead(esc(d.name || 'Neuer Agent'), sub, actions, '<a class="link back" data-go="' + (r ? 'manage' : 'mine') + '">' + icon('back') + '</a>') +
    '<div class="callout err hidden" id="ed-err"></div>' +
    '<div class="card"><h2>Allgemein</h2><div class="ed-grid">' +
      '<label>Name<input type="text" id="ed-name" value="' + esc(d.name || '') + '" placeholder="z. B. Kundenbrief"></label>' +
      '<label>Kurzbeschreibung<input type="text" id="ed-desc" value="' + esc(d.description || '') + '" placeholder="Was der Agent erledigt"></label>' +
      '<label class="span2">Arbeitsordner (optional)<div class="input-wrap"><input type="text" id="ed-dir" value="' + esc(d.directory || '') + '" spellcheck="false">' +
        '<button class="btn btn-sm" data-pick="folder" data-for="ed-dir">Wählen …</button></div></label>' +
      (r ? '<label>Gruppe<select id="ed-cat">' + ((state.manage || {}).categories || []).map(function (c) { return opt(c.id, c.name, d.category); }).join('') + '</select></label>' : '') +
    '</div></div>' +
    '<div class="card"><h2>Eingabe</h2>' + inputs +
      '<button class="btn btn-sm" id="ed-add-in">' + icon('plus') + 'Feld hinzufügen</button></div>' +
    '<div class="card"><h2>Auftrag</h2>' +
      '<div class="field"><label for="ed-prompt">Was soll der Agent tun?</label><textarea id="ed-prompt" rows="10" placeholder="Beschreibe die Aufgabe vollständig.">' + esc(d.prompt || '') + '</textarea>' +
      '<div class="hint">Einfügen, was bei der Eingabe angegeben wurde:</div><div class="chips" id="ed-chips">' + chipsHtml(d) + '</div></div>' +
      '<div class="field"><label for="ed-title">Titel des Chats</label><input type="text" id="ed-title" value="' + esc(d.title || '') + '" placeholder="z. B. Brief an …"></div></div>' +
    acCard(d, abilities) +
    '<div class="card"><h2>Ergebnis</h2>' +
      '<div class="modes"><label class="mode"><input type="radio" name="ed-out" value="text"' + (!fileOut ? ' checked' : '') + '><span><b>Antwort im Chat</b></span></label>' +
      '<label class="mode"><input type="radio" name="ed-out" value="file"' + (fileOut ? ' checked' : '') + '><span><b>Datei</b><span class="muted">z. B. Word, PDF oder Excel</span></span></label>' +
      (boardChoice ? '<label class="mode"><input type="radio" name="ed-out" value="board"' + (boardOut ? ' checked' : '') + (state.local.board ? '' : ' disabled') + '><span><b>KI-Applikation</b></span></label>' : '') + '</div>' +
      '<div class="hint">' + (boardOut || d.inputs.length ? 'Erscheint unter KI-Applikationen.' : '') + '</div>' +
      '<div class="ed-grid' + (fileOut ? '' : ' hidden') + '" id="ed-file" style="margin-top:12px">' +
      '<label>Speichern in<div class="input-wrap"><input type="text" id="ed-folder" value="' + esc(d.output.folder || '') + '" spellcheck="false">' +
        '<button class="btn btn-sm" data-pick="folder" data-for="ed-folder">Wählen …</button></div></label>' +
      '<label>Dateiname<input type="text" id="ed-fname" value="' + esc(d.output.name || '') + '" placeholder="z. B. Brief.docx"></label></div>' +
      (boardOut ? '<div class="board-host ed-board" id="ed-board"></div>' : '') + '</div>' +
    '<div class="card"><h2>Modell</h2><div class="ed-grid">' +
      '<label>Modell<select id="ed-model">' + opt('', 'Standard', model.id || '') + models.map(function (m) { return opt(m, m, model.id || ''); }).join('') +
        (model.id && models.indexOf(model.id) < 0 ? opt(model.id, model.id, model.id) : '') + '</select></label>' +
      '<label>Gründlichkeit<select id="ed-variant">' + opt('', 'Standard', model.variant || '') + opt('low', 'schnell', model.variant) + opt('medium', 'mittel', model.variant) + opt('high', 'gründlich', model.variant) + '</select></label></div></div>' +
    (r && r.assignment ? assignmentCard(r) : '') + versions;
}

function chipsHtml(d) {
  return d.inputs.filter(function (f) { return f.label; }).map(function (f) { return f.label; })
    .concat(['Datum heute', 'Uhrzeit']).concat(d.output.type === 'file' ? ['Ergebnisdatei'] : [])
    .map(function (c) { return '<button class="chip" data-ph="' + esc(c) + '">' + esc(c) + '</button>'; }).join('');
}
// readEditor: what the page shows into state.edit.def (texts still in words).
function readEditor() {
  var ed = state.edit;
  if (!ed || !$('ed-name')) return ed;
  var d = ed.def;
  d.name = $('ed-name').value.trim();
  d.description = $('ed-desc').value.trim();
  d.directory = $('ed-dir').value.trim();
  if ($('ed-cat')) d.category = $('ed-cat').value;
  d.title = $('ed-title').value;
  d.prompt = $('ed-prompt').value;
  var out = (document.querySelector('[name=ed-out]:checked') || {}).value || 'text';
  d.output = out === 'file' ? { type: 'file', folder: $('ed-folder').value.trim(), name: $('ed-fname').value.trim() } : { type: out === 'board' ? 'board' : 'text' };
  if (d.capabilities) delete d.knowledge;
  var m = $('ed-model').value, v = $('ed-variant').value;
  d.model = m ? { id: m, providerID: 'llmrouter' } : undefined;
  if (d.model && v) d.model.variant = v;
  var used = {};
  d.inputs = [].slice.call(document.querySelectorAll('[data-in]')).map(function (row) {
    var before = d.inputs[+row.dataset.in] || {};
    var get = function (k) { var el = row.querySelector('[data-k=' + k + ']'); return el ? (el.type === 'checkbox' ? el.checked : el.value) : undefined; };
    var f = { id: before.id || '', label: get('label').trim(), type: get('type'), required: get('required'),
      default: get('default'), placeholder: before.placeholder, hint: get('hint') };
    // A field keeps its id once it has one; a new one gets it from its label.
    if (!f.id && f.label) {
      var base = slug(f.label, '_').replace(/^(\d)/, 'f$1') || 'feld', n = base;
      for (var i = 2; used[n] || d.inputs.some(function (x, j) { return x.id === n && j !== +row.dataset.in; }); i++) n = base + i;
      f.id = n;
    }
    used[f.id] = true;
    var opts = get('options');
    if (f.type === 'select') {
      var old = before.options || [];
      f.options = opts === undefined ? old : opts.split('\n').map(function (line) {
        var label = line.trim();
        if (!label) return null;
        var had = old.filter(function (o) { return o.label === label; })[0];
        return { value: had ? had.value : slug(label, '-') || label, label: label };
      }).filter(Boolean);
    }
    Object.keys(f).forEach(function (k) { if (k !== 'id' && (f[k] === '' || f[k] === false || f[k] === undefined)) delete f[k]; });
    if (!f.type) f.type = 'text';
    return f;
  });
  // The plain choices replace the rules for all of an ability; other rules (from a chat) stay.
  var keep = d.permissions.filter(function (p) {
    return !ABILITIES.some(function (a) { return a[0] === p.action && (p.resource || '*') === '*'; });
  });
  document.querySelectorAll('[data-ability]').forEach(function (s) {
    if (s.value) keep.push({ action: s.dataset.ability, resource: '*', effect: s.value });
  });
  d.permissions = keep;
  if (!ed.id) d.id = slug(d.name, '-').slice(0, 40);
  return ed;
}
function redrawEditor() {
  var scroll = $('main').scrollTop;
  $('main').innerHTML = editPage(state.edit.id);
  bindEdit(state.edit.id);
  $('main').scrollTop = scroll;
}
function editError(message) {
  var box = $('ed-err');
  if (!message) { box.classList.add('hidden'); return; }
  box.innerHTML = icon('alert') + '<div>' + problemsHtml(message) + '</div>';
  box.classList.remove('hidden');
  $('main').scrollTop = 0;
}
// saveDraft stores what the editor shows, the texts turned back into placeholders.
function saveDraft() {
  var ed = readEditor(), d = ed.def;
  if (!d.name) return Promise.reject(new Error('Bitte einen Namen angeben.'));
  var body = storedDef(d);
  if (ed.remote) {
    return rapi('PUT', '/manage/agents/' + ed.id + '/draft', { definition: body }).then(function () {
      ed.dirty = false;
      return remoteEdit(ed.id, true).then(function () { return state.edit; });
    });
  }
  return api('POST', 'local/save', { agent: body }).then(function (l) {
    ed.dirty = false;
    var wasNew = !ed.id;
    // An agent begun with »+ Agent« at an event keeps that event for its execution.
    if (wasNew && state.eventStart && !state.eventStart.id) state.eventStart.id = l.id;
    state.edit = null;
    return loadLocal().then(function () {
      if (wasNew) { state.view = { kind: 'edit', id: l.id }; store('view', JSON.stringify(state.view)); }
      state.edit = null;
      editState(l.id);
      redrawEditor();
      drawSide();
      return l;
    });
  });
}
function bindEdit(id) {
  bindGo($('main'));
  if (!state.edit || !$('ed-name')) return;
  var main = $('main');
  main.oninput = function () { if (state.edit) state.edit.dirty = true; };
  bindPickers(main);
  var lastText = $('ed-prompt');
  ['ed-prompt', 'ed-title', 'ed-fname', 'ed-folder', 'ed-dir'].forEach(function (x) { $(x).onfocus = function () { lastText = $(x); }; });
  var bindChips = function () {
    main.querySelectorAll('[data-ph]').forEach(function (b) {
      b.onclick = function () {
        var el = lastText, text = '{{' + b.dataset.ph + '}}', at = el.selectionStart || el.value.length;
        el.value = el.value.slice(0, at) + text + el.value.slice(el.selectionEnd || at);
        el.focus();
        el.selectionStart = el.selectionEnd = at + text.length;
        state.edit.dirty = true;
      };
    });
  };
  bindChips();
  editorBoard(state.edit);
  acBind(state.edit);
  document.querySelectorAll('[name=ed-out]').forEach(function (r) { r.onchange = function () { readEditor(); redrawEditor(); }; });
  $('ed-add-in').onclick = function () { readEditor().def.inputs.push({ label: '', type: 'text' }); redrawEditor(); };
  main.querySelectorAll('[data-in]').forEach(function (row) {
    var i = +row.dataset.in;
    row.querySelector('[data-k=type]').onchange = function () { readEditor(); redrawEditor(); };
    // A renamed field keeps its place in the texts.
    // Only texts and chips change here: a redraw would take the focus from the next field.
    row.querySelector('[data-k=label]').onchange = function () {
      var before = (state.edit.def.inputs[i] || {}).label, ed = readEditor(), after = ed.def.inputs[i].label;
      if (before && after && before !== after) {
        var re = new RegExp('\\{\\{\\s*' + before.replace(/[.*+?^${}()|[\]\\]/g, '\\$&') + '(\\s*(?:\\([^)]*\\))?\\s*(?:\\|[^}]*)?)\\}\\}', 'g');
        var d = ed.def, fix = function (t) { return String(t || '').replace(re, '{{' + after + '$1}}'); };
        d.prompt = fix(d.prompt); d.title = fix(d.title);
        if (d.output.type === 'file') { d.output.folder = fix(d.output.folder); d.output.name = fix(d.output.name); }
        $('ed-prompt').value = d.prompt; $('ed-title').value = d.title;
        $('ed-folder').value = d.output.folder || ''; $('ed-fname').value = d.output.name || '';
        d.directory = fix(d.directory); $('ed-dir').value = d.directory || '';
      }
      $('ed-chips').innerHTML = chipsHtml(ed.def);
      bindChips();
    };
    row.querySelector('[data-rm]').onclick = function () { readEditor().def.inputs.splice(i, 1); redrawEditor(); };
    row.querySelectorAll('[data-mv]').forEach(function (b) {
      b.onclick = function () {
        var list = readEditor().def.inputs, j = i + +b.dataset.mv;
        if (j < 0 || j >= list.length) return;
        var x = list[i]; list[i] = list[j]; list[j] = x;
        redrawEditor();
      };
    });
  });
  main.querySelectorAll('[data-restore]').forEach(function (b) {
    b.onclick = function () {
      var remote = state.edit.remote;
      (remote ? rapi('POST', '/manage/agents/' + id + '/restore', { version: +b.dataset.restore }) : api('POST', 'local/restore', { id: id, version: +b.dataset.restore })).then(function () {
        toast('Fassung ' + b.dataset.restore + ' wiederhergestellt – noch nicht freigeschaltet.');
        if (remote) return remoteEdit(id, true);
        state.edit = null;
        return loadLocal().then(function () { editState(id); redrawEditor(); });
      }).catch(function (e) { editError(e.message); });
    };
  });
  if (state.edit.remote) bindAssignment(id, state.edit.remote);
  $('ed-save').onclick = function () {
    editError('');
    saveDraft().then(function () { toast('Gespeichert.'); }).catch(function (e) { editError(e.message); });
  };
  $('ed-test').onclick = function () {
    editError('');
    saveDraft().then(function (l) { if (state.edit.remote) trySheet(storedDef(state.edit.def)); else testSheet(l); }).catch(function (e) { editError(e.message); });
  };
  $('ed-live').onclick = function () {
    editError('');
    saveDraft().then(function (l) { if (state.edit.remote) publishSheet(state.edit); else liveSheet(l); }).catch(function (e) { editError(e.message); });
  };
  $('ed-more').onclick = function () {
    if (state.edit.remote) { popup($('ed-more'), remoteMenu(state.edit)); return; }
    var l = state.edit.local, items = [];
    if (l && l.live) items.push({ label: 'Ausführung anlegen …', icon: 'clock', act: function () { execSheet('local:' + l.id); } });
    if (l && state.me) items.push({ label: 'Mit Kollegen teilen …', icon: 'user', act: function () { shareSheet(l); } });
    if (l && submitScopes().length) items.push({ label: 'Für andere einreichen …', icon: 'spark', act: function () { submitSheet(l); } });
    if (l && l.live) items.push({ label: 'Nicht mehr anbieten', icon: 'pause', act: function () {
      api('POST', 'local/offline', { id: l.id }).then(function () { toast('„' + l.draft.name + '“ wird nicht mehr angeboten.'); state.edit = null; loadAgents(); loadLocal().then(function () { editState(l.id); redrawEditor(); }); })
        .catch(function (e) { editError(e.message); });
    } });
    if (l) items.push({ sep: true }, { label: 'Löschen …', icon: 'x', danger: true, act: function () { deleteSheet(l); } });
    if (!items.length) items.push({ label: 'Erst speichern', icon: 'pencil', act: function () {} });
    popup($('ed-more'), items);
  };
}
function testSheet(l) {
  var d = l.draft;
  sheet('<div class="sheet-head"><div class="sheet-title">„' + esc(d.name) + '“ ausprobieren</div></div>' +
    '<div class="sheet-body">' + (formFields(d.inputs, {}, 'tv-')) +
    '<div class="callout err hidden" id="tv-err"></div></div>' +
    '<div class="sheet-foot"><div class="right"><button class="btn" id="tv-cancel">Abbrechen</button><button class="btn btn-primary" id="tv-go">' + icon('play') + 'Starten</button></div></div>', true);
  bindPickers($('sheet'));
  $('tv-cancel').onclick = closeSheet;
  $('tv-go').onclick = function () {
    $('tv-go').disabled = true;
    api('POST', 'local/test', { id: l.id, values: readFields(d.inputs, 'tv-') }).then(function (run) { closeSheet(); openRunChat(run); })
      .catch(function (e) { $('tv-err').innerHTML = problemsHtml(e.message); $('tv-err').classList.remove('hidden'); $('tv-go').disabled = false; });
  };
}
// trySheet: a definition that is not stored here (handed in, or of a team) tried in an own chat.
function trySheet(def) {
  sheet('<div class="sheet-head"><div class="sheet-title">„' + esc(def.name) + '“ ausprobieren</div></div>' +
    '<div class="sheet-body">' + (formFields(def.inputs, {}, 'tv-')) +
    '<div class="callout err hidden" id="tv-err"></div></div>' +
    '<div class="sheet-foot"><div class="right"><button class="btn" id="tv-cancel">Abbrechen</button><button class="btn btn-primary" id="tv-go">' + icon('play') + 'Starten</button></div></div>', true);
  bindPickers($('sheet'));
  $('tv-cancel').onclick = closeSheet;
  $('tv-go').onclick = function () {
    $('tv-go').disabled = true;
    // An evaluation with a program runs without a chat; its data show in the review.
    api('POST', 'local/try', { agent: def, values: readFields(def.inputs, 'tv-') }).then(function (run) { closeSheet(); if (run.session_id) openRunChat(run); else toast('Gestartet.'); })
      .catch(function (e) { $('tv-err').innerHTML = problemsHtml(e.message); $('tv-err').classList.remove('hidden'); $('tv-go').disabled = false; });
  };
}
function liveSheet(l) {
  sheet('<div class="sheet-head"><div class="sheet-title">„' + esc(l.draft.name) + '“ freischalten</div>' +
    '</div>' +
    '<div class="sheet-body"><div class="field"><label for="lv-note">Was ist neu? (optional)</label><input type="text" id="lv-note" placeholder="z. B. Brief jetzt als Word-Datei"></div>' +
    '<div class="callout err hidden" id="lv-err"></div></div>' +
    '<div class="sheet-foot"><div class="right"><button class="btn" id="lv-cancel">Abbrechen</button><button class="btn btn-primary" id="lv-go">Freischalten</button></div></div>');
  $('lv-note').focus();
  $('lv-cancel').onclick = closeSheet;
  $('lv-go').onclick = function () {
    $('lv-go').disabled = true;
    api('POST', 'local/live', { id: l.id, note: $('lv-note').value }).then(function (res) {
      closeSheet();
      toast('„' + res.draft.name + '“ ist freigeschaltet.');
      state.edit = null;
      loadAgents();
      var start = state.eventStart && state.eventStart.id === l.id ? state.eventStart : null;
      if (start) state.eventStart = null;
      loadLocal().then(function () {
        editState(l.id);
        if (isView('edit', l.id)) redrawEditor();
        // Begun with »+ Agent« at an event: its execution, with that event chosen.
        if (start) execSheet('local:' + l.id, { agent: 'local:' + l.id, mode: 'event', values: {}, event: { server: start.server, event: start.event } });
      });
    }).catch(function (e) { $('lv-err').innerHTML = problemsHtml(e.message); $('lv-err').classList.remove('hidden'); $('lv-go').disabled = false; });
  };
}
function deleteSheet(l) {
  var n = ((state.local || {}).executions || []).filter(function (x) { return x.agent === 'local:' + l.id; }).length;
  sheet('<div class="sheet-head"><div class="sheet-title">„' + esc(l.draft.name || l.id) + '“ löschen?</div>' +
    '<div class="muted">' + (n ? 'Auch ' + n + (n === 1 ? ' Ausführung wird' : ' Ausführungen werden') + ' gelöscht. ' : '') + '</div></div>' +
    '<div class="sheet-foot"><div class="right"><button class="btn" id="dl-cancel">Abbrechen</button><button class="btn btn-danger" id="dl-go">Löschen</button></div></div>');
  $('dl-cancel').onclick = closeSheet;
  $('dl-go').onclick = function () {
    api('POST', 'local/delete', { id: l.id }).then(function () {
      closeSheet(); state.edit = null; toast('Gelöscht.'); loadAgents(); loadLocal(); go({ kind: 'mine' });
    }).catch(function (e) { toast(e.message); });
  };
}
