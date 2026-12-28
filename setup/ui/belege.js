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
// on: per chat whether it is checked (»In diesem Chat prüfen«, belege_schalter.go); unknown: on
var belState = { entries: {}, running: {}, reports: {}, loading: {}, meanwhile: {}, prices: null, detail: {}, detailAt: {}, pop: null, alle: {}, exported: {}, fix: {}, on: {} };

// whether the chat is checked (unknown until asked: on)
function belChatOn(chatID) { return belState.on[chatID] !== false; }
function belSwitchLoad(chatID) {
  if (!chatID) return;
  api('GET', 'belege/schalter?id=' + encodeURIComponent(chatID)).then(function (res) {
    var was = belState.on[chatID];
    belState.on[chatID] = !(res && res.on === false);
    if (was !== belState.on[chatID]) { belPaint(chatID); belPost(chatID, []); }
  }).catch(function () { /* stays as known */ });
}
// »In diesem Chat prüfen« switched: stored; on – the last answer is checked if it was not yet
function belSwitchSet(chatID, on) {
  var was = belState.on[chatID];
  belState.on[chatID] = on;
  belPaint(chatID);
  belPost(chatID, []);   // off: the answers' underlines go, on: they are back
  api('POST', 'belege/schalter', { id: chatID, on: on }).then(function (res) {
    belState.on[chatID] = !(res && res.on === false);
    belPaint(chatID);
    if (on) belFrameSay({ brain: 'belege-nachholen', session: chatID });
  }).catch(function (e) {
    belState.on[chatID] = was;
    belPaint(chatID);
    belPost(chatID, []);
    if (typeof toast === 'function') toast(e.message);
  });
}

function belPost(chatID, entries) {
  var f = typeof state !== 'undefined' && state.frame;
  var frame = typeof document !== 'undefined' && document.getElementById('chat-frame');
  if (!f || !f.base || !f.ready || !frame || !frame.contentWindow) return false;
  frame.contentWindow.postMessage({ brain: 'belege', session: chatID, entries: entries || belAll(chatID), prices: belState.prices, on: belChatOn(chatID) }, f.base);
  return true;
}
// the checks and the ones running, as the frame takes them
function belAll(chatID) {
  var out = (belState.entries[chatID] || []).slice();
  Object.keys(belState.running[chatID] || {}).forEach(function (id) { out.push({ kind: 'laeuft', messageID: id }); });
  return out;
}

// »Gründlich prüfen« started in this chat and not ended yet
function belDetailRunning(chatID) {
  return Object.keys(belState.detail).some(function (k) { return k.indexOf(chatID + ' ') === 0 && belState.detail[k] === 'started'; });
}
// a report newer than the start: that check is done
function belDetailDone(chatID) {
  var reports = belState.reports[chatID] || [];
  Object.keys(belState.detail).forEach(function (k) {
    if (k.indexOf(chatID + ' ') !== 0 || belState.detail[k] !== 'started') return;
    var since = belState.detailAt[k] || 0;
    // no report after 20 minutes: the check is taken as ended (the chat says what came of it)
    if (since && Date.now() - since > 20 * 60 * 1000) { delete belState.detail[k]; delete belState.detailAt[k]; return; }
    if (reports.some(function (r) { return Number(r.at || 0) >= since - 5000; })) { delete belState.detail[k]; delete belState.detailAt[k]; }
  });
}

