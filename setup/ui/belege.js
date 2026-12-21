/* Brain-Agent: »Belege« (docs/plan-belege-pruefen.md). The plugin checks beside the chat whether an
   answer's claims stand in the sources it read (src/belege.js) and keeps the checks per chat; the
   app reads them (belege.go, GET /api/belege) and tells of new ones and of running ones (event
   "belege").

   In the chat's title bar (drawChatBar in app.js) a button »Belege« beside »DSGVO« and
   »Sicherheit«, with their classes and behaviour (sicherheit.js, app.css): green all claims belegt,
   orange something ohne Beleg / ohne Quelle, red a contradiction or a finding in a file, grey nothing
   checked; the symbol pulses (`working`) while an answer is being checked; the number beside it says
   how many points are open. Its popover: the chat in one line, the findings per answer
   (contradictions first, with the source's words and a link to it; a click shows the answer),
   the files' findings, »Gründlich prüfen« with its cost first, and the Prüfberichte.

   Under each answer the chat view (its own frame, chatview.js) draws only a small coloured marker
   with the number of open points; a click opens the same popover for that answer
   ({brain: 'belege-open'}). Entries go to the frame by message ({brain: 'belege', session, entries}). */
'use strict';

// per chat: entries (checks, oldest first), running {message id: true}, reports [{path, name}];
// detail: per chat and answer 'ask' | 'started' (»Gründlich prüfen«); pop: the open popover {chatID, msg}
var belState = { entries: {}, running: {}, reports: {}, loading: {}, prices: null, detail: {}, pop: null };

function belPost(chatID, entries) {
  var f = typeof state !== 'undefined' && state.frame;
  var frame = typeof document !== 'undefined' && document.getElementById('chat-frame');
  if (!f || !f.base || !f.ready || !frame || !frame.contentWindow) return false;
  frame.contentWindow.postMessage({ brain: 'belege', session: chatID, entries: entries || belAll(chatID), prices: belState.prices }, f.base);
  return true;
}
// the checks and the ones running, as the frame takes them
function belAll(chatID) {
  var out = (belState.entries[chatID] || []).slice();
  Object.keys(belState.running[chatID] || {}).forEach(function (id) { out.push({ kind: 'laeuft', messageID: id }); });
  return out;
}

function belLoad(chatID) {
  if (!chatID || belState.loading[chatID]) return belState.loading[chatID] || null;
  belState.loading[chatID] = api('GET', 'belege?id=' + encodeURIComponent(chatID)).then(function (res) {
    belState.entries[chatID] = (res && res.entries) || [];
    belState.reports[chatID] = (res && res.berichte) || [];
    if (res && res.preise) belState.prices = res.preise;
    belPost(chatID);
    belPaint(chatID);
    return belState.entries[chatID];
  }).catch(function () { return null; }).then(function (entries) {
    delete belState.loading[chatID];
    return entries;
  });
  return belState.loading[chatID];
}

// a new check, or one that runs now / ended without a result: kept, sent on, the button follows
function belEvent(data) {
  if (!data || !data.sessionID || !data.entry || !data.entry.kind) return;
  var chatID = data.sessionID, e = data.entry, run = belState.running[chatID] || (belState.running[chatID] = {});
  if (e.kind === 'laeuft' && e.messageID) run[e.messageID] = true;
  if ((e.kind === 'aus' || e.kind === 'pruefung') && e.messageID) delete run[e.messageID];
  if (e.kind === 'pruefung') {
    (belState.entries[chatID] || (belState.entries[chatID] = [])).push(e);
    // a report of »Gründlich prüfen« lands in the chat's folder: the list anew
    if (belState.detail[chatID + ' ' + e.messageID] === 'started') belLoad(chatID);
  }
  belPost(chatID, [e]);
  belPaint(chatID);
}

// the frame is ready: everything known again
function belFrameReady() {
  Object.keys(belState.entries).forEach(function (id) { belPost(id); });
}

// ---- what a chat or an answer shows -------------------------------------------------------------

