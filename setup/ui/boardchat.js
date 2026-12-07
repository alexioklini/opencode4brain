/* Brain-Agent – views in the chat (board_chat.go, board_chat_form.go, docs/plan-ansichten.md steps
   4.5a–c, way B). Loaded before app.js, whose helpers ($, api, icon, toast, isView, state) it uses
   when called; piiState from pii.js.

   The app finds complete brain-ansicht blocks in the answers of the chat shown and checks them; the
   window lists them (GET chat/<id>/boards, again on the event "chatboards") and shows the newest in a
   panel beside the chat, drawn by drawBoard of the plugin opencode-ansichten (boardLib in boards.js).
   Several views: a choice above. A view that does not check: its title and »Kann nicht angezeigt
   werden«, or »Wird korrigiert …« while the app has the model repair it. Filters, tabs and sorting
   stay per view while the window is open; inputs and the step of a sequence are kept on the device
   (chat/form) and come back after a restart. A closing button sends the inputs to the chat
   (chat/submit): »Wird gesendet …« while it goes out and a PII review is open, then the view is
   locked with »Gesendet«. A view with data and without inputs offers »Als Auswertung speichern«
   (chat/keep). A source opens its file, a row with a question asks in the same chat. »Herunterladen«
   (boards.js): the tables as Excel, the view as PDF. Without the plugin there is no panel. A view the
   chat draws in place of its block (way A) does not open the panel; its closing buttons come here
   (bchatFromFrame) and take the same way back. Text from the model goes in as text only. */
'use strict';

var bchat = { session: '', list: [], installed: false, pick: {}, closed: {}, states: {}, drawn: '', seq: 0, sending: {}, held: {} };
var BCHAT_HOLD = 3000; // how long a new view waits for the chat to draw it itself (way A)

function bchatKey(v) { return v.message + '#' + v.index; }
function bchatTitle(v) { return 'Ansicht: ' + (v.title || 'ohne Titel'); }

// bchatLoad: the views of the chat shown, from the app.
function bchatLoad(id) {
  if (!id) { bchatHide(); return; }
  var seq = ++bchat.seq;
  api('GET', 'chat/' + encodeURIComponent(id) + '/boards').then(function (res) {
    if (seq !== bchat.seq || !isView('chat') || state.view.id !== id) return;
    var before = bchat.session === id && bchat.list.length ? bchatKey(bchat.list[bchat.list.length - 1]) : '';
    bchat.session = id;
    bchat.installed = !!res.installed;
    bchat.list = res.boards || [];
    var newest = bchat.list.length ? bchatKey(bchat.list[bchat.list.length - 1]) : '';
    if (newest && newest !== before) bchatNewest(id, newest, !!before);
    bchatDraw();
  }).catch(function () { /* stays as it is */ });
}

// bchatNewest: a new view comes to the front, also into a panel that was closed – unless the chat
// draws it in place of its block (way A, boards.js hears it). While the chat may still do that, the
// panel waits instead of opening for a moment.
function bchatInFrame(session, key) { var s = boardInline[session]; return !!(s && s[key]); }
function bchatNewest(id, key, fresh) {
  if (bchatInFrame(id, key)) { bchat.closed[id] = true; return; }
  var f = state.frame;
  if (!(f && f.ready && f.session === id)) {
    if (fresh) { delete bchat.pick[id]; delete bchat.closed[id]; }
    return;
  }
  if (bchat.held[id] && bchat.held[id].key === key) return;
  bchat.held[id] = { key: key, was: !!bchat.closed[id] };
  bchat.closed[id] = true;
  setTimeout(function () {
    var h = bchat.held[id];
    if (!h || h.key !== key) return;
    delete bchat.held[id];
    if (bchatInFrame(id, key)) return;
    if (fresh) { delete bchat.pick[id]; delete bchat.closed[id]; } else if (!h.was) delete bchat.closed[id];
    if (isView('chat') && state.view.id === id) bchatDraw();
  }, BCHAT_HOLD);
}

// The app found or checked a view: the chat shown follows.
function bchatEvent(data) {
  if (data && isView('chat') && data.session === state.view.id) bchatLoad(data.session);
}

function bchatHide() {
  var el = $('bchat');
  if (el) { el.classList.add('hidden'); el.textContent = ''; }
  bchat.drawn = '';
  var b = $('chat-bchat');
  if (b) b.remove();
}

function bchatShown() {
  return bchat.installed && bchat.list.length > 0 && isView('chat') && bchat.session === state.view.id;
}

function bchatCurrent() {
  var key = bchat.pick[bchat.session];
  var v = bchat.list.filter(function (x) { return bchatKey(x) === key; })[0];
  return v || bchat.list[bchat.list.length - 1];
}

function bchatEl(tag, cls, text) {
  var n = document.createElement(tag);
  if (cls) n.className = cls;
  if (text !== undefined) n.textContent = text;
  return n;
}

