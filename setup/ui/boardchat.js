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
   (chat/keep). A source opens its file, a row with a question asks in the same chat. Without the
   plugin there is no panel. Text from the model goes in as text only. */
'use strict';

var bchat = { session: '', list: [], installed: false, pick: {}, closed: {}, states: {}, drawn: '', seq: 0, sending: {} };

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
    // A new view comes to the front, also into a panel that was closed.
    if (newest && newest !== before && before) { delete bchat.pick[id]; delete bchat.closed[id]; }
    bchatDraw();
  }).catch(function () { /* stays as it is */ });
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
  if (v.ok && v.board && v.kind === 'data' && !(v.form && v.form.kept)) {
    var keep = bchatEl('button', 'btn btn-sm btn-ghost bchat-keep', 'Als Auswertung speichern');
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
  var id = session + '|' + bchatKey(v);
  if (bchat.sending[id] || bchatPhase(session, v)) return;
  clearTimeout(st._keep);
  bchat.sending[id] = true;
  bchatDraw();
  var started = Date.now();
  api('POST', 'chat/submit', { id: session, what: bchatKey(v), form: { button: button, values: values } }).then(function () {
    v.form = v.form || {};
    v.form.state = 'sent';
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
    if (e.message === 'Schon gesendet.') { v.form = v.form || {}; v.form.state = 'sent'; }
    toast(e.message);
    bchatDraw();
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