// the newest check per answer, in the order of the answers
function belLatest(chatID) {
  var by = {}, order = [];
  (belState.entries[chatID] || []).forEach(function (e) {
    if (!e || e.kind !== 'pruefung' || !e.messageID) return;
    if (!by[e.messageID]) order.push(e.messageID);
    if (!by[e.messageID] || String(by[e.messageID].at || '') <= String(e.at || '')) by[e.messageID] = e;
  });
  return order.map(function (id) { return by[id]; });
}
function belFileFindings(e) {
  var n = 0;
  (e.dateien || []).forEach(function (f) { n += (f && f.befunde ? f.befunde.length : 0); });
  return n;
}
// counts of a set of checks: belegt, ohne, widerspruch, dateien (findings), aus (not checked)
function belCount(list) {
  var c = { belegt: 0, ohne: 0, widerspruch: 0, dateien: 0, aus: 0, quellenlos: false };
  list.forEach(function (e) {
    if (e.status === 'nicht-geprueft') { c.aus++; return; }
    var k = e.counts || {};
    c.belegt += k.belegt || 0; c.ohne += k.ohne || 0; c.widerspruch += k.widerspruch || 0;
    c.dateien += belFileFindings(e);
    if (e.quellenlos && k.ohne) c.quellenlos = true;
  });
  c.open = c.ohne + c.widerspruch + c.dateien;
  // red a contradiction or a file's finding, orange something without proof, green all proved
  c.level = c.widerspruch || c.dateien ? 'bad' : c.ohne ? 'warn' : c.belegt ? 'ok' : 'none';
  return c;
}
function belSummary(c) {
  var parts = [];
  if (c.belegt) parts.push(c.belegt + ' belegt');
  if (c.ohne) parts.push(c.ohne + (c.quellenlos && !c.belegt && !c.widerspruch ? ' ohne Quelle' : ' ohne Beleg'));
  if (c.widerspruch) parts.push(c.widerspruch + (c.widerspruch === 1 ? ' Widerspruch' : ' Widersprüche'));
  if (c.dateien) parts.push(c.dateien + (c.dateien === 1 ? ' Befund in Dateien' : ' Befunde in Dateien'));
  if (c.aus) parts.push(c.aus + ' nicht geprüft');
  return parts.join(' · ');
}
var BEL_LEVEL_CLASS = { ok: 'sec-ok', warn: 'sec-asked', bad: 'sec-locked' };

// ---- the button in the title bar ------------------------------------------------------------------

function belBarButton(bar, chatID) {
  var b = piiEl('button', 'chat-dir chat-wissen chat-belege');
  b.type = 'button';
  b.id = 'chat-belege';
  b.title = 'Belege in diesem Chat';
  b.setAttribute('aria-label', 'Belege in diesem Chat');
  b.setAttribute('aria-haspopup', 'dialog');
  b.addEventListener('click', function () { belOpen(chatID, ''); });
  bar.append(b);
  belLabel(b, chatID);
  belLoad(chatID);
}

function belLabel(b, chatID) {
  var c = belCount(belLatest(chatID));
  var on = Object.keys(belState.running[chatID] || {}).length > 0;
  // the classes of »Sicherheit«: the same colours and the same pulse while a check runs
  ['sec-ok', 'sec-asked', 'sec-locked'].forEach(function (k) { b.classList.toggle(k, BEL_LEVEL_CLASS[c.level] === k); });
  b.dataset.level = c.level;
  var html = icon('belege') + '<span>Belege</span>' + (c.open ? '<span class="w-n">' + c.open + '</span>' : '');
  if (b._belHtml !== html) { b.innerHTML = html; b._belHtml = html; }
  var words = 'Belege in diesem Chat' + (c.level === 'none' && !c.aus ? '' : ': ' + belSummary(c));
  if (on) words = 'Prüft gerade die Belege …';
  if (!b.classList.contains('icon-only')) { b.title = words; b.setAttribute('aria-label', words); }
  b.classList.toggle('working', on);
}

