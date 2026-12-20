/* Brain-Agent: »Sicherheit« above a chat (operator's decision 2026-12-18): what the locks, the check
   of commands, the check of task and read content (hints) and the questions did in this chat, kept
   by the plugin (src/sicherheit.js) and read through the app (sicherheit.go). An entry with a
   `meldung` (a hint, a block) is shown at once as a notice. The button shows what was locked, else
   how many questions or hints came up;
   the dialog lists it, newest first. Both buttons, »PII« and »Sicherheit«, show calmly while the
   plugin is checking (app event "pruefen"). Only in Brain Agent, not in the terminal. */
'use strict';

// counts: per chat {rueckfragen, gesperrt, hinweise}, once loaded; view: the open dialog {chatID, st, view}.
var secState = { counts: {}, loading: {}, view: null, asked: {}, blocked: {} };

// A withheld task: the chat shows its clear sentence instead of »Die Antwort konnte nicht fertig
// werden« (win-test, Beta 213). Kept per chat: the newest block of a task with its time.
function secNoteBlock(chatID, e) {
  if (!e || e.kind !== 'sperre' || e.lock !== 'auftrag' || !e.meldung) return false;
  var at = Date.parse(e.at) || Date.now(), old = secState.blocked[chatID];
  if (old && old.at > at) return false;
  secState.blocked[chatID] = { text: String(e.meldung), at: at };
  return true;
}

// The chat view is a frame of its own (chatview.html, another document): it learns of a block by
// message and draws the note itself (mac-test, Beta 214: the sentence stayed in »Sicherheit« only).
function secPostBlock(chatID) {
  var b = secState.blocked[chatID], f = typeof state !== 'undefined' && state.frame;
  var frame = typeof document !== 'undefined' && document.getElementById('chat-frame');
  if (!b || !f || !f.base || !f.ready || !frame || !frame.contentWindow) return false;
  frame.contentWindow.postMessage({ brain: 'blocked', session: chatID, text: b.text, at: b.at }, f.base);
  return true;
}

// Questions of the chat still waiting for the user (request id → true): the Sicherheit button pulses
// while one is open and the chat waits – the whole run of check, question and answer (operator, 2026-12-18).
// Per chat and kind ("befehl", "pii"): {n, shown, since, start, end, safety} – kept outside the
// buttons, which drawChatBar builds anew.
var secBusy = {};

var SEC_LOCK_LABEL = { programm: 'Programm', zugang: 'Zugangsdaten', postfach: 'Mail und Kalender', konfig: 'Einstellungen',
  web: 'Webadresse', ordner: 'Ordner', befehl: 'Befehl', auftrag: 'Auftrag', inhalt: 'Gelesener Inhalt' };
var SEC_REPLY_LABEL = { once: 'einmal erlaubt', always: 'immer erlaubt', reject: 'abgelehnt' };
// the answers to a question of the check of task and read content
var SEC_REPLY_TASK = { ja: 'ausgeführt', nein: 'nicht ausgeführt', zeit: 'keine Antwort, nicht ausgeführt' };
var SEC_REPLY_READ = { ja: 'verwendet', nein: 'nicht verwendet', zeit: 'keine Antwort, nicht verwendet' };
var SEC_PERMISSION_LABEL = { shell: 'Befehl ausführen', bash: 'Befehl ausführen', edit: 'Datei ändern', write: 'Datei ändern',
  patch: 'Datei ändern', read: 'Datei lesen', external_directory: 'Ordner außerhalb des Chats', webfetch: 'Webseite abrufen' };
var SEC_WORKING_TITLE = { befehl: 'Prüft gerade die Sicherheit …', pii: 'Prüft auf Personendaten …' };
var SEC_CMD_SHORT = 160;

function secShown(chatID) {
  return isView('chat') && (chatID === state.view.id || Boolean(state.frame && chatID === state.frame.session));
}

// A hint: the check of task or read content found something, or a command was only warned about
// because nobody was there to ask.
function secHint(e) {
  return Boolean(e && (e.kind === 'hinweis' || (e.kind === 'pruefung' && e.outcome === 'rueckfrage' && e.unattended)));
}

