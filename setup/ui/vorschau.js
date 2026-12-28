/* Brain-Agent: previews of the files a chat made, below the answer that names them (chat_vorschau.go;
   operator, 2026-12-23). The view hands over each finished answer; its links to files are looked up on
   the device, and those the chat made itself get a card: a small picture, the first lines or rows.
   A click shows the file large, in the chat; »Öffnen« hands it to the system. The same picture as SVG
   and PNG is one card. Pictures stand large in the answer where it puts them (»![…](path)«); one or two
   it only names stand below it, more are cards (operator, 2026-12-24). Pictures from the
   web are never loaded: only files of this chat. Nothing of this goes to the model. */
(function () {
  'use strict';
  var SHOWN = 4;                 // cards before »Weitere anzeigen«
  var LARGE = 2;                 // so many pictures only named stand large, more are cards
  var PLACED = 8;                // so many stand where the answer puts them
  var sizes = {};                // path + size → [width, height]: a redrawn answer keeps its height
  var ORDER = ['html', 'htm', 'png', 'webp', 'jpg', 'jpeg', 'gif', 'svg', 'pdf', 'docx', 'pptx', 'xlsx', 'xlsm', 'csv', 'tsv', 'md', 'txt', 'mp4', 'webm', 'mov', 'mp3', 'm4a', 'wav', 'ogg'];
  var WORDS = { seite: 'Interaktive Seite', bild: 'Bild', pdf: 'PDF', tabelle: 'Tabelle', text: 'Dokument', ton: 'Ton', video: 'Video' };
  var asked = {};                // session + paths → Promise of the files
  var content = {};              // session + path + size + page → Promise of the content
  var unfolded = {};             // message id → all cards shown
  var env = null;                // {md, open(path), folder(path)} of the chat view

  function el(tag, cls, text) { var e = document.createElement(tag); if (cls) e.className = cls; if (text) e.textContent = text; return e; }
  function ext(name) { return (/\.([a-z0-9]+)$/i.exec(name) || ['', ''])[1].toLowerCase(); }
  function stem(path) { return path.replace(/\.[a-z0-9]+$/i, '').toLowerCase(); }
  function query(o) { return Object.keys(o).map(function (k) { return k + '=' + encodeURIComponent(o[k]); }).join('&'); }
  function rawUrl(session, f) { return '/__brain/datei?' + query({ session: session, path: f.path, v: f.groesse }); }
  // a page of its own: light or dark as the window
  function pageUrl(session, f) {
    var s = document.documentElement.getAttribute('data-scheme');
    return rawUrl(session, f) + (s === 'dark' ? '&hell=0' : s === 'light' ? '&hell=1' : '');
  }
  function size(n) { return n < 1000 ? n + ' Byte' : n < 1e6 ? Math.round(n / 1000) + ' KB' : (n / 1e6).toFixed(1).replace('.', ',') + ' MB'; }

  function pathOf(href, toFile) {
    var url = toFile(href), m = url && /^file:\/\/(\/.*)$/.exec(url), p;
    if (!m) return '';
    try { p = decodeURIComponent(m[1]); } catch (e) { return ''; }
    return /^\/[A-Za-z]:\//.test(p) ? p.slice(1) : p;
  }
  // the files an answer names: its links, and paths written as code
  function pathsOf(box, toFile) {
    var out = [];
    var take = function (href) {
      var p = pathOf(href, toFile);
      if (ORDER.indexOf(ext(p)) >= 0 && out.indexOf(p) < 0) out.push(p);
    };
    Array.prototype.forEach.call(box.querySelectorAll('.cv-text a, .cv-text code'), function (n) {
      if (n.tagName === 'A') return take(n.getAttribute('data-href') || n.getAttribute('href'));
      var t = n.textContent.trim();
      if (!n.closest('pre') && t.length < 400 && !/[\n*?<>|"]/.test(t) && /\.[a-z0-9]{2,5}$/i.test(t)) take(t);
    });
    return out.slice(0, 40);
  }

  // [[first, others …]]: one card per picture, whatever formats it lies in
  function grouped(files) {
    var by = {}, list = [];
    files.forEach(function (f) {
      var k = stem(f.path);
      if (by[k]) by[k].push(f); else list.push(by[k] = [f]);
    });
    list.forEach(function (g) { g.sort(function (a, b) { return ORDER.indexOf(ext(a.name)) - ORDER.indexOf(ext(b.name)); }); });
    return list;
  }

  function load(session, f, page) {
    var k = [session, f.path, f.groesse, page || 1, f.zitat || '', f.suche ? 1 : 0].join('|');
    if (!content[k]) content[k] = fetch('/__brain/dateiinhalt?' + query(f.quelle ? { session: session, path: f.path, seite: page || 0, quelle: 1, zitat: f.zitat || '', suche: f.suche ? 1 : 0 } : { session: session, path: f.path, seite: page || 1 }), { credentials: 'same-origin' })
      .then(function (r) { if (!r.ok) throw new Error('HTTP ' + r.status); return r.json(); })
      .catch(function () { delete content[k]; return { fehler: 'Keine Vorschau möglich.' }; });
    return content[k];
  }

  function table(sheet, rows, cols) {
    var t = el('table'), list = (sheet.zeilen || []).slice(0, rows);
    list.forEach(function (r, i) {
      var tr = el('tr');
      r.slice(0, cols).forEach(function (c) {
        var cell = el(i ? 'td' : 'th', /^-?[\d.]+(,\d+)?( ?[%€])?$/.test(c) ? 'vs-num' : '', c);
        tr.appendChild(cell);
      });
      t.appendChild(tr);
    });
    return t;
  }
  function textInto(box, c) {
    if (c.einfach) { box.appendChild(el('pre', 'vs-plain', c.text || '')); return; }
    var d = el('div', 'vs-md');
    d.innerHTML = env.md(c.text || '');
    box.appendChild(d);
  }

  // the small view on a card
  function small(session, f, box) {
    if (f.art === 'bild') {
      var img = el('img'); img.alt = ''; img.loading = 'lazy'; img.src = rawUrl(session, f);
      img.onerror = function () { img.remove(); box.classList.add('vs-none'); };
      box.appendChild(img);
      return;
    }
    if (f.art === 'seite') {     // as it looks; its scripts run only when it is opened large
      var fr = el('iframe', 'vs-mini'); fr.setAttribute('sandbox', ''); fr.tabIndex = -1; fr.setAttribute('aria-hidden', 'true'); fr.loading = 'lazy'; fr.src = pageUrl(session, f);
      box.appendChild(fr);
      return;
    }
    if (f.art === 'ton' || f.art === 'video') {
      var play = el(f.art === 'ton' ? 'audio' : 'video'); play.controls = true; play.preload = 'metadata'; play.src = rawUrl(session, f);
      box.classList.add('vs-play');
      box.appendChild(play);
      return;
    }
    box.classList.add('vs-load');
    load(session, f, 1).then(function (c) {
      box.classList.remove('vs-load');
      if (c.png) { var i = el('img'); i.alt = ''; i.src = 'data:image/png;base64,' + c.png; box.appendChild(i); box.classList.add('vs-page'); }
      else if (c.blaetter && c.blaetter.length) box.appendChild(table(c.blaetter[0], 7, 5));
      else if (c.text) textInto(box, { einfach: c.einfach, text: c.text.slice(0, 700) });
      else box.classList.add('vs-none');
    });
  }

  function card(session, group) {
    var f = group[0], c = el('div', 'vs-card');
    var plays = f.art === 'ton' || f.art === 'video';
    var view = el(plays ? 'div' : 'button', 'vs-view');
    if (!plays) { view.type = 'button'; view.setAttribute('aria-label', f.name + ' groß ansehen'); view.onclick = function () { large(session, group, view); }; }
    small(session, f, view);
    var foot = el('div', 'vs-foot'), name = el('div', 'vs-name', f.name);
    name.title = f.name;
    foot.appendChild(name);
    var row = el('div', 'vs-row');
    var kind = el('span', 'vs-kind', WORDS[f.art]); kind.title = size(f.groesse); row.appendChild(kind);
    openers(group, row);
    foot.appendChild(row);
    c.appendChild(view); c.appendChild(foot);
    return c;
  }

  // a picture in the answer: as wide as the text, a click shows it large
  function picture(session, group, most) {
    var f = group[0], c = el('span', 'vs-pic'), view = el('button', 'vs-pic-view'), k = f.path + '|' + f.groesse;
    view.type = 'button'; view.setAttribute('aria-label', f.name + ' groß ansehen');
    view.onclick = function () { large(session, group, view); };
    var img = el('img'); img.alt = f.name;
    var fit = function (s) { img.style.width = Math.round(s[0] * Math.min(1, most / s[1])) + 'px'; img.style.aspectRatio = s[0] + ' / ' + s[1]; };
    if (sizes[k]) fit(sizes[k]);
    img.onload = function () { if (img.naturalWidth && img.naturalHeight) fit(sizes[k] = [img.naturalWidth, img.naturalHeight]); };
    img.onerror = function () { c.replaceWith(card(session, group)); };
    img.src = rawUrl(session, f);
    view.appendChild(img); c.appendChild(view);
    var row = el('span', 'vs-row'), name = el('span', 'vs-kind', f.name); name.title = f.name + ', ' + size(f.groesse);
    row.appendChild(name); openers(group, row); c.appendChild(row);
    return c;
  }
  function openers(group, row) {
    group.forEach(function (g) {
      var b = el('button', 'vs-open', group.length > 1 ? ext(g.name).toUpperCase() : 'Öffnen');
      b.type = 'button'; b.title = g.name + ' öffnen';
      b.onclick = function () { env.open(g.path); };
      row.appendChild(b);
    });
  }

  // ---- large, over the chat ----------------------------------------------------------------------
  var shut = null;
  function large(session, group, from) {
    if (shut) shut();
    var f = group[0], over = el('div', 'vs-over'), box = el('div', 'vs-box');
    box.setAttribute('role', 'dialog'); box.setAttribute('aria-modal', 'true'); box.setAttribute('aria-label', f.name);
    var head = el('div', 'vs-head');
    var title = el('b', 'vs-title', f.name);
    var tools = el('div', 'vs-tools');
    var button = function (label, act, cls) { var b = el('button', 'cv-btn' + (cls ? ' ' + cls : ''), label); b.type = 'button'; b.onclick = act; return b; };
    group.forEach(function (g) { tools.appendChild(button(group.length > 1 ? ext(g.name).toUpperCase() + ' öffnen' : 'Öffnen', function () { env.open(g.path); })); });
    tools.appendChild(button('Ordner zeigen', function () { env.open(f.path.replace(/\/[^/]*$/, '')); }));
    var x = button('×', function () { shut(); }, 'vs-x'); x.setAttribute('aria-label', 'Schließen');
    tools.appendChild(x);
    head.appendChild(title); head.appendChild(tools);
    var body = el('div', 'vs-body'); body.tabIndex = 0;
    box.appendChild(head); box.appendChild(body); over.appendChild(box);
    var key = function (ev) {
      if (ev.key === 'Escape') { ev.stopPropagation(); shut(); return; }
      if (ev.key !== 'Tab') return;
      var all = box.querySelectorAll('button:not(:disabled), [tabindex="0"]'), a = document.activeElement;
      if (ev.shiftKey && a === all[0]) { ev.preventDefault(); all[all.length - 1].focus(); }
      else if (!ev.shiftKey && a === all[all.length - 1]) { ev.preventDefault(); all[0].focus(); }
    };
    shut = function () { document.removeEventListener('keydown', key, true); over.remove(); shut = null; if (from && from.isConnected) from.focus(); };
    over.onclick = function (ev) { if (ev.target === over) shut(); };
    document.addEventListener('keydown', key, true);
    document.body.appendChild(over);
    x.focus();
    if (f.art === 'bild') { var img = el('img', 'vs-big'); img.alt = f.name; img.src = rawUrl(session, f); body.appendChild(img); return; }
    if (f.art === 'seite') {
      var fr = el('iframe', 'vs-seite'); fr.setAttribute('sandbox', 'allow-scripts'); fr.title = f.name; fr.src = pageUrl(session, f);
      body.classList.add('vs-frame'); body.appendChild(fr);
      return;
    }
    var page = f.quelle ? f.seite || 0 : 1;
    var told = false;
    var draw = function () {
      body.textContent = ''; body.classList.add('vs-load');
      var now = page;
      load(session, f, now).then(function (c) {
        if (!over.isConnected || now !== page) return;
        body.classList.remove('vs-load');
        if (c.fehler) { body.appendChild(el('p', 'vs-hint', c.fehler + ' Mit »Öffnen« siehst du die Datei im passenden Programm.')); return; }
        // a source: the page its quote is on, or the one asked for
        if (f.quelle && c.seite) now = page = c.seite;
        if (f.quelle && f.zitat && f.suche && c.png && !c.gefunden && !told) { told = true; body.appendChild(el('p', 'vs-hint', 'Die Stelle lässt sich hier nicht markieren.')); }
        if (c.png) {
          var i = el('img', 'vs-big'); i.alt = f.name + ', Seite ' + now; i.src = 'data:image/png;base64,' + c.png; body.appendChild(i);
          if (c.seiten > 1) {
            var nav = el('div', 'vs-nav');
            var back = button('Zurück', function () { page--; f.suche = false; draw(); }), on = button('Weiter', function () { page++; f.suche = false; draw(); });
            back.disabled = now <= 1; on.disabled = now >= c.seiten;
            nav.appendChild(back); nav.appendChild(el('span', '', 'Seite ' + now + ' von ' + c.seiten)); nav.appendChild(on);
            body.appendChild(nav);
          }
        } else if (c.blaetter) {
          if (c.ohneWerte) body.appendChild(el('p', 'vs-hint', 'ƒ steht für eine Formel. Ihr Ergebnis siehst du, wenn du die Datei in Excel öffnest.'));
          sheets(body, c.blaetter, f.zitat);
        }
        else { textInto(body, c); if (f.zitat) { var hit = mark(body, f.zitat); if (hit) setTimeout(function () { hit.scrollIntoView({ block: 'center' }); }, 0); else body.insertBefore(el('p', 'vs-hint', 'Die Stelle lässt sich hier nicht markieren.'), body.firstChild); } if (c.mehr) body.appendChild(el('p', 'vs-hint', 'Die Datei geht weiter. Mit »Öffnen« siehst du sie ganz.')); }
      });
    };
    draw();
  }
  // mark: the words of a quote in what is shown, marked; the first mark or null. Compared by letters and
  // digits, as the check does; »…« leaves words out. Rows of a table: by the cells the quote names.
  function letters(t) { return String(t || '').toLowerCase().normalize('NFKC').replace(/[^\p{L}\p{N}]+/gu, ''); }
  function mark(box, quote) {
    var nodes = [], flat = '', at = [], walk = document.createTreeWalker(box, NodeFilter.SHOW_TEXT, null), first = null;
    for (var n = walk.nextNode(); n; n = walk.nextNode()) {
      nodes.push(n);
      for (var i = 0; i < n.nodeValue.length; i++) { var k = letters(n.nodeValue.charAt(i)); for (var j = 0; j < k.length; j++) { flat += k.charAt(j); at.push([n, i]); } }
    }
    var from = 0, spans = [];
    String(quote || '').split(/\[?(?:…|\.{3})\]?/).forEach(function (p) {
      var key = letters(p), hit = key.length > 2 ? flat.indexOf(key, from) : -1;
      if (hit < 0) return;
      from = hit + key.length;
      spans.push([at[hit], at[from - 1]]);
    });
    spans.reverse().forEach(function (s) {
      var a = nodes.indexOf(s[0][0]), b = nodes.indexOf(s[1][0]);
      for (var q = b; q >= a; q--) {
        var node = nodes[q], lo = q === a ? s[0][1] : 0, hi = q === b ? s[1][1] + 1 : node.nodeValue.length;
        if (!node.nodeValue.slice(lo, hi).trim()) continue;
        if (hi < node.nodeValue.length) node.splitText(hi);
        var mid = lo ? node.splitText(lo) : node, m = el('mark', 'vs-mark');
        mid.parentNode.insertBefore(m, mid); m.appendChild(mid);
        first = m;
      }
    });
    return first;
  }
  // markRow: the row of a sheet that holds the figures and words of the quote
  function markRow(box, quote) {
    var want = String(quote || '').toLowerCase().split(/[^\p{L}\p{N}.,%]+/u).map(function (w) { return w.replace(/[.,]+$/, '').replace(/\.(?=\d{3})/g, ''); }).filter(function (w) { return w.length > 1; });
    var best = null, most = 0;
    Array.prototype.forEach.call(box.querySelectorAll('tr'), function (tr) {
      var t = ' ' + Array.prototype.map.call(tr.cells, function (c) { return c.textContent.toLowerCase().replace(/\.(?=\d{3})/g, ''); }).join(' ') + ' ';
      var n = want.filter(function (w) { return t.indexOf(' ' + w) >= 0; }).length;
      if (n > most) { most = n; best = tr; }
    });
    if (!best || most < Math.max(1, want.length * 0.4)) return null;
    best.classList.add('vs-mark');
    return best;
  }
  function sheets(body, list, quote) {
    var tabs = el('div', 'vs-tabs'), hold = el('div', 'vs-hold');
    var show = function (n) {
      hold.textContent = '';
      Array.prototype.forEach.call(tabs.children, function (b, i) { b.setAttribute('aria-pressed', String(i === n)); });
      if (!(list[n].zeilen || []).length) { hold.appendChild(el('p', 'vs-hint', 'Dieses Blatt ist leer.')); return; }
      hold.appendChild(table(list[n], 60, 20));
      if (quote) { var row = markRow(hold, quote); if (row) setTimeout(function () { row.scrollIntoView({ block: 'center' }); }, 0); }
      if (list[n].mehr) hold.appendChild(el('p', 'vs-hint', 'Hier stehen die ersten Zeilen. Mit »Öffnen« siehst du alle.'));
    };
    if (list.length > 1) { list.forEach(function (s, i) { var b = el('button', 'vs-tab', s.name); b.type = 'button'; b.onclick = function () { show(i); }; tabs.appendChild(b); }); body.appendChild(tabs); }
    body.appendChild(hold);
    if (list.length) show(0); else hold.appendChild(el('p', 'vs-hint', 'Die Tabelle ist leer.'));
  }

  // source: a file the chat read, large, at the words an answer quotes (a click on a citation). Only
  // files the check noted as read are shown here; any other opens in its own program.
  function source(session, path, at, from) {
    var name = path.split(/[\\/]/).pop(), f = { path: path, name: name, groesse: 0, quelle: true, suche: true, seite: at.seite, zitat: at.zitat || '' };
    load(session, f, at.seite).then(function (c) {
      if (c.fehler) { env.open(path); return; }
      f.art = c.art;
      large(session, [f], from);
    });
  }

  // attach: the cards below a finished answer. A redrawn answer gets the same cards again at once.
  function attach(box, session, id, toFile) {
    var paths = pathsOf(box, toFile);
    if (!paths.length) return;
    var texts = box.querySelectorAll('.cv-text'), after = texts[texts.length - 1];
    if (!after) return;
    var hold = el('div', 'vs-files');
    after.parentNode.insertBefore(hold, after.nextSibling);
    var k = session + '\n' + id + '\n' + paths.join('\n');
    if (!asked[k]) asked[k] = fetch('/__brain/dateien', { method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ session: session, paths: paths }) })
      .then(function (r) { if (!r.ok) throw new Error('HTTP ' + r.status); return r.json(); })
      .catch(function () { delete asked[k]; return []; });
    var fill = function (files) {
      var groups = grouped(files || []);
      if (!groups.length) { hold.remove(); if (!(files || []).length) delete asked[k]; return; }
      // a picture stands where the answer puts it (its first »![…](…)«); one or two only named: large below it
      var stands = [], named = [];
      groups.forEach(function (g) {
        if (g[0].art !== 'bild') return;
        var at = Array.prototype.filter.call(box.querySelectorAll('.cv-text a.cv-pic'), function (a) {
          var p = pathOf(a.getAttribute('data-href'), toFile);
          return g.some(function (f) { return f.path === p; });
        })[0];
        if (at && stands.length < PLACED) stands.push([g, at]); else named.push(g);
      });
      if (named.length > LARGE) named = [];
      var most = stands.length + named.length > LARGE ? 320 : 480;
      stands.forEach(function (x) { x[1].replaceWith(picture(session, x[0], most)); });
      named.forEach(function (g) { hold.parentNode.insertBefore(picture(session, g, most), hold); });
      groups = groups.filter(function (g) { return named.indexOf(g) < 0 && !stands.some(function (x) { return x[0] === g; }); });
      var shown = unfolded[id] ? groups.length : Math.min(SHOWN, groups.length);
      groups.slice(0, shown).forEach(function (g) { hold.appendChild(card(session, g)); });
      if (shown < groups.length) {
        var more = el('button', 'vs-more', (groups.length - shown) + ' weitere anzeigen'); more.type = 'button';
        more.onclick = function () { unfolded[id] = true; more.remove(); groups.slice(shown).forEach(function (g) { hold.appendChild(card(session, g)); }); };
        hold.appendChild(more);
      }
    };
    if (asked[k].files) fill(asked[k].files);
    else { var p = asked[k]; p.then(function (files) { p.files = files; if (hold.isConnected) fill(files); }); }
  }

  // a chat is opened: its files are looked up anew (one deleted meanwhile kept its card, Beta 289)
  function fresh(session) {
    [asked, content].forEach(function (o) { Object.keys(o).forEach(function (k) { if (k.indexOf(session + '\n') === 0 || k.indexOf(session + '|') === 0) delete o[k]; }); });
  }
  // light or dark changed: the small pages follow (a large one keeps what was set in it)
  function scheme() {
    var dark = document.documentElement.getAttribute('data-scheme') === 'dark';
    Array.prototype.forEach.call(document.querySelectorAll('iframe.vs-mini'), function (fr) {
      var url = fr.src.replace(/&hell=[01]/, '') + (dark ? '&hell=0' : '&hell=1');
      if (fr.src !== url) fr.src = url;
    });
  }
  window.brainFiles = { scheme: scheme, attach: attach, source: source, fresh: fresh, setup: function (o) { env = o; }, close: function () { if (shut) shut(); } };
})();