// the button and an open popover follow a change of the chat
function belPaint(chatID) {
  if (typeof isView === 'function' && isView('chat') && state.view.id === chatID) {
    var b = document.getElementById('chat-belege');
    if (b) belLabel(b, chatID);
  }
  var p = belState.pop, pop = document.getElementById('popup');
  if (p && p.chatID === chatID && pop && pop.classList.contains('bel-pop')) belPopDraw(true);
}

// ---- the popover ----------------------------------------------------------------------------------

// From the frame: a click on an answer's marker opens the popover for that answer.
function belOpen(chatID, msg) {
  var b = document.getElementById('chat-belege');
  if (!b) return;
  belState.pop = { chatID: chatID, msg: msg || '' };
  belPopDraw(false);
}

var BEL_TAG = { widerspruch: 'Widerspruch', ohne: 'ohne Beleg', belegt: 'belegt' };

function belPlace(q) {
  var parts = [];
  if (q.page) parts.push('S. ' + q.page);
  if (q.sheet) parts.push('Blatt ' + q.sheet);
  if (q.line && !q.page) parts.push('Zeile ' + q.line);
  return parts.join(', ');
}
function belBase(p) { return String(p || '').split(/[\\/]/).pop(); }
// a path on this device as a link the system opens (like the chat view's links)
function belFileURL(p) {
  var s = String(p || '').replace(/\\/g, '/');
  var drive = /^([A-Za-z]:)(\/.*)$/.exec(s);
  if (!drive && s.charAt(0) !== '/') return '';
  var rest = drive ? drive[2] : s;
  var enc = rest.split('/').map(function (part) { return encodeURIComponent(part); }).join('/');
  return drive ? 'file:///' + drive[1] + enc : 'file://' + enc;
}
function belLink(p, name) {
  return '<a href="#" class="bel-file" data-file="' + esc(p) + '">' + esc(name || belBase(p)) + '</a>';
}
function belTime(at) {
  var d = new Date(at);
  if (isNaN(d.getTime())) return '';
  var two = function (n) { return (n < 10 ? '0' : '') + n; };
  return two(d.getHours()) + ':' + two(d.getMinutes());
}
// what a run of the Prüfer costs about: the same formula as belDetailCents (src/core.js) and belege.py
function belCents(chars) {
  var p = belState.prices && belState.prices.input >= 0 && belState.prices.output >= 0 ? belState.prices : { input: 0.064, output: 0.386 };
  var tokens = Math.ceil(Math.max(0, Number(chars) || 0) / 3);
  var usd = ((tokens * 3 + 8000) * p.input + 3000 * p.output) / 1e6 + 0.0002;
  return usd / 1.17 * 100;
}
function belCentText(v) {
  if (v < 0.1) return 'weniger als 0,1 ct';
  if (v < 10) return 'etwa ' + v.toFixed(1).replace('.', ',') + ' ct';
  if (v < 100) return 'etwa ' + Math.round(v) + ' ct';
  return 'etwa ' + (v / 100).toFixed(2).replace('.', ',') + ' €';
}