function secCountsFrom(chatID, entries) {
  // a question counts once per request: opencode may report it more than once (win-test, Beta 208)
  var c = { rueckfragen: 0, gesperrt: 0, hinweise: 0 }, seen = {};
  (entries || []).forEach(function (e) {
    if (e && e.kind === 'rueckfrage') {
      var key = e.request || ('#' + e.at);
      if (!seen[key]) { seen[key] = true; c.rueckfragen++; }
    }
    if (e && e.kind === 'sperre') c.gesperrt++;
    secNoteBlock(chatID, e);
    if (secHint(e)) c.hinweise++;
  });
  var answered = {}, open = {};
  (entries || []).forEach(function (e) { if (e && e.kind === 'antwort' && e.request) answered[e.request] = true; });
  (entries || []).forEach(function (e) { if (e && e.kind === 'rueckfrage' && e.request && !answered[e.request]) open[e.request] = true; });
  secState.asked[chatID] = open;
  secState.counts[chatID] = c;
  return c;
}

function secLoad(chatID) {
  if (secState.loading[chatID]) return secState.loading[chatID];
  secState.loading[chatID] = api('GET', 'sicherheit?id=' + encodeURIComponent(chatID)).then(function (res) {
    return res.entries || [];
  }).then(function (entries) {
    secCountsFrom(chatID, entries);
    secPostBlock(chatID);
    return entries;
  }).catch(function () { return null; }).then(function (entries) {
    delete secState.loading[chatID];
    return entries;
  });
  return secState.loading[chatID];
}

// The button beside »PII« (drawChatBar in app.js).
function secBarButton(bar, chatID) {
  var b = piiEl('button', 'chat-dir chat-wissen chat-sicherheit');
  b.type = 'button';
  b.id = 'chat-sicherheit';
  b.title = 'Sicherheit in diesem Chat';
  b.setAttribute('aria-label', 'Sicherheit in diesem Chat');
  secLabel(b, chatID);
  if (!secState.counts[chatID]) secLoad(chatID).then(function () { if (b.isConnected) { secLabel(b, chatID); secPaint(chatID); } });
  b.addEventListener('click', function () { secOpen(chatID); });
  bar.append(b);
  // the PII button was drawn anew just before: both show what is still being checked
  secPaint(chatID);
}

function secLabel(b, chatID) {
  var c = secState.counts[chatID] || { rueckfragen: 0, gesperrt: 0, hinweise: 0 };
  var extra = c.gesperrt ? ' · ' + c.gesperrt + ' gesperrt'
    : c.rueckfragen ? ' · ' + c.rueckfragen + (c.rueckfragen === 1 ? ' Rückfrage' : ' Rückfragen')
    : c.hinweise ? ' · ' + c.hinweise + (c.hinweise === 1 ? ' Hinweis' : ' Hinweise') : '';
  // its colour says the state, as »PII« does: green nothing stood out, orange a question, red a lock
  b.classList.toggle('sec-locked', c.gesperrt > 0);
  b.classList.toggle('sec-asked', !c.gesperrt && c.rueckfragen > 0);
  b.classList.toggle('sec-ok', !c.gesperrt && !c.rueckfragen);
  b.innerHTML = icon('shield-lock') + '<span>Sicherheit' + extra + '</span>';
}

// A new entry (app event "sicherheit"): the counts, the button and the open dialog follow.
function secEvent(data) {
  if (!data || !data.sessionID || !data.entry) return;
  var chatID = data.sessionID;
  var c = secState.counts[chatID];
  if (c && !secState.loading[chatID]) {
    if (data.entry.kind === 'rueckfrage') c.rueckfragen++;
    if (data.entry.kind === 'sperre') c.gesperrt++;
    if (secHint(data.entry)) c.hinweise = (c.hinweise || 0) + 1;
  }
  // a hint or a block the user should read now, wherever they are
  if (data.entry.meldung && typeof toast === 'function') toast(String(data.entry.meldung), 9000);
  if (secNoteBlock(chatID, data.entry)) secPostBlock(chatID);
  var asked = secState.asked[chatID] || (secState.asked[chatID] = {});
  // the chat's state (»waits for you«) comes with the list: asked anew so the button may pulse at once
  if (data.entry.kind === 'rueckfrage' && data.entry.request) { asked[data.entry.request] = true; if (typeof loadChats === 'function') loadChats(); }
  if (data.entry.kind === 'antwort' && data.entry.request) delete asked[data.entry.request];
  secPaint(chatID);
  if (secShown(chatID)) {
    var b = document.getElementById('chat-sicherheit');
    if (b) secLabel(b, chatID);
  }
  var open = secState.view;
  if (open && open.chatID === chatID) {
    open.st.entries.unshift(data.entry);
    open.view.render();
  }
}

