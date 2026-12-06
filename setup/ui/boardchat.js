/* Brain-Agent – views in the chat (board_chat.go, docs/plan-ansichten.md step 4.5a, way B). Loaded
   before app.js, whose helpers ($, api, icon, toast, isView, state) it uses when called.

   The app finds complete brain-ansicht blocks in the answers of the chat shown and checks them; the
   window lists them (GET chat/<id>/boards, again on the event "chatboards") and shows the newest in a
   panel beside the chat, drawn by drawBoard of the plugin opencode-ansichten (boardLib in boards.js).
   Several views: a choice above. A view that does not check: its title and »Kann nicht angezeigt
   werden«. Filters, tabs and sorting stay per view while the window is open. A source opens its file,
   a row with a question asks in the same chat. The closing buttons come with 4.5b (shown, not usable).
   Without the plugin there is no panel. Text from the model goes in as text only. */
'use strict';

var bchat = { session: '', list: [], installed: false, pick: {}, closed: {}, states: {}, drawn: '', seq: 0 };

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

function bchatDraw() {
  bchatBar();
  var el = $('bchat');
  if (!el) return;
  if (!bchatShown() || bchat.closed[bchat.session]) { el.classList.add('hidden'); el.textContent = ''; bchat.drawn = ''; return; }
  var v = bchatCurrent(), key = bchatKey(v);
  var sig = bchat.session + '|' + key + '|' + bchat.list.map(function (x) { return bchatKey(x) + (x.ok ? '+' : '-') + x.title; }).join(',');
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
    body.appendChild(bchatEl('div', 'bchat-bad', 'Kann nicht angezeigt werden'));
    return;
  }
  var board = bchatEl('div', 'bchat-board');
  body.appendChild(board);
  var session = bchat.session;
  var st = bchat.states[session + '|' + key] || (bchat.states[session + '|' + key] = {});
  st.hideTitle = true;
  st.onOpen = function (doc) {
    api('POST', 'chat/source', { id: session, what: String(doc || '') }).catch(function (e) { toast(e.message); });
  };
  st.onAsk = function (text) {
    api('POST', 'chat/ask', { id: session, note: String(text || '') }).then(function () { toast('Frage gesendet.'); })
      .catch(function (e) { toast(e.message); });
  };
  st.onSubmit = null; // the way back comes with 4.5b
  boardLib().then(function () {
    if (!board.isConnected) return;
    window.drawBoard(board, v.board, {}, st);
  }).catch(function () { bchat.installed = false; bchatDraw(); });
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