// one answer: its line, then its findings – contradictions first, then without proof, then the files
// all: also what is belegt, with its quote (the popover of one answer)
function belAnswerHtml(e, n, all) {
  var c = belCount([e]);
  var html = '<div class="bel-answer" data-level="' + c.level + '"><button type="button" class="bel-go-answer" data-msg="' + esc(e.messageID) + '">' +
    '<span class="bel-dot" data-level="' + c.level + '"></span><span class="bel-a-name">Antwort ' + n + (belTime(e.at) ? ' · ' + belTime(e.at) : '') + '</span>' +
    '<span class="mp-muted">' + esc(e.status === 'nicht-geprueft' ? 'nicht geprüft' : belSummary(c) || 'nichts zu prüfen') + '</span></button>';
  // nothing was read in the chat: the claims come from the model itself
  if (e.quellenlos && c.ohne) html += '<div class="bel-note mp-muted">Diese Aussagen stammen nicht aus gelesenen Unterlagen.</div>';
  var rank = { widerspruch: 0, ohne: 1, belegt: 2 };
  var rows = (e.aussagen || []).filter(function (a) { return a && (a.status === 'widerspruch' || a.status === 'ohne' || (all && a.status === 'belegt')); });
  rows.sort(function (a, b) { return rank[a.status] - rank[b.status]; });
  rows.forEach(function (a) {
    var q = a.quote;
    html += '<div class="bel-item bel-' + esc(a.status) + '"><span class="bel-tag">' + esc(e.quellenlos && a.status === 'ohne' ? 'ohne Quelle' : BEL_TAG[a.status]) + '</span> ' +
      '<button type="button" class="bel-claim" data-msg="' + esc(e.messageID) + '">' + esc(a.text) + '</button>';
    var cite = function (x, lead) {
      var at = belPlace(x);
      // a year of the claim that stands elsewhere in the same source (title, page 1): named beside the quote
      return '<div class="bel-quote' + (lead === 'Anders in: ' ? ' bel-against' : '') + '">' + lead + '„' + esc(x.text) + '“ – ' +
        (x.path ? belLink(x.path, x.name) : esc(x.name || 'Quelle')) + (at ? ', ' + esc(at) : '') + (x.kontext ? ' (' + esc(x.kontext) + ')' : '') + '</div>';
    };
    if (q && q.text) html += cite(q, a.status === 'widerspruch' ? 'Die Quelle sagt: ' : a.status === 'ohne' ? 'Nächste Stelle: ' : '');
    // another source says the opposite: both are shown
    if (a.auch && a.auch.text) html += cite(a.auch, a.auch.status === 'belegt' ? 'So steht es in: ' : 'Anders in: ');
    html += '</div>';
  });
  (e.dateien || []).forEach(function (f) {
    if (!f || !(f.befunde || []).length) return;
    html += '<div class="bel-item bel-datei"><span class="bel-tag">Datei</span> ' + belLink(f.file) + '<ul>';
    f.befunde.forEach(function (b) { html += '<li>' + (b.where ? esc(b.where) + ': ' : '') + esc(b.text) + '</li>'; });
    html += '</ul></div>';
  });
  return html + '</div>';
}