function secOpen(chatID) {
  if (piiState.open) return;
  secLoad(chatID).then(function (entries) {
    if (entries === null) { toast('Konnte die Sicherheit dieses Chats nicht laden.'); return; }
    var b = document.getElementById('chat-sicherheit');
    if (b) secLabel(b, chatID);
    secDialog(chatID, entries);
  });
}

// Rows from the entries (newest first): an answer goes to its question; a question that came from
// the check of commands takes that check's reasons, which then have no row of their own.
function secRows(entries) {
  var replies = {};
  entries.forEach(function (e) { if (e && e.kind === 'antwort' && e.request && !replies[e.request]) replies[e.request] = e.reply; });
  var used = {}, asked = {};
  var rows = [];
  var when = function (e) { var t = Date.parse(e && e.at); return isNaN(t) ? 0 : t; };
  entries.forEach(function (e, i) {
    if (!e || e.kind === 'antwort' || used[i]) return;
    if (e.kind === 'rueckfrage') {
      var key = e.request || ('#' + e.at);
      if (asked[key]) return;   // the same question reported again
      asked[key] = true;
    }
    var row = { entry: e, check: null, reply: null };
    if (e.kind === 'rueckfrage') {
      // a question of the check of task and read content carries its answer itself
      row.reply = e.reply || replies[e.request] || '';
      // the check that raised it: a »rueckfrage« or »fehler« of the command check close before it
      // (entries newest first, so it follows), whether or not the question was marked as ours
      for (var j = 0; (e.own || /bash|shell/i.test(e.permission || '')) && j < entries.length; j++) {
        var p = entries[j];
        if (!p || used[j] || p.kind !== 'pruefung' || (p.outcome !== 'rueckfrage' && p.outcome !== 'fehler')) continue;
        if (Math.abs(when(e) - when(p)) <= 15000) { used[j] = true; row.check = p; break; }
      }
    }
    rows.push(row);
  });
  return rows;
}

function secNotable(row) {
  var e = row.entry;
  return e.kind === 'sperre' || e.kind === 'rueckfrage' || e.kind === 'hinweis' || (e.kind === 'pruefung' && (e.outcome === 'rueckfrage' || e.outcome === 'fehler'));
}

var SEC_ART_LABEL = { auftrag: 'Auftrag', inhalt: 'gelesener Inhalt' };

function secHeadline(row) {
  var e = row.entry;
  if (e.kind === 'sperre') return 'Gesperrt: ' + (SEC_LOCK_LABEL[e.lock] || 'Aktion') + ((e.lock === 'auftrag' || e.lock === 'inhalt') && e.name ? ' · ' + e.name : '');
  if (e.kind === 'hinweis') return 'Hinweis: ' + (SEC_ART_LABEL[e.art] || 'Inhalt') + (e.name ? ' · ' + e.name : '');
  if (e.kind === 'rueckfrage') {
    if (e.lock === 'auftrag' || e.lock === 'inhalt') return 'Rückfrage: ' + SEC_LOCK_LABEL[e.lock] + (e.lock === 'inhalt' && e.name ? ' · ' + e.name : '');
    if (row.check) return row.check.outcome === 'fehler' ? 'Befehlsprüfung nicht möglich: Rückfrage' : 'Befehlsprüfung: Rückfrage';
    return 'Rückfrage von Brain Agent';
  }
  if (e.outcome === 'lokal') return 'Lokal als harmlos erkannt';
  if (e.outcome === 'erlaubt') return 'Befehlsprüfung: erlaubt';
  if (e.outcome === 'fehler') return e.unattended ? 'Befehlsprüfung nicht möglich' : 'Befehlsprüfung nicht möglich: Rückfrage';
  return e.unattended ? 'Befehlsprüfung: Warnung' : 'Befehlsprüfung: Rückfrage';
}

