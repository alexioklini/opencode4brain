/* Brain-Agent: runs inside opencode's interface when the app window shows it in its frame
   (chat_proxy.go adds it to every page). It tells the window which session is open and opens
   the one the window's list asks for, without loading the page anew; it draws views of the chat
   in place of their brain-ansicht blocks (way A, below). */
(function () {
  'use strict';
  var PARENT = '{{PARENT}}';
  if (window.parent === window) return;
  var key = btoa(location.origin).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '');

  function post(msg) { try { window.parent.postMessage(msg, PARENT); } catch (e) { /* window gone */ } }
  function current() {
    var m = location.pathname.match(/\/session\/([^/]+)\/?$/);
    return m ? decodeURIComponent(m[1]) : '';
  }
  var last = null;
  function report() {
    var now = location.pathname;
    if (now === last) return;
    last = now;
    post({ brain: 'route', session: current(), path: now });
    bvSchedule();
  }
  ['pushState', 'replaceState'].forEach(function (name) {
    var original = history[name];
    history[name] = function () {
      var result = original.apply(this, arguments);
      setTimeout(report, 0);
      return result;
    };
  });
  window.addEventListener('popstate', function () { setTimeout(report, 0); });

  function focusComposer(tries) {
    var box = document.querySelector('[data-component="composer"] [contenteditable="true"], [data-component="composer"] textarea, [contenteditable="true"]');
    if (box) { box.focus(); return; }
    if ((tries || 0) < 20) setTimeout(function () { focusComposer((tries || 0) + 1); }, 100);
  }

  // After the opencode service restarted (an update), the page in the frame may still ask the old
  // service for parts of itself and then shows only an error page (»Importing a module script
  // failed«). Then load the page anew – a few times, waiting longer each time, while the service
  // is still starting (mac-test Beta 139: the frame stayed on the error page until reloaded by hand).
  var BROKEN = /Importing a module script failed|Failed to fetch dynamically imported module|error loading dynamically imported module|Unable to preload CSS/i;
  function healAfterRestart(reason) {
    var tries = 0;
    try { tries = Number(sessionStorage.getItem('brain-heal') || '0'); } catch (e) { /* no storage */ }
    if (tries >= 6) return;
    try { sessionStorage.setItem('brain-heal', String(tries + 1)); } catch (e) { /* no storage */ }
    setTimeout(function () { location.reload(); }, Math.min(1000 * Math.pow(2, tries), 20000));
  }
  window.addEventListener('error', function (ev) { if (BROKEN.test(String(ev.message || ''))) healAfterRestart(); });
  window.addEventListener('unhandledrejection', function (ev) {
    var r = ev.reason; if (BROKEN.test(String(r && r.message || r || ''))) healAfterRestart();
  });
  (function watchBroken(n) {
    var body = document.body && document.body.innerText || '';
    if (BROKEN.test(body)) { healAfterRestart(); return; }
    if (n < 60) setTimeout(function () { watchBroken(n + 1); }, 1000);
    else try { sessionStorage.removeItem('brain-heal'); } catch (e) { /* no storage */ }
  })(0);

  // A link in the chat that leads out of opencode – any kind (https, mailto, tel, file, smb, an app's
  // own scheme): the app's window opens no new window (WKWebView, WebView2 do nothing for
  // target=_blank), so the app hands it to the system, which decides what opens it (owner's
  // decision 2026-12-13: programs are installed and managed centrally). Links inside opencode's own
  // interface stay as they are.
  function outside(href) {
    var url;
    try { url = new URL(href, location.href); } catch (e) { return null; }
    // opencode's own pages stay in the frame; what only means something inside a page is no link out
    if ((url.protocol === 'http:' || url.protocol === 'https:') && url.origin === location.origin) return null;
    if (/^(javascript|data|blob|about):$/.test(url.protocol)) return null;
    return url.href;
  }
  // opencode 2.5.1 takes the address off some links before it shows them: a link to a file
  // (file:///C:/…, /Users/…) keeps only data-local-link and would open in opencode's own file view;
  // one to an app (msteams:, smb:) keeps only data-app-link. A file with a full path goes to the
  // system like any link; a path inside the chat's folder stays with opencode.
  function localFile(path) {
    var p = String(path || '').replace(/#L\d+(-L\d+)?$/, '').replace(/\\/g, '/');
    var drive = /^([A-Za-z]:)(\/.*)$/.exec(p);
    if (!drive && p.charAt(0) !== '/') return null;
    var rest = drive ? drive[2] : p;
    var enc = rest.split('/').map(function (part) { return encodeURIComponent(part); }).join('/');
    return drive ? 'file:///' + drive[1] + enc : 'file://' + enc;
  }
  function linkOf(a) {
    if (a.hasAttribute('data-app-link')) return outside(a.getAttribute('data-app-link'));
    if (a.hasAttribute('data-local-link')) return localFile(a.getAttribute('data-local-link'));
    return outside(a.getAttribute('href'));
  }
  window.addEventListener('click', function (ev) {
    if (ev.button !== 0) return;
    var a = ev.target && ev.target.closest ? ev.target.closest('a[href], a[data-local-link], a[data-app-link]') : null;
    var href = a && linkOf(a);
    if (!href) return;
    ev.preventDefault();
    ev.stopPropagation();
    post({ brain: 'link', url: href });
  }, true);
  // opencode opens some addresses itself with window.open: the same way.
  var ownOpen = window.open;
  window.open = function (href) {
    var out = typeof href === 'string' || href instanceof URL ? outside(String(href)) : null;
    if (out) { post({ brain: 'link', url: out }); return null; }
    return ownOpen.apply(window, arguments);
  };

  window.addEventListener('message', function (ev) {
    if (ev.origin !== PARENT || !ev.data || typeof ev.data.brain !== 'string') return;
    // Light or dark as chosen in the app: opencode follows a change of its stored scheme.
    if (ev.data.brain === 'scheme' && /^(system|light|dark)$/.test(ev.data.scheme)) {
      try {
        if (localStorage.getItem('opencode-color-scheme') !== ev.data.scheme) {
          localStorage.setItem('opencode-color-scheme', ev.data.scheme);
          window.dispatchEvent(new StorageEvent('storage', { key: 'opencode-color-scheme', newValue: ev.data.scheme, storageArea: localStorage }));
        }
      } catch (e) { /* no storage */ }
      return;
    }
    // The model's thinking open or closed (scheme.js brainThinking). opencode 2.5.1 reads its
    // settings only when it loads (a storage event does not reach them): after a change the frame
    // loads anew – the chat goes on in the service, only its view is drawn again.
    if (ev.data.brain === 'thinking' && typeof window.brainThinking === 'function') {
      // »Nur aktuelles« ↔ »Aufgeklappt« leaves opencode's setting as it is: reload all the same, so
      // the blocks this script closed open again (win-test beta 172)
      var was = !!window.brainThinkingCurrent;
      window.brainThinkingCurrent = !!ev.data.current;
      if (window.brainThinking(!!ev.data.show) || was !== window.brainThinkingCurrent) location.reload();
      return;
    }
    if (ev.data.brain === 'open' && ev.data.session) {
      var path = '/server/' + key + '/session/' + encodeURIComponent(ev.data.session);
      if (location.pathname !== path) {
        history.pushState(null, '', path);
        window.dispatchEvent(new PopStateEvent('popstate'));
      }
      if (ev.data.focus) focusComposer();
    }
  });

  // ---- only the newest thinking open (»Nur aktuelles aufgeklappt«, default since brain-setup 0.32.0) --
  // opencode 2.5.1 knows only all open or all closed (settings.v3 timelineDetail.thinking); here it
  // draws all open (chat_proxy.go) and every earlier thinking is closed once, by its own trigger, as
  // a click would: when a newer one appears, and on loading a chat all but the last. What the user
  // opens again stays open (a part is closed only once; opencode keeps that per part). The parts:
  // <div data-component="reasoning-part"> with a Kobalte collapsible whose trigger has aria-expanded.
  // An element drawn anew (the timeline is virtual, scrolled back) counts as new.
  // The newest is the thinking in the timeline's highest row (`data-index`, opencode's virtual list
  // numbers its rows in order), not the last one drawn: scrolled back, the newest answer is not drawn
  // and the last drawn thinking would stay open (win-test beta 173). Per chat (the address).
  // Once the answer is there – a text part after the newest thinking – that one closes too (since
  // brain-setup 0.33.1): open is only the thinking going on now.
  // What the user opened by hand stays open, also when opencode draws the row anew (win-test beta
  // 178: a block opened again closed with the next answer): remembered by the part's id
  // (data-timeline-part-id), per chat; only parts without an id fall back to the drawn element.
  var thinkingDone = typeof WeakSet === 'function' ? new WeakSet() : null;
  var userOpen = {};
  var newestRow = -1, newestChat = '', newestTextRow = -1;
  function partId(part) { return part.getAttribute('data-timeline-part-id') || part.getAttribute('data-part-id') || ''; }
  document.addEventListener('click', function (ev) {
    if (!ev.isTrusted || !window.brainThinkingCurrent) return;
    var part = ev.target && ev.target.closest && ev.target.closest('[data-component="reasoning-part"]');
    var id = part && partId(part);
    if (!id) return;
    // after opencode handled the click: open now = the user wants it open
    setTimeout(function () { userOpen[id] = !!part.querySelector('[aria-expanded="true"]'); }, 0);
  }, true);
  function thinkingRow(part) {
    var row = part.closest('[data-index]');
    var n = row ? Number(row.getAttribute('data-index')) : NaN;
    return isNaN(n) ? -1 : n;
  }
  function closeEarlierThinking(all) {
    if (!window.brainThinkingCurrent || !thinkingDone) return;
    if (newestChat !== location.pathname) { newestChat = location.pathname; newestRow = -1; newestTextRow = -1; userOpen = {}; }
    var parts = document.querySelectorAll('[data-component="reasoning-part"]');
    var rows = [], last = parts.length - 1;
    for (var i = 0; i < parts.length; i++) {
      rows.push(thinkingRow(parts[i]));
      if (rows[i] > newestRow) newestRow = rows[i];
    }
    var texts = document.querySelectorAll('[data-component="text-part"]');
    for (var t = 0; t < texts.length; t++) {
      if (!texts[t].textContent.trim()) continue;
      var r = thinkingRow(texts[t]);
      if (r > newestTextRow) newestTextRow = r;
    }
    for (var j = 0; j < parts.length; j++) {
      var part = parts[j];
      // the newest: its row is the highest seen; without row numbers the last drawn, as before
      var newest = newestRow >= 0 && rows[j] >= 0 ? rows[j] === newestRow && j === lastOfRow(rows, j) : j === last;
      if (newest && !answered(part, rows[j])) continue;
      var id = partId(part);
      if (id) {
        if (userOpen[id]) continue;
      } else {
        if (thinkingDone.has(part) && !all) continue;
        thinkingDone.add(part);
      }
      var trigger = part.querySelector('[aria-expanded="true"]');
      if (trigger) trigger.click();
    }
  }
  // the answer to this thinking is there: a text part with words in a later row, or after it in its row
  function answered(part, row) {
    if (row >= 0 && newestTextRow > row) return true;
    var texts = document.querySelectorAll('[data-component="text-part"]');
    for (var i = 0; i < texts.length; i++) {
      if (!texts[i].textContent.trim()) continue;
      if (part.compareDocumentPosition(texts[i]) & Node.DOCUMENT_POSITION_FOLLOWING) {
        var r = thinkingRow(texts[i]);
        if (row < 0 || r < 0 || r >= row) return true;
      }
    }
    return false;
  }
  // several thinking blocks in one row: only the last of them is the newest
  function lastOfRow(rows, j) {
    var k = j;
    for (var i = j + 1; i < rows.length; i++) if (rows[i] === rows[j]) k = i;
    return k;
  }
  var thinkingTimer = 0;
  new MutationObserver(function () {
    if (!window.brainThinkingCurrent || thinkingTimer) return;
    thinkingTimer = setTimeout(function () { thinkingTimer = 0; closeEarlierThinking(false); }, 150);
  }).observe(document.documentElement, { childList: true, subtree: true });

  // ---- views in place of their block (board_inline.go, docs/plan-ansichten.md step 4.5d, way A) --
  // A brain-ansicht block of an answer is hidden and the view drawn beside it, by board.js of the
  // plugin. Whether a block is complete and valid the app decides (it reads the event stream); while
  // it streams, »Wird geladen …«; an invalid one stays a block with »Kann nicht angezeigt werden«.
  // The window learns which views are shown here (its panel beside the chat then holds back).
  // Questions from a row, sources and closing buttons go to the window (a closing button: boards.js
  // passes it on the way back of the panel and answers board-unlock if that failed); a form sent
  // before stays locked. Text from the model goes in as text only.
  var BV_WAIT = 60000; // a block that does not become a view in this time stays a block
  var bv = { lib: null, timer: 0 };

  function bvLib() {
    if (window.drawBoard) return Promise.resolve();
    if (bv.lib) return bv.lib;
    bv.lib = new Promise(function (resolve, reject) {
      var css = document.createElement('link');
      css.rel = 'stylesheet';
      css.href = '/__brain/board.css';
      document.head.appendChild(css);
      var js = document.createElement('script');
      js.src = '/__brain/board.js';
      js.onload = function () { if (window.drawBoard) resolve(); else reject(new Error('none')); };
      js.onerror = function () { bv.lib = null; js.remove(); reject(new Error('none')); };
      document.head.appendChild(js);
    });
    return bv.lib;
  }

  function bvSchedule() {
    if (!bv.timer) bv.timer = setTimeout(bvScan, 150);
  }
  function bvScan() {
    bv.timer = 0;
    var session = current();
    if (!session) return;
    var codes = document.querySelectorAll('[data-component="markdown-code"] code.language-brain-ansicht');
    for (var i = 0; i < codes.length; i++) bvItem(codes[i], session);
  }

  // bvItem: one block – a box beside it shows the view, the wait or the hint.
  function bvItem(code, session) {
    var wrap = code.closest('[data-component="markdown-code"]');
    if (!wrap || !wrap.parentNode) return;
    var it = code.__brainBv;
    if (!it || it.session !== session) {
      it = code.__brainBv = { session: session, text: null, state: '', since: 0, busy: false, again: false, drawn: '', st: {} };
    }
    if (!it.box || !it.box.isConnected) {
      it.box = document.createElement('div');
      it.box.className = 'brain-bv';
      wrap.parentNode.insertBefore(it.box, wrap.nextSibling);
      it.drawn = '';
      if (it.state === 'ok') it.state = '';
    }
    var text = code.textContent || '';
    if (text === it.text) return;
    it.text = text;
    it.since = Date.now();
    if (it.state !== 'ok') bvShow(it, wrap, 'wait');
    bvAsk(it, wrap);
  }

  function bvAsk(it, wrap) {
    if (it.busy) { it.again = true; return; }
    it.busy = true;
    var text = it.text;
    fetch('/__brain/board', { method: 'POST', headers: { 'Content-Type': 'application/json' }, credentials: 'same-origin',
      body: JSON.stringify({ session: it.session, text: text }) })
      .then(function (r) { return r.ok ? r.json() : { state: 'wait' }; })
      .catch(function () { return { state: 'wait' }; })
      .then(function (res) {
        it.busy = false;
        if (it.again || text !== it.text) { it.again = false; bvAsk(it, wrap); return; }
        if (res.state === 'ok' && res.board) { bvDraw(it, wrap, res); return; }
        if (res.state === 'invalid') {
          bvShow(it, wrap, 'invalid');
          post({ brain: 'board-inline', session: it.session, message: res.message, index: res.index });
          return;
        }
        if (res.state === 'off') { bvShow(it, wrap, 'off'); return; }
        if (Date.now() - it.since > BV_WAIT) { bvShow(it, wrap, 'off'); return; }
        setTimeout(function () { if (text === it.text && it.box.isConnected) bvAsk(it, wrap); }, 700);
      });
  }

  // bvShow: wait (box with »Wird geladen …«, block hidden), invalid (block with the hint), off (the
  // block as opencode shows it).
  function bvShow(it, wrap, state) {
    it.state = state;
    it.drawn = '';
    it.box.textContent = '';
    it.box.className = 'brain-bv';
    if (state === 'wait') {
      wrap.setAttribute('data-brain-bv', 'hidden');
      it.box.classList.add('brain-bv-wait');
      it.box.textContent = 'Wird geladen …';
    } else {
      wrap.removeAttribute('data-brain-bv');
      if (state === 'invalid') {
        it.box.classList.add('brain-bv-bad');
        it.box.textContent = 'Kann nicht angezeigt werden';
      } else {
        it.box.classList.add('brain-bv-off');
      }
    }
  }

  function bvDraw(it, wrap, res) {
    var sig = res.message + '#' + res.index + '|' + JSON.stringify(res.board);
    if (it.state === 'ok' && it.drawn === sig) return;
    bvLib().then(function () {
      if (!it.box.isConnected) return;
      it.state = 'ok';
      it.drawn = sig;
      wrap.setAttribute('data-brain-bv', 'hidden');
      it.box.className = 'brain-bv';
      var host = document.createElement('div');
      it.box.replaceChildren(host);
      var session = it.session, st = it.st, form = res.form || {};
      // The inputs as the device keeps them (typed in the panel beside the chat or before a reload).
      if (!st.values && form.values && typeof form.values === 'object') st.values = form.values;
      st.onAsk = function (text) { post({ brain: 'board-ask', session: session, text: String(text || '') }); };
      st.onOpen = function (doc) { post({ brain: 'board-open', session: session, doc: String(doc || '') }); };
      st.onSubmit = function (button, values) {
        // The window passes it on the way back (as from its panel) and answers board-unlock if it failed.
        post({ type: 'brain-board-submit', session: session, message: res.message, index: res.index, button: button, values: values });
        bvLock(it.box, true);
      };
      window.drawBoard(host, res.board, {}, st);
      // Sent before (also from the panel, or before the page was loaded anew): stays locked.
      if (form.state === 'sent' || form.state === 'sending') bvLock(it.box, true);
      post({ brain: 'board-inline', session: session, message: res.message, index: res.index });
    }).catch(function () { bvShow(it, wrap, 'off'); });
  }

  function bvLock(box, on) {
    box.classList.toggle('brain-bv-sent', on);
    var list = box.querySelectorAll('button, input, select, textarea');
    for (var i = 0; i < list.length; i++) list[i].disabled = on;
  }

  window.addEventListener('message', function (ev) {
    if (ev.origin !== PARENT || !ev.data || ev.data.brain !== 'board-unlock') return;
    var codes = document.querySelectorAll('[data-component="markdown-code"] code.language-brain-ansicht');
    for (var i = 0; i < codes.length; i++) {
      var it = codes[i].__brainBv;
      if (it && it.box && it.drawn.indexOf(ev.data.message + '#' + ev.data.index + '|') === 0) bvLock(it.box, false);
    }
  });

  // The model choice in the order of the manifest (model_order.go): opencode 2.5.1 sorts the list by
  // name and has no setting for another order. The rows of a group (button data-slot=search-list-row,
  // data-option-key "<provider>:<model>") are put in that order; a model the manifest does not name
  // goes last. opencode's arrow keys still follow its own order: they are taken here, and opencode's
  // own key is pressed until the row next in the shown order is the active one.
  var MODEL_ORDER = {{MODEL_ORDER}};
  var modelRank = {};
  for (var mo = 0; mo < MODEL_ORDER.length; mo++) modelRank[MODEL_ORDER[mo]] = mo;
  function modelRows(parent, deep) {
    var list = deep ? parent.querySelectorAll('[data-slot="search-list-row"][data-option-key]') : parent.children;
    var out = [];
    for (var i = 0; i < list.length; i++) {
      var el = list[i];
      if (el.matches && el.matches('[data-slot="search-list-row"][data-option-key]')) out.push(el);
    }
    return out;
  }
  function rankOf(row) {
    var r = modelRank[row.getAttribute('data-option-key')];
    return r === undefined ? MODEL_ORDER.length : r;
  }
  function sortModels() {
    if (!MODEL_ORDER.length) return;
    var groups = document.querySelectorAll('[data-slot="search-list-section"]');
    for (var g = 0; g < groups.length; g++) {
      var rows = modelRows(groups[g], false);
      if (rows.length < 2 || !rows.some(function (r) { return rankOf(r) < MODEL_ORDER.length; })) continue;
      var sorted = rows.slice().sort(function (a, b) { return (rankOf(a) - rankOf(b)) || (rows.indexOf(a) - rows.indexOf(b)); });
      if (!sorted.every(function (r, i) { return r === rows[i]; })) {
        var anchor = rows[rows.length - 1].nextSibling;
        for (var k = 0; k < sorted.length; k++) groups[g].insertBefore(sorted[k], anchor);
      }
      // a new list or a new search result: opencode marks its first by name
      var keys = sorted.map(function (r) { return r.getAttribute('data-option-key'); }).join(' ');
      if (groups[g].brainModelKeys !== keys) {
        groups[g].brainModelKeys = keys;
        activateFirst(groups[g], byName(rows));
      }
    }
  }
  // opencode marks its own first row (the first by name) when the list opens or the search
  // changes (beta 161: Ballad 4 marked, Canto 4 on top; Enter would have taken Ballad). After its
  // own frame, the first row shown is marked instead – unless the user moved on meanwhile.
  function byName(rows) {
    var name = function (r) { var n = r.querySelector('[data-slot="model-dialog-name"]'); return (n || r).textContent.trim(); };
    return rows.slice().sort(function (a, b) { return name(a).localeCompare(name(b)); })[0];
  }
  function activateFirst(group, theirs) {
    var box = group.closest && group.closest('[role="listbox"]');
    var field = box && box.id && document.querySelector('[aria-controls="' + box.id + '"]');
    if (!field) return;
    requestAnimationFrame(function () { requestAnimationFrame(function () {
      var rows = modelRows(box, true);
      if (!rows.length || rows[0].hasAttribute('data-active') || !theirs.hasAttribute('data-active')) return;
      pressUntil(field, rows[0], rows.length);
    }); });
  }
  function pressUntil(field, want, max) {
    modelKeyBusy = true;
    try {
      for (var n = 0; n <= max + 1 && !want.hasAttribute('data-active'); n++) {
        field.dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowDown', code: 'ArrowDown', bubbles: true, cancelable: true }));
      }
    } finally { modelKeyBusy = false; }
  }
  var modelKeyBusy = false;
  document.addEventListener('keydown', function (ev) {
    if (modelKeyBusy || !MODEL_ORDER.length || (ev.key !== 'ArrowDown' && ev.key !== 'ArrowUp')) return;
    var field = ev.target;
    var id = field && field.getAttribute && field.getAttribute('aria-controls');
    var box = id && document.getElementById(id);
    if (!box) return;
    var rows = modelRows(box, true);
    if (rows.length < 2 || !rows.some(function (r) { return rankOf(r) < MODEL_ORDER.length; })) return;
    var at = -1;
    for (var i = 0; i < rows.length; i++) if (rows[i].hasAttribute('data-active')) at = i;
    var want = rows[ev.key === 'ArrowDown' ? (at + 1) % rows.length : (at <= 0 ? rows.length - 1 : at - 1)];
    ev.preventDefault();
    ev.stopImmediatePropagation();
    pressUntil(field, want, rows.length);
    if (want.scrollIntoView) want.scrollIntoView({ block: 'nearest' });
  }, true);
  // Sorted in the observer itself (before the list is painted, no flicker); the moves call it
  // once more and then find nothing to do.
  if (window.MutationObserver && MODEL_ORDER.length) {
    new MutationObserver(sortModels).observe(document.documentElement, { childList: true, subtree: true });
  }

  if (window.MutationObserver) {
    new MutationObserver(function (list) {
      for (var i = 0; i < list.length; i++) {
        var t = list[i].target;
        var el = t.nodeType === 1 ? t : t.parentNode;
        if (!el || !el.closest || !el.closest('.brain-bv')) { bvSchedule(); return; }
      }
    }).observe(document.documentElement, { childList: true, subtree: true, characterData: true });
  }

  // ---- opencode's own chat menu: deleting goes through the app (wastebasket, files, PII service),
  // a new title the model makes is no business of the user's: both entries are hidden -----------
  var OWN_MENU = /^(löschen|delete|regenerate title|titel neu erzeugen)\b/i;
  function hideOwnMenu() {
    var items = document.querySelectorAll('[role="menuitem"]:not([data-brain-menu])');
    for (var i = 0; i < items.length; i++) {
      items[i].setAttribute('data-brain-menu', '1');
      if (OWN_MENU.test((items[i].textContent || '').trim())) items[i].style.display = 'none';
    }
  }
  if (window.MutationObserver) new MutationObserver(hideOwnMenu).observe(document.documentElement, { childList: true, subtree: true });

  function ready() { report(); post({ brain: 'ready' }); bvSchedule(); }
  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', ready);
  else ready();
})();