function belPopDraw(again) {
  var p = belState.pop, anchor = document.getElementById('chat-belege');
  if (!p || !anchor) return;
  var chatID = p.chatID, all = belLatest(chatID), shown = p.msg ? all.filter(function (e) { return e.messageID === p.msg; }) : all;
  var numbers = {};
  all.forEach(function (e, i) { numbers[e.messageID] = i + 1; });
  var running = Object.keys(belState.running[chatID] || {});
  var c = belCount(shown);
  // »Gründlich prüfen« for this answer, or for the last one
  var target = p.msg || (all.length ? all[all.length - 1].messageID : '');
  var entry = all.filter(function (e) { return e.messageID === target; })[0];
  var key = chatID + ' ' + target, d = belState.detail[key];
  var html = '<div class="mp-top"><span class="mp-head">' + (p.msg ? 'Belege dieser Antwort' : 'Belege in diesem Chat') + '</span>' +
    (p.msg && all.length > 1 ? '<button type="button" class="mp-link" id="bel-all">Alle Antworten</button>' : '') + '</div>';
  // answers with nothing to check have no line (and no marker)
  var worth = shown.filter(function (e) { return e.status === 'nicht-geprueft' || belCount([e]).level !== 'none'; });
  var total = belSummary(c);
  html += '<div class="bel-total" data-level="' + c.level + '">' + esc(total ? 'Geprüft: ' + total : worth.length || shown.length ? 'Nichts zu prüfen.' : 'Noch nichts geprüft.') + '</div>';
  if (running.length && (!p.msg || running.indexOf(p.msg) >= 0)) html += '<div class="bel-running mp-muted">Belege werden geprüft …</div>';
  html += '<div class="bel-list">';
  // a contradiction or a file's finding first, then what lacks proof, then the newest
  var weight = { bad: 0, warn: 1, ok: 2, none: 3 };
  var order = worth.slice().sort(function (a, b) {
    return weight[belCount([a]).level] - weight[belCount([b]).level] || numbers[b.messageID] - numbers[a.messageID];
  });
  order.forEach(function (e) { html += belAnswerHtml(e, numbers[e.messageID], Boolean(p.msg)); });
  html += '</div>';
  if (entry && entry.status !== 'nicht-geprueft') {
    html += '<div class="bel-detail">';
    if (d === 'started') html += '<span class="mp-muted">Gründliche Prüfung läuft – der Bericht erscheint im Chat.</span>';
    else if (d === 'ask') html += '<span>Gründlich prüfen kostet ' + esc(belCentText(belCents(entry.umfang || 0))) + '. Starten?</span>' +
      '<button type="button" class="btn btn-sm" id="bel-go">Prüfen</button><button type="button" class="btn btn-sm btn-ghost" id="bel-no">Abbrechen</button>';
    else html += '<button type="button" class="btn btn-sm" id="bel-detail">Gründlich prüfen</button><span class="mp-muted">' +
      (p.msg ? 'diese Antwort' : 'die letzte Antwort') + ' und die Dateien des Chats</span>';
    html += '</div>';
  }
  var reports = belState.reports[chatID] || [];
  if (reports.length) {
    html += '<div class="bel-reports"><div class="mp-muted">Prüfberichte</div>' +
      reports.map(function (r) { return '<div>' + belLink(r.path, r.name) + '</div>'; }).join('') + '</div>';
  }
  var pop = meterPop(anchor, 'belege', html, again);
  pop.classList.add('bel-pop');
  pop.dataset.msg = p.msg || '';
  var on = function (id, fn) { var x = pop.querySelector('#' + id); if (x) x.onclick = fn; };
  on('bel-all', function () { belState.pop.msg = ''; belPopDraw(true); });
  on('bel-detail', function () { belState.detail[key] = 'ask'; belPopDraw(true); });
  on('bel-no', function () { delete belState.detail[key]; belPopDraw(true); });
  on('bel-go', function () {
    belState.detail[key] = 'started';
    belFrameSay({ brain: 'belege-detail', session: chatID, message: target });
    belPopDraw(true);
  });
  // an answer's line: the answer in view, the popover for it alone; a claim: the answer in view
  Array.prototype.forEach.call(pop.querySelectorAll('.bel-go-answer, .bel-claim'), function (x) {
    x.onclick = function () {
      var id = x.getAttribute('data-msg');
      belFrameSay({ brain: 'belege-show', session: chatID, message: id });
      if (x.classList.contains('bel-go-answer') && belState.pop.msg !== id) { belState.pop.msg = id; belPopDraw(true); }
    };
  });
  Array.prototype.forEach.call(pop.querySelectorAll('.bel-file'), function (a) {
    a.onclick = function (ev) {
      ev.preventDefault();
      var url = belFileURL(a.getAttribute('data-file'));
      if (url) api('POST', 'link', { what: url }).catch(function (e) { toast(e.message); });
    };
  });
}

function belFrameSay(msg) {
  var f = typeof state !== 'undefined' && state.frame;
  var frame = document.getElementById('chat-frame');
  if (f && f.base && f.ready && frame && frame.contentWindow) frame.contentWindow.postMessage(msg, f.base);
}

// From the chat view: a marker was clicked; »Gründlich prüfen« could not start.
window.addEventListener('message', function (ev) {
  var f = typeof state !== 'undefined' && state.frame, d = ev.data;
  if (!f || !f.base || ev.origin !== f.base || !d || typeof d.session !== 'string') return;
  if (d.brain === 'belege-open' && typeof d.message === 'string') {
    if (isView('chat', d.session)) belOpen(d.session, d.message);
  } else if (d.brain === 'belege-detail-failed' && typeof d.message === 'string') {
    delete belState.detail[d.session + ' ' + d.message];
    belPaint(d.session);
  }
});
