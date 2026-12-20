/* Brain-Agent title bar: the chat's context (a filled pill) and its cost (an amount and a ring of
   the budget), without the page – what kontext.js draws, and what test/kontext.test.mjs checks.

   Sources: the service's numbers of the chat (GET /api/chat/usage, chat_usage.go: tokens of the
   newest answer step, the model's limit, the router's cost of the chat) as the base; every answer
   step after it as the chat view sends it ({brain:'usage'}: the step's tokens and its cost at the
   model's prices) on top, at once; the base is asked again after the answer. The budget: »Meine
   Kosten« (GET costs, the router's budget per person) plus the steps since then. */
(function (root) {
  // The pill: blue, orange from 60 %, red from 85 % – where opencode compacts by itself (it keeps
  // 15 % free, chat_usage.go). The ring of the budget: orange from 80 %, red from 100 %.
  var CTX_WARN = 0.60, CTX_FULL = 0.85, COST_WARN = 0.80, COST_FULL = 1.00;
  // US dollars per euro where the router names no rate (the router's own default, key_budget.py)
  var USD_PER_EUR = 1.17;

  function level(share, warn, full) { return share >= full ? 'full' : share >= warn ? 'warn' : 'ok'; }
  function total(t) {
    if (!t) return 0;
    var c = t.cache || {};
    return (t.input || 0) + (t.output || 0) + (t.reasoning || 0) + (c.read || 0) + (c.write || 0);
  }

  // One chat: the base from the service and the steps after it.
  function chat() { return { base: null, steps: {}, busy: false }; }
  function setBase(c, u) {
    c.base = u || null;
    var last = (u && u.last) || '';
    Object.keys(c.steps).forEach(function (id) { if (last && id <= last) delete c.steps[id]; });
  }
  // A finished answer step: true when it is new (not in the base, not seen before).
  function addStep(c, s) {
    if (!s || !s.id || c.steps[s.id]) return false;
    if (c.base && c.base.last && s.id <= c.base.last) return false;
    c.steps[s.id] = { tokens: total(s.tokens), cost: Number(s.cost) || 0, kinds: stepKinds(s.tokens) };
    return true;
  }

  // The chat's tokens by kind (»Kontext« popover, below the chat's cost): the service's sums up to
  // the base (chat_kinds.go: every step at its model's prices) plus the steps after it at the
  // prices of the chat's model. eur: null on a model on the device. cacheShare: cache read of the
  // whole input (input + cache read + cache write).
  var KINDS = ['input', 'reasoning', 'output', 'cache_read', 'cache_write'];
  function stepKinds(t) {
    t = t || {};
    var c = t.cache || {};
    return { input: t.input || 0, reasoning: t.reasoning || 0, output: t.output || 0, cache_read: c.read || 0, cache_write: c.write || 0 };
  }
  function kinds(c, rate, local) {
    var b = c.base || {}, sums = b.kinds || {}, prices = b.prices || {}, out = {};
    KINDS.forEach(function (n) { var s = sums[n] || {}; out[n] = { tokens: s.tokens || 0, usd: s.usd || 0 }; });
    Object.keys(c.steps).forEach(function (id) {
      var s = c.steps[id].kinds;
      if (s) KINDS.forEach(function (n) { out[n].tokens += s[n]; out[n].usd += s[n] * (prices[n] || 0) / 1e6; });
    });
    KINDS.forEach(function (n) { out[n].eur = local ? null : out[n].usd / (rate || USD_PER_EUR); });
    var input = out.input.tokens + out.cache_read.tokens + out.cache_write.tokens;
    out.cacheShare = input ? out.cache_read.tokens / input : 0;
    return out;
  }
  function newestStep(c) {
    var ids = Object.keys(c.steps).filter(function (id) { return c.steps[id].tokens > 0; }).sort();
    return ids.length ? c.steps[ids[ids.length - 1]] : null;
  }

  // The context now: null without a known limit (no pill then).
  function context(c) {
    var b = c.base || {};
    var limit = b.limit || 0;
    if (!limit) return null;
    var step = newestStep(c);
    var used = step ? step.tokens : (b.used || 0);
    var fixed = Math.min(b.fixed || 0, used);
    var buffer = Math.max(0, Math.min(b.buffer || 0, limit - used));
    var share = Math.min(1, used / limit);
    return {
      used: used, limit: limit, share: share, level: level(share, CTX_WARN, CTX_FULL),
      fixed: fixed, messages: used - fixed, buffer: buffer, free: Math.max(0, limit - used - buffer),
      compacted: b.compacted || 0,
    };
  }

  function rateOf(costs, base) {
    var b = costs && costs.budget;
    return (b && b.usd_per_eur) || (base && base.usd_per_eur) || USD_PER_EUR;
  }
  // The chat's cost in euro: the router's where it answered, else the service's; plus the steps.
  function chatEUR(c, rate) {
    var b = c.base || {}, extra = 0;
    Object.keys(c.steps).forEach(function (id) { extra += c.steps[id].cost; });
    var base = b.router ? (b.router_eur || 0) : (b.cost_usd || 0) / rate;
    return base + extra / rate;
  }

  // The rows of »Deine Kosten«: this chat, then the periods of »Meine Kosten« with the guide the
  // budget gives (»Richtwert«) where there is one. extraEUR: the steps since the costs were asked.
  var PERIODS = [['today', 'Heute', 'Neu ab morgen, 00:00'], ['week', 'Diese Woche', 'Neu ab Montag, 00:00'],
    ['last_7_days', 'Letzte 7 Tage', ''], ['last_30_days', 'Letzte 30 Tage', '']];
  function costRows(costs, chatValue, extraEUR, rate, local) {
    var rows = [{ key: 'chat', label: 'Dieser Chat', eur: local ? null : chatValue }];
    var periods = costs && costs.periods, b = costs && costs.budget;
    var me = b && b.state === 'running' ? b.me : null;
    if (!periods && !me) return rows;
    PERIODS.forEach(function (p) {
      var mine = me && me[p[0]], x = periods && periods[p[0]];
      if (!mine && !x) return;
      var eur = (mine ? mine.spent_eur : (x.cost_usd || 0) / rate) + (extraEUR || 0);
      var row = { key: p[0], label: p[1], eur: eur };
      // before the first counted day the guide says nothing (Router 0.1.336: complete false)
      if (mine && mine.complete === false) row.since = mine.data_since;
      else if (mine && mine.guide_eur > 0) {
        row.quota = mine.guide_eur;
        row.share = eur / mine.guide_eur;
        row.level = level(row.share, COST_WARN, COST_FULL);
        row.reset = p[2];
      }
      rows.push(row);
    });
    return rows;
  }
  // The ring: the guide that binds most (the highest share); null without a budget.
  function binding(rows) {
    var best = null;
    rows.forEach(function (r) { if (r.quota && (!best || r.share > best.share)) best = r; });
    return best;
  }

  // With a budget but no period with a guide (a day off, or periods before the first counted day):
  // the ring stays, empty, and says why (operator 2026-12-20: »der Kreis ist weg«).
  function noGuide(costs, rows) {
    var b = costs && costs.budget;
    if (!b || b.state !== 'running' || !b.me || binding(rows)) return '';
    var today = rows.filter(function (r) { return r.key === 'today'; })[0];
    if (today && !today.since && !today.quota) return 'Heute kein Richtwert – kein Arbeitstag';
    return 'Noch kein Richtwert – zu wenige gezählte Tage';
  }

  var num = new Intl.NumberFormat('de-DE');
  var euro = new Intl.NumberFormat('de-DE', { style: 'currency', currency: 'EUR' });
  function tokens(n) { return num.format(Math.round(n || 0)); }
  function money(v) { return euro.format(v || 0); }
  // A chat's and a period's amount: a step costs a fraction of a cent (Rhapsody: 0,01–0,1 ct), so
  // below 1 € with four places – the amount moves with every step (beta 240: »0,00 €« after 6
  // steps; beta 241: »Heute« at 0,183 € did not show a step of 0,0002 €).
  var fine = new Intl.NumberFormat('de-DE', { style: 'currency', currency: 'EUR', minimumFractionDigits: 4, maximumFractionDigits: 4 });
  function amount(v) { v = v || 0; return v > 0 && v < 1 ? fine.format(v) : euro.format(v); }
  function pct(share) { return Math.round((share || 0) * 100) + ' %'; }
  function ctxLabel(x) { return 'Kontext: ' + pct(x.share) + ' (' + tokens(x.used) + ' von ' + tokens(x.limit) + ' Tokens)'; }
  function ringLabel(r) { return r.label + ': ' + pct(r.share) + ' (' + amount(r.eur) + ' von ' + money(r.quota) + ')'; }
  // »vor 4 Minuten«
  function ago(ms, now) {
    var s = Math.max(0, ((now || Date.now()) - ms) / 1000);
    if (s < 60) return 'gerade eben';
    if (s < 3600) { var m = Math.round(s / 60); return 'vor ' + m + (m === 1 ? ' Minute' : ' Minuten'); }
    if (s < 86400) { var h = Math.round(s / 3600); return 'vor ' + h + (h === 1 ? ' Stunde' : ' Stunden'); }
    var d = Math.round(s / 86400); return 'vor ' + d + (d === 1 ? ' Tag' : ' Tagen');
  }

  var api = {
    CTX_WARN: CTX_WARN, CTX_FULL: CTX_FULL, COST_WARN: COST_WARN, COST_FULL: COST_FULL, USD_PER_EUR: USD_PER_EUR,
    level: level, total: total, chat: chat, setBase: setBase, addStep: addStep, context: context, rateOf: rateOf,
    chatEUR: chatEUR, kinds: kinds, costRows: costRows, binding: binding, noGuide: noGuide, tokens: tokens, money: money, amount: amount, pct: pct,
    ctxLabel: ctxLabel, ringLabel: ringLabel, ago: ago,
  };
  if (typeof module !== 'undefined' && module.exports) module.exports = api;
  else root.brainMeter = api;
})(typeof window !== 'undefined' ? window : this);
