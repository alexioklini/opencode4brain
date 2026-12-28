/* Brain-Agent chat: the app's own chat view (chat_frontend.go). It talks to the opencode service over
   its API through the app's proxy (same origin; the proxy signs in and filters keys) and speaks the
   same messages with the app's window as embed.js did for opencode's own interface.

   Fast with long chats: only the newest messages are loaded, older ones when scrolled up; a message
   far out of sight keeps only its height (its content is drawn again when it comes back); the
   details of a step are drawn only when opened; while an answer streams, only its unfinished end
   is drawn again (chatmd.js safeBoundary), once per frame. */
(function () {
  'use strict';
  var CONF = window.BRAIN_CHAT || {}, PARENT = CONF.parent || '', ORDER = CONF.order || [];
  var md = window.brainMarkdown;
  var $ = function (id) { return document.getElementById(id); };
  var esc = md.escape;

  var S = null;           // the chat shown: see openSession
  var thinking = CONF.thinking || 'current';
  var userOpen = {};      // thinking blocks opened or closed by hand: key → open
  var userGroup = {};     // groups of steps opened or closed by hand: key → open (chatgroups.js)
  var groups = window.brainGroups;
  var models = null, agents = null, defaultModel = null;

  function post(msg) { try { window.parent.postMessage(msg, PARENT); } catch (e) { /* no window */ } }

  // ---- talking to the service -----------------------------------------------------------------
  function call(method, path, body) {
    return fetch(path, { method: method, credentials: 'same-origin',
      headers: body !== undefined ? { 'Content-Type': 'application/json' } : {},
      body: body !== undefined ? JSON.stringify(body) : undefined })
      .then(function (r) {
        if (!r.ok) {
          return r.text().then(function (t) {
            var m = ''; try { m = JSON.parse(t).message || ''; } catch (e) { /* not JSON */ }
            var err = new Error(m || ('Der Dienst antwortet nicht (' + r.status + ')'));
            err.status = r.status;
            throw err;
          });
        }
        return r.status === 204 ? {} : r.json();
      });
  }
  function sp(path) { return '/api/session/' + encodeURIComponent(S.id) + path; }
  function banner(text) { $('cv-banner').textContent = text || ''; }

  // ---- the chat --------------------------------------------------------------------------------
  function openSession(id) {
    if (S && S.id === id) return;
    if (window.brainFiles) { window.brainFiles.close(); window.brainFiles.fresh(id); }
    // the text typed in another chat stays there, not in this one (win Beta 250: »Noch da?« of a
    // deleted chat showed up in every new chat); `input` is declared further down, set by then
    if (S && input) { input.value = ''; files = []; drawChips(); grow(); }
    S = { id: id, opened: Date.now(), frageBusy: false, msgs: {}, order: [], els: {}, cursor: null, loadingOlder: false, busy: false,
      perms: [], forms: [], dir: '', title: '', live: {}, refetch: {}, stick: true, gen: (S ? S.gen + 1 : 1) };
    $('cv-list').textContent = '';
    $('cv-tail').textContent = '';
    $('cv-more').textContent = '';
    try { history.replaceState(null, '', '/__brain/chat?session=' + encodeURIComponent(id)); } catch (e) { /* stays */ }
    post({ brain: 'route', session: id, path: location.pathname + location.search });
    load();
  }

  // the model with how much it thinks: a chat of a project starts with both (projekte.go)
  function ownModel(info) {
    if (!info.model || !info.model.id) return;
    S.model = { id: info.model.id, providerID: info.model.providerID };
    if (info.model.variant && info.model.variant !== 'default') S.model.variant = info.model.variant;
  }

  function load() {
    var gen = S.gen;
    Promise.all([
      call('GET', sp('/message?limit=60')),
      call('GET', sp('')).catch(function () { return null; }),
      call('GET', '/api/session/active').catch(function () { return null; })
    ]).then(function (r) {
      if (gen !== S.gen) return;
      banner('');
      var info = r[1] && (r[1].data || r[1]);
      if (info) {
        S.dir = (info.location && info.location.directory) || info.directory || '';
        loadFragen(S.dir);
        S.title = info.title || '';
        // the chat's own model and agent, as the service keeps them for the next answer
        ownModel(info);
        if (info.agent) S.agent = info.agent;
      }
      S.busy = !!(r[2] && r[2].data && r[2].data[S.id]);
      S.cursor = r[0].cursor && r[0].cursor.next || null;
      merge(r[0].data || [], true);
      drawAll();
      toBottom();
      loadAsks();
      chooserLabels();
      drawWorking();
    }).catch(function (e) {
      if (gen !== S.gen) return;
      banner('Verbindung zum Chat wird hergestellt …');
      setTimeout(function () { if (gen === S.gen) load(); }, 2000);
    });
  }

  // merge: messages from the service into the chat (newest first or oldest first, as they come).
  function merge(list, replace) {
    list.forEach(function (m) {
      if (!m || !m.id) return;
      var old = S.msgs[m.id];
      if (old && old._streaming && !replace) return;
      S.msgs[m.id] = m;
      if (!old) S.order.push(m.id);
    });
    S.order.sort();
  }

  // ---- drawing -----------------------------------------------------------------------------------
  function shown(m) {
    if (m.type === 'user' || m.type === 'compaction') return true;
    if (m.type === 'assistant') return true;
    if (m.type === 'idle') return m.outcome && m.outcome !== 'succeeded';
    if (m.type === 'synthetic') return !!(m.metadata && m.metadata.source === 'subagent');
    return false;
  }

  // ---- pictures: attachments and pictures a step read, small in the chat, large on a click -----
  // a file as an address: sent ones carry »uri«, stored ones »data« (base64) and »mime«
  function fileUri(f) {
    if (!f) return '';
    if (f.uri) return String(f.uri);
    return f.data && f.mime ? 'data:' + f.mime + ';base64,' + f.data : '';
  }
  // the note on the saved attachments is for the model only (chat_anhaenge.go)
  // A command arrives written out for the model (src/tiefe.js, src/belege.js): shown is what the person typed.
  function userShown(text) {
    return String(text).replace(/\s*<brain-anhaenge>[\s\S]*?<\/brain-anhaenge>\s*$/, '')
      .replace(/^\s*<!-- opencode4brain: tiefe -->\s*Lade den Skill »(tiefenrecherche|gremium)« und folge ihm für diese Frage:[ \t]*/, '/$1 ')
      .replace(/^\s*<!-- opencode4brain: (?:tiefe|belege) -->\s*/, '');
  }
  function isPicture(uri) { return /^data:image\/(png|jpe?g|gif|webp);/i.test(String(uri || '')); }
  function pictureHtml(uri, name) {
    return '<img class="cv-img" src="' + esc(uri) + '" alt="' + esc(base(name || 'Bild')) + '" title="' + esc(base(name || '')) + '">';
  }
  document.addEventListener('click', function (ev) {
    var img = ev.target.closest && ev.target.closest('img.cv-img');
    if (img) img.classList.toggle('cv-img-big');
  });

  // the report of a sub-agent (its own message, »background-result«): only what it found
  function subResult(childID) {
    var found = '';
    S.order.forEach(function (id) {
      var m = S.msgs[id];
      if (m && m.type === 'synthetic' && m.metadata && m.metadata.childID === childID) found = subText(m.text);
    });
    return found;
  }
  function subText(t) { return String(t || '').replace(/^\s*<background-result[^>]*>\s*/, '').replace(/\s*<\/background-result>\s*$/, '').trim(); }

  function drawAll() {
    var list = $('cv-list');
    list.textContent = '';
    S.els = {};
    var frag = document.createDocumentFragment();
    S.order.forEach(function (id) {
      var m = S.msgs[id];
      if (!shown(m)) return;
      var el = msgEl(m);
      frag.appendChild(el);
    });
    list.appendChild(frag);
    $('cv-more').textContent = S.cursor ? '' : (S.order.length ? '' : '');
    if (!S.order.some(function (id) { return shown(S.msgs[id]); })) {
      list.innerHTML = helloHtml();
      // nothing to scroll to (the arrow stayed from a long chat scrolled up before)
      $('cv-down').classList.remove('on');
    }
    closeEarlierThinking();
  }

  // the greeting of an empty chat (hello.js): »Guten Morgen, Anna«, the theme's picture; gone with
  // the first message (place)
  function helloHtml() {
    var h = window.brainHello, g = h.greeting(new Date().getHours(), CONF.name);
    return '<div class="cv-empty"><div class="hello-art" aria-hidden="true">' + h.art(document.documentElement.getAttribute('data-theme') || 'brain') + '</div>' +
      '<h1 class="cv-hello">' + esc(g.title) + '</h1><p class="cv-hello-sub">' + esc(g.sub) + '</p></div>';
  }
  // drawn again when the theme, the name or the time of day changes while it is shown
  function redrawHello() {
    var empty = $('cv-list').querySelector('.cv-empty');
    if (!empty) return;
    var fresh = document.createElement('div');
    fresh.innerHTML = helloHtml();
    var next = fresh.firstChild;
    // the same text: only the picture anew (no fade-in again)
    if (empty.querySelector('.cv-hello').textContent === next.querySelector('.cv-hello').textContent) {
      next.style.animation = 'none';
    }
    empty.replaceWith(next);
  }
  setInterval(function () {
    var t = document.querySelector('.cv-empty .cv-hello'), g = window.brainHello.greeting(new Date().getHours(), CONF.name);
    if (t && t.textContent !== g.title) redrawHello();
  }, 60000);

  function msgEl(m) {
    var el = document.createElement('div');
    el.className = 'cv-msg';
    el.setAttribute('data-id', m.id);
    fill(el, m);
    S.els[m.id] = el;
    watch(el);
    return el;
  }

  // place: a message's element in order among those drawn.
  function place(m) {
    if (!shown(m)) return null;
    var el = S.els[m.id];
    if (el) { fill(el, m); return el; }
    el = msgEl(m);
    var list = $('cv-list'), empty = list.querySelector('.cv-empty');
    if (empty) empty.remove();
    var at = S.order.indexOf(m.id), next = null;
    for (var i = at + 1; i < S.order.length; i++) { if (S.els[S.order[i]]) { next = S.els[S.order[i]]; break; } }
    list.insertBefore(el, next);
    return el;
  }

  function fill(el, m) {
    // drawn anew the message is empty for a moment, and the reader's place in it was lost
    var y = scroller && !stuck && el.isConnected ? scroller.scrollTop : null, was = y === null ? null : el.getBoundingClientRect();
    var over = was && was.bottom <= scroller.getBoundingClientRect().top;
    el.style.height = '';
    el.removeAttribute('data-away');
    el.className = 'cv-msg' + (m.type === 'user' ? ' cv-user' : '') + (m._streaming ? ' cv-live' : '');
    // views already drawn stay as they are: drawn anew they load again (a short flicker each time
    // the answer is redrawn, e.g. when its check comes)
    var kept = {};
    Array.prototype.forEach.call(el.querySelectorAll('.cv-bv.brain-bv[data-text]'), function (b) { kept[b.getAttribute('data-text')] = b; });
    el.innerHTML = msgHtml(m);
    Array.prototype.forEach.call(el.querySelectorAll('.cv-bv[data-closed="1"]:not([data-done])'), function (b) {
      var old = kept[b.getAttribute('data-text')];
      if (old) {
        delete kept[b.getAttribute('data-text')];
        // moved in the page, a wide table would jump back to its first column
        var at = Array.prototype.map.call(old.querySelectorAll('.bb-scroll'), function (x) { return [x, x.scrollLeft, x.scrollTop]; });
        b.replaceWith(old);
        at.forEach(function (x) { x[0].scrollLeft = x[1]; x[0].scrollTop = x[2]; });
      }
    });
    afterDraw(el, m);
    if (y !== null) {
      placeAt(y + (over ? el.getBoundingClientRect().height - was.height : 0));
      keep();
    }
    groupsSoon();
  }

  function msgHtml(m) {
    if (m.type === 'user') {
      var files = (m.files || []).map(function (f) {
        var u = fileUri(f);
        return isPicture(u) ? pictureHtml(u, f.name) : '<span class="cv-file">' + esc(base(f.name) || 'Anhang') + '</span>';
      }).join('');
      return '<div><div class="cv-bubble">' + esc(userShown(m.text || (m.payload && m.payload.text) || '')) + '</div>' +
        (files ? '<div class="cv-files">' + files + '</div>' : '') + '</div>';
    }
    if (m.type === 'synthetic') {
      var md0 = m.metadata || {}, ok = md0.state === 'completed';
      return '<div class="cv-note' + (ok || md0.state === 'running' ? '' : ' cv-bad') + '">Unter-Agent ' + (ok ? 'fertig' : md0.state === 'running' ? 'meldet sich' : 'beendet') +
        (m.description ? ' · ' + esc(short(m.description, 80)) : '') + '</div>';
    }
    if (m.type === 'compaction') return '<div class="cv-note">Ältere Nachrichten wurden zusammengefasst</div>';
    if (m.type === 'idle') {
      // »Überspringen« of a question ends the step (opencode: interrupted) – no »Abgebrochen« for it
      if (m.outcome === 'interrupted' && afterSkip(m)) return '';
      var own = m.outcome === 'interrupted' ? '' : ownStop(m);
      var withheld = m.outcome === 'interrupted' ? '' : own || blockedNote(m);
      // the user's own »Nicht ausführen« is no failure
      var calm = m.outcome === 'interrupted' || /^Dein Auftrag wurde nicht ausgeführt/.test(own);
      return '<div class="cv-note' + (calm ? '' : ' cv-bad') + '">' +
        esc(m.outcome === 'interrupted' ? 'Abgebrochen' : withheld || 'Die Antwort konnte nicht fertig werden') + '</div>';
    }
    var out = '';
    (m.content || []).forEach(function (p, i) { out += partHtml(m, p, i); });
    // »Step interrupted«: the step was stopped (»Überspringen« of a question, »Anhalten«) – opencode's
    // own view shows nothing for it either (win-test, Beta 196: »Fehler: Step interrupted«)
    if (m.error && !stepInterrupted(m.error)) out += '<div class="cv-note cv-bad">' + esc(errorText(m.error)) + '</div>';
    if (m.type === 'assistant') out += belegeHtml(m.id);
    return out;
  }

  // ---- Belege (src/belege.js) -------------------------------------------------------------------
  // The window reads the chat's checks (belege.go) and sends them ({brain: 'belege'}). Under the
  // answer they belong to (by message id) only a small marker: a dot in the colour of the button
  // »Belege« in the title bar (green all belegt, orange ohne Beleg, red a contradiction or a file's
  // finding, grey not checked) with the number of open points; it pulses while the check runs. A
  // click opens the window's popover for this answer ({brain: 'belege-open'}). Answers with nothing
  // to check have none. »Gründlich prüfen« comes from the popover ({brain: 'belege-detail'}): the
  // command starts the agent »Prüfer« in a child session of this chat.
  var belege = {};        // chat → {message id → entry | {running: true}}
  function belCount(e) {
    var c = e.counts || {}, files = 0;
    (e.dateien || []).forEach(function (f) { files += f && f.befunde ? f.befunde.length : 0; });
    var open = (c.ohne || 0) + (c.widerspruch || 0) + (c.ungelesen || 0) + files;
    var level = e.status === 'nicht-geprueft' ? 'none' : c.widerspruch || c.ungelesen || files ? 'bad' : c.ohne ? 'warn' : c.belegt ? 'ok' : c.zitiert ? 'cited' : '';
    return { open: open, level: level, files: files };
  }
  function belWords(e, k) {
    if (e.status === 'nicht-geprueft') return 'Belege: nicht geprüft';
    if (typeof e.summary === 'string' && e.summary) return 'Belege: ' + e.summary + (k.files ? ' · ' + k.files + (k.files === 1 ? ' Befund in Dateien' : ' Befunde in Dateien') : '');
    return 'Belege: ' + k.open + ' offen';
  }
  var belOff = {};     // chat → true: »In diesem Chat prüfen« is off
  var belAsked = {};   // »sessionID messageID« → »Belege prüfen« clicked under it
  function belegeHtml(id) {
    var e = S && belege[S.id] && belege[S.id][id];
    // an answer not checked (the switch was off, »Bei Recherchen« without research): two quiet
    // buttons, shown on hover – »Belege prüfen« (the plugin checks this round now) and »Gründlich
    // prüfen« (the window's cost question, then the Prüfer)
    if (!e) return belActsHtml(id);
    // »Belege prüfen« found nothing to check: a quiet word under the answer (mac/win-test, Beta 270)
    if (e.nichts) return '<div class="cv-bel"><span class="cv-bel-nichts mp-muted">Nichts zu prüfen</span></div>';
    if (e.running) return '<div class="cv-bel"><button type="button" class="cv-bel-mark cv-bel-running" data-msg="' + esc(id) + '" data-level="' + esc(e.was || 'none') +
      '" title="Belege werden geprüft …" aria-label="Belege werden geprüft …"><span class="cv-bel-dot"></span></button></div>';
    var k = belCount(e);
    // nothing to check in this answer: no marker – after »Belege prüfen« a word (an empty entry comes
    // when the chat read something before: win-test, Beta 273)
    if (!k.level) return belAsked[S.id + ' ' + id] ? '<div class="cv-bel"><span class="cv-bel-nichts mp-muted">Nichts zu prüfen</span></div>' : '';
    var words = belWords(e, k);
    return '<div class="cv-bel"><button type="button" class="cv-bel-mark" data-msg="' + esc(id) + '" data-level="' + k.level + '" title="' + esc(words) +
      '" aria-label="' + esc(words) + '" aria-haspopup="dialog"><span class="cv-bel-dot"></span>' + (k.open ? '<span class="cv-bel-n">' + k.open + '</span>' : '') + '</button></div>';
  }
  function belText(m) {
    return (m && m.content || []).filter(function (p) { return p && p.type === 'text' && typeof p.text === 'string' && !p.synthetic; })
      .map(function (p) { return p.text; }).join('\n');
  }
  function belActsHtml(id) {
    var m = S && S.msgs[id];
    if (!m || !belText(m).trim()) return '';
    // the answer still being written: nothing yet
    if (m._streaming || (S.busy && S.order[S.order.length - 1] === id)) return '';
    return '<div class="cv-bel cv-bel-acts">' +
      '<button type="button" class="cv-bel-act" data-bel-act="pruefen" data-msg="' + esc(id) + '">Belege prüfen</button>' +
      '<button type="button" class="cv-bel-act" data-bel-act="gruendlich" data-msg="' + esc(id) + '">Gründlich prüfen</button></div>';
  }
  // from the popover: the answer into view, marked for a moment
  function belShow(id) {
    var m = S && S.msgs[id], el = m && (S.els[id] || place(m));
    if (!el) return;
    letGo();
    el.scrollIntoView({ block: 'center', behavior: 'smooth' });
    el.classList.add('cv-bel-flash');
    setTimeout(function () { el.classList.remove('cv-bel-flash'); }, 1600);
  }
  // The checked sentences in the answer's text: red wavy a contradiction, orange dotted no proof,
  // faint what is belegt. Found by their letters and digits (spaces, Markdown and case left out); a
  // sentence that is not found has none. Inline spans only: selecting and copying stay as they were.
  // the quick check since Beta 266 (entry art »zitate«): mit Quelle / ohne Quellenangabe / Quelle nicht gelesen
  var BEL_U_WORDS = { widerspruch: 'Widerspruch', ohne: 'ohne Beleg', belegt: 'belegt', zitiert: 'mit Quelle', ungelesen: 'Quelle nicht gelesen' };
  function belKey(t) { return String(t || '').toLowerCase().replace(/[\s*_`#>|\u00ad\u200b]+/g, ''); }
  function belUnderline(el, id) {
    var e = S && belege[S.id] && belege[S.id][id];
    if (!e || e.running || !Array.isArray(e.aussagen)) return;
    // the check switched off in this chat: no underlines (the marker still opens what was found) –
    // only an answer checked by hand since then has them
    if (belOff[S.id] && !belAsked[S.id + ' ' + id]) return;
    var boxes = el.querySelectorAll('.cv-text');
    if (!boxes.length) return;
    // the text nodes of the answer and, letter by letter, where each kept character stands
    var nodes = [], flat = '', at = [];
    Array.prototype.forEach.call(boxes, function (box) {
      var walk = document.createTreeWalker(box, NodeFilter.SHOW_TEXT, null);
      for (var n = walk.nextNode(); n; n = walk.nextNode()) {
        if (n.parentNode.closest('.cv-copy')) continue;
        var t = n.nodeValue;
        for (var i = 0; i < t.length; i++) {
          var k = belKey(t.charAt(i));
          if (!k) continue;
          for (var j = 0; j < k.length; j++) { flat += k.charAt(j); at.push([n, i]); }
        }
        nodes.push(n);
      }
    });
    var from = 0;
    e.aussagen.forEach(function (a, n) {
      if (!a || a.datei || !BEL_U_WORDS[a.status]) return;
      var key = belKey(a.text);
      if (key.length < 8) return;
      var hit = flat.indexOf(key, from);
      if (hit < 0) hit = flat.indexOf(key);
      if (hit < 0) return;
      from = hit + key.length;
      a._u = [at[hit], at[hit + key.length - 1], n];
    });
    // wrapped from the end, so the positions found stay valid
    var marks = e.aussagen.map(function (a) { return a && a._u; }).filter(Boolean);
    e.aussagen.forEach(function (a) { if (a) delete a._u; });
    var pieces = [];
    marks.forEach(function (u) {
      var first = u[0], last = u[1], a = e.aussagen[u[2]];
      var i0 = nodes.indexOf(first[0]), i1 = nodes.indexOf(last[0]);
      for (var i = i0; i <= i1 && i >= 0; i++) {
        var node = nodes[i], len = node.nodeValue.length;
        var s0 = i === i0 ? first[1] : 0, s1 = i === i1 ? last[1] + 1 : len;
        if (s1 > s0 && node.nodeValue.slice(s0, s1).trim()) pieces.push({ node: node, s0: s0, s1: s1, a: a, n: u[2], lead: i === i0 });
      }
    });
    pieces.sort(function (x, y) { return x.node === y.node ? y.s0 - x.s0 : 0; });
    pieces.forEach(function (x) {
      var node = x.node;
      if (x.s1 < node.nodeValue.length) node.splitText(x.s1);
      var mid = x.s0 > 0 ? node.splitText(x.s0) : node;
      var span = document.createElement('span');
      span.className = 'cv-bel-u';
      // the colours of the former statuses: a source named but not read red, cited faint
      span.setAttribute('data-status', x.a.status === 'ungelesen' ? 'widerspruch' : x.a.status);
      span.setAttribute('data-msg', id);
      span.setAttribute('data-n', String(x.n));
      if (x.lead && x.a.status !== 'belegt' && x.a.status !== 'zitiert') { span.tabIndex = 0; span.setAttribute('aria-label', (e.art === 'zitate' && x.a.status === 'ohne' ? 'ohne Quellenangabe' : BEL_U_WORDS[x.a.status]) + ': ' + x.a.text); }
      mid.parentNode.insertBefore(span, mid);
      span.appendChild(mid);
    });
  }
  // the tooltip of an underlined sentence: what the check found, the source's words and a link
  var belTip = null;
  function belTipShow(span) {
    var e = S && belege[S.id] && belege[S.id][span.getAttribute('data-msg')];
    var a = e && e.aussagen && e.aussagen[Number(span.getAttribute('data-n'))];
    if (!a || a.status === 'zitiert') return;   // a source named: its number says which
    if (!belTip) { belTip = document.createElement('div'); belTip.className = 'cv-bel-tip'; belTip.setAttribute('role', 'tooltip'); belTip.id = 'cv-bel-tip'; document.body.appendChild(belTip); }
    var q = a.quote, html = '<div class="cv-bel-tip-head" data-status="' + esc(a.status) + '">' + esc(BEL_U_WORDS[a.status] || '') + '</div>';
    if (q && q.text) {
      var where = [q.page ? 'S. ' + q.page : '', q.sheet ? 'Blatt ' + q.sheet : '', q.line && !q.page ? 'Zeile ' + q.line : ''].filter(Boolean).join(', ');
      html += '<div class="cv-bel-tip-quote">' + (a.status === 'widerspruch' ? 'Die Quelle sagt: ' : a.status === 'ohne' ? 'Nächste Stelle: ' : '') + '„' + esc(q.text) + '“</div>' +
        '<div class="cv-bel-tip-src">' + (q.path ? '<a href="' + esc(q.path) + '">' + esc(q.name || base(q.path)) + '</a>' : esc(q.name || 'Quelle')) + (where ? ', ' + esc(where) : '') + '</div>';
    } else if (a.status === 'ohne') html += '<div class="cv-bel-tip-quote">' + (e.art === 'zitate' ? 'Die Antwort nennt dafür keine Quelle.' : 'In den gelesenen Unterlagen steht dazu nichts.') + '</div>';
    html += '<div class="cv-bel-tip-more">Klicken für alle Belege</div>';
    belTip.innerHTML = html;
    belTip.hidden = false;
    var r = span.getBoundingClientRect(), w = Math.min(360, window.innerWidth - 16);
    belTip.style.maxWidth = w + 'px';
    belTip.style.left = Math.max(8, Math.min(r.left, window.innerWidth - w - 8)) + 'px';
    var below = r.bottom + 6, h = belTip.offsetHeight;
    belTip.style.top = (below + h > window.innerHeight - 8 ? Math.max(8, r.top - h - 6) : below) + 'px';
    belTip._for = span;
    span.setAttribute('aria-describedby', 'cv-bel-tip');
  }
  function belTipHide(soon) {
    if (!belTip) return;
    clearTimeout(belTip._t);
    var go = function () { if (belTip.matches(':hover')) return; belTip.hidden = true; belTip._for = null; };
    if (soon) belTip._t = setTimeout(go, 250); else go();
  }
  document.addEventListener('mouseover', function (ev) {
    var u = ev.target.closest && ev.target.closest('.cv-bel-u');
    if (u) { clearTimeout(belTip && belTip._t); if (!belTip || belTip._for !== u || belTip.hidden) belTipShow(u); return; }
    if (belTip && !belTip.hidden && !(ev.target.closest && ev.target.closest('.cv-bel-tip'))) belTipHide(true);
  });
  document.addEventListener('focusin', function (ev) { var u = ev.target.closest && ev.target.closest('.cv-bel-u'); if (u) belTipShow(u); else belTipHide(false); });
  document.addEventListener('keydown', function (ev) {
    if (ev.key === 'Escape') belTipHide(false);
    var u = (ev.key === 'Enter' || ev.key === ' ') && ev.target.closest && ev.target.closest('.cv-bel-u');
    if (u && S) { ev.preventDefault(); post({ brain: 'belege-open', session: S.id, message: u.getAttribute('data-msg'), claim: Number(u.getAttribute('data-n')) }); }
  });
  // ---- citations: the small numbers in an answer (chatmd.js) --------------------------------------
  // What the check noted for each (src/belege.js, `zitate` of a statement), in the order they stand: the
  // file read and the words in it that fit. Only a source never read is marked – whether a source backs
  // the statement nobody judges here (operator 2026-12-28), that is »Gründlich prüfen«.
  function citeFound(id, btn) {
    var e = S && belege[S.id] && belege[S.id][id], el = S && S.els[id], list = [], same = function (z) { return base(z.wie || z.name) + '\n' + (z.ort || '') + '\n' + (z.adresse || ''); };
    ((e && !e.running && e.aussagen) || []).forEach(function (a) { if (a && !a.datei) (a.zitate || []).forEach(function (z) { if (list.indexOf(z) < 0) list.push(z); }); });
    if (!list.length || !el) return null;
    // walked along with the numbers: »s. o.« repeats one, a statement left out skips some
    var at = 0, hit = null;
    Array.prototype.some.call(el.querySelectorAll('.cv-cite'), function (b) {
      var want = same({ name: b.getAttribute('data-name'), ort: b.getAttribute('data-ort'), adresse: b.getAttribute('data-adresse') }), found = null;
      for (var i = at; i < list.length && i < at + 40; i++) if (same(list[i]) === want) { found = list[i]; at = i + 1; break; }
      if (b === btn) { hit = found; return true; }
      return false;
    });
    return hit;
  }
  function citeMark(el, id) {
    if (belOff[S && S.id] && !belAsked[S.id + ' ' + id]) return;
    Array.prototype.forEach.call(el.querySelectorAll('.cv-cite'), function (b) {
      var z = citeFound(id, b);
      if (z && z.stand === 'ungelesen') b.setAttribute('data-stand', z.stand); else b.removeAttribute('data-stand');
    });
  }
  // the file a citation names, as the chat read it (without a check: from the steps of the chat)
  function citePath(name) {
    var stem = function (p) { return base(p).toLowerCase(); }, want = stem(name), hit = '';
    if (!/\.[a-z0-9]{2,5}$/.test(want) || !S) return '';
    S.order.forEach(function (id) {
      ((S.msgs[id] && S.msgs[id].content) || []).forEach(function (p) {
        var inp = p && p.type === 'tool' && ((p.state && p.state.input) || p.input);
        if (inp) ['filePath', 'path', 'file'].forEach(function (k) { if (typeof inp[k] === 'string' && stem(inp[k]) === want) hit = inp[k]; });
      });
    });
    if (hit) return hit;
    return S.dir ? S.dir.replace(/[\\/]+$/, '') + '/' + name.replace(/^\.\//, '') : '';
  }
  var citeCard = null;
  function citeClose(back) {
    if (!citeCard) return;
    var from = citeCard._from;
    citeCard.remove(); citeCard = null;
    if (from) from.removeAttribute('aria-expanded');
    if (back && from && from.isConnected) from.focus();
  }
  function citeOpen(btn) {
    var same = citeCard && citeCard._from === btn;
    citeClose(false);
    if (same || !S) return;
    var box = btn.closest('.cv-msg'), id = box ? box.getAttribute('data-id') : '', z = citeFound(id, btn) || {};
    var off = belOff[S.id] && !belAsked[S.id + ' ' + id];
    var name = z.wie ? z.name : btn.getAttribute('data-name'), quote = (!off && z.text) || btn.getAttribute('data-zitat'), url = btn.getAttribute('data-adresse');
    // the page as the check found it; a page the source does not have (a line number of a Word text) is left out
    var said = (btn.getAttribute('data-ort') || '').replace(/[\s,;(]*(?:via|mit|über|per|aus)?\s*\b[\w-]+\.py\b[^,;)]*\)?/gi, '');
    if (/\.(?:xlsx|xlsm|csv)$/i.test(name)) said = said.replace(/(^|,\s*)(?:(?:via|aus|laut)\s+(?:der\s+)?)?Analyse(?=\s*(?:,|$))/i, '$1');
    said = said.replace(/^[\s,;]+|[\s,;]+$/g, '');   // the program that read it is no place
    var place = z.page ? 'S. ' + z.page : z.stand === 'gelesen' && z.line && /^(?:S\.|Seite)\s*\d/.test(said) ? '' : said;
    var card = document.createElement('div');
    card.className = 'cv-cite-card'; card.setAttribute('role', 'dialog'); card.setAttribute('aria-label', 'Quelle'); card.tabIndex = -1; card._from = btn;
    var add = function (cls, text) { var d = document.createElement('div'); d.className = cls; d.textContent = text; card.appendChild(d); return d; };
    add('cv-cite-name', name || url || 'Quelle');
    if (place) add('cv-cite-ort', place);
    if (quote) { add('cv-cite-kopf', 'Passende Stelle:'); add('cv-cite-zitat', quote.replace(/^#+\s*/, '')); }
    if (!off && z.stand === 'ungelesen') add('cv-cite-stand', 'Diese Quelle wurde in diesem Chat nicht gelesen.');
    var file = !url && (z.path || citePath(name));
    if (url || file) {
      var go = document.createElement('button');
      go.type = 'button'; go.className = 'cv-btn cv-cite-go'; go.textContent = url ? 'Seite öffnen' : 'Im Dokument zeigen';
      go.onclick = function () {
        var sid = S.id;
        citeClose(true);
        if (url) { var out = linkOut(url); if (out) post({ brain: 'link', url: out }); return; }
        if (window.brainFiles && window.brainFiles.source) window.brainFiles.source(sid, file, { seite: z.page || Number((/(?:S\.|Seite)\s*(\d+)/.exec(btn.getAttribute('data-ort')) || [])[1]) || 0, zitat: quote }, btn);
      };
      card.appendChild(go);
    }
    document.body.appendChild(card);
    citeCard = card;
    btn.setAttribute('aria-expanded', 'true');
    var r = btn.getBoundingClientRect(), w = card.offsetWidth, h = card.offsetHeight;
    card.style.left = Math.max(8, Math.min(r.left - 12, window.innerWidth - w - 8)) + 'px';
    card.style.top = (r.bottom + 6 + h > window.innerHeight - 8 ? Math.max(8, r.top - h - 6) : r.bottom + 6) + 'px';
    (card.querySelector('button') || card).focus();
  }
  document.addEventListener('click', function (ev) {
    var b = ev.target.closest && ev.target.closest('.cv-cite');
    if (b) { ev.preventDefault(); ev.stopPropagation(); belTipHide(false); citeOpen(b); return; }
    if (citeCard && !(ev.target.closest && ev.target.closest('.cv-cite-card'))) citeClose(false);
  }, true);
  document.addEventListener('keydown', function (ev) {
    if (ev.key === 'Escape' && citeCard) { ev.stopPropagation(); citeClose(true); return; }
    var b = (ev.key === 'Enter' || ev.key === ' ') && ev.target.closest && ev.target.closest('.cv-cite');
    if (b) { ev.preventDefault(); ev.stopPropagation(); citeOpen(b); }
  }, true);
  document.addEventListener('scroll', function (ev) { if (citeCard && ev.target !== citeCard && !citeCard.contains(ev.target)) citeClose(false); }, true);
  // copied text names its sources in short: the numbers themselves hold no letters
  document.addEventListener('copy', function (ev) {
    var sel = window.getSelection && window.getSelection();
    if (!sel || !sel.rangeCount || !ev.clipboardData) return;
    var box = document.createElement('div');
    for (var i = 0; i < sel.rangeCount; i++) box.appendChild(sel.getRangeAt(i).cloneContents());
    var list = box.querySelectorAll('.cv-cite');
    if (!list.length) return;
    Array.prototype.forEach.call(list, function (b) {
      var where = [b.getAttribute('data-name'), b.getAttribute('data-ort'), b.getAttribute('data-adresse')].filter(Boolean).join(', ');
      b.replaceWith(document.createTextNode(where ? ' (' + where + ')' : ''));
    });
    box.style.cssText = 'position:fixed;left:-9999px;top:0;width:700px';
    document.body.appendChild(box);
    ev.clipboardData.setData('text/plain', box.innerText);
    ev.clipboardData.setData('text/html', box.innerHTML);
    box.remove();
    ev.preventDefault();
  });

  // from the popover: one sentence into view, marked for a moment
  function belShowClaim(id, n) {
    var el = S && S.els[id];
    var u = el && el.querySelector('.cv-bel-u[data-n="' + Number(n) + '"]');
    if (!u) { belShow(id); return; }
    letGo();
    u.scrollIntoView({ block: 'center', behavior: 'smooth' });
    var all = el.querySelectorAll('.cv-bel-u[data-n="' + Number(n) + '"]');
    Array.prototype.forEach.call(all, function (x) { x.classList.add('cv-bel-u-flash'); });
    setTimeout(function () { Array.prototype.forEach.call(all, function (x) { x.classList.remove('cv-bel-u-flash'); }); }, 1800);
  }
  function belRedraw(sid, id) {
    if (!S || S.id !== sid) return;
    var m = S.msgs[id];
    if (m && S.els[id]) place(m);
  }
  function belTake(d) {
    var sid = String(d.session), mine = belege[sid] || (belege[sid] = {});
    var changed = {};
    (Array.isArray(d.entries) ? d.entries : []).forEach(function (e) {
      if (!e || !e.messageID) return;
      var before = JSON.stringify(mine[e.messageID] || null);
      // while a check runs the marker keeps the colour it had and pulses
      if (e.kind === 'laeuft') { var was = mine[e.messageID]; if (!was || !was.running) mine[e.messageID] = { running: true, was: was ? belCount(was).level : '', alt: was || null }; }
      else if (e.kind === 'aus') { var ran = mine[e.messageID];
        // a check that ends without a result: what the answer had before is shown again
        if (ran && ran.running) { if (ran.alt) mine[e.messageID] = ran.alt; else delete mine[e.messageID]; } }
      // a check running while the frame was away: still running when it comes back
      else if (e.kind === 'pruefung') { var had = mine[e.messageID]; if (!had || had.running || String(had.at || '') <= String(e.at || '')) mine[e.messageID] = e; }
      // only what changed is drawn anew: the same checks again redrew every answer (flicker)
      if (JSON.stringify(mine[e.messageID] || null) !== before) changed[e.messageID] = true;
    });
    if (typeof d.on === 'boolean' && d.on === !!belOff[sid]) {
      belOff[sid] = !d.on;
      if (!d.on) Object.keys(belAsked).forEach(function (k) { if (k.indexOf(sid + ' ') === 0) delete belAsked[k]; });
      Object.keys(mine).forEach(function (id) { changed[id] = true; });
      belTipHide(false);
    }
    Object.keys(changed).forEach(function (id) { belRedraw(sid, id); });
  }

  function stepInterrupted(e) {
    var t = typeof e === 'string' ? e : (e && (e.message || (e.data && e.data.message))) || '';
    return /^(Step|Tool execution) interrupted$/.test(t) || (e && e.type === 'aborted');
  }
  // A tool part's error is a text or an object ({type: "aborted", message: "Tool execution
  // interrupted"} – win-test, Beta 197: »Überspringen« showed nothing).
  function errWords(e) {
    if (!e) return '';
    if (typeof e === 'string') return e;
    return [e.type, e.name, e.message, e.data && e.data.message].filter(Boolean).join(' ');
  }
  function skippedQuestion(p) {
    var st = (p && p.state) || {};
    return p && p.type === 'tool' && p.name === 'question' && (st.status === 'error' || st.status === 'failed')
      && /dismissed|interrupted|aborted/i.test(errWords(st.error));
  }
  // afterSkip: the message before this one ended with a skipped question.
  function afterSkip(m) {
    if (!S) return false;
    var i = S.order.indexOf(m.id);
    for (i--; i >= 0; i--) {
      var prev = S.msgs[S.order[i]];
      if (!prev || prev.type === 'idle') continue;
      var parts = prev.content || [];
      return prev.type === 'assistant' && parts.length > 0 && skippedQuestion(parts[parts.length - 1]);
    }
    return false;
  }

  // A task the security check withheld (sicherheit.js): its sentence instead of the bare failure
  // The window sends it ({brain: 'blocked'}): this view is a frame of its own and does not see
  // sicherheit.js (mac-test, Beta 214). Per chat the newest block: {text, at (ms)}.
  var blocked = {};
  function blockedNote(m) {
    var b = S && blocked[S.id];
    if (!b) return '';
    for (var i = S.order.indexOf(m.id) - 1; i >= 0; i--) {
      var u = S.msgs[S.order[i]];
      if (u && u.type === 'user') {
        var since = (u.time && (u.time.created || u.time.start)) || 0;
        return since && b.at >= since - 5000 ? b.text : '';
      }
    }
    return '';
  }
  // the failure notes drawn anew once the block of a task is known
  function refreshNotes(id) {
    if (!S || S.id !== id) return;
    S.order.forEach(function (k) { var m = S.msgs[k]; if (m && m.type === 'idle' && S.els[k]) place(m); });
  }

  // The check of the task held it back – a block, »Nicht ausführen«, a question nobody saw: opencode
  // ends the run with the plugin's sentence as its error (mac-test, Beta 239: »Die Antwort konnte
  // nicht fertig werden« instead). Its own sentence, read from the run's end itself.
  var OWN_STOP = /^(Dein Auftrag wurde nicht ausgeführt\.|Dieser Auftrag (enthält gefährliche Inhalte|konnte nicht geprüft werden|braucht deine Bestätigung))/;
  function ownStop(m) {
    var e = m && m.error, t = e && (e.message || (e.data && e.data.message));
    return typeof t === 'string' && OWN_STOP.test(t) ? t : '';
  }

  function errorText(e) {
    var t = typeof e === 'string' ? e : (e && (e.message || (e.data && e.data.message))) || '';
    return t ? 'Fehler: ' + t.slice(0, 400) : 'Es ist ein Fehler aufgetreten';
  }

  function partKey(m, i) { return m.id + ':' + i; }

  function partHtml(m, p, i) {
    var k = partKey(m, i);
    if (p.type === 'text') {
      if (!p.text && !p._live) return '';
      return '<div class="cv-text" data-k="' + k + '"' + (p._live ? ' data-live="1"></div>' : '>' + md.render(p.text || '') + '</div>');
    }
    if (p.type === 'reasoning') {
      if (!p.text && !p._live) return '';
      var open = thinkOpen(m, p, k);
      return '<details class="cv-think" data-k="' + k + '"' + (open ? ' open' : '') + '><summary>' + (p._live ? 'Denkt nach …' : 'Gedanken') +
        '</summary><div class="cv-think-body">' + esc(p.text || '') + '</div></details>';
    }
    if (p.type === 'tool') return toolHtml(m, p, k);
    return '';
  }

  // ---- thinking open or closed --------------------------------------------------------------------
  function thinkOpen(m, p, k) {
    if (k in userOpen) return userOpen[k];
    if (thinking === 'show') return true;
    if (thinking === 'hide') return false;
    return !!p._live;   // »Nur aktuelles aufgeklappt«: open only while it goes on
  }
  function closeEarlierThinking() {
    if (thinking !== 'current') return;
    var list = document.querySelectorAll('.cv-think[open]');
    for (var i = 0; i < list.length; i++) {
      var k = list[i].getAttribute('data-k'), part = partOf(k);
      if (!(k in userOpen) && !(part && part._live)) list[i].open = false;
    }
  }
  function partOf(k) {
    var at = k.lastIndexOf(':'), m = S.msgs[k.slice(0, at)];
    return m && m.content && m.content[Number(k.slice(at + 1))];
  }
  document.addEventListener('toggle', function (ev) {
    var d = ev.target;
    if (!d || !d.classList) return;
    if (d.classList.contains('cv-think') && d._byUser) { userOpen[d.getAttribute('data-k')] = d.open; d._byUser = false; }
    if (d.classList.contains('cv-tool') && d.open) toolBody(d);
  }, true);
  document.addEventListener('click', function (ev) {
    var s = ev.target.closest && ev.target.closest('.cv-think > summary');
    if (s) s.parentNode._byUser = true;
  }, true);

  // ---- steps folded into one line (chatgroups.js) ----------------------------------------------
  // A run of thinking and steps becomes one button »Im Web gesucht (4×), 1 Webseite gelesen ›«; its
  // rows stay as they are, only hidden (no new drawing: streaming and open details stay untouched).
  // The button sits before the run's first row; rows in later messages of the same answer are hidden
  // as well, a message with nothing left to show is hidden whole. Worked out once per moment
  // (microtask, before the next paint) after anything was drawn.
  var gq = false;
  function groupsSoon() {
    if (gq || !groups) return;
    gq = true;
    (window.queueMicrotask || function (f) { Promise.resolve().then(f); })(function () { gq = false; syncGroups(false); });
  }
  function askIds() {
    var a = {};
    (S.perms || []).forEach(function (p) { if (p.source && p.source.id) a[p.source.id] = 1; });
    (S.forms || []).forEach(function (f) { var t = f.metadata && f.metadata.tool; if (t && t.id) a[t.id] = 1; });
    return a;
  }
  function groupOpen(g) { return g.key in userGroup ? userGroup[g.key] : g.open; }
  function groupInner(g) {
    return (g.live ? '<span class="cv-spin" aria-hidden="true"></span>' : '') + '<span class="cv-group-text">' + esc(g.text) + '</span>' +
      (g.bad ? '<span class="cv-group-bad">' + esc(g.bad) + '</span>' : '');
  }
  // the first message on screen that is still there after the change: it keeps its place
  function anchorOf() {
    var top = scroller.getBoundingClientRect().top, list = $('cv-list').children;
    for (var i = 0; i < list.length; i++) {
      var r = list[i].getBoundingClientRect();
      if (r.height && r.top >= top) return { el: list[i], top: r.top };
    }
    return null;
  }
  function syncGroups(byUser) {
    if (!S || !groups) return;
    var msgs = [], streaming = false;
    S.order.forEach(function (id) { var m = S.msgs[id]; if (m && shown(m)) { msgs.push(m); if (m._streaming) streaming = true; } });
    var plan = groups.plan(msgs, { mode: thinking, busy: S.busy || streaming, asks: askIds() });
    var stick = nearBottom(), anchor = byUser || stick ? null : anchorOf();
    var byKey = {}, inGroup = {}, sigs = {};
    plan.forEach(function (g) {
      byKey[g.key] = g;
      var open = groupOpen(g);
      g.steps.forEach(function (s) { inGroup[s.id + ':' + s.i] = open; sigs[s.id] = (sigs[s.id] || '') + g.key + (open ? '+' : '-') + ';'; });
    });
    var list = $('cv-list');
    // what no longer belongs to a group
    Array.prototype.forEach.call(list.querySelectorAll('.cv-group'), function (b) { if (!byKey[b.getAttribute('data-g')]) b.remove(); });
    Array.prototype.forEach.call(list.querySelectorAll('.cv-in-group'), function (r) {
      if (!(r.getAttribute('data-k') in inGroup)) r.classList.remove('cv-in-group', 'cv-folded');
    });
    // a message far away keeps only its height: drawn again when its rows fold or open meanwhile
    Object.keys(S.els).forEach(function (id) {
      var el = S.els[id], sig = sigs[id] || '';
      if (el.hasAttribute('data-away')) { if ((el._gsig || '') !== sig) fill(el, S.msgs[id]); }
    });
    plan.forEach(function (g) {
      var open = groupOpen(g), first = g.steps[0], host = S.els[first.id];
      if (!host || host.hasAttribute('data-away')) return;
      var row = host.querySelector('[data-k="' + first.id + ':' + first.i + '"]');
      var btn = host.querySelector('.cv-group[data-g="' + cssq(g.key) + '"]');
      if (!btn) {
        btn = document.createElement('button');
        btn.type = 'button';
        btn.className = 'cv-group';
        btn.setAttribute('data-g', g.key);
      }
      if (row && btn.nextSibling !== row) row.parentNode.insertBefore(btn, row);
      var inner = groupInner(g);
      if (btn._inner !== inner) { btn.innerHTML = inner; btn._inner = inner; }
      btn.classList.toggle('cv-group-failed', !!g.failed);
      btn.setAttribute('aria-expanded', open ? 'true' : 'false');
      btn.setAttribute('aria-label', g.text + (g.bad ? ', ' + g.bad : ''));
      btn.title = open ? 'Schritte zuklappen' : 'Schritte aufklappen';
    });
    // the rows: hidden while their group is closed
    Object.keys(S.els).forEach(function (id) {
      var el = S.els[id];
      if (el.hasAttribute('data-away')) return;
      el._gsig = sigs[id] || '';
      if (!sigs[id] && !el.classList.contains('cv-msg-folded')) return;
      var any = false;
      Array.prototype.forEach.call(el.children, function (c) {
        var k = c.getAttribute('data-k');
        if (k !== null && k in inGroup) {
          c.classList.add('cv-in-group');
          c.classList.toggle('cv-folded', !inGroup[k]);
        }
        if (!c.classList.contains('cv-folded')) any = true;
      });
      el.classList.toggle('cv-msg-folded', !any && el.children.length > 0);
    });
    if (stick && !byUser) toBottom();
    else if (anchor && anchor.el.isConnected) {
      var moved = anchor.el.getBoundingClientRect().top - anchor.top;
      if (Math.abs(moved) > 0.5 && anchor.el.getBoundingClientRect().height) { scroller.scrollTop += moved; seen(); }
    }
  }
  document.addEventListener('click', function (ev) {
    var b = ev.target.closest && ev.target.closest('.cv-group');
    if (!b || !S) return;
    userGroup[b.getAttribute('data-g')] = b.getAttribute('aria-expanded') !== 'true';
    syncGroups(true);
  });

  // ---- steps (tools), shortly ------------------------------------------------------------------
  function base(p) { p = String(p || ''); var parts = p.split(/[\\/]/); return parts[parts.length - 1] || p; }
  function short(s, n) { s = String(s || '').replace(/\s+/g, ' ').trim(); return s.length > n ? s.slice(0, n - 1) + '…' : s; }
  function toolWords(p) {
    var n = String(p.name || ''), inp = (p.state && p.state.input) || {}, meta = (p.state && p.state.metadata) || {};
    var path = inp.path || inp.filePath || inp.file_path || inp.file || '';
    switch (n) {
      case 'read': return ['Datei gelesen', base(path)];
      case 'write': return ['Datei geschrieben', base(path)];
      case 'edit': case 'patch': case 'apply_patch': case 'multiedit': return ['Datei geändert', base(path)];
      case 'shell': case 'bash': {
        var own = window.brainGroups && window.brainGroups.ownSkill(inp.command);
        if (own) return ['Fähigkeit genutzt', short(inp.description || own, 80)];
        return ['Befehl ausgeführt', short(inp.description || inp.command, 80)];
      }
      case 'glob': case 'grep': case 'list': case 'ls': return ['Dateien durchsucht', short(inp.pattern || inp.path, 60)];
      case 'webfetch': case 'fetch': try { return ['Webseite gelesen', new URL(inp.url).host]; } catch (e) { return ['Webseite gelesen', '']; }
      case 'websearch': case 'search': return ['Im Web gesucht', short(inp.query, 60)];
      case 'question': {
        var a = meta.answers || meta.answer;
        var txt = a ? (Array.isArray(a) ? a : Object.keys(a).map(function (k) { return a[k]; })).map(function (v) { return Array.isArray(v) ? v.join(', ') : String(v); }).join(' · ') : '';
        return ['Rückfrage', short(txt, 80)];
      }
      case 'task': case 'subagent': case 'agent': return ['Unter-Agent', short(inp.description || inp.prompt, 80)];
      case 'skill': {
        // opencode names the skill in »id« (2.6), earlier in »name«
        var id = inp.id || inp.name || inp.skill || '';
        return ['Fähigkeit genutzt', short(window.brainGroups ? window.brainGroups.skillName(id) : id, 60)];
      }
      case 'todowrite': case 'todo': case 'todoread': return ['Aufgabenliste aktualisiert', ''];
      case 'codemode': case 'execute': return ['Schritte ausgeführt', short(inp.description, 60)];
    }
    return ['Werkzeug genutzt', short(n.replace(/[_.]+/g, ' '), 60)];
  }
  function toolHtml(m, p, k) {
    var st = (p.state && p.state.status) || '', w = toolWords(p);
    var running = st === 'streaming' || st === 'running' || st === 'pending';
    var failed = st === 'error' || st === 'failed';
    if (p.name === 'question' && failed) {
      // »Überspringen« is no failure; a call that broke off before its form (the model asks
      // again) is nothing for the person – it stays out of sight (mac-test, Beta 192)
      if (!skippedQuestion(p)) return '';
      failed = false;
      w = ['Rückfrage übersprungen', ''];
    }
    return '<details class="cv-tool' + (failed ? ' cv-failed' : '') + '" data-k="' + k + '" data-call="' + esc(p.id || '') + '"><summary>' +
      (running ? '<span class="cv-spin"></span>' : '') + '<span>' + esc(w[0]) + (failed ? ' – fehlgeschlagen' : '') + '</span>' +
      (w[1] ? '<span class="cv-target">' + esc(w[1]) + '</span>' : '') + '</summary><div class="cv-tool-body"></div></details>';
  }
  // toolBody: the details, drawn only when opened.
  function toolBody(d) {
    var p = partOf(d.getAttribute('data-k')), body = d.querySelector('.cv-tool-body');
    if (!p || !body) return;
    var inp = (p.state && p.state.input) || {}, meta = (p.state && p.state.metadata) || {}, out = '';
    var content = (p.state && p.state.content) || [];
    var text = content.map(function (c) { return c && c.type === 'text' ? c.text : ''; }).join('\n');
    var pics = content.filter(function (c) { return c && c.type === 'file' && isPicture(fileUri(c)); });
    if (p.name === 'task' || p.name === 'subagent' || p.name === 'agent') {
      // the job and what came back – not the service's note to the model (»working in the background …«)
      out += '<div class="cv-sub">' + esc(short(inp.prompt || inp.description || '', 600)) + '</div>';
      var res = meta.sessionID ? subResult(meta.sessionID) : '';
      out += res ? '<div class="cv-text">' + md.render(short2(res, 20000)) + '</div>' : '<div class="cv-sub cv-muted">Arbeitet noch …</div>';
      body.innerHTML = out;
      return;
    } else if (p.name === 'question' && Array.isArray(inp.questions)) {
      var ans = Array.isArray(meta.answers) ? meta.answers : [];
      inp.questions.forEach(function (q, i) {
        out += '<div class="cv-sub"><b>' + esc(q.header || q.question || '') + '</b>' + (q.header && q.question ? ' – ' + esc(q.question) : '') +
          '<br>' + (ans[i] ? esc([].concat(ans[i]).join(', ')) : '<span class="cv-muted">keine Antwort</span>') + '</div>';
      });
      body.innerHTML = out || '<div class="cv-sub">Keine Einzelheiten</div>';
      return;
    } else if (p.name === 'read' && (inp.path || inp.filePath)) {
      out += '<div class="cv-sub">' + esc(inp.path || inp.filePath) + '</div>';
      if (pics.length) text = '';
    } else if (p.name === 'shell' || p.name === 'bash') {
      // a skill's own program: what it did, not its path and options
      if (!(window.brainGroups && window.brainGroups.ownSkill(inp.command))) out += '<pre>' + esc(inp.command || '') + '</pre>';
    } else if (Object.keys(inp).length) {
      out += '<pre>' + esc(short2(JSON.stringify(inp, null, 2), 4000)) + '</pre>';
    }
    if (text) out += '<pre>' + esc(short2(text, 20000)) + '</pre>';
    pics.forEach(function (c) { out += pictureHtml(fileUri(c), c.name); });
    body.innerHTML = out || '<div class="cv-sub">Keine Einzelheiten</div>';
  }
  function short2(s, n) { return s.length > n ? s.slice(0, n) + '\n…' : s; }

  // afterDraw: what a drawn message needs next – live text, views, cards beside steps.
  function afterDraw(el, m) {
    (m.content || []).forEach(function (p, i) {
      if (p.type === 'text' && p._live) { p._stable = p._nodes = 0; drawLive(m, i); }
    });
    views(el);
    placeAsks();
    if (m.type === 'assistant' && !m._streaming) { belUnderline(el, m.id); citeMark(el, m.id); }
    // the files the answer names and the chat made: shown below it (vorschau.js)
    if (m.type === 'assistant' && !m._streaming && S && window.brainFiles) window.brainFiles.attach(el, S.id, m.id, linkOut);
  }

  // ---- streaming: only the unfinished end is drawn again ----------------------------------------
  var pending = {}, frame = 0;
  function scheduleLive(m, i) {
    pending[partKey(m, i)] = [m, i];
    if (!frame) frame = requestAnimationFrame(flushLive);
  }
  function flushLive() {
    frame = 0;
    var stick = nearBottom();
    Object.keys(pending).forEach(function (k) { var x = pending[k]; drawLive(x[0], x[1]); });
    pending = {};
    if (stick) toBottom();
  }
  function drawLive(m, i) {
    var el = S.els[m.id], p = m.content[i];
    if (!el || el.hasAttribute('data-away')) return;
    var box = el.querySelector('[data-k="' + partKey(m, i) + '"]');
    if (!box) { fill(el, m); return; }
    if (p.type === 'reasoning') {
      var body = box.querySelector('.cv-think-body');
      if (body) {
        // follows the newest thought, unless the user scrolled up in it (mac-test, Beta 293)
        var end = body.scrollHeight - body.scrollTop - body.clientHeight < 24, at = body.scrollTop;
        body.textContent = p.text || '';
        body.scrollTop = end ? body.scrollHeight : at;
      }
      return;
    }
    if (!box.hasAttribute('data-live')) return;
    // finished blocks (the first _nodes of the box, up to _stable in the text) are not looked at again
    var text = p.text || '', from = p._stable || 0, first = p._nodes || 0, b = Math.max(from, md.safeBoundary(text));
    var fresh = document.createElement('template'), done = 0;
    if (b > from) { fresh.innerHTML = md.render(text.slice(from, b)); done = fresh.content.childNodes.length; }
    var rest = document.createElement('template');
    rest.innerHTML = md.render(text.slice(b), true);
    fresh.content.appendChild(rest.content);
    grown(box, fresh.content, first);
    if (b > from) { p._stable = b; p._nodes = first + done; views(box); }
  }
  // grown: `el` gets the content of `now`, from its child `at` on; what is there already stays the same
  // element. Drawn anew with each piece of text, the line under the mouse was gone before its wheel event
  // came (Safari), and a list that ended moved to another place and took the reader along (Beta 299).
  function grown(el, now, at) {
    var i = at || 0;
    Array.prototype.slice.call(now.childNodes).forEach(function (n) {
      var old = el.childNodes[i++];
      if (!old) { el.appendChild(n); return; }
      if (old.isEqualNode(n)) return;
      if (old.nodeType === 3 && n.nodeType === 3) { old.data = n.data; return; }
      if (old.nodeType !== 1 || old.nodeName !== n.nodeName) { el.replaceChild(n, old); return; }
      Array.prototype.slice.call(old.attributes).forEach(function (a) { if (!n.hasAttribute(a.name)) old.removeAttribute(a.name); });
      Array.prototype.forEach.call(n.attributes, function (a) { if (old.getAttribute(a.name) !== a.value) old.setAttribute(a.name, a.value); });
      grown(old, n);
    });
    while (el.childNodes.length > i) el.removeChild(el.lastChild);
  }

  // ---- events ------------------------------------------------------------------------------------
  var es = null, esTries = 0, esFirst = true;
  function listen() {
    try { es = new EventSource('/api/event'); } catch (e) { return; }
    es.onmessage = function (ev) {
      esTries = 0;
      var d; try { d = JSON.parse(ev.data); } catch (e) { return; }
      if (d && d.type) onEvent(d.type, d.data || {});
    };
    es.onerror = function () {
      // the service restarted (an update) or is starting: connect again, then catch up
      es.close();
      banner('Verbindung zum Chat wird hergestellt …');
      setTimeout(listen, Math.min(1000 * Math.pow(2, esTries++), 15000));
    };
  }

  function usage(x) { x.brain = 'usage'; x.session = S.id; post(x); }
  function liveMsg(id, d) {
    var m = S.msgs[id];
    if (!m) {
      m = S.msgs[id] = { id: id, type: 'assistant', agent: d.agent, model: d.model, content: [], time: { created: Date.now() } };
      S.order.push(id);
      S.order.sort();
    }
    m._streaming = true;
    return m;
  }
  function livePart(m, type, ordinal, make) {
    m._ord = m._ord || {};
    var key = type + ':' + (ordinal || 0), i = m._ord[key];
    if (i === undefined || !m.content[i]) {
      if (!make) return -1;
      m.content.push({ type: type, text: '', _live: true });
      i = m._ord[key] = m.content.length - 1;
    }
    return i;
  }

  function onEvent(type, d) {
    if (type === 'server.connected') {
      banner('');
      if (!esFirst && S) resync();
      esFirst = false;
      return;
    }
    if (!S) return;
    var sid = d.sessionID || (d.form && d.form.sessionID) || (d.info && d.info.sessionID);
    if (sid !== S.id) return;
    // context and cost in the window's title bar (kontext.js): each step at once, the end of a
    // compaction and of the answer
    if (/compaction\.(ended|failed)$/.test(type)) usage({ done: true });
    var m, i, stick = nearBottom();
    switch (type) {
      case 'session.inbox.enqueued':
        if (d.item && d.item.type === 'user' && !S.msgs[d.inboxID]) {
          m = S.msgs[d.inboxID] = { id: d.inboxID, type: 'user', text: (d.item.payload && d.item.payload.text) || '', files: d.item.payload && d.item.payload.files, time: { created: Date.now() } };
          S.order.push(m.id); S.order.sort();
          place(m);
          toBottom();
        }
        return;
      case 'session.execution.started':
        S.busy = true; drawWorking(); usage({ busy: true }); return;
      case 'session.step.started':
        S.busy = true;
        m = liveMsg(d.assistantMessageID, d);
        place(m); drawWorking(); if (stick) toBottom();
        if (d.model) S.model = d.model;
        if (d.agent) S.agent = d.agent;
        chooserLabels();
        return;
      case 'session.reasoning.started': case 'session.text.started':
        m = liveMsg(d.assistantMessageID, d);
        i = livePart(m, type.indexOf('reasoning') > 0 ? 'reasoning' : 'text', d.ordinal, true);
        if (type === 'session.text.started') closeLiveThinking(m);
        fill(place(m) || S.els[m.id], m); if (stick) toBottom();
        return;
      case 'session.reasoning.delta': case 'session.text.delta':
        m = liveMsg(d.assistantMessageID, d);
        var kind = type.indexOf('reasoning') > 0 ? 'reasoning' : 'text';
        i = livePart(m, kind, d.ordinal, true);
        if (!S.els[m.id]) place(m);
        m.content[i].text += d.delta || '';
        if (kind === 'text') closeLiveThinking(m);
        scheduleLive(m, i);
        return;
      case 'session.reasoning.ended': case 'session.text.ended':
        m = liveMsg(d.assistantMessageID, d);
        i = livePart(m, type.indexOf('reasoning') > 0 ? 'reasoning' : 'text', d.ordinal, true);
        m.content[i].text = typeof d.text === 'string' ? d.text : m.content[i].text;
        m.content[i]._live = false;
        redraw(m, stick);
        return;
      case 'session.tool.input.started':
        m = liveMsg(d.assistantMessageID, d);
        m.content.push({ type: 'tool', id: d.id, name: d.name, state: { status: 'streaming', input: {} } });
        closeLiveThinking(m);
        redraw(m, stick);
        return;
      case 'session.tool.called': case 'session.tool.success': case 'session.tool.error': case 'session.tool.failed':
        m = liveMsg(d.assistantMessageID, d);
        var t = (m.content || []).filter(function (p) { return p.type === 'tool' && p.id === d.id; })[0];
        if (t) {
          if (type === 'session.tool.called') { t.state.input = d.input || t.state.input; t.state.status = 'running'; }
          else if (type === 'session.tool.success') { t.state.status = 'completed'; t.state.content = d.content; t.state.metadata = d.metadata; }
          else { t.state.status = 'error'; }
          redraw(m, stick);
        } else refetch(d.assistantMessageID);
        return;
      case 'session.step.ended':
        usage({ step: { id: d.assistantMessageID, tokens: d.tokens, cost: d.cost } });
        if (S.msgs[d.assistantMessageID]) S.msgs[d.assistantMessageID]._streaming = false;
        refetch(d.assistantMessageID);
        return;
      case 'session.execution.succeeded': case 'session.execution.failed': case 'session.execution.interrupted':
      case 'session.execution.cancelled': case 'session.execution.ended':
        S.busy = false; drawWorking(); latest(); usage({ done: true }); return;
      case 'session.renamed':
        S.title = d.title || ''; return;
      case 'permission.asked': case 'permission.replied': case 'form.created': case 'form.replied': case 'form.cancelled': case 'form.deleted':
        loadAsks(); return;
      case 'rpc.opencode4brain.frage':
        // a question of the content check holds this chat's request (the plugin's inhalte.js)
        if (d.sessionID === S.id) loadFragen(d.directory);
        return;
    }
    if (type.indexOf('session.tool.') === 0 && d.assistantMessageID) refetch(d.assistantMessageID);
  }

  function closeLiveThinking(m) {
    (m.content || []).forEach(function (p) { if (p.type === 'reasoning' && p._live) p._live = false; });
    if (thinking === 'current') {
      var el = S.els[m.id];
      if (el) Array.prototype.forEach.call(el.querySelectorAll('.cv-think[open]'), function (d) {
        var k = d.getAttribute('data-k'); if (!(k in userOpen)) d.open = false;
        var s = d.querySelector('summary'); if (s && s.textContent !== 'Gedanken') s.textContent = 'Gedanken';
      });
    }
  }

  function redraw(m, stick) {
    var el = S.els[m.id];
    if (el && !el.hasAttribute('data-away')) fill(el, m); else place(m);
    closeEarlierThinking();
    if (stick) toBottom();
  }

  // refetch: a message as the service keeps it (after a step), once per moment.
  function refetch(id) {
    if (S.refetch[id]) return;
    var gen = S.gen;
    S.refetch[id] = setTimeout(function () {
      call('GET', sp('/message/' + encodeURIComponent(id))).then(function (r) {
        if (gen !== S.gen) return;
        delete S.refetch[id];
        var m = r.data || r, old = S.msgs[id];
        if (!m || !m.id) return;
        if (old && (old.content || []).some(function (p) { return p._live; })) { setTimeout(function () { refetch(id); }, 400); return; }
        var stick = nearBottom();
        S.msgs[id] = m;
        if (S.order.indexOf(id) < 0) { S.order.push(id); S.order.sort(); }
        redraw(m, stick);
      }).catch(function () { delete S.refetch[id]; });
    }, 120);
  }
  // latest: the newest messages again (after a turn, after the connection came back).
  function latest() {
    var gen = S.gen;
    call('GET', sp('/message?limit=20')).then(function (r) {
      if (gen !== S.gen) return;
      var stick = nearBottom();
      (r.data || []).forEach(function (m) {
        var old = S.msgs[m.id];
        if (old && JSON.stringify(stripLive(old)) === JSON.stringify(m)) return;
        S.msgs[m.id] = m;
        if (!old) { S.order.push(m.id); }
      });
      S.order.sort();
      (r.data || []).forEach(function (m) { if (shown(m)) redraw(S.msgs[m.id], false); });
      // optimistic user lines the service keeps under another id
      if (stick) toBottom();
      chooserLabels();
    }).catch(function () { /* next turn */ });
  }
  function stripLive(m) { var c = {}; Object.keys(m).forEach(function (k) { if (k.charAt(0) !== '_') c[k] = m[k]; }); return c; }
  function resync() {
    banner('');
    call('GET', '/api/session/active').then(function (r) { S.busy = !!(r.data && r.data[S.id]); drawWorking(); }).catch(function () {});
    latest();
    loadAsks();
  }

  // ---- the working line -----------------------------------------------------------------------
  function drawWorking() {
    var tail = $('cv-tail'), w = tail.querySelector('.cv-working');
    if (S.busy && !w) {
      w = document.createElement('div');
      w.className = 'cv-working';
      w.innerHTML = '<span class="cv-spin"></span><span>Arbeitet …</span>';
      tail.appendChild(w);
    } else if (!S.busy && w) w.remove();
    sendState();
    groupsSoon();
  }

  // ---- questions and permissions, in their place ------------------------------------------------
  function loadAsks() {
    var gen = S.gen;
    Promise.all([call('GET', sp('/permission')).catch(function () { return []; }), call('GET', sp('/form')).catch(function () { return []; })])
      .then(function (r) {
        if (gen !== S.gen) return;
        S.perms = arr(r[0]); S.forms = arr(r[1]);
        placeAsks(true);
        groupsSoon();
      });
  }
  function arr(x) { return Array.isArray(x) ? x : (x && Array.isArray(x.data) ? x.data : []); }

  var ACTIONS = { shell: 'Einen Befehl ausführen', bash: 'Einen Befehl ausführen', edit: 'Eine Datei ändern', write: 'Eine Datei schreiben',
    read: 'Eine Datei lesen', webfetch: 'Eine Webseite lesen', external_directory: 'Einen Ordner außerhalb des Chats nutzen' };
  function placeAsks(redrawAll) {
    if (!S) return;
    var want = {};
    S.perms.forEach(function (p) { want['p:' + p.id] = p; });
    S.forms.forEach(function (f) { want['f:' + f.id] = f; });
    Array.prototype.forEach.call(document.querySelectorAll('.cv-card[data-ask]'), function (c) {
      if (!want[c.getAttribute('data-ask')]) c.remove();
    });
    var stick = nearBottom();
    Object.keys(want).forEach(function (key) {
      var a = want[key], card = document.querySelector('.cv-card[data-ask="' + key + '"]');
      if (!card) {
        card = document.createElement('div');
        card.className = 'cv-card';
        card.setAttribute('data-ask', key);
        if (key.charAt(0) === 'p') permCard(card, a); else formCard(card, a);
      }
      // beside its step, else at the end
      var call = key.charAt(0) === 'p' ? a.source && a.source.id : a.metadata && a.metadata.tool && a.metadata.tool.id;
      var step = call && document.querySelector('.cv-tool[data-call="' + cssq(call) + '"]');
      if (step) { if (step.nextSibling !== card) step.parentNode.insertBefore(card, step.nextSibling); }
      else if (card.parentNode !== $('cv-tail')) $('cv-tail').insertBefore(card, $('cv-tail').firstChild);
    });
    if (stick) toBottom();
  }
  function cssq(s) { return String(s).replace(/["\\]/g, '\\$&'); }

  function permCard(card, p) {
    var what = ACTIONS[p.action] || 'Einen Schritt ausführen';
    // `message`: why it asks (e.g. the check of risky commands: »Dieser Befehl schickt Daten …«)
    card.innerHTML = '<h4>Darf der Agent das?</h4><div class="cv-what">' + esc(what) + '</div>' +
      (p.message ? '<div class="cv-why">' + esc(p.message) + '</div>' : '') +
      ((p.resources || []).length ? '<pre>' + esc((p.resources || []).join('\n')) + '</pre>' : '') +
      '<div class="cv-row"><button type="button" class="cv-btn cv-primary" data-d="once">Einmal erlauben</button>' +
      ((p.save || []).length ? '<button type="button" class="cv-btn" data-d="always">Immer erlauben</button>' : '') +
      '<button type="button" class="cv-btn" data-d="reject">Ablehnen</button></div>';
    card.onclick = function (ev) {
      var b = ev.target.closest('button[data-d]');
      if (!b) return;
      lock(card, true);
      call('POST', sp('/permission/' + encodeURIComponent(p.id) + '/reply'), { decision: b.getAttribute('data-d') })
        .then(loadAsks).catch(function (e) {
          // a question of a run that ended meanwhile is gone at opencode: no English error with an
          // internal id, the card just goes (mac-test, Beta 209)
          if (/not found/i.test(String(e && e.message))) { banner('Diese Rückfrage ist nicht mehr offen.'); loadAsks(); return; }
          lock(card, false); banner(e.message);
        });
    };
  }

  // formCard: every kind of field opencode's forms know – text (with choices: one of them),
  // multiselect (several), yes/no, numbers, a link; defaults ticked, fields shown only »when« an
  // earlier answer fits, hidden ones left out.
  function fieldMulti(fl) { return fl.type === 'multiselect' || fl.type === 'array' || !!fl.multiple; }
  function formCard(card, f) {
    var fields = (f.fields || []).filter(function (fl) { return !fl.hidden; });
    var html = '<h4>' + esc(f.title && f.title !== 'Questions' ? f.title : 'Rückfrage') + '</h4>';
    fields.forEach(function (fl, n) {
      html += '<div class="cv-field" data-n="' + n + '"><div class="cv-q">' + esc(fl.title || '') + '</div>' +
        (fl.description && fl.description !== fl.title ? '<div class="cv-what">' + esc(fl.description) + '</div>' : '');
      if (fl.type === 'external') {
        html += '<a class="cv-btn" href="' + esc(fl.url || '') + '" target="_blank" rel="noopener">Öffnen</a></div>';
        return;
      }
      var multi = fieldMulti(fl), opts = fl.options || [];
      if (fl.type === 'boolean') opts = [{ value: 'true', label: 'Ja' }, { value: 'false', label: 'Nein' }];
      var def = fl.default === undefined ? [] : [].concat(fl.default).map(String);
      opts.forEach(function (o) {
        html += '<label class="cv-opt"><input type="' + (multi ? 'checkbox' : 'radio') + '" name="f' + n + '" value="' + esc(o.value) + '"' +
          (def.indexOf(String(o.value)) >= 0 ? ' checked' : '') + '><span>' +
          esc(o.label || o.value) + (o.description ? '<small>' + esc(o.description) + '</small>' : '') + '</span></label>';
      });
      if (fl.type === 'number' || fl.type === 'integer') {
        html += '<input class="cv-input" type="number" data-own="1"' + (fl.type === 'integer' ? ' step="1"' : ' step="any"') +
          (typeof fl.minimum === 'number' ? ' min="' + fl.minimum + '"' : '') + (typeof fl.maximum === 'number' ? ' max="' + fl.maximum + '"' : '') +
          (typeof fl.default === 'number' ? ' value="' + fl.default + '"' : '') + ' placeholder="Zahl">';
      } else if (fl.type !== 'boolean' && (fl.custom || !opts.length)) {
        html += '<input class="cv-input" type="text" data-own="1" placeholder="' + (opts.length ? 'Eigene Antwort' : esc(fl.placeholder || 'Antwort')) + '"' +
          (!opts.length && typeof fl.default === 'string' ? ' value="' + esc(fl.default) + '"' : '') + '>';
      }
      html += '</div>';
    });
    html += '<div class="cv-row"><button type="button" class="cv-btn cv-primary" data-a="send">Antworten</button><button type="button" class="cv-btn" data-a="skip">Überspringen</button></div>';
    card.innerHTML = html;
    var boxes = card.querySelectorAll('.cv-field');
    function value(n) {
      var fl = fields[n], box = boxes[n], own = box.querySelector('[data-own]'), multi = fieldMulti(fl);
      if (fl.type === 'external') return undefined;
      var picked = Array.prototype.filter.call(box.querySelectorAll('input[name="f' + n + '"]'), function (x) { return x.checked; }).map(function (x) { return x.value; });
      if (fl.type === 'number' || fl.type === 'integer') {
        if (!own || own.value.trim() === '') return undefined;
        var num = Number(own.value);
        return isFinite(num) ? (fl.type === 'integer' ? Math.round(num) : num) : undefined;
      }
      if (fl.type === 'boolean') return picked.length ? picked[0] === 'true' : undefined;
      if (own && own.value.trim()) picked = multi ? picked.concat([own.value.trim()]) : [own.value.trim()];
      if (!picked.length) return undefined;
      return multi ? picked : picked[0];
    }
    function shownNow(n) {
      return (fields[n].when || []).every(function (w) {
        var at = -1;
        fields.forEach(function (x, i) { if (x.key === w.key) at = i; });
        var v = at >= 0 && at !== n ? value(at) : undefined;
        var same = Array.isArray(v) ? v.map(String).indexOf(String(w.value)) >= 0 : String(v) === String(w.value);
        return w.op === 'neq' ? !same : same;
      });
    }
    function conditions() { fields.forEach(function (fl, n) { boxes[n].style.display = shownNow(n) ? '' : 'none'; }); }
    card.onchange = conditions; card.oninput = conditions;
    conditions();
    card.onclick = function (ev) {
      var b = ev.target.closest('button[data-a]');
      if (!b) return;
      if (b.getAttribute('data-a') === 'skip') {
        lock(card, true);
        call('DELETE', sp('/form/' + encodeURIComponent(f.id))).then(loadAsks).catch(function (e) { lock(card, false); banner(e.message); });
        return;
      }
      var answer = {}, missing = false;
      fields.forEach(function (fl, n) {
        if (fl.type === 'external' || !shownNow(n)) return;
        var v = value(n);
        // a field counts as needed unless the form says otherwise (the question tool says nothing)
        if (v === undefined || (Array.isArray(v) && !v.length && fl.required !== false)) { if (fl.required !== false) missing = true; return; }
        answer[fl.key] = v;
      });
      if (missing) { banner('Bitte jede Frage beantworten'); return; }
      banner('');
      lock(card, true);
      call('POST', sp('/form/' + encodeURIComponent(f.id) + '/reply'), { answer: answer }).then(loadAsks).catch(function (e) { lock(card, false); banner(e.message); });
    };
  }
  function lock(box, on) { Array.prototype.forEach.call(box.querySelectorAll('button, input'), function (x) { x.disabled = on; }); }

  // ---- questions of the content check (the plugin's inhalte.js) ---------------------------------
  // The request of the chat waits until the user answers: a risky task (»Ausführen« / »Nicht
  // ausführen«) or read content with instructions to the assistant (»Verwenden« / »Nicht verwenden«).
  // Asked from the plugin over opencode's RPC (fragen, antworten) in the chat's folder; taking the
  // questions tells the plugin that somebody sees them. Several of one turn: one card, a choice each,
  // then »Übernehmen«. Escape on the card: the safe side for every one (nothing used, nothing done).
  var RPC = '/api/rpc/opencode4brain/';
  function rpc(method, input, dir) {
    var where = dir ? '?location%5Bdirectory%5D=' + encodeURIComponent(dir) : '';
    return call('POST', RPC + method + where, { input: input }).then(function (r) { return (r && r.output) || {}; })
      .catch(function (e) { if (dir) return rpc(method, input, ''); throw e; });
  }
  // Answered questions (id → true): a poll still under way does not bring the card back.
  var frageDone = {};
  // The question must not depend on the one event (mac-test, Beta 239: the card came 40–90 s late –
  // the chat's folder was still loading when the view asked, »fragen« → 400, and nothing asked
  // again): while the chat works, and in the first 30 s after it opened, ask twice a second. A
  // question holds the request, so the chat works for as long as one is open.
  var FRAGE_POLL_MS = 500, FRAGE_OPEN_MS = 30000, fragePoll = null;
  function pollFragen() {
    if (fragePoll) return;
    fragePoll = setInterval(function () {
      if (!S) return;
      if (!S.busy && Date.now() - (S.opened || 0) > FRAGE_OPEN_MS) return;
      if (S.frageBusy) return;
      S.frageBusy = true;
      var s0 = S;
      loadFragen(S.dir, function () { s0.frageBusy = false; });
    }, FRAGE_POLL_MS);
  }
  function loadFragen(dir, done) {
    if (!S) return;
    var gen = S.gen, id = S.id;
    rpc('fragen', { sessionID: id }, dir || S.dir).then(function (out) {
      if (done) done();
      if (!S || gen !== S.gen) return;
      (Array.isArray(out.fragen) ? out.fragen : []).forEach(function (f) { frageCard(f, dir || S.dir); });
    }).catch(function () { if (done) done(); /* an older plugin, or the chat's folder still loading: asked again */ });
  }
  var FRAGE_LABELS = { auftrag: ['Ausführen', 'Nicht ausführen'], inhalt: ['Verwenden', 'Nicht verwenden'], bild: ['Senden', 'Nicht senden'] };
  function frageCard(f, dir) {
    if (!f || !f.id || frageDone[f.id] || document.querySelector('.cv-card[data-frage="' + cssq(f.id) + '"]')) return;
    var items = Array.isArray(f.items) ? f.items : [];
    if (!items.length) return;
    var one = items.length === 1, chosen = {};
    var card = document.createElement('div');
    card.className = 'cv-card cv-frage';
    card.setAttribute('data-frage', f.id);
    card.setAttribute('role', 'group');
    card.setAttribute('aria-label', 'Rückfrage zur Sicherheit');
    var html = '<h4>' + (one ? (items[0].art === 'auftrag' ? 'Vor dem Ausführen' : items[0].art === 'bild' ? 'Bevor das Bild gesendet wird' : 'Bevor der Assistent das verwendet') : 'Bevor es weitergeht') + '</h4>';
    items.forEach(function (it) {
      var labels = FRAGE_LABELS[it.art] || FRAGE_LABELS.inhalt;
      var explain = Array.isArray(it.erklaerung) ? it.erklaerung.slice(0, 3) : [];
      html += '<div class="cv-frage-item" data-i="' + esc(it.id) + '"><div class="cv-why">' + esc(it.frage || '') + '</div>' +
        explain.map(function (t) { return '<div class="cv-explain">' + esc(String(t)) + '</div>'; }).join('') +
        (it.quelle ? '<div class="cv-what">Quelle: ' + esc(it.quelle) + '</div>' : '') +
        // a picture: its small preview instead of »Mehr zeigen« (nothing was found in it)
        (it.art === 'bild' ? (/^data:image\/(png|jpeg|gif|webp);base64,/.test(it.vorschau || '') ? '<img class="cv-frage-bild" alt="Vorschau" src="' + esc(it.vorschau) + '">' : '') :
        '<button type="button" class="cv-link" data-more="' + esc(it.id) + '" aria-expanded="false">Mehr zeigen</button>' +
        '<div class="cv-fund" data-more-box="' + esc(it.id) + '" hidden></div>') +
        '<div class="cv-row"><button type="button" class="cv-btn' + (one && it.art === 'auftrag' ? ' cv-primary' : '') + '" data-i="' + esc(it.id) + '" data-a="ja"' + (one ? '' : ' aria-pressed="false"') + '>' + labels[0] + '</button>' +
        // a picture leaves unmasked, a content was not checked or looks like a trap: the safe answer is the
        // marked one (win-test, Beta 295 and 296); the user's own task is what the user wants
        '<button type="button" class="cv-btn' + (one && it.art !== 'auftrag' ? ' cv-primary' : '') + '" data-i="' + esc(it.id) + '" data-a="nein"' + (one ? '' : ' aria-pressed="false"') + '>' + labels[1] + '</button></div></div>';
    });
    if (!one) html += '<div class="cv-row cv-frage-end"><button type="button" class="cv-btn cv-primary" data-a="send" disabled>Übernehmen</button></div>';
    card.innerHTML = html;
    function send(answers) {
      lock(card, true);
      frageDone[f.id] = true;
      rpc('antworten', { id: f.id, answers: answers }, dir).then(function (out) {
        card.remove();
        if (out && out.ok === false) banner('Diese Rückfrage ist nicht mehr offen.');
      }).catch(function (e) { lock(card, false); banner(e.message); });
    }
    function safe() {
      var all = {};
      items.forEach(function (it) { all[it.id] = 'nein'; });
      send(all);
    }
    card._no = safe;
    // »Mehr zeigen«: only now the plugin asks the router where it stands (the question came at once)
    function more(btn) {
      var i = btn.getAttribute('data-more'), box = card.querySelector('[data-more-box="' + cssq(i) + '"]');
      var it = items.filter(function (x) { return x.id === i; })[0] || {};
      if (btn.getAttribute('aria-expanded') === 'true') { box.hidden = true; btn.setAttribute('aria-expanded', 'false'); btn.textContent = 'Mehr zeigen'; return; }
      btn.setAttribute('aria-expanded', 'true'); btn.textContent = 'Weniger zeigen'; box.hidden = false;
      if (box.getAttribute('data-loaded')) return;
      box.innerHTML = '<div class="cv-what" role="status">Wird gesucht …</div>';
      rpc('fundstellen', { id: f.id, item: i }, dir).then(function (out) {
        box.setAttribute('data-loaded', '1');
        if (!out || out.ok === false) { box.innerHTML = '<div class="cv-what">Diese Rückfrage ist nicht mehr offen.</div>'; return; }
        var where = it.art === 'auftrag' ? 'deinem Auftrag' : (it.quelle || 'diesem Inhalt');
        var quotes = Array.isArray(out.fundstellen) ? out.fundstellen.slice(0, 3) : [];
        var html = quotes.length ? '<div class="cv-what">Gefunden in ' + esc(where) + ':</div>' +
            quotes.map(function (q) { return '<blockquote class="cv-quote">' + esc(String(q)) + '</blockquote>'; }).join('')
          : '<div class="cv-what">' + (out.fehler ? 'Die Fundstellen konnten gerade nicht gesucht werden.' : 'Keine einzelne Stelle gefunden.') + '</div>';
        var whole = (Array.isArray(out.ganz) ? out.ganz : []).map(function (s) {
          return s && s.mark ? '<mark>' + esc(String(s.text || '')) + '</mark>' : esc(String((s && s.text) || ''));
        }).join('');
        if (whole) html += '<details class="cv-whole"><summary>Ganzen geprüften Text ansehen</summary><pre>' + whole + '</pre></details>';
        box.innerHTML = html;
      }).catch(function () { box.innerHTML = '<div class="cv-what">Die Fundstellen konnten gerade nicht gesucht werden.</div>'; });
    }
    card.onclick = function (ev) {
      var m = ev.target.closest('button[data-more]');
      if (m) { more(m); return; }
      var b = ev.target.closest('button[data-a]');
      if (!b || b.disabled) return;
      var a = b.getAttribute('data-a');
      if (a === 'send') { send(chosen); return; }
      var i = b.getAttribute('data-i'), answer = {};
      if (one) { answer[i] = a; send(answer); return; }
      chosen[i] = a;
      Array.prototype.forEach.call(card.querySelectorAll('button[data-i="' + cssq(i) + '"]'), function (x) {
        x.setAttribute('aria-pressed', x.getAttribute('data-a') === a ? 'true' : 'false');
      });
      card.querySelector('button[data-a="send"]').disabled = items.some(function (it) { return !chosen[it.id]; });
    };
    card.onkeydown = function (ev) { if (ev.key === 'Escape') { ev.preventDefault(); safe(); } };
    // the request waits for it: always in sight
    $('cv-tail').insertBefore(card, $('cv-tail').firstChild);
    toBottom();
    // Enter on the fresh card: the safe answer, also for the first of several, except for the user's own task
    var first = items[0].art !== 'auftrag' ? card.querySelector('button[data-a="nein"]') : card.querySelector('button[data-a]');
    if (first) try { first.focus({ preventScroll: true }); } catch (e) { first.focus(); }
  }

  // ---- views in place of their block (brain-ansicht; board_inline.go) ---------------------------
  var BV_WAIT = 60000, bvLibP = null;
  function bvLib() {
    if (window.drawBoard) return Promise.resolve();
    if (bvLibP) return bvLibP;
    bvLibP = new Promise(function (resolve, reject) {
      var css = document.createElement('link'); css.rel = 'stylesheet'; css.href = '/__brain/board.css'; document.head.appendChild(css);
      var js = document.createElement('script'); js.src = '/__brain/board.js';
      js.onload = function () { if (window.drawBoard) resolve(); else reject(new Error('none')); };
      js.onerror = function () { bvLibP = null; js.remove(); reject(new Error('none')); };
      document.head.appendChild(js);
    });
    return bvLibP;
  }
  function views(root) {
    Array.prototype.forEach.call(root.querySelectorAll('.cv-bv[data-closed="1"]:not([data-done])'), function (box) {
      box.setAttribute('data-done', '1');
      box.innerHTML = '<div class="cv-bv-wait">Wird geladen …</div>';
      bvAsk(box, box.getAttribute('data-text') || '', Date.now(), S.id);
    });
  }
  function bvAsk(box, text, since, session) {
    call('POST', '/__brain/board', { session: session, text: text }).catch(function () { return { state: 'wait' }; }).then(function (res) {
      if (!box.isConnected) return;
      if (res.state === 'ok' && res.board) { bvDraw(box, res, session); return; }
      if (res.state === 'fixing') {
        box.innerHTML = '<div class="cv-bv-wait">Wird korrigiert …</div>';
        box.setAttribute('data-bad', '1');
        bvTidy();
        setTimeout(function () { bvAsk(box, text, Date.now(), session); }, 1500);
        return;
      }
      // its corrected version has taken its place
      if (res.state === 'wait' && box.getAttribute('data-bad')) { box.hidden = true; return; }
      if (res.state === 'invalid') {
        box.innerHTML = '<div class="cv-bv-bad">Kann nicht angezeigt werden</div>';
        box.setAttribute('data-bad', '1');
        bvTidy();
        post({ brain: 'board-inline', session: session, message: res.message, index: res.index });
        return;
      }
      if (res.state === 'off' || Date.now() - since > BV_WAIT) { bvAsBlock(box, text); return; }
      setTimeout(function () { bvAsk(box, text, since, session); }, 700);
    });
  }
  // A failed attempt goes once a later view of the same round stands (Bank feedback 24.12.2026: »Kann
  // nicht angezeigt werden« stayed above the corrected view): one with its title, or the only other view there is.
  function bvTitle(box) { var m = /"title"\s*:\s*"((?:[^"\\]|\\.)*)"/.exec(box.getAttribute('data-text') || ''); return m ? m[1] : ''; }
  function bvTidy() {
    var good = [];   // the titles of the views that stand, from the end of the round up
    Array.prototype.slice.call(document.querySelectorAll('.cv-user, .cv-bv')).reverse().forEach(function (e) {
      if (!e.classList.contains('cv-bv')) good = [];
      else if (e.getAttribute('data-sig')) good.push(bvTitle(e));
      else if (e.getAttribute('data-bad')) {
        var t = bvTitle(e);
        e.hidden = good.length === 1 || good.some(function (g) { return !t || g === t; });
      }
    });
  }
  function bvAsBlock(box, text) {
    box.outerHTML = md.render('```\n' + text + '\n```');
  }
  function bvDraw(box, res, session) {
    bvLib().then(function () {
      if (!box.isConnected) return;
      box.className = 'cv-bv brain-bv';
      box.setAttribute('data-sig', res.message + '#' + res.index);
      var host = document.createElement('div');
      box.replaceChildren(host);
      var st = {}, form = res.form || {};
      if (form.values && typeof form.values === 'object') st.values = form.values;
      st.onAsk = function (text) { post({ brain: 'board-ask', session: session, text: String(text || '') }); };
      st.onOpen = function (doc) { post({ brain: 'board-open', session: session, doc: String(doc || '') }); };
      st.onSubmit = function (button, values) {
        post({ type: 'brain-board-submit', session: session, message: res.message, index: res.index, button: button, values: values });
        bvLock(box, true);
      };
      window.drawBoard(host, res.board, {}, st);
      bvTidy();
      if (form.state === 'sent' || form.state === 'sending') bvLock(box, true);
      post({ brain: 'board-inline', session: session, message: res.message, index: res.index });
    }).catch(function () { bvAsBlock(box, ''); });
  }
  function bvLock(box, on) { box.classList.toggle('cv-bv-sent', on); lock(box, on); }

  // ---- links: to the system (the window opens no windows of its own) ----------------------------
  function localFile(path) {
    var p = String(path || '').replace(/#L\d+(-L\d+)?$/, '').replace(/\\/g, '/');
    var drive = /^([A-Za-z]:)(\/.*)$/.exec(p);
    if (!drive && p.charAt(0) !== '/') return null;
    var rest = drive ? drive[2] : p;
    var enc = rest.split('/').map(function (part) { return encodeURIComponent(part); }).join('/');
    return drive ? 'file:///' + drive[1] + enc : 'file://' + enc;
  }
  function linkOut(href) {
    href = String(href || '').trim();
    if (!href || href.charAt(0) === '#') return null;
    if (/^[A-Za-z]:[\\/]/.test(href) || href.charAt(0) === '/' || href.charAt(0) === '~') {
      if (href.charAt(0) === '~') return null;
      return localFile(href);
    }
    if (/^[a-z][a-z0-9+.-]*:/i.test(href)) {
      if (/^(javascript|data|blob|about|vbscript):/i.test(href)) return null;
      return href;
    }
    // a path inside the chat's folder
    if (S && S.dir) return localFile(S.dir.replace(/[\\/]+$/, '') + '/' + href.replace(/^\.\//, ''));
    return null;
  }
  document.addEventListener('click', function (ev) {
    var act = ev.target.closest && ev.target.closest('.cv-bel-act');
    if (act && S) {
      var amid = act.getAttribute('data-msg'), sid = S.id;
      if (act.getAttribute('data-bel-act') === 'pruefen') {
        belege[sid] = belege[sid] || {};
        belege[sid][amid] = { running: true };
        belAsked[sid + ' ' + amid] = true;
        belRedraw(sid, amid);
        rpc('belegeNachholen', { sessionID: sid, messageID: amid }, S.dir).then(function (r) {
          // done: its entry comes with the window's next »belege« (possibly under the round's last
          // answer); nothing to check in it – the buttons again, and a word why (mac/win-test, Beta 269)
          // the plugin's »aus« may have taken the running state already (mac/win-test, Beta 271: the
          // buttons went and no word came) – nothing checked and no entry for it: say so
          var cur = belege[sid] && belege[sid][amid];
          if (!r || !r.geprueft) { if (!cur || cur.running) { (belege[sid] = belege[sid] || {})[amid] = { nichts: true }; } }
          else if (cur && cur.running) delete belege[sid][amid];
          belRedraw(sid, amid);
        }).catch(function () {
          if (belege[sid] && belege[sid][amid] && belege[sid][amid].running) { delete belege[sid][amid]; belRedraw(sid, amid); }
          banner('Die Belege konnten nicht geprüft werden.');
        });
      } else {
        belAsked[sid + ' ' + amid] = true;
        post({ brain: 'belege-gruendlich', session: sid, message: amid, umfang: belText(S.msgs[amid]).length });
      }
      return;
    }
    var mark = ev.target.closest && ev.target.closest('.cv-bel-mark');
    if (mark && S) {
      post({ brain: 'belege-open', session: S.id, message: mark.getAttribute('data-msg') });
      return;
    }
    // a link first, also inside an underlined sentence: it opens its file (mac-test, Beta 291: »Belege« opened)
    var a = ev.target.closest && ev.target.closest('a');
    if (a) {
      ev.preventDefault();
      var out = linkOut(a.getAttribute('data-href') || a.getAttribute('href'));
      if (out) post({ brain: 'link', url: out });
      return;
    }
    // an underlined sentence: the popover at that claim (a selection being made is left alone)
    var under = ev.target.closest && ev.target.closest('.cv-bel-u');
    // not one with a source named: it carries no mark, a click on plain text opened a window over the answer (Beta 320)
    if (under && under.getAttribute('data-status') !== 'zitiert' && S && !(window.getSelection && String(window.getSelection()).length)) {
      belTipHide(false);
      post({ brain: 'belege-open', session: S.id, message: under.getAttribute('data-msg'), claim: Number(under.getAttribute('data-n')) });
      return;
    }
    var copy = ev.target.closest && ev.target.closest('.cv-copy');
    if (copy) {
      var code = copy.closest('.cv-code').querySelector('code').textContent;
      copyText(code).then(function () { copy.textContent = 'Kopiert'; setTimeout(function () { copy.textContent = 'Kopieren'; }, 1500); });
    }
  });
  function copyText(t) {
    if (navigator.clipboard && navigator.clipboard.writeText) return navigator.clipboard.writeText(t).catch(function () { return fallbackCopy(t); });
    return Promise.resolve(fallbackCopy(t));
  }
  function fallbackCopy(t) {
    var ta = document.createElement('textarea'); ta.value = t; ta.style.position = 'fixed'; ta.style.opacity = '0';
    document.body.appendChild(ta); ta.select();
    try { document.execCommand('copy'); } catch (e) { /* nothing */ }
    ta.remove();
  }

  // ---- scrolling and far-away messages ----------------------------------------------------------
  var scroller = $('cv-scroll');
  // stuck: the view follows the end (the newest) until the user scrolls away from it; heights that
  // settle later (messages drawn for the first time) keep it there
  // up: the reader's last move was upwards. Then only the reader (down, End, the arrow, a message
  // sent) follows the end again – not a scroll event of an earlier write to the end that comes late:
  // the Mac's window scrolls beside the page, and one notch up in a running answer was thrown back
  // (mac-test, Beta 298).
  // pressed: the mouse button or a finger is down (the scroll bar, a marked text pulled up)
  var stuck = true, lastTop = 0, lastHeight = 0, up = false, pressed = false;
  function nearBottom() { return stuck; }
  // The place is written only when it really is another one: writing it, even the same, ends a
  // movement under way (Home, Page Up, the wheel) – a message drawn again on the way stopped the
  // reader there (mac-test, Beta 297).
  function placeAt(top) { if (Math.abs(scroller.scrollTop - top) > 0.5) scroller.scrollTop = top; seen(); }
  function seen() { lastTop = scroller.scrollTop; lastHeight = scroller.scrollHeight; }
  function toBottom() { stuck = true; up = false; scroller.scrollTop = scroller.scrollHeight; seen(); }
  scroller.addEventListener('scroll', function () {
    var left = scroller.scrollHeight - scroller.scrollTop - scroller.clientHeight, atEnd = left < 80;
    // Up lets go of the end, by however little: a trackpad and Windows' smooth wheel move a pixel or
    // two at a time, and the next redraw threw the reader back (24.12.2026). Down, close to the end:
    // follow it again. (A chat that got shorter is at its very end, not moved by the user.)
    // Up without the reader's hand and with another height: the chat got shorter and grew again before
    // this event (a view takes the place of its text) – its end is still what is read (mac-test, Beta 300).
    var own = stuck && !up && !pressed && scroller.scrollHeight !== lastHeight;
    if (scroller.scrollTop < lastTop && left > 1) { if (own) { toBottom(); atEnd = true; } else stuck = false; }
    else if (up) { /* let go: see above */ }
    else if (left <= 1 || (atEnd && scroller.scrollTop > lastTop)) stuck = true;
    seen();
    $('cv-down').classList.toggle('on', !atEnd);
    keep();
  }, { passive: true });
  // up with the wheel or the trackpad lets go of the end at once, also within the last 80 pixels:
  // a height that settled meanwhile pulled the view back down
  function letGo() { if (scroller.scrollHeight > scroller.clientHeight) { stuck = false; up = true; } }
  scroller.addEventListener('wheel', function (ev) {
    var own = ev.target.closest && ev.target.closest('.cv-think-body');
    if (ev.deltaY > 0) up = false;
    else if (ev.deltaY < 0 && !(own && own.scrollTop > 0)) letGo();   // a long thought scrolls by itself
  }, { passive: true });
  scroller.addEventListener('pointerdown', function () { up = false; pressed = true; }, { passive: true });
  scroller.addEventListener('mousedown', function () { pressed = true; }, { passive: true });
  ['pointerup', 'pointercancel', 'mouseup', 'blur'].forEach(function (n) { window.addEventListener(n, function () { pressed = false; }, { passive: true }); });
  // let go outside the window or on the scroll bar no »up« comes: the next move without a button tells
  window.addEventListener('pointermove', function (ev) { if (!ev.buttons) pressed = false; }, { passive: true });
  // a finger on the screen: pulled down it goes up in the chat
  var finger = null;
  scroller.addEventListener('touchstart', function (ev) { finger = ev.touches[0] ? ev.touches[0].clientY : null; }, { passive: true });
  scroller.addEventListener('touchmove', function (ev) {
    var y = ev.touches[0] ? ev.touches[0].clientY : null;
    if (y !== null && finger !== null && y !== finger) { if (y > finger) letGo(); else up = false; }
    finger = y;
  }, { passive: true });
  // What is read stays where it is while something above it changes its height (a view that loads, a
  // message drawn again). Chrome and Edge do that themselves; the Mac's window does not.
  var ownAnchor = !(window.CSS && CSS.supports && CSS.supports('overflow-anchor', 'auto')), held = null;
  function keep() {
    if (!ownAnchor || stuck) { held = null; return; }
    var top = scroller.getBoundingClientRect().top, list = $('cv-list').children, lo = 0, hi = list.length - 1;
    while (lo < hi) { var mid = (lo + hi) >> 1; if (list[mid].getBoundingClientRect().bottom > top) hi = mid; else lo = mid + 1; }
    var el = list[lo];
    if (!el) { held = null; return; }
    // inside a tall message: the part of it at the upper edge
    for (var depth = 0; depth < 3; depth++) {
      var r = el.getBoundingClientRect(), inner = null;
      if (r.top >= top) break;
      for (var i = 0; i < el.children.length; i++) { var c = el.children[i].getBoundingClientRect(); if (c.height && c.bottom > top) { inner = el.children[i]; break; } }
      if (!inner) break;
      el = inner;
    }
    held = { el: el, top: el.getBoundingClientRect().top, at: scroller.scrollTop };
  }
  if ('ResizeObserver' in window) new ResizeObserver(function () {
    if (stuck) { scroller.scrollTop = scroller.scrollHeight; seen(); return; }
    if (!held) return;
    if (held.el.isConnected) {
      // the way the reader has gone since does not count: taken back, a movement under way stopped
      var moved = held.el.getBoundingClientRect().top - held.top + scroller.scrollTop - held.at;
      if (Math.abs(moved) > 0.5) { scroller.scrollTop += moved; seen(); }
    }
    keep();
  }).observe($('cv-col'));
  // Home and End: there at once. The browser's own way through a long chat is moved aside by what
  // loads on it (a view above the text: Chrome ended 1,600 pixels before the start).
  document.addEventListener('keydown', function (ev) {
    var t = ev.target;
    if (ev.defaultPrevented || t !== document.body && !(t.closest && t.closest('#cv-scroll')) || t.closest('input, textarea, select, [contenteditable]')) return;
    if (ev.key === 'PageUp' || ev.key === 'ArrowUp' || (ev.key === ' ' && ev.shiftKey && !t.closest('button, summary, a'))) letGo();
    else if (ev.key === 'PageDown' || ev.key === 'ArrowDown' || ev.key === ' ') up = false;
    if ((ev.key !== 'Home' && ev.key !== 'End') || ev.ctrlKey || ev.metaKey || ev.altKey || ev.shiftKey) return;
    ev.preventDefault();
    if (ev.key === 'End') toBottom(); else { letGo(); placeAt(0); }
  });
  // bound for the end: a chat that grows on the way is followed there
  $('cv-down').onclick = function () { stuck = true; up = false; scroller.scrollTo({ top: scroller.scrollHeight, behavior: 'smooth' }); };

  var away = 'IntersectionObserver' in window ? new IntersectionObserver(function (entries) {
    entries.forEach(function (en) {
      var el = en.target, id = el.getAttribute('data-id'), m = S && S.msgs[id];
      if (!m) return;
      if (!en.isIntersecting && !el.hasAttribute('data-away') && !m._streaming && !el.querySelector('.cv-card, details[open], .brain-bv')) {
        var h = el.offsetHeight;
        if (h > 0) { el.style.height = h + 'px'; el.textContent = ''; el.setAttribute('data-away', '1'); }
      } else if (en.isIntersecting && el.hasAttribute('data-away')) {
        fill(el, m);
      }
    });
  }, { root: scroller, rootMargin: '2500px 0px' }) : null;
  function watch(el) { if (away) away.observe(el); }

  // older messages when scrolled up to the top
  var older = 'IntersectionObserver' in window ? new IntersectionObserver(function (entries) {
    if (entries.some(function (e) { return e.isIntersecting; })) loadOlder();
  }, { root: scroller, rootMargin: '600px 0px 0px 0px' }) : null;
  if (older) older.observe($('cv-more'));
  function loadOlder() {
    if (!S || !S.cursor || S.loadingOlder) return;
    S.loadingOlder = true;
    $('cv-more').textContent = 'Ältere Nachrichten werden geladen …';
    var gen = S.gen;
    call('GET', sp('/message?limit=60&cursor=' + encodeURIComponent(S.cursor))).then(function (r) {
      if (gen !== S.gen) return;
      var before = scroller.scrollHeight, top = scroller.scrollTop;
      S.cursor = r.cursor && r.cursor.next || null;
      var fresh = (r.data || []).filter(function (m) { return m && !S.msgs[m.id]; });
      merge(fresh, false);
      var list = $('cv-list'), first = list.firstChild, frag = document.createDocumentFragment();
      fresh.slice().sort(function (a, b) { return a.id < b.id ? -1 : 1; }).forEach(function (m) { if (shown(m)) frag.appendChild(msgEl(m)); });
      list.insertBefore(frag, first);
      scroller.scrollTop = top + (scroller.scrollHeight - before);
      $('cv-more').textContent = '';
      S.loadingOlder = false;
      closeEarlierThinking();
    }).catch(function () { S.loadingOlder = false; $('cv-more').textContent = ''; });
  }

  // ---- the input -----------------------------------------------------------------------------
  var input = $('cv-input'), files = [];
  function grow() { input.style.height = 'auto'; input.style.height = Math.min(input.scrollHeight, window.innerHeight * 0.4) + 'px'; sendState(); }
  input.addEventListener('input', grow);
  input.addEventListener('keydown', function (ev) {
    if (ev.key === 'Enter' && !ev.shiftKey && !ev.isComposing) { ev.preventDefault(); send(); }
    if (ev.key === 'Escape' && S && S.busy) { ev.preventDefault(); stop(); }
  });
  $('cv-box').addEventListener('submit', function (ev) { ev.preventDefault(); if (S && S.busy && !input.value.trim() && !files.length) stop(); else send(); });
  var STOP = '<svg width="12" height="12" viewBox="0 0 12 12"><rect x="1" y="1" width="10" height="10" rx="2" fill="currentColor"/></svg>';
  var SEND = $('cv-send').innerHTML;
  function sendState() {
    var b = $('cv-send'), stopNow = S && S.busy && !input.value.trim() && !files.length;
    b.innerHTML = stopNow ? STOP : SEND;
    b.classList.toggle('stop', !!stopNow);
    b.title = stopNow ? 'Anhalten' : 'Senden';
    b.setAttribute('aria-label', b.title);
    b.disabled = !stopNow && !input.value.trim() && !files.length;
  }
  // skillOn: the window switches the skill on for this chat (app.js »skill-on«); at most 4 s
  var skillWait = null;
  function skillOn(skill) {
    return new Promise(function (resolve) {
      var t = setTimeout(function () { skillWait = null; resolve(); }, 4000);
      skillWait = function () { clearTimeout(t); skillWait = null; resolve(); };
      post({ brain: 'skill-on', session: S.id, skill: skill });
    });
  }
  var CV_COMMANDS = /^\/(tiefenrecherche|gremium)(?:\s+([\s\S]*))?$/i;
  function send() {
    var text = input.value.trim();
    if (!S || (!text && !files.length)) return;
    var body = { text: text };
    if (files.length) body.files = files.map(function (f) { return { uri: f.uri, name: f.name }; });
    var keep = { text: input.value, files: files };
    input.value = ''; files = []; drawChips(); grow();
    // »/tiefenrecherche …« and »/gremium …« start the plugin's command (src/tiefe.js), as in the terminal
    var cmd = !body.files && text.match(CV_COMMANDS);
    var go = cmd ? skillOn(cmd[1].toLowerCase()).then(function () {
      return call('POST', sp('/command'), { name: cmd[1].toLowerCase(), text: (cmd[2] || '').trim() });
    }).then(function (r) { S.stick = true; toBottom(); return r; }) : sendPrompt(body);
    go.catch(function (e) {
      input.value = keep.text; files = keep.files; drawChips(); grow();
      failed(e);
    });
  }
  // a message of the user into the chat: what the input box sends, and »Korrigieren lassen« of the
  // window's Belege popover (the same way, so the same protection applies). → Promise
  function sendPrompt(body) {
    var text = body.text;
    S.stick = true;
    return call('POST', sp('/prompt'), body).then(function (r) {
      var m = r.data || r;
      if (m && m.id && !S.msgs[m.id]) {
        S.msgs[m.id] = { id: m.id, type: 'user', text: (m.payload && m.payload.text) || text, files: body.files, time: { created: Date.now() } };
        S.order.push(m.id); S.order.sort();
        place(S.msgs[m.id]);
      }
      toBottom();
      return m;
    });
  }
  function failed(e) {
    // the chat was deleted meanwhile (cleanup after the retention period, another window): no
    // English »Session not found«, the window goes to the start page (Beta 249, both VMs)
    if (/session not found/i.test(String(e && e.message))) {
      banner('Dieser Chat ist nicht mehr da – er wurde gelöscht.');
      post({ brain: 'gone', session: S && S.id });
      return;
    }
    banner(e.message);
  }
  // Stopping also answers an open question with »no«: the request waited for it, the card stayed and the
  // chat went on »arbeitet …« (win-test, Beta 296).
  function stop() {
    if (!S) return;
    call('POST', sp('/interrupt'), {}).catch(function (e) { banner(e.message); }).then(function () {
      Array.prototype.forEach.call(document.querySelectorAll('.cv-frage'), function (c) { if (c._no) c._no(); });
    });
  }

  // attachments: kept in the message (data: addresses), up to 20 MB each
  $('cv-attach').onclick = function () { $('cv-file').click(); };
  $('cv-file').onchange = function () { addFiles($('cv-file').files); $('cv-file').value = ''; };
  var box = $('cv-box');
  box.addEventListener('dragover', function (ev) { ev.preventDefault(); box.classList.add('cv-drop'); });
  box.addEventListener('dragleave', function () { box.classList.remove('cv-drop'); });
  box.addEventListener('drop', function (ev) { ev.preventDefault(); box.classList.remove('cv-drop'); addFiles(ev.dataTransfer.files); });
  input.addEventListener('paste', function (ev) { if (ev.clipboardData && ev.clipboardData.files.length) { ev.preventDefault(); addFiles(ev.clipboardData.files); } });
  function addFiles(list) {
    Array.prototype.forEach.call(list || [], function (f) {
      if (f.size > 20 * 1024 * 1024) { banner(f.name + ': zu groß (höchstens 20 MB)'); return; }
      var r = new FileReader();
      r.onload = function () { files.push({ name: f.name, uri: String(r.result) }); drawChips(); sendState(); };
      r.readAsDataURL(f);
    });
  }
  function drawChips() {
    $('cv-chips').innerHTML = files.map(function (f, i) {
      return '<span class="cv-chip">' + (isPicture(f.uri) ? '<img class="cv-chip-img" src="' + esc(f.uri) + '" alt="">' : '') + esc(f.name) + '<button type="button" data-i="' + i + '" aria-label="Entfernen">×</button></span>';
    }).join('');
  }
  $('cv-chips').onclick = function (ev) {
    var b = ev.target.closest('button[data-i]');
    if (b) { files.splice(Number(b.getAttribute('data-i')), 1); drawChips(); sendState(); }
  };

  // ---- model and agent, in the manifest's order ------------------------------------------------
  function rank(m) { var i = ORDER.indexOf(m.providerID + ':' + m.id); return i < 0 ? ORDER.length : i; }
  function loadChoices() {
    return Promise.all([
      models && models.length ? models : call('GET', '/api/model').then(function (r) { return arr(r); }).catch(function () { return []; }),
      agents && agents.length ? agents : call('GET', '/api/agent').then(function (r) { return arr(r); }).catch(function () { return []; }),
      defaultModel && defaultModel.id ? defaultModel : call('GET', '/api/config').then(function (r) {
        var layers = arr(r), def = null;
        layers.forEach(function (l) { var mm = l && l.info && l.info.model; if (mm && (mm.model || mm.id)) def = { providerID: mm.providerID, id: mm.model || mm.id }; });
        return def || {};
      }).catch(function () { return {}; })
    ]).then(function (r) {
      models = r[0].filter(function (m) { return m && m.id && m.status !== 'disabled' && m.status !== 'deprecated'; })
        .sort(function (a, b) { return (rank(a) - rank(b)) || String(a.name || a.id).localeCompare(String(b.name || b.id)); });
      agents = r[1].filter(function (a) { return a && (a.mode === 'primary' || a.mode === 'all' || !a.mode) && !a.hidden; });
      defaultModel = r[2];
    });
  }
  function currentModel() {
    if (S && S.model) return S.model;
    for (var i = S ? S.order.length - 1 : -1; i >= 0; i--) {
      var m = S.msgs[S.order[i]];
      if (m.type === 'model-switched' && (m.model || m.payload)) return m.model || m.payload.model || m.payload;
      if (m.type === 'assistant' && m.model) return m.model;
    }
    return defaultModel || {};
  }
  function currentAgent() {
    if (S && S.agent) return S.agent;
    for (var i = S ? S.order.length - 1 : -1; i >= 0; i--) {
      var m = S.msgs[S.order[i]];
      if (m.type === 'agent-selected' && (m.agent || m.payload)) return m.agent || (m.payload && m.payload.agent);
      if (m.type === 'assistant' && m.agent) return m.agent;
    }
    var first = (agents || [])[0];
    return first ? (first.name || first.id) : '';
  }
  function modelName(mm) {
    var hit = (models || []).filter(function (x) { return x.id === mm.id && (!mm.providerID || x.providerID === mm.providerID); })[0];
    return hit ? (hit.name || hit.id) : (mm.id || 'Modell');
  }
  // The model's variants (opencode: how much it thinks – low, medium, high …), in words.
  var VARIANT_WORDS = { none: 'Denken aus', minimal: 'Denken: kaum', low: 'Denken: wenig', medium: 'Denken: mittel',
    high: 'Denken: viel', xhigh: 'Denken: sehr viel', max: 'Denken: maximal' };
  function variantsOf(mm) {
    var hit = (models || []).filter(function (x) { return x.id === mm.id && (!mm.providerID || x.providerID === mm.providerID); })[0];
    var v = hit && hit.variants;
    var keys = Array.isArray(v) ? v.map(function (x) { return typeof x === 'string' ? x : x && (x.id || x.name); }) : v && typeof v === 'object' ? Object.keys(v) : [];
    var order = Object.keys(VARIANT_WORDS);
    return keys.filter(function (k) { return k && k !== 'default'; }).sort(function (a, b) { return order.indexOf(a) - order.indexOf(b); });
  }
  // opencode names the plain setting »default« once a message has gone out with it (win-test, Beta 196)
  function variantKey(v) { return v && v !== 'default' ? v : ''; }
  // in the menu only the level (»Standard«, »wenig« …), the button keeps »Denken: …« (operator, 2026-12-18)
  function variantShort(v) { var w = variantWord(v).replace(/^Denken:? /, ''); return w.charAt(0).toUpperCase() + w.slice(1); }
  function variantWord(v) { v = variantKey(v); return v ? (VARIANT_WORDS[v] || 'Denken: ' + v) : 'Denken: Standard'; }
  // What a model is good for and what a level of thinking does, in prose (operator, 2026-12-27). By the
  // display name without its version; a model without a text shows its name only. No text says where a
  // model comes from (only »lokal«) or names another one: the acceptance finds the rows by their names.
  var MODEL_NOTES = {
    canto: { note: 'Arbeitet lokal statt in der Cloud und kostet nichts. Für kurze Texte und einfache Aufgaben.' },
    lyric: { note: 'Sehr günstig. Für alltägliche Fragen und Entwürfe. Streut manchmal fremdsprachige Wörter ein.' },
    elegy: { note: 'Günstig. Für Texte und Zusammenfassungen, auch aus langen Unterlagen.' },
    ballad: { note: 'Günstig. Für alltägliche Texte und Fragen.' },
    rhapsody: { note: 'Vielseitig und zuverlässig, vom kurzen Entwurf bis zur Auswertung mehrerer Unterlagen.' },
    epos: { note: 'Für besonders schwierige Aufgaben, wenn das Ergebnis sonst nicht reicht.', warn: 'Deutlich teurer' },
    saga: { note: 'Für anspruchsvolle Texte und Aufgaben.', warn: 'Deutlich teurer' }
  };
  var VARIANT_NOTES = {
    '': 'Die übliche Einstellung, passt für die meisten Aufgaben.',
    none: 'Antwortet sofort, ohne nachzudenken. Für kurze Fragen und einfache Umformulierungen.',
    low: 'Denkt kurz nach. Für alltägliche Aufgaben, wenn es schnell gehen soll.',
    medium: 'Denkt länger nach. Für Aufgaben mit mehreren Schritten.',
    high: 'Denkt gründlich nach, dauert aber länger und kostet mehr. Für knifflige Fragen, Berechnungen und Vergleiche.'
  };
  function modelNote(mm) { return MODEL_NOTES[String(mm.name || mm.id).toLowerCase().replace(/[\s-]+[\d.]+$/, '')] || {}; }
  function drawVariant() {
    var mm = currentModel(), list = variantsOf(mm), b = $('cv-variant');
    b.style.display = list.length ? '' : 'none';
    b.textContent = variantWord(mm.variant);
  }
  function chooserLabels() {
    loadChoices().then(function () {
      drawVariant();
      $('cv-model').textContent = modelName(currentModel());
      var a = currentAgent();
      $('cv-agent').textContent = a || '';
      $('cv-agent').style.display = (agents || []).length > 1 ? '' : 'none';
    });
  }
  // items: { label, note, tag, warn, on, act }; tag/warn: a word beside the name; note: prose on top of the
  // menu for the row under the mouse or the keyboard, else for the chosen one
  function menu(anchor, items) {
    closeMenu();
    var part = function (to, cls, text) { var e = document.createElement('span'); e.className = cls; e.textContent = text; to.appendChild(e); return e; };
    var m = document.createElement('div');
    m.className = 'cv-menu';
    m.id = 'cv-menu';
    var notes = items.some(function (it) { return it.note; }) ? part(m, 'cv-menu-about', '') : null;
    var chosen = items.filter(function (it) { return it.on; })[0] || {};
    var about = function (it) { if (notes) notes.textContent = it.note || ''; };
    if (notes) m.className += ' cv-menu-notes';
    items.forEach(function (it) {
      var b = document.createElement('button');
      b.type = 'button';
      var top = part(b, 'cv-menu-top', '');
      part(top, 'cv-menu-name', it.label);
      if (it.tag) part(top, 'cv-menu-tag', it.tag);
      if (it.warn) part(top, 'cv-menu-tag warn', it.warn);
      if (it.note) b.setAttribute('aria-description', it.note);
      b.onmouseenter = b.onfocus = function () { about(it); };
      if (it.on) { b.className = 'on'; b.setAttribute('aria-current', 'true'); }
      b.onclick = function () { closeMenu(); it.act(); };
      m.appendChild(b);
    });
    document.body.appendChild(m);
    // as high as the longest text, so that no row moves under the mouse
    if (notes) {
      notes.style.minHeight = Math.max.apply(null, items.map(function (it) { about(it); return notes.offsetHeight; })) + 'px';
      about(chosen);
      m.onmouseleave = function () { about(chosen); };
    }
    var r = anchor.getBoundingClientRect();
    m.style.left = Math.max(8, Math.min(r.left, window.innerWidth - m.offsetWidth - 8)) + 'px';
    m.style.top = Math.max(8, r.top - m.offsetHeight - 6) + 'px';
    var on = m.querySelector('.on'); if (on) on.focus(); else if (m.querySelector('button')) m.querySelector('button').focus();
    m.addEventListener('keydown', function (ev) {
      var list = Array.prototype.slice.call(m.querySelectorAll('button')), i = list.indexOf(document.activeElement);
      if (ev.key === 'ArrowDown') { ev.preventDefault(); list[(i + 1) % list.length].focus(); }
      if (ev.key === 'ArrowUp') { ev.preventDefault(); list[(i - 1 + list.length) % list.length].focus(); }
      if (ev.key === 'Escape') { closeMenu(); input.focus(); }
    });
  }
  function closeMenu() { var m = $('cv-menu'); if (m) m.remove(); }
  document.addEventListener('mousedown', function (ev) { var m = $('cv-menu'); if (m && !m.contains(ev.target) && !ev.target.closest('.cv-pick')) closeMenu(); });
  $('cv-model').onclick = function () {
    if ($('cv-menu')) { closeMenu(); return; }
    loadChoices().then(function () {
      var cur = currentModel();
      menu($('cv-model'), models.map(function (mm) {
        var about = modelNote(mm), std = defaultModel || {};
        return { label: mm.name || mm.id, note: about.note, warn: about.warn,
          tag: mm.id === std.id && (!std.providerID || mm.providerID === std.providerID) ? 'Empfohlen' : '',
          on: mm.id === cur.id && (!cur.providerID || mm.providerID === cur.providerID), act: function () {
          S.model = { id: mm.id, providerID: mm.providerID };
          $('cv-model').textContent = mm.name || mm.id;
          drawVariant();
          // the title bar counts the context against the new model's limit at once (not after the next answer)
          call('POST', sp('/model'), { model: { id: mm.id, providerID: mm.providerID } }).then(function () { usage({ model: true }); }).catch(function (e) { banner(e.message); });
          input.focus();
        } };
      }));
    });
  };
  $('cv-variant').onclick = function () {
    if ($('cv-menu')) { closeMenu(); return; }
    loadChoices().then(function () {
      var cur = currentModel();
      menu($('cv-variant'), [''].concat(variantsOf(cur)).map(function (v) {
        return { label: variantShort(v), note: VARIANT_NOTES[v], tag: v ? '' : 'Empfohlen', on: variantKey(cur.variant) === v, act: function () {
          var model = { id: cur.id, providerID: cur.providerID };
          if (v) model.variant = v;
          S.model = model;
          drawVariant();
          call('POST', sp('/model'), { model: model }).catch(function (e) { banner(e.message); });
          input.focus();
        } };
      }));
    });
  };
  $('cv-agent').onclick = function () {
    if ($('cv-menu')) { closeMenu(); return; }
    loadChoices().then(function () {
      var cur = currentAgent();
      menu($('cv-agent'), agents.map(function (a) {
        var name = a.name || a.id;
        return { label: name, on: name === cur, act: function () {
          S.agent = name;
          $('cv-agent').textContent = name;
          call('POST', sp('/agent'), { agent: name }).catch(function (e) { banner(e.message); });
          input.focus();
        } };
      }));
    });
  };

  // ---- the app's window ------------------------------------------------------------------------
  function applyScheme(p) {
    var dark = p === 'dark' || (p !== 'light' && window.matchMedia && matchMedia('(prefers-color-scheme: dark)').matches);
    document.documentElement.setAttribute('data-scheme', dark ? 'dark' : 'light');
    if (window.brainFiles) window.brainFiles.scheme();
  }
  // the theme (themes.css): as the window has it
  function applyLook(t) {
    if (!/^[a-z0-9-]{1,40}$/.test(String(t || '')) || document.documentElement.getAttribute('data-theme') === t) return;
    document.documentElement.setAttribute('data-theme', t);
    redrawHello();
  }
  // the keys shown on the send button in themes with a key cap: »⌘↵« on a Mac, »Strg ↵« else (chatview.css)
  if (/Mac/.test(navigator.platform || navigator.userAgent || '')) document.documentElement.setAttribute('data-os', 'mac');
  if (window.matchMedia) {
    var q = matchMedia('(prefers-color-scheme: dark)');
    if (q.addEventListener) q.addEventListener('change', function () { applyScheme(CONF.scheme); });
  }
  window.addEventListener('message', function (ev) {
    if (ev.origin !== PARENT || !ev.data) return;
    var d = ev.data;
    if (d.brain === 'open' && d.session) { openSession(String(d.session)); if (d.focus) input.focus(); }
    else if (d.brain === 'settings' && S && d.session === S.id) {
      // the chat took over a project's settings: folder and model anew, what is typed stays
      var at = S.gen;
      call('GET', sp('')).then(function (r) {
        var info = r && (r.data || r);
        if (at !== S.gen || !info) return;
        S.dir = (info.location && info.location.directory) || info.directory || S.dir;
        ownModel(info);
        chooserLabels();
        usage({ model: true });
      }).catch(function () { /* the labels follow with the next answer */ });
    }
    else if (d.brain === 'skill-on-done') { if (skillWait) skillWait(); }
    else if (d.brain === 'scheme' && /^(system|light|dark|auto)$/.test(d.scheme)) { CONF.scheme = d.scheme === 'system' ? 'auto' : d.scheme; applyScheme(CONF.scheme); if (d.theme) applyLook(d.theme); }
    else if (d.brain === 'hello' && typeof d.name === 'string') {
      // the first name for the greeting (hello.go), when the window learns it after the page
      if (d.name !== (CONF.name || '')) { CONF.name = d.name; redrawHello(); }
    } else if (d.brain === 'thinking') {
      thinking = d.show ? (d.current ? 'current' : 'show') : 'hide';
      userOpen = {};
      userGroup = {};
      groupsSoon();
      Array.prototype.forEach.call(document.querySelectorAll('.cv-think'), function (el) {
        var p = partOf(el.getAttribute('data-k'));
        el.open = thinking === 'show' || (thinking === 'current' && !!(p && p._live));
      });
    } else if (d.brain === 'blocked' && d.session && typeof d.text === 'string') {
      var sid = String(d.session), at = Number(d.at) || 0, had = blocked[sid];
      if (!had || had.at <= at) { blocked[sid] = { text: d.text, at: at }; refreshNotes(sid); }
    } else if (d.brain === 'belege' && d.session) {
      belTake(d);
    } else if (d.brain === 'belege-detail' && S && d.session === S.id && typeof d.message === 'string') {
      // »Gründlich prüfen« from the window's popover: the command starts the agent »Prüfer« in a
      // child session of this chat (src/belege.js)
      var mid = d.message;
      call('POST', sp('/command'), { name: 'belege-pruefer', text: 'Prüfauftrag ' + mid }).catch(function (e) {
        post({ brain: 'belege-detail-failed', session: d.session, message: mid });
        banner('Die gründliche Prüfung konnte nicht starten: ' + e.message);
      });
    } else if (d.brain === 'belege-korrigieren' && S && d.session === S.id && typeof d.text === 'string' && d.text.trim()) {
      // »Korrigieren lassen« from the window's popover: a message of the user into this chat
      var fixFor = String(d.message || ''), fixSess = d.session;
      sendPrompt({ text: d.text }).catch(function (e) {
        post({ brain: 'belege-korrigieren-failed', session: fixSess, message: fixFor });
        failed(e);
      });
    } else if (d.brain === 'belege-alle' && S && d.session === S.id && typeof d.message === 'string') {
      // »Alle prüfen« from the window's popover: the plugin checks the rest of the answer (method »belege«)
      var said = d.message, sess = d.session;
      rpc('belege', { sessionID: sess, messageID: said }, S.dir).then(function (out) {
        if (!out || out.ok !== true) post({ brain: 'belege-alle-failed', session: sess, message: said });
      }).catch(function () { post({ brain: 'belege-alle-failed', session: sess, message: said }); });
    } else if (d.brain === 'belege-nachholen' && S && d.session === S.id) {
      // »In diesem Chat prüfen« switched on: the plugin checks the last answer kept unchecked
      // (method »belegeNachholen«); nothing kept – nothing to do, the popover says nothing
      rpc('belegeNachholen', { sessionID: d.session }, S.dir).catch(function () {});
    } else if (d.brain === 'belege-show' && S && d.session === S.id && typeof d.message === 'string') {
      if (typeof d.claim === 'number') belShowClaim(d.message, d.claim); else belShow(d.message);
    } else if (d.brain === 'board-unlock') {
      Array.prototype.forEach.call(document.querySelectorAll('.cv-bv[data-sig="' + cssq(d.message + '#' + d.index) + '"]'), function (b) { bvLock(b, false); });
    }
  });

  if (window.brainFiles) window.brainFiles.setup({ md: function (t) { return md.render(t); },
    open: function (path) { var out = localFile(path); if (out) post({ brain: 'link', url: out }); } });

  // ---- start ---------------------------------------------------------------------------------
  var first = new URLSearchParams(location.search).get('session');
  listen();
  pollFragen();
  if (first) openSession(first);
  post({ brain: 'ready' });
  // a click here closes a menu of the window (it does not see clicks in this frame)
  document.addEventListener('mousedown', function () { post({ brain: 'pointer' }); }, true);
  setTimeout(function () { input.focus(); }, 0);
  // for measurements and tests: what is drawn (no content)
  window.brainChatStats = function () {
    return { messages: S ? S.order.length : 0, drawn: document.querySelectorAll('.cv-msg:not([data-away])').length, away: document.querySelectorAll('.cv-msg[data-away]').length, nodes: document.getElementsByTagName('*').length };
  };
})();