// bchatPhase: where a form stands – '' (open), 'sending' or 'sent'.
function bchatPhase(session, v) {
  var id = session + '|' + bchatKey(v);
  if (bchat.sending[id]) return 'sending';
  var f = v.form || {};
  return f.state === 'sent' ? 'sent' : f.state === 'sending' ? 'sending' : '';
}

function bchatSig(v) {
  var f = v.form || {};
  return bchatKey(v) + (v.ok ? '+' : '-') + (v.fixing ? '~' : '') + (f.state || '') + (f.kept ? 'k' : '') + v.title;
}

function bchatDraw() {
  bchatBar();
  var el = $('bchat');
  if (!el) return;
  if (!bchatShown() || bchat.closed[bchat.session]) { el.classList.add('hidden'); el.textContent = ''; bchat.drawn = ''; return; }
  var v = bchatCurrent(), key = bchatKey(v), session = bchat.session;
  var sig = session + '|' + key + '|' + bchatPhase(session, v) + '|' + bchat.list.map(bchatSig).join(',');
  if (sig === bchat.drawn && !el.classList.contains('hidden')) return;
  bchat.drawn = sig;
  el.classList.remove('hidden');
  el.textContent = '';

  var head = bchatEl('div', 'bchat-head');
  if (bchat.list.length > 1) {
    var pick = bchatEl('select', 'bchat-pick');
    pick.setAttribute('aria-label', 'Ansicht');
    bchat.list.slice().reverse().forEach(function (x) {
      var o = bchatEl('option', '', bchatTitle(x));
      o.value = bchatKey(x);
      if (bchatKey(x) === key) o.selected = true;
      pick.appendChild(o);
    });
    pick.onchange = function () { bchat.pick[bchat.session] = pick.value; bchatDraw(); };
    head.appendChild(pick);
  } else {
    head.appendChild(bchatEl('div', 'bchat-title', bchatTitle(v)));
  }
  if (v.ok && v.board) {
    var down = bchatEl('button', 'bchat-close bchat-down');
    down.type = 'button';
    down.title = 'Herunterladen';
    down.setAttribute('aria-label', 'Herunterladen');
    down.innerHTML = icon('download');
    down.onclick = function () {
      var b = $('bchat') && $('bchat').querySelector('.bchat-board');
      if (b) boardDownload(down, v.title || 'Ansicht', b, 'bchat');
    };
  }
  if (v.ok && v.board && v.kind === 'data' && !(v.form && v.form.kept)) {
    var keep = bchatEl('button', 'btn btn-sm btn-ghost bchat-keep', 'Als KI-Applikation speichern');
    keep.type = 'button';
    keep.onclick = function () { bchatKeep(session, v, keep); };
    head.appendChild(keep);
  }
  var close = bchatEl('button', 'bchat-close');
  close.type = 'button';
  close.title = 'Schließen';
  close.setAttribute('aria-label', 'Schließen');
  close.innerHTML = icon('x');
  close.onclick = function () { bchat.closed[bchat.session] = true; bchatDraw(); };
  if (down) head.appendChild(down);
  head.appendChild(close);
  el.appendChild(head);

  var body = bchatEl('div', 'bchat-body');
  el.appendChild(body);
  if (!v.ok || !v.board) {
    body.appendChild(bchatEl('div', 'bchat-bad', v.fixing ? 'Wird korrigiert …' : 'Kann nicht angezeigt werden'));
    return;
  }
  var board = bchatEl('div', 'bchat-board');
  body.appendChild(board);
  var phase = bchatPhase(session, v);
  var foot = null;
  if (phase) {
    foot = bchatEl('div', 'bchat-sent', phase === 'sent' ? 'Gesendet' : 'Wird gesendet …');
    body.appendChild(foot);
  }
  var sk = session + '|' + key;
  var st = bchat.states[sk];
  if (!st) {
    // Inputs and the step of a sequence as they were kept on the device.
    st = bchat.states[sk] = {};
    var f = v.form || {};
    if (f.values && typeof f.values === 'object') st.values = f.values;
    if (f.steps && typeof f.steps === 'object') st.steps = f.steps;
  }
  st.hideTitle = true;
  st.onOpen = function (doc) {
    api('POST', 'chat/source', { id: session, what: String(doc || '') }).catch(function (e) { toast(e.message); });
  };
  st.onAsk = function (text) {
    api('POST', 'chat/ask', { id: session, note: String(text || '') }).then(function () { toast('Frage gesendet.'); })
      .catch(function (e) { toast(e.message); });
  };
  var locked = !!phase;
  st.onChange = locked || v.kind === 'data' ? null : function () { bchatKeepInputs(session, key, st); };
  st.onSubmit = v.kind === 'form' && !locked ? function (button, values) { bchatSubmit(session, v, st, button, values); } : null;
  boardLib().then(function () {
    if (!board.isConnected) return;
    window.drawBoard(board, v.board, {}, st);
    if (locked) bchatLock(board);
    // A step forward or back draws the view anew: kept, and locked again.
    var seen = JSON.stringify(st.steps || {});
    new MutationObserver(function () {
      if (locked) bchatLock(board);
      var now = JSON.stringify(st.steps || {});
      if (now !== seen && st.onChange) { seen = now; st.onChange(st); }
    }).observe(board, { childList: true });
  }).catch(function () { bchat.installed = false; bchatDraw(); });
}