// »Jev«, »Clef Flash«, else the name as the router gives it.
function secModelName(id) {
  var m = String(id || '');
  if (/^jev(-|$)/i.test(m)) return 'Jev';
  if (/^clef-flash(-|$)/i.test(m)) return 'Clef Flash';
  return m;
}

function secDetails(row) {
  var e = row.entry;
  var check = row.check || (e.kind === 'pruefung' || e.kind === 'hinweis' || (e.kind === 'sperre' && e.model) ? e : null);
  var parts = [];
  if (e.kind === 'sperre' && e.reason) parts.push(e.reason);
  if (e.kind === 'rueckfrage' && !row.check && SEC_PERMISSION_LABEL[e.permission]) parts.push(SEC_PERMISSION_LABEL[e.permission]);
  if (check) {
    // only what it is about – no scores, no checking model, no cache (no internals in the window);
    // a reason the block already names is not repeated
    (check.reasons || []).forEach(function (r) {
      if (r && r.label && parts.join(' ').indexOf(r.label) < 0) parts.push(r.label);
    });
    if (check.outcome === 'fehler') parts.push('konnte nicht geprüft werden');
  }
  if (e.unattended) parts.push('ohne Nutzer, ohne Rückfrage');
  if (e.kind === 'rueckfrage' && e.frage) parts.push(e.frage);
  if (e.kind === 'rueckfrage') parts.push('Antwort: ' + ((e.lock === 'auftrag' ? SEC_REPLY_TASK : e.lock === 'inhalt' ? SEC_REPLY_READ : SEC_REPLY_LABEL)[row.reply] || 'offen'));
  return parts.join(' · ');
}

function secTime(at) {
  var d = new Date(at);
  if (isNaN(d.getTime())) return '';
  var two = function (n) { return (n < 10 ? '0' : '') + n; };
  var time = two(d.getHours()) + ':' + two(d.getMinutes());
  return d.toDateString() === new Date().toDateString() ? time : two(d.getDate()) + '.' + two(d.getMonth() + 1) + '. ' + time;
}

function secDialog(chatID, entries) {
  var st = { entries: entries.slice(), filter: '', open: {} };
  st.filter = secRows(st.entries).some(secNotable) ? 'wichtig' : 'alles';
  var view = piiDialog('sicherheit', 'Sicherheit in diesem Chat', function (view) {
    var rows = secRows(st.entries);
    var chips = piiEl('div', 'chips sec-chips');
    piiChip(chips, 'Alles', st.filter === 'alles', function () { st.filter = 'alles'; view.render(); });
    piiChip(chips, 'Nur Auffälliges', st.filter === 'wichtig', function () { st.filter = 'wichtig'; view.render(); });
    view.body.append(chips);
    var shown = st.filter === 'wichtig' ? rows.filter(secNotable) : rows;
    if (!rows.length) view.body.append(piiEl('div', 'muted sec-empty', 'In diesem Chat wurde noch nichts geprüft.'));
    else if (!shown.length) view.body.append(piiEl('div', 'muted sec-empty', 'Nichts Auffälliges in diesem Chat.'));
    var list = piiEl('div', 'pii-list sec-list');
    shown.forEach(function (row) {
      var e = row.entry;
      var item = piiEl('div', 'sec-row' + (e.kind === 'sperre' ? ' sec-row-locked' : secHint(e) ? ' sec-row-hint' : ''));
      var head = piiEl('div', 'sec-head');
      head.append(piiEl('span', 'sec-time', secTime(e.at)), piiEl('span', 'sec-title', secHeadline(row)));
      item.append(head);
      var command = String(e.command || '');
      if (command) {
        var key = e.at + '|' + e.kind + '|' + (e.request || '');
        var long = command.length > SEC_CMD_SHORT;
        var whole = long && st.open[key];
        var code = piiEl('code', 'sec-cmd selectable' + (long ? ' sec-cmd-long' : ''), whole || !long ? command : command.slice(0, SEC_CMD_SHORT) + ' …');
        if (long) {
          code.title = whole ? 'Kürzer zeigen' : 'Ganz zeigen';
          code.addEventListener('click', function () { st.open[key] = !st.open[key]; view.render(); });
        }
        item.append(code);
      }
      var details = secDetails(row);
      if (details) item.append(piiEl('div', 'sec-details muted', details));
      list.append(item);
    });
    if (shown.length) view.body.append(list);
    piiButton(view.foot, 'Schließen', 'btn-primary', view.close);
  });
  if (!view) return;
  secState.view = { chatID: chatID, st: st, view: view };
  view.onClose = function () { secState.view = null; };
}

