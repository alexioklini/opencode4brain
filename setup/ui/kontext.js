/* The chat's context and cost on the right of the title bar (drawChatBar in app.js): a filled pill
   for the context, the chat's cost, a ring for the budget. The logic is in kontext-core.js.

   Live without any work per request: the chat view sends each finished answer step with its tokens
   and cost ({brain:'usage'}); the window draws it at the next frame. After the answer (or a
   compaction) it asks the service once for the chat (GET chat/usage) and the router for the costs
   (GET costs), 2.5 s after the last step – in the background, nothing waits for it. */
var meter = { chats: {}, extra: 0, timer: 0, frame: 0, compacting: '', chatID: '' };

function meterChat(id) { return meter.chats[id] || (meter.chats[id] = brainMeter.chat()); }
function meterCosts() { return (state.status && state.status.costs) || null; }

// Asks the service for the chat now; drawn when it comes.
function meterLoad(id) {
  return api('GET', 'chat/usage?id=' + encodeURIComponent(id)).then(function (u) {
    brainMeter.setBase(meterChat(id), u);
    meterDraw();
  }).catch(function () { /* stays as it was */ });
}
// After an answer: the chat and the costs once more, a moment after the last step.
function meterLater(id) {
  clearTimeout(meter.timer);
  meter.timer = setTimeout(function () {
    var counted = meter.extra;
    meterLoad(id);
    api('GET', 'costs').then(function () { meter.extra = Math.max(0, meter.extra - counted); meterDraw(); }).catch(function () {});
  }, 2500);
}
function meterSoon() {
  if (meter.frame) return;
  meter.frame = (window.requestAnimationFrame || setTimeout)(function () { meter.frame = 0; meterDraw(); });
}

// From the chat view: {brain:'usage', session, step:{id,tokens,cost}} · {busy:true} · {done:true}
window.addEventListener('message', function (ev) {
  var f = state.frame, d = ev.data;
  if (!f || !f.base || ev.origin !== f.base || !d || d.brain !== 'usage' || typeof d.session !== 'string') return;
  var c = meterChat(d.session);
  if (d.busy) c.busy = true;
  if (d.step && brainMeter.addStep(c, d.step)) meter.extra += (Number(d.step.cost) || 0) / brainMeter.rateOf(meterCosts(), c.base);
  // the model was switched in the composer: the limit and prices of the new one, now
  if (d.model) meterLoad(d.session);
  if (d.done) {
    c.busy = false;
    if (meter.compacting === d.session) meter.compacting = '';
    meterLater(d.session);
  }
  if (isView('chat', d.session)) meterSoon();
});

// The area in the bar: drawn with the bar, then kept up to date in place.
function meterBar(bar, c) {
  var box = document.createElement('div');
  box.className = 'meter';
  box.id = 'chat-meter';
  bar.append(box);
  var opened = meter.chatID !== c.id, was = opened ? '' : meter.state;
  meter.chatID = c.id;
  meter.state = c.state;
  var m = meterChat(c.id);
  // a chat opened (its steps came only while it was shown), or its answer ended (opencode's own
  // interface sends no steps)
  if (opened || !m.base || (was === 'busy' && c.state !== 'busy')) meterLoad(c.id);
  if (c.state === 'busy') m.busy = true; else if (was === 'busy') m.busy = false;
  meterDraw();
}