// bchatLock: a sent form – inputs and closing buttons can no longer be used (filters, tabs, sorting
// and the steps of a sequence still can).
function bchatLock(board) {
  [].forEach.call(board.querySelectorAll('label.bb-f input, label.bb-f select, label.bb-f textarea, label.bb-check input, .bb-edit input, .bb-buttons button'), function (n) {
    var nav = n.tagName === 'BUTTON' && n.parentNode && n.parentNode.parentNode && n.parentNode.parentNode.classList.contains('bb-steps');
    if (!nav) n.disabled = true;
  });
}

// The inputs are kept on the device a moment after the last change.
function bchatKeepInputs(session, key, st) {
  clearTimeout(st._keep);
  st._keep = setTimeout(function () {
    api('POST', 'chat/form', { id: session, what: key, form: { values: st.values || {}, steps: st.steps || {} } }).catch(function () { /* next change */ });
  }, 600);
}

function bchatSubmit(session, v, st, button, values) {
  if (bchatPhase(session, v)) return;
  clearTimeout(st._keep);
  bchatSend(session, bchatKey(v), button, values).catch(function (e) { toast(e.message); });
}

// bchatSend: the way back – a closing button of the panel or of a view in the chat itself (way A)
// sends the inputs once (chat/submit). »Wird gesendet …« in the panel while it goes out and a PII
// review is open. Rejects with the message when it did not go out; sent before counts as sent.
var BCHAT_SENT = 'Schon gesendet.';
function bchatSend(session, key, button, values) {
  var id = session + '|' + key;
  if (bchat.sending[id]) return Promise.reject(new Error(BCHAT_SENT));
  var mark = function () {
    bchat.list.forEach(function (x) {
      if (bchat.session === session && bchatKey(x) === key) { x.form = x.form || {}; x.form.state = 'sent'; }
    });
  };
  bchat.sending[id] = true;
  bchatDraw();
  var started = Date.now();
  return api('POST', 'chat/submit', { id: session, what: key, form: { button: button, values: values } }).then(function () {
    mark();
    // The message may wait for the PII review: »Wird gesendet …« as long as it is open.
    var wait = function () {
      var review = typeof piiState !== 'undefined' && piiState.open && piiState.open.kind === 'review';
      if (review || Date.now() - started < 1500) { setTimeout(wait, 300); return; }
      delete bchat.sending[id];
      bchatDraw();
    };
    wait();
  }, function (e) {
    delete bchat.sending[id];
    if (e.message === BCHAT_SENT) { mark(); bchatDraw(); return; }
    bchatDraw();
    throw e;
  });
}

// bchatFromFrame: a closing button of a view the chat draws itself (embed.js). It locked the view;
// when the inputs did not go out it is unlocked again.
function bchatFromFrame(d) {
  if (typeof d.message !== 'string' || typeof d.index !== 'number' || !isFinite(d.index)) return;
  var b = d.button && typeof d.button === 'object' ? d.button : {};
  var button = { label: String(b.label || ''), action: String(b.action || '') };
  var values = d.values && typeof d.values === 'object' ? d.values : {};
  bchatSend(d.session, d.message + '#' + d.index, button, values).catch(function (e) {
    if (e.message === BCHAT_SENT) return; // on its way already
    toast(e.message);
    var f = state.frame, frame = $('chat-frame');
    if (f && f.base && frame && frame.contentWindow) {
      frame.contentWindow.postMessage({ brain: 'board-unlock', message: d.message, index: d.index }, f.base);
    }
  });
}

function bchatKeep(session, v, btn) {
  btn.disabled = true;
  api('POST', 'chat/keep', { id: session, what: bchatKey(v) }).then(function () {
    v.form = v.form || {};
    v.form.kept = true;
    toast('Auftrag gesendet.');
    bchatDraw();
  }, function (e) { btn.disabled = false; toast(e.message); });
}

// The button beside the chat's folder that opens a closed panel again (drawChatBar in app.js).
function bchatBar() {
  var bar = $('chat-bar'), b = $('chat-bchat');
  var want = bchatShown() && bchat.closed[bchat.session];
  if (!want) { if (b) b.remove(); return; }
  if (b || !bar || !bar.firstChild) return;
  b = bchatEl('button', 'chat-dir chat-bchat');
  b.id = 'chat-bchat';
  b.type = 'button';
  b.innerHTML = icon('chart') + '<span>Ansicht</span>';
  b.onclick = function () { delete bchat.closed[bchat.session]; bchatDraw(); };
  bar.appendChild(b);
}