// ---- »working« in the buttons ----------------------------------------------------------------
//
// on: shown only if still busy after 300 ms; off: kept until it was visible 600 ms; overlapping
// checks of one kind are counted; without an »off« within 15 s it ends by itself.

function secBusyOf(chatID, kind) {
  var per = secBusy[chatID] || (secBusy[chatID] = {});
  return per[kind] || (per[kind] = { n: 0, shown: false, since: 0, start: null, end: null, safety: null });
}

function secBusyEvent(data) {
  if (!data || !data.sessionID || (data.what !== 'befehl' && data.what !== 'pii')) return;
  var chatID = data.sessionID, kind = data.what;
  var s = secBusyOf(chatID, kind);
  if (data.on) {
    s.n++;
    if (s.end) { clearTimeout(s.end); s.end = null; }
    clearTimeout(s.safety);
    // an answer turned back runs as long as the model writes: up to 3 min for PII
    s.safety = setTimeout(function () { secBusyStop(chatID, kind); }, kind === 'pii' ? 180000 : 15000);
    if (!s.shown && !s.start) {
      s.start = setTimeout(function () {
        s.start = null;
        if (s.n > 0) { s.shown = true; s.since = Date.now(); secPaint(chatID); }
      }, 300);
    }
    return;
  }
  s.n = Math.max(0, s.n - 1);
  if (s.n > 0) return;
  clearTimeout(s.safety); s.safety = null;
  if (s.start) { clearTimeout(s.start); s.start = null; }
  if (!s.shown || s.end) return;
  s.end = setTimeout(function () {
    s.end = null;
    if (s.n === 0) { s.shown = false; secPaint(chatID); }
  }, Math.max(0, 600 - (Date.now() - s.since)));
}

function secBusyStop(chatID, kind) {
  var s = secBusyOf(chatID, kind);
  [s.start, s.end, s.safety].forEach(function (t) { if (t) clearTimeout(t); });
  s.n = 0; s.shown = false; s.start = s.end = s.safety = null;
  secPaint(chatID);
}

// Both buttons of the chat shown: the class `working` and the tooltip while checking.
// An open question counts only while the chat waits for the user: a run that ended meanwhile
// leaves its question unanswered, and the button must not pulse for it.
function secWaiting(chatID) {
  var open = secState.asked[chatID];
  if (!open || !Object.keys(open).length) return false;
  var chat = (typeof state !== 'undefined' && state.chats || []).filter(function (c) { return c.id === chatID; })[0];
  // »waiting« or still »busy«: the list may be read a moment before the chat shows the question
  // (mac-test, Beta 211: no pulse); an ended or failed run has no open question
  return Boolean(chat && (chat.state === 'waiting' || chat.state === 'busy'));
}
function secPaint(chatID) {
  if (!secShown(chatID)) return;
  var bar = $('chat-bar');
  if (!bar) return;
  var per = secBusy[chatID] || {};
  [['befehl', bar.querySelector('#chat-sicherheit')], ['pii', bar.querySelector('.chat-pii')]].forEach(function (pair) {
    var b = pair[1];
    if (!b) return;
    var on = Boolean(per[pair[0]] && per[pair[0]].shown) ||
      (pair[0] === 'befehl' && secWaiting(chatID)) ||
      (pair[0] === 'pii' && typeof piiState !== 'undefined' && Boolean(piiState.open && piiState.open.kind === 'review' && piiState.open.chat === chatID));
    if (on && !b.classList.contains('working')) {
      b.dataset.title = b.title || '';
      b.title = SEC_WORKING_TITLE[pair[0]];
    } else if (!on && b.classList.contains('working')) {
      b.title = b.dataset.title || '';
    }
    b.classList.toggle('working', on);
  });
}