function meterDraw() {
  var box = $('chat-meter');
  if (!box || !isView('chat', meter.chatID)) return;
  var m = meterChat(meter.chatID), ctx = brainMeter.context(m), costs = meterCosts();
  var rate = brainMeter.rateOf(costs, m.base), local = !!(m.base && m.base.local);
  var rows = brainMeter.costRows(costs, brainMeter.chatEUR(m, rate), meter.extra, rate, local), ring = brainMeter.binding(rows);
  var html = '';
  if (ctx) {
    var w = ctx.used > 0 ? Math.max(ctx.share * 100, 14) : 0;   // a small rounded end even at 1 %
    html += '<button type="button" class="meter-ctx" id="meter-ctx" data-level="' + ctx.level + '" title="' + esc(brainMeter.ctxLabel(ctx)) +
      '" aria-label="' + esc(brainMeter.ctxLabel(ctx)) + '" aria-haspopup="dialog"><span class="meter-pill"><i style="width:' + w.toFixed(1) + '%"></i></span></button>';
  }
  if (!local && m.base) html += '<button type="button" class="meter-cost" id="meter-cost" title="Kosten dieses Chats" aria-haspopup="dialog">' + esc(brainMeter.amount(rows[0].eur)) + '</button>';
  if (ring) {
    var r = 7, len = 2 * Math.PI * r, part = Math.min(1, ring.share);
    var lines = brainMeter.ringLabel(ring) + (ring.reset ? '\n' + ring.reset : '');
    html += '<button type="button" class="meter-ring" id="meter-ring" data-level="' + ring.level + '" title="' + esc(lines) + '" aria-label="' + esc(lines.replace('\n', ' – ')) +
      '" aria-haspopup="dialog"><svg viewBox="0 0 18 18" aria-hidden="true"><circle class="meter-ring-track" cx="9" cy="9" r="' + r + '"/>' +
      (part > 0 ? '<circle class="meter-ring-arc" cx="9" cy="9" r="' + r + '" stroke-dasharray="' + (len * part).toFixed(2) + ' ' + len.toFixed(2) + '"/>' : '') + '</svg></button>';
  }
  var none = !ring && !local && brainMeter.noGuide(costs, rows);
  if (none) html += '<button type="button" class="meter-ring" id="meter-ring" data-level="none" title="' + esc(none) + '" aria-label="' + esc(none) +
    '" aria-haspopup="dialog"><svg viewBox="0 0 18 18" aria-hidden="true"><circle class="meter-ring-track" cx="9" cy="9" r="7"/></svg></button>';
  if (box.innerHTML !== html) box.innerHTML = html;
  var b = $('meter-ctx');
  if (b) b.onclick = function () { meterContextPop(b); };
  [$('meter-cost'), $('meter-ring')].forEach(function (x) { if (x) x.onclick = function () { meterCostPop(x); }; });
  // an open popover follows the numbers
  var pop = $('popup');
  if (pop && pop.classList.contains('meter-pop') && pop.dataset.of !== 'belege') {
    var anchor = pop.dataset.of === 'ctx' ? $('meter-ctx') : $('meter-ring') || $('meter-cost');
    if (anchor) (pop.dataset.of === 'ctx' ? meterContextPop : meterCostPop)(anchor, true);
  }
}
// the status brought new costs (render in app.js)
function meterStatus() { if (isView('chat')) meterDraw(); }

// A popover in the place of the menus (closePopup, a click outside, Escape and the chat's
// {brain:'pointer'} close it).
function meterPop(anchor, kind, html, again) {
  var old = $('popup'), focus = old && old.contains(document.activeElement) ? document.activeElement.id : '';
  if (!again || !old) closePopup();
  var m = again && old ? old : document.createElement('div');
  m.className = 'popup meter-pop';
  m.id = 'popup';
  m.dataset.of = kind;
  m.setAttribute('role', 'dialog');
  m.setAttribute('aria-label', kind === 'ctx' ? 'Kontext' : kind === 'belege' ? 'Belege' : 'Deine Kosten');
  m.innerHTML = html;
  if (!m.isConnected) {
    document.body.appendChild(m);
    var r = anchor.getBoundingClientRect(), w = m.offsetWidth;
    m.style.left = Math.max(8, Math.min(r.right - w, window.innerWidth - w - 8)) + 'px';
    m.style.top = (r.bottom + 6) + 'px';
    m.onkeydown = function (ev) { if (ev.key === 'Escape') { ev.preventDefault(); closePopup(); anchor.focus(); } };
    var first = m.querySelector('button:not([disabled])');
    if (first) first.focus(); else { m.tabIndex = -1; m.focus(); }
  } else if (focus && $(focus)) $(focus).focus();
  return m;
}

function meterContextPop(anchor, again) {
  var m = meterChat(meter.chatID), x = brainMeter.context(m);
  if (!x) return;
  var rate = brainMeter.rateOf(meterCosts(), m.base), local = !!(m.base && m.base.local);
  var parts = [['fixed', 'Anweisungen und Werkzeuge', x.fixed], ['msgs', 'Nachrichten', x.messages],
    ['buffer', 'Puffer für automatisches Komprimieren', x.buffer], ['free', 'Freier Platz', x.free]];
  var share = function (n) { return x.limit ? n / x.limit : 0; };
  var running = meter.compacting === meter.chatID, busy = m.busy || running;
  var html = '<div class="mp-head">Kontext</div>' +
    '<div class="mp-line"><span>' + brainMeter.pct(x.share) + ' genutzt</span><span class="mp-num">' + brainMeter.tokens(x.used) + ' / ' + brainMeter.tokens(x.limit) + '</span></div>' +
    '<div class="mp-seg" data-level="' + x.level + '">' + parts.map(function (p) {
      return p[2] > 0 ? '<i class="mp-' + p[0] + '" style="width:' + (share(p[2]) * 100).toFixed(2) + '%"></i>' : '';
    }).join('') + '</div>' +
    '<div class="mp-rows" data-level="' + x.level + '">' + parts.map(function (p) {
      return '<div class="mp-row"><span class="mp-sq mp-' + p[0] + '"></span><span class="mp-name">' + esc(p[1]) + '</span>' +
        '<span class="mp-num">' + brainMeter.tokens(p[2]) + '</span><span class="mp-pct">' + brainMeter.pct(share(p[2])) + '</span></div>';
    }).join('') + '</div>' +
    '<button type="button" class="btn btn-sm mp-compact" id="meter-compact"' + (busy || !x.used ? ' disabled' : '') + '>' +
      (running ? 'Wird komprimiert …' : 'Jetzt komprimieren') + '</button>' +
    '<div class="mp-hint">Fasst ältere Nachrichten zusammen, damit wieder mehr Platz ist.</div>' +
    '<div class="mp-foot"><span>Kosten dieses Chats</span><span class="mp-num">' + (local ? 'lokal, ohne Kosten' : esc(brainMeter.amount(brainMeter.chatEUR(m, rate)))) + '</span></div>' +
    meterKinds(brainMeter.kinds(m, rate, local)) +
    (x.compacted ? '<div class="mp-foot mp-muted">Komprimiert: ' + esc(brainMeter.ago(x.compacted)) + '</div>' : '');
  var pop = meterPop(anchor, 'ctx', html, again);
  var b = pop.querySelector('#meter-compact');
  if (b) b.onclick = function () { meterCompact(meter.chatID); };
}