function belLoad(chatID) {
  if (!chatID || belState.loading[chatID]) return belState.loading[chatID] || null;
  // a check that ends while the list is on its way: its result came as an event and is not in the answer
  // yet – taken over it was gone again (»Noch nichts geprüft« beside a red marker, mac-test, Beta 294)
  belState.meanwhile[chatID] = [];
  belState.loading[chatID] = api('GET', 'belege?id=' + encodeURIComponent(chatID)).then(function (res) {
    var got = (res && res.entries) || [];
    var key = function (e) { return [e.messageID, e.at, e.kind].join('|'); }, have = {};
    got.forEach(function (e) { if (e) have[key(e)] = true; });
    belState.entries[chatID] = got.concat((belState.meanwhile[chatID] || []).filter(function (e) { return !have[key(e)]; }));
    belState.reports[chatID] = (res && res.berichte) || [];
    belDetailDone(chatID);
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
  // a check runs in a chat the window took as off (»Bei Recherchen«: the skill came): asked anew
  if (e.kind === 'laeuft' && belState.on[chatID] === false) belSwitchLoad(chatID);
  if ((e.kind === 'aus' || e.kind === 'pruefung') && e.messageID) delete run[e.messageID];
  if (e.kind === 'aus' && belDetailRunning(chatID)) belLoad(chatID);
  if (e.kind === 'pruefung') {
    (belState.entries[chatID] || (belState.entries[chatID] = [])).push(e);
    if (belState.loading[chatID]) belState.meanwhile[chatID].push(e);
    if (e.alle) delete belState.alle[chatID + ' ' + e.messageID];
    // a report of »Gründlich prüfen« lands in the chat's folder: the list anew – on any new check of
    // the chat while one runs (the report is an answer of its own, checked under its own id: win-test,
    // Beta 270 the popover kept »läuft« and showed no report)
    if (belDetailRunning(chatID)) belLoad(chatID);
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
  var c = { belegt: 0, ohne: 0, widerspruch: 0, dateien: 0, aus: 0, offen: 0, zitiert: 0, ungelesen: 0, quellenlos: false, zitate: false };
  list.forEach(function (e) {
    if (e.status === 'nicht-geprueft') { c.aus++; return; }
    var k = e.counts || {};
    c.belegt += k.belegt || 0; c.ohne += k.ohne || 0; c.widerspruch += k.widerspruch || 0; c.offen += k.offen || 0;
    c.zitiert += k.zitiert || 0; c.ungelesen += k.ungelesen || 0;
    if (e.art === 'zitate') c.zitate = true;
    c.dateien += belFileFindings(e);
    if (e.quellenlos && k.ohne) c.quellenlos = true;
  });
  c.open = c.ohne + c.widerspruch + c.dateien + c.ungelesen;
  // red a contradiction, a file's finding or a source named but never read; orange something without
  // proof or origin; green all proved; no colour where only the sources are named – nobody judged yet
  // whether they back the statements (operator 2026-12-28)
  c.level = c.widerspruch || c.dateien || c.ungelesen ? 'bad' : c.ohne ? 'warn' : c.belegt ? 'ok' : c.zitiert ? 'cited' : 'none';
  return c;
}
function belSummary(c) {
  var parts = [];
  if (c.belegt) parts.push(c.belegt + ' belegt');
  if (c.zitiert) parts.push(c.zitiert + ' mit Quelle');
  // the quick check says »ohne Quellenangabe« everywhere, also when the chat read nothing (Beta 272)
  if (c.ohne) parts.push(c.ohne + (c.zitate ? ' ohne Quellenangabe' : c.quellenlos && !c.belegt && !c.widerspruch && !c.zitiert ? ' ohne Quelle' : ' ohne Beleg'));
  if (c.ungelesen) parts.push(c.ungelesen + ' Quelle nicht gelesen');
  if (c.widerspruch) parts.push(c.widerspruch + (c.widerspruch === 1 ? ' Widerspruch' : ' Widersprüche'));
  if (c.dateien) parts.push(c.dateien + (c.dateien === 1 ? ' Befund in Dateien' : ' Befunde in Dateien'));
  if (c.aus + c.offen) parts.push((c.aus + c.offen) + ' nicht geprüft');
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
  belSwitchLoad(chatID);
}

function belLabel(b, chatID) {
  var c = belCount(belLatest(chatID));
  var on = Object.keys(belState.running[chatID] || {}).length > 0;
  // the classes of »Sicherheit«: the same colours and the same pulse while a check runs
  ['sec-ok', 'sec-asked', 'sec-locked'].forEach(function (k) { b.classList.toggle(k, BEL_LEVEL_CLASS[c.level] === k); });
  b.dataset.level = c.level;
  var html = icon('belege') + '<span>Belege</span>' + (c.open && belChatOn(chatID) ? '<span class="w-n">' + c.open + '</span>' : '');
  if (b._belHtml !== html) { b.innerHTML = html; b._belHtml = html; }
  var words = 'Belege in diesem Chat' + (c.level === 'none' && !c.aus ? '' : ': ' + belSummary(c));
  if (on) words = 'Prüft gerade die Belege …';
  // switched off in this chat: grey, whatever earlier checks found
  var off = !belChatOn(chatID);
  if (off) {
    words = 'Belege – aus in diesem Chat';
    ['sec-ok', 'sec-asked', 'sec-locked'].forEach(function (k) { b.classList.remove(k); });
  }
  b.classList.toggle('bel-off', off);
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
function belOpen(chatID, msg, claim) {
  var b = document.getElementById('chat-belege');
  if (!b) return;
  // the switch as it stands now (the setting or the chat's research may have changed it)
  belSwitchLoad(chatID);
  belState.pop = { chatID: chatID, msg: msg || '', filter: '', show: 0, claim: null };
  // from an underlined sentence: its finding shown (what is belegt or not checked under its chip)
  var e = typeof claim === 'number' && belLatest(chatID).filter(function (x) { return x.messageID === msg; })[0];
  var a = e && e.aussagen && e.aussagen[claim];
  if (a) {
    belState.pop.claim = claim;
    if (a.status === 'belegt' || a.status === 'offen') belState.pop.filter = a.status;
  }
  belPopDraw(false);
}

var BEL_TAG = { widerspruch: 'Widerspruch', ohne: 'ohne Beleg', belegt: 'belegt', zitiert: 'mit Quelle', ungelesen: 'Quelle nicht gelesen' };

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

// The popover with many findings: chips to filter at the top (»3 Widersprüche · 17 ohne Beleg ·
// 123 belegt · 20 nicht geprüft«); without a filter the problems are open and what is belegt is only
// a number. Within an answer the findings stand under their source file, a written file's own
// claims under that file. At most BEL_SHOW findings are drawn, »Weitere anzeigen« draws more.
var BEL_SHOW = 60, BEL_MORE = 100;
var BEL_CHIPS = [['widerspruch', 'Widerspruch', 'Widersprüche'], ['ungelesen', 'Quelle nicht gelesen', 'Quelle nicht gelesen'], ['ohne', 'ohne Beleg', 'ohne Beleg'], ['belegt', 'belegt', 'belegt'], ['zitiert', 'mit Quelle', 'mit Quelle'], ['offen', 'nicht geprüft', 'nicht geprüft']];

function belChipCounts(list) {
  var k = { widerspruch: 0, ungelesen: 0, ohne: 0, belegt: 0, zitiert: 0, offen: 0 };
  list.forEach(function (e) {
    if (e.status === 'nicht-geprueft') return;
    (e.aussagen || []).forEach(function (a) { if (a && k[a.status] !== undefined) k[a.status]++; });
  });
  return k;
}
// the sources a claim's citations name (`zitate`): the one that counts first – an unread one, else the first
function belCited(a) {
  var list = (a && a.zitate || []).filter(function (z) { return z && (z.name || z.adresse); });
  if (a && a.status === 'ungelesen') list = list.filter(function (z) { return z.stand === 'ungelesen'; }).concat(list.filter(function (z) { return z.stand !== 'ungelesen'; }));
  return list;
}
// where in it: the page found, else as the answer says it (without the program that read it, as in chatview.js)
function belOrt(z) {
  if (z.page) return 'S. ' + z.page;
  return String(z.ort || '').replace(/[\s,;(]*(?:via|mit|über|per|aus)?\s*\b[\w-]+\.py\b[^,;)]*\)?/gi, '').replace(/(^|,\s*)(?:via|aus|laut)\s+(?:der\s+)?Analyse(?=\s*(?:,|$))/i, '$1').replace(/^[\s,;]+|[\s,;]+$/g, '');
}
function belCitedHtml(list) {
  var key = function (z) { return z.path || z.adresse || z.name; }, first = list[0], own = [], more = [];
  list.forEach(function (z) {
    var at = belOrt(z), same = key(z) === key(first), text = same ? at : (z.name || z.adresse) + (at ? ', ' + at : '');
    var to = same ? own : more;
    if (text && to.indexOf(text) < 0) to.push(text);
  });
  var out = [own.join('; '), more.length ? 'auch: ' + more.join('; ') : ''].filter(Boolean).join(' · ');
  return out ? '<div class="bel-where mp-muted">' + esc(out) + '</div>' : '';
}
// what the check found in one claim: its tag, the claim (a click shows the sentence in the chat),
// the source's words with a link
function belItemHtml(e, a, n) {
  var q = a.quote;
  var tag = a.status === 'offen' ? 'nicht geprüft' : e.art === 'zitate' && a.status === 'ohne' ? 'ohne Quellenangabe' : e.quellenlos && a.status === 'ohne' ? 'ohne Quelle' : BEL_TAG[a.status];
  var html = '<div class="bel-item bel-' + esc(a.status) + '" data-msg="' + esc(e.messageID) + '" data-n="' + n + '"><span class="bel-tag">' + esc(tag) + '</span> ' +
    '<button type="button" class="bel-claim" data-msg="' + esc(e.messageID) + '" data-n="' + n + '">' + esc(a.text) + '</button>';
  if (a.datei && a.stelle) html += '<div class="bel-where mp-muted">' + esc(a.stelle) + '</div>';
  var named = belCited(a);
  if (named.length && !q) html += belCitedHtml(named);
  var cite = function (x, lead) {
    var at = belPlace(x);
    // a year of the claim that stands elsewhere in the same source (title, page 1): named beside the quote
    return '<div class="bel-quote' + (lead === 'Anders in: ' ? ' bel-against' : '') + '">' + lead + '„' + esc(x.text) + '“ – ' +
      (x.path ? belLink(x.path, x.name) : esc(x.name || 'Quelle')) + (at ? ', ' + esc(at) : '') + (x.kontext ? ' (' + esc(x.kontext) + ')' : '') + '</div>';
  };
  if (q && q.text) html += cite(q, a.status === 'widerspruch' ? 'Die Quelle sagt: ' : a.status === 'ohne' ? 'Nächste Stelle: ' : '');
  // another source says the opposite: both are shown
  if (a.auch && a.auch.text) html += cite(a.auch, a.auch.status === 'belegt' ? 'So steht es in: ' : 'Anders in: ');
  return html + '</div>';
}

// one answer: its line (a dot in its colour), how much was checked with »Alle prüfen«, then its
// findings by source. want: the statuses drawn; budget {left}: findings still to draw
function belAnswerHtml(e, n, want, budget, chatID) {
  var c = belCount([e]);
  var html = '<div class="bel-answer" data-level="' + c.level + '" data-msg="' + esc(e.messageID) + '"><button type="button" class="bel-go-answer" data-msg="' + esc(e.messageID) + '">' +
    '<span class="bel-dot" data-level="' + c.level + '"></span><span class="bel-a-name">Antwort ' + n + (belTime(e.at) ? ' · ' + belTime(e.at) : '') + '</span>' +
    '<span class="mp-muted bel-a-sum">' + esc(e.status === 'nicht-geprueft' ? 'nicht geprüft' : belSummary(c) || 'nichts zu prüfen') + '</span></button>';
  // not every claim checked: how many, and the rest on request
  if (e.status !== 'nicht-geprueft' && e.gesamt > e.geprueft) {
    var key = chatID + ' ' + e.messageID, run = belState.alle[key];
    html += '<div class="bel-cover"><span>' + e.geprueft + ' von ' + e.gesamt + ' Aussagen geprüft</span>';
    if (run === 'laeuft') html += '<span class="mp-muted bel-alle-run">wird geprüft …</span>';
    else if (run === 'failed') html += '<span class="mp-muted">Die übrigen Aussagen lassen sich nicht mehr prüfen.</span>';
    else if (!e.alle) html += '<button type="button" class="btn btn-sm bel-alle" data-msg="' + esc(e.messageID) + '">Alle prüfen</button>';
    html += '</div>';
  }
  // nothing was read in the chat: the claims come from the model itself
  if (e.quellenlos && c.ohne) html += '<div class="bel-note mp-muted">Diese Aussagen stammen nicht aus gelesenen Unterlagen.</div>';
  var rank = { widerspruch: 0, ungelesen: 0, ohne: 1, belegt: 2, zitiert: 2, offen: 3 };
  var rows = [];
  (e.aussagen || []).forEach(function (a, i) { if (a && want[a.status]) rows.push({ a: a, n: i }); });
  // by source: the answer's claims under the file they were found in (or the nearest one), a
  // written file's own under that file; the group with the worst finding first
  var groups = {}, order = [];
  rows.forEach(function (r) {
    // with a source but none named in the form: its values stand in what the chat read, or the text says it
    var q = r.a.quote || belCited(r.a)[0], g = r.a.datei ? 'datei ' + r.a.datei : q && (q.path || q.adresse || q.name) ? 'quelle ' + (q.path || q.adresse || q.name) : r.a.status === 'zitiert' ? 'gelesen' : 'keine';
    if (!groups[g]) { groups[g] = { rows: [], datei: r.a.datei || '', q: q, best: 9 }; order.push(g); }
    groups[g].rows.push(r);
    groups[g].best = Math.min(groups[g].best, rank[r.a.status]);
  });
  order.sort(function (x, y) { return groups[x].best - groups[y].best || (x === 'keine') - (y === 'keine'); });
  order.forEach(function (g) {
    if (budget.left <= 0) return;
    var G = groups[g];
    G.rows.sort(function (x, y) { return rank[x.a.status] - rank[y.a.status] || x.n - y.n; });
    var head = G.datei ? 'In ' + belLink(G.datei) : G.q && (G.q.path || G.q.name || G.q.adresse) ? 'Quelle: ' + (G.q.path ? belLink(G.q.path, G.q.name) : esc(G.q.name || G.q.adresse)) : g === 'gelesen' ? 'Aus den gelesenen Unterlagen' : 'Ohne Quelle';
    html += '<div class="bel-group"><div class="bel-group-head mp-muted">' + head + '</div>';
    G.rows.forEach(function (r) { if (budget.left-- > 0) html += belItemHtml(e, r.a, r.n); });
    html += '</div>';
  });
  (e.dateien || []).forEach(function (f) {
    if (!f || !(f.befunde || []).length || !want.datei) return;
    html += '<div class="bel-item bel-datei"><span class="bel-tag">Datei</span> ' + belLink(f.file) + '<ul>';
    f.befunde.forEach(function (b) { html += '<li>' + (b.where ? esc(b.where) + ': ' : '') + esc(b.text) + '</li>'; });
    html += '</ul></div>';
  });
  return html + '</div>';
}

// ---- »Korrigieren lassen« ---------------------------------------------------------------------------

// what the last answer's newest check found: Widerspruch or ohne Beleg (the button shows with ≥ 1)
function belFixFindings(e) {
  return ((e && e.status !== 'nicht-geprueft' && e.aussagen) || []).filter(function (a) { return a && (a.status === 'widerspruch' || a.status === 'ohne' || a.status === 'ungelesen'); });
}
function belFixFiles(list) {
  var out = [];
  list.forEach(function (e) {
    (e.aussagen || []).forEach(function (a) { if (a && a.datei && out.indexOf(a.datei) < 0) out.push(a.datei); });
    (e.dateien || []).forEach(function (f) { if (f && f.file && out.indexOf(f.file) < 0) out.push(f.file); });
  });
  return out;
}
var BEL_FIX_MAX = 40, BEL_FIX_CHARS = 400;
/**
 * The message »Korrigieren lassen« sends into the chat as the user's own (German, for the model).
 * list: the newest check per answer (belLatest), the last one is the last answer; scope 'antwort'
 * (the last answer and its files) or 'chat' (the findings of every answer and all the chat's files).
 */
function belFixText(list, scope) {
  list = (list || []).filter(Boolean);
  var last = list[list.length - 1];
  var from = scope === 'chat' ? list : last ? [last] : [];
  var cut = function (t) { t = String(t || '').replace(/\s+/g, ' ').trim(); return t.length > BEL_FIX_CHARS ? t.slice(0, BEL_FIX_CHARS - 1) + '…' : t; };
  var lines = [], n = 0, more = 0;
  from.forEach(function (e) {
    belFixFindings(e).forEach(function (a) {
      if (n >= BEL_FIX_MAX) { more++; return; }
      n++;
      var head = n + '. ' + (a.status === 'widerspruch' ? 'Widerspruch' : a.status === 'ungelesen' ? 'Quelle nicht gelesen' : e.art === 'zitate' ? 'Ohne Quellenangabe' : 'Ohne Beleg') + ': »' + cut(a.text) + '«';
      head += a.datei ? ' – in der Datei ' + a.datei + (a.stelle ? ', Stelle: ' + a.stelle : '') : ' – in deiner Antwort';
      lines.push(head);
      var q = a.quote;
      if (a.status === 'widerspruch' && q && q.text) {
        var at = belPlace(q);
        lines.push('   Die Quelle sagt: »' + cut(q.text) + '« (' + (q.path || q.name || 'Quelle') + (at ? ', ' + at : '') + ')');
      }
    });
  });
  if (!n) return '';
  if (more) lines.push('… und ' + more + ' weitere Stellen derselben Art.');
  var files = belFixFiles(from);
  var out = ['Bitte korrigiere ' + (scope === 'chat' ? 'die folgenden Stellen in diesem Chat' : 'die folgenden Stellen deiner letzten Antwort') + '. Die Prüfung der Belege hat sie gefunden.', '', 'Befunde:'].concat(lines);
  out.push('', 'Regeln:',
    '- Widerspruch: Übernimm den Wert aus der genannten Quelle.',
    '- Ohne Quellenangabe: Suche die Aussage in den Quellen dieses Chats und schreibe die Herkunft mit Datei und Stelle dahinter. Ist sie berechnet, zeige die Rechnung. Steht sie in keiner Quelle und lässt sie sich nicht berechnen, entferne sie.',
    '- Quelle nicht gelesen: Die genannte Datei wurde in diesem Chat nicht gelesen. Lies sie und prüfe die Aussage daran; nenne die tatsächliche Quelle oder entferne die Aussage.',
    '- Ohne Beleg: Prüfe die Aussage selbst an den Quellen dieses Chats. Ist sie aus Werten der Quellen berechnet oder abgeleitet (Wochentag eines Datums, Prozent oder Summe aus Zahlen), rechne nach: Stimmt sie, lass sie stehen und nenne die Rechnung kurz; stimmt sie nicht, berichtige sie. Entferne sie nur, wenn sie weder in den Quellen steht noch sich daraus berechnen lässt.',
    '- Erfinde nie eine Quelle, eine Zahl oder einen Wert.',
    '- Ändere nur diese Stellen, sonst nichts.',
    '- Dateien: Überschreibe nie das Original. Schreibe eine korrigierte Kopie »<Name> (korrigiert).<Endung>« in denselben Ordner wie das Original.',
    '- Gib zuerst die korrigierte Antwort vollständig wieder. Liste danach unter der Überschrift »## Änderungen« kurz, was du geändert hast.');
  if (scope === 'chat') {
    out.push('', 'Umfang: alle Dateien dieses Chats. Steht ein betroffener Wert auch in anderen Dateien, die du in diesem Chat geschrieben hast, korrigiere ihn dort ebenso (als Kopie).');
  } else {
    out.push('', 'Umfang: nur die letzte Antwort und ihre Dateien.');
  }
  if (files.length) out.push('Betroffene Dateien:', files.map(function (f) { return '- ' + f; }).join('\n'));
  return out.join('\n');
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
  // the chat's switch, at the top (belege_schalter.go)
  html += '<label class="switch bel-switch"><input type="checkbox" id="bel-chat-on"' + (belChatOn(chatID) ? ' checked' : '') + '> In diesem Chat prüfen</label>';
  // answers with nothing to check have no line (and no marker)
  var worth = shown.filter(function (e) { return e.status === 'nicht-geprueft' || belCount([e]).level !== 'none' || e.gesamt > e.geprueft; });
  var total = belSummary(c);
  html += '<div class="bel-total" data-level="' + c.level + '">' + esc(total ? 'Geprüft: ' + total : worth.length || shown.length ? 'Nichts zu prüfen.' : 'Noch nichts geprüft.') + '</div>';
  // the chips: one per kind with its number; a click shows only that kind, again: back to the problems
  var k = belChipCounts(shown);
  var chips = BEL_CHIPS.filter(function (x) { return k[x[0]]; });
  if (chips.length > 1 || (chips.length === 1 && chips[0][0] !== 'widerspruch' && chips[0][0] !== 'ohne' && chips[0][0] !== 'ungelesen')) {
    html += '<div class="bel-chips" role="group" aria-label="Belege filtern">' + chips.map(function (x) {
      var on = p.filter === x[0];
      if (x[0] === 'ohne' && c.zitate) x = ['ohne', 'ohne Quellenangabe', 'ohne Quellenangabe'];
      return '<button type="button" class="bel-chip" data-f="' + x[0] + '" aria-pressed="' + on + '">' + k[x[0]] + ' ' + esc(k[x[0]] === 1 ? x[1] : x[2]) + '</button>';
    }).join('') + '</div>';
  }
  if (running.length && (!p.msg || running.indexOf(p.msg) >= 0)) html += '<div class="bel-running mp-muted">Belege werden geprüft …</div>';
  html += '<div class="bel-list">';
  // a contradiction or a file's finding first, then what lacks proof, then the newest
  var weight = { bad: 0, warn: 1, ok: 2, none: 3 };
  var order = worth.slice().sort(function (a, b) {
    return weight[belCount([a]).level] - weight[belCount([b]).level] || numbers[b.messageID] - numbers[a.messageID];
  });
  var want = p.filter ? {} : { widerspruch: true, ungelesen: true, ohne: true, datei: true };
  if (p.filter) want[p.filter] = true;
  var budget = { left: p.show || BEL_SHOW }, drawn = 0, wanted = 0;
  order.forEach(function (e) {
    (e.aussagen || []).forEach(function (a) { if (a && want[a.status]) wanted++; });
    html += belAnswerHtml(e, numbers[e.messageID], want, budget, chatID);
  });
  drawn = (p.show || BEL_SHOW) - Math.max(0, budget.left);
  if (wanted > drawn) html += '<button type="button" class="btn btn-sm btn-ghost bel-more" id="bel-more">Weitere anzeigen (' + (wanted - drawn) + ')</button>';
  // what is belegt or not yet checked stays a number until its chip is chosen
  if (!p.filter && (k.belegt || k.offen || k.zitiert)) {
    html += '<div class="bel-folded mp-muted">' + [k.belegt ? '<button type="button" class="mp-link" data-f="belegt">' + k.belegt + ' belegt anzeigen</button>' : '',
      k.zitiert ? '<button type="button" class="mp-link" data-f="zitiert">' + k.zitiert + ' mit Quelle anzeigen</button>' : '',
      k.offen ? '<button type="button" class="mp-link" data-f="offen">' + k.offen + ' nicht geprüft anzeigen</button>' : ''].filter(Boolean).join('') + '</div>';
  }
  html += '</div>';
  // an answer without a check: »Gründlich prüfen« from the button under it (p.umfang: its length)
  if ((entry && entry.status !== 'nicht-geprueft') || (p.msg && !entry && (d === 'ask' || d === 'started'))) {
    html += '<div class="bel-detail">';
    if (d === 'started') html += '<span class="mp-muted">Gründliche Prüfung läuft – der Bericht erscheint im Chat.</span>';
    else if (d === 'ask') html += '<span>Gründlich prüfen kostet ' + esc(belCentText(belCents(entry ? entry.umfang || 0 : p.umfang || 0))) + '. Starten?</span>' +
      '<button type="button" class="btn btn-sm" id="bel-go">Prüfen</button><button type="button" class="btn btn-sm btn-ghost" id="bel-no">Abbrechen</button>';
    else html += '<button type="button" class="btn btn-sm" id="bel-detail">Gründlich prüfen</button><span class="mp-muted">' +
      (p.msg ? 'diese Antwort' : 'die letzte Antwort') + ' und die Dateien des Chats</span>';
    html += '</div>';
  }
  // »Korrigieren lassen«: the last answer's newest check found a contradiction or something without proof
  var lastE = all[all.length - 1];
  if (lastE && belFixFindings(lastE).length && (!p.msg || p.msg === lastE.messageID)) {
    var fk = chatID + ' ' + lastE.messageID, fx = belState.fix[fk];
    html += '<div class="bel-fix">';
    if (fx === 'sent') html += '<span class="mp-muted">Korrektur angefordert – die Antwort erscheint im Chat.</span>';
    else if (fx && fx.ask) {
      html += '<div class="bel-fix-ask"><span>Was soll korrigiert werden?</span>' +
        '<label><input type="radio" name="bel-fix-scope" value="antwort"' + (fx.scope !== 'chat' ? ' checked' : '') + '> Letzte Antwort und ihre Dateien</label>' +
        '<label><input type="radio" name="bel-fix-scope" value="chat"' + (fx.scope === 'chat' ? ' checked' : '') + '> Alle Dateien des Chats</label>' +
        '<span class="mp-muted">Dateien werden nicht überschrieben: es entsteht jeweils eine Kopie mit »(korrigiert)« im Namen.</span>' +
        '<div><button type="button" class="btn btn-sm" id="bel-fix-go">Senden</button><button type="button" class="btn btn-sm btn-ghost" id="bel-fix-no">Abbrechen</button></div></div>';
    } else html += '<button type="button" class="btn btn-sm" id="bel-fix">Korrigieren lassen</button><span class="mp-muted">Widersprüche und Aussagen ohne Beleg</span>';
    html += '</div>';
  }
  // the findings as a table in the chat's folder
  if (all.length) {
    var ex = belState.exported[chatID];
    html += '<div class="bel-export">';
    if (ex === 'laeuft') html += '<span class="mp-muted">Wird gespeichert …</span>';
    else html += '<button type="button" class="btn btn-sm btn-ghost" id="bel-export">Als Tabelle speichern</button>';
    if (ex && ex.path) html += '<span>' + belLink(ex.path, ex.name) + '</span>';
    else if (ex && ex.error) html += '<span class="mp-muted">' + esc(ex.error) + '</span>';
    html += '</div>';
  }
  var reports = belState.reports[chatID] || [];
  if (reports.length) {
    html += '<div class="bel-reports"><div class="mp-muted">Prüfberichte</div>' +
      reports.map(function (r) { return '<div>' + belLink(r.path, r.name) + '</div>'; }).join('') + '</div>';
  }
  var list = again && document.querySelector('#popup.bel-pop .bel-list'), scroll = list ? document.getElementById('popup').scrollTop : 0;
  var pop = meterPop(anchor, 'belege', html, again);
  pop.classList.add('bel-pop');
  pop.dataset.msg = p.msg || '';
  if (again) pop.scrollTop = scroll;
  var on = function (id, fn) { var x = pop.querySelector('#' + id); if (x) x.onclick = fn; };
  var sw = pop.querySelector('#bel-chat-on');
  if (sw) sw.onchange = function () { belSwitchSet(chatID, sw.checked); };
  on('bel-all', function () { belState.pop.msg = ''; belState.pop.filter = ''; belState.pop.show = 0; belPopDraw(true); });
  on('bel-detail', function () { belState.detail[key] = 'ask'; belPopDraw(true); });
  on('bel-no', function () { delete belState.detail[key]; belPopDraw(true); });
  on('bel-go', function () {
    belState.detail[key] = 'started';
    belState.detailAt[key] = Date.now();
    belFrameSay({ brain: 'belege-detail', session: chatID, message: target });
    belPopDraw(true);
  });
  on('bel-fix', function () { belState.fix[fk] = { ask: true, scope: 'antwort' }; belPopDraw(true); });
  on('bel-fix-no', function () { delete belState.fix[fk]; belPopDraw(true); });
  Array.prototype.forEach.call(pop.querySelectorAll('input[name="bel-fix-scope"]'), function (x) {
    x.onchange = function () { if (belState.fix[fk] && belState.fix[fk].ask) belState.fix[fk].scope = x.value; };
  });
  on('bel-fix-go', function () {
    var scope = (belState.fix[fk] && belState.fix[fk].scope) || 'antwort';
    var text = belFixText(all, scope);
    if (!text) return;
    belState.fix[fk] = 'sent';
    // the chat view sends it like a message typed in the chat (the same protection as anything typed)
    belFrameSay({ brain: 'belege-korrigieren', session: chatID, message: lastE.messageID, text: text });
    belPopDraw(true);
  });
  on('bel-more', function () { belState.pop.show = (belState.pop.show || BEL_SHOW) + BEL_MORE; belPopDraw(true); });
  on('bel-export', function () {
    belState.exported[chatID] = 'laeuft';
    belPopDraw(true);
    api('POST', 'belege/export', { id: chatID }).then(function (res) {
      belState.exported[chatID] = { path: res.path, name: res.name };
    }).catch(function (e) {
      belState.exported[chatID] = { error: 'Nicht gespeichert: ' + e.message };
    }).then(function () {
      belPopDraw(true);
      // the link (or why there is none) comes below the button: under the edge in a long list (win-test, Beta 307)
      var done = belState.pop && belState.pop.chatID === chatID && document.querySelector('#popup.bel-pop .bel-export');
      if (done && done.lastElementChild) done.lastElementChild.scrollIntoView({ block: 'nearest' });
    });
  });
  Array.prototype.forEach.call(pop.querySelectorAll('[data-f]'), function (x) {
    x.onclick = function () {
      var f = x.getAttribute('data-f');
      belState.pop.filter = belState.pop.filter === f ? '' : f;
      belState.pop.show = 0;
      belPopDraw(true);
    };
  });
  Array.prototype.forEach.call(pop.querySelectorAll('.bel-alle'), function (x) {
    x.onclick = function () {
      var id = x.getAttribute('data-msg');
      var k = chatID + ' ' + id;
      belState.alle[k] = 'laeuft';
      belFrameSay({ brain: 'belege-alle', session: chatID, message: id });
      // the plugin's own limit is 60 s: no result after that, the rest stays as it is
      setTimeout(function () { if (belState.alle[k] === 'laeuft') { belState.alle[k] = 'failed'; belPaint(chatID); } }, 75000);
      belPopDraw(true);
    };
  });
  // an answer's line: the answer in view, the popover for it alone; a claim: its sentence in view
  Array.prototype.forEach.call(pop.querySelectorAll('.bel-go-answer, .bel-claim'), function (x) {
    x.onclick = function () {
      var id = x.getAttribute('data-msg'), n = x.getAttribute('data-n');
      belFrameSay(n !== null ? { brain: 'belege-show', session: chatID, message: id, claim: Number(n) } : { brain: 'belege-show', session: chatID, message: id });
      if (x.classList.contains('bel-go-answer') && belState.pop.msg !== id) { belState.pop.msg = id; belState.pop.show = 0; belPopDraw(true); }
    };
  });
  Array.prototype.forEach.call(pop.querySelectorAll('.bel-file'), function (a) {
    a.onclick = function (ev) {
      ev.preventDefault();
      var url = belFileURL(a.getAttribute('data-file'));
      if (url) api('POST', 'link', { what: url }).catch(function (e) { toast(e.message); });
    };
  });
  // opened from an underlined sentence: that finding in view, marked for a moment
  if (typeof p.claim === 'number' && p.msg) {
    var item = pop.querySelector('.bel-item[data-msg="' + cssEsc(p.msg) + '"][data-n="' + p.claim + '"]');
    if (item) {
      item.scrollIntoView({ block: 'nearest' });
      item.classList.add('bel-flash');
      setTimeout(function () { item.classList.remove('bel-flash'); }, 1600);
    }
    p.claim = null;
  }
}
function cssEsc(s) { return String(s).replace(/["\\]/g, '\\$&'); }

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
    if (isView('chat', d.session)) belOpen(d.session, d.message, typeof d.claim === 'number' ? d.claim : undefined);
  } else if (d.brain === 'belege-gruendlich' && typeof d.message === 'string') {
    // »Gründlich prüfen« under an answer not checked: the popover at it with the cost question
    if (isView('chat', d.session)) {
      belState.detail[d.session + ' ' + d.message] = 'ask';
      belOpen(d.session, d.message);
      if (belState.pop) { belState.pop.umfang = Number(d.umfang) || 0; belPopDraw(true); }
    }
  } else if (d.brain === 'belege-alle-failed' && typeof d.message === 'string') {
    belState.alle[d.session + ' ' + d.message] = 'failed';
    belPaint(d.session);
  } else if (d.brain === 'belege-korrigieren-failed' && typeof d.message === 'string') {
    delete belState.fix[d.session + ' ' + d.message];
    belPaint(d.session);
  } else if (d.brain === 'belege-detail-failed' && typeof d.message === 'string') {
    delete belState.detail[d.session + ' ' + d.message];
    belPaint(d.session);
  }
});