// The chat's tokens by kind below its cost; a model on the device: tokens only.
function meterKinds(k) {
  var cell = function (s) { return s.eur === null ? '' : '<span class="mp-num">' + esc(brainMeter.amount(s.eur)) + '</span>'; };
  var row = function (name, s, sub) {
    return '<div class="mp-kind' + (sub ? ' mp-sub' : '') + '"><span class="mp-name">' + esc(name) + '</span>' +
      '<span class="mp-num">' + brainMeter.tokens(s.tokens) + '</span>' + cell(s) + '</div>';
  };
  return '<div class="mp-kinds' + (k.input.eur === null ? ' mp-local' : '') + '">' +
    '<div class="mp-kind mp-muted"><span></span><span class="mp-num">Tokens</span>' + (k.input.eur === null ? '' : '<span class="mp-num">Kosten</span>') + '</div>' +
    row('Eingabe', k.input) + row('Denken', k.reasoning) + row('Ausgabe', k.output) +
    row('Zwischenspeicher', k.cache_read) +
    '<div class="mp-kind mp-sub"><span class="mp-name">' + brainMeter.pct(k.cacheShare) + ' der Eingabe</span></div>' +
    (k.cache_write.tokens > 0 ? row('davon neu gespeichert', k.cache_write, true) : '') + '</div>';
}

function meterCompact(id) {
  if (meter.compacting) return;
  meter.compacting = id;
  meterDraw();
  api('POST', 'chat/compact', { id: id }).catch(function (e) { meter.compacting = ''; toast(e.message); meterDraw(); });
  // the chat view says when it is done; where it cannot (opencode's own interface) once later
  setTimeout(function () { if (meter.compacting === id) { meter.compacting = ''; meterLoad(id); } }, 60000);
}

function meterCostPop(anchor, again) {
  var m = meterChat(meter.chatID), costs = meterCosts(), rate = brainMeter.rateOf(costs, m.base), local = !!(m.base && m.base.local);
  var rows = brainMeter.costRows(costs, brainMeter.chatEUR(m, rate), meter.extra, rate, local);
  var html = '<div class="mp-top"><span class="mp-muted">Deine Kosten</span><button type="button" class="mp-link" id="meter-all">Alle anzeigen →</button></div>' +
    rows.map(function (r) {
      var value = r.eur === null ? 'lokal, ohne Kosten' : brainMeter.amount(r.eur) + (r.quota ? ' von ' + brainMeter.money(r.quota) : '') +
        (r.since ? ' · seit ' + r.since.split('-').reverse().join('.').slice(0, 6) : '');
      return '<div class="mp-cost"><div class="mp-line"><span class="mp-title">' + esc(r.label) + '</span><span class="mp-num">' + esc(value) + '</span></div>' +
        (r.quota ? '<div class="mp-line mp-muted"><span>' + esc(r.reset || '') + '</span><span>' + brainMeter.pct(r.share) + '</span></div>' +
          '<div class="mp-bar" data-level="' + r.level + '"><i style="width:' + Math.min(100, r.share * 100).toFixed(1) + '%"></i></div>' : '') + '</div>';
    }).join('');
  var pop = meterPop(anchor, 'cost', html, again);
  pop.querySelector('#meter-all').onclick = function () {
    closePopup();
    go({ kind: 'settings' });
    setTimeout(function () { var c = $('costs-card'); if (c) c.scrollIntoView({ block: 'start' }); }, 50);
  };
}
